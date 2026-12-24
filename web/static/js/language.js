// Re-renders the page in the language the user just chose, in place. The server answers a language choice with
// HX-Trigger "iw:language-changed" and no reload (preferences saveLanguage). This module then:
//   - reads the current page as a full document (the server renders the new language from the cookie it just set),
//   - takes the document language, the title and the confirm labels from it,
//   - morphs the marked regions of the shell (sidebar, prompts) from it, keeping the dock as it is,
//   - re-fetches the loaded dock panes that are not terminals, morphed, so their text follows the language; the fields the
//     user changed in a pane (text, checkbox, select) are kept across that morph (form_state.js).
// The dock re-renders its tab titles itself (dock.js listens to the same event). Nothing reloads the page: the window,
// the open tabs, the terminals and the task stream (SSE) stay as they are.

import { registerMorphNodeHook } from './morph_hooks.js';
// form_state.js keeps the fields the user changed in a pane across its morph (it wires itself on import).
import './form_state.js';
import { requestFrom } from './htmx_source.js';

export const LANGUAGE_CHANGED_EVENT = 'iw:language-changed';

// The shell regions that carry translated text. Each one is marked in internal/app/shell.templ.
export const LANGUAGE_REGIONS = ['shell', 'prompts'];

// The body attributes the server renders with the translated confirm labels.
const CONFIRM_ATTRIBUTES = ['data-confirm-ok', 'data-confirm-cancel'];

// True while applyLanguage morphs the shell. The dock is the only part the morph must not touch: its tabs and panes
// are the client's state (the layout is kept in localStorage), and the dock re-renders itself.
let shellMorphing = false;

// keepLiveDock is the idiomorph node hook of the shell morph: the live dock keeps its content.
export function keepLiveDock(oldNode) {
  return shellMorphing && oldNode?.id === 'dock' ? false : undefined;
}

// A terminal is never reloaded by a language change: its session is live, and a reload would close the stream.
export function isTerminalPath(path) {
  return typeof path === 'string' && (path === '/terminals' || path.startsWith('/terminals/'));
}

// Whether a dock pane holds loaded content that carries translated text and can be fetched again.
export function paneNeedsRefresh(pane) {
  return Boolean(pane?.dataset?.src) && Boolean(pane.dataset.loaded) && !isTerminalPath(pane.dataset.path);
}

// A slot placeholder that loads its content once (hx-trigger="load" with hx-swap="outerHTML": the workspace fields of the create
// form, the branch select, the agent section) is replaced by the loaded markup. A morph of a pane matches the new placeholder
// with the element the slot already replaced, keeps that element, and gives it the placeholder's attributes; htmx fires a "load"
// trigger only on the first processing of an element, so the kept element never loads. Each placeholder of the pane is replaced by
// a fresh copy, which htmx processes as new, so it loads its content in the new language.
export function reviveLoadSlots(root) {
  for (const slot of root.querySelectorAll('[hx-trigger="load"][hx-swap="outerHTML"]')) {
    const fresh = slot.cloneNode(true);
    slot.replaceWith(fresh);
    htmx.process(fresh);
  }
}

// applyLanguage re-renders the page in place. The dependencies are injected so the steps can be tested with fakes
// (language_test.mjs); the browser wiring at the bottom passes the real ones.
//   doc:         the live document
//   location:    the current location (pathname and search; the hash is not sent)
//   fetchPage:   (url) => Promise<html>, a full page: no HX-Request header, so the server renders the document
//   parse:       (html) => a parsed document
//   morph:       (liveElement, html) => void, morphs the children of the live element to the html
//   process:     (element) => void, lets htmx bind the triggers of the freshly morphed markup
//   requestPane: (src, pane) => void, morphs the pane content from its source (its own request source, see htmx_source.js)
export async function applyLanguage({ doc, location, fetchPage, parse, morph, process, requestPane }) {
  const fresh = parse(await fetchPage(`${location.pathname}${location.search}`));

  const lang = fresh.documentElement.getAttribute('lang');
  if (lang) doc.documentElement.setAttribute('lang', lang);
  doc.title = fresh.title;
  for (const name of CONFIRM_ATTRIBUTES) {
    const value = fresh.body.getAttribute(name);
    if (value !== null) doc.body.setAttribute(name, value);
  }

  shellMorphing = true;
  try {
    for (const region of LANGUAGE_REGIONS) {
      const live = doc.querySelector(`[data-language-region="${region}"]`);
      const next = fresh.querySelector(`[data-language-region="${region}"]`);
      if (!live || !next) continue;
      morph(live, next.innerHTML);
      process(live);
    }
  } finally {
    shellMorphing = false;
  }

  for (const pane of doc.querySelectorAll('[data-dock-pane][data-src]')) {
    if (paneNeedsRefresh(pane)) requestPane(pane.dataset.src, pane);
  }
}

// ----- browser wiring -------------------------------------------------------------------------

if (typeof document !== 'undefined' && typeof htmx !== 'undefined') {
  registerMorphNodeHook(keepLiveDock);

  document.addEventListener(LANGUAGE_CHANGED_EVENT, () => {
    applyLanguage({
      doc: document,
      location: globalThis.location,
      fetchPage: async (url) => {
        const response = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'text/html' } });
        if (!response.ok) throw new Error(`the page could not be read in the new language (${response.status})`);
        return response.text();
      },
      parse: (html) => new DOMParser().parseFromString(html, 'text/html'),
      morph: (live, html) => globalThis.Idiomorph.morph(live, html, { morphStyle: 'innerHTML' }),
      process: (element) => htmx.process(element),
      requestPane: (src, pane) => {
        const revive = (event) => {
          if (event.target !== pane) return;
          pane.removeEventListener('htmx:afterSettle', revive);
          reviveLoadSlots(pane);
        };
        pane.addEventListener('htmx:afterSettle', revive);
        requestFrom(pane, 'GET', src, { target: pane, swap: 'morph:innerHTML' });
      },
    }).catch((error) => console.warn('language: the page could not be re-rendered in place', error));
  });
}

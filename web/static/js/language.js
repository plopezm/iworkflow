// Re-renders the page in the language the user just chose, in place. The server answers a language choice with
// HX-Trigger "iw:language-changed" and no reload (preferences saveLanguage). This module then:
//   - reads the current page as a full document (the server renders the new language from the cookie it just set),
//   - takes the document language, the title and the confirm labels from it,
//   - morphs the marked regions of the shell (sidebar, prompts) from it, keeping the dock as it is,
//   - re-fetches the loaded dock panes that are not terminals, morphed, so their text follows the language.
// The dock re-renders its tab titles itself (dock.js listens to the same event). Nothing reloads the page: the window,
// the open tabs, the terminals and the task stream (SSE) stay as they are.

import { registerMorphNodeHook } from './morph_hooks.js';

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

// applyLanguage re-renders the page in place. The dependencies are injected so the steps can be tested with fakes
// (language_test.mjs); the browser wiring at the bottom passes the real ones.
//   doc:         the live document
//   location:    the current location (pathname and search; the hash is not sent)
//   fetchPage:   (url) => Promise<html>, a full page: no HX-Request header, so the server renders the document
//   parse:       (html) => a parsed document
//   morph:       (liveElement, html) => void, morphs the children of the live element to the html
//   process:     (element) => void, lets htmx bind the triggers of the freshly morphed markup
//   requestPane: (src, pane) => void, morphs the pane content from its source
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
      requestPane: (src, pane) => htmx.ajax('GET', src, { target: pane, swap: 'morph:innerHTML' }),
    }).catch((error) => console.warn('language: the page could not be re-rendered in place', error));
  });
}

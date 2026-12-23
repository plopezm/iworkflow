// Re-renders the page in the language the user just chose, in place. The server answers a language choice with
// HX-Trigger "iw:language-changed" and no reload (preferences saveLanguage). This module then:
//   - reads the current page as a full document (the server renders the new language from the cookie it just set),
//   - takes the document language, the title and the confirm labels from it,
//   - morphs the marked regions of the shell (sidebar, prompts) from it, keeping the dock as it is,
//   - re-fetches the loaded dock panes that are not terminals, morphed, so their text follows the language; the fields the
//     user changed in a pane (text, checkbox, select) are kept across that morph (requestPaneKeepingFields).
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

// The fields the user changed in a pane: a control whose value (or checked state) differs from the one the server rendered.
// The morph of a refreshed pane rebuilds its fields from the server markup, which clears them, so they are read before the
// morph and put back after it (restoreDirtyFields). A field is matched by its name and its occurrence among the fields
// of that name.
export function dirtyFields(controls) {
  const occurrences = new Map();
  const fields = [];
  for (const control of controls) {
    if (!control.name) continue;
    const index = occurrences.get(control.name) ?? 0;
    occurrences.set(control.name, index + 1);
    if (control.checkable) {
      if (control.checked !== control.defaultChecked) fields.push({ name: control.name, index, checked: control.checked });
    } else if (control.value !== control.defaultValue) {
      fields.push({ name: control.name, index, value: control.value });
    }
  }
  return fields;
}

// restoreDirtyFields puts the captured fields back on the controls of the morphed pane. A field the morph no longer renders
// is skipped, and a select keeps the server choice when the value it had is not one of its options any more.
export function restoreDirtyFields(controls, fields) {
  const occurrences = new Map();
  const byKey = new Map();
  for (const control of controls) {
    if (!control.name) continue;
    const index = occurrences.get(control.name) ?? 0;
    occurrences.set(control.name, index + 1);
    byKey.set(`${control.name}\u0000${index}`, control);
  }
  for (const field of fields) {
    const control = byKey.get(`${field.name}\u0000${field.index}`);
    if (!control) continue;
    if ('checked' in field) {
      if (control.checkable) control.checked = field.checked;
    } else if (!control.checkable && (!control.hasOption || control.hasOption(field.value))) {
      control.value = field.value;
    }
  }
}

// The form controls of a pane, described the way dirtyFields and restoreDirtyFields read them: each one reads and writes
// the element it stands for.
export function formControlsOf(root) {
  return [...root.querySelectorAll('input, textarea, select')]
    .filter((element) => !['hidden', 'file', 'submit', 'button', 'image', 'reset'].includes(element.type))
    .map(controlView);
}

function controlView(element) {
  const select = element.tagName === 'SELECT';
  return {
    name: element.name,
    checkable: element.type === 'checkbox' || element.type === 'radio',
    get checked() { return element.checked; },
    set checked(value) { element.checked = value; },
    get defaultChecked() { return element.defaultChecked; },
    get value() { return element.value; },
    set value(value) { element.value = value; },
    get defaultValue() {
      if (!select) return element.defaultValue;
      return Array.from(element.options).find((option) => option.defaultSelected)?.value ?? element.options[0]?.value ?? '';
    },
    hasOption: select ? (value) => Array.from(element.options).some((option) => option.value === value) : undefined,
  };
}

// requestPaneKeepingFields re-fetches a loaded pane in place, morphed. The fields the user changed in it survive the swap:
// they are read when the response arrives and put back once the new content is in. The listeners are removed after the
// swap, or when the request fails before it.
export function requestPaneKeepingFields(src, pane) {
  let fields = [];
  const cleanup = () => {
    pane.removeEventListener('htmx:beforeSwap', onBeforeSwap);
    pane.removeEventListener('htmx:afterSwap', onAfterSwap);
    pane.removeEventListener('htmx:sendError', cleanup);
  };
  const onBeforeSwap = () => { fields = dirtyFields(formControlsOf(pane)); };
  const onAfterSwap = () => {
    restoreDirtyFields(formControlsOf(pane), fields);
    cleanup();
  };
  pane.addEventListener('htmx:beforeSwap', onBeforeSwap);
  pane.addEventListener('htmx:afterSwap', onAfterSwap);
  pane.addEventListener('htmx:sendError', cleanup);
  htmx.ajax('GET', src, { target: pane, swap: 'morph:innerHTML' });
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
      requestPane: (src, pane) => requestPaneKeepingFields(src, pane),
    }).catch((error) => console.warn('language: the page could not be re-rendered in place', error));
  });
}

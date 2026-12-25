// Browser side of the btw mode of the composer: its keys, its exit and the tab of an asked question. The questions and
// the answers are the server's (htmx requests in the markup); this script never sends a message on its own.
// composer.js owns the document listeners and hands each event here, so the page keeps one listener per event type.
// Importing this script installs nothing: installBtw does, once per document, as installComposer does.

const MODE = 'btwMode';
const ON = 'on';
const OFF = 'off';
const MAIN_INPUT = '[data-composer-input]';
const BTW_INPUT = '[data-btw-input]';
const COMPOSER = '[data-composer][data-btw-mode]';

/** The text after a leading "/btw " token, or null when the text does not start with it. */
export function btwRest(text) {
  const match = /^\/btw\s/.exec(text);
  return match ? text.slice(match[0].length) : null;
}

const composerOf = (node) => node?.closest?.(COMPOSER) ?? null;
const activeComposerOf = (doc) => doc.querySelector(`${COMPOSER}[data-btw-mode="${ON}"]`);
const isOn = (composer) => composer.dataset[MODE] === ON;

function setMode(composer, on) {
  composer.dataset[MODE] = on ? ON : OFF;
  composer.querySelector(on ? BTW_INPUT : MAIN_INPUT)?.focus();
}

/** Typing /btw as the first token of the message box moves to the btw field, and keeps what followed the token. */
export function handleBtwInput(event) {
  const field = event.target;
  if (!field.matches?.(MAIN_INPUT)) return false;
  const composer = composerOf(field);
  if (!composer?.dataset[MODE]) return false;
  const rest = btwRest(field.value);
  if (rest === null) return false;
  field.value = '';
  // Tell the message box its text changed, so its send button and references follow the empty field.
  field.dispatchEvent(new Event('input', { bubbles: true }));
  setMode(composer, true);
  const btw = composer.querySelector(BTW_INPUT);
  if (btw) {
    btw.value = rest;
    btw.setSelectionRange(rest.length, rest.length);
  }
  return true;
}

/** Alt+B enters the btw mode, Escape leaves it and Enter asks the question. Returns true when the key was taken. */
export function handleBtwKeydown(event) {
  if (event.isComposing) return false;
  const doc = event.target.ownerDocument ?? document;
  if (event.altKey && event.code === 'KeyB' && !event.ctrlKey && !event.metaKey) {
    const composer = activeComposerOf(doc) ?? doc.querySelector(COMPOSER);
    if (!composer) return false;
    event.preventDefault();
    if (isOn(composer)) composer.querySelector(BTW_INPUT)?.focus();
    else setMode(composer, true);
    return true;
  }
  if (event.key === 'Escape') {
    // Escape closes an open suggestion menu of the composer first (composer.js); only a bare Escape leaves the btw mode.
    const composer = composerOf(event.target);
    if (!composer || !isOn(composer)) return false;
    const menu = composer.querySelector('[data-composer-menu]');
    if (menu && !menu.hidden) return false;
    event.preventDefault();
    composer.querySelector('[data-btw-exit]')?.click();
    return true;
  }
  if (event.key === 'Enter' && !event.shiftKey && event.target.matches?.(BTW_INPUT)) {
    // Enter asks; Shift+Enter starts a new line in the question.
    event.preventDefault();
    if (event.target.value.trim() !== '') event.target.form?.requestSubmit();
    return true;
  }
  return false;
}

/** The click that leaves the btw mode. Leaving cancels nothing: the answers go on in their tabs. */
export function handleBtwClick(event) {
  const target = event.target;
  if (!target.closest?.('[data-btw-exit]')) return;
  const composer = composerOf(target);
  if (composer) setMode(composer, false);
}

/**
 * Cancels the native submit of a btw form. htmx binds the forms once the page is up: until then a submit (Enter in the ask
 * box, or its button) would send the form as a GET, reloading the page with the question in the URL. The question then
 * stays in its field, and the next Enter, once htmx has bound the form, sends it. htmx still handles the submit that it
 * binds: its listener runs after this capture listener and does not look at the cancellation.
 */
export function stopNativeBtwSubmit(event) {
  if (!event.target?.matches?.('[data-btw-form]')) return false;
  event.preventDefault();
  return true;
}

// A question that was accepted clears its field, so the next one starts empty. A refused one keeps the text.
function onAfterRequest(event) {
  const form = event.target;
  if (!form.matches?.('[data-btw-form]') || !event.detail?.successful) return;
  const field = form.querySelector(BTW_INPUT);
  if (field) field.value = '';
}

/**
 * An accepted question answers with the link of its tab: clicking it opens the tab, as any dock link does. Called from
 * the htmx:afterSwap listener of composer.js, which owns the document's swap events.
 */
export function handleBtwSwap(event) {
  const target = event.detail?.target;
  if (!target?.matches?.('[data-btw-result]')) return;
  target.querySelector('[data-btw-open] a')?.click();
}

// The documents the btw controls are connected to: a second install on the same document does nothing.
const installed = new WeakSet();

/** Connects the btw controls of a document. composer.js calls it with its own document. */
export function installBtw(doc) {
  if (installed.has(doc)) return;
  installed.add(doc);
  doc.addEventListener('submit', stopNativeBtwSubmit, true);
  doc.addEventListener('htmx:afterRequest', onAfterRequest);
}

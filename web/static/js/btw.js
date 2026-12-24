// Browser side of the btw thread: the mode of the composer, its keys, the copy of an answer and the move of the last
// answer into the composer. The questions, the answers and the discard are the server's (htmx requests in the markup);
// this script never builds the thread and never sends a message on its own.
// composer.js owns the document listeners and hands each event here, so the page keeps one listener per event type.
// Importing this script installs nothing: installBtw does, once per document, as installComposer does.

import { registerMorphHook, registerMorphNodeHook } from './morph_hooks.js';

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

/**
 * Keeps the open state of a btw thread through a refresh: the reader opened it or closed it, and the refreshed HTML
 * never carries that choice. Installed on the idiomorph attribute callback (see morph_hooks.js).
 */
export function keepBtwDetailsOpen(name, node) {
  if (name === 'open' && node?.tagName === 'DETAILS' && node.matches?.('[data-btw-thread]')) return false;
  return undefined;
}

/**
 * Stops a refresh from replacing a thread the reader is selecting text in. The refresh is skipped for that moment and
 * the next poll brings the thread up to date once the selection is gone.
 */
export function keepBtwSelection(oldNode) {
  const region = oldNode?.closest?.('[data-btw-region]');
  if (!region) return undefined;
  const selection = globalThis.getSelection?.();
  if (!selection || selection.isCollapsed) return undefined;
  return region.contains(selection.anchorNode) || region.contains(selection.focusNode) ? false : undefined;
}

const composerOf = (node) => node?.closest?.(COMPOSER) ?? null;
const activeComposerOf = (doc) => doc.querySelector(`${COMPOSER}[data-btw-mode="${ON}"]`);
const isOn = (composer) => composer.dataset[MODE] === ON;

// The answer the thread shows last: the text that copy and move take.
function lastAnswer(region) {
  const answers = region?.querySelectorAll('[data-btw-answer]') ?? [];
  return answers[answers.length - 1]?.dataset.btwSource ?? '';
}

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

/** The clicks of the btw controls: exit, the discard, copy, and the move of the answer. The mode is entered from the keys. */
export function handleBtwClick(event) {
  const target = event.target;
  if (!target.closest) return;

  if (target.closest('[data-btw-exit]')) {
    const composer = composerOf(target);
    if (composer) setMode(composer, false);
    return;
  }
  // The discard sits in the summary of the thread, which toggles on a click: the button only discards.
  if (target.closest('[data-btw-discard]')) {
    event.preventDefault();
    return;
  }
  if (target.closest('[data-btw-copy]')) {
    const text = lastAnswer(target.closest('[data-btw-region]'));
    if (text !== '') navigator.clipboard?.writeText(text).catch(() => {});
    return;
  }
  if (target.closest('[data-btw-send]')) moveToComposer(target);
}

// Copies the last answer into the message box for the user to review and send. It never sends it. Leaving the btw
// mode discards the thread, as it does for every exit.
function moveToComposer(from) {
  const text = lastAnswer(from.closest('[data-btw-region]'));
  const doc = from.ownerDocument ?? document;
  const composer = activeComposerOf(doc) ?? doc.querySelector(COMPOSER);
  if (!composer || text === '') return;
  const main = composer.querySelector(MAIN_INPUT);
  if (!main) return;
  main.value = text;
  main.dispatchEvent(new Event('input', { bubbles: true }));
  composer.querySelector('[data-btw-exit]')?.click();
  main.focus();
  main.setSelectionRange(text.length, text.length);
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

// The documents the btw controls are connected to: a second install on the same document does nothing.
const installed = new WeakSet();

/** Connects the btw controls of a document and their idiomorph hooks. composer.js calls it with its own document. */
export function installBtw(doc) {
  if (installed.has(doc)) return;
  installed.add(doc);
  registerMorphHook(keepBtwDetailsOpen);
  registerMorphNodeHook(keepBtwSelection);
  doc.addEventListener('submit', stopNativeBtwSubmit, true);
  doc.addEventListener('htmx:afterRequest', onAfterRequest);
}

// Keeps the keyboard focus on the change history when an action replaces it. An htmx swap removes the element that had the
// focus, so without this the focus falls back to the top of the page. Asking to undo moves the focus to the question the
// confirmation opens with, so a screen reader reads what the undo does. Cancelling or undoing moves it to the heading of the
// history, where the outcome is announced.
//
// focusAfterSwap is pure and tested under plain Node (changes_focus_test.mjs). installChangesFocus wires it to a document and
// does nothing where there is none.

import { registerMorphNodeHook } from './morph_hooks.js';

// CONFIRM_QUESTION is the question an undo opens with.
export const CONFIRM_QUESTION = '[data-change-confirm-question]';

// HEADING is the heading of the change history.
export const HEADING = '[data-changes-heading]';

const CONFIRM_PATH = /\/changes\/[^/]+\/confirm$/;
const HEADING_PATH = /\/changes\/(screen|[^/]+\/revert)$/;

const QUESTION_OPEN = '[data-change-confirm]';

// isOwnHistoryRequest says whether a request is one the history makes itself (its undo question, its undo, its screen): its
// answer replaces the history as it is, the question included.
export function isOwnHistoryRequest(path = '') {
  const bare = path.split('?')[0];
  return CONFIRM_PATH.test(bare) || HEADING_PATH.test(bare);
}

// holdsOpenQuestion says whether the morph must keep a row of the history as it is: the row's undo question is open, the new
// row does not ask anything, and the refresh comes from another action (own is false). Saving a memory or a skill refreshes an
// open history; without this the question the user is answering would be dropped.
export function holdsOpenQuestion(oldNode, newNode, own) {
  if (own) return false;
  if (!isElement(oldNode) || !isElement(newNode)) return false;
  if (!oldNode.hasAttribute('data-change') || !newNode.hasAttribute('data-change')) return false;
  if (oldNode.getAttribute('data-change') !== newNode.getAttribute('data-change')) return false;
  return oldNode.querySelector(QUESTION_OPEN) !== null && newNode.querySelector(QUESTION_OPEN) === null;
}

function isElement(node) {
  return node?.nodeType === 1;
}

// installOpenQuestionHold keeps an open undo question through the refreshes of other actions. The history's own requests are
// tracked from their swap to its settle, so the morph of their answer is not held.
export function installOpenQuestionHold(doc = globalThis.document, target = globalThis) {
  let own = false;
  doc?.body?.addEventListener('htmx:beforeSwap', (event) => {
    own = isOwnHistoryRequest(event.detail?.requestConfig?.path ?? '');
  });
  doc?.body?.addEventListener('htmx:afterSettle', () => {
    own = false;
  });
  return registerMorphNodeHook((oldNode, newNode) => (holdsOpenQuestion(oldNode, newNode, own) ? false : undefined), target);
}

// focusAfterSwap says which element takes the focus after a swap of the history, or null when the focus stays where it is.
// path is the request's path; focusLost says the focus was on nothing (the element that had it was replaced). A focus that is
// somewhere already is never moved: the user may be using another control.
export function focusAfterSwap({ path = '', focusLost }) {
  if (!focusLost) return null;
  const bare = path.split('?')[0];
  if (CONFIRM_PATH.test(bare)) return CONFIRM_QUESTION;
  if (HEADING_PATH.test(bare)) return HEADING;
  return null;
}

// historyOf returns the change history an htmx event belongs to, or null.
function historyOf(target) {
  if (!target || typeof target.matches !== 'function') return null;
  if (target.matches('[data-bot-changes]')) return target;
  return target.closest?.('[data-bot-changes]') ?? null;
}

// installChangesFocus applies the rule after every swap of the history. The history that a swap leaves in the page is the one
// focused; one that was replaced and is no longer in the page is left alone.
export function installChangesFocus(doc = globalThis.document) {
  if (!doc?.body) return false;
  doc.body.addEventListener('htmx:afterSettle', (event) => {
    const history = historyOf(event.target);
    if (!history?.isConnected) return;
    const selector = focusAfterSwap({
      path: event.detail?.requestConfig?.path ?? '',
      focusLost: !doc.activeElement || doc.activeElement === doc.body,
    });
    if (!selector) return;
    const target = history.querySelector(selector);
    if (target && typeof target.focus === 'function') target.focus();
  });
  return true;
}

if (globalThis.document) installChangesFocus();
if (globalThis.document) installOpenQuestionHold();

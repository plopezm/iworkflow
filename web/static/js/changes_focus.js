// Keeps the keyboard focus on the change history when an action replaces it. An htmx swap removes the element that had the
// focus, so without this the focus falls back to the top of the page. Asking to undo moves the focus to the question the
// confirmation opens with, so a screen reader reads what the undo does. Cancelling or undoing moves it to the heading of the
// history, where the outcome is announced.
//
// focusAfterSwap is pure and tested under plain Node (changes_focus_test.mjs). installChangesFocus wires it to a document and
// does nothing where there is none.

// CONFIRM_QUESTION is the question an undo opens with.
export const CONFIRM_QUESTION = '[data-change-confirm-question]';

// HEADING is the heading of the change history.
export const HEADING = '[data-changes-heading]';

const CONFIRM_PATH = /\/changes\/[^/]+\/confirm$/;
const HEADING_PATH = /\/changes\/(screen|[^/]+\/revert)$/;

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

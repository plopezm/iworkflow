// Keeps the keyboard focus on the schedules screen when an action replaces it. An htmx swap removes the element that had the
// focus, so without this the focus falls back to the top of the page. Opening the editor, or a refused save, moves the focus
// to the editor's name field; cancelling the editor moves it back to the "new schedule" button. The name field takes no
// autofocus: an autofocus applied after the swap could move the focus while the user is already typing in another field.
//
// focusAfterSwap is pure and tested under plain Node (schedules_focus_test.mjs). installSchedulesFocus wires it to a document
// and does nothing where there is none.

// NAME_FIELD is the first field of the schedule editor.
export const NAME_FIELD = '[data-schedule-editor] input[name="name"]';

// CREATE_BUTTON is the button that opens a new schedule.
export const CREATE_BUTTON = '[data-schedules-create]';

const EDITOR_PATH = /\/schedules\/(editor|save)$/;

// focusAfterSwap says which element takes the focus after a swap of the screen, or null when the focus stays where it is.
// path is the request's path; editorOpen says the screen shows the editor now; focusLost says the focus was on nothing
// (the element that had it was replaced). A focus that is somewhere already is never moved: the user may be typing in it.
export function focusAfterSwap({ path = '', editorOpen, focusLost }) {
  const bare = path.split('?')[0];
  if (editorOpen && focusLost && EDITOR_PATH.test(bare)) return NAME_FIELD;
  if (!editorOpen && focusLost && bare.endsWith('/schedules/screen')) return CREATE_BUTTON;
  return null;
}

// screenOf returns the schedules screen an htmx event belongs to, or null.
function screenOf(target) {
  if (!target || typeof target.matches !== 'function') return null;
  if (target.matches('[data-bot-schedules]')) return target;
  return target.closest?.('[data-bot-schedules]') ?? null;
}

// installSchedulesFocus applies the rule after every swap of the screen. The screen that a swap leaves in the page is the one
// focused; a screen that was replaced and is no longer in the page is left alone.
export function installSchedulesFocus(doc = globalThis.document) {
  if (!doc?.body) return false;
  doc.body.addEventListener('htmx:afterSettle', (event) => {
    const screen = screenOf(event.target);
    if (!screen?.isConnected) return;
    const selector = focusAfterSwap({
      path: event.detail?.requestConfig?.path ?? '',
      editorOpen: screen.querySelector('[data-schedule-editor]') !== null,
      focusLost: !doc.activeElement || doc.activeElement === doc.body,
    });
    if (!selector) return;
    const target = screen.querySelector(selector);
    if (target && typeof target.focus === 'function') target.focus();
  });
  return true;
}

if (globalThis.document) installSchedulesFocus();

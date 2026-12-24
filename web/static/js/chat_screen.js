// Browser behaviour of the chat tab of a bot, and nothing else: which element keeps the keyboard after a morph, how Enter sends
// a message, and when the log follows its end. The server owns every decision about messages and answers.
//
// chatFocusTarget and isSendKey are pure and tested under plain Node (chat_screen_test.mjs). installChatScreen wires them to
// a document and does nothing where there is none.
import { followBottom } from './follow_bottom.js';

// COMPOSER_INPUT is the message box of the chat.
export const COMPOSER_INPUT = '[data-chat-composer] textarea';

// CONVERSATION_HEADING is the heading of the open conversation; it takes the focus when a conversation is switched.
export const CONVERSATION_HEADING = '[data-chat-heading]';

// chatFocusTarget says which element takes the focus after a swap of the chat, or null when the focus stays where it is.
// path is the request's path; focusLost says the focus was on nothing (the element that had it was replaced); lostFromLog
// says the element that had the focus was inside the log. A focus that is somewhere is never moved: the user may be typing.
export function chatFocusTarget({ path = '', focusLost = false, lostFromLog = false } = {}) {
  const bare = path.split('?')[0];
  if (/\/chat\/send$/.test(bare)) return COMPOSER_INPUT;
  if (/\/chat\/[^/]+\/stop$/.test(bare)) return focusLost ? COMPOSER_INPUT : null;
  if (/\/chat\/live$/.test(bare)) return lostFromLog ? COMPOSER_INPUT : null;
  if (/\/chat\/screen$/.test(bare)) return focusLost ? CONVERSATION_HEADING : null;
  return null;
}

// isSendKey is true for the Enter that sends: not with Shift (a new line), and not while an input method is composing.
export function isSendKey(event) {
  return event.key === 'Enter' && !event.shiftKey && !event.isComposing && event.keyCode !== 229;
}

// chatRootOf returns the chat screen an event belongs to, or null.
function chatRootOf(node) {
  if (!node) return null;
  if (typeof node.closest === 'function') {
    const root = node.closest('[data-bot-chat]');
    if (root) return root;
  }
  return typeof node.querySelector === 'function' ? node.querySelector('[data-bot-chat]') : null;
}

// installChatScreen applies the rules to every swap of a chat screen, and sends on Enter in the composer.
export function installChatScreen(doc = globalThis.document) {
  if (!doc?.body) return false;
  let lostFromLog = false;

  doc.body.addEventListener('keydown', (event) => {
    const input = event.target;
    if (!input || typeof input.matches !== 'function' || !input.matches('[data-chat-input]')) return;
    if (!isSendKey(event)) return;
    event.preventDefault();
    input.form?.requestSubmit();
  });

  // The focus is remembered before a request, because the swap that follows may replace the element that holds it.
  doc.body.addEventListener('htmx:beforeRequest', () => {
    lostFromLog = Boolean(doc.activeElement?.closest?.('[data-chat-log]'));
  });

  doc.body.addEventListener('htmx:afterSettle', (event) => {
    const root = chatRootOf(event.target);
    if (!root?.isConnected) return;
    const focusLost = !doc.activeElement || doc.activeElement === doc.body;
    const selector = chatFocusTarget({
      path: event.detail?.requestConfig?.path ?? '',
      focusLost,
      lostFromLog,
    });
    lostFromLog = false;
    // The log follows its end only while the reader is already there (follow_bottom.js decides that).
    const log = root.querySelector('[data-chat-log]');
    if (log) followBottom(log, true);
    if (!selector) return;
    const target = root.querySelector(selector) ?? doc.querySelector(selector);
    if (target && typeof target.focus === 'function') target.focus();
  });

  // A log that arrives with the page, or in a tab that opens, starts at its end.
  doc.body.addEventListener('htmx:load', (event) => {
    const node = event.target;
    const log = node?.matches?.('[data-chat-log]') ? node : node?.querySelector?.('[data-chat-log]');
    if (log) followBottom(log, true);
  });

  return true;
}

if (globalThis.document) installChatScreen();

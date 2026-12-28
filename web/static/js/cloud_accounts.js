// Opens the sign-in page of a cloud account in a new tab, once, when a card that carries it settles on the page. The card keeps a
// visible link to the same page, the fallback when the browser blocks the new tab. Only https pages are opened.
//
// signInCardsToOpen and isHTTPS are pure and tested under plain Node (cloud_accounts_test.mjs). installCloudAccountOpen wires
// them to the document and does nothing where there is none.
//
// A pending card refreshes itself by morph, so a refresh would redraw the bot checkboxes the user is changing. keepsUnsavedBot
// keeps such a checkbox as the user left it, until the server changes that bot.

import { registerMorphNodeHook } from './morph_hooks.js';

// BOT_CHECKBOX matches the bot checkboxes of an account card.
const BOT_CHECKBOX = 'input[type="checkbox"][name="bot"]';

// OPEN_URL_ATTRIBUTE is set by the server on the card of a sign-in that just started (see cloud_accounts.templ).
export const OPEN_URL_ATTRIBUTE = 'data-cloud-open-url';

// OPENED_ATTRIBUTE marks a card whose page was already opened, so a settle of another part of the page does not open it again.
const OPENED_ATTRIBUTE = 'data-cloud-opened';

// isHTTPS says whether raw is an absolute https URL.
export function isHTTPS(raw) {
  try {
    return new URL(raw).protocol === 'https:';
  } catch {
    return false;
  }
}

// signInCardsToOpen lists the cards under root whose sign-in page was not opened yet.
export function signInCardsToOpen(root) {
  return [...root.querySelectorAll(`[${OPEN_URL_ATTRIBUTE}]`)].filter(
    (card) => !card.hasAttribute(OPENED_ATTRIBUTE) && isHTTPS(card.getAttribute(OPEN_URL_ATTRIBUTE)),
  );
}

// openSignIns opens each pending sign-in page once, in a new tab that cannot reach this page.
export function openSignIns(root, win = globalThis.window) {
  for (const card of signInCardsToOpen(root)) {
    card.setAttribute(OPENED_ATTRIBUTE, 'true');
    win?.open(card.getAttribute(OPEN_URL_ATTRIBUTE), '_blank', 'noopener,noreferrer');
  }
}

// installCloudAccountOpen opens the sign-in pages each time htmx settles a swap. It does nothing without a document.
export function installCloudAccountOpen(doc = globalThis.document) {
  if (!doc?.body) return;
  doc.body.addEventListener('htmx:afterSettle', () => openSignIns(doc));
}

// isBotCheckbox says whether node is a bot checkbox of an account card.
function isBotCheckbox(node) {
  return node?.matches?.(BOT_CHECKBOX) ?? false;
}

// keepsUnsavedBot says whether a morph must keep the old bot checkbox: the user changed it, the new node is the checkbox of the
// same bot (same value), and the server has not changed that bot since the form was drawn (its default state is the same). A bot the server changed is morphed as usual.
export function keepsUnsavedBot(oldNode, newNode) {
  return (
    isBotCheckbox(oldNode) &&
    isBotCheckbox(newNode) &&
    oldNode.value === newNode.value &&
    oldNode.checked !== oldNode.defaultChecked &&
    newNode.defaultChecked === oldNode.defaultChecked
  );
}

// installCloudAccountMorphKeep keeps the unsaved bot selections of the cards across morph refreshes. It is a node hook of the
// morph library, so it is installed once, and it chains with the other hooks (morph_hooks.js).
export function installCloudAccountMorphKeep(target = globalThis) {
  return registerMorphNodeHook((oldNode, newNode) => (keepsUnsavedBot(oldNode, newNode) ? false : undefined), target);
}

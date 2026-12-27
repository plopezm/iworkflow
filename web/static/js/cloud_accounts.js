// Opens the sign-in page of a cloud account in a new tab, once, when a card that carries it settles on the page. The card keeps a
// visible link to the same page, the fallback when the browser blocks the new tab. Only https pages are opened.
//
// signInCardsToOpen and isHTTPS are pure and tested under plain Node (cloud_accounts_test.mjs). installCloudAccountOpen wires
// them to the document and does nothing where there is none.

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

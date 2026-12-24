// Keeps a click on an answer of the permissions screen from answering a card that just moved under the cursor. Answering a
// card removes it, and the card below slides into its place: a second click at the same spot would then answer a request
// the user did not choose. So a click on an answer is held while the lists changed less than SETTLE_MS ago, and a card whose
// answer is still on its way takes no second answer. A held click is never lost in silence: the screen says it was held.
//
// decideAnswer is pure and tested under plain Node (permissions_guard_test.mjs). installPermissionsGuard wires it to a
// document and does nothing where there is none.

// SETTLE_MS is how long the lists must stay still before an answer counts as deliberate. It covers a double click (the
// browser suite uses 150 ms between the clicks) and a poll that morphs the lists right after an answer.
export const SETTLE_MS = 500;

// IN_FLIGHT_MS frees a card whose request never reported back, so a card cannot stay locked for good.
const IN_FLIGHT_MS = 10000;

// The buttons that answer or revoke a card: each one posts its own request.
const ANSWER_BUTTON = '[data-permission-request] button[hx-post], [data-permission-grant] button[hx-post]';
const CARD = '[data-permission-request], [data-permission-grant]';
const STATUS = '#bots-permissions-status';
const SCREEN = '[data-bots-permissions]';

// HINT_TEMPLATE_SELECTOR is the template of the notice a held click shows. The text comes from the server, in the language
// of the page, so the script carries no words of its own.
export const HINT_TEMPLATE_SELECTOR = 'template[data-permissions-hint]';
const HINT_NOTICE = '[data-permissions-hint-notice]';

// decideAnswer says whether a click on an answer passes or is held.
// - A card whose answer is still in flight is held, whatever the time.
// - Any click shortly after the lists changed is held: its card may have moved, or just arrived, under a cursor aimed
//   elsewhere. A card only takes another one's place when the lists change, so this covers a double click too.
export function decideAnswer({ now, changedAt, inFlight }) {
  if (inFlight || now - changedAt < SETTLE_MS) return 'hold';
  return 'pass';
}

// cardKey names the card by what it shows, not by its node: a morph may reuse the node of one request for another.
export function cardKey(card) {
  return card.getAttribute('data-permission-request') ?? `grant:${card.getAttribute('data-permission-grant')}`;
}

// showHint puts the held notice in the status place of the clicked copy of the screen, once: another copy may be hidden.
function showHint(screen) {
  const template = screen?.querySelector(HINT_TEMPLATE_SELECTOR);
  const status = screen?.querySelector(STATUS);
  if (!template || !status) return;
  status.querySelector(HINT_NOTICE)?.remove();
  const notice = template.content.querySelector(HINT_NOTICE)?.cloneNode(true);
  if (notice) status.append(notice);
}

// installPermissionsGuard wires decideAnswer to the document. The clock is injectable for tests.
export function installPermissionsGuard(doc = globalThis.document, clock = () => Date.now()) {
  if (!doc?.body) return false;

  let changedAt = -Infinity;
  // The cards with an answer on its way, each with the timer that frees it.
  const inFlight = new Map();
  const land = (key) => {
    globalThis.clearTimeout?.(inFlight.get(key));
    inFlight.delete(key);
  };

  // A change of the cards is what clicks are held for: a card that moved, or just arrived, under a cursor. The change is read
  // from the DOM, not from the htmx events of the swap: a MutationObserver runs right after any change of the cards, whichever
  // swap made it, and before the next click. The events come before or after the change depending on the swap, so they cannot
  // time it (the events were missed in a run of the suite, and a click landed on the card that had moved up).
  // Every copy of the screen counts: the dock keeps the tabs open, so the page may hold a hidden copy before the one in view,
  // and a change in the copy in view must hold its clicks too.
  const listed = (screens) => screens.map((screen) => Array.from(screen.querySelectorAll(CARD), cardKey).join(' ')).join('|');
  let lastListed = null;
  const noteLists = () => {
    const screens = Array.from(doc.querySelectorAll(SCREEN));
    if (screens.length === 0) return;
    const now = listed(screens);
    if (lastListed !== null && now !== lastListed) changedAt = clock();
    lastListed = now;
  };
  new globalThis.MutationObserver(noteLists).observe(doc.body, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ['data-permission-request', 'data-permission-grant'],
  });
  noteLists();

  // The click is decided before htmx sees it: a held click stops here and reaches no card.
  doc.addEventListener('click', (event) => {
    const button = event.target?.closest?.(ANSWER_BUTTON);
    const card = button?.closest(CARD);
    if (!card) return;
    const verdict = decideAnswer({ now: clock(), changedAt, inFlight: inFlight.has(cardKey(card)) });
    if (verdict === 'pass') return;
    event.preventDefault();
    event.stopImmediatePropagation();
    showHint(button.closest(SCREEN));
  }, true);

  // A card is in flight from the moment its request is sent (a confirmation that is cancelled sends none) until the answer.
  doc.addEventListener('htmx:beforeRequest', (event) => {
    const card = event.target?.matches?.(ANSWER_BUTTON) ? event.target.closest(CARD) : null;
    if (!card) return;
    const key = cardKey(card);
    land(key);
    inFlight.set(key, globalThis.setTimeout?.(() => inFlight.delete(key), IN_FLIGHT_MS));
  });
  doc.addEventListener('htmx:afterRequest', (event) => {
    const card = event.target?.matches?.(ANSWER_BUTTON) ? event.target.closest(CARD) : null;
    if (card) land(cardKey(card));
  });
  return true;
}

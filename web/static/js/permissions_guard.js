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
// The containers whose children the lists are morphed into. A change inside them means a card moved.
const LISTS = '[data-permissions-open], [data-permissions-grants], [data-permissions-decided]';
const STATUS = '#bots-permissions-status';

// HINT_TEMPLATE_SELECTOR is the template of the notice a held click shows. The text comes from the server, in the language
// of the page, so the script carries no words of its own.
export const HINT_TEMPLATE_SELECTOR = 'template[data-permissions-hint]';
const HINT_NOTICE = '[data-permissions-hint-notice]';

// overlaps tells whether two boxes ({ top, left, bottom, right }) share an area.
export function overlaps(a, b) {
  return a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
}

// repeatsAnswer says whether a click repeats the last answer: it lands on another request in the place where the answered
// request was, within SETTLE_MS. That is the second click of a double click, once the card below has moved up into its place.
// A grant, or the card that was answered, is not a repeat.
export function repeatsAnswer({ now, answer, card, box, kind }) {
  if (!answer || answer.card === card || kind !== 'request' || answer.kind !== 'request') return false;
  return now - answer.at < SETTLE_MS && overlaps(answer.box, box);
}

// decideAnswer says whether a click on an answer passes or is held.
// - A card whose answer is still in flight is held, whatever the time.
// - A click that repeats the last answer is held (see repeatsAnswer).
// - A click shortly after the lists changed is held when its card was already there before the change: that card may have
//   moved under the cursor. A card that arrived with the change did not move, so its click passes.
export function decideAnswer({ now, changedAt, inFlight, arrived = false, repeats = false }) {
  if (inFlight || repeats) return 'hold';
  if (now - changedAt < SETTLE_MS && !arrived) return 'hold';
  return 'pass';
}

// showHint puts the held notice in the status place of the screen, once.
function showHint(doc) {
  const template = doc.querySelector(HINT_TEMPLATE_SELECTOR);
  const status = doc.querySelector(STATUS);
  if (!template || !status) return;
  status.querySelector(HINT_NOTICE)?.remove();
  const notice = template.content.querySelector(HINT_NOTICE)?.cloneNode(true);
  if (notice) status.append(notice);
}

// installPermissionsGuard wires decideAnswer to the document. The clock is injectable for tests.
export function installPermissionsGuard(doc = globalThis.document, clock = () => Date.now()) {
  if (!doc?.body) return false;

  let changedAt = -Infinity;
  // The cards that arrived with the latest change of the lists.
  let arrived = new WeakSet();
  // The cards the screen showed after its last swap: a swap that adds or removes one of them is a change of the lists.
  let known = new Set();
  // The last request answered by a click that passed: its card, its place and when.
  let answer = null;
  const inFlight = new WeakSet();

  // Every change of the lists comes from an htmx swap of the screen (a poll, an answer's event), so the screen is checked when
  // a swap settles. A swap that adds or removes a card moves the cards below it: that is the change the clicks are held for.
  doc.body.addEventListener('htmx:afterSettle', (event) => {
    const screen = event.target?.closest?.('[data-bots-permissions]');
    if (!screen) return;
    const cards = Array.from(screen.querySelectorAll(CARD));
    const now = new Set(cards);
    const added = cards.filter((card) => !known.has(card));
    const removed = [...known].some((card) => !now.has(card));
    known = now;
    if (added.length === 0 && !removed) return;
    changedAt = clock();
    arrived = new WeakSet(added);
  });

  // The click is decided before htmx sees it: a held click stops here and reaches no card.
  doc.addEventListener('click', (event) => {
    const button = event.target?.closest?.(ANSWER_BUTTON);
    const card = button?.closest(CARD);
    if (!card) return;
    const now = clock();
    const kind = card.matches('[data-permission-request]') ? 'request' : 'grant';
    const box = card.getBoundingClientRect();
    const verdict = decideAnswer({
      now,
      changedAt,
      inFlight: inFlight.has(card),
      arrived: arrived.has(card),
      repeats: repeatsAnswer({ now, answer, card, box, kind }),
    });
    if (verdict === 'pass') {
      if (kind === 'request') answer = { card, box, kind, at: now };
      return;
    }
    event.preventDefault();
    event.stopImmediatePropagation();
    showHint(doc);
  }, true);

  // A card is in flight from the moment its request is sent (a confirmation that is cancelled sends none) until the answer.
  doc.addEventListener('htmx:beforeRequest', (event) => {
    const card = event.target?.matches?.(ANSWER_BUTTON) ? event.target.closest(CARD) : null;
    if (!card) return;
    inFlight.add(card);
    globalThis.setTimeout?.(() => inFlight.delete(card), IN_FLIGHT_MS);
  });
  doc.addEventListener('htmx:afterRequest', (event) => {
    const card = event.target?.matches?.(ANSWER_BUTTON) ? event.target.closest(CARD) : null;
    if (card) inFlight.delete(card);
  });
  return true;
}

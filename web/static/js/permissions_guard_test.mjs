// Run with: node --test web/static/js/
// The permissions screen answers a card with a click. A click must never answer a card that just moved under the cursor
// (B1: the second click of a double click lands on the card that moved up). These tests pin the rules that decide whether a
// click on an answer is held (see permissions_guard.js).
import test from 'node:test';
import assert from 'node:assert/strict';
import { SETTLE_MS, decideAnswer, installPermissionsGuard, HINT_TEMPLATE_SELECTOR } from './permissions_guard.js';

test('a click on an idle card passes when nothing changed recently', () => {
  assert.equal(decideAnswer({ now: 5000, changedAt: -Infinity, inFlight: false }), 'pass');
});

test('a click right after the lists changed is held when its card was already there: it may have moved under the cursor', () => {
  assert.equal(decideAnswer({ now: 1000, changedAt: 1000, inFlight: false }), 'hold');
  assert.equal(decideAnswer({ now: 1000 + SETTLE_MS - 1, changedAt: 1000, inFlight: false }), 'hold');
});

test('a card that just arrived may be under a cursor aimed elsewhere, so its click is held', () => {
  assert.equal(decideAnswer({ now: 1000, changedAt: 950, inFlight: false, arrived: true }), 'hold');
});

test('a deliberate click passes once the lists have settled', () => {
  assert.equal(decideAnswer({ now: 1000 + SETTLE_MS, changedAt: 1000, inFlight: false }), 'pass');
  assert.equal(decideAnswer({ now: 1000 + 5000, changedAt: 1000, inFlight: false }), 'pass');
});

test('the settle time covers the gap of a double click, which is 150 ms in the browser suite', () => {
  assert.ok(SETTLE_MS > 250, `SETTLE_MS is ${SETTLE_MS}; a double click gap of 250 ms must still be held`);
});

test('a card whose answer is still in flight is held, however long ago the lists changed', () => {
  assert.equal(decideAnswer({ now: 1000000, changedAt: -Infinity, inFlight: true }), 'hold');
});

test('the held click is told to the user through a template, not a string written in the script', () => {
  assert.equal(typeof HINT_TEMPLATE_SELECTOR, 'string');
  assert.match(HINT_TEMPLATE_SELECTOR, /data-permissions-hint/);
});

// A fake screen with just what the wiring uses: cards, their answer buttons, the status place and the hint template. Each
// copy of the screen keeps its own cards: a dock keeps every tab open, hidden or not, so the page may hold more than one.
function fakeScreen({ copies = 1 } = {}) {
  const listeners = {};
  const add = (type, fn) => (listeners[type] ??= []).push(fn);
  const fire = (type, event) => (listeners[type] ?? []).forEach((fn) => fn(event));
  const copyCards = Array.from({ length: copies }, () => []);
  const copyNotices = copyCards.map(() => []);
  const template = { content: { querySelector: () => ({ cloneNode: () => ({}) }) } };
  const statuses = copyNotices.map((notices) => ({
    querySelector: () => (notices.length ? { remove: () => notices.pop() } : null),
    append: (notice) => notices.push(notice),
  }));
  const screens = copyCards.map((copy, i) => ({
    querySelectorAll: () => copy,
    querySelector: (selector) => (selector === HINT_TEMPLATE_SELECTOR ? template : statuses[i]),
  }));
  // The guard reads the cards from a MutationObserver: the fake keeps the callbacks and runs them after each change.
  const observers = [];
  globalThis.MutationObserver = class {
    constructor(callback) { this.callback = callback; }
    observe() { observers.push(this.callback); }
  };
  const doc = {
    body: { addEventListener: add },
    addEventListener: add,
    querySelector: (selector) => {
      if (selector === HINT_TEMPLATE_SELECTOR) return template;
      if (selector === '[data-bots-permissions]') return screens[0];
      return statuses[0];
    },
    querySelectorAll: (selector) => (selector === '[data-bots-permissions]' ? screens : []),
  };
  const swap = (change) => {
    change?.();
    observers.forEach((callback) => callback());
  };
  const card = (id) => {
    const element = { getAttribute: (name) => (name === 'data-permission-request' ? id : null) };
    const screenOf = () => screens[copyCards.findIndex((copy) => copy.includes(element))];
    const button = {
      matches: () => true,
      closest: (selector) => {
        if (selector === '[data-bots-permissions]') return screenOf();
        return selector.includes('button') ? button : element;
      },
    };
    element.button = button;
    return element;
  };
  const clock = { now: 100000 };
  installPermissionsGuard(doc, () => clock.now);
  const click = (element) => {
    let held = false;
    fire('click', { target: element.button, preventDefault: () => { held = true; }, stopImmediatePropagation: () => {} });
    return held ? 'hold' : 'pass';
  };
  const request = (type, element) => fire(type, { target: element.button });
  return { cards: copyCards[0], copies: copyCards, notices: copyNotices[0], copyNotices, clock, card, click, swap, request };
}

test('wiring: a swap that changes the cards holds clicks until they settle, and says so once', () => {
  const screen = fakeScreen();
  const first = screen.card('a');
  screen.swap(() => screen.cards.push(first));
  assert.equal(screen.click(first), 'hold');
  assert.equal(screen.click(first), 'hold');
  assert.equal(screen.notices.length, 1);
  screen.clock.now += SETTLE_MS;
  assert.equal(screen.click(first), 'pass');
});

test('wiring: a card that arrives in a copy of the screen other than the first holds its clicks too', () => {
  // The first copy may be a hidden tab of the dock; the one in view comes after it. A change in the copy in view must hold.
  const screen = fakeScreen({ copies: 2 });
  const inView = screen.copies[1];
  const arrived = screen.card('b');
  screen.swap(() => inView.push(arrived));
  assert.equal(screen.click(arrived), 'hold');
});

test('wiring: the held notice shows in the copy of the screen that was clicked, not in the first one', () => {
  const screen = fakeScreen({ copies: 2 });
  const arrived = screen.card('b');
  screen.swap(() => screen.copies[1].push(arrived));
  screen.click(arrived);
  assert.equal(screen.copyNotices[1].length, 1);
  assert.equal(screen.copyNotices[0].length, 0);
});

test('wiring: a swap that leaves the cards as they were holds nothing', () => {
  const screen = fakeScreen();
  const first = screen.card('a');
  screen.swap(() => screen.cards.push(first));
  screen.clock.now += SETTLE_MS;
  screen.swap();
  assert.equal(screen.click(first), 'pass');
  assert.equal(screen.notices.length, 0);
});

test('wiring: a card takes no second answer while the first is in flight, and takes one when it ends', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const screen = fakeScreen();
  const first = screen.card('a');
  screen.request('htmx:beforeRequest', first);
  assert.equal(screen.click(first), 'hold');
  assert.equal(screen.click(screen.card('b')), 'pass');
  screen.request('htmx:afterRequest', first);
  assert.equal(screen.click(first), 'pass');
});

test('wiring: a card whose request never reports back is freed after ten seconds', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const screen = fakeScreen();
  const first = screen.card('a');
  screen.request('htmx:beforeRequest', first);
  t.mock.timers.tick(10000);
  assert.equal(screen.click(first), 'pass');
});

test('wiring: the timer of an answer that already ended does not free the retry that is still in flight', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const screen = fakeScreen();
  const first = screen.card('a');
  screen.request('htmx:beforeRequest', first);
  screen.request('htmx:afterRequest', first);
  t.mock.timers.tick(3000);
  screen.request('htmx:beforeRequest', first);
  t.mock.timers.tick(7000);
  assert.equal(screen.click(first), 'hold');
});

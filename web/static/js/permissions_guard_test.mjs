// Run with: node --test web/static/js/
// The permissions screen answers a card with a click. A click must never answer a card that just moved under the cursor
// (B1: the second click of a double click lands on the card that moved up). These tests pin the rules that decide whether a
// click on an answer is held (see permissions_guard.js).
import test from 'node:test';
import assert from 'node:assert/strict';
import { SETTLE_MS, decideAnswer, HINT_TEMPLATE_SELECTOR } from './permissions_guard.js';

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

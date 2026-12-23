// Run with: node --test web/static/js/
// The permissions screen answers a card with a click. A click must never answer a card that just moved under the cursor
// (B1: the second click of a double click lands on the card that moved up). These tests pin the rules that decide whether a
// click on an answer is held (see permissions_guard.js).
import test from 'node:test';
import assert from 'node:assert/strict';
import { SETTLE_MS, decideAnswer, overlaps, repeatsAnswer, HINT_TEMPLATE_SELECTOR } from './permissions_guard.js';

const box = (top, left = 0, height = 100, width = 300) => ({ top, left, bottom: top + height, right: left + width });

test('a click on an idle card passes when nothing changed recently', () => {
  assert.equal(decideAnswer({ now: 5000, changedAt: -Infinity, inFlight: false }), 'pass');
});

test('a click right after the lists changed is held when its card was already there: it may have moved under the cursor', () => {
  assert.equal(decideAnswer({ now: 1000, changedAt: 1000, inFlight: false }), 'hold');
  assert.equal(decideAnswer({ now: 1000 + SETTLE_MS - 1, changedAt: 1000, inFlight: false }), 'hold');
});

test('a card that arrived with the change did not move, so its click passes', () => {
  assert.equal(decideAnswer({ now: 1000, changedAt: 1000, inFlight: false, arrived: true }), 'pass');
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

test('a click that repeats the last answer is held', () => {
  assert.equal(decideAnswer({ now: 1000, changedAt: -Infinity, inFlight: false, repeats: true }), 'hold');
});

test('overlaps tells whether two boxes share an area', () => {
  assert.equal(overlaps(box(0), box(50)), true);
  assert.equal(overlaps(box(0), box(100)), false, 'boxes that only touch do not overlap');
  assert.equal(overlaps(box(0, 0), box(0, 400)), false, 'boxes side by side do not overlap');
});

test('the second click of a double click repeats the answer: another request in the same place, within the settle time', () => {
  const answer = { card: 'A', box: box(200), kind: 'request', at: 1000 };
  assert.equal(repeatsAnswer({ now: 1150, answer, card: 'B', box: box(200), kind: 'request' }), true);
});

test('a click on the answered card itself is not a repeat: the in-flight rule covers it', () => {
  const answer = { card: 'A', box: box(200), kind: 'request', at: 1000 };
  assert.equal(repeatsAnswer({ now: 1150, answer, card: 'A', box: box(200), kind: 'request' }), false);
});

test('a grant that shows up where a request was answered is not a repeat, so its revoke still works', () => {
  const answer = { card: 'A', box: box(200), kind: 'request', at: 1000 };
  assert.equal(repeatsAnswer({ now: 1150, answer, card: 'G', box: box(200), kind: 'grant' }), false);
});

test('a click elsewhere, or after the settle time, is not a repeat', () => {
  const answer = { card: 'A', box: box(200), kind: 'request', at: 1000 };
  assert.equal(repeatsAnswer({ now: 1150, answer, card: 'B', box: box(600), kind: 'request' }), false, 'another place');
  assert.equal(repeatsAnswer({ now: 1000 + SETTLE_MS, answer, card: 'B', box: box(200), kind: 'request' }), false, 'after the settle time');
  assert.equal(repeatsAnswer({ now: 1150, answer: null, card: 'B', box: box(200), kind: 'request' }), false, 'no answer yet');
});

test('the held click is told to the user through a template, not a string written in the script', () => {
  assert.equal(typeof HINT_TEMPLATE_SELECTOR, 'string');
  assert.match(HINT_TEMPLATE_SELECTOR, /data-permissions-hint/);
});

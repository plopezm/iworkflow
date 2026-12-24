// Tests of the bots history header, under plain Node (bots_history.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { HISTORY_HEADER, historyIsOpen, installBotsHistory } from './bots_history.js';

// fakeDoc is a page with a body that records its listeners, and a history section when open is true.
function fakeDoc(open) {
  const listeners = {};
  return {
    listeners,
    querySelector: (selector) => (open && selector === '[data-bot-changes]' ? {} : null),
    body: { addEventListener: (name, fn) => { (listeners[name] ||= []).push(fn); } },
  };
}

test('the history counts as open only while its section is on the page', () => {
  assert.equal(historyIsOpen(fakeDoc(true)), true);
  assert.equal(historyIsOpen(fakeDoc(false)), false);
  assert.equal(historyIsOpen(undefined), false);
});

test('the header is sent with the requests of a page whose history is open', () => {
  const doc = fakeDoc(true);
  assert.equal(installBotsHistory(doc), true);
  const event = { detail: { headers: {} } };
  doc.listeners['htmx:configRequest'].forEach((fn) => fn(event));
  assert.equal(event.detail.headers[HISTORY_HEADER], '1');
});

test('the header is not sent when the page has no history open', () => {
  const doc = fakeDoc(false);
  installBotsHistory(doc);
  const event = { detail: { headers: {} } };
  doc.listeners['htmx:configRequest'].forEach((fn) => fn(event));
  assert.equal(HISTORY_HEADER in event.detail.headers, false);
});

test('nothing is installed on a page without a body', () => {
  assert.equal(installBotsHistory({}), false);
});

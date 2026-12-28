// Run with: node --test web/static/js/
// The Settings screen opens the sign-in page of a cloud account once, in a new tab, and never a page that is not https (see
// cloud_accounts.js).
import test from 'node:test';
import assert from 'node:assert/strict';
import { OPEN_URL_ATTRIBUTE, isHTTPS, keepsUnsavedBot, openSignIns, signInCardsToOpen } from './cloud_accounts.js';

// fakeCard is the part of an element the module reads and writes.
function fakeCard(attributes) {
  const values = { ...attributes };
  return {
    hasAttribute: (name) => Object.prototype.hasOwnProperty.call(values, name),
    getAttribute: (name) => (Object.prototype.hasOwnProperty.call(values, name) ? values[name] : null),
    setAttribute: (name, value) => {
      values[name] = value;
    },
  };
}

// fakeRoot is a document or a fragment whose cards are the given ones.
function fakeRoot(cards) {
  return { querySelectorAll: () => cards };
}

function fakeWindow() {
  const opened = [];
  return { opened, open: (...args) => opened.push(args) };
}

test('only https sign-in pages are opened', () => {
  assert.equal(isHTTPS('https://accounts.google.com/o/oauth2/auth?x=1'), true);
  assert.equal(isHTTPS('http://127.0.0.1/callback'), false);
  assert.equal(isHTTPS('javascript:alert(1)'), false);
  assert.equal(isHTTPS('not a url'), false);
});

test('a card with a sign-in page is opened once, in a new tab without a link back to the page', () => {
  const card = fakeCard({ [OPEN_URL_ATTRIBUTE]: 'https://login.example.com/auth' });
  const win = fakeWindow();

  openSignIns(fakeRoot([card]), win);
  openSignIns(fakeRoot([card]), win);

  assert.deepEqual(win.opened, [['https://login.example.com/auth', '_blank', 'noopener,noreferrer']]);
});

test('a card without the attribute, or with an unsafe one, opens nothing', () => {
  const plain = fakeCard({ id: 'cloud-account-a' });
  const unsafe = fakeCard({ [OPEN_URL_ATTRIBUTE]: 'http://127.0.0.1/callback' });

  assert.deepEqual(signInCardsToOpen(fakeRoot([plain, unsafe])), []);
});

test('a card that was already opened is not listed again', () => {
  const card = fakeCard({ [OPEN_URL_ATTRIBUTE]: 'https://login.example.com/auth', 'data-cloud-opened': 'true' });
  assert.deepEqual(signInCardsToOpen(fakeRoot([card])), []);
});

// fakeBot is a bot checkbox: value is its bot, checked is what the user sees, defaultChecked is what the server rendered.
function fakeBot(checked, defaultChecked, value = 'bot-1') {
  return { checked, defaultChecked, value, matches: (selector) => selector === 'input[type="checkbox"][name="bot"]' };
}

test('a bot the user changed is kept against a refresh that has nothing new for it', () => {
  assert.equal(keepsUnsavedBot(fakeBot(false, true), fakeBot(true, true)), true);
});

test('a bot the server changed meanwhile is morphed, even when the user changed it too', () => {
  assert.equal(keepsUnsavedBot(fakeBot(false, true), fakeBot(true, false)), false);
});

test('a changed checkbox is not kept over a different bot', () => {
  assert.equal(keepsUnsavedBot(fakeBot(false, true, 'bot-1'), fakeBot(true, true, 'bot-2')), false);
});

test('an unchanged bot, or any other node, is morphed as usual', () => {
  assert.equal(keepsUnsavedBot(fakeBot(true, true), fakeBot(true, true)), false);
  assert.equal(keepsUnsavedBot({ checked: false, defaultChecked: true, matches: () => false }, fakeBot(true, true)), false);
});

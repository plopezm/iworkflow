// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { focusAfterSwap, holdsOpenQuestion, isOwnHistoryRequest, CONFIRM_QUESTION, HEADING } from './changes_focus.js';

const confirmGet = '/bots/bot/b1/changes/c1/confirm';
const revert = '/bots/bot/b1/changes/c1/revert';
const screen = '/bots/bot/b1/changes/screen';

// Asking to undo removes the button that was focused: the focus goes to the question the panel opens with, so a screen reader
// reads what the undo does.
test('asking to undo moves the focus to the confirmation question when the focus was lost', () => {
  assert.equal(focusAfterSwap({ path: confirmGet, focusLost: true }), CONFIRM_QUESTION);
});

// Cancelling or undoing replaces the panel: the focus goes to the heading of the history, where the outcome is announced.
test('cancelling or undoing moves the focus to the heading when the focus was lost', () => {
  assert.equal(focusAfterSwap({ path: screen, focusLost: true }), HEADING);
  assert.equal(focusAfterSwap({ path: revert, focusLost: true }), HEADING);
});

// A focus that is somewhere already is never moved: the user may be using another control.
test('a swap that leaves the focus where it is moves nothing', () => {
  assert.equal(focusAfterSwap({ path: confirmGet, focusLost: false }), null);
  assert.equal(focusAfterSwap({ path: revert, focusLost: false }), null);
});

test('other requests move nothing', () => {
  assert.equal(focusAfterSwap({ path: '/bots/bot/b1/schedules/live', focusLost: true }), null);
  assert.equal(focusAfterSwap({ path: '', focusLost: true }), null);
});

// A row of the history as the morph sees it: an element with its change id, and whether an undo question is open in it.
const row = (id, asking) => ({
  nodeType: 1,
  hasAttribute: (name) => name === 'data-change',
  getAttribute: (name) => (name === 'data-change' ? id : null),
  querySelector: (selector) => (selector === '[data-change-confirm]' && asking ? {} : null),
});

// The history's own requests are the ones that answer the question on screen: their answer replaces it.
test('the history own requests are the question, the undo and the screen', () => {
  assert.equal(isOwnHistoryRequest(confirmGet), true);
  assert.equal(isOwnHistoryRequest(revert), true);
  assert.equal(isOwnHistoryRequest(screen), true);
  assert.equal(isOwnHistoryRequest('/bots/bot/b1/memory/save'), false);
  assert.equal(isOwnHistoryRequest(''), false);
});

// PRESERVE the question: a refresh from another action (a memory or a skill saved meanwhile) keeps an open question as it is.
test('a refresh from another action keeps the row whose undo question is open', () => {
  assert.equal(holdsOpenQuestion(row('c1', true), row('c1', false), false), true);
});

// The history's own answers replace the question: cancelling and undoing must still show the row as it is now.
test('the history own answers still replace an open question', () => {
  assert.equal(holdsOpenQuestion(row('c1', true), row('c1', false), true), false);
});

test('a row that is not asking, or whose new version asks too, morphs as usual', () => {
  assert.equal(holdsOpenQuestion(row('c1', false), row('c1', false), false), false);
  assert.equal(holdsOpenQuestion(row('c1', true), row('c1', true), false), false);
});

test('only the row with the same change id is held', () => {
  assert.equal(holdsOpenQuestion(row('c1', true), row('c2', false), false), false);
  assert.equal(holdsOpenQuestion('not an element', row('c1', false), false), false);
});

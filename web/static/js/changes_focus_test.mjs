// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { focusAfterSwap, CONFIRM_QUESTION, HEADING } from './changes_focus.js';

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

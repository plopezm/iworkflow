// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { focusAfterSwap, NAME_FIELD, CREATE_BUTTON } from './schedules_focus.js';

const editorGet = '/bots/bot/b1/schedules/editor';
const save = '/bots/bot/b1/schedules/save';

test('opening the editor moves the focus to its name field', () => {
  assert.equal(focusAfterSwap({ path: editorGet, editorOpen: true, focusLost: true }), NAME_FIELD);
});

// htmx settles a swap a moment after it inserts the editor. Focus the user gave to another field meanwhile (typing into the
// instruction, say) is theirs: the rule moves the focus only when it was lost with the replaced element.
test('an editor that settles while the user is already typing in another field keeps that focus', () => {
  assert.equal(focusAfterSwap({ path: editorGet, editorOpen: true, focusLost: false }), null);
  assert.equal(focusAfterSwap({ path: save, editorOpen: true, focusLost: false }), null);
});

test('a refused save keeps the focus in the editor, on its name field', () => {
  assert.equal(focusAfterSwap({ path: save, editorOpen: true, focusLost: true }), NAME_FIELD);
});

test('cancelling the editor returns the focus to the new-schedule button, when the focus was lost', () => {
  assert.equal(focusAfterSwap({ path: '/bots/bot/b1/schedules/screen', editorOpen: false, focusLost: true }), CREATE_BUTTON);
});

test('a swap that leaves the focus where it is moves nothing', () => {
  assert.equal(focusAfterSwap({ path: '/bots/bot/b1/schedules/screen', editorOpen: false, focusLost: false }), null);
});

test('a saved schedule, an action and the history refresh move nothing', () => {
  assert.equal(focusAfterSwap({ path: save, editorOpen: false, focusLost: true }), null);
  assert.equal(focusAfterSwap({ path: '/bots/bot/b1/schedules/s1/pause', editorOpen: false, focusLost: true }), null);
  assert.equal(focusAfterSwap({ path: '/bots/bot/b1/schedules/live', editorOpen: false, focusLost: true }), null);
});

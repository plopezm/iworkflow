// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { chatFocusTarget, isSendKey, COMPOSER_INPUT, CONVERSATION_HEADING } from './chat_screen.js';

const base = '/bots/bot/b1/chat';

test('sending a message puts the focus back in the composer, whatever it was on', () => {
  assert.equal(chatFocusTarget({ path: `${base}/send`, focusLost: false }), COMPOSER_INPUT);
  assert.equal(chatFocusTarget({ path: `${base}/send`, focusLost: true }), COMPOSER_INPUT);
});

test('a stop that removed the focused button returns the focus to the composer; one that kept it moves nothing', () => {
  assert.equal(chatFocusTarget({ path: `${base}/s1/stop`, focusLost: true }), COMPOSER_INPUT);
  assert.equal(chatFocusTarget({ path: `${base}/s1/stop`, focusLost: false }), null);
});

test('a poll moves the focus only when the focused element of the log was replaced', () => {
  assert.equal(chatFocusTarget({ path: `${base}/live?session=s1`, focusLost: true, lostFromLog: true }), COMPOSER_INPUT);
  assert.equal(chatFocusTarget({ path: `${base}/live?session=s1`, focusLost: true, lostFromLog: false }), null);
  assert.equal(chatFocusTarget({ path: `${base}/live?session=s1`, focusLost: false, lostFromLog: false }), null);
});

test('switching the conversation with the focus lost moves it to the conversation heading', () => {
  assert.equal(chatFocusTarget({ path: `${base}/screen?session=s2`, focusLost: true }), CONVERSATION_HEADING);
  assert.equal(chatFocusTarget({ path: `${base}/screen`, focusLost: false }), null);
});

test('Enter sends; Shift+Enter, IME composition and other keys do not', () => {
  assert.equal(isSendKey({ key: 'Enter', shiftKey: false, isComposing: false, keyCode: 13 }), true);
  assert.equal(isSendKey({ key: 'Enter', shiftKey: true, isComposing: false, keyCode: 13 }), false);
  assert.equal(isSendKey({ key: 'Enter', shiftKey: false, isComposing: true, keyCode: 229 }), false);
  assert.equal(isSendKey({ key: 'a', shiftKey: false, isComposing: false, keyCode: 65 }), false);
});

// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { FIRST_RUN_ANSWERED_EVENT, MODE_PROMPT_PATH, modePromptAnswered, wire } from './first_run.js';

const modeAnswer = { successful: true, requestConfig: { verb: 'post', path: MODE_PROMPT_PATH } };

test('a stored answer to the mode prompt is an answer', () => {
  assert.equal(modePromptAnswered(modeAnswer), true);
  assert.equal(modePromptAnswered({ ...modeAnswer, requestConfig: { verb: 'POST', path: MODE_PROMPT_PATH } }), true);
});

test('a failed answer, another request or a load of the prompt is not an answer', () => {
  assert.equal(modePromptAnswered({ ...modeAnswer, successful: false }), false);
  assert.equal(modePromptAnswered({ successful: true, requestConfig: { verb: 'get', path: MODE_PROMPT_PATH } }), false);
  assert.equal(modePromptAnswered({ successful: true, requestConfig: { verb: 'post', path: '/bots/search-consent' } }), false);
  assert.equal(modePromptAnswered(undefined), false);
});

test('the answer is announced once on the body, and nothing else is', () => {
  const body = new EventTarget();
  wire(body);
  let announced = 0;
  body.addEventListener(FIRST_RUN_ANSWERED_EVENT, () => { announced += 1; });

  body.dispatchEvent(new CustomEvent('htmx:afterRequest', { detail: { successful: true, requestConfig: { verb: 'get', path: '/x' } } }));
  assert.equal(announced, 0);

  body.dispatchEvent(new CustomEvent('htmx:afterRequest', { detail: modeAnswer }));
  assert.equal(announced, 1);
});

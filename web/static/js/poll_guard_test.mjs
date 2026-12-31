// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { installPollGuard, shouldApplyPollReply } from './poll_guard.js';

// A file editor as the DOM shows it: a poll element inside the form that holds the textarea.
function editor(text) {
  const area = { name: 'content', value: text, defaultValue: text };
  const form = { querySelector: (selector) => (selector === 'textarea[name="content"]' ? area : null) };
  const poll = {
    hasAttribute: (name) => name === 'data-poll-guard',
    closest: (selector) => (selector === 'form' ? form : null),
  };
  return { area, poll };
}

// htmx fires htmx:beforeSwap on the swap target (the status element named by hx-target), so detail.elt is that element
// and the polling element only comes as detail.requestConfig.elt (htmx.min.js: ae() sets detail.elt, issueAjaxRequest
// builds requestConfig with elt: the triggering element).
const STATUS = { name: 'status' };

function harness() {
  const target = new EventTarget();
  installPollGuard(target);
  const send = (type, elt) => target.dispatchEvent(new CustomEvent(type, { detail: { elt } }));
  const swap = (requestElt) => {
    const detail = { elt: STATUS, requestConfig: { elt: requestElt }, shouldSwap: true };
    const event = new CustomEvent('htmx:beforeSwap', { detail });
    target.dispatchEvent(event);
    return event.detail.shouldSwap;
  };
  return { send, swap };
}

test('a reply is applied when the text did not change since the poll was sent', () => {
  const { area, poll } = editor('draft');
  const { send, swap } = harness();

  send('htmx:beforeRequest', poll);
  assert.equal(swap(poll), true);
  assert.equal(area.value, 'draft');
});

test('a reply is refused when the user typed after the poll was sent, so the text is kept', () => {
  const { area, poll } = editor('draft');
  const { send, swap } = harness();

  send('htmx:beforeRequest', poll);
  area.value = 'draft plus what I typed';
  assert.equal(swap(poll), false);
  assert.equal(area.value, 'draft plus what I typed');
});

test('the next poll, sent after the typing, applies its reply again', () => {
  const { area, poll } = editor('draft');
  const { send, swap } = harness();

  send('htmx:beforeRequest', poll);
  area.value = 'typed';
  assert.equal(swap(poll), false);

  send('htmx:beforeRequest', poll);
  assert.equal(swap(poll), true);
});

test('requests that are not polls of a guarded editor are never touched', () => {
  const { area } = editor('draft');
  const other = { hasAttribute: () => false, closest: () => null };
  const { send, swap } = harness();

  send('htmx:beforeRequest', other);
  area.value = 'typed';
  assert.equal(swap(other), true);
});

test('a poll whose editor is gone is applied as before, since there is no text to protect', () => {
  const poll = { hasAttribute: (name) => name === 'data-poll-guard', closest: () => null };
  const { send, swap } = harness();

  send('htmx:beforeRequest', poll);
  assert.equal(swap(poll), true);
});

test('shouldApplyPollReply applies the reply only to the text that was sent', () => {
  assert.equal(shouldApplyPollReply('a', 'a'), true);
  assert.equal(shouldApplyPollReply('a', 'ab'), false);
});

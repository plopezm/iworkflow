// Run with: node --test web/static/js/
// The btw forms never submit natively: before htmx binds them, Enter would reload the page and put the question in the URL.
import test from 'node:test';
import assert from 'node:assert/strict';
import { installBtw, stopNativeBtwSubmit } from './btw.js';

function submitEvent(matches) {
  const event = { target: { matches: (selector) => matches.includes(selector) }, defaultPrevented: false, prevented: 0 };
  event.preventDefault = () => {
    event.prevented += 1;
    event.defaultPrevented = true;
  };
  return event;
}

test('a btw form submit is cancelled, so a native GET cannot carry the question in the URL', () => {
  const event = submitEvent(['[data-btw-form]']);

  assert.equal(stopNativeBtwSubmit(event), true);
  assert.equal(event.prevented, 1);
});

test('the guard leaves the submits of other forms alone', () => {
  const event = submitEvent([]);

  assert.equal(stopNativeBtwSubmit(event), false);
  assert.equal(event.prevented, 0);
});

test('installBtw listens for submit in the capture phase, before htmx handles the form', () => {
  const listeners = [];
  const doc = {
    addEventListener(type, listener, capture) {
      listeners.push({ type, listener, capture });
    },
  };

  installBtw(doc);

  const submit = listeners.find((entry) => entry.type === 'submit');
  assert.ok(submit, 'a submit listener is installed');
  assert.equal(submit.capture, true);
  assert.equal(submit.listener, stopNativeBtwSubmit);
});

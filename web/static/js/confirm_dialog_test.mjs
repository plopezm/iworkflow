// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { setupConfirmDialog } from './confirm_dialog.js';

function fakeRoot() {
  const listeners = {};
  return {
    body: { addEventListener: (type, listener) => { listeners[type] = listener; } },
    dispatch: (type, event) => listeners[type](event),
  };
}

function confirmEvent(question) {
  const event = { detail: { question, issued: 0, issueRequest() { this.issued += 1; } }, defaultPrevented: false };
  event.preventDefault = () => { event.defaultPrevented = true; };
  return event;
}

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

test('a request with hx-confirm is held and asked in the dialog, never window.confirm', async () => {
  const root = fakeRoot();
  const asked = [];
  setupConfirmDialog(root, async (question) => { asked.push(question); return true; });
  const event = confirmEvent('Merge this task?');

  root.dispatch('htmx:confirm', event);
  await tick();

  assert.equal(event.defaultPrevented, true);
  assert.deepEqual(asked, ['Merge this task?']);
  assert.equal(event.detail.issued, 1, 'the request resumes once the user confirms');
});

test('cancelling the dialog never sends the request', async () => {
  const root = fakeRoot();
  setupConfirmDialog(root, async () => false);
  const event = confirmEvent('Merge this task?');

  root.dispatch('htmx:confirm', event);
  await tick();

  assert.equal(event.defaultPrevented, true);
  assert.equal(event.detail.issued, 0);
});

test('a request without hx-confirm is left alone', async () => {
  const root = fakeRoot();
  setupConfirmDialog(root, async () => { throw new Error('must not ask'); });
  const event = confirmEvent('');

  root.dispatch('htmx:confirm', event);
  await tick();

  assert.equal(event.defaultPrevented, false);
  assert.equal(event.detail.issued, 0);
});

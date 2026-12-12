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

// A minimal DOM: just what confirmInDialog builds and wires.
function fakeDom() {
  const make = (tag) => {
    const el = { tag, children: [], attrs: {}, listeners: {}, removed: false, className: '', textContent: '' };
    el.focus = () => {};
    el.append = (...kids) => { el.children.push(...kids); };
    el.setAttribute = (k, v) => { el.attrs[k] = v; };
    el.addEventListener = (type, fn) => { el.listeners[type] = fn; };
    return el;
  };
  const body = make('body');
  body.getAttribute = (name) => ({ 'data-confirm-ok': 'Confirmar', 'data-confirm-cancel': 'Cancelar' })[name] || null;
  const root = { body, dialogs: [], createElement: (tag) => {
    const el = make(tag);
    if (tag === 'dialog') {
      el.showModal = () => { el.open = true; };
      el.close = () => { el.open = false; el.listeners.close(); };
      el.remove = () => { el.removed = true; };
      root.dialogs.push(el);
    }
    return el;
  } };
  return root;
}

const find = (el, action) => (el.attrs && el.attrs['data-confirm-action'] === action ? el
  : el.children.map((c) => find(c, action)).find(Boolean));

test('the dialog shows the question with the translated buttons and resolves true on submit', async () => {
  const { confirmInDialog } = await import('./confirm_dialog.js');
  const root = fakeDom();
  const answer = confirmInDialog('Merge this task?', root);
  const dialog = root.dialogs[0];
  const form = dialog.children[0];
  assert.equal(dialog.open, true);
  assert.equal(form.children[0].textContent, 'Merge this task?');
  assert.equal(find(dialog, 'ok').textContent, 'Confirmar');
  assert.equal(find(dialog, 'cancel').textContent, 'Cancelar');
  form.listeners.submit();
  dialog.close();
  assert.equal(await answer, true);
  assert.equal(dialog.removed, true, 'the dialog is removed once closed');
});

test('the dialog resolves false when it closes without a submit (Cancel, Escape or backdrop)', async () => {
  const { confirmInDialog } = await import('./confirm_dialog.js');
  const root = fakeDom();
  const answer = confirmInDialog('Merge this task?', root);
  find(root.dialogs[0], 'cancel').listeners.click();
  assert.equal(await answer, false);
  assert.equal(root.dialogs[0].removed, true);
});

test('a dialog that cannot be shown never sends the request and does not leave a rejection unhandled', async () => {
  const root = fakeRoot();
  setupConfirmDialog(root, async () => { throw new Error('showModal failed'); });
  const event = confirmEvent('Merge this task?');
  const logged = [];
  const original = console.error;
  console.error = (...args) => logged.push(args);
  try {
    root.dispatch('htmx:confirm', event);
    await tick();
  } finally {
    console.error = original;
  }
  assert.equal(event.detail.issued, 0);
  assert.equal(logged.length, 1);
});

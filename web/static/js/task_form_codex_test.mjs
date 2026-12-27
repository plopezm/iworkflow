// Run with: node --test web/static/js/
// The view mode of a task form offers no chat for codex, which has no chat yet: the chat choice is hidden and disabled, and a
// chat selection moves to terminal. Other runtimes get the choice back as it was.
import test from 'node:test';
import assert from 'node:assert/strict';

// The task form script installs its listeners on the document when it is imported, so the stand-in is set first.
globalThis.document = { addEventListener() {}, querySelectorAll: () => [] };
const { storedDefaultRuntime, syncCodexViewMode } = await import('./task_form.js');

// fakeForm is a form with its view mode select, whose chat and terminal options are stand-ins with the flags the script sets.
function fakeForm(viewValue) {
  const options = {
    chat: { value: 'chat', hidden: false, disabled: false },
    terminal: { value: 'terminal', hidden: false, disabled: false },
  };
  const view = { value: viewValue, options, querySelector: undefined };
  view.querySelector = (selector) => (selector === 'option[value="chat"]' ? options.chat : null);
  const form = { querySelector: (selector) => (selector === 'select[name="view_mode"]' ? view : null) };
  return { form, view, options };
}

test('codex hides and disables the chat choice, and moves a chat selection to terminal', () => {
  const { form, view, options } = fakeForm('chat');

  syncCodexViewMode({ value: 'codex', form });

  assert.equal(options.chat.hidden, true);
  assert.equal(options.chat.disabled, true);
  assert.equal(view.value, 'terminal');
  assert.equal(options.terminal.disabled, false);
});

test('codex keeps a terminal or default selection as it is', () => {
  const { form, view, options } = fakeForm('');

  syncCodexViewMode({ value: 'codex', form });

  assert.equal(options.chat.hidden, true);
  assert.equal(view.value, '');
});

test('another runtime gives the chat choice back and keeps the selection', () => {
  const { form, view, options } = fakeForm('chat');
  syncCodexViewMode({ value: 'codex', form });

  syncCodexViewMode({ value: 'pi', form });

  assert.equal(options.chat.hidden, false);
  assert.equal(options.chat.disabled, false);
  assert.equal(view.value, 'terminal', 'the terminal the codex rule moved to stays selected');
});

test('a select outside a form, or with no view mode, changes nothing', () => {
  assert.doesNotThrow(() => syncCodexViewMode({ value: 'codex', form: null }));
  assert.doesNotThrow(() => syncCodexViewMode({ value: 'codex', form: { querySelector: () => null } }));
});

test('a blank agent selection that is the default codex hides the chat choice too', () => {
  const { form, view, options } = fakeForm('chat');

  syncCodexViewMode({ value: '', form }, 'codex');

  assert.equal(options.chat.hidden, true);
  assert.equal(view.value, 'terminal');
});

test('a blank agent selection whose default is not codex keeps the chat choice', () => {
  const { form, options } = fakeForm('');

  syncCodexViewMode({ value: '', form }, 'pi');

  assert.equal(options.chat.hidden, false);
});

test('the stored default agent is the runtime select of the global agent bar', () => {
  const doc = { querySelector: (selector) => (selector === '#agent-settings-bar select[hx-post="/agent-settings/runtime"]' ? { value: 'codex' } : null) };

  assert.equal(storedDefaultRuntime(doc), 'codex');
  assert.equal(storedDefaultRuntime({ querySelector: () => null }), '', 'no bar means no default');
});

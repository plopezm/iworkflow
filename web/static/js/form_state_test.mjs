// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { PANE_SELECTOR, createFieldKeeper, dirtyFields, formControlsOf, panesToHold, restoreDirtyFields } from './form_state.js';
import * as formState from './form_state.js';

// A fake control view (what formControlsOf returns): the element it stands for records the change events and focus.
function control(name, extra = {}) {
  const element = {
    name,
    focused: 0,
    dispatched: [],
    dispatchEvent(event) { this.dispatched.push(event.type); return true; },
    focus() { this.focused += 1; },
    closest: (selector) => (extra.inPlaceholder && selector === '[hx-trigger="load"]' ? {} : null),
    getAttribute: (name) => (name === 'hx-trigger' && extra.hxChange ? 'change' : null),
  };
  return {
    name,
    element,
    checkable: extra.checkable ?? false,
    checked: extra.checked ?? false,
    defaultChecked: extra.defaultChecked ?? false,
    value: extra.value ?? '',
    defaultValue: extra.defaultValue ?? '',
    hasOption: extra.options ? (value) => extra.options.includes(value) : undefined,
    // A control inside a placeholder that loads its content (hx-trigger="load") is not final yet.
    inPlaceholder: extra.inPlaceholder ?? false,
    hxChange: extra.hxChange ?? false,
  };
}

// A fake pane: its controls are the views handed to the keeper through controlsOf.
function pane(id, path, controls) {
  return { dataset: { tabId: id, path }, controls };
}

const controlsOf = (p) => p.controls;

test('a changed field is captured by name and occurrence, and a field at its default is not', () => {
  const controls = [
    control('title', { value: 'Hola' }),
    control('start_now', { checkable: true, checked: false, defaultChecked: true }),
    control('title', { value: '' }),
    control('project_id', { checkable: true, checked: true, defaultChecked: true }),
  ];
  assert.deepEqual(dirtyFields(controls), [
    { name: 'title', index: 0, value: 'Hola' },
    { name: 'start_now', index: 0, checked: false },
  ]);
});

test('restoreDirtyFields puts the values back on the same fields only, and keeps a server choice a select does not offer', () => {
  const fresh = [control('title'), control('priority', { value: 'normal', options: ['normal', 'high'] })];
  restoreDirtyFields(fresh, [
    { name: 'title', index: 0, value: 'Texto' },
    { name: 'priority', index: 0, value: 'urgent' },
    { name: 'gone', index: 0, value: 'x' },
  ]);
  assert.equal(fresh[0].value, 'Texto');
  assert.equal(fresh[1].value, 'normal');
});

test('formControlsOf reads inputs, textareas and selects, and skips hidden and button inputs', () => {
  const nodes = [
    { tagName: 'INPUT', name: 'a', type: 'text', value: '', defaultValue: '', checked: false, defaultChecked: false },
    { tagName: 'INPUT', name: 'h', type: 'hidden', value: '', defaultValue: '' },
    { tagName: 'BUTTON', name: 'b', type: 'submit', value: '', defaultValue: '' },
    { tagName: 'TEXTAREA', name: 'p', type: 'textarea', value: 'x', defaultValue: '' },
  ];
  const root = { querySelectorAll: () => nodes };
  assert.deepEqual(formControlsOf(root).map((c) => c.name), ['a', 'p']);
});

test('a held value is put back on a field that a morph re-rendered empty, and a dependent field follows once it appears', () => {
  const keeper = createFieldKeeper({ controlsOf });
  keeper.hold(pane('7', '/board/x/new', [control('title', { value: 'Hola' }), control('workspace_id', { value: 'w2' })]));

  // The re-rendered pane: the title is back, the workspace select arrives later from a slot.
  const after = pane('7', '/board/x/new', [control('title')]);
  keeper.apply(after);
  assert.equal(after.controls[0].value, 'Hola');

  const loaded = pane('7', '/board/x/new', [control('workspace_id', { value: '', options: ['w1', 'w2'] })]);
  keeper.apply(loaded);
  assert.equal(loaded.controls[0].value, 'w2');
  assert.deepEqual(loaded.controls[0].element.dispatched, ['change'], 'a restored choice dispatches change so its dependents reload');
});

test('a value the user changed after the pane came back is not overwritten by the held one', () => {
  const keeper = createFieldKeeper({ controlsOf });
  keeper.hold(pane('7', '/p', [control('title', { value: 'Hola' })]));
  const after = pane('7', '/p', [control('title', { value: 'Otra cosa' })]);
  keeper.apply(after);
  assert.equal(after.controls[0].value, 'Otra cosa');
});

test('a value the user edited is released, so it is not restored again', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const held = pane('7', '/p', [control('title', { value: 'Hola' })]);
  keeper.hold(held);
  keeper.release(held, held.controls[0].element);
  const again = pane('7', '/p', [control('title')]);
  keeper.apply(again);
  assert.equal(again.controls[0].value, '');
  assert.equal(keeper.size(), 0);
});

test('a pane that now shows another path drops what was held for its tab', () => {
  const keeper = createFieldKeeper({ controlsOf });
  keeper.hold(pane('7', '/a', [control('title', { value: 'Hola' })]));
  const other = pane('7', '/b', [control('title')]);
  keeper.apply(other);
  assert.equal(other.controls[0].value, '');
  assert.equal(keeper.size(), 0);
});

test('a checkbox and a select are restored like a text field', () => {
  const keeper = createFieldKeeper({ controlsOf });
  keeper.hold(pane('7', '/p', [
    control('start_now', { checkable: true, checked: false, defaultChecked: true }),
    control('priority', { value: 'high', defaultValue: 'normal', options: ['normal', 'high'] }),
  ]));
  const after = pane('7', '/p', [
    control('start_now', { checkable: true, checked: true, defaultChecked: true }),
    control('priority', { value: 'normal', defaultValue: 'normal', options: ['normal', 'high'] }),
  ]);
  keeper.apply(after);
  assert.equal(after.controls[0].checked, false);
  assert.equal(after.controls[1].value, 'high');
});

test('the focused field is focused again once the pane is back, when nothing else has the focus', () => {
  const keeper = createFieldKeeper({ controlsOf, focusFree: () => true });
  const held = pane('7', '/p', [control('title', { value: 'Hola' })]);
  keeper.hold(held, held.controls[0].element);
  const after = pane('7', '/p', [control('title')]);
  keeper.apply(after);
  assert.equal(after.controls[0].element.focused, 1);
});

test('the focus is not taken while the user is focused elsewhere', () => {
  const keeper = createFieldKeeper({ controlsOf, focusFree: () => false });
  const held = pane('7', '/p', [control('title', { value: 'Hola' })]);
  keeper.hold(held, held.controls[0].element);
  const after = pane('7', '/p', [control('title')]);
  keeper.apply(after);
  assert.equal(after.controls[0].element.focused, 0);
});

test('applyAll restores every held pane that is still on screen and forgets the ones that are gone', () => {
  const keeper = createFieldKeeper({ controlsOf });
  keeper.hold(pane('7', '/p', [control('title', { value: 'Hola' })]));
  keeper.hold(pane('8', '/q', [control('title', { value: 'Adiós' })]));
  const live = { 7: pane('7', '/p', [control('title')]) };
  keeper.applyAll((id) => live[id] ?? null);
  assert.equal(live[7].controls[0].value, 'Hola');
  assert.equal(keeper.size(), 0, 'the value is restored and consumed; the pane 8 is gone, so its held values are dropped');
});

test('a pane with nothing held is left as it is', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const p = pane('9', '/p', [control('title', { value: 'x' })]);
  keeper.apply(p);
  assert.equal(p.controls[0].value, 'x');
  assert.equal(keeper.size(), 0);
});

test('a held value is consumed once it is restored: a later change of the same field by the server or a picker is not overwritten', () => {
  const keeper = createFieldKeeper({ controlsOf });
  keeper.hold(pane('7', '/new', [control('path', { value: '/a' })]));
  const first = pane('7', '/new', [control('path')]);
  keeper.apply(first);
  assert.equal(first.controls[0].value, '/a');
  // The picker answers with another path, rendered as the new default of a re-rendered field.
  const second = pane('7', '/new', [control('path', { value: '/b', defaultValue: '/b' })]);
  keeper.apply(second);
  assert.equal(second.controls[0].value, '/b');
  assert.equal(keeper.size(), 0);
});

test('a value restored into a control inside a loading placeholder is held until the loaded control gets it', () => {
  const keeper = createFieldKeeper({ controlsOf });
  keeper.hold(pane('7', '/new', [control('base_branch', { value: 'develop' })]));
  const placeholder = pane('7', '/new', [control('base_branch', { value: '', options: ['main', 'develop'], inPlaceholder: true })]);
  keeper.apply(placeholder);
  assert.equal(placeholder.controls[0].value, 'develop');
  assert.equal(keeper.size(), 1, 'the placeholder is not the final control');
  const loaded = pane('7', '/new', [control('base_branch', { value: 'main', defaultValue: 'main', options: ['main', 'develop'] })]);
  keeper.apply(loaded);
  assert.equal(loaded.controls[0].value, 'develop');
  assert.equal(keeper.size(), 0);
});

test('a swap captures the panes it replaces: a pane itself, or every pane of the dock; a swap inside a pane captures nothing', () => {
  const first = { dataset: { tabId: '1' } };
  const second = { dataset: { tabId: '2' } };
  const panel = { id: '', matches: (selector) => selector === PANE_SELECTOR, querySelectorAll: () => [] };
  const dock = { id: 'dock', matches: () => false, querySelectorAll: (selector) => (selector === PANE_SELECTOR ? [first, second] : []) };
  const insidePane = { id: '', matches: () => false, querySelectorAll: () => [] };
  assert.deepEqual(panesToHold(panel), [panel]);
  assert.deepEqual(panesToHold(dock), [first, second]);
  assert.deepEqual(panesToHold(insidePane), [], 'a search result or a picker of a pane must not be replaced by values typed before');
  assert.deepEqual(panesToHold(null), []);
});

test('a field the user chose is kept across a re-render even when the server now renders that choice as its default', () => {
  // A branch refresh that carried the choice rendered it as the default of the select: the value is no longer "dirty" by
  // comparison with the default, yet the user chose it and a re-created pane renders the blank default.
  const keeper = createFieldKeeper({ controlsOf });
  const original = pane('7', '/new', [control('base_branch', { value: 'develop', defaultValue: 'develop', options: ['', 'develop'] })]);
  keeper.touch(original, original.controls[0].element);
  keeper.hold(original);
  const fresh = pane('7', '/new', [control('base_branch', { value: '', defaultValue: '', options: ['', 'develop'] })]);
  keeper.apply(fresh);
  assert.equal(fresh.controls[0].value, 'develop');
});

test('a choice already held is not replaced by what a re-render left in the control (a second swap before the first one settles)', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const first = pane('7', '/p', [control('title', { value: 'Hola' })]);
  keeper.touch(first, first.controls[0].element);
  keeper.hold(first);
  // The pane is morphed first: the title is back at its default, and a second swap captures the pane before it settles.
  const morphed = pane('7', '/p', [control('title', { value: '' })]);
  keeper.hold(morphed);
  const settled = pane('7', '/p', [control('title')]);
  keeper.apply(settled);
  assert.equal(settled.controls[0].value, 'Hola');
});

test('a choice that waits for an option its dependents load is followed by one change of the control they load from, even when that control already shows the choice', () => {
  // The create form re-rendered with the workspace already selected (the server rendered it), so no change is needed for the
  // workspace; its branch list is still the one of the default workspace, without the chosen branch.
  const keeper = createFieldKeeper({ controlsOf });
  const original = pane('7', '/new', [
    control('workspace_id', { value: 'w2', options: ['w1', 'w2'], hxChange: true }),
    control('base_branch', { value: 'develop', options: ['develop'] }),
  ]);
  keeper.touch(original, original.controls[0].element);
  keeper.touch(original, original.controls[1].element);
  keeper.hold(original);
  const rerendered = pane('7', '/new', [
    control('workspace_id', { value: 'w2', defaultValue: 'w2', options: ['w1', 'w2'], hxChange: true }),
    control('base_branch', { value: '', defaultValue: '', options: ['', 'main'] }),
  ]);
  keeper.apply(rerendered);
  assert.deepEqual(rerendered.controls[0].element.dispatched, ['change'], 'the control the dependents load from announces the choice once');
  // The branch list arrives with the chosen branch: it gets it.
  const loaded = pane('7', '/new', [
    control('workspace_id', { value: 'w2', defaultValue: 'w2', options: ['w1', 'w2'], hxChange: true }),
    control('base_branch', { value: '', defaultValue: '', options: ['', 'develop', 'main'] }),
  ]);
  keeper.apply(loaded);
  assert.equal(loaded.controls[1].value, 'develop');
  assert.deepEqual(rerendered.controls[0].element.dispatched, ['change'], 'it is announced once, not on every settle');
});

test('R3-001: a submit whose answer swaps the whole pane does not give the sent values back when it succeeds', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const inForm = (element) => element === sent.controls[0].element;
  keeper.touch(sent, sent.controls[0].element);
  // The request goes out, then its answer is swapped in: the pane is read before that swap, with the sent values still in it.
  keeper.beginSubmit(sent, inForm);
  keeper.endSubmit(sent, false);
  keeper.hold(sent, null, inForm);
  const answered = pane('7', '/new', [control('title', { value: '' })]);
  keeper.apply(answered);
  assert.equal(answered.controls[0].value, '');
  assert.equal(keeper.size(), 0);
});

test('R3-001: a swap of the pane while the submit is in flight does not read the sent values either', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const inForm = (element) => element === sent.controls[0].element;
  keeper.touch(sent, sent.controls[0].element);
  keeper.beginSubmit(sent, inForm);
  keeper.hold(sent);
  assert.equal(keeper.size(), 0, 'nothing of the submitted form is held while the request is out');
  keeper.endSubmit(sent, false);
  const answered = pane('7', '/new', [control('title', { value: '' })]);
  keeper.hold(sent, null, inForm);
  keeper.apply(answered);
  assert.equal(answered.controls[0].value, '');
});

test('a committed form keeps no touched field: after a successful submit the form rendered with its defaults is not filled again', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const original = pane('7', '/new', [control('title', { value: 'Hola' })]);
  keeper.touch(original, original.controls[0].element);
  keeper.beginSubmit(original, (element) => element === original.controls[0].element);
  keeper.endSubmit(original, false);
  // The committed form is rendered again with its defaults before the next re-render.
  original.controls[0].value = '';
  keeper.hold(original);
  const fresh = pane('7', '/new', [control('title')]);
  keeper.apply(fresh);
  assert.equal(fresh.controls[0].value, '');
});

test('fields outside the submitted form keep their values across its answer', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const title = control('title', { value: 'Hola' });
  const note = control('note', { value: 'Nota' });
  const sent = pane('7', '/new', [title, note]);
  keeper.touch(sent, title.element);
  keeper.touch(sent, note.element);
  const inForm = (element) => element === title.element;
  keeper.beginSubmit(sent, inForm);
  keeper.endSubmit(sent, false);
  keeper.hold(sent, null, inForm);
  const answered = pane('7', '/new', [control('title'), control('note')]);
  keeper.apply(answered);
  assert.equal(answered.controls[0].value, '');
  assert.equal(answered.controls[1].value, 'Nota');
});

test('a validation error gives the sent values back where the server renders the control blank', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const inForm = (element) => element === sent.controls[0].element;
  keeper.touch(sent, sent.controls[0].element);
  keeper.beginSubmit(sent, inForm);
  keeper.endSubmit(sent, true);
  keeper.hold(sent, null, inForm);
  const answered = pane('7', '/new', [control('title', { value: '' })]);
  keeper.apply(answered);
  assert.equal(answered.controls[0].value, 'Hola');
});

test('a validation error that renders a value of its own keeps the server value', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const inForm = (element) => element === sent.controls[0].element;
  keeper.touch(sent, sent.controls[0].element);
  keeper.beginSubmit(sent, inForm);
  keeper.endSubmit(sent, true);
  keeper.hold(sent, null, inForm);
  const answered = pane('7', '/new', [control('title', { value: 'Servidor', defaultValue: 'Servidor' })]);
  keeper.apply(answered);
  assert.equal(answered.controls[0].value, 'Servidor');
});

test('a validation error gives back a choice the server renders blank, even when the choice equals the default it had', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('base_branch', { value: 'develop', defaultValue: 'develop', options: ['', 'develop'] })]);
  const inForm = (element) => element === sent.controls[0].element;
  keeper.touch(sent, sent.controls[0].element);
  keeper.beginSubmit(sent, inForm);
  keeper.endSubmit(sent, true);
  keeper.hold(sent, null, inForm);
  const answered = pane('7', '/new', [control('base_branch', { value: '', defaultValue: '', options: ['', 'develop'] })]);
  keeper.apply(answered);
  assert.equal(answered.controls[0].value, 'develop');
});

test('a submit answered by a part of its pane (no swap of the pane) leaves nothing to refill', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/groups', [control('name', { value: 'Extra' })]);
  keeper.touch(sent, sent.controls[0].element);
  keeper.beginSubmit(sent, (element) => element === sent.controls[0].element);
  keeper.endSubmit(sent, false);
  // The answer swaps only the form: no hold, so the re-rendered blank field stays blank.
  const answered = pane('7', '/groups', [control('name', { value: '' })]);
  keeper.apply(answered);
  assert.equal(answered.controls[0].value, '');
  assert.equal(keeper.size(), 0);
});

test('a choice made on one path is not held for another path that reuses the same tab', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const first = pane('7', '/a', [control('priority', { value: 'high', defaultValue: 'high', options: ['normal', 'high'] })]);
  keeper.touch(first, first.controls[0].element);
  keeper.hold(pane('7', '/b', [control('priority', { value: 'normal', defaultValue: 'normal', options: ['normal', 'high'] })]));
  assert.equal(keeper.size(), 0, 'nothing is held for the other path');
});

test('a choice the server has since moved to another default is not written back over the newer value', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const original = pane('7', '/p', [control('priority', { value: 'high', defaultValue: 'high', options: ['normal', 'high', 'urgent'] })]);
  keeper.touch(original, original.controls[0].element);
  keeper.hold(original);
  // The server now renders another default and the select shows it: that newer value is the one to keep.
  const moved = pane('7', '/p', [control('priority', { value: 'urgent', defaultValue: 'urgent', options: ['normal', 'high', 'urgent'] })]);
  keeper.apply(moved);
  assert.equal(moved.controls[0].value, 'urgent');
});

test('a pick that differs from the server default is not written back once the server moves that default', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const options = ['normal', 'high', 'urgent'];
  const original = pane('7', '/p', [control('priority', { value: 'high', defaultValue: 'normal', options })]);
  keeper.touch(original, original.controls[0].element);
  keeper.hold(original);
  const moved = pane('7', '/p', [control('priority', { value: 'urgent', defaultValue: 'urgent', options })]);
  keeper.apply(moved);
  assert.equal(moved.controls[0].value, 'urgent');
});

// A fake DOM node for the request helpers: closest and contains follow the parent chain, as the browser ones do for these uses.
function domNode(tagName, { parent = null, attrs = {} } = {}) {
  return {
    tagName: tagName.toUpperCase(),
    parent,
    attrs,
    getAttribute: (name) => attrs[name] ?? null,
    closest(selector) {
      for (let node = this; node; node = node.parent) {
        if (selector === 'form' && node.tagName === 'FORM') return node;
        if (selector === '[hx-include]' && 'hx-include' in node.attrs) return node;
      }
      return null;
    },
    contains(other) {
      for (let node = other; node; node = node.parent) if (node === this) return true;
      return false;
    },
  };
}

test('R3-002: a submit whose request is aborted or times out is cleared by its own request end, so the next edit of its fields is held', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const request = {};
  keeper.touch(sent, sent.controls[0].element);
  keeper.beginSubmit(sent, (element) => element === sent.controls[0].element, request);
  // The request ends with no answer (htmx: afterRequest after sendAbort or timeout): nothing is swapped, the values stay as they are.
  keeper.endSubmit(null, false, request);
  // The user edits the same field again: the edit is taken, not ignored as part of the ended submit.
  sent.controls[0].value = 'Nueva';
  keeper.touch(sent, sent.controls[0].element);
  keeper.hold(sent);
  assert.equal(keeper.size(), 1);
  const rerendered = pane('7', '/new', [control('title')]);
  keeper.apply(rerendered);
  assert.equal(rerendered.controls[0].value, 'Nueva');
});

test('R3-002: the end of another request does not end a pending submit of the same pane', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const request = {};
  keeper.beginSubmit(sent, (element) => element === sent.controls[0].element, request);
  assert.equal(keeper.endSubmit(sent, false, {}), null, 'a request that is not the submit ends nothing');
  assert.notEqual(keeper.endSubmit(sent, false, request), null, 'the submit is still pending for its own request');
});

test('R3-003: a request sends its element, the form it is in and the targets of its hx-include; other controls of the pane are not sent', () => {
  const form = domNode('form');
  const title = domNode('input', { parent: form });
  const button = domNode('button', { parent: form });
  const note = domNode('input');
  const other = domNode('input');
  const sent = formState.sentControlsOf(button, () => []);
  assert.equal(sent(title), true, 'a control of the form is sent');
  assert.equal(sent(note), false);
  assert.equal(sent(other), false);
  const withInclude = formState.sentControlsOf(domNode('button', { attrs: { 'hx-include': '#note' } }), () => [note]);
  assert.equal(withInclude(note), true, 'a field named by hx-include is sent');
  assert.equal(withInclude(other), false);
});

test('R3-003: an hx-include inherited from an ancestor is resolved from the request element', () => {
  const holder = domNode('div', { attrs: { 'hx-include': '#note' } });
  const button = domNode('button', { parent: holder });
  const note = domNode('input');
  const calls = [];
  const sent = formState.sentControlsOf(button, (element, selector) => { calls.push([element, selector]); return [note]; });
  assert.deepEqual(calls.map(([element, selector]) => [element === button, selector]), [[true, '#note']]);
  assert.equal(sent(note), true);
});

test('R3-003: a control outside a form sends pane fields through hx-include: they are not written back after a successful answer, the other fields stay held', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const title = control('title', { value: 'Hola' });
  const note = control('note', { value: 'Nota' });
  const sent = pane('7', '/new', [title, note]);
  keeper.touch(sent, title.element);
  keeper.touch(sent, note.element);
  const request = { verb: 'post' };
  const button = domNode('button', { attrs: { 'hx-include': '#title' } });
  formState.beginRequestSubmit(keeper, { requestConfig: request, elt: button }, { paneOf: () => sent, findAll: () => [title.element] });
  // The success answer: beforeSwap settles the submit, then the pane is swapped in with the server's blank fields.
  const answered = keeper.endSubmit(sent, false, request);
  keeper.hold(sent, null, answered.inForm);
  const rerendered = pane('7', '/new', [control('title'), control('note')]);
  keeper.apply(rerendered);
  assert.equal(rerendered.controls[0].value, '', 'the sent field is not written back');
  assert.equal(rerendered.controls[1].value, 'Nota', 'the field the request did not send is kept');
});

test('R3-003: a GET request, or a non-GET request that sends no field of the pane, starts no submit', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const note = control('note', { value: 'Nota' });
  const sent = pane('7', '/new', [note]);
  keeper.touch(sent, note.element);
  const button = domNode('button');
  const options = { paneOf: () => sent, findAll: () => [] };
  const post = { verb: 'post' };
  assert.equal(formState.beginRequestSubmit(keeper, { requestConfig: { verb: 'get' }, elt: button }, options), null);
  assert.equal(formState.beginRequestSubmit(keeper, { requestConfig: post, elt: button }, options), null);
  assert.equal(keeper.endSubmit(sent, false, post), null);
  keeper.hold(sent);
  assert.equal(keeper.size(), 1, 'the field the request did not send is still held');
});

// ----- R3-001: includeTargets resolves hx-include the way htmx 2 does (ve and m in htmx.min.js) -----

const DOM_PRECEDING = 2;
const DOM_FOLLOWING = 4;

// A selector of these tests is a tag name, #id or [attribute], which is all the element tree below needs.
function matchesTree(node, selector) {
  const attribute = /^\[([\w-]+)\]$/.exec(selector);
  if (attribute) return attribute[1] in node.attrs;
  if (selector.startsWith('#')) return node.id === selector.slice(1);
  return node.tagName === selector.toUpperCase();
}

function flatten(node) {
  return [node, ...node.children.flatMap(flatten)];
}

// A small element tree with the DOM methods includeTargets and the request wiring read.
function treeNode(tag, { id = '', attrs = {}, parent = null } = {}) {
  const node = {
    tagName: tag.toUpperCase(),
    id,
    attrs,
    parent,
    children: [],
    listeners: new Map(),
    get parentElement() { return this.parent; },
    get nextElementSibling() { return this.parent?.children[this.parent.children.indexOf(this) + 1] ?? null; },
    get previousElementSibling() {
      const i = this.parent ? this.parent.children.indexOf(this) : 0;
      return i > 0 ? this.parent.children[i - 1] : null;
    },
    getAttribute(name) { return name in this.attrs ? this.attrs[name] : null; },
    hasAttribute(name) { return name in this.attrs; },
    closest(selector) {
      for (let n = this; n; n = n.parent) if (matchesTree(n, selector)) return n;
      return null;
    },
    querySelector(selector) { return this.querySelectorAll(selector)[0] ?? null; },
    querySelectorAll(selector) { return flatten(this).slice(1).filter((n) => matchesTree(n, selector)); },
    getRootNode() {
      let n = this;
      while (n.parent) n = n.parent;
      return n;
    },
    contains(other) { return flatten(this).includes(other); },
    compareDocumentPosition(other) {
      const order = flatten(this.getRootNode());
      return order.indexOf(other) < order.indexOf(this) ? DOM_PRECEDING : DOM_FOLLOWING;
    },
    addEventListener(type, listener) { this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]); },
    removeEventListener(type, listener) { this.listeners.set(type, (this.listeners.get(type) ?? []).filter((l) => l !== listener)); },
    // htmx dispatches on the element itself: its own listeners run, and the event reaches an ancestor only when it bubbles.
    fire(type, detail) { for (const listener of this.listeners.get(type) ?? []) listener({ type, detail }); },
  };
  if (parent) parent.children.push(node);
  return node;
}

test('R3-001: hx-include="this" inherited from an ancestor names that ancestor, so every field inside it is sent', () => {
  const section = treeNode('section');
  const holder = treeNode('div', { attrs: { 'hx-include': 'this' }, parent: section });
  const button = treeNode('button', { parent: holder });
  const note = treeNode('input', { parent: holder });
  const outside = treeNode('input', { parent: section });
  const targets = formState.includeTargets(button, 'this', holder);
  assert.equal(targets.length, 1);
  assert.equal(targets[0], holder, 'this is the element that declares the attribute, not the request element');
  const sent = formState.sentControlsOf(button);
  assert.equal(sent(note), true, 'a field inside the declaring ancestor is sent');
  assert.equal(sent(outside), false, 'a field outside it is not sent');
});

test('R3-001: "this" is special only as the whole value: in a list htmx resolves it as a selector, so the element is not included', () => {
  const row = treeNode('div');
  const button = treeNode('button', { parent: row });
  const note = treeNode('input', { id: 'note', parent: row });
  const targets = formState.includeTargets(button, 'this, #note', button);
  assert.equal(targets.length, 1);
  assert.equal(targets[0], note);
});

test('R3-001: "find X" is the first match inside the element, as htmx queries it, not every match', () => {
  const row = treeNode('div');
  const button = treeNode('button', { parent: row });
  const first = treeNode('input', { parent: button });
  treeNode('input', { parent: button });
  const targets = formState.includeTargets(button, 'find input', button);
  assert.equal(targets.length, 1);
  assert.equal(targets[0], first);
});

test('R3-001: "next" and "previous" are the sibling elements of the element', () => {
  const row = treeNode('div');
  const before = treeNode('input', { parent: row });
  const button = treeNode('button', { parent: row });
  const after = treeNode('input', { parent: row });
  assert.deepEqual(formState.includeTargets(button, 'next', button), [after]);
  assert.deepEqual(formState.includeTargets(button, 'previous', button), [before]);
});

test('R3-001: "next X" and "previous X" are the nearest matching element after or before the element', () => {
  const row = treeNode('div');
  const near = treeNode('input', { parent: row });
  const button = treeNode('button', { parent: row });
  const first = treeNode('input', { parent: row });
  treeNode('input', { parent: row });
  assert.deepEqual(formState.includeTargets(button, 'next input', button), [first]);
  assert.deepEqual(formState.includeTargets(button, 'previous input', button), [near]);
});

test('R3-001: "inherit" adds what the nearest ancestor that declares hx-include names, resolved from that ancestor', () => {
  const outer = treeNode('div', { attrs: { 'hx-include': 'find input' } });
  const first = treeNode('input', { parent: outer });
  const inner = treeNode('div', { attrs: { 'hx-include': 'inherit' }, parent: outer });
  const button = treeNode('button', { parent: inner });
  // find is resolved from the ancestor that declares it: the first input inside outer, not one inside the request element
  const targets = formState.includeTargets(button, 'inherit', inner);
  assert.equal(targets.length, 1);
  assert.equal(targets[0], first);
});

test('R3-001: "closest X" is the nearest ancestor of the element that matches X', () => {
  const form = treeNode('form');
  const row = treeNode('div', { parent: form });
  const button = treeNode('button', { parent: row });
  assert.deepEqual(formState.includeTargets(button, 'closest form', button), [form]);
});

test('R3-001: a plain selector matches in the root of the element, as htmx queries it', () => {
  const section = treeNode('section');
  const note = treeNode('input', { id: 'note', parent: section });
  const button = treeNode('button', { parent: section });
  const targets = formState.includeTargets(button, '#note', button);
  assert.equal(targets.length, 1);
  assert.equal(targets[0], note);
});

// ----- R3-002: a submit ends with its own request, however that request ends -----

test('R3-002: the afterRequest htmx dispatches on a removed request element ends its submit (it does not reach document)', () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  // The element was removed by another swap: an error reaches only this element, never document.
  const button = treeNode('button', { attrs: { 'hx-include': '#title' } });
  const request = { verb: 'post' };
  keeper.touch(sent, sent.controls[0].element);
  formState.beginRequestSubmit(keeper, { requestConfig: request, elt: button }, { paneOf: () => sent, findAll: () => [sent.controls[0].element] });
  button.fire('htmx:afterRequest', { requestConfig: request });
  sent.controls[0].value = 'Nueva';
  keeper.touch(sent, sent.controls[0].element);
  keeper.hold(sent);
  assert.equal(keeper.size(), 1, 'the submit has ended, so the edit of its field is held');
});

test('R3-002: a beforeRequest that another listener cancels ends its submit once the dispatch returns, so the next edit is held', async () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const button = treeNode('button', { attrs: { 'hx-include': '#title' } });
  const event = { defaultPrevented: false, detail: { requestConfig: { verb: 'post' }, elt: button } };
  keeper.touch(sent, sent.controls[0].element);
  const sub = formState.beginRequestSubmit(keeper, event.detail, { paneOf: () => sent, findAll: () => [sent.controls[0].element] });
  formState.endIfCancelled(keeper, event, sub);
  // Another listener of htmx:beforeRequest cancels the request: htmx then sends no afterRequest at all.
  event.defaultPrevented = true;
  await Promise.resolve();
  sent.controls[0].value = 'Nueva';
  keeper.touch(sent, sent.controls[0].element);
  keeper.hold(sent);
  assert.equal(keeper.size(), 1);
});

test('R3-002: an uncancelled request keeps its submit pending, and the afterRequest of another request on the element does not end it', async () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const button = treeNode('button', { attrs: { 'hx-include': '#title' } });
  const request = { verb: 'post' };
  const event = { defaultPrevented: false, detail: { requestConfig: request, elt: button } };
  keeper.touch(sent, sent.controls[0].element);
  const sub = formState.beginRequestSubmit(keeper, event.detail, { paneOf: () => sent, findAll: () => [sent.controls[0].element] });
  formState.endIfCancelled(keeper, event, sub);
  await Promise.resolve();
  button.fire('htmx:afterRequest', { requestConfig: { verb: 'get' } });
  sent.controls[0].value = 'Nueva';
  keeper.touch(sent, sent.controls[0].element);
  keeper.hold(sent);
  assert.equal(keeper.size(), 0, 'still pending: the edit of the sent field is not taken');
  button.fire('htmx:afterRequest', { requestConfig: request });
  keeper.touch(sent, sent.controls[0].element);
  keeper.hold(sent);
  assert.equal(keeper.size(), 1, 'its own afterRequest ends it');
});

test('a cancel made only on the kebab-case htmx:before-request event ends the submit too', async () => {
  const keeper = createFieldKeeper({ controlsOf });
  const sent = pane('7', '/new', [control('title', { value: 'Hola' })]);
  const button = treeNode('button', { attrs: { 'hx-include': '#title' } });
  const request = { verb: 'post' };
  const listeners = {};
  formState.watchKebabCancel({ addEventListener: (name, listener) => { listeners[name] = listener; } }, keeper);
  keeper.touch(sent, sent.controls[0].element);
  formState.beginRequestSubmit(keeper, { requestConfig: request, elt: button }, { paneOf: () => sent, findAll: () => [sent.controls[0].element] });
  // htmx dispatches it after htmx:beforeRequest, with the same detail; only this one is cancelled (hx-on::before-request).
  const event = { defaultPrevented: false, detail: { requestConfig: request, elt: button } };
  listeners['htmx:before-request'](event);
  event.defaultPrevented = true;
  await Promise.resolve();
  sent.controls[0].value = 'Nueva';
  keeper.touch(sent, sent.controls[0].element);
  keeper.hold(sent);
  assert.equal(keeper.size(), 1);
});

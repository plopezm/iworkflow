// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { keepTaskPane } from './task_panes.js';

// fakeNode is the part of an element the hook reads: its id, its attributes, its owner (the pane it sits in) and the
// number of children it has. A pane is a node whose owner is itself.
const fakeNode = (id, owner, { attrs = {}, className = '', hidden = false, children = 0, selector = '' } = {}) => {
  const node = {
    id,
    className,
    hidden,
    childElementCount: children,
    matches: (query) => query === selector || (query === '[data-tab-owner]' && selector === '[data-tab-owner]'),
    closest: () => (owner === null ? null : { dataset: { tabOwner: owner } }),
    hasAttribute: (name) => name in attrs,
    getAttribute: (name) => (name in attrs ? attrs[name] : null),
  };
  return node;
};

const pane = (id, owner, options = {}) => fakeNode(id, owner, { selector: '[data-tab-owner]', ...options });
const kept = { 'data-keep-pane': '' };
const carried = { 'data-tab-owner': 'task:s1' };

test('a pane the answer carries empty and kept keeps its DOM and takes only the new visibility', () => {
  const old = pane('task-tabs-s1-files', 'task:s1', { className: 'stack flex-1', children: 3 });
  const keptPane = pane('task-tabs-s1-files', 'task:s1', { attrs: kept, className: 'hidden', hidden: true, children: 0 });
  assert.equal(keepTaskPane(old, keptPane), false, 'the node and its children are left alone');
  assert.equal(old.className, 'hidden');
  assert.equal(old.hidden, true);
  assert.equal(old.childElementCount, 3, 'the loaded body is still there');
});

test('a pane the answer carries with its body is morphed, not kept', () => {
  const old = pane('task-tabs-s1-changes', 'task:s1', { children: 2 });
  const fresh = pane('task-tabs-s1-changes', 'task:s1', { className: 'stack flex-1', children: 1 });
  assert.equal(keepTaskPane(old, fresh), undefined);
});

test('a kept pane of another task or scope is never preserved into the current one', () => {
  const old = pane('task-tabs-s1-files', 'other-task:s1', { children: 3 });
  const keptPane = pane('task-tabs-s1-files', 'task:s1', { attrs: kept, children: 0 });
  assert.equal(keepTaskPane(old, keptPane), undefined, 'the other owner is morphed to the empty pane');
});

test('a node outside every pane is not decided here', () => {
  const old = fakeNode('x', null, { children: 2 });
  const fresh = fakeNode('x', null, { children: 0 });
  assert.equal(keepTaskPane(old, fresh), undefined);
});

test('a folder that stays loaded keeps its rows when the Files answer carries it empty, for the same owner only', () => {
  const section = (owner, children) => fakeNode(undefined, owner, { selector: '[data-section-body]', children });
  assert.equal(keepTaskPane(section('task:s1', 4), section('task:s1', 0)), false, 'the expanded folder keeps its rows');
  assert.equal(keepTaskPane(section('other:s1', 4), section('task:s1', 0)), undefined, 'another owner does not keep them');
  assert.equal(keepTaskPane(section('task:s1', 0), section('task:s1', 0)), undefined, 'an empty folder has nothing to keep');
});

test('a lazy PR/MR container over a loaded card refreshes the card in place instead of showing its placeholder', () => {
  const calls = [];
  const card = fakeNode('mr-panel-1', 'task:s1', { attrs: carried, children: 2 });
  const lazy = fakeNode('mr-panel-1', 'task:s1', {
    attrs: { ...carried, 'hx-trigger': 'load', 'hx-get': '/tasks/t/merge-request' },
    children: 1,
  });
  assert.equal(keepTaskPane(card, lazy, (...args) => calls.push(args)), false, 'the placeholder is not morphed in');
  assert.deepEqual(calls, [['GET', '/tasks/t/merge-request', { target: card, source: card, swap: 'morph:outerHTML' }]]);
});

test('the project containers of a multi-project task refresh their own cards, each from its own address', () => {
  const calls = [];
  const request = (...args) => calls.push(args);
  const lazyOf = (id, url) => fakeNode(id, 'task:s1', {
    attrs: { ...carried, 'hx-trigger': 'load', 'hx-get': url },
    children: 1,
  });
  const primary = fakeNode('code-host-mr-t1', 'task:s1', { attrs: carried, children: 2 });
  const extra = fakeNode('code-host-mr-t1-w2', 'task:s1', { attrs: carried, children: 2 });
  assert.equal(keepTaskPane(primary, lazyOf('code-host-mr-t1', '/tasks/t/merge-request'), request), false);
  assert.equal(keepTaskPane(extra, lazyOf('code-host-mr-t1-w2', '/tasks/t/merge-request?workspace=w2'), request), false);
  assert.deepEqual(calls, [
    ['GET', '/tasks/t/merge-request', { target: primary, source: primary, swap: 'morph:outerHTML' }],
    ['GET', '/tasks/t/merge-request?workspace=w2', { target: extra, source: extra, swap: 'morph:outerHTML' }],
  ], 'each card is refreshed once, from its own container');
});

test('a lazy container over a placeholder that never loaded is left to load by itself', () => {
  const calls = [];
  const placeholder = fakeNode('mr-panel-1', 'task:s1', {
    attrs: { ...carried, 'hx-trigger': 'load', 'hx-get': '/tasks/t/merge-request' },
    children: 1,
  });
  const lazy = fakeNode('mr-panel-1', 'task:s1', {
    attrs: { ...carried, 'hx-trigger': 'load', 'hx-get': '/tasks/t/merge-request' },
    children: 1,
  });
  assert.equal(keepTaskPane(placeholder, lazy, (...args) => calls.push(args)), undefined);
  assert.deepEqual(calls, []);
});

test('text and other non-element nodes are not decided here', () => {
  assert.equal(keepTaskPane('text-old', 'text-new'), undefined);
  assert.equal(keepTaskPane(null, null), undefined);
});

// A pane's typed state: the controls it holds, and the parent a folder's toggle sits in when the answer is a folder's rows.
const control = (id, { type = 'textarea', value = '', checked = false } = {}) => ({
  id,
  type,
  tagName: type === 'textarea' ? 'TEXTAREA' : 'INPUT',
  value,
  checked,
  setAttribute() {},
  toggleAttribute() {},
});
const withControls = (node, controls) => ({ ...node, querySelectorAll: () => controls });
const changesPane = (id, owner, { children = 0, controls = [] } = {}) =>
  withControls(pane(id, owner, { attrs: { 'data-keep-typed': '' }, children }), controls);

test('the Changes pane of a fresh answer keeps the message typed and the boxes ticked in the pane it replaces', () => {
  const old = changesPane('task-tabs-s1-changes', 'task:s1', {
    children: 2,
    controls: [control('git-message', { value: 'half written' }), control('stage-a', { type: 'checkbox', checked: true })],
  });
  const fresh = changesPane('task-tabs-s1-changes', 'task:s1', {
    children: 1,
    controls: [control('git-message'), control('stage-a', { type: 'checkbox' })],
  });
  assert.equal(keepTaskPane(old, fresh), undefined, 'the pane is morphed, not kept');
  assert.equal(fresh.querySelectorAll()[0].value, 'half written', 'the typed message is carried');
  assert.equal(fresh.querySelectorAll()[1].checked, true, 'the ticked box is carried');
});

test('a pane without the typed-state marker is morphed as it is: its textarea is not carried', () => {
  const old = withControls(pane('composer-pane', 'task:s1', { children: 1 }), [control('prompt', { value: 'typed' })]);
  const fresh = withControls(pane('composer-pane', 'task:s1', { children: 1 }), [control('prompt')]);
  keepTaskPane(old, fresh);
  assert.equal(fresh.querySelectorAll()[0].value, '');
});

test('a folder that stays loaded is refreshed from its own toggle, not left stale, and kept open', () => {
  const calls = [];
  const toggle = { getAttribute: (name) => (name === 'hx-get' ? '/tasks/t/files/dir?path=a' : null) };
  const parent = { querySelector: (query) => (query === '[data-section-toggle]' ? toggle : null) };
  const old = fakeNode(undefined, 'task:s1', { selector: '[data-section-body]', children: 4 });
  const fresh = { ...fakeNode(undefined, 'task:s1', { selector: '[data-section-body]', children: 0 }), parentElement: parent };
  assert.equal(keepTaskPane(old, fresh, (...args) => calls.push(args)), false, 'the rows are not morphed in');
  assert.deepEqual(calls, [['GET', '/tasks/t/files/dir?path=a', { target: old, source: old, swap: 'morph:innerHTML' }]]);
});

test('a folder inside a refreshed folder, which comes without a pane, is refreshed for the owner of the folder it replaces', () => {
  const calls = [];
  const toggle = { getAttribute: (name) => (name === 'hx-get' ? '/tasks/t/files/nested' : null) };
  const parent = { querySelector: (query) => (query === '[data-section-toggle]' ? toggle : null) };
  const old = fakeNode(undefined, 'task:s1', { selector: '[data-section-body]', children: 3 });
  const detached = { ...fakeNode(undefined, null, { selector: '[data-section-body]', children: 0 }), parentElement: parent };
  assert.equal(keepTaskPane(old, detached, (...args) => calls.push(args)), false);
  assert.equal(calls.length, 1, 'the nested folder is refreshed too');
  assert.equal(calls[0][1], '/tasks/t/files/nested');
});

test('controls without an id are matched by name, so the worklog fields of the Jira pane keep what was typed', () => {
  const named = (name, value) => ({ id: '', name, type: 'text', tagName: 'INPUT', value, checked: false, setAttribute() {}, toggleAttribute() {} });
  const old = changesPane('task-tabs-s1-jira', 'task:s1', { children: 2, controls: [named('time', '45m'), named('description', 'nota a medias')] });
  const fresh = changesPane('task-tabs-s1-jira', 'task:s1', { children: 1, controls: [named('time', '5m'), named('description', '')] });
  keepTaskPane(old, fresh);
  assert.equal(fresh.querySelectorAll()[0].value, '45m');
  assert.equal(fresh.querySelectorAll()[1].value, 'nota a medias');
});

test('a control the user did not touch takes the value the server sends now', () => {
  const named = (name, value, defaultValue) => ({ id: '', name, type: 'text', tagName: 'INPUT', value, defaultValue, checked: false, hasAttribute: () => false, setAttribute() {}, toggleAttribute() {} });
  const old = changesPane('task-tabs-s1-jira', 'task:s1', { children: 1, controls: [named('time', '5m', '5m')] });
  const fresh = changesPane('task-tabs-s1-jira', 'task:s1', { children: 1, controls: [named('time', '30m', '30m')] });
  keepTaskPane(old, fresh);
  assert.equal(fresh.querySelectorAll()[0].value, '30m');
});

test('what was carried once is carried again, although the markup now holds it as its default', () => {
  const typed = { id: '', name: 'time', type: 'text', tagName: 'INPUT', value: '45m', defaultValue: '45m', checked: false, hasAttribute: (a) => a === 'data-typed', setAttribute() {}, toggleAttribute() {} };
  const next = { ...typed, value: '5m', defaultValue: '5m', hasAttribute: () => false };
  const old = changesPane('task-tabs-s1-jira', 'task:s1', { children: 1, controls: [typed] });
  const fresh = changesPane('task-tabs-s1-jira', 'task:s1', { children: 1, controls: [next] });
  keepTaskPane(old, fresh);
  assert.equal(fresh.querySelectorAll()[0].value, '45m');
});

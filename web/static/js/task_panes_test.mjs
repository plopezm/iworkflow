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

// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  OPEN_FILE_EVENT,
  tabsKey,
  widthKey,
  isSafeFileUrl,
  fileOpenDetail,
  parseState,
  serializeState,
  openTab,
  closeTab,
  isDirtyEditor,
  lineOffset,
  scrollTopFor,
  keepTaskFiles,
} from './task_files_panel.js';
import { keepClientState } from './ui.js';

test('the open event is named iwf:open-file', () => {
  assert.equal(OPEN_FILE_EVENT, 'iwf:open-file');
});

test('a well-formed open event gives its task, key, title, url and a 1-based line', () => {
  const detail = fileOpenDetail({
    taskId: 't1',
    key: 'scope1:src/a.go',
    title: 'a.go',
    url: '/tasks/t1/file?scope=sc1&path=src%2Fa.go',
    line: 12,
  });
  assert.deepEqual(detail, {
    taskId: 't1',
    key: 'scope1:src/a.go',
    title: 'a.go',
    url: '/tasks/t1/file?scope=sc1&path=src%2Fa.go',
    line: 12,
  });
});

test('a line that is missing or not a positive whole number is dropped, not guessed', () => {
  const base = { taskId: 't1', key: 'k', title: 'a', url: '/x' };
  assert.equal(fileOpenDetail({ ...base }).line, null);
  assert.equal(fileOpenDetail({ ...base, line: 0 }).line, null);
  assert.equal(fileOpenDetail({ ...base, line: -3 }).line, null);
  assert.equal(fileOpenDetail({ ...base, line: 2.5 }).line, null);
  assert.equal(fileOpenDetail({ ...base, line: '7' }).line, null);
});

test('an open event without a task, a key or a safe url is ignored', () => {
  assert.equal(fileOpenDetail(null), null);
  assert.equal(fileOpenDetail({ key: 'k', url: '/x' }), null);
  assert.equal(fileOpenDetail({ taskId: 't1', url: '/x' }), null);
  assert.equal(fileOpenDetail({ taskId: 't1', key: 'k', url: 'https://evil.example/x' }), null);
});

test('the title falls back to the key when none is given', () => {
  assert.equal(fileOpenDetail({ taskId: 't1', key: 'k', url: '/x' }).title, 'k');
});

test('a file url is a same-origin path, never another host or a scheme', () => {
  assert.equal(isSafeFileUrl('/tasks/t1/file?scope=a&path=b'), true);
  assert.equal(isSafeFileUrl('https://evil.example/x'), false);
  assert.equal(isSafeFileUrl('//evil.example/x'), false);
  assert.equal(isSafeFileUrl('/\\evil.example/x'), false);
  assert.equal(isSafeFileUrl('javascript:alert(1)'), false);
  assert.equal(isSafeFileUrl(''), false);
  assert.equal(isSafeFileUrl(undefined), false);
});

test('tabs and width are stored apart for each task', () => {
  assert.notEqual(tabsKey('t1'), tabsKey('t2'));
  assert.notEqual(widthKey('t1'), widthKey('t2'));
  assert.notEqual(tabsKey('t1'), widthKey('t1'));
});

test('a stored state keeps only its valid tabs, once each, and an active tab that exists', () => {
  const raw = JSON.stringify({
    tabs: [
      { key: 'a', title: 'A', url: '/a' },
      { key: 'a', title: 'again', url: '/a' },
      { key: 'bad', title: 'x', url: 'https://evil.example' },
      { key: 'b', title: 'B', url: '/b' },
    ],
    active: 'gone',
  });
  const state = parseState(raw);
  assert.deepEqual(
    state.tabs.map((tab) => tab.key),
    ['a', 'b'],
  );
  assert.equal(state.active, 'a', 'an active tab that is not stored falls back to the first one');
});

test('a broken stored state reads as no tabs', () => {
  assert.deepEqual(parseState(null), { tabs: [], active: '' });
  assert.deepEqual(parseState('{not json'), { tabs: [], active: '' });
  assert.deepEqual(parseState(JSON.stringify({ tabs: 'x' })), { tabs: [], active: '' });
});

test('a state round-trips through its serialized form', () => {
  const state = openTab({ tabs: [], active: '' }, { key: 'a', title: 'A', url: '/a', line: 4 });
  assert.deepEqual(parseState(serializeState(state)), { tabs: [{ key: 'a', title: 'A', url: '/a' }], active: 'a' });
});

test('opening a file adds its tab once, makes it active, and a second open updates it in place', () => {
  let state = openTab({ tabs: [], active: '' }, { key: 'a', title: 'A', url: '/a' });
  state = openTab(state, { key: 'b', title: 'B', url: '/b' });
  assert.deepEqual(
    state.tabs.map((tab) => tab.key),
    ['a', 'b'],
  );
  assert.equal(state.active, 'b');

  state = openTab(state, { key: 'a', title: 'A2', url: '/a2' });
  assert.deepEqual(
    state.tabs.map((tab) => [tab.key, tab.title, tab.url]),
    [
      ['a', 'A2', '/a2'],
      ['b', 'B', '/b'],
    ],
  );
  assert.equal(state.active, 'a');
});

test('closing the active tab activates its neighbour; closing the last tab leaves none active', () => {
  const three = {
    tabs: [
      { key: 'a', title: 'A', url: '/a' },
      { key: 'b', title: 'B', url: '/b' },
      { key: 'c', title: 'C', url: '/c' },
    ],
    active: 'b',
  };
  assert.equal(closeTab(three, 'b').active, 'a', 'the tab before the closed one');
  assert.equal(closeTab(three, 'a').active, 'b', 'the first tab closed: the next one');
  assert.equal(closeTab(three, 'c').active, 'b', 'closing another tab keeps the active one');
  const last = closeTab({ tabs: [{ key: 'a', title: 'A', url: '/a' }], active: 'a' }, 'a');
  assert.deepEqual(last, { tabs: [], active: '' });
});

test('an editor is dirty when its text differs from what it loaded; line endings do not count', () => {
  assert.equal(isDirtyEditor('a\nb', 'a\nb'), false);
  assert.equal(isDirtyEditor('a\r\nb', 'a\nb'), false);
  assert.equal(isDirtyEditor('a\nc', 'a\nb'), true);
  assert.equal(isDirtyEditor('', 'a'), true);
});

test('a line maps to the offset of its first character, clamped to the text', () => {
  assert.equal(lineOffset('ab\ncd\nef', 1), 0);
  assert.equal(lineOffset('ab\ncd\nef', 2), 3);
  assert.equal(lineOffset('ab\ncd\nef', 3), 6);
  assert.equal(lineOffset('ab\ncd\nef', 99), 8);
  assert.equal(lineOffset('ab', 0), 0);
});

test('the scroll puts the line about a third of the viewport from the top, never above the text', () => {
  assert.equal(scrollTopFor(10, 20, 300), 80);
  assert.equal(scrollTopFor(1, 20, 300), 0);
});

// A panel node as the morph sees it: its id, its task, and the selector test that marks it.
const panelNode = (id, taskId) => ({ id, dataset: { taskId }, matches: (selector) => selector === '[data-task-files]' });

test('a refresh of the page keeps the panel of the same task and instance as it is', () => {
  assert.equal(keepTaskFiles(panelNode('task-files-sc1', 't1'), panelNode('task-files-sc1', 't1')), false);
});

test('a panel of another task or another instance is not kept into this one', () => {
  assert.equal(keepTaskFiles(panelNode('task-files-sc1', 't1'), panelNode('task-files-sc1', 't2')), undefined);
  assert.equal(keepTaskFiles(panelNode('task-files-sc1', 't1'), panelNode('task-files-sc2', 't1')), undefined);
});

test('a node that is not a file panel is left to the morph', () => {
  const other = { id: 'x', dataset: {}, matches: () => false };
  assert.equal(keepTaskFiles(other, panelNode('task-files-sc1', 't1')), undefined);
});

test('the reopen button keeps the hidden state the panel gave it on a refresh', () => {
  const reopen = { matches: (selector) => selector === '[data-task-files-reopen]' };
  assert.equal(keepClientState('hidden', reopen), false);
  const plain = { matches: () => false };
  assert.equal(keepClientState('hidden', plain), undefined);
});

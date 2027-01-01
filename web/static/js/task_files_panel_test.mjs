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
  renderPanel,
  closeFile,
  isFailedLoad,
  shouldRetryLoad,
} from './task_files_panel.js';
import { keepClientState } from './ui.js';

test('a tab editor load failed when it did not reach the server, timed out or answered with an error', () => {
  assert.equal(isFailedLoad(null), true);
  assert.equal(isFailedLoad(0), true);
  assert.equal(isFailedLoad(404), true);
  assert.equal(isFailedLoad(500), true);
  assert.equal(isFailedLoad(200), false);
});

test('a failed editor load is asked again when the tab opens again, never over an editor with unsaved text', () => {
  assert.equal(shouldRetryLoad({ failed: true, dirty: false }), true);
  assert.equal(shouldRetryLoad({ failed: true, dirty: true }), false);
  assert.equal(shouldRetryLoad({ failed: false, dirty: false }), false);
});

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

// A DOM element as renderPanel and closeFile use it: keyed children, a dataset, attributes and removal.
function element(props = {}) {
  return {
    children: [],
    dataset: {},
    hidden: false,
    attributes: {},
    parent: null,
    classList: { toggle: () => {} },
    querySelector: () => null,
    setAttribute(name, value) {
      this.attributes[name] = value;
    },
    removeAttribute() {},
    hasAttribute: () => false,
    appendChild(child) {
      child.parent = this;
      this.children.push(child);
      return child;
    },
    remove() {
      if (this.parent) this.parent.children = this.parent.children.filter((child) => child !== this);
      this.parent = null;
    },
    ...props,
  };
}

// A panel of one task with a tab and a body per key; a body holds an editor whose text is `text` and loaded text `loaded`.
function panelWith(keys, text = {}) {
  const tabBar = element();
  const bodies = element();
  const template = { content: { firstElementChild: element() } };
  const panel = element({ dataset: { taskId: 't1' }, id: 'task-files-sc1' });
  const parts = { '[data-task-files-tabs]': tabBar, '[data-task-files-bodies]': bodies, 'template[data-task-files-tab]': template };
  panel.querySelector = (selector) => parts[selector] ?? null;
  for (const key of keys) {
    tabBar.appendChild(element({ dataset: { key } }));
    const editor = { value: text[key]?.[0] ?? 'saved', defaultValue: text[key]?.[1] ?? 'saved' };
    bodies.appendChild(element({ dataset: { key, url: `/f/${key}`, title: key }, querySelector: (selector) => (selector === 'textarea[name="content"]' ? editor : null) }));
  }
  return { panel, tabBar, bodies };
}

// Runs the task with localStorage holding the given state, and restores the real storage afterwards.
function withStoredState(stored, run) {
  const real = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  const items = new Map(Object.entries(stored));
  const fake = { getItem: (key) => items.get(key) ?? null, setItem: (key, value) => items.set(key, value), removeItem: (key) => items.delete(key) };
  Object.defineProperty(globalThis, 'localStorage', { value: fake, configurable: true, writable: true });
  try {
    return run(items);
  } finally {
    if (real) Object.defineProperty(globalThis, 'localStorage', real);
    else delete globalThis.localStorage;
  }
}

test('an editor with unsaved text is listed again when storage no longer lists its file, so its tab stays selectable', () => {
  const { panel, tabBar, bodies } = panelWith(['k1'], { k1: ['typed', 'saved'] });
  withStoredState({}, (items) => {
    renderPanel(panel);
    assert.deepEqual(
      parseState(items.get(tabsKey('t1'))).tabs,
      [{ key: 'k1', title: 'k1', url: '/f/k1' }],
      'storage lists the file again with the url it was opened with',
    );
  });
  assert.deepEqual(tabBar.children.map((tab) => tab.dataset.key), ['k1'], 'the tab stays');
  assert.deepEqual(bodies.children.map((body) => body.dataset.key), ['k1'], 'the body and its text stay');
  assert.equal(bodies.children[0].hidden, true, 'the body is shown only once its tab is the active one');
});

test('an editor without unsaved text is removed when storage no longer lists its file', () => {
  const { panel, tabBar, bodies } = panelWith(['k1'], { k1: ['saved', 'saved'] });
  withStoredState({}, () => renderPanel(panel));
  assert.equal(tabBar.children.length, 0);
  assert.equal(bodies.children.length, 0);
});

test('closing a kept tab asks first: a cancelled question keeps it, a confirmed one removes it', () => {
  const confirmed = globalThis.confirm;
  try {
    const { panel, tabBar, bodies } = panelWith(['k1'], { k1: ['typed', 'saved'] });
    globalThis.confirm = () => false;
    withStoredState({}, () => closeFile(panel, 'k1'));
    assert.equal(tabBar.children.length, 1, 'cancelled: the tab stays');
    assert.equal(bodies.children.length, 1, 'cancelled: the text stays');

    globalThis.confirm = () => true;
    withStoredState({}, (items) => {
      closeFile(panel, 'k1');
      assert.equal(items.has(tabsKey('t1')), false, 'confirmed: storage does not list it again');
    });
    assert.equal(tabBar.children.length, 0, 'confirmed: the tab goes');
    assert.equal(bodies.children.length, 0, 'confirmed: the body goes');
  } finally {
    globalThis.confirm = confirmed;
  }
});

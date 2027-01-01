// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  DOUBLE_SHIFT_MS,
  nextShiftState,
  nextCategory,
  moveIndex,
  isCurrentReply,
  pickWindow,
  previewUrl,
  optionDetail,
  isCurrentPreview,
  keepsTaskSearch,
  ACTION_TARGETS,
  PREVIEW_SWAP,
} from './task_search.js';

const shift = { key: 'Shift', repeat: false };
const letter = { key: 'a', repeat: false };

test('two lone Shift presses within the window open the search', () => {
  let state = nextShiftState(0, shift, 1000);
  assert.equal(state.open, false);
  state = nextShiftState(state.state, shift, 1000 + DOUBLE_SHIFT_MS - 1);
  assert.equal(state.open, true);
  assert.equal(state.state, 0, 'the pair is consumed, so a third press starts over');
});

test('a slow second Shift does not open the search', () => {
  const first = nextShiftState(0, shift, 1000);
  const second = nextShiftState(first.state, shift, 1000 + DOUBLE_SHIFT_MS + 1);
  assert.equal(second.open, false);
});

test('any other key between the two Shift presses cancels the pair', () => {
  const first = nextShiftState(0, shift, 1000);
  const typed = nextShiftState(first.state, letter, 1100);
  const second = nextShiftState(typed.state, shift, 1150);
  assert.equal(second.open, false, 'capital letters are typed with one Shift and must not open the search');
});

test('a held Shift (repeat) is not a second press', () => {
  const first = nextShiftState(0, shift, 1000);
  const held = nextShiftState(first.state, { key: 'Shift', repeat: true }, 1050);
  assert.equal(held.open, false);
});

test('Tab cycles the filters in order, and Shift+Tab backwards, wrapping around', () => {
  const order = ['all', 'files', 'content', 'symbols', 'actions'];
  assert.equal(nextCategory('all', order, false), 'files');
  assert.equal(nextCategory('actions', order, false), 'all', 'wraps to the first filter');
  assert.equal(nextCategory('all', order, true), 'actions', 'backwards wraps to the last filter');
  assert.equal(nextCategory('nope', order, false), 'files', 'an unknown filter starts at the first one');
});

test('the selection moves through the options and wraps at both ends', () => {
  assert.equal(moveIndex(0, 3, 1), 1);
  assert.equal(moveIndex(2, 3, 1), 0);
  assert.equal(moveIndex(0, 3, -1), 2);
  assert.equal(moveIndex(0, 0, 1), -1, 'no option, no selection');
});

test('a reply is shown only for the query and the filter that are typed now', () => {
  const now = { q: 'login', cat: 'all' };
  assert.equal(isCurrentReply({ q: 'login', cat: 'all' }, now), true);
  assert.equal(isCurrentReply({ q: 'log', cat: 'all' }, now), false, 'a late reply to an older query is dropped');
  assert.equal(isCurrentReply({ q: 'login', cat: 'files' }, now), false, 'a reply to another filter is dropped');
});

test('the window opened is the one of the focused task, then the first visible one', () => {
  const windows = [
    { id: 'a', visible: true, focused: false },
    { id: 'b', visible: true, focused: true },
    { id: 'c', visible: false, focused: true },
  ];
  assert.equal(pickWindow(windows).id, 'b');
  assert.equal(pickWindow([{ id: 'a', visible: true, focused: false }, { id: 'b', visible: true, focused: false }]).id, 'a');
  assert.equal(pickWindow([{ id: 'c', visible: false, focused: true }]), null, 'a hidden page is never chosen');
});

test('the preview asks the scope, path and line of a hit, encoded', () => {
  const url = previewUrl('t1', { scope: 'ws:x', path: 'src/a b&c.go', line: '12' });
  assert.equal(url, '/tasks/t1/search/preview?scope=ws%3Ax&path=src%2Fa+b%26c.go&line=12');
  assert.equal(previewUrl('t1', { scope: 'task:t1', path: 'a.go', line: '0' }).endsWith('line=0'), true);
});

test('a file option opens its file in the panel of its task, as the open-file event', () => {
  const detail = optionDetail({
    taskId: 't1',
    key: 'task:t1:src/a.go',
    title: 'a.go',
    url: '/tasks/t1/file?path=src%2Fa.go&scope=t1',
    line: '7',
  });
  assert.deepEqual(detail, {
    taskId: 't1',
    key: 'task:t1:src/a.go',
    title: 'a.go',
    url: '/tasks/t1/file?path=src%2Fa.go&scope=t1',
    line: 7,
  });
});

test('a file option without a line, or with a URL that leaves the site, opens nothing wrong', () => {
  assert.equal(optionDetail({ taskId: 't1', key: 'k', title: 't', url: '/tasks/t1/file', line: '0' }).line, null);
  assert.equal(optionDetail({ taskId: 't1', key: 'k', title: 't', url: 'https://evil.example/x', line: '1' }), null);
  assert.equal(optionDetail({ taskId: 't1', key: '', title: 't', url: '/x', line: '1' }), null);
});

test('an action option opens no file', () => {
  assert.equal(optionDetail({ searchAction: 'changes' }), null);
});

test('a preview is shown only for the hit that is selected', () => {
  assert.equal(isCurrentPreview('task:t1:a.go', 'task:t1:a.go'), true);
  assert.equal(isCurrentPreview('task:t1:b.go', 'task:t1:a.go'), false);
});

test('the actions of the window are the tab, the terminal and the IDE, and never a destructive one', () => {
  assert.deepEqual(Object.keys(ACTION_TARGETS).sort(), ['changes', 'open-with', 'terminal']);
  for (const selector of Object.values(ACTION_TARGETS)) {
    assert.doesNotMatch(selector, /merge|finish|discard|delete/);
  }
});

test('an action selector never matches a result option of the window, which carries the same data-search-action', () => {
  // The changes tab and the window's own "Ver cambios" option share the attribute; the click must reach the tab, not the option.
  for (const selector of Object.values(ACTION_TARGETS)) {
    assert.match(selector, /:not\(\[data-task-search-option\]\)$/, selector);
  }
});

test('the preview swaps by morph only', () => {
  assert.equal(PREVIEW_SWAP, 'morph:innerHTML');
});

test('a task window that is open keeps its DOM while the page refreshes', () => {
  const open = { id: 'task-search-sc1', hidden: false, matches: (s) => s === '[data-task-search]', dataset: { taskId: 't1' } };
  const closed = { id: 'task-search-sc1', hidden: true, matches: (s) => s === '[data-task-search]', dataset: { taskId: 't1' } };
  const fresh = { id: 'task-search-sc1', hidden: true, matches: (s) => s === '[data-task-search]', dataset: { taskId: 't1' } };
  const other = { id: 'task-search-sc1', hidden: true, matches: (s) => s === '[data-task-search]', dataset: { taskId: 't2' } };
  assert.equal(keepsTaskSearch(open, fresh), false, 'an open window is left as it is');
  assert.equal(keepsTaskSearch(closed, fresh), undefined, 'a closed window takes the new shell');
  assert.equal(keepsTaskSearch(open, other), undefined, 'another task is not kept');
});

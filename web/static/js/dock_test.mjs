// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { actionValues, applyScroll, captureScroll, addressFor, clampRatio, dropAfter, failedPane, keepPane, showPaneFailure, pruneScrolls, ratioAt, revealOffset, withSplitRatio } from './dock.js';

test('data-dock-* attributes become the form fields of an action', () => {
  const dataset = { dockAction: 'move_tab', dockTab: '7', dockGroup: '2', dockZone: 'left' };
  assert.deepEqual(actionValues(dataset), { tab: '7', group: '2', zone: 'left' });
});

test('the action attribute itself is never sent as a field', () => {
  assert.equal('action' in actionValues({ dockAction: 'split_group' }), false);
});

test('a dropped tab lands after its target on the right half only', () => {
  const rect = { left: 100, width: 80 };
  assert.equal(dropAfter(170, rect), true);
  assert.equal(dropAfter(140, rect), false, 'exactly the middle counts as before');
  assert.equal(dropAfter(120, rect), false);
});

test('dividers never go below 12% or above 88%', () => {
  assert.equal(clampRatio(0), 0.12);
  assert.equal(clampRatio(1), 0.88);
  assert.equal(clampRatio(0.5), 0.5);
});

test('a divider position becomes a clamped fraction of its container', () => {
  assert.equal(ratioAt(150, 100, 200), 0.25);
  assert.equal(ratioAt(10, 100, 200), 0.12, 'dragged past the start');
});

const fakePane = (id, path, className, visible = true) => ({
  id: `dock-pane-${id}`,
  className,
  dataset: { tabId: id, path },
  matches: (selector) => selector === '[data-dock-pane]',
  getClientRects: () => (visible ? [{}] : []),
  scrollTop: 0,
  scrollLeft: 0,
  querySelectorAll: () => [],
});

test('a pane whose tab keeps its id and path is left alone and only takes the new visibility class', () => {
  const old = fakePane('1', '/terminals', 'absolute inset-0');
  const placeholder = fakePane('1', '/terminals', 'hidden');
  assert.equal(keepPane(old, placeholder), false, 'the morph of the node (and its content) is vetoed');
  assert.equal(old.className, 'hidden');
});

test('a kept pane with unchanged classes is not written to at all', () => {
  let writes = 0;
  const old = fakePane('1', '/a', 'hidden');
  Object.defineProperty(old, 'className', { get: () => 'hidden', set: () => { writes += 1; } });
  assert.equal(keepPane(old, fakePane('1', '/a', 'hidden')), false);
  assert.equal(writes, 0);
});

test('scroll offsets of closed tabs are forgotten, those of open tabs are kept', () => {
  const store = new Map([['1', ['a']], ['2', ['b']], ['3', ['c']]]);
  const dock = { querySelectorAll: () => [{ dataset: { tabId: '1' } }, { dataset: { tabId: '3' } }] };
  pruneScrolls(dock, store);
  assert.deepEqual([...store.keys()], ['1', '3']);
});

test('a replaced tab (same id, new path) is morphed to its placeholder so it loads the new content', () => {
  const old = fakePane('1', '/terminals', 'absolute inset-0');
  const placeholder = fakePane('1', '/terminals/s1', 'absolute inset-0');
  assert.equal(keepPane(old, placeholder), undefined);
  assert.equal(old.className, 'absolute inset-0', 'the old pane is not touched');
});

test('nodes that are not dock panes are not vetoed', () => {
  const plain = { matches: () => false };
  assert.equal(keepPane(plain, plain), undefined);
  assert.equal(keepPane(undefined, undefined), undefined);
});

test('the address bar shows the focused tab path, and nothing for an empty group', () => {
  assert.equal(addressFor('/tasks/a'), '/tasks/a');
  assert.equal(addressFor(''), null);
});

test('scroll offsets of a pane and its scrollable descendants are captured and restored', () => {
  const inner = { scrollTop: 40, scrollLeft: 0 };
  const idle = { scrollTop: 0, scrollLeft: 0 };
  const pane = { scrollTop: 0, scrollLeft: 5, querySelectorAll: () => [inner, idle] };
  const saved = captureScroll(pane);
  assert.equal(saved.length, 2, 'only elements that were scrolled are saved');
  inner.scrollTop = 0;
  pane.scrollLeft = 0;
  applyScroll(saved);
  assert.equal(inner.scrollTop, 40);
  assert.equal(pane.scrollLeft, 5);
});

test('withSplitRatio changes only the named split and clamps it', () => {
  const layout = {
    root: { Split: { id: 1, dir: 'Row', ratio: 0.5, first: { Group: 1 }, second: { Split: { id: 2, dir: 'Column', ratio: 0.5, first: { Group: 2 }, second: { Group: 3 } } } } },
    groups: [],
  };
  const out = JSON.parse(withSplitRatio(JSON.stringify(layout), '2', 0.3));
  assert.equal(out.root.Split.ratio, 0.5);
  assert.equal(out.root.Split.second.Split.ratio, 0.3);
  assert.equal(JSON.parse(withSplitRatio(JSON.stringify(layout), '1', 0.99)).root.Split.ratio, 0.88);
  assert.equal(withSplitRatio(JSON.stringify(layout), '9', 0.3), null);
  assert.equal(withSplitRatio('not json', '1', 0.3), null);
});

function classList(initial = []) {
  const set = new Set(initial);
  return { add: (c) => set.add(c), remove: (c) => set.delete(c), contains: (c) => set.has(c) };
}

function loadingPane(src) {
  const loading = { classList: classList() };
  const error = { classList: classList(['hidden']) };
  return {
    dataset: { src, loaded: 'true' },
    matches: (selector) => selector === '[data-dock-pane][data-src]',
    querySelector: (selector) => (selector === '[data-pane-loading]' ? loading : selector === '[data-pane-error]' ? error : null),
    loading,
    error,
  };
}

test('a failed request that was loading a pane identifies that pane', () => {
  const pane = loadingPane('/dock/pane?path=%2Fx');
  assert.equal(failedPane({ target: pane, pathInfo: { requestPath: '/dock/pane?path=%2Fx' } }), pane);
  assert.equal(failedPane({ target: pane, pathInfo: { requestPath: '/other' } }), null, 'another request inside the pane is not its load');
  assert.equal(failedPane({ target: { matches: () => false }, pathInfo: { requestPath: '/dock/pane?path=%2Fx' } }), null);
});

test('a pane that failed to load swaps its spinner for the message and can be fetched again', () => {
  const pane = loadingPane('/dock/pane?path=%2Fx');
  showPaneFailure(pane);
  assert.equal(pane.loading.classList.contains('hidden'), true);
  assert.equal(pane.error.classList.contains('hidden'), false);
  assert.equal(pane.dataset.loaded, undefined, 'the loaded mark is cleared so a retry fetches it again');
});

test('the active tab is revealed by scrolling its own tab strip only, the least that brings it inside', () => {
  const strip = { left: 100, right: 300 };
  // Already inside: nothing moves.
  assert.equal(revealOffset(40, strip, { left: 120, right: 200 }), 40);
  // Beyond the right edge: the strip scrolls right by the overflow.
  assert.equal(revealOffset(0, strip, { left: 260, right: 340 }), 40);
  // Beyond the left edge: the strip scrolls left by the overflow.
  assert.equal(revealOffset(50, strip, { left: 60, right: 90 }), 10);
  // Never below zero.
  assert.equal(revealOffset(0, strip, { left: 40, right: 80 }), 0);
});

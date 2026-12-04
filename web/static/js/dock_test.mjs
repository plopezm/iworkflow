// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { actionValues, applyScroll, captureScroll, addressFor, clampRatio, dropAfter, ratioAt, reconcilePanes, withSplitRatio } from './dock.js';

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

test('a kept pane is re-attached when its tab still shows the same path (keep-alive)', () => {
  const { reattach, discard } = reconcilePanes(
    [{ id: '1', path: '/terminals' }, { id: '3', path: '/jira' }],
    [{ id: '1', path: '/terminals' }, { id: '2', path: '/models' }],
  );
  assert.deepEqual(reattach, ['1']);
  assert.deepEqual(discard, ['2']);
});

test('a replaced tab gets a fresh pane that loads its new content, not the old pane', () => {
  // replace keeps the tab id but changes its path: the old pane still shows the list.
  const { reattach, discard } = reconcilePanes(
    [{ id: '1', path: '/terminals/s1' }],
    [{ id: '1', path: '/terminals' }],
  );
  assert.deepEqual(reattach, []);
  assert.deepEqual(discard, ['1']);
});

test('no kept panes means nothing to re-attach', () => {
  assert.deepEqual(reconcilePanes([{ id: '1', path: '/a' }], []), { reattach: [], discard: [] });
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

// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { chainMorphNodeHook, registerMorphHook } from './morph_hooks.js';

test('a node hook that vetoes stops the morph of that node', () => {
  const callbacks = {};
  chainMorphNodeHook(callbacks, () => false);
  assert.equal(callbacks.beforeNodeMorphed('old', 'new'), false);
});

test('a node hook that passes lets the hooks installed before it decide', () => {
  const calls = [];
  const callbacks = { beforeNodeMorphed: (...args) => { calls.push(args); return undefined; } };
  chainMorphNodeHook(callbacks, () => undefined);
  assert.equal(callbacks.beforeNodeMorphed('old', 'new'), undefined);
  assert.deepEqual(calls, [['old', 'new']]);
});

// PRESERVE: the attribute hook registration keeps its behaviour after the refactor shared with the node hooks.
test('registerMorphHook still vetoes attribute updates and waits for idiomorph when it is not loaded yet', () => {
  const loaded = { Idiomorph: { defaults: { callbacks: {} } } };
  assert.equal(registerMorphHook(() => false, loaded), true);
  assert.equal(loaded.Idiomorph.defaults.callbacks.beforeAttributeUpdated('class', null), false);

  let ready;
  const late = { document: { addEventListener: (_event, listener) => { ready = listener; } } };
  assert.equal(registerMorphHook(() => false, late), false);
  late.Idiomorph = { defaults: { callbacks: {} } };
  ready();
  assert.equal(late.Idiomorph.defaults.callbacks.beforeAttributeUpdated('class', null), false);
});

test('an earlier veto wins over a later hook that would pass', () => {
  const callbacks = { beforeNodeMorphed: () => false };
  chainMorphNodeHook(callbacks, () => undefined);
  assert.equal(callbacks.beforeNodeMorphed('old', 'new'), false);
});

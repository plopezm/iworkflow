// Run with: node --test web/static/js/
// Tests of the removal hook of the idiomorph callbacks (morph_hooks.js): a hook that vetoes keeps the node in the page, and a hook
// that passes lets the hooks installed before it decide.
import test from 'node:test';
import assert from 'node:assert/strict';
import { chainMorphRemovedHook, registerMorphRemoveHook } from './morph_hooks.js';

test('a removal hook that vetoes keeps the node', () => {
  const callbacks = {};
  chainMorphRemovedHook(callbacks, () => false);
  assert.equal(callbacks.beforeNodeRemoved('node'), false);
});

test('a removal hook that passes lets the hooks installed before it decide', () => {
  const calls = [];
  const callbacks = { beforeNodeRemoved: (...args) => { calls.push(args); return undefined; } };
  chainMorphRemovedHook(callbacks, () => undefined);
  assert.equal(callbacks.beforeNodeRemoved('node'), undefined);
  assert.deepEqual(calls, [['node']]);
});

test('registerMorphRemoveHook waits for idiomorph and then installs the hook in its defaults', () => {
  const defaults = { callbacks: {} };
  const target = { Idiomorph: { defaults } };
  assert.equal(registerMorphRemoveHook(() => false, target), true);
  assert.equal(defaults.callbacks.beforeNodeRemoved('node'), false);
});

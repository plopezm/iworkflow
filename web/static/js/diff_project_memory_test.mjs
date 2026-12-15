// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { createMemory } from './diff_project_memory.js';

test('a project that was not visited has nothing to recall', () => {
  assert.equal(createMemory().recall('t|p1'), null);
});

test('each project keeps its own scroll and cards', () => {
  const memory = createMemory();
  memory.save('t|p1', { scroll: 900, cards: { a: false, b: true } });
  memory.save('t|p2', { scroll: 40, cards: { c: true } });
  assert.deepEqual(memory.recall('t|p1'), { scroll: 900, cards: { a: false, b: true } });
  assert.deepEqual(memory.recall('t|p2'), { scroll: 40, cards: { c: true } });
});

test('the recalled state is a copy, so later edits do not change what was saved', () => {
  const memory = createMemory();
  const cards = { a: true };
  memory.save('k', { scroll: 1, cards });
  cards.a = false;
  memory.recall('k').cards.a = false;
  assert.equal(memory.recall('k').cards.a, true);
});

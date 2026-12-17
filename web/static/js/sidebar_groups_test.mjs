// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { parseOpenKeys, withKey } from './sidebar_groups.js';

test('stored open keys are read back, and garbage means none', () => {
  assert.deepEqual(parseOpenKeys('["projects","system"]'), ['projects', 'system']);
  assert.deepEqual(parseOpenKeys(null), []);
  assert.deepEqual(parseOpenKeys('not json'), []);
  assert.deepEqual(parseOpenKeys('{"a":1}'), []);
  assert.deepEqual(parseOpenKeys('["a",1,null]'), ['a']);
});

test('withKey adds or removes a key without duplicates', () => {
  assert.deepEqual(withKey([], 'system', true), ['system']);
  assert.deepEqual(withKey(['system'], 'system', true), ['system']);
  assert.deepEqual(withKey(['system', 'projects'], 'system', false), ['projects']);
});

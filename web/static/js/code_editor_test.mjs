import { test } from 'node:test';
import assert from 'node:assert/strict';
import { indentOf, targetLine, textNeedsSync, keepEditorMount } from './code.js';

test('the indentation follows the file: a tab when a line starts with one, four spaces otherwise', () => {
  assert.equal(indentOf('a\n\tb\n'), '\t');
  assert.equal(indentOf('a\n    b\n'), '    ');
  assert.equal(indentOf(''), '    ');
});

test('a go-to-line target is a whole line of the file, clamped to its last line', () => {
  assert.equal(targetLine(1, 10), 1);
  assert.equal(targetLine(10, 10), 10);
  assert.equal(targetLine(99, 10), 10, 'past the end goes to the last line');
  assert.equal(targetLine(0, 10), null, 'zero is not a line');
  assert.equal(targetLine(-3, 10), null);
  assert.equal(targetLine(2.5, 10), null, 'fractions are not lines');
  assert.equal(targetLine(undefined, 10), null);
  assert.equal(targetLine(3, 0), 1, 'an empty file still has its first line');
});

test('the hidden field is brought back to the editor only when the two texts differ', () => {
  assert.equal(textNeedsSync('a\n', 'a\n'), false);
  assert.equal(textNeedsSync('a\n', 'b\n'), true);
});

test('the morph keeps the mount of an editor as it is, and leaves other nodes to idiomorph', () => {
  const mount = { matches: (selector) => selector === '[data-code-mount]' };
  const other = { matches: () => false };
  assert.equal(keepEditorMount(mount, other), false);
  assert.equal(keepEditorMount(other, other), undefined);
  assert.equal(keepEditorMount(null, other), undefined);
});

test('without the editor, a line goes to the offset where the line starts, clamped to the text', async () => {
  const { lineStartOffset } = await import('./code.js');
  assert.equal(lineStartOffset('ab\ncd\nef', 1), 0);
  assert.equal(lineStartOffset('ab\ncd\nef', 2), 3);
  assert.equal(lineStartOffset('ab\ncd\nef', 3), 6);
  assert.equal(lineStartOffset('ab\ncd\nef', 99), 6, 'past the last line: the start of that line');
  assert.equal(lineStartOffset('ab\ncd\n', 3), 6, 'the empty line after the last newline');
});

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cellStarts, locateOffset } from './diff_navigation.js';

test('a code cell of the new side names its import on its own line; a removed cell never does (S7)', () => {
  assert.deepEqual([...cellStarts({ text: 'import "fmt"', language: 'go', newLine: 3 })], [[3, 3]]);
  assert.deepEqual([...cellStarts({ text: '\t"example.com/app/render"', language: 'go', newLine: 6 })], [[6, 6]], 'a block entry');
  assert.deepEqual([...cellStarts({ text: "import { Box } from './box.js';", language: 'js', newLine: 2 })], [[2, 2]]);
  assert.equal(cellStarts({ text: 'import "fmt"', language: 'go', newLine: 0 }).size, 0, 'a removed line has no line of the new file');
  assert.equal(cellStarts({ text: 'fmt.Println()', language: 'go', newLine: 7 }).size, 0, 'a code line is not an import');
  assert.equal(cellStarts({ text: 'import "fmt"', language: null, newLine: 1 }).size, 0, 'an unsupported language has none');
});

test('an offset of the text maps to the text node that holds it, in the order of the nodes', () => {
  assert.deepEqual(locateOffset([3, 4, 2], 0), { index: 0, offset: 0 });
  assert.deepEqual(locateOffset([3, 4, 2], 3), { index: 1, offset: 0 }, 'the end of one node is the start of the next');
  assert.deepEqual(locateOffset([3, 4, 2], 5), { index: 1, offset: 2 });
  assert.deepEqual(locateOffset([3, 4, 2], 9), { index: 2, offset: 2 }, 'the end of the text');
  assert.equal(locateOffset([3], 4), null, 'past the text');
});

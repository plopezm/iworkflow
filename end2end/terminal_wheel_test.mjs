// Run with: node --test end2end/terminal_wheel_test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';

globalThis.window = globalThis;
await import('../web/static/terminal.js');
const { wheelToLines } = window.iwfTerminal;

test('a pixel delta of several lines scrolls that many whole lines', () => {
  assert.deepEqual(wheelToLines(48, 0, 16, 24, 0), { lines: 3, carry: 0 });
  assert.deepEqual(wheelToLines(-48, 0, 16, 24, 0), { lines: -3, carry: 0 });
});

test('small pixel deltas accumulate instead of scrolling a line each', () => {
  let carry = 0;
  let total = 0;
  for (let i = 0; i < 16; i++) {
    const step = wheelToLines(1, 0, 16, 24, carry);
    carry = step.carry;
    total += step.lines;
  }
  assert.equal(total, 1);
});

test('a zero delta scrolls nothing', () => {
  assert.deepEqual(wheelToLines(0, 0, 16, 24, 0), { lines: 0, carry: 0 });
});

test('line and page delta modes', () => {
  assert.deepEqual(wheelToLines(3, 1, 16, 24, 0), { lines: 3, carry: 0 });
  assert.deepEqual(wheelToLines(1, 2, 16, 24, 0), { lines: 24, carry: 0 });
});

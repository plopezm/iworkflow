// Run with: node --test web/static/js/
// An accepted question opens its tab: the answer of the POST is a dock link that the script clicks.
import test from 'node:test';
import assert from 'node:assert/strict';
import { handleBtwSwap } from './btw.js';

function afterSwap(isResult, link) {
  const target = {
    matches: (selector) => isResult && selector === '[data-btw-result]',
    querySelector: (selector) => (selector === '[data-btw-open] a' ? link : null),
  };
  handleBtwSwap({ detail: { target } });
}

test('the link swapped into the result of a btw question is clicked', () => {
  let clicks = 0;
  afterSwap(true, { click: () => { clicks += 1; } });
  assert.equal(clicks, 1);
});

test('other swaps and a refused question open nothing', () => {
  let clicks = 0;
  afterSwap(false, { click: () => { clicks += 1; } });
  afterSwap(true, null);
  assert.equal(clicks, 0);
});

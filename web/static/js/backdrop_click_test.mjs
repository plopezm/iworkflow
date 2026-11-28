// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { isBackdropClick, rememberPress, resetPress } from './backdrop_click.js';

const backdrop = { name: 'backdrop' };
const inside = { name: 'inside' };

test('a press and release on the backdrop is a backdrop click', () => {
  rememberPress({ target: backdrop });
  assert.equal(isBackdropClick({ target: backdrop }, backdrop), true);
});

test('a press inside the dialog released on the backdrop is not a backdrop click', () => {
  rememberPress({ target: inside });
  assert.equal(isBackdropClick({ target: backdrop }, backdrop), false);
});

test('a click inside the dialog is not a backdrop click', () => {
  rememberPress({ target: backdrop });
  assert.equal(isBackdropClick({ target: inside }, backdrop), false);
});

test('a click without a press is not a backdrop click', () => {
  resetPress();
  assert.equal(isBackdropClick({ target: backdrop }, backdrop), false);
});

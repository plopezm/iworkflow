// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { keepsFocusedCode, registerProviderLogin } from './bots_provider_login.js';

const codeField = { matches: (selector) => selector === 'input[data-login-code]' };

test('the focused code field is kept through a refresh', () => {
  assert.equal(keepsFocusedCode(codeField, { activeElement: codeField }), true);
});

test('a code field without focus is refreshed like the rest', () => {
  assert.equal(keepsFocusedCode(codeField, { activeElement: null }), false);
});

test('another node is never kept', () => {
  const other = { matches: () => false };
  assert.equal(keepsFocusedCode(other, { activeElement: other }), false);
});

test('registerProviderLogin installs a node hook that vetoes the refresh of the focused code field only', () => {
  let installed;
  registerProviderLogin((hook) => { installed = hook; return true; }, { activeElement: codeField });
  assert.equal(installed(codeField, {}), false);
  assert.equal(installed({ matches: () => false }, {}), undefined);
});

// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { kindShowsRemote, kindShowsLocal, applyMcpKind } from './bots_mcp_kind.js';

test('a remote server shows the remote fields and hides the local ones', () => {
  assert.equal(kindShowsRemote('remote'), true);
  assert.equal(kindShowsLocal('remote'), false);
});

test('a local server shows the local fields and hides the remote ones', () => {
  assert.equal(kindShowsRemote('local'), false);
  assert.equal(kindShowsLocal('local'), true);
});

test('an unknown or empty kind falls back to remote, the first option of the select', () => {
  assert.equal(kindShowsRemote(''), true);
  assert.equal(kindShowsLocal(''), false);
  assert.equal(kindShowsRemote('otra'), true);
});

test('applyMcpKind hides only the fieldset of the other kind and never touches the values', () => {
  const remote = { hidden: false };
  const local = { hidden: false };
  const form = {
    querySelector: (selector) => (selector === '[data-mcp-remote]' ? remote : selector === '[data-mcp-local]' ? local : null),
  };
  applyMcpKind(form, 'local');
  assert.equal(remote.hidden, true, 'the remote fields are hidden for a local server');
  assert.equal(local.hidden, false, 'the local fields show for a local server');
  applyMcpKind(form, 'remote');
  assert.equal(remote.hidden, false);
  assert.equal(local.hidden, true);
});

test('applyMcpKind does nothing where a fieldset is missing', () => {
  const form = { querySelector: () => null };
  assert.doesNotThrow(() => applyMcpKind(form, 'local'));
});

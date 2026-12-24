// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { requestFrom } from './htmx_source.js';

// htmx.ajax without a source element runs on document.body: every such request shares the body's one request slot,
// and the slot keeps only the last request queued behind an in-flight one. requestFrom gives each request its own source.
test('a request names its source element, so requests of different panes never share one request slot', () => {
  const calls = [];
  globalThis.htmx = { ajax: (...args) => { calls.push(args); return 'promise'; } };
  try {
    const pane = { id: 'dock-pane-4' };
    const result = requestFrom(pane, 'GET', '/dock/pane?path=%2Fboard', { target: pane, swap: 'morph:innerHTML' });
    assert.equal(result, 'promise');
    assert.deepEqual(calls, [['GET', '/dock/pane?path=%2Fboard', { source: pane, target: pane, swap: 'morph:innerHTML' }]]);
  } finally {
    delete globalThis.htmx;
  }
});

test('the options of the caller are not changed by the helper', () => {
  globalThis.htmx = { ajax: () => undefined };
  try {
    const options = { target: 'x' };
    requestFrom({ id: 'a' }, 'POST', '/p', options);
    assert.deepEqual(options, { target: 'x' });
  } finally {
    delete globalThis.htmx;
  }
});

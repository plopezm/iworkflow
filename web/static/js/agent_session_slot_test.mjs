// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { keepsSessionBody, SESSION_REFRESH_EVENT } from './agent_session_slot.js';

// fakeNode is a node as idiomorph hands it to the node hook: a sign-in slot when slot is set, filled when it has children,
// and busy when a request of the slot (its own, or an action inside it) is in flight.
function fakeNode({ slot = true, filled = false, busy = false, id = 'agent-session-claude' } = {}) {
  return {
    id,
    matches: (selector) => selector === '[data-agent-session-slot]' && slot,
    hasChildNodes: () => filled,
    classList: { contains: (name) => name === 'htmx-request' && busy },
    querySelector: (selector) => (selector === '.htmx-request' && busy ? {} : null),
  };
}

test('an empty re-render of a sign-in slot keeps its body and asks the slot for a fresh state', () => {
  const refreshed = [];
  const trigger = (el, name) => refreshed.push([el.id, name]);
  assert.equal(keepsSessionBody(fakeNode({ filled: true }), fakeNode({ filled: false }), trigger), false);
  assert.deepEqual(refreshed, [['agent-session-claude', SESSION_REFRESH_EVENT]]);
});

test('a refresh does not abort a request of the slot that is in flight: the body is kept and nothing is sent', () => {
  const refreshed = [];
  const trigger = (el, name) => refreshed.push([el.id, name]);
  assert.equal(keepsSessionBody(fakeNode({ filled: false, busy: true }), fakeNode({ filled: false }), trigger), false);
  assert.deepEqual(refreshed, []);
});

test('a re-render with content morphs the slot as usual', () => {
  const refreshed = [];
  const trigger = (el, name) => refreshed.push([el.id, name]);
  assert.equal(keepsSessionBody(fakeNode({ filled: true }), fakeNode({ filled: true }), trigger), undefined);
  assert.deepEqual(refreshed, []);
});

test('nodes that are not sign-in slots are not vetoed', () => {
  const refreshed = [];
  const trigger = (el, name) => refreshed.push([el.id, name]);
  assert.equal(keepsSessionBody(fakeNode({ slot: false, filled: true }), fakeNode({ slot: false }), trigger), undefined);
  assert.deepEqual(refreshed, []);
});

// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { sessionPollAllowed } from './bots_provider_login.js';

// fakeSession is a session fragment: a listener with a sign-in marker inside, and the requests in flight it carries.
function fakeSession({ signingIn = true, self = false, child = false } = {}) {
  const inFlight = (selector) => (selector === '.htmx-request' && child);
  return {
    querySelector: (selector) => {
      if (selector === '.session-signing-in') return signingIn ? {} : null;
      if (selector === '.htmx-request') return child ? {} : null;
      return null;
    },
    classList: { contains: (name) => name === 'htmx-request' && self },
    inFlight,
  };
}

test('an idle sign-in listener polls', () => {
  assert.equal(sessionPollAllowed(fakeSession()), true);
});

test('a poll is not sent while the previous poll of the listener is in flight, so a slow status probe is not aborted', () => {
  assert.equal(sessionPollAllowed(fakeSession({ self: true })), false);
});

test('a poll is not sent while an action of the session (send code, cancel, sign in) is in flight, so the action is not aborted', () => {
  assert.equal(sessionPollAllowed(fakeSession({ child: true })), false);
});

test('a session that is not signing in does not poll', () => {
  assert.equal(sessionPollAllowed(fakeSession({ signingIn: false })), false);
});

test('the predicate is installed for the trigger filter of the session listener', () => {
  assert.equal(typeof globalThis.iwfSessionPollAllowed, 'function');
});

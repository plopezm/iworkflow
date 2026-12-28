// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { kindIsSubscription, applyProviderKind } from './bots_provider_kind.js';

test('the claude-code and codex kinds are the subscription kinds', () => {
  assert.equal(kindIsSubscription('claude-code'), true);
  assert.equal(kindIsSubscription('codex'), true);
  assert.equal(kindIsSubscription('openai'), false);
  assert.equal(kindIsSubscription('anthropic'), false);
});

test('a subscription kind hides the API fields, another kind shows them again, and no value is touched', () => {
  const api = { hidden: false, disabled: false, value: 'kept' };
  const form = { querySelector: (selector) => (selector === '[data-provider-api]' ? api : null) };
  applyProviderKind(form, 'claude-code');
  assert.equal(api.hidden, true);
  assert.equal(api.disabled, false, 'the fields stay enabled and are submitted; the server ignores their values for a subscription kind');
  assert.equal(api.value, 'kept');
  applyProviderKind(form, 'openai');
  assert.equal(api.hidden, false);
});

test('an editor without the API fieldset is left alone', () => {
  assert.doesNotThrow(() => applyProviderKind({ querySelector: () => null }, 'claude-code'));
});

// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { installActiveTabGuard, isStaleActiveTab } from './active_tab_guard.js';

// fakeElement is the part of an element the guard reads: its attributes and the tab selector it matches.
const fakeElement = (attrs = {}) => ({
  matches: (selector) => selector === '[role="tab"][aria-selected="true"]' && attrs.role === 'tab' && attrs['aria-selected'] === 'true',
  getAttribute: (name) => (name in attrs ? attrs[name] : null),
});

// fakeDocument records the htmx:beforeRequest listener so a test can fire the event at it.
const fakeDocument = () => {
  const listeners = {};
  return {
    listeners,
    addEventListener: (type, listener) => {
      listeners[type] = listener;
    },
  };
};

const beforeRequestFrom = (elt) => ({
  detail: { elt },
  defaultPrevented: false,
  preventDefault() {
    this.defaultPrevented = true;
  },
});

test('the selected tab that lost its hx-get is stale: its request is cancelled', () => {
  const activeTab = fakeElement({ role: 'tab', 'aria-selected': 'true', class: 'tab tab-selected' });
  assert.equal(isStaleActiveTab(activeTab), true);
});

test('an inactive tab, a control and a selected tab that still has hx-get are not stale', () => {
  assert.equal(isStaleActiveTab(fakeElement({ role: 'tab', 'aria-selected': 'false', 'hx-get': '/tasks/t/tabs/jira' })), false);
  assert.equal(isStaleActiveTab(fakeElement({ role: 'tab', 'aria-selected': 'true', 'hx-get': '/tasks/t/tabs/jira' })), false,
    'a selected tab that still asks for its answer is not a stale listener');
  assert.equal(isStaleActiveTab(fakeElement({ 'aria-selected': 'true' })), false, 'a selected element that is not a tab');
  assert.equal(isStaleActiveTab(null), false);
  assert.equal(isStaleActiveTab(undefined), false);
});

test('a click on the active tab is cancelled before htmx sends it', () => {
  const doc = fakeDocument();
  assert.equal(installActiveTabGuard(doc), true);
  const event = beforeRequestFrom(fakeElement({ role: 'tab', 'aria-selected': 'true' }));
  doc.listeners['htmx:beforeRequest'](event);
  assert.equal(event.defaultPrevented, true);
});

test('requests of inactive tabs, of the other controls, and of tabs with hx-get go through', () => {
  const doc = fakeDocument();
  installActiveTabGuard(doc);
  const inactive = beforeRequestFrom(fakeElement({ role: 'tab', 'aria-selected': 'false', 'hx-get': '/tasks/t/tabs/jira' }));
  const control = beforeRequestFrom(fakeElement({ 'aria-selected': 'true' }));
  const withGet = beforeRequestFrom(fakeElement({ role: 'tab', 'aria-selected': 'true', 'hx-get': '/tasks/t/tabs/jira' }));
  for (const event of [inactive, control, withGet]) doc.listeners['htmx:beforeRequest'](event);
  assert.equal(inactive.defaultPrevented, false);
  assert.equal(control.defaultPrevented, false);
  assert.equal(withGet.defaultPrevented, false);
});

test('the guard does nothing where there is no document', () => {
  assert.equal(installActiveTabGuard(undefined), false);
  assert.equal(installActiveTabGuard({}), false);
});

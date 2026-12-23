// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { parseOpenKeys, setupSidebarGroups, withKey } from './sidebar_groups.js';

test('stored open keys are read back, and garbage means none', () => {
  assert.deepEqual(parseOpenKeys('["projects","system"]'), ['projects', 'system']);
  assert.deepEqual(parseOpenKeys(null), []);
  assert.deepEqual(parseOpenKeys('not json'), []);
  assert.deepEqual(parseOpenKeys('{"a":1}'), []);
  assert.deepEqual(parseOpenKeys('["a",1,null]'), ['a']);
});

test('withKey adds or removes a key without duplicates', () => {
  assert.deepEqual(withKey([], 'system', true), ['system']);
  assert.deepEqual(withKey(['system'], 'system', true), ['system']);
  assert.deepEqual(withKey(['system', 'projects'], 'system', false), ['projects']);
});

// A sidebar stand-in: nav sections with a toggle and a body, and an optional current-page link.
function fakeSidebar(keys, { current = null } = {}) {
  const sections = keys.map((key) => {
    const toggle = {
      attrs: { 'aria-expanded': 'false' },
      getAttribute(name) { return this.attrs[name] ?? null; },
      setAttribute(name, value) { this.attrs[name] = String(value); },
    };
    const body = { style: { display: 'none' } };
    const section = {
      dataset: { navKey: key },
      toggle,
      body,
      querySelector: (selector) => (selector === '[data-section-body]' ? body : selector === '[data-section-toggle]' ? toggle : null),
    };
    return section;
  });
  const link = (key) => ({ closest: () => sections.find((section) => section.dataset.navKey === key) });
  const state = { current };
  const root = {
    body: {},
    querySelectorAll: (selector) => (selector === '[data-nav-key]' ? sections : []),
    querySelector: () => (state.current ? link(state.current) : null),
  };
  return { root, sections, state, section: (key) => sections.find((item) => item.dataset.navKey === key) };
}

function fakeStorage(initial = null) {
  const data = { value: initial };
  return {
    data,
    getItem: () => data.value,
    setItem: (_key, value) => { data.value = value; },
  };
}

function setup(sidebar, storage) {
  let hooks;
  setupSidebarGroups(sidebar.root, { storage, observe: (_root, callbacks) => { hooks = callbacks; } });
  return hooks;
}

const isOpen = (section) => section.toggle.getAttribute('aria-expanded') === 'true' && section.body.style.display === '';

test('groups start closed and the stored ones are restored open', () => {
  const sidebar = fakeSidebar(['projects', 'documentation', 'system']);
  setup(sidebar, fakeStorage('["system"]'));
  assert.deepEqual(sidebar.sections.map(isOpen), [false, false, true]);
});

test('the group of the current page opens without being remembered', () => {
  const sidebar = fakeSidebar(['projects', 'documentation'], { current: 'documentation' });
  const storage = fakeStorage(null);
  const hooks = setup(sidebar, storage);
  assert.equal(isOpen(sidebar.section('documentation')), true);
  sidebar.section('projects').toggle.setAttribute('aria-expanded', 'true');
  hooks.onToggle();
  assert.deepEqual(JSON.parse(storage.data.value), ['projects']);
});

test('a later change of the current page opens its group', () => {
  const sidebar = fakeSidebar(['projects', 'system']);
  const hooks = setup(sidebar, fakeStorage(null));
  sidebar.state.current = 'system';
  hooks.onCurrent();
  assert.equal(isOpen(sidebar.section('system')), true);
  assert.equal(isOpen(sidebar.section('projects')), false);
});

test('closing a group removes it from the stored ones', () => {
  const sidebar = fakeSidebar(['projects', 'system']);
  const storage = fakeStorage('["projects","system"]');
  const hooks = setup(sidebar, storage);
  sidebar.section('projects').toggle.setAttribute('aria-expanded', 'false');
  hooks.onToggle();
  assert.deepEqual(JSON.parse(storage.data.value), ['system']);
});

test('unavailable storage neither breaks the sidebar nor the toggles', () => {
  const sidebar = fakeSidebar(['projects']);
  const broken = { getItem: () => { throw new Error('denied'); }, setItem: () => { throw new Error('denied'); } };
  const hooks = setup(sidebar, broken);
  sidebar.section('projects').toggle.setAttribute('aria-expanded', 'true');
  assert.doesNotThrow(() => hooks.onToggle());
});

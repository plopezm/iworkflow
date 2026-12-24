// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { openMobilePanels, reopenMobilePanels, shouldArmToast, shouldLoadPane, sidebarIsOpen, sidebarToggleLabel, switchBoardTab, restoreBoardTab, BOARD_TAB_STORAGE_KEY, createAppearanceControls, menuAfterScroll } from './ui.js';
import { APPEARANCE_STATE_ID } from './appearance.js';

test('the sidebar is open unless it was explicitly stored closed', () => {
  assert.equal(sidebarIsOpen(null), true);
  assert.equal(sidebarIsOpen('1'), true);
  assert.equal(sidebarIsOpen('garbage'), true);
  assert.equal(sidebarIsOpen('0'), false);
});

test('a toast arms its timer once', () => {
  const fresh = { dataset: {} };
  const armed = { dataset: { toastArmed: 'true' } };
  assert.equal(shouldArmToast(fresh), true);
  assert.equal(shouldArmToast(armed), false);
});

test('a keep-alive pane loads once, when it is visible, and dock panes are left to the dock', () => {
  const visible = { dataset: { src: '/dock/pane?path=%2Fsettings' }, classList: { contains: () => false } };
  const hidden = { dataset: { src: '/x' }, classList: { contains: (name) => name === 'hidden' } };
  const loaded = { dataset: { loaded: 'true' }, classList: { contains: () => false } };
  const dockPane = { dataset: { dockPane: '' }, classList: { contains: () => false } };
  assert.equal(shouldLoadPane(visible), true);
  assert.equal(shouldLoadPane(hidden), false);
  assert.equal(shouldLoadPane(loaded), false);
  assert.equal(shouldLoadPane(dockPane), false);
});

test('a keep-alive pane without a src renders inline and never fetches the page URL', () => {
  const inline = { dataset: { src: '' }, classList: { contains: () => false } };
  assert.equal(shouldLoadPane(inline), false);
});

test('the sidebar toggle offers to show the sidebar while it is hidden and to hide it while it is shown', () => {
  const dataset = { labelHide: 'Ocultar barra lateral', labelShow: 'Mostrar barra lateral' };
  assert.equal(sidebarToggleLabel(dataset, true), 'Mostrar barra lateral');
  assert.equal(sidebarToggleLabel(dataset, false), 'Ocultar barra lateral');
});

test('a sidebar toggle without translated labels offers no label instead of the text "undefined"', () => {
  assert.equal(sidebarToggleLabel({}, true), undefined);
  assert.equal(sidebarToggleLabel({ labelHide: 'Ocultar' }, true), undefined);
  assert.equal(sidebarToggleLabel({ labelShow: 'Mostrar' }, false), undefined);
});

test('switchBoardTab updates panes data-tab, button aria-selected and segment-selected class', () => {
  const panes = {
    attrs: {},
    setAttribute(k, v) { this.attrs[k] = v; },
    querySelector() { return null; },
  };

  const btnLoose = {
    dataset: { boardTab: 'loose' },
    attrs: { 'aria-selected': 'false' },
    classes: new Set(),
    setAttribute(k, v) { this.attrs[k] = v; },
    classList: {
      toggle(cls, state) {
        if (state) btnLoose.classes.add(cls);
        else btnLoose.classes.delete(cls);
      },
    },
    closest(sel) {
      if (sel === '.board-tabs') return tabs;
      return null;
    },
  };

  const btnGraph = {
    dataset: { boardTab: 'graph' },
    attrs: { 'aria-selected': 'true' },
    classes: new Set(['segment-selected']),
    setAttribute(k, v) { this.attrs[k] = v; },
    classList: {
      toggle(cls, state) {
        if (state) btnGraph.classes.add(cls);
        else btnGraph.classes.delete(cls);
      },
    },
    closest(sel) {
      if (sel === '.board-tabs') return tabs;
      return null;
    },
  };

  const tabs = {
    querySelectorAll(sel) {
      if (sel === '[data-board-tab]') return [btnLoose, btnGraph];
      return [];
    },
    closest(sel) {
      if (sel === '.board-list') return boardList;
      return null;
    },
    parentElement: null,
  };

  const boardList = {
    querySelector(sel) {
      if (sel === '.board-panes') return panes;
      return null;
    },
  };

  const storageMap = new Map();
  globalThis.sessionStorage = {
    setItem(k, v) { storageMap.set(k, v); },
    getItem(k) { return storageMap.get(k) || null; },
  };

  // Switch to loose
  switchBoardTab(btnLoose);
  assert.equal(panes.attrs['data-tab'], 'loose');
  assert.equal(btnLoose.attrs['aria-selected'], 'true');
  assert.equal(btnLoose.classes.has('segment-selected'), true);
  assert.equal(btnGraph.attrs['aria-selected'], 'false');
  assert.equal(btnGraph.classes.has('segment-selected'), false);
  assert.equal(storageMap.get(BOARD_TAB_STORAGE_KEY), 'loose');

  // Switch to graph
  switchBoardTab(btnGraph);
  assert.equal(panes.attrs['data-tab'], 'graph');
  assert.equal(btnGraph.attrs['aria-selected'], 'true');
  assert.equal(btnGraph.classes.has('segment-selected'), true);
  assert.equal(btnLoose.attrs['aria-selected'], 'false');
  assert.equal(btnLoose.classes.has('segment-selected'), false);
  assert.equal(storageMap.get(BOARD_TAB_STORAGE_KEY), 'graph');
});

test('restoreBoardTab restores saved tab on narrow screens and ignores on desktop', () => {
  const panes = {
    attrs: { 'data-tab': 'graph' },
    setAttribute(k, v) { this.attrs[k] = v; },
    querySelector() { return null; },
  };

  const btnLoose = {
    dataset: { boardTab: 'loose' },
    attrs: { 'aria-selected': 'false' },
    classes: new Set(),
    setAttribute(k, v) { this.attrs[k] = v; },
    classList: { toggle() {} },
    closest(sel) { return sel === '.board-tabs' ? tabs : null; },
  };

  const btnGraph = {
    dataset: { boardTab: 'graph' },
    attrs: { 'aria-selected': 'true' },
    classes: new Set(['segment-selected']),
    setAttribute(k, v) { this.attrs[k] = v; },
    classList: { toggle() {} },
    closest(sel) { return sel === '.board-tabs' ? tabs : null; },
  };

  const tabs = {
    querySelector(sel) {
      if (sel === '[data-board-tab="loose"]') return btnLoose;
      if (sel === '[data-board-tab="graph"]') return btnGraph;
      return null;
    },
    querySelectorAll(sel) {
      if (sel === '[data-board-tab]') return [btnLoose, btnGraph];
      return [];
    },
    closest(sel) { return sel === '.board-list' ? boardList : null; },
  };

  const boardList = {
    querySelector(sel) { return sel === '.board-panes' ? panes : null; },
  };

  const root = {
    querySelectorAll(sel) { return sel === '.board-tabs' ? [tabs] : []; },
  };

  globalThis.sessionStorage = {
    getItem() { return 'loose'; },
    setItem() {},
  };

  // On desktop (> 767), should do nothing
  globalThis.innerWidth = 1024;
  restoreBoardTab(root);
  assert.equal(panes.attrs['data-tab'], 'graph');

  // On mobile (<= 767), should restore 'loose'
  globalThis.innerWidth = 400;
  restoreBoardTab(root);
  assert.equal(panes.attrs['data-tab'], 'loose');
});

test('a mobile panel open before a swap is found and opened again after it', () => {
  const panel = { id: 'task-panel', attrs: {}, matches: () => false };
  const overlay = { hidden: true };
  const fresh = {
    id: 'task-panel',
    setAttribute(name, value) { this.attrs[name] = value; },
    attrs: {},
    querySelector: () => overlay,
  };
  const root = { matches: () => false, querySelectorAll: () => [panel] };
  assert.deepEqual(openMobilePanels(root), ['task-panel']);
  assert.deepEqual(openMobilePanels(null), []);
  reopenMobilePanels(['task-panel', 'gone'], { getElementById: (id) => (id === 'task-panel' ? fresh : null) });
  assert.equal('data-mobile-open' in fresh.attrs, true);
  assert.equal(overlay.hidden, false);
});


test('keepClientState vetoes the attributes of menus and sidebar sections that the client owns', async () => {
  const { keepClientState } = await import('./ui.js');
  const { chainMorphHook } = await import('./morph_hooks.js');
  const node = (selector) => ({ matches: (sel) => sel.split(', ').includes(selector) });
  assert.equal(keepClientState('style', node('[data-menu-panel]')), false);
  assert.equal(keepClientState('aria-expanded', node('[data-menu-trigger]')), false);
  assert.equal(keepClientState('style', node('[data-section-body]')), false);
  assert.equal(keepClientState('aria-expanded', node('[data-section-toggle]')), false);
  assert.equal(keepClientState('selected', node('[data-keep-selection] option')), false);
  assert.equal(keepClientState('class', node('[data-menu-panel]')), undefined);
  assert.equal(keepClientState('style', node('[data-other]')), undefined);

  const calls = [];
  const callbacks = { beforeAttributeUpdated: () => (calls.push('previous'), false) };
  chainMorphHook(callbacks, () => undefined);
  assert.equal(callbacks.beforeAttributeUpdated('x', {}), false, 'an installed hook keeps working');
  assert.deepEqual(calls, ['previous']);
});

test('keepClientState keeps the open or closed state of the workspace search across a refresh', async () => {
  const { keepClientState } = await import('./ui.js');
  const node = (selector) => ({ matches: (sel) => sel.split(', ').includes(selector) });
  assert.equal(keepClientState('hidden', node('[data-search-panel]')), false, 'a refresh keeps the wrapper closed or open');
  assert.equal(keepClientState('aria-expanded', node('[data-search-toggle]')), false, 'a refresh keeps the icon state');
  assert.equal(keepClientState('class', node('[data-search-panel]')), undefined);
});

// ---- the appearance glue ----

const LIMITS = { panel: { min: 0, max: 80 }, blur: { min: 0, max: 30 }, window: { min: 0, max: 90 } };
const DEFAULTS = { theme: 'system', palette: 'default', panel: 28, blur: 14, window: 42, bubbles: 'rounded', glow: 'on', agentFont: 'normal' };
const STATE_TEXT = JSON.stringify({ ...DEFAULTS, limits: LIMITS, defaults: DEFAULTS });
const tick = () => new Promise((resolve) => setImmediate(resolve));

function fakeRoot() {
  const vars = new Map();
  const attrs = new Map();
  return {
    style: { setProperty: (name, value) => vars.set(name, value) },
    setAttribute: (name, value) => attrs.set(name, value),
    removeAttribute: (name) => attrs.delete(name),
    vars,
    attrs,
  };
}

// A slider; closest() answers the way the event target does for a range inside a card.
function fakeRange(key, value) {
  const range = { dataset: { appearanceRange: key }, value };
  range.closest = (selector) => (selector === '[data-appearance-range]' ? range : null);
  return range;
}

const eventOn = (element) => ({ target: element });

// The page: the state element (or none), the sliders the document currently holds, and an optional notice.
function fakeDocument({ stateText, error = null } = {}) {
  const calls = { getElementById: 0 };
  let stateElement = stateText === undefined ? null : { textContent: stateText };
  const doc = {
    // Makes the state block appear after the document was first read.
    addStateElement(text) {
      stateElement = { textContent: text };
    },
    documentElement: fakeRoot(),
    ranges: [],
    calls,
    getElementById(id) {
      calls.getElementById += 1;
      return id === APPEARANCE_STATE_ID ? stateElement : null;
    },
    querySelectorAll(selector) {
      if (selector === '[data-appearance-range]') return doc.ranges;
      if (selector === '[data-appearance-error]') return error ? [error] : [];
      return [];
    },
  };
  return doc;
}

// Answers like the server: a save echoes the settings it was sent, a reset answers the defaults.
function serverFetch(sent, { refuse = false } = {}) {
  return async (url, init) => {
    sent.push({ url, body: init.body ? JSON.parse(init.body) : null });
    return { ok: !refuse, status: refuse ? 500 : 200, json: async () => (init.body ? JSON.parse(init.body) : DEFAULTS) };
  };
}

function controlsOn(doc, { fetchImpl, warnings = [] } = {}) {
  return createAppearanceControls({
    doc,
    fetchImpl: fetchImpl ?? serverFetch([]),
    prefersDark: () => false,
    warn: (...args) => warnings.push(args.join(' ')),
  });
}

test('the appearance controls read the state element once, when first used, and fetch nothing on their own', () => {
  const doc = fakeDocument({ stateText: STATE_TEXT });
  const sent = [];
  const controls = controlsOn(doc, { fetchImpl: serverFetch(sent) });

  assert.equal(doc.calls.getElementById, 0, 'creating the controls reads nothing');
  controls.restore();
  controls.restore();
  assert.equal(doc.calls.getElementById, 1, 'the state element is read once');
  assert.deepEqual(sent, []);
});

test('a slider moves the look on input and saves the value only on change', async () => {
  const doc = fakeDocument({ stateText: STATE_TEXT });
  const range = fakeRange('panel', '28');
  doc.ranges.push(range);
  const sent = [];
  const controls = controlsOn(doc, { fetchImpl: serverFetch(sent) });

  range.value = '50';
  controls.onRange(eventOn(range), false);
  await tick();
  assert.equal(doc.documentElement.vars.get('--glass-n'), '50', 'the look follows the drag');
  assert.deepEqual(sent, [], 'nothing is saved while the user drags');

  controls.onRange(eventOn(range), true);
  await tick();
  assert.equal(sent.length, 1);
  assert.equal(sent[0].body.panel, 50);
});

test('the theme selector cycles system, light and dark, and saves each step', async () => {
  const doc = fakeDocument({ stateText: STATE_TEXT });
  const sent = [];
  const controls = controlsOn(doc, { fetchImpl: serverFetch(sent) });

  controls.cycleTheme();
  await tick();
  controls.cycleTheme();
  await tick();

  assert.deepEqual(sent.map((request) => request.body.theme), ['light', 'dark']);
  assert.equal(doc.documentElement.attrs.get('data-theme-mode'), 'dark');
});

test('restore shows the in-memory settings on the sliders a swap rendered again', async () => {
  const doc = fakeDocument({ stateText: STATE_TEXT });
  const range = fakeRange('panel', '28');
  doc.ranges.push(range);
  const controls = controlsOn(doc, { fetchImpl: serverFetch([]) });
  range.value = '55';
  controls.onRange(eventOn(range), false);

  const fresh = fakeRange('panel', '28');
  doc.ranges = [fresh];
  controls.restore();

  assert.equal(fresh.value, '55');
});

test('a page without the state element is a no-op for the controls, with one warning', async () => {
  const doc = fakeDocument({ stateText: undefined });
  const warnings = [];
  const sent = [];
  const controls = controlsOn(doc, { fetchImpl: serverFetch(sent), warnings });

  controls.setAppearance({ theme: 'dark' });
  controls.cycleTheme();
  controls.restore();
  await tick();

  assert.deepEqual(sent, []);
  assert.equal(warnings.length, 1, 'the missing element is reported once, however often it is looked up');
  assert.match(warnings[0], /no #appearance-state/);
});

test('a state element that arrives after the first lookup activates the controls', async () => {
  const doc = fakeDocument({ stateText: undefined });
  const sent = [];
  const controls = controlsOn(doc, { fetchImpl: serverFetch(sent) });

  controls.setAppearance({ theme: 'dark' });
  assert.deepEqual(sent, []);

  doc.addStateElement(STATE_TEXT);
  controls.setAppearance({ theme: 'dark' });
  await tick();

  assert.equal(sent.length, 1, 'the late block is found and the change is saved');
});

test('an unreadable state element is reported once with its cause and is not parsed again', () => {
  const doc = fakeDocument({ stateText: 'not json' });
  const warnings = [];
  const controls = controlsOn(doc, { warnings });

  controls.restore();
  controls.restore();

  assert.equal(warnings.length, 1);
  assert.match(warnings[0], /not JSON/);
  assert.equal(doc.calls.getElementById, 1);
});

test('a refused save shows the notice in the card and an accepted save clears it', async () => {
  const notice = { hidden: true };
  const doc = fakeDocument({ stateText: STATE_TEXT, error: notice });
  const warnings = [];
  let refuse = true;
  const controls = createAppearanceControls({
    doc,
    fetchImpl: async (url, init) => {
      const answer = serverFetch([], { refuse })(url, init);
      return answer;
    },
    prefersDark: () => false,
    warn: (...args) => warnings.push(args.join(' ')),
  });

  controls.setAppearance({ panel: 10 });
  await tick();
  assert.equal(notice.hidden, false, 'the failure is visible on the page');
  assert.equal(warnings.length, 1, 'the failure is still logged');

  refuse = false;
  controls.setAppearance({ panel: 11 });
  await tick();
  assert.equal(notice.hidden, true, 'a saved look clears the notice');
});

test('reset shows the defaults the server stored', async () => {
  const doc = fakeDocument({ stateText: STATE_TEXT });
  const controls = controlsOn(doc, { fetchImpl: serverFetch([]) });
  controls.setAppearance({ theme: 'dark' });

  await controls.resetAppearance();

  assert.equal(doc.documentElement.attrs.get('data-theme-mode'), 'system');
});

test('registerMorphHook chains into idiomorph, or waits for the document when idiomorph is not there yet', async () => {
  const { registerMorphHook } = await import('./morph_hooks.js');
  const callbacks = {};
  const hook = (name) => (name === 'x' ? false : undefined);
  assert.equal(registerMorphHook(hook, { Idiomorph: { defaults: { callbacks } } }), true);
  assert.equal(callbacks.beforeAttributeUpdated('x', {}), false);

  const listeners = [];
  const late = { document: { addEventListener: (event, fn) => listeners.push([event, fn]) } };
  assert.equal(registerMorphHook(hook, late), false);
  assert.equal(listeners[0][0], 'DOMContentLoaded', 'a missing idiomorph is retried once the document has loaded');
  late.Idiomorph = { defaults: { callbacks: {} } };
  listeners[0][1]();
  assert.equal(late.Idiomorph.defaults.callbacks.beforeAttributeUpdated('x', {}), false);
});

// ----- the board and dashboard tab the user picked survives a refresh ---------------------------

// A minimal board: the tablist with its segments, and the panes that follow it. The segments carry role="tab"; the
// selected one has no data-board-tab, as the server renders it.
function tabFixture({ chosen = false } = {}) {
  const panes = { attrs: { 'data-tab': 'loose' }, _tabChosen: chosen, setAttribute(k, v) { this.attrs[k] = v; }, matches: (sel) => sel === '.board-panes, .dashboard-panes', querySelector: () => null };
  const tabs = { _tabChosen: chosen, matches: () => false, closest: () => null };
  const segment = (boardTab, selected) => ({
    dataset: boardTab ? { boardTab } : {},
    getAttribute: (name) => (name === 'role' ? 'tab' : null),
    closest: (sel) => (sel === '.board-tabs' ? tabs : null),
    matches: () => false,
    attrs: {},
    setAttribute(k, v) { this.attrs[k] = v; },
    classList: { toggle() {} },
    selected,
  });
  return { panes, tabs, segment };
}

test('a refresh keeps the tab the user picked, and a tab never picked follows the server default', async () => {
  const { keepClientState } = await import('./ui.js');
  const picked = tabFixture({ chosen: true });
  const untouched = tabFixture({ chosen: false });
  assert.equal(keepClientState('data-tab', picked.panes), false, 'the pane keeps the tab the user chose');
  assert.equal(keepClientState('aria-selected', picked.segment('graph', true)), false, 'the segment keeps aria-selected');
  assert.equal(keepClientState('class', picked.segment('loose', false)), false, 'the segment keeps segment-selected');
  assert.equal(keepClientState('data-tab', untouched.panes), undefined, 'no choice yet: the server default applies');
  assert.equal(keepClientState('aria-selected', untouched.segment('graph', true)), undefined);
  assert.equal(keepClientState('style', picked.panes), undefined, 'only the tab attributes are owned by the client');
});

test('switching a board tab marks the choice on its tabs and panes, so the next refresh keeps it', () => {
  const f = tabFixture();
  const graph = f.segment('graph', false);
  const loose = f.segment('loose', true);
  f.tabs.querySelectorAll = (sel) => (sel === '[data-board-tab]' ? [loose, graph] : []);
  f.tabs.closest = (sel) => (sel === '.board-list' ? boardList : null);
  const boardList = { querySelector: (sel) => (sel === '.board-panes' ? f.panes : null) };
  globalThis.sessionStorage = { setItem() {}, getItem: () => null };
  switchBoardTab(graph);
  assert.equal(f.tabs._tabChosen, true);
  assert.equal(f.panes._tabChosen, true);
  assert.equal(f.panes.attrs['data-tab'], 'graph');
});

test('restoreBoardTab finds the selected segment, which has no data-board-tab, and switches to it on narrow screens', () => {
  const f = tabFixture();
  const loose = f.segment('loose', true);
  const graph = f.segment('', false);
  const row = [loose, graph];
  loose.parentElement = { children: row };
  graph.parentElement = { children: row };
  f.tabs.querySelectorAll = (sel) => (sel === '[role="tab"]' ? row : []);
  f.tabs.querySelector = () => null;
  f.tabs.closest = (sel) => (sel === '.board-list' ? boardList : null);
  const boardList = { querySelector: (sel) => (sel === '.board-panes' ? f.panes : null) };
  const root = { querySelectorAll: (sel) => (sel === '.board-tabs' ? [f.tabs] : []) };
  globalThis.sessionStorage = { setItem() {}, getItem: () => 'graph' };
  globalThis.innerWidth = 400;
  restoreBoardTab(root);
  assert.equal(f.panes.attrs['data-tab'], 'graph', 'the saved graph tab is the second segment');
});

test('a menu follows its trigger when the page scrolls under it, and closes only when the trigger leaves the viewport', () => {
  const viewport = { width: 1000, height: 700 };
  // The trigger moved but is still on screen: the menu is placed again next to it, it stays open.
  assert.equal(menuAfterScroll({ top: 200, bottom: 230, left: 300, right: 340, width: 40, height: 30 }, viewport), 'follow');
  // The trigger scrolled above or below the viewport, or to the side: nothing to follow.
  assert.equal(menuAfterScroll({ top: -50, bottom: -20, left: 300, right: 340, width: 40, height: 30 }, viewport), 'close');
  assert.equal(menuAfterScroll({ top: 700, bottom: 730, left: 300, right: 340, width: 40, height: 30 }, viewport), 'close');
  // Partly visible still counts: the menu follows it.
  assert.equal(menuAfterScroll({ top: 680, bottom: 710, left: 300, right: 340, width: 40, height: 30 }, viewport), 'follow');
  assert.equal(menuAfterScroll({ top: 100, bottom: 130, left: 1010, right: 1050, width: 40, height: 30 }, viewport), 'close');
  // A trigger that is no longer rendered has nothing to follow.
  assert.equal(menuAfterScroll(null, viewport), 'close');
  assert.equal(menuAfterScroll({ top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0 }, viewport), 'close');
});

test('a menu closes when its trigger scrolls out of the inner container that clips it, though the trigger is still in the viewport', () => {
  const viewport = { width: 1000, height: 700 };
  // The trigger is on screen, but the scroll container that clips it ends above the trigger.
  const clip = { top: 300, bottom: 600, left: 0, right: 500, width: 500, height: 300 };
  assert.equal(menuAfterScroll({ top: 200, bottom: 230, left: 300, right: 340, width: 40, height: 30 }, viewport, [clip]), 'close');
  // Still visible inside its container: the menu follows it, and so does one partly visible there.
  assert.equal(menuAfterScroll({ top: 320, bottom: 350, left: 300, right: 340, width: 40, height: 30 }, viewport, [clip]), 'follow');
  assert.equal(menuAfterScroll({ top: 590, bottom: 620, left: 300, right: 340, width: 40, height: 30 }, viewport, [clip]), 'follow');
});

// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { LANGUAGE_CHANGED_EVENT, applyLanguage, isTerminalPath, keepLiveDock, paneNeedsRefresh, reviveLoadSlots } from './language.js';
import { dirtyFields, restoreDirtyFields } from './form_state.js';

// A fake element: attributes, a dataset view over them, and the properties the language code reads.
function element(attrs = {}, extra = {}) {
  return { attrs: { ...attrs }, getAttribute(name) { return name in this.attrs ? this.attrs[name] : null; }, setAttribute(name, value) { this.attrs[name] = value; }, dataset: { ...extra.dataset }, ...extra };
}

test('the language change is announced by the one event name the server sends and the client listens to', () => {
  assert.equal(LANGUAGE_CHANGED_EVENT, 'iw:language-changed');
});

test('a terminal is never reloaded: its session is live, so only the path /terminals and below count', () => {
  assert.equal(isTerminalPath('/terminals'), true);
  assert.equal(isTerminalPath('/terminals/s1'), true);
  assert.equal(isTerminalPath('/terminalsX'), false);
  assert.equal(isTerminalPath('/settings/language'), false);
  assert.equal(isTerminalPath(undefined), false);
});

test('a loaded dock pane that is not a terminal is refreshed in place; an unloaded pane or an inline one is not', () => {
  const loaded = { dataset: { loaded: 'true', src: '/dock/pane?path=%2Fsettings', path: '/settings' } };
  const terminal = { dataset: { loaded: 'true', src: '/dock/pane?path=%2Fterminals%2Fs1', path: '/terminals/s1' } };
  const notLoaded = { dataset: { src: '/dock/pane?path=%2Fx', path: '/x' } };
  const inline = { dataset: { loaded: 'true', src: '', path: '/x' } };
  assert.equal(paneNeedsRefresh(loaded), true);
  assert.equal(paneNeedsRefresh(terminal), false);
  assert.equal(paneNeedsRefresh(notLoaded), false);
  assert.equal(paneNeedsRefresh(inline), false);
});

test('the dock is vetoed from the morph only while a language change morphs the shell', async () => {
  const dock = element({ id: 'dock' }, { id: 'dock' });
  const other = element({ id: 'sidebar' }, { id: 'sidebar' });
  assert.equal(keepLiveDock(dock), undefined, 'outside a language change the hook decides nothing');

  const doc = fakeLiveDocument();
  const seen = [];
  await applyLanguage({
    ...fakeDeps(doc),
    morph: (live) => {
      seen.push(keepLiveDock(dock), keepLiveDock(other));
      return live;
    },
  });
  assert.deepEqual(seen, [false, undefined, false, undefined], 'the dock is kept and the rest is morphed, in every region');
  assert.equal(keepLiveDock(dock), undefined, 'the veto ends with the change');
});

test('applying a language updates the document language, title and confirm labels, morphs the shell and prompt regions, and refreshes the loaded non-terminal panes', async () => {
  const doc = fakeLiveDocument();
  const morphed = [];
  const processed = [];
  const requested = [];
  const location = { pathname: '/settings', search: '?x=1', hash: '#top' };
  const fetched = [];
  await applyLanguage({
    doc,
    location,
    fetchPage: async (url) => {
      fetched.push(url);
      return '<html lang="de"><head><title>Einstellungen</title></head><body data-confirm-ok="OK" data-confirm-cancel="Abbrechen"></body></html>';
    },
    parse: (html) => fakeFreshDocument(html),
    morph: (live, html) => morphed.push([live.dataset.languageRegion, html]),
    process: (el) => processed.push(el.dataset.languageRegion),
    requestPane: (src, pane) => requested.push([src, pane.dataset.path]),
  });
  assert.deepEqual(fetched, ['/settings?x=1'], 'the current page is read without the hash and the request is a full page');
  assert.equal(doc.documentElement.getAttribute('lang'), 'de');
  assert.equal(doc.title, 'Einstellungen');
  assert.equal(doc.body.getAttribute('data-confirm-ok'), 'OK');
  assert.equal(doc.body.getAttribute('data-confirm-cancel'), 'Abbrechen');
  assert.deepEqual(morphed.map(([region]) => region), ['shell', 'prompts']);
  assert.deepEqual(processed, ['shell', 'prompts'], 'the morphed fragments are processed by htmx again');
  assert.deepEqual(requested, [['/dock/pane?path=%2Fsettings', '/settings']], 'only the loaded non-terminal pane is refreshed');
});

test('the language change never reloads the page', () => {
  const source = readFileSync(new URL('./language.js', import.meta.url), 'utf8');
  assert.equal(/location\.reload|location\.href\s*=|location\.assign|location\.replace/.test(source), false);
});

test('a morph keeps a slot that already loaded: each load placeholder of the pane is replaced by a fresh copy and processed once', () => {
  const processed = [];
  globalThis.htmx = { process: (el) => processed.push(el) };
  try {
    const replaced = [];
    const placeholder = (name) => ({
      name,
      cloneNode() { return placeholder(`${name}-copy`); },
      replaceWith(node) { replaced.push([name, node.name]); },
    });
    const slot = placeholder('workspace-fields');
    const plain = placeholder('plain');
    const root = { querySelectorAll: (selector) => (selector === '[hx-trigger="load"][hx-swap="outerHTML"]' ? [slot] : [plain].slice(0, 0)) };
    reviveLoadSlots(root);
    assert.deepEqual(replaced, [['workspace-fields', 'workspace-fields-copy']]);
    assert.deepEqual(processed.map((el) => el.name), ['workspace-fields-copy']);
  } finally {
    delete globalThis.htmx;
  }
});

// ----- fakes -----------------------------------------------------------------------------------

function fakeLiveDocument() {
  const regions = {
    shell: element({}, { dataset: { languageRegion: 'shell' }, innerHTML: '<dock/>', querySelectorAll: () => [] }),
    prompts: element({}, { dataset: { languageRegion: 'prompts' }, innerHTML: '<prompt/>', querySelectorAll: () => [] }),
  };
  const panes = [
    element({}, { dataset: { dockPane: '', src: '/dock/pane?path=%2Fsettings', loaded: 'true', path: '/settings' } }),
    element({}, { dataset: { dockPane: '', src: '/dock/pane?path=%2Fterminals%2Fs1', loaded: 'true', path: '/terminals/s1' } }),
  ];
  return {
    documentElement: element({ lang: 'es' }),
    body: element({ 'data-confirm-ok': 'Aceptar' }),
    title: 'Configuración',
    querySelector(sel) {
      const match = /data-language-region="(\w+)"/.exec(sel);
      return match ? regions[match[1]] : null;
    },
    querySelectorAll(sel) {
      return sel === '[data-dock-pane][data-src]' ? panes : [];
    },
    regions,
  };
}

function fakeFreshDocument(html) {
  const lang = /lang="(\w+)"/.exec(html)?.[1];
  const title = /<title>([^<]*)<\/title>/.exec(html)?.[1] ?? '';
  const body = element({
    'data-confirm-ok': /data-confirm-ok="([^"]*)"/.exec(html)?.[1],
    'data-confirm-cancel': /data-confirm-cancel="([^"]*)"/.exec(html)?.[1],
  });
  const fresh = {
    shell: { innerHTML: '<dock/>' },
    prompts: { innerHTML: '' },
  };
  return {
    documentElement: element(lang ? { lang } : {}),
    title,
    body,
    querySelector(sel) {
      const match = /data-language-region="(\w+)"/.exec(sel);
      return match ? fresh[match[1]] : null;
    },
  };
}

// A form control as the browser exposes it: its current value and the one the server rendered (defaultValue).
function text(name, value, defaultValue = '') {
  return { name, checkable: false, value, defaultValue };
}

function box(name, checked, defaultChecked = false) {
  return { name, checkable: true, checked, defaultChecked };
}

function choice(name, value, defaultValue, options) {
  return { name, checkable: false, value, defaultValue, hasOption: (v) => options.includes(v) };
}

test('a form field the user changed is captured by name and occurrence; an untouched one is not', () => {
  const controls = [
    text('title', 'Borrador', ''),
    text('title', '', ''),
    text('prompt', '', ''),
    box('start_now', true, false),
    box('show_advanced', false, false),
    choice('priority', 'high', 'normal', ['low', 'normal', 'high']),
    choice('view_mode', 'normal', 'normal', ['normal', 'wide']),
    text('', 'sin nombre', ''),
  ];
  assert.deepEqual(dirtyFields(controls), [
    { name: 'title', index: 0, value: 'Borrador' },
    { name: 'start_now', index: 0, checked: true },
    { name: 'priority', index: 0, value: 'high' },
  ]);
});

test('the changed fields are put back on the controls the morph rendered, and only where the same field exists', () => {
  const saved = [
    { name: 'title', index: 0, value: 'Borrador' },
    { name: 'start_now', index: 0, checked: true },
    { name: 'priority', index: 0, value: 'high' },
    { name: 'gone', index: 0, value: 'x' },
    { name: 'priority', index: 0, value: 'urgent' },
  ];
  // The morph cleared the text, unchecked the box and reset the select to the server default.
  const fresh = [
    text('title', '', ''),
    box('start_now', false, false),
    choice('priority', 'normal', 'normal', ['low', 'normal', 'high']),
  ];
  restoreDirtyFields(fresh, saved);
  assert.equal(fresh[0].value, 'Borrador');
  assert.equal(fresh[1].checked, true);
  assert.equal(fresh[2].value, 'high', 'a value the select offers is restored');
});

test('a restored select keeps the server choice when the value it had is not offered any more', () => {
  const fresh = [choice('priority', 'normal', 'normal', ['low', 'normal'])];
  restoreDirtyFields(fresh, [{ name: 'priority', index: 0, value: 'urgent' }]);
  assert.equal(fresh[0].value, 'normal');
});

test('a language change keeps what the user typed: capture before the morph, restore after it, same values', () => {
  const before = [text('title', 'Título a medias', ''), box('start_now', true, false), text('prompt', '', '')];
  const saved = dirtyFields(before);
  // The morph rebuilds the fields from the server markup of the new language (empty, unchecked).
  const after = [text('title', '', ''), box('start_now', false, false), text('prompt', '', '')];
  restoreDirtyFields(after, saved);
  assert.deepEqual(dirtyFields(after), dirtyFields(before));
  assert.equal(after[0].value, 'Título a medias');
});

test('a language choice answered after a newer one does not replace it: the latest choice wins', async () => {
  const doc = fakeLiveDocument();
  const answers = [];
  const deps = fakeDeps(doc);
  const older = applyLanguage({ ...deps, fetchPage: () => new Promise((resolve) => answers.push(resolve)) });
  const newer = applyLanguage({ ...deps, fetchPage: () => new Promise((resolve) => answers.push(resolve)) });
  answers[1](pageIn('fr'));
  await newer;
  answers[0](pageIn('de'));
  await older;
  assert.equal(doc.documentElement.getAttribute('lang'), 'fr');
});

test('a language choice whose page cannot be read is reported, and the old language stays on screen', async () => {
  const doc = fakeLiveDocument();
  const reported = [];
  await applyLanguage({
    ...fakeDeps(doc),
    fetchPage: async () => { throw new Error('the page could not be read in the new language (502)'); },
    notify: (error) => reported.push(error.message),
  });
  assert.deepEqual(reported, ['the page could not be read in the new language (502)']);
  assert.equal(doc.documentElement.getAttribute('lang'), 'es');
});

test('a language change revives the load-once slots of the shell and prompts regions so they load in the new language; the live dock keeps its own', async () => {
  const doc = fakeLiveDocument();
  const replaced = [];
  const processed = [];
  const LOAD_SLOT = '[hx-trigger="load"][hx-swap="outerHTML"]';
  const slot = (name, inDock) => ({
    name,
    closest: (sel) => (inDock && sel === '#dock' ? {} : null),
    cloneNode: () => ({ name: `${name}-copy` }),
    replaceWith: (node) => replaced.push([name, node.name]),
  });
  doc.regions.prompts.querySelectorAll = (sel) => (sel === LOAD_SLOT ? [slot('agent-mode-prompt-slot', false)] : []);
  doc.regions.shell.querySelectorAll = (sel) => (sel === LOAD_SLOT ? [slot('dock-pane-slot', true)] : []);
  await applyLanguage({
    ...fakeDeps(doc),
    process: (el) => { if (el.name) processed.push(el.name); },
  });
  assert.deepEqual(replaced, [['agent-mode-prompt-slot', 'agent-mode-prompt-slot-copy']]);
  assert.deepEqual(processed, ['agent-mode-prompt-slot-copy'], 'the fresh placeholder is processed once, so htmx loads it');
});

function pageIn(lang) {
  return `<html lang="${lang}"><head><title>T</title></head><body></body></html>`;
}

function fakeDeps(doc) {
  return {
    doc,
    location: { pathname: '/', search: '' },
    fetchPage: async () => '<html lang="de"><head><title>T</title></head><body></body></html>',
    parse: (html) => fakeFreshDocument(html),
    morph: () => {},
    process: () => {},
    requestPane: () => {},
  };
}

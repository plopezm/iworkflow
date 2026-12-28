// Tests of the bot tab memory (bots_tabs.js), under plain Node with a small fake DOM: the tab a bot's page leaves stays in the
// page, hidden, and comes back as the same element.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { STASH_ATTR, holdsOpenEditor, insideStash, installBotsTabs, keepTabOnSwap, pruneTabs, restoreTypedValues, shouldKeepOnRemoval, tabRouteOf, typedValuesOf } from './bots_tabs.js';

// fakeNode is the part of an element the module reads: attributes, children, a parent, and the moves the DOM allows.
function fakeNode(tag, attrs = {}, children = []) {
  const node = {
    tag,
    tagName: tag.toUpperCase(),
    attrs: { ...attrs },
    children: [],
    parentElement: null,
    hasAttribute(name) { return Object.prototype.hasOwnProperty.call(this.attrs, name); },
    getAttribute(name) { return this.hasAttribute(name) ? this.attrs[name] : null; },
    setAttribute(name, value) { this.attrs[name] = String(value); },
    appendChild(child) { detach(child); child.parentElement = node; node.children.push(child); return child; },
    insertBefore(child, ref) {
      detach(child);
      const at = ref ? node.children.indexOf(ref) : -1;
      child.parentElement = node;
      if (at < 0) node.children.push(child); else node.children.splice(at, 0, child);
      return child;
    },
    remove() { detach(node); },
  };
  for (const child of children) node.appendChild(child);
  return node;
}

function detach(child) {
  const parent = child.parentElement;
  if (parent) parent.children.splice(parent.children.indexOf(child), 1);
  child.parentElement = null;
}

// all lists every node of a tree, the root included, in document order.
function all(node, out = []) {
  out.push(node);
  for (const child of node.children) all(child, out);
  return out;
}

// fakeDoc is a page: a body with the listeners it records, the nodes of its tree, and the query the module uses.
function fakeDoc(root) {
  const listeners = {};
  return {
    listeners,
    body: { addEventListener: (name, fn) => { (listeners[name] ||= []).push(fn); } },
    createElement: (tag) => fakeNode(tag),
    querySelectorAll: (selector) => {
      const match = /^\[([^\]=]+)\]$/.exec(selector);
      if (!match) throw new Error(`unsupported selector ${selector}`);
      return all(root).filter((node) => node.hasAttribute(match[1]));
    },
  };
}

// bots builds a bot screen: the shell with its header and tab row, and the panel of the tab open.
function botShell(botId, tab) {
  const header = fakeNode('header', { id: `bot-header-${botId}`, 'data-bot-header': '', 'data-bot-id': botId });
  const row = fakeNode('div', {}, [header]);
  const panel = fakeNode('div', { id: `bot-panel-${botId}-${tab}`, 'data-bot-panel': '', 'data-bot-panel-tab': tab }, [
    fakeNode('textarea', { name: 'content' }),
  ]);
  return { shell: fakeNode('div', { 'data-bots-shell': '' }, [row, panel]), panel };
}

// swap is the detail of a beforeSwap of a shell answer to path.
const swap = (shell, path) => ({ target: shell, requestConfig: { path }, shouldSwap: true });

test('tabRouteOf reads the bot and the tab of a bot tab address, and nothing else', () => {
  assert.deepEqual(tabRouteOf('/bots/bot/atlas/tab/knowledge'), { bot: 'atlas', tab: 'knowledge' });
  assert.deepEqual(tabRouteOf('/bots/bot/a%20b/tab/history?session=2'), { bot: 'a b', tab: 'history' });
  assert.equal(tabRouteOf('/bots/section/bots'), null);
  assert.equal(tabRouteOf('/bots'), null);
});

test('switching to another tab of the same bot keeps the tab left as the same element, hidden in the shell', () => {
  const { shell, panel } = botShell('atlas', 'chat');
  const draft = panel.children[0];
  const doc = fakeDoc(shell);
  keepTabOnSwap(doc, swap(shell, '/bots/bot/atlas/tab/knowledge'));

  const stash = shell.children.find((child) => child.hasAttribute(STASH_ATTR));
  assert.ok(stash, 'the shell holds a stash of the bot tabs');
  assert.equal(stash.getAttribute(STASH_ATTR), 'atlas');
  // The shell's morph pairs the old children with the new ones by tag: the stash must not share the tag of a panel (a div).
  assert.equal(stash.tag, 'section', 'the stash is not a div, so the morph does not take it for a panel');
  assert.equal(stash.getAttribute('id'), 'bot-stash-atlas', 'the stash has an id of its own');
  assert.ok(stash.hasAttribute('hidden'), 'the stash is hidden');
  assert.equal(stash.children[0], panel, 'the tab left sits in the stash');
  assert.equal(stash.children[0].children[0], draft, 'what was typed in it is the same element');
  assert.equal(shell.children.filter((child) => child.hasAttribute('data-bot-panel')).length, 0, 'no tab is shown until the answer lands');
});

test('coming back to a kept tab moves the same element before the stash, so the morph matches it by id', () => {
  const { shell, panel } = botShell('atlas', 'chat');
  const doc = fakeDoc(shell);
  keepTabOnSwap(doc, swap(shell, '/bots/bot/atlas/tab/knowledge'));
  keepTabOnSwap(doc, swap(shell, '/bots/bot/atlas/tab/chat'));

  const shown = shell.children.find((child) => child.hasAttribute('data-bot-panel'));
  assert.equal(shown, panel, 'the chat tab is the element the user left');
  assert.equal(shell.children.indexOf(shown) < shell.children.findIndex((child) => child.hasAttribute(STASH_ATTR)), true, 'the shown tab comes before the stash');
  assert.equal(shell.children.filter((child) => child.getAttribute('id') === 'bot-panel-atlas-chat').length, 1, 'the chat tab appears once');
});

test('a tab that stays the same does not move anything', () => {
  const { shell, panel } = botShell('atlas', 'chat');
  keepTabOnSwap(fakeDoc(shell), swap(shell, '/bots/bot/atlas/tab/chat'));
  assert.equal(shell.children.some((child) => child.hasAttribute(STASH_ATTR)), false, 'no stash is made for the tab on screen');
  assert.equal(shell.children.includes(panel), true);
});

test('leaving the bot (another bot, a section, the list) drops its stash', () => {
  const { shell } = botShell('atlas', 'chat');
  const doc = fakeDoc(shell);
  keepTabOnSwap(doc, swap(shell, '/bots/bot/atlas/tab/knowledge'));
  keepTabOnSwap(doc, swap(shell, '/bots/bot/beta/tab/chat'));
  assert.equal(shell.children.some((child) => child.hasAttribute(STASH_ATTR)), false, 'a tab of another bot does not reuse the stash');

  const again = botShell('atlas', 'chat');
  const doc2 = fakeDoc(again.shell);
  keepTabOnSwap(doc2, swap(again.shell, '/bots/bot/atlas/tab/knowledge'));
  keepTabOnSwap(doc2, swap(again.shell, '/bots/section/bots'));
  assert.equal(again.shell.children.some((child) => child.hasAttribute(STASH_ATTR)), false, 'the list drops the stash');
});

test('a swap that does not apply (shouldSwap false) moves nothing', () => {
  const { shell, panel } = botShell('atlas', 'chat');
  keepTabOnSwap(fakeDoc(shell), { target: shell, requestConfig: { path: '/bots/bot/atlas/tab/knowledge' }, shouldSwap: false });
  assert.equal(shell.children.includes(panel), true);
});

test('pruning removes the stash of a bot whose page is no longer on the page', () => {
  const { shell } = botShell('atlas', 'chat');
  const doc = fakeDoc(shell);
  keepTabOnSwap(doc, swap(shell, '/bots/bot/atlas/tab/knowledge'));
  shell.children[0].children[0].remove(); // the header of atlas leaves the page with its bot screen
  pruneTabs(doc);
  assert.equal(shell.children.some((child) => child.hasAttribute(STASH_ATTR)), false, 'the header of atlas is gone');

  const page = botShell('atlas', 'chat');
  const doc2 = fakeDoc(page.shell);
  keepTabOnSwap(doc2, swap(page.shell, '/bots/bot/atlas/tab/knowledge'));
  pruneTabs(doc2);
  assert.equal(page.shell.children.some((child) => child.hasAttribute(STASH_ATTR)), true, 'a page still on screen keeps its stash');
});

test('a request from a hidden tab is cancelled, a request from the shown tab is not', () => {
  const { shell, panel } = botShell('atlas', 'chat');
  const doc = fakeDoc(shell);
  keepTabOnSwap(doc, swap(shell, '/bots/bot/atlas/tab/knowledge'));
  const stash = shell.children.find((child) => child.hasAttribute(STASH_ATTR));
  const hidden = stash.children[0].children[0];
  assert.equal(insideStash(hidden), true);
  assert.equal(insideStash(panel.children[0]), true);
  const shown = fakeNode('button', {}, []);
  shell.insertBefore(shown, stash);
  assert.equal(insideStash(shown), false);
});

test('the module installs its listeners on the body of the page', () => {
  const { shell } = botShell('atlas', 'chat');
  const doc = fakeDoc(shell);
  assert.equal(installBotsTabs(doc), true);
  for (const name of ['htmx:beforeRequest', 'htmx:beforeSwap', 'htmx:afterSettle']) {
    assert.equal(Array.isArray(doc.listeners[name]) && doc.listeners[name].length > 0, true, `${name} is listened to`);
  }
  assert.equal(installBotsTabs({}), false, 'a page without a body is left alone');
});

test('a request issued from a hidden tab is cancelled by the beforeRequest listener', () => {
  const { shell } = botShell('atlas', 'chat');
  const doc = fakeDoc(shell);
  installBotsTabs(doc);
  keepTabOnSwap(doc, swap(shell, '/bots/bot/atlas/tab/knowledge'));
  const stash = shell.children.find((child) => child.hasAttribute(STASH_ATTR));
  const event = { target: stash.children[0].children[0], defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
  doc.listeners['htmx:beforeRequest'].forEach((fn) => fn(event));
  assert.equal(event.defaultPrevented, true, 'a poll of a hidden tab does not reach the server');
});

// editorIn is a card that wraps an open editor, as the schedule editor sits in its card.
const editorIn = (card) => fakeNode('section', {}, [fakeNode('form', { 'data-keep-open': '' }, [fakeNode('input', { name: 'name' })])]);

test('an editor the user opened is kept by the removal of its own node or of the card that wraps it', () => {
  const form = fakeNode('form', { 'data-keep-open': '' });
  assert.equal(holdsOpenEditor(form), true);
  const card = editorIn();
  assert.equal(holdsOpenEditor(card), true, 'the card that wraps the editor is kept with it');
  assert.equal(holdsOpenEditor(fakeNode('section', {}, [fakeNode('div', {})])), false, 'a card with no editor is not kept');
  assert.equal(shouldKeepOnRemoval(card, { shell: null, typed: new Map() }), true, 'while a tab comes back, the card is kept');
  assert.equal(shouldKeepOnRemoval(card, null), false, 'outside a return, the card is removed by the morph');
});

// control is a fake form control: a text input, a checkbox or a select, with the default the server rendered.
function control(tag, name, { value = '', defaultValue = value, type = 'text', checked = false, defaultChecked = checked, options = [] } = {}) {
  const node = fakeNode(tag, { name });
  Object.assign(node, { name, type, value, defaultValue, checked, defaultChecked, options });
  return node;
}

test('what the user typed comes back on the kept tab where the server default did not change', () => {
  const kept = fakeNode('div', {}, [control('TEXTAREA', 'message', { value: 'borrador', defaultValue: '' }), control('INPUT', 'name', { value: 'Nuevo', defaultValue: 'Nuevo' })]);
  const typed = typedValuesOf(kept);
  assert.deepEqual([...typed.keys()], ['message#0'], 'only the changed control is typed');

  const refreshed = fakeNode('div', {}, [control('TEXTAREA', 'message', { value: '', defaultValue: '' }), control('INPUT', 'name', { value: 'Nuevo', defaultValue: 'Nuevo' })]);
  restoreTypedValues(refreshed, typed);
  assert.equal(refreshed.children[0].value, 'borrador', 'the draft is back');
});

test('a default the server moved is not overwritten by what the user typed before', () => {
  const kept = fakeNode('div', {}, [control('INPUT', 'name', { value: 'mio', defaultValue: 'viejo' })]);
  const typed = typedValuesOf(kept);
  const refreshed = fakeNode('div', {}, [control('INPUT', 'name', { value: 'nuevo', defaultValue: 'nuevo' })]);
  restoreTypedValues(refreshed, typed);
  assert.equal(refreshed.children[0].value, 'nuevo', 'the server value wins where its default changed');
});

test('a checkbox the user changed comes back checked when its default did not change', () => {
  const kept = fakeNode('div', {}, [control('INPUT', 'toolsets', { type: 'checkbox', checked: true, defaultChecked: false })]);
  const typed = typedValuesOf(kept);
  const refreshed = fakeNode('div', {}, [control('INPUT', 'toolsets', { type: 'checkbox', checked: false, defaultChecked: false })]);
  restoreTypedValues(refreshed, typed);
  assert.equal(refreshed.children[0].checked, true);
});

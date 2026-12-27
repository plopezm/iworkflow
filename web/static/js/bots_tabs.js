// Keeps the tab of a bot's page that the user leaves, so that coming back to it shows the same panel: what was typed in it, its
// open editors, its open confirmations and its open details (odd/tasks/bots-ui-redesign.md, S11). The server stays the source of
// truth: a tab that comes back is still answered by the server, and the answer morphs the kept panel (Idiomorph matches the two
// by their panel id), so the page shows current data without a reload.
//
// The kept tabs live in a hidden stash inside the shell, not outside the page. A request of a tab that is in flight answers its
// own targets (ids) only while they are in the page, so a stash keeps a save or a send that lands after the switch in place. The
// stash is kept through the shell's morph (a removal hook), and a stash whose bot is no longer on the page is removed. A request
// from inside the stash is cancelled: the hidden tab does not poll (its own triggers also skip a hidden element).
//
// Rules:
//   - a switch to another tab of the same bot moves the tab on screen into the stash and brings back the kept tab of the one
//     asked for, as the same element;
//   - a request that stays on the same tab moves nothing (the morph updates the panel in place);
//   - a request that leaves the bot (another bot, a section, the list) drops the stash of that bot;
//   - a swap that does not apply (shouldSwap false) moves nothing;
//   - a kept tab that comes back keeps what the user typed where the server's default did not change (the morph writes the
//     server's values over the controls otherwise), and the editors and confirmations the user opened (data-keep-open) stay in
//     the page during that morph: the server does not render them, so the morph would remove them.

import { registerMorphRemoveHook } from './morph_hooks.js';

const KEEP_OPEN_ATTR = 'data-keep-open';
// Controls that carry no user value (the same skip form_state.js uses).
const SKIPPED_TYPES = ['hidden', 'file', 'submit', 'button', 'image', 'reset'];

export const STASH_ATTR = 'data-bot-stash';
const STASH_ID_PREFIX = 'bot-stash-';
const SHELL_ATTR = 'data-bots-shell';
const HEADER_ATTR = 'data-bot-header';
const BOT_ATTR = 'data-bot-id';
const PANEL_ATTR = 'data-bot-panel';
const TAB_ATTR = 'data-bot-panel-tab';
const TAB_PATH = /^\/bots\/bot\/([^/]+)\/tab\/([^/?#]+)/;

// tabRouteOf reads the bot and the tab a bot tab address names, or returns null for any other address.
export function tabRouteOf(path) {
  const match = TAB_PATH.exec(path || '');
  return match ? { bot: decodeURIComponent(match[1]), tab: decodeURIComponent(match[2]) } : null;
}

// insideStash says whether a node sits in a stash of kept tabs.
export function insideStash(node) {
  for (let current = node; current; current = current.parentElement) {
    if (current.hasAttribute?.(STASH_ATTR)) return true;
  }
  return false;
}

// childOf returns the first child of node that matches, or null.
function childOf(node, matches) {
  return Array.from(node?.children ?? []).find(matches) ?? null;
}

const hasAttr = (name) => (node) => node.hasAttribute?.(name) === true;

// removeNode takes a node out of the page, through htmx when it is loaded, so that the timers of its triggers stop with it.
function removeNode(node) {
  if (globalThis.htmx?.remove) globalThis.htmx.remove(node);
  else node.remove();
}

// stashOf returns the stash of the shell, making it (hidden, after the panel on screen) when there is none. Idiomorph pairs the
// old children of a node with the new ones by tag when no id decides it, so the stash is a section: the panels are divs, and a
// div stash would be morphed into the next panel. It has an id of its own too, for the same reason.
function stashOf(shell, bot, doc) {
  const existing = childOf(shell, hasAttr(STASH_ATTR));
  if (existing) return existing;
  const stash = doc.createElement('section');
  stash.setAttribute('id', `${STASH_ID_PREFIX}${bot}`);
  stash.setAttribute(STASH_ATTR, bot);
  stash.setAttribute('hidden', '');
  shell.appendChild(stash);
  return stash;
}

// dropStash removes the stash of the shell, if it has one.
function dropStash(shell) {
  const stash = childOf(shell, hasAttr(STASH_ATTR));
  if (stash) removeNode(stash);
}

// returning is the kept tab that the answer on its way brings back: the shell it belongs to, and what the user had typed in it.
let returning = null;

// descendantsOf lists every element under node, in document order.
function descendantsOf(node, out = []) {
  for (const child of node?.children ?? []) {
    out.push(child);
    descendantsOf(child, out);
  }
  return out;
}

// keyedControls lists the controls of a panel that carry a value, each with its key: its name and its occurrence among the controls
// of that name (the key form_state.js uses).
function keyedControls(panel) {
  const seen = new Map();
  const out = [];
  for (const control of descendantsOf(panel)) {
    if (!['INPUT', 'TEXTAREA', 'SELECT'].includes(control.tagName) || !control.name || SKIPPED_TYPES.includes(control.type)) continue;
    const occurrence = seen.get(control.name) ?? 0;
    seen.set(control.name, occurrence + 1);
    out.push({ key: `${control.name}#${occurrence}`, control });
  }
  return out;
}

// baseOf is the value the server rendered for a control: its default value, its default checked state, or the option it renders
// selected.
function baseOf(control) {
  if (control.type === 'checkbox' || control.type === 'radio') return { checked: control.defaultChecked };
  if (control.tagName === 'SELECT') {
    const selected = Array.from(control.options ?? []).find((option) => option.defaultSelected) ?? control.options?.[0];
    return { value: selected?.value ?? '' };
  }
  return { value: control.defaultValue };
}

// typedValuesOf returns what the user changed in a panel: each changed control, with the server value it had (its base).
export function typedValuesOf(panel) {
  const typed = new Map();
  for (const { key, control } of keyedControls(panel)) {
    const base = baseOf(control);
    const changed = 'checked' in base ? control.checked !== base.checked : control.value !== base.value;
    if (changed) typed.set(key, { base, value: control.value, checked: control.checked });
  }
  return typed;
}

// restoreTypedValues puts back what the user typed on the controls of a panel the morph refreshed. A value comes back only where the
// server's default did not change: a default the server moved is the newer answer, and it stays.
export function restoreTypedValues(panel, typed) {
  for (const { key, control } of keyedControls(panel)) {
    const field = typed.get(key);
    if (!field) continue;
    const base = baseOf(control);
    if ('checked' in field.base) {
      if (base.checked === field.base.checked) control.checked = field.checked;
    } else if (base.value === field.base.value) {
      const fits = control.tagName !== 'SELECT' || Array.from(control.options ?? []).some((option) => option.value === field.value);
      if (fits) control.value = field.value;
    }
  }
}

// holdsOpenEditor says whether a node is, or wraps, an editor or a confirmation the user opened: the server does not render it, so a
// morph that drops the node drops the editor with it (a schedule editor sits in the card that wraps it).
export function holdsOpenEditor(node) {
  if (node?.hasAttribute?.(KEEP_OPEN_ATTR) === true) return true;
  return descendantsOf(node).some((child) => child.hasAttribute?.(KEEP_OPEN_ATTR) === true);
}

// shouldKeepOnRemoval says whether the morph of a shell must leave a node in the page: the stash of the kept tabs, and, while a kept
// tab comes back, the editors and confirmations the user opened.
export function shouldKeepOnRemoval(node, pending = returning) {
  if (node?.hasAttribute?.(STASH_ATTR)) return true;
  return Boolean(pending) && holdsOpenEditor(node);
}

// keepTabOnSwap is the beforeSwap of a shell answer. A switch to another tab of the bot on screen moves the tab on screen into the
// stash and brings back the kept tab asked for, so the answer morphs that same element. Any other answer that replaces the shell
// leaves the bot, and the stash goes with it.
export function keepTabOnSwap(doc, detail) {
  const shell = detail?.target;
  if (!shell?.hasAttribute?.(SHELL_ATTR) || detail.shouldSwap === false) return;
  const route = tabRouteOf(detail.requestConfig?.path);
  const header = descendantsOf(shell).find(hasAttr(HEADER_ATTR)) ?? null;
  const shown = header?.getAttribute(BOT_ATTR) ?? '';
  if (!route || !shown || route.bot !== shown) {
    dropStash(shell);
    return;
  }
  const active = childOf(shell, hasAttr(PANEL_ATTR));
  if (active?.getAttribute(TAB_ATTR) === route.tab) return;
  const stash = stashOf(shell, shown, doc);
  if (active) stash.appendChild(active);
  const kept = childOf(stash, (node) => node.getAttribute?.(TAB_ATTR) === route.tab);
  if (kept) {
    returning = { shell, typed: typedValuesOf(kept) };
    shell.insertBefore(kept, stash);
  }
}

// settleReturn puts back what the user typed in the kept tab once its answer has morphed it.
export function settleReturn(shell) {
  if (!returning || returning.shell !== shell) return;
  const active = childOf(shell, hasAttr(PANEL_ATTR));
  if (active) restoreTypedValues(active, returning.typed);
  returning = null;
}

// pruneTabs removes the stash of every bot whose page is no longer on the page.
export function pruneTabs(doc) {
  const shown = new Set(Array.from(doc.querySelectorAll(`[${HEADER_ATTR}]`), (header) => header.getAttribute(BOT_ATTR)));
  for (const stash of Array.from(doc.querySelectorAll(`[${STASH_ATTR}]`))) {
    if (!shown.has(stash.getAttribute(STASH_ATTR))) removeNode(stash);
  }
}

// installBotsTabs wires the rules to a page. It does nothing on a page without a body.
export function installBotsTabs(doc = globalThis.document) {
  if (!doc?.body) return false;
  doc.body.addEventListener('htmx:beforeRequest', (event) => {
    if (insideStash(event.target)) event.preventDefault();
  });
  doc.body.addEventListener('htmx:beforeSwap', (event) => keepTabOnSwap(doc, event.detail));
  doc.body.addEventListener('htmx:afterSettle', (event) => {
    settleReturn(event.target);
    pruneTabs(doc);
  });
  // A failed answer leaves no morph to settle: the kept tab keeps what it has.
  for (const name of ['htmx:responseError', 'htmx:sendError', 'htmx:swapError']) {
    doc.body.addEventListener(name, () => { returning = null; });
  }
  // The shell's morph does not have the stash, nor the editors the server does not render, in its answer: the removal hook keeps
  // them in the page.
  registerMorphRemoveHook((node) => (shouldKeepOnRemoval(node) ? false : undefined));
  return true;
}

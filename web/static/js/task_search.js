// The search window of a running task (S2, S4, S6, S9): a dialog over the page that searches the files, the content, the
// symbols and the actions of the task and its related projects. The server renders the window (task_search.go, the
// components of the tasks module) and answers the results and the preview by morph; this module opens and closes it, moves
// the selection, opens a file in the file panel of the task (task_files_panel.js) and runs the actions of the page.
//
// The pure functions at the top hold the rules and are tested in task_search_test.mjs; the wiring below them is the browser
// part. The window is opened by two lone Shift presses, or by its magnifier button, on the focused or the visible task.

import { fileOpenDetail, OPEN_FILE_EVENT } from './task_files_panel.js';
import { requestFrom } from './htmx_source.js';
import { registerMorphNodeHook } from './morph_hooks.js';

export const DOUBLE_SHIFT_MS = 400;
export const PREVIEW_SWAP = 'morph:innerHTML';

// The control of each action of the window, in the page of the task. The window runs it with a click. The window's own
// option carries the same data-search-action, so the selector leaves the options out: the click must reach the page control.
const NOT_OPTION = ':not([data-task-search-option])';
export const ACTION_TARGETS = Object.freeze({
  changes: `[data-search-action="changes"]${NOT_OPTION}`,
  'open-with': `[data-search-action="open-with"]${NOT_OPTION}`,
  terminal: `a[data-dock-link][href$="/terminal"]${NOT_OPTION}`,
});

const ROOT = '[data-task-search]';
const INPUT = '[data-task-search-input]';
const CAT_INPUT = '[data-task-search-cat-input]';
const RESULTS = '[data-task-search-results]';
const REPLY = '[data-search-reply]';
const PREVIEW = '[data-task-search-preview]';
const OPTION = '[data-task-search-option]';
const CATEGORIES = ['all', 'files', 'content', 'symbols', 'actions'];
const RUN_EVENT = 'iwf-task-search-run';

// ----- rules ------------------------------------------------------------------------------------

/**
 * One key event of the Shift detection. Two lone Shift presses within DOUBLE_SHIFT_MS open the window; any other key in
 * between cancels the pair, and a held Shift is not a second press. It returns the next state and whether to open.
 */
export function nextShiftState(previous, event, now) {
  if (event?.key === 'Shift' && !event.repeat) {
    if (previous && now - previous <= DOUBLE_SHIFT_MS) return { state: 0, open: true };
    return { state: now, open: false };
  }
  return { state: 0, open: false };
}

/** The next filter in Tab order (Shift+Tab backwards). An unknown filter counts as the first one. */
export function nextCategory(current, order, backwards) {
  const index = order.indexOf(current);
  const base = index < 0 ? 0 : index;
  const step = backwards ? -1 : 1;
  return order[(base + step + order.length) % order.length];
}

/** The index of the next option, wrapping at both ends. With no option there is no selection (-1). */
export function moveIndex(current, count, delta) {
  if (count <= 0) return -1;
  return (((current + delta) % count) + count) % count;
}

/** A reply is shown only when it answers the query and the filter that are typed now. */
export function isCurrentReply(reply, now) {
  return reply?.q === now?.q && reply?.cat === now?.cat;
}

/** The window to open: the one of the focused task, else the first visible one. A hidden page is never chosen. */
export function pickWindow(windows) {
  const visible = windows.filter((item) => item.visible);
  return visible.find((item) => item.focused) ?? visible[0] ?? null;
}

/** The preview request of a hit: its scope, its path and its line (0 for the top). */
export function previewUrl(taskId, option) {
  const params = new URLSearchParams({
    scope: String(option.scope ?? ''),
    path: String(option.path ?? ''),
    line: String(option.line ?? 0),
  });
  return `/tasks/${taskId}/search/preview?${params.toString()}`;
}

/** The open-file detail of a file option, checked as the file panel checks it. An action option opens no file. */
export function optionDetail(option) {
  if (!option || option.searchAction) return null;
  return fileOpenDetail({
    taskId: option.taskId,
    key: option.key,
    title: option.title,
    url: option.url,
    line: Number(option.line),
  });
}

/** A preview is shown only for the hit that is selected now. */
export function isCurrentPreview(key, selectedKey) {
  return typeof key === 'string' && key !== '' && key === selectedKey;
}

/**
 * The morph hook of the window. While the window is open, the page refresh keeps it as it is: its query, its selection and
 * its results are client state. A closed window, or a window of another task, takes the new shell.
 */
export function keepsTaskSearch(oldNode, newNode) {
  if (!oldNode?.matches?.(ROOT) || !newNode?.matches?.(ROOT)) return undefined;
  if (oldNode.id !== newNode.id || oldNode.dataset.taskId !== newNode.dataset.taskId) return undefined;
  return oldNode.hidden ? undefined : false;
}

// ----- the window -------------------------------------------------------------------------------

let shiftAt = 0;
let open = null;
let opener = null;

const roots = () => [...document.querySelectorAll(ROOT)];
const optionsOf = (root) => [...root.querySelectorAll(OPTION)];
const pageOf = (root) => root.parentElement;
const inputOf = (root) => root.querySelector(INPUT);
const isVisible = (element) => Boolean(element?.getClientRects?.().length);

function openRoot() {
  if (open && open.isConnected && !open.hidden) return open;
  open = null;
  return null;
}

function selectedIndex(root) {
  return optionsOf(root).findIndex((option) => option.getAttribute('aria-selected') === 'true');
}

function currentCategory(root) {
  return root.querySelector(CAT_INPUT)?.value ?? 'all';
}

/** Opens the window: the focus goes to the query, and comes back to the opener when the window closes. */
export function openWindow(root) {
  if (!root || !root.hidden) return;
  opener = document.activeElement;
  open = root;
  root.hidden = false;
  const input = inputOf(root);
  input?.focus();
  input?.select?.();
}

export function closeWindow(root) {
  if (!root || root.hidden) return;
  root.hidden = true;
  const back = opener;
  open = null;
  opener = null;
  if (back?.isConnected && !root.contains(back)) {
    back.focus?.();
    return;
  }
  document.querySelector(`[data-task-search-open][data-target="${root.id}"]`)?.focus();
}

function setSelected(root, index) {
  const list = optionsOf(root);
  list.forEach((option, position) => option.setAttribute('aria-selected', String(position === index)));
  const input = inputOf(root);
  const current = list[index] ?? null;
  if (current) input?.setAttribute('aria-activedescendant', current.id);
  else input?.removeAttribute('aria-activedescendant');
  current?.scrollIntoView?.({ block: 'nearest' });
  showPreview(root, current);
}

function showPreview(root, option) {
  const pane = root.querySelector(PREVIEW);
  if (!pane) return;
  if (!option || option.dataset.searchAction) {
    pane.hidden = true;
    return;
  }
  pane.hidden = false;
  requestFrom(pane, 'GET', previewUrl(root.dataset.taskId, option.dataset), { target: pane, swap: PREVIEW_SWAP });
}

function selectedKeyOf(root) {
  return optionsOf(root)[selectedIndex(root)]?.dataset.key ?? '';
}

function setCategory(root, category) {
  const input = root.querySelector(CAT_INPUT);
  if (input) input.value = category;
  for (const button of root.querySelectorAll('[data-task-search-cat]')) {
    button.setAttribute('aria-pressed', String(button.dataset.taskSearchCat === category));
  }
  const query = inputOf(root);
  globalThis.htmx?.trigger(query, RUN_EVENT);
  query?.focus();
}

// The options on the screen answer the query and the filter typed now. While a new answer is pending, or the new search
// failed, the list still shows the answer of an older query: its options must not run.
function listAnswersNow(root) {
  const reply = root.querySelector(REPLY)?.dataset;
  const now = { q: inputOf(root)?.value ?? '', cat: currentCategory(root) };
  return isCurrentReply(reply ? { q: reply.q, cat: reply.cat } : null, now);
}

/** Runs an option: an action clicks its control of the page; a file opens in the file panel of the task. */
function activate(root, option) {
  if (!listAnswersNow(root)) return;
  if (option.dataset.searchAction) {
    const selector = ACTION_TARGETS[option.dataset.searchAction];
    const page = pageOf(root);
    closeWindow(root);
    if (selector) page?.querySelector(selector)?.click();
    return;
  }
  const detail = optionDetail(option.dataset);
  if (!detail) return;
  closeWindow(root);
  document.dispatchEvent(new CustomEvent(OPEN_FILE_EVENT, { detail, bubbles: true }));
}

function trapFocus(root, event) {
  const focusables = [...root.querySelectorAll('button:not([disabled]), input:not([disabled])')];
  if (focusables.length === 0) return;
  event.preventDefault();
  const index = focusables.indexOf(document.activeElement);
  const last = focusables.length - 1;
  let next;
  if (event.shiftKey) next = index <= 0 ? last : index - 1;
  else next = index < 0 || index === last ? 0 : index + 1;
  focusables[next].focus();
}

function onWindowKey(root, event) {
  switch (event.key) {
    case 'Escape':
      event.preventDefault();
      closeWindow(root);
      return;
    case 'ArrowDown':
    case 'ArrowUp':
      event.preventDefault();
      setSelected(root, moveIndex(selectedIndex(root), optionsOf(root).length, event.key === 'ArrowDown' ? 1 : -1));
      return;
    case 'Enter': {
      if (event.isComposing || !event.target?.matches?.(INPUT)) return;
      event.preventDefault();
      const option = optionsOf(root)[selectedIndex(root)];
      if (option) activate(root, option);
      return;
    }
    case 'Tab':
      if (event.target?.matches?.(INPUT)) {
        event.preventDefault();
        setCategory(root, nextCategory(currentCategory(root), CATEGORIES, event.shiftKey));
        return;
      }
      trapFocus(root, event);
      return;
    default:
  }
}

// The window opened by two lone Shift presses is the one of the focused task, else of the visible one.
function onShiftKey(event) {
  const next = nextShiftState(shiftAt, event, Date.now());
  shiftAt = next.state;
  if (!next.open) return;
  const target = pickWindow(
    roots().map((root) => ({
      root,
      visible: isVisible(pageOf(root)),
      focused: Boolean(pageOf(root)?.contains(document.activeElement)),
    })),
  );
  if (target) openWindow(target.root);
}

// A reply is dropped when the query or the filter it answers is no longer typed, and a preview when its hit is no longer
// selected: a late answer never replaces the one that is current.
function onBeforeSwap(event) {
  const target = event.detail?.target;
  if (!(target instanceof Element)) return;
  const root = target.closest(ROOT);
  if (!root) return;
  const doc = new DOMParser().parseFromString(event.detail.serverResponse ?? '', 'text/html');
  if (target.matches(RESULTS)) {
    const reply = doc.querySelector('[data-search-reply]');
    if (!reply) return;
    const now = { q: inputOf(root)?.value ?? '', cat: currentCategory(root) };
    if (!isCurrentReply({ q: reply.dataset.q, cat: reply.dataset.cat }, now)) event.detail.shouldSwap = false;
    return;
  }
  if (target.matches(PREVIEW)) {
    const preview = doc.querySelector('[data-preview-key]');
    if (preview && !isCurrentPreview(preview.dataset.previewKey, selectedKeyOf(root))) event.detail.shouldSwap = false;
  }
}

// Every results reply selects its first option, so the preview follows the list.
function onSettled(target) {
  if (!target.matches?.(RESULTS)) return;
  const root = target.closest(ROOT);
  if (!root) return;
  setSelected(root, optionsOf(root).length > 0 ? 0 : -1);
}

/** Installs the window once per page: the keys, the clicks, the swaps of its answers and the morph hook. */
export function installTaskSearch() {
  if (typeof document === 'undefined' || installTaskSearch.done) return;
  installTaskSearch.done = true;
  document.addEventListener('keydown', (event) => {
    const root = openRoot();
    if (root) onWindowKey(root, event);
    else onShiftKey(event);
  });
  document.addEventListener('click', (event) => {
    const target = event.target;
    const magnifier = target?.closest?.('[data-task-search-open]');
    if (magnifier) {
      openWindow(document.getElementById(magnifier.dataset.target));
      return;
    }
    const root = target?.closest?.(ROOT);
    if (!root) return;
    if (target.closest('[data-task-search-close]')) return closeWindow(root);
    const category = target.closest('[data-task-search-cat]');
    if (category) return setCategory(root, category.dataset.taskSearchCat);
    const option = target.closest(OPTION);
    if (option) {
      setSelected(root, optionsOf(root).indexOf(option));
      activate(root, option);
    }
  });
  document.body.addEventListener('htmx:beforeSwap', onBeforeSwap);
  document.body.addEventListener('htmx:afterSettle', (event) => onSettled(event.target));
}

registerMorphNodeHook(keepsTaskSearch);

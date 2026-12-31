// The files a running task has open, in the panel split to the right of its agent area (TaskFilesPanel in
// internal/modules/tasks/presentation/components). The server renders only the shell; this module builds the tabs and
// loads each file's editor from its own URL, so the panel is generic: a file of the task and a file of a related project
// open the same way. The tabs and the width are kept in localStorage per task. A file opens with the DOM event
// `iwf:open-file` (detail: {taskId, key, title, url, line}), and the line, when given, is scrolled into view.
//
// The pure functions at the top hold the rules and are tested in task_files_panel_test.mjs; the wiring below them is
// the browser part.

import { clampWidth, draggedWidth, parseStoredWidth, steppedWidth } from './panel_resize.js';
import { requestFrom } from './htmx_source.js';
import { registerMorphNodeHook } from './morph_hooks.js';

export const OPEN_FILE_EVENT = 'iwf:open-file';
export const DIFF_SAVED_EVENT = 'iwf-diff-saved';

const TABS_PREFIX = 'iwf-task-files:';
const WIDTH_PREFIX = 'iwf-task-files-width:';
const KEY_MAX = 512;
const TITLE_MAX = 200;
const CONTENT = 'textarea[name="content"]';

// ----- rules ------------------------------------------------------------------------------------

export const tabsKey = (taskId) => `${TABS_PREFIX}${taskId}`;
export const widthKey = (taskId) => `${WIDTH_PREFIX}${taskId}`;

const nonEmpty = (value) => typeof value === 'string' && value.trim() !== '';

/** A file URL is a same-origin path: never another host, a protocol-relative or a backslash path, or a scheme. */
export function isSafeFileUrl(url) {
  return (
    typeof url === 'string' &&
    url.startsWith('/') &&
    !url.startsWith('//') &&
    !url.includes('\\') &&
    !/[\s\u0000-\u001f]/.test(url)
  );
}

/** A load of a tab's editor failed when it got no answer, or the answer was not a success (a 4xx or a 5xx). */
export const isFailedLoad = (status) => !Number.isInteger(status) || status < 200 || status >= 300;

/** A failed load is asked again when its tab opens again, never over an editor with unsaved text. */
export const shouldRetryLoad = ({ failed, dirty }) => failed === true && dirty !== true;

// A tab is what the panel keeps of a file: its key (identity), title and URL.
function validTab(item) {
  if (!item || typeof item !== 'object') return null;
  if (!nonEmpty(item.key) || item.key.length > KEY_MAX || !isSafeFileUrl(item.url)) return null;
  const title = nonEmpty(item.title) ? item.title.slice(0, TITLE_MAX) : item.key;
  return { key: item.key, title, url: item.url };
}

/** The open-file event, checked. A line that is not a positive whole number is dropped, never guessed. */
export function fileOpenDetail(detail) {
  if (!detail || typeof detail !== 'object' || !nonEmpty(detail.taskId)) return null;
  const tab = validTab(detail);
  if (!tab) return null;
  const line = Number.isInteger(detail.line) && detail.line >= 1 ? detail.line : null;
  return { taskId: detail.taskId, ...tab, line };
}

const EMPTY_STATE = Object.freeze({ tabs: [], active: '' });

/** The stored state of a task: its valid tabs, once each, and an active key that names one of them. */
export function parseState(raw) {
  let data = null;
  try {
    data = JSON.parse(raw);
  } catch {
    return { tabs: [], active: '' };
  }
  if (!data || typeof data !== 'object' || !Array.isArray(data.tabs)) return { tabs: [], active: '' };
  const tabs = [];
  const seen = new Set();
  for (const item of data.tabs) {
    const tab = validTab(item);
    if (!tab || seen.has(tab.key)) continue;
    seen.add(tab.key);
    tabs.push(tab);
  }
  const active = tabs.some((tab) => tab.key === data.active) ? data.active : (tabs[0]?.key ?? '');
  return { tabs, active };
}

export function serializeState(state) {
  return JSON.stringify({ tabs: state.tabs.map(({ key, title, url }) => ({ key, title, url })), active: state.active });
}

/** Opens a file: its tab is added once (a second open updates it in place) and becomes the active one. */
export function openTab(state, file) {
  const tab = { key: file.key, title: file.title, url: file.url };
  const exists = state.tabs.some((item) => item.key === file.key);
  const tabs = exists ? state.tabs.map((item) => (item.key === file.key ? tab : item)) : [...state.tabs, tab];
  return { tabs, active: file.key };
}

/** Closes a tab. When it was the active one, the tab before it becomes active, or the one after when it was the first. */
export function closeTab(state, key) {
  const index = state.tabs.findIndex((tab) => tab.key === key);
  if (index < 0) return state;
  const tabs = state.tabs.filter((tab) => tab.key !== key);
  if (state.active !== key) return { tabs, active: state.active };
  const neighbour = tabs[index - 1] ?? tabs[index] ?? null;
  return { tabs, active: neighbour ? neighbour.key : '' };
}

const lf = (text) => String(text ?? '').replace(/\r\n/g, '\n');

/** An editor is dirty when its text differs from the text it loaded. Line endings do not count. */
export const isDirtyEditor = (value, defaultValue) => lf(value) !== lf(defaultValue);

/** The offset of the first character of a 1-based line, clamped to the text. */
export function lineOffset(text, line) {
  if (!(line >= 1)) return 0;
  let offset = 0;
  for (let current = 1; current < line; current++) {
    const next = text.indexOf('\n', offset);
    if (next < 0) return text.length;
    offset = next + 1;
  }
  return offset;
}

/** The scroll that puts a line about a third of the viewport from the top, never above the text. */
export function scrollTopFor(line, lineHeight, viewportHeight) {
  return Math.max(0, (line - 1) * lineHeight - viewportHeight / 3);
}

// ----- storage ----------------------------------------------------------------------------------

function storage() {
  try {
    return globalThis.localStorage;
  } catch {
    return null;
  }
}

export function readState(taskId) {
  return parseState(storage()?.getItem(tabsKey(taskId)) ?? null);
}

export function writeState(taskId, state) {
  if (!storage()) return;
  if (state.tabs.length === 0) storage().removeItem(tabsKey(taskId));
  else storage().setItem(tabsKey(taskId), serializeState(state));
}

function readWidth(taskId) {
  return parseStoredWidth(storage()?.getItem(widthKey(taskId)) ?? null);
}

function writeWidth(taskId, width) {
  if (!storage()) return;
  if (width === null) storage().removeItem(widthKey(taskId));
  else storage().setItem(widthKey(taskId), String(width));
}

// ----- the panel --------------------------------------------------------------------------------

const pendingLines = new WeakMap();
const reloadAfterSave = new WeakSet();

function pendingOf(panel) {
  if (!pendingLines.has(panel)) pendingLines.set(panel, new Map());
  return pendingLines.get(panel);
}

const byKey = (container, key) => [...container.children].find((child) => child.dataset.key === key) ?? null;
const bodyOf = (panel, key) => {
  const bodies = panel.querySelector('[data-task-files-bodies]');
  return bodies ? byKey(bodies, key) : null;
};
const editorOf = (body) => body?.querySelector(CONTENT) ?? null;
const isDirtyBody = (body) => {
  const editor = editorOf(body);
  return editor ? isDirtyEditor(editor.value, editor.defaultValue) : false;
};
// A body is empty when its editor is gone and no text is left: a cancelled or saved editor leaves its empty slot behind.
const isEmptyBody = (body) => !editorOf(body) && body.textContent.trim() === '';

function panelsFor(taskId) {
  return [...document.querySelectorAll('[data-task-files]')].filter((panel) => panel.dataset.taskId === taskId);
}

function panelsWithin(node) {
  const found = node?.querySelectorAll ? [...node.querySelectorAll('[data-task-files]')] : [];
  return node?.matches?.('[data-task-files]') ? [node, ...found] : found;
}

function applyWidth(panel, width) {
  if (width === null) panel.style.removeProperty('width');
  else panel.style.width = `${width}px`;
}

function restoreWidth(panel) {
  const width = readWidth(panel.dataset.taskId);
  applyWidth(panel, width === null ? null : clampWidth(width, globalThis.innerWidth));
}

// loadBody asks the server for the editor of a file into its own body. The body names itself as the source, so the request
// never waits behind another pane's.
function loadBody(body, url) {
  requestFrom(body, 'GET', url, { target: body, swap: 'morph:innerHTML' });
}

// A failed load shows its error and a retry button in the body. A body that holds an editor keeps it: a failure never
// replaces the text of the file, saved or unsaved.
function showLoadFailure(body) {
  if (editorOf(body)) return;
  const template = body.closest('[data-task-files]')?.querySelector('template[data-task-file-error]');
  if (!template) return;
  body.replaceChildren(template.content.cloneNode(true));
  body.setAttribute('data-load-failed', '');
}

// A body whose load failed asks again, unless its editor holds unsaved text.
function retryLoad(body) {
  if (!shouldRetryLoad({ failed: body.hasAttribute('data-load-failed'), dirty: isDirtyBody(body) })) return;
  loadBody(body, body.dataset.url);
}

/** Brings the tabs, the bodies, the active tab, the dirty markers and the visibility of one panel in line with storage. */
// A dirty editor whose file storage no longer lists is listed again, with the url and title its body was opened with.
// Another browser tab may have closed the file, but its unsaved text stays selectable and closable here.
function listDirtyTabs(panel, state) {
  const bodies = panel.querySelector('[data-task-files-bodies]');
  if (!bodies) return state;
  const listed = new Set(state.tabs.map((tab) => tab.key));
  const restored = [...bodies.children]
    .filter((body) => !listed.has(body.dataset.key) && isDirtyBody(body) && isSafeFileUrl(body.dataset.url))
    .map((body) => ({ key: body.dataset.key, title: body.dataset.title || body.dataset.key, url: body.dataset.url }));
  if (restored.length === 0) return state;
  const next = { tabs: [...state.tabs, ...restored], active: state.active };
  writeState(panel.dataset.taskId, next);
  return next;
}

export function renderPanel(panel) {
  const taskId = panel.dataset.taskId;
  const state = listDirtyTabs(panel, readState(taskId));
  const tabBar = panel.querySelector('[data-task-files-tabs]');
  const bodies = panel.querySelector('[data-task-files-bodies]');
  const template = panel.querySelector('template[data-task-files-tab]');
  if (!tabBar || !bodies || !template) return;

  const keys = new Set(state.tabs.map((tab) => tab.key));
  for (const element of [...tabBar.children]) if (!keys.has(element.dataset.key)) element.remove();
  for (const element of [...bodies.children]) if (!keys.has(element.dataset.key)) element.remove();

  for (const tab of state.tabs) {
    let element = byKey(tabBar, tab.key);
    if (!element) {
      element = template.content.firstElementChild.cloneNode(true);
      element.dataset.key = tab.key;
      tabBar.appendChild(element);
    }
    const select = element.querySelector('[data-task-file-select]');
    if (select && select.textContent !== tab.title) select.textContent = tab.title;
    const active = tab.key === state.active;
    if (select) select.setAttribute('aria-selected', String(active));
    element.classList.toggle('dock-tab-active', active);

    let body = byKey(bodies, tab.key);
    if (!body) {
      body = document.createElement('div');
      body.setAttribute('data-task-file-body', '');
      body.dataset.key = tab.key;
      body.className = 'task-file-body';
      body.dataset.url = tab.url;
      body.dataset.title = tab.title;
      bodies.appendChild(body);
      loadBody(body, tab.url);
    }
    if (body.hidden !== !active) body.hidden = !active;

    const editor = editorOf(body);
    const dirty = editor ? isDirtyEditor(editor.value, editor.defaultValue) : false;
    const marker = element.querySelector('[data-task-file-dirty]');
    if (marker && marker.hidden !== !dirty) marker.hidden = !dirty;
  }

  const hasTabs = state.tabs.length > 0;
  if (!hasTabs) panel.removeAttribute('data-mobile-hidden');
  if (panel.hidden !== !hasTabs) panel.hidden = !hasTabs;
  syncReopen(panel, hasTabs);
}

// The mobile button that brings the panel back is shown only when files are open and the panel was put away.
function syncReopen(panel, hasTabs) {
  const buttons = panel.parentElement ? [...panel.parentElement.querySelectorAll('[data-task-files-reopen]')] : [];
  const wanted = !(hasTabs && panel.hasAttribute('data-mobile-hidden'));
  for (const button of buttons) {
    if (button.dataset.target !== panel.id) continue;
    if (button.hidden !== wanted) button.hidden = wanted;
  }
}

function scrollToLine(panel, key) {
  const pending = pendingOf(panel);
  const line = pending.get(key);
  const body = bodyOf(panel, key);
  const editor = editorOf(body);
  if (line === undefined || !body || body.hidden || !editor) return;
  const offset = lineOffset(editor.value, line);
  editor.focus({ preventScroll: true });
  editor.setSelectionRange(offset, offset);
  const lineHeight = parseFloat(getComputedStyle(editor).lineHeight) || 18;
  editor.scrollTop = scrollTopFor(line, lineHeight, editor.clientHeight);
  pending.delete(key);
}

/** Opens a file in a panel of its task: its tab becomes the active one, and the panel shows. */
export function openFile(panel, file) {
  const taskId = panel.dataset.taskId;
  writeState(taskId, openTab(readState(taskId), file));
  // A tab that is opened again asks for its editor again when the last load of it failed.
  const existing = bodyOf(panel, file.key);
  if (existing) retryLoad(existing);
  if (file.line !== null) pendingOf(panel).set(file.key, file.line);
  panel.removeAttribute('data-mobile-hidden');
  restoreWidth(panel);
  renderPanel(panel);
  scrollToLine(panel, file.key);
}

function selectFile(panel, key) {
  const taskId = panel.dataset.taskId;
  const state = readState(taskId);
  if (!state.tabs.some((tab) => tab.key === key) || state.active === key) return;
  writeState(taskId, { tabs: state.tabs, active: key });
  renderPanel(panel);
  scrollToLine(panel, key);
}

/** Closes a tab. With unsaved changes the user is asked first, and a cancelled question keeps the tab. */
export function closeFile(panel, key, { confirmDirty = true } = {}) {
  const editor = editorOf(bodyOf(panel, key));
  if (confirmDirty && editor && isDirtyEditor(editor.value, editor.defaultValue)) {
    if (!globalThis.confirm?.(panel.dataset.confirmClose ?? '')) return;
  }
  const taskId = panel.dataset.taskId;
  writeState(taskId, closeTab(readState(taskId), key));
  // A dirty tab is listed again by the next render, so the close removes its elements before that render.
  const tabBar = panel.querySelector('[data-task-files-tabs]');
  if (tabBar) byKey(tabBar, key)?.remove();
  bodyOf(panel, key)?.remove();
  renderPanel(panel);
}

function hideOnNarrow(panel) {
  panel.setAttribute('data-mobile-hidden', '');
  renderPanel(panel);
}

function urlOf(panel, key) {
  return readState(panel.dataset.taskId).tabs.find((tab) => tab.key === key)?.url ?? null;
}

// ----- morph ------------------------------------------------------------------------------------

/**
 * The idiomorph hook of the panel. A refresh of the task page keeps the panel as it is: its tabs, editors and width are
 * client state, and the shell the server sends back is empty. Another task or another instance is not kept.
 */
export function keepTaskFiles(oldNode, newNode) {
  if (!oldNode?.matches?.('[data-task-files]') || !newNode?.matches?.('[data-task-files]')) return undefined;
  if (oldNode.id !== newNode.id || oldNode.dataset.taskId !== newNode.dataset.taskId) return undefined;
  return false;
}

// ----- browser wiring ---------------------------------------------------------------------------

function restorePanels(node) {
  for (const panel of panelsWithin(node)) {
    restoreWidth(panel);
    renderPanel(panel);
  }
}

function installDivider() {
  let drag = null;
  const dividerOf = (node) => node?.closest?.('[data-task-files-divider]') ?? null;
  const panelOfDivider = (divider) => (divider?.parentElement?.matches?.('[data-task-files]') ? divider.parentElement : null);
  document.addEventListener('pointerdown', (event) => {
    const divider = dividerOf(event.target);
    const panel = panelOfDivider(divider);
    if (!panel) return;
    event.preventDefault();
    divider.setPointerCapture?.(event.pointerId);
    document.body.classList.add('dock-resizing');
    drag = { panel, startX: event.clientX, startWidth: panel.getBoundingClientRect().width };
  });
  document.addEventListener('pointermove', (event) => {
    if (!drag) return;
    applyWidth(drag.panel, draggedWidth('right', drag.startWidth, drag.startX, event.clientX, globalThis.innerWidth));
  });
  const end = () => {
    if (!drag) return;
    document.body.classList.remove('dock-resizing');
    writeWidth(drag.panel.dataset.taskId, Math.round(drag.panel.getBoundingClientRect().width));
    drag = null;
  };
  document.addEventListener('pointerup', end);
  document.addEventListener('pointercancel', end);
  document.addEventListener('dblclick', (event) => {
    const panel = panelOfDivider(dividerOf(event.target));
    if (!panel) return;
    applyWidth(panel, null);
    writeWidth(panel.dataset.taskId, null);
  });
  document.addEventListener('keydown', (event) => {
    const panel = panelOfDivider(dividerOf(event.target));
    if (!panel) return;
    const width = steppedWidth('right', panel.getBoundingClientRect().width, event.key, globalThis.innerWidth);
    if (width === null) return;
    event.preventDefault();
    applyWidth(panel, width);
    writeWidth(panel.dataset.taskId, width);
  });
}

function installClicks() {
  document.addEventListener('click', (event) => {
    const target = event.target;
    const retry = target?.closest?.('[data-task-file-retry]');
    if (retry) {
      const body = retry.closest('[data-task-file-body]');
      if (body) retryLoad(body);
      return;
    }
    const reopen = target?.closest?.('[data-task-files-reopen]');
    if (reopen) {
      const panel = document.getElementById(reopen.dataset.target);
      if (panel) {
        panel.removeAttribute('data-mobile-hidden');
        renderPanel(panel);
      }
      return;
    }
    const panel = target?.closest?.('[data-task-files]');
    if (!panel) return;
    if (target.closest('[data-task-files-back]')) return hideOnNarrow(panel);
    const tab = target.closest('[data-task-file-tab]');
    if (!tab) return;
    if (target.closest('[data-task-file-close]')) return closeFile(panel, tab.dataset.key);
    if (target.closest('[data-task-file-select]')) return selectFile(panel, tab.dataset.key);
  });
  document.addEventListener('input', (event) => {
    const editor = event.target;
    if (!editor?.matches?.(`[data-task-file-body] ${CONTENT}`)) return;
    const panel = editor.closest('[data-task-files]');
    if (panel) renderPanel(panel);
  });
}

/** Installs the panel once per page: the open event, the divider, the tabs, the saves and the morph hook. */
export function installTaskFiles() {
  if (typeof document === 'undefined' || installTaskFiles.done) return;
  installTaskFiles.done = true;
  document.addEventListener(OPEN_FILE_EVENT, (event) => {
    const file = fileOpenDetail(event.detail);
    if (!file) return;
    for (const panel of panelsFor(file.taskId)) openFile(panel, file);
  });
  installDivider();
  installClicks();
  // A save that commits empties the editor of its body: the file is loaded again, so it shows the saved text.
  document.addEventListener(DIFF_SAVED_EVENT, (event) => {
    const body = event.target?.closest?.('[data-task-file-body]');
    if (body) reloadAfterSave.add(body);
  });
  // A 4xx or 5xx answer to an editor load is swapped in by the shell (ui.js responseHandling), so it is refused before the
  // swap and the body shows the error instead. A request that got no answer, or timed out, fails its body the same way.
  document.body.addEventListener('htmx:beforeSwap', (event) => {
    const body = event.detail?.target;
    if (!(body instanceof Element) || !body.matches('[data-task-file-body]')) return;
    const status = event.detail?.xhr?.status;
    if (status === undefined || !isFailedLoad(status)) return;
    event.detail.shouldSwap = false;
    showLoadFailure(body);
  });
  for (const name of ['htmx:sendError', 'htmx:timeout']) {
    document.body.addEventListener(name, (event) => {
      const body = event.target;
      if (body instanceof Element && body.matches('[data-task-file-body]')) showLoadFailure(body);
    });
  }
  // Every swap settles here. An editor that loaded or changed just scrolls to its pending line; an editor that came back
  // empty was saved (load it again) or cancelled (its tab closes). Other swaps restore the panels they carry.
  document.body.addEventListener('htmx:afterSettle', (event) => {
    const target = event.target;
    if (!(target instanceof Element)) return;
    const body = target.closest?.('[data-task-file-body]');
    const panel = body?.closest('[data-task-files]');
    if (body && panel) {
      const key = body.dataset.key;
      body.removeAttribute('data-load-failed');
      if (isEmptyBody(body)) {
        if (reloadAfterSave.has(body)) {
          reloadAfterSave.delete(body);
          const url = urlOf(panel, key);
          if (url) loadBody(body, url);
        } else {
          closeFile(panel, key, { confirmDirty: false });
        }
      } else {
        scrollToLine(panel, key);
      }
      renderPanel(panel);
      return;
    }
    restorePanels(target);
  });
  restorePanels(document);
}

registerMorphNodeHook(keepTaskFiles);

// IDE-like navigation in the file editor: go to definition, find references, open an import or a path, and back and forward
// through the files opened from the editor (odd/tasks/code-navigation.md, T4, S6). It runs in the two editors that can open
// another file: the file of a task in the task files panel (task_files_panel.js) and the file of a workspace in the project
// page (its dock). The diff editors are not navigable here (S7).
//
// The server answers the endpoints of internal/modules/project_tree/infrastructure/adapters/inbound/navigation.go. An import is
// found by its statement start: the server matches the line the statement starts on, so the client reads the statements the
// way the server's symbol index does (the same rules, ported below) and sends that line, also for a continuation line.
//
// The pure rules are exported and tested in code_navigation_test.mjs. The wiring runs only in a browser: a CodeMirror
// extension (registerEditorExtension in code.js) for the Ctrl/Cmd hover and click, the keys, and the long press; delegated
// clicks for the toolbar buttons; a popover for the list, the state and the menu.

import { registerEditorExtension, editorFor, goToLine } from './code.js';
import { fileOpenDetail, OPEN_FILE_EVENT } from './task_files_panel.js';
import { openBeside } from './dock.js';

export const NAME_MAX = 200;
export const HISTORY_MAX = 50;
const MAX_WRAPPED = 50;
const LONG_PRESS_MS = 500;
const SLOP_PX = 8;

const NAME = /^[\p{L}_][\p{L}\p{N}_]*$/u;
const WORD = /[\p{L}\p{N}_]/u;

// ----- rules (pure) -----------------------------------------------------------------------------

const isWordAt = (text, index) => index >= 0 && index < text.length && WORD.test(text[index]);

/** The identifier under an offset, or the one just before it (a caret after a word). Null when there is none (pure). */
export function wordAt(text, offset) {
  let index = offset;
  if (!isWordAt(text, index)) index = offset - 1;
  if (!isWordAt(text, index)) return null;
  let from = index;
  let to = index + 1;
  while (from > 0 && isWordAt(text, from - 1)) from--;
  while (to < text.length && isWordAt(text, to)) to++;
  return { name: text.slice(from, to), from, to };
}

/** A name the server looks up: one identifier, at most NAME_MAX characters. */
export const isNavigableName = (name) => typeof name === 'string' && name.length <= NAME_MAX && NAME.test(name);

/** The language of a file, as the symbol index reads it by extension (pure). Null for a file with no import rules. */
export function languageOf(path) {
  const name = basename(path);
  const dot = name.lastIndexOf('.');
  if (dot < 0) return null;
  switch (name.slice(dot).toLowerCase()) {
    case '.go':
    case '.templ':
      return 'go';
    case '.js':
    case '.jsx':
    case '.mjs':
    case '.cjs':
    case '.ts':
    case '.tsx':
    case '.mts':
    case '.cts':
      return 'js';
    case '.rs':
      return 'rust';
    case '.py':
    case '.pyi':
      return 'python';
    case '.java':
      return 'java';
    case '.dart':
      return 'dart';
    default:
      return null;
  }
}

// The patterns of internal/modules/project_tree/infrastructure/adapters/outbound/symbols/extract.go, in the same order.
const GO_BLOCK = /^\s*import\s*\(/;
const GO_ENTRY = /^\s*(?:import\s+)?(?:[A-Za-z_.][\w.]*\s+)?"([^"]+)"/;
const GO_ONE = /^\s*import\s+(?:[A-Za-z_.][\w.]*\s+)?"([^"]+)"/;
const JS_OPEN = /^\s*(?:import|export)\s*(?:type\s*)?[{*]/;
const JS_PATTERNS = [
  /\b(?:import|export)\b[^'";]*?\bfrom\s*['"]([^'"]+)['"]/,
  /^\s*import\s*['"]([^'"]+)['"]/,
  /\brequire\(\s*['"]([^'"]+)['"]\s*\)/,
  /\bimport\(\s*['"]([^'"]+)['"]\s*\)/,
];
const FROM_LINE = /^\s*from\b/;
const RUST_OPEN = /^\s*(?:pub(?:\([^)]*\))?\s+)?use\s/;
const RUST_USE = /^\s*(?:pub(?:\([^)]*\))?\s+)?use\s+([^;]+);/;
const RUST_MOD = /^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+(\w+)\s*;/;
const PY_FROM = /^\s*from\s+(\.*\s*[\w.]*)\s+import\b/;
const PY_IMPORT = /^\s*import\s+([^#]+)/;
const JAVA_IMPORT = /^\s*import\s+(?:static\s+)?([\w.]+(?:\.\*)?)\s*;/;
const DART_OPEN = /^\s*(?:import|export|part)\s*$/;
const DART_IMPORT = /^\s*(?:import|export|part)\s+['"]([^'"]+)['"]/;

const hasQuote = (text) => /['"]/.test(text);
const jsDone = (text, next) => hasQuote(text) || text.includes(';') || (text.includes('}') && !FROM_LINE.test(next));

/**
 * The statements of the lines, as the symbol index joins them: a line that opens a statement joins the lines after it until
 * done says it is complete (at most MAX_WRAPPED more). Each statement has its joined text, its first line and its last line.
 */
function statementsOf(lines, open, done) {
  const out = [];
  for (let index = 0; index < lines.length; index++) {
    let text = lines[index];
    let end = index;
    if (open.test(text)) {
      while (end + 1 < lines.length && end - index < MAX_WRAPPED) {
        const next = lines[end + 1] ?? '';
        if (done(text, next)) break;
        end++;
        text += ` ${lines[end].trim()}`;
      }
    }
    out.push({ text, line: index + 1, end: end + 1 });
    index = end;
  }
  return out;
}

const parenDepth = (line) => [...line].reduce((depth, char) => depth + (char === '(') - (char === ')'), 0);

function pythonImportNames(line) {
  const match = PY_IMPORT.exec(line);
  return match !== null && match[1].split(',').some((part) => part.split(' as ')[0].trim() !== '');
}

/**
 * The import statements of a file, by line: a map from each line an import covers to the line the statement starts on. The
 * server resolves an import by that start line, so a continuation line sends its start (pure). An unsupported language has none.
 */
export function importStartsOf(lines, language) {
  const starts = new Map();
  const cover = (from, to, start) => {
    for (let line = from; line <= to; line++) starts.set(line, start);
  };
  if (language === 'go') {
    let inBlock = false;
    lines.forEach((line, index) => {
      const number = index + 1;
      if (inBlock) {
        if (line.trim().startsWith(')')) inBlock = false;
        else if (GO_ENTRY.test(line)) cover(number, number, number);
        return;
      }
      if (GO_BLOCK.test(line)) inBlock = true;
      else if (GO_ONE.test(line)) cover(number, number, number);
    });
  } else if (language === 'python') {
    lines.forEach((line, index) => {
      if (!PY_FROM.test(line) && !pythonImportNames(line)) return;
      let depth = parenDepth(line);
      let end = index;
      while (depth > 0 && end + 1 < lines.length && end - index < MAX_WRAPPED) {
        end++;
        depth += parenDepth(lines[end]);
      }
      cover(index + 1, end + 1, index + 1);
    });
  } else if (language === 'java') {
    lines.forEach((line, index) => {
      if (JAVA_IMPORT.test(line)) cover(index + 1, index + 1, index + 1);
    });
  } else if (language === 'js') {
    for (const st of statementsOf(lines, JS_OPEN, jsDone)) {
      if (JS_PATTERNS.some((re) => re.test(st.text))) cover(st.line, st.end, st.line);
    }
  } else if (language === 'rust') {
    for (const st of statementsOf(lines, RUST_OPEN, (text) => text.includes(';'))) {
      if (RUST_USE.test(st.text) || RUST_MOD.test(st.text)) cover(st.line, st.end, st.line);
    }
  } else if (language === 'dart') {
    for (const st of statementsOf(lines, DART_OPEN, (text) => hasQuote(text))) {
      if (DART_IMPORT.test(st.text)) cover(st.line, st.end, st.line);
    }
  }
  return starts;
}

/** The URL of an endpoint of the navigation API. The scope is kept as it is (a workspace id or task:<id>). */
const PATHS = {
  definitions: '/project-tree/navigate/definitions',
  references: '/project-tree/navigate/references',
  imports: '/project-tree/navigate/imports',
};

export function navigateURL(kind, scope, params) {
  const query = new URLSearchParams({ scope });
  for (const [key, value] of Object.entries(params)) query.set(key, String(value));
  return `${PATHS[kind]}?${query}`;
}

/** The answer of an endpoint: its body on success, or the code and message of the failure. An unreadable answer is internal. */
export function parseAnswer(status, text) {
  let data = null;
  try {
    data = JSON.parse(text);
  } catch {
    data = null;
  }
  if (status >= 200 && status < 300) {
    return data && typeof data === 'object' ? { ok: true, body: data } : { ok: false, code: 'internal', message: '' };
  }
  const error = data?.error;
  return {
    ok: false,
    code: typeof error?.code === 'string' ? error.code : 'internal',
    message: typeof error?.message === 'string' ? error.message : '',
  };
}

/** What a definitions answer asks for: nothing found, one place to open, or several candidates to list. */
export function definitionsOutcome(body) {
  const results = Array.isArray(body?.results) ? body.results : [];
  if (results.length === 0) return { kind: 'none' };
  if (results.length === 1) return { kind: 'open', target: { path: results[0].path, line: results[0].line } };
  return { kind: 'list', items: results };
}

/** The target of a key or a click on a name or an import: an import (its statement start) or a name to look up. */
export function clickTarget({ starts, line, word }) {
  const start = starts?.get(line);
  if (start !== undefined) return { kind: 'import', line: start };
  if (word) return { kind: 'name', name: word.name };
  return { kind: 'none' };
}

/** The same target for a key, a button or a long press: the name under the caret first, the import only without a name. */
export function keyTarget({ starts, line, word }) {
  if (word) return { kind: 'name', name: word.name };
  const start = starts?.get(line);
  if (start !== undefined) return { kind: 'import', line: start };
  return { kind: 'none' };
}

/** Arrow keys, Home and End move through a list of the given length, wrapping at its ends. Other keys and empty lists: null. */
export function listStep(key, index, count) {
  if (count <= 0) return null;
  switch (key) {
    case 'ArrowDown':
      return (index + 1) % count;
    case 'ArrowUp':
      return (index - 1 + count) % count;
    case 'Home':
      return 0;
    case 'End':
      return count - 1;
    default:
      return null;
  }
}

/** A touch that moved further than the slop is a scroll, not a long press. */
export const movedBeyond = (dx, dy, slop) => Math.hypot(dx, dy) > slop;

/** Encodes a path segment by segment, as the server's URL paths are (unreserved characters and slashes are kept). */
export function encodePath(path) {
  return path
    .split('/')
    .map((segment) => encodeURIComponent(segment).replace(/[!'()*]/g, (char) => `%${char.charCodeAt(0).toString(16).toUpperCase()}`))
    .join('/');
}

export const basename = (path) => path.split('/').pop();

const positiveLine = (line) => (Number.isInteger(line) && line >= 1 ? line : null);

/**
 * The open-file detail of a file of a task: the key the panel uses for it (task_search.js builds the same) and the editor
 * url that loads it into the panel. That url is the one the chat links use (state.FileEditorPath): the dock routes under
 * /tasks/{id}/files are pages, not the panel's fragment.
 */
export function taskTarget({ taskId, scope, path, line }) {
  const query = new URLSearchParams({ scope: taskId, path });
  return fileOpenDetail({
    taskId,
    key: `${scope}:${path}`,
    title: basename(path),
    url: `/tasks/${encodeURIComponent(taskId)}/file?${query}`,
    line: positiveLine(line),
  });
}

/** The page of a file of a workspace, and its title and line. */
export function workspaceTarget({ workspaceId, path, line }) {
  return {
    url: `/workspaces/${encodeURIComponent(workspaceId)}/files/${encodePath(path)}`,
    title: basename(path),
    line: positiveLine(line),
  };
}

// The history of the files opened from one scope: `back` and `forward` are stacks, the last entry is the nearest.
export const emptyHistory = () => ({ back: [], forward: [] });

/** Leaving `current` for a new file: it goes on the back stack, and the forward files are dropped. */
export function historyVisit(history, current) {
  return { back: [...history.back, current].slice(-HISTORY_MAX), forward: [] };
}

// The press of back or forward from `current`, for a pane that shows `current`: the nearest file of the stack that is another
// file, so a press always changes the file. The files of the stack that are `current` are dropped. Null when there is none.
export function historyMove(history, current, direction) {
  const back = direction < 0;
  const source = back ? history.back : history.forward;
  let index = source.length - 1;
  while (index >= 0 && sameFile(source[index], current)) index--;
  if (index < 0) return null;
  const target = source[index];
  const rest = source.slice(0, index);
  const moved = back ? history.forward : history.back;
  const next = [...moved, current].slice(-HISTORY_MAX);
  return back
    ? { target, history: { back: rest, forward: next } }
    : { target, history: { back: next, forward: rest } };
}

const sameFile = (entry, current) => entry.scope === current.scope && entry.path === current.path;

// ----- wiring (browser) -------------------------------------------------------------------------

const historyByScope = new Map();
const historyOf = (scope) => historyByScope.get(scope) ?? emptyHistory();
let requestSeq = 0;
let popover = null;
let pendingFile = null; // { scope, path, line }: the line of a workspace file opened from the editor, once its editor exists
const startsByDoc = new WeakMap();

// The surface of an editor that can open another file: a task file of the panel, or a file of a workspace page.
function surfaceOf(textarea) {
  const panel = textarea.closest('[data-task-files]');
  if (panel && textarea.closest('[data-task-file-body]')) return { kind: 'task', taskId: panel.dataset.taskId };
  if (textarea.closest('[data-file-search-root]')) return { kind: 'workspace' };
  return null;
}

const fieldOf = (textarea, name) => textarea.form?.querySelector(`input[name="${name}"]`)?.value ?? '';
const pathOf = (textarea) => fieldOf(textarea, 'path');

// The scope the endpoints take. A task file is `task:<id>`: the editor of the panel carries the bare task id, which the
// endpoints would read as a workspace. A workspace file carries its workspace id, as the endpoints expect it.
function navScopeOf(textarea) {
  const surface = surfaceOf(textarea);
  if (surface?.kind === 'task') return `task:${surface.taskId}`;
  return fieldOf(textarea, 'scope');
}

function labelsOf(textarea) {
  try {
    return JSON.parse(textarea.closest('.code-box')?.dataset.codeNavLabels ?? '{}');
  } catch {
    return {};
  }
}

const fill = (template, values) => Object.entries(values).reduce((text, [key, value]) => text.replaceAll(`{${key}}`, value), template ?? '');

// The starts of the imports of a document, computed once per version of the text.
function startsFor(view, path) {
  const doc = view.state.doc;
  if (!startsByDoc.has(doc)) startsByDoc.set(doc, importStartsOf(doc.toString().split('\n'), languageOf(path)));
  return startsByDoc.get(doc);
}

const wordInLine = (line, pos) => {
  const word = wordAt(line.text, pos - line.from);
  return word ? { name: word.name, from: word.from + line.from, to: word.to + line.from } : null;
};

function locationOf(textarea, view) {
  const head = view.state.selection.main.head;
  return { scope: navScopeOf(textarea), path: pathOf(textarea), line: view.state.doc.lineAt(head).number };
}

function moveCaret(textarea, line) {
  const handle = editorFor(textarea);
  if (handle) handle.goToLine(line);
}

// ----- the popover: the state, the list, the menu ------------------------------------------------

function closePopover({ restoreFocus = true } = {}) {
  if (!popover) return;
  const { el, view, onPointer } = popover;
  popover = null;
  document.removeEventListener('pointerdown', onPointer, true);
  el.remove();
  if (restoreFocus && view?.dom?.isConnected) view.focus();
}

function place(el, rect) {
  const width = el.offsetWidth;
  const height = el.offsetHeight;
  const left = Math.min(Math.max(8, rect.left), window.innerWidth - width - 8);
  const below = rect.bottom + 6;
  const top = below + height > window.innerHeight ? Math.max(8, rect.top - height - 6) : below;
  el.style.left = `${left}px`;
  el.style.top = `${top}px`;
}

// A popover anchored to a rectangle (a button, the caret or a touch point) with a title and a close button.
function openPopover(view, rect, title, closeLabel) {
  closePopover({ restoreFocus: false });
  const el = document.createElement('div');
  el.className = 'code-nav-pop';
  el.setAttribute('role', 'dialog');
  el.setAttribute('aria-label', title);
  el.tabIndex = -1;
  const head = document.createElement('div');
  head.className = 'code-nav-head';
  const heading = document.createElement('span');
  heading.className = 'code-nav-title';
  heading.textContent = title;
  const close = document.createElement('button');
  close.type = 'button';
  close.className = 'icon-btn';
  close.setAttribute('aria-label', closeLabel);
  close.title = closeLabel;
  close.textContent = '×';
  close.addEventListener('click', () => closePopover());
  head.append(heading, close);
  const body = document.createElement('div');
  body.className = 'code-nav-body';
  body.setAttribute('aria-live', 'polite');
  el.append(head, body);
  el.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape') return;
    event.preventDefault();
    closePopover();
  });
  document.body.appendChild(el);
  const onPointer = (event) => {
    if (!el.contains(event.target)) closePopover({ restoreFocus: false });
  };
  document.addEventListener('pointerdown', onPointer, true);
  popover = { el, body, heading, view, onPointer };
  place(el, rect);
  el.focus({ preventScroll: true });
  return popover;
}

function showMessage(text, { alert = false } = {}) {
  if (!popover) return;
  const p = document.createElement('p');
  p.className = 'code-nav-msg';
  p.textContent = text;
  if (alert) p.setAttribute('role', 'alert');
  popover.body.replaceChildren(p);
}

// A keyboard-accessible list: each item is a button with its place and its snippet; the arrow keys move between them.
function showList(items, { truncated = false, label, title }) {
  if (!popover) return;
  if (title) {
    popover.heading.textContent = title;
    popover.el.setAttribute('aria-label', title);
  }
  const list = document.createElement('ul');
  list.className = 'code-nav-list';
  list.setAttribute('aria-label', label);
  for (const item of items) {
    const li = document.createElement('li');
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'code-nav-item';
    const where = document.createElement('span');
    where.className = 'code-nav-where';
    where.textContent = item.where;
    button.append(where);
    if (item.snippet) {
      const snippet = document.createElement('span');
      snippet.className = 'code-nav-snippet';
      snippet.textContent = item.snippet;
      button.append(snippet);
    }
    button.addEventListener('click', () => item.run());
    li.append(button);
    list.append(li);
  }
  list.addEventListener('keydown', (event) => {
    const buttons = [...list.querySelectorAll('button')];
    const next = listStep(event.key, buttons.indexOf(document.activeElement), buttons.length);
    if (next === null) return;
    event.preventDefault();
    buttons[next].focus();
  });
  const nodes = [list];
  if (truncated) {
    const note = document.createElement('p');
    note.className = 'code-nav-msg';
    note.textContent = popover.labels?.truncated ?? '';
    nodes.push(note);
  }
  popover.body.replaceChildren(...nodes);
  list.querySelector('button')?.focus({ preventScroll: true });
}

// A request shows its state at once: the popover is replaced by the next request, so a late answer is dropped.
function beginRequest(view, rect, title, labels) {
  const seq = ++requestSeq;
  openPopover(view, rect, title, labels.close);
  popover.labels = labels;
  showMessage(labels.loading);
  return seq;
}

const isCurrent = (seq) => seq === requestSeq && popover !== null;

const failureText = (answer, labels) => {
  if (answer.code === 'network') return labels.network;
  return answer.message || labels.failed;
};

async function fetchAnswer(kind, scope, params) {
  let response;
  try {
    response = await fetch(navigateURL(kind, scope, params), { headers: { Accept: 'application/json' }, cache: 'no-store' });
  } catch {
    return { ok: false, code: 'network', message: '' };
  }
  const text = await response.text().catch(() => '');
  return parseAnswer(response.status, text);
}

// ----- opening a file ---------------------------------------------------------------------------

function openSurface(textarea, target, scope) {
  const surface = surfaceOf(textarea);
  if (surface?.kind === 'task') {
    const detail = taskTarget({ taskId: surface.taskId, scope, path: target.path, line: target.line });
    if (detail) document.dispatchEvent(new CustomEvent(OPEN_FILE_EVENT, { detail, bubbles: true }));
    return;
  }
  const file = workspaceTarget({ workspaceId: scope, path: target.path, line: target.line });
  pendingFile = { scope, path: target.path, line: file.line };
  openBeside(file.url, file.title, textarea);
}

// Goes to a target: the same file moves the caret; another file is opened, and the file left is recorded for back.
function goTo(textarea, view, target, { record = true } = {}) {
  const here = locationOf(textarea, view);
  if (target.path === here.path) {
    if (target.line) moveCaret(textarea, target.line);
    return;
  }
  if (record) historyByScope.set(here.scope, historyVisit(historyOf(here.scope), here));
  openSurface(textarea, target, here.scope);
  syncHistoryButtons();
}

function step(textarea, view, direction) {
  const here = locationOf(textarea, view);
  const moved = historyMove(historyOf(here.scope), here, direction);
  if (!moved) return;
  historyByScope.set(here.scope, moved.history);
  goTo(textarea, view, moved.target, { record: false });
}

// The workspace file opened from the editor is brought to its line once its editor exists (code.js keeps the line until then).
function applyPendingLine() {
  if (!pendingFile) return;
  for (const textarea of document.querySelectorAll('textarea[data-code-editor]')) {
    if (!surfaceOf(textarea) || navScopeOf(textarea) !== pendingFile.scope || pathOf(textarea) !== pendingFile.path) continue;
    if (pendingFile.line) goToLine(textarea, pendingFile.line);
    pendingFile = null;
    return;
  }
}

function syncHistoryButtons() {
  for (const button of document.querySelectorAll('[data-code-nav-action="back"], [data-code-nav-action="forward"]')) {
    const textarea = button.form?.querySelector('textarea[data-code-editor]');
    const history = historyOf(textarea ? navScopeOf(textarea) : '');
    button.disabled = button.dataset.codeNavAction === 'back' ? history.back.length === 0 : history.forward.length === 0;
  }
}

// ----- the requests -----------------------------------------------------------------------------

async function findDefinitions(textarea, view, name, rect) {
  const labels = labelsOf(textarea);
  const seq = beginRequest(view, rect, fill(labels.titleDefinitions, { name }), labels);
  const answer = await fetchAnswer('definitions', navScopeOf(textarea), { name, file: pathOf(textarea) });
  if (!isCurrent(seq)) return;
  if (!answer.ok) return showMessage(failureText(answer, labels), { alert: true });
  const outcome = definitionsOutcome(answer.body);
  if (outcome.kind === 'none') return showMessage(fill(labels.noDefinition, { name }));
  if (outcome.kind === 'open') {
    closePopover({ restoreFocus: false });
    return goTo(textarea, view, outcome.target);
  }
  const items = outcome.items.map((item) => ({
    where: `${item.path}:${item.line}`,
    snippet: `${item.kind} ${item.name}`,
    run: () => {
      closePopover({ restoreFocus: false });
      goTo(textarea, view, { path: item.path, line: item.line });
    },
  }));
  return showList(items, { label: fill(labels.titleDefinitions, { name }) });
}

async function findReferences(textarea, view, name, rect) {
  const labels = labelsOf(textarea);
  const seq = beginRequest(view, rect, fill(labels.titleReferences, { name, count: '' }), labels);
  const answer = await fetchAnswer('references', navScopeOf(textarea), { name });
  if (!isCurrent(seq)) return;
  if (!answer.ok) return showMessage(failureText(answer, labels), { alert: true });
  const results = Array.isArray(answer.body.results) ? answer.body.results : [];
  if (results.length === 0) return showMessage(fill(labels.noReferences, { name }));
  const items = results.map((item) => ({
    where: `${item.path}:${item.line}:${item.column}`,
    snippet: item.snippet,
    run: () => {
      closePopover({ restoreFocus: false });
      goTo(textarea, view, { path: item.path, line: item.line });
    },
  }));
  const title = fill(labels.titleReferences, { name, count: String(results.length) });
  return showList(items, { truncated: answer.body.truncated === true, label: title, title });
}

async function openImport(textarea, view, line, rect) {
  const labels = labelsOf(textarea);
  const seq = beginRequest(view, rect, labels.titleImport, labels);
  const answer = await fetchAnswer('imports', navScopeOf(textarea), { file: pathOf(textarea), line });
  if (!isCurrent(seq)) return;
  if (!answer.ok) return showMessage(failureText(answer, labels), { alert: true });
  const targets = (Array.isArray(answer.body.results) ? answer.body.results : []).map((item) => ({ path: item.path, line: item.line }));
  if (targets.length === 0) return showMessage(labels.noImport);
  if (targets.length === 1) {
    closePopover({ restoreFocus: false });
    return goTo(textarea, view, targets[0]);
  }
  const items = targets.map((target) => ({
    where: target.path,
    run: () => {
      closePopover({ restoreFocus: false });
      goTo(textarea, view, target);
    },
  }));
  return showList(items, { label: labels.titleImport });
}

// A key, a button or a long press acts on the name under the caret (or the import, when there is no name).
function runKey(textarea, view, action, rect) {
  const head = view.state.selection.main.head;
  const line = view.state.doc.lineAt(head);
  const target = keyTarget({
    starts: startsFor(view, pathOf(textarea)),
    line: line.number,
    word: wordInLine(line, head),
  });
  const labels = labelsOf(textarea);
  if (target.kind === 'import') return openImport(textarea, view, target.line, rect);
  if (target.kind === 'none' || !isNavigableName(target.name)) {
    openPopover(view, rect, labels.definition ?? '', labels.close);
    return showMessage(labels.noWord);
  }
  return action === 'references' ? findReferences(textarea, view, target.name, rect) : findDefinitions(textarea, view, target.name, rect);
}

function runAction(action, textarea, view, rect) {
  if (action === 'back') return step(textarea, view, -1);
  if (action === 'forward') return step(textarea, view, 1);
  return runKey(textarea, view, action, rect);
}

// The rectangle of the caret, or the editor when the caret is not on screen.
function caretRect(view) {
  const coords = view.coordsAtPos(view.state.selection.main.head);
  return coords ?? view.dom.getBoundingClientRect();
}

function openMenu(textarea, view, point) {
  const labels = labelsOf(textarea);
  const rect = { left: point.x, right: point.x, top: point.y, bottom: point.y };
  openPopover(view, rect, labels.titleMenu, labels.close);
  const items = [
    { where: labels.definition, run: () => runKey(textarea, view, 'definition', rect) },
    { where: labels.references, run: () => runKey(textarea, view, 'references', rect) },
  ];
  showList(items, { label: labels.titleMenu });
}

// ----- the CodeMirror extension -----------------------------------------------------------------

function navigationExtension({ textarea, cm }) {
  if (!surfaceOf(textarea)) return [];
  const { EditorView, StateField, StateEffect, Decoration, keymap, Prec } = cm;
  const setLink = StateEffect.define();
  const linkField = StateField.define({
    create: () => Decoration.none,
    update(value, tr) {
      let next = value.map(tr.changes);
      for (const effect of tr.effects) {
        if (!effect.is(setLink)) continue;
        next = effect.value
          ? Decoration.set([Decoration.mark({ class: 'iwf-cm-nav-link' }).range(effect.value.from, effect.value.to)])
          : Decoration.none;
      }
      return next;
    },
    provide: (field) => EditorView.decorations.from(field),
  });

  // The word under the pointer, while Ctrl or Cmd is held: it is underlined.
  let hovered = null;
  const setHover = (view, word) => {
    const same = hovered && word && hovered.from === word.from && hovered.to === word.to;
    if (same || (!hovered && !word)) return;
    hovered = word;
    view.dispatch({ effects: setLink.of(word) });
  };
  const wordAtPoint = (view, x, y) => {
    const pos = view.posAtCoords({ x, y });
    if (pos === null) return null;
    const line = view.state.doc.lineAt(pos);
    return { pos, line, word: wordInLine(line, pos) };
  };

  let pressTimer = null;
  let pressStart = null;
  const cancelPress = () => {
    if (pressTimer !== null) clearTimeout(pressTimer);
    pressTimer = null;
  };

  return [
    linkField,
    EditorView.domEventHandlers({
      mousemove(event, view) {
        if (!(event.ctrlKey || event.metaKey)) {
          setHover(view, null);
          return false;
        }
        const hit = wordAtPoint(view, event.clientX, event.clientY);
        setHover(view, hit?.word ?? null);
        return false;
      },
      mouseleave(_event, view) {
        setHover(view, null);
        return false;
      },
      keyup(event, view) {
        if (event.key === 'Control' || event.key === 'Meta') setHover(view, null);
        return false;
      },
      mousedown(event, view) {
        if (event.button !== 0 || !(event.ctrlKey || event.metaKey)) return false;
        const hit = wordAtPoint(view, event.clientX, event.clientY);
        if (!hit) return false;
        const target = clickTarget({ starts: startsFor(view, pathOf(textarea)), line: hit.line.number, word: hit.word });
        if (target.kind === 'import') {
          event.preventDefault();
          openImport(textarea, view, target.line, { left: event.clientX, right: event.clientX, top: event.clientY, bottom: event.clientY });
          return true;
        }
        if (target.kind === 'name' && isNavigableName(target.name)) {
          event.preventDefault();
          findDefinitions(textarea, view, target.name, { left: event.clientX, right: event.clientX, top: event.clientY, bottom: event.clientY });
          return true;
        }
        return false;
      },
      // A touch held still opens the menu of the word at its point; a scroll or a release cancels it.
      pointerdown(event, view) {
        if (event.pointerType !== 'touch' || !event.isPrimary) return false;
        cancelPress();
        pressStart = { x: event.clientX, y: event.clientY };
        pressTimer = setTimeout(() => {
          pressTimer = null;
          const hit = wordAtPoint(view, pressStart.x, pressStart.y);
          if (!hit) return;
          view.dispatch({ selection: { anchor: hit.pos } });
          openMenu(textarea, view, pressStart);
        }, LONG_PRESS_MS);
        return false;
      },
      pointermove(event) {
        if (pressTimer !== null && pressStart && movedBeyond(event.clientX - pressStart.x, event.clientY - pressStart.y, SLOP_PX)) {
          cancelPress();
        }
        return false;
      },
      pointerup() {
        cancelPress();
        return false;
      },
      pointercancel() {
        cancelPress();
        return false;
      },
    }),
    // Precedence high: the default keymap binds Alt+arrows to the cursor, and these keys must win over it.
    Prec.high(
      keymap.of([
        {
          key: 'F12',
          run: (view) => {
            runKey(textarea, view, 'definition', caretRect(view));
            return true;
          },
        },
        {
          key: 'Shift-F12',
          run: (view) => {
            runKey(textarea, view, 'references', caretRect(view));
            return true;
          },
        },
        {
          key: 'Alt-ArrowLeft',
          run: (view) => {
            step(textarea, view, -1);
            return true;
          },
        },
        {
          key: 'Alt-ArrowRight',
          run: (view) => {
            step(textarea, view, 1);
            return true;
          },
        },
      ]),
    ),
  ];
}

// ----- install (once per page) ------------------------------------------------------------------

if (typeof document !== 'undefined') {
  registerEditorExtension(navigationExtension);
  // A toolbar button acts on the editor of its form, and only a navigable editor has those buttons.
  document.addEventListener('click', (event) => {
    const button = event.target?.closest?.('[data-code-nav-action]');
    if (!button || button.disabled) return;
    const textarea = button.form?.querySelector('textarea[data-code-editor]');
    const handle = textarea ? editorFor(textarea) : null;
    if (!handle || !surfaceOf(textarea)) return;
    runAction(button.dataset.codeNavAction, textarea, handle.view, button.getBoundingClientRect());
  });
  // A swap can replace the toolbar (its buttons start enabled) or the file the workspace page was asked to open.
  for (const name of ['htmx:afterSettle', 'htmx:oobAfterSwap']) {
    document.addEventListener(name, () => {
      syncHistoryButtons();
      applyPendingLine();
    });
  }
}

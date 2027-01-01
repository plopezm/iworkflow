// IDE-like navigation from the lines of a diff (odd/tasks/code-navigation.md, T5, S7): Ctrl/Cmd+hover underlines the name under
// the pointer, Ctrl/Cmd+click goes to its definition (an import line goes to its package), F12 and Shift+F12 act on the word
// selected in a focused line, and a long press opens the menu of the name. The lines of a diff are read from the task's worktree,
// so a line of the new side names its line in the new file (data-diff-new-line); a removed line has none (0), so its import is
// never resolved with an old number. The lists, the states, the history and the popover are the editor's (code_navigation.js);
// a file opens in the task files panel.
//
// The pure rules are exported and tested in diff_navigation_test.mjs. The wiring is delegated to the document: a diff is
// replaced by morphs, and the handlers keep working on the cells that come after a swap.

import {
  LONG_PRESS_MS,
  SLOP_PX,
  clickTarget,
  importStartsOf,
  isNavigableName,
  keyTarget,
  labelsOf,
  languageOf,
  movedBeyond,
  openTouchMenu,
  runTarget,
  wordAt,
} from './code_navigation.js';

const CELL = '.diff-table [data-code-text]';
const HIGHLIGHT = 'iwf-diff-nav';
// A line that is only a quoted path: the entry of a Go import block (the block opens on another line, so it is not a statement).
const GO_ENTRY_ONLY = /^\s*(?:[A-Za-z_.][\w.]*\s+)?"[^"\s]+"\s*$/;

// ----- rules (pure) -----------------------------------------------------------------------------

/**
 * The imports of a line of a diff, by its line in the new file, as the editor's clicks read them: an import line maps to its own
 * line, anything else (and a removed line, with no line of the new file) has none (pure). A wrapped continuation line is not
 * seen as an import here: the diff shows one line at a time, so it is a name.
 */
export function cellStarts({ text, language, newLine }) {
  const starts = new Map();
  if (!Number.isInteger(newLine) || newLine < 1) return starts;
  const statement = importStartsOf([text], language).size > 0;
  const entry = language === 'go' && GO_ENTRY_ONLY.test(text);
  if (statement || entry) starts.set(newLine, newLine);
  return starts;
}

/**
 * The text node and the offset in it of an offset of a text, given the lengths of its text nodes in order. The end of a node
 * is the start of the next one, and the end of the text is the end of the last node. Null past the text (pure).
 */
export function locateOffset(lengths, offset) {
  let start = 0;
  for (let index = 0; index < lengths.length; index++) {
    const end = start + lengths[index];
    if (offset < end || (offset === end && index === lengths.length - 1)) return { index, offset: offset - start };
    start = end;
  }
  return null;
}

// ----- wiring (browser) -------------------------------------------------------------------------

const cellOf = (target) => target?.closest?.(CELL) ?? null;
const newLineOf = (cell) => Number(cell.dataset.diffNewLine) || 0;
const startsOf = (cell, path) =>
  cellStarts({ text: cell.dataset.codeText ?? cell.textContent, language: languageOf(path), newLine: newLineOf(cell) });
const rectOf = (el) => el.getBoundingClientRect();
const pointRect = (event) => ({ left: event.clientX, right: event.clientX, top: event.clientY, bottom: event.clientY });

// The place of a line: the file of the card (its path in the task and the task), its labels, and the focus to give back.
// A card without a navigable file (no worktree, binary, deleted) has no place: its lines stay plain.
function placeOf(cell) {
  const card = cell.closest('[data-code-nav-path]');
  if (!card) return null;
  const taskId = card.dataset.codeNavTask ?? '';
  const scope = `task:${taskId}`;
  const path = card.dataset.codeNavPath ?? '';
  const line = newLineOf(cell);
  return {
    surface: { kind: 'task', taskId },
    scope,
    path,
    labels: labelsOf(card),
    here: () => ({ scope, path, line }),
    dirty: () => false,
    restore: () => {
      if (cell.isConnected) cell.focus({ preventScroll: true });
    },
  };
}

// The word under a point of the cell, with its offsets in the text of the cell. Null when the point is not on a word.
function wordAtPoint(cell, x, y) {
  let node = null;
  let offset = 0;
  const caret = document.caretPositionFromPoint?.(x, y);
  if (caret) {
    node = caret.offsetNode;
    offset = caret.offset;
  } else {
    const range = document.caretRangeFromPoint?.(x, y);
    if (range) {
      node = range.startContainer;
      offset = range.startOffset;
    }
  }
  if (!node || !cell.contains(node)) return null;
  try {
    const probe = document.createRange();
    probe.selectNodeContents(cell);
    probe.setEnd(node, offset);
    return wordAt(cell.textContent, probe.toString().length);
  } catch {
    return null;
  }
}

// The DOM range of a word of the cell, from its offsets in the text (the cell may hold several text nodes after highlighting).
function rangeOf(cell, from, to) {
  const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
  const nodes = [];
  const lengths = [];
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    nodes.push(node);
    lengths.push(node.textContent.length);
  }
  const start = locateOffset(lengths, from);
  const end = locateOffset(lengths, to);
  if (!start || !end) return null;
  const range = document.createRange();
  range.setStart(nodes[start.index], start.offset);
  range.setEnd(nodes[end.index], end.offset);
  return range;
}

const registry = () => (typeof CSS !== 'undefined' && CSS.highlights && typeof Highlight !== 'undefined' ? CSS.highlights : null);

// The name the pointer names while Ctrl or Cmd is held is underlined with the CSS Custom Highlight API (no change to the DOM,
// so highlight.js and the morphs keep the text as it is). Without the API nothing is underlined, and the click still works.
function clearUnderline() {
  registry()?.delete(HIGHLIGHT);
}

function underline(cell, word) {
  clearUnderline();
  const highlights = registry();
  if (!highlights || !word) return;
  const range = rangeOf(cell, word.from, word.to);
  if (range) highlights.set(HIGHLIGHT, new Highlight(range));
}

// The word selected inside the cell, when it is one name: F12 acts on it.
function selectedWordIn(cell) {
  const selection = window.getSelection?.();
  if (!selection || selection.isCollapsed || !cell.contains(selection.anchorNode)) return null;
  const text = selection.toString().trim();
  return isNavigableName(text) ? { name: text } : null;
}

let press = null; // { cell, point, timer }: a touch on a line that may become a long press

function cancelPress() {
  if (press) clearTimeout(press.timer);
  press = null;
}

function install() {
  document.addEventListener('mousemove', (event) => {
    const cell = cellOf(event.target);
    const where = cell && (event.ctrlKey || event.metaKey) ? placeOf(cell) : null;
    if (!where) return clearUnderline();
    const word = wordAtPoint(cell, event.clientX, event.clientY);
    if (!word || !isNavigableName(word.name)) return clearUnderline();
    underline(cell, word);
  });
  document.addEventListener('keyup', (event) => {
    if (event.key === 'Control' || event.key === 'Meta') clearUnderline();
  });
  window.addEventListener('blur', clearUnderline);

  // Ctrl/Cmd+click: the import of the line, or the definition of the name under the pointer. Anything else keeps its default.
  document.addEventListener('mousedown', (event) => {
    if (event.button !== 0 || !(event.ctrlKey || event.metaKey)) return;
    const cell = cellOf(event.target);
    const where = cell && placeOf(cell);
    if (!where) return;
    const word = wordAtPoint(cell, event.clientX, event.clientY);
    const target = clickTarget({ starts: startsOf(cell, where.path), line: newLineOf(cell), word });
    if (target.kind === 'none' || (target.kind === 'name' && !isNavigableName(target.name))) return;
    event.preventDefault();
    clearUnderline();
    runTarget(where, target, 'definition', pointRect(event));
  });

  // F12 and Shift+F12 on a focused line: the selected name, or the import of the line when nothing is selected.
  document.addEventListener('keydown', (event) => {
    if (event.key !== 'F12') return;
    const cell = cellOf(event.target);
    const where = cell && placeOf(cell);
    if (!where) return;
    event.preventDefault();
    const target = keyTarget({ starts: startsOf(cell, where.path), line: newLineOf(cell), word: selectedWordIn(cell) });
    runTarget(where, target, event.shiftKey ? 'references' : 'definition', rectOf(cell));
  });

  // A touch held still on a line opens its menu; a scroll, a release or a cancel ends the press.
  document.addEventListener('pointerdown', (event) => {
    if (event.pointerType !== 'touch' || !event.isPrimary) return;
    const cell = cellOf(event.target);
    if (!cell || !placeOf(cell)) return;
    cancelPress();
    const point = { x: event.clientX, y: event.clientY };
    const timer = setTimeout(() => {
      press = null;
      const where = cell.isConnected ? placeOf(cell) : null;
      if (!where) return;
      const importLine = startsOf(cell, where.path).get(newLineOf(cell)) ?? null;
      openTouchMenu(where, point, { word: wordAtPoint(cell, point.x, point.y), importLine });
    }, LONG_PRESS_MS);
    press = { cell, point, timer };
  });
  document.addEventListener('pointermove', (event) => {
    if (press && movedBeyond(event.clientX - press.point.x, event.clientY - press.point.y, SLOP_PX)) cancelPress();
  });
  document.addEventListener('pointerup', cancelPress);
  document.addEventListener('pointercancel', cancelPress);

  // A swap replaces lines: the underline of a replaced line goes with it.
  document.addEventListener('htmx:afterSettle', clearUnderline);
}

if (typeof document !== 'undefined') install();

// The code editor and the read-only code viewer.
//
// The editor is CodeMirror 6 (web/static/vendor/codemirror/codemirror.js, built from web/vendor-src/codemirror and
// loaded on first use). The textarea named "content" stays in the form as the field that is saved and sent: the
// editor writes every change into it and fires an `input` event, so the htmx triggers of the textarea (the draft state,
// the dirty markers) keep working. The viewer (a file of a diff, a read-only view) is highlight.js, loaded on demand too.
//
// Markup contract (internal/core/components/file_editor.templ, code.templ, task_file_editor.templ):
//   textarea[data-code-editor]  the form field: name "content", hidden while the editor runs; data-code-filename names the
//                               language; it is disabled => the editor is read-only
//   [data-code-mount]           the element CodeMirror fills; a sibling of the textarea (same parent)
//   [data-code-gutter]          optional line-number gutter (with the server-rendered line marks); it follows the scroll
//   [data-code-text]            the read-only viewer: its text is highlighted by highlight.js
//   Ctrl/Cmd+S                  submits the form the editor belongs to
//
// Extension point: registerEditorExtension(factory) adds CodeMirror extensions to every editor created later. The
// factory gets { textarea, cm } (cm is window.iwfCodeMirror: EditorView, keymap, ...) and returns an extension; the
// Ctrl/Cmd+click navigation uses it with view.posAtCoords for the position under the mouse.

import { languageKeyFor } from './code_languages.js';
import { registerMorphNodeHook } from './morph_hooks.js';

const HIGHLIGHT_ASSETS = ['/static/vendor/highlightjs/highlight.min.js', '/static/code-view.js'];
const EDITOR_BUNDLE = '/static/vendor/codemirror/codemirror.js';

// ----- rules (pure, tested in code_editor_test.mjs) ---------------------------------------------

/** The indentation of the editor: a tab when a line starts with one, four spaces otherwise. */
export const indentOf = (text) => (/^\t/m.test(text) ? '\t' : '    ');

/** A line to go to, clamped to the lines of the text. Not a positive whole number: null (no move). */
export function targetLine(line, lineCount) {
  if (!Number.isInteger(line) || line < 1) return null;
  return Math.min(line, Math.max(1, lineCount));
}

/** The hidden field differs from the editor: the editor takes the field's text (after the form was morphed). */
export const textNeedsSync = (textValue, docText) => textValue !== docText;

/**
 * The idiomorph node hook that keeps the mount of an editor: CodeMirror owns what is inside it, so a morph of the form
 * around it must leave it alone. Every other node is left to idiomorph (undefined).
 */
export function keepEditorMount(oldNode) {
  return oldNode?.matches?.('[data-code-mount]') ? false : undefined;
}

/** Ctrl/Cmd+S on an editor submits its form (htmx intercepts the submit). */
export function isSaveShortcut(event) {
  return (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's';
}

// ----- loading (on demand, once; a failed load can be retried) ----------------------------------

function loadScript(src) {
  return new Promise((resolve, reject) => {
    const script = document.createElement('script');
    script.dataset.iwfSrc = src;
    script.src = src;
    script.onload = resolve;
    script.onerror = () => reject(new Error(`no se pudo cargar ${src}`));
    document.head.appendChild(script);
  });
}

const loads = new Map();

function loadOnce(name, urls, loaded) {
  if (loaded()) return Promise.resolve();
  if (!loads.has(name)) {
    const pending = (async () => {
      for (const src of urls) await loadScript(src);
    })().catch((error) => {
      loads.delete(name);
      throw error;
    });
    loads.set(name, pending);
  }
  return loads.get(name);
}

/** Loads highlight.js for the read-only viewer, once. */
export function ready() {
  return loadOnce('highlight', HIGHLIGHT_ASSETS, () => Boolean(globalThis.iwfCode));
}

/** Loads the CodeMirror bundle, once. */
export function readyEditor() {
  return loadOnce('codemirror', [EDITOR_BUNDLE], () => Boolean(globalThis.iwfCodeMirror));
}

// ----- the read-only viewer (highlight.js) ------------------------------------------------------

/** Renders text into el. Without the highlighter the plain text is shown. */
export function renderCode(el, text, filename) {
  const draw = () => globalThis.iwfCode.render(el, text, filename);
  if (globalThis.iwfCode) return draw();
  ready()
    .then(draw)
    .catch((error) => {
      console.error(error);
      el.textContent = text;
    });
  return undefined;
}

// ----- the editor -------------------------------------------------------------------------------

const editors = new Map(); // textarea -> handle
const pendingLines = new WeakMap(); // textarea -> line asked before its editor existed
const extensions = [];

/** Adds a factory of CodeMirror extensions to the editors created from now on. See the header. */
export function registerEditorExtension(factory) {
  extensions.push(factory);
}

/** The handle of the editor of a textarea (its API: goToLine, scrollToOffset, setSearch, focus), or null. */
export function editorFor(textarea) {
  const handle = editors.get(textarea);
  return handle?.editor ?? null;
}

/**
 * Goes to a line of the editor of a textarea and shows it in the middle of the viewport. When the editor does not exist
 * yet (it is created once the bundle loads), the line waits for it. Returns false only when the line is not a line.
 */
export function goToLine(textarea, line) {
  if (!Number.isInteger(line) || line < 1) return false;
  const handle = editors.get(textarea);
  if (handle?.editor) {
    handle.editor.goToLine(targetLine(line, handle.editor.view.state.doc.lines));
  } else {
    pendingLines.set(textarea, line);
  }
  return true;
}

function extensionsFor(textarea) {
  const cm = globalThis.iwfCodeMirror;
  return extensions.map((factory) => factory({ textarea, cm }));
}

function detach(textarea, handle) {
  if (handle.closed) return;
  handle.closed = true;
  handle.scroller?.removeEventListener('scroll', handle.follow);
  handle.editor?.destroy();
  editors.delete(textarea);
}

// An editor whose textarea left the page is destroyed (a swap removed it, or it was morphed away).
function sweep() {
  for (const [textarea, handle] of editors) if (!textarea.isConnected) detach(textarea, handle);
}

function attach(textarea) {
  if (editors.has(textarea)) return;
  const mount = textarea.parentElement?.querySelector(':scope > [data-code-mount]');
  if (!mount) return;
  const gutter = textarea.closest('.code-box')?.querySelector('[data-code-gutter]') ?? null;
  const handle = { closed: false, editor: null, scroller: null, follow: null };
  editors.set(textarea, handle);
  textarea.addEventListener('htmx:beforeCleanupElement', () => detach(textarea, handle), { once: true });
  readyEditor()
    .then(() => {
      if (handle.closed) return;
      const editor = globalThis.iwfCodeMirror.create({
        parent: mount,
        text: textarea.value,
        languageKey: languageKeyFor(textarea.dataset.codeFilename || ''),
        readOnly: textarea.disabled,
        label: textarea.getAttribute('aria-label') || '',
        extensions: extensionsFor(textarea),
        onChange: (text) => {
          textarea.value = text;
          textarea.dispatchEvent(new Event('input', { bubbles: true }));
        },
        onSave: () => textarea.form?.requestSubmit(),
      });
      handle.editor = editor;
      // The gutter follows the scroll of the editor; the line marks it shows come from the server, out of band.
      if (gutter) {
        handle.scroller = editor.view.scrollDOM;
        handle.follow = () => {
          gutter.scrollTop = handle.scroller.scrollTop;
        };
        handle.scroller.addEventListener('scroll', handle.follow, { passive: true });
        handle.follow();
      }
      mount.hidden = false;
      textarea.hidden = true;
      if (pendingLines.has(textarea)) {
        const line = pendingLines.get(textarea);
        pendingLines.delete(textarea);
        goToLine(textarea, line);
      }
    })
    .catch((error) => {
      // Without the editor the plain textarea is the editor: the text can still be read and saved.
      console.error(error);
      detach(textarea, handle);
      textarea.hidden = false;
      textarea.classList.add('code-fallback');
    });
}

// The textarea is the field the form sends. After a morph it can hold text the editor does not; the editor takes it.
function syncFromTextarea(textarea) {
  const handle = editors.get(textarea);
  if (!handle?.editor) return;
  if (textNeedsSync(textarea.value, handle.editor.getText())) handle.editor.setText(textarea.value);
}

function init(root) {
  sweep();
  for (const el of root.querySelectorAll('[data-code-text]')) {
    if (el.dataset.codeRendered) continue;
    el.dataset.codeRendered = 'true';
    renderCode(el, el.dataset.codeText, el.dataset.codeFilename || '');
  }
  const textareas = [...root.querySelectorAll('textarea[data-code-editor]')];
  if (root.matches?.('textarea[data-code-editor]')) textareas.unshift(root);
  for (const textarea of textareas) {
    attach(textarea);
    syncFromTextarea(textarea);
  }
}

if (typeof document !== 'undefined') {
  registerMorphNodeHook(keepEditorMount);
  const start = () => {
    init(document);
    document.body.addEventListener('htmx:afterSettle', (event) => {
      if (event.target instanceof Element) init(event.target);
    });
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
  else start();
}

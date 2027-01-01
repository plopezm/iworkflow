// The CodeMirror 6 bundle of the file editor (built by build.mjs into web/static/vendor/codemirror/codemirror.js).
// It sets window.iwfCodeMirror: create() makes an editor over a textarea-free mount, and goToLine/scrollToOffset/
// setSearch are the API web/static/js/code.js and file_search.js use. Colours come from the --tok-* palette of
// web/tailwind.css (the one the highlight.js diffs use), so the editor and the diffs look the same.
import { Compartment, EditorSelection, EditorState, StateEffect, StateField, Prec } from '@codemirror/state';
import { LANGUAGE_KEYS } from '../../../static/js/code_languages.js';
import { Decoration, EditorView, keymap, drawSelection, highlightSpecialChars } from '@codemirror/view';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { HighlightStyle, StreamLanguage, indentUnit, syntaxHighlighting } from '@codemirror/language';
import { tags } from '@lezer/highlight';
import { go } from '@codemirror/lang-go';
import { html } from '@codemirror/lang-html';
import { javascript } from '@codemirror/lang-javascript';
import { json } from '@codemirror/lang-json';
import { css } from '@codemirror/lang-css';
import { sass } from '@codemirror/lang-sass';
import { markdown } from '@codemirror/lang-markdown';
import { yaml } from '@codemirror/lang-yaml';
import { sql } from '@codemirror/lang-sql';
import { rust } from '@codemirror/lang-rust';
import { python } from '@codemirror/lang-python';
import { java } from '@codemirror/lang-java';
import { cpp } from '@codemirror/lang-cpp';
import { php } from '@codemirror/lang-php';
import { xml } from '@codemirror/lang-xml';
import { c, csharp, dart, kotlin } from '@codemirror/legacy-modes/mode/clike';
import { dockerFile } from '@codemirror/legacy-modes/mode/dockerfile';
import { diff } from '@codemirror/legacy-modes/mode/diff';
import { lua } from '@codemirror/legacy-modes/mode/lua';
import { perl } from '@codemirror/legacy-modes/mode/perl';
import { powerShell } from '@codemirror/legacy-modes/mode/powershell';
import { r } from '@codemirror/legacy-modes/mode/r';
import { ruby } from '@codemirror/legacy-modes/mode/ruby';
import { shell } from '@codemirror/legacy-modes/mode/shell';
import { swift } from '@codemirror/legacy-modes/mode/swift';
import { toml } from '@codemirror/legacy-modes/mode/toml';
import { properties } from '@codemirror/legacy-modes/mode/properties';

// One factory per key of LANGUAGE_KEYS (web/static/js/code_languages.js). The build fails when one is missing.
const LANGUAGES = {
  c: () => StreamLanguage.define(c),
  cpp: () => cpp(),
  csharp: () => StreamLanguage.define(csharp),
  css: () => css(),
  dart: () => StreamLanguage.define(dart),
  diff: () => StreamLanguage.define(diff),
  dockerfile: () => StreamLanguage.define(dockerFile),
  html: () => html(),
  ini: () => StreamLanguage.define(properties),
  java: () => java(),
  javascript: () => javascript(),
  jsx: () => javascript({ jsx: true }),
  json: () => json(),
  kotlin: () => StreamLanguage.define(kotlin),
  go: () => go(),
  lua: () => StreamLanguage.define(lua),
  makefile: () => StreamLanguage.define(shell),
  markdown: () => markdown(),
  perl: () => StreamLanguage.define(perl),
  php: () => php(),
  powershell: () => StreamLanguage.define(powerShell),
  python: () => python(),
  r: () => StreamLanguage.define(r),
  ruby: () => StreamLanguage.define(ruby),
  rust: () => rust(),
  scss: () => sass(),
  shell: () => StreamLanguage.define(shell),
  sql: () => sql(),
  swift: () => StreamLanguage.define(swift),
  toml: () => StreamLanguage.define(toml),
  tsx: () => javascript({ typescript: true, jsx: true }),
  typescript: () => javascript({ typescript: true }),
  xml: () => xml(),
  yaml: () => yaml(),
};

// The palette of web/tailwind.css (--tok-*): the same token colours the diffs use through highlight.js.
const palette = HighlightStyle.define([
  { tag: [tags.comment, tags.quote], color: 'var(--tok-comment)', fontStyle: 'italic' },
  { tag: [tags.keyword, tags.literal, tags.bool, tags.null, tags.atom, tags.self], color: 'var(--tok-keyword)' },
  { tag: [tags.meta, tags.processingInstruction, tags.modifier, tags.controlKeyword], color: 'var(--tok-control)' },
  { tag: [tags.string, tags.special(tags.string), tags.character], color: 'var(--tok-string)' },
  { tag: [tags.number, tags.integer, tags.float], color: 'var(--tok-number)' },
  { tag: [tags.function(tags.variableName), tags.function(tags.propertyName), tags.heading, tags.labelName], color: 'var(--tok-function)' },
  { tag: [tags.typeName, tags.className, tags.namespace, tags.standard(tags.variableName), tags.macroName], color: 'var(--tok-type)' },
  { tag: [tags.variableName, tags.propertyName, tags.definition(tags.variableName), tags.special(tags.variableName)], color: 'var(--tok-variable)' },
  { tag: [tags.tagName, tags.angleBracket], color: 'var(--tok-tag)' },
  { tag: [tags.attributeName], color: 'var(--tok-attr)' },
  { tag: [tags.regexp, tags.url, tags.link], color: 'var(--tok-regexp)' },
  { tag: [tags.inserted], color: 'var(--tok-add)' },
  { tag: [tags.deleted], color: 'var(--tok-del)' },
  { tag: tags.strong, fontWeight: '700' },
  { tag: tags.emphasis, fontStyle: 'italic' },
  { tag: tags.invalid, color: 'var(--c-error, #d93025)' },
]);

// The language of an editor lives in a compartment, so a change of language (or none) is one dispatch.
const language = new Compartment();
const indent = new Compartment();
const readOnly = new Compartment();

// Search matches: the find bar of file_search.js paints them; the current one is stronger.
const setSearch = StateEffect.define();
const searchField = StateField.define({
  create: () => Decoration.none,
  update(decorations, tr) {
    let next = decorations.map(tr.changes);
    for (const effect of tr.effects) {
      if (!effect.is(setSearch)) continue;
      const { ranges, current } = effect.value;
      next = Decoration.set(ranges.map((range, index) => Decoration.mark({
        class: index === current ? 'iwf-cm-search-current' : 'iwf-cm-search',
      }).range(range.from, range.to)), true);
    }
    return next;
  },
  provide: (field) => EditorView.decorations.from(field),
});

// A key without a factory is a build error in the page, not a silent plain text: every key must be in the table.
for (const key of LANGUAGE_KEYS) if (!LANGUAGES[key]) throw new Error(`codemirror: no language for ${key}`);

function languageExtension(key) {
  if (!key) return [];
  const factory = LANGUAGES[key];
  if (!factory) throw new Error(`no CodeMirror language for ${key}`);
  return [language.of(factory())];
}

const indentFor = (text) => (/^\t/m.test(text) ? '\t' : '    ');

/**
 * create mounts an editor in parent. options: text (the starting text), languageKey (see code_languages.js),
 * readOnly, onChange(text) after each change of the text, onSave() on Ctrl/Cmd+S, extensions (more CodeMirror
 * extensions, e.g. the Ctrl/Cmd+click navigation that comes later).
 * It returns the handle the page keeps: view (the EditorView), getText, setText (no onChange), goToLine,
 * scrollToOffset, setSearch (matches as {start, end}, current index), focus and destroy.
 */
function create(options) {
  let quiet = false;
  const onChange = options.onChange ?? (() => {});
  const view = new EditorView({
    parent: options.parent,
    state: EditorState.create({
      doc: options.text ?? '',
      extensions: [
        highlightSpecialChars(),
        history(),
        drawSelection(),
        EditorState.tabSize.of(4),
        indent.of(indentUnit.of(indentFor(options.text ?? ''))),
        readOnly.of(EditorState.readOnly.of(options.readOnly === true)),
        Prec.high(keymap.of([
          { key: 'Mod-s', preventDefault: true, run: () => { options.onSave?.(); return true; } },
        ])),
        keymap.of([indentWithTab, ...defaultKeymap, ...historyKeymap]),
        syntaxHighlighting(palette),
        searchField,
        EditorView.updateListener.of((update) => {
          if (update.docChanged && !quiet) onChange(update.state.doc.toString());
        }),
        EditorView.contentAttributes.of({ spellcheck: 'false', autocorrect: 'off', autocapitalize: 'off', 'aria-label': options.label ?? '' }),
        ...(options.extensions ?? []),
        languageExtension(options.languageKey),
      ].flat(),
    }),
  });
  return {
    view,
    getText: () => view.state.doc.toString(),
    setText(text) {
      if (view.state.doc.toString() === text) return;
      quiet = true;
      try {
        view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: text } });
      } finally {
        quiet = false;
      }
    },
    goToLine(number) {
      const line = view.state.doc.line(Math.min(Math.max(1, number), view.state.doc.lines));
      view.dispatch({ selection: EditorSelection.cursor(line.from), effects: EditorView.scrollIntoView(line.from, { y: 'center' }) });
      view.focus();
    },
    scrollToOffset(offset) {
      const pos = Math.min(Math.max(0, offset), view.state.doc.length);
      view.dispatch({ effects: EditorView.scrollIntoView(pos, { y: 'center' }) });
    },
    setSearch(ranges, current) {
      // Matches come from the text on screen; a range past the end (a change not yet searched) is dropped.
      const length = view.state.doc.length;
      const kept = ranges.filter((range) => range.from >= 0 && range.to <= length && range.from < range.to);
      const index = current >= 0 && current < kept.length ? current : -1;
      view.dispatch({ effects: setSearch.of({ ranges: kept, current: index }) });
    },
    setReadOnly(value) {
      view.dispatch({ effects: readOnly.reconfigure(EditorState.readOnly.of(value)) });
    },
    // The selected text when it is one piece of a single line (the find bar takes it as its query), else "".
    selectedText() {
      const selection = view.state.selection.main;
      if (selection.empty) return '';
      const text = view.state.sliceDoc(selection.from, selection.to);
      return text.includes('\n') ? '' : text;
    },
    focus: () => view.focus(),
    destroy: () => view.destroy(),
  };
}

// Prec lets an extension bind keys above the default keymap (code_navigation.js binds Alt+arrows, which the default binds too).
globalThis.iwfCodeMirror = { create, EditorView, EditorSelection, StateEffect, StateField, Decoration, keymap, Prec };

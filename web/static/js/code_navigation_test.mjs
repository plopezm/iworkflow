import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  basename,
  createPendingLine,
  importRequest,
  navigationSession,
  clickTarget,
  definitionsOutcome,
  encodePath,
  historyMove,
  historyVisit,
  importStartsOf,
  isNavigableName,
  keyTarget,
  languageOf,
  listStep,
  movedBeyond,
  navigateURL,
  parseAnswer,
  emptyHistory,
  taskTarget,
  wordAt,
  workspaceTarget,
} from './code_navigation.js';

test('the word under the caret is the identifier around it, and a caret just after a word counts', () => {
  assert.deepEqual(wordAt('func Render() {', 7), { name: 'Render', from: 5, to: 11 });
  assert.deepEqual(wordAt('func Render() {', 11), { name: 'Render', from: 5, to: 11 }, 'just after the word');
  assert.equal(wordAt('func Render() {', 12), null, 'a parenthesis is not a word');
  assert.deepEqual(wordAt('café_x = 1', 2), { name: 'café_x', from: 0, to: 6 }, 'letters beyond ASCII and underscores');
  assert.equal(wordAt('   ', 1), null);
  assert.equal(wordAt('', 0), null);
});

test('only one identifier of at most 200 characters is navigable', () => {
  assert.equal(isNavigableName('Render'), true);
  assert.equal(isNavigableName('a.b'), false, 'a dotted name is not one word');
  assert.equal(isNavigableName(''), false);
  assert.equal(isNavigableName('x'.repeat(200)), true);
  assert.equal(isNavigableName('x'.repeat(201)), false);
});

test('the language of a file follows the extensions the server reads', () => {
  assert.equal(languageOf('internal/a/b.go'), 'go');
  assert.equal(languageOf('views/page.templ'), 'go');
  assert.equal(languageOf('web/app.TSX'), 'js');
  assert.equal(languageOf('src/lib.rs'), 'rust');
  assert.equal(languageOf('tool.pyi'), 'python');
  assert.equal(languageOf('App.java'), 'java');
  assert.equal(languageOf('lib/main.dart'), 'dart');
  assert.equal(languageOf('README.md'), null);
});

test('a Go import is found on its own line, also inside an import block', () => {
  const lines = ['package main', 'import "fmt"', 'import (', '\t"os"', '\talias "github.com/x/y"', ')', 'func main() {}'];
  const starts = importStartsOf(lines, 'go');
  assert.equal(starts.get(2), 2);
  assert.equal(starts.get(4), 4);
  assert.equal(starts.get(5), 5);
  assert.equal(starts.has(3), false, 'the line of the block is the entry, and the entry is its own start');
  assert.equal(starts.get(4), 4);
  assert.equal(starts.has(1), false);
  assert.equal(starts.has(6), false);
});

test('a wrapped JavaScript import maps its continuation lines to the line it starts on', () => {
  const lines = ['import {', '  render,', '  Box,', "} from './ui/box.js';", 'const x = 1;'];
  const starts = importStartsOf(lines, 'js');
  for (const line of [1, 2, 3, 4]) assert.equal(starts.get(line), 1, `line ${line} belongs to the import on line 1`);
  assert.equal(starts.has(5), false);
});

test('a require call on a plain line is an import of that line, as the server reads it', () => {
  const starts = importStartsOf(['const x = require("./a");', 'const y = 2;'], 'js');
  assert.equal(starts.get(1), 1);
  assert.equal(starts.has(2), false);
});

test('a Rust use path wraps over lines to the line it starts on', () => {
  const lines = ['use crate::ui::{', '    Box,', '    Panel,', '};', 'fn main() {}'];
  const starts = importStartsOf(lines, 'rust');
  for (const line of [1, 2, 3, 4]) assert.equal(starts.get(line), 1);
  assert.equal(starts.has(5), false);
});

test('a Python from-import with parentheses maps its continuation lines to the from line', () => {
  const lines = ['from .ui import (', '    Box,', '    Panel,', ')', 'x = 1'];
  const starts = importStartsOf(lines, 'python');
  for (const line of [1, 2, 3, 4]) assert.equal(starts.get(line), 1, `line ${line}`);
  assert.equal(starts.has(5), false);
  assert.equal(importStartsOf(['import os, sys'], 'python').get(1), 1);
});

test('a Java import is a line of its own, and a Dart import may stand on its keyword line', () => {
  assert.equal(importStartsOf(['import java.util.List;', 'class A {}'], 'java').get(1), 1);
  const dart = importStartsOf(["import 'package:app/ui.dart';", 'import', "  'src/model.dart';"], 'dart');
  assert.equal(dart.get(1), 1);
  assert.equal(dart.get(2), 2);
  assert.equal(dart.get(3), 2, 'the path on the next line belongs to the keyword on line 2');
});

test('a line that is not an import has no import start', () => {
  assert.equal(importStartsOf(['x := 1'], 'go').size, 0);
  assert.equal(importStartsOf(['x'], null).size, 0, 'an unsupported language has no imports');
});

test('a click on an import goes to the import; a key on a name goes to the name first', () => {
  const starts = importStartsOf(['import {', '  Box,', "} from './box.js';"], 'js');
  const word = { name: 'Box', from: 0, to: 3 };
  assert.deepEqual(clickTarget({ starts, line: 2, word }), { kind: 'import', line: 1 });
  assert.deepEqual(keyTarget({ starts, line: 2, word }), { kind: 'name', name: 'Box' });
  assert.deepEqual(keyTarget({ starts, line: 2, word: null }), { kind: 'import', line: 1 }, 'no name: the import');
  assert.deepEqual(clickTarget({ starts: new Map(), line: 5, word }), { kind: 'name', name: 'Box' });
  assert.deepEqual(clickTarget({ starts: new Map(), line: 5, word: null }), { kind: 'none' });
});

test('the endpoints are built with their parameters, and the scope is kept as it is', () => {
  assert.equal(
    navigateURL('definitions', 'task:abc', { name: 'Render', file: 'a/b.go' }),
    '/project-tree/navigate/definitions?scope=task%3Aabc&name=Render&file=a%2Fb.go',
  );
  assert.equal(navigateURL('definitions', 'ws1', { name: 'X' }), '/project-tree/navigate/definitions?scope=ws1&name=X');
  assert.equal(navigateURL('references', 'ws1', { name: 'X' }), '/project-tree/navigate/references?scope=ws1&name=X');
  assert.equal(navigateURL('imports', 'ws1', { file: 'a.js', line: 3 }), '/project-tree/navigate/imports?scope=ws1&file=a.js&line=3');
});

test('a 200 answer is its body, and a failure is its code and message', () => {
  assert.deepEqual(parseAnswer(200, '{"name":"X","results":[],"truncated":false}'), {
    ok: true,
    body: { name: 'X', results: [], truncated: false },
  });
  assert.deepEqual(parseAnswer(426, '{"error":{"code":"node_needs_update","message":"actualiza el nodo"}}'), {
    ok: false,
    code: 'node_needs_update',
    message: 'actualiza el nodo',
  });
  assert.deepEqual(parseAnswer(503, 'not json'), { ok: false, code: 'internal', message: '' }, 'an unreadable failure');
  assert.deepEqual(parseAnswer(200, 'nope'), { ok: false, code: 'internal', message: '' }, 'an unreadable success is a failure');
});

test('definitions: none is an empty state, one is opened, several are listed', () => {
  assert.deepEqual(definitionsOutcome({ results: [] }), { kind: 'none' });
  const one = { path: 'a.go', line: 4, rank: 'same_file', name: 'X', kind: 'function' };
  assert.deepEqual(definitionsOutcome({ results: [one] }), { kind: 'open', target: { path: 'a.go', line: 4 } });
  const items = [one, { ...one, path: 'b.go', line: 9 }];
  assert.deepEqual(definitionsOutcome({ results: items }), { kind: 'list', items });
});

test('history goes back and forward through the files, and a new visit drops the forward ones', () => {
  const a = { scope: 's', path: 'a.go', line: 1 };
  const b = { scope: 's', path: 'b.go', line: 2 };
  const c = { scope: 's', path: 'c.go', line: 3 };
  // The user opens b from a, then c from b: the back stack holds a and b, and the user is on c.
  let history = historyVisit(emptyHistory(), a);
  history = historyVisit(history, b);
  const fromC = historyMove(history, c, -1);
  assert.deepEqual(fromC.target, b, 'back from c is b');
  const fromB = historyMove(fromC.history, b, -1);
  assert.deepEqual(fromB.target, a, 'back from b is a');
  assert.equal(historyMove(fromB.history, a, -1), null, 'nothing before a');
  const forward = historyMove(fromB.history, a, 1);
  assert.deepEqual(forward.target, b, 'forward from a is b');
  const revisit = historyVisit(forward.history, b);
  assert.equal(historyMove(revisit, c, 1), null, 'a new visit from b clears the forward files');
});

test('a back or forward press always changes the file, so a pane showing the file it left skips to the next one', () => {
  const a = { scope: 's', path: 'a.go', line: 1 };
  const b = { scope: 's', path: 'b.go', line: 2 };
  // The user went from a to b; a pane that shows b asks for back: b is the file it shows, so the target is a.
  const back = historyMove({ back: [a, b], forward: [] }, b, -1);
  assert.deepEqual(back.target, a);
  assert.deepEqual(back.history, { back: [], forward: [b] }, 'the file the pane shows goes forward, once');
  assert.equal(historyMove({ back: [b], forward: [] }, b, -1), null, 'nothing else to go back to');
  // From a, with c and then b ahead (b is the nearest): forward goes to b, and c stays ahead of it.
  const c = { scope: 's', path: 'c.go', line: 3 };
  const forward = historyMove({ back: [], forward: [c, b] }, a, 1);
  assert.deepEqual(forward.target, b);
  assert.deepEqual(forward.history, { back: [a], forward: [c] });
});

test('history keeps a bounded number of files', () => {
  let history = emptyHistory();
  for (let i = 0; i < 80; i++) history = historyVisit(history, { scope: 's', path: `f${i}.go`, line: 1 });
  assert.equal(history.back.length, 50);
  assert.equal(history.back.at(-1).path, 'f79.go');
});

test('arrow keys move through a list, and it wraps at its ends; other keys do nothing', () => {
  assert.equal(listStep('ArrowDown', 0, 3), 1);
  assert.equal(listStep('ArrowDown', 2, 3), 0, 'wraps to the first');
  assert.equal(listStep('ArrowUp', 0, 3), 2, 'wraps to the last');
  assert.equal(listStep('Home', 2, 3), 0);
  assert.equal(listStep('End', 0, 3), 2);
  assert.equal(listStep('ArrowDown', 0, 0), null, 'an empty list has no step');
  assert.equal(listStep('a', 0, 3), null);
});

test('a touch that moves beyond the slop is a scroll, not a long press', () => {
  assert.equal(movedBeyond(3, 4, 8), false);
  assert.equal(movedBeyond(9, 0, 8), true);
  assert.equal(movedBeyond(0, -9, 8), true);
});

test('file paths are encoded segment by segment like the server does, and names are the last segment', () => {
  assert.equal(encodePath('a b/ç.go'), 'a%20b/%C3%A7.go');
  assert.equal(encodePath("dir/it's!(x)*.txt"), 'dir/it%27s%21%28x%29%2A.txt');
  assert.equal(basename('internal/app/app.go'), 'app.go');
  assert.equal(basename('README'), 'README');
});

test('a file of a task opens in its panel with the key and url the panel uses for it', () => {
  const detail = taskTarget({ taskId: 't1', scope: 'task:t1', path: 'internal/app.go', line: 7 });
  assert.equal(detail.taskId, 't1');
  assert.equal(detail.key, 'task:t1:internal/app.go');
  assert.equal(detail.url, '/tasks/t1/file?scope=t1&path=internal%2Fapp.go', 'the editor of the file, as the chat links open it');
  assert.equal(detail.title, 'app.go');
  assert.equal(detail.line, 7);
  assert.equal(taskTarget({ taskId: 't1', scope: 'task:t1', path: 'a.go', line: 0 }).line, null, 'no line is not a line');
});

test('a file of a workspace opens at its page, with its line', () => {
  assert.deepEqual(workspaceTarget({ workspaceId: 'w1', path: 'a b.go', line: 3 }), {
    url: '/workspaces/w1/files/a%20b.go',
    title: 'a b.go',
    line: 3,
  });
});

// ----- follow-ups of T4 (odd/tasks/code-navigation.md, review follow-ups a, b, c) ---------------------------------------------

test('a late answer is dropped once its popover is dismissed or replaced (follow-up a)', () => {
  const session = navigationSession();
  const first = session.open();
  assert.equal(session.isCurrent(first), true, 'the popover of the request is current');
  session.close();
  assert.equal(session.isCurrent(first), false, 'dismissed: its answer must not act');
  const second = session.open();
  const replaced = session.open();
  assert.equal(session.isCurrent(second), false, 'replaced by another popover (a long press, a message): the older answer is late');
  assert.equal(session.isCurrent(replaced), true);
});

test('a pending line applies once, to its own file, and never after it expires or is replaced (follow-up b)', () => {
  const pending = createPendingLine({ timeoutMs: 10000 });
  const target = { scope: 'ws', path: 'a.go', line: 4 };
  pending.set(target, 1000);
  assert.equal(pending.take('ws', 'b.go', 2000), null, 'another file does not take it');
  assert.equal(pending.take('ws', 'a.go', 2000), 4, 'its file takes it');
  assert.equal(pending.take('ws', 'a.go', 2500), null, 'it applies once: a later swap does not move the caret');

  pending.set(target, 1000);
  assert.equal(pending.take('ws', 'a.go', 11000), null, 'expired at the timeout');

  pending.set(target, 1000);
  pending.set({ scope: 'ws', path: 'c.go', line: 9 }, 1500);
  assert.equal(pending.take('ws', 'a.go', 1600), null, 'a newer navigation replaces the older line');
  assert.equal(pending.take('ws', 'c.go', 1600), 9);

  pending.set(target, 1000);
  pending.drop();
  assert.equal(pending.take('ws', 'a.go', 1100), null, 'a failed open drops it');
});

test('an import is sent with its line only when the draft is the saved file; a dirty draft asks to save first (follow-up c)', () => {
  assert.deepEqual(importRequest({ dirty: false, line: 6 }), { kind: 'send', line: 6 });
  assert.deepEqual(importRequest({ dirty: true, line: 6 }), { kind: 'save' }, 'the line of the unsaved text is never sent');
});

test('a pending file is read without taking it, and expires like the pending line (T5: a file for a panel that is not open yet)', () => {
  const pending = createPendingLine({ timeoutMs: 10000 });
  assert.equal(pending.current(1000), null);
  pending.set({ scope: 'task:t1', path: 'a.go', line: 0 }, 1000);
  assert.deepEqual(pending.current(2000), { scope: 'task:t1', path: 'a.go', line: 0 });
  assert.deepEqual(pending.current(2000), { scope: 'task:t1', path: 'a.go', line: 0 }, 'reading does not take it');
  assert.equal(pending.current(11000), null, 'expired at the timeout');
  pending.set({ scope: 'task:t1', path: 'a.go', line: 0 }, 1000);
  pending.drop();
  assert.equal(pending.current(1100), null, 'dropped');
});

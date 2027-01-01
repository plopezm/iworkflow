// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { openFileLink, openInPanel, fileLinkURL, hasFilePanel, openPathURL, previewImageURL, showImage, onClick, OPEN_PATH_ERROR_CLASS } from './file_links.js';
import { OPEN_FILE_EVENT } from './task_files_panel.js';

function fakeLink(path, taskId) {
  const classes = new Set();
  const attrs = new Map([['data-file-path', path]]);
  return {
    classList: { add: (c) => classes.add(c), remove: (c) => classes.delete(c), has: (c) => classes.has(c) },
    getAttribute: (n) => attrs.get(n) ?? null,
    setAttribute: (n, v) => attrs.set(n, v),
    removeAttribute: (n) => attrs.delete(n),
    closest: (selector) => (selector === '[data-task-id]' && taskId ? { dataset: { taskId } } : null),
    attrs,
  };
}

test('the endpoint names the task', () => {
  assert.equal(openPathURL('a b'), '/tasks/a%20b/open-path');
});

test('a click posts the path of the link to the task', async () => {
  const link = fakeLink('src/main.go:12', 't1');
  let call;
  const ok = await openFileLink(link, async (url, init) => { call = { url, init }; return { ok: true }; });
  assert.equal(ok, true);
  assert.equal(call.url, '/tasks/t1/open-path');
  assert.equal(call.init.method, 'POST');
  assert.equal(new URLSearchParams(call.init.body).get('path'), 'src/main.go:12');
});

// A page with the file panel of a task: its events are recorded, and the panels are found by their task.
function panelDocument(...taskIds) {
  const events = [];
  const panels = taskIds.map((taskId) => ({ dataset: { taskId } }));
  return {
    events,
    querySelectorAll: (selector) => (selector === '[data-task-files]' ? panels : []),
    dispatchEvent: (event) => {
      events.push(event);
      return true;
    },
  };
}

const TARGET = { key: 'task:t1:src/main.go', title: 'main.go', url: '/tasks/t1/file?path=src%2Fmain.go&scope=t1', line: 12 };

test('the file link URL names the task and encodes the path', () => {
  assert.equal(fileLinkURL('t 1', 'src/a b.go:3'), '/tasks/t%201/file-link?path=src%2Fa%20b.go%3A3');
});

test('a page holds the file panel of its task only', () => {
  assert.equal(hasFilePanel('t1', panelDocument('t1')), true);
  assert.equal(hasFilePanel('t2', panelDocument('t1')), false);
  assert.equal(hasFilePanel('t1', { querySelectorAll: () => [] }), false);
  assert.equal(hasFilePanel('t1', undefined), false);
});

test('a path the panel can show opens in the panel at its line, without the system opener', async () => {
  const doc = panelDocument('t1');
  const link = fakeLink('src/main.go:12', 't1');
  const calls = [];
  const ok = await openFileLink(link, async (url) => {
    calls.push(url);
    return { ok: true, status: 200, json: async () => TARGET };
  }, doc);
  assert.equal(ok, true);
  assert.deepEqual(calls, ['/tasks/t1/file-link?path=src%2Fmain.go%3A12']);
  assert.equal(doc.events.length, 1);
  assert.equal(doc.events[0].type, OPEN_FILE_EVENT);
  assert.deepEqual(doc.events[0].detail, { taskId: 't1', ...TARGET });
});

test('a path the panel cannot show keeps the system opener', async () => {
  const doc = panelDocument('t1');
  const link = fakeLink('/etc/hostname', 't1');
  const calls = [];
  const ok = await openFileLink(link, async (url) => {
    calls.push(url);
    return calls.length === 1 ? { ok: false, status: 404 } : { ok: true, status: 204 };
  }, doc);
  assert.equal(ok, true);
  assert.deepEqual(calls, ['/tasks/t1/file-link?path=%2Fetc%2Fhostname', '/tasks/t1/open-path']);
  assert.equal(doc.events.length, 0);
});

test('a malformed panel target keeps the system opener and never dispatches', async () => {
  const doc = panelDocument('t1');
  const link = fakeLink('src/main.go', 't1');
  const calls = [];
  await openFileLink(link, async (url) => {
    calls.push(url);
    if (calls.length === 1) return { ok: true, status: 200, json: async () => ({ title: 'x' }) };
    return { ok: true, status: 204 };
  }, doc);
  assert.equal(doc.events.length, 0);
  assert.equal(calls[1], '/tasks/t1/open-path');
});

test('a page without the file panel of the task never asks the panel', async () => {
  const calls = [];
  await openFileLink(fakeLink('src/main.go', 't1'), async (url) => {
    calls.push(url);
    return { ok: true, status: 204 };
  }, panelDocument('t2'));
  assert.deepEqual(calls, ['/tasks/t1/open-path']);
});

test('a failing panel request falls back to the system opener', async () => {
  const calls = [];
  const ok = await openFileLink(fakeLink('src/main.go', 't1'), async (url) => {
    calls.push(url);
    if (calls.length === 1) throw new Error('offline');
    return { ok: true, status: 204 };
  }, panelDocument('t1'));
  assert.equal(ok, true);
  assert.equal(calls[1], '/tasks/t1/open-path');
});

test('openInPanel reports false without asking when the page has no panel of the task', async () => {
  let called = false;
  const ok = await openInPanel('t1', 'a.go', async () => { called = true; return { ok: true }; }, panelDocument());
  assert.equal(ok, false);
  assert.equal(called, false);
});

test('a refused path marks the link with the reason', async () => {
  const link = fakeLink('/tmp/x.sh', 't1');
  const ok = await openFileLink(link, async () => ({ ok: false, text: async () => ' blocked \n' }));
  assert.equal(ok, false);
  assert.equal(link.classList.has(OPEN_PATH_ERROR_CLASS), true);
  assert.equal(link.attrs.get('title'), 'blocked');
});

test('a link outside a task does nothing', async () => {
  let called = false;
  const ok = await openFileLink(fakeLink('/a/b.go', null), async () => { called = true; return { ok: true }; });
  assert.equal(ok, false);
  assert.equal(called, false);
});

test('onClick keeps the browser on the page for a file link only', () => {
  let prevented = false;
  const link = fakeLink('/a/b.go', null);
  onClick({ target: { closest: () => link }, preventDefault: () => { prevented = true; } });
  assert.equal(prevented, true);
  prevented = false;
  onClick({ target: { closest: () => null }, preventDefault: () => { prevented = true; } });
  assert.equal(prevented, false);
});

function fakeDocument() {
  const img = { src: '', alt: '', hasAttribute: () => false, setAttribute() {}, removeAttribute() {} };
  const panel = { focus() {} };
  const modal = {
    style: {},
    querySelector: (s) => (s === '[data-chat-image]' ? img : s === '[data-modal-panel]' ? panel : null),
  };
  return { img, modal, querySelector: (s) => (s === '[data-chat-image-modal]' ? modal : null) };
}

test('the preview endpoint names the task and encodes the path', () => {
  assert.equal(previewImageURL('t 1', '/tmp/a b.png'), '/tasks/t%201/preview-image?path=%2Ftmp%2Fa%20b.png');
});

test('showImage fills and opens the lightbox of the page', () => {
  const doc = fakeDocument();
  assert.equal(showImage('t1', '/tmp/a.png', doc), true);
  assert.equal(doc.img.src, '/tasks/t1/preview-image?path=%2Ftmp%2Fa.png');
  assert.equal(doc.modal.style.display, 'flex');
  assert.equal(showImage('t1', '/tmp/a.png', { querySelector: () => null }), false);
});

test('an image link opens the lightbox and does not open the system viewer', async () => {
  const doc = fakeDocument();
  const previous = globalThis.document;
  globalThis.document = doc;
  try {
    const link = fakeLink('/tmp/shots/1-tree.PNG', 't1');
    let posted = false;
    const ok = await openFileLink(link, async () => { posted = true; return { ok: true }; });
    assert.equal(ok, true);
    assert.equal(posted, false);
    assert.equal(doc.modal.style.display, 'flex');
  } finally {
    globalThis.document = previous;
  }
});

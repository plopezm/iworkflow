// Run with: node --test end2end/terminal_resize_test.mjs
// A hidden tab must not resize the PTY (the shell would redraw its prompt), and a resize that
// does not change the size must not be sent twice.
import test from 'node:test';
import assert from 'node:assert/strict';

globalThis.window = globalThis;
globalThis.getComputedStyle = () => ({ getPropertyValue: () => '' });
globalThis.location = { protocol: 'http:', host: 'localhost' };
globalThis.document = {
  hidden: false,
  documentElement: {},
  addEventListener() {},
  removeEventListener() {},
};
globalThis.window.addEventListener = () => {};
globalThis.window.removeEventListener = () => {};
globalThis.window.innerWidth = 1280;
globalThis.requestAnimationFrame = (cb) => setTimeout(cb, 0);
globalThis.cancelAnimationFrame = (id) => clearTimeout(id);
globalThis.ResizeObserver = class { observe() {} disconnect() {} };
globalThis.MutationObserver = class { observe() {} disconnect() {} };

const sockets = [];
class FakeSocket {
  static OPEN = 1;
  constructor(url) {
    this.url = url;
    this.readyState = FakeSocket.OPEN;
    this.sent = [];
    sockets.push(this);
  }
  send(data) { this.sent.push(data); }
  close() {}
}
globalThis.WebSocket = FakeSocket;

let container;
class FakeTerminal {
  constructor() {
    this.cols = 80;
    this.rows = 24;
    this.options = {};
    this.buffer = { active: { type: 'normal' } };
    this.resizeListeners = [];
  }
  loadAddon(addon) { addon.term = this; }
  open() { this.element = {}; }
  attachCustomKeyEventHandler() {}
  attachCustomWheelEventHandler() {}
  onData() { return { dispose() {} }; }
  onResize(cb) {
    this.resizeListeners.push(cb);
    return { dispose() {} };
  }
  refresh() {}
  focus() {}
  write() {}
  reset() {}
  dispose() {}
}
globalThis.Terminal = FakeTerminal;
globalThis.FitAddon = {
  FitAddon: class {
    fit() {
      const term = this.term;
      const cols = Math.floor(container.clientWidth / 10);
      const rows = Math.floor(container.clientHeight / 20);
      if (cols === term.cols && rows === term.rows) return;
      term.cols = cols;
      term.rows = rows;
      term.resizeListeners.forEach((cb) => cb());
    }
  },
};

await import('../web/static/terminal.js');

function mount(width, height) {
  sockets.length = 0;
  container = {
    clientWidth: width,
    clientHeight: height,
    addEventListener() {},
    removeEventListener() {},
    style: {},
    querySelector: () => null,
  };
  const handle = window.iwfTerminal.open(container, 'session-1');
  const socket = sockets[0];
  return { handle, socket, resizes: () => socket.sent.map((m) => JSON.parse(m)) };
}

const tick = () => new Promise((resolve) => setTimeout(resolve, 20));

test('a hidden tab (zero-size container) sends no resize', async () => {
  const { handle, socket, resizes } = mount(800, 480);
  await tick();
  const before = socket.sent.length;
  container.clientWidth = 0;
  container.clientHeight = 0;
  handle.term.resizeListeners.forEach((cb) => cb());
  await tick();
  assert.equal(socket.sent.length, before);
  assert.ok(resizes().every((m) => m.cols > 0 && m.rows > 0));
  window.iwfTerminal.close(handle);
});

test('showing the tab again with the same size sends no resize', async () => {
  const { handle, socket } = mount(800, 480);
  await tick();
  const before = socket.sent.length;
  container.clientWidth = 0;
  container.clientHeight = 0;
  handle.term.resizeListeners.forEach((cb) => cb());
  container.clientWidth = 800;
  container.clientHeight = 480;
  handle.term.resizeListeners.forEach((cb) => cb());
  await tick();
  assert.equal(socket.sent.length, before);
  window.iwfTerminal.close(handle);
});

test('a real size change sends exactly one resize with the new size', async () => {
  const { handle, socket, resizes } = mount(800, 480);
  await tick();
  const before = socket.sent.length;
  container.clientWidth = 1000;
  container.clientHeight = 600;
  handle.term.cols = 100;
  handle.term.rows = 30;
  handle.term.resizeListeners.forEach((cb) => cb());
  handle.term.resizeListeners.forEach((cb) => cb());
  await tick();
  assert.equal(socket.sent.length, before + 1);
  assert.deepEqual(resizes().at(-1), { type: 'resize', cols: 100, rows: 30 });
  window.iwfTerminal.close(handle);
});

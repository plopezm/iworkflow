// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';

function fakeElement({ id, isConnected = true, hidden = false, scrollHeight = 1000, clientHeight = 400, scrollTop = 600 } = {}) {
  const listeners = {};
  const dataset = {};
  const classList = {
    contains: (cls) => (cls === 'hidden' ? hidden : false),
  };
  const el = {
    id,
    isConnected,
    dataset,
    classList,
    scrollHeight,
    clientHeight,
    scrollTop,
    parentElement: null,
    firstElementChild: null,
    offsetWidth: hidden ? 0 : 400,
    offsetHeight: hidden ? 0 : 300,
    addEventListener: (type, fn) => { listeners[type] = fn; },
    emit: (type) => listeners[type]?.(),
    closest: (sel) => {
      if (sel === '[data-dock-pane]') {
        return { classList };
      }
      return null;
    },
  };
  return el;
}

// Global DOM mock for Node tests
globalThis.requestAnimationFrame = (fn) => fn();
globalThis.MutationObserver = class { observe() {} };

const mod = await import('./transcript.js');

test('isElementVisible returns false for hidden dock panes', () => {
  const hiddenScroller = fakeElement({ id: 'scroll-1', hidden: true });
  assert.equal(mod.isElementVisible(hiddenScroller), false);

  const visibleScroller = fakeElement({ id: 'scroll-2', hidden: false });
  assert.equal(mod.isElementVisible(visibleScroller), true);
});

test('checkVisibility resets to bottom on transition to visible', () => {
  const scroller = fakeElement({ id: 'task-scroll-vis', hidden: false, scrollTop: 0, scrollHeight: 2000, clientHeight: 500 });
  scroller.parentElement = { dataset: {} };
  globalThis.document = { getElementById: (id) => (id === scroller.id ? scroller : null) };

  // First time entering / becoming visible
  mod.checkVisibility(scroller);
  assert.equal(scroller.scrollTop, scroller.scrollHeight, 'should jump to bottom on entering');
  assert.equal(scroller.__iwfStuck, true, 'should be marked stuck');

  // User scrolls up
  scroller.scrollTop = 200;
  scroller.emit('scroll');
  assert.equal(scroller.__iwfStuck, false);

  // Calling checkVisibility while already visible does not reset scroll
  mod.checkVisibility(scroller);
  assert.equal(scroller.scrollTop, 200, 'stay where user scrolled while remaining visible');

  // Pane becomes hidden (user leaves tab)
  scroller.classList.contains = (c) => c === 'hidden';
  scroller.offsetWidth = 0;
  mod.checkVisibility(scroller);

  // Pane becomes visible again (user enters tab again)
  scroller.classList.contains = () => false;
  scroller.offsetWidth = 400;
  mod.checkVisibility(scroller);
  assert.equal(scroller.scrollTop, scroller.scrollHeight, 'must go back to bottom when entering again');
});

test('keepDetailsOpen vetoes the open attribute of a details inside a transcript or a subagent log only', () => {
  const inTranscript = { tagName: 'DETAILS', closest: (sel) => (sel.includes('[data-follow-bottom]') ? {} : null) };
  const inSubagentLog = { tagName: 'DETAILS', closest: (sel) => (sel.includes('[data-keep-details]') ? {} : null) };
  assert.equal(mod.keepDetailsOpen('open', inSubagentLog), false);
  const elsewhere = { tagName: 'DETAILS', closest: () => null };
  assert.equal(mod.keepDetailsOpen('open', inTranscript), false);
  assert.equal(mod.keepDetailsOpen('open', elsewhere), undefined);
  assert.equal(mod.keepDetailsOpen('class', inTranscript), undefined);
});

function fakeBody(ids) {
  const items = ids.map((id) => {
    const msg = { classes: new Set(), listeners: {}, classList: { add(c) { msg.classes.add(c); }, remove(c) { msg.classes.delete(c); } }, addEventListener(type, fn) { msg.listeners[type] = fn; } };
    return { id, msg, querySelectorAll: () => [msg] };
  });
  return { items, querySelectorAll: () => items };
}

test('markNewBubbles records the first mount silently and animates only ids that appear later', () => {
  const body = fakeBody(['a', 'b']);
  mod.markNewBubbles(body);
  assert.ok(body.items.every((i) => i.msg.classes.size === 0), 'history of a freshly mounted transcript does not animate');
  mod.markNewBubbles(body);
  assert.ok(body.items.every((i) => i.msg.classes.size === 0), 'an unchanged refresh adds nothing');
  const next = fakeBody(['a', 'b', 'c']);
  body.querySelectorAll = () => next.items;
  mod.markNewBubbles(body);
  assert.equal(next.items[0].msg.classes.size, 0);
  assert.ok(next.items[2].msg.classes.has('msg-enter'), 'the new bubble animates');
});

test('markNewBubbles animates the first message of an empty transcript and ignores items without id', () => {
  const body = fakeBody([]);
  mod.markNewBubbles(body);
  const next = fakeBody(['a', '']);
  body.querySelectorAll = () => next.items;
  mod.markNewBubbles(body);
  assert.ok(next.items[0].msg.classes.has('msg-enter'));
  assert.equal(next.items[1].msg.classes.size, 0);
});

test('keepBubbleEnter restores msg-enter after a morph rewrites the class of a bubble still animating', async () => {
  const body = fakeBody([]);
  mod.markNewBubbles(body);
  const next = fakeBody(['a']);
  body.querySelectorAll = () => next.items;
  mod.markNewBubbles(body);
  const msg = next.items[0].msg;
  msg.classes.delete('msg-enter');
  assert.equal(mod.keepBubbleEnter('class', msg), undefined, 'never vetoes the update');
  await Promise.resolve();
  assert.ok(msg.classes.has('msg-enter'));
  msg.listeners.animationend({ target: {} });
  assert.ok(msg.classes.has('msg-enter'), 'a child animation ending does not end the bubble animation');
  msg.listeners.animationend({ target: msg });
  assert.ok(!msg.classes.has('msg-enter'), 'the class is removed when the bubble animation ends, so it cannot replay');
  msg.classes.delete('msg-enter');
  mod.keepBubbleEnter('class', msg);
  await Promise.resolve();
  assert.ok(!msg.classes.has('msg-enter'), 'after the animation ended the class is left alone');
});

test('a cancelled entrance (pane hidden mid-animation) also drops msg-enter, so it cannot replay when shown again', () => {
  const body = fakeBody([]);
  mod.markNewBubbles(body);
  const next = fakeBody(['a']);
  body.querySelectorAll = () => next.items;
  mod.markNewBubbles(body);
  const msg = next.items[0].msg;
  assert.ok(msg.classes.has('msg-enter'));
  msg.listeners.animationcancel({ target: msg });
  assert.ok(!msg.classes.has('msg-enter'));
});

test('timeLabel always shows the day, and the year when it is not this one', () => {
  const now = new Date(2026, 11, 25, 12, 0);
  assert.equal(mod.timeLabel(new Date(2026, 11, 25, 9, 5), now, 'es'), '25 dic · 09:05');
  assert.equal(mod.timeLabel(new Date(2026, 11, 24, 19, 52), now, 'es'), '24 dic · 19:52');
  assert.equal(mod.timeLabel(new Date(2025, 11, 24, 19, 52), now, 'es'), '24 dic 2025 · 19:52');
});

test('localizeTimes rewrites every posit under the root', () => {
  const posit = { dateTime: new Date().toISOString(), textContent: '', title: '' };
  mod.localizeTimes({ querySelectorAll: (sel) => (sel === 'time.posit' ? [posit] : []) });
  assert.match(posit.textContent, / · \d{2}:\d{2}$/);
  assert.notEqual(posit.title, '');
});

test('keepTypedAnswer keeps typed text only while its own dialog is asked', () => {
  let request = '/dialogs/d1/answer';
  const field = { closest: () => ({ getAttribute: () => request }) };
  assert.equal(mod.keepTypedAnswer('value', field), undefined);
  mod.rememberTypedAnswer({ target: field });
  assert.equal(mod.keepTypedAnswer('value', field), false);
  assert.equal(mod.keepTypedAnswer('class', field), undefined);
  request = '/dialogs/d2/answer';
  assert.equal(mod.keepTypedAnswer('value', field), undefined);
});

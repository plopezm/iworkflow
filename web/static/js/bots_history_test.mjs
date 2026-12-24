// Tests of the bots history header, under plain Node (bots_history.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { HISTORY_HEADER, botOfPath, historyIsOpen, installBotsHistory } from './bots_history.js';

// fakeDoc is a page with a body that records its listeners. openBots lists the bots whose history section is on the page.
function fakeDoc(openBots = []) {
  const listeners = {};
  const open = new Set(openBots);
  return {
    listeners,
    querySelector: (selector) => {
      const match = /^\[data-bot-changes\]\[id="bot-changes-([^"]+)"\]$/.exec(selector);
      return match && open.has(match[1]) ? {} : null;
    },
    body: { addEventListener: (name, fn) => { (listeners[name] ||= []).push(fn); } },
  };
}

// send runs the installed listeners on a request to path and returns the headers it ends with.
function send(doc, path) {
  const event = { detail: { path, headers: {} } };
  doc.listeners['htmx:configRequest'].forEach((fn) => fn(event));
  return event.detail.headers;
}

test('the bot of a request is the one named in its path', () => {
  assert.equal(botOfPath('/bots/bot/b1/memory/save'), 'b1');
  assert.equal(botOfPath('/bots/bot/a%20b/skills/save'), 'a b');
  assert.equal(botOfPath('/bots/providers/save'), '');
  assert.equal(botOfPath(undefined), '');
});

test("a bot's history counts as open only while its own section is on the page", () => {
  assert.equal(historyIsOpen(fakeDoc(['b1']), 'b1'), true);
  assert.equal(historyIsOpen(fakeDoc(['b1']), 'b2'), false, "another bot's history does not count");
  assert.equal(historyIsOpen(fakeDoc([]), 'b1'), false);
  assert.equal(historyIsOpen(undefined, 'b1'), false);
});

test('the header carries the bot of the request, and only while that bot has its history open', () => {
  const doc = fakeDoc(['b1']);
  assert.equal(installBotsHistory(doc), true);
  assert.equal(send(doc, '/bots/bot/b1/memory/save')[HISTORY_HEADER], 'b1');
});

test("another bot's open history does not get the header: its refresh would have no target", () => {
  const doc = fakeDoc(['b1']);
  installBotsHistory(doc);
  assert.equal(HISTORY_HEADER in send(doc, '/bots/bot/b2/memory/save'), false);
});

test('a request that names no bot gets no header', () => {
  const doc = fakeDoc(['b1']);
  installBotsHistory(doc);
  assert.equal(HISTORY_HEADER in send(doc, '/bots/providers/save'), false);
});

test('nothing is installed on a page without a body', () => {
  assert.equal(installBotsHistory({}), false);
});

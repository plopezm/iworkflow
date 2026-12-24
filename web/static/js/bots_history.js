// The change history of a bot refreshes out of band after a memory or skill change, so the answer carries it only where the
// page has that bot's history open. An out-of-band element with no target makes htmx log an error. Each request names its bot
// in its path (/bots/bot/<id>/...); the page sends the header X-Bots-History-Open with that bot's id, and only while that bot's
// history section is on the page. The server refreshes the history only when the header names the bot it changes.

export const HISTORY_HEADER = 'X-Bots-History-Open';

// botOfPath returns the bot a request path names, or '' when it names none.
export function botOfPath(path) {
  const match = /^\/bots\/bot\/([^/]+)\//.exec(path || '');
  return match ? decodeURIComponent(match[1]) : '';
}

// historyIsOpen reports whether the change history of the bot is on the page.
export function historyIsOpen(doc, botId) {
  if (!botId) return false;
  return Boolean(doc?.querySelector?.(`[data-bot-changes][id="bot-changes-${botId}"]`));
}

// installBotsHistory sends the header with the htmx requests of a bot whose history is open. It does nothing on a page without
// a body.
export function installBotsHistory(doc = globalThis.document) {
  if (!doc?.body) return false;
  doc.body.addEventListener('htmx:configRequest', (event) => {
    const botId = botOfPath(event.detail?.path);
    if (event.detail?.headers && historyIsOpen(doc, botId)) event.detail.headers[HISTORY_HEADER] = botId;
  });
  return true;
}

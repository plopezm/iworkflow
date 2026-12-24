// The change history of a bot refreshes out of band after a memory or skill change, so the answer carries it only where the
// page has it open. An out-of-band element with no target makes htmx log an error, so the page says in its requests whether
// its history is on the screen: the header X-Bots-History-Open is sent only while a history section is on the page. The
// server refreshes the history only for that header (see the bots module).

export const HISTORY_HEADER = 'X-Bots-History-Open';
export const HISTORY_SELECTOR = '[data-bot-changes]';

// historyIsOpen reports whether a change history is on the page.
export function historyIsOpen(doc) {
  return Boolean(doc?.querySelector?.(HISTORY_SELECTOR));
}

// installBotsHistory sends the header with every htmx request made while the history is open. It does nothing on a page
// without a body.
export function installBotsHistory(doc = globalThis.document) {
  if (!doc?.body) return false;
  doc.body.addEventListener('htmx:configRequest', (event) => {
    if (historyIsOpen(doc) && event.detail?.headers) event.detail.headers[HISTORY_HEADER] = '1';
  });
  return true;
}

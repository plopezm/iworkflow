// Keeps the text typed in a file editor when its poll answers late. The editor polls the server every two seconds
// (task_file_editor.templ), and a reply may replace the whole form, textarea included, with the file as it is on disk.
// A reply to a poll sent before the user typed more would overwrite that text. So the text the poll carried is recorded
// when the request leaves, and a reply is refused when the textarea no longer holds it. The next poll, sent after the
// typing, applies its reply as usual. Only the polls marked data-poll-guard are touched.

const GUARD = '[data-poll-guard]';
const TEXTAREA = 'textarea[name="content"]';

// shouldApplyPollReply is true when the text the poll sent is still the text of the editor.
export function shouldApplyPollReply(sentValue, currentValue) {
  return sentValue === currentValue;
}

function isGuarded(element) {
  return element?.hasAttribute?.('data-poll-guard') === true;
}

function textareaOf(element) {
  return element.closest?.('form')?.querySelector?.(TEXTAREA) ?? null;
}

// installPollGuard listens to the htmx events of target (the document by default). It is safe to call once per page.
export function installPollGuard(target = globalThis.document) {
  const sent = new WeakMap();
  target.addEventListener('htmx:beforeRequest', (event) => {
    const element = event.detail?.elt;
    if (!isGuarded(element)) return;
    const area = textareaOf(element);
    if (area) sent.set(element, area.value);
  });
  // htmx fires beforeSwap on the swap target, so the polling element is in requestConfig.elt, not detail.elt.
  target.addEventListener('htmx:beforeSwap', (event) => {
    const element = event.detail?.requestConfig?.elt;
    if (!isGuarded(element) || !sent.has(element)) return;
    const area = textareaOf(element);
    if (!area) return;
    if (!shouldApplyPollReply(sent.get(element), area.value)) event.detail.shouldSwap = false;
  });
}

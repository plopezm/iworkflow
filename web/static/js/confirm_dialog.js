import { isBackdropClick } from './backdrop_click.js';
// Replaces the browser's window.confirm for every hx-confirm: the native dialog is drawn by the browser, so on mobile
// it shows as a sheet anchored to the bottom and differs from the desktop one. This one is the same centred dialog on
// every screen. The button texts come from the body (data-confirm-ok, data-confirm-cancel), already translated.

// bodyAttr reads a button text from the body. The fallbacks only show when the server did not render them, which a
// translated page never does.
function bodyAttr(root, name, fallback) {
  const value = root.body && root.body.getAttribute ? root.body.getAttribute(name) : null;
  return value || fallback;
}

// confirmInDialog shows a modal dialog with the question and resolves to true when the user confirms, false when they
// cancel (Cancel button, Escape or a click on the backdrop).
export function confirmInDialog(question, root = document) {
  return new Promise((resolve) => {
    const dialog = root.createElement('dialog');
    dialog.className = 'm-auto w-[min(100%,24rem)] rounded-2xl border border-border/60 bg-surface p-0 text-fg shadow-2xl backdrop:bg-black/60 backdrop:backdrop-blur-sm';
    dialog.setAttribute('data-confirm-dialog', '');
    const form = root.createElement('form');
    form.method = 'dialog';
    form.className = 'stack gap-4 p-5';
    const message = root.createElement('p');
    message.className = 'text-sm text-fg';
    message.textContent = question;
    const buttons = root.createElement('div');
    buttons.className = 'row justify-end gap-2';
    const cancel = root.createElement('button');
    cancel.type = 'button';
    cancel.className = 'btn-ghost';
    cancel.setAttribute('data-confirm-action', 'cancel');
    cancel.textContent = bodyAttr(root, 'data-confirm-cancel', 'Cancel');
    const ok = root.createElement('button');
    ok.type = 'submit';
    ok.className = 'btn-primary';
    ok.setAttribute('data-confirm-action', 'ok');
    ok.textContent = bodyAttr(root, 'data-confirm-ok', 'Confirm');
    buttons.append(cancel, ok);
    form.append(message, buttons);
    dialog.append(form);

    let confirmed = false;
    form.addEventListener('submit', () => { confirmed = true; });
    cancel.addEventListener('click', () => dialog.close());
    dialog.addEventListener('click', (event) => { if (isBackdropClick(event, dialog)) dialog.close(); });
    dialog.addEventListener('close', () => {
      dialog.remove();
      resolve(confirmed);
    });
    root.body.append(dialog);
    dialog.showModal();
    ok.focus();
  });
}

export function setupConfirmDialog(root = document, ask = confirmInDialog) {
  if (!root.body) return;
  // htmx fires htmx:confirm before it asks anything; detail.question carries the hx-confirm text.
  root.body.addEventListener('htmx:confirm', (event) => {
    const question = event.detail.question;
    if (!question) return;
    event.preventDefault();
    ask(question, root).then((confirmed) => {
      if (confirmed) event.detail.issueRequest(true);
    }).catch((error) => {
      // Fail closed: a confirmation that could not be asked never sends the request.
      console.error('confirm dialog failed', error);
    });
  });
}

if (typeof document !== 'undefined') setupConfirmDialog(document);

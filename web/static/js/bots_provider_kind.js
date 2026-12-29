// The editor of a provider shows the credential, base URL and key fields only for the kinds that take them. A subscription
// kind (claude-code, codex) signs in through its CLI, so its fieldset is hidden; the fields stay in the form and are still
// submitted: the server ignores a key or base URL they hold for that kind, and refuses a stored token they still name. The server renders the chosen kind already; this moves the
// fieldset when the select changes.

// kindIsSubscription says the kind signs in through a CLI.
export function kindIsSubscription(kind) {
  return kind === 'claude-code' || kind === 'codex';
}

// applyProviderKind hides the API fields of the editor for a subscription kind, and shows them otherwise. The values are
// never touched. A missing fieldset is left alone.
export function applyProviderKind(form, kind) {
  const api = form.querySelector('[data-provider-api]');
  if (api) api.hidden = kindIsSubscription(kind);
}

// installProviderKind applies the kind again whenever the select of a provider editor changes. The change event bubbles, so one
// listener on the document serves every editor, including the ones an answer renders later.
export function installProviderKind(doc = globalThis.document) {
  if (!doc?.addEventListener) return false;
  doc.addEventListener('change', (event) => {
    const select = event.target;
    if (!select?.matches?.('[data-provider-form] select[name="kind"]')) return;
    const form = select.closest('[data-provider-form]');
    if (form) applyProviderKind(form, select.value);
  });
  return true;
}

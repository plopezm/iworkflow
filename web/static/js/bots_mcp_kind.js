// The editor of an MCP server shows only the fields of the kind chosen: a remote server's URL and token, or a local server's
// command and its confirmation. The other kind's fields are hidden, never removed, so what was typed still goes with the form.
// The server renders the chosen kind already; this moves the visible fields when the select changes.

// kindShowsRemote says the remote fields show for a kind. An empty or unknown kind is remote, the first option of the select.
export function kindShowsRemote(kind) {
  return kind !== 'local';
}

// kindShowsLocal says the local fields show for a kind.
export function kindShowsLocal(kind) {
  return kind === 'local';
}

// applyMcpKind hides the fields of the kind that is not chosen, in the editor form. A missing fieldset is left alone.
export function applyMcpKind(form, kind) {
  const remote = form.querySelector('[data-mcp-remote]');
  const local = form.querySelector('[data-mcp-local]');
  if (remote) remote.hidden = !kindShowsRemote(kind);
  if (local) local.hidden = !kindShowsLocal(kind);
}

// installMcpKind applies the kind again whenever the select of an MCP editor changes. The change event bubbles, so one listener
// on the document serves every editor, including the ones an answer renders later.
export function installMcpKind(doc = globalThis.document) {
  if (!doc?.addEventListener) return false;
  doc.addEventListener('change', (event) => {
    const select = event.target;
    if (!select?.matches?.('[data-mcp-editor] select[name="kind"]')) return;
    const form = select.closest('[data-mcp-editor]');
    if (form) applyMcpKind(form, select.value);
  });
  return true;
}

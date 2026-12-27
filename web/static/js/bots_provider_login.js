// The session fragment of a subscription provider refreshes itself while its sign-in runs. A refresh morphs the whole fragment,
// and the code field is part of it: a field the user is typing in keeps its node, so the typed code is not lost.

// keepsFocusedCode says the node is the code field that has focus in the document, so the refresh must leave it as it is.
export function keepsFocusedCode(node, doc = globalThis.document) {
  return Boolean(node?.matches?.('input[data-login-code]') && doc?.activeElement === node);
}

// sessionPollAllowed is the filter of the session poll (hx-trigger "every 2s [iwfSessionPollAllowed(this)]"). The poll runs only
// while a sign-in runs (the marker in the body), and never while a request of the fragment is in flight: the listener's own
// poll, or an action inside it (send code, cancel, sign in), which htmx marks with htmx-request. A poll sent meanwhile would
// abort that request, so a slow status probe would never answer.
export function sessionPollAllowed(el) {
  if (!el?.querySelector?.('.session-signing-in')) return false;
  if (el.classList?.contains('htmx-request') || el.querySelector('.htmx-request')) return false;
  return true;
}

// The trigger filter is evaluated by htmx as a call of a global, so the predicate is published for it.
globalThis.iwfSessionPollAllowed = sessionPollAllowed;

// registerProviderLogin keeps the focused code field through the morph refreshes of the page. The hook is installed where the
// morph hooks are (morph_hooks.js), so it runs with the other ones.
export function registerProviderLogin(register, doc = globalThis.document) {
  return register((oldNode, newNode) => (keepsFocusedCode(oldNode, doc) ? false : undefined));
}

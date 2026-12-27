// The session fragment of a subscription provider refreshes itself while its sign-in runs. A refresh morphs the whole fragment,
// and the code field is part of it: a field the user is typing in keeps its node, so the typed code is not lost.

// keepsFocusedCode says the node is the code field that has focus in the document, so the refresh must leave it as it is.
export function keepsFocusedCode(node, doc = globalThis.document) {
  return Boolean(node?.matches?.('input[data-login-code]') && doc?.activeElement === node);
}

// registerProviderLogin keeps the focused code field through the morph refreshes of the page. The hook is installed where the
// morph hooks are (morph_hooks.js), so it runs with the other ones.
export function registerProviderLogin(register, doc = globalThis.document) {
  return register((oldNode, newNode) => (keepsFocusedCode(oldNode, doc) ? false : undefined));
}

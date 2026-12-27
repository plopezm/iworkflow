// Installs the hooks that keep client-owned state (an open menu, a collapsed section, an open transcript details, an
// open panel of a live region) alive across idiomorph refreshes. ui.js and transcript.js register through here, so the
// chaining contract lives once: a hook returning false vetoes the update (of an attribute, or of a whole node); otherwise
// the hooks installed before it decide.

// chainMorphHook adds hook to the idiomorph attribute callback without replacing the ones already installed.
export function chainMorphHook(callbacks, hook) {
  const previous = callbacks.beforeAttributeUpdated;
  callbacks.beforeAttributeUpdated = (...args) => (hook(...args) === false ? false : previous?.(...args));
}

// chainMorphNodeHook adds hook to the idiomorph node callback: a false from it leaves the node and its subtree as they are.
export function chainMorphNodeHook(callbacks, hook) {
  const previous = callbacks.beforeNodeMorphed;
  callbacks.beforeNodeMorphed = (...args) => (hook(...args) === false ? false : previous?.(...args));
}

// chainMorphRemovedHook adds hook to the idiomorph removal callback: a false from it keeps the node in the page, even though the
// new content does not have it.
export function chainMorphRemovedHook(callbacks, hook) {
  const previous = callbacks.beforeNodeRemoved;
  callbacks.beforeNodeRemoved = (...args) => (hook(...args) === false ? false : previous?.(...args));
}

// register chains hook through chain into the idiomorph defaults. When idiomorph is not loaded yet (a script placed
// after the module), it waits for the document to finish loading instead of skipping the hook silently.
function register(chain, hook, target) {
  if (target.Idiomorph) {
    chain(target.Idiomorph.defaults.callbacks, hook);
    return true;
  }
  target.document?.addEventListener?.('DOMContentLoaded', () => register(chain, hook, target), { once: true });
  return false;
}

// registerMorphHook installs an attribute hook (see chainMorphHook).
export function registerMorphHook(hook, target = globalThis) {
  return register(chainMorphHook, hook, target);
}

// registerMorphNodeHook installs a node hook (see chainMorphNodeHook).
export function registerMorphNodeHook(hook, target = globalThis) {
  return register(chainMorphNodeHook, hook, target);
}

// registerMorphRemoveHook installs a removal hook (see chainMorphRemovedHook).
export function registerMorphRemoveHook(hook, target = globalThis) {
  return register(chainMorphRemovedHook, hook, target);
}

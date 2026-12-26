// Idiomorph node hook for the detail tabs of a task. An answer carries the body of the tab it serves only; the other
// panes come back empty and marked data-keep-pane, and this hook keeps their DOM (and state) across the morph. A pane
// is kept only for the same owner (the task and scope it was rendered for, data-tab-owner), so no pane of another task
// or scope is ever kept into this one. Four more cases stay inside a pane of the same owner: the rows of a folder that
// the Files answer carries empty stay as they were, and the folder is asked for again so it is not stale (its rows come
// back from its own request, folders inside it included); a loaded PR/MR card is refreshed in place when the answer
// carries its lazy container again, so the card is never swapped for its loading placeholder; and a pane marked
// data-keep-typed (the Changes and Jira tabs) hands the text typed and the boxes ticked in it to the fresh copy, so a
// refresh does not erase a half-written commit message or an unsent worklog.
// Returns false to veto the morph of the node, undefined to let it go on.

const PANE = '[data-tab-owner]';
const SECTION = '[data-section-body]';
const TOGGLE = '[data-section-toggle]';
const CONTROLS = 'textarea, input';
const SKIPPED_TYPES = new Set(['hidden', 'file', 'submit', 'button', 'reset', 'image']);
const KEEP_TYPED = 'data-keep-typed';

const isElement = (node) => typeof node?.matches === 'function';
const isPane = (node) => isElement(node) && node.matches(PANE);
const isKept = (node) => node.hasAttribute('data-keep-pane');
const isLazy = (node) => node.getAttribute('hx-trigger') === 'load' && node.hasAttribute('hx-get');
const isLoaded = (node) => node.childElementCount > 0;

// ownerOf is the task and scope a node sits in: the owner of its pane, the pane itself included; null outside a pane.
function ownerOf(node) {
  return node.closest(PANE)?.dataset?.tabOwner ?? null;
}

// ownerFor is the owner a fresh node belongs to. The rows of a folder refresh come without a pane, so they belong to the
// folder they replace: the owner of that folder.
function ownerFor(oldNode, newNode) {
  const owner = ownerOf(newNode);
  if (owner !== null || !(oldNode.matches(SECTION) && newNode.matches(SECTION))) return owner;
  return ownerOf(oldNode);
}

// syncVisibility takes the classes and the hidden state of a kept pane, so the strip still shows the active tab.
function syncVisibility(oldNode, newNode) {
  if (oldNode.className !== newNode.className) oldNode.className = newNode.className;
  if (oldNode.hidden !== newNode.hidden) oldNode.hidden = newNode.hidden;
}

// keyOf names a control for the carry: its id, or its name when it has none.
const keyOf = (el) => (el.id ? `#${el.id}` : el.name ? `name:${el.name}` : '');

// TYPED marks a control whose state was carried: the carry writes it into the markup, where it no longer differs from the default.
const TYPED = 'data-typed';

// wasEdited reports whether the user changed a control. An untouched one shows what the server sent, and takes the fresh value.
function wasEdited(el) {
  if (el.hasAttribute?.(TYPED)) return true;
  if (el.type === 'checkbox' || el.type === 'radio') return el.checked !== el.defaultChecked;
  return el.value !== el.defaultValue;
}

// carryTypedState sets the text typed and the boxes ticked in the old pane onto the fresh controls with the same key (keyOf);
// repeated names pair up in order. Idiomorph copies the fresh values back into the old controls, so the typed values have to
// be on the fresh ones first.
function carryTypedState(oldNode, newNode) {
  const olds = Array.from(oldNode.querySelectorAll(CONTROLS));
  const fresh = Array.from(newNode.querySelectorAll(CONTROLS));
  for (const control of olds) {
    const key = keyOf(control);
    if (!key || SKIPPED_TYPES.has(control.type) || !wasEdited(control)) continue;
    const next = fresh.filter((el) => keyOf(el) === key)[olds.filter((el) => keyOf(el) === key).indexOf(control)];
    if (!next || SKIPPED_TYPES.has(next.type)) continue;
    next.setAttribute?.(TYPED, '');
    if (control.type === 'checkbox' || control.type === 'radio') {
      next.checked = control.checked;
      next.toggleAttribute('checked', control.checked);
    } else if (next.value !== control.value) {
      next.value = control.value;
      if (next.tagName === 'INPUT') next.setAttribute('value', control.value);
    }
  }
}

// refreshFolder asks again for the rows of a folder that stays loaded, and the answer is morphed into its list. The folders
// inside it are refreshed the same way when the morph reaches them, so every expanded folder ends up current. The open state
// of the folder is client state the morph keeps (see keepClientState in ui.js).
function refreshFolder(oldNode, newNode, request) {
  const url = newNode.parentElement?.querySelector?.(TOGGLE)?.getAttribute?.('hx-get');
  if (!url) return;
  request('GET', url, { target: oldNode, source: oldNode, swap: 'morph:innerHTML' });
}

const refresh = (verb, path, options) => globalThis.htmx?.ajax?.(verb, path, options);

export function keepTaskPane(oldNode, newNode, request = refresh) {
  if (!isElement(oldNode) || !isElement(newNode)) return undefined;
  const owner = ownerFor(oldNode, newNode);
  if (owner === null || owner !== ownerOf(oldNode)) {
    // Another task or scope (or a node outside every pane): nothing of the old pane is kept.
    return undefined;
  }
  if (isPane(oldNode) && isPane(newNode) && oldNode.id === newNode.id) {
    if (!isKept(newNode)) {
      if (newNode.hasAttribute(KEEP_TYPED)) carryTypedState(oldNode, newNode);
      return undefined;
    }
    syncVisibility(oldNode, newNode);
    return false;
  }
  if (oldNode.matches(SECTION) && isLoaded(oldNode) && !isLoaded(newNode)) {
    refreshFolder(oldNode, newNode, request);
    return false;
  }
  if (isLazy(newNode) && !isLazy(oldNode) && oldNode.id && oldNode.id === newNode.id && isLoaded(oldNode)) {
    request('GET', newNode.getAttribute('hx-get'), { target: oldNode, source: oldNode, swap: 'morph:outerHTML' });
    return false;
  }
  return undefined;
}

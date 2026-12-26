// Idiomorph node hook for the detail tabs of a task. An answer carries the body of the tab it serves only; the other
// panes come back empty and marked data-keep-pane, and this hook keeps their DOM (and state) across the morph. A pane
// is kept only for the same owner (the task and scope it was rendered for, data-tab-owner), so no pane of another task
// or scope is ever kept into this one. Two more cases stay inside a pane of the same owner: the rows of a folder that
// the Files answer carries empty stay as they were, and a loaded PR/MR card is refreshed in place when the answer
// carries its lazy container again, so the card is never swapped for its loading placeholder.
// Returns false to veto the morph of the node, undefined to let it go on.

const PANE = '[data-tab-owner]';
const SECTION = '[data-section-body]';

const isElement = (node) => typeof node?.matches === 'function';
const isPane = (node) => isElement(node) && node.matches(PANE);
const isKept = (node) => node.hasAttribute('data-keep-pane');
const isLazy = (node) => node.getAttribute('hx-trigger') === 'load' && node.hasAttribute('hx-get');
const isLoaded = (node) => node.childElementCount > 0;

// ownerOf is the task and scope a node sits in: the owner of its pane, the pane itself included; null outside a pane.
function ownerOf(node) {
  return node.closest(PANE)?.dataset?.tabOwner ?? null;
}

// syncVisibility takes the classes and the hidden state of a kept pane, so the strip still shows the active tab.
function syncVisibility(oldNode, newNode) {
  if (oldNode.className !== newNode.className) oldNode.className = newNode.className;
  if (oldNode.hidden !== newNode.hidden) oldNode.hidden = newNode.hidden;
}

const refresh = (verb, path, options) => globalThis.htmx?.ajax?.(verb, path, options);

export function keepTaskPane(oldNode, newNode, request = refresh) {
  if (!isElement(oldNode) || !isElement(newNode)) return undefined;
  const owner = ownerOf(newNode);
  if (owner === null || owner !== ownerOf(oldNode)) {
    // Another task or scope (or a node outside every pane): nothing of the old pane is kept.
    return undefined;
  }
  if (isPane(oldNode) && isPane(newNode) && oldNode.id === newNode.id) {
    if (!isKept(newNode)) return undefined;
    syncVisibility(oldNode, newNode);
    return false;
  }
  if (oldNode.matches(SECTION) && isLoaded(oldNode) && !isLoaded(newNode)) {
    return false;
  }
  if (isLazy(newNode) && !isLazy(oldNode) && oldNode.id && oldNode.id === newNode.id && isLoaded(oldNode)) {
    request('GET', newNode.getAttribute('hx-get'), { target: oldNode, source: oldNode, swap: 'morph:outerHTML' });
    return false;
  }
  return undefined;
}

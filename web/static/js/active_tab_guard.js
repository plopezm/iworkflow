// Keeps a click on a tab that is already active from answering the strip again. TabBar renders the selected tab without its
// htmx attributes, but htmx keeps the click listener it bound while that tab was still inactive: the listener keeps the old
// address and no target. A click on the active tab (or on any control inside it) would then swap the answer of the whole
// strip into the tab button itself, so the strip ends up nested in a tab, and the next click in it answers again.
// installActiveTabGuard cancels such a request before htmx sends it. A tab that still carries hx-get is not a stale one, so
// it is left alone.
//
// isStaleActiveTab is pure and tested under plain Node (active_tab_guard_test.mjs). installActiveTabGuard wires it to a
// document and does nothing where there is none.

const ACTIVE_TAB = '[role="tab"][aria-selected="true"]';

// isStaleActiveTab says whether the element that issued an htmx request is a selected tab that no longer carries hx-get.
export function isStaleActiveTab(elt) {
  return typeof elt?.matches === 'function' && elt.matches(ACTIVE_TAB) && elt.getAttribute('hx-get') === null;
}

// installActiveTabGuard cancels the requests of stale active tabs. htmx reports the element that owns the listener in
// detail.elt; the event itself is cancelable, and htmx sends nothing when it is cancelled.
export function installActiveTabGuard(doc = globalThis.document) {
  if (typeof doc?.addEventListener !== 'function') return false;
  doc.addEventListener('htmx:beforeRequest', (event) => {
    if (isStaleActiveTab(event.detail?.elt)) event.preventDefault();
  });
  return true;
}

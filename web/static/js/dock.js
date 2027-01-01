// Dock behaviour in the browser: the layout is kept in localStorage, every change is an htmx
// request that returns the new dock fragment, morphed into the page (idiomorph). The tab panes are never
// detached: the morph leaves a pane whose tab is unchanged as it is (see keepPane), so their state
// (unsaved text, scroll, playing media) survives. Replaces src/core/dock/dock.js and the
// browser glue of src/core/dock/context.rs and host.rs.
//
// The pure helpers are exported for the Node tests (dock_test.mjs); the wiring runs only when a
// document exists.

import { registerMorphNodeHook } from './morph_hooks.js';
import { LANGUAGE_CHANGED_EVENT } from './language.js';
import './form_state.js';
import { requestFrom } from './htmx_source.js';

export const LAYOUT_STORAGE_KEY = 'iwf-dock-layout';
export const NARROW_QUERY = '(max-width: 767px)';

const MIN_RATIO = 0.12;
const MAX_RATIO = 0.88;

// Maps the data-dock-* attributes of an element to the form fields of a dock request:
// data-dock-group → group, data-dock-tab → tab, … The action name itself is not a field.
export function actionValues(dataset) {
  const values = {};
  for (const [key, value] of Object.entries(dataset)) {
    if (!key.startsWith('dock') || key === 'dockAction') continue;
    const name = key.slice('dock'.length);
    values[name.charAt(0).toLowerCase() + name.slice(1)] = value;
  }
  return values;
}

// A pointer down focuses its group, except on the group's actions and on its menus (the "+" and "⋯"):
// focusing re-renders the dock, which would close a menu under the pointer. Menu actions carry their own group.
export function focusesGroup(target) {
  return !nearestAction(target) && !target.closest?.('[data-menu]');
}

// True when a tab dropped at clientX lands on the right half of its rectangle (insert after it).
export function dropAfter(clientX, rect) {
  return clientX > rect.left + rect.width / 2;
}

// The scroll offset of a tab strip that brings a tab inside it, moving as little as possible; the offset stays at or above zero.
// Only the strip scrolls: the tab is never brought into view with scrollIntoView, which would also scroll every overflow
// container above it (the app shell, a split). Those moves shift the open menus of the page under the user.
export function revealOffset(current, strip, tab) {
  if (tab.left < strip.left) return Math.max(0, current - (strip.left - tab.left));
  if (tab.right > strip.right) return Math.max(0, current + (tab.right - strip.right));
  return current;
}

// Clamps a divider position (0..1) to the allowed range of the first child.
export function clampRatio(value) {
  return Math.min(MAX_RATIO, Math.max(MIN_RATIO, value));
}

// Position of the divider inside its container, as a fraction, for the drag in progress.
export function ratioAt(clientPosition, start, size) {
  return clampRatio((clientPosition - start) / size);
}

// Returns the stored layout JSON with the ratio of one split changed, or null when the layout cannot be read or has
// no such split. The server keeps no layout of its own (every request carries it), so a divider drag only needs this
// new value stored: re-rendering the dock for it would detach every pane and flicker.
export function withSplitRatio(layoutJson, splitId, ratio) {
  let layout;
  try {
    layout = JSON.parse(layoutJson);
  } catch {
    return null;
  }
  let found = false;
  const visit = (node) => {
    const split = node && node.Split;
    if (!split) return;
    if (String(split.id) === String(splitId)) {
      split.ratio = clampRatio(ratio);
      found = true;
    }
    visit(split.first);
    visit(split.second);
  };
  visit(layout && layout.root);
  return found ? JSON.stringify(layout) : null;
}

// Last offsets seen while each pane was visible, keyed by tab id. A pane that is already hidden reports 0, so
// only a visible one refreshes its entry; otherwise switching tabs twice would lose the position.
const scrolls = new Map();

// Idiomorph node hook for the dock morph. A pane whose tab keeps its id and path is left untouched (content and
// all) apart from its visibility classes, so a dock action never reloads or re-renders the open pages. A tab whose
// path changed (replace) is morphed to the empty placeholder, which then loads its own content. Returns false to
// veto the morph of the node, undefined to let it go on.
export function keepPane(oldNode, newNode) {
  if (!oldNode?.matches?.('[data-dock-pane]') || !newNode?.matches?.('[data-dock-pane]')) return undefined;
  if (oldNode.id !== newNode.id || oldNode.dataset.path !== newNode.dataset.path) return undefined;
  // Same classes: the pane is not touched at all (not even a no-op write, which the browser reports as a mutation).
  if (oldNode.className === newNode.className) return false;
  const id = oldNode.dataset.tabId;
  if (oldNode.getClientRects().length > 0) scrolls.set(id, captureScroll(oldNode));
  oldNode.className = newNode.className;
  if (oldNode.getClientRects().length > 0 && scrolls.has(id)) applyScroll(scrolls.get(id));
  return false;
}

// Which action a tab's close handle or menu item posts; the nearest action wins over its ancestors.
export function nearestAction(target) {
  return target && target.closest ? target.closest('[data-dock-action]') : null;
}

// Address of the page of a path in the address bar; the root path has no tab to show.
export function addressFor(focusedPath) {
  return focusedPath ? focusedPath : null;
}

// Runs requests one at a time: a request runs when enqueued if nothing is in flight, otherwise when the
// current one calls settle(). Each run is a function, so the request reads its state when it is sent.
// The queue never wedges: a run that throws releases the next request, and a request whose dock never settles
// (a lost response) is released after timeoutMs.
export function createRequestQueue({
  timeoutMs = 10000,
  setTimer = (fn, ms) => setTimeout(fn, ms),
  clearTimer = (id) => clearTimeout(id),
  onError = (error) => console.error('dock request failed to send', error),
} = {}) {
  const pending = [];
  let busy = false;
  let generation = 0;
  let timer = null;
  const release = () => {
    if (timer !== null) clearTimer(timer);
    timer = null;
    busy = false;
  };
  const next = () => {
    while (!busy && pending.length > 0) {
      const run = pending.shift();
      busy = true;
      const mine = ++generation;
      timer = setTimer(() => {
        if (generation !== mine) return;
        timer = null;
        busy = false;
        next();
      }, timeoutMs);
      try {
        run();
      } catch (error) {
        release();
        onError(error);
      }
    }
  };
  return {
    enqueue(run) {
      pending.push(run);
      next();
    },
    settle() {
      release();
      next();
    },
  };
}

// True for the request config of a dock request (/dock/action/*, /dock/layout): only those release the queue
// when they fail, so an unrelated htmx request cannot let the next dock request overtake the one in flight.
export function isDockRequest(detail) {
  const path = detail?.pathInfo?.requestPath ?? detail?.requestConfig?.path ?? '';
  return typeof path === 'string' && path.startsWith('/dock/');
}

// ----- browser wiring -------------------------------------------------------------------------

function readLayout() {
  try {
    return localStorage.getItem(LAYOUT_STORAGE_KEY) || '';
  } catch {
    return '';
  }
}

function writeLayout(json) {
  try {
    localStorage.setItem(LAYOUT_STORAGE_KEY, json);
  } catch {
    // Storage can be full or disabled: the layout still works for this page view.
  }
}

// Scroll offsets of a pane and of everything scrollable inside it, as [{ el, top, left }]. Detaching a
// pane or hiding it (display: none) makes the browser forget these offsets, so they are saved first.
export function captureScroll(pane) {
  const saved = [];
  for (const el of [pane, ...pane.querySelectorAll('*')]) {
    if (el.scrollTop || el.scrollLeft) saved.push({ el, top: el.scrollTop, left: el.scrollLeft });
  }
  return saved;
}

// Puts the offsets captured by captureScroll back (the pane has to be laid out again).
export function applyScroll(saved) {
  for (const { el, top, left } of saved) {
    el.scrollTop = top;
    el.scrollLeft = left;
  }
}

// Dock requests run one at a time. Each one reads the layout the previous one stored, and htmx swaps
// responses in arrival order: two requests in flight could land out of order and the older layout would
// replace the newer one (a tab opened right after another one was lost). The queue sends the next request
// when the dock has settled, or when a request failed. The layout is read at send time, not at enqueue time.
const requests = createRequestQueue();

// The element a dock request starts from: the dock itself, so the request has a slot of its own (see htmx_source.js).
function dockRoot() {
  return document.getElementById('dock') ?? document.body;
}

function dockAction(op, values) {
  requests.enqueue(() => {
    requestFrom(dockRoot(), 'POST', `/dock/action/${op}`, {
      target: '#dock',
      swap: 'morph:outerHTML',
      values: { layout: readLayout(), ...values },
    });
  });
}

function restore(boot) {
  requests.enqueue(() => {
    requestFrom(dockRoot(), 'POST', '/dock/layout', {
      target: '#dock',
      swap: 'morph:outerHTML',
      values: { layout: readLayout(), boot: boot || '' },
    });
  });
}

function isNarrow() {
  return window.matchMedia(NARROW_QUERY).matches;
}

function groupOf(element) {
  const group = element.closest('[data-dock-group]');
  return group ? group.dataset.dockGroup : '';
}

function openLink(link, event) {
  if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey) return;
  event.preventDefault();
  const path = link.dataset.dockPath;
  const title = link.dataset.dockTitle || '';
  const group = groupOf(link);
  if (link.dataset.dockReuse) {
    dockAction('open_or_reuse', { path, reuse: link.dataset.dockReuse, title, group });
  } else if (link.dataset.dockBeside !== undefined && !isNarrow()) {
    dockAction('open_beside', { path, title, group });
  } else {
    dockAction('open', { path, title, group });
  }
}

// Opens a path as a dock tab beside the group of `from` (the element that asks), as a tree link does on a plain click. Used by
// the file editor to open the file of a navigation (code_navigation.js); narrow screens open it in place, as the links do.
export function openBeside(path, title, from) {
  const group = from ? groupOf(from) : '';
  dockAction(isNarrow() ? 'open' : 'open_beside', { path, title: title || '', group });
}

let dragging = null;

function setOverlays(visible) {
  document.body.classList.toggle('dock-dragging', visible);
  for (const overlay of document.querySelectorAll('[data-dock-overlay]')) {
    overlay.hidden = !visible;
  }
}

function resize(divider, event) {
  const container = divider.parentElement;
  const first = divider.previousElementSibling;
  if (!container || !first) return;
  event.preventDefault();
  const vertical = container.classList.contains('flex-col');
  const rect = container.getBoundingClientRect();
  let ratio = null;
  const move = (e) => {
    ratio = vertical
      ? ratioAt(e.clientY, rect.top, rect.height)
      : ratioAt(e.clientX, rect.left, rect.width);
    first.style.flexBasis = `${ratio * 100}%`;
  };
  const finish = () => {
    window.removeEventListener('pointermove', move);
    window.removeEventListener('pointerup', finish);
    window.removeEventListener('pointercancel', finish);
    document.body.classList.remove('dock-resizing');
    if (ratio === null) return;
    // The divider already sits where the user dropped it: store the ratio without re-rendering the dock. Only an
    // unreadable layout falls back to the server round trip.
    const updated = withSplitRatio(readLayout(), divider.dataset.dockSplit, ratio);
    if (updated === null) {
      dockAction('set_ratio', { split: divider.dataset.dockSplit, ratio: String(ratio) });
      return;
    }
    writeLayout(updated);
    const dock = document.getElementById('dock');
    if (dock) dock.dataset.layout = updated;
  };
  document.body.classList.add('dock-resizing');
  window.addEventListener('pointermove', move);
  window.addEventListener('pointerup', finish);
  window.addEventListener('pointercancel', finish);
}

// The tab a [data-dock-close-self] control closes: the one whose pane holds it (the cancel of the task edit
// page). Null when the target is not such a control.
export function selfCloseTab(target) {
  const closer = target && target.closest ? target.closest('[data-dock-close-self]') : null;
  const pane = closer && closer.closest ? closer.closest('[data-dock-pane]') : null;
  return pane && pane.dataset && pane.dataset.tabId ? pane.dataset.tabId : null;
}

function onClick(event) {
  const link = event.target.closest?.('a[data-dock-link]');
  if (link) {
    openLink(link, event);
    return;
  }
  const closeSelf = selfCloseTab(event.target);
  if (closeSelf) {
    dockAction('close_tab', { tab: closeSelf });
    return;
  }
  const action = nearestAction(event.target);
  if (!action || action.disabled) return;
  const values = actionValues(action.dataset);
  if (values.tab === '0') return;
  // Clicking the tab that is already active would only re-render the dock for nothing.
  if (action.dataset.dockAction === 'activate' && action.getAttribute('aria-selected') === 'true') return;
  dockAction(action.dataset.dockAction, values);
}

function onAuxClick(event) {
  if (event.button !== 1) return;
  const tab = event.target.closest?.('[data-dock-tab-button]');
  if (tab) dockAction('close_tab', { tab: tab.dataset.dockTab });
}

function onPointerDown(event) {
  const divider = event.target.closest?.('[data-dock-divider]');
  if (divider) {
    resize(divider, event);
    return;
  }
  if (!focusesGroup(event.target)) return;
  const group = event.target.closest?.('section[data-dock-group]');
  if (group && !group.classList.contains('dock-group-focused')) {
    dockAction('focus', { group: group.dataset.dockGroup });
  }
}

function onDragStart(event) {
  const tab = event.target.closest?.('[data-dock-tab-button]');
  if (!tab || !event.dataTransfer) return;
  event.dataTransfer.setData('text/plain', tab.dataset.dockTab);
  event.dataTransfer.effectAllowed = 'move';
  dragging = tab.dataset.dockTab;
  setOverlays(true);
}

function onDragEnd() {
  dragging = null;
  setOverlays(false);
}

function onDragOver(event) {
  if (event.target.closest?.('[data-dock-tab-button], .dock-tabbar, [data-dock-zone]')) {
    event.preventDefault();
  }
  const zone = event.target.closest?.('[data-dock-zone]');
  for (const hot of document.querySelectorAll('.dock-drop-zone-hot')) {
    if (hot !== zone) hot.classList.remove('dock-drop-zone-hot');
  }
  zone?.classList.add('dock-drop-zone-hot');
}

function onDrop(event) {
  const zone = event.target.closest?.('[data-dock-zone]');
  const tab = event.target.closest?.('[data-dock-tab-button]');
  const bar = event.target.closest?.('.dock-tabbar');
  if (!dragging || !(zone || tab || bar)) return;
  event.preventDefault();
  event.stopPropagation();
  if (zone) {
    dockAction('move_tab', { tab: dragging, group: zone.dataset.dockGroup, zone: zone.dataset.dockZone });
  } else if (tab) {
    const rect = tab.getBoundingClientRect();
    dockAction('reorder_tab', {
      tab: dragging,
      target: tab.dataset.dockTab,
      after: dropAfter(event.clientX, rect) ? '1' : '0',
    });
  } else {
    dockAction('move_tab', { tab: dragging, group: groupOf(bar), zone: 'center' });
  }
  onDragEnd();
}

// Tab-pane handshakes: a page can rename its tab or redirect it once its content is loaded.
function onPaneSettled(pane, act) {
  const titled = pane.querySelector('[data-dock-set-title]');
  const path = pane.dataset.path;
  if (titled && path) {
    const tab = document.querySelector(`#dock [data-dock-tab-button][data-dock-path="${CSS.escape(path)}"]`);
    if (tab && tab.dataset.dockTitle !== titled.dataset.dockSetTitle) {
      act('set_title', { path, title: titled.dataset.dockSetTitle });
    }
  }
  const redirect = pane.querySelector('[data-dock-redirect]');
  if (redirect) {
    act('replace', { tab: pane.dataset.tabId, path: redirect.dataset.dockRedirect });
  }
}

// Loads the content of the panes that became visible for the first time (the ones kept by the morph already have it).
function loadActivePanes(dock) {
  for (const pane of dock.querySelectorAll('[data-dock-pane][data-src]')) {
    if (pane.dataset.loaded || pane.classList.contains('hidden')) continue;
    pane.dataset.loaded = 'true';
    requestFrom(pane, 'GET', pane.dataset.src, { target: pane, swap: 'morph:innerHTML' });
  }
}

// The pane a failed request was loading, or null: the request targeted the pane itself and asked for its source.
export function failedPane(detail) {
  const target = detail?.target;
  if (!target?.matches?.('[data-dock-pane][data-src]')) return null;
  const path = detail?.pathInfo?.requestPath ?? detail?.requestConfig?.path ?? '';
  return path === target.dataset.src ? target : null;
}

// Swaps the spinner of a pane whose content failed to load for its message and retry button.
export function showPaneFailure(pane) {
  pane.querySelector('[data-pane-loading]')?.classList.add('hidden');
  pane.querySelector('[data-pane-error]')?.classList.remove('hidden');
  delete pane.dataset.loaded;
}

// Retry: back to the spinner, and the next pass of loadActivePanes fetches the pane again.
export function retryPane(pane, dock) {
  pane.querySelector('[data-pane-loading]')?.classList.remove('hidden');
  pane.querySelector('[data-pane-error]')?.classList.add('hidden');
  loadActivePanes(dock);
}

// Forgets the scroll offsets of the panes that no longer exist: they reference DOM nodes of closed tabs.
export function pruneScrolls(dock, store = scrolls) {
  const open = new Set([...dock.querySelectorAll('[data-dock-pane][data-tab-id]')].map((pane) => pane.dataset.tabId));
  for (const id of [...store.keys()]) if (!open.has(id)) store.delete(id);
}

// Scrolls the tab strip of a tab (only that strip) so the tab shows, smoothly.
function revealTab(tab) {
  const strip = tab.closest('.dock-tabs');
  if (!strip) return;
  const next = revealOffset(strip.scrollLeft, strip.getBoundingClientRect(), tab.getBoundingClientRect());
  if (next !== strip.scrollLeft) strip.scrollTo({ left: next, behavior: 'smooth' });
}

function onDockSettled(dock) {
  try {
    pruneScrolls(dock);
    loadActivePanes(dock);
    writeLayout(dock.dataset.layout || '');
  } finally {
    // The layout is stored (or storing failed): the next queued request may go now, never stay blocked.
    requests.settle();
  }
  const address = addressFor(dock.dataset.focusedPath);
  if (address && address !== location.pathname) history.replaceState(null, '', address);
  const active = dock.querySelector('[data-dock-tab-button][aria-selected="true"]');
  if (active) requestAnimationFrame(() => revealTab(active));
}

// A response that marks [data-dock-close] only closes its tab (the save of the task edit page).
// htmx afterSettle: the dock is settled, a pane is settled, or both. A response that marks [data-dock-leave]
// ends its tab: the tab closes and the named path opens (the save of the task edit page returns to its board
// this way). `act` posts a dock action; the default one is queued like every other dock request.
export function handleAfterSettle(event, act = dockAction) {
  const target = event.target;
  if (!target || typeof target.matches !== 'function') return;
  if (target.id === 'dock') onDockSettled(target);
  const pane = target.closest('[data-dock-pane]');
  if (pane && pane.childElementCount > 0) onPaneSettled(pane, act);
  const close = target.matches('[data-dock-close]') ? target : target.querySelector('[data-dock-close]');
  if (close && pane) act('close_tab', { tab: pane.dataset.tabId });
  const leave = target.matches('[data-dock-leave]') ? target : target.querySelector('[data-dock-leave]');
  if (leave && pane) act('close_and_open', { tab: pane.dataset.tabId, path: leave.dataset.dockLeave });
}

function onRetryClick(event) {
  const button = event.target?.closest?.('[data-pane-retry]');
  const pane = button?.closest('[data-dock-pane]');
  if (pane) retryPane(pane, document.getElementById('dock') ?? document);
}

function init() {
  document.addEventListener('click', onRetryClick);
  document.addEventListener('click', onClick);
  document.addEventListener('auxclick', onAuxClick);
  document.addEventListener('pointerdown', onPointerDown);
  document.addEventListener('dragstart', onDragStart);
  document.addEventListener('dragend', onDragEnd);
  document.addEventListener('dragover', onDragOver);
  document.addEventListener('drop', onDrop);
  registerMorphNodeHook(keepPane);
  document.body.addEventListener('htmx:afterSettle', (event) => handleAfterSettle(event));
  // A failed request never settles: release the queue so the dock does not stop accepting actions.
  document.body.addEventListener('htmx:afterRequest', (event) => {
    if (event.detail?.successful === false && isDockRequest(event.detail)) requests.settle();
  });
  // A request that never reached the server (or timed out) has no answer to swap in: say so instead of spinning.
  // A 4xx/5xx answer never gets here: the shell swaps it in as the pane content (ui.js responseHandling, error: false),
  // so htmx:responseError does not fire for a pane. dock_loading_smoke.cjs pins that with its 500 and 404 cases.
  for (const name of ['htmx:sendError', 'htmx:timeout']) {
    document.body.addEventListener(name, (event) => {
      const pane = failedPane(event.detail);
      if (pane) showPaneFailure(pane);
    });
  }
  document.body.addEventListener('htmx:swapError', (event) => {
    if (isDockRequest(event.detail)) requests.settle();
  });
  // Restore the saved layout; the root path opens nothing, any other path opens its tab.
  const path = location.pathname;
  restore(path === '/' ? '' : path);
  // A language change re-renders the tab titles and the menus of the dock in the new language. The panes stay as they
  // are (keepPane); language.js re-fetches their content, so no pane is reloaded here.
  document.addEventListener(LANGUAGE_CHANGED_EVENT, () => restore(''));
}

if (typeof document !== 'undefined' && typeof htmx !== 'undefined') {
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
}

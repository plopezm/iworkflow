// Small UI behaviour shared by the components: dropdown menus, collapsible panels and the sidebar,
// modal dialogs, the appearance controls (theme, color theme, glass look), auto-dismissing toasts and lazily loaded panes.
// Each behaviour is driven by a data attribute documented in internal/core/components.
// Replaces the signal-based state of src/core/components/*.rs.

import { registerMorphHook, registerMorphNodeHook } from './morph_hooks.js';
import { keepTaskPane } from './task_panes.js';
import { installTaskFiles } from './task_files_panel.js';
import './code_navigation.js';
import './diff_navigation.js';
import { installTaskSearch } from './task_search.js';
import { installPollGuard } from './poll_guard.js';
import { installActiveTabGuard } from './active_tab_guard.js';
import { requestFrom } from './htmx_source.js';
import { isBackdropClick } from './backdrop_click.js';
import { installPermissionsGuard } from './permissions_guard.js';
import { installBotsHistory } from './bots_history.js';
import { installCloudAccountMorphKeep, installCloudAccountOpen } from './cloud_accounts.js';
import { installBotsTabs } from './bots_tabs.js';
import { installMcpKind } from './bots_mcp_kind.js';
import { installProviderKind } from './bots_provider_kind.js';
import { registerProviderLogin } from './bots_provider_login.js';
import {
  APPEARANCE_STATE_ID,
  applyAppearance,
  createAppearanceSession,
  markAppearance,
  nextThemeMode,
  parseAppearanceState,
  resetAppearanceOnServer,
  saveAppearance,
} from './appearance.js';

export const SIDEBAR_STORAGE_KEY = 'iwf-sidebar-open';
export const BOARD_TAB_STORAGE_KEY = 'iwf-board-tab';
export const SESSION_BAR_STORAGE_KEY = 'iwf-session-bar-open';
export const TOAST_DISMISS_MS = 8000;

// The panes a tab control switches: the board list, or the dashboard panes that follow it.
function panesOf(tabs) {
  const parent = tabs.closest('.board-list') || tabs.parentElement;
  return parent?.querySelector('.board-panes') || parent?.querySelector('.dashboard-panes') || null;
}

// The board and the dashboard remember their tab apart.
function tabStorageKey(panes) {
  return panes.dataset?.tabKey || BOARD_TAB_STORAGE_KEY;
}

// The tab a segment stands for. The segmented control omits the attributes of the selected option, so the
// selected segment has no data-board-tab: it is the one that is not the other one (loose first, graph second).
function tabOf(button) {
  if (button.dataset?.boardTab) return button.dataset.boardTab;
  const segments = [...(button.parentElement?.children || [])];
  const index = segments.indexOf(button);
  return index === 0 ? 'loose' : index === 1 ? 'graph' : '';
}

// The segments of a tab control: the role="tab" buttons, or the ones that only carry data-board-tab.
function segmentsOf(tabs) {
  const segments = tabs.querySelectorAll('[role="tab"]');
  return [...(segments.length ? segments : tabs.querySelectorAll('[data-board-tab]'))];
}

// Switches the active sub-tab (loose / graph) on narrow screens. The choice is marked on the tab control and on its
// panes (_tabChosen): a refresh keeps a tab the user picked (keepsTabChoice), and a control nobody picked from still
// follows the server default.
export function switchBoardTab(button) {
  const tab = tabOf(button);
  if (!tab) return;
  const tabs = button.closest('.board-tabs');
  if (!tabs) return;
  const panes = panesOf(tabs);
  if (!panes) return;

  tabs._tabChosen = true;
  panes._tabChosen = true;
  panes.setAttribute('data-tab', tab);
  for (const b of segmentsOf(tabs)) {
    const active = b === button;
    b.setAttribute('aria-selected', String(active));
    b.classList.toggle('segment-selected', active);
  }

  try {
    globalThis.sessionStorage?.setItem(tabStorageKey(panes), tab);
  } catch {}

  if (tab === 'graph') {
    const canvas = panes.querySelector('[data-graph-canvas]');
    if (canvas && typeof canvas._fitView === 'function') {
      if (typeof globalThis.requestAnimationFrame === 'function') {
        globalThis.requestAnimationFrame(() => canvas._fitView());
      } else {
        canvas._fitView();
      }
    }
  }
}

// Restores the previously selected board tab on narrow screens.
export function restoreBoardTab(root = document) {
  if (typeof globalThis.innerWidth === 'number' && globalThis.innerWidth > 767) return;

  for (const tabs of root.querySelectorAll('.board-tabs')) {
    const panes = panesOf(tabs);
    if (!panes) continue;
    let saved = null;
    try {
      saved = globalThis.sessionStorage?.getItem(tabStorageKey(panes));
    } catch {}
    if (!saved) continue;
    // The selected segment carries no data-board-tab, so the saved tab is found by the tab it stands for.
    const targetBtn = segmentsOf(tabs).find((button) => tabOf(button) === saved);
    if (targetBtn) {
      switchBoardTab(targetBtn);
    }
  }
}

// The sidebar is open unless it was explicitly stored closed ("0").
export function sidebarIsOpen(stored) {
  return stored !== '0';
}

// The session bar is open unless it was explicitly stored closed ("0").
export function sessionBarIsOpen(stored) {
  return stored !== '0';
}

// The label of the sidebar toggle: it offers the action the click will do.
// It is undefined when the toggle carries no translated label, and then the caller leaves the attributes alone.
export function sidebarToggleLabel(dataset, collapsed) {
  const label = collapsed ? dataset.labelShow : dataset.labelHide;
  return label || undefined;
}

// Only the first call of a toast arms the timer; a toast that already has one is left alone.
// openMobilePanels returns the ids of the panels under root that are open as a mobile overlay.
export function openMobilePanels(root) {
  if (!root?.querySelectorAll) return [];
  const panels = [...root.querySelectorAll('[data-collapse-root][data-mobile-open]')];
  if (root.matches?.('[data-collapse-root][data-mobile-open]')) panels.unshift(root);
  return panels.map((panel) => panel.id).filter(Boolean);
}

// closeMobilePanel closes a panel opened as a mobile overlay, hiding its full-screen overlay too:
// a visible overlay left behind would swallow the next tap.
export function closeMobilePanel(root) {
  if (!root) return;
  root.removeAttribute('data-mobile-open');
  const overlay = root.querySelector('[data-overlay-close]');
  if (overlay) overlay.hidden = true;
}

// reopenMobilePanels opens again, as a mobile overlay, the panels a swap replaced while they were open.
export function reopenMobilePanels(ids, doc = document) {
  for (const id of ids) {
    const root = doc.getElementById(id);
    if (!root) continue;
    root.setAttribute('data-mobile-open', '');
    const overlay = root.querySelector('[data-overlay-close]');
    if (overlay) overlay.hidden = false;
  }
}

export function shouldArmToast(toast) {
  return toast.dataset.toastArmed === undefined;
}

// Whether a keep-alive pane should fetch its content now: it has a src (an empty one means the content
// is rendered inline), it was never fetched, it is not hidden, and it is not a dock pane.
export function shouldLoadPane(pane) {
  return Boolean(pane.dataset.src) && pane.dataset.loaded === undefined && !pane.classList.contains('hidden') && pane.dataset.dockPane === undefined;
}

// ----- browser wiring -------------------------------------------------------------------------

function storage() {
  try {
    return globalThis.localStorage;
  } catch {
    return null;
  }
}

function prefersDark() {
  return globalThis.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false;
}

// An open menu is pinned to the viewport, so it closes when the page or a panel scrolls or the window resizes.
// The listeners need a browser document: the module can be imported by the Node tests without one.
if (typeof window !== 'undefined' && typeof document !== 'undefined') {
  window.addEventListener('resize', () => closeMenus());
  document.addEventListener('scroll', (event) => {
    if (!event.target.closest?.('[data-menu-panel]')) followOpenMenus();
  }, true);
}

// What an open menu does when the page or a panel scrolls: it follows its trigger, which may have moved, and closes only when
// the trigger is no longer in the viewport or in a scroll container that clips it (clips: the rects of those containers; a
// trigger scrolled out of an inner container is still inside the viewport, so only the clip shows it is gone). Closing on every
// scroll also closed the menu a user had just opened, when a late render of the dock scrolled the page under it (the browser's
// scroll anchoring moves the layout after the render).
export function menuAfterScroll(triggerRect, viewport, clips = []) {
  if (!triggerRect || (triggerRect.width === 0 && triggerRect.height === 0)) return 'close';
  const outside = triggerRect.bottom <= 0 || triggerRect.right <= 0 || triggerRect.top >= viewport.height || triggerRect.left >= viewport.width;
  const clipped = clips.some((clip) => triggerRect.bottom <= clip.top || triggerRect.top >= clip.bottom || triggerRect.right <= clip.left || triggerRect.left >= clip.right);
  return outside || clipped ? 'close' : 'follow';
}

// The rects of the ancestors of trigger that clip their content (an overflow other than visible), the ones an inner scroll
// container puts a trigger out of sight with.
function clippingRects(trigger) {
  const rects = [];
  for (let element = trigger.parentElement; element && element !== document.documentElement; element = element.parentElement) {
    const style = getComputedStyle(element);
    if ([style.overflow, style.overflowX, style.overflowY].some((value) => value && value !== 'visible')) rects.push(element.getBoundingClientRect());
  }
  return rects;
}

function followOpenMenus() {
  const viewport = { width: window.innerWidth, height: window.innerHeight };
  for (const panel of document.querySelectorAll('[data-menu-panel]')) {
    if (panel.style.display === 'none') continue;
    const trigger = panel.parentElement?.querySelector('[data-menu-trigger]');
    const rect = trigger ? trigger.getBoundingClientRect() : null;
    const clips = trigger ? clippingRects(trigger) : [];
    if (menuAfterScroll(rect, viewport, clips) === 'follow') {
      placeMenu(panel, trigger);
    } else {
      panel.style.display = 'none';
      trigger?.setAttribute('aria-expanded', 'false');
    }
  }
  syncBackdrops();
}

function closeMenus(except = null) {
  for (const panel of document.querySelectorAll('[data-menu-panel]')) {
    if (panel === except) continue;
    panel.style.display = 'none';
    panel.parentElement.querySelector('[data-menu-trigger]')?.setAttribute('aria-expanded', 'false');
  }
  syncBackdrops();
}

// A backdrop-filter makes its element the containing block of a fixed descendant, and the overflow of every ancestor clips
// that descendant. The tab bar of a dock group has one (its glass look), so the ⋯ menu in it was placed from the bar's corner,
// off the window: a keyboard focus or a click scrolled the split container to reach it and the menu closed. While a menu is
// open, its ancestors drop the filter (the same rule as the modal's in tailwind.css); closing restores the inline style.
const liftedBackdrops = new Map();

function syncBackdrops() {
  for (const [element, previous] of liftedBackdrops) {
    element.style.backdropFilter = previous.backdrop;
    element.style.webkitBackdropFilter = previous.webkit;
  }
  liftedBackdrops.clear();
  for (const panel of document.querySelectorAll('[data-menu-panel]')) {
    if (panel.style.display === 'none') continue;
    for (let element = panel.parentElement; element && element !== document.documentElement; element = element.parentElement) {
      const style = getComputedStyle(element);
      if (style.backdropFilter === 'none' && style.webkitBackdropFilter === 'none') continue;
      liftedBackdrops.set(element, { backdrop: element.style.backdropFilter, webkit: element.style.webkitBackdropFilter });
      element.style.backdropFilter = 'none';
      element.style.webkitBackdropFilter = 'none';
    }
  }
}

function toggleMenu(trigger) {
  const panel = trigger.closest('[data-menu]')?.querySelector('[data-menu-panel]');
  if (!panel) return;
  const open = panel.style.display === 'none';
  closeMenus(panel);
  panel.style.display = open ? '' : 'none';
  syncBackdrops();
  if (open) placeMenu(panel, trigger);
  trigger.setAttribute('aria-expanded', String(open));
}

// Pins an open menu to the viewport next to its trigger: a fixed panel is not clipped by the overflow of the
// sidebar cards and stacks above every other component.
function placeMenu(panel, trigger) {
  const margin = 8;
  panel.style.position = 'fixed';
  panel.style.zIndex = '1000';
  panel.style.right = 'auto';
  panel.style.bottom = 'auto';
  const anchor = trigger.getBoundingClientRect();
  const { width, height } = panel.getBoundingClientRect();
  const left = Math.min(Math.max(margin, anchor.right - width), Math.max(margin, window.innerWidth - width - margin));
  const below = anchor.bottom + 4;
  const top = below + height > window.innerHeight - margin ? Math.max(margin, anchor.top - height - 4) : below;
  panel.style.left = `${left}px`;
  panel.style.top = `${top}px`;
}

// Shows or hides the sidebar on desktop; the rail that replaces it when hidden follows.
function setCollapsed(root, collapsed) {
  if (collapsed) root.setAttribute('data-collapsed', '');
  else root.removeAttribute('data-collapsed');
  for (const toggle of root.querySelectorAll('[data-collapse-toggle]')) {
    toggle.setAttribute('aria-expanded', String(!collapsed));
    toggle.setAttribute('aria-label', collapsed ? toggle.dataset.labelClosed : toggle.dataset.labelOpen);
    const span = toggle.querySelector('span');
    if (span && toggle.dataset.glyphClosed && toggle.dataset.glyphOpen) {
      span.textContent = collapsed ? toggle.dataset.glyphClosed : toggle.dataset.glyphOpen;
    }
  }
  for (const toggle of document.querySelectorAll('[data-sidebar-toggle]')) {
    const label = sidebarToggleLabel(toggle.dataset, collapsed);
    if (label === undefined) continue;
    toggle.setAttribute('aria-label', label);
    toggle.setAttribute('title', label);
  }
  const key = root.dataset.persistKey;
  if (key && storage()) storage().setItem(key, collapsed ? '0' : '1');
}

function restoreSidebars(root = document) {
  const elements = [];
  if (root.matches?.('[data-collapse-root][data-persist-key]')) elements.push(root);
  elements.push(...(root.querySelectorAll?.('[data-collapse-root][data-persist-key]') ?? []));
  for (const el of elements) {
    const open = sidebarIsOpen(storage()?.getItem(el.dataset.persistKey) ?? null);
    setCollapsed(el, !open);
  }
}

function toggleCollapsibleSection(toggle) {
  const section = toggle.closest('[data-section]');
  const body = section?.querySelector('[data-section-body]');
  if (!body) return;
  const open = body.style.display === 'none';
  body.style.display = open ? '' : 'none';
  toggle.setAttribute('aria-expanded', String(open));
}

function toggleCollapsiblePanel(toggle) {
  const panel = toggle.closest('[data-collapsible]');
  const body = panel?.querySelector('[data-collapsible-body]');
  if (!panel || !body) return;
  const collapsed = !panel.classList.contains('side-panel-collapsed');
  panel.classList.toggle('side-panel-collapsed', collapsed);
  body.hidden = collapsed;
  toggle.setAttribute('aria-expanded', String(!collapsed));
  toggle.querySelector('span').textContent = collapsed ? '▸' : '▾';
}

// The appearance controls of one document. The document, the request function, the color scheme query and the warning
// are passed in, so the glue can be tested with a fake document; the page passes the real ones (see appearanceControls).
// The saved look is read from the page's state block on first use. A block that is missing is reported once and looked
// up again on the next use, so one that arrives later still activates the controls; a block that is there but unusable
// is reported once with its cause and kept as unusable, so it is not parsed again on every call.
export function createAppearanceControls({ doc, fetchImpl, prefersDark: isDark, warn = (...args) => console.warn(...args) }) {
  // undefined: the page was not read yet. null: the block was read and is unusable (kept, so it is not parsed again).
  let session;
  let warnedMissing = false;

  function load() {
    if (session !== undefined) return session;
    const element = doc.getElementById(APPEARANCE_STATE_ID);
    if (!element) {
      if (!warnedMissing) warn('appearance: no #appearance-state element on this page; the appearance controls stay inactive');
      warnedMissing = true;
      return null;
    }
    const parsed = parseAppearanceState(element.textContent);
    if (!parsed.settings) {
      warn(`appearance: the #appearance-state element cannot be used (${parsed.problem}); the appearance controls stay inactive`);
      session = null;
      return session;
    }
    session = createAppearanceSession({
      initial: parsed.settings,
      save: (settings) => saveAppearance(fetchImpl, settings),
      reset: () => resetAppearanceOnServer(fetchImpl),
      onError: (error) => {
        warn('appearance', error);
        showSaveFailure(true);
      },
      onSaved: () => showSaveFailure(false),
    });
    return session;
  }

  // The notice inside the appearance card: shown while the last save or reset was refused.
  function showSaveFailure(failed) {
    for (const notice of doc.querySelectorAll('[data-appearance-error]')) notice.hidden = !failed;
  }

  // Applies the settings to the document and the controls. Nothing is saved here.
  function show(settings) {
    applyAppearance(doc.documentElement, settings, isDark());
    markAppearance(doc, settings);
    updateThemeIndicators(doc, settings.theme);
  }

  // Applies a change at once and saves the full set of settings.
  function setAppearance(change) {
    const current = load();
    if (!current) return;
    show(current.update(change));
    current.save();
  }

  return {
    setAppearance,
    async resetAppearance() {
      const current = load();
      if (!current) return;
      if (await current.reset()) show(current.settings);
    },
    // Shows the in-memory settings again, on the controls a swap just rendered too.
    restore() {
      const current = load();
      if (current) show(current.settings);
    },
    // A slider moves the look at once; the saved value follows when the user lets go of it (change).
    onRange(event, save) {
      const range = event.target?.closest?.('[data-appearance-range]');
      if (!range) return;
      const current = load();
      if (!current) return;
      show(current.update({ [range.dataset.appearanceRange]: Number(range.value) }));
      if (save) current.save();
    },
    // The sidebar selector: system, light, dark, then system again.
    cycleTheme() {
      const current = load();
      if (current) setAppearance({ theme: nextThemeMode(current.settings.theme) });
    },
  };
}

// The page's fetch is looked up at each request, not when the controls are created, so a replaced global is honoured.
const lateBoundFetch = (...args) => globalThis.fetch(...args);

let controls = null;

// The controls of this document, created on first use.
function appearanceControls() {
  controls ??= createAppearanceControls({ doc: document, fetchImpl: lateBoundFetch, prefersDark });
  return controls;
}

function updateThemeIndicators(doc, choice) {
  let label = '⚙ Auto';
  if (choice === 'dark') label = '☾ Oscuro';
  else if (choice === 'light') label = '☀ Claro';
  for (const el of doc.querySelectorAll('[data-active-theme-label]')) {
    el.textContent = label;
  }
}

function setSessionBarOpen(root, open) {
  const body = root.querySelector('[data-session-bar-body]');
  const toggle = root.querySelector('[data-session-bar-toggle]');
  const chevron = root.querySelector('[data-session-bar-chevron]');
  if (!body) return;
  body.classList.toggle('hidden', !open);
  body.classList.toggle('flex', open);
  if (toggle) toggle.setAttribute('aria-expanded', String(open));
  if (chevron) {
    chevron.textContent = open ? '▴' : '▾';
  }
  if (storage()) storage().setItem(SESSION_BAR_STORAGE_KEY, open ? '1' : '0');
}

function toggleSessionBar(toggle) {
  const root = toggle.closest('[data-session-bar-root]');
  if (!root) return;
  const body = root.querySelector('[data-session-bar-body]');
  const open = body ? body.classList.contains('hidden') : false;
  setSessionBarOpen(root, open);
}

function restoreSessionBar(root = document) {
  const elements = [];
  if (root.matches?.('[data-session-bar-root]')) elements.push(root);
  elements.push(...(root.querySelectorAll?.('[data-session-bar-root]') ?? []));
  for (const el of elements) {
    const open = sessionBarIsOpen(storage()?.getItem(SESSION_BAR_STORAGE_KEY) ?? null);
    setSessionBarOpen(el, open);
  }
}

// Opens the enlarged view of a task image thumbnail. Modified and non-primary clicks keep the link's own behaviour
// (new tab, new window, download). Returns true when the click was handled.
function openLightbox(event) {
  const thumb = event.target.closest?.('[data-image-lightbox]');
  if (!thumb || event.button > 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return false;
  const modal = thumb.closest('section')?.querySelector('[data-lightbox]');
  const img = modal?.querySelector('[data-lightbox-img]');
  if (!modal || !img) return false;
  event.preventDefault();
  img.src = thumb.dataset.src ?? '';
  img.alt = thumb.dataset.alt ?? '';
  modal.style.display = 'flex';
  modal.querySelector('[data-modal-panel]')?.focus();
  return true;
}

function closeModal(modal) {
  modal.style.display = 'none';
}

// Toasts remove themselves after TOAST_DISMISS_MS; arming is idempotent.
function armToasts(root) {
  for (const toast of root.querySelectorAll('[data-toast]')) {
    if (!shouldArmToast(toast)) continue;
    toast.dataset.toastArmed = 'true';
    setTimeout(() => toast.remove(), TOAST_DISMISS_MS);
  }
}

// Fetches the content of a keep-alive pane the first time it is shown. Dock panes are loaded by
// dock.js, which knows about the layout they belong to.
function loadPanes(root) {
  for (const pane of root.querySelectorAll('[data-keep-alive][data-src]')) {
    if (!shouldLoadPane(pane)) continue;
    pane.dataset.loaded = 'true';
    requestFrom(pane, 'GET', pane.dataset.src, { target: pane, swap: 'innerHTML' });
  }
}

function onClick(event) {
  const target = event.target;
  const trigger = target.closest?.('[data-menu-trigger]');
  if (trigger) {
    toggleMenu(trigger);
    return;
  }
  // A click outside every menu, or on an entry of one, closes the open menus.
  if (!target.closest?.('[data-menu]') || target.closest?.('[data-menu-panel]')) closeMenus();

  const collapse = target.closest?.('[data-collapse-toggle]')?.closest('[data-collapse-root]');
  if (collapse) return setCollapsed(collapse, !collapse.hasAttribute('data-collapsed'));

  const sidebarToggle = target.closest?.('[data-sidebar-toggle]');
  if (sidebarToggle) {
    const root = document.getElementById('sidebar-panel');
    if (root) setCollapsed(root, !root.hasAttribute('data-collapsed'));
    return;
  }
  const mobileOpen = target.closest?.('[data-mobile-open][data-target]');
  if (mobileOpen) {
    const root = document.getElementById(mobileOpen.dataset.target);
    root?.setAttribute('data-mobile-open', '');
    const overlay = root?.querySelector('[data-overlay-close]');
    if (overlay) overlay.hidden = false;
    return;
  }
  const overlayClose = target.closest?.('[data-overlay-close]');
  if (overlayClose) {
    const root = overlayClose.closest('[data-collapse-root]');
    root?.removeAttribute('data-mobile-open');
    const overlay = root?.querySelector('[data-overlay-close]');
    if (overlay) overlay.hidden = true;
    return;
  }

  const print = target.closest?.('[data-print-report]');
  if (print) {
    window.print();
    return;
  }

  const section = target.closest?.('[data-section-toggle]');
  if (section) return toggleCollapsibleSection(section);

  const sessionBarToggle = target.closest?.('[data-session-bar-toggle]');
  if (sessionBarToggle) return toggleSessionBar(sessionBarToggle);

  const panel = target.closest?.('[data-collapsible-toggle]');
  if (panel) return toggleCollapsiblePanel(panel);

  const choice = target.closest?.('[data-theme-choice]');
  if (choice) return appearanceControls().setAppearance({ theme: choice.dataset.themeChoice });

  const paletteChoice = target.closest?.('[data-palette-choice]');
  if (paletteChoice) return appearanceControls().setAppearance({ palette: paletteChoice.dataset.paletteChoice });

  const appearanceChoice = target.closest?.('[data-appearance-choice]');
  if (appearanceChoice) {
    const [key, value] = appearanceChoice.dataset.appearanceChoice.split(':');
    return appearanceControls().setAppearance({ [key]: value });
  }
  if (target.closest?.('[data-appearance-reset]')) return appearanceControls().resetAppearance();

  const cycle = target.closest?.('[data-theme-cycle]');
  if (cycle) return appearanceControls().cycleTheme();

  const boardTab = target.closest?.('[data-board-tab], .board-tabs [role="tab"]');
  if (boardTab) {
    switchBoardTab(boardTab);
    return;
  }

  const addToGraph = target.closest?.('[hx-post*="/add-to-graph"]');
  if (addToGraph) {
    try {
      globalThis.sessionStorage?.setItem(BOARD_TAB_STORAGE_KEY, 'graph');
    } catch {}
  }

  if (openLightbox(event)) return;

  const close = target.closest?.('[data-modal-close]');
  if (close) return closeModal(close.closest('[data-modal]'));
  if (target.matches?.('[data-modal]') && isBackdropClick(event, target)) return closeModal(target);

  const dismiss = target.closest?.('[data-toast-dismiss]');
  if (dismiss) dismiss.closest('[data-toast]')?.remove();
}

function onKeyDown(event) {
  if (event.key !== 'Escape') return;
  closeMenus();
  for (const modal of document.querySelectorAll('[data-modal]')) {
    if (modal.style.display !== 'none') closeModal(modal);
  }
}

// Sets up reactive search and project filtering on the dashboard tasks lists.
export function setupDashboardFilters(root = document) {
  const searchInput = root.querySelector ? root.querySelector('#dashboard-search-input') : null;
  const projectSelect = root.querySelector ? root.querySelector('#dashboard-project-filter') : null;
  const container = root.querySelector ? root.querySelector('.dashboard-tasks-container') : null;
  if (!container && !searchInput && !projectSelect) return;

  const applyFilter = () => {
    const q = (searchInput?.value || '').trim().toLowerCase();
    const p = projectSelect?.value || '';

    const cards = container?.querySelectorAll('[data-dashboard-task]') || [];
    const visible = { attention: 0, running: 0, pending: 0 };

    cards.forEach((card) => {
      const text = card.dataset.searchText || '';
      const workspace = card.dataset.workspaceId || '';
      const matchesSearch = !q || text.includes(q);
      const matchesProject = !p || workspace === p;
      const isVisible = matchesSearch && matchesProject;

      card.style.display = isVisible ? '' : 'none';
      if (isVisible) {
        const key = card.closest('[data-section]')?.dataset.section;
        if (key in visible) visible[key]++;
      }
    });

    for (const key of Object.keys(visible)) {
      const empty = container?.querySelector(`[data-empty="${key}"]`);
      if (empty) empty.classList.toggle('hidden', visible[key] > 0);
    }
  };

  if (searchInput && !searchInput._filterInitialized) {
    searchInput._filterInitialized = true;
    searchInput.addEventListener('input', applyFilter);
  }
  if (projectSelect && !projectSelect._filterInitialized) {
    projectSelect._filterInitialized = true;
    projectSelect.addEventListener('change', applyFilter);
  }
}

// Error fragments (4xx and 5xx) are swapped in, so the message the server rendered reaches the user.
// 204 means "nothing to swap". Without this htmx ignores error responses and the user sees nothing.
function configureHtmx() {
  if (typeof htmx === 'undefined') return;
  htmx.config.responseHandling = [
    { code: '204', swap: false },
    { code: '[23]..', swap: true },
    { code: '[45]..', swap: true, error: false },
  ];
}

function init() {
  configureHtmx();
  document.addEventListener('click', onClick);
  document.addEventListener('keydown', onKeyDown);
  // The file panel of a running task and the poll of its editors (task_files_panel.js, poll_guard.js).
  installTaskFiles();
  // The search window of a running task: double Shift or its magnifier (task_search.js).
  installTaskSearch();
  installPollGuard();
  // A swap that replaces an open mobile panel (a task action answers the whole task) must not close it.
  let reopen = [];
  document.body.addEventListener('htmx:beforeSwap', (event) => {
    reopen = openMobilePanels(event.detail?.target);
  });
  document.body.addEventListener('htmx:afterSettle', (event) => {
    if (reopen.length > 0) {
      reopenMobilePanels(reopen);
      reopen = [];
    }
    if (event.target instanceof Element) {
      armToasts(event.target);
      loadPanes(event.target);
      restoreSidebars(event.target);
      restoreSessionBar(event.target);
      appearanceControls().restore();
      restoreBoardTab(event.target);
      setupDashboardFilters(event.target);
      // Moving or opening tabs closes the mobile sidebar overlay.
      if (event.target.id === 'dock') closeMobilePanel(document.getElementById('sidebar-panel'));
    }
  });
  restoreSidebars();
  restoreSessionBar();
  appearanceControls().restore();
  document.addEventListener('input', (event) => appearanceControls().onRange(event, false));
  document.addEventListener('change', (event) => appearanceControls().onRange(event, true));
  armToasts(document);
  loadPanes(document);
  restoreBoardTab(document);
  setupDashboardFilters(document);
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
}

// Client-owned state: the open or closed state of a dropdown menu and of a sidebar section lives in these attributes,
// set by the click handlers above; the server always renders them closed or open by default.
const CLIENT_OWNED = [
  ['style', '[data-menu-panel], [data-section-body]'],
  ['aria-expanded', '[data-menu-trigger], [data-section-toggle], [data-search-toggle]'],
  ['hidden', '[data-search-panel]'],
  // The branch the user picked while the remotes were being fetched: the refreshed list was requested before the pick,
  // so it carries the old choice and must not overwrite the new one.
  ['selected', '[data-keep-selection] option'],
  // The mobile button that brings the file panel back is shown by the panel (task_files_panel.js), not by the page.
  ['hidden', '[data-task-files-reopen]'],
];

// keepClientState is the idiomorph hook that stops a refresh from resetting those attributes: without it every
// refresh of the sidebar closes the menu the user just opened and reopens the sections they collapsed.
export function keepClientState(name, node) {
  for (const [attribute, selector] of CLIENT_OWNED) {
    if (name === attribute && node?.matches?.(selector)) return false;
  }
  if (keepsTabChoice(name, node)) return false;
  return undefined;
}

// The tab the user picked on a board or the dashboard is client state too: the pane's data-tab and the segment's
// aria-selected and segment-selected class. A refresh renders the server default, which would move the user back to the
// list while the graph is selected. Only a control the user picked from is kept; one nobody picked from follows the server.
export function keepsTabChoice(name, node) {
  if (!node) return false;
  if (name === 'data-tab') return node.matches?.('.board-panes, .dashboard-panes') === true && node._tabChosen === true;
  if (name !== 'aria-selected' && name !== 'class') return false;
  if (node.getAttribute?.('role') !== 'tab') return false;
  return node.closest?.('.board-tabs')?._tabChosen === true;
}

registerMorphHook(keepClientState);

// A dialog the user opened is a modal whose display is not 'none'. A panel of a live region holds its dialog as a direct
// child (the finish preview, the subagents dialog); the related projects form holds its chooser one level down, and keeps
// the choices the user has not saved yet.
const DIALOG_SELECTOR = '[data-modal]';
const CHECKBOX_SELECTOR = 'input[type="checkbox"]';

function isOpenDialog(node) {
  return node?.matches?.(DIALOG_SELECTOR) === true && node.style?.display !== 'none';
}

function holdsOpenPanel(node) {
  if (Array.from(node.children ?? []).some(isOpenDialog)) return true;
  if (!node.matches?.('[data-task-related-projects]')) return false;
  if (Array.from(node.querySelectorAll(DIALOG_SELECTOR)).some(isOpenDialog)) return true;
  const unsaved = Array.from(node.querySelectorAll(CHECKBOX_SELECTOR)).some((box) => box.checked !== box.defaultChecked);
  return unsaved || (node.querySelector('[data-related-filter]')?.value ?? '') !== '';
}

// keepsOpenPanels is the idiomorph hook of a live region (the status and the actions of a task, which refresh on the page
// stream, chat or terminal). A refresh answers the region without the panels the user opened and without their unsaved choices, so the
// element that holds one keeps its content. The sections around it are still refreshed, so the actions stay current.
// The same holds inside an element marked data-keep-open-panels: a block that refreshes by itself without being a live
// region (the project fields of the create form). Outside both nothing is kept.
export function keepsOpenPanels(oldNode) {
  if (!oldNode?.closest?.('[data-live-refresh]') && !oldNode?.closest?.('[data-keep-open-panels]')) return undefined;
  return holdsOpenPanel(oldNode) ? false : undefined;
}

registerMorphNodeHook(keepsOpenPanels);

// The detail tabs of a task keep the panes their answer does not carry (task_panes.js).
registerMorphNodeHook(keepTaskPane);

// The permissions screen holds a click on a card that just moved under the cursor (see permissions_guard.js). It does nothing
// on a page without that screen.
installPermissionsGuard();

// Each bot page tells the server whether its change history is open, so a memory or skill change refreshes it only then.
installBotsHistory();

// The Settings screen opens the sign-in page of a cloud account once, in a new tab (see cloud_accounts.js). It does nothing on a
// page without that card.
installCloudAccountOpen();
installCloudAccountMorphKeep();

// A bot's page keeps the tab the user leaves, hidden, so coming back shows the same panel (bots_tabs.js, S11).
installBotsTabs();

// The editor of an MCP server shows the fields of the kind chosen (bots_mcp_kind.js). It does nothing without that editor.
installMcpKind();
installProviderKind();
registerProviderLogin(registerMorphNodeHook);

// A click on the tab that is already active does nothing; the listener left on it must not answer the strip again
// (active_tab_guard.js).
installActiveTabGuard();

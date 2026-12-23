// Navigation accordions of the sidebar (sections marked data-nav-key). They start closed; this module
// reopens the ones the user left open (localStorage) and opens the one that holds the focused page.

export const STORAGE_KEY = 'iwf-nav-groups-open';

// parseOpenKeys reads the stored list of open group keys; anything unreadable means none.
export function parseOpenKeys(raw) {
  try {
    const keys = JSON.parse(raw ?? '[]');
    return Array.isArray(keys) ? keys.filter((key) => typeof key === 'string') : [];
  } catch {
    return [];
  }
}

// withKey returns the keys with `key` present or absent, without duplicates.
export function withKey(keys, key, open) {
  const rest = keys.filter((existing) => existing !== key);
  return open ? [...rest, key] : rest;
}

function store() {
  try {
    return globalThis.localStorage;
  } catch {
    return null;
  }
}

// The open/closed state mirrors what ui.js does for any [data-section] (inline display and aria-expanded);
// ui.js is not imported because it has side effects, so the two stay in step through that markup contract.
export function setSectionOpen(section, open) {
  const body = section.querySelector('[data-section-body]');
  const toggle = section.querySelector('[data-section-toggle]');
  if (!body || !toggle) return;
  body.style.display = open ? '' : 'none';
  toggle.setAttribute('aria-expanded', String(open));
}

export function isSectionOpen(section) {
  return section.querySelector('[data-section-toggle]')?.getAttribute('aria-expanded') === 'true';
}

// The group of the current page, or null.
function currentSection(root) {
  return root.querySelector('[data-nav-key] a.sidebar-nav[aria-current="page"]')?.closest('[data-nav-key]') ?? null;
}

// observeDom reports a change of the current page (aria-current) and of any section toggle (aria-expanded).
function observeDom(root, { onCurrent, onToggle }) {
  new MutationObserver((records) => {
    if (records.some((record) => record.attributeName === 'aria-current')) onCurrent();
    if (records.some((record) => record.attributeName === 'aria-expanded')) onToggle();
  }).observe(root.body, { subtree: true, attributes: true, attributeFilter: ['aria-current', 'aria-expanded'] });
}

// setupSidebarGroups restores the groups the user left open, opens the group of the current page and
// remembers every later change of the toggles. A group opened only because it holds the current page is
// not remembered. `storage` and `observe` are injectable for tests.
export function setupSidebarGroups(root = document, { storage = store(), observe = observeDom } = {}) {
  if (!root.body) return;
  const sections = [...root.querySelectorAll('[data-nav-key]')];
  let raw = null;
  try {
    raw = storage?.getItem(STORAGE_KEY) ?? null;
  } catch {
    // Storage may be unavailable; every group starts closed.
  }
  const stored = parseOpenKeys(raw);
  const autoOpened = new Set();

  sections.forEach((section) => {
    if (stored.includes(section.dataset.navKey)) setSectionOpen(section, true);
  });

  const openCurrentGroup = () => {
    const section = currentSection(root);
    if (section && !isSectionOpen(section)) {
      autoOpened.add(section.dataset.navKey);
      setSectionOpen(section, true);
    }
  };

  const remember = () => {
    let keys = [];
    sections.forEach((section) => {
      const key = section.dataset.navKey;
      if (!isSectionOpen(section)) autoOpened.delete(key);
      keys = withKey(keys, key, isSectionOpen(section) && !autoOpened.has(key));
    });
    try {
      storage?.setItem(STORAGE_KEY, JSON.stringify(keys));
    } catch {
      // Storage may be unavailable; the groups simply are not remembered.
    }
  };

  openCurrentGroup();
  observe(root, { onCurrent: openCurrentGroup, onToggle: remember });
}

if (typeof document !== 'undefined') setupSidebarGroups(document);

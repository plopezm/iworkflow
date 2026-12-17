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

export function setSectionOpen(section, open) {
  const body = section.querySelector('[data-section-body]');
  const toggle = section.querySelector('[data-section-toggle]');
  if (!body || !toggle) return;
  body.style.display = open ? '' : 'none';
  toggle.setAttribute('aria-expanded', String(open));
}

function isOpen(section) {
  return section.querySelector('[data-section-toggle]')?.getAttribute('aria-expanded') === 'true';
}

// openCurrentGroup opens the group of the link that is the current page (not persisted).
export function openCurrentGroup(root = document) {
  const current = root.querySelector('[data-nav-key] a.sidebar-nav[aria-current="page"]');
  const section = current?.closest('[data-nav-key]');
  if (section && !isOpen(section)) setSectionOpen(section, true);
}

export function setupSidebarGroups(root = document) {
  if (!root.body) return;
  let keys = parseOpenKeys(store()?.getItem(STORAGE_KEY) ?? null);
  root.querySelectorAll('[data-nav-key]').forEach((section) => {
    if (keys.includes(section.dataset.navKey)) setSectionOpen(section, true);
  });
  openCurrentGroup(root);

  // ui.js flips the section in its own click handler; read the result once it has run.
  root.addEventListener('click', (event) => {
    const toggle = event.target.closest?.('[data-section-toggle]');
    const section = toggle?.closest('[data-nav-key]');
    if (!section) return;
    setTimeout(() => {
      keys = withKey(keys, section.dataset.navKey, isOpen(section));
      try {
        store()?.setItem(STORAGE_KEY, JSON.stringify(keys));
      } catch {
        // Storage may be unavailable; the group simply is not remembered.
      }
    }, 0);
  });
  new MutationObserver(() => openCurrentGroup(root)).observe(root.body, {
    subtree: true,
    attributes: true,
    attributeFilter: ['aria-current'],
  });
}

if (typeof document !== 'undefined') setupSidebarGroups(document);

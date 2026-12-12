// Color scheme, color theme and glass look of the interface. The saved values live on the server (SQLite, see
// internal/modules/preferences); the server renders them into the page, so nothing is stored in the browser.
//
// This module applies the settings to the document, reflects them on the controls and saves them. The settings the
// page holds in memory are the truth between saves: every save sends the full set, so one failed save is repaired
// by the next one and never resets the other controls.

export const APPEARANCE_STATE_ID = 'appearance-state';
export const APPEARANCE_ENDPOINT = '/preferences/appearance';
export const APPEARANCE_RESET_ENDPOINT = '/preferences/appearance/reset';

const FIELDS = ['theme', 'palette', 'panel', 'blur', 'window', 'bubbles', 'glow'];
const THEME_NEXT = Object.freeze({ system: 'light', light: 'dark', dark: 'system' });

// Keeps the known fields of a settings object. Returns null when the text is not an object.
export function readAppearanceState(text) {
  let value;
  try {
    value = JSON.parse(text);
  } catch {
    return null;
  }
  if (!value || typeof value !== 'object') return null;
  return pickSettings(value);
}

export function pickSettings(value) {
  const settings = {};
  for (const field of FIELDS) settings[field] = value[field];
  return settings;
}

// The theme a choice shows: light or dark, and system resolves through the browser's preference.
export function resolveTheme(choice, prefersDark) {
  if (choice === 'light' || choice === 'dark') return choice;
  return prefersDark ? 'dark' : 'light';
}

// The theme the selector cycles to: system, light, dark, then system again.
export function nextThemeMode(choice) {
  return THEME_NEXT[choice] ?? 'light';
}

// The CSS variables and attributes that express the settings on the document.
export function appearanceStyle(settings) {
  return {
    vars: {
      '--glass-n': String(100 - settings.panel),
      '--glass-blur-px': `${settings.blur}px`,
      '--window-tint': String(100 - settings.window),
    },
    attrs: { 'data-bubbles': settings.bubbles, 'data-glow': settings.glow },
  };
}

// Applies every setting to the root element. The default palette removes data-palette so the base variables apply.
export function applyAppearance(root, settings, prefersDark) {
  const { vars, attrs } = appearanceStyle(settings);
  for (const [name, value] of Object.entries(vars)) root.style.setProperty(name, value);
  for (const [name, value] of Object.entries(attrs)) root.setAttribute(name, value);
  root.setAttribute('data-theme-mode', settings.theme);
  root.setAttribute('data-theme', resolveTheme(settings.theme, prefersDark));
  if (settings.palette && settings.palette !== 'default') root.setAttribute('data-palette', settings.palette);
  else root.removeAttribute('data-palette');
}

// Reflects the settings on the controls of the settings screen and the selector of the sidebar.
export function markAppearance(root, settings) {
  for (const input of root.querySelectorAll('[data-appearance-range]')) {
    const key = input.dataset.appearanceRange;
    if (key in settings) input.value = String(settings[key]);
  }
  for (const output of root.querySelectorAll('[data-appearance-output]')) {
    const key = output.dataset.appearanceOutput;
    if (key in settings) output.textContent = `${settings[key]} ${output.dataset.appearanceUnit ?? ''}`.trim();
  }
  markChoices(root.querySelectorAll('[data-appearance-choice]'), (button) => {
    const [key, value] = button.dataset.appearanceChoice.split(':');
    return settings[key] === value;
  });
  markChoices(root.querySelectorAll('[data-theme-choice]'), (button) => button.dataset.themeChoice === settings.theme);
  markChoices(root.querySelectorAll('[data-palette-choice]'), (button) => button.dataset.paletteChoice === settings.palette);
}

function markChoices(buttons, isSelected) {
  for (const button of buttons) {
    const selected = isSelected(button);
    button.setAttribute('aria-pressed', String(selected));
    button.classList.toggle('chip-selected', selected);
  }
}

// POSTs the full settings and resolves with the saved ones. Rejects when the server does not keep them.
export async function saveAppearance(fetchImpl, settings) {
  const response = await fetchImpl(APPEARANCE_ENDPOINT, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify(pickSettings(settings)),
  });
  if (!response.ok) throw new Error(`appearance not saved: HTTP ${response.status}`);
  return pickSettings(await response.json());
}

// POSTs the reset and resolves with the defaults the server stored.
export async function resetAppearanceOnServer(fetchImpl) {
  const response = await fetchImpl(APPEARANCE_RESET_ENDPOINT, { method: 'POST', credentials: 'same-origin' });
  if (!response.ok) throw new Error(`appearance not reset: HTTP ${response.status}`);
  return pickSettings(await response.json());
}

// Holds the settings the page shows. update() changes them in memory; save() and reset() run one after another,
// and each save sends the settings as they are when it runs. A failed request calls onError and leaves the
// settings in memory, so the next save sends them again.
export function createAppearanceSession({ initial, save, reset, onError = () => {} }) {
  let current = pickSettings(initial);
  let queue = Promise.resolve();
  const enqueue = (task) => {
    const run = queue.then(task).catch((error) => {
      onError(error);
    });
    queue = run;
    return run;
  };
  return {
    get settings() {
      return current;
    },
    update(change) {
      current = { ...current, ...change };
      return current;
    },
    save() {
      return enqueue(() => save(current));
    },
    // Resolves with the defaults the server stored, or undefined when the reset failed.
    reset() {
      return enqueue(async () => {
        current = pickSettings(await reset());
        return current;
      });
    },
  };
}

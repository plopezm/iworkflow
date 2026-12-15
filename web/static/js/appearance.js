// Color scheme, color theme and glass look of the interface. The saved values live on the server (SQLite, see
// internal/modules/preferences); the server renders them into the page with the slider ranges and the defaults, so
// nothing is stored in the browser.
//
// This module applies the settings to the document, reflects them on the controls and saves them. The settings the
// page holds in memory are the truth between saves: every save sends the full set, so one failed save is repaired
// by the next one and never resets the other controls.
//
// Where values are checked, each layer does one thing:
// - readAppearanceState normalizes the page's state block: out-of-range numbers are clamped and unusable values take
//   the defaults the block carries. It is the only normalizer on the client.
// - saveAppearance and resetAppearanceOnServer only pick the seven fields from the answer. The server validates and
//   clamps every value it stores, and its answer is trusted.
// - the session applies what those layers return; it neither picks nor clamps.

export const APPEARANCE_STATE_ID = 'appearance-state';
export const APPEARANCE_ENDPOINT = '/preferences/appearance';
export const APPEARANCE_RESET_ENDPOINT = '/preferences/appearance/reset';

const FIELDS = ['theme', 'palette', 'panel', 'blur', 'window', 'bubbles', 'glow', 'agentFont'];
const SLIDERS = ['panel', 'blur', 'window'];
// The choices the client knows. They mirror internal/modules/preferences/domain/models; a Go test pins the palette list.
const CHOICES = Object.freeze({
  theme: ['system', 'light', 'dark'],
  palette: ['default', 'ocean', 'forest', 'sunset', 'rose'],
  bubbles: ['rounded', 'classic'],
  glow: ['on', 'off'],
  agentFont: ['small', 'normal', 'large', 'xlarge'],
});
const THEME_NEXT = Object.freeze({ system: 'light', light: 'dark', dark: 'system' });

const isObject = (value) => value !== null && typeof value === 'object' && !Array.isArray(value);

// A value the client can use as it is. Sliders take any finite number (out-of-range ones are clamped later); the
// choices take only the listed names.
function usable(field, raw) {
  if (SLIDERS.includes(field)) return typeof raw === 'number' && Number.isFinite(raw);
  return CHOICES[field].includes(raw);
}

// A usable value brought into shape: sliders are rounded and clamped to their range, choices are returned as they are.
function settle(field, raw, limits) {
  if (!SLIDERS.includes(field)) return raw;
  const { min, max } = limits[field];
  return Math.min(max, Math.max(min, Math.round(raw)));
}

function validRanges(limits) {
  return isObject(limits) && SLIDERS.every((field) => {
    const range = limits[field];
    return isObject(range) && Number.isFinite(range.min) && Number.isFinite(range.max) && range.min <= range.max;
  });
}

// The defaults a state carries must be usable as they are, sliders included: they are what the page falls back to.
function validDefaults(defaults, limits) {
  return isObject(defaults) && FIELDS.every((field) => {
    if (!usable(field, defaults[field])) return false;
    if (!SLIDERS.includes(field)) return true;
    return settle(field, defaults[field], limits) === defaults[field];
  });
}

// Reads the state block the server rendered. Returns { settings } with every field usable, or { problem } saying why
// the block cannot be used. A block without usable slider ranges or defaults is not used at all.
export function parseAppearanceState(text) {
  let value;
  try {
    value = JSON.parse(text);
  } catch {
    return { problem: 'not JSON' };
  }
  if (!isObject(value)) return { problem: 'not an object' };
  if (!validRanges(value.limits)) return { problem: 'no usable slider ranges' };
  if (!validDefaults(value.defaults, value.limits)) return { problem: 'no usable defaults' };

  const settings = {};
  for (const field of FIELDS) {
    settings[field] = usable(field, value[field]) ? settle(field, value[field], value.limits) : value.defaults[field];
  }
  return { settings };
}

// The settings of a usable state block, or null when the block cannot be used.
export function readAppearanceState(text) {
  return parseAppearanceState(text).settings ?? null;
}

// Keeps the eight fields of an answer from the server. Used by the request helpers only; see the note at the top.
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
    attrs: { 'data-bubbles': settings.bubbles, 'data-glow': settings.glow, 'data-agent-font': settings.agentFont },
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

// POSTs the full settings and resolves with the settings the server stored. Rejects when the server does not keep them.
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

// Holds the settings the page shows. update() changes them at once, in memory. save() and reset() run one after
// another in one queue, and a save sends the settings as they are when it starts.
//
// A request does not replace what the user did meanwhile. Each change made while a save or reset is in flight is
// recorded and applied again on top of the server's answer: a save's answer reconciles the settings the server
// clamped, and a reset's answer is the base the user's later changes sit on. A failed request calls onError and
// leaves the settings in memory, so the next save sends them again. onSaved runs after every accepted request.
export function createAppearanceSession({ initial, save, reset, onError = () => {}, onSaved = () => {} }) {
  let current = { ...initial };
  let queue = Promise.resolve();
  // One record per request in flight: the changes made since it started.
  const inFlight = new Set();
  const replay = (changes) => changes.reduce((settings, change) => ({ ...settings, ...change }), {});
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
      for (const changes of inFlight) changes.push(change);
      return current;
    },
    save() {
      return enqueue(async () => {
        const changes = [];
        inFlight.add(changes);
        let saved;
        try {
          saved = await save(current);
        } finally {
          inFlight.delete(changes);
        }
        if (!isObject(saved)) throw new Error('the save answered no settings');
        current = { ...saved, ...replay(changes) };
        onSaved();
      });
    },
    // Recorded from the moment reset is requested: a change made while the reset is queued or on its way is kept.
    // Resolves with the settings after the reset, or undefined when the reset failed.
    reset() {
      const changes = [];
      inFlight.add(changes);
      return enqueue(async () => {
        let defaults;
        try {
          defaults = await reset();
        } finally {
          inFlight.delete(changes);
        }
        if (!isObject(defaults)) throw new Error('the reset answered no settings');
        current = { ...defaults, ...replay(changes) };
        onSaved();
        return current;
      });
    },
  };
}

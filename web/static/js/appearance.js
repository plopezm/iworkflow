// Appearance customization of the glass look: panel transparency, blur, desktop-window transparency, chat bubble
// style and the accent glow. Client-only (localStorage), like the color theme.

export const APPEARANCE_STORAGE_KEY = 'pi-appearance';

// panel: % of transparency of the glass panels; blur: px; window: % of transparency of the desktop window (Electron).
export const APPEARANCE_DEFAULTS = Object.freeze({ panel: 28, blur: 14, window: 42, bubbles: 'rounded', glow: 'on' });
export const APPEARANCE_LIMITS = Object.freeze({ panel: [0, 80], blur: [0, 30], window: [0, 90] });
const CHOICES = Object.freeze({ bubbles: ['rounded', 'classic'], glow: ['on', 'off'] });

function parse(stored) {
  if (stored && typeof stored === 'object') return stored;
  try {
    const value = JSON.parse(stored);
    return value && typeof value === 'object' ? value : {};
  } catch {
    return {};
  }
}

// Any stored value (object or JSON text) becomes a complete, in-range settings object.
export function normalizeAppearance(stored) {
  const raw = parse(stored);
  const result = { ...APPEARANCE_DEFAULTS };
  for (const [key, [min, max]] of Object.entries(APPEARANCE_LIMITS)) {
    const value = Number(raw[key]);
    if (raw[key] !== null && raw[key] !== '' && Number.isFinite(value)) {
      result[key] = Math.min(max, Math.max(min, Math.round(value)));
    }
  }
  for (const [key, allowed] of Object.entries(CHOICES)) {
    if (allowed.includes(raw[key])) result[key] = raw[key];
  }
  return result;
}

// The CSS variables and root attributes that express the settings.
export function appearanceStyle(settings) {
  const s = normalizeAppearance(settings);
  return {
    vars: {
      '--glass-n': String(100 - s.panel),
      '--glass-blur-px': `${s.blur}px`,
      '--window-tint': String(100 - s.window),
    },
    attrs: { 'data-bubbles': s.bubbles, 'data-glow': s.glow },
  };
}

export function applyAppearance(root, settings) {
  const { vars, attrs } = appearanceStyle(settings);
  for (const [name, value] of Object.entries(vars)) root.style.setProperty(name, value);
  for (const [name, value] of Object.entries(attrs)) root.setAttribute(name, value);
}

export function loadAppearance(storage) {
  try {
    return normalizeAppearance(storage?.getItem(APPEARANCE_STORAGE_KEY));
  } catch {
    return normalizeAppearance(null);
  }
}

export function saveAppearance(storage, settings) {
  try {
    storage?.setItem(APPEARANCE_STORAGE_KEY, JSON.stringify(normalizeAppearance(settings)));
  } catch {
    // Storage can be full or blocked: the setting then lasts until the page closes.
  }
}

// Reflects the settings on the controls of the settings card.
export function markAppearance(root, settings) {
  const s = normalizeAppearance(settings);
  for (const input of root.querySelectorAll('[data-appearance-range]')) {
    const key = input.dataset.appearanceRange;
    if (key in s) input.value = String(s[key]);
  }
  for (const output of root.querySelectorAll('[data-appearance-output]')) {
    const key = output.dataset.appearanceOutput;
    if (key in s) output.textContent = key === 'blur' ? `${s[key]} px` : `${s[key]} %`;
  }
  for (const button of root.querySelectorAll('[data-appearance-choice]')) {
    const [key, value] = button.dataset.appearanceChoice.split(':');
    const selected = s[key] === value;
    button.setAttribute('aria-pressed', String(selected));
    button.classList.toggle('chip-selected', selected);
  }
}

// Applies one change (a range or a choice) and persists the result. Returns the new settings.
export function updateAppearance(storage, root, change) {
  const next = normalizeAppearance({ ...loadAppearance(storage), ...change });
  saveAppearance(storage, next);
  applyAppearance(root.documentElement ?? root, next);
  return next;
}

export function resetAppearance(storage, root) {
  try {
    storage?.removeItem(APPEARANCE_STORAGE_KEY);
  } catch {
    // Nothing stored or storage blocked: the defaults apply anyway.
  }
  const next = normalizeAppearance(null);
  applyAppearance(root.documentElement ?? root, next);
  return next;
}

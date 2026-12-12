// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import { APPEARANCE_DEFAULTS, APPEARANCE_STORAGE_KEY, appearanceStyle, loadAppearance, normalizeAppearance, resetAppearance, updateAppearance } from './appearance.js';

function memoryStorage(initial = {}) {
  const data = new Map(Object.entries(initial));
  return { getItem: (k) => (data.has(k) ? data.get(k) : null), setItem: (k, v) => data.set(k, String(v)), removeItem: (k) => data.delete(k) };
}
function fakeRoot() {
  const style = new Map();
  const attrs = new Map();
  return { style: { setProperty: (k, v) => style.set(k, v) }, setAttribute: (k, v) => attrs.set(k, v), style_: style, attrs };
}

test('nothing stored gives the defaults', () => {
  assert.deepEqual(normalizeAppearance(null), APPEARANCE_DEFAULTS);
  assert.deepEqual(normalizeAppearance('not json'), APPEARANCE_DEFAULTS);
});

test('numbers are clamped and rounded, unknown choices fall back', () => {
  const s = normalizeAppearance({ panel: 500, blur: -3, window: '40.6', bubbles: 'square', glow: 'off' });
  assert.deepEqual(s, { panel: 80, blur: 0, window: 41, bubbles: 'rounded', glow: 'off' });
});

test('the settings become the css variables and attributes the stylesheet reads', () => {
  const { vars, attrs } = appearanceStyle({ panel: 40, blur: 8, window: 10, bubbles: 'classic', glow: 'off' });
  assert.deepEqual(vars, { '--glass-n': '60', '--glass-blur-px': '8px', '--window-tint': '90' });
  assert.deepEqual(attrs, { 'data-bubbles': 'classic', 'data-glow': 'off' });
});

test('a change is persisted, applied and merged with what was stored', () => {
  const storage = memoryStorage({ [APPEARANCE_STORAGE_KEY]: JSON.stringify({ blur: 5 }) });
  const root = fakeRoot();
  const next = updateAppearance(storage, root, { panel: 60 });
  assert.equal(next.blur, 5);
  assert.equal(loadAppearance(storage).panel, 60);
  assert.equal(root.style_.get('--glass-n'), '40');
});

test('reset forgets the stored settings and applies the defaults', () => {
  const storage = memoryStorage({ [APPEARANCE_STORAGE_KEY]: JSON.stringify({ blur: 5 }) });
  const root = fakeRoot();
  assert.deepEqual(resetAppearance(storage, root), APPEARANCE_DEFAULTS);
  assert.equal(storage.getItem(APPEARANCE_STORAGE_KEY), null);
  assert.equal(root.style_.get('--glass-blur-px'), '14px');
});

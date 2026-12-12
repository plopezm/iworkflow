// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  appearanceStyle,
  applyAppearance,
  createAppearanceSession,
  markAppearance,
  nextThemeMode,
  readAppearanceState,
  resolveTheme,
  saveAppearance,
  resetAppearanceOnServer,
} from './appearance.js';

const SAVED = Object.freeze({ theme: 'system', palette: 'default', panel: 28, blur: 14, window: 42, bubbles: 'rounded', glow: 'on' });

function fakeRoot() {
  const recordedVars = new Map();
  const recordedAttrs = new Map();
  return {
    style: { setProperty: (name, value) => recordedVars.set(name, value) },
    setAttribute: (name, value) => recordedAttrs.set(name, value),
    removeAttribute: (name) => recordedAttrs.delete(name),
    recordedVars,
    recordedAttrs,
  };
}

// A root whose querySelectorAll answers from a map of selector -> elements.
function fakeControls(map) {
  return { querySelectorAll: (selector) => map[selector] ?? [] };
}

function fakeButton(dataset) {
  const state = { pressed: null, selected: false };
  return {
    dataset,
    state,
    setAttribute: (name, value) => { if (name === 'aria-pressed') state.pressed = value; },
    classList: { toggle: (name, on) => { if (name === 'chip-selected') state.selected = on; } },
  };
}

test('the state the server rendered keeps only the known fields', () => {
  const text = JSON.stringify({ ...SAVED, extra: 'ignored' });
  assert.deepEqual(readAppearanceState(text), SAVED);
});

test('a missing or damaged state is null, so nothing is applied from a guess', () => {
  assert.equal(readAppearanceState(''), null);
  assert.equal(readAppearanceState('not json'), null);
  assert.equal(readAppearanceState('42'), null);
});

test('light and dark are kept; system resolves through the browser preference', () => {
  assert.equal(resolveTheme('light', true), 'light');
  assert.equal(resolveTheme('dark', false), 'dark');
  assert.equal(resolveTheme('system', true), 'dark');
  assert.equal(resolveTheme('system', false), 'light');
});

test('the theme selector cycles system, light, dark and back to system', () => {
  assert.equal(nextThemeMode('system'), 'light');
  assert.equal(nextThemeMode('light'), 'dark');
  assert.equal(nextThemeMode('dark'), 'system');
  assert.equal(nextThemeMode('unknown'), 'light');
});

test('the settings become the css variables and attributes the stylesheet reads', () => {
  const { vars, attrs } = appearanceStyle({ ...SAVED, panel: 40, blur: 8, window: 10, bubbles: 'classic', glow: 'off' });
  assert.deepEqual(vars, { '--glass-n': '60', '--glass-blur-px': '8px', '--window-tint': '90' });
  assert.deepEqual(attrs, { 'data-bubbles': 'classic', 'data-glow': 'off' });
});

test('applying the settings sets the theme, palette and glass attributes on the root', () => {
  const root = fakeRoot();
  applyAppearance(root, { ...SAVED, theme: 'system', palette: 'ocean' }, true);

  assert.equal(root.recordedAttrs.get('data-theme-mode'), 'system');
  assert.equal(root.recordedAttrs.get('data-theme'), 'dark');
  assert.equal(root.recordedAttrs.get('data-palette'), 'ocean');
  assert.equal(root.recordedVars.get('--glass-n'), '72');
  assert.equal(root.recordedVars.get('--glass-blur-px'), '14px');
});

test('the default palette removes data-palette so the base variables apply', () => {
  const root = fakeRoot();
  applyAppearance(root, { ...SAVED, palette: 'rose' }, false);
  applyAppearance(root, { ...SAVED, palette: 'default' }, false);

  assert.equal(root.recordedAttrs.has('data-palette'), false);
  assert.equal(root.recordedAttrs.get('data-theme'), 'light');
});

test('markAppearance reflects the settings on sliders, outputs and every chip group', () => {
  const panel = { dataset: { appearanceRange: 'panel' }, value: '' };
  const output = { dataset: { appearanceOutput: 'blur', appearanceUnit: 'px' }, textContent: '' };
  const bubbles = fakeButton({ appearanceChoice: 'bubbles:classic' });
  const rounded = fakeButton({ appearanceChoice: 'bubbles:rounded' });
  const dark = fakeButton({ themeChoice: 'dark' });
  const ocean = fakeButton({ paletteChoice: 'ocean' });
  const root = fakeControls({
    '[data-appearance-range]': [panel],
    '[data-appearance-output]': [output],
    '[data-appearance-choice]': [bubbles, rounded],
    '[data-theme-choice]': [dark],
    '[data-palette-choice]': [ocean],
  });

  markAppearance(root, { ...SAVED, theme: 'dark', palette: 'ocean', panel: 50, blur: 9, bubbles: 'classic' });

  assert.equal(panel.value, '50');
  assert.equal(output.textContent, '9 px');
  assert.deepEqual([bubbles.state.pressed, bubbles.state.selected], ['true', true]);
  assert.deepEqual([rounded.state.pressed, rounded.state.selected], ['false', false]);
  assert.equal(dark.state.pressed, 'true');
  assert.equal(ocean.state.pressed, 'true');
});

test('a session applies a change at once and saves the full set of settings', async () => {
  const saved = [];
  const session = createAppearanceSession({ initial: SAVED, save: async (settings) => { saved.push(settings); } });

  session.update({ panel: 60 });
  await session.save();

  assert.equal(session.settings.panel, 60);
  assert.deepEqual(saved, [{ ...SAVED, panel: 60 }]);
});

test('a failed save keeps the other controls and the next save repairs it with the full set', async () => {
  const errors = [];
  const sent = [];
  let fail = true;
  const session = createAppearanceSession({
    initial: SAVED,
    save: async (settings) => {
      sent.push(settings);
      if (fail) throw new Error('storage blocked');
    },
    onError: (error) => errors.push(error.message),
  });

  session.update({ blur: 25 });
  await session.save();
  session.update({ window: 70 });
  fail = false;
  await session.save();

  assert.deepEqual(errors, ['storage blocked']);
  assert.equal(session.settings.blur, 25, 'the failed change is not discarded');
  assert.deepEqual(sent[1], { ...SAVED, blur: 25, window: 70 }, 'the next save carries every setting');
});

test('saves run one after another and each one sends the settings it finds when it starts', async () => {
  const started = [];
  let release;
  let calls = 0;
  const session = createAppearanceSession({
    initial: SAVED,
    save: async (settings) => {
      calls += 1;
      started.push(settings.panel);
      if (calls === 1) await new Promise((resolve) => { release = resolve; });
    },
  });
  const tick = () => new Promise((resolve) => setImmediate(resolve));

  session.update({ panel: 10 });
  const first = session.save();
  await tick();
  session.update({ panel: 20 });
  const second = session.save();
  await tick();
  assert.deepEqual(started, [10], 'the second save waits for the first one');

  release();
  await Promise.all([first, second]);
  assert.deepEqual(started, [10, 20]);
});

test('a reset replaces the settings with the defaults the server stored', async () => {
  const session = createAppearanceSession({ initial: { ...SAVED, panel: 80 }, save: async () => {}, reset: async () => SAVED });

  const defaults = await session.reset();

  assert.deepEqual(defaults, SAVED);
  assert.deepEqual(session.settings, SAVED);
});

test('a failed reset keeps the settings in memory and resolves without them', async () => {
  const errors = [];
  const session = createAppearanceSession({
    initial: { ...SAVED, panel: 80 },
    save: async () => {},
    reset: async () => { throw new Error('offline'); },
    onError: (error) => errors.push(error.message),
  });

  assert.equal(await session.reset(), undefined);
  assert.equal(session.settings.panel, 80);
  assert.deepEqual(errors, ['offline']);
});

test('saveAppearance posts the full JSON body to the endpoint and rejects a refused save', async () => {
  const calls = [];
  const ok = async (url, init) => {
    calls.push([url, init]);
    return { ok: true, json: async () => SAVED };
  };
  await saveAppearance(ok, { ...SAVED, extra: 1, theme: 'dark' });

  assert.equal(calls[0][0], '/preferences/appearance');
  assert.equal(calls[0][1].method, 'POST');
  assert.deepEqual(JSON.parse(calls[0][1].body), { ...SAVED, theme: 'dark' });

  const refused = async () => ({ ok: false, status: 400 });
  await assert.rejects(saveAppearance(refused, SAVED), /HTTP 400/);
});

test('resetAppearanceOnServer posts to the reset endpoint and returns the stored defaults', async () => {
  const calls = [];
  const defaults = await resetAppearanceOnServer(async (url, init) => {
    calls.push([url, init.method]);
    return { ok: true, json: async () => SAVED };
  });

  assert.deepEqual(calls, [['/preferences/appearance/reset', 'POST']]);
  assert.deepEqual(defaults, SAVED);
});

// Run with: node --test web/static/js/
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  appearanceStyle,
  applyAppearance,
  createAppearanceSession,
  markAppearance,
  nextThemeMode,
  parseAppearanceState,
  readAppearanceState,
  resolveTheme,
  saveAppearance,
  resetAppearanceOnServer,
} from './appearance.js';

const SAVED = Object.freeze({ theme: 'system', palette: 'default', panel: 28, blur: 14, window: 42, bubbles: 'rounded', glow: 'on', agentFont: 'normal' });
const CHANGED = Object.freeze({ theme: 'dark', palette: 'ocean', panel: 40, blur: 8, window: 10, bubbles: 'classic', glow: 'off', agentFont: 'large' });
// The ranges and defaults the server carries in the state block next to the values.
const LIMITS = Object.freeze({ panel: { min: 0, max: 80 }, blur: { min: 0, max: 30 }, window: { min: 0, max: 90 } });
const DEFAULTS = SAVED;
const stateOf = (values) => ({ ...values, limits: LIMITS, defaults: DEFAULTS });
const tick = () => new Promise((resolve) => setImmediate(resolve));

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

// The save and reset fakes answer the settings they store, as the server does.
function echoingSession(extra = {}) {
  return createAppearanceSession({
    initial: SAVED,
    save: async (settings) => settings,
    reset: async () => SAVED,
    ...extra,
  });
}

// ---- reading the state block the server rendered ----

test('the state the server rendered keeps only the known fields', () => {
  const text = JSON.stringify({ ...stateOf(CHANGED), extra: 'ignored' });
  assert.deepEqual(readAppearanceState(text), CHANGED);
});

test('a missing or damaged state is null, and parseAppearanceState says why', () => {
  assert.equal(readAppearanceState(''), null);
  assert.equal(readAppearanceState('not json'), null);
  assert.equal(readAppearanceState('42'), null);
  assert.deepEqual(parseAppearanceState('not json'), { problem: 'not JSON' });
  assert.deepEqual(parseAppearanceState('[]'), { problem: 'not an object' });
});

test('a state without slider ranges or defaults is unusable and reads as null', () => {
  assert.equal(readAppearanceState(JSON.stringify(CHANGED)), null, 'no limits and no defaults');
  assert.equal(readAppearanceState(JSON.stringify({ ...CHANGED, limits: { panel: LIMITS.panel }, defaults: DEFAULTS })), null, 'blur and window ranges missing');
  assert.equal(readAppearanceState(JSON.stringify({ ...CHANGED, limits: LIMITS })), null, 'no defaults');
  assert.equal(readAppearanceState(JSON.stringify({ ...CHANGED, limits: LIMITS, defaults: { theme: 'system' } })), null, 'defaults without every field');
});

test('a partial state is completed from the defaults it carries', () => {
  const settings = readAppearanceState(JSON.stringify({ theme: 'dark', limits: LIMITS, defaults: DEFAULTS }));

  assert.deepEqual(settings, { ...DEFAULTS, theme: 'dark' });
});

test('numbers out of their range are clamped to the ranges the state carries', () => {
  const settings = readAppearanceState(JSON.stringify({ ...CHANGED, panel: 500, blur: -4, window: 999, limits: LIMITS, defaults: DEFAULTS }));

  assert.deepEqual([settings.panel, settings.blur, settings.window], [80, 0, 90]);
});

test('values that are not numbers fall back to the defaults, and fractions are rounded', () => {
  const settings = readAppearanceState(JSON.stringify({ ...CHANGED, panel: 'lots', blur: null, window: 12.6, limits: LIMITS, defaults: DEFAULTS }));

  assert.equal(settings.panel, DEFAULTS.panel);
  assert.equal(settings.blur, DEFAULTS.blur);
  assert.equal(settings.window, 13);
  for (const value of Object.values(settings)) {
    assert.ok(value !== undefined && !Number.isNaN(value), 'nothing undefined or NaN reaches applyAppearance');
  }
});

test('choices the client does not know fall back to the defaults', () => {
  const settings = readAppearanceState(JSON.stringify({ theme: 'blue', palette: 'neon', bubbles: 'square', glow: 'maybe', limits: LIMITS, defaults: DEFAULTS }));

  assert.deepEqual(settings, DEFAULTS);
});

// ---- theme and style helpers ----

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
  const { vars, attrs } = appearanceStyle({ ...SAVED, panel: 40, blur: 8, window: 10, bubbles: 'classic', glow: 'off', agentFont: 'xlarge' });
  assert.deepEqual(vars, { '--glass-n': '60', '--glass-blur-px': '8px', '--window-tint': '90' });
  assert.deepEqual(attrs, { 'data-bubbles': 'classic', 'data-glow': 'off', 'data-agent-font': 'xlarge' });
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

// ---- the session: updates, saves, resets ----

test('a session applies a change at once and saves the full set of settings', async () => {
  const saved = [];
  const session = createAppearanceSession({ initial: SAVED, save: async (settings) => { saved.push(settings); return settings; } });

  session.update({ panel: 60 });
  await session.save();

  assert.equal(session.settings.panel, 60);
  assert.deepEqual(saved, [{ ...SAVED, panel: 60 }]);
});

test('a save answer reconciles the settings, so a value the server clamped is shown as clamped', async () => {
  const shown = [];
  const session = createAppearanceSession({
    initial: SAVED,
    save: async (settings) => ({ ...settings, panel: 80 }),
    onSaved: () => shown.push('saved'),
  });

  session.update({ panel: 500 });
  await session.save();

  assert.equal(session.settings.panel, 80);
  assert.deepEqual(shown, ['saved']);
});

test('a change made while a save is in flight survives its answer and goes out with the next save', async () => {
  const sent = [];
  let release;
  const session = createAppearanceSession({
    initial: SAVED,
    save: async (settings) => {
      sent.push(settings.panel);
      if (sent.length === 1) await new Promise((resolve) => { release = resolve; });
      // The first answer clamps the value it was sent; the second one is accepted as sent.
      return sent.length === 1 ? { ...settings, panel: 10 } : settings;
    },
  });

  session.update({ panel: 10 });
  const first = session.save();
  await tick();
  session.update({ panel: 20 });
  release();
  await first;
  await session.save();

  assert.equal(session.settings.panel, 20, 'the server answer does not undo the newer change');
  assert.deepEqual(sent, [10, 20]);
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
      return settings;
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

test('onSaved runs after each accepted save and never after a refused one', async () => {
  const events = [];
  let fail = true;
  const session = createAppearanceSession({
    initial: SAVED,
    save: async (settings) => {
      if (fail) throw new Error('refused');
      return settings;
    },
    onError: () => events.push('error'),
    onSaved: () => events.push('saved'),
  });

  await session.save();
  fail = false;
  await session.save();

  assert.deepEqual(events, ['error', 'saved']);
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
      return settings;
    },
  });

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
  const session = createAppearanceSession({ initial: { ...SAVED, panel: 80 }, save: async (s) => s, reset: async () => SAVED });

  const defaults = await session.reset();

  assert.deepEqual(defaults, SAVED);
  assert.deepEqual(session.settings, SAVED);
});

test('a reset that resolves while the user changed a control keeps that change, and the queued save sends it', async () => {
  const sent = [];
  let finishReset;
  const session = createAppearanceSession({
    initial: { ...SAVED, panel: 80 },
    save: async (settings) => { sent.push(settings); return settings; },
    reset: () => new Promise((resolve) => { finishReset = () => resolve(SAVED); }),
  });

  const reset = session.reset();
  session.update({ blur: 25 });
  const save = session.save();
  await tick();
  finishReset();
  await reset;
  await save;

  assert.equal(session.settings.blur, 25, 'the change made during the reset is applied on top of the defaults');
  assert.equal(session.settings.panel, SAVED.panel, 'the rest of the settings are the defaults the server stored');
  assert.deepEqual(sent, [{ ...SAVED, blur: 25 }], 'the queued save sends the defaults with the change, not the defaults alone');
});

test('a reset requested before a save still wins over the earlier settings, but not over a later change', async () => {
  const sent = [];
  const session = createAppearanceSession({
    initial: { ...SAVED, panel: 80 },
    save: async (settings) => { sent.push(settings.panel); return settings; },
    reset: async () => SAVED,
  });

  session.update({ panel: 5 });
  const reset = session.reset();
  session.update({ window: 1 });
  await reset;
  await session.save();

  assert.deepEqual(sent, [SAVED.panel], 'the change made before the reset is replaced by the defaults');
  assert.equal(session.settings.window, 1, 'the change made after the reset call is kept');
});

test('a failed reset keeps the settings in memory and resolves without them', async () => {
  const errors = [];
  const session = createAppearanceSession({
    initial: { ...SAVED, panel: 80 },
    save: async (s) => s,
    reset: async () => { throw new Error('offline'); },
    onError: (error) => errors.push(error.message),
  });

  assert.equal(await session.reset(), undefined);
  assert.equal(session.settings.panel, 80);
  assert.deepEqual(errors, ['offline']);
});

// ---- the requests ----

test('saveAppearance posts the full JSON body and returns the saved settings only', async () => {
  const calls = [];
  const ok = async (url, init) => {
    calls.push([url, init]);
    return { ok: true, json: async () => ({ ...SAVED, extra: 1 }) };
  };
  const saved = await saveAppearance(ok, { ...CHANGED, extra: 1 });

  assert.equal(calls[0][0], '/preferences/appearance');
  assert.equal(calls[0][1].method, 'POST');
  assert.deepEqual(JSON.parse(calls[0][1].body), CHANGED);
  assert.deepEqual(saved, SAVED);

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

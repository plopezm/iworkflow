'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { transparencyOptions, isTranslucent, supportsAcrylic, TRANSPARENT_PAGE_CSS } = require('../src/window-style');

test('macOS gets vibrancy', () => {
  assert.equal(transparencyOptions({ platform: 'darwin', env: {} }).vibrancy, 'under-window');
});

test('Windows gets acrylic only from build 22000 (Windows 11)', () => {
  assert.equal(supportsAcrylic('10.0.22631'), true);
  assert.equal(supportsAcrylic('10.0.19045'), false);
  assert.equal(supportsAcrylic('garbage'), false);
  assert.equal(transparencyOptions({ platform: 'win32', env: {}, release: '10.0.22631' }).backgroundMaterial, 'acrylic');
  assert.deepEqual(transparencyOptions({ platform: 'win32', env: {}, release: '10.0.19045' }), {});
});

test('Linux is transparent on Wayland, and on X11 only when forced', () => {
  assert.equal(transparencyOptions({ platform: 'linux', env: {}, sessionType: 'wayland' }).transparent, true);
  assert.deepEqual(transparencyOptions({ platform: 'linux', env: {}, sessionType: 'x11' }), {});
  assert.equal(transparencyOptions({ platform: 'linux', env: { IWORKFLOW_TRANSPARENT: '1' }, sessionType: 'x11' }).transparent, true);
});

test('IWORKFLOW_OPAQUE keeps the window opaque everywhere, even when forced', () => {
  const env = { IWORKFLOW_OPAQUE: '1', IWORKFLOW_TRANSPARENT: '1' };
  assert.deepEqual(transparencyOptions({ platform: 'darwin', env }), {});
  assert.deepEqual(transparencyOptions({ platform: 'win32', env, release: '10.0.22631' }), {});
  assert.deepEqual(transparencyOptions({ platform: 'linux', env, sessionType: 'wayland' }), {});
  assert.equal(isTranslucent({}), false);
  assert.equal(isTranslucent({ transparent: true }), true);
});

test('the page css lets the window show through and keeps the stylesheet gradient', () => {
  assert.match(TRANSPARENT_PAGE_CSS, /background-color: transparent !important/);
  const css = fs.readFileSync(path.join(__dirname, '..', '..', 'web', 'tailwind.css'), 'utf8');
  for (const line of TRANSPARENT_PAGE_CSS.split('\n').filter((l) => l.includes('radial-gradient'))) {
    assert.ok(css.includes(line.trim()), `tailwind.css lost the gradient: ${line.trim()}`);
  }
});

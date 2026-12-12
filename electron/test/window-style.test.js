'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { transparencyOptions, wantsTransparency, TRANSPARENT_PAGE_CSS } = require('../src/window-style');

test('each platform gets its own translucent window option', () => {
  assert.equal(transparencyOptions({ platform: 'darwin', env: {} }).vibrancy, 'under-window');
  assert.equal(transparencyOptions({ platform: 'win32', env: {} }).backgroundMaterial, 'acrylic');
  assert.equal(transparencyOptions({ platform: 'linux', env: {} }).transparent, true);
});

test('IWORKFLOW_OPAQUE keeps the window opaque on every platform', () => {
  for (const platform of ['darwin', 'win32', 'linux']) {
    assert.deepEqual(transparencyOptions({ platform, env: { IWORKFLOW_OPAQUE: '1' } }), {});
  }
  assert.equal(wantsTransparency({}), true);
  assert.equal(wantsTransparency({ IWORKFLOW_OPAQUE: 'true' }), false);
});

test('the page css lets the window show through', () => {
  assert.match(TRANSPARENT_PAGE_CSS, /background-color: transparent !important/);
});

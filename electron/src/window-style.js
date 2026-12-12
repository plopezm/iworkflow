'use strict';

// Translucent window: pure decisions kept free of Electron so they can be unit tested.

const OPAQUE_VALUES = ['1', 'true', 'on'];

/** `IWORKFLOW_OPAQUE=1` keeps the classic opaque window (e.g. no compositor on Linux). */
function wantsTransparency(env) {
  return !OPAQUE_VALUES.includes((env.IWORKFLOW_OPAQUE ?? '').toLowerCase());
}

/**
 * BrowserWindow options that let the desktop show through, keeping the native frame (and its buttons):
 * - macOS: vibrancy behind the whole window.
 * - Windows 11: acrylic material.
 * - Linux: a transparent surface (needs a compositing window manager; otherwise use IWORKFLOW_OPAQUE=1).
 */
function transparencyOptions({ platform, env }) {
  if (!wantsTransparency(env)) return {};
  if (platform === 'darwin') return { vibrancy: 'under-window', visualEffectState: 'active', backgroundColor: '#00000000' };
  if (platform === 'win32') return { backgroundMaterial: 'acrylic', backgroundColor: '#00000000' };
  return { transparent: true, backgroundColor: '#00000000' };
}

/** Lets the window material show through the page: the body keeps a tint but is no longer opaque. */
const TRANSPARENT_PAGE_CSS = `
html, body { background-color: transparent !important; }
/* Layout wrappers that paint the opaque base colour. */
div.h-dvh.bg-bg, .dock-group, .dock-group div.bg-bg { background-color: transparent !important; }
.dock-group div.bg-surface { background-color: var(--glass-bg) !important; }
body {
  background:
    radial-gradient(48rem 30rem at 12% -6%, color-mix(in srgb, var(--c-accent) 14%, transparent), transparent 70%),
    radial-gradient(40rem 28rem at 100% 100%, color-mix(in srgb, var(--c-purple) 12%, transparent), transparent 70%),
    color-mix(in srgb, var(--c-bg) calc(var(--window-tint, 58) * 1%), transparent) !important;
}
:root[data-glow="off"] body {
  background: color-mix(in srgb, var(--c-bg) calc(var(--window-tint, 58) * 1%), transparent) !important;
}
`;

module.exports = { wantsTransparency, transparencyOptions, TRANSPARENT_PAGE_CSS };

'use strict';

// Translucent window: pure decisions kept free of Electron so they can be unit tested.

const OPAQUE_VALUES = ['1', 'true', 'on'];

/** `IWORKFLOW_OPAQUE=1` keeps the classic opaque window; `IWORKFLOW_TRANSPARENT=1` forces it where it is not detected. */
function wantsTransparency(env) {
  return !OPAQUE_VALUES.includes((env.IWORKFLOW_OPAQUE ?? '').toLowerCase());
}

function forcesTransparency(env) {
  return OPAQUE_VALUES.includes((env.IWORKFLOW_TRANSPARENT ?? '').toLowerCase());
}

/** Windows 11 (build 22000 or newer) is the first release that honours `backgroundMaterial`. */
function supportsAcrylic(release) {
  const build = Number(String(release ?? '').split('.')[2]);
  return Number.isFinite(build) && build >= 22000;
}

/**
 * BrowserWindow options that let the desktop show through, keeping the native frame (and its buttons). An empty
 * object means "stay opaque": the page css must not be injected either (see `isTranslucent`).
 * - macOS: vibrancy behind the whole window.
 * - Windows 11: acrylic material; Windows 10 stays opaque, it has no such material.
 * - Linux: a transparent surface. Wayland always composites; on X11 a compositor cannot be detected, so it is opt-in
 *   with IWORKFLOW_TRANSPARENT=1 (a transparent window without one renders black).
 */
function transparencyOptions({ platform, env, release, sessionType }) {
  if (!wantsTransparency(env)) return {};
  if (platform === 'darwin') return { vibrancy: 'under-window', visualEffectState: 'active', backgroundColor: '#00000000' };
  if (platform === 'win32') return supportsAcrylic(release) ? { backgroundMaterial: 'acrylic', backgroundColor: '#00000000' } : {};
  const composited = (sessionType ?? env.XDG_SESSION_TYPE) === 'wayland' || forcesTransparency(env);
  return composited ? { transparent: true, backgroundColor: '#00000000' } : {};
}

function isTranslucent(options) {
  return Object.keys(options).length > 0;
}

/**
 * Lets the window material show through the page: the body keeps a tint but is no longer opaque.
 * Keep in sync with web/tailwind.css (body gradient, `div.h-dvh.bg-bg`, `.dock-group`): window-style.test.js pins the gradient.
 */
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

module.exports = { wantsTransparency, transparencyOptions, isTranslucent, supportsAcrylic, TRANSPARENT_PAGE_CSS };

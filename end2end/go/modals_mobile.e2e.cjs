// end2end/go/modals_mobile.e2e.cjs
// Modals on a phone: every modal is a centred dialog over the whole viewport, independent of the panel or card that
// holds it (a backdrop-filter on that container used to trap the fixed overlay inside it and pin the dialog to the bottom).
// Screenshots: set E2E_SHOTS_DIR (default /tmp/iwf-e2e-screens/modals-mobile).
const fs = require('fs');
const path = require('path');
const { liveTask } = require('./tasks_actions.e2e.cjs').helpers;
const H = require('./_task_creation_helpers.cjs');

const SHOTS = process.env.E2E_SHOTS_DIR || '/tmp/iwf-e2e-screens/modals-mobile';
const PHONE = { width: 390, height: 844 };
const DESKTOP = { width: 1440, height: 860 };
// Geometry tolerance in px: sub-pixel rounding of the centred flex layout.
const TOLERANCE = 2;
// The modal that is open: overlays of closed modals stay in the DOM with display: none.
const OPEN_PANEL = '[data-modal]:not([style*="display: none"]) [data-modal-panel]';

// Resizes the viewport and waits until the page reports the new size, instead of sleeping.
async function resize(page, size) {
  await page.setViewportSize(size);
  await page.waitForFunction(({ width, height }) => innerWidth === width && innerHeight === height, size);
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const abs = path.join(SHOTS, `${name}.png`);
  await ctx.screenshot(abs);
  console.log(`  screenshot: ${abs}`);
}

// The overlay must cover the viewport and the panel must sit in its centre, not at the bottom edge.
async function assertCentred(ctx, what) {
  // The panel scales in: measure once its animation is over, not after a fixed sleep.
  await ctx.page.waitForFunction((sel) => {
    const panel = document.querySelector(sel);
    return panel && panel.getAnimations().length === 0;
  }, OPEN_PANEL);
  const g = await ctx.page.evaluate(() => {
    const overlay = [...document.querySelectorAll('[data-modal]')].find((m) => m.style.display !== 'none');
    const panel = overlay?.querySelector('[data-modal-panel]');
    if (!overlay || !panel) return null;
    const o = overlay.getBoundingClientRect();
    const p = panel.getBoundingClientRect();
    const r = (n) => Math.round(n);
    // No ancestor of an open modal may keep a backdrop-filter: it would become the containing block of the overlay.
    const filtered = [];
    for (let n = overlay.parentElement; n; n = n.parentElement) {
      const f = getComputedStyle(n).backdropFilter;
      if (f && f !== 'none') filtered.push(n.tagName.toLowerCase() + (n.className ? '.' + String(n.className).split(' ')[0] : ''));
    }
    return { filtered, ox: r(o.x), oy: r(o.y), ow: r(o.width), oh: r(o.height), cx: r(p.x + p.width / 2), cy: r(p.y + p.height / 2), radius: getComputedStyle(panel).borderBottomLeftRadius, vw: innerWidth, vh: innerHeight };
  });
  ctx.assert(g, `${what}: no hay modal abierto`);
  ctx.assert(g.filtered.length === 0, `${what}: un ancestro conserva backdrop-filter: ${g.filtered}`);
  ctx.assert(g.ox === 0 && g.oy === 0 && g.ow === g.vw && g.oh === g.vh, `${what}: el fondo debe cubrir la pantalla entera: ${JSON.stringify(g)}`);
  ctx.assert(Math.abs(g.cx - g.vw / 2) <= TOLERANCE, `${what}: el diálogo debe estar centrado en horizontal: ${JSON.stringify(g)}`);
  ctx.assert(Math.abs(g.cy - g.vh / 2) <= TOLERANCE, `${what}: el diálogo debe estar centrado en vertical: ${JSON.stringify(g)}`);
  ctx.assert(parseFloat(g.radius) > 0, `${what}: el diálogo redondea también las esquinas de abajo: ${g.radius}`);
}

module.exports = {
  name: 'modals_mobile',
  tests: [
    {
      name: 'modals_mobile: Finalizar se muestra centrado y por encima del panel de la tarea',
      fn: async (ctx) => {
        await liveTask(ctx, 'modalfinish');
        const page = ctx.page;
        await resize(page, PHONE);
        await page.locator('[data-mobile-open][data-target^="task-panel"]').first().click();
        await page.getByRole('tab', { name: 'Acciones' }).first().click();
        await page.getByRole('button', { name: 'Finalizar' }).click();
        await page.locator(OPEN_PANEL).waitFor({ state: 'visible', timeout: 8000 });
        await assertCentred(ctx, 'Finalizar');
        await shot(ctx, '1-finish-task-panel');
        await page.locator('[data-modal]:not([style*="display: none"]) [data-modal-close][aria-label]').click();
        await page.locator(OPEN_PANEL).waitFor({ state: 'detached', timeout: 5000 }).catch(() => {});
        // Closed again: the containers get their glass effect back.
        const restored = await page.evaluate(() => [...document.querySelectorAll('aside[aria-label]')].some((a) => {
          const f = getComputedStyle(a).backdropFilter;
          return f && f !== 'none';
        }));
        ctx.assert(restored, 'Finalizar: al cerrar el modal el panel recupera su backdrop-filter');
      },
    },
    {
      name: 'modals_mobile: Proyectos relacionados del formulario de tarea se muestra centrado',
      fn: async (ctx) => {
        const page = ctx.page;
        // The board and its create form are set up on the desktop layout; the dialog is opened on the phone one.
        const ws = await H.registerRepo(ctx, 'modalmobile');
        await H.openCreate(ctx, ws);
        await resize(page, PHONE);
        await H.openPicker(ctx);
        await assertCentred(ctx, 'Proyectos relacionados');
        await shot(ctx, '2-related-projects-create-form');
        await page.locator('[data-modal]:not([style*="display: none"]) [data-modal-close][aria-label]').click();
        // The same dialog on a desktop viewport: still centred, and still capped by sm:max-w-lg.
        await resize(page, DESKTOP);
        await H.openPicker(ctx);
        await assertCentred(ctx, 'Proyectos relacionados (escritorio)');
        const width = await page.locator(OPEN_PANEL).evaluate((p) => Math.round(p.getBoundingClientRect().width));
        ctx.assert(width <= 512, `escritorio: el diálogo no pasa de 32rem: ${width}px`);
        await shot(ctx, '3-related-projects-desktop');
      },
    },
  ],
};

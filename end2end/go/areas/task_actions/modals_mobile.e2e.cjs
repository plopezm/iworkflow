// end2end/go/areas/task_actions/modals_mobile.e2e.cjs
// Modals on a phone: every modal is a centred dialog over the whole viewport, independent of the panel or card that
// holds it (a backdrop-filter on that container used to trap the fixed overlay inside it and pin the dialog to the bottom).
// Screenshots: set E2E_SHOTS_DIR (default /tmp/iwf-e2e-screens/modals-mobile).
const fs = require('fs');
const path = require('path');
const { liveTask } = require('./tasks_actions.e2e.cjs').helpers;
const H = require('../../_task_creation_helpers.cjs');
const { finishedTask } = require('./tasks_actions.e2e.cjs').helpers;
const { runningTaskWithImage } = require('../task_panes/task_attachments_lightbox.e2e.cjs').helpers;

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

const CLOSE = '[data-modal]:not([style*="display: none"]) [data-modal-close][aria-label]';

// Opens the panel of the task on a phone and its Actions tab.
async function openTaskPanelOnPhone(ctx) {
  await resize(ctx.page, PHONE);
  await ctx.page.locator('[data-mobile-open][data-target^="task-panel"]').first().click();
  await ctx.page.getByRole('tab', { name: 'Acciones' }).first().click();
}

// Shows each closed modal of the page one at a time (the server renders closed modals hidden: lightbox, chat image,
// project picker...) and checks it the same way as an opened one. Modals inside a hidden container have no box and
// are skipped. Returns how many were checked.
async function sweepClosedModals(ctx, where) {
  const total = await ctx.page.locator('[data-modal][style*="display: none"]:not([data-sweep-skipped])').count();
  let checked = 0;
  for (let i = 0; i < total; i += 1) {
    const overlay = ctx.page.locator('[data-modal][style*="display: none"]:not([data-sweep-skipped])').nth(0);
    const handle = await overlay.elementHandle();
    const visible = await handle.evaluate((el) => {
      el.style.display = '';
      const hasBox = el.getClientRects().length > 0;
      if (!hasBox) el.style.display = 'none';
      return hasBox;
    });
    if (!visible) {
      // Keep it out of the next round: mark it as skipped.
      await handle.evaluate((el) => { el.style.display = 'none'; el.dataset.sweepSkipped = ''; });
      continue;
    }
    await assertCentred(ctx, `${where} (modal ${i + 1}/${total})`);
    await shot(ctx, `sweep-${where.replace(/\W+/g, '-')}-${i + 1}`);
    await handle.evaluate((el) => { el.style.display = 'none'; el.dataset.sweepSkipped = ''; });
    checked += 1;
  }
  return checked;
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
    {
      name: 'modals_mobile: Abrir con se muestra centrado, Subagentes abre su pestaña, y los modales cerrados de la tarea también',
      fn: async (ctx) => {
        await finishedTask(ctx, 'modalactions');
        const page = ctx.page;
        await openTaskPanelOnPhone(ctx);
        await page.getByRole('button', { name: 'Abrir con', exact: true }).click();
        await page.locator(OPEN_PANEL).waitFor({ state: 'visible', timeout: 10000 });
        await assertCentred(ctx, 'Abrir con');
        await shot(ctx, '4-open-with');
        await page.locator(CLOSE).click();
        await page.getByRole('button', { name: /Subagentes/ }).first().click();
        await page.locator('[id^="task-subagents-body"]').first().waitFor({ state: 'visible', timeout: 10000 });
        ctx.assert(!(await page.locator(OPEN_PANEL).isVisible()), 'Subagentes ya no abre un diálogo: es una pestaña');
        await shot(ctx, '5-subagents');
        await page.locator('[data-dock-tab-button]').filter({ hasNotText: 'Subagentes' }).last().click();
        await page.getByRole('tab', { name: 'Acciones' }).first().click();
        const checked = await sweepClosedModals(ctx, 'tarea');
        ctx.assert(checked >= 1, 'la página de la tarea tiene al menos un modal cerrado visible que revisar');
      },
    },
    {
      name: 'modals_mobile: el selector de carpetas del registro se muestra centrado',
      fn: async (ctx) => {
        const page = ctx.page;
        await resize(page, PHONE);
        await ctx.goto('/workspaces/new');
        await page.getByLabel(/^Ruta absoluta/).first().fill('/tmp');
        await page.getByRole('button', { name: /Elegir/ }).first().click();
        await page.locator(OPEN_PANEL).waitFor({ state: 'visible', timeout: 10000 });
        await assertCentred(ctx, 'Elegir carpeta');
        await shot(ctx, '6-directory-picker');
      },
    },
    {
      name: 'modals_mobile: los modales cerrados del tablero y del formulario de creación se muestran centrados',
      fn: async (ctx) => {
        const ws = await H.registerRepo(ctx, 'modalsweep');
        await H.openCreate(ctx, ws);
        await resize(ctx.page, PHONE);
        const create = await sweepClosedModals(ctx, 'formulario de creacion');
        ctx.assert(create >= 1, 'el formulario de creación tiene al menos un modal cerrado visible que revisar');
        await ctx.goto('/');
        await resize(ctx.page, PHONE);
        await sweepClosedModals(ctx, 'tablero');
      },
    },
    {
      name: 'modals_mobile: el visor de una imagen adjunta se muestra centrado',
      fn: async (ctx) => {
        const page = ctx.page;
        await runningTaskWithImage(ctx, 'modalimage', `modal-${Date.now()}.png`);
        await openTaskPanelOnPhone(ctx);
        await page.locator('[data-image-lightbox]').first().click();
        await page.locator(OPEN_PANEL).waitFor({ state: 'visible', timeout: 5000 });
        await assertCentred(ctx, 'Visor de adjuntos');
        await shot(ctx, '7-attachment-lightbox');
      },
    },
    {
      name: 'modals_mobile: el diálogo de progreso del informe del diff se muestra centrado',
      fn: async (ctx) => {
        const page = ctx.page;
        await finishedTask(ctx, 'modalreport');
        await openTaskPanelOnPhone(ctx);
        await page.locator('a[href$="/diff"]').first().click();
        await page.waitForURL(/\/tasks\/[0-9a-f-]{36}\/diff/, { timeout: 15000 });
        await page.getByText('cambio del agente').first().waitFor({ timeout: 20000 });
        // "PDF con explicaciones" waits for the agent: the answer to the click is the waiting view with the progress
        // dialog, and the polls that follow are held back so the dialog stays on screen while it is measured.
        let reportRequests = 0;
        await page.route('**/diff/report**', async (route) => {
          reportRequests += 1;
          if (reportRequests > 1) await new Promise((r) => setTimeout(r, 8000));
          await route.continue();
        });
        await page.getByRole('button', { name: 'PDF con explicaciones' }).first().click();
        await page.locator(OPEN_PANEL).waitFor({ state: 'visible', timeout: 8000 });
        await assertCentred(ctx, 'Progreso del informe');
        await shot(ctx, '8-report-progress');
      },
    },
  ],
};

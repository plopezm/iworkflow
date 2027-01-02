// end2end/go/areas/task_actions/task_actions_layout.e2e.cjs
// Go-mode e2e of the layout of the Actions tab of a task: grouped sections, the primary action alone on its row, the
// danger zone collapsed and outlined. The task comes from tasks_actions.e2e.cjs (a task finished by the fake agent
// keeps its worktree). The suite runs in Spanish. It also saves a screenshot of the tab in $SMOKE_SCREENSHOT_DIR.

const path = require('path');
const { finishedTask, openActions, liveTask, sleep } = require('./tasks_actions.e2e.cjs').helpers;

const shot = async (ctx, name) => {
  const dir = process.env.SMOKE_SCREENSHOT_DIR;
  if (dir) await ctx.screenshot(path.join(dir, `task_actions_${name}.png`));
};

const tag = Date.now().toString();

// Adds an application to the "Abrir con" dialog.
async function addApp(dialog, name, p) {
  await dialog.getByLabel('Nombre', { exact: true }).fill(name);
  await dialog.getByLabel(/^Ruta del ejecutable/).fill(p);
  await dialog.getByRole('button', { name: 'Añadir', exact: true }).click();
  await dialog.locator('[data-launcher]').filter({ hasText: name }).waitFor({ timeout: 10000 });
}

module.exports = {
  name: 'task_actions_layout',
  tests: [
    {
      name: 'abrir con: Abrir y Eliminar quedan alineados en cada fila sea cual sea el nombre',
      fn: async (ctx) => {
        await finishedTask(ctx, 'tal-openwith');
        await openActions(ctx);
        await ctx.page.getByRole('button', { name: 'Abrir con', exact: true }).click();
        const dialog = ctx.page.locator('[data-modal]').filter({ hasText: 'Abrir con' });
        await dialog.locator('[data-open-with-new]').click();
        await addApp(dialog, `A ${tag}`, '/usr/bin/true');
        await dialog.locator('[data-open-with-new]').click();
        await addApp(dialog, `Un editor con un nombre larguísimo para forzar el salto de línea ${tag}`, '/usr/bin/true');
        // The launchers are global to the server and earlier modules leave theirs: only the two this test added count.
        const rows = dialog.locator('[data-launcher]').filter({ hasText: tag });
        ctx.assert((await rows.count()) === 2, 'se esperaban dos aplicaciones');
        const boxes = [];
        for (const label of ['Abrir', 'Eliminar']) {
          const found = await rows.evaluateAll((els, text) => els.map((e) => {
            const b = [...e.querySelectorAll('button')].find((x) => x.textContent.trim() === text);
            const r = b && b.getBoundingClientRect();
            return r && { x: Math.round(r.x), w: Math.round(r.width) };
          }), label);
          ctx.assert(found.every(Boolean), `falta el botón ${label}: ${JSON.stringify(found)}`);
          ctx.assert(found[0].x === found[1].x && found[0].w === found[1].w, `${label} no está alineado entre filas: ${JSON.stringify(found)}`);
          boxes.push(found);
        }
        await sleep(600); // let the dialog finish its entrance animation
        await shot(ctx, 'open_with');
      },
    },
    {
      name: 'layout: las acciones se agrupan por sección y la zona de peligro empieza plegada',
      fn: async (ctx) => {
        await liveTask(ctx, 'tal-groups');
        await openActions(ctx);
        const panel = ctx.page.locator('.actions-panel:visible').first();
        await panel.waitFor({ timeout: 10000 });
        const titles = await panel.locator('.actions-title').allInnerTexts();
        ctx.assert(titles.some((t) => /agente/i.test(t)), `falta el grupo Agente: ${titles}`);
        ctx.assert(titles.some((t) => /worktree/i.test(t)), `falta el grupo Worktree: ${titles}`);
        const danger = panel.locator('details.actions-danger');
        ctx.assert((await danger.count()) === 1, 'falta la zona de peligro');
        ctx.assert((await danger.getAttribute('open')) === null, 'la zona de peligro debe empezar plegada');
        ctx.assert(!(await danger.getByRole('button', { name: 'Restablecer' }).isVisible()), 'Restablecer visible con la zona plegada');
        await danger.locator('summary').click();
        ctx.assert(await danger.getByRole('button', { name: 'Restablecer' }).isVisible(), 'Restablecer no aparece al desplegar');
        ctx.assert(await danger.getByRole('button', { name: 'Descartar' }).isVisible(), 'Descartar no aparece al desplegar');
        await shot(ctx, 'live_danger_open');
      },
    },
    {
      name: 'layout: la acción principal ocupa su fila y los botones secundarios miden lo mismo',
      fn: async (ctx) => {
        await liveTask(ctx, 'tal-sizes');
        await openActions(ctx);
        const grid = ctx.page.locator('.actions-panel:visible .actions-grid').first();
        await grid.waitFor({ timeout: 10000 });
        const primary = await grid.locator('.btn-primary').first().boundingBox();
        const gridBox = await grid.boundingBox();
        ctx.assert(primary && Math.abs(primary.width - gridBox.width) < 2, `Finalizar no ocupa toda la fila (${primary && primary.width} de ${gridBox.width})`);
        const secondary = await grid.locator('.btn-secondary').evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().width)));
        ctx.assert(secondary.length >= 2, 'se esperaban varios botones secundarios');
        ctx.assert(Math.max(...secondary) - Math.min(...secondary) <= 1, `los botones secundarios difieren de ancho: ${secondary}`);
      },
    },
    {
      name: 'layout: una tarea finalizada muestra Revisión y Worktree y conserva sus acciones',
      fn: async (ctx) => {
        await finishedTask(ctx, 'tal-review');
        await openActions(ctx);
        const panel = ctx.page.locator('.actions-panel:visible').first();
        await panel.waitFor({ timeout: 10000 });
        const titles = await panel.locator('.actions-title').allInnerTexts();
        ctx.assert(titles.some((t) => /revisi/i.test(t)), `falta el grupo Revisión: ${titles}`);
        await panel.getByRole('link', { name: 'Ver diff' }).or(panel.getByRole('button', { name: 'Ver diff' })).first().waitFor({ timeout: 10000 });
        await panel.getByRole('button', { name: 'Abrir con', exact: true }).waitFor({ timeout: 10000 });
        await shot(ctx, 'finished');
      },
    },
  ],
};

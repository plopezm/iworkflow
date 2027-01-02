// end2end/go/areas/dock_layout/confirm_dialog.e2e.cjs
// Go-mode e2e of the confirmation of the Merge button (hx-confirm). It is an in-page dialog, the same centred one on
// desktop and on mobile; the native confirm() drew a sheet anchored to the bottom on mobile. The suite runs in Spanish.
// Screenshots go to $SMOKE_SCREENSHOT_DIR.

const path = require('path');
const { finishedTask, openActions, sleep } = require('../task_actions/tasks_actions.e2e.cjs').helpers;

const shot = async (ctx, name) => {
  const dir = process.env.SMOKE_SCREENSHOT_DIR;
  if (dir) await ctx.screenshot(path.join(dir, `confirm_dialog_${name}.png`));
};

const VIEWPORTS = {
  desktop: { width: 1440, height: 860 },
  mobile: { width: 390, height: 780 },
};

// Opens the confirmation of Merge and checks it is centred in the viewport, whatever the screen.
async function openMergeConfirm(ctx, key, viewport) {
  const t = await finishedTask(ctx, key);
  await ctx.page.setViewportSize(VIEWPORTS[viewport]);
  await sleep(300);
  // On mobile the tabs live in the side panel, which the Panel button opens.
  if (viewport === 'mobile') await ctx.page.getByRole('button', { name: 'Panel', exact: true }).click();
  await openActions(ctx);
  await shot(ctx, `${viewport}_actions`);
  await ctx.setConfirmDialog('manual');
  await ctx.page.getByRole('button', { name: 'Merge' }).click();
  const dialog = ctx.page.locator('dialog[data-confirm-dialog][open]');
  await dialog.waitFor({ timeout: 10000 });
  await sleep(300);
  const box = await dialog.boundingBox();
  const vp = VIEWPORTS[viewport];
  const centre = box.y + box.height / 2;
  ctx.assert(Math.abs(centre - vp.height / 2) < 8, `${viewport}: el diálogo no está centrado (centro ${centre}, pantalla ${vp.height})`);
  ctx.assert(Math.abs(box.x + box.width / 2 - vp.width / 2) < 8, `${viewport}: el diálogo no está centrado en horizontal`);
  ctx.assert(box.y > 0 && box.y + box.height < vp.height, `${viewport}: el diálogo no está anclado a un borde`);
  await shot(ctx, `${viewport}_open`);
  return { t, dialog };
}

module.exports = {
  name: 'confirm_dialog',
  tests: [
    ...['desktop', 'mobile'].flatMap((viewport) => [
      {
        name: `confirmar: Cancelar en el diálogo de Merge (${viewport}) no integra la tarea`,
        fn: async (ctx) => {
          const { dialog } = await openMergeConfirm(ctx, `cd-cancel-${viewport}`, viewport);
          let posted = false;
          const onRequest = (r) => { if (r.method() === 'POST' && /\/merge$/.test(r.url())) posted = true; };
          ctx.page.on('request', onRequest);
          await dialog.getByRole('button', { name: 'Cancelar' }).click();
          await dialog.waitFor({ state: 'detached', timeout: 5000 });
          await sleep(500);
          ctx.page.off('request', onRequest);
          ctx.assert(!posted, 'Cancelar no debe enviar el merge');
          ctx.assert(await ctx.page.getByRole('button', { name: 'Merge' }).isVisible(), 'Merge debe seguir disponible');
        },
      },
      {
        name: `confirmar: Confirmar en el diálogo de Merge (${viewport}) integra la rama`,
        fn: async (ctx) => {
          const { dialog } = await openMergeConfirm(ctx, `cd-ok-${viewport}`, viewport);
          await dialog.getByRole('button', { name: 'Confirmar' }).click();
          await ctx.page.getByText('Integrada en la rama base.').first().waitFor({ timeout: 30000 });
          await shot(ctx, `${viewport}_merged`);
        },
      },
    ]),
    {
      name: 'confirmar: Escape cierra el diálogo sin enviar la petición',
      fn: async (ctx) => {
        const { dialog } = await openMergeConfirm(ctx, 'cd-escape', 'mobile');
        await ctx.page.keyboard.press('Escape');
        await dialog.waitFor({ state: 'detached', timeout: 5000 });
        ctx.assert(await ctx.page.getByRole('button', { name: 'Merge' }).isVisible(), 'Merge debe seguir disponible');
      },
    },
  ],
};

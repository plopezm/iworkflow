// end2end/go/areas/diff_git/branch_loading_failure.e2e.cjs
// "Cargando ramas…" must never stay for good in a multi-project task form:
//   1. an editable project whose branches request fails (network error) loses its spinner instead of showing it forever;
//   2. a background refresh that fails keeps the select that was already loaded (the field is still submitted);
//   3. the failed project loads again when its mode is changed, so the user is never stuck.
// Spanish UI. Screenshots go to SMOKE_SCREENSHOT_DIR under branchfail-0N-*.png names.
const H = require('../../_task_creation_helpers.cjs');

const { projectBranch } = H;

const PROJECT_BRANCHES = /\/board\/tasks\/branches\?.*slot=project/;
const placeholderLine = (ctx, id) => H.chosenRow(ctx, id).locator('[data-project-branch-slot] > p');
const errorBox = (ctx, id) => H.chosenRow(ctx, id).locator('[data-branch-error]');
const anySpinner = (ctx, id) => H.chosenRow(ctx, id).locator('[data-project-branch-slot] .spinner:visible');

module.exports = {
  name: 'branch_loading_failure',
  tests: [
    {
      name: 'create: si falla la carga de ramas de un proyecto Editar, avisa con un botón Reintentar que vuelve a cargarlas',
      fn: async (ctx) => {
        const primary = await H.registerRepo(ctx, 'bf-fail-main');
        const extra = await H.registerRepo(ctx, 'bf-fail-develop', { develop: true });
        await H.openCreate(ctx, primary);
        const id = await H.workspaceId(ctx, extra.name);
        ctx.assert(id, 'el proyecto adicional no aparece en el select de la nueva tarea');

        await ctx.page.route(PROJECT_BRANCHES, (route) => route.abort('failed'));
        try {
          await H.openPicker(ctx);
          await H.chooseMode(ctx, id, 'edit');
          await H.closePicker(ctx);

          await H.chosenRow(ctx, id).waitFor({ state: 'visible', timeout: 10000 });
          // The failure shows its box once the request has failed, and the spinner is gone by then.
          await errorBox(ctx, id).waitFor({ state: 'visible', timeout: 10000 });
          ctx.assert(await anySpinner(ctx, id).count() === 0, 'el spinner de "Cargando ramas…" sigue visible tras fallar la petición');
          ctx.assert(await projectBranch(ctx, id).count() === 0, 'no debe haber select de rama si la carga falló');
          await errorBox(ctx, id).waitFor({ state: 'visible', timeout: 5000 });
          ctx.assert((await errorBox(ctx, id).innerText()).includes('No se pudieron cargar las ramas'), 'el aviso debe decir que no se pudieron cargar las ramas');
          ctx.assert((await errorBox(ctx, id).getAttribute('title')).includes('rama del propio workspace'), 'el aviso debe explicar el motivo en su tooltip');
          await errorBox(ctx, id).hover();
          await H.revealBlock(ctx, H.chosenRow(ctx, id));
          await H.shot(ctx, 'branchfail-01-failed-no-spinner.png');
        } finally {
          await ctx.page.unroute(PROJECT_BRANCHES).catch(() => {});
        }

        // The retry button sends the load again (the route no longer fails). The select it shows asks for the remotes
        // (refresh=1) and keeps its own spinner until that answer: the answer is waited for, registered before the click.
        const remotesRead = ctx.page.waitForResponse((r) => r.url().includes('/board/tasks/branches') && r.url().includes('refresh=1'), { timeout: 40000 })
          .then(() => true, () => false);
        await errorBox(ctx, id).getByRole('button', { name: 'Reintentar' }).click();
        await projectBranch(ctx, id).waitFor({ state: 'visible', timeout: 15000 });
        const options = await projectBranch(ctx, id).locator('option').allTextContents();
        ctx.assert(options.some((o) => o.includes('develop')), `la rama develop no está entre las opciones: ${options.join(', ')}`);
        ctx.assert(await remotesRead, 'no llegó la lectura de remotos del select de rama');
        await anySpinner(ctx, id).waitFor({ state: 'hidden', timeout: 5000 }).catch(() => {});
        ctx.assert(await anySpinner(ctx, id).count() === 0, 'el spinner sigue visible tras cargar las ramas');
        await H.revealBlock(ctx, H.chosenRow(ctx, id));
        await H.shot(ctx, 'branchfail-02-retried-loaded.png');
      },
    },
    {
      name: 'create: una petición de ramas que nunca responde no deja "Cargando ramas…" para siempre',
      fn: async (ctx) => {
        const primary = await H.registerRepo(ctx, 'bf-hang-main');
        const extra = await H.registerRepo(ctx, 'bf-hang-develop', { develop: true });
        await H.openCreate(ctx, primary);
        const id = await H.workspaceId(ctx, extra.name);
        ctx.assert(id, 'el proyecto adicional no aparece en el select de la nueva tarea');

        // The request is never answered (a hung server or proxy).
        let release;
        const gate = new Promise((resolve) => { release = resolve; });
        await ctx.page.route(PROJECT_BRANCHES, async (route) => { await gate; await route.abort('failed').catch(() => {}); });
        try {
          await H.openPicker(ctx);
          await H.chooseMode(ctx, id, 'edit');
          await H.closePicker(ctx);
          await placeholderLine(ctx, id).waitFor({ state: 'visible', timeout: 10000 });
          await H.revealBlock(ctx, H.chosenRow(ctx, id));
          await H.shot(ctx, 'branchfail-04-hung-loading.png');

          await placeholderLine(ctx, id).waitFor({ state: 'detached', timeout: 45000 });
          ctx.assert(await anySpinner(ctx, id).count() === 0, 'el spinner sigue visible con la petición colgada');
          await errorBox(ctx, id).waitFor({ state: 'visible', timeout: 5000 });
          await H.revealBlock(ctx, H.chosenRow(ctx, id));
          await H.shot(ctx, 'branchfail-05-hung-gave-up.png');
        } finally {
          release();
          await ctx.page.unroute(PROJECT_BRANCHES).catch(() => {});
        }
      },
    },
    {
      name: 'create: si falla el refresco en segundo plano, el select de rama ya cargado se conserva',
      fn: async (ctx) => {
        const primary = await H.registerRepo(ctx, 'bf-refresh-main');
        const extra = await H.registerRepo(ctx, 'bf-refresh-develop', { develop: true });
        await H.openCreate(ctx, primary);
        const id = await H.workspaceId(ctx, extra.name);
        ctx.assert(id, 'el proyecto adicional no aparece en el select de la nueva tarea');

        // The first read (no remotes) works; the refresh that fetches the remotes fails.
        await ctx.page.route(PROJECT_BRANCHES, (route) =>
          route.request().url().includes('refresh=1') ? route.abort('failed') : route.continue());
        try {
          // Registered before the picker opens: the refresh that fails is the event the test waits for.
          const refreshFailed = ctx.page.waitForEvent('requestfailed', { predicate: (r) => r.url().includes('refresh=1'), timeout: 15000 })
            .then(() => true, () => false);
          await H.openPicker(ctx);
          await H.chooseMode(ctx, id, 'edit');
          await H.closePicker(ctx);

          await projectBranch(ctx, id).waitFor({ state: 'visible', timeout: 15000 });
          ctx.assert(await refreshFailed, 'no llegó la petición de refresco de ramas');
          await anySpinner(ctx, id).waitFor({ state: 'hidden', timeout: 5000 }).catch(() => {});
          ctx.assert(await projectBranch(ctx, id).count() === 1, 'el select de rama se perdió tras fallar el refresco');
          ctx.assert(await anySpinner(ctx, id).count() === 0, 'el spinner sigue visible tras fallar el refresco');
          await H.revealBlock(ctx, H.chosenRow(ctx, id));
          await H.shot(ctx, 'branchfail-03-refresh-failed-select-kept.png');
        } finally {
          await ctx.page.unroute(PROJECT_BRANCHES).catch(() => {});
        }
      },
    },
  ],
};

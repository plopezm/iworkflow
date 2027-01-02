// end2end/go/areas/diff_git/diff_project_loading.e2e.cjs
// Changing the project tab of the diff of a multi-project task shows a loading line (and busy tab) while the diff of
// the other project loads. The request is delayed on purpose so the state can be seen. Screenshots go to
// SMOKE_SCREENSHOT_DIR as diff-loading-NN-*.png.
const fs = require('fs');
const path = require('path');
const H = require('../../_task_creation_helpers.cjs');

const { CREATE, projectBranch } = H;

async function worktreeOf(repo) {
  const end = Date.now() + 30000;
  for (;;) {
    const found = H.taskWorktreesOf(repo.dir);
    if (found.length) return found[0];
    if (Date.now() > end) throw new Error(`no hay worktree de la tarea en ${repo.dir}`);
    await H.sleep(300);
  }
}

const lines = (tag) => Array.from({ length: 300 }, (_, i) => `${tag} linea ${i}`).join('\n') + '\n';

async function startMultiTask(ctx, label) {
  const primary = await H.registerRepo(ctx, `${label}-main`);
  const extra = await H.registerRepo(ctx, `${label}-develop`, { develop: true });
  await H.openCreate(ctx, primary);
  const idExtra = await H.workspaceId(ctx, extra.name);
  ctx.assert(idExtra, `el proyecto adicional ${extra.name} no aparece`);
  await H.openPicker(ctx);
  await ctx.page.locator(`${CREATE} [data-related-filter]`).fill(extra.name);
  await H.chooseMode(ctx, idExtra, 'edit');
  await ctx.page.locator(`${CREATE} [data-related-filter]`).fill('');
  await H.closePicker(ctx);
  await H.branchCombo(ctx, idExtra).waitFor({ state: 'visible', timeout: 10000 });
  await projectBranch(ctx, idExtra).locator('option[value="develop"]').waitFor({ state: 'attached', timeout: 10000 });
  await H.pickBranch(ctx, idExtra, 'develop');
  const title = `${label}-${H.tag}`;
  await H.fillCreate(ctx, title, `${label} prompt ${H.tag}`, true);
  await H.submitCreate(ctx);
  const id = await H.taskIdByTitle(ctx, title);
  await H.cardOutOfBacklog(ctx, id, title);
  return { id, primary, extra, primaryWt: await worktreeOf(primary), extraWt: await worktreeOf(extra) };
}


module.exports = {
  name: 'diff_project_loading',
  tests: [
    {
      name: 'al cambiar de pestaña de proyecto el diff muestra una carga hasta que llega',
      fn: async (ctx) => {
        const s = await startMultiTask(ctx, 'diffload');
        fs.writeFileSync(path.join(s.primaryWt.path, 'README.md'), 'hola\n' + lines('principal'));
        fs.writeFileSync(path.join(s.extraWt.path, 'extra.txt'), lines('extra'));
        await H.finishTask(ctx, s.id);

        await ctx.goto(`/tasks/${s.id}/diff`);
        const tabs = ctx.page.locator('.diff-projects:visible').first();
        await tabs.waitFor({ timeout: 20000 });
        await ctx.page.locator('details.diff-card:visible').first().waitFor({ timeout: 20000 });
        const loading = ctx.page.locator('[data-testid="diff-project-loading"]:visible');
        ctx.assert((await loading.count()) === 0, 'la carga no debería verse en reposo');
        await H.shot(ctx, 'diff-loading-01-idle.png');

        const other = tabs.locator('a:not([aria-current])').first();
        const href = await other.getAttribute('hx-get');
        // Hold the response of the other project's diff so the loading state stays on screen.
        let release;
        const gate = new Promise((r) => { release = r; });
        await ctx.page.route((url) => url.pathname + url.search === href, async (route) => { await gate; await route.continue(); });
        await other.click();
        await loading.waitFor({ timeout: 5000 });
        await H.sleep(500);
        ctx.assert((await ctx.page.locator('details.diff-card:visible').count()) === 0, 'el diff anterior debería desaparecer mientras carga');
        ctx.assert((await ctx.page.locator('.diff-projects:visible').count()) === 1, 'las pestañas deben seguir a la vista');
        await ctx.page.screenshot({ path: path.resolve(H.SHOTS, 'diff-loading-02-loading.png') });
        console.log('  [captura] diff-loading-02-loading.png');
        release();
        await ctx.page.locator('.diff-projects:visible a[aria-current]').filter({ hasText: (await other.innerText()).trim() }).waitFor({ timeout: 15000 });
        await loading.waitFor({ state: 'hidden', timeout: 5000 });
        await H.shot(ctx, 'diff-loading-03-loaded.png');
        await ctx.page.unroute('**/*').catch(() => {});

        await ctx.goto(`/tasks/${s.id}`);
        await H.discardFromActions(ctx);
      },
    },
  ],
};

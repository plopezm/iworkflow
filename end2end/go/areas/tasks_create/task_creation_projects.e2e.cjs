// end2end/go/areas/tasks_create/task_creation_projects.e2e.cjs
// Task creation end to end, with real git repos and the fake agent (IWF_PI_BIN=smoke_pi.sh, set by run_go.sh):
//   - mono: one project. A task started from the composer leaves the backlog and gets ONE git worktree of its repo
//     on the task branch, under SMOKE_WORKTREES. A task created without start_now stays in the backlog and writes
//     nothing to disk.
//   - multi: two projects, the extra one with base branch develop. A started task gets ONE container folder under
//     SMOKE_WORKTREES holding exactly two worktrees (one per repo) on the same task branch. The container is not a
//     repo, the extra worktree starts from develop, and the diff view has one tab per repo that shows only the
//     change of its own repo.
// Each test registers its own repos, so the tests do not share workspaces. Spanish UI (the harness language cookie).
// Screenshots go to SMOKE_SCREENSHOT_DIR (default /tmp/iwf-e2e-screenshots) under fixed names; the last test prints
// their absolute paths.
const fs = require('fs');
const path = require('path');
const H = require('../../_task_creation_helpers.cjs');

const { CREATE, projectBox, projectBranch } = H;

// Waits until the first worktree of the task shows up on disk, and returns the worktrees of the repo.
async function taskWorktreeOf(repo) {
  return H.waitFor(() => {
    const found = H.taskWorktreesOf(repo.dir);
    return found.length > 0 ? found : null;
  }, `worktree de la tarea en ${repo.name}`);
}

// Opens the task diff page (the "Ver diff" target) and waits until its view is loaded. The mode toggle is in every
// view, with or without changes (a view without changes has no .diff-cards).
async function openDiffPage(ctx, id) {
  await ctx.goto(`/tasks/${id}/diff`);
  await ctx.page.locator('.diff-segmented').first().waitFor({ state: 'attached', timeout: 20000 });
}

// The repo tabs of the diff view (one per project of a multi-project task).
const repoTabs = (ctx) => ctx.page.locator('.diff-projects a');

// The diff cards of the view that mention a file.
const diffCard = (ctx, file) => ctx.page.locator('.diff-card').filter({ hasText: file });

// The launch error a task shows on its card when the agent could not start (for example "prepare launch: ...").
const LAUNCH_ERROR = /prepare launch|error de E\/S/i;

module.exports = {
  name: 'task_creation_projects',
  tests: [
    {
      name: 'mono: crear y arrancar una tarea de un proyecto la saca de Backlog y crea un único worktree de su repo',
      fn: async (ctx) => {
        const repo = await H.registerRepo(ctx, 'mono');
        await H.openCreate(ctx, repo);
        const title = `mono-start-${H.tag}`;
        await H.fillCreate(ctx, title, `mono arranque ${H.tag}`, true);
        await H.revealBlock(ctx, ctx.page.locator(`${CREATE} input[name=title]`));
        await H.shot(ctx, 'mono-01-composer.png');
        await H.submitCreate(ctx);

        // The card leaves the backlog column, shows the title, and the agent launched (no launch error on the card).
        const id = await H.taskIdByTitle(ctx, title);
        const card = await H.cardOutOfBacklog(ctx, id, title);
        const cardText = await card.innerText();
        ctx.assert(!LAUNCH_ERROR.test(cardText), `la tarea mono no arranca: ${cardText.replace(/\s+/g, ' ')}`);
        await H.shot(ctx, 'mono-02-running.png');

        // On disk: exactly one worktree of the repo under SMOKE_WORKTREES, on the task branch.
        const [wt] = await taskWorktreeOf(repo);
        const all = H.taskWorktreesOf(repo.dir);
        ctx.assert(all.length === 1, `se esperaba un worktree de la tarea y hay ${all.length}: ${JSON.stringify(all)}`);
        const head = H.headOf(wt.path);
        ctx.assert(head === wt.branch && head.startsWith('iwf/'),
          `la rama del worktree (${head}) no es la rama de la tarea (${wt.branch})`);
        ctx.assert(fs.existsSync(path.join(wt.path, 'README.md')), 'el worktree no contiene los ficheros del repo');

        // Single project: the task detail shows the diff without per-repo tabs.
        await openDiffPage(ctx, id);
        ctx.assert((await repoTabs(ctx).count()) === 0, 'una tarea de un solo proyecto muestra pestañas de repositorio');
        // The fake agent writes CAMBIO.md in its working folder, which is the worktree: the diff shows it.
        await H.waitFor(async () => (await diffCard(ctx, 'CAMBIO.md').count()) > 0, 'CAMBIO.md en el diff');
        await H.shot(ctx, 'mono-03-diff.png');

        await H.finishAndDiscard(ctx, id, 'mono');
        // Discard removes the worktree from disk and from the repo.
        await H.waitFor(() => H.taskWorktreesOf(repo.dir).length === 0, 'worktree retirado tras Descartar');
        ctx.assert(!fs.existsSync(wt.path), `la carpeta del worktree sigue en disco: ${wt.path}`);
      },
    },
    {
      name: 'mono: crear una tarea sin Iniciar ahora la deja en Backlog y no escribe nada en disco',
      fn: async (ctx) => {
        const repo = await H.registerRepo(ctx, 'mono-backlog');
        const before = H.treeSnapshot();
        const worktreesBefore = H.worktreesOf(repo.dir).length;
        await H.openCreate(ctx, repo);
        const title = `mono-backlog-${H.tag}`;
        await H.fillCreate(ctx, title, `mono backlog ${H.tag}`, false);
        await H.submitCreate(ctx);

        const id = await H.taskIdByTitle(ctx, title);
        await H.cardInBacklog(ctx, id, title);
        // Nothing starts: no worktree in the repo and no folder under the worktrees root (give the server a moment).
        await H.sleep(1500);
        ctx.assert(H.worktreesOf(repo.dir).length === worktreesBefore, 'una tarea en Backlog creó un worktree');
        ctx.assert(JSON.stringify(H.treeSnapshot()) === JSON.stringify(before), 'una tarea en Backlog escribió en SMOKE_WORKTREES');
      },
    },
    {
      name: 'multi: arrancar una tarea de dos proyectos crea un contenedor con un worktree por repo desde la rama elegida',
      fn: async (ctx) => {
        // Many projects: twelve workspaces are registered before the create tab opens (the picker lists eleven besides the
        // primary). The form must not grow with them; only the chosen projects make it grow.
        const primary = await H.registerRepo(ctx, 'multi-main');
        const extra = await H.registerRepo(ctx, 'multi-develop', { develop: true });
        const others = [];
        for (let i = 0; i < 10; i += 1) others.push(await H.registerRepo(ctx, `multi-more${i}`));
        const readOnly = others[3];
        await H.openCreate(ctx, primary);
        const idPrimary = await H.workspaceId(ctx, primary.name);
        const idExtra = await H.workspaceId(ctx, extra.name);
        const idReadOnly = await H.workspaceId(ctx, readOnly.name);
        ctx.assert(idPrimary && idExtra && idReadOnly, 'el proyecto principal o los adicionales no aparecen en el select de la nueva tarea');

        // Step 1: the primary card names the main project and its own base branch. Nothing is chosen, and the primary is
        // not a choice of the picker.
        await H.revealBlock(ctx, ctx.page.locator(`${CREATE} [data-primary-project]`));
        const primaryCard = await ctx.page.locator(`${CREATE} [data-primary-project]`).innerText();
        ctx.assert(primaryCard.includes('Proyecto principal') && primaryCard.includes(`Rama base de ${primary.name}`),
          `la tarjeta del proyecto principal no muestra su rama base: ${primaryCard.replace(/\s+/g, ' ')}`);
        ctx.assert((await ctx.page.locator(`${CREATE} [data-chosen-row]`).count()) === 0, 'hay proyectos elegidos antes de elegir ninguno');
        ctx.assert(await H.pickerRow(ctx, idPrimary).evaluate((el) => el.hidden), 'el proyecto principal aparece en el selector de proyectos');
        await H.shot(ctx, 'multi-01-primary-card.png');
        const heightWithMany = await H.formHeight(ctx);

        // Three more workspaces, registered from another dock tab while this one stays open: the picker refreshes, and the
        // form keeps its height, because the workspaces it lists are only in its dialog.
        const createTabId = await ctx.page.locator('[data-dock-tab-button][aria-selected=true]').first().getAttribute('data-dock-tab');
        const late = [];
        for (let i = 0; i < 3; i += 1) late.push(await H.registerRepoInDock(ctx, `multi-late${i}`));
        await ctx.page.locator(`[data-dock-tab-button][data-dock-tab="${createTabId}"]`).first().click();
        await ctx.page.locator(CREATE).waitFor({ timeout: 10000 });
        await ctx.page.locator(`${CREATE} [data-related-row][data-related-name="${late[2].name}"]`).waitFor({ state: 'attached', timeout: 15000 });
        const heightAfterMore = await H.formHeight(ctx);
        ctx.assert(Math.abs(heightAfterMore - heightWithMany) < 2,
          `el formulario crece con los workspaces listados: ${heightWithMany}px con ${others.length + 2} y ${heightAfterMore}px con tres más`);
        const listed = await ctx.page.locator(`${CREATE} [data-related-row]`).count();
        ctx.assert(listed >= 14, `el selector debe listar al menos 14 proyectos y lista ${listed}`);

        // Step 2: the picker dialog lists every project, with a filter. The filter finds one concrete project.
        await H.openPicker(ctx);
        // The primary is not listed while the dialog is open: its row is hidden, and visibility is what the user sees.
        ctx.assert(await H.pickerRow(ctx, idPrimary).isHidden(), 'el proyecto principal se ve en el selector abierto');
        await H.shot(ctx, 'multi-02-picker-open.png');
        const filter = ctx.page.locator(`${CREATE} [data-related-filter]`);
        await filter.fill(readOnly.name);
        const visibleRows = ctx.page.locator(`${CREATE} [data-related-row]:visible`);
        await visibleRows.first().waitFor({ state: 'visible', timeout: 5000 });
        const found = await visibleRows.allInnerTexts();
        ctx.assert(found.length === 1 && found[0].includes(readOnly.name),
          `el filtro debe encontrar solo ${readOnly.name} y encuentra ${found.length}: ${found.map((t) => t.split('\n')[0]).join(', ')}`);
        await H.shot(ctx, 'multi-03-picker-filter.png');

        // Step 3: one project is read only (Solo lectura), the other is editable (Editar) on its develop branch.
        await H.chooseMode(ctx, idReadOnly, 'read');
        await filter.fill(extra.name);
        await H.chooseMode(ctx, idExtra, 'edit');
        await filter.fill('');
        await H.closePicker(ctx);
        ctx.assert((await H.chosenRow(ctx, idReadOnly).getAttribute('data-mode')) === 'read', 'el proyecto de solo lectura no aparece como Solo lectura');
        ctx.assert((await H.chosenRow(ctx, idExtra).getAttribute('data-mode')) === 'edit', 'el proyecto editable no aparece como Editar');
        await H.branchCombo(ctx, idExtra).waitFor({ state: 'visible', timeout: 10000 });
        await projectBranch(ctx, idExtra).locator('option[value="develop"]').waitFor({ state: 'attached', timeout: 10000 });
        await H.pickBranch(ctx, idExtra, 'develop');
        ctx.assert((await projectBranch(ctx, idExtra).inputValue()) === 'develop', 'la rama base del adicional no quedó en develop');
        const editRow = await H.chosenRow(ctx, idExtra).innerText();
        ctx.assert(editRow.includes(`Rama base de ${extra.name}`), `la fila editable no nombra su rama base: ${editRow.replace(/\s+/g, ' ')}`);
        // The primary keeps its own base branch (the workspace branch, empty value).
        ctx.assert((await ctx.page.locator(`${CREATE} select[name=base_branch]`).inputValue()) === '',
          'la rama base del principal dejó de ser la del workspace');
        await H.revealBlock(ctx, ctx.page.locator(`${CREATE} [data-chosen-projects]`));
        await H.shot(ctx, 'multi-04-two-chosen.png');

        // Step 4: title and prompt, start now, and submit.
        const title = `multi-start-${H.tag}`;
        await H.fillCreate(ctx, title, `multi arranque ${H.tag}`, true);
        await H.revealBlock(ctx, ctx.page.locator(`${CREATE} input[name=title]`));
        await H.shot(ctx, 'multi-05-ready-to-create.png');
        await H.submitCreate(ctx);

        const id = await H.taskIdByTitle(ctx, title);
        const card = await H.cardOutOfBacklog(ctx, id, title);
        await H.shot(ctx, 'multi-06-running.png');

        // Disk: one container folder with two worktrees, one per repo, on the same task branch.
        const [primaryWt] = await taskWorktreeOf(primary);
        const [extraWt] = await taskWorktreeOf(extra);
        ctx.assert(H.taskWorktreesOf(primary.dir).length === 1, 'el repo principal no tiene exactamente un worktree de la tarea');
        ctx.assert(H.taskWorktreesOf(extra.dir).length === 1, 'el repo adicional no tiene exactamente un worktree de la tarea');

        const container = path.dirname(primaryWt.path);
        ctx.assert(container === path.dirname(extraWt.path),
          `los worktrees no comparten contenedor: ${primaryWt.path} / ${extraWt.path}`);
        ctx.assert(container.startsWith(H.worktreesRoot() + path.sep), `el contenedor no está bajo SMOKE_WORKTREES: ${container}`);
        ctx.assert(!fs.existsSync(path.join(container, '.git')), 'el contenedor de la tarea es un repositorio git');
        let containerIsRepo = true;
        try { H.headOf(container); } catch { containerIsRepo = false; }
        ctx.assert(!containerIsRepo, 'git reconoce el contenedor como repositorio');

        const children = fs.readdirSync(container, { withFileTypes: true }).filter((e) => e.isDirectory()).map((e) => e.name).sort();
        const expected = [path.basename(primaryWt.path), path.basename(extraWt.path)].sort();
        ctx.assert(JSON.stringify(children) === JSON.stringify(expected),
          `el contenedor debe tener dos carpetas de repo y tiene: ${JSON.stringify(children)}`);

        const headPrimary = H.headOf(primaryWt.path);
        const headExtra = H.headOf(extraWt.path);
        ctx.assert(headPrimary === primaryWt.branch && headPrimary.startsWith('iwf/'), `rama del principal: ${headPrimary}`);
        ctx.assert(headExtra === headPrimary && extraWt.branch === headPrimary,
          `las dos carpetas no están en la misma rama de tarea: ${headPrimary} / ${headExtra}`);
        // Started from develop: the extra worktree has develop.txt, the primary (from main) does not.
        ctx.assert(fs.existsSync(path.join(extraWt.path, 'develop.txt')), 'el worktree del adicional no parte de develop');
        ctx.assert(!fs.existsSync(path.join(primaryWt.path, 'develop.txt')), 'el worktree del principal contiene develop.txt');

        // The agent launch: the card must not show a launch error. Recorded here, reported after the diff evidence.
        const cardText = await card.innerText();
        const launchError = LAUNCH_ERROR.test(cardText) ? cardText.replace(/\s+/g, ' ').trim() : '';

        // Diff tabs: one per repo, labelled with the repo folder. The view does not depend on the agent, so these
        // checks run even when the launch failed; the launch error is reported at the end of the test.
        await openDiffPage(ctx, id);
        await repoTabs(ctx).first().waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert((await repoTabs(ctx).count()) === 2, `la vista de diff debe tener dos pestañas de repo y tiene ${await repoTabs(ctx).count()}`);
        const labels = (await repoTabs(ctx).allInnerTexts()).map((t) => t.trim()).sort();
        ctx.assert(JSON.stringify(labels) === JSON.stringify(expected),
          `las pestañas de repo deben ser ${JSON.stringify(expected)} y son ${JSON.stringify(labels)}`);
        await H.shot(ctx, 'multi-07-diff-tabs.png');

        // Edit a tracked file in the extra worktree; after reload only its tab lists the change.
        const extraTab = repoTabs(ctx).filter({ hasText: path.basename(extraWt.path) });
        const primaryTab = repoTabs(ctx).filter({ hasText: path.basename(primaryWt.path) });
        fs.appendFileSync(path.join(extraWt.path, 'README.md'), 'cambio multi e2e\n');
        await ctx.page.reload();
        await repoTabs(ctx).first().waitFor({ state: 'visible', timeout: 15000 });
        await H.waitFor(async () => (await primaryTab.getAttribute('aria-current')) === 'true', 'pestaña principal activa');
        await H.sleep(500);
        ctx.assert((await diffCard(ctx, 'README.md').count()) === 0, 'la pestaña del principal lista el cambio del adicional');

        await extraTab.click();
        await H.waitFor(async () => (await extraTab.getAttribute('aria-current')) === 'true', 'pestaña del adicional activa');
        await diffCard(ctx, 'README.md').first().waitFor({ state: 'visible', timeout: 20000 });
        ctx.assert((await diffCard(ctx, 'README.md').count()) === 1, 'la pestaña del adicional no lista su cambio');
        await H.shot(ctx, 'multi-08-diff-change.png');

        await primaryTab.click();
        await H.waitFor(async () => (await primaryTab.getAttribute('aria-current')) === 'true', 'pestaña principal activa tras cambiar');
        await H.sleep(500);
        ctx.assert((await diffCard(ctx, 'README.md').count()) === 0, 'tras cambiar de pestaña el principal lista el cambio del adicional');

        // A task whose launch failed cannot be finished from the agent flow: the defect is the failure of this test.
        if (launchError) {
          throw new Error(`la tarea de dos proyectos no arranca (defecto de producto, ver odd/tasks/multi-project-tasks.md T4): ${launchError}`);
        }
        await H.finishAndDiscard(ctx, id, 'multi');
        // Discard removes both worktrees and the container folder from disk.
        await H.waitFor(() => H.taskWorktreesOf(primary.dir).length === 0 && H.taskWorktreesOf(extra.dir).length === 0,
          'worktrees retirados tras Descartar');
        ctx.assert(!fs.existsSync(container), `el contenedor sigue en disco tras Descartar: ${container}`);
      },
    },
    {
      name: 'capturas: las capturas de la creación existen y se imprimen sus rutas',
      fn: async (ctx) => {
        const wanted = ['mono-01-composer.png', 'mono-02-running.png', 'mono-03-diff.png',
          'multi-01-primary-card.png', 'multi-02-picker-open.png', 'multi-03-picker-filter.png',
          'multi-04-two-chosen.png', 'multi-05-ready-to-create.png',
          'multi-06-running.png', 'multi-07-diff-tabs.png', 'multi-08-diff-change.png'];
        const files = wanted.map((name) => path.resolve(H.SHOTS, name));
        const missing = files.filter((file) => !fs.existsSync(file) || fs.statSync(file).size === 0);
        console.log('  Capturas de task_creation_projects (rutas absolutas):');
        for (const file of files) console.log(`    ${file}`);
        ctx.assert(missing.length === 0, `faltan capturas: ${missing.map((f) => path.basename(f)).join(', ')}`);
      },
    },
  ],
};

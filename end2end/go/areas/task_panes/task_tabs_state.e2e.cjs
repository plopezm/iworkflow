// end2end/go/areas/task_panes/task_tabs_state.e2e.cjs
// Pestañas de una tarea en ejecución (commit 6de02b60: el servidor solo responde la pestaña abierta y task_panes.js
// conserva las demás). Dos comprobaciones en el navegador, sobre el worktree real de la tarea:
//   1. Cambios: el mensaje de commit escrito a medias sobrevive a ir a Archivos y volver.
//   2. Archivos: al volver se recargan las carpetas expandidas, también las anidadas, y siguen expandidas.
// El agente falso crea CAMBIO.md en el worktree; el repositorio es REPO_TASK_TABS (run_go.sh lo crea).
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');
const tag = Date.now().toString();
const WORKTREES = process.env.SMOKE_WORKTREES;
// Repository registered as the workspace of this module (run_go.sh creates it for this script).
const REPO = process.env.REPO_TASK_TABS;
const WORKSPACE = 'task-tabs-state-demo';
// The repository is one workspace for both tests; each test's task has a worktree of its own.
let registered = false;
const claimed = new Set();

const git = (wt, ...args) => execFileSync('git', ['-C', wt, ...args], { encoding: 'utf8' }).trim();

// The worktree of this module's repository that the fake agent wrote CAMBIO.md into (git worktree list names it exactly).
async function findWorktree(ctx) {
  const deadline = Date.now() + 15000;
  const root = fs.realpathSync(WORKTREES);
  while (Date.now() < deadline) {
    const listed = git(REPO, 'worktree', 'list', '--porcelain')
      .split('\n')
      .filter((line) => line.startsWith('worktree '))
      .map((line) => line.slice('worktree '.length))
      .filter((wt) => wt !== fs.realpathSync(REPO) && wt.startsWith(root + path.sep));
    const found = listed.find((wt) => !claimed.has(wt) && fs.existsSync(path.join(wt, 'CAMBIO.md')));
    if (found) {
      claimed.add(found);
      return found;
    }
    await ctx.page.waitForTimeout(200);
  }
  return null;
}

// Registers the workspace, picks the pi runtime, creates a task that starts at once and waits for the agent to answer.
async function liveTask(ctx, key) {
  const { page } = ctx;
  const prompt = `tabs-${key}-${tag}`;
  if (!registered) {
    await ctx.goto('/workspaces/new');
    await page.getByLabel('Nombre').first().fill(WORKSPACE);
    await page.getByLabel(/^Ruta absoluta/).first().fill(REPO);
    await page.getByLabel(/Rama base/).first().fill('main');
    await page.getByRole('button', { name: /Registrar|Register/ }).first().click();
    await page.getByText(REPO).first().waitFor({ timeout: 12000 });
    registered = true;
  }

  await ctx.goto('/');
  await page.locator('#board-sidebar').getByRole('link', { name: WORKSPACE }).first().click();
  // The agent bar saves the runtime; wait for the bar to show it, as git_changes.e2e.cjs does.
  const agentSelect = page.getByLabel(/^Agente/).first();
  if ((await agentSelect.inputValue()) !== 'pi') {
    await agentSelect.selectOption('pi');
    await page.waitForFunction(
      () => {
        const field = [...document.querySelectorAll('select')].find((el) => /^Agente/.test(el.labels?.[0]?.textContent?.trim() ?? ''));
        return field !== undefined && field.value === 'pi' && !document.querySelector('.htmx-request');
      },
      undefined,
      { timeout: 10000 },
    );
  }
  await page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await page.getByLabel(/^Workspace/).selectOption({ label: `${WORKSPACE} (main)` });
  await page.getByLabel('Prompt').fill(prompt);
  await page.getByLabel('Iniciar ahora').check();
  await page.getByRole('button', { name: 'Crear tarea' }).click();
  await page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
  const link = page.locator('a[href*="/tasks/"]', { hasText: prompt }).first();
  await link.waitFor({ state: 'attached', timeout: 15000 });
  const id = ((await link.getAttribute('href')) || '').match(/\/tasks\/([0-9a-f-]{36})/)?.[1];
  ctx.assert(id, 'no se obtuvo el id de la tarea creada');
  await ctx.goto(`/tasks/${id}`);
  await page.getByText(`eco: ${prompt}`).first().waitFor({ timeout: 25000 });
  // The agent's turn must be settled before the worktree is edited under it.
  await page.getByText('Esperando', { exact: true }).first().waitFor({ timeout: 20000 });
  return id;
}

const tab = (page, name) => page.getByRole('tab', { name, exact: true }).first();
const visibleIn = (page, selector) => page.locator(selector).locator('visible=true');

module.exports = {
  name: 'task_tabs_state',
  tests: [
    {
      name: 'Cambios: el mensaje de commit a medio escribir sobrevive a ir a Archivos y volver',
      fn: async (ctx) => {
        const { page } = ctx;
        ctx.assert(WORKTREES, 'falta SMOKE_WORKTREES (directorio de worktrees del servidor)');
        ctx.assert(REPO, 'falta REPO_TASK_TABS (repositorio del módulo task_tabs_state)');
        await liveTask(ctx, 'commit');
        const worktree = await findWorktree(ctx);
        ctx.assert(worktree, `no hay worktree con CAMBIO.md bajo ${WORKTREES} para ${REPO}`);
        // Something to commit: the agent's file is staged, so the commit form is shown.
        git(worktree, 'add', 'CAMBIO.md');

        await tab(page, 'Cambios').click();
        const message = visibleIn(page, '[data-testid="git-commit-message"]').first();
        await message.waitFor({ timeout: 15000 });
        await message.fill('mensaje a medio escribir');

        await tab(page, 'Archivos').click();
        await visibleIn(page, '.tree-row').first().waitFor({ timeout: 15000 });
        await tab(page, 'Cambios').click();
        await visibleIn(page, '[data-testid="git-commit-message"]').first().waitFor({ timeout: 15000 });

        const kept = await visibleIn(page, '[data-testid="git-commit-message"]').first().inputValue();
        ctx.assert(kept === 'mensaje a medio escribir', `el mensaje de commit se perdió al volver a Cambios: «${kept}»`);
        ctx.assert(git(worktree, 'diff', '--cached', '--name-only') === 'CAMBIO.md', 'el índice del worktree no debe cambiar');
      },
    },
    {
      name: 'Archivos: al volver se recargan las carpetas expandidas, anidadas incluidas, y siguen expandidas',
      fn: async (ctx) => {
        const { page } = ctx;
        ctx.assert(WORKTREES, 'falta SMOKE_WORKTREES (directorio de worktrees del servidor)');
        ctx.assert(REPO, 'falta REPO_TASK_TABS (repositorio del módulo task_tabs_state)');
        await liveTask(ctx, 'tree');
        const worktree = await findWorktree(ctx);
        ctx.assert(worktree, `no hay worktree con CAMBIO.md bajo ${WORKTREES} para ${REPO}`);
        fs.mkdirSync(path.join(worktree, 'docs', 'sub'), { recursive: true });
        fs.writeFileSync(path.join(worktree, 'docs', 'a.md'), 'alfa\n');
        fs.writeFileSync(path.join(worktree, 'docs', 'sub', 'b.md'), 'beta\n');

        await tab(page, 'Archivos').click();
        const folder = (name) => visibleIn(page, `[data-section-toggle]`).filter({ hasText: name }).first();
        const row = (name) => visibleIn(page, '.tree-row').filter({ hasText: name }).first();
        await folder('docs').click();
        await row('a.md').waitFor({ timeout: 15000 });
        await folder('sub').click();
        await row('b.md').waitFor({ timeout: 15000 });

        // Files appear on disk while the tab is away; the folders are expanded when the tab comes back.
        fs.writeFileSync(path.join(worktree, 'docs', 'nuevo.md'), 'nuevo\n');
        fs.writeFileSync(path.join(worktree, 'docs', 'sub', 'c.md'), 'gamma\n');
        await tab(page, 'Cambios').click();
        await visibleIn(page, '[data-testid="git-commit-message"], [data-testid="git-changes"]').first().waitFor({ timeout: 15000 });
        await tab(page, 'Archivos').click();

        await row('nuevo.md').waitFor({ timeout: 15000 });
        await row('c.md').waitFor({ timeout: 15000 });
        ctx.assert(await row('a.md').isVisible(), 'la carpeta docs se plegó al volver a Archivos');
        ctx.assert(await row('b.md').isVisible(), 'la carpeta anidada sub se plegó al volver a Archivos');
        ctx.assert(await folder('sub').getAttribute('aria-expanded') === 'true', 'sub no conserva su estado expandido');
      },
    },
  ],
};

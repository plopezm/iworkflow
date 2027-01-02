// end2end/go/areas/diff_git/branch_remote_loading.e2e.cjs
// The branch list of the create dialog fetches the remotes first, so a branch pushed from another clone shows up
// as origin/<name>, and a workspace change shows a loading line on the branch select while that fetch runs.
// The suite runs in Spanish (the language cookie of the harness).
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  await ctx.screenshot(path.join(SHOTS, `${name}.png`));
}

async function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

function git(dir, args) {
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l ${args}`, { stdio: 'ignore' });
}

// A repository with main pushed to a bare origin; returns both paths.
function repoWithOrigin(prefix) {
  const base = path.join(TMP, `branch-remote-${prefix}-${tag}`);
  const origin = path.join(base, 'origin.git');
  const repo = path.join(base, 'repo');
  fs.mkdirSync(repo, { recursive: true });
  execSync(`git init -q --bare -b main '${origin}'`, { stdio: 'ignore' });
  execSync(`git -C '${repo}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(repo, 'README.md'), `branch remote ${prefix}\n`);
  git(repo, 'add .');
  git(repo, 'commit -qm init');
  git(repo, `remote add origin '${origin}'`);
  git(repo, 'push -q origin main');
  return { base, origin, repo };
}

// Pushes a new branch to origin from a second clone, so the repository under test has not seen it yet.
function pushFromAnotherClone({ base, origin }, branch) {
  const other = path.join(base, 'other');
  execSync(`git clone -q '${origin}' '${other}'`, { stdio: 'ignore' });
  git(other, `push -q origin HEAD:refs/heads/${branch}`);
}

async function registerWorkspace(ctx, name, dir) {
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
}

// Opens the board of a workspace and its create dialog; returns the dialog form locator.
async function openDialog(ctx, name) {
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await sleep(300);
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  const form = ctx.page.locator('form:has(select[name=workspace_id]):visible');
  await form.locator('select[name=workspace_id]').waitFor({ state: 'attached', timeout: 15000 });
  return form;
}

async function branchValues(form) {
  return form.locator('select[name=base_branch]').first().evaluate((select) => Array.from(select.options).map((o) => o.value));
}

module.exports = {
  name: 'branch_remote_loading',
  tests: [
    {
      name: 'una rama subida desde otro clon aparece como origin/<rama> sin hacer fetch a mano',
      fn: async (ctx) => {
        const name = `brl-fetch-${tag}`;
        const repo = repoWithOrigin('fetch');
        await registerWorkspace(ctx, name, repo.repo);
        pushFromAnotherClone(repo, 'feature/pushed-elsewhere');

        const form = await openDialog(ctx, name);
        await ctx.page.waitForFunction(
          () => Array.from(document.querySelectorAll('select[name=base_branch] option')).some((o) => o.value === 'origin/feature/pushed-elsewhere'),
          null,
          { timeout: 20000 },
        );
        const values = await branchValues(form);
        ctx.assert(values.includes('origin/feature/pushed-elsewhere'), `la lista debe incluir la rama remota nueva y es ${JSON.stringify(values)}`);
        ctx.assert(values.includes('origin/main'), `la lista debe seguir incluyendo origin/main y es ${JSON.stringify(values)}`);
        await shot(ctx, 'branch-remote-1-fetched');
      },
    },
    {
      name: 'al cambiar de workspace la rama base muestra "Cargando ramas…" mientras se actualiza',
      fn: async (ctx) => {
        const first = `brl-load-a-${tag}`;
        const second = `brl-load-b-${tag}`;
        const a = repoWithOrigin('load-a');
        const b = repoWithOrigin('load-b');
        await registerWorkspace(ctx, first, a.repo);
        await registerWorkspace(ctx, second, b.repo);

        // The first open makes two branch requests: the lazy load, and the background refresh of the remotes that the loaded
        // select starts (refresh=1). The refresh holds the branch slot in htmx-request, and its loading line shows meanwhile
        // (the behaviour checked further down). Wait for that refresh to answer and for the slot to be idle, so the stray
        // check below sees only the form's own htmx-request.
        const refreshed = ctx.page.waitForResponse((r) => r.url().includes('/board/tasks/branches') && r.url().includes('refresh=1'), { timeout: 20000 });
        refreshed.catch(() => {});
        const form = await openDialog(ctx, first);
        await refreshed;
        await form.locator('select[name=base_branch]').first().waitFor({ state: 'attached', timeout: 20000 });
        const formHandle = await form.elementHandle();
        await ctx.page.waitForFunction(
          (el) => !el.querySelector('.branch-slot.htmx-request, [aria-busy="true"]'),
          formHandle,
          { timeout: 20000 },
        );
        // htmx also puts .htmx-request on the element that issues a request (the form while it submits, the workspace
        // fields while they refresh). That must not show the branch loading line: only the branch slot does.
        const strayLine = await form.evaluate((el) => {
          el.classList.add('htmx-request');
          const line = el.querySelector('.branch-slot-loading');
          const shown = line ? getComputedStyle(line).display !== 'none' : false;
          el.classList.remove('htmx-request');
          return shown;
        });
        ctx.assert(!strayLine, 'la línea "Cargando ramas…" no debe verse cuando solo un ancestro tiene htmx-request');
        let release;
        const gate = new Promise((resolve) => { release = resolve; });
        await ctx.page.route('**/board/tasks/branches*', async (route) => {
          await gate;
          // The route may already be handled when the page was torn down; that is not a test failure.
          await route.continue().catch(() => {});
        });
        try {
          const target = await form.locator('select[name=workspace_id]').evaluate(
            (select, wanted) => Array.from(select.options).find((o) => o.textContent.startsWith(wanted)).value,
            second,
          );
          await form.locator('select[name=workspace_id]').selectOption(target);

          const loading = form.locator('.branch-slot-loading').first();
          await loading.waitFor({ state: 'visible', timeout: 5000 });
          const text = (await loading.textContent()).trim();
          ctx.assert(text.includes('Cargando ramas'), `la línea de carga debe decir "Cargando ramas…" y dice "${text}"`);
          await shot(ctx, 'branch-remote-2-loading');
        } finally {
          release();
        }

        await ctx.page.waitForFunction(
          () => {
            const line = document.querySelector('.branch-slot-loading');
            return !line || getComputedStyle(line).display === 'none';
          },
          null,
          { timeout: 20000 },
        );
        await ctx.page.unroute('**/board/tasks/branches*').catch(() => {});
        await shot(ctx, 'branch-remote-3-loaded');
        const values = await branchValues(form);
        ctx.assert(values.includes('origin/main'), `tras cargar debe listarse origin/main y es ${JSON.stringify(values)}`);
      },
    },
    {
      name: 'al abrir el diálogo de crear tarea las ramas cargan en segundo plano con "Cargando ramas…"',
      fn: async (ctx) => {
        const name = `brl-open-${tag}`;
        const repo = repoWithOrigin('open');
        await registerWorkspace(ctx, name, repo.repo);

        // Hold the branch request made on load: the dialog must be usable and show the loading line meanwhile.
        let release;
        const gate = new Promise((resolve) => { release = resolve; });
        await ctx.page.route('**/board/tasks/branches*', async (route) => {
          await gate;
          await route.continue().catch(() => {});
        });
        try {
          const form = await openDialog(ctx, name);
          const loading = form.getByText('Cargando ramas').first();
          await loading.waitFor({ state: 'visible', timeout: 8000 });
          ctx.assert(await form.locator('[id^="board-branch-slot"][aria-busy="true"]').count() > 0, 'el slot de ramas debe estar ocupado (aria-busy) mientras carga');
          ctx.assert(await form.locator('select[name=base_branch]').first().count() > 0, 'el select de rama base debe verse mientras carga');
          await shot(ctx, 'branch-create-1-loading');
        } finally {
          release();
        }
        await ctx.page.waitForFunction(
          () => Array.from(document.querySelectorAll('select[name=base_branch] option')).some((o) => o.value === 'origin/main'),
          null,
          { timeout: 20000 },
        );
        await ctx.page.unroute('**/board/tasks/branches*').catch(() => {});
        await shot(ctx, 'branch-create-2-loaded');
      },
    },
  ],
};

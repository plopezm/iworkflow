// end2end/go/areas/terminal/finish_processes.e2e.cjs
// The finish dialog when processes still use the worktree: the loading line while the processes are searched, the list,
// and the progress panel while the selected ones are closed. A real `sleep` runs with the worktree as its working
// directory; page.route holds the preview GET and the finish POST back so the loading states stay on screen (the fake
// agents answer at once). The suite runs in Spanish. Screenshots go to IWF_E2E_SCREENSHOT_DIR
// (default /tmp/iwf-e2e-screens/finish-processes); the run prints their paths.
const fs = require('fs');
const path = require('path');
const { execSync, spawn } = require('child_process');
const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.IWF_E2E_SCREENSHOT_DIR || '/tmp/iwf-e2e-screens/finish-processes';

async function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `finish-proc-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `finish ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

async function registerWs(ctx, name) {
  const dir = uniqueGitRepo(name);
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  return { name, dir };
}

async function openBoard(ctx, name) {
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await sleep(300);
}

// Creates and starts a task with the fake agent and opens its detail. Returns the workspace and the task worktree.
async function liveTask(ctx, key) {
  const ws = await registerWs(ctx, `fp-${key}-${tag}`);
  await openBoard(ctx, ws.name);
  const page = ctx.page;
  const prompt = `${key}-${tag}`;
  await page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await page.getByLabel(/^Workspace/).selectOption({ label: `${ws.name} (main)` });
  await page.getByLabel('Prompt').fill(prompt);
  await page.getByLabel('Iniciar ahora').check();
  await page.getByRole('button', { name: 'Crear tarea' }).click();
  await page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
  const link = page.locator('a[href*="/tasks/"]', { hasText: prompt }).first();
  await link.waitFor({ state: 'attached', timeout: 15000 });
  await sleep(1500);
  await ctx.goto(await link.getAttribute('href'));
  await page.waitForURL(/\/tasks\/[0-9a-f-]{36}/, { timeout: 15000, waitUntil: 'commit' });
  await page.getByText(`eco: ${prompt}`).first().waitFor({ timeout: 25000 });
  await page.getByText(/❓ ¿Seguir\? \(/).first().waitFor({ timeout: 15000 });
  const pending = page.getByText(/❓ ¿Seguir\? \(pendiente\)/);
  if (await pending.first().isVisible().catch(() => false)) await page.getByRole('button', { name: 'Sí' }).first().click();
  await page.getByRole('tab', { name: 'Acciones' }).first().click();
  await sleep(300);
  return { ws, worktree: taskWorktree(ws.dir) };
}

// The worktree git created for the task: the one that is not the main checkout of the repo.
function taskWorktree(repo) {
  const out = execSync(`git -C '${repo}' worktree list --porcelain`, { encoding: 'utf8' });
  const paths = out.split('\n').filter((l) => l.startsWith('worktree ')).map((l) => l.slice(9));
  const found = paths.find((p) => p !== repo);
  if (!found) throw new Error(`la tarea no tiene worktree en ${repo}`);
  return found;
}

// Starts a process that keeps the worktree as its working directory, like a dev server the agent left behind.
function startWorktreeProcess(cwd) {
  const child = spawn('sleep', ['600'], { cwd, detached: true, stdio: 'ignore' });
  child.unref();
  return child.pid;
}

const alive = (pid) => { try { process.kill(pid, 0); return true; } catch { return false; } };

// Holds back the requests that match a rule so the loading states stay on screen, until the test releases that rule
// (the returned release(index)). One route handler decides every hold: a second page.route would take over all requests and
// the first one would never run. A timer ends a hold after a fixed time, and the checks of the loading state can run after
// it on a loaded machine: then the panel has already left its loading state. The test releases each hold after its checks.
async function holdRequests(page, rules) {
  const gates = rules.map(() => {
    let open = () => {};
    const promise = new Promise((resolve) => { open = resolve; });
    return { promise, open };
  });
  await page.route('**/*', async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const index = rules.findIndex((r) => r.method === request.method() && r.matches(pathname));
    if (index >= 0) await gates[index].promise;
    await route.continue();
  });
  return (index) => gates[index].open();
}

const opacityOf = (locator) => locator.evaluate((el) => Number(getComputedStyle(el).opacity));

// Waits until the fade-in of a loading element has ended (opacity 1), then checks it. A condition wait, not a fixed sleep.
async function fullyShown(ctx, locator, what) {
  const handle = await locator.elementHandle();
  await ctx.page.waitForFunction((el) => Number(getComputedStyle(el).opacity) === 1, handle, { timeout: 5000 }).catch(() => {});
  ctx.assert((await opacityOf(locator)) === 1, `${what} debe verse (opacidad 1)`);
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file });
  console.log(`    screenshot: ${file}`);
}

module.exports = {
  name: 'finish_processes',
  tests: [
    {
      name: 'finish_task: loading al buscar procesos, lista con el proceso y panel de progreso al cerrarlo',
      fn: async (ctx) => {
        const { worktree } = await liveTask(ctx, 'proc');
        const pid = startWorktreeProcess(worktree);
        try {
          const page = ctx.page;
          // IWF_E2E_MOBILE=1 reruns the dialog steps on a phone-sized viewport (the navigation above needs the desktop one).
          if (process.env.IWF_E2E_MOBILE) {
            await page.setViewportSize({ width: 390, height: 844 });
            await page.getByRole('button', { name: 'Panel' }).first().click();
          }
          const release = await holdRequests(page, [
            { method: 'GET', matches: (p) => p.endsWith('/finish/preview') },
            { method: 'POST', matches: (p) => p.endsWith('/finish') },
          ]);
          await shot(ctx, '01-actions-before-finish');
          await page.getByRole('button', { name: 'Finalizar' }).click();
          // The slot shows the loading line while the processes are searched.
          const loading = page.getByText('Buscando procesos que usan el worktree…');
          await loading.waitFor({ state: 'visible', timeout: 3000 });
          await fullyShown(ctx, page.locator('.htmx-indicator', { has: loading }), 'el loading de la búsqueda');
          await shot(ctx, '02-searching-processes');
          release(0);
          // The dialog lists the running process, checked by default.
          const dialog = page.locator('[data-task-finish]');
          await dialog.waitFor({ state: 'visible', timeout: 8000 });
          await loading.waitFor({ state: 'hidden', timeout: 3000 });
          ctx.assert((await dialog.innerText()).includes(`sleep · PID ${pid}`), 'el diálogo lista el proceso que usa el worktree');
          ctx.assert(await dialog.locator('input[name=process]').first().isChecked(), 'el proceso viene marcado');
          await shot(ctx, '03-dialog-with-process');
          // Confirming covers the form with the progress panel while the process is closed.
          await dialog.locator('button[type=submit]').click();
          const panel = dialog.locator('[data-submit-progress]');
          await panel.waitFor({ state: 'visible', timeout: 3000 });
          ctx.assert((await panel.locator('.submit-progress-title').innerText()) === 'Finalizando la tarea…', 'título del panel de finalizar');
          ctx.assert((await panel.locator('[data-progress-step]').count()) === 3, 'tres pasos: agente, procesos, commit');
          await fullyShown(ctx, panel, 'el panel de progreso');
          await shot(ctx, '04-closing-progress');
          release(1);
          await page.getByText('Pendiente de revisión').first().waitFor({ timeout: 25000 });
          await shot(ctx, '05-awaiting-review');
          let gone = false;
          for (let i = 0; i < 20 && !gone; i += 1) { gone = !alive(pid); if (!gone) await sleep(250); }
          ctx.assert(gone, 'el proceso seleccionado se cerró al finalizar');
        } finally {
          try { process.kill(pid, 'SIGKILL'); } catch { /* already closed */ }
        }
      },
    },
  ],
};

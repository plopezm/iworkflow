// end2end/go/areas/task_panes/task_leave_actions.e2e.cjs
// Reset and discard from the actions tab of a task close the tab of the task and open no other tab (no workspace
// board). The suite runs in Spanish. Screenshots go to IWF_E2E_SCREENSHOT_DIR
// (default /tmp/iwf-e2e-screens/task-leave-actions); the run prints their paths.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.IWF_E2E_SCREENSHOT_DIR || '/tmp/iwf-e2e-screens/task-leave-actions';
const TABS = '[data-dock-tab-button]';

async function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `leave-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `leave ${prefix}\n`);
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
  return name;
}

// Creates and starts a task with the fake agent, opens its detail and its actions tab. Returns the workspace name.
async function liveTask(ctx, key) {
  const name = await registerWs(ctx, `lv-${key}-${tag}`);
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await sleep(300);
  const page = ctx.page;
  const prompt = `${key}-${tag}`;
  await page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await page.getByLabel(/^Workspace/).selectOption({ label: `${name} (main)` });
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
  await page.getByRole('tab', { name: 'Acciones' }).first().click();
  await sleep(300);
  return name;
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file });
  console.log(`    screenshot: ${file}`);
}

const tabPaths = (page) => page.locator(TABS).evaluateAll((els) => els.map((el) => el.dataset.dockPath));

async function leaves(ctx, key, button) {
  await liveTask(ctx, key);
  const page = ctx.page;
  const before = await tabPaths(page);
  const taskPath = before.find((p) => /^\/tasks\/[0-9a-f-]{36}/.test(p));
  ctx.assert(Boolean(taskPath), `la pestaña de la tarea está abierta (${before.join(', ')})`);
  await page.getByText('Zona de peligro').first().click();
  await page.getByRole('button', { name: button, exact: true }).waitFor({ timeout: 5000 });
  await shot(ctx, `${key}-1-before`);
  // Hold the POST for a moment so the loading state of the button can be asserted and captured.
  await page.route(new RegExp(`/tasks/[0-9a-f-]{36}/${key}`), async (route) => {
    await sleep(1500);
    await route.continue();
  });
  const action = page.getByRole('button', { name: button, exact: true });
  await action.click();
  await page.locator('button[data-busy-request].htmx-request').waitFor({ timeout: 3000 });
  const busy = await action.evaluate((el) => ({
    disabled: el.disabled,
    pointer: getComputedStyle(el).pointerEvents,
    spinner: getComputedStyle(el, '::before').content,
    border: getComputedStyle(el, '::before').borderTopWidth,
  }));
  ctx.assert(busy.disabled, 'el botón queda deshabilitado mientras se procesa');
  ctx.assert(busy.pointer === 'none', `el botón ignora clics (pointer-events ${busy.pointer})`);
  ctx.assert(busy.spinner !== 'none' && busy.border !== '0px', `el botón muestra el spinner (${busy.spinner}, ${busy.border})`);
  await shot(ctx, `${key}-1b-loading`);
  await page.locator(`${TABS}[data-dock-path="${taskPath}"]`).waitFor({ state: 'detached', timeout: 10000 });
  await sleep(1500);
  const after = await tabPaths(page);
  ctx.assert(!after.includes(taskPath), 'la pestaña de la tarea se cerró');
  const opened = after.filter((p) => !before.includes(p));
  ctx.assert(opened.length === 0, `no se abre ninguna otra pestaña (se abrieron: ${opened.join(', ') || 'ninguna'})`);
  await shot(ctx, `${key}-2-after`);
}

module.exports = {
  name: 'task_leave_actions',
  tests: [
    { name: 'restablecer cierra la pestaña de la tarea y no abre ninguna otra', fn: (ctx) => leaves(ctx, 'reset', 'Restablecer') },
    { name: 'descartar cierra la pestaña de la tarea y no abre ninguna otra', fn: (ctx) => leaves(ctx, 'discard', 'Descartar') },
  ],
};

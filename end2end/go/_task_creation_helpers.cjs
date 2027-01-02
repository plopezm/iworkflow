// end2end/go/_task_creation_helpers.cjs
// Helpers of task_creation_projects.e2e.cjs: real git repos, the workspace registration and the create composer
// (copied from multi_project_tasks.e2e.cjs and tasks_actions.e2e.cjs), plus the disk checks of the worktrees the
// server creates under SMOKE_WORKTREES. The leading underscore keeps the runner from listing this file as a spec.
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';

// The composer of the create tab: the visible form that holds the workspace select.
const CREATE = 'form:has(select[name=workspace_id]):visible';
// The project picker of the create tab: one line per other workspace in its dialog (its name, its path and the two mode
// checkboxes, shown as the segments Solo lectura | Editar), and the chosen projects as rows below its button. A read-only project is its related_project_id checkbox; an editable
// one is its project_id checkbox.
const pickerRow = (ctx, id) => ctx.page.locator(`${CREATE} [data-related-row][data-workspace-id="${id}"]`);
const readBox = (ctx, id) => ctx.page.locator(`${CREATE} input[name="related_project_id"][value="${id}"]`);
const projectBox = (ctx, id) => ctx.page.locator(`${CREATE} input[name="project_id"][value="${id}"]`);
const chosenRow = (ctx, id) => ctx.page.locator(`${CREATE} [data-chosen-projects] [data-chosen-row][data-workspace-id="${id}"]`);
const projectRow = pickerRow;
const projectBranch = (ctx, id) => ctx.page.locator(`${CREATE} select[name="project_base_branch_${id}"]`);

async function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

// Polls fn until it returns a truthy value. The disk and the UI reach their final state a little after the request.
async function waitFor(fn, what, ms = 20000) {
  const end = Date.now() + ms;
  for (;;) {
    const value = fn();
    if (value) return value;
    if (Date.now() > end) throw new Error(`tiempo agotado esperando: ${what}`);
    await sleep(250);
  }
}

// Creates a real git repo with `main` (README.md). With `develop`, the branch develop carries a commit that main
// lacks (develop.txt), so a worktree started from develop has the file and one started from main does not.
function makeRepo(prefix, { develop = false } = {}) {
  const dir = fs.mkdtempSync(path.join(TMP, `task-create-${prefix}-`));
  const git = (...args) => execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@l', ...args], { stdio: 'ignore' });
  git('init', '-q', '-b', 'main');
  fs.writeFileSync(path.join(dir, 'README.md'), `task creation ${prefix}\n`);
  git('add', '.');
  git('commit', '-qm', 'init');
  if (develop) {
    git('checkout', '-q', '-b', 'develop');
    fs.writeFileSync(path.join(dir, 'develop.txt'), 'solo en develop\n');
    git('add', '.');
    git('commit', '-qm', 'develop');
    git('checkout', '-q', 'main');
  }
  return dir;
}

let registrations = 0;

// Registers a fresh real git repo as a workspace from the Workspaces screen and waits until it is listed.
// The form is posted as its own submit would post it (name, path, base branch): the registration form has its own suites, and
// filling it for every repo of a test cost seconds each. The workspace must be listed before this returns.
async function registerRepo(ctx, prefix, opts = {}) {
  registrations += 1;
  const name = `tc-${prefix}-${tag}-${registrations}`;
  const dir = makeRepo(name, opts);
  const response = await ctx.page.request.post(`${process.env.SMOKE_BASE_URL}/workspaces/register`, {
    form: { name, path: dir, base_branch: 'main' },
  });
  ctx.assert(response.ok(), `registrar ${name} respondió ${response.status()}`);
  await ctx.goto('/workspaces');
  await ctx.page.getByText(name).first().waitFor({ timeout: 12000 });
  return { name, dir };
}

// Opens the board of a workspace from the sidebar.
async function openBoard(ctx, name) {
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await sleep(300);
}

// Opens the create tab of the board and chooses the workspace as the primary project.
async function openCreate(ctx, ws) {
  await openBoard(ctx, ws.name);
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).waitFor({ state: 'visible', timeout: 10000 });
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${ws.name} (main)` });
}

// The id of a workspace, read from the option of the create select (its value is the workspace id).
async function workspaceId(ctx, name) {
  return ctx.page.locator(`${CREATE} select[name=workspace_id] option`).evaluateAll(
    (options, label) => options.find((option) => option.textContent === label)?.value ?? '',
    `${name} (main)`,
  );
}

// The base branch combobox of an editable project: the searchable input the script puts in front of its select.
const branchCombo = (ctx, id) => chosenRow(ctx, id).locator('[role="combobox"]');

// Opens the base branch combobox of an editable project and picks the option with that text, as a user does.
async function pickBranch(ctx, id, branch) {
  const input = branchCombo(ctx, id);
  await input.click();
  const option = chosenRow(ctx, id).locator('[role="option"]', { hasText: branch }).first();
  await option.waitFor({ state: 'visible', timeout: 10000 });
  await option.click();
  // The dropdown stays open after a pick until the input loses focus: blur it, so the shot shows the picked value.
  await input.evaluate((el) => el.blur());
  await input.and(ctx.page.locator('[aria-expanded="false"]')).waitFor({ state: 'attached', timeout: 5000 }).catch(() => {});
}

// Scrolls the block into view (only when it is outside the viewport) and lets the page settle before a shot.
async function revealBlock(ctx, locator) {
  await locator.scrollIntoViewIfNeeded();
  await settle(ctx);
}

// Waits until no htmx request is in flight and no CSS animation runs, so a shot shows the final state. A page that never
// goes quiet is not an error for a screenshot: the shot is taken after the wait gives up.
async function settle(ctx) {
  await ctx.page.waitForFunction(
    () => document.querySelectorAll('.htmx-request').length === 0
      && document.getAnimations().every((a) => a.playState !== 'running'),
    null,
    // Probe: a page that never goes quiet is normal for some screens, and the shot is taken anyway.
    { timeout: 5000, probe: true },
  ).catch(() => {});
  await sleep(250);
}

// Fills the title and the prompt of the create tab; start_now is set explicitly by the caller.
// Opens the picker of the create tab (its button, "Añadir proyectos") and waits until its dialog shows.
async function openPicker(ctx) {
  await ctx.page.locator(`${CREATE} [data-related-open]`).click();
  await ctx.page.locator(`${CREATE} [data-modal]:visible`).waitFor({ state: 'visible', timeout: 5000 });
}

// Closes the picker dialog with its Done button ("Hecho").
async function closePicker(ctx) {
  await ctx.page.locator(`${CREATE} [data-modal]:visible`).getByRole('button', { name: 'Hecho' }).click();
  await ctx.page.locator(`${CREATE} [data-modal]:visible`).waitFor({ state: 'hidden', timeout: 5000 });
}

// Puts the workspace in the task with a mode: 'read' (Solo lectura) or 'edit' (Editar), by ticking its mode checkbox.
async function chooseMode(ctx, id, mode) {
  await (mode === 'edit' ? projectBox(ctx, id) : readBox(ctx, id)).check();
}

// The size of the create form: it must not grow with the workspaces the picker lists, only with the chosen projects.
async function formHeight(ctx) {
  // The primary's branch list loads in the background and shows a loading line until it does: measure once it is settled.
  await ctx.page.locator(`${CREATE} [data-primary-project] [aria-busy="true"]`).first().waitFor({ state: 'detached', timeout: 15000 }).catch(() => {});
  // Fields that refresh by themselves (the workspaces registered meanwhile, the branch lists) add a transient line until
  // they settle: the height is read once it stays the same for several samples, never from the first one.
  let last = -1;
  let stable = 0;
  for (let attempt = 0; attempt < 40 && stable < 4; attempt += 1) {
    const box = await ctx.page.locator(CREATE).boundingBox();
    if (!box) throw new Error('el formulario de nueva tarea no tiene caja visible');
    stable = Math.abs(box.height - last) < 0.5 ? stable + 1 : 0;
    last = box.height;
    if (stable < 4) await sleep(150);
  }
  if (stable < 4) throw new Error(`el formulario de nueva tarea no se estabilizó: sigue cambiando (${last}px)`);
  return last;
}

// Registers a workspace from a new dock tab, so the create tab stays open and its workspace fields refresh by themselves.
async function registerRepoInDock(ctx, prefix) {
  registrations += 1;
  const name = `tc-${prefix}-${tag}-${registrations}`;
  const dir = makeRepo(name, {});
  // Workspaces lives in the "Proyectos" accordion of the sidebar, which starts closed.
  const workspacesLink = ctx.page.locator('[data-nav-key="projects"]').getByRole('link', { name: 'Workspaces' });
  if (!(await workspacesLink.isVisible())) {
    await ctx.page.locator('[data-nav-key="projects"] [data-section-toggle]').click();
  }
  await workspacesLink.click();
  await ctx.page.getByRole('button', { name: /Nuevo workspace/ }).first().click();
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(name).first().waitFor({ timeout: 12000 });
  return { name, dir };
}

async function fillCreate(ctx, title, prompt, startNow) {
  await ctx.page.locator(`${CREATE} input[name=title]`).fill(title);
  await ctx.page.locator(`${CREATE} textarea[name=prompt]`).fill(prompt);
  const box = ctx.page.locator(`${CREATE} input[name=start_now]`);
  if (startNow) await box.check(); else await box.uncheck();
}

// Submits the create tab and waits until it closes.
async function submitCreate(ctx) {
  await ctx.page.locator(`${CREATE} button[type=submit]`, { hasText: 'Crear tarea' }).click();
  await ctx.page.locator(CREATE).waitFor({ state: 'detached', timeout: 15000 });
}

// The id of the task with that title. A started task is a board card with a link (href /tasks/<uuid>); a backlog
// card is a loose card that carries its id in data-task-id and has no link.
async function taskIdByTitle(ctx, title) {
  const link = ctx.page.locator('a[href*="/tasks/"]', { hasText: title }).first();
  const loose = ctx.page.locator('[data-loose-task][data-task-id]', { hasText: title }).first();
  const end = Date.now() + 15000;
  for (;;) {
    if (await link.count()) {
      const href = await link.getAttribute('href');
      const id = (href.match(/\/tasks\/([0-9a-f-]{36})/) || [])[1];
      if (!id) throw new Error(`no se obtuvo el id de la tarea "${title}" (href ${href})`);
      return id;
    }
    if (await loose.count()) {
      const id = await loose.getAttribute('data-task-id');
      if (id) return id;
    }
    if (Date.now() > end) throw new Error(`no aparece en el tablero la tarea "${title}"`);
    await sleep(250);
  }
}

// The card of the task on the board, once it is out of the backlog column. Returns the card locator.
async function cardOutOfBacklog(ctx, id, title) {
  const card = ctx.page.locator(`[data-stage]:not([data-stage="backlog"]):has(a[href*="/tasks/${id}"])`).first();
  await card.waitFor({ state: 'visible', timeout: 25000 });
  const inBacklog = await ctx.page.locator(`[data-stage="backlog"]:has(a[href*="/tasks/${id}"]), [data-stage="backlog"][data-task-id="${id}"]`).count();
  ctx.assert(inBacklog === 0, `la tarjeta sigue en Backlog (${inBacklog} elemento(s))`);
  const text = await card.innerText();
  ctx.assert(text.includes(title), `la tarjeta fuera de Backlog no muestra el título "${title}"`);
  return card;
}

// The card of the task in the backlog column.
async function cardInBacklog(ctx, id, title) {
  const card = ctx.page.locator(`[data-stage="backlog"][data-task-id="${id}"]`).first();
  await card.waitFor({ state: 'visible', timeout: 20000 });
  const text = await card.innerText();
  ctx.assert(text.includes(title), `la tarjeta de Backlog no muestra el título "${title}"`);
  return card;
}

// Real path of a directory, or the path as given when it does not exist.
function realOr(p) {
  try { return fs.realpathSync(p); } catch { return path.resolve(p); }
}

// The worktrees root of the server (IWF_HOME/worktrees), resolved like git resolves paths.
function worktreesRoot() {
  const root = process.env.SMOKE_WORKTREES;
  if (!root) throw new Error('falta SMOKE_WORKTREES (directorio de worktrees del servidor)');
  return realOr(root);
}

// The worktrees of a repo other than the repo itself, from `git worktree list --porcelain`.
// Each entry is { path, branch } (branch without refs/heads/, empty when detached).
function worktreesOf(repo) {
  const out = execFileSync('git', ['-C', repo, 'worktree', 'list', '--porcelain'], { encoding: 'utf8' });
  const main = realOr(repo);
  return out.split('\n\n').filter(Boolean).map((block) => {
    const lines = block.split('\n');
    const wt = (lines.find((l) => l.startsWith('worktree ')) || '').slice('worktree '.length);
    const branch = (lines.find((l) => l.startsWith('branch ')) || '').slice('branch '.length).replace(/^refs\/heads\//, '');
    return { path: wt, branch };
  }).filter((entry) => entry.path && entry.path !== main);
}

// The worktrees of a repo that live under the server's worktrees root.
function taskWorktreesOf(repo) {
  const root = worktreesRoot() + path.sep;
  return worktreesOf(repo).filter((entry) => entry.path.startsWith(root));
}

// The branch currently checked out in a folder, as git reports it.
function headOf(folder) {
  return execFileSync('git', ['-C', folder, 'rev-parse', '--abbrev-ref', 'HEAD'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
}

// Names of the entries under the worktrees root (two levels), to prove that nothing new was written to disk.
function treeSnapshot() {
  const root = worktreesRoot();
  if (!fs.existsSync(root)) return [];
  const names = [];
  for (const a of fs.readdirSync(root)) {
    names.push(a);
    const sub = path.join(root, a);
    if (fs.statSync(sub).isDirectory()) for (const b of fs.readdirSync(sub)) names.push(`${a}/${b}`);
  }
  return names.sort();
}

// Screenshots: each one is written under SMOKE_SCREENSHOT_DIR with its fixed name. A failed capture fails the test.
const shotLog = [];
async function shot(ctx, name, locator) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.resolve(SHOTS, name);
  await settle(ctx);
  if (locator) await locator.screenshot({ path: file }); else await ctx.page.screenshot({ path: file });
  const size = fs.statSync(file).size;
  if (!(size > 0)) throw new Error(`captura vacía: ${file}`);
  shotLog.push(file);
  console.log(`  [captura] ${file} (${size} bytes)`);
  return file;
}

// Finishes a task from its page: answers the pending "¿Seguir?" question, then confirms "Finalizar" in its dialog.
// Same steps as tasks_actions.e2e.cjs (finishedTask).
async function finishTask(ctx, id) {
  await ctx.goto(`/tasks/${id}`);
  const page = ctx.page;
  await page.getByText(/❓ ¿Seguir\?/).first().waitFor({ timeout: 25000 });
  if (await page.getByText(/❓ ¿Seguir\? \(pendiente\)/).first().isVisible().catch(() => false)) {
    await page.getByRole('button', { name: 'Sí' }).first().click();
  }
  await page.getByRole('button', { name: 'Finalizar' }).click();
  await page.locator('[data-task-finish] button[type="submit"]').click();
  await page.getByText('Pendiente de revisión').first().waitFor({ timeout: 30000 });
}

// Discards the task from the Actions tab of its page (same steps as tasks_actions.e2e.cjs, discard_task).
async function discardFromActions(ctx) {
  const page = ctx.page;
  await page.getByRole('tab', { name: 'Acciones' }).first().click();
  await sleep(300);
  // "Descartar" lives in the collapsed danger zone of the Actions tab: open it first.
  if (!(await page.getByRole('button', { name: 'Descartar' }).isVisible().catch(() => false))) {
    await page.getByText(/Zona de peligro/i).first().click();
  }
  // Descartar closes the tab and opens no other (discardTask -> leaveAction), so the page no longer shows the new state:
  // the task is opened again and its header says "Descartada".
  const taskId = /\/tasks\/([^/?#]+)/.exec(page.url());
  await page.getByRole('button', { name: 'Descartar' }).click();
  if (taskId) {
    await page.getByRole('button', { name: 'Descartar' }).waitFor({ state: 'detached', timeout: 25000 });
    await ctx.goto(`/tasks/${taskId[1]}`);
  }
  await page.getByText('Descartada', { exact: true }).first().waitFor({ timeout: 25000 });
}

// Finishes a task that the fake agent has put to work, then discards it from the Actions tab.
async function finishAndDiscard(ctx, id, name) {
  try {
    await finishTask(ctx, id);
    await discardFromActions(ctx);
  } catch (err) {
    // Diagnostic only: the state of the task when the finish or the discard stopped.
    await shot(ctx, `diag-${name}-finish-failed.png`).catch(() => {});
    throw err;
  }
}

module.exports = {
  tag, TMP, SHOTS, CREATE, projectRow, projectBox, projectBranch,
  sleep, waitFor, makeRepo, registerRepo, openBoard, openCreate, workspaceId, fillCreate, submitCreate,
  taskIdByTitle, cardOutOfBacklog, cardInBacklog, worktreesRoot, worktreesOf, taskWorktreesOf, headOf,
  treeSnapshot, shot, shotLog, finishAndDiscard, finishTask, discardFromActions, realOr, settle, revealBlock, branchCombo, pickBranch,
  pickerRow, readBox, chosenRow, openPicker, closePicker, chooseMode, formHeight, registerRepoInDock,
};

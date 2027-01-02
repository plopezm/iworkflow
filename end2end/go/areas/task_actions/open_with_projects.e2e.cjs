// end2end/go/areas/task_actions/open_with_projects.e2e.cjs
// "Abrir con" with several editable projects (odd/tasks/multiproject-prmr.md, S4; T4, commit d302ae51).
//   - A task with more than one editable project shows, in the "Abrir con" dialog, a <select name="project"> whose
//     first option is the whole task (the default) followed by one option per editable project. A read-only related
//     project is never listed.
//   - A single-project task shows no selector.
//   - Launching with a chosen project runs the application in that project's folder, not in the task container.
// The two-project and single-project tasks are created through the create dialog, as multiproject.e2e.cjs does
// (the helpers below are copies of it). The launcher is a shell command that writes a marker file into the folder it
// starts in. Each scenario writes its own marker name so the tests do not see each other's files in the shared
// two-project task. The suite runs in Spanish. Screenshots go to OPENWITH_SHOTS_DIR (default /tmp/e2e-openwith-shots).

const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.OPENWITH_SHOTS_DIR || '/tmp/e2e-openwith-shots';
const WORKTREES = process.env.SMOKE_WORKTREES;
const WHOLE_TASK_LABEL = 'Toda la tarea (todos los proyectos)';

// The composer of the create tab: the visible form that holds the workspace select.
const CREATE = 'form:has(select[name=workspace_id]):visible';

function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

function git(dir, ...args) {
  return execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@l', ...args], { stdio: 'ignore' });
}

// Real git repo on main, with one commit. The directory lives under SMOKE_TMP_DIR, which run_go.sh removes.
function makeRepo(prefix) {
  const dir = fs.mkdtempSync(path.join(TMP, `openwith-${prefix}-`));
  git(dir, 'init', '-q', '-b', 'main');
  fs.writeFileSync(path.join(dir, 'README.md'), `open with ${prefix}\n`);
  git(dir, 'add', '.');
  git(dir, 'commit', '-qm', 'init');
  return dir;
}

let registrations = 0;

// Registers a workspace from the Workspaces screen and waits until it is listed.
async function registerWs(ctx, prefix) {
  registrations += 1;
  const name = `owp-${prefix}-${tag}-${registrations}`;
  const dir = makeRepo(name);
  await ctx.goto('/workspaces');
  await ctx.page.getByRole('button', { name: /Nuevo workspace/ }).first().click();
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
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

// The id of a workspace, read from its option in the create select (the value is the workspace id).
async function workspaceId(ctx, name) {
  return ctx.page.locator(`${CREATE} select[name=workspace_id] option`).evaluateAll(
    (options, label) => options.find((option) => option.textContent === label)?.value ?? '',
    `${name} (main)`,
  );
}

// Waits until no htmx request is in flight and no animation runs, so a screenshot shows the final state.
async function settle(ctx) {
  await ctx.page.waitForFunction(
    () => document.querySelectorAll('.htmx-request').length === 0
      && document.getAnimations().every((a) => a.playState !== 'running'),
    null,
    { timeout: 5000 },
  ).catch(() => {});
  await sleep(250);
}

// Saves a screenshot under OPENWITH_SHOTS_DIR. The element locator is optional; a capture that comes out empty fails.
async function shot(ctx, name, locator) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, name);
  await settle(ctx);
  if (locator) await locator.screenshot({ path: file }); else await ctx.page.screenshot({ path: file });
  const size = fs.statSync(file).size;
  ctx.assert(size > 0, `captura vacía: ${file}`);
  console.log(`  [captura] ${file} (${size} bytes)`);
  return file;
}

// Creates a task of the primary workspace with the extra editable projects (Editar) and the read-only ones
// (Solo lectura) chosen in the project picker, and starts it. Returns the task id and the workspace ids.
async function createTask(ctx, { key, primary, editable = [], readOnly = [] }) {
  await openBoard(ctx, primary.name);
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).waitFor({ state: 'visible', timeout: 10000 });
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${primary.name} (main)` });
  const title = `owp-${key}-${tag}`;
  await ctx.page.locator(`${CREATE} input[name=title]`).fill(title);
  await ctx.page.locator(`${CREATE} textarea[name=prompt]`).fill(title);

  const ids = { primary: await workspaceId(ctx, primary.name) };
  for (const ws of editable) ids[ws.name] = await workspaceId(ctx, ws.name);
  for (const ws of readOnly) ids[ws.name] = await workspaceId(ctx, ws.name);

  if (editable.length > 0 || readOnly.length > 0) {
    await ctx.page.locator(`${CREATE} [data-related-open]`).click();
    await ctx.page.locator(`${CREATE} [data-modal]:visible`).waitFor({ state: 'visible', timeout: 5000 });
    for (const ws of editable) {
      await ctx.page.locator(`${CREATE} input[name="project_id"][value="${ids[ws.name]}"]`).check();
    }
    for (const ws of readOnly) {
      await ctx.page.locator(`${CREATE} input[name="related_project_id"][value="${ids[ws.name]}"]`).check();
    }
    await ctx.page.locator(`${CREATE} [data-modal]:visible`).getByRole('button', { name: 'Hecho' }).click();
    await ctx.page.locator(`${CREATE} [data-modal]:visible`).waitFor({ state: 'hidden', timeout: 5000 });
  }

  await ctx.page.locator(`${CREATE} input[name=start_now]`).check();
  await ctx.page.locator(`${CREATE} button[type=submit]`, { hasText: 'Crear tarea' }).click();
  await ctx.page.locator(CREATE).waitFor({ state: 'detached', timeout: 15000 });

  // A started task is a board card with a link to /tasks/<uuid>; wait for it, then read the id from the href.
  const link = ctx.page.locator('a[href*="/tasks/"]', { hasText: title }).first();
  await link.waitFor({ state: 'attached', timeout: 20000 });
  const href = await link.getAttribute('href');
  const id = (href.match(/\/tasks\/([0-9a-f-]{36})/) || [])[1];
  if (!id) throw new Error(`no se obtuvo el id de la tarea "${title}" (href ${href})`);
  return { id, ids, title };
}

// Finishes a started task from its page: answers the pending question, then confirms "Finalizar" in its dialog.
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

// Opens the task page, its Acciones tab and the "Abrir con" dialog, and adds one launcher that writes `marker` into
// the folder it starts in. Returns the dialog locator and the launcher name.
async function addMarkerLauncher(ctx, { marker, name }) {
  await ctx.page.getByRole('tab', { name: 'Acciones' }).first().click();
  await sleep(300);
  await ctx.page.getByRole('button', { name: 'Abrir con', exact: true }).click();
  const dialog = ctx.page.locator('[data-modal]').filter({ hasText: 'Abrir con' });
  await dialog.locator('[data-open-with-new]').waitFor({ timeout: 10000 });
  await dialog.locator('[data-open-with-new]').click();
  await dialog.getByRole('button', { name: 'Añadir', exact: true }).waitFor({ timeout: 10000 });
  await dialog.getByLabel('Nombre', { exact: true }).fill(name);
  await dialog.getByLabel(/^Ruta del ejecutable/).fill('/bin/sh');
  await dialog.getByLabel(/^Parámetros extra/).fill(`-c\nprintf ok > ${marker}`);
  await dialog.getByRole('button', { name: 'Añadir', exact: true }).click();
  await dialog.locator('[data-launcher]').filter({ hasText: name }).waitFor({ timeout: 10000 });
  return dialog;
}

function launcherRow(dialog, name) {
  return dialog.locator('[data-launcher]').filter({ hasText: name });
}

// The launchers of "Abrir con" are global to the server, and other modules (task_actions_layout) count them. So every
// test deletes the launcher it added, whether it passed or failed, and a failure of the cleanup never hides the failure
// of the test itself.
function removingLauncher(name, fn) {
  return async (ctx) => {
    let failure = null;
    try {
      await fn(ctx);
    } catch (error) {
      failure = error;
    }
    try {
      const page = ctx.page;
      if (!(await page.locator('[data-modal]').filter({ hasText: 'Abrir con' }).count())) {
        await page.getByRole('button', { name: 'Abrir con', exact: true }).click();
      }
      const dialog = page.locator('[data-modal]').filter({ hasText: 'Abrir con' });
      const row = launcherRow(dialog, name);
      await row.waitFor({ timeout: 10000 });
      await row.getByRole('button', { name: 'Eliminar' }).click();
      await row.waitFor({ state: 'detached', timeout: 10000 });
      await page.keyboard.press('Escape');
    } catch (cleanupError) {
      if (!failure) failure = cleanupError;
    }
    if (failure) throw failure;
  };
}

// The task container (task.WorktreePath). The detail prints the first worktree path it finds: for a multi-project task
// that is the folder of the primary project, which sits inside the container next to the extra project's folder. So when
// the extra project's folder is a sibling of the printed path, the container is its parent.
async function containerOf(ctx, extraId) {
  const text = await ctx.page.evaluate(() => document.body.innerText);
  const found = text.match(/\/\S*worktrees\/\S+/);
  ctx.assert(found, 'no se encontró la ruta del worktree en el detalle de la tarea');
  const printed = found[0];
  if (extraId) {
    const parent = path.dirname(printed);
    if (fs.readdirSync(parent).some((entry) => entry.endsWith(dirSuffix(extraId)))) return parent;
  }
  return printed;
}

// The folder name of a project is the slug of its workspace name, then "-" and the first 8 characters of the workspace
// id (models.WorkspaceDirName), so the id is what identifies it.
function dirSuffix(workspaceId) {
  return `-${workspaceId.slice(0, 8)}`;
}

// The folder of one project inside the container.
function projectFolder(container, workspaceId) {
  const hits = fs.readdirSync(container).filter((entry) => entry.endsWith(dirSuffix(workspaceId)));
  if (hits.length !== 1) throw new Error(`se esperaba una carpeta de proyecto para ${workspaceId} y hay ${hits.length} en ${container}`);
  return path.join(container, hits[0]);
}

async function waitForFile(file, timeout = 10000) {
  const start = Date.now();
  while (Date.now() - start < timeout) {
    if (fs.existsSync(file)) return fs.readFileSync(file, 'utf8');
    await sleep(200);
  }
  throw new Error(`el fichero ${file} no apareció`);
}

// The two-project task shared by the first two tests: a primary and one extra editable project (plus nothing else:
// the read-only project is registered so the dialog is checked against a real related project).
let twoCache = null;
async function twoProjectTask(ctx) {
  if (twoCache) return twoCache;
  const a = await registerWs(ctx, 'main');
  const b = await registerWs(ctx, 'extra');
  const c = await registerWs(ctx, 'readonly');
  const made = await createTask(ctx, { key: 'two', primary: a, editable: [b], readOnly: [c] });
  await finishTask(ctx, made.id);
  twoCache = { id: made.id, ids: made.ids, a, b, c };
  return twoCache;
}

// ---- tests ----
module.exports = {
  name: 'open_with_projects',
  tests: [
    {
      name: 'abrir con (dos proyectos): el selector ofrece la tarea entera y cada proyecto editable, sin el de solo lectura',
      fn: removingLauncher(`Selector ${tag}`, async (ctx) => {
        ctx.assert(WORKTREES, 'falta SMOKE_WORKTREES (directorio de worktrees del servidor)');
        const t = await twoProjectTask(ctx);
        await ctx.goto(`/tasks/${t.id}`);
        const dialog = await addMarkerLauncher(ctx, { marker: 'opened-by-e2e-extra', name: `Selector ${tag}` });

        const select = dialog.locator('select[name="project"]');
        await select.waitFor({ state: 'visible', timeout: 10000 });
        ctx.assert(await dialog.locator('select[name="project"]').count() === 1, 'falta el selector de proyecto con dos proyectos');
        const labels = await select.locator('option').allInnerTexts();
        ctx.assert(JSON.stringify(labels.map((l) => l.trim())) === JSON.stringify([WHOLE_TASK_LABEL, t.a.name, t.b.name]),
          `opciones del selector inesperadas: ${JSON.stringify(labels)}`);
        const values = await select.locator('option').evaluateAll((options) => options.map((o) => o.value));
        ctx.assert(JSON.stringify(values) === JSON.stringify(['', t.ids.primary, t.ids[t.b.name]]),
          `valores del selector inesperados (la tarea entera es ""): ${JSON.stringify(values)}`);
        ctx.assert(!labels.some((l) => l.includes(t.c.name)), `el proyecto de solo lectura aparece en el selector: ${JSON.stringify(labels)}`);
        ctx.assert(await select.inputValue() === '', 'la opción por defecto no es la tarea entera');

        await shot(ctx, '01-dialog-two-projects-selector.png', dialog);
        await select.selectOption({ label: t.b.name });
        ctx.assert(await select.inputValue() !== '', 'no se seleccionó el proyecto adicional');

        await launcherRow(dialog, `Selector ${tag}`).getByRole('button', { name: 'Abrir', exact: true }).click();
        await dialog.waitFor({ state: 'detached', timeout: 10000 });

        const container = await containerOf(ctx, t.ids[t.b.name]);
        const extraDir = projectFolder(container, t.ids[t.b.name]);
        const written = await waitForFile(path.join(extraDir, 'opened-by-e2e-extra'));
        ctx.assert(written === 'ok', `el marcador del proyecto adicional tiene contenido inesperado: "${written}"`);
        ctx.assert(!fs.existsSync(path.join(container, 'opened-by-e2e-extra')),
          'el marcador quedó en la raíz de la tarea, no en el proyecto elegido');
        await shot(ctx, '04-after-launch-extra-project.png');
      }),
    },
    {
      name: 'abrir con (dos proyectos): elegir "Toda la tarea" abre la aplicación en la carpeta de la tarea',
      fn: removingLauncher(`Entera ${tag}`, async (ctx) => {
        const t = await twoProjectTask(ctx);
        await ctx.goto(`/tasks/${t.id}`);
        const dialog = await addMarkerLauncher(ctx, { marker: 'opened-by-e2e-whole', name: `Entera ${tag}` });

        const select = dialog.locator('select[name="project"]');
        await select.waitFor({ state: 'visible', timeout: 10000 });
        ctx.assert(await select.inputValue() === '', 'la opción por defecto no es la tarea entera');
        await select.selectOption({ label: WHOLE_TASK_LABEL });

        await launcherRow(dialog, `Entera ${tag}`).getByRole('button', { name: 'Abrir', exact: true }).click();
        await dialog.waitFor({ state: 'detached', timeout: 10000 });

        const container = await containerOf(ctx, t.ids[t.b.name]);
        const written = await waitForFile(path.join(container, 'opened-by-e2e-whole'));
        ctx.assert(written === 'ok', `el marcador de la tarea entera tiene contenido inesperado: "${written}"`);
        const extraDir = projectFolder(container, t.ids[t.b.name]);
        ctx.assert(!fs.existsSync(path.join(extraDir, 'opened-by-e2e-whole')),
          'el marcador de la tarea entera quedó también en el proyecto adicional');
      }),
    },
    {
      name: 'abrir con (un proyecto): no hay selector y la aplicación se abre en el worktree de la tarea',
      fn: removingLauncher(`Unica ${tag}`, async (ctx) => {
        const a = await registerWs(ctx, 'single');
        const made = await createTask(ctx, { key: 'single', primary: a });
        await finishTask(ctx, made.id);
        await ctx.goto(`/tasks/${made.id}`);
        const dialog = await addMarkerLauncher(ctx, { marker: 'opened-by-e2e-single', name: `Unica ${tag}` });

        await launcherRow(dialog, `Unica ${tag}`).waitFor({ timeout: 10000 });
        ctx.assert(await dialog.locator('select[name="project"]').count() === 0,
          'una tarea de un solo proyecto muestra el selector de proyecto');
        await shot(ctx, '03-dialog-single-project-no-selector.png', dialog);

        const worktree = await containerOf(ctx, null);
        await launcherRow(dialog, `Unica ${tag}`).getByRole('button', { name: 'Abrir', exact: true }).click();
        await dialog.waitFor({ state: 'detached', timeout: 10000 });
        const written = await waitForFile(path.join(worktree, 'opened-by-e2e-single'));
        ctx.assert(written === 'ok', `el marcador de la tarea de un proyecto tiene contenido inesperado: "${written}"`);
        await shot(ctx, '05-after-launch-single-project.png');
      }),
    },
  ],
};

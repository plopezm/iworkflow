// end2end/go/multiproject.e2e.cjs
// Multi-project tasks, the read side of odd/tasks/multiproject-prmr.md (S1 and S2; T1, T2a, T2b):
//   - Acciones lists the involved editable projects (the primary plus the task_projects entries) with their base
//     branch, and marks the primary (S1). A single-project task has no such section.
//   - The PR / MR tab has one section per editable project, titled with the project name, each holding its own panel:
//     #code-host-mr-<taskId> for the primary and #code-host-mr-<taskId>-<workspaceId> for the extra project. Each panel
//     loads by itself (hx-get, with ?workspace= for the extra one). A single-project task has exactly one panel (S2).
//   - A read-only related project never appears in either tab (S0).
//   - Creating the MR in the extra project makes it show as open in that project's panel (S2, create/read).
// Not covered here: the merged MR links in the Jira task (S3) and "Abrir con" (S4).
//
// The tasks are created through the create dialog, with the GitLab mock (end2end/gitlab_mock.cjs) as the origin of
// every repo that has one. The mock keys its merge requests by source branch only, and every project of a task shares
// the task branch, so the isolation of an MR between two panels is not asserted here (see the report of this change).
// Spanish UI (the language cookie of the harness). Screenshots go to MULTIPROJECT_SHOTS_DIR (default
// /tmp/e2e-multiproject-shots), each one with a fixed name.
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.MULTIPROJECT_SHOTS_DIR || '/tmp/e2e-multiproject-shots';
const GITLAB_URL = process.env.GITLAB_MOCK_URL || 'http://127.0.0.1:9998';
const GOOD_TOKEN = 'gl-good-token';

// The composer of the create tab: the visible form that holds the workspace select.
const CREATE = 'form:has(select[name=workspace_id]):visible';

function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

function git(dir, ...args) {
  return execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@l', ...args], { stdio: 'ignore' });
}

// Real git repo on main. With an origin, the origin is the GitLab mock and the pushes go to a local bare repository
// (the mock does not speak git over HTTP): the same arrangement as tasks_actions.e2e.cjs (registerWs, opts.origin).
// The directories live under SMOKE_TMP_DIR, which run_go.sh removes when the run ends.
function makeRepo(prefix, origin) {
  const dir = fs.mkdtempSync(path.join(TMP, `multiproject-${prefix}-`));
  git(dir, 'init', '-q', '-b', 'main');
  fs.writeFileSync(path.join(dir, 'README.md'), `multiproject ${prefix}\n`);
  git(dir, 'add', '.');
  git(dir, 'commit', '-qm', 'init');
  if (origin) {
    const bare = `${dir}-remote.git`;
    execFileSync('git', ['init', '-q', '--bare', bare], { stdio: 'ignore' });
    git(dir, 'remote', 'add', 'origin', origin);
    git(dir, 'config', `url.${bare}.pushInsteadOf`, origin);
  }
  return dir;
}

let registrations = 0;

// Registers a workspace from the Workspaces screen and waits until it is listed.
async function registerWs(ctx, prefix, origin = null) {
  registrations += 1;
  const name = `mp-${prefix}-${tag}-${registrations}`;
  const dir = makeRepo(name, origin);
  await ctx.goto('/workspaces');
  await ctx.page.getByRole('button', { name: /Nuevo workspace/ }).first().click();
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(name).first().waitFor({ timeout: 12000 });
  return { name, dir };
}

// Saves the GitLab URL and the good token, so the PR / MR tab talks to the mock.
async function saveGitlab(ctx) {
  await ctx.goto('/settings');
  await ctx.page.getByRole('tab', { name: 'Integraciones', exact: true }).click();
  await ctx.page.getByRole('tab', { name: 'GitLab' }).first().click();
  await ctx.page.getByLabel(/^URL de GitLab/).first().waitFor({ timeout: 15000 });
  await ctx.page.getByLabel(/^URL de GitLab/).first().fill(GITLAB_URL);
  await ctx.page.getByLabel(/^Token de acceso personal/).first().fill(GOOD_TOKEN);
  await ctx.page.getByRole('button', { name: 'Guardar' }).first().click();
  await sleep(1200);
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

// Saves a screenshot under MULTIPROJECT_SHOTS_DIR. A capture that fails or comes out empty fails the test.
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

// Creates a task of the primary workspace with the editable projects (Editar) and the read-only ones (Solo lectura)
// chosen in the project picker, and starts it. Returns the task id and the ids of the workspaces.
async function createTask(ctx, { key, primary, editable = [], readOnly = [] }) {
  await openBoard(ctx, primary.name);
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).waitFor({ state: 'visible', timeout: 10000 });
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${primary.name} (main)` });
  const title = `mp-${key}-${tag}`;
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

const openActionsTab = async (ctx) => {
  await ctx.page.getByRole('tab', { name: 'Acciones' }).first().click();
  await sleep(300);
};

const openMrTab = async (ctx) => {
  await ctx.page.getByRole('tab', { name: 'PR / MR' }).first().click();
};

const NO_MR = 'Esta rama aún no tiene merge/pull request.';

// The two-project task shared by the tests of this module: created and finished once, on the first test that needs it.
// Each test opens it in its own page. The workspaces it uses are registered by it, so no other module sees them.
let multiCache = null;
async function multiTask(ctx) {
  if (multiCache) return multiCache;
  await saveGitlab(ctx);
  const origin = (k) => `${GITLAB_URL}/e2e/${k}-${tag}.git`;
  const a = await registerWs(ctx, 'main', origin('main'));
  const b = await registerWs(ctx, 'extra', origin('extra'));
  const c = await registerWs(ctx, 'readonly'); // related, read only: must not appear in either tab
  const made = await createTask(ctx, { key: 'multi', primary: a, editable: [b], readOnly: [c] });
  await finishTask(ctx, made.id);
  multiCache = { id: made.id, a, b, c, idA: made.ids[a.name], idB: made.ids[b.name], idC: made.ids[c.name] };
  return multiCache;
}

// ---- tests ----
module.exports = {
  name: 'multiproject',
  tests: [
    {
      name: 'multiproject: acciones lista los dos proyectos editables con su rama base, marca el principal y oculta el de solo lectura',
      fn: async (ctx) => {
        const t = await multiTask(ctx);
        await ctx.goto(`/tasks/${t.id}`);
        await openActionsTab(ctx);
        const section = ctx.page.locator('[data-involved-projects]');
        await section.waitFor({ state: 'visible', timeout: 15000 });
        const text = (await section.innerText()).replace(/\s+/g, ' ');
        // The heading is uppercase by CSS (text-transform), so innerText reads it in capitals: compare without case.
        ctx.assert(text.toLowerCase().includes('proyectos involucrados'), `falta el título de la sección: "${text}"`);

        const rows = section.locator('.involved-project');
        ctx.assert(await rows.count() === 2, `se esperaban 2 proyectos involucrados y hay ${await rows.count()}: "${text}"`);
        const first = rows.nth(0);
        const second = rows.nth(1);
        ctx.assert((await first.locator('.involved-project-name').innerText()).trim() === t.a.name,
          'la primera fila no es el proyecto principal');
        ctx.assert(await first.locator('[data-involved-primary]').count() === 1, 'el proyecto principal no aparece marcado');
        ctx.assert((await first.locator('.involved-project-branch').innerText()).trim() === 'main',
          'el proyecto principal no muestra su rama base');
        ctx.assert((await second.locator('.involved-project-name').innerText()).trim() === t.b.name,
          'la segunda fila no es el proyecto adicional editable');
        ctx.assert(await second.locator('[data-involved-primary]').count() === 0, 'el proyecto adicional aparece marcado como principal');
        ctx.assert((await second.locator('.involved-project-branch').innerText()).trim() === 'main',
          'el proyecto adicional no muestra su rama base');
        ctx.assert(!text.includes(t.c.name), `el proyecto de solo lectura aparece en Proyectos involucrados: "${text}"`);

        await section.scrollIntoViewIfNeeded();
        await shot(ctx, '01-actions-two-projects.png');
      },
    },
    {
      name: 'multiproject: PR / MR tiene una sección por proyecto editable, cada una con su panel, cargados por separado',
      fn: async (ctx) => {
        const t = await multiTask(ctx);
        await saveGitlab(ctx);
        await ctx.goto(`/tasks/${t.id}`);
        // The requests of the merge panel, to see that each panel asks for its own project.
        const mergeUrls = [];
        ctx.page.on('request', (r) => {
          if (r.url().includes(`/tasks/${t.id}/merge`)) mergeUrls.push(r.url());
        });
        await openMrTab(ctx);

        const sections = ctx.page.locator('[data-testid="mr-projects"] [data-testid="mr-project"]');
        await sections.nth(1).waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert(await sections.count() === 2, `se esperaban 2 secciones por proyecto y hay ${await sections.count()}`);
        const headings = await sections.locator('h3').allInnerTexts();
        ctx.assert(headings[0].trim() === t.a.name && headings[1].trim() === t.b.name,
          `los títulos no nombran los dos proyectos: ${JSON.stringify(headings)}`);

        const primary = ctx.page.locator(`#code-host-mr-${t.id}`);
        const extra = ctx.page.locator(`#code-host-mr-${t.id}-${t.idB}`);
        ctx.assert(await sections.nth(0).locator(`#code-host-mr-${t.id}`).count() === 1,
          'el panel principal no está en la sección del proyecto principal');
        ctx.assert(await sections.nth(1).locator(`#code-host-mr-${t.id}-${t.idB}`).count() === 1,
          'el panel del proyecto adicional no está en su sección');

        // Each panel loads on its own: both show the state of their branch without a merge request.
        await primary.getByText(NO_MR).waitFor({ timeout: 20000 });
        await extra.getByText(NO_MR).waitFor({ timeout: 20000 });
        ctx.assert(await extra.getByRole('button', { name: 'Crear merge/pull request' }).count() > 0,
          'el panel del proyecto adicional no ofrece crear el MR');
        ctx.assert(await primary.getByRole('button', { name: 'Crear merge/pull request' }).count() > 0,
          'el panel principal no ofrece crear el MR');

        // The read-only project has no panel and no section.
        ctx.assert(await ctx.page.locator(`#code-host-mr-${t.id}-${t.idC}`).count() === 0,
          'el proyecto de solo lectura tiene panel de MR');
        ctx.assert(await ctx.page.locator('[data-testid="mr-projects"]').getByText(t.c.name).count() === 0,
          'el proyecto de solo lectura aparece en la pestaña PR / MR');

        // The extra panel asks for its own project (?workspace=); the primary asks without it.
        ctx.assert(mergeUrls.some((u) => u.includes(`workspace=${t.idB}`)),
          `ningún panel pidió su proyecto con ?workspace=: ${JSON.stringify(mergeUrls)}`);
        ctx.assert(mergeUrls.some((u) => !u.includes('workspace=')),
          `el panel principal no pidió su MR sin ?workspace=: ${JSON.stringify(mergeUrls)}`);

        await shot(ctx, '02-prmr-two-panels.png');
      },
    },
    {
      name: 'multiproject: crear el MR en el proyecto adicional lo muestra abierto en su panel',
      fn: async (ctx) => {
        const t = await multiTask(ctx);
        await saveGitlab(ctx);
        await ctx.goto(`/tasks/${t.id}`);
        await openMrTab(ctx);
        const primary = ctx.page.locator(`#code-host-mr-${t.id}`);
        const extra = ctx.page.locator(`#code-host-mr-${t.id}-${t.idB}`);
        await extra.getByText(NO_MR).waitFor({ timeout: 20000 });
        await primary.getByText(NO_MR).waitFor({ timeout: 20000 });

        await extra.getByRole('button', { name: 'Crear merge/pull request' }).click();
        await extra.getByText('abierto', { exact: true }).waitFor({ timeout: 25000 });
        ctx.assert(await extra.getByRole('button', { name: /^Mezclar/ }).count() > 0,
          'el MR abierto del proyecto adicional no ofrece Mezclar');
        // The primary panel was loaded before, and it is not refreshed here: it still offers to create its own MR.
        ctx.assert(await primary.getByRole('button', { name: 'Crear merge/pull request' }).count() > 0,
          'el panel principal dejó de ofrecer crear el MR');
        await shot(ctx, '03-prmr-extra-pr-open.png');
      },
    },
    {
      name: 'multiproject: una tarea de un solo proyecto no muestra la sección de proyectos y su PR / MR tiene un único panel',
      fn: async (ctx) => {
        await saveGitlab(ctx);
        const a = await registerWs(ctx, 'single', `${GITLAB_URL}/e2e/single-${tag}.git`);
        const made = await createTask(ctx, { key: 'single', primary: a });
        await finishTask(ctx, made.id);
        await ctx.goto(`/tasks/${made.id}`);

        await openActionsTab(ctx);
        await sleep(300);
        ctx.assert(await ctx.page.locator('[data-involved-projects]').count() === 0,
          'una tarea de un solo proyecto muestra Proyectos involucrados');
        await shot(ctx, '04-actions-single-project.png');

        await openMrTab(ctx);
        await ctx.page.locator(`#code-host-mr-${made.id}`).getByText(NO_MR).waitFor({ timeout: 20000 });
        ctx.assert(await ctx.page.locator('[data-testid="mr-project"]').count() === 0,
          'una tarea de un solo proyecto muestra secciones por proyecto');
        ctx.assert(await ctx.page.locator(`[id^="code-host-mr-${made.id}"]`).count() === 1,
          'una tarea de un solo proyecto no tiene exactamente un panel de MR');
        await shot(ctx, '05-prmr-single-panel.png');
      },
    },
  ],
};

// end2end/go/areas/jira/merge_jira_link.e2e.cjs
// Merging the merge request of a task adds it as a web link to the Jira issue linked to that task.
// Needs the GitLab mock (end2end/gitlab_mock.cjs) and the Jira mock (end2end/jira_mock.cjs, GET /__remotelinks).
// A two-project task (S3 of odd/tasks/multiproject-prmr.md) links the merged request of each project: two links, each title
// naming its project, `MR !N (namespace/project): title`.
// Screenshots go to MERGE_JIRA_SHOTS (default $SMOKE_SCREENSHOT_DIR or /tmp/merge-jira-link-shots).
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');
const { finishedTask } = require('../task_actions/tasks_actions.e2e.cjs').helpers;
const { budget } = require('../../../wait_budget.cjs');

const JIRA_URL = process.env.JIRA_MOCK_URL || 'http://127.0.0.1:9999';
const JIRA_TOKEN = 'e2e-token';
const GITLAB_URL = process.env.GITLAB_MOCK_URL || 'http://127.0.0.1:9998';
const GOOD_TOKEN = 'gl-good-token';
const tag = Date.now().toString();
const SHOTS = process.env.MERGE_JIRA_SHOTS || process.env.SMOKE_SCREENSHOT_DIR || path.join(os.tmpdir(), 'merge-jira-link-shots');

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  await ctx.page.screenshot({ path: path.join(SHOTS, `${name}.png`) });
}

async function remoteLinks() {
  return (await fetch(`${JIRA_URL}/__remotelinks`)).json();
}

async function saveGitlabSettings(ctx) {
  await ctx.goto('/settings');
  await ctx.page.getByRole('tab', { name: 'Integraciones', exact: true }).click();
  await ctx.page.getByRole('tab', { name: 'GitLab' }).first().click();
  await ctx.page.getByLabel(/^URL de GitLab/).first().fill(GITLAB_URL);
  await ctx.page.getByLabel(/^Token de acceso personal/).first().fill(GOOD_TOKEN);
  await ctx.page.getByRole('button', { name: 'Guardar' }).first().click();
  await ctx.page.waitForTimeout(1200);
}

// Fresh Jira connection: disconnecting forgets the imported issues and their task links, so ABC-1 is free to link.
async function freshJiraConnection(ctx) {
  await fetch(`${JIRA_URL}/_reset`);
  await ctx.goto('/jira');
  await ctx.page.getByText('Conexión con Jira').first().waitFor({ timeout: 10000 });
  if (await ctx.page.getByText('Editar conexión').first().count() > 0) {
    await ctx.page.getByRole('button', { name: 'Desconectar' }).first().click();
    await ctx.page.locator('button.btn-danger', { hasText: 'Desconectar' }).first().click();
    await ctx.page.getByLabel(/^URL del servidor/).first().waitFor({ timeout: 15000 });
  }
  await ctx.page.getByLabel(/^URL del servidor/).first().fill(JIRA_URL);
  await ctx.page.getByLabel(/^Token de usuario/).first().fill(JIRA_TOKEN);
  await ctx.page.getByRole('button', { name: /Conectar|Comprobando/ }).first().click();
  await ctx.page.getByText('Editar conexión').first().waitFor({ timeout: 15000 });
  await ctx.page.getByRole('button', { name: /Sincronizar/ }).first().click();
  await ctx.page.getByRole('button', { name: /^Carriles$/ }).first().click();
  await ctx.page.getByText('ABC-1').first().waitFor({ timeout: 15000 });
  await ctx.page.waitForTimeout(1200);
}

// The links of the issue sit in a collapsed <details> (the compact task panel): opens it, once, and returns its locator.
async function openJiraLinks(ctx) {
  const linkList = ctx.page.getByTestId('jira-links').first();
  await linkList.waitFor({ timeout: 15000 });
  if (!(await linkList.evaluate((el) => el.open))) await linkList.locator('summary').click();
  return linkList;
}

async function linkIssue(ctx, key) {
  await ctx.page.getByRole('tab', { name: 'Jira', exact: true }).first().click();
  const panel = ctx.page.locator('div[id$="-jira"]').first();
  await panel.getByLabel('Clave del issue').waitFor({ timeout: 15000 });
  await panel.getByLabel('Clave del issue').fill(key);
  await panel.getByRole('button', { name: 'Vincular', exact: true }).click();
  await panel.getByRole('link', { name: key, exact: true }).first().waitFor({ timeout: 15000 });
}

async function createAndMerge(ctx) {
  await ctx.page.getByRole('tab', { name: 'PR / MR' }).first().click();
  await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().click();
  await ctx.page.getByTestId('mr-phase').first().waitFor({ timeout: 25000 });
  await ctx.page.getByRole('button', { name: /^Mezclar/ }).first().click();
  const confirm = ctx.page.locator('button.btn-primary', { hasText: /^Mezclar$/ }).first();
  await confirm.waitFor({ timeout: 8000 });
  await confirm.click();
  await ctx.page.getByTestId('mr-merged').waitFor({ timeout: 25000 });
}

// ---- two-project task ----
// The creation of a two-project task goes through the create dialog, as in multiproject.e2e.cjs (its helpers are not
// exported, so the ones needed here are repeated): the primary workspace plus one editable project, started and finished.
const CREATE = 'form:has(select[name=workspace_id]):visible';
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || os.tmpdir();
let registrations = 0;

function git(dir, ...args) {
  return execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@l', ...args], { stdio: 'ignore' });
}

// A real repo on main whose origin is the GitLab mock. The pushes go to a local bare repository, because the mock does
// not speak git over HTTP.
function makeRepo(prefix, origin) {
  const dir = fs.mkdtempSync(path.join(TMP, `merge-jira-${prefix}-`));
  git(dir, 'init', '-q', '-b', 'main');
  fs.writeFileSync(path.join(dir, 'README.md'), `merge jira ${prefix}\n`);
  git(dir, 'add', '.');
  git(dir, 'commit', '-qm', 'init');
  const bare = `${dir}-remote.git`;
  execFileSync('git', ['init', '-q', '--bare', bare], { stdio: 'ignore' });
  git(dir, 'remote', 'add', 'origin', origin);
  git(dir, 'config', `url.${bare}.pushInsteadOf`, origin);
  return dir;
}

// Registers a workspace from the Workspaces screen and waits until it is listed.
async function registerWs(ctx, prefix, origin) {
  registrations += 1;
  const name = `mj-${prefix}-${tag}-${registrations}`;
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

// Opens the board of a workspace from the sidebar.
async function openBoard(ctx, name) {
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await new Promise((r) => setTimeout(r, 300));
}

// The id of a workspace, read from its option in the create select (the value is the workspace id).
async function workspaceId(ctx, name) {
  return ctx.page.locator(`${CREATE} select[name=workspace_id] option`).evaluateAll(
    (options, label) => options.find((option) => option.textContent === label)?.value ?? '',
    `${name} (main)`,
  );
}

// Starts a task of the primary workspace with one editable project. Returns the task id and the workspace ids.
async function createTwoProjectTask(ctx, primary, extra, key) {
  await openBoard(ctx, primary.name);
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).waitFor({ state: 'visible', timeout: 10000 });
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${primary.name} (main)` });
  const title = `mj-${key}-${tag}`;
  await ctx.page.locator(`${CREATE} input[name=title]`).fill(title);
  await ctx.page.locator(`${CREATE} textarea[name=prompt]`).fill(title);
  const ids = { primary: await workspaceId(ctx, primary.name), extra: await workspaceId(ctx, extra.name) };

  await ctx.page.locator(`${CREATE} [data-related-open]`).click();
  await ctx.page.locator(`${CREATE} [data-modal]:visible`).waitFor({ state: 'visible', timeout: 5000 });
  await ctx.page.locator(`${CREATE} input[name="project_id"][value="${ids.extra}"]`).check();
  await ctx.page.locator(`${CREATE} [data-modal]:visible`).getByRole('button', { name: 'Hecho' }).click();
  await ctx.page.locator(`${CREATE} [data-modal]:visible`).waitFor({ state: 'hidden', timeout: 5000 });

  await ctx.page.locator(`${CREATE} input[name=start_now]`).check();
  await ctx.page.locator(`${CREATE} button[type=submit]`, { hasText: 'Crear tarea' }).click();
  await ctx.page.locator(CREATE).waitFor({ state: 'detached', timeout: 15000 });

  const link = ctx.page.locator('a[href*="/tasks/"]', { hasText: title }).first();
  await link.waitFor({ state: 'attached', timeout: 20000 });
  const href = await link.getAttribute('href');
  const id = (href.match(/\/tasks\/([0-9a-f-]{36})/) || [])[1];
  if (!id) throw new Error(`no se obtuvo el id de la tarea "${title}" (href ${href})`);
  return { id, ids };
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

// Creates the merge request of one project panel and merges it from that panel.
async function createAndMergeIn(ctx, panel) {
  await ctx.page.getByRole('tab', { name: 'PR / MR' }).first().click();
  await panel.getByRole('button', { name: 'Crear merge/pull request' }).first().click();
  await panel.getByTestId('mr-phase').first().waitFor({ timeout: 25000 });
  await panel.getByRole('button', { name: /^Mezclar/ }).first().click();
  const confirm = ctx.page.locator('button.btn-primary', { hasText: /^Mezclar$/ }).first();
  await confirm.waitFor({ timeout: 8000 });
  await confirm.click();
  await panel.getByTestId('mr-merged').waitFor({ timeout: 25000 });
}

module.exports = {
  name: 'merge_jira_link',
  tests: [
    {
      name: 'merge_task_merge_request: mezclar enlaza el MR en el issue de Jira de la tarea',
      fn: async (ctx) => {
        await saveGitlabSettings(ctx);
        await freshJiraConnection(ctx);
        await finishedTask(ctx, 'mr-jira', { origin: `${GITLAB_URL}/e2e/mr-jira-${tag}.git` });
        await linkIssue(ctx, 'ABC-1');
        ctx.assert((await remoteLinks()).length === 0, 'no debe haber enlaces antes de mezclar');
        await createAndMerge(ctx);
        await shot(ctx, '01-mr-mezclado');

        // The link is written by a goroutine after the merge answers (code_hosting notifyMerged): it is polled until a
        // deadline under the wait floor, not for a fixed count of rounds, which a loaded machine can run out of.
        let links = [];
        const linkDeadline = Date.now() + budget(5000);
        while (links.length === 0 && Date.now() < linkDeadline) {
          await new Promise((r) => setTimeout(r, 250));
          links = await remoteLinks();
        }
        ctx.assert(links.length === 1, `se esperaba 1 enlace en Jira, hay ${links.length}`);
        ctx.assert(links[0].issueKey === 'ABC-1', `enlace en el issue equivocado: ${links[0].issueKey}`);
        ctx.assert(/^MR !\d+/.test(links[0].title), `título inesperado: "${links[0].title}"`);
        ctx.assert(/\/mr\/\d+$/.test(links[0].url), `URL inesperada: "${links[0].url}"`);
        // The Jira tab lists the link; open its section to read it.
        await ctx.page.getByRole('tab', { name: 'Jira', exact: true }).first().click();
        const linkList = await openJiraLinks(ctx);
        const anchor = linkList.getByRole('link', { name: /^MR !\d+/ }).first();
        ctx.assert(await anchor.getAttribute('href') === links[0].url, 'el enlace de la pestaña Jira no apunta al MR');
        await shot(ctx, '02-pestana-jira-con-enlace-al-mr');
      },
    },
    {
      name: 'merge_task_merge_request: una tarea sin issue de Jira se mezcla sin enlazar nada',
      fn: async (ctx) => {
        await saveGitlabSettings(ctx);
        await freshJiraConnection(ctx);
        await finishedTask(ctx, 'mr-nojira', { origin: `${GITLAB_URL}/e2e/mr-nojira-${tag}.git` });
        await createAndMerge(ctx);
        await new Promise((r) => setTimeout(r, 1500));
        ctx.assert((await remoteLinks()).length === 0, 'una tarea sin issue no debe crear enlaces');
      },
    },
    {
      name: 'merge_task_merge_request: una tarea de dos proyectos enlaza el MR de cada proyecto, con su proyecto en el título',
      fn: async (ctx) => {
        await saveGitlabSettings(ctx);
        await freshJiraConnection(ctx);
        const origin = (k) => `${GITLAB_URL}/e2e/${k}-${tag}.git`;
        const primary = await registerWs(ctx, 'main', origin('mj-main'));
        const extra = await registerWs(ctx, 'extra', origin('mj-extra'));
        const made = await createTwoProjectTask(ctx, primary, extra, 'jira');
        await finishTask(ctx, made.id);
        await linkIssue(ctx, 'ABC-1');
        ctx.assert((await remoteLinks()).length === 0, 'no debe haber enlaces antes de mezclar');

        // Each panel merges its own request; both requests share the name of the task branch, one per project.
        const projects = [
          { panel: ctx.page.locator(`#code-host-mr-${made.id}`), project: `e2e/mj-main-${tag}` },
          { panel: ctx.page.locator(`#code-host-mr-${made.id}-${made.ids.extra}`), project: `e2e/mj-extra-${tag}` },
        ];
        for (const { panel } of projects) await createAndMergeIn(ctx, panel);
        await shot(ctx, '03-dos-proyectos-mezclados');

        let links = [];
        for (let i = 0; i < 40 && links.length < 2; i += 1) {
          await new Promise((r) => setTimeout(r, 250));
          links = await remoteLinks();
        }
        const titles = JSON.stringify(links.map((l) => l.title));
        ctx.assert(links.length === 2, `se esperaban 2 enlaces en Jira, hay ${links.length}: ${titles}`);
        ctx.assert(links.every((l) => l.issueKey === 'ABC-1'), `enlaces en un issue equivocado: ${JSON.stringify(links)}`);
        ctx.assert(links[0].url !== links[1].url, 'los dos MR deben tener URL distintas');
        for (const { project } of projects) {
          const named = links.filter((l) => /^MR !\d+ \(/.test(l.title) && l.title.includes(`(${project})`));
          ctx.assert(named.length === 1, `se esperaba un enlace titulado con el proyecto ${project}: ${titles}`);
        }

        // The Jira tab lists both links, each with the title that names its project.
        await ctx.page.getByRole('tab', { name: 'Jira', exact: true }).first().click();
        const linkList = await openJiraLinks(ctx);
        await linkList.getByRole('link', { name: /^MR !\d+ \(/ }).nth(1).waitFor({ timeout: 15000 });
        ctx.assert(await linkList.getByRole('link', { name: /^MR !\d+ \(/ }).count() === 2,
          'la pestaña Jira debe listar los dos MR con su proyecto');
        await shot(ctx, '04-jira-dos-enlaces');
      },
    },
  ],
};

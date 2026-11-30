// end2end/go/merge_jira_link.e2e.cjs
// Merging the merge request of a task adds it as a web link to the Jira issue linked to that task.
// Needs the GitLab mock (end2end/gitlab_mock.cjs) and the Jira mock (end2end/jira_mock.cjs, GET /__remotelinks).
// Screenshots go to MERGE_JIRA_SHOTS (default $SMOKE_SCREENSHOT_DIR or /tmp/merge-jira-link-shots).
const fs = require('fs');
const os = require('os');
const path = require('path');
const { finishedTask } = require('./tasks_actions.e2e.cjs').helpers;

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
  await ctx.page.getByText('abierto', { exact: true }).first().waitFor({ timeout: 25000 });
  await ctx.page.getByRole('button', { name: /^Mezclar/ }).first().click();
  const confirm = ctx.page.locator('button.btn-primary', { hasText: /^Mezclar$/ }).first();
  await confirm.waitFor({ timeout: 8000 });
  await confirm.click();
  await ctx.page.getByTestId('mr-merged').waitFor({ timeout: 25000 });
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

        let links = [];
        for (let i = 0; i < 20 && links.length === 0; i += 1) {
          await new Promise((r) => setTimeout(r, 250));
          links = await remoteLinks();
        }
        ctx.assert(links.length === 1, `se esperaba 1 enlace en Jira, hay ${links.length}`);
        ctx.assert(links[0].issueKey === 'ABC-1', `enlace en el issue equivocado: ${links[0].issueKey}`);
        ctx.assert(/^MR !\d+/.test(links[0].title), `título inesperado: "${links[0].title}"`);
        ctx.assert(/\/mr\/\d+$/.test(links[0].url), `URL inesperada: "${links[0].url}"`);
        // The Jira tab lists the link; reload the panel so it reads the issue again.
        await ctx.page.getByRole('tab', { name: 'Jira', exact: true }).first().click();
        const linkList = ctx.page.getByTestId('jira-links').first();
        await linkList.waitFor({ timeout: 15000 });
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
  ],
};

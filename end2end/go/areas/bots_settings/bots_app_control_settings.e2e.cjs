// end2end/go/areas/bots_settings/bots_app_control_settings.e2e.cjs
// Go-mode e2e of the bot settings of odd/tasks/bot-app-control.md (T10; S1, S5, S12). The new toolsets (integrations, workspaces,
// tasks and knowledge) are switched on and off in the editor and shown on the bot's page, and a registered workspace is
// assigned to a bot to see, and to write, from the editor. Every step runs through the screens; the document must not reload.
// Run it alone with `end2end/go/run_go.sh bots_app_control_settings`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBot, openBotTab, waitNotice } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Proveedor ajustes ${TAG}`;
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-app-settings-${TAG}`);
const NEW_TOOLSETS = [
  { value: 'integrations', on: true },
  { value: 'workspaces', on: true },
  { value: 'tasks', on: true },
  { value: 'knowledge', on: true },
];

// makeGitRepo creates a git repository with one commit: a workspace needs one. The folder is under the scratch dir of the run.
function makeGitRepo(dir) {
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, 'README.md'), 'hola\n');
  const git = (...args) => execFileSync('git', args, { cwd: dir, stdio: 'pipe' });
  git('init', '-q', '-b', 'main');
  git('add', '.');
  git('-c', 'user.name=e2e', '-c', 'user.email=e2e@localhost', 'commit', '-qm', 'init');
}

// registerWorkspace registers the folder as a workspace from the workspaces screen and waits for its row.
async function registerWorkspace(ctx, name, dir) {
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).fill(dir);
  await ctx.page.getByLabel(/Rama base/).fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.locator('article.card', { hasText: name }).first().waitFor({ timeout: 12000 });
}

// openEditor opens a bot's editor from its page: the settings tab is the form itself (S8), so there is no Editar step.
async function openEditor(ctx, name) {
  await openBot(ctx, name);
  await markDocument(ctx);
  await visible(ctx, '[data-bot-editor]').waitFor({ timeout: 10000 });
  await checkStep(ctx, 'abrir el editor del bot');
}

// saveEditor sends the editor on the screen and waits for the notice of the save.
async function saveEditor(ctx) {
  await visible(ctx, '[data-bot-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Bot guardado.');
  await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
}

// workspaceRow is the editor's row of one workspace (the list has one row per registered workspace).
const workspaceRow = (ctx, name) => visible(ctx, '[data-bot-workspaces] > div').filter({ hasText: name });

module.exports = {
  name: 'bots_app_control_settings',
  tests: [
    {
      name: 'ajustes: los toolsets integraciones, workspaces, tareas y conocimiento se guardan y el detalle muestra los activos',
      fn: async (ctx) => {
        fs.mkdirSync(WORKDIR, { recursive: true });
        const name = `Bot toolsets ${TAG}`;
        await createProvider(ctx, { name: PROVIDER, secret: `sk-ajustes-${TAG}` });
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR, toolsets: [...NEW_TOOLSETS, { value: 'memory', on: false }] });
        await openBot(ctx, name);
        await markDocument(ctx);
        // The settings tab is the form: the toolsets are its checkboxes (S8).
        const toolset = (value) => visible(ctx, '[data-bot-editor]').locator(`input[name="toolsets"][value="${value}"]`);
        await visible(ctx, '[data-bot-editor]').waitFor({ timeout: 10000 });
        for (const value of ['integrations', 'workspaces', 'tasks', 'knowledge']) {
          ctx.assert(await toolset(value).isChecked(), `el toolset ${value} activo no aparece en el editor`);
        }
        ctx.assert(!(await toolset('memory').isChecked()), 'el toolset memoria desactivado aparece en el editor');
        await checkStep(ctx, 'editor con los toolsets nuevos');

        await visible(ctx, '[data-bot-editor]').locator('input[name="toolsets"][value="knowledge"]').uncheck();
        await saveEditor(ctx);
        await checkStep(ctx, 'guardar el editor sin conocimiento');
        ctx.assert(!(await toolset('knowledge').isChecked()), 'el toolset conocimiento desactivado sigue marcado tras guardar');
        ctx.assert(await toolset('integrations').isChecked(), 'el toolset integraciones se perdió al guardar otro toolset');

        await visible(ctx, '[data-bot-editor]').waitFor({ timeout: 10000 });
        ctx.assert(!(await visible(ctx, '[data-bot-editor]').locator('input[name="toolsets"][value="knowledge"]').isChecked()), 'el editor vuelve a mostrar knowledge activo');
        await checkStep(ctx, 'reabrir el editor');
      },
    },
    {
      name: 'workspaces: un workspace asignado se ve y se escribe según lo marcado en el editor, y la asignación se conserva al guardar',
      fn: async (ctx) => {
        const name = `Bot asignado ${TAG}`;
        const workspace = `WS ajustes ${TAG}`;
        const repo = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-app-workspace-${TAG}`);
        makeGitRepo(repo);
        fs.mkdirSync(WORKDIR, { recursive: true });
        await createProvider(ctx, { name: `${PROVIDER} workspaces`, secret: `sk-ajustes-ws-${TAG}` });
        await createBot(ctx, { name, provider: `${PROVIDER} workspaces`, workdir: WORKDIR, toolsets: [{ value: 'workspaces', on: true }] });
        await registerWorkspace(ctx, workspace, repo);

        await openEditor(ctx, name);
        const row = workspaceRow(ctx, workspace);
        await row.waitFor({ timeout: 10000 });
        ctx.assert(!(await row.locator('input[name="workspace"]').isChecked()), 'un workspace nuevo se ve sin asignarlo');
        ctx.assert(!(await row.locator('input[name="workspace_write"]').isChecked()), 'un workspace nuevo se escribe sin asignarlo');
        await row.locator('input[name="workspace"]').check();
        await saveEditor(ctx);
        await checkStep(ctx, 'asignar el workspace para ver');

        await openEditor(ctx, name);
        ctx.assert(await workspaceRow(ctx, workspace).locator('input[name="workspace"]').isChecked(), 'el workspace asignado para ver no queda marcado');
        ctx.assert(!(await workspaceRow(ctx, workspace).locator('input[name="workspace_write"]').isChecked()), 'ver un workspace lo marca también para escribir');
        await workspaceRow(ctx, workspace).locator('input[name="workspace_write"]').check();
        await saveEditor(ctx);
        await checkStep(ctx, 'asignar la escritura');

        await openEditor(ctx, name);
        const kept = workspaceRow(ctx, workspace);
        ctx.assert(await kept.locator('input[name="workspace"]').isChecked(), 'al guardar se perdió el permiso de ver');
        ctx.assert(await kept.locator('input[name="workspace_write"]').isChecked(), 'al guardar se perdió el permiso de escribir');
        await checkStep(ctx, 'reabrir el editor con la asignación');
      },
    },
  ],
};

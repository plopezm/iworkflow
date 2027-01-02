// end2end/go/areas/jira/project_picker_flows.e2e.cjs
// The shared project picker ("Añadir proyectos") on the three pages that use it, with real git repos (the fake agent
// is never started: every task here stays in the backlog):
//   1. create: an editable project's base branch select loads in the background. Its branches request is held with
//      page.route, so the loading line ("Cargando ramas…") and the usable rest of the form are seen before the select.
//   2. create: the @ completion offers the files of a project chosen as editable, and not before the choice.
//   3. edit: a backlog task shows its stored editable project with its base branch; a change to the picker is saved and
//      persists after a reload.
//   4. jira convert: the picker of /jira/<KEY>/convert saves an editable project with its base branch in the new task.
// Spanish UI (the harness language cookie). Each test registers its own repos, so the tests do not see each other.
// Screenshots go to SMOKE_SCREENSHOT_DIR (set by run_go.sh) under picker-0N-*.png names.
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');
const H = require('../../_task_creation_helpers.cjs');

const { CREATE, projectBranch } = H;

const JIRA_URL = process.env.JIRA_MOCK_URL || 'http://127.0.0.1:9999';
const JIRA_TOKEN = 'e2e-token';
// The form of the task edit page (it has no workspace select; the picker is its only marker here).
const EDIT = 'form:has([data-related-open]):visible';
// The branches request of one editable project: the server names its slot "project" (ProjectSlot).
const PROJECT_BRANCHES = /\/board\/tasks\/branches\?.*slot=project/;
const LOADING_BRANCHES = 'Cargando ramas…';
// The picker's loading line: the placeholder the slot of an editable row holds until its select arrives (the server's
// shared.Loading, a direct child of the slot). The select has a second "Cargando ramas…" line of its own, shown while the
// remotes are read in the background (.branch-slot.htmx-request, see branch_remote_loading.e2e.cjs). That one is not the
// picker's placeholder, so it is not matched here: it would show again whenever that background read is in flight.
const placeholderLine = (ctx, id) => H.chosenRow(ctx, id).locator('[data-project-branch-slot] > p');

const UUID = /\/tasks\/([0-9a-f-]{36})/;

// Commits one file in a repo, so the file is tracked and the @ completion can list it.
function commitFile(dir, name, content) {
  fs.writeFileSync(path.join(dir, name), content);
  const git = (...args) => execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@l', ...args], { stdio: 'ignore' });
  git('add', '.');
  git('commit', '-qm', `add ${name}`);
}

// The edit page: the chosen row of a project, its base branch select, and the picker's own button.
const editRow = (ctx, id) => ctx.page.locator(`${EDIT} [data-chosen-projects] [data-chosen-row][data-workspace-id="${id}"]`);
const editBranch = (ctx, id) => ctx.page.locator(`${EDIT} select[name="project_base_branch_${id}"]`);

// Opens the edit page of a task and waits for its heading.
async function openEditPage(ctx, id) {
  await ctx.goto(`/tasks/${id}/edit`);
  await ctx.page.getByRole('heading', { name: 'Editar tarea' }).waitFor({ timeout: 15000 });
}

// Clicks Sincronizar and checks that the sync request reached the server. A click can be lost while the connection's answer
// replaces the board under the pointer (the request never leaves the page); the sync is idempotent, so the click is sent
// once more, and a second miss fails the test instead of waiting for issues that were never imported.
async function syncIssues(ctx) {
  for (let attempt = 1; attempt <= 2; attempt += 1) {
    const sent = ctx.page.waitForResponse((r) => new URL(r.url()).pathname === '/jira/sync' && r.request().method() === 'POST', { timeout: 5000 })
      .then(() => true, () => false);
    await ctx.page.getByRole('button', { name: /Sincronizar/ }).first().click();
    if (await sent) return;
  }
  throw new Error('la sincronización de Jira no llegó al servidor tras dos clics en Sincronizar');
}

// Signs in the Jira mock with a fresh connection, then syncs the issues. The suites run one after another on the same
// server, and the local state of the issues outlives the mock: an issue an earlier suite converted (ABC-1 in
// merge_jira_link) stays converted, and a second conversion is refused ("ya se convirtió"). Disconnecting forgets the
// imported issues and their task links (merge_jira_link.e2e.cjs freshJiraConnection does the same), so ABC-1 is free.
async function connectAndSync(ctx) {
  try { await fetch(`${JIRA_URL}/_reset`); } catch (e) { /* the mock may be down: the connection below reports it */ }
  await ctx.goto('/jira');
  await ctx.page.getByText('Conexión con Jira').first().waitFor({ timeout: 10000 });
  if ((await ctx.page.getByText('Editar conexión').first().count()) > 0) {
    await ctx.page.getByRole('button', { name: 'Desconectar' }).first().click();
    await ctx.page.locator('button.btn-danger', { hasText: 'Desconectar' }).first().click();
    await ctx.page.getByLabel(/^URL del servidor/).first().waitFor({ timeout: 15000 });
  }
  await ctx.page.getByLabel(/^URL del servidor/).first().fill(JIRA_URL);
  await ctx.page.getByLabel(/^Token de usuario/).first().fill(JIRA_TOKEN);
  await ctx.page.getByRole('button', { name: /Conectar|Comprobando/ }).first().click();
  await ctx.page.getByText('Editar conexión').first().waitFor({ timeout: 15000 });
  await syncIssues(ctx);
  await ctx.page.getByRole('button', { name: /^Carriles$/ }).first().click();
  await ctx.page.getByText('Mis tareas').first().waitFor({ timeout: 15000 });
  await ctx.page.getByText('ABC-1').first().waitFor({ timeout: 15000 });
  await H.sleep(1200);
}

// Selects a workspace in the Workspace select of the Jira conversion form, once its options have loaded.
async function chooseConvertWorkspace(ctx, label) {
  const select = ctx.page.getByLabel('Workspace', { exact: true });
  await select.waitFor({ timeout: 15000 });
  const end = Date.now() + 15000;
  while (Date.now() < end) {
    const has = await select.evaluate((el, text) => Array.from(el.options).some((o) => o.textContent.trim() === text), label);
    if (has) break;
    await H.sleep(200);
  }
  await select.selectOption({ label });
}

module.exports = {
  name: 'project_picker_flows',
  tests: [
    {
      name: 'create: un proyecto Editar muestra "Cargando ramas…" hasta que llega su select de rama base',
      fn: async (ctx) => {
        const primary = await H.registerRepo(ctx, 'pk-loading-main');
        const extra = await H.registerRepo(ctx, 'pk-loading-develop', { develop: true });
        await H.openCreate(ctx, primary);
        const idExtra = await H.workspaceId(ctx, extra.name);
        ctx.assert(idExtra, 'el proyecto adicional no aparece en el select de la nueva tarea');

        // Hold the branches request of the editable project until the test releases it.
        let release;
        const gate = new Promise((resolve) => { release = resolve; });
        await ctx.page.route(PROJECT_BRANCHES, async (route) => {
          await gate;
          await route.continue();
        });
        try {
          await H.openPicker(ctx);
          await H.chooseMode(ctx, idExtra, 'edit');
          await H.closePicker(ctx);

          const line = placeholderLine(ctx, idExtra);
          await line.waitFor({ state: 'visible', timeout: 10000 });
          ctx.assert((await line.innerText()).includes(LOADING_BRANCHES), 'la línea de carga del picker debe decir "Cargando ramas…"');
          ctx.assert(await projectBranch(ctx, idExtra).count() === 0, 'el select de rama aparece antes de que llegue la respuesta');

          // The rest of the form is usable while the branches load.
          await H.fillCreate(ctx, `pk-loading-${H.tag}`, `pk loading ${H.tag}`, false);
          ctx.assert(await ctx.page.locator(`${CREATE} input[name=title]`).inputValue() === `pk-loading-${H.tag}`,
            'el título no admite texto mientras cargan las ramas');
          ctx.assert(await ctx.page.locator(`${CREATE} textarea[name=prompt]`).isEditable(), 'el prompt no es editable mientras cargan las ramas');

          await H.revealBlock(ctx, H.chosenRow(ctx, idExtra));
          await H.shot(ctx, 'picker-01-create-loading.png');

          release();
          // The loaded select replaces the request's slot content; the loading line stays in the DOM, hidden (see
          // tasks_edit.e2e.cjs edit_lazy), so the wait is for it to stop being visible.
          await projectBranch(ctx, idExtra).waitFor({ state: 'visible', timeout: 15000 });
          await placeholderLine(ctx, idExtra).waitFor({ state: 'hidden', timeout: 15000 });
          ctx.assert(!(await placeholderLine(ctx, idExtra).isVisible()), 'la línea de carga sigue visible tras cargar las ramas');
          const options = await projectBranch(ctx, idExtra).locator('option').allTextContents();
          ctx.assert(options.some((o) => o.includes('develop')), `la rama develop no está entre las opciones: ${options.join(', ')}`);
          await H.revealBlock(ctx, H.chosenRow(ctx, idExtra));
          await H.shot(ctx, 'picker-02-create-loaded.png');
        } finally {
          release();
          await ctx.page.unroute(PROJECT_BRANCHES).catch(() => {});
        }
      },
    },
    {
      name: 'create: el @ ofrece los ficheros del proyecto elegido como Editar, y no antes de elegirlo',
      fn: async (ctx) => {
        const primary = await H.registerRepo(ctx, 'pk-at-main');
        const extra = await H.registerRepo(ctx, 'pk-at-extra');
        // A file that exists only in the second repo: its name is the prefix the user types.
        const file = `README-picker-${H.tag}.md`;
        commitFile(extra.dir, file, 'solo en el proyecto adicional\n');

        await H.openCreate(ctx, primary);
        const idExtra = await H.workspaceId(ctx, extra.name);
        ctx.assert(idExtra, 'el proyecto adicional no aparece en el select de la nueva tarea');
        const prompt = ctx.page.locator(`${CREATE} textarea[name=prompt]`);
        const items = ctx.page.locator(`${CREATE} [data-composer-item]:visible`);
        const typeAt = async (text) => {
          await prompt.fill('');
          await prompt.pressSequentially(text);
          await H.sleep(800);
          return { count: await items.count(), refs: await items.allTextContents() };
        };

        const before = await typeAt('@README-picker');
        ctx.assert(!before.refs.some((t) => t.includes(file)),
          `antes de elegir el proyecto el @ ya ofrece su fichero: ${before.refs.join(' | ')}`);

        await H.openPicker(ctx);
        await H.chooseMode(ctx, idExtra, 'edit');
        await H.closePicker(ctx);

        const after = await typeAt('@README-picker');
        ctx.assert(after.refs.some((t) => t.includes(file)),
          `el @ no ofrece el fichero del proyecto Editar: antes ${before.count} ítems, después ${after.count}: ${after.refs.join(' | ')}`);
        ctx.assert(after.count > before.count,
          `el @ debe ofrecer más ítems tras elegir el proyecto (${before.count} -> ${after.count})`);
      },
    },
    {
      name: 'edit: la tarea muestra su proyecto Editar con la rama guardada, y el cambio se guarda y persiste',
      fn: async (ctx) => {
        const primary = await H.registerRepo(ctx, 'pk-edit-main');
        const extra = await H.registerRepo(ctx, 'pk-edit-develop', { develop: true });
        await H.openCreate(ctx, primary);
        const idExtra = await H.workspaceId(ctx, extra.name);
        ctx.assert(idExtra, 'el proyecto adicional no aparece en el select de la nueva tarea');

        const title = `pk-edit-${H.tag}`;
        await H.fillCreate(ctx, title, `pk edit ${H.tag}`, false);
        await H.openPicker(ctx);
        await H.chooseMode(ctx, idExtra, 'edit');
        await H.closePicker(ctx);
        await H.pickBranch(ctx, idExtra, 'develop');
        ctx.assert((await H.projectBranch(ctx, idExtra).inputValue()) === 'develop', 'la rama del adicional no quedó en develop antes de crear');
        await H.submitCreate(ctx);
        const id = await H.taskIdByTitle(ctx, title);

        // Stored state: the project is a chosen row in Editar, its branch select keeps develop.
        await openEditPage(ctx, id);
        const row = editRow(ctx, idExtra);
        await row.waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert((await row.getAttribute('data-mode')) === 'edit', `el proyecto guardado no aparece como Editar: ${await row.getAttribute('data-mode')}`);
        ctx.assert((await row.locator('[data-mode-badge]').innerText()).trim() === 'Editar', 'la insignia de la fila no dice Editar');
        await editBranch(ctx, idExtra).waitFor({ state: 'visible', timeout: 15000 });
        await H.waitFor(async () => (await editBranch(ctx, idExtra).inputValue()) === 'develop', 'rama develop preseleccionada en la edición');
        await H.revealBlock(ctx, row);
        await H.shot(ctx, 'picker-03-edit-stored.png');

        // Change: the editable project becomes Solo lectura. The dialog's segment is clicked as a user does.
        await ctx.page.locator(`${EDIT} [data-related-open]`).click();
        const dialog = ctx.page.locator(`${EDIT} [data-modal]:visible`);
        await dialog.waitFor({ state: 'visible', timeout: 5000 });
        await ctx.page.locator(`${EDIT} [data-related-row][data-workspace-id="${idExtra}"] label:has(input[data-project-mode="read"])`).click();
        await dialog.getByRole('button', { name: 'Hecho' }).click();
        await dialog.waitFor({ state: 'hidden', timeout: 5000 });
        await H.waitFor(async () => (await row.getAttribute('data-mode')) === 'read', 'la fila pasa a Solo lectura antes de guardar');
        ctx.assert(await editBranch(ctx, idExtra).count() === 0, 'una fila de Solo lectura conserva su select de rama');

        await ctx.page.getByRole('button', { name: 'Guardar cambios' }).click();
        await ctx.page.getByRole('heading', { name: 'Editar tarea' }).waitFor({ state: 'detached', timeout: 15000 });

        // Reopened: the saved mode is the one shown, and no editable branch is left.
        await openEditPage(ctx, id);
        const saved = editRow(ctx, idExtra);
        await saved.waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert((await saved.getAttribute('data-mode')) === 'read',
          `el cambio no persiste: el proyecto vuelve a ser ${await saved.getAttribute('data-mode')}`);
        ctx.assert(await editBranch(ctx, idExtra).count() === 0, 'tras guardar en Solo lectura sigue habiendo select de rama');
      },
    },
    {
      name: 'jira convert: el proyecto Editar elegido con su rama se guarda en la tarea creada',
      fn: async (ctx) => {
        await connectAndSync(ctx);
        const primary = await H.registerRepo(ctx, 'pk-jira-main');
        const extra = await H.registerRepo(ctx, 'pk-jira-develop', { develop: true });

        await ctx.goto('/jira/ABC-1/convert');
        await ctx.page.getByText(/Convertir ABC-1 en tarea de iworkflow/).first().waitFor({ timeout: 15000 });
        await chooseConvertWorkspace(ctx, `${primary.name} (main)`);
        const idExtra = await H.workspaceId(ctx, extra.name);
        ctx.assert(idExtra, 'el proyecto adicional no aparece en el select de workspace de la conversión');

        await H.openPicker(ctx);
        await H.chooseMode(ctx, idExtra, 'edit');
        await H.closePicker(ctx);
        ctx.assert((await H.chosenRow(ctx, idExtra).getAttribute('data-mode')) === 'edit', 'el proyecto no queda elegido como Editar en la conversión');
        await H.pickBranch(ctx, idExtra, 'develop');
        ctx.assert((await H.projectBranch(ctx, idExtra).inputValue()) === 'develop', 'la rama del adicional no quedó en develop en la conversión');

        await ctx.page.locator(`${CREATE} textarea[name=prompt]`).fill(`pk jira ${H.tag}`);
        await H.revealBlock(ctx, H.chosenRow(ctx, idExtra));
        await H.shot(ctx, 'picker-04-jira-convert.png');

        // Submit: a clean conversion leaves the form and the board takes over (as in jira.e2e.cjs convert_issue).
        await ctx.page.locator(`${CREATE} button[type=submit]`, { hasText: 'Crear tarea' }).click();
        await ctx.page.locator('[data-dock-tab-button][data-dock-path="/"]').first().waitFor({ timeout: 15000 });
        await ctx.goto('/jira/ABC-1');
        const link = ctx.page.getByRole('link', { name: 'Ver tarea de iworkflow' }).first();
        await link.waitFor({ timeout: 15000 });
        const href = (await link.getAttribute('href')) || '';
        const match = href.match(UUID);
        ctx.assert(match, `el enlace "Ver tarea de iworkflow" no apunta a una tarea: "${href}"`);
        const id = match[1];

        // The created task keeps the editable project and its branch.
        await openEditPage(ctx, id);
        const row = editRow(ctx, idExtra);
        await row.waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert((await row.getAttribute('data-mode')) === 'edit', 'la tarea creada no guarda el proyecto como Editar');
        await editBranch(ctx, idExtra).waitFor({ state: 'visible', timeout: 15000 });
        await H.waitFor(async () => (await editBranch(ctx, idExtra).inputValue()) === 'develop', 'la tarea creada no guarda la rama develop');
      },
    },
  ],
};

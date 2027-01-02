// end2end/go/areas/workspace_organize/multi_project_tasks.e2e.cjs
// Multi-project tasks, the composer side (odd/tasks/multi-project-tasks.md, T4 and T5): the project block of the create
// dialog, the picker that adds projects (ONE "Añadir proyectos" button and a dialog with a filter), the mode each chosen
// project has (Solo lectura or Editar), the base branch of an editable project (loaded from /board/tasks/branches with
// slot=project), and the rule that a project has one mode only and is never the primary. The edit page of a backlog task
// has no such block (projects cannot change after creation). The suite runs in Spanish (the language cookie of the
// harness). Each test registers its own git repos as workspaces, so the tests do not see each other.
//
// Not covered here: the container folder and the two worktrees of a started task. That is task_creation_projects.e2e.cjs.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';

function uniqueGitRepo(prefix, branches) {
  const dir = fs.mkdtempSync(path.join(TMP, `multi-repo-${prefix}-`));
  fs.writeFileSync(path.join(dir, 'README.md'), `multi ${prefix}\n`);
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  for (const branch of branches) {
    execSync(`git -C '${dir}' branch '${branch}'`, { stdio: 'ignore' });
  }
  return dir;
}

async function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

// Each registration gets its own name and directory: the workspaces of a shared database must not collide.
let registrations = 0;

// Registers a workspace from the Workspaces screen, with the given local branches, and waits until it is listed.
async function registerWs(ctx, prefix, branches = []) {
  registrations += 1;
  const name = `${prefix}-${tag}-${registrations}`;
  const dir = uniqueGitRepo(name, branches);
  await ctx.goto('/workspaces');
  await ctx.page.getByRole('button', { name: /Nuevo workspace/ }).first().click();
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(name).first().waitFor({ timeout: 12000 });
  return { name, dir };
}

// Opens the board from the sidebar by clicking on the workspace item.
async function openBoard(ctx, name) {
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await sleep(300);
}

// The create tab: the visible form that holds the workspace select.
const CREATE = 'form:has(select[name=workspace_id]):visible';

// Opens the create tab of the board of a workspace and chooses that workspace as the primary project.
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

// The picker: its button, its dialog row of a workspace, and the two mode checkboxes of that row.
const openRelated = (ctx) => ctx.page.locator(`${CREATE} [data-related-open]`).click();
const closeRelated = (ctx) => ctx.page.locator(`${CREATE} [data-modal]:visible`).getByRole('button', { name: 'Hecho' }).click();
const pickerRow = (ctx, id) => ctx.page.locator(`${CREATE} [data-related-row][data-workspace-id="${id}"]`);
// Solo lectura is the related_project_id checkbox; Editar is the project_id checkbox.
const readBox = (ctx, id) => ctx.page.locator(`${CREATE} input[name="related_project_id"][value="${id}"]`);
const editBox = (ctx, id) => ctx.page.locator(`${CREATE} input[name="project_id"][value="${id}"]`);
// The picker rows sit inside the dialog, which is closed between steps: their state is the row's hidden attribute.
const rowHidden = (ctx, id) => pickerRow(ctx, id).evaluate((el) => el.hidden);
async function waitForRowHidden(ctx, id, hidden) {
  const end = Date.now() + 5000;
  while ((await rowHidden(ctx, id)) !== hidden) {
    if (Date.now() > end) throw new Error(`la fila ${id} no queda ${hidden ? 'oculta' : 'visible'} en el selector`);
    await sleep(100);
  }
}
// A chosen project is a row below the picker button; an editable one holds its own base branch select.
const chosenRow = (ctx, id) => ctx.page.locator(`${CREATE} [data-chosen-projects] [data-chosen-row][data-workspace-id="${id}"]`);
const projectBranch = (ctx, id) => ctx.page.locator(`${CREATE} select[name="project_base_branch_${id}"]`);

// Submits the create tab and waits until it closes.
async function submitCreate(ctx) {
  await ctx.page.locator(`${CREATE} button[type=submit]`, { hasText: 'Crear tarea' }).click();
  await ctx.page.locator(CREATE).waitFor({ state: 'detached', timeout: 10000 }).catch(() => {});
}

// Opens the edit tab of the backlog card that shows the prompt.
async function openEditFromCard(ctx, prompt) {
  const card = ctx.page.locator('[id^="board-list-"]:visible [data-stage="backlog"]', { hasText: prompt }).first();
  await card.waitFor({ timeout: 10000 });
  await card.getByRole('button', { name: 'Editar' }).click();
  await ctx.page.getByRole('heading', { name: 'Editar tarea' }).waitFor({ timeout: 15000 });
}

// ---- tests ----
module.exports = {
  name: 'multi_project_tasks',
  tests: [
    {
      name: 'multi_project: el proyecto adicional elige su rama base, y la tarea se crea con él',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b', ['develop']);
        await openCreate(ctx, a);
        const idA = await workspaceId(ctx, a.name);
        const idB = await workspaceId(ctx, b.name);
        ctx.assert(idA && idB, 'los workspaces no aparecen en el select de la nueva tarea');
        await ctx.page.locator(`${CREATE} [data-project-picker]`).waitFor({ state: 'attached', timeout: 10000 });

        // The primary workspace is the task's own project: it is not a choice of the picker.
        ctx.assert(await rowHidden(ctx, idA), 'el proyecto principal aparece en el selector de proyectos');

        // Editar on B shows its base branch select inside its row, which lists its branches and posts under its own field.
        await openRelated(ctx);
        await editBox(ctx, idB).check();
        await closeRelated(ctx);
        await projectBranch(ctx, idB).waitFor({ state: 'visible', timeout: 10000 });
        await projectBranch(ctx, idB).selectOption({ value: 'develop' });
        ctx.assert((await projectBranch(ctx, idB).inputValue()) === 'develop', 'la rama base de B no quedó elegida');
        ctx.assert((await chosenRow(ctx, idB).getAttribute('data-mode')) === 'edit', 'B no aparece como Editar');

        // B is editable, so it is not a read only project: the dialog shows Solo lectura unticked.
        await openRelated(ctx);
        ctx.assert(!(await readBox(ctx, idB).isChecked()), 'B aparece como Solo lectura siendo editable');
        await closeRelated(ctx);

        const prompt = `mp-create-${tag}`;
        await ctx.page.locator(`${CREATE} textarea[name=prompt]`).fill(prompt);
        await ctx.page.locator(`${CREATE} input[name=start_now]`).uncheck();
        await submitCreate(ctx);

        // The task exists in the backlog, and its edit page lists the stored editable project with its base branch.
        await openEditFromCard(ctx, prompt);
        const editForm = 'form:has([data-related-projects]):visible';
        ctx.assert((await ctx.page.locator(`${editForm} [data-project-picker]`).count()) > 0,
          'la edición de una tarea no muestra el selector de proyectos');
        const stored = ctx.page.locator(`${editForm} [data-chosen-row][data-workspace-id="${idB}"][data-mode="edit"]`);
        ctx.assert((await stored.count()) === 1, 'la edición no lista el proyecto editable guardado');
        ctx.assert((await stored.locator(`select[name="project_base_branch_${idB}"]`).inputValue()) === 'develop',
          'la edición no conserva la rama base del proyecto editable');
      },
    },
    {
      name: 'multi_project: un proyecto tiene un solo modo, Solo lectura o Editar, nunca los dos',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b');
        await openCreate(ctx, a);
        const idB = await workspaceId(ctx, b.name);
        await openRelated(ctx);
        await readBox(ctx, idB).check();
        ctx.assert(!(await editBox(ctx, idB).isChecked()), 'B es editable y de solo lectura a la vez');
        await editBox(ctx, idB).check();
        ctx.assert(!(await readBox(ctx, idB).isChecked()), 'B sigue de solo lectura al marcarlo como Editar');
        ctx.assert((await chosenRow(ctx, idB).getAttribute('data-mode')) === 'edit', 'la fila de B no pasa a Editar');
        await readBox(ctx, idB).check();
        ctx.assert(!(await editBox(ctx, idB).isChecked()), 'B sigue Editar al marcarlo como Solo lectura');
        ctx.assert((await chosenRow(ctx, idB).getAttribute('data-mode')) === 'read', 'la fila de B no pasa a Solo lectura');
        await closeRelated(ctx);
      },
    },
    {
      name: 'multi_project: quitar un proyecto lo saca de la tarea y su rama base no se envía; al volver a elegirlo la conserva',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b', ['develop']);
        await openCreate(ctx, a);
        const idB = await workspaceId(ctx, b.name);
        await openRelated(ctx);
        await editBox(ctx, idB).check();
        await closeRelated(ctx);
        await projectBranch(ctx, idB).waitFor({ state: 'visible', timeout: 10000 });
        await projectBranch(ctx, idB).selectOption({ value: 'develop' });

        // Removed from the form, its row and its branch select are gone: nothing of it is submitted.
        await chosenRow(ctx, idB).locator('[data-project-remove]').click();
        await chosenRow(ctx, idB).waitFor({ state: 'detached', timeout: 5000 });
        ctx.assert((await projectBranch(ctx, idB).count()) === 0, 'la rama de un proyecto quitado seguiría en el formulario');
        await openRelated(ctx);
        ctx.assert(!(await editBox(ctx, idB).isChecked()), 'B sigue marcado en el selector tras quitarlo');
        await closeRelated(ctx);

        // Chosen again, its select comes back with the branch the user picked.
        await openRelated(ctx);
        await editBox(ctx, idB).check();
        await closeRelated(ctx);
        await projectBranch(ctx, idB).waitFor({ state: 'visible', timeout: 5000 });
        ctx.assert((await projectBranch(ctx, idB).inputValue()) === 'develop', 'la rama elegida se perdió al volver a elegir el proyecto');
      },
    },
    {
      name: 'multi_project: el proyecto principal no aparece en el selector, y al elegirlo como principal sale de la tarea',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b');
        await openCreate(ctx, a);
        const idA = await workspaceId(ctx, a.name);
        const idB = await workspaceId(ctx, b.name);
        await openRelated(ctx);
        await readBox(ctx, idB).check();
        await closeRelated(ctx);
        ctx.assert((await chosenRow(ctx, idB).count()) === 1, 'B no aparece elegido como proyecto de solo lectura');

        // Choosing B as the primary takes it out of the task: a project is never primary and related at once.
        await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${b.name} (main)` });
        await chosenRow(ctx, idB).waitFor({ state: 'detached', timeout: 5000 });
        await waitForRowHidden(ctx, idB, true);
        ctx.assert(!(await rowHidden(ctx, idA)), 'A no vuelve al selector al dejar de ser principal');
        await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${a.name} (main)` });
        await waitForRowHidden(ctx, idB, false);
        ctx.assert(!(await readBox(ctx, idB).isChecked()), 'B vuelve elegido sin haberlo marcado');
      },
    },
    {
      name: 'multi_project: al cambiar el principal, un proyecto de solo lectura sigue elegido y el nuevo principal sale de la lista',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b');
        const c = await registerWs(ctx, 'mp-c');
        await openCreate(ctx, a);
        const idB = await workspaceId(ctx, b.name);
        const idC = await workspaceId(ctx, c.name);
        await openRelated(ctx);
        await readBox(ctx, idB).check();
        await closeRelated(ctx);

        // The primary moves to C: C leaves the picker and is not chosen in any mode; B stays read only.
        await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${c.name} (main)` });
        await waitForRowHidden(ctx, idC, true);
        await sleep(300);
        ctx.assert((await chosenRow(ctx, idC).count()) === 0, 'C sigue elegido como proyecto tras ser el principal');
        ctx.assert(await readBox(ctx, idB).isChecked(), 'B deja de ser de solo lectura al cambiar el principal');
        ctx.assert((await chosenRow(ctx, idB).getAttribute('data-mode')) === 'read', 'la fila de B no sigue como Solo lectura');
      },
    },
    {
      name: 'multi_project: el principal sale de la lista de proyectos y vuelve al cambiar de proyecto',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b');
        await openCreate(ctx, a);
        const idA = await workspaceId(ctx, a.name);
        const idB = await workspaceId(ctx, b.name);
        await openRelated(ctx);
        await editBox(ctx, idB).check();
        await closeRelated(ctx);
        await projectBranch(ctx, idB).waitFor({ state: 'visible', timeout: 10000 });

        // Choosing B as the primary hides its row and takes it out of the chosen rows; A comes back to the picker.
        await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${b.name} (main)` });
        await waitForRowHidden(ctx, idB, true);
        ctx.assert((await chosenRow(ctx, idB).count()) === 0, 'B sigue elegido siendo el principal');
        await waitForRowHidden(ctx, idA, false);
        ctx.assert(!(await rowHidden(ctx, idA)), 'A no vuelve al selector');
      },
    },
  ],
};

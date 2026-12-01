// end2end/go/multi_project_tasks.e2e.cjs
// Multi-project tasks, the composer side (odd/tasks/multi-project-tasks.md, task T4): the "Proyectos adicionales"
// list of the create dialog (ProjectsField, web/static/js/task_form_projects.js), the base branch each checked project
// chooses (loaded from /board/tasks/branches with slot=project), and the rule that a project is either editable or
// related. The edit page of a backlog task has no such list (projects cannot change after creation). The suite runs in Spanish (the language cookie of the
// harness). Each test registers its own git repos as workspaces, so the tests do not see each other.
//
// Not covered here: the container folder and the two worktrees of a started task. Starting a task needs the agent
// runner, so this spec only checks that the task is created with its editable projects in the composer.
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

// The row of a workspace in the editable projects list, and its checkbox.
const projectRow = (ctx, id) => ctx.page.locator(`${CREATE} [data-editable-projects] [data-project-row][data-workspace-id="${id}"]`);
const projectBox = (ctx, id) => ctx.page.locator(`${CREATE} [data-editable-projects] input[name="project_id"][value="${id}"]`);

// The base branch select of a checked project, named after the project.
const projectBranch = (ctx, id) => ctx.page.locator(`${CREATE} select[name="project_base_branch_${id}"]`);

// The related projects dialog of the create tab, and the checkbox of a workspace in it.
const openRelated = (ctx) => ctx.page.locator(`${CREATE} [data-related-open]`).click();
const closeRelated = (ctx) => ctx.page.locator(`${CREATE} [data-modal]:visible`).getByRole('button', { name: 'Hecho' }).click();
const relatedBox = (ctx, id) => ctx.page.locator(`${CREATE} input[name="related_project_id"][value="${id}"]`);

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
        await ctx.page.locator(`${CREATE} [data-editable-projects]`).waitFor({ state: 'visible', timeout: 10000 });

        // The primary workspace is the task's own project: its row is hidden and it cannot be chosen as editable.
        ctx.assert(await projectRow(ctx, idA).isHidden(), 'el proyecto principal aparece entre los adicionales');

        // Choosing B shows its base branch select, which lists its branches and posts under its own field.
        await projectBox(ctx, idB).check();
        await projectBranch(ctx, idB).waitFor({ state: 'visible', timeout: 10000 });
        await projectBranch(ctx, idB).selectOption({ value: 'develop' });
        ctx.assert((await projectBranch(ctx, idB).inputValue()) === 'develop', 'la rama base de B no quedó elegida');

        // B is editable, so it is not a related project any more: the dialog shows it unchecked.
        await openRelated(ctx);
        await relatedBox(ctx, idB).waitFor({ state: 'hidden', timeout: 5000 });
        await closeRelated(ctx);

        const prompt = `mp-create-${tag}`;
        await ctx.page.locator(`${CREATE} textarea[name=prompt]`).fill(prompt);
        await ctx.page.locator(`${CREATE} input[name=start_now]`).uncheck();
        await submitCreate(ctx);

        // The task exists in the backlog, and its edit page has no editable projects list (projects cannot change after creation).
        await openEditFromCard(ctx, prompt);
        ctx.assert((await ctx.page.locator('form:has([data-related-projects]):visible [data-editable-projects]').count()) === 0,
          'la edición de una tarea muestra la lista de proyectos adicionales');
      },
    },
    {
      name: 'multi_project: un proyecto relacionado no puede marcarse también como adicional',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b');
        await openCreate(ctx, a);
        const idB = await workspaceId(ctx, b.name);
        await openRelated(ctx);
        await relatedBox(ctx, idB).check();
        await closeRelated(ctx);

        await projectRow(ctx, idB).waitFor({ state: 'hidden', timeout: 5000 });
        ctx.assert(!(await projectBox(ctx, idB).isChecked()), 'B sigue marcado como adicional con B relacionado');

        // Unchecking the related project brings the editable row back.
        await openRelated(ctx);
        await relatedBox(ctx, idB).uncheck();
        await closeRelated(ctx);
        await projectRow(ctx, idB).waitFor({ state: 'visible', timeout: 5000 });
      },
    },
    {
      name: 'multi_project: un proyecto adicional desmarcado no envía su rama base, y al volver a marcarlo la conserva',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b', ['develop']);
        await openCreate(ctx, a);
        const idB = await workspaceId(ctx, b.name);
        await projectBox(ctx, idB).check();
        await projectBranch(ctx, idB).waitFor({ state: 'visible', timeout: 10000 });
        await projectBranch(ctx, idB).selectOption({ value: 'develop' });

        // Unchecked, the slot is hidden and its select is disabled, so the form does not submit it as an orphan branch.
        await projectBox(ctx, idB).uncheck();
        await projectRow(ctx, idB).locator('[data-project-branch-slot]').waitFor({ state: 'hidden', timeout: 5000 });
        ctx.assert(await projectBranch(ctx, idB).isDisabled(), 'la rama de un proyecto desmarcado se enviaría con el formulario');

        // Checked again, the select is enabled and keeps the branch the user picked.
        await projectBox(ctx, idB).check();
        await projectBranch(ctx, idB).waitFor({ state: 'visible', timeout: 5000 });
        ctx.assert(!(await projectBranch(ctx, idB).isDisabled()), 'la rama no vuelve a enviarse al marcar de nuevo el proyecto');
        ctx.assert((await projectBranch(ctx, idB).inputValue()) === 'develop', 'la rama elegida se perdió al volver a marcar el proyecto');
      },
    },
    {
      name: 'multi_project: un proyecto relacionado sigue fuera de la lista de adicionales al cambiar el principal',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b');
        const c = await registerWs(ctx, 'mp-c');
        await openCreate(ctx, a);
        const idB = await workspaceId(ctx, b.name);
        const idC = await workspaceId(ctx, c.name);
        // B is a related project: its row in the editable list is hidden.
        await openRelated(ctx);
        await relatedBox(ctx, idB).check();
        await closeRelated(ctx);
        await projectRow(ctx, idB).waitFor({ state: 'hidden', timeout: 5000 });

        // Changing the primary to C re-syncs the editable list; B must not come back as an editable row.
        await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${c.name} (main)` });
        await projectRow(ctx, idC).waitFor({ state: 'hidden', timeout: 5000 });
        await sleep(300);
        ctx.assert(await projectRow(ctx, idB).isHidden(), 'B vuelve a la lista de adicionales mientras está relacionado');
        ctx.assert(!(await projectBox(ctx, idB).isChecked()), 'B aparece marcado como adicional');
        ctx.assert(await relatedBox(ctx, idB).isChecked(), 'B deja de estar relacionado al cambiar el principal');
      },
    },
    {
      name: 'multi_project: el principal sale de la lista de adicionales y vuelve al cambiar de proyecto',
      fn: async (ctx) => {
        const a = await registerWs(ctx, 'mp-a');
        const b = await registerWs(ctx, 'mp-b');
        await openCreate(ctx, a);
        const idA = await workspaceId(ctx, a.name);
        const idB = await workspaceId(ctx, b.name);
        await projectBox(ctx, idB).check();
        await projectBranch(ctx, idB).waitFor({ state: 'visible', timeout: 10000 });

        // Choosing B as the primary hides its row and unchecks it; A comes back as an editable project.
        await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${b.name} (main)` });
        await projectRow(ctx, idB).waitFor({ state: 'hidden', timeout: 5000 });
        ctx.assert(!(await projectBox(ctx, idB).isChecked()), 'B sigue marcado como adicional siendo el principal');
        await projectRow(ctx, idA).waitFor({ state: 'visible', timeout: 5000 });
        ctx.assert(await projectBox(ctx, idA).isVisible(), 'A no vuelve a la lista de adicionales');
      },
    },
  ],
};

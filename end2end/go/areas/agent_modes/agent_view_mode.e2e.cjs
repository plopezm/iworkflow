// end2end/go/areas/agent_modes/agent_view_mode.e2e.cjs
// The default agent mode of Configuración > General > Terminal decides how the page of a NEW task shows it:
//   - Chat (the default): transcript and message box.
//   - Terminal: the agent's own terminal UI in an xterm, no message box.
// Each case saves a screenshot in SMOKE_SCREENSHOT_DIR. The setting is global and the DB is shared, so the
// case that stores Terminal puts Chat back in a finally block. The suite runs in Spanish.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `agent-view-mode-shots-${tag}`);

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `viewmode-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `viewmode ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file, fullPage: false });
  console.log(`  📸 ${file}`);
  return file;
}

// Chooses the default agent mode in Configuración > General > Terminal and waits until the card shows it stored.
async function chooseDefaultMode(ctx, value) {
  await ctx.goto('/settings/terminal');
  const select = ctx.page.locator('#default-agent-mode');
  await select.waitFor({ timeout: 10000 });
  await select.selectOption(value);
  await ctx.page.waitForFunction(
    (v) => document.querySelector('#default-agent-mode')?.value === v,
    value,
    { timeout: 10000 },
  );
}

// Registers a fresh git repository as a workspace. Returns its directory.
async function registerWorkspace(ctx, name) {
  const dir = uniqueGitRepo(name);
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  return dir;
}

// Creates a task that starts at once in a fresh repository and opens its detail page. Returns the task id.
async function newTaskPage(ctx, name) {
  const dir = await registerWorkspace(ctx, name);
  const prompt = `viewmode-${name}-${tag}`;
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.getByLabel(/^Workspace/).selectOption({ label: `${name} (main)` });
  await ctx.page.getByLabel('Prompt').fill(prompt);
  await ctx.page.getByLabel('Iniciar ahora').check();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).click();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
  // The task is found by its prompt: the card of the board holds it whatever the status is. The link of the
  // "Requieren atención" list only exists once a chat agent has answered, so it cannot be relied on.
  const handle = await ctx.page.waitForFunction((text) => {
    const hrefOf = (element) => {
      for (let node = element; node; node = node.parentElement) {
        const link = node.matches('a[href*="/tasks/"]') ? node : node.querySelector('a[href*="/tasks/"]');
        if (link) return link.getAttribute('href');
      }
      return null;
    };
    for (const element of document.querySelectorAll('body *')) {
      if (element.children.length === 0 && element.textContent.includes(text)) {
        const href = hrefOf(element);
        if (href) return href;
      }
    }
    return null;
  }, prompt, { timeout: 20000 });
  const id = String(await handle.jsonValue()).match(/\/tasks\/([0-9a-f-]{36})/)?.[1];
  ctx.assert(id, 'no se obtuvo el id de la tarea creada');
  await ctx.goto(`/tasks/${id}`);
  return { id, prompt };
}

module.exports = {
  name: 'agent_view_mode',
  tests: [
    {
      name: 'Chat (default): a new task shows the transcript and the message box, not a terminal',
      fn: async (ctx) => {
        await chooseDefaultMode(ctx, 'chat');
        await shot(ctx, '01-settings-chat');
        const { prompt } = await newTaskPage(ctx, `chat-${tag}`);
        await ctx.page.getByText(`eco: ${prompt}`).first().waitFor({ timeout: 25000 });
        await ctx.page.locator('[data-composer-input]').first().waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.locator('[data-terminal-session]').count()) === 0, 'chat mode must not mount a terminal');
        await shot(ctx, '02-task-in-chat-mode');
      },
    },
    {
      name: 'Terminal: after choosing Terminal in Terminal settings, a new task shows the agent terminal and no chat',
      fn: async (ctx) => {
        try {
          await chooseDefaultMode(ctx, 'terminal');
          await shot(ctx, '03-settings-terminal');
          await newTaskPage(ctx, `term-${tag}`);
          await ctx.page.locator('[data-terminal-session]').first().waitFor({ state: 'attached', timeout: 20000 });
          await ctx.page.locator('.xterm-helper-textarea').first().waitFor({ state: 'attached', timeout: 15000 });
          ctx.assert(
            (await ctx.page.locator('[data-composer-input]').count()) === 0,
            'terminal mode must not show the message box',
          );
          await shot(ctx, '04-task-in-terminal-mode');
        } finally {
          await shot(ctx, '05-state-before-restoring-chat').catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
    {
      name: 'Terminal: a task created in terminal mode leaves Arrancando once the agent reports through the side channel',
      fn: async (ctx) => {
        try {
          await chooseDefaultMode(ctx, 'terminal');
          await newTaskPage(ctx, `term-side-${tag}`);
          // The fake agent reports agent_start and agent_settled through IWF_SIDE_CHANNEL once it gets the prompt.
          // The badge of the task header moves from 'Arrancando' to 'Esperando' (idle) and never goes back.
          await ctx.page.getByText('Esperando', { exact: true }).first().waitFor({ timeout: 25000 });
          ctx.assert(
            (await ctx.page.getByText('Arrancando', { exact: true }).count()) === 0,
            'a terminal task must not show Arrancando once the agent has settled',
          );
          // An idle terminal task offers its finish but no new session (a fresh launch needs a first prompt and the
          // terminal view has no message box).
          await ctx.page.getByRole('button', { name: 'Finalizar' }).first().waitFor({ state: 'visible', timeout: 10000 });
          ctx.assert(
            (await ctx.page.getByRole('button', { name: 'Sesión nueva' }).count()) === 0,
            'a terminal task must not offer Sesión nueva',
          );
          await shot(ctx, '06-terminal-task-idle-after-side-channel');
        } finally {
          await shot(ctx, '07-state-before-restoring-chat-side').catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
    {
      name: 'Terminal: a refresh of the actions keeps the finish panel, the subagents tab and the unsaved related projects the user opened',
      fn: async (ctx) => {
        try {
          await chooseDefaultMode(ctx, 'terminal');
          // A second workspace gives the task a related project to choose in the actions tab.
          await registerWorkspace(ctx, `keep-other-${tag}`);
          const { id } = await newTaskPage(ctx, `term-keep-${tag}`);
          // The actions refresh on the page stream. The case fires the same event the stream sends for this task on the
          // actions element, and waits for the refresh it causes; the answer morphs the actions in place.
          const activityRefresh = async () => {
            const answered = ctx.page.waitForResponse((r) => r.url().includes(`/tasks/${id}/actions`) && r.request().method() === 'GET');
            await ctx.page.evaluate((taskId) => {
              const actions = document.querySelector('[id^="task-actions"][data-live-refresh]');
              actions.dispatchEvent(new CustomEvent('sse:activity', { bubbles: true, detail: { data: taskId } }));
            }, id);
            await answered;
            await ctx.page.waitForTimeout(400);
          };
          // An idle task offers Finalizar, which opens its finish panel in the actions body.
          await ctx.page.getByText('Esperando', { exact: true }).first().waitFor({ timeout: 25000 });
          await ctx.page.getByRole('button', { name: 'Finalizar' }).first().click();
          const finish = ctx.page.locator('[data-task-finish]');
          await finish.waitFor({ state: 'visible', timeout: 10000 });
          await activityRefresh();
          ctx.assert(await finish.isVisible(), 'the finish panel must stay open after an activity event refreshes the actions');
          await ctx.page.locator('[data-modal]:visible [data-modal-close]').first().click();

          // The Subagents tab of the dock, opened from the same actions body. Its team view refreshes on the same stream event and
          // stays on screen; the Actions tab brings the actions back for the steps that follow.
          await ctx.page.getByRole('button', { name: 'Subagentes' }).first().click();
          const subagents = ctx.page.locator('[id^="task-subagents-body"]').first();
          await subagents.waitFor({ state: 'visible', timeout: 10000 });
          const teamRefresh = ctx.page.waitForResponse((r) => r.url().includes(`/tasks/${id}/subagents-body`));
          // The view listens from the moment htmx processes it, which can land just after it is visible on a busy
          // machine: wait for htmx to have processed it, and send the event again until the refresh it asks for answers.
          await ctx.page.waitForFunction(() => {
            const view = document.querySelector('[id^="task-subagents-body"]');
            return view !== null && view['htmx-internal-data'] !== undefined;
          }, null, { timeout: 10000 });
          let refreshed = false;
          teamRefresh.then(() => { refreshed = true; }, () => {});
          for (let attempt = 0; !refreshed && attempt < 40; attempt += 1) {
            await ctx.page.evaluate((taskId) => {
              document.body.dispatchEvent(new CustomEvent('sse:activity', { bubbles: true, detail: { data: taskId } }));
            }, id);
            await ctx.page.waitForTimeout(500);
          }
          await teamRefresh;
          ctx.assert(await subagents.isVisible(), 'the subagents tab must stay on screen after an activity event refreshes it');
          // The team is a tab of the dock: the task tab brings the actions back for the steps that follow.
          await ctx.page.locator('[data-dock-tab-button]').filter({ hasNotText: 'Subagentes' }).last().click();
          await ctx.page.getByRole('tab', { name: 'Acciones' }).first().click();

          // The related projects chooser with a choice that is not saved yet.
          await ctx.page.getByRole('button', { name: 'Elegir proyectos' }).first().click();
          const chooser = ctx.page.locator('[data-related-projects] [data-modal]').first();
          await chooser.waitFor({ state: 'visible', timeout: 10000 });
          const box = chooser.locator('input[type="checkbox"]').first();
          await box.check();
          await activityRefresh();
          ctx.assert(await chooser.isVisible(), 'the related projects chooser must stay open after an activity event refreshes the actions');
          ctx.assert(await box.isChecked(), 'an unsaved related project choice must survive the refresh');
          await shot(ctx, '08-panels-kept-after-activity');
        } finally {
          await shot(ctx, '09-state-before-restoring-chat-panels').catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
  ],
};

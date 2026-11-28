// end2end/go/agent_view_mode.e2e.cjs
// The default agent mode of Configuración > Recursos decides how the page of a NEW task shows it:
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

// Chooses the default agent mode in Configuración > Recursos and waits until the card shows it stored.
async function chooseDefaultMode(ctx, value) {
  await ctx.goto('/settings');
  await ctx.page.locator('#settings-page').getByRole('tab', { name: 'Recursos', exact: true }).click();
  const select = ctx.page.locator('#default-agent-mode');
  await select.waitFor({ timeout: 10000 });
  await select.selectOption(value);
  await ctx.page.waitForFunction(
    (v) => document.querySelector('#default-agent-mode')?.value === v,
    value,
    { timeout: 10000 },
  );
}

// Creates a task that starts at once in a fresh repository and opens its detail page. Returns the task id.
async function newTaskPage(ctx, name) {
  const dir = uniqueGitRepo(name);
  const prompt = `viewmode-${name}-${tag}`;
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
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
      name: 'Terminal: after choosing Terminal in Recursos, a new task shows the agent terminal and no chat',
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
          // An idle task offers its finish and a new session.
          await ctx.page.getByRole('button', { name: 'Finalizar' }).first().waitFor({ state: 'visible', timeout: 10000 });
          await ctx.page.getByRole('button', { name: 'Sesión nueva' }).first().waitFor({ state: 'visible', timeout: 10000 });
          await shot(ctx, '06-terminal-task-idle-after-side-channel');
        } finally {
          await shot(ctx, '07-state-before-restoring-chat-side').catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
  ],
};

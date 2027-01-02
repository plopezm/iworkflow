// end2end/go/areas/agent_modes/agent_codex_terminal.e2e.cjs
// The codex agent in terminal mode (S8, S11), against tests/fixtures/fake_codex.sh (IWF_CODEX_BIN; no model is called):
//   - Configuración > Terminal shows the CLI session of claude and of codex, each with its sign-in control. Nothing is signed in
//     or out here: the fake's login state is left as the login suite expects it.
//   - A codex task created in terminal mode runs the codex TUI in its terminal: `codex -- <prompt>` (the prompt after `--`).
//   - The create form offers the chat choice for codex too: a codex task is not forced to its terminal (agent_codex_chat).
//   - Its status hooks: the launch writes the iworkflow block into the codex config of the server, and the fake (which stands
//     for a codex that the user approved) runs the hooks, so the task goes from Arrancando to Esperando (settled).
// The fake records the arguments of its TUI in last-tui.txt under IWF_E2E_CODEX_STATE (the CODEX_HOME of the server).
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const { budget } = require('../../../wait_budget.cjs');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `agent-codex-shots-${tag}`);
const CODEX_STATE = process.env.IWF_E2E_CODEX_STATE || '';
// The create dialog of a task (the form that holds the workspace choice).
const CREATE = 'form:has(select[name=workspace_id]):visible';

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `codex-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `codex ${prefix}\n`);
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

// The arguments of every TUI launch of the fake, one line each.
function tuiLaunches() {
  if (!CODEX_STATE) return [];
  const file = path.join(CODEX_STATE, 'last-tui.txt');
  if (!fs.existsSync(file)) return [];
  return fs.readFileSync(file, 'utf8').split('\n').filter(Boolean);
}

// Creates a codex task in terminal mode with the prompt, and opens its page. Returns the task id.
async function createCodexTerminalTask(ctx, name, prompt) {
  await registerWorkspace(ctx, name);
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.getByLabel(/^Workspace/).selectOption({ label: `${name} (main)` });
  await ctx.page.locator(`${CREATE} input[name=show_advanced]`).check();
  await ctx.page.locator(`${CREATE} select[name=agent_runtime]`).selectOption('codex');
  await ctx.page.locator(`${CREATE} select[name=view_mode]`).selectOption('terminal');
  await ctx.page.getByLabel('Prompt').fill(prompt);
  await ctx.page.getByLabel('Iniciar ahora').check();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).click();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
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
  return id;
}

// Registers a fresh git repository as a workspace and returns its directory.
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

module.exports = {
  name: 'agent_codex_terminal',
  tests: [
    {
      name: 'Configuración > Terminal: the CLI session of claude and of codex, each with its sign-in control',
      fn: async (ctx) => {
        await ctx.goto('/settings/terminal');
        const codex = ctx.page.locator('#agent-session-codex');
        const claude = ctx.page.locator('#agent-session-claude');
        await codex.waitFor({ state: 'attached', timeout: 15000 });
        await claude.waitFor({ state: 'attached', timeout: 15000 });
        // The fragments load their state on load: wait until each shows a badge.
        await ctx.page.waitForFunction(
          () => ['#agent-session-codex', '#agent-session-claude'].every((id) => document.querySelector(`${id} .badge`)),
          null,
          { timeout: 20000 },
        );
        const codexText = await codex.innerText();
        ctx.assert(/Sesión de la CLI|codex/.test(codexText), `la sesión de codex no se muestra: "${codexText}"`);
        ctx.assert(/No conectada|Conectada|CLI no instalada|Error/.test(codexText), `sin estado de codex: "${codexText}"`);
        if (!/Conectada/.test(codexText)) {
          ctx.assert((await codex.locator('button').count()) >= 1, 'codex sin sesión debe ofrecer el control de inicio de sesión');
        }
        await shot(ctx, '01-settings-cli-sessions');
      },
    },
    {
      name: 'A codex task in terminal mode runs the codex TUI with its prompt after `--`',
      fn: async (ctx) => {
        const name = `codex-${tag}`;
        const prompt = `codex-prompt-${tag}`;
        const before = tuiLaunches().length;
        await registerWorkspace(ctx, name);
        await ctx.goto('/');
        await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
        await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
        await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
        await ctx.page.getByLabel(/^Workspace/).selectOption({ label: `${name} (main)` });
        // The agent section lives in the collapsed "Opciones avanzadas" of the dialog.
        await ctx.page.locator(`${CREATE} input[name=show_advanced]`).check();
        await ctx.page.locator(`${CREATE} select[name=agent_runtime]`).selectOption('codex');
        await ctx.page.locator(`${CREATE} select[name=view_mode]`).selectOption('terminal');
        await ctx.page.getByLabel('Prompt').fill(prompt);
        await ctx.page.getByLabel('Iniciar ahora').check();
        await ctx.page.getByRole('button', { name: 'Crear tarea' }).click();
        await ctx.page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
        // The task is found by its prompt on the board, as agent_view_mode does, and its page holds the terminal.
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

        await ctx.page.locator('[data-terminal-session]').first().waitFor({ state: 'attached', timeout: 25000 });
        await ctx.page.waitForFunction(() => document.body.innerText.includes('fake codex tui ready'), null, { timeout: 25000 });
        ctx.assert((await ctx.page.locator('[data-composer-input]').count()) === 0, 'una tarea de codex en terminal no muestra el cuadro de mensaje');

        // The fake writes its arguments as it starts: poll the file for the new launch (the runner is Node, not the page).
        // Polled until a deadline under the wait floor, not for a fixed count of rounds.
        const launchDeadline = Date.now() + budget(10000);
        while (tuiLaunches().length <= before && Date.now() < launchDeadline) {
          await new Promise((resolve) => setTimeout(resolve, 200));
        }
        const launches = tuiLaunches().slice(before);
        ctx.assert(
          launches.some((line) => line.includes(`[--] [${prompt}]`)),
          `el TUI de codex debía recibir el prompt tras --: ${JSON.stringify(launches)}`,
        );
        await shot(ctx, '02-codex-task-in-terminal');
      },
    },
    {
      name: 'A codex task in terminal mode reports its status through the hooks of its config: Arrancando ends in Esperando',
      fn: async (ctx) => {
        const name = `codex-hooks-${tag}`;
        await createCodexTerminalTask(ctx, name, `codex-hooks-prompt-${tag}`);

        // The hooks run when the first prompt is given: UserPromptSubmit starts the run, Stop settles it (Esperando).
        await ctx.page.getByText('Esperando', { exact: true }).first().waitFor({ timeout: 25000 });
        ctx.assert((await ctx.page.getByText('Arrancando', { exact: true }).count()) === 0, 'la tarea debe dejar Arrancando');
        // The block is in the codex config of the server, between its markers, with one hook per event and no task data.
        const configFile = path.join(CODEX_STATE, 'config.toml');
        ctx.assert(fs.existsSync(configFile), 'el lanzamiento debe instalar el bloque de hooks en la config de codex');
        const config = fs.readFileSync(configFile, 'utf8');
        ctx.assert(config.includes('# >>> iworkflow codex status hooks >>>') && config.includes('# <<< iworkflow codex status hooks <<<'), 'el bloque de hooks debe tener sus marcadores');
        ctx.assert(config.includes('side-channel codex --event Stop'), 'el bloque debe ejecutar el evento Stop');
        ctx.assert(!config.includes('IWF_SIDE_CHANNEL') && !config.includes('events.jsonl'), 'el fichero de eventos de la tarea no va en el comando');
        await shot(ctx, '04-codex-hooks-settled');
      },
    },
    {
      name: 'The create form offers the chat choice for codex as for the other agents',
      fn: async (ctx) => {
        const name = `codex-form-${tag}`;
        await registerWorkspace(ctx, name);
        await ctx.goto('/');
        await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
        await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
        await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
        await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${name} (main)` });
        await ctx.page.locator(`${CREATE} input[name=show_advanced]`).check();
        const runtime = ctx.page.locator(`${CREATE} select[name=agent_runtime]`);
        await runtime.selectOption('codex');
        const chat = ctx.page.locator(`${CREATE} select[name=view_mode] option[value="chat"]`);
        await chat.waitFor({ state: 'attached', timeout: 10000 });
        ctx.assert(!(await chat.isDisabled()), 'con codex, la opción de chat del modo debe poder elegirse');
        await runtime.selectOption('pi');
        ctx.assert(!(await chat.isDisabled()), 'con otro agente, el chat sigue pudiéndose elegir');
        await shot(ctx, '03-create-form-codex');
      },
    },
  ],
};

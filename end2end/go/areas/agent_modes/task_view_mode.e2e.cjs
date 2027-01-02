// end2end/go/areas/agent_modes/task_view_mode.e2e.cjs
// Go-mode e2e of the agent view mode of a task (view_mode) and of the global default (Configuración > General > Terminal).
// A task that leaves "Modo del agente" on "Por defecto (según ajustes)" follows the global default, resolved when the
// page is read. A task given Chat or Terminal keeps it whatever the global default is. The page of a started task shows
// the xterm of the agent in terminal mode (data-terminal-session) and the message box in chat mode (data-composer-input).
// A backlog task has no session yet, so its page shows the same area in both modes: its mode is checked after it starts.
// The global default is shared by the whole suite, so the test puts Chat back in a finally block. Spanish UI.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.VIEWMODE_SHOTS_DIR || '/tmp/iwf-viewmode-shots';

const CREATE = 'form:has(select[name=workspace_id]):visible';
const EDIT = 'form:has(select[name=view_mode]):visible';
const MODE = 'select[name=view_mode]';
const DEFAULT_SELECT = '#default-agent-mode';

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `viewmode-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `viewmode ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

// Full-page screenshot of the current page, numbered so the order of the steps reads from the file names.
async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file, fullPage: true });
  console.log(`  📸 ${file}`);
}

// Registers a fresh git repository as the workspace of the scenario.
async function registerWorkspace(ctx, name) {
  const dir = uniqueGitRepo(name);
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  return { name, dir };
}

// Chooses the global default in Configuración > General > Terminal and waits for the server to answer the save.
async function setDefaultMode(ctx, value) {
  await ctx.goto('/settings/terminal');
  const select = ctx.page.locator(DEFAULT_SELECT);
  await select.waitFor({ timeout: 10000 });
  if ((await select.inputValue()) === value) return;
  const saved = ctx.page.waitForResponse(
    (r) => r.request().method() === 'POST' && r.url().includes('/preferences/agent-mode'),
    { timeout: 10000 },
  );
  await select.selectOption(value);
  const response = await saved;
  ctx.assert(response.status() === 200, `guardar el modo por defecto respondió ${response.status()}`);
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-request, .htmx-settling, .htmx-swapping'));
}

async function openBoard(ctx, name) {
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-request, .htmx-settling, .htmx-swapping'));
}

// The id of the task whose card shows the prompt (the card holds the task whatever its status is).
async function taskIdOf(ctx, prompt) {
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
  ctx.assert(id, `no se obtuvo el id de la tarea "${prompt}"`);
  return id;
}

// Creates a task in the workspace with the given view mode ('' = Por defecto), optionally starting it, and returns its id.
async function createTask(ctx, ws, { prompt, mode, startNow, shotName }) {
  await openBoard(ctx, ws.name);
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  const form = ctx.page.locator(CREATE);
  await form.locator('select[name=workspace_id]').selectOption({ label: `${ws.name} (main)` });
  // The select is the one of the task form: its options are the three modes of the task.
  const options = await form.locator(`${MODE} option`).allInnerTexts();
  ctx.assert(options.includes('Chat') && options.includes('Terminal') && options.some((o) => o.startsWith('Por defecto')),
    `opciones de "Modo del agente" al crear: ${JSON.stringify(options)}`);
  await form.locator('textarea[name=prompt]').fill(prompt);
  await form.locator(MODE).selectOption(mode);
  await form.locator('input[name=start_now]').setChecked(startNow);
  if (shotName) await shot(ctx, shotName);
  await form.locator('button[type=submit]', { hasText: 'Crear tarea' }).click();
  await form.waitFor({ state: 'detached', timeout: 15000 }).catch(() => {});
  return taskIdOf(ctx, prompt);
}

// Opens the detail page of the task and returns the mode it shows: 'terminal' (xterm) or 'chat' (message box).
async function shownModeOf(ctx, id) {
  await ctx.goto(`/tasks/${id}`);
  await ctx.page.waitForFunction(
    () => document.querySelector('[data-terminal-session]') !== null || document.querySelector('[data-composer-input]') !== null,
    null,
    { timeout: 30000 },
  );
  const terminals = await ctx.page.locator('[data-terminal-session]:visible').count();
  const composers = await ctx.page.locator('[data-composer-input]:visible').count();
  ctx.assert(!(terminals > 0 && composers > 0), 'la página muestra el terminal y el chat a la vez');
  return terminals > 0 ? 'terminal' : 'chat';
}

// A mismatch is recorded, not thrown: the remaining steps still run, and the test fails at the end listing every one.
async function expectMode(ctx, id, expected, label) {
  const shown = await shownModeOf(ctx, id);
  if (shown !== expected) ctx.findings.push(`${label}: se muestra ${shown}, se esperaba ${expected} (tarea ${id})`);
  else console.log(`  ✔ ${label}: ${shown}`);
}

// Starts a backlog task from its detail page and waits for the area of its mode.
async function startFromDetail(ctx, id) {
  await ctx.goto(`/tasks/${id}`);
  await ctx.page.getByRole('button', { name: 'Iniciar', exact: true }).first().click();
}

// Opens the edit page of a backlog task from its card.
async function openEdit(ctx, prompt) {
  await openBoard(ctx, ctx.workspaceName);
  const card = ctx.page.locator('[id^="board-list-"]:visible [data-stage="backlog"]', { hasText: prompt }).first();
  await card.waitFor({ timeout: 10000 });
  await card.getByRole('button', { name: 'Editar' }).click();
  await ctx.page.getByRole('heading', { name: 'Editar tarea' }).waitFor({ timeout: 15000 });
}

// Saves the edit page with the given view mode ('' = Por defecto) and returns to the board.
async function saveEdit(ctx, mode) {
  await ctx.page.locator(EDIT).locator(MODE).selectOption(mode);
  await ctx.page.getByRole('button', { name: 'Guardar cambios' }).click();
  await ctx.page.getByRole('heading', { name: 'Editar tarea' }).waitFor({ state: 'detached', timeout: 15000 });
}

const storedEditMode = (ctx) => ctx.page.locator(EDIT).locator(MODE).inputValue();

async function scenario(ctx) {
  const ws = await registerWorkspace(ctx, `vm-${tag}`);
  ctx.workspaceName = ws.name;
  ctx.findings = [];
  const prompt = (label) => `vm-${label}-${tag}`;

  try {
    // 1. Global default = Chat.
    await setDefaultMode(ctx, 'chat');
    await shot(ctx, '01-settings-default-chat');

    // 2. A: Por defecto. B: Terminal explicit. The create form shows the new select (screenshot).
    const idA = await createTask(ctx, ws, { prompt: prompt('A'), mode: '', startNow: true, shotName: '02-create-form-view-mode' });
    const idB = await createTask(ctx, ws, { prompt: prompt('B'), mode: 'terminal', startNow: true });
    await expectMode(ctx, idA, 'chat', 'A (por defecto, global chat)');
    await expectMode(ctx, idB, 'terminal', 'B (terminal explícito)');
    await shot(ctx, '03-task-a-chat-task-b-terminal');

    // 3. Global -> Terminal. A is already running as a chat agent, so it keeps showing its chat until it is launched
    // again; the mode of a task that follows the default is applied whenever its agent is launched. F waits in backlog
    // and takes the new default when it starts. B stays terminal. C (explicit Chat) is created and stays chat.
    const idF = await createTask(ctx, ws, { prompt: prompt('F'), mode: '', startNow: false });
    await setDefaultMode(ctx, 'terminal');
    await shot(ctx, '04-settings-default-terminal');
    await expectMode(ctx, idA, 'chat', 'A (agente ya en marcha como chat) tras cambiar el global a terminal');
    await startFromDetail(ctx, idF);
    await expectMode(ctx, idF, 'terminal', 'F (backlog, por defecto) al iniciarla con el global en terminal');
    await expectMode(ctx, idB, 'terminal', 'B tras cambiar el global a terminal');
    const idC = await createTask(ctx, ws, { prompt: prompt('C'), mode: 'chat', startNow: true });
    await expectMode(ctx, idC, 'chat', 'C (chat explícito, global terminal)');
    await expectMode(ctx, idA, 'chat', 'A con C creada');
    await shot(ctx, '05-task-a-follows-terminal-task-c-chat');

    // Global -> Chat: A flips back, B stays terminal, C stays chat.
    await setDefaultMode(ctx, 'chat');
    await expectMode(ctx, idA, 'chat', 'A (sigue chat) tras volver el global a chat');
    await expectMode(ctx, idB, 'terminal', 'B tras volver el global a chat');
    await expectMode(ctx, idC, 'chat', 'C tras volver el global a chat');
    await shot(ctx, '06-after-back-to-chat-a-chat-b-terminal-c-chat');

    // 5. Persistence: with the global at Terminal, a NEW task without a mode takes it at once (no restart).
    await setDefaultMode(ctx, 'terminal');
    const idD = await createTask(ctx, ws, { prompt: prompt('D'), mode: '', startNow: true });
    await expectMode(ctx, idD, 'terminal', 'D nueva (por defecto, global terminal)');
    await shot(ctx, '07-new-task-takes-global-terminal');
    await setDefaultMode(ctx, 'chat');

    // 4. Backlog tasks: the edit page sets the mode; the mode is observed once the task starts.
    // E1: explicit Terminal survives the global going back to Chat.
    await setDefaultMode(ctx, 'terminal');
    const idE1 = await createTask(ctx, ws, { prompt: prompt('E1'), mode: '', startNow: false });
    await openEdit(ctx, prompt('E1'));
    await saveEdit(ctx, 'terminal');
    await openEdit(ctx, prompt('E1'));
    ctx.assert((await storedEditMode(ctx)) === 'terminal', 'E1 no guardó Terminal en el editor');
    await shot(ctx, '08-edit-page-explicit-terminal');
    await setDefaultMode(ctx, 'chat');
    await startFromDetail(ctx, idE1);
    await expectMode(ctx, idE1, 'terminal', 'E1 (terminal explícito) tras poner el global a chat');

    // E2: Por defecto, edited to Terminal and back to Por defecto: it follows the global (Chat).
    const idE2 = await createTask(ctx, ws, { prompt: prompt('E2'), mode: '', startNow: false });
    await openEdit(ctx, prompt('E2'));
    await saveEdit(ctx, 'terminal');
    await openEdit(ctx, prompt('E2'));
    await saveEdit(ctx, '');
    await openEdit(ctx, prompt('E2'));
    ctx.assert((await storedEditMode(ctx)) === '', 'E2 no volvió a Por defecto en el editor');
    await shot(ctx, '09-edit-page-back-to-default');
    await startFromDetail(ctx, idE2);
    await expectMode(ctx, idE2, 'chat', 'E2 (por defecto) con el global en chat');
    await shot(ctx, '10-task-e2-follows-chat');
    ctx.assert(ctx.findings.length === 0, `modos que no coinciden con lo esperado:\n- ${ctx.findings.join('\n- ')}`);
  } finally {
    await setDefaultMode(ctx, 'chat');
  }
}

module.exports = {
  name: 'task_view_mode',
  tests: [
    {
      name: 'view_mode: el modo por tarea y el modo global por defecto se aplican en la página de cada tarea',
      noProblems: true,
      fn: async (ctx) => {
        await scenario(ctx);
        // htmx logs a request it aborts as a console error: the pair htmx:sendAbort + htmx:afterRequest on the element.
        // The board sidebar aborts its own stale refresh on purpose (hx-sync "this:replace") when two refreshes overlap,
        // as they do right after a registration. That pair is not a page problem, so only that pair is dropped here; any
        // other console error, page error or HTTP failure still fails the test. The runner reads the same list.
        const problems = ctx.getProblems();
        for (let i = problems.length - 1; i >= 0; i--) {
          if (/^\[console:error\] htmx:(sendAbort|afterRequest), \[object HTMLDivElement\]$/.test(problems[i])) problems.splice(i, 1);
        }
        // The runner only counts the browser problems; the message names them so a failure shows what they were.
        ctx.assert(problems.length === 0, `problemas de consola, pageerror o HTTP: ${problems.join(' | ')}`);
      },
    },
  ],
};

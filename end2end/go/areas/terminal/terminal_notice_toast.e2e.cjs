// end2end/go/areas/terminal/terminal_notice_toast.e2e.cjs
// A notice of a terminal-mode task is shown as a toast on every open page (odd/tasks/modo-tui.md, T19). The fake
// Claude TUI (tests/fixtures/fake_claude.py, without -p) writes the notice `{"type":"notice","kind":"info",
// "title":"Aviso de prueba"}` to the events file of its hooks once its banner is up. The claude launch gets no
// IWF_SIDE_CHANNEL: its side channel is the hooks file of --settings, so the fake reads the events path from there.
// The cases:
//   - the toast of the notice appears on the task page and on a board page that was already open, prefixed with the
//     title of the task, and it disappears by itself (the toast stack dismisses it after 8 s).
// The default agent mode is global, so the case stores Terminal and puts Chat back in a finally block. The suite
// runs in Spanish.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `terminal-notice-toast-shots-${tag}`);

// The create tab: the visible form that holds the workspace select, and its prompt.
const CREATE = 'form:has(select[name=workspace_id]):visible';
const CREATE_PROMPT = `${CREATE} textarea[name=prompt]`;
const TOAST = '#toasts [data-toast]';
const NOTICE_TEXT = 'Aviso de prueba';

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `tn-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `terminal notice ${prefix}\n`);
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
// Sets the default agent mode and waits until the server has stored it. The select changes on the page at once, but the
// store is a request: a task started before it lands launches in the mode that was stored before (chat), and then never
// reports its notice. The wait is for that response itself.
async function chooseDefaultMode(ctx, value) {
  await ctx.goto('/settings/terminal');
  const select = ctx.page.locator('#default-agent-mode');
  await select.waitFor({ timeout: 10000 });
  if ((await select.inputValue()) !== value) {
    const stored = ctx.page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/preferences/agent-mode');
    await select.selectOption(value);
    const response = await stored;
    if (!response.ok()) throw new Error(`the default agent mode was not stored (HTTP ${response.status()})`);
  }
  await ctx.page.waitForFunction(
    (v) => document.querySelector('#default-agent-mode')?.value === v,
    value,
    { timeout: 10000 },
  );
}

// Registers a fresh git repository as a workspace.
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

// Creates a claude task in a fresh repository, opens its detail page and starts it from there. Returns its id.
// The agent starts only once the page holds its live stream: the hub keeps no toast for a page that is not subscribed, and
// the agent's notice follows its start by a few seconds, which a loaded machine can spend before the page connects.
async function newClaudeTaskPage(ctx, name, prompt) {
  await registerWorkspace(ctx, name);
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${name} (main)` });
  // The agent section lives in the collapsed "Opciones avanzadas" of the dialog: open it, then choose the runtime.
  await ctx.page.locator(`${CREATE} input[name=show_advanced]`).check();
  const agentSelect = ctx.page.locator(`${CREATE} select[name=agent_runtime]`);
  await agentSelect.waitFor({ state: 'visible', timeout: 10000 });
  await Promise.all([
    ctx.page.waitForResponse((r) => r.url().includes('/board/tasks/agent-options')),
    agentSelect.selectOption('claude'),
  ]);
  await ctx.page.locator(CREATE_PROMPT).fill(prompt);
  await ctx.page.locator(`${CREATE} input[name=start_now]`).setChecked(false);
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).click();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
  // The task is found by its prompt: the card of the board holds it whatever the status is.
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
  // The page's live stream is the one that receives the toast: its response (the stream is open) is awaited before the start.
  const streamOpen = ctx.page.waitForResponse((r) => new URL(r.url()).pathname === '/api/tasks/events', { timeout: 20000 });
  // Awaited below; if the navigation throws first, this keeps its later rejection from being an unhandled one.
  streamOpen.catch(() => {});
  await ctx.goto(`/tasks/${id}`);
  await streamOpen;
  await ctx.page.getByRole('button', { name: 'Iniciar', exact: true }).first().click();
  return id;
}

// Waits until a toast with the notice text is in the stack of the page, and returns its text.
async function waitForNoticeToast(page, timeout = 25000) {
  const toast = page.locator(TOAST).filter({ hasText: NOTICE_TEXT }).first();
  await toast.waitFor({ state: 'visible', timeout });
  return (await toast.innerText()).trim();
}

module.exports = {
  name: 'terminal_notice_toast',
  tests: [
    {
      name: 'Terminal: a notice of a claude task is a toast on every open page and dismisses itself',
      fn: async (ctx) => {
        let board;
        try {
          await chooseDefaultMode(ctx, 'terminal');
          // A board page open before the task exists: it holds the page stream, as the user's other tabs do.
          board = await ctx.page.context().newPage();
          await board.goto(`${process.env.SMOKE_BASE_URL}/`, { waitUntil: 'domcontentloaded' });
          // The title of a task without one is the first line of its prompt.
          const prompt = `aviso-${tag}`;
          const id = await newClaudeTaskPage(ctx, `notice-${tag}`, prompt);
          ctx.assert(id, 'la tarea debe existir');
          // fake_claude.py prints its banner, then writes the notice to the events file of its hooks.
          const onTask = await waitForNoticeToast(ctx.page);
          const onBoard = await waitForNoticeToast(board);
          ctx.assert(onTask.includes(NOTICE_TEXT), `el toast de la tarea debe llevar el aviso: ${onTask}`);
          ctx.assert(onBoard.includes(NOTICE_TEXT), `el toast del tablero debe llevar el aviso: ${onBoard}`);
          ctx.assert(onTask.startsWith(`${prompt}: `), `el toast debe llevar el título de la tarea: ${onTask}`);
          await shot(ctx, '20-terminal-notice-toast');
          // The stack dismisses the toast after its timeout (8 s): it is gone on both pages.
          for (const page of [ctx.page, board]) {
            await page.locator(TOAST).filter({ hasText: NOTICE_TEXT }).first().waitFor({ state: 'detached', timeout: 20000 });
          }
        } finally {
          await shot(ctx, '21-state-before-restoring-chat-toast').catch(() => {});
          await board?.close().catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
  ],
};

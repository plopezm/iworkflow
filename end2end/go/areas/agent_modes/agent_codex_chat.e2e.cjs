// end2end/go/areas/agent_modes/agent_codex_chat.e2e.cjs
// The codex agent in chat mode (S9), against tests/fixtures/fake_codex.sh (IWF_CODEX_BIN). Its `app-server` subcommand is
// tests/fixtures/fake_codex_app_server.py, which follows the protocol of codex-cli 0.180.0 and never calls a model:
//   - A codex task created in chat mode streams the answer of its turn into the transcript (`eco <text>` -> `eco: <text>`),
//     and the turn is sent as turn/start over the app-server.
//   - A command approval asked by codex is a dialog of the transcript: «Sí» accepts it and the command is run.
//   - A btw question forks the chat thread (thread/fork, ephemeral, read-only): its answer is kept by the task and the chat
//     thread gets no turn of the question.
// The fake logs every request it receives to IWF_E2E_CODEX_APP_SERVER_LOG (set by run_go.sh), one JSON line each.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const { budget } = require('../../../wait_budget.cjs');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `agent-codex-chat-shots-${tag}`);
const APP_SERVER_LOG = process.env.IWF_E2E_CODEX_APP_SERVER_LOG || '';
// The create dialog of a task (the form that holds the workspace choice).
const CREATE = 'form:has(select[name=workspace_id]):visible';
const APPROVAL_TITLE = 'Permiso para ejecutar un comando';

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `codex-chat-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `codex chat ${prefix}\n`);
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

// The requests the fake app-server received, parsed one per line.
function appServerRequests() {
  if (!APP_SERVER_LOG) throw new Error('IWF_E2E_CODEX_APP_SERVER_LOG no está definido: run_go.sh debe exportarlo');
  if (!fs.existsSync(APP_SERVER_LOG)) return [];
  return fs.readFileSync(APP_SERVER_LOG, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line));
}

// The thread id of the turn that carries the prompt: the thread the task's chat is kept on.
function threadOfPrompt(prompt) {
  const turn = appServerRequests().find((request) => request.method === 'turn/start' && (request.params.input || []).some((part) => part.text === prompt));
  return turn ? turn.params.threadId : undefined;
}

// Waits until the fake has received a reply whose decision is the given one: the answer of a command approval. Polled until a
// deadline under the wait floor (a fixed count of rounds shrinks to nothing under load, as the call latency grows with it).
async function waitForDecision(decision) {
  const deadline = Date.now() + budget(15000);
  while (Date.now() < deadline) {
    if (appServerRequests().some((request) => request.result && request.result.decision === decision)) return;
    await new Promise((resolve) => setTimeout(resolve, 150));
  }
  throw new Error(`el app-server no recibió la decisión ${decision}`);
}

// Waits until the fake has received a request of the method whose params satisfy match. The runner is Node, not the page.
async function waitForRequest(method, match) {
  const deadline = Date.now() + budget(15000);
  while (Date.now() < deadline) {
    if (appServerRequests().some((request) => request.method === method && match(request.params || {}))) return;
    await new Promise((resolve) => setTimeout(resolve, 150));
  }
  throw new Error(`el app-server no recibió ${method} como se esperaba`);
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

// Creates a codex task in chat mode with the prompt, opens its page and starts the agent from there. Returns the task id.
// The task is created without starting: a start at creation lets the first answer come before the page's stream is open, and
// the stream has no replay, so the answer is lost (the same race as btw_pi, see createTask there).
async function createCodexChatTask(ctx, name, prompt) {
  await registerWorkspace(ctx, name);
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.getByLabel(/^Workspace/).selectOption({ label: `${name} (main)` });
  await ctx.page.locator(`${CREATE} input[name=show_advanced]`).check();
  await ctx.page.locator(`${CREATE} select[name=agent_runtime]`).selectOption('codex');
  await ctx.page.locator(`${CREATE} select[name=view_mode]`).selectOption('chat');
  await ctx.page.getByLabel('Prompt').fill(prompt);
  await ctx.page.getByLabel('Iniciar ahora').uncheck();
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
  // The page's stream is open (its response is awaited, registered before the load, and kept from being unhandled) before the
  // agent starts: the answer is then received by the page, not lost between its first render and the stream.
  const streamOpen = ctx.page.waitForResponse((r) => new URL(r.url()).pathname === '/api/tasks/events', { timeout: 20000 });
  streamOpen.catch(() => {});
  await ctx.goto(`/tasks/${id}`);
  await streamOpen;
  await ctx.page.getByRole('button', { name: 'Iniciar', exact: true }).first().click();
  return id;
}

module.exports = {
  name: 'agent_codex_chat',
  tests: [
    {
      name: 'A codex task in chat mode streams its answer from codex app-server',
      fn: async (ctx) => {
        const name = `codex-chat-${tag}`;
        const prompt = `eco ${tag}`;
        await createCodexChatTask(ctx, name, prompt);

        await ctx.page.getByText(`eco: ${tag}`).first().waitFor({ timeout: 25000 });
        ctx.assert((await ctx.page.locator('[data-composer-input]').count()) > 0, 'una tarea de codex en chat muestra el cuadro de mensaje');
        ctx.assert((await ctx.page.locator('[data-terminal-session]').count()) === 0, 'una tarea de codex en chat no abre la terminal');
        await waitForRequest('turn/start', (params) => (params.input || []).some((part) => part.text === prompt));
        await shot(ctx, '01-codex-chat-answer');
      },
    },
    {
      name: 'A command approval of codex is a dialog, and «Sí» runs the command',
      fn: async (ctx) => {
        const name = `codex-approval-${tag}`;
        await createCodexChatTask(ctx, name, `APROBAR ${tag}`);

        const dialog = ctx.page.locator('[data-dialog]', { hasText: APPROVAL_TITLE });
        const yes = dialog.getByRole('button', { name: 'Sí', exact: true }).first();
        await yes.waitFor({ timeout: 25000 });
        ctx.assert((await dialog.count()) > 0, 'el permiso de codex debía mostrarse como diálogo de la transcripción');
        await yes.click();

        await ctx.page.getByText(`fin: accept`).first().waitFor({ timeout: 20000 });
        // The fake logs the replies it receives: the decision of the confirmation is one of them.
        await waitForDecision('accept');
        await shot(ctx, '02-codex-approval-accepted');
      },
    },
    {
      name: 'A declined command approval answers decline, and codex carries on',
      fn: async (ctx) => {
        const name = `codex-decline-${tag}`;
        await createCodexChatTask(ctx, name, `RECHAZAR ${tag}`);

        const dialog = ctx.page.locator('[data-dialog]', { hasText: APPROVAL_TITLE });
        const no = dialog.getByRole('button', { name: 'No', exact: true }).first();
        await no.waitFor({ timeout: 25000 });
        await no.click();

        await ctx.page.getByText('fin: decline', { exact: true }).first().waitFor({ timeout: 20000 });
        await waitForDecision('decline');
      },
    },
    {
      name: 'Abortar ejecución interrupts the turn of codex and the task stays usable',
      fn: async (ctx) => {
        const name = `codex-stop-${tag}`;
        const prompt = `HANG ${tag}`;
        await createCodexChatTask(ctx, name, prompt);
        await waitForRequest('turn/start', (params) => (params.input || []).some((part) => part.text === prompt));

        await ctx.page.getByRole('tab', { name: 'Acciones' }).first().click();
        await ctx.page.getByRole('button', { name: 'Abortar ejecución' }).click();
        await waitForRequest('turn/interrupt', (params) => Boolean(params.threadId && params.turnId));
        ctx.assert((await ctx.page.locator('[data-composer-input]').count()) > 0, 'tras abortar, la tarea debe seguir con su cuadro de mensaje');
      },
    },
    {
      name: 'An unknown request of codex is refused, and the turn goes on',
      fn: async (ctx) => {
        const name = `codex-extra-${tag}`;
        await createCodexChatTask(ctx, name, `EXTRA ${tag}`);

        await ctx.page.getByText('rechazado', { exact: true }).first().waitFor({ timeout: 25000 });
        // The refusal is a JSON-RPC error with the method-not-found code, sent back as the reply to the request.
        ctx.assert(
          appServerRequests().some((request) => request.error && request.error.code === -32601),
          'la petición desconocida de codex debía responderse con un error method-not-found',
        );
      },
    },
    {
      name: 'Reanudar agente reopens the codex thread of the task',
      fn: async (ctx) => {
        const name = `codex-resume-${tag}`;
        const prompt = `eco R${tag}`;
        await createCodexChatTask(ctx, name, prompt);
        await ctx.page.getByText(`eco: R${tag}`).first().waitFor({ timeout: 25000 });
        const threadId = threadOfPrompt(prompt);
        ctx.assert(threadId, 'el turno no llevó el identificador del hilo');

        // The page was started from the Iniciar button and never reloaded: its status badge and its actions follow the page
        // stream. The badge leaves "Arrancando" and the Acciones tab offers Finalizar, with no reload.
        await ctx.page.waitForFunction(() => {
          const badge = document.querySelector('[id^="task-status-"][hx-get*="/status?"]');
          return Boolean(badge) && !badge.textContent.includes('Arrancando');
        }, null, { timeout: 25000 });
        await ctx.page.getByRole('tab', { name: 'Acciones' }).first().click();
        await ctx.page.getByRole('button', { name: 'Finalizar' }).first().waitFor({ timeout: 25000 });
        await shot(ctx, '03a-codex-live-finish');
        // Finish the task (it leaves the live state), then resume it: the thread id saved for the task is reopened.
        await ctx.page.getByRole('button', { name: 'Finalizar' }).first().click();
        await ctx.page.locator('[data-task-finish] button[type="submit"]').click();
        await ctx.page.getByText('Pendiente de revisión').first().waitFor({ timeout: 25000 });

        await ctx.page.getByRole('tab', { name: 'Acciones' }).first().click();
        await ctx.page.getByRole('button', { name: 'Reanudar agente' }).click();
        await waitForRequest('thread/resume', (params) => params.threadId === threadId);
        await shot(ctx, '03-codex-resumed');
      },
    },
    {
      name: 'A btw question of a codex chat is answered on a fork of its thread, and the chat thread gets no turn of it',
      fn: async (ctx) => {
        const name = `codex-btw-${tag}`;
        const prompt = `eco B${tag}`;
        const id = await createCodexChatTask(ctx, name, prompt);
        await ctx.page.getByText(`eco: B${tag}`).first().waitFor({ timeout: 25000 });
        const threadId = threadOfPrompt(prompt);
        ctx.assert(threadId, 'el turno no llevó el identificador del hilo');

        // The question goes through the same route the composer uses: a form with the message.
        const question = `eco btw ${tag}`;
        const posted = await ctx.page.evaluate(async ({ taskId, message }) => {
          const body = new URLSearchParams({ message });
          const res = await fetch(`/tasks/${taskId}/btw`, { method: 'POST', body, headers: { 'Content-Type': 'application/x-www-form-urlencoded' } });
          return { status: res.status, text: await res.text() };
        }, { taskId: id, message: question });
        ctx.assert(posted.status === 200, `la pregunta btw debía aceptarse y llegó ${posted.status}`);
        // The answer comes back as a link to the tab of the question, which is where the answer is shown.
        const questionId = (posted.text.match(/\/tasks\/[^/"'\s<>]+\/questions\/([^"'\s<>\/]+)/) || [])[1];
        ctx.assert(questionId, 'la respuesta a la pregunta btw no enlazó su pestaña');

        await waitForRequest('thread/fork', (params) => params.threadId === threadId && params.ephemeral === true && params.sandbox === 'read-only');
        await waitForRequest('turn/start', (params) => params.threadId !== threadId && (params.input || []).some((part) => String(part.text || '').endsWith(question)));

        // The answer of the fork is kept by the task and shown in the body of its question (what its tab refreshes).
        let shown = false;
        const shownDeadline = Date.now() + budget(15000);
        while (!shown && Date.now() < shownDeadline) {
          const tab = await ctx.page.evaluate(async ({ taskId, qid }) => (await fetch(`/tasks/${taskId}/question-body/${qid}`)).text(), { taskId: id, qid: questionId });
          shown = tab.includes(`eco: btw ${tag}`);
          if (!shown) await new Promise((resolve) => setTimeout(resolve, 150));
        }
        ctx.assert(shown, 'la respuesta del fork btw no llegó a la tarea');

        const chatTurns = appServerRequests().filter((request) => request.method === 'turn/start' && request.params.threadId === threadId);
        ctx.assert(chatTurns.length === 1, `el hilo del chat solo debía recibir su turno, recibió ${chatTurns.length}`);
      },
    },
  ],
};

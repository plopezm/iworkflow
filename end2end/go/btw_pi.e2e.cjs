// end2end/go/btw_pi.e2e.cjs
// btw on a pi task (odd/tasks/btw-pi-runtime.md T6, S1-S3, S7): a read-only side question forked from the session of a
// pi task. The fake pi (end2end/go/fake_pi.py) reports the session file at start, as pi does, and answers a fork with a
// fixed answer, slowly, in pi's JSON records. It logs every fork and every prompt of the main agent in $HOME/fake-pi-calls.log:
// the suite reads that log to prove that the question reaches the fork with the read-only tools and never the main agent.
// Each test creates its own workspace and task. Spanish UI. Covers `/btw ` (S1), the streamed answer with its token usage
// (S3), Actions → Preguntas btw with the answer tab (S1), and a task that names no agent, on the default agent pi (S7).
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `btw-pi-shots-${tag}`);
const BASE = process.env.SMOKE_BASE_URL;

// Fixed by end2end/go/fake_pi.py (FORK_CHUNKS) and its usage (900 input + 300 output tokens).
const ANSWER = 'Respuesta btw de prueba del fork.';
const TOKENS_LABEL = /Solo lectura · 1,2k tokens aparte/;
// The runner stores gentle-shell as the default agent (run_go.sh); the default test changes it and puts it back.
const RESTORED_DEFAULT = 'gentle-shell';

const CREATE = 'form:has(select[name=workspace_id]):visible';
const COMPOSER = '[data-composer]';
const MAIN_INPUT = '[data-composer-input]';
const ENTRY = 'a[data-dock-path$="/questions"]';
const LIST = '[id^="btw-questions-list"]';
const BTW_FORM = '[data-btw-form]';
const BTW_INPUT = '[data-btw-input]';
const BTW_EXIT = '[data-btw-exit]';
const REGION = '[data-btw-region]';
const DOCK_TAB = '[data-dock-tab-button]';

// The calls the fake pi logged: forks (role "fork") and the prompts of the main agent (role "main").
function calls() {
  const file = path.join(process.env.HOME || '', 'fake-pi-calls.log');
  if (!fs.existsSync(file)) return [];
  return fs.readFileSync(file, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line));
}
const forkCalls = (marker) => calls().filter((c) => c.role === 'fork' && c.message.includes(marker));
const mainCalls = (marker) => calls().filter((c) => c.role === 'main' && c.message.includes(marker));

// A real git repo with README.md on main, for a workspace of its own.
function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `btw-pi-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `btw pi ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

async function registerWorkspace(ctx, name) {
  const dir = uniqueGitRepo(name);
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
}

// Creates a task that starts at once and opens its page. With a runtime, the create dialog picks it; without one the task
// names no agent and runs the default agent. The task is found by its prompt, as the other suites do.
async function createTask(ctx, name, { runtime } = {}) {
  await registerWorkspace(ctx, name);
  const prompt = `btw-pi-${name}-${tag}`;
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${name} (main)` });
  if (runtime) {
    await ctx.page.locator(`${CREATE} input[name=show_advanced]`).check();
    const agentSelect = ctx.page.locator(`${CREATE} select[name=agent_runtime]`);
    await agentSelect.waitFor({ state: 'visible', timeout: 10000 });
    await Promise.all([
      ctx.page.waitForResponse((r) => r.url().includes('/board/tasks/agent-options')),
      agentSelect.selectOption(runtime),
    ]);
  }
  await ctx.page.locator(`${CREATE} textarea[name=prompt]`).fill(prompt);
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
  ctx.assert(id, `no se obtuvo el id de la tarea ${name}`);
  await ctx.goto(`/tasks/${id}`);
  return { id, prompt };
}

// A pi task whose first answer is in the transcript: the main agent is up and the composer takes a btw question.
async function piTaskPage(ctx, name, options) {
  const task = await createTask(ctx, name, options);
  await ctx.page.locator('.transcript').getByText(`eco: ${task.prompt}`).waitFor({ timeout: 20000 });
  await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
  return task;
}

// Enters the btw mode by typing "/btw " alone at the start of the message box.
async function openBtw(ctx) {
  const input = ctx.page.locator(MAIN_INPUT).first();
  await input.fill('');
  await input.pressSequentially('/btw ');
  await ctx.page.locator(BTW_FORM).first().waitFor({ state: 'visible', timeout: 5000 });
}

// Sends a question from the btw field with Enter and waits for the answer of the POST.
async function askFromComposer(ctx, question) {
  await ctx.page.locator(BTW_INPUT).fill(question);
  const [response] = await Promise.all([
    ctx.page.waitForResponse((r) => r.request().method() === 'POST' && /\/tasks\/[^/]+\/btw$/.test(new URL(r.url()).pathname)),
    ctx.page.locator(BTW_INPUT).press('Enter'),
  ]);
  ctx.assert(response.status() === 200, `POST /btw respondió ${response.status()}`);
}

// Waits until the answer is complete: the text is there, the caret is gone and the thread no longer polls.
async function waitAnswerDone(ctx) {
  const region = ctx.page.locator(REGION);
  await region.locator('[data-btw-answer]', { hasText: ANSWER }).waitFor({ timeout: 20000 });
  await region.locator('.btw-caret').waitFor({ state: 'detached', timeout: 10000 });
  await ctx.page.waitForFunction(
    () => !document.querySelector('[data-btw-region]')?.hasAttribute('hx-trigger'),
    null,
    { timeout: 5000 },
  );
}

// Opens the list of the questions from the Actions entry, and waits until it shows.
async function openList(ctx) {
  await ctx.page.locator(ENTRY).first().click();
  await ctx.page.locator(LIST).filter({ visible: true }).first().waitFor({ state: 'visible', timeout: 15000 });
}

const cardOf = (ctx, question) => ctx.page.locator('a[data-dock-path*="/questions/"]').filter({ hasText: question }).first();

// Sets the default agent: the one a task that names no agent runs. It is the value of the agent bar.
async function setDefaultAgent(ctx, runtime) {
  const response = await ctx.page.request.post(`${BASE}/agent-settings/runtime`, { form: { value: runtime } });
  ctx.assert(response.ok(), `no se pudo fijar el agente por defecto ${runtime}: ${response.status()}`);
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file, fullPage: false });
  console.log(`  📸 ${file}`);
  return file;
}

module.exports = {
  name: 'btw_pi',
  tests: [
    {
      name: 'btw pi: "/btw " abre el modo, la respuesta llega en streaming con sus tokens y el agente principal no ve la pregunta',
      fn: async (ctx) => {
        const task = await piTaskPage(ctx, `btw-pi-ask-${tag}`, { runtime: 'pi' });
        const question = `¿Qué cambió en pi ${tag}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, question);
        // The answer streams: its caret is visible while the text grows, then the answer is complete.
        await ctx.page.locator(REGION).locator('.btw-caret').waitFor({ state: 'visible', timeout: 10000 });
        await waitAnswerDone(ctx);
        await ctx.page.getByText(TOKENS_LABEL).first().waitFor({ state: 'visible', timeout: 5000 });

        const forks = forkCalls(question);
        ctx.assert(forks.length === 1, `debe haber un fork con la pregunta: ${forks.length}`);
        const args = forks[0].args;
        ctx.assert(args.includes('--fork') && args.includes('--mode'), `el fork no usa --fork y --mode: ${args.join(' ')}`);
        ctx.assert(args[args.indexOf('--tools') + 1] === 'read,grep,find,ls', `las herramientas del fork no son solo lectura: ${args.join(' ')}`);
        ctx.assert(args.includes('-ne') && args.includes('-ns'), `el fork carga extensiones o skills: ${args.join(' ')}`);
        ctx.assert(!args.some((a) => a.includes(question)), 'la pregunta no va en la línea de comandos');
        ctx.assert(mainCalls(question).length === 0, 'el agente principal recibió la pregunta');
        ctx.assert(await ctx.page.locator('.transcript').getByText(question).count() === 0, 'la pregunta aparece en la conversación');
        await shot(ctx, 'btw-pi-1-streamed');
        ctx.assert(task.id, 'la tarea existe');
      },
    },
    {
      name: 'btw pi: Acciones → Preguntas btw lista la pregunta respondida y su pestaña muestra la respuesta',
      fn: async (ctx) => {
        await piTaskPage(ctx, `btw-pi-list-${tag}`, { runtime: 'pi' });
        const question = `¿Lista de pi ${tag}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, question);
        await waitAnswerDone(ctx);

        await openList(ctx);
        await cardOf(ctx, question).getByText('Respondida').first().waitFor({ timeout: 10000 });
        const before = await ctx.page.locator(DOCK_TAB).count();
        await cardOf(ctx, question).click();
        const body = ctx.page.locator('[id^="btw-question-body"]').filter({ visible: true }).first();
        await body.getByText(ANSWER).first().waitFor({ timeout: 10000 });
        ctx.assert(await ctx.page.locator(DOCK_TAB).count() === before + 1, 'debe abrirse exactamente una pestaña nueva con la respuesta');
        await shot(ctx, 'btw-pi-2-answer-tab');
      },
    },
    {
      name: 'btw pi: una tarea que no nombra agente usa el agente por defecto, pi, y ofrece btw',
      fn: async (ctx) => {
        // The task is created with no runtime: it names no agent and runs the default one. The default is pi for this test
        // and is put back to gentle-shell afterwards, whatever happens.
        await ctx.goto('/');
        await setDefaultAgent(ctx, 'pi');
        try {
          await piTaskPage(ctx, `btw-pi-default-${tag}`, {});
          const question = `¿Agente por defecto ${tag}?`;
          await openBtw(ctx);
          await askFromComposer(ctx, question);
          await waitAnswerDone(ctx);
          ctx.assert(forkCalls(question).length === 1, 'la tarea sin agente debe bifurcar la sesión de pi');
          await shot(ctx, 'btw-pi-3-default-agent');
        } finally {
          await setDefaultAgent(ctx, RESTORED_DEFAULT);
        }
      },
    },
  ],
};

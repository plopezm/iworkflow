// end2end/go/areas/chat/btw_thread.e2e.cjs
// The btw side questions of a claude task (odd/tasks/btw.md): a read-only question forked from the session of the task.
// The fake claude (tests/fixtures/fake_claude.py) answers a fork with a fixed stream-json answer, slowly, and logs every
// fork and every message the main agent receives in $HOME/fake-claude-calls.log: the suite reads that log to prove that a
// question never reaches the main agent. Each question opens its answer in a tab of its own (the dock), so the chat never
// shows a btw thread. Each test creates its own workspace and task. Spanish UI.
// Covers the composer's btw mode (entries, Salir, Esc), the answer tab (streamed, then polling stops), the isolation from
// the main conversation, that leaving the mode cancels nothing, that a reload keeps the question, that the answer tab has
// no copy or send buttons, that a runtime without btw is not offered it, and the mobile layout.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `btw-shots-${tag}`);

// Fixed by tests/fixtures/fake_claude.py (FORK_CHUNKS).
const ANSWER = 'Respuesta btw de prueba del fork.';

const CREATE = 'form:has(select[name=workspace_id]):visible';
const COMPOSER = '[data-composer]';
const MAIN_INPUT = '[data-composer-input]';
const MAIN_SEND = '[data-composer-send]';
// The composer has no /btw button (odd/tasks/btw-actions-list.md L6): these match nothing, and a test checks it.
const ENTRY = '[data-btw-entry]';
const ENTRY_ROW = '.btw-entry-row';
const MAIN_INPUT_FOCUSED = () => document.activeElement?.matches('[data-composer-input]') === true;
const BTW_FORM = '[data-btw-form]';
const BTW_INPUT = '[data-btw-input]';
const BTW_ASK = '[data-btw-form] button[type=submit]';
const BTW_EXIT = '[data-btw-exit]';
// The composer's own result: a hidden link to the tab of the question, never the answer.
const RESULT = '[data-btw-result]';
// The inline thread the chat used to show: no element of it may exist any more.
const REGION_THREAD = '[data-btw-region], .btw-thread, [data-btw-slot]';
const DOCK_TAB = '[data-dock-tab-button]';
const QUESTION_BODY = '[id^="btw-question-body"]';
const LIST_ENTRY = 'a[data-dock-path$="/questions"]';
const LIST = '[id^="btw-questions-list"]';
const CARD = 'a[data-dock-path*="/questions/"]';

// The calls the fake agent logged: forks (role "fork") and the messages of the main agent (role "main").
function calls() {
  const file = path.join(process.env.HOME || '', 'fake-claude-calls.log');
  if (!fs.existsSync(file)) return [];
  return fs.readFileSync(file, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line));
}
const mainCalls = (marker) => calls().filter((c) => c.role === 'main' && c.message.includes(marker));
const forkCalls = (marker) => calls().filter((c) => c.role === 'fork' && c.message.includes(marker));

// The dock truncates a question title at 40 runes: a prefix of the question finds its tab and its card.
const titleOf = (question) => question.slice(0, 25);
const tabOf = (ctx, question) => ctx.page.locator(DOCK_TAB).filter({ hasText: titleOf(question) }).first();
const cardOf = (ctx, question) => ctx.page.locator(CARD).filter({ hasText: titleOf(question) }).first();
// The answer of the question that shows: the body of the active tab.
const visibleBody = (ctx) => ctx.page.locator(QUESTION_BODY).filter({ visible: true }).first();

// A real git repo with README.md on main, for a workspace of its own.
function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `btw-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `btw ${prefix}\n`);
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

// Creates a task that starts at once, with the runtime of the create dialog when given (the default one when absent),
// and opens its page. The task is found by its prompt, as the other suites do. Returns the task id and the prompt.
async function createTask(ctx, name, { runtime } = {}) {
  await registerWorkspace(ctx, name);
  const prompt = `btw-${name}-${tag}`;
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

// A claude task whose first answer is in the transcript: the main agent is up and the composer offers btw.
async function claudeTaskPage(ctx, name) {
  const task = await createTask(ctx, name, { runtime: 'claude' });
  await ctx.page.locator('.transcript').getByText(`eco: ${task.prompt}`).waitFor({ timeout: 20000 });
  await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
  return task;
}

// The question's tab takes the page while it is shown. The task's own tab brings back its composer, found by the start of
// the prompt, which the dock truncates the same way.
async function backToTaskPage(ctx, task) {
  await ctx.page.locator(DOCK_TAB).filter({ hasText: task.prompt.slice(0, 25) }).first().click();
  await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
}

const modeOf = (ctx) => ctx.page.locator(COMPOSER).first().getAttribute('data-btw-mode');

async function waitMode(ctx, value) {
  await ctx.page.waitForFunction(
    (v) => document.querySelector('[data-composer][data-btw-mode]')?.dataset.btwMode === v,
    value,
    { timeout: 5000 },
  );
}

// Enters the btw mode the way the composer offers it: a "/btw " typed alone at the start of the message box.
async function openBtw(ctx) {
  const input = ctx.page.locator(MAIN_INPUT).first();
  await input.fill('');
  await input.pressSequentially('/btw ');
  await ctx.page.locator(BTW_FORM).waitFor({ state: 'visible', timeout: 5000 });
}

// Sends a question from the btw field with Enter. The answer of the POST is a link that opens the question's tab.
async function ask(ctx, question) {
  await ctx.page.locator(`${COMPOSER} ${BTW_INPUT}`).fill(question);
  const [response] = await Promise.all([
    ctx.page.waitForResponse((r) => r.request().method() === 'POST' && /\/tasks\/[^/]+\/btw$/.test(new URL(r.url()).pathname)),
    ctx.page.locator(`${COMPOSER} ${BTW_INPUT}`).press('Enter'),
  ]);
  ctx.assert(response.status() === 200, `POST /btw respondió ${response.status()}`);
}

// Waits until the answer in the question's tab is complete: the text is there and the caret is gone.
async function waitAnswerDone(ctx) {
  const body = visibleBody(ctx);
  await body.getByText(ANSWER).first().waitFor({ timeout: 20000 });
  await body.locator('.btw-caret').waitFor({ state: 'detached', timeout: 10000 });
}

// Counts the GET requests the tab makes for the answer of a question: the polls of a streaming answer.
function trackPolls(ctx) {
  let count = 0;
  ctx.page.on('request', (r) => {
    if (r.method() === 'GET' && new URL(r.url()).pathname.includes('/question-body/')) count += 1;
  });
  return () => count;
}

async function openList(ctx) {
  await ctx.page.locator(LIST_ENTRY).first().click();
  await ctx.page.locator(LIST).filter({ visible: true }).first().waitFor({ state: 'visible', timeout: 15000 });
}

async function box(locator) {
  const b = await locator.boundingBox();
  if (!b) throw new Error(`sin caja visible: ${locator}`);
  return b;
}

async function assertTouch(ctx, locator, what) {
  const b = await box(locator);
  ctx.assert(b.height >= 44, `${what} mide ${b.height.toFixed(1)}px de alto (mínimo 44)`);
  return b;
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  await ctx.page.screenshot({ path: path.join(SHOTS, `${name}.png`), fullPage: false });
}

module.exports = {
  tests: [
    {
      name: 'btw entry: the composer has no /btw button; typing "/btw " and Alt+B switch it to Modo btw, Esc returns the focus to the message box',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-entry-${tag}`);
        await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible' });
        ctx.assert((await modeOf(ctx)) === 'off', 'el composer empieza fuera del modo btw');
        ctx.assert(await ctx.page.locator(ENTRY).count() === 0, 'el composer muestra un botón /btw');
        ctx.assert(await ctx.page.locator(ENTRY_ROW).count() === 0, 'queda la fila vacía del botón /btw');

        // 1. "/btw " typed alone at the start of the message box.
        await openBtw(ctx);
        await waitMode(ctx, 'on');
        await ctx.page.getByText('Modo btw', { exact: true }).waitFor({ state: 'visible' });
        await ctx.page.getByText('Solo lectura. El agente no verá estos mensajes.').waitFor({ state: 'visible' });
        await ctx.page.locator(BTW_EXIT).getByText('Salir').waitFor({ state: 'visible' });
        await ctx.page.locator(BTW_EXIT).click();
        await waitMode(ctx, 'off');

        // 2. Typing "/btw " in the message box moves the rest of the text to the btw field.
        await ctx.page.locator(MAIN_INPUT).fill('/btw ¿Qué toca el fichero?');
        await waitMode(ctx, 'on');
        ctx.assert((await ctx.page.locator(`${COMPOSER} ${BTW_INPUT}`).inputValue()) === '¿Qué toca el fichero?', 'el texto tras /btw no llegó al campo btw');
        ctx.assert((await ctx.page.locator(MAIN_INPUT).inputValue()) === '', 'el mensaje principal conserva el /btw');
        await ctx.page.keyboard.press('Escape');
        await waitMode(ctx, 'off');
        ctx.assert(await ctx.page.evaluate(MAIN_INPUT_FOCUSED), 'Esc no devuelve el foco a la caja del mensaje');

        // 3. Alt+B from the message box.
        await ctx.page.locator(MAIN_INPUT).focus();
        await ctx.page.keyboard.press('Alt+KeyB');
        await waitMode(ctx, 'on');
        await ctx.page.locator(BTW_EXIT).click();
        await waitMode(ctx, 'off');
      },
    },
    {
      name: 'btw question: opens its own tab, the answer streams there, polling stops when done, and the chat shows no thread',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-tab-${tag}`);
        const polls = trackPolls(ctx);
        const transcript = ctx.page.locator('.transcript');
        await openBtw(ctx);
        const question = `¿Qué archivos toca esta tarea? ${tag}`;
        const tabsBefore = await ctx.page.locator(DOCK_TAB).count();
        await ask(ctx, question);

        // The answer link of the composer opens the tab of the question, and only that tab is added.
        await tabOf(ctx, question).waitFor({ state: 'visible', timeout: 10000 });
        ctx.assert(await ctx.page.locator(DOCK_TAB).count() === tabsBefore + 1, 'la pregunta debe abrir exactamente una pestaña nueva');
        const body = visibleBody(ctx);
        ctx.assert((await body.locator('.btw-q').textContent()).trim() === question, 'la pregunta no aparece en su pestaña');

        // The answer streams in the tab: the caret shows while it is written, and the tab polls for it.
        await body.locator('.btw-caret').waitFor({ state: 'visible', timeout: 5000 });
        await waitAnswerDone(ctx);
        await body.getByText('Respondida').first().waitFor({ state: 'visible', timeout: 5000 });
        ctx.assert(polls() > 0, 'la pestaña no sondeó mientras streameaba la respuesta');

        // Polling stops once the answer is done.
        await ctx.page.waitForTimeout(2500);
        const settled = polls();
        await ctx.page.waitForTimeout(2500);
        ctx.assert(polls() === settled, `la pestaña sigue sondeando tras terminar (${settled} → ${polls()})`);

        // The chat and the composer show no thread: the answer lives in its tab.
        ctx.assert(await ctx.page.locator(REGION_THREAD).count() === 0, 'la conversación muestra un hilo btw');
        ctx.assert(!(await transcript.textContent()).includes(question), 'la pregunta btw aparece en la conversación');
        ctx.assert(!(await transcript.textContent()).includes(ANSWER), 'la respuesta btw aparece en la conversación');
        ctx.assert(await ctx.page.locator(RESULT).getByText(ANSWER).count() === 0, 'la respuesta se muestra en la caja del composer');
        ctx.assert(task.id, 'la tarea existe');
        await shot(ctx, 'btw-tab-desktop');
      },
    },
    {
      name: 'btw isolation: the fork gets the question with its session, the main agent never does',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-isolated-${tag}`);
        await openBtw(ctx);
        const question = `pregunta secreta ${tag}`;
        await ask(ctx, question);
        await waitAnswerDone(ctx);
        // The fork answered the question, and the main agent was not sent it.
        ctx.assert(forkCalls(question).length >= 1, 'el fork no recibió la pregunta');
        // The fork resumes the session the main agent reported (the fake reports "s1"), not the latest one of the folder.
        const argvs = forkCalls(question).map((c) => c.argv);
        ctx.assert(argvs.some((argv) => argv.includes('--resume=s1') && argv.includes('--fork-session')), `el fork no reanudó la sesión de la tarea: ${JSON.stringify(argvs)}`);
        ctx.assert(mainCalls(question).length === 0, 'el agente principal recibió la pregunta btw');
        ctx.assert(mainCalls(ANSWER).length === 0, 'la respuesta btw llegó al agente principal');
      },
    },
    {
      name: 'btw ask before htmx binds: Enter in the ask box neither reloads the page nor puts the question in the URL',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-nohtmx-${tag}`);
        await openBtw(ctx);
        // htmx binds the btw form with its listeners. The same markup without them is the form before htmx binds it: it
        // has no action, so a native submit used to send the question as a GET, reloading the page with it in the URL.
        await ctx.page.evaluate(() => {
          const form = document.querySelector('[data-composer] [data-btw-form]');
          form.replaceWith(form.cloneNode(true));
        });
        const question = `pregunta sin htmx ${tag}`;
        const before = ctx.page.url();
        await ctx.page.locator(`${COMPOSER} ${BTW_INPUT}`).fill(question);
        // A native submit starts only when nothing cancels the event, so the event itself tells whether the page navigates.
        await ctx.page.evaluate(() => {
          window.addEventListener('submit', (e) => { window.__submitCancelled = e.defaultPrevented; });
        });
        await ctx.page.locator(`${COMPOSER} ${BTW_INPUT}`).press('Enter');
        await ctx.page.waitForFunction(() => window.__submitCancelled !== undefined);
        ctx.assert(await ctx.page.evaluate(() => window.__submitCancelled), 'el envío nativo no se canceló');
        ctx.assert(ctx.page.url() === before, `Enter cambió la dirección a ${ctx.page.url()}`);
        ctx.assert(!ctx.page.url().includes('message='), 'la pregunta llegó a la dirección de la página');
        ctx.assert(await ctx.page.locator(`${COMPOSER} ${BTW_INPUT}`).inputValue() === question, 'la pregunta debe seguir en la caja');
        ctx.assert(forkCalls(question).length === 0, 'el fork no debe recibir una pregunta que no se envió');
      },
    },
    {
      name: 'btw leaving: Salir leaves the btw mode and cancels nothing: the question tab stays',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-salir-${tag}`);
        await openBtw(ctx);
        const question = `pregunta salir ${tag}`;
        await ask(ctx, question);
        await waitAnswerDone(ctx);
        await backToTaskPage(ctx, task);
        await ctx.page.locator(BTW_EXIT).click();
        await waitMode(ctx, 'off');
        ctx.assert(await ctx.page.locator(BTW_FORM).first().isHidden(), 'el formulario btw sigue visible fuera del modo');
        await tabOf(ctx, question).waitFor({ state: 'visible', timeout: 5000 });
      },
    },
    {
      name: 'btw leaving: Esc leaves the btw mode and cancels nothing: the question tab stays',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-esc-${tag}`);
        await openBtw(ctx);
        const question = `pregunta esc ${tag}`;
        await ask(ctx, question);
        await waitAnswerDone(ctx);
        await backToTaskPage(ctx, task);
        await ctx.page.locator(`${COMPOSER} ${BTW_INPUT}`).focus();
        await ctx.page.keyboard.press('Escape');
        await waitMode(ctx, 'off');
        await tabOf(ctx, question).waitFor({ state: 'visible', timeout: 5000 });
      },
    },
    {
      name: 'btw reload: after a reload the chat shows no thread, and the question is still listed with its answer',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-reload-${tag}`);
        await openBtw(ctx);
        const question = `pregunta recarga ${tag}`;
        await ask(ctx, question);
        await waitAnswerDone(ctx);
        await ctx.goto(`/tasks/${task.id}`);
        await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
        ctx.assert(await ctx.page.locator(REGION_THREAD).count() === 0, 'tras recargar la conversación muestra un hilo btw');
        ctx.assert(await ctx.page.locator(RESULT).getByText(ANSWER).count() === 0, 'tras recargar la respuesta aparece en la caja del composer');
        await openList(ctx);
        await cardOf(ctx, question).getByText('Respondida').first().waitFor({ timeout: 10000 });
      },
    },
    {
      name: 'btw answer tab: no copy and no send-to-agent buttons; the answer is only read there',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-buttons-${tag}`);
        await openBtw(ctx);
        const question = `pregunta sin botones ${tag}`;
        await ask(ctx, question);
        await waitAnswerDone(ctx);
        const body = visibleBody(ctx);
        ctx.assert(await body.getByRole('button', { name: 'Copiar' }).count() === 0, 'la pestaña de la respuesta tiene un botón Copiar');
        ctx.assert(await body.getByRole('button', { name: 'Enviar al agente…' }).count() === 0, 'la pestaña de la respuesta tiene un botón Enviar al agente');
        ctx.assert(await ctx.page.locator('[data-btw-discard], [data-btw-copy], [data-btw-send]').count() === 0, 'quedan botones del hilo retirado');
        // Sending nothing: the answer tab sends no message to the main agent or to the fork.
        ctx.assert(mainCalls(ANSWER).length === 0, 'la respuesta llegó al agente principal');
      },
    },
    {
      name: 'btw is not offered by runtimes without it: no /btw entry, no btw form, Alt+B does nothing (cursor; pi and gentle-shell offer it, see btw_pi)',
      fn: async (ctx) => {
        const label = `btw-none-cursor-${tag}`;
        await createTask(ctx, label, { runtime: 'cursor' });
        await ctx.page.locator(COMPOSER).first().waitFor({ state: 'attached', timeout: 20000 });
        ctx.assert(await ctx.page.locator(ENTRY).count() === 0, `${label}: aparece el botón /btw`);
        ctx.assert(await ctx.page.locator(BTW_FORM).count() === 0, `${label}: aparece el formulario btw`);
        ctx.assert((await ctx.page.locator(COMPOSER).first().getAttribute('data-btw-mode')) === null, `${label}: el composer tiene modo btw`);
        await ctx.page.locator(MAIN_INPUT).focus();
        await ctx.page.keyboard.press('Alt+KeyB');
        ctx.assert(await ctx.page.locator(BTW_FORM).count() === 0, `${label}: Alt+B abre el modo btw`);
      },
    },
    {
      name: 'btw on mobile (390x844): touch targets are at least 44px, the answer tab fits and nothing overflows horizontally',
      fn: async (ctx) => {
        // The task is created on the desktop viewport; the mobile one is set for the page that is tested.
        const task = await createTask(ctx, `btw-mobile-${tag}`, { runtime: 'claude' });
        await ctx.page.locator('.transcript').getByText(`eco: ${task.prompt}`).waitFor({ timeout: 20000 });
        await ctx.page.setViewportSize({ width: 390, height: 844 });
        await ctx.goto(`/tasks/${task.id}`);
        await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });

        // The composer has no /btw button: on a phone the only composer entry is a "/btw " typed in the message box.
        ctx.assert(await ctx.page.locator(ENTRY).count() === 0, 'en móvil el composer muestra un botón /btw');
        await ctx.page.locator(MAIN_INPUT).first().waitFor({ state: 'visible', timeout: 5000 });
        await openBtw(ctx);
        await waitMode(ctx, 'on');
        await assertTouch(ctx, ctx.page.locator(BTW_EXIT), 'el botón Salir');
        await assertTouch(ctx, ctx.page.locator(BTW_ASK), 'el botón Preguntar');
        const question = `pregunta movil ${tag}`;
        await ask(ctx, question);
        await waitAnswerDone(ctx);

        const overflow = await ctx.page.evaluate(() => ({
          scroll: document.documentElement.scrollWidth,
          client: document.documentElement.clientWidth,
        }));
        ctx.assert(overflow.scroll <= overflow.client, `la página se desborda en horizontal: ${overflow.scroll}px > ${overflow.client}px`);
        const bodyBox = await box(visibleBody(ctx));
        ctx.assert(bodyBox.x >= 0 && bodyBox.x + bodyBox.width <= 390.5, `la pestaña de la respuesta se sale del móvil: x=${bodyBox.x}, ancho=${bodyBox.width}`);
        await shot(ctx, 'btw-tab-mobile');
      },
    },
  ],
};

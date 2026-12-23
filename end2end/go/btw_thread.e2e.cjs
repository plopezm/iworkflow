// end2end/go/btw_thread.e2e.cjs
// The btw thread ("hilo fantasma", odd/tasks/btw.md T6): a read-only side question forked from the session of a claude
// task. The fake claude (tests/fixtures/fake_claude.py) answers a fork with a fixed stream-json answer, slowly, and logs
// every fork and every message the main agent receives in $HOME/fake-claude-calls.log: the suite reads that log to prove
// that a question never reaches the main agent. Each test creates its own workspace and task. Spanish UI.
// Covers S3 (touch targets, mobile), S4 (look and texts of the thread), S5 (composer mode: entries, Salir, Esc),
// S7 (ephemeral thread: discard, reload, send to agent only fills the composer), S8 (no entry for runtimes without btw).
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `btw-shots-${tag}`);

// Fixed by tests/fixtures/fake_claude.py (FORK_CHUNKS) and its usage (900 input + 300 output tokens).
const ANSWER = 'Respuesta btw de prueba del fork.';
const TOKENS_LABEL = /Solo lectura · 1,2k tokens aparte/;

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
const REGION = '[data-btw-region]';
const DISCARD = '[data-btw-discard]';
const SEND = '[data-btw-send]';
const COPY = '[data-btw-copy]';


// The calls the fake agent logged: forks (role "fork") and the messages of the main agent (role "main").
function calls() {
  const file = path.join(process.env.HOME || '', 'fake-claude-calls.log');
  if (!fs.existsSync(file)) return [];
  return fs.readFileSync(file, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line));
}
const mainCalls = (marker) => calls().filter((c) => c.role === 'main' && c.message.includes(marker));
const forkCalls = (marker) => calls().filter((c) => c.role === 'fork' && c.message.includes(marker));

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

// A claude task whose first answer is in the transcript: the main agent is up and the btw entry shows.
async function claudeTaskPage(ctx, name) {
  const task = await createTask(ctx, name, { runtime: 'claude' });
  await ctx.page.locator('.transcript').getByText(`eco: ${task.prompt}`).waitFor({ timeout: 20000 });
  await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
  return task;
}

const modeOf = (ctx) => ctx.page.locator(COMPOSER).first().getAttribute('data-btw-mode');

async function waitMode(ctx, value) {
  await ctx.page.waitForFunction(
    (v) => document.querySelector('[data-composer][data-btw-mode]')?.dataset.btwMode === v,
    value,
    { timeout: 5000 },
  );
}

// Enters the btw mode the way the composer offers it now: a "/btw " typed alone at the start of the message box.
async function openBtw(ctx) {
  const input = ctx.page.locator(MAIN_INPUT).first();
  await input.fill('');
  await input.pressSequentially('/btw ');
  await ctx.page.locator(BTW_FORM).waitFor({ state: 'visible', timeout: 5000 });
}

// Sends a question from the btw field with Enter and waits for the POST answer (the thread, still streaming).
async function ask(ctx, question) {
  await ctx.page.locator(BTW_INPUT).fill(question);
  const [response] = await Promise.all([
    ctx.page.waitForResponse((r) => r.request().method() === 'POST' && /\/tasks\/[^/]+\/btw$/.test(new URL(r.url()).pathname)),
    ctx.page.locator(BTW_INPUT).press('Enter'),
  ]);
  ctx.assert(response.status() === 200, `POST /btw respondió ${response.status()}`);
}

// Waits until the answer is complete, the caret is gone and the thread no longer polls.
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

// Counts the GET requests the page makes for the thread of a task: the polls of a streaming answer.
function trackPolls(ctx, taskId) {
  let count = 0;
  const pathname = `/tasks/${taskId}/btw`;
  ctx.page.on('request', (r) => {
    if (r.method() === 'GET' && new URL(r.url()).pathname === pathname) count += 1;
  });
  return () => count;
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
        ctx.assert((await ctx.page.locator(BTW_INPUT).inputValue()) === '¿Qué toca el fichero?', 'el texto tras /btw no llegó al campo btw');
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
      name: 'btw thread: a question shows the dashed thread with its badge, streams the answer and polling stops when done',
      fn: async (ctx) => {
        // A controllable clock, installed before the page loads, lets the test run the poll timers without waiting.
        await ctx.page.clock.install();
        const task = await claudeTaskPage(ctx, `btw-thread-${tag}`);
        const polls = trackPolls(ctx, task.id);
        await openBtw(ctx);
        const question = `¿Qué archivos toca esta tarea? ${tag}`;
        await ask(ctx, question);

        const region = ctx.page.locator(REGION);
        await region.locator('.btw-badge', { hasText: 'btw · fuera del chat' }).waitFor({ state: 'visible', timeout: 5000 });
        await ctx.page.getByText(/^btw · bifurcado a las \d{2}:\d{2}$/).waitFor({ state: 'visible', timeout: 5000 });
        // The thread is a dashed block with a striped background.
        const look = await region.locator('.btw-thread').evaluate((el) => ({
          border: getComputedStyle(el).borderTopStyle,
          background: getComputedStyle(el).backgroundImage,
        }));
        ctx.assert(look.border === 'dashed', `el hilo no tiene borde discontinuo: ${look.border}`);
        ctx.assert(look.background.includes('gradient'), `el hilo no tiene fondo rayado: ${look.background}`);
        // The question is the right-aligned message of the thread.
        ctx.assert((await region.locator('.btw-q').textContent()).trim() === question, 'la pregunta no aparece en el hilo');

        // The answer streams: the caret shows while it is written and the poll runs.
        await region.locator('.btw-caret').waitFor({ state: 'visible', timeout: 5000 });
        await waitAnswerDone(ctx);
        ctx.assert(polls() > 0, 'el hilo no sondeó mientras streameaba la respuesta');
        await region.getByText(TOKENS_LABEL).waitFor({ state: 'visible', timeout: 5000 });
        await region.getByRole('button', { name: 'Copiar' }).waitFor({ state: 'visible' });
        await region.getByRole('button', { name: 'Enviar al agente…' }).waitFor({ state: 'visible' });

        // Polling stops: no further GET of the thread once the answer is done.
        const settled = polls();
        await ctx.page.clock.runFor(5000);
        ctx.assert(polls() === settled, `el hilo sigue sondeando tras terminar (${settled} → ${polls()})`);
        await shot(ctx, 'btw-thread-desktop');
      },
    },
    {
      name: 'btw stays out of the main conversation: the transcript and the main agent never get the question or the answer, and the answer survives a transcript refresh',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-isolated-${tag}`);
        const transcript = ctx.page.locator('.transcript');
        await openBtw(ctx);
        const question = `pregunta secreta ${tag}`;
        await ask(ctx, question);
        await ctx.page.locator(REGION).locator('[data-btw-answer]', { hasText: ANSWER }).waitFor({ timeout: 20000 });
        await waitAnswerDone(ctx);
        // The fork answered the question, and the main agent was not sent it.
        ctx.assert(forkCalls(question).length >= 1, 'el fork no recibió la pregunta');
        // The fork resumes the session the main agent reported (the fake reports "s1"), not the latest one of the folder.
        const argvs = forkCalls(question).map((c) => c.argv);
        ctx.assert(argvs.some((argv) => argv.includes('--resume=s1') && argv.includes('--fork-session')), `el fork no reanudó la sesión de la tarea: ${JSON.stringify(argvs)}`);
        ctx.assert(mainCalls(question).length === 0, 'el agente principal recibió la pregunta btw');
        ctx.assert(!(await transcript.innerText()).includes(question), 'la pregunta btw aparece en la conversación principal');
        ctx.assert(!(await transcript.innerText()).includes(ANSWER), 'la respuesta btw aparece en la conversación principal');

        // A message to the main agent refreshes the transcript; the btw answer stays where it was.
        await ctx.page.locator(BTW_EXIT).click();
        await waitMode(ctx, 'off');
        const mainText = `principal ${tag}`;
        await ctx.page.locator(MAIN_INPUT).fill(mainText);
        await ctx.page.locator(MAIN_SEND).click();
        await transcript.getByText(`eco: ${mainText}`).waitFor({ timeout: 20000 });
        ctx.assert(mainCalls(mainText).length === 1, 'el agente principal no recibió exactamente el mensaje principal');
        ctx.assert(mainCalls(question).length === 0, 'el agente principal recibió la pregunta btw tras el refresco');
        ctx.assert(!(await transcript.innerText()).includes(question), 'la pregunta btw llegó a la conversación con el refresco');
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
        await ctx.page.locator(BTW_INPUT).fill(question);
        // A native submit starts only when nothing cancels the event, so the event itself tells whether the page navigates.
        await ctx.page.evaluate(() => {
          window.addEventListener('submit', (e) => { window.__submitCancelled = e.defaultPrevented; });
        });
        await ctx.page.locator(BTW_INPUT).press('Enter');
        await ctx.page.waitForFunction(() => window.__submitCancelled !== undefined);
        ctx.assert(await ctx.page.evaluate(() => window.__submitCancelled), 'el envío nativo no se canceló');
        ctx.assert(ctx.page.url() === before, `Enter cambió la dirección a ${ctx.page.url()}`);
        ctx.assert(!ctx.page.url().includes('message='), 'la pregunta llegó a la dirección de la página');
        ctx.assert(await ctx.page.locator(BTW_INPUT).inputValue() === question, 'la pregunta debe seguir en la caja');
        ctx.assert(forkCalls(question).length === 0, 'el fork no debe recibir una pregunta que no se envió');
      },
    },
    {
      name: 'btw discard: Salir leaves the btw mode and drops the thread',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-salir-${tag}`);
        await openBtw(ctx);
        await ask(ctx, `pregunta salir ${tag}`);
        await waitAnswerDone(ctx);
        await ctx.page.locator(BTW_EXIT).click();
        await waitMode(ctx, 'off');
        await ctx.page.locator(REGION).waitFor({ state: 'detached', timeout: 5000 });
        ctx.assert(await ctx.page.locator('[data-btw-slot]').count() === 1, 'no queda el hueco del hilo btw');
      },
    },
    {
      name: 'btw discard: Esc leaves the btw mode and drops the thread',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-esc-${tag}`);
        await openBtw(ctx);
        await ask(ctx, `pregunta esc ${tag}`);
        await waitAnswerDone(ctx);
        await ctx.page.locator(BTW_INPUT).focus();
        await ctx.page.keyboard.press('Escape');
        await waitMode(ctx, 'off');
        await ctx.page.locator(REGION).waitFor({ state: 'detached', timeout: 5000 });
      },
    },
    {
      name: 'btw discard: the ✕ drops the thread and a reload shows no thread',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-x-${tag}`);
        await openBtw(ctx);
        await ask(ctx, `pregunta descartar ${tag}`);
        await waitAnswerDone(ctx);
        await ctx.page.locator(REGION).locator(DISCARD).click();
        await ctx.page.locator(REGION).waitFor({ state: 'detached', timeout: 5000 });
        await ctx.goto(`/tasks/${task.id}`);
        await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
        ctx.assert(await ctx.page.locator(REGION).count() === 0, 'tras recargar sigue el hilo descartado');
        ctx.assert(await ctx.page.locator(`text=${ANSWER}`).count() === 0, 'la respuesta descartada reaparece tras recargar');
      },
    },
    {
      name: 'btw thread is kept on reload until it is discarded: a reload before the ✕ restores the thread',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-reload-${tag}`);
        await openBtw(ctx);
        const question = `pregunta recarga ${tag}`;
        await ask(ctx, question);
        await waitAnswerDone(ctx);
        await ctx.goto(`/tasks/${task.id}`);
        await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
        await ctx.page.locator(REGION).locator('[data-btw-answer]', { hasText: ANSWER }).waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.locator(REGION).locator('.btw-q').textContent()).trim() === question, 'la pregunta no se restauró tras recargar');
      },
    },
    {
      name: 'btw send to agent: Enviar al agente… only fills the main composer, nothing is sent',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-send-${tag}`);
        await openBtw(ctx);
        await ask(ctx, `pregunta enviar ${tag}`);
        await waitAnswerDone(ctx);
        const before = calls().length;
        // Anything the button sent would be a POST made by its click handler, so it is recorded by the time the mode is off.
        const posts = [];
        ctx.page.on('request', (r) => { if (r.method() === 'POST') posts.push(new URL(r.url()).pathname); });
        await ctx.page.locator(REGION).locator(SEND).click();
        await ctx.page.waitForFunction(
          (text) => document.querySelector('[data-composer-input]')?.value === text,
          ANSWER,
          { timeout: 5000 },
        );
        await waitMode(ctx, 'off');
        ctx.assert(posts.every((p) => p.endsWith('/btw/discard')), `Enviar al agente… envió algo: ${posts}`);
        ctx.assert(calls().length === before, 'Enviar al agente… envió algo al agente');
        ctx.assert(mainCalls(ANSWER).length === 0, 'la respuesta btw llegó al agente principal');
        ctx.assert(!(await ctx.page.locator('.transcript').innerText()).includes(ANSWER), 'la respuesta btw llegó a la conversación');
      },
    },
    {
      name: 'btw is not offered by runtimes without it: no /btw entry, no btw form, Alt+B does nothing (default agent and pi)',
      fn: async (ctx) => {
        const cases = [
          { label: `btw-none-default-${tag}`, runtime: undefined },
          { label: `btw-none-pi-${tag}`, runtime: 'pi' },
        ];
        for (const c of cases) {
          await createTask(ctx, c.label, { runtime: c.runtime });
          await ctx.page.locator(COMPOSER).first().waitFor({ state: 'attached', timeout: 20000 });
          ctx.assert(await ctx.page.locator(ENTRY).count() === 0, `${c.label}: aparece el botón /btw`);
          ctx.assert(await ctx.page.locator(BTW_FORM).count() === 0, `${c.label}: aparece el formulario btw`);
          ctx.assert((await ctx.page.locator(COMPOSER).first().getAttribute('data-btw-mode')) === null, `${c.label}: el composer tiene modo btw`);
          await ctx.page.locator(MAIN_INPUT).focus();
          await ctx.page.keyboard.press('Alt+KeyB');
          ctx.assert(await ctx.page.locator(BTW_FORM).count() === 0, `${c.label}: Alt+B abre el modo btw`);
        }
      },
    },
    {
      name: 'btw on mobile (390x844): touch targets are at least 44px and nothing overflows horizontally',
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
        await ask(ctx, `pregunta movil ${tag}`);
        await waitAnswerDone(ctx);
        const region = ctx.page.locator(REGION);
        await assertTouch(ctx, region.locator(DISCARD), 'el botón ✕ del hilo');
        await assertTouch(ctx, region.locator('.btw-thread > summary'), 'la cabecera del hilo');
        await assertTouch(ctx, region.locator(COPY), 'el botón Copiar');
        await assertTouch(ctx, region.locator(SEND), 'el botón Enviar al agente…');

        const overflow = await ctx.page.evaluate(() => ({
          scroll: document.documentElement.scrollWidth,
          client: document.documentElement.clientWidth,
        }));
        ctx.assert(overflow.scroll <= overflow.client, `la página se desborda en horizontal: ${overflow.scroll}px > ${overflow.client}px`);
        const regionBox = await box(region);
        ctx.assert(regionBox.x >= 0 && regionBox.x + regionBox.width <= 390.5, `el hilo se sale del móvil: x=${regionBox.x}, ancho=${regionBox.width}`);
        await shot(ctx, 'btw-thread-mobile');
      },
    },
  ],
};

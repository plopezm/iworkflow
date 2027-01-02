// end2end/go/areas/chat/btw_questions.e2e.cjs
// The btw questions of a task as an Acciones entry, "Preguntas btw" (odd/tasks/btw-actions-list.md T2): the entry opens the
// list of the questions as a tab of the central dock, one card per question with its status; a card opens the answer in a
// tab of its own; the box of the list asks a new question; a question asked from the composer shows in the entry and in an
// open list; a task without btw offers no entry; a discarded (finished) task keeps its questions and asks nothing new.
// The fake claude (tests/fixtures/fake_claude.py) answers a fork with a fixed text, slowly (about 2.4 s), so an answer is
// seen while it streams. Each test creates its own workspace and task. Spanish UI.

const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const { waitReady } = require('../../../harness.cjs');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `btw-questions-shots-${tag}`);

// Fixed by tests/fixtures/fake_claude.py (FORK_CHUNKS).
const ANSWER = 'Respuesta btw de prueba del fork.';

const CREATE = 'form:has(select[name=workspace_id]):visible';
const COMPOSER = '[data-composer]';
const MAIN_INPUT = '[data-composer] [data-composer-input]';
const BTW_INPUT = '[data-composer] [data-btw-input]';
const BTW_EXIT = '[data-btw-exit]';
const ENTRY = 'a[data-dock-path$="/questions"]';
const ENTRY_BADGE = `${ENTRY} .badge`;
const LIST = '[id^="btw-questions-list"]';
const ASK_INPUT = '[hx-post*="/questions-ask"] [data-btw-input]';
const ASK_FORM = '[hx-post*="/questions-ask"]';
const DOCK_TAB = '[data-dock-tab-button]';

// Waits for the server to answer a task action: its effects, the deleted questions among them, are done by then.
const actionDone = (ctx, action) =>
  ctx.page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith(`/${action}`) && r.ok());

// A real git repo with README.md on main, for a workspace of its own.
function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `btw-questions-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `btw questions ${prefix}\n`);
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
  const prompt = `btw-questions-${name}-${tag}`;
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

// A claude task whose first answer is in the transcript: the main agent is up and the composer takes a btw question.
async function claudeTaskPage(ctx, name) {
  const task = await createTask(ctx, name, { runtime: 'claude' });
  await ctx.page.locator('.transcript').getByText(`eco: ${task.prompt}`).waitFor({ timeout: 20000 });
  await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
  return task;
}

// Enters the btw mode by typing "/btw " alone in the message box: the composer has no /btw button (L6).
async function openBtw(ctx) {
  const input = ctx.page.locator(MAIN_INPUT).first();
  await input.fill('');
  await input.pressSequentially('/btw ');
  await ctx.page.locator(`${COMPOSER} [data-btw-form]`).first().waitFor({ state: 'visible', timeout: 5000 });
}

// Sends a question from the btw field of the composer with Enter, and waits for the answer of the POST.
async function askFromComposer(ctx, question) {
  await ctx.page.locator(BTW_INPUT).fill(question);
  const [response] = await Promise.all([
    ctx.page.waitForResponse((r) => r.request().method() === 'POST' && /\/tasks\/[^/]+\/btw$/.test(new URL(r.url()).pathname)),
    ctx.page.locator(BTW_INPUT).press('Enter'),
  ]);
  ctx.assert(response.status() === 200, `POST /btw respondió ${response.status()}`);
}

// Waits until the answer of a question asked from the composer is complete. It shows in the question's own tab, which the
// ask opens: the text is there and the caret is gone.
async function waitComposerAnswerDone(ctx) {
  const body = ctx.page.locator('[id^="btw-question-body"]').filter({ visible: true }).first();
  await body.getByText(ANSWER).first().waitFor({ timeout: 20000 });
  await body.locator('.btw-caret').waitFor({ state: 'detached', timeout: 10000 });
}

// An open question tab takes the page while it is shown. The task's own tab brings the task page back: its composer and
// its Actions panel. The task tab is found by the start of its prompt, which the dock truncates the same way.
async function backToTaskPage(ctx, task) {
  await ctx.page.locator(DOCK_TAB).filter({ hasText: task.prompt.slice(0, 25) }).first().click();
  await ctx.page.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
}

// Opens the list of the questions from the entry of the actions, and waits until it shows.
async function openList(ctx) {
  await ctx.page.locator(ENTRY).first().click();
  await ctx.page.locator(LIST).filter({ visible: true }).first().waitFor({ state: 'visible', timeout: 15000 });
}

// The card of a question in the list: a dock link to its answer.
// The dock truncates a question title at 40 runes: a prefix of the question finds its card. Only a visible card counts: the
// composer keeps a hidden link to the same question in its result, which matches the same path.
const cardOf = (ctx, question) => ctx.page.locator('a[data-dock-path*="/questions/"]').filter({ hasText: question.slice(0, 25) }).filter({ visible: true }).first();

// Asks a question from another tab of the same browser, the way a reader does: the composer's btw mode of the task page.
// The tab is closed once the question is accepted; the answer goes on in the server.
async function askFromOtherTab(ctx, taskId, question) {
  const other = await ctx.page.context().newPage();
  try {
    await other.goto(`${new URL(ctx.page.url()).origin}/tasks/${taskId}`, { waitUntil: 'domcontentloaded' });
    await other.locator(COMPOSER).first().waitFor({ state: 'visible', timeout: 10000 });
    const input = other.locator(MAIN_INPUT).first();
    await input.fill('');
    await input.pressSequentially('/btw ');
    await other.locator(`${COMPOSER} [data-btw-form]`).first().waitFor({ state: 'visible', timeout: 5000 });
    await other.locator(BTW_INPUT).fill(question);
    const [response] = await Promise.all([
      other.waitForResponse((r) => r.request().method() === 'POST' && /\/tasks\/[^/]+\/btw$/.test(new URL(r.url()).pathname)),
      other.locator(BTW_INPUT).press('Enter'),
    ]);
    ctx.assert(response.status() === 200, `POST /btw respondió ${response.status()} desde la otra pestaña`);
  } finally {
    await other.close();
  }
}

async function dockTabs(ctx) {
  return ctx.page.locator(DOCK_TAB).count();
}

// The fork calls the fake claude logged in $HOME/fake-claude-calls.log (see tests/fixtures/fake_claude.py): the forks, role
// "fork", whose prompt carries the marker. The suite reads them to prove what a follow-up receives.
function forkCalls(marker) {
  const file = path.join(process.env.HOME || '', 'fake-claude-calls.log');
  if (!fs.existsSync(file)) return [];
  return fs.readFileSync(file, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line))
    .filter((call) => call.role === 'fork' && String(call.message).includes(marker));
}

// Sends a follow-up from the box of the open window with Enter and returns the response of its POST. The box of the list is
// not this one: its form posts to /questions-ask, the follow-up to /questions/<conversation>/ask.
async function followUpFromWindow(ctx, question) {
  const input = ctx.page.locator('form[hx-post*="/ask"] [data-btw-input]').filter({ visible: true }).first();
  await input.fill(question);
  const [response] = await Promise.all([
    ctx.page.waitForResponse((r) => r.request().method() === 'POST' && /\/questions\/[^/]+\/ask$/.test(new URL(r.url()).pathname)),
    input.press('Enter'),
  ]);
  return response;
}

// Waits until the locator matches at least n elements: the window grows while its answers stream.
async function waitCount(ctx, locator, n) {
  for (let i = 0; i < 100; i += 1) {
    if (await locator.count() >= n) return;
    await ctx.page.waitForTimeout(100);
  }
  ctx.assert(false, `se esperaban ${n} apariciones y hay ${await locator.count()}`);
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file, fullPage: false });
  console.log(`  📸 ${file}`);
  return file;
}

// The horizontal overflow of a visible btw tab at the current width: its scroller (the tab body, which scrolls up and down)
// is wider than its box, or the page is wider than the window. A phone shows the tab clipped and cannot read its text.
async function horizontalOverflow(ctx, selector) {
  return ctx.page.evaluate((sel) => {
    const element = [...document.querySelectorAll(sel)].find((e) => e.getClientRects().length > 0);
    if (!element) return { found: false };
    const scroller = element.closest('.overflow-y-auto') || element;
    const viewport = document.documentElement.clientWidth;
    return {
      found: true,
      viewport,
      scroller: scroller.scrollWidth - scroller.clientWidth,
      page: document.documentElement.scrollWidth - viewport,
    };
  }, selector);
}

module.exports = {
  name: 'btw_questions',
  tests: [
    {
      name: 'btw questions: la entrada Preguntas btw abre la lista con cada pregunta y su estado',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-list-${tag}`);
        const question = `¿Qué cambió en el listado ${tag}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, question);
        await waitComposerAnswerDone(ctx);

        await backToTaskPage(ctx, task);
        await openList(ctx);
        const card = cardOf(ctx, question);
        await card.waitFor({ timeout: 10000 });
        await card.getByText('Respondida').first().waitFor({ timeout: 10000 });
        ctx.assert(await ctx.page.locator(DOCK_TAB).filter({ hasText: 'Preguntas btw' }).count() === 1,
          'la lista es una pestaña normal del panel central');
        await shot(ctx, 'btw-questions-1-list');
      },
    },
    {
      name: 'btw questions: la respuesta de la caja abre su pestaña, y la tarjeta de la lista la reutiliza sin duplicarla',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-answer-${tag}`);
        const question = `¿Respuesta propia ${tag}?`;
        await openBtw(ctx);
        const before = await dockTabs(ctx);
        await askFromComposer(ctx, question);
        await waitComposerAnswerDone(ctx);
        ctx.assert(await dockTabs(ctx) === before + 1, 'la pregunta debe abrir exactamente una pestaña nueva');
        await shot(ctx, 'btw-questions-2-answer-tab');

        await backToTaskPage(ctx, task);
        await openList(ctx);
        const afterList = await dockTabs(ctx);
        ctx.assert(afterList === before + 2, 'la lista debe ser una pestaña más');
        await cardOf(ctx, question).getByText('Respondida').first().waitFor({ timeout: 10000 });
        // Pressing the card comes to the tab the question already has: no second tab.
        await cardOf(ctx, question).click();
        const body = ctx.page.locator('[id^="btw-question-body"]').filter({ visible: true }).first();
        await body.getByText(ANSWER).first().waitFor({ timeout: 10000 });
        ctx.assert(await dockTabs(ctx) === afterList, 'no debe duplicarse la pestaña de la misma pregunta');
        ctx.assert(task.id, 'la tarea existe');
      },
    },
    {
      name: 'btw questions: la entrada cuenta las respuestas que se escriben y se actualiza sin recargar',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-count-${tag}`);
        ctx.assert(await ctx.page.locator(ENTRY_BADGE).count() === 0, 'sin preguntas no hay contador');
        await openBtw(ctx);
        const question = `¿Contador ${tag}?`;
        await ctx.page.locator(BTW_INPUT).fill(question);
        await ctx.page.locator(BTW_INPUT).press('Enter');
        // The answer streams for about 2.4 s: the entry learns of the question and counts it while it is written. The entry
        // sits in the Actions panel of the task page, which the question's tab covers, so the count is read whether it shows.
        await ctx.page.waitForFunction((selector) => document.querySelector(selector)?.textContent.trim() === '1', ENTRY_BADGE, { timeout: 5000 });
        await waitComposerAnswerDone(ctx);
        await ctx.page.locator(ENTRY_BADGE).waitFor({ state: 'detached', timeout: 8000 });
        await shot(ctx, 'btw-questions-3-entry-count');
      },
    },
    {
      name: 'btw questions: la caja de la lista pregunta, limpia la caja y la respuesta aparece en la lista',
      fn: async (ctx) => {
        await claudeTaskPage(ctx, `btw-ask-box-${tag}`);
        // htmx binds the ask box when the swap that brings it settles, a moment after the list shows. A key pressed before
        // that submits the form natively (no action: a GET that reloads the page), so wait for htmx's own settle event.
        await ctx.page.evaluate((selector) => {
          window.__askBoxSettled = false;
          document.body.addEventListener('htmx:afterSettle', (event) => {
            if (event.target.querySelector?.(selector) || event.target.matches?.(selector)) window.__askBoxSettled = true;
          });
        }, ASK_FORM);
        await openList(ctx);
        await ctx.page.waitForFunction(() => window.__askBoxSettled === true, null, { timeout: 10000 });
        await ctx.page.locator(LIST).filter({ visible: true }).getByText('Esta tarea aún no tiene preguntas btw.').first().waitFor({ timeout: 10000 });
        const question = `¿Desde la lista ${tag}?`;
        const input = ctx.page.locator(ASK_INPUT).filter({ visible: true }).first();
        await input.fill(question);
        const [response] = await Promise.all([
          ctx.page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith('/questions-ask')),
          input.press('Enter'),
        ]);
        ctx.assert(response.status() === 200, `POST questions-ask respondió ${response.status()}`);
        await cardOf(ctx, question).waitFor({ timeout: 10000 });
        ctx.assert(await input.inputValue() === '', 'la caja se limpia cuando la pregunta se acepta');
        await cardOf(ctx, question).getByText('Respondida').first().waitFor({ timeout: 10000 });
        await shot(ctx, 'btw-questions-4-ask-box');
      },
    },
    {
      name: 'btw questions: una pregunta hecha desde otra pestaña llega a la lista abierta sin recargarla',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-tabs-${tag}`);
        await ctx.page.evaluate(() => { window.__sameDocument = 'lista abierta'; });
        await openList(ctx);
        const question = `¿Desde otra pestaña ${tag}?`;
        await askFromOtherTab(ctx, task.id, question);
        // The question is announced on the task stream: the open list refreshes itself and shows it.
        await cardOf(ctx, question).waitFor({ timeout: 10000 });
        await cardOf(ctx, question).getByText('Respondida').first().waitFor({ timeout: 15000 });
        ctx.assert(await ctx.page.evaluate(() => window.__sameDocument === 'lista abierta'), 'la pestaña de la lista no debe recargarse');
      },
    },
    {
      name: 'btw questions: un runtime sin btw no ofrece la entrada de preguntas',
      fn: async (ctx) => {
        // cursor has no btw; pi and gentle-shell do (btw_pi.e2e.cjs).
        const task = await createTask(ctx, `btw-no-btw-${tag}`, { runtime: 'cursor' });
        await ctx.page.locator('[id^="task-actions"]').first().waitFor({ state: 'attached', timeout: 15000 });
        ctx.assert(await ctx.page.locator(ENTRY).count() === 0, 'sin btw y sin preguntas la entrada no se ofrece');
        ctx.assert(task.id, 'la tarea existe');
      },
    },
    {
      name: 'btw questions: al descartar la tarea sus preguntas se borran y la lista queda vacía',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-discard-${tag}`);
        const question = `¿Antes de descartar ${tag}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, question);
        await waitComposerAnswerDone(ctx);

        await backToTaskPage(ctx, task);
        // Discard ends the task and deletes its btw questions. The Actions tab stays, so the list is still reachable, empty.
        await ctx.page.locator('details.actions-danger > summary').first().click();
        ctx.acceptAll();
        await Promise.all([
          actionDone(ctx, 'discard'),
          ctx.page.getByRole('button', { name: 'Descartar', exact: true }).first().click(),
        ]);
        await ctx.goto(`/tasks/${task.id}`);
        await ctx.page.locator('[id^="task-actions"]').first().waitFor({ state: 'attached', timeout: 15000 });
        // A discarded task has no composer: only its tab is brought back, to reach the Actions entry.
        await ctx.page.locator(DOCK_TAB).filter({ hasText: task.prompt.slice(0, 25) }).first().click();

        await openList(ctx);
        // The note sits in the tab body, beside the list: a task that takes no question says so there.
        await ctx.page.locator('p.muted', { hasText: 'Las preguntas nuevas se hacen desde una tarea en curso cuyo agente admite btw.' }).filter({ visible: true }).first().waitFor({ timeout: 10000 });
        ctx.assert(await cardOf(ctx, question).count() === 0, 'descartar la tarea debe borrar la pregunta de la lista');
        ctx.assert(await ctx.page.locator(ASK_FORM).count() === 0, 'una tarea que no acepta preguntas no ofrece la caja');
        await shot(ctx, 'btw-questions-5-discarded-list');
      },
    },
    {
      name: 'btw questions: restablecer la tarea borra sus preguntas: el cuerpo de pendiente no ofrece la lista',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-reset-${tag}`);
        const question = `¿Antes de restablecer ${tag}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, question);
        await waitComposerAnswerDone(ctx);

        await backToTaskPage(ctx, task);
        await ctx.page.locator('details.actions-danger > summary').first().click();
        ctx.acceptAll();
        await ctx.page.getByRole('button', { name: 'Restablecer', exact: true }).first().click();
        await ctx.page.getByRole('button', { name: 'Iniciar' }).first().waitFor({ timeout: 20000 });
        await ctx.goto(`/tasks/${task.id}`);
        await ctx.page.getByRole('button', { name: 'Iniciar' }).first().waitFor({ timeout: 15000 });
        ctx.assert(await ctx.page.locator(ENTRY).count() === 0, 'restablecer la tarea debe borrar sus preguntas: no debe quedar entrada de la lista');
      },
    },
    {
      name: 'btw questions: una sesión nueva borra las preguntas de la tarea',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-session-${tag}`);
        const question = `¿Antes de la sesión nueva ${tag}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, question);
        await waitComposerAnswerDone(ctx);
        await backToTaskPage(ctx, task);
        await openList(ctx);
        await cardOf(ctx, question).waitFor({ timeout: 10000 });

        // The list tab hides the task page and its Actions panel, so the page is loaded again before «Sesión nueva», which
        // starts the agent with a clean context and deletes the questions of the old session.
        await ctx.goto(`/tasks/${task.id}`);
        await ctx.page.locator('[id^="task-actions"]').first().waitFor({ state: 'attached', timeout: 15000 });
        await backToTaskPage(ctx, task);
        ctx.acceptAll();
        await Promise.all([
          actionDone(ctx, 'new-session'),
          ctx.page.getByRole('button', { name: 'Sesión nueva' }).first().click(),
        ]);

        await openList(ctx);
        ctx.assert(await cardOf(ctx, question).count() === 0, 'una sesión nueva debe borrar la pregunta de la tarea');
      },
    },
    {
      name: 'btw questions: un seguimiento se responde en la misma ventana y lleva solo la conversación de su pregunta',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-followup-${tag}`);
        const first = `¿Primera de la ventana ${tag}?`;
        const followUp = `¿Seguimiento de la ventana ${tag}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, first);
        await waitComposerAnswerDone(ctx);
        const windowBody = ctx.page.locator('[id^="btw-question-body"]').filter({ visible: true }).first();
        await windowBody.getByText(ANSWER).first().waitFor({ timeout: 10000 });

        const response = await followUpFromWindow(ctx, followUp);
        ctx.assert(response.status() === 200, `el seguimiento respondió ${response.status()}`);
        await windowBody.getByText(followUp).first().waitFor({ timeout: 10000 });
        await waitCount(ctx, windowBody.getByText(ANSWER), 2);

        const forks = forkCalls(followUp);
        ctx.assert(forks.length === 1, `debe haber un fork con el seguimiento: ${forks.length}`);
        ctx.assert(forks[0].message.includes(`Question: ${first}\nAnswer: ${ANSWER}`),
          'el seguimiento lleva la pregunta y la respuesta de su ventana');
        ctx.assert(task.id, 'la tarea existe');
        await shot(ctx, 'btw-followup-window');
      },
    },
    {
      name: 'btw questions: un seguimiento rechazado muestra su error en la ventana y conserva el texto escrito',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-refused-${tag}`);
        const first = `¿Primera rechazada ${tag}?`;
        const busy = `¿Seguimiento en curso ${tag}?`;
        const refused = `¿Seguimiento rechazado ${tag}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, first);
        await waitComposerAnswerDone(ctx);
        const windowBody = ctx.page.locator('[id^="btw-question-body"]').filter({ visible: true }).first();
        await windowBody.getByText(ANSWER).first().waitFor({ timeout: 10000 });

        // The first follow-up streams for a few seconds: the second one meets the busy rule and is refused.
        ctx.assert((await followUpFromWindow(ctx, busy)).status() === 200, 'el seguimiento en curso debe aceptarse');
        const response = await followUpFromWindow(ctx, refused);
        ctx.assert(response.status() === 409, `el seguimiento rechazado respondió ${response.status()}, debe ser 409`);
        const notice = ctx.page.locator('[id^="btw-notice"]').filter({ visible: true }).first();
        await notice.getByText('Todavía se está escribiendo una respuesta btw.').waitFor({ timeout: 5000 });
        const box = ctx.page.locator('form[hx-post*="/ask"] [data-btw-input]').filter({ visible: true }).first();
        // The refusal's swap of the window can land after its notice shows: the box is read once the page is settled.
        await waitReady(ctx.page);
        ctx.assert(await box.inputValue() === refused, 'la caja conserva el texto del seguimiento rechazado');
        ctx.assert(forkCalls(refused).length === 0, 'una pregunta rechazada no llega al fork');
        ctx.assert(task.id, 'la tarea existe');
        await shot(ctx, 'btw-followup-refused');
      },
    },
    {
      name: 'btw questions: en un móvil (440 y 375 px) la lista y la ventana de una pregunta no se salen por la derecha',
      fn: async (ctx) => {
        const task = await claudeTaskPage(ctx, `btw-mobile-${tag}`);
        // Words with no space and one long sentence: the widest text a card of the list and a window have to wrap or cut.
        const question = `¿${'Palabrasinespaciosmuylarga'.repeat(5)} ${tag} ${'frase larga de la pregunta '.repeat(6)}?`;
        await openBtw(ctx);
        await askFromComposer(ctx, question);
        await waitComposerAnswerDone(ctx);

        // The list is opened at the desktop width, then the window is narrowed: the phone widths are measured on the open tabs.
        await backToTaskPage(ctx, task);
        await openList(ctx);
        await cardOf(ctx, question).getByText('Respondida').first().waitFor({ timeout: 10000 });
        const fits = async (label, selector) => {
          for (const width of [440, 375]) {
            await ctx.page.setViewportSize({ width, height: 956 });
            const result = await horizontalOverflow(ctx, selector);
            ctx.assert(result.found, `${label} a ${width} px: no se ve la pestaña`);
            ctx.assert(result.scroller <= 1, `${label} a ${width} px: se sale por la derecha (la pestaña tiene ${result.scroller} px más de ancho que su caja)`);
            ctx.assert(result.page <= 1, `${label} a ${width} px: la página tiene ${result.page} px de desbordamiento horizontal`);
          }
        };
        await fits('la lista', LIST);

        // The list refreshes by morph when the btw questions change: the refreshed list keeps the fit.
        const refreshed = ctx.page.waitForResponse((r) => new URL(r.url()).pathname.endsWith('/questions-body'), { timeout: 10000 });
        await ctx.page.evaluate(() => document.body.dispatchEvent(new Event('btw-questions-changed', { bubbles: true })));
        await refreshed;
        await fits('la lista tras refrescarse', LIST);

        // The window of the question is opened at the desktop width, as the card is pressed there, then measured at the phone widths.
        await ctx.page.setViewportSize({ width: 1440, height: 956 });
        await cardOf(ctx, question).click();
        await ctx.page.locator('[id^="btw-question-body"]').filter({ visible: true }).first().waitFor({ timeout: 10000 });
        await fits('la ventana de la pregunta', '[id^="btw-question-body"]');
      },
    },
  ],
};

// end2end/code_hosting.e2e.cjs
// Casos de uso de code_hosting alcanzables desde la UI contra un GitLab mock
// (end2end/gitlab_mock.cjs, API v4): save/get_code_host_settings, test_code_host_connection,
// get/create/merge_task_merge_request.
// push_task_branch: el push real va a un bare local (ver `pushInsteadOf` en tasks.e2e.cjs),
// porque el mock no habla el protocolo git por HTTP.
const tasks = require('./tasks.e2e.cjs');
const { finishedTask, openActions } = tasks.helpers;

const GITLAB_URL = process.env.GITLAB_MOCK_URL || 'http://127.0.0.1:9998';
const GOOD_TOKEN = 'gl-good-token';
const tag = Date.now().toString();

// The panel tests below use the go-mode task helpers: the Go screens are the ones the suite runs against.
const fs = require('fs');
const path = require('path');
const goTasks = require('./go/areas/task_actions/tasks_actions.e2e.cjs').helpers;
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, name);
  await ctx.page.screenshot({ path: file });
  console.log(`  screenshot: ${file}`);
}

// Polls a condition in the node process until it holds, or fails after the timeout.
async function waitUntil(check, message, ms = 10000) {
  const end = Date.now() + ms;
  while (!check()) {
    if (Date.now() > end) throw new Error(message);
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
}

// A finished task on a workspace whose origin is the GitLab mock, with its PR / MR tab open.
async function mrTaskWithPanel(ctx, key) {
  await saveSettings(ctx, GOOD_TOKEN);
  const t = await goTasks.finishedTask(ctx, key, { origin: `${GITLAB_URL}/e2e/${key}-${tag}.git` });
  await openMrTab(ctx);
  return t;
}

// Opens the request from the create form; the title carries the mock marker that drives the merge status.
async function createMergeRequest(ctx, title) {
  if (title) await ctx.page.locator('[data-testid="mr-card"] input[name="title"]').first().fill(title);
  await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().click();
}

async function gotoGitlabSettings(ctx) {
  await ctx.goto('/settings');
  await ctx.page.getByRole('tab', { name: 'Integraciones', exact: true }).click();
  await ctx.page.getByRole('tab', { name: 'GitLab' }).first().click();
  await ctx.page.getByLabel(/^URL de GitLab/).first().waitFor({ timeout: 15000 });
}

async function saveSettings(ctx, token) {
  await gotoGitlabSettings(ctx);
  await ctx.page.getByLabel(/^URL de GitLab/).first().fill(GITLAB_URL);
  await ctx.page.getByLabel(/^Token de acceso personal/).first().fill(token);
  await ctx.page.getByRole('button', { name: 'Guardar' }).first().click();
  await ctx.page.waitForTimeout(1200);
}

// Opens the PR / MR tab and returns once the panel that the tab loads is on the page. The tab loads its content, and the lazy
// panel inside it loads its body: a card found before that is replaced a moment later (the finish of the task refreshes the
// tabs), and a title typed into it is lost before the request is created. The predicate sees the responses in order.
async function openMrTab(ctx) {
  const page = ctx.page;
  let tabLoaded = false;
  const bodyLoaded = page.waitForResponse((r) => {
    const path = new URL(r.url()).pathname;
    if (path.endsWith('/tabs/code-host')) tabLoaded = true;
    return tabLoaded && r.request().method() === 'GET' && path.endsWith('/merge-request');
  }, { timeout: 20000 });
  // The wait is awaited below; if the click throws first, this keeps its later rejection from being an unhandled one.
  bodyLoaded.catch(() => {});
  const before = await page.evaluateHandle(() => document.querySelector('[data-testid="mr-card"]'));
  await page.getByRole('tab', { name: 'PR / MR' }).first().click();
  await bodyLoaded;
  // The body is swapped in a moment after its response: wait for a card that is not the old one, with no swap in flight.
  await page.waitForFunction((old) => {
    const card = document.querySelector('[data-testid="mr-card"]');
    return card !== null && card !== old && !document.querySelector('.htmx-request, .htmx-settling, .htmx-swapping');
  }, before, { timeout: 20000 });
}

// Tarea finalizada en un workspace cuyo `origin` apunta al GitLab mock.
async function mrTask(ctx, key) {
  await saveSettings(ctx, GOOD_TOKEN);
  const t = await finishedTask(ctx, key, { origin: `${GITLAB_URL}/e2e/${key}-${tag}.git` });
  await openMrTab(ctx);
  return t;
}

const baseTests = [
    {
      name: 'save_code_host_settings + get_code_host_settings: guardar URL y token los persiste',
      fn: async (ctx) => {
        await saveSettings(ctx, GOOD_TOKEN);
        await gotoGitlabSettings(ctx);
        const url = await ctx.page.getByLabel(/^URL de GitLab/).first().inputValue();
        ctx.assert(url.replace(/\/$/, '') === GITLAB_URL, `URL no persistida: "${url}"`);
        const token = await ctx.page.getByLabel(/^Token de acceso personal/).first().inputValue();
        ctx.assert(token === '', 'el token guardado no debe volver a mostrarse');
        ctx.assert(await ctx.page.getByPlaceholder(/déjalo vacío para conservarlo/).count() > 0,
          'falta el placeholder que indica token ya guardado');
      },
    },
    {
      name: 'test_code_host_connection: con token válido muestra "Conectado como"',
      fn: async (ctx) => {
        await saveSettings(ctx, GOOD_TOKEN);
        await ctx.page.getByRole('button', { name: 'Probar conexión' }).first().click();
        await ctx.page.getByText(/Conectado como e2e-user/).first().waitFor({ timeout: 15000 });
      },
    },
    {
      name: 'test_code_host_connection: con token inválido muestra el error y no "Conectado"',
      fn: async (ctx) => {
        await saveSettings(ctx, 'gl-bad-token');
        await ctx.page.getByRole('button', { name: 'Probar conexión' }).first().click();
        await ctx.page.getByText(/401|Unauthorized|no autorizado|rechaz/i).first().waitFor({ timeout: 15000 });
        ctx.assert(await ctx.page.getByText(/Conectado como/).count() === 0, 'mostró "Conectado" con token inválido');
        await saveSettings(ctx, GOOD_TOKEN); // restaura el estado para el resto de tests
      },
    },
    {
      name: 'get_task_merge_request: una rama sin MR ofrece crearlo',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-none');
        await ctx.page.getByText('Esta rama aún no tiene merge/pull request.').first().waitFor({ timeout: 20000 });
        await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().waitFor({ timeout: 5000 });
      },
    },
    {
      name: 'create_task_merge_request: crear el MR lo muestra como abierto',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-create');
        await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().click();
        await ctx.page.getByText('abierto', { exact: true }).first().waitFor({ timeout: 25000 });
        ctx.assert(await ctx.page.getByRole('button', { name: /^Mezclar/ }).count() > 0, 'falta el botón Mezclar');
      },
    },
    {
      name: 'merge_task_merge_request: Mezclar deja el MR como mezclado',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-merge');
        await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().click();
        await ctx.page.getByText('abierto', { exact: true }).first().waitFor({ timeout: 25000 });
        await ctx.page.getByRole('button', { name: /^Mezclar/ }).first().click();
        // ConfirmPanel inline: el botón de confirmación también se llama "Mezclar".
        const confirm = ctx.page.locator('button.btn-primary', { hasText: /^Mezclar$/ }).first();
        await confirm.waitFor({ timeout: 8000 });
        await confirm.click();
        await ctx.page.getByText('mezclado', { exact: true }).first().waitFor({ timeout: 25000 });
      },
    },
    {
      name: 'push_task_branch: "Subir cambios" publica la rama en origin',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-push');
        await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().click();
        await ctx.page.getByText('abierto', { exact: true }).first().waitFor({ timeout: 25000 });
        await ctx.page.getByRole('button', { name: 'Subir cambios' }).first().click();
        await ctx.page.getByText('Subido a origin · ahora').first().waitFor({ timeout: 25000 });
      },
    },
  ];

// The poll number of a reload request of the panel (`.../merge-request?poll=N`), or null for any other request.
function pollOf(url) {
  const u = new URL(url);
  if (!u.pathname.endsWith('/merge-request') || !u.searchParams.has('poll')) return null;
  return Number(u.searchParams.get('poll'));
}

// Records the poll number of every reload the browser sends, in the order it sends them.
function recordPolls(page) {
  const polls = [];
  const onRequest = (req) => {
    const n = pollOf(req.url());
    if (n !== null) polls.push(n);
  };
  page.on('request', onRequest);
  return { polls, stop: () => page.off('request', onRequest) };
}

// Pauses the fake clock once the panel has mounted. The tab mounts its panel on its own timers, and a clock paused
// before that would leave them waiting. From then on only clock.runFor() moves time.
async function pauseClockWhenMounted(ctx) {
  await ctx.page.locator('[data-testid="mr-card"] input[name="title"]').first().waitFor({ timeout: 15000 });
  await ctx.page.clock.pauseAt(new Date(Date.now() + 1000));
}

// Fires the panel's reload timer (htmx `every 10s`, which the fake clock runs) and waits until the reload has landed:
// the request is answered and the panel either shows the next reload (poll=n+1) or no longer polls.
async function tick(ctx, n) {
  const page = ctx.page;
  ctx.assert(await page.getByTestId('mr-poll').count() === 1, `no reload timer before poll=${n}`);
  // htmx runs the settle step of a swap 20 ms later, on a timer too; a reload timer set by that step is due 20 ms after
  // the swap. Flushing those 20 ms first keeps every runFor(10000) window firing exactly one reload.
  await page.clock.runFor(20);
  const answered = page.waitForResponse((r) => pollOf(r.url()) === n, { timeout: 10000 });
  await page.clock.runFor(10000);
  const response = await answered;
  ctx.assert(response.status() === 200, `poll=${n} answered ${response.status()}`);
  await page.waitForFunction((next) => {
    const poll = document.querySelector('[data-testid="mr-poll"]');
    return poll === null || poll.getAttribute('hx-get').endsWith(`poll=${next}`);
  }, n + 1, { timeout: 10000 });
}

// The Go copy (end2end/go/code_hosting.e2e.cjs) runs these tests too, so they are exported.
const mrPanelTests = [
    {
      name: 'mr panel reload: the chip moves from CI running to conflicts without a refresh, the poll number advances and polling stops',
      fn: async (ctx) => {
        const page = ctx.page;
        // The fake clock is installed before the task loads (it is per context). It is paused once the tab is open, so
        // the reload timer only fires on clock.runFor(); nothing waits on real time.
        await page.clock.install();
        await mrTaskWithPanel(ctx, 'mr-reload');
        await pauseClockWhenMounted(ctx);
        const recorded = recordPolls(page);
        try {
          await createMergeRequest(ctx, `reload ${tag} [checking-then-conflict]`);
          await page.locator('[data-testid="mr-phase"][data-phase="ci_running"]').first().waitFor({ timeout: 25000 });
          await shot(ctx, 'mr-1-checking.png');

          // Counting rule (end2end/gitlab_mock.cjs): the create render is the first single-request read, poll n is read
          // n+1, and the mock answers "conflict" from read 5 on. So polls 1-3 still show the check running and poll 4 shows
          // the conflict, with no refresh pressed.
          const conflictPoll = 4;
          for (let n = 1; n < conflictPoll; n++) {
            await tick(ctx, n);
            ctx.assert(await page.locator('[data-testid="mr-phase"][data-phase="ci_running"]').count() === 1, `poll=${n} should still show the check running`);
          }
          await tick(ctx, conflictPoll);
          await page.locator('[data-testid="mr-phase"][data-phase="conflicts"]').first().waitFor({ timeout: 5000 });
          await shot(ctx, 'mr-2-conflicts-after-poll.png');

          // htmx re-reads the poll URL the morph wrote: the numbers advance one by one, from 1.
          const expected = Array.from({ length: conflictPoll }, (_, i) => i + 1);
          ctx.assert(JSON.stringify(recorded.polls) === JSON.stringify(expected), `expected polls ${JSON.stringify(expected)}, saw ${JSON.stringify(recorded.polls)}`);

          // Settled: no poll element, and no reload leaves the browser however long the clock runs.
          ctx.assert(await page.getByTestId('mr-poll').count() === 0, 'a settled panel still has the poll element');
          const settledAt = recorded.polls.length;
          await page.clock.runFor(30000);
          await page.waitForTimeout(500);
          ctx.assert(recorded.polls.length === settledAt, `polling continued after the conflict: ${JSON.stringify(recorded.polls)}`);
        } finally {
          recorded.stop();
        }
      },
    },
    {
      name: 'mr panel pause: a CI that never settles stops the reloads at the cap (poll=30), shows the refresh hint and no poll element',
      fn: async (ctx) => {
        const page = ctx.page;
        await page.clock.install();
        await mrTaskWithPanel(ctx, 'mr-cap');
        await pauseClockWhenMounted(ctx);
        const recorded = recordPolls(page);
        try {
          await createMergeRequest(ctx, `cap ${tag} [checking]`);
          await page.getByTestId('mr-poll').first().waitFor({ state: 'attached', timeout: 25000 });
          const pollPath = await page.getByTestId('mr-poll').first().getAttribute('hx-get');
          ctx.assert(/poll=1$/.test(pollPath), `the first reload path must carry poll=1, saw ${pollPath}`);

          // The merge check never settles: each reload asks for the next poll, until the cap of 30 (10 s each).
          const cap = 30;
          for (let n = 1; n <= cap; n++) await tick(ctx, n);

          await page.getByTestId('mr-poll-paused').first().waitFor({ timeout: 10000 });
          ctx.assert(await page.getByTestId('mr-poll').count() === 0, 'the capped panel still polls');
          ctx.assert(/pausada/.test(await page.getByTestId('mr-poll-paused').first().innerText()), 'the paused hint is not shown in Spanish');
          const expected = Array.from({ length: cap }, (_, i) => i + 1);
          ctx.assert(JSON.stringify(recorded.polls) === JSON.stringify(expected), `expected polls 1..${cap}, saw ${JSON.stringify(recorded.polls)}`);
          await shot(ctx, 'mr-3-paused.png');

          // Paused: no further reload, however long the clock runs.
          const settledAt = recorded.polls.length;
          await page.clock.runFor(30000);
          await page.waitForTimeout(500);
          ctx.assert(recorded.polls.length === settledAt, `a paused panel kept reloading: ${JSON.stringify(recorded.polls)}`);
        } finally {
          recorded.stop();
        }
      },
    },
    {
      name: 'mr panel busy: Create and Refresh are disabled with htmx-request while their request is in flight',
      fn: async (ctx) => {
        const page = ctx.page;
        await mrTaskWithPanel(ctx, 'mr-busy');
        // Hold the POST that creates the request, and later the GET of the refresh (not the polls), until released.
        const held = [];
        let holding = null;
        await page.route((url) => url.pathname.endsWith('/merge-request'), (route) => {
          const req = route.request();
          if (req.method() === holding && !new URL(req.url()).searchParams.has('poll')) held.push(route);
          else route.continue();
        });

        holding = 'POST';
        await page.locator('[data-testid="mr-card"] input[name="title"]').first().fill(`busy ${tag}`);
        await page.locator('[data-testid="mr-card"] button[type="submit"]').first().click();
        await waitUntil(() => held.length > 0, 'the create request never left the browser');
        const submit = page.locator('[data-testid="mr-card"] button[type="submit"]').first();
        ctx.assert(await submit.isDisabled(), 'the submit button is not disabled while the request is in flight');
        ctx.assert(/htmx-request/.test((await submit.getAttribute('class')) || ''), 'the submit button does not carry htmx-request');
        await shot(ctx, 'mr-4-create-busy.png');
        holding = null;
        for (const route of held.splice(0)) await route.continue();
        await page.locator('[data-testid="mr-phase"]').first().waitFor({ timeout: 25000 });

        holding = 'GET';
        const before = held.length;
        await page.getByTestId('mr-refresh').first().click();
        await waitUntil(() => held.length > before, 'the refresh request never left the browser');
        const refresh = page.getByTestId('mr-refresh').first();
        ctx.assert(await refresh.isDisabled(), 'the refresh button is not disabled while it reloads');
        ctx.assert(/htmx-request/.test((await refresh.getAttribute('class')) || ''), 'the refresh button does not carry htmx-request');
        holding = null;
        for (const route of held.splice(0)) await route.continue();
        await page.getByTestId('mr-refresh').first().waitFor({ state: 'visible' });
      },
    },
];

module.exports = {
  name: 'code_hosting',
  tests: [...baseTests, ...mrPanelTests],
  mrPanelTests,
};

// Standalone run (IWF_E2E_SCRIPTS=end2end/code_hosting.e2e.cjs), one fresh page per test, as run.e2e.cjs does.
// IWF_E2E_ONLY keeps the tests whose name contains the text.
if (require.main === module) {
  const harness = require('./harness.cjs');
  const only = process.env.IWF_E2E_ONLY || '';
  (async () => {
    const browser = await harness.launchBrowser();
    let failed = 0;
    try {
      for (const t of module.exports.tests.filter((x) => x.name.includes(only))) {
        const started = Date.now();
        const ctx = await harness.makePage();
        try {
          await t.fn(ctx);
          console.log(`  ✔ ${t.name}  (${Date.now() - started} ms)`);
        } catch (e) {
          failed++;
          console.log(`  ✖ ${t.name}\n    ${e.message}`);
        } finally {
          await ctx.close().catch(() => {});
        }
      }
    } finally {
      await browser.close();
    }
    process.exit(failed ? 1 : 0);
  })();
}

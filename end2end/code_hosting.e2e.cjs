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
const goTasks = require('./go/tasks_actions.e2e.cjs').helpers;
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

async function openMrTab(ctx) {
  await ctx.page.getByRole('tab', { name: 'PR / MR' }).first().click();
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

// The MR panel tests. The Go copy (end2end/go/code_hosting.e2e.cjs) runs them too, so they are exported.
const mrPanelTests = [
    {
      name: 'mr panel reload: the chip moves from CI running to conflicts without a refresh, the poll number advances and polling stops',
      fn: async (ctx) => {
        const page = ctx.page;
        await mrTaskWithPanel(ctx, 'mr-reload');
        // Every automatic reload is a request to the panel with ?poll=N; record N in the order the browser sends them.
        const polls = [];
        const onRequest = (req) => {
          const url = new URL(req.url());
          if (url.pathname.endsWith('/merge-request') && url.searchParams.has('poll')) polls.push(Number(url.searchParams.get('poll')));
        };
        page.on('request', onRequest);
        try {
          await createMergeRequest(ctx, `reload ${tag} [checking-then-conflict]`);
          await page.locator('[data-testid="mr-phase"][data-phase="ci_running"]').first().waitFor({ timeout: 25000 });
          await shot(ctx, 'mr-1-checking.png');

          // The mock answers "checking" for its first reads, then "conflict": the panel gets there by itself, no refresh pressed.
          await page.locator('[data-testid="mr-phase"][data-phase="conflicts"]').first().waitFor({ timeout: 50000 });
          await shot(ctx, 'mr-2-conflicts-after-poll.png');

          // htmx must re-read the poll URL the morph wrote: the numbers have to advance, not repeat.
          ctx.assert(polls.length >= 2, `expected at least two automatic reloads, saw ${JSON.stringify(polls)}`);
          ctx.assert(polls[0] === 1, `the first reload must be poll=1, saw ${JSON.stringify(polls)}`);
          ctx.assert(polls.every((n, i) => i === 0 || n > polls[i - 1]), `poll numbers do not advance: ${JSON.stringify(polls)}`);

          // Settled: the poll element is gone and no further reload leaves the browser.
          await page.waitForTimeout(1000);
          const settledAt = polls.length;
          ctx.assert(await page.getByTestId('mr-poll').count() === 0, 'a settled panel still has the poll element');
          await page.waitForTimeout(11000);
          ctx.assert(polls.length === settledAt, `polling continued after the conflict: ${JSON.stringify(polls)}`);
        } finally {
          page.off('request', onRequest);
        }
      },
    },
    {
      name: 'mr panel pause: at the reload cap a running CI shows the refresh hint and no poll element',
      fn: async (ctx) => {
        const page = ctx.page;
        await mrTaskWithPanel(ctx, 'mr-cap');
        await createMergeRequest(ctx, `cap ${tag} [checking]`);
        await page.getByTestId('mr-poll').first().waitFor({ state: 'attached', timeout: 25000 });
        const pollPath = await page.getByTestId('mr-poll').first().getAttribute('hx-get');
        ctx.assert(/poll=1$/.test(pollPath), `the first reload path must carry poll=1, saw ${pollPath}`);
        // Thirty reloads take five minutes: ask for the reload at the cap directly, through htmx as the panel does.
        const capPath = pollPath.replace(/poll=\d+$/, 'poll=30');
        await page.evaluate((url) => {
          const panel = document.querySelector('[id^="code-host-mr-"]');
          htmx.ajax('GET', url, { target: '#' + panel.id, swap: 'morph:outerHTML' });
        }, capPath);
        await page.getByTestId('mr-poll-paused').first().waitFor({ timeout: 10000 });
        ctx.assert(await page.getByTestId('mr-poll').count() === 0, 'the capped panel still polls');
        ctx.assert(/pausada/.test(await page.getByTestId('mr-poll-paused').first().innerText()), 'the paused hint is not shown in Spanish');
        await shot(ctx, 'mr-3-paused.png');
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

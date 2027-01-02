// end2end/go/areas/agent_modes/agent_model_catalog.e2e.cjs
// Model catalog snapshot of the agent bar and the task form (odd/tasks/model-catalog-snapshot.md, T6).
// The models of each runtime are stored by the background refresh (boot, periodic and manual); the screens read the
// stored list and never wait for the agent CLI.
//
// The runtime is gentle-shell, whose binary is tests/fixtures/smoke_gentle_shell.sh. Its answer to `--list-models` is
// controlled by files under $HOME/fake-models (tests/fixtures/fake_models.sh): `mode` (ok | fail | slow), `models` and
// `delay`. The server and this process share the isolated HOME of run_go.sh.
//
// How each case gets its state:
// - The boot refresh stores the default list (fake-alpha, fake-beta). Case (a) reads it.
// - The bar and the task form show "Cargando modelos…" only while the runtime has no stored list. Cases (b) and (e)
//   remove the stored row of the runtime (the first listing has not landed), then list again through
//   POST /agent-settings/models/refresh, the endpoint of the bar's refresh button.
// - The periodic refresh runs every 5 minutes, so cases (c) and (d) press the bar's own refresh button.
// Every test starts from what it needs and restores the fake's files in its finally block.
//
// The suite runs in Spanish (the language cookie of the harness). Each test registers its own git repo where needed.
const fs = require('fs');
const path = require('path');
const { execFileSync, execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const RUNTIME = 'gentle-shell';
const BAR = '#agent-settings-bar';
const REFRESH_PATH = '/agent-settings/models/refresh';
const DEFAULT_MODELS = 'anthropic fake-alpha\nanthropic fake-beta\n';
const NEW_MODELS = 'anthropic fake-gamma\n';
const LOADING_TEXT = 'Cargando modelos…';
const REFRESH_LABEL = 'Actualizar modelos';
const NOTICE_TEXT = 'actualización de modelos falló';

// ---- fake agent control ----

// The HOME of the server, where tests/fixtures/fake_models.sh reads its files.
function fakeDir() {
  if (!process.env.HOME) throw new Error('HOME is not set: run this suite through end2end/go/run_go.sh');
  return path.join(process.env.HOME, 'fake-models');
}

// Sets how the fake answers `--list-models` from now on. Missing fields take the defaults.
function setFakeListing({ mode = 'ok', models = DEFAULT_MODELS, delay = 4 } = {}) {
  const dir = fakeDir();
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, 'mode'), `${mode}\n`);
  fs.writeFileSync(path.join(dir, 'models'), models);
  fs.writeFileSync(path.join(dir, 'delay'), `${delay}\n`);
}

// ---- stored snapshot ----

const SQLITE_SCRIPT = [
  'import sqlite3, sys',
  'db = sqlite3.connect(sys.argv[1], timeout=10)',
  'db.execute("DELETE FROM agent_model_catalog WHERE runtime = ?", (sys.argv[2],))',
  'db.commit()',
].join('\n');

// Removes the stored list of the runtime: the next screen sees that the first listing has not landed.
function forgetStoredListing() {
  const file = process.env.IWF_E2E_DB_PATH;
  if (!file) throw new Error('IWF_E2E_DB_PATH is not set: run this suite through end2end/go/run_go.sh');
  execFileSync('python3', ['-I', '-c', SQLITE_SCRIPT, file, RUNTIME], { encoding: 'utf8' });
}

// Lists the models of the selected runtime again, the way the bar's refresh button does. Resolves to the response.
function refreshListing(ctx) {
  return ctx.page.context().request.post(ctx.base + REFRESH_PATH);
}

// Lists again and fails the case when the endpoint does not answer 200.
async function refreshOk(ctx) {
  const res = await refreshListing(ctx);
  if (!res.ok()) throw new Error(`POST ${REFRESH_PATH} respondió ${res.status()}`);
  return res;
}

// Returns the fake to its default answer and lists again, so the stored list is the default one.
async function restoreDefaultListing(ctx) {
  setFakeListing();
  await refreshOk(ctx);
}

// ---- bar helpers ----

// Counts the htmx swaps of the bar and their settles, so a click is not sent to a bar htmx has not settled yet.
const BAR_SETTLE_SCRIPT = `
  window.__iwfBarSwaps = 0;
  window.__iwfBarSettles = 0;
  const inBar = (e) => {
    const el = (e.detail && e.detail.elt) || e.target;
    return !!(el && el.closest && el.closest('#agent-settings-bar'));
  };
  document.addEventListener('htmx:afterSwap', (e) => { if (inBar(e)) window.__iwfBarSwaps++; }, true);
  document.addEventListener('htmx:afterSettle', (e) => { if (inBar(e)) window.__iwfBarSettles++; }, true);
`;

async function waitForBarSettled(page, { timeout = 10000 } = {}) {
  await page.waitForFunction(
    () => window.__iwfBarSwaps > 0 && window.__iwfBarSwaps === window.__iwfBarSettles,
    null,
    { timeout }
  );
}

// Opens /settings, where the bar lives, and waits until its runtime selector is drawn.
async function goToSettingsBar(ctx) {
  await ctx.page.addInitScript(BAR_SETTLE_SCRIPT);
  await ctx.goto('/settings');
  await ctx.page.locator(`${BAR} select`).first().waitFor({ timeout: 15000 });
}

// What the bar shows now: whether it is still loading the models, the options of its Modelo select and the notice of a
// failed refresh (empty when there is none). Read in the page, so no locator is involved.
async function barState(ctx) {
  return ctx.page.evaluate((barSelector) => {
    const bar = document.querySelector(barSelector);
    if (!bar) return null;
    const text = bar.textContent || '';
    const modelo = Array.from(bar.querySelectorAll('.select-pill')).find((pill) => pill.textContent.includes('Modelo'));
    const select = modelo ? modelo.querySelector('select') : null;
    return {
      loading: text.includes('Cargando modelos…'),
      options: select ? Array.from(select.options).map((option) => option.text.trim()) : [],
      notice: text.includes('actualización de modelos falló') ? text : '',
    };
  }, BAR);
}

// Polls the bar until check(state) holds. Fails with the last state read, so the evidence is in the message.
async function waitForBar(ctx, check, what, { timeout = 15000 } = {}) {
  const start = Date.now();
  let state = null;
  while (Date.now() - start < timeout) {
    state = await barState(ctx);
    if (state && check(state)) return state;
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  throw new Error(`${what}: no se cumplió en ${timeout} ms (último estado: ${JSON.stringify(state)})`);
}

async function clickRefresh(ctx) {
  await waitForBarSettled(ctx.page);
  await ctx.page.locator(BAR).getByRole('button', { name: REFRESH_LABEL }).click();
}

// Marks the page: a reload (not a morph of the bar) would drop the mark.
async function markPage(ctx) {
  await ctx.page.evaluate(() => { window.__iwfNotReloaded = true; });
}

async function pageWasNotReloaded(ctx) {
  return ctx.page.evaluate(() => window.__iwfNotReloaded === true);
}

// ---- task form helpers ----

// Registers a workspace from the Workspaces screen and waits until it is listed.
async function registerWs(ctx, name) {
  const dir = path.join(TMP, `model-catalog-repo-${name}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `model catalog ${name}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  return { name, dir };
}

// ---- tests ----
module.exports = {
  name: 'agent_model_catalog',
  tests: [
    {
      name: 'list_models_stored: el select Modelo muestra los modelos que dejó el listado de fondo',
      fn: async (ctx) => {
        // Nothing is changed here: the boot refresh stored the default list of the fake.
        await goToSettingsBar(ctx);
        const state = await waitForBar(ctx, (s) => !s.loading && s.options.includes('fake-alpha'), 'la lista de modelos de la barra');
        ctx.assert(state.options.includes('fake-alpha'), `falta fake-alpha en el select Modelo: ${state.options.join(', ')}`);
        ctx.assert(state.options.includes('fake-beta'), `falta fake-beta en el select Modelo: ${state.options.join(', ')}`);
        ctx.assert(state.notice === '', `la barra muestra un aviso sin fallo: ${state.notice}`);
      },
    },
    {
      name: 'loading: sin listado guardado la barra muestra "Cargando modelos…" sin esperar al agente y luego la lista, sin recargar',
      fn: async (ctx) => {
        try {
          setFakeListing({ mode: 'ok' });
          forgetStoredListing();
          // The listing takes 5 s. The bar must answer with the loading state while it runs.
          setFakeListing({ mode: 'slow', delay: 5 });
          let landed = false;
          const listing = refreshListing(ctx).then((res) => { landed = true; return res; });
          await goToSettingsBar(ctx);
          await waitForBar(ctx, (s) => s.loading, `"${LOADING_TEXT}" visible`);
          ctx.assert(!landed, 'el listado terminó antes de que la barra mostrara "Cargando modelos…"');
          await markPage(ctx);
          const state = await waitForBar(ctx, (s) => !s.loading && s.options.includes('fake-alpha'), 'la lista llega a la barra', { timeout: 15000 });
          ctx.assert(state.options.includes('fake-beta'), `falta fake-beta en el select Modelo: ${state.options.join(', ')}`);
          ctx.assert((await listing).ok(), 'el listado de fondo no respondió 200');
          ctx.assert(await pageWasNotReloaded(ctx), 'la página se recargó en lugar de reemplazar la barra');
        } finally {
          await restoreDefaultListing(ctx).catch(() => {});
        }
      },
    },
    {
      name: 'refresh_failure: tras un refresco fallido la lista anterior se mantiene y aparece el aviso',
      fn: async (ctx) => {
        try {
          setFakeListing({ mode: 'ok' });
          await refreshOk(ctx);
          await goToSettingsBar(ctx);
          await waitForBar(ctx, (s) => s.options.includes('fake-alpha'), 'la lista guardada en la barra');
          await markPage(ctx);
          setFakeListing({ mode: 'fail' });
          await clickRefresh(ctx);
          const state = await waitForBar(ctx, (s) => s.notice !== '', 'el aviso de la última actualización fallida');
          ctx.assert(state.options.includes('fake-alpha') && state.options.includes('fake-beta'), `la lista anterior no se mantuvo: ${state.options.join(', ')}`);
          ctx.assert(!state.loading, 'la barra muestra "Cargando modelos…" con una lista guardada');
          ctx.assert(state.notice.includes('fallo simulado al listar modelos'), `el aviso no trae el error del agente: ${state.notice}`);
          ctx.assert(state.notice.includes(NOTICE_TEXT), `el aviso no es el de la última actualización: ${state.notice}`);
          ctx.assert(await pageWasNotReloaded(ctx), 'la página se recargó en lugar de reemplazar la barra');
        } finally {
          // Leaves the fake answering ok: the next refresh (the test of the recovery, or any other suite) lists again.
          setFakeListing();
        }
      },
    },
    {
      name: 'refresh_recovery: el botón de actualizar vuelve a listar, quita el aviso y muestra la lista nueva',
      fn: async (ctx) => {
        try {
          setFakeListing({ mode: 'fail' });
          await refreshOk(ctx);
          await goToSettingsBar(ctx);
          await waitForBar(ctx, (s) => s.notice !== '', 'el aviso de la última actualización fallida');
          setFakeListing({ mode: 'ok', models: NEW_MODELS });
          await markPage(ctx);
          await clickRefresh(ctx);
          const state = await waitForBar(ctx, (s) => s.notice === '' && s.options.includes('fake-gamma'), 'la lista nueva sin aviso');
          ctx.assert(!state.options.includes('fake-alpha'), `la lista vieja sigue en la barra: ${state.options.join(', ')}`);
          ctx.assert(await pageWasNotReloaded(ctx), 'la página se recargó en lugar de reemplazar la barra');
        } finally {
          await restoreDefaultListing(ctx).catch(() => {});
        }
      },
    },
    {
      name: 'task_form: la sección de agente muestra "Cargando modelos…" y luego los modelos',
      fn: async (ctx) => {
        try {
          const ws = await registerWs(ctx, `mc-form-${tag}`);
          setFakeListing({ mode: 'ok' });
          forgetStoredListing();
          await ctx.goto('/');
          await ctx.page.locator('#board-sidebar').getByRole('link', { name: ws.name }).first().click();
          await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
          await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
          const form = ctx.page.locator('form:has(select[name=workspace_id]):visible');
          await form.locator('input[name=show_advanced]').check();
          const loading = form.getByText(LOADING_TEXT);
          await loading.first().waitFor({ state: 'visible', timeout: 15000 });
          // The loading line is visible, so the listing lands now; the section polls and replaces the line.
          await refreshOk(ctx);
          await loading.first().waitFor({ state: 'detached', timeout: 15000 });
          const models = await form.locator('select[name=agent_model]').evaluate((sel) =>
            Array.from(sel.options).map((option) => option.text.trim())
          );
          // The form labels each model as provider/model.
          ctx.assert(models.includes('anthropic/fake-alpha'), `falta anthropic/fake-alpha en el select de modelo del formulario: ${models.join(', ')}`);
          ctx.assert(models.includes('anthropic/fake-beta'), `falta anthropic/fake-beta en el select de modelo del formulario: ${models.join(', ')}`);
        } finally {
          await restoreDefaultListing(ctx).catch(() => {});
        }
      },
    },
  ],
};

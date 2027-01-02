// end2end/go/areas/bots_morph_refresh/bots_schedules_morph.e2e.cjs
// Go-mode e2e of the schedules tab with the no-reload assertion on every step (odd/tasks/bots.md, T9a; S5, S6, S14): create a
// schedule, refuse a "when" that is not understood and keep what was typed, run a schedule now and see its failure, run one that
// stays in progress, open its output, stop it, and delete a schedule. Every step checks that the document was not reloaded and
// that the swaps are morphs (see _bots_helpers.cjs). A local provider that never answers keeps a run in progress; another one
// refuses the connection, so its run fails. Run it alone with `end2end/go/run_go.sh bots_schedules_morph`.
const http = require('http');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBot, openBotTab, waitNotice } = helpers;

const TAG = Date.now().toString();
const HANG_PROVIDER = `Colgado morph ${TAG}`;
const DEAD_PROVIDER = `Caído morph ${TAG}`;
const BOT = `Bot programa morph ${TAG}`;
const DEAD_BOT = `Bot sin conexión morph ${TAG}`;
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-schedules-morph-e2e-${TAG}`);
const SCHEDULE = `Resumen morph ${TAG}`;
const SLOW_SCHEDULE = `Lenta morph ${TAG}`;
const DEAD_SCHEDULE = `Falla morph ${TAG}`;
const REJECTED = `Rechazada morph ${TAG}`;

// The local provider that never answers. A run that calls it stays in progress until it is stopped. It is unref'd, so the
// runner exits even when a test fails before the last one closes it.
let hang = null;
let hangPort = 0;
async function startHangingProvider() {
  if (hang) return hangPort;
  // It never answers a chat call, but its models list answers at once: the bot form asks for it.
  hang = http.createServer((req, res) => {
    if (req.method === 'GET' && req.url.endsWith('/models')) {
      res.writeHead(200, { 'content-type': 'application/json' });
      res.end(JSON.stringify({ data: [{ id: 'llama3' }] }));
      return;
    }
    req.resume();
  });
  await new Promise((resolve, reject) => {
    hang.once('error', reject);
    hang.listen(0, '127.0.0.1', resolve);
  });
  hang.unref();
  hangPort = hang.address().port;
  return hangPort;
}

// The schedules screen of the open bot, and the card or run of a name in it.
const screen = (ctx) => visible(ctx, '[data-bot-schedules]');
const card = (ctx, name) => visible(ctx, '[data-schedule]').filter({ hasText: name });
const run = (ctx, name) => visible(ctx, '[data-execution]').filter({ hasText: name });

// Opens the editor of a new schedule from the schedules screen.
async function openNewSchedule(ctx) {
  await screen(ctx).getByRole('button', { name: 'Nueva programación', exact: true }).click();
  await visible(ctx, '[data-schedule-editor]').waitFor({ timeout: 10000 });
}

// Fills the schedule editor on the screen and saves it.
async function saveSchedule(ctx, values) {
  const editor = visible(ctx, '[data-schedule-editor]');
  await editor.locator('input[name="name"]').fill(values.name);
  await editor.locator('textarea[name="prompt"]').fill(values.prompt);
  await editor.locator('input[name="when"]').fill(values.when);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
}

// Opens the bot's schedules tab from its page. The page is opened by a load, then the document is marked.
async function openSchedules(ctx, name) {
  await openBot(ctx, name);
  await openBotTab(ctx, 'Automatizaciones', '[data-bot-schedules]');
  await markDocument(ctx);
}

module.exports = {
  name: 'bots_schedules_morph',
  tests: [
    {
      name: 'programaciones: una cuándo que no se entiende se rechaza, conserva lo escrito y la cancelación no recarga',
      fn: async (ctx) => {
        const port = await startHangingProvider();
        await createProvider(ctx, { name: HANG_PROVIDER, baseURL: `http://127.0.0.1:${port}/v1` });
        await createBot(ctx, { name: BOT, provider: HANG_PROVIDER, workdir: WORKDIR });
        await openSchedules(ctx, BOT);

        await openNewSchedule(ctx);
        await saveSchedule(ctx, { name: REJECTED, prompt: 'Conserva esto.', when: 'cuando me acuerde' });
        await waitNotice(ctx, 'La acción falló:');
        await checkStep(ctx, 'cuándo rechazado');
        const kept = visible(ctx, '[data-schedule-editor]');
        ctx.assert((await kept.locator('input[name="name"]').inputValue()) === REJECTED, 'el nombre escrito no se conserva');
        ctx.assert((await kept.locator('input[name="when"]').inputValue()) === 'cuando me acuerde', 'el cuándo escrito no se conserva');

        await kept.getByRole('button', { name: 'Cancelar', exact: true }).click();
        await screen(ctx).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar la programación rechazada');
        ctx.assert((await card(ctx, REJECTED).count()) === 0, 'una programación rechazada se guardó');
      },
    },
    {
      name: 'programaciones: crear una sin recargar la página y verla en la lista',
      fn: async (ctx) => {
        await openSchedules(ctx, BOT);
        await openNewSchedule(ctx);
        await saveSchedule(ctx, { name: SCHEDULE, prompt: 'Resume las notas del día.', when: 'cada día a las 9:00' });
        await waitNotice(ctx, 'Programación creada.');
        await checkStep(ctx, 'crear programación');
        await card(ctx, SCHEDULE).waitFor({ timeout: 10000 });
        ctx.assert((await card(ctx, SCHEDULE).count()) === 1, 'la programación creada no aparece en la lista');
      },
    },
    {
      name: 'ejecuciones: ejecutar ya una que no puede conectar acaba como fallida sin recargar la página',
      fn: async (ctx) => {
        await createProvider(ctx, { name: DEAD_PROVIDER, baseURL: 'http://127.0.0.1:9/v1' });
        await createBot(ctx, { name: DEAD_BOT, provider: DEAD_PROVIDER, workdir: WORKDIR, modelFrom: HANG_PROVIDER });
        await openSchedules(ctx, DEAD_BOT);
        await openNewSchedule(ctx);
        await saveSchedule(ctx, { name: DEAD_SCHEDULE, prompt: 'Di hola.', when: 'cada día a las 10:00' });
        await waitNotice(ctx, 'Programación creada.');
        await card(ctx, DEAD_SCHEDULE).getByRole('button', { name: 'Ejecutar ya', exact: true }).click();
        await waitNotice(ctx, 'Ejecución iniciada.');
        await run(ctx, DEAD_SCHEDULE).filter({ hasText: 'Fallida' }).first().waitFor({ timeout: 30000 });
        await checkStep(ctx, 'ejecución fallida');
        ctx.assert((await run(ctx, DEAD_SCHEDULE).filter({ hasText: 'Fallida' }).count()) >= 1, 'la ejecución fallida no aparece en el historial');
      },
    },
    {
      name: 'ejecuciones: ejecutar ya una lenta, ver su salida y parar la ejecución sin recargar la página',
      fn: async (ctx) => {
        // BOT already uses the hanging provider saved by the first test of this suite.
        await openSchedules(ctx, BOT);
        await openNewSchedule(ctx);
        await saveSchedule(ctx, { name: SLOW_SCHEDULE, prompt: 'Trabaja mucho.', when: 'cada día a las 11:00' });
        await waitNotice(ctx, 'Programación creada.');
        await card(ctx, SLOW_SCHEDULE).getByRole('button', { name: 'Ejecutar ya', exact: true }).click();
        await run(ctx, SLOW_SCHEDULE).filter({ hasText: 'En curso' }).first().waitFor({ timeout: 15000 });
        await checkStep(ctx, 'ejecutar ya la lenta');

        const details = run(ctx, SLOW_SCHEDULE).locator('details').first();
        await run(ctx, SLOW_SCHEDULE).locator('summary', { hasText: 'Ver salida' }).click();
        await details.waitFor({ state: 'attached', timeout: 5000 });
        ctx.assert((await details.evaluate((el) => el.open)) === true, 'la salida no se abre al pedirla');
        await checkStep(ctx, 'ver la salida de una ejecución');

        await run(ctx, SLOW_SCHEDULE).getByRole('button', { name: 'Parar esta ejecución', exact: true }).click();
        await waitNotice(ctx, 'Parada pedida.');
        await run(ctx, SLOW_SCHEDULE).filter({ hasText: 'Parada' }).first().waitFor({ timeout: 30000 });
        await checkStep(ctx, 'parar una ejecución');
      },
    },
    {
      name: 'programaciones: borrar una sin recargar la página la quita de la lista',
      fn: async (ctx) => {
        await openSchedules(ctx, BOT);
        await card(ctx, SCHEDULE).getByRole('button', { name: 'Eliminar', exact: true }).click();
        await waitNotice(ctx, 'Programación eliminada.');
        await checkStep(ctx, 'borrar programación');
        ctx.assert((await card(ctx, SCHEDULE).count()) === 0, 'la programación borrada sigue en la lista');
      },
    },
    {
      name: 'programaciones: cierra el proveedor que no responde',
      fn: async () => {
        if (hang) {
          await new Promise((resolve) => hang.close(resolve));
          hang = null;
        }
      },
    },
  ],
};

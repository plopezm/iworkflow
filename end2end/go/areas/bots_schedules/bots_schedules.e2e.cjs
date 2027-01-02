// end2end/go/areas/bots_schedules/bots_schedules.e2e.cjs
// Go-mode e2e of the schedules tab of a bot (odd/tasks/bots.md, T8a; S5, S6, S10): create, edit, pause, resume, run now,
// stop a run in progress, see a failed run, delete. The history refreshes by itself and keeps the details the reader opened;
// stored text is escaped; the screen morphs every swap, fits 360 px without sideways scrolling, and its controls work from the
// keyboard. A local provider that never answers keeps a run in progress until it is stopped; another one refuses the
// connection, so its run fails. Run it alone with `end2end/go/run_go.sh bots_schedules`.
const fs = require('fs');
const http = require('http');
const os = require('os');
const path = require('path');
const { chooseModel } = require('../../_bots_helpers.cjs');

const SHOT_DIR = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';
const TAG = Date.now().toString();
const HANG_PROVIDER = `Colgado ${TAG}`;
const DEAD_PROVIDER = `Caído ${TAG}`;
const BOT = `Bot horario ${TAG}`;
const DEAD_BOT = `Bot sin conexión ${TAG}`;
// The bots' directory is a folder of the run's temporary directory (never removed by the suite).
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-schedules-e2e-${TAG}`);
const SCHEDULE = `Resumen ${TAG}`;
const SCHEDULE_EDITED = `Resumen editado ${TAG}`;
const DEAD_SCHEDULE = `Falla ${TAG}`;
const SLOW_SCHEDULE = `Lenta ${TAG}`;
const ESCAPED = `<b>negrita ${TAG}</b>`;

// The local provider that never answers a chat call. A run that calls it stays in progress until it is stopped. It is unref'd, so
// the runner exits even when a test fails before the last one closes it. Its models list answers at once (the bot form asks for
// it), so a bot can choose its model here.
let hang = null;
let hangPort = 0;
let hangRequests = 0;
async function startHangingProvider() {
  if (hang) return hangPort;
  hang = http.createServer((req, res) => {
    if (req.method === 'GET' && req.url.endsWith('/models')) {
      res.writeHead(200, { 'content-type': 'application/json' });
      res.end(JSON.stringify({ data: [{ id: 'llama3' }] }));
      return;
    }
    hangRequests += 1;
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

async function shot(ctx, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const file = path.join(SHOT_DIR, name);
  await ctx.page.screenshot({ path: file });
  console.log(`screenshot: ${file}`);
}

// The visible copy of a screen: the dock keeps the tabs that were open, hidden.
const visible = (ctx, selector) => ctx.page.locator(`${selector}:visible`);

// The schedules screen of the open bot, and the card or run of a name in it. The notice is read inside the visible screen:
// the dock keeps other tabs in the page, and a text match there can be a hidden copy.
const screen = (ctx) => visible(ctx, '[data-bot-schedules]');
const notice = (ctx, text) => screen(ctx).locator('[data-schedules-status]').getByText(text).first();

// expectNotice waits for the outcome of an action. When it does not show, the error carries what the status place holds, so a
// missing notice is told apart from a wrong outcome.
async function expectNotice(ctx, text) {
  try {
    await notice(ctx, text).waitFor({ timeout: 10000 });
  } catch (error) {
    const status = await ctx.page
      .evaluate(() => document.querySelector('[data-schedules-status]')?.outerHTML.slice(0, 400) ?? 'no status place')
      .catch((failed) => `unreadable: ${failed.message}`);
    throw new Error(`no notice "${text}"; the status place holds ${status} (${error.message.split('\n')[0]})`);
  }
}
const card = (ctx, name) => visible(ctx, '[data-schedule]').filter({ hasText: name });
const run = (ctx, text) => visible(ctx, '[data-execution]').filter({ hasText: text });

// Creates a local OpenAI-compatible provider. The key is typed and never shown again.
async function createProvider(ctx, name, baseURL) {
  await ctx.goto('/bots/providers');
  await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
  const form = visible(ctx, '[data-provider-editor]');
  await form.locator('input[name="name"]').fill(name);
  await form.locator('select[name="kind"]').selectOption('openai');
  await form.locator('select[name="credential"]').selectOption('api_key');
  await form.locator('input[name="base_url"]').fill(baseURL);
  await form.locator('input[name="secret"]').fill(`sk-e2e-${TAG}`);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Proveedor guardado.').first().waitFor({ timeout: 10000 });
}

// Creates a bot that uses the named provider, from the bots list.
async function createBot(ctx, name, provider) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
  const editor = visible(ctx, '[data-bot-editor]');
  // htmx binds the attributes of a swapped editor when the swap settles; a provider picked before that asks for no models.
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
  await editor.locator('input[name="name"]').fill(name);
  await editor.locator('textarea[name="system_prompt"]').fill('Responde breve.');
  // The model is chosen from the local provider, which lists it. Then the bot takes the provider it is for: a provider that cannot
  // list its models keeps the chosen model selected, as the form does for a stored bot.
  await editor.locator('select[name="chat_provider"]').selectOption({ label: HANG_PROVIDER });
  await chooseModel(editor, 'chat_model', 'llama3');
  if (provider !== HANG_PROVIDER) await editor.locator('select[name="chat_provider"]').selectOption({ label: provider });
  await editor.locator('input[name="workdir"]').fill(WORKDIR);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Bot creado.').first().waitFor({ timeout: 10000 });
}

// Opens the schedules tab of a bot: from its list row to its page, then through the link of the page.
async function openSchedules(ctx, name) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-bot]').filter({ hasText: name }).getByRole('link', { name, exact: true }).click();
  await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
  // The tabs of the bot's page are links that carry role=button, as the memory and skills tabs do.
  await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Automatizaciones', exact: true }).click();
  await screen(ctx).waitFor({ timeout: 10000 });
}

// Fills the schedule editor that is open and saves it.
async function saveSchedule(ctx, values) {
  const editor = visible(ctx, '[data-schedule-editor]');
  await editor.locator('input[name="name"]').fill(values.name);
  await editor.locator('textarea[name="prompt"]').fill(values.prompt);
  await editor.locator('input[name="when"]').fill(values.when);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
}

module.exports = {
  name: 'bots_schedules',
  tests: [
    {
      name: 'programaciones: el bot sin programaciones dice que no hay ninguna y se puede crear una con el teclado',
      fn: async (ctx) => {
        const port = await startHangingProvider();
        await createProvider(ctx, HANG_PROVIDER, `http://127.0.0.1:${port}/v1`);
        await createProvider(ctx, DEAD_PROVIDER, 'http://127.0.0.1:9/v1');
        await createBot(ctx, BOT, HANG_PROVIDER);
        await createBot(ctx, DEAD_BOT, DEAD_PROVIDER);

        await openSchedules(ctx, BOT);
        ctx.assert((await screen(ctx).innerText()).includes('Aún no hay programaciones'), 'el estado vacío no lo dice');
        await shot(ctx, 'schedules-1-empty.png');

        // The one primary action is reachable and operable with the keyboard alone.
        const create = screen(ctx).getByRole('button', { name: 'Nueva programación', exact: true });
        await create.focus();
        await ctx.page.keyboard.press('Enter');
        await visible(ctx, '[data-schedule-editor]').waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-schedule-editor] input[name="name"]').count()) === 1, 'el editor no tiene campo de nombre');
        // The focus moves once htmx has settled the swap, a moment after the editor shows.
        await ctx.page.waitForFunction(() => document.activeElement?.name === 'name', null, { timeout: 5000 }).catch(() => {});
        ctx.assert((await ctx.page.evaluate(() => document.activeElement?.name)) === 'name', 'el foco no pasa al campo de nombre del editor');
      },
    },
    {
      name: 'programaciones: crea una con un cuándo en lenguaje natural y la lista muestra su próxima ejecución',
      fn: async (ctx) => {
        await openSchedules(ctx, BOT);
        await screen(ctx).getByRole('button', { name: 'Nueva programación', exact: true }).click();
        await saveSchedule(ctx, { name: SCHEDULE, prompt: 'Resume las notas del día.', when: 'cada día a las 9:00' });
        await expectNotice(ctx, 'Programación creada.');
        const text = await card(ctx, SCHEDULE).innerText();
        ctx.assert(text.includes('Recurrente'), `la tarjeta no dice que es recurrente: ${text}`);
        ctx.assert(text.includes('0 9 * * *'), `la tarjeta no muestra la expresión cron: ${text}`);
        ctx.assert(text.includes('Próxima ejecución'), `la tarjeta no muestra la próxima ejecución: ${text}`);
        ctx.assert(text.includes('Sin skills adjuntas.'), 'la tarjeta no dice que no tiene skills');
        await shot(ctx, 'schedules-2-created.png');
      },
    },
    {
      name: 'programaciones: un cuándo que no se entiende se rechaza, conserva lo escrito y no guarda nada',
      fn: async (ctx) => {
        const typed = `Escrito ${TAG}`;
        await openSchedules(ctx, BOT);
        await screen(ctx).getByRole('button', { name: 'Nueva programación', exact: true }).click();
        await saveSchedule(ctx, { name: typed, prompt: 'Conserva esto.', when: 'cuando me acuerde' });
        await expectNotice(ctx, 'La acción falló:');
        const kept = visible(ctx, '[data-schedule-editor]');
        ctx.assert((await kept.locator('input[name="name"]').inputValue()) === typed, 'el nombre escrito no se conserva');
        ctx.assert((await kept.locator('textarea[name="prompt"]').inputValue()) === 'Conserva esto.', 'la instrucción no se conserva');
        ctx.assert((await kept.locator('input[name="when"]').inputValue()) === 'cuando me acuerde', 'el cuándo escrito no se conserva');
        await kept.getByRole('button', { name: 'Cancelar', exact: true }).click();
        await screen(ctx).waitFor({ timeout: 10000 });
        await ctx.page.waitForTimeout(300);
        ctx.assert((await ctx.page.evaluate(() => document.activeElement?.hasAttribute('data-schedules-create') === true)), 'al cancelar, el foco no vuelve al botón de nueva programación');
        ctx.assert((await card(ctx, typed).count()) === 0, 'una programación rechazada se guardó');
      },
    },
    {
      name: 'programaciones: pausar, reanudar y editar cambian la tarjeta sin recargar la página',
      fn: async (ctx) => {
        await openSchedules(ctx, BOT);
        await ctx.page.evaluate(() => { window.__iwfSameDocument = 'kept'; });

        await card(ctx, SCHEDULE).getByRole('button', { name: 'Pausar', exact: true }).click();
        await expectNotice(ctx, 'Programación pausada.');
        ctx.assert((await card(ctx, SCHEDULE).innerText()).includes('Pausad'), 'la tarjeta no dice que está pausada');
        ctx.assert((await card(ctx, SCHEDULE).innerText()).includes('Volverá a ejecutarse'), 'una pausada no explica cuándo vuelve');

        await card(ctx, SCHEDULE).getByRole('button', { name: 'Reanudar', exact: true }).click();
        await expectNotice(ctx, 'Programación reanudada.');
        ctx.assert((await card(ctx, SCHEDULE).innerText()).includes('Próxima ejecución'), 'la reanudada no muestra su próxima ejecución');

        await card(ctx, SCHEDULE).getByRole('button', { name: 'Editar', exact: true }).click();
        await visible(ctx, '[data-schedule-editor]').waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-schedule-editor] input[name="name"]').inputValue()) === SCHEDULE, 'el editor no muestra la programación');
        await saveSchedule(ctx, { name: SCHEDULE_EDITED, prompt: 'Resume las notas del día.', when: 'cada día a las 9:00' });
        await expectNotice(ctx, 'Programación guardada.');
        ctx.assert((await card(ctx, SCHEDULE_EDITED).count()) === 1, 'el nombre editado no aparece en la lista');

        ctx.assert((await ctx.page.evaluate(() => window.__iwfSameDocument)) === 'kept', 'una acción recargó el documento');
        await shot(ctx, 'schedules-3-edited.png');
      },
    },
    {
      name: 'ejecuciones: ejecutar ya una que no puede conectar acaba como fallida con su error, y el historial se actualiza solo',
      fn: async (ctx) => {
        await openSchedules(ctx, DEAD_BOT);
        await screen(ctx).getByRole('button', { name: 'Nueva programación', exact: true }).click();
        await saveSchedule(ctx, { name: DEAD_SCHEDULE, prompt: 'Di hola.', when: 'cada día a las 10:00' });
        await expectNotice(ctx, 'Programación creada.');

        let polls = 0;
        ctx.page.on('request', (request) => {
          if (request.url().includes("/schedules/live")) polls += 1;
        });
        await card(ctx, DEAD_SCHEDULE).getByRole('button', { name: 'Ejecutar ya', exact: true }).click();
        await expectNotice(ctx, 'Ejecución iniciada.');

        await run(ctx, DEAD_SCHEDULE).filter({ hasText: 'Fallida' }).first().waitFor({ timeout: 30000 });
        // The card follows its run: once the run ended, the card stops saying it runs and its run button works again, with no action.
        await card(ctx, DEAD_SCHEDULE).getByText('En curso', { exact: true }).waitFor({ state: 'detached', timeout: 15000 });
        ctx.assert(await card(ctx, DEAD_SCHEDULE).getByRole('button', { name: 'Ejecutar ya', exact: true }).isEnabled(), 'la tarjeta sigue sin poder ejecutarse tras terminar la ejecución');
        const failed = await run(ctx, DEAD_SCHEDULE).first().innerText();
        ctx.assert(failed.includes('Error:'), `la ejecución fallida no muestra su error: ${failed}`);
        ctx.assert(failed.includes('Ejecutada ya'), 'la ejecución no dice que la pidió el usuario');
        await shot(ctx, 'schedules-4-failed-run.png');

        // The history asks again by itself, so a run that ends later shows up without a reload.
        await ctx.page.waitForTimeout(6000);
        ctx.assert(polls >= 1, 'el historial no se volvió a pedir solo');

        // The output stays collapsed until it is asked for, and an automatic refresh keeps it open.
        const details = run(ctx, DEAD_SCHEDULE).first().locator('details');
        ctx.assert((await details.evaluate((el) => el.open)) === false, 'la salida aparece abierta sin pedirla');
        await details.locator('summary').click();
        await ctx.page.waitForTimeout(6000);
        ctx.assert((await details.evaluate((el) => el.open)) === true, 'un refresco automático cerró la salida que se abrió');
      },
    },
    {
      name: 'ejecuciones: parar una ejecución en curso la deja como parada',
      fn: async (ctx) => {
        await openSchedules(ctx, BOT);
        await screen(ctx).getByRole('button', { name: 'Nueva programación', exact: true }).click();
        await saveSchedule(ctx, { name: SLOW_SCHEDULE, prompt: 'Trabaja mucho.', when: 'cada día a las 11:00' });
        await expectNotice(ctx, 'Programación creada.');

        const before = hangRequests;
        await card(ctx, SLOW_SCHEDULE).getByRole('button', { name: 'Ejecutar ya', exact: true }).click();
        await run(ctx, SLOW_SCHEDULE).filter({ hasText: 'En curso' }).first().waitFor({ timeout: 15000 });
        ctx.assert(hangRequests > before, 'la ejecución no llegó al proveedor');
        await shot(ctx, 'schedules-5-running.png');

        await run(ctx, SLOW_SCHEDULE).getByRole('button', { name: 'Parar esta ejecución', exact: true }).click();
        await expectNotice(ctx, 'Parada pedida.');
        await run(ctx, SLOW_SCHEDULE).filter({ hasText: 'Parada' }).first().waitFor({ timeout: 30000 });
        ctx.assert((await run(ctx, SLOW_SCHEDULE).count()) >= 1, 'la ejecución parada no aparece en el historial');
      },
    },
    {
      name: 'ejecuciones: el texto guardado se muestra tal cual, sin interpretarse como marcado',
      fn: async (ctx) => {
        await openSchedules(ctx, BOT);
        await screen(ctx).getByRole('button', { name: 'Nueva programación', exact: true }).click();
        await saveSchedule(ctx, { name: ESCAPED, prompt: `<i>cursiva ${TAG}</i>`, when: 'mañana a las 8:30' });
        await expectNotice(ctx, 'Programación creada.');
        ctx.assert((await card(ctx, ESCAPED).innerText()).includes(ESCAPED), 'el nombre con marcado no se muestra como texto');
        // The instruction sits in a collapsed details, so the check counts the elements, not the visible ones.
        ctx.assert((await ctx.page.locator('[data-schedule] b').count()) === 0, 'el nombre se ha interpretado como marcado');
        ctx.assert((await ctx.page.locator('[data-schedule] i').count()) === 0, 'la instrucción se ha interpretado como marcado');
      },
    },
    {
      name: 'programaciones: en 360 px no hay desplazamiento lateral y los botones tienen área de toque de 44 px',
      fn: async (ctx) => {
        await ctx.page.setViewportSize({ width: 360, height: 780 });
        try {
          await openSchedules(ctx, BOT);
          await ctx.page.waitForTimeout(300);
          const overflow = await ctx.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          ctx.assert(overflow <= 0, `la pantalla de 360 px se desplaza ${overflow} px a los lados`);
          const small = [];
          const buttons = screen(ctx).locator('button:visible');
          const count = await buttons.count();
          for (let i = 0; i < count; i += 1) {
            const box = await buttons.nth(i).boundingBox();
            if (box && box.height < 43.5) small.push(`${(await buttons.nth(i).innerText()).trim()} ${Math.round(box.height)}px`);
          }
          ctx.assert(small.length === 0, `botones menores de 44 px: ${small.join(', ')}`);
          await shot(ctx, 'schedules-6-mobile-360.png');
        } finally {
          await ctx.page.setViewportSize({ width: 1440, height: 860 });
        }
      },
    },
    {
      name: 'programaciones: las pantallas no tienen swaps planos y borrar una la quita con su historial',
      fn: async (ctx) => {
        await openSchedules(ctx, BOT);
        const swaps = await ctx.page.evaluate(() => {
          const root = document.querySelector('[data-bot-schedules]');
          const found = [];
          for (const el of [root, ...root.querySelectorAll('[hx-swap], [hx-swap-oob]')]) {
            if (el.hasAttribute('hx-swap')) found.push(['swap', el.getAttribute('hx-swap')]);
            if (el.hasAttribute('hx-swap-oob')) found.push(['oob', el.getAttribute('hx-swap-oob')]);
          }
          return found;
        });
        const plain = swaps.filter(([kind, style]) => (kind === 'oob' ? style !== 'morph' : !(style.startsWith('morph:') || style === 'none')));
        ctx.assert(plain.length === 0, `la pantalla tiene swaps planos: ${JSON.stringify(plain)}`);

        await card(ctx, SCHEDULE_EDITED).getByRole('button', { name: 'Eliminar', exact: true }).click();
        await expectNotice(ctx, 'Programación eliminada.');
        ctx.assert((await card(ctx, SCHEDULE_EDITED).count()) === 0, 'la programación borrada sigue en la lista');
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

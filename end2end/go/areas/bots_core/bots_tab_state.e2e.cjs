// end2end/go/areas/bots_core/bots_tab_state.e2e.cjs
// Go-mode e2e of what a bot's page keeps when the user switches between its tabs (odd/tasks/bots-ui-redesign.md, T7; S11, S10).
// Unsaved text in the chat composer, an open memory editor and an open schedule editor survive a round trip to another tab
// and back, and the panel that comes back is the same one, morphed to the server's data. The same holds on a 390 px screen.
// Another bot never shows the draft of this one (S11: switching to another bot must not leak state). Every step checks that
// the document was not reloaded and that the swaps are morphs (see _bots_helpers.cjs). Run it alone with
// `end2end/go/run_go.sh bots_tab_state`.
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, checkFit, createProvider, createBot, openBot, openBotTab, botLink, setViewport, settle, waitFor, waitNotice, delay, DESKTOP } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Proveedor estado ${TAG}`;
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-tab-state-e2e-${TAG}`);
const PHONE_390 = { width: 390, height: 844 };
const DRAFT_CHAT = `Borrador sin enviar ${TAG}`;
const DRAFT_MEMORY = `Recuerdo a medias ${TAG}`;
const DRAFT_SCHEDULE = `Programa a medias ${TAG}`;
const SAVED_MEMORY = `Recuerdo guardado antes de cambiar ${TAG}`;

const composer = (ctx) => visible(ctx, '[data-chat-composer] textarea[name="message"]');
const memoryField = (ctx) => visible(ctx, '[data-memory-editor] textarea[name="content"]');
const scheduleName = (ctx) => visible(ctx, '[data-schedule-editor] input[name="name"]');

// eventually waits until read() returns want: what the user typed comes back after the answer settles, a moment after the tab shows.
async function eventually(read, want, message) {
  await waitFor(async () => (await read()) === want, `${message}: se queda en ${JSON.stringify(await read().catch(() => '(nada)'))}`, 10000);
}

// bot creates a bot of this run with its own name, once the provider exists.
let providerReady = false;
async function bot(ctx, label) {
  const name = `${label} ${TAG}`;
  if (!providerReady) {
    await createProvider(ctx, { name: PROVIDER });
    providerReady = true;
  }
  await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
  return name;
}

module.exports = {
  name: 'bots_tab_state',
  tests: [
    {
      name: 'chat: el borrador del compositor sigue al volver de Conocimiento, sin recargar la página',
      fn: async (ctx) => {
        const name = await bot(ctx, 'Estado chat');
        await openBot(ctx, name);
        await openBotTab(ctx, 'Chat', '[data-bot-chat]');
        await markDocument(ctx);
        await composer(ctx).fill(DRAFT_CHAT);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-knowledge]');
        await checkStep(ctx, 'ir a Conocimiento con un borrador en el chat');
        await openBotTab(ctx, 'Chat', '[data-bot-chat]');
        await checkStep(ctx, 'volver al chat');
        await eventually(() => composer(ctx).inputValue(), DRAFT_CHAT, 'el borrador del chat no sigue al volver');
        // Each id is in the bot's screen once: a kept tab is not rendered a second time (S11: no duplicate ids).
        const repeated = await ctx.page.evaluate(() => {
          const shell = [...document.querySelectorAll('[data-bots-shell]')].find((el) => el.getClientRects().length > 0);
          if (!shell) return ['sin pantalla de bot'];
          const ids = [...shell.querySelectorAll('[id]')].map((el) => el.id);
          return ids.filter((id, i) => ids.indexOf(id) !== i);
        });
        ctx.assert(repeated.length === 0, `ids repetidos en la pantalla del bot: ${repeated.join(', ')}`);
      },
    },
    {
      name: 'conocimiento: un editor de recuerdo abierto con texto sin guardar sigue al volver de Automatizaciones',
      fn: async (ctx) => {
        const name = await bot(ctx, 'Estado memoria');
        await openBot(ctx, name);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await markDocument(ctx);
        await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
        await memoryField(ctx).fill(DRAFT_MEMORY);
        await openBotTab(ctx, 'Automatizaciones', '[data-bot-schedules]');
        await checkStep(ctx, 'ir a Automatizaciones con el editor abierto');
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await checkStep(ctx, 'volver a Conocimiento');
        await waitFor(async () => (await memoryField(ctx).count()) === 1, 'el editor del recuerdo no sigue abierto al volver', 10000);
        await eventually(() => memoryField(ctx).inputValue(), DRAFT_MEMORY, 'el texto del recuerdo no sigue al volver');
      },
    },
    {
      name: 'automatizaciones: un editor de programación abierto con el nombre escrito sigue al volver de Historial',
      fn: async (ctx) => {
        const name = await bot(ctx, 'Estado programa');
        await openBot(ctx, name);
        await openBotTab(ctx, 'Automatizaciones', '[data-bot-schedules]');
        await markDocument(ctx);
        await visible(ctx, '[data-bot-schedules]').locator('[data-schedules-create]').click();
        await scheduleName(ctx).waitFor({ timeout: 10000 });
        await scheduleName(ctx).fill(DRAFT_SCHEDULE);
        await openBotTab(ctx, 'Historial', '[data-bot-changes]');
        await checkStep(ctx, 'ir al historial con el editor abierto');
        await openBotTab(ctx, 'Automatizaciones', '[data-bot-schedules]');
        await checkStep(ctx, 'volver a Automatizaciones');
        await waitFor(async () => (await scheduleName(ctx).count()) === 1, 'el editor de la programación no sigue abierto al volver', 10000);
        await eventually(() => scheduleName(ctx).inputValue(), DRAFT_SCHEDULE, 'el nombre de la programación no sigue al volver');
      },
    },
    {
      name: '390 px: el borrador del chat y el editor de recuerdo siguen al cambiar de pestaña, sin desbordar la pantalla',
      fn: async (ctx) => {
        const name = await bot(ctx, 'Estado movil');
        await setViewport(ctx, PHONE_390);
        try {
          await openBot(ctx, name);
          await openBotTab(ctx, 'Chat', '[data-bot-chat]');
          await markDocument(ctx);
          await composer(ctx).fill(DRAFT_CHAT);
          await checkFit(ctx, 'chat en 390 px', '[data-bots-shell]');
          await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
          await checkFit(ctx, 'conocimiento en 390 px', '[data-bots-shell]');
          await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
          await memoryField(ctx).fill(DRAFT_MEMORY);
          await openBotTab(ctx, 'Chat', '[data-bot-chat]');
          await checkStep(ctx, 'volver al chat en 390 px');
          await checkFit(ctx, 'chat de vuelta en 390 px', '[data-bots-shell]');
          await eventually(() => composer(ctx).inputValue(), DRAFT_CHAT, 'el borrador del chat no sigue en 390 px');
          await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
          await checkStep(ctx, 'volver a Conocimiento en 390 px');
          await eventually(() => memoryField(ctx).inputValue(), DRAFT_MEMORY, 'el texto del recuerdo no sigue en 390 px');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
    {
      name: 'otro bot: el borrador de un bot no aparece en otro bot (S11: cambiar de bot no filtra estado)',
      fn: async (ctx) => {
        const first = await bot(ctx, 'Estado primero');
        const second = await bot(ctx, 'Estado segundo');
        await openBot(ctx, first);
        await openBotTab(ctx, 'Chat', '[data-bot-chat]');
        await markDocument(ctx);
        await composer(ctx).fill(DRAFT_CHAT);

        // The bots list is opened in the dock from the sidebar, without a load: the second bot opens in a tab of its own.
        await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
        await visible(ctx, '[data-bots-section="bots"]').click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await botLink(ctx, second).click();
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Chat', exact: true }).click();
        await visible(ctx, '[data-bot-chat]').waitFor({ timeout: 10000 });
        await settle(ctx);
        ctx.assert((await composer(ctx).inputValue()) === '', 'el otro bot muestra el borrador del primero');

      },
    },
    {
      name: 'historial: un detalle de cambio abierto sigue abierto al volver de Conocimiento',
      fn: async (ctx) => {
        const name = await bot(ctx, 'Estado detalle');
        await openBot(ctx, name);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
        await memoryField(ctx).fill(`Recuerdo con detalle ${TAG}`);
        await visible(ctx, '[data-memory-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Recuerdo guardado.');
        await openBotTab(ctx, 'Historial', '[data-bot-changes]');
        await markDocument(ctx);
        const detail = visible(ctx, '[data-bot-changes] details').first();
        await detail.locator('summary').click();
        ctx.assert(await detail.evaluate((node) => node.open), 'el detalle no se abrió con el clic');
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await checkStep(ctx, 'ir a Conocimiento con un detalle abierto');
        await openBotTab(ctx, 'Historial', '[data-bot-changes]');
        await checkStep(ctx, 'volver al historial con un detalle abierto');
        await waitFor(() => visible(ctx, '[data-bot-changes] details').first().evaluate((node) => node.open), 'el detalle se cerró al volver', 10000);
      },
    },
    {
      name: 'conocimiento: un recuerdo guardado con su editor abierto no vuelve como borrador al cambiar de pestaña',
      fn: async (ctx) => {
        const name = await bot(ctx, 'Estado guardado');
        await openBot(ctx, name);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await markDocument(ctx);
        await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
        await memoryField(ctx).fill(SAVED_MEMORY);
        await visible(ctx, '[data-memory-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Recuerdo guardado.');
        await openBotTab(ctx, 'Automatizaciones', '[data-bot-schedules]');
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await checkStep(ctx, 'volver a Conocimiento tras guardar');
        await waitFor(async () => (await memoryField(ctx).count()) === 0, 'el editor del recuerdo guardado sigue abierto al volver', 10000);
        await waitFor(() => visible(ctx, '[data-memory]').filter({ hasText: SAVED_MEMORY }).count().then((n) => n === 1), 'el recuerdo guardado no aparece en la lista al volver', 10000);
      },
    },
    {
      name: 'automatizaciones oculta: la tabla de ejecuciones deja de pedir sus datos mientras otra pestaña está en pantalla',
      fn: async (ctx) => {
        const name = await bot(ctx, 'Estado sondeo');
        await openBot(ctx, name);
        await openBotTab(ctx, 'Automatizaciones', '[data-bot-schedules]');
        await markDocument(ctx);
        // The run history refreshes itself every five seconds while its tab is shown: the probe must see those requests first.
        const hits = [];
        const listener = (request) => { if (request.url().includes('/schedules/live')) hits.push(request.url()); };
        ctx.page.on('request', listener);
        try {
          await delay(6000);
          ctx.assert(hits.length > 0, 'la tabla de ejecuciones no pidió sus datos mientras se mostraba: la prueba no mide nada');
          await openBotTab(ctx, 'Chat', '[data-bot-chat]');
          hits.length = 0;
          await delay(6000);
          ctx.assert(hits.length === 0, `la pestaña oculta pidió sus datos ${hits.length} veces`);
        } finally {
          ctx.page.off('request', listener);
        }
        await checkStep(ctx, 'pestaña oculta sin peticiones');
      },
    },
  ],
};

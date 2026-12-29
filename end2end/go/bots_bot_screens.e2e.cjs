// end2end/go/bots_bot_screens.e2e.cjs
// Go-mode e2e of the bots' list, editor and page (odd/tasks/bots.md, T9a; S1, S10, S14). The gaps the other bots suites did not
// reach: the tabs of the list, cancelling a new bot and an edit, the paused status, the effort and the embeddings, the
// toolsets, a cancelled delete, a bot that does not exist, and the list, editor and page at 360 px.
//
// Inventory of the screens this suite adds (interaction -> element):
//   list    tabs Proveedores / Permisos / Búsqueda web (links)            -> bots_bot_screens: "lista: las pestañas..."
//   list    Nuevo bot -> Cancelar                                          -> "lista: Cancelar en el alta..."
//   editor  status (Activo / Pausado), effort, embeddings, toolsets        -> "detalle: el estado..." / "...embeddings" / "...toolsets"
//   editor  Cancelar on an edit                                            -> "detalle: Cancelar en la edición..."
//   page    Eliminar with a cancelled confirmation                         -> "detalle: cancelar la confirmación..."
//   page    a bot that does not exist, and Volver a los bots                -> "detalle: un bot que no existe..."
//   page    a rename or a delete made on the bot's page, seen in the list  -> "lista: un cambio de nombre..." / "lista: un bot borrado..."
//   list/editor/page at 360 px (touch targets, no sideways scroll)          -> "360 px: ..."
// Every step asserts that the document was not reloaded and that every swap in the screens is a morph (see _bots_helpers.cjs).
// Run it alone with `end2end/go/run_go.sh bots_bot_screens`.
const helpers = require('./_bots_helpers.cjs');

const { DESKTOP, PHONE, visible, markDocument, checkStep, setViewport, checkFit, setConfirm, createProvider, openBotList, botLink, fillBotEditor, createBot, openBot, waitNotice, openBotTab } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Proveedor pantalla ${TAG}`;
const BOT = `Bot pantalla ${TAG}`;
const BOT_DELETE = `Bot borrar ${TAG}`;
const BOT_PHONE = `Bot movil ${TAG}`;
// The bot's directory is a folder of the run's temporary directory (never removed by the suite).
const WORKDIR = require('path').join(process.env.SMOKE_TMP_DIR || require('os').tmpdir(), `bots-screens-e2e-${TAG}`);

// The bot's page, with the path the screen shows. The name is found in the page by its heading.
const detail = (ctx) => visible(ctx, '[data-bot-detail]');
const editor = (ctx) => visible(ctx, '[data-bot-editor]');

// The provider used by the bots of this suite. Created once by the first test that needs it.
let providerReady = false;
async function ensureProvider(ctx) {
  if (providerReady) return;
  await createProvider(ctx, { name: PROVIDER, secret: `sk-screens-${TAG}` });
  providerReady = true;
}

module.exports = {
  name: 'bots_bot_screens',
  tests: [
    {
      name: 'lista: las pestañas Proveedores, Permisos y Búsqueda web abren su pantalla sin recargar la página',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        await openBotList(ctx);
        await markDocument(ctx);
        await visible(ctx, '[data-bots-section="providers"]').click();
        await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'pestaña Proveedores');
        // The section row of the list answers the same tab (S3): "Mis bots" brings the list back.
        await visible(ctx, '[data-bots-section="bots"]').click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'volver a la lista desde Proveedores');
        await visible(ctx, '[data-bots-section="permissions"]').click();
        await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'pestaña Permisos');
        await visible(ctx, '[data-bots-section="bots"]').click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await visible(ctx, '[data-bots-section="web"]').click();
        await visible(ctx, '[data-bots-web]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'pestaña Búsqueda web');
      },
    },
    {
      name: 'lista: Cancelar en el alta vuelve a la lista sin crear el bot y sin recargar la página',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const cancelled = `Bot cancelado ${TAG}`;
        await openBotList(ctx);
        await markDocument(ctx);
        await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
        const form = await fillBotEditor(ctx, { name: cancelled, prompt: 'No se guarda.', provider: PROVIDER, workdir: WORKDIR });
        await checkStep(ctx, 'escribir el alta');
        await form.getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar el alta');
        ctx.assert((await visible(ctx, '[data-bot-editor]').count()) === 0, 'el editor sigue abierto tras cancelar');
        ctx.assert((await visible(ctx, '[data-bot]').filter({ hasText: cancelled }).count()) === 0, 'el bot cancelado se guardó');
      },
    },
    {
      name: 'detalle: el estado Pausado se guarda desde el editor, la lista lo marca y la página lo dice',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `${BOT} pausa`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
        await openBot(ctx, name);
        await markDocument(ctx);
        await editor(ctx).waitFor({ timeout: 10000 });
        await fillBotEditor(ctx, { status: 'paused' });
        await editor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Bot guardado.');
        // The settings tab is the form: the saved status is its select (S8).
        ctx.assert((await editor(ctx).locator('select[name="status"]').inputValue()) === 'paused', 'el editor no muestra Pausado tras guardar');
        await checkStep(ctx, 'pausar desde el editor');

        await openBotList(ctx);
        await markDocument(ctx);
        const row = visible(ctx, '[data-bot]').filter({ hasText: name });
        ctx.assert((await row.innerText()).includes('Pausado'), 'la lista no marca el bot como pausado');
        ctx.assert((await row.count()) === 1, 'el bot pausado no aparece en la lista');
        await checkStep(ctx, 'la lista tras pausar');
      },
    },
    {
      name: 'detalle: el esfuerzo y el modelo de embeddings se guardan y se muestran; sin embeddings lo dice',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `${BOT} embeddings`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR, effort: 'low' });
        await openBot(ctx, name);
        await markDocument(ctx);
        ctx.assert((await editor(ctx).locator('select[name="effort"]').inputValue()) === 'low', 'el editor no muestra el esfuerzo elegido');
        ctx.assert((await editor(ctx).locator('select[name="embedding_provider"] option:checked').textContent()).includes('Ninguno (solo búsqueda por palabras)'), 'sin embeddings el editor no lo dice');
        await checkStep(ctx, 'detalle antes de editar embeddings');

        await editor(ctx).waitFor({ timeout: 10000 });
        await fillBotEditor(ctx, { effort: 'high', embeddingProvider: PROVIDER, embeddingModel: 'nomic-embed' });
        await editor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Bot guardado.');
        ctx.assert((await editor(ctx).locator('select[name="effort"]').inputValue()) === 'high', 'el esfuerzo editado no se muestra');
        ctx.assert((await editor(ctx).locator('select[name="embedding_provider"] option:checked').textContent()).trim() === PROVIDER, 'el proveedor de embeddings no se muestra');
        ctx.assert((await editor(ctx).locator('select[name="embedding_model"]').inputValue()) === 'nomic-embed', 'el modelo de embeddings no se muestra');
        await checkStep(ctx, 'guardar esfuerzo y embeddings');

        await editor(ctx).waitFor({ timeout: 10000 });
        // The domain keeps the provider and the model together: both are cleared.
        await fillBotEditor(ctx, { embeddingProvider: '', embeddingModel: '' });
        await editor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Bot guardado.');
        ctx.assert((await editor(ctx).locator('select[name="embedding_provider"] option:checked').textContent()).includes('Ninguno (solo búsqueda por palabras)'), 'al quitar embeddings no vuelve el aviso');
        await checkStep(ctx, 'quitar embeddings');
      },
    },
    {
      name: 'detalle: los toolsets se guardan y el detalle muestra solo los activos',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `${BOT} toolsets`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
        await openBot(ctx, name);
        await markDocument(ctx);
        const toolset = (value) => editor(ctx).locator(`input[name="toolsets"][value="${value}"]`);
        ctx.assert(await toolset('memory').isChecked(), 'el toolset memory debía estar activo');
        await editor(ctx).waitFor({ timeout: 10000 });
        await fillBotEditor(ctx, { toolsets: [{ value: 'memory', on: false }, { value: 'web', on: true }] });
        await editor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Bot guardado.');
        ctx.assert(await toolset('web').isChecked(), 'el toolset web activado no se muestra');
        ctx.assert(!(await toolset('memory').isChecked()), 'el toolset memory desactivado sigue en el editor');
        await checkStep(ctx, 'cambiar toolsets');
      },
    },
    {
      name: 'detalle: Cancelar en la edición vuelve a la lista y no guarda lo escrito',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `${BOT} cancelar`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
        await openBot(ctx, name);
        await markDocument(ctx);
        await editor(ctx).waitFor({ timeout: 10000 });
        await fillBotEditor(ctx, { name: `${name} escrito` });
        // Cancel goes back to the list, where the saved name is still the one shown (S8, L4).
        await editor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar la edición');
        ctx.assert((await visible(ctx, '[data-bot-editor]').count()) === 0, 'el editor sigue abierto tras cancelar');
        ctx.assert((await visible(ctx, '[data-bot]').filter({ has: ctx.page.getByRole('link', { name, exact: true }) }).count()) === 1, 'el nombre guardado no está en la lista');
        ctx.assert((await visible(ctx, '[data-bot]').filter({ hasText: `${name} escrito` }).count()) === 0, 'el nombre escrito se guardó');
      },
    },
    {
      name: 'detalle: cancelar la confirmación de borrado deja el bot en su página y en la lista',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        await createBot(ctx, { name: BOT_DELETE, provider: PROVIDER, workdir: WORKDIR });
        await openBot(ctx, BOT_DELETE);
        await markDocument(ctx);
        await setConfirm(ctx, 'reject');
        try {
          await detail(ctx).getByRole('button', { name: 'Eliminar', exact: true }).click();
          await ctx.page.waitForTimeout(600);
        } finally {
          await setConfirm(ctx, 'accept');
        }
        await checkStep(ctx, 'cancelar el borrado');
        ctx.assert((await visible(ctx, '[data-bot-header]').innerText()).includes(BOT_DELETE), 'el bot desapareció de su página tras cancelar');
        await detail(ctx).getByRole('button', { name: 'Eliminar', exact: true }).waitFor({ timeout: 10000 });
        await openBotList(ctx);
        ctx.assert((await visible(ctx, '[data-bot]').filter({ hasText: BOT_DELETE }).count()) === 1, 'el bot no está en la lista tras cancelar');
      },
    },
    {
      // A bot that does not exist is opened from its page's address: the page says so, and its back link opens the list.
      name: 'detalle: un bot que no existe dice que no se encontró y Volver a los bots lleva a la lista sin recargar',
      fn: async (ctx) => {
        await ctx.goto('/bots/bot/no-existe-pantalla');
        await visible(ctx, '[data-bot-chat]').waitFor({ timeout: 10000 });
        await markDocument(ctx);
        ctx.assert((await visible(ctx, '[data-bot-chat]').innerText()).includes('No se encontró este bot.'), 'el bot inexistente no se dice');
        await visible(ctx, '[data-bot-chat]').getByRole('button', { name: 'Volver a los bots', exact: true }).click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'volver a los bots desde un bot inexistente');
      },
    },
    {
      name: 'lista: un cambio de nombre hecho en la página del bot se ve en la lista al volver, sin recargar la página',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `${BOT} listado`;
        const renamed = `${name} renombrado`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
        const id = await openBot(ctx, name);
        await markDocument(ctx);
        await fillBotEditor(ctx, { name: renamed });
        await editor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Bot guardado.');
        await checkStep(ctx, 'renombrar en la página del bot');
        await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'volver a la lista');
        const row = visible(ctx, `[data-bot] a[href="/bots/bot/${id}"]`);
        await row.waitFor({ timeout: 10000 });
        ctx.assert((await row.innerText()).trim() === renamed, `la lista dice "${(await row.innerText()).trim()}", no "${renamed}"`);
      },
    },
    {
      name: 'lista: un bot borrado en su página ya no aparece en la lista al volver',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `${BOT} borrado en pagina`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
        const id = await openBot(ctx, name);
        await markDocument(ctx);
        await detail(ctx).getByRole('button', { name: 'Eliminar', exact: true }).click();
        // The back link of a deleted bot is a tab link with role=button.
        await detail(ctx).getByRole('button', { name: 'Volver a los bots', exact: true }).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'borrar en la página del bot');
        await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'volver a la lista tras borrar');
        ctx.assert((await visible(ctx, `[data-bot] a[href="/bots/bot/${id}"]`).count()) === 0, 'la lista sigue mostrando el bot borrado');
      },
    },
    {
      name: 'historial: un recuerdo guardado en Memoria aparece en el historial abierto antes, al volver a él',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `${BOT} historial abierto`;
        const memory = `Recuerdo historial ${TAG}`;
        const id = await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR }).then(() => openBot(ctx, name));
        await openBotTab(ctx, 'Historial', '[data-bot-changes]');
        await markDocument(ctx);
        // The history stays open while the memory changes in its own tab, and comes back by the sidebar, the list and the page.
        const backToPage = async () => {
          await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
          await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
          await visible(ctx, `[data-bot] a[href="/bots/bot/${id}"]`).click();
          await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
        };
        await backToPage();
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
        await visible(ctx, '[data-memory-editor]').locator('textarea[name="content"]').fill(memory);
        await visible(ctx, '[data-memory-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Recuerdo guardado.');
        await checkStep(ctx, 'guardar el recuerdo en Memoria');
        await backToPage();
        await openBotTab(ctx, 'Historial', '[data-bot-changes]');
        await checkStep(ctx, 'volver al historial');
        await visible(ctx, '[data-bot-changes]').getByText(memory, { exact: false }).first().waitFor({ timeout: 10000 });
      },
    },
    {
      name: '360 px: la lista, el alta y la página de un bot caben sin desplazarse a los lados y con controles de 44 px',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        await createBot(ctx, { name: BOT_PHONE, provider: PROVIDER, workdir: WORKDIR });
        await setViewport(ctx, PHONE);
        try {
          await openBotList(ctx);
          await markDocument(ctx);
          await checkFit(ctx, 'lista en 360 px', '[data-bots-list]');
          await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
          await editor(ctx).waitFor({ timeout: 10000 });
          await checkFit(ctx, 'alta en 360 px', '[data-bot-editor]');
          await visible(ctx, '[data-bot-editor]').getByRole('button', { name: 'Cancelar', exact: true }).click();
          await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().waitFor({ timeout: 10000 });
          await botLink(ctx, BOT_PHONE).click();
          await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
          await checkFit(ctx, 'página del bot en 360 px', '[data-bot-panel]');
          await checkStep(ctx, 'recorrido en 360 px');
          await helpers.shot(ctx, 'bots-screens-bot-360.png');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
  ],
};


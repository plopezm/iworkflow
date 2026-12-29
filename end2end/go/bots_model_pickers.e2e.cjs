// end2end/go/bots_model_pickers.e2e.cjs
// Go-mode e2e of the model selects of the bot form (odd/tasks/bot-form-pickers.md, T1; S1, S2, S5). The chat and the embeddings
// models are selects filled with the models of the chosen provider. The embeddings provider offers only the providers that serve
// embeddings, with "Ninguno" first, and no embeddings model is asked for "Ninguno". A provider change refreshes the list of
// models without losing what was typed in the form, and a provider that does not answer says why the list is missing.
// Every step asserts that the document was not reloaded and that every swap in the screens is a morph (see _bots_helpers.cjs).
// The provider is the fake of end2end/fake_model.cjs, which lists llama3, fake-model, qwen2 and nomic-embed.
// Run it alone with `end2end/go/run_go.sh bots_model_pickers`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('./_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, openBotList, chooseModel, createBot, botLink } = helpers;

const TAG = Date.now().toString();
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-models-${TAG}`);
fs.mkdirSync(WORKDIR, { recursive: true });
const PROVIDER = `Proveedor modelos ${TAG}`;
const CHAT_ONLY = `Proveedor chat ${TAG}`;
const DOWN = `Proveedor caido ${TAG}`;
// Nothing listens on port 9: the listing fails at once, after its retries.
const DOWN_BASE = 'http://127.0.0.1:9/v1';
const FAKE_MODELS = ['llama3', 'fake-model', 'qwen2', 'nomic-embed'];

// The providers of this suite. Created once by the first test that needs them.
let providersReady = false;
async function ensureProviders(ctx) {
  if (providersReady) return;
  await createProvider(ctx, { name: PROVIDER, secret: `sk-models-${TAG}` });
  // Anthropic serves no embeddings: it is offered for chat only.
  await createProvider(ctx, { name: CHAT_ONLY, kind: 'anthropic', secret: `ak-models-${TAG}` });
  await createProvider(ctx, { name: DOWN, baseURL: DOWN_BASE, secret: `sk-down-${TAG}` });
  providersReady = true;
}

// newBot opens the form of a new bot from the list and returns it.
async function newBot(ctx) {
  await openBotList(ctx);
  await markDocument(ctx);
  await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
  const editor = visible(ctx, '[data-bot-editor]');
  await editor.waitFor({ timeout: 10000 });
  // htmx binds the attributes of the new editor when the swap settles: a provider chosen before that asks for no models.
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
  return editor;
}

module.exports = {
  name: 'bots_model_pickers',
  tests: [
    {
      name: 'alta: el modelo de chat son los modelos del proveedor, y elegir proveedor refresca la lista sin perder lo escrito',
      fn: async (ctx) => {
        await ensureProviders(ctx);
        const editor = await newBot(ctx);
        const name = `Bot modelos ${TAG}`;
        await editor.locator('input[name="name"]').fill(name);
        const asked = ctx.page.waitForResponse((response) => response.url().includes('/bots/models'), { timeout: 15000 });
        await editor.locator('select[name="chat_provider"]').selectOption({ label: PROVIDER });
        await asked;
        const chat = editor.locator('select[name="chat_model"]');
        await chat.locator('option[value="llama3"]').waitFor({ state: 'attached', timeout: 10000 });
        const offered = await chat.locator('option').evaluateAll((options) => options.map((option) => option.value));
        for (const model of FAKE_MODELS) ctx.assert(offered.includes(model), `el modelo ${model} no se ofrece para el chat`);
        await checkStep(ctx, 'lista de modelos tras elegir el proveedor');
        ctx.assert((await editor.locator('input[name="name"]').inputValue()) === name, 'la lista de modelos borró lo escrito en el nombre');
        await editor.getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar el alta de modelos');
      },
    },
    {
      name: 'embeddings: el proveedor ofrece solo los que sirven embeddings, con Ninguno primero; con Ninguno no se pide modelo',
      fn: async (ctx) => {
        await ensureProviders(ctx);
        const editor = await newBot(ctx);
        const embeddings = editor.locator('select[name="embedding_provider"]');
        const labels = await embeddings.locator('option').allTextContents();
        ctx.assert(labels[0].includes('Ninguno'), `la primera opción de embeddings es "${labels[0]}", no Ninguno`);
        ctx.assert(labels.includes(PROVIDER), 'el proveedor con embeddings no se ofrece para embeddings');
        ctx.assert(!labels.includes(CHAT_ONLY), 'un proveedor sin embeddings se ofrece para embeddings');
        const chatLabels = await editor.locator('select[name="chat_provider"] option').allTextContents();
        ctx.assert(chatLabels.includes(CHAT_ONLY), 'el proveedor de chat sin embeddings no se ofrece para el chat');

        await embeddings.selectOption({ label: PROVIDER });
        await chooseModel(editor, 'embedding_model', 'nomic-embed');
        await checkStep(ctx, 'modelo de embeddings tras elegir proveedor');

        await embeddings.selectOption('');
        ctx.assert((await editor.locator('select[name="embedding_model"]').count()) === 0, 'con Ninguno todavía se pide un modelo de embeddings');
        await checkStep(ctx, 'Ninguno oculta el modelo de embeddings');
        await editor.getByRole('button', { name: 'Cancelar', exact: true }).click();
      },
    },
    {
      name: 'alta: un proveedor que no responde dice por qué no hay modelos, y el alta sigue abierta',
      fn: async (ctx) => {
        await ensureProviders(ctx);
        const editor = await newBot(ctx);
        const asked = ctx.page.waitForResponse((response) => response.url().includes('/bots/models'), { timeout: 15000 });
        await editor.locator('select[name="chat_provider"]').selectOption({ label: DOWN });
        await asked;
        const failure = editor.locator('[role="alert"]');
        await failure.waitFor({ timeout: 30000 });
        ctx.assert((await failure.innerText()).includes('listar'), 'el fallo de la lista no se muestra en el formulario');
        ctx.assert((await editor.locator('select[name="chat_provider"]').inputValue()) === (await editor.locator('select[name="chat_provider"] option', { hasText: DOWN }).getAttribute('value')), 'el proveedor elegido se perdió');
        await checkStep(ctx, 'fallo de la lista de modelos');
        await editor.getByRole('button', { name: 'Cancelar', exact: true }).click();
      },
    },
    {
      name: 'edicion: la lista tardia del proveedor guardado no reemplaza la del proveedor elegido despues',
      fn: async (ctx) => {
        await ensureProviders(ctx);
        const name = `Bot modelos rapido ${TAG}`;
        await createBot(ctx, { name, provider: PROVIDER, model: 'llama3', workdir: WORKDIR });
        const isChatListing = (url) => url.pathname === '/bots/models' && url.searchParams.get('role') === 'chat';
        // The first listing (of the stored provider, asked when the form loads) is answered only after the newer one: it is the stale answer.
        let release;
        const released = new Promise((resolve) => { release = resolve; });
        let delivered;
        const staleDelivered = new Promise((resolve) => { delivered = resolve; });
        let listings = 0;
        await ctx.page.route(isChatListing, async (route) => {
          listings += 1;
          if (listings > 1) return route.continue();
          const answer = await route.fetch();
          await released;
          // A request the page has already replaced is cancelled: the late answer is refused by the page.
          await route.fulfill({ response: answer }).catch(() => {});
          delivered();
        });
        try {
          const stale = ctx.page.waitForRequest((request) => isChatListing(new URL(request.url())), { timeout: 15000 });
          // The page is marked after its own load, as newBot does, so checkStep sees a reload of the document.
          await openBotList(ctx);
          await markDocument(ctx);
          await botLink(ctx, name).click();
          await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
          await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
          await stale;
          const editor = visible(ctx, '[data-bot-editor]');
          await editor.waitFor({ timeout: 10000 });
          await editor.locator('select[name="chat_provider"]').selectOption({ label: DOWN });
          await editor.locator('[role="alert"]').waitFor({ timeout: 30000 });
          release();
          await staleDelivered;
          await ctx.page.waitForTimeout(500);
          ctx.assert((await editor.locator('[role="alert"]').count()) === 1, 'la lista tardia del proveedor guardado reemplazo el fallo del proveedor elegido');
          await checkStep(ctx, 'lista tardia descartada');
        } finally {
          release();
          await ctx.page.unroute(isChatListing);
        }
      },
    },
  ],
};

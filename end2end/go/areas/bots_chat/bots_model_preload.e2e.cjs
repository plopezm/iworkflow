// end2end/go/areas/bots_chat/bots_model_preload.e2e.cjs
// Go-mode e2e of the preloaded provider model lists (odd/tasks/bot-form-pickers.md, T4; S7). The lists of the providers are kept
// at hand in the background: after a provider is saved, its list is listed again, so the bot form opens with its models already
// there and asks for nothing. A provider that changed never serves the list of its old configuration. Every step asserts that the
// document was not reloaded and that the swaps are morphs (see _bots_helpers.cjs).
// The provider is the fake of end2end/fake_model.cjs, which lists llama3, fake-model, qwen2 and nomic-embed; the changed one points
// at a port where nothing listens, so its listing fails at once.
// Run it alone with `end2end/go/run_go.sh bots_model_preload`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBotList, botLink, delay, settle, waitFor, waitNotice } = helpers;

const TAG = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || os.tmpdir();
const WORKDIR = path.join(TMP, `bots-preload-${TAG}`);
fs.mkdirSync(WORKDIR, { recursive: true });
const PROVIDER = `Proveedor precarga ${TAG}`;
const RENAMED = `Proveedor renombrado ${TAG}`;
const BOT = `Bot precarga ${TAG}`;
const DOWN_BASE = 'http://127.0.0.1:9/v1';
const DESKTOP_SIZE = { width: 1440, height: 860 };
const MOBILE_SIZE = { width: 390, height: 844 };
const SCREEN_DIR = path.join(__dirname, '..', '..', 'screenshots', 'bot-form-pickers');

const providerRow = (ctx, name) => visible(ctx, '[data-provider]').filter({ hasText: name });

// modelListings is how many model listings the fake model served: the provider was asked for its models.
async function modelListings() {
  const response = await fetch(`${process.env.IWF_E2E_MODEL_CONTROL_URL}/_models`);
  return (await response.json()).models;
}

let ready = false;
let botHref = '';
async function setup(ctx) {
  if (ready) return;
  await createProvider(ctx, { name: PROVIDER, secret: `sk-precarga-${TAG}` });
  await createBot(ctx, { name: BOT, provider: PROVIDER, workdir: WORKDIR });
  await openBotList(ctx);
  botHref = await botLink(ctx, BOT).getAttribute('href');
  ready = true;
}

// editProvider opens the editor of a stored provider from its row and saves the changed fields.
async function editProvider(ctx, name, { newName, baseURL, secret }) {
  await ctx.goto('/bots/providers');
  await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
  await markDocument(ctx);
  await providerRow(ctx, name).getByRole('button', { name: 'Editar', exact: true }).click();
  const form = visible(ctx, '[data-provider-editor]');
  await ctx.page.waitForFunction((value) => document.querySelector('[data-provider-editor] input[name="name"]')?.value === value, name, { timeout: 10000 });
  if (newName) await form.locator('input[name="name"]').fill(newName);
  if (baseURL) await form.locator('input[name="base_url"]').fill(baseURL);
  if (secret) await form.locator('input[name="secret"]').fill(secret);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Proveedor guardado.');
}

// openBotSettings loads the bot's page and opens its settings tab, which is the bot form. It counts the model-list requests the
// page made meanwhile, and reads the chat model options the form shows.
async function openBotSettings(ctx) {
  let listRequests = 0;
  const onRequest = (request) => {
    if (request.url().includes('/bots/models')) listRequests += 1;
  };
  ctx.page.on('request', onRequest);
  try {
    await ctx.goto(botHref);
    await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
    await markDocument(ctx);
    await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
    const editor = visible(ctx, '[data-bot-editor]');
    await editor.waitFor({ timeout: 10000 });
    await settle(ctx);
    await delay(300);
    const offered = await editor.locator('select[name="chat_model"] option').evaluateAll((options) => options.map((option) => option.value));
    return { editor, offered, listRequests };
  } finally {
    ctx.page.off('request', onRequest);
  }
}

module.exports = {
  name: 'bots_model_preload',
  tests: [
    {
      name: 'precarga: tras editar el proveedor, el formulario del bot abre con su lista ya cargada y sin pedirla',
      fn: async (ctx) => {
        await setup(ctx);
        const before = await modelListings();
        // The save lists the provider again in the background; the name is not part of the configuration, so the models are the
        // same and the form must show them without asking.
        await editProvider(ctx, PROVIDER, { newName: RENAMED });
        await waitFor(async () => (await modelListings()) > before, 'el proveedor no se volvió a listar tras guardarlo', 15000);
        // Its answer is kept a moment after the provider served it.
        await delay(500);
        const asked = await modelListings();
        const answer = await openBotSettings(ctx);
        ctx.assert(answer.offered.includes('qwen2'), 'el formulario no muestra los modelos del proveedor');
        ctx.assert(answer.listRequests === 0, `el formulario pidió la lista ${answer.listRequests} veces; debía tenerla ya cargada`);
        ctx.assert((await modelListings()) === asked, 'el formulario volvió a listar el proveedor; debía usar la lista precargada');
        await checkStep(ctx, 'formulario del bot con la lista precargada');
        await answer.editor.locator('select[name="chat_model"]').selectOption('qwen2');
        await capture(ctx, 'form-preloaded-models', answer.editor.locator('select[name="chat_model"]'));
      },
    },
    {
      name: 'precarga: un proveedor cambiado no sirve la lista de su configuración anterior, y su fallo se ve en el formulario',
      fn: async (ctx) => {
        await setup(ctx);
        // The base URL changes to a port nothing listens on, with a new key (a changed base URL needs the key typed again).
        await editProvider(ctx, RENAMED, { baseURL: DOWN_BASE, secret: `sk-down-precarga-${TAG}` });
        let answer = null;
        for (let attempt = 0; attempt < 20; attempt += 1) {
          answer = await openBotSettings(ctx);
          if (answer.editor && (await answer.editor.locator('[role="alert"]').count()) > 0) break;
          await delay(300);
        }
        ctx.assert(!answer.offered.includes('qwen2'), 'el formulario ofrece modelos de la configuración anterior del proveedor');
        await answer.editor.locator('[role="alert"]').waitFor({ timeout: 30000 });
        await checkStep(ctx, 'proveedor cambiado sin lista antigua');
      },
    },
  ],
};

// capture writes the desktop and the 390 px shots of a state, focusing the element it documents, into SCREEN_DIR.
async function capture(ctx, name, focus) {
  fs.mkdirSync(SCREEN_DIR, { recursive: true });
  for (const [label, size] of [['desktop', DESKTOP_SIZE], ['mobile-390', MOBILE_SIZE]]) {
    await ctx.page.setViewportSize(size);
    await delay(300);
    if (focus) await focus.scrollIntoViewIfNeeded();
    await delay(100);
    const file = path.join(SCREEN_DIR, `${name}-${label}.png`);
    await ctx.page.screenshot({ path: file });
    console.log(`screenshot: ${file}`);
  }
  await ctx.page.setViewportSize(DESKTOP_SIZE);
}

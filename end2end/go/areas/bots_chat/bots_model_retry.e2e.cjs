// end2end/go/areas/bots_chat/bots_model_retry.e2e.cjs
// Go-mode e2e of the retry of a failed model listing (odd/tasks/bot-form-pickers.md, S9). A provider that cannot be reached shows its
// listing failure in the model field of the bot form, with a Retry control. Once the provider answers, Retry asks the same list
// again and the field morphs to it: no page reload, and the form keeps what was typed. The provider is the fake of
// end2end/fake_model.cjs (MODEL_URL), which lists llama3, fake-model, qwen2 and nomic-embed; the first one points at a port where
// nothing listens, so its listing fails at once.
// Run it alone with `end2end/go/run_go.sh bots_model_retry`.
const fs = require('fs');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { MODEL_URL, visible, markDocument, checkStep, createProvider, delay, settle, waitFor } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Proveedor reintento ${TAG}`;
const DOWN_BASE = 'http://127.0.0.1:9/v1';
const DESKTOP_SIZE = { width: 1440, height: 860 };
const MOBILE_SIZE = { width: 390, height: 844 };
const SCREEN_DIR = path.join(__dirname, '..', '..', 'screenshots', 'bot-form-pickers');

// modelListings is how many model listings the fake model served.
async function modelListings() {
  const response = await fetch(`${process.env.IWF_E2E_MODEL_CONTROL_URL}/_models`);
  return (await response.json()).models;
}

// newBot opens the form of a new bot from the list and returns it. htmx binds the editor's attributes when its swap settles.
async function newBot(ctx) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await markDocument(ctx);
  await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
  const editor = visible(ctx, '[data-bot-editor]');
  await editor.waitFor({ timeout: 10000 });
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
  return editor;
}

// fixProvider changes the provider's address to the fake model in a second window of the same browser context, the way a user
// would edit it while the form stays open in the first one.
async function fixProvider(ctx, name, baseURL, secret) {
  const other = await ctx.page.context().newPage();
  try {
    await other.goto(`${ctx.base}/bots/providers`, { waitUntil: 'domcontentloaded' });
    await other.locator('[data-bots-providers]:visible').waitFor({ timeout: 10000 });
    await other.locator('[data-provider]:visible').filter({ hasText: name }).getByRole('button', { name: 'Editar', exact: true }).click();
    const form = other.locator('[data-provider-editor]:visible');
    await form.waitFor({ timeout: 10000 });
    await other.waitForFunction((value) => document.querySelector('[data-provider-editor] input[name="name"]')?.value === value, name, { timeout: 10000 });
    await form.locator('input[name="base_url"]').fill(baseURL);
    await form.locator('input[name="secret"]').fill(secret);
    await form.getByRole('button', { name: 'Guardar', exact: true }).click();
    await other.getByText('Proveedor guardado.').first().waitFor({ timeout: 10000 });
  } finally {
    await other.close();
  }
}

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

let ready = false;
async function setup(ctx) {
  if (ready) return;
  await createProvider(ctx, { name: PROVIDER, secret: `sk-reintento-${TAG}`, baseURL: DOWN_BASE });
  ready = true;
}

module.exports = {
  name: 'bots_model_retry',
  tests: [
    {
      name: 'reintento: un listado fallido ofrece reintentar en su campo, y reintentar muestra la lista sin recargar la página',
      fn: async (ctx) => {
        await setup(ctx);
        const editor = await newBot(ctx);
        await editor.locator('input[name="name"]').fill(`Bot reintento ${TAG}`);
        await editor.locator('select[name="chat_provider"]').selectOption({ label: PROVIDER });

        const field = visible(ctx, '[data-bot-model="chat"]');
        await field.locator('[role="alert"]').waitFor({ timeout: 30000 });
        const retry = field.locator('[data-bot-retry]');
        await retry.waitFor({ timeout: 10000 });
        ctx.assert((await field.locator('select[name="chat_model"] option[value="qwen2"]').count()) === 0, 'el listado fallido ya ofrece modelos');
        await capture(ctx, 'model-retry-failed', field);

        // The provider answers from now on: its address is fixed in another window, and the save lists it again in the background.
        const before = await modelListings();
        await fixProvider(ctx, PROVIDER, MODEL_URL, `sk-reintento-ok-${TAG}`);
        await waitFor(async () => (await modelListings()) > before, 'el proveedor no se volvió a listar tras corregirlo', 15000);
        await delay(300);

        await retry.click();
        await field.locator('select[name="chat_model"] option[value="qwen2"]').waitFor({ state: 'attached', timeout: 15000 });
        await settle(ctx);
        ctx.assert((await field.locator('[role="alert"]').count()) === 0, 'el reintento dejó el fallo en el campo');
        ctx.assert((await editor.locator('input[name="name"]').inputValue()) === `Bot reintento ${TAG}`, 'el reintento perdió lo escrito en el formulario');
        await checkStep(ctx, 'reintento del listado');
      },
    },
  ],
};

// end2end/go/areas/bots_chat/bots_form_pickers_screens.e2e.cjs
// Go-mode e2e of the bot form pickers (odd/tasks/bot-form-pickers.md, T1-T3; S1-S4, S6): the model selects of a provider, the
// listing failure, the folder picker of the assigned directory, and the knowledge tab with its picker and its ingests. Each state
// is captured at desktop (1440 px) and at a phone (390 px) width into end2end/go/screenshots/bot-form-pickers/, which is git-ignored.
// Fake data only: the workdir and the files are written under the temporary folder of the run.
// Run it alone with `end2end/go/run_go.sh bots_form_pickers_screens`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBotList, botLink, openBotTab, delay } = helpers;

const TAG = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || os.tmpdir();
const PROVIDER = `Proveedor pantallas ${TAG}`;
const DOWN = `Proveedor caido pantallas ${TAG}`;
const BOT = `Bot pantallas ${TAG}`;
const DOWN_BASE = 'http://127.0.0.1:9/v1';
const DESKTOP_SIZE = { width: 1440, height: 860 };
const MOBILE_SIZE = { width: 390, height: 844 };
const SCREEN_DIR = path.join(__dirname, '..', '..', 'screenshots', 'bot-form-pickers');

// The bot's directory: a text file, a sub-folder with a text file, and a binary file the knowledge reading refuses.
const PROJECT = path.join(TMP, `bots-pantallas-${TAG}`);
fs.mkdirSync(path.join(PROJECT, 'docs'), { recursive: true });
fs.writeFileSync(path.join(PROJECT, 'notes.md'), 'Notas de ejemplo: el despliegue es los martes.\n');
fs.writeFileSync(path.join(PROJECT, 'docs', 'guia.md'), 'Guía de ejemplo del flujo de revisión.\n');
fs.writeFileSync(path.join(PROJECT, 'bin.dat'), Buffer.from([0x00, 0x01, 0x02, 0xff, 0xfe]));

let ready = false;
async function setup(ctx) {
  if (ready) return;
  await createProvider(ctx, { name: PROVIDER, secret: `sk-pantallas-${TAG}` });
  await createProvider(ctx, { name: DOWN, baseURL: DOWN_BASE, secret: `sk-down-pantallas-${TAG}` });
  await createBot(ctx, { name: BOT, provider: PROVIDER, workdir: PROJECT });
  ready = true;
}

// newBotEditor opens the form of a new bot and waits until its scripts have settled.
async function newBotEditor(ctx) {
  await openBotList(ctx);
  await markDocument(ctx);
  await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
  const editor = visible(ctx, '[data-bot-editor]');
  await editor.waitFor({ timeout: 10000 });
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
  return editor;
}

// capture saves the page at desktop and at phone width, and fails when the phone page scrolls sideways.
async function capture(ctx, name, focus) {
  fs.mkdirSync(SCREEN_DIR, { recursive: true });
  for (const [label, size] of [['desktop', DESKTOP_SIZE], ['mobile-390', MOBILE_SIZE]]) {
    await ctx.page.setViewportSize(size);
    await delay(300);
    // The element the shot documents is scrolled into view first, so it is on the picture.
    if (focus) await focus.scrollIntoViewIfNeeded();
    await delay(100);
    const overflow = await ctx.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    ctx.assert(overflow <= 0, `${name} (${label}): la pantalla se desplaza ${overflow} px a los lados`);
    const file = path.join(SCREEN_DIR, `${name}-${label}.png`);
    await ctx.page.screenshot({ path: file });
    console.log(`screenshot: ${file}`);
  }
  await ctx.page.setViewportSize(DESKTOP_SIZE);
  await delay(200);
}

// card is the sources card of the knowledge tab; openPicker opens the server picker from it.
const card = (ctx) => visible(ctx, '[data-knowledge-sources]');
async function openKnowledgePicker(ctx) {
  await card(ctx).getByRole('button', { name: 'Añadir del servidor', exact: true }).click();
  const picker = ctx.page.locator('div[id^="bot-knowledge-picker-"]');
  await picker.getByText('Elegir fichero o carpeta', { exact: true }).waitFor({ timeout: 10000 });
  return picker;
}
async function browseTo(ctx, picker, folder) {
  await picker.locator('input[name="path"][aria-label="Ruta"]').fill(folder);
  await picker.getByRole('button', { name: 'Ir', exact: true }).click();
  await picker.locator('input[name="path"][aria-label="Ruta"]').evaluate((input, expected) => input.value === expected, folder);
}
async function openKnowledgeTab(ctx) {
  await openBotList(ctx);
  await botLink(ctx, BOT).click();
  await openBotTab(ctx, 'Conocimiento', '[data-bot-knowledge]');
  await markDocument(ctx);
}

module.exports = {
  name: 'bots_form_pickers_screens',
  tests: [
    {
      name: 'pantallas: el formulario del bot con los modelos del proveedor y el selector de directorio',
      fn: async (ctx) => {
        await setup(ctx);
        const editor = await newBotEditor(ctx);
        await editor.locator('input[name="name"]').fill(`Bot nuevo ${TAG}`);
        await editor.locator('select[name="chat_provider"]').selectOption({ label: PROVIDER });
        await editor.locator('select[name="chat_model"]').waitFor({ timeout: 15000 });
        await capture(ctx, 'form-models', editor.locator('select[name="chat_provider"]'));

        await editor.locator('input[name="workdir"]').fill(PROJECT);
        await editor.locator('input[name="workdir"]').locator('xpath=ancestor::div[contains(@class,"items-end")][1]').getByRole('button', { name: 'Elegir…', exact: true }).click();
        const picker = ctx.page.locator('div[id^="bot-folder-picker-"]');
        await picker.getByText('Elegir carpeta', { exact: true }).waitFor({ timeout: 10000 });
        await capture(ctx, 'form-workdir-picker', picker);
        await checkStep(ctx, 'formulario con modelos y selector de directorio');
      },
    },
    {
      name: 'pantallas: un proveedor que no responde muestra el fallo de la lista en el formulario',
      fn: async (ctx) => {
        await setup(ctx);
        const editor = await newBotEditor(ctx);
        const asked = ctx.page.waitForResponse((response) => response.url().includes('/bots/models'), { timeout: 15000 });
        await editor.locator('select[name="chat_provider"]').selectOption({ label: DOWN });
        await asked;
        await editor.locator('[role="alert"]').waitFor({ timeout: 30000 });
        await capture(ctx, 'form-models-listing-error', editor.locator('[role="alert"]'));
        await editor.getByRole('button', { name: 'Cancelar', exact: true }).click();
      },
    },
    {
      name: 'pantallas: el conocimiento con fuentes añadidas en segundo plano',
      fn: async (ctx) => {
        await setup(ctx);
        await openKnowledgeTab(ctx);
        const picker = await openKnowledgePicker(ctx);
        await browseTo(ctx, picker, PROJECT);
        await picker.getByRole('button', { name: /^notes\.md\b/  }).click();
        await ctx.page.locator('div[id^="bot-knowledge-picker-"] #modal-panel').waitFor({ state: 'detached', timeout: 10000 });
        await card(ctx).locator('[data-knowledge-job][data-knowledge-state="done"]', { hasText: 'notes.md' }).waitFor({ timeout: 15000 });
        await capture(ctx, 'knowledge-sources-done');
        await checkStep(ctx, 'fuente lista');
      },
    },
    {
      name: 'pantallas: un fichero que no se puede leer aparece como error con su motivo',
      fn: async (ctx) => {
        await setup(ctx);
        await openKnowledgeTab(ctx);
        const picker = await openKnowledgePicker(ctx);
        await browseTo(ctx, picker, PROJECT);
        await picker.getByRole('button', { name: /^bin\.dat\b/  }).click();
        await ctx.page.locator('div[id^="bot-knowledge-picker-"] #modal-panel').waitFor({ state: 'detached', timeout: 10000 });
        await card(ctx).locator('[data-knowledge-job][data-knowledge-state="failed"]', { hasText: 'bin.dat' }).waitFor({ timeout: 15000 });
        await capture(ctx, 'knowledge-sources-failed');
        await checkStep(ctx, 'fichero con error');
      },
    },
    {
      name: 'pantallas: el selector de ficheros y carpetas de la pestaña de conocimiento',
      fn: async (ctx) => {
        await setup(ctx);
        await openKnowledgeTab(ctx);
        const picker = await openKnowledgePicker(ctx);
        await browseTo(ctx, picker, PROJECT);
        await picker.getByRole('button', { name: /^notes\.md\b/  }).waitFor({ timeout: 10000 });
        await capture(ctx, 'knowledge-picker-files');
        await checkStep(ctx, 'selector de ficheros');
      },
    },
  ],
};

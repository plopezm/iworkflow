// end2end/go/areas/bots_chat/bots_knowledge_sources.e2e.cjs
// Go-mode e2e of the knowledge sources added from the server (odd/tasks/bot-form-pickers.md, T3; S4, S6). In the knowledge tab of a
// bot, "Añadir del servidor" opens the server's picker. A file or a folder inside the bot's directory becomes a source: the choice
// answers at once with the picker closed, the card shows the ingest in progress and then "Listo", and the card refreshes by morph
// without a reload. A path outside the bot's directory is refused with its reason and the picker stays open.
// Run it alone with `end2end/go/run_go.sh bots_knowledge_sources`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBotList, botLink, openBotTab, waitNotice } = helpers;

const TAG = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || os.tmpdir();
const PROVIDER = `Proveedor fuentes ${TAG}`;
const BOT = `Bot fuentes ${TAG}`;

// The bot's directory holds a file and a sub-folder with a file; a folder outside it holds a file the bot may not read.
const PROJECT = path.join(TMP, `bots-knowledge-${TAG}`);
const DOCS = path.join(PROJECT, 'docs');
const OUTSIDE = path.join(TMP, `bots-knowledge-outside-${TAG}`);
fs.mkdirSync(DOCS, { recursive: true });
fs.mkdirSync(OUTSIDE, { recursive: true });
fs.writeFileSync(path.join(PROJECT, 'notes.md'), 'Las notas del proyecto: el despliegue es los martes.\n');
fs.writeFileSync(path.join(DOCS, 'guia.md'), 'La guía describe el flujo de revisión.\n');
fs.writeFileSync(path.join(OUTSIDE, 'secreto.md'), 'Esto no debe entrar.\n');

let ready = false;
// setup creates the provider and the bot once, and opens the bot's knowledge tab.
async function setup(ctx) {
  if (!ready) {
    await createProvider(ctx, { name: PROVIDER, secret: `sk-knowledge-${TAG}` });
    await createBot(ctx, { name: BOT, provider: PROVIDER, workdir: PROJECT });
    ready = true;
  }
  await openBotList(ctx);
  await botLink(ctx, BOT).click();
  await openBotTab(ctx, 'Conocimiento', '[data-bot-knowledge]');
  return visible(ctx, '[data-knowledge-sources]');
}

// card returns the sources card of the knowledge tab.
const card = (ctx) => visible(ctx, '[data-knowledge-sources]');

// openPicker opens the server picker from the card and returns it.
async function openPicker(ctx) {
  await card(ctx).getByRole('button', { name: 'Añadir del servidor', exact: true }).click();
  const picker = ctx.page.locator('div[id^="bot-knowledge-picker-"]');
  await picker.getByText('Elegir fichero o carpeta', { exact: true }).waitFor({ timeout: 10000 });
  return picker;
}

// browse opens the picker at a path the user types.
async function browse(ctx, picker, folder) {
  await picker.locator('input[name="path"][aria-label="Ruta"]').fill(folder);
  await picker.getByRole('button', { name: 'Ir', exact: true }).click();
  await picker.locator('input[name="path"][aria-label="Ruta"]').evaluate((input, expected) => input.value === expected, folder);
}

// waitReady waits until the card shows an ingest with the given label as done.
async function waitReady(ctx, label) {
  const row = card(ctx).locator('[data-knowledge-job]', { hasText: label });
  await row.waitFor({ timeout: 15000 });
  await ctx.page.waitForFunction((text) => {
    const rows = [...document.querySelectorAll('[data-knowledge-job]')];
    return rows.some((r) => r.textContent.includes(text) && r.getAttribute('data-knowledge-state') === 'done');
  }, label, { timeout: 15000 });
}

module.exports = {
  name: 'bots_knowledge_sources',
  tests: [
    {
      name: 'fuentes: un fichero del directorio del bot se añade en segundo plano y la tarjeta muestra Listo sin recargar',
      fn: async (ctx) => {
        await setup(ctx);
        await markDocument(ctx);
        const picker = await openPicker(ctx);
        await browse(ctx, picker, PROJECT);
        await picker.getByRole('button', { name: /^notes\.md\b/  }).click();
        // The picker closes at once, and the card refreshes out of band.
        await ctx.page.locator('div[id^="bot-knowledge-picker-"] #modal-panel').waitFor({ state: 'detached', timeout: 10000 });
        await waitReady(ctx, 'notes.md');
        const row = card(ctx).locator('[data-knowledge-job]', { hasText: 'notes.md' });
        ctx.assert((await row.getAttribute('data-knowledge-state')) === 'done', 'el fichero no quedó listo');
        ctx.assert((await card(ctx).textContent()).includes('Listo'), 'la tarjeta no muestra Listo');
        await checkStep(ctx, 'fichero añadido y listo');
      },
    },
    {
      name: 'fuentes: una carpeta del directorio del bot se añade con Usar esta carpeta',
      fn: async (ctx) => {
        await setup(ctx);
        await markDocument(ctx);
        const picker = await openPicker(ctx);
        await browse(ctx, picker, DOCS);
        await picker.getByRole('button', { name: 'Usar esta carpeta', exact: true }).click();
        await ctx.page.locator('div[id^="bot-knowledge-picker-"] #modal-panel').waitFor({ state: 'detached', timeout: 10000 });
        await waitReady(ctx, 'docs');
        ctx.assert((await card(ctx).textContent()).includes('Listo'), 'la carpeta no quedó lista');
        await checkStep(ctx, 'carpeta añadida y lista');
      },
    },
    {
      name: 'fuentes: una ruta fuera del directorio del bot se rechaza con el motivo y el selector sigue abierto',
      fn: async (ctx) => {
        await setup(ctx);
        await markDocument(ctx);
        const picker = await openPicker(ctx);
        await browse(ctx, picker, OUTSIDE);
        await picker.getByRole('button', { name: 'Usar esta carpeta', exact: true }).click();
        // The refusal names its reason in the screen's words; the log text of the reader stays out of the screen.
        await picker.getByText('la ruta está fuera del directorio del bot y de sus workspaces', { exact: false }).waitFor({ timeout: 10000 });
        ctx.assert((await picker.getByText('knowledge reads only inside', { exact: false }).count()) === 0, 'el texto de registro del rechazo llegó a la pantalla');
        ctx.assert(await ctx.page.locator('div[id^="bot-knowledge-picker-"] #modal-panel').isVisible(), 'el selector debería seguir abierto');
        await checkStep(ctx, 'ruta rechazada con motivo');
      },
    },
  ],
};

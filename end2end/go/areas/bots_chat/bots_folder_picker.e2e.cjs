// end2end/go/areas/bots_chat/bots_folder_picker.e2e.cjs
// Go-mode e2e of the bot's assigned directory picker (odd/tasks/bot-form-pickers.md, T2; S3, S5). The "Directorio asignado"
// field has a "Elegir…" button that opens the server's folder picker (the same one the workspace registration uses). The picker
// browses the server, creates a folder inside the home folder, and fills the field when the user chooses a folder. The bot form
// keeps what was typed while the picker is used, and every step asserts that the document was not reloaded and that the swaps
// in the bots screens are morphs (see _bots_helpers.cjs).
// Run it alone with `end2end/go/run_go.sh bots_folder_picker`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, openBotList, botLink, idFromHref, waitNotice, chooseModel } = helpers;

const TAG = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || os.tmpdir();
const PROVIDER = `Proveedor carpeta ${TAG}`;

// The project folder the picker browses to: a folder with a sub-folder the test chooses.
const PROJECT = path.join(TMP, `bots-folder-picker-${TAG}`);
const CHILD = path.join(PROJECT, 'proyecto');
fs.mkdirSync(CHILD, { recursive: true });

let providerReady = false;
async function ensureProvider(ctx) {
  if (providerReady) return;
  await createProvider(ctx, { name: PROVIDER, secret: `sk-folder-${TAG}` });
  providerReady = true;
}

// newBotEditor opens the form of a new bot from the list and returns it.
async function newBotEditor(ctx) {
  await openBotList(ctx);
  await markDocument(ctx);
  await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
  const editor = visible(ctx, '[data-bot-editor]');
  await editor.waitFor({ timeout: 10000 });
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
  return editor;
}

// chooseButton is the "Elegir…" button of the assigned directory: the one in the same row as the workdir field.
function chooseButton(editor) {
  return editor.locator('input[name="workdir"]').locator('xpath=ancestor::div[contains(@class,"items-end")][1]').getByRole('button', { name: 'Elegir…', exact: true });
}

// pickerOpen waits for the folder picker to be open, with its title.
async function pickerOpen(ctx) {
  const picker = ctx.page.locator('div[id^="bot-folder-picker-"]');
  await picker.getByText('Elegir carpeta', { exact: true }).waitFor({ timeout: 10000 });
  return picker;
}

module.exports = {
  name: 'bots_folder_picker',
  tests: [
    {
      name: 'directorio asignado: el selector de carpetas navega el servidor y elegir una carpeta rellena el campo sin recargar',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const editor = await newBotEditor(ctx);
        await editor.locator('input[name="name"]').fill(`Bot carpeta ${TAG}`);
        await editor.locator('select[name="chat_provider"]').selectOption({ label: PROVIDER });
        await editor.locator('input[name="workdir"]').fill('/escrito/antes');
        ctx.assert((await chooseButton(editor).count()) === 1, 'el campo de directorio asignado no tiene su boton de elegir');

        await chooseButton(editor).click();
        const picker = await pickerOpen(ctx);
        await picker.locator('input[name="workdir"][aria-label="Ruta"]').fill(PROJECT);
        await picker.getByRole('button', { name: 'Ir', exact: true }).click();
        await picker.getByRole('button', { name: /proyecto/ }).first().waitFor({ timeout: 10000 });
        await picker.getByRole('button', { name: /proyecto/ }).first().click();
        await ctx.page.waitForFunction((expected) => document.querySelector('div[id^="bot-folder-picker-"] input[name="workdir"]')?.value === expected, CHILD, { timeout: 10000 });
        await picker.getByRole('button', { name: 'Usar esta carpeta', exact: true }).click();
        await ctx.page.locator('div[id^="bot-folder-picker-"] #modal-panel').waitFor({ state: 'detached', timeout: 10000 });

        const value = await editor.locator('input[name="workdir"]').inputValue();
        ctx.assert(value === CHILD, `el directorio asignado es ${value}, se esperaba ${CHILD}`);
        ctx.assert((await editor.locator('input[name="name"]').inputValue()) === `Bot carpeta ${TAG}`, 'el selector borró el nombre escrito');
        await checkStep(ctx, 'carpeta elegida');
      },
    },
    {
      name: 'directorio asignado: crear una carpeta en el selector la deja elegida',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const editor = await newBotEditor(ctx);
        const name = `carpeta-nueva-${TAG}`;

        await chooseButton(editor).click();
        const picker = await pickerOpen(ctx);
        await picker.getByRole('textbox', { name: 'Nombre de la nueva carpeta' }).fill(name);
        await picker.getByRole('button', { name: 'Crear', exact: true }).click();
        // The created folder is open once the path field shows it; the "Usar" button exists before the create answer too.
        await ctx.page.waitForFunction((base) => document.querySelector('div[id^="bot-folder-picker-"] input[name="workdir"][aria-label="Ruta"]')?.value.endsWith(base), name, { timeout: 10000 });
        await picker.getByRole('button', { name: 'Usar esta carpeta', exact: true }).click();
        await ctx.page.locator('div[id^="bot-folder-picker-"] #modal-panel').waitFor({ state: 'detached', timeout: 10000 });

        const value = await editor.locator('input[name="workdir"]').inputValue();
        ctx.assert(path.basename(value) === name, `el directorio asignado es ${value}, se esperaba una carpeta ${name}`);
        ctx.assert(fs.existsSync(value), `la carpeta ${value} no existe en el servidor`);
        await checkStep(ctx, 'carpeta creada y elegida');
      },
    },
    {
      name: 'directorio asignado: el bot se guarda con la carpeta elegida',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const editor = await newBotEditor(ctx);
        const name = `Bot elegido ${TAG}`;
        await editor.locator('input[name="name"]').fill(name);
        await editor.locator('select[name="chat_provider"]').selectOption({ label: PROVIDER });
        await chooseModel(editor, 'chat_model', 'llama3');
        await chooseButton(editor).click();
        const picker = await pickerOpen(ctx);
        await picker.locator('input[name="workdir"][aria-label="Ruta"]').fill(PROJECT);
        await picker.getByRole('button', { name: 'Ir', exact: true }).click();
        await ctx.page.waitForFunction((expected) => document.querySelector('div[id^="bot-folder-picker-"] input[name="workdir"][aria-label="Ruta"]')?.value === expected, PROJECT, { timeout: 10000 });
        await picker.getByRole('button', { name: 'Usar esta carpeta', exact: true }).click();
        await editor.locator('input[name="workdir"]').waitFor({ timeout: 10000 });
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Bot creado.');
        await botLink(ctx, name).waitFor({ timeout: 10000 });
        ctx.assert(idFromHref(await botLink(ctx, name).getAttribute('href')), 'el bot guardado no tiene enlace');
        await checkStep(ctx, 'bot guardado con la carpeta');
      },
    },
  ],
};

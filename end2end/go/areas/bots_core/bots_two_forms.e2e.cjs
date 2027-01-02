// end2end/go/areas/bots_core/bots_two_forms.e2e.cjs
// Go-mode e2e of two bot tabs open in the dock (odd/tasks/bot-form-pickers.md, B1 of the T2/T3 verification): both bots' tabs stay
// open and only one is shown. The "Elegir…" button of the shown bot's form opens the picker in that form's own container: one
// picker is visible, and it fills that form's directory field. The collision of the static ids is covered by the component tests
// (each form's field and picker carry its bot's id); the dock keeps only the shown bot's form in the page.
// Every step asserts that the document was not reloaded (see _bots_helpers.cjs).
// Run it alone with `end2end/go/run_go.sh bots_two_forms`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBot } = helpers;

const TAG = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || os.tmpdir();
const PROVIDER = `Proveedor dos formularios ${TAG}`;
const A = `Bot dos A ${TAG}`;
const B = `Bot dos B ${TAG}`;
const DIR_A = path.join(TMP, `bots-dos-a-${TAG}`);
const DIR_B = path.join(TMP, `bots-dos-b-${TAG}`);
const CHOSEN_A = path.join(DIR_A, 'elegida');
fs.mkdirSync(CHOSEN_A, { recursive: true });
fs.mkdirSync(DIR_B, { recursive: true });

// hex is the encoding of a bot id in the DOM ids of its form (see domID in the components).
const hex = (id) => Buffer.from(id).toString('hex');

let ready = false;
async function setup(ctx) {
  if (ready) return;
  await createProvider(ctx, { name: PROVIDER, secret: `sk-dos-${TAG}` });
  await createBot(ctx, { name: A, provider: PROVIDER, workdir: DIR_A });
  await createBot(ctx, { name: B, provider: PROVIDER, workdir: DIR_B });
  ready = true;
}

module.exports = {
  name: 'bots_two_forms',
  tests: [
    {
      name: 'dos bots abiertos: el selector de A es el único visible, y rellena el campo de A dentro de su propio formulario',
      fn: async (ctx) => {
        await setup(ctx);
        // B's form is opened first and A's last, so A's tab is the one shown and B's form stays in the page, hidden.
        const idB = await openBot(ctx, B);
        const idA = await openBot(ctx, A);
        await markDocument(ctx);
        const editorA = visible(ctx, '[data-bot-editor]');
        await editorA.waitFor({ timeout: 10000 });
        await editorA.locator('input[name="workdir"]').waitFor({ timeout: 10000 });
        const fieldA = ctx.page.locator(`[id="bot-workdir-${hex(idA)}"]`);

        await editorA.locator('input[name="workdir"]').locator('xpath=ancestor::div[contains(@class,"items-end")][1]').getByRole('button', { name: 'Elegir…', exact: true }).click();
        const shown = ctx.page.locator('[data-modal-panel]:visible');
        await shown.waitFor({ timeout: 10000 });
        ctx.assert((await shown.count()) === 1, `hay ${await shown.count()} selectores visibles; debe haber uno`);
        const pickerA = ctx.page.locator(`[id="bot-folder-picker-${hex(idA)}"]`);
        ctx.assert((await pickerA.locator('[data-modal-panel]').count()) === 1, 'el selector no se abrió en el formulario de A');

        await pickerA.locator('input[name="workdir"][aria-label="Ruta"]').fill(CHOSEN_A);
        await pickerA.getByRole('button', { name: 'Ir', exact: true }).click();
        await pickerA.getByRole('button', { name: 'Usar esta carpeta', exact: true }).click();
        await ctx.page.waitForFunction((args) => document.querySelector(`[id="${args.id}"]`)?.value === args.value, { id: `bot-workdir-${hex(idA)}`, value: CHOSEN_A }, { timeout: 10000 });

        ctx.assert((await fieldA.inputValue()) === CHOSEN_A, 'el campo de A no recibió la carpeta elegida');
        ctx.assert((await ctx.page.locator('#dock [data-dock-tab-button]').filter({ hasText: B }).count()) === 1, 'la pestaña de B sigue abierta junto a la de A');
        await checkStep(ctx, 'dos formularios: el selector rellena solo su formulario');
      },
    },
  ],
};

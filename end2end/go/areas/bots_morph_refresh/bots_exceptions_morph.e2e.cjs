// end2end/go/areas/bots_morph_refresh/bots_exceptions_morph.e2e.cjs
// Go-mode e2e of the network exceptions of a bot, added and removed from the bot's page (odd/tasks/bots.md, T9a; S12, S14).
// Adding one answers with the page's own section morphed; removing one asks first and then morphs the section away. Every step
// checks that the document was not reloaded and that the swaps are morphs (see _bots_helpers.cjs). Run it alone with
// `end2end/go/run_go.sh bots_exceptions_morph`.
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBot, waitNotice } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Proveedor excepciones ${TAG}`;
const BOT = `Bot excepciones ${TAG}`;
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-exceptions-morph-e2e-${TAG}`);

const exceptionRow = (ctx, label) => visible(ctx, '[data-bot-exception]').filter({ hasText: label });

module.exports = {
  name: 'bots_exceptions_morph',
  tests: [
    {
      name: 'excepciones: añadir una de la red local y eliminarla sin recargar la página',
      fn: async (ctx) => {
        await createProvider(ctx, { name: PROVIDER });
        await createBot(ctx, { name: BOT, provider: PROVIDER, workdir: WORKDIR });
        await openBot(ctx, BOT);
        await markDocument(ctx);

        const form = visible(ctx, '[data-bot-exception-form]');
        await form.locator('input[name="host"]').fill('192.168.50.11');
        await form.locator('input[name="port"]').fill('9000');
        await form.getByRole('button', { name: 'Añadir excepción', exact: true }).click();
        await waitNotice(ctx, 'Excepción añadida.');
        await checkStep(ctx, 'añadir excepción');
        const row = exceptionRow(ctx, '192.168.50.11:9000');
        await row.waitFor({ timeout: 10000 });
        ctx.assert((await row.count()) === 1, 'la excepción añadida no aparece en la página del bot');

        await row.getByRole('button', { name: 'Eliminar', exact: true }).click();
        await waitNotice(ctx, 'Excepción eliminada.');
        await checkStep(ctx, 'eliminar excepción');
        ctx.assert((await exceptionRow(ctx, '192.168.50.11:9000').count()) === 0, 'la excepción eliminada sigue en la página del bot');
      },
    },
  ],
};

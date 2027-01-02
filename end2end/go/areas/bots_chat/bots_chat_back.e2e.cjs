// end2end/go/areas/bots_chat/bots_chat_back.e2e.cjs
// Go-mode e2e of the way back from a bot's chat (odd/tasks/bots.md, T9a; S10, S14): "Volver al bot" opens the bot's page as a
// dock tab and leaves the chat as it was. Every step checks that the document was not reloaded and that the swaps are morphs
// (see _bots_helpers.cjs). Run it alone with `end2end/go/run_go.sh bots_chat_back`.
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBot } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Proveedor volver ${TAG}`;
const BOT = `Bot volver ${TAG}`;
// The bot's directory is a folder of the run's temporary directory (never removed by the suite).
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-chat-back-e2e-${TAG}`);

module.exports = {
  name: 'bots_chat_back',
  tests: [
    {
      name: 'chat: "Volver al bot" abre la página del bot sin recargar el documento',
      fn: async (ctx) => {
        await createProvider(ctx, { name: PROVIDER });
        await createBot(ctx, { name: BOT, provider: PROVIDER, workdir: WORKDIR });
        await openBot(ctx, BOT);
        await markDocument(ctx);
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Chat', exact: true }).click();
        const chat = visible(ctx, '[data-bot-chat]');
        await chat.waitFor({ timeout: 10000 });
        await checkStep(ctx, 'abrir el chat desde la página del bot');

        // The bot's page is its shell (header and tab row, S5); its default tab is the chat, so the link returns to that page.
        await chat.getByRole('link', { name: 'Volver al bot', exact: true }).click();
        await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'volver al bot desde el chat');
        const heading = await visible(ctx, '[data-bot-header]').locator('h1').first().innerText();
        ctx.assert(heading === BOT, `la página muestra "${heading}" tras volver, no "${BOT}"`);
        ctx.assert((await visible(ctx, '[data-bot-tabs] [data-bot-tab="chat"]').getAttribute('aria-current')) === 'true', 'la pestaña Chat no queda abierta tras volver al bot');
        await visible(ctx, '[data-bot-chat]').waitFor({ timeout: 10000 });
      },
    },
  ],
};

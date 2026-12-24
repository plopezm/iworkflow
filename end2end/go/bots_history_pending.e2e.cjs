// end2end/go/bots_history_pending.e2e.cjs
// Go-mode e2e of an undo question that stays open while the bot's memory or skills change in another tab of the same page
// (odd/tasks/bots.md, T9a; S9, S14). Saving a memory or a skill refreshes an open history, and the refresh must keep the
// question the user is answering: a refresh that drops it makes the user ask again, or lose the answer they were giving.
// Every step checks that the document was not reloaded and that the swaps are morphs (see _bots_helpers.cjs). Run it alone
// with `end2end/go/run_go.sh bots_history_pending`.
const os = require('os');
const path = require('path');
const helpers = require('./_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBot, openBotTab, waitNotice } = helpers;

const TAG = Date.now().toString();
const BOT_MEMORY = `Bot pendiente recuerdo ${TAG}`;
const BOT_SKILL = `Bot pendiente skill ${TAG}`;
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-history-pending-e2e-${TAG}`);
const FIRST = `Recuerdo con deshacer ${TAG}`;
const SECOND = `Recuerdo guardado mientras se pregunta ${TAG}`;
const SKILL = `skill-pendiente-${TAG}`;

const history = (ctx) => visible(ctx, '[data-bot-changes]');
const confirmBox = (ctx) => history(ctx).locator('[data-change-confirm]');
const changeRow = (ctx, text) => history(ctx).locator('[data-change]').filter({ hasText: text });
const undoOf = (row) => row.getByRole('button', { name: /^Deshacer…/ });

// Goes back to the bot's page from another dock tab, through the sidebar and the list, as the user does.
async function backToBotPage(ctx, id) {
  await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, `[data-bot] a[href="/bots/bot/${id}"]`).click();
  await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
}

// Saves a memory on the bot's Memory tab, from the page the test is on.
async function saveMemory(ctx, id, text) {
  await backToBotPage(ctx, id);
  await openBotTab(ctx, 'Memoria', '[data-bot-memory]');
  await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
  const editor = visible(ctx, '[data-memory-editor]');
  await editor.locator('textarea[name="content"]').fill(text);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await visible(ctx, '[data-memory]').filter({ hasText: text }).waitFor({ timeout: 10000 });
}

// Creates the bot with one memory, so its history has a change that can be undone, and opens the question to undo it. The
// question stays open on the history, and the test returns to the page afterwards.
async function openUndoQuestion(ctx, name) {
  const provider = `Proveedor de ${name}`;
  await createProvider(ctx, { name: provider });
  await createBot(ctx, { name, provider, workdir: WORKDIR });
  const id = await openBot(ctx, name);
  await markDocument(ctx);
  await openBotTab(ctx, 'Memoria', '[data-bot-memory]');
  await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
  const editor = visible(ctx, '[data-memory-editor]');
  await editor.locator('textarea[name="content"]').fill(FIRST);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await visible(ctx, '[data-memory]').filter({ hasText: FIRST }).waitFor({ timeout: 10000 });

  await backToBotPage(ctx, id);
  await openBotTab(ctx, 'Historial de cambios', '[data-bot-changes]');
  await undoOf(changeRow(ctx, FIRST)).click();
  await confirmBox(ctx).waitFor({ timeout: 10000 });
  await checkStep(ctx, 'pedir deshacer el recuerdo');
  return id;
}

module.exports = {
  name: 'bots_history_pending',
  tests: [
    {
      name: 'historial: guardar un recuerdo mientras se pregunta deshacer deja la pregunta abierta',
      fn: async (ctx) => {
        const id = await openUndoQuestion(ctx, BOT_MEMORY);
        await saveMemory(ctx, id, SECOND);
        await checkStep(ctx, 'guardar un recuerdo con la pregunta abierta');

        await backToBotPage(ctx, id);
        await openBotTab(ctx, 'Historial de cambios', '[data-bot-changes]');
        await checkStep(ctx, 'volver al historial con la pregunta abierta');
        ctx.assert((await confirmBox(ctx).count()) === 1, 'guardar un recuerdo descartó la pregunta de deshacer abierta');
      },
    },
    {
      name: 'historial: guardar una skill mientras se pregunta deshacer deja la pregunta abierta',
      fn: async (ctx) => {
        const id = await openUndoQuestion(ctx, BOT_SKILL);
        await backToBotPage(ctx, id);
        await openBotTab(ctx, 'Skills', '[data-bot-skills]');
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
        const editor = visible(ctx, '[data-skill-editor]');
        await editor.locator('input[name="name"]').fill(SKILL);
        await editor.locator('input[name="description"]').fill('Guardada con la pregunta abierta.');
        await editor.locator('textarea[name="instructions"]').fill('Instrucciones de prueba.');
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await visible(ctx, `[data-skill="${SKILL}"]`).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'guardar una skill con la pregunta abierta');

        await backToBotPage(ctx, id);
        await openBotTab(ctx, 'Historial de cambios', '[data-bot-changes]');
        await checkStep(ctx, 'volver al historial tras guardar la skill');
        ctx.assert((await confirmBox(ctx).count()) === 1, 'guardar una skill descartó la pregunta de deshacer abierta');
      },
    },
  ],
};

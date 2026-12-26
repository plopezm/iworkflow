// end2end/go/bots_history_pending.e2e.cjs
// Go-mode e2e of the undo question of a bot's history (odd/tasks/bots.md, T9a; S5, S7, S9, S14). The bot's memory, skills and
// history are panels of one page (S5): a panel change replaces the panel's content, so an undo question open on the history is
// gone when the user goes to Conocimiento and back. The question is then asked again on purpose, and the history it returns to
// shows what was saved meanwhile. The dock keeps one tab per bot, so the change is made from the page's own tabs, never from a
// second tab of the same bot. Every step checks that the document was not reloaded and that the swaps are morphs (see
// _bots_helpers.cjs). Run it alone with `end2end/go/run_go.sh bots_history_pending`.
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

// Saves a memory on the bot's Knowledge tab, from the page the test is on.
async function saveMemory(ctx, text) {
  await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
  await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
  const editor = visible(ctx, '[data-memory-editor]');
  await editor.locator('textarea[name="content"]').fill(text);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await visible(ctx, '[data-memory]').filter({ hasText: text }).waitFor({ timeout: 10000 });
}

// Creates the bot with one memory, so its history has a change that can be undone, and opens the question to undo it.
async function openUndoQuestion(ctx, name) {
  const provider = `Proveedor de ${name}`;
  await createProvider(ctx, { name: provider });
  await createBot(ctx, { name, provider, workdir: WORKDIR });
  await openBot(ctx, name);
  await markDocument(ctx);
  await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
  await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
  const editor = visible(ctx, '[data-memory-editor]');
  await editor.locator('textarea[name="content"]').fill(FIRST);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await visible(ctx, '[data-memory]').filter({ hasText: FIRST }).waitFor({ timeout: 10000 });

  await openBotTab(ctx, 'Historial', '[data-bot-changes]');
  await undoOf(changeRow(ctx, FIRST)).click();
  await confirmBox(ctx).waitFor({ timeout: 10000 });
  await checkStep(ctx, 'pedir deshacer el recuerdo');
}

module.exports = {
  name: 'bots_history_pending',
  tests: [
    {
      name: 'historial: cambiar a Conocimiento y guardar un recuerdo cierra la pregunta de deshacer; al volver, el historial muestra el cambio',
      fn: async (ctx) => {
        await openUndoQuestion(ctx, BOT_MEMORY);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await saveMemory(ctx, SECOND);
        await checkStep(ctx, 'guardar un recuerdo con la pregunta abierta');

        await openBotTab(ctx, 'Historial', '[data-bot-changes]');
        await checkStep(ctx, 'volver al historial tras guardar el recuerdo');
        ctx.assert((await confirmBox(ctx).count()) === 0, 'la pregunta de deshacer sigue abierta tras cambiar de pestaña');
        ctx.assert((await changeRow(ctx, SECOND).count()) === 1, 'el historial no muestra el recuerdo guardado al volver');
      },
    },
    {
      name: 'historial: cambiar a Conocimiento y guardar una skill cierra la pregunta de deshacer; al volver, el historial sigue al día',
      fn: async (ctx) => {
        await openUndoQuestion(ctx, BOT_SKILL);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
        const editor = visible(ctx, '[data-skill-editor]');
        await editor.locator('input[name="name"]').fill(SKILL);
        await editor.locator('input[name="description"]').fill('Guardada con la pregunta abierta.');
        await editor.locator('textarea[name="instructions"]').fill('Instrucciones de prueba.');
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await visible(ctx, `[data-skill="${SKILL}"]`).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'guardar una skill con la pregunta abierta');

        await openBotTab(ctx, 'Historial', '[data-bot-changes]');
        await checkStep(ctx, 'volver al historial tras guardar la skill');
        ctx.assert((await confirmBox(ctx).count()) === 0, 'la pregunta de deshacer sigue abierta tras cambiar de pestaña');
        ctx.assert((await history(ctx).innerText()).includes(SKILL), 'el historial no muestra la skill guardada al volver');
      },
    },
  ],
};

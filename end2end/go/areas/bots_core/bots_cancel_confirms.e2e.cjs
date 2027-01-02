// end2end/go/areas/bots_core/bots_cancel_confirms.e2e.cjs
// Go-mode e2e of the cancelled confirmations of a bot's deletes (odd/tasks/bots.md, T9a; S10, S14): a memory, a skill, a
// schedule and a network exception each ask before they are deleted. Cancelling the question keeps the item on the screen,
// without a reload of the page and with every swap a morph (see _bots_helpers.cjs). Each tab of a bot opens as a dock tab, so
// each test opens the bot's page again before the tab it checks. Run it alone with `end2end/go/run_go.sh bots_cancel_confirms`.
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, delay, markDocument, checkStep, createProvider, createBot, openBot, openBotTab, setConfirm, waitNotice } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Proveedor cancelar ${TAG}`;
const BOT = `Bot cancelar ${TAG}`;
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-cancel-confirms-e2e-${TAG}`);
const MEMORY = `Recuerdo que se queda ${TAG}`;
const SKILL = `skill-queda-${TAG}`;
const SCHEDULE = `Programación que se queda ${TAG}`;
const EXCEPTION_HOST = '192.168.50.12';
const EXCEPTION_PORT = '7000';

// Answers the next confirmation with 'reject', clicks the delete, and waits for the question to be settled. The question
// must be asked once: the harness records every question in window.__iwfAsked, so a delete that never asks would otherwise
// pass as a cancelled one. The confirmation is answered 'accept' again afterwards, so the next step is not affected.
async function cancelDelete(ctx, locator) {
  await setConfirm(ctx, 'reject');
  await ctx.page.evaluate(() => { window.__iwfAsked = []; });
  try {
    await locator.getByRole('button', { name: 'Eliminar', exact: true }).click();
    let asked = [];
    for (let attempt = 0; attempt < 50; attempt++) {
      asked = await ctx.page.evaluate(() => (window.__iwfAsked || []).slice());
      if (asked.length > 0) break;
      await delay(100);
    }
    if (asked.length !== 1) {
      throw new Error(`"Eliminar" debía pedir confirmación una vez y la pidió ${asked.length} veces`);
    }
    await delay(600);
  } finally {
    await setConfirm(ctx, 'accept');
  }
}

// Opens the bot's page by a load of the list, then marks the document: every click after the load is checked.
async function openBotPage(ctx) {
  await openBot(ctx, BOT);
  await markDocument(ctx);
}

module.exports = {
  name: 'bots_cancel_confirms',
  tests: [
    {
      name: 'borrados cancelados: una excepción de red sigue tras cancelar su borrado, sin recargar la página',
      fn: async (ctx) => {
        await createProvider(ctx, { name: PROVIDER });
        await createBot(ctx, { name: BOT, provider: PROVIDER, workdir: WORKDIR });
        await openBotPage(ctx);

        const form = visible(ctx, '[data-bot-exception-form]');
        await form.locator('input[name="host"]').fill(EXCEPTION_HOST);
        await form.locator('input[name="port"]').fill(EXCEPTION_PORT);
        await form.getByRole('button', { name: 'Añadir excepción', exact: true }).click();
        await waitNotice(ctx, 'Excepción añadida.');
        await checkStep(ctx, 'añadir la excepción');
        const exception = visible(ctx, '[data-bot-exception]').filter({ hasText: `${EXCEPTION_HOST}:${EXCEPTION_PORT}` });
        await exception.waitFor({ timeout: 10000 });
        await cancelDelete(ctx, exception);
        await checkStep(ctx, 'cancelar el borrado de la excepción');
        ctx.assert((await exception.count()) === 1, 'la excepción desapareció al cancelar su borrado');
      },
    },
    {
      name: 'borrados cancelados: un recuerdo sigue tras cancelar su borrado, sin recargar la página',
      fn: async (ctx) => {
        await openBotPage(ctx);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await checkStep(ctx, 'pestaña Memoria');
        await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
        const memoryEditor = visible(ctx, '[data-memory-editor]');
        await memoryEditor.locator('textarea[name="content"]').fill(MEMORY);
        await memoryEditor.getByRole('button', { name: 'Guardar', exact: true }).click();
        const memory = visible(ctx, '[data-memory]').filter({ hasText: MEMORY });
        await memory.waitFor({ timeout: 10000 });
        await checkStep(ctx, 'guardar el recuerdo');
        await cancelDelete(ctx, memory);
        await checkStep(ctx, 'cancelar el borrado del recuerdo');
        ctx.assert((await memory.count()) === 1, 'el recuerdo desapareció al cancelar su borrado');
      },
    },
    {
      name: 'borrados cancelados: una skill sigue tras cancelar su borrado, sin recargar la página',
      fn: async (ctx) => {
        await openBotPage(ctx);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
        await checkStep(ctx, 'pestaña Skills');
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
        const skillEditor = visible(ctx, '[data-skill-editor]');
        await skillEditor.locator('input[name="name"]').fill(SKILL);
        await skillEditor.locator('input[name="description"]').fill('Se queda.');
        await skillEditor.locator('textarea[name="instructions"]').fill('Instrucciones que se quedan.');
        await skillEditor.getByRole('button', { name: 'Guardar', exact: true }).click();
        const skill = visible(ctx, `[data-skill="${SKILL}"]`);
        await skill.waitFor({ timeout: 10000 });
        await checkStep(ctx, 'guardar la skill');
        await cancelDelete(ctx, skill);
        await checkStep(ctx, 'cancelar el borrado de la skill');
        ctx.assert((await skill.count()) === 1, 'la skill desapareció al cancelar su borrado');
      },
    },
    {
      name: 'borrados cancelados: una programación sigue tras cancelar su borrado, sin recargar la página',
      fn: async (ctx) => {
        await openBotPage(ctx);
        await openBotTab(ctx, 'Automatizaciones', '[data-bot-schedules]');
        await checkStep(ctx, 'pestaña Programaciones');
        await visible(ctx, '[data-bot-schedules]').getByRole('button', { name: 'Nueva programación', exact: true }).click();
        const editor = visible(ctx, '[data-schedule-editor]');
        await editor.locator('input[name="name"]').fill(SCHEDULE);
        await editor.locator('textarea[name="prompt"]').fill('Resume las notas.');
        await editor.locator('input[name="when"]').fill('cada día a las 9:00');
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Programación creada.');
        const schedule = visible(ctx, '[data-schedule]').filter({ hasText: SCHEDULE });
        await schedule.waitFor({ timeout: 10000 });
        await checkStep(ctx, 'crear la programación');
        await cancelDelete(ctx, schedule);
        await checkStep(ctx, 'cancelar el borrado de la programación');
        ctx.assert((await schedule.count()) === 1, 'la programación desapareció al cancelar su borrado');
      },
    },
  ],
};

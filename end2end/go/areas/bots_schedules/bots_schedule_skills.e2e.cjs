// end2end/go/areas/bots_schedules/bots_schedule_skills.e2e.cjs
// Go-mode e2e of the skills a schedule attaches (odd/tasks/bots.md, T9a; S4, S5, S10, S14). The schedule editor lists the bot's
// skills as checkboxes: attaching one shows on the card, detaching it shows the empty state, and a cancelled editor attaches
// nothing. The screens are reached from the bot's page, and every step asserts that the document was not reloaded and that
// every swap is a morph. Run it alone with `end2end/go/run_go.sh bots_schedule_skills`.
//
// Inventory (interaction -> element):
//   schedule editor  skill checkbox, saved and shown on the card          -> "programaciones: adjuntar una skill..."
//   schedule editor  skill checkbox, unchecked on edit                    -> "programaciones: adjuntar una skill..."
//   schedule editor  Cancelar with a skill checked                        -> "programaciones: cancelar el editor..."
const path = require('path');
const os = require('os');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, createProvider, createBot, openBot, openBotTab, waitNotice } = helpers;

const TAG = Date.now().toString();
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-sched-skills-e2e-${TAG}`);
const SKILL = `resumen-programa-${TAG}`;
const SCHEDULE = `Programa con skill ${TAG}`;
const CANCELLED = `Programa cancelada ${TAG}`;

const screen = (ctx) => visible(ctx, '[data-bot-schedules]');
const card = (ctx, name) => visible(ctx, '[data-schedule]').filter({ hasText: name });
const editor = (ctx) => visible(ctx, '[data-schedule-editor]');

// setUp creates the provider, a bot with a markdown skill, and opens the bot's schedules tab. The document is marked there.
async function setUp(ctx, label) {
  // Each test makes its own provider and bot: the bots list would hold two bots of one name otherwise.
  const provider = `Proveedor programa ${label} ${TAG}`;
  const bot = `Bot programa ${label} ${TAG}`;
  await createProvider(ctx, { name: provider, secret: `sk-programa-${TAG}` });
  await createBot(ctx, { name: bot, provider, workdir: WORKDIR });
  const botId = await openBot(ctx, bot);
  await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
  await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
  await visible(ctx, '[data-skill-editor]').locator('input[name="name"]').fill(SKILL);
  await visible(ctx, '[data-skill-editor]').locator('input[name="description"]').fill('Resume las notas.');
  await visible(ctx, '[data-skill-editor]').locator('textarea[name="instructions"]').fill('Resume las notas en tres puntos.');
  await visible(ctx, '[data-skill-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Skill guardada.');
  // Back to the bot's page by the sidebar and the list (its tabs live there), then its schedules tab.
  await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, `[data-bot] a[href="/bots/bot/${botId}"]`).click();
  await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
  await openBotTab(ctx, 'Automatizaciones', '[data-bot-schedules]');
  await markDocument(ctx);
}

// fillSchedule fills the schedule editor on the screen. The skill checkboxes are set by the names of the skills.
async function fillSchedule(ctx, values) {
  const form = editor(ctx);
  await form.locator('input[name="name"]').fill(values.name);
  await form.locator('textarea[name="prompt"]').fill('Resume las notas del día.');
  await form.locator('input[name="when"]').fill('cada día a las 9:00');
  await form.locator(`input[name="skills"][value="${SKILL}"]`).setChecked(values.attach);
}

module.exports = {
  name: 'bots_schedule_skills',
  tests: [
    {
      name: 'programaciones: adjuntar una skill desde el editor la muestra en la tarjeta, y quitarla la quita',
      fn: async (ctx) => {
        await setUp(ctx, 'adjuntar');
        await visible(ctx, '[data-bot-schedules]').getByRole('button', { name: 'Nueva programación', exact: true }).click();
        await editor(ctx).waitFor({ timeout: 10000 });
        await fillSchedule(ctx, { name: SCHEDULE, attach: true });
        await checkStep(ctx, 'marcar la skill en el alta');
        await editor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Programación creada.');
        await card(ctx, SCHEDULE).waitFor({ timeout: 10000 });
        ctx.assert((await card(ctx, SCHEDULE).innerText()).includes(SKILL), 'la tarjeta no muestra la skill adjunta');
        await checkStep(ctx, 'la tarjeta muestra la skill');

        await card(ctx, SCHEDULE).getByRole('button', { name: 'Editar', exact: true }).click();
        await editor(ctx).waitFor({ timeout: 10000 });
        ctx.assert(await editor(ctx).locator(`input[name="skills"][value="${SKILL}"]`).isChecked(), 'el editor no marca la skill adjunta');
        await fillSchedule(ctx, { name: SCHEDULE, attach: false });
        await editor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Programación guardada.');
        await checkStep(ctx, 'quitar la skill');
        ctx.assert((await card(ctx, SCHEDULE).innerText()).includes('Sin skills adjuntas.'), 'la tarjeta no dice que quedó sin skills');
      },
    },
    {
      name: 'programaciones: cancelar el editor con una skill marcada no adjunta nada',
      fn: async (ctx) => {
        await setUp(ctx, 'cancelar');
        await visible(ctx, '[data-bot-schedules]').getByRole('button', { name: 'Nueva programación', exact: true }).click();
        await editor(ctx).waitFor({ timeout: 10000 });
        await fillSchedule(ctx, { name: CANCELLED, attach: true });
        await editor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-bot-schedules]').getByRole('button', { name: 'Nueva programación', exact: true }).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar con la skill marcada');
        ctx.assert((await card(ctx, CANCELLED).count()) === 0, 'la programación cancelada se guardó');
      },
    },
  ],
};

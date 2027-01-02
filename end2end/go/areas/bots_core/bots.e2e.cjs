// end2end/go/areas/bots_core/bots.e2e.cjs
// Go-mode e2e of the bots screens (odd/tasks/bots.md, T7b; S1, S2, S4, S10): the model providers, the bot list and
// editor, a bot's detail page, its memory tab and its skills tab. Every check reads what the browser shows, and the
// refusals check that the typed values stay in the form. The suite creates its own provider, bots, memories and skills
// with a per-run tag, so it never depends on other suites. Run it alone with `end2end/go/run_go.sh bots`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const { chooseModel, MODEL_URL } = require('../../_bots_helpers.cjs');

const SHOT_DIR = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';
const TAG = Date.now().toString();
const PROVIDER = `Local ${TAG}`;
const SECRET = `sk-e2e-bots-${TAG}`;
const BOT = `Bot ${TAG}`;
const BOT_EDITED = `Bot ${TAG} editado`;
const SKILL = `resumir-${TAG}`;
// The bot's directory is a folder of the run's temporary directory (never removed by the suite).
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-e2e-${TAG}`);

async function shot(ctx, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const file = path.join(SHOT_DIR, name);
  await ctx.page.screenshot({ path: file });
  console.log(`screenshot: ${file}`);
}

// The visible copy of a screen: the dock keeps the tabs that were open, hidden.
const visible = (ctx, selector) => ctx.page.locator(`${selector}:visible`);

// Opens the providers tab and creates the provider the bots use. The key is typed but never shown again.
async function createProvider(ctx) {
  await ctx.goto('/bots/providers');
  const screen = visible(ctx, '[data-bots-providers]');
  await screen.waitFor({ timeout: 10000 });
  await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
  const form = visible(ctx, '[data-provider-editor]');
  await form.locator('input[name="name"]').fill(PROVIDER);
  await form.locator('select[name="kind"]').selectOption('openai');
  await form.locator('select[name="credential"]').selectOption('api_key');
  // The fake model of end2end/fake_model.cjs: the bot form lists its models from this address.
  await form.locator('input[name="base_url"]').fill(MODEL_URL);
  await form.locator('input[name="secret"]').fill(SECRET);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Proveedor guardado.').first().waitFor({ timeout: 10000 });
}

// Opens the bots list and waits for it.
async function openList(ctx) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
}

// Fills the bot editor (a new one, or the open one of a stored bot). The fields are the ones of S1.
async function fillBot(ctx, values) {
  const editor = visible(ctx, '[data-bot-editor]');
  // htmx binds the attributes of a swapped editor when the swap settles; a provider picked before that asks for no models.
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
  await editor.locator('input[name="name"]').fill(values.name);
  await editor.locator('textarea[name="system_prompt"]').fill(values.prompt);
  await editor.locator('select[name="chat_provider"]').selectOption({ label: PROVIDER });
  await chooseModel(editor, 'chat_model', 'llama3');
  await editor.locator('select[name="effort"]').selectOption('high');
  await editor.locator('input[name="workdir"]').fill(values.workdir);
  await editor.locator('input[name="toolsets"][value="memory"]').check();
  return editor;
}

// Opens the settings tab of a bot from the list: its name opens its page (S5), and the settings tab is the form (S8).
async function openBotFromList(ctx, name) {
  await openList(ctx);
  await visible(ctx, '[data-bot]').filter({ hasText: name }).getByRole('link', { name, exact: true }).click();
  await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
  await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
}

module.exports = {
  name: 'bots',
  tests: [
    {
      name: 'proveedor: se guarda y su clave no vuelve a aparecer en la pantalla',
      fn: async (ctx) => {
        await createProvider(ctx);
        await ctx.page.getByText(PROVIDER, { exact: false }).first().waitFor({ timeout: 10000 });
        ctx.assert(!(await ctx.page.content()).includes(SECRET), 'la clave guardada se muestra en la pantalla');
        ctx.assert((await visible(ctx, '[data-bots-providers]').innerText()).includes('Clave guardada'), 'no indica que hay una clave');
      },
    },
    {
      name: 'lista: crea un bot con sus campos y la lista lo muestra con su modelo y su directorio',
      fn: async (ctx) => {
        await openList(ctx);
        await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
        const editor = await fillBot(ctx, { name: BOT, prompt: 'Responde breve.', workdir: WORKDIR });
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Bot creado.').first().waitFor({ timeout: 10000 });
        const row = visible(ctx, '[data-bot]').filter({ hasText: BOT });
        ctx.assert((await row.count()) === 1, 'el bot creado no aparece en la lista');
        const text = await row.innerText();
        ctx.assert(text.includes(`${PROVIDER} · llama3`), `la lista no muestra proveedor y modelo: ${text}`);
        ctx.assert(text.includes(WORKDIR), 'la lista no muestra el directorio');
        await shot(ctx, 'bots-1-list.png');
      },
    },
    {
      name: 'directorio: una ruta relativa se rechaza, no se guarda y el formulario conserva lo escrito',
      fn: async (ctx) => {
        const typed = `Typed ${TAG}`;
        await openList(ctx);
        await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
        const editor = await fillBot(ctx, { name: typed, prompt: 'Conserva esto.', workdir: 'relative/dir' });
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('the directory must be an absolute path').first().waitFor({ timeout: 10000 });
        const kept = visible(ctx, '[data-bot-editor]');
        ctx.assert((await kept.locator('input[name="name"]').inputValue()) === typed, 'el nombre escrito no se conserva');
        ctx.assert((await kept.locator('input[name="workdir"]').inputValue()) === 'relative/dir', 'la ruta escrita no se conserva');
        ctx.assert((await kept.locator('textarea[name="system_prompt"]').inputValue()) === 'Conserva esto.', 'el prompt no se conserva');
        await openList(ctx);
        ctx.assert((await visible(ctx, '[data-bot]').filter({ hasText: typed }).count()) === 0, 'un bot rechazado se guardó');
      },
    },
    {
      name: 'detalle: abre la página del bot y lo edita con todos sus campos',
      fn: async (ctx) => {
        await openBotFromList(ctx, BOT);
        const detail = visible(ctx, '[data-bot-detail]');
        // The settings tab is the bot form with the stored values (S8): they are read from its fields.
        const form = visible(ctx, '[data-bot-editor]');
        ctx.assert((await form.locator('input[name="workdir"]').inputValue()) === WORKDIR, 'el detalle no muestra el directorio');
        ctx.assert((await form.locator('textarea[name="system_prompt"]').inputValue()) === 'Responde breve.', 'el detalle no muestra el prompt');
        await shot(ctx, 'bots-2-detail.png');

        // The settings tab opens the bot form itself (no Editar step, S8).
        const editor = await fillBot(ctx, { name: BOT_EDITED, prompt: 'Responde breve y con ejemplos.', workdir: WORKDIR });
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Bot guardado.').first().waitFor({ timeout: 10000 });
        const saved = visible(ctx, '[data-bot-editor]');
        ctx.assert((await saved.locator('input[name="name"]').inputValue()) === BOT_EDITED, 'el nombre editado no se muestra');
        ctx.assert((await saved.locator('textarea[name="system_prompt"]').inputValue()) === 'Responde breve y con ejemplos.', 'el prompt editado no se muestra');
      },
    },
    {
      name: 'memoria: añade, edita y borra un recuerdo del bot',
      fn: async (ctx) => {
        await openBotFromList(ctx, BOT_EDITED);
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Conocimiento', exact: true }).click();
        const memory = visible(ctx, '[data-bot-memory]');
        await memory.waitFor({ timeout: 10000 });

        await memory.getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
        await visible(ctx, '[data-memory-editor]').locator('textarea[name="content"]').fill(`Le gusta el té verde ${TAG}.`);
        await visible(ctx, '[data-memory-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Recuerdo guardado.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-memory]').filter({ hasText: 'té verde' }).count()) === 1, 'el recuerdo no aparece en la lista');
        await shot(ctx, 'bots-3-memory.png');

        await visible(ctx, '[data-memory]').getByRole('button', { name: 'Editar', exact: true }).click();
        const editor = visible(ctx, '[data-memory-editor]');
        ctx.assert((await editor.locator('textarea[name="content"]').inputValue()).includes('té verde'), 'el editor no muestra el recuerdo');
        await editor.locator('textarea[name="content"]').fill(`Prefiere el café ${TAG}.`);
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Recuerdo guardado.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-memory]').filter({ hasText: 'Prefiere el café' }).count()) === 1, 'la edición no se guardó');

        await visible(ctx, '[data-memory]').getByRole('button', { name: 'Eliminar', exact: true }).click();
        await ctx.page.getByText('Recuerdo eliminado.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-memory]').count()) === 0, 'el recuerdo sigue en la lista tras borrarlo');
      },
    },
    {
      name: 'skills: crea, edita y borra una skill markdown; su nombre no cambia al editarla',
      fn: async (ctx) => {
        await openBotFromList(ctx, BOT_EDITED);
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Conocimiento', exact: true }).click();
        const skills = visible(ctx, '[data-bot-skills]');
        await skills.waitFor({ timeout: 10000 });

        await skills.getByRole('button', { name: 'Nueva skill', exact: true }).click();
        const form = visible(ctx, '[data-skill-editor]');
        await form.locator('input[name="name"]').fill(SKILL);
        await form.locator('input[name="description"]').fill('Resume las notas');
        await form.locator('textarea[name="instructions"]').fill('Usa viñetas cortas.');
        await form.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Skill guardada.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, `[data-skill="${SKILL}"]`).count()) === 1, 'la skill creada no aparece');
        await shot(ctx, 'bots-4-skills.png');

        await visible(ctx, `[data-skill="${SKILL}"]`).getByRole('button', { name: 'Editar', exact: true }).click();
        const editor = visible(ctx, '[data-skill-editor]');
        const readonly = await editor.locator('input[name="name"]').getAttribute('readonly');
        ctx.assert(readonly !== null, 'el nombre de una skill guardada debe ser de solo lectura');
        await editor.locator('input[name="description"]').fill('Resume las notas del día');
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Skill guardada.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, `[data-skill="${SKILL}"]`).innerText()).includes('Resume las notas del día'), 'la edición no se muestra');

        await visible(ctx, `[data-skill="${SKILL}"]`).getByRole('button', { name: 'Eliminar', exact: true }).click();
        await ctx.page.getByText('Skill eliminada.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, `[data-skill="${SKILL}"]`).count()) === 0, 'la skill sigue en la lista tras borrarla');
      },
    },
    {
      name: 'borrado: eliminar el bot lo quita de la lista',
      fn: async (ctx) => {
        await openBotFromList(ctx, BOT_EDITED);
        await visible(ctx, '[data-bot-detail]').getByRole('button', { name: 'Eliminar', exact: true }).click();
        await ctx.page.getByText('Bot eliminado.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-bot-detail]').innerText()).includes('Volver a los bots'), 'no ofrece volver a la lista');
        await openList(ctx);
        ctx.assert((await visible(ctx, '[data-bot]').filter({ hasText: BOT_EDITED }).count()) === 0, 'el bot borrado sigue en la lista');
      },
    },
  ],
};

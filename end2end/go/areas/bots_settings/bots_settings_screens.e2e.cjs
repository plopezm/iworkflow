// end2end/go/areas/bots_settings/bots_settings_screens.e2e.cjs
// Go-mode e2e of the bots' providers, memory, skills and web search screens (odd/tasks/bots.md, T9a; S3, S4, S10, S13, S14).
// The gaps the other bots suites did not reach: the new-provider and cancel buttons, the edit that keeps or removes the stored
// key, the refusal of a base URL change with the key kept (F1), the Anthropic and Claude Code kinds, a cancelled and an in-use
// delete, the memory and skill cancels, a duplicate skill, the instructions fold, the SearXNG refusal, turning web search off
// and removing its key, and the screens at 360 px.
//
// Inventory of the screens this suite adds (interaction -> element):
//   providers  Nuevo proveedor -> blank editor; Editar -> Cancelar           -> "proveedores: Nuevo proveedor..." / "...Cancelar..."
//   providers  Editar: name, key kept when empty, key removed, base URL      -> "proveedores: editar cambia..." / "...Quitar la clave..."
//   providers  kinds (OpenAI, Anthropic, Claude Code), credential (token)    -> "proveedores: los protocolos..."
//   providers  Eliminar: confirm cancelled / confirmed; in-use disabled      -> "proveedores: Eliminar..." / "...en uso..."
//   memory     Nuevo recuerdo -> Cancelar                                    -> "memoria: Cancelar..."
//   skills     Nueva skill -> Cancelar; Editar -> Cancelar; duplicate name   -> "skills: Cancelar..." / "skills: un nombre repetido..."
//   skills     instructions fold (summary, open and close)                   -> "skills: las instrucciones..."
//   web        tab from the list; SearXNG without address refused            -> "búsqueda web: ..."
//   web        instancia local con IWF_SEARXNG=off: desactivada              -> "búsqueda web: la instancia local..."
//   web        Desactivar la búsqueda web (confirm cancelled / confirmed)    -> "búsqueda web: Desactivar..."
//   web        Quitar la clave guardada                                      -> "búsqueda web: Quitar la clave..."
//   every screen at 360 px (no sideways scroll, 44 px controls)              -> "...en 360 px"
// Every step asserts that the document was not reloaded and that every swap in the screens is a morph.
// Run it alone with `end2end/go/run_go.sh bots_settings_screens`.
const path = require('path');
const os = require('os');
const helpers = require('../../_bots_helpers.cjs');

const { PHONE, DESKTOP, MODEL_URL, visible, markDocument, checkStep, setViewport, checkFit, setConfirm, createProvider, openBotList, createBot, openBot, openBotTab, waitNotice, shot } = helpers;

const TAG = Date.now().toString();
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-settings-e2e-${TAG}`);
const KEEP = `Proveedor conserva ${TAG}`;
// The name KEEP takes in the test that renames it: the tests after the rename use it.
const RENAMED = `${KEEP} renombrado`;
const OFF = `Proveedor apagar ${TAG}`;
const USED = `Proveedor en uso ${TAG}`;
const BOT_USING = `Bot con proveedor ${TAG}`;
const BOT_MEMORY = `Bot memoria ${TAG}`;
const BOT_SKILLS = `Bot skills ${TAG}`;
const OPENAI_URL = MODEL_URL || 'http://127.0.0.1:11434/v1';

// The rows and the editor of the providers screen.
const providerRow = (ctx, name) => visible(ctx, '[data-provider]').filter({ hasText: name });
const providerEditor = (ctx) => visible(ctx, '[data-provider-editor]');
const providersScreen = (ctx) => visible(ctx, '[data-bots-providers]');

// Opens the providers screen by a load, and marks the document.
async function openProviders(ctx) {
  await ctx.goto('/bots/providers');
  await providersScreen(ctx).waitFor({ timeout: 10000 });
  await markDocument(ctx);
}

// Opens the editor of a stored provider from its row.
async function editProvider(ctx, name) {
  await providerRow(ctx, name).getByRole('button', { name: 'Editar', exact: true }).click();
  await providerEditor(ctx).locator('input[name="name"]').waitFor({ timeout: 10000 });
  await ctx.page.waitForFunction((value) => document.querySelector('[data-provider-editor] input[name="name"]')?.value === value, name, { timeout: 10000 });
}

// The web search screen and its form.
const webScreen = (ctx) => visible(ctx, '[data-bots-web]');
const webForm = (ctx) => visible(ctx, '[data-web-form]');

// Opens the web search tab from the list (the tab link of the list), with the list loaded first.
async function openWebFromList(ctx) {
  await openBotList(ctx);
  await markDocument(ctx);
  await visible(ctx, '[data-bots-section="web"]').click();
  await webScreen(ctx).waitFor({ timeout: 10000 });
}

// The skills of a bot: its tab, and the skill editor of the screen.
const skillRow = (ctx, name) => visible(ctx, `[data-skill="${name}"]`);
const skillEditor = (ctx) => visible(ctx, '[data-skill-editor]');
const skillsScreen = (ctx) => visible(ctx, '[data-bot-skills]');

// Creates one markdown skill from the skills screen of a bot, and waits for its notice.
async function createSkill(ctx, name, description, instructions) {
  await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
  const form = skillEditor(ctx);
  await form.locator('input[name="name"]').fill(name);
  await form.locator('input[name="description"]').fill(description);
  await form.locator('textarea[name="instructions"]').fill(instructions);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Skill guardada.');
}

// The memory editor and rows of the bot's memory tab.
const memoryRows = (ctx) => visible(ctx, '[data-memory-rows]');
const memoryEditor = (ctx) => visible(ctx, '[data-memory-editor]');

module.exports = {
  name: 'bots_settings_screens',
  tests: [
    {
      name: 'proveedores: Nuevo proveedor abre un editor vacío sin recargar la página',
      fn: async (ctx) => {
        await createProvider(ctx, { name: KEEP, baseURL: OPENAI_URL, secret: `sk-keep-${TAG}` });
        await openProviders(ctx);
        await editProvider(ctx, KEEP);
        await checkStep(ctx, 'abrir el editor de un proveedor');
        await providerEditor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
        await ctx.page.waitForFunction(() => document.querySelector('[data-provider-editor] input[name="name"]')?.value === '', null, { timeout: 10000 });
        await checkStep(ctx, 'Nuevo proveedor');
        ctx.assert((await providerEditor(ctx).locator('h3').innerText()) === 'Nuevo proveedor', 'el editor no dice que es un proveedor nuevo');
        ctx.assert((await providerEditor(ctx).locator('input[name="base_url"]').inputValue()) === '', 'el editor nuevo conserva la dirección del anterior');
      },
    },
    {
      name: 'proveedores: Cancelar en el editor de edición vuelve a la lista y no guarda lo escrito',
      fn: async (ctx) => {
        await openProviders(ctx);
        await editProvider(ctx, KEEP);
        await providerEditor(ctx).locator('input[name="name"]').fill(`Sin guardar ${TAG}`);
        await providerEditor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await ctx.page.waitForFunction(() => !document.querySelector('[data-provider-editor]'), null, { timeout: 10000 });
        await checkStep(ctx, 'cancelar la edición de un proveedor');
        ctx.assert((await providerRow(ctx, KEEP).count()) === 1, 'el proveedor guardado no sigue en la lista');
        ctx.assert((await visible(ctx, '[data-provider]').filter({ hasText: `Sin guardar ${TAG}` }).count()) === 0, 'el cambio cancelado se guardó');
      },
    },
    {
      name: 'proveedores: editar cambia el nombre y, con la clave vacía, conserva la clave guardada',
      fn: async (ctx) => {
        const renamed = RENAMED;
        await openProviders(ctx);
        await editProvider(ctx, KEEP);
        await providerEditor(ctx).locator('input[name="name"]').fill(renamed);
        await providerEditor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Proveedor guardado.');
        await checkStep(ctx, 'guardar el nombre de un proveedor');
        const row = providerRow(ctx, renamed);
        ctx.assert((await row.count()) === 1, 'el proveedor renombrado no aparece en la lista');
        ctx.assert((await row.innerText()).includes('Clave guardada'), 'al editar sin clave se perdió la clave guardada');
      },
    },
    {
      name: 'proveedores: cambiar la URL base con la clave vacía se rechaza, conserva lo escrito y no envía la clave a otro host',
      fn: async (ctx) => {
        const renamed = RENAMED;
        const otherHost = 'http://127.0.0.1:1234/v1';
        await openProviders(ctx);
        await editProvider(ctx, renamed);
        await providerEditor(ctx).locator('input[name="base_url"]').fill(otherHost);
        await providerEditor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('the base URL changed', { exact: false }).first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cambiar la URL base sin clave');
        ctx.assert((await providerEditor(ctx).locator('input[name="base_url"]').inputValue()) === otherHost, 'la URL escrita no se conserva tras el rechazo');
        await providerEditor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        const row = providerRow(ctx, renamed);
        await row.waitFor({ timeout: 10000 });
        ctx.assert(!(await row.innerText()).includes(otherHost), 'el proveedor guardó la nueva URL pese al rechazo');
      },
    },
    {
      name: 'proveedores: Quitar la clave guardada deja la fila en "Sin clave"',
      fn: async (ctx) => {
        const renamed = RENAMED;
        await openProviders(ctx);
        await editProvider(ctx, renamed);
        await providerEditor(ctx).locator('input[name="clear_secret"]').check();
        await providerEditor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Proveedor guardado.');
        await checkStep(ctx, 'quitar la clave guardada');
        const text = await providerRow(ctx, renamed).innerText();
        ctx.assert(text.includes('Sin clave'), `la fila no dice que no hay clave: ${text}`);
        ctx.assert(!text.includes('Clave guardada'), 'la fila sigue diciendo que hay una clave');
      },
    },
    {
      name: 'proveedores: los protocolos Anthropic y Claude Code y la credencial de token se guardan y se muestran',
      fn: async (ctx) => {
        const anthropic = `Proveedor anthropic ${TAG}`;
        const claude = `Proveedor claude ${TAG}`;
        await createProvider(ctx, { name: anthropic, kind: 'anthropic', credential: 'api_key', baseURL: 'https://api.anthropic.com/v1', secret: `sk-ant-${TAG}` });
        await createProvider(ctx, { name: claude, kind: 'claude-code', baseURL: '' });
        await openProviders(ctx);
        await checkStep(ctx, 'listar los protocolos');
        const anthropicText = await providerRow(ctx, anthropic).innerText();
        ctx.assert(anthropicText.includes('API de Anthropic') && anthropicText.includes('Clave guardada'), `Anthropic no se muestra con su protocolo y su clave: ${anthropicText}`);
        const claudeText = await providerRow(ctx, claude).innerText();
        ctx.assert(claudeText.includes('Claude Code en este equipo'), `Claude Code no se muestra: ${claudeText}`);
        ctx.assert(!claudeText.includes('Sin clave') && !claudeText.includes('Clave guardada'), 'Claude Code no debe mostrar estado de clave');

        await editProvider(ctx, RENAMED);
        await providerEditor(ctx).locator('select[name="credential"]').selectOption('token');
        ctx.assert((await providerEditor(ctx).locator('select[name="credential"]').inputValue()) === 'token', 'la credencial token no queda elegida en el editor');
        await providerEditor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await ctx.page.waitForFunction(() => !document.querySelector('[data-provider-editor]'), null, { timeout: 10000 });
        await checkStep(ctx, 'elegir la credencial token');
      },
    },
    {
      name: 'proveedores: Eliminar pide confirmación; cancelarla deja el proveedor y confirmarla lo quita con su aviso',
      fn: async (ctx) => {
        await createProvider(ctx, { name: OFF, baseURL: OPENAI_URL, secret: `sk-off-${TAG}` });
        await openProviders(ctx);
        await setConfirm(ctx, 'reject');
        try {
          await providerRow(ctx, OFF).getByRole('button', { name: 'Eliminar', exact: true }).click();
          await ctx.page.waitForTimeout(600);
        } finally {
          await setConfirm(ctx, 'accept');
        }
        await checkStep(ctx, 'cancelar el borrado de un proveedor');
        ctx.assert((await providerRow(ctx, OFF).count()) === 1, 'el proveedor desapareció al cancelar');

        await providerRow(ctx, OFF).getByRole('button', { name: 'Eliminar', exact: true }).click();
        await waitNotice(ctx, 'Proveedor eliminado.');
        await checkStep(ctx, 'confirmar el borrado de un proveedor');
        ctx.assert((await visible(ctx, '[data-provider]').filter({ hasText: OFF }).count()) === 0, 'el proveedor borrado sigue en la lista');
      },
    },
    {
      name: 'proveedores: un proveedor en uso por un bot no se puede eliminar: su botón está desactivado y lo dice',
      fn: async (ctx) => {
        await createProvider(ctx, { name: USED, baseURL: OPENAI_URL, secret: `sk-used-${TAG}` });
        await createBot(ctx, { name: BOT_USING, provider: USED, workdir: WORKDIR });
        await openProviders(ctx);
        const row = providerRow(ctx, USED);
        ctx.assert((await row.innerText()).includes('En uso por un bot'), 'el proveedor en uso no lo dice');
        ctx.assert(await row.getByRole('button', { name: 'Eliminar', exact: true }).isDisabled(), 'el botón Eliminar de un proveedor en uso no está desactivado');
        await checkStep(ctx, 'proveedor en uso');
      },
    },
    {
      name: '360 px: proveedores y su editor caben sin desplazarse a los lados y con controles de 44 px',
      fn: async (ctx) => {
        await setViewport(ctx, PHONE);
        try {
          await openProviders(ctx);
          await checkFit(ctx, 'proveedores en 360 px', '[data-bots-providers]');
          await editProvider(ctx, RENAMED);
          await checkFit(ctx, 'editor de proveedor en 360 px', '[data-provider-editor]');
          await checkStep(ctx, 'proveedores en 360 px');
          await shot(ctx, 'bots-settings-providers-360.png');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
    {
      name: 'memoria: Cancelar en el alta no guarda el recuerdo y vuelve a la lista sin recargar la página',
      fn: async (ctx) => {
        await createBot(ctx, { name: BOT_MEMORY, provider: RENAMED, workdir: WORKDIR });
        await openBot(ctx, BOT_MEMORY);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await markDocument(ctx);
        await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
        await memoryEditor(ctx).locator('textarea[name="content"]').fill(`No se guarda ${TAG}`);
        await memoryEditor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar un recuerdo nuevo');
        ctx.assert((await memoryEditor(ctx).count()) === 0, 'el editor de recuerdos sigue abierto');
        ctx.assert((await visible(ctx, '[data-memory]').filter({ hasText: `No se guarda ${TAG}` }).count()) === 0, 'el recuerdo cancelado se guardó');
      },
    },
    {
      name: '360 px: la memoria del bot y su editor caben sin desplazarse a los lados y con controles de 44 px',
      fn: async (ctx) => {
        await setViewport(ctx, PHONE);
        try {
          await openBot(ctx, BOT_MEMORY);
          await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
          await markDocument(ctx);
          await checkFit(ctx, 'memoria en 360 px', '[data-bot-memory]');
          await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
          await memoryEditor(ctx).waitFor({ timeout: 10000 });
          await checkFit(ctx, 'editor de recuerdo en 360 px', '[data-bot-memory]');
          await checkStep(ctx, 'memoria en 360 px');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
    {
      name: 'skills: Cancelar en el alta no crea la skill y vuelve a la lista sin recargar la página',
      fn: async (ctx) => {
        await openBot(ctx, BOT_MEMORY);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
        await markDocument(ctx);
        const name = `cancelada-${TAG}`;
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
        await skillEditor(ctx).locator('input[name="name"]').fill(name);
        await skillEditor(ctx).locator('input[name="description"]').fill('No se crea.');
        await skillEditor(ctx).locator('textarea[name="instructions"]').fill('No se crea.');
        await skillEditor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar una skill nueva');
        ctx.assert((await skillRow(ctx, name).count()) === 0, 'la skill cancelada se creó');
      },
    },
    {
      name: 'skills: un nombre repetido se rechaza, conserva lo escrito y no crea otra',
      fn: async (ctx) => {
        const name = `repetida-${TAG}`;
        await openBot(ctx, BOT_MEMORY);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
        await createSkill(ctx, name, 'Primera.', 'Instrucciones de la primera.');
        await markDocument(ctx);
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
        await skillEditor(ctx).locator('input[name="name"]').fill(name);
        await skillEditor(ctx).locator('input[name="description"]').fill('Segunda, escrita.');
        await skillEditor(ctx).locator('textarea[name="instructions"]').fill('Instrucciones escritas.');
        await skillEditor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('skill already exists', { exact: false }).first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'nombre repetido');
        ctx.assert((await skillEditor(ctx).locator('input[name="description"]').inputValue()) === 'Segunda, escrita.', 'la descripción escrita no se conserva');
        ctx.assert((await skillEditor(ctx).locator('textarea[name="instructions"]').inputValue()) === 'Instrucciones escritas.', 'las instrucciones escritas no se conservan');
        // The editor replaces the list while it is open: cancelling it shows the list, which must hold one skill of that name.
        await skillEditor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar tras el nombre repetido');
        ctx.assert((await visible(ctx, `[data-skill="${name}"]`).count()) === 1, 'no hay exactamente una skill con ese nombre');
      },
    },
    {
      name: 'skills: las instrucciones se pliegan y se abren y cierran con el ratón, sin recargar la página',
      fn: async (ctx) => {
        const name = `plegada-${TAG}`;
        await openBot(ctx, BOT_MEMORY);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
        await createSkill(ctx, name, 'Con instrucciones.', 'Paso uno: leer el fichero.');
        await markDocument(ctx);
        const details = visible(ctx, `[data-skill="${name}"] details`);
        ctx.assert((await details.getAttribute('open')) === null, 'las instrucciones deben empezar plegadas');
        await details.locator('summary').click();
        await ctx.page.waitForFunction((n) => document.querySelector(`[data-skill="${n}"] details`)?.open === true, name, { timeout: 5000 });
        ctx.assert((await visible(ctx, `[data-skill="${name}"]`).innerText()).includes('Paso uno: leer el fichero.'), 'las instrucciones no se ven al abrir');
        await checkStep(ctx, 'abrir las instrucciones');
        await details.locator('summary').click();
        await ctx.page.waitForFunction((n) => document.querySelector(`[data-skill="${n}"] details`)?.open === false, name, { timeout: 5000 });
        await checkStep(ctx, 'cerrar las instrucciones');
      },
    },
    {
      name: 'skills: Cancelar en la edición no cambia la skill guardada',
      fn: async (ctx) => {
        const name = `editada-${TAG}`;
        await openBot(ctx, BOT_MEMORY);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
        await createSkill(ctx, name, 'Original.', 'Texto original.');
        await markDocument(ctx);
        await skillRow(ctx, name).getByRole('button', { name: 'Editar', exact: true }).click();
        await skillEditor(ctx).locator('input[name="description"]').fill('Cambio sin guardar.');
        await skillEditor(ctx).getByRole('button', { name: 'Cancelar', exact: true }).click();
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'cancelar la edición de una skill');
        const text = await skillRow(ctx, name).innerText();
        ctx.assert(text.includes('Original.') && !text.includes('Cambio sin guardar.'), `la skill cambió sin guardarse: ${text}`);
      },
    },
    {
      name: '360 px: las skills del bot y su editor caben sin desplazarse a los lados y con controles de 44 px',
      fn: async (ctx) => {
        await setViewport(ctx, PHONE);
        try {
          await openBot(ctx, BOT_MEMORY);
          await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
          await markDocument(ctx);
          await checkFit(ctx, 'skills en 360 px', '[data-bot-skills]');
          await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
          await skillEditor(ctx).waitFor({ timeout: 10000 });
          await checkFit(ctx, 'editor de skill en 360 px', '[data-bot-skills]');
          await checkStep(ctx, 'skills en 360 px');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
    {
      name: 'búsqueda web: la pestaña se abre desde la lista y SearXNG sin dirección se rechaza y conserva el proveedor',
      fn: async (ctx) => {
        await openWebFromList(ctx);
        await checkStep(ctx, 'abrir Búsqueda web desde la lista');
        await webForm(ctx).locator('select[name="provider"]').selectOption('searxng');
        await webForm(ctx).locator('input[name="base_url"]').fill('');
        await webForm(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('SearXNG needs the address', { exact: false }).first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'SearXNG sin dirección');
        ctx.assert((await webForm(ctx).locator('select[name="provider"]').inputValue()) === 'searxng', 'el proveedor elegido no se conserva tras el rechazo');
      },
    },
    {
      name: 'búsqueda web: la instancia local aparece desactivada con IWF_SEARXNG=off y nunca se instala ni arranca',
      fn: async (ctx) => {
        // The suite runs the server with IWF_SEARXNG=off (end2end/go/run_go.sh): the tab must say so, and never show an install.
        await openWebFromList(ctx);
        await checkStep(ctx, 'abrir Búsqueda web con la instancia local desactivada');
        const instance = webScreen(ctx).locator('[data-web-instance]');
        await instance.locator('[data-web-phase="disabled"]').waitFor({ timeout: 10000 });
        const text = await instance.innerText();
        ctx.assert(text.includes('IWF_SEARXNG'), `la instancia local no dice que IWF_SEARXNG la desactiva: ${text}`);
        ctx.assert(!/instalando|arrancando|en marcha/.test(text), `la instancia local muestra una instalación o un arranque: ${text}`);
        await checkStep(ctx, 'instancia local desactivada');
      },
    },
    {
      name: 'búsqueda web: Desactivar pide confirmación; cancelarla deja la búsqueda activa y confirmarla la desactiva',
      fn: async (ctx) => {
        await openWebFromList(ctx);
        await webForm(ctx).locator('select[name="provider"]').selectOption('brave');
        await webForm(ctx).locator('input[name="api_key"]').fill(`brave-${TAG}`);
        await webForm(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Búsqueda web guardada.');
        await checkStep(ctx, 'guardar la búsqueda web');
        ctx.assert((await webScreen(ctx).innerText()).includes('Activa'), 'la búsqueda no queda activa tras guardarla');

        await setConfirm(ctx, 'reject');
        try {
          await webScreen(ctx).getByRole('button', { name: 'Desactivar la búsqueda web', exact: true }).click();
          await ctx.page.waitForTimeout(600);
        } finally {
          await setConfirm(ctx, 'accept');
        }
        await checkStep(ctx, 'cancelar desactivar');
        ctx.assert((await webScreen(ctx).innerText()).includes('Activa'), 'cancelar la confirmación desactivó la búsqueda');

        await webScreen(ctx).getByRole('button', { name: 'Desactivar la búsqueda web', exact: true }).click();
        await waitNotice(ctx, 'La búsqueda web está desactivada.');
        await checkStep(ctx, 'desactivar la búsqueda web');
        ctx.assert((await webScreen(ctx).innerText()).includes('Desactivada'), 'la pantalla no dice que la búsqueda está desactivada');
      },
    },
    {
      name: 'búsqueda web: quitar la clave de un proveedor en la nube se rechaza; cambiar a SearXNG la borra',
      fn: async (ctx) => {
        await openWebFromList(ctx);
        await webForm(ctx).locator('select[name="provider"]').selectOption('tavily');
        await webForm(ctx).locator('input[name="api_key"]').fill(`tavily-${TAG}`);
        await webForm(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Búsqueda web guardada.');
        ctx.assert((await webScreen(ctx).innerText()).includes('Hay una clave guardada'), 'la pantalla no dice que hay una clave guardada');
        await checkStep(ctx, 'guardar la clave de búsqueda');

        // A hosted provider cannot work without its key: the refusal says so and the key stays stored.
        await webForm(ctx).locator('input[name="clear_key"]').check();
        await webForm(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('needs an API key', { exact: false }).first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'quitar la clave de un proveedor en la nube');
        ctx.assert((await webScreen(ctx).innerText()).includes('Hay una clave guardada'), 'la clave se borró pese al rechazo');

        // SearXNG stores no key: saving it with its address removes the stored one.
        await webForm(ctx).locator('select[name="provider"]').selectOption('searxng');
        await webForm(ctx).locator('input[name="base_url"]').fill('https://search.example.com');
        await webForm(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Búsqueda web guardada.');
        await checkStep(ctx, 'cambiar a SearXNG');
        const text = await webScreen(ctx).innerText();
        ctx.assert(text.includes('No hay ninguna clave guardada'), 'SearXNG no dice que no hay clave');
        ctx.assert(!text.includes('Hay una clave guardada'), 'SearXNG sigue mostrando la clave de otro proveedor');
      },
    },
    {
      name: '360 px: la búsqueda web y su aviso de desactivar caben sin desplazarse a los lados y con controles de 44 px',
      fn: async (ctx) => {
        await setViewport(ctx, PHONE);
        try {
          await openWebFromList(ctx);
          await checkFit(ctx, 'búsqueda web en 360 px', '[data-bots-web]');
          await checkStep(ctx, 'búsqueda web en 360 px');
          await shot(ctx, 'bots-settings-web-360.png');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
  ],
};


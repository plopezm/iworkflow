// end2end/go/areas/bots_chat/bots_app_control_chat.e2e.cjs
// Go-mode e2e of a scripted chat that uses the new control tools (odd/tasks/bot-app-control.md, T10; S1, S2, S8, S9). The fake
// model asks the bot for a schedule (cronjob_manage), a skill (skill_manage) and a write to an MCP server, which waits for the
// user. Then the permissions screen: the request shows its complete arguments, they stay open through the poll, "allow once" runs
// the call one time, and a task start offers no "allow always". The model is the fake of end2end/fake_model.cjs and the MCP server
// is end2end/fake_mcp.cjs: nothing real is called. Run it alone with `end2end/go/run_go.sh bots_app_control_chat`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');
const tasks = require('../../_task_creation_helpers.cjs');

const { visible, delay, markDocument, checkStep, createProvider, createBot, openBot, openBotTab, waitFor, waitNotice } = helpers;

const TAG = Date.now().toString();
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-app-chat-${TAG}`);
const MCP_URL = process.env.IWF_E2E_MCP_URL;
const MCP_CONTROL = process.env.IWF_E2E_MCP_CONTROL_URL;
const TOOLSETS = [
  { value: 'cronjob_manage', on: true },
  { value: 'skill_manage', on: true },
  { value: 'integrations', on: true },
  { value: 'tasks', on: true },
  { value: 'workspaces', on: true },
  { value: 'knowledge', on: true },
  { value: 'memory', on: false },
];

const chatLog = (ctx) => visible(ctx, '[data-chat-log]');
const chatInput = (ctx) => visible(ctx, '[data-chat-input]');
const assistantBubbles = (ctx) => chatLog(ctx).locator('[data-chat-message="assistant"]');
const toolRows = (ctx) => chatLog(ctx).locator('[data-chat-message="tool"]');
const pendingNotice = (ctx) => visible(ctx, '[data-chat-pending]');
// The open requests of one bot, and its decided ones. The screen lists every bot's, so a row is found by the bot's name.
const openRows = (ctx, bot) => visible(ctx, '[data-permissions-open] [data-permission-request]').filter({ hasText: bot });
const decidedRows = (ctx, bot) => visible(ctx, '[data-permissions-decided] [data-permission-decided]').filter({ hasText: bot });

// mcpCalls is how many tool calls the fake MCP server served: a call that waits for approval must not reach it.
async function mcpCalls() {
  const response = await fetch(`${MCP_CONTROL}/_calls`);
  return (await response.json()).calls;
}

// waitIdle waits until the open conversation has no answer in progress.
const waitIdle = (ctx) => visible(ctx, '[data-chat-log][data-running="false"]').waitFor({ timeout: 20000 });

// send types a message and sends it with Enter, then waits for the turn to end (a new answer and no run in progress).
async function send(ctx, text) {
  const answers = await assistantBubbles(ctx).count();
  await chatInput(ctx).fill(text);
  await chatInput(ctx).press('Enter');
  await waitFor(async () => (await assistantBubbles(ctx).count()) > answers, 'la respuesta del turno no llegó', 20000);
  await waitIdle(ctx);
}

// lastToolOutput opens the last tool row of a tool (its output is folded) and returns its text.
async function lastToolOutput(ctx, tool) {
  const row = toolRows(ctx).filter({ hasText: tool }).last();
  await row.locator('summary').click();
  await row.locator('pre').first().waitFor({ timeout: 5000 });
  return row.locator('pre').first().textContent();
}

// setUp creates the provider and the bot, adds the MCP server the bot writes to, and opens the chat with the document marked.
async function setUp(ctx, label) {
  fs.mkdirSync(WORKDIR, { recursive: true });
  const provider = `Proveedor chat app ${label} ${TAG}`;
  await createProvider(ctx, { name: provider, secret: `sk-chat-app-${TAG}` });
  const bot = `Bot chat app ${label} ${TAG}`;
  await createBot(ctx, { name: bot, provider, workdir: WORKDIR, toolsets: TOOLSETS });
  const server = await addMCPServer(ctx, bot, `Servidor ${label} ${TAG}`);
  await openBot(ctx, bot);
  await markDocument(ctx);
  await openBotTab(ctx, 'Chat', '[data-bot-chat]');
  await chatLog(ctx).waitFor({ timeout: 10000 });
  await checkStep(ctx, 'abrir el chat');
  return { bot, server };
}

// addMCPServer adds a remote server to the bot from its MCP tab and returns its id (mcp_...).
async function addMCPServer(ctx, bot, name) {
  await openBot(ctx, bot);
  await openBotTab(ctx, 'Conexiones', '[data-bot-mcp]');
  await visible(ctx, '[data-bot-mcp]').getByRole('button', { name: 'Nuevo servidor', exact: true }).click();
  const form = visible(ctx, '[data-mcp-editor]');
  await form.locator('input[name="name"]').fill(name);
  await form.locator('select[name="kind"]').selectOption('remote');
  await form.locator('input[name="url"]').fill(MCP_URL);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Servidor MCP guardado.');
  const row = visible(ctx, '[data-mcp]').filter({ hasText: name });
  await row.waitFor({ timeout: 10000 });
  return row.getAttribute('data-mcp');
}

// goToPermissions follows the chat's link to the permissions screen (a dock tab, by morph).
async function goToPermissions(ctx) {
  await pendingNotice(ctx).getByRole('link', { name: 'Ver permisos', exact: true }).click();
  await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
}

// openBotPage opens the bot's page by the app's own links (the sidebar, the list, the bot's link), so the document is not reloaded.
// The bot's name opens its chat (S5); the tab row is there on every tab.
async function openBotPage(ctx, bot) {
  await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-bot]').filter({ has: ctx.page.getByRole('link', { name: bot, exact: true }) }).getByRole('link', { name: bot, exact: true }).click();
  await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
}

// backToChat returns to the bot's chat by the app's own links, so the document is not reloaded.
async function backToChat(ctx, bot) {
  await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-bot]').filter({ has: ctx.page.getByRole('link', { name: bot, exact: true }) }).getByRole('link', { name: bot, exact: true }).click();
  await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
  await openBotTab(ctx, 'Chat', '[data-bot-chat]');
  await chatLog(ctx).waitFor({ timeout: 10000 });
}

module.exports = {
  name: 'bots_app_control_chat',
  tests: [
    {
      name: 'chat: el bot programa un run, guarda una skill y su escritura en un MCP espera aprobación; el run y la skill quedan en sus pantallas',
      fn: async (ctx) => {
        const { bot, server } = await setUp(ctx, 'programa');
        await send(ctx, `[app-control] usa ${server}`);
        await checkStep(ctx, 'el turno con las herramientas nuevas');

        const schedule = await lastToolOutput(ctx, 'cronjob_manage');
        ctx.assert(schedule.includes('created schedule'), `cronjob_manage no creó el run: ${schedule}`);
        const skill = await lastToolOutput(ctx, 'skill_manage');
        ctx.assert(!/error|no se pudo|cannot/i.test(skill), `skill_manage falló: ${skill}`);
        const write = await lastToolOutput(ctx, 'integrations');
        ctx.assert(write.includes('the user must allow it first'), `la escritura no quedó pendiente de aprobación: ${write}`);
        ctx.assert((await pendingNotice(ctx).count()) === 1, 'el chat no avisa de la petición pendiente');
        ctx.assert((await mcpCalls()) === 0, 'la escritura pendiente llegó al servidor MCP antes de la aprobación');

        await openBotPage(ctx, bot);
        if ((await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Automatizaciones', exact: true }).count()) === 0) {
          throw new Error(`la página del bot no tiene Automatizaciones; muestra: ${await visible(ctx, '[data-bot-tabs]').innerText()}`);
        }
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Automatizaciones', exact: true }).click();
        await visible(ctx, '[data-bot-schedules]').waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-bot-schedules]').innerText()).includes('Resumen e2e'), 'el run que creó el bot no aparece en Programaciones');
        await checkStep(ctx, 'Programaciones con el run del bot');
        await openBotPage(ctx, bot);
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Conocimiento', exact: true }).click();
        await visible(ctx, '[data-bot-skills]').waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-bot-skills]').innerText()).includes('resumen-e2e'), 'la skill que creó el bot no aparece en Skills');
        await checkStep(ctx, 'Skills con la skill del bot');
      },
    },
    {
      name: 'permisos: la petición muestra sus argumentos completos, el detalle sigue abierto al refrescar y "permitir una vez" ejecuta la llamada una sola vez',
      fn: async (ctx) => {
        const { bot, server } = await setUp(ctx, 'permisos');
        await send(ctx, `[app-control] usa ${server}`);
        await goToPermissions(ctx);
        await checkStep(ctx, 'abrir Permisos desde el chat');
        const row = openRows(ctx, bot);
        await row.first().waitFor({ timeout: 10000 });
        ctx.assert((await row.count()) === 1, `la petición del bot aparece ${await row.count()} veces, debía una`);
        ctx.assert(await row.getByRole('button', { name: 'Permitir siempre', exact: true }).count() === 1, 'una escritura de MCP debe ofrecer permitir siempre');

        // The arguments are a closed block: the reader opens it, and the poll must not close it again.
        const details = row.locator('details');
        await details.locator('summary').click();
        ctx.assert(await details.evaluate((el) => el.open), 'el bloque de argumentos no se abrió');
        await delay(3500);
        ctx.assert((await openRows(ctx, bot).count()) === 1, 'la petición desapareció al refrescar');
        ctx.assert(await openRows(ctx, bot).locator('details').evaluate((el) => el.open), 'el refresco cerró el bloque de argumentos');
        const detail = await row.locator('[data-permission-detail]').textContent();
        ctx.assert(/"text":\s*"hola"/.test(detail), `el bloque no muestra los argumentos completos: ${detail}`);
        await checkStep(ctx, 'el detalle sigue abierto tras refrescar');

        // The approval of one call: the call runs once, when the bot asks for it again, and a second ask needs a new answer.
        await openRows(ctx, bot).getByRole('button', { name: 'Permitir una vez', exact: true }).click();
        await decidedRows(ctx, bot).first().waitFor({ timeout: 10000 });
        ctx.assert((await mcpCalls()) === 0, 'permitir la llamada la ejecutó sin que el bot la repitiera');
        await checkStep(ctx, 'permitir una vez');

        await backToChat(ctx, bot);
        await send(ctx, `[echo] usa ${server}`);
        ctx.assert((await mcpCalls()) === 1, `la llamada permitida una vez no se ejecutó (llamadas: ${await mcpCalls()})`);
        const ran = await lastToolOutput(ctx, 'integrations');
        ctx.assert(ran.includes('hola'), `la llamada permitida no devolvió su resultado: ${ran}`);
        await checkStep(ctx, 'la llamada permitida se ejecuta');

        await send(ctx, `[echo] usa ${server}`);
        await goToPermissions(ctx);
        await openRows(ctx, bot).first().waitFor({ timeout: 10000 });
        ctx.assert((await openRows(ctx, bot).count()) === 1, 'la segunda llamada no volvió a pedir permiso');
        ctx.assert((await mcpCalls()) === 1, 'la segunda llamada se ejecutó sin permiso');
        await checkStep(ctx, 'la segunda llamada pide permiso de nuevo');
      },
    },
    {
      name: 'permisos: iniciar una tarea pide aprobación que vale una vez: no ofrece permitir siempre, y denegarla deja la tarea sin iniciar',
      fn: async (ctx) => {
        // A task to start must exist: it is created in backlog from the board, so starting it is what the bot asks for.
        const ws = await tasks.registerRepo(ctx, 'app-iniciar');
        await tasks.openCreate(ctx, ws);
        const title = `Tarea iniciar ${TAG}`;
        await tasks.fillCreate(ctx, title, 'Revisa el README.', false);
        await tasks.submitCreate(ctx);
        const taskId = await tasks.taskIdByTitle(ctx, title);
        const { bot } = await setUp(ctx, 'iniciar');
        await send(ctx, `[start] ${taskId}`);
        if ((await pendingNotice(ctx).count()) === 0) {
          throw new Error(`el inicio de la tarea no quedó pendiente; la herramienta dijo: ${await lastToolOutput(ctx, 'tasks')}`);
        }
        await goToPermissions(ctx);
        const row = openRows(ctx, bot);
        await row.first().waitFor({ timeout: 10000 });
        ctx.assert((await row.count()) === 1, `la petición de iniciar aparece ${await row.count()} veces, debía una`);
        ctx.assert(await row.getByRole('button', { name: 'Permitir siempre', exact: true }).count() === 0, 'iniciar una tarea ofrece permitir siempre');
        ctx.assert((await row.locator('[data-permission-always-note]').count()) === 1, 'falta la nota de por qué no se ofrece permitir siempre');
        await checkStep(ctx, 'la petición de iniciar en Permisos');

        await row.getByRole('button', { name: 'Denegar', exact: true }).click();
        await decidedRows(ctx, bot).first().waitFor({ timeout: 10000 });
        ctx.assert((await openRows(ctx, bot).count()) === 0, 'la petición denegada sigue abierta');
        await checkStep(ctx, 'denegar iniciar la tarea');
      },
    },
    {
      name: 'programación: una ejecución programada por el bot recibe los toolsets nuevos (cronjob_manage, skill_manage, integraciones, tareas)',
      fn: async (ctx) => {
        const { bot } = await setUp(ctx, 'ejecucion');
        await send(ctx, '[schedule-toolset]');
        await openBotPage(ctx, bot);
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Automatizaciones', exact: true }).click();
        const schedules = visible(ctx, '[data-bot-schedules]');
        await schedules.waitFor({ timeout: 10000 });
        const row = visible(ctx, '[data-schedule]').filter({ hasText: 'Herramientas programadas' });
        await row.waitFor({ timeout: 10000 });
        await row.getByRole('button', { name: 'Ejecutar ya', exact: true }).click();
        await checkStep(ctx, 'ejecutar ya el run programado');
        // The output of a run is folded in its row of the history: the row is read, not only shown.
        const execution = visible(ctx, '[data-execution]').filter({ hasText: 'Herramientas programadas' }).first();
        const output = async () => ((await execution.count()) ? execution.locator('pre').first().textContent().catch(() => '') : '');
        await waitFor(async () => (await output()).includes('Herramientas:'), 'la ejecución programada no mostró su respuesta', 30000).catch(async (error) => {
          throw new Error(`${error.message}; la historia dice: ${(await visible(ctx, '[data-schedule-history]').innerText()).slice(0, 600)}`);
        });
        const answer = await output();
        for (const tool of ['cronjob_manage', 'skill_manage', 'integrations', 'tasks', 'workspaces', 'knowledge']) {
          ctx.assert(answer.includes(tool), `la ejecución programada no recibió la herramienta ${tool}: ${answer}`);
        }
        await checkStep(ctx, 'la respuesta de la ejecución programada');
      },
    },
  ],
};

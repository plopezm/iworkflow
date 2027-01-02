// end2end/go/areas/bots_login_tools/bots_app_control_mcp.e2e.cjs
// Go-mode e2e of the MCP servers tab of a bot (odd/tasks/bot-app-control.md, T10; S11, S8). The user adds a remote server (its URL)
// and a local command (confirmed), tests the connection and sees the tools with their access, marks the read ones, edits and
// removes a server, and sees why an unreachable one fails. Every step goes through the screens and must not reload the document.
// The servers are the fake MCP server of end2end/fake_mcp.cjs: over HTTP (IWF_E2E_MCP_URL) and as a local command (--stdio).
// Run it alone with `end2end/go/run_go.sh bots_app_control_mcp`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, delay, markDocument, checkStep, createProvider, createBot, openBot, openBotTab, setConfirm, waitNotice } = helpers;

const TAG = Date.now().toString();
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-app-mcp-${TAG}`);
const MCP_URL = process.env.IWF_E2E_MCP_URL;
// The same server under another host name: a different address, so changing the URL to it changes the server the bot reaches.
const MCP_URL_OTHER_HOST = (() => {
  const url = new URL(MCP_URL);
  url.hostname = 'localhost';
  return url.toString();
})();
// The fake MCP server as a local command: this process's node runs the script, and the script speaks on stdio.
const LOCAL_COMMAND = process.execPath;
const LOCAL_ARGS = [path.resolve(__dirname, '..', '..', '..', 'fake_mcp.cjs'), '--stdio'];

// setUp creates a provider and a bot with the given toolsets. Each test has its own bot, so no test depends on another.
async function setUp(ctx, label, toolsets = [{ value: 'integrations', on: true }]) {
  // The bot's directory must exist when the bot is saved: a local server runs in it.
  fs.mkdirSync(WORKDIR, { recursive: true });
  const provider = `Proveedor MCP ${label} ${TAG}`;
  await createProvider(ctx, { name: provider, secret: `sk-mcp-${TAG}` });
  const name = `Bot MCP ${label} ${TAG}`;
  await createBot(ctx, { name, provider, workdir: WORKDIR, toolsets });
  return name;
}

// openMCP opens the bot's MCP servers tab from its page, after the document is marked.
async function openMCP(ctx, name) {
  await openBot(ctx, name);
  await markDocument(ctx);
  await openBotTab(ctx, 'Conexiones', '[data-bot-mcp]');
  await checkStep(ctx, 'abrir la pestaña Servidores MCP');
}

// mcpHost is the visible tab of the bot. The rows and the editor are inside it.
const mcpHost = (ctx) => visible(ctx, '[data-bot-mcp]');

// rowOf is the row of one server, found by its name (each name carries the run's tag).
const rowOf = (ctx, name) => visible(ctx, '[data-mcp]').filter({ hasText: name });

// newServer opens the editor of a new server from the tab.
async function newServer(ctx) {
  await mcpHost(ctx).getByRole('button', { name: 'Nuevo servidor', exact: true }).click();
  await visible(ctx, '[data-mcp-editor]').waitFor({ timeout: 10000 });
  await checkStep(ctx, 'abrir el editor de un servidor nuevo');
}

// editServer opens the editor of a stored server from its row.
async function editServer(ctx, name) {
  await rowOf(ctx, name).getByRole('button', { name: 'Editar', exact: true }).click();
  await visible(ctx, '[data-mcp-editor]').waitFor({ timeout: 10000 });
  await checkStep(ctx, 'abrir el editor de un servidor guardado');
}

// fillServer types the fields given. A field that is not given keeps what the editor shows.
async function fillServer(ctx, values) {
  const form = visible(ctx, '[data-mcp-editor]');
  if (values.name !== undefined) await form.locator('input[name="name"]').fill(values.name);
  if (values.kind !== undefined) await form.locator('select[name="kind"]').selectOption(values.kind);
  if (values.url !== undefined) await form.locator('input[name="url"]').fill(values.url);
  if (values.command !== undefined) await form.locator('input[name="command"]').fill(values.command);
  if (values.args !== undefined) await form.locator('textarea[name="args"]').fill(values.args);
  if (values.confirm !== undefined) await form.locator('input[name="confirm_local"]').setChecked(values.confirm);
  return form;
}

// saveServer sends the editor and waits for the answer: the notice, or the editor kept open with its failure.
async function saveServer(ctx) {
  await visible(ctx, '[data-mcp-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
}

// createRemote adds a remote server from the tab and returns its row's id.
async function createRemote(ctx, name, url = MCP_URL) {
  await newServer(ctx);
  await fillServer(ctx, { name, kind: 'remote', url });
  await saveServer(ctx);
  await waitNotice(ctx, 'Servidor MCP guardado.');
  await rowOf(ctx, name).waitFor({ timeout: 10000 });
  await checkStep(ctx, `guardar el servidor ${name}`);
  return rowOf(ctx, name).getAttribute('data-mcp');
}

// testServer runs the test of a server's row and waits for its tools (or its failure).
async function testServer(ctx, name) {
  await rowOf(ctx, name).getByRole('button', { name: 'Probar conexión', exact: true }).click();
  await visible(ctx, '[data-mcp-tools]').waitFor({ timeout: 10000 });
  await checkStep(ctx, `probar el servidor ${name}`);
}

// toolsText is the visible text of the test panel of the tab.
async function toolsText(ctx) {
  return visible(ctx, '[data-mcp-tools]').innerText();
}

module.exports = {
  name: 'bots_app_control_mcp',
  tests: [
    {
      name: 'MCP: un servidor remoto se añade, su prueba de conexión lista sus herramientas con su acceso',
      fn: async (ctx) => {
        const bot = await setUp(ctx, 'remoto');
        await openMCP(ctx, bot);
        const name = `Remoto ${TAG}`;
        const id = await createRemote(ctx, name);
        ctx.assert(id && id.startsWith('mcp_'), `el servidor guardado no tiene un id mcp_: "${id}"`);
        await testServer(ctx, name);
        const text = await toolsText(ctx);
        ctx.assert(text.includes('lookup') && text.includes('echo'), `la prueba no lista las herramientas del servidor: ${text}`);
        ctx.assert(text.split('escritura').length - 1 >= 2, `sin marcas de lectura, cada herramienta debe figurar como escritura: ${text}`);
      },
    },
    {
      name: 'MCP: marcar una herramienta como lectura se guarda, y la fila la muestra como una que se ejecuta sin preguntar',
      fn: async (ctx) => {
        const bot = await setUp(ctx, 'lectura');
        await openMCP(ctx, bot);
        const name = `Lectura ${TAG}`;
        await createRemote(ctx, name);
        await testServer(ctx, name);
        await visible(ctx, '[data-mcp-reads]').locator('label').filter({ hasText: 'lookup' }).locator('input[name="read_tool"]').check();
        await visible(ctx, '[data-mcp-reads]').getByRole('button', { name: 'Guardar marcas de lectura', exact: true }).click();
        await waitNotice(ctx, 'Marcas de lectura guardadas.');
        await checkStep(ctx, 'guardar la marca de lectura');
        const row = rowOf(ctx, name);
        await row.waitFor({ timeout: 10000 });
        ctx.assert((await row.innerText()).includes('Herramientas de lectura (se ejecutan sin preguntar): lookup'), 'la fila no muestra lookup como lectura');
        ctx.assert(await visible(ctx, '[data-mcp-reads]').locator('label').filter({ hasText: 'lookup' }).locator('input[name="read_tool"]').isChecked(), 'la marca de lookup no quedó en la prueba');
      },
    },
    {
      name: 'MCP: editar cambia el nombre y conserva las marcas; cambiar la URL a otro servidor quita las marcas de lectura',
      fn: async (ctx) => {
        const bot = await setUp(ctx, 'editar');
        await openMCP(ctx, bot);
        const name = `Editar ${TAG}`;
        await createRemote(ctx, name);
        await testServer(ctx, name);
        await visible(ctx, '[data-mcp-reads]').locator('label').filter({ hasText: 'lookup' }).locator('input[name="read_tool"]').check();
        await visible(ctx, '[data-mcp-reads]').getByRole('button', { name: 'Guardar marcas de lectura', exact: true }).click();
        await waitNotice(ctx, 'Marcas de lectura guardadas.');

        await editServer(ctx, name);
        await fillServer(ctx, { name: `${name} nuevo` });
        await saveServer(ctx);
        await waitNotice(ctx, 'Servidor MCP guardado.');
        await checkStep(ctx, 'editar solo el nombre');
        let row = rowOf(ctx, `${name} nuevo`);
        await row.waitFor({ timeout: 10000 });
        ctx.assert((await row.innerText()).includes('Herramientas de lectura (se ejecutan sin preguntar): lookup'), 'editar el nombre quitó la marca de lectura');

        await editServer(ctx, `${name} nuevo`);
        await fillServer(ctx, { url: MCP_URL_OTHER_HOST });
        await saveServer(ctx);
        await waitNotice(ctx, 'Servidor MCP guardado.');
        await checkStep(ctx, 'cambiar la URL');
        row = rowOf(ctx, `${name} nuevo`);
        await row.waitFor({ timeout: 10000 });
        const text = await row.innerText();
        ctx.assert(text.includes('Ninguna herramienta está marcada como lectura'), `cambiar la URL dejó marcas de lectura que ya no corresponden: ${text}`);
        ctx.assert(!text.includes('lookup') || !text.includes('Herramientas de lectura'), 'la marca de lookup sobrevivió al cambio de URL');
      },
    },
    {
      name: 'MCP: un comando local no se guarda sin confirmarlo; confirmado se guarda, muestra el comando y prueba su conexión',
      fn: async (ctx) => {
        const bot = await setUp(ctx, 'local');
        await openMCP(ctx, bot);
        const name = `Local ${TAG}`;
        await newServer(ctx);
        await fillServer(ctx, { name, kind: 'local', command: LOCAL_COMMAND, args: LOCAL_ARGS.join('\n'), confirm: false });
        await saveServer(ctx);
        await visible(ctx, '[data-mcp-editor]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'guardar sin confirmar el comando');
        // The refusal is the answer of the save: wait for it before counting rows, or the count could pass before the save answers.
        await mcpHost(ctx).getByText('confirm it to save the server').first().waitFor({ timeout: 10000 });
        ctx.assert((await rowOf(ctx, name).count()) === 0, 'un comando local se guardó sin confirmarlo');

        await fillServer(ctx, { confirm: true });
        await saveServer(ctx);
        await waitNotice(ctx, 'Servidor MCP guardado.');
        await rowOf(ctx, name).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'guardar el comando confirmado');
        const row = rowOf(ctx, name);
        const text = await row.innerText();
        ctx.assert(text.includes('Comando guardado:') && text.includes(LOCAL_COMMAND), `la fila no muestra el comando completo: ${text}`);
        await testServer(ctx, name);
        const panel = await toolsText(ctx);
        ctx.assert(panel.includes('lookup'), `la prueba del comando local no lista sus herramientas: ${panel}`);
      },
    },
    {
      name: 'MCP: quitar pide confirmación; cancelarla conserva el servidor y confirmarla lo quita',
      fn: async (ctx) => {
        const bot = await setUp(ctx, 'quitar');
        await openMCP(ctx, bot);
        const name = `Quitar ${TAG}`;
        await createRemote(ctx, name);

        await setConfirm(ctx, 'reject');
        await rowOf(ctx, name).getByRole('button', { name: 'Eliminar', exact: true }).click();
        await delay(600);
        ctx.assert((await rowOf(ctx, name).count()) === 1, 'cancelar la confirmación quitó el servidor');
        await checkStep(ctx, 'cancelar quitar el servidor');

        await setConfirm(ctx, 'accept');
        await rowOf(ctx, name).getByRole('button', { name: 'Eliminar', exact: true }).click();
        await waitNotice(ctx, 'Servidor MCP eliminado.');
        await visible(ctx, '[data-mcp]').filter({ hasText: name }).waitFor({ state: 'detached', timeout: 10000 });
        await checkStep(ctx, 'quitar el servidor');
      },
    },
    {
      name: 'MCP: un servidor que no responde muestra su causa al probarlo, sin recargar la página',
      fn: async (ctx) => {
        const bot = await setUp(ctx, 'caido');
        await openMCP(ctx, bot);
        const name = `Caido ${TAG}`;
        // Port 1 has no listener: the connection is refused at once.
        await createRemote(ctx, name, 'http://127.0.0.1:1/mcp');
        await testServer(ctx, name);
        const text = await toolsText(ctx);
        ctx.assert(text.includes('No se pudo conectar con el servidor:'), `la prueba de un servidor caído no muestra la causa: ${text}`);
      },
    },
    {
      name: 'MCP: un bot sin el toolset Integraciones lo avisa en su pestaña',
      fn: async (ctx) => {
        const bot = await setUp(ctx, 'sin-integraciones', [{ value: 'memory', on: true }]);
        await openMCP(ctx, bot);
        const text = await mcpHost(ctx).innerText();
        ctx.assert(text.includes('El toolset Integraciones está desactivado en este bot'), `falta el aviso de integraciones desactivadas: ${text}`);
      },
    },
  ],
};

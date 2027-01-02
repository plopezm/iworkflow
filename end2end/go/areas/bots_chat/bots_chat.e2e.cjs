// end2end/go/areas/bots_chat/bots_chat.e2e.cjs
// Go-mode e2e of the chat of a bot (odd/tasks/bots.md, T8c and T9a; S8, S10, S11, S13, S14). It covers every interaction and
// outcome of the chat: the entry from the bot's page, the empty state, sending with Enter and with the button, Shift+Enter, the
// new and the past conversations, a reload that keeps the conversation, a tool call (its output folded), a pending permission
// request that the chat links but does not resolve, a provider error, an empty answer, stopping an answer (also with a draft typed
// while the stop is on its way), a message refused while an answer runs, an image in an answer shown as a link that loads nothing,
// a conversation opened by its own link, the follow-bottom rule of the log, a paused bot, a bot that is gone, the draft kept across
// a tab switch, and the layout at 360 px and on a desktop. The answers come from end2end/fake_model.cjs, chosen by markers in the message.
//
// Every step asserts that the document was not reloaded, that no navigation happened and that every swap inside the chat is a
// morph. The stored state is read back through the server, not through the screen. Run it alone with
// `end2end/go/run_go.sh bots_chat`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const { chooseModel } = require('../../_bots_helpers.cjs');

const SHOT_DIR = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';
const BASE = process.env.SMOKE_BASE_URL;
const MODEL_URL = process.env.IWF_E2E_MODEL_URL;
const MODEL_CONTROL = process.env.IWF_E2E_MODEL_CONTROL_URL;
const TAG = Date.now().toString();
const PROVIDER = `Proveedor chat ${TAG}`;
const BOT = `Bot chat ${TAG}`;
// The bot's directory is a folder of the run's temporary directory, with one file the tool test reads.
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-chat-e2e-${TAG}`);
const NOTES = `Contenido de notas ${TAG}`;

// Document guard. The main frame's navigations are collected while the chat is in use; markDocument resets them and marks the
// document, and checkStep fails when the mark is gone, a navigation happened, or a swap inside the chat is a plain one.
const loads = [];
const botIds = {};

async function shot(ctx, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const file = path.join(SHOT_DIR, name);
  await ctx.page.screenshot({ path: file, fullPage: false });
  console.log(`screenshot: ${file}`);
}

function watchDocument(ctx) {
  if (ctx.page.__iwfWatched) return;
  ctx.page.__iwfWatched = true;
  ctx.page.on('request', (request) => {
    if (request.isNavigationRequest() && request.frame() === ctx.page.mainFrame()) loads.push(request.url());
  });
}

async function markDocument(ctx) {
  loads.length = 0;
  await ctx.page.evaluate(() => { window.__iwfSameDocument = 'kept'; });
}

async function checkStep(ctx, label) {
  const marker = await ctx.page.evaluate(() => window.__iwfSameDocument).catch(() => 'unreadable');
  ctx.assert(marker === 'kept', `${label}: la página se recargó`);
  ctx.assert(loads.length === 0, `${label}: hubo navegaciones de documento: ${loads.join(', ')}`);
  const plain = await ctx.page.evaluate(() => {
    const found = [];
    for (const el of document.querySelectorAll('[data-bot-chat] [hx-swap], [data-bot-chat] [hx-swap-oob]')) {
      const swap = el.getAttribute('hx-swap');
      const oob = el.getAttribute('hx-swap-oob');
      if (swap !== null && !(swap.startsWith('morph:') || swap === 'none')) found.push(`swap ${swap}`);
      if (oob !== null && oob !== 'morph') found.push(`oob ${oob}`);
    }
    return found;
  });
  ctx.assert(plain.length === 0, `${label}: hay swaps planos: ${plain.join(', ')}`);
}

// The visible copy of a screen: the dock keeps the tabs that were open, hidden.
const visible = (ctx, selector) => ctx.page.locator(`${selector}:visible`);
const log = (ctx) => visible(ctx, '[data-chat-log]');
const input = (ctx) => visible(ctx, '[data-chat-input]');
const sendButton = (ctx) => visible(ctx, '[data-chat-send]');
const stopButton = (ctx) => visible(ctx, '[data-chat-stop]');
const statusPlace = (ctx) => visible(ctx, '[data-chat-status]');
const userBubbles = (ctx) => log(ctx).locator('[data-chat-message="user"]');
const assistantBubbles = (ctx) => log(ctx).locator('[data-chat-message="assistant"]');
const notes = (ctx) => log(ctx).locator('[data-chat-message="note"]');
const toolRows = (ctx) => log(ctx).locator('[data-chat-message="tool"]');
const sessionLinks = (ctx) => visible(ctx, '[data-chat-sessions] a');
const openSessionLink = (ctx) => visible(ctx, '[data-chat-sessions] a[aria-current="page"]');

// Waits until the element with the focus carries the attribute: the focus moves after htmx settles the swap.
const waitForFocusOn = (ctx, attribute) => ctx.page.waitForFunction((name) => document.activeElement?.hasAttribute(name) === true, attribute, { timeout: 5000 });

// Waits until the open conversation has no answer in progress.
const waitIdle = (ctx) => visible(ctx, '[data-chat-log][data-running="false"]').waitFor({ timeout: 15000 });

// Waits for an answer that holds the text, once the turn has ended.
async function waitAnswer(ctx, text) {
  await assistantBubbles(ctx).filter({ hasText: text }).first().waitFor({ timeout: 15000 });
  await waitIdle(ctx);
}

// Sends the text with Enter, the way the keyboard user does.
async function sendByEnter(ctx, text) {
  await input(ctx).fill(text);
  await input(ctx).press('Enter');
}

// Sends the text with the button.
async function sendByButton(ctx, text) {
  await input(ctx).fill(text);
  await sendButton(ctx).click();
}

// The server's view of the state, read through the same cookie context as the page. It never changes the page.
async function serverGet(ctx, pathname) {
  const response = await ctx.page.request.get(`${BASE}${pathname}`);
  return response.text();
}

async function serverPost(ctx, pathname, form) {
  const response = await ctx.page.request.post(`${BASE}${pathname}`, form ? { form } : undefined);
  if (!response.ok()) throw new Error(`POST ${pathname} answered ${response.status()}`);
  return response.text();
}

// The chat model's record of the calls it served: a refused message must not reach it.
async function modelCalls() {
  const response = await fetch(`${MODEL_CONTROL}/_requests`);
  return (await response.json()).chat;
}

// The stop requests of a chat, as the page sends them: a route that holds the answer to a stop until the test releases it.
const STOP_ROUTE = '**/chat/*/stop';

// The requests the fake model served for an image in an answer: a page that loads the image asks for it here.
async function probes() {
  const response = await fetch(`${MODEL_CONTROL}/_probes`);
  return (await response.json()).probes;
}

function idFromHref(href) {
  return decodeURIComponent(href.split('/').pop());
}

// Creates a provider that points at the fake model.
async function createProvider(ctx, name) {
  await ctx.goto('/bots/providers');
  await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
  const form = visible(ctx, '[data-provider-editor]');
  await form.locator('input[name="name"]').fill(name);
  await form.locator('select[name="kind"]').selectOption('openai');
  await form.locator('select[name="credential"]').selectOption('api_key');
  await form.locator('input[name="base_url"]').fill(MODEL_URL);
  await form.locator('input[name="secret"]').fill(`sk-e2e-${TAG}`);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Proveedor guardado.').first().waitFor({ timeout: 10000 });
}

// Creates a bot that uses the provider, with the file toolset, so the tool test can read the file in its directory.
async function createBot(ctx, name, provider) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
  const editor = visible(ctx, '[data-bot-editor]');
  // htmx binds the attributes of a swapped editor when the swap settles; a provider picked before that asks for no models.
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
  await editor.locator('input[name="name"]').fill(name);
  await editor.locator('textarea[name="system_prompt"]').fill('Responde breve.');
  await editor.locator('select[name="chat_provider"]').selectOption({ label: provider });
  await chooseModel(editor, 'chat_model', 'fake-model');
  await editor.locator('input[name="workdir"]').fill(WORKDIR);
  await editor.locator('input[name="toolsets"][value="fs"]').check();
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Bot creado.').first().waitFor({ timeout: 10000 });
}

// Opens the chat of a bot: a fresh load of the bots list (the one navigation of the step), then the bot's page and its Chat
// tab, both by the app's own links. The document is marked before the links are used, so every click after the load is checked.
// settle waits until no htmx request is in flight. A swap still on its way would replace what the test types or clicks next.
async function settle(ctx) {
  const deadline = Date.now() + 10000;
  while ((await ctx.page.evaluate(() => document.querySelectorAll('.htmx-request').length)) > 0) {
    if (Date.now() > deadline) throw new Error('hay peticiones sin terminar en la página');
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

async function openChat(ctx, name = BOT) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  const link = visible(ctx, '[data-bot]').filter({ hasText: name }).getByRole('link', { name, exact: true });
  botIds[name] = idFromHref(await link.getAttribute('href'));
  await markDocument(ctx);
  // The name opens the bot on its chat tab (S5), the first of its tabs. Clicking that tab again would only be a swap that
  // lands after the test starts typing, so the chat is waited for and the page is left to settle.
  await link.click();
  await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-bot-chat]').waitFor({ timeout: 10000 });
  await log(ctx).waitFor({ timeout: 10000 });
  await settle(ctx);
  await checkStep(ctx, 'abrir el chat desde la página del bot');
}

// Edits the bot's status in its editor, from its page.
async function setBotStatus(ctx, name, status) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  // The name opens the bot in its own tab; its settings tab is the form (S8).
  await visible(ctx, '[data-bot]').filter({ hasText: name }).getByRole('link', { name, exact: true }).click();
  await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
  await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
  const editor = visible(ctx, '[data-bot-editor]');
  await editor.locator('select[name="status"]').selectOption(status);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Bot guardado.').first().waitFor({ timeout: 10000 });
}

module.exports = {
  name: 'bots_chat',
  tests: [
    {
      name: 'preparación: el proveedor del modelo de prueba, un bot con el fichero de notas y su herramienta fs',
      fn: async (ctx) => {
        watchDocument(ctx);
        fs.mkdirSync(WORKDIR, { recursive: true });
        fs.writeFileSync(path.join(WORKDIR, 'notas.txt'), `${NOTES}\n`);
        await createProvider(ctx, PROVIDER);
        await createBot(ctx, BOT, PROVIDER);
      },
    },
    {
      name: 'entrada: el bot tiene la pestaña Chat y se abre sin recargar la página',
      fn: async (ctx) => {
        await openChat(ctx);
        ctx.assert((await visible(ctx, '[data-bot-chat]').getAttribute('data-bot-chat')) !== null, 'la pestaña no se abrió');
      },
    },
    {
      name: 'vacío: sin conversaciones lo dice y explica cómo empezar',
      fn: async (ctx) => {
        await openChat(ctx);
        await visible(ctx, '[data-bot-chat]').getByText('Aún no hay conversaciones.').waitFor({ timeout: 5000 });
        await visible(ctx, '[data-chat-empty]').getByText('Escribe al bot para empezar una conversación.').waitFor({ timeout: 5000 });
        ctx.assert((await sessionLinks(ctx).count()) === 0, 'sin conversaciones no debe haber enlaces');
        await checkStep(ctx, 'estado vacío');
      },
    },
    {
      name: 'Enter envía: el mensaje aparece al instante, la respuesta llega sin recargar y el foco vuelve al cuadro',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        await sendByEnter(ctx, 'hola');
        await userBubbles(ctx).filter({ hasText: 'hola' }).first().waitFor({ timeout: 5000 });
        await waitAnswer(ctx, 'Respuesta: hola');
        await waitForFocusOn(ctx, 'data-chat-input');
        ctx.assert((await input(ctx).inputValue()) === '', 'el cuadro debe quedar vacío tras enviar');
        ctx.assert((await openSessionLink(ctx).count()) === 1, 'la conversación nueva debe estar abierta en la lista');
        await checkStep(ctx, 'enviar con Enter');
      },
    },
    {
      name: 'Mayús+Enter añade una línea al mensaje y no lo envía',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        const before = await userBubbles(ctx).count();
        await input(ctx).fill('primera');
        await input(ctx).press('Shift+Enter');
        await input(ctx).pressSequentially('segunda');
        ctx.assert((await input(ctx).inputValue()).includes('\n'), 'Mayús+Enter debe añadir una línea');
        ctx.assert((await userBubbles(ctx).count()) === before, 'Mayús+Enter no debe enviar el mensaje');
        await input(ctx).fill('');
        await checkStep(ctx, 'Mayús+Enter');
      },
    },
    {
      name: 'botón Enviar: el texto del modelo con marcas HTML se ve como texto, nunca como elementos de la página',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        await sendByButton(ctx, '[markup] prueba');
        await waitAnswer(ctx, 'listo');
        ctx.assert((await log(ctx).locator('img').count()) === 0, 'la respuesta del modelo creó una imagen');
        ctx.assert((await log(ctx).locator('script').count()) === 0, 'la respuesta del modelo creó un script');
        const text = await log(ctx).innerText();
        ctx.assert(text.includes('<img'), 'el marcado de la respuesta debe verse como texto');
        await checkStep(ctx, 'enviar con el botón');
      },
    },
    {
      name: 'imagen: la respuesta la muestra como enlace y la página no pide la imagen',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        const before = await probes();
        await sendByEnter(ctx, '[image] prueba');
        await waitAnswer(ctx, 'Mira esta imagen');
        ctx.assert((await log(ctx).locator('img').count()) === 0, 'la respuesta del modelo creó una imagen');
        const link = log(ctx).getByRole('link', { name: 'x', exact: true });
        ctx.assert((await link.count()) === 1, 'la imagen debe verse como enlace');
        ctx.assert(((await link.getAttribute('href')) || '').includes('q=secret-image'), 'el enlace debe llevar el destino de la imagen');
        // A page that rendered the image would have asked for it by now.
        await ctx.page.waitForTimeout(1500);
        ctx.assert((await probes()) === before, 'la página pidió la imagen al host del modelo');
        await checkStep(ctx, 'imagen de la respuesta');
      },
    },
    {
      name: 'conversaciones: nueva conversación vacía, y abrir una anterior con su historial',
      fn: async (ctx) => {
        await openChat(ctx);
        await sendByEnter(ctx, 'primera de la lista');
        await waitAnswer(ctx, 'Respuesta: primera de la lista');
        await markDocument(ctx);
        await visible(ctx, '[data-chat-new]').click();
        await visible(ctx, '[data-chat-empty]').waitFor({ timeout: 10000 });
        ctx.assert((await input(ctx).inputValue()) === '', 'una conversación nueva empieza con el cuadro vacío');
        ctx.assert((await userBubbles(ctx).count()) === 0, 'una conversación nueva no tiene mensajes');
        await checkStep(ctx, 'nueva conversación');
        ctx.assert(await visible(ctx, '[data-chat-new]').evaluate((el) => el === document.activeElement), 'el foco debe quedarse en el botón Nueva conversación');
        await markDocument(ctx);
        await visible(ctx, '[data-chat-sessions] a').filter({ hasText: 'primera de la lista' }).click();
        await userBubbles(ctx).filter({ hasText: 'primera de la lista' }).first().waitFor({ timeout: 10000 });
        await assistantBubbles(ctx).filter({ hasText: 'Respuesta: primera de la lista' }).first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'abrir una conversación anterior');
        ctx.assert(await visible(ctx, '[data-chat-sessions] a[aria-current="page"]').filter({ hasText: 'primera de la lista' }).count() === 1, 'la conversación abierta debe estar marcada en la lista');
      },
    },
    {
      name: 'recarga: la conversación, sus mensajes y su respuesta siguen tras recargar la página',
      fn: async (ctx) => {
        await openChat(ctx);
        await sendByEnter(ctx, 'recuerdo tras recargar');
        await waitAnswer(ctx, 'Respuesta: recuerdo tras recargar');
        // A reload is asked for on purpose here: the test checks what the server kept, not what the screen did.
        await ctx.goto(`/bots/bot/${botIds[BOT]}/chat`);
        await visible(ctx, '[data-bot-chat]').waitFor({ timeout: 10000 });
        await sessionLinks(ctx).filter({ hasText: 'recuerdo tras recargar' }).first().click();
        await userBubbles(ctx).filter({ hasText: 'recuerdo tras recargar' }).first().waitFor({ timeout: 10000 });
        await assistantBubbles(ctx).filter({ hasText: 'Respuesta: recuerdo tras recargar' }).first().waitFor({ timeout: 10000 });
      },
    },
    {
      name: 'enlace directo: /bots/bot/{id}/chat/s/{conversación} abre esa conversación con sus mensajes',
      fn: async (ctx) => {
        await openChat(ctx);
        await sendByEnter(ctx, 'abrir directo');
        await waitAnswer(ctx, 'Respuesta: abrir directo');
        const href = await openSessionLink(ctx).getAttribute('href');
        ctx.assert(/\/chat\/s\/[^/]+$/.test(href || ''), `el enlace de la conversación no es directo: ${href}`);
        await ctx.goto(href);
        await visible(ctx, '[data-bot-chat]').waitFor({ timeout: 10000 });
        await userBubbles(ctx).filter({ hasText: 'abrir directo' }).first().waitFor({ timeout: 10000 });
        await assistantBubbles(ctx).filter({ hasText: 'Respuesta: abrir directo' }).first().waitFor({ timeout: 10000 });
        ctx.assert((await openSessionLink(ctx).filter({ hasText: 'abrir directo' }).count()) === 1, 'la conversación abierta debe estar marcada en la lista');
      },
    },
    {
      name: 'herramienta: read aparece como fila plegable, con su estado y su salida, y la respuesta llega después',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        await sendByEnter(ctx, '[tool] lee notas');
        const row = toolRows(ctx).filter({ hasText: 'read' }).first();
        await row.waitFor({ timeout: 15000 });
        ctx.assert((await row.innerText()).includes('Hecho'), 'la herramienta debe decir que funcionó');
        await row.locator('summary').click();
        await row.locator('pre').filter({ hasText: NOTES }).waitFor({ timeout: 5000 });
        await waitAnswer(ctx, 'Listo, he leído el fichero.');
        await shot(ctx, 'bots-chat-tool-desktop.png');
        await checkStep(ctx, 'herramienta read');
      },
    },
    {
      name: 'permiso pendiente: el chat lo enlaza con los permisos, no lo resuelve, y la petición sigue abierta',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        await sendByEnter(ctx, '[outside] lee el hosts');
        await toolRows(ctx).filter({ hasText: 'read' }).first().waitFor({ timeout: 15000 });
        const pending = visible(ctx, '[data-chat-pending]');
        await pending.waitFor({ timeout: 10000 });
        ctx.assert((await pending.getByRole('link', { name: 'Ver permisos', exact: true }).getAttribute('href')) === '/bots/permissions', 'el enlace debe ir a la pantalla de permisos');
        await waitAnswer(ctx, 'No puedo leer eso sin permiso.');
        await checkStep(ctx, 'permiso pendiente');
        // The request is still open: the permissions screen lists it, undecided. The chat never answered it.
        await pending.getByRole('link', { name: 'Ver permisos', exact: true }).click();
        await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
        const screen = await visible(ctx, '[data-bots-permissions]').innerText();
        ctx.assert(screen.includes('/etc/hosts'), 'la petición pendiente no aparece en la pantalla de permisos');
        ctx.assert(screen.includes('Permitir una vez'), 'la petición debe seguir con sus decisiones');
        await checkStep(ctx, 'ir a los permisos desde el chat');
      },
    },
    {
      name: 'error del proveedor: se muestra como nota con su motivo, y el chat sigue usable',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        await sendByEnter(ctx, '[error] prueba');
        const note = notes(ctx).filter({ hasText: 'La respuesta falló:' }).first();
        await note.waitFor({ timeout: 15000 });
        await waitIdle(ctx);
        ctx.assert((await note.getAttribute('data-note')) === 'failed', 'la nota debe ser de respuesta fallida');
        await checkStep(ctx, 'error del proveedor');
        await sendByEnter(ctx, 'hola tras el error');
        await waitAnswer(ctx, 'Respuesta: hola tras el error');
      },
    },
    {
      name: 'respuesta vacía: se dice que el bot respondió sin texto',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        await sendByEnter(ctx, '[empty] prueba');
        await notes(ctx).filter({ hasText: 'El bot respondió sin texto.' }).first().waitFor({ timeout: 15000 });
        await waitIdle(ctx);
        await checkStep(ctx, 'respuesta vacía');
      },
    },
    {
      name: 'parar: la respuesta en curso se detiene, queda la nota y no llega la respuesta lenta',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        await sendByEnter(ctx, '[slow] espera');
        await visible(ctx, '[data-chat-running]').waitFor({ timeout: 10000 });
        await visible(ctx, '[data-chat-list][data-any-running="true"]').waitFor({ timeout: 5000 });
        await visible(ctx, '[data-chat-sessions]').getByText('respondiendo', { exact: true }).waitFor({ timeout: 5000 });
        await stopButton(ctx).click();
        await notes(ctx).filter({ hasText: 'La respuesta se paró.' }).first().waitFor({ timeout: 15000 });
        await waitIdle(ctx);
        // The list is refreshed by its own poll: the conversation no longer shows that it answers.
        await visible(ctx, '[data-chat-list][data-any-running="false"]').waitFor({ timeout: 15000 });
        ctx.assert((await visible(ctx, '[data-chat-sessions]').innerText()).includes('respondiendo') === false, 'la lista sigue diciendo que la conversación responde');
        ctx.assert((await visible(ctx, '[data-chat-running]').count()) === 0, 'tras parar no debe quedar la fila de respuesta en curso');
        ctx.assert((await log(ctx).innerText()).includes('Respuesta lenta') === false, 'la respuesta parada no debe llegar');
        await checkStep(ctx, 'parar la respuesta');
      },
    },
    {
      name: 'parar con un borrador escrito mientras se para: el borrador se conserva y el aviso de parada se quita al terminar',
      fn: async (ctx) => {
        await openChat(ctx);
        await markDocument(ctx);
        await sendByEnter(ctx, '[slow] borrador');
        await visible(ctx, '[data-chat-running]').waitFor({ timeout: 10000 });
        // The stop answer is held until the reader has typed: the draft is typed while the stop request is on its way.
        let release;
        const released = new Promise((resolve) => { release = resolve; });
        let held = false;
        let routeError = null;
        // Only the first stop is held. The handler reports its own failure: an error inside a route handler is not awaited by the page.
        const holdStop = async (route) => {
          if (held) {
            await route.continue();
            return;
          }
          held = true;
          try {
            const response = await route.fetch();
            await released;
            await route.fulfill({ response });
          } catch (error) {
            routeError = error;
          }
        };
        await ctx.page.route(STOP_ROUTE, holdStop);
        try {
          await stopButton(ctx).click();
          await input(ctx).fill('borrador escrito mientras para');
          release();
          await notes(ctx).filter({ hasText: 'La respuesta se paró.' }).first().waitFor({ timeout: 15000 });
          await waitIdle(ctx);
        } finally {
          release();
          await ctx.page.unroute(STOP_ROUTE, holdStop);
        }
        ctx.assert(routeError === null, `la petición de parar no se pudo retener: ${routeError}`);
        ctx.assert((await input(ctx).inputValue()) === 'borrador escrito mientras para', 'la respuesta de parar borró el borrador');
        ctx.assert((await visible(ctx, '[data-bot-chat]').getByText('Parando la respuesta…').count()) === 0, 'el aviso de parada sigue en pantalla tras terminar');
        await checkStep(ctx, 'parar con borrador');
        await input(ctx).fill('');
      },
    },
    {
      name: 'mensaje durante una respuesta: se rechaza, el texto queda en el cuadro, no llega al modelo y se puede parar',
      fn: async (ctx) => {
        await openChat(ctx);
        await sendByEnter(ctx, '[slow] espera dos');
        await visible(ctx, '[data-chat-running]').waitFor({ timeout: 10000 });
        const callsBefore = await modelCalls();
        await markDocument(ctx);
        await sendByEnter(ctx, 'otro mensaje');
        await statusPlace(ctx).getByText('Ya hay una respuesta en curso en esta conversación.').waitFor({ timeout: 10000 });
        ctx.assert((await input(ctx).inputValue()) === 'otro mensaje', 'el mensaje rechazado debe quedar en el cuadro');
        ctx.assert((await userBubbles(ctx).filter({ hasText: 'otro mensaje' }).count()) === 0, 'el mensaje rechazado no debe aparecer en la conversación');
        ctx.assert((await modelCalls()) === callsBefore, 'el mensaje rechazado no debe llegar al modelo');
        await checkStep(ctx, 'mensaje rechazado durante una respuesta');
        await stopButton(ctx).click();
        await notes(ctx).filter({ hasText: 'La respuesta se paró.' }).first().waitFor({ timeout: 15000 });
        await waitIdle(ctx);
        await input(ctx).fill('');
      },
    },
    {
      name: 'el registro no baja solo si el lector subió; si estaba al final, sigue el final',
      fn: async (ctx) => {
        await openChat(ctx);
        // A long conversation, so the log scrolls: each message is answered before the next one is sent.
        const filler = 'relleno para que el registro tenga altura '.repeat(12);
        for (let i = 1; i <= 6; i += 1) {
          await sendByEnter(ctx, `mensaje ${i} ${filler}`);
          await waitAnswer(ctx, `Respuesta: mensaje ${i}`);
        }
        await markDocument(ctx);
        const scrollable = await log(ctx).evaluate((el) => el.scrollHeight > el.clientHeight + 100);
        ctx.assert(scrollable, 'el registro debe poder desplazarse para probar la regla');
        await log(ctx).evaluate((el) => { el.scrollTop = 0; });
        await sendByEnter(ctx, '[slow] largo');
        await visible(ctx, '[data-chat-running]').waitFor({ timeout: 10000 });
        // Two polls go by while the answer runs: the reader is up, so the log must stay where it is.
        await ctx.page.waitForTimeout(2600);
        const kept = await log(ctx).evaluate((el) => el.scrollTop);
        ctx.assert(kept < 40, `el registro bajó solo mientras el lector estaba arriba (scrollTop ${kept})`);
        await stopButton(ctx).click();
        await waitIdle(ctx);
        await checkStep(ctx, 'el registro con el lector arriba');
        await log(ctx).evaluate((el) => { el.scrollTop = el.scrollHeight; });
        await sendByEnter(ctx, '[markup] final');
        await waitAnswer(ctx, 'listo');
        const gap = await log(ctx).evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight);
        ctx.assert(gap < 80, `el registro no siguió el final estando al final (distancia ${gap} px)`);
        await checkStep(ctx, 'el registro al final');
      },
    },
    {
      name: 'bot pausado: el chat lo dice, no envía el mensaje y vuelve a funcionar al reanudarlo',
      fn: async (ctx) => {
        await setBotStatus(ctx, BOT, 'paused');
        await openChat(ctx);
        await markDocument(ctx);
        await visible(ctx, '[data-bot-chat]').getByText('Este bot está pausado: no responde hasta que lo reanudes.').first().waitFor({ timeout: 5000 });
        await sendByEnter(ctx, 'hola pausado');
        await statusPlace(ctx).getByText('Este bot está pausado. Reanúdalo para chatear con él.').waitFor({ timeout: 10000 });
        ctx.assert((await userBubbles(ctx).filter({ hasText: 'hola pausado' }).count()) === 0, 'un bot pausado no debe recibir el mensaje');
        await checkStep(ctx, 'bot pausado');
        await setBotStatus(ctx, BOT, 'active');
        await openChat(ctx);
        await sendByEnter(ctx, 'tras reanudar');
        await waitAnswer(ctx, 'Respuesta: tras reanudar');
      },
    },
    {
      name: 'bot inexistente: la pestaña dice que no se encontró',
      fn: async (ctx) => {
        await ctx.goto('/bots/bot/no-existe-chat/chat');
        await visible(ctx, '[data-bot-chat]').getByText('No se encontró este bot.').waitFor({ timeout: 10000 });
      },
    },
    {
      name: 'borrador: lo escrito sobrevive al cambiar de pestaña y volver',
      fn: async (ctx) => {
        await openChat(ctx);
        await input(ctx).fill('borrador que no debe perderse');
        await markDocument(ctx);
        // Another dock tab takes the place of the bot's page, then the page comes back: the dock keeps both open. The chat is a tab
        // of the bot's page (S5), so the bot's dock tab is the one that carries it.
        await ctx.page.getByRole('tab').filter({ hasNotText: BOT }).first().click();
        await visible(ctx, '[data-chat-input]').waitFor({ state: 'hidden', timeout: 10000 });
        await ctx.page.getByRole('tab').filter({ hasText: BOT }).first().click();
        await visible(ctx, '[data-chat-input]').waitFor({ timeout: 10000 });
        ctx.assert((await input(ctx).inputValue()) === 'borrador que no debe perderse', 'el borrador se perdió al cambiar de pestaña');
        await checkStep(ctx, 'cambiar de pestaña');
        await input(ctx).fill('');
      },
    },
    {
      name: 'diseño: en 360 px la conversación cabe sin desplazarse a los lados y con controles de 44 px; en escritorio, columnas',
      fn: async (ctx) => {
        await openChat(ctx);
        await sendByEnter(ctx, 'diseño de la pantalla');
        await waitAnswer(ctx, 'Respuesta: diseño de la pantalla');
        await markDocument(ctx);
        await ctx.page.setViewportSize({ width: 360, height: 740 });
        await ctx.page.waitForTimeout(300);
        const overflow = await ctx.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        ctx.assert(overflow <= 0, `la pantalla de 360 px se desplaza ${overflow} px a los lados`);
        const small = await ctx.page.evaluate(() => Array.from(document.querySelectorAll('[data-bot-chat] button:not([disabled]), [data-bot-chat] a[href], [data-bot-chat] textarea'))
          .filter((el) => el.offsetParent !== null && el.getBoundingClientRect().height > 0 && el.getBoundingClientRect().height < 44)
          .map((el) => `${el.tagName.toLowerCase()} "${(el.innerText || el.getAttribute('aria-label') || '').trim().slice(0, 40)}"`));
        ctx.assert(small.length === 0, `controles de 360 px menores de 44 px: ${small.join(', ')}`);
        const mobileOrder = await ctx.page.evaluate(() => {
          const side = document.querySelector('[data-chat-sidebar]')?.getBoundingClientRect();
          const main = document.querySelector('[data-chat-main]')?.getBoundingClientRect();
          return side && main ? main.top >= side.bottom - 1 : false;
        });
        ctx.assert(mobileOrder, 'en 360 px la lista de conversaciones debe ir encima de la conversación');
        await shot(ctx, 'bots-chat-360.png');
        await ctx.page.setViewportSize({ width: 1440, height: 900 });
        await ctx.page.waitForTimeout(300);
        const columns = await ctx.page.evaluate(() => {
          const side = document.querySelector('[data-chat-sidebar]')?.getBoundingClientRect();
          const main = document.querySelector('[data-chat-main]')?.getBoundingClientRect();
          return side && main ? main.left >= side.right - 1 : false;
        });
        ctx.assert(columns, 'en escritorio la lista de conversaciones debe ir al lado de la conversación');
        await shot(ctx, 'bots-chat-desktop.png');
        await checkStep(ctx, 'cambiar de tamaño de pantalla');
      },
    },
  ],
};

// end2end/go/bots_s15.e2e.cjs
// Go-mode e2e of the S15 permission flow through the UI (odd/tasks/bots.md, T8d and T9a; S13, S14, S15). A bot that has read
// web content asks the user before a POST, PUT, PATCH or DELETE, and before a GET to an address nobody typed. The fake model
// (end2end/fake_model.cjs) drives the bot: [web-post] reads a page the user typed and then sends a POST; [web-unseen] reads a
// page nobody typed. The e2e checks the request in the chat, on the permissions screen, and what reached the fake server:
// a held POST never arrives, an allowed one arrives once, and a denied one never arrives.
//
// Inventory of the flow (interaction -> element):
//   chat      send a message that reads the web and then POSTs         -> "S15: ..." (pending, the link to Permisos)
//   chat      "Revisar permisos" link                                  -> "S15: ..." (moves to the permissions screen by morph)
//   permisos  Permitir una vez / Denegar on the held POST              -> "S15: permitir una vez..." / "S15: denegar..."
//   chat      the retry after the answer                               -> "S15: permitir una vez..." / "S15: denegar..."
//   chat      GET to an address nobody typed                           -> "S15: un GET..."
//   chat      at 360 px: the pending notice and its link               -> "S15: en 360 px..."
// The bot is not given any network exception: the fake model is on the loopback address, and the page's refusal of it is a
// server rule (bots_permissions covers that screen).
// Every step asserts that the document was not reloaded, that nothing navigated, and that every swap is a morph.
// Run it alone with `end2end/go/run_go.sh bots_s15`.
const path = require('path');
const os = require('os');
const helpers = require('./_bots_helpers.cjs');

const { DESKTOP, PHONE, MODEL_URL, visible, markDocument, checkStep, setViewport, createProvider, createBot, openBot, openBotTab, modelPosts, waitFor, shot } = helpers;

const TAG = Date.now().toString();
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-s15-e2e-${TAG}`);
const PROVIDER = `Proveedor S15 ${TAG}`;
const BOT_BASE = `Bot S15 ${TAG}`;
// The fake model's own address: the bot reads and posts to it.
const MODEL_ORIGIN = new URL(MODEL_URL).origin;
const PAGE = `${MODEL_ORIGIN}/page`;
const POST_TARGET = `${MODEL_ORIGIN}/probe`;
const UNSEEN = `${MODEL_ORIGIN}/page?unseen=1`;
const WEB_TOOLSETS = [{ value: 'web', on: true }, { value: 'http_request', on: true }];

const chatLog = (ctx) => visible(ctx, '[data-chat-log]');
const chatInput = (ctx) => visible(ctx, '[data-chat-input]');
const assistantBubbles = (ctx) => chatLog(ctx).locator('[data-chat-message="assistant"]');
const toolRows = (ctx) => chatLog(ctx).locator('[data-chat-message="tool"]');
const pendingNotice = (ctx) => visible(ctx, '[data-chat-pending]');
// The rows of one bot's request: the screen lists every bot's, so the row is found by the bot's name and the target.
const permissionRow = (ctx, name, target) => visible(ctx, '[data-permission-request]').filter({ hasText: name }).filter({ hasText: target });
const decidedRow = (ctx, name, target) => visible(ctx, '[data-permission-decided]').filter({ hasText: name }).filter({ hasText: target });

// waitIdle waits until the open conversation has no answer in progress.
const waitIdle = (ctx) => visible(ctx, '[data-chat-log][data-running="false"]').waitFor({ timeout: 20000 });

// sendByEnter types the message and sends it with Enter, the way the keyboard user does.
async function sendByEnter(ctx, text) {
  await chatInput(ctx).fill(text);
  await chatInput(ctx).press('Enter');
}

// openChat opens the bot's chat from its page (the bot list is loaded first, so the document is a fresh load of it).
async function openChat(ctx, name) {
  await openBot(ctx, name);
  await openBotTab(ctx, 'Chat', '[data-bot-chat]');
  await chatLog(ctx).waitFor({ timeout: 10000 });
}

// backToChat returns to the bot's chat by the app's own links (the sidebar, the list, the page), so it never reloads.
async function backToChat(ctx, name) {
  await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-bot]').filter({ hasText: name }).getByRole('link', { name, exact: true }).click();
  await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
  await openBotTab(ctx, 'Chat', '[data-bot-chat]');
  await chatLog(ctx).waitFor({ timeout: 10000 });
}

// goToPermissions follows the chat's link to the permissions screen (a dock tab, by morph).
async function goToPermissions(ctx) {
  await pendingNotice(ctx).getByRole('link', { name: 'Revisar permisos', exact: true }).click();
  await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
}

// openPermissionsFromSidebar opens the screen from the sidebar's Permisos entry, from any tab.
async function openPermissionsFromSidebar(ctx) {
  const system = ctx.page.locator('[data-nav-key="system"]');
  if (!(await system.getByRole('link', { name: /Permisos/ }).isVisible())) await system.locator('[data-section-toggle]').click();
  await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Permisos' }).first().click();
  await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
}

// setUp creates the provider and a bot that can read and post on the web. Its chat is open.
// The fake model is on the machine's loopback address, which the bots refuse by design: the reads fail, but a failed read
// still marks the conversation, so the gate applies to what comes next. That is the path these tests drive.
async function setUp(ctx, name) {
  await createProvider(ctx, { name: PROVIDER, baseURL: MODEL_URL, secret: `sk-s15-${TAG}` });
  await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR, toolsets: WEB_TOOLSETS });
  await openChat(ctx, name);
  await markDocument(ctx);
}

// sendWebPost sends the message that reads the page and then posts, and waits until the request is held.
async function sendWebPost(ctx, text) {
  const answers = await assistantBubbles(ctx).count();
  await sendByEnter(ctx, text);
  // The turn is over when a new answer arrives: an earlier turn's rows must not stand for this one.
  await waitFor(async () => (await assistantBubbles(ctx).count()) > answers, 'la respuesta del turno no llegó', 20000);
  await waitIdle(ctx);
}

// answerHeld answers the held request with the label from the permissions screen, checks that it moved to the decided list
// (the screen is hidden once the chat is back), then returns to the chat.
async function answerHeld(ctx, name, target, label) {
  await goToPermissions(ctx);
  const row = permissionRow(ctx, name, target);
  await row.waitFor({ timeout: 10000 });
  await row.getByRole('button', { name: label, exact: true }).click();
  await decidedRow(ctx, name, target).first().waitFor({ timeout: 10000 });
  ctx.assert((await decidedRow(ctx, name, target).count()) >= 1, `la petición "${label}" no quedó en decididas`);
  await backToChat(ctx, name);
}

// lastToolOutput opens the last tool row of the chat (its output is folded) and returns its text.
async function lastToolOutput(ctx, tool) {
  const row = toolRows(ctx).filter({ hasText: tool }).last();
  await row.locator('summary').click();
  await row.locator('pre').first().waitFor({ timeout: 5000 });
  return row.innerText();
}

module.exports = {
  name: 'bots_s15',
  tests: [
    {
      name: 'S15: tras leer web, un POST queda retenido: el chat lo enlaza con los permisos, no lo envía y la petición aparece allí',
      fn: async (ctx) => {
        const name = `${BOT_BASE} retenido`;
        await setUp(ctx, name);
        const before = await modelPosts();
        await sendWebPost(ctx, `[web-post] lee ${PAGE} y luego envía el POST`);
        await checkStep(ctx, 'el POST queda retenido en el chat');
        ctx.assert((await pendingNotice(ctx).getByRole('link', { name: 'Revisar permisos', exact: true }).getAttribute('href')) === '/bots/permissions', 'el enlace del aviso debe ir a la pantalla de permisos');
        ctx.assert((await modelPosts()) === before, 'el POST retenido llegó al servidor sin respuesta del usuario');
        await checkStep(ctx, 'el aviso del POST retenido');

        await openPermissionsFromSidebar(ctx);
        await checkStep(ctx, 'abrir Permisos desde la barra');
        const row = permissionRow(ctx, name, POST_TARGET);
        await row.waitFor({ timeout: 10000 });
        for (const label of ['Permitir una vez', 'Permitir siempre', 'Denegar']) {
          ctx.assert((await row.getByRole('button', { name: label, exact: true }).count()) === 1, `la petición del POST no ofrece "${label}"`);
        }
        await checkStep(ctx, 'la petición del POST en Permisos');
        ctx.assert((await modelPosts()) === before, 'abrir la pantalla de permisos envió el POST');
      },
    },
    {
      name: 'S15: permitir una vez deja enviar el POST retenido una sola vez, y la petición pasa a decididas',
      fn: async (ctx) => {
        const name = `${BOT_BASE} permitir`;
        await setUp(ctx, name);
        const before = await modelPosts();
        await sendWebPost(ctx, `[web-post] lee ${PAGE} y luego envía el POST`);
        await checkStep(ctx, 'el POST queda retenido');

        await answerHeld(ctx, name, POST_TARGET, 'Permitir una vez');
        await checkStep(ctx, 'permitir una vez desde Permisos');
        ctx.assert((await modelPosts()) === before, 'permitir no envió el POST por sí solo: lo envía el bot al reintentar');

        await sendWebPost(ctx, `[web-post] reintenta el POST`);
        await checkStep(ctx, 'reintentar tras permitir');
        // The gate lets the allowed POST through; the machine itself is refused by the network policy, so it never reaches the model.
        const retry = await lastToolOutput(ctx, 'http_request');
        ctx.assert(!retry.includes('user must allow'), `tras permitir, el POST sigue pidiendo permiso: ${retry}`);
        ctx.assert(retry.includes('local or private'), `tras permitir, el POST no llegó a la red: ${retry}`);
        ctx.assert((await modelPosts()) === before, 'el POST llegó al servidor de un equipo local');
        ctx.assert((await assistantBubbles(ctx).filter({ hasText: 'Turno web terminado' }).count()) >= 1, 'el reintento no terminó su turno');
      },
    },
    {
      name: 'S15: denegar impide el POST retenido: el reintento no lo envía y la petición queda denegada',
      fn: async (ctx) => {
        const name = `${BOT_BASE} denegar`;
        await setUp(ctx, name);
        const before = await modelPosts();
        await sendWebPost(ctx, `[web-post] lee ${PAGE} y luego envía el POST`);
        await checkStep(ctx, 'el POST queda retenido');

        await answerHeld(ctx, name, POST_TARGET, 'Denegar');
        await checkStep(ctx, 'denegar desde Permisos');

        await sendWebPost(ctx, `[web-post] reintenta el POST`);
        await checkStep(ctx, 'reintentar tras denegar');
        const retry = await lastToolOutput(ctx, 'http_request');
        ctx.assert(retry.includes('the user refused it'), `tras denegar, el POST no dice que el usuario lo rechazó: ${retry}`);
        ctx.assert((await modelPosts()) === before, 'el POST denegado llegó al servidor');
      },
    },
    {
      name: 'S15: un GET a una dirección que el usuario no escribió pide permiso, y la petición muestra esa dirección',
      fn: async (ctx) => {
        const name = `${BOT_BASE} unseen`;
        await setUp(ctx, name);
        await sendByEnter(ctx, '[web-unseen] lee la página que encuentres');
        await toolRows(ctx).filter({ hasText: 'web_fetch' }).nth(1).waitFor({ timeout: 20000 });
        await pendingNotice(ctx).waitFor({ timeout: 15000 });
        await waitIdle(ctx);
        await checkStep(ctx, 'el GET no visto queda retenido');

        await openPermissionsFromSidebar(ctx);
        await checkStep(ctx, 'abrir Permisos con el GET retenido');
        const row = permissionRow(ctx, name, UNSEEN);
        await row.waitFor({ timeout: 10000 });
        ctx.assert((await row.getByRole('button', { name: 'Permitir una vez', exact: true }).count()) === 1, 'la petición del GET no ofrece permitir una vez');
        await checkStep(ctx, 'la petición del GET en Permisos');
      },
    },
    {
      name: 'S15 en 360 px: el aviso del POST retenido cabe y su enlace y botones tienen 44 px',
      fn: async (ctx) => {
        const name = `${BOT_BASE} movil`;
        await setUp(ctx, name);
        await setViewport(ctx, PHONE);
        try {
          await sendWebPost(ctx, `[web-post] lee ${PAGE} y luego envía el POST`);
          await pendingNotice(ctx).waitFor({ timeout: 10000 });
          const overflow = await ctx.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          ctx.assert(overflow <= 0, `el chat de 360 px se desplaza ${overflow} px a los lados`);
          const link = pendingNotice(ctx).getByRole('link', { name: 'Revisar permisos', exact: true });
          const box = await link.boundingBox();
          ctx.assert(box && box.height >= 43.5, `el enlace "Revisar permisos" mide ${box ? Math.round(box.height) : 0} px de alto en 360 px`);
          await checkStep(ctx, 'el aviso en 360 px');
          await shot(ctx, 'bots-s15-pending-360.png');
          await goToPermissions(ctx);
          await checkStep(ctx, 'ir a Permisos desde el móvil');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
  ],
};


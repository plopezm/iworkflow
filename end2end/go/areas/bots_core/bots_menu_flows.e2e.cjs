// end2end/go/areas/bots_core/bots_menu_flows.e2e.cjs
// Go-mode e2e of the bots' menu entry and of the main flow at both viewports (odd/tasks/bots.md, T9a; S10, S14; L37). The entry
// sits in the sidebar right under Tablero, without a group. The main flow is one path a user takes: a provider, a bot, its
// edit, a memory, a skill, and back to the list, all by morph. It runs on a desktop (1440 px) and on a phone (360 px), where
// every screen must fit without sideways scroll and with 44 px controls.
//
// Inventory of this suite (interaction -> element):
//   menu      "Bots" entry, desktop sidebar                       -> "menú: Bots va justo debajo de Tablero..."
//   menu      "Bots" entry, phone (menu button opens the sidebar)  -> "menú: en 360 px..."
//   flow      provider, bot, edit, memory, skill, back to the list -> "flujo principal: ..." (desktop and 360 px)
// Every step asserts that the document was not reloaded and that every swap in the screens is a morph.
// Run it alone with `end2end/go/run_go.sh bots_menu_flows`.
const path = require('path');
const os = require('os');
const helpers = require('../../_bots_helpers.cjs');

const { DESKTOP, PHONE, MODEL_URL, visible, markDocument, checkStep, setViewport, checkFit, openBotList, fillBotEditor, openBotTab, waitNotice, idFromHref, shot } = helpers;

const TAG = Date.now().toString();
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-flow-e2e-${TAG}`);

// The sidebar's Bots entry, in the open sidebar (desktop or the phone's panel).
const sidebarBots = (ctx) => ctx.page.locator('nav.sidebar-nav-top a.sidebar-nav:visible', { hasText: 'Bots' }).first();

// flowOnce runs the main flow at one viewport. Every screen is checked for morph, and on the phone for fit.
async function flowOnce(ctx, label, size) {
  const phone = size === PHONE;
  const provider = `Proveedor ${label} ${TAG}`;
  const bot = `Bot ${label} ${TAG}`;
  const renamed = `${bot} editado`;
  const memory = `Recuerda ${label} ${TAG}`;
  const skill = `flujo-${label}-${TAG}`;
  const fit = async (what, root) => { if (phone) await checkFit(ctx, `${what} (${label})`, root); };

// toBotPage returns to a bot's page from another of its tabs, by the sidebar's Bots entry, the list and the bot's link.
async function toBotPage(ctx, botId, phone) {
  // On the phone the sidebar is an overlay, opened by the menu button.
  if (phone) await ctx.page.locator('[data-mobile-open][data-target="sidebar-panel"]').first().click();
  await sidebarBots(ctx).click();
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  await visible(ctx, `[data-bot] a[href="/bots/bot/${botId}"]`).click();
  // The name opens the bot's chat (S5); the settings tab is the page the flow works on.
  await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
  await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
}

  await setViewport(ctx, size);
  try {
    // 1. The provider the bot uses, saved on the providers screen (opened by a load, then marked: the save must not reload).
    await ctx.goto('/bots/providers');
    await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
    await markDocument(ctx);
    await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
    const providerForm = visible(ctx, '[data-provider-editor]');
    await providerForm.locator('input[name="name"]').fill(provider);
    await providerForm.locator('select[name="kind"]').selectOption('openai');
    await providerForm.locator('select[name="credential"]').selectOption('api_key');
    await providerForm.locator('input[name="base_url"]').fill(MODEL_URL);
    await providerForm.locator('input[name="secret"]').fill(`sk-flow-${TAG}`);
    await providerForm.getByRole('button', { name: 'Guardar', exact: true }).click();
    await waitNotice(ctx, 'Proveedor guardado.');
    await checkStep(ctx, `${label}: proveedor guardado`);

    // 2. A bot, from the list.
    await openBotList(ctx);
    await markDocument(ctx);
    await fit('lista', '[data-bots-list]');
    await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
    await fillBotEditor(ctx, { name: bot, prompt: 'Responde breve.', provider, model: 'llama3', workdir: WORKDIR, toolsets: [{ value: 'memory', on: true }] });
    await fit('alta', '[data-bot-editor]');
    await visible(ctx, '[data-bot-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
    await waitNotice(ctx, 'Bot creado.');
    await visible(ctx, '[data-bot]').filter({ hasText: bot }).waitFor({ timeout: 10000 });
    // The bot is found by its id from here on: a rename does not change it.
    const botId = idFromHref(await visible(ctx, '[data-bot]').filter({ hasText: bot }).getByRole('link', { name: bot, exact: true }).getAttribute('href'));
    await checkStep(ctx, `${label}: bot creado y en la lista`);

    // 3. Its page, and an edit of its name.
    // The name opens the bot in its own tab; its settings tab is the bot form (S8).
    await visible(ctx, '[data-bot]').filter({ hasText: bot }).getByRole('link', { name: bot, exact: true }).click();
    await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
    await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
    await fit('página del bot', '[data-bot-detail]');
    await checkStep(ctx, `${label}: página del bot`);
    await fillBotEditor(ctx, { name: renamed });
    await visible(ctx, '[data-bot-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
    await waitNotice(ctx, 'Bot guardado.');
    await visible(ctx, '[data-bot-header] h1').filter({ hasText: renamed }).waitFor({ timeout: 10000 });
    await checkStep(ctx, `${label}: bot editado`);

    // 4. A memory.
    await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
    await checkStep(ctx, `${label}: pestaña Memoria`);
    await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
    await visible(ctx, '[data-memory-editor]').locator('textarea[name="content"]').fill(memory);
    await fit('editor de recuerdo', '[data-bot-memory]');
    await visible(ctx, '[data-memory-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
    await waitNotice(ctx, 'Recuerdo guardado.');
    await visible(ctx, '[data-memory]').filter({ hasText: memory }).waitFor({ timeout: 10000 });
    await fit('memoria', '[data-bot-memory]');
    await checkStep(ctx, `${label}: recuerdo guardado`);

    // 5. A skill: back to the bot's page first (its tabs live there).
    await toBotPage(ctx, botId, phone);
    await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
    await checkStep(ctx, `${label}: pestaña Skills`);
    await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
    await visible(ctx, '[data-skill-editor]').locator('input[name="name"]').fill(skill);
    await visible(ctx, '[data-skill-editor]').locator('input[name="description"]').fill('Resume en tres puntos.');
    await visible(ctx, '[data-skill-editor]').locator('textarea[name="instructions"]').fill('Resume el texto en tres puntos.');
    await fit('editor de skill', '[data-bot-skills]');
    await visible(ctx, '[data-skill-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
    await waitNotice(ctx, 'Skill guardada.');
    await visible(ctx, `[data-skill="${skill}"]`).waitFor({ timeout: 10000 });
    await fit('skills', '[data-bot-skills]');
    await checkStep(ctx, `${label}: skill guardada`);

    // 6. Back to the list by the sidebar: the bot is there under its new name (its row is found by its id).
    if (phone) await ctx.page.locator('[data-mobile-open][data-target="sidebar-panel"]').first().click();
    await sidebarBots(ctx).click();
    await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
    const listed = visible(ctx, `[data-bot] a[href="/bots/bot/${botId}"]`);
    await listed.waitFor({ timeout: 10000 });
    ctx.assert((await listed.innerText()).trim() === renamed, `la lista dice "${(await listed.innerText()).trim()}", no "${renamed}"`);
    await fit('lista al volver', '[data-bots-list]');
    await checkStep(ctx, `${label}: volver a la lista`);
    await shot(ctx, `bots-flow-${label}.png`);
  } finally {
    await setViewport(ctx, DESKTOP);
  }
}

module.exports = {
  name: 'bots_menu_flows',
  tests: [
    {
      name: 'menú: Bots va justo debajo de Tablero, en el mismo bloque y sin grupo, en escritorio',
      fn: async (ctx) => {
        await ctx.goto('/');
        await markDocument(ctx);
        const top = ctx.page.locator('nav.sidebar-nav-top');
        const hrefs = await top.locator('a.sidebar-nav').evaluateAll((links) => links.map((link) => link.getAttribute('href')));
        ctx.assert(JSON.stringify(hrefs) === JSON.stringify(['/', '/bots']), `el bloque superior no es Tablero y luego Bots: ${JSON.stringify(hrefs)}`);
        const grouped = await top.evaluate((nav) => !!nav.closest('[data-section]'));
        ctx.assert(!grouped, 'Bots está dentro de un grupo del menú');
        const text = await sidebarBots(ctx).innerText();
        ctx.assert(text.includes('Bots'), `la entrada no dice Bots: ${text}`);
        await checkStep(ctx, 'menú en escritorio');
      },
    },
    {
      name: 'menú: en 360 px el botón del menú abre la barra, Bots está justo debajo de Tablero y entrar no recarga la página',
      fn: async (ctx) => {
        await setViewport(ctx, PHONE);
        try {
          await ctx.goto('/');
          await markDocument(ctx);
          await ctx.page.locator('[data-mobile-open][data-target="sidebar-panel"]').first().click();
          await sidebarBots(ctx).waitFor({ timeout: 10000 });
          const hrefs = await ctx.page.locator('nav.sidebar-nav-top a.sidebar-nav:visible').evaluateAll((links) => links.map((link) => link.getAttribute('href')));
          ctx.assert(JSON.stringify(hrefs) === JSON.stringify(['/', '/bots']), `en 360 px el bloque superior no es Tablero y luego Bots: ${JSON.stringify(hrefs)}`);
          await checkStep(ctx, 'abrir el menú en 360 px');
          await sidebarBots(ctx).click();
          await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
          await checkStep(ctx, 'entrar a Bots desde el menú de 360 px');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
    {
      name: 'flujo principal en escritorio (1440 px): proveedor, bot, edición, recuerdo, skill y vuelta a la lista, sin recargar',
      fn: async (ctx) => {
        await flowOnce(ctx, 'escritorio', DESKTOP);
      },
    },
    {
      name: 'flujo principal en móvil (360 px): proveedor, bot, edición, recuerdo, skill y vuelta a la lista, sin recargar',
      fn: async (ctx) => {
        await flowOnce(ctx, 'movil', PHONE);
      },
    },
  ],
};

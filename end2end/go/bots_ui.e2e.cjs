// end2end/go/bots_ui.e2e.cjs
// Go-mode e2e of the bots UI redesign (odd/tasks/bots-ui-redesign.md, T6; S2, S3, S4, S5, S10), against the artboard
// design/bots-shell/01-bots.html: the global section row with the open permission count (S3), the bot cards and the empty
// state (S4), a bot's header and tab row, where a tab changes only the panel (S5), the opaque surfaces at a low glass setting
// (S2), and no sideways scroll at 390 px (S10). Every step runs through the screens; the document must not reload (checkStep).
// The empty state needs a list without bots, so the test deletes the bots of the run first, from their settings tab (S8).
// Run it alone with `end2end/go/run_go.sh bots_ui`.
const path = require('path');
const os = require('os');
const helpers = require('./_bots_helpers.cjs');

const {
  DESKTOP,
  visible,
  markDocument,
  checkStep,
  setViewport,
  checkFit,
  createProvider,
  openBotList,
  botLink,
  fillBotEditor,
  createBot,
  waitNotice,
} = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Proveedor ui ${TAG}`;
// The bots' directory is a folder of the run's temporary directory (never removed by the suite).
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-ui-e2e-${TAG}`);
// A phone of 390 px wide, the width the redesign must fit without sideways scroll (S10).
const PHONE_390 = { width: 390, height: 844 };
// The tab row of a bot, in the order of the artboard (S5), and the panel each tab opens.
const BOT_TABS = [
  ['Chat', '[data-bot-chat]'],
  ['Conocimiento', '[data-bot-knowledge]'],
  ['Automatizaciones', '[data-bot-schedules]'],
  ['Conexiones', '[data-bot-mcp]'],
  ['Historial', '[data-bot-changes]'],
  ['Ajustes', '[data-bot-detail]'],
];

// The provider the bots of this suite use. Created once by the first test that needs it.
let providerReady = false;
async function ensureProvider(ctx) {
  if (providerReady) return;
  await createProvider(ctx, { name: PROVIDER, secret: `sk-ui-${TAG}` });
  providerReady = true;
}

// createBotWithPrompt creates a bot from the list with the prompt given (the card shows its first line only), and waits for the
// notice. A paused bot is created with status "paused" (S8).
async function createBotWithPrompt(ctx, { name, prompt, paused = false }) {
  await openBotList(ctx);
  await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
  const editor = await fillBotEditor(ctx, {
    name,
    prompt,
    provider: PROVIDER,
    model: 'llama3',
    workdir: WORKDIR,
    status: paused ? 'paused' : 'active',
  });
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Bot creado.');
}

// clearBots deletes every bot the list shows, each from its settings tab with its own delete action, so the empty state can be
// seen. It reloads the list after each deletion and fails when a bot is still there after many rounds.
async function clearBots(ctx) {
  for (let round = 0; round < 200; round += 1) {
    await openBotList(ctx);
    const cards = visible(ctx, '[data-bots-list] [data-bot]');
    if ((await cards.count()) === 0) return;
    await cards.first().getByRole('link').click();
    await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
    await visible(ctx, '[data-bot-delete]').getByRole('button', { name: 'Eliminar', exact: true }).click();
    await waitNotice(ctx, 'Bot eliminado.');
  }
  throw new Error('la lista sigue con bots tras borrar 200 veces');
}

// The bots list's page, in the tab of the list. A test marks it after the load, then checks every step.
module.exports = {
  name: 'bots_ui',
  tests: [
    {
      name: 'S3: la fila de secciones tiene Mis bots, Proveedores, Permisos y Búsqueda web; Permisos muestra su número solo con peticiones abiertas',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        await openBotList(ctx);
        await markDocument(ctx);
        const row = visible(ctx, '[data-bots-section-row]');
        const labels = (await row.locator('button').allInnerTexts()).map((text) => text.trim());
        ctx.assert(
          labels.length === 4 && labels[0] === 'Mis bots' && labels[1] === 'Proveedores' && labels[3] === 'Búsqueda web',
          `la fila de secciones dice "${labels.join(' · ')}"`,
        );
        ctx.assert((await visible(ctx, '[data-bots-section="bots"]').getAttribute('aria-current')) === 'true', 'Mis bots no está marcada en la lista');

        // The count is the open permission requests the Permisos section lists; at zero the count is not shown.
        await visible(ctx, '[data-bots-section="permissions"]').click();
        await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
        const open = await visible(ctx, '[data-permission-request]').count();
        const permissions = (await visible(ctx, '[data-bots-section="permissions"]').innerText()).trim();
        const expected = open > 0 ? `Permisos (${open})` : 'Permisos';
        ctx.assert(permissions === expected, `la fila dice "${permissions}" con ${open} peticiones abiertas, debía decir "${expected}"`);
        await checkStep(ctx, 'pestaña Permisos');

        // Only the panel changes (S3): the row is the same element after a change of section.
        await ctx.page.evaluate(() => { window.__sectionRow = document.querySelector('[data-bots-section-row]'); });
        await visible(ctx, '[data-bots-section="providers"]').click();
        await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
        const sameRow = await ctx.page.evaluate(() => window.__sectionRow === document.querySelector('[data-bots-section-row]'));
        ctx.assert(sameRow, 'la fila de secciones se reemplazó al cambiar de sección; solo debe cambiar el panel');
        ctx.assert((await visible(ctx, '[data-bots-section="providers"]').getAttribute('aria-current')) === 'true', 'Proveedores no queda marcada al abrirla');
        await checkStep(ctx, 'pestaña Proveedores');
      },
    },
    {
      name: 'S4: cada bot es una tarjeta con su nombre, su estado, la primera línea del prompt, su modelo y directorio, y Chat y Configurar',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const active = `Bot ui ${TAG} activo`;
        const paused = `Bot ui ${TAG} pausado`;
        await createBotWithPrompt(ctx, { name: active, prompt: 'Primera línea del prompt.\nSegunda línea que la tarjeta no muestra.' });
        await createBotWithPrompt(ctx, { name: paused, prompt: 'Otro prompt.', paused: true });

        await openBotList(ctx);
        await markDocument(ctx);
        const card = (name) => visible(ctx, '[data-bot]').filter({ has: ctx.page.getByRole('link', { name, exact: true }) });
        const text = await card(active).innerText();
        ctx.assert(text.includes('Activo'), `la tarjeta no muestra el estado Activo: ${text}`);
        ctx.assert(text.includes('Primera línea del prompt.'), `la tarjeta no muestra la primera línea del prompt: ${text}`);
        ctx.assert(!text.includes('Segunda línea que la tarjeta no muestra.'), 'la tarjeta muestra más de la primera línea del prompt');
        ctx.assert(text.includes(`${PROVIDER} · llama3`), `la tarjeta no muestra el modelo: ${text}`);
        ctx.assert(text.includes(WORKDIR), 'la tarjeta no muestra el directorio');
        ctx.assert((await card(active).getByRole('button', { name: 'Chat', exact: true }).count()) === 1, 'la tarjeta no tiene el botón Chat');
        ctx.assert((await card(active).getByRole('button', { name: 'Configurar', exact: true }).count()) === 1, 'la tarjeta no tiene el botón Configurar');
        const pausedText = await card(paused).innerText();
        ctx.assert(pausedText.includes('Pausado'), `la tarjeta del bot pausado no muestra Pausado: ${pausedText}`);
        await checkStep(ctx, 'tarjetas de la lista');

        // Chat opens the chat of the bot in the same tab (S4), and the tab row is there.
        await card(active).getByRole('button', { name: 'Chat', exact: true }).click();
        await visible(ctx, '[data-bot-chat]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'Chat desde la tarjeta');
      },
    },
    {
      name: 'S4: sin bots, la lista dice Aún no hay bots, con sus dos frases, Nuevo bot y Configurar proveedores',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        await clearBots(ctx);
        await openBotList(ctx);
        await markDocument(ctx);
        const empty = visible(ctx, '[data-bots-empty]');
        await empty.waitFor({ timeout: 10000 });
        const text = await empty.innerText();
        ctx.assert(text.includes('Aún no hay bots'), `el estado vacío no dice Aún no hay bots: ${text}`);
        ctx.assert(text.includes('Crea un bot y asígnale un directorio de trabajo.'), 'el estado vacío no dice cómo empezar');
        ctx.assert(text.includes('Antes necesitas un proveedor de chat.'), 'el estado vacío no dice qué necesita primero');
        ctx.assert((await empty.getByRole('button', { name: 'Nuevo bot', exact: true }).count()) === 1, 'el estado vacío no ofrece Nuevo bot');
        ctx.assert((await empty.getByRole('button', { name: 'Configurar proveedores', exact: true }).count()) === 1, 'el estado vacío no ofrece Configurar proveedores');
        // The list's head keeps its own Nuevo bot, so an empty list has the two (S4).
        ctx.assert((await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).count()) === 2, 'la cabecera de la lista no ofrece Nuevo bot');
        await checkStep(ctx, 'estado vacío');

        await empty.getByRole('button', { name: 'Configurar proveedores', exact: true }).click();
        await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'Configurar proveedores desde el estado vacío');

        await openBotList(ctx);
        await markDocument(ctx);
        await visible(ctx, '[data-bots-empty]').getByRole('button', { name: 'Nuevo bot', exact: true }).click();
        await visible(ctx, '[data-bot-editor]').waitFor({ timeout: 10000 });
        await checkStep(ctx, 'Nuevo bot desde el estado vacío');
      },
    },
    {
      name: 'S5: la página de un bot tiene ‹ Bots, su nombre, su estado y su modelo, y seis pestañas que cambian solo el panel',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `Bot ui ${TAG} pestañas`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
        await openBotList(ctx);
        await botLink(ctx, name).click();
        await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
        await markDocument(ctx);

        const header = visible(ctx, '[data-bot-header]');
        const headerText = await header.innerText();
        ctx.assert(headerText.includes('‹ Bots'), `la cabecera no ofrece ‹ Bots: ${headerText}`);
        ctx.assert((await header.locator('h1').innerText()).trim() === name, 'la cabecera no muestra el nombre del bot');
        ctx.assert(headerText.includes('Activo'), 'la cabecera no muestra el estado');
        ctx.assert(headerText.includes(`${PROVIDER} · llama3`), `la cabecera no muestra el modelo: ${headerText}`);

        const tabRow = visible(ctx, '[data-bot-tabs]');
        const labels = (await tabRow.locator('button').allInnerTexts()).map((text) => text.trim());
        const expected = BOT_TABS.map(([label]) => label);
        ctx.assert(JSON.stringify(labels) === JSON.stringify(expected), `las pestañas dicen "${labels.join(' · ')}"`);
        ctx.assert((await tabRow.getByRole('button', { name: 'Chat', exact: true }).getAttribute('aria-current')) === 'true', 'Chat no queda abierta al abrir el bot');
        await checkStep(ctx, 'cabecera y pestañas');

        // Each tab opens its panel in place: the same document, the header and the row kept (S5).
        await ctx.page.evaluate(() => { window.__tabRow = document.querySelector('[data-bot-tabs]'); });
        for (const [label, root] of BOT_TABS.slice(1)) {
          await tabRow.getByRole('button', { name: label, exact: true }).click();
          await visible(ctx, root).waitFor({ timeout: 10000 });
          ctx.assert((await tabRow.getByRole('button', { name: label, exact: true }).getAttribute('aria-current')) === 'true', `la pestaña ${label} no queda abierta`);
          await checkStep(ctx, `pestaña ${label}`);
        }
        const sameRow = await ctx.page.evaluate(() => window.__tabRow === document.querySelector('[data-bot-tabs]'));
        ctx.assert(sameRow, 'la fila de pestañas se reemplazó al cambiar de pestaña; solo debe cambiar el panel');

        // ‹ Bots answers the bots tab of the dock, which is still the list: the list comes back (S5).
        await header.getByRole('button', { name: '‹ Bots', exact: true }).click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await checkStep(ctx, '‹ Bots vuelve a la lista');
      },
    },
    {
      name: 'S2: con --glass-n bajo, el fondo de las pantallas de bots y sus tarjetas siguen opacos',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `Bot ui ${TAG} opaco`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
        await openBotList(ctx);
        // The glass look at its lowest setting: a translucent panel would show the page behind it.
        await ctx.page.evaluate(() => {
          document.documentElement.style.setProperty('--glass-n', '5');
          document.documentElement.style.setProperty('--glass-blur-px', '0px');
        });
        await markDocument(ctx);

        // Each screen paints a solid page and solid cards: the page colour and the surface colour, with alpha 1.
        const opaque = () => ctx.page.evaluate(() => {
          const probe = document.createElement('div');
          document.body.appendChild(probe);
          const colorOf = (value) => {
            probe.style.backgroundColor = value;
            return getComputedStyle(probe).backgroundColor;
          };
          const alphaOf = (rgb) => {
            const parts = rgb.match(/[\d.]+/g) || [];
            return parts.length === 4 ? Number(parts[3]) : 1;
          };
          const page = colorOf('var(--c-bg)');
          const surface = colorOf('var(--c-surface)');
          probe.remove();
          const shell = document.querySelector('[data-bots-shell]');
          if (!shell) return ['la pantalla no tiene la superficie de bots'];
          const problems = [];
          const shellColor = getComputedStyle(shell).backgroundColor;
          if (shellColor !== page || alphaOf(shellColor) !== 1) problems.push(`fondo ${shellColor}, debía ser ${page}`);
          for (const card of shell.querySelectorAll('.sidebar-card')) {
            if (card.offsetParent === null) continue;
            const color = getComputedStyle(card).backgroundColor;
            if (color !== surface || alphaOf(color) !== 1) problems.push(`tarjeta ${color}, debía ser ${surface}`);
          }
          return problems;
        });
        ctx.assert((await opaque()).length === 0, `la lista no es opaca: ${(await opaque()).join(' | ')}`);
        await checkStep(ctx, 'lista opaca');

        for (const label of ['Proveedores', 'Permisos', 'Búsqueda web']) {
          const section = { Proveedores: 'providers', Permisos: 'permissions', 'Búsqueda web': 'web' }[label];
          await visible(ctx, `[data-bots-section="${section}"]`).click();
          await visible(ctx, '[data-bots-shell]').waitFor({ timeout: 10000 });
          await ctx.page.waitForTimeout(150);
          const problems = await opaque();
          ctx.assert(problems.length === 0, `${label} no es opaca: ${problems.join(' | ')}`);
          await checkStep(ctx, `${label} opaca`);
        }

        await visible(ctx, '[data-bots-section="bots"]').click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await botLink(ctx, name).click();
        await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
        await ctx.page.waitForTimeout(150);
        const botProblems = await opaque();
        ctx.assert(botProblems.length === 0, `la página del bot no es opaca: ${botProblems.join(' | ')}`);
        await checkStep(ctx, 'página del bot opaca');
      },
    },
    {
      name: '390 px: las pantallas de bots caben sin desplazarse a los lados y con controles de 44 px',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        const name = `Bot ui ${TAG} movil`;
        await createBot(ctx, { name, provider: PROVIDER, workdir: WORKDIR });
        await setViewport(ctx, PHONE_390);
        try {
          await openBotList(ctx);
          await markDocument(ctx);
          await checkFit(ctx, 'lista en 390 px', '[data-bots-shell]');

          for (const [section, root] of [['providers', '[data-bots-providers]'], ['permissions', '[data-bots-permissions]'], ['web', '[data-bots-web]']]) {
            await visible(ctx, `[data-bots-section="${section}"]`).click();
            await visible(ctx, root).waitFor({ timeout: 10000 });
            await checkFit(ctx, `${section} en 390 px`, '[data-bots-shell]');
            await checkStep(ctx, `${section} en 390 px`);
          }

          await visible(ctx, '[data-bots-section="bots"]').click();
          await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
          await botLink(ctx, name).click();
          await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
          await checkFit(ctx, 'página del bot en 390 px', '[data-bots-shell]');
          for (const [label, root] of BOT_TABS.slice(1)) {
            await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: label, exact: true }).click();
            await visible(ctx, root).waitFor({ timeout: 10000 });
            await checkFit(ctx, `pestaña ${label} en 390 px`, '[data-bots-shell]');
          }
          await checkStep(ctx, 'pestañas en 390 px');
          await helpers.shot(ctx, 'bots-ui-390.png');
        } finally {
          await setViewport(ctx, DESKTOP);
        }
      },
    },
    {
      // Captures for the visual comparison with the artboard (design/bots-shell/01-bots.html). It checks nothing else: each
      // screen is saved at 1600 px and at 390 px, the list's empty state last, because it deletes the bots of the run.
      name: 'capturas: cada pantalla de bots a 1600 px y a 390 px, para compararla con el artboard',
      fn: async (ctx) => {
        await ensureProvider(ctx);
        for (const [width, height, tag] of [[1600, 1000, '1600'], [390, 844, '390']]) {
          await ctx.page.setViewportSize({ width, height });
          try {
            await openBotList(ctx);
            await ctx.page.waitForTimeout(300);
            await helpers.shot(ctx, `bots-ui-list-${tag}.png`);
            for (const [section, root, file] of [['providers', '[data-bots-providers]', 'providers'], ['permissions', '[data-bots-permissions]', 'permissions'], ['web', '[data-bots-web]', 'web']]) {
              await visible(ctx, `[data-bots-section="${section}"]`).click();
              await visible(ctx, root).waitFor({ timeout: 10000 });
              await ctx.page.waitForTimeout(300);
              await helpers.shot(ctx, `bots-ui-${file}-${tag}.png`);
            }
            await visible(ctx, '[data-bots-section="bots"]').click();
            await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
            await visible(ctx, '[data-bots-list] [data-bot] a').first().click();
            await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
            await visible(ctx, '[data-bot-chat]').waitFor({ timeout: 10000 });
            await ctx.page.waitForTimeout(300);
            await helpers.shot(ctx, `bots-ui-chat-${tag}.png`);
            await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
            await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
            await ctx.page.waitForTimeout(300);
            await helpers.shot(ctx, `bots-ui-settings-${tag}.png`);
          } finally {
            await ctx.page.setViewportSize(DESKTOP);
          }
        }
        await clearBots(ctx);
        for (const [width, height, tag] of [[1600, 1000, '1600'], [390, 844, '390']]) {
          await ctx.page.setViewportSize({ width, height });
          await openBotList(ctx);
          await visible(ctx, '[data-bots-empty]').waitFor({ timeout: 10000 });
          await ctx.page.waitForTimeout(300);
          await helpers.shot(ctx, `bots-ui-empty-${tag}.png`);
        }
        await ctx.page.setViewportSize(DESKTOP);
      },
    },
  ],
};

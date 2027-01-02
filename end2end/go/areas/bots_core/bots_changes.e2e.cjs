// end2end/go/areas/bots_core/bots_changes.e2e.cjs
// Go-mode e2e of the change history of a bot (odd/tasks/bots.md, T8b; S9, S10, S11). It covers every interaction and outcome of
// the screen: the entry from the bot's page, the empty state, the disclosure of the before and after states (mouse and keyboard),
// asking to undo, cancelling it (mouse and keyboard), undoing memory and skill changes (create, update, delete), the refusals
// (a change a later one touched, a change already undone from another tab, a bot deleted meanwhile), the limit of the listing,
// and the layout at 360 px and desktop. Every step asserts that the document was not reloaded, that no document navigation
// happened and that every swap is a morph. The stored state is read back through the server, not through the screen.
// Run it alone with `end2end/go/run_go.sh bots_changes`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const { chooseModel, MODEL_URL } = require('../../_bots_helpers.cjs');

const SHOT_DIR = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';
const BASE = process.env.SMOKE_BASE_URL;
const TAG = Date.now().toString();
const PROVIDER = `Proveedor cambios ${TAG}`;
const BOT = `Bot cambios ${TAG}`;
const LONG_BOT = `Bot largo ${TAG}`;
const GONE_BOT = `Bot borrado ${TAG}`;
// The bots' directory is a folder of the run's temporary directory. The bots never run in these tests.
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `bots-changes-e2e-${TAG}`);
// The memory text carries markup, so the escaping is checked on the same text the user typed.
const TEA = `<i>té</i> verde ${TAG}`;
const COFFEE = `Prefiere el café ${TAG}`;
const FIRST = `Dato A ${TAG}`;
const SECOND = `Dato B ${TAG}`;
const THIRD = `Dato C ${TAG}`;
// A skill name is lower case letters, digits, '_' and '-' (the domain's rule), so the name carries the tag in that shape.
const SKILL = `vinetas-${TAG}`;
const DELETABLE = `Recuerdo borrable ${TAG}`;
const SKILL_TEXT = `<b>Viñetas</b> cortas ${TAG}`;

// Document guard. The main frame's navigations are collected while the screen is in use; markDocument resets them and marks the
// document, and checkStep fails when the mark is gone, a navigation happened, or a swap inside the bots screens is a plain one.
const loads = [];
const botIds = {};

async function shot(ctx, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const file = path.join(SHOT_DIR, name);
  await ctx.page.screenshot({ path: file });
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
    for (const el of document.querySelectorAll('[data-bot-changes] [hx-swap], [data-bot-changes] [hx-swap-oob], [data-bot-memory] [hx-swap], [data-bot-skills] [hx-swap]')) {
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
const history = (ctx) => visible(ctx, '[data-bot-changes]');
const rows = (ctx) => visible(ctx, '[data-change]');
const rowWith = (ctx, text) => rows(ctx).filter({ hasText: text });
// An original change: an undo carries the earlier text too, in its before state, so it is told apart by its label.
const originalRow = (ctx, text) => rowWith(ctx, text).filter({ hasNotText: 'Deshace un cambio anterior' });
const createdRow = (ctx, text) => rowWith(ctx, text).filter({ hasText: 'Creada' });
const deletedRow = (ctx, text) => rowWith(ctx, text).filter({ hasText: 'Borrada' });
const undoButton = (row) => row.getByRole('button', { name: /^Deshacer…/ });
const confirmBox = (ctx) => history(ctx).locator('[data-change-confirm]');
const memoryRowOf = (ctx, text) => visible(ctx, '[data-memory]').filter({ hasText: text });

// Waits until the element with the focus carries the attribute the rule names: the focus moves after htmx settles the swap.
const waitForFocus = (ctx, attribute) => ctx.page.waitForFunction((name) => document.activeElement?.hasAttribute(name) === true, attribute, { timeout: 5000 });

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

const escapeText = (text) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
const countOf = (html, marker) => html.split(marker).length - 1;

async function storedMemories(ctx, botId) {
  return serverGet(ctx, `/bots/bot/${botId}/memory/screen`);
}

async function storedSkills(ctx, botId) {
  return serverGet(ctx, `/bots/bot/${botId}/skills/screen`);
}

async function storedChangeCount(ctx, botId) {
  return countOf(await serverGet(ctx, `/bots/bot/${botId}/changes/screen`), 'data-change="');
}

async function firstMemoryId(ctx, botId) {
  const match = (await storedMemories(ctx, botId)).match(/data-memory="([^"]+)"/);
  if (!match) throw new Error('el bot no tiene recuerdos');
  return match[1];
}

function idFromHref(href) {
  return decodeURIComponent(href.split('/').pop());
}

// Creates a local OpenAI-compatible provider. Nothing calls it: the bots only keep memories and skills in these tests.
async function createProvider(ctx, name) {
  await ctx.goto('/bots/providers');
  await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
  const form = visible(ctx, '[data-provider-editor]');
  await form.locator('input[name="name"]').fill(name);
  await form.locator('select[name="kind"]').selectOption('openai');
  await form.locator('select[name="credential"]').selectOption('api_key');
  // The fake model of end2end/fake_model.cjs: the bot form lists its models from this address.
  await form.locator('input[name="base_url"]').fill(MODEL_URL);
  await form.locator('input[name="secret"]').fill(`sk-e2e-${TAG}`);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Proveedor guardado.').first().waitFor({ timeout: 10000 });
}

// Creates a bot that uses the provider, from the bots list.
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
  await chooseModel(editor, 'chat_model', 'llama3');
  await editor.locator('input[name="workdir"]').fill(WORKDIR);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Bot creado.').first().waitFor({ timeout: 10000 });
}

// Opens one tab of a bot: a fresh load of the bots list (the one navigation of the step), then the bot's page and its tab, both
// by the app's own links. The document is marked before the links are used, so every click after the load is checked.
async function openBotTab(ctx, name, tab, screenSelector) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
  const link = visible(ctx, '[data-bot]').filter({ hasText: name }).getByRole('link', { name, exact: true });
  botIds[name] = idFromHref(await link.getAttribute('href'));
  await markDocument(ctx);
  // The name opens the bot's chat (S5); its tab row opens the tab.
  await link.click();
  await visible(ctx, '[data-bot-tabs]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: tab, exact: true }).click();
  await visible(ctx, screenSelector).waitFor({ timeout: 10000 });
  await checkStep(ctx, `abrir "${tab}" desde la página del bot`);
}

const openHistory = (ctx, name) => openBotTab(ctx, name, 'Historial', '[data-bot-changes]');
const openMemory = (ctx, name) => openBotTab(ctx, name, 'Conocimiento', '[data-bot-memory]');
const openSkills = (ctx, name) => openBotTab(ctx, name, 'Conocimiento', '[data-bot-skills]');

// Saves the memory the editor has open, with its text.
async function saveMemory(ctx, text) {
  const editor = visible(ctx, '[data-memory-editor]');
  await editor.locator('textarea[name="content"]').fill(text);
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
}

async function createMemory(ctx, text) {
  await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
  await saveMemory(ctx, text);
  await memoryRowOf(ctx, text.slice(0, 20)).waitFor({ timeout: 10000 });
}

async function editMemory(ctx, oldText, newText) {
  await memoryRowOf(ctx, oldText.slice(0, 20)).getByRole('button', { name: 'Editar', exact: true }).click();
  await saveMemory(ctx, newText);
  await memoryRowOf(ctx, newText.slice(0, 20)).waitFor({ timeout: 10000 });
}

// Waits for an outcome in the history. A missing notice shows what the status place holds.
async function expectNotice(ctx, text) {
  await history(ctx).locator('[data-changes-status]').getByText(text, { exact: false }).first().waitFor({ timeout: 10000 }).catch(async (error) => {
    const status = await ctx.page
      .evaluate(() => document.querySelector('[data-changes-status]')?.outerHTML.slice(0, 400) ?? 'no status place')
      .catch((failed) => `unreadable: ${failed.message}`);
    throw new Error(`no notice "${text}"; the status place holds ${status} (${error.message.split('\n')[0]})`);
  });
}

// Asks to undo a row, then confirms the question. The confirmation must be open when the step starts.
async function confirmUndo(ctx) {
  await history(ctx).locator('[data-change-undo]').click();
}

async function cancelUndo(ctx) {
  await history(ctx).locator('[data-change-cancel]').click();
  await confirmBox(ctx).waitFor({ state: 'detached', timeout: 10000 });
}

module.exports = {
  name: 'bots_changes',
  tests: [
    {
      name: 'preparación: el proveedor y los bots de la prueba',
      fn: async (ctx) => {
        watchDocument(ctx);
        await createProvider(ctx, PROVIDER);
        await createBot(ctx, BOT, PROVIDER);
        await createBot(ctx, LONG_BOT, PROVIDER);
        await createBot(ctx, GONE_BOT, PROVIDER);
      },
    },
    {
      name: 'historial: el bot sin cambios lo dice, y su entrada desde la página del bot abre el historial sin recargar',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        ctx.assert((await history(ctx).innerText()).includes('Aún no hay cambios'), 'el estado vacío no lo dice');
        ctx.assert((await rows(ctx).count()) === 0, 'el historial vacío lista cambios');
        await shot(ctx, 'changes-1-empty.png');
      },
    },
    {
      name: 'historial: crear y editar un recuerdo deja dos cambios con su autor, el más reciente primero, y el texto escapado',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openMemory(ctx, BOT);
        await createMemory(ctx, TEA);
        await checkStep(ctx, 'guardar el recuerdo');
        await editMemory(ctx, TEA, COFFEE);
        await checkStep(ctx, 'editar el recuerdo');

        await openHistory(ctx, BOT);
        ctx.assert((await rows(ctx).count()) === 2, `el historial debería tener 2 cambios y tiene ${await rows(ctx).count()}`);
        const newest = await rows(ctx).nth(0).innerText();
        ctx.assert(newest.includes('Memoria · Editada · Tú'), `el cambio más reciente no dice quién lo hizo: ${newest}`);
        ctx.assert(newest.includes(COFFEE), 'el resumen del cambio más reciente no muestra el texto que dejó');
        const oldest = await rows(ctx).nth(1).innerText();
        ctx.assert(oldest.includes('Memoria · Creada · Tú'), `el cambio más antiguo no es la creación: ${oldest}`);
        ctx.assert((await history(ctx).locator('i, b').count()) === 0, 'el markup del recuerdo se ha interpretado en el historial');
        await checkStep(ctx, 'mostrar el historial');
      },
    },
    {
      name: 'detalle: antes y después se pliegan por defecto y se abren y cierran con ratón y con teclado, con el texto escapado',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        const row = originalRow(ctx, COFFEE);
        const disclosure = row.locator('details');
        ctx.assert((await disclosure.evaluate((d) => d.open)) === false, 'el antes y después no empieza plegado');

        const summary = row.locator('summary').filter({ hasText: 'Ver antes y después' });
        await summary.click();
        ctx.assert((await disclosure.evaluate((d) => d.open)) === true, 'pedir el antes y después no lo despliega');
        const detail = (await row.innerText()).toLowerCase();
        // The headings are uppercase by style, and innerText returns the styled text: the words are compared without case.
        ctx.assert(detail.includes('antes') && detail.includes('después'), 'el detalle no muestra antes y después');
        ctx.assert((await row.innerText()).includes(`<i>té</i> verde ${TAG}`), 'el texto anterior no aparece tal cual, escapado');
        await checkStep(ctx, 'desplegar el antes y después con el ratón');
        await shot(ctx, 'changes-2-history-desktop.png');

        await summary.click();
        ctx.assert((await disclosure.evaluate((d) => d.open)) === false, 'volver a pedirlo no lo pliega');
        await checkStep(ctx, 'plegar el antes y después con el ratón');

        await summary.focus();
        await ctx.page.keyboard.press('Enter');
        ctx.assert((await disclosure.evaluate((d) => d.open)) === true, 'Enter no despliega el antes y después');
        await ctx.page.keyboard.press('Enter');
        ctx.assert((await disclosure.evaluate((d) => d.open)) === false, 'Enter no pliega el antes y después');
        await checkStep(ctx, 'desplegar y plegar con el teclado');

        const created = createdRow(ctx, TEA);
        await created.locator('summary').filter({ hasText: 'Ver antes y después' }).click();
        const createdText = await created.innerText();
        ctx.assert(createdText.includes('Nada: todavía no existía.'), 'un alta no dice que antes no había nada');
        await checkStep(ctx, 'desplegar el antes de un alta');
      },
    },
    {
      name: 'deshacer: pedir confirmación explica el efecto, lleva el foco a la pregunta y cancelar no cambia nada',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        await undoButton(originalRow(ctx, COFFEE)).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'pedir deshacer');
        const confirm = await confirmBox(ctx).innerText();
        ctx.assert(confirm.includes('¿Deshacer este cambio?'), 'la confirmación no pregunta');
        ctx.assert(confirm.includes('Vuelve el texto anterior.'), 'la confirmación no dice qué hace el deshacer');
        ctx.assert(confirm.includes('El deshacer queda registrado como un cambio nuevo'), 'la confirmación no dice que el deshacer queda registrado');
        await waitForFocus(ctx, 'data-change-confirm-question');
        await shot(ctx, 'changes-3-confirm-desktop.png');

        await cancelUndo(ctx);
        await waitForFocus(ctx, 'data-changes-heading');
        await checkStep(ctx, 'cancelar con el ratón');
        ctx.assert((await storedMemories(ctx, botIds[BOT])).includes(escapeText(COFFEE)), 'cancelar cambió la memoria');
        ctx.assert((await storedChangeCount(ctx, botIds[BOT])) === 2, 'cancelar añadió un cambio');
      },
    },
    {
      name: 'deshacer: con el teclado se pide, el orden de tabulación pasa a la acción, y se cancela sin cambios',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        await undoButton(originalRow(ctx, COFFEE)).focus();
        await ctx.page.keyboard.press('Enter');
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        await waitForFocus(ctx, 'data-change-confirm-question');
        await checkStep(ctx, 'pedir deshacer con el teclado');

        await ctx.page.keyboard.press('Tab');
        ctx.assert((await ctx.page.evaluate(() => document.activeElement?.hasAttribute('data-change-undo') === true)), 'Tab desde la pregunta no llega a "Deshacer este cambio"');
        await ctx.page.keyboard.press('Tab');
        ctx.assert((await ctx.page.evaluate(() => document.activeElement?.hasAttribute('data-change-cancel') === true)), 'Tab no llega a "Cancelar"');
        await ctx.page.keyboard.press('Enter');
        await confirmBox(ctx).waitFor({ state: 'detached', timeout: 10000 });
        await waitForFocus(ctx, 'data-changes-heading');
        await checkStep(ctx, 'cancelar con el teclado');
        ctx.assert((await storedChangeCount(ctx, botIds[BOT])) === 2, 'cancelar con el teclado añadió un cambio');
      },
    },
    {
      name: 'deshacer: restaura el texto anterior, queda como cambio nuevo, marca el original y no ofrece repetirlo',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        await undoButton(originalRow(ctx, COFFEE)).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        await confirmUndo(ctx);
        await expectNotice(ctx, 'Cambio deshecho.');
        await waitForFocus(ctx, 'data-changes-heading');
        await checkStep(ctx, 'deshacer la edición');

        const original = originalRow(ctx, COFFEE);
        ctx.assert((await original.getByText('Deshecho', { exact: true }).count()) === 1, 'el cambio deshecho no se marca como deshecho');
        ctx.assert((await undoButton(original).count()) === 0, 'un cambio deshecho ofrece volver a deshacer');
        ctx.assert((await rowWith(ctx, 'Deshace un cambio anterior').count()) === 1, 'el deshacer no queda registrado como cambio');
        ctx.assert((await history(ctx).locator('[data-changes-status]').getAttribute('role')) === 'status', 'el resultado no se anuncia como estado');

        const stored = await storedMemories(ctx, botIds[BOT]);
        ctx.assert(stored.includes(escapeText(TEA)), 'el texto anterior no volvió al almacén');
        ctx.assert(!stored.includes(escapeText(COFFEE)), 'el texto deshecho sigue en el almacén');
        ctx.assert((await storedChangeCount(ctx, botIds[BOT])) === 3, 'el deshacer no quedó registrado como cambio nuevo');
      },
    },
    {
      name: 'deshacer repetido: otra pestaña ya deshizo el cambio, la confirmación abierta lo explica y no toca el almacén',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        const created = createdRow(ctx, TEA);
        const changeId = await created.getAttribute('data-change');
        await undoButton(created).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'pedir deshacer la creación');

        // Another tab undoes the same change while this confirmation stays open.
        await serverPost(ctx, `/bots/bot/${botIds[BOT]}/changes/${changeId}/revert`);
        ctx.assert((await storedMemories(ctx, botIds[BOT])).includes('data-memory=') === false, 'la otra pestaña no quitó el recuerdo');
        const countBefore = await storedChangeCount(ctx, botIds[BOT]);

        await confirmUndo(ctx);
        await expectNotice(ctx, 'Este cambio ya se deshizo.');
        await checkStep(ctx, 'deshacer un cambio ya deshecho');
        ctx.assert((await storedMemories(ctx, botIds[BOT])).includes('data-memory=') === false, 'el deshacer repetido volvió a tocar el almacén');
        ctx.assert((await storedChangeCount(ctx, botIds[BOT])) === countBefore, 'el deshacer repetido registró un cambio');
        ctx.assert((await confirmBox(ctx).count()) === 0, 'la confirmación sigue abierta tras la respuesta');
      },
    },
    {
      name: 'deshacer rechazado: un cambio posterior tocó el recuerdo, el motivo se dice con claridad y no se reescribe nada',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openMemory(ctx, BOT);
        await createMemory(ctx, FIRST);
        await editMemory(ctx, FIRST, SECOND);
        await checkStep(ctx, 'preparar el recuerdo');

        await openHistory(ctx, BOT);
        await undoButton(createdRow(ctx, FIRST)).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        await confirmUndo(ctx);
        await expectNotice(ctx, 'Este elemento cambió después de este cambio.');
        await checkStep(ctx, 'deshacer con un cambio posterior');
        ctx.assert((await createdRow(ctx, FIRST).getByText('Deshecho', { exact: true }).count()) === 0, 'un cambio rechazado figura como deshecho');
        const stored = await storedMemories(ctx, botIds[BOT]);
        ctx.assert(stored.includes(escapeText(SECOND)), 'el texto posterior ya no está');
        ctx.assert(!stored.includes(escapeText(FIRST)), 'el deshacer rechazado restauró el texto del cambio');
      },
    },
    {
      name: 'deshacer rechazado: el recuerdo cambió en otra pestaña después de abrir la confirmación, y el deshacer se rechaza',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        await undoButton(originalRow(ctx, SECOND)).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        await checkStep(ctx, 'pedir deshacer antes del cambio en otra pestaña');

        const memoryId = await firstMemoryId(ctx, botIds[BOT]);
        await serverPost(ctx, `/bots/bot/${botIds[BOT]}/memory/save`, { memory_id: memoryId, content: THIRD });
        await confirmUndo(ctx);
        await expectNotice(ctx, 'Este elemento cambió después de este cambio.');
        await checkStep(ctx, 'deshacer tras un cambio en otra pestaña');
        ctx.assert((await storedMemories(ctx, botIds[BOT])).includes(escapeText(THIRD)), 'el deshacer rechazado pisó el cambio de la otra pestaña');
      },
    },
    {
      name: 'skills: crear y borrar una skill deja dos cambios de skill, con su estado antes y después',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openSkills(ctx, BOT);
        await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
        const form = visible(ctx, '[data-skill-editor]');
        await form.locator('input[name="name"]').fill(SKILL);
        await form.locator('input[name="description"]').fill('Usa viñetas');
        await form.locator('textarea[name="instructions"]').fill(SKILL_TEXT);
        await form.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Skill guardada.').first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'guardar la skill');

        await visible(ctx, `[data-skill="${SKILL}"]`).getByRole('button', { name: 'Eliminar', exact: true }).click();
        await visible(ctx, `[data-skill="${SKILL}"]`).waitFor({ state: 'detached', timeout: 10000 });
        await checkStep(ctx, 'borrar la skill');
        ctx.assert((await storedSkills(ctx, botIds[BOT])).includes(`data-skill="${SKILL}"`) === false, 'la skill borrada sigue en el almacén');
      },
    },
    {
      name: 'skills: el historial muestra el borrado con su estado antes y "nada" después, y deshacerlo la restaura',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        ctx.assert((await deletedRow(ctx, SKILL).count()) === 1, 'el borrado de la skill no aparece en el historial');
        ctx.assert((await createdRow(ctx, SKILL).count()) === 1, 'la creación de la skill no aparece en el historial');
        const deleted = deletedRow(ctx, SKILL);
        await deleted.locator('summary').filter({ hasText: 'Ver antes y después' }).click();
        const detail = await deleted.innerText();
        ctx.assert(detail.includes('Skill · Borrada · Tú'), `el borrado no dice qué era ni quién lo hizo: ${detail}`);
        ctx.assert(detail.includes(`<b>Viñetas</b> cortas ${TAG}`), 'las instrucciones de la skill no se muestran tal cual, escapadas');
        ctx.assert(detail.toLowerCase().includes('nada: ya no existe.'), 'el después de un borrado no dice que ya no existe');
        await checkStep(ctx, 'ver el borrado de la skill');

        await undoButton(deleted).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        ctx.assert((await confirmBox(ctx).innerText()).includes('Vuelve lo que borró este cambio'), 'la confirmación no dice qué vuelve');
        await confirmUndo(ctx);
        await expectNotice(ctx, 'Cambio deshecho.');
        await checkStep(ctx, 'deshacer el borrado de la skill');
        ctx.assert((await storedSkills(ctx, botIds[BOT])).includes(`data-skill="${SKILL}"`), 'la skill no volvió tras deshacer su borrado');

        // The undo of the deletion is a creation too: the original creation is the row that does not say it undoes a change.
        await undoButton(createdRow(ctx, SKILL).filter({ hasNotText: 'Deshace un cambio anterior' })).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        ctx.assert((await confirmBox(ctx).innerText()).includes('Se quita lo que creó este cambio.'), 'la confirmación no dice qué se quita');
        await confirmUndo(ctx);
        await expectNotice(ctx, 'Cambio deshecho.');
        await checkStep(ctx, 'deshacer la creación de la skill');
        ctx.assert((await storedSkills(ctx, botIds[BOT])).includes(`data-skill="${SKILL}"`) === false, 'la skill no se quitó al deshacer su creación');
      },
    },
    {
      name: 'memoria: borrar un recuerdo queda en el historial y se puede restaurar',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openMemory(ctx, BOT);
        await createMemory(ctx, DELETABLE);
        await memoryRowOf(ctx, DELETABLE).getByRole('button', { name: 'Eliminar', exact: true }).click();
        await memoryRowOf(ctx, DELETABLE).waitFor({ state: 'detached', timeout: 10000 });
        await checkStep(ctx, 'borrar el recuerdo');

        await openHistory(ctx, BOT);
        const deleted = deletedRow(ctx, DELETABLE);
        ctx.assert((await deleted.count()) === 1, 'el borrado del recuerdo no aparece en el historial');
        ctx.assert((await deleted.innerText()).includes('Memoria · Borrada · Tú'), 'el borrado no dice que lo hizo el usuario');
        await undoButton(deleted).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });
        await confirmUndo(ctx);
        await expectNotice(ctx, 'Cambio deshecho.');
        await checkStep(ctx, 'deshacer el borrado del recuerdo');
        ctx.assert((await storedMemories(ctx, botIds[BOT])).includes(escapeText(DELETABLE)), 'el recuerdo no volvió tras deshacer su borrado');
      },
    },
    {
      name: 'historial largo: muestra solo los 50 cambios más recientes y lo dice',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openMemory(ctx, LONG_BOT);
        const id = botIds[LONG_BOT];
        for (let i = 1; i <= 51; i += 1) {
          await serverPost(ctx, `/bots/bot/${id}/memory/save`, { content: `Recuerdo ${i} ${TAG}` });
        }
        await openHistory(ctx, LONG_BOT);
        ctx.assert((await rows(ctx).count()) === 50, `deberían verse 50 cambios y se ven ${await rows(ctx).count()}`);
        ctx.assert((await history(ctx).innerText()).includes('Solo se muestran los 50 cambios más recientes.'), 'el historial largo no dice que solo muestra 50');
        await checkStep(ctx, 'mostrar el historial largo');
      },
    },
    {
      name: 'bot borrado: el deshacer que quedó abierto lo dice sin error técnico',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openMemory(ctx, GONE_BOT);
        await serverPost(ctx, `/bots/bot/${botIds[GONE_BOT]}/memory/save`, { content: `Recuerdo borrado ${TAG}` });
        await openHistory(ctx, GONE_BOT);
        await undoButton(rows(ctx).first()).click();
        await confirmBox(ctx).waitFor({ timeout: 10000 });

        // The bot is deleted in another tab while the confirmation stays open.
        await serverPost(ctx, `/bots/bot/${botIds[GONE_BOT]}/delete`);
        await confirmUndo(ctx);
        await expectNotice(ctx, 'Este bot ya no existe.');
        await checkStep(ctx, 'deshacer con el bot borrado');
        ctx.assert((await history(ctx).innerText()).includes('bot not found') === false, 'se muestra el error técnico del almacén');
      },
    },
    {
      name: 'historial: en 360 px no hay desplazamiento lateral, los botones tienen 44 px y la confirmación cabe',
      fn: async (ctx) => {
        watchDocument(ctx);
        await ctx.page.setViewportSize({ width: 360, height: 780 });
        try {
          await openHistory(ctx, BOT);
          await ctx.page.waitForTimeout(300);
          const overflow = await ctx.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          ctx.assert(overflow <= 0, `la pantalla de 360 px se desplaza ${overflow} px a los lados`);
          const small = [];
          const buttons = history(ctx).locator('button:visible');
          const count = await buttons.count();
          for (let i = 0; i < count; i += 1) {
            const box = await buttons.nth(i).boundingBox();
            if (box && box.height < 43.5) small.push(`${(await buttons.nth(i).innerText()).trim()} ${Math.round(box.height)}px`);
          }
          ctx.assert(small.length === 0, `botones menores de 44 px: ${small.join(', ')}`);
          await shot(ctx, 'changes-4-history-mobile-360.png');

          const target = rows(ctx).filter({ hasText: 'Deshacer…' }).first();
          await undoButton(target).click();
          await confirmBox(ctx).waitFor({ timeout: 10000 });
          await waitForFocus(ctx, 'data-change-confirm-question');
          const confirmOverflow = await ctx.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          ctx.assert(confirmOverflow <= 0, `la confirmación en 360 px se desplaza ${confirmOverflow} px a los lados`);
          const confirmSmall = [];
          const confirmButtons = confirmBox(ctx).locator('button:visible');
          for (let i = 0; i < await confirmButtons.count(); i += 1) {
            const box = await confirmButtons.nth(i).boundingBox();
            if (box && box.height < 43.5) confirmSmall.push(`${Math.round(box.height)}px`);
          }
          ctx.assert(confirmSmall.length === 0, `botones de la confirmación menores de 44 px: ${confirmSmall.join(', ')}`);
          await checkStep(ctx, 'confirmar en 360 px');
          await shot(ctx, 'changes-5-confirm-mobile-360.png');
          await cancelUndo(ctx);
          await checkStep(ctx, 'cancelar en 360 px');
        } finally {
          await ctx.page.setViewportSize({ width: 1440, height: 860 });
        }
      },
    },
    {
      name: 'historial: ninguna acción usa un swap plano ni recarga la página en todo el recorrido',
      fn: async (ctx) => {
        watchDocument(ctx);
        await openHistory(ctx, BOT);
        const swaps = await ctx.page.evaluate(() => {
          const root = document.querySelector('[data-bot-changes]');
          const found = [];
          for (const el of [root, ...root.querySelectorAll('[hx-swap], [hx-swap-oob]')]) {
            if (el.hasAttribute('hx-swap')) found.push(['swap', el.getAttribute('hx-swap')]);
            if (el.hasAttribute('hx-swap-oob')) found.push(['oob', el.getAttribute('hx-swap-oob')]);
          }
          return found;
        });
        const plain = swaps.filter(([kind, style]) => (kind === 'oob' ? style !== 'morph' : !(style.startsWith('morph:') || style === 'none')));
        ctx.assert(plain.length === 0, `la pantalla tiene swaps planos: ${JSON.stringify(plain)}`);
        await checkStep(ctx, 'revisar los swaps de la pantalla');
      },
    },
  ],
};

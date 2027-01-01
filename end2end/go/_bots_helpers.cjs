// end2end/go/_bots_helpers.cjs
// Helpers shared by the bots Go-mode suites (odd/tasks/bots.md, T9a; S14, S10). The runner skips files that start with "_",
// so this file is not a suite. Every check reads what the browser shows, or the stored state through the server with the
// same cookie context; a helper changes the page only through the actions a test performs on the screens.
//
// The document guard (markDocument, checkStep) is the one the chat suite uses: a marker on window, the main frame's
// navigations, and the swaps inside the bots screens, which must all be morphs. A test marks the document after its first
// load, and checkStep after every interaction, so a full reload anywhere in the path fails the test.
const fs = require('fs');
const path = require('path');

const SHOT_DIR = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';
const BASE = process.env.SMOKE_BASE_URL;
const MODEL_URL = process.env.IWF_E2E_MODEL_URL;
const MODEL_CONTROL = process.env.IWF_E2E_MODEL_CONTROL_URL;

const DESKTOP = { width: 1440, height: 860 };
const PHONE = { width: 360, height: 780 };

// The roots of the bots screens: inside them every hx-swap must be a morph (or none), and no swap may be out of band plain.
const BOTS_ROOTS = [
  '[data-bots-list]', '[data-bots-providers]', '[data-bots-web]', '[data-bots-permissions]', '[data-bot-detail]',
  '[data-bot-memory]', '[data-bot-skills]', '[data-bot-schedules]', '[data-bot-changes]', '[data-bot-chat]',
].join(', ');

const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// The visible copy of an element: the dock keeps the tabs that were open, hidden.
const visible = (ctx, selector) => ctx.page.locator(`${selector}:visible`);

// The navigations of the main frame, per page: a page is watched once.
const navigations = new WeakMap();

// A server answer that makes htmx reload the document (HX-Redirect, HX-Refresh, HX-Location) is a navigation too: it is recorded.
function watchDocument(ctx) {
  if (navigations.has(ctx.page)) return navigations.get(ctx.page);
  const loads = [];
  navigations.set(ctx.page, loads);
  ctx.page.on('request', (request) => {
    if (request.isNavigationRequest() && request.frame() === ctx.page.mainFrame()) loads.push(request.url());
  });
  ctx.page.on('response', (response) => {
    const headers = response.headers();
    for (const name of ['hx-redirect', 'hx-refresh', 'hx-location']) {
      if (headers[name] !== undefined) loads.push(`${name}: ${headers[name]} (${response.url()})`);
    }
  });
  return loads;
}

// markDocument marks the document and forgets earlier navigations. Call it after the page's own first load.
async function markDocument(ctx) {
  watchDocument(ctx).length = 0;
  await ctx.page.evaluate(() => { window.__iwfSameDocument = 'kept'; });
}

// checkStep fails when the marker is gone (the document was reloaded), a navigation happened, or a swap inside a bots screen
// is not a morph. The label names the step in the failure.
async function checkStep(ctx, label) {
  const loads = watchDocument(ctx);
  const marker = await ctx.page.evaluate(() => window.__iwfSameDocument).catch(() => 'unreadable');
  ctx.assert(marker === 'kept', `${label}: la página se recargó`);
  ctx.assert(loads.length === 0, `${label}: hubo navegaciones de documento: ${loads.join(', ')}`);
  const plain = await ctx.page.evaluate((roots) => {
    const found = [];
    for (const root of document.querySelectorAll(roots)) {
      for (const el of [root, ...root.querySelectorAll('[hx-swap], [hx-swap-oob]')]) {
        const swap = el.getAttribute('hx-swap');
        const oob = el.getAttribute('hx-swap-oob');
        if (swap !== null && !(swap.startsWith('morph:') || swap === 'none')) found.push(`swap ${swap}`);
        if (oob !== null && oob !== 'morph') found.push(`oob ${oob}`);
      }
    }
    return found;
  }, BOTS_ROOTS);
  ctx.assert(plain.length === 0, `${label}: hay swaps planos: ${plain.join(', ')}`);
}

// setViewport resizes the page and waits for the layout to settle. A phone is 360 px wide.
async function setViewport(ctx, size) {
  await ctx.page.setViewportSize(size);
  await delay(250);
}

// checkFit fails when the page scrolls sideways or a visible button or tab link of the root is smaller than 44 px tall.
// The phone is the size where a control must be easy to touch; desktop is checked with the same rule when a test asks.
async function checkFit(ctx, label, root) {
  const overflow = await ctx.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  ctx.assert(overflow <= 0, `${label}: la pantalla se desplaza ${overflow} px a los lados`);
  const controls = visible(ctx, root).locator('button:visible, a[role="button"]:visible');
  const count = await controls.count();
  const small = [];
  for (let i = 0; i < count; i += 1) {
    const box = await controls.nth(i).boundingBox();
    if (box && box.height < 43.5) small.push(`${(await controls.nth(i).innerText()).trim() || '(sin texto)'} ${Math.round(box.height)}px`);
  }
  ctx.assert(small.length === 0, `${label}: controles menores de 44 px: ${small.join(', ')}`);
}

// screenProblems is the visible error text of the bots screens: the place where a refused action says why it was refused.
async function screenProblems(ctx) {
  return ctx.page.evaluate((roots) => [...document.querySelectorAll(`:is(${roots}) .text-error`)]
    .filter((el) => el.offsetParent !== null)
    .map((el) => el.innerText.trim())
    .join(' | '), BOTS_ROOTS);
}

// waitNotice waits for a notice of a bots screen. When it does not come, the error says what the screen shows instead.
async function waitNotice(ctx, text, timeout = 10000) {
  try {
    await ctx.page.getByText(text).first().waitFor({ timeout });
  } catch (error) {
    throw new Error(`no aparece "${text}"; la pantalla dice: ${(await screenProblems(ctx)) || '(nada)'}`);
  }
}

// settle waits until no htmx request is in flight. A tab's swap can still be on its way when its panel is already visible (the
// bot's chat is the first tab, so it is visible before its own click lands); a test that types or clicks next would race with it.
async function settle(ctx, timeout = 10000) {
  await waitFor(async () => (await ctx.page.evaluate(() => document.querySelectorAll('.htmx-request').length)) === 0, 'hay peticiones sin terminar en la página', timeout);
}

// waitFor polls a condition on the page until it holds, for the answers that arrive by a morph.
async function waitFor(check, message, timeout = 10000) {
  const deadline = Date.now() + timeout;
  for (;;) {
    if (await check()) return;
    if (Date.now() > deadline) throw new Error(message);
    await delay(100);
  }
}

// screenshot saves a page capture under the run's screenshot directory.
async function shot(ctx, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const file = path.join(SHOT_DIR, name);
  await ctx.page.screenshot({ path: file });
  console.log(`screenshot: ${file}`);
}

// setConfirm answers the next in-page confirmation the way the test needs: 'accept', 'reject' or 'manual'. The harness
// resets it to 'accept' on every navigation.
async function setConfirm(ctx, mode) {
  await ctx.page.evaluate((value) => { window.__iwfConfirm = value; }, mode);
}

// serverGet reads a page of the server with the same cookies, without changing the screen.
async function serverGet(ctx, pathname) {
  const response = await ctx.page.request.get(`${BASE}${pathname}`);
  return response.text();
}

// createProvider saves a provider, from its screen, and waits for the notice. The key is typed and never shown again.
async function createProvider(ctx, { name, kind = 'openai', credential = 'api_key', baseURL = MODEL_URL, secret = '' }) {
  await ctx.goto('/bots/providers');
  await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
  const form = visible(ctx, '[data-provider-editor]');
  await form.locator('input[name="name"]').fill(name);
  await form.locator('select[name="kind"]').selectOption(kind);
  // A Claude Code provider signs in through its CLI: the credential and the base URL are hidden for it (the editor offers none).
  if (kind !== 'claude-code') {
    await form.locator('select[name="credential"]').selectOption(credential);
    await form.locator('input[name="base_url"]').fill(baseURL);
    if (secret) await form.locator('input[name="secret"]').fill(secret);
  }
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Proveedor guardado.');
}

// openBotList opens the bots list by a load of the page.
async function openBotList(ctx) {
  await ctx.goto('/bots');
  await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
}

// botLink is the link of a bot in the list.
// The dock also shows an open bot as a tab with its name: the link is looked up in the list only.
const botLink = (ctx, name) => visible(ctx, '[data-bots-list] [data-bot]').filter({ hasText: name }).getByRole('link', { name, exact: true });

// idFromHref returns the last segment of an address, decoded.
function idFromHref(href) {
  return decodeURIComponent(href.split('/').pop());
}

// chooseModel picks a model of a model select of the editor (chat_model or embedding_model). The select is filled with the models
// of the chosen provider, which arrive after the provider is chosen: the option is waited for, so the pick never races the list.
async function chooseModel(editor, name, model) {
  const select = editor.locator(`select[name="${name}"]`);
  await select.locator(`option[value="${model}"]`).waitFor({ state: 'attached', timeout: 10000 });
  await select.selectOption(model);
}

// fillBotEditor fills the bot editor that is on the screen. Only the fields given are changed.
async function fillBotEditor(ctx, values) {
  const editor = visible(ctx, '[data-bot-editor]');
  // htmx binds the attributes of a swapped editor when the swap settles; a provider picked before that asks for no models.
  await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
  if (values.name !== undefined) await editor.locator('input[name="name"]').fill(values.name);
  if (values.prompt !== undefined) await editor.locator('textarea[name="system_prompt"]').fill(values.prompt);
  if (values.provider !== undefined) await editor.locator('select[name="chat_provider"]').selectOption({ label: values.provider });
  if (values.model !== undefined) await chooseModel(editor, 'chat_model', values.model);
  if (values.effort !== undefined) await editor.locator('select[name="effort"]').selectOption(values.effort);
  if (values.embeddingProvider !== undefined) {
    // The option is picked by its value (the provider id) found through its label: selecting the label directly did not match
    // the embedding select in the run that found it.
    const select = editor.locator('select[name="embedding_provider"]');
    const value = values.embeddingProvider === '' ? '' : await select.locator('option', { hasText: values.embeddingProvider }).first().getAttribute('value');
    await select.selectOption(value);
  }
  // With Ninguno there is no embeddings model to choose.
  if (values.embeddingModel !== undefined && values.embeddingProvider !== '') await chooseModel(editor, 'embedding_model', values.embeddingModel);
  if (values.workdir !== undefined) await editor.locator('input[name="workdir"]').fill(values.workdir);
  if (values.status !== undefined) await editor.locator('select[name="status"]').selectOption(values.status);
  for (const toolset of values.toolsets || []) await editor.locator(`input[name="toolsets"][value="${toolset.value}"]`).setChecked(toolset.on);
  return editor;
}

// createBot creates a bot from the list. The toolsets are the ones on (memory by default) or off.
// The model is chosen from the provider the form lists models from (modelFrom, the bot's own provider by default). A provider that
// cannot list its models (a dead one) takes the model chosen from modelFrom: the form keeps a model its provider does not list.
async function createBot(ctx, { name, provider, workdir, model = 'llama3', effort, toolsets = [{ value: 'memory', on: true }], modelFrom = provider }) {
  await openBotList(ctx);
  await newBotButton(ctx).click();
  const editor = await fillBotEditor(ctx, { name, prompt: `Responde breve (${name}).`, provider: modelFrom, model, effort, workdir, toolsets });
  if (provider !== modelFrom) await editor.locator('select[name="chat_provider"]').selectOption({ label: provider });
  await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Bot creado.');
  await botLink(ctx, name).waitFor({ timeout: 10000 });
  return idFromHref(await botLink(ctx, name).getAttribute('href'));
}

// newBotButton is the "+ Nuevo bot" button of the list's head. An empty list shows a second one in its empty state (S4), so
// the head's button is the first match.
const newBotButton = (ctx) => visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first();

// openBot opens a bot's settings from the list. The bot's name opens its page in a dock tab of its own (S5), so the list tab keeps
// its state; the page's settings tab is the bot form (S8). The list is loaded first, so the document is a fresh load of it.
async function openBot(ctx, name) {
  await openBotList(ctx);
  const id = idFromHref(await botLink(ctx, name).getAttribute('href'));
  await botLink(ctx, name).click();
  await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
  await visible(ctx, '[data-bot-detail]').waitFor({ timeout: 10000 });
  return id;
}

// openBotTab opens one of the bot's tabs from its page, by its name in the tab row (S5), and waits for the panel's root.
async function openBotTab(ctx, label, root) {
  await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: label, exact: true }).click();
  await visible(ctx, root).waitFor({ timeout: 10000 });
  await settle(ctx);
}

// botRows reads the bots the list shows, with their names and ids, from the list that is on the screen.
async function botRows(ctx) {
  return visible(ctx, '[data-bots-list] [data-bot]').evaluateAll((items) => items.map((item) => {
    const link = item.querySelector('a');
    return { name: link?.textContent.trim() || '', href: link?.getAttribute('href') || '' };
  })).then((rows) => rows.map((row) => ({ name: row.name, id: idFromHref(row.href) })));
}

// removeBot deletes a bot with the route its page's Eliminar button posts to, without opening the page. It is cleanup for a test
// that needs the list empty, not what the test checks: a bot that cannot be deleted (a chat or a run in progress) answers with
// its reason and stays. It returns whether the bot is gone.
async function removeBot(ctx, id) {
  const response = await ctx.page.request.post(`${BASE}/bots/bot/${encodeURIComponent(id)}/delete`);
  return (await response.text()).includes('Bot eliminado.');
}

// modelCalls is how many chat calls the fake model served: a refused message must not reach it.
async function modelCalls() {
  const response = await fetch(`${MODEL_CONTROL}/_requests`);
  return (await response.json()).chat;
}

// modelPosts is how many POST /probe calls reached the fake model: a POST that was held must not reach it.
async function modelPosts() {
  const response = await fetch(`${MODEL_CONTROL}/_posts`);
  return (await response.json()).posts;
}

module.exports = {
  BASE,
  MODEL_URL,
  DESKTOP,
  PHONE,
  BOTS_ROOTS,
  delay,
  visible,
  watchDocument,
  markDocument,
  checkStep,
  setViewport,
  checkFit,
  waitFor,
  settle,
  waitNotice,
  screenProblems,
  shot,
  setConfirm,
  serverGet,
  createProvider,
  openBotList,
  botLink,
  idFromHref,
  fillBotEditor,
  chooseModel,
  createBot,
  newBotButton,
  openBot,
  openBotTab,
  botRows,
  removeBot,
  modelCalls,
  modelPosts,
};

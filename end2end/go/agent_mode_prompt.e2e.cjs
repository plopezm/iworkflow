// end2end/go/agent_mode_prompt.e2e.cjs
// First-run prompt of the default agent mode. It is asked once, after the language, while no mode is stored
// in SQLite (app_preferences, key default_agent_mode). The choice lives only in SQLite: no cookie and no
// browser storage. Each case deletes the stored row to start from "never chosen", then answers the dialog
// (desktop 1440x860 and phone 390x844) and checks the row, the reload and the Settings card.
// Screenshots go to SMOKE_SCREENSHOT_DIR. The suite runs in Spanish; the case that stores Terminal puts Chat
// back in a finally block so the other suites keep their default.
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');

const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, 'agent-mode-prompt-shots');
const DESKTOP = { width: 1440, height: 860 };
const PHONE = { width: 390, height: 844 };
const MIN_TOUCH = 44;
const DIALOG = '#agent-mode-prompt';
const PROMPT_REQUEST = '/preferences/agent-mode/prompt';

// The SQLite file of the server (run_go.sh exports it). Reads and deletes go through the stdlib sqlite3
// module, so no extra dependency is needed.
function dbPath() {
  const file = process.env.IWF_E2E_DB_PATH;
  if (!file) throw new Error('IWF_E2E_DB_PATH is not set: run this suite through end2end/go/run_go.sh');
  return file;
}

const SQLITE_SCRIPT = [
  'import sqlite3, sys',
  'db = sqlite3.connect(sys.argv[1], timeout=10)',
  'action = sys.argv[2]',
  'if action == "delete":',
  '    db.execute("DELETE FROM app_preferences WHERE key = ?", ("default_agent_mode",))',
  '    db.commit()',
  'else:',
  '    row = db.execute("SELECT value FROM app_preferences WHERE key = ?", ("default_agent_mode",)).fetchone()',
  '    print("" if row is None else row[0])',
].join('\n');

function sqlite(action) {
  return execFileSync('python3', ['-I', '-c', SQLITE_SCRIPT, dbPath(), action], { encoding: 'utf8' }).trim();
}

// The row is absent until a mode is chosen; the empty string means "never chosen".
const storedMode = () => sqlite('read');
const forgetMode = () => sqlite('delete');

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file, fullPage: false });
  console.log(`  📸 ${file}`);
  return file;
}

// Opens the app on the first page and waits until the prompt has been asked for and drawn.
async function openFirstRun(ctx) {
  const asked = ctx.page.waitForResponse((r) => r.url().includes(PROMPT_REQUEST) && r.request().method() === 'GET');
  await ctx.goto('/');
  await asked;
  await ctx.page.locator(DIALOG).waitFor({ timeout: 10000 });
}

// Reloads and waits for the prompt request of the reload: the dialog must not come back.
async function reloadAndExpectNoPrompt(ctx) {
  const asked = ctx.page.waitForResponse((r) => r.url().includes(PROMPT_REQUEST) && r.request().method() === 'GET');
  await ctx.page.reload({ waitUntil: 'domcontentloaded' });
  await asked;
  await ctx.page.waitForTimeout(300);
  ctx.assert((await ctx.page.locator(DIALOG).count()) === 0, 'the prompt must not come back after the choice');
}

async function cardOf(ctx, mode) {
  const name = mode === 'terminal' ? /^Terminal/ : /^Chat/;
  return ctx.page.locator(DIALOG).getByRole('button', { name });
}

// Every card must be fully inside the phone viewport and reachable with a finger.
async function assertPhoneCard(ctx, card, label) {
  await card.scrollIntoViewIfNeeded();
  const box = await card.boundingBox();
  ctx.assert(box, `${label} is not rendered`);
  ctx.assert(box.x >= 0 && box.x + box.width <= PHONE.width + 0.5, `${label} overflows the phone width: x=${box.x} w=${box.width}`);
  ctx.assert(box.height >= MIN_TOUCH - 0.5, `${label} is ${Math.round(box.height)}px high, under ${MIN_TOUCH}px`);
}

async function assertNoHorizontalOverflow(ctx) {
  const overflow = await ctx.page.evaluate(() => ({
    scroll: document.documentElement.scrollWidth,
    inner: window.innerWidth,
  }));
  ctx.assert(overflow.scroll <= overflow.inner, `horizontal overflow: scrollWidth ${overflow.scroll} > innerWidth ${overflow.inner}`);
}

// Reads the stored mode in the Settings card (Recursos), the way the user sees it.
async function settingsModeShows(ctx, value) {
  await ctx.goto('/settings');
  await ctx.page.locator('#settings-page').getByRole('tab', { name: 'Recursos', exact: true }).click();
  const select = ctx.page.locator('#default-agent-mode');
  await select.waitFor({ timeout: 10000 });
  return select.inputValue().then((v) => v === value);
}

// Restores Chat through the Settings card, the same way a user would, and waits for the card to show it.
async function restoreChat(ctx) {
  await ctx.goto('/settings');
  await ctx.page.locator('#settings-page').getByRole('tab', { name: 'Recursos', exact: true }).click();
  const select = ctx.page.locator('#default-agent-mode');
  await select.waitFor({ timeout: 10000 });
  await select.selectOption('chat');
  await ctx.page.waitForFunction(() => document.querySelector('#default-agent-mode')?.value === 'chat', null, { timeout: 10000 });
}

// The choice must live only in SQLite: no agent cookie, and no browser storage key that names the agent mode.
async function assertNoBrowserState(ctx) {
  const cookies = await ctx.page.context().cookies();
  ctx.assert(!cookies.some((c) => c.name === 'iw-agent-mode'), 'an iw-agent-mode cookie must not be set');
  const keys = await ctx.page.evaluate(() => [
    ...Object.keys(localStorage),
    ...Object.keys(sessionStorage),
  ]);
  const agentKeys = keys.filter((k) => /agent/i.test(k));
  ctx.assert(agentKeys.length === 0, `browser storage must not hold the agent mode: ${agentKeys.join(', ')}`);
}

module.exports = {
  name: 'agent_mode_prompt',
  tests: [
    {
      name: 'first run: the dialog offers Chat and Terminal on desktop and phone; Terminal is stored in SQLite only',
      fn: async (ctx) => {
        forgetMode();
        try {
          await openFirstRun(ctx);
          ctx.assert((await ctx.page.locator(DIALOG).getByRole('button').count()) === 2, 'the dialog must offer two cards');
          ctx.assert(
            (await ctx.page.locator(DIALOG).getByText('Puedes cambiarlo más adelante en Configuración > Recursos.').count()) === 1,
            'the dialog must say it can be changed later in Configuración > Recursos',
          );
          await shot(ctx, 'agent-mode-prompt-desktop');

          await ctx.page.setViewportSize(PHONE);
          await ctx.page.locator(DIALOG).waitFor();
          await assertPhoneCard(ctx, await cardOf(ctx, 'chat'), 'the Chat card');
          await assertPhoneCard(ctx, await cardOf(ctx, 'terminal'), 'the Terminal card');
          await assertNoHorizontalOverflow(ctx);
          await shot(ctx, 'agent-mode-prompt-mobile');

          await (await cardOf(ctx, 'terminal')).click();
          await ctx.page.locator(DIALOG).waitFor({ state: 'detached', timeout: 10000 });
          ctx.assert(storedMode() === 'terminal', `SQLite must hold terminal, holds "${storedMode()}"`);
          await assertNoBrowserState(ctx);

          await reloadAndExpectNoPrompt(ctx);

          await ctx.page.setViewportSize(DESKTOP);
          ctx.assert(await settingsModeShows(ctx, 'terminal'), 'Configuración > Recursos must show Terminal');
        } finally {
          await ctx.page.setViewportSize(DESKTOP);
          await restoreChat(ctx);
        }
        ctx.assert(storedMode() === 'chat', 'Chat must be back after the case');
      },
    },
    {
      name: 'first run: choosing Chat is stored in SQLite and the prompt does not come back',
      fn: async (ctx) => {
        forgetMode();
        await openFirstRun(ctx);
        await (await cardOf(ctx, 'chat')).click();
        await ctx.page.locator(DIALOG).waitFor({ state: 'detached', timeout: 10000 });
        ctx.assert(storedMode() === 'chat', `SQLite must hold chat, holds "${storedMode()}"`);
        await assertNoBrowserState(ctx);
        await reloadAndExpectNoPrompt(ctx);
      },
    },
  ],
};

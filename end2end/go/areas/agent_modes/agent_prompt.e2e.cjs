// end2end/go/areas/agent_modes/agent_prompt.e2e.cjs
// First-run prompt of the agent. It comes after the language and before the agent mode prompt: while no agent is stored
// in SQLite (agent_settings.runtime) it asks for one of the installed agents. Choosing one stores it and, without a
// reload, the agent mode prompt comes. A stored agent is never asked again. Each case clears the stored rows to start
// from "never chosen" and puts back the values it found, so the other suites keep their agent and mode.
// Screenshots go to SMOKE_SCREENSHOT_DIR. The suite runs in Spanish.
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');

const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, 'agent-prompt-shots');
const AGENT_DIALOG = '#agent-prompt';
const MODE_DIALOG = '#agent-mode-prompt';
const AGENT_PROMPT_REQUEST = '/agent-settings/prompt';
const MODE_PROMPT_REQUEST = '/preferences/agent-mode/prompt';
// The agent that is picked in the dialog: installed by run_go.sh (IWF_PI_BIN points at a fixture).
const PICKED_AGENT = 'pi';

// The SQLite file of the server (run_go.sh exports it). Reads and writes go through the stdlib sqlite3 module.
function dbPath() {
  const file = process.env.IWF_E2E_DB_PATH;
  if (!file) throw new Error('IWF_E2E_DB_PATH is not set: run this suite through end2end/go/run_go.sh');
  return file;
}

// argv: db, action, and for "set" the value ("NULL" clears it). The empty string means "never chosen".
const SQLITE_SCRIPT = [
  'import sqlite3, sys',
  'db = sqlite3.connect(sys.argv[1], timeout=10)',
  'action, key = sys.argv[2], sys.argv[3]',
  'if action == "read":',
  '    if key == "runtime":',
  '        row = db.execute("SELECT runtime FROM agent_settings WHERE id = 1").fetchone()',
  '    else:',
  '        row = db.execute("SELECT value FROM app_preferences WHERE key = ?", ("default_agent_mode",)).fetchone()',
  '    print("" if row is None or row[0] is None else row[0])',
  'else:',
  '    value = None if sys.argv[4] == "NULL" else sys.argv[4]',
  '    if key == "runtime":',
  '        db.execute("INSERT INTO agent_settings (id, runtime) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET runtime = excluded.runtime", (value,))',
  '    elif value is None:',
  '        db.execute("DELETE FROM app_preferences WHERE key = ?", ("default_agent_mode",))',
  '    else:',
  '        db.execute("INSERT INTO app_preferences (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", ("default_agent_mode", value))',
  '    db.commit()',
].join('\n');

function sqlite(...args) {
  return execFileSync('python3', ['-I', '-c', SQLITE_SCRIPT, dbPath(), ...args], { encoding: 'utf8' }).trim();
}

const storedAgent = () => sqlite('read', 'runtime');
const storedMode = () => sqlite('read', 'mode');
const setAgent = (value) => sqlite('set', 'runtime', value === '' ? 'NULL' : value);
const setMode = (value) => sqlite('set', 'mode', value === '' ? 'NULL' : value);

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file, fullPage: false });
  console.log(`  📸 ${file}`);
  return file;
}

// Opens the app and waits until the agent prompt has been asked for and drawn.
async function openFirstRun(ctx) {
  const asked = ctx.page.waitForResponse((r) => r.url().includes(AGENT_PROMPT_REQUEST) && r.request().method() === 'GET');
  await ctx.goto('/');
  await asked;
  await ctx.page.locator(AGENT_DIALOG).waitFor({ timeout: 10000 });
}

// Opens the app with an agent stored: the prompt is asked for, and the answer is an empty body, so no dialog is drawn.
async function openAndExpectNoAgentPrompt(ctx) {
  const asked = ctx.page.waitForResponse((r) => r.url().includes(AGENT_PROMPT_REQUEST) && r.request().method() === 'GET');
  await ctx.goto('/');
  await asked;
  await ctx.page.waitForTimeout(300);
  ctx.assert((await ctx.page.locator(AGENT_DIALOG).count()) === 0, 'a stored agent must not be asked again');
}

// Reloads and waits for the agent prompt request of the reload: the dialog must not come back.
async function reloadAndExpectNoAgentPrompt(ctx) {
  const asked = ctx.page.waitForResponse((r) => r.url().includes(AGENT_PROMPT_REQUEST) && r.request().method() === 'GET');
  await ctx.page.reload({ waitUntil: 'domcontentloaded' });
  await asked;
  await ctx.page.waitForTimeout(300);
  ctx.assert((await ctx.page.locator(AGENT_DIALOG).count()) === 0, 'the agent prompt must not come back after the choice');
}

// Puts back the values the suite found before it started: the agent and the mode of the other suites.
function restore(before) {
  setAgent(before.agent);
  setMode(before.mode);
}

module.exports = {
  name: 'agent_prompt',
  tests: [
    {
      name: 'first run: the agent is asked before the mode; choosing one stores it and the mode prompt comes without a reload',
      fn: async (ctx) => {
        const before = { agent: storedAgent(), mode: storedMode() };
        try {
          setAgent('');
          setMode('');
          await openFirstRun(ctx);
          ctx.assert((await ctx.page.locator(MODE_DIALOG).count()) === 0, 'the mode prompt must wait until the agent is chosen');
          ctx.assert(
            (await ctx.page.locator(AGENT_DIALOG).getByRole('button').count()) >= 1,
            'the agent prompt must offer the installed agents',
          );
          ctx.assert(
            (await ctx.page.locator(AGENT_DIALOG).getByText('Elige uno de los agentes instalados en este equipo.').count()) === 1,
            'the agent prompt must say the agents are the ones installed on this computer',
          );
          await shot(ctx, 'agent-prompt-first-run');

          // A marker on the window: a reload would clear it, so it proves the mode prompt came without one.
          await ctx.page.evaluate(() => {
            window.__agentPromptSamePage = true;
          });
          await ctx.page.locator(AGENT_DIALOG).getByRole('button', { name: PICKED_AGENT, exact: true }).click();
          await ctx.page.locator(AGENT_DIALOG).waitFor({ state: 'detached', timeout: 10000 });
          await ctx.page.locator(MODE_DIALOG).waitFor({ timeout: 10000 });

          ctx.assert(
            await ctx.page.evaluate(() => window.__agentPromptSamePage === true),
            'the mode prompt must come without a page reload',
          );
          ctx.assert(storedAgent() === PICKED_AGENT, `SQLite must hold ${PICKED_AGENT}, holds "${storedAgent()}"`);
          ctx.assert(storedMode() === '', 'the mode is not chosen yet: the mode prompt is waiting for the user');
          await shot(ctx, 'agent-prompt-then-mode');
        } finally {
          restore(before);
        }
      },
    },
    {
      name: 'a stored agent is never asked again',
      fn: async (ctx) => {
        const before = { agent: storedAgent(), mode: storedMode() };
        try {
          setAgent(PICKED_AGENT);
          setMode('chat');
          await openAndExpectNoAgentPrompt(ctx);
          await reloadAndExpectNoAgentPrompt(ctx);
          ctx.assert(storedAgent() === PICKED_AGENT, 'the stored agent must not change');
        } finally {
          restore(before);
        }
      },
    },
  ],
};

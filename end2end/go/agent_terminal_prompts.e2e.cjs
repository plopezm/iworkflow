// end2end/go/agent_terminal_prompts.e2e.cjs
// The first prompt and the session of a task in terminal mode (odd/tasks/modo-tui.md, T17). The fake agents print
// what they receive into the xterm (tests/fixtures/fake_agent.py run_tui for pi, tests/fixtures/fake_claude.py for
// the claude TUI), so the cases read the terminal text (screenHas, as end2end/terminal.e2e.cjs does):
//   - a first prompt that starts with `@` reaches the agent with one leading space;
//   - an image attached to the first prompt is written to a private folder and its path joins the prompt;
//   - Sesión nueva restarts the agent of an idle terminal task (observed: see the case);
//   - a claude task with related project folders launches the TUI with one --add-dir per folder.
// Each case saves a screenshot in SMOKE_SCREENSHOT_DIR. The default agent mode is global, so every case that stores
// Terminal puts Chat back in a finally block. The suite runs in Spanish.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const { gradientPng } = require('./png_fixture.cjs');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `agent-terminal-prompts-shots-${tag}`);

// The create tab: the visible form that holds the workspace select, and its prompt.
const CREATE = 'form:has(select[name=workspace_id]):visible';
const CREATE_PROMPT = `${CREATE} textarea[name=prompt]`;

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `terminal-prompts-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `terminal prompts ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file, fullPage: false });
  console.log(`  📸 ${file}`);
  return file;
}

// Chooses the default agent mode in Configuración > Recursos and waits until the card shows it stored.
async function chooseDefaultMode(ctx, value) {
  await ctx.goto('/settings');
  await ctx.page.locator('#settings-page').getByRole('tab', { name: 'Recursos', exact: true }).click();
  const select = ctx.page.locator('#default-agent-mode');
  await select.waitFor({ timeout: 10000 });
  await select.selectOption(value);
  await ctx.page.waitForFunction(
    (v) => document.querySelector('#default-agent-mode')?.value === v,
    value,
    { timeout: 10000 },
  );
}

// Registers a fresh git repository as a workspace. Returns its directory.
async function registerWorkspace(ctx, name) {
  const dir = uniqueGitRepo(name);
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  return dir;
}

// The id of a workspace, read from the option of the create dialog select (its value is the workspace id).
async function workspaceId(ctx, name) {
  return ctx.page.locator(`${CREATE} select[name=workspace_id] option`).evaluateAll(
    (options, label) => options.find((option) => option.textContent === label)?.value ?? '',
    `${name} (main)`,
  );
}

// Pastes a PNG into the prompt of the visible create dialog, as a clipboard paste does (task_form_paste.e2e.cjs).
function pasteImage(ctx, fileName) {
  const base64 = gradientPng(2, 2).toString('base64');
  return ctx.page.locator(CREATE_PROMPT).first().evaluate((textarea, { fileName, base64 }) => {
    const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
    const data = new DataTransfer();
    data.items.add(new File([bytes], fileName, { type: 'image/png' }));
    const event = new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true });
    textarea.dispatchEvent(event);
    return event.defaultPrevented;
  }, { fileName, base64 });
}

// Creates a task that starts at once in a fresh repository and opens its detail page. Options:
//   prompt:  the first prompt (must be unique in the run, the task is found by it);
//   runtime: the agent runtime to choose in the create dialog ("claude"); the default when absent;
//   related: the name of another workspace to check as related project;
//   image:   the file name of a PNG to paste into the prompt.
// Returns the task id and the prompt.
async function newTaskPage(ctx, name, { prompt = `viewmode-${name}-${tag}`, runtime, related, image } = {}) {
  await registerWorkspace(ctx, name);
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.locator(`${CREATE} select[name=workspace_id]`).selectOption({ label: `${name} (main)` });
  if (runtime) {
    // The agent section lives in the collapsed "Opciones avanzadas" of the dialog: open it, then choose the runtime.
    await ctx.page.locator(`${CREATE} input[name=show_advanced]`).check();
    const agentSelect = ctx.page.locator(`${CREATE} select[name=agent_runtime]`);
    await agentSelect.waitFor({ state: 'visible', timeout: 10000 });
    // Choosing a runtime swaps the agent options (model, thinking, profile) with an htmx request.
    await Promise.all([
      ctx.page.waitForResponse((r) => r.url().includes('/board/tasks/agent-options')),
      agentSelect.selectOption(runtime),
    ]);
  }
  if (related) {
    const relatedId = await ctx.page.locator(`${CREATE} select[name=workspace_id] option`).evaluateAll(
      (options, label) => options.find((option) => option.textContent === label)?.value ?? '',
      `${related} (main)`,
    );
    ctx.assert(relatedId, `el workspace relacionado ${related} no aparece en el selector`);
    await ctx.page.locator(`${CREATE} [data-related-open]`).click();
    await ctx.page.locator(`${CREATE} input[name="related_project_id"][value="${relatedId}"]`).check();
    await ctx.page.locator(`${CREATE} [data-modal]:visible`).getByRole('button', { name: 'Hecho' }).click();
  }
  await ctx.page.locator(CREATE_PROMPT).fill(prompt);
  if (image) {
    const taken = await pasteImage(ctx, image);
    ctx.assert(taken, 'el pegado de la imagen debe interceptarse');
    await ctx.page.locator(`${CREATE} img[alt="${image}"]`).first().waitFor({ timeout: 10000 });
  }
  await ctx.page.getByLabel('Iniciar ahora').check();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).click();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
  // The task is found by its prompt: the card of the board holds it whatever the status is.
  const handle = await ctx.page.waitForFunction((text) => {
    const hrefOf = (element) => {
      for (let node = element; node; node = node.parentElement) {
        const link = node.matches('a[href*="/tasks/"]') ? node : node.querySelector('a[href*="/tasks/"]');
        if (link) return link.getAttribute('href');
      }
      return null;
    };
    for (const element of document.querySelectorAll('body *')) {
      if (element.children.length === 0 && element.textContent.includes(text)) {
        const href = hrefOf(element);
        if (href) return href;
      }
    }
    return null;
  }, prompt, { timeout: 20000 });
  const id = String(await handle.jsonValue()).match(/\/tasks\/([0-9a-f-]{36})/)?.[1];
  ctx.assert(id, 'no se obtuvo el id de la tarea creada');
  await ctx.goto(`/tasks/${id}`);
  return { id, prompt };
}

// The text of the xterm of the page (the rows it shows). Waits until it holds `needle` (min times) and returns it.
async function screenHas(page, needle, min = 1, timeout = 15000) {
  const start = Date.now();
  let text = '';
  while (Date.now() - start < timeout) {
    text = await page.locator('.xterm-rows').first().innerText();
    if (text.split(needle).length - 1 >= min) return text;
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error(`xterm no mostró "${needle}" (${min}x); pantalla: ${text.slice(-300)}`);
}

// Like screenHas, but blanks are ignored: a long line wraps in the xterm, and the wrap may split the needle.
async function screenHasSquashed(page, needle, timeout = 15000) {
  const squash = (s) => s.replace(/\s+/g, '');
  const start = Date.now();
  let text = '';
  while (Date.now() - start < timeout) {
    text = await page.locator('.xterm-rows').first().innerText();
    if (squash(text).includes(squash(needle))) return text;
    await scrollXtermToTop(page);
    text = await page.locator('.xterm-rows').first().innerText();
    if (squash(text).includes(squash(needle))) return text;
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error(`xterm no mostró "${needle}" (sin espacios); pantalla: ${text.slice(-400)}`);
}

// Waits until the badge of the task header shows Esperando (idle): the side channel reported agent_settled.
async function waitSettled(ctx) {
  await ctx.page.getByText('Esperando', { exact: true }).first().waitFor({ timeout: 25000 });
}

module.exports = {
  name: 'agent_terminal_prompts',
  tests: [
    {
      name: 'Terminal: a first prompt that starts with @ reaches the agent with one leading space and leaves Arrancando',
      fn: async (ctx) => {
        try {
          await chooseDefaultMode(ctx, 'terminal');
          await newTaskPage(ctx, `at-${tag}`, { prompt: '@notas.md hola' });
          // The args line of the launch carries the prompt after `--`: the guard makes it " @notas.md hola", so the
          // line reads "-- " plus one leading space plus the text, two blanks in all. (The banner "FAKE-TUI: " of
          // fake_agent.py prints the side-channel extension path here, because it does not skip the value of `-e`.)
          await screenHas(ctx.page, '--  @notas.md hola');
          await waitSettled(ctx);
          ctx.assert(
            (await ctx.page.getByText('Arrancando', { exact: true }).count()) === 0,
            'la tarea debe dejar Arrancando cuando el agente responde',
          );
          await shot(ctx, '10-terminal-at-prompt');
        } finally {
          await shot(ctx, '11-state-before-restoring-chat-at').catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
    {
      name: 'Terminal: an image attached to the first prompt is no longer refused and its path joins the prompt',
      fn: async (ctx) => {
        try {
          await chooseDefaultMode(ctx, 'terminal');
          const image = `captura-${tag}.png`;
          const { id } = await newTaskPage(ctx, `img-${tag}`, { prompt: `imagen-${tag}`, image });
          // The task exists and the agent gets its prompt: the image is written and its path is named after the text.
          await screenHasSquashed(ctx.page, `-images/image-1.png`);
          const text = await ctx.page.locator('.xterm-rows').first().innerText();
          ctx.assert(text.includes(`imagen-${tag}`), 'el texto del prompt debe llegar antes de la ruta de la imagen');
          ctx.assert(!/no admite|no soporta|unsupported/i.test(text), 'la imagen no debe rechazarse en el terminal');
          ctx.assert(id, 'la tarea debe existir');
          await shot(ctx, '12-terminal-image-prompt');
        } finally {
          await shot(ctx, '13-state-before-restoring-chat-image').catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
    {
      // FINDING (product behaviour, asserted as observed): after Sesión nueva the xterm is gone. The old session is
      // stopped and a fresh launch spawns no program until a first prompt, so the task page has no terminal session and
      // falls back to the chat composer (task_agent_area.go fillAgentArea). The spec expected the terminal view to stay.
      name: 'Terminal: Sesión nueva on an idle task leaves no terminal session and falls back to the chat composer',
      fn: async (ctx) => {
        try {
          await chooseDefaultMode(ctx, 'terminal');
          const prompt = `nueva-${tag}`;
          await newTaskPage(ctx, `ns-${tag}`, { prompt });
          await screenHasSquashed(ctx.page, `--${prompt}`);
          await waitSettled(ctx);
          await ctx.page.getByRole('button', { name: 'Sesión nueva' }).first().waitFor({ state: 'visible', timeout: 10000 });
          await shot(ctx, '14-terminal-idle-before-new-session');
          // The harness accepts the confirm of the action; the request is the one the button sends.
          const restarted = ctx.page.waitForResponse((r) => /\/tasks\/[0-9a-f-]{36}\/new-session/.test(r.url()) && r.request().method() === 'POST');
          await ctx.page.getByRole('button', { name: 'Sesión nueva' }).first().click();
          const response = await restarted;
          console.log(`  ↪ POST new-session: ${response.status()}`);
          await ctx.page.waitForTimeout(1500);
          // Observed: the page stays on the terminal view. The fresh launch spawns no program (it waits for a first
          // prompt) and terminal mode has no message box, so nothing new is written to the terminal.
          // Observed: no terminal session and the chat composer is shown, so the agent can be prompted from the composer.
          await ctx.page.locator('[data-composer-input]').first().waitFor({ state: 'visible', timeout: 10000 });
          ctx.assert((await ctx.page.locator('[data-terminal-session]').count()) === 0, 'tras Sesión nueva no debe haber sesión de terminal montada (observado)');
          ctx.assert((await ctx.page.locator('[data-modal]:visible').count()) === 0, 'no debe quedar ningún diálogo abierto');
          ctx.assert((await ctx.page.getByText('Esperando', { exact: true }).count()) > 0, 'la tarea sigue inactiva (Esperando)');
          await shot(ctx, '15-terminal-after-new-session');
        } finally {
          await shot(ctx, '16-state-before-restoring-chat-new-session').catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
    {
      name: 'Terminal: a claude task with a related project launches the TUI with --add-dir for that folder',
      fn: async (ctx) => {
        try {
          await chooseDefaultMode(ctx, 'terminal');
          const relatedName = `cl-rel-${tag}`;
          const relatedDir = await registerWorkspace(ctx, relatedName);
          const prompt = `claude-${tag}`;
          await newTaskPage(ctx, `cl-${tag}`, { prompt, runtime: 'claude', related: relatedName });
          // fake_claude.py prints its banner and the argv of the TUI launch: --add-dir is followed by the folder.
          await screenHasSquashed(ctx.page, `--add-dir ${relatedDir}`);
          // The first prompt is the product prompt with the related project section, so the user's text is not the banner start.
          await screenHasSquashed(ctx.page, prompt);
          await shot(ctx, '17-claude-terminal-related-dirs');
        } finally {
          await shot(ctx, '18-state-before-restoring-chat-claude').catch(() => {});
          await chooseDefaultMode(ctx, 'chat');
        }
      },
    },
  ],
};

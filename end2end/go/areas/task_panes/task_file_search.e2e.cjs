const { typeInEditor } = require('../../_code_editor_helpers.cjs');
// end2end/go/task_file_search.e2e.cjs
// Buscador de la tarea en ejecución y panel de ficheros (odd/tasks/busqueda-de-ficheros.md, T8; S1–S9) en un navegador real.
// One live task (pi runtime, fake agent) is created once for the whole module: its worktree is the project of the search, and a
// second workspace (REPO_TASK_FILE_SEARCH_RELATED) is related to it at creation, so the related hit is a real hit. Each test
// runs in a fresh browser context (fresh localStorage), so the file panel of one test never leaks into the next.
// The file index of project_tree lives 5 s (indexTTL): queries are repeated until the new fixtures appear, never slept on.
// Not covered here (reported as not verifiable in the run notes): S8 remote nodes (needs a running irelay node) and the
// "indexando" / "nodo desconectado" states, which need a node or an indexing root that the fake setup does not provide.
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');

const tag = Date.now().toString();
const WORKTREES = process.env.SMOKE_WORKTREES;
const REPO = process.env.REPO_TASK_FILE_SEARCH;
const RELATED = process.env.REPO_TASK_FILE_SEARCH_RELATED;
const WORKSPACE = `file-search-${tag}`;
const RELATED_WORKSPACE = `file-search-rel-${tag}`;
// The screenshots go to a fresh directory outside the run (the path is printed in the test output).
const SHOTS = process.env.IWF_E2E_SHOTS_DIR || fs.mkdtempSync(path.join(os.tmpdir(), 'iwf-task-file-search-shots-'));
const MOCKUP = path.join(__dirname, '..', '..', '..', '..', 'design', 'task-file-search', '02-vista-previa.html');

const FILES = {
  fuzzy: 'docs/panel_ficheros_zeta.md',
  content: 'docs/pista.md',
  symbol: 'internal/zetasym/simbolo.go',
  editable: 'docs/editable.md',
  other: 'docs/otro.md',
};
const CONTENT_TOKEN = 'pistaquerty';
const SYMBOL = 'SimboloUnicoZeta';
const RELATED_FILE = 'relzeta_related.md';
const FIXTURES = {
  [FILES.fuzzy]: 'panel de ficheros de la prueba\n',
  [FILES.content]: `linea uno\nlinea dos\ntexto ${CONTENT_TOKEN} en la linea tres\nlinea cuatro\n`,
  [FILES.symbol]: `package zetasym\n\n// ${SYMBOL} es el simbolo de la prueba.\nfunc ${SYMBOL}() int { return 1 }\n`,
  [FILES.editable]: 'editable original\n',
  [FILES.other]: 'otro fichero original\n',
};

let setup = null;
const claimed = new Set();
const git = (cwd, ...args) => execFileSync('git', ['-C', cwd, ...args], { encoding: 'utf8' }).trim();
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// The worktree the fake agent wrote CAMBIO.md into (the task's own worktree, listed by git worktree list).
async function findWorktree(ctx) {
  const deadline = Date.now() + 20000;
  const root = fs.realpathSync(WORKTREES);
  while (Date.now() < deadline) {
    const listed = git(REPO, 'worktree', 'list', '--porcelain')
      .split('\n')
      .filter((line) => line.startsWith('worktree '))
      .map((line) => line.slice('worktree '.length))
      .filter((wt) => wt !== fs.realpathSync(REPO) && wt.startsWith(root + path.sep));
    const found = listed.find((wt) => !claimed.has(wt) && fs.existsSync(path.join(wt, 'CAMBIO.md')));
    if (found) {
      claimed.add(found);
      return found;
    }
    await ctx.page.waitForTimeout(200);
  }
  return null;
}

async function registerWorkspace(ctx, name, dir) {
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
}

// Creates the live task once: both workspaces registered, the pi runtime chosen, the related project checked in the create
// dialog, then the task starts and its agent answers. Returns the task id, its worktree and the fixtures written in it.
async function createSetup(ctx) {
  const { page } = ctx;
  ctx.assert(WORKTREES && REPO && RELATED, 'faltan SMOKE_WORKTREES, REPO_TASK_FILE_SEARCH o REPO_TASK_FILE_SEARCH_RELATED');
  await registerWorkspace(ctx, WORKSPACE, REPO);
  await registerWorkspace(ctx, RELATED_WORKSPACE, RELATED);

  await ctx.goto('/');
  await page.locator('#board-sidebar').getByRole('link', { name: WORKSPACE }).first().click();
  const agentSelect = page.getByLabel(/^Agente/).first();
  if ((await agentSelect.inputValue()) !== 'pi') {
    await agentSelect.selectOption('pi');
    await page.waitForFunction(
      () => {
        const field = [...document.querySelectorAll('select')].find((el) => /^Agente/.test(el.labels?.[0]?.textContent?.trim() ?? ''));
        return field !== undefined && field.value === 'pi' && !document.querySelector('.htmx-request');
      },
      undefined,
      { timeout: 10000 },
    );
  }
  await page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  const create = 'form:has(select[name=workspace_id]):visible';
  await page.locator(`${create} select[name=workspace_id]`).selectOption({ label: `${WORKSPACE} (main)` });
  const relatedId = await page.locator(`${create} select[name=workspace_id] option`).evaluateAll(
    (options, label) => options.find((option) => option.textContent === label)?.value ?? '',
    `${RELATED_WORKSPACE} (main)`,
  );
  ctx.assert(relatedId, 'el workspace relacionado no aparece en el formulario de nueva tarea');
  await page.locator(`${create} [data-related-open]`).click();
  await page.locator(`${create} input[name="related_project_id"][value="${relatedId}"]`).check();
  await page.locator(`${create} [data-modal]:visible`).getByRole('button', { name: 'Hecho' }).click();

  const prompt = `file-search-${tag}`;
  await page.getByLabel('Prompt').fill(prompt);
  await page.getByLabel('Iniciar ahora').check();
  await page.getByRole('button', { name: 'Crear tarea' }).click();
  await page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
  const link = page.locator('a[href*="/tasks/"]', { hasText: prompt }).first();
  await link.waitFor({ state: 'attached', timeout: 15000 });
  const id = ((await link.getAttribute('href')) || '').match(/\/tasks\/([0-9a-f-]{36})/)?.[1];
  ctx.assert(id, 'no se obtuvo el id de la tarea creada');
  await ctx.goto(`/tasks/${id}`);
  await page.getByText(`eco: ${prompt}`).first().waitFor({ timeout: 25000 });
  await page.getByText('Esperando', { exact: true }).first().waitFor({ timeout: 20000 });

  const worktree = await findWorktree(ctx);
  ctx.assert(worktree, `no hay worktree con CAMBIO.md bajo ${WORKTREES}`);
  for (const [rel, body] of Object.entries(FIXTURES)) {
    fs.mkdirSync(path.dirname(path.join(worktree, rel)), { recursive: true });
    fs.writeFileSync(path.join(worktree, rel), body);
  }
  fs.writeFileSync(path.join(RELATED, RELATED_FILE), 'relacionado zeta\n');
  return { id, worktree };
}

const ready = (ctx) => {
  if (!setup) setup = createSetup(ctx);
  return setup;
};

// ----- browser helpers -------------------------------------------------------------------------------------

const taskUrl = (id) => `/tasks/${id}`;
const magnifier = (page) => page.locator('[data-task-search-open]:visible').first();
const searchWindow = (page) => page.locator('[data-task-search]:not([hidden])');
const searchInput = (page) => searchWindow(page).locator('[data-task-search-input]');
const searchOption = (page, text) => searchWindow(page).locator('[data-task-search-option]').filter({ hasText: text }).first();
const category = (page, name) => searchWindow(page).locator(`[data-task-search-cat="${name}"]`);
const panel = (page) => page.locator('[data-task-files]:not([hidden])');
const panelTabs = (page) => page.locator('[data-task-files] [data-task-file-select]');
// The editor of the visible tab: every open file keeps its body, hidden while another tab is selected.
// The hidden field of the visible editor (its value follows the editor), the editor itself, and typing into it.
const editor = (page) => page.locator('[data-task-files] [data-task-file-body]:visible textarea[name="content"]').first();
const editorContent = (page) => page.locator('[data-task-files] [data-task-file-body]:visible [data-code-mount] .cm-content').first();
const typeEditor = (page, text) => typeInEditor(page.locator('[data-task-files] [data-task-file-body]:visible'), text);
// The task panel is the collapsible panel of the task, found by the key it persists its state under.
const taskPanel = (page, id) => page.locator(`[data-collapse-root][data-persist-key="iwf-task-panel-${id}"]`);

// Opens the window with two lone Shift presses (the doble Shift of IntelliJ).
// The page has the focus after a load, so the keys reach the document; no click (a click on a narrow page can hit a control).
async function pressDoubleShift(page) {
  await page.keyboard.press('Shift');
  await page.keyboard.press('Shift');
  await searchWindow(page).waitFor({ state: 'visible', timeout: 5000 });
}

// Types the query until the wanted option shows. The fixtures are indexed within a few seconds of their creation, so an early
// query can miss them: each round clears the field and types again (the clear is a change of its own, so htmx asks again).
async function searchUntil(page, text, wanted, { timeout = 25000 } = {}) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    await searchInput(page).fill('');
    await searchInput(page).fill(text);
    try {
      // Probe: a query that misses the stale index is answered by the next round (the outer deadline is the limit).
      await wanted.first().waitFor({ state: 'visible', timeout: 2500, probe: true });
      return;
    } catch {
      // The index may still be stale: query again.
    }
  }
  throw new Error(`la búsqueda «${text}» no muestra el resultado esperado tras ${timeout} ms`);
}

// Opens a file of the task through the window (query, Enter) and waits until its editor shows the file.
async function openFileFromSearch(ctx, { query, filter = 'files', label }) {
  const { page } = ctx;
  await pressDoubleShift(page);
  await category(page, filter).click();
  await searchUntil(page, query, searchOption(page, label));
  await searchInput(page).press('Enter');
  await panel(page).waitFor({ state: 'visible', timeout: 10000 });
  await editorContent(page).waitFor({ state: 'visible', timeout: 10000 });
}

// Opens the window on a file that is already open, through its query and filter, and presses Enter on its hit.
async function reopenFromSearch(page, { query, label }) {
  await pressDoubleShift(page);
  await category(page, 'files').click();
  await searchUntil(page, query, searchOption(page, label));
  await searchInput(page).press('Enter');
}

// The text the user sees: the rendered editor (CodeMirror), polled until it shows `expected`.
async function waitForShown(page, expected, timeout = 12000) {
  const start = Date.now();
  let last = '';
  while (Date.now() - start < timeout) {
    last = await page.locator('[data-task-files] [data-task-file-body]:visible [data-code-mount] .cm-content').first().innerText().catch(() => '');
    if (last.includes(expected)) return last;
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`el editor muestra "${last.slice(0, 120)}" y no "${expected}"`);
}

const worktreeFile = (worktree, rel) => fs.readFileSync(path.join(worktree, rel), 'utf8');

async function waitForValue(locator, expected, timeout = 12000) {
  const deadline = Date.now() + timeout;
  let last = null;
  while (Date.now() < deadline) {
    last = await locator.inputValue().catch(() => null);
    if (last === expected) return;
    await sleep(200);
  }
  throw new Error(`el editor no muestra lo esperado tras ${timeout} ms: «${last}»`);
}

// Polls a check until it holds (a boolean, sync or async) or fails with the message after the timeout.
async function waitUntil(check, message, timeout = 15000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (await check()) return;
    await sleep(200);
  }
  throw new Error(message);
}

function pageErrors(ctx) {
  return ctx.getProblems().filter((p) => p.startsWith('[pageerror]'));
}

// ----- tests ---------------------------------------------------------------------------------------------------

module.exports = {
  name: 'task_file_search',
  tests: [
    {
      name: 'buscador: se despliega desde el centro al abrir y se recoge al cerrar',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        // Reads the window on the frame after the change, while its transition is still running.
        const motion = () => page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => {
          const root = document.querySelector('[data-task-search]');
          const dialog = root.querySelector('[role="dialog"]');
          resolve({
            display: getComputedStyle(root).display,
            properties: dialog.getAnimations().map((a) => a.transitionProperty).sort(),
            scale: new DOMMatrix(getComputedStyle(dialog).transform).a,
          });
        }))));
        await pressDoubleShift(page);
        const opening = await motion();
        ctx.assert(opening.properties.includes('transform') && opening.scale < 1, `al abrir no crece: ${JSON.stringify(opening)}`);
        await page.waitForTimeout(600);
        // The close is recorded by its transition events, not by a frame reading: a transition that a loaded machine finishes
        // between two frames is already over when a reading runs. transitionrun fires when the transition starts, whatever the load.
        // Only the dialog's own transitions count: the scrim and the root also fade in the same frame, and their events bubble up.
        // The listener is on the document and filters by the target: the window's morph can replace its nodes, and a listener on a
        // node that is replaced would miss the close.
        await page.evaluate(() => {
          window.__closeTransitions = [];
          window.__allTransitions = [];
          document.addEventListener('transitionrun', (e) => {
            window.__allTransitions.push(`${e.target.className}:${e.propertyName}`);
            if (e.target.classList.contains('task-search-dialog')) window.__closeTransitions.push(e.propertyName);
          });
        });
        await page.keyboard.press('Escape');
        // The transitions start on the next frame, so the events are read once the way out has ended: the root keeps its display until
        // then (display transitions with it), and the closed state is the end of the same transitions.
        await page.waitForFunction(() => getComputedStyle(document.querySelector('[data-task-search]')).display === 'none', null, { timeout: 5000 });
        const closing = await page.evaluate(() => window.__closeTransitions);
        const seen = await page.evaluate(() => window.__allTransitions);
        ctx.assert(closing.includes('transform') && closing.includes('opacity'), `al cerrar no se recoge el dialogo: ${JSON.stringify({ closing, seen })}`);
        // The closed end state: the window is hidden, not displayed, and its dialog rests at opacity 0 (the [hidden] rules).
        const closed = await page.evaluate(() => {
          const root = document.querySelector('[data-task-search]');
          return { hidden: root.hidden, display: getComputedStyle(root).display, opacity: getComputedStyle(root.querySelector('[role="dialog"]')).opacity };
        });
        ctx.assert(closed.hidden && closed.display === 'none' && closed.opacity === '0', `estado final al cerrar: ${JSON.stringify(closed)}`);
      },
    },
    {
      name: 'buscador: doble Shift y lupa abren la ventana; Escape la cierra y devuelve el foco a la lupa',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        ctx.assert(await searchWindow(page).count() === 0, 'la ventana de búsqueda debe empezar cerrada');
        await pressDoubleShift(page);
        ctx.assert(await searchInput(page).evaluate((el) => el === document.activeElement), 'la consulta debe tener el foco al abrir');
        await page.keyboard.press('Escape');
        await searchWindow(page).waitFor({ state: 'hidden', timeout: 5000 });
        await magnifier(page).click();
        await searchWindow(page).waitFor({ state: 'visible', timeout: 5000 });
        await page.keyboard.press('Escape');
        await searchWindow(page).waitFor({ state: 'hidden', timeout: 5000 });
        ctx.assert(pageErrors(ctx).length === 0, `errores de página: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'buscador: Tab recorre los filtros y los botones reflejan la elección',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await pressDoubleShift(page);
        ctx.assert(await category(page, 'all').getAttribute('aria-pressed') === 'true', 'Todo debe empezar elegido');
        await searchInput(page).press('Tab');
        ctx.assert(await category(page, 'files').getAttribute('aria-pressed') === 'true', 'Tab debe pasar a Ficheros');
        await searchInput(page).press('Shift+Tab');
        ctx.assert(await category(page, 'all').getAttribute('aria-pressed') === 'true', 'Shift+Tab debe volver a Todo');
        await category(page, 'actions').click();
        ctx.assert(await category(page, 'actions').getAttribute('aria-pressed') === 'true', 'el clic debe elegir Acciones');
        await page.keyboard.press('Escape');
      },
    },
    {
      name: 'buscador: las flechas mueven la selección y la vista previa sigue al resultado elegido',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await pressDoubleShift(page);
        await category(page, 'files').click();
        await searchUntil(page, 'o', searchOption(page, 'otro.md'));
        ctx.assert(await searchWindow(page).locator('[data-task-search-option]').count() >= 2, 'hacen falta dos resultados para mover la selección');
        const selectedKey = () => searchWindow(page).locator('[data-task-search-option][aria-selected="true"]').first().getAttribute('data-key');
        const first = await selectedKey();
        await searchInput(page).press('ArrowDown');
        const second = await selectedKey();
        ctx.assert(second && second !== first, `la flecha abajo no movió la selección: ${first} → ${second}`);
        await searchWindow(page).locator(`[data-task-search-preview] [data-preview-key="${second}"]`).waitFor({ state: 'attached', timeout: 10000 });
        await searchInput(page).press('ArrowUp');
        ctx.assert(await selectedKey() === first, 'la flecha arriba no volvió al primer resultado');
        await page.keyboard.press('Escape');
      },
    },
    {
      name: 'buscador: nombre aproximado, contenido, símbolo y proyecto relacionado aparecen en sus filtros',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await pressDoubleShift(page);

        // Fuzzy: "pfz" matches the letters of panel_ficheros_zeta.md in order.
        await category(page, 'files').click();
        await searchUntil(page, 'pfz', searchOption(page, 'panel_ficheros_zeta.md'));

        await category(page, 'content').click();
        await searchUntil(page, CONTENT_TOKEN, searchOption(page, 'pista.md'));
        // A click on a result opens the file, as Enter does; the window closes.
        await searchOption(page, 'pista.md').click();
        await searchWindow(page).waitFor({ state: 'hidden', timeout: 5000 });
        await panel(page).waitFor({ state: 'visible', timeout: 10000 });

        await pressDoubleShift(page);
        await category(page, 'symbols').click();
        await searchUntil(page, SYMBOL, searchOption(page, SYMBOL));

        await category(page, 'all').click();
        await searchUntil(page, RELATED_FILE.replace('.md', ''), searchOption(page, RELATED_FILE));
        const groupLabel = searchWindow(page).locator('.task-search-project', { hasText: RELATED_WORKSPACE });
        ctx.assert(await groupLabel.count() > 0, `el grupo del proyecto relacionado «${RELATED_WORKSPACE}» no aparece`);
        await page.keyboard.press('Escape');
      },
    },
    {
      name: 'buscador: la vista previa muestra el contexto del acierto marcado, y un resultado sin fichero no tiene vista previa',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await pressDoubleShift(page);
        await category(page, 'content').click();
        await searchUntil(page, CONTENT_TOKEN, searchOption(page, 'pista.md'));
        const preview = searchWindow(page).locator('[data-task-search-preview] [data-preview-line]');
        await preview.first().waitFor({ state: 'visible', timeout: 10000 });
        const current = searchWindow(page).locator('[data-task-search-preview] [data-preview-line][data-preview-current]');
        ctx.assert(await current.count() === 1, 'debe marcar exactamente una línea del acierto');
        const text = await current.first().textContent();
        ctx.assert(text.includes(CONTENT_TOKEN), `la línea marcada no contiene el acierto: «${text}»`);
        // A result without a file has no preview: its action hides the preview pane, and no line of it stays visible.
        await category(page, 'actions').click();
        await searchUntil(page, 'cambios', searchOption(page, 'Ver cambios'));
        await waitUntil(
          () => searchWindow(page).locator('[data-task-search-preview]').evaluate((el) => el.hidden),
          'la vista previa sigue visible para un resultado sin fichero',
          5000,
        );
        ctx.assert(await searchWindow(page).locator('[data-task-search-preview] [data-preview-line]:visible').count() === 0, 'un resultado sin fichero no debe mostrar líneas de vista previa');
        await page.keyboard.press('Escape');
      },
    },
    {
      name: 'panel de ficheros: Enter abre el fichero en una pestaña del panel con su contenido',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id, worktree } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await openFileFromSearch(ctx, { query: 'pfz', filter: 'files', label: 'panel_ficheros_zeta.md' });
        const tab = panelTabs(page).filter({ hasText: 'panel_ficheros_zeta.md' });
        ctx.assert(await tab.count() === 1, 'debe haber una pestaña con el fichero');
        await waitForValue(editor(page), worktreeFile(worktree, FILES.fuzzy));
        ctx.assert(await searchWindow(page).count() === 0, 'la ventana debe cerrarse al abrir el fichero');
        ctx.assert(pageErrors(ctx).length === 0, `errores de página: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'buscador: Enter con una búsqueda pendiente o fallida no abre el resultado de la búsqueda anterior',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await pressDoubleShift(page);
        await category(page, 'files').click();
        await searchUntil(page, 'pfz', searchOption(page, 'panel_ficheros_zeta.md'));
        // The answers of the window's searches are held: the list keeps the answer of 'pfz' while 'pfzx' is pending.
        const held = [];
        await page.route(/\/search\?/, (route) => {
          held.push(route);
        });
        try {
          await searchInput(page).fill('pfzx');
          await waitUntil(() => held.length > 0, 'la búsqueda nueva no llegó al servidor');
          await searchInput(page).press('Enter');
          await page.waitForTimeout(300);
          ctx.assert(await panel(page).count() === 0, 'Enter con una búsqueda pendiente abrió el resultado de la búsqueda anterior');
          ctx.assert(await searchWindow(page).count() === 1, 'la ventana debe seguir abierta mientras la búsqueda está pendiente');

          // The search of 'pfzx' fails: the list still answers 'pfz', so Enter opens nothing.
          for (const route of held.splice(0)) await route.abort();
          await page.waitForTimeout(300);
          await searchInput(page).press('Enter');
          await page.waitForTimeout(300);
          ctx.assert(await panel(page).count() === 0, 'Enter tras una búsqueda fallida abrió el resultado de la búsqueda anterior');
        } finally {
          await page.unroute(/\/search\?/);
        }
        // Once the answer of the typed query is shown, Enter opens its hit.
        await searchUntil(page, 'pfz', searchOption(page, 'panel_ficheros_zeta.md'));
        await searchInput(page).press('Enter');
        await panel(page).waitFor({ state: 'visible', timeout: 10000 });
        ctx.assert(await panelTabs(page).filter({ hasText: 'panel_ficheros_zeta.md' }).count() === 1, 'Enter con la búsqueda vigente debe abrir el fichero');
      },
    },
    {
      name: 'panel de ficheros: un fallo al cargar el editor muestra el error con reintento; reabrir reintenta y no descarta un editor sucio',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id, worktree } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        // The editor loads are answered with a 500 while `failing` is set; the others reach the server.
        let failing = true;
        let loads = 0;
        await page.route(/\/tasks\/[^/]+\/file\?/, (route) => {
          if (route.request().method() !== 'GET') return route.continue();
          loads += 1;
          return failing ? route.fulfill({ status: 500, contentType: 'text/plain', body: '' }) : route.continue();
        });
        const retry = () => panel(page).locator('[data-task-file-body] [data-task-file-retry]').first();
        try {
          await pressDoubleShift(page);
          await category(page, 'files').click();
          await searchUntil(page, 'pfz', searchOption(page, 'panel_ficheros_zeta.md'));
          await searchInput(page).press('Enter');
          await panel(page).waitFor({ state: 'visible', timeout: 10000 });
          await panel(page).locator('[data-task-file-body] [role="alert"]').first().waitFor({ state: 'visible', timeout: 10000 });
          await retry().waitFor({ state: 'visible', timeout: 10000 });
          ctx.assert(await panelTabs(page).filter({ hasText: 'panel_ficheros_zeta.md' }).count() === 1, 'el fallo al cargar no debe cerrar la pestaña');
          ctx.assert(await panel(page).locator('[data-task-file-body] textarea').count() === 0, 'sin editor cargado no debe haber textarea');

          // Opening the file again while it still fails asks again, and the error stays.
          const asked = loads;
          await reopenFromSearch(page, { query: 'pfz', label: 'panel_ficheros_zeta.md' });
          await waitUntil(() => loads > asked, 'reabrir el fichero no volvió a pedir el editor');
          await retry().waitFor({ state: 'visible', timeout: 10000 });

          // The retry button asks again; the answer is the editor with the text of the file.
          failing = false;
          await retry().click();
          await editorContent(page).waitFor({ state: 'visible', timeout: 10000 });
          await waitForValue(editor(page), worktreeFile(worktree, FILES.fuzzy));

          // An editor with unsaved text is never discarded: reopening the file does not load it again.
          await typeEditor(page, 'texto sin guardar\n');
          failing = true;
          const before = loads;
          await reopenFromSearch(page, { query: 'pfz', label: 'panel_ficheros_zeta.md' });
          await page.waitForTimeout(500);
          ctx.assert(loads === before, 'un editor con cambios no debe volver a cargarse al reabrir');
          ctx.assert(await editor(page).inputValue() === 'texto sin guardar\n', 'el texto sin guardar se perdió al reabrir');
        } finally {
          await page.unroute(/\/tasks\/[^/]+\/file\?/);
        }
      },
    },
    {
      name: 'editar y guardar: el cambio llega a disco como commit y el marcador de sin guardar se apaga',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id, worktree } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await openFileFromSearch(ctx, { query: 'editable', filter: 'files', label: 'editable.md' });
        await typeEditor(page, `editado ${tag}\n`);
        await panel(page).locator('[data-task-file-dirty]:visible').first().waitFor({ timeout: 5000 });
        const headBefore = git(worktree, 'rev-parse', 'HEAD');
        await panel(page).getByRole('button', { name: 'Guardar', exact: true }).click();
        // fill() already put the text in the editor, so the editor says nothing about the save. The save writes the file and then
        // commits it: a HEAD that moved is the completion signal, and the disk and the commit are checked after it.
        await waitUntil(() => git(worktree, 'rev-parse', 'HEAD') !== headBefore, 'el guardado no creó ningún commit en 15 s');
        ctx.assert(worktreeFile(worktree, FILES.editable) === `editado ${tag}\n`, 'el fichero en disco no tiene el cambio guardado');
        const changed = git(worktree, 'show', '--name-only', '--format=', 'HEAD').split('\n').filter(Boolean);
        ctx.assert(changed.includes(FILES.editable), `el commit no contiene ${FILES.editable}: ${changed.join(', ')}`);
        const subject = git(worktree, 'log', '-1', '--format=%s');
        ctx.assert(subject === `edit ${FILES.editable} from diff view`, `asunto del commit inesperado: «${subject}»`);
        await waitForValue(editor(page), `editado ${tag}\n`);
        await panel(page).locator('[data-task-file-dirty]').first().waitFor({ state: 'hidden', timeout: 5000 });
      },
    },
    {
      name: 'cambio externo en un editor limpio: el editor se recarga solo',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id, worktree } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await openFileFromSearch(ctx, { query: 'otro', filter: 'files', label: 'otro.md' });
        await waitForValue(editor(page), worktreeFile(worktree, FILES.other));
        fs.writeFileSync(path.join(worktree, FILES.other), `cambio externo ${tag}\n`);
        await waitForValue(editor(page), `cambio externo ${tag}\n`, 15000);
        // The text the user sees is the editor's, not the hidden field's: the poll must refresh the editor itself.
        await waitForShown(page, `cambio externo ${tag}`, 15000);
        ctx.assert(await panel(page).getByText('El fichero cambió en disco').count() === 0, 'un editor limpio no debe mostrar conflicto');
      },
    },
    {
      name: 'cambio externo en un editor sucio: aparece el conflicto y no se pisa nada',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id, worktree } = await ready(ctx);
        // The test writes its own starting text, so it does not depend on what the save test left in the file.
        const base = `base conflicto ${tag}\n`;
        fs.writeFileSync(path.join(worktree, FILES.editable), base);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await openFileFromSearch(ctx, { query: 'editable', filter: 'files', label: 'editable.md' });
        await waitForValue(editor(page), base);
        await typeEditor(page, 'texto local sin guardar\n');
        const external = `externo ${tag}\n`;
        fs.writeFileSync(path.join(worktree, FILES.editable), external);
        const banner = panel(page).getByText('El fichero cambió en disco después de abrir el editor');
        await banner.waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert(await editor(page).inputValue() === 'texto local sin guardar\n', 'el texto local no debe perderse con el conflicto');
        await waitForShown(page, 'texto local sin guardar', 5000);
        ctx.assert(worktreeFile(worktree, FILES.editable) === external, 'el fichero externo no debe sobrescribirse al mostrar el conflicto');
        ctx.assert(await panel(page).getByRole('button', { name: 'Sobrescribir' }).count() > 0, 'el conflicto debe ofrecer sobrescribir');
      },
    },
    {
      name: 'el texto escrito sobrevive a los sondeos (2 s) mientras se escribe',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id, worktree } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await openFileFromSearch(ctx, { query: 'pfz', filter: 'files', label: 'panel_ficheros_zeta.md' });
        await waitForValue(editor(page), worktreeFile(worktree, FILES.fuzzy));
        const typed = 'tecleo que no debe perderse';
        await editorContent(page).click();
        await editorContent(page).press('End');
        await editorContent(page).pressSequentially(typed, { delay: 120 });
        await sleep(4500);
        const value = await editor(page).inputValue();
        ctx.assert(value.endsWith(typed), `el tecleo se perdió durante un sondeo: «${value.slice(-60)}»`);
        ctx.assert(worktreeFile(worktree, FILES.fuzzy) === FIXTURES[FILES.fuzzy], 'escribir no debe tocar el disco');
      },
    },
    {
      name: 'panel de la tarea: se pliega mientras hay ficheros abiertos y se restaura al cerrarlos',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await taskPanel(page, id).waitFor({ state: 'visible', timeout: 10000 });
        await openFileFromSearch(ctx, { query: 'pfz', filter: 'files', label: 'panel_ficheros_zeta.md' });
        await taskPanel(page, id).waitFor({ state: 'hidden', timeout: 5000 });
        await page.locator('[data-task-files] [data-task-file-close]:visible').first().click();
        await taskPanel(page, id).waitFor({ state: 'visible', timeout: 5000 });
        ctx.assert(await panel(page).count() === 0, 'el panel de ficheros debe ocultarse sin pestañas');
      },
    },
    {
      name: 'pestañas: sobreviven a recargar la página',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await openFileFromSearch(ctx, { query: 'pfz', filter: 'files', label: 'panel_ficheros_zeta.md' });
        await openFileFromSearch(ctx, { query: 'otro', filter: 'files', label: 'otro.md' });
        ctx.assert(await panelTabs(page).count() === 2, 'deben abrirse dos pestañas');
        await page.reload({ waitUntil: 'domcontentloaded' });
        await page.waitForTimeout(600);
        await panelTabs(page).nth(1).waitFor({ state: 'attached', timeout: 10000 });
        ctx.assert(await panelTabs(page).count() === 2, 'las pestañas no sobrevivieron a la recarga');
        ctx.assert(await panelTabs(page).filter({ hasText: 'otro.md' }).count() === 1, 'falta la pestaña otro.md tras recargar');
      },
    },
    {
      name: 'divisor: arrastrar cambia el ancho del panel y el ancho se recuerda tras recargar',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await openFileFromSearch(ctx, { query: 'pfz', filter: 'files', label: 'panel_ficheros_zeta.md' });
        const divider = page.locator('[data-task-files-divider]:visible').first();
        const box = await divider.boundingBox();
        const before = (await panel(page).boundingBox()).width;
        await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
        await page.mouse.down();
        await page.mouse.move(box.x + box.width / 2 - 140, box.y + box.height / 2, { steps: 8 });
        await page.mouse.up();
        await sleep(200);
        const after = (await panel(page).boundingBox()).width;
        ctx.assert(after > before + 60, `arrastrar hacia la izquierda debe ensanchar el panel: ${Math.round(before)} → ${Math.round(after)}`);
        await page.reload({ waitUntil: 'domcontentloaded' });
        await panel(page).waitFor({ state: 'visible', timeout: 10000 });
        const restored = (await panel(page).boundingBox()).width;
        ctx.assert(Math.abs(restored - after) < 4, `el ancho no se recordó: ${Math.round(after)} → ${Math.round(restored)}`);
      },
    },
    {
      name: 'viewport estrecho: el panel ocupa la pantalla, Volver lo oculta y el botón Ficheros lo devuelve',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await page.setViewportSize({ width: 390, height: 844 });
        await ctx.goto(taskUrl(id));
        await page.locator('[data-task-search-open]').first().waitFor({ state: 'attached', timeout: 15000 });
        await pressDoubleShift(page);
        await category(page, 'files').click();
        await searchUntil(page, 'pfz', searchOption(page, 'panel_ficheros_zeta.md'));
        await searchInput(page).press('Enter');
        await panel(page).waitFor({ state: 'visible', timeout: 10000 });
        const box = await panel(page).boundingBox();
        ctx.assert(box.width >= 370, `el panel debe ocupar casi toda la pantalla estrecha: ${Math.round(box.width)} px`);
        await page.locator('[data-task-files-back]:visible').first().click();
        await panel(page).waitFor({ state: 'hidden', timeout: 5000 });
        const reopen = page.locator('[data-task-files-reopen]:visible').first();
        await reopen.waitFor({ state: 'visible', timeout: 5000 });
        await reopen.click();
        await panel(page).waitFor({ state: 'visible', timeout: 5000 });
        await page.setViewportSize({ width: 1440, height: 860 });
      },
    },
    {
      name: 'acciones de navegación: Cambios se abre desde el buscador sin recargar la página',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        let navigations = 0;
        page.on('framenavigated', (frame) => { if (frame === page.mainFrame()) navigations += 1; });
        await page.evaluate(() => { window.__iwfNoReload = 'marca'; });
        await pressDoubleShift(page);
        await category(page, 'actions').click();
        await searchUntil(page, 'cambios', searchOption(page, 'Ver cambios'));
        await searchInput(page).press('Enter');
        await searchWindow(page).waitFor({ state: 'hidden', timeout: 5000 });
        // The tab is chosen once its panel has loaded: the strip marks it aria-selected by morph.
        const changesTab = page.getByRole('tab', { name: 'Cambios', exact: true }).first();
        await changesTab.waitFor({ state: 'visible', timeout: 10000 });
        await page.waitForFunction(() => [...document.querySelectorAll('[role=tab]')].some((t) => t.textContent.includes('Cambios') && t.getAttribute('aria-selected') === 'true'), undefined, { timeout: 10000 });
        ctx.assert(await page.evaluate(() => window.__iwfNoReload) === 'marca', 'la acción recargó la página completa');
        ctx.assert(navigations === 0, `hubo ${navigations} navegaciones de la página principal`);
      },
    },
    {
      name: 'sin resultados: el buscador lo dice y no recarga la página',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await page.evaluate(() => { window.__iwfNoReload = 'marca'; });
        await pressDoubleShift(page);
        await searchInput(page).fill('qqqxxzzzunmatch');
        await searchWindow(page).getByText('Sin resultados').first().waitFor({ state: 'visible', timeout: 10000 });
        ctx.assert(await page.evaluate(() => window.__iwfNoReload) === 'marca', 'la búsqueda recargó la página');
        await page.keyboard.press('Escape');
      },
    },
    {
      name: 'capturas: escritorio, estrecho y tema oscuro, y el maquetado de referencia para comparar',
      fn: async (ctx) => {
        const { page } = ctx;
        const { id } = await ready(ctx);
        await ctx.goto(taskUrl(id));
        await magnifier(page).waitFor({ timeout: 15000 });
        await openFileFromSearch(ctx, { query: 'pfz', filter: 'files', label: 'panel_ficheros_zeta.md' });
        await page.screenshot({ path: path.join(SHOTS, 'desktop-file-panel.png') });
        await page.keyboard.press('Escape').catch(() => {});
        await pressDoubleShift(page);
        await category(page, 'content').click();
        await searchUntil(page, CONTENT_TOKEN, searchOption(page, 'pista.md'));
        await page.screenshot({ path: path.join(SHOTS, 'desktop-search.png') });
        await page.keyboard.press('Escape');

        await page.emulateMedia({ colorScheme: 'dark' });
        await pressDoubleShift(page);
        await category(page, 'files').click();
        await searchUntil(page, 'pfz', searchOption(page, 'panel_ficheros_zeta.md'));
        await page.screenshot({ path: path.join(SHOTS, 'dark-search.png') });
        await page.keyboard.press('Escape');
        await page.emulateMedia({ colorScheme: 'light' });

        await page.setViewportSize({ width: 390, height: 844 });
        await pressDoubleShift(page);
        await category(page, 'files').click();
        await searchUntil(page, 'pfz', searchOption(page, 'panel_ficheros_zeta.md'));
        await page.screenshot({ path: path.join(SHOTS, 'narrow-search.png') });
        await searchInput(page).press('Enter');
        await panel(page).waitFor({ state: 'visible', timeout: 10000 });
        await page.screenshot({ path: path.join(SHOTS, 'narrow-file-panel.png') });
        await page.setViewportSize({ width: 1440, height: 860 });

        const mockup = await ctx.page.context().newPage();
        await mockup.setViewportSize({ width: 1440, height: 860 });
        await mockup.goto(`file://${MOCKUP}`);
        await mockup.waitForTimeout(300);
        await mockup.screenshot({ path: path.join(SHOTS, 'mockup-02-vista-previa.png') });
        await mockup.close();
        ctx.assert(fs.readdirSync(SHOTS).length >= 6, `faltan capturas en ${SHOTS}`);
        console.log(`  capturas en ${SHOTS}`);
      },
    },
  ],
};

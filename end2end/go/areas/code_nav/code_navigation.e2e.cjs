// end2end/go/areas/code_nav/code_navigation.e2e.cjs
// IDE-like navigation in the file editor, in a real browser against the Go server (odd/tasks/code-navigation.md, T4, S6).
// Each test registers its own fixture repository (a Go module with a package, and a wrapped JavaScript import), and acts the
// way a person does: Ctrl/Cmd+hover and click, F12 and Shift+F12, the list with the keyboard, the long press, Alt+arrows.
//   1. definition: Ctrl+hover underlines the name; Ctrl+click opens the file that defines it, at its line
//   2. import: Ctrl+click on a Go import opens the package; on a continuation line of a wrapped JS import, the module
//   3. references: Shift+F12 lists the uses with path, line and snippet; the keyboard moves through the list and opens one
//   4. back: Alt+ArrowLeft returns to the file left, and the unsaved draft of that file is still there
//   5. states: no definition is said; the loading state shows; a node that needs an update is said as an alert; Escape closes
//   6. touch: a long press on a name opens the menu of the name under the finger
//   7. same file: a definition in the same file moves the caret to it
//   8. task panel: a file opened in the panel of a task navigates the same way, and back returns to the tab left
// Screenshots: the candidate list of the references (SMOKE_SCREENSHOT_DIR, set by run_go.sh).
const fs = require('fs');
const path = require('path');
const {
  fixtureRepo,
  registerWorkspace,
  visibleEditorText,
  cursorOnLine,
  wordPoint,
  popover,
  ctrlClickWord,
  clickWord,
  shotDir,
  pageErrors,
} = require('../../_code_navigation_helpers.cjs');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

const MARKER = `// borrador ${tag}`;
const NO_DEFINITION = /No definition of «fmt»|No se encontró ninguna definición de «fmt»/;

// Opens a project file of a workspace in its tab and waits until its editor is on screen.
async function openProjectFile(ctx, workspaceId, file) {
  await ctx.goto(`/workspaces/${workspaceId}/files/${file}`);
  await ctx.page.locator('[data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 15000 });
}

async function waitVisibleText(page, expected, timeout = 12000) {
  const deadline = Date.now() + timeout;
  let shown = '';
  while (Date.now() < deadline) {
    shown = await visibleEditorText(page);
    if (shown.includes(expected)) return shown;
    await sleep(200);
  }
  return shown;
}

// Creates a task on the workspace with the fake agent and returns its id (the way tasks.e2e opens one).
async function createTask(ctx, workspaceName, prompt) {
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name: workspaceName }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await sleep(300);
  await ctx.page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await ctx.page.getByLabel(/^Workspace/).selectOption({ label: `${workspaceName} (main)` });
  await ctx.page.getByLabel('Prompt').fill(prompt);
  await ctx.page.getByLabel('Iniciar ahora').check();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).click();
  await ctx.page.getByRole('button', { name: 'Crear tarea' }).waitFor({ state: 'detached', timeout: 15000 });
  const link = ctx.page.locator('a[href*="/tasks/"]', { hasText: prompt }).first();
  await link.waitFor({ state: 'attached', timeout: 15000 });
  await sleep(1500);
  const href = await link.getAttribute('href');
  const id = (href.match(/\/tasks\/([0-9a-f-]{36})/) || [])[1];
  ctx.assert(id, `no se obtuvo el id de la tarea "${prompt}"`);
  await ctx.goto(href);
  await ctx.page.waitForURL(/\/tasks\/[0-9a-f-]{36}/, { timeout: 15000, waitUntil: 'commit' });
  return id;
}

module.exports = {
  name: 'code_navigation',
  tests: [
    {
      name: 'code_navigation_definition: Ctrl+hover subraya el nombre y Ctrl+clic abre el fichero que lo define, en su línea',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'definition');
        const id = await registerWorkspace(ctx, `cn-definition-${tag}`, dir);
        await openProjectFile(ctx, id, 'main.go');
        const page = ctx.page;
        const point = await wordPoint(page, 'Box', { lineText: 'render.Box(' });

        await page.keyboard.down('Control');
        try {
          await page.mouse.move(point.x, point.y);
          const underlined = await page.locator('.iwf-cm-nav-link').allTextContents();
          ctx.assert(underlined.includes('Box'), `Ctrl sobre el nombre debe subrayarlo (got ${JSON.stringify(underlined)})`);
        } finally {
          await page.keyboard.up('Control');
        }
        await page.mouse.move(1, 1);
        ctx.assert((await page.locator('.iwf-cm-nav-link').count()) === 0, 'sin Ctrl no debe quedar subrayado');

        await ctrlClickWord(page, 'Box', { lineText: 'render.Box(' });
        const shown = await waitVisibleText(page, 'func Box');
        ctx.assert(shown.includes('func Box(text string) string'), `Ctrl+clic debe abrir render/box.go en la definición (got "${shown.slice(0, 120)}")`);
        ctx.assert(await cursorOnLine(page, 'func Box(text string) string {'), 'el cursor debe quedar en la línea de la definición');
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_import: Ctrl+clic en un import de Go abre el paquete; en la continuación de un import partido de JS, el módulo',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'import');
        const id = await registerWorkspace(ctx, `cn-import-${tag}`, dir);
        await openProjectFile(ctx, id, 'main.go');
        await ctrlClickWord(ctx.page, 'render', { lineText: 'example.com/app/render"' });
        const goShown = await waitVisibleText(ctx.page, 'func Box');
        ctx.assert(goShown.includes('package render'), `el import de Go debe abrir el paquete render (got "${goShown.slice(0, 120)}")`);

        // The continuation line of the wrapped import: the click is on `greet,`, the statement starts on line 1.
        await openProjectFile(ctx, id, 'app.js');
        await ctrlClickWord(ctx.page, 'greet', { lineText: '  greet,' });
        const jsShown = await waitVisibleText(ctx.page, 'export function greet');
        ctx.assert(jsShown.includes("return 'hola';"), `la continuación del import debe abrir lib/greet.js (got "${jsShown.slice(0, 120)}")`);
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_references: Shift+F12 lista los usos con ruta, línea y fragmento; el teclado elige uno y lo abre',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'references');
        const id = await registerWorkspace(ctx, `cn-references-${tag}`, dir);
        await openProjectFile(ctx, id, 'main.go');
        const page = ctx.page;
        await clickWord(page, 'Box', { lineText: 'render.Box(' });
        await page.keyboard.press('Shift+F12');

        const items = popover(page).locator('.code-nav-item');
        await items.first().waitFor({ timeout: 12000 });
        const where = await popover(page).locator('.code-nav-where').allTextContents();
        ctx.assert(where.length >= 2, `la lista debe tener varios usos (got ${JSON.stringify(where)})`);
        ctx.assert(where.some((w) => /^main\.go:\d+:\d+$/.test(w)), `debe listar el uso en main.go con línea y columna (got ${JSON.stringify(where)})`);
        ctx.assert(where.some((w) => /^render\/box\.go:\d+:\d+$/.test(w)), `debe listar el uso en render/box.go (got ${JSON.stringify(where)})`);
        const snippets = await popover(page).locator('.code-nav-snippet').allTextContents();
        ctx.assert(snippets.some((s) => s.includes('render.Box(')), `cada uso lleva su fragmento (got ${JSON.stringify(snippets)})`);
        ctx.assert(await popover(page).getAttribute('role') === 'dialog', 'la lista es un diálogo');

        fs.mkdirSync(shotDir(), { recursive: true });
        await popover(page).screenshot({ path: path.join(shotDir(), 'code-navigation-candidates.png') });
        await page.screenshot({ path: path.join(shotDir(), 'code-navigation-candidates-page.png') });

        // The keyboard moves the focus through the list, and Enter opens the chosen use.
        const first = await page.evaluate(() => document.activeElement?.textContent ?? '');
        ctx.assert(first.includes(where[0]), `el foco debe empezar en el primer uso (got "${first}")`);
        await page.keyboard.press('ArrowDown');
        const second = await page.evaluate(() => document.activeElement?.querySelector('.code-nav-where')?.textContent ?? '');
        ctx.assert(second === where[1], `ArrowDown debe pasar al segundo uso (got "${second}", want "${where[1]}")`);
        const chosen = popover(page).locator('.code-nav-item', { has: page.locator('.code-nav-where', { hasText: /^render\/box\.go:/ }) }).first();
        await chosen.focus();
        await page.keyboard.press('Enter');
        const shown = await waitVisibleText(page, 'func Box');
        ctx.assert(shown.includes('func Box'), `Enter debe abrir el uso elegido (got "${shown.slice(0, 120)}")`);
        ctx.assert((await popover(page).count()) === 0, 'al elegir, la lista se cierra');
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_back: Alt+Flecha izquierda vuelve al fichero dejado y su borrador sin guardar sigue ahí',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'back');
        const id = await registerWorkspace(ctx, `cn-back-${tag}`, dir);
        await openProjectFile(ctx, id, 'main.go');
        const page = ctx.page;
        // An unsaved draft in main.go: a line at its end, never saved.
        await clickWord(page, 'helper', { lineText: 'func helper()' });
        await page.keyboard.press('Control+End');
        await page.keyboard.insertText(`\n${MARKER}\n`);
        await page.getByText(/Cambios sin guardar|Unsaved changes/).first().waitFor({ timeout: 6000 });

        await ctrlClickWord(page, 'Box', { lineText: 'render.Box(' });
        await waitVisibleText(page, 'func Box');
        const back = page.locator('[data-code-nav-action="back"]:visible').first();
        await back.waitFor({ timeout: 6000 });
        ctx.assert(await back.isEnabled(), 'tras navegar, Atrás debe estar habilitado');

        await clickWord(page, 'func', { lineText: 'func Box' });
        await page.keyboard.press('Alt+ArrowLeft');
        const shown = await waitVisibleText(page, 'func main');
        ctx.assert(shown.includes('func main'), `Alt+Flecha izquierda debe volver a main.go (got "${shown.slice(0, 120)}")`);
        ctx.assert(shown.includes(MARKER), 'el borrador sin guardar de main.go no debe perderse al navegar');
        ctx.assert(await page.locator('[data-code-nav-action="forward"]:visible').first().isEnabled(), 'tras volver, Adelante debe estar habilitado');

        await page.keyboard.press('Alt+ArrowRight');
        const again = await waitVisibleText(page, 'func Box');
        ctx.assert(again.includes('func Box'), `Alt+Flecha derecha debe volver a render/box.go (got "${again.slice(0, 120)}")`);
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_states: sin definición se dice; se ve el estado de carga; un nodo que debe actualizarse se avisa; Escape cierra',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'states');
        const id = await registerWorkspace(ctx, `cn-states-${tag}`, dir);
        await openProjectFile(ctx, id, 'main.go');
        const page = ctx.page;

        await clickWord(page, 'fmt', { lineText: 'fmt.Println' });
        await page.keyboard.press('F12');
        await popover(page).locator('.code-nav-msg').filter({ hasText: NO_DEFINITION }).first().waitFor({ timeout: 12000 });

        // The node that predates the routes answers 426 after a while: the loading state shows first, then the message.
        await page.keyboard.press('Escape');
        ctx.assert((await popover(page).count()) === 0, 'Escape cierra la ventana');
        const focused = await page.evaluate(() => Boolean(document.activeElement?.closest?.('[data-code-mount]')));
        ctx.assert(focused, 'al cerrar con Escape, el foco vuelve al editor');

        await page.route('**/project-tree/navigate/definitions*', async (route) => {
          await sleep(1200);
          await route.fulfill({
            status: 426,
            contentType: 'application/json',
            body: JSON.stringify({ error: { code: 'node_needs_update', message: 'el nodo necesita actualizarse' } }),
          });
        });
        try {
          await clickWord(page, 'Box', { lineText: 'render.Box(' });
          await page.keyboard.press('F12');
          const loading = popover(page).locator('.code-nav-msg', { hasText: /Buscando|Searching/ });
          await loading.first().waitFor({ timeout: 6000 });
          const alert = popover(page).locator('[role="alert"]', { hasText: 'el nodo necesita actualizarse' });
          await alert.first().waitFor({ timeout: 8000 });
        } finally {
          await page.unroute('**/project-tree/navigate/definitions*');
        }
        await page.keyboard.press('Escape');
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_touch: una pulsación larga sobre un nombre abre el menú de ese nombre',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'touch');
        const id = await registerWorkspace(ctx, `cn-touch-${tag}`, dir);
        await openProjectFile(ctx, id, 'main.go');
        const page = ctx.page;
        const point = await wordPoint(page, 'Box', { lineText: 'render.Box(' });
        // A touch held still: the pointer goes down on the word and nothing moves it for the long press.
        await page.evaluate(({ x, y }) => {
          const target = document.elementFromPoint(x, y);
          target.dispatchEvent(new PointerEvent('pointerdown', { pointerType: 'touch', isPrimary: true, clientX: x, clientY: y, bubbles: true, cancelable: true, button: 0 }));
        }, point);
        const menu = popover(page).locator('.code-nav-item');
        await menu.first().waitFor({ timeout: 4000 });
        const labels = await menu.allTextContents();
        ctx.assert(labels.some((l) => /definición|definition/i.test(l)) && labels.some((l) => /referencias|references/i.test(l)), `el menú ofrece definición y referencias (got ${JSON.stringify(labels)})`);
        await menu.filter({ hasText: /definición|definition/i }).first().click();
        const shown = await waitVisibleText(page, 'func Box');
        ctx.assert(shown.includes('func Box'), `el menú debe llevar a la definición (got "${shown.slice(0, 120)}")`);
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_same_file: la definición en el mismo fichero mueve el cursor a su línea',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'same');
        const id = await registerWorkspace(ctx, `cn-same-${tag}`, dir);
        await openProjectFile(ctx, id, 'main.go');
        const page = ctx.page;
        const before = await page.locator('[data-code-mount] .cm-content').first().innerText();
        await clickWord(page, 'helper', { lineText: '\thelper()' });
        await page.keyboard.press('F12');
        await sleep(400);
        const cursor = await page.evaluate(() => {
          const caret = document.querySelector('.cm-content .cm-cursor-primary, .cm-cursor');
          const line = [...document.querySelectorAll('.cm-content .cm-line')].find((l) => l.textContent === 'func helper() {}');
          if (!caret || !line) return null;
          const c = caret.getBoundingClientRect();
          const l = line.getBoundingClientRect();
          return c.top >= l.top - 2 && c.bottom <= l.bottom + 2;
        });
        ctx.assert(cursor === true, 'el cursor debe estar en la línea de la definición (func helper)');
        ctx.assert((await popover(page).count()) === 0, 'una sola definición en el mismo fichero no abre la lista');
        ctx.assert((await page.locator('[data-code-mount] .cm-content').first().innerText()) === before, 'no se cambia el texto del fichero');
      },
    },
    {
      name: 'code_navigation_toolbar: los botones de la barra llevan a la definición y vuelven, sin atajos de teclado',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'toolbar');
        const id = await registerWorkspace(ctx, `cn-toolbar-${tag}`, dir);
        await openProjectFile(ctx, id, 'main.go');
        const page = ctx.page;
        await clickWord(page, 'Box', { lineText: 'render.Box(' });
        await page.locator('[data-code-nav-action="definition"]:visible').first().click();
        const shown = await waitVisibleText(page, 'func Box');
        ctx.assert(shown.includes('func Box'), `el botón Ir a la definición debe abrir render/box.go (got "${shown.slice(0, 120)}")`);

        // The pane that shows box.go: its Atrás goes back to main.go, and its Adelante is then enabled.
        const boxPane = page.locator('form', { has: page.locator('.cm-content', { hasText: 'func Box' }) }).first();
        const back = boxPane.locator('[data-code-nav-action="back"]');
        await back.waitFor({ timeout: 6000 });
        ctx.assert(await back.isEnabled(), 'Atrás debe estar habilitado tras navegar');
        await back.click();
        const returned = await waitVisibleText(page, 'func main');
        ctx.assert(returned.includes('func main'), `Atrás debe volver a main.go (got "${returned.slice(0, 120)}")`);
        await page.waitForFunction(() => {
          const forward = [...document.querySelectorAll('form')].find((form) => form.querySelector('.cm-content')?.textContent.includes('func Box'))
            ?.querySelector('[data-code-nav-action="forward"]');
          return forward && !forward.disabled;
        }, null, { timeout: 6000 });
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_task_panel: en el panel de una tarea, Ctrl+clic abre el fichero en otra pestaña y Alt+Flecha vuelve',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'panel');
        const workspaceName = `cn-panel-${tag}`;
        await registerWorkspace(ctx, workspaceName, dir);
        const prompt = `cn-panel-task-${tag}`;
        const taskId = await createTask(ctx, workspaceName, prompt);
        const page = ctx.page;

        // The file opens in the panel of the task, as the task search and the chat links open it.
        await page.evaluate((detail) => {
          document.dispatchEvent(new CustomEvent('iwf:open-file', { detail, bubbles: true }));
        }, { taskId, key: `task:${taskId}:main.go`, title: 'main.go', url: `/tasks/${taskId}/file?scope=${taskId}&path=main.go`, line: 10 });
        await page.locator('[data-task-files] [data-task-file-body] [data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 20000 }).catch(async (error) => {
          const state = await page.evaluate(() => {
            const panel = document.querySelector('[data-task-files]');
            const body = document.querySelector('[data-task-file-body]');
            return {
              panels: document.querySelectorAll('[data-task-files]').length,
              panelHidden: panel?.hidden ?? null,
              panelMobile: panel?.hasAttribute('data-mobile-hidden') ?? null,
              tabs: [...document.querySelectorAll('[data-task-file-select]')].map((t) => t.textContent),
              bodyHidden: body?.hidden ?? null,
              bodyHtml: body ? body.outerHTML.slice(0, 600) : null,
              width: window.innerWidth,
            };
          });
          throw new Error(`el panel no muestra main.go: ${JSON.stringify(state)} (${error.message.split('\n')[0]})`);
        });

        // An unsaved draft in main.go of the panel: it must still be there when the panel comes back to it.
        await clickWord(page, 'helper', { lineText: 'func helper()' });
        await page.keyboard.press('Control+End');
        await page.keyboard.insertText(`\n${MARKER}\n`);

        await ctrlClickWord(page, 'Box', { lineText: 'render.Box(' });
        await page.locator('[data-task-files] [data-task-file-select]', { hasText: 'box.go' }).first().waitFor({ timeout: 15000 });
        const shown = await waitVisibleText(page, 'func Box');
        ctx.assert(shown.includes('func Box'), `Ctrl+clic debe abrir render/box.go en el panel (got "${shown.slice(0, 120)}")`);
        ctx.assert(await cursorOnLine(page, 'func Box(text string) string {'), 'en el panel, el cursor debe quedar en la línea de la definición');

        await clickWord(page, 'func', { lineText: 'func Box' });
        await page.keyboard.press('Alt+ArrowLeft');
        const back = await waitVisibleText(page, 'func main');
        ctx.assert(back.includes('func main'), `Alt+Flecha izquierda debe volver a main.go en el panel (got "${back.slice(0, 120)}")`);
        ctx.assert(back.includes(MARKER), 'el borrador sin guardar de main.go en el panel no debe perderse al navegar');
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
  ],
};

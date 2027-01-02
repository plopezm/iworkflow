// end2end/go/areas/code_nav/code_navigation_diff.e2e.cjs
// Code navigation from the lines of a diff, and from an unsaved draft, in a real browser against the Go server
// (odd/tasks/code-navigation.md, T5 = S7, and the follow-up c of T4). Each test registers its own fixture repository, creates a
// task on it with the fake agent, changes its worktree through git, and acts on the diff tab the way a person does.
//   1. definition: Ctrl+click on a name of an added line opens the file that defines it in the task files panel, at its line
//   2. import: Ctrl+click on an import of an added line opens the package (the line is the one of the new file)
//   3. removed import: Ctrl+click on a removed line never asks the server for an import (its line is not in the new file)
//   4. keyboard: a selected word of a focused line goes to its definition with F12 and lists its references with Shift+F12
//   5. touch: a long press on a name of a diff line opens the menu of that name
//   6. draft: an import on an unsaved draft is not sent; the popover asks to save, and after the save it opens the package
// Each test checks the panel or the popover and the requests of the page, and that the page raised no JavaScript error.
const { execFileSync } = require('child_process');
const fs = require('fs');
const path = require('path');
const {
  fixtureRepo,
  registerWorkspace,
  visibleEditorText,
  popover,
  ctrlClickWord,
  clickWord,
  pageErrors,
} = require('../../_code_navigation_helpers.cjs');

const tag = `${Date.now()}`;
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const IMPORTS = '/project-tree/navigate/imports';

// Creates a task on the workspace with the fake agent and returns its id (the way code_navigation.e2e opens one).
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
  return id;
}

// The worktree of the task: the other worktree of the fixture repository (the task branch is checked out there).
function taskWorktree(repoDir) {
  const out = execFileSync('git', ['-C', repoDir, 'worktree', 'list', '--porcelain'], { encoding: 'utf8' });
  const trees = out.split('\n').filter((l) => l.startsWith('worktree ')).map((l) => l.slice(9));
  const wt = trees.find((t) => path.resolve(t) !== path.resolve(repoDir));
  if (!wt) throw new Error(`no hay worktree de la tarea en ${repoDir}`);
  return wt;
}

// Changes the worktree of the task and commits it, so the diff of the task shows the change.
function commitInTask(wt, message, edit) {
  edit(wt);
  const git = (...args) => execFileSync('git', ['-C', wt, '-c', 'user.name=t', '-c', 'user.email=t@l', ...args], { stdio: 'ignore' });
  git('add', '-A');
  git('commit', '-qm', message);
}

// The diff tab of a task, with the card of a file open and its code on screen.
async function openDiffCard(ctx, taskId, file) {
  const page = ctx.page;
  await ctx.goto(`/tasks/${taskId}/diff`);
  const header = page.locator('.diff-card-header', { hasText: file }).first();
  await header.waitFor({ timeout: 20000 });
  const card = page.locator('details.diff-card', { has: page.locator('.diff-card-header', { hasText: file }) }).first();
  if (!(await card.evaluate((el) => el.open))) await header.click();
  await page.locator('.diff-table [data-code-text]').first().waitFor({ timeout: 20000 });
  return card;
}

// The row of the diff that holds `lineText` in its code (the first one), and the word inside it.
async function diffWordPoint(page, lineText, word) {
  const point = await page.evaluate(({ lineText, word }) => {
    for (const span of document.querySelectorAll('.diff-table [data-code-text]')) {
      if (!span.dataset.codeText.includes(lineText)) continue;
      const walker = document.createTreeWalker(span, NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const from = node.textContent.indexOf(word);
        if (from < 0) continue;
        const range = document.createRange();
        range.setStart(node, from);
        range.setEnd(node, from + word.length);
        const box = range.getBoundingClientRect();
        return { x: box.left + box.width / 2, y: box.top + box.height / 2 };
      }
    }
    return null;
  }, { lineText, word });
  if (!point) throw new Error(`no se encuentra "${word}" en una línea del diff que contiene "${lineText}"`);
  return point;
}

// Selects a word of a diff line with a double click (the cell takes the focus), as a person does. The cell is scrolled into view
// first, and the double click lands on the word inside it: the layout moves when a dock pane opens beside the diff.
async function selectDiffWord(page, lineText, word) {
  const cell = page.locator('.diff-table [data-code-text]', { hasText: lineText }).first();
  await cell.scrollIntoViewIfNeeded();
  const at = await cell.evaluate((span, wanted) => {
    const walker = document.createTreeWalker(span, NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      const from = node.textContent.indexOf(wanted);
      if (from < 0) continue;
      const range = document.createRange();
      range.setStart(node, from);
      range.setEnd(node, from + wanted.length);
      const box = range.getBoundingClientRect();
      const own = span.getBoundingClientRect();
      return { x: box.left - own.left + box.width / 2, y: box.top - own.top + box.height / 2 };
    }
    return null;
  }, word);
  if (!at) throw new Error(`no se encuentra "${word}" en la línea "${lineText}"`);
  await cell.dblclick({ position: at });
}

// The text of the task files panel: the editor of the file the panel shows.
async function panelText(page) {
  return page.evaluate(() => {
    const body = document.querySelector('[data-task-files] [data-task-file-body]:not([hidden])');
    const content = body?.querySelector('[data-code-mount] .cm-content');
    return content ? content.innerText : '';
  });
}

async function waitPanelText(page, expected, timeout = 12000) {
  const deadline = Date.now() + timeout;
  let shown = '';
  while (Date.now() < deadline) {
    shown = await panelText(page);
    if (shown.includes(expected)) return shown;
    await sleep(200);
  }
  return shown;
}

// Counts the requests of the page to the imports endpoint from now on.
function trackImports(page) {
  const seen = [];
  const onRequest = (request) => {
    if (request.url().includes(IMPORTS)) seen.push(request.url());
  };
  page.on('request', onRequest);
  return { seen, stop: () => page.off('request', onRequest) };
}

module.exports = {
  name: 'code_navigation_diff',
  tests: [
    {
      name: 'code_navigation_diff_definition: Ctrl+clic en un nombre de una línea añadida abre su definición en el panel de la tarea',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'diff-def');
        const workspace = `cnd-def-${tag}`;
        await registerWorkspace(ctx, workspace, dir);
        const taskId = await createTask(ctx, workspace, `cnd-def-task-${tag}`);
        commitInTask(taskWorktree(dir), 'añade una llamada', (wt) => {
          fs.appendFileSync(path.join(wt, 'main.go'), '\nfunc added() string { return render.Box("x") }\n');
        });
        const page = ctx.page;
        await openDiffCard(ctx, taskId, 'main.go');
        await ctrlClickDiffWord(page, 'render.Box("x")', 'Box');

        const shown = await waitPanelText(page, 'func Box');
        ctx.assert(shown.includes('func Box(text string) string'), `Ctrl+clic en el diff debe abrir render/box.go en el panel (got "${shown.slice(0, 160)}")`);
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_diff_hover_morph: Ctrl+pasar subraya el nombre de una línea del diff, y tras un refresco del diff sigue navegando',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'diff-hover');
        const workspace = `cnd-hover-${tag}`;
        await registerWorkspace(ctx, workspace, dir);
        const taskId = await createTask(ctx, workspace, `cnd-hover-task-${tag}`);
        commitInTask(taskWorktree(dir), 'añade una llamada', (wt) => {
          fs.appendFileSync(path.join(wt, 'main.go'), '\nfunc added() string { return render.Box("x") }\n');
        });
        const page = ctx.page;
        await openDiffCard(ctx, taskId, 'main.go');
        const point = await diffWordPoint(page, 'render.Box("x")', 'Box');
        await page.keyboard.down('Control');
        try {
          await page.mouse.move(point.x, point.y);
          const underlined = await page.evaluate(() => (globalThis.CSS?.highlights?.has('iwf-diff-nav') ?? false));
          ctx.assert(underlined, 'Ctrl sobre el nombre de una línea del diff debe subrayarlo');
        } finally {
          await page.keyboard.up('Control');
        }
        await page.mouse.move(1, 1);
        const cleared = await page.evaluate(() => !(globalThis.CSS?.highlights?.has('iwf-diff-nav') ?? false));
        ctx.assert(cleared, 'sin Ctrl no debe quedar subrayado');

        // A refresh of the diff (the region morphs after a save elsewhere): the lines keep their navigation.
        const [refresh] = await Promise.all([
          page.waitForResponse((r) => r.url().includes(`/tasks/${taskId}/diff`) && r.request().method() === 'GET', { timeout: 15000 }),
          page.evaluate(() => document.body.dispatchEvent(new Event('iwf-diff-saved', { bubbles: true }))),
        ]);
        ctx.assert(refresh.ok(), `el refresco del diff debe responder bien (status ${refresh.status()})`);
        await sleep(800);
        const still = await page.evaluate(() => document.querySelectorAll('.diff-table [data-code-text][data-diff-new-line]').length);
        ctx.assert(still > 0, 'tras el refresco las líneas del diff siguen con su línea del fichero nuevo');
        await ctrlClickDiffWord(page, 'render.Box("x")', 'Box');
        const shown = await waitPanelText(page, 'func Box');
        ctx.assert(shown.includes('func Box'), `tras el refresco, Ctrl+clic debe seguir abriendo la definición (got "${shown.slice(0, 160)}")`);
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_diff_import: Ctrl+clic en un import de una línea añadida abre el paquete',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'diff-import');
        const workspace = `cnd-import-${tag}`;
        await registerWorkspace(ctx, workspace, dir);
        const taskId = await createTask(ctx, workspace, `cnd-import-task-${tag}`);
        commitInTask(taskWorktree(dir), 'añade un fichero con import', (wt) => {
          fs.writeFileSync(path.join(wt, 'extra.go'), 'package main\n\nimport "example.com/app/render"\n\nfunc extra() string { return render.Box("y") }\n');
        });
        const page = ctx.page;
        await openDiffCard(ctx, taskId, 'extra.go');
        const imports = trackImports(page);
        await ctrlClickDiffWord(page, 'import "example.com/app/render"', 'render');
        const shown = await waitPanelText(page, 'package render');
        imports.stop();
        ctx.assert(shown.includes('package render'), `el import de una línea añadida debe abrir el paquete render (got "${shown.slice(0, 160)}")`);
        ctx.assert(imports.seen.length >= 1, 'el import se resuelve en el servidor con la línea del fichero nuevo');
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_diff_removed: una línea quitada nunca pide un import con su número antiguo',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'diff-removed');
        const workspace = `cnd-removed-${tag}`;
        await registerWorkspace(ctx, workspace, dir);
        const taskId = await createTask(ctx, workspace, `cnd-removed-task-${tag}`);
        commitInTask(taskWorktree(dir), 'quita el import', (wt) => {
          const file = path.join(wt, 'main.go');
          fs.writeFileSync(file, fs.readFileSync(file, 'utf8').replace('\t"example.com/app/render"\n', ''));
        });
        const page = ctx.page;
        await openDiffCard(ctx, taskId, 'main.go');
        const removed = page.locator('.diff-table td.diff-cell-del [data-code-text]', { hasText: 'example.com/app/render' }).first();
        await removed.waitFor({ timeout: 12000 });
        const imports = trackImports(page);
        await ctrlClickDiffWord(page, '"example.com/app/render"', 'render');
        await sleep(1500);
        imports.stop();
        ctx.assert(imports.seen.length === 0, `una línea quitada no debe pedir un import al servidor (got ${JSON.stringify(imports.seen)})`);
        ctx.assert(!(await panelText(page)).includes('package render'), 'una línea quitada no debe abrir el paquete');
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_diff_keyboard: con una palabra seleccionada en la línea, F12 va a la definición y Shift+F12 lista usos',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'diff-keys');
        const workspace = `cnd-keys-${tag}`;
        await registerWorkspace(ctx, workspace, dir);
        const taskId = await createTask(ctx, workspace, `cnd-keys-task-${tag}`);
        commitInTask(taskWorktree(dir), 'añade una llamada', (wt) => {
          fs.appendFileSync(path.join(wt, 'main.go'), '\nfunc added() string { return render.Box("x") }\n');
        });
        const page = ctx.page;
        await openDiffCard(ctx, taskId, 'main.go');
        await selectDiffWord(page, 'render.Box("x")', 'Box');
        await page.keyboard.press('F12');
        const shown = await waitPanelText(page, 'func Box');
        ctx.assert(shown.includes('func Box'), `F12 con la palabra seleccionada debe abrir su definición (got "${shown.slice(0, 160)}")`);

        // The task page that received the file covers the diff in the same group: the diff comes back for the second step.
        await openDiffCard(ctx, taskId, 'main.go');
        await selectDiffWord(page, 'render.Box("x")', 'Box');
        await page.keyboard.press('Shift+F12');
        const items = popover(page).locator('.code-nav-item');
        const listed = await items.first().waitFor({ timeout: 12000 }).then(() => true, () => false);
        if (!listed) {
          const state = await page.evaluate(() => ({
            popover: document.querySelector('.code-nav-pop')?.textContent ?? null,
            selection: String(window.getSelection()),
            active: document.activeElement ? `${document.activeElement.tagName}.${document.activeElement.className}` : null,
          }));
          throw new Error(`Shift+F12 sobre la palabra seleccionada no muestra usos: ${JSON.stringify(state)}`);
        }
        const where = await popover(page).locator('.code-nav-where').allTextContents();
        ctx.assert(where.some((w) => /^main\.go:\d+:\d+$/.test(w)), `Shift+F12 debe listar el uso en main.go (got ${JSON.stringify(where)})`);
        await page.keyboard.press('Escape');
        ctx.assert((await popover(page).count()) === 0, 'Escape cierra la lista');
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_diff_touch: una pulsación larga sobre un nombre de una línea del diff abre su menú',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'diff-touch');
        const workspace = `cnd-touch-${tag}`;
        await registerWorkspace(ctx, workspace, dir);
        const taskId = await createTask(ctx, workspace, `cnd-touch-task-${tag}`);
        commitInTask(taskWorktree(dir), 'añade una llamada', (wt) => {
          fs.appendFileSync(path.join(wt, 'main.go'), '\nfunc added() string { return render.Box("x") }\n');
        });
        const page = ctx.page;
        await openDiffCard(ctx, taskId, 'main.go');
        const point = await diffWordPoint(page, 'render.Box("x")', 'Box');
        await page.evaluate(({ x, y }) => {
          const target = document.elementFromPoint(x, y);
          target.dispatchEvent(new PointerEvent('pointerdown', { pointerType: 'touch', isPrimary: true, clientX: x, clientY: y, bubbles: true, cancelable: true, button: 0 }));
        }, point);
        const menu = popover(page).locator('.code-nav-item');
        await menu.first().waitFor({ timeout: 4000 });
        const labels = await menu.allTextContents();
        ctx.assert(labels.some((l) => /definición|definition/i.test(l)) && labels.some((l) => /referencias|references/i.test(l)), `el menú ofrece definición y referencias (got ${JSON.stringify(labels)})`);
        await menu.filter({ hasText: /definición|definition/i }).first().click();
        const shown = await waitPanelText(page, 'func Box');
        ctx.assert(shown.includes('func Box'), `el menú debe llevar a la definición (got "${shown.slice(0, 160)}")`);
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
    {
      name: 'code_navigation_dirty_import: un import en un borrador sin guardar no se envía; se pide guardar y luego abre el paquete',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'dirty-import');
        const workspace = `cnd-dirty-${tag}`;
        const id = await registerWorkspace(ctx, workspace, dir);
        await ctx.goto(`/workspaces/${id}/files/main.go`);
        const page = ctx.page;
        await page.locator('[data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 15000 });
        // A line at the top of the draft moves every line below it: the import is on line 7 of the draft, 6 of the saved file.
        await clickWord(page, 'package', { lineText: 'package main' });
        await page.keyboard.press('Control+Home');
        await page.keyboard.insertText('// borrador\n');
        await page.getByText(/Cambios sin guardar|Unsaved changes/).first().waitFor({ timeout: 6000 });

        const imports = trackImports(page);
        await ctrlClickWord(page, 'render', { lineText: 'example.com/app/render"' });
        const asked = popover(page).locator('.code-nav-msg', { hasText: /[Gg]uarda|[Ss]ave/ });
        await asked.first().waitFor({ timeout: 6000 });
        await sleep(500);
        ctx.assert(imports.seen.length === 0, `con un borrador sin guardar no se debe enviar el import (got ${JSON.stringify(imports.seen)})`);
        await page.keyboard.press('Escape');

        await clickWord(page, 'borrador', { lineText: '// borrador' });
        await page.keyboard.press('Control+s');
        await page.getByText(/Cambios sin guardar|Unsaved changes/).first().waitFor({ state: 'detached', timeout: 12000 });
        // The save swaps the form and its editor is created again: the line is on screen before the click.
        await waitPanelOrDockText(page, 'example.com/app/render"');
        await ctrlClickWord(page, 'render', { lineText: 'example.com/app/render"' });
        const shown = await waitPanelOrDockText(page, 'package render');
        imports.stop();
        ctx.assert(shown.includes('package render'), `guardado el fichero, el import debe abrir el paquete render (got "${shown.slice(0, 160)}")`);
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
  ],
};

// A Ctrl click on a word of a diff line.
async function ctrlClickDiffWord(page, lineText, word) {
  const point = await diffWordPoint(page, lineText, word);
  await page.keyboard.down('Control');
  try {
    await page.mouse.move(point.x, point.y);
    await page.mouse.click(point.x, point.y, { modifiers: ['Control'] });
  } finally {
    await page.keyboard.up('Control');
  }
}

// The visible editor text of the page (the dock pane of a workspace file, or the panel of a task file).
async function waitPanelOrDockText(page, expected, timeout = 12000) {
  const deadline = Date.now() + timeout;
  let shown = '';
  while (Date.now() < deadline) {
    shown = await visibleEditorText(page);
    if (shown.includes(expected)) return shown;
    await sleep(200);
  }
  return shown;
}

// end2end/go/areas/code_nav/code_navigation_mobile.e2e.cjs
// Code navigation with touch on a phone, in a real browser against the Go server (odd/tasks/code-navigation.md, T4, T5, S6, S7).
// The phone is an emulated 390px device with touch (hasTouch, isMobile) and its gestures are real touch input: CDP
// Input.dispatchTouchEvent, held for ~600 ms for a long press. The workspace and its task are set up on the desktop page (the
// board sidebar is hidden on a phone), then the phone opens the pages.
//   1. editor: a long press on a name opens the menu of that name; it fits the viewport, its items are 44 px targets, and it
//      survives the release and the clicks that follow it
//   2. editor: the menu leads to the references list; the list fits, its items are tappable, a tap opens the file at its line,
//      and the back button returns to the file left
//   3. editor: a short tap and a drag that moves the finger do not open the menu
//   4. task panel: a long press in the file of a task opens the menu; a tap on the definition opens the file in the panel
//   5. diff: a long press on a name of a diff line opens its menu, which fits the viewport; the tap leads to the definition
// Screenshots (SMOKE_SCREENSHOT_DIR, set by run_go.sh): the menu, the references list, the panel and the diff with its menu.
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');
const { BASE, LANG } = require('../../../harness.cjs');
const {
  fixtureRepo,
  registerWorkspace,
  visibleEditorText,
  cursorOnLine,
  popover,
  shotDir,
  pageErrors,
} = require('../../_code_navigation_helpers.cjs');

const tag = `${Date.now()}`;
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
// The target size a finger needs (WCAG 2.5.5 and the iOS and Android guidance).
const MIN_TARGET = 44;
// Held long enough to be a long press (the code fires at 500 ms).
const LONG_MS = 600;
const LINE_BOX = '\tfmt.Println(render.Box("hola"))';
const LINE_FUNC_BOX = 'func Box(text string) string {';

// A phone context of the harness browser: 390x844, touch, the language cookie the suite uses. Closed by the caller.
async function phone(ctx) {
  const context = await ctx.page.context().browser().newContext({
    viewport: { width: 390, height: 844 },
    hasTouch: true,
    isMobile: true,
    deviceScaleFactor: 2,
  });
  await context.addCookies([{ name: 'iw-lang', value: LANG, url: BASE }]);
  const page = await context.newPage();
  const problems = [];
  page.on('pageerror', (error) => problems.push(`[pageerror] ${error.message}`));
  page.on('dialog', (dialog) => dialog.accept());
  return {
    page,
    context,
    assert: (cond, msg) => {
      if (!cond) throw new Error(msg);
    },
    goto: async (target) => {
      await page.goto(BASE + target, { waitUntil: 'domcontentloaded' });
      await page.waitForTimeout(400);
    },
    getProblems: () => problems,
    close: () => context.close(),
  };
}

// The CDP session of the page: the touch input goes through it.
const touchSession = (page) => page.context().newCDPSession(page);

async function touchDown(cdp, point) {
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: point.x, y: point.y }] });
}
async function touchMove(cdp, point) {
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: point.x, y: point.y }] });
}
async function touchUp(cdp) {
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
}

// A finger held still on a point for `ms`: a long press when ms is over the long press time, a tap when it is short.
async function holdAt(cdp, point, ms) {
  await touchDown(cdp, point);
  await sleep(ms);
  await touchUp(cdp);
}

// A finger that goes down, moves `dy` pixels in steps over `ms`, and lifts (a scroll).
async function dragFrom(cdp, point, dy, ms) {
  await touchDown(cdp, point);
  const steps = 8;
  for (let step = 1; step <= steps; step++) {
    await touchMove(cdp, { x: point.x, y: point.y + (dy * step) / steps });
    await sleep(ms / steps);
  }
  await sleep(600);
  await touchUp(cdp);
}

// The centre of a locator on the screen (scrolled into view first).
async function centreOf(locator) {
  await locator.scrollIntoViewIfNeeded();
  const box = await locator.boundingBox();
  if (!box) throw new Error('el elemento no se ve en pantalla');
  return { x: box.x + box.width / 2, y: box.y + box.height / 2, box };
}

// The centre of a word of the visible editor or diff, scrolled into view, as the finger would meet it.
async function wordCentre(page, needle, lineText, scope = '[data-code-mount] .cm-content .cm-line') {
  const line = page.locator(scope, { hasText: lineText }).first();
  await line.scrollIntoViewIfNeeded();
  await page.waitForTimeout(150);
  const point = await page.evaluate(({ needle, lineText, scope }) => {
    for (const line of document.querySelectorAll(scope)) {
      if (!line.textContent.includes(lineText)) continue;
      const walker = document.createTreeWalker(line, NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const from = node.textContent.indexOf(needle);
        if (from < 0) continue;
        const range = document.createRange();
        range.setStart(node, from);
        range.setEnd(node, from + needle.length);
        const box = range.getBoundingClientRect();
        return { x: box.left + box.width / 2, y: box.top + box.height / 2 };
      }
    }
    return null;
  }, { needle, lineText, scope });
  if (!point) throw new Error(`no se encuentra "${needle}" en la línea que contiene "${lineText}"`);
  return point;
}

// Installs the record of the native input a long press may cause: a context menu, a click, a change of the text selection.
async function recordNativeInput(page) {
  await page.evaluate(() => {
    window.__native = { contextmenu: 0, click: 0, selection: 0 };
    document.addEventListener('contextmenu', () => { window.__native.contextmenu += 1; }, true);
    document.addEventListener('click', () => { window.__native.click += 1; }, true);
    document.addEventListener('selectionchange', () => { window.__native.selection += 1; });
  });
}
const readNativeInput = (page) => page.evaluate(() => window.__native);

// Whether the caret of the visible editor sits on the word: its x lies inside the box of the word's text on its line.
async function caretOnWord(page, needle, lineText) {
  return page.evaluate(({ needle, lineText }) => {
    for (const mount of document.querySelectorAll('[data-code-mount]')) {
      if (mount.offsetParent === null) continue;
      const caret = mount.querySelector('.cm-cursor-primary');
      if (!caret) continue;
      const c = caret.getBoundingClientRect();
      for (const line of mount.querySelectorAll('.cm-line')) {
        if (!line.textContent.includes(lineText)) continue;
        const walker = document.createTreeWalker(line, NodeFilter.SHOW_TEXT);
        for (let node = walker.nextNode(); node; node = walker.nextNode()) {
          const from = node.textContent.indexOf(needle);
          if (from < 0) continue;
          const range = document.createRange();
          range.setStart(node, from);
          range.setEnd(node, from + needle.length);
          const w = range.getBoundingClientRect();
          return c.left >= w.left - 2 && c.left <= w.right + 2;
        }
      }
    }
    return false;
  }, { needle, lineText });
}

// Whether the caret is on the word within `ms`. The native press moves the caret, and that can land after the popover has opened,
// so the check polls until the caret is there or the time is up (the same assertion, read again for `ms`).
async function caretOnWordSoon(page, needle, lineText, ms) {
  const until = Date.now() + ms;
  while (Date.now() < until) {
    if (await caretOnWord(page, needle, lineText)) return true;
    await sleep(100);
  }
  return caretOnWord(page, needle, lineText);
}

// Whether the popover appears within `ms`. A probe: not appearing is one of its answers, so `ms` is kept as given.
async function popoverShows(page, ms) {
  try {
    await popover(page).waitFor({ state: 'visible', timeout: ms, probe: true });
    return true;
  } catch {
    return false;
  }
}

// The box of the popover lies inside the viewport (every edge on the screen).
async function fitsViewport(page, locator) {
  const box = await locator.boundingBox();
  const view = page.viewportSize();
  if (!box) return { fits: false, box: null, view };
  const fits = box.x >= -0.5 && box.y >= -0.5 && box.x + box.width <= view.width + 0.5 && box.y + box.height <= view.height + 0.5;
  return { fits, box, view };
}

// The item is the element a finger meets at its centre: nothing covers it.
async function isHit(page, item) {
  const { x, y } = await centreOf(item);
  return item.evaluate((node, point) => {
    const hit = document.elementFromPoint(point.x, point.y);
    return !!hit && node.contains(hit);
  }, { x, y });
}

// Every item of a list is a target: 44 px at least, uncovered at its centre, and on the screen.
async function checkItems(ctx, page, items, label) {
  const count = await items.count();
  ctx.assert(count >= 1, `${label}: no hay elementos`);
  const report = [];
  for (let index = 0; index < count; index++) {
    const item = items.nth(index);
    const { box } = await centreOf(item);
    const hit = await isHit(page, item);
    const text = (await item.innerText()).replace(/\s+/g, ' ').trim();
    report.push({ text, w: Math.round(box.width), h: Math.round(box.height), hit });
    ctx.assert(box.width >= MIN_TARGET - 0.5 && box.height >= MIN_TARGET - 0.5,
      `${label}: «${text}» mide ${Math.round(box.width)}x${Math.round(box.height)}, menos de ${MIN_TARGET}px`);
    ctx.assert(hit, `${label}: «${text}» no es el elemento que recibe el toque en su centro`);
  }
  return report;
}

async function shot(page, name) {
  fs.mkdirSync(shotDir(), { recursive: true });
  const abs = path.join(shotDir(), name);
  await page.screenshot({ path: abs });
  console.log(`  screenshot: ${abs}`);
  return abs;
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

// Opens a project file of a workspace on the phone and waits until its editor is on the screen.
async function openProjectFile(m, workspaceId, file) {
  await m.goto(`/workspaces/${workspaceId}/files/${file}`);
  await m.page.locator('[data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 15000 });
}

// The pane of the editor that shows a text, and its toolbar buttons.
const paneWith = (page, text) => page.locator('form', { has: page.locator('.cm-content', { hasText: text }) }).first();

// Creates a task on the workspace with the fake agent on the desktop page and returns its id (the way the desktop specs do).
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

// The diff tab of a task on the phone, with the card of a file open and its code on the screen.
async function openDiffCard(m, taskId, file) {
  const page = m.page;
  await m.goto(`/tasks/${taskId}/diff`);
  const header = page.locator('.diff-card-header', { hasText: file }).first();
  await header.waitFor({ timeout: 20000 });
  const card = page.locator('details.diff-card', { has: page.locator('.diff-card-header', { hasText: file }) }).first();
  if (!(await card.evaluate((el) => el.open))) await header.click();
  await page.locator('.diff-table [data-code-text]').first().waitFor({ timeout: 20000 });
  return card;
}

// The menu of a long press: the definition and the references of the name, and the list of the popover.
const menuItems = (page) => popover(page).locator('.code-nav-item');

module.exports = {
  name: 'code_navigation_mobile',
  tests: [
    {
      name: 'code_navigation_mobile_menu: una pulsación larga en el editor abre el menú del nombre, que cabe en pantalla y sobrevive a soltar',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'mobile-menu');
        const id = await registerWorkspace(ctx, `cnm-menu-${tag}`, dir);
        const m = await phone(ctx);
        try {
          const page = m.page;
          await openProjectFile(m, id, 'main.go');
          const cdp = await touchSession(page);
          const point = await wordCentre(page, 'Box', 'render.Box(');
          await recordNativeInput(page);
          await holdAt(cdp, point, LONG_MS);

          ctx.assert(await popoverShows(page, 2500), 'una pulsación larga sobre «Box» debe abrir el menú');
          ctx.assert(await caretOnWordSoon(page, 'Box', 'render.Box(', 5000), 'el cursor debe quedar sobre la palabra pulsada, no solo en su línea');
          const labels = await menuItems(page).allTextContents();
          ctx.assert(labels.some((l) => /definición|definition/i.test(l)) && labels.some((l) => /referencias|references/i.test(l)),
            `el menú ofrece definición y referencias (got ${JSON.stringify(labels)})`);

          const fit = await fitsViewport(page, popover(page));
          ctx.assert(fit.fits, `el menú debe caber en la pantalla: ${JSON.stringify(fit)}`);
          const items = await checkItems(ctx, page, menuItems(page), 'menú');

          // The release and the clicks after it do not close the menu: wait past the synthetic click of the release.
          await sleep(1200);
          ctx.assert(await popover(page).count() === 1 && await popover(page).isVisible(), 'el menú debe seguir abierto tras soltar el dedo');
          // What the native input did meanwhile (evidence for the report): a context menu, a click, a selection change.
          console.log(`  native input after the long press: ${JSON.stringify(await readNativeInput(page))}`);
          ctx.assert(await cursorOnLine(page, LINE_BOX), 'el cursor debe quedar en la línea del nombre pulsado');
          const shotPath = await shot(page, 'mobile-editor-menu.png');
          console.log(`  menu items: ${JSON.stringify(items)}`);
          console.log(`  menu box: ${JSON.stringify(fit.box)} viewport: ${JSON.stringify(fit.view)} shot: ${shotPath}`);
          ctx.assert(pageErrors(m).length === 0, `la página lanzó errores de JS: ${pageErrors(m).join(' | ')}`);
        } finally {
          await m.close();
        }
      },
    },
    {
      name: 'code_navigation_mobile_references: el menú lleva a la lista de referencias, que se toca y abre el fichero en su línea; Atrás vuelve',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'mobile-refs');
        const id = await registerWorkspace(ctx, `cnm-refs-${tag}`, dir);
        const m = await phone(ctx);
        try {
          const page = m.page;
          await openProjectFile(m, id, 'main.go');
          const cdp = await touchSession(page);
          await holdAt(cdp, await wordCentre(page, 'Box', 'render.Box('), LONG_MS);
          ctx.assert(await popoverShows(page, 2500), 'la pulsación larga debe abrir el menú');

          await menuItems(page).filter({ hasText: /referencias|references/i }).first().tap();
          const refs = popover(page).locator('.code-nav-item');
          await refs.first().waitFor({ timeout: 12000 });
          ctx.assert((await refs.count()) >= 2, `la lista debe tener varios usos (got ${await refs.count()})`);
          const fit = await fitsViewport(page, popover(page));
          ctx.assert(fit.fits, `la lista de referencias debe caber en la pantalla: ${JSON.stringify(fit)}`);
          const items = await checkItems(ctx, page, refs, 'lista de referencias');
          const shotPath = await shot(page, 'mobile-references-list.png');
          console.log(`  references: ${JSON.stringify(items)} shot: ${shotPath}`);

          // The use on line 4 of box.go is the func itself; line 3 is its comment, which is the first use listed.
          await refs.filter({ hasText: /render\/box\.go:4:/ }).first().tap();
          const shown = await waitVisibleText(page, LINE_FUNC_BOX);
          ctx.assert(shown.includes('func Box'), `tocar el uso debe abrir render/box.go (got "${shown.slice(0, 120)}")`);
          ctx.assert(await cursorOnLine(page, LINE_FUNC_BOX), 'el fichero debe abrir en la línea del uso');
          ctx.assert(await popover(page).count() === 0, 'al elegir, la lista se cierra');

          // Atrás: the pane that shows box.go goes back to main.go with a tap.
          const back = paneWith(page, 'func Box').locator('[data-code-nav-action="back"]');
          await back.waitFor({ timeout: 6000 });
          ctx.assert(await back.isEnabled(), 'Atrás debe estar habilitado tras navegar');
          await back.tap();
          const returned = await waitVisibleText(page, 'func main');
          ctx.assert(returned.includes('func main'), `Atrás debe volver a main.go (got "${returned.slice(0, 120)}")`);
          ctx.assert(pageErrors(m).length === 0, `la página lanzó errores de JS: ${pageErrors(m).join(' | ')}`);
        } finally {
          await m.close();
        }
      },
    },
    {
      name: 'code_navigation_mobile_gestures: un toque corto y un arrastre no abren el menú',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'mobile-gestures');
        const id = await registerWorkspace(ctx, `cnm-gestures-${tag}`, dir);
        const m = await phone(ctx);
        try {
          const page = m.page;
          await openProjectFile(m, id, 'main.go');
          const clipped = await page.$$eval('[data-code-nav-action]', (buttons) =>
            buttons.filter((b) => b.offsetParent && b.getBoundingClientRect().right > window.innerWidth).map((b) => b.textContent.trim()));
          ctx.assert(clipped.length === 0, `botones de navegación fuera de la pantalla: ${clipped.join(', ')}`);
          const cdp = await touchSession(page);
          const point = await wordCentre(page, 'Box', 'render.Box(');

          await holdAt(cdp, point, 120);
          await sleep(900);
          ctx.assert(await popover(page).count() === 0, 'un toque corto no debe abrir el menú');

          await dragFrom(cdp, point, 90, 500);
          await sleep(300);
          ctx.assert(await popover(page).count() === 0, 'un arrastre (desplazamiento) no debe abrir el menú');
          ctx.assert(pageErrors(m).length === 0, `la página lanzó errores de JS: ${pageErrors(m).join(' | ')}`);
        } finally {
          await m.close();
        }
      },
    },
    {
      name: 'code_navigation_mobile_panel: en el panel de una tarea, la pulsación larga abre el menú y la definición se abre en el panel; Atrás vuelve',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'mobile-panel');
        const workspaceName = `cnm-panel-${tag}`;
        await registerWorkspace(ctx, workspaceName, dir);
        const taskId = await createTask(ctx, workspaceName, `cnm-panel-task-${tag}`);
        const m = await phone(ctx);
        try {
          const page = m.page;
          await m.goto(`/tasks/${taskId}`);
          // The file opens in the panel of the task, as the task search and the chat links open it.
          await page.evaluate((detail) => {
            document.dispatchEvent(new CustomEvent('iwf:open-file', { detail, bubbles: true }));
          }, { taskId, key: `task:${taskId}:main.go`, title: 'main.go', url: `/tasks/${taskId}/file?scope=${taskId}&path=main.go`, line: 10 });
          await page.locator('[data-task-files] [data-task-file-body] [data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 20000 });

          const cdp = await touchSession(page);
          await holdAt(cdp, await wordCentre(page, 'Box', 'render.Box('), LONG_MS);
          ctx.assert(await popoverShows(page, 2500), 'la pulsación larga en el panel debe abrir el menú');
          const fit = await fitsViewport(page, popover(page));
          ctx.assert(fit.fits, `el menú del panel debe caber en la pantalla: ${JSON.stringify(fit)}`);
          await checkItems(ctx, page, menuItems(page), 'menú del panel');
          await shot(page, 'mobile-panel-menu.png');

          await menuItems(page).filter({ hasText: /definición|definition/i }).first().tap();
          const shown = await waitVisibleText(page, LINE_FUNC_BOX);
          ctx.assert(shown.includes('func Box'), `la definición debe abrirse en el panel (got "${shown.slice(0, 120)}")`);
          await page.locator('[data-task-files] [data-task-file-select]', { hasText: 'box.go' }).first().waitFor({ timeout: 15000 });

          const back = paneWith(page, 'func Box').locator('[data-code-nav-action="back"]');
          await back.waitFor({ timeout: 6000 });
          await back.tap();
          const returned = await waitVisibleText(page, 'func main');
          ctx.assert(returned.includes('func main'), `Atrás debe volver a main.go en el panel (got "${returned.slice(0, 120)}")`);
          ctx.assert(pageErrors(m).length === 0, `la página lanzó errores de JS: ${pageErrors(m).join(' | ')}`);
        } finally {
          await m.close();
        }
      },
    },
    {
      name: 'code_navigation_mobile_diff: una pulsación larga sobre un nombre de una línea del diff abre su menú, que cabe; la definición se abre en el panel',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'mobile-diff');
        const workspaceName = `cnm-diff-${tag}`;
        await registerWorkspace(ctx, workspaceName, dir);
        const taskId = await createTask(ctx, workspaceName, `cnm-diff-task-${tag}`);
        commitInTask(taskWorktree(dir), 'añade una llamada', (wt) => {
          fs.appendFileSync(path.join(wt, 'main.go'), '\nfunc added() string { return render.Box("x") }\n');
        });
        const m = await phone(ctx);
        try {
          const page = m.page;
          await openDiffCard(m, taskId, 'main.go');
          const cdp = await touchSession(page);
          const cell = '.diff-table [data-code-text]';
          const point = await wordCentre(page, 'Box', 'render.Box("x")', cell);
          await holdAt(cdp, point, LONG_MS);
          ctx.assert(await popoverShows(page, 2500), 'la pulsación larga sobre «Box» de una línea del diff debe abrir el menú');
          const labels = await menuItems(page).allTextContents();
          ctx.assert(labels.some((l) => /definición|definition/i.test(l)) && labels.some((l) => /referencias|references/i.test(l)),
            `el menú del diff ofrece definición y referencias (got ${JSON.stringify(labels)})`);
          const fit = await fitsViewport(page, popover(page));
          ctx.assert(fit.fits, `el menú del diff debe caber en la pantalla: ${JSON.stringify(fit)}`);
          await checkItems(ctx, page, menuItems(page), 'menú del diff');
          await shot(page, 'mobile-diff-menu.png');

          await menuItems(page).filter({ hasText: /definición|definition/i }).first().tap();
          const shown = await waitVisibleText(page, LINE_FUNC_BOX);
          ctx.assert(shown.includes('func Box'), `la definición debe abrirse desde el diff (got "${shown.slice(0, 120)}")`);
          ctx.assert(pageErrors(m).length === 0, `la página lanzó errores de JS: ${pageErrors(m).join(' | ')}`);
        } finally {
          await m.close();
        }
      },
    },
  ],
};

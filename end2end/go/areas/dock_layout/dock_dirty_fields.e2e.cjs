// end2end/go/areas/dock_layout/dock_dirty_fields.e2e.cjs
// Every dock layout operation (split of a group, move of a tab to a new split, move of a tab into another group,
// close of another tab, resize of a divider) re-renders the dock. The text the user typed in a form that stays on
// screen is not saved anywhere, so the dock must keep it: the title input, the prompt textarea, a checkbox and a select
// of the create composer survive each operation. The composer is the only pane of the suite with all four control kinds.
const helpers = require('../../_task_creation_helpers.cjs');

const TITLE = 'Título que no se pierde';
const PROMPT = 'Prompt a medias que no se pierde';
const SETTINGS_TAB = '#dock [data-dock-tab-button]:has-text("Configuración")';
// The group that holds the composer: the only group of the dock with its prompt. Its menu is the one the tests open.
const COMPOSER_GROUP = '#dock [data-dock-group]:has(textarea[name=prompt])';
const groupMenu = (page) => page.locator(COMPOSER_GROUP).getByRole('button', { name: 'Opciones del grupo' }).first();

function composerPaneOf(page) {
  return page.locator('[data-dock-pane]').filter({ has: page.locator('textarea[name=prompt]') });
}

// Fills the composer with values that differ from the server defaults, so a reload would be visible.
async function fillComposer(page) {
  const pane = composerPaneOf(page);
  await pane.locator('input[name=title]').fill(TITLE);
  await pane.locator('textarea[name=prompt]').fill(PROMPT);
  const box = pane.locator('input[name=start_now]');
  if (await box.isChecked()) await box.uncheck(); else await box.check();
  const select = pane.locator('select[name=priority]');
  const current = await select.inputValue();
  const other = await select.evaluate((el, value) => Array.from(el.options).find((o) => o.value !== value).value, current);
  await select.selectOption(other);
  return { startNow: await box.isChecked(), priority: other };
}

async function composerState(page) {
  const pane = composerPaneOf(page);
  return {
    title: await pane.locator('input[name=title]').inputValue(),
    prompt: await pane.locator('textarea[name=prompt]').inputValue(),
    startNow: await pane.locator('input[name=start_now]').isChecked(),
    priority: await pane.locator('select[name=priority]').inputValue(),
    visible: await pane.first().isVisible().catch(() => false),
  };
}

// Waits until the dock has no request in flight (htmx marks the element that sends one) and the frames after it have been
// painted: the state a user sees once an action is over. Real signals only; no fixed delay.
async function settleDock(page) {
  await page.waitForFunction(() => !document.querySelector('.htmx-request'), null, { timeout: 15000 });
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
}

// After an action the pane may be re-rendered by a second request: the typed values come back with it. This waits for them
// to be back (up to 15 s); when they never are, the check that follows (assertKept) reports the values it finds.
async function valuesBack(page, expected) {
  await page.waitForFunction((values) => {
    const pane = [...document.querySelectorAll('#dock [data-dock-pane]')].find((p) => p.querySelector('textarea[name=prompt]'));
    return pane && pane.querySelector('input[name=title]')?.value === values.title && pane.querySelector('textarea[name=prompt]')?.value === values.prompt;
  }, { title: expected.title, prompt: expected.prompt }, { timeout: 15000 }).catch(() => {});
}

function assertKept(ctx, before, after, op) {
  ctx.assert(after.visible, `${op}: el formulario sigue visible`);
  ctx.assert(after.title === before.title, `${op}: el título se conserva (después "${after.title}")`);
  ctx.assert(after.prompt === before.prompt, `${op}: el prompt se conserva (después "${after.prompt}")`);
  ctx.assert(after.startNow === before.startNow, `${op}: la casilla se conserva (después ${after.startNow})`);
  ctx.assert(after.priority === before.priority, `${op}: el select se conserva (después "${after.priority}")`);
}

async function openComposer(ctx) {
  const ws = await helpers.registerRepo(ctx, 'dock-dirty');
  await helpers.openCreate(ctx, ws);
  const page = ctx.page;
  // A second tab in the same group, so "close another tab" has a target and the composer is not alone.
  await page.locator('#sidebar-panel a.sidebar-nav', { hasText: 'Configuración' }).first().click();
  await page.locator(SETTINGS_TAB).first().waitFor({ timeout: 10000 });
  await page.getByRole('tab', { name: /Nueva tarea/ }).first().click();
  await composerPaneOf(page).locator('input[name=title]').waitFor({ state: 'visible', timeout: 10000 });
}

async function groupOfComposer(page) {
  return composerPaneOf(page).first().evaluate((pane) => pane.closest('[data-dock-group]')?.dataset.dockGroup ?? '');
}

module.exports = {
  name: 'dock_dirty_fields',
  tests: [
    {
      name: 'dock: partir un grupo, mover una pestaña a un split nuevo y cerrar otra conservan lo escrito',
      fn: async (ctx) => {
        const page = ctx.page;
        await openComposer(ctx);
        const expected = await fillComposer(page);
        const before = await composerState(page);
        ctx.assert(before.title === TITLE && before.prompt === PROMPT, 'el formulario tiene lo escrito antes de la operación');

        // Move the composer tab to a new split on the right (move_to_new_split).
        await groupMenu(page).click();
        await page.locator(COMPOSER_GROUP).getByRole('button', { name: 'Mover pestaña a la derecha' }).first().click();
        await page.locator('[data-dock-pane]').filter({ has: page.locator('textarea[name=prompt]') }).first().waitFor({ timeout: 10000 });
        await page.waitForFunction(() => document.querySelectorAll('#dock [data-dock-group]').length >= 2, null, { timeout: 10000 });
        await settleDock(page);
        await valuesBack(page, { ...before, ...expected });
        await valuesBack(page, { ...before, ...expected });
        assertKept(ctx, { ...before, ...expected }, await composerState(page), 'mover a split');

        // Split the group of the composer (split_group).
        await groupMenu(page).click();
        await page.locator(COMPOSER_GROUP).getByRole('button', { name: 'Dividir a la derecha' }).first().click();
        await settleDock(page);
        await valuesBack(page, { ...before, ...expected });
        await valuesBack(page, { ...before, ...expected });
        assertKept(ctx, { ...before, ...expected }, await composerState(page), 'dividir grupo');

        // Close the settings tab (close_tab): another tab of the layout goes away.
        const settingsTab = page.locator(SETTINGS_TAB).first();
        if (await settingsTab.count()) {
          await settingsTab.locator('.dock-tab-close').click();
          await settleDock(page);
        }
        await valuesBack(page, { ...before, ...expected });
        assertKept(ctx, { ...before, ...expected }, await composerState(page), 'cerrar otra pestaña');
      },
    },
    {
      name: 'dock: mover una pestaña entre grupos (arrastre) y redimensionar un divisor conservan lo escrito',
      fn: async (ctx) => {
        const page = ctx.page;
        await openComposer(ctx);
        const expected = await fillComposer(page);
        const before = { ...(await composerState(page)), ...expected };

        // Make two groups first: the composer goes to a split on the right, the settings tab stays in the first group.
        await groupMenu(page).click();
        await page.locator(COMPOSER_GROUP).getByRole('button', { name: 'Mover pestaña a la derecha' }).first().click();
        await page.waitForFunction(() => document.querySelectorAll('#dock [data-dock-group]').length >= 2, null, { timeout: 10000 });
        await settleDock(page);
        await valuesBack(page, before);
        assertKept(ctx, before, await composerState(page), 'mover a split (previo)');

        // Drag the settings tab onto the composer's group (move_tab, zone center).
        const composerGroup = await groupOfComposer(page);
        // The drop zones are hidden until a drag starts, so Playwright's dragTo cannot aim at them: the drag is the same
        // sequence of DOM events a browser sends (dragstart on the tab, dragover and drop on the zone, dragend), with one
        // DataTransfer shared by them, as dock.js reads it.
        await page.evaluate(({ tabSel, zoneSel }) => {
          const tab = document.querySelector(tabSel);
          const zone = document.querySelector(zoneSel);
          const dataTransfer = new DataTransfer();
          tab.dispatchEvent(new DragEvent('dragstart', { bubbles: true, cancelable: true, dataTransfer }));
          zone.dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, dataTransfer }));
          zone.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer }));
          tab.dispatchEvent(new DragEvent('dragend', { bubbles: true, dataTransfer }));
        }, { tabSel: `#dock [data-dock-tab-button][data-dock-path="/settings"]`, zoneSel: `#dock [data-dock-zone="center"][data-dock-group="${composerGroup}"]` });
        await settleDock(page);
        // The moved tab becomes the active one of the group: the composer is shown again by its own tab.
        await page.locator('#dock [data-dock-tab-button]', { hasText: /Nueva tarea/ }).first().click();
        await settleDock(page);
        await valuesBack(page, before);
        assertKept(ctx, before, await composerState(page), 'mover pestaña entre grupos');

        // Resize the divider between the two groups (set on release, layout is stored).
        const divider = page.locator('#dock [data-dock-divider]').first();
        const box = await divider.boundingBox();
        ctx.assert(box, 'hay un divisor que arrastrar');
        await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
        await page.mouse.down();
        await page.mouse.move(box.x + box.width / 2 + 60, box.y + box.height / 2, { steps: 5 });
        await page.mouse.up();
        await settleDock(page);
        await valuesBack(page, before);
        assertKept(ctx, before, await composerState(page), 'redimensionar divisor');
      },
    },
    {
      name: 'dock: un menú del grupo abierto sigue abierto cuando la página se desplaza bajo él (sigue a su disparador)',
      fn: async (ctx) => {
        const page = ctx.page;
        await openComposer(ctx);
        await fillComposer(page);
        const trigger = page.locator(COMPOSER_GROUP).getByRole('button', { name: 'Opciones del grupo' }).first();
        await trigger.click();
        const panel = page.locator(COMPOSER_GROUP).locator('[data-menu-panel]').first();
        await panel.waitFor({ state: 'visible', timeout: 5000 });
        // The browser sends a scroll event from the container that moved (here: the group's own container, a scroll of
        // the page that leaves the trigger where it is). The menu follows its trigger: it is placed again and stays open.
        await trigger.evaluate((button) => button.parentElement.dispatchEvent(new Event('scroll')));
        // Two frames: the scroll event of the container has been dispatched and handled by then.
        await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
        ctx.assert(await panel.isVisible(), 'el menú sigue abierto tras el desplazamiento (el disparador sigue a la vista)');
        ctx.assert(await trigger.getAttribute('aria-expanded') === 'true', 'el disparador sigue marcado como abierto');
      },
    },
    {
      name: 'dock: el menú ⋯ de un grupo partido se abre dentro de la ventana y el foco por teclado no desplaza el dock',
      fn: async (ctx) => {
        const page = ctx.page;
        await openComposer(ctx);
        // Two groups: the composer moves to a split on the right, so its menu sits far from the window's left edge.
        await groupMenu(page).click();
        await page.locator(COMPOSER_GROUP).getByRole('button', { name: 'Mover pestaña a la derecha' }).first().click();
        await page.waitForFunction(() => document.querySelectorAll('#dock [data-dock-group]').length >= 2, null, { timeout: 10000 });
        await settleDock(page);

        // Scroll offsets of the dock and its containers, before the menu opens: the check is that the keyboard leaves them as they are.
        const scrolled = () => page.evaluate(() => [...document.querySelectorAll('#dock *')].filter((e) => e.scrollLeft || e.scrollTop).map((e) => `${e.tagName}.${e.className}:${e.scrollLeft},${e.scrollTop}`));
        const before = await scrolled();

        // The menu opens from its trigger by the keyboard (Enter on the focused button).
        const trigger = groupMenu(page);
        await trigger.focus();
        await page.keyboard.press('Enter');
        const panel = page.locator(COMPOSER_GROUP).locator('[data-menu-panel]').first();
        await panel.waitFor({ state: 'visible', timeout: 5000 });
        // A fixed menu is pinned to the window: its panel lies inside the viewport, not shifted by the tab bar it sits in.
        const vp = await page.evaluate(() => ({ w: window.innerWidth, h: window.innerHeight }));
        const box = await panel.boundingBox();
        ctx.assert(box && box.x >= 0 && box.x + box.width <= vp.w, `el menú debía quedar dentro de la ventana (x=${box && box.x}, ancho=${box && box.width}, ventana=${vp.w})`);

        // Tab through every enabled entry: each one gets the focus, is inside the window and keeps the menu open.
        const entries = await panel.locator('button.menu-item:not([disabled])').count();
        ctx.assert(entries >= 2, `el menú debía tener varias opciones (${entries})`);
        for (let i = 0; i < entries; i += 1) {
          await page.keyboard.press('Tab');
          const focused = await page.evaluate(() => {
            const el = document.activeElement;
            const r = el.getBoundingClientRect();
            return { inMenu: Boolean(el.closest('[data-menu-panel]')), text: el.textContent.trim(), x: r.left, right: r.right, y: r.top, bottom: r.bottom, w: window.innerWidth, h: window.innerHeight };
          });
          ctx.assert(focused.inMenu, `el foco por teclado debía estar en el menú (opción ${i + 1}, en "${focused.text}")`);
          ctx.assert(focused.x >= 0 && focused.right <= focused.w && focused.y >= 0 && focused.bottom <= focused.h, `la opción "${focused.text}" debía verse en la ventana al recibir el foco`);
          ctx.assert(await panel.isVisible(), `el menú debía seguir abierto al recibir el foco la opción "${focused.text}"`);
        }
        ctx.assert(JSON.stringify(await scrolled()) === JSON.stringify(before), `el foco no debía desplazar ningún contenedor del dock (antes ${JSON.stringify(before)}, después ${JSON.stringify(await scrolled())})`);
      },
    },
  ],
};

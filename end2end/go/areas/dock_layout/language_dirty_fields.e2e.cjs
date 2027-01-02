// end2end/go/areas/dock_layout/language_dirty_fields.e2e.cjs
// A language change re-renders the open dock panes in place (language.js re-fetches them and morphs their content). The
// text the user typed in a form that stays on screen is not saved anywhere: the morph must keep it. The composer of the
// create tab holds a text input, a textarea, a checkbox and selects; the title, the prompt, the checkbox and the priority
// select are rendered at once, so they are checked here. The workspace choice is loaded by the form after the morph (its
// slot fetches the fields on load), so it is not part of this check.
// The composer stays visible in its group while the settings (where the language is chosen) sit in a split beside it.
// The language is restored to Spanish at the end, the state the rest of the suite expects.
const helpers = require('../../_task_creation_helpers.cjs');

const TITLE = 'Título a medias';
const PROMPT = 'Prompt a medias, sin enviar';
const SETTINGS_GROUP = '[data-dock-group]:has([data-dock-pane][data-path="/settings"])';

// The composer pane is the dock pane that holds the prompt of the create form (only the create tab has one). The
// workspace select is not used to find it: the form loads that slot after a morph, so it can be missing for a moment.
function composerPaneOf(page) {
  return page.locator('[data-dock-pane]').filter({ has: page.locator('textarea[name=prompt]') });
}

// Reads the values of the composer fields as the user left them.
async function composerState(page) {
  const pane = composerPaneOf(page);
  return {
    title: await pane.locator('input[name=title]').inputValue(),
    prompt: await pane.locator('textarea[name=prompt]').inputValue(),
    startNow: await pane.locator('input[name=start_now]').isChecked(),
    priority: await pane.locator('select[name=priority]').inputValue(),
    visible: await pane.isVisible(),
  };
}

// Switches the language with the buttons of the settings pane and waits until the document language follows.
async function switchLanguage(ctx, button, lang) {
  await ctx.page.getByRole('button', { name: button }).first().click();
  await ctx.page.waitForFunction((code) => document.documentElement.lang === code, lang, { timeout: 10000 });
  await helpers.sleep(800);
}

module.exports = {
  name: 'language_dirty_fields',
  tests: [
    {
      name: 'idioma: un formulario a medias y visible en el dock conserva lo escrito (texto, textarea, casilla y select)',
      fn: async (ctx) => {
        const page = ctx.page;
        const ws = await helpers.registerRepo(ctx, 'lang-dirty');
        await helpers.openCreate(ctx, ws);

        // Settings open as a tab of the same group, then the tab moves to a split on the right: the composer is shown
        // in its own group and both panes are on screen. The layout is set before the composer is filled, because a
        // move of a tab re-mounts the panes of the layout (the fields typed before it are not kept).
        await page.locator('#sidebar-panel a.sidebar-nav', { hasText: 'Configuración' }).first().click();
        await page.locator(SETTINGS_GROUP).getByRole('button', { name: 'Opciones del grupo' }).first().click();
        await page.getByRole('button', { name: 'Mover pestaña a la derecha' }).first().click();
        await page.getByRole('button', { name: 'Deutsch' }).first().waitFor({ timeout: 10000 });
        await page.getByRole('tab', { name: /Nueva tarea/ }).first().click();
        ctx.assert((await composerState(page)).visible, 'el formulario queda visible junto a la configuración');

        // The fields are changed against their server defaults, so the morph has different values to overwrite.
        const pane = composerPaneOf(page);
        const startBox = pane.locator('input[name=start_now]');
        const startDefault = await startBox.isChecked();
        await pane.locator('input[name=title]').fill(TITLE);
        await pane.locator('textarea[name=prompt]').fill(PROMPT);
        if (startDefault) await startBox.uncheck(); else await startBox.check();
        const priority = pane.locator('select[name=priority]');
        const priorityDefault = await priority.inputValue();
        const priorityOther = await priority.evaluate((select, current) => Array.from(select.options).find((o) => o.value !== current).value, priorityDefault);
        await priority.selectOption(priorityOther);
        const before = await composerState(page);
        ctx.assert(before.title === TITLE && before.prompt === PROMPT && before.startNow === !startDefault && before.priority === priorityOther, `el formulario tiene lo escrito antes del cambio (${JSON.stringify(before)})`);

        // The pane is re-fetched and morphed: its markup changes to the new language, and the fields keep their values.
        const markupBefore = await pane.first().innerHTML();
        await switchLanguage(ctx, 'Deutsch', 'de');
        await helpers.sleep(300);
        ctx.assert((await pane.first().innerHTML()) !== markupBefore, 'el formulario cambia al alemán (el morph llegó a sus campos)');

        const after = await composerState(page);
        ctx.assert(after.title === TITLE, `el título escrito se conserva (después "${after.title}")`);
        ctx.assert(after.prompt === PROMPT, `el prompt escrito se conserva (después "${after.prompt}")`);
        ctx.assert(after.startNow === !startDefault, `la casilla cambiada se conserva (después ${after.startNow}, default ${startDefault})`);
        ctx.assert(after.priority === priorityOther, `el select cambiado se conserva (antes "${priorityOther}", después "${after.priority}")`);

        await switchLanguage(ctx, 'Español', 'es');
      },
    },
  ],
};

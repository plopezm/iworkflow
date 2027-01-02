// end2end/go/areas/dock_layout/language_dock_panes.e2e.cjs
// A language change re-renders every loaded dock pane in place (language.js). Two things must hold:
//   1. a loaded pane that is hidden (another tab of its group is active) is re-fetched too: its request is sent, not
//      dropped. htmx.ajax without a source element shares the body's request slot, and that slot keeps only the last of
//      the requests queued behind one in flight, so a board pane was skipped when a settings pane was asked after it.
//   2. a value chosen in a select that a slot loads after the morph (the workspace of the create form) is restored once
//      the slot has loaded, and the base branch that depends on it too.
// The language is restored to Spanish at the end, the state the rest of the suite expects.
const helpers = require('../../_task_creation_helpers.cjs');

const SETTINGS_TAB_LINK = '#sidebar-panel a.sidebar-nav';

// Switches the language with the buttons of the settings pane and waits until the document language follows.
async function switchLanguage(ctx, button, lang) {
  await ctx.page.locator('#dock [data-dock-pane][data-path="/settings"]').getByRole('button', { name: button }).first().click();
  await ctx.page.waitForFunction((code) => document.documentElement.lang === code, lang, { timeout: 10000 });
}

// Puts the language back to Spanish through its cookie, so a failed test cannot leave the next one in German.
async function restoreSpanish(ctx) {
  const settings = ctx.page.locator('#dock [data-dock-pane][data-path="/settings"]').first();
  if (await settings.count()) {
    await settings.getByRole('button', { name: 'Español' }).first().click().catch(() => {});
    await ctx.page.waitForFunction(() => document.documentElement.lang === 'es', null, { timeout: 10000 }).catch(() => {});
  }
  await ctx.page.context().addCookies([{ name: 'iw-lang', value: 'es', url: ctx.page.url() }]);
}

// The pane that holds the prompt of the create form (only the create tab has one).
function composerPaneOf(page) {
  return page.locator('#dock [data-dock-pane]').filter({ has: page.locator('textarea[name=prompt]') });
}

module.exports = {
  name: 'language_dock_panes',
  tests: [
    {
      name: 'idioma: un panel del dock oculto y cargado se vuelve a pedir (la petición no se descarta)',
      fn: async (ctx) => {
        try {
          const page = ctx.page;
          const ws = await helpers.registerRepo(ctx, 'lang-hidden-board');
          await helpers.openBoard(ctx, ws.name);
          const boardPath = await page.locator('#dock [data-dock-pane][data-path^="/board/"]').first().getAttribute('data-path');
          ctx.assert(boardPath, 'el tablero está abierto en el dock');

          // Settings opens in the same group: the board pane stays loaded and becomes hidden.
          await page.locator(SETTINGS_TAB_LINK, { hasText: 'Configuración' }).first().click();
          await page.locator('#dock [data-dock-pane][data-path="/settings"]').first().waitFor({ timeout: 10000 });
          await page.waitForFunction((path) => {
            const pane = document.querySelector(`#dock [data-dock-pane][data-path="${path}"]`);
            return pane && pane.classList.contains('hidden') && pane.dataset.loaded === 'true';
          }, boardPath, { timeout: 10000 });

          // The request for the hidden board pane is waited for as a request (no fixed delay): it must be sent during the change.
          const sent = page.waitForRequest((request) => request.url().includes('/dock/pane') && request.url().includes(encodeURIComponent(boardPath)), { timeout: 15000 }).then(() => true, () => false);
          await switchLanguage(ctx, 'Deutsch', 'de');
          const requested = (await sent) ? [boardPath] : [];

          ctx.assert(requested.length >= 1, `el panel oculto del tablero se vuelve a pedir al cambiar el idioma (peticiones: ${requested.length})`);
          await switchLanguage(ctx, 'Español', 'es');
        } finally {
          await restoreSpanish(ctx);
        }
      },
    },
    {
      name: 'idioma: el workspace elegido en el formulario, y su rama base, se restauran cuando su slot carga',
      fn: async (ctx) => {
        try {
          const page = ctx.page;
          // The board belongs to one workspace and the form chooses another, with a develop branch. The choice then differs from
          // the server default of the re-rendered form, so its restore (and the branch list it loads) is what is checked.
          const board = await helpers.registerRepo(ctx, 'lang-board');
          const ws = await helpers.registerRepo(ctx, 'lang-workspace', { develop: true });
          await helpers.openBoard(ctx, board.name);
          await page.getByRole('button', { name: 'Nueva tarea' }).first().click();
          const createSelect = page.locator('form:has(select[name=workspace_id]):visible select[name=workspace_id]');
          await createSelect.waitFor({ state: 'visible', timeout: 10000 });
          await createSelect.selectOption({ label: `${ws.name} (main)` });
          const pane = composerPaneOf(page);
          const workspaceSelect = pane.locator('select[name=workspace_id]');
          const workspaceValue = await workspaceSelect.inputValue();
          ctx.assert(workspaceValue, 'el workspace está elegido antes del cambio de idioma');

          // The base branch is loaded by the select's own change: wait for the list that offers develop, then pick it.
          const branch = pane.locator('select[name=base_branch]').first();
          await page.waitForFunction(() => {
            const form = [...document.querySelectorAll('#dock [data-dock-pane]')].find((p) => p.querySelector('textarea[name=prompt]'));
            return !!form?.querySelector('select[name=base_branch] option[value="develop"]');
          }, null, { timeout: 20000 });
          await branch.selectOption('develop');

          // Settings goes to a split on the right, so the create form (left) and the language buttons are both on screen.
          await page.locator(SETTINGS_TAB_LINK, { hasText: 'Configuración' }).first().click();
          await page.locator('#dock [data-dock-pane][data-path="/settings"]').first().waitFor({ timeout: 10000 });
          const settingsGroup = page.locator('#dock [data-dock-group]:has([data-dock-pane][data-path="/settings"])');
          await settingsGroup.getByRole('button', { name: 'Opciones del grupo' }).first().click();
          await settingsGroup.getByRole('button', { name: 'Mover pestaña a la derecha' }).first().click();
          await page.waitForFunction(() => document.querySelectorAll('#dock [data-dock-group]').length >= 2, null, { timeout: 10000 });
          await page.locator('#dock [data-dock-tab-button]', { hasText: /Nueva tarea/ }).first().click();
          await composerPaneOf(page).locator('select[name=workspace_id]').waitFor({ state: 'visible', timeout: 10000 });

          await switchLanguage(ctx, 'Deutsch', 'de');
          // The workspace slot and the branch select load after the morph: wait for the restored values, then read them.
          await page.waitForFunction((id) => {
            const pane = [...document.querySelectorAll('#dock [data-dock-pane]')].find((p) => p.querySelector('textarea[name=prompt]'));
            return pane && pane.querySelector('select[name=workspace_id]')?.value === id;
          }, workspaceValue, { timeout: 30000 });
          const after = await composerPaneOf(page).locator('select[name=workspace_id]').inputValue();
          ctx.assert(after === workspaceValue, `el workspace elegido se restaura tras el cambio de idioma (después "${after}", antes "${workspaceValue}")`);
          await page.waitForFunction(() => {
            const pane = [...document.querySelectorAll('#dock [data-dock-pane]')].find((p) => p.querySelector('textarea[name=prompt]'));
            return pane && pane.querySelector('select[name=base_branch]')?.value === 'develop';
          }, null, { timeout: 30000 });
          const branchAfter = await composerPaneOf(page).locator('select[name=base_branch]').first().inputValue();
          ctx.assert(branchAfter === 'develop', `la rama base que depende del workspace se restaura (después "${branchAfter}")`);

          await switchLanguage(ctx, 'Español', 'es');
        } finally {
          await restoreSpanish(ctx);
        }
      },
    },
  ],
};

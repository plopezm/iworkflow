// end2end/go/areas/code_nav/code_navigation_followups.e2e.cjs
// Follow-ups of the review of T4 (odd/tasks/code-navigation.md, T4 review), in a real browser against the Go server.
//   a. a late answer acts on nothing once its popover was replaced: a definition that answers late does not list its
//      candidates in the popover a later key press opened (the message "put the cursor on a name")
// Each test registers its own fixture repository and checks what the page shows, and that it raised no JavaScript error.
const { fixtureRepo, registerWorkspace, popover, clickWord, pageErrors, visibleEditorText } = require('../../_code_navigation_helpers.cjs');

const tag = `${Date.now()}`;
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const NO_WORD = /Put the cursor on a name first|Sitúa el cursor sobre un nombre/;

module.exports = {
  name: 'code_navigation_followups',
  tests: [
    {
      name: 'code_navigation_late_answer: una respuesta tardía no lista candidatos en la ventana que la reemplazó',
      fn: async (ctx) => {
        const dir = fixtureRepo(TMP, tag, 'late');
        const id = await registerWorkspace(ctx, `cnf-late-${tag}`, dir);
        await ctx.goto(`/workspaces/${id}/files/main.go`);
        const page = ctx.page;
        await page.locator('[data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 15000 });

        // The definitions of Box answer after 1.5 s, with two candidates: they must never reach another popover.
        const answer = JSON.stringify({
          name: 'Box',
          results: [
            { name: 'Box', kind: 'function', path: 'render/box.go', line: 4, rank: 'same_language' },
            { name: 'Box', kind: 'function', path: 'other/box.go', line: 9, rank: 'other' },
          ],
          truncated: false,
        });
        await page.route('**/project-tree/navigate/definitions*', async (route) => {
          await sleep(1500);
          await route.fulfill({ status: 200, contentType: 'application/json', body: answer });
        });
        try {
          await clickWord(page, 'Box', { lineText: 'render.Box(' });
          await page.keyboard.press('F12');
          await popover(page).locator('.code-nav-msg', { hasText: /Buscando|Searching/ }).first().waitFor({ timeout: 4000 });

          // A click on the brace dismisses the loading popover; a key with no name under the caret replaces it with a message.
          await clickWord(page, '{', { lineText: 'func main() {' });
          await page.keyboard.press('F12');
          await popover(page).locator('.code-nav-msg').filter({ hasText: NO_WORD }).first().waitFor({ timeout: 4000 });

          await sleep(2500);
          ctx.assert((await popover(page).count()) === 1, 'la ventana de la tecla sigue abierta');
          ctx.assert((await popover(page).locator('.code-nav-item').count()) === 0, 'la respuesta tardía no debe listar candidatos en la ventana que la reemplazó');
          ctx.assert(await popover(page).locator('.code-nav-msg').filter({ hasText: NO_WORD }).count() === 1, 'la ventana debe seguir diciendo que falta el nombre');
          const shown = await visibleEditorText(page);
          ctx.assert(shown.includes('func main'), 'la respuesta tardía no debe abrir ningún fichero');
        } finally {
          await page.unroute('**/project-tree/navigate/definitions*');
        }
        ctx.assert(pageErrors(ctx).length === 0, `la página lanzó errores de JS: ${pageErrors(ctx).join(' | ')}`);
      },
    },
  ],
};

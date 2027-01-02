// end2end/go/areas/dock_layout/language_morph.e2e.cjs
// Changing the language is an in-place morph, not a page load. A marker set on window survives the change (a navigation
// or reload would drop it), the document language and the translated text follow, and the dock keeps the tabs the user
// has open. The language is restored to Spanish at the end, the state the rest of the suite expects.
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitForTitle(page, expected, timeoutMs = 10000) {
  const h1 = page.locator('h1.page-title').first();
  const deadline = Date.now() + timeoutMs;
  let text = '';
  while (Date.now() < deadline) {
    text = ((await h1.textContent()) || '').trim();
    if (text.includes(expected)) return text;
    await sleep(200);
  }
  return text;
}

module.exports = {
  name: 'language_morph',
  tests: [
    {
      name: 'idioma: cambiar de idioma no navega (el marcador de window sobrevive), traduce la UI y restaura el español',
      fn: async (ctx) => {
        const page = ctx.page;
        await ctx.goto('/settings');
        const h1 = page.locator('h1.page-title').first();
        await h1.waitFor({ timeout: 10000 });
        ctx.assert(((await h1.textContent()) || '').trim() === 'Configuración', 'la UI arranca en español');

        // A window marker is the cheap proof that the page was not loaded again. The dock and its loaded pane are
        // kept as the same nodes: the change re-renders their text, it does not mount them again.
        await page.evaluate(() => {
          window.__iwfNoReloadMarker = 'alive';
          window.__iwfDock = document.getElementById('dock');
          window.__iwfPane = document.querySelector('[data-dock-pane][data-loaded]');
        });

        await page.getByRole('button', { name: 'Deutsch' }).first().click();
        const german = await waitForTitle(page, 'Einstellungen');
        ctx.assert(german.includes('Einstellungen'), `el título cambia al alemán en sitio (h1="${german}")`);
        ctx.assert((await page.evaluate(() => window.__iwfNoReloadMarker)) === 'alive', 'el cambio a alemán no recarga la página');
        ctx.assert(await page.evaluate(() => window.__iwfDock === document.getElementById('dock') && window.__iwfPane === document.querySelector('[data-dock-pane][data-loaded]')), 'el dock y su pestaña cargada siguen siendo los mismos nodos');
        ctx.assert((await page.evaluate(() => document.documentElement.lang)) === 'de', 'el atributo lang del documento pasa a de');

        // The sidebar follows the language too (its navigation labels are in the shell, not in the pane).
        const sidebarLabels = await page.locator('#sidebar-panel a.sidebar-nav').allTextContents();
        ctx.assert(sidebarLabels.length > 0, 'la barra lateral sigue presente tras el cambio');

        await page.getByRole('button', { name: 'Español' }).first().click();
        const spanish = await waitForTitle(page, 'Configuración');
        ctx.assert(spanish === 'Configuración', `el título vuelve al español en sitio (h1="${spanish}")`);
        ctx.assert((await page.evaluate(() => window.__iwfNoReloadMarker)) === 'alive', 'el cambio a español tampoco recarga la página');
        ctx.assert((await page.evaluate(() => document.documentElement.lang)) === 'es', 'el atributo lang vuelve a es');
      },
    },
  ],
};

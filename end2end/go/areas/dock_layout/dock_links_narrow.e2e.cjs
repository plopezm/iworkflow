// end2end/go/areas/dock_layout/dock_links_narrow.e2e.cjs
// A link into the dock is a morph, not a page load, on a narrow screen too. On a phone the dock opens the tab in place
// (a link beside another tab is a desktop split only), and the sidebar that holds the link is a drawer opened by the
// menu button. A window marker set before the click survives the click: a navigation or reload would drop it.
// The language is restored to Spanish at the end (the state the rest of the suite expects).
module.exports = {
  name: 'dock_links_narrow',
  tests: [
    {
      name: 'móvil: un enlace del menú abre su pestaña en el dock sin navegar (el marcador de window sobrevive)',
      fn: async (ctx) => {
        const page = ctx.page;
        await page.setViewportSize({ width: 390, height: 844 });
        await ctx.goto('/');
        await page.locator('#sidebar-panel').waitFor({ state: 'attached', timeout: 10000 });
        await page.evaluate(() => { window.__iwfNoReloadMarker = 'alive'; });

        // The drawer of the sidebar is opened by the menu button of the first group of the dock.
        await page.locator('[data-mobile-open][data-target="sidebar-panel"]').first().click();
        await page.locator('#sidebar-panel a.sidebar-nav', { hasText: 'Configuración' }).first().click();

        const h1 = page.locator('h1.page-title').first();
        await h1.waitFor({ timeout: 10000 });
        ctx.assert(((await h1.textContent()) || '').trim() === 'Configuración', 'la pestaña de configuración se abre en el dock');
        ctx.assert((await page.evaluate(() => window.__iwfNoReloadMarker)) === 'alive', 'abrir una pestaña en móvil no recarga la página');
      },
    },
  ],
};

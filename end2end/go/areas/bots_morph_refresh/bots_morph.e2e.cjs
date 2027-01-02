// end2end/go/areas/bots_morph_refresh/bots_morph.e2e.cjs
// Go-mode e2e of the bots screens' refreshes (odd/tasks/bots.md, T7d; S10: everything morphs, no full page reloads). The
// tabs are followed inside one document, an editor opened after another shows its own values, and no screen of the bots
// uses a plain swap. Run it alone with `end2end/go/run_go.sh bots_morph`.
const TAG = Date.now().toString();

// The visible copy of an element: the dock keeps the tabs that were open, hidden.
const visible = (ctx, selector) => ctx.page.locator(`${selector}:visible`);

const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// waitForValue polls an input of the visible editor until it holds the value: the editor arrives by a morph.
async function waitForValue(ctx, selector, value) {
  const deadline = Date.now() + 10000;
  for (;;) {
    const current = await visible(ctx, selector).first().inputValue().catch(() => null);
    if (current === value) return;
    if (Date.now() > deadline) throw new Error(`${selector} holds ${JSON.stringify(current)}, expected ${JSON.stringify(value)}`);
    await delay(100);
  }
}

// createProvider saves one OpenAI-compatible provider with its key. The key is typed and never shown again.
async function createProvider(ctx, name, baseURL, secret) {
  await ctx.goto('/bots/providers');
  await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
  await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
  const form = visible(ctx, '[data-provider-editor]');
  await form.locator('input[name="name"]').fill(name);
  await form.locator('select[name="kind"]').selectOption('openai');
  await form.locator('select[name="credential"]').selectOption('api_key');
  await form.locator('input[name="base_url"]').fill(baseURL);
  await form.locator('input[name="secret"]').fill(secret);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Proveedor guardado.').first().waitFor({ timeout: 10000 });
}

module.exports = {
  name: 'bots_morph',
  tests: [
    {
      name: 'bots: navegar entre pestañas no recarga el documento',
      fn: async (ctx) => {
        await ctx.goto('/bots');
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await ctx.page.evaluate(() => { window.__iwfSameDocument = 'kept'; });

        // The tab links of the list carry role=button, so they are found by their address.
        await visible(ctx, '[data-bots-section="providers"]').click();
        await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.evaluate(() => window.__iwfSameDocument)) === 'kept', 'ir a proveedores recargó el documento');

        // Permissions lives in the "Sistema" accordion of the sidebar, which starts closed.
        const system = ctx.page.locator('[data-nav-key="system"]');
        if (!(await system.getByRole('link', { name: /Permisos/ }).isVisible())) {
          await system.locator('[data-section-toggle]').click();
        }
        await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Permisos' }).first().click();
        await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.evaluate(() => window.__iwfSameDocument)) === 'kept', 'ir a permisos recargó el documento');

        // The sidebar's Bots entry reopens the bots tab where it was (the dock keeps a tab's state): on Proveedores here.
        await ctx.page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
        await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.evaluate(() => window.__iwfSameDocument)) === 'kept', 'volver a bots recargó el documento');
        // "Mis bots" of the section row brings the list back, in the same tab.
        await visible(ctx, '[data-bots-section="bots"]').click();
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.evaluate(() => window.__iwfSameDocument)) === 'kept', 'volver a la lista de bots recargó el documento');
      },
    },
    {
      name: 'proveedores: el editor de uno no muestra lo escrito en el de otro, y el secreto llega vacío',
      fn: async (ctx) => {
        const nameA = `Morph A ${TAG}`;
        const nameB = `Morph B ${TAG}`;
        const secretA = `typed-secret-a-${TAG}`;
        await createProvider(ctx, nameA, 'http://127.0.0.1:11434/v1', `sk-a-${TAG}`);
        await createProvider(ctx, nameB, 'http://127.0.0.1:1234/v1', `sk-b-${TAG}`);

        await ctx.goto('/bots/providers');
        await visible(ctx, '[data-bots-providers]').waitFor({ timeout: 10000 });
        const rowA = visible(ctx, '[data-provider]').filter({ hasText: nameA });
        const rowB = visible(ctx, '[data-provider]').filter({ hasText: nameB });
        await rowA.getByRole('button', { name: 'Editar', exact: true }).click();
        await waitForValue(ctx, '[data-provider-editor] input[name="name"]', nameA);

        // The user types into the editor of A, without saving, and then opens the editor of B.
        const editorA = visible(ctx, '[data-provider-editor]');
        await editorA.locator('input[name="name"]').fill(`Typed over ${TAG}`);
        await editorA.locator('input[name="secret"]').fill(secretA);
        await editorA.getByRole('button', { name: 'Cancelar', exact: true }).click();
        await rowB.getByRole('button', { name: 'Editar', exact: true }).click();
        await waitForValue(ctx, '[data-provider-editor] input[name="name"]', nameB);

        const editorB = visible(ctx, '[data-provider-editor]');
        ctx.assert((await editorB.locator('input[name="base_url"]').inputValue()) === 'http://127.0.0.1:1234/v1', 'el editor de B no muestra su dirección');
        ctx.assert((await editorB.locator('input[name="secret"]').inputValue()) === '', 'el campo de la clave del editor de B no llega vacío');
        ctx.assert(!(await ctx.page.content()).includes(secretA), 'la clave escrita en el editor de A aparece en la página');
      },
    },
    {
      name: 'bots: las pantallas de bots no tienen swaps planos en el navegador',
      fn: async (ctx) => {
        const screens = ['/bots', '/bots/providers', '/bots/web', '/bots/permissions'];
        for (const path of screens) {
          await ctx.goto(path);
          await visible(ctx, '[data-bots-list], [data-bots-providers], [data-bots-web], [data-bots-permissions]').first().waitFor({ timeout: 10000 });
          const swaps = await ctx.page.evaluate(() => {
            const roots = document.querySelectorAll('[data-bots-list], [data-bots-providers], [data-bots-web], [data-bots-permissions]');
            const found = [];
            for (const root of roots) {
              for (const el of [root, ...root.querySelectorAll('[hx-swap], [hx-swap-oob]')]) {
                if (el.hasAttribute('hx-swap')) found.push(['swap', el.getAttribute('hx-swap')]);
                if (el.hasAttribute('hx-swap-oob')) found.push(['oob', el.getAttribute('hx-swap-oob')]);
              }
            }
            return found;
          });
          const plain = swaps.filter(([kind, style]) => (kind === 'oob' ? style !== 'morph' : !(style.startsWith('morph:') || style === 'none')));
          ctx.assert(plain.length === 0, `${path} tiene swaps planos: ${JSON.stringify(plain)}`);
        }
      },
    },
  ],
};

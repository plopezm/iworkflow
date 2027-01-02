// end2end/go/areas/dock_layout/menu_overlay.e2e.cjs
// Regression: the "…" context menus of the sidebar must open above every other component. The sidebar cards clip
// their content (overflow-hidden), so an absolutely positioned panel was cut off or hidden behind its neighbours.
// The test opens the menu of a workspace row and checks, with elementFromPoint, that the panel is the topmost
// element on its four corners and its center, and that it stays inside the viewport. The suite runs in Spanish.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `menu-overlay-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `menu overlay ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

// Registers a workspace so the sidebar has at least one row with a "…" menu.
async function registerWs(ctx, name) {
  const dir = uniqueGitRepo(name);
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
}

// Opens the first "…" menu of the sidebar and reports whether its panel is on top and inside the viewport.
async function openAndMeasure(ctx) {
  const page = ctx.page;
  await ctx.goto('/');
  const menu = page.locator('#board-sidebar [data-menu]:visible').first();
  await menu.locator('[data-menu-trigger]').click();
  const panel = menu.locator('[data-menu-panel]');
  await panel.waitFor({ state: 'visible', timeout: 5000 });
  return panel.evaluate((el) => {
    const box = el.getBoundingClientRect();
    const inset = 8; // clear of the rounded corners
    const points = [
      [box.left + inset, box.top + inset],
      [box.right - inset, box.top + inset],
      [box.left + inset, box.bottom - inset],
      [box.right - inset, box.bottom - inset],
      [box.left + box.width / 2, box.top + box.height / 2],
    ];
    const hidden = points.map(([x, y]) => [x, y, document.elementFromPoint(x, y)]).filter(([, , top]) => !top || !el.contains(top));
    return {
      covered: hidden.length,
      by: hidden.map(([x, y, top]) => `(${Math.round(x)},${Math.round(y)}) ${top ? top.tagName + '.' + top.className : 'nothing'}`).join('; '),
      box: JSON.stringify(box),
      width: box.width,
      height: box.height,
      inViewport: box.left >= 0 && box.top >= 0 && box.right <= window.innerWidth && box.bottom <= window.innerHeight,
    };
  });
}

module.exports = {
  name: 'menu_overlay',
  tests: [
    {
      name: 'menu_overlay: el menú "…" de un workspace queda por encima de los demás componentes (escritorio)',
      fn: async (ctx) => {
        await registerWs(ctx, `menu-overlay-${tag}`);
        const result = await openAndMeasure(ctx);
        ctx.assert(result.width > 0 && result.height > 0, 'el panel del menú debe tener tamaño al abrirse');
        ctx.assert(result.covered === 0, `el panel debe ser el elemento superior en todos sus puntos (tapado en ${result.covered} de 5: ${result.by}; panel ${result.box})`);
        ctx.assert(result.inViewport, 'el panel debe quedar dentro de la ventana');
      },
    },
    {
      name: 'menu_overlay: el menú "…" también queda por encima y visible en una pantalla estrecha',
      fn: async (ctx) => {
        await ctx.page.setViewportSize({ width: 390, height: 844 });
        const page = ctx.page;
        await ctx.goto('/');
        // On a narrow screen the sidebar is a drawer, opened with the ☰ button of the dock.
        await page.locator('[data-mobile-open][data-target="sidebar-panel"]:visible').first().click();
        const menu = page.locator('#board-sidebar [data-menu]:visible').first();
        await menu.locator('[data-menu-trigger]').click();
        const panel = menu.locator('[data-menu-panel]');
        await panel.waitFor({ state: 'visible', timeout: 5000 });
        const result = await panel.evaluate((el) => {
          const box = el.getBoundingClientRect();
          const top = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
          return {
            onTop: !!top && el.contains(top),
            inViewport: box.left >= 0 && box.top >= 0 && box.right <= window.innerWidth && box.bottom <= window.innerHeight,
          };
        });
        ctx.assert(result.onTop, 'el panel debe estar por encima de los demás componentes en móvil');
        ctx.assert(result.inViewport, 'el panel debe quedar dentro de la ventana en móvil');
        await page.setViewportSize({ width: 1440, height: 860 });
      },
    },
  ],
};

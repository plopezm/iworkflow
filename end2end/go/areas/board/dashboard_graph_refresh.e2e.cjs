// end2end/go/areas/board/dashboard_graph_refresh.e2e.cjs
// A refresh of the board or the dashboard (the task stream, board:refresh) must keep the sub-tab the user picked. The
// server default is the task list while the graph has no nodes, so the user clicks "Grafo" in that state, a refresh
// arrives, and the graph has to stay selected. The graph pan and zoom must survive the same refresh.
// The suite runs at a desktop viewport (1440x860) in Spanish. The refresh is awaited on htmx:afterSettle, not on a sleep.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOT_DIR = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `graph-refresh-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `graph refresh ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

// Registers a workspace and creates one task in it, so the list has a task and the graph none (the list is the default).
async function workspaceWithLooseTask(ctx, name) {
  const page = ctx.page;
  const dir = uniqueGitRepo(name);
  await ctx.goto('/workspaces/new');
  await page.getByLabel('Nombre').first().fill(name);
  await page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await page.getByLabel(/Rama base/).first().fill('main');
  await page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await page.getByText(dir).first().waitFor({ timeout: 12000 });
  await page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await page.getByLabel(/^Workspace/).selectOption({ label: `${name} (main)` });
  await page.getByLabel('Prompt').fill(`refresh-${name}`);
  await page.getByRole('button', { name: 'Crear tarea' }).click();
  await page.waitForLoadState('domcontentloaded');
}

// Fires a board:refresh and resolves once htmx has settled the swap it caused.
function refreshAndSettle(page) {
  return page.evaluate(
    () =>
      new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error('the refresh did not settle in 10 s')), 10000);
        document.body.addEventListener(
          'htmx:afterSettle',
          () => {
            clearTimeout(timer);
            setTimeout(resolve, 50);
          },
          { once: true }
        );
        htmx.trigger(document.body, 'board:refresh');
      })
  );
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const abs = path.join(SHOT_DIR, `${name}.png`);
  await ctx.page.screenshot({ path: abs });
  console.log(`  screenshot: ${abs}`);
}

module.exports = {
  name: 'dashboard_graph_refresh',
  tests: [
    {
      name: 'tablero: el zoom del grafo cambia con la rueda y se conserva tras un refresco',
      fn: async (ctx) => {
        const page = ctx.page;
        await workspaceWithLooseTask(ctx, `dgz-${tag}`);
        await ctx.goto('/');
        await page.locator('a.sidebar-nav[data-dock-path="/"]').first().click();
        await page.locator('.board-tabs:visible').first().getByRole('tab', { name: /^Grafo/ }).waitFor({ timeout: 15000 });
        await page.locator('.board-tabs:visible').first().getByRole('tab', { name: /^Grafo/ }).click();

        const canvas = page.locator('.dashboard-graph [data-graph-canvas]').first();
        await canvas.waitFor({ state: 'attached', timeout: 10000 });
        const initial = await canvas.getAttribute('style');
        const box = await canvas.boundingBox();
        await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
        await page.mouse.wheel(0, -300);
        await page.waitForTimeout(100);
        const zoomed = await canvas.getAttribute('style');
        ctx.assert(zoomed !== initial, 'la rueda cambia el zoom del grafo (el estado de partida es distinto)');

        await refreshAndSettle(page);
        ctx.assert((await canvas.getAttribute('style')) === zoomed, 'el zoom del grafo se conserva tras el refresco');
      },
    },
    {
      name: 'tablero: Grafo elegido sigue seleccionado tras un refresco (y Tareas vuelve a marcarse al pulsarla)',
      fn: async (ctx) => {
        const page = ctx.page;
        await workspaceWithLooseTask(ctx, `dgr-${tag}`);
        await ctx.goto('/');
        await page.locator('a.sidebar-nav[data-dock-path="/"]').first().click();

        const panes = page.locator('.dashboard-panes').first();
        const tabs = page.locator('.board-tabs:visible').first();
        const grafoTab = tabs.getByRole('tab', { name: /^Grafo/ });
        const tareasTab = tabs.getByRole('tab', { name: /^Tareas/ });
        await grafoTab.waitFor({ timeout: 15000 });
        ctx.assert((await panes.getAttribute('data-tab')) === 'loose', 'sin nodos en el grafo, el servidor deja Tareas por defecto');

        await grafoTab.click();
        ctx.assert((await panes.getAttribute('data-tab')) === 'graph', 'al pulsar Grafo la pestaña activa es graph');

        await refreshAndSettle(page);

        ctx.assert((await panes.getAttribute('data-tab')) === 'graph', 'tras el refresco la pestaña sigue siendo Grafo (no vuelve a Tareas)');
        ctx.assert((await grafoTab.getAttribute('aria-selected')) === 'true', 'el botón Grafo sigue marcado como seleccionado');
        ctx.assert((await tareasTab.getAttribute('aria-selected')) === 'false', 'el botón Tareas no queda marcado');
        ctx.assert(!(await page.locator('[data-dashboard-task]:visible').count()), 'las tareas siguen ocultas tras el refresco');
        await shot(ctx, 'dashboard-graph-refresh-after');

        // Back to the list keeps working after a refresh too.
        await tareasTab.click();
        ctx.assert((await panes.getAttribute('data-tab')) === 'loose', 'volver a Tareas');
      },
    },
    {
      name: 'tablero sin elegir: el refresco sigue el valor por defecto del servidor (Tareas sin nodos)',
      fn: async (ctx) => {
        const page = ctx.page;
        await workspaceWithLooseTask(ctx, `dgd-${tag}`);
        await ctx.goto('/');
        await page.locator('a.sidebar-nav[data-dock-path="/"]').first().click();
        const panes = page.locator('.dashboard-panes').first();
        await page.locator('.board-tabs:visible').first().getByRole('tab', { name: /^Tareas/ }).waitFor({ timeout: 15000 });
        await refreshAndSettle(page);
        ctx.assert((await panes.getAttribute('data-tab')) === 'loose', 'sin elegir nunca, el refresco deja el valor por defecto del servidor');
      },
    },
  ],
};

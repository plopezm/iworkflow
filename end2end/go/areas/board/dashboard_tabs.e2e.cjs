// end2end/go/areas/board/dashboard_tabs.e2e.cjs
// The dashboard ("Tablero") shows "Tareas" and "Grafo" as sub-tabs at every width, desktop included: one pane at a time so
// the tasks get the full width. The suite runs in Spanish and at a desktop viewport (1440x860).
// Screenshots go to SMOKE_SCREENSHOT_DIR (set by run_go.sh to <run dir>/screenshots).
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOT_DIR = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `board-subtabs-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `subtabs ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const abs = path.join(SHOT_DIR, `${name}.png`);
  await ctx.page.screenshot({ path: abs });
  console.log(`  screenshot: ${abs}`);
}

module.exports = {
  name: 'dashboard_tabs',
  tests: [
    {
      name: 'desktop: Tareas y Grafo son pestañas, una sola a la vez y con todo el ancho',
      fn: async (ctx) => {
        const page = ctx.page;
        const name = `bst-${tag}`;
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
        await page.getByLabel('Prompt').fill(`subtabs-${tag}`);
        await page.getByRole('button', { name: 'Crear tarea' }).click();
        await page.waitForLoadState('domcontentloaded');

        // The "Tablero" tab of the dock (the dashboard) is where the sub-tabs live.
        await ctx.goto('/');
        await page.locator('a.sidebar-nav[data-dock-path="/"]').first().click();
        const panes = page.locator('.dashboard-panes:visible, .dashboard-panes').first();
        const tabs = page.locator('.board-tabs:visible').first();
        const tareasTab = tabs.getByRole('tab', { name: /^Tareas/ });
        const grafoTab = tabs.getByRole('tab', { name: /^Grafo/ });
        await tareasTab.waitFor({ timeout: 15000 });
        ctx.assert(await grafoTab.isVisible(), 'las pestañas Tareas y Grafo deben verse en escritorio');
        ctx.assert((await page.getByRole('tab', { name: /Sueltas/ }).count()) === 0, 'la pestaña ya no se llama Sueltas');
        ctx.assert((await panes.getAttribute('data-tab')) === 'loose', 'sin nodos en el grafo, la pestaña por defecto es Tareas');

        const card = page.locator('[data-dashboard-task]', { hasText: `subtabs-${tag}` }).first();
        await card.waitFor({ timeout: 15000 });
        ctx.assert(!(await page.locator('.dashboard-graph:visible').count()), 'el grafo debe estar oculto en la pestaña Tareas');
        await shot(ctx, 'dashboard-tabs-01-tareas-desktop');

        // Add to graph, then the Grafo tab shows only the graph, at full width.
        await card.locator('button', { hasText: 'Añadir al grafo' }).click();
        await grafoTab.click();
        await page.locator('.graph-node', { hasText: `subtabs-${tag}` }).first().waitFor({ timeout: 15000 });
        ctx.assert((await panes.getAttribute('data-tab')) === 'graph', 'al pulsar Grafo la pestaña activa es graph');
        ctx.assert(!(await page.locator('[data-dashboard-task]:visible').count()), 'las tareas deben estar ocultas en la pestaña Grafo');
        const graphBox = await page.locator('.dashboard-graph:visible').first().boundingBox();
        ctx.assert(graphBox.width >= 1000, `el grafo debe ocupar todo el ancho (${graphBox.width}px)`);
        await shot(ctx, 'dashboard-tabs-02-grafo-desktop');

        await tareasTab.click();
        ctx.assert((await panes.getAttribute('data-tab')) === 'loose', 'volver a Tareas');
        ctx.assert(!(await page.locator('.dashboard-graph:visible').count()), 'el grafo se oculta al volver a Tareas');
        await shot(ctx, 'dashboard-tabs-03-tareas-vuelta');
      },
    },
    {
      name: 'columnas: escritorio = Pendientes, En ejecución, Necesitan atención; móvil = el orden inverso',
      fn: async (ctx) => {
        const page = ctx.page;
        const name = `bcol-${tag}`;
        const dir = uniqueGitRepo(name);
        await ctx.goto('/workspaces/new');
        await page.getByLabel('Nombre').first().fill(name);
        await page.getByLabel(/^Ruta absoluta/).first().fill(dir);
        await page.getByLabel(/Rama base/).first().fill('main');
        await page.getByRole('button', { name: /Registrar|Register/ }).first().click();
        await page.getByText(dir).first().waitFor({ timeout: 12000 });
        await ctx.goto('/');
        await page.locator('a.sidebar-nav[data-dock-path="/"]').first().click();
        await page.locator('[data-section="pending"]').first().waitFor({ state: 'attached', timeout: 15000 });
        await page.locator('.board-tabs:visible').first().getByRole('tab', { name: /^Tareas/ }).click();

        const box = async (key) => page.locator(`[data-section="${key}"]:visible`).first().boundingBox();
        const names = { attention: /Necesitan atención/, running: /En ejecución/, pending: /Pendientes/ };
        for (const [key, re] of Object.entries(names)) {
          ctx.assert(await page.locator(`[data-section="${key}"] h2`).first().textContent().then((t) => re.test(t)), `la columna ${key} lleva su título`);
        }

        // Desktop (1440 wide): three columns left to right.
        let [pending, running, attention] = [await box('pending'), await box('running'), await box('attention')];
        ctx.assert(pending.x < running.x && running.x < attention.x, 'escritorio: Pendientes, En ejecución, Necesitan atención de izquierda a derecha');
        ctx.assert(Math.abs(pending.y - attention.y) < 2, 'escritorio: las tres columnas están en la misma fila');
        await shot(ctx, 'dashboard-columns-01-desktop');

        // Mobile (390 wide): one column, needs attention on top, pending at the bottom.
        await page.setViewportSize({ width: 390, height: 844 });
        await sleepMs(300);
        [pending, running, attention] = [await box('pending'), await box('running'), await box('attention')];
        ctx.assert(attention.y < running.y && running.y < pending.y, 'móvil: Necesitan atención arriba, En ejecución en medio, Pendientes abajo');
        await shot(ctx, 'dashboard-columns-02-mobile');
        await page.setViewportSize({ width: 1440, height: 860 });
      },
    },
  ],
};
function sleepMs(ms) { return new Promise((r) => setTimeout(r, ms)); }

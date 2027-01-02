// end2end/go/areas/jira/settings_groups.e2e.cjs
// Go-mode e2e of the grouped settings screen: three groups (General, Integraciones, Avanzado), each with a
// second row of sections when it has several. Sections keep their paths (/settings/<section>).
const fs = require('fs');
const path = require('path');

const SHOT_DIR = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';
const PHONE = { width: 440, height: 860 };
const DESKTOP = { width: 1440, height: 860 };

async function shot(ctx, name) {
  fs.mkdirSync(SHOT_DIR, { recursive: true });
  const file = path.join(SHOT_DIR, name);
  await ctx.page.screenshot({ path: file });
  console.log(`screenshot: ${file}`);
}

const page = (ctx) => ctx.page.locator('#settings-page:visible');
const tab = (ctx, name) => page(ctx).getByRole('tab', { name, exact: true });
const tabNames = async (ctx) => (await page(ctx).getByRole('tab').allInnerTexts()).map((t) => t.trim());

async function open(ctx, section) {
  await ctx.goto(`/settings/${section}`);
  await page(ctx).waitFor({ timeout: 10000 });
}

async function selected(ctx) {
  return (await page(ctx).locator('[role=tab][aria-selected=true]').allInnerTexts()).map((t) => t.trim());
}

module.exports = {
  name: 'settings_groups',
  tests: [
    {
      name: 'la barra principal tiene tres grupos y General abre Idioma con sus secciones',
      fn: async (ctx) => {
        await ctx.page.setViewportSize(PHONE);
        await ctx.goto('/settings');
        await page(ctx).waitFor({ timeout: 10000 });
        const names = await tabNames(ctx);
        ctx.assert(JSON.stringify(names) === JSON.stringify(['General', 'Integraciones', 'Avanzado', 'Idioma', 'Apariencia', 'Terminal']),
          `pestañas inesperadas: ${names.join(', ')}`);
        ctx.assert(JSON.stringify(await selected(ctx)) === JSON.stringify(['General', 'Idioma']), `selección inesperada: ${await selected(ctx)}`);
        await shot(ctx, 'settings-groups-1-general.png');
      },
    },
    {
      name: 'Integraciones lista todas sus secciones, y cada una se abre',
      fn: async (ctx) => {
        await ctx.page.setViewportSize(PHONE);
        await ctx.goto('/settings');
        await tab(ctx, 'Integraciones').click();
        await tab(ctx, 'Jira').waitFor({ timeout: 10000 });
        const names = await tabNames(ctx);
        const sections = ['Jira', 'GitLab', 'GitHub', 'Cuentas en la nube', 'Engram', 'Nodos relay'];
        ctx.assert(JSON.stringify(names.slice(3)) === JSON.stringify(sections), `secciones inesperadas: ${names.slice(3)}`);
        ctx.assert(JSON.stringify(await selected(ctx)) === JSON.stringify(['Integraciones', 'Jira']), `selección inesperada: ${await selected(ctx)}`);
        await shot(ctx, 'settings-groups-2-integraciones-jira.png');
        for (const name of sections.slice(1)) {
          await tab(ctx, name).click();
          await page(ctx).locator('[role=tab][aria-selected=true]', { hasText: name }).waitFor({ timeout: 10000 });
          ctx.assert((await selected(ctx))[0] === 'Integraciones', `${name} debe seguir dentro de Integraciones`);
        }
        await shot(ctx, 'settings-groups-3-integraciones-ultima.png');
      },
    },
    {
      name: 'Avanzado agrupa Recursos y Red; las rutas de sección se conservan',
      fn: async (ctx) => {
        await ctx.page.setViewportSize(PHONE);
        await open(ctx, 'resources');
        ctx.assert(JSON.stringify(await selected(ctx)) === JSON.stringify(['Avanzado', 'Recursos']), `selección inesperada: ${await selected(ctx)}`);
        await shot(ctx, 'settings-groups-4-avanzado-recursos.png');
        await tab(ctx, 'Red').click();
        await ctx.page.getByText('Acceso desde la red').first().waitFor({ timeout: 10000 });
        ctx.assert(JSON.stringify(await selected(ctx)) === JSON.stringify(['Avanzado', 'Red']), `selección inesperada: ${await selected(ctx)}`);
        await shot(ctx, 'settings-groups-5-avanzado-red.png');
        await open(ctx, 'github');
        ctx.assert(JSON.stringify(await selected(ctx)) === JSON.stringify(['Integraciones', 'GitHub']), 'la ruta /settings/github debe abrir Integraciones > GitHub');
      },
    },
    {
      name: 'cambiar de grupo abre su primera sección; en escritorio la barra no se corta',
      fn: async (ctx) => {
        await ctx.page.setViewportSize(DESKTOP);
        await open(ctx, 'network');
        await tab(ctx, 'General').click();
        await page(ctx).locator('[role=tab][aria-selected=true]', { hasText: 'Idioma' }).waitFor({ timeout: 10000 });
        await tab(ctx, 'Avanzado').click();
        await page(ctx).locator('[role=tab][aria-selected=true]', { hasText: 'Recursos' }).waitFor({ timeout: 10000 });
        const overflow = await ctx.page.evaluate(() => [...document.querySelectorAll('#settings-page .segmented')].some((e) => e.scrollWidth > e.clientWidth + 1));
        ctx.assert(!overflow, 'la barra de grupos o de secciones se desborda y necesita desplazamiento');
        await shot(ctx, 'settings-groups-6-escritorio.png');
        await ctx.page.setViewportSize(DESKTOP);
      },
    },
  ],
};

// end2end/go/areas/dock_layout/appearance_card.e2e.cjs
// Go-mode e2e of Settings → Appearance: the look is saved on the server, so a reload (and another browser context)
// shows it again, and "Restablecer valores" returns the transparency card to its defaults. The suite runs in Spanish.
// Screenshots (the ones of docs/screenshots/appearance/) go to $SMOKE_SCREENSHOT_DIR.

const path = require('path');

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

const shot = async (ctx, name) => {
  const dir = process.env.SMOKE_SCREENSHOT_DIR;
  if (dir) await ctx.screenshot(path.join(dir, `appearance_${name}.png`));
};

async function openAppearance(ctx) {
  await ctx.page.goto(`${ctx.base}/settings/appearance`, { waitUntil: 'domcontentloaded' });
  await ctx.page.locator('[data-appearance-card]').first().waitFor({ timeout: 15000 });
  await sleep(300);
}

const rangeValue = (ctx, name) => ctx.page.locator(`[data-appearance-range="${name}"]`).first().inputValue();

module.exports = {
  name: 'appearance_card',
  tests: [
    {
      name: 'apariencia: la transparencia y el tema se guardan en el servidor y sobreviven a una recarga',
      fn: async (ctx) => {
        await openAppearance(ctx);
        await ctx.page.locator('[data-palette-choice="ocean"]').first().click();
        await ctx.page.locator('[data-appearance-range="panel"]').first().fill('60');
        await sleep(800);
        await shot(ctx, 'settings');
        await ctx.page.reload({ waitUntil: 'domcontentloaded' });
        await ctx.page.locator('[data-appearance-card]').first().waitFor({ timeout: 15000 });
        ctx.assert((await rangeValue(ctx, 'panel')) === '60', 'la transparencia de paneles no se conservó tras recargar');
        const palette = await ctx.page.evaluate(() => document.documentElement.getAttribute('data-palette'));
        ctx.assert(palette === 'ocean', `la paleta guardada no llegó al documento (${palette})`);
      },
    },
    {
      name: 'apariencia: Restablecer valores devuelve la tarjeta a los valores por defecto',
      fn: async (ctx) => {
        await openAppearance(ctx);
        await ctx.page.locator('[data-appearance-reset]').first().click();
        await sleep(800);
        await ctx.page.locator('[data-palette-choice="default"]').first().click();
        await sleep(800);
        await ctx.page.reload({ waitUntil: 'domcontentloaded' });
        await ctx.page.locator('[data-appearance-card]').first().waitFor({ timeout: 15000 });
        ctx.assert((await rangeValue(ctx, 'panel')) === '28', 'el valor por defecto de transparencia de paneles es 28');
        ctx.assert((await rangeValue(ctx, 'blur')) === '14', 'el valor por defecto del desenfoque es 14');
        ctx.assert((await rangeValue(ctx, 'window')) === '42', 'el valor por defecto de transparencia de ventana es 42');
      },
    },
  ],
};

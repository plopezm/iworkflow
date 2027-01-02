// end2end/go/areas/dock_layout/composer_halo.e2e.cjs
// The chat composer is a flat bar: no backdrop blur (it painted a dark halo around the field on Windows) and no
// resting box-shadow on its textarea. Saves a screenshot of the composer to SMOKE_SCREENSHOT_DIR.
const fs = require('fs');
const os = require('os');
const path = require('path');
const { taskDetail } = require('../task_actions/tasks_actions.e2e.cjs').helpers;

const tag = Date.now().toString();
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(os.tmpdir(), `composer-halo-shots-${tag}`);

module.exports = {
  name: 'composer_halo',
  tests: [
    {
      name: 'el composer del chat no tiene sombra oscura ni desenfoque',
      fn: async (ctx) => {
        await taskDetail(ctx, 'halo', `halo-${tag}`, { start: true });
        const input = ctx.page.locator('[data-composer-input]').first();
        await input.waitFor({ timeout: 25000 });
        const styles = await ctx.page.evaluate(() => {
          const ta = document.querySelector('[data-composer-input]');
          const bar = ta.closest('.composer');
          const cs = (el) => getComputedStyle(el);
          return {
            barBackdrop: bar ? cs(bar).backdropFilter : null,
            taShadow: cs(ta).boxShadow,
          };
        });
        ctx.assert(!styles.barBackdrop || styles.barBackdrop === 'none', `.composer no debe desenfocar el fondo: ${styles.barBackdrop}`);
        ctx.assert(styles.taShadow === 'none', `el textarea no debe tener sombra en reposo: ${styles.taShadow}`);
        fs.mkdirSync(SHOTS, { recursive: true });
        const file = path.join(SHOTS, 'composer-halo.png');
        await ctx.page.screenshot({ path: file, fullPage: false });
        console.log(`📸 ${file}`);
      },
    },
  ],
};

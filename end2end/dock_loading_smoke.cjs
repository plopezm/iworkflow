// Smoke: a dock tab shows a spinner from the moment it opens until its content arrives.
// The pane request is held back on purpose so the loading state can be observed and photographed.
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const fs = require('fs');
const path = require('path');
const BASE = process.env.SMOKE_BASE_URL || 'http://127.0.0.1:3000';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/dock-loading-shots';
const assert = (cond, msg) => { if (!cond) throw new Error(msg); };
(async () => {
  fs.mkdirSync(SHOTS, { recursive: true });
  const browser = await chromium.launch(
    process.env.SMOKE_CHROMIUM_PATH ? { executablePath: process.env.SMOKE_CHROMIUM_PATH } : {},
  );
  const context = await browser.newContext({ viewport: { width: 1440, height: 860 } });
  await context.addCookies([{ name: 'iw-lang', value: 'es', url: BASE }]);
  const page = await context.newPage();
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  await page.route('**/dock/pane**', async (route) => { await gate; await route.continue(); });
  const nav = (name) => page.getByRole('navigation', { name: 'Navegación' }).getByRole('link', { name });

  await page.goto(BASE + '/');
  await page.waitForLoadState('networkidle');
  await nav('Configuración').click();
  await page.locator('.dock-tab', { hasText: 'Configuración' }).waitFor();
  const loading = page.locator('[data-dock-pane] [data-pane-loading] .spinner');
  await loading.first().waitFor({ state: 'visible' });
  const pane = await page.locator('[data-dock-pane]:not(.hidden)').first().boundingBox();
  const ring = await loading.first().boundingBox();
  const dx = Math.abs(ring.x + ring.width / 2 - (pane.x + pane.width / 2));
  const dy = Math.abs(ring.y + ring.height / 2 - (pane.y + pane.height / 2));
  assert(dx < 80 && dy < 40, `the spinner is centered in the pane (off by ${dx}px, ${dy}px)`);
  await page.screenshot({ path: path.join(SHOTS, '1-loading-spinner.png') });
  console.log('✔ the new tab shows a spinner while its content loads');

  release();
  await page.waitForFunction(() => document.querySelectorAll('[data-dock-pane] [data-pane-loading]').length === 0);
  assert((await page.locator('[data-pane-loading]').count()) === 0, 'the spinner goes away with the content');
  await page.screenshot({ path: path.join(SHOTS, '2-content-loaded.png') });
  console.log('✔ the spinner disappears when the content lands');

  await browser.close();
})().catch((e) => { console.error('✘', e.message); process.exit(1); });

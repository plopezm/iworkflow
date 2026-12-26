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
  // The sidebar accordions (Proyectos, Documentación, Sistema) are separate <nav> landmarks next to "Navegación", so the links are looked up in the aside, as in dock_smoke.cjs.
  const nav = (name) => page.locator('aside').getByRole('link', { name });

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

  // A request that never gets an answer (network abort) shows the message and a retry instead of an endless spinner.
  let fail = true;
  await page.unroute('**/dock/pane**');
  await page.route('**/dock/pane**', (route) => (fail ? route.abort('failed') : route.continue()));
  // The navigation accordions start closed (sidebar_groups.js; "Hooks" lives in Sistema), so open the closed ones first, as dock_smoke.cjs does.
  const closed = page.locator('aside [data-nav-key] [data-section-toggle][aria-expanded="false"]');
  for (let i = 0; i < 20 && (await closed.count()) > 0; i++) await closed.first().click();
  assert((await closed.count()) === 0, 'the navigation accordions did not open');
  await nav('Hooks').click();
  await page.locator('[data-dock-pane]:not(.hidden) [data-pane-error]:not(.hidden)').waitFor({ state: 'visible' });
  assert((await page.locator('[data-dock-pane]:not(.hidden) [data-pane-loading]:not(.hidden)').count()) === 0, 'no spinner after a failure');
  await page.screenshot({ path: path.join(SHOTS, '3-load-failed.png') });
  console.log('✔ a failed load shows the message and the retry button');

  fail = false;
  await page.locator('[data-pane-retry]:visible').click();
  await page.locator('[data-dock-pane]:not(.hidden) [data-pane-error]').waitFor({ state: 'detached' });
  await page.screenshot({ path: path.join(SHOTS, '4-retry-loaded.png') });
  console.log('✔ retry loads the content');

  // A 4xx/5xx answer is not a failure for htmx here: the shell swaps it in as the pane content (ui.js responseHandling,
  // error: false), so htmx:responseError never fires and the answer replaces the spinner. Each status has its own page.
  const answered = async (status, body) => {
    const ctx = await browser.newContext({ viewport: { width: 1440, height: 860 } });
    await ctx.addCookies([{ name: 'iw-lang', value: 'es', url: BASE }]);
    const p = await ctx.newPage();
    await p.route('**/dock/pane**', (route) => route.fulfill({ status, contentType: 'text/html; charset=utf-8', body }));
    await p.goto(BASE + '/');
    await p.waitForLoadState('networkidle');
    await p.getByRole('navigation', { name: 'Navegación' }).getByRole('link', { name: 'Configuración' }).click();
    return { ctx, p };
  };
  for (const [status, text] of [[500, 'Error de servidor de prueba'], [404, 'Página no encontrada de prueba']]) {
    const { ctx, p } = await answered(status, `<p class="smoke-answer">${text}</p>`);
    await p.locator('[data-dock-pane] .smoke-answer', { hasText: text }).waitFor({ state: 'visible' });
    assert((await p.locator('[data-dock-pane] [data-pane-loading]').count()) === 0, `HTTP ${status}: the spinner goes away`);
    assert((await p.locator('[data-dock-pane] [data-pane-error]').count()) === 0, `HTTP ${status}: the answer replaces the error block`);
    if (status === 500) await p.screenshot({ path: path.join(SHOTS, '5-http-error.png') });
    console.log(`✔ HTTP ${status}: the answer is shown in the pane and the spinner is gone`);
    await ctx.close();
  }

  await browser.close();
})().catch((e) => { console.error('✘', e.message); process.exit(1); });

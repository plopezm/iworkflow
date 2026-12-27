// end2end/go/bots_local_search.cjs
// Browser check of the managed SearXNG's first-run dialog and the Bots > Web search toggle (odd/tasks/embedded-searxng.md, S6).
// Run it through end2end/go/bots_local_search.sh, which starts the server with the managed search on and no bot, so that
// nothing is downloaded, installed or started. Steps:
//   1. the first-run dialog is asked once and "Ahora no" removes it, and it does not come back on reload;
//   2. the toggle on the web search tab flips at once after each click (the answer it shows comes from the stored answer),
//      and the phase line follows without waiting for the 3 s refresh;
//   3. the answer survives a reload, and nothing is written to the managed folder.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');

const BASE = process.env.BASE_URL;
const IWF_HOME = process.env.IWF_HOME;
const FLIP_MS = 1500;
const PHASE_MS = 2000;

const TOGGLE_ON = 'Activar la búsqueda local';
const TOGGLE_OFF = 'Desactivar la búsqueda local';

async function openWebTab(page) {
  await page.goto(`${BASE}/`);
  await page.locator('a.sidebar-nav:visible', { hasText: 'Bots' }).first().click();
  await page.locator('[data-bots-list]').waitFor({ timeout: 10000 });
  await page.locator('[data-bots-section="web"]:visible').first().click();
  await page.locator('[data-bots-web]').waitFor({ timeout: 10000 });
}

// toggle is the web tab's local search button with the given label; it is looked up again after each swap.
const toggle = (page, label) => page.locator('[data-web-local-toggle]', { hasText: label });
const phase = (page, value) => page.locator(`[data-web-phase="${value}"]`);

async function main() {
  const browser = await chromium.launch();
  const context = await browser.newContext();
  await context.addCookies([{ name: 'iw-lang', value: 'es', url: BASE }]);
  // hx-confirm answers itself, as the harness does: the confirmation of the turn-off button is not the subject here.
  await context.addInitScript(() => {
    new MutationObserver((records) => {
      for (const record of records) {
        for (const node of record.addedNodes) {
          const ok = node.nodeType === 1 && (node.matches?.('[data-confirm-dialog]') ? node : node.querySelector?.('[data-confirm-dialog]'));
          ok?.querySelector('[data-confirm-action="ok"]')?.click();
        }
      }
    }).observe(document, { childList: true, subtree: true });
  });
  const page = await context.newPage();
  try {
    // 1. the first-run dialog
    await page.goto(`${BASE}/`);
    const dialog = page.locator('#bots-search-consent');
    await dialog.waitFor({ timeout: 15000 });
    assert.match(await dialog.innerText(), /170 MB/, 'the dialog says how big the install is');
    await dialog.getByRole('button', { name: 'Ahora no' }).click();
    await dialog.waitFor({ state: 'detached', timeout: 10000 });
    await page.reload();
    await page.locator('#bots-search-consent').waitFor({ state: 'detached', timeout: 5000 }).catch(() => {});
    await page.waitForTimeout(500);
    assert.equal(await page.locator('#bots-search-consent').count(), 0, 'the dialog does not come back once answered');

    // 2. the web tab: the toggle shows the stored answer, and flips at once after each click
    await openWebTab(page);
    await toggle(page, TOGGLE_ON).waitFor({ timeout: 5000 });
    await phase(page, 'not_enabled').waitFor({ timeout: 5000 });

    await toggle(page, TOGGLE_ON).click();
    const onStarted = Date.now();
    await toggle(page, TOGGLE_OFF).waitFor({ timeout: FLIP_MS });
    console.log(`turn on: the button flipped in ${Date.now() - onStarted} ms`);
    await phase(page, 'off').waitFor({ timeout: PHASE_MS });

    await toggle(page, TOGGLE_OFF).click();
    const offStarted = Date.now();
    await toggle(page, TOGGLE_ON).waitFor({ timeout: FLIP_MS });
    console.log(`turn off: the button flipped in ${Date.now() - offStarted} ms`);
    await phase(page, 'not_enabled').waitFor({ timeout: PHASE_MS });

    // 3. the answer survives a reload, and nothing was installed
    await toggle(page, TOGGLE_ON).click();
    await toggle(page, TOGGLE_OFF).waitFor({ timeout: FLIP_MS });
    await page.reload();
    await openWebTab(page);
    await toggle(page, TOGGLE_OFF).waitFor({ timeout: 5000 });
    await phase(page, 'off').waitFor({ timeout: PHASE_MS });
    assert.equal(fs.existsSync(path.join(IWF_HOME, 'searxng')), false, 'no bot needs it: nothing is downloaded');
    console.log('bots local search browser check: ok');
  } finally {
    await browser.close();
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});

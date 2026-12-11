// Real-browser check of the QR login flow: opening https://<lan-ip>:<port>/?token=T from ANOTHER site (what a QR scan
// does) must leave the browser signed in. The server answers 303 to the clean URL with the session cookie; with
// SameSite=Strict the browser withholds that cookie on the follow-up request (still part of a cross-site navigation),
// with SameSite=Lax it sends it. The server skips the guard for clients of its own machine, so the assertion is on what
// the browser sends (the Cookie header of the request that follows the redirect), not on the login page.
// Run it with end2end/qr_login.sh, which starts the server on the LAN address and exports the variables below.
const http = require('http');
const os = require('os');
const path = require('path');

// Playwright is not a dependency of the repo: PLAYWRIGHT_MODULE (path to the package) wins, then a normal install,
// then the shared cache the other e2e scripts use.
function loadPlaywright() {
  const candidates = [
    process.env.PLAYWRIGHT_MODULE,
    'playwright',
    path.join(os.homedir(), '.cache/playwright-shared/node_modules/playwright'),
  ].filter(Boolean);
  for (const candidate of candidates) {
    try { return require(candidate); } catch { /* try the next one */ }
  }
  throw new Error(`Playwright not found; set PLAYWRIGHT_MODULE to its path (tried: ${candidates.join(', ')})`);
}
const { chromium } = loadPlaywright();

const BASE = process.env.QR_BASE_URL;
const TOKEN = process.env.QR_TOKEN;
const LANG = 'es';
const NAV_NAME = 'Navegación'; // accessible name of the main navigation in LANG
const SHOTS = process.env.QR_SCREENSHOT_DIR || '.';
const assert = (cond, msg) => { if (!cond) throw new Error(msg); };

(async () => {
  assert(BASE && TOKEN, 'QR_BASE_URL and QR_TOKEN are required (run end2end/qr_login.sh)');
  // The "other site": the page that links to the QR URL. Another host name than the server makes it cross-site.
  const origin = http.createServer((_, res) => {
    res.setHeader('Content-Type', 'text/html; charset=utf-8');
    res.end(`<!doctype html><body style="font:18px sans-serif;padding:2rem"><h1>QR scanner (another site)</h1>` +
      `<a id="qr" href="${BASE}/?token=${TOKEN}">${BASE}/?token=…</a></body>`);
  });
  await new Promise((r) => origin.listen(0, '127.0.0.1', r));
  const originURL = `http://localhost:${origin.address().port}/`;

  const browser = await chromium.launch(process.env.SMOKE_CHROMIUM_PATH ? { executablePath: process.env.SMOKE_CHROMIUM_PATH } : {});
  try {
    // The certificate is self-signed: this is the "accept and continue" step of the report.
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1280, height: 800 } });
    await ctx.addCookies([{ name: 'iw-lang', value: LANG, url: BASE }]);
    const page = await ctx.newPage();
    const baseOrigin = new URL(BASE).origin;

    await page.goto(originURL);
    await page.screenshot({ path: `${SHOTS}/1-qr-origin-page.png` });
    // The request the browser makes by following the 303: the clean URL, reached through the URL that carried the token.
    // It is created right before the click (the only thing that triggers it), so a failure earlier leaves nothing pending.
    const afterRedirect = page.waitForRequest((req) => {
      const u = new URL(req.url());
      const from = req.redirectedFrom();
      return u.origin === baseOrigin && u.pathname === '/' && !u.search &&
        from !== null && new URL(from.url()).searchParams.get('token') === TOKEN;
    }, { timeout: 10_000 });
    // If an earlier step throws, the browser closes with this still pending; swallow that rejection so it cannot mask
    // the real error. The awaited use below still reports a timeout, with a clear message.
    afterRedirect.catch(() => {});
    await Promise.all([page.waitForURL(`${BASE}/`), page.click('#qr')]);
    await page.waitForLoadState('domcontentloaded');

    const redirected = await afterRedirect.catch(() => {
      throw new Error('no request reached the clean URL through the token URL: the server did not answer the QR link with a redirect');
    });
    const followUp = await redirected.allHeaders();
    const cookie = followUp.cookie || '';
    assert(cookie.includes(`iw-token=${TOKEN}`),
      `the request after the QR redirect carries no session cookie (Cookie: "${cookie}"): the browser would show the login page`);
    assert(!page.url().includes('token='), `the token stays in the URL: ${page.url()}`);
    console.log('✔ cross-site QR scan: the follow-up request carries the session cookie');

    // A fresh data home asks once how to show agents; pick Chat so the screenshots show the app, not the prompt.
    // The shell and the first-run prompt come in the same server-rendered HTML, so once the navigation is visible the
    // prompt, if there is one, is already in the DOM. The landmark name is Spanish because the iw-lang cookie is "es".
    const shell = page.getByRole('navigation', { name: NAV_NAME }).first();
    await shell.waitFor();
    const prompt = page.getByRole('dialog');
    if (await prompt.count()) {
      await prompt.getByRole('button', { name: /^Chat/ }).click();
      await prompt.waitFor({ state: 'hidden' });
    }
    await page.screenshot({ path: `${SHOTS}/2-after-qr-scan.png` });

    const stored = (await ctx.cookies(BASE)).find((c) => c.name === 'iw-token');
    assert(stored && stored.sameSite === 'Lax', `iw-token must be SameSite=Lax, got ${stored && stored.sameSite}`);
    assert(stored.httpOnly, 'iw-token must stay HttpOnly');
    console.log('✔ stored cookie is HttpOnly and SameSite=Lax');

    // Returning later, same-site (typed URL or bookmark): still signed in.
    await page.goto(`${BASE}/`);
    await page.waitForLoadState('domcontentloaded');
    await shell.waitFor();
    await page.screenshot({ path: `${SHOTS}/3-revisit.png` });
    assert((await page.locator('input[name="token"]').count()) === 0, 'the revisit shows the login form');
    console.log('✔ revisit keeps the session');
  } finally {
    await browser.close();
    origin.close();
  }
})().catch((e) => { console.error('✘', e.message); process.exit(1); });

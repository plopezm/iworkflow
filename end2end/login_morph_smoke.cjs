// end2end/login_morph_smoke.cjs
// Browser check of the login form (access_guard.go loginScriptBlock). The server only lets local clients through, so this
// check serves the real login markup from an intercepted origin instead of the server:
//   1. a wrong token: the form is replaced in place (same document, no navigation), the message shows, the field has focus;
//   2. a right token: the sign-in goes through fetch (no document navigation of the form) and then the page follows the
//      redirect to the application (one navigation to /);
//   3. a server answer the script does not expect (500): the form is submitted natively, as a client without script would.
// The markup comes from the Go test that writes it (see tests/modules/preferences/access_login_script_test.go):
//   IWF_LOGIN_PAGE_FIXTURE=$DIR/login.html go test -p 2 ./tests/modules/preferences -run TestWriteLoginPageFixture
//   LOGIN_FIXTURE_DIR=$DIR node end2end/login_morph_smoke.cjs
// It exits 1 when a check fails. Playwright comes from PLAYWRIGHT_MODULE or the shared cache the other suites use.
const fs = require('fs');
const os = require('os');
const path = require('path');

function loadPlaywright() {
  const candidates = [
    process.env.PLAYWRIGHT_MODULE,
    'playwright',
    path.join(os.homedir(), '.cache/playwright-shared/node_modules/playwright'),
  ].filter(Boolean);
  for (const candidate of candidates) {
    try { return require(candidate); } catch { /* next */ }
  }
  throw new Error(`Playwright not found; set PLAYWRIGHT_MODULE (tried: ${candidates.join(', ')})`);
}
const { chromium } = loadPlaywright();

const DIR = process.env.LOGIN_FIXTURE_DIR;
if (!DIR) throw new Error('set LOGIN_FIXTURE_DIR to the directory of the login fixture');
const LOGIN = fs.readFileSync(path.join(DIR, 'login.html'), 'utf8');
const INVALID = fs.readFileSync(path.join(DIR, 'login.html.invalid'), 'utf8');
const ORIGIN = 'http://login.iwf.test';
const APP = '<!doctype html><html lang="es"><head><title>App</title></head><body><p id="app">aplicacion</p></body></html>';

const failures = [];
function check(condition, message) {
  console.log(`${condition ? 'ok  ' : 'FAIL'} ${message}`);
  if (!condition) failures.push(message);
}

// The answers of the fake server: the login page, the 401 of a wrong token, the redirect of the right one, and a 500.
function answer(mode) {
  return async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    if (request.method() === 'GET') {
      if (url.pathname === '/') return route.fulfill({ status: 200, contentType: 'text/html', body: APP });
      return route.fulfill({ status: 401, contentType: 'text/html; charset=utf-8', body: LOGIN });
    }
    if (url.pathname !== '/access-login') return route.fulfill({ status: 404, body: '' });
    const token = new URLSearchParams(request.postData() || '').get('token');
    if (mode === 'native-500') return route.fulfill({ status: 500, body: 'boom' });
    if (token === 'good') {
      return route.fulfill({ status: 303, headers: { Location: '/', 'Set-Cookie': 'iw-token=x; Path=/; HttpOnly; SameSite=Lax' }, body: '' });
    }
    return route.fulfill({ status: 401, contentType: 'text/html; charset=utf-8', body: INVALID });
  };
}

async function openLogin(browser, mode) {
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.route(`${ORIGIN}/**`, answer(mode));
  let navigations = 0;
  page.on('framenavigated', (frame) => { if (frame === page.mainFrame()) navigations += 1; });
  await page.goto(`${ORIGIN}/hello`, { waitUntil: 'domcontentloaded' });
  await page.locator('form[action="/access-login"]').waitFor({ state: 'visible', timeout: 10000 });
  return { context, page, navigations: () => navigations };
}

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.SMOKE_CHROMIUM_PATH || undefined });
  try {
    // 1. A wrong token: updated in place.
    {
      const { context, page, navigations } = await openLogin(browser, 'fetch');
      const form = page.locator('form[action="/access-login"]');
      await page.evaluate(() => { window.__form = document.querySelector('form[action="/access-login"]'); });
      const before = navigations();
      await page.locator('input[name=token]').fill('nope');
      const requests = [];
      page.on('request', (r) => { if (r.url().includes('/access-login')) requests.push(r.resourceType()); });
      await page.locator('button[type=submit]').click();
      await page.locator('form[action="/access-login"] [role=alert]').waitFor({ state: 'visible', timeout: 10000 });
      check(await page.evaluate(() => document.querySelector('form[action="/access-login"]') !== window.__form), 'un token malo sustituye el formulario');
      check(navigations() === before, 'un token malo no navega el documento');
      check((await page.locator('input[name=token]').inputValue()) === '', 'el token escrito no se conserva tras el error');
      check(await page.evaluate(() => document.activeElement && document.activeElement.name === 'token'), 'el campo del token recupera el foco');
      check(requests.length === 1 && requests[0] === 'fetch', `el envío va por fetch (${requests.join(',')})`);
      check((await form.count()) === 1, 'hay un solo formulario de acceso');
      await context.close();
    }
    // 2. A right token: sent by fetch, then one navigation to the application.
    {
      const { context, page } = await openLogin(browser, 'fetch');
      const requests = [];
      page.on('request', (r) => { if (r.url().includes('/access-login')) requests.push(r.resourceType()); });
      await page.locator('input[name=token]').fill('good');
      await Promise.all([
        page.waitForURL(`${ORIGIN}/`, { timeout: 10000 }),
        page.locator('button[type=submit]').click(),
      ]);
      check(requests.length === 1 && requests[0] === 'fetch', `el acceso correcto va por fetch (${requests.join(',')})`);
      check((await page.locator('#app').textContent()) === 'aplicacion', 'tras el acceso se abre la aplicación');
      await context.close();
    }
    // 3. An unexpected answer: the native form is submitted, as without script.
    {
      const { context, page } = await openLogin(browser, 'native-500');
      const documentPosts = [];
      page.on('request', (r) => { if (r.url().includes('/access-login') && r.resourceType() === 'document') documentPosts.push(r.method()); });
      await page.locator('input[name=token]').fill('whatever');
      await Promise.all([
        page.waitForRequest((r) => r.url().includes('/access-login') && r.resourceType() === 'document', { timeout: 10000 }),
        page.locator('button[type=submit]').click(),
      ]);
      check(documentPosts.includes('POST'), 'una respuesta inesperada envía el formulario de forma nativa');
      await context.close();
    }
  } finally {
    await browser.close();
  }
  if (failures.length > 0) {
    console.error(`${failures.length} check(s) failed`);
    process.exit(1);
  }
  console.log('login_morph_smoke: all checks passed');
})().catch((error) => {
  console.error(error);
  process.exit(1);
});

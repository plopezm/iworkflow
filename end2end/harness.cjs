// Shared Playwright harness for the e2e suite (CommonJS, local install only).
// Requires the server from end2end/run_tests.sh to already be up on SMOKE_BASE_URL.
const { chromium } = require(
  process.env.PLAYWRIGHT_MODULE ||
  '/home/pablolm/.cache/playwright-shared/node_modules/playwright',
);

const { WAIT_FLOOR_MS, PAGE_TIMEOUT_MS, budget } = require('./wait_budget.cjs');

const BASE = process.env.SMOKE_BASE_URL || 'http://127.0.0.1:7777';
const LANG = process.env.SMOKE_LANG || 'es';
// Default for every wait of a page (Playwright's actions, locators and navigations): the wait floor (IWF_E2E_WAIT_MS, see
// end2end/wait_budget.cjs). One value for the suite: a wait that only runs slowly under load must not fail at a shorter limit.
const TIMEOUT = PAGE_TIMEOUT_MS;

// The positive waits of Playwright that take a `timeout` option, with the number of positional arguments before the options
// object. The options of these calls are raised to the floor (see floorArgs). Negative probes keep their timeout: they pass
// `probe: true` in the options, and the marker is removed before Playwright sees them. isVisible/isHidden and the other
// instant checks take no wait and are not listed.
const WAIT_CALLS = {
  page: {
    goto: 1, reload: 0, goBack: 0, goForward: 0, waitForNavigation: 0, waitForLoadState: 1, waitForURL: 1,
    waitForSelector: 1, waitForFunction: 2, waitForRequest: 1, waitForResponse: 1, waitForEvent: 1,
    click: 1, dblclick: 1, tap: 1, hover: 1, focus: 1, check: 1, uncheck: 1, setChecked: 2, fill: 2, type: 2, press: 2,
    selectOption: 2, setInputFiles: 2, dragAndDrop: 2, textContent: 1, innerText: 1, innerHTML: 1, getAttribute: 2, inputValue: 1,
  },
  locator: {
    waitFor: 0, waitForFunction: 2, evaluate: 2, evaluateHandle: 2, click: 0, dblclick: 0, tap: 0, hover: 0, focus: 0,
    blur: 0, check: 0, uncheck: 0, setChecked: 1, fill: 1, clear: 0, type: 1, press: 1, pressSequentially: 1, selectOption: 1,
    setInputFiles: 1, dragTo: 1, textContent: 0, innerText: 0, innerHTML: 0, getAttribute: 1, inputValue: 0,
    scrollIntoViewIfNeeded: 0, selectText: 0, boundingBox: 0,
  },
  context: { waitForEvent: 1 },
};
const PROBE = 'probe';

// The options object of a call that has one after `positional` arguments, or undefined.
function optionsOf(args, positional) {
  if (args.length <= positional) return undefined;
  const opts = args[args.length - 1];
  if (!opts || typeof opts !== 'object' || Array.isArray(opts) || opts instanceof RegExp) return undefined;
  return opts;
}

// Returns the arguments with the options of a positive wait raised to the floor. A probe loses its marker and keeps its
// timeout; a call with no timeout, no options or a timeout at or above the floor is left as it is. A copy is made: the
// caller's object is never changed.
function floorArgs(args, positional) {
  const opts = optionsOf(args, positional);
  if (!opts) return args;
  const head = args.slice(0, -1);
  if (opts[PROBE] === true) {
    const { [PROBE]: _marker, ...rest } = opts;
    return [...head, rest];
  }
  if (typeof opts.timeout !== 'number' || opts.timeout <= 0 || opts.timeout >= WAIT_FLOOR_MS) return args;
  return [...head, { ...opts, timeout: WAIT_FLOOR_MS }];
}

let floorInstalled = false;

// Installs the floor on the Playwright classes of the page, its locators and its context (once per process). Every page of
// the suite is made by makePage, so every positive wait of a test goes through it, whatever file the test is in.
function installWaitFloor(page) {
  if (floorInstalled) return;
  floorInstalled = true;
  const patch = (proto, calls) => {
    for (const [name, positional] of Object.entries(calls)) {
      const original = proto[name];
      if (typeof original !== 'function') throw new Error(`wait floor: Playwright has no ${name}`);
      proto[name] = function floored(...args) {
        return original.apply(this, floorArgs(args, positional));
      };
    }
  };
  patch(Object.getPrototypeOf(page), WAIT_CALLS.page);
  patch(Object.getPrototypeOf(page.locator('body')), WAIT_CALLS.locator);
  patch(Object.getPrototypeOf(page.context()), WAIT_CALLS.context);
}

let browser;

// Ready when the document has loaded and htmx has no request, settle or swap in flight. The fixed 400 ms this replaces was there
// for htmx's load-triggered requests and their swaps: those start before the load event, so the flags are up by then. A page
// without htmx has none of them and is ready at once. A stream (SSE) is not part of it: a test that needs a stream's content
// waits for that content itself.
async function waitReady(page) {
  await page.waitForFunction(
    () => document.readyState === 'complete' && !document.querySelector('.htmx-request, .htmx-settling, .htmx-swapping'),
    null,
    { timeout: TIMEOUT },
  );
}

// Launch the shared browser (call once; runner owns its lifetime).
async function launchBrowser() {
  browser = await chromium.launch(
    process.env.SMOKE_CHROMIUM_PATH
      ? { executablePath: process.env.SMOKE_CHROMIUM_PATH }
      : {},
  );
  return browser;
}

// Create a fresh page+context for one test, with shared boilerplate.
async function makePage() {
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 860 },
    // SMOKE_DEVICE_SCALE=2 renders sharper screenshots (the documentation ones); the default keeps the suite fast.
    deviceScaleFactor: Number(process.env.SMOKE_DEVICE_SCALE) || 1,
  });
  // Without the language cookie the app shows a blocking language prompt.
  await ctx.addCookies([{ name: 'iw-lang', value: LANG, url: BASE }]);

  const page = await ctx.newPage();
  installWaitFloor(page);
  page.setDefaultTimeout(TIMEOUT);
  page.setDefaultNavigationTimeout(TIMEOUT);
  const problems = [];
  // The suite auto-accepts confirm dialogs (matches the smoke). A test that needs
  // to reject/inspect one removes the default listener and sets its own (below).
  let dialogMode = 'accept';
  page.on('dialog', (d) => (dialogMode === 'accept' ? d.accept() : d.dismiss()));
  // hx-confirm opens an in-page <dialog data-confirm-dialog>, not a native one: an init script answers it the same
  // way (window.__iwfConfirm: 'accept' | 'reject' | 'manual'; 'manual' leaves it open for the test to drive).
  await ctx.addInitScript(() => {
    window.__iwfConfirm = 'accept';
    // The question of every in-page confirmation, recorded when it opens: the dialog removes itself once answered.
    window.__iwfAsked = [];
    const answer = (dialog) => {
      const mode = window.__iwfConfirm;
      window.__iwfAsked.push((dialog.querySelector('p') || dialog).textContent.trim());
      if (mode === 'manual') return;
      // The buttons are found by the data-confirm-action attribute confirm_dialog.js sets, never by position.
      dialog.querySelector(`[data-confirm-action="${mode === 'accept' ? 'ok' : 'cancel'}"]`).click();
    };
    new MutationObserver((records) => {
      for (const r of records) {
        for (const n of r.addedNodes) {
          // The dialog is appended, then opened in the same tick: answer once it is open.
          if (n.matches && n.matches('[data-confirm-dialog]')) setTimeout(() => answer(n), 0);
        }
      }
    }).observe(document, { childList: true, subtree: true });
  });
  // The mode lives in the page and starts as 'accept' on every navigation, so a test sets it after each goto.
  const setConfirmDialog = (mode) => page.evaluate((m) => { window.__iwfConfirm = m; }, mode);
  const setDialog = (mode) => {
    dialogMode = mode === 'accept' ? 'accept' : 'reject';
    return setConfirmDialog(dialogMode);
  };
  const acceptAll = () => { page.on('dialog', (d) => d.accept()); };

  // Filter the expected noise (favicon, hydration resource warnings, known 404s).
  const ignorable = (t) =>
    /favicon|reading a resource in `hydrate`|status of 404|status of 500/.test(t);

  page.on('console', (m) => {
    if ((m.type() === 'error' || m.type() === 'warning') && !ignorable(m.text()))
      problems.push(`[console:${m.type()}] ${m.text()}`);
  });
  page.on('pageerror', (e) => problems.push(`[pageerror] ${e.message}`));
  page.on('response', (r) => {
    if (r.status() >= 400 && !ignorable(r.url()) && !/favicon|list_model_options|list_agent|list_profile|list_workspace/.test(r.url()))
      problems.push(`[http] ${r.status()} ${r.url()}`);
  });

  const assert = (cond, msg) => {
    if (!cond) throw new Error(msg);
  };

  // ready: false returns once the document has loaded, without waiting for htmx. A test that holds a request of the page open
  // (page.route) or checks a slow load while it runs needs it: the readiness wait would block on the request it holds.
  const goto = async (path, { ready = true } = {}) => {
    const abs = BASE + (path.startsWith('/') ? path : '/' + path);
    await page.goto(abs, { waitUntil: 'domcontentloaded' });
    if (ready) await waitReady(page);
    return page;
  };

  const nav = (name) => page.getByRole('navigation', { name: 'Navegación' }).getByRole('link', { name });

  const fill = (selector, value) => page.locator(selector).fill(value);
  const click = (selector) => page.locator(selector).click();

  const screenshot = async (name) => {
    try {
      await page.screenshot({ path: name });
    } catch (e) {
      problems.push(`[screenshot] failed: ${e.message}`);
    }
  };

  return {
    base: BASE,
    page,
    assert,
    goto,
    nav,
    fill,
    click,
    setDialog,
    setConfirmDialog,
    acceptAll,
    screenshot,
    problems,
    getProblems: () => problems,
    close: async () => {
      // Best-effort cleanup: the runner closes the context.
      await ctx.close();
    },
  };
}

module.exports = { BASE, TIMEOUT, WAIT_FLOOR_MS, budget, launchBrowser, makePage, waitReady, LANG };

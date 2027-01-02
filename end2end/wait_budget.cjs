// The one load setting of the e2e suite (CommonJS, no dependencies): the time a positive wait may take. A positive wait is one
// that succeeds in a passing run (waitFor, waitForFunction, waitForResponse/Request/URL/Event, click/fill actionability, the
// polling helpers). Under load those take longer than a quiet machine, so every such wait runs with at least this floor; the
// harness applies it to the Playwright calls (end2end/harness.cjs) and the polling helpers use budget().
//
// IWF_E2E_WAIT_MS=<ms> sets the floor (default 60000). 0 turns the floor off: the calls keep their own timeouts, and the page
// default is 30 s (never 0, which Playwright reads as no timeout).
// The per-test limit (end2end/run.e2e.cjs) is scaled from the same floor: TEST_SCALE times the floor (at least 180 s), so a
// test whose waits each take the floor still has room for its steps. IWF_E2E_TEST_TIMEOUT_MS still overrides the limit.
// A negative probe (a wait whose timeout is the normal outcome: an absent element, an optional control, a retry) keeps its own
// short timeout and says so with `probe: true` in its options (see harness.cjs).
const DEFAULT_WAIT_FLOOR_MS = 60000;
const TEST_SCALE = 5;
// The per-test limit never drops below this, whatever the floor: a floor of 0 (floor off) still gives a test room.
const MIN_TEST_LIMIT_MS = 180000;
// The page default when the floor is off: Playwright reads 0 as "no timeout", which a test must never have.
const FALLBACK_PAGE_MS = 30000;

// A setting that is set but is not a non-negative number of milliseconds is an error, not a silent default: a run with a
// typo ('60s', '-1') would otherwise wait for the wrong time without saying so. Throws at load, before any test runs.
function readMs(name, raw) {
  if (raw === undefined || String(raw).trim() === '') return null;
  const n = Number(raw);
  if (!/^\s*\d+(\.\d+)?\s*$/.test(String(raw)) || !Number.isFinite(n) || n < 0) {
    throw new Error(`${name} must be a number of milliseconds (0 or more), not ${JSON.stringify(String(raw))}`);
  }
  return n;
}

// IWF_E2E_WAIT_MS wins; SMOKE_TIMEOUT_MS is the older name of the same default and still read when it is not set.
const WAIT_FLOOR_MS = readMs('IWF_E2E_WAIT_MS', process.env.IWF_E2E_WAIT_MS)
  ?? readMs('SMOKE_TIMEOUT_MS', process.env.SMOKE_TIMEOUT_MS)
  ?? DEFAULT_WAIT_FLOOR_MS;

const TEST_LIMIT_OVERRIDE_MS = readMs('IWF_E2E_TEST_TIMEOUT_MS', process.env.IWF_E2E_TEST_TIMEOUT_MS);
const TEST_LIMIT_MS = TEST_LIMIT_OVERRIDE_MS
  || Math.max(WAIT_FLOOR_MS * TEST_SCALE, MIN_TEST_LIMIT_MS);

// The default timeout of a page (Playwright's actions, locators, navigations): the floor, or FALLBACK_PAGE_MS when it is off.
const PAGE_TIMEOUT_MS = WAIT_FLOOR_MS > 0 ? WAIT_FLOOR_MS : FALLBACK_PAGE_MS;

// The wait a positive poll of a test may take: the larger of its own budget and the floor. A budget of 0 (no limit) stays 0.
function budget(ms) {
  return ms > 0 ? Math.max(ms, WAIT_FLOOR_MS) : ms;
}

module.exports = { WAIT_FLOOR_MS, PAGE_TIMEOUT_MS, TEST_LIMIT_MS, TEST_SCALE, DEFAULT_WAIT_FLOOR_MS, budget };

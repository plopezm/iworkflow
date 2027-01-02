// Runner for the e2e suite (CommonJS). Starts the shared browser once, runs
// every end2end/*.e2e.cjs module in a fresh page/context, and reports a summary.
// Usage:
//   node end2end/run.e2e.cjs                 # all modules
//   node end2end/run.e2e.cjs workspaces      # only modules whose name/file matches
//   node end2end/run.e2e.cjs workspaces tasks_board   # several filters: a module matching any of them runs
//   IWF_E2E_TARGET=go node end2end/run.e2e.cjs   # Go server: end2end/go/*.e2e.cjs replace the
//                                               # root module of the same name; root modules
//                                               # without a Go copy still run (they show the gaps).
// IWF_E2E_TEST_TIMEOUT_MS=<ms> changes the per-test time limit (default 5 x the wait floor, 300000 with IWF_E2E_WAIT_MS unset; see
// end2end/wait_budget.cjs): a test over it fails and the run goes on.
// IWF_E2E_TEST_MATCH=<regex> runs only the tests whose name ("module.test") matches it, in the modules selected as usual.
// IWF_E2E_ONLY_MODULES="a b" runs only the modules with these exact names (a shard of end2end/go/run_go.sh).
// IWF_E2E_RESULTS_OUT=<file> writes the results of the run as JSON (the shard merge of end2end/go/shards.cjs reads it).
// Requires the server to be up on SMOKE_BASE_URL (started by end2end/run_tests.sh or end2end/go/run_go.sh).
const fs = require('fs');
const path = require('path');
const harness = require('./harness.cjs');
const { collectModules: listModules } = require('./modules.cjs');
const { TEST_LIMIT_MS } = require('./wait_budget.cjs');

// Several filters (argv after the script) select the modules matching any of them: run_go.sh passes its
// arguments through, so a chunk of modules can run as one browser session.
const FILTERS = process.argv.slice(2);
const FILTER = FILTERS.join(' ');
const SMOKE_TMP = process.env.SMOKE_TMP_DIR || '/tmp/iwf-e2e-fail';
const GO_TARGET = process.env.IWF_E2E_TARGET === 'go';
// Time limit of one test, in ms. A test that does not finish in time fails on its own and the run goes on (its context is
// closed, which ends its pending page calls). Generous on purpose: it catches hangs, not slow machines. No test is retried.
const TEST_TIMEOUT_MS = TEST_LIMIT_MS;
// Runs only the tests whose name matches (verification of one group of tests: `module.test`). Empty: every test runs.
const TEST_MATCH = process.env.IWF_E2E_TEST_MATCH ? new RegExp(process.env.IWF_E2E_TEST_MATCH) : null;
// Longest wait for a context to close: a close that hangs must not block the run.
const CLOSE_TIMEOUT_MS = 15000;
// How many slow tests and modules the final report lists.
const REPORT_TOP = 10;

// The modules of a shard (IWF_E2E_ONLY_MODULES, exact names) and the file of the results (IWF_E2E_RESULTS_OUT).
const ONLY = (process.env.IWF_E2E_ONLY_MODULES || '').split(/\s+/).filter(Boolean);
const RESULTS_OUT = process.env.IWF_E2E_RESULTS_OUT || '';

// Rejects with message when promise has not settled after ms. The timer stops once the promise settles. A late rejection of the
// promise is already handled by the race, so an abandoned test cannot crash the runner.
function withLimit(promise, ms, message) {
  let timer;
  const limit = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new Error(message)), ms);
  });
  return Promise.race([promise, limit]).finally(() => clearTimeout(timer));
}

// Prints the slowest tests and the slowest modules (the sum of their tests), and the wall time of the run.
function printTimingReport(results, wallMs) {
  const slowest = [...results].sort((a, b) => b.ms - a.ms).slice(0, REPORT_TOP);
  const byModule = new Map();
  for (const r of results) byModule.set(r.name, (byModule.get(r.name) || 0) + r.ms);
  const modules = [...byModule.entries()].sort((a, b) => b[1] - a[1]).slice(0, REPORT_TOP);
  const sec = (ms) => `${(ms / 1000).toFixed(1)} s`;
  console.log(`\n════ Timing ═════\n  wall ${sec(wallMs)} · tests summed ${sec(results.reduce((s, r) => s + r.ms, 0))} · limit per test ${sec(TEST_TIMEOUT_MS)}`);
  console.log('  Slowest tests:');
  slowest.forEach((r) => console.log(`    ${sec(r.ms).padStart(9)}  ${r.name}.${r.test}${r.timedOut ? '  [timed out]' : ''}`));
  console.log('  Slowest modules:');
  modules.forEach(([name, ms]) => console.log(`    ${sec(ms).padStart(9)}  ${name}`));
}

// In Go mode the go/ copy of a module replaces the root (Rust) one with the same name (see end2end/modules.cjs).
function collectModules() {
  return listModules({ filters: FILTERS, goTarget: GO_TARGET, only: ONLY });
}

// Closes the shared browser within a bound: a browser that does not close must not hold the run.
async function closeBrowser(browser) {
  await Promise.race([browser.close().catch(() => {}), new Promise((r) => setTimeout(r, CLOSE_TIMEOUT_MS))]);
}

// The results of the run as JSON, written before the summary so a failing run leaves them too.
function writeResults(planned, results, wallMs) {
  if (!RESULTS_OUT) return;
  const byModule = new Map();
  for (const r of results) {
    if (!byModule.has(r.name)) byModule.set(r.name, { name: r.name, ms: 0, tests: [] });
    const m = byModule.get(r.name);
    m.ms += r.ms;
    m.tests.push({ name: r.test, status: r.status, ms: r.ms, timedOut: !!r.timedOut, errors: r.errors });
  }
  fs.writeFileSync(RESULTS_OUT, JSON.stringify({ planned, wall_ms: wallMs, modules: [...byModule.values()] }, null, 2));
}

let sharedBrowser = null;
// Tests the IWF_E2E_TEST_MATCH filter left out of this process (reported, so a filter that matches nothing is visible).
let skippedByMatch = 0;
// SIGINT/SIGTERM (an interrupted shard, see end2end/go/run_go.sh): close the browser, then stop. Without it Chromium outlives the run.
for (const [sig, code] of [['SIGINT', 130], ['SIGTERM', 143]]) {
  process.on(sig, async () => {
    if (sharedBrowser) await closeBrowser(sharedBrowser);
    process.exit(code);
  });
}

async function main() {
  const runStarted = Date.now();
  const modules = collectModules();
  if (modules.length === 0) {
    // A shard the planner gave no module is fine (it runs nothing); a run whose filter matches no module is an error.
    if (ONLY.length > 0) {
      console.log(`This shard has no test module (${ONLY.join(' ')} matched none): nothing to run.`);
      process.exit(0);
    }
    console.error(FILTERS.length
      ? `No test module matches the filter "${FILTER}" (end2end/*.e2e.cjs${GO_TARGET ? ', end2end/go/*.e2e.cjs' : ''}): nothing to run.`
      : `No test module found (end2end/*.e2e.cjs${GO_TARGET ? ', end2end/go/*.e2e.cjs' : ''}).`);
    process.exit(1);
  }

  console.log(`\n▶ Running ${modules.length} module(s)${FILTER ? ` (filter: ${FILTER})` : ''}${ONLY.length ? ` (shard: ${ONLY.length} module(s))` : ''} against ${harness.BASE}`);
  const browser = await harness.launchBrowser();
  sharedBrowser = browser;
  const results = [];

  for (const mod of modules) {
    console.log(`\n── ${mod.name} (${mod.file})`);
    const spec = require(path.join(__dirname, mod.file));
    const tests = spec.tests || [];
    if (!Array.isArray(tests) || tests.length === 0) {
      console.log('  (no tests declared)');
      continue;
    }
    for (const t of tests) {
      if (TEST_MATCH && !TEST_MATCH.test(`${mod.name}.${t.name}`)) {
        skippedByMatch += 1;
        continue;
      }
      const started = Date.now();
      let ctx;
      let timedOut = false;
      try {
        ctx = await harness.makePage();
        await withLimit(t.fn(ctx), TEST_TIMEOUT_MS, `test timed out after ${TEST_TIMEOUT_MS} ms (IWF_E2E_TEST_TIMEOUT_MS overrides it)`)
          .catch((e) => {
            timedOut = /timed out after/.test(e.message);
            throw e;
          });
        // A test that declares expectNoProblems() can force-fail on console noise.
        if (t.noProblems && ctx.getProblems().length > 0) {
          throw new Error(
            `test asserted no console/pageerror/HTTP problems but ${ctx.getProblems().length} found`,
          );
        }
        const ms = Date.now() - started;
        console.log(`  ✔ ${t.name}  (${ms} ms)`);
        results.push({ name: mod.name, test: t.name, status: 'pass', ms, errors: [] });
      } catch (e) {
        const ms = Date.now() - started;
        const err = [
          e.message,
          ...(typeof e.stack === 'string' ? e.stack.split('\n').slice(0, 4) : []),
        ];
        console.log(`  ✖ ${t.name}  (${ms} ms)`);
        err.forEach((l) => console.log('    ' + l));
        results.push({ name: mod.name, test: t.name, status: 'fail', ms, errors: err, timedOut });
      } finally {
        // Each test owns a browser context with its page(s). Without closing it every test of the run leaves a
        // renderer behind, and a full run (300+ tests) ends up holding tens of GB of memory. A timed-out test is closed
        // here too: closing ends the page calls it still has pending.
        if (ctx) await Promise.race([ctx.close().catch(() => {}), new Promise((r) => setTimeout(r, CLOSE_TIMEOUT_MS))]);
      }
    }
  }

  if (TEST_MATCH) {
    console.log(`\n▶ IWF_E2E_TEST_MATCH=${process.env.IWF_E2E_TEST_MATCH}: ${results.length} test(s) ran, ${skippedByMatch} skipped by the filter`);
    // In a shard, no match is fine (another shard may hold the tests); in a run of its own it is an error.
    if (results.length === 0 && ONLY.length === 0) {
      console.error(`IWF_E2E_TEST_MATCH matched no test in the selected modules (${skippedByMatch} skipped). It is a regex on "module.test".`);
      await closeBrowser(browser);
      process.exit(2);
    }
  }

  // Summary.
  const pass = results.filter((r) => r.status === 'pass').length;
  const fail = results.filter((r) => r.status === 'fail').length;
  const total = pass + fail;
  const wallMs = Date.now() - runStarted;
  writeResults(modules.map((m) => m.name), results, wallMs);
  console.log(
    `\n\n════ Summary ═════\n  ${pass}/${total} passed${fail ? ` · ${fail} failed` : ''}`,
  );
  printTimingReport(results, wallMs);
  if (fail) {
    console.log('  Failed:');
    results
      .filter((r) => r.status === 'fail')
      .forEach((r) => console.log(`    - ${r.name}.${r.test}`));
    await closeBrowser(browser);
    process.exit(1);
  }
  console.log('  All good.');
  await closeBrowser(browser);
  process.exit(0);
}

main().catch((e) => {
  console.error('Runner failed:', e && e.message ? e.message : e);
  process.exit(2);
});

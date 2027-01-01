// Runner for the e2e suite (CommonJS). Starts the shared browser once, runs
// every end2end/*.e2e.cjs module in a fresh page/context, and reports a summary.
// Usage:
//   node end2end/run.e2e.cjs                 # all modules
//   node end2end/run.e2e.cjs workspaces      # only modules whose name/file matches
//   node end2end/run.e2e.cjs workspaces tasks_board   # several filters: a module matching any of them runs
//   IWF_E2E_TARGET=go node end2end/run.e2e.cjs   # Go server: end2end/go/*.e2e.cjs replace the
//                                               # root module of the same name; root modules
//                                               # without a Go copy still run (they show the gaps).
// IWF_E2E_TEST_TIMEOUT_MS=<ms> changes the per-test time limit (default 180000): a test over it fails and the run goes on.
// Requires the server to be up on SMOKE_BASE_URL (started by end2end/run_tests.sh or end2end/go/run_go.sh).
const fs = require('fs');
const path = require('path');
const harness = require('./harness.cjs');

// Several filters (argv after the script) select the modules matching any of them: run_go.sh passes its
// arguments through, so a chunk of modules can run as one browser session.
const FILTERS = process.argv.slice(2);
const FILTER = FILTERS.join(' ');
const SMOKE_TMP = process.env.SMOKE_TMP_DIR || '/tmp/iwf-e2e-fail';
const GO_TARGET = process.env.IWF_E2E_TARGET === 'go';
const GO_DIR = path.join(__dirname, 'go');
// Time limit of one test, in ms. A test that does not finish in time fails on its own and the run goes on (its context is
// closed, which ends its pending page calls). Generous on purpose: it catches hangs, not slow machines. No test is retried.
const TEST_TIMEOUT_MS = Number(process.env.IWF_E2E_TEST_TIMEOUT_MS) || 180000;
// Longest wait for a context to close: a close that hangs must not block the run.
const CLOSE_TIMEOUT_MS = 15000;
// How many slow tests and modules the final report lists.
const REPORT_TOP = 10;

// Scripts that start their own server and browser and have their own runner (qr_login.sh). They run when required, so
// the suite must not load them: without their environment they abort the whole process and hide every later module.
const STANDALONE = new Set(['qr_login.e2e.cjs']);

function listSpecs(dir, prefix) {
  if (!fs.existsSync(dir)) return [];
  return fs.readdirSync(dir)
    .filter((f) => f.endsWith('.e2e.cjs'))
    .filter((f) => !f.startsWith('_') && f !== 'run.e2e.cjs') // throwaway probes + this runner
    .filter((f) => !STANDALONE.has(f))
    .map((f) => ({ file: path.join(prefix, f), name: f.replace(/.e2e.cjs$/, '') }));
}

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

function collectModules() {
  const root = listSpecs(__dirname, '');
  // In Go mode the go/ copy of a module replaces the root (Rust) one with the same name.
  const goSpecs = GO_TARGET ? listSpecs(GO_DIR, 'go') : [];
  const goNames = new Set(goSpecs.map((m) => m.name));
  const modules = [...goSpecs, ...root.filter((m) => !goNames.has(m.name))]
    .sort((a, b) => {
      // workspaces runs first: its "empty state" test needs a fresh (empty)
      // shared DB; the other modules may have registered workspaces.
      const aW = a.name === 'workspaces' ? 0 : 1;
      const bW = b.name === 'workspaces' ? 0 : 1;
      return aW === bW ? a.name.localeCompare(b.name) : aW - bW;
    });
  return modules.filter((m) => FILTERS.length === 0 || FILTERS.some((f) => m.name.includes(f) || m.file.includes(f)));
}

async function main() {
  const runStarted = Date.now();
  const modules = collectModules();
  if (modules.length === 0) {
    console.log('No test modules found (end2end/*.e2e.cjs).');
    process.exit(0);
  }

  console.log(`\n▶ Running ${modules.length} module(s)${FILTER ? ` (filter: ${FILTER})` : ''} against ${harness.BASE}`);
  const browser = await harness.launchBrowser();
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

  // Summary.
  const pass = results.filter((r) => r.status === 'pass').length;
  const fail = results.filter((r) => r.status === 'fail').length;
  const total = pass + fail;
  console.log(
    `\n\n════ Summary ═════\n  ${pass}/${total} passed${fail ? ` · ${fail} failed` : ''}`,
  );
  printTimingReport(results, Date.now() - runStarted);
  if (fail) {
    console.log('  Failed:');
    results
      .filter((r) => r.status === 'fail')
      .forEach((r) => console.log(`    - ${r.name}.${r.test}`));
    process.exit(1);
  }
  console.log('  All good.');
  await browser.close();
  process.exit(0);
}

main().catch((e) => {
  console.error('Runner failed:', e && e.message ? e.message : e);
  process.exit(2);
});

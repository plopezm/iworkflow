// Shard planner and merger of the parallel Go e2e runner (end2end/go/run_go.sh). CommonJS, no dependencies.
//   node end2end/go/shards.cjs plan <shards> [filter...]  prints one line per non-empty shard: "<index><TAB><module names>";
//                                                         the estimates go to stderr
//   node end2end/go/shards.cjs merge <run-dir>            prints the summary of the shards (run-dir/shard-N/results.json and
//                                                         shard-N/exit); exit 1 when a shard or a test failed
//   node end2end/go/shards.cjs record <run-dir>           writes the measured module durations of the shards into shard_timings.json
//   node end2end/go/shards.cjs default-shards             prints the shard count of a run that sets none (from the load now, see defaultShards)
// The plan is deterministic: the same modules, timings and shard count always give the same split.
const fs = require('fs');
const path = require('path');
const { collectModules } = require('../modules.cjs');

const TIMINGS_FILE = path.join(__dirname, 'shard_timings.json');
// Modules that must run in the same shard because they share state that outlives one suite. Every module that shares such state
// is in one area now (the Jira mock keeps its issues and links until a suite resets it, and the launchers of "Abrir con" are
// global to the server: both are in one area each), so an area is one unit of the plan. A group listed here would join areas
// into one unit; none is needed now.
const SAME_SHARD = [];
// Estimate per test for a module that has no recorded duration and no recorded module to average with.
const FALLBACK_MS_PER_TEST = 8000;

// Shard count of a run that does not set IWF_E2E_SHARDS, from the load the machine has now. The suite is CPU bound (one browser
// and one server per shard), so each shard that the load leaves no room for only adds timeouts: with the 1-minute load at half
// the cores or more, 2 shards; at or above the cores, 1 shard. A quiet machine keeps 3. The load is read once, at the start.
function defaultShards(load1, cores) {
  const busy = load1 / Math.max(cores, 1);
  if (busy < 0.5) return 3;
  if (busy < 1) return 2;
  return 1;
}

function readTimings() {
  if (!fs.existsSync(TIMINGS_FILE)) return {};
  return JSON.parse(fs.readFileSync(TIMINGS_FILE, 'utf8')).modules || {};
}

// Number of tests the module declares (the runner reads the same list). A module that cannot be loaded counts as one test.
function testCount(mod) {
  try {
    const spec = require(path.join(__dirname, '..', mod.file));
    return Array.isArray(spec.tests) ? spec.tests.length : 0;
  } catch (e) {
    return 1;
  }
}

// Balances the modules over `count` shards by their weight (longest unit first, to the lightest shard, ties to the lower index).
// A module's weight is its recorded duration; a module without one is estimated from its test count and the average cost of
// the recorded tests, so modules merged into new files keep a sane estimate until the next recording.
function plan(count, filters) {
  const modules = collectModules({ filters, goTarget: true });
  if (modules.length === 0) return [];
  const timings = readTimings();
  const tests = new Map(modules.map((m) => [m.name, testCount(m)]));
  let knownMs = 0;
  let knownTests = 0;
  for (const m of modules) {
    if (timings[m.name] !== undefined && tests.get(m.name) > 0) {
      knownMs += timings[m.name];
      knownTests += tests.get(m.name);
    }
  }
  const msPerTest = knownTests > 0 ? knownMs / knownTests : FALLBACK_MS_PER_TEST;
  const weight = (m) => (timings[m.name] !== undefined ? timings[m.name] : tests.get(m.name) * msPerTest);
  const order = new Map(modules.map((m, i) => [m.name, i]));

  const grouped = new Set();
  const units = [];
  for (const group of SAME_SHARD) {
    const members = modules.filter((m) => group.includes(m.name));
    if (members.length === 0) continue;
    members.forEach((m) => grouped.add(m.name));
    units.push(members);
  }
  for (const m of modules) if (!grouped.has(m.name)) units.push([m]);

  const unitWeight = (u) => u.reduce((sum, m) => sum + weight(m), 0);
  units.sort((a, b) => unitWeight(b) - unitWeight(a) || order.get(a[0].name) - order.get(b[0].name));

  const shards = Array.from({ length: count }, () => ({ weight: 0, modules: [] }));
  for (const unit of units) {
    let lightest = 0;
    for (let i = 1; i < count; i++) if (shards[i].weight < shards[lightest].weight) lightest = i;
    shards[lightest].modules.push(...unit);
    shards[lightest].weight += unitWeight(unit);
  }
  return shards
    .filter((s) => s.modules.length > 0)
    .map((s) => ({
      // Each shard keeps the run order of the suite, so workspaces still runs first in the shard that holds it.
      modules: s.modules.sort((a, b) => order.get(a.name) - order.get(b.name)),
      weight: s.weight,
      estimated: s.modules.filter((m) => timings[m.name] === undefined).length,
    }));
}

const sec = (ms) => `${(ms / 1000).toFixed(1)} s`;

function readShardDirs(runDir) {
  if (!fs.existsSync(runDir)) return [];
  return fs.readdirSync(runDir)
    .filter((d) => /^shard-\d+$/.test(d))
    .sort((a, b) => Number(a.slice('shard-'.length)) - Number(b.slice('shard-'.length)));
}

// Prints one summary of every shard and returns the exit code: 1 when a shard exited with an error, produced no results or a
// test failed.
function merge(runDir) {
  const shardDirs = readShardDirs(runDir);
  if (shardDirs.length === 0) {
    console.log(`No shard results in ${runDir}`);
    return 1;
  }
  let failed = false;
  let pass = 0;
  let total = 0;
  let slowest = 0;
  const rows = [];
  const failures = [];
  for (const d of shardDirs) {
    const dir = path.join(runDir, d);
    const exitFile = path.join(dir, 'exit');
    const resultsFile = path.join(dir, 'results.json');
    const exit = fs.existsSync(exitFile) ? Number(fs.readFileSync(exitFile, 'utf8').trim()) : NaN;
    if (!fs.existsSync(resultsFile)) {
      failed = true;
      rows.push(`  ${d}: no results (exit ${exit})  log ${path.join(dir, 'runner.log')}`);
      continue;
    }
    const res = JSON.parse(fs.readFileSync(resultsFile, 'utf8'));
    const tests = res.modules.flatMap((m) => m.tests.map((t) => ({ ...t, module: m.name })));
    const passed = tests.filter((t) => t.status === 'pass').length;
    const failedCount = tests.length - passed;
    pass += passed;
    total += tests.length;
    slowest = Math.max(slowest, res.wall_ms || 0);
    if (exit !== 0 || failedCount > 0) failed = true;
    rows.push(`  ${d}: ${passed}/${tests.length} passed${failedCount ? ` · ${failedCount} failed` : ''} · wall ${sec(res.wall_ms)} · exit ${exit}  log ${path.join(dir, 'runner.log')}`);
    tests.filter((t) => t.status === 'fail').forEach((t) => failures.push({ shard: d, name: `${t.module}.${t.name}`, errors: t.errors || [] }));
  }
  const fail = total - pass;
  console.log(`\n\n════ Summary (${shardDirs.length} shard${shardDirs.length === 1 ? '' : 's'}) ═════`);
  rows.forEach((r) => console.log(r));
  console.log(`  total: ${pass}/${total} passed${fail ? ` · ${fail} failed` : ''} · slowest shard ${sec(slowest)}`);
  if (failures.length) {
    console.log('  Failed:');
    for (const f of failures) {
      console.log(`    - ${f.shard} ${f.name}`);
      f.errors.slice(0, 4).forEach((l) => console.log(`        ${l}`));
    }
  }
  // A run in which no test ran (an IWF_E2E_TEST_MATCH that matches nothing in any shard) is not a pass.
  if (total === 0) {
    console.log(`  FAILED: no test ran in any shard${process.env.IWF_E2E_TEST_MATCH ? ` (IWF_E2E_TEST_MATCH=${process.env.IWF_E2E_TEST_MATCH} matched none)` : ''}.`);
    return 1;
  }
  if (failed) console.log('  FAILED: a shard or a test did not pass (see the logs above).');
  else console.log('  All good.');
  return failed ? 1 : 0;
}

// Writes the measured durations of the modules of the shards into shard_timings.json (only the modules of these results change).
function record(runDir) {
  const timings = readTimings();
  for (const d of readShardDirs(runDir)) {
    const resultsFile = path.join(runDir, d, 'results.json');
    if (!fs.existsSync(resultsFile)) continue;
    for (const m of JSON.parse(fs.readFileSync(resultsFile, 'utf8')).modules) timings[m.name] = m.ms;
  }
  const sorted = Object.fromEntries(Object.entries(timings).sort(([a], [b]) => a.localeCompare(b)));
  const about = 'Measured milliseconds per e2e module (the sum of its tests), written by `node end2end/go/shards.cjs record <run-dir>`. ' +
    'Used to balance the parallel shards of end2end/go/run_go.sh; a module without an entry is estimated from its test count.';
  fs.writeFileSync(TIMINGS_FILE, `${JSON.stringify({ about, modules: sorted }, null, 2)}\n`);
  console.log(`recorded ${Object.keys(sorted).length} module(s) in ${TIMINGS_FILE}`);
  return 0;
}

function main(argv) {
  const [cmd, ...args] = argv;
  if (cmd === 'plan') {
    const count = Number(args[0]);
    if (!Number.isInteger(count) || count < 1) {
      console.error('usage: shards.cjs plan <shards >= 1> [filter...]');
      return 2;
    }
    const filters = args.slice(1);
    const shards = plan(count, filters);
    // A filter that matches no module is an error: nothing would run, and a run must not pass without running anything.
    if (shards.length === 0) {
      console.error(filters.length
        ? `No test module matches the filter "${filters.join(' ')}" (end2end/*.e2e.cjs, end2end/go/*.e2e.cjs): nothing to run.`
        : 'No test module found (end2end/*.e2e.cjs, end2end/go/*.e2e.cjs).');
      return 1;
    }
    shards.forEach((s, i) => {
      console.log(`${i + 1}\t${s.modules.map((m) => m.name).join(' ')}`);
      console.error(`  shard ${i + 1}: ${s.modules.length} module(s), estimated ${sec(s.weight)}${s.estimated ? ` (${s.estimated} without a recorded time)` : ''}`);
    });
    return 0;
  }
  if (cmd === 'default-shards') {
    const os = require('os');
    const load1 = os.loadavg()[0];
    const cores = os.cpus().length;
    const count = defaultShards(load1, cores);
    console.error(`  shards: ${count} (load 1 min ${load1.toFixed(1)} on ${cores} cores)`);
    console.log(String(count));
    return 0;
  }
  if (cmd === 'merge' && args[0]) return merge(args[0]);
  if (cmd === 'record' && args[0]) return record(args[0]);
  console.error('usage: shards.cjs plan <shards> [filter...] | merge <run-dir> | record <run-dir>');
  return 2;
}

// The CLI runs only as a script: a test (end2end/go/shards_test.cjs) requires the module for defaultShards without running it.
if (require.main === module) process.exitCode = main(process.argv.slice(2));

module.exports = { defaultShards, plan, merge };

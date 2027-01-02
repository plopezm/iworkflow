// Checks of the shard count of a run that sets none (end2end/go/shards.cjs, defaultShards). No browser, no server:
//   node --test end2end/go/shards_test.cjs
// The rule: 3 shards while the 1-minute load is under half the cores, 2 under the cores, 1 at or above them.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { defaultShards, merge } = require('./shards.cjs');

test('defaultShards: the boundaries of the load (half the cores, the core count)', () => {
  const cases = [
    // [load1, cores, shards, why]
    [0, 12, 3, 'idle'],
    [5.99, 12, 3, 'just under half the cores'],
    [6, 12, 2, 'exactly half the cores: 2 shards (the boundary is strict)'],
    [11.99, 12, 2, 'just under the cores'],
    [12, 12, 1, 'exactly the cores: 1 shard'],
    [56, 12, 1, 'far above the cores'],
    [0.49, 1, 3, 'one core, half of it free'],
    [0.5, 1, 2, 'one core, exactly half busy'],
    [1, 1, 1, 'one core, fully busy'],
    [3, 0, 1, 'a machine that reports no cores counts as one'],
  ];
  for (const [load1, cores, shards, why] of cases) {
    assert.equal(defaultShards(load1, cores), shards, `load ${load1} on ${cores} cores: ${why}`);
  }
});

test('defaultShards: always between 1 and 3', () => {
  for (let load = 0; load <= 64; load += 0.25) {
    for (const cores of [1, 2, 4, 8, 12, 16]) {
      const n = defaultShards(load, cores);
      assert.ok(n >= 1 && n <= 3 && Number.isInteger(n), `load ${load}, ${cores} cores gave ${n}`);
    }
  }
});

// A filter that matches no module is an error of the plan: the parallel run and `make e2e-plan` stop with a message and no shard.
test('plan: a filter that matches no module exits 1 with a message and prints no shard', () => {
  const { spawnSync } = require('child_process');
  const run = spawnSync(process.execPath, [path.join(__dirname, 'shards.cjs'), 'plan', '3', 'no-such-module-xyz'], { encoding: 'utf8' });
  assert.equal(run.status, 1);
  assert.equal(run.stdout, '');
  assert.match(run.stderr, /No test module matches the filter "no-such-module-xyz"/);
});

// The merge of a run in which no test ran (a filter that matched nothing in every shard) is a failure, not a pass.
test('merge: a run with no test in any shard fails', () => {
  const runDir = fs.mkdtempSync(path.join(os.tmpdir(), 'iwf-shards-merge-'));
  const log = console.log;
  try {
    for (const index of [1, 2]) {
      const dir = path.join(runDir, `shard-${index}`);
      fs.mkdirSync(dir);
      fs.writeFileSync(path.join(dir, 'exit'), '0\n');
      fs.writeFileSync(path.join(dir, 'results.json'), JSON.stringify({ planned: [], wall_ms: 1000, modules: [] }));
    }
    const lines = [];
    console.log = (...args) => lines.push(args.join(' '));
    const status = merge(runDir);
    console.log = log;
    assert.equal(status, 1, 'no test ran: the merge must fail');
    assert.ok(lines.some((l) => /no test ran in any shard/.test(l)), 'the merge says that no test ran');
  } finally {
    console.log = log;
    fs.rmSync(runDir, { recursive: true, force: true });
  }
});

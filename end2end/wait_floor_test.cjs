// Checks of the wait floor (end2end/harness.cjs, installWaitFloor; end2end/wait_budget.cjs). They need a browser, no server:
//   node --test end2end/wait_floor_test.cjs
// The floor is 3 s here (IWF_E2E_WAIT_MS). A positive wait that asks for 300 ms is raised to the floor, so an element that
// appears after 1.5 s is found; the same call marked `probe: true` keeps its 300 ms and fails at once. The durations of both
// are printed, so the two behaviours can be compared.
process.env.IWF_E2E_WAIT_MS = '3000';
delete process.env.IWF_E2E_TEST_TIMEOUT_MS;
delete process.env.SMOKE_TIMEOUT_MS;

const test = require('node:test');
const assert = require('node:assert/strict');
const harness = require('./harness.cjs');
const { WAIT_FLOOR_MS, TEST_LIMIT_MS, budget } = require('./wait_budget.cjs');

// A page whose #late element appears 1.5 s after load; #never never appears.
const PAGE = `<!doctype html><body><script>
  setTimeout(() => { const d = document.createElement('div'); d.id = 'late'; d.textContent = 'ok'; document.body.append(d); }, 1500);
</script></body>`;

const timed = async (fn) => {
  const started = Date.now();
  try {
    await fn();
    return { ms: Date.now() - started, error: null };
  } catch (error) {
    return { ms: Date.now() - started, error };
  }
};

test('the floor values come from one setting', () => {
  assert.equal(WAIT_FLOOR_MS, 3000);
  assert.equal(TEST_LIMIT_MS, 180000, 'the per-test limit is 5 x the floor, at least 180 s');
  assert.equal(budget(300), 3000, 'a poll budget below the floor is raised to it');
  assert.equal(budget(5000), 5000, 'a poll budget above the floor is kept');
  assert.equal(budget(0), 0, 'no limit stays no limit');
});

test('a positive wait with a short timeout passes once the floor covers the element; a probe fails fast', async () => {
  const browser = await harness.launchBrowser();
  const ctx = await harness.makePage();
  try {
    await ctx.page.setContent(PAGE);

    const positive = await timed(() => ctx.page.locator('#late').waitFor({ timeout: 300 }));
    console.log(`  positive waitFor(timeout 300), element at 1.5 s: ${positive.ms} ms, ${positive.error ? 'failed' : 'passed'}`);
    assert.equal(positive.error, null, 'the floor raises the positive wait past the element');

    const clicked = await timed(() => ctx.page.locator('#late').click({ timeout: 300 }));
    console.log(`  positive click(timeout 300), element at 1.5 s: ${clicked.ms} ms, ${clicked.error ? 'failed' : 'passed'}`);
    assert.equal(clicked.error, null, 'the floor raises an actionability wait too');

    const fn = await timed(() => ctx.page.waitForFunction(() => document.getElementById('late') !== null, null, { timeout: 300 }));
    console.log(`  positive waitForFunction(timeout 300): ${fn.ms} ms, ${fn.error ? 'failed' : 'passed'}`);
    assert.equal(fn.error, null, 'the floor raises waitForFunction');

    // Negative probe: the element never comes. Kept at 400 ms, so it fails in about 0.4 s.
    const probe = await timed(() => ctx.page.locator('#never').waitFor({ timeout: 400, probe: true }));
    console.log(`  probe waitFor(timeout 400, probe), element never: ${probe.ms} ms, ${probe.error ? 'timed out' : 'passed'}`);
    assert.ok(probe.error && /Timeout/.test(probe.error.message), 'the probe times out');
    assert.ok(probe.ms < 1500, `a probe stays fast (took ${probe.ms} ms)`);

    // The same call without the marker is raised to the floor, so it runs for about 3 s.
    const raised = await timed(() => ctx.page.locator('#never').waitFor({ timeout: 400 }));
    console.log(`  positive waitFor(timeout 400), element never: ${raised.ms} ms, ${raised.error ? 'timed out' : 'passed'}`);
    assert.ok(raised.error && /Timeout/.test(raised.error.message), 'the positive wait times out too');
    assert.ok(raised.ms >= 2500, `the positive wait runs to the floor (took ${raised.ms} ms)`);

    // The caller's options object is not changed by the floor.
    const options = { timeout: 300 };
    await ctx.page.locator('#late').waitFor(options);
    assert.equal(options.timeout, 300, 'the caller object keeps its timeout');
  } finally {
    await ctx.close();
    await browser.close();
  }
});

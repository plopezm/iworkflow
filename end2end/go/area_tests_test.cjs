// Checks of the helper that builds the tests of an area aggregator (end2end/go/area_tests.cjs). No browser, no server:
//   node --test end2end/go/area_tests_test.cjs
const test = require('node:test');
const assert = require('node:assert/strict');
const { areaTests } = require('./area_tests.cjs');

// A loader standing for the require of an aggregator: the parts are the modules of a map.
const loaderOf = (modules) => (part) => {
  if (!(part in modules)) throw new Error(`no module ${part}`);
  return modules[part];
};

test('areaTests: the tests of the parts, in the order of the parts', () => {
  const load = loaderOf({
    './a.cjs': { tests: [{ name: 'a1' }, { name: 'a2' }] },
    './b.cjs': { tests: [{ name: 'b1' }] },
  });
  assert.deepEqual(areaTests('demo', ['./a.cjs', './b.cjs'], load).map((t) => t.name), ['a1', 'a2', 'b1']);
});

test('areaTests: a part without a tests export is an error that names the area and the part', () => {
  const load = loaderOf({ './a.cjs': { tests: [{ name: 'a1' }] }, './typo.cjs': { tset: [{ name: 'x' }] } });
  assert.throws(() => areaTests('demo', ['./a.cjs', './typo.cjs'], load), /demo: \.\/typo\.cjs exports no tests array/);
});

test('areaTests: a part that exports an empty tests array is an error, not an empty area', () => {
  const load = loaderOf({ './empty.cjs': { tests: [] } });
  assert.throws(() => areaTests('demo', ['./empty.cjs'], load), /demo: \.\/empty\.cjs exports an empty tests array/);
});

test('areaTests: a declared empty stub contributes no test and is not an error', () => {
  const load = loaderOf({
    './a.cjs': { tests: [{ name: 'a1' }] },
    './stub.cjs': { tests: [], emptyStub: 'replaced by ./a.cjs' },
  });
  assert.deepEqual(areaTests('demo', ['./a.cjs', './stub.cjs'], load).map((t) => t.name), ['a1']);
});

test('areaTests: a stub that still exports tests is an error (the stub declaration would hide them)', () => {
  const load = loaderOf({ './stub.cjs': { tests: [{ name: 'x' }], emptyStub: 'reason' } });
  assert.throws(() => areaTests('demo', ['./stub.cjs'], load), /demo: \.\/stub\.cjs declares emptyStub but exports 1 test/);
});

test('areaTests: a part that fails to load fails the area', () => {
  assert.throws(() => areaTests('demo', ['./missing.cjs'], loaderOf({})), /no module \.\/missing\.cjs/);
});

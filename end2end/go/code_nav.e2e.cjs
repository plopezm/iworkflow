// Area code_nav: 4 test module(s), run in this order. Each file in areas/code_nav/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/code_nav/code_navigation.e2e.cjs',
  './areas/code_nav/code_navigation_diff.e2e.cjs',
  './areas/code_nav/code_navigation_followups.e2e.cjs',
  './areas/code_nav/code_navigation_mobile.e2e.cjs',
];

module.exports = {
  name: 'code_nav',
  get tests() {
    return areaTests('code_nav', PARTS, require);
  },
};

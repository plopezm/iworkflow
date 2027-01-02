// Area bots_morph_refresh: 5 test module(s), run in this order. Each file in areas/bots_morph_refresh/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/bots_morph_refresh/bots_exceptions_morph.e2e.cjs',
  './areas/bots_morph_refresh/bots_morph.e2e.cjs',
  './areas/bots_morph_refresh/bots_permissions_morph.e2e.cjs',
  './areas/bots_morph_refresh/bots_refresh_morph.e2e.cjs',
  './areas/bots_morph_refresh/bots_schedules_morph.e2e.cjs',
];

module.exports = {
  name: 'bots_morph_refresh',
  get tests() {
    return areaTests('bots_morph_refresh', PARTS, require);
  },
};

// Area bots_settings: 3 test module(s), run in this order. Each file in areas/bots_settings/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/bots_settings/bots_app_control_settings.e2e.cjs',
  './areas/bots_settings/bots_permissions.e2e.cjs',
  './areas/bots_settings/bots_settings_screens.e2e.cjs',
];

module.exports = {
  name: 'bots_settings',
  get tests() {
    return areaTests('bots_settings', PARTS, require);
  },
};

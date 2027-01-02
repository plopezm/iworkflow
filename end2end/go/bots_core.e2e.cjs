// Area bots_core: 9 test module(s), run in this order. Each file in areas/bots_core/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/bots_core/bots.e2e.cjs',
  './areas/bots_core/bots_bot_screens.e2e.cjs',
  './areas/bots_core/bots_cancel_confirms.e2e.cjs',
  './areas/bots_core/bots_changes.e2e.cjs',
  './areas/bots_core/bots_menu_flows.e2e.cjs',
  './areas/bots_core/bots_s15.e2e.cjs',
  './areas/bots_core/bots_tab_state.e2e.cjs',
  './areas/bots_core/bots_two_forms.e2e.cjs',
  './areas/bots_core/bots_ui.e2e.cjs',
];

module.exports = {
  name: 'bots_core',
  get tests() {
    return areaTests('bots_core', PARTS, require);
  },
};

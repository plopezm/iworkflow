// Area workspaces: 6 test module(s), run in this order. Each file in areas/workspaces/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/workspaces/workspaces.e2e.cjs',
  './areas/workspaces/data_home.e2e.cjs',
  './areas/workspaces/workspace_colors.e2e.cjs',
  './areas/workspaces/workspace_path_edit.e2e.cjs',
  './areas/workspaces/workspace_register_load.e2e.cjs',
  './areas/workspaces/workspaces_refresh.e2e.cjs',
];

module.exports = {
  name: 'workspaces',
  replaces: ['workspaces'],
  get tests() {
    return areaTests('workspaces', PARTS, require);
  },
};

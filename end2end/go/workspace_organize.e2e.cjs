// Area workspace_organize: 6 test module(s), run in this order. Each file in areas/workspace_organize/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/workspace_organize/multi_project_tasks.e2e.cjs',
  './areas/workspace_organize/related_projects.e2e.cjs',
  './areas/workspace_organize/settings.e2e.cjs',
  './areas/workspace_organize/workspace_base_branch_remote.e2e.cjs',
  './areas/workspace_organize/workspace_create_flow.e2e.cjs',
  './areas/workspace_organize/workspace_groups.e2e.cjs',
];

module.exports = {
  name: 'workspace_organize',
  replaces: ['related_projects', 'settings'],
  get tests() {
    return areaTests('workspace_organize', PARTS, require);
  },
};

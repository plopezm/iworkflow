// Area task_actions: 5 test module(s), run in this order. Each file in areas/task_actions/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/task_actions/modals_mobile.e2e.cjs',
  './areas/task_actions/open_with.e2e.cjs',
  './areas/task_actions/open_with_projects.e2e.cjs',
  './areas/task_actions/task_actions_layout.e2e.cjs',
  './areas/task_actions/tasks_actions.e2e.cjs',
];

module.exports = {
  name: 'task_actions',
  get tests() {
    return areaTests('task_actions', PARTS, require);
  },
};

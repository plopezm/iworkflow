// Area task_lifecycle: 2 test module(s), run in this order. Each file in areas/task_lifecycle/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/task_lifecycle/task_multi_lifecycle.e2e.cjs',
  './areas/task_lifecycle/task_subagents.e2e.cjs',
];

module.exports = {
  name: 'task_lifecycle',
  get tests() {
    return areaTests('task_lifecycle', PARTS, require);
  },
};

// Area tasks_core: 2 test module(s), run in this order. Each file in areas/tasks_core/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/tasks_core/tasks.e2e.cjs',
  './areas/tasks_core/tasks_edit.e2e.cjs',
];

module.exports = {
  name: 'tasks_core',
  replaces: ['tasks'],
  get tests() {
    return areaTests('tasks_core', PARTS, require);
  },
};

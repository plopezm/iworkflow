// Area tasks_create: 5 test module(s), run in this order. Each file in areas/tasks_create/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/tasks_create/submit_progress.e2e.cjs',
  './areas/tasks_create/task_composer.e2e.cjs',
  './areas/tasks_create/task_creation_projects.e2e.cjs',
  './areas/tasks_create/task_form_paste.e2e.cjs',
  './areas/tasks_create/task_header_workspace.e2e.cjs',
];

module.exports = {
  name: 'tasks_create',
  get tests() {
    return areaTests('tasks_create', PARTS, require);
  },
};

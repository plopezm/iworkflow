// Area task_panes: 7 test module(s), run in this order. Each file in areas/task_panes/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/task_panes/task_attachments_lightbox.e2e.cjs',
  './areas/task_panes/task_file_attachments.e2e.cjs',
  './areas/task_panes/task_file_search.e2e.cjs',
  './areas/task_panes/task_hooks.e2e.cjs',
  './areas/task_panes/task_hooks_strip.e2e.cjs',
  './areas/task_panes/task_leave_actions.e2e.cjs',
  './areas/task_panes/task_tabs_state.e2e.cjs',
];

module.exports = {
  name: 'task_panes',
  get tests() {
    return areaTests('task_panes', PARTS, require);
  },
};

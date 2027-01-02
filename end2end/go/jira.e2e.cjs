// Area jira: 8 test module(s), run in this order. Each file in areas/jira/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/jira/jira.e2e.cjs',
  './areas/jira/jira_epics.e2e.cjs',
  './areas/jira/jira_lanes.e2e.cjs',
  './areas/jira/jira_task_tab.e2e.cjs',
  './areas/jira/merge_jira_link.e2e.cjs',
  './areas/jira/multiproject.e2e.cjs',
  './areas/jira/project_picker_flows.e2e.cjs',
  './areas/jira/settings_groups.e2e.cjs',
];

module.exports = {
  name: 'jira',
  get tests() {
    return areaTests('jira', PARTS, require);
  },
};

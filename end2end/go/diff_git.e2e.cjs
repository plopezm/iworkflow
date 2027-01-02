// Area diff_git: 10 test module(s), run in this order. Each file in areas/diff_git/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/diff_git/branch_loading_failure.e2e.cjs',
  './areas/diff_git/branch_manager.e2e.cjs',
  './areas/diff_git/branch_remote_loading.e2e.cjs',
  './areas/diff_git/branch_search.e2e.cjs',
  './areas/diff_git/diff_mobile.e2e.cjs',
  './areas/diff_git/diff_project_loading.e2e.cjs',
  './areas/diff_git/diff_projects_header.e2e.cjs',
  './areas/diff_git/diff_report.e2e.cjs',
  './areas/diff_git/diff_resize.e2e.cjs',
  './areas/diff_git/git_changes.e2e.cjs',
];

module.exports = {
  name: 'diff_git',
  get tests() {
    return areaTests('diff_git', PARTS, require);
  },
};

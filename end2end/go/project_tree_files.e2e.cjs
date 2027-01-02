// Area project_tree_files: 4 test module(s), run in this order. Each file in areas/project_tree_files/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/project_tree_files/code_editor.e2e.cjs',
  './areas/project_tree_files/content_search.e2e.cjs',
  './areas/project_tree_files/markdown_view.e2e.cjs',
  './areas/project_tree_files/project_tree.e2e.cjs',
];

module.exports = {
  name: 'project_tree_files',
  replaces: ['project_tree'],
  get tests() {
    return areaTests('project_tree_files', PARTS, require);
  },
};

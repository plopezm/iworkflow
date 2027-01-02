// Area board: 11 test module(s), run in this order. Each file in areas/board/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/board/board_attention_card.e2e.cjs',
  './areas/board/board_live_sidebar.e2e.cjs',
  './areas/board/board_refresh.e2e.cjs',
  './areas/board/board_tabs.e2e.cjs',
  './areas/board/dashboard_graph_refresh.e2e.cjs',
  './areas/board/dashboard_tabs.e2e.cjs',
  './areas/board/logs.e2e.cjs',
  './areas/board/redesign.e2e.cjs',
  './areas/board/summaries.e2e.cjs',
  './areas/board/tasks_board.e2e.cjs',
  './areas/board/tasks_graph.e2e.cjs',
];

module.exports = {
  name: 'board',
  get tests() {
    return areaTests('board', PARTS, require);
  },
};

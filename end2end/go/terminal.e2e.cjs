// Area terminal: 5 test module(s), run in this order. Each file in areas/terminal/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/terminal/finish_processes.e2e.cjs',
  './areas/terminal/terminal.e2e.cjs',
  './areas/terminal/terminal_notice_toast.e2e.cjs',
  './areas/terminal/terminal_scroll.e2e.cjs',
  './areas/terminal/terminal_shell.e2e.cjs',
];

module.exports = {
  name: 'terminal',
  get tests() {
    return areaTests('terminal', PARTS, require);
  },
};

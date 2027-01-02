// Area bots_login_tools: 3 test module(s), run in this order. Each file in areas/bots_login_tools/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/bots_login_tools/bots_app_control_mcp.e2e.cjs',
  './areas/bots_login_tools/bots_claude_login.e2e.cjs',
  './areas/bots_login_tools/bots_codex_login.e2e.cjs',
];

module.exports = {
  name: 'bots_login_tools',
  get tests() {
    return areaTests('bots_login_tools', PARTS, require);
  },
};

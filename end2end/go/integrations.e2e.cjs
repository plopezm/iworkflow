// Area integrations: 7 test module(s), run in this order. Each file in areas/integrations/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/integrations/cloud_accounts.e2e.cjs',
  './areas/integrations/code_hosting.e2e.cjs',
  './areas/integrations/engram.e2e.cjs',
  './areas/integrations/engram_settings.e2e.cjs',
  './areas/integrations/relay_nodes.e2e.cjs',
  './areas/integrations/transcription.e2e.cjs',
  './areas/integrations/usage_limits.e2e.cjs',
];

module.exports = {
  name: 'integrations',
  replaces: ['code_hosting'],
  get tests() {
    return areaTests('integrations', PARTS, require);
  },
};

// Area chat: 6 test module(s), run in this order. Each file in areas/chat/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/chat/btw_pi.e2e.cjs',
  './areas/chat/btw_questions.e2e.cjs',
  './areas/chat/btw_thread.e2e.cjs',
  './areas/chat/chat_flicker.e2e.cjs',
  './areas/chat/chat_links.e2e.cjs',
  './areas/chat/chat_time.e2e.cjs',
];

module.exports = {
  name: 'chat',
  get tests() {
    return areaTests('chat', PARTS, require);
  },
};

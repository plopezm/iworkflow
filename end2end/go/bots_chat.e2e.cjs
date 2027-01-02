// Area bots_chat: 10 test module(s), run in this order. Each file in areas/bots_chat/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/bots_chat/bots_app_control_chat.e2e.cjs',
  './areas/bots_chat/bots_chat.e2e.cjs',
  './areas/bots_chat/bots_chat_back.e2e.cjs',
  './areas/bots_chat/bots_folder_picker.e2e.cjs',
  './areas/bots_chat/bots_form_pickers_screens.e2e.cjs',
  './areas/bots_chat/bots_history_pending.e2e.cjs',
  './areas/bots_chat/bots_knowledge_sources.e2e.cjs',
  './areas/bots_chat/bots_model_pickers.e2e.cjs',
  './areas/bots_chat/bots_model_preload.e2e.cjs',
  './areas/bots_chat/bots_model_retry.e2e.cjs',
];

module.exports = {
  name: 'bots_chat',
  get tests() {
    return areaTests('bots_chat', PARTS, require);
  },
};

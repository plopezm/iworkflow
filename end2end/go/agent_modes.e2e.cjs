// Area agent_modes: 13 test module(s), run in this order. Each file in areas/agent_modes/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/agent_modes/agent_codex_chat.e2e.cjs',
  './areas/agent_modes/agent_codex_terminal.e2e.cjs',
  './areas/agent_modes/agent_font.e2e.cjs',
  './areas/agent_modes/agent_mode_prompt.e2e.cjs',
  './areas/agent_modes/agent_model_catalog.e2e.cjs',
  './areas/agent_modes/agent_prompt.e2e.cjs',
  './areas/agent_modes/agent_settings.e2e.cjs',
  './areas/agent_modes/agent_settings_session.e2e.cjs',
  './areas/agent_modes/agent_terminal_prompts.e2e.cjs',
  './areas/agent_modes/agent_view_mode.e2e.cjs',
  './areas/agent_modes/agents_files.e2e.cjs',
  './areas/agent_modes/default_agent_mode.e2e.cjs',
  './areas/agent_modes/task_view_mode.e2e.cjs',
];

module.exports = {
  name: 'agent_modes',
  get tests() {
    return areaTests('agent_modes', PARTS, require);
  },
};

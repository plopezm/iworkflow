// Area bots_schedules: 2 test module(s), run in this order. Each file in areas/bots_schedules/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/bots_schedules/bots_schedule_skills.e2e.cjs',
  './areas/bots_schedules/bots_schedules.e2e.cjs',
];

module.exports = {
  name: 'bots_schedules',
  get tests() {
    return areaTests('bots_schedules', PARTS, require);
  },
};

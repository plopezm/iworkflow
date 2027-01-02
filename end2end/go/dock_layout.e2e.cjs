// Area dock_layout: 13 test module(s), run in this order. Each file in areas/dock_layout/ keeps its own tests,
// moved as they were (see end2end/go/README.md, "Areas"). The parts load when the area runs (the getter below), so a module that
// needs its environment does not break the shard planner, which reads `replaces` and the test count.
const { areaTests } = require('./area_tests.cjs');

const PARTS = [
  './areas/dock_layout/appearance_card.e2e.cjs',
  './areas/dock_layout/composer_halo.e2e.cjs',
  './areas/dock_layout/confirm_dialog.e2e.cjs',
  './areas/dock_layout/dock_dirty_fields.e2e.cjs',
  './areas/dock_layout/dock_links_narrow.e2e.cjs',
  './areas/dock_layout/dock_open_file_morph.e2e.cjs',
  './areas/dock_layout/language_dirty_fields.e2e.cjs',
  './areas/dock_layout/language_dock_panes.e2e.cjs',
  './areas/dock_layout/language_morph.e2e.cjs',
  './areas/dock_layout/menu_overlay.e2e.cjs',
  './areas/dock_layout/panel_resize.e2e.cjs',
  './areas/dock_layout/preferences.e2e.cjs',
  './areas/dock_layout/stale_dialog.e2e.cjs',
];

module.exports = {
  name: 'dock_layout',
  get tests() {
    return areaTests('dock_layout', PARTS, require);
  },
};

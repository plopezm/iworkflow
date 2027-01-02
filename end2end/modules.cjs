// The module list of the e2e suite (CommonJS). One definition for the runner (run.e2e.cjs) and for the shard planner
// (end2end/go/shards.cjs), so a shard always holds modules the runner would run.
const fs = require('fs');
const path = require('path');

// Scripts that start their own server and browser and have their own runner (qr_login.sh). They run when required, so
// the suite must not load them: without their environment they abort the whole process and hide every later module.
const STANDALONE = new Set(['qr_login.e2e.cjs']);

function listSpecs(dir, prefix) {
  if (!fs.existsSync(dir)) return [];
  return fs.readdirSync(dir)
    .filter((f) => f.endsWith('.e2e.cjs'))
    .filter((f) => !f.startsWith('_') && f !== 'run.e2e.cjs') // throwaway probes + the runner
    .filter((f) => !STANDALONE.has(f))
    .map((f) => ({ file: path.join(prefix, f), name: f.replace(/.e2e.cjs$/, '') }));
}

// The modules in run order. filters: substrings of the module name or file (any of them selects a module); only: exact module
// names (IWF_E2E_ONLY_MODULES of a shard), applied after the filters. goTarget: the go/ files are the modules (one area file each,
// see end2end/go/README.md), and a root module listed in an area's `replaces` is replaced by that area.
// workspaces runs first: its "empty state" test needs a fresh (empty) shared DB; the other modules may have registered workspaces.
function collectModules({ filters = [], goTarget = false, only = [] } = {}) {
  const root = listSpecs(__dirname, '');
  const goSpecs = goTarget ? listSpecs(path.join(__dirname, 'go'), 'go') : [];
  const replaced = new Set(goSpecs.flatMap((m) => require(path.join(__dirname, m.file)).replaces || []));
  const modules = [...goSpecs, ...root.filter((m) => !replaced.has(m.name))]
    .sort((a, b) => {
      const aW = a.name === 'workspaces' ? 0 : 1;
      const bW = b.name === 'workspaces' ? 0 : 1;
      return aW === bW ? a.name.localeCompare(b.name) : aW - bW;
    });
  return modules
    .filter((m) => filters.length === 0 || filters.some((f) => m.name.includes(f) || m.file.includes(f)))
    .filter((m) => only.length === 0 || only.includes(m.name));
}

module.exports = { collectModules, listSpecs, STANDALONE };

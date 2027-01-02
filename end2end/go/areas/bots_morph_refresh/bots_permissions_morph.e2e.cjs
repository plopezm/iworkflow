// end2end/go/areas/bots_morph_refresh/bots_permissions_morph.e2e.cjs
// Go-mode e2e of the permission answers that must not reload the page (odd/tasks/bots.md, T9a; S10, S14): "Permitir siempre"
// turns a request into a grant, and "Revocar" asks first, then removes it or keeps it when the question is cancelled. Every step
// checks that the document was not reloaded and that the swaps are morphs (see _bots_helpers.cjs). A request is put in the
// server's database as a bot would leave it, as bots_permissions does. Run it alone with
// `end2end/go/run_go.sh bots_permissions_morph`.
const { execFileSync } = require('child_process');
const helpers = require('../../_bots_helpers.cjs');

const { visible, delay, markDocument, checkStep, waitNotice, setConfirm } = helpers;

const TAG = Date.now().toString();
const DB_PATH = process.env.IWF_E2E_DB_PATH;
// The bot that asks: the screen names it by its id when no bot has that id.
const ACTOR = `e2e-bot-morph-${TAG}`;

// seedRequest writes one open request, as the guard does when a bot asks for a path outside its directory. It returns the id.
function seedRequest(target) {
  if (!DB_PATH) throw new Error('IWF_E2E_DB_PATH is not set: run this suite with end2end/go/run_go.sh');
  const id = `e2e-req-morph-${TAG}-${Math.random().toString(36).slice(2, 10)}`;
  const script = [
    'import sqlite3, sys, time',
    'db = sqlite3.connect(sys.argv[1], timeout=10)',
    "db.execute(\"INSERT INTO bot_permission_requests (id, actor, action, target, decision, decided_by, created_at, decided_at)"
      + " VALUES (?, ?, 'write', ?, '', '', ?, 0)\", (sys.argv[2], sys.argv[3], sys.argv[4], time.time_ns()))",
    'db.commit()',
  ].join('\n');
  execFileSync('python3', ['-I', '-c', script, DB_PATH, id, ACTOR, target], { stdio: 'pipe' });
  return id;
}

const requestRow = (ctx, id) => visible(ctx, `[data-permission-request="${id}"]`);
const grantRow = (ctx, target) => visible(ctx, '[data-permission-grant]').filter({ hasText: target });

// Opens the permissions screen by a load, then marks the document: every click after the load is checked.
async function openPermissions(ctx) {
  await ctx.goto('/bots/permissions');
  await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
  await markDocument(ctx);
}

// Permits a request for good and waits for the grant to show. The click guard holds answers for 500 ms after a list changes,
// so the screen settles before the next click.
async function allowAlways(ctx, id, target) {
  await requestRow(ctx, id).getByRole('button', { name: 'Permitir siempre', exact: true }).click();
  await waitNotice(ctx, 'Decisión registrada.');
  await grantRow(ctx, target).waitFor({ timeout: 10000 });
  await checkStep(ctx, 'permitir siempre');
  await delay(700);
}

module.exports = {
  name: 'bots_permissions_morph',
  tests: [
    {
      name: 'permisos: permitir siempre y revocar (confirmado) se hacen sin recargar la página',
      fn: async (ctx) => {
        const target = `/etc/e2e-${TAG}/morph-always.txt`;
        const id = seedRequest(target);
        await openPermissions(ctx);
        await requestRow(ctx, id).waitFor({ timeout: 10000 });
        await allowAlways(ctx, id, target);

        await setConfirm(ctx, 'accept');
        await grantRow(ctx, target).getByRole('button', { name: 'Revocar', exact: true }).click();
        await waitNotice(ctx, 'Permiso revocado.');
        await checkStep(ctx, 'revocar confirmado');
        ctx.assert((await grantRow(ctx, target).count()) === 0, 'el permiso revocado sigue activo');
      },
    },
    {
      name: 'permisos: cancelar la revocación no recarga la página y el permiso sigue',
      fn: async (ctx) => {
        const target = `/etc/e2e-${TAG}/morph-keep.txt`;
        const id = seedRequest(target);
        await openPermissions(ctx);
        await requestRow(ctx, id).waitFor({ timeout: 10000 });
        await allowAlways(ctx, id, target);

        await setConfirm(ctx, 'reject');
        try {
          await grantRow(ctx, target).getByRole('button', { name: 'Revocar', exact: true }).click();
          await delay(600);
        } finally {
          await setConfirm(ctx, 'accept');
        }
        await checkStep(ctx, 'revocar cancelado');
        ctx.assert((await grantRow(ctx, target).count()) === 1, 'el permiso desapareció al cancelar la revocación');
      },
    },
  ],
};

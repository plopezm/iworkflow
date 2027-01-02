// end2end/go/areas/integrations/relay_nodes.e2e.cjs
// Go-mode e2e of relay mode in the browser (odd/tasks/relay.md, T8b; S3, S5, S10, S12, S13):
//  - the relay nodes card of /settings/relay: add a node with its fingerprint, probe it online and untrusted, see it
//    offline once the process is killed, and remove it;
//  - the run-on selector of the task form: shown only when an enabled node exists; choosing a node shows the no-push
//    notice, and with uncommitted changes in the repository the dirty warning; the notice refreshes with htmx when the
//    selector changes;
//  - the pending-sync badge of a task detail page: it appears while the result awaits its copy on the master, and it is
//    refreshed in place (hx-swap morph) when the page is told to reload the status.
// The online node is the real irelay binary the runner built (IWF_E2E_IRELAY_BIN), on a free port, with a temporary data
// folder and root, pinned to the master certificate of the server (IWF_E2E_IWF_HOME/relay/relay-cert.pem). The nodes the
// tests start are killed and removed at the end of each test. Labels are the Spanish ones the suite runs with (es).

const fs = require('fs');
const path = require('path');
const net = require('net');
const crypto = require('crypto');
const { spawn, execFileSync } = require('child_process');
const { registerRepo, openCreate, fillCreate, submitCreate, taskIdByTitle, shot, sleep } = require('../../_task_creation_helpers.cjs');

const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const CARD = '[data-relay-nodes-card]';
const CREATE = 'form:has(select[name=workspace_id]):visible';
const NOTICE = `${CREATE} [id^="board-run-on-notice"]`;
const NO_PUSH = 'no puede hacer push';
const DIRTY = 'cambios sin commitear';
const PENDING_SYNC = 'Pendiente de sincronizar';

// The fingerprint the master pins: SHA-256 of the DER certificate, as relayproto.FingerprintOf computes it.
function masterFingerprint() {
  const home = process.env.IWF_E2E_IWF_HOME;
  if (!home) throw new Error('IWF_E2E_IWF_HOME is not set: run this suite through end2end/go/run_go.sh');
  const cert = new crypto.X509Certificate(fs.readFileSync(path.join(home, 'relay', 'relay-cert.pem')));
  return crypto.createHash('sha256').update(cert.raw).digest('hex');
}

// A free loopback port. The node binds it right after, so the window is short.
function freePort() {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.on('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      server.close(() => resolve(port));
    });
  });
}

// A fingerprint no node presents: a node pinned to it is untrusted, and a node with it as pinned is never reached.
const randomFingerprint = () => crypto.randomBytes(32).toString('hex');

// The node processes the current test started; the test stops them in its finally block.
const started = [];

// Starts the irelay binary over root and resolves once its banner names the address and the fingerprint. The process
// gets a clean environment and a temporary home, so it cannot read the user's configuration.
// The options are optional: path is the PATH of the node, so a test can decide which agent programs it finds.
async function startNode(name, root, options = {}) {
  const binary = process.env.IWF_E2E_IRELAY_BIN;
  if (!binary) throw new Error('IWF_E2E_IRELAY_BIN is not set: run this suite through end2end/go/run_go.sh');
  const home = fs.mkdtempSync(path.join(TMP, 'relay-node-home-'));
  const port = await freePort();
  const address = `127.0.0.1:${port}`;
  const child = spawn(binary, [
    '--listen', address, '--data-dir', path.join(home, 'data'), '--name', name,
    '--root', root, '--master-fingerprint', masterFingerprint(),
  ], { env: { PATH: options.path || process.env.PATH, HOME: home, TMPDIR: home }, stdio: ['ignore', 'pipe', 'ignore'] });
  const node = { child, address, fingerprint: '', exited: false };
  child.on('exit', () => { node.exited = true; });
  started.push(node);
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(`irelay did not print its banner: ${address}`)), 15000);
    let buffer = '';
    child.stdout.on('data', (chunk) => {
      buffer += chunk.toString();
      const match = buffer.match(/Fingerprint:\s*([0-9a-f]{64})/);
      if (match && buffer.includes(`Listen:`)) {
        node.fingerprint = match[1];
        clearTimeout(timer);
        resolve();
      }
    });
    child.on('exit', (code) => { clearTimeout(timer); reject(new Error(`irelay exited with ${code} before its banner`)); });
  });
  return node;
}

// Kills every node the test started. A node that is already gone is not an error.
function stopNodes() {
  for (const node of started.splice(0)) {
    if (!node.exited) node.child.kill();
  }
}

// Polls fn until it returns a truthy value or the time runs out; the settings card and the notices settle a little later.
async function until(fn, what, ms = 25000) {
  const end = Date.now() + ms;
  for (;;) {
    const value = await fn();
    if (value) return value;
    if (Date.now() > end) throw new Error(`tiempo agotado esperando: ${what}`);
    await sleep(250);
  }
}

// The settings card of the relay nodes section.
async function openRelaySettings(ctx) {
  await ctx.goto('/settings/relay');
  await ctx.page.locator(CARD).waitFor({ state: 'visible', timeout: 15000 });
}

// Adds a node from the settings card and waits until its row is listed. It returns the node identifier of the row.
async function addNode(ctx, name, address, fingerprint) {
  const page = ctx.page;
  await openRelaySettings(ctx);
  await page.locator('#relay-form-name').fill(name);
  await page.locator('#relay-form-address').fill(address);
  await page.locator('#relay-form-fingerprint').fill(fingerprint);
  await page.getByRole('button', { name: 'Añadir nodo' }).click();
  const row = page.locator(`${CARD} [data-node-id]`, { hasText: name }).first();
  await row.waitFor({ state: 'visible', timeout: 15000 });
  return row.getAttribute('data-node-id');
}

// The state the card shows for a node: online, offline, untrusted, revoked, or "unchecked" before the first probe.
const rowState = (ctx, id) => ctx.page.locator(`#relay-node-${id}`).getAttribute('data-node-state');

async function waitState(ctx, id, state, ms) {
  await until(async () => (await rowState(ctx, id)) === state, `el nodo ${id} en estado ${state}`, ms);
}

// Removes a node through its row, if it is still listed. Used by the tests' cleanup: the nodes must not outlive a test.
async function removeNodeIfListed(ctx, id) {
  await openRelaySettings(ctx);
  const row = ctx.page.locator(`#relay-node-${id}`);
  if ((await row.count()) === 0) return;
  await row.getByRole('button', { name: 'Eliminar' }).click();
  await row.waitFor({ state: 'detached', timeout: 15000 });
}

// A folder of agent programs for a node: each name is a shell script that prints its name, so the node's PATH set to this
// folder finds exactly these agents.
function makeShims(dir, names) {
  fs.mkdirSync(dir, { recursive: true });
  for (const name of names) {
    fs.writeFileSync(path.join(dir, name), `#!/bin/sh\necho "shim-${name}"\n`, { mode: 0o755 });
  }
  return dir;
}

// The runtimes the agent select of the create form offers, without its placeholder entry.
async function agentOptions(ctx) {
  const values = await ctx.page.locator(`${CREATE} select[name=agent_runtime] option`).evaluateAll((options) => options.map((option) => option.value));
  return values.filter(Boolean).sort();
}

// The run-on selector of the create form, after its advanced options are opened.
async function openRunOn(ctx) {
  const page = ctx.page;
  await page.locator(`${CREATE} input[name=show_advanced]`).check();
  return page.locator(`${CREATE} select[name=node_id]`);
}

// A tracked file of the repository is modified: only tracked changes count as uncommitted (T5e reads the status without
// untracked files).
function dirtyRepo(dir) {
  fs.appendFileSync(path.join(dir, 'README.md'), `cambio sin commitear ${Date.now()}\n`);
}

// The SQL of the pending-sync seed. Every table and column name is the schema's: the tasks table of
// internal/core/db/migrations. Its columns are status and updated_at (20260928165016_create_tasks.sql), node_id
// (20261224110000_add_task_node_id.sql), view_mode (20261128100000_add_task_view_mode.sql) and result_pending_since
// (20261224120000_task_result_pending.sql, in the format of updated_at). The values are the schema's too: status
// 'awaiting_review' (StatusAwaitingReview), view_mode 'terminal' (AgentViewModeTerminal). result_pending_since is what the
// master reads as "awaiting its copy" (models.Task.AwaitsResultSync), so the seed sets it from the row's own updated_at.
// If one of those names changes in the schema, the seed or the check below no longer matches and the seed fails.
const SQL_SEED_PENDING = "UPDATE tasks SET status = 'awaiting_review', node_id = ?, view_mode = 'terminal', result_pending_since = (SELECT updated_at FROM tasks WHERE id = ?) WHERE id = ?";
const SQL_CLEAR_PENDING = 'UPDATE tasks SET result_pending_since = NULL WHERE id = ?';
// Counts the row when its result_pending_since is set (1) or NULL (0), the state the seed asked for.
const SQL_CHECK_PENDING = 'SELECT COUNT(*) FROM tasks WHERE id = ? AND ((? = 1) = (result_pending_since IS NOT NULL))';

// The Python that applies the seed with the sqlite3 module, run with -I. Its arguments are the database file, the task, the
// node and '1' or '0' for pending. It prints how many rows match the check: 1 when the seed took effect. The SQL is
// embedded as JSON string literals; those are valid Python literals because the statements have no double quotes and no
// backslashes (their single quotes are fine inside a double-quoted Python string).
const SEED_PENDING_PY = [
  'import sqlite3, sys',
  'db = sqlite3.connect(sys.argv[1], timeout=10)',
  'task, node, pending = sys.argv[2], sys.argv[3], sys.argv[4] == "1"',
  'if pending:',
  `    db.execute(${JSON.stringify(SQL_SEED_PENDING)}, (node, task, task))`,
  'else:',
  `    db.execute(${JSON.stringify(SQL_CLEAR_PENDING)}, (task,))`,
  'db.commit()',
  `n = db.execute(${JSON.stringify(SQL_CHECK_PENDING)}, (task, 1 if pending else 0)).fetchone()[0]`,
  'print(n)',
].join('\n');

// Seeds a task that awaits its copy on the master (S10): it awaits review, names a node and is in terminal mode, so its
// status badge carries the live attributes. Runs SEED_PENDING_PY against the database of the server under test.
function markPendingSync(taskId, nodeId, pending) {
  const file = process.env.IWF_E2E_DB_PATH;
  if (!file) throw new Error('IWF_E2E_DB_PATH is not set: run this suite through end2end/go/run_go.sh');
  const out = execFileSync('python3', ['-I', '-c', SEED_PENDING_PY, file, taskId, nodeId, pending ? '1' : '0'], { encoding: 'utf8' });
  if (out.trim() !== '1') throw new Error(`la semilla de la tarea ${taskId} no quedó como se esperaba: ${out}`);
}

module.exports = {
  name: 'relay_nodes',
  tests: [
    {
      name: 'relay settings: un nodo con su huella se sondea en línea, con huella ajena no es fiable, y al caerse queda sin conexión',
      fn: async (ctx) => {
        const root = fs.mkdtempSync(path.join(TMP, 'relay-root-'));
        let nodeId = '';
        try {
          const node = await startNode('ana', root);
          nodeId = await addNode(ctx, 'ana-online', node.address, node.fingerprint);
          await waitState(ctx, nodeId, 'online', 25000);

          node.child.kill();
          await waitState(ctx, nodeId, 'offline', 25000);
          await removeNodeIfListed(ctx, nodeId);
          nodeId = '';
        } finally {
          stopNodes();
          if (nodeId) await removeNodeIfListed(ctx, nodeId);
        }
      },
    },
    {
      name: 'relay settings: una huella que el nodo no presenta queda como certificado no fiable',
      fn: async (ctx) => {
        const root = fs.mkdtempSync(path.join(TMP, 'relay-root-'));
        let nodeId = '';
        try {
          const node = await startNode('ana', root);
          nodeId = await addNode(ctx, 'ana-untrusted', node.address, randomFingerprint());
          await waitState(ctx, nodeId, 'untrusted', 25000);
          const label = await ctx.page.locator(`#relay-node-${nodeId}`).getByText('Certificado no fiable').count();
          ctx.assert(label > 0, 'la fila debe decir que el certificado no es fiable');
        } finally {
          stopNodes();
          if (nodeId) await removeNodeIfListed(ctx, nodeId);
        }
      },
    },
    {
      name: 'task form: el selector "Ejecutar en" aparece solo con un nodo habilitado',
      fn: async (ctx) => {
        const ws = await registerRepo(ctx, 'relay-sel');
        let nodeId = '';
        try {
          await openCreate(ctx, ws);
          const none = await openRunOn(ctx);
          ctx.assert((await none.count()) === 0, 'sin nodos no debe haber selector "Ejecutar en"');

          nodeId = await addNode(ctx, 'ana-selector', `127.0.0.1:${await freePort()}`, randomFingerprint());
          await openCreate(ctx, ws);
          const select = await openRunOn(ctx);
          ctx.assert((await select.count()) === 1, 'con un nodo habilitado debe aparecer el selector');
          const options = (await select.locator('option').allTextContents()).join('|');
          ctx.assert(options.includes('Este PC') && options.includes('ana-selector'), `opciones inesperadas: ${options}`);

          await removeNodeIfListed(ctx, nodeId);
          nodeId = '';
          await openCreate(ctx, ws);
          ctx.assert((await (await openRunOn(ctx)).count()) === 0, 'sin el nodo el selector desaparece');
        } finally {
          if (nodeId) await removeNodeIfListed(ctx, nodeId);
        }
      },
    },
    {
      name: 'task form: elegir un nodo muestra el aviso de push y, con cambios sin commitear, el de cambios; se refresca con htmx',
      fn: async (ctx) => {
        const ws = await registerRepo(ctx, 'relay-notice');
        let nodeId = '';
        try {
          nodeId = await addNode(ctx, 'ana-notice', `127.0.0.1:${await freePort()}`, randomFingerprint());
          await openCreate(ctx, ws);
          const select = await openRunOn(ctx);
          await select.selectOption({ label: 'ana-notice' });
          await until(async () => (await ctx.page.locator(NOTICE).textContent()).includes(NO_PUSH), 'el aviso de push tras elegir el nodo', 15000);
          ctx.assert(!(await ctx.page.locator(`${NOTICE} .notice-warn`).count()), 'un repositorio limpio no muestra el aviso de cambios');
          await shot(ctx, 'relay-notice-node-clean.png', ctx.page.locator(CREATE));

          dirtyRepo(ws.dir);
          await select.selectOption({ value: '' });
          await until(async () => (await ctx.page.locator(NOTICE).count()) > 0 && !(await ctx.page.locator(NOTICE).textContent()).includes(NO_PUSH), 'el aviso se quita al volver a "Este PC"', 15000);
          await select.selectOption({ label: 'ana-notice' });
          await until(async () => (await ctx.page.locator(NOTICE).textContent()).includes(DIRTY), 'el aviso de cambios sin commitear tras elegir el nodo', 15000);
          ctx.assert((await ctx.page.locator(NOTICE).textContent()).includes(NO_PUSH), 'el aviso de push sigue con el de cambios');
          await shot(ctx, 'relay-notice-node-dirty.png', ctx.page.locator(CREATE));

          await select.selectOption({ value: '' });
          await until(async () => !(await ctx.page.locator(NOTICE).textContent()).trim(), 'el aviso desaparece con "Este PC"', 15000);
        } finally {
          if (nodeId) await removeNodeIfListed(ctx, nodeId);
        }
      },
    },
    {
      name: 'task detail: la etiqueta "Pendiente de sincronizar" aparece y se refresca con morph, sin recargar la página',
      fn: async (ctx) => {
        const ws = await registerRepo(ctx, 'relay-badge');
        const title = `relay pending ${Date.now()}`;
        await openCreate(ctx, ws);
        await fillCreate(ctx, title, 'tarea de relay', false);
        await submitCreate(ctx);
        const taskId = await taskIdByTitle(ctx, title);
        const nodeId = 'node-relay-badge';

        markPendingSync(taskId, nodeId, true);
        await ctx.goto(`/tasks/${taskId}`);
        const badge = ctx.page.locator('[id^="task-status"]').first();
        await until(async () => (await badge.textContent()).includes(PENDING_SYNC), 'la etiqueta de pendiente de sincronizar', 15000);

        const attrs = await badge.evaluate((el) => ({
          swap: el.getAttribute('hx-swap'),
          refresh: el.hasAttribute('data-live-refresh'),
        }));
        ctx.assert(attrs.swap === 'morph:innerHTML', `el badge debe refrescarse con morph, no ${attrs.swap}`);
        ctx.assert(attrs.refresh, 'el badge lleva el marcador de refresco en vivo');

        // Mark the element: a morph keeps it, a plain innerHTML swap would replace it.
        await badge.evaluate((el) => { el.dataset.morphMarker = 'kept'; });
        markPendingSync(taskId, nodeId, false);
        await badge.evaluate((el) => el.dispatchEvent(new CustomEvent('sse:reset', { bubbles: true })));
        await until(async () => !(await badge.textContent()).includes(PENDING_SYNC), 'la etiqueta desaparece tras el refresco', 15000);

        const after = await badge.evaluate((el) => ({ kept: el.dataset.morphMarker === 'kept', swap: el.getAttribute('hx-swap') }));
        ctx.assert(after.kept, 'el refresco debe morfear el elemento, no reemplazarlo');
        ctx.assert(after.swap === 'morph:innerHTML', 'el refresco conserva hx-swap morph');
      },
    },
    {
      name: 'task form: con un nodo elegido el selector de agente solo ofrece los agentes que el nodo puede ejecutar, y vuelve a ofrecerlos todos con "Este PC"',
      fn: async (ctx) => {
        const ws = await registerRepo(ctx, 'relay-agents');
        const root = fs.mkdtempSync(path.join(TMP, 'relay-root-'));
        // The node finds claude and pi only: its PATH is this folder, so gentle-shell is not on it.
        const shims = makeShims(fs.mkdtempSync(path.join(TMP, 'relay-shims-')), ['claude', 'pi']);
        let nodeId = '';
        try {
          const node = await startNode('ana-agents', root, { path: shims });
          nodeId = await addNode(ctx, 'ana-agents', node.address, node.fingerprint);

          await openCreate(ctx, ws);
          const select = await openRunOn(ctx);
          await until(async () => (await agentOptions(ctx)).includes('gentle-shell'), 'Este PC ofrece gentle-shell', 15000);

          await select.selectOption({ label: 'ana-agents' });
          // Wait for the exact list, not for the absence of one entry: the section is morphed in place, and a state in which
          // old and new options are mixed would pass a looser condition.
          let last = [];
          try {
            await until(async () => {
              last = await agentOptions(ctx);
              return JSON.stringify(last) === JSON.stringify(['claude', 'pi']);
            }, 'los agentes del nodo: claude y pi', 15000);
          } catch (err) {
            throw new Error(`${err.message}; el selector ofrece: ${last.join(', ') || '(ninguno)'}`);
          }
          await shot(ctx, 'relay-agents-node.png', ctx.page.locator(CREATE));

          await select.selectOption({ value: '' });
          await until(async () => (await agentOptions(ctx)).includes('gentle-shell'), 'Este PC vuelve a ofrecer gentle-shell', 15000);
        } finally {
          stopNodes();
          if (nodeId) await removeNodeIfListed(ctx, nodeId);
          fs.rmSync(shims, { recursive: true, force: true });
        }
      },
    },
  ],
};

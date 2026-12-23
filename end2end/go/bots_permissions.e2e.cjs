// end2end/go/bots_permissions.e2e.cjs
// Go-mode e2e of the bots' permissions, web search and network exceptions screens (odd/tasks/bots.md, T7c; S10, S12,
// S13). The browser answers the requests, revokes a grant, saves the web search key and adds the network exceptions. A
// bot cannot run yet, so a request is put in the server's database as a bot would leave it (the harness reads the same
// database for its preference resets); everything the user does goes through the screens. Run it alone with
// `end2end/go/run_go.sh bots_permissions`.
const { execFileSync } = require('child_process');

const TAG = Date.now().toString();
const DB_PATH = process.env.IWF_E2E_DB_PATH;
// The bot that asks: the screen names it by its id when no bot has that id, which keeps the suite independent of the bots suite.
const ACTOR = `e2e-bot-${TAG}`;
const TYPED_KEY = `tvly-e2e-${TAG}`;
const PROVIDER = `Local ${TAG}`;

// seedRequest writes one open request, as the guard does when a bot asks for a path outside its directory. It returns the id.
function seedRequest(target) {
  if (!DB_PATH) throw new Error('IWF_E2E_DB_PATH is not set: run this suite with end2end/go/run_go.sh');
  const id = `e2e-req-${TAG}-${Math.random().toString(36).slice(2, 10)}`;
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

// The visible copy of a screen: the dock keeps the tabs that were open, hidden.
const visible = (ctx, selector) => ctx.page.locator(`${selector}:visible`);

// The row of one request on the permissions screen.
const requestRow = (ctx, id) => visible(ctx, `[data-permission-request="${id}"]`);

// Creates the provider the exceptions bot uses (the bots need one to be saved). Its key is typed and never shown again.
async function createProvider(ctx) {
  await ctx.goto('/bots/providers');
  const screen = visible(ctx, '[data-bots-providers]');
  await screen.waitFor({ timeout: 10000 });
  const form = visible(ctx, '[data-provider-editor]');
  await form.locator('input[name="name"]').fill(PROVIDER);
  await form.locator('select[name="kind"]').selectOption('openai');
  await form.locator('select[name="credential"]').selectOption('api_key');
  await form.locator('input[name="base_url"]').fill('http://127.0.0.1:11434/v1');
  await form.locator('input[name="secret"]').fill(`sk-e2e-${TAG}`);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Proveedor guardado.').first().waitFor({ timeout: 10000 });
}

async function openPermissions(ctx) {
  await ctx.goto('/bots/permissions');
  await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
}

module.exports = {
  name: 'bots_permissions',
  tests: [
    {
      name: 'permisos: la pantalla muestra la petición pendiente con sus tres respuestas',
      fn: async (ctx) => {
        const target = `/etc/e2e-${TAG}/first.txt`;
        const id = seedRequest(target);
        await openPermissions(ctx);
        const row = requestRow(ctx, id);
        await row.waitFor({ timeout: 10000 });
        const text = await row.innerText();
        ctx.assert(text.includes(target), `la petición no muestra su destino: ${text}`);
        for (const label of ['Permitir una vez', 'Permitir siempre', 'Denegar']) {
          ctx.assert((await row.getByRole('button', { name: label, exact: true }).count()) === 1, `falta el botón "${label}"`);
        }
      },
    },
    {
      name: 'permisos: una petición que llega con la pantalla abierta aparece sola (sondeo)',
      fn: async (ctx) => {
        await openPermissions(ctx);
        const target = `/etc/e2e-${TAG}/late.txt`;
        const id = seedRequest(target);
        // The screen polls every 3 seconds: the request shows up without a reload.
        await requestRow(ctx, id).waitFor({ timeout: 12000 });
        ctx.assert((await visible(ctx, '[data-bots-permissions]').count()) === 1, 'la pantalla se recargó en vez de sondear');
      },
    },
    {
      name: 'permisos: permitir una vez registra la decisión y la petición pasa a decididas',
      fn: async (ctx) => {
        const target = `/etc/e2e-${TAG}/once.txt`;
        const id = seedRequest(target);
        await openPermissions(ctx);
        const row = requestRow(ctx, id);
        await row.waitFor({ timeout: 10000 });
        await row.getByRole('button', { name: 'Permitir una vez', exact: true }).click();
        await ctx.page.getByText('Decisión registrada.').first().waitFor({ timeout: 10000 });
        ctx.assert((await requestRow(ctx, id).count()) === 0, 'la petición decidida sigue en la lista de pendientes');
        const decided = visible(ctx, '[data-permission-decided]').filter({ hasText: target });
        ctx.assert((await decided.count()) === 1, 'la petición decidida no aparece en decididas');
        ctx.assert((await decided.innerText()).includes('Permitida una vez'), 'la decisión no se muestra');
      },
    },
    {
      name: 'permisos: permitir siempre crea un permiso activo y revocarlo lo quita',
      fn: async (ctx) => {
        const target = `/etc/e2e-${TAG}/always.txt`;
        const id = seedRequest(target);
        await openPermissions(ctx);
        await requestRow(ctx, id).getByRole('button', { name: 'Permitir siempre', exact: true }).click();
        await ctx.page.getByText('Decisión registrada.').first().waitFor({ timeout: 10000 });
        const grant = visible(ctx, '[data-permission-grant]').filter({ hasText: target });
        await grant.waitFor({ timeout: 10000 });
        ctx.assert((await grant.innerText()).includes('Siempre'), 'el permiso no indica que es permanente');

        ctx.setDialog('accept');
        await grant.getByRole('button', { name: 'Revocar', exact: true }).click();
        await ctx.page.getByText('Permiso revocado.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-permission-grant]').filter({ hasText: target }).count()) === 0, 'el permiso revocado sigue activo');
      },
    },
    {
      name: 'permisos: revocar pide confirmación y, si se cancela, el permiso sigue',
      fn: async (ctx) => {
        const target = `/etc/e2e-${TAG}/keep.txt`;
        const id = seedRequest(target);
        await openPermissions(ctx);
        await requestRow(ctx, id).getByRole('button', { name: 'Permitir siempre', exact: true }).click();
        const grant = visible(ctx, '[data-permission-grant]').filter({ hasText: target });
        await grant.waitFor({ timeout: 10000 });

        ctx.setDialog('reject');
        await grant.getByRole('button', { name: 'Revocar', exact: true }).click();
        await ctx.page.waitForTimeout(500);
        ctx.setDialog('accept');
        ctx.assert((await visible(ctx, '[data-permission-grant]').filter({ hasText: target }).count()) === 1, 'se revocó sin confirmar');
      },
    },
    {
      name: 'búsqueda web: la clave no vuelve a aparecer y cambiar la dirección con la clave guardada se rechaza',
      fn: async (ctx) => {
        await ctx.goto('/bots/web');
        const form = visible(ctx, '[data-web-form]');
        await form.waitFor({ timeout: 10000 });
        await form.locator('select[name="provider"]').selectOption('tavily');
        await form.locator('input[name="base_url"]').fill('https://api.tavily.example/v1');
        await form.locator('input[name="api_key"]').fill(TYPED_KEY);
        await form.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Búsqueda web guardada.').first().waitFor({ timeout: 10000 });
        ctx.assert(!(await ctx.page.content()).includes(TYPED_KEY), 'la clave escrita se muestra en la pantalla');
        ctx.assert((await visible(ctx, '[data-bots-web]').innerText()).includes('Hay una clave guardada'), 'no indica que hay una clave');

        // The same provider, another address, and no key typed: the stored key must not follow to the other host.
        const again = visible(ctx, '[data-web-form]');
        await again.locator('input[name="base_url"]').fill('https://attacker.example/v1');
        await again.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('the stored key would be sent to another endpoint').first().waitFor({ timeout: 10000 });
        const kept = visible(ctx, '[data-web-form]');
        ctx.assert((await kept.locator('input[name="base_url"]').inputValue()) === 'https://attacker.example/v1', 'la dirección escrita no se conserva');
        ctx.assert(!(await ctx.page.content()).includes(TYPED_KEY), 'la clave se muestra tras el rechazo');
      },
    },
    {
      name: 'excepciones: el propio equipo se rechaza y una dirección de la red local se guarda',
      fn: async (ctx) => {
        // A bot of its own, created through the bot list, so the exception belongs to it.
        const botName = `Exceptions ${TAG}`;
        await createProvider(ctx);
        await ctx.goto('/bots');
        await visible(ctx, '[data-bots-list]').waitFor({ timeout: 10000 });
        await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).click();
        const editor = visible(ctx, '[data-bot-editor]');
        await editor.locator('input[name="name"]').fill(botName);
        await editor.locator('textarea[name="system_prompt"]').fill('Sin excepciones.');
        await editor.locator('select[name="chat_provider"]').selectOption({ label: PROVIDER });
        await editor.locator('input[name="chat_model"]').fill('llama3');
        await editor.locator('select[name="effort"]').selectOption('high');
        await editor.locator('input[name="workdir"]').fill(`/tmp/exc-${TAG}`);
        await editor.locator('input[name="toolsets"][value="memory"]').check();
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Bot creado.').first().waitFor({ timeout: 10000 });
        await visible(ctx, '[data-bot]').filter({ hasText: botName }).getByRole('link', { name: botName, exact: true }).click();
        const detail = visible(ctx, '[data-bot-detail]');
        await detail.waitFor({ timeout: 10000 });

        const form = visible(ctx, '[data-bot-exception-form]');
        await form.locator('input[name="host"]').fill('localhost');
        await form.locator('input[name="port"]').fill('8080');
        await form.getByRole('button', { name: 'Añadir excepción', exact: true }).click();
        await ctx.page.getByText('invalid fetch exception').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-bot-exception]').count()) === 0, 'la excepción al propio equipo se guardó');

        const retry = visible(ctx, '[data-bot-exception-form]');
        await retry.locator('input[name="host"]').fill('192.168.50.10');
        await retry.locator('input[name="port"]').fill('8080');
        await retry.getByRole('button', { name: 'Añadir excepción', exact: true }).click();
        await ctx.page.getByText('Excepción añadida.').first().waitFor({ timeout: 10000 });
        const row = visible(ctx, '[data-bot-exception]').filter({ hasText: '192.168.50.10:8080' });
        ctx.assert((await row.count()) === 1, 'la excepción de la red local no aparece en la página del bot');

        await row.getByRole('button', { name: 'Eliminar', exact: true }).click();
        await ctx.page.getByText('Excepción eliminada.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-bot-exception]').filter({ hasText: '192.168.50.10' }).count()) === 0, 'la excepción no se eliminó');
      },
    },
    {
      name: 'permisos: al decidir una petición, el foco no pasa a la fila de otra petición',
      fn: async (ctx) => {
        // Two open requests, the first one focused. The first is decided by a direct POST (as another tab would), so the poll
        // removes its row. Focus must not move into the second request's row: each row keeps its own elements.
        const first = seedRequest(`/etc/e2e-${TAG}/focus-a.txt`);
        const second = seedRequest(`/etc/e2e-${TAG}/focus-b.txt`);
        await openPermissions(ctx);
        const rowFirst = requestRow(ctx, first);
        const rowSecond = requestRow(ctx, second);
        await rowFirst.waitFor({ timeout: 10000 });
        await rowSecond.waitFor({ timeout: 10000 });

        const allowAlways = rowFirst.getByRole('button', { name: 'Permitir siempre', exact: true });
        await allowAlways.focus();
        ctx.assert(await allowAlways.evaluate((el) => el === document.activeElement), 'el botón no tiene el foco antes de decidir');

        await ctx.page.evaluate(async (id) => {
          const response = await fetch(`/bots/permissions/requests/${id}/decision`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
            body: new URLSearchParams({ decision: 'allow_always' }),
            credentials: 'same-origin',
          });
          if (!response.ok) throw new Error(`decision refused: ${response.status}`);
        }, first);

        // The poll (every 3 seconds) removes the decided row.
        await rowFirst.waitFor({ state: 'hidden', timeout: 12000 });
        ctx.assert((await requestRow(ctx, second).count()) === 1, 'la otra petición desapareció con la decisión');
        const focusInSecond = await ctx.page.evaluate((id) => {
          const active = document.activeElement;
          return !!(active && active.closest(`[data-permission-request="${id}"]`));
        }, second);
        ctx.assert(!focusInSecond, 'el foco pasó a la petición de otra fila: Enter respondería a una petición que no se eligió');
      },
    },
  ],
};

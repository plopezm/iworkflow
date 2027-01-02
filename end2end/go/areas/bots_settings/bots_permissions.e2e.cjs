// end2end/go/areas/bots_settings/bots_permissions.e2e.cjs
// Go-mode e2e of the bots' permissions, web search and network exceptions screens (odd/tasks/bots.md, T7c; S10, S12,
// S13). The browser answers the requests, revokes a grant, saves the web search key and adds the network exceptions. A
// bot cannot run yet, so a request is put in the server's database as a bot would leave it (the harness reads the same
// database for its preference resets); everything the user does goes through the screens. Run it alone with
// `end2end/go/run_go.sh bots_permissions`.
const { execFileSync } = require('child_process');
const os = require('os');
const { chooseModel, MODEL_URL } = require('../../_bots_helpers.cjs');

const TAG = Date.now().toString();
const DB_PATH = process.env.IWF_E2E_DB_PATH;
// The bot that asks: the screen names it by its id when no bot has that id, which keeps the suite independent of the bots suite.
const ACTOR = `e2e-bot-${TAG}`;
const TYPED_KEY = `tvly-e2e-${TAG}`;
const PROVIDER = `Local ${TAG}`;

// lanAddressNotOwned returns the first candidate that this machine does not own. The server refuses the machine's own addresses for an
// exception ("the machine itself", netguard), so a fixed LAN address the machine happens to own would make the test refuse the very
// case it checks: the machine that runs the suite decides which candidate is free.
function lanAddressNotOwned(candidates) {
  const owned = new Set(Object.values(os.networkInterfaces()).flat().map((entry) => entry.address));
  const free = candidates.find((candidate) => !owned.has(candidate));
  if (!free) throw new Error(`the machine owns every candidate address: ${candidates.join(', ')}`);
  return free;
}
const LAN_HOST = lanAddressNotOwned(['192.168.50.10', '192.168.50.11', '192.168.50.13', '192.168.51.10']);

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
  await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
  const form = visible(ctx, '[data-provider-editor]');
  await form.locator('input[name="name"]').fill(PROVIDER);
  await form.locator('select[name="kind"]').selectOption('openai');
  await form.locator('select[name="credential"]').selectOption('api_key');
  // The fake model of end2end/fake_model.cjs: the bot form lists its models from this address.
  await form.locator('input[name="base_url"]').fill(MODEL_URL);
  await form.locator('input[name="secret"]').fill(`sk-e2e-${TAG}`);
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await ctx.page.getByText('Proveedor guardado.').first().waitFor({ timeout: 10000 });
}

async function openPermissions(ctx) {
  await ctx.goto('/bots/permissions');
  await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
  await settle();
}

const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// The click guard holds answers for 500 ms after the list changes.
const settle = () => delay(700);

// deniedRow is the decided row of one request, shown after its answer.
const deniedRow = (ctx, target) => visible(ctx, '[data-permission-decided]').filter({ hasText: target });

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
        await settle();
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
        await settle();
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
        await visible(ctx, '[data-bots-list]').getByRole('button', { name: 'Nuevo bot', exact: true }).first().click();
        const editor = visible(ctx, '[data-bot-editor]');
        await editor.locator('input[name="name"]').fill(botName);
        await editor.locator('textarea[name="system_prompt"]').fill('Sin excepciones.');
        // htmx binds the swapped editor when its swap settles; a provider picked before that asks for no models (see fillBotEditor).
        await ctx.page.waitForFunction(() => !document.querySelector('.htmx-settling, .htmx-swapping, .htmx-request'), null, { timeout: 10000 });
        await editor.locator('select[name="chat_provider"]').selectOption({ label: PROVIDER });
        await chooseModel(editor, 'chat_model', 'llama3');
        await editor.locator('select[name="effort"]').selectOption('high');
        await editor.locator('input[name="workdir"]').fill(`/tmp/exc-${TAG}`);
        await editor.locator('input[name="toolsets"][value="memory"]').check();
        await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Bot creado.').first().waitFor({ timeout: 10000 });
        await visible(ctx, '[data-bot]').filter({ hasText: botName }).getByRole('link', { name: botName, exact: true }).click();
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
        const detail = visible(ctx, '[data-bot-detail]');
        await detail.waitFor({ timeout: 10000 });

        const form = visible(ctx, '[data-bot-exception-form]');
        await form.locator('input[name="host"]').fill('localhost');
        await form.locator('input[name="port"]').fill('8080');
        await form.getByRole('button', { name: 'Añadir excepción', exact: true }).click();
        await ctx.page.getByText('invalid fetch exception').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-bot-exception]').count()) === 0, 'la excepción al propio equipo se guardó');

        const retry = visible(ctx, '[data-bot-exception-form]');
        await retry.locator('input[name="host"]').fill(LAN_HOST);
        await retry.locator('input[name="port"]').fill('8080');
        await retry.getByRole('button', { name: 'Añadir excepción', exact: true }).click();
        await ctx.page.getByText('Excepción añadida.').first().waitFor({ timeout: 10000 });
        const row = visible(ctx, '[data-bot-exception]').filter({ hasText: `${LAN_HOST}:8080` });
        ctx.assert((await row.count()) === 1, 'la excepción de la red local no aparece en la página del bot');

        await row.getByRole('button', { name: 'Eliminar', exact: true }).click();
        await ctx.page.getByText('Excepción eliminada.').first().waitFor({ timeout: 10000 });
        ctx.assert((await visible(ctx, '[data-bot-exception]').filter({ hasText: LAN_HOST }).count()) === 0, 'la excepción no se eliminó');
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
    {
      name: 'permisos: dos negaciones seguidas con el sondeo retenido 2,5 s se envían y registran las dos',
      fn: async (ctx) => {
        // Two open requests. The poll of the screen is held for 2.5 seconds, so both answers queue behind it. A queue that
        // keeps only the last waiting answer would send the second and lose the first, leaving its row on the screen.
        const targetA = `/etc/e2e-${TAG}/held-a.txt`;
        const targetB = `/etc/e2e-${TAG}/held-b.txt`;
        const first = seedRequest(targetA);
        const second = seedRequest(targetB);
        await openPermissions(ctx);
        const rowA = requestRow(ctx, first);
        const rowB = requestRow(ctx, second);
        await rowA.waitFor({ timeout: 10000 });
        await rowB.waitFor({ timeout: 10000 });

        let pollHeld;
        const held = new Promise((resolve) => { pollHeld = resolve; });
        await ctx.page.route('**/bots/permissions/panel', async (route) => {
          pollHeld();
          await delay(2500);
          await route.continue().catch(() => {});
        });
        try {
          await held;
          // B is answered first: when the held poll releases, the card below A is removed and A does not move under the cursor.
          await rowB.getByRole('button', { name: 'Denegar', exact: true }).click();
          await rowA.getByRole('button', { name: 'Denegar', exact: true }).click();
          await rowA.waitFor({ state: 'hidden', timeout: 15000 })
          await rowB.waitFor({ state: 'hidden', timeout: 15000 })
        } finally {
          await ctx.page.unroute('**/bots/permissions/panel');
        }
        ctx.assert((await deniedRow(ctx, targetA).count()) === 1, 'la primera negación no se registró');
        ctx.assert((await deniedRow(ctx, targetB).count()) === 1, 'la segunda negación no se registró');
        ctx.assert((await deniedRow(ctx, targetA).innerText()).includes('Denegada'), 'la primera petición no figura como denegada');
      },
    },
    {
      name: 'permisos: tres negaciones seguidas con envíos lentos se registran las tres',
      fn: async (ctx) => {
        const targets = ['slow-a', 'slow-b', 'slow-c'].map((name) => `/etc/e2e-${TAG}/${name}.txt`);
        const ids = targets.map((target) => seedRequest(target));
        await openPermissions(ctx);
        const rows = ids.map((id) => requestRow(ctx, id));
        for (const row of rows) await row.waitFor({ timeout: 10000 });

        // Each answer takes a second to reach the server. The three denials are clicked before the first one is answered.
        await ctx.page.route('**/bots/permissions/requests/*/decision', async (route) => {
          await delay(1000);
          await route.continue().catch(() => {});
        });
        try {
          for (const row of rows) await row.getByRole('button', { name: 'Denegar', exact: true }).click();
          for (const row of rows) await row.waitFor({ state: 'hidden', timeout: 20000 });
        } finally {
          await ctx.page.unroute('**/bots/permissions/requests/*/decision');
        }
        for (const target of targets) {
          ctx.assert((await deniedRow(ctx, target).count()) === 1, `la negación de ${target} no se registró`);
        }
      },
    },
    {
      name: 'permisos: un doble clic con la pestaña oculta no pierde ninguna de las tres respuestas',
      fn: async (ctx) => {
        const targets = ['dbl-a', 'dbl-b', 'dbl-c'].map((name) => `/etc/e2e-${TAG}/${name}.txt`);
        const ids = targets.map((target) => seedRequest(target));
        await openPermissions(ctx);
        const rows = ids.map((id) => requestRow(ctx, id));
        for (const row of rows) await row.waitFor({ timeout: 10000 });

        // The tab is hidden: the poll stops, so only the answers change the screen. Each decision takes 1.5 seconds to reach
        // the server. The first request is double-clicked; the other two are clicked once while the first is in flight.
        await ctx.page.evaluate(() => Object.defineProperty(document, 'hidden', { configurable: true, get: () => true }));
        await ctx.page.route('**/bots/permissions/requests/*/decision', async (route) => {
          await delay(1500);
          await route.continue().catch(() => {});
        });
        try {
          await rows[0].getByRole('button', { name: 'Denegar', exact: true }).dblclick();
          await rows[1].getByRole('button', { name: 'Denegar', exact: true }).click();
          await rows[2].getByRole('button', { name: 'Denegar', exact: true }).click();
          for (const row of rows) await row.waitFor({ state: 'hidden', timeout: 20000 });
        } finally {
          await ctx.page.unroute('**/bots/permissions/requests/*/decision');
          await ctx.page.evaluate(() => delete document.hidden);
        }
        for (const target of targets) {
          ctx.assert((await deniedRow(ctx, target).count()) === 1, `la negación de ${target} no se registró`);
        }
      },
    },
    {
      name: 'permisos: una respuesta del sondeo que llega tarde no vuelve a mostrar una petición ya decidida',
      fn: async (ctx) => {
        // The first poll is answered by the server now, while the request is still open, and the answer is held. The user
        // decides the request meanwhile. The held answer is released after the decision: it must not bring the card back.
        const target = `/etc/e2e-${TAG}/stale-poll.txt`;
        const id = seedRequest(target);
        await openPermissions(ctx);
        const row = requestRow(ctx, id);
        await row.waitFor({ timeout: 10000 });

        let polls = 0;
        let heldRoute = null;
        let heldResponse = null;
        let captured;
        const firstPoll = new Promise((resolve) => { captured = resolve; });
        await ctx.page.route('**/bots/permissions/panel', async (route) => {
          polls += 1;
          if (polls === 1) {
            heldResponse = await route.fetch();
            heldRoute = route;
            captured();
            return;
          }
          await route.continue().catch(() => {});
        });
        try {
          await firstPoll;
          await row.getByRole('button', { name: 'Permitir una vez', exact: true }).click();
          await ctx.page.getByText('Decisión registrada.').first().waitFor({ timeout: 10000 });
          await requestRow(ctx, id).waitFor({ state: 'hidden', timeout: 10000 });

          // The old answer arrives late. It still shows the card as open.
          await heldRoute.fulfill({ response: heldResponse }).catch(() => {});
          await delay(1000);
          ctx.assert((await requestRow(ctx, id).count()) === 0, 'la respuesta retrasada del sondeo volvió a mostrar la petición decidida');
          ctx.assert((await visible(ctx, '[data-permission-decided]').filter({ hasText: target }).count()) === 1, 'la petición decidida no figura en decididas');
        } finally {
          await ctx.page.unroute('**/bots/permissions/panel');
        }
      },
    },
    {
      name: 'permisos: dos respuestas que llegan en orden inverso no vuelven a mostrar peticiones decididas',
      fn: async (ctx) => {
        // Two requests. The server decides the first one now, but its answer is held until the second one has been answered.
        // The held answer reaches the page last, and it still shows the second request as open.
        const targetA = `/etc/e2e-${TAG}/reverse-a.txt`;
        const targetB = `/etc/e2e-${TAG}/reverse-b.txt`;
        const first = seedRequest(targetA);
        const second = seedRequest(targetB);
        await openPermissions(ctx);
        const rowA = requestRow(ctx, first);
        const rowB = requestRow(ctx, second);
        await rowA.waitFor({ timeout: 10000 });
        await rowB.waitFor({ timeout: 10000 });

        let heldRoute = null;
        let heldResponse = null;
        let captured;
        const firstAnswer = new Promise((resolve) => { captured = resolve; });
        await ctx.page.route(`**/bots/permissions/requests/${first}/decision`, async (route) => {
          heldResponse = await route.fetch();
          heldRoute = route;
          captured();
        });
        try {
          await rowA.getByRole('button', { name: 'Denegar', exact: true }).click();
          await firstAnswer;
          await rowB.getByRole('button', { name: 'Denegar', exact: true }).click();
          await rowB.waitFor({ state: 'hidden', timeout: 10000 });
          await heldRoute.fulfill({ response: heldResponse }).catch(() => {});
          await rowA.waitFor({ state: 'hidden', timeout: 10000 });
          await delay(1000);
          ctx.assert((await requestRow(ctx, second).count()) === 0, 'la respuesta que llegó tarde volvió a mostrar la segunda petición como abierta');
          ctx.assert((await deniedRow(ctx, targetA).count()) === 1, 'la primera negación no se registró');
          ctx.assert((await deniedRow(ctx, targetB).count()) === 1, 'la segunda negación no se registró');
        } finally {
          await ctx.page.unroute(`**/bots/permissions/requests/${first}/decision`);
        }
      },
    },
    {
      name: 'permisos: una respuesta cuyo botón ya salió del DOM muestra su aviso con la pestaña oculta',
      fn: async (ctx) => {
        // The answer is held until the poll has removed its card, so its button has left the DOM when the answer arrives. The
        // page is hidden from then on, so the poll is stopped: the notice must still come out of the answer.
        const target = `/etc/e2e-${TAG}/detached.txt`;
        const id = seedRequest(target);
        await openPermissions(ctx);
        const row = requestRow(ctx, id);
        await row.waitFor({ timeout: 10000 });

        let heldRoute = null;
        let heldResponse = null;
        let captured;
        const answered = new Promise((resolve) => { captured = resolve; });
        await ctx.page.route(`**/bots/permissions/requests/${id}/decision`, async (route) => {
          heldResponse = await route.fetch();
          heldRoute = route;
          captured();
        });
        try {
          await row.getByRole('button', { name: 'Permitir una vez', exact: true }).click();
          await answered;
          // The poll shows the server state, where the request is decided: its card leaves the open list.
          await requestRow(ctx, id).waitFor({ state: 'hidden', timeout: 10000 });
          await ctx.page.evaluate(() => Object.defineProperty(document, 'hidden', { configurable: true, get: () => true }));
          await heldRoute.fulfill({ response: heldResponse });
          await ctx.page.getByText('Decisión registrada.').first().waitFor({ timeout: 10000 });
          ctx.assert((await visible(ctx, '[data-permission-decided]').filter({ hasText: target }).count()) === 1, 'la petición decidida no figura en decididas');
        } finally {
          await ctx.page.unroute(`**/bots/permissions/requests/${id}/decision`);
          await ctx.page.evaluate(() => delete document.hidden);
        }
      },
    },
    {
      name: 'permisos: un clic justo cuando llega otra petición a ese sitio no la responde',
      fn: async (ctx) => {
        const a = seedRequest(`/etc/e2e-${TAG}/swap-a.txt`);
        await openPermissions(ctx);
        const button = requestRow(ctx, a).getByRole('button', { name: 'Permitir siempre', exact: true });
        await button.scrollIntoViewIfNeeded();
        const box = await button.boundingBox();
        // A is answered elsewhere and B arrives in the same poll.
        const b = seedRequest(`/etc/e2e-${TAG}/swap-b.txt`);
        await ctx.page.evaluate(async (id) => {
          await fetch(`/bots/permissions/requests/${id}/decision`, { method: 'POST', body: new URLSearchParams({ decision: 'deny' }) });
        }, a);
        // The page reports when B is in view (a hidden copy of the screen does not count), from a MutationObserver. Waiting on the locator from Node reported B about 500 ms after
        // it landed (measured in the browser), which is the hold window itself, so the click fell outside it and was passed.
        await ctx.page.evaluate((id) => new Promise((resolve, reject) => {
          const landed = () => [...document.querySelectorAll(`[data-permission-request="${id}"]`)].some((card) => card.checkVisibility());
          if (landed()) return resolve();
          const observer = new MutationObserver(() => {
            if (!landed()) return;
            clearTimeout(timer);
            observer.disconnect();
            resolve();
          });
          const timer = setTimeout(() => { observer.disconnect(); reject(new Error('la petición no llegó')); }, 12000);
          // Attributes too: a morph may reuse a card node, or only show a copy.
          observer.observe(document.body, { childList: true, subtree: true, attributes: true });
        }), b);
        await delay(60);
        await ctx.page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
        await delay(1500);
        ctx.assert((await requestRow(ctx, b).count()) === 1, 'se respondió una petición que acababa de llegar bajo el cursor');
      },
    },
    {
      name: 'permisos: un doble clic en "Permitir siempre" no responde la petición que sube a su sitio (B1)',
      fn: async (ctx) => {
        // Three open requests. Z is denied first, so A moves to the top. The two clicks land at A's place, 150 ms apart: the
        // first answers A, then A leaves the list and B moves under the cursor. The second click must not answer B.
        // The targets are unique to this test: another test's decided row of the same name would match the filter below.
        const z = seedRequest(`/etc/e2e-${TAG}/b1-z.txt`);
        const a = seedRequest(`/etc/e2e-${TAG}/b1-a.txt`);
        const targetB = `/etc/e2e-${TAG}/b1-b.txt`;
        const b = seedRequest(targetB);
        await openPermissions(ctx);
        for (const id of [z, a, b]) await requestRow(ctx, id).waitFor({ timeout: 10000 });

        await requestRow(ctx, z).getByRole('button', { name: 'Denegar', exact: true }).click();
        await ctx.page.getByText('Decisión registrada.').first().waitFor({ timeout: 10000 });
        await requestRow(ctx, z).waitFor({ state: 'hidden', timeout: 10000 });
        // The list has just changed: the deliberate first click comes once it has settled.
        await delay(700);

        const button = requestRow(ctx, a).getByRole('button', { name: 'Permitir siempre', exact: true });
        // The list of the browser suite holds requests of the other tests too: the card may be below the fold.
        await button.scrollIntoViewIfNeeded();
        const box = await button.boundingBox();
        ctx.assert(box !== null, 'el botón de la primera petición no tiene posición');
        const x = box.x + box.width / 2;
        const y = box.y + box.height / 2;
        await ctx.page.mouse.click(x, y);
        await delay(150);
        await ctx.page.mouse.click(x, y);

        await requestRow(ctx, a).waitFor({ state: 'hidden', timeout: 10000 });
        await delay(1000);
        ctx.assert((await requestRow(ctx, b).count()) === 1, 'la segunda petición desapareció: el doble clic respondió la que subió a su sitio');
        ctx.assert((await visible(ctx, '[data-permission-decided]').filter({ hasText: targetB }).count()) === 0, 'la segunda petición figura como decidida sin que el usuario la eligiera');

        // A deliberate click later on still works.
        await requestRow(ctx, b).getByRole('button', { name: 'Denegar', exact: true }).click();
        await deniedRow(ctx, targetB).waitFor({ timeout: 10000 });
      },
    },
    {
      name: 'permisos: un doble clic con un sondeo retenido no vuelve a mostrar la petición respondida ni responde la siguiente',
      fn: async (ctx) => {
        // The screen's next poll is held after it was read: it still shows A and B open. A is double-clicked meanwhile. The
        // held answer then reaches the page: it must not bring A back, and B must stay pending.
        const targetA = `/etc/e2e-${TAG}/stale-a.txt`;
        const targetB = `/etc/e2e-${TAG}/stale-b.txt`;
        const a = seedRequest(targetA);
        const b = seedRequest(targetB);
        await openPermissions(ctx);
        await requestRow(ctx, a).waitFor({ timeout: 10000 });
        await requestRow(ctx, b).waitFor({ timeout: 10000 });
        await delay(700);

        let held = null;
        let captured;
        const firstPoll = new Promise((resolve) => { captured = resolve; });
        await ctx.page.route('**/bots/permissions/panel', async (route) => {
          if (held === null) {
            held = { route, response: await route.fetch() };
            captured();
            return;
          }
          await route.continue().catch(() => {});
        });
        try {
          await firstPoll;
          const answerOnce = requestRow(ctx, a).getByRole('button', { name: 'Permitir una vez', exact: true });
          await answerOnce.scrollIntoViewIfNeeded();
          const box = await answerOnce.boundingBox();
          ctx.assert(box !== null, 'el botón de la primera petición no tiene posición');
          const x = box.x + box.width / 2;
          const y = box.y + box.height / 2;
          await ctx.page.mouse.click(x, y);
          await delay(150);
          await ctx.page.mouse.click(x, y);
          await requestRow(ctx, a).waitFor({ state: 'hidden', timeout: 10000 })

          await held.route.fulfill({ response: held.response }).catch(() => {});
          await delay(1000);
          ctx.assert((await requestRow(ctx, a).count()) === 0, 'la petición respondida volvió a mostrarse como abierta');
          ctx.assert((await requestRow(ctx, b).count()) === 1, 'la segunda petición se perdió con el sondeo retenido');
          ctx.assert((await visible(ctx, '[data-permission-decided]').filter({ hasText: targetB }).count()) === 0, 'la segunda petición figura como decidida sin elegirla');
        } finally {
          await ctx.page.unroute('**/bots/permissions/panel');
        }
      },
    },
  ],
};

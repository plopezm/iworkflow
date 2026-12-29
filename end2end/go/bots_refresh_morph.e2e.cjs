// end2end/go/bots_refresh_morph.e2e.cjs
// Go-mode e2e of the bots' refreshes (odd/tasks/bots.md, T10 and T11; S10, S14, S16): the list is empty after its last bot
// is deleted; a memory or skill saved on a page without its change history open does not log an out-of-band error, and
// the same save refreshes the history when it is open; a stored token provider that is switched to Claude Code is refused
// until its credential changes; and the permission screen shows what a one-time answer for an HTTP request covers. Every
// step checks that the page is not reloaded (see _bots_helpers.cjs). Run it alone with
// `end2end/go/run_go.sh bots_refresh_morph`.
const crypto = require('crypto');
const { execFileSync } = require('child_process');
const helpers = require('./_bots_helpers.cjs');

const { visible, delay, markDocument, checkStep, createProvider, createBot, openBot, openBotTab, openBotList, botLink } = helpers;

const TAG = Date.now().toString();
const DB_PATH = process.env.IWF_E2E_DB_PATH;
const PROVIDER = `Proveedor refresco ${TAG}`;
const TOKEN_PROVIDER = `Proveedor token ${TAG}`;
const BOT_LAST = `Bot refresco último ${TAG}`;
const BOT = `Bot refresco ${TAG}`;
const ACTOR = `e2e-refresh-${TAG}`;
const WORKDIR = `/tmp/bots-refresh-e2e-${TAG}`;
const HTTP_BODY = `{"item":"refresco-${TAG}"}`;
const HTTP_URL = 'https://api.example.com/items';

// The message htmx logs when an out-of-band element has no target on the page.
const OOB_ERROR = 'oobErrorNoTarget';

// seedHTTPRequest writes one open http_request permission, the request a bot leaves when a data-changing request needs the
// user's answer: its target is the method and the URL, then the detail a one-time answer covers (see guard.HTTPRequestTarget).
// It returns the id.
function seedHTTPRequest() {
  if (!DB_PATH) throw new Error('IWF_E2E_DB_PATH is not set: run this suite with end2end/go/run_go.sh');
  const id = `e2e-http-${TAG}-${Math.random().toString(36).slice(2, 10)}`;
  const digest = crypto.createHash('sha256').update(HTTP_BODY).digest('hex');
  const target = `POST ${HTTP_URL}\naccept="application/json" content-type="application/json" body=${Buffer.byteLength(HTTP_BODY)} bytes sha256=${digest}`;
  const script = [
    'import sqlite3, sys, time',
    'db = sqlite3.connect(sys.argv[1], timeout=10)',
    "db.execute(\"INSERT INTO bot_permission_requests (id, actor, action, target, decision, decided_by, created_at, decided_at)"
      + " VALUES (?, ?, 'http_request', ?, '', '', ?, 0)\", (sys.argv[2], sys.argv[3], sys.argv[4], time.time_ns()))",
    'db.commit()',
  ].join('\n');
  execFileSync('python3', ['-I', '-c', script, DB_PATH, id, ACTOR, target], { stdio: 'pipe' });
  return { id, digest };
}

// withConsole collects the console messages of the page while step runs.
async function withConsole(ctx, step) {
  const messages = [];
  const listener = (message) => messages.push(message.text());
  ctx.page.on('console', listener);
  try {
    await step();
  } finally {
    ctx.page.off('console', listener);
  }
  return messages;
}

// clickTab clicks the dock tab with the name. A dock tab's text is its symbols and its title on separate lines, so the title
// alone is compared; when no tab has it, the error says which tabs are there.
async function clickTab(ctx, name) {
  const tabs = ctx.page.getByRole('tab');
  const count = await tabs.count();
  const titles = [];
  for (let i = 0; i < count; i++) {
    const title = (await tabs.nth(i).innerText()).split('\n').map((line) => line.trim()).filter((line) => line && line !== '✦' && line !== '×').join(' ');
    titles.push(title);
    if (title === name) {
      await tabs.nth(i).click();
      return;
    }
  }
  throw new Error(`no hay pestaña "${name}"; hay: ${JSON.stringify(titles)}`);
}

// deleteBotFromItsPage opens the bot from the list, deletes it from its page and waits for the notice.
async function deleteBotFromItsPage(ctx, name) {
  await openBot(ctx, name);
  // The dock can keep the pages of other bots visible, so the page of this bot is the one that is looked at.
  await visible(ctx, '[data-bot-detail]').filter({ hasText: name }).getByRole('button', { name: 'Eliminar', exact: true }).last().click();
  await ctx.page.getByText('Bot eliminado.').first().waitFor({ timeout: 10000 });
}

module.exports = {
  name: 'bots_refresh_morph',
  tests: [
    {
      name: 'lista: borrar el último bot muestra que no hay bots, sin recargar la página',
      fn: async (ctx) => {
        await createProvider(ctx, { name: PROVIDER });
        await createBot(ctx, { name: BOT_LAST, provider: PROVIDER, workdir: WORKDIR });
        // The suite shares one database, and a bot with a chat or a run in progress cannot be deleted (left by other
        // modules). The other bots are removed where they can be, so the list can end with this bot alone. When some
        // stay, the step still checks that the deleted bot is gone and that the list does not say it is empty.
        await openBotList(ctx);
        const tried = new Set();
        for (let attempt = 0; attempt < 200; attempt++) {
          const names = await visible(ctx, '[data-bots-list] [data-bot]').evaluateAll((rows) => rows.map((row) => row.querySelector('a')?.textContent.trim() || ''));
          const other = names.find((name) => name !== BOT_LAST && !tried.has(name));
          if (!other) break;
          tried.add(other);
          await deleteBotFromItsPage(ctx, other).catch(() => {});
          await openBotList(ctx);
        }

        await openBotList(ctx);
        await markDocument(ctx);
        // The page is opened from the list without a load: a load would be a reload of the step being checked.
        await botLink(ctx, BOT_LAST).click();
        await visible(ctx, '[data-bot-tabs]').getByRole('button', { name: 'Ajustes', exact: true }).click();
        await visible(ctx, '[data-bot-detail]').filter({ hasText: BOT_LAST }).getByRole('button', { name: 'Eliminar', exact: true }).last().click();
        await ctx.page.getByText('Bot eliminado.').first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'borrar el último bot');
        // The list is refreshed out of band by the delete: its dock tab shows what the refresh left.
        await clickTab(ctx, 'Bots');
        await visible(ctx, '[data-bots-rows]').waitFor({ timeout: 10000 });
        const rows = await visible(ctx, '[data-bots-list] [data-bot]').evaluateAll((items) => items.map((item) => item.querySelector('a')?.textContent.trim() || ''));
        ctx.assert(!rows.includes(BOT_LAST), 'la lista sigue mostrando el bot borrado');
        const says = (await visible(ctx, '[data-bots-rows]').innerText()).includes('Aún no hay bots');
        if (rows.length === 0) {
          ctx.assert(says, 'la lista vacía no dice que no hay bots');
        } else {
          ctx.assert(!says, `la lista dice que no hay bots y aún muestra ${rows.length}`);
        }
        await checkStep(ctx, 'la lista tras borrar');
      },
    },
    {
      name: 'memoria sin el historial abierto: guardar no registra un error de OOB y la página no se recarga',
      fn: async (ctx) => {
        // The list is empty now: the bot of these tests is created here.
        await createBot(ctx, { name: BOT, provider: PROVIDER, workdir: WORKDIR });
        await openBot(ctx, BOT);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await markDocument(ctx);
        const messages = await withConsole(ctx, async () => {
          await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
          await visible(ctx, '[data-memory-editor]').locator('textarea[name="content"]').fill(`Recuerdo sin historial ${TAG}.`);
          await visible(ctx, '[data-memory-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
          await ctx.page.getByText('Recuerdo guardado.').first().waitFor({ timeout: 10000 });
        });
        await checkStep(ctx, 'guardar un recuerdo sin historial');
        ctx.assert(!messages.some((text) => text.includes(OOB_ERROR)), `la consola registra ${OOB_ERROR}: ${messages.join(' | ')}`);
      },
    },
    {
      name: 'skills sin el historial abierto: guardar no registra un error de OOB y la página no se recarga',
      fn: async (ctx) => {
        await openBotList(ctx);
        await openBot(ctx, BOT);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-skills]');
        await markDocument(ctx);
        const messages = await withConsole(ctx, async () => {
          await visible(ctx, '[data-bot-skills]').getByRole('button', { name: 'Nueva skill', exact: true }).click();
          const editor = visible(ctx, '[data-skill-editor]');
          await editor.locator('input[name="name"]').fill(`refresco-${TAG}`);
          await editor.locator('input[name="description"]').fill('Skill de la prueba de refresco');
          await editor.locator('textarea[name="instructions"]').fill('Instrucciones de la prueba.');
          await editor.getByRole('button', { name: 'Guardar', exact: true }).click();
          await ctx.page.getByText('Skill guardada.').first().waitFor({ timeout: 10000 });
        });
        await checkStep(ctx, 'guardar una skill sin historial');
        ctx.assert(!messages.some((text) => text.includes(OOB_ERROR)), `la consola registra ${OOB_ERROR}: ${messages.join(' | ')}`);
      },
    },
    {
      name: 'historial: guardar un recuerdo en Conocimiento lo muestra en el historial al volver, sin recargar la página',
      fn: async (ctx) => {
        // The memory and the history are panels of the bot's page (S5): the memory is saved on its tab, and the history it
        // returns to shows the change, without a reload of the page.
        await openBotList(ctx);
        await openBot(ctx, BOT);
        await openBotTab(ctx, 'Conocimiento', '[data-bot-memory]');
        await visible(ctx, '[data-bot-memory]').waitFor({ timeout: 10000 });
        await markDocument(ctx);
        const text = `Recuerdo con historial ${TAG}.`;
        await visible(ctx, '[data-bot-memory]').getByRole('button', { name: 'Nuevo recuerdo', exact: true }).click();
        await visible(ctx, '[data-memory-editor]').locator('textarea[name="content"]').fill(text);
        await visible(ctx, '[data-memory-editor]').getByRole('button', { name: 'Guardar', exact: true }).click();
        await ctx.page.getByText('Recuerdo guardado.').first().waitFor({ timeout: 10000 });
        await openBotTab(ctx, 'Historial', '[data-bot-changes]');
        await visible(ctx, '[data-bot-changes]').filter({ hasText: text }).first().waitFor({ timeout: 10000 });
        await checkStep(ctx, 'el historial tras guardar el recuerdo');
      },
    },
    {
      name: 'proveedor con token: cambiarlo a Claude Code se rechaza hasta cambiar la credencial, y sin recargar',
      fn: async (ctx) => {
        await createProvider(ctx, { name: TOKEN_PROVIDER, credential: 'token', secret: `tok-e2e-${TAG}` });
        await ctx.goto('/bots/providers');
        const row = visible(ctx, `[data-provider]`).filter({ hasText: TOKEN_PROVIDER });
        await row.waitFor({ timeout: 10000 });
        await markDocument(ctx);
        // The editor of this provider is the form that carries its id.
        const providerID = await row.getAttribute('data-provider');
        await row.getByRole('button', { name: 'Editar', exact: true }).click();
        const form = visible(ctx, `form[data-provider-form]:has(input[name="id"][value="${providerID}"])`);
        await form.waitFor({ timeout: 10000 });
        await form.locator('select[name="kind"]').selectOption('claude-code');
        await form.getByRole('button', { name: 'Guardar', exact: true }).click();
        const refusal = visible(ctx, '[data-bots-providers]').getByText('credential kind', { exact: false }).first();
        if (!(await refusal.waitFor({ timeout: 10000 }).then(() => true, () => false))) {
          const shown = await visible(ctx, '[data-bots-providers]').innerText().catch(() => '(no visible providers screen)');
          throw new Error(`la pantalla no muestra el rechazo; muestra: ${JSON.stringify(shown)}`);
        }
        await form.getByRole('button', { name: 'Cancelar', exact: true }).click();
        await row.waitFor({ timeout: 10000 });
        ctx.assert(
          (await visible(ctx, '[data-provider]').filter({ hasText: TOKEN_PROVIDER }).innerText()).includes('Claude Code') === false,
          'la fila del proveedor cambió tras una petición rechazada',
        );
        await checkStep(ctx, 'el cambio rechazado a Claude Code');
      },
    },
    {
      name: 'permisos: un "Permitir una vez" de http_request muestra el cuerpo y las cabeceras que cubre, sin recargar',
      fn: async (ctx) => {
        const { id, digest } = seedHTTPRequest();
        await ctx.goto('/bots/permissions');
        await visible(ctx, '[data-bots-permissions]').waitFor({ timeout: 10000 });
        await markDocument(ctx);
        await delay(300);
        const row = visible(ctx, `[data-permission-request="${id}"]`);
        await row.waitFor({ timeout: 10000 });
        const scope = row.locator('[data-permission-once-scope]');
        const text = await scope.innerText();
        ctx.assert(text.includes('application/json'), `el alcance no muestra Accept y Content-Type: ${text}`);
        ctx.assert(text.includes(digest.slice(0, 16)), `el alcance no muestra la huella del cuerpo: ${text}`);
        ctx.assert(!text.includes('refresco-' + TAG), `el alcance muestra el texto del cuerpo: ${text}`);
        await checkStep(ctx, 'la pantalla de permisos');
      },
    },
  ],
};

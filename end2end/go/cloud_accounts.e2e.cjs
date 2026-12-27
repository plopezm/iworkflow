// end2end/go/cloud_accounts.e2e.cjs
// Go-mode e2e of the cloud accounts section of Configuración (odd/tasks/cloud-accounts.md, S5, S6 and S8).
// No real provider is reached. An account is added without a client secret, so adding it writes nothing to the keyring; the
// bot assignment is stored in SQLite; the browser sign-in is only started (its URL is checked, the flow is never completed).
// Disconnecting removes the keyring entries. Where the OS keyring does not answer (CI), the suite does not skip the step: it
// checks that the account is kept and that the reason names the keyring (S7), and where it does answer, that the account is gone.
const path = require('path');
const os = require('os');
const helpers = require('./_bots_helpers.cjs');

const { visible, createProvider, createBot, waitFor } = helpers;

const TAG = Date.now().toString(36);
const PROVIDER = `cloud-e2e-llm-${TAG}`;
const BOT = `cloud-e2e-bot-${TAG}`;
const WORKDIR = path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), `cloud-accounts-e2e-${TAG}`);
const ALIAS = `cloud_${TAG}`;
const CONNECT_ALIAS = `connect_${TAG}`;

// openCloudSection opens Configuración on the cloud accounts section, after a fresh load of the page.
async function openCloudSection(ctx) {
  await ctx.goto('/settings');
  await ctx.page.getByRole('tab', { name: 'Integraciones', exact: true }).click();
  await ctx.page.getByRole('tab', { name: 'Cuentas en la nube', exact: true }).click();
  await ctx.page.locator('#cloud-accounts').waitFor({ state: 'visible', timeout: 15000 });
  // htmx binds the controls of a swapped section after it settles; a click before that reaches no handler.
  await ctx.page.waitForTimeout(400);
}

// cardOf is the card of the account with the alias.
function cardOf(ctx, alias) {
  return ctx.page.locator('[data-cloud-account]').filter({ hasText: alias });
}

// addAccount adds a Google account with a client id and no secret, from the form of the section.
async function addGoogleAccount(ctx, alias) {
  const form = ctx.page.locator('#cloud-accounts-fields');
  await form.locator('input[name="alias"]').fill(alias);
  await form.locator('input[name="client_id"]').fill(`client-${alias}`);
  await ctx.page.getByRole('button', { name: 'Añadir cuenta', exact: true }).click();
  await ctx.page.getByText('Cuenta añadida.').waitFor({ timeout: 10000 });
  await cardOf(ctx, alias).waitFor({ timeout: 10000 });
}

module.exports = {
  name: 'cloud_accounts',
  tests: [
    {
      name: 'el formulario muestra solo los campos del proveedor y de la forma de entrar, y no pide secreto a Exchange',
      fn: async (ctx) => {
        await openCloudSection(ctx);
        const kind = ctx.page.locator('select[name="kind"]');
        await kind.selectOption('exchange');
        await ctx.page.locator('input[name="ews_url"]').waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.locator('input[name="client_secret"]').count()) === 0, 'Exchange no debe pedir un secreto de cliente');

        await ctx.page.locator('select[name="auth"]').selectOption('password');
        await ctx.page.locator('input[name="user_name"]').waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.locator('input[name="password"]').count()) === 1, 'la contraseña de la cuenta se pide en el formulario');

        await ctx.page.locator('select[name="auth"]').selectOption('adfs');
        await ctx.page.locator('input[name="redirect_port"]').waitFor({ timeout: 10000 });
        ctx.assert((await ctx.page.getByText('http://localhost:<port>/callback').count()) > 0, 'AD FS muestra la URI de redirección a registrar');
        ctx.assert((await ctx.page.locator('input[name="password"]').count()) === 0, 'AD FS no pide contraseña');
      },
    },
    {
      name: 'una cuenta se añade sin secreto, se asigna a un bot y se desconecta (el llavero decide el resultado de la desconexión)',
      fn: async (ctx) => {
        await createProvider(ctx, { name: PROVIDER, secret: `sk-cloud-${TAG}` });
        await createBot(ctx, { name: BOT, provider: PROVIDER, workdir: WORKDIR });

        await openCloudSection(ctx);
        await addGoogleAccount(ctx, ALIAS);

        const card = cardOf(ctx, ALIAS);
        await card.getByLabel(BOT, { exact: true }).check();
        await card.getByRole('button', { name: 'Guardar bots', exact: true }).click();
        await card.getByText('Bots guardados.').waitFor({ timeout: 10000 });

        await openCloudSection(ctx);
        ctx.assert(await cardOf(ctx, ALIAS).getByLabel(BOT, { exact: true }).isChecked(), 'el bot asignado debe seguir marcado tras recargar');

        await cardOf(ctx, ALIAS).getByRole('button', { name: 'Desconectar', exact: true }).click();
        await cardOf(ctx, ALIAS).getByText('¿Desconectar esta cuenta?').waitFor({ timeout: 10000 });
        await cardOf(ctx, ALIAS).getByRole('button', { name: 'Desconectar', exact: true }).click();

        const removed = ctx.page.getByText('Cuenta desconectada.');
        const keyringError = cardOf(ctx, ALIAS).getByText(/keyring/);
        await waitFor(async () => (await removed.count()) > 0 || (await keyringError.count()) > 0, 'la desconexión no respondió', 15000);
        if ((await keyringError.count()) > 0) {
          // No keyring answers here: the account stays, and the card says why (S7). Nothing is removed without its secrets.
          ctx.assert((await cardOf(ctx, ALIAS).count()) === 1, 'si el llavero no responde, la cuenta debe seguir en la lista');
          ctx.assert((await removed.count()) === 0, 'no debe decir que la cuenta se desconectó si el llavero falló');
          console.log('cloud_accounts: the keyring did not answer; the account was kept and the card names the keyring');
          return;
        }
        ctx.assert((await cardOf(ctx, ALIAS).count()) === 0, 'la cuenta desconectada no debe seguir en la lista');
        console.log('cloud_accounts: the keyring answered; the account and its keyring entries were removed');
      },
    },
    {
      name: 'conectar muestra el enlace de la página de inicio de sesión y, sin llavero, el motivo',
      fn: async (ctx) => {
        await openCloudSection(ctx);
        await addGoogleAccount(ctx, CONNECT_ALIAS);

        const card = cardOf(ctx, CONNECT_ALIAS);
        await card.getByRole('button', { name: 'Conectar', exact: true }).click();
        const link = card.getByRole('link', { name: 'Abrir la página de inicio de sesión' });
        const keyringError = card.getByText(/keyring/);
        await waitFor(async () => (await link.count()) > 0 || (await keyringError.count()) > 0, 'conectar no respondió', 15000);
        if ((await keyringError.count()) > 0) {
          ctx.assert((await link.count()) === 0, 'sin llavero no debe ofrecerse una página de inicio de sesión');
          return;
        }
        const href = await link.getAttribute('href');
        ctx.assert(/^https:\/\/accounts\.google\.com\//.test(href), `la página de inicio de sesión debe ser de Google: ${href}`);
        await card.getByText('Esperando el inicio de sesión en el navegador.').waitFor({ timeout: 10000 });
      },
    },
  ],
};

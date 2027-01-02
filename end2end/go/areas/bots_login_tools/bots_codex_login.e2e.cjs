// end2end/go/areas/bots_login_tools/bots_codex_login.e2e.cjs
// Go-mode e2e of the CLI sign-in of the Codex provider (odd/tasks/codex-and-cli-login.md, T2; S2-S4). The server runs the
// stand-in tests/fixtures/fake_codex.sh as `codex` (see run_go.sh): its login prints the link and waits for an approval file
// that the suite writes, as the browser does for the real CLI. The suite starts signed out and checks, in the browser: saving a
// codex provider with no session starts the sign-in by itself and shows the link, with no code field; cancel ends it; approving
// signs in; and a signed-in CLI starts nothing when another codex provider is saved. Every step checks that the page was not
// reloaded and that every swap is a morph (see _bots_helpers.cjs). Run it alone with `end2end/go/run_go.sh bots_codex_login`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, waitNotice } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Codex login ${TAG}`;
const SECOND = `Codex sesión ${TAG}`;

// The stand-in's state lives under $HOME/.codex (CODEX_HOME is not set for the server), which the suite process shares.
const STATE_DIR = path.join(process.env.HOME || os.homedir(), '.codex');
const SESSION_FILE = path.join(STATE_DIR, 'session');
const APPROVE_FILE = path.join(STATE_DIR, 'approve');

const providerRow = (ctx, name) => visible(ctx, '[data-provider]').filter({ hasText: name });
const sessionOf = (ctx, name) => providerRow(ctx, name).locator('[data-provider-session]');
const providerEditor = (ctx) => visible(ctx, '[data-provider-editor]');
const providersScreen = (ctx) => visible(ctx, '[data-bots-providers]');

function signOut() {
  fs.mkdirSync(STATE_DIR, { recursive: true });
  fs.rmSync(SESSION_FILE, { force: true });
  fs.rmSync(APPROVE_FILE, { force: true });
}

async function openProviders(ctx) {
  await ctx.goto('/bots/providers');
  await providersScreen(ctx).waitFor({ timeout: 10000 });
  await markDocument(ctx);
}

// sessionShows waits until the session of a provider shows the text (a poll or an action answered).
async function sessionShows(ctx, name, text) {
  await sessionOf(ctx, name).getByText(text, { exact: false }).first().waitFor({ timeout: 15000 });
}

module.exports = {
  name: 'bots_codex_login',
  tests: [
    {
      name: 'Codex sin sesión: guardar inicia el inicio de sesión solo, con enlace y sin campo de código, y sin campo de credencial',
      fn: async (ctx) => {
        signOut();
        await openProviders(ctx);
        // The kind is chosen first: the API fields of the editor go away for the subscription kind.
        await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
        await providerEditor(ctx).locator('input[name="name"]').fill(PROVIDER);
        await providerEditor(ctx).locator('select[name="kind"]').selectOption('codex');
        ctx.assert(await ctx.page.locator('[data-provider-editor] [data-provider-api]').isHidden(), 'el editor de Codex ofrece campos de credencial');
        await providerEditor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Proveedor guardado.');
        await sessionShows(ctx, PROVIDER, 'Iniciando sesión');
        await checkStep(ctx, 'guardar sin sesión');

        const session = sessionOf(ctx, PROVIDER);
        const link = session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true });
        await link.waitFor({ timeout: 10000 });
        const href = await link.getAttribute('href');
        ctx.assert(href && href.startsWith('https://auth.openai.com/'), `el enlace no es el de autorización: ${href}`);
        ctx.assert(await session.locator('input[data-login-code]').count() === 0, 'aparece un campo de código: Codex no acepta código pegado');
        ctx.assert(await session.getByRole('button', { name: 'Cancelar el inicio de sesión', exact: true }).isVisible(), 'no se puede cancelar el inicio');
        ctx.assert(((await session.getAttribute('hx-trigger')) || '').startsWith('every 2s'), 'el inicio de sesión no se refresca solo');
        ctx.assert((await session.getAttribute('hx-swap')) === 'morph:innerHTML', 'el refresco no es un morph');
        await checkStep(ctx, 'enlace sin campo de código');
      },
    },
    {
      name: 'Cancelar el inicio de sesión de Codex lo termina y deja la sesión sin iniciar',
      fn: async (ctx) => {
        await openProviders(ctx);
        const session = sessionOf(ctx, PROVIDER);
        await session.getByRole('button', { name: 'Cancelar el inicio de sesión', exact: true }).click();
        await sessionShows(ctx, PROVIDER, 'Sin sesión iniciada');
        await session.getByRole('button', { name: 'Iniciar sesión', exact: true }).waitFor({ timeout: 10000 });
        ctx.assert(await session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true }).count() === 0, 'queda el enlace tras cancelar');
        await checkStep(ctx, 'cancelar');
      },
    },
    {
      name: 'Aprobar en el navegador deja la sesión de Codex iniciada',
      fn: async (ctx) => {
        await openProviders(ctx);
        const session = sessionOf(ctx, PROVIDER);
        await session.getByRole('button', { name: 'Iniciar sesión', exact: true }).click();
        await session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true }).waitFor({ timeout: 10000 });
        // The browser approval of the real CLI is a callback; the stand-in reads the approval from its state folder.
        fs.writeFileSync(APPROVE_FILE, '1\n', { mode: 0o600 });
        await sessionShows(ctx, PROVIDER, 'Sesión iniciada');
        ctx.assert(fs.existsSync(SESSION_FILE), 'el CLI no quedó con sesión');
        ctx.assert(await session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true }).count() === 0, 'queda el enlace al iniciar sesión');
        await checkStep(ctx, 'aprobado');
      },
    },
    {
      name: 'Con la CLI de Codex ya firmada, guardar otro proveedor de Codex no inicia ningún inicio de sesión',
      fn: async (ctx) => {
        await openProviders(ctx);
        await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
        await providerEditor(ctx).locator('input[name="name"]').fill(SECOND);
        await providerEditor(ctx).locator('select[name="kind"]').selectOption('codex');
        await providerEditor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Proveedor guardado.');
        await sessionShows(ctx, SECOND, 'Sesión iniciada');
        const session = sessionOf(ctx, SECOND);
        ctx.assert(await session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true }).count() === 0, 'se inició un inicio de sesión con la CLI firmada');
        ctx.assert(await session.getByRole('button', { name: 'Iniciar sesión', exact: true }).count() === 0, 'se ofrece iniciar sesión con la CLI firmada');
        await checkStep(ctx, 'CLI firmada');
      },
    },
  ],
};

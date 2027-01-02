// end2end/go/areas/bots_login_tools/bots_claude_login.e2e.cjs
// Go-mode e2e of the CLI sign-in of the Claude Code provider (odd/tasks/codex-and-cli-login.md, T1; S1-S4). The server runs the
// stand-in tests/fixtures/fake_claude_login.sh as `claude` (see run_go.sh): it prints a link and waits for a code. The suite
// signs the stand-in out through its session file and checks, in the browser: saving a provider with no session starts the
// sign-in by itself and shows the link and the code field; a wrong code fails it and it can be tried again; cancel ends it; the
// right code signs in; and a signed-in CLI starts nothing when another provider is saved. The account email the CLI reports is
// never shown. Every step checks that the page was not reloaded and that every swap is a morph (see _bots_helpers.cjs).
// Run it alone with `end2end/go/run_go.sh bots_claude_login`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const helpers = require('../../_bots_helpers.cjs');

const { visible, markDocument, checkStep, waitNotice } = helpers;

const TAG = Date.now().toString();
const PROVIDER = `Claude login ${TAG}`;
const SECOND = `Claude sesión ${TAG}`;
const ACCOUNT = 'fake-user@example.test';

// The stand-in's state lives under the server's HOME, which the suite process shares (run_node sets it).
const SESSION_FILE = path.join(process.env.HOME || os.homedir(), '.fake-claude', 'session');

const providerRow = (ctx, name) => visible(ctx, '[data-provider]').filter({ hasText: name });
const sessionOf = (ctx, name) => providerRow(ctx, name).locator('[data-provider-session]');
const providerEditor = (ctx) => visible(ctx, '[data-provider-editor]');
const providersScreen = (ctx) => visible(ctx, '[data-bots-providers]');

function signOut() {
  fs.mkdirSync(path.dirname(SESSION_FILE), { recursive: true });
  fs.writeFileSync(SESSION_FILE, 'out\n', { mode: 0o600 });
}

function sessionOnDisk() {
  return fs.existsSync(SESSION_FILE) ? fs.readFileSync(SESSION_FILE, 'utf8').trim() : 'in';
}

async function openProviders(ctx) {
  await ctx.goto('/bots/providers');
  await providersScreen(ctx).waitFor({ timeout: 10000 });
  await markDocument(ctx);
}

// createClaudeProvider saves a provider of the Claude Code kind. The editor shows no credential field for it.
async function createClaudeProvider(ctx, name) {
  await openProviders(ctx);
  await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
  const form = providerEditor(ctx);
  await form.locator('input[name="name"]').fill(name);
  await form.locator('select[name="kind"]').selectOption('claude-code');
  await form.getByRole('button', { name: 'Guardar', exact: true }).click();
  await waitNotice(ctx, 'Proveedor guardado.');
}

// A test owns its page (see run.e2e.cjs), so each one opens the providers screen and reads the session the server holds: the
// sign-in of an earlier test keeps running until it is cancelled, finished or failed.
// sessionShows waits until the session of a provider shows the text (a poll or an action answered).
async function sessionShows(ctx, name, text) {
  await sessionOf(ctx, name).getByText(text, { exact: false }).first().waitFor({ timeout: 15000 });
}

module.exports = {
  name: 'bots_claude_login',
  tests: [
    {
      name: 'Claude Code sin sesión: guardar inicia el inicio de sesión solo, con enlace y campo de código, y sin campo de credencial',
      fn: async (ctx) => {
        signOut();
        await openProviders(ctx);
        // The kind is chosen first: the API fields of the editor go away for the subscription kind.
        await visible(ctx, '[data-providers-list]').getByRole('button', { name: 'Nuevo proveedor', exact: true }).click();
        await providerEditor(ctx).locator('input[name="name"]').fill(PROVIDER);
        await providerEditor(ctx).locator('select[name="kind"]').selectOption('claude-code');
        ctx.assert(await ctx.page.locator('[data-provider-editor] [data-provider-api]').isHidden(), 'el editor de Claude Code ofrece campos de credencial');
        await providerEditor(ctx).getByRole('button', { name: 'Guardar', exact: true }).click();
        await waitNotice(ctx, 'Proveedor guardado.');
        await sessionShows(ctx, PROVIDER, 'Iniciando sesión');
        await checkStep(ctx, 'guardar sin sesión');

        const session = sessionOf(ctx, PROVIDER);
        const link = session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true });
        await link.waitFor({ timeout: 10000 });
        const href = await link.getAttribute('href');
        ctx.assert(href && href.startsWith('https://claude.ai/oauth/authorize'), `el enlace no es el de autorización: ${href}`);
        ctx.assert(await session.locator('input[data-login-code]').isVisible(), 'no aparece el campo del código');
        ctx.assert(await session.getByRole('button', { name: 'Cancelar el inicio de sesión', exact: true }).isVisible(), 'no se puede cancelar el inicio');
        // The listener stays on the page and polls while the sign-in runs; each answer morphs its body, so the screen follows the CLI.
        ctx.assert(((await session.getAttribute('hx-trigger')) || '').startsWith('every 2s'), 'el inicio de sesión no se refresca solo');
        ctx.assert((await session.getAttribute('hx-swap')) === 'morph:innerHTML', 'el refresco no es un morph');
        const text = await providersScreen(ctx).innerText();
        ctx.assert(!text.includes(ACCOUNT), 'la pantalla muestra la cuenta de la CLI');
        await checkStep(ctx, 'enlace y campo del código');
      },
    },
    {
      name: 'Un código incorrecto deja el inicio fallido, y se puede volver a intentar',
      fn: async (ctx) => {
        await openProviders(ctx);
        const session = sessionOf(ctx, PROVIDER);
        await session.locator('input[data-login-code]').waitFor({ timeout: 10000 });
        await session.locator('input[data-login-code]').fill('wrong-code');
        await session.getByRole('button', { name: 'Enviar código', exact: true }).click();
        await sessionShows(ctx, PROVIDER, 'El inicio de sesión falló');
        await session.getByRole('button', { name: 'Volver a iniciar sesión', exact: true }).waitFor({ timeout: 10000 });
        ctx.assert(!(await session.locator('input[data-login-code]').isVisible()), 'el campo del código sigue tras el fallo');
        ctx.assert(!(await providersScreen(ctx).innerText()).includes('wrong-code'), 'el código escrito se muestra tras el fallo');
        await checkStep(ctx, 'código incorrecto');
      },
    },
    {
      name: 'Cancelar el inicio de sesión lo termina y deja la sesión sin iniciar',
      fn: async (ctx) => {
        await openProviders(ctx);
        const session = sessionOf(ctx, PROVIDER);
        await session.getByRole('button', { name: 'Volver a iniciar sesión', exact: true }).click();
        await session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true }).waitFor({ timeout: 10000 });
        await session.getByRole('button', { name: 'Cancelar el inicio de sesión', exact: true }).click();
        await sessionShows(ctx, PROVIDER, 'Sin sesión iniciada');
        await session.getByRole('button', { name: 'Iniciar sesión', exact: true }).waitFor({ timeout: 10000 });
        ctx.assert(await session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true }).count() === 0, 'queda el enlace tras cancelar');
        await checkStep(ctx, 'cancelar');
      },
    },
    {
      name: 'Iniciar sesión y enviar el código correcto deja la sesión iniciada',
      fn: async (ctx) => {
        await openProviders(ctx);
        const session = sessionOf(ctx, PROVIDER);
        await session.getByRole('button', { name: 'Iniciar sesión', exact: true }).click();
        await session.locator('input[data-login-code]').waitFor({ timeout: 10000 });
        await session.locator('input[data-login-code]').fill('fake-code');
        await session.getByRole('button', { name: 'Enviar código', exact: true }).click();
        await sessionShows(ctx, PROVIDER, 'Sesión iniciada');
        ctx.assert(sessionOnDisk() === 'in', 'el CLI no quedó con sesión');
        ctx.assert(await session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true }).count() === 0, 'queda el enlace al iniciar sesión');
        await checkStep(ctx, 'código correcto');
      },
    },
    {
      name: 'Con la CLI ya firmada, guardar otro proveedor de Claude Code no inicia ningún inicio de sesión',
      fn: async (ctx) => {
        await createClaudeProvider(ctx, SECOND);
        await sessionShows(ctx, SECOND, 'Sesión iniciada');
        const session = sessionOf(ctx, SECOND);
        ctx.assert(await session.getByRole('link', { name: 'Abrir el enlace de autorización', exact: true }).count() === 0, 'se inició un inicio de sesión con la CLI firmada');
        ctx.assert(await session.getByRole('button', { name: 'Iniciar sesión', exact: true }).count() === 0, 'se ofrece iniciar sesión con la CLI firmada');
        const text = await providersScreen(ctx).innerText();
        ctx.assert(!text.includes(ACCOUNT), 'la pantalla muestra la cuenta de la CLI');
        await checkStep(ctx, 'CLI firmada');
      },
    },
  ],
};

// end2end/go/areas/integrations/code_hosting.e2e.cjs
// Go port of end2end/code_hosting.e2e.cjs (T8, phase 2).
//
// Scope: the code hosting screens against the GitLab mock (end2end/gitlab_mock.cjs, API v4): the
// GitLab settings card of /settings (save, test connection) and the merge request panel of a task
// (get, create, merge and push).
//
// Selectors and assertions are the same as the Rust script: the Go screens render the same texts
// (translated from the same Rust constants) and the same labels. The only difference is the path of
// the shared task helpers, which are one folder up.
//
// push_task_branch: the real push goes to a local bare repository (see `pushInsteadOf` in
// ../tasks.e2e.cjs), because the mock does not speak the git protocol over HTTP.
//
// The "PR / MR" tab is the task tab that the tasks screen embeds with the merge request panel. The
// tests need the tasks screen to exist (finishedTask and openActions come from it).
const tasks = require('../task_actions/tasks_actions.e2e.cjs');
const { finishedTask, liveTask, openActions } = tasks.helpers;
// The MR panel tests (reload, pause, busy) are defined once in the root copy and run here too.
const { mrPanelTests } = require('../../../code_hosting.e2e.cjs');
const { waitReady } = require('../../../harness.cjs');

const GITLAB_URL = process.env.GITLAB_MOCK_URL || 'http://127.0.0.1:9998';
const GOOD_TOKEN = 'gl-good-token';
const tag = Date.now().toString();

async function gotoGitlabSettings(ctx) {
  await ctx.goto('/settings');
  await ctx.page.getByRole('tab', { name: 'Integraciones', exact: true }).click();
  // Integraciones swaps the whole settings page (htmx, outerHTML): the GitLab tab is clicked in the page that replaces it.
  await waitReady(ctx.page);
  await ctx.page.getByRole('tab', { name: 'GitLab' }).first().click();
  await ctx.page.getByLabel(/^URL de GitLab/).first().waitFor({ timeout: 15000 });
}

async function saveSettings(ctx, token) {
  await gotoGitlabSettings(ctx);
  await ctx.page.getByLabel(/^URL de GitLab/).first().fill(GITLAB_URL);
  await ctx.page.getByLabel(/^Token de acceso personal/).first().fill(token);
  await ctx.page.getByRole('button', { name: 'Guardar' }).first().click();
  await ctx.page.waitForTimeout(1200);
}

// The worktree of the task just created: the most recently touched git worktree under the server's
// worktrees directory (each test creates its own task right before looking).
function newestWorktree() {
  const fs = require('fs');
  const path = require('path');
  const root = process.env.SMOKE_WORKTREES;
  if (!root) throw new Error('falta SMOKE_WORKTREES (directorio de worktrees del servidor)');
  const found = [];
  const walk = (dir, depth) => {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (!entry.isDirectory()) continue;
      const full = path.join(dir, entry.name);
      if (fs.existsSync(path.join(full, '.git'))) found.push([fs.statSync(full).mtimeMs, full]);
      else if (depth < 3) walk(full, depth + 1);
    }
  };
  walk(root, 0);
  found.sort((a, b) => b[0] - a[0]);
  if (!found.length) throw new Error(`no hay worktrees bajo ${root}`);
  return found[0][1];
}

function commitIn(dir, file) {
  const { execFileSync } = require('child_process');
  const fs = require('fs');
  const path = require('path');
  fs.writeFileSync(path.join(dir, file), `${file}\n`);
  execFileSync('git', ['-C', dir, 'add', '.'], { stdio: 'ignore' });
  execFileSync('git', ['-C', dir, '-c', 'user.name=e2e', '-c', 'user.email=e2e@example.com', 'commit', '-q', '-m', file], { stdio: 'ignore' });
}

async function refreshPanel(ctx) {
  await ctx.page.getByTestId('mr-refresh').first().click();
}

async function openMrTab(ctx) {
  await ctx.page.getByRole('tab', { name: 'PR / MR' }).first().click();
}

// Las capturas solo se escriben si PR_TAB_SHOTS apunta a una carpeta.
const SHOTS = process.env.PR_TAB_SHOTS;
async function shot(ctx, name) {
  if (!SHOTS) return;
  require('fs').mkdirSync(SHOTS, { recursive: true });
  await ctx.page.screenshot({ path: `${SHOTS}/${name}.png` });
}

// Opens the request. A title with a marker ([ci:ok], [ci:failed], [ci:running], [conflict]) makes the mock
// answer with that CI or conflict state (see end2end/gitlab_mock.cjs).
async function createOnly(ctx, title) {
  // The tab's request can still swap the panel in: a title typed before that is dropped, and the marker that picks the CI
  // (and the conflicts) of the mock goes with it. The title is typed once the panel is settled.
  await waitReady(ctx.page);
  if (title) await ctx.page.getByTestId('mr-card').first().getByLabel('Título').fill(title);
  await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().click();
}

// The panel shows one phase badge; wait for it and return its text.
async function phase(ctx, expected) {
  const badge = ctx.page.getByTestId('mr-phase').first();
  await badge.waitFor({ timeout: 25000 });
  const text = (await badge.innerText()).trim();
  ctx.assert(text === expected, `fase "${text}", se esperaba "${expected}"`);
  return badge;
}

// Tarea finalizada en un workspace cuyo `origin` apunta al GitLab mock.
async function mrTask(ctx, key) {
  await saveSettings(ctx, GOOD_TOKEN);
  const t = await finishedTask(ctx, key, { origin: `${GITLAB_URL}/e2e/${key}-${tag}.git` });
  await openMrTab(ctx);
  return t;
}

module.exports = {
  name: 'code_hosting',
  tests: [
    {
      name: 'save_code_host_settings + get_code_host_settings: guardar URL y token los persiste',
      fn: async (ctx) => {
        await saveSettings(ctx, GOOD_TOKEN);
        await gotoGitlabSettings(ctx);
        const url = await ctx.page.getByLabel(/^URL de GitLab/).first().inputValue();
        ctx.assert(url.replace(/\/$/, '') === GITLAB_URL, `URL no persistida: "${url}"`);
        const token = await ctx.page.getByLabel(/^Token de acceso personal/).first().inputValue();
        ctx.assert(token === '', 'el token guardado no debe volver a mostrarse');
        ctx.assert(await ctx.page.getByPlaceholder(/déjalo vacío para conservarlo/).count() > 0,
          'falta el placeholder que indica token ya guardado');
      },
    },
    {
      name: 'test_code_host_connection: con token válido muestra "Conectado como"',
      fn: async (ctx) => {
        await saveSettings(ctx, GOOD_TOKEN);
        await ctx.page.getByRole('button', { name: 'Probar conexión' }).first().click();
        await ctx.page.getByText(/Conectado como e2e-user/).first().waitFor({ timeout: 15000 });
      },
    },
    {
      name: 'test_code_host_connection: con token inválido muestra el error y no "Conectado"',
      fn: async (ctx) => {
        await saveSettings(ctx, 'gl-bad-token');
        await ctx.page.getByRole('button', { name: 'Probar conexión' }).first().click();
        // Only a visible match counts: the hidden logs panel holds log lines whose durations (e.g. `56.401µs`) match /401/.
        await ctx.page.getByText(/401|Unauthorized|no autorizado|rechaz/i).and(ctx.page.locator(':visible')).first().waitFor({ timeout: 15000 });
        ctx.assert(await ctx.page.getByText(/Conectado como/).count() === 0, 'mostró "Conectado" con token inválido');
        await saveSettings(ctx, GOOD_TOKEN); // restaura el estado para el resto de tests
      },
    },
    {
      name: 'get_task_merge_request: una rama sin MR ofrece crearlo',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-none');
        await ctx.page.getByText('Esta rama aún no tiene merge/pull request.').first().waitFor({ timeout: 20000 });
        ctx.assert(await ctx.page.getByTestId('mr-steps').count() === 0, 'ya no hay indicador de pasos');
        ctx.assert(await ctx.page.getByText('Revisar CI').count() === 0, 'ya no hay indicador de pasos');
        // Una línea: el título (opcional) y el botón principal, con el título solo como placeholder.
        const field = ctx.page.getByTestId('mr-card').first().getByLabel('Título');
        ctx.assert((await field.getAttribute('placeholder')) === 'Por defecto, el de la tarea', 'falta el placeholder del título');
        const create = ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first();
        const [fb, cb] = [await field.boundingBox(), await create.boundingBox()];
        ctx.assert(Math.abs((fb.y + fb.height) - (cb.y + cb.height)) < 6, 'el campo y el botón van en la misma línea');
        ctx.assert(await ctx.page.getByText('Si la rama aún no está en origin').count() === 0, 'la nota va como tooltip, no como texto');
        const strip = ctx.page.getByTestId('mr-sync').first();
        ctx.assert((await strip.getByRole('button', { name: 'Subir cambios' }).count()) === 1, 'la franja de sincronización ofrece subir cambios');
        await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().waitFor({ timeout: 5000 });
        await ctx.page.getByRole('button', { name: 'Subir cambios' }).first().waitFor({ timeout: 5000 });
        ctx.assert(await ctx.page.getByRole('button', { name: /Publicar y mezclar/ }).count() === 0, 'no debe haber un botón que publique y mezcle de una vez');
        await shot(ctx, '01-sin-pr');
      },
    },
    {
      name: 'tarea en ejecución: la pestaña PR / MR ofrece subir cambios sin haber subido la rama',
      fn: async (ctx) => {
        await saveSettings(ctx, GOOD_TOKEN);
        await liveTask(ctx, 'mr-live', { origin: `${GITLAB_URL}/e2e/mr-live-${tag}.git` });
        await openMrTab(ctx);
        await ctx.page.getByRole('button', { name: 'Subir cambios' }).first().waitFor({ timeout: 20000 });
        await shot(ctx, '00-tarea-en-ejecucion');
      },
    },
    {
      name: 'push_task_branch: "Subir cambios" sube la rama sin abrir PR/MR ni mezclar',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-save');
        await ctx.page.getByRole('button', { name: 'Subir cambios' }).first().click();
        await ctx.page.getByText('Subido a origin · ahora').first().waitFor({ timeout: 25000 });
        await ctx.page.getByRole('button', { name: 'Crear merge/pull request' }).first().waitFor({ timeout: 5000 });
        ctx.assert(await ctx.page.getByTestId('mr-phase').count() === 0, 'guardar no debe abrir una PR/MR');
        await shot(ctx, '02-guardado-en-remoto-sin-pr');
      },
    },
    {
      name: 'create_task_merge_request: crear el MR lo muestra como abierto',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-create');
        await createOnly(ctx);
        await phase(ctx, 'Lista para mezclar');
        ctx.assert(await ctx.page.getByRole('button', { name: /^Mezclar/ }).count() > 0, 'falta el botón Mezclar');
        ctx.assert(await ctx.page.getByTestId('mr-phase').count() === 1, 'un solo estado, no varios badges');
        ctx.assert((await ctx.page.getByRole('button', { name: /^Mezclar/ }).first().getAttribute('class')).includes('btn-primary'), 'lista: Mezclar es la acción principal');
        ctx.assert(await ctx.page.getByTestId('mr-open').first().getAttribute('href') !== null, 'falta el enlace a la solicitud');
        ctx.assert(await ctx.page.getByText('Sin pipeline de CI.').count() > 0, 'sin CI se dice en una línea');
        await shot(ctx, '03-pr-abierta');
      },
    },
    {
      name: 'merge_task_merge_request: Mezclar deja el MR como mezclado',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-merge');
        await createOnly(ctx);
        await phase(ctx, 'Lista para mezclar');
        await ctx.page.getByRole('button', { name: /^Mezclar/ }).first().click();
        // ConfirmPanel inline: el botón de confirmación también se llama "Mezclar".
        const confirm = ctx.page.locator('button.btn-primary', { hasText: /^Mezclar$/ }).first();
        await confirm.waitFor({ timeout: 8000 });
        const removeBranch = ctx.page.getByTestId('mr-remove-branch').first();
        ctx.assert(await removeBranch.isVisible() && !(await removeBranch.isChecked()), 'la confirmación ofrece borrar la rama, desmarcado');
        const squash = ctx.page.getByTestId('mr-squash').first();
        ctx.assert(await squash.isVisible() && !(await squash.isChecked()), 'la confirmación ofrece squash, desmarcado');
        ctx.assert((await squash.boundingBox()).y > (await removeBranch.boundingBox()).y, 'squash va debajo de borrar la rama');
        ctx.assert(await ctx.page.getByTestId('mr-confirm').first().isVisible(), 'la confirmación es un bloque compacto');
        ctx.assert(await ctx.page.getByRole('button', { name: /^Mezclar MR/ }).count() === 0, 'confirmando se oculta el botón principal');
        await shot(ctx, '04-confirmar-mezcla');
        await confirm.click();
        await ctx.page.getByTestId('mr-merged').waitFor({ timeout: 25000 });
        await phase(ctx, 'Mezclado');
        ctx.assert(await ctx.page.getByRole('button', { name: /^Mezclar/ }).count() === 0, 'tras mezclar no hay acciones');
        ctx.assert(await ctx.page.getByRole('button', { name: 'Subir cambios' }).count() === 0, 'tras mezclar no se ofrece subir');
        await shot(ctx, '05-mezclado');
      },
    },
    {
      name: 'franja de sincronización: al abrir la PR con la PR abierta y sin referencia de origin, la franja solo ofrece subir',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-push');
        await createOnly(ctx);
        await phase(ctx, 'Lista para mezclar');
        const strip = ctx.page.getByTestId('mr-sync').first();
        await strip.getByRole('button', { name: 'Subir cambios' }).waitFor({ timeout: 25000 });
        ctx.assert(await strip.getAttribute('data-sync') === 'unknown', 'sin referencia de origin la distancia es desconocida, no "sin publicar"');
      },
    },
    {
      name: 'franja de sincronización: cuenta los commits sin subir, los sube y lo confirma',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-sync');
        await createOnly(ctx);
        await phase(ctx, 'Lista para mezclar');
        const strip = ctx.page.getByTestId('mr-sync').first();
        await strip.getByRole('button', { name: 'Subir cambios' }).click();
        await strip.getByText('Subido a origin · ahora').waitFor({ timeout: 25000 });
        await shot(ctx, '03-recien-subido');
        await refreshPanel(ctx);
        await strip.getByText('Al día con origin').waitFor({ timeout: 15000 });
        await shot(ctx, '03-al-dia');
        const worktree = newestWorktree();
        commitIn(worktree, 'uno.txt');
        commitIn(worktree, 'dos.txt');
        await refreshPanel(ctx);
        await strip.getByTestId('mr-sync-count').waitFor({ timeout: 15000 });
        ctx.assert((await strip.getByTestId('mr-sync-count').innerText()).trim() === '2', 'el contador debe decir 2');
        ctx.assert(/commits sin subir/.test(await strip.innerText()), 'falta "commits sin subir"');
        await shot(ctx, '04-commits-sin-subir');
        await strip.getByRole('button', { name: 'Subir cambios' }).click();
        await strip.getByText('Subido a origin · ahora').waitFor({ timeout: 25000 });
        ctx.assert(await strip.getByRole('button').count() === 0, 'tras subir no hay botón');
        await shot(ctx, '05-recien-subido-2');
        await refreshPanel(ctx);
        await strip.getByText('Al día con origin').waitFor({ timeout: 15000 });
      },
    },
    {
      name: 'franja de sincronización: un push fallido se explica en la franja y se reintenta',
      fn: async (ctx) => {
        const fs = require('fs');
        const { execFileSync } = require('child_process');
        await mrTask(ctx, 'mr-sync-fail');
        await createOnly(ctx);
        await phase(ctx, 'Lista para mezclar');
        const worktree = newestWorktree();
        commitIn(worktree, 'tres.txt');
        const key = execFileSync('git', ['-C', worktree, 'config', '--get-regexp', '^url\\..*\\.pushinsteadof$'], { encoding: 'utf8' }).split(' ')[0];
        const bare = key.slice('url.'.length, -'.pushinsteadof'.length);
        fs.renameSync(bare, `${bare}.away`);
        try {
          await refreshPanel(ctx);
          const strip = ctx.page.getByTestId('mr-sync').first();
          await strip.getByRole('button', { name: 'Subir cambios' }).click();
          await strip.getByText(/No se pudo subir/).waitFor({ timeout: 25000 });
          ctx.assert(await strip.getAttribute('data-sync') === 'failed', 'la franja debe quedar en fallo');
          await shot(ctx, '06-fallo-al-subir');
          fs.renameSync(`${bare}.away`, bare);
          await strip.getByRole('button', { name: 'Reintentar' }).click();
          await strip.getByText('Subido a origin · ahora').waitFor({ timeout: 25000 });
        } finally {
          if (fs.existsSync(`${bare}.away`)) fs.renameSync(`${bare}.away`, bare);
        }
      },
    },
    {
      name: 'fase del MR: CI fallido abre los jobs con el fallido primero y baja el peso de Mezclar',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-ci-failed');
        await createOnly(ctx, 'Falla [ci:failed]');
        await phase(ctx, 'CI fallido');
        const ci = ctx.page.getByTestId('mr-ci').first();
        ctx.assert(await ci.evaluate((el) => el.open), 'con un job fallido la lista se abre sola');
        ctx.assert((await ci.innerText()).includes('1/3 jobs'), 'resumen de jobs "1/3 jobs"');
        const jobs = await ctx.page.getByTestId('mr-job').allInnerTexts();
        ctx.assert(jobs[0].includes('test'), `el job fallido va primero: ${jobs[0]}`);
        const merge = ctx.page.getByRole('button', { name: /^Mezclar/ }).first();
        ctx.assert((await merge.getAttribute('class')).includes('btn-secondary'), 'con CI fallido Mezclar no es la acción principal');
        await shot(ctx, '06-ci-fallido');
      },
    },
    {
      name: 'fase del MR: CI correcto es una sola línea plegada y los jobs se abren a demanda',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-ci-ok');
        await createOnly(ctx, 'Verde [ci:ok]');
        await phase(ctx, 'Lista para mezclar');
        const ci = ctx.page.getByTestId('mr-ci').first();
        ctx.assert(!(await ci.evaluate((el) => el.open)), 'con CI correcto los jobs van plegados');
        ctx.assert(await ctx.page.getByTestId('mr-job').first().isHidden(), 'los jobs no se ven plegados');
        ctx.assert((await ci.innerText()).includes('3/3 jobs'), 'resumen de jobs "3/3 jobs"');
        await shot(ctx, '07-ci-correcto-plegado');
        await ci.locator('summary').click();
        await ctx.page.getByTestId('mr-job').first().waitFor({ state: 'visible', timeout: 5000 });
        await shot(ctx, '08-ci-correcto-desplegado');
      },
    },
    {
      name: 'fase del MR: CI en curso se resume en un solo estado',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-ci-running');
        await createOnly(ctx, 'En curso [ci:running]');
        await phase(ctx, 'CI en curso');
        await shot(ctx, '09-ci-en-curso');
      },
    },
    {
      name: 'fase del MR: los conflictos son un solo estado y Mezclar deja de ser la acción principal',
      fn: async (ctx) => {
        await mrTask(ctx, 'mr-conflict');
        await createOnly(ctx, 'Choca [conflict]');
        await phase(ctx, 'Con conflictos');
        const merge = ctx.page.getByRole('button', { name: /^Mezclar/ }).first();
        ctx.assert((await merge.getAttribute('class')).includes('btn-secondary'), 'con conflictos Mezclar no es la acción principal');
        ctx.assert(await ctx.page.getByText('con conflictos', { exact: true }).count() === 0, 'sin badge de conflictos aparte');
        await shot(ctx, '10-conflictos');
      },
    },
    ...mrPanelTests,
  ],
};

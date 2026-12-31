// Smoke de UI con Playwright contra un servidor lanzado por end2end/run_smoke.sh.
// Recorre: alta de workspace, selección del agente `pi`, tarea en vivo, diálogo, mensaje,
// finalizar, diff (con la marca del binario `pi`) y merge.
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const os = require('node:os');
const path = require('node:path');
const { RUNTIME_SELECT, setAgentRuntime } = require('./agent_settings_runtime.cjs');
const BASE = process.env.SMOKE_BASE_URL || 'http://127.0.0.1:3000';
let page;
(async () => {
  // SMOKE_CHROMIUM_PATH permite usar un Chromium ya instalado si la versión que espera
  // Playwright no está descargada.
  const browser = await chromium.launch(
    process.env.SMOKE_CHROMIUM_PATH ? { executablePath: process.env.SMOKE_CHROMIUM_PATH } : {},
  );
  const context = await browser.newContext();
  // Sin cookie de idioma la app pide elegirlo; los textos de este smoke están en español.
  await context.addCookies([{ name: 'iw-lang', value: 'es', url: BASE }]);
  page = await context.newPage();
  const problems = [];
  page.on('console', m => {
    if ((m.type() === 'error' || m.type() === 'warning') &&
        !/reading a resource in `hydrate`/.test(m.text()) &&
        !/htmx:(afterRequest|sendAbort)/.test(m.text())) {
      problems.push(`${m.type()}: ${m.text()}`);
    }
  });
  page.on('pageerror', e => problems.push(`pageerror: ${e.message}`));
  page.on('dialog', d => d.accept());
  page.on('response', r => { if (r.status() >= 400) problems.push(`HTTP ${r.status()} ${r.url()}`); });
  const step = (s) => console.log('✔', s);
  // Los smokes comparten BD: se abre el tablero de este workspace, no el primero de la lista.
  const showDemoBoard = () => page.locator('aside').getByRole('link', { name: /ui-demo/ }).first().click();
  // The pane that is shown now: a pane being hidden (the dashboard, after a board opens) must not be clicked.
  const activePane = () => page.locator('[data-dock-pane]:not(.hidden)');
  const newTask = () => activePane().getByRole('button', { name: 'Nueva tarea' });

  await page.goto(BASE + '/workspaces/new');
  await page.waitForLoadState('networkidle');
  await page.getByLabel('Nombre').fill('ui-demo');
  await page.getByLabel(/^Ruta absoluta/).fill(process.env.SMOKE_REPO);
  await page.getByRole('button', { name: 'Registrar' }).click();
  await page.getByText(process.env.SMOKE_REPO).waitFor();
  step('workspace registrado desde la UI');

  await page.goto(BASE + '/');
  await page.waitForLoadState('networkidle');
  // El dock arranca vacío: el tablero se abre desde la barra lateral.
  await page.getByRole('navigation', { name: 'Navegación' }).getByRole('link', { name: 'Tablero' }).click();
  // El agente es global y la BD se comparte entre smokes: setAgentRuntime espera el guardado aunque ya sea pi.
  await setAgentRuntime(page, 'pi');
  await page.reload();
  await page.waitForLoadState('networkidle');
  if ((await page.locator(RUNTIME_SELECT + ':visible').inputValue()) !== 'pi') throw new Error('el agente pi no persistió');
  if (!(await page.getByLabel(/^Perfil/).count())) throw new Error('el perfil debería seguir visible con pi');
  step('agente pi seleccionado y persistido (perfil visible)');

  await showDemoBoard();
  await activePane().getByText('Mostrar terminadas').waitFor();

  // Edición en pantalla propia (no en diálogo): crear en Backlog, editar, guardar y volver.
  await newTask().click();
  await page.getByLabel(/^Workspace/).selectOption({ label: 'ui-demo (main)' });
  await page.getByLabel('Prompt').fill('Tarea en backlog');
  await page.getByRole('button', { name: 'Crear tarea' }).click();
  await showDemoBoard();
  await page.getByText('Tarea en backlog').locator('visible=true').first().waitFor();
  await page.getByRole('button', { name: 'Editar' }).first().click();
  await page.waitForURL(/\/tasks\/[^/]+\/edit$/);
  if (await page.getByRole('dialog').count()) throw new Error('la edición no debe abrir un diálogo');
  await page.getByRole('heading', { name: 'Editar tarea' }).waitFor();
  if ((await page.getByLabel('Prompt').inputValue()) !== 'Tarea en backlog') throw new Error('el prompt no se precargó');
  await page.getByLabel(/^Título/).fill('Tarea en backlog editada');
  await page.getByLabel('Prompt').fill('Prompt editado');
  await page.getByRole('button', { name: 'Guardar cambios' }).click();
  await page.waitForURL(url => !url.pathname.endsWith('/edit'));
  await page.getByText('Tarea en backlog editada').locator('visible=true').first().waitFor();
  step('edición en pantalla propia: precarga, guardado y vuelta');

  await newTask().click();
  await page.getByLabel(/^Workspace/).selectOption({ label: 'ui-demo (main)' });
  await page.getByLabel('Prompt').fill('Tarea desde el navegador');
  await page.getByLabel('Iniciar ahora').check();
  await page.getByRole('button', { name: 'Crear tarea' }).click();
  await showDemoBoard();
  await page.getByRole('link', { name: /Tarea desde el navegador/ }).first().click();
  await page.waitForURL(/\/tasks\//);
  step('tarea creada desde el tablero y navegación al detalle');

  await page.getByText('eco: Tarea desde el navegador').waitFor();
  await page.getByText('en vivo').waitFor();
  step('transcript en vivo por SSE');

  await page.getByRole('heading', { name: '❓ ¿Seguir?' }).waitFor();
  await page.getByRole('button', { name: 'Sí' }).click();
  await page.getByText('respuesta {"confirmed": true').waitFor();
  step('diálogo respondido');

  await page.getByPlaceholder(/Escribe un mensaje/).fill('otra cosa');
  await page.getByRole('button', { name: 'Enviar' }).click();
  await page.getByText('eco: otra cosa').waitFor();
  step('mensaje de seguimiento');

  // Las pestañas internas del panel de la tarea conservan su estado al cambiar de una a otra.
  const panes = () => page.getByRole('tablist').filter({ has: page.getByRole('tab', { name: 'Archivos' }) })
    .locator('xpath=following-sibling::div[1]').locator('> div');
  await page.locator('details.prompt summary').click();
  await page.getByRole('tab', { name: 'Archivos' }).click();
  await panes().nth(1).locator('> *').first().waitFor();
  await page.waitForLoadState('networkidle');
  await page.waitForTimeout(500);
  // A JS property marks this node's identity without touching its markup, so a rebuilt node cannot carry it.
  await panes().nth(1).locator('> *').first().evaluate(el => { el.__smokeKept = true; });
  await page.getByRole('tab', { name: 'Acciones' }).click();
  if (!(await page.locator('details.prompt').evaluate(el => el.open))) throw new Error('la pestaña Acciones pierde su estado al cambiar');
  await page.getByRole('tab', { name: 'Archivos' }).click();
  if (!(await panes().nth(1).evaluate(pane => [...pane.children].some(child => child.__smokeKept === true)))) throw new Error('la pestaña Archivos se reconstruye al cambiar');
  await page.getByRole('tab', { name: 'Acciones' }).click();
  step('las pestañas del panel de la tarea conservan su estado');

  // Ida y vuelta por Archivos, Cambios y PR / MR: cada pestaña conserva su DOM (el nodo marcado sigue vivo tras volver), el
  // panel de PR / MR no vuelve a su placeholder «Cargando…» al volver, y la pestaña que se abre se pide otra vez (se refresca).
  const requested = [];
  page.on('request', r => { if (/\/tasks\/[^/]+\/tabs\/(changes|code-host)(\?|$)/.test(r.url())) requested.push(new URL(r.url()).pathname); });
  const markKept = (i) => panes().nth(i).locator('> *').first().evaluate(el => { el.__smokeKept = true; });
  const keptSurvives = (i) => panes().nth(i).evaluate(pane => [...pane.children].some(child => child.__smokeKept === true));

  // Cambios: se abre, se marca su contenido y se vuelve a Acciones y de nuevo.
  await page.getByRole('tab', { name: 'Cambios' }).click();
  await page.waitForFunction((suffix) => { const p = [...document.querySelectorAll('[data-tab-owner]')].find(x => !x.hidden && x.id.endsWith(suffix)); return p && p.children.length > 0; }, '-changes');
  await page.waitForLoadState('networkidle');
  await markKept(2);
  await page.getByRole('tab', { name: 'Acciones' }).click();
  await page.getByRole('tab', { name: 'Cambios' }).click();
  await page.waitForLoadState('networkidle');
  if (!(await keptSurvives(2))) throw new Error('la pestaña Cambios se reconstruye al volver a ella');
  step('Cambios conserva su contenido al volver a la pestaña');

  // PR / MR: se espera a que cargue, se instala un observador de placeholders y se marca el contenido.
  await page.getByRole('tab', { name: 'PR / MR' }).click();
  await page.waitForFunction((suffix) => { const p = [...document.querySelectorAll('[data-tab-owner]')].find(x => !x.hidden && x.id.endsWith(suffix)); return p && p.children.length > 0 && !p.querySelector('.spinner'); }, '-code-host', { timeout: 15000 });
  await page.waitForLoadState('networkidle');
  await page.evaluate(() => {
    const pane = [...document.querySelectorAll('[data-tab-owner]')].find(x => x.id.endsWith('-code-host'));
    window.__mrPlaceholderSeen = false;
    new MutationObserver(records => {
      for (const record of records) for (const node of record.addedNodes) {
        if (node.nodeType === 1 && (node.matches('.spinner') || node.querySelector('.spinner'))) window.__mrPlaceholderSeen = true;
      }
    }).observe(pane, { childList: true, subtree: true });
  });
  await markKept(3);
  requested.length = 0;
  await page.getByRole('tab', { name: 'Acciones' }).click();
  await page.getByRole('tab', { name: 'PR / MR' }).click();
  await page.waitForLoadState('networkidle');
  await page.waitForTimeout(300);
  if (!(await keptSurvives(3))) throw new Error('el panel de PR / MR se reconstruye al volver a la pestaña');
  if (await page.evaluate(() => window.__mrPlaceholderSeen)) throw new Error('el panel de PR / MR vuelve a su placeholder al cambiar de pestaña');
  if (!requested.some(p => p.endsWith('/tabs/code-host'))) throw new Error('la pestaña PR / MR no se refresca al abrirla');
  step('PR / MR conserva su contenido, no vuelve al placeholder y se refresca al abrirla');
  await page.getByRole('tab', { name: 'Acciones' }).click();

  await page.getByRole('button', { name: 'Finalizar' }).click();
  // The button opens the dialog of the finish; its own Finalizar confirms it (534c41f2).
  await page.locator('[data-task-finish] button[type="submit"]').click();
  await page.getByText('Pendiente de revisión').first().waitFor();
  step('finalizada: pendiente de revisión');

  await page.getByRole('tab', { name: 'Acciones', exact: true }).click();
  await page.getByRole('button', { name: 'Ver diff' }).click();
  await page.locator('.dock-tab', { hasText: /^.*Diff/ }).waitFor();
  await page.waitForURL(/\/diff$/);
  if (new URL(page.url()).pathname.endsWith('/diff') === false) throw new Error('el diff debe abrirse en su propia pestaña');
  await page.getByText('cambio del agente pi').waitFor();
  step('diff visible (lo escribió el binario pi)');
  await page.screenshot({ path: process.env.SMOKE_SCREENSHOT || path.join(process.env.SMOKE_TMP_DIR || os.tmpdir(), 'ui-review.png'), fullPage: true });
  await page.locator('.dock-tab[title="Tarea desde el navegador"]').click();

  await page.getByRole('tab', { name: 'Acciones', exact: true }).click();
  if (process.env.SMOKE_ACTIONS_SCREENSHOT) await page.screenshot({ path: process.env.SMOKE_ACTIONS_SCREENSHOT });
  const pagesBefore = page.context().pages().length;
  await page.getByRole('link', { name: 'Abrir terminal' }).click();
  await page.waitForURL(/\/terminals\/[^/]+$/);
  if (page.context().pages().length !== pagesBefore) throw new Error('abrir terminal no debe abrir otra ventana');
  await page.locator('.dock-tab', { hasText: /Terminal/ }).waitFor();
  await page.locator('.dock-tab[title="Tarea desde el navegador"]').click();
  step('abrir terminal de la tarea abre una pestaña (sin ventana nueva)');

  await page.getByRole('tab', { name: 'Acciones', exact: true }).click();
  await page.getByRole('button', { name: 'Merge' }).click();
  // Merge asks first (hx-confirm, the shared confirm dialog); its Confirmar integrates the branch.
  await page.locator('dialog[data-confirm-dialog][open]').getByRole('button', { name: 'Confirmar' }).click();
  await page.getByText('Integrada en la rama base.').waitFor();
  step('merge desde la UI');

  await page.goto(BASE + '/');
  await page.waitForLoadState('networkidle');
  // El dock arranca vacío: el tablero se abre desde la barra lateral.
  await page.getByRole('navigation', { name: 'Navegación' }).getByRole('link', { name: 'Tablero' }).click();
  await showDemoBoard();
  await page.getByRole('button', { name: /Mostrar terminadas/ }).click();
  await page.getByText('Hecho', { exact: true }).first().waitFor();
  step('el tablero muestra la tarea integrada');

  if (problems.length) { console.error('PROBLEMAS:\n' + problems.join('\n')); process.exit(1); }
  console.log('sin errores de consola');
  await browser.close();
})().catch(async e => {
  console.error('FALLO:', e.message);
  if (page) {
    console.error('URL:', page.url());
    console.error('botones:', JSON.stringify(await page.getByRole('button').allInnerTexts().catch(() => [])));
    console.error((await page.locator('body').innerText().catch(() => '')).slice(0, 1500));
  }
  process.exit(1);
});

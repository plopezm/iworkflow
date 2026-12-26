// Smoke: cambiar de pestaña del dock no reinicia el scroll ni los plegados de la pestaña Diff de una tarea.
// Se ejecuta contra el servidor de end2end/go/run_go.sh. Guarda capturas en SMOKE_SCREENSHOT_DIR si existe.
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const { setAgentRuntime } = require('./agent_settings_runtime.cjs');
const fs = require('node:fs');
const path = require('node:path');
const BASE = process.env.SMOKE_BASE_URL || 'http://127.0.0.1:3000';
const WORKTREES = process.env.SMOKE_WORKTREES;
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR;
const assert = (cond, msg) => { if (!cond) throw new Error(msg); };

function findWorktree(root, marker, depth = 4) {
  if (depth < 0 || !fs.existsSync(root)) return null;
  if (fs.existsSync(path.join(root, marker))) return root;
  for (const entry of fs.readdirSync(root, { withFileTypes: true })) {
    if (!entry.isDirectory() || entry.name === '.git') continue;
    const found = findWorktree(path.join(root, entry.name), marker, depth - 1);
    if (found) return found;
  }
  return null;
}

(async () => {
  assert(WORKTREES, 'falta SMOKE_WORKTREES');
  const browser = await chromium.launch(
    process.env.SMOKE_CHROMIUM_PATH ? { executablePath: process.env.SMOKE_CHROMIUM_PATH } : {},
  );
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  await context.addCookies([{ name: 'iw-lang', value: 'es', url: BASE }]);
  const page = await context.newPage();
  const problems = [];
  page.on('console', m => { if ((m.type() === 'error' || m.type() === 'warning') && !/reading a resource in `hydrate`|htmx:(afterRequest|sendAbort)/.test(m.text())) problems.push(`${m.type()}: ${m.text()}`); });
  page.on('pageerror', e => problems.push(`pageerror: ${e.message}`));
  const step = (s) => console.log('✔', s);
  const shot = async (name) => { if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); await page.screenshot({ path: path.join(SHOTS, name + '.png') }); } };
  const tab = (name) => page.locator('.dock-tab', { hasText: name }).first();

  await page.goto(BASE + '/workspaces/new');
  await page.waitForLoadState('networkidle');
  await page.getByLabel('Nombre').fill('diff-state-demo');
  await page.getByLabel(/^Ruta absoluta/).fill(process.env.SMOKE_REPO);
  await page.getByRole('button', { name: 'Registrar' }).click();
  await page.getByText(process.env.SMOKE_REPO).waitFor();

  await page.goto(BASE + '/');
  await page.waitForLoadState('networkidle');
  await page.getByRole('navigation', { name: 'Navegación' }).getByRole('link', { name: 'Tablero' }).click();
  await setAgentRuntime(page, 'pi');
  await page.getByRole('button', { name: 'Nueva tarea' }).click();
  await page.getByLabel(/^Workspace/).selectOption({ label: 'diff-state-demo (main)' });
  await page.getByLabel('Prompt').fill('Estado del diff');
  await page.getByLabel('Iniciar ahora').check();
  await page.getByRole('button', { name: 'Crear tarea' }).click();
  await page.locator('aside').getByRole('link', { name: /diff-state-demo/ }).first().click();
  // Wait for the board to be the shown pane (the dashboard pane is still visible for a moment and must not be clicked).
  // The task opens from the sidebar ("Requieren atención"): on the board it is only text next to its dialog, not a link.
  await page.locator('aside').getByRole('link', { name: /Estado del diff/ }).first().click();
  await page.waitForURL(/\/tasks\//);
  await page.getByText('eco: Estado del diff').waitFor();
  const wt = findWorktree(WORKTREES, 'CAMBIO.md');
  assert(wt, 'no hay worktree de la tarea');

  // Dos ficheros con diffs largos para que la pestaña Diff tenga scroll y varias tarjetas.
  const lines = (tag) => Array.from({ length: 400 }, (_, i) => `${tag} línea ${i}`).join('\n') + '\n';
  fs.writeFileSync(path.join(wt, 'README.md'), 'hola\n' + lines('readme'));
  fs.writeFileSync(path.join(wt, 'otro.txt'), lines('otro'));
  execGit(wt, ['add', '-N', 'otro.txt']);

  await page.getByRole('tab', { name: 'Acciones', exact: true }).click();
  await page.getByRole('button', { name: /Ver diff/i }).locator('visible=true').first().click();
  await tab('Diff ·').waitFor({ timeout: 15000 });
  const cards = () => page.locator('details.diff-card').locator('visible=true');
  await cards().first().waitFor({ timeout: 15000 });
  assert((await cards().count()) >= 2, 'el diff debería tener dos tarjetas');

  // Pliega la última tarjeta (queda a la vista al final del scroll) y desplaza la vista.
  const names = () => page.locator('details.diff-card').evaluateAll(els => els.map(e => `${e.querySelector('summary').innerText.replace(/\s+/g, ' ').trim()}=${e.open ? 'abierta' : 'plegada'}`));
  console.log('tarjetas al abrir:', JSON.stringify(await names()));
  await cards().last().locator('summary').click();
  console.log('tarjetas tras plegar la última:', JSON.stringify(await names()));
  // Desplaza todo lo que se pueda desplazar dentro del panel visible (árbol de ficheros y diff) y anota dónde queda.
  const pane = () => page.locator('[data-dock-pane]').locator('visible=true').first();
  const scrolls = () => pane().evaluate(root => [root, ...root.querySelectorAll('*')]
    .filter(el => el.scrollHeight > el.clientHeight + 50 && /auto|scroll/.test(getComputedStyle(el).overflowY))
    .map(el => Math.round(el.scrollTop)));
  await pane().evaluate(root => [root, ...root.querySelectorAll('*')]
    .filter(el => el.scrollHeight > el.clientHeight + 50 && /auto|scroll/.test(getComputedStyle(el).overflowY))
    .forEach(el => { el.scrollTop = el.scrollHeight; }));
  const before = await scrolls();
  assert(before.some(t => t > 500), `el diff no pudo desplazarse (${before})`);
  const openBefore = await page.locator('details.diff-card').evaluateAll(els => els.map(e => e.open));
  assert(openBefore.includes(false), 'una tarjeta debería estar plegada');
  await shot('1-diff-antes');

  for (let i = 0; i < 3; i++) {
    await tab('Tablero').click().catch(() => {});
    await page.waitForTimeout(400);
    if (i === 0) await shot('2-otra-pestana');
    await tab('Diff ·').click();
    await page.waitForTimeout(500);
  }
  const after = await scrolls();
  const openAfter = await page.locator('details.diff-card').evaluateAll(els => els.map(e => e.open));
  await shot('3-diff-despues');
  assert(JSON.stringify(after) === JSON.stringify(before), `el scroll cambió: antes ${before}, después ${after}`);
  assert(JSON.stringify(openAfter) === JSON.stringify(openBefore), `los plegados cambiaron: ${openBefore} → ${openAfter}`);
  console.log('tarjetas al volver:', JSON.stringify(await names()));
  step(`la pestaña Diff conserva scroll ([${before}] → [${after}]) y plegados al cambiar de pestaña`);

  assert(problems.length === 0, 'errores de consola: ' + problems.join(' | '));
  step('sin errores de consola');
  await browser.close();
})().catch(e => { console.error('✘', e.message); process.exit(1); });

function execGit(wt, args) { require('node:child_process').execFileSync('git', ['-C', wt, ...args]); }

// end2end/go/summaries.e2e.cjs
// Go-mode e2e of the work summaries screen: the range starts on the current week (Monday to Friday), the preview lists
// the tasks of the range, generating writes a file without running an agent, the summary block switch starts off and
// persists, and a task row opens the notes of the task in another dock tab. Screenshots go to $SMOKE_SCREENSHOT_DIR.

const path = require('path');
const { execFileSync } = require('child_process');
const goTasks = require('./tasks_actions.e2e.cjs').helpers;

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

const shot = async (ctx, name) => {
  const dir = process.env.SMOKE_SCREENSHOT_DIR;
  if (dir) await ctx.screenshot(path.join(dir, `summaries_${name}.png`));
};

async function openSummaries(ctx) {
  await ctx.page.goto(`${ctx.base}/summaries`, { waitUntil: 'domcontentloaded' });
  await ctx.page.locator('[data-summaries]').first().waitFor({ timeout: 15000 });
  await ctx.page.locator('[data-summaries-section]').first().waitFor({ timeout: 15000 });
  await sleep(300);
}

// Writes the saved notes of a task straight into the server database, as a finish would have left them.
function seedNotes(taskID, points) {
  const worktrees = process.env.SMOKE_WORKTREES;
  if (!worktrees) throw new Error('falta SMOKE_WORKTREES (directorio de worktrees del servidor)');
  const db = path.join(path.dirname(worktrees), 'workspaces.db');
  execFileSync('python3', ['-I', '-c',
    'import sqlite3,sys; c=sqlite3.connect(sys.argv[1], timeout=15); '
      + 'c.execute("INSERT INTO task_key_points (task_id, points, updated_at) VALUES (?, ?, ?) '
      + 'ON CONFLICT (task_id) DO UPDATE SET points=excluded.points, updated_at=excluded.updated_at", '
      + '(sys.argv[3], sys.argv[2], "2026-12-16 10:00:00")); c.commit(); c.close()',
    db, points, taskID], { stdio: 'ignore' });
}

module.exports = {
  name: 'summaries',
  tests: [
    {
      name: 'resúmenes: el rango empieza en la semana actual, de lunes a viernes',
      fn: async (ctx) => {
        await goTasks.finishedTask(ctx, 'summaries');
        await openSummaries(ctx);
        const [from, to] = await ctx.page.evaluate(() => [
          document.querySelector('input[name="from"]').value,
          document.querySelector('input[name="to"]').value,
        ]);
        const day = (value) => new Date(`${value}T12:00:00`).getDay();
        ctx.assert(day(from) === 1, `la fecha inicial debe ser lunes (${from})`);
        ctx.assert(day(to) === 5, `la fecha final debe ser viernes (${to})`);
        ctx.assert((new Date(`${to}T12:00:00`) - new Date(`${from}T12:00:00`)) / 86400000 === 4, 'el rango debe durar cinco días');
        await shot(ctx, 'page');
      },
    },
    {
      name: 'resúmenes: generar crea el fichero y aparece en la lista',
      fn: async (ctx) => {
        await openSummaries(ctx);
        await ctx.page.locator('[data-summaries-generate]').click();
        await ctx.page.locator('[data-summaries-file]').first().waitFor({ timeout: 20000 });
        await sleep(300);
        const text = await ctx.page.locator('[data-summaries-file]').first().innerText();
        ctx.assert(/summary-\d{4}-\d{2}-\d{2}_\d{4}-\d{2}-\d{2}\.md/.test(text), `el fichero generado no aparece (${text})`);
        await shot(ctx, 'generated');
        await ctx.page.getByRole('button', { name: /Ver PDF/ }).first().click();
        await ctx.page.locator('[data-summaries-pdf]').first().waitFor({ timeout: 15000 });
        await sleep(800);
        await shot(ctx, 'viewer');
      },
    },
    {
      name: 'resúmenes: el interruptor del bloque del agente empieza desactivado y persiste al activarlo',
      fn: async (ctx) => {
        const box = () => ctx.page.locator('#summaries-capture-setting input[name="enabled"]');
        const toggle = async (checked) => {
          await Promise.all([
            ctx.page.waitForResponse((res) => res.url().includes('/summaries/settings') && res.request().method() === 'POST'),
            box().setChecked(checked),
          ]);
        };
        await openSummaries(ctx);
        await box().waitFor({ timeout: 15000 });
        ctx.assert((await box().isChecked()) === false, 'el interruptor debe estar desactivado por defecto');
        await shot(ctx, 'settings');

        await toggle(true);
        await ctx.page.reload({ waitUntil: 'domcontentloaded' });
        await openSummaries(ctx);
        await box().waitFor({ timeout: 15000 });
        ctx.assert((await box().isChecked()) === true, 'el interruptor activado debe persistir al recargar');

        // Restore the default, so the next scenarios see the switch off.
        await toggle(false);
      },
    },
    {
      name: 'resúmenes: una fila abre las notas de la tarea en otra pestaña del dock',
      fn: async (ctx) => {
        const task = await goTasks.finishedTask(ctx, 'notes');
        seedNotes(task.id, '- Adds the login form\n- Wires the session');
        await openSummaries(ctx);
        const link = ctx.page.locator(`[data-summaries-task] a[data-dock-link][href="/summaries/notes/${task.id}"]`);
        await link.waitFor({ timeout: 15000 });
        ctx.assert((await link.evaluate((el) => el.tagName)) === 'A', 'la fila debe ser un enlace accesible por teclado');

        // The switch is off (default): the summary is built from the request, never from the seeded notes.
        await ctx.page.locator('[data-summaries-generate]').click();
        await ctx.page.locator('#summaries-job').getByText(/Resumen generado/).first().waitFor({ timeout: 20000 });
        const fileName = (await ctx.page.locator('[data-summaries-file]').first().innerText()).match(/summary-\d{4}-\d{2}-\d{2}_\d{4}-\d{2}-\d{2}\.md/)[0];
        const markdown = await (await ctx.page.request.get(`${ctx.base}/summaries/files/${fileName}/md`)).text();
        ctx.assert(markdown.includes(task.prompt), 'con el interruptor apagado el resumen usa la petición de la tarea');
        ctx.assert(!markdown.includes('Adds the login form'), 'con el interruptor apagado no se usan las notas guardadas');

        await link.click();

        const notes = ctx.page.locator('[data-summaries-notes]').first();
        await notes.waitFor({ state: 'visible', timeout: 15000 });
        const bullets = await ctx.page.locator('[data-summaries-notes] [data-summaries-note]').allInnerTexts();
        ctx.assert(JSON.stringify(bullets) === JSON.stringify(['Adds the login form', 'Wires the session']), `las notas no coinciden (${JSON.stringify(bullets)})`);
        await sleep(300);
        await shot(ctx, 'notes');
      },
    },
  ],
};

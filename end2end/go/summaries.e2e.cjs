// end2end/go/summaries.e2e.cjs
// Go-mode e2e of the work summaries screen: the range starts on the current week (Monday to Friday), the preview lists
// the tasks of the range, the agent switch starts off and persists, and generating with it off writes a file that lists each task with its
// original request only, without running an agent. Screenshots go to $SMOKE_SCREENSHOT_DIR.

const path = require('path');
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
        await ctx.page.locator('[data-summaries-file]').first().waitFor({ timeout: 30000 });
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
      name: 'resúmenes: el interruptor del agente empieza desactivado, persiste y sin él el fichero solo lista la petición',
      fn: async (ctx) => {
        const box = () => ctx.page.locator('#summaries-capture-setting input[name="enabled"]');
        const toggle = async (checked) => {
          await Promise.all([
            ctx.page.waitForResponse((res) => res.url().includes('/summaries/settings') && res.request().method() === 'POST'),
            box().setChecked(checked),
          ]);
        };
        const task = await goTasks.finishedTask(ctx, 'entries');
        await openSummaries(ctx);
        await box().waitFor({ timeout: 15000 });
        ctx.assert((await box().isChecked()) === false, 'el interruptor debe estar desactivado por defecto');
        ctx.assert((await ctx.page.locator('[data-summaries-task] a').count()) === 0, 'las filas ya no abren una pestaña de notas');
        await shot(ctx, 'settings');

        await ctx.page.locator('[data-summaries-generate]').click();
        await ctx.page.locator('#summaries-job').getByText(/Resumen generado/).first().waitFor({ timeout: 30000 });
        const fileName = (await ctx.page.locator('[data-summaries-file]').first().innerText()).match(/summary-\d{4}-\d{2}-\d{2}_\d{4}-\d{2}-\d{2}\.md/)[0];
        const markdown = await (await ctx.page.request.get(`${ctx.base}/summaries/files/${fileName}/md`)).text();
        ctx.assert(/^Request: .+$/m.test(markdown), 'cada tarea lleva una línea "Request:"');
        ctx.assert(markdown.includes(task.prompt.split('\n')[0]), 'sin agente se lista la petición original');
        ctx.assert(!/^Solution:|Solution not available/m.test(markdown), 'sin agente no hay línea de solución');

        await toggle(true);
        await ctx.page.reload({ waitUntil: 'domcontentloaded' });
        await openSummaries(ctx);
        await box().waitFor({ timeout: 15000 });
        ctx.assert((await box().isChecked()) === true, 'el interruptor activado debe persistir al recargar');

        // Restore the default, so the next scenarios see the switch off.
        await toggle(false);
      },
    },
  ],
};

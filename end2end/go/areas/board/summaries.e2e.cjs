// end2end/go/areas/board/summaries.e2e.cjs
// Go-mode e2e of the work summaries screen: the range starts on the current week (Monday to Friday), the preview lists
// the tasks of the range, the agent switch starts off and persists, and generating with it off writes a file that lists each task with its
// original request only, without running an agent. Screenshots go to $SMOKE_SCREENSHOT_DIR.

const path = require('path');
const goTasks = require('../task_actions/tasks_actions.e2e.cjs').helpers;

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
// Longest wait for the agent of one test. It must stay under the per-test limit (180 s, IWF_E2E_TEST_TIMEOUT_MS), or the runner
// cuts the test before its own assertion names what did not happen.
const AGENT_WAIT_MS = 150000;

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

// The range of the form is the work week, Monday to Friday: a task finished on a Saturday or a Sunday is outside it. When the
// range ends before today, its end moves to today, so the task of this run is in the summary on any day of the week.
async function rangeReachesToday(ctx) {
  const now = new Date();
  const pad = (n) => String(n).padStart(2, '0');
  const today = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
  const to = ctx.page.locator('input[name="to"]');
  if ((await to.inputValue()) < today) await to.fill(today);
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
      name: 'resúmenes: en móvil nada se desborda y los botones de cada resumen se ven',
      fn: async (ctx) => {
        const desktop = ctx.page.viewportSize();
        await ctx.page.setViewportSize({ width: 390, height: 844 });
        try {
          await openSummaries(ctx);
          await ctx.page.locator('[data-summaries-file]').first().waitFor({ timeout: 15000 });
          await sleep(300);
          const overflow = await ctx.page.evaluate(() => {
            const root = document.querySelector('[data-summaries]');
            const scroller = root.querySelector('.overflow-y-auto');
            return scroller.scrollWidth - scroller.clientWidth;
          });
          ctx.assert(overflow <= 1, `la pantalla se desborda ${overflow}px en móvil`);
          const file = ctx.page.locator('[data-summaries-file]').first();
          const width = (await ctx.page.viewportSize()).width;
          for (const control of await file.locator('button, a').all()) {
            const box = await control.boundingBox();
            ctx.assert(box && box.x >= 0 && box.x + box.width <= width + 0.5, 'un botón del resumen queda fuera de la pantalla');
          }
          await shot(ctx, 'mobile');
          await file.scrollIntoViewIfNeeded();
          await shot(ctx, 'mobile_files');
        } finally {
          await ctx.page.setViewportSize(desktop);
        }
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

        await rangeReachesToday(ctx);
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
    {
      name: 'resúmenes: con el agente activado se elige agente y modelo, y la elección persiste',
      fn: async (ctx) => {
        const card = ctx.page.locator('#summaries-capture-setting');
        const box = () => card.locator('input[name="enabled"]');
        // The card is swapped by htmx once the answer arrives: wait for it to settle before the next change.
        const post = async (action) => {
          await Promise.all([
            ctx.page.waitForResponse((res) => res.url().includes('/summaries/settings') && res.request().method() === 'POST'),
            action(),
          ]);
          await sleep(400);
        };
        await openSummaries(ctx);
        await box().waitFor({ timeout: 15000 });
        ctx.assert((await card.locator('select').count()) === 0, 'con el agente desactivado no hay selectores');

        await post(() => box().setChecked(true));
        const runtime = () => card.locator('select[name="runtime"]');
        const model = () => card.locator('select[name="model"]');
        await runtime().waitFor({ timeout: 10000 });
        ctx.assert(await model().isDisabled(), 'sin agente elegido el modelo está desactivado');
        const runtimes = await runtime().locator('option').evaluateAll((options) => options.map((option) => option.value).filter(Boolean));
        ctx.assert(runtimes.length > 0, 'el servidor debe ofrecer al menos un agente instalado');
        await shot(ctx, 'agent_picker');

        await post(() => runtime().selectOption(runtimes[0]));
        ctx.assert((await runtime().inputValue()) === runtimes[0], 'el agente elegido queda seleccionado');
        await card.locator('select[name="model"]:not([disabled])').waitFor({ timeout: 10000 });
        ctx.assert(!(await model().isDisabled()), 'con agente elegido el modelo se puede elegir');
        await ctx.page.waitForFunction(() => document.querySelectorAll('#summaries-capture-setting select[name="model"] option').length > 1, null, { timeout: 5000 }).catch(() => {});
        const models = await model().locator('option').evaluateAll((options) => options.map((option) => option.value).filter(Boolean));
        if (models.length > 0) {
          await post(() => model().selectOption(models[0]));
          ctx.assert((await model().inputValue()) === models[0], 'el modelo elegido queda seleccionado');
        }
        // The effort select is disabled for a runtime without levels; otherwise it offers the first one.
        const thinking = () => card.locator('select[name="thinking"]');
        const levels = await thinking().locator('option').evaluateAll((options) => options.map((option) => option.value).filter(Boolean));
        if (levels.length > 0) {
          ctx.assert(!(await thinking().isDisabled()), 'con niveles de esfuerzo el selector se puede elegir');
          await post(() => thinking().selectOption(levels[0]));
          ctx.assert((await thinking().inputValue()) === levels[0], 'el esfuerzo elegido queda seleccionado');
        }
        await shot(ctx, 'agent_picked');

        await ctx.page.reload({ waitUntil: 'domcontentloaded' });
        await openSummaries(ctx);
        await runtime().waitFor({ timeout: 15000 });
        ctx.assert((await runtime().inputValue()) === runtimes[0], 'el agente persiste al recargar');
        if (models.length > 0) ctx.assert((await model().inputValue()) === models[0], 'el modelo persiste al recargar');
        if (levels.length > 0) ctx.assert((await thinking().inputValue()) === levels[0], 'el esfuerzo persiste al recargar');

        // Changing the agent drops a model and an effort that belong to the previous one; restore the defaults for the next scenarios.
        await post(() => runtime().selectOption(''));
        ctx.assert((await model().inputValue()) === '', 'sin agente tampoco hay modelo');
        ctx.assert((await thinking().inputValue()) === '', 'sin agente tampoco hay esfuerzo');
        await post(() => box().setChecked(false));
      },
    },
    {
      name: 'resúmenes: al generar con el agente activado se ejecuta el agente, el modelo y el esfuerzo elegidos',
      fn: async (ctx) => {
        // One budget for the whole test: both generations share it, so the agent waits end before the test limit does.
        const deadline = Date.now() + AGENT_WAIT_MS;
        const card = ctx.page.locator('#summaries-capture-setting');
        const post = async (action) => {
          await Promise.all([
            ctx.page.waitForResponse((res) => res.url().includes('/summaries/settings') && res.request().method() === 'POST'),
            action(),
          ]);
          await sleep(400);
        };
        const optionValues = (name) => card.locator(`select[name="${name}"] option`).evaluateAll((options) => options.map((option) => option.value).filter(Boolean));
        let previous;
        // Generates the summary of the current week and returns the Solution line of its first task.
        const generate = async () => {
          // The task of this run finished today: the range must reach today, or the agent is never asked to write its solution.
          await rangeReachesToday(ctx);
          await ctx.page.locator('[data-summaries-generate]').click();
          await ctx.page.locator('#summaries-job').getByText(/Resumen generado/).first().waitFor({ timeout: Math.max(1000, Math.min(60000, deadline - Date.now())) });
          // The file of this generation is named after the range of the form (summary-<from>_<to>.md). The list can show another
          // file first (a range that ends today, from an earlier scenario), so the name is not read from the list.
          const [from, to] = await ctx.page.evaluate(() => [
            document.querySelector('input[name="from"]').value,
            document.querySelector('input[name="to"]').value,
          ]);
          const name = `summary-${from}_${to}.md`;
          // The status of the previous run stays on screen until the new one starts: read the file until it is rewritten. The job
          // calls the agent once per task of the range (every task of the shard so far), so under load it can take minutes: the read
          // waits until the test's budget (AGENT_WAIT_MS) ends, not the 60 s of the status above, which the previous run can satisfy
          // before the new job has started. When the budget ends first, the assertion below names it.
          let line;
          while (Date.now() < deadline) {
            const markdown = await (await ctx.page.request.get(`${ctx.base}/summaries/files/${name}/md`)).text();
            line = markdown.split('\n').find((text) => text.includes('SUMMARY-AGENT'));
            if (line !== undefined && line !== previous) break;
            await sleep(500);
          }
          ctx.assert(line !== undefined && line !== previous, `el agente debe escribir la solución de la tarea en ${AGENT_WAIT_MS / 1000} s (${name})`);
          previous = line;
          return line;
        };
        await goTasks.finishedTask(ctx, 'agentargs');
        await openSummaries(ctx);
        await post(() => card.locator('input[name="enabled"]').setChecked(true));

        // Without a choice the workspace default runs: the launch carries neither model nor effort.
        const byDefault = await generate();
        ctx.assert(!byDefault.includes('--model') && !byDefault.includes('--thinking'), `sin elección no hay modelo ni esfuerzo (${byDefault})`);

        // With an agent, a model and an effort chosen, the session is launched with them.
        const runtimes = await optionValues('runtime');
        const chosen = runtimes.includes('gentle-shell') ? 'gentle-shell' : runtimes[0];
        await post(() => card.locator('select[name="runtime"]').selectOption(chosen));
        await card.locator('select[name="model"]:not([disabled])').waitFor({ timeout: 10000 });
        const models = await optionValues('model');
        const levels = await optionValues('thinking');
        ctx.assert(models.length > 0 && levels.length > 0, 'el agente falso ofrece modelos y niveles de esfuerzo');
        await post(() => card.locator('select[name="model"]').selectOption(models[0]));
        await post(() => card.locator('select[name="thinking"]').selectOption(levels[0]));
        const modelId = models[0].split('/').slice(1).join('/');
        const chosenLine = await generate();
        ctx.assert(chosenLine.includes(`--model ${modelId}`), `el modelo elegido llega al agente (${chosenLine})`);
        ctx.assert(chosenLine.includes(`--thinking ${levels[0]}`), `el esfuerzo elegido llega al agente (${chosenLine})`);
        await shot(ctx, 'agent_generated');

        // Restore the defaults for the next scenarios.
        await post(() => card.locator('select[name="runtime"]').selectOption(''));
        await post(() => card.locator('input[name="enabled"]').setChecked(false));
      },
    },
    {
      name: 'resúmenes: eliminar pide confirmación, borra el fichero y lo quita de la lista',
      fn: async (ctx) => {
        await goTasks.finishedTask(ctx, 'delete');
        await openSummaries(ctx);
        await ctx.page.locator('[data-summaries-generate]').click();
        const file = ctx.page.locator('[data-summaries-file]').first();
        await file.waitFor({ timeout: 30000 });
        const fileName = (await file.innerText()).match(/summary-\d{4}-\d{2}-\d{2}_\d{4}-\d{2}-\d{2}\.md/)[0];
        const del = () => ctx.page.locator(`#summary-${fileName.replace(/\./g, '\\.')} [data-summaries-delete]`);

        // The confirmation is an in-page dialog; manual mode leaves the answer to the test. Cancelling keeps the file.
        await ctx.setConfirmDialog('manual');
        const dialog = ctx.page.locator('dialog[data-confirm-dialog][open]');
        await del().click();
        await dialog.waitFor({ timeout: 10000 });
        ctx.assert((await dialog.innerText()).includes(fileName), 'la confirmación debe nombrar el resumen');
        await dialog.getByRole('button', { name: 'Cancelar' }).click();
        await dialog.waitFor({ state: 'detached', timeout: 5000 });
        await sleep(500);
        ctx.assert((await ctx.page.request.get(`${ctx.base}/summaries/files/${fileName}/md`)).status() === 200, 'cancelar no debe borrar el fichero');

        // Accepting removes it from the list and from disk.
        await del().click();
        await dialog.waitFor({ timeout: 10000 });
        await Promise.all([
          ctx.page.waitForResponse((res) => res.request().method() === 'DELETE' && res.url().endsWith(`/summaries/files/${fileName}`)),
          dialog.getByRole('button', { name: 'Confirmar' }).click(),
        ]);
        await sleep(500);
        ctx.assert((await ctx.page.locator(`[data-summaries-file]:has-text("${fileName}")`).count()) === 0, 'el resumen eliminado no debe seguir en la lista');
        ctx.assert((await ctx.page.request.get(`${ctx.base}/summaries/files/${fileName}/md`)).status() === 404, 'el fichero eliminado debe dar 404');
        await shot(ctx, 'deleted');
      },
    },
  ],
};

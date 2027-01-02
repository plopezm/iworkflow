// end2end/go/areas/task_lifecycle/task_subagents.e2e.cjs
// Go-mode e2e of the subagents of a task: the Subagents entry of the actions opens the team as a tab of the central dock, with one card per subagent, and pressing a card opens that
// subagent in a tab of its own, with its info on top and its log below. The fake agent publishes the gentle-agents
// widget when its prompt starts with "subagents-team" (tests/fixtures/fake_agent.py). Each test saves screenshots in
// SMOKE_SCREENSHOT_DIR. The suite runs in Spanish.

const fs = require('fs');
const path = require('path');
const { helpers } = require('../task_actions/tasks_actions.e2e.cjs');

const { liveTask, openActions, sleep } = helpers;
const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || path.join(TMP, `task-subagents-shots-${tag}`);

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  const file = path.join(SHOTS, `${name}.png`);
  await ctx.page.screenshot({ path: file, fullPage: false });
  console.log(`  📸 ${file}`);
  return file;
}

// A live task whose agent launched a team of two subagents, with the team open as a tab of the dock.
async function taskWithTeam(ctx, key) {
  const t = await liveTask(ctx, key.startsWith('subagents-team') ? key : `subagents-team-${key}`);
  await openActions(ctx);
  await ctx.page.getByRole('button', { name: /Subagentes/ }).first().click();
  await ctx.page.locator('[id^="task-subagents-body"]').first().waitFor({ state: 'visible', timeout: 15000 });
  ctx.assert(await ctx.page.locator('[data-dock-tab-button]').filter({ hasText: 'Subagentes' }).count() === 1, 'el equipo es una pestaña normal del panel central');
  await ctx.page.locator('a[data-dock-path$="/subagents/sub-run"]').first().waitFor({ timeout: 20000 });
  return t;
}

module.exports = {
  name: 'task_subagents',
  tests: [
    {
      name: 'subagents: Subagentes abre una pestaña del panel central con el equipo como tarjetas, sin log al lado',
      fn: async (ctx) => {
        await taskWithTeam(ctx, 'list');
        const page = ctx.page;
        await page.getByText('gentle-ai-explore · map chest-reading integration points').first().waitFor({ timeout: 10000 });
        await page.getByText('gentle-ai-verify').first().waitFor({ timeout: 10000 });
        ctx.assert(await page.getByText('Encontre tres puntos de integracion.').count() === 0, 'el log no debe mostrarse en la lista');
        ctx.assert(await page.locator('[id^="task-tabs"] [role="tab"]', { hasText: 'Subagentes' }).count() === 0, 'ya no hay una pestaña Subagentes dentro de la tarea');
        // The cards do not overflow the tab.
        const overflow = await page.evaluate(() => {
          const body = document.querySelector('[id^="task-subagents-body"]');
          return body.scrollWidth - body.clientWidth;
        });
        ctx.assert(overflow <= 1, `la lista se desborda ${overflow}px`);
        await shot(ctx, 'subagents-1-team-tab');
      },
    },
    {
      name: 'subagents: pulsar una tarjeta abre una pestaña propia con la info arriba y el log debajo',
      fn: async (ctx) => {
        await taskWithTeam(ctx, 'open');
        const page = ctx.page;
        const before = await page.locator('[data-dock-tab-button]').count();
        await page.locator('a[data-dock-path$="/subagents/sub-run"]').first().click();
        const body = page.locator('[id^="subagent-log-body"]').first();
        await body.waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert(await page.locator('[data-dock-tab-button]').count() === before + 1, 'debe abrirse exactamente una pestaña nueva');
        await page.getByText('Encontre tres puntos de integracion.').first().waitFor({ timeout: 10000 });
        await body.getByText('Ejecutando').first().waitFor({ timeout: 10000 });
        await body.getByText('gentle-agents: requested tools missing in child: codegraph').first().waitFor({ timeout: 10000 });
        await body.getByText('Explora el codigo y mapea los puntos de integracion.').first().waitFor({ state: 'attached', timeout: 10000 });
        // The info (status badge) is above the log, and the log uses the width of the tab, not a side panel.
        const geometry = await page.evaluate(() => {
          const root = document.querySelector('[id^="subagent-log-body"]');
          const badge = [...root.querySelectorAll('.badge')][0].getBoundingClientRect();
          const log = [...root.querySelectorAll('p')].find((p) => p.textContent.includes('Encontre tres')).getBoundingClientRect();
          return { badgeBottom: badge.bottom, logTop: log.top, rootWidth: root.getBoundingClientRect().width, logWidth: log.width, overflow: root.scrollWidth - root.clientWidth };
        });
        ctx.assert(geometry.badgeBottom <= geometry.logTop, 'la info debe estar encima del log');
        ctx.assert(geometry.overflow <= 1, `la pestaña se desborda ${geometry.overflow}px`);
        await shot(ctx, 'subagents-2-tab-info-and-log');
        // A tool call opens to its arguments and output inside the tab.
        await body.locator('details', { hasText: 'grep' }).first().locator('summary').click();
        await page.getByText('linea 39 del resultado').first().waitFor({ state: 'attached', timeout: 10000 });
        await shot(ctx, 'subagents-3-tab-tool-open');
      },
    },
    {
      name: 'subagents: abrir la misma tarjeta otra vez activa la pestaña existente y cada subagente tiene la suya',
      fn: async (ctx) => {
        await taskWithTeam(ctx, 'reuse');
        const page = ctx.page;
        await page.locator('a[data-dock-path$="/subagents/sub-run"]').first().click();
        await page.locator('[id^="subagent-log-body"]').first().waitFor({ state: 'visible', timeout: 15000 });
        const withOne = await page.locator('[data-dock-tab-button]').count();
        // Back to the team tab, the same card again: no duplicate tab.
        const teamTab = page.locator('[data-dock-tab-button]').filter({ hasText: 'Subagentes' }).first();
        await teamTab.click();
        await page.locator('a[data-dock-path$="/subagents/sub-run"]').first().waitFor({ state: 'visible', timeout: 10000 });
        await page.locator('a[data-dock-path$="/subagents/sub-run"]').first().click();
        await sleep(500);
        ctx.assert(await page.locator('[data-dock-tab-button]').count() === withOne, 'no debe duplicarse la pestaña del mismo subagente');
        // The failed subagent opens its own tab with its error.
        await teamTab.click();
        await page.locator('a[data-dock-path$="/subagents/sub-fail"]').first().click();
        const failedLog = page.locator('[id^="subagent-log-body"]:visible').first();
        await failedLog.getByText('Fallido').first().waitFor({ timeout: 15000 });
        ctx.assert(await page.locator('[data-dock-tab-button]').count() === withOne + 1, 'el segundo subagente abre su propia pestaña');
        await failedLog.getByText('permission denied').first().waitFor({ timeout: 10000 });
        await shot(ctx, 'subagents-4-failed-tab');
      },
    },
    {
      name: 'subagents: la pestaña propia se refresca sola con la actividad y conserva lo abierto',
      fn: async (ctx) => {
        const t = await taskWithTeam(ctx, 'refresh');
        const page = ctx.page;
        await page.locator('a[data-dock-path$="/subagents/sub-run"]').first().click();
        const body = page.locator('[id^="subagent-log-body"]').first();
        await body.waitFor({ state: 'visible', timeout: 15000 });
        await body.locator('details', { hasText: 'grep' }).first().locator('summary').click();
        await page.waitForFunction(() => {
          const view = document.querySelector('[id^="subagent-log-body"]');
          return view !== null && view['htmx-internal-data'] !== undefined;
        }, null, { timeout: 10000 });
        const refresh = page.waitForResponse((r) => r.url().includes(`/tasks/${t.id}/subagent-log/sub-run`));
        let refreshed = false;
        refresh.then(() => { refreshed = true; }, () => {});
        for (let attempt = 0; !refreshed && attempt < 40; attempt += 1) {
          await page.evaluate((taskId) => {
            document.body.dispatchEvent(new CustomEvent('sse:activity', { bubbles: true, detail: { data: taskId } }));
          }, t.id);
          await page.waitForTimeout(500);
        }
        await refresh;
        await sleep(300);
        ctx.assert(await body.isVisible(), 'la pestaña sigue en pantalla tras el refresco');
        const open = await body.locator('details[open]', { hasText: 'grep' }).count();
        ctx.assert(open === 1, 'el refresco con morph conserva abierta la llamada que el usuario abrió');
      },
    },
  ],
};

// end2end/go/areas/diff_git/diff_projects_header.e2e.cjs

// the project can be changed without scrolling back up, and the file tree sits below them. Screenshots go to
// SMOKE_SCREENSHOT_DIR as diff-header-NN-*.png.
const fs = require('fs');
const path = require('path');
const H = require('../../_task_creation_helpers.cjs');
const { finishedTask, openActions } = require('../task_actions/tasks_actions.e2e.cjs').helpers;

const { CREATE, projectBranch } = H;

async function worktreeOf(repo) {
  const end = Date.now() + 30000;
  for (;;) {
    const found = H.taskWorktreesOf(repo.dir);
    if (found.length) return found[0];
    if (Date.now() > end) throw new Error(`no hay worktree de la tarea en ${repo.dir}`);
    await H.sleep(300);
  }
}

const lines = (tag) => Array.from({ length: 300 }, (_, i) => `${tag} linea ${i}`).join('\n') + '\n';

async function startMultiTask(ctx, label) {
  const primary = await H.registerRepo(ctx, `${label}-main`);
  const extra = await H.registerRepo(ctx, `${label}-develop`, { develop: true });
  await H.openCreate(ctx, primary);
  const idExtra = await H.workspaceId(ctx, extra.name);
  ctx.assert(idExtra, `el proyecto adicional ${extra.name} no aparece`);
  await H.openPicker(ctx);
  await ctx.page.locator(`${CREATE} [data-related-filter]`).fill(extra.name);
  await H.chooseMode(ctx, idExtra, 'edit');
  await ctx.page.locator(`${CREATE} [data-related-filter]`).fill('');
  await H.closePicker(ctx);
  await H.branchCombo(ctx, idExtra).waitFor({ state: 'visible', timeout: 10000 });
  await projectBranch(ctx, idExtra).locator('option[value="develop"]').waitFor({ state: 'attached', timeout: 10000 });
  await H.pickBranch(ctx, idExtra, 'develop');
  const title = `${label}-${H.tag}`;
  await H.fillCreate(ctx, title, `${label} prompt ${H.tag}`, true);
  await H.submitCreate(ctx);
  const id = await H.taskIdByTitle(ctx, title);
  await H.cardOutOfBacklog(ctx, id, title);
  return { id, primary, extra, primaryWt: await worktreeOf(primary), extraWt: await worktreeOf(extra) };
}

// The multi-project task is created once, by the first test, and reused by the next ones (the server keeps it).
let shared = null;

module.exports = {
  name: 'diff_projects_header',
  tests: [
    {
      name: 'la barra de proyectos del diff queda acoplada arriba y cada proyecto recuerda su scroll',
      fn: async (ctx) => {
        const s = await startMultiTask(ctx, 'diffloat');
        shared = s;
        fs.writeFileSync(path.join(s.primaryWt.path, 'README.md'), 'hola\n' + lines('principal'));
        fs.writeFileSync(path.join(s.primaryWt.path, 'otro.txt'), lines('otro'));
        fs.writeFileSync(path.join(s.extraWt.path, 'extra.txt'), lines('extra'));
        await H.finishTask(ctx, s.id);

        await ctx.goto(`/tasks/${s.id}/diff`);
        const tabs = ctx.page.locator('.diff-projects:visible').first();
        await tabs.waitFor({ timeout: 20000 });
        const links = tabs.locator('a');
        ctx.assert((await links.count()) === 2, 'debería haber una pestaña por proyecto');
        ctx.assert((await tabs.evaluate((el) => getComputedStyle(el).position)) === 'sticky', 'las pestañas no son sticky');
        await ctx.page.locator('details.diff-card:visible').first().waitFor({ timeout: 20000 });
        await H.shot(ctx, 'diff-header-01-top.png');

        // Scroll everything scrollable around the tabs (window and any scrolling ancestor).
        const scrollAll = () => tabs.evaluate((el) => {
          for (let n = el.parentElement; n; n = n.parentElement) if (n.scrollHeight > n.clientHeight + 50) n.scrollTop = n.scrollHeight;
          window.scrollTo(0, document.body.scrollHeight);
        });
        const topBefore = Math.round((await tabs.boundingBox()).y);
        await scrollAll();
        await ctx.page.waitForTimeout(400);
        const box = await tabs.boundingBox();
        const vp = ctx.page.viewportSize();
        ctx.assert(box && box.y >= 0 && box.y < 40 && box.y + box.height < vp.height, `las pestañas no quedan visibles al hacer scroll (y=${box && box.y})`);
        console.log(`  pestañas: y antes=${topBefore}, y tras scroll=${Math.round(box.y)}`);
        await H.shot(ctx, 'diff-header-02-scrolled-pinned.png');

        // The scroller of the diff: the nearest ancestor that scrolls.
        const scrollTop = () => tabs.evaluate((el) => {
          for (let n = el.parentElement; n; n = n.parentElement) {
            if (/auto|scroll/.test(getComputedStyle(n).overflowY) && n.scrollHeight > n.clientHeight) return Math.round(n.scrollTop);
          }
          return 0;
        });
        const setScroll = (top) => tabs.evaluate((el, top) => {
          for (let n = el.parentElement; n; n = n.parentElement) {
            if (/auto|scroll/.test(getComputedStyle(n).overflowY) && n.scrollHeight > n.clientHeight) { n.scrollTop = top; return; }
          }
        }, top);
        const goTo = async (index) => {
          const link = ctx.page.locator('.diff-projects:visible a').nth(index);
          await link.click();
          await ctx.page.locator('.diff-projects:visible a[aria-current]').nth(0).waitFor();
          await ctx.page.waitForFunction((i) => {
            const links = [...document.querySelectorAll('.diff-projects a')].filter((a) => a.offsetParent);
            return links[i] && links[i].hasAttribute('aria-current');
          }, index, { timeout: 15000 });
          await ctx.page.waitForTimeout(500);
        };

        // Project 1: scrolled to the end and with its first card folded.
        const scroll1 = await scrollTop();
        ctx.assert(scroll1 > 300, `el proyecto 1 no se desplazó (${scroll1})`);
        await setScroll(0);
        await ctx.page.locator('details.diff-card:visible summary').first().click();
        await ctx.page.waitForTimeout(200);
        await setScroll(scroll1);
        const folded1 = await ctx.page.locator('details.diff-card').evaluateAll((els) => els.map((e) => e.open));
        ctx.assert(folded1.includes(false), 'una tarjeta del proyecto 1 debería estar plegada');
        const before1 = await scrollTop();

        // Switch to project 2 from the scrolled position, without scrolling back up: it starts at the top.
        await goTo(1);
        await H.shot(ctx, 'diff-header-03-switched-project.png');
        ctx.assert((await scrollTop()) === 0, `el proyecto 2, no visitado, debería empezar arriba (${await scrollTop()})`);
        await ctx.page.locator('details.diff-card:visible summary', { hasText: 'extra.txt' }).first().waitFor({ timeout: 10000 });
        const scroll2 = 200;
        await setScroll(scroll2);
        const before2 = await scrollTop();
        ctx.assert(before2 > 100, `el proyecto 2 no se desplazó (${before2})`);

        // Back to project 1: same scroll and same folded card as it was left.
        await goTo(0);
        await H.shot(ctx, 'diff-header-04-back-to-project-1.png');
        const back1 = await scrollTop();
        ctx.assert(Math.abs(back1 - before1) <= 2, `el proyecto 1 no recuperó su scroll: antes ${before1}, ahora ${back1}`);
        const foldedBack1 = await ctx.page.locator('details.diff-card').evaluateAll((els) => els.map((e) => e.open));
        ctx.assert(JSON.stringify(foldedBack1) === JSON.stringify(folded1), `el proyecto 1 no recuperó sus plegados: ${folded1} → ${foldedBack1}`);

        // And project 2 keeps its own.
        await goTo(1);
        const back2 = await scrollTop();
        ctx.assert(Math.abs(back2 - before2) <= 2, `el proyecto 2 no recuperó su scroll: antes ${before2}, ahora ${back2}`);
        console.log(`  scroll p1: ${before1}→${back1}, p2: ${before2}→${back2}`);
        await H.shot(ctx, 'diff-header-05-back-to-project-2.png');
      },
    },
    {
      name: 'el árbol de archivos queda bajo la barra al hacer scroll, sin solaparse',
      fn: async (ctx) => {
        ctx.assert(shared, 'falta la tarea multiproyecto del primer test');
        await ctx.goto(`/tasks/${shared.id}/diff`);
        const bar = ctx.page.locator('.diff-projects:visible').first();
        await bar.waitFor({ timeout: 20000 });
        const sidebar = ctx.page.locator('[data-diff-sidebar]:visible').first();
        await sidebar.waitFor({ timeout: 20000 });
        await bar.evaluate((el) => {
          for (let n = el.parentElement; n; n = n.parentElement) if (n.scrollHeight > n.clientHeight + 50) n.scrollTop = n.scrollHeight;
        });
        await ctx.page.waitForTimeout(400);
        const b = await bar.boundingBox();
        const t = await sidebar.boundingBox();
        ctx.assert(t.y >= b.y + b.height - 1, `el árbol queda bajo la barra: barra termina en ${b.y + b.height}, árbol empieza en ${t.y}`);
        ctx.assert(Math.abs(b.x - (await ctx.page.locator('[data-dock-pane]:visible').first().boundingBox()).x) <= 1, 'la barra no está pegada al borde izquierdo');
        await H.shot(ctx, 'diff-header-06-tree-below-bar.png');
      },
    },
    {
      name: 'cambiar entre Dividido y Unificado conserva el proyecto y la barra',
      fn: async (ctx) => {
        ctx.assert(shared, 'falta la tarea multiproyecto del primer test');
        await ctx.goto(`/tasks/${shared.id}/diff`);
        const links = ctx.page.locator('.diff-projects:visible a');
        await links.first().waitFor({ timeout: 20000 });
        await links.nth(1).click();
        await ctx.page.waitForFunction(() => [...document.querySelectorAll('.diff-projects a')].filter((a) => a.offsetParent)[1]?.hasAttribute('aria-current'), null, { timeout: 15000 });
        const mode = ctx.page.locator('.diff-toolbar button.diff-segment[aria-pressed="false"]:visible').first();
        await mode.click();
        await ctx.page.waitForTimeout(800);
        ctx.assert(await ctx.page.locator('.diff-projects:visible').count() === 1, 'la barra de proyectos desapareció al cambiar de vista');
        const active = await ctx.page.locator('.diff-projects:visible a[aria-current]').evaluateAll((els) => els.map((e) => e.textContent.trim()));
        ctx.assert(active.length === 1 && (await links.nth(1).textContent()).trim() === active[0], `cambió el proyecto activo: ${active}`);
        await H.shot(ctx, 'diff-header-07-layout-switch.png');
      },
    },
    {
      name: 'en móvil la barra queda arriba y no desborda la página',
      fn: async (ctx) => {
        ctx.assert(shared, 'falta la tarea multiproyecto del primer test');
        await ctx.page.setViewportSize({ width: 390, height: 800 });
        await ctx.goto(`/tasks/${shared.id}/diff`);
        const bar = ctx.page.locator('.diff-projects:visible').first();
        await bar.waitFor({ timeout: 20000 });
        await bar.evaluate((el) => {
          for (let n = el.parentElement; n; n = n.parentElement) if (n.scrollHeight > n.clientHeight + 50) n.scrollTop = n.scrollHeight;
          window.scrollTo(0, document.body.scrollHeight);
        });
        await ctx.page.waitForTimeout(400);
        const box = await bar.boundingBox();
        ctx.assert(box && box.y >= 0 && box.y < 120 && box.x >= 0 && box.x + box.width <= 391, `la barra no cabe o no queda arriba en móvil: ${JSON.stringify(box)}`);
        ctx.assert(await ctx.page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), 'la página desborda en horizontal en móvil');
        await H.shot(ctx, 'diff-header-08-mobile.png');
        await ctx.page.setViewportSize({ width: 1440, height: 900 });
      },
    },
    {
      name: 'una tarea de un solo proyecto no muestra la barra de proyectos',
      fn: async (ctx) => {
        await finishedTask(ctx, 'diffsingle');
        await openActions(ctx);
        await ctx.page.locator('a[href$="/diff"]').first().click();
        await ctx.page.waitForURL(/\/tasks\/[0-9a-f-]{36}\/diff/, { timeout: 15000 });
        await ctx.page.locator('details.diff-card:visible').first().waitFor({ timeout: 20000 });
        ctx.assert(await ctx.page.locator('.diff-projects').count() === 0, 'una tarea de un solo proyecto no debería tener barra de proyectos');
        await H.shot(ctx, 'diff-header-09-single-project.png');
      },
    },
    {
      name: 'limpieza: descarta la tarea multiproyecto',
      fn: async (ctx) => {
        if (!shared) return;
        await ctx.goto(`/tasks/${shared.id}`);
        await H.discardFromActions(ctx);
      },
    },
  ],
};

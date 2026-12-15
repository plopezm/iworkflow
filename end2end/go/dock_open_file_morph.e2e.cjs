// end2end/go/dock_open_file_morph.e2e.cjs
// Regression: opening a file from the project tree must not reload the app nor replace the whole dock. The dock
// refreshes through idiomorph (`morph:outerHTML`), so the document is never navigated and the nodes of the dock
// that did not change (the group and its tab bar) keep their identity. Every check reads an observable effect:
// document requests, a JS marker living on the window, and DOM node identity across the open.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `dock-morph-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `uno ${prefix}\n`);
  fs.writeFileSync(path.join(dir, 'nota.txt'), `dos ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

async function registerWs(ctx, name, dir) {
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  const id = await ctx.page.evaluate((n) => {
    for (const card of document.querySelectorAll('article.card')) {
      if (!card.textContent.includes(n)) continue;
      const m = card.querySelector('a[href*="/workspaces/"]')?.href.match(/\/workspaces\/([0-9a-f-]{36})/);
      if (m) return m[1];
    }
    return null;
  }, name);
  ctx.assert(id, `no se pudo extraer el id del workspace "${name}"`);
  return id;
}

module.exports = {
  name: 'dock_open_file_morph',
  tests: [
    {
      name: 'abrir ficheros desde el explorador no recarga la app y el dock se actualiza por morph',
      fn: async (ctx) => {
        const dir = uniqueGitRepo('open');
        const id = await registerWs(ctx, `dock-morph-${tag}`, dir);
        await ctx.goto(`/workspaces/${id}`);
        const { page } = ctx;
        await page.getByRole('link', { name: 'README.md', exact: true }).first().waitFor({ timeout: 12000 });

        // Marker that a document navigation would wipe, and a log of every document request from now on.
        await page.evaluate(() => { window.__marker = 'alive'; });
        const documents = [];
        page.on('request', (r) => { if (r.resourceType() === 'document') documents.push(r.url()); });

        await page.getByRole('link', { name: 'README.md', exact: true }).first().click();
        await page.locator('.dock-tab', { hasText: 'README.md' }).waitFor({ timeout: 12000 });
        ctx.assert(documents.length === 0, `abrir un fichero navegó el documento: ${documents.join(', ')}`);
        ctx.assert((await page.evaluate(() => window.__marker)) === 'alive', 'la app se recargó al abrir el primer fichero');

        // The pane loads its content after the tab appears: wait for it before taking the baseline.
        // The loading placeholder already has children, so wait until it is gone and the real content is in.
        await page.waitForFunction(() => {
          const pane = document.querySelector('#dock [data-dock-pane][data-path*="README.md"]');
          return pane && pane.childElementCount > 0 && !pane.querySelector('[data-pane-loading]');
        });

        // Keep a handle on the group and its tab bar: a plain outerHTML swap of #dock would detach them.
        await page.evaluate(() => {
          window.__group = document.querySelector('#dock .dock-group');
          window.__bar = document.querySelector('#dock .dock-tabbar');
          window.__pane = document.querySelector('#dock [data-dock-pane][data-path*="README.md"]');
          window.__paneLoaded = window.__pane.childElementCount;
        });

        await page.getByRole('link', { name: 'nota.txt', exact: true }).first().click();
        await page.locator('.dock-tab', { hasText: 'nota.txt' }).waitFor({ timeout: 12000 });

        ctx.assert(documents.length === 0, `abrir el segundo fichero navegó el documento: ${documents.join(', ')}`);
        ctx.assert((await page.evaluate(() => window.__marker)) === 'alive', 'la app se recargó al abrir el segundo fichero');
        const kept = await page.evaluate(() => ({
          group: window.__group.isConnected && window.__group === document.querySelector('#dock .dock-group'),
          bar: window.__bar.isConnected,
          pane: window.__pane.isConnected && document.querySelector('#dock [data-dock-pane][data-path*="README.md"]') === window.__pane,
          paneContent: window.__pane.childElementCount === window.__paneLoaded && window.__paneLoaded > 0,
        }));
        ctx.assert(kept.group && kept.bar && kept.pane && kept.paneContent, `el dock se reemplazó o sus paneles se recrearon en vez de morphear (${JSON.stringify(kept)})`);
        ctx.assert((await page.locator('.dock-tab').count()) >= 2, 'las dos pestañas deben quedar abiertas');
      },
    },
      {
      name: 'cambiar de pestaña en un grupo no toca los paneles del otro grupo (sin parpadeo)',
      fn: async (ctx) => {
        const dir = uniqueGitRepo('two');
        const id = await registerWs(ctx, `dock-two-${tag}`, dir);
        await ctx.goto(`/workspaces/${id}`);
        const { page } = ctx;
        await page.getByRole('link', { name: 'README.md', exact: true }).first().click();
        await page.locator('.dock-tab', { hasText: 'README.md' }).waitFor({ timeout: 12000 });
        await page.getByRole('link', { name: 'nota.txt', exact: true }).first().click();
        await page.locator('.dock-tab', { hasText: 'nota.txt' }).waitFor({ timeout: 12000 });
        // Opening beside may already have split the dock; otherwise move the active tab to a second group on the right.
        if ((await page.locator('#dock .dock-group').count()) < 2) {
          await page.getByRole('button', { name: 'Opciones del grupo' }).first().click();
          await page.getByRole('button', { name: 'Mover pestaña a la derecha' }).click();
        }
        await page.waitForFunction(() => document.querySelectorAll('#dock .dock-group').length >= 2);
        await page.waitForFunction(() => {
          const pane = document.querySelectorAll('#dock .dock-group')[1]?.querySelector('[data-dock-pane]:not(.hidden)');
          return !!pane && pane.childElementCount > 0;
        });

        // Let the editors and the title handshakes (set_title) settle before observing.
        await page.waitForLoadState('networkidle');
        await page.waitForTimeout(1500);

        // Watch every pane of the second group: switching tabs in the first one must not mutate them at all.
        await page.evaluate(() => {
          const second = document.querySelectorAll('#dock .dock-group')[1];
          window.__mutations = [];
          window.__second = [...second.querySelectorAll('[data-dock-pane]')];
          const observer = new MutationObserver((records) => window.__mutations.push(...records.map((r) => r.type + ':' + (r.attributeName || ''))));
          for (const pane of window.__second) observer.observe(pane, { subtree: true, attributes: true, childList: true, characterData: true });
          window.__marker = 'alive';
        });
        const groups = await page.locator('#dock .dock-group').count();
        const first = page.locator('#dock .dock-group').first();
        const tabs = first.locator('.dock-tab');
        const count = await tabs.count();
        ctx.assert(count >= 2, `el primer grupo necesita al menos dos pestañas (tiene ${count})`);
        for (let i = 0; i < count; i += 1) {
          await tabs.nth(i).click();
          await page.waitForTimeout(400);
        }
        const result = await page.evaluate(() => ({
          mutations: window.__mutations,
          same: window.__second.every((p) => p.isConnected),
          marker: window.__marker,
        }));
        ctx.assert(result.marker === 'alive', 'la app se recargó al cambiar de pestaña');
        ctx.assert(result.same, 'los paneles del otro grupo se recrearon al cambiar de pestaña');
        ctx.assert(result.mutations.length === 0, `los paneles del otro grupo se tocaron: ${result.mutations.join(', ')}`);
      },
    },
  ],
};

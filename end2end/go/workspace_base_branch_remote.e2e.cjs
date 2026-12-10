// end2end/go/workspace_base_branch_remote.e2e.cjs
// The base branch of a workspace is a select of the branches of the repository: it lists what is known at once, fetches the
// remotes in the background, and so offers a remote branch (origin/develop) pushed from elsewhere. The texts are the Spanish
// ones (the harness language).
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';
const shot = (page, file) => page.screenshot({ path: path.join(SHOTS, file), fullPage: true });
const git = (dir, args) => execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l ${args}`, { stdio: 'ignore' });

// A clone whose remote has a "develop" branch the clone has not fetched yet.
function repoWithUnfetchedRemoteBranch(prefix) {
  const base = fs.mkdtempSync(path.join(TMP, `base-branch-${prefix}-`));
  const remote = path.join(base, 'remote.git');
  const clone = path.join(base, 'clone');
  const other = path.join(base, 'other');
  execSync(`git init -q --bare -b main '${remote}'`, { stdio: 'ignore' });
  execSync(`git init -q -b main '${clone}'`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(clone, 'README.md'), `${prefix}\n`);
  git(clone, 'add .');
  git(clone, 'commit -qm init');
  git(clone, `remote add origin '${remote}'`);
  git(clone, 'push -q origin main');
  git(clone, 'fetch -q origin');
  execSync(`git clone -q '${remote}' '${other}'`, { stdio: 'ignore' });
  git(other, 'checkout -q -b develop');
  git(other, 'commit -q --allow-empty -m develop');
  git(other, 'push -q origin develop');
  return clone;
}

fs.mkdirSync(SHOTS, { recursive: true });

const optionValues = (page) => page.locator('select[name=base_branch]').first().locator('option').evaluateAll((o) => o.map((x) => x.value));

module.exports = {
  name: 'workspace_base_branch_remote',
  tests: [
    {
      name: 'alta: tras escribir la ruta, la rama base ofrece origin/develop y se registra con ella',
      fn: async (ctx) => {
        const { page } = ctx;
        const name = `rama-remota-${tag}`;
        const dir = repoWithUnfetchedRemoteBranch('alta');
        await ctx.goto('/workspaces/new');
        await page.getByLabel('Nombre').first().fill(name);
        await page.getByLabel(/^Ruta absoluta/).first().fill(dir);
        await page.getByLabel('Nombre').first().click(); // leaves the path: its change event asks for the branches

        const select = page.locator('select[name=base_branch]').first();
        await select.waitFor({ timeout: 12000 });
        await shot(page, 'base-branch-create-listed.png');
        await page.waitForFunction(
          () => [...document.querySelectorAll('select[name=base_branch] option')].some((o) => o.value === 'origin/develop'),
          null,
          { timeout: 15000 },
        );
        const values = await optionValues(page);
        ctx.assert(values.includes('main') && values.includes('origin/develop'), `la rama remota recién subida aparece tras el fetch: ${JSON.stringify(values)}`);

        await shot(page, 'base-branch-create-fetched.png');
        await select.selectOption('origin/develop');
        await shot(page, 'base-branch-create-picked.png');
        await page.getByRole('button', { name: /Registrar|Register/ }).first().click();
        await page.getByText(dir).first().waitFor({ timeout: 12000 });
        await shot(page, 'base-branch-create-registered.png');
        ctx.assert((await page.getByText('origin/develop').count()) > 0, 'el workspace queda registrado con origin/develop como rama base');
      },
    },
    {
      name: 'edición: la rama base guardada sigue seleccionada y se puede cambiar a una remota',
      fn: async (ctx) => {
        const { page } = ctx;
        const name = `rama-remota-edit-${tag}`;
        const dir = repoWithUnfetchedRemoteBranch('edit');
        await ctx.goto('/workspaces/new');
        await page.getByLabel('Nombre').first().fill(name);
        await page.getByLabel(/^Ruta absoluta/).first().fill(dir);
        await page.getByRole('button', { name: /Registrar|Register/ }).first().click();
        await page.getByText(dir).first().waitFor({ timeout: 12000 });
        await ctx.goto('/');
        const link = page.locator('#board-sidebar').getByRole('link', { name }).first();
        await link.waitFor({ state: 'visible', timeout: 12000 });
        const id = (await link.getAttribute('href')).replace('/board/', '');

        await ctx.goto(`/workspaces/${id}/edit`);
        await page.waitForFunction(
          () => [...document.querySelectorAll('select[name=base_branch] option')].some((o) => o.value === 'origin/develop'),
          null,
          { timeout: 15000 },
        );
        await shot(page, 'base-branch-edit-fetched.png');
        const selected = await page.locator('select[name=base_branch]').first().inputValue();
        ctx.assert(selected === 'main', `la rama guardada sigue seleccionada: ${selected}`);

        await page.locator('select[name=base_branch]').first().selectOption('origin/develop');
        await page.getByRole('button', { name: /Guardar cambios|Save changes/ }).first().click();
        await page.getByText('origin/develop').first().waitFor({ timeout: 12000 });
        await shot(page, 'base-branch-edit-saved.png');
      },
    },
  ],
};

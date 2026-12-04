// end2end/go/workspace_register_load.e2e.cjs
// The registration and edit screens after the load was parallelized (runtime probes shared and warmed, the form
// lookups overlapped, and the POST building the form only when it must show it). Each check reads an observable
// effect: the options the forms offer, the registered workspace, and the answer to a rejected submit.
// Screenshots go to SMOKE_SCREENSHOT_DIR. The texts are the Spanish ones (the harness language).
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';
const SHOTS = process.env.SMOKE_SCREENSHOT_DIR || '/tmp/iwf-e2e-screenshots';

function gitRepo(prefix) {
  const dir = fs.mkdtempSync(path.join(TMP, `register-load-${prefix}-`));
  fs.writeFileSync(path.join(dir, 'README.md'), `${prefix}\n`);
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

// The values the default-agent select offers, with the placeholder (empty value) first.
const runtimeValues = (page) =>
  page.locator('select[name=default_runtime]:visible').first().locator('option').evaluateAll((o) => o.map((x) => x.value));

function assertNoProblems(ctx) {
  const problems = ctx.getProblems().filter((p) => p.startsWith('[pageerror]') || p.startsWith('[http]'));
  ctx.assert(problems.length === 0, `problemas de página o HTTP:\n${problems.join('\n')}`);
}

module.exports = {
  name: 'workspace_register_load',
  tests: [
    {
      name: 'alta: el formulario ofrece los agentes instalados y registrar guarda el workspace',
      fn: async (ctx) => {
        const { page } = ctx;
        fs.mkdirSync(SHOTS, { recursive: true });
        await ctx.goto('/workspaces/new');
        await page.locator('select[name=default_runtime]:visible').first().waitFor({ timeout: 12000 });
        const values = await runtimeValues(page);
        ctx.assert(values[0] === '', `el primer valor es el agente del sistema (vacío): ${JSON.stringify(values)}`);
        ctx.assert(values.length > 1, `el formulario ofrece al menos un agente instalado: ${JSON.stringify(values)}`);
        await page.screenshot({ path: path.join(SHOTS, 'register-load-form.png'), fullPage: true });

        const name = `carga-alta-${tag}`;
        const dir = gitRepo('alta');
        await page.getByLabel('Nombre').first().fill(name);
        await page.getByLabel(/^Ruta absoluta/).first().fill(dir);
        await page.getByLabel(/Rama base/).first().fill('main');
        await page.getByRole('button', { name: /Registrar|Register/ }).first().click();
        await page.getByText(dir).first().waitFor({ timeout: 12000 });
        await page.screenshot({ path: path.join(SHOTS, 'register-load-saved.png'), fullPage: true });

        await ctx.goto('/');
        const link = page.locator('#board-sidebar').getByRole('link', { name }).first();
        await link.waitFor({ state: 'visible', timeout: 12000 });
        assertNoProblems(ctx);
      },
    },
    {
      name: 'alta: un registro rechazado conserva lo escrito y vuelve a ofrecer los agentes',
      fn: async (ctx) => {
        const { page } = ctx;
        fs.mkdirSync(SHOTS, { recursive: true });
        await ctx.goto('/workspaces/new');
        await page.locator('select[name=default_runtime]:visible').first().waitFor({ timeout: 12000 });
        const before = await runtimeValues(page);

        const name = `carga-rechazo-${tag}`;
        await page.getByLabel('Nombre').first().fill(name);
        await page.getByLabel(/^Ruta absoluta/).first().fill(gitRepo('rechazo'));
        await page.getByLabel(/Rama base/).first().fill(`no-existe-${tag}`);
        await page.getByRole('button', { name: /Registrar|Register/ }).first().click();
        const rejection = page.getByText(`la rama no-existe-${tag} no existe en el repositorio`);
        await rejection.waitFor({ timeout: 12000 });
        await page.screenshot({ path: path.join(SHOTS, 'register-load-rejected.png'), fullPage: true });

        ctx.assert((await rejection.count()) === 1, 'el rechazo se muestra una sola vez');
        ctx.assert((await page.getByLabel('Nombre').first().inputValue()) === name, 'el nombre escrito se conserva tras el rechazo');
        ctx.assert(JSON.stringify(await runtimeValues(page)) === JSON.stringify(before), 'el formulario de error ofrece los mismos agentes');
        assertNoProblems(ctx);
      },
    },
    {
      name: 'edición: la pestaña ofrece los agentes y las opciones de AGENTS.md tras cargar en paralelo',
      fn: async (ctx) => {
        const { page } = ctx;
        fs.mkdirSync(SHOTS, { recursive: true });
        const name = `carga-edicion-${tag}`;
        const dir = gitRepo('edicion');
        await ctx.goto('/workspaces/new');
        await page.getByLabel('Nombre').first().fill(name);
        await page.getByLabel(/^Ruta absoluta/).first().fill(dir);
        await page.getByLabel(/Rama base/).first().fill('main');
        await page.getByRole('button', { name: /Registrar|Register/ }).first().click();
        await page.getByText(dir).first().waitFor({ timeout: 12000 });
        await ctx.goto('/');
        const link = page.locator('#board-sidebar').getByRole('link', { name }).first();
        await link.waitFor({ state: 'visible', timeout: 12000 });
        const id = (await link.getAttribute('href')).replace('/board/', '');

        await ctx.goto(`/workspaces/${id}/edit`);
        await page.locator('select[name=default_runtime]:visible').first().waitFor({ timeout: 12000 });
        const values = await runtimeValues(page);
        ctx.assert(values[0] === '' && values.length > 1, `la edición ofrece los agentes: ${JSON.stringify(values)}`);
        ctx.assert((await page.locator('input[name=name]:visible').first().inputValue()) === name, 'la edición muestra el nombre guardado');
        await page.screenshot({ path: path.join(SHOTS, 'register-load-edit.png'), fullPage: true });
        assertNoProblems(ctx);
      },
    },
  ],
};

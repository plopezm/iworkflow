// end2end/go/areas/task_panes/task_file_attachments.e2e.cjs
// The create and edit forms of a task take any file: a markdown note and a PDF are previewed by name (no broken picture),
// saved with the task, listed by name on its edit tab with a download link, and served as a download. The suite runs in
// Spanish (the language cookie of the harness). Each test registers its own git repo as a workspace.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const tag = Date.now().toString();
const SHOTS = process.env.E2E_SHOTS_DIR || '/tmp/iwf-file-attachments-shots';
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';

// A short markdown note and a minimal PDF document: neither is an image.
const MARKDOWN = Buffer.from('# Notas\n\nRevisar el login antes del lunes.\n');
const PDF = Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n');

function uniqueGitRepo(prefix) {
  const dir = path.join(TMP, `file-attach-repo-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  fs.writeFileSync(path.join(dir, 'README.md'), `files ${prefix}\n`);
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=t -c user.email=t@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

async function sleep(ms) { return new Promise((r) => setTimeout(r, ms)); }

// Registers a workspace from the Workspaces screen and waits until it is listed.
async function registerWs(ctx, name) {
  const dir = uniqueGitRepo(name);
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  return { name, dir };
}

// Opens the board from the sidebar by clicking on the workspace item.
async function openBoard(ctx, name) {
  await ctx.goto('/');
  await ctx.page.locator('#board-sidebar').getByRole('link', { name }).first().click();
  await ctx.page.locator('[id^="board-list-"]:visible').waitFor({ timeout: 10000 });
  await sleep(300);
}

// The create dialog of the board, filled with the workspace and the prompt.
async function fillDialog(ctx, ws, prompt) {
  const page = ctx.page;
  await page.getByRole('button', { name: 'Nueva tarea' }).first().click();
  await page.locator('form:has(select[name=workspace_id]):visible select[name=workspace_id]').selectOption({ label: `${ws} (main)` });
  await page.locator('form:has(select[name=workspace_id]):visible textarea[name=prompt]').fill(prompt);
}

// Submits the create dialog and waits until it closes.
async function submitDialog(ctx) {
  await ctx.page.locator('form:has(select[name=workspace_id]):visible button[type=submit]', { hasText: 'Crear tarea' }).click();
  await ctx.page.locator('form:has(select[name=workspace_id]):visible').waitFor({ state: 'detached', timeout: 10000 }).catch(() => {});
}

// Opens the edit tab of the backlog card that shows the prompt.
async function openEditFromCard(ctx, prompt) {
  const card = ctx.page.locator('[id^="board-list-"]:visible [data-stage="backlog"]', { hasText: prompt }).first();
  await card.waitFor({ timeout: 10000 });
  await card.getByRole('button', { name: 'Editar' }).click();
  await ctx.page.getByRole('heading', { name: 'Editar tarea' }).waitFor({ timeout: 15000 });
}

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  await ctx.screenshot(path.join(SHOTS, `${name}.png`));
}

module.exports = {
  name: 'task_file_attachments',
  tests: [
    {
      name: 'create_task: un .md y un .pdf se previsualizan por nombre, se guardan y se listan en la edición como descargas',
      fn: async (ctx) => {
        const ws = await registerWs(ctx, `fa-create-${tag}`);
        await openBoard(ctx, ws.name);
        const prompt = `adjuntos-${tag}`;
        const notes = `notas-${tag}.md`;
        const manual = `manual-${tag}.pdf`;
        await fillDialog(ctx, ws.name, prompt);
        await ctx.page.locator('form:has(select[name=workspace_id]):visible input[type=file]').first().setInputFiles([
          { name: notes, mimeType: 'text/markdown', buffer: MARKDOWN },
          { name: manual, mimeType: 'application/pdf', buffer: PDF },
        ]);

        const preview = ctx.page.locator('form:has(select[name=workspace_id]):visible');
        await preview.locator(`span:text-is("${notes}")`).first().waitFor({ timeout: 10000 });
        await preview.locator(`span:text-is("${manual}")`).first().waitFor({ timeout: 10000 });
        ctx.assert((await preview.locator(`img[alt="${notes}"]`).count()) === 0, 'el .md se previsualizó como imagen rota');
        await shot(ctx, 'create-with-files');

        await submitDialog(ctx);
        await ctx.page.locator('[id^="board-list-"]:visible [data-stage="backlog"]', { hasText: prompt }).first().waitFor({ timeout: 10000 });
        await openEditFromCard(ctx, prompt);

        const download = ctx.page.locator(`a[download="${notes}"]`).first();
        await download.waitFor({ timeout: 15000 });
        await ctx.page.locator(`a[download="${manual}"]`).first().waitFor({ timeout: 15000 });
        ctx.assert((await ctx.page.locator(`img[alt="${notes}"]`).count()) === 0, 'el .md de la edición se muestra como imagen');
        ctx.assert(await ctx.page.locator(`button[aria-label="Quitar archivo ${notes}"]`).count() === 1, 'el .md no se puede quitar');

        // The download is served as a file, never as a page the browser would run.
        const href = await download.getAttribute('href');
        const response = await ctx.page.request.get(new URL(href, ctx.page.url()).toString());
        ctx.assert(response.status() === 200, `la descarga responde ${response.status()}`);
        const headers = response.headers();
        ctx.assert(headers['content-type'] === 'application/octet-stream', `content-type ${headers['content-type']}`);
        ctx.assert(String(headers['content-disposition']).startsWith('attachment'), `content-disposition ${headers['content-disposition']}`);
        ctx.assert(headers['x-content-type-options'] === 'nosniff', 'falta nosniff');
        ctx.assert((await response.text()) === MARKDOWN.toString(), 'el contenido descargado no es el del .md');
        await shot(ctx, 'edit-with-files');
      },
    },
    {
      name: 'task form: el selector de adjuntos acepta cualquier tipo de archivo, no solo imágenes',
      fn: async (ctx) => {
        const ws = await registerWs(ctx, `fa-picker-${tag}`);
        await openBoard(ctx, ws.name);
        await fillDialog(ctx, ws.name, `picker-${tag}`);

        const input = ctx.page.locator('form:has(select[name=workspace_id]):visible input[type=file]').first();
        const accept = await input.getAttribute('accept');
        ctx.assert(accept === null, `el selector todavía limita los tipos a: ${accept}`);
      },
    },
  ],
};

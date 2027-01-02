// end2end/go/areas/chat/chat_links.e2e.cjs
// URLs and paths of the disk in the agent chat are links: URLs open in a new tab, paths are asked to the server.
// The fake agent echoes the prompt ("eco: <prompt>"), so the prompt carries the links the agent "writes".
// Screenshots: set E2E_SHOTS_DIR (default /tmp/iwf-chat-links-shots).
const fs = require('fs');
const path = require('path');
const { gradientPng } = require('../../png_fixture.cjs');
const { taskDetail } = require('../task_actions/tasks_actions.e2e.cjs').helpers;

const tag = Date.now().toString();
const SHOTS = process.env.E2E_SHOTS_DIR || '/tmp/iwf-chat-links-shots';
let runs = 0;
const WINDOWS_PATH = 'C:\\Users\\me\\app\\main.go';
const PROMPT = [
  `enlaces-${tag}:`,
  'web https://example.com/docs/intro,',
  'sin esquema www.example.org,',
  'ficheros ./README.md:1 y ./no-existe.txt y ./run.sh,',
  'absoluto /etc/hostname, home ~/notas/a.md,',
  `windows \`${WINDOWS_PATH}\` y \`\\\\server\\share\\doc.txt\`,`,
  'prosa y/o 1/2 sin enlace.',
].join(' ');

async function shot(ctx, name) {
  fs.mkdirSync(SHOTS, { recursive: true });
  await ctx.screenshot(path.join(SHOTS, `${name}.png`));
}

// Opens a task whose agent message holds the links and waits for them to be rendered.
async function chatWithLinks(ctx) {
  runs += 1;
  // Each test registers its own workspace (one git repo per key), and the card is found by the start of the prompt.
  const t = await taskDetail(ctx, `chatlinks${runs}`, PROMPT, { start: true, match: `enlaces-${tag}` });
  const links = ctx.page.locator('.msg-assistant .markdown a');
  await links.first().waitFor({ timeout: 30000 });
  return t;
}

const fileLink = (ctx, value) => ctx.page.locator(`.msg-assistant .markdown a[data-file-path="${value}"]`);

module.exports = {
  name: 'chat_links',
  tests: [
    {
      name: 'chat links: URLs open in a new tab and every kind of path is highlighted as a link',
      fn: async (ctx) => {
        await chatWithLinks(ctx);
        const external = ctx.page.locator('.msg-assistant .markdown a[target="_blank"]');
        const hrefs = await external.evaluateAll((els) => els.map((a) => a.getAttribute('href')));
        ctx.assert(hrefs.includes('https://example.com/docs/intro'), `falta la URL con esquema: ${hrefs}`);
        ctx.assert(hrefs.includes('http://www.example.org'), `falta la URL www: ${hrefs}`);
        ctx.assert(
          (await external.first().getAttribute('rel')) === 'noopener noreferrer',
          'los enlaces externos deben llevar rel="noopener noreferrer"',
        );
        const paths = await ctx.page.locator('.msg-assistant .markdown a.file-link')
          .evaluateAll((els) => els.map((a) => a.getAttribute('data-file-path')));
        for (const expected of [
          './README.md:1', './no-existe.txt', './run.sh', '/etc/hostname', '~/notas/a.md',
          WINDOWS_PATH, '\\\\server\\share\\doc.txt',
        ]) {
          ctx.assert(paths.includes(expected), `ruta sin enlace: ${expected} (hay: ${JSON.stringify(paths)})`);
        }
        ctx.assert(paths.length === 7, `la prosa "y/o 1/2" no debe enlazarse: ${JSON.stringify(paths)}`);
        const decoration = await fileLink(ctx, './README.md:1').evaluate((a) => getComputedStyle(a).textDecorationLine);
        ctx.assert(decoration.includes('underline'), 'el enlace de fichero debe estar resaltado (subrayado)');
        const color = (locator) => locator.evaluate((a) => getComputedStyle(a).color);
        const urlColor = await color(external.first());
        const fileColor = await color(fileLink(ctx, './README.md:1'));
        const textColor = await ctx.page.locator('.msg-assistant .markdown p').first().evaluate((p) => getComputedStyle(p).color);
        ctx.assert(urlColor !== textColor && fileColor !== textColor, `los enlaces deben tener color propio (${urlColor}, ${fileColor} vs ${textColor})`);
        ctx.assert(urlColor !== fileColor, 'las URLs y las rutas deben distinguirse por color');
        await shot(ctx, '1-chat-links-highlighted');
      },
    },
    {
      name: 'chat links: a file of the task opens in the file panel of the task, not with the system opener',
      fn: async (ctx) => {
        await chatWithLinks(ctx);
        const url = ctx.page.url();
        // The system opener must not run for a file the panel shows: any open-path request is recorded and answered here.
        const opened = [];
        await ctx.page.route('**/open-path', async (route) => {
          opened.push(route.request().postData());
          await route.fulfill({ status: 204 });
        });
        await fileLink(ctx, './README.md:1').click();
        await ctx.page.locator('[data-task-files] [data-task-file-select]', { hasText: 'README.md' }).first().waitFor({ timeout: 15000 });
        await ctx.page.locator('[data-task-files]:not([hidden])').first().waitFor({ timeout: 15000 });
        // The editor of the file loads into the panel: the rendered text, or the plain textarea when CodeMirror is not there,
        // holds the file. The agent may have edited README.md in this task, so only a non-empty text is expected.
        const body = ctx.page.locator('[data-task-files] [data-task-file-body]:visible').first();
        const deadline = Date.now() + 15000;
        let shown = '';
        while (Date.now() < deadline) {
          shown = await body.locator('[data-code-mount] .cm-content').first().innerText().catch(() => '');
          if (shown.trim() === '') shown = await body.locator('textarea[name="content"]').first().inputValue().catch(() => '');
          if (shown.trim() !== '') break;
          await ctx.page.waitForTimeout(250);
        }
        ctx.assert(shown.trim() !== '', 'el panel no muestra el texto de README.md');
        ctx.assert(opened.length === 0, `el fichero del worktree no debe abrirse con el sistema: ${JSON.stringify(opened)}`);
        ctx.assert(ctx.page.url() === url, 'el clic en una ruta no debe navegar');
        ctx.assert(
          (await fileLink(ctx, './README.md:1').getAttribute('class')).includes('file-link-error') === false,
          'abrir en el panel no debe marcar error',
        );
        await shot(ctx, '6-chat-link-opens-in-file-panel');
      },
    },
    {
      name: 'chat links: a path outside the task keeps asking the server to open it with the system',
      fn: async (ctx) => {
        await chatWithLinks(ctx);
        const url = ctx.page.url();
        // The success path would start the real opener of the machine: the request is answered by the test.
        let posted = null;
        await ctx.page.route('**/open-path', async (route) => {
          posted = { url: route.request().url(), body: route.request().postData() };
          await route.fulfill({ status: 204 });
        });
        await fileLink(ctx, '/etc/hostname').click();
        await ctx.page.waitForTimeout(500);
        ctx.assert(posted, 'el clic no pidió abrir la ruta con el sistema');
        ctx.assert(/\/tasks\/[0-9a-f-]{36}\/open-path$/.test(posted.url), `URL inesperada: ${posted.url}`);
        ctx.assert(new URLSearchParams(posted.body).get('path') === '/etc/hostname', `cuerpo inesperado: ${posted.body}`);
        ctx.assert(ctx.page.url() === url, 'el clic en una ruta no debe navegar');
        ctx.assert(
          (await ctx.page.locator('[data-task-files] [data-task-file-select]', { hasText: 'hostname' }).count()) === 0,
          'una ruta fuera de la tarea no debe abrirse en el panel',
        );
      },
    },
    {
      name: 'chat links: a missing path and a program are refused with the reason as tooltip',
      fn: async (ctx) => {
        await chatWithLinks(ctx);
        const missing = fileLink(ctx, './no-existe.txt');
        await missing.click();
        await ctx.page.locator('a[data-file-path="./no-existe.txt"].file-link-error').waitFor({ timeout: 8000 });
        ctx.assert((await missing.getAttribute('title')) === 'Esta ruta no existe.', 'falta el motivo de la ruta inexistente');

        const program = fileLink(ctx, './run.sh');
        await program.click();
        await ctx.page.locator('a[data-file-path="./run.sh"].file-link-error').waitFor({ timeout: 8000 });
        ctx.assert(
          (await program.getAttribute('title')) === 'Los programas y scripts no se abren desde el chat.',
          'falta el motivo del script bloqueado',
        );
        await shot(ctx, '2-chat-links-refused');
      },
    },
    {
      name: 'chat links: a URL link opens in a new tab',
      fn: async (ctx) => {
        await chatWithLinks(ctx);
        // The new tab is not loaded: the test only needs to see that the click opened one.
        await ctx.page.context().route('https://example.com/**', (route) => route.fulfill({ status: 200, body: 'ok' }));
        const [popup] = await Promise.all([
          ctx.page.context().waitForEvent('page', { timeout: 10000 }),
          ctx.page.locator('.msg-assistant .markdown a[href="https://example.com/docs/intro"]').click(),
        ]);
        ctx.assert(popup.url().startsWith('https://example.com/docs/intro'), `pestaña inesperada: ${popup.url()}`);
        fs.mkdirSync(SHOTS, { recursive: true });
        await popup.screenshot({ path: path.join(SHOTS, '3-chat-links-url-opened-in-new-tab.png') });
        await popup.close();
      },
    },
    {
      name: 'chat links: an image link opens the lightbox and the image can be enlarged',
      fn: async (ctx) => {
        runs += 1;
        const image = path.join(process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp', `chat-zoom-${tag}.png`);
        fs.writeFileSync(image, gradientPng(1600, 1000));
        await taskDetail(ctx, `chatlinks${runs}`, `imagen-${tag}: ${image}`, { start: true, match: `imagen-${tag}` });
        const link = ctx.page.locator(`.msg-assistant .markdown a[data-file-path="${image}"]`);
        await link.first().waitFor({ timeout: 30000 });
        await link.first().click();
        const img = ctx.page.locator('[data-chat-image]');
        await ctx.page.waitForFunction(
          () => {
            const el = document.querySelector('[data-chat-image]');
            return el && el.complete && el.naturalWidth === 1600;
          },
          null,
          { timeout: 12000 },
        );
        const fitted = await img.evaluate((el) => el.getBoundingClientRect().width);
        ctx.assert(fitted < 1600, `la imagen debe caber en el diálogo antes de ampliar (ancho ${fitted})`);
        await shot(ctx, '4-chat-image-lightbox');
        await img.click();
        const zoomed = await img.evaluate((el) => ({
          width: el.getBoundingClientRect().width,
          flagged: el.hasAttribute('data-zoomed'),
          scrolls: el.parentElement.scrollWidth > el.parentElement.clientWidth,
        }));
        ctx.assert(zoomed.flagged && Math.round(zoomed.width) === 1600, `ampliar debe mostrar el tamaño real (got ${JSON.stringify(zoomed)})`);
        ctx.assert(zoomed.scrolls, 'la imagen ampliada debe poder desplazarse dentro del diálogo');
        await shot(ctx, '5-chat-image-zoomed');
        await img.click();
        ctx.assert((await img.evaluate((el) => el.hasAttribute('data-zoomed'))) === false, 'otro clic debe ajustar la imagen');
        // Abrir otra imagen parte siempre de la vista ajustada.
        await img.click();
        await ctx.page.keyboard.press('Escape');
        await link.first().click();
        ctx.assert((await img.evaluate((el) => el.hasAttribute('data-zoomed'))) === false, 'la imagen se reabre ajustada');
      },
    },
  ],
};

// end2end/go/areas/project_tree_files/code_editor.e2e.cjs
// The file editor on a real browser, against the Go server (odd/tasks/code-navigation.md, T2, S2). It is CodeMirror 6:
//   1. Load and colours: the text shows, and its tokens take the palette of the diffs (--tok-*).
//   2. Edit and save: typing marks the draft, Ctrl+S saves it through the form, and the file on disk has the text.
//   3. Go to line: the go-to-line API of code.js shows the line in the middle of the editor, and the gutter follows.
// Each test makes its own git repo and workspace under TMP (run_go.sh isolates it).
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const { typeInEditor, editorField } = require('../../_code_editor_helpers.cjs');

const tag = Date.now().toString();
const TMP = process.env.SMOKE_TMP_DIR || process.env.WORK_TMP_DIR || '/tmp';

const GO_SOURCE = [
  '// Saluda al mundo.',
  'package main',
  '',
  'import "fmt"',
  '',
  'func main() {',
  '\tmessage := "hola"',
  '\tfmt.Println(message, 42)',
  '}',
  '',
].join('\n');

const LONG = Array.from({ length: 220 }, (_, i) => `line ${String(i + 1).padStart(3, '0')}`).join('\n') + '\n';

function fixtureRepo(prefix) {
  const dir = path.join(TMP, `code-editor-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, 'main.go'), GO_SOURCE);
  fs.writeFileSync(path.join(dir, 'long.txt'), LONG);
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=smoke -c user.email=smoke@l add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=smoke -c user.email=smoke@l commit -qm init`, { stdio: 'ignore' });
  return dir;
}

async function registerWs(ctx, wsName, dir) {
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').fill(wsName);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  const id = await ctx.page.evaluate((name) => {
    for (const card of document.querySelectorAll('article.card')) {
      if (!card.textContent.includes(name)) continue;
      const m = (card.querySelector('a[href*="/workspaces/"]') || {}).href?.match(/\/workspaces\/([0-9a-f-]{36})/);
      if (m) return m[1];
    }
    return null;
  }, wsName);
  ctx.assert(id, `no se pudo extraer el id del workspace "${wsName}"`);
  return id;
}

// The colour a token gets from the palette: the computed colour of a probe that uses the same variable.
function paletteColour(page, variable) {
  return page.evaluate((name) => {
    const probe = document.createElement('span');
    probe.style.color = `var(${name})`;
    document.body.appendChild(probe);
    const colour = getComputedStyle(probe).color;
    probe.remove();
    return colour;
  }, variable);
}

// The colour of the first token of the editor whose text is exactly `text`, and whether it is italic.
function tokenStyle(page, text) {
  return page.evaluate((wanted) => {
    for (const span of document.querySelectorAll('[data-code-mount] .cm-content span')) {
      if (span.textContent !== wanted) continue;
      const style = getComputedStyle(span);
      return { color: style.color, italic: style.fontStyle === 'italic' };
    }
    return null;
  }, text);
}

function pageErrors(ctx) {
  return ctx.getProblems().filter((p) => p.startsWith('[pageerror]'));
}

module.exports = {
  name: 'code_editor',
  tests: [
    {
      name: 'code_editor_colours: el editor muestra el texto y colorea los tokens con la paleta de los diffs',
      fn: async (ctx) => {
        const dir = fixtureRepo('colours');
        const id = await registerWs(ctx, `ce-colours-${tag}`, dir);
        await ctx.goto(`/workspaces/${id}/files/main.go`);
        const content = ctx.page.locator('[data-code-mount] .cm-content').first();
        await content.waitFor({ state: 'visible', timeout: 15000 });
        const shown = await content.innerText();
        ctx.assert(shown.includes('func main()') && shown.includes('fmt.Println'), `el editor no muestra el texto (got "${shown.slice(0, 120)}")`);
        ctx.assert((await editorField(ctx.page).inputValue()) === GO_SOURCE, 'el campo oculto debe tener el texto del fichero');

        const keyword = await tokenStyle(ctx.page, 'package');
        const keywordWant = await paletteColour(ctx.page, '--tok-keyword');
        ctx.assert(keyword && keyword.color === keywordWant, `"package" debe tener el color de --tok-keyword (got ${JSON.stringify(keyword)}, want ${keywordWant})`);
        const comment = await tokenStyle(ctx.page, '// Saluda al mundo.');
        const commentWant = await paletteColour(ctx.page, '--tok-comment');
        ctx.assert(comment && comment.color === commentWant && comment.italic, `el comentario debe ir en --tok-comment y cursiva (got ${JSON.stringify(comment)})`);
        const string = await tokenStyle(ctx.page, '"hola"');
        const stringWant = await paletteColour(ctx.page, '--tok-string');
        ctx.assert(string && string.color === stringWant, `la cadena debe tener el color de --tok-string (got ${JSON.stringify(string)})`);
        const errors = pageErrors(ctx);
        ctx.assert(errors.length === 0, `la página lanzó errores de JS: ${errors.join(' | ')}`);
      },
    },
    {
      name: 'code_editor_save: escribir marca el borrador y Ctrl+S guarda el fichero en disco',
      fn: async (ctx) => {
        const dir = fixtureRepo('save');
        const id = await registerWs(ctx, `ce-save-${tag}`, dir);
        await ctx.goto(`/workspaces/${id}/files/main.go`);
        await ctx.page.locator('[data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 15000 });
        const discard = ctx.page.getByRole('button', { name: /Descartar|Discard/ }).first();
        ctx.assert(await discard.isDisabled(), 'sin cambios Descartar debe estar deshabilitado');

        const edited = `package main\n\n// editado ${tag}\nfunc main() {}\n`;
        await typeInEditor(ctx.page, edited);
        await ctx.page.getByText(/Cambios sin guardar|Unsaved changes/).first().waitFor({ timeout: 6000 });
        ctx.assert(await discard.isEnabled(), 'con cambios Descartar debe estar habilitado');

        await ctx.page.locator('[data-code-mount] .cm-content').first().click();
        await ctx.page.keyboard.press('Control+S');
        await ctx.page.waitForTimeout(1500);
        const disk = fs.readFileSync(path.join(dir, 'main.go'), 'utf8');
        ctx.assert(disk === edited, `el fichero en disco no tiene el texto guardado (got "${disk.slice(0, 80)}")`);
        await ctx.page.getByText(/Cambios sin guardar|Unsaved changes/).first().waitFor({ state: 'detached', timeout: 6000 }).catch(() => {});
        ctx.assert((await ctx.page.getByText(/Cambios sin guardar|Unsaved changes/).count()) === 0, 'tras guardar no debe quedar el aviso de cambios');

        // Reabrir el fichero muestra lo guardado.
        await ctx.goto(`/workspaces/${id}/files/main.go`);
        await ctx.page.locator('[data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 15000 });
        ctx.assert((await editorField(ctx.page).inputValue()) === edited, 'al reabrir debe verse el texto guardado');
        const errors = pageErrors(ctx);
        ctx.assert(errors.length === 0, `la página lanzó errores de JS: ${errors.join(' | ')}`);
      },
    },
    {
      name: 'code_editor_go_to_line: la API goToLine muestra la línea en el centro y la columna de números la sigue',
      fn: async (ctx) => {
        const dir = fixtureRepo('goto');
        const id = await registerWs(ctx, `ce-goto-${tag}`, dir);
        await ctx.goto(`/workspaces/${id}/files/long.txt`);
        await ctx.page.locator('[data-code-mount] .cm-content').first().waitFor({ state: 'visible', timeout: 15000 });
        const moved = await ctx.page.evaluate(async () => {
          const code = await import('/static/js/code.js');
          const textarea = document.querySelector('textarea[data-code-editor]');
          return code.goToLine(textarea, 150);
        });
        ctx.assert(moved === true, 'goToLine debe aceptar la línea 150');
        await ctx.page.waitForTimeout(400);
        const geometry = await ctx.page.evaluate(() => {
          const scroller = document.querySelector('[data-code-mount] .cm-scroller');
          const line = [...document.querySelectorAll('[data-code-mount] .cm-line')].find((el) => el.textContent === 'line 150');
          const gutter = document.querySelector('pre[data-code-gutter]');
          if (!scroller || !line) return null;
          const s = scroller.getBoundingClientRect();
          const l = line.getBoundingClientRect();
          return { top: l.top, bottom: l.bottom, viewTop: s.top, viewBottom: s.bottom, scrollTop: scroller.scrollTop, gutterScrollTop: gutter ? gutter.scrollTop : -1 };
        });
        ctx.assert(geometry, 'la línea 150 debe estar renderizada tras goToLine');
        ctx.assert(geometry.top >= geometry.viewTop && geometry.bottom <= geometry.viewBottom, `la línea 150 debe verse (got ${JSON.stringify(geometry)})`);
        ctx.assert(geometry.scrollTop > 0, 'el editor debe haberse desplazado');
        ctx.assert(Math.abs(geometry.gutterScrollTop - geometry.scrollTop) < 2, `la columna de números debe seguir el desplazamiento (got ${JSON.stringify(geometry)})`);
        const errors = pageErrors(ctx);
        ctx.assert(errors.length === 0, `la página lanzó errores de JS: ${errors.join(' | ')}`);
      },
    },
    {
      name: 'code_editor_fallback_save: sin el bundle el textarea se usa y Ctrl+S guarda el fichero',
      fn: async (ctx) => {
        const dir = fixtureRepo('fallback-save');
        const id = await registerWs(ctx, `ce-fb-save-${tag}`, dir);
        const { page } = ctx;
        await page.route('**/vendor/codemirror/codemirror.js', (route) => route.abort());
        try {
          await ctx.goto(`/workspaces/${id}/files/main.go`);
          const field = page.locator('textarea.code-fallback').first();
          await field.waitFor({ state: 'visible', timeout: 15000 });
          await field.click();
          const text = `package main\n// respaldo ${tag}\n`;
          await page.keyboard.press('Control+A');
          await page.keyboard.insertText(text);
          await page.keyboard.press('Control+S');
          await page.waitForTimeout(1500);
          const disk = fs.readFileSync(path.join(dir, 'main.go'), 'utf8');
          ctx.assert(disk === text, `Ctrl+S sin editor no guardó el fichero (got "${disk.slice(0, 80)}")`);
        } finally {
          await page.unroute('**/vendor/codemirror/codemirror.js');
        }
      },
    },
    {
      name: 'code_editor_fallback_goto_find: sin el bundle ir a la línea y buscar seleccionan el texto',
      fn: async (ctx) => {
        const dir = fixtureRepo('fallback-find');
        const id = await registerWs(ctx, `ce-fb-find-${tag}`, dir);
        const { page } = ctx;
        await page.route('**/vendor/codemirror/codemirror.js', (route) => route.abort());
        try {
          await ctx.goto(`/workspaces/${id}/files/long.txt`);
          await page.locator('textarea.code-fallback').first().waitFor({ state: 'visible', timeout: 15000 });
          const moved = await page.evaluate(async () => {
            const code = await import('/static/js/code.js');
            return code.goToLine(document.querySelector('textarea[data-code-editor]'), 150);
          });
          ctx.assert(moved === true, 'goToLine debe aceptar la línea 150');
          await page.waitForTimeout(300);
          const atLine = await page.evaluate(() => {
            const ta = document.querySelector('textarea[data-code-editor]');
            return { start: ta.selectionStart, want: ta.value.indexOf('line 150'), scrollTop: ta.scrollTop };
          });
          ctx.assert(atLine.start === atLine.want, `la línea 150 debe quedar seleccionada (got ${JSON.stringify(atLine)})`);
          ctx.assert(atLine.scrollTop > 0, 'el textarea debe desplazarse hasta la línea');

          // Find: Ctrl+F in the field, query "line 200": the match is selected and counted.
          await page.locator('textarea.code-fallback').first().click();
          await page.keyboard.press('Control+F');
          const input = page.locator('[data-file-search-root] [data-fs-input]').first();
          await input.waitFor({ state: 'visible', timeout: 8000 });
          await input.fill('line 200');
          await page.waitForTimeout(400);
          // Typing counts the matches; Enter goes to the first one, as before (the jump is the bar's, not the typing's).
          await input.press('Enter');
          await page.waitForTimeout(300);
          const found = await page.evaluate(() => {
            const ta = document.querySelector('textarea[data-code-editor]');
            const count = document.querySelector('[data-file-search-root] [data-fs-count]').textContent.trim();
            return { count, start: ta.selectionStart, end: ta.selectionEnd, want: ta.value.indexOf('line 200') };
          });
          ctx.assert(found.count === '1 / 1', `el contador debe contar la coincidencia (got "${found.count}")`);
          ctx.assert(found.start === found.want && found.end === found.want + 'line 200'.length, `la coincidencia debe quedar seleccionada (got ${JSON.stringify(found)})`);
        } finally {
          await page.unroute('**/vendor/codemirror/codemirror.js');
        }
      },
    },
  ],
};

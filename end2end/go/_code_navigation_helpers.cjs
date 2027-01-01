// end2end/go/_code_navigation_helpers.cjs
// Helpers of the code navigation e2e (odd/tasks/code-navigation.md, T4, S6): fixture repositories, the registration of a
// workspace, the visible CodeMirror editor, and the position of a word in it. The editors are CodeMirror 6 (code.js); a
// word is found by its text, so the tests click what a person sees.
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

// The files of the fixture project: a Go module with a package, a wrapped JavaScript import and a plain file.
const FIXTURE = {
  'go.mod': 'module example.com/app\n\ngo 1.22\n',
  'main.go': [
    'package main',
    '',
    'import (',
    '\t"fmt"',
    '',
    '\t"example.com/app/render"',
    ')',
    '',
    'func main() {',
    '\tfmt.Println(render.Box("hola"))',
    '\thelper()',
    '}',
    '',
    'func helper() {}',
    '',
  ].join('\n'),
  'render/box.go': [
    'package render',
    '',
    '// Box envuelve el texto en una caja.',
    'func Box(text string) string {',
    '\treturn "[" + text + "]"',
    '}',
    '',
  ].join('\n'),
  'app.js': [
    'import {',
    '  greet,',
    "} from './lib/greet.js';",
    '',
    'console.log(greet());',
    '',
  ].join('\n'),
  'lib/greet.js': "export function greet() {\n  return 'hola';\n}\n",
};

// A fresh git repository with the fixture files, committed on main (the base branch of the tasks too).
function fixtureRepo(tmp, tag, prefix) {
  const dir = path.join(tmp, `code-nav-${prefix}-${tag}`);
  fs.mkdirSync(dir, { recursive: true });
  for (const [file, content] of Object.entries(FIXTURE)) {
    fs.mkdirSync(path.dirname(path.join(dir, file)), { recursive: true });
    fs.writeFileSync(path.join(dir, file), content);
  }
  execSync(`git -C '${dir}' init -q -b main`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=smoke -c user.email=smoke@localhost add .`, { stdio: 'ignore' });
  execSync(`git -C '${dir}' -c user.name=smoke -c user.email=smoke@localhost commit -qm init`, { stdio: 'ignore' });
  return dir;
}

// Registers the repository as a workspace and returns its id (the card of the list holds the link with the id).
async function registerWorkspace(ctx, name, dir) {
  await ctx.goto('/workspaces/new');
  await ctx.page.getByLabel('Nombre').first().fill(name);
  await ctx.page.getByLabel(/^Ruta absoluta/).first().fill(dir);
  await ctx.page.getByLabel(/Rama base/).first().fill('main');
  await ctx.page.getByRole('button', { name: /Registrar|Register/ }).first().click();
  await ctx.page.getByText(dir).first().waitFor({ timeout: 12000 });
  const id = await ctx.page.evaluate((wanted) => {
    for (const card of document.querySelectorAll('article.card')) {
      if (!card.textContent.includes(wanted)) continue;
      const match = (card.querySelector('a[href*="/workspaces/"]') || {}).href?.match(/\/workspaces\/([0-9a-f-]{36})/);
      if (match) return match[1];
    }
    return null;
  }, name);
  ctx.assert(id, `no se pudo extraer el id del workspace "${name}"`);
  return id;
}

// The text of the editors that are on screen (the mount is rendered, not hidden by the dock or the panel). A split shows
// two of them at once, so the text of all of them is returned, one editor per line.
async function visibleEditorText(page) {
  return page.evaluate(() => {
    const texts = [];
    for (const mount of document.querySelectorAll('[data-code-mount]')) {
      if (mount.offsetParent === null) continue;
      const content = mount.querySelector('.cm-content');
      if (content) texts.push(content.innerText);
    }
    return texts.join('\n');
  });
}

// Whether the caret of a visible editor is on the line whose whole text is `lineText` (the target of a navigation).
async function cursorOnLine(page, lineText) {
  return page.evaluate((wanted) => {
    for (const mount of document.querySelectorAll('[data-code-mount]')) {
      if (mount.offsetParent === null) continue;
      const caret = mount.querySelector('.cm-cursor-primary');
      const line = [...mount.querySelectorAll('.cm-line')].find((node) => node.textContent === wanted);
      if (!caret || !line) continue;
      const c = caret.getBoundingClientRect();
      const l = line.getBoundingClientRect();
      return c.top >= l.top - 2 && c.bottom <= l.bottom + 2;
    }
    return false;
  }, lineText);
}

// The centre of a word of the visible editor: the nth occurrence of `needle` on the first line that holds `lineText`.
async function wordPoint(page, needle, { lineText = needle, occurrence = 0 } = {}) {
  const point = await page.evaluate(({ needle, lineText, occurrence }) => {
    for (const mount of document.querySelectorAll('[data-code-mount]')) {
      if (mount.offsetParent === null) continue;
      for (const line of mount.querySelectorAll('.cm-content .cm-line')) {
        if (!line.textContent.includes(lineText)) continue;
        const walker = document.createTreeWalker(line, NodeFilter.SHOW_TEXT);
        let seen = 0;
        for (let node = walker.nextNode(); node; node = walker.nextNode()) {
          let from = node.textContent.indexOf(needle);
          while (from >= 0) {
            if (seen === occurrence) {
              const range = document.createRange();
              range.setStart(node, from);
              range.setEnd(node, from + needle.length);
              const box = range.getBoundingClientRect();
              return { x: box.left + box.width / 2, y: box.top + box.height / 2 };
            }
            seen += 1;
            from = node.textContent.indexOf(needle, from + needle.length);
          }
        }
      }
    }
    return null;
  }, { needle, lineText, occurrence });
  if (!point) throw new Error(`no se encuentra "${needle}" en la línea que contiene "${lineText}"`);
  return point;
}

// The popover of the navigation (its state, list or menu), when it is open.
const popover = (page) => page.locator('.code-nav-pop');

// A Ctrl (or Cmd) click on a word of the visible editor, as a person makes it.
async function ctrlClickWord(page, needle, options = {}) {
  const point = await wordPoint(page, needle, options);
  await page.keyboard.down('Control');
  try {
    await page.mouse.move(point.x, point.y);
    await page.mouse.click(point.x, point.y, { modifiers: ['Control'] });
  } finally {
    await page.keyboard.up('Control');
  }
}

// Puts the caret on a word of the visible editor with a plain click.
async function clickWord(page, needle, options = {}) {
  const point = await wordPoint(page, needle, options);
  await page.mouse.click(point.x, point.y);
}

// The screenshots of the run: SMOKE_SCREENSHOT_DIR when the runner sets it, else a directory of the test run.
function shotDir() {
  return process.env.SMOKE_SCREENSHOT_DIR || process.env.E2E_SHOTS_DIR || '/tmp/iwf-code-navigation-shots';
}

function pageErrors(ctx) {
  return ctx.getProblems().filter((p) => p.startsWith('[pageerror]'));
}

module.exports = {
  fixtureRepo,
  registerWorkspace,
  visibleEditorText,
  cursorOnLine,
  wordPoint,
  popover,
  ctrlClickWord,
  clickWord,
  shotDir,
  pageErrors,
};

// The language of a file in the code editor, by its name. Pure (no DOM, no CodeMirror): the keys are the ones the
// CodeMirror bundle (web/vendor-src/codemirror/src/entry.js) builds its language table from, and the tests check them
// in code_languages_test.mjs. A name with no key is shown as plain text.
//
// templ files are HTML for the highlighter: the markup is coloured, the Go inside braces is not (best effort).

export const LANGUAGE_KEYS = Object.freeze([
  'c', 'cpp', 'csharp', 'css', 'dart', 'diff', 'dockerfile', 'html', 'ini', 'java', 'javascript', 'json', 'jsx',
  'kotlin', 'go', 'lua', 'makefile', 'markdown', 'perl', 'php', 'powershell', 'python', 'r', 'ruby', 'rust', 'scss',
  'shell', 'sql', 'swift', 'toml', 'tsx', 'typescript', 'xml', 'yaml',
]);

const BY_FILENAME = Object.freeze({
  dockerfile: 'dockerfile',
  makefile: 'makefile',
  'cargo.lock': 'toml',
  '.env': 'ini',
  '.gitconfig': 'ini',
  '.editorconfig': 'ini',
});

const BY_EXTENSION = Object.freeze({
  go: 'go',
  mod: 'go',
  templ: 'html',
  html: 'html',
  htm: 'html',
  xhtml: 'html',
  vue: 'html',
  svelte: 'html',
  svg: 'xml',
  xml: 'xml',
  js: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  jsx: 'jsx',
  ts: 'typescript',
  mts: 'typescript',
  cts: 'typescript',
  tsx: 'tsx',
  json: 'json',
  jsonc: 'json',
  json5: 'json',
  css: 'css',
  scss: 'scss',
  sass: 'scss',
  md: 'markdown',
  mdx: 'markdown',
  yml: 'yaml',
  yaml: 'yaml',
  sql: 'sql',
  rs: 'rust',
  py: 'python',
  java: 'java',
  gradle: 'java',
  dart: 'dart',
  kt: 'kotlin',
  kts: 'kotlin',
  cs: 'csharp',
  c: 'c',
  h: 'c',
  cc: 'cpp',
  cpp: 'cpp',
  cxx: 'cpp',
  hpp: 'cpp',
  hh: 'cpp',
  php: 'php',
  rb: 'ruby',
  sh: 'shell',
  bash: 'shell',
  zsh: 'shell',
  fish: 'shell',
  toml: 'toml',
  ini: 'ini',
  cfg: 'ini',
  conf: 'ini',
  env: 'ini',
  lock: 'ini',
  pl: 'perl',
  ps1: 'powershell',
  lua: 'lua',
  swift: 'swift',
  r: 'r',
  patch: 'diff',
  diff: 'diff',
});

/** The CodeMirror language key of a file name (or path), or null for plain text. */
export function languageKeyFor(filename) {
  const name = String(filename ?? '').split('/').pop().toLowerCase();
  if (name === '') return null;
  if (Object.hasOwn(BY_FILENAME, name)) return BY_FILENAME[name];
  const dot = name.lastIndexOf('.');
  if (dot < 0) return null;
  const ext = name.slice(dot + 1);
  return Object.hasOwn(BY_EXTENSION, ext) ? BY_EXTENSION[ext] : null;
}

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { languageKeyFor, LANGUAGE_KEYS } from './code_languages.js';

test('the languages of the code navigation task map to their CodeMirror keys', () => {
  const cases = {
    'main.go': 'go',
    'internal/core/page.templ': 'html',
    'app.js': 'javascript',
    'app.mjs': 'javascript',
    'app.ts': 'typescript',
    'App.tsx': 'tsx',
    'Row.jsx': 'jsx',
    'lib.rs': 'rust',
    'tool.py': 'python',
    'Main.java': 'java',
    'main.dart': 'dart',
  };
  for (const [name, key] of Object.entries(cases)) assert.equal(languageKeyFor(name), key, name);
});

test('the other file types highlighted today keep their colours, and the rest are plain', () => {
  const cases = {
    'a.css': 'css', 'a.scss': 'scss', 'a.md': 'markdown', 'a.json': 'json', 'a.yml': 'yaml',
    'a.sql': 'sql', 'a.c': 'c', 'a.h': 'c', 'a.cc': 'cpp', 'a.cs': 'csharp', 'a.kt': 'kotlin',
    'a.php': 'php', 'a.rb': 'ruby', 'a.sh': 'shell', 'a.zsh': 'shell', 'a.toml': 'toml',
    'a.svg': 'xml', 'a.xml': 'xml', 'a.html': 'html', 'a.lua': 'lua', 'a.pl': 'perl',
    'a.ps1': 'powershell', 'a.swift': 'swift', 'a.r': 'r', 'a.patch': 'diff',
    'Dockerfile': 'dockerfile', 'Makefile': 'makefile', '.env': 'ini', '.gitconfig': 'ini',
  };
  for (const [name, key] of Object.entries(cases)) assert.equal(languageKeyFor(name), key, name);
  assert.equal(languageKeyFor('README'), null);
  assert.equal(languageKeyFor('archive.xyz'), null);
  assert.equal(languageKeyFor(''), null);
  assert.equal(languageKeyFor(undefined), null);
});

test('the directory part of a path does not pick the language', () => {
  assert.equal(languageKeyFor('src/a.b/c.go'), 'go');
  assert.equal(languageKeyFor('docs.v2/Makefile'), 'makefile');
});

test('every key the mapping returns is one of LANGUAGE_KEYS, once each', () => {
  assert.equal(new Set(LANGUAGE_KEYS).size, LANGUAGE_KEYS.length);
  for (const name of ['a.go', 'a.templ', 'a.dart', 'Dockerfile', 'a.ini', 'a.lock', 'a.tsx']) {
    assert.ok(LANGUAGE_KEYS.includes(languageKeyFor(name)), name);
  }
});

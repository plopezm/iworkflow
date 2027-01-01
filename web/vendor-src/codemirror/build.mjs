// Builds the CodeMirror bundle the file editor loads on demand: src/entry.js -> web/static/vendor/codemirror/codemirror.js.
// The output is a single minified IIFE with no external URLs. Run `make codemirror` from the repository root.
import { build } from 'esbuild';
import { copyFile, mkdir } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const here = path.dirname(fileURLToPath(import.meta.url));
const outDir = path.resolve(here, '../../static/vendor/codemirror');

await mkdir(outDir, { recursive: true });
const result = await build({
  entryPoints: [path.join(here, 'src/entry.js')],
  bundle: true,
  format: 'iife',
  minify: true,
  target: ['es2020'],
  legalComments: 'none',
  charset: 'utf8',
  outfile: path.join(outDir, 'codemirror.js'),
  metafile: true,
  logLevel: 'warning',
});
await copyFile(path.join(here, 'node_modules/@codemirror/view/LICENSE'), path.join(outDir, 'LICENSE'));
const bytes = Object.values(result.metafile.outputs)[0].bytes;
console.log(`codemirror.js: ${bytes} bytes (minified)`);

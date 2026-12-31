import { build } from 'esbuild'
import { copyFile } from 'node:fs/promises'

await build({
  entryPoints: ['src/main.tsx'],
  outfile: 'dist/app.js',
  bundle: true,
  minify: true,
  target: 'es2022',
  define: { 'process.env.NODE_ENV': '"production"' },
  legalComments: 'inline',
})
await copyFile('index.html', 'dist/index.html')

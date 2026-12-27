#!/usr/bin/env node
// Guards the deployment contract of the Inertia SSR bundle.
//
// The binary feeds the verified renderer to Bun on stdin. Standalone services
// can run the same file. There is no node_modules beside it and no package install
// at startup, so the bundle has to be one self-contained JS file: every
// dependency is inlined (web/vite.config.ts sets ssr.noExternal) and every
// dynamic import is resolved at build time (output.codeSplitting: false), so the
// pages the entry reaches through import.meta.glob are inlined instead of
// becoming assets/*.js chunks. A bare package import here is a server that
// cannot start, which Go can only degrade to client-side rendering.
import { readFile, readdir, mkdir, writeFile, rename, rm } from 'node:fs/promises'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'

import { parseAst } from 'vite'

const BUNDLE = new URL('../dist-ssr/app.js', import.meta.url)
const OUT_DIR = new URL('../dist-ssr/', import.meta.url)

/** Node builtins that may stay external: bun provides all of them. */
const BUILTINS = new Set([
  'assert',
  'async_hooks',
  'buffer',
  'child_process',
  'cluster',
  'console',
  'crypto',
  'dns',
  'events',
  'fs',
  'http',
  'http2',
  'https',
  'module',
  'net',
  'os',
  'path',
  'perf_hooks',
  'process',
  'querystring',
  'readline',
  'stream',
  'string_decoder',
  'timers',
  'tls',
  'tty',
  'url',
  'util',
  'v8',
  'vm',
  'worker_threads',
  'zlib',
])

function fail(message) {
  console.error(`[check-ssr-bundle] ${message}`)
  process.exit(1)
}

let source
try {
  source = await readFile(BUNDLE, 'utf8')
} catch {
  fail('web/dist-ssr/app.js is missing; run: pnpm --prefix web run build:ssr')
}

// app.js has to be the only JavaScript in the deployable directory. Its
// .map/.br/.gz sidecars are fine; css/js chunks of any kind mean a page escaped
// the single bundle.
let entries
try {
  entries = await readdir(OUT_DIR, { recursive: true, withFileTypes: true })
} catch {
  fail('web/dist-ssr is missing; run: pnpm --prefix web run build:ssr')
}
const root = fileURLToPath(OUT_DIR)
const stray = entries
  .filter((entry) => entry.isFile())
  .map((entry) => path.relative(root, path.join(entry.parentPath ?? entry.path, entry.name)))
  .filter((file) => /\.(?:js|mjs|cjs)$/.test(file) && file !== 'app.js')
  .sort()

if (stray.length > 0) {
  fail(
    'web/dist-ssr holds more than the single app.js bundle:\n  ' +
      stray.join('\n  ') +
      '\nOnly app.js is embedded and nothing else' +
      ' travels with it; inline the chunks with build.rollupOptions.output' +
      '.codeSplitting = false in web/vite.config.ts',
  )
}

// A real parse rather than a regex over the text: the bundle carries the JSDoc
// of everything inlined into it, and comments that mention an import would
// otherwise read as one.
let ast
try {
  ast = parseAst(source)
} catch (error) {
  fail(`web/dist-ssr/app.js could not be parsed: ${error.message}`)
}

const specifiers = new Set()
/** Dynamic imports whose specifier is not a string literal. */
let computed = 0
const literal = (node) =>
  node?.type === 'Literal' && typeof node.value === 'string' ? node.value : undefined

const walk = (node) => {
  if (!node || typeof node !== 'object') return
  if (Array.isArray(node)) {
    for (const child of node) walk(child)
    return
  }
  if (node.type === 'ImportExpression') {
    const value = literal(node.source)
    if (value === undefined) computed += 1
    else specifiers.add(value)
  } else if (
    node.type === 'ImportDeclaration' ||
    node.type === 'ExportNamedDeclaration' ||
    node.type === 'ExportAllDeclaration'
  ) {
    const value = literal(node.source)
    if (value !== undefined) specifiers.add(value)
  }
  for (const [key, value] of Object.entries(node)) {
    if (key === 'type' || key === 'start' || key === 'end' || key === 'loc' || key === 'range')
      continue
    walk(value)
  }
}
walk(ast)

const external = [...specifiers]
  .filter((specifier) => !/^(?:\.|\/|data:|https?:)/.test(specifier))
  .filter((specifier) => !BUILTINS.has(specifier.replace(/^node:/, '')))
  .sort()

if (external.length > 0) {
  fail(
    'web/dist-ssr/app.js imports packages that are not in the bundle:\n  ' +
      external.join('\n  ') +
      '\nThe SSR process has no node_modules on the server; inline them with' +
      ' build.ssr.noExternal in web/vite.config.ts',
  )
}

if (computed > 0) {
  fail(
    `web/dist-ssr/app.js has ${computed} dynamic import(s) with a computed` +
      ' specifier; every page has to be inlined into the single bundle',
  )
}

// Only publish the verified JS, never Vite's source maps or compressed copies.
// Keep the last good embed input intact when validation fails.
const dist = new URL('../../internal/inertiassr/dist/', import.meta.url)
await mkdir(dist, { recursive: true })
const temporary = new URL(`app.js.${process.pid}.tmp`, dist)
try {
  await writeFile(temporary, source, { flag: 'wx', mode: 0o644 })
  await rename(temporary, new URL('app.js', dist))
} finally {
  await rm(temporary, { force: true })
}

console.log(
  `[check-ssr-bundle] web/dist-ssr/app.js is the whole SSR bundle ` +
    `(${specifiers.size} specifiers, ${external.length} bare package imports, no chunks)`,
)

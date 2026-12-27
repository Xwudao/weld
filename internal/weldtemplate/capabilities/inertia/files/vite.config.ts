import { fileURLToPath } from 'node:url'
import * as path from 'node:path'
import { constants } from 'node:zlib'

import inertia from '@inertiajs/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'
import { compression, defineAlgorithm } from 'vite-plugin-compression2'

import { devPageProxy } from './plugins/dev-proxy.js'
import { ssrSingleFile } from './plugins/ssr-single-file.js'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const resolve = (p: string) => path.resolve(__dirname, p)

// weld dev injects WELD_DEV_BACKEND from config.yml's http.addr; development
// proxies the API and browser navigations to it so everything stays same-origin.
// The capture values keep standalone Vite and older explicit overrides working.
const addr = process.env.HTTP_ADDR || ':8080'
const backendTarget = process.env.WELD_DEV_BACKEND ||
  process.env.INERTIA_DEV_BACKEND ||
  'http://' + addr.replace(/^(?:0\.0\.0\.0|\[::\])?:/, 'localhost:')
const backendProxy = { target: backendTarget, changeOrigin: true }

// A function config because the SSR build takes a different entry than the
// client build: the Inertia client entry (@inertiajs/vite wraps it into a render
// server) versus inertia.html, whose hashed assets Go reads from the manifest.
// env.isSsrBuild is what `vite build --ssr` sets.
export default defineConfig((env) => ({
  resolve: { alias: { '@': resolve('src') } },
  plugins: [
    // Keep the official v3 renderer and the Vite dev endpoint. Only the
    // production entry delegates its server startup to the Bun runtime.
    inertia({ ssr: { entry: 'src/app.tsx', host: '127.0.0.1' } }),
    env.isSsrBuild && {
      name: 'weld-ssr-runtime',
      enforce: 'pre',
      resolveId(id, importer) {
        if (id === '@inertiajs/react/server' && importer === resolve('src/app.tsx')) {
          return resolve('plugins/ssr-server.ts')
        }
      },
      generateBundle() {
        if (!this.getModuleInfo(resolve('plugins/ssr-server.ts'))) {
          this.error('Inertia SSR entry did not load the runtime configuration wrapper')
        }
      },
    },
    react({ compiler: { target: '19', logDiagnostics: false } }),
    compression({
      include: /\.(html|xml|css|json|js|mjs|svg|yaml|yml)$/,
      algorithms: [
        defineAlgorithm('brotliCompress', {
          params: { [constants.BROTLI_PARAM_QUALITY]: 9 },
        }),
        defineAlgorithm('gzip', { level: 9 }),
      ],
    }),
    // Keeps the SSR output to the single app.js bundle the deployment ships.
    ssrSingleFile(),
    !env.isSsrBuild && {
      name: 'weld-embed-placeholder',
      generateBundle() {
        this.emitFile({ type: 'asset', fileName: '.gitkeep', source: '' })
      },
    },
  ],
  server: {
    strictPort: true,
    proxy: {
      '/api': backendProxy,
      // Must stay last: it matches every path the entries above did not, and
      // forwards only browser navigations (HTML) to Go so Inertia pages load from
      // the dev server. Module requests, HMR and the SSR endpoint stay with Vite.
      '/': devPageProxy(backendTarget),
    },
  },
  // The embedded renderer runs on stdin with no accompanying
  // node_modules, so every dependency has to be inlined into that bundle. In dev
  // the SSR endpoint runs modules through Vite's module runner, where inlining
  // breaks CommonJS dependencies, so the key is absent there.
  ...(env.command === 'build' ? { ssr: { noExternal: true } } : {}),
  build: {
    // The embedded renderer is private to Bun on stdin; minify only the SSR
    // bundle so go:embed bytes stay small without changing client assets.
    ...(env.isSsrBuild ? { minify: true } : {}),
    // Only the client build needs one: Go reads inertia.html's hashed assets out
    // of internal/web/dist/.vite/manifest.json.
    manifest: !env.isSsrBuild,
    // Vite cleans both dedicated output directories. Re-emit the placeholder
    // so a checkout can still compile Go without first building the frontend.
    outDir: resolve('../internal/web/dist'),
    emptyOutDir: true,
    // The client build owns every browser asset; the SSR bundle carries none.
    copyPublicDir: !env.isSsrBuild,
    rollupOptions: {
      input: env.isSsrBuild
        ? resolve('src/app.tsx')
        : {
            inertia: resolve('inertia.html'),
          },
      // The SSR bundle is one self-contained file: every page the entry reaches
      // through import.meta.glob is inlined instead of becoming a hashed chunk
      // under assets/, so the deployment only carries app.js.
      ...(env.isSsrBuild ? { output: { codeSplitting: false } } : {}),
    },
  },
}))

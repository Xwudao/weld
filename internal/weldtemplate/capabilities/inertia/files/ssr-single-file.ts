import { readdir, rm } from 'node:fs/promises'
import * as path from 'node:path'

import type { Plugin, ResolvedConfig } from 'vite'

/**
 * What may stay in the SSR output directory: the render server plus the
 * sidecars written around it (source map, .gz, .br). Nothing else belongs there
 * at all, because the deployment copies the directory on its own and runs
 * `bun ./ssr/app.js` with no node_modules beside it.
 */
const KEPT = /^app\.js(?:\.|$)/

/**
 * Keep the SSR output to that one JS file.
 *
 * `vite build --ssr --outDir dist-ssr` inlines every dependency and every
 * dynamic import (see build.rollupOptions in vite.config.ts), so app.js is the
 * whole runtime. Anything else that still lands in the directory (an assets/
 * folder from a sub-build, a stray chunk) is removed here so the single-file
 * contract is a property of the build; scripts/check-ssr-bundle.mjs asserts it.
 */
export function ssrSingleFile() {
  let config: ResolvedConfig
  return {
    name: 'weld-ssr-single-file',
    apply: 'build',
    configResolved(resolved) {
      config = resolved
    },
    async closeBundle() {
      // The client build keeps its hashed chunks and assets/ directory.
      if (!config.build.ssr) return
      const outDir = path.resolve(config.root, config.build.outDir)
      for (const entry of await readdir(outDir)) {
        if (KEPT.test(entry)) continue
        await rm(path.join(outDir, entry), { recursive: true, force: true })
      }
    },
  } satisfies Plugin
}

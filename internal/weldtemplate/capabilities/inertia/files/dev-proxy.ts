import type { ProxyOptions } from 'vite'

/**
 * Paths Vite owns in dev, which must never be forwarded to the backend even
 * when a browser asks for them with `Accept: text/html`: the module graph and
 * the HMR client, the Inertia SSR render endpoint, and the Inertia HTML entry
 * Vite transforms in dev.
 */
const viteOwnedPrefixes = [
  '/@vite',
  '/@react-refresh',
  '/@fs',
  '/@id',
  '/src/',
  '/node_modules/',
  '/__vite',
  '/__inertia_ssr',
  '/inertia.html',
]

export const isViteOwnedPath = (url: string) =>
  viteOwnedPrefixes.some((prefix) => url.startsWith(prefix))

/**
 * Root proxy entry, matching everything the more specific entries did not.
 *
 * Inertia pages are rendered by Go, so a browser navigation on the dev server
 * has to reach the backend, while module requests, HMR and dev assets stay with
 * Vite. Both are GETs on the same origin; what separates a document navigation
 * from an asset request is the `Accept` header the browser sends.
 */
export const devPageProxy = (backendTarget: string): ProxyOptions => ({
  target: backendTarget,
  changeOrigin: true,
  bypass(req) {
    const url = req.url ?? '/'
    const accept = req.headers.accept ?? ''
    if (isViteOwnedPath(url)) return url

    // Inertia forms are page routes, not /api requests. Forward writes and
    // visits even when the client does not negotiate an HTML document.
    if (req.headers['x-inertia'] !== undefined ||
        !['GET', 'HEAD'].includes(req.method ?? 'GET') ||
        accept.includes('text/html')) return undefined
    return url
  },
})

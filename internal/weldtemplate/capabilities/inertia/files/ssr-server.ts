// Vite's Inertia plugin normally serializes its server options at build time.
// Only the production SSR entry imports this wrapper. Read configuration once,
// at Bun startup, so identical bundles can listen on different private ports.
import createServer from '@inertiajs/react/server'
import { readFileSync } from 'node:fs'
import { isIP } from 'node:net'

function settings() {
  const args = process.argv.slice(2)
  const explicit = args.length > 0
  const file = args[0] === '--config' ? args[1] : args[0]?.split('=', 2)[1]
  if (explicit && (!file || (args[0] !== '--config' && !args[0].startsWith('--config=')))) {
    throw new Error('Usage: bun app.js [--config path]')
  }
  let raw: string | undefined
  try {
    raw = readFileSync(file ?? 'config.yml', 'utf8')
  } catch (err) {
    // A standalone bundle may have no configuration alongside it.
    if (explicit || (err as NodeJS.ErrnoException).code !== 'ENOENT') {
      throw new Error('Cannot read SSR configuration file')
    }
  }
  if (!raw) return {}
  if (typeof Bun.YAML?.parse !== 'function') throw new Error('Reading config.yml requires Bun with YAML support')
  try {
    const ssr = Bun.YAML.parse(raw)?.inertia?.ssr ?? {}
    if (typeof ssr !== 'object' || Array.isArray(ssr)) throw new Error()
    return ssr
  } catch {
    // Parse errors can quote unrelated credentials from the shared YAML file.
    throw new Error('Invalid SSR configuration file')
  }
}

export default function start(render: Parameters<typeof createServer>[0]) {
  const parent = process.env.WELD_SSR_PARENT
  if (parent) {
    // The official server factory does not expose the bound ephemeral port.
    // Reuse its render callback but keep this private listener render-only.
    const token = process.env.WELD_SSR_KEY
    if (!token) throw new Error('Missing managed SSR credentials')
    const server = Bun.serve({
      hostname: process.env.INERTIA_SSR_HOST,
      port: Number(process.env.INERTIA_SSR_PORT),
      async fetch(request: Request) {
        if (request.headers.get('X-Weld-SSR') !== token) return new Response(null, { status: 403 })
        const path = new URL(request.url).pathname
        if (path === '/health') return Response.json({ status: 'OK' })
        if (path !== '/render' || request.method !== 'POST') return new Response(null, { status: 404 })
        try {
          return Response.json(await render(await request.json()))
        } catch {
          return new Response(null, { status: 500 })
        }
      },
    })
    console.log('weld:ssr:ready:' + server.port)
    // stdin is consumed by the bundle itself, so EOF cannot signal parent death.
    setInterval(() => {
      if (process.ppid !== Number(parent)) process.exit(0)
      try { process.kill(Number(parent), 0) } catch { process.exit(0) }
    }, 1000)
    return render
  }
  const ssr = settings()
  const host = (process.env.INERTIA_SSR_HOST ?? ssr.host ?? '127.0.0.1')
  const rawPort = process.env.INERTIA_SSR_PORT ?? (ssr.port === 0 ? 13714 : ssr.port ?? 13714)
  if (typeof host !== 'string' || (!isIP(host.trim()) && !/^[a-zA-Z0-9_.-]+$/.test(host.trim()))) {
    throw new Error('inertia.ssr.host must be a hostname or IP address without a port')
  }
  const port = Number(rawPort)
  if (!/^\d+$/.test(String(rawPort).trim()) || !Number.isInteger(port) || port < 1 || port > 65535) {
    throw new Error('inertia.ssr.port must be between 1 and 65535')
  }
  return createServer(render, { host: host.trim(), port })
}

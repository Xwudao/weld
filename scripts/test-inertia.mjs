// Opt-in smoke test: node scripts/test-inertia.mjs /absolute/path/to/weld
// Requires Playwright (optionally via NODE_PATH), Chromium, pnpm, Go and Bun.
import assert from 'node:assert/strict'
import { spawn, execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'

const { chromium } = createRequire(import.meta.url)('playwright')
const weld = resolve(process.argv[2])
const root = mkdtempSync(join(tmpdir(), 'weld-inertia-'))
const cwd = join(root, 'demo')
const children = new Set()
const env = { ...process.env, WELD_VITE_ORIGIN: '', INERTIA_DEV_ORIGIN: '', INERTIA_DEV_BACKEND: '' }
for (const key of Object.keys(env)) if (key.startsWith('INERTIA_SSR_')) delete env[key]
async function port() {
  const socket = createServer().listen(0, '127.0.0.1')
  await once(socket, 'listening')
  const result = socket.address().port
  socket.close()
  return result
}
function start(command, args, extra = {}) {
  const child = spawn(command, args, { cwd, env: { ...env, ...extra }, stdio: ['pipe', 'inherit', 'inherit'] })
  children.add(child)
  return child
}
async function stop(child) {
  if (child.exitCode === null && !child.signalCode) {
    const done = once(child, 'exit')
    child.kill('SIGTERM')
    await done
  }
  children.delete(child)
}
async function ready(url, child) {
  for (let i = 0; i < 150; i++) {
    assert.equal(child.exitCode, null, `process exited before ${url}`)
    try { if ((await fetch(url)).ok) return } catch {}
    await sleep(200)
  }
  throw new Error(`timeout waiting for ${url}`)
}
function file(name, value) {
  const path = join(cwd, name)
  mkdirSync(join(path, '..'), { recursive: true })
  writeFileSync(path, value)
}
let browser
try {
  env.HTTP_ADDR = `127.0.0.1:${await port()}`
  const origin = `http://${env.HTTP_ADDR}`
  const vitePort = await port()
  const vite = `http://127.0.0.1:${vitePort}`
  const ssrPort = await port()
  const ssr = `http://127.0.0.1:${ssrPort}`
  const run = (...args) => execFileSync(weld, args, { cwd: existsSync(cwd) ? cwd : root, env, stdio: 'inherit' })
  run('new', 'demo', '--module', 'example.com/demo')
  run('add', 'page', 'home', '--with-dependencies')
  run('add', 'page', 'about')
  run('add', 'page', 'article', '--crud')
  run('routes', 'generate', '--check')
  file('web/src/routes.test.ts', `import { article, home, route } from '@/routes'
article.show(42)
route('article.show', 'a/b')
home.index()
// @ts-expect-error missing path argument
article.show()
// @ts-expect-error no extra arguments
home.index(42)
// @ts-expect-error incorrect type
article.show(true)
// @ts-expect-error unknown route
route('article.missing')
// @ts-expect-error wrong arity
route('article.show')
`)
  // An adopted fixture exercises real visits and form responses without
  // adding test-only routes or a browser dependency to the shipped starter.
  file('internal/pages/probe/page.go', `package probe
import (
 "net/http"
 "example.com/demo/internal/httpx"
 "example.com/demo/internal/inertiaapp"
)
type Page struct { app *inertiaapp.App }
func NewPage(app *inertiaapp.App) *Page { return &Page{app} }
func (p *Page) Register(router *httpx.Router) {
 router.Get("/probe", func(w http.ResponseWriter,r *http.Request) {
  props := inertiaapp.Props{}
  if r.URL.Query().Has("invalid") { props["errors"] = map[string]string{"title":"required"} }
  p.app.Render(w,r,"Probe/Index",props)
 })
 router.Post("/probe", func(w http.ResponseWriter,r *http.Request) {
  http.Redirect(w,r,"/probe?invalid",http.StatusSeeOther)
 })
 for _, method := range []string{"PUT", "PATCH", "DELETE"} {
  router.Handle(method+" /probe", http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) { w.WriteHeader(204) }))
 }
}
`)
  file('web/src/pages/Probe/Index.tsx', `import { Link, useForm } from '@inertiajs/react'
import { useEffect } from 'react'
export default function Probe() {
  useEffect(() => { document.documentElement.dataset.ready = 'yes' }, [])
  const form = useForm({ title: '' })
  return <main><button onClick={() => form.post('/probe')}>Submit</button>
    <p>{form.errors.title}</p><Link href="/about">Next</Link></main>
}
`)
  run('add', 'page', 'probe', '--adopt')
  file('weld.yml', `dev:\n  frontend:\n    cmd: run dev --host 127.0.0.1 --port ${vitePort}\n`)
  file('internal/web/dist/assets/obsolete.js', 'obsolete')
  run('build')
  assert(!existsSync(join(cwd, 'internal/web/dist/assets/obsolete.js')))
  assert(existsSync(join(cwd, 'internal/web/dist/.gitkeep')))
  browser = await chromium.launch({ executablePath: process.env.CHROME_BIN })
  const page = await browser.newPage()
  page.setDefaultTimeout(10000)
  const errors = []
  page.on('pageerror', err => { console.error(err.message); errors.push(err.message) })
  page.on('console', msg => { if (/hydration|did not match|Minified React error/.test(msg.text())) errors.push(msg.text()) })
  async function visit(base, rendered) {
    const response = await page.goto(base + '/probe')
    assert.equal(response.status(), 200)
    assert.equal((await response.text()).includes('>Submit</button>'), rendered)
    // An SSR button can be visible before React has attached handlers.
    await page.waitForFunction(() => document.documentElement.dataset.ready === 'yes')
    await page.evaluate(() => { window.noReload = true })
    await page.getByText('Submit').click()
    await page.getByText('required').waitFor()
    await page.getByText('Next').click()
    await page.waitForURL(base + '/about')
    await page.locator('h1').waitFor()
    assert.equal(await page.evaluate(() => window.noReload), true)
    assert.deepEqual(errors, [])
  }
  async function resource(base) {
    await page.goto(base + '/article')
    await page.getByText('Create Article').click()
    await page.waitForURL(base + '/article/create')
    await page.getByText('Save').click()
    await page.getByRole('alert').waitFor()
    await page.getByLabel('Title').fill('New article')
    await page.getByText('Save').click()
    await page.waitForURL(/\/article\/\d+$/)
    await page.getByRole('heading', { name: 'New article' }).waitFor()
    await page.getByText('Edit').click()
    await page.getByLabel('Title').fill('Revised article')
    await page.getByText('Save').click()
    await page.getByRole('heading', { name: 'Revised article' }).waitFor()
    await page.getByText('Delete').click()
    await page.waitForURL(base + '/article')
    await page.getByText('No records yet.').waitFor()
    assert.deepEqual(errors, [])
  }
  let go = start('./bin/demo', [])
  await ready(origin, go)
  await visit(origin, false)
  await stop(go)
  assert(!existsSync(join(cwd, 'bin/ssr')))
  // Managed SSR works from the executable alone, even after removing the
  // staged bundle. A missing runtime must leave a usable CSR app.
  rmSync(join(cwd, 'internal/inertiassr/dist/app.js'))
  file('config.yml', 'inertia:\n  ssr:\n    enabled: true\n')
  go = start('./bin/demo', [], { INERTIA_SSR_BUN: join(root, 'missing-bun') })
  await ready(origin, go)
  await visit(origin, false)
  await stop(go)
  go = start('./bin/demo', [])
  await ready(origin, go)
  await visit(origin, true)
  await resource(origin)
  if (process.platform !== 'win32') {
    const childPID = () => Number(execFileSync('pgrep', ['-P', String(go.pid)], { encoding: 'utf8' }).trim())
    const pid = childPID()
    assert(Number.isSafeInteger(pid) && pid > 1)
    process.kill(pid, 'SIGKILL')
    const rendered = async () => (await (await fetch(origin + '/probe')).text()).includes('data-server-rendered="true"')
    assert.equal(await rendered(), false)
    for (let i = 0; i < 80 && !(await rendered()); i++) await sleep(100)
    await visit(origin, true)
    const replacement = childPID()
    assert.notEqual(replacement, pid)
    await stop(go)
    assert.throws(() => process.kill(replacement, 0), { code: 'ESRCH' })
  } else {
    await stop(go)
  }
  // External mode keeps the same independent renderer as before.
  const yaml = `inertia:\n  ssr:\n    enabled: true\n    mode: external\n    host: 127.0.0.1\n    port: ${ssrPort}\n    timeout: 2s\n`
  file('config.yml', yaml)
  const bundle = 'web/dist-ssr/app.js'
  let bun = start('bun', [bundle])
  await ready(ssr + '/health', bun)
  go = start('./bin/demo', [])
  await ready(origin, go)
  await visit(origin, true)
  await stop(bun)
  await visit(origin, false)
  bun = start('bun', [bundle])
  await ready(ssr + '/health', bun)
  await visit(origin, true)
  await stop(go)
  // Run the same artifact on a second port without rebuilding and check
  // that Go can override the YAML destination while both services are up.
  const otherPort = await port()
  const other = 'http://127.0.0.1:' + otherPort
  file('alternate.yml', yaml)
  const second = start('bun', [bundle, '--config', 'alternate.yml'], { INERTIA_SSR_PORT: String(otherPort) })
  await ready(other + '/health', second)
  assert.equal((await fetch(ssr + '/health')).status, 200)
  await stop(bun)
  go = start('./bin/demo', [], { INERTIA_SSR_URL: other + '/render' })
  await ready(origin, go)
  await visit(origin, true)
  await stop(go)
  await stop(second)
  const dev = start(weld, ['dev'])
  await ready(origin, dev)
  await ready(vite + '/@vite/client', dev)
  await visit(vite, true)
  await resource(vite)
  for (const method of ['PUT', 'PATCH', 'DELETE']) {
    const res = await fetch(vite + '/probe', { method, headers: { 'X-Inertia': 'true' } })
    assert.equal(res.status, 204, method)
  }
  console.log('Inertia browser smoke test passed')
} finally {
  await browser?.close()
  for (const child of children) await stop(child)
  rmSync(root, { recursive: true, force: true })
}

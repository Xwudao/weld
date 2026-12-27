# Inertia v3 + React + Vite in weld

`weld add inertia` gives a weld project a React 19 + [Inertia v3](https://inertiajs.com)
frontend whose pages are rendered by Go: Go decides which component renders and
with which props, React draws it, and Vite builds both the browser assets and an
optional single-file SSR bundle. Page groups live beside business modules and
are generated with `weld add page <name>`.

## Quick start

```sh
weld new demo --module example.com/demo
cd demo
weld add inertia --with-dependencies   # installs config, loom, http, inertia
weld add page articles                 # internal/pages/articles + web/src/pages/Articles/Index.tsx
weld add page article --crud          # runnable in-memory resource example
weld add module articles               # optional JSON API under /api/articles
weld routes generate                  # typed web/src/routes.ts (also refreshed by weld build/dev)
weld dev                               # Go backend :8080 + Vite dev server :5173
```

`weld dev` starts two processes, not three: the Vite dev server proxies browser
navigations and `/api` to the Go server and serves Inertia SSR itself at
`/__inertia_ssr`, so no separate Bun process is involved. Open the URL weld
prints for the frontend. `weld dev` stops both on exit. The Vite proxy follows
`config.yml`'s `http.addr`: `weld dev` reads it and injects `WELD_DEV_BACKEND`
into the frontend, so changing the Go port does not leave Vite proxying the old
one.

The backend only loads Vite assets during a supervised session
(`WELD_VITE_ORIGIN`), never because of `APP_ENV`. A standalone binary
uses embedded assets even with the default local configuration. For a custom
port pass `--port 5199` in `dev.frontend.cmd`; Vite fails rather than silently
switching ports. `INERTIA_DEV_ORIGIN` overrides the Vite origin in dev.
The proxy forwards Inertia visits and form submissions as well as documents.
Its target precedence is `WELD_DEV_BACKEND`, `INERTIA_DEV_BACKEND`,
`HTTP_ADDR`, `config.yml`'s `http.addr`, then `:8080`. `weld dev` sets
`WELD_DEV_BACKEND` from `config.yml`; set `WELD_DEV_BACKEND` or
`INERTIA_DEV_BACKEND` only for a custom `--config` path, `--addr`, a backend
command with its own address flag, or HTTPS. If `config.yml` is in
`dev.backend.watch` and its `http.addr` changes, `weld dev` restarts both the
backend and frontend so the proxy target is refreshed.

Requires Node.js `^20.19.0 || >=22.12.0`, pnpm 12 (or npm/yarn via
`weld.yml`'s `dev.frontend.pm`), and a Go toolchain. Bun is optional and only
needed when production SSR is enabled; the client build and SSR bundle are
produced by Vite/Node.

## `web` or `inertia` — not both

| | `web` (SPA) | `inertia` |
| --- | --- | --- |
| Document | static `web/index.html` shell embedded by Go | root template rendered by Go (`internal/inertiaapp/template/app.gohtml`) |
| Routing | client-side React router | Go routes (`Register(*httpx.Router)`) + Inertia visits |
| Data | React fetches `/api/...` | Go page handler passes props; React never fetches for a page |
| Unknown page | SPA falls back to `index.html` | Go renders Inertia `NotFound` with HTTP 404 |
| SSR | none | optional Bun service configured in `config.yml` or via environment |
| Build output | `internal/web/dist` | one binary embedding the client and SSR renderer |

The two capabilities declare `exclusiveGroup: "frontend"`. Installing one when
the other is already recorded — or requesting both in one command — fails
before any file is written:

```
weld: cannot add "inertia": frontend capability "web" is already installed
weld: cannot add "web": frontend capability "inertia" is already installed
```

Nothing is uninstalled, converted or overwritten automatically. To switch an
existing project, create a new project with `inertia` and move your code over.

## What `weld add inertia` writes

- `internal/inertiaapp/` — the Go runtime: `App.Render` / `RenderStatus` /
  `NotFound` / `Error`, `Props`, `WithoutSSR()`, shared-prop and root-template
  seams (`shared.go`, `template/app.gohtml`), and tests.
- `internal/web/` — the embedded asset handler (`dist/.vite/manifest.json`, entry
  `inertia.html`) that mounts on `/`, reserves `/api/` (unknown API paths stay a
  plain 404), and hands unknown browser navigations to the Inertia `NotFound` page.
- `internal/inertiassr/` — the embedded SSR bundle input and managed Bun
  lifecycle.
- `internal/pages/home/` — the shipped home page group, mounted at `/` and
  rendered as `Home/Index`; it is recorded in `weld.json` like any added page.
- `web/` — `app.tsx` (resolves pages with `import.meta.glob`), `DefaultLayout.tsx`,
  `pages/Home/Index.tsx`, `pages/NotFound.tsx`, `pages/Error.tsx`, `vite.config.ts`,
  SSR/dev plugins, `check-ssr-bundle.mjs`, the `@/` alias and the generated
  `src/routes.ts` helper. `@/` maps to `web/src/`.
- Snippets — a `Makefile` web region, `.gitignore` entries (client dist, SSR
  dist, node_modules) and the `github.com/petaki/inertia-go` require in `go.mod`.

The regenerated Loom graph provides `inertiassr.New`, `inertiaapp.NewShared` and
`inertiaapp.New`, mounts `web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler())`,
and registers every page group by calling its `Register(*httpx.Router)`.

## Pages

`weld add page <name>` requires `inertia`; pass `--with-dependencies` to install
it (and its `http` chain) in the same plan.

```
internal/pages/<name>/page.go        type Page, NewPage(...), Register(*httpx.Router)
internal/pages/<name>/page_test.go   httptest test of the default route
web/src/pages/<Title>/Index.tsx       React component rendered as <Title>/Index
```

The page is mounted at `/<name>` and rendered as `<Title>/Index`
(`articles` → `Articles/Index` → `web/src/pages/Articles/Index.tsx`). Names must
be lower-case Go package names (`^[a-z][a-z0-9]*$`, not a Go keyword, not `api`,
`assets` or `route`). Page files are written once under `page:<name>` with the
seam role: a later add or upgrade never rewrites them.

```sh
# A resource starter with list, create, show, edit, update and delete routes.
# Records are temporary and process-local; replace them with an injected service
# and add authorization before real use. The route file also needs your normal
# CSRF protection for state-changing forms.
weld add page article --crud
```

`--crud` writes `Index`, `Create`, `Edit`, `Show` and `Form` React pages,
named Go routes and an `httptest` resource test. It cannot overwrite an
existing page or be combined with `--adopt`. The generated handlers intentionally
use the same Page → Service direction later; the in-memory store is a starter,
not a database integration.

More routes in one page group: add a handler method in the same package and a
`router.Get("/articles/{id}", p.Show, httpx.Name("article.show"))` line in
`Register`; read the parameter with `r.PathValue("id")`. Route names are
unique, independent of `httpx.Operation` (which belongs to JSON API contract
clients), and use the same path/policy resolution as `weld routes`.

### Named routes and the TypeScript helper

`httpx.Name("article.show")` records a reverse-routing key on any typed
endpoint or raw `Router` registration; `httpx.Router.URL` builds the escaped
relative path in Go:

```go
path, err := router.URL("article.show", id) // "/article/42"
```

`weld routes generate` reads named page routes and writes `web/src/routes.ts`
(also run automatically by `weld build`, `weld dev`, `weld deploy` and
`weld release`). Commit the generated file; `weld routes generate --check`
fails when it is missing or stale. The file is protected from local edits:
weld refuses to overwrite an edited or hand-written file.

```tsx
import { Link } from '@inertiajs/react'
import { article, home, route } from '@/routes'

<Link href={home.index()}>Home</Link>
<Link href={article.show(id)}>Details</Link>
<Link href={route('article.show', id)}>Details</Link>
```

Every group name is a typed export and every path helper checks its arguments.
Values are path-segment escaped; a final `{path...}` rest wildcard may contain
slashes. The file contains only named routes and generated code headers, so do
not hand-edit it; run `weld routes generate` after changing Go registrations.

Register an existing hand-written package instead:

```sh
weld add page articles --adopt
```

`--adopt` checks the package declares type `Page`, `NewPage` and a `Register`
method on `*Page`, records and mounts it, writes no Go file, and leaves the
component directory alone if your component already exists.

Render a page from a handler:

```go
func (p *Page) Index(w http.ResponseWriter, r *http.Request) {
    p.app.Render(w, r, "Articles/Index", inertiaapp.Props{"title": "Articles"})
}

// A 404 or error from the service becomes an Inertia error page:
if err != nil {
    p.app.Error(w, r, err) // maps httpx.NotFound / HTTPError; unknown errors are 500
}
```

`RenderStatus` sets a non-200 page status. `WithoutSSR()` renders that one page
client-side (for per-user props or a component SSR cannot render); guards still
run in Go before `Render`.

Component resolution: `web/src/app.tsx` maps component names to
`./pages/<Name>.tsx` via `import.meta.glob`. A missing component throws
`Inertia page not found: <Name> (expected ./pages/<Name>.tsx)` at render time.

## Module integration (Page → Service → Repository)

A page reads data from injected services, never by calling the app's own JSON
API over HTTP. Keep one direction: `Page → Service → Repository`.

1. `weld add module articles` creates `internal/modules/articles` with a
   `Service` interface and `NewService` constructor, mounted at `/api/articles`.
2. Edit the page to depend on that service:

   ```go
   type Page struct {
       app     *inertiaapp.App
       service articles.Service
   }

   func NewPage(app *inertiaapp.App, service articles.Service) *Page {
       return &Page{app: app, service: service}
   }
   ```

3. Run `make generate` (or any `weld add`) so the Loom graph wires
   `articles.NewService` into `articles.NewPage`. The starter tests construct a
   page directly; supply a fake if the handler uses the new service.

Modules stay independent of pages and Inertia: a module never imports a page
package, and the JSON API remains usable by scripts and tests. A module and a
page may share a name; the graph gives the page import alias `<name>page`
(with a numeric suffix if that collides with a module package name).

Page props are serialized into the HTML document (and into SSR requests): map
database rows to a small page DTO and never pass password hashes, tokens or raw
entities.

## Props and shared data

`internal/inertiaapp/shared.go` is the per-request shared-props seam
(`NewShared` → `Props(r *http.Request)`); page props win over a shared prop of
the same name. Return fresh maps per request — nothing a handler stores there
may outlive the request.

## Partial reloads, deferred props, forms and redirects

The Go runtime wraps inertia-go v1.18's native protocol through request-scoped
helpers, so a page handler can opt into Inertia's partial visits without leaving
the page DTO model:

```go
// Evaluated only on a partial reload that asks for "comments":
// router.reload({ only: ['comments'] })
r = p.app.WithOptionalProp(r, "comments", func() any { return p.service.ListComments() })

// Withheld from the first page (listed under page.deferredProps) and loaded by
// the client's deferred reload:
r = p.app.WithDeferredProp(r, "stats", func() any { return p.service.Stats() }, "default")

// A prop set through Render's Props map wins over WithProp of the same key.
r = p.app.WithProp(r, "flash", "saved")

// Inertia location visit: 409 + X-Inertia-Location for X-Inertia requests,
// 302 for plain browser requests.
p.app.Location(w, r, "/articles/2")
```

A request with `X-Inertia-Partial-Component` and `X-Inertia-Partial-Data` /
`X-Inertia-Partial-Except` receives only the requested props (plus `errors`),
and unrequested lazy props are never evaluated. Validation errors travel as the
page's `errors` prop — pass `inertiaapp.Props{"errors": map[string]string{"email": "required"}}`
(or redirect back with the errors in props) instead of the JSON API envelope.
weld generates no session or CSRF subsystem: state-changing forms in a project
should use its own CSRF protection and the existing middleware/policy chain.

## SSR

A standalone binary serves CSR by default. For server rendering, install Bun
on the target host (tested with Bun 1.4.2), then edit the existing block in
`config.yml`, **not** `weld.yml`:

```yaml
inertia:
  ssr:
    enabled: true
```

Run `weld build` and launch just `./bin/demo` from the project root or pass
`--config /path/to/config.yml`. You do not need a JS file or node_modules on
the host. The binary contains the renderer, not the Bun runtime. Changing
settings requires restarting the Go service, not rebuilding.

### Managed mode (default)

The HTTP graph runs the embedded bundle through `bun --no-env-file --no-install -`
on stdin, without extracting files. No child starts during graph construction,
CLI commands that do not start HTTP, or `weld dev` (which uses Vite's renderer).
The child receives a minimal environment, not application secrets. Pass page
data as props; do not rely on Go's environment in your React code.

| Setting under `inertia.ssr` | Default | Environment override |
| --- | --- | --- |
| enabled | false | INERTIA_SSR_ENABLED |
| mode | managed | INERTIA_SSR_MODE |
| bun | bun (resolved via PATH; may be an absolute path) | INERTIA_SSR_BUN |
| host | 127.0.0.1 | INERTIA_SSR_HOST |
| port | 0 (automatic; 13714 for external) | INERTIA_SSR_PORT |
| timeout | 2s per render | INERTIA_SSR_TIMEOUT |

Bun binds directly to an OS-assigned loopback port and reports it to Go.
This avoids port conflicts across projects; only the public HTTP ports need
to differ. Managed listeners require a loopback address and a per-child
credential. After a health check, Go logs `managed Inertia SSR ready`.
A missing bundle, missing Bun or failed startup leaves the app usable in CSR.
Failed child launches and crashes retry after 1, 2, 4, 8, 16, then 30 seconds.
After a healthy restart SSR resumes automatically. Shutdown drains HTTP before
stopping Bun. The child also checks its parent once a second for abrupt exits.

### External mode

To manage Bun independently, set `mode: external` with `enabled: true`, a
private `host` and a fixed `port`. Deploy the matching `web/dist-ssr/app.js`
and run `bun web/dist-ssr/app.js` independently. It reads host and port from
`./config.yml` or `--config path` at startup. A missing implicit file uses
defaults. Supply a minimal file to avoid sharing unrelated app credentials.
Both processes honor the host and port overrides. Use one private port per
project and do not publicly expose the standalone service, including its
`/shutdown` endpoint.

A nonempty `INERTIA_SSR_URL` forces external SSR even if disabled in YAML.
It overrides the Go destination, not the Bun listener. For separate containers,
set it to e.g. `http://ssr:13714/render` in Go. Unset it for managed mode.
`weld dev` always uses Vite instead.

### Failure behaviour

- SSR unreachable, non-2xx (redirects are never followed), invalid JSON,
  blank body, wrong shape or larger than 8 MB:
  the page degrades to client-side rendering with a warning log, never 502.
- SSR slower than `INERTIA_SSR_TIMEOUT` (default `2s`): same fallback; the
  request is cancelled.
- `X-Inertia` partial visits and `WithoutSSR` pages never contact SSR.

Other environment variables: `INERTIA_DEV_ORIGIN` (Vite dev origin, default
`http://localhost:5173`), `INERTIA_VERSION` (asset version; defaults to a hash
derived from the client manifest), `INERTIA_APP_URL` (absolute origin for
`X-Inertia-Location`).

## Build, Docker, deploy, upgrade

**Managed SSR:** upgrade inertia and loom together. Merge the configuration
markers and YAML settings, ignore the generated renderer except its `.gitkeep`,
remove the old Makefile copy into `bin/ssr`, regenerate Dockerfiles and rebuild.
For standalone deployment explicitly select `external`.

**Upgrading to inertia 0.7:** run `weld upgrade inertia`; if you customized
`web/vite.config.ts`, merge the SSR-only `minify: true` build option, then
rebuild. The embedded `app.js` is minified before `go:embed`; keep
`web/dist-ssr/app.js.map` locally if you need readable SSR stack traces.

**Upgrading to inertia 0.5 and http 0.12:** run `weld upgrade inertia http`
(and `loom` if it is behind). Merge the `home` page seam so its registration
uses `httpx.Name("home.index")`, merge `@/` alias/layout changes, regenerate
`web/src/routes.ts` with `weld routes generate`, and add names to your own page
routes. The generated route helpers are refreshed by `weld build` and
`weld dev`; the route table now lists page routes instead of marking them
unread.

**Upgrading from inertia 0.1:** merge the seam diff for
`internal/inertiaapp/template/app.gohtml` before deploying. In the non-SSR
branch replace the old div with a `data-page` attribute with:

```html
<script data-page="app" type="application/json">{{ pageJSON .page }}</script>
<div id="app"></div>
```

The v3 client reads the JSON script on both standalone CSR and SSR fallback.
The `pageJSON` helper in the updated runtime HTML-escapes JSON; do not inject
raw user data. Review the Makefile changes in the upgrade notes as well.

- `make build`, `weld build`: installs web dependencies when configured, runs
  `typecheck`, `build:client`, `build:ssr` and `check:ssr-bundle`, builds the Go binary with
  both frontend artifacts embedded. The SSR build minifies `web/dist-ssr/app.js`
  so the embedded bundle is smaller; the source map stays beside it for local
  debugging but is not embedded. The checker atomically stages only the verified
  minified `web/dist-ssr/app.js` as `internal/inertiassr/dist/app.js` before compilation.
  `weld build` also refreshes `web/src/routes.ts` from named page routes first
  (`make build` uses the checked-in helper; `build.web: false` requires matching
  prebuilt embed inputs or omit the renderer for CSR only). Use `weld build
  --dry-run` to inspect the steps without writes.
- `weld doctor` checks the Inertia files, recorded page packages, unregistered
  page packages under `internal/pages`, the built client manifest, the SSR
  bundle, and (only when SSR points at a loopback host) whether
  `bun` is in `PATH`.
- `weld docker init` writes a Dockerfile whose web stage builds the client and
  SSR bundle and declares an optional `ssr` stage (`docker build --target ssr`,
  `oven/bun`), with `INERTIA_SSR_HOST=0.0.0.0` inside the image only. The default
  final image runs Go as a non-root user and includes Bun for managed mode.
  For standalone SSR use a private Docker network and set the Go endpoint above.
- `weld deploy` uploads and `weld release` checksums the Go binary including
  both bundles. Only external deployments need to distribute JS separately.
- `weld upgrade` moves the `inertia` payload forward without touching seams
  (`shared.go`, the root template, `app.tsx`, layouts, page groups) and reports
  edited payload files as advisories to fold in. Upgrading an existing `web`
  project moves `web` forward as an SPA and never converts it to Inertia.
- `weld routes` lists Inertia page routes alongside module routes; `weld http
  export` still exports only typed JSON API operations and never page routes.

## Troubleshooting

- **`Inertia page not found: Articles/Index`** — no
  `web/src/pages/Articles/Index.tsx`, or the component name Go passes does not
  match the file path under `web/src/pages`.
- **Page answers 500 with a missing-asset diagnostic** — the client build has
  not run. Run `pnpm --prefix web run build:client` or `weld build`. In
  development, use `weld dev` so Vite serves the modules.
- **SSR enabled but pages render client-side** — check the Go log for
  the SSR fallback warning: the SSR process is down, unreachable, timed out, or
  returned something that is not `{"head": [...], "body": "..."}`.
- **`weld add inertia` says `frontend capability "web" is already installed`** —
  the project is an SPA; the two are mutually exclusive. Start a new project for
  Inertia.
- **`weld add page articles` says `page "articles" requires capability "inertia"`**
  — run `weld add inertia --with-dependencies`, or pass `--with-dependencies`
  to `add page`.
- **`internal/pages/foo` exists but is not mounted** — it is not recorded in
  `weld.json`; run `weld add page foo --adopt` (or delete it). `weld doctor`
  lists such packages.
- **A page's `NewPage` signature changed and the graph no longer compiles** —
  run `make generate` and update the page's own `page_test.go` to the new
  signature.
- **`weld build` fails at `check:ssr-bundle`** — the SSR build produced more
  than the single `app.js` or referenced external modules; check the SSR
  plugins in `web/plugins/` and `web/vite.config.ts`.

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
weld add module articles               # optional JSON API under /api/articles
weld dev                               # Go backend :8080 + Vite dev server :5173
```

`weld dev` starts two processes, not three: the Vite dev server proxies browser
navigations and `/api` to the Go server and serves Inertia SSR itself at
`/__inertia_ssr`, so no separate Bun process is involved. Open the URL weld
prints for the frontend. `weld dev` stops both on exit.

The backend only loads Vite assets during a supervised session
(`WELD_VITE_ORIGIN`), never because of `APP_ENV`. A standalone binary
uses embedded assets even with the default local configuration. For a custom
port pass `--port 5199` in `dev.frontend.cmd`; Vite fails rather than silently
switching ports. `INERTIA_DEV_ORIGIN` overrides the Vite origin in dev.
The proxy forwards Inertia visits and form submissions as well as documents.
It uses `HTTP_ADDR` or localhost:8080 by default; set
`INERTIA_DEV_BACKEND=http://localhost:9000` for a custom backend in config.yml
or a backend command with its own address flag.

Requires Node.js `^20.19.0 || >=22.12.0`, pnpm 12 (or npm/yarn via
`weld.yml`'s `dev.frontend.pm`), and a Go toolchain. Bun is only needed to run
the production SSR bundle.

## `web` or `inertia` — not both

| | `web` (SPA) | `inertia` |
| --- | --- | --- |
| Document | static `web/index.html` shell embedded by Go | root template rendered by Go (`internal/inertiaapp/template/app.gohtml`) |
| Routing | client-side React router | Go routes (`Register(*httpx.Router)`) + Inertia visits |
| Data | React fetches `/api/...` | Go page handler passes props; React never fetches for a page |
| Unknown page | SPA falls back to `index.html` | Go renders Inertia `NotFound` with HTTP 404 |
| SSR | none | optional Bun service configured in `config.yml` or via environment |
| Build output | `internal/web/dist` | `internal/web/dist` + SSR bundle `web/dist-ssr/app.js` |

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
- `internal/pages/home/` — the shipped home page group, mounted at `/` and
  rendered as `Home/Index`; it is recorded in `weld.json` like any added page.
- `web/` — `app.tsx` (resolves pages with `import.meta.glob`), `DefaultLayout.tsx`,
  `pages/Home/Index.tsx`, `pages/NotFound.tsx`, `pages/Error.tsx`, `vite.config.ts`,
  SSR/dev plugins and `check-ssr-bundle.mjs`.
- Snippets — a `Makefile` web region, `.gitignore` entries (client dist, SSR
  dist, node_modules) and the `github.com/petaki/inertia-go` require in `go.mod`.

The regenerated Loom graph provides `inertiaapp.NewShared` and `inertiaapp.New`,
mounts `web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler())`, and
registers every page group by calling its `Register(*httpx.Router)`.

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
be lower-case Go package names (`^[a-z][a-z0-9]*$`, not a Go keyword, not `api`
or `assets`). Page files are written once under `page:<name>` with the seam
role: a later add or upgrade never rewrites them.

More routes in one page group: add a handler method in the same package and a
`router.Get("/articles/{id}", p.Show)` line in `Register`; read the parameter
with `r.PathValue("id")`.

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

SSR is optional. Go never installs or starts Bun. For a standalone binary the
default is client-side rendering. To enable SSR, edit the existing block in
`config.yml` (not `weld.yml`):

```yaml
inertia:
  ssr:
    enabled: true
    host: "127.0.0.1"
    port: 13714
    timeout: 2s
```

After `weld build`, run these in separate terminals from the project directory:

```sh
bun bin/ssr/app.js
./bin/demo
```

Both processes read `./config.yml` **relative to their working directory**.
If started from `bin/`, use `bun ssr/app.js --config ../config.yml` and
`./demo --config ../config.yml`, or provide a local `bin/config.yml`.
Bun needs YAML support (`Bun.YAML.parse`) when reading a file. A missing
implicit file lets the self-contained bundle run with environment/defaults;
an unreadable or missing explicit file fails startup. Go still requires its
usual configuration. Restart both after edits; no rebuild is needed.

Use separate HTTP and SSR ports for every project. For example:

| Project | http.addr | inertia.ssr.port | Go sends page objects to |
| --- | --- | --- | --- |
| A | :8080 | 13714 | http://127.0.0.1:13714/render |
| B | :8081 | 13715 | http://127.0.0.1:13715/render |

The two bundles contain different pages; do not share one renderer. Keep
`/render`, `/health` and `/shutdown` private. In a separate trust domain,
give Bun a minimal file with just the SSR host/port rather than exposing
application credentials. Go sends page props only to the configured renderer.

Runtime overrides take precedence over YAML, then defaults:

- `INERTIA_SSR_HOST`, `INERTIA_SSR_PORT`: both processes. Default
  `127.0.0.1:13714`. Use an unbracketed IPv6 host. Wildcard bind addresses
  map to loopback for Go. Set the same overrides on both processes.
- `INERTIA_SSR_ENABLED`, `INERTIA_SSR_TIMEOUT`: Go only (false and 2s by
  default). The flag controls requests, not the separately started Bun process.
- A nonempty `INERTIA_SSR_URL` takes precedence over the enable flag and the
  derived Go endpoint for backwards compatibility and remote renderers. It does
  not change the Bun listener. Unset it to use YAML or turn SSR off.
- `weld dev` uses Vite's built-in renderer instead, regardless of the production
  endpoint. It does not bind a Bun port.

Failure behaviour:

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

**Upgrading to inertia 0.3:** run `weld upgrade inertia`, review the marker
advisories and merge both `configfields` and `configenv` into
`internal/config/config.go`. Add the supplied SSR block to `config.yml` and
`config.example.yml`. Until the Go markers are merged, the older environment-only
configuration remains in effect. Resolve the advisories after checking the
changes. Build and distribute both artifacts once to get the runtime wrapper.
For an existing Dockerfile set `ENV INERTIA_SSR_HOST=0.0.0.0` in the private
Bun runtime stage; a build-stage value alone no longer sets the bind address.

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
  the client build embedded, and copies `web/dist-ssr/app.js` to
  `<output>/ssr/app.js` (`bin/ssr/app.js` by default). Vite cleans obsolete client assets.
  `weld build` replaces the bundle atomically only after Go builds succeed;
  never deploy artifacts from a failed build. With `build.web: false` you
  must provide a matching prebuilt bundle or remove the source bundle for
  CSR only. Use `weld build --dry-run` to inspect the steps without writes.
- `weld doctor` checks the Inertia files, recorded page packages, unregistered
  page packages under `internal/pages`, the built client manifest, the SSR
  bundle, and (only when SSR points at a loopback host) whether
  `bun` is in `PATH`.
- `weld docker init` writes a Dockerfile whose web stage builds the client and
  SSR bundle and declares an optional `ssr` stage (`docker build --target ssr`,
  `oven/bun`), with `INERTIA_SSR_HOST=0.0.0.0` inside the image only. The default
  final image stays the Go binary; put both containers on an internal network
  and set `INERTIA_SSR_URL=http://<ssr container>:13714/render` on the app.
- `weld deploy` uploads and `weld release` checksums the Go binary; the SSR bundle in
  `<output>/ssr/app.js` is not part of the binary, so deploy it separately if
  you want SSR in production (both commands print a reminder).
- `weld upgrade` moves the `inertia` payload forward without touching seams
  (`shared.go`, the root template, `app.tsx`, layouts, page groups) and reports
  edited payload files as advisories to fold in. Upgrading an existing `web`
  project moves `web` forward as an SPA and never converts it to Inertia.
- `weld routes` / `weld http export` never export page routes as JSON API
  operations; the route table lists them as unread instead.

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

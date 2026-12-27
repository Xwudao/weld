# inertia capability (payload reference)

The `inertia` capability adds React 19 + Inertia v3 pages rendered by Go, with a
Vite client build and SSR renderer embedded in the binary. The HTTP graph can
supervise Bun or use a standalone service. It requires `http` and declares `exclusiveGroup: "frontend"`, so it can
never be installed beside `web`. It ships one page group (`home`) listed in
`capability.json`'s `pages` array, which the planner records on install like
`weld add page home`.

User-facing documentation lives in [`docs/inertia.md`](../../../../docs/inertia.md).
This file records the payload's structure and ownership boundaries for weld
maintainers.

## Files and roles

- **Payload (weld-owned, upgrade may rewrite while unmodified until the project
  edits them):**
  - `internal/inertiassr/` — embedded bundle, supervised process, HTTP transport,
    tests and a tracked `dist/.gitkeep` for unbuilt projects.
  - `internal/config/inertia.go` and tests — typed `inertia.ssr` settings.
  - `internal/inertiaapp/app.go` — `App`, `Options`, `New`/`NewApp`, the two
    managers (SSR and fallback), `validatingTransport` (2xx SSR replies must be a
    JSON object with a `head` string array and a `body` string, at most 8 MB),
    asset helpers and env parsing (`INERTIA_SSR_URL`, `INERTIA_SSR_TIMEOUT`,
    `WELD_VITE_ORIGIN`, `INERTIA_DEV_ORIGIN`, `INERTIA_APP_URL`, `INERTIA_VERSION`).
  - `internal/inertiaapp/render.go` — `Render`, `RenderStatus`, `Error`, `Props`,
    `WithoutSSR()`; buffers the document so a failed SSR render degrades to the
    data-page document instead of leaking a partial response or returning 502.
  - `internal/inertiaapp/app.go` also exposes the adapter's Inertia v3 protocol
    on request scope: `WithProp`, `WithOptionalProp` (lazy, partial-reload only),
    `WithDeferredProp` (deferred props groups) and `Location` (409 for
    `X-Inertia`, 302 otherwise). Partial reloads filter `Render` props through
    `X-Inertia-Partial-*` headers.
  - `internal/inertiaapp/notfound.go` — `NotFound`; browser navigations and
    `X-Inertia` requests get the Inertia `NotFound` page with status 404, while
    other methods, asset paths and non-HTML `Accept` keep the plain 404.
  - tests for the above (`app_test.go`, `render_test.go`).
  - `internal/web/{assets,manifest,web}.go` and tests — embedded client assets
    from `internal/web/dist`, manifest entry `inertia.html`, `/api/` reservation,
    precompressed sidecar negotiation, immutable fingerprinted assets,
    `Handler(reservedPrefix, notFound)`.
  - `web/package.json`, `tsconfig.json`, `vite.config.ts`, `inertia.html`,
    `plugins/dev-proxy.ts`, `plugins/ssr-single-file.ts`, `plugins/ssr-server.ts`,
    `scripts/check-ssr-bundle.mjs`, and the `@/` alias. Vite builds the client into
    `internal/web/dist` (manifest on) and the single-file SSR bundle into
    `web/dist-ssr/app.js` (`import.meta.glob` inlined, dependencies bundled).
- **Seams (written once, never rewritten):**
  - `internal/inertiaapp/shared.go` — per-request shared props (`NewShared`).
  - `internal/inertiaapp/template/app.gohtml` — the root document.
  - `internal/pages/home/{page,page_test}.go` — the shipped page group.
  - `web/src/app.tsx`, `layouts/DefaultLayout.tsx`, `pages/Home/Index.tsx`,
    `pages/NotFound.tsx`, `pages/Error.tsx`, `styles/index.css`, and the
    generated-but-user-editable `web/src/routes.ts` (weld refuses to overwrite
    local edits). Page groups generated with `weld add page --crud` are also
    seams: `internal/pages/<name>` owns its temporary in-memory store, while
    `web/src/pages/<Title>` owns the list/show/form components.
- **Patches (marker regions):**
  - `Makefile` marker `web` — the frontend build commands (install,
    typecheck, build:client, build:ssr, check:ssr-bundle to stage the Go embed input).
  - `.gitignore` marker `web` — `/web/node_modules/`, `/internal/web/dist/*`
    and `/internal/inertiassr/dist` (keeping `.gitkeep`), plus `/web/dist-ssr/`.
  - `go.mod` marker `deps` — `github.com/petaki/inertia-go v1.18.0`.

The Loom graph binds the capability without a per-capability file: the `loom`
payload's `di.go.tmpl` provides `inertiassr.New`, `inertiaapp.NewShared` and `inertiaapp.New`,
takes the `*inertiaapp.App` and one parameter per recorded page in
`composeHandler`/`NewServer`, mounts
`router.Handle("/", web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler()))`,
and calls each page's `Register`.

## 0.7 minified SSR bundle

`web/vite.config.ts` sets `build.minify` only for `env.isSsrBuild`. The
single-file `web/dist-ssr/app.js` is therefore minified before
`check-ssr-bundle.mjs` validates it and stages it for `go:embed`; the client
build keeps Vite's default pipeline. The source map remains in `web/dist-ssr`
for local debugging but is not embedded or staged. Existing projects with a
customized `vite.config.ts` must merge the SSR-only minify option and rebuild.

## 0.6 dev proxy target

`weld dev` reads `config.yml` `http.addr` (or the environment overrides) and
injects `WELD_DEV_BACKEND` into the Vite process; the frontend only reads
environment variables and never parses YAML. `INERTIA_DEV_BACKEND` remains the
standalone/external override and takes precedence over `HTTP_ADDR`. If a
watched `config.yml` changes the effective target, both processes restart.
Upgrade an older project by replacing the proxy-target block in
`web/vite.config.ts`.

## 0.5 named routes and page CRUD

`internal/httpx` adds `Name` and `Router.URL`; `inertia` names the shipped
home route, adds the `@/` alias, and `weld add page --crud` generates an
in-memory resource starter. Named page routes are read by `weld routes` and
`weld routes generate`; the generated `web/src/routes.ts` is refreshed by
build/dev/deploy/release and never stored in `weld.json`. Existing projects
must merge the home seam and layout/alias edits, then run `weld routes
generate`; `weld upgrade inertia && weld upgrade http` is required for the new
`httpx.Name` API.

## 0.4 managed SSR

The HTTP lifecycle starts the manager before accepting requests and stops it
after draining HTTP. No constructor spawns Bun. The bundle runs on stdin and
announces the loopback port assigned by the OS. Only a healthy child becomes
the current destination. The transport resolves that destination on every
render. Keep the renderer separate from public client assets.

Upgrade loom and inertia together. Merge both config markers, the YAML defaults,
the gitignore rules and the Makefile web-build marker (remove the old bin/ssr
copy). Regenerate Dockerfiles. Select `mode: external` to deploy the standalone
`web/dist-ssr/app.js` separately. See [runtime options](../../../../docs/inertia.md#ssr).

## 0.2 upgrade

Merge the root template seam diff: the CSR branch must supply the v3 JSON
script described in [the upgrade notes](../../../../docs/inertia.md#build-docker-deploy-upgrade),
not a data attribute on a div. Only `weld dev` sets the Vite origin; application environment no longer switches
assets. The dev proxy forwards writes and accepts `INERTIA_DEV_BACKEND`.
SSR rejects redirects and blank bodies and defaults to a two-second timeout.
Template/asset failures are not retried. Keep the Makefile web-build marker
in sync manually: type-check before building and run the bundle checker. Existing page tests are project-owned; constructing
`&Page{app: testApp()}` decouples them from new constructor parameters.

## Dependencies and verification

- Browser smoke test (from the weld checkout): install Playwright and Chromium
  outside the generated app, then run `node scripts/test-inertia.mjs /path/to/weld`.
  Set `NODE_PATH` for an external Playwright installation or `CHROME_BIN` to use
  a local Chrome binary. Requires pnpm and a Bun release with YAML support.

- Go: `github.com/petaki/inertia-go v1.18.0` (patched into the generated project's
  `go.mod`; weld's own module does not depend on it).
- Web: `@inertiajs/react`, `@inertiajs/vite` `^3.12.0`, React 19, Vite 8,
  `vite-plugin-compression2`; Node `^20.19.0 || >=22.12.0`.
- Generated project tests (all `httptest`, no network, no fixed port): Go runtime
  props/SSR/fallback/404 behaviour, embedded web handler, home page, DI graph.
- `weld build` runs `typecheck`, `build:client`, `build:ssr`, `check:ssr-bundle` and embeds
  `internal/inertiassr/dist/app.js`. `weld doctor` checks the files, pages, client manifest,
  SSR bundle and local `bun` availability when SSR targets loopback.
- The `web` capability's descriptor bumped to `0.6.0` (adds
  `exclusiveGroup: "frontend"`) and `loom` to `0.10.0` (renders the Inertia
  wiring when the capability is installed). Upgrade of an existing `web` project
  stays an SPA.

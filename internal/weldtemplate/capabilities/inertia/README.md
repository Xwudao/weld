# inertia capability (payload reference)

The `inertia` capability adds React 19 + Inertia v3 pages rendered by Go, with a
Vite client build embedded in the binary and an optional, separately run Bun SSR
service. It requires `http` and declares `exclusiveGroup: "frontend"`, so it can
never be installed beside `web`. It ships one page group (`home`) listed in
`capability.json`'s `pages` array, which the planner records on install like
`weld add page home`.

User-facing documentation lives in [`docs/inertia.md`](../../../../docs/inertia.md).
This file records the payload's structure and ownership boundaries for weld
maintainers.

## Files and roles

- **Payload (weld-owned, upgrade may rewrite while unmodified until the project
  edits them):**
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
    `scripts/check-ssr-bundle.mjs`. Vite builds the client into
    `internal/web/dist` (manifest on) and the single-file SSR bundle into
    `web/dist-ssr/app.js` (`import.meta.glob` inlined, dependencies bundled).
- **Seams (written once, never rewritten):**
  - `internal/inertiaapp/shared.go` — per-request shared props (`NewShared`).
  - `internal/inertiaapp/template/app.gohtml` — the root document.
  - `internal/pages/home/{page,page_test}.go` — the shipped page group.
  - `web/src/app.tsx`, `layouts/DefaultLayout.tsx`, `pages/Home/Index.tsx`,
    `pages/NotFound.tsx`, `pages/Error.tsx`, `styles/index.css`.
- **Patches (marker regions):**
  - `Makefile` marker `web` — the frontend build commands (install,
    typecheck, build:client, build:ssr, check:ssr-bundle, place `bin/ssr/app.js`).
  - `.gitignore` marker `web` — `/web/node_modules/`, `/internal/web/dist/*`
    (keeping `.gitkeep`) and `/web/dist-ssr/`.
  - `go.mod` marker `deps` — `github.com/petaki/inertia-go v1.18.0`.

The Loom graph binds the capability without a per-capability file: the `loom`
payload's `di.go.tmpl` provides `inertiaapp.NewShared` and `inertiaapp.New`,
takes the `*inertiaapp.App` and one parameter per recorded page in
`composeHandler`/`NewServer`, mounts
`router.Handle("/", web.Handler(httpserver.APIPrefix, inertiaApp.NotFoundHandler()))`,
and calls each page's `Register`.

## 0.3 upgrade

Merge the configfields and configenv markers and both YAML patches. For
`inertia.ssr.enabled: true`, Go targets `http://<host>:<port>/render` by
default. A full `INERTIA_SSR_URL` still enables SSR and overrides that URL.
`INERTIA_SSR_ENABLED` and `INERTIA_SSR_TIMEOUT` override Go settings.
The SSR-only Vite resolver wraps the official server factory; Bun reads host
and port from `./config.yml` or `--config path` at startup, with
`INERTIA_SSR_HOST` and `INERTIA_SSR_PORT` taking precedence. Each project
needs its own port. Rebuild both artifacts once, then restart to change ports.
Existing isolated Docker SSR stages need the wildcard host in the runtime
environment. Do not expose the renderer on a public interface.

## 0.2 upgrade

Merge the root template seam diff: the CSR branch must supply the v3 JSON
script described in [the upgrade notes](../../../../docs/inertia.md#build-docker-deploy-upgrade),
not a data attribute on a div. Only `weld dev` sets the Vite origin; application environment no longer switches
assets. The dev proxy forwards writes and accepts `INERTIA_DEV_BACKEND`.
SSR rejects redirects and blank bodies and defaults to a two-second timeout.
Template/asset failures are not retried. Keep the Makefile web-build marker
in sync manually: type-check before building, then publish via a temporary file
and rename. Existing page tests are project-owned; constructing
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
- `weld build` runs `typecheck`, `build:client`, `build:ssr`, `check:ssr-bundle` and places
  `<output>/ssr/app.js`. `weld doctor` checks the files, pages, client manifest,
  SSR bundle and local `bun` availability when SSR targets loopback.
- The `web` capability's descriptor bumped to `0.6.0` (adds
  `exclusiveGroup: "frontend"`) and `loom` to `0.10.0` (renders the Inertia
  wiring when the capability is installed). Upgrade of an existing `web` project
  stays an SPA.

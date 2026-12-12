package cli

// usageLong is the help body. Cobra prints it above the generated usage and
// command list, so it explains the capability and module set rather than the
// command names.
const usageLong = `weld builds a minimal Go CLI and then extends that same project in
place, one capability at a time. It also drives the assembled project:
weld dev runs the backend and frontend together and weld build builds the
frontend and cross-compiles the binary, both configured by the optional,
user-owned weld.yml; weld seed runs the project's seeders behind the seed
build tag, so the built binary carries no seeder data, weld test runs go test
with the dedicated test database configured in config.yml's database_test
section, and weld deploy uploads the built binary to the configured host and
runs its remote script.

Capabilities:
  base   (scaffold) minimal Go CLI on a Cobra command tree with a tint-backed
                    logging.Logger contract (default slog)
  config (add)      typed YAML configuration (config.yml + environment) with a
                    redacting Secret type; installed by http and db
  http   (add)      HTTP lifecycle, shared JSON/middleware toolkit and a serve
                    command
  web    (add)      React + TypeScript + Vite frontend (requires http)
  db     (add)      PostgreSQL: SQL migrations, sqlc queries, an injectable pool
                    and repository
  seed   (add)      Opt-in database seeding: named, idempotent seeders over the
                    repositories the Loom seed graph injects, run by a short
                    seed command and make seed (requires db)
  events (add)      Opt-in in-process event dispatcher: typed Publish/On keyed
                    on the event's concrete Go type, synchronous delivery in
                    registration order, panic isolation and joined listener
                    errors; installing it dispatches nothing until you register
                    a listener in internal/di/events_listeners.go (requires loom)
  redis  (add)      Opt-in Redis client with typed connection config; installing
                    it never connects Redis to a service (requires base, config)
  mail   (add)      Opt-in SMTP sender with typed, secret-redacted config;
                    installing it never sends or connects
  storage (add)     Opt-in S3-compatible object-storage client; installing it
                    creates no bucket and uploads nothing
  jwt    (add)      Opt-in JWT bearer-token authentication: HS256 issue/verify,
                    a secret-redacted config section and net/http middleware that
                    stores validated claims on the request context; installing it
                    issues no token and guards no route (requires http)
  ratelimit (add)   Opt-in per-client HTTP rate limit: an in-memory token bucket
                    per client address (the ClientIP the chain resolved),
                    answering 429 with Retry-After; installing it limits nothing
                    until you append middleware.RateLimit(cfg) to the chain in
                    internal/httpserver/middleware.go (requires http)
  user   (add)      Opt-in user accounts: PostgreSQL users migration, sqlc
                    queries in the single sqlc.yaml, a repository under
                    internal/data, bcrypt registration/login under internal/auth
                    and JWT session issuance; installing it creates no default
                    account, administrator or route and writes no generated
                    code, so run make sqlc before make build (requires db, jwt)
  cron   (add)      Opt-in in-process scheduler that starts and stops with
                    serve; installing it schedules nothing until you register
                    service methods in internal/di/cron_jobs.go. Jobs take a
                    five-field spec or Every/DailyAt/WeeklyOn/MonthlyOn;
                    returned errors are logged automatically
  loom   (add)      Loom dependency-injection graph wiring the HTTP server, the
                    database, Redis, mail, storage and event bindings and the
                    cron scheduler (requires config; opt-in, never installed by
                    web, db, seed, redis, mail, storage, events or cron)

Modules:
  add module <name> generates internal/modules/<name>: a small HTTP business
  module (typed request/response, a Service seam and routes declared once with
  the internal/httpx helpers) under /api/<name>. It requires http (and the loom
  and config http requires); a missing requirement is an error unless
  --with-dependencies is given. It validates the name and records the module
  in weld.json. The generated Loom server graph registers the module on the
  composed mux, whichever is installed first. Its files are written once and
  never regenerated, so your edits survive later adds.
  add module <name> --command additionally generates a root command group in
  internal/commands/<name> backed by the module's own Service interface and
  NewService constructor, registered through internal/app/<name>_command.go.
  Adding it to a module that already exists writes only the command files and
  never rewrites your module service or handler. With Loom installed the group
  carries the module's Service through a stable command graph
  (internal/di/<name>_graph.go) and resolves it lazily on a real subcommand
  through the shared internal/commandkit seam.
  add module <name> --adopt registers a hand-written internal/modules/<name>
  package instead of generating one: it must declare Name, Service, NewService
  and Register, and weld records it and wires it into the graph like a
  generated module without writing or tracking its files. Remove the routes
  and providers you wired by hand first; weld doctor fails on a package under
  internal/modules that weld.json does not record.

Commands:
  add command <name> generates an independent root command group in
  internal/commands/<name> plus its registration in
  internal/app/<name>_command.go, for non-business or multi-business commands.
  It needs no HTTP, configuration or database, starts no server and shows help
  on a bare invocation. Its files are written once and never regenerated; edit
  the registration to inject business services, or the command itself, freely.
  When Loom is installed the group also gets a stable command graph in
  internal/di/<name>_graph.go, and a real subcommand resolves it lazily so
  help and unrelated commands never construct its dependencies; Loom installed
  after the command upgrades it in place without overwriting an edited file.
  To inject a dependency, add a field to the group's Deps and a parameter to
  NewDeps (a provider already in the shared module needs no graph edit).
  A name may be a command or a module, never both: serve, help and version are
  reserved, and a name already used by a module is rejected.

Seeders:
  add seeder <name> writes internal/data/seeder/seed_<name>.go and registers it
  in the seed capability's stable register.go index, so one seeder is one file
  and the run order stays in one place. --with-dependencies installs the
  db/loom/config/seed chain first when seed is not installed.

Middleware:
  add middleware <name> writes internal/middleware/<name>.go, an exported
  <Name>() httpx.Middleware constructor, and a hermetic test beside it. Both are
  written once and are yours. The middleware is not wired automatically: the
  stack is declared in the project-owned internal/httpserver/middleware.go, so
  add middleware.<Name>() to the list middlewareChain returns. A name a
  capability already ships under internal/middleware (cors, doc, ratelimit) is
  refused, because the two would declare the same constructor. It requires http;
  --with-dependencies installs the config/loom/http chain first.

Listeners:
  add listener <name> writes internal/listeners/<name>.go, an event type and its
  Handle<Event> listener, and a test that registers it on a real dispatcher and
  publishes the event. <name> is lower_snake_case and the event is its CamelCase
  form (item_created -> ItemCreated). Both files are written once and are yours.
  Registration is not automatic: add events.On(d, listeners.Handle<Event>) to
  NewEventListeners in internal/di/events_listeners.go. It requires events;
  --with-dependencies installs the config/loom/events chain first.

Jobs:
  add job <name> writes internal/jobs/<name>.go, the job function with its
  registry name and schedule constants, and a test that registers it on a real
  scheduler (which parses the schedule) and runs it once. <name> is
  lower_snake_case and the job is its CamelCase form (daily_report ->
  DailyReport). --schedule takes a five-field cron expression (default hourly,
  "0 * * * *"). Both files are written once and are yours. Registration is not
  automatic: call s.Register(jobs.<Job>Name, jobs.<Job>Schedule, jobs.<Job>) in
  NewCronJobs in internal/di/cron_jobs.go. It requires cron;
  --with-dependencies installs the config/loom/http/cron chain first.

Enums:
  add enum <name> <value>... writes internal/enums/<name>.go, a typed string
  enumeration (the type and its constants) that weld writes once and never
  rewrites, and immediately generates internal/enums/<name>_gen.go with the
  derived methods (String, the *Values/*Names slices, Parse<Name>, IsValid and
  the JSON/YAML text and database/sql codecs). <name> is lower_snake_case and
  the exported type is its CamelCase form (config_key -> ConfigKey). It requires
  no capability. Add a value by editing the definition file, then run
  'weld gen enum' to refresh the generated methods.

Database:
  db migrate up|status|down runs the goose tool pinned in db/tools against the
  database described by config.yml (database.dsn or the host/port/user/password/
  name fields, with DB_* overrides) or DATABASE_URL, which takes precedence. The
  dsn is passed to goose but never printed; --dry-run shows $DATABASE_URL instead.
  up --allow-missing applies a migration older than the database's current
  version, which is how an installed capability's migration is added to an
  existing database. down reverts exactly one migration and requires --yes or
  CONFIRM=1.
  db create <name> writes db/migrations/<version>_<name>.sql as a goose
  skeleton. The db capability must be installed, and --config names a different
  application configuration file.

Diagnostics:
  doctor runs read-only checks on the manifest, weld.yml, config.yml, managed-file
  drift, hand-written Go files in a package a capability owns outright (http
  declares internal/httpx), go.mod, installed tools, generated Loom and enum
  files and the db
  migration layout. Warnings are advisory; failures exit non-zero. --json prints
  the report for CI. It never writes, builds or connects to a service.

Releases:
  release <version> tags HEAD locally with an annotated tag whose message is
  release notes grouped from the Conventional Commit subjects since the previous
  version tag, builds the binaries as weld build does and writes SHA256SUMS next
  to them. It refuses a dirty tree, an existing or older version and an empty
  range, deletes the tag when the build fails, and never pushes.

Routes:
  routes lists the HTTP routes the installed business modules register, read
  from source without building or starting the application: method, full path,
  named policies, module and httpx.Operation ID. A registration that is not
  static is listed as not read rather than guessed. --json prints the table.

Generators:
  gen runs every generator that applies to the project. gen enum regenerates
  internal/enums/*_gen.go from the definitions, reads the human-owned files and
  rewrites only the generated ones; --check reports stale files for CI, and
  --prune deletes a generated file whose enum no longer exists. gen loom
  rebuilds internal/di/loom_gen.go with the pinned tools/loom generator (the
  same generator make generate runs, without the make fallback). gen sqlc
  regenerates internal/data/sqlc from db/migrations and db/query with the
  generator pinned in db/tools (the same generator make sqlc runs), or through
  sqlc-dynamic from tools/sqlcx once sqlcx is installed; --check reports stale
  generated files for CI.

Upgrades:
  upgrade moves installed capabilities to the template versions this weld
  ships. Every file a capability ships has a role: a file weld owns is rewritten
  while it still matches weld.json; a shared file (internal/config/config.go)
  keeps its live marker regions while the newer payload supplies the skeleton; a
  project-owned seam is never rewritten and is reported with a unified diff;
  the generated Loom graph is re-rendered; and go.mod/go.sum stay with the Go
  toolchain. A file you changed or deleted is reported, never overwritten and
  never resurrected; a file the payload no longer ships is deleted only with
  --prune, only when it is a plain payload file and only when it is unmodified.
  After writing, upgrade runs go vet ./... and rolls the whole change back if it
  introduces a diagnostic, so an upgrade can never leave the project broken;
  --verify=build|none selects the check. --dry-run prints the plan without
  writing and --check reports what is out of date for CI. Naming capabilities
  limits the run; a name that is not installed is an error. Every file a
  capability writes is recorded in the project manifest (weld.json) with the
  capability, role and version that produced it, and that record is what makes
  the upgrade safe.

Requirements are not installed silently: weld add <capability> fails when a
required capability is missing and names it, and --with-dependencies installs
the missing chain in the same plan. http and db each require the config
capability, so the first of them installed adds the shared typed configuration
loader and generates a local, git-ignored config.yml from config.example.yml;
the other only appends its section to that file.
web requires http and shares the one serve command. db requires only base (and
config), so it can be added to a CLI-only project and composes with the HTTP
capabilities in any order. seed requires db and adds a short seed command over
the repositories you wire in internal/di/seed_providers.go; it seeds nothing
until you register a seeder. redis likewise requires only base (and config): it
installs a lazy client the caller owns and never wires Redis into a service on
its own. events requires loom and installs a dispatcher that publishes nothing
until you register a listener in internal/di/events_listeners.go. jwt requires
http and installs an HS256 manager and bearer middleware; it issues no token and
guards no route until you inject the manager into NewHTTPPolicies. user requires
db and jwt and adds the users table, a data repository and a bcrypt account
service; it creates no account and mounts no route. loom is required
by every capability beyond the bare CLI, requires
config, regenerates its graph when any capability it feeds is installed, and
raises the project's Go floor to 1.25.

Every file a capability writes is recorded in the project manifest (weld.json)
with the capability, the role and the version that produced it. That record is
what lets weld upgrade move a capability to a newer payload without touching a
file you changed or a seam the project owns. The skills command writes .agents/skills/weld/SKILL.md from that
manifest and refuses to overwrite the file once you edit it.

weld.yml is user-owned: it configures weld build (cross-compilation targets,
build tags, CGO_ENABLED, ldflags), weld dev (the backend and frontend commands),
weld seed (the seeder build tag) and weld deploy (the ssh host, remote paths and
upload target), and weld never rewrites it. It is not the machine-owned weld.json
manifest, and weld add never touches it. weld config example prints a
commented starter and weld config init writes one into the project (existing
files are kept unless --force is given); every setting defaults from the
installed capabilities and the host platform, so a project without weld.yml
still builds and runs. weld config check loads weld.yml and compares the local
config.yml with the committed config.example.yml, reporting keys the loader
would ignore and values it could not decode without printing a value.`

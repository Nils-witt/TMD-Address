# TMD-Address (tmd-address)

An address lookup and management service: streets, house numbers and geo objects (named points such as hydrants, grouped by `group`) stored in PostgreSQL, served over a JSON HTTP API. A React admin UI is embedded in the binary and served at `/ui/`.

<!-- BEGIN TMD SHARED: identical in every TMD repository's CLAUDE.md; change it in all of them at once. -->

## TMD: shared instructions

This section is the same in the CLAUDE.md of every TMD repository: the TMD root (the deployment), `kit/`, `api/`, `frontend/`, `Tiles/`, `address-serv/`, `address-collectors/` and `unitsServe/`. The project's own notes follow it.

### Required skills

- **Go** (any Go coding, review, debugging, troubleshooting or setup task): load `golang-how-to` first, which picks the other Go skills a task needs. Also load these at the start of every Go task, whether or not the task mentions them:
  `golang-code-style`, `golang-naming`, `golang-documentation`, `golang-error-handling`, `golang-safety`, `golang-security`, `golang-testing`, `golang-modernize`, `golang-design-patterns`, `golang-data-structures`, `golang-database`, `golang-troubleshooting`, `golang-continuous-integration`.
  They come from `samber/cc-skills-golang` (`<repo>:<skill>` where a repo vendors them in `.claude/skills/`, pinned by `skills-lock.json`).
- **React / TypeScript** (the SPA in `frontend/`, and the UIs embedded in the tile server, address-serv and the units server under their `frontend/`): load `vercel-react-best-practices` for any React code, and `web-design-guidelines` when building or reviewing UI.
- **Security** (a security review or audit, or a change to auth, tokens, sessions, CORS or proxy trust): load `security-audit`, in addition to `golang-security` for Go.

### The stack

| Directory             | Repository         | What                                                                        |
| --------------------- | ------------------ | --------------------------------------------------------------------------- |
| `./` (TMD)            | TMD                | Deployment: `compose.yaml`, `.env.example`, `docs/` (reverse proxy, backup) |
| `kit/`                | TMD-Kit            | tmd-kit: the Go packages every service shares (`nilswitt.dev/tmd-kit`)      |
| `api/`                | TMD-API            | Universam's API (Go, clean architecture, PostgreSQL)                        |
| `frontend/`           | TMD-SPA            | Universam's SPA (Vite, React 19, TypeScript)                                |
| `Tiles/`              | TMD-Tiles          | tileserve-go: map tiles, geo objects, layers (Go + embedded React UI)       |
| `address-serv/`       | TMD-Address        | Addresses, geo objects, suggestions, collectors (Go + embedded React UI)    |
| `address-collectors/` | address-collectors | Collector executables for address-serv (Go standard library only)           |
| `unitsServe/`         | TMD-Units          | go-unit-mangement: units, FMS status, positions (Go + embedded React UI)    |

Each directory is its own Git repository with its own `main`. The TMD root does not track the others (they show as untracked there), so commit in the repository you changed. How the services depend on each other is in the TMD root's `docs/external/dependencies.md`.

### Working rules

- Commit messages carry no `Co-Authored-By` or other Claude/AI attribution trailers.
- Keep the docs true in the same change: this repository's `CLAUDE.md` (and any nested `CLAUDE.md`), `README.md`, `docs/` and the API spec it serves. A new or renamed environment variable, port or service URL also goes into the TMD root's `compose.yaml`, `.env.example` and `docs/`. A changed public path or header also goes into this repository's reverse-proxy guide and the TMD root's (`docs/external/reverse-proxy.md`).
- Contracts between repositories: when you change one side, check the other.
  - Service discovery (`servicebus`, RabbitMQ topic exchange `tmd.services`), OIDC back-channel logouts (`logoutbus`, fanout exchange `oidc.logout`) and user events (`userbus`, fanout exchange `tmd.users`) live in tmd-kit, whose contract tests pin their wire formats. Services that have not adopted tmd-kit yet keep their own copies of servicebus and logoutbus: those must stay compatible with tmd-kit's.
  - Static API and MCP tokens (`tmd_<service>_<kind>_…`), their tables and routes come from tmd-kit `tokens`.
  - The SPA calls the API, address-serv (`/api/suggest/*`) and the tile server directly.
  - Collectors implement address-serv's `docs/collectors/contract.md`.
- Comments explain why. Don't restate names.
- Before reporting work as done, run the repository's lint and tests (commands below). Tests that need PostgreSQL, Redis or RabbitMQ are skipped without their environment variable (in the API, without Docker, which they start containers in). Say so when they did not run.

<!-- END TMD SHARED -->

## Layout

- `cmd/address/main.go`: entrypoint. Loads `config.Config`, sets up OIDC, opens the DB, runs migrations, wires the stores and the collectors `Runner` (with `collectorexec.Processes`) into `httpdelivery.NewHandler`. It takes no arguments except `healthcheck`. tmd-kit `configlog` logs every variable at startup, secrets masked by their name (`*_SECRET`, `*_TOKEN`, `*_PASSWORD`, `*_KEY`): name a new one accordingly.
- `internal/config/`: the caarlos0/env `Config` struct, read from the environment and an optional `.env`, with `Validate`. Every rule is checked before the server touches the database. `example_test.go` keeps `.env.example` and `docs/configuration/environment.md` in step with it.
- Packages: the clean-architecture layout of every TMD service (the API's is the model). `internal/domain` holds the entities, inputs, filters, the export document, the collectors' types, the sentinel errors and the validation that needs no database; it imports no other package of the module except `domain/contract`, and its entities keep their `db` tags. `internal/usecase` holds the business rules and their ports (`usecase/collectors`) and imports `domain` only. `internal/infrastructure` holds the adapters (`postgres`, `collectorexec`), which implement those ports (checked at compile time: `postgres/ports.go`, `collectorexec/processes.go`) and never import `delivery`. `internal/delivery/http` holds the router, the middleware and the handlers. Keep new code to that rule: a port a use case needs goes into its package. The handlers still call the `postgres` stores directly: `delivery` importing `infrastructure` is the one known exception.
- `internal/delivery/http/` (package `http`, imported as `httpdelivery`): HTTP layer on Gin (as in the API). Handlers are `gin.HandlerFunc`s; each resource has a `registerXRoutes(rg gin.IRouter, store)` file, and `get(rg, path, h)` registers GET and HEAD alike. `api.go` builds the chain: gzip (outside Gin, skipped for WebSockets) → logging → CORS (answers every OPTIONS preflight) → the public routes, or the `authed` group with client certificates → auth → `recordSignIns` → `requireReadAccess`. `newEngine` sets Gin to route like the `ServeMux` it replaced: escaped path matching (an escaped `/` in an external ID stays one segment), 405 for a known path, no redirects; `router_test.go` pins this. `writeError` aborts the chain, so middleware just calls it and returns. The principal lives in the request context (`setPrincipal`/`principalFrom`), not `c.Set`. Tests drive handlers and middleware through `serveGin` (`gin_test.go`).
  - `auth.go`: every route except `/docs`, `/ui*`, `/ui-config`, `/api/version`, the tmd-kit `health` routes (`/health`, `/ready`, `/api/status`) and `/auth/backchannel-logout` needs `Authorization: Bearer <token>`. That token is either an OIDC JWT (verified by tmd-kit `oidcauth`, configured by `config.OIDC`, which embeds tmd-kit's `oidcauth.Config` with the shared `OIDC_*` names, and its `Options`) or a tmd-kit API token (`tmd_address_api_…`, recognised by `tokens.IsToken` and checked by `apitoken.Service.Authenticate`; the old `asv_` tokens are refused). `setPrincipal` stores the local `principal` and, for OIDC and API-token principals, tmd-kit's `auth.Principal`, which the token routes read.
  - Token routes: tmd-kit `tokenhttp` (`/api/tokens`, and `/api/service-accounts/:name/tokens` for `ADMIN_GROUP`), registered in `api.go`. Only an OIDC sign-in with full access manages tokens. Their errors are RFC 9457 problems, not `{"error": …}`, and their JSON is snake_case; the UI's `errorText` reads both.
  - `readonly.go`: read-only principals (`principal.ReadOnly`): OIDC JWTs from one of `OIDC_READONLY_ISSUERS` (any audience; each issuer is verified against its own discovered key set). `requireReadAccess` lets them GET only the lookups in `readOnlyRoutes`, 403 otherwise. Universam's SPA calls tmd-address this way (and checks it can with `GET /api/suggest/streets`, which answers `[]` without a name).
  - `certificate.go`: a request without a token that a proxy in `TRUSTED_PROXIES` names in `PROXY_AUTH_HEADER` by a client certificate's bare common name (tmd-kit `proxyauth` decides when it counts, the same in every service) acts as that user, `principal.CertificateUser`, or gets 401. The users are those `recordSignIns` stored from full-access OIDC tokens (`postgres.UserStore`, table `users`), with their groups for `ADMIN_GROUP` (`principal.inGroup`). Of the WebSocket handshakes only `/api/collector-events` takes one, whose handler then checks the Origin (`eventsAcceptOptions`, where `*` in `CORS_ALLOWED_ORIGINS` doesn't count). The UI signs in with it when there is no OIDC session (`frontend/src/auth/session.ts`), asking `GET /api/me` (`me.go`), whose 401 text for an unknown name it reads.
  - `suggest.go`: `/api/suggest/*`, what an address form suggests while typed into (prefix first, bounded, one request per field; `postgres.SuggestStore`), and `/api/suggest/reverse`, the nearest places flattened. Their snake_case JSON is what Universam's SPA (`frontend/src/api/address.ts`) reads.
  - `transfer.go`: `GET /api/export` and `POST /api/import` (`postgres.TransferStore`), a JSON document of streets with their house numbers and geo objects, keyed by natural keys rather than IDs so it moves between instances. Both filter by source (`manual=true`, repeatable `collector=<id>`), and the rows selected rows need always come along. Imported rows are always manual; rows a collector owns are never changed. `DELETE /api/data` deletes by the same filter, which must name a source, with a `dryRun`: selecting a collector needs `ADMIN_GROUP`, and rows that unselected ones depend on are kept with their owner.
  - `backchannel_logout.go`: `POST /auth/backchannel-logout` (no auth: tmd-kit `logout.Service` verifies the logout token against `OIDC_ISSUER` for `OIDC_LOGOUT_AUDIENCE`), and the revocation check `authMiddleware` and the collector event stream apply to OIDC tokens.
  - `openapi.yaml`: the API spec, embedded and served at `/docs`. **This is the source of truth.**
  - `spa/`: serves the embedded SPA with an index.html fallback.
- `internal/infrastructure/postgres/`: pgx data access (a `pgxpool.Pool`), one `XStore` per resource; the query helpers (`queryAll`, `queryOne`, `execOne`, `updateColumns`, `copyRows`, …) are in `db.go`. Rows scan into structs by column name (`pgx.RowToStructByName`), so each table has a `xColumns` list to select. `migrate.go` applies the goose migrations in `migrations/` (embedded) on every startup, under goose's advisory lock. `Migrate` then runs tmd-kit's `tokens.Migrate` (own version table `tmd_kit_tokens_goose_db_version`), whose `api_tokens` replaced the old one `00002_kit_tokens.sql` drops. `00001_baseline.sql` adopts the schema the GORM releases built (`IF NOT EXISTS` throughout; `TestMigrate_AdoptsGormSchema` checks it against `testdata/schema_gorm.sql`). It needs the `cube` and `earthdistance` extensions for nearest-neighbour queries via `ll_to_earth`.
- Back-channel logouts: tmd-kit `logout.Service` (`Revoked` by `sub`/`sid`/`iat`) keeps those in effect, stored in `provider_logouts` (`postgres.ProviderLogoutStore` implements `logout.Store`, also the outbox) and reloaded every 5 s. tmd-kit `logoutbus` shares them with the other services over RabbitMQ (`AMQP_URL`; fanout exchange `oidc.logout`, durable queue `oidc.logout.address`), wired in `cmd/address/logout.go`. tmd-kit's contract tests pin the wire format.
- Service discovery: tmd-kit `servicebus` over the same broker (topic exchange `tmd.services`, HMAC-signed with `SERVICE_DISCOVERY_SECRET`). tmd-address announces `SERVICE_URL` and answers token requests of `SERVICE_TOKEN_CLIENTS` with `apitoken.Service.Replace` (owner `service:<client>`, name `auto:<instance>`), wired in `cmd/address/discovery.go`.
- Read-only caches (`INSTANCE_ROLE`, tmd-kit `instance`; `docs/operations/caches.md`): `cmd/address/replica.go` opens the node and decides what runs in which role. `postgres.ReplicaTables` lists every table as replicated or local: a new one must join it, and one that may hold secrets is local. At a cache nothing may write a replicated table; `refuseWrites` refuses the requests, and `instance.NewTokenVerifier` accepts offline passes. `/api/replica/` is served outside Gin (`compress` in `api.go`).
- User events: tmd-kit `userbus` (fanout exchange `tmd.users`, durable queue `tmd.users.address`) revokes the API tokens of users the API's directory sync disables (`tokens.Store.RevokeOwner`) and disables them in `users`, so their client certificates get 401 until a newer sign-in, wired in `cmd/address/users.go`. Needs `AMQP_URL`.
- Logging, probes and shutdown come from tmd-kit too: `logging` (slog, `LOG_LEVEL`, `LOG_FORMAT`), `health` (`/health`, `/ready` with a database check, `/api/status`, and the `address healthcheck` subcommand of the image's `HEALTHCHECK`). On SIGTERM `/ready` turns 503 and the server lets requests in flight finish.
- `frontend/`: Vite + React 19 + MUI + TanStack Query + react-router 8, in English only (no i18n library; D22), with the SPA's tooling (exact pins, oxlint, Prettier, vitest). Icons are Material Symbols (`SymbolIcon`), from a font subset to the names in `src/components/symbols/iconNames.ts` that `scripts/subset-icon-font.mjs` writes on `predev`/`prebuild` into the ignored `src/styles/generated/`. Its conventions are in `frontend/README.md`. `frontend/embed.go` embeds `frontend/dist`. `dist/.gitkeep` keeps the embed compiling before the first build.
- Collectors: executables in `COLLECTORS_DIR` that return addresses for the app to sync. `internal/domain/contract` holds the contract types (documented in `docs/collectors/contract.md`). `internal/usecase/collectors` (`Runner`) runs them in the background, on demand or on their schedules, and streams the runs' progress; it reaches the database through its `Store` port (`postgres.CollectorStore`) and the executables through its `Processes` port (`internal/infrastructure/collectorexec`, which discovers them and runs them as processes, Unix only). The sync itself is `postgres.CollectorStore.Sync`. Rows have a `collector_id`; API writes to owned rows answer 409. A collector in `hidden_collectors` has its rows left out of every lookup (search, reverse, `/api/suggest/*`): a new lookup query needs `notHidden` or `streetNotHidden` (`postgres/visibility.go`); the management lists and the export keep hidden rows.

## Commands

```sh
# Backend
docker compose up -d postgres           # local DB on port 5438 (.env.example's DATABASE_URL)
cp .env.example .env                    # then set OIDC_ISSUER and OIDC_CLIENT_ID (required)
make help                               # list the targets
make run                                # go run ./cmd/address
make test                               # go test -race -shuffle=on ./..., and the UI's vitest tests
make lint                               # golangci-lint (whole module) + oxlint
make vuln                               # govulncheck
make check                              # lint, vuln and test: what CI runs
./actions.sh                            # CI's jobs locally, with a throwaway PostgreSQL; never releases (-l lists them)
go mod tidy -diff                       # CI fails if go.mod isn't tidy

# Frontend (run from frontend/)
npm ci
npm run dev                             # proxies /api, /ui-config, /docs, /health, /ready to :8080
npm run build                           # tsc -b && vite build, output goes to dist/ and is embedded by Go
npm run lint && npm run format:check    # oxlint + prettier; run `npm run format` to fix
npm test                                # vitest
```

Run `make hooks` once per clone: the pre-commit hook in `.githooks/` checks hygiene and secrets, and runs `go mod tidy -diff`, the format check, golangci-lint and the short tests when Go files changed, and oxlint, Prettier, `tsc -b` and the UI tests when `frontend/` changed.

## Tests

- Unit tests (validation, parsing) always run.
- Store tests, API integration tests and benchmarks need a real PostgreSQL and **are skipped unless `TEST_DATABASE_URL` is set**. They **wipe the database**, so never point it at one with data you care about:
  ```sh
  TEST_DATABASE_URL=postgres://user:pass@localhost:5438/address_serv_test go test ./...
  TEST_DATABASE_URL=... go test -run '^$' -bench . -benchmem ./internal/infrastructure/postgres
  ```
- Tests are table-driven and use `t.Parallel()`. Use the standard library `testing` package; there is no testify.
- A green `go test` run without the DSN has not exercised the DB code. Say so when reporting results. CI sets the DSN (a PostgreSQL 17 service in the Test job), so the DB tests run on every PR.

## Conventions

- **A feature change touches every layer.** That means the domain type, the store method and its test, the API handler and its test, `internal/delivery/http/openapi.yaml`, and, when the feature is user-facing, the frontend (`src/api/ApiClient.ts` + `types.ts`, a hook in `src/hooks/`, the page or dialog, with its text in English where it is shown).
- Errors: the store returns `domain.ErrNotFound` (mapped from `pgx.ErrNoRows` by `notFound`, or from no affected row by `execOne`). Constraint violations are `*pgconn.PgError`s: `isUniqueViolation` and `isForeignKeyViolation` turn them into the store's errors, which handlers map to 404 or 409 with `writeError`. Wrap errors with `%w`.
- Any write that needs more than one statement runs in a transaction (`pgx.BeginFunc`). Bulk inserts use `COPY` (`copyStreets`, `copyHouseNumbers`, `copyGeoObjects`).
- Schema changes go into a new file in `internal/infrastructure/postgres/migrations/` (`000NN_what.sql`, with `-- +goose Up` and a working `-- +goose Down`); never edit a released one. A migration must be safe on databases holding data: for a new uniqueness rule, fail with a message that names the conflicting rows rather than a terse SQL error.
- golangci-lint is strict (`.golangci.yaml`, the shared TMD config: wsl_v5, godot, funlen, gocyclo, dupl, gosec, …). Exported identifiers need doc comments that end with a period. Comments explain *why*, as the existing code does.
- Build info comes from tmd-kit `buildinfo`: the Makefile, the Dockerfile and `.goreleaser.yaml` set `Version`, `Commit` and `BuildTime` with `-ldflags -X nilswitt.dev/tmd-kit/buildinfo.…`, and empty values fall back to the embedded VCS data. `GET /api/version` and `/ui-config` serve it, in the same shape as the api's.
- Configuration comes only from environment variables, read into `internal/config`. A new one is a `Config` field with its rule in `Validate`, a row in `docs/configuration/environment.md` with its default (or "required") and an entry in `.env.example` (`example_test.go` checks both against `Config`), and goes into the TMD root's `compose.yaml` and `.env.example`.
- Docs: a docsify site in `docs/`, published with GitHub Pages from `main` (`docs/index.html`, navigation in `docs/_sidebar.md`, which every new page joins). The README stays minimal (summary, link to the docs, quick start, license). The sections: `external/` (dependencies, the OIDC provider, the reverse proxy in `docs/external/reverse-proxy.md`), `configuration/` (environment variables), `runtime/` (collectors, service account tokens), `user/` (the web UI, export and import, the API), `collectors/` (the collector contract and its JSON schemas, which stay at this path), `operations/` (Docker, upgrading) and `development/`. Links are relative to the page; files outside `docs/` are linked by their GitHub URL. `docs/plans/` stays out of the sidebar.
- A change an operator has to act on (a renamed variable, a removed route, new tokens) goes into `docs/operations/upgrading.md`, besides the release notes.
- Database diagram: `docs/development/database.dbml` ([DBML](https://dbml.dbdiagram.io/docs/)). Always keep it in sync with the schema: every migration in `internal/infrastructure/postgres/migrations/` that adds, changes or drops a table, column, default, index, check or foreign key updates it in the same commit, and so does a tmd-kit update that changes the token tables (`tokens`). A new table also gets a note and joins a `TableGroup`.

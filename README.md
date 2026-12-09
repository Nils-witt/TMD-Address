# TMD-Address (tmd-address)

An address lookup and management service: streets, house numbers and geo
objects (named points such as hydrants or hospitals, grouped by `group`),
stored in PostgreSQL and served over a JSON HTTP API. A React admin UI is
embedded in the binary and served at `/ui/`.

In the TMD stack, Universam's SPA ([TMD-SPA](https://github.com/Nils-witt/TMD-SPA))
suggests addresses from it while a user types, and the tile server
([TMD-Tiles](https://github.com/Nils-witt/TMD-Tiles)) pushes its geo objects
here and looks addresses up. To run it behind a reverse proxy (TLS, forwarded
headers, WebSockets, body sizes, rate limiting, mTLS), see
[docs/REVERSE-PROXY.md](docs/REVERSE-PROXY.md).

## Features

- **Streets, house numbers and geo objects** with coordinates, cities and
  districts; create, edit and delete them in the UI or the API, in bulk
  (`POST /api/bulk`) or by external ID.
- **Search and suggestions**: address search, prefix suggestions for streets,
  house numbers, cities, districts and geo objects (`/api/suggest/*`, one
  request per form field), and **reverse geocoding** of a coordinate to the
  nearest addresses and places.
- **Collectors**: executables in `COLLECTORS_DIR` that fetch addresses from a
  source (open data, OpenStreetMap, another tmd-address) and are synced into
  the database. Run them on demand or on a cron schedule, configure their
  settings in the UI, and follow their runs and logs live. Rows a collector
  owns are read-only in the API. See
  [docs/collectors/contract.md](docs/collectors/contract.md) and the
  collectors in [address-collectors](https://github.com/Nils-witt/address-collectors).
- **Export and import** of streets with their house numbers and geo objects as
  one JSON document keyed by natural keys, to move data between instances.
- **Authentication**: OIDC access tokens for writes, read-only access for the
  tokens of other applications (`OIDC_READONLY_ISSUERS`) and for clients
  an mTLS proxy names (`PROXY_AUTH_HEADER`), and static API tokens
  (`tmd_address_api_…`, tmd-kit's, the same as in the other TMD services) for
  scripts and service accounts. The tokens of a user the API's directory sync
  disables are revoked over RabbitMQ.
- **OIDC back-channel logout**, shared with the other TMD services over
  RabbitMQ.
- **Service discovery** over RabbitMQ: announces itself and hands the tile
  server an API token automatically.
- **Web UI** in English, and the **OpenAPI** spec with Swagger UI
  at `/docs`.

## Dependencies

| Dependency | Required | Used for |
| --- | --- | --- |
| PostgreSQL with the `cube` and `earthdistance` extensions | yes | All data; nearest-neighbour queries. The extensions need a superuser to create them once, before the first start |
| OpenID Connect provider (Authentik, Keycloak, ...) | yes | Access tokens for the API and the UI's sign-in, back-channel logout |
| RabbitMQ | no | Shared back-channel logouts, service discovery |
| Collectors (static binaries in `COLLECTORS_DIR`) | no | Address sources, e.g. [address-collectors](https://github.com/Nils-witt/address-collectors) |

Clients in the TMD stack: the SPA (read-only, with its users' tokens) and the
tile server (with a service token from service discovery, or
`ADDRESS_TOKEN`).

## Quick start

```sh
docker compose up -d postgres        # local PostgreSQL on port 5438
cp .env.example .env                 # then set OIDC_ISSUER and OIDC_CLIENT_ID
go run ./cmd/address
```

Build the UI first (`npm ci && npm run build` in `frontend/`) to have it
embedded; without it the API still works. Open http://localhost:8080/ui/ for
the UI and http://localhost:8080/docs for the API.

The image (`ghcr.io/nils-witt/tmd-address`) is distroless: it has no shell, so
collectors mounted at `/collectors` must be static binaries. Its
`HEALTHCHECK` runs `address healthcheck`, which calls `GET /health`.

The probes need no token: `GET /health` (liveness), `GET /ready` (the
database answers; 503 while shutting down) and `GET /api/status` (build and
instance). On SIGTERM the server answers not ready and lets requests in
flight finish.

## Configuration

Configuration comes only from environment variables; a `.env` file in the
working directory is read too. [`.env.example`](.env.example) explains each
one.

Every setting is checked at startup, and an invalid one stops the server
with an error that names it. A value that doesn't parse, such as a number
written as a word, names the setting's Go field and quotes the value. The
server takes no command-line arguments other than `healthcheck`.

| Variable | Default | Description |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | Listen address, `host:port` |
| `ADMIN_GROUP` | empty (nobody) | Group (in `OIDC_GROUPS_CLAIM`) whose members are admins: they manage collectors and the API tokens of service accounts |
| `DATABASE_URL` | required | PostgreSQL connection string |
| `OIDC_ISSUER` | required | Issuer whose access tokens have full access; the UI signs in there |
| `OIDC_CLIENT_ID` | required | Public client the UI signs in with (redirect URIs `<base URL>/ui/callback`, post-logout `<base URL>/ui/login`) |
| `OIDC_AUDIENCE` | same as `OIDC_CLIENT_ID` | The one `aud` full-access tokens must carry |
| `OIDC_SCOPES` | `openid profile email` | Scopes the UI requests, the full list, space-separated |
| `OIDC_GROUPS_CLAIM` | `groups` | Claim holding the user's groups, for `ADMIN_GROUP` |
| `OIDC_TRUSTED_ISSUERS` | empty | Further issuers whose tokens (for `OIDC_AUDIENCE`) have full access, comma-separated |
| `OIDC_READONLY_ISSUERS` | empty | Further issuers whose tokens (any audience) may only look addresses up, comma-separated |
| `OIDC_DISCOVERY_TIMEOUT` | `15s` | Bound on discovering every issuer at startup |
| `OIDC_LOGOUT_AUDIENCE` | same as `OIDC_CLIENT_ID` | `aud` of the provider's logout tokens (back-channel logout URL `<base URL>/auth/backchannel-logout`) |
| `OIDC_LOGOUT_RETENTION` | `24h` | How long a logout is remembered; longer than access tokens live |
| `CORS_ALLOWED_ORIGINS` | `*` | Browser origins allowed to call the API, comma-separated; list them for credentialed (client certificate) requests |
| `PROXY_AUTH_HEADER` | empty (off) | Header in which an mTLS proxy names a verified client; such requests are read-only. Requires `TRUSTED_PROXIES` |
| `TRUSTED_PROXIES` | empty | IPs/CIDRs of proxies whose `PROXY_AUTH_HEADER` is accepted |
| `AMQP_URL` | empty (off) | RabbitMQ for shared logouts, service discovery and revoking the tokens of disabled users |
| `AMQP_LOGOUT_EXCHANGE` | `oidc.logout` | Fanout exchange of the logouts; the same in every service |
| `AMQP_LOGOUT_QUEUE` | `oidc.logout.address` | This service's durable queue |
| `SERVICE_DISCOVERY_SECRET` | empty (off) | Secret shared by the TMD services, at least 32 bytes |
| `SERVICE_URL` | empty | URL the other services reach tmd-address at, e.g. `http://address:8080` |
| `SERVICE_TOKEN_CLIENTS` | `tiles` | Services that get an API token over service discovery |
| `SERVICE_TOKEN_TTL` | `168h` | Lifetime of those tokens |
| `SERVICE_ANNOUNCE_INTERVAL` | `1m` | How often tmd-address announces itself |
| `COLLECTORS_DIR` | a `collectors` folder next to the binary (`/collectors` in the image) | Folder of the collector executables |
| `COLLECTOR_TIMEOUT` | `10m` | A collector run is killed after this long |
| `COLLECTOR_GEO_MAX_DISTANCE_M` | `100` | Geo objects without an address are attached to the nearest house number within this distance; `0` disables |
| `COLLECTOR_RUN_HISTORY` | `50` | Runs kept per collector |
| `TZ` | UTC in the image | Time zone of collector schedules without a `CRON_TZ=` prefix |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `LOG_FORMAT` | `json` | `json` or `text` |

The settings a reverse proxy has to match (`TRUSTED_PROXIES`,
`PROXY_AUTH_HEADER`, `CORS_ALLOWED_ORIGINS`) are explained in
[docs/REVERSE-PROXY.md](docs/REVERSE-PROXY.md).

## Development

```sh
make help              # list the targets
make ui                # build the embedded UI into frontend/dist
make build             # bin/address, with whatever is in frontend/dist
make run               # go run ./cmd/address (reads .env)
make test              # Go tests with -race -shuffle=on, and the UI's vitest tests
make cover             # coverage profile, report only
make lint              # golangci-lint v2 (.golangci.yaml, the shared TMD config) and oxlint for the UI
make fmt               # format Go and UI; make fmt-check fails on unformatted files
make vuln              # govulncheck
make check             # lint, vuln and test: what CI runs
make docker            # build the container image
make hooks             # enable the git pre-commit hook (once per clone)
cd frontend && npm ci && npm run dev   # proxies /api, /ui-config, /docs, /health, /ready to :8080
```

The UI is described in [`frontend/README.md`](frontend/README.md).

Store and API integration tests need a throwaway PostgreSQL and run only with
`TEST_DATABASE_URL` set; they wipe that database.

### Pre-commit hook

`make hooks` points git at the versioned hooks in [`.githooks/`](.githooks/pre-commit). On every commit the hook checks
the staged files:

| Check | What it does |
|---|---|
| Hygiene | trailing whitespace and conflict markers, missing final newline, files over 1 MiB, YAML syntax (`tools/yamlcheck`) |
| Secrets | rejects `.env*` (except `.env.example`) and key files. Uses [gitleaks](https://github.com/gitleaks/gitleaks) if installed, otherwise built-in patterns |
| Go (only when Go files changed) | `go mod tidy -diff`, `golangci-lint fmt --diff`, `golangci-lint run`, `go test -short ./...` |
| UI (only when `frontend/` changed) | oxlint, Prettier on the staged UI files, `tsc -b` and the vitest tests |

Run the checks without committing via `./.githooks/pre-commit`, and skip them once with `git commit --no-verify`.

### CI

CI runs the Go tests, golangci-lint, govulncheck, the UI's format check, lint, tests and build, and CodeQL. It also compares
the shared section of `CLAUDE.md` with the TMD root's copy. The TMD repository is private, so the check reads it with
the Actions secret `TMD_ROOT_TOKEN`, a fine-grained token that can only read Nils-witt/TMD's contents. Dependabot runs
get no Actions secrets and skip the comparison.

## Upgrading

The schema is managed by [goose](https://github.com/pressly/goose) migrations, applied on every start (one instance at a
time, under an advisory lock). The first migration is a baseline that takes over the schema the GORM releases built: it
creates only what is missing. Upgrade a database to the last GORM release first. Those releases refused to start on
duplicate house numbers, street external IDs or geo object names and listed them; the baseline no longer checks.

The API tokens move to tmd-kit's format (`tmd_address_api_…`): the upgrade drops the `asv_` tokens, which stop working.
Users issue new ones in the UI. A service that holds one in its configuration (the tile server's `ADDRESS_TOKEN`)
needs a new one too, from a user or as a service account's token (`POST /api/service-accounts/<name>/tokens`, for
members of `ADMIN_GROUP`). Tokens handed out by service discovery are renewed on their own.

The environment variables take the names every TMD service shares. The old ones are no longer read; the server warns
about any that are still set, and names them when a required variable is missing:

| Old | New |
| --- | --- |
| `LISTEN_ADDR` | `HTTP_ADDR` |
| `POSTGRES_HOST`, `POSTGRES_PORT`, `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, `POSTGRES_SSLMODE` | `DATABASE_URL` only, now required |
| `OIDC_ISSUER_URL` | `OIDC_ISSUER` |
| `OIDC_SCOPE` | `OIDC_SCOPES` |
| `OIDC_READONLY_ISSUER_URLS` | `OIDC_READONLY_ISSUERS`, comma-separated only |
| `COLLECTOR_ADMIN_GROUP` | `ADMIN_GROUP` |
| `CORS_ALLOWED_ORIGIN` | `CORS_ALLOWED_ORIGINS` |

`OIDC_CLIENT_ID` is now required, and `OIDC_AUDIENCE` defaults to it (before, it was the other way round): set both
to keep a deployment that set only `OIDC_AUDIENCE` working. `OIDC_GROUPS_CLAIM`, `OIDC_TRUSTED_ISSUERS` and
`OIDC_DISCOVERY_TIMEOUT` are new. `GET /healthz` is gone: probes use `/health`, `/ready` or `/api/status`. Universam's
SPA used it for its connection status and now checks `GET /api/suggest/streets` instead; with an older SPA the status
shows HTTP 404 while lookups still work.

## Releasing

Push a `v*` tag (for example `v1.4.0`). The Docker workflow builds the image, scans it with Trivy (fixable HIGH and
CRITICAL findings stop it) and pushes it to `ghcr.io/nils-witt/tmd-address` with the semver tags, and `latest` unless
the tag is a pre-release (`v1.4.0-rc.1`). Pushes to `main` publish the `main` tag. The Release workflow runs
GoReleaser, which attaches the `address` binaries (project `tmd-address`) for Linux and macOS to a GitHub release.

## License

Copyright (C) 2026 Nils Witt

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, version 3 of the License.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for more details.

You should have received a copy of the GNU General Public License along with this program. If not, see <https://www.gnu.org/licenses/>. The full text is in [LICENSE](LICENSE) and [COPYING](COPYING).

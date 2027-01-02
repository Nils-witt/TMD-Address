# Upgrading from address-serv

`tmd-address` is address-serv after the TMD unification: the same service, with the runtime interface,
configuration, schema management and tokens of the other TMD services. Upgrading from v1.0.0, the last address-serv
release (the last one whose schema GORM built), to v2.0.0 changes everything below in one release. Read it all before starting the new
image: the variables, the tokens and the probes must change in the same maintenance window.

## Checklist

1. **The database must have run v1.0.0, the last GORM release** ([Versioned migrations](#versioned-migrations)).
2. **Rename environment variables**, and set `OIDC_CLIENT_ID` ([Environment variables](#environment-variables)).
3. **Move probes from `/healthz` to `/health`** and run the binary as `/address`
   ([Binary and health check](#binary-and-health-check)).
4. **Update the reverse proxy** ([Reverse proxy](#reverse-proxy)).
5. **Issue new API tokens** to every user and script, and to the tile server if it holds one in `ADDRESS_TOKEN`
   ([Tokens](#tokens)).

## Environment variables

The old names are not read. The server logs a warning naming each one still set, names them when a required variable
is missing, and refuses to start when a value is invalid.

| Before | Now |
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
`OIDC_DISCOVERY_TIMEOUT` are new. Every variable is listed in [Environment variables](../configuration/environment.md).

The server takes no command-line arguments other than `healthcheck`.

## Binary and health check

- The binary is `address` (module `nilswitt.dev/tmd-address`), and the image runs `/address` instead of
  `/address-serv`; its `HEALTHCHECK` runs `address healthcheck`. A compose file or orchestrator that names the
  entrypoint or the health check command needs the new path. The image name, `ghcr.io/nils-witt/tmd-address`, and
  port 8080 are unchanged.
- `GET /healthz` is gone and answers 404. Probes use tmd-kit's routes, all without a token: `GET /health`
  (liveness), `GET /ready` (the database answers; 503 while shutting down) and `GET /api/status` (build and
  instance).
- Universam's SPA used `/healthz` for its connection status and now checks `GET /api/suggest/streets` instead; with
  an older SPA the status shows HTTP 404 while lookups still work.

## Versioned migrations

The schema is managed by [goose](https://github.com/pressly/goose) migrations, applied on every start (one instance
at a time, under an advisory lock). The first migration is a baseline that takes over the schema the GORM releases
built: it creates only what is missing. Start v1.0.0 (`ghcr.io/nils-witt/tmd-address:1.0.0`), the last GORM release,
once against a database before upgrading it. The GORM releases refused to start on duplicate house numbers, street
external IDs or geo object names and listed them; the baseline no longer checks.

## Tokens

API tokens now come from tmd-kit, like those of the other TMD services:

- They are `tmd_address_api_…`. The upgrade drops the `asv_` tokens, which answer 401 from then on: users issue new
  ones in the UI.
- A service that holds one in its configuration (the tile server's `ADDRESS_TOKEN`) needs a new one too, from a user
  or as a service account's token (`POST /api/service-accounts/<name>/tokens`, for members of `ADMIN_GROUP`). Tokens
  handed out by service discovery are renewed on their own.
- `/api/tokens` answers snake_case JSON and RFC 9457 problems, and only an OIDC sign-in with full access manages
  tokens: no API token or read-only issuer's access token can.
- With `AMQP_URL`, the tokens of a user the API's directory sync disables are revoked.

## Reverse proxy

[Reverse proxy](../external/reverse-proxy.md) describes the current requirements. Compared with address-serv:

- health checks use `/ready` (or `/health`) instead of `/healthz`;
- pass `/api/service-accounts/` to the server along with the other `/api/` routes.

## Web UI

- The UI is in English only. The language switcher and the German translation are gone, and a language chosen
  earlier is ignored.
- The icons are Material Symbols (outlined), like the SPA's, instead of MUI's filled icons.
- Dates and times are shown in the browser's locale.

## Stricter tokens (after v2.0.3)

- **Access tokens must carry `scope` and `azp`** (or `client_id`), which tells them apart from ID tokens. **With Authentik this needs 2025.10 or later: older versions send no `scope`, and nobody could sign in.** Update Authentik first. The log names the reason once: "a token the OpenID provider signed is refused".
- Access tokens without `iat`, or valid for longer than `OIDC_MAX_TOKEN_LIFETIME` (24 hours), are refused too. Shorten the provider's access tokens rather than raising it.
- `OIDC_LOGOUT_RETENTION` is 48 hours instead of 24, and the server does not start unless it is at least 5 minutes longer than `OIDC_MAX_TOKEN_LIFETIME`. Remove a `24h` you set. Keep it longer than the API's `OFFLINE_PASS_TTL` too.
- Issuing API tokens needs a sign-in at the provider within the last 15 minutes (`TOKEN_LOGIN_MAX_AGE`); otherwise the answer is 403 (`urn:universam:problem:login-required`). Scripts that issue tokens with a renewed access token stop working. If the provider sends no `auth_time`, set it to `0`.
- New tokens are valid for a year at most (`TOKEN_MAX_LIFETIME`), also without an `expires_at`. Tokens issued before keep their expiry, also if they have none: revoke those you don't need.
- An address whose requests carry more than 60 different rejected credentials in a minute gets 429 (`RATE_LIMIT_AUTH_FAILURES_PER_MINUTE`).

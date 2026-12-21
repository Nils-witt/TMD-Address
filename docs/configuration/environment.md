# Environment variables

Configuration comes only from environment variables; a `.env` file in the
working directory is read too. [`.env.example`](https://github.com/Nils-witt/TMD-Address/blob/main/.env.example) explains each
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
| `OIDC_SCOPES` | `openid profile email offline_access` | Scopes the UI requests, the full list, space-separated |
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
[Reverse proxy](../external/reverse-proxy.md).

The variables of address-serv that were renamed or removed are listed in [Upgrading](../operations/upgrading.md#environment-variables). A test (`internal/config/example_test.go`) keeps this table and `.env.example` in step with the `Config` struct.

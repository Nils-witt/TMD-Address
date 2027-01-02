# Environment variables

Configuration comes only from environment variables; a `.env` file in the
working directory is read too. [`.env.example`](https://github.com/Nils-witt/TMD-Address/blob/main/.env.example) explains each
one.

Every setting is checked at startup, and an invalid one stops the server
with an error that names it. A value that doesn't parse, such as a number
written as a word, names the setting's Go field and quotes the value. The
server takes no command-line arguments other than `healthcheck`.

At startup the server logs every variable it reads, one `config` record each at level `info`, with its value or the default that applies. Secrets are masked: passwords in URLs, and variables named `*_SECRET`, `*_TOKEN`, `*_PASSWORD` or `*_KEY`, show at most their last five characters.

| Variable | Default | Description |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | Listen address, `host:port` |
| `ADMIN_GROUP` | empty (nobody) | Group (in `OIDC_GROUPS_CLAIM`) whose members are admins: they manage collectors and the API tokens of service accounts |
| `TOKEN_MAX_LIFETIME` | `8760h` | How long an API token may be valid (a year), and is without an expiry. `0` allows tokens that never expire |
| `TOKEN_LOGIN_MAX_AGE` | `15m` | How recently a user must have signed in at the provider (`auth_time`) to issue an API token. `0` does not ask, for a provider that does not say |
| `RATE_LIMIT_AUTH_FAILURES_PER_MINUTE` | `60` | Different credentials of one client address (an IPv6 /64) that may be rejected in a minute, per instance, before it gets 429. Credentials accepted within the last hour still work. Behind a reverse proxy it needs `TRUSTED_PROXIES`. `0` disables |
| `DATABASE_URL` | required | PostgreSQL connection string |
| `OIDC_ISSUER` | required | Issuer whose access tokens have full access; the UI signs in there |
| `OIDC_CLIENT_ID` | required | Public client the UI signs in with (redirect URIs `<base URL>/ui/callback`, post-logout `<base URL>/ui/login`) |
| `OIDC_AUDIENCE` | same as `OIDC_CLIENT_ID` | The one `aud` full-access tokens must carry |
| `OIDC_SCOPES` | `openid profile email offline_access` | Scopes the UI requests, the full list, space-separated |
| `OIDC_GROUPS_CLAIM` | `groups` | Claim holding the user's groups, for `ADMIN_GROUP` |
| `OIDC_TRUSTED_ISSUERS` | empty | Further issuers whose tokens (for `OIDC_AUDIENCE`) have full access, comma-separated |
| `OIDC_READONLY_ISSUERS` | empty | Further issuers whose tokens (any audience) may only look addresses up, comma-separated |
| `OIDC_DISCOVERY_TIMEOUT` | `15s` | Bound on discovering every issuer at startup |
| `OIDC_MAX_TOKEN_LIFETIME` | `24h` | Access tokens valid for longer are refused, as a logout that revokes them would be forgotten too early |
| `OIDC_CACHE_DIR` | empty | Keeps the discovery documents and signing keys, so the server starts while the provider can't be reached. Required on a cache. Whoever can write there can forge tokens |
| `OIDC_LOGOUT_AUDIENCE` | same as `OIDC_CLIENT_ID` | `aud` of the provider's logout tokens (back-channel logout URL `<base URL>/auth/backchannel-logout`) |
| `OIDC_LOGOUT_RETENTION` | `48h` | How long a logout is remembered; at least 5 minutes longer than `OIDC_MAX_TOKEN_LIFETIME` and the API's `OFFLINE_PASS_TTL` (the server checks the first only) |
| `CORS_ALLOWED_ORIGINS` | `*` | Browser origins allowed to call the API, comma-separated; list them for credentialed (client certificate) requests |
| `PROXY_AUTH_HEADER` | empty (off) | Header in which an mTLS proxy names a verified client by its certificate's common name (the CN alone, not the subject DN), e.g. `X-SSL-Client-CN`; such requests act as the user it names. Requires `TRUSTED_PROXIES` |
| `PROXY_AUTH_MATCH` | `username` | What that common name is compared with, ignoring case: the `username` or `email` of the users who signed in here, as in their last access token |
| `TRUSTED_PROXIES` | empty | IPs/CIDRs of proxies whose `PROXY_AUTH_HEADER` is accepted |
| `AMQP_URL` | empty (off) | RabbitMQ for shared logouts, service discovery and shutting out disabled users (tokens and client certificates) |
| `AMQP_LOGOUT_EXCHANGE` | `oidc.logout` | Fanout exchange of the logouts; the same in every service |
| `AMQP_LOGOUT_QUEUE` | `oidc.logout.address` | This service's durable queue |
| `SERVICE_DISCOVERY_SECRET` | empty (off) | Secret shared by the TMD services, at least 32 bytes |
| `SERVICE_URL` | empty | URL the other services reach tmd-address at, e.g. `http://address:8080` |
| `SERVICE_TOKEN_CLIENTS` | `tiles` | Services that get an API token over service discovery |
| `SERVICE_TOKEN_TTL` | `168h` | Lifetime of those tokens |
| `SERVICE_ANNOUNCE_INTERVAL` | `1m` | How often tmd-address announces itself |
| `INSTANCE_ROLE` | empty | `cloud` or `cache`, in a stack with [read-only caches](../operations/caches.md) |
| `INSTANCE_KEYS_DIR` | empty | The API's `KEYS_DIR`, mounted read-only. Required with a role |
| `INSTANCE_API_URL` | empty | Where tmd-address reaches the API of its own stack, e.g. `http://api:8080`. Required with a role |
| `CLOUD_URL` | empty | The origin of the cloud's tmd-address. Required on a cache, like the next two |
| `CLOUD_SERVER_ID` | empty | The server ID the cloud's API logs at startup |
| `CLOUD_PUBLIC_KEY_FILE` | empty | A PEM file with the public key the cloud's API logs at startup |
| `REPLICA_ALLOW_HTTP` | `false` | Lets a cache follow `http://` URLs, for development: the data crosses the network readable |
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

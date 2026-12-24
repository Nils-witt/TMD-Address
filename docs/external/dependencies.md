# Dependencies

| Dependency | Required | Used for |
| --- | --- | --- |
| PostgreSQL with the `cube` and `earthdistance` extensions | yes | All data; nearest-neighbour queries. The extensions need a superuser to create them once, before the first start |
| OpenID Connect provider (Authentik, Keycloak, ...) | yes | Access tokens for the API and the UI's sign-in, back-channel logout |
| RabbitMQ | no | Shared back-channel logouts, service discovery |
| Collectors (static binaries in `COLLECTORS_DIR`) | no | Address sources, e.g. [address-collectors](https://github.com/Nils-witt/address-collectors) |

Clients in the TMD stack: the SPA (read-only, with its users' tokens) and the
tile server (with a service token from service discovery, or
`ADDRESS_TOKEN`).

The packages every TMD service shares come from [tmd-kit](https://github.com/Nils-witt/TMD-Kit) (`nilswitt.dev/tmd-kit`): build info, logging, the health endpoints, OIDC token verification, back-channel logouts, static API tokens, user events and service discovery.

## PostgreSQL

Create the `cube` and `earthdistance` extensions once as a superuser before the first start; the server's own user then needs no superuser rights. The server migrates its tables at every start. Connect over TLS (`sslmode=verify-full`) unless the database is on the same host or a private container network.

## RabbitMQ

With `AMQP_URL` set, the server:

- shares back-channel logouts with the other services on the fanout exchange `AMQP_LOGOUT_EXCHANGE` (`oidc.logout`), from its durable queue `AMQP_LOGOUT_QUEUE`;
- revokes the API tokens, and refuses the client certificates, of users the API's directory sync disables (fanout exchange `tmd.users`);
- with `SERVICE_DISCOVERY_SECRET` and `SERVICE_URL`, announces itself on the topic exchange `tmd.services` and hands the services in `SERVICE_TOKEN_CLIENTS` (the tile server) an API token valid for `SERVICE_TOKEN_TTL`.

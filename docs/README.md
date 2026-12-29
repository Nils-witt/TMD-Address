# TMD-Address

`tmd-address` is the address lookup and management service of the TMD stack: streets, house numbers and geo objects (named points such as hydrants or hospitals, grouped by `group`), stored in PostgreSQL and served over a JSON HTTP API. A React admin UI is embedded in the binary and served at `/ui/`.

In the TMD stack, Universam's SPA ([TMD-SPA](https://github.com/Nils-witt/TMD-SPA)) suggests addresses from it while a user types, and the tile server ([TMD-Tiles](https://github.com/Nils-witt/TMD-Tiles)) pushes its geo objects here and looks addresses up. To report a vulnerability, see [SECURITY.md](https://github.com/Nils-witt/TMD-Address/blob/main/SECURITY.md).

## Features

- **Streets, house numbers and geo objects** with coordinates, cities and districts; create, edit and delete them in the UI or the API, in bulk (`POST /api/bulk`) or by external ID ([Web UI](user/README.md)).
- **Search and suggestions**: address search, prefix suggestions for streets, house numbers, cities, districts and geo objects (`/api/suggest/*`, one request per form field), and **reverse geocoding** of a coordinate to the nearest addresses and places ([API and tokens](user/api.md)).
- **Collectors**: executables in `COLLECTORS_DIR` that fetch addresses from a source (open data, OpenStreetMap, another tmd-address) and are synced into the database. Run them on demand or on a cron schedule, configure their settings in the UI, and follow their runs and logs live. Rows a collector owns are read-only in the API ([Collectors](runtime/README.md), [contract](collectors/contract.md)).
- **Export and import** of streets with their house numbers and geo objects as one JSON document keyed by natural keys, to move data between instances ([Export and import](user/transfer.md)), and deleting them by source: manual rows or those of some collectors ([Deleting data](user/transfer.md#deleting-data)).
- **Authentication**: OIDC access tokens for writes, read-only access for the tokens of other applications (`OIDC_READONLY_ISSUERS`), client certificates verified by an mTLS proxy, which act as the user they name (`PROXY_AUTH_HEADER`), and static API tokens (`tmd_address_api_…`) for scripts and service accounts ([OpenID Connect provider](external/oidc-provider.md)).
- **OIDC back-channel logout** and **service discovery**, shared with the other TMD services over RabbitMQ; service discovery hands the tile server an API token automatically.
- **Web UI** in English, and the **OpenAPI** spec with Swagger UI at `/docs`.

## How these docs are organized

| Section | What it covers |
|---|---|
| **External components** | PostgreSQL, the OpenID provider, RabbitMQ, the reverse proxy |
| **Configuration** | The environment variables read at startup |
| **Runtime configuration** | What admins change while it runs: collectors, their settings and schedules, service account tokens |
| **User guide** | The web UI, export and import, the API |
| **Collectors** | The contract a collector implements, with its JSON schemas |
| **Operations** | Docker, upgrading from address-serv |
| **Development** | Make targets, checks, releasing |

# API and tokens

The JSON API is described in [`openapi.yaml`](https://github.com/Nils-witt/TMD-Address/blob/main/internal/delivery/http/openapi.yaml). A running server serves it at `/docs/openapi.yaml`, with Swagger UI at `/docs`.

## Authentication

Send `Authorization: Bearer <token>`, with an access token of the OpenID Connect provider or an API token (`tmd_address_api_…`). Who may do what is in [OpenID Connect provider](../external/oidc-provider.md#who-may-do-what).

API tokens come from tmd-kit, the same as in the other TMD services. Create your own on the **API tokens** page (`/api/tokens`); a token acts with your access and is shown only once. Issuing one needs a sign-in at the provider within `TOKEN_LOGIN_MAX_AGE` (15 minutes), so a stolen access token is not enough: otherwise the answer is 403 with the type `urn:universam:problem:login-required`, and the client signs in again with `prompt=login`. A token is valid for `TOKEN_MAX_LIFETIME` (a year) at most, which is also what one without an `expires_at` gets; a later one is a 400. The lists say what applies in `max_lifetime_seconds` (null: no limit) and `login_required`. The tokens of a user the API's directory sync disables are revoked (with `AMQP_URL`). Admins issue tokens for service accounts ([Service accounts and tokens](../runtime/tokens.md)).

## Endpoints

| Area | Routes |
|---|---|
| Data | `/api/streets`, `/api/house-numbers`, `/api/geo-objects` (also `by-external-id/{externalId}` and `bulk-delete`), `/api/cities`, `/api/districts`, bulk changes with `POST /api/bulk` |
| Search | `/api/addresses/search`, reverse geocoding of a coordinate with `/api/reverse`. Like the suggestions, without the rows of [hidden collectors](../runtime/README.md#hiding-addresses) |
| Suggestions | `/api/suggest/streets`, `house-numbers`, `cities`, `districts`, `geo-objects`, `reverse`: what an address form suggests while it is typed into, one request per field. Read-only tokens may call them; Universam's SPA does |
| Export and import | `/api/export`, `/api/import` ([Export and import](transfer.md)) |
| Delete by source | `DELETE /api/data`: manual rows, those of some collectors (admins), or both ([Deleting data](transfer.md#deleting-data)) |
| Who am I | `GET /api/me`: the name of the user the token or client certificate stands for |
| Tokens | `/api/tokens`, `/api/service-accounts/{name}/tokens` |
| Collectors | `/api/collectors…`, `/api/collector-runs/…`, `/api/collector-events` (admins) |
| Change log for [read-only caches](../operations/caches.md) | `GET /api/replica/…`, with `INSTANCE_ROLE` only; signed by the instances |
| Probes | `/health`, `/ready`, `/api/status` without a token; `/api/version` |

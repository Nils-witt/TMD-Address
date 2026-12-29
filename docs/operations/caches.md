# Read-only caches

A cache is a second instance of the whole stack, for example in a vehicle, that holds a read-only copy of the data and stays usable without a connection. How to set one up, and how it is registered, is in the [API's docs](https://github.com/Nils-witt/TMD-API/blob/main/docs/operations/caches.md); the mechanism is [tmd-kit's](https://github.com/Nils-witt/TMD-Kit/blob/main/docs/user/replica.md). This page is about tmd-address.

It shares the identity of its stack's API: mount the API's `KEYS_DIR` read-only at `INSTANCE_KEYS_DIR` and set `INSTANCE_API_URL`. The API has to start first.

## At the cloud

With `INSTANCE_ROLE=cloud` the server records every change and serves it below `/api/replica/` to the caches registered at the API. The database grows by up to two snapshots of the addresses and 30 days of changes. Remove `INSTANCE_ROLE` to stop: the next start empties the log.

## At a cache

Set `INSTANCE_ROLE=cache`, `CLOUD_URL`, `CLOUD_SERVER_ID`, `CLOUD_PUBLIC_KEY_FILE` and `OIDC_CACHE_DIR` (a writable volume), and once, as a superuser, let the database role apply changes without triggers: `GRANT SET ON PARAMETER session_replication_role TO address;`

It follows the cloud's tmd-address, and other caches at their `address_url` while the cloud can't be reached. A cache

- refuses every change with 403 and the problem type `urn:universam:problem:read-only-instance`. The web UI still shows its buttons;
- runs no collectors and has no collector routes: it gets their results from the cloud;
- accepts the offline passes of the cloud's API besides access tokens, for looking addresses up only. It asks the API of its own stack at most once a minute whether the user may still sign in;
- accepts none of the cloud's API tokens.

Update the cloud first, then the caches: they exchange data only at the same database schema.

## What leaves the cloud

`streets`, `house_numbers`, `geo_objects`, `hidden_collectors` (only the IDs of the collectors whose addresses are [hidden](../runtime/README.md#hiding-addresses)) and `provider_logouts`. The collectors stay, as their settings and logs may hold credentials, and so do all API tokens and the users known for client certificates, which a cache does not take. An address keeps the ID of its collector. The list is `ReplicaTables` in `internal/infrastructure/postgres/replica.go`; the server refuses to start with a table that is not in it.

## Monitoring

`replica` in `GET /api/status` holds `epoch`, `position` and `synced_at`. A cache is up to date when its `position` equals the cloud's in the same epoch; `synced_at` is when it last was.

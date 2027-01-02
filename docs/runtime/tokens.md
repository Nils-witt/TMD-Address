# Service accounts and tokens

Members of `ADMIN_GROUP` issue API tokens for service accounts (`service:<name>`) at `/api/service-accounts/{name}/tokens`, for scripts and other services. The tile server doesn't need one when service discovery is on: tmd-address hands the services in `SERVICE_TOKEN_CLIENTS` a token valid for `SERVICE_TOKEN_TTL` and renews it. Without discovery, issue one for the tile server and set it as its `ADDRESS_TOKEN`.

Issuing a token needs a sign-in at the provider within `TOKEN_LOGIN_MAX_AGE`, and it is valid for `TOKEN_MAX_LIFETIME` at most: renew the ones scripts use before they expire.

A token is shown only once, when it is created, and stops working at once when it is revoked. How tokens are used is in [API and tokens](../user/api.md).

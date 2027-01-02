# OpenID Connect provider

Register `OIDC_CLIENT_ID` as a **public** client (no secret) for the authorization code flow with PKCE, which the UI signs in with:

- redirect URI `<base URL>/ui/callback`, post-logout redirect URI `<base URL>/ui/login`;
- the scopes in `OIDC_SCOPES` (default `openid profile email offline_access`); `offline_access` gets the refresh token the UI renews its access token with, without it the UI signs out when the access token expires;
- access tokens that are JWTs with `OIDC_AUDIENCE` (default: the client ID) in `aud`, carrying the groups claim (`OIDC_GROUPS_CLAIM`) for `ADMIN_GROUP`;
- the claims `scope` and `azp` (or `client_id`) in them, which tell them apart from ID tokens: Authentik sends `scope` since 2025.10;
- a lifetime of at most `OIDC_MAX_TOKEN_LIFETIME` (24 hours), and `auth_time` in them, which issuing API tokens asks for (`TOKEN_LOGIN_MAX_AGE`);
- optionally the back-channel logout URL `<base URL>/auth/backchannel-logout`; its logout tokens carry `OIDC_LOGOUT_AUDIENCE`.

## Who may do what

| Caller | Access |
|---|---|
| Access token of `OIDC_ISSUER` or an `OIDC_TRUSTED_ISSUERS` issuer, for `OIDC_AUDIENCE` | Full access to the data |
| Member of `ADMIN_GROUP` | Also collectors, deleting their rows, and the API tokens of service accounts |
| Access token of an `OIDC_READONLY_ISSUERS` issuer, any audience | GET on the address lookups only (`/api/streets`, `/api/house-numbers`, `/api/cities`, `/api/districts`, `/api/geo-objects`, `/api/reverse`, `/api/addresses/search`, `/api/suggest/*`); anything else answers 403. In the TMD stack, Universam's (the SPA's) issuer |
| Request from one of `TRUSTED_PROXIES` naming its client in `PROXY_AUTH_HEADER` | Everything the named user may do, except token management; 401 for a name that never signed in here ([Reverse proxy](reverse-proxy.md)) |
| API token `tmd_address_api_…` | Its owner's access ([API and tokens](../user/api.md)) |

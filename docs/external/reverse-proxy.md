# Reverse proxy

tmd-address speaks plain HTTP and has no rate limiting of its own. In
production, put it behind a reverse proxy that terminates TLS and limits
requests, and don't expose its port anywhere else: every request carries a
bearer token.

## Must

- **Terminate TLS** and redirect HTTP to HTTPS. The UI signs in with PKCE,
  which browsers only allow in a secure context, and its redirect URIs
  (`<base URL>/ui/callback`, `<base URL>/ui/login`) and the back-channel
  logout URL (`<base URL>/auth/backchannel-logout`) must be `https://`.
- **Never pass `PROXY_AUTH_HEADER` from a client.** If an mTLS proxy names
  clients in that header (e.g. `X-SSL-Client-CN`), every proxy in front of
  tmd-address must set it itself or clear it. tmd-address only accepts it
  from `TRUSTED_PROXIES`, but a proxy listed there would otherwise forward a
  client's own value. Overwrite it, don't append: a request with the header
  twice names nobody.
- **Pass WebSocket upgrades on `/api/collector-events`** with a long idle
  timeout (e.g. 1 h): the UI follows collector runs over it. The token travels
  in the `Sec-WebSocket-Protocol` header, so the proxy must pass that header
  unchanged.
- **Allow request bodies of 128 MiB** for `POST /api/import` (an export
  document), and large ones for `POST /api/bulk`.
- **Preserve `Host`, pass `OPTIONS` through and add no `Access-Control-*`
  headers**: tmd-address answers CORS itself (`CORS_ALLOWED_ORIGINS`). Don't
  compress again: tmd-address gzips its responses.
- **With `INSTANCE_ROLE`, pass `/api/replica/` through** with its
  `Authorization` header, a read timeout above 30 s (`/batches` waits for
  changes) and no authentication or response size limit of the proxy's own.
  The [caches](../operations/caches.md) sign their requests.
- **Rate limit** (below).

## Should

- Set `X-Forwarded-For` and `X-Forwarded-Proto` for the proxy's own logs and
  for consistency with the other TMD services. tmd-address itself uses
  `TRUSTED_PROXIES` only to decide whose `PROXY_AUTH_HEADER` it accepts.
- Send `Strict-Transport-Security`; tmd-address does not.
- Use `GET /ready` as the health check (no token needed): it answers 503
  while the database is unreachable or the server is shutting down.
  `GET /health` only says the process is up. Forward `GET /api/status`
  (build and instance, no token) too.
- Not cache `/api/` responses: they depend on the caller's token.

## Rate limiting

Limit by client IP:

| Routes | Limit |
| --- | --- |
| `/auth/backchannel-logout` (no token needed) | Strict, e.g. 30 per minute, burst 10 |
| `/api/import`, `/api/bulk`, `/api/export`, `/api/data`, `/api/collectors/*` | Moderate, e.g. a few per minute: each one is heavy on the database |
| `/api/suggest/*`, `/api/reverse`, `/api/addresses/search` | Generous: an address form sends one request per keystroke and field |
| Everything else | Generous, e.g. 50 per second |

Many SPA users behind one NAT share one IP; size the suggestion limit for
that.

## Example (nginx)

```nginx
limit_req_zone $binary_remote_addr zone=address_auth:10m  rate=30r/m;
limit_req_zone $binary_remote_addr zone=address_heavy:10m rate=6r/m;
limit_req_zone $binary_remote_addr zone=address_api:10m   rate=50r/s;
limit_req_status 429;

map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 443 ssl;
    http2 on;
    server_name address.example.com;
    # ssl_certificate, ssl_certificate_key ...

    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    client_max_body_size 130m;

    proxy_http_version 1.1;
    proxy_set_header Host              $host;
    proxy_set_header X-Forwarded-For   $remote_addr;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade           $http_upgrade;
    proxy_set_header Connection        $connection_upgrade;
    proxy_set_header X-SSL-Client-CN   "";   # never from the client
    proxy_read_timeout 300s;                 # imports, exports, deletions

    location = /auth/backchannel-logout {
        limit_req zone=address_auth burst=10 nodelay;
        proxy_pass http://address:8080;
    }

    location ~ ^/api/(import|bulk|export|data)$ {
        limit_req zone=address_heavy burst=5 nodelay;
        proxy_pass http://address:8080;
    }

    location = /api/collector-events {
        proxy_pass http://address:8080;
        proxy_read_timeout 1h;
        proxy_send_timeout 1h;
    }

    location / {
        limit_req zone=address_api burst=200 nodelay;
        proxy_pass http://address:8080;
    }
}

server {
    listen 80;
    return 301 https://$host$request_uri;
}
```

With Traefik (as in the TMD compose stack), Traefik sets the forwarded headers
and passes WebSockets itself; add a `rateLimit` middleware, a `headers`
middleware that clears `X-SSL-Client-CN` and sends HSTS, and raise the
entrypoint's `respondingTimeouts.readTimeout` for large imports.

## Client certificates (mTLS)

Universam users who sign in with a client certificate reach tmd-address
through a proxy that verifies the certificate and names the client. The web
UI, opened at that proxy's `/ui/`, signs them in with the certificate too,
without the provider:

```nginx
# The CN alone. $ssl_client_s_dn starts with the most specific attribute; a
# subject that doesn't start with a plain CN names nobody.
map $ssl_client_s_dn $ssl_client_cn {
    default "";
    "~^CN=(?<cn>[^,+\x5c]+)(?:[,+]|$)" $cn;
}

server {
    listen 443 ssl;
    server_name mtls.address.example.com;
    ssl_verify_client on;
    ssl_client_certificate /etc/nginx/client-ca.pem;

    location / {
        proxy_set_header Host $host;
        proxy_set_header X-SSL-Client-CN $ssl_client_cn;  # always overwritten
        proxy_http_version 1.1;                           # WebSocket (/api/collector-events)
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;  # the map in the example above
        proxy_read_timeout 300s;
        proxy_pass http://address:8080;
    }
}
```

The header carries the bare common name (`alice`), not the subject DN
(`CN=alice,O=Example`), which is not parsed. nginx has no variable for
the CN, hence the `map` (in the `http` block). Don't match `CN=` anywhere in
the subject: another attribute's value may contain it.

Set `PROXY_AUTH_HEADER=X-SSL-Client-CN` and this proxy's address in
`TRUSTED_PROXIES`. List the SPA's origin in `CORS_ALLOWED_ORIGINS` (not `*`),
since the browser sends the certificate with credentialed requests. The SPA
reaches this host as `mtlsAddressBaseUrl`.

- The common name names a user, ignoring case, and the client may do
  everything they may, with `ADMIN_GROUP` membership as of their last access
  token. Only token management refuses certificates; in the web UI it asks for
  a sign-in with the provider.
- `/api/collector-events`, a WebSocket, accepts a certificate only from the
  server's own origin or one listed by name in `CORS_ALLOWED_ORIGINS`; `*`
  doesn't count there. Pass the client's `Host` on unchanged, as above: the
  origin is compared with it. The connection closes every 15 minutes, and the
  UI reconnects, so the user is checked again.
- tmd-address knows the users who signed in here with the provider before. The
  tokens of `OIDC_READONLY_ISSUERS`, such as those Universam's SPA sends, don't
  count, so let certificate users sign in once at `/ui/`. An unknown name gets
  401, and so does one that several users have.
- With `PROXY_AUTH_MATCH=email` the common name is compared with the users'
  email addresses instead. Every address must be unique, and users should not
  be able to change their own.
- A user disabled in the directory gets 401 until they sign in here
  again. This needs `AMQP_URL`; without it, revoke the certificate at
  the proxy.
- A bearer token in the request wins over the certificate, and a rejected one
  doesn't fall back to it.
- A browser sends the certificate by itself, so a write it sends for another
  site gets 401, unless the site is in `CORS_ALLOWED_ORIGINS`.

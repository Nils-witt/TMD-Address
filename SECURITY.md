# Security Policy

## Supported versions

Fixes go into the latest release only. Upgrade to it before reporting, if you can.

| Version | Supported |
| --- | --- |
| Latest `v2.x` release | Yes |
| Older releases | No |
| `main` | Best effort (not a release) |

## Reporting a vulnerability

Report it privately. Don't open a public issue, pull request or discussion.

1. Open the repository's [Security tab](https://github.com/Nils-witt/TMD-Address/security) and choose **Report a vulnerability**. This is [GitHub's private vulnerability reporting](https://github.com/Nils-witt/TMD-Address/security/advisories/new).
2. Describe:
   - the affected version or commit
   - how it is deployed (behind which reverse proxy, with OIDC, read-only issuers, client certificates via `PROXY_AUTH_HEADER` or API tokens)
   - the steps to reproduce it
   - what an attacker gains
3. A proof of concept helps. Test only against your own deployment, never against someone else's instance or data.

You can expect:

- An acknowledgement within 7 days.
- An assessment, and either a fix plan or the reason it is not treated as a vulnerability.
- Updates in the advisory until it is resolved.
- A fix released as a new version, then the advisory published. You are credited in it unless you ask not to be.

Please keep the report confidential until the advisory is published.

## Scope

In scope is this repository: address-serv (`cmd/address`) with its embedded admin UI, the Docker image `ghcr.io/nils-witt/tmd-address` and the release binaries. That includes, for example:

- authentication and authorization: OIDC tokens, read-only issuers and mTLS clients writing, API tokens, service accounts
- collectors: running anything but the executables in `COLLECTORS_DIR`, settings or secrets leaking through the UI, runs or logs, a collector's output writing beyond its own rows
- import and bulk writes, and injection through search and suggestions
- cross-site scripting in the admin UI, and data leaking through errors or logs

Out of scope:

- Issues that need a misconfigured deployment, such as a reverse proxy that passes the client's own `PROXY_AUTH_HEADER` through, or a `COLLECTORS_DIR` others can write to. See [the reverse proxy docs](docs/external/reverse-proxy.md) for the required setup.
- Vulnerabilities in dependencies without a way to reach them through the server. Dependabot and `govulncheck` cover those.
- Denial of service by volume. Rate limiting is the reverse proxy's job.
- The collectors themselves, which live in address-collectors.
- The rest of the TMD stack: the other TMD services, which have their own repositories: the API (TMD-API), the SPA (TMD-SPA), tmd-kit (TMD-Kit), the tile server (TMD-Tiles), address-collectors and the units server (TMD-Units). Report to the repository concerned. If you are unsure which one, report here.

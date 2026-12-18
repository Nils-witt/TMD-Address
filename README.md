# TMD-Address (tmd-address)

An address lookup and management service: streets, house numbers and geo
objects (named points such as hydrants or hospitals, grouped by `group`),
stored in PostgreSQL and served over a JSON HTTP API. A React admin UI is
embedded in the binary and served at `/ui/`.

**Documentation: https://nils-witt.github.io/TMD-Address/** (the source is in
[`docs/`](docs/README.md)): dependencies and the reverse proxy, environment
variables, collectors, the web UI and API, operations and development.

To report a vulnerability, see [SECURITY.md](SECURITY.md).

## Quick start

```sh
docker compose up -d postgres        # local PostgreSQL on port 5438
cp .env.example .env                 # then set OIDC_ISSUER and OIDC_CLIENT_ID
go run ./cmd/address
```

Build the UI first (`npm ci && npm run build` in `frontend/`) to have it
embedded; without it the API still works. Open http://localhost:8080/ui/ for
the UI and http://localhost:8080/docs for the API.

## License

Copyright (C) 2026 Nils Witt

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, version 3 of the License.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for more details.

You should have received a copy of the GNU General Public License along with this program. If not, see <https://www.gnu.org/licenses/>. The full text is in [LICENSE](LICENSE) and [COPYING](COPYING).

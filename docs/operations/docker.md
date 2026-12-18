# Docker

The image (`ghcr.io/nils-witt/tmd-address`) is distroless: it has no shell, so
collectors mounted at `/collectors` must be static binaries. Its
`HEALTHCHECK` runs `address healthcheck`, which calls `GET /health`.

The probes need no token: `GET /health` (liveness), `GET /ready` (the
database answers; 503 while shutting down) and `GET /api/status` (build and
instance). On SIGTERM the server answers not ready and lets requests in
flight finish.

Mount the collectors at `/collectors` (`COLLECTORS_DIR`), writable only by root: the server runs what it finds there. `TZ` sets the time zone of collector schedules. The TMD root repository's `compose.yaml` runs the service with the rest of the stack, and the [reverse proxy](../external/reverse-proxy.md) page covers what sits in front of it.

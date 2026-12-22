# Development

```sh
make help              # list the targets
make ui                # build the embedded UI into frontend/dist
make build             # bin/address, with whatever is in frontend/dist
make run               # go run ./cmd/address (reads .env)
make test              # Go tests with -race -shuffle=on, and the UI's vitest tests
make cover             # coverage profile, report only
make lint              # golangci-lint v2 (.golangci.yaml, the shared TMD config) and oxlint for the UI
make fmt               # format Go and UI; make fmt-check fails on unformatted files
make vuln              # govulncheck
make check             # lint, vuln and test: what CI runs
./actions.sh           # the CI workflow's jobs, locally, without release or deploy (-l lists them)
make docker            # build the container image
make hooks             # enable the git pre-commit hook (once per clone)
cd frontend && npm ci && npm run dev   # proxies /api, /ui-config, /docs, /health, /ready to :8080
```

The UI is described in [`frontend/README.md`](https://github.com/Nils-witt/TMD-Address/blob/main/frontend/README.md).

Store and API integration tests need a throwaway PostgreSQL and run only with
`TEST_DATABASE_URL` set; they wipe that database. CI runs them against a PostgreSQL 17 service.

## Pre-commit hook

`make hooks` points git at the versioned hooks in [`.githooks/`](https://github.com/Nils-witt/TMD-Address/blob/main/.githooks/pre-commit). On every commit the hook checks
the staged files:

| Check | What it does |
|---|---|
| Hygiene | trailing whitespace and conflict markers, missing final newline, files over 1 MiB, YAML syntax (`tools/yamlcheck`) |
| Secrets | rejects `.env*` (except `.env.example`) and key files. Uses [gitleaks](https://github.com/gitleaks/gitleaks) if installed, otherwise built-in patterns |
| Go (only when Go files changed) | `go mod tidy -diff`, `golangci-lint fmt --diff`, `golangci-lint run`, `go test -short ./...` |
| UI (only when `frontend/` changed) | oxlint, Prettier on the staged UI files, `tsc -b` and the vitest tests |

Run the checks without committing via `./.githooks/pre-commit`, and skip them once with `git commit --no-verify`.

## Database diagram

[`docs/development/database.dbml`](https://github.com/Nils-witt/TMD-Address/blob/main/docs/development/database.dbml) describes the tables and their relationships in [DBML](https://dbml.dbdiagram.io/docs/). Paste it into [dbdiagram.io](https://dbdiagram.io/d) to see the diagram. It shows the schema after the last migration; a new migration changes it in the same commit.

## CI

CI runs the Go tests, golangci-lint, govulncheck, the UI's format check, lint, tests and build, and CodeQL. It also compares
the shared section of `CLAUDE.md` with the TMD root's copy. The TMD repository is private, so the check reads it with
the Actions secret `TMD_ROOT_TOKEN`, a fine-grained token that can only read Nils-witt/TMD's contents. Dependabot runs
get no Actions secrets and skip the comparison.

The code follows the clean-architecture layout of every TMD service (`internal/domain`, `internal/usecase`, `internal/infrastructure`, `internal/delivery/http`); [`CLAUDE.md`](https://github.com/Nils-witt/TMD-Address/blob/main/CLAUDE.md) describes the packages and conventions. Collectors are specified in [the collector contract](../collectors/contract.md).

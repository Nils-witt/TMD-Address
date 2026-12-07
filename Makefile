# Build, test and lint address-serv. Run `make` or `make help` for the targets.
#
# frontend/embed.go embeds frontend/dist, so no Go command compiles without
# it. Every Go target creates an empty placeholder there if it's missing, as
# CI does, so Go-only work never needs Node. Run `make ui` (or `make ui build`)
# for a binary with the real UI.

IMAGE      ?= tmd-address:dev

# Same build metadata as the Dockerfile and .goreleaser.yaml set; shown in the
# UI footer and at GET /api/version.
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     ?= $(shell git rev-parse HEAD 2>/dev/null)
BRANCH     ?= $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS    := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.branch=$(BRANCH) -X main.buildTime=$(BUILD_TIME)

# Tool versions, pinned so local runs and CI agree. GOLANGCI_LINT_VERSION
# must match .github/workflows/ci.yaml.
GOLANGCI_LINT_VERSION := 2.15.0
GOVULNCHECK_VERSION   := v1.9.0

.DEFAULT_GOAL := help

.PHONY: help build run ui test cover lint fmt fmt-check vuln tidy check hooks docker clean

help: ## List the targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-10s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

frontend/dist:
	mkdir -p frontend/dist && touch frontend/dist/.gitkeep

frontend/node_modules: frontend/package-lock.json
	npm --prefix frontend ci
	@touch $@

build: frontend/dist ## Build bin/address-serv (with whatever is in frontend/dist)
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/ ./cmd/address-serv

run: frontend/dist ## Run the server locally (reads .env)
	go run ./cmd/address-serv

ui: frontend/node_modules ## Build the embedded UI into frontend/dist
	npm --prefix frontend run build

test: frontend/dist ## Run the tests (DB tests skip without ADDRESS_SERV_TEST_DSN)
	go test -race -shuffle=on ./...

cover: frontend/dist ## Write a coverage profile to coverage.out and print the total
	go test -race -shuffle=on -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

lint: frontend/dist frontend/node_modules ## Run golangci-lint and oxlint
	@golangci-lint --version | grep -q "version $(GOLANGCI_LINT_VERSION) " || \
		echo "warning: golangci-lint is not v$(GOLANGCI_LINT_VERSION) (the version CI uses)" >&2
	golangci-lint run
	npm --prefix frontend run lint

fmt: frontend/node_modules ## Format the Go code and the UI
	golangci-lint fmt
	npm --prefix frontend run format

fmt-check: frontend/node_modules ## Fail on unformatted Go code or UI files
	golangci-lint fmt --diff
	npm --prefix frontend run format:check

vuln: frontend/dist ## Check for known vulnerabilities
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

tidy: ## Tidy go.mod and go.sum
	go mod tidy

check: lint vuln test ## What CI and the pre-commit hook check

hooks: ## Enable the versioned git hooks in .githooks/ for this clone
	git config core.hooksPath .githooks
	@echo "git hooks enabled (.githooks)"

docker: ## Build the container image
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BRANCH=$(BRANCH) --build-arg BUILD_TIME=$(BUILD_TIME) -t $(IMAGE) .

clean: ## Remove build output and coverage
	rm -rf bin dist coverage.out

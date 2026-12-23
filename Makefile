# stroppy-cloud Makefile
.PHONY: help configure build build-pipelines test lint fmt openapi generate-go generate-ts schemas-export schemas-test \
        tools db-gen migrate-generate migrate-clear \
        web-install web-dev web-build kit-bundle docs-install docs-dev docs-build \
        docker-build clean

# ============================================================
# Variables
# ============================================================
VERSION ?= $(shell scripts/version.sh)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
MODULE  := github.com/stroppy-io/stroppy-cloud
BINARY  := stroppy-server
LDFLAGS := -w -s -X $(MODULE)/internal/build.Version=$(VERSION) -X $(MODULE)/internal/build.Commit=$(COMMIT)
GOFLAGS := -trimpath -ldflags="$(LDFLAGS)"
GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0

DOCKER_IMAGE ?= ghcr.io/stroppy-io/stroppy-cloud
DOCKER_TAG   ?= $(VERSION)
COMPOSE_ENV ?= .env.compose
COMPOSE := docker compose --env-file "$(COMPOSE_ENV)"

# ============================================================
# Help
# ============================================================
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

# ============================================================
# Configure — check all dependencies
# ============================================================
GO_MINOR := 27
GO_PATCH := 4

configure: ## Check that all required tools are installed
	@echo "Checking dependencies..."
	@command -v go >/dev/null 2>&1 || { echo "ERROR: go is not installed"; exit 1; }
	@v=$$(go version | awk '{print $$3}'); echo "  go $$v"; \
		min="1.$(GO_MINOR).$(GO_PATCH)"; \
		ok=$$(printf '%s\n%s\n' "$$min" "$${v#go}" | sort -V | head -1); \
		[ "$$ok" = "$$min" ] || { echo "ERROR: go $$min or newer is required (go.mod), found $$v"; exit 1; }
	@command -v node >/dev/null 2>&1 && echo "  node $$(node --version)" || echo "  WARNING: node not found (needed for web)"
	@command -v yarn >/dev/null 2>&1 && echo "  yarn $$(yarn --version)" || echo "  WARNING: yarn not found (needed for web)"
	@command -v golangci-lint >/dev/null 2>&1 && echo "  golangci-lint $$(golangci-lint --version 2>/dev/null | awk '{print $$4}')" || echo "  WARNING: golangci-lint not found"
	@echo "All required dependencies OK"

# ============================================================
# Build
# ============================================================
build: web-build ## Build the stroppy-server binary (with embedded SPA)
	@mkdir -p bin
	CGO_ENABLED=0 go build $(GOFLAGS) -o bin/$(BINARY) ./cmd/stroppy-cloud/

calib-image: ## Build and push the calibration container to our registry (login as stroppy-push first)
	docker build --platform linux/amd64 -t registry.stroppy.io/stroppy-io/calib:1 deployments/calib
	docker push registry.stroppy.io/stroppy-io/calib:1

MINIO_RELEASE ?= RELEASE.2025-10-15T17-29-55Z
minio-image: ## Build MinIO from its release tag and push it to our registry (login as stroppy-push first)
	docker build --platform linux/amd64 --build-arg RELEASE=$(MINIO_RELEASE) -t registry.stroppy.io/stroppy-io/minio:$(MINIO_RELEASE) deployments/minio
	docker push registry.stroppy.io/stroppy-io/minio:$(MINIO_RELEASE)

impala-hms-image: ## Build Impala's Hive metastore with the S3A jars and push it to our registry (login as stroppy-push first)
	docker build --platform linux/amd64 -t registry.stroppy.io/stroppy-io/impala-hms:4.5.3 deployments/impala-hms
	docker push registry.stroppy.io/stroppy-io/impala-hms:4.5.3

build-pipelines: ## Build the graphene pipeline binaries (linux/amd64, shipped in the server image)
	@mkdir -p bin
	cd pipelines && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o ../bin/stroppy-provider-verify ./cmd/provider-verify/
	cd pipelines && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o ../bin/stroppy-provider-config ./cmd/provider-config/
	cd pipelines && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o ../bin/stroppy-quotas ./cmd/quotas/
	cd pipelines && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o ../bin/stroppy-pack-run ./cmd/pack-run/

# ============================================================
# OpenAPI → code
# ============================================================
OPENAPI    := openapi/openapi.yaml
OPENAPI_30 := openapi/.build/openapi.3.0.yaml
OGEN       := go run github.com/ogen-go/ogen/cmd/ogen@v1.20.3

openapi: ## Merge openapi/parts/*.yaml into openapi/openapi.yaml
	python3 scripts/openapi_merge.py

generate-go: openapi ## Generate the ogen server/client into internal/oas
	@mkdir -p $(dir $(OPENAPI_30))
	python3 scripts/openapi_to_30.py $(OPENAPI) $(OPENAPI_30)
	$(OGEN) --config .ogen.yaml --target internal/oas --package oas --clean $(OPENAPI_30)

generate-ts: openapi ## Generate TypeScript API types (and enum value lists) into web/src/api
	cd web && yarn generate
	python3 scripts/openapi_enums.py $(OPENAPI) web/src/api/enums.ts

.PHONY: contract-check
contract-check: ## Verify the reviewed contract and the browser JSON boundary
	python3 pipelines/live/tools/contract_lock.py
	cd web && yarn test:contract

schemas-export: ## Export schemapb schemas (protoJSON + TS types) into web/src/schemas
	cd pipelines && go run ./cmd/schemas-export -out ../web/src/schemas

schemas-test: ## Run schema tests (add ARGS=-update to refresh goldens)
	cd pipelines && go test ./schemas/... $(ARGS)

# ============================================================
# Postgres store codegen (sqld toolchain)
# ============================================================
SQLD_CFG := internal/infrastructure/postgres/sqld.yaml

tools: ## Install the sqld code generators into ./bin
	GOFLAGS=-mod=mod GOBIN=$$(pwd)/bin go install github.com/gopherex/sqld/cmd/sqld@v1.1.11
	GOFLAGS=-mod=mod GOBIN=$$(pwd)/bin go install github.com/gopherex/sqld/cmd/sqld-gen-go@v1.1.11
	GOFLAGS=-mod=mod GOBIN=$$(pwd)/bin go install github.com/gopherex/sqld/cmd/sqld-gen-bob@v1.1.11

db-gen: tools ## Generate gen/db + gen/bob from schema.sql + queries/*.sql
	./bin/sqld generate -c $(SQLD_CFG)

migrate-generate: tools ## Generate a migration by schema diff (usage: make migrate-generate name=add_table)
	@test -n "$(name)" || (echo "usage: make migrate-generate name=add_table" && exit 2)
	./bin/sqld migrate generate $(name) -c $(SQLD_CFG)

migrate-clear: tools ## Regenerate the single bootstrap migration from schema.sql, then regenerate code
	rm -f internal/infrastructure/postgres/migrations/*.sql
	./bin/sqld migrate generate bootstrap -c $(SQLD_CFG)
	@for f in internal/infrastructure/postgres/migrations/*.sql; do \
		awk 'index(tolower($$0), "-- sqld:" "up") == 1 { next } index(tolower($$0), "-- sqld:" "down") == 1 { exit } { print }' "$$f" > "$$f.tmp"; \
		mv "$$f.tmp" "$$f"; \
	done
	$(MAKE) db-gen

# ============================================================
# Test / lint
# ============================================================
# TEMPORAL_DEBUG is the test environment's patience: under the race detector a
# workflow goroutine runs slower than the sdk's 1 s deadlock detector
# (TMPRL1101) and fires on healthy code. The switch is read when the sdk
# loads, so it is set for the test process here, never for a server.
# The language server runs inside the API server: a bounded fuzz over its
# request handlers (the seeds run with every `go test`).
fuzz-lsp:
	cd pipelines && go test ./pack/lsp/ -run xxx -fuzz=FuzzRequests -fuzztime=30s

test-db: tools ## Run integration tests under the race detector (testcontainers Postgres, RustFS, Victoria; fake Graphene; needs Docker)
	TEMPORAL_DEBUG=1 go test -tags=integration -race ./cmd/... -count=1 -p 1 -timeout=40m

test-stands: ## Bring the shipped stands up on real servers in the local Docker and run every load on them
	go test -tags=stand ./packs/ -run 'StandsComeUp|LoadsRun' -count=1 -parallel=4 -timeout=15m

test: ## Run unit tests (both modules: the server and the pipelines, the LSP conformance included)
	go test ./... -count=1 -race
	cd pipelines && TEMPORAL_DEBUG=1 go test ./... -count=1 -race

# Until task 1.10 removes the old path, the gate covers code newer than
# main; block-A code passes the full global config (AGENTS.md).
lint: ## Run linters (new code since main until 1.10)
	$(GOLANGCI_LINT) run --new-from-merge-base=main ./...

.PHONY: lint-pipelines
lint-pipelines: ## Lint the pipeline module (new code since main until 1.10)
	cd pipelines && $(GOLANGCI_LINT) run --config ../.golangci.yaml --new-from-merge-base=main ./...

fmt: ## Format Go code
	gofmt -s -w .
	go vet ./...

# ============================================================
# Web
# ============================================================
web-install: ## Install web dependencies
	cd web && yarn install --frozen-lockfile

web-dev: ## Start web dev server (proxies API to localhost:18347)
	cd web && yarn dev

web-build: ## Build web for production
	cd web && yarn build

kit-bundle: ## Build the UI kit bundle for HTML reports (web/dist-kit)
	cd web && yarn build:kit

# ============================================================
# Docs
# ============================================================
docs-install: ## Install docs dependencies
	cd docs && yarn install

docs-dev: ## Start docs dev server
	cd docs && yarn start

docs-build: ## Build docs static site
	cd docs && yarn build

# ============================================================
# Docker
# ============================================================
.PHONY: dev dev-down dev-logs
dev: ## Build and start the local server with embedded UI and PostgreSQL
	@test -f "$(COMPOSE_ENV)" || { echo "Copy .env.compose.example to $(COMPOSE_ENV) and set the Graphene token"; exit 1; }
	VERSION=$(VERSION) COMMIT=$(COMMIT) $(COMPOSE) up --build -d

dev-down: ## Stop the local stack, keeping PostgreSQL data and cloud resources
	$(COMPOSE) down

stand-seed: ## Seed the stand: the Kratos identity dev@stroppy.local owning tenant acme, the packages published (deployments/stand/seed.py)
	python3 -I deployments/stand/seed.py

dev-reset: ## Stop the local stack and DROP local data (postgres volume included)
	$(COMPOSE) down -v

dev-logs: ## Follow local server logs
	$(COMPOSE) logs -f server

docker-build: ## Build the server image (server + pipeline binaries)
	docker build --platform linux/amd64 --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t $(DOCKER_IMAGE):$(DOCKER_TAG) -f deployments/Dockerfile .

.PHONY: release
release: ## Create and push a vX.Y.Z tag; no local builds or tests
	bash scripts/release.sh "$(RELEASE_VERSION)"

# ============================================================
# Clean
# ============================================================
clean: ## Clean build artifacts
	rm -rf bin web/dist

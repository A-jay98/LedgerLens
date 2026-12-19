# LedgerLens dev commands. Run `make` to list them. Run inside the dev shell
# (direnv loads it; else `nix develop`). Needs GNU make >= 3.82.

SHELL := bash
.SHELLFLAGS := -euo pipefail -c
.ONESHELL:
.DEFAULT_GOAL := help

.PHONY: go-build help gen dev-db dev-db-stop migrate migration serve test lint fmt check web-install web web-check web-fmt web-build web-embed build image

help: ## List commands
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

migration: ## Create a migration: make migration NAME=add_thing
	goose -dir internal/db/migrations create $(NAME) sql

gen: ## Regenerate code: Go server and TypeScript types from api/openapi.yaml
	go generate ./...
	cd web && pnpm -s gen

# Development environment: a local Postgres in .data/pg (unix socket) and a throwaway secret key.
DEV_PG := $(CURDIR)/.data/pg

dev-db: ## Start (creating if needed) the local development Postgres
	if [ ! -d $(DEV_PG)/data ]; then
		mkdir -p $(DEV_PG)
		initdb -D $(DEV_PG)/data -U ledgerlens --auth=trust --no-sync -E UTF8 --no-locale >/dev/null
	fi
	pg_ctl -D $(DEV_PG)/data -l $(DEV_PG)/log -o "-k $(DEV_PG) -c listen_addresses=''" -w start || true
	createdb -h $(DEV_PG) -U ledgerlens ledgerlens 2>/dev/null || true

dev-db-stop: ## Stop the local development Postgres
	pg_ctl -D $(DEV_PG)/data -m fast stop

define DEV_ENV
LEDGERLENS_DATABASE_URL="host=$(DEV_PG) user=ledgerlens dbname=ledgerlens" \
LEDGERLENS_PUBLIC_URL=http://localhost:5173 \
LEDGERLENS_SECRET_KEY=dev-only-secret-key-dev-only-secret-key \
LEDGERLENS_LISTEN=127.0.0.1:8087 \
LEDGERLENS_DATA_DIR=$(CURDIR)/.data
endef

migrate: dev-db ## Apply migrations to the development database
	$(DEV_ENV) go run ./cmd/ledgerlens migrate

serve: migrate ## Run the API on 127.0.0.1:8087 against the development database
	$(DEV_ENV) go run ./cmd/ledgerlens serve

test: ## Run Go tests
	go test -race ./...

lint: ## Lint Go code
	golangci-lint run ./...

fmt: web-fmt ## Format everything
	treefmt

check: lint test web-check ## Everything CI runs, minus the builds
	treefmt --fail-on-change

web-install: ## Install web dependencies exactly as locked
	cd web && pnpm install --frozen-lockfile

web: ## Run the web dev server on localhost:5173 (proxies /api to :8087)
	cd web && pnpm exec vite

web-check: ## Lint, typecheck and test the web app
	cd web && pnpm -s check

web-fmt: ## Format the web app
	cd web && pnpm -s format

web-build: ## Production build of the web app into web/dist
	cd web && pnpm -s build

web-embed: web-build ## Copy the built web app where the Go binary embeds it
	mkdir -p internal/web/dist
	cp -R web/dist/. internal/web/dist/

# Stamped into the binary; CI passes RELEASE_TAG=r<run number>.
RELEASE_TAG ?= dev
RELEASE_COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null)
BUILDINFO = github.com/a-jay98/ledgerlens/internal/buildinfo

OUT ?= bin/ledgerlens

go-build: ## Build $(OUT) with the embedded web app as it stands (GOOS/GOARCH honoured)
	CGO_ENABLED=0 go build -trimpath \
		-ldflags="-s -X $(BUILDINFO).Version=$(RELEASE_TAG) -X $(BUILDINFO).Commit=$(RELEASE_COMMIT) -X $(BUILDINFO).BuiltAt=$$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
		-o $(OUT) ./cmd/ledgerlens

build: web-embed go-build ## Build ./bin/ledgerlens (host OS/arch) with the web app embedded

image: ## Build the container image with Nix (result is a tarball for `docker load`)
	nix build .#image

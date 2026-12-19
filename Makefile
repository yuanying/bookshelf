SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

GO ?= go
UI := web/_ui
# Keep the linker version tied to the source when building outside release CI.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
DIST_PLATFORMS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

.PHONY: help web fmt fmt-check vet lint test tidy build demo dist vuln image-check

help: ## Show available targets.
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-11s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

$(UI)/node_modules/.bookshelf-deps: $(UI)/package.json $(UI)/package-lock.json .node-version
	npm --prefix $(UI) ci --no-audit --no-fund
	touch $@

# Go embeds the production assets at compile time, including when running tests.
web: $(UI)/node_modules/.bookshelf-deps ## Build the Preact assets.
	npm --prefix $(UI) run build

fmt: ## Format Go sources.
	gofmt -w cmd internal web/assets.go

fmt-check: ## Check Go formatting.
	@unformatted="$$(gofmt -l cmd internal web/assets.go)"; \
	if [ -n "$$unformatted" ]; then printf '%s\n' "$$unformatted"; exit 1; fi

vet: web ## Run go vet.
	$(GO) vet ./...

lint: fmt-check web ## Run golangci-lint and TypeScript type checking.
	$(GO) tool golangci-lint run ./...
	npm --prefix $(UI) run typecheck

test: web ## Run Go and Web unit tests.
	$(GO) test ./...
	npm --prefix $(UI) test

tidy: ## Tidy go.mod and go.sum.
	$(GO) mod tidy

build: web ## Build bin/bookshelf with the UI embedded.
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/bookshelf ./cmd/bookshelf

DEMO_LISTEN ?= 127.0.0.1:18082
# Set DEMO_BOOKS to a real shelf to browse it read-only. The index and the reviews stay in a temporary directory.
DEMO_BOOKS ?=

demo: web ## Serve a synthetic bookshelf without authentication for trying the Web UI.
	BOOKSHELF_E2E=1 BOOKSHELF_E2E_LISTEN=$(DEMO_LISTEN) BOOKSHELF_E2E_BOOKS=$(DEMO_BOOKS) \
		$(GO) test -v -count=1 -timeout 0 -run '^TestWebE2E$$' ./cmd/bookshelf

dist: web ## Build local distribution archives and SHA-256 checksums.
	mkdir -p dist
	archives=(); \
	for platform in $(DIST_PLATFORMS); do \
		os="$${platform%/*}"; arch="$${platform#*/}"; \
		archive="bookshelf_$(VERSION)_$${os}_$${arch}.tar.gz"; \
		CGO_ENABLED=0 GOOS="$$os" GOARCH="$$arch" \
			$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/bookshelf ./cmd/bookshelf; \
		tar -C dist -czf "dist/$$archive" bookshelf; \
		archives+=("$$archive"); \
	done; \
	rm dist/bookshelf; \
	cd dist && shasum -a 256 "$${archives[@]}" > checksums.txt

image-check: ## Build the container and check the version of its entry point.
	docker build --build-arg VERSION=ci -t bookshelf:ci .
	test "$$(docker run --rm bookshelf:ci --version)" = ci

vuln: web ## Report known reachable Go vulnerabilities.
	$(GO) tool govulncheck ./...

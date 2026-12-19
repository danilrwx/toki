GO ?= go
GOLANGCI_LINT ?= golangci-lint
OUTPUT ?= tk
VERSION ?= dev

all: build

build:
	CGO_ENABLED=0 $(GO) build -mod=readonly -trimpath -ldflags='-s -w -X main.version=$(VERSION)' -o "$(OUTPUT).new" ./cmd/tk
	mv -f "$(OUTPUT).new" "$(OUTPUT)"

check:
	$(GO) test -race -mod=readonly ./...
	$(GO) vet -mod=readonly ./...

lint:
	$(GOLANGCI_LINT) run --timeout=10m

fmt:
	$(GOLANGCI_LINT) fmt

.PHONY: all build check lint fmt

screenshots screenshots-check:
	@set -eu; tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	CGO_ENABLED=0 $(GO) build -mod=readonly -trimpath -o "$$tmp/tk" ./cmd/tk; \
	(cd scripts/gallery && $(GO) test -mod=readonly -count=1 -timeout=60s -tk "$$tmp/tk" $(if $(filter screenshots,$@),-update))

.PHONY: screenshots screenshots-check

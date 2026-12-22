# Copyright 2026 Daniil Antoshin
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

GO ?= go
GOLANGCI_LINT ?= golangci-lint
OUTPUT ?= tk
VERSION ?= dev
RELEASE_KEY :=
TAGS ?= $(if $(filter dev,$(VERSION)),tokidebug,)

all: build

build:
	CGO_ENABLED=0 $(GO) build $(if $(TAGS),-tags '$(TAGS)') -mod=readonly -trimpath -ldflags='-s -w -X main.version=$(VERSION) -X github.com/danilrwx/toki/internal/update.releaseKey=$(RELEASE_KEY)' -o "$(OUTPUT).new" ./cmd/tk
	mv -f "$(OUTPUT).new" "$(OUTPUT)"

install: build
	@set -eu; dir="$$HOME/.local/bin"; mkdir -p "$$dir"; \
	tmp=$$(mktemp "$$dir/.tk.XXXXXXXX"); trap 'rm -f "$$tmp"' EXIT; \
	install -m 700 "$(OUTPUT)" "$$tmp"; mv -f "$$tmp" "$$dir/tk"

check:
	$(GO) test -race -mod=readonly ./...
	$(GO) test -race -mod=readonly -tags tokidebug ./internal/diag ./internal/agent ./internal/cli ./internal/tui
	$(GO) vet -mod=readonly ./...

fuzz:
	$(GO) test -mod=readonly ./internal/agent -run '^$$' -fuzz '^FuzzToolAndResponseBoundaries$$' -fuzztime=5s -parallel=2

lint:
	$(GOLANGCI_LINT) run --timeout=10m

fmt:
	$(GOLANGCI_LINT) fmt

.PHONY: all build install check fuzz lint fmt

screenshots screenshots-check:
	@set -eu; tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	CGO_ENABLED=0 $(GO) build -mod=readonly -trimpath -o "$$tmp/tk" ./cmd/tk; \
	(cd scripts/gallery && $(GO) test -mod=readonly -count=1 -timeout=60s -tk "$$tmp/tk" $(if $(filter screenshots,$@),-update))

.PHONY: screenshots screenshots-check

social-preview:
	cd scripts/gallery && $(GO) test -mod=readonly -run '^TestSocialPreview$$' -count=1 -social

.PHONY: social-preview

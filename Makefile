.DEFAULT_GOAL := build

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
BUILDTIME ?= $(shell date -u '+%Y-%m-%d %H:%M:%S')

UTILS_PKG := github.com/HyperbolicLabs/hb/pkg/utils

LDFLAGS := -s -w \
	-X '$(UTILS_PKG).Version=$(VERSION)' \
	-X '$(UTILS_PKG).Commit=$(COMMIT)' \
	-X '$(UTILS_PKG).BuildTime=$(BUILDTIME)'

.PHONY: help
help: ## Displays this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)

.PHONY: build
build: ## Builds the CLI at ./build/hb
	@mkdir -p ./build
	go build -ldflags "$(LDFLAGS)" -o ./build/hb .

.PHONY: install
install: ## Installs hb into Go's bin directory, so it is on your PATH
	go install -ldflags "$(LDFLAGS)" .

.PHONY: test
test: ## Runs all tests
	go test ./...

.PHONY: format
format: ## Formats Go imports
	golangci-lint fmt

.PHONY: format-check
format-check: ## Fails if any Go file needs formatting
	golangci-lint fmt --diff

.PHONY: tidy-check
tidy-check: ## Fails if go.mod or go.sum need tidying
	go mod tidy -diff

.PHONY: lint
lint: ## Runs golangci-lint
	golangci-lint run

.PHONY: check
check: format-check tidy-check lint test build ## Runs all checks

##@ Release

RELEASE_DIR := build
RELEASE_PLATFORMS := linux-amd64 linux-arm64 darwin-amd64 darwin-arm64
RELEASE_BUILDS := $(addprefix release-,$(RELEASE_PLATFORMS))
RELEASE_BINARIES := $(foreach platform,$(RELEASE_PLATFORMS),hb_$(subst -,_,$(platform)))
SHA256SUM := $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo shasum -a 256)

.PHONY: release
release: $(RELEASE_BUILDS) release-checksums release-installer ## Builds every release asset under ./build

# release-<os>-<arch> cross-builds one static binary, e.g. build/hb_linux_amd64.
.PHONY: $(RELEASE_BUILDS)
$(RELEASE_BUILDS): release-%:
	@mkdir -p $(RELEASE_DIR)
	CGO_ENABLED=0 GOOS=$(word 1,$(subst -, ,$*)) GOARCH=$(word 2,$(subst -, ,$*)) \
		go build -trimpath -ldflags "$(LDFLAGS)" -o $(RELEASE_DIR)/hb_$(subst -,_,$*) .

.PHONY: release-checksums
release-checksums: $(RELEASE_BUILDS) ## Writes SHA-256 sums of the binaries to ./build/checksums.txt
	cd $(RELEASE_DIR) && $(SHA256SUM) $(RELEASE_BINARIES) > checksums.txt

.PHONY: release-installer
release-installer: ## Copies install.sh into ./build
	@mkdir -p $(RELEASE_DIR)
	cp install.sh $(RELEASE_DIR)/install.sh

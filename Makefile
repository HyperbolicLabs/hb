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

.PHONY: lint
lint: ## Runs golangci-lint
	golangci-lint run

.PHONY: check
check: build test lint ## Runs all checks

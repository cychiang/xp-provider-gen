# Crossplane Provider Generator Makefile

# Build variables
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_DATE ?= $(shell date -u +'%Y-%m-%dT%H:%M:%SZ')

# Go build flags
LDFLAGS := -X github.com/cychiang/xp-provider-gen/pkg/version.Version=$(VERSION) \
           -X github.com/cychiang/xp-provider-gen/pkg/version.GitCommit=$(GIT_COMMIT) \
           -X github.com/cychiang/xp-provider-gen/pkg/version.BuildDate=$(BUILD_DATE)

# Build flags
BUILD_FLAGS := -ldflags "$(LDFLAGS)" -trimpath

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build $(BUILD_FLAGS)
GOCLEAN=$(GOCMD) clean
GOTEST=$(GOCMD) test
GOMOD=$(GOCMD) mod


# Build directories
BUILD_DIR=bin
COVERAGE_DIR=coverage

# Binary names
BINARY=xp-provider-gen

GOLANGCILINT_VERSION := $(shell sed -n 's/^golangci_lint_version: *"\([^"]*\)".*/\1/p' pkg/versions/dependencies.yaml)

.PHONY: help build clean test coverage fmt vet lint lint-fix lint-install gosec mod-tidy check reviewable e2e-native e2e-upjet check-go-version check-consistency site site-serve scaffold-numbers

help: ## Show this help message
	@echo "Available targets:"
	@echo ""
	@echo "Development:"
	@grep -E '^(build|clean):.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-15s %s\n", $$1, $$2}'
	@echo ""
	@echo "Testing:"
	@grep -E '^(test|coverage|e2e-native|e2e-upjet):.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-15s %s\n", $$1, $$2}'
	@echo ""
	@echo "Code Quality:"
	@grep -E '^(fmt|vet|lint|lint-fix|gosec|check|check-consistency|reviewable):.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-15s %s\n", $$1, $$2}'
	@echo ""
	@echo "Dependencies:"
	@grep -E '^(mod-tidy|check-go-version):.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-15s %s\n", $$1, $$2}'
	@echo ""
	@echo "Website:"
	@grep -E '^(site|site-serve|scaffold-numbers):.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-18s %s\n", $$1, $$2}'
	@echo ""
	@echo "Other:"
	@grep -E '^(help):.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-15s %s\n", $$1, $$2}'

build: ## Build the standalone Crossplane provider generator
	@echo "Building Crossplane provider generator..."
	@mkdir -p $(BUILD_DIR)
	$(GOBUILD) -o $(BUILD_DIR)/$(BINARY) ./cmd/xp-provider-gen

clean: ## Clean build artifacts and temporary files
	$(GOCLEAN)
	rm -rf $(BUILD_DIR) $(COVERAGE_DIR)

test: ## Run tests with race detection
	$(GOTEST) -v -race ./...

coverage: ## Generate test coverage report
	@mkdir -p $(COVERAGE_DIR)
	$(GOTEST) -coverprofile=$(COVERAGE_DIR)/coverage.out ./...
	$(GOCMD) tool cover -html=$(COVERAGE_DIR)/coverage.out -o $(COVERAGE_DIR)/coverage.html
	@echo "Coverage report generated: $(COVERAGE_DIR)/coverage.html"

E2E_ARGS ?=

e2e-native: build ## Run the native-flavor end-to-end stages (E2E_ARGS=--mode=fast skips the Docker ones, --from=latest scaffolds with the newest release, --report=<file> writes JSON)
	@$(GOCMD) build -o $(BUILD_DIR)/e2e ./test/e2e
	@exec $(BUILD_DIR)/e2e --flavor=native $(E2E_ARGS)

e2e-upjet: build ## Run the upjet-flavor end-to-end stages (network, Docker; E2E_ARGS=--mode=fast skips the Docker ones, --from=latest scaffolds with the newest release, --report=<file> writes JSON)
	@$(GOCMD) build -o $(BUILD_DIR)/e2e ./test/e2e
	@exec $(BUILD_DIR)/e2e --flavor=upjet $(E2E_ARGS)

fmt: ## Format Go code
	$(GOCMD) fmt ./...

vet: ## Run go vet
	$(GOCMD) vet ./...

# Ensure golangci-lint is installed. The v2 module path is required: .golangci.yml
# is a version: "2" config, which a v1 binary cannot parse.
lint-install: # Install golangci-lint if not present (internal)
	@test -n "$(GOLANGCILINT_VERSION)" || { echo "golangci_lint_version not read from pkg/versions/dependencies.yaml; it must be double-quoted" >&2; exit 1; }
	@if ! command -v golangci-lint >/dev/null 2>&1; then \
		echo "Installing golangci-lint v$(GOLANGCILINT_VERSION)..."; \
		go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v$(GOLANGCILINT_VERSION); \
	fi

lint: lint-install ## Run golangci-lint with configuration
	@echo "Running golangci-lint..."
	golangci-lint run --config .golangci.yml

gosec: ## Run gosec security scanner
	@echo "Running gosec security scanner..."
	gosec -fmt=text -out=gosec-report.txt -stdout -verbose=text -severity=medium -confidence=medium -exclude-dir=test/e2e/testdata ./...

mod-tidy: ## Run go mod tidy
	$(GOMOD) tidy

check-go-version: ## Verify pkg/versions/dependencies.yaml's go_version is new enough for every pinned dependency (network)
	$(GOCMD) run ./scripts/check-go-version

check-consistency: ## Assert the repo's naming and terminology conventions
	@./hack/check-consistency.sh

check: fmt vet lint gosec test ## Run all quality checks (format, vet, lint, security, test)
	@echo "All quality checks passed!"

reviewable: mod-tidy check check-consistency ## Run all checks to make code reviewable
	@echo "Code is ready for review!"

HUGO = cd site && PATH="$$PWD/node_modules/.bin:$$PATH" hugo

site/node_modules: site/package-lock.json
	cd site && npm ci --no-audit --no-fund
	@touch $@

site: site/node_modules ## Build the website into site/public and check its links (Node.js, Go)
	$(HUGO) --gc --minify --cleanDestinationDir --panicOnWarning
	python3 hack/check-site.py

site-serve: site/node_modules ## Preview the website at http://localhost:1313/xp-provider-gen/ (Node.js, Go)
	$(HUGO) server --baseURL http://localhost:1313/xp-provider-gen/

scaffold-numbers: build ## Count the files and lines of a new provider for docs/how-it-works.md and the website (network)
	python3 hack/scaffold-numbers.py $(BUILD_DIR)/$(BINARY)

lint-fix: lint-install ## Run golangci-lint with auto-fixing
	@echo "Running golangci-lint with auto-fix..."
	golangci-lint run --config .golangci.yml --fix


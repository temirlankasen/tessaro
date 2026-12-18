GO ?= go
CLAUDE ?= claude
CLAUDE_VERSION ?=
TEST_PACKAGES ?= ./...
TEST_FLAGS ?= -timeout=30m
GOLANGCI_LINT ?= $(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GOVULNCHECK ?= $(GO) run golang.org/x/vuln/cmd/govulncheck@v1.9.0
ACTIONLINT ?= $(GO) run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
GORELEASER ?= $(GO) run github.com/goreleaser/goreleaser/v2@v2.18.3

VERSION ?= dev
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || printf unknown)
BUILD_DATE ?= $(shell git log -1 --format=%cI 2>/dev/null || printf unknown)
VERSION_PACKAGE := github.com/temirlankasen/tessaro/internal/version
LDFLAGS := -s -w -X $(VERSION_PACKAGE).Version=$(VERSION) -X $(VERSION_PACKAGE).Commit=$(COMMIT) -X $(VERSION_PACKAGE).Date=$(BUILD_DATE)

.PHONY: build test vet lint vuln fmt fmt-check tidy tidy-check workflow-check release-check public-check ci runtime-contract-check runtime-module-check runtime-native-module-check runtime-native-report-check runtime-automation-check

build:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/tessaro ./cmd/tessaro

test:
	$(GO) test -race $(TEST_FLAGS) $(TEST_PACKAGES)

# Compile only. Network access also requires two explicit runtime opt-ins.
.PHONY: mail-probe
mail-probe:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) test -c -tags=nostrlive -o bin/mail-local.test ./internal/transport/nostrmail
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) test -c -tags=nostrlive -o bin/mail-linux.test ./internal/transport/nostrmail

.PHONY: direct-probe
direct-probe:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) test -c -tags=nostrlive -o bin/direct-local.test ./internal/daemon
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) test -c -tags=nostrlive -o bin/direct-linux.test ./internal/daemon

vet:
	$(GO) vet ./...

# Other sessions on the same machine lint too; wait for their lock instead of failing.
lint:
	$(GOLANGCI_LINT) run --allow-serial-runners

vuln:
	$(GOVULNCHECK) ./...

fmt:
	gofmt -w cmd internal

fmt-check:
	@files="$$(gofmt -l cmd internal)"; if [ -n "$$files" ]; then printf '%s\n' "$$files"; exit 1; fi

tidy:
	$(GO) mod tidy

tidy-check:
	$(GO) mod tidy -diff

workflow-check:
	$(ACTIONLINT)

release-check:
	python3 -I -B scripts/runtime_common.py
	$(GORELEASER) check

public-check:
	python3 -I -B scripts/release_version_test.py
	python3 -I -B scripts/install_test.py
	python3 -I -B scripts/release_test.py
	python3 -I -B scripts/publish_check_test.py
	python3 -I -B scripts/export_public_test.py
	sh scripts/publish-check.sh

runtime-contract-check: runtime-module-check
	$(GO) test -race ./internal/runtimepolicy ./internal/adapters/codex ./internal/claudeipc ./internal/mcp

runtime-module-check:
	node --test tests/claude/*.test.mjs

runtime-native-module-check:
	python3 -I -B scripts/native_module.py "$(CLAUDE)" "$(CLAUDE_VERSION)"

runtime-native-report-check:
	python3 -I -B scripts/native_module_test.py

runtime-automation-check:
	python3 -I -B scripts/runtime_automation_test.py
	python3 -I -B scripts/runtime_watch_test.py
	python3 -I -B scripts/runtime_promote_test.py
	python3 -I -B scripts/runtime_promotion_security_test.py
	python3 -I -B scripts/runtime_promote_pins_test.py
	python3 -I -B scripts/runtime_pins_test.py
	python3 -I -B scripts/runtime_release_cycle_test.py
	python3 -I -B scripts/runtime_evidence_test.py
	python3 -I -B scripts/runtime_install_test.py
	python3 -I -B scripts/runtime_npm_test.py
	python3 -I -B scripts/runtime_native_test.py
	python3 -I -B scripts/native_module_test.py
	python3 -I -B scripts/runtime_report_test.py
	python3 -I -B research/lab/qualify/test_qualification.py

ci: fmt-check tidy-check build vet test lint vuln workflow-check release-check public-check runtime-module-check runtime-automation-check

# Local, unsigned Desktop extension for the architecture of this Mac.
.PHONY: desktop-extension desktop-check desktop-launch-check
desktop-extension: build desktop-check
	@test "$$($(GO) env GOOS)" = darwin
	python3 -I -B scripts/desktop_bundle.py bin/tessaro bin/tessaro.mcpb
	$(MAKE) desktop-launch-check

desktop-check:
	python3 -I -B scripts/desktop_bundle_test.py

desktop-launch-check:
	python3 -I -B scripts/desktop_launch_test.py bin/tessaro.mcpb

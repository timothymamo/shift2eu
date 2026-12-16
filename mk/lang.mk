# The go pack's targets (docs/adr/0057-split-the-makefile-into-the-template-core-and-mk-files.md): fmt, lint,
# test, vuln and build, which make check runs, and check-extra's tidy-check. The tools are the VM's (agents-host's
# lima/packs/go.yaml): Go, golangci-lint and govulncheck. CI installs the same releases (.github/workflows/ci.yml
# and security.yml).
#
# No `#` comment, whole-line or mid-line, anywhere in a backslash-continued recipe command (the Makefile says why).

# The folder this file is in, mk/, so go.mod is found in the folder above it wherever make runs from: the last
# word of MAKEFILE_LIST while this file is read is this file, as the Makefile includes it by its own directory
# ($(MAKEFILE_DIR)mk/lang.mk, issue #918), so make -C <dir> -f <checkout>/Makefile reads the checkout's go.mod.
LANG_MK_DIR := $(dir $(abspath $(lastword $(MAKEFILE_LIST))))

# The Go toolchain every go command make runs builds with (issue #347, docs/adr/0035): go.mod's exact go line
# is the pin, and GOTOOLCHAIN=go<go line> makes the go command run exactly that release, the one on PATH when
# it is that release, never a newer local Go (a go line alone admits any newer one). When the local Go is not
# the pin, the go command fetches it once as the module golang.org/toolchain through GOPROXY into the module
# cache, so make can then touch the network. That fetch is verified against the checksum database
# (sum.golang.org) and is only as trustworthy as your GOSUMDB settings: GOSUMDB=off, or a GONOSUMDB or
# GOPRIVATE pattern matching golang.org, turns the check off. Normally nothing is fetched: the VM installs the
# pinned Go from its checksum-verified tarball, and CI and the release run with GOTOOLCHAIN=local, which never
# downloads. Exported, so it reaches every recipe, sub-make, the scripts under dev/ and the go commands
# ci/sitebuild runs, whose go env GOROOT then names the pinned toolchain, the one wasm_exec.js is copied from.
# It is read from go.mod in this one place, so a Renovate bump of the go line needs no change here. The one
# value of yours that is kept is local, as CI sets it (actions/setup-go exports it, after installing the go
# line's release): it runs the Go on PATH and never downloads one, and a Go other than the go line's then fails
# TestGoModPinsTheBuildingToolchain in make test rather than building with it. Any other value, from the
# environment or the command line (auto, path, another release, <name>+auto), is replaced, since every one of
# them can run a Go other than the pinned one. The value is read raw, so make expands nothing in it, and is
# cleared before the $(shell ...) that reads the go line, which make hands every exported variable. The go line
# is the second field of the first line that starts with the go directive, less a trailing carriage return (a
# go.mod with CRLF line endings would otherwise make GOTOOLCHAIN invalid); the path is single-quoted for the
# shell. Without a go.mod (a test's copy of the Makefile) nothing is pinned and GOTOOLCHAIN is exported empty,
# which the go command reads as unset.
ifeq ($(value GOTOOLCHAIN),local)
override GOTOOLCHAIN := local
else
override GOTOOLCHAIN :=
GO_LINE := $(shell awk '/^go[ \t]/ { sub(/\r$$/, "", $$2); print $$2; exit }' '$(LANG_MK_DIR)../go.mod' 2>/dev/null)
override GOTOOLCHAIN := $(if $(GO_LINE),go$(GO_LINE))
endif
export GOTOOLCHAIN

# No go env file for any go command make runs (issue #977): GOENV=off, so the go command neither reads a go env
# file nor writes one (go env -w then fails). Every role runs go as the same user, so a go env file one role writes,
# or one a role points GOENV at, would change every other role's go command, hooks such as GOFLAGS=-toolexec=...
# and -exec included. The VM's agents-host template already points GOENV at an empty, root-owned file; off holds
# the same where that file is absent (CI, a laptop). It is an override, so no value of the caller's, from the
# environment or the command line, reaches a recipe, and exported, so it reaches every recipe, sub-make, the
# scripts under dev/ and the go commands ci/sitebuild runs. Nothing make runs needs a go env file: what it sets for
# the go command, it sets in the environment (GOTOOLCHAIN above, make lint's GOFLAGS). The cost for a caller: a
# setting a developer keeps in a go env file (GOPROXY, GOPRIVATE, GOFLAGS, GOMODCACHE) no longer reaches make's go
# commands; put it in the environment instead.
override GOENV := off
export GOENV

BINARY  := shift2eu
PKG     := github.com/timothymamo/shift2eu
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X $(PKG)/internal/version.version=$(VERSION) \
	-X $(PKG)/internal/version.commit=$(COMMIT) \
	-X $(PKG)/internal/version.date=$(DATE)

# The GOOS/GOARCH pairs the release builds, all with CGO_ENABLED=0; make lint lints each of them. Must match the
# goos and goarch lists in .goreleaser.yaml: test/architecture checks this by running make lint with a fake
# golangci-lint.
RELEASE_TARGETS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
# The GOOS/GOARCH pairs make lint lints with CGO_ENABLED=0 beside the release targets, though no release build
# lists them: js/wasm, the site's WebAssembly module (PRD #297), whose js && wasm files no other run
# type-checks. test/architecture requires it in make lint and in CI's lint matrix.
LINT_EXTRA_TARGETS := js/wasm

# The container CLI make image runs: docker where it is installed, otherwise nerdctl, the VM's rootless runtime
# (docs/adr/0017-run-a-rootless-container-runtime-in-the-lima-vm.md).
DOCKER  ?= $(if $(shell command -v docker 2>/dev/null),docker,nerdctl)
# The container image make image builds (docs/adr/0013-ship-shift2eu-as-a-distroless-container-image.md).
IMAGE   ?= shift2eu

##@ Language (go pack)

.PHONY: build
build: ## Build the binary into ./bin/shift2eu
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/$(BINARY)

.PHONY: fmt
fmt: ## Format the code (gofumpt and goimports, through golangci-lint)
	golangci-lint fmt

# make lint runs golangci-lint natively first, for the host's GOOS/GOARCH with cgo at the host's default (the
# build make test's -race compiles; it warns when the host's cgo is off, and make test, so make check, refuses
# such a host), then once per release target with cgo off and once for each of LINT_EXTRA_TARGETS (js/wasm, the
# site's module) with cgo off, and last runs the source rules in test/lint natively, with
# SHIFT2EU_LINT_PROBES=require so the forbidigo probes must run. shellcheck and actionlint, which do not depend on
# the target, are make lint-core's. Each golangci-lint run waits for golangci-lint's lock (--allow-serial-runners)
# instead of failing while another worktree lints, and sees the same build settings: GOFLAGS=-mod=readonly (so a -tags
# of yours cannot take files out of lint), GOAMD64=v1 and GOARM64=v8.0 (the levels the release builds at), GOWORK=off
# (a go.work in a parent directory would switch the run into workspace mode), and no GOEXPERIMENT; no go env file
# adds to them, as GOENV=off above reads none (issue #977). Each run gets a cache directory of its own, as a cache entry
# of one target can hide another target's issues: native-<goos>-<goarch>-cgo<0|1> for the native run, named after
# what it lints so one cache root can serve two hosts (e.g. a macOS host and the Lima VM), and <goos>-<goarch>
# for a release target. The root is $XDG_CACHE_HOME/shift2eu/golangci-lint, else ~/.cache/shift2eu/golangci-lint,
# outside the repository so worktrees share it; GOLANGCI_LINT_CACHE overrides it. To clear the caches, rm -rf the
# root. It attempts every run and fails at the end if any of them failed.
.PHONY: lint
lint: ## golangci-lint natively and for every release target (.golangci.yml, with the depguard rules), then test/lint
	@cache="$${GOLANGCI_LINT_CACHE:-$${XDG_CACHE_HOME:-$${HOME:?set HOME or GOLANGCI_LINT_CACHE}/.cache}/shift2eu/golangci-lint}"; \
	export GOFLAGS=-mod=readonly GOAMD64=v1 GOARM64=v8.0 GOWORK=off; \
	unset GOEXPERIMENT; \
	failed=""; \
	( unset GOOS GOARCH CGO_ENABLED; \
		GOOS="$$(go env GOHOSTOS)" && GOARCH="$$(go env GOHOSTARCH)" && export GOOS GOARCH && \
		cgo="$$(go env CGO_ENABLED)" && \
		echo "lint: native GOOS=$$GOOS GOARCH=$$GOARCH CGO_ENABLED=$$cgo" && \
		{ [ "$$cgo" != 0 ] || echo "lint: warning: cgo is off on this host, so its cgo build is not linted" >&2; } && \
		GOLANGCI_LINT_CACHE="$$cache/native-$$GOOS-$$GOARCH-cgo$$cgo" golangci-lint run --allow-serial-runners \
	) || failed="$$failed native"; \
	for target in $(RELEASE_TARGETS) $(LINT_EXTRA_TARGETS); do \
		goos="$${target%/*}"; goarch="$${target#*/}"; \
		echo "lint: GOOS=$$goos GOARCH=$$goarch CGO_ENABLED=0"; \
		GOOS="$$goos" GOARCH="$$goarch" CGO_ENABLED=0 GOLANGCI_LINT_CACHE="$$cache/$$goos-$$goarch" \
			golangci-lint run --allow-serial-runners || failed="$$failed $$target"; \
	done; \
	( unset GOOS GOARCH CGO_ENABLED; SHIFT2EU_LINT_PROBES=require go test -count=1 -timeout 20m ./test/lint/ ) || failed="$$failed test/lint"; \
	if [ -n "$$failed" ]; then echo "lint: failed for:$$failed" >&2; exit 1; fi

##@ Testing

# The two architecture packages (issue #1010, docs/adr/0059): test packages that start no goroutine on shared
# state, where the race detector cost most of the run. make test-arch runs them without the race detector and
# without coverage; make test runs every other package with the race detector, and make cover runs those same
# packages with coverage and without the race detector (issue #1030). make check runs test-arch and test, CI
# runs all three as parallel jobs, so every package of ./... runs under one of the first two and none is dropped.
GO_TEST_ARCH_PACKAGES := ./test/architecture/ ./test/architecture/internal/check/
GO_TEST_ARCH := go test -count=1 -timeout 20m $(GO_TEST_ARCH_PACKAGES)
# A shell command that prints every package of ./... but those two, one import path a line, and fails when either
# go list fails (each runs on its own, as /bin/sh has no pipefail). It runs in the recipe, not in a $(shell ...)
# at parse time, so the go commands see GOTOOLCHAIN as this file exports it under every make, 3.81 included.
GO_TEST_UNIT_PACKAGES = all=$$(go list ./...) && arch=$$(go list $(GO_TEST_ARCH_PACKAGES)) && \
	printf '%s\n' "$$all" | grep -v -x -F -e "$$arch"
# The unit run's go command less its packages, echoed and run by make test, so the echo cannot drift from what
# runs. -timeout 20m, as make cover's line (issue #881).
GO_TEST_UNIT := go test -race -count=1 -timeout 20m
# go's output streams whole; when go fails, its failing packages' and tests' lines (subtests too) are repeated
# under a header at the end, since in a long run they scroll away (issue #253). A test that times out prints no
# --- FAIL: line, so the summary also repeats go's timeout panic line and the tests it names as running (the lines
# indented by exactly two tabs; its stack lines have one). go's exit status goes through a file because /bin/sh
# has no pipefail, and make test exits with it. The file is created empty before go runs, so a status that is not a
# number (the file stayed empty because the shell running go died) still reaches the summary and fails the run
# with 1: a lost status never passes and never loses the summary. Both files live in one temporary
# directory, removed on every exit; HUP, INT and TERM exit with 129, 130 and 143.
.PHONY: test
test: ## Unit and contract tests with the race detector, every package but make test-arch's (no network, no credentials)
	@echo '$(GO_TEST_UNIT) <every package of ./... but $(GO_TEST_ARCH_PACKAGES)>'
	@dir=$$(mktemp -d) && trap 'rm -rf "$$dir"' EXIT && \
	trap 'exit 129' HUP && trap 'exit 130' INT && trap 'exit 143' TERM && \
	pkgs=$$($(GO_TEST_UNIT_PACKAGES)) && \
	out="$$dir/out" && status="$$dir/status" && tab=$$(printf '\t') && : > "$$status" && \
	{ $(GO_TEST_UNIT) $$pkgs; echo $$? > "$$status"; } | tee "$$out" && \
	code=$$(cat "$$status") && \
	if [ "$$code" != 0 ]; then \
		case "$$code" in ''|*[!0-9]*) code=1 ;; esac; \
		echo 'make test: failing packages and tests:'; \
		grep -e '^[[:space:]]*--- FAIL: ' -e "^FAIL$$tab" -e '^panic: test timed out' -e "^$$tab$$tab[^ $$tab]" "$$out"; \
		exit "$$code"; \
	fi

.PHONY: test-e2e
test-e2e: ## Build and run the binary end to end against testdata fixtures (//go:build e2e, under test/e2e)
	@if [ ! -d test/e2e ]; then echo "test-e2e: no e2e tests yet (test/e2e)"; exit 0; fi; \
	echo "go test -count=1 -tags=e2e ./test/e2e/..."; \
	go test -count=1 -tags=e2e ./test/e2e/...

# The architecture packages without the race detector and coverage (issue #1010); CI's test-arch job runs it.
.PHONY: test-arch
test-arch: ## The two architecture packages' tests, without the race detector and coverage (make test runs the rest)
	$(GO_TEST_ARCH)

# CI's test-cover job runs make cover: make test's packages, with coverage and without the race detector, which
# make test (CI's test-race job) runs. -race with -covermode=atomic took pdfreport's tests from about 2 s to 39 s
# (issue #1030), so coverage runs alone with -covermode=set. -timeout 20m: CI's Test job hit go's default 10m
# test-binary timeout in test/architecture/internal/check (CI run 47516121302, issue #881).
.PHONY: cover
cover: ## Unit tests without the race detector and a coverage report in coverage.out, every package but make test-arch's
	@echo 'go test -count=1 -timeout 20m -covermode=set -coverprofile=coverage.out <every package of ./... but $(GO_TEST_ARCH_PACKAGES)>'
	@pkgs=$$($(GO_TEST_UNIT_PACKAGES)) && \
	go test -count=1 -timeout 20m -covermode=set -coverprofile=coverage.out $$pkgs
	go tool cover -func=coverage.out | tail -n 1

.PHONY: vuln
vuln: ## Scan the code and its dependencies for known vulnerabilities (govulncheck)
	govulncheck ./...

.PHONY: tidy
tidy: ## Tidy go.mod and go.sum
	go mod tidy

# go.mod and go.sum must be tidy: -diff prints what go mod tidy would change and writes nothing.
.PHONY: tidy-check
tidy-check: ## Fail when go.mod or go.sum is not tidy (part of make check)
	go mod tidy -diff

check-extra: tidy-check

# The container image of the release (Dockerfile), built locally from git as make build stamps the binary; the
# tags are local and nothing is pushed. PLATFORMS=linux/amd64,linux/arm64 builds both; empty builds the host's own.
PLATFORMS ?=
.PHONY: image
image: ## Build the local container image shift2eu:<version>, shift2eu:dev and shift2eu:latest from git, as make build (docker or nerdctl; PLATFORMS=linux/amd64,linux/arm64 for both; nothing is pushed)
	@[ -f Dockerfile ] || { echo "image: no Dockerfile: the project has no container image" >&2; exit 1; }
	$(DOCKER) build \
		$(if $(PLATFORMS),--platform "$(PLATFORMS)") \
		--build-arg VERSION="$(VERSION)" \
		--build-arg COMMIT="$(COMMIT)" \
		--build-arg DATE="$(DATE)" \
		--tag "$(IMAGE):$(VERSION)" \
		--tag "$(IMAGE):dev" \
		--tag "$(IMAGE):latest" \
		.

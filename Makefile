# This Makefile's own directory, with a trailing slash (issue #347): the last word of MAKEFILE_LIST before any
# include is this file, however make found it (make, make -C <dir>, make -f <dir>/Makefile from elsewhere, or
# with MAKEFILES set). Keep it the first line, ahead of any include. It is make code, no $(shell ...), so it
# may come before the block below. Make splits words on spaces, so a path with a space in it yields a wrong
# directory: its go.mod is then not found and GO_LINE below is empty, as without a go.mod.
MAKEFILE_DIR := $(dir $(abspath $(lastword $(MAKEFILE_LIST))))

# No `#` comment, whole-line or mid-line, anywhere in a backslash-continued recipe command: GNU Make 3.81 (macOS
# /usr/bin/make) then comments out the rest of the command and the recipe ends silently with exit 0. Put comments
# above the target (TestMakefileHasNoCommentInsideAContinuedRecipe, issue #437).

# The VM and its host targets (vm-*, deck*, agents-token*, ...) live in agents-host, the repository the VM is
# built from, since issue #916: this Makefile holds only the agents' targets, which run in the workspace.
#
# The variables below are read raw ($(value ...), so make expands nothing in them) and exported, so the recipes
# read them from the environment as "$$NAME" and no shell ever parses the value. Keep this block first: make
# hands exported variables, command-line ones included, to every $(shell ...), expanding them, so a $(shell ...)
# evaluated before these lines would run a value's $(...) as make code.

# The release tag make site builds the site's pages for (PRD #297), empty for an untagged build. Read raw and
# exported, for the reason above: the recipe reads it as
# "$$SITE_VERSION", so neither make nor a shell parses the value, and the builder refuses any value that is no
# vX.Y.Z tag.
SITE_VERSION ?=
override SITE_VERSION := $(value SITE_VERSION)
export SITE_VERSION

# The commit and date make site stamps the module with when SITE_VERSION is set (PRD #584 milestone 2,
# docs/adr/0035): the first 12 lowercase hexadecimal digits of the release commit's hash and its date in UTC,
# RFC 3339, the values .goreleaser.yaml stamps the release's binaries with. Read raw and exported like
# SITE_VERSION, for the same reason; the builder refuses a stamp that is partial or in any other form. They are
# not the COMMIT and DATE below, which make build stamps a development binary with.
SITE_COMMIT ?=
override SITE_COMMIT := $(value SITE_COMMIT)
export SITE_COMMIT
SITE_DATE ?=
override SITE_DATE := $(value SITE_DATE)
export SITE_DATE

# The unpacked bundle make test-browser smoke-tests instead of building one (PRD #297 milestone 3), empty by
# default. Read raw and exported like SITE_VERSION, and for the same reason in this first block: a value given
# on make's command line is otherwise a recursive variable make expands, so a $(shell ...) in it would run.
# The test-browser guard below refuses a value holding $ before the recipe's shell sees it.
TEST_BROWSER_BUNDLE ?=
override TEST_BROWSER_BUNDLE := $(value TEST_BROWSER_BUNDLE)
export TEST_BROWSER_BUNDLE

# The released CLI make test-browser compares a tagged bundle's module with (PRD #584 milestone 2), empty by
# default. Read raw and exported like TEST_BROWSER_BUNDLE, for the same reason.
TEST_BROWSER_CLI ?=
override TEST_BROWSER_CLI := $(value TEST_BROWSER_CLI)
export TEST_BROWSER_CLI

# The Go toolchain every go command make runs builds with (issue #347, docs/adr/0035): go.mod's exact go line
# is the pin, and GOTOOLCHAIN=go<go line> makes the go command run exactly that release, the one on PATH when
# it is that release, never a newer local Go (a go line alone admits any newer one). When the local Go is not
# the pin, the go command fetches it once as the module golang.org/toolchain through GOPROXY into the module
# cache, so make can then touch the network. That fetch is verified against the checksum database
# (sum.golang.org) and is only as trustworthy as your GOSUMDB settings: GOSUMDB=off, or a GONOSUMDB or
# GOPRIVATE pattern matching golang.org, turns the check off. Normally nothing is fetched: the VM installs the
# pinned Go from its checksum-verified tarball, and CI and the release run with
# GOTOOLCHAIN=local, which never downloads. Exported, so it reaches every recipe, sub-make, go -C tools, the scripts under dev/
# and the go commands ci/sitebuild runs, whose go env GOROOT then names the pinned toolchain, the one
# wasm_exec.js is copied from. It is read from go.mod in this one place, so a Renovate bump of the go line
# needs no change here. The one value of yours that is kept is local, as CI sets it (actions/setup-go exports
# it, after installing the go line's release): it runs the Go on PATH and never downloads one, and a Go other
# than the go line's then fails TestGoModPinsTheBuildingToolchain in make test rather than building with it.
# Any other value, from the environment or the command line (auto, path, another release, <name>+auto), is
# replaced, since every one of them can run a Go other than the pinned one. The value is read raw, so make
# expands nothing in it, and fixed in this first block, before any $(shell ...) is handed it; the go line is
# set below, once $(shell ...) may run. Without a go.mod (a test's copy of the Makefile) nothing is pinned
# and GOTOOLCHAIN is exported empty, which the go command reads as unset.
ifeq ($(value GOTOOLCHAIN),local)
override GOTOOLCHAIN := local
else
override GOTOOLCHAIN :=
endif
export GOTOOLCHAIN

BINARY  := shift2eu
# go.mod's go line, the version GOTOOLCHAIN above pins: the second field of the first line that starts with
# the go directive, as the go command writes it, less a trailing carriage return (a go.mod with CRLF line
# endings would otherwise make GOTOOLCHAIN invalid and fail every go command). It is the go.mod beside this
# Makefile (MAKEFILE_DIR, at the top), not one in make's working directory, so make -f <root>/Makefile run
# from elsewhere pins the same release; the path is single-quoted for the shell.
GO_LINE := $(shell awk '/^go[ \t]/ { sub(/\r$$/, "", $$2); print $$2; exit }' '$(MAKEFILE_DIR)go.mod' 2>/dev/null)
ifneq ($(GOTOOLCHAIN),local)
override GOTOOLCHAIN := $(if $(GO_LINE),go$(GO_LINE))
endif
PKG     := github.com/timothymamo/shift2eu
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X $(PKG)/internal/version.version=$(VERSION) \
	-X $(PKG)/internal/version.commit=$(COMMIT) \
	-X $(PKG)/internal/version.date=$(DATE)
# The container image make image builds (docs/adr/0013-ship-shift2eu-as-a-distroless-container-image.md).
IMAGE   ?= shift2eu
# The container CLI make image runs: docker where it is installed, otherwise nerdctl, the rootless runtime
# of the Lima VM (docs/adr/0017-run-a-rootless-container-runtime-in-the-lima-vm.md).
DOCKER  ?= $(if $(shell command -v docker 2>/dev/null),docker,nerdctl)
# The bash make test-bash32 runs the inventory scripts' e2e rows under (issue #848): the official bash image of
# 3.2.57, the release macOS ships as /bin/bash, pinned by tag and digest. Renovate updates the digest through the
# comment above it, and its packageRule for bash keeps the tag on 3.2: a newer bash tests nothing macOS runs.
# renovate: datasource=docker depName=bash
BASH32_IMAGE := bash:3.2.57@sha256:2556c2da19c32c1614d318645c73a7bf64d38be21cf69e98e3ca51f053983719
# The headless Chromium make test-browser runs the site's smoke test in (PRD #297 milestone 2, docs/adr/0036),
# pinned by tag and digest; Renovate updates both through the comment above it. CI's browser job runs make
# test-browser too, so this is the one copy of the pin.
# renovate: datasource=docker depName=chromedp/headless-shell
HEADLESS_SHELL := chromedp/headless-shell:161.0.8198.0@sha256:c63c2657b82b26c70d617ba2fa164a40e4105b63addf67a4e01d99ed845cea55
# The platforms make image builds, comma separated (linux/amd64,linux/arm64). Empty builds the host's own.
PLATFORMS ?=

# The GOOS/GOARCH pairs the release builds, all with CGO_ENABLED=0. Must match the goos and goarch lists in
# .goreleaser.yaml: test/architecture checks this by running make lint with a fake golangci-lint.
RELEASE_TARGETS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
# The GOOS/GOARCH pairs make lint lints with CGO_ENABLED=0 beside the release targets, though no release build
# lists them: js/wasm, the site's WebAssembly module (PRD #297), whose js && wasm files no other run
# type-checks. test/architecture requires it in make lint and in CI's lint matrix.
LINT_EXTRA_TARGETS := js/wasm

.DEFAULT_GOAL := help

##@ Development

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^##@/ {printf "\n%s\n", substr($$0, 5)} /^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: build
build: ## Build the shift2eu binary into ./bin
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/$(BINARY)

# The site's bundle (PRD #297): make site writes it into bin/site and its archive beside it,
# bin/shift2eu-site_<version>.tar.gz, both git-ignored under /bin/. SITE_VERSION (read raw and exported in the
# first block) is a release tag, vX.Y.Z, which the pages show and their links name, and which the builder
# refuses in any other form; empty, the pages show internal/version's development value and link to main, as an
# untagged build must, and the archive is named for dev. SITE_COMMIT and SITE_DATE (first block) are passed as
# -commit and -date whenever each is set, and with SITE_VERSION the module is stamped with all three, as the
# release's binaries are (PRD #584 milestone 2); the builder refuses a stamp that is not whole, so a commit or
# date without the version fails rather than building a development bundle. bin/site is removed first: the
# builder refuses a directory that holds anything, so no stray file is ever bundled.
.PHONY: site
site: ## Build the site's bundle into bin/site and its archive into bin/shift2eu-site_<version>.tar.gz (SITE_VERSION=vX.Y.Z SITE_COMMIT=<12 hex> SITE_DATE=<RFC 3339 UTC> for a release's)
	rm -rf bin/site
	go run ./ci/sitebuild -out bin/site -archive "bin/shift2eu-site_$${SITE_VERSION:-dev}.tar.gz" $${SITE_VERSION:+-version "$$SITE_VERSION"} $${SITE_COMMIT:+-commit "$$SITE_COMMIT"} $${SITE_DATE:+-date "$$SITE_DATE"}

# The site's two programs (PRD #297 milestone 3): the deploy program and the live check that release.yml's
# site-deploy and site-check jobs run, built here as its site-programs job builds them, static (cgo off) and
# without build paths. The static build's environment lives in this recipe, never in a workflow line, which
# check.ReleaseWorkflow refuses to name a variable of the go command or of cgo.
.PHONY: site-programs
site-programs: ## Build ci/sitedeploy and ci/sitecheck into bin/ as the release does (static, -trimpath)
	CGO_ENABLED=0 go build -trimpath -o bin/sitedeploy ./ci/sitedeploy
	CGO_ENABLED=0 go build -trimpath -o bin/sitecheck ./ci/sitecheck

# The per-source inventory scripts (PRD #828, ADR 0056): ci/inventoryscripts generates
# docs/guide/inventory/shift2eu-inventory-<source>.sh from the bash blocks of docs/guide/inventory.md and the
# source's jq program, embedded. The scripts are committed; a test fails when one is not what this writes.
.PHONY: inventory-scripts
inventory-scripts: ## Regenerate docs/guide/inventory/shift2eu-inventory-<source>.sh from the inventory guide (PRD #828)
	go run ./ci/inventoryscripts

.PHONY: image
image: ## Build the local container image shift2eu:<version>, shift2eu:dev and shift2eu:latest from git, as make build (docker or nerdctl; PLATFORMS=linux/amd64,linux/arm64 for both; tags are local, nothing is pushed)
	$(DOCKER) build \
		$(if $(PLATFORMS),--platform "$(PLATFORMS)") \
		--build-arg VERSION="$(VERSION)" \
		--build-arg COMMIT="$(COMMIT)" \
		--build-arg DATE="$(DATE)" \
		--tag "$(IMAGE):$(VERSION)" \
		--tag "$(IMAGE):dev" \
		--tag "$(IMAGE):latest" \
		.

.PHONY: fmt
fmt: ## Format code (gofumpt + goimports via golangci-lint)
	golangci-lint fmt

# make lint runs golangci-lint natively first, for the host's GOOS/GOARCH with cgo at the host's default (the
# build make test's -race compiles; it warns when the host's cgo is off, and make test, so make check,
# refuses such a host), then once per release target with cgo off and once for each of LINT_EXTRA_TARGETS
# (js/wasm, the site's module) with cgo off, and last runs the source rules in
# test/lint natively, with SHIFT2EU_LINT_PROBES=require so the forbidigo probes must run. Between the two, once
# as they do not depend on the target, dev/shellcheck.sh runs shellcheck --norc on every shell script git tracks
# and dev/actionlint.sh runs actionlint, pinned in tools/go.mod, on .github/workflows, handing it the path of
# the shellcheck on PATH for their run: scripts (issue #164,
# docs/adr/0022-lint-shell-scripts-and-workflows-with-shellcheck-and-actionlint.md). Both fail when no
# shellcheck is installed; the go command builds actionlint for the host. It attempts every run and fails at
# the end if any of them failed. Each golangci-lint run waits for
# golangci-lint's lock (--allow-serial-runners) instead of failing while another worktree lints, and sees
# the same build settings: GOFLAGS=-mod=readonly (a non-empty GOFLAGS also overrides the go env file's, so
# a -tags of yours cannot take files out of lint), GOAMD64=v1 and GOARM64=v8.0 (the levels the release
# builds at), GOWORK=off (a go.work in a parent directory would switch the run into workspace mode), and
# no GOEXPERIMENT. A `go env -w GOEXPERIMENT` value still applies, as an empty variable
# cannot clear it; CI has none.
# Each run gets a cache directory of its own, as a cache entry of one target can hide another target's
# issues: native-<goos>-<goarch>-cgo<0|1> for the native run, named after what it lints so one cache root
# can serve two hosts (e.g. a macOS host and the Lima VM), and <goos>-<goarch> for a release target. The
# root is $XDG_CACHE_HOME/shift2eu/golangci-lint, else ~/.cache/shift2eu/golangci-lint, outside the repository
# so worktrees share it; GOLANGCI_LINT_CACHE overrides it. To clear the caches, rm -rf the root.
.PHONY: lint
lint: ## Lint natively and for every release target, incl. the architecture (depguard) rules, test/lint, shellcheck and actionlint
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
	dev/shellcheck.sh || failed="$$failed shellcheck"; \
	( unset GOOS GOARCH CGO_ENABLED; dev/actionlint.sh ) || failed="$$failed actionlint"; \
	( unset GOOS GOARCH CGO_ENABLED; SHIFT2EU_LINT_PROBES=require go test -count=1 -timeout 20m ./test/lint/ ) || failed="$$failed test/lint"; \
	if [ -n "$$failed" ]; then echo "lint: failed for:$$failed" >&2; exit 1; fi

.PHONY: tidy
tidy: ## Tidy go.mod and go.sum, and the lint tools' tools/go.mod and tools/go.sum
	go mod tidy
	go -C tools mod tidy

##@ Testing

.PHONY: test
# The unit run's one go command, echoed and run by make test, so the echo cannot drift from what runs. -timeout
# 20m, as make cover's line (issue #881).
GO_TEST_UNIT := go test -race -count=1 -timeout 20m ./...
# go's output streams whole; when go fails, its failing packages' and tests' lines (subtests too) are repeated
# under a header at the end, since in a long run they scroll away (issue #253). A test that times out prints no
# --- FAIL: line, so the summary also repeats go's timeout panic line and the tests it names as running (the lines
# indented by exactly two tabs; its stack lines have one). go's exit status goes through a file because /bin/sh
# has no pipefail, and make test exits with it. The file is created empty before go runs, so a status that is not a
# number (the file stayed empty because the shell running go died) still reaches the summary and fails the run
# with 1: a lost status never passes and never loses the summary. Both files live in one temporary
# directory, removed on every exit; HUP, INT and TERM exit with 129, 130 and 143.
test: ## Unit + contract tests with the race detector (no network, no credentials)
	@echo '$(GO_TEST_UNIT)'
	@dir=$$(mktemp -d) && trap 'rm -rf "$$dir"' EXIT && \
	trap 'exit 129' HUP && trap 'exit 130' INT && trap 'exit 143' TERM && \
	out="$$dir/out" && status="$$dir/status" && tab=$$(printf '\t') && : > "$$status" && \
	{ $(GO_TEST_UNIT); echo $$? > "$$status"; } | tee "$$out" && \
	code=$$(cat "$$status") && \
	if [ "$$code" != 0 ]; then \
		case "$$code" in ''|*[!0-9]*) code=1 ;; esac; \
		echo 'make test: failing packages and tests:'; \
		grep -e '^[[:space:]]*--- FAIL: ' -e "^FAIL$$tab" -e '^panic: test timed out' -e "^$$tab$$tab[^ $$tab]" "$$out"; \
		exit "$$code"; \
	fi

.PHONY: test-integration
test-integration: ## Integration tests against real cloud APIs (read-only credentials required)
	go test -race -count=1 -tags=integration ./...

.PHONY: test-e2e
test-e2e: ## Build and run the binary end to end against testdata fixtures
	go test -count=1 -tags=e2e ./test/e2e/...

# The inventory scripts' fake-CLI e2e rows (TestInventoryScriptAWS, -GCP, -Azure) under bash 3.2.57, macOS
# /bin/bash's release, on Linux (issue #848): CI's bash 5 hides bash 3.2's differences. The pinned bash image
# ($(BASH32_IMAGE)) is only a source of the binary: one container, with no network, copies its bash, its musl
# loader and libncursesw into a fresh directory from mktemp -d, and a two-line wrapper named bash runs that bash
# through that loader. The wrapper's directory goes first on the go test's PATH, the way the maintainer's Mac run
# puts /bin first: the tests start bash from their own PATH and link it into each run's PATH, so the scripts and
# the fake CLIs run under bash 3.2, while every other tool (jq, xargs, mktemp, ...) is the host's own, as in make
# test-e2e, so a failing row differs from make test-e2e by the bash alone. The recipe refuses to test anything
# when the bash on that PATH is not 3.2.57. Linux only (the copied binaries are Linux ones); on a Mac run the
# rows with /bin first on PATH. The directory is removed on every exit, an interrupt, a termination and a
# hang-up included. Outside make test and make check; CI's Test job runs it after make test-e2e.
.PHONY: test-bash32
test-bash32: ## Run the inventory scripts' e2e rows under bash 3.2.57 (macOS /bin/bash's release), copied from the pinned bash image (docker or nerdctl; Linux)
	@[ "$$(uname -s)" = Linux ] || { \
		echo "test-bash32: Linux only: it runs the Linux bash of $(BASH32_IMAGE); on a Mac run the rows with /bin first on PATH" >&2; exit 1; }
	@command -v "$(DOCKER)" >/dev/null 2>&1 || { \
		echo "test-bash32: $(DOCKER) is not installed: it copies bash 3.2 out of $(BASH32_IMAGE)" >&2; exit 1; }
	@set -eu; \
	dir=; \
	trap 'if [ -n "$$dir" ]; then rm -rf "$$dir"; fi' EXIT; \
	trap 'exit 130' INT; trap 'exit 143' TERM; trap 'exit 129' HUP; \
	dir=$$(mktemp -d "$${TMPDIR:-/tmp}/shift2eu-test-bash32.XXXXXX"); \
	mkdir "$$dir/bin" "$$dir/lib"; \
	$(DOCKER) run --rm --network none -v "$$dir:/out" $(BASH32_IMAGE) \
		sh -c 'cp -L /usr/local/bin/bash /out/bash && cp -L /lib/ld-musl-*.so.1 /out/ld-musl.so.1 && cp -L /usr/lib/libncursesw.so.6 /out/lib/'; \
	printf '#!/bin/sh\nexec "%s/ld-musl.so.1" --library-path "%s/lib" --argv0 "%s/bash" "%s/bash" "$$@"\n' \
		"$$dir" "$$dir" "$$dir" "$$dir" > "$$dir/bin/bash"; \
	chmod 755 "$$dir/bin/bash"; \
	version=$$(PATH="$$dir/bin:$$PATH" bash -c 'printf %s "$$BASH_VERSION"'); \
	if [ "$$version" != '3.2.57(1)-release' ]; then \
		echo "test-bash32: the bash on the tests' PATH is \"$$version\", want 3.2.57(1)-release" >&2; exit 1; fi; \
	echo "test-bash32: bash $$version first on PATH"; \
	PATH="$$dir/bin:$$PATH" go test -count=1 -tags=e2e -run '^TestInventoryScript(AWS|GCP|Azure)$$' ./test/e2e/

# The site's headless-browser smoke test (PRD #297 milestone 2, docs/adr/0036). It does not run make site, and
# neither creates, reads nor removes bin/site, the bundle make site builds for the release and the deploy: the
# run serves a bundle of its own (issue #423), which ci/sitebuild builds straight into a fresh directory from
# mktemp -d, so two runs in one worktree never rebuild a bundle under each other's browser. The directory is
# removed on every exit, a hang-up (closing the pane), an interrupt and a termination included: each is
# trapped, since dash, the VM's /bin/sh, runs no EXIT trap when an untrapped signal kills it. The EXIT trap
# first ignores those signals: a second one arriving while it runs would run its trap's exit and abandon the
# rest of the cleanup, and one does arrive when the whole process group is signalled, since make forwards a
# SIGTERM it gets to the recipe's shell. Each signal's trap ignores the three signals too, as its first action,
# before its exit: a second signal landing between that exit and the EXIT trap would otherwise run its own trap
# and end the shell before any cleanup, leaving the container and the directory behind (issue #464). The EXIT
# trap then removes the directory, then the container, with a command that ignores those signals too, so a hung
# one needs SIGKILL. The recipe starts the pinned headless Chromium ($(HEADLESS_SHELL)) with the host network
# and its own entrypoint replaced, so DevTools listens on 127.0.0.1 only (the image's run.sh would open it on
# every interface through socat), on a port the kernel picks (--remote-debugging-port=0, issue #368), so no
# fixed port is open to guess and the DevTools ports and containers of two runs at once do not collide. It
# waits up to 60 seconds until Chromium logs the browser's DevTools address on 127.0.0.1, and on each poll
# checks with $(DOCKER) inspect that the container still runs: one inspect reports as not running (false)
# fails the run at once, naming its exit status and showing the tail of its log (issue #423). A failed inspect
# alone is no verdict, so the run keeps polling, but three failed in a row mean the container is gone, and the
# run fails, showing inspect's last error, instead of waiting out the 60 seconds. It reads the address back
# from the log line (port and browser id, so the test attaches to the browser this run started and no
# other: a correctness guarantee, not access control, since any local process that finds the port can
# read the id from /json/version on it), and runs test/browser against it. The container's name carries
# the recipe shell's PID, so parallel runs have their own; it is removed on every exit, failure and
# interrupt included. chromedp's pipe transport (--remote-debugging-pipe) would open no port at all, but
# it hands the browser fds 3 and 4 of a process it starts itself, and docker run and nerdctl run pass no
# such fds into a container (docs/adr/0036, amendment for issue #368). The EXIT trap bounds the container's
# removal (issue #449): it runs $(DOCKER) rm -f in the background and waits for it no longer than
# TEST_BROWSER_RM_DEADLINE seconds (1 to 99999, no leading zero; anything else is refused with status 2 before
# anything runs), so a container runtime that never answers cannot hold the run for good. The recipe reads the
# deadline as a shell variable from its environment, never pasted into its shell text by make: the default and a
# value from the environment arrive raw, and one given on make's command line is expanded by make first, as make
# does every command-line variable, and still reaches the recipe only as data the guard checks, so a value holding
# a quote is refused and never run. Beside the rm it starts a watchdog that sleeps out the deadline and then ends
# that rm with SIGKILL, since the rm ignores the signals the trap ignored. The watchdog sets its USR1 trap before
# its sleep starts, and a flag catches a USR1 that comes before the sleep's pid is known, so either way the sleep
# ends with it; once its sleep has run out it ignores USR1, so a late USR1 can neither turn its exit 3 into 0 nor
# make it kill its own reaped sleep. The trap waits on the rm, its own unreaped child, and then always sends the
# watchdog USR1, whatever the rm returned, so a healthy removal costs no extra second. A watchdog that fired
# exits 3, and only then does the trap print the one line naming the container and the command that removes it by
# hand. Every background process writes to /dev/null, so none holds make's output open, and the run's own exit
# status stays. Residual windows, one an instant wide for each of the three pids signalled: the rm, when it
# returns at the very instant the deadline passes, may be reaped by the trap's wait and its pid reused before the
# watchdog's SIGKILL lands; the sleep, when a USR1 lands in the instant between the sleep's exit (bash reaps it at
# once) and the watchdog's trap "" USR1, gets a SIGKILL on a reaped pid; the watchdog, when it exits (after its
# SIGKILL of the rm, or otherwise) in the instant before the trap's kill -s USR1, may already be reaped, as dash
# and bash reap an exited background child before any wait, and its pid reused, so that USR1 lands elsewhere.
# POSIX sh cannot close these windows; they are accepted as negligible (docs/adr/0036, issue #449). When DOCKER
# is a wrapper (sudo docker, a script), the kill ends only the wrapper, and a child of its own may outlive it.
#
# TEST_BROWSER_BUNDLE (PRD #297 milestone 3) names a bundle to smoke-test instead: release.yml's site-browser job
# sets it to the bundle its site job built, unpacked, so the release smoke-tests the very bundle it attests and
# publishes. Empty, the default, the run builds its own as above. Set, the run builds none: it serves that
# directory, resolved from the directory make runs in to an absolute path with every symbolic link resolved
# (cd and pwd -P), and still makes its temporary directory, for inspect's errors, which the EXIT trap removes
# alone: the given bundle is never removed, moved or written, an interrupted run included. It is read raw, in
# the Makefile's first block, from the environment and from make's command line alike, so make expands nothing
# in it, and it reaches the recipe's shell only through the environment. The value is decided on while make
# expands the recipe, before anything runs: a value that names no directory holding manifest.json (what
# ci/sitebuild writes), or that holds whitespace, a $ or a character make's wildcard reads (* ? [ \ ~), is
# refused with $(error), one line on standard error naming the raw value, and exit status 2.
#
# TEST_BROWSER_CLI (PRD #584 milestone 2) names the released shift2eu binary the test compares a tagged
# bundle's module with: a stamped module prints the release's version line, which this checkout's unstamped
# CLI cannot, so test/browser refuses a tagged bundle without it. Read raw in the first block, it is resolved,
# like the bundle, to an absolute path with its directory's symbolic links resolved (go test runs in the
# package's directory, so a relative path would not reach it), refused with exit status 2 unless it names an
# executable file, and handed to the test as SHIFT2EU_REFERENCE_CLI; empty, the test builds its own CLI.
TEST_BROWSER_RM_DEADLINE ?= 30
# test_browser_bundle_served is non-empty when TEST_BROWSER_BUNDLE is one word with no $ or wildcard character
# and names a directory holding manifest.json.
test_browser_bundle_served = $(and $(filter 1,$(words $(TEST_BROWSER_BUNDLE))),$(if $(findstring $$,$(TEST_BROWSER_BUNDLE))$(findstring *,$(TEST_BROWSER_BUNDLE))$(findstring ?,$(TEST_BROWSER_BUNDLE))$(findstring [,$(TEST_BROWSER_BUNDLE))$(findstring \,$(TEST_BROWSER_BUNDLE))$(findstring ~,$(TEST_BROWSER_BUNDLE)),,served),$(wildcard $(TEST_BROWSER_BUNDLE)/manifest.json))
.PHONY: test-browser
test-browser: export TEST_BROWSER_RM_DEADLINE := $(value TEST_BROWSER_RM_DEADLINE)
test-browser: ## Build the site's bundle into a directory of this run's own, or take TEST_BROWSER_BUNDLE=<dir> (an unpacked bundle, never built, written or removed), and run its headless-browser smoke test in a pinned Chromium container (docker or nerdctl)
	@$(if $(TEST_BROWSER_BUNDLE),$(if $(test_browser_bundle_served),,$(error test-browser: TEST_BROWSER_BUNDLE must name a directory holding manifest.json (an unpacked bundle of ci/sitebuild) with no whitespace, $$ or * ? [ \ ~ in it; not "$(TEST_BROWSER_BUNDLE)")))
	@set -eu; \
	case "$$TEST_BROWSER_RM_DEADLINE" in ''|0*|*[!0-9]*|??????*) \
		printf 'test-browser: TEST_BROWSER_RM_DEADLINE must be a whole number of seconds from 1 to 99999 with no leading zero, not "%s"\n' "$$TEST_BROWSER_RM_DEADLINE" >&2; \
		exit 2 ;; \
	esac; \
	devtools=; \
	name=shift2eu-test-browser-$$$$; \
	bundle_dir=; \
	trap 'trap "" HUP INT TERM; if [ -n "$$bundle_dir" ]; then rm -rf "$$bundle_dir" || true; fi; $(DOCKER) rm -f "$$name" >/dev/null 2>&1 & rm_pid=$$!; ( stop=; sleep_pid=; trap "stop=1; if [ -n \"\$$sleep_pid\" ]; then kill -s KILL \"\$$sleep_pid\" 2>/dev/null || true; exit 0; fi" USR1; sleep "$$TEST_BROWSER_RM_DEADLINE" & sleep_pid=$$!; if [ -n "$$stop" ]; then kill -s KILL "$$sleep_pid" 2>/dev/null || true; exit 0; fi; if wait "$$sleep_pid"; then trap "" USR1; if kill -s KILL "$$rm_pid" 2>/dev/null; then exit 3; fi; fi; exit 0 ) >/dev/null 2>&1 & watchdog_pid=$$!; wait "$$rm_pid" 2>/dev/null || true; kill -s USR1 "$$watchdog_pid" 2>/dev/null || true; watchdog_status=0; wait "$$watchdog_pid" 2>/dev/null || watchdog_status=$$?; if [ "$$watchdog_status" -eq 3 ]; then echo "test-browser: $(DOCKER) rm -f $$name did not return within $$TEST_BROWSER_RM_DEADLINE seconds; remove the container by hand with: $(DOCKER) rm -f $$name" >&2 || true; fi' EXIT; \
	trap 'trap "" HUP INT TERM; exit 129' HUP; \
	trap 'trap "" HUP INT TERM; exit 130' INT; \
	trap 'trap "" HUP INT TERM; exit 143' TERM; \
	bundle_dir=$$(mktemp -d "$${TMPDIR:-/tmp}/shift2eu-test-browser.XXXXXX"); \
	if [ -n "$$TEST_BROWSER_BUNDLE" ]; then \
		site=$$(CDPATH= cd -- "$$TEST_BROWSER_BUNDLE" && pwd -P); \
	else \
		site="$$bundle_dir/site"; \
		go run ./ci/sitebuild -out "$$site" -archive "$$bundle_dir/shift2eu-site.tar.gz" >/dev/null; \
	fi; \
	cli=; \
	if [ -n "$$TEST_BROWSER_CLI" ]; then \
		if [ ! -f "$$TEST_BROWSER_CLI" ] || [ ! -x "$$TEST_BROWSER_CLI" ]; then \
			printf 'test-browser: TEST_BROWSER_CLI must name an executable file (the released shift2eu binary), not "%s"\n' "$$TEST_BROWSER_CLI" >&2; \
			exit 2; \
		fi; \
		cli="$$(CDPATH= cd -- "$$(dirname -- "$$TEST_BROWSER_CLI")" && pwd -P)/$$(basename -- "$$TEST_BROWSER_CLI")"; \
	fi; \
	$(DOCKER) run -d --name "$$name" --network host --entrypoint /headless-shell/headless-shell \
		$(HEADLESS_SHELL) --no-sandbox --use-gl=angle --use-angle=swiftshader \
		--remote-debugging-address=127.0.0.1 --remote-debugging-port=0 >/dev/null; \
	tries=0; \
	missed=0; \
	until devtools=$$($(DOCKER) logs "$$name" 2>&1 | \
		sed -n 's|^DevTools listening on \(ws://127\.0\.0\.1:[0-9][0-9]*/devtools/browser/[0-9a-f-][0-9a-f-]*\)$$|\1|p' | \
		head -n 1); [ -n "$$devtools" ]; do \
		if running=$$($(DOCKER) inspect -f '{{.State.Running}}' "$$name" 2>"$$bundle_dir/inspect.err"); then \
			missed=0; \
		else \
			running=; \
			missed=$$((missed + 1)); \
		fi; \
		if [ -z "$$running" ] && [ "$$missed" -ge 3 ]; then \
			echo "test-browser: $(DOCKER) inspect could not read the state of the Chromium container $$name 3 times in a row, so it is gone; inspect's last error:" >&2; \
			cat "$$bundle_dir/inspect.err" >&2 || true; \
			exit 1; \
		fi; \
		if [ "$$running" = false ]; then \
			status=$$($(DOCKER) inspect -f '{{.State.ExitCode}}' "$$name" 2>/dev/null || true); \
			echo "test-browser: the Chromium container $$name exited with status $${status:-unknown} before it logged a DevTools address; the tail of its log:" >&2; \
			$(DOCKER) logs --tail 20 "$$name" >&2 || true; \
			exit 1; \
		fi; \
		tries=$$((tries + 1)); \
		if [ "$$tries" -ge 60 ]; then \
			echo "test-browser: Chromium logged no DevTools address on 127.0.0.1 within 60 seconds" >&2; \
			$(DOCKER) logs "$$name" >&2 || true; \
			exit 1; \
		fi; \
		sleep 1; \
	done; \
	SHIFT2EU_DEVTOOLS_URL="$$devtools" SHIFT2EU_SITE_BUNDLE="$$site" SHIFT2EU_REFERENCE_CLI="$$cli" \
		go test -count=1 -timeout 20m -tags browser ./test/browser/

# The site front's behaviour test (PRD #297 milestone 4, docs/adr/0045): test/sitefront, behind the sitefront
# tag, runs the Caddy image infra/site/container.tf pins, with that file's command, arguments and the
# Caddyfile's bytes, against a local HTTPS upstream it starts, and drives docs/adr/0045's list. The test starts
# and removes the container itself; the recipe only names the runtime, DOCKER (docker or nerdctl), through
# SHIFT2EU_SITEFRONT_RUNTIME. The first run pulls the pinned image from Docker Hub. The container is on the
# host's network on the fixed port 8080, so one run at a time on a machine. Like test-browser, it is outside
# make test and make check.
.PHONY: test-sitefront
test-sitefront: ## Run the site front's behaviour test in the pinned Caddy image (docker or nerdctl; port 8080 on the host network, one run at a time; outside make test and make check)
	@command -v "$(DOCKER)" >/dev/null 2>&1 || { \
		echo "test-sitefront: $(DOCKER) is not installed: the test starts the front's container itself" >&2; exit 1; }
	SHIFT2EU_SITEFRONT_RUNTIME="$(DOCKER)" \
		go test -count=1 -timeout 20m -tags sitefront ./test/sitefront/

.PHONY: cover
# CI's Test job runs make cover. -timeout 20m: that job hit go's default 10m test-binary timeout in
# test/architecture/internal/check (CI run 47516121302, issue #881).
cover: ## Unit tests with a coverage report in coverage.out
	go test -race -count=1 -timeout 20m -covermode=atomic -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

.PHONY: vuln
# The second scan covers actionlint, the lint tool tools/go.mod pins: a module of its own, so ./... never
# reaches it (ADR 0022).
vuln: ## Scan code and dependencies, and the lint tools, for known vulnerabilities
	govulncheck ./...
	govulncheck -C tools github.com/rhysd/actionlint/cmd/actionlint

# The offline checks of infra/'s OpenTofu configuration (issue #422): dev/infra-check.sh runs the pinned,
# checksum-verified OpenTofu (dev/tofu.sh, infra/tofu.yaml) with no credential and no call to Scaleway.
.PHONY: infra-check
infra-check: ## Check infra/'s OpenTofu configuration offline: static rules, fmt, init -backend=false, validate, test
	dev/infra-check.sh

.PHONY: check
check: lint test vuln infra-check ## Everything CI gates on; run before every commit

##@ Workflow

.PHONY: worktree
worktree: ## Create or resume the worktree for a PR: make worktree BRANCH=feat/12-short-name
	@dev/worktree.sh "$(BRANCH)"

.PHONY: git-hooks
git-hooks: ## Enable .githooks, which refuse commits and pushes to main
	git config core.hooksPath .githooks

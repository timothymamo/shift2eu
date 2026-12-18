# shift2eu's product targets (docs/adr/0057-split-the-makefile-into-the-template-core-and-mk-files.md): the
# site's bundle and programs, the inventory scripts, the integration, bash 3.2, headless-browser and site front
# tests, and the offline check of infra/, which make check runs as a prerequisite of check-extra. The Makefile
# includes this file first, ahead of mk/lang.mk.
#
# No `#` comment, whole-line or mid-line, anywhere in a backslash-continued recipe command (the Makefile says why).
#
# The variables below are read raw ($(value ...), so make expands nothing in them) and exported, so the recipes
# read them from the environment as "$$NAME" and no shell ever parses the value. Keep this block first, and this
# file included ahead of every other: make hands exported variables, command-line ones included, to every
# $(shell ...), expanding them, so a $(shell ...) evaluated before these lines would run a value's $(...) as make
# code. Nothing in this file runs $(shell ...) while make reads it.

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
# not mk/lang.mk's COMMIT and DATE, which make build stamps a development binary with.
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

# The bash make test-bash32 runs the inventory scripts' e2e rows under (issue #848): the official bash image of
# 3.2.57, the release macOS ships as /bin/bash, pinned by tag and digest. Renovate updates the digest through the
# comment above it, and its packageRule for bash keeps the tag on 3.2: a newer bash tests nothing macOS runs.
# renovate: datasource=docker depName=bash
BASH32_IMAGE := bash:3.2.57@sha256:cf0cad9724a4ef6abc3a94e83bb3b7622770ed3063f4a4827339c0ab62d2b643
# The headless Chromium make test-browser runs the site's smoke test in (PRD #297 milestone 2, docs/adr/0036),
# pinned by tag and digest; Renovate updates both through the comment above it. CI's browser job runs make
# test-browser too, so this is the one copy of the pin.
# renovate: datasource=docker depName=chromedp/headless-shell
HEADLESS_SHELL := chromedp/headless-shell:161.0.8212.0@sha256:ca060e1eff9381b0b81280c49a60a609850aafc7037dfcc33093622d31eeccf3
# The veraPDF make test-pdfua checks the golden PDFs with (PRD #891 milestone 1, docs/adr/0058): the veraPDF
# project's own image, pinned by tag and digest; v1.30.4 is the first release with an arm64 image beside amd64.
# Renovate updates both through the comment above it. CI's test-tools job (behind the Test check) runs make
# test-pdfua, so this is the one copy of the pin.
# renovate: datasource=docker depName=verapdf/cli
VERAPDF_IMAGE := verapdf/cli:v1.30.4@sha256:13572fba3d483b63957fa7400a8f20fe6d26352fababc06a0bc36154fc822290
# The Python make pdf-fonts runs the font subset generator in (PRD #891 milestone 3), pinned by tag and digest;
# Renovate updates both through the comment above it. The generator's other pins are in dev/pdf-fonts/pins.sh.
# renovate: datasource=docker depName=python
PDF_FONTS_PYTHON_IMAGE := python:3.14.11-slim-trixie@sha256:03d49e06b761277805c529646a538515c22d7b1e2240fc62b704b0e027a2ae2e

##@ shift2eu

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

# The PDF report's embedded subset fonts (PRD #891 milestone 3, decision 3): dev/pdf-fonts.sh downloads the
# Arimo and Cousine fonts, their licences and the fonttools wheel by URL and SHA-256 (dev/pdf-fonts/pins.sh) into
# .cache/ and runs dev/pdf-fonts/generate.py in $(PDF_FONTS_PYTHON_IMAGE) with no network, twice, writing
# internal/adapter/report/pdfreport/fontdata_generated.go and the licences under its fonts/ only when both runs
# agree. The generated file is committed; pulling the image and the downloads are the only network access.
# Outside make test and make check.
.PHONY: pdf-fonts
pdf-fonts: ## Regenerate the PDF report's subset fonts (pdfreport/fontdata_generated.go) and their licences from the pinned fonts and fonttools (docker or nerdctl)
	DOCKER="$(DOCKER)" PDF_FONTS_PYTHON_IMAGE="$(PDF_FONTS_PYTHON_IMAGE)" dev/pdf-fonts.sh

# The offline checks of infra/'s OpenTofu configuration (issue #422): dev/infra-check.sh runs the pinned,
# checksum-verified OpenTofu (dev/tofu.sh, infra/tofu.yaml) with no credential and no call to Scaleway. make
# check runs it as a prerequisite of check-extra.
.PHONY: infra-check
infra-check: ## Check infra/'s OpenTofu configuration offline: static rules, fmt, init -backend=false, validate, test
	dev/infra-check.sh

check-extra: infra-check

.PHONY: test-integration
test-integration: ## Integration tests against real cloud APIs (read-only credentials required)
	go test -race -count=1 -tags=integration ./...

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
# hang-up included. Outside make test and make check; CI's test-tools job (behind the Test check) runs it after
# make test-e2e.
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

# The PDF/UA-1 check of every golden PDF (PRD #891 milestone 1, docs/adr/0058). The recipe copies the goldens
# it finds by glob (PDFUA_GLOBS: pdfreport's unit goldens and the e2e goldens, so a new golden is checked
# without a change here; none found is an error, as are two with one base name) into a fresh directory from
# mktemp -d, runs the pinned veraPDF ($(VERAPDF_IMAGE)) with no network and that directory mounted read-only,
# and writes its JSON report beside it. veraPDF exits 1 for a file that is not compliant, which the expected
# failures are, so 0 and 1 go on to the verdict; any other status (7 for a file it could not parse) fails the
# run. ci/pdfuacheck gives the verdict against test/pdfua/expected-failures.txt and the goldens' base names: a
# golden the report leaves out, a file that is no golden, a failed rule the list does not name, or a listed rule
# no golden fails, fails the run and is named; so does a report showing a file was not fully validated.
# Pulling the image is the only network access. The container runs with every capability dropped,
# no-new-privileges, a read-only root file system and the caller's uid and gid; veraPDF's one writable path is
# a tmpfs on /tmp, where it puts its configuration. The golden names are word-split into the loop and the
# container's arguments, so a golden path with whitespace or a glob character (under any of PDFUA_GLOBS) is
# refused before anything runs. The directory is removed on every exit, an interrupt, a termination and a
# hang-up included. Outside make test and make check, which stay container-free; CI's test-tools job (behind
# the Test check) runs it after make test-bash32.
PDFUA_GLOBS = internal/adapter/report/pdfreport/testdata/*.pdf test/e2e/testdata/*.pdf.golden
PDFUA_GOLDENS = $(wildcard $(PDFUA_GLOBS))

.PHONY: test-pdfua
test-pdfua: ## Check every golden PDF against PDF/UA-1 with the pinned veraPDF image (docker or nerdctl) and the expected-failure list
	@command -v "$(DOCKER)" >/dev/null 2>&1 || { \
		echo "test-pdfua: $(DOCKER) is not installed: it runs veraPDF from $(VERAPDF_IMAGE)" >&2; exit 1; }
	@[ -n "$(strip $(PDFUA_GOLDENS))" ] || { \
		echo "test-pdfua: no golden PDF found under internal/adapter/report/pdfreport/testdata or test/e2e/testdata" >&2; exit 1; }
	@set -eu; \
	for f in $(PDFUA_GLOBS); do \
		[ -e "$$f" ] || continue; \
		case "$$f" in *[[:space:]]*|*[][*?]*) \
			echo "test-pdfua: refusing golden path \"$$f\": it contains whitespace or a glob character" >&2; exit 1;; esac; \
	done; \
	dir=; \
	trap 'if [ -n "$$dir" ]; then rm -rf "$$dir"; fi' EXIT; \
	trap 'exit 130' INT; trap 'exit 143' TERM; trap 'exit 129' HUP; \
	dir=$$(mktemp -d "$${TMPDIR:-/tmp}/shift2eu-test-pdfua.XXXXXX"); \
	mkdir "$$dir/pdf"; \
	names=; bases=; \
	for f in $(PDFUA_GOLDENS); do \
		base=$${f##*/}; \
		if [ -e "$$dir/pdf/$$base" ]; then echo "test-pdfua: two goldens are named $$base" >&2; exit 1; fi; \
		cp "$$f" "$$dir/pdf/$$base"; \
		names="$$names /data/$$base"; bases="$$bases $$base"; \
	done; \
	chmod 755 "$$dir/pdf"; chmod 644 "$$dir"/pdf/*; \
	status=0; \
	$(DOCKER) run --rm --network none --cap-drop ALL --security-opt no-new-privileges --read-only \
		--tmpfs /tmp --user "$$(id -u):$$(id -g)" -v "$$dir/pdf:/data:ro" $(VERAPDF_IMAGE) \
		--flavour ua1 --format json --nonpdfext $$names > "$$dir/report.json" || status=$$?; \
	if [ "$$status" -ne 0 ] && [ "$$status" -ne 1 ]; then \
		echo "test-pdfua: veraPDF exited $$status (0 compliant, 1 not compliant; anything else is a processing error)" >&2; \
		go run ./ci/pdfuacheck -report "$$dir/report.json" -list test/pdfua/expected-failures.txt $$bases >&2 || true; \
		exit 1; fi; \
	go run ./ci/pdfuacheck -report "$$dir/report.json" -list test/pdfua/expected-failures.txt $$bases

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
# this file's first block, from the environment and from make's command line alike, so make expands nothing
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

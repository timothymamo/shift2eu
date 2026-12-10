# This Makefile's own directory, with a trailing slash (issue #347): the last word of MAKEFILE_LIST before any
# include is this file, however make found it (make, make -C <dir>, make -f <dir>/Makefile from elsewhere, or
# with MAKEFILES set). Keep it the first line, ahead of any include. It is make code, no $(shell ...), so it
# may come before the block below. Make splits words on spaces, so a path with a space in it yields a wrong
# directory: its go.mod is then not found and GO_LINE below is empty, as without a go.mod.
MAKEFILE_DIR := $(dir $(abspath $(lastword $(MAKEFILE_LIST))))

# No `#` comment, whole-line or mid-line, anywhere in a backslash-continued recipe command: GNU Make 3.81 (macOS
# /usr/bin/make) then comments out the rest of the command and the recipe ends silently with exit 0. Put comments
# above the target (TestMakefileHasNoCommentInsideAContinuedRecipe, issue #437).

# The VM's size and SSH port, for a host that runs several VMs (issue #228, docs/dev-environment.md, Several
# VMs on one host). Empty keeps dev/lima.yaml's value and the port Lima picks. They apply only when make vm-up
# creates the VM: an existing VM is never resized, and vm-up warns that they were ignored. VM_CPUS is a CPU
# count of at most 3 digits (5), VM_MEMORY and VM_DISK a whole size in GiB of at most 5 digits (7GiB, 58GiB),
# VM_SSH_PORT a port in 1024-65535 (60022); vm-up refuses anything else before limactl runs. They can also come
# from the environment. Each is read raw ($(value ...), so make expands nothing in it) and
# exported, so the recipes read it from the environment as "$$VM_CPUS" and no shell ever parses the value.
# Keep this block first: make hands exported variables, command-line ones included, to every $(shell ...),
# expanding them, so a $(shell ...) evaluated before these lines would run a value's $(...) as make code.
# UBUNTU_MIRROR (issue #498) is the Ubuntu mirror the VM's provisioning fetches the archive from, read and
# applied the same way: on creation only, as dev/lima.yaml's ubuntuMirror param. Empty keeps the param's
# default, http://archive.ubuntu.com/ubuntu. vm-up refuses anything but an http:// or https:// URL with a host,
# of letters, digits and '.', '-', '/', ':', '_', '~' (http://nl.archive.ubuntu.com/ubuntu).
# UBUNTU_SECURITY_MIRROR (issue #790) is the opt-in mirror of the security updates, dev/lima.yaml's
# ubuntuSecurityMirror param, read, checked and applied as UBUNTU_MIRROR is. Empty keeps the param's default,
# http://security.ubuntu.com/ubuntu: UBUNTU_MIRROR alone never moves the security updates.
VM_CPUS       ?=
VM_MEMORY     ?=
VM_DISK       ?=
VM_SSH_PORT   ?=
UBUNTU_MIRROR ?=
UBUNTU_SECURITY_MIRROR ?=
override VM_CPUS       := $(value VM_CPUS)
override VM_MEMORY     := $(value VM_MEMORY)
override VM_DISK       := $(value VM_DISK)
override VM_SSH_PORT   := $(value VM_SSH_PORT)
override UBUNTU_MIRROR := $(value UBUNTU_MIRROR)
override UBUNTU_SECURITY_MIRROR := $(value UBUNTU_SECURITY_MIRROR)
export VM_CPUS VM_MEMORY VM_DISK VM_SSH_PORT UBUNTU_MIRROR UBUNTU_SECURITY_MIRROR
# The ones that are set, for vm-up's warning when the VM exists already.
VM_RESOURCES_SET = $(strip $(if $(VM_CPUS),VM_CPUS) $(if $(VM_MEMORY),VM_MEMORY) $(if $(VM_DISK),VM_DISK) $(if $(VM_SSH_PORT),VM_SSH_PORT) $(if $(UBUNTU_MIRROR),UBUNTU_MIRROR) $(if $(UBUNTU_SECURITY_MIRROR),UBUNTU_SECURITY_MIRROR))

# The Lima VM instance every vm-*, deck* and agents-token* target works on (issue #252). Read raw and exported
# like the VM_* above, and for the same reason in this first block: make expands nothing in it, and the
# recipes read it as "$$LIMA_INSTANCE", so no shell parses the value either. Every target that reads it starts
# its recipe with $(LIMA_INSTANCE_CHECK) below, which refuses a name that is not letters, digits, '.', '_' and
# '-' starting with a letter or digit: an empty name matches the empty line an empty listing prints and would
# point at all of ~/.lima, a leading dash reads as an option and a slash as a path. The check is make code,
# not shell: make expands a target's whole recipe before it runs its first line, so a refused name stops the
# target before any of its own commands runs, even under make -i or -k. Its prerequisites run first, but
# none of them reads the name: vm-env's vm-env-check checks the credentials on the host. Targets that do not
# read LIMA_INSTANCE (make check, make build) never check it.
LIMA_INSTANCE ?= shift2eu
override LIMA_INSTANCE := $(value LIMA_INSTANCE)
export LIMA_INSTANCE
LIMA_INSTANCE_RULE = a Lima instance name is letters, digits, '.', '_' and '-', starting with a letter or digit
# Spelled out, one per word: what is left of a name once these are removed is what the rule does not allow.
LIMA_INSTANCE_CHARS := a b c d e f g h i j k l m n o p q r s t u v w x y z A B C D E F G H I J K L M N O P Q R S T U V W X Y Z 0 1 2 3 4 5 6 7 8 9 . _ -
# $(call lima_instance_strip,<chars>,<text>) is <text> without any of the space-separated <chars>.
lima_instance_strip = $(if $(1),$(call lima_instance_strip,$(wordlist 2,$(words $(1)),$(1)),$(subst $(firstword $(1)),,$(2))),$(2))
# Non-empty when LIMA_INSTANCE follows the rule: it is set, starts with neither '.', '_' nor '-', and has
# nothing left once the allowed characters are removed. Whitespace is refused by that last test alone, which
# is why it never hands the remainder to $(if) or $(words) bare: $(if) strips every isspace character (LF, CR,
# VT, FF too) before it tests, and make 3.81 (macOS /usr/bin/make) splits words on blanks only, so a name
# like a<LF>b would leave a lone LF that $(if) reads as empty and $(words) counts as part of one word. 'x' is
# an allowed character, so the remainder never holds one: x<remainder>x is exactly xx, and empty after
# $(subst xx,,...), only when the remainder is empty. Once that test passes the name holds no whitespace, so
# the $(filter) sees it as one word and tests its first character.
LIMA_INSTANCE_VALID = $(and $(LIMA_INSTANCE),$(if $(filter .% _% -%,$(LIMA_INSTANCE)),,ok),$(if $(subst xx,,x$(call lima_instance_strip,$(LIMA_INSTANCE_CHARS),$(LIMA_INSTANCE))x),,ok))
LIMA_INSTANCE_CHECK = $(if $(LIMA_INSTANCE_VALID),,$(error $@: invalid LIMA_INSTANCE '$(LIMA_INSTANCE)': $(LIMA_INSTANCE_RULE)))

# The absolute path of the repository's checkout inside the workspace, the directory the VM mounts, e.g.
# ~/src/ws/shift2eu spelled out (issue #227, docs/dev-environment.md, The host clone). The host clone's direnv
# .envrc sets it (or pass it on the make command line); only the host targets below read it. The workspace is
# its parent, the repository's name its last component. Read raw and exported in this first block like the
# VM_* above, so make expands nothing in it, and a sub-make (make vm-create's) gets it too.
WORKSPACE_REPO ?=
override WORKSPACE_REPO := $(value WORKSPACE_REPO)
export WORKSPACE_REPO

# The release tag make site builds the site's pages for (PRD #297), empty for an untagged build. Read raw and
# exported like the VM_* above, and for the same reason in this first block: the recipe reads it as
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

# The telemetry switch make deck-restart runs in the VM, read raw here and its origin kept: the rationale is the
# block above DECK_TELEMETRY_SWITCH_RULE, next to deck-restart (issues #766 and #769).
DECK_TELEMETRY_SWITCH ?= /usr/local/lib/shift2eu/telemetry/telemetry-switch.sh
DECK_TELEMETRY_SWITCH_ORIGIN := $(origin DECK_TELEMETRY_SWITCH)
override DECK_TELEMETRY_SWITCH := $(value DECK_TELEMETRY_SWITCH)

# The machine metrics' setting make vm-machine-metrics applies in the VM (PRD #646 milestone 3): on, off, or empty
# to show it. Read raw in this first block for DECK_TELEMETRY_SWITCH's reason: a command-line value is otherwise
# a recursive variable make expands, so a $(shell ...) in it would run. Not exported; the target refuses every
# other value before its limactl call.
MACHINE_METRICS ?=
override MACHINE_METRICS := $(value MACHINE_METRICS)

# The Go toolchain every go command make runs builds with (issue #347, docs/adr/0035): go.mod's exact go line
# is the pin, and GOTOOLCHAIN=go<go line> makes the go command run exactly that release, the one on PATH when
# it is that release, never a newer local Go (a go line alone admits any newer one). When the local Go is not
# the pin, the go command fetches it once as the module golang.org/toolchain through GOPROXY into the module
# cache, so make can then touch the network. That fetch is verified against the checksum database
# (sum.golang.org) and is only as trustworthy as your GOSUMDB settings: GOSUMDB=off, or a GONOSUMDB or
# GOPRIVATE pattern matching golang.org, turns the check off. Normally nothing is fetched: the VM installs the
# pinned Go from its checksum-verified tarball (dev/lima.yaml), and CI and the release run with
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

# The main checkout of the clone make runs in, found from git's common directory, so it is the same when make
# runs in a worktree.
REPO_ROOT := $(patsubst %/.git,%,$(shell git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || echo $(CURDIR)/.git))

# The host targets: every target that runs on the Mac as the maintainer, with the maintainer's credentials in
# reach - limactl, launchctl, sudo, gh as the maintainer, the agents App's key (issue #227, ADR 0031). They run
# only from the host clone, a clone outside the workspace, and work on the workspace through WORKSPACE_REPO:
# the VM mounts HOST_WORKSPACE, the parent of WORKSPACE_REPO, which must hold nothing but the repository's
# checkout, HOST_REPO_NAME, and the worktrees dot-agent-deck's dispatcher creates beside it
# (docs/adr/0008-mount-a-workspace-directory-for-dispatcher-mode.md). Every other target (check, test, lint,
# worktree, git-hooks, ...) is the agents', runs in the workspace inside the VM and never reads these.
HOST_TARGETS := agents-token agents-token-refresh agents-token-refresh-start agents-token-refresh-install \
	agents-token-refresh-uninstall deck deck-restart gate-check vm-agents-token-ssh vm-agents-token-ssh-uninstall \
	vm-boot-install vm-boot-uninstall vm-claude-settings vm-create vm-delete vm-env vm-env-check vm-gh-wrapper vm-notify vm-notify-key vm-pi-tester vm-init vm-machine-metrics vm-shell vm-stop vm-telemetry-key vm-up
HOST_WORKSPACE_REPO := $(abspath $(WORKSPACE_REPO))
HOST_WORKSPACE      := $(patsubst %/,%,$(dir $(HOST_WORKSPACE_REPO)))
HOST_REPO_NAME      := $(notdir $(HOST_WORKSPACE_REPO))

# The refusal (issue #227). When a goal on the command line is a host target, make checks here, while it reads
# this file, that it runs from the host clone, and stops with $(error) otherwise: before any target, any
# prerequisite (vm-env's vm-env-check), any sub-make and any recipe line runs, even under make -i or -k. A
# sub-make (make vm-create's $(MAKE) vm-up) has its own goal and checks again. It refuses when WORKSPACE_REPO is
# unset or empty, holds a character other than letters, digits and . _ - / + @ # = (WORKSPACE_REPO_CHARS), or
# is not absolute, and when REPO_ROOT, the checkout make runs from, is the workspace (WORKSPACE_REPO's parent,
# its symlinks resolved), inside it or holds it. make with no goal runs help, which is no host target. The goals
# it checks are MAKECMDGOALS, which make sets from its command line's goals (origin default, or undefined with
# no goal). make reads MAKECMDGOALS and .DEFAULT_GOAL from anywhere else too, and then runs goals this check
# never sees: MAKECMDGOALS from the command line (make MAKECMDGOALS= vm-up) or the environment (MAKECMDGOALS=
# make vm-up, honoured with or without make -e), and .DEFAULT_GOAL from the command line (make
# .DEFAULT_GOAL=vm-up runs vm-up with MAKECMDGOALS empty) or the environment (make -e runs it). So make refuses
# every run where either has such an origin, whatever the goals are, and names the variable. make sets neither
# in a sub-make's environment (nothing here exports them), so vm-create's $(MAKE) vm-up is checked as any run.
#
# This is a guard against the maintainer's mistakes, NOT a security boundary: the workspace's Makefile is one
# the agents can edit, so a make run in the workspace runs whatever that file says, check or no check. The
# protection is that the maintainer runs make for these targets only in the host clone, whose files come only
# from git pull --ff-only of GitHub's reviewed main (docs/dev-environment.md, The host clone; ADR 0031).
host_hidden = $(error $(1) is set on the command line or in the environment (its origin is $(origin $(1))), which hides the goals make runs, so make cannot tell whether one is a host target ($(HOST_TARGETS)); those run only from the host clone, never with MAKECMDGOALS or .DEFAULT_GOAL set on the command line or in the environment (docs/dev-environment.md, The host clone))
ifeq ($(filter default undefined,$(origin MAKECMDGOALS)),)
$(call host_hidden,MAKECMDGOALS)
endif
ifneq ($(filter command line environment override,$(origin .DEFAULT_GOAL)),)
$(call host_hidden,.DEFAULT_GOAL)
endif
HOST_GOALS := $(filter $(HOST_TARGETS),$(MAKECMDGOALS))
host_refuse = $(error $(firstword $(HOST_GOALS)): runs only from the host clone, a clone outside the workspace the VM mounts, with WORKSPACE_REPO set in its .envrc to the absolute path of the repository's checkout in the workspace: $(1) (docs/dev-environment.md, The host clone))
# The characters a WORKSPACE_REPO may hold: letters, digits and . _ - / + @ # =. That leaves out whitespace,
# every character a shell reads inside double or single quotes ($ ` " ' \), make's pattern character (%), the
# ':' Lima splits a --mount-only value on, the ',' and '~' it reads too - limactl's --mount-only is a pflag
# StringSlice, which splits its value on commas and expands a leading ~ of every part, so
# /Users/x/ws,~/shift2eu would mount the home directory read-write - and every other one a shell or make gives
# a meaning (; & ( ) ^ { } ! * ? [ ] < > |). The recipes paste the value inside quotes, so these leave it one
# literal word. '=' stays: Go's t.TempDir keeps it from a test's name (GATE_TRANSITION=1), and inside quotes it
# means nothing to a shell, make or Lima. The whitespace test is LIMA_INSTANCE_VALID's (see there). No message
# shows a value that fails these checks, which may be a credential typed where a path goes.
host_comma := ,
host_hash   := \#
WORKSPACE_REPO_CHARS := $(LIMA_INSTANCE_CHARS) / + @ $(host_hash) =
ifneq ($(HOST_GOALS),)
ifeq ($(strip $(WORKSPACE_REPO)),)
$(call host_refuse,WORKSPACE_REPO is not set)
else ifneq ($(subst xx,,x$(call lima_instance_strip,$(WORKSPACE_REPO_CHARS),$(WORKSPACE_REPO))x),)
$(call host_refuse,WORKSPACE_REPO holds a character other than letters$(host_comma) digits and . _ - / + @ $(host_hash) = (its value is not shown))
else ifeq ($(filter /%,$(WORKSPACE_REPO)),)
$(call host_refuse,WORKSPACE_REPO is not an absolute path (its value is not shown))
else ifeq ($(HOST_REPO_NAME),)
$(call host_refuse,WORKSPACE_REPO names no checkout below / (its value is not shown))
endif
# The workspace with its symlinks resolved, as git resolves REPO_ROOT's (macOS: /var is /private/var). It is
# resolved from / component by component, every symlink followed with plain readlink (macOS and Linux), a dangling
# one too, an absolute target from /, a relative one from the link's directory, and .. taken from the resolved
# path; a component that does not exist is kept as it is, so a workspace that does not exist yet, under a
# symlink or behind a dangling one, is resolved too (issue #447). Every turn of the loop either consumes a
# component or follows a link, at most 32 (macOS's MAXSYMLINKS), so it ends. A link's target is kept exactly, a
# trailing newline too (readlink's output with a _ after it, both stripped again), as command substitution would
# drop it, and the target read is then checked against the kernel: a link that resolves must be the same file
# (test -ef) as its target as read, a dangling one must have a target as read that does not exist either, so a
# target misread in any way (a trailing newline lost, the suspected cause of the macOS make 3.81 failure,
# unconfirmed) fails closed instead of sending the walk elsewhere. Then containment is decided by file identity,
# never by spelling: the checkout make runs in holds the workspace when the checkout or one of its ancestors is
# the same file as the workspace (only when all of it exists), and the workspace is inside the checkout when the
# longest prefix of it that exists, or one of that prefix's ancestors, is the same file as REPO_ROOT. A second
# test of inside needs neither readlink nor the walk's left-to-right parsing, so a link string the shell mangles
# anywhere cannot send it elsewhere: the longest prefix of the workspace as typed that exists (trimmed from the
# right, never past a ..), then that path with /.. appended again and again - the kernel's own physical
# ancestors - until it is / or no longer exists, each compared with REPO_ROOT by test -ef. It only adds
# refusals. So a path typed in another case on a
# case-insensitive file system (macOS's APFS), which bash's builtin pwd -P keeps as typed, is still found to be
# the checkout (issue #447). The walk prints a verdict - holds, inside or apart - and the resolved path, which
# ENVRC_GUARD walks up as the workspace's resolved spelling. More than 32 links (a loop), a link readlink cannot
# read or that reads other than the kernel resolves it, or a resolved path holding a character WORKSPACE_REPO may
# not hold (it would split, or be a pattern to make's filter) prints nothing, and an empty value or any verdict
# but these three is refused below: the guard fails closed. Nothing of the walk reaches stderr: readlink's is
# discarded, and there is no cd. The value passed the character check above and is an absolute path, or empty for
# a checkout directly below /, so it is safe in single quotes; REPO_ROOT is quoted with host_sq.
host_sq = '$(subst ','\'',$(1))'
# host_resolve: the one path resolver of both guards (issue #468), two shell functions pasted into the shell code of
# host_workspace_walk and ENVRC_GUARD, so a layout one guard refuses the other cannot let through. resolve <path>
# walks an absolute path as described above and sets resolved to it (empty for /), the last component followed too;
# it fails (status 1, resolved partial and never printed) on more than 32 links or a loop of them, a link readlink
# cannot read, or one that reads other than the kernel resolves it. It prints nothing and sets only resolved and
# res_* variables, so a caller keeps a target's trailing newline (no command substitution) and its own variables.
# within <path> <dir> holds when the longest prefix of path that exists, or one of that prefix's ancestors, is the
# same file as dir (test -ef): containment by file identity, never by spelling. path must be resolve's result, with
# no symlink left in it, as within walks path's lexical ancestors, which are its physical ones only then; a raw
# path, whose .. or link could climb elsewhere, is never passed to it. It stays a make definition, not a
# script of dev/, as both guards run while make reads this file, from the copy of this Makefile make runs, so it
# needs no path to a script, nothing on the host targets' allow lists, and no file the guards could not find.
host_resolve = resolve() { resolved=; res_rest=$$1; res_hops=0; while [ -n "$$res_rest" ]; do res_part=$${res_rest%%/*}; res_rest=$${res_rest$(host_hash)"$$res_part"}; res_rest=$${res_rest$(host_hash)/}; case $$res_part in (''|.) ;; (..) resolved=$${resolved%/*} ;; (*) if [ -L "$$resolved/$$res_part" ]; then res_hops=$$((res_hops + 1)); [ "$$res_hops" -le 32 ] && res_link=$$(readlink "$$resolved/$$res_part" 2>/dev/null && echo _) && res_link=$${res_link%??} && [ -n "$$res_link" ] || return 1; case $$res_link in (/*) res_target=$$res_link ;; (*) res_target="$$resolved/$$res_link" ;; esac; if [ -e "$$resolved/$$res_part" ]; then [ "$$resolved/$$res_part" -ef "$$res_target" ] || return 1; else [ ! -e "$$res_target" ] || return 1; fi; case $$res_link in (/*) resolved= ;; esac; res_rest="$$res_link/$$res_rest"; else resolved="$$resolved/$$res_part"; fi ;; esac; done; }; within() { res_p=$$1; while [ -n "$$res_p" ] && [ ! -e "$$res_p" ]; do res_p=$${res_p%/*}; done; while :; do [ ! "$${res_p:-/}" -ef "$$2" ] || return 0; [ -n "$$res_p" ] || return 1; res_p=$${res_p%/*}; done; };
host_workspace_walk := $(shell LC_ALL=C; export LC_ALL; $(host_resolve) root=$(call host_sq,$(REPO_ROOT)); failed=; resolve '$(HOST_WORKSPACE)' || failed=1; out=$$resolved; [ -n "$$failed" ] || { pre=$$out; miss=; while [ -n "$$pre" ] && [ ! -e "$$pre" ]; do miss="/$${pre$(host_hash)$(host_hash)*/}$$miss"; pre=$${pre%/*}; done; verdict=apart; if [ -z "$$miss" ]; then p=$$root; while :; do if [ "$${p:-/}" -ef "$${pre:-/}" ]; then verdict=holds; break; fi; [ -n "$$p" ] || break; p=$${p%/*}; done; fi; if [ "$$verdict" = apart ] && within "$$out" "$$root"; then verdict=inside; fi; if [ "$$verdict" = apart ]; then q='$(HOST_WORKSPACE)'; while [ -n "$$q" ] && [ ! -e "$$q" ]; do case $${q$(host_hash)$(host_hash)*/} in (..) q=; break ;; esac; q=$${q%/*}; done; q=$${q:-/}; while [ -e "$$q" ]; do if [ "$$q" -ef "$$root" ]; then verdict=inside; break; fi; [ ! "$$q" -ef / ] || break; q="$$q/.."; done; fi; case $$out in (*[!A-Za-z0-9._/+@=$(host_hash)-]*) ;; (*) printf '%s %s\n' "$$verdict" "$${out:-/}" ;; esac; })
host_workspace_verdict := $(word 1,$(host_workspace_walk))
host_workspace_real    := $(word 2,$(host_workspace_walk))
ifneq ($(filter holds inside apart,$(host_workspace_verdict)) $(words $(host_workspace_walk)),$(host_workspace_verdict) 2)
$(call host_refuse,the workspace $(or $(HOST_WORKSPACE),/) cannot be resolved: more than 32 symlinks or a loop of them$(host_comma) a symlink that cannot be read or that reads other than the kernel resolves it$(host_comma) or a resolved path holding a character other than letters$(host_comma) digits and . _ - / + @ $(host_hash) =)
else ifeq ($(host_workspace_verdict),holds)
$(call host_refuse,make runs in $(REPO_ROOT) - the workspace $(or $(HOST_WORKSPACE),/) or inside it)
else ifeq ($(host_workspace_verdict),inside)
$(call host_refuse,the workspace $(HOST_WORKSPACE) is inside $(REPO_ROOT) - the checkout make runs in)
endif
# The .envrc guard (issue #402). The host targets that load the VM's credentials or the agents App's key -
# vm-env, its check vm-env-check, the three that run them (vm-up, vm-create, vm-init), the two that mint the
# agents App's token in the foreground (agents-token, agents-token-refresh), the two that start or install its
# refresh, vm-notify-key, which carries the notifier's bot token from the shell into the VM (issue #644), and
# vm-telemetry-key, which carries the Collector's Honeycomb ingest key the same way (PRD #646) -
# refuse a layout where direnv reads the credentials from anywhere but the host clone's own .envrc: a host clone
# .envrc that is a symlink to a file outside the clone or hands its lines to another file, or a .envrc
# or .env in the workspace or above it - both spellings of it, as WORKSPACE_REPO writes it and with its symlinks
# resolved - which direnv loads in every Mac shell opened in the workspace (found on the Mac Mini on 2026-11-20).
# The host clone's .envrc is held strictly, as the guard parses no shell: source_up, source_up_if_exists,
# source_env, source_env_if_exists, source_url and bash's source and . are refused whatever they name, a file of
# the clone included, as they run a file the guard never reads; dotenv and dotenv_if_exists pass only bare (the
# clone's own .env) or with an argument that, one enclosing pair of matching quotes stripped, holds nothing but
# A-Za-z0-9._/+@=- and resolves inside the clone (a directory standing for its .env); anything else counts as
# outside. ;, &, |, ( and ) separate directives (each doubled before matching, so no match eats the boundary of
# the next), <, > and a backtick end a directive's word as well (source_up>/dev/null, `source_up`), and a
# dotenv directly followed by a quote, a backslash, <, > or a backtick, or with an argument starting with one,
# counts as outside. $(call
# ENVRC_GUARD,<target>) checks both and names each file on stderr, with the line number, the directive's name and
# paths only, never a line or a value: of the host clone's .envrc it reads, through grep -a -o, only the words of
# ENVRC_GUARD_ERE on lines that are no comment (a line ending in \ joined to the next first, as bash does), with
# the one word after each; of the files above the workspace nothing, it only tests that they are there. The
# .envrc and a relative dotenv path (against the clone) are resolved with host_resolve, the host-clone guard's own
# resolver (issue #468): every symlink followed, the last one too, each checked against the kernel, at most 32, and
# inside the clone decided by file identity (within), never by spelling, so neither a path typed in another case
# nor a link target ending in a newline sends it elsewhere; anything it cannot resolve counts as outside, and the
# refusal names only the .envrc, never a hop of the walk. A directive in
# a trailing comment counts too, a safe false positive. It checks the usual direnv and bash spellings and is no
# sandbox (eval can always read a parent). It is a macro, not a script of dev/, as it runs while make reads this
# file, like the refusal above:
# before any prerequisite (vm-env's vm-env-check), sub-make, $(LIMA_INSTANCE_CHECK) or recipe line, even under
# make -i or -k; a sub-make (vm-create's) checks again. It prints "refused" on stdout when it refuses, and make
# then stops with $(error). It refuses, never warns, and has no override: the fix is moving a file
# (docs/dev-environment.md, The host clone). vm-boot-install is not one of them: its LaunchDaemon starts the VM
# and holds no credential (its plist names only limactl, LIMA_INSTANCE and LIMA_HOME).
ENVRC_GUARD_TARGETS := agents-token agents-token-refresh agents-token-refresh-install agents-token-refresh-start \
	vm-create vm-env vm-env-check vm-init vm-notify-key vm-telemetry-key vm-up
envrc_guard_goals := $(filter $(ENVRC_GUARD_TARGETS),$(MAKECMDGOALS))
# A directive the guard reads: the word, alone (no letter, digit, _ or . before it, so a backtick may; a space, a
# separator, a quote, a backslash, <, >, a backtick or the end after it), with the one word after it, which stops
# at a space, a separator, < or > after its first character. Its first character may be <, > or a backtick, so
# dotenv's argument then fails the allow list; a backtick later in it does not stop it, as bash joins what a
# command substitution prints to the word, so dotenv .env`...` fails the allow list too.
# docs/dev-environment.md, The host clone, counts the lines with the same words and boundaries.
ENVRC_GUARD_ERE := (^|[^A-Za-z0-9_.])(source_up_if_exists|source_up|source_env_if_exists|source_env|source_url|dotenv_if_exists|dotenv|source|\.)([[:space:]]+[^[:space:];&|()][^[:space:];&|()<>]*|[[:space:];&|()<>`\"'\'']|$$)
ENVRC_GUARD = LC_ALL=C; export LC_ALL; set -f; \
	target=$(call host_sq,$(1)); clone=$(call host_sq,$(REPO_ROOT)); dir=$(call host_sq,$(HOST_WORKSPACE)); \
	why="every line of the VM's credentials and the agents App's variables belongs in the host clone's .envrc itself (docs/dev-environment.md, The host clone)"; \
	dir_real=$(call host_sq,$(host_workspace_real)); \
	refused=; nl=$$(printf '\n_'); nl=$${nl%_}; \
	$(host_resolve) \
	envrc_lines() { acc=; held=0; \
		while IFS= read -r line || [ -n "$$line" ]; do \
			if [ "$$held" -eq 0 ]; then \
				case $${line$(host_hash)"$${line%%[![:space:]]*}"} in ('$(host_hash)'*) line= ;; esac; \
			fi; \
			case $$line in \
			(*'\') acc="$$acc$${line%?}"; held=$$((held + 1)) ;; \
			(*) printf '%s\n' "$$acc$$line"; acc=; \
				while [ "$$held" -gt 0 ]; do printf '\n'; held=$$((held - 1)); done ;; \
			esac; \
		done; \
		[ "$$held" -eq 0 ] || printf '%s\n' "$$acc"; }; \
	envrc="$$clone/.envrc"; \
	if [ -e "$$envrc" ] || [ -L "$$envrc" ]; then \
		if resolve "$$envrc"; then envrc_real=$${resolved:-/}; else envrc_real=; fi; \
		if [ -z "$$envrc_real" ] || ! within "$$envrc_real" "$$clone"; then \
			echo "$$target: refused: the host clone's .envrc, $$envrc, is a symlink that leads outside the host clone or that this check cannot resolve (more than 32 links or a loop of them, or a link that cannot be read or that reads other than the kernel resolves it, such as a target ending in a newline): $$why" >&2; \
			refused=1; envrc_real=-; \
		fi; \
		if [ "$$envrc_real" = - ]; then \
			:; \
		elif [ -n "$$envrc_real" ] && [ -f "$$envrc_real" ] && [ -r "$$envrc_real" ] && \
			text=$$(envrc_lines < "$$envrc_real") && \
			found=$$(printf '%s\n' "$$text" | sed 's/[;&|()]/&&/g' | \
				grep -a -n -oE '$(ENVRC_GUARD_ERE)' || \
				[ "$$?" -eq 1 ]); then \
			text=; \
			IFS=$$nl; for entry in $$found; do \
				unset IFS; \
				num=$${entry%%:*}; match=$${entry$(host_hash)*:}; \
				case $$match in ([sd.]*) ;; (*) match=$${match$(host_hash)?} ;; esac; \
				directive=$${match%%[!a-z_.]*}; rest=$${match$(host_hash)"$$directive"}; \
				set -- $$rest; arg=$${1-}; \
				case $$arg in (';' | '&' | '|' | '(' | ')') arg= ;; esac; \
				case $$directive in \
				(dotenv | dotenv_if_exists) \
					outside=; \
					case $$rest in \
					([\"\'\\]) outside=1 ;; \
					(*) case $$arg in ('') arg=.env ;; (\"*\" | \'*\') arg=$${arg$(host_hash)?}; arg=$${arg%?} ;; esac; \
						case $$arg in \
						('' | *[!A-Za-z0-9._/+@=-]*) outside=1 ;; \
						(*) case $$arg in (/*) path=$$arg ;; (*) path="$$clone/$$arg" ;; esac; \
							if resolve "$$path"; then path=$${resolved:-/}; else path=; fi; \
							if [ -n "$$path" ] && [ -d "$$path" ]; then \
								if resolve "$$path/.env"; then path=$${resolved:-/}; else path=; fi; \
							fi; \
							if [ -z "$$path" ] || ! within "$$path" "$$clone"; then outside=1; fi ;; \
						esac ;; \
					esac; \
					if [ -n "$$outside" ]; then \
						echo "$$target: refused: $$envrc: line $$num: the host clone's .envrc loads with $$directive a path this check cannot read as a plain path inside the host clone: $$why" >&2; \
						refused=1; \
					fi ;; \
				(*) echo "$$target: refused: $$envrc: line $$num: the host clone's .envrc runs another file with $$directive, which this check does not read: put that file's lines in the host clone's .envrc itself (docs/dev-environment.md, The host clone)" >&2; \
					refused=1 ;; \
				esac; \
			done; \
		else \
			text=; \
			echo "$$target: refused: cannot read the host clone's .envrc, $$envrc, to check that it reads no file outside the host clone: $$why" >&2; \
			refused=1; \
		fi; \
	fi; \
	seen=$$nl; \
	for start in "$$dir" "$$dir_real"; do \
		dir=$$start; \
		while :; do \
			for name in .envrc .env; do \
				file="$${dir%/}/$$name"; \
				if [ -e "$$file" ] || [ -L "$$file" ]; then \
					case $$seen in \
					(*"$$nl$$file$$nl"*) ;; \
					(*) seen="$$seen$$file$$nl"; \
						echo "$$target: refused: $$file is in the workspace the VM mounts or in a directory above it, where direnv loads it in every shell opened in the workspace: move its lines into the host clone's .envrc and remove it; $$why" >&2; \
						refused=1 ;; \
					esac; \
				fi; \
			done; \
			[ -n "$$dir" ] && [ "$$dir" != / ] || break; \
			dir=$${dir%/*}; [ -n "$$dir" ] || dir=/; \
		done; \
	done; \
	[ -z "$$refused" ] || echo refused
ifneq ($(envrc_guard_goals),)
envrc_guard_refused := $(shell $(call ENVRC_GUARD,$(firstword $(envrc_guard_goals))))
ifneq ($(envrc_guard_refused),)
$(error $(firstword $(envrc_guard_goals)): refused: direnv would read the credentials from a .envrc or .env other than the host clone's own (each named above); nothing ran (docs/dev-environment.md, The host clone))
endif
endif
endif
# What every recipe of this Makefile puts before limactl, on every call (test/devenv pins it): the host clone's
# .envrc holds the agents App's variables, and no limactl call of these recipes needs them, so limactl runs
# without them (scripts such as dev/agents-app-token.sh call limactl themselves; issues #227 and #326,
# ADR 0031; defence in depth, as Lima forwards no environment by default). The same holds for the Honeycomb ingest
# key (PRD #646, ADR 0053): make vm-telemetry-key reads HONEYCOMB_API_KEY before its limactl call and hands it over
# on standard input, so no limactl call carries the name. macOS /usr/bin/env has -u too.
# It also drops every variable whose name starts with OP_ (PRD #730 M1, ADR 0052): `op run` hands make its own
# environment, so the 1Password service account's token OP_SERVICE_ACCOUNT_TOKEN, which reads every item of its
# vault from any machine until it is rotated, would otherwise reach Lima and its long-running host agent. The
# CLI's other credentials are OP_-prefixed too, and a later release may add a name, so OP_UNSET_ARGS reads the
# names in the environment at run time (awk's ENVIRON, names only: no value is printed or passed on) and turns
# each OP_ one into `-u NAME`: a prefix filter, not a fixed list. awk is in every POSIX system and in macOS.
# The filter fails closed: when awk cannot run, the expansion would be empty and every OP_ variable would pass,
# so it prints one line on stderr and expands to `-u =` instead, which both GNU env and macOS env refuse (no
# variable can be named =) before they run anything: the limactl call, or the script, never starts. Every user
# runs it as an env argument (VM_SHELL_ENV, the agents-token* targets) or checks it first (the refresh start,
# before its foreign-jobs check, which runs awk itself where launchctl exists, and before it creates anything).
OP_UNSET_ARGS := $$(awk 'BEGIN { for (n in ENVIRON) if (n ~ /^OP_[A-Za-z0-9_]*$$/) print "-u", n }' || { echo "make: refused: awk could not list the OP_ variables to drop, so the command that needs them dropped does not run (PRD 730 M1, ADR 0052)" >&2; echo "-u ="; })
VM_SHELL_ENV := env -u SHIFT2EU_AGENTS_APP_ID -u SHIFT2EU_AGENTS_APP_INSTALLATION_ID -u SHIFT2EU_AGENTS_APP_KEY_FILE -u HONEYCOMB_API_KEY $(OP_UNSET_ARGS)
# What vm-up puts before $(VM_SHELL_ENV) on the two calls that start the VM, limactl start and limactl shell
# --start: they leave Lima's host agent running on the Mac, and it needs neither default VM_ENV credential, which
# only vm-env's write needs and which travel on that write's standard input (PRD #730 M1, AC4). Keep the names in
# step with VM_ENV's default below.
VM_START_ENV := env -u CLAUDE_CODE_OAUTH_TOKEN -u DEEPSEEK_API_KEY
# Credentials vm-env copies from your shell (e.g. direnv) into the VM, by name. Never add
# ANTHROPIC_API_KEY: Claude Code prefers it over the subscription token and bills per call. Never add a
# SHIFT2EU_AGENTS_APP_* variable either: vm-env refuses them, as the agents App's key and its path stay on
# the Mac and only its one-hour tokens enter the VM (make agents-token, PRD #161, ADR 0031). No personal
# GitHub token of the maintainer's either: the agents' only GitHub credential is the App's token (PRD #161
# milestone 3).
VM_ENV ?= CLAUDE_CODE_OAUTH_TOKEN,DEEPSEEK_API_KEY
# The git identity vm-init gives the VM, so the agents commit as you: the Mac's own by default.
GIT_USER_NAME  ?= $(shell git config user.name 2>/dev/null)
GIT_USER_EMAIL ?= $(shell git config user.email 2>/dev/null)
# The Claude Code theme vm-init sets in the VM (dark, light, dark-daltonized, light-daltonized, ...).
CLAUDE_THEME ?= dark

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

# Reads GitHub through gh as the maintainer, to read the rulesets' bypass list (the agents App's token cannot),
# so it is a host target: it runs only from the host clone.
.PHONY: gate-check
gate-check: ## Check that Protect main and CODEOWNERS on main require the maintainer's approval (fails on any gap; host clone)
	dev/protect-main-check.sh

.PHONY: worktree
worktree: ## Create or resume the worktree for a PR: make worktree BRANCH=feat/12-short-name
	@dev/worktree.sh "$(BRANCH)"

.PHONY: git-hooks
git-hooks: ## Enable .githooks, which refuse commits and pushes to main
	git config core.hooksPath .githooks

##@ Isolated environment (Lima; on the Mac, from the host clone only, with WORKSPACE_REPO set)

# limactl start <name> on an instance whose directory has no lima.yaml (Lima lists it as Broken) reads the name
# as a template and falls back to template:default, a VM that mounts the whole home directory (#237). So a
# listed instance is started by name only when its status is known good (an allow list, not a deny list on
# Broken) and its lima.yaml is still there, and a listing or status query that fails stops vm-up (a failed
# listing would otherwise reach the create line). The listing is matched literally (grep -xF), so a name
# with a dot never matches a look-alike. A Broken instance with any entry named lima.yaml in place, even a
# dangling symlink, is broken for another reason and may keep an intact disk: vm-up points at limactl list
# and limactl start --debug, never at removing it by hand. A Stopped or Running instance whose lima.yaml is a
# dangling symlink is not started either, and gets the same pointer. These checks cannot close the window
# between the status query and the start: the directory can still go in between (a launchd job, a removal by
# hand, a concurrent make), and no flag of Lima 2.x stops limactl start <name> from creating the VM then. So
# an instance that passes them is started with limactl shell --start --workdir / <name> true, never with
# limactl start <name> (issue #254): since Lima 2.0 it starts a Stopped instance, only runs true in a Running
# one and fails with "does not exist" for one that is gone, never creating a VM. Its failure, like the create
# line's, fails vm-up and no limactl call follows it. --workdir / runs true in a directory every VM
# has, not in the host's current one. Like every target that reads
# LIMA_INSTANCE, vm-up refuses an invalid one with $(LIMA_INSTANCE_CHECK) before its recipe runs (issue #252).
# Once the VM has started (or been created), vm-up sets the main checkout's git hooks again, inside the VM:
# git -C WORKSPACE_REPO config core.hooksPath .githooks through limactl shell, as make vm-init
# (dev/vm-init.sh) first set them, so an agent that unset the setting does not keep the hooks off past the next
# make vm-up (issue #326); a VM the vm-boot LaunchDaemon starts at boot gets it at the next make vm-up. It
# restores only the repository's local setting, in the mounted .git/config: a worktree-level core.hooksPath
# (extensions.worktreeConfig) or an edited .githooks/ still leaves the hooks off, so the protection of main on
# GitHub stays the real gate. vm-up never runs git on the Mac: git-hooks would set the host clone's, and running git in the
# workspace from the Mac is what issue #227 forbids. Every limactl call of vm-up runs under $(VM_SHELL_ENV).
# vm-up then checks VM_CPUS, VM_MEMORY, VM_DISK, VM_SSH_PORT, UBUNTU_MIRROR and UBUNTU_SECURITY_MIRROR, then that WORKSPACE_REPO is a directory holding
# .git, then that the workspace can be listed and holds nothing stray - the repository's name matched literally
# (a case pattern with the name quoted), so a repository a.b never takes a stray axb for its own - then the
# instance's status, all in one shell line with its limactl calls, so no make flag (-i, -k) can run limactl
# after any of these checks failed. On the Mac it runs neither git nor anything else in the workspace: test and
# ls only.
# Before it lists the instances it warns, and only warns, about a Lima autostart job of the instance,
# $(call LIMA_AUTOSTART_JOBS,warning) below (issue #315): the VM starts as it always does.
#
# LIMA_AUTOSTART_JOBS finds Lima's own autostart job of LIMA_INSTANCE (issues #315, #398): `limactl autostart
# enable` writes and loads io.lima-vm.autostart.<instance> in the user's domain (gui/<uid>,
# ~/Library/LaunchAgents/<label>.plist) and, with --condition=boot, io.lima-vm.daemon.<instance> as a
# LaunchDaemon in the system domain ($(LIMA_LAUNCHDAEMONS_DIR)/<label>.plist). Both run
# `limactl start <name> --foreground`, the form that can fall back to template:default, a VM that mounts the home
# directory (issue #237). For each it asks, where launchctl exists, `launchctl print <domain>/<label>`, never
# sudo, and else, launchctl or not, looks for the plist on disk: an SSH-only session has no gui/<uid> domain to
# ask, and a plist nothing has loaded yet loads at the next login or boot. For each job found, once, it prints on
# stderr "$@: <its argument>:", the job, its domain (loaded) or its plist (installed), `limactl autostart disable
# <instance>` and the removal by hand (the bootout and `rm -f` of the plist of a loaded job, the `rm -f` of an
# installed one; sudo only in the system domain), and sets lima_autostart=1 (empty when there is none). The
# plist's path is repeated only when it is absolute and holds only / and [A-Za-z0-9._-] with no .. segment, the
# rule of dev/agents-token-launchd.sh's foreign_jobs (auditor nit #396): the user domain's path is built from
# $HOME, which may hold a space, a ; or a $ (security audit L1). Otherwise it is never printed, and the advice
# says "remove its plist, whose path is not shown" with an ls of the literal ~/Library/LaunchAgents/<label>.plist
# (or $(LIMA_LAUNCHDAEMONS_DIR)/<label>.plist) that names it, joined to the bootout by ", then" rather than the
# && of the pasteable safe-path command (AI reviewer nit, PR #417). It
# removes nothing itself. vm-up warns with it; vm-boot-install refuses with it. Only labels and files of Lima's
# own naming are asked about, so it reads no job of anyone else.
#
# LIMA_LAUNCHDAEMONS_DIR is a test hook like VM_BOOT_LAUNCHD_DIR (see there), but only read, never written: the
# directory Lima's LaunchDaemon plist sits in, /Library/LaunchDaemons. Never set it on a real Mac; it comes only
# from the make command line or this file, and a value from the environment is silently replaced by
# /Library/LaunchDaemons: the check only reads there, so a stale export can at worst miss a plist, unlike
# LAUNCHD_DIR_CHECK, which refuses one for the directories root writes to. The macro refuses a value that is
# not absolute or holds anything but letters, digits, /, ., _ and -. The test matches every origin that starts
# with environment, as LAUNCHD_DIR_CHECK's environment* does, so a value from the environment is replaced under
# make -e too, whichever GNU Make reports it ("environment" or "environment override", as 3.81 on the Mac may).
ifneq (,$(filter environment%,$(origin LIMA_LAUNCHDAEMONS_DIR)))
override LIMA_LAUNCHDAEMONS_DIR := /Library/LaunchDaemons
endif
LIMA_LAUNCHDAEMONS_DIR ?= /Library/LaunchDaemons
LIMA_AUTOSTART_USER_LABEL_PREFIX = io.lima-vm.autostart.
LIMA_AUTOSTART_SYSTEM_LABEL_PREFIX = io.lima-vm.daemon.
LIMA_AUTOSTART_JOBS = lima_autostart=''; \
	case "$${LIMA_LAUNCHDAEMONS_DIR:-}" in \
	(/*) ;; \
	(*) echo "$@: LIMA_LAUNCHDAEMONS_DIR must be an absolute path (it is a test hook: leave it at /Library/LaunchDaemons)" >&2; exit 1 ;; \
	esac; \
	case "$$LIMA_LAUNCHDAEMONS_DIR" in \
	(*[!ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789/._-]* | */../* | */..) \
		echo "$@: LIMA_LAUNCHDAEMONS_DIR may hold only letters, digits, /, ., _ and -, and no .. component (it is a test hook: leave it at /Library/LaunchDaemons)" >&2; exit 1 ;; \
	esac; \
	lima_launchctl=''; command -v launchctl >/dev/null 2>&1 && lima_launchctl=1; \
	lima_uid="$$(id -u)" || lima_uid=''; \
	for lima_domain in user system; do \
		case "$$lima_domain" in \
		(user) lima_label="$(LIMA_AUTOSTART_USER_LABEL_PREFIX)$$LIMA_INSTANCE"; lima_target="$${lima_uid:+gui/$$lima_uid/$$lima_label}"; \
			lima_plist="$$HOME/Library/LaunchAgents/$$lima_label.plist"; lima_sudo='' ;; \
		(*) lima_label="$(LIMA_AUTOSTART_SYSTEM_LABEL_PREFIX)$$LIMA_INSTANCE"; lima_target="system/$$lima_label"; \
			lima_plist="$${LIMA_LAUNCHDAEMONS_DIR%/}/$$lima_label.plist"; lima_sudo='sudo ' ;; \
		esac; \
		lima_at=" at $$lima_plist"; lima_remove="$${lima_sudo}rm -f $$lima_plist"; lima_then=' && '; \
		case "$$lima_plist" in \
		([!/]* | */../* | */.. | *[!/ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-]*) \
			case "$$lima_domain" in \
			(user) lima_where="~/Library/LaunchAgents/$$lima_label.plist" ;; \
			(*) lima_where="$${LIMA_LAUNCHDAEMONS_DIR%/}/$$lima_label.plist" ;; \
			esac; \
			lima_at=' (its plist'"'"'s path is not shown)'; \
			lima_remove="remove its plist, whose path is not shown: ls $$lima_where names it"; lima_then=', then ' ;; \
		esac; \
		if [ -n "$$lima_launchctl" ] && [ -n "$$lima_target" ] && launchctl print "$$lima_target" </dev/null >/dev/null 2>&1; then \
			lima_autostart=1; \
			echo "$@: $(1): Lima's autostart job $$lima_label is loaded in $${lima_target%/*}: it runs limactl start $$LIMA_INSTANCE --foreground, which can fall back to template:default, a VM that mounts the home directory. Remove it with: limactl autostart disable $$LIMA_INSTANCE (or by hand: $${lima_sudo}launchctl bootout $$lima_target$$lima_then$$lima_remove) (docs/dev-environment.md, Do not let Lima start the VM)" >&2; \
		elif [ -e "$$lima_plist" ] || [ -L "$$lima_plist" ]; then \
			lima_autostart=1; \
			echo "$@: $(1): Lima's autostart job $$lima_label is installed$$lima_at, not loaded now: launchd loads it at the next login or boot, and it runs limactl start $$LIMA_INSTANCE --foreground, which can fall back to template:default, a VM that mounts the home directory. Remove it with: limactl autostart disable $$LIMA_INSTANCE (or by hand: $$lima_remove) (docs/dev-environment.md, Do not let Lima start the VM)" >&2; \
		fi; \
	done

vm-up vm-boot-install: export LIMA_LAUNCHDAEMONS_DIR := $(LIMA_LAUNCHDAEMONS_DIR)
.PHONY: vm-up
vm-up: ## Create or start the Lima VM with only this repository's workspace mounted (VM_CPUS, VM_MEMORY, VM_DISK, VM_SSH_PORT, UBUNTU_MIRROR, UBUNTU_SECURITY_MIRROR on creation)
	$(LIMA_INSTANCE_CHECK)
	@LC_ALL=C; export LC_ALL; \
	whole() { case "$$1" in ([1-9]*) case "$$1" in (*[!0-9]*) return 1;; esac;; (*) return 1;; esac; \
		[ "$${#1}" -le "$$2" ]; }; \
	refuse() { printf 'vm-up: %s=%s is not %s\n' "$$1" "$$2" "$$3" >&2; exit 1; }; \
	[ -z "$$VM_CPUS" ] || whole "$$VM_CPUS" 3 || refuse VM_CPUS "$$VM_CPUS" 'a CPU count (a whole number from 1 to 999)'; \
	[ -z "$$VM_MEMORY" ] || { case "$$VM_MEMORY" in (*GiB) whole "$${VM_MEMORY%GiB}" 5;; (*) false;; esac; } || \
		refuse VM_MEMORY "$$VM_MEMORY" 'a whole size in GiB from 1GiB to 99999GiB, such as 8GiB'; \
	[ -z "$$VM_DISK" ] || { case "$$VM_DISK" in (*GiB) whole "$${VM_DISK%GiB}" 5;; (*) false;; esac; } || \
		refuse VM_DISK "$$VM_DISK" 'a whole size in GiB from 1GiB to 99999GiB, such as 60GiB'; \
	[ -z "$$VM_SSH_PORT" ] || { whole "$$VM_SSH_PORT" 5 && \
		[ "$$VM_SSH_PORT" -ge 1024 ] && [ "$$VM_SSH_PORT" -le 65535 ]; } || \
		refuse VM_SSH_PORT "$$VM_SSH_PORT" 'a port from 1024 to 65535'; \
	[ -z "$$UBUNTU_MIRROR" ] || { case "$$UBUNTU_MIRROR" in (*[!A-Za-z0-9./:_~-]*) false;; \
		(http://[A-Za-z0-9]* | https://[A-Za-z0-9]*) true;; (*) false;; esac; } || \
		refuse UBUNTU_MIRROR "$$UBUNTU_MIRROR" "an http:// or https:// mirror URL with a host, of letters, digits and . - / : _ ~ only, such as http://nl.archive.ubuntu.com/ubuntu"; \
	[ -z "$$UBUNTU_SECURITY_MIRROR" ] || { case "$$UBUNTU_SECURITY_MIRROR" in (*[!A-Za-z0-9./:_~-]*) false;; \
		(http://[A-Za-z0-9]* | https://[A-Za-z0-9]*) true;; (*) false;; esac; } || \
		refuse UBUNTU_SECURITY_MIRROR "$$UBUNTU_SECURITY_MIRROR" "an http:// or https:// mirror URL with a host, of letters, digits and . - / : _ ~ only, such as http://nl.archive.ubuntu.com/ubuntu"; \
	if [ ! -d "$(HOST_WORKSPACE_REPO)" ] || [ ! -e "$(HOST_WORKSPACE_REPO)/.git" ]; then \
		echo "vm-up: WORKSPACE_REPO=$(HOST_WORKSPACE_REPO) is no directory holding .git: set it to the repository's checkout in the workspace the VM mounts (docs/dev-environment.md, The host clone)" >&2; \
		exit 1; \
	fi; \
	entries="$$(ls -A "$(HOST_WORKSPACE)")" || { \
		echo "vm-up: cannot list the workspace $(HOST_WORKSPACE), the parent of WORKSPACE_REPO=$(HOST_WORKSPACE_REPO), so it cannot check that it holds nothing stray" >&2; \
		exit 1; \
	}; \
	stray="$$(printf '%s\n' "$$entries" | while IFS= read -r entry; do \
		case "$$entry" in ('' | "$(HOST_REPO_NAME)" | "$(HOST_REPO_NAME)"-dispatch-* | .DS_Store) ;; (*) printf '%s\n' "$$entry";; esac; \
	done)"; \
	if [ -n "$$stray" ]; then \
		echo "vm-up: the VM mounts $(HOST_WORKSPACE), which must hold only $(HOST_REPO_NAME) and its dispatch worktrees; move these out first:" >&2; \
		echo "$$stray" | sed 's/^/  /' >&2; \
		exit 1; \
	fi; \
	$(call LIMA_AUTOSTART_JOBS,warning); \
	list="$$($(VM_SHELL_ENV) limactl list --quiet)" || { \
		echo "vm-up: could not list the Lima instances, so it cannot tell whether $$LIMA_INSTANCE exists" >&2; \
		exit 1; \
	}; \
	if printf '%s\n' "$$list" | grep -qxF -- "$$LIMA_INSTANCE"; then \
		dir="$${LIMA_HOME:-$$HOME/.lima}/$$LIMA_INSTANCE"; \
		status="$$($(VM_SHELL_ENV) limactl list --format '{{.Status}}' "$$LIMA_INSTANCE")" || { \
			echo "vm-up: could not read the status of the Lima instance $$LIMA_INSTANCE" >&2; \
			exit 1; \
		}; \
		case "$$status" in \
		(Stopped|Running) \
			if [ -L "$$dir/lima.yaml" ] && [ ! -e "$$dir/lima.yaml" ]; then \
				echo "vm-up: the Lima instance $$LIMA_INSTANCE is $$status, but $$dir/lima.yaml is a dangling symlink: it is there, but Lima cannot use it." >&2; \
				echo "  Its disk may be intact: see why with 'limactl list' and 'limactl start --debug $$LIMA_INSTANCE', and fix the link instead of deleting the instance." >&2; \
				echo "  See Troubleshooting: a Broken instance, in docs/dev-environment.md." >&2; \
				exit 1; \
			elif [ ! -f "$$dir/lima.yaml" ]; then \
				echo "vm-up: the Lima instance $$LIMA_INSTANCE is $$status, but $$dir has no lima.yaml:" >&2; \
				echo "  limactl start $$LIMA_INSTANCE would read the name as a template and fall back to template:default, a VM that mounts the home directory." >&2; \
				echo "  See Troubleshooting: a Broken instance, in docs/dev-environment.md." >&2; \
				exit 1; \
			fi; \
			$(if $(VM_RESOURCES_SET),echo "vm-up: warning: $(VM_RESOURCES_SET) apply only when the VM is created; $$LIMA_INSTANCE exists and starts as it is: an existing VM is never resized (stop it and resize it with limactl edit, or rebuild it with make vm-delete and make vm-create)" >&2;) \
			$(VM_START_ENV) $(VM_SHELL_ENV) limactl shell --start --workdir / "$$LIMA_INSTANCE" true;; \
		(Broken) \
			if [ -e "$$dir/lima.yaml" ] || [ -L "$$dir/lima.yaml" ]; then \
				echo "vm-up: the Lima instance $$LIMA_INSTANCE is Broken although $$dir/lima.yaml is there: it is broken for another reason, such as a lima.yaml Lima cannot load." >&2; \
				echo "  Its disk may be intact: see why with 'limactl list' and 'limactl start --debug $$LIMA_INSTANCE', and fix the cause instead of deleting the instance." >&2; \
				echo "  See Troubleshooting: a Broken instance, in docs/dev-environment.md." >&2; \
				exit 1; \
			fi; \
			echo "vm-up: the Lima instance $$LIMA_INSTANCE is Broken: $$dir has no lima.yaml, and starting it would create a default VM that mounts the home directory" >&2; \
			echo "  Remove $$dir by hand once no limactl job uses it; make vm-delete cannot, as limactl delete --force refuses a directory without lima.yaml." >&2; \
			echo "  A launchd job running limactl start may recreate it through its log paths; look for one with" >&2; \
			echo "  'launchctl print system | grep -i lima' and in ~/Library/LaunchAgents and /Library/LaunchDaemons, and unload it first." >&2; \
			echo "  See Troubleshooting: a Broken instance, in docs/dev-environment.md." >&2; \
			exit 1;; \
		(*) \
			echo "vm-up: the Lima instance $$LIMA_INSTANCE has the status '$$status'; vm-up starts only a Stopped or Running instance" >&2; \
			exit 1;; \
		esac; \
	else \
		$(VM_START_ENV) $(VM_SHELL_ENV) limactl start --name="$$LIMA_INSTANCE" --mount-only "$(HOST_WORKSPACE):w" --tty=false \
			$${VM_CPUS:+--cpus="$$VM_CPUS"} $${VM_MEMORY:+--memory="$${VM_MEMORY%GiB}"} \
			$${VM_DISK:+--disk="$${VM_DISK%GiB}"} $${VM_SSH_PORT:+--ssh-port="$$VM_SSH_PORT"} \
			$${UBUNTU_MIRROR:+--set=".param.ubuntuMirror=\"$$UBUNTU_MIRROR\""} \
			$${UBUNTU_SECURITY_MIRROR:+--set=".param.ubuntuSecurityMirror=\"$$UBUNTU_SECURITY_MIRROR\""} dev/lima.yaml; \
	fi && $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" \
		git -C "$(HOST_WORKSPACE_REPO)" config core.hooksPath .githooks

.PHONY: vm-shell
vm-shell: ## Open a shell in the VM at the workspace's checkout, WORKSPACE_REPO (host clone)
	$(LIMA_INSTANCE_CHECK)
	$(VM_SHELL_ENV) limactl shell --workdir "$(HOST_WORKSPACE_REPO)" "$$LIMA_INSTANCE"

# The entries of VM_ENV, one word per line, as N:name: commas, spaces, tabs and newlines separate them, a run of
# separators counts once, and N is the entry's 1-based place among the words of VM_ENV as typed, a name listed
# twice counted at every place (issue #304). A name listed twice is listed once, at its first place. vm-env-check
# and the write step split the same way, so they count the same names. A loop over it takes the entry's place
# into $$i and the name into $$name (vm_env_entry); the place's colon is the first one, so ${entry#*:} keeps any
# colon of the name itself. Each recipe reads VM_ENV from its environment ("$$VM_ENV"), never pasted into its own
# text, and splits it with globbing off. vm-env-check refuses any character but those of names, commas and spaces
# before it splits the list; the write step, which make -i runs anyway, refuses each name that is not a variable
# name (vm_env_refuse). So no quote, `$` or glob in VM_ENV ever reaches a shell as code.
vm_env_names = $$(printf '%s\n' "$$VM_ENV" | tr ', \t\n' '\n\n\n\n' | awk 'NF { n++; if (!seen[$$0]++) print n ":" $$0 }')
vm_env_entry = i="$${entry%%:*}"; name="$${entry\#*:}"
# How a message names the entry $$name at place $$i of VM_ENV (vm_env_names), in $$label (issue #268 L1): the
# entry itself only when it is an upper-case variable name (^[A-Z_][A-Z0-9_]*$), the shape of every credential
# name; anything else may be a credential pasted where a name goes, so only its position is given. A value of
# that shape can be a key itself (an AWS access key ID, AKIA or ASIA and 16 upper-case letters and digits), so an
# entry that is not set and is 16 characters or longer with no underscore, which covers that shape and no
# variable name anyone types, is hidden too (issue #305); a set variable and every documented credential name,
# which all hold an underscore, are still shown. Its printenv only tests the value for emptiness, never keeps or
# prints it. The letters are spelled out, as a range such as [A-Z] can match lower-case letters in some shells'
# locales. It sets $$ehidden for a hidden entry and clears it for a shown one, so a message about that one entry
# says why, $(vm_env_entry_why), only when it hides the entry. A message listing several entries sets $$hidden
# only when it lists a hidden one, and says why once, after its list: $(vm_env_hidden_why).
# vm_env_not_upper is the case pattern of every name that is not of that upper-case shape, the one rule
# vm_env_label and vm-env's kept line both name by.
vm_env_upper = ABCDEFGHIJKLMNOPQRSTUVWXYZ
vm_env_not_upper = [!$(vm_env_upper)_]* | *[!$(vm_env_upper)0123456789_]*
vm_env_label = case "$$name" in ($(vm_env_not_upper)) ehidden=1;; \
	(*_*) ehidden=;; \
	(????????????????*) if [ -n "$$(printenv "$$name")" ]; then ehidden=; else ehidden=1; fi;; \
	(*) ehidden=;; esac; \
	if [ -n "$$ehidden" ]; then label="VM_ENV entry $$i (entry $$i is not shown)"; else label="$$name"; fi
vm_env_hidden_why = $${hidden:+ It may be a credential typed by mistake.}
vm_env_entry_why = $${ehidden:+ It may be a credential typed by mistake.}
# The refusals of a name for what it is, shared by vm-env-check and vm-env's write step, which runs it before it
# reads the name's value, so make -i, which runs the write step although vm-env-check failed, cannot copy a
# refused name into the VM (issue #268 L2): an agents App variable, a 1Password variable (any name starting with
# OP_, PRD #730 M1), a GitHub token (github_token_names below) or no variable name. Each names the entry by $$label
# (vm_env_label, which it runs first), so a refused entry that may be a credential is never printed, and exits 1.
# The GitHub-token refusal adds no $(vm_env_entry_why): its names are literal upper-case names, which are always
# shown, never hidden.
vm_env_refuse = $(vm_env_label); \
	case "$$name" in (SHIFT2EU_AGENTS_APP_*) \
		echo "vm-env: refusing $$label: the agents App's key and its path never enter the VM; make agents-token writes its tokens there.$(vm_env_entry_why) Nothing was written." >&2; \
		exit 1;; esac; \
	case "$$name" in (OP_*) \
		echo "vm-env: refusing $$label: a 1Password variable (OP_*) never enters the VM: the service account's token reads every item of its vault from any machine until it is rotated (its value is not shown).$(vm_env_entry_why) Nothing was written." >&2; \
		exit 1;; esac; \
	case "$$name" in ($(github_token_names)) \
		echo "vm-env: refusing $$label: a GitHub token never enters the VM; the agents' only GitHub credential is the agents App's token, which make agents-token writes there (its value is not shown). Nothing was written." >&2; \
		exit 1;; esac; \
	case "$$name" in ([!A-Za-z_]* | *[!A-Za-z0-9_]*) \
		echo "vm-env: refusing $$label: not a variable name.$(vm_env_entry_why) Nothing was written." >&2; \
		exit 1;; esac
# Only a VM_ENV on the make command line merges (make vm-create hands it to its sub-make the same way); the
# default, an exported VM_ENV, make -e and override all replace, so a VM_ENV left in a .envrc cannot keep a
# stale credential.
vm_env_mode = $(if $(filter command line,$(origin VM_ENV)),merge,replace)
# The variables a GitHub token can arrive in (the two gh reads and their GitHub Enterprise spellings), as one
# alternation that serves both as a shell case pattern and as an extended regular expression. None is a
# credential of the agents (PRD #161 milestone 3): vm-env-check refuses them in VM_ENV, and a merge drops a
# stale line of theirs from the VM's daemon.env instead of keeping it.
github_token_names = GITHUB_TOKEN|GH_TOKEN|GH_ENTERPRISE_TOKEN|GITHUB_ENTERPRISE_TOKEN
# Sets $$ref when $$value is an unresolved 1Password secret reference: it starts with op:// in any letter case,
# after any leading white space (PRD #730 M1, AC1b). `op run` may leave the reference itself in a variable it
# could not resolve (1Password's documentation does not say), and the VM would then get the reference instead of
# a credential. A value that holds op:// later on is no reference. It only tests the value, never prints it.
vm_env_reference = ref=; v="$$value"; \
	while :; do case "$$v" in ([[:space:]]*) v="$${v\#?}";; (*) break;; esac; done; \
	case "$$v" in ([Oo][Pp]://*) ref=1;; esac; v=
# The refusal's hint for an unresolved reference, after the names: what failed and the two commands that show what
# 1Password answered.
vm_env_reference_hint = The switch script's op run did not resolve it: read op run's own error, check the service account's token with op user get --me and its limits with op service-account ratelimit.
# A daemon.env line a merge keeps: a plain NAME=value assignment, nothing the login shell would run.
vm_env_safe_line = ^[A-Za-z_][A-Za-z0-9_]*=[A-Za-z0-9._~+/=-]*\$$

# vm-env-check is vm-env's host-side check, shared by vm-env (its prerequisite) and vm-create (its first step):
# it refuses a VM_ENV holding anything but names, commas and spaces, and an empty one, then checks every name
# and refuses, without calling limactl at all, unless each one is set, not empty and no unresolved 1Password
# reference (vm_env_reference, PRD #730 M1): a locked macOS login Keychain in an SSH session, an unloaded
# direnv .envrc or a failed `op run` must never wipe the credentials the VM has (issue
# #234), nor leave a VM that make vm-create created and provisioned only to stop at vm-env (issue #258). It
# checks VM_ENV the way vm-env reads it: from its environment, never expanded by make, so the refusal of a bad
# VM_ENV never shows its value, which may be a credential typed by mistake. A per-name refusal names an entry
# only when it is an upper-case variable name and not an unset key shape, and any other entry by its place in
# VM_ENV as typed alone (vm_env_label, vm_env_names; issues #268 L1, #304, #305). printenv is only ever handed a
# variable name: make -i runs the not-set loop although the per-entry refusal failed, and printenv's option error
# would print an entry starting with a dash whole, so the loop counts an entry that is no variable name as not set
# without calling printenv (vm_env_label's own printenv sees upper-case names only, the write step's only names
# vm_env_refuse let through).
.PHONY: vm-env-check
vm-env-check: export VM_ENV := $(value VM_ENV)
vm-env-check: ## Check the VM_ENV credentials on the host, as vm-env and vm-create do first (calls no limactl)
	@case "$$VM_ENV" in (*[!A-Za-z0-9_,\ ]*) \
		echo "vm-env: refusing VM_ENV: it may hold only variable names, commas and spaces. Its value is not shown, as it may hold a credential typed by mistake. Nothing was written." >&2; \
		exit 1;; esac; \
	[ -n "$(vm_env_names)" ] || { \
		echo "vm-env: VM_ENV is empty and names no credential. Nothing was written: name at least one, e.g. make vm-env VM_ENV=DEEPSEEK_API_KEY" >&2; \
		exit 1; }
	@set -f; for entry in $(vm_env_names); do \
		$(vm_env_entry); $(vm_env_refuse); \
	done
	@set -f; missing=''; unresolved=''; hidden=; uhidden=; \
	for entry in $(vm_env_names); do \
		$(vm_env_entry); $(vm_env_label); \
		case "$$name" in ([!A-Za-z_]* | *[!A-Za-z0-9_]*) value=;; (*) value="$$(printenv "$$name")";; esac; \
		[ -n "$$value" ] || { missing="$$missing $$label"; [ -z "$$ehidden" ] || hidden=1; }; \
		$(vm_env_reference); value=; \
		[ -z "$$ref" ] || { unresolved="$$unresolved $$label"; [ -z "$$ehidden" ] || uhidden=1; }; \
	done; \
	if [ -n "$$unresolved" ]; then \
		echo "vm-env: an unresolved 1Password reference (op://...) instead of a value:$$unresolved (the reference is not shown).$${uhidden:+ It may be a credential typed by mistake.} Nothing was written: the VM's daemon.env is unchanged." >&2; \
		echo "  $(vm_env_reference_hint)" >&2; \
	fi; \
	if [ -n "$$missing" ]; then \
		echo "vm-env: not set or empty:$$missing.$(vm_env_hidden_why) Nothing was written: the VM's daemon.env is unchanged." >&2; \
		echo "  1. If your credentials come from the macOS login Keychain, an SSH session has it locked: run" >&2; \
		echo "     security unlock-keychain ~/Library/Keychains/login.keychain-db (it asks for the account password)." >&2; \
		echo "  2. If they come from 1Password, through the switch script's op run, that run failed or resolved them to" >&2; \
		echo "     nothing: read op run's own error, check the service account's token with op user get --me and its" >&2; \
		echo "     limits with op service-account ratelimit. The VM's credentials are unchanged meanwhile." >&2; \
		echo "  3. Run cd ~ && cd $(REPO_ROOT) so direnv reads the host clone's .envrc again. On any host, check that" >&2; \
		echo "     the .envrc exists, sets them and is allowed (direnv allow), or export the variables yourself." >&2; \
		echo "  4. Re-run make vm-env (or the target that ran it, e.g. make vm-create)." >&2; \
		echo "  To copy only some of them on purpose, name them in VM_ENV: make vm-env VM_ENV=DEEPSEEK_API_KEY keeps the others." >&2; \
	fi; \
	[ -z "$$missing$$unresolved" ]

# vm-env runs vm-env-check first and writes nothing unless it passes. Only a VM_ENV on the make command line
# merges; an exported VM_ENV replaces like the default, so a VM_ENV left in a .envrc cannot keep a stale
# credential. A replace writes the VM's whole daemon.env with exactly those lines, so a stale line (an old
# ANTHROPIC_API_KEY) is removed. A merge replaces the lines of the names in VM_ENV and keeps the other plain
# NAME=value lines, so `make vm-env VM_ENV=DEEPSEEK_API_KEY` replaces only DEEPSEEK_API_KEY; it drops every other line (a command, a
# comment, a value the shell would expand) with a warning that says how many (never their content); it does not
# keep blank lines either, and does not count them in that warning, as they held nothing (issue #259), and
# prints the names (never the values) of the lines it kept. Either mode removes a GitHub token line
# (one of github_token_names above) and names the variable on stderr, never its value, saying to revoke that token:
# every agent in the VM could read it. The name is read in two ways, by the line's kind (vm_env_safe_line, the
# only lines a merge keeps). A plain line is read from the line start only (^GITHUB_TOKEN=), so a kept line whose
# value spells abc/GITHUB_TOKEN=y is never named, as no removal may be claimed that did not happen (issue #746).
# Every other line is dropped by both modes, so it is read broadly: the name anywhere after the line start or a
# character no name holds, then an optional subscript, white space and an = or += (`GITHUB_TOKEN = x`,
# `GH_TOKEN+=x`, `GH_TOKEN[0]=x`, a leading tab, `declare -rx GH_TOKEN=x`,
# `typeset -x`, `export A=1 GH_TOKEN=x`, `export --`, `X=1 GITHUB_TOKEN=x`, `local`), never MY_GITHUB_TOKEN: no
# fixed list of prefixes can follow every shape a shell or a hand edit writes, and the read prints only the
# literal names of github_token_names, never a piece of the line, and every one a line assigns (export
# GITHUB_TOKEN=a GH_TOKEN=b names both). So the line of a hand-edited value that spans lines, or a comment line
# (# GITHUB_TOKEN=...), may still be named: the name is a fixed literal, so no value is printed, and a removal
# may be claimed for a variable never set, the safe direction. A replace reads the file the same way
# though it removes every line: a plain line that only spells a name in its value holds no such variable, so
# naming it would send the maintainer to revoke a token the VM never had. Either mode also removes every line of
# a 1Password variable, any name starting with OP_ (the service account's token and any name a later CLI adds;
# not OPX_ or MY_OP_), and names each removed variable on stderr, never its value, saying to rotate the service
# account's token (PRD #730 M1, AC2). That name is read the same two ways: a plain line from the line start only
# (^OP_X=...), so a kept line whose value spells abc/OP_x=y is never named; any other line only behind a
# declaration prefix: white space, then at most one export, declare, typeset, readonly or local with its
# options, then the name (export OP_X=..., an indented OP_X=..., declare -rx OP_X=..., typeset -x OP_X=...,
# readonly OP_X=..., OP_X = ...), as an OP_ name is no literal of a fixed list and any other text may be a
# value, a line of a value that spans lines (X="first, then -OP_abc="), whose fragment from inside the line
# must never reach the output. A line of a multi-line value that itself begins like an OP_ assignment
# (optionally behind a declaration word) is named like one, as no reader can tell it from a real assignment;
# the printed text is limited to OP_[A-Za-z0-9_]*, and vm-env itself never writes such a file. Every other
# dropped line that spells an OP_ assignment anywhere (export A=1 OP_X=y, A=1 OP_X=y, OP_X+=y, OP_X[0]=y,
# such a continuation line) sets a nameless marker (vm-env-op-suspect), and the host prints the
# rotate warning once without a name, unless a named one already gave it; no part of the line is shown. The
# values travel on standard input, never on a
# command line (only the mode does), and the file is written to a temporary file beside daemon.env and moved
# into place, mode 0600, so a failure never leaves half a file; a trap removes the temporary file if the
# VM-side shell is interrupted, and a leftover of a killed run (a regular file) older than a minute or two (find
# rounds -mmin) is removed by the next vm-env: a fresh one may be a concurrent run's (concurrent vm-env runs are
# not supported beyond that). Either mode refuses, before it writes anything, a daemon.env that is not a regular
# file or is a symlink (the move would write into a directory or replace the link; issue #259), and checks that
# again right before the move to narrow the window between the check and mv (mv -T would close it, but the
# tests' fake limactl runs this script on the host, which may be macOS without GNU mv). The small window left is
# accepted: only the VM user's own account can race it, and that account can read daemon.env anyway. It also
# refuses a daemon.env that exists but cannot be read, as it could not check it for a GitHub token; the token
# read's two greps (the plain lines and the others, read straight from the file, not through a pipeline) and a
# merge's line count accept only status 1 (no match), so a
# read error is never taken for an empty file. Their status-2 branch is defence in depth: the -r pre-check
# refuses an unreadable file first, so it is reached only if the file turns unreadable between the two, a race
# no fake reaches deterministically. The write step refuses itself, before it calls limactl, a VM_ENV that
# names nothing, every name vm-env-check refuses for what it is (vm_env_refuse, the same shell code) and an
# unset or empty credential, so make -i, which runs it although vm-env-check failed, can neither wipe the VM's
# daemon.env nor copy a GitHub token or the agents App's key into it (issue #268 L2); its messages name an
# entry the way vm-env-check does (vm_env_label), splitting and counting VM_ENV as it does (vm_env_names, so a tab
# or newline is a separator under make -i too; issue #304). It never re-runs vm-env-check through $(MAKE): make -i
# would pass -i to that sub-make too. Its success line names the entries it wrote by the same rule (vm_env_label,
# issue #306): an entry it may not print is still written, and only the line gives it by position, saying why once.
# A merge's kept line follows the same naming rule: it names each kept upper-case name (vm_env_not_upper) and gives
# every other kept name as a count only (`FAKE_ONE and 1 other name not shown`, `2 names not shown`); those
# lines are still kept in daemon.env, and their names reach no output.
.PHONY: vm-env
vm-env: export VM_ENV := $(value VM_ENV)
vm-env: vm-env-check ## Copy the VM_ENV credentials from your shell into the VM (refuses if one is missing)
	$(LIMA_INSTANCE_CHECK)
	@set -f; env_file="$$([ -n "$(vm_env_names)" ] || { \
		echo "vm-env: VM_ENV is empty and names no credential. Nothing was written: the VM's daemon.env is unchanged." >&2; exit 1; }; \
	for entry in $(vm_env_names); do \
		$(vm_env_entry); $(vm_env_refuse); \
		value="$$(printenv "$$name")"; \
		[ -n "$$value" ] || { echo "vm-env: $$label is not set or empty.$(vm_env_entry_why) Nothing was written: the VM's daemon.env is unchanged." >&2; exit 1; }; \
		$(vm_env_reference); [ -z "$$ref" ] || { echo "vm-env: $$label holds an unresolved 1Password reference (op://...) instead of a value (the reference is not shown).$(vm_env_entry_why) Nothing was written: the VM's daemon.env is unchanged. $(vm_env_reference_hint)" >&2; exit 1; }; \
		case "$$value" in (*[!A-Za-z0-9._~+/=-]*) echo "vm-env: $$label has unsupported characters.$(vm_env_entry_why) Nothing was written." >&2; exit 1;; esac; \
		printf '%s=%s\n' "$$name" "$$value"; \
	done)" && out="$$(printf '%s\n' "$$env_file" | $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" \
		sh -c 'umask 077 && LC_ALL=C && export LC_ALL && d="$$HOME/.config/dot-agent-deck" && f="$$d/daemon.env" && \
		t= && trap "rm -f \"\$$t\"" EXIT && trap "exit 1" HUP INT TERM && \
		unreadable() { echo "vm-env: cannot read ~/.config/dot-agent-deck/daemon.env in the VM, so it cannot check the file for a GitHub token to warn about (nor a merge keep its lines). Nothing was written: make it readable by the VM user (chmod 600) and run make vm-env again." >&2; exit 1; } && \
		notregular() { echo "vm-env: ~/.config/dot-agent-deck/daemon.env in the VM is not a regular file (a directory or a symlink), so moving the new file into place would write into it or replace it. Nothing was written: make it a regular file, or remove it, and run make vm-env again." >&2; exit 1; } && \
		mkdir -p "$$d" && if [ -L "$$f" ] || { [ -e "$$f" ] && ! [ -f "$$f" ]; }; then notregular; fi && \
		if [ -e "$$f" ] && ! [ -r "$$f" ]; then unreadable; fi && \
		find "$$d" -maxdepth 1 -type f -name ".daemon.env.??????" -mmin +1 -exec rm -f {} + && \
		new="$$(cat)" && safe="$(vm_env_safe_line)" && \
		names="$$(printf "%s\n" "$$new" | sed -n "s/=.*//p" | paste -sd "|" -)" && \
		removed= && opremoved= && opsuspect= && plain= && if [ -f "$$f" ]; then \
			plain=$$(grep -a -E "$$safe" "$$f") || [ "$$?" -eq 1 ] || unreadable; \
			other=$$(grep -a -v -E "$$safe" "$$f") || [ "$$?" -eq 1 ] || unreadable; \
			found=$$(printf "%s\n" "$$plain" | sed -n -E "s/^($(github_token_names))=.*/\1/p" && \
				printf "%s\n" "$$other" | grep -a -o -E "(^|[^A-Za-z0-9_])($(github_token_names))(\[[^]]*\])?[[:space:]]*\+?=" | \
					sed -n -E "s/^[^A-Za-z0-9_]?($(github_token_names))(\[[^]]*\])?[[:space:]]*\+?=\$$/\1/p") || exit 1; \
			removed=$$(printf "%s\n" "$$found" | sort -u | paste -sd " " -) || exit 1; \
			opfound=$$(printf "%s\n" "$$plain" | sed -n -E "s/^(OP_[A-Za-z0-9_]*)=.*/\1/p" && \
				printf "%s\n" "$$other" | sed -n -E "s/^[[:space:]]*((export|declare|typeset|readonly|local)([[:space:]]+-[A-Za-z-]*)*[[:space:]]+)?(OP_[A-Za-z0-9_]*)[[:space:]]*=.*/\4/p") || exit 1; \
			opremoved=$$(printf "%s\n" "$$opfound" | sort -u | paste -sd " " -) || exit 1; \
			if printf "%s\n" "$$other" | grep -a -q -E "(^|[^A-Za-z0-9_])OP_[A-Za-z0-9_]*(\[[^]]*\])?[[:space:]]*\+?="; then opsuspect=1; fi; fi && \
		dropped=0 && kept= && if [ "$$1" = merge ] && [ -f "$$f" ]; then \
			total=$$(grep -a -c . "$$f") || [ "$$?" -eq 1 ] || unreadable; \
			nplain=$$(printf "%s" "$$plain" | grep -a -c .) || [ "$$?" -eq 1 ] || exit 1; \
			dropped=$$(( total - nplain )); \
			kept=$$(printf "%s\n" "$$plain" | grep -a -v -E "^($$names|$(github_token_names)|OP_[A-Za-z0-9_]*)=") || [ "$$?" -eq 1 ] || exit 1; fi && \
		t="$$(mktemp "$$d/.daemon.env.XXXXXX")" && \
		{ if [ -n "$$kept" ]; then printf "%s\n" "$$kept"; fi && printf "%s\n" "$$new"; } > "$$t" && \
		chmod 600 "$$t" && if [ -L "$$f" ] || { [ -e "$$f" ] && ! [ -f "$$f" ]; }; then notregular; fi && \
		mv "$$t" "$$f" && t= && trap - EXIT HUP INT TERM && \
		if [ "$$1" = merge ]; then printf "vm-env-dropped:%s\n" "$$dropped" && \
			printf "vm-env-kept:%s\n" "$$(sed -n "s/^\([A-Za-z_][A-Za-z0-9_]*\)=.*/\1/p" "$$f" | grep -v -E "^($$names)\$$" | paste -sd " " -)"; fi && \
		if [ -n "$$removed" ]; then printf "vm-env-removed:%s\n" "$$removed"; fi && \
		if [ -n "$$opremoved" ]; then printf "vm-env-op-removed:%s\n" "$$opremoved"; fi && \
		if [ -n "$$opsuspect" ]; then printf "vm-env-op-suspect:1\n"; fi' sh $(vm_env_mode))" && \
	written= && hidden= && for entry in $(vm_env_names); do \
		$(vm_env_entry); $(vm_env_label); written="$$written $$label"; [ -z "$$ehidden" ] || hidden=1; \
	done && \
	echo "vm-env:$$written written to ~/.config/dot-agent-deck/daemon.env in the VM, $(if $(filter replace,$(vm_env_mode)),replacing the whole file,its other lines kept); 'make deck-restart' applies it to a running deck.$(vm_env_hidden_why)" && \
	dropped="$$(printf '%s\n' "$$out" | sed -n 's/^vm-env-dropped:\([0-9][0-9]*\)$$/\1/p')" && \
	if [ -n "$$dropped" ] && [ "$$dropped" -gt 0 ]; then \
		echo "vm-env: warning: dropped $$dropped line(s) of the VM's daemon.env that were not plain NAME=value assignments (their content is not shown)" >&2; fi && \
	kept="$$(printf '%s\n' "$$out" | sed -n 's/^vm-env-kept:\([A-Za-z0-9_ ]*\)$$/\1/p')" && \
	kshown= && khidden=0 && for k in $$kept; do \
		case "$$k" in ($(vm_env_not_upper)) khidden=$$((khidden + 1));; \
		(*) kshown="$$kshown $$k";; esac; \
	done && if [ "$$khidden" -eq 1 ]; then kword=name; else kword=names; fi && \
	if [ -n "$$kshown" ] && [ "$$khidden" -gt 0 ]; then echo "vm-env: kept (unchanged):$$kshown and $$khidden other $$kword not shown"; \
	elif [ -n "$$kshown" ]; then echo "vm-env: kept (unchanged):$$kshown"; \
	elif [ "$$khidden" -gt 0 ]; then echo "vm-env: kept (unchanged): $$khidden $$kword not shown"; fi && \
	removed="$$(printf '%s\n' "$$out" | sed -n 's/^vm-env-removed:\([A-Z_ ]*\)$$/\1/p')" && \
	if [ -n "$$removed" ]; then \
		echo "vm-env: warning: removed $$removed from the VM's daemon.env: every agent in the VM could read it, so revoke that token at GitHub (its value is not shown)" >&2; fi && \
	opremoved="$$(printf '%s\n' "$$out" | sed -n 's/^vm-env-op-removed:\(OP_[A-Za-z0-9_ ]*\)$$/\1/p')" && \
	if [ -n "$$opremoved" ]; then \
		echo "vm-env: warning: removed $$opremoved from the VM's daemon.env: a 1Password variable never enters the VM and every agent in the VM could read it, so rotate the service account's token (its value is not shown)" >&2; \
	elif printf '%s\n' "$$out" | grep -q -x 'vm-env-op-suspect:1'; then \
		echo "vm-env: warning: removed a line that assigns a 1Password variable (OP_*) from the VM's daemon.env: a 1Password variable never enters the VM and every agent in the VM could read it, so rotate the service account's token (the line's name and value are not shown)" >&2; fi

.PHONY: vm-claude-settings
vm-claude-settings: ## Merge dev/claude-user-settings.json into Claude Code's user settings in the VM
	$(LIMA_INSTANCE_CHECK)
	$(VM_SHELL_ENV) limactl shell --workdir "$(HOST_WORKSPACE_REPO)" "$$LIMA_INSTANCE" dev/claude-settings.sh "$(HOST_WORKSPACE)"

# A login shell (bash -l), because only a login shell loads the credentials vm-env wrote
# (/etc/profile.d/shift2eu.sh). Safe to run again: it changes only what is not set up yet, and the theme
# when CLAUDE_THEME differs. Run it before make deck (docs/dev-environment.md, What make vm-init does).
.PHONY: vm-init
vm-init: ## Once-only VM setup after vm-env and vm-claude-settings: Claude Code first run, git identity, credential checks, deck command, daemon service
	$(LIMA_INSTANCE_CHECK)
	$(VM_SHELL_ENV) limactl shell --workdir "$(HOST_WORKSPACE_REPO)" "$$LIMA_INSTANCE" bash -l dev/vm-init.sh \
		"$(HOST_WORKSPACE)" "$(HOST_WORKSPACE_REPO)" "$(GIT_USER_NAME)" "$(GIT_USER_EMAIL)" "$(CLAUDE_THEME)"

# One target at a time, in order, even under make -j. vm-env-check runs first, before vm-up and any limactl
# call, so a missing credential or a VM_ENV vm-env would refuse creates nothing (issue #258). Each sub-make
# gets a command-line VM_ENV the same way (through MAKEFLAGS), so it is checked as vm-env then reads it.
# When the check refuses, vm-create says on stderr that it created nothing, after vm-env's own messages.
.PHONY: vm-create
vm-create: ## Create and set up the VM, ready for make deck: vm-env-check, vm-up (VM_CPUS, ... pass through), vm-env, vm-claude-settings, vm-init
	$(LIMA_INSTANCE_CHECK)
	@$(MAKE) vm-env-check || { echo "vm-create: nothing was created: the credential check runs before the VM is created" >&2; exit 1; }
	$(MAKE) vm-up
	$(MAKE) vm-env
	$(MAKE) vm-claude-settings
	$(MAKE) vm-init

# Where make agents-token-refresh-start keeps the pid and the log of the agents App token refresh, and the
# refresh its lock, one set per VM instance: on the Mac, outside the workspace (ADR 0031).
AGENTS_TOKEN_STATE = $${XDG_STATE_HOME:-$${HOME:?set HOME}/.local/state}/shift2eu

# $(call AGENTS_TOKEN_READ_PID,"$$path") prints what a pid entry of that state directory holds, or nothing,
# the way read_pid in dev/agents-app-token.sh reads one: only a regular file that is no symlink, and at most
# 32 bytes of it. The directory is on the Mac and anything may have been put in it, and a cat of a FIFO
# nobody writes to blocks for ever (issue #335). An entry that is no regular file reads as empty.
AGENTS_TOKEN_READ_PID = { [ -f $(1) ] && [ ! -L $(1) ] && head -c 32 $(1) 2>/dev/null || true; }

# The token targets run on the Mac with the App's key in reach. Like every host target they run only from the
# host clone, whose own direnv .envrc holds the three SHIFT2EU_AGENTS_APP_* variables, and make refuses them
# elsewhere (HOST_TARGETS above; docs/dev-environment.md, The host clone). Their recipes use only limactl
# and LIMA_INSTANCE, not WORKSPACE_REPO, but like every host target they refuse to run without it (the
# host-clone refusal). The host clone does not put the key out of reach of code that runs as you: what
# remains open is issue #227's part 2 (ADR 0031, Consequences).
# Like dev/protect-main-check.sh and dev/shellcheck.sh, their scripts run by path and shebang, with no
# explicit interpreter (issue #242): both are executable (100755) in git.
#
# Account mode (issue #227 part 2, ADR 0031's and ADR 0034's updates of 2026-11-19): with SHIFT2EU_AGENTS_ACCOUNT
# set in the host clone's .envrc, the App's key is the separate account's (/Users/<account>/.config/shift2eu),
# out of the maintainer's reach, and the refresh runs as that account's LaunchDaemon, from the account's own clone
# (/Users/<account>/shift2eu-host), writing the token into the VM over its pinned SSH port
# (SHIFT2EU_AGENTS_VM_SSH_PORT; SHIFT2EU_AGENTS_VM_SSH_USER, default id -un). Then agents-token,
# agents-token-refresh and agents-token-refresh-start refuse before they run anything (the maintainer cannot
# mint), agents-token-refresh-install renders the plist as the account with the account's generator, and every
# account-mode target that runs sudo ends with sudo -k, on success and on failure. Without it, the
# single-account mode below is unchanged: the fallback until the maintainer has switched.

# AGENTS_ACCOUNT_CHECK sets account to SHIFT2EU_AGENTS_ACCOUNT (empty: single-account mode) and refuses a name that
# does not begin with a letter or _ (so no -, ., .. or digit first), holds anything but letters, digits, ., _ and
# -, or is root or the maintainer's own (id -un): it becomes part of root's commands and the job's paths. It never
# shows the value it refuses. Before any sudo it checks the account's kind (issue #227 part 2, the security audit's
# second pass): dscl must read a UniqueID from 1 to 499 (a hidden role account; macOS gives a login account 500 and
# above), and dseditgroup must answer its explicit negative, a non-zero status with an answer that begins "no ":
# the admin check fails closed, so an exit 0, a yes, an error without an answer or a missing dseditgroup refuses
# the account. A refusal names the check, never the value. In account mode a SHIFT2EU_AGENTS_APP_KEY_FILE still
# set gets a warning: the account's key is the derived path.
#
# Its parts: AGENTS_ACCOUNT_NAME_CHECK refuses a bad name, AGENTS_ACCOUNT_KIND sets kind to what is wrong with the
# account's kind (empty: a hidden role account, or single-account mode) and AGENTS_ACCOUNT_KEY_FILE_WARNING warns
# about the key file. agents-token-refresh-uninstall, the kill switch, runs them with AGENTS_ACCOUNT_KIND_WARNING in
# place of the refusal: a job loaded for an account that is no role account must still be removable.
AGENTS_ACCOUNT_CHECK = $(AGENTS_ACCOUNT_NAME_CHECK); $(AGENTS_ACCOUNT_KIND); \
	if [ -n "$$kind" ]; then echo "$@: $$kind" >&2; exit 1; fi; \
	$(AGENTS_ACCOUNT_KEY_FILE_WARNING)
AGENTS_ACCOUNT_KIND_WARNING = if [ -n "$$kind" ]; then \
		echo "$@: warning: $$kind; booting the job out anyway, so it stops whatever the account is" >&2; \
	fi
AGENTS_ACCOUNT_NAME_CHECK = account="$${SHIFT2EU_AGENTS_ACCOUNT:-}"; \
	if [ -n "$$account" ]; then \
		case "$$account" in \
		[!ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_]* | *[!ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-]*) \
			echo "$@: SHIFT2EU_AGENTS_ACCOUNT must be letters, digits, ., _ and -, beginning with a letter or _: it becomes part of root's commands and the job's paths (its value is not shown; docs/dev-environment.md, The agents App)" >&2; exit 1 ;; \
		esac; \
		if [ "$$account" = root ] || [ "$$account" = "$$(id -un)" ]; then \
			echo "$@: SHIFT2EU_AGENTS_ACCOUNT must name the separate account that holds the App's key, never root or your own account (docs/dev-environment.md, The agents App)" >&2; exit 1; \
		fi; \
	fi
AGENTS_ACCOUNT_KIND = kind=""; \
	if [ -n "$$account" ]; then \
		if ! account_uid="$$(dscl . -read "/Users/$$account" UniqueID 2>/dev/null)"; then \
			kind="dscl cannot read the UniqueID of the account SHIFT2EU_AGENTS_ACCOUNT names: create the hidden role account first (docs/dev-environment.md, The agents App)"; \
		else \
			account_uid="$$(printf '%s\n' "$$account_uid" | sed -n 's/^UniqueID:[[:space:]]*\([0123456789][0123456789]*\)[[:space:]]*$$/\1/p' | head -n 1)"; \
			case "$$account_uid" in \
			'' | 0* | ????*) \
				kind="the account SHIFT2EU_AGENTS_ACCOUNT names has no UniqueID from 1 to 499 (dscl), so it is no hidden role account: a login account's key is in the maintainer's reach (docs/dev-environment.md, The agents App)" ;; \
			*) \
				if [ "$$account_uid" -ge 500 ]; then \
					kind="the account SHIFT2EU_AGENTS_ACCOUNT names has a UniqueID of 500 or above (dscl), a login account, not a hidden role account below 500 (docs/dev-environment.md, The agents App)"; \
				fi ;; \
			esac; \
		fi; \
		if [ -z "$$kind" ]; then \
			account_admin="$$(dseditgroup -o checkmember -m "$$account" admin 2>/dev/null)"; account_admin_status=$$?; \
			account_admin_kind=refuse; \
			if [ "$$account_admin_status" -eq 0 ]; then \
				account_admin_kind=admin; \
			else \
				case "$$account_admin" in \
				yes*) account_admin_kind=admin ;; \
				"no "*) account_admin_kind=pass ;; \
				esac; \
			fi; \
			case "$$account_admin_kind" in \
			admin) \
				kind="the account SHIFT2EU_AGENTS_ACCOUNT names is a member of the admin group (dseditgroup), so it is no hidden role account: remove it from admin (docs/dev-environment.md, The agents App)" ;; \
			pass) ;; \
			*) \
				kind="the admin check (dseditgroup -o checkmember) gave no explicit no for the account SHIFT2EU_AGENTS_ACCOUNT names (status $$account_admin_status), so it cannot tell that the account is no admin: the check fails closed (docs/dev-environment.md, The agents App)" ;; \
			esac; \
		fi; \
	fi
AGENTS_ACCOUNT_KEY_FILE_WARNING = if [ -n "$$account" ] && [ -n "$${SHIFT2EU_AGENTS_APP_KEY_FILE:-}" ]; then \
		echo "$@: warning: SHIFT2EU_AGENTS_APP_KEY_FILE is set, but in account mode the App's key is the account's, /Users/$$account/.config/shift2eu/agents-app.pem: remove the variable from the host clone's .envrc, delete the file it names, and delete that key on the App's page (docs/dev-environment.md, The agents App)" >&2; \
	fi
# AGENTS_ACCOUNT_NO_MINT refuses a minting target in account mode: only the account can read the key.
AGENTS_ACCOUNT_NO_MINT = if [ -n "$$account" ]; then \
		echo "$@: the refresh runs as $$account, which holds the App's key; the maintainer cannot mint: run sudo launchctl kickstart -k system/$(AGENTS_TOKEN_LAUNCHD_LABEL_PREFIX)$$LIMA_INSTANCE to mint now (docs/dev-environment.md, The agents App)" >&2; \
		exit 1; \
	fi
# AGENTS_SSH_CONFIG sets port to SHIFT2EU_AGENTS_VM_SSH_PORT and vm_user to SHIFT2EU_AGENTS_VM_SSH_USER (default
# id -un, Lima's default VM user) and refuses either malformed, for the account-mode targets.
AGENTS_SSH_CONFIG = port="$${SHIFT2EU_AGENTS_VM_SSH_PORT:-}"; \
	case "$$port" in \
	'') echo "$@: set SHIFT2EU_AGENTS_VM_SSH_PORT, the VM's pinned SSH port, in the host clone's .envrc beside SHIFT2EU_AGENTS_ACCOUNT (docs/dev-environment.md, The agents App)" >&2; exit 1 ;; \
	*[!0123456789]* | ??????* | 0*) echo "$@: SHIFT2EU_AGENTS_VM_SSH_PORT must be a port, 1 to 65535 in digits" >&2; exit 1 ;; \
	esac; \
	if [ "$$port" -gt 65535 ]; then echo "$@: SHIFT2EU_AGENTS_VM_SSH_PORT must be a port, 1 to 65535 in digits" >&2; exit 1; fi; \
	$(AGENTS_SSH_CONFIG_USER)
AGENTS_SSH_CONFIG_USER = vm_user="$${SHIFT2EU_AGENTS_VM_SSH_USER:-$$(id -un)}"; \
	case "$$vm_user" in \
	[!ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_]* | *[!ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-]*) \
		echo "$@: SHIFT2EU_AGENTS_VM_SSH_USER must be letters, digits, ., _ and -, beginning with a letter, digit or _ (its value is not shown)" >&2; exit 1 ;; \
	esac

# agents-token and agents-token-refresh run the script without any OP_ variable, $(OP_UNSET_ARGS) (PRD #730 M1,
# AC3): it calls limactl itself, with the environment it was given. They keep the App's three variables, which
# the script mints with, so they use env $(OP_UNSET_ARGS), not $(VM_SHELL_ENV); env refuses a failed filter.
.PHONY: agents-token
agents-token: ## Mint one agents App installation token on the Mac and write it, and the bot identity, into the VM (host clone)
	$(LIMA_INSTANCE_CHECK)
	@$(AGENTS_ACCOUNT_CHECK); $(AGENTS_ACCOUNT_NO_MINT); \
	exec env $(OP_UNSET_ARGS) dev/agents-app-token.sh mint

.PHONY: agents-token-refresh
agents-token-refresh: ## Mint the agents App token now and again before each one expires, in the foreground, until stopped (host clone)
	$(LIMA_INSTANCE_CHECK)
	@$(AGENTS_ACCOUNT_CHECK); $(AGENTS_ACCOUNT_NO_MINT); \
	exec env $(OP_UNSET_ARGS) dev/agents-app-token.sh refresh

# Starts the refresh of this VM instance in the background unless one already runs: the one whose pid the
# instance's lock holds (a refresh started by hand with make agents-token-refresh holds it too), or the one
# this target started earlier. It warns when that one has stopped, and prints where the log is. When launchd
# has the instance's LaunchDaemon loaded (agents-token-refresh-install), it warns and starts nothing, writing
# no file: the job is the instance's refresher. Before either it refuses another launchd job that runs the
# instance's refresh, $(AGENTS_TOKEN_FOREIGN_JOBS_CHECK) (issue #396). Without launchctl (Linux) both checks
# are skipped. Like install
# and uninstall below, it reads LIMA_INSTANCE from its environment ($$LIMA_INSTANCE) and refuses an invalid
# name with $(LIMA_INSTANCE_CHECK) before it runs: the name becomes part of its file names and of the job's label.
# The refresher runs without the default VM_ENV credentials, CLAUDE_CODE_OAUTH_TOKEN and DEEPSEEK_API_KEY
# (env -u), which it never needs and which a shell with the host clone's .envrc loaded may hold (issue #227),
# and without any OP_ variable, $(OP_UNSET_ARGS), the 1Password token among them (PRD #730 M1, AC5).
# A name a custom VM_ENV adds is not stripped. It reads both pids with $(AGENTS_TOKEN_READ_PID), and removes a
# pid file that is no regular file before it writes the new pid, since writing into a FIFO blocks (issue #335).
# Accepted residue (issue #396, item 5): the new pid goes to a temporary file renamed onto the pid file with
# mv -f, and a Mac's mv has no -T, so a directory created at the pid file's path between that removal and the
# rename would take the temporary file inside it, and the next start would find no pid file. Only this uid can
# create entries in the state directory (created 0700, under the maintainer's home), so that needs code already running
# as the maintainer, which can do worse; nothing is lost but the pid file, and the lock still keeps a second
# refresher from running.
.PHONY: agents-token-refresh-start
agents-token-refresh-start: ## Start the agents App token refresh in the background, one per VM instance, and print where its log is (host clone)
	$(LIMA_INSTANCE_CHECK)
	@$(AGENTS_ACCOUNT_CHECK); $(AGENTS_ACCOUNT_NO_MINT); \
	if [ -z "$${SHIFT2EU_AGENTS_APP_ID:-}" ] || [ -z "$${SHIFT2EU_AGENTS_APP_INSTALLATION_ID:-}" ] || [ -z "$${SHIFT2EU_AGENTS_APP_KEY_FILE:-}" ]; then \
		echo "agents-token-refresh-start: set SHIFT2EU_AGENTS_APP_ID, SHIFT2EU_AGENTS_APP_INSTALLATION_ID and SHIFT2EU_AGENTS_APP_KEY_FILE in the host clone's .envrc (docs/dev-environment.md, The host clone)" >&2; \
		exit 1; \
	fi; \
	op_unset="$(OP_UNSET_ARGS)"; case "$$op_unset" in *=*) echo "agents-token-refresh-start: nothing was started" >&2; exit 1 ;; esac; \
	$(AGENTS_TOKEN_FOREIGN_JOBS_CHECK); \
	label="$(AGENTS_TOKEN_LAUNCHD_LABEL_PREFIX)$$LIMA_INSTANCE"; \
	state="$(AGENTS_TOKEN_STATE)"; pid_file="$$state/agents-token-refresh-$$LIMA_INSTANCE.pid"; log="$$state/agents-token-refresh-$$LIMA_INSTANCE.log"; \
	if command -v launchctl >/dev/null 2>&1 && printed="$$(launchctl print "system/$$label" 2>/dev/null)"; then \
		echo "agents-token-refresh-start: warning: the LaunchDaemon $$label runs the agents App token refresh of $$LIMA_INSTANCE, so none is started beside it; check it with sudo launchctl print system/$$label, its log is $$log, and make agents-token-refresh-uninstall removes it" >&2; \
		job_script="$$(printf '%s\n' "$$printed" | $(AGENTS_TOKEN_LAUNCHD_SCRIPT_OF))"; \
		own_script="$$(pwd -P)/dev/agents-app-token.sh"; \
		if [ -z "$$job_script" ]; then \
			echo "agents-token-refresh-start: warning: launchctl print names no dev/agents-app-token.sh in the job's arguments, so it may run another clone's script: check its arguments with sudo launchctl print system/$$label, and install it from the host clone (make agents-token-refresh-install)" >&2; \
		elif [ "$$job_script" != "$$own_script" ]; then \
			echo "agents-token-refresh-start: warning: the LaunchDaemon runs $$job_script, another clone's script, not this clone's $$own_script: edits and pulls here do not reach the job; install it from the host clone (make agents-token-refresh-install there)" >&2; \
		fi; \
		exit 0; \
	fi; \
	lock_pid="$$state/agents-token-refresh-$$LIMA_INSTANCE.lock/pid"; \
	(umask 077 && mkdir -p "$$state" && : >>"$$log") || exit 1; \
	started="$$($(call AGENTS_TOKEN_READ_PID,"$$pid_file"))"; \
	for pid in "$$($(call AGENTS_TOKEN_READ_PID,"$$lock_pid"))" "$$started"; do \
		case "$$pid" in ''|*[!0-9]*) continue ;; esac; \
		if kill -0 "$$pid" 2>/dev/null && ps -p "$$pid" -o command= 2>/dev/null | grep -q 'agents-app-token.sh refresh'; then \
			echo "agents-token-refresh-start: the agents App token refresh of $$LIMA_INSTANCE is already running (pid $$pid); its log is $$log"; \
			exit 0; \
		fi; \
	done; \
	if [ -n "$$started" ]; then \
		case "$$started" in *[!0-9]*) started=unknown ;; esac; \
		echo "agents-token-refresh-start: warning: the agents App token refresh of $$LIMA_INSTANCE (pid $$started) had stopped; its log's last lines:" >&2; \
		tail -n 3 "$$log" 2>/dev/null | sed 's/^/  /' >&2 || true; \
	fi; \
	if [ -L "$$pid_file" ] || { [ -e "$$pid_file" ] && [ ! -f "$$pid_file" ]; }; then \
		rm -f "$$pid_file" || { echo "agents-token-refresh-start: nothing was started: $$pid_file is no regular file and could not be removed; remove it by hand" >&2; exit 1; }; \
	fi; \
	env -u CLAUDE_CODE_OAUTH_TOKEN -u DEEPSEEK_API_KEY $$op_unset nohup dev/agents-app-token.sh refresh </dev/null >>"$$log" 2>&1 & \
	pid="$$!"; \
	pid_tmp="$$(umask 077 && mktemp "$$state/.agents-token-refresh-$$LIMA_INSTANCE.pid.XXXXXX")" && \
		echo "$$pid" >"$$pid_tmp" && mv -f "$$pid_tmp" "$$pid_file" || \
		{ [ -z "$$pid_tmp" ] || rm -f "$$pid_tmp"; \
		  echo "agents-token-refresh-start: the refresh of $$LIMA_INSTANCE runs (pid $$pid), but writing its pid file $$pid_file failed" >&2; exit 1; }; \
	echo "agents-token-refresh-start: started the agents App token refresh of $$LIMA_INSTANCE (pid $$pid); its log is $$log"

# The LaunchDaemon that runs the refresh at boot, with nobody logged in, as you (issue #229, ADR 0034): one job
# per VM instance, whose plist dev/agents-token-launchd.sh renders from the host clone's .envrc (the plist, not
# direnv, holds the variables, copied at install time: install again after changing them). The job runs
# /bin/sh dev/agents-app-token.sh refresh from the host clone, never make or git, and logs where
# agents-token-refresh-start does. Installing needs sudo; both targets print every sudo command before they
# run it. A refresh outside the job keeps the instance's lock while it runs: the job then exits 0 at once and
# launchd tries again every ThrottleInterval (5 minutes), for as long as that refresh runs (issue #396). So the
# install reads the lock before any sudo (the job's own refresh takes it as soon as it loads) and, when a refresh
# holds it that is not the pid launchctl print reports for the loaded job:
#   - when it is the refresh agents-token-refresh-start recorded in the instance's pid file (the documented order:
#     start it for make vm-init, then install), the install takes over from it: right before the bootstrap it
#     sends it TERM, the signal its traps expect, waits (at most 10 seconds) for it to exit, removes the pid file
#     and says that it stopped it, naming the pid;
#   - for any other holder (a make agents-token-refresh in a terminal, another clone's refresh) it refuses before
#     it installs anything, naming the pid and kill <pid>: a refresh it did not start is not the install's to stop.
# It also refuses, before anything, another launchd job that runs the instance's refresh,
# $(AGENTS_TOKEN_FOREIGN_JOBS_CHECK) below.
#
# install and uninstall read LIMA_INSTANCE from their environment ($$LIMA_INSTANCE) and refuse an invalid one
# with $(LIMA_INSTANCE_CHECK) before they run, so make never splices a value into the shell text that runs sudo.
#
# install refuses, before any sudo:
#   - a run as root (sudo make, sudo -E make), before anything else: the job runs as the account that installs
#     it, and as root it would run the host clone's script, which you can edit, at every boot. Run it as you;
#     it runs sudo itself;
#   - a clone whose dev/ or dev/agents-app-token.sh is a symlink: the job would run a file the install never
#     looked at;
#   - a clone that is one of the VM's mounts, lies under one, or holds one: the agents can edit a mounted
#     clone (or its dev/ through a mount inside it), and the job would run their code at every boot, as you,
#     with the App's key in reach. It asks `limactl list` once for the instance's name and mount locations
#     (`~` and `~/...` expand against HOME, a symlinked location is resolved). The first line must be exactly
#     the instance: limactl may print nothing and exit 0 for an instance it does not know, and the mounts of
#     another instance prove nothing. When limactl fails or names no such instance the install refuses, since
#     the check cannot be done: create the VM first, or check by hand that limactl list prints the instance.
# It then renders the plist, lints it with plutil and prints it with its SHA-256 and the script the job runs.
# A loaded job is booted out first, and the install waits (at most 10 seconds) until launchctl print stops
# finding it; one that stays loaded stops the install before it installs anything. After `sudo install` it
# reads the installed file back, as you, and compares its SHA-256 with the one it printed: on a mismatch, or
# when the file cannot be read, it removes the file again (a plist left there would load at the next boot)
# and fails. launchctl bootstrap is tried twice; when both fail, launchctl print decides: a loaded job is a
# success (bootstrap can load the job and still exit non-zero), otherwise the install fails and says that the
# checked plist stays where launchd loads it at the next boot.
#
# uninstall boots the job out, waits (at most 10 seconds, as install does) until launchctl print stops finding
# it and removes the plist either way. A job that stays loaded is reported with the command that unloads it,
# and the uninstall still exits 0: the plist is gone, and running it again would change nothing.
#
# AGENTS_TOKEN_LAUNCHD_DIR is where launchd reads LaunchDaemons from. It is a hook for the tests, which point
# it into their sandbox; never change it on a real Mac. Root writes there, so install and uninstall refuse a
# value that is not absolute or holds anything but letters, digits, /, ., _ and -, or a .. component. The value
# comes only from the make command line or from this file, never from the environment: a stale export (from a
# test, an earlier session) would have root install the plist where launchd never looks at boot, and the job
# would be gone after the next reboot, so both targets refuse it before any sudo. Its origin is read here, at
# parse time, since the target-specific export below would change it inside the recipes.
AGENTS_TOKEN_LAUNCHD_DIR_ORIGIN := $(origin AGENTS_TOKEN_LAUNCHD_DIR)
AGENTS_TOKEN_LAUNCHD_DIR ?= /Library/LaunchDaemons
# Also spelled out in dev/agents-token-launchd.sh (label_prefix) and dev/agents-app-token.sh (stopped): keep the
# three alike.
AGENTS_TOKEN_LAUNCHD_LABEL_PREFIX = io.github.timothymamo.shift2eu.agents-token-refresh.
# The script a loaded job runs, read from `launchctl print system/<label>`: the first line of its arguments
# block that ends in /dev/agents-app-token.sh, with the indentation removed (empty when there is none).
AGENTS_TOKEN_LAUNCHD_SCRIPT_OF = awk '/^[[:space:]]*arguments = \{/ { a = 1; next } a && /^[[:space:]]*\}/ { exit } a { sub(/^[[:space:]]+/, ""); if ($$0 ~ /\/dev\/agents-app-token\.sh$$/) { print; exit } }'
# AGENTS_TOKEN_FOREIGN_JOBS_CHECK refuses, where launchctl exists, another loaded launchd job that runs this
# instance's refresh (issue #396): one of no label of the project's prefix, in the system or the user domain,
# whose arguments run agents-app-token.sh refresh or make agents-token-refresh. It holds the instance's lock
# again seconds after every kill (KeepAlive), so the project's job would never take over. dev/agents-token-launchd.sh
# foreign-jobs finds it with launchctl alone, no sudo, and names each job, its domain, its plist and the
# commands that remove it. install and start run it before they install, load or start anything. Only its status
# 3 means a job was found and named; any other non-zero status is the check's own failure, and stops them too.
AGENTS_TOKEN_FOREIGN_JOBS_CHECK = if command -v launchctl >/dev/null 2>&1; then \
		foreign_status=0; dev/agents-token-launchd.sh foreign-jobs || foreign_status=$$?; \
		if [ "$$foreign_status" = 3 ]; then \
			echo "$@: refused: another launchd job runs the agents App token refresh of $$LIMA_INSTANCE (named above), so nothing was installed, loaded or started: remove it with the commands above, then run make $@ again" >&2; \
			exit 1; \
		elif [ "$$foreign_status" != 0 ]; then \
			echo "$@: foreign-jobs check failed (status $$foreign_status): nothing was installed, loaded or started; see the message above, then run make $@ again" >&2; \
			exit 1; \
		fi; \
	fi
# $(call LAUNCHD_DIR_CHECK,<variable>) checks a LaunchDaemons directory variable, the directory root writes a
# plist into and removes it from: AGENTS_TOKEN_LAUNCHD_DIR here, VM_BOOT_LAUNCHD_DIR for the boot job (issue
# #398). It reads the variable's origin from <variable>_ORIGIN, recorded at parse time, and the value from the
# recipe's environment, where the target-specific export puts it.
LAUNCHD_DIR_CHECK = case "$($(1)_ORIGIN)" in \
	environment*) \
		echo "$@: refused: $(1) comes from the environment, where a stale export would have root install the plist where launchd never looks at boot: unset it (it is a test hook: leave it at /Library/LaunchDaemons, or pass it on the make command line)" >&2; exit 1 ;; \
	esac; \
	case "$${$(1):-}" in \
	/*) ;; \
	*) echo "$@: $(1) must be an absolute path (it is a test hook: leave it at /Library/LaunchDaemons)" >&2; exit 1 ;; \
	esac; \
	case "$$$(1)" in \
	*[!ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789/._-]* | */../* | */..) \
		echo "$@: $(1) may hold only letters, digits, /, ., _ and -, and no .. component, since root writes there (it is a test hook: leave it at /Library/LaunchDaemons)" >&2; exit 1 ;; \
	esac
AGENTS_TOKEN_LAUNCHD_DIR_CHECK = $(call LAUNCHD_DIR_CHECK,AGENTS_TOKEN_LAUNCHD_DIR)

agents-token-refresh-install agents-token-refresh-uninstall: export AGENTS_TOKEN_LAUNCHD_DIR := $(AGENTS_TOKEN_LAUNCHD_DIR)

# agents-token-refresh-install's take-over of a refresh make agents-token-refresh-start started, between the
# checked install of the plist and launchctl bootstrap: the pid files are read again after sudo, which can wait
# for a password: the start target's pid file, so a refresh it no longer names is not stopped; the lock's pid
# file, so only the refresh that still holds the lock is; and the start target's pid file once more, so only its
# own pid is removed. The pid could be reused between ps -p and kill -TERM: that window is accepted. (This
# comment sits here, not in the recipe: a `#` line inside a continued command ends the recipe under make 3.81,
# issue #437.)
.PHONY: agents-token-refresh-install
agents-token-refresh-install: ## Install (or update) the LaunchDaemon that runs the agents App token refresh at boot, one per VM instance; needs sudo (host clone, macOS)
	$(LIMA_INSTANCE_CHECK)
	@if [ "$$(id -u)" = 0 ]; then \
		echo "agents-token-refresh-install: refused: run it as the maintainer, not as root (no sudo make); it runs sudo itself. The job runs as the account that installs it, and as root it would run the host clone's script, which the maintainer can edit, at every boot" >&2; \
		exit 1; \
	fi; \
	$(AGENTS_ACCOUNT_CHECK); \
	if [ -n "$$account" ]; then \
		case "$${SHIFT2EU_AGENTS_APP_ID:-}" in \
		'' | *[!0123456789]*) \
			echo "agents-token-refresh-install: set SHIFT2EU_AGENTS_APP_ID, a number, in the host clone's .envrc (docs/dev-environment.md, The agents App)" >&2; \
			exit 1 ;; \
		esac; \
		case "$${SHIFT2EU_AGENTS_APP_INSTALLATION_ID:-}" in \
		'' | *[!0123456789]*) \
			echo "agents-token-refresh-install: set SHIFT2EU_AGENTS_APP_INSTALLATION_ID, a number, in the host clone's .envrc (docs/dev-environment.md, The agents App)" >&2; \
			exit 1 ;; \
		esac; \
		$(AGENTS_SSH_CONFIG); \
	elif [ -z "$${SHIFT2EU_AGENTS_APP_ID:-}" ] || [ -z "$${SHIFT2EU_AGENTS_APP_INSTALLATION_ID:-}" ] || [ -z "$${SHIFT2EU_AGENTS_APP_KEY_FILE:-}" ]; then \
		echo "agents-token-refresh-install: set SHIFT2EU_AGENTS_APP_ID, SHIFT2EU_AGENTS_APP_INSTALLATION_ID and SHIFT2EU_AGENTS_APP_KEY_FILE in the host clone's .envrc (docs/dev-environment.md, The host clone)" >&2; \
		exit 1; \
	fi; \
	command -v launchctl >/dev/null 2>&1 || { echo "agents-token-refresh-install: no launchctl: the LaunchDaemon is for the Mac; elsewhere use make agents-token-refresh-start" >&2; exit 1; }; \
	$(AGENTS_TOKEN_LAUNCHD_DIR_CHECK); \
	$(AGENTS_TOKEN_FOREIGN_JOBS_CHECK); \
	label="$(AGENTS_TOKEN_LAUNCHD_LABEL_PREFIX)$$LIMA_INSTANCE"; dest="$${AGENTS_TOKEN_LAUNCHD_DIR%/}/$$label.plist"; \
	if [ -n "$$account" ]; then \
		home="/Users/$$account"; secrets="$$home/.config/shift2eu"; clone="$$home/shift2eu-host"; owner="$$account"; \
		state="$$home/.local/state/shift2eu"; \
	else \
		clone="$$(pwd -P)" || exit 1; owner="$$(id -un)"; state="$(AGENTS_TOKEN_STATE)"; \
		for link in "$$clone/dev" "$$clone/dev/agents-app-token.sh"; do \
			if [ -L "$$link" ]; then \
				echo "agents-token-refresh-install: refused: $$link is a symlink, so the job would run, at every boot, as you, with the App's key in reach, a file outside the clone $$clone that this install never looked at. Run the install from the host clone, with dev/ and dev/agents-app-token.sh as git checked them out (docs/dev-environment.md, The host clone)" >&2; \
				exit 1; \
			fi; \
		done; \
	fi; \
	script="$$clone/dev/agents-app-token.sh"; \
	listed="$$($(VM_SHELL_ENV) limactl list --format '{{.Name}}{{"\n"}}{{range .Config.Mounts}}{{.Location}}{{"\n"}}{{end}}' "$$LIMA_INSTANCE")" || { \
		echo "agents-token-refresh-install: limactl list could not read the mounts of the VM $$LIMA_INSTANCE, so it cannot check that $$clone is outside them: create the VM first (make vm-create), check that limactl list prints $$LIMA_INSTANCE, and run the install again from the host clone" >&2; \
		exit 1; \
	}; \
	name="$$(printf '%s\n' "$$listed" | sed -n 1p)"; \
	if [ "$$name" != "$$LIMA_INSTANCE" ]; then \
		echo "agents-token-refresh-install: limactl list answered about $${name:-no instance at all}, not the VM $$LIMA_INSTANCE, so it cannot check that $$clone is outside that VM's mounts: create the VM first (make vm-create), check that limactl list prints $$LIMA_INSTANCE, and run the install again from the host clone" >&2; \
		exit 1; \
	fi; \
	printf '%s\n' "$$listed" | sed 1d | while IFS= read -r location; do \
		case "$$location" in '') continue ;; '~') location="$$HOME" ;; '~/'*) location="$$HOME/$${location#'~/'}" ;; esac; \
		resolved="$$(cd "$$location" 2>/dev/null && pwd -P)" || resolved="$$location"; \
		while [ "$$resolved" != / ] && [ "$${resolved%/}" != "$$resolved" ]; do resolved="$${resolved%/}"; done; \
		case "$$clone/" in "$${resolved%/}/"*) \
			echo "agents-token-refresh-install: refused: $$clone is inside $$location, which the VM $$LIMA_INSTANCE mounts: the agents can edit it, and the job would run their code at every boot, as you, with the App's key in reach. Run the install from the host clone, a clone outside every mount of the VM (docs/dev-environment.md, The host clone)" >&2; \
			exit 1 ;; \
		esac; \
		case "$$resolved/" in "$$clone/"*) \
			echo "agents-token-refresh-install: refused: the VM $$LIMA_INSTANCE mounts $$location, which is inside $$clone: through it the agents can edit the clone the job runs, at every boot, as you, with the App's key in reach. Run the install from the host clone, a clone no mount of the VM reaches into (docs/dev-environment.md, The host clone)" >&2; \
			exit 1 ;; \
		esac; \
	done || exit 1; \
	log="$$state/agents-token-refresh-$$LIMA_INSTANCE.log"; \
	lock_pid="$$state/agents-token-refresh-$$LIMA_INSTANCE.lock/pid"; \
	pid_file="$$state/agents-token-refresh-$$LIMA_INSTANCE.pid"; \
	held=''; \
	if [ -z "$$account" ]; then held="$$($(call AGENTS_TOKEN_READ_PID,"$$lock_pid"))"; fi; \
	case "$$held" in ''|*[!0-9]*) held='' ;; *) \
		kill -0 "$$held" 2>/dev/null && ps -p "$$held" -o command= 2>/dev/null | grep -q 'agents-app-token.sh refresh' || held='' ;; \
	esac; \
	if [ -n "$$held" ]; then \
		job_loaded=''; \
		job_print="$$(launchctl print "system/$$label" 2>/dev/null)" && job_loaded=1; \
		job_pid="$$(printf '%s\n' "$$job_print" | awk '/^[[:space:]]*pid = [0-9]+[[:space:]]*$$/ { print $$3; exit }')"; \
		if [ "$$held" = "$$job_pid" ]; then \
			held=''; \
		elif [ "$$($(call AGENTS_TOKEN_READ_PID,"$$pid_file"))" = "$$held" ]; then \
			:; \
		elif [ -n "$$job_loaded" ] && [ -z "$$job_pid" ]; then \
			echo "agents-token-refresh-install: warning: $$label is loaded, but launchctl print names no pid for it, so the install could not read the job's pid to tell whether pid $$held, which holds the lock of $$LIMA_INSTANCE, is the job's own refresh. It is not stopped: if it is the job's, the bootout below ends it and the new job takes over; if it is not (a make agents-token-refresh in a terminal, or another clone's), the job exits at every ThrottleInterval until it ends: stop that refresh, then run make agents-token-refresh-install again" >&2; \
			held=''; \
		else \
			echo "agents-token-refresh-install: refused: a refresh that make agents-token-refresh-start did not start holds the lock of $$LIMA_INSTANCE (pid $$held; a make agents-token-refresh in a terminal, or another clone's), so the job would find the lock taken and exit at every ThrottleInterval. Nothing was installed: stop it (kill $$held), then run make agents-token-refresh-install again" >&2; \
			exit 1; \
		fi; \
	fi; \
	tmp="$$(mktemp "$${TMPDIR:-/tmp}/agents-token-refresh-plist.XXXXXX")" || exit 1; \
	if [ -n "$$account" ]; then \
		trap 'rm -f "$$tmp"; sudo -k' EXIT; \
		echo "+ sudo -u $$account -H /usr/bin/env -i HOME=$$home PATH=/usr/bin:/bin:/usr/sbin:/sbin LIMA_INSTANCE=$$LIMA_INSTANCE SHIFT2EU_AGENTS_APP_ID=$$SHIFT2EU_AGENTS_APP_ID SHIFT2EU_AGENTS_APP_INSTALLATION_ID=$$SHIFT2EU_AGENTS_APP_INSTALLATION_ID SHIFT2EU_AGENTS_APP_KEY_FILE=$$secrets/agents-app.pem SHIFT2EU_AGENTS_VM_SSH_PORT=$$port SHIFT2EU_AGENTS_VM_SSH_USER=$$vm_user SHIFT2EU_AGENTS_VM_SSH_KEY=$$secrets/agents-vm-ssh-key SHIFT2EU_AGENTS_VM_SSH_KNOWN_HOSTS=$$secrets/known-hosts-$$LIMA_INSTANCE /bin/sh $$clone/dev/agents-token-launchd.sh plist"; \
		sudo -u "$$account" -H /usr/bin/env -i "HOME=$$home" PATH=/usr/bin:/bin:/usr/sbin:/sbin \
			"LIMA_INSTANCE=$$LIMA_INSTANCE" "SHIFT2EU_AGENTS_APP_ID=$$SHIFT2EU_AGENTS_APP_ID" \
			"SHIFT2EU_AGENTS_APP_INSTALLATION_ID=$$SHIFT2EU_AGENTS_APP_INSTALLATION_ID" \
			"SHIFT2EU_AGENTS_APP_KEY_FILE=$$secrets/agents-app.pem" \
			"SHIFT2EU_AGENTS_VM_SSH_PORT=$$port" "SHIFT2EU_AGENTS_VM_SSH_USER=$$vm_user" \
			"SHIFT2EU_AGENTS_VM_SSH_KEY=$$secrets/agents-vm-ssh-key" \
			"SHIFT2EU_AGENTS_VM_SSH_KNOWN_HOSTS=$$secrets/known-hosts-$$LIMA_INSTANCE" \
			/bin/sh "$$clone/dev/agents-token-launchd.sh" plist >"$$tmp" || { \
			echo "agents-token-refresh-install: $$account could not render the plist with its clone's dev/agents-token-launchd.sh (see above), so nothing was installed: check the account's clone $$clone and its files (docs/dev-environment.md, The agents App)" >&2; \
			exit 1; \
		}; \
	else \
		trap 'rm -f "$$tmp"' EXIT; \
		dev/agents-token-launchd.sh plist >"$$tmp" || exit 1; \
	fi; \
	plutil -lint "$$tmp" || { echo "agents-token-refresh-install: plutil refused the rendered plist, so launchd would load no job: nothing was installed" >&2; exit 1; }; \
	sum="$$(shasum -a 256 <"$$tmp" | cut -d ' ' -f 1)" || exit 1; \
	echo "agents-token-refresh-install: installing this plist as $$dest (it holds the App ID, the installation ID and the key's path, never the key):"; \
	cat "$$tmp"; \
	echo "agents-token-refresh-install: its SHA-256 is $$sum"; \
	if [ -n "$$account" ]; then \
		echo "agents-token-refresh-install: the job runs $$script at every boot as $$account: it must be $$home/shift2eu-host/dev/agents-app-token.sh, the account's own clone"; \
	else \
		echo "agents-token-refresh-install: the job runs $$script at every boot as $$owner: it must be the host clone's, outside the workspace and every mount of the VM"; \
		echo "agents-token-refresh-install: creating $$state and the log $$log (mode 0600) as $$owner"; \
		(umask 077 && mkdir -p "$$state" && : >>"$$log") || exit 1; \
	fi; \
	if launchctl print "system/$$label" >/dev/null 2>&1; then \
		echo "agents-token-refresh-install: $$label is loaded already: unloading it to load the new plist"; \
		echo "+ sudo launchctl bootout system/$$label"; \
		sudo launchctl bootout "system/$$label" || echo "agents-token-refresh-install: launchctl bootout exited non-zero; checking whether $$label unloaded anyway"; \
		tries=0; \
		while [ "$$tries" -lt 10 ] && launchctl print "system/$$label" >/dev/null 2>&1; do sleep 1; tries=$$((tries + 1)); done; \
		if launchctl print "system/$$label" >/dev/null 2>&1; then \
			echo "agents-token-refresh-install: ERROR: the old job $$label is still loaded $$tries second(s) after launchctl bootout, so nothing was installed: it keeps running the plist it was loaded from. Check it with sudo launchctl print system/$$label, wait for it to unload or run make agents-token-refresh-uninstall, then run make agents-token-refresh-install again" >&2; \
			exit 1; \
		fi; \
	fi; \
	echo "+ sudo install -m 0644 -o root -g wheel $$tmp $$dest"; \
	sudo install -m 0644 -o root -g wheel "$$tmp" "$$dest" || exit 1; \
	installed="$$( { shasum -a 256 | cut -d ' ' -f 1; } 2>/dev/null <"$$dest")" || installed=''; \
	if [ "$$installed" != "$$sum" ]; then \
		if [ -n "$$installed" ]; then \
			why="it has the SHA-256 $$installed, not the $$sum of the plist printed above"; \
		else \
			why="it could not be read to compare its SHA-256 with the $$sum of the plist printed above"; \
		fi; \
		echo "+ sudo rm -f $$dest"; \
		if ! sudo rm -f "$$dest"; then \
			echo "agents-token-refresh-install: ERROR: $$dest is not the plist printed above ($$why), and sudo rm -f could not remove it: remove it by hand before the next boot loads it. It was not loaded: no token refresh job of $$LIMA_INSTANCE is loaded now" >&2; \
			exit 1; \
		fi; \
		echo "agents-token-refresh-install: ERROR: $$dest is not the plist printed above ($$why), so it was removed again and not loaded: no token refresh job of $$LIMA_INSTANCE is loaded now. Look for what changed the file, then run make agents-token-refresh-install again, or start a refresh by hand with make agents-token-refresh-start" >&2; \
		exit 1; \
	fi; \
	echo "agents-token-refresh-install: $$dest has the SHA-256 printed above"; \
	stopped=''; \
	if [ -n "$$held" ] && [ "$$($(call AGENTS_TOKEN_READ_PID,"$$pid_file"))" != "$$held" ]; then \
		lock_holder="$$($(call AGENTS_TOKEN_READ_PID,"$$lock_pid"))"; \
		if [ -n "$$lock_holder" ] && kill -0 "$$lock_holder" 2>/dev/null; then \
			echo "agents-token-refresh-install: warning: the pid file of make agents-token-refresh-start no longer names pid $$held, which held the lock of $$LIMA_INSTANCE before sudo, so it is not stopped: if a refresh still holds the lock, the job exits at every ThrottleInterval until it ends (stop it, then run make agents-token-refresh-install again)" >&2; \
		fi; \
		held=''; \
	fi; \
	if [ -n "$$held" ] && [ "$$($(call AGENTS_TOKEN_READ_PID,"$$lock_pid"))" = "$$held" ] && kill -0 "$$held" 2>/dev/null && ps -p "$$held" -o command= 2>/dev/null | grep -q 'agents-app-token.sh refresh'; then \
		echo "agents-token-refresh-install: stopping the refresh make agents-token-refresh-start started (pid $$held), which holds the lock of $$LIMA_INSTANCE, so the job takes over from it"; \
		kill -TERM "$$held" 2>/dev/null || true; \
		tries=0; \
		while [ "$$tries" -lt 10 ] && kill -0 "$$held" 2>/dev/null; do sleep 1; tries=$$((tries + 1)); done; \
		if kill -0 "$$held" 2>/dev/null; then \
			echo "agents-token-refresh-install: warning: pid $$held still runs $$tries second(s) after TERM; the job takes the lock once it has exited" >&2; \
		else \
			if [ "$$($(call AGENTS_TOKEN_READ_PID,"$$pid_file"))" = "$$held" ]; then rm -f "$$pid_file"; fi; \
			stopped=' (the hand-started refresh was stopped above, so none runs: start one with make agents-token-refresh-start)'; \
			echo "agents-token-refresh-install: stopped pid $$held, the refresh make agents-token-refresh-start started; the job loaded next is the instance's refresher now"; \
		fi; \
	fi; \
	echo "+ sudo launchctl bootstrap system $$dest"; \
	if ! sudo launchctl bootstrap system "$$dest"; then \
		sleep 1; \
		echo "+ sudo launchctl bootstrap system $$dest"; \
		if ! sudo launchctl bootstrap system "$$dest"; then \
			if launchctl print "system/$$label" >/dev/null 2>&1; then \
				echo "agents-token-refresh-install: launchctl bootstrap exited non-zero twice, but launchctl print finds $$label loaded: the job is loaded" >&2; \
			else \
				echo "agents-token-refresh-install: ERROR: launchctl bootstrap failed twice: NO token refresh job of $$LIMA_INSTANCE is loaded now$$stopped, and the VM's token expires within the hour. The checked plist stays at $$dest, so launchd loads it at the next boot. Run make agents-token-refresh-install again, or start a refresh by hand with make agents-token-refresh-start" >&2; \
				exit 1; \
			fi; \
		fi; \
	fi; \
	echo "agents-token-refresh-install: loaded $$label: it runs now, at every boot, and again whenever it exits"; \
	if [ -n "$$account" ]; then \
		echo "agents-token-refresh-install: check it with: sudo launchctl print system/$$label (state = running, and $$script in its arguments), and its log: sudo tail -n 50 $$log; then run sudo -k"; \
	else \
		echo "agents-token-refresh-install: check it with: sudo launchctl print system/$$label (state = running, and $$script in its arguments), and its log: tail $$log"; \
	fi

.PHONY: agents-token-refresh-uninstall
agents-token-refresh-uninstall: ## Stop and remove the agents App token refresh's LaunchDaemon of this VM instance; needs sudo (host clone, macOS)
	$(LIMA_INSTANCE_CHECK)
	@command -v launchctl >/dev/null 2>&1 || { echo "agents-token-refresh-uninstall: no launchctl: the LaunchDaemon is for the Mac, and there is none to remove here" >&2; exit 1; }; \
	$(AGENTS_ACCOUNT_NAME_CHECK); $(AGENTS_ACCOUNT_KIND); $(AGENTS_ACCOUNT_KIND_WARNING); \
	$(AGENTS_ACCOUNT_KEY_FILE_WARNING); \
	$(AGENTS_TOKEN_LAUNCHD_DIR_CHECK); \
	label="$(AGENTS_TOKEN_LAUNCHD_LABEL_PREFIX)$$LIMA_INSTANCE"; dest="$${AGENTS_TOKEN_LAUNCHD_DIR%/}/$$label.plist"; \
	if [ -n "$$account" ]; then trap 'sudo -k' EXIT; fi; \
	echo "+ sudo launchctl bootout system/$$label"; \
	if sudo launchctl bootout "system/$$label"; then booted=1; else booted=0; fi; \
	tries=0; \
	while [ "$$tries" -lt 10 ] && launchctl print "system/$$label" >/dev/null 2>&1; do sleep 1; tries=$$((tries + 1)); done; \
	if launchctl print "system/$$label" >/dev/null 2>&1; then \
		stuck=1; \
		echo "agents-token-refresh-uninstall: warning: $$label is still loaded $$tries second(s) after launchctl bootout: it keeps running until the next reboot or until you run sudo launchctl bootout system/$$label; removing its plist anyway, so the next boot does not load it" >&2; \
	elif [ "$$booted" = 1 ]; then \
		stuck=0; echo "agents-token-refresh-uninstall: stopped and unloaded $$label"; \
	else \
		stuck=0; echo "agents-token-refresh-uninstall: $$label was not loaded (launchctl bootout failed); removing its plist anyway"; \
	fi; \
	echo "+ sudo rm -f $$dest"; \
	sudo rm -f "$$dest" || exit 1; \
	if [ -n "$$account" ]; then \
		echo "agents-token-refresh-uninstall: removed $$dest; the log stays. The VM's token stays valid until it expires, within the hour: install the job again with make agents-token-refresh-install, or go back to single-account mode (docs/dev-environment.md, The agents App)"; \
	else \
		echo "agents-token-refresh-uninstall: removed $$dest; the log stays. The VM's token stays valid until it expires, within the hour: start a refresh by hand with make agents-token-refresh-start"; \
	fi; \
	if [ "$$stuck" = 1 ]; then \
		echo "agents-token-refresh-uninstall: warning: $$label is still loaded: unload it with sudo launchctl bootout system/$$label" >&2; \
	fi

# The LaunchDaemon that starts the Lima VM of LIMA_INSTANCE at boot, with nobody logged in, as the maintainer
# (issue #398, docs/adr/0038-start-the-lima-vm-at-boot-with-a-launchdaemon-of-our-own.md). dev/vm-boot-launchd.sh
# renders its plist: it runs `limactl shell --start --workdir / <instance> true` once at load, never
# `limactl start`, so it starts an existing instance and never creates one. One job per instance.
#
# install refuses, before any sudo: a run as root (the job runs as the account that installs it, and the VM is that
# account's); a host without launchctl; a VM_BOOT_LAUNCHD_DIR from the environment or of an unsafe form
# ($(call LAUNCHD_DIR_CHECK,VM_BOOT_LAUNCHD_DIR)); Lima's own autostart job of the instance,
# $(call LIMA_AUTOSTART_JOBS,refused) (the two would race for the VM, and Lima's can create template:default);
# and an instance `limactl list --quiet` does not list (or a listing that fails), since the job could only fail.
# It then renders the plist, lints it with plutil and prints it with its SHA-256, creates the log's directory as
# the maintainer, boots a loaded job of the same label out (waiting at most 10 seconds until launchctl print stops
# finding it), installs the plist with `sudo install`, reads it back as the maintainer and compares its SHA-256
# (removing it again on a mismatch), and loads it with `sudo launchctl bootstrap system <plist>`, tried twice,
# launchctl print deciding when both fail, as agents-token-refresh-install does. Loading it runs it once now
# (RunAtLoad): a Stopped VM starts. Every sudo command is printed before it runs, and the target ends with sudo -k.
#
# uninstall boots the job out, waits (at most 10 seconds) until launchctl print stops finding it, and removes
# exactly its plist either way; the VM keeps running, and the log stays.
#
# VM_BOOT_LAUNCHD_DIR is the same test hook AGENTS_TOKEN_LAUNCHD_DIR is (see there): never change it on a real
# Mac, and it comes only from the make command line or this file, never from the environment.
VM_BOOT_LAUNCHD_DIR_ORIGIN := $(origin VM_BOOT_LAUNCHD_DIR)
VM_BOOT_LAUNCHD_DIR ?= /Library/LaunchDaemons
# Also spelled out in dev/vm-boot-launchd.sh (label_prefix): keep the two alike.
VM_BOOT_LAUNCHD_LABEL_PREFIX = io.github.timothymamo.shift2eu.vm-boot.
VM_BOOT_STATE = $${XDG_STATE_HOME:-$$HOME/.local/state}/shift2eu
# The refusal of a run as root, shared by install and uninstall.
VM_BOOT_ROOT_CHECK = if [ "$$(id -u)" = 0 ]; then \
		echo "$@: refused: run it as the maintainer, not as root (no sudo make); it runs sudo itself. The job runs as the account that installs it, and the VM it starts is that account's" >&2; \
		exit 1; \
	fi; \
	command -v launchctl >/dev/null 2>&1 || { echo "$@: no launchctl: the LaunchDaemon is for the Mac" >&2; exit 1; }

vm-boot-install vm-boot-uninstall: export VM_BOOT_LAUNCHD_DIR := $(VM_BOOT_LAUNCHD_DIR)

.PHONY: vm-boot-install
vm-boot-install: ## Install (or update) the LaunchDaemon that starts this VM instance at boot, with nobody logged in; needs sudo (host clone, macOS)
	$(LIMA_INSTANCE_CHECK)
	@$(VM_BOOT_ROOT_CHECK); \
	$(call LAUNCHD_DIR_CHECK,VM_BOOT_LAUNCHD_DIR); \
	$(call LIMA_AUTOSTART_JOBS,refused); \
	if [ -n "$$lima_autostart" ]; then \
		echo "vm-boot-install: refused: Lima's own autostart job of $$LIMA_INSTANCE (named above) is loaded or installed, so nothing was installed: remove it with the commands above, then run make vm-boot-install again" >&2; \
		exit 1; \
	fi; \
	list="$$($(VM_SHELL_ENV) limactl list --quiet)" || { \
		echo "vm-boot-install: refused: could not list the Lima instances, so it cannot tell whether $$LIMA_INSTANCE exists: nothing was installed" >&2; \
		exit 1; \
	}; \
	printf '%s\n' "$$list" | grep -qxF -- "$$LIMA_INSTANCE" || { \
		echo "vm-boot-install: refused: Lima lists no instance $$LIMA_INSTANCE, and the job starts an existing instance only: create the VM first (make vm-create), then run make vm-boot-install again" >&2; \
		exit 1; \
	}; \
	label="$(VM_BOOT_LAUNCHD_LABEL_PREFIX)$$LIMA_INSTANCE"; dest="$${VM_BOOT_LAUNCHD_DIR%/}/$$label.plist"; \
	state="$(VM_BOOT_STATE)"; log="$$state/vm-boot-$$LIMA_INSTANCE.log"; \
	tmp="$$(mktemp "$${TMPDIR:-/tmp}/vm-boot-plist.XXXXXX")" || exit 1; \
	trap 'rm -f "$$tmp"; sudo -k' EXIT; \
	dev/vm-boot-launchd.sh plist >"$$tmp" || exit 1; \
	plutil -lint "$$tmp" || { echo "vm-boot-install: plutil refused the rendered plist, so launchd would load no job: nothing was installed" >&2; exit 1; }; \
	sum="$$(shasum -a 256 <"$$tmp" | cut -d ' ' -f 1)" || exit 1; \
	echo "vm-boot-install: installing this plist as $$dest (it holds no credential):"; \
	cat "$$tmp"; \
	echo "vm-boot-install: its SHA-256 is $$sum"; \
	echo "vm-boot-install: creating $$state as $$(id -un); the job logs to $$log"; \
	(umask 077 && mkdir -p "$$state") || exit 1; \
	if launchctl print "system/$$label" >/dev/null 2>&1; then \
		echo "vm-boot-install: $$label is loaded already: unloading it to load the new plist"; \
		echo "+ sudo launchctl bootout system/$$label"; \
		sudo launchctl bootout "system/$$label" || echo "vm-boot-install: launchctl bootout exited non-zero; checking whether $$label unloaded anyway"; \
		tries=0; \
		while [ "$$tries" -lt 10 ] && launchctl print "system/$$label" >/dev/null 2>&1; do sleep 1; tries=$$((tries + 1)); done; \
		if launchctl print "system/$$label" >/dev/null 2>&1; then \
			echo "vm-boot-install: ERROR: the old job $$label is still loaded $$tries second(s) after launchctl bootout, so nothing was installed. Check it with sudo launchctl print system/$$label, wait for it to unload or run make vm-boot-uninstall, then run make vm-boot-install again" >&2; \
			exit 1; \
		fi; \
	fi; \
	echo "+ sudo install -m 0644 -o root -g wheel $$tmp $$dest"; \
	sudo install -m 0644 -o root -g wheel "$$tmp" "$$dest" || exit 1; \
	installed="$$( { shasum -a 256 | cut -d ' ' -f 1; } 2>/dev/null <"$$dest")" || installed=''; \
	if [ "$$installed" != "$$sum" ]; then \
		echo "+ sudo rm -f $$dest"; \
		sudo rm -f "$$dest" || { echo "vm-boot-install: ERROR: $$dest is not the plist printed above, and sudo rm -f could not remove it: remove it by hand before the next boot loads it" >&2; exit 1; }; \
		echo "vm-boot-install: ERROR: $$dest is not the plist printed above (its SHA-256 is $${installed:-unreadable}, not $$sum), so it was removed again and not loaded: look for what changed the file, then run make vm-boot-install again" >&2; \
		exit 1; \
	fi; \
	echo "vm-boot-install: $$dest has the SHA-256 printed above"; \
	echo "+ sudo launchctl bootstrap system $$dest"; \
	if ! sudo launchctl bootstrap system "$$dest"; then \
		sleep 1; \
		echo "+ sudo launchctl bootstrap system $$dest"; \
		if ! sudo launchctl bootstrap system "$$dest"; then \
			if launchctl print "system/$$label" >/dev/null 2>&1; then \
				echo "vm-boot-install: launchctl bootstrap exited non-zero twice, but launchctl print finds $$label loaded: the job is loaded" >&2; \
			else \
				echo "vm-boot-install: ERROR: launchctl bootstrap failed twice: the job is not loaded now. The checked plist stays at $$dest, so launchd loads it at the next boot; run make vm-boot-install again" >&2; \
				exit 1; \
			fi; \
		fi; \
	fi; \
	echo "vm-boot-install: loaded $$label: it ran once now (a Stopped VM starts) and runs again at every boot"; \
	echo "vm-boot-install: check it with: limactl list $$LIMA_INSTANCE (Running) and its log: tail $$log"

.PHONY: vm-boot-uninstall
vm-boot-uninstall: ## Remove the LaunchDaemon that starts this VM instance at boot (the VM keeps running); needs sudo (host clone, macOS)
	$(LIMA_INSTANCE_CHECK)
	@$(VM_BOOT_ROOT_CHECK); \
	$(call LAUNCHD_DIR_CHECK,VM_BOOT_LAUNCHD_DIR); \
	label="$(VM_BOOT_LAUNCHD_LABEL_PREFIX)$$LIMA_INSTANCE"; dest="$${VM_BOOT_LAUNCHD_DIR%/}/$$label.plist"; \
	trap 'sudo -k' EXIT; \
	echo "+ sudo launchctl bootout system/$$label"; \
	if sudo launchctl bootout "system/$$label"; then booted=1; else booted=0; fi; \
	tries=0; \
	while [ "$$tries" -lt 10 ] && launchctl print "system/$$label" >/dev/null 2>&1; do sleep 1; tries=$$((tries + 1)); done; \
	if launchctl print "system/$$label" >/dev/null 2>&1; then \
		echo "vm-boot-uninstall: warning: $$label is still loaded $$tries second(s) after launchctl bootout: unload it with sudo launchctl bootout system/$$label; removing its plist anyway, so the next boot does not load it" >&2; \
	elif [ "$$booted" = 1 ]; then \
		echo "vm-boot-uninstall: unloaded $$label"; \
	else \
		echo "vm-boot-uninstall: $$label was not loaded (launchctl bootout failed); removing its plist anyway"; \
	fi; \
	echo "+ sudo rm -f $$dest"; \
	sudo rm -f "$$dest" || exit 1; \
	echo "vm-boot-uninstall: removed $$dest; the VM keeps running and the log stays. After a reboot, start the VM with make vm-up"

# STRIP_CONTROL keeps only tab, newline and printable ASCII of what the VM printed, on stdout and stderr (the
# recipes capture both, 2>&1), before make echoes it: the scripts in the VM are code the agents can write, and an
# escape sequence or a C1 control (the byte 0x9B, or its UTF-8 form) could drive the maintainer's terminal (issue
# #227 part 2, the security audit's second and third pass).
STRIP_CONTROL = LC_ALL=C tr -cd '\011\012\040-\176'

# VM_OUTPUT prints what the VM printed ($$out, its two streams together) through $(STRIP_CONTROL) and, when
# limactl's $$status is non-zero, sends it to make's stderr and the recipe exits with that status: a failure the maintainer
# pipes away with make's stdout would be a failure they never see. A run that succeeds prints it on stdout (issue
# #227 part 2, the closing review).
VM_OUTPUT = if [ "$$status" -ne 0 ]; then \
		if [ -n "$$out" ]; then printf '%s\n' "$$out" | $(STRIP_CONTROL) >&2; fi; \
		exit "$$status"; \
	fi; \
	if [ -n "$$out" ]; then printf '%s\n' "$$out" | $(STRIP_CONTROL); fi

# For a VM created before dev/lima.yaml installed the gh wrapper: moves the real gh off the PATH, installs the
# wrapper with the real gh's path pinned and points the git credential helper at it, all over limactl's
# standard input (dev/vm-gh-wrapper.sh). The script is generated first and sent only when it is whole (its
# last line is the call that runs it), so a generator that fails fails make before the VM is touched. The VM's
# output, stdout and stderr together, is captured and printed through $(VM_OUTPUT) (filtered, and on make's stderr
# when limactl fails, the recipe exiting with its status), and make fails unless it holds the line "vm-gh-wrapper: done", so a
# connection that drops after the stream arrived (sh -s exits 0 having run nothing) is no success. Safe to
# run again.
.PHONY: vm-gh-wrapper
vm-gh-wrapper: ## Install the agents App's gh wrapper in a VM created before it (instead of make vm-delete vm-create)
	$(LIMA_INSTANCE_CHECK)
	@script="$$(dev/vm-gh-wrapper.sh dev/gh-app-token.sh)" || exit 1; \
	if [ "$$(printf '%s\n' "$$script" | tail -n 1)" != vm_gh_wrapper ]; then \
		echo "vm-gh-wrapper: dev/vm-gh-wrapper.sh printed no whole script (its last line is not vm_gh_wrapper); nothing sent to the VM" >&2; \
		exit 1; \
	fi; \
	out="$$(printf '%s\n' "$$script" | $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" sh -s 2>&1)"; status=$$?; \
	$(VM_OUTPUT); \
	if ! printf '%s\n' "$$out" | grep -Fqx 'vm-gh-wrapper: done'; then \
		echo "vm-gh-wrapper: the VM never printed vm-gh-wrapper: done, so the installation may not have finished; run make vm-gh-wrapper again" >&2; \
		exit 1; \
	fi

# The update step of the tester's and reviewer's installed launch wrapper (issue #692, issue #779, ADR 0044,
# ADR 0054): installs the host clone's dev/pi-tester.sh, .pi/extensions/deny-env-printing.ts and
# .pi/deny-env-printing.json, root-owned, in the VM's /usr/local/lib/shift2eu/pi-tester, where dev/lima.yaml
# installs them on a new VM and .dot-agent-deck.toml's tester and reviewer commands run them (one copy, the role
# its first argument; its messages name pi, not the tester, issue #785). The maintainer
# runs it after a merge that changes any of the three; agents never do. Like vm-gh-wrapper: the script
# (dev/vm-pi-tester.sh) is generated first and sent over limactl's standard input only when it is whole, as
# `limactl shell --workdir / <instance> env -u SHIFT2EU_PI_TESTER_ROOT sh -s` (the tests' root hook unset, so
# the installation lands in /usr/local), the VM's output goes through $(VM_OUTPUT), and make fails unless it
# holds both the line naming that directory, "vm-pi-tester: installed the pi wrapper and env-printing
# refusal in /usr/local/lib/shift2eu/pi-tester", and "vm-pi-tester: done". Safe to run again.
.PHONY: vm-pi-tester
vm-pi-tester: ## Install the tester's and reviewer's root-owned launch wrapper and env-printing refusal in the VM (after a merge that changes them)
	$(LIMA_INSTANCE_CHECK)
	@script="$$(dev/vm-pi-tester.sh dev/pi-tester.sh .pi/extensions/deny-env-printing.ts .pi/deny-env-printing.json)" || exit 1; \
	if [ "$$(printf '%s\n' "$$script" | tail -n 1)" != vm_pi_tester ]; then \
		echo "vm-pi-tester: dev/vm-pi-tester.sh printed no whole script (its last line is not vm_pi_tester); nothing sent to the VM" >&2; \
		exit 1; \
	fi; \
	out="$$(printf '%s\n' "$$script" | $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" env -u SHIFT2EU_PI_TESTER_ROOT sh -s 2>&1)"; status=$$?; \
	$(VM_OUTPUT); \
	if ! printf '%s\n' "$$out" | grep -Fqx 'vm-pi-tester: done'; then \
		echo "vm-pi-tester: the VM never printed vm-pi-tester: done, so the installation may not have finished; run make vm-pi-tester again" >&2; \
		exit 1; \
	fi; \
	if ! printf '%s\n' "$$out" | grep -Fqx 'vm-pi-tester: installed the pi wrapper and env-printing refusal in /usr/local/lib/shift2eu/pi-tester'; then \
		echo "vm-pi-tester: the VM never said it installed in /usr/local/lib/shift2eu/pi-tester, so the installation went elsewhere or did not finish; run make vm-pi-tester again" >&2; \
		exit 1; \
	fi

# The update step of the dispatcher's Telegram notifier (issue #644, ADR 0051): installs the host clone's
# dev/notify.sh, root-owned, at /usr/local/lib/shift2eu/notify/notify.sh in the VM and its two user units
# (shift2eu-notify.service and shift2eu-notify.timer) in /etc/systemd/user, where dev/lima.yaml installs them on a
# new VM, and enables the timer for the VM user. The maintainer runs it after a merge that changes dev/notify.sh or
# the units; agents never do. Like vm-pi-tester: the script (dev/vm-notify.sh) is generated first and sent over
# limactl's standard input only when it is whole, the VM's output goes through $(VM_OUTPUT), and make fails unless
# it holds "vm-notify: done". Safe to run again.
.PHONY: vm-notify
vm-notify: ## Install the dispatcher's root-owned Telegram notifier and its timer in the VM (after a merge that changes them)
	$(LIMA_INSTANCE_CHECK)
	@script="$$(dev/vm-notify.sh dev/notify.sh)" || exit 1; \
	if [ "$$(printf '%s\n' "$$script" | tail -n 1)" != vm_notify ]; then \
		echo "vm-notify: dev/vm-notify.sh printed no whole script (its last line is not vm_notify); nothing sent to the VM" >&2; \
		exit 1; \
	fi; \
	out="$$(printf '%s\n' "$$script" | $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" sh -s 2>&1)"; status=$$?; \
	$(VM_OUTPUT); \
	if ! printf '%s\n' "$$out" | grep -Fqx 'vm-notify: done'; then \
		echo "vm-notify: the VM never printed vm-notify: done, so the installation may not have finished; run make vm-notify again" >&2; \
		exit 1; \
	fi

# The notifier's Telegram pair (issue #644, ADR 0051): reads TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID from its
# environment on the Mac (the host clone's .envrc, the Keychain or an export: it only reads the two names) and
# writes them to ~/.config/shift2eu-notify/telegram.env in the VM, mode 0600, never to daemon.env, which every agent
# in the VM reads. It refuses, before any limactl call and saying "Nothing was written", a value that is unset,
# empty or not of the shape the sender accepts (a token <digits>:<letters, digits, _ and ->, a chat id an optional
# - and digits), and never shows a value. The values travel on standard input, never on a command line; the VM
# side refuses a ~/.config/shift2eu-notify that is a symlink or no folder before mkdir, writes a temporary file
# beside the target with umask 077 and moves it into place, and refuses a target that is a symlink or no regular
# file. It is one of the .envrc guard's targets (ENVRC_GUARD_TARGETS), as it carries the bot token.
# It says which names it wrote; notify.sh test in the VM, run on the pinned PATH it prints (issue #743), then
# checks them.
.PHONY: vm-notify-key
vm-notify-key: ## Copy TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID from your shell into the notifier's file in the VM (refuses a missing or malformed one)
	$(LIMA_INSTANCE_CHECK)
	@token="$$(printenv TELEGRAM_BOT_TOKEN)"; chat="$$(printenv TELEGRAM_CHAT_ID)"; bad=; \
	case "$$token" in (*[!0-9A-Za-z_:-]* | :* | *: | *:*:*) token=;; (*:*) case "$${token%%:*}" in (*[!0-9]*) token=;; esac;; (*) token=;; esac; \
	case "$${chat#-}" in ('' | *[!0-9]*) chat=;; esac; \
	[ -n "$$token" ] || bad=TELEGRAM_BOT_TOKEN; \
	[ -n "$$chat" ] || bad="$${bad:+$$bad and }TELEGRAM_CHAT_ID"; \
	if [ -n "$$bad" ]; then \
		echo "vm-notify-key: $$bad not set, empty or not of its shape (a bot token is <digits>:<letters, digits, _ and ->, a chat id an optional - and digits; the value is not shown). Nothing was written: the VM's telegram.env is unchanged." >&2; \
		exit 1; \
	fi; \
	printf 'TELEGRAM_BOT_TOKEN=%s\nTELEGRAM_CHAT_ID=%s\n' "$$token" "$$chat" | $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" \
		sh -c 'umask 077 && d="$$HOME/.config/shift2eu-notify" && f="$$d/telegram.env" && \
		t= && trap "rm -f \"\$$t\"" EXIT && trap "exit 1" HUP INT TERM && \
		notregular() { echo "vm-notify-key: ~/.config/shift2eu-notify/telegram.env in the VM is not a regular file (a directory or a symlink). Nothing was written: remove it and run make vm-notify-key again." >&2; exit 1; } && \
		if [ -L "$$d" ] || { [ -e "$$d" ] && ! [ -d "$$d" ]; }; then echo "vm-notify-key: ~/.config/shift2eu-notify in the VM is not a folder (a file or a symlink). Nothing was written: remove it and run make vm-notify-key again." >&2; exit 1; fi && \
		mkdir -p "$$d" && if [ -L "$$f" ] || { [ -e "$$f" ] && ! [ -f "$$f" ]; }; then notregular; fi && \
		t="$$(mktemp "$$d/.telegram.env.XXXXXX")" && cat > "$$t" && chmod 600 "$$t" && \
		if [ -L "$$f" ] || { [ -e "$$f" ] && ! [ -f "$$f" ]; }; then notregular; fi && \
		mv "$$t" "$$f" && t=' || exit 1; \
	echo "vm-notify-key: TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID written to ~/.config/shift2eu-notify/telegram.env in the VM (mode 0600, values not shown); check them with /usr/bin/env PATH=/usr/bin:/bin /usr/local/lib/shift2eu/notify/notify.sh test in the VM"

# The local OpenTelemetry Collector's Honeycomb ingest key (PRD #646 decision 5, ADR 0053): reads HONEYCOMB_API_KEY
# from its environment on the Mac (the host clone's .envrc, the Keychain or an export: it only reads that name) and
# writes it as the one line HONEYCOMB_API_KEY=<key> to /etc/shift2eu/otelcol.env in the VM, root:otelcol, mode
# 0640, which the otelcol system service's EnvironmentFile= reads - never to daemon.env, which every agent and every
# login shell in the VM reads. It refuses, before any limactl call and saying "Nothing was written", a value that is
# unset, empty or not of an ingest key's shape (hc, one letter or digit, ik_, then letters and digits: Honeycomb
# assigns the middle character at key creation, https://docs.honeycomb.io/api/authentication, issue #764; the
# letters and digits are spelt out in HONEYCOMB_KEY_CHARS, as a range like [0-9A-Za-z] can match other characters
# in some locales), and never shows the value. The value travels on standard input, never on a command line; the VM
# side refuses an /etc/shift2eu that is a symlink or no folder and a VM without the otelcol group (provisioning has
# not run), writes a temporary file beside the target with umask 077 through sudo, gives it its owner, group and
# mode, refuses a target that is a symlink or no regular file, and moves it into place. It is one of the .envrc
# guard's targets (ENVRC_GUARD_TARGETS), as it carries the key. make deck-restart then starts otelcol and points the
# deck at it (decision 4). The VM side is a variable, so make joins its lines into the one line limactl hands sh -c.
VM_TELEMETRY_KEY_SCRIPT = umask 077 && d=/etc/shift2eu && f="$$d/otelcol.env" && \
	t= && trap "[ -z \"\$$t\" ] || sudo rm -f \"\$$t\"" EXIT && trap "exit 1" HUP INT TERM && \
	refuse() { echo "vm-telemetry-key: $$1. Nothing was written." >&2; exit 1; } && \
	if [ -L "$$d" ] || ! [ -d "$$d" ]; then refuse "/etc/shift2eu in the VM is not a folder (missing, a file or a symlink): provision the VM, or remove it and provision again"; fi && \
	{ getent group otelcol >/dev/null || refuse "the VM has no otelcol group, so provisioning has not installed the Collector: rebuild the VM from this dev/lima.yaml first"; } && \
	if [ -L "$$f" ] || { [ -e "$$f" ] && ! [ -f "$$f" ]; }; then refuse "/etc/shift2eu/otelcol.env in the VM is not a regular file (a directory or a symlink): remove it and run make vm-telemetry-key again"; fi && \
	t="$$(sudo mktemp "$$d/.otelcol.env.XXXXXX")" && sudo sh -c "umask 077 && cat > \"\$$1\"" sh "$$t" && \
	sudo chown root:otelcol "$$t" && sudo chmod 0640 "$$t" && \
	if [ -L "$$f" ] || { [ -e "$$f" ] && ! [ -f "$$f" ]; }; then refuse "/etc/shift2eu/otelcol.env in the VM is not a regular file (a directory or a symlink): remove it and run make vm-telemetry-key again"; fi && \
	sudo mv -f "$$t" "$$f" && t=
HONEYCOMB_KEY_CHARS = 0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz
.PHONY: vm-telemetry-key
vm-telemetry-key: ## Copy HONEYCOMB_API_KEY from your shell into the Collector's key file in the VM (refuses a missing or malformed one)
	$(LIMA_INSTANCE_CHECK)
	@key="$$(printenv HONEYCOMB_API_KEY)"; \
	case "$$key" in (hc[$(HONEYCOMB_KEY_CHARS)]ik_*) case "$${key#hc?ik_}" in ('' | *[!$(HONEYCOMB_KEY_CHARS)]*) key=;; esac;; (*) key=;; esac; \
	if [ -z "$$key" ]; then \
		echo "vm-telemetry-key: HONEYCOMB_API_KEY not set, empty or not of its shape (an ingest key is Honeycomb's ingest prefix followed by letters and digits; the value is not shown). Nothing was written: the VM's otelcol.env is unchanged." >&2; \
		exit 1; \
	fi; \
	printf 'HONEYCOMB_API_KEY=%s\n' "$$key" | $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" \
		sh -c '$(VM_TELEMETRY_KEY_SCRIPT)' || exit 1; \
	echo "vm-telemetry-key: HONEYCOMB_API_KEY written to /etc/shift2eu/otelcol.env in the VM (root:otelcol, mode 0640, value not shown); run make deck-restart to start the Collector and point the deck at it"

# The VM's machine metrics, on their own (PRD #646 milestone 3, ADR 0053): the Collector's hostmetrics receiver
# and go-build-cache-size.timer. make vm-machine-metrics shows the setting; MACHINE_METRICS=off removes the
# receiver from the Collector's metrics pipeline and stops the timer, MACHINE_METRICS=on brings both back; the
# rest of the telemetry keeps flowing. It runs the installed, root-owned copy of dev/machine-metrics.sh in the VM
# as the VM user, which records the setting in /etc/shift2eu/machine-metrics (default on), so it survives a reboot,
# a re-provision and make deck-restart. MACHINE_METRICS_VALID is non-empty for exactly on, off or the empty value:
# x<value>x is one word and one of xonx, xoffx and xx. Any other value is refused with make code, like
# $(LIMA_INSTANCE_CHECK), before the recipe's limactl call; the path and the value reach the VM's sh as the
# script's arguments, never as text in it.
MACHINE_METRICS_VALID = $(and $(filter xonx xoffx xx,x$(MACHINE_METRICS)x),$(if $(word 2,x$(MACHINE_METRICS)x),,ok))
.PHONY: vm-machine-metrics
vm-machine-metrics: ## Show the VM's machine metrics setting, or switch them with MACHINE_METRICS=on or off (hostmetrics and go-build-cache-size.timer)
	$(LIMA_INSTANCE_CHECK)
	$(if $(MACHINE_METRICS_VALID),,$(error vm-machine-metrics: MACHINE_METRICS must be on or off (or empty to show the setting); nothing was changed))
	$(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" sh -c 'if [ -f "$$1" ] && [ -x "$$1" ]; then exec "$$1" "$$2"; fi; echo "vm-machine-metrics: $$1 is not installed in the VM, which was created before it; rebuild the VM (make vm-delete vm-create) from a host clone on main" >&2; exit 1' sh /usr/local/lib/shift2eu/telemetry/machine-metrics.sh $(if $(MACHINE_METRICS),$(MACHINE_METRICS),status)

# The VM side of the account mode (ADR 0031, update of 2026-11-19, 4): make vm-agents-token-ssh lets the
# account's SSH key run one root-owned writer in the VM and nothing else, and pins the VM's host key for the
# account. Run by the maintainer from the host clone, with SHIFT2EU_AGENTS_ACCOUNT and SHIFT2EU_AGENTS_VM_SSH_PORT
# set; safe to run again (after make vm-delete vm-create, after a new SSH key). In order, stopping at the first
# failure: it refuses unless limactl reports exactly SHIFT2EU_AGENTS_VM_SSH_PORT as the instance's SSH port (Lima
# picks a random one unless ssh.localPort pins it); reads the account's public key as the account, with a printed
# sudo (every command run as the account goes through /usr/bin/env -i with PATH=/usr/bin:/bin and tools by full
# path, so nothing of the maintainer's environment reaches it); generates the VM's script with dev/vm-agents-token-ssh.sh, which refuses anything but one line
# `ssh-ed25519 <base64>` with an optional plain comment, and sends it only when it is whole over limactl shell's
# standard input, as vm-gh-wrapper does, failing unless the VM prints "vm-agents-token-ssh: done"; pins the
# VM's host key, read through limactl shell (no trust on first use), into the account's known-hosts file as the
# account, the line on standard input; and prints the next step. It ends with sudo -k, on success and on failure.
# make vm-agents-token-ssh-uninstall removes the writer, the keys file and the sshd drop-in from the VM and
# reloads sshd; it leaves the account's files alone and runs no sudo on the Mac.
.PHONY: vm-agents-token-ssh
vm-agents-token-ssh: ## Let the agents App account's SSH key write the token into the VM, and pin the VM's host key for it (host clone, account mode)
	$(LIMA_INSTANCE_CHECK)
	@$(AGENTS_ACCOUNT_CHECK); \
	if [ -z "$$account" ]; then \
		echo "vm-agents-token-ssh: set SHIFT2EU_AGENTS_ACCOUNT, the account that holds the App's key, in the host clone's .envrc (docs/dev-environment.md, The agents App)" >&2; \
		exit 1; \
	fi; \
	$(AGENTS_SSH_CONFIG); \
	listed="$$($(VM_SHELL_ENV) limactl list --format '{{.SSHLocalPort}}' "$$LIMA_INSTANCE")" || { \
		echo "vm-agents-token-ssh: limactl list could not read the SSH port of the VM $$LIMA_INSTANCE: create it first (make vm-create)" >&2; \
		exit 1; \
	}; \
	if [ "$$listed" != "$$port" ]; then \
		echo "vm-agents-token-ssh: refused: limactl reports the VM $$LIMA_INSTANCE's SSH port as $${listed:-nothing}, not SHIFT2EU_AGENTS_VM_SSH_PORT $$port, so the account's job would write nowhere: pin the port while the VM is stopped (limactl stop $$LIMA_INSTANCE, limactl edit --set '.ssh.localPort = $$port' $$LIMA_INSTANCE, limactl start $$LIMA_INSTANCE) and run make vm-agents-token-ssh again (docs/dev-environment.md, The agents App)" >&2; \
		exit 1; \
	fi; \
	secrets="/Users/$$account/.config/shift2eu"; known="$$secrets/known-hosts-$$LIMA_INSTANCE"; \
	writer="$$(mktemp "$${TMPDIR:-/tmp}/agents-token-write.XXXXXX")" || exit 1; \
	trap 'rm -f "$$writer"; sudo -k' EXIT; \
	dev/agents-app-token.sh vm-writer >"$$writer" || exit 1; \
	echo "+ sudo -u $$account -H /usr/bin/env -i PATH=/usr/bin:/bin /bin/cat $$secrets/agents-vm-ssh-key.pub"; \
	pub="$$(sudo -u "$$account" -H /usr/bin/env -i PATH=/usr/bin:/bin /bin/cat "$$secrets/agents-vm-ssh-key.pub")" || { \
		echo "vm-agents-token-ssh: cannot read the account's public key $$secrets/agents-vm-ssh-key.pub: generate it as the account (docs/dev-environment.md, The agents App)" >&2; \
		exit 1; \
	}; \
	script="$$(dev/vm-agents-token-ssh.sh "$$writer" "$$pub" "$$vm_user")" || exit 1; \
	if [ "$$(printf '%s\n' "$$script" | tail -n 1)" != vm_agents_token_ssh ]; then \
		echo "vm-agents-token-ssh: dev/vm-agents-token-ssh.sh printed no whole script (its last line is not vm_agents_token_ssh); nothing sent to the VM" >&2; \
		exit 1; \
	fi; \
	out="$$(printf '%s\n' "$$script" | $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" sh -s 2>&1)"; status=$$?; \
	$(VM_OUTPUT); \
	if ! printf '%s\n' "$$out" | grep -Fqx 'vm-agents-token-ssh: done'; then \
		echo "vm-agents-token-ssh: the VM never printed vm-agents-token-ssh: done, so the installation may not have finished; run make vm-agents-token-ssh again" >&2; \
		exit 1; \
	fi; \
	host_key="$$(printf '%s\n' "$$out" | sed -n 's|^host-key=\(ssh-ed25519 [ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/][ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/]*=*\)$$|\1|p' | head -n 1)"; \
	if [ -z "$$host_key" ]; then \
		echo "vm-agents-token-ssh: the VM printed no host-key=ssh-ed25519 <base64> line, so its host key cannot be pinned for the account; run make vm-agents-token-ssh again" >&2; \
		exit 1; \
	fi; \
	echo "+ sudo -u $$account -H /usr/bin/env -i PATH=/usr/bin:/bin /bin/sh -c 'umask 077 && /bin/cat >\"\$$1.new\" && /bin/mv -f \"\$$1.new\" \"\$$1\"' pin $$known"; \
	printf 'shift2eu-vm-%s %s\n' "$$LIMA_INSTANCE" "$$host_key" | \
		sudo -u "$$account" -H /usr/bin/env -i PATH=/usr/bin:/bin /bin/sh -c 'umask 077 && /bin/cat >"$$1.new" && /bin/mv -f "$$1.new" "$$1"' pin "$$known" || { \
		echo "vm-agents-token-ssh: could not pin the VM's host key in $$known as $$account" >&2; \
		exit 1; \
	}; \
	echo "vm-agents-token-ssh: pinned shift2eu-vm-$$LIMA_INSTANCE $$host_key in $$known"; \
	if launchctl print "system/$(AGENTS_TOKEN_LAUNCHD_LABEL_PREFIX)$$LIMA_INSTANCE" >/dev/null 2>&1; then \
		echo "vm-agents-token-ssh: next: the job is loaded and writes at its next try; to mint now, run sudo launchctl kickstart -k system/$(AGENTS_TOKEN_LAUNCHD_LABEL_PREFIX)$$LIMA_INSTANCE, then sudo -k"; \
	else \
		echo "vm-agents-token-ssh: next: make agents-token-refresh-install"; \
	fi

.PHONY: vm-agents-token-ssh-uninstall
vm-agents-token-ssh-uninstall: ## Remove the agents App account's writer, keys file and sshd drop-in from the VM (host clone)
	$(LIMA_INSTANCE_CHECK)
	@$(AGENTS_SSH_CONFIG_USER); \
	script="$$(dev/vm-agents-token-ssh.sh --uninstall "$$vm_user")" || exit 1; \
	if [ "$$(printf '%s\n' "$$script" | tail -n 1)" != vm_agents_token_ssh_uninstall ]; then \
		echo "vm-agents-token-ssh-uninstall: dev/vm-agents-token-ssh.sh printed no whole script (its last line is not vm_agents_token_ssh_uninstall); nothing sent to the VM" >&2; \
		exit 1; \
	fi; \
	out="$$(printf '%s\n' "$$script" | $(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" sh -s 2>&1)"; status=$$?; \
	$(VM_OUTPUT); \
	if ! printf '%s\n' "$$out" | grep -Fqx 'vm-agents-token-ssh-uninstall: done'; then \
		echo "vm-agents-token-ssh-uninstall: the VM never printed vm-agents-token-ssh-uninstall: done, so the removal may not have finished; run make vm-agents-token-ssh-uninstall again" >&2; \
		exit 1; \
	fi

# deck opens the deck in the VM, at the workspace's checkout, and starts no token refresh: that is make
# agents-token-refresh-start's (or the LaunchDaemon's). The host clone's .envrc hands it the
# SHIFT2EU_AGENTS_APP_* variables; its limactl runs without them (VM_SHELL_ENV).
.PHONY: deck
deck: ## Open the dot-agent-deck TUI in the VM at WORKSPACE_REPO, attached to the daemon service (host clone)
	$(LIMA_INSTANCE_CHECK)
	$(VM_SHELL_ENV) limactl shell --workdir "$(HOST_WORKSPACE_REPO)" "$$LIMA_INSTANCE" dot-agent-deck

# DECK_TELEMETRY_SWITCH is the telemetry switch make deck-restart runs in the VM: by default the installed,
# root-owned copy of dev/telemetry-switch.sh. The recipe names the switch through this variable alone because the
# devenv tests fake limactl, so a deck-restart run executes the VM's command on the machine the tests run on; they
# point the variable at a path inside their sandbox, and a VM that has the switch installed then runs nothing of it
# under make check (issue #766). The maintainer never sets it. It carries the deck's prefix because make reads it
# from the environment too, and a bare TELEMETRY_SWITCH is a name another tool may set for itself. It is read raw
# in the Makefile's first block, like LIMA_INSTANCE and for the same reason: make hands a command-line variable to
# every $(shell ...) it runs while it parses, expanding it there, so a value such as '/x$(shell touch <path>)' read
# any later would run that shell before the check refuses it (issue #766's audit). It is not exported. deck-restart
# starts its recipe with $(DECK_TELEMETRY_SWITCH_CHECK), make code like $(LIMA_INSTANCE_CHECK), which refuses any
# value that is not an absolute path of letters, digits, '.', '_', '-' and '/' (the empty value too) before any of
# the recipe's commands runs. The recipe hands the value to the VM's sh as the positional argument of its sh -c
# script, never as text in the script, and runs it only when it is a regular, executable file (a directory passes
# [ -x ] alone, hence [ -f ] too) (issue #766's review and audit). A value that is not the Makefile's own default
# (DECK_TELEMETRY_SWITCH_ORIGIN, the origin taken before the raw read turns it into 'override': 'environment' or
# 'command line') is named on the host's stderr, by one printf line of the recipe before the switch runs
# ($(DECK_TELEMETRY_SWITCH_NOTICE), empty for the default), since a
# stray export would otherwise change unseen which program runs as the VM user (issue #769). A recipe line, not
# $(info): it prints under -s too, in order with the recipe's commands, on stderr with the recipe's other notices;
# the path is in single quotes and printed by '%s', and the check has refused every ', $, backslash and newline by
# then, so neither make nor the shell expands anything in it.
DECK_TELEMETRY_SWITCH_RULE = a telemetry switch path is an absolute path of letters, digits and '.', '_', '-' and '/' only
# Non-empty when DECK_TELEMETRY_SWITCH follows the rule: it is set, nothing is left once the allowed characters are
# removed (the same whitespace-safe x<remainder>x test as LIMA_INSTANCE_VALID's), and, being one word by then, it
# starts with '/'.
DECK_TELEMETRY_SWITCH_VALID = $(and $(DECK_TELEMETRY_SWITCH),$(if $(subst xx,,x$(call lima_instance_strip,$(LIMA_INSTANCE_CHARS) /,$(DECK_TELEMETRY_SWITCH))x),,ok),$(filter /%,$(DECK_TELEMETRY_SWITCH)))
DECK_TELEMETRY_SWITCH_CHECK = $(if $(DECK_TELEMETRY_SWITCH_VALID),,$(error $@: invalid DECK_TELEMETRY_SWITCH '$(DECK_TELEMETRY_SWITCH)': $(DECK_TELEMETRY_SWITCH_RULE)))
# deck-restart's notice line for a switch whose value does not come from the Makefile, empty for the default (see
# above); it names the value's origin, which may hold the default's own path. A
# variable of its own because the line's text holds commas, which would split $(if ...)'s arguments.
DECK_TELEMETRY_SWITCH_NOTICE_LINE = @printf 'deck-restart: runs the telemetry switch %s, from DECK_TELEMETRY_SWITCH (%s), not from the Makefile\n' '$(DECK_TELEMETRY_SWITCH)' '$(DECK_TELEMETRY_SWITCH_ORIGIN)' >&2
DECK_TELEMETRY_SWITCH_NOTICE = $(if $(filter-out file,$(DECK_TELEMETRY_SWITCH_ORIGIN)),$(DECK_TELEMETRY_SWITCH_NOTICE_LINE))

# deck-restart applies what the daemon reads when it starts: first the telemetry switch (PRD #646 decision 4, ADR
# 0053), $(DECK_TELEMETRY_SWITCH), the installed, root-owned copy of dev/telemetry-switch.sh by default, run as the VM
# user, which starts otelcol and writes the daemon's telemetry.conf drop-in while /etc/shift2eu/otelcol.env exists
# and stops it and removes the drop-in while it does not; then the user manager's reload and the daemon's restart,
# which restarts every agent, so none keeps an old OTEL_* environment. A failed switch (a Collector that did not
# come up; the switch then removes the drop-in and names the journal) is reported and does not stop the recipe:
# the deck still restarts, with telemetry off. A VM provisioned before the switch existed has no installed copy:
# the guard then runs nothing and the deck restarts as before, and so it does for a path that is no regular,
# executable file. The switch's check, its notice and its argument: see the block above DECK_TELEMETRY_SWITCH_RULE.
.PHONY: deck-restart
deck-restart: ## Apply the telemetry switch, reload the units and restart the deck's daemon service in the VM, e.g. after vm-env or vm-telemetry-key (stops running agents)
	$(LIMA_INSTANCE_CHECK)
	$(DECK_TELEMETRY_SWITCH_CHECK)
	$(DECK_TELEMETRY_SWITCH_NOTICE)
	$(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" sh -c 'if [ -f "$$1" ] && [ -x "$$1" ]; then "$$1"; fi' sh "$(DECK_TELEMETRY_SWITCH)" || echo "deck-restart: the telemetry switch failed (above); telemetry stays off, and the deck restarts all the same" >&2
	$(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" systemctl --user daemon-reload
	$(VM_SHELL_ENV) limactl shell --workdir / "$$LIMA_INSTANCE" systemctl --user restart dot-agent-deck.service

.PHONY: vm-stop
vm-stop: ## Stop the VM
	$(LIMA_INSTANCE_CHECK)
	$(VM_SHELL_ENV) limactl stop "$$LIMA_INSTANCE"

.PHONY: vm-delete
vm-delete: ## Delete the VM and everything inside it
	$(LIMA_INSTANCE_CHECK)
	$(VM_SHELL_ENV) limactl delete --force "$$LIMA_INSTANCE"

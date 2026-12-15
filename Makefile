# This Makefile's own directory, with a trailing slash (issue #347, issue #918): the last word of MAKEFILE_LIST
# before any include is this file, however make found it (make, make -C <dir>, make -f <dir>/Makefile from
# elsewhere, or with MAKEFILES set), so the includes below read the mk/ files beside this Makefile, not beside
# make's working directory. Keep it the first assignment, ahead of any include. abspath and lastword exist in GNU
# Make 3.81. Make splits words on spaces, so a path with a space in it yields a wrong directory, and check's recipe
# quotes it in single quotes, so a single quote in the checkout path breaks it too.
MAKEFILE_DIR := $(dir $(abspath $(lastword $(MAKEFILE_LIST))))

# The project's core targets (docs/adr/0057-split-the-makefile-into-the-template-core-and-mk-files.md). The
# language pack's mk/lang.mk supplies fmt, lint, test, vuln and build, and may add prerequisites to check-extra;
# mk/gate-check.mk is the variant for the repository's visibility; mk/shift2eu.mk holds shift2eu's product
# targets (the site, the infrastructure check, the integration, bash 3.2, browser and site front tests). The VM
# and every other target that runs on the Mac with the maintainer's credentials live in ~/agents-host
# (docs/dev-environment.md, issue #916).

# No `#` comment, whole-line or mid-line, anywhere in a backslash-continued recipe command: GNU Make 3.81 (macOS
# /usr/bin/make) then comments out the rest of the command and the recipe ends silently with exit 0. Put comments
# above the target (TestMakefileHasNoCommentInsideAContinuedRecipe, issue #437).

.DEFAULT_GOAL := help

# mk/shift2eu.mk comes first: it reads its variables raw and exports them before any $(shell ...) runs, since
# make hands exported variables, command-line ones included, to every $(shell ...), expanding them, so a
# $(shell ...) evaluated before those lines would run a value's $(...) as make code.
include $(MAKEFILE_DIR)mk/shift2eu.mk
include $(MAKEFILE_DIR)mk/lang.mk
include $(MAKEFILE_DIR)mk/gate-check.mk

##@ Development

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^##@/ {printf "\n%s\n", substr($$0, 5)} /^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# shellcheck --norc on every shell script git tracks (dev/shellcheck.sh), actionlint on .github/workflows with the
# path of that shellcheck for their run: scripts (dev/actionlint.sh), and gitleaks on the git history
# (dev/gitleaks.sh). actionlint and gitleaks are pinned releases the scripts fetch and check by SHA-256 on first
# use. It attempts every one and fails at the end if any of them failed.
.PHONY: lint-core
lint-core: ## shellcheck, actionlint and gitleaks, whatever the language
	@failed=""; \
	dev/shellcheck.sh || failed="$$failed shellcheck"; \
	dev/actionlint.sh || failed="$$failed actionlint"; \
	dev/gitleaks.sh || failed="$$failed gitleaks"; \
	if [ -n "$$failed" ]; then echo "lint-core: failed for:$$failed" >&2; exit 1; fi

# Empty unless the pack adds prerequisites to it (check-extra: <target> ..., no recipe): the checks a language
# needs beyond lint, test and vuln, such as end-to-end tests.
.PHONY: check-extra
check-extra:
	@:

# Every step runs, even after one fails, as its own make; their output streams whole, and the failed steps are
# repeated at the end, since in a long run they scroll away. make check exits 1 when any step failed. Each step's
# make reads this Makefile by its own path, since a sub-make given no -f looks in its working directory, which is
# not this Makefile's when make was run as make -C <dir> -f <checkout>/Makefile.
CHECK_STEPS := lint-core lint test-arch test vuln check-extra
.PHONY: check
check: ## Everything CI gates on: lint-core, lint, test-arch, test, vuln and check-extra; run before every commit
	@failed=""; \
	for step in $(CHECK_STEPS); do \
		echo "check: make $$step"; \
		$(MAKE) --no-print-directory -f '$(MAKEFILE_DIR)Makefile' $$step || failed="$$failed $$step"; \
	done; \
	if [ -n "$$failed" ]; then echo "make check: failed steps:$$failed" >&2; exit 1; fi

##@ Workflow

.PHONY: worktree
worktree: ## Create or resume the worktree for a PR: make worktree BRANCH=feat/12-short-name
	@dev/worktree.sh "$(BRANCH)"

.PHONY: git-hooks
git-hooks: ## Enable .githooks, which refuse commits and pushes to main
	git config core.hooksPath .githooks

# 0057. Split the Makefile into the template core and mk/ files, and pin actionlint and gitleaks as releases

- Status: Accepted
- Date: 2026-12-10

## Context

The VM is built from agents-host, whose project template shift2eu now follows (issue #918). The template's
Makefile is a small core (help, `lint-core`, `check`, `worktree`, `git-hooks`) that includes a language
pack, `mk/lang.mk` (fmt, lint, test, vuln, build, `tidy-check`), and `mk/gate-check.mk`. shift2eu's
Makefile was one 488-line file that held all of that and its product targets (the site, the infrastructure
check, the integration, bash 3.2, browser and site front tests) side by side, so a template update could
not be compared or taken without reading the whole file.

actionlint was a `tool` directive in `tools/go.mod`, a module of its own (ADR 0022): the go command built
it, Renovate bumped it with the gomod manager, and the module needed its own tidy check, its own govulncheck
and osv-scanner runs, and a test holding its go line to the root module's. The template instead fetches a
pinned actionlint release and a pinned gitleaks release with `dev/actionlint.sh` and `dev/gitleaks.sh`, each
checked by SHA-256 before it is cached under `.cache/` and run, and runs shellcheck, actionlint and gitleaks
in `make lint-core`, which `make check` runs.

## Decision

The Makefile is the template's core, and includes, in this order, `mk/shift2eu.mk`, `mk/lang.mk` and
`mk/gate-check.mk`:

- `mk/shift2eu.mk` holds shift2eu's product targets under their names (`site`, `site-programs`,
  `inventory-scripts`, `infra-check`, `test-integration`, `test-bash32`, `test-browser`,
  `test-sitefront`), their variables and their image pins, and adds `infra-check` to `check-extra`. It
  comes first because it reads its variables raw and exports them before any `$(shell ...)` runs
  (issue #347's reasoning, unchanged), and nothing in it runs `$(shell ...)` while make reads it.
- `mk/lang.mk` is the template's go pack, adapted where shift2eu's guarantees need it: `make lint` also
  lints js/wasm (`LINT_EXTRA_TARGETS`) and ends with test/lint, warns when the host's cgo is off,
  `GOTOOLCHAIN` is cleared before the `$(shell ...)` that reads go.mod's go line, `make image` also
  tags `:latest` (ADR 0013), and exports `GOENV=off` (issue #977).
- `mk/gate-check.mk` is the template's, unchanged.

`make check` runs `lint-core`, `lint`, `test`, `vuln` and `check-extra` (`tidy-check` and `infra-check`),
each as its own make, every one even after one fails. That covers everything the old `make check` ran
(lint with shellcheck, actionlint and test/lint; test; vuln; infra-check) and adds gitleaks and the tidy
check.

`tools/go.mod` and `tools/go.sum` are gone. actionlint is the release `dev/actionlint.sh` pins by version
and a SHA-256 per platform (linux and darwin, amd64 and arm64), and gitleaks the release `dev/gitleaks.sh`
pins the same way; each script refuses an archive whose digest is not its pin, and caches nothing then.
Renovate bumps the version and the four digests of each in one PR through a customManager that reads the
scripts' shell assignments. This supersedes ADR 0022 as far as actionlint's pin and the make target that
runs shellcheck and actionlint go; ADR 0022's other decisions (shellcheck pinned in CI, `--norc`, every
severity, no actionlint configuration file) stand.

In CI, the Lint check's `lint-shell` job runs `make lint-core`'s three scripts, gitleaks over the whole
history; the scheduled audit downloads the same actionlint release by its linux_amd64 digest for its row 5.

## Alternatives considered

- **Keep one Makefile.** Every template update would stay a hand merge of a 488-line file with a
  480-line template diff, which is what issue #918 exists to end.
- **Keep `tools/go.mod` for actionlint.** It works, but costs a second module with its own tidy,
  vulnerability and go-line checks, and differs from the template, so every later template update would
  have to keep it apart again. A release checked by SHA-256 is verified as strictly as a module checked by
  go.sum, and its version and digests move in one Renovate PR.
- **Take `mk/lang.mk` unchanged and put shift2eu's lint extras in `mk/shift2eu.mk`.** make lint's js/wasm
  run and test/lint step sit inside its one recipe; a second target would split one lint into two runs and
  change what `make lint` means. The adaptations are a few lines, listed above.
- **Include `mk/shift2eu.mk` after `mk/lang.mk`, as the template's order suggests.** `mk/lang.mk` runs
  `$(shell ...)` while make reads it, so a raw variable read after it would already have been expanded.

## Consequences

- A template update of the core, `mk/lang.mk` or `mk/gate-check.mk` is a diff against a file of the same
  shape; shift2eu's product targets never take part in it.
- Tests that read the Makefile read it with the `mk/` files it includes (test/devenv's `readMakeSources`,
  `writeClone`), and make lint-core's scripts are tested with fakes in their cache, so no test fetches.
- `make check` needs the network once per worktree for actionlint and gitleaks (cached under `.cache/`,
  git-ignored); the scripts fail rather than run an unchecked binary.
- `TestToolsModuleFollowsTheRootModulesGo` and the tools module's govulncheck and osv-scanner runs are
  gone with the module.
- Nothing scans actionlint's or gitleaks's own dependencies for vulnerabilities any more: `make vuln` and
  the scheduled audit lost the `tools/` govulncheck and osv-scanner runs. Renovate's tracking of the two
  releases replaces it: a fixed release reaches this repository as a version bump.
- A binary under `.cache/` is trusted once written: the scripts check the archive's SHA-256 when they
  download it, not the cached binary on each run. `.cache/` sits in the working tree, the same trust domain
  as the scripts themselves; CI downloads fresh on each run; delete `.cache/` to verify again.
- gitleaks scans the history reachable from HEAD (`--log-opts=HEAD`), so a flagged commit on another branch
  never fails an unrelated PR, and locally a run never scans other units' branches. That needs the whole
  history in CI: the lint-shell job checks out with `fetch-depth: 0`, which `checkLintShellJob` pins.
- `dev/gitleaks.sh` refuses a configuration it did not choose: it stops when a `.gitleaks.toml` exists in the
  repository root, tracked or not (a symbolic link too), and unsets `GITLEAKS_CONFIG` and
  `GITLEAKS_CONFIG_TOML`, as `dev/actionlint.sh` refuses `.github/actionlint.yaml`, so a native run never
  reports less than CI's. It also runs gitleaks with `--ignore-gitleaks-allow`, so an inline allow comment
  silences nothing and a PR's own diff cannot silence the required Lint check: `.gitleaksignore`, by
  fingerprint, is the only allow route.
- Amended (2026-12-14, issue #975): the configuration it does choose is `dev/gitleaks.toml`, passed with
  `--config` and resolved from the script's own directory. It extends gitleaks' default rules
  (`[extend] useDefault = true`) with a rule for post-quantum age private keys in any case and for
  lower-case legacy ones, which the bundled, case-sensitive `age-secret-key` rule misses; upper-case legacy
  keys stay with that rule, so each key is one finding. It holds no
  allowlist, disabled rule or path. It sits at a non-default path,
  not at `.gitleaks.toml`, so gitleaks reads it only where a run names it, and the refusal above stands. The
  scheduled audit's scans pass it too (ADR 0040, its amendment of the same date).
- The Makefile includes the `mk/` files by its own directory (`MAKEFILE_DIR`), not by the template's plain
  `include mk/...`, so `make -C <dir> -f <checkout>/Makefile` reads the checkout's files, as the single
  Makefile did (issue #918).

## Amendment: actionlint is kjanat/actionlint (issue #576, 2026-12-24)

The pinned actionlint release is now **kjanat/actionlint v1.17.1**, a maintained fork of rhysd/actionlint,
in place of rhysd/actionlint v1.7.12. The scheduled audit moves to the `ubuntu-26.04` runner (ADR 0040, issue
#577), and rhysd's last release, v1.7.12 (2026-03-30), refuses that label: its `rule_runner_label.go` knows
no `ubuntu-26.04`, the pull requests that add it are unmerged, and its author has said he has no time for
the project. The only way to keep rhysd's release was an `.github/actionlint.yaml` declaring the label,
which ADR 0022 refuses because such a file can silence whole rules. kjanat's release knows `ubuntu-26.04`
and `ubuntu-26.04-arm` with no file (`rule_runner_label.go`), so ADR 0022's rule stands unchanged:
`dev/actionlint.sh` still refuses a config file that merely exists. The comparison of the forks and of
arbitre is in `docs/research/actionlint-alternatives.md` (issue #1083).

What changes is the owner, the version and the digests; the rest of this record holds as written:

- `dev/actionlint.sh` downloads `https://github.com/kjanat/actionlint/releases/download/v1.17.1/
  actionlint_1.17.1_<os>_<arch>.tar.gz`, the same asset names, archive layout, binary name and flags as
  rhysd's, checked against the four SHA-256 digests of the release's `actionlint_1.17.1_checksums.txt`. The
  release carries GitHub build provenance from its tag's workflow (`gh attestation verify --repo
  kjanat/actionlint`: SLSA v1, signer `.github/workflows/release.yml@refs/tags/v1.17.1`, commit
  `220b76cfa568e00ed8b3c476898f849a722b88e2`), checked once for this pin; Renovate's PR notes ask for the
  same check on a bump.
- kjanat's release runs shellcheck as rhysd's did, with `--norc` and its own `-f json1` output
  (`rule_shellcheck.go`, `runShellcheck`), and still reads `.github/actionlint.y*ml` when it finds the
  project (`project.go`'s `findProject`, `config.go`'s `loadRepoConfig`), so the script's
  `SHELLCHECK_OPTS` unset and its config refusal stay as they are. The config lookup was read at the
  v1.17.1 tag for any other file name or any environment variable (the security audit's finding F5 on
  issue #576's pull request): `project.go:24-39` (`findProject`, which stats `.github/workflows` and `.git`
  alone) and `project.go:43-49` (`NewProject`) call only `config.go:490-504` (`loadRepoConfig`, the two
  names `.github/actionlint.yaml` and `.github/actionlint.yml`, in that order), which calls
  `config.go:476-486` (`ReadConfigFile`, `os.ReadFile` of that path) and `config.go:461-473`
  (`ParseConfig`, YAML only). None of them reads an environment variable (no XDG directory, no
  `ACTIONLINT_*`) or a third name; the one other way to a config is the `-config-file` flag, which the
  script never passes. So `dev/actionlint.sh`'s refusal of the two names is the whole of the lookup, and
  it is not extended. Its exit codes are rhysd's (0, 1 on a
  problem found, 2 on a bad option, 3 on a failure; `command.go`), which ADR 0040's row 5 reads.
- It adds default-on cache rules (`rule_cache_policy.go`). On this repository's workflows the one finding
  was `cache-call-unrestricted` on `.github/workflows/ai-review.yml`: a job that calls a reusable workflow
  under `pull_request_target` without a cache mode. The fix is `cache-mode: read` on that job, which GitHub
  honours on a caller job and which caps the called workflow at reading the Actions cache, so a run on a
  pull request's code cannot write an entry main's runs restore. `test/lint`'s AI review shape test holds
  the key and its value. GitHub documents the key in its changelog of 2026-09-10, "Control GitHub Actions
  cache access with cache-mode"
  (https://github.blog/changelog/2026-09-10-control-github-actions-cache-access-with-cache-mode), and in
  the workflow syntax reference (`jobs.<job_id>.cache-mode`) and the reusing-workflows guide, which give
  a caller job's mode as the called workflow's ceiling. No run of this repository has used it yet: the
  first AI review run on issue #576's pull request, once it is marked ready, exercises it, and a run that
  GitHub refused for the key would show there.
- `.github/renovate.json5` names `kjanat/actionlint` wherever it named `rhysd/actionlint`, the scheduled
  audit's copy of the pin moves with it, and `test/architecture` refuses any other actionlint owner in that
  workflow. An `actionlint:ignore` comment names its rule and a reason (`test/lint`).

The risk taken: one maintainer, as rhysd was; the pin, the checksums and the provenance mean a bad release
reaches this repository only through a reviewed Renovate pull request. The way back to rhysd's release, if
kjanat's stops, is the same few lines. The unreleased v2 on kjanat's `master` is a future major bump,
reviewed as one. The 2027-03-01 review trigger of issue #576 (ADR 0040) no longer applies.

# Development

What you need to build and test `shift2eu`, the make targets you use every day, and how a change
reaches `main`.

Requirements: Go (version in `go.mod`), [golangci-lint](https://golangci-lint.run) v2,
[govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck),
[shellcheck](https://www.shellcheck.net) (the version CI's lint-shell job pins in
`.github/workflows/ci.yml`), GNU Make. The agents' VM, built from the agents-host repository, comes
with all of them ([Working with agents](agents.md)), but its shellcheck is agents-host's and may differ
from `ci.yml`'s `SHELLCHECK_VERSION`: a `make lint-core` finding in the VM may not reproduce in the Lint
check, or the other way round. actionlint and gitleaks need no install: `dev/actionlint.sh` and
`dev/gitleaks.sh` download the release each pins on first use, check it against its pinned SHA-256 and
cache it under `.cache/` (git-ignored)
([ADR 0057](../adr/0057-split-the-makefile-into-the-template-core-and-mk-files.md)).

```bash
make help     # list targets
make check    # lint-core + lint (incl. architecture rules) + tests + vulnerability scan + tidy and infra checks
make build    # ./bin/shift2eu
```

The Makefile is the template's core; it includes `mk/shift2eu.mk` (the product targets: site, infra-check,
the integration, bash 3.2, browser and site front tests), `mk/lang.mk` (the Go pack: fmt, lint, test, vuln,
build) and `mk/gate-check.mk`.

## Contributing

1. Start from a PRD (`prds/`) or an issue.
2. Work in its own worktree, never on `main`: `make worktree BRANCH=feat/<issue>-<slug>` prints the
   path. The hooks in `.githooks/` refuse commits and pushes to `main` (`make git-hooks`
   enables them; the VM's setup from agents-host does the same).
3. Test first, then implement; keep `make check` green.
4. Conventional Commits, one PR per milestone.

## Shell scripts and workflows

`make lint-core` lints what is not Go
([ADR 0022](../adr/0022-lint-shell-scripts-and-workflows-with-shellcheck-and-actionlint.md),
[ADR 0057](../adr/0057-split-the-makefile-into-the-template-core-and-mk-files.md)), and CI's
`Lint` check runs the same tools in its `lint-shell` job:

- **shellcheck** checks every shell script git tracks: every `*.sh` file and every file whose first line
  runs `sh` or `bash`, such as the hooks under `.githooks/`. `dev/shellcheck.sh` builds the list from
  `git ls-files`, so a new script is checked without any edit. It runs with `--norc`, so no
  `.shellcheckrc` in a parent directory or your home changes what it reports, and with
  `--severity=style`, so it reports every finding, including SC2086 (word splitting).
- **actionlint** checks `.github/workflows/*.yml`: syntax, `${{ }}` expressions and contexts. It passes
  each `run:` script to shellcheck, also with `--norc`: `dev/actionlint.sh` hands it the path of the
  shellcheck on the `PATH`, as actionlint would otherwise skip that check silently without one.
- **gitleaks** scans the history reachable from `HEAD` for secrets, with `--redact`, so a finding never
  prints the secret, and with `--ignore-gitleaks-allow`, so an inline allow comment silences nothing; a
  known false positive goes into `.gitleaksignore` by its fingerprint, with a reason, the only allow route.
- **Without shellcheck** shellcheck's and actionlint's steps fail with `shellcheck is not installed:
  report it to the maintainer (docs/dev-environment.md, docs/contributing/development.md)`. An agent never
  installs it, in the VM or anywhere else, but reports it to the maintainer, who adds it to the VM
  (CLAUDE.md, rule 11; see [the dev environment](../dev-environment.md#containers-and-image-verification));
  the maintainer, outside the VM, can install it as below.
- **Disable directives:** fix a finding rather than silence it. When a check cannot be satisfied,
  silence it on its own line with a code and a reason:
  `# shellcheck disable=SC2086 # FLAGS is a list and must split`. `test/lint` refuses a directive
  without a code of the form `SC` and four digits (`disable=all` included) or without the reason after
  a second `#`, in a shell script or in a workflow's `run:` script, and refuses a tracked
  `.shellcheckrc`, `shellcheckrc` or `.github/actionlint.y*ml`. `make lint-core` also refuses an untracked
  `.github/actionlint.y*ml` and ignores `SHELLCHECK_OPTS`; it refuses a `.gitleaks.toml`, tracked or
  not, and ignores `GITLEAKS_CONFIG` and `GITLEAKS_CONFIG_TOML`. The one gitleaks configuration it runs with
  is `dev/gitleaks.toml`, passed with `--config`: it adds a rule to gitleaks' defaults for age private
  keys, post-quantum keys in any case and lower-case legacy keys (upper-case legacy keys stay with gitleaks'
  default rule), and allows nothing (issue #975).

To install CI's pinned shellcheck outside the VM, for instance to reproduce the Lint check's findings (this
is the maintainer's step: an agent never installs it, in the VM or anywhere else, and the maintainer adds it
to the VM's template in `~/agents-host`: CLAUDE.md, rule 11), take the version and the amd64 digest from CI's lint-shell job in `.github/workflows/ci.yml`
(`SHELLCHECK_VERSION`, `SHELLCHECK_SHA256`). CI pins
Linux amd64 only; on arm64 compare the digest with the one GitHub lists for the release's
`linux.aarch64` asset. On a Mac, `brew install shellcheck` gives the current release, which can report
findings that the pinned version does not. On Linux:

```bash
v="$(sed -n 's/^ *SHELLCHECK_VERSION: *"\(.*\)"$/\1/p' .github/workflows/ci.yml)"; a=x86_64   # aarch64 on arm64
curl -fsSLO "https://github.com/koalaman/shellcheck/releases/download/${v}/shellcheck-${v}.linux.${a}.tar.gz"
sha256sum "shellcheck-${v}.linux.${a}.tar.gz"   # must equal SHELLCHECK_SHA256 on x86_64
tar -xzf "shellcheck-${v}.linux.${a}.tar.gz" && install -m 0755 "shellcheck-${v}/shellcheck" ~/.local/bin/
```

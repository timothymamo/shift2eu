# Build, test and contribute

A how-to guide: build and test `shift2eu`, and take a change to `main`. Why agents do most of the work:
[Working with agents](agents.md); what the lint and co-author checks run: [Pull request checks](checks.md);
every make target: `make help`.

## Before you start

You need Go (version in `go.mod`), [golangci-lint](https://golangci-lint.run) v2,
[govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck),
[shellcheck](https://www.shellcheck.net) (the version CI's lint-shell job pins in
`.github/workflows/ci.yml`) and GNU Make. The agents' VM, built from the agents-host repository, comes with
all of them, but its shellcheck is agents-host's and may differ from `ci.yml`'s `SHELLCHECK_VERSION`: a
`make lint-core` finding in the VM may not reproduce in the Lint check, or the other way round. actionlint
and gitleaks need no install: `dev/actionlint.sh` and `dev/gitleaks.sh` download the release each pins on
first use, check it against its pinned SHA-256 and cache it under `.cache/` (git-ignored,
[ADR 0057](../adr/0057-split-the-makefile-into-the-template-core-and-mk-files.md)).

## Build and test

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
2. Work in its own worktree, never on `main`: `make worktree BRANCH=feat/<issue>-<slug>` prints the path.
   The hooks in `.githooks/` refuse commits and pushes to `main` (`make git-hooks` enables them; the VM's
   setup from agents-host does the same).
3. Test first, then implement; keep `make check` green.
4. Conventional Commits, one PR per milestone.

## Install the pinned shellcheck outside the VM

The maintainer's step, for instance to reproduce the Lint check's findings. An agent never installs
shellcheck, in the VM or anywhere else; the maintainer adds it to the VM's template in `~/agents-host`
(CLAUDE.md, rule 11).

1. Take the version and the amd64 digest from CI's lint-shell job in `.github/workflows/ci.yml`
   (`SHELLCHECK_VERSION`, `SHELLCHECK_SHA256`). CI pins Linux amd64 only; on arm64 compare the digest with
   the one GitHub lists for the release's `linux.aarch64` asset. On a Mac, `brew install shellcheck` gives
   the current release, which can report findings the pinned version does not.
2. On Linux:

   ```bash
   v="$(sed -n 's/^ *SHELLCHECK_VERSION: *"\(.*\)"$/\1/p' .github/workflows/ci.yml)"; a=x86_64   # aarch64 on arm64
   curl -fsSLO "https://github.com/koalaman/shellcheck/releases/download/${v}/shellcheck-${v}.linux.${a}.tar.gz"
   sha256sum "shellcheck-${v}.linux.${a}.tar.gz"   # must equal SHELLCHECK_SHA256 on x86_64
   tar -xzf "shellcheck-${v}.linux.${a}.tar.gz" && install -m 0755 "shellcheck-${v}/shellcheck" ~/.local/bin/
   ```

## If it fails

- **`shellcheck is not installed: report it to the maintainer (docs/dev-environment.md, docs/contributing/development.md)`**:
  shellcheck's and actionlint's steps fail this way without shellcheck. An agent reports it to the
  maintainer, who adds it to the VM (CLAUDE.md, rule 11;
  [the dev environment](../dev-environment.md#containers-and-image-verification)); outside the VM, the
  maintainer installs it as above.
- **A lint finding**: fix it rather than silence it. When a check cannot be satisfied, silence it on its own
  line with a code and a reason ([Disable directives](checks.md#disable-directives)).

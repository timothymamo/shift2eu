# Pull request checks

Reference: what the Lint check runs on what is not Go, and the co-author trailers check, as `make lint-core`,
`.github/workflows/ci.yml` and `.github/workflows/coauthor-trailers.yml` define them. Why an agent team works
this way: [Working with agents](agents.md); how to run the checks: [Build, test and contribute](development.md).

## Lint: shell scripts, workflows and secrets

`make lint-core` runs these tools, and CI's `Lint` check runs the same in its `lint-shell` job
([ADR 0022](../adr/0022-lint-shell-scripts-and-workflows-with-shellcheck-and-actionlint.md),
[ADR 0057](../adr/0057-split-the-makefile-into-the-template-core-and-mk-files.md)).

| Tool | Checks | How |
|---|---|---|
| shellcheck | Every shell script git tracks: every `*.sh` file and every file whose first line runs `sh` or `bash`, such as the hooks under `.githooks/` | `dev/shellcheck.sh` builds the list from `git ls-files`, so a new script is checked without any edit. `--norc`, so no `.shellcheckrc` in a parent directory or your home changes what it reports; `--severity=style`, so it reports every finding, SC2086 (word splitting) included |
| actionlint | `.github/workflows/*.yml`: syntax, `${{ }}` expressions and contexts | It passes each `run:` script to shellcheck, also with `--norc`: `dev/actionlint.sh` hands it the path of the shellcheck on the `PATH`, as actionlint would otherwise skip that check silently |
| gitleaks | The history reachable from `HEAD`, for secrets | `--redact`, so a finding never prints the secret; `--ignore-gitleaks-allow`, so an inline allow comment silences nothing. A known false positive goes into `.gitleaksignore` by its fingerprint, with a reason, the only allow route. Its one configuration is `dev/gitleaks.toml`, passed with `--config`: gitleaks' defaults plus a rule for age private keys, post-quantum keys in any case and lower-case legacy keys (upper-case legacy keys stay with the default rule); it allows nothing |

Without shellcheck, shellcheck's and actionlint's steps fail
([If it fails](development.md#if-it-fails)).

### Disable directives

- A shellcheck directive sits on its own line with a code and a reason:
  `# shellcheck disable=SC2086 # FLAGS is a list and must split`.
- `test/lint` refuses a directive without a code of the form `SC` and four digits (`disable=all`
  included) or without the reason after a second `#`, in a shell script or in a workflow's `run:` script.
- `test/lint` refuses a tracked `.shellcheckrc`, `shellcheckrc` or `.github/actionlint.y*ml`.
- `make lint-core` refuses an untracked `.github/actionlint.y*ml` and ignores `SHELLCHECK_OPTS`; it refuses
  a `.gitleaks.toml`, tracked or not, and ignores `GITLEAKS_CONFIG` and `GITLEAKS_CONFIG_TOML`.

## Co-author trailers (base)

### What it refuses

A pull request whose commits carry a co-author address `.github/co-author-addresses.txt` does not list,
with or without spaces before the trailer's colon, or whose author or committer address it does not list,
since a squash merge credits every distinct author. A fork's or a new contributor's pull request fails the
check until their address is on the base branch's `.github/co-author-addresses.txt`, added by a separate
pull request merged first.

### Where it runs

- Only in `coauthor-trailers.yml`, under `pull_request_target`; `ci.yml` holds no co-author job.
- GitHub reads that workflow from the base branch, never from the pull request, so for every pull request
  into main the job's steps, the `test/lint` that runs, the Go it builds under and the allow list all come
  from main.
- The job checks out only the base commit, and fetches the pull request's commits as git objects it never
  checks out or runs.
- A pull request that changes the workflow, `test/lint` or `test/architecture`'s pin of the workflow is
  still checked by main's copies; its own change takes effect once it is merged.
- A pull request into another branch runs that branch's copy; when it is retargeted to main, or that branch
  merges into main, main's copy checks the commits again.
- The check's git calls ignore the global and the system git configuration.

### Known limits

[ADR 0050](../adr/0050-run-the-co-author-check-from-the-base-branch-under-pull-request-target.md)'s
residual risks:

- The required check matches only the check run's name and the GitHub Actions app, never the workflow file
  or the base branch. A pull request could add an always-passing job of the same name to its own `ci.yml`,
  an edit its diff and the maintainer's code-owner review show.
- Someone with push rights could post a passing run of that name from another branch's copy of the
  workflow, through a second pull request with the same head or a retarget (plausible, not verified).
- The job trusts the runner image, the pinned actions and the Go toolchain, as every job does.

The maintainer's pre-merge check that bounds the first two, and the commands to check a branch's trailers
by hand: [Development environment](../dev-environment.md#the-ai-reviewer), **The co-author trailers
check**.

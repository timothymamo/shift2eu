# 0059. Split the CI Test job into parallel jobs behind one Test check

- Status: Accepted. Amended 2026-12-16 by issue #1030: coverage runs in a fourth parallel test job, `test-cover`,
  without the race detector, and `test-race` runs `make test` without coverage (Amendment, below).
- Date: 2026-12-15

## Context

`ci.yml`'s **Test** job is a required status check. By issue #1010 it ran every step one after the other on
one runner: `go mod tidy -diff`, `make cover` over `./...` with `-race -covermode=atomic`, the build, the
end-to-end tests, the bash 3.2 rows, the PDF/UA-1 check, `make infra-check`, the site's bundle and programs
and the archive snapshot. `make cover` alone took most of its 40 minutes (issue #1009), and its slowest
packages were the two architecture packages, `test/architecture` (619 s on CI) and
`test/architecture/internal/check` (657 s).

The profile behind issue #1010 (its first commit) found:

- The architecture packages are test packages: `test/architecture` holds only `_test.go` files and
  `doc.go`, and `check` is a test-only internal package no product code imports. Coverage of them measures
  nothing anyone reads.
- They start no goroutine on shared state (one listing helper writes per-index slots read after `Wait`),
  change process state only through `t.Setenv`, which panics in a parallel test, and nothing in them reads
  `-race` or coverage. They run `go list`, `go build`, git, node, shellcheck and regular expressions.
- Without `-race` and coverage they take 20 s and 10 s on the VM, against some 275 s each in the full
  race and coverage run; the race detector, not coverage, is most of that cost.

## Decision

The Test job becomes four jobs. Three run in parallel, and one, still `jobs: test` named **Test**, reports
them as the one required check:

- **`test-arch`** (*Test architecture*): four Node steps, the Node pin, `actions/setup-node`, the version
  check and the step that runs `make test-arch`, which runs exactly the two architecture packages without `-race` and without coverage, with `SHIFT2EU_REQUIRE_NODE: "1"`. It is the
  only job that installs Node: `TestPiEnvDenyExtensionLoads` is in `test/architecture`, and no other
  package runs node.
- **`test-race`** (*Test with the race detector*): `go mod tidy -diff` and `make cover`, which now runs every
  package of `go list ./...` but those two, with `-race -covermode=atomic`.
- **`test-tools`** (*Test tools and builds*): every other step of the old job, in its old order.
- **`test`** (*Test*): `needs` the three, runs `if: ${{ always() }}` and fails unless each result is
  `success`, the shape the Lint job already has. It checks nothing out and runs no Go.

Both summary jobs, `test` and `lint`, run `if: ${{ always() }}`. With `!cancelled()`, which the Lint job
held before, a summary is skipped when the run is cancelled while a needed job runs, and GitHub counts a
skipped required check as passing; with `always()` it runs after a failed, skipped or cancelled job and
fails unless every result is `success`, so a cancelled run fails the required check. A run cancelled by a
newer push then only marks the superseded commit, whose head the newer run replaces.

`make test` runs the same package list as `make cover`, and `make check` runs `make test-arch` before
`make test`, so locally, as in CI, every package runs once and none is dropped. The list is computed in the
recipe from `go list ./...` minus `go list` of the two packages, never with a `./...` pattern beside an
exclusion, so a new package is in the race run without an edit.

Each parallel job keeps the old job's security shape: pinned actions, a checkout that keeps no credential,
`timeout-minutes: 40` (issue #1009), no `if`, `needs`, `env` or `continue-on-error`, and `actions/setup-go`
with `cache: false`. The Go build cache stays off in all three (issue #627, ADR 0040): three runners
compiling the same packages cost more CPU than one, and that is the price of not sharing a mutable cache
with scanning jobs.

## Alternatives considered

- **Keep one job and cut the race run's cost only.** The profile's fixes (issue #1010's first commit) took
  `make cover` from 407 s to 299 s on the VM; the steps after it still waited for it on the same runner.
- **Rename the required check, or require the three new checks.** A rename needs the maintainer to change
  the branch protection in the same moment as the merge, and three required checks make every later
  split a protection change too. A summary job keeps the name `Test` and the protection unchanged.
- **Run the architecture packages with `-race` in their own job.** That keeps the race detector's cost
  (some 133 s and 168 s on the VM without coverage) for packages with no concurrent code under test.
- **Turn the Go build cache on to win back the repeated compiles.** Refused by issue #627 and ADR 0040.

## Consequences

- The Test check's wall time is the slowest of the three jobs, not their sum.
- A data race in a future helper of the two architecture packages goes unseen by CI. If one is ever
  written, a scheduled race run of them would cover it.
- `release.yml`'s Test job stays one job of seven steps and runs `make test-arch test` in its Test step,
  with `SHIFT2EU_REQUIRE_NODE: "1"` and its Node steps: `make test` now leaves the two architecture
  packages out, so the release runs `make test-arch` first and still tests every package, the
  architecture packages without `-race` and coverage as in CI. Its closed schema
  (`check.ReleaseWorkflow`) pins that step as `make test-arch test`.
- `test/architecture/internal/check`'s CI readers follow the jobs: `CITestJobNode` reads `test-arch`, and
  `DryRunVerifiesArchives` and the dry-run checks read `test-tools`.
- A cancelled run shows failing Lint and Test checks on its commit instead of none; a pull request whose
  newest run was cancelled must run again before it can merge.

## Amendment (2026-12-16, issue #1030)

After the split, `test-race`'s `make cover` still ran `-race` together with `-covermode=atomic`, and that
combination made most of some packages' time: `internal/adapter/report/pdfreport` took about 2 s locally with
`-race` alone and 39 s with `-race` and atomic coverage, some 199 s of the CI job. The race run and the
coverage run are now separate, parallel jobs:

- **`test-race`** (*Test with the race detector*): `go mod tidy -diff` and `make test`, every package but the
  two architecture packages with `-race` and without coverage.
- **`test-cover`** (*Test coverage*, new): `make cover`, the same packages without `-race`, with
  `-covermode=set -coverprofile=coverage.out` (`set` records whether each block ran and stays exact without
  atomic counters; `atomic` is only needed under `-race`). It has the security shape of the other parallel
  jobs: pinned actions, a checkout keeping no credential, `setup-go` with `cache: false`,
  `timeout-minutes: 40`.
- **`test`** (*Test*) now `needs` four jobs, `test-arch`, `test-race`, `test-cover` and `test-tools`, and
  fails unless each result is `success`. The required check keeps its name, so the protection is unchanged.

Every package of `make test`'s list still runs under the race detector once in CI, in `test-race`; the
packages run a second time, without it, for coverage, on a runner of their own, so the Test check waits for
the slower of the two rather than their combined cost. `make check` runs `make test` and not `make cover`,
as before. `release.yml` is unchanged: it runs `make test-arch test`, which never measured coverage.

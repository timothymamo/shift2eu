# 0058. Validate the PDF report with a pinned veraPDF

- Status: Accepted. *Amended 2026-12-15 (PRD #891 milestone 3):* milestone 3 emptied the
  expected-failure list; the ratchet stays (*The ratchet*, below).
- Date: 2026-12-14

## Context

PRD #891 ([prds/done/891-tagged-pdf.md](../../prds/done/891-tagged-pdf.md)) makes the PDF report
([ADR 0049](0049-write-the-pdf-report-with-a-standard-library-writer.md)) a tagged PDF that conforms to
PDF/UA-1 (ISO 14289-1). Its decision 2 asks for an independent check: the Go tests' own reader parses
only what the writer writes, so it cannot tell whether a file is PDF/UA. veraPDF, by the PDF Association
and the Open Preservation Foundation, is the reference open-source validator of PDF/A and PDF/UA; its
PDF/UA-1 profile implements the machine-checkable conditions of the Matterhorn Protocol. Decision 5 puts
the validator first, before any change to the writer, so that today's failures are visible and
milestones 2 and 3 show their progress.

Today's PDF is untagged and embeds no font, so every golden fails. A check that only passes on a
conforming file would fail on `main` until milestone 3.

## Decision

`make test-pdfua` runs veraPDF's PDF/UA-1 profile (`--flavour ua1 --format json`) in a container over
every golden PDF, and `ci/pdfuacheck` compares its report with an expected-failure list,
`test/pdfua/expected-failures.txt`. CI's required **Test** job runs it on every pull request, after
`make test-bash32`.

- **The pin.** `VERAPDF_IMAGE` in `mk/shift2eu.mk`:
  `verapdf/cli:v1.30.4@sha256:33c75662a7e35b4984b1debb67b6be92aaa7831137d3b78f555f67662f8e2733`, the
  veraPDF project's own image on Docker Hub, pinned by tag and digest with a
  `# renovate: datasource=docker depName=verapdf/cli` comment, as `HEADLESS_SHELL` is. v1.30.4, published
  2026-12-03, is the first release with an arm64 image beside amd64 (the VM is arm64; v1.30.3 and
  earlier are amd64 only). About 57 MB compressed per platform.
- **The run.** The recipe finds the goldens by glob
  (`internal/adapter/report/pdfreport/testdata/*.pdf` and `test/e2e/testdata/*.pdf.golden`, twelve today),
  so a new golden is checked without a change; none found, or two with one base name, fails. It copies
  them into a fresh directory from `mktemp -d`, mounts it read-only into a container with
  `--network none`, passes `--nonpdfext` for the e2e goldens' extension, and writes the JSON report
  beside it. veraPDF exits 1 for a file that is not compliant, which the expected failures are, so 0 and
  1 go on to the verdict; any other status (7 for a file it cannot parse) fails the run. The container
  is hardened: `--cap-drop ALL`, `--security-opt no-new-privileges`, `--read-only` and the caller's uid and
  gid (`--user`), with one writable path, a `--tmpfs /tmp`, where veraPDF writes its configuration at
  start. A golden path with whitespace or a glob character is refused before the run, since the names are
  word-split. The directory is removed on every exit, as `test-bash32`'s is. Without docker or nerdctl the
  target says so and exits non-zero.
- **The ratchet.** The list names rules as veraPDF does, `<specification> <clause>-<testNumber>` (such as
  `ISO 14289-1:2014 7.1-3`). The run fails when a golden fails a rule the list does not name, naming the
  file and the rule, and when a listed rule no golden fails any more, saying to remove it. So the list
  only shrinks. It starts with the seven rules all twelve goldens fail today; milestone 2 leaves the font
  embedding (7.21.4.1) and the PDF/UA identification, and milestone 3 empties it, after which the list
  and its handling may go. The list is per rule, not per file: while a rule is listed, a new golden that
  fails the same rule passes. The ratchet bounds the set of failing rules, not which goldens fail them.
  *Amended 2026-12-15 (PRD #891 milestone 3):* milestone 3 emptied the list (its embedded fonts clear
  7.21.4.1-1 and its XMP metadata stream 7.1-8). The list file and its handling stay rather than go: an
  empty list makes any failure of any rule on any golden fail the run, and a future rule that cannot be
  fixed at once would need the list back.
- **The verdict program.** `ci/pdfuacheck` reads the report and the list and prints the problems;
  `ci/pdfuacheck/internal/ratchet` parses and compares, with no I/O. The make target passes the
  goldens' base names, and the library checks file coverage: a golden missing from the report, a
  reported file that is no golden, or no golden at all is a problem. The library also refuses a report
  that shows a file was not fully validated against PDF/UA-1: a task exception, no validation result, a
  `jobEndStatus` other than `normal`, a profile other than `PDF/UA-1 validation profile`, a rule from
  another specification, a batch summary counting an out-of-memory, an exception, a parsing or an
  encryption failure. So a wrong `--flavour`, a timeout or a dropped golden cannot pass silently. Both are CI tooling held by named depguard allow lists (`pdfua-check-main`,
  `pdfua-check-library`) and built by no release.
- **The licence.** veraPDF is dual-licensed GPLv3+ and MPLv2+. It runs as a separate program in a
  container; no part of it is linked into, copied into or shipped with shift2eu, and nothing of shift2eu's
  is built from it.
- **The network.** Pulling the image is the only network access the target makes. veraPDF itself runs
  with no network.
- **`make check` stays container-free.** The validator is a separate target, as `test-browser`,
  `test-sitefront` and `test-bash32` are.

## Alternatives considered

From PRD #891's decision 2:

- **The Go structural tests and the maintainer's manual check only.** The tests' reader parses only what
  the writer writes, so it is no independent check; they stay, beside veraPDF, in milestone 2.
- **veraPDF as a scheduled job, not on every pull request.** A regression would be found days after the
  change that made it, not in its own pull request. One container run over twelve PDFs costs seconds.
- **A pinned `qpdf --check`** (ADR 0049's possible follow-up). It checks syntax, not tagging. veraPDF's
  parser also refuses a malformed file, so it covers most of what qpdf would.
- **A check that passes only on a conforming file.** It would fail on `main` until milestone 3, or wait
  for it; the expected-failure list makes today's state the baseline instead.

## Consequences

- Every pull request now proves that no golden PDF fails a PDF/UA-1 rule it did not fail before, and a
  fix that clears a rule must shrink the list in the same change.
- CI's Test job (amended by ADR 0059: now CI's test-tools job, behind the Test check) pulls a ~57 MB
  image and spends a few seconds per file. GitHub-hosted runners keep no image cache, so every test-tools
  job pulls it from Docker Hub, and the required check depends on Docker Hub's availability and pull
  rate limit. It fails closed: a failed pull fails the job, and the digest keeps the image's
  integrity, so an outage delays a merge but never weakens the check.
- Renovate proposes veraPDF updates. A newer veraPDF may add or renumber rules; its pull request then
  changes the list, and the change is reviewed like any other.
- The verdict covers the goldens only. A PDF the goldens do not cover is checked by the Go structural
  tests of milestone 2, not by veraPDF.

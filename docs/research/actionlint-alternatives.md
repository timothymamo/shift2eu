# Alternatives to rhysd/actionlint that accept ubuntu-26.04 (issue #1083)

- Date: 2026-12-23
- Issue: #1083 (research only: no tool, pin, workflow or test changes here). Refs #576, #577, #578, #568.
- Decision: the maintainer's. This note recommends; the switch and #576, #577 and #578 follow in one PR.

## Question

`dev/actionlint.sh` pins rhysd/actionlint v1.7.12, its latest release (2026-03-30). It reports
`label "ubuntu-26.04" is unknown`, which blocks #576 (CI and the scheduled audit on `ubuntu-26.04`), then
#577 and #578. The baseline to beat is keeping v1.7.12 with ADR 0022's amendment: a tracked
`.github/actionlint.yaml` that declares exactly the `ubuntu-26.04` label (and, if wanted, `ubuntu-26.04-arm`)
as a self-hosted runner label.

## Upstream status

- rhysd/actionlint's last commit on `main` is
  [`011a6d15e749`](https://github.com/rhysd/actionlint/commit/011a6d15e749), 2026-04-19 (`gh api
  repos/rhysd/actionlint/commits`). At tag [v1.7.12](https://github.com/rhysd/actionlint/blob/v1.7.12/rule_runner_label.go)
  (commit `914e7df21a07`), `rule_runner_label.go` holds no `ubuntu-26` line.
- The pull requests that add the label are open and unmerged:
  [rhysd/actionlint#723](https://github.com/rhysd/actionlint/pull/723) (2026-08-12) and
  [rhysd/actionlint#743](https://github.com/rhysd/actionlint/pull/743) (2026-09-26).
- The maintenance question [rhysd/actionlint#719](https://github.com/rhysd/actionlint/issues/719) quotes
  the author on Mastodon in October 2026 ([mstdn.jp/@Linda_pp/117513901638150972](https://mstdn.jp/@Linda_pp/117513901638150972)),
  machine-translated: "I can't devote any time to actionlint right now. I believe there's a fork". The
  same thread names the forks kjanat/actionlint (2026-08-19), katbyte/actionlint (2026-09-18, "not
  maintained") and jdx/jactionlint, now jdx/arbitre (2026-10-11).
- GitHub made `ubuntu-26.04` and `ubuntu-26.04-arm` generally available and moved `ubuntu-latest` to it
  between 2026-10-19 and 2026-11-19
  ([changelog, 2026-09-17](https://github.blog/changelog/2026-09-17-ubuntu-26-generally-available-and-latest-migration)).
  Every job in `.github/workflows/` runs on `ubuntu-latest` today, so they already run on 26.04; #576 is
  about naming the image.

Upstream will not ship the label in a time that matters: the question is which pin replaces it, not when
upstream catches up.

## Candidates

The search covered every fork of rhysd/actionlint pushed since 2026-04-01 (123 repositories, `gh api
repos/rhysd/actionlint/forks`), kept those with a release, and the workflow linters named in the issue,
in rhysd/actionlint#719 and in a web search. Release metadata, assets and contributors come from
`gh api repos/<repo>/releases` and `gh api repos/<repo>/contributors` on 2026-12-23.

Forks with a release whose source does **not** list `ubuntu-26.04` (dropped at point 1): pass-culture
(v0.4.0), Nitjsefnie-OSC (v1.7.12-queue.3), emed-labs (v1.7.12-emed.0), Pasha0307, Square-Peg,
manaflow-ai, vazome (all `v1.7.12-<suffix>` builds of upstream with one feature), katbyte (v1.7.13, no
assets). astral-sh/actionlint carries the label on `main` but publishes no release.

### 1. ubuntu-26.04 accepted, without a configuration file

The evidence is the runner label list in the source at each release tag (`gh api
repos/<repo>/contents/<file>?ref=<tag>`) and a run of each checked release binary (linux_arm64, no
configuration file, shellcheck 0.11.0) on a sample workflow in a scratch repository. The sample has three
jobs, `runs-on: ubuntu-26.04`, `ubuntu-26.04-arm` and the typo `ubuntu-26.4`, under `permissions: {}`:

| Binary (`-version`) | Findings on the sample | Exit |
|---|---|---|
| rhysd `1.7.12` | `label "ubuntu-26.04" is unknown` (line 6), `label "ubuntu-26.04-arm" is unknown` (line 11), `label "ubuntu-26.4" is unknown` (line 16), all `[runner-label]` | 1 |
| kjanat `actionlint.kjanat.dev 1.17.1` | Only `label "ubuntu-26.4" is unknown` (line 16) `[runner-label]`; the list of known labels names `ubuntu-26.04` and `ubuntu-26.04-arm` | 1 |
| dhawton `1.9.0`, matcra587 `1.9.1`, zew1me `1.8.1` | The same single typo finding as kjanat | 1 |
| arbitre `3.1.0` | The typo, as `[unknown-runner-label]`, and, from its `default` profile, `workflow has no "concurrency:"` `[concurrency-limits]` at line 2 | 1 |
| zizmor `1.33.1` (`--offline`) | `No findings to report` (4 suppressed): it does not look at labels | 0 |

| Candidate | Release | Evidence |
|---|---|---|
| rhysd/actionlint | v1.7.12 | No: [`rule_runner_label.go`](https://github.com/rhysd/actionlint/blob/v1.7.12/rule_runner_label.go) has no `ubuntu-26` entry |
| kjanat/actionlint | v1.17.1 (`220b76cfa568`) | Yes, both: [`rule_runner_label.go`](https://github.com/kjanat/actionlint/blob/v1.17.1/rule_runner_label.go) lines 50-51 (`"ubuntu-26.04"`, `"ubuntu-26.04-arm"`) and 95-96 (`compatUbuntu2604`); added in v1.8.0 ([release notes](https://github.com/kjanat/actionlint/releases/tag/v1.8.0): "The runner checks now accept `ubuntu-26.04`, `ubuntu-26.04-arm`") |
| jdx/arbitre (was jactionlint) | v3.1.0 (`e96132ce6c8d`) | Yes, both: [`crates/arbitre-data/src/runner_labels_data.rs`](https://github.com/jdx/arbitre/blob/v3.1.0/crates/arbitre-data/src/runner_labels_data.rs) line 46 (`GITHUB_HOSTED_RUNNER_LABELS`) and lines 76-77 (`UBUNTU_2604`) |
| dhawton/actionlint | v1.9.0 (`e0a40c7b3a0c`) | Yes, both: `rule_runner_label.go` lines 47-48, 92-93 |
| matcra587/actionlint | v1.9.1 (`e82379efdeb5`) | Yes, both: `rule_runner_label.go` lines 47-48, 92-93 |
| zew1me/actionlint | v1.8.1 (`c676c1dcdc2d`) | Yes, both: `rule_runner_label.go` lines 52-53, 99-100 |
| zizmorcore/zizmor | v1.33.1 | Not applicable: no audit validates runner labels ([audit list](https://docs.zizmor.sh/audits/); its `self-hosted-runner` audit flags self-hosted use, not unknown labels) |
| Others (poutine, octoscan, ghalint, action-validator, super-linter) | | Not replacements: see [Other tools](#other-tools) |

### 2. Coverage against what actionlint checks for us

What we rely on (ADR 0022, `make lint-core`, CI's `lint-shell` job, the audit's checks job, row 5):
workflow syntax, `${{ }}` expressions and contexts, runner labels, shellcheck on `run:` blocks with
`--norc`, and action inputs.

| Candidate | Syntax, expressions, labels, inputs | shellcheck on `run:` | Differences from v1.7.12 (documented) |
|---|---|---|---|
| kjanat v1.17.1 | Same checker (fork of rhysd's code, 244 commits ahead of rhysd `main`, `gh api repos/kjanat/actionlint/compare/rhysd:actionlint:main...v1.17.1`) | Yes, still `--norc` ([`rule_shellcheck.go`](https://github.com/kjanat/actionlint/blob/v1.17.1/rule_shellcheck.go) lines 187 and 193) | Its `docs/checks.md` keeps all 38 of v1.7.12's check anchors and adds 4 (`cache-mode`, `cache-policies`, `check-matrix-value-tags`, `check-parallel-step-refs`; diff of the two release archives' `docs/checks.md`). v1.17.0 turned **cache safety policies on by default**: "the new policies can make previously clean workflows exit with status 1, including repositories without a configuration file" ([v1.17.0 notes](https://github.com/kjanat/actionlint/releases/tag/v1.17.0)). Other policies (v1.13.0, v1.16.0) stay opt-in. It adds inline exceptions, `# actionlint:ignore <rule> -- <reason>`, for the cache policy rules only ([`docs/config.md`](https://github.com/kjanat/actionlint/blob/v1.17.1/docs/config.md), "Inline cache policy exceptions") |
| arbitre v3.1.0 | Rust port; its `correctness` profile "covers the checks of actionlint" ([`docs/actionlint.md`](https://github.com/jdx/arbitre/blob/v3.1.0/docs/actionlint.md), line 5) | Yes; a shellcheck that does not exist exits 3, "where actionlint ignores it" (same page, line 75) | Without a profile the `default` profile adds security and policy rules (`unpinned-uses`, `missing-permissions`, `missing-timeout`, `concurrency-limits`, line 31). It reads `.github/arbitre.yaml` then `.github/actionlint.yaml`, **and a user-global file** under `$XDG_CONFIG_HOME` or `~/.config` when the repository has none ([`docs/config.md`](https://github.com/jdx/arbitre/blob/v3.1.0/docs/config.md), "Where arbitre reads the config file"). It has `# arbitre ignore=RULE` comments, which actionlint lacks (actionlint.md line 52). Messages are reworded (line 139) |
| dhawton v1.9.0, matcra587 v1.9.1, zew1me v1.8.1 | Same checker, 77, 23 and 24 commits ahead of rhysd `main` (`compare` API) | Yes (unchanged upstream code) | Small: matcra587's v1.9.1 notes list configuration, parsing and script-injection fixes; zew1me adds `cache-mode`. Not measured further, given point 3 |
| zizmor v1.33.1 | No syntax, expression-type, label or input checks (audit list above) | No | A security auditor, not a linter. The scheduled audit already runs it (`test/examples/fixtures_check_test.go`, the audit's pinned tools): a complement we have, not a replacement |

#### Measured on a copy of the workflows

The two releases that matter for the decision, rhysd v1.7.12 (today's pin) and kjanat v1.17.1 (the
recommendation), ran on a copy of `.github/` (all 14 workflows, at this branch's base `09967966`) in a
scratch repository, with no configuration file and the same shellcheck 0.11.0 `-shellcheck=` hands them,
as `dev/actionlint.sh` does:

| Binary | Findings | Exit |
|---|---|---|
| rhysd `1.7.12` | None | 0 |
| kjanat `actionlint.kjanat.dev 1.17.1` | One: `.github/workflows/ai-review.yml:31:11`, `reusable workflow call "timothymamo/agent-ci/.github/workflows/ai-review.yml@c247fc5f…" has no explicit cache access limit for low-trust trigger(s) "pull_request_target". the callee can request writes despite the trigger's read-only default. set "cache-mode: read" or "cache-mode: none" on this job or workflow [cache-call-unrestricted]` | 1 |

So the only difference is one finding from the cache safety policies that v1.17.0 turned on by default.
There are no new shellcheck, expression, syntax or input findings, and nothing v1.7.12 reports that kjanat
does not. The finding is on the AI review caller, which runs on `pull_request_target`: the fix is
`cache-mode: read` or `none` on that job, or a reviewed inline exception. Whether `cache-mode` is a key
GitHub honours, beyond one that kjanat knows, is checked in #576's PR before choosing between the two.
arbitre and the three small forks were run on the sample only (point 1), not on the workflows.

### 3. Maintenance

| Candidate | Maintainers (commits, `contributors` API) | Releases and cadence | Issues | Licence |
|---|---|---|---|---|
| rhysd/actionlint | rhysd (2030); no activity since 2026-04-19 | v1.7.12, 2026-03-30, the last | 224 open; #719 unanswered by the author | MIT ([`LICENSE.txt`](https://github.com/rhysd/actionlint/blob/v1.7.12/LICENSE.txt)) |
| kjanat/actionlint | One person: kjanat (1064) after rhysd (2030); Renovate (111) | 13 releases, v1.8.0 (2026-08-18) to v1.17.1 (2026-11-09); last push 2026-12-23; `master` is being restructured (`internal/checking/...`, module `actionlint.kjanat.dev/v2`), unreleased | 60 open, mostly filed by the maintainer as a backlog; outside reports (#199, #356, #669) get answers and fixes ([v1.17.1 notes](https://github.com/kjanat/actionlint/releases/tag/v1.17.1)) | MIT: [`LICENSE.txt`](https://github.com/kjanat/actionlint/blob/v1.17.1/LICENSE.txt) is the MIT text with "Copyright (c) 2026 Kaj Kowalski" and "Copyright (c) 2021 rhysd"; GitHub's "Other" (`NOASSERTION`) comes from the text, which starts with "the MIT License", not the licence |
| jdx/arbitre | One person: jdx (378) after rhysd (2030) | 15 releases, v1.8.0 (2026-10-05) to v3.1.0 (2026-12-18): two major versions and a rename in 11 weeks ([v3 migration](https://arbitre.jdx.dev/v3-migration)) | Outside reports answered and closed within days (e.g. #382, #434, #445) | MIT ([`Cargo.toml`](https://github.com/jdx/arbitre/blob/v3.1.0/Cargo.toml) `license = "MIT"`, `LICENSE.txt`) |
| dhawton, matcra587, zew1me | One person each (73, 23, 20 commits) | 3, 3 and 2 releases, all 2026-10 to 2026-11 | 0 or 1 star; zew1me has issues turned off | MIT (inherited) |
| zizmorcore/zizmor | woodruffw (1196) and others | 12 releases since 2026-06-23 | Active | MIT |

### 4. Supply chain

Each archive was downloaded into its own directory under the worktree's git-ignored `scratch/`, checked
against the release's checksums file, and its build provenance checked with `gh attestation verify
<archive> --repo <repo>` (exit 0, predicate `https://slsa.dev/provenance/v1`). The linux_arm64 digests
(the VM's platform):

| Candidate | Archive and SHA-256 | Checksums file | Provenance (signer workflow) | SBOM | Renovate |
|---|---|---|---|---|---|
| rhysd v1.7.12 | `actionlint_1.7.12_linux_arm64.tar.gz` `325e971b6ba9bfa504672e29be93c24981eeb1c07576d730e9f7c8805afff0c6`, equal to `dev/actionlint.sh`'s pin | `actionlint_1.7.12_checksums.txt` | `rhysd/actionlint/.github/workflows/release.yaml@refs/tags/v1.7.12` | No | Yes (today's pin) |
| kjanat v1.17.1 | `actionlint_1.17.1_linux_arm64.tar.gz` `81fa498f30f5dfadcc87fff0ff073281703fc56e9b50bc523b415c69aef0cccc` | `actionlint_1.17.1_checksums.txt` | `kjanat/actionlint/.github/workflows/release.yml@refs/tags/v1.17.1` | Yes, one `.sbom.json` per archive | Yes: `github-releases` and `github-release-attachments`, same asset names as rhysd's |
| arbitre v3.1.0 | `arbitre_3.1.0_linux_arm64.tar.gz` `e0adaa491c40591e6220c27c305124bcf9dde8d0c8dfd9264965a92e7b893156` | `arbitre_3.1.0_checksums.txt` | `jdx/arbitre/.github/workflows/release-v3.yaml@refs/heads/main`: built from the **branch**, not the tag | `packslip.sigstore.json` | Yes |
| dhawton v1.9.0 | `actionlint_1.9.0_linux_arm64.tar.gz` `5dce8f7377798e21f4c248b2b06f90398e65c43f5054a2de294ab8e6f82ebeaf` | Yes | `release.yaml@refs/tags/v1.9.0` | No | Yes |
| matcra587 v1.9.1 | `actionlint_1.9.1_linux_arm64.tar.gz` `a1da4259fe8573deab3d85c6b4de2cb7a0e301b30dec5dd276d57652bc62dad7` | Yes | `release.yaml@refs/tags/v1.9.1` | No | Yes |
| zew1me v1.8.1 | `actionlint-zew1me_1.8.1_linux_arm64.tar.gz` `70b45ee118e005892a93a583dcc0e8ee9aff7bccbad6174e5bf647346c324ac0` | Yes | `release.yaml@refs/tags/v1.8.1` | No | Yes |
| zizmor v1.33.1 | `zizmor-aarch64-unknown-linux-gnu.tar.gz` `aa487c792a7cbbe86e4f8dccd3b66de33b3b51813c090aaa0842d7ea08a3fc35` | **None** | `zizmorcore/zizmor/.github/workflows/release-binaries.yml@refs/tags/v1.33.1` | No | Yes, by download: Renovate's `github-release-attachments` reads a checksums asset when there is one and otherwise downloads and hashes the asset ([`index.ts`](https://github.com/renovatebot/renovate/blob/a6acb300edb320e80a29a400dc1fc16217268a35/lib/modules/datasource/github-release-attachments/index.ts), lines 151-185) |

Every archive holds a binary at its root (`tar -tzf`): `actionlint` for the forks, `arbitre`, `zizmor`.

### 5. Cost of the switch

Files that name rhysd/actionlint today (`git grep -l rhysd`): `dev/actionlint.sh`,
`.github/workflows/scheduled-security-audit.yml` (`ACTIONLINT_VERSION`, `ACTIONLINT_SHA256`, the download
URL), `.github/renovate.json5` (the `rhysd/actionlint` group), `test/lint/renovateaudit_test.go`
(`renovateDevToolPins`), `test/architecture/makelintcore_test.go` (`wantProject`),
`test/architecture/internal/check/auditworkflow_test.go` and its two fixtures under
`testdata/auditworkflow/`, `test/examples/fixtures_check_test.go` (the allowed owners), ADR 0022 and
ADR 0040.

| Option | What changes |
|---|---|
| Baseline: rhysd v1.7.12 + `.github/actionlint.yaml` | No pin moves. New tracked config file; `test/lint`'s `TestNoTrackedConfigSilencesShellcheckOrActionlint` and `dev/actionlint.sh`'s refusal change from "no file" to "exactly this file", and `test/architecture`'s `TestActionlintScriptRefusesAConfigFile` with them; an amendment to ADR 0022. The labels then count as self-hosted, so actionlint applies no 26.04-specific knowledge, and every later GitHub syntax change (for example `concurrency.queue`, `cache-mode`, which kjanat v1.8.0 and v1.17.0 learned) is a false error with no release to fix it |
| kjanat v1.17.1 | The owner in every file above (`rhysd` to `kjanat`); version and four digests in `dev/actionlint.sh`, version and linux_amd64 digest in the audit workflow; the comments that cite v1.7.12's `rule_shellcheck.go` and `project.go`. Asset names, archive layout, binary name and flags are unchanged. No config file: ADR 0022's rule stands. Findings from the default-on cache policies are fixed in the same PR. ADR 0057 gets an amendment naming the fork; `test/lint` gains a rule that an `actionlint:ignore` comment names its rule and reason, as for shellcheck (ADR 0022) |
| arbitre v3.1.0 | Everything kjanat needs, plus: a new binary and asset name (`arbitre_<v>_<os>_<arch>.tar.gz`) in the script, the audit workflow and its fixtures; the refusal must also cover `.github/arbitre.y*ml`, `.github/jactionlint.y*ml` and the user-global file (pin `XDG_CONFIG_HOME` to an empty directory, or pass `--config-file`, which arbitre honours exclusively, unlike v1.7.12); `--profile correctness` to match today, or an ADR for the extra rules; a `test/lint` rule for `# arbitre ignore=` comments; a new ADR rather than an amendment |
| dhawton / matcra587 / zew1me | As kjanat (zew1me's asset prefix differs) |

## Recommendation

**Switch to kjanat/actionlint, pinned at v1.17.1, with no configuration file.**

1. It accepts `ubuntu-26.04` and `ubuntu-26.04-arm` without a file, so ADR 0022's "no actionlint config"
   stands, where the baseline gives it up for a tool whose author has said he has no time for it.
2. It is the same checker with the same CLI, asset names, `--norc` shellcheck run and config file names:
   the switch is an owner, a version and five digests. On our workflows it reports everything v1.7.12
   does (nothing) plus one cache policy finding on `ai-review.yml`, fixed in the same PR. Of the forks it is the one with a sustained release record (13 releases since August), the
   first one named in the upstream thread, and the one with tag-built SLSA provenance, a checksums file
   and SBOMs.
3. arbitre may be the stronger project long-term, but today it is a Rust port that went through two major
   versions and a rename in eleven weeks, builds releases from `main` rather than the tag, and reads a user-global
   config file, which reopens the drift ADR 0022 closed. Revisit it when it has had a quiet quarter.

Risks, and why they are acceptable: one maintainer (as rhysd was); pin, checksums and provenance mean a bad
release reaches us only through a reviewed Renovate PR; the way back to rhysd v1.7.12 plus the baseline
amendment costs the same handful of lines. The unreleased v2 on kjanat's `master` is a future major bump,
reviewed as one.

zizmor stays what it is: a complement the scheduled audit already runs, not a replacement.

## Outline of #576's re-scope

One PR, before #577 and #578:

1. Re-run kjanat v1.17.1 (checksum- and provenance-checked) on the workflows as they then are, and fix
   every finding not in v1.7.12's output in the PR. On 2026-12-23 that was one: `cache-call-unrestricted`
   on `ai-review.yml` (see [Measured on a copy of the workflows](#measured-on-a-copy-of-the-workflows)). Re-run
   `git grep -l rhysd` then too: the file list under point 5 is of 2026-12-23.
2. `dev/actionlint.sh`: owner `kjanat/actionlint`, version v1.17.1, the four digests from
   `actionlint_1.17.1_checksums.txt`, the `# renovate:` comments' `depName`; update the comments that cite
   v1.7.12's `rule_shellcheck.go` and `project.go` to kjanat's files at v1.17.1. The config file refusal
   stays.
3. `.github/workflows/scheduled-security-audit.yml`: `ACTIONLINT_VERSION`, `ACTIONLINT_SHA256`
   (linux_amd64), the download URL, the `# renovate:` comments; the audit workflow's shape check and its
   fixtures (`test/architecture/internal/check`) with it.
4. `.github/renovate.json5`: the group's `matchDepNames`; `test/lint/renovateaudit_test.go`,
   `test/architecture/makelintcore_test.go`, `test/examples/fixtures_check_test.go` (owner list).
5. `test/lint`: refuse an `actionlint:ignore` or `actionlint:ignore-next-line` comment without a rule
   and a reason, as `TestTrackedWorkflowsNameTheirShellcheckCodes` does for shellcheck.
6. ADR 0057 amendment (the pinned release's owner and why), a line in ADR 0022's status, ADR 0040's
   row 5 wording.
7. Then the move itself, as #576 planned: `runs-on: ubuntu-26.04` in CI and the audit, followed by #577
   and #578.

The review trigger in #576 (2027-03-01) no longer applies once the switch lands.

## Other tools

Checked and not candidates for the role actionlint plays here (`gh api repos/<repo>` and releases,
2026-12-23):

- [boostsecurityio/poutine](https://github.com/boostsecurityio/poutine) v1.1.7 (2026-12-14, Apache-2.0,
  checksums with a Sigstore bundle): a supply-chain security scanner, no syntax or shellcheck checks.
- [synacktiv/octoscan](https://github.com/synacktiv/octoscan) v0.1.7 (2026-03-30, GPL-3.0, bare binaries
  without checksums): a security scanner built on actionlint's parser.
- [suzuki-shunsuke/ghalint](https://github.com/suzuki-shunsuke/ghalint) v1.6.0 (2026-10-31, MIT): policy
  rules (permissions, pinning, timeouts), not syntax.
- [mpalmer/action-validator](https://github.com/mpalmer/action-validator) v0.9.0 (2026-04-09, GPL-3.0, bare
  binaries without checksums): JSON-schema validation only, no expressions or shellcheck.
- [super-linter/super-linter](https://github.com/super-linter/super-linter) v9.0.0: a container bundling
  many linters, actionlint among them; a far larger pin for the same check.
- [depmedicdev-byte/ci-doctor](https://github.com/depmedicdev-byte/ci-doctor) v0.5.0 (2026-04-28, 2 stars):
  cost and hygiene rules.

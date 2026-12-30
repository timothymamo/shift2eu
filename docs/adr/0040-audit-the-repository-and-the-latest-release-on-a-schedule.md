# 0040. Audit the repository and the latest release on a schedule, with a model that triages and a script that publishes

- Status: Accepted, Decision 2's presence-flag rule and the coverage rule that follows from it included:
  the maintainer confirmed both on 2026-11-21 at PR #444's review (see Context).
  PRD #175 milestone 2 amends this record with the workflow's implementation (below); its first
  amendment, how Claude Code runs in the model job, is dated 2026-11-22, its second, the publish
  program's core, 2026-11-23. Issue #568 amends it with the plan for the runner image's move to
  `ubuntu-26.04` (2026-11-25); issue #592 amends the model step's permission mode (2026-11-25); issue
  #613 amends the preflight's token-absence call (2026-11-25); issue #615 moves the CLI's working
  directory out of the work area, and issue #614 accepts the CLI's built-in read-only Bash commands
  (2026-11-25); issue #632 mints the publish job's App token with no `permission-*` input (2026-11-26);
  issue #661 adds row 13's inputs that pass loading and row 14's second fuzz target (2026-11-26);
  issue #658 fixes rows 3 and 10's scans and adds the history scan's ignore file (2026-11-26);
  issue #687 derives the Go row 2 builds govulncheck with from go.mod at install (2026-11-27);
  issues #625 and #627 drop probe 5's two calls the CLI refuses, correct the scrub's premise, replace
  the model job's `actions/checkout` with a `git` fetch by absolute path, add `tools/` to the layout and
  record the residuals that remain (2026-12-01); issue #627 turns setup-go's cache off, and the
  golangci-lint action's, in every workflow (2026-12-02); issue #847 pins the record and verify steps
  line by line, refuses a node that is no regular file and holds the publish job to the
  steps-within-job rule (2026-12-03); PRD #175 milestone 3 enables the schedule, adds the staleness
  check and the cron-derived gap check, and issue #634 narrows the App token to four `permission-*`
  inputs again (2026-12-11); issue #984 reverts that narrowing, as the amendment documented, after the
  first run with it could not write the report's branch (2026-12-13, the note under that amendment);
  issue #1000 gives the checks job the secrets reader App's read-only token for row 15's names and fetches
  agent-ci's called AI review workflow into the results, and issue #986 records why the narrowed token's
  branch write was refused as still open (2026-12-14); issue #1011 lets the cosign and OpenTofu pin
  checks verify their pins only when a pull request touches them, while they still report on every one
  (2026-12-15, the amendment at the end of this record)
- Date: 2026-11-21, amended 2026-11-22 to 2026-12-03, 2026-12-11, 2026-12-13, 2026-12-14 and 2026-12-15
- Amended by [ADR 0057](0057-split-the-makefile-into-the-template-core-and-mk-files.md) (2026-12-10):
  `tools/go.mod` is gone, so actionlint is a pinned release and rows 2 and 3 no longer touch `tools/`
  (the amendment at the end of this record)

## Context

PRD #175 ([`prds/done/175-scheduled-security-audit.md`](../../prds/done/175-scheduled-security-audit.md)). Every
change to `shift2eu` is reviewed as a **diff**: each unit's `security-audit` pass, the AI reviewer
([ADR 0033](0033-review-pull-requests-with-an-ai-reviewer-that-only-comments-or-requests-changes.md)),
the maintainer's approval, and gosec, govulncheck and CodeQL in CI. Nothing looks at the whole tree, its
git history and the **released** artifacts as an attacker would, tests the released CLI with hostile
input, checks a release end to end against [the verification guide](../guide/verify-releases.md), or
notices a new advisory against a dependency nobody touched. Users have no `SECURITY.md`.

The forces:

- **The repository is public.** A finding written to a pull request, an issue, a workflow log or an
  artifact is disclosed the moment it is written, before the maintainer reads it.
- **The audit reads hostile input**: advisory text, scanner output, release files, the repository itself.
  A model that reads them can be steered by them.
- **The audit must stay read-only**: it never fixes, never touches a cloud, and writes to GitHub only
  what it must to report.
- **The model's budget is a subscription** shared with the agents and the AI reviewer.

This record holds the design **as far as it is known before milestone 2**, the workflow. PRD #161
milestone 4, the AI reviewer, has merged since the PRD was written: its workflow,
[`.github/workflows/ai-review.yml`](../../.github/workflows/ai-review.yml), and ADR 0033 are the pattern
milestone 2 reuses for the `main`-only environment, the App token minted in the workflow and the pinned
Claude Code CLI on the subscription. The scope note of 2026-11-20 applies throughout: the server is no
longer released ([ADR 0037](0037-retire-the-http-api-and-release-the-cli-alone.md)), so the audit covers
the CLI's release archives and its signed image, and no server, OpenAPI document or server harness.

The maintainer decided where it runs, the model, the tools, the report pull request and the cadence on
2026-11-18 (issue #175 and PR #273), and accepted the PRD's recommendation on Decisions 1 to 7. The
maintainer confirmed one further rule on 2026-11-21 at PR #444's review: Decision 2's, that the
public report says only **whether** private findings exist, and the per-check coverage rule that
follows from it.

## Decision

**A GitHub Actions workflow on `main`, `scheduled-security-audit.yml`, audits the repository and its
latest published release on a schedule and when the maintainer starts it, in three jobs on fresh
GitHub-hosted runners: a checks job with no model and no write credential, a model job that triages the
checks' results with Claude in a sandbox, and a publish job whose committed, model-free script alone
decides what is public and alone holds the audit App's token. The results go to a dated public report in
a docs-only pull request, to draft security advisories for private findings, and, after the maintainer
has merged a report, to `security` issues for its public findings.** The model's instructions are the
`security-audit-run` skill ([`.claude/skills/security-audit-run/SKILL.md`](../../.claude/skills/security-audit-run/SKILL.md)),
which links to `security-audit`'s checklist and is distinct from it.

### Scope

- **Audited:** the repository on `main`, its tree and full history; the latest published release: its
  archives, `checksums.txt`, the CLI's image, its attestations and SBOM; `.github/`, `.claude/`, `.pi/`,
  `.dot-agent-deck.toml` and `dev/` as attack surface.
- **Not audited:** other repositories, dependencies' own code beyond their advisories, GitHub's and
  GHCR's services, any cloud. The audit holds no cloud credential.
- **Writes:** the report pull request (`docs/security/` only) and draft security advisories (created and
  updated, never published), both through the audit App's token in the publish job; `security` issues
  for public findings of merged reports. Nothing else: no fix, no code or `testdata/` change, no comment
  on or closing of other issues and pull requests, no release, tag, package, published advisory or CVE
  request.

### The model and its authentication

- **Claude Fable 5.2** (`claude-fable-5-2`), effort high, through the Claude Code CLI.
- It authenticates with a **Claude Code OAuth token** the maintainer creates with `claude setup-token` on
  their own machine, under the subscription the agents already use, stored as the secret
  `CLAUDE_CODE_OAUTH_TOKEN` of the `security-audit` environment only, and referenced only in the model
  step's step-level `env:`. No API key, as in ADR 0033.
- **Usage limits are shared** with the agents in the VM and with the AI reviewer. An audit run can slow
  them, and they can exhaust the limit a run needs. The scheduled time, early on a UTC morning, is
  chosen for when the agents are usually idle; the maintainer picks a quiet time for a run started by
  hand. A run stopped by the limit fails visibly and is recovered by a new manual run.
- The token expires; the runbook records its creation and expiry, and how to rotate it.

### The cadence and the values derived from it

**Monthly**, with the cron `17 4 3 * *` (04:17 UTC on the 3rd of each month; GitHub evaluates cron in
UTC), enabled only after the first manual run's report is merged (milestone 3). The cron is the only
place the schedule is set, and no name carries the cadence: no file, job, step, skill, secret, label or
branch name. A cadence change edits exactly these values and renames nothing:

- the cron, and its copies that pin it: `auditScheduleCron` in
  `test/architecture/internal/check/auditworkflow.go`, the cron of the checker's fixture
  `test/architecture/internal/check/testdata/auditworkflow/valid.yml`, the tests' accepted workflow's
  constants `auditScheduleTrigger` and `auditCron` and the cron its doc comment of the accepted shape
  spells, in `test/architecture/internal/check/auditworkflow_test.go`, and the cron the comment above
  `GapThresholdDays` names in `ci/auditpublish/internal/publish/vocabulary.go`;
- the **38-day gap threshold** (the longest month, 31 days, plus 7 days of slack), in the staleness check
  of the `release-tag` and `dispatch` skills and in the publish script's gap flag;
- Decision 7's delay before a merged report's public findings become issues (up to one cadence);
- this record;
- the cadence text in [`docs/security/README.md`](../security/README.md), the one user-facing text that
  states it. `SECURITY.md`, the skill, the report template and the runbook link to it.

*Why monthly:* a monthly report keeps a dated record of the posture at about a quarter of the reviews and
subscription usage of a weekly one, and a run by hand covers a release or an advisory between two runs.

### Who can start a run

- The workflow triggers on `schedule` and `workflow_dispatch` only, and its `workflow_dispatch` takes no
  inputs. Anyone with Actions write can start a run, but only the maintainer's, who owns the repository,
  does anything: in anyone else's, every job is skipped. No login is hard-coded.
- **One guard condition**, used verbatim by every job's `if:` and inside the concurrency group:

  `github.ref == 'refs/heads/main' && github.run_attempt == 1 && (github.event_name == 'schedule' || github.triggering_actor == github.repository_owner)`

- **It skips every re-run.** A re-run of a scheduled run keeps `event_name == 'schedule'` with the
  re-runner as `triggering_actor`, so without `github.run_attempt == 1` anyone with Actions write could
  re-run a past scheduled run. A failed run is recovered by a new manual run, which also keeps an earlier
  attempt's artifacts out of the artifact check.
- The workflow-level concurrency group embeds the same condition, so a run that would be skipped never
  queues behind or cancels a real one:
  `group: ${{ <guard condition> && 'scheduled-security-audit' || format('skipped-{0}', github.run_id) }}`,
  with `cancel-in-progress: false`. A run started while another is in progress waits for it.
- **If the repository is transferred to an organisation**, `github.repository_owner` becomes the
  organisation, which never triggers a run, so manual runs then fail closed (every job skipped) while
  scheduled runs still run. The guard has to be revisited then; it never opens up by accident.
- All three jobs run in the `security-audit` environment, whose deployment branch policy is `main` only,
  so a run on another ref never receives a secret or variable.

### Three jobs, two keys

| Job | Runs | Holds |
|---|---|---|
| **checks** | every networked check and every piece of untrusted code (release binaries, the image, fuzz targets), in containers without network where it runs release code | `GITHUB_TOKEN` with read scopes only; the model key's **public** half |
| **model** (`needs: checks`) | no check, no release code, no container; the model in Claude Code's sandbox | the subscription token, in the model step only; the model key's private half; the publish key's public half |
| **publish** (`needs: model`) | `main`'s committed publish script only, and gitleaks over the text it is about to publish | the publish key's private half; the audit App's key; the fingerprint key |

- Nothing crosses between the jobs but **two ciphertexts**, encrypted to two key pairs of a pinned
  encryption tool (`age` or an equivalent milestone 2 names): `checks-result`, encrypted to the **model
  key**, and `model-result`, encrypted to the **publish key**, each an artifact with a one-day retention,
  downloaded by exact name after a listing that fails closed on any unexpected or duplicate artifact. No
  job output, cache or other artifact crosses.
- *Why ciphertext and not job outputs:* a public repository's artifacts are downloadable by anyone, and a
  job output is plaintext one `echo`, `set -x` or debug-logged re-run away from the public log;
  ciphertext stays harmless wherever it ends up. Anything in the checks job could forge a ciphertext with
  the public half, so each receiving job treats what it decrypts as untrusted input.
- No raw tool output, transcript or private finding reaches a workflow log or a readable artifact. The
  logs show the audited commit and tag, tool versions and that a job finished; the publish job alone
  prints the public total and whether private findings exist, never their number.

### The checks and what the model does

| # | Check | Job, run by | Network |
|---|---|---|---|
| 1 | Record the `main` SHA and the latest release tag | checks, workflow step | GitHub reads |
| 2 | Download pinned tools, verify their checksums (govulncheck built with the Go go.mod's go line names, read at install, issues #658 and #687); `go mod download` for the module and `tools/`; trivy's database | checks, workflow step | yes |
| 3 | govulncheck (source) and osv-scanner on the module and `tools/`; govulncheck held to go.mod's Go first (issue #658) | checks, workflow step | vulnerability databases |
| 4 | gitleaks on the full history, `--redact`, minus the closed false hits of the root `.gitleaksignore`, which only the maintainer's review grows (issue #658) | checks, workflow step | no |
| 5 | zizmor and actionlint (kjanat/actionlint, the release `dev/actionlint.sh` pins, since issue #576) on `.github/workflows` | checks, workflow step | GitHub reads only |
| 6 | OpenSSF scorecard, read-only (no publishing, no `id-token`) | checks, workflow step | GitHub reads |
| 7 | The release's `checksums.txt`, `gh attestation verify` on every file, `cosign verify` of the image and its provenance and SBOM attestations; the latest release and the image's `latest` tag agree | checks, workflow step | yes |
| 8 | Image pulls from GHCR | checks, workflow step | yes |
| 9 | `govulncheck -mode=binary` on every release binary (read, not run) | checks, workflow step | vulnerability database |
| 10 | trivy on the image and its SBOM, from the downloaded database; each subcommand only the flags the pinned release accepts for it (issue #658) | checks, workflow step | no |
| 11 | The image runs as non-root, with a read-only root filesystem and no shell where none is expected | checks, containers | no |
| 12 | Dropped: the server is no longer released (ADR 0037) | none | no |
| 13 | The CLI on hostile inventory files | checks, container, `--network none` | no |
| 14 | Time-boxed `go test -fuzz` of the committed `Fuzz*` targets (`internal/adapter/report/htmlreport`'s `FuzzReportEscaping` and `FuzzInventoryDecoding`, `internal/adapter/report/pdfreport`'s `FuzzReport` and `FuzzTaggedReport` today, Decision 5; issues #661 and #1016), the 25-minute budget shared across every target | checks, container, `--network none`, `GOPROXY=off` | no |
| 15 | Supply-chain reads: action pins and workflow `permissions`, rulesets and environments as the `release-tag` skill reads them, Renovate's state (its Dependency Dashboard issue, and its open pull requests through `repos/{owner}/{repo}/pulls?state=open`, `renovate[bot]`'s alone, up to ten pages of 100, issue #660), dependencies changed since the last report; the secret and environment variable names through the secrets reader App's token, and agent-ci's called AI review workflow at the commit `ai-review.yml` pins (issue #1000) | checks, workflow step | GitHub reads |
| 16 | Encrypt the raw results to the model key, upload `checks-result` | checks, workflow step | artifact upload |
| 17 | Check the artifacts, download and decrypt `checks-result` into the audit directory, copy the checkout; stop Docker and remove the runner user's sudo rule; the sandbox preflight | model, workflow steps | tools, artifact download |
| 18 | The `security-audit` checklist across the whole tree, a review of what the agents may run, triage of rows 3 to 15 with a PoC or precise trace for each finding, the status of the last report's public findings, the structured result | model, Claude Code, sandboxed | Bash: none (enforced); Claude Code: the model API only, by configuration, not enforced |
| 19 | Encrypt the result to the publish key, upload `model-result` | model, workflow step | artifact upload |
| 20 | Check the artifacts, download and decrypt `model-result`, validate, classify, scan, publish | publish, its script | GitHub writes through the App |

Scorecard's checks that need admin read are reported "not run (needs admin read)"; crash inputs and PoCs
go only into the encrypted results or an advisory, never into `testdata/`. Fuzzing is "not run (no
`Fuzz*` targets)" only when the tree holds no committed fuzz target that CI runs too (Decision 5); it
holds two, both in `internal/adapter/report/htmlreport`'s tests: `FuzzReportEscaping`, the HTML
reporter's escaping, and, since issue #661, `FuzzInventoryDecoding`, the inventory decoder and every
accepted inventory's assessment, three reports and three comparison reports, with the inventory file's
name fuzzed too (issue #671). Each run fuzzes each for 10 minutes, within the
step's at most three targets. *Amended 2026-12-15 (issue #1016):* the tree holds four targets, the PDF
reporter's `FuzzReport` and `FuzzTaggedReport` beside the two above, and the step shares its 25 minutes
of fuzzing across every target, 1500/min(N, 5) seconds each (375 each today), rotating five of them by
the run number once more than five exist (The containers, below).

### The disclosure rules the publish script enforces

The report pull request is public the moment it opens, so the publish script, not the model and not the
maintainer's later review, decides what is public, from each finding's severity, confirmation and
category alone:

- **Private** (one draft advisory each, never published by the audit): critical, high or medium;
  unconfirmed, suspected medium or above; category injection, authentication bypass, credential exposure
  or remote code execution, whatever the severity; a missing or unknown severity or category; and every
  secret gitleaks finds in the history, named by commit and rule only, marked "unconfirmed: maintainer to
  check" and never tried against its service.
- **Public**: confirmed low or informational findings, hardening included, in the report, and after the
  report is merged one `security` issue each (Decision 7); unconfirmed low or informational ones in the
  report's "needs investigation" list.
- The model may make a finding more private, never less. The public report, the pull request's title,
  body and commit message, and the publish job's summary say only **whether** private findings exist
  ("handled privately", "not filed" or "none"), never how many; a check whose only findings are private
  reads "run", like a check with none.
- **The category vocabulary is closed.** A finding's category is exactly one of: `injection`,
  `authentication bypass`, `credential exposure`, `remote code execution` (the four private categories),
  `supply chain`, `dependency vulnerability`, `configuration`, `hardening`, `denial of service` and
  `information disclosure`. Any other value is unknown, so the finding is private. Every gitleaks hit and
  every secret, token or key found anywhere is `credential exposure`; every instruction embedded in an
  input is `injection`. The `security-audit-run` skill gives the model this list, and milestone 2's
  result schema and publish script adopt the same list.
- Every advisory, issue and fingerprint the script matches is one the audit App wrote; it never touches a
  private vulnerability report (`triage` state) or another's issue.

**Residual risks**, accepted:

- **The model fills severity, confirmation and category**, which the script reads. A model that
  mislabels a finding, or is led by hostile input to call a critical one "low, hardening", makes it
  public the moment the pull request opens. The category floor and the private default for anything
  unknown narrow this; they do not close it. The maintainer's review of each report is the last check,
  after publication.
- **The private-findings flag still says that something exists.** It is one bit, kept steadier by being
  set whenever a private finding is reproduced, even one the maintainer dismissed, but a reader can still
  see it change.
- **An earlier report's false positives shape later runs.** The model never skips a finding and never
  writes a fingerprint; it may only propose a dismissal, as a one-line reason on a finding. A proposed
  dismissal only adds a False positives row: the finding stays in that run's findings table and is
  handled as any finding, Decision 7 included. The drop applies only from a later run, after the
  maintainer has merged the report that holds the row: the merge is the human gate on every
  suppression. The publish script computes every fingerprint from rule, file and sink, writes the rows
  and carries them forward, and drops a later finding only when its computed fingerprint matches a row
  exactly and the finding is low or informational in a category that is not private. But the model
  supplies the fingerprint's inputs (rule, file and sink) and the severity the floor tests, so the exact
  match stops accidental drops, not steered ones. The proposed reason is model text, which hostile
  input could steer, so a merged report could hide a low finding from every later run. The real bound
  is the severity and category floor; private false positives are never listed (they stay with the
  advisories), and the maintainer's review of each report, its False positives section included, stays
  the check.
- **The model step's network is limited to the model API by configuration, not enforced** (Decision 6).
  The model's Bash commands have no network, enforced by the sandbox; Claude Code's own connections are
  held to the model API only by its settings, which milestone 2 details.

### The audit App's permissions and their side effects (Decision 1)

The audit App `shift2eu-audit`, installed on this repository alone, holds **Contents write, Pull requests
write, Issues write and Repository security advisories write**, nothing else: no Actions or Attestations
read (the jobs' read-only `GITHUB_TOKEN` reads), no Workflows permission (it can never change
`.github/workflows/`), no Administration read (scorecard's admin checks are "not run" instead, so no App
credential reaches the checks job). Its token is minted only in the publish job. *Amended 2026-12-14
(issue #1000):* the checks job now holds one App credential, the secrets reader's, a second App's token
narrowed to Secrets read and Environments read for row 15's names reads alone; the audit App's token is
still minted only in the publish job (the amendment at the end of this record).

**The token asks for no permission of its own** (issue #632, amended 2026-11-26). The publish job's mint
step (`actions/create-github-app-token`) passes no `permission-*` input, so the installation token
inherits exactly the App's grants above (and Metadata read, which every App holds), and no `owner` or
`repositories` input, so the action scopes it to the current repository alone (its README at the pinned
commit: "If `owner` and `repositories` are empty, access will be scoped to only the current repository").
`test/architecture` refuses any `permission-*` input on the step, and any other key but `client-id` and
`private-key`. The step used to ask for four, `contents`, `pull-requests`, `issues` and `security-events`,
each `write`; the App has never held Code scanning alerts (`security_events`), and no endpoint of the
publish program needs it, so the first full run, 45780739586 on 2026-11-26, passed the checks and model
jobs and failed only at this step ("The permissions requested are not granted to this installation").
Dropping `security-events` alone would have left the token without Repository security advisories write,
which the publish program needs for its draft advisories: the action declares no
`permission-repository-advisories` input (its inputs are generated from GitHub's `app-permissions`
schema, which has no `repository_advisories` key), and whether the installation-token API accepts the
undeclared value the action would still forward cannot be checked offline, while a wrong guess costs
another failed run (answered 2026-12-13, issue #984: the mint accepted the key and the token was issued;
see the note under the issue #634 amendment. *Corrected 2026-12-14 (issue #986):* that is the mint's
answer, not the documentation's: GitHub's documented `permissions` body lists no `repository_advisories`
key, and the action's README names no such input). **The trade-off:** the token no longer narrows the App's grants, so the App's
installation permissions are the token's whole bound; a permission added to the App later reaches the
token at once. Two bounds hold it instead. The first is the App's grants and installation scope, which
the maintainer re-checks on every run (`docs/dev-environment.md`, the scheduled audit's step 9: the App's
and the installation's permissions exactly contents, issues, pull_requests and repository_advisories
write and metadata read, the installation's repository selection `selected` with this one repository),
not only once at setup (step 1). The second is the publish program's fixed endpoint table
(`ci/auditpublish/internal/github/endpoints.go`), which every GitHub call of the token's one holder, the
publish step, is checked against, so a grant the App holds beyond the table's endpoints is never used.
A possible follow-up, not decided here: once one run can test it, the token could be narrowed again by
passing `permission-repository-advisories: write` (which the action forwards although it declares no
such input) with `permission-contents`, `permission-pull-requests` and `permission-issues`, each
`write`, and the check could go back to an exact allow list of those four inputs. *Amended 2026-12-11
(issue #634):* that follow-up is now taken; see "Amendment: the schedule, the staleness check and the
App token's four permissions" at the end of this record, which supersedes this paragraph's first
sentence. *Amended 2026-12-13 (issue #984):* the follow-up is reverted, and this paragraph holds again
as written: with the four inputs, the first run could not write the report's branch (the note under
that amendment). *Amended 2026-12-16 (issues #986 and #1014):* the four inputs are asked for again, and
the report commit is parented on main's head read at publish time; see "Amendment: the narrowed token
again, and the report commit on main's head" at the end of this record, which supersedes this
paragraph's first sentence.

What those permissions also allow, beyond what the audit needs, and what narrows each:

| Permission | Also allows | Narrowed by |
|---|---|---|
| Contents write (App permissions cannot be narrowed to a path or branch) | creating releases and tags other than `v*`, deleting and merging into unprotected branches, `repository_dispatch` | the token exists only in the publish job, which runs only `main`'s committed script and calls a fixed set of endpoints; the `security-audit/**` branch ruleset (only the App writes there; an admin only through a temporary bypass the runbook adds and removes); a required check that fails an App pull request touching anything outside `docs/security/`, in a new ruleset on `main`; a branch ruleset on `~ALL` excluding the default branch (`Protect main` guards it; including it blocked every merge) and `security-audit/**` that restricts creations, updates and deletions to its bypass actors (the maintainer's admin role, the agents App, Renovate, the release-please App), never the audit App; optionally a `**` tag ruleset that lets only the release App create tags |
| Pull requests write | submitting reviews, `APPROVE` included | `Protect main` requires the code owner's approval, so the App's never counts; the script never calls the review endpoints |
| Repository security advisories write | publishing an advisory and requesting a CVE: disclosure | every advisory `state` the script sends is hard-coded `draft`, and it never calls the publish or CVE endpoints |

The App is in no bypass list but the `security-audit/**` branch ruleset's. The required check is the job
`Audit report paths` of `.github/workflows/audit-paths.yml`, which runs `.github/scripts/audit-paths.sh`
under `pull_request_target`: main's copy of the workflow and the script runs, from a checkout of main, and
the pull request's commits are fetched as git objects and diffed, never checked out or executed. Under
`pull_request` the pull request's own copy of the script would run, and the App, which holds contents write
though not the Workflows permission, could change it and pass its own check. The job's token reads
contents only, it uses no secret, and the repository is public, so the fetch needs no credential.

The fence applies to an audit pull request, keyed on any of three fields of the event: its author is
`shift2eu-audit[bot]`, its sender is (the App's contents write lets it push a commit onto another author's
pull request), or its head branch starts with `security-audit/`. An audit pull request must be based on
`main`, and may add or change only regular, non-executable files under `docs/security/` with no path
component starting with a dot (a `.gitattributes` there could set `export-ignore` or `export-subst` on
the reports the release archives ship). The workflow runs on `opened`, `synchronize`, `reopened` and
`edited`, with no branch or path filter: retargeting a base branch is an `edited` event, so a pull
request that passed into another branch and is then retargeted to `main` is judged again rather than
keeping a stale green check. The ruleset requires `Audit report paths` from the GitHub Actions integration
(`integration_id` 15368), so a status of that name from another App does not count.

Residual risks of the check:

- The App's contents write lets it push to any branch no ruleset protects, including a commit onto
  another author's pull request or a branch with no pull request yet. The sender key fails only the run
  of the App's own event: a later event by another sender (a push on top, an `edited` title or body
  change, a close and reopen, a human opening the pull request later) runs the check again with a
  non-App sender and passes it, with the App's commit still in the pull request. The fix is a branch
  ruleset, part of runbook step 5 by default and created before the audit-paths ruleset goes active: it
  targets `~ALL` excluding the default branch (`~DEFAULT_BRANCH`) and `security-audit/**`, restricts
  creations, updates and deletions (`creation`, `update`, `deletion`), and has as bypass actors every legitimate pusher (the maintainer's admin role (`RepositoryRole` 5), the agents
  App `shift2eu-agents`, Renovate, the release App `shift2eu-release`) and not the audit App, which can
  then write only `security-audit/**` branches. The default branch stays out of its target: `Protect
  main` already guards `main`, and with `main` included the `update` rule blocked every merge into it
  (2026-11-22, PRs #460 and #461). The residual risk is bounded by the fence plus this ruleset; without
  the ruleset, the sender key is only a one-shot signal.
- Denial of service: the App's Pull requests write lets it edit any pull request's title or retarget its
  base, each an `edited` run with the App as sender, so that pull request's required check fails. A
  re-run does not clear it: a re-run of a `pull_request_target` run replays the original event, so the
  sender is still the App and it fails again. It clears on the next event by another sender (the author
  editing the title again, or a close and reopen). It lets nothing in; it only blocks a merge for a while.
- The ruleset pins the integration, not the workflow: another GitHub Actions workflow holding
  `checks: write` could post a check run of the same name from the same integration. The App cannot add
  or change one (it has no Workflows permission); a workflow change that grants `checks: write` is
  reviewed like any other.
- Under `pull_request_target` the workflow file and `github.sha` come from the pull request's base
  branch, not always from `main`. Every pull request into `main`, the only ones the audit-paths ruleset
  requires the check on, runs `main`'s copy of the workflow and of the script; a pull request into another
  branch runs that branch's copy, which could differ. The branch ruleset on `~ALL` (excluding the default
  branch, which `Protect main` guards, and `security-audit/**`) keeps the audit App from changing any
  other branch's copy; without it, the App's contents write could. Retargeting the pull
  request to `main` is an `edited` event that runs `main`'s copy on the same head commit, and that newer
  run decides; until it finishes, the earlier run's result from the other base stands on the head commit.
  Code-owner approval on `main` bounds that window.

### No other App holds Actions write

**No GitHub App installed on the repository other than the release flow's holds Actions write**: not the
agents' App, not the AI reviewer's, not Renovate. Actions write starts a `workflow_dispatch` run, and a
run spends the subscription limit shared with the agents and the AI reviewer and publishes a report pull
request and advisories. The guard condition already skips a run anyone but the maintainer starts, and
every re-run; this rule keeps a second guard. The maintainer checks it before milestone 2 merges and
whenever an App is installed or its permissions change (the runbook's step 6).

### The report index (issue #280)

Each run adds `docs/security/audits/YYYY-MM-DD-<run_id>.md`, its UTC date and run ID, and nothing else
under `docs/`. `docs/security/README.md`, a **sub-index** that `docs/README.md` links, describes that
naming pattern and links the directory `audits/`; names start with the date, so they sort by date, and
the directory listing is the index. `test/docs`' `TestIndexListsEveryPage` accepts it: a page is listed
when `docs/README.md` or a sub-index links it (one level, no chains), and a link to a directory lists
every page directly inside it. `audits/TEMPLATE.md` lives there too, and the publish script and the gap
flag read only names matching the pattern.

*Why not an index line per report:* any index with one line per report, hand-written or generated and
checked, makes two report pull requests from the same `main` edit the same lines, so the second
conflicts once the first is merged, and the conflict cannot be resolved on the App's branch (a maintainer's commit on the
App's branch cannot be approved under `require_last_push_approval` and breaks the App-authored docs-only
check). With the directory link, two reports' pull requests merge in either order.

### What milestone 2 adds to this record

Milestone 2 **amends this record**, not a second one, with: how Claude Code runs in Actions (Decision 3:
the AI reviewer's pinned CLI where it meets the PRD's requirements, the audit's own launcher where it does
not, and why); its sandbox, settings file, permission mode and audit directory; how the runner's
user-namespace restriction is handled; the sandbox preflight's six probes and the model-free step that
stops Docker and removes the runner user's sudo rule; the encoded-run thresholds (the minimum length L and
the entropy N) and the encoded-token residual risk; the encryption tool and the artifact handling; the
Actions-cache residual risk; the container flags; the time budget; the checks job's exact read scopes;
the App token's exact `permission-*` inputs; the finding limit; the publish script's false-positive
matching and its derivation of each finding's status; the closed category list in the result schema;
the wrapper's allowed commands and its scrubbed-environment allow list; and whether the Claude
subscription is a Team or Enterprise plan, so whether server-managed settings could reach the model
step.

Two amendments follow. "The publish program's core" (2026-11-23) settles the publish program's core: the
result schema and its closed category list, the publish script's false-positive matching and its
derivation of each finding's status, the finding limit and the encoded-run thresholds. Then "How Claude
Code runs in the model job" (2026-11-22) covers how Claude Code runs: the shared launcher, the audit's
launcher and its environment, the audit directory, the settings file and its permission mode, the
wrapper, the sandbox preflight, the user-namespace handling and the Claude Code pin. A third, "The
publish program's GitHub side" (2026-11-23), settles the publish program's entry point and its GitHub
side: the package split, the `gh` calling contract and its endpoint table, the fake `gh` its tests run
against, and the subcommands. A fourth, "The workflow" (2026-11-24, PR 5b), settles the encryption tool
and the artifact handling, the jobs' read scopes, the App token's `permission-*` inputs, the time budget
and the Actions-cache residual risk. A fifth, "The checks job's rows 6 to 15" (2026-11-24, PR 5c),
settles the other items of the list above: the container flags, the one tmpfs, the hostile corpus, the
checks job's read scopes and the checks that are not run. A sixth, "The runner image: the move to
ubuntu-26.04" (2026-11-25, issue #568), plans the runner image's move: the conditions, the switch to GNU
coreutils, the image probe and the order.

### The publish program's core (milestone 2, amended 2026-11-23)

The publish job's program is split as the other CI programs are (`ci/aireview`, `ci/claudecodepin`, ADR
0033): a **core** that decides and renders and does no I/O, and an entry point that reads, calls GitHub
and exits. This subsection settles the core, PRD #175 milestone 2's third pull request; the GitHub side
(the fake `gh`, the endpoints, advisories, issues, the artifact listing) and the entry point come in the
fourth, the workflow in the fifth. Where the PRD left a choice open, the choice closest to its security
text is taken, and the reason given.

**Packages.**

- `ci/auditpublish/internal/publish`, the core. It reads nothing and writes nothing: it takes bytes,
  strings and values its caller passes, and returns values and errors. It never reads the clock, the
  environment or a file: the run's date, the audited commit, the run's identity, the fingerprint key and
  the previous reports reach it as arguments. Its depguard rule, `audit-publish-library` (strict), allows
  exactly `bytes`, `crypto/hmac`, `crypto/sha256`, `encoding/base64`, `encoding/hex`, `errors`, `fmt`,
  `math`, `regexp`, `slices`, `strconv`, `strings`, `time`, `unicode` and `unicode/utf8`, and denies
  `os` and `net` with a reason. `encoding/json` is not among them: the core reads JSON with its own
  parser (below). Go's internal rule keeps it out of reach of
  `cmd/` and `internal/`.
- `ci/auditpublish`, the entry point (milestone 2's fourth pull request): a main package that reads the
  decrypted result and the merged reports, the run's variables and the fingerprint key, runs gitleaks
  over the texts the core built, calls the fixed GitHub endpoints through `gh`, and prints the one
  summary line. Its strict rule, `audit-publish-main`, and the forbidigo group for its environment reads
  are set with it; it imports the core and named standard packages only, no third-party package.

**The result schema.** The model writes one JSON file, `result.json` in the work area (the model job's
task names that path, as the `security-audit-run` skill asks; the skill's "the name and the schema the
task gives"). The core's `ParseResult(data []byte, commit string) (Result, error)` accepts it only if all
of this holds, and otherwise returns an error wrapping `ErrResultInvalid` (a `commit` argument that is
not 40 lowercase hex is the caller's, `ErrConfig`):

- at most `MaxResultBytes` (4 MiB) in all, one JSON object and nothing after it;
- no unknown field, no duplicate key at any level, every field present, no `null`, every value of its
  type. encoding/json keeps the last of two keys silently, so a second `severity` could hide behind the
  first, and it turns invalid UTF-8 and a lone surrogate escape into U+FFFD before anything sees them,
  so the core reads the result with a strict JSON parser of its own that keeps every member in order and
  marks an invalid string, and follows at most 8 levels of nesting, the top object being level 1: a
  value at level 8 is parsed, one at level 9 is refused as no JSON value (`depth >= maxJSONDepth`);
- every string valid UTF-8, its cap counted in **bytes**, and **the text rule**, an allow list
  (`textRune`, which `ParsePreviousReport`'s cell check applies too): a field holds only printable
  ASCII, U+0020 to U+007E, and a field marked *multi-line* below that plus LF and TAB; a previous
  report's model cell (location, scenario, fix, a False positives reason) holds only U+0020 to U+007E;
  a fixed row's cells are exactly `—`. Every other rune is refused. A lookalike letter (Cyrillic
  and Greek letters for Latin ones, the fullwidth forms), a combining mark with no glyph of its own, a
  typographic dash or quote the eye reads as an ASCII one, and a rune that renders as nothing or as
  blank space all carry a token past the maintainer's eye and past every pattern, and a list of
  characters to refuse cannot be complete: each Unicode version adds to them. The allow list holds no
  control, no bidirectional, zero-width or invisible character and no space but U+0020, so which kind
  of blank a model puts between two words carries nothing; how many U+0020 it writes still can (the
  ASCII-spacing residual below). The cost is that a model field cannot quote a non-ASCII string, a
  name, an error message or a file's text, as it stands: a quoted non-ASCII character refuses the whole
  run. The fourth pull request's model-job prompt tells the model to write ASCII only;
- at most `FindingLimit` findings. **The finding limit is 100.** One root cause is one finding (the
  skill), so a month's triage of this repository stays far below it; a result above it is a sign of a
  broken or steered run, not of a hundred real findings, and the limit bounds the publish job's
  advisory and issue calls well inside GitHub's secondary rate limits and the job's time budget. Over
  the limit, the whole result is refused, never truncated: a truncation would choose which findings
  survive.

| Field | Type | Accepted |
|---|---|---|
| `schema` | number | exactly `1` (`SchemaVersion`) |
| `commit` | string | 40 lowercase hex, equal to the `commit` argument (the job's `github.sha`) |
| `release_tag` | string | `^v(0\|[1-9][0-9]{0,3})\.(0\|[1-9][0-9]{0,3})\.(0\|[1-9][0-9]{0,3})$`; the entry point checks that it names an existing release |
| `image_digest` | string | `^sha256:[0-9a-f]{64}$`, or empty when the image was not pulled; model text, rendered as a `CodeSpan` and scanned as a model field, so the hex rule refuses a digest that decodes to printable ASCII; the entry point checks it against the release's attested image digest before trusting it (fourth pull request) |
| `tools` | array, at most 16 | objects `{name, version}`, each `name` once |
| `tools[].name` | string | one of `actionlint`, `age`, `claude-code`, `cosign`, `gitleaks`, `go`, `govulncheck`, `osv-scanner`, `scorecard`, `trivy`, `zizmor` |
| `tools[].version` | string | `^v?[0-9]{1,4}(\.[0-9]{1,4}){0,3}$` |
| `checks` | array | exactly one object `{id, ran, not_run}` per check id (Coverage, below), in any order |
| `checks[].id` | string | a check id |
| `checks[].ran` | boolean | |
| `checks[].not_run` | string | empty when `ran` is true, otherwise a why id (Coverage, below) |
| `findings` | array, at most 100 | objects with the fields below |
| `findings[].check` | string | a check id whose `ran` is true |
| `findings[].rule` | string | `^[A-Za-z0-9][A-Za-z0-9._:/-]{0,79}$`: the rule or check that found it (`G304`, `GO-2026-1234`, `gitleaks:generic-api-key`) |
| `findings[].file` | string | 1 to 200 bytes of `[A-Za-z0-9_.+@:/-]`, starting with a letter, a digit, `_` or `.`, with no empty, `.` or `..` path segment: a repository path, the real one with its leading dots (`.github/workflows/ci.yml`, `.dot-agent-deck.toml`, issue #659), a release artifact's name, or for check `history-secrets` the commit's 40 lowercase hex |
| `findings[].line` | number | an integer from 0 to 9999999, 0 when the location has no line |
| `findings[].sink` | string | 1 to 120 bytes of `[A-Za-z0-9_.()*/:\[\]-]`: the function, call or property the input reaches |
| `findings[].severity` | string | at most 16 bytes; any value but the five severities is unknown |
| `findings[].confirmed` | boolean | |
| `findings[].category` | string | at most 32 bytes; any value but the ten categories above is unknown |
| `findings[].private` | boolean | the model's flag: it can only make the finding more private |
| `findings[].scenario` | string, multi-line | 1 to 2000 bytes |
| `findings[].evidence` | string, multi-line | at most 16000 bytes: the PoC or trace, used in a draft advisory only, never in a report or a public issue, since it is the one field the encoded-run refusal does not read |
| `findings[].fix` | string, multi-line | 1 to 1000 bytes |
| `findings[].dismissal` | string | at most 200 bytes, empty when none is proposed |
| `changes` | object | `{dependencies, narrative}` |
| `changes.dependencies` | array, at most 50 | strings of 1 to 160 bytes |
| `changes.narrative` | string, multi-line | at most 2000 bytes |
| `limits` | array, at most 40 | strings of 1 to 300 bytes |

The severity and category values are compared exactly, case included: `High` is unknown. An unknown
value is accepted, not refused, because the PRD makes it private, and refusing it would let a mislabel
stop the whole run; it is never rendered (a private finding's advisory reads "unknown"). There is no
model summary and no private-notes field: the script writes the summary from its own counts, so a model
paragraph cannot hint at a private finding there, and a field the public never sees is not needed.

The accepted result is a `Result{Schema, Commit, ReleaseTag, ImageDigest, Tools []Tool, Checks []Check,
Findings []Finding, Changes, Limits []string}`, with `Tool{Name, Version}`, `Check{ID, Ran, NotRun}`,
`Changes{Dependencies []string, Narrative}` and `Finding{Check, Rule, File, Line, Sink, Severity,
Confirmed, Category, Private, Scenario, Evidence, Fix, Dismissal}` (`Private` is the schema's
`private`). The value rules also run in `RenderReport`, so a `Result` a caller builds by hand reaches no
report that `ParseResult` would have refused. Two findings with the same rule, file and sink are
accepted by `ParseResult` (the finding limit is the bound) but refused by `RenderReport`
(`ErrResultInvalid`): one fingerprint is one finding, and two rows of one fingerprint would make the next
run's previous report unreadable.

**Escaping.** Model text reaches Markdown only inside a **code span** or a **fenced code block**, never
as Markdown of its own. Backslash escapes would not do: GitHub links bare URLs, `www.` hosts, e-mail
addresses, `@mentions` and `#123` references in text it has already unescaped, and a mention or a
reference also writes to another issue's timeline or notifies a person. Inside a code span or a code block
GitHub renders no HTML, image, link, autolink, mention, reference, entity or emphasis. The functions:

- `CodeSpan(s string) string`, inline (a list item, a paragraph): CR LF and lone CR become LF, then every
  LF and TAB becomes one space; the delimiter is a run of backticks one longer than the longest run of
  backticks in the text; the result is the delimiter, one space, the text, one space, the delimiter
  (GFM strips exactly those two spaces, so a text starting or ending with a backtick stays intact). An
  empty text gives `none`, not a code span.
- `TableCell(s string) string`: `CodeSpan(s)` with every `|` written `\|`, which GFM's table parser
  turns back into `|` inside a cell, code spans included; no other byte changes.
- `CodeBlock(s string) string`, multi-line (an advisory's or an issue's body): CR LF and lone CR become
  LF; the fence is a run of backticks at least three long and one longer than the longest run of
  backticks in the text, with the info string `text`; the text follows on its own lines, ending with
  one LF (a text that already ends in LF gets no second one), then the fence. No line of the text can
  close it.

Every other byte of a published text is the script's own: headings, labels, the fixed vocabularies,
dates, the run's URL, the SHA, the tag, the counts and the fingerprints. The image digest is model text
although the schema narrows it to a digest's shape, so it is a `CodeSpan` and a model field. A finding's
location (`file:line`) is model text although the schema narrows its bytes: a file such as
`www.example.com/x` or `a@example.com` would be a link outside a code span, so the location is a
`TableCell` like the scenario and the fix. A tool's version is a `CodeSpan`; its name, from the closed
list, is the script's. The control and invisible
characters above never reach these functions, because `ParseResult` refuses them. An issue's title and an
advisory's summary are fixed templates with no model text (the fourth pull request builds them):
`Security audit finding fp-…: <category> (<severity>)` for an issue, and `Audit finding fp-…
(<severity>, <category>)` for an advisory, `unknown` in place of an unknown value.

**The disclosure table.** `Place(f Finding) Placement` derives each finding's place from its check,
severity, confirmation, category and the model's flag alone, and the first matching row decides:

| # | When | `Placement` |
|---|---|---|
| 1 | `check` is `history-secrets` (gitleaks on the history) | `PlacementAdvisoryHistorySecret`: a draft advisory naming the commit and the rule only, "unconfirmed: maintainer to check" |
| 2 | the severity or the category is unknown | `PlacementAdvisory`, or `PlacementAdvisoryUnconfirmed` when not confirmed |
| 3 | the category is `injection`, `authentication bypass`, `credential exposure` or `remote code execution` | as row 2 |
| 4 | the severity is `critical`, `high` or `medium` | as row 2 |
| 5 | the model's `private` is true | as row 2 |
| 6 | confirmed, low or informational | `PlacementPublic`: the findings table; after the merge, one `security` issue |
| 7 | not confirmed, low or informational | `PlacementInvestigation`: the "needs investigation" list, no issue |

`Placement.Private() bool` is true for the three advisory placements, and for any value that is none of
the five: the zero `Placement` is none of them, so a placement nobody set fails closed. Nothing a finding
holds can move it up this table: the model's flag is read only to make a finding private (row 5).

**Fingerprints.** `Fingerprint` is `fp-` and 12 lowercase hex characters: the first 6 bytes of a digest of
the input `"shift2eu-audit-fingerprint/v1" NUL rule NUL file NUL sink` (NUL is the byte 0x00, which none
of the three fields may hold, so the encoding is unambiguous; the version prefix lets a later change of
the input start a new series on purpose). `PlainFingerprint(rule, file, sink string) Fingerprint` uses
SHA-256, for a public finding and for every false-positive match. `KeyedFingerprint(key FingerprintKey,
rule, file, sink string) (Fingerprint, error)` uses HMAC-SHA-256 with `AUDIT_FINGERPRINT_KEY`, for a
private finding. The key is the secret's value as bytes, unchanged; `NewFingerprintKey(b []byte)
(FingerprintKey, error)` refuses fewer than 32 bytes (`ErrConfig`), the runbook's minimum; a
`FingerprintKey` formats as a placeholder, never as its bytes. A key that was never set, the zero
`FingerprintKey` or any shorter than 32 bytes, is refused (`ErrConfig`, naming no byte) by
`KeyedFingerprint`, which returns no fingerprint beside the error, since an HMAC under an empty key is a
digest anyone can compute, and by the scans, since an empty key would match every text. A private
finding is never given a
plain fingerprint anywhere public, so nobody can test a guess at its rule, file and sink against the
committed script. A finding's line is not an input: a finding keeps its fingerprint when code above it
moves.

**Status and false positives**, derived from the **previous report**: the newest file in the checkout's
`docs/security/audits/` whose name matches `^[0-9]{4}-[0-9]{2}-[0-9]{2}-[1-9][0-9]{0,19}\.md$`, by date
and then run ID as a number: `NewestReport(names []string) (string, bool)` picks it from the directory's
listing, comparing the dates as the name's digits (no calendar check there; `ParsePreviousReport` refuses
a name whose date is no real date) and the run IDs as numbers, and returns false when no name matches.
The checkout is `github.sha` on `main`, so every report read is one the
maintainer merged. `ParsePreviousReport(name string, data []byte) (Previous, error)` reads its findings
table, its needs-investigation list and its false positives by their fingerprint cells and their fixed
vocabulary cells, keeps the three model cells of each `new` or `open` row byte for byte, and returns an
error wrapping `ErrPreviousReport` when one of the parts it checks breaks its rule; with no such file,
the run is the first. It checks exactly these parts, and no other text of the report: the title of the
name's date; the eight `##` sections in order and no other heading; each table's exact header and
delimiter; seven cells per findings row, a fingerprint, a public severity, a public category, a status,
and three cells that are each exactly what `TableCell` writes for a text of printable ASCII
alone (the text rule), or `—` three times on a `fixed` row; one private-findings line in the section and the same one
in the Summary; two cells per False positives row, the reason exactly such a `TableCell`, which is then
carried forward byte for byte; no fingerprint twice. **The first-report rule**: when the Changes section
holds the line "First report.", that line must be the section's only line before the dependencies' line
(`Dependencies changed since the last audit:`), as `RenderReport` writes it; anywhere else, or beside
other lines, it is refused. A first report must not contradict itself either: it holds no status but
`new` and no False positives row that is none of its own findings. The Summary's sentence and counts,
the Scope, the Coverage table, the Changes section's other lines and the Limits are not checked; nothing
of them is carried. `Previous` is opaque and marked as parsed by `ParsePreviousReport` alone; a
`*Previous` that `ParsePreviousReport` did not return, the zero `Previous` or one built inside the
package included, is refused by `RenderReport` (`ErrPreviousReport`). For the kept public findings
(placements 6 and 7):

- not in the previous report: `new`;
- in its findings table as `new` or `open`: `open`, and in Changes since the last audit "still open";
- in its findings table as `fixed`: `open`, and "regressed";
- placed public and only in the previous needs-investigation list: `open`, and "still open";
- in the previous findings table as `new` or `open` and not found in this run: a row `fixed` in this
  report's table (fingerprint, severity, category and status; the other cells `—`), and "fixed". **The
  fixed-row rules**: a finding this run found is no fixed one, whatever happened to it: a finding placed
  private this time (it gets the carried row below), or dropped as a false positive (it keeps its
  carried False positives row), gets no `fixed` row. One the previous report listed and also
  dismissed, which this run does not find at all, does get one;
- **the carried row**: in the previous findings table as `new` or `open`, and placed private in this run
  (the same plain fingerprint): the report keeps a row for it, status `open`, with the previous report's
  severity, category, location, scenario and fix cells byte for byte, and "still open" in Changes. It
  counts in the public total, under the previous severity, and makes its check read `findings`. None of
  this run's private finding's own values show: not its severity, its category or its text. Without the
  row it would vanish without a `fixed` row, and a reader comparing two reports would learn that a
  public finding had become private. **The carried row is still a statistical tell**: a finding that
  stays public is rendered from this run's text, which a model rarely repeats byte for byte, while a
  carried row repeats the previous report's cells exactly. A reader diffing two reports may so infer
  which open finding went private, more surely when the private-findings line changes in the same
  run. The carried cells are model text and model fields, as on any row;
- a needs-investigation entry is `new`, or `open` when either section of the previous report holds its
  fingerprint; it gets no `fixed` row and no Changes line.

A Changes line reads `- fp-…: still open` (or `regressed`, `fixed`), sorted by fingerprint; a run with a
previous report and no such line says "No public finding changed its status.", after the line naming
the previous report's file. A carried row's line counts, so that sentence never stands beside one.

A finding is **dropped** only when its placement is `PlacementPublic` or `PlacementInvestigation` and its
plain fingerprint equals, byte for byte, a fingerprint in the previous report's False positives section.
A match on a medium finding, a private-category finding or any other private placement drops nothing; a
fingerprint that differs in any character is no match. A dropped finding counts nowhere (table, coverage,
issue, total). The False positives section holds the previous report's rows, carried forward unchanged,
then one row for each kept public finding of this run with a non-empty `dismissal` whose fingerprint has
no row yet; a private finding's dismissal is never written.

**The secret and encoded-token scan.** Before anything is sent, the core scans every text the run would
send, all of them built first: the report, the pull request's title and body, the commit message, each
issue's title and body, each advisory's summary and description. Gitleaks scans the same texts in the
entry point; the core adds:

- **Token and key patterns**, over the whole text: `sk-ant-[A-Za-z0-9_-]{20,}` (Claude OAuth tokens and
  API keys), `-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----` (the App's PEM key and any other),
  `gh[pousr]_[A-Za-z0-9]{36,}` and `github_pat_[A-Za-z0-9_]{22,}` (GitHub tokens; no `\b`, so a letter
  written before the prefix, `Xghp_…`, hides nothing),
  `(?i)AGE-SECRET-KEY-(?:PQ-)?1[0-9A-Z]{58}` (the model and publish keys' private halves, in both forms
  age writes: the legacy X25519 `AGE-SECRET-KEY-1...` identity and the post-quantum hybrid
  `AGE-SECRET-KEY-PQ-1...` identity that `age-keygen` makes by default from age v1.4.0, whose data part is
  the same 58 characters; issue #947),
  the fingerprint key's own bytes, and, over decoded bytes only, a DER private key's start,
  `\x30(\x82..|\x81.|[\x00-\x7f])\x02\x01[\x00\x01]`.
  At this writing, gitleaks v8.30.1, the version the audit pins: its bundled `age-secret-key` rule reads
  only the legacy form, `AGE-SECRET-KEY-1[QPZRY9X8GF2TVDW0S3JN54KHCE6MUA7L]{58}`; check it on every bump
  of the pin. The workflow's history scan and its stdin scan of the result pass the repository's
  `dev/gitleaks.toml`, which adds post-quantum keys in any case and lower-case legacy keys; upper-case
  legacy keys stay with gitleaks' default rule (issue #975, see "Amendment: every gitleaks run passes dev/gitleaks.toml"); the publish program's own
  gitleaks scans run with no `--config` by decision, so for the
  texts it renders the age pattern above, which runs over every one of them first, is the rule that names
  the post-quantum form.
- **The encoded-token check**, over the whole text: every maximal run of at least 16 base64 or base64url
  characters (`=` padding included, `/` included) is decoded with the standard and the URL alphabet,
  padded and raw, dropping one trailing character when the length leaves 1 over 4; every maximal run of
  at least 16 hex characters is decoded, at both even offsets when its length is odd. The decoded bytes
  are matched against the same patterns, and searched once more the same way (a token encoded twice).
  The core reads the two base64 alphabets' runs separately (a `-` next to a `+` would otherwise make a
  run neither alphabet decodes), splits a run after each group of `=` (two encodings written one after
  the other), and decodes it at each of the four alignments, so an encoding that starts inside a longer
  run is found as well; a hex run is decoded at both offsets whatever its length. The DER start is
  matched over bytes, not by a regular expression, which reads runes.
- **The encoded-run refusal**, for **public text only** (the report and the pull request's and issues'
  texts) and only over **model-written fields after escaping**: the renderer returns, with each text,
  the escaped fragments it built from the result. A model field is refused when one of three rules
  holds (`encodedRun`):
  - **The plain class**: a run is a maximal sequence of the bytes `[A-Za-z0-9+=_-]`: every other byte
    ends one, `/`, `.`, `\` and every other separator included, so a path is many short runs, and the
    `\` of an escaped `\|` ends a run as the `|` would. A run of at least `EncodedRunMinLength` bytes
    whose Shannon entropy over its own byte frequencies is at least `EncodedRunMinEntropy` bits per
    character is refused.
  - **The slash class**: the same measure, L and N, of a maximal run of `[A-Za-z0-9+/=_-]`, so standard
    base64, which holds `/`, is one run and not two short ones. It is measured only inside a **word**
    that holds no `.`: a word is a maximal run of non-whitespace bytes, with its trailing ``.,;:!?)]}'"``
    and backticks trimmed first (repeatedly, backticks first), so a secret that ends a sentence or a code
    span is still measured. A word that holds a `.` after the trim, a path such as
    `.github/workflows/claude-code-pin.yml`, is measured by the plain class alone. That is what keeps the
    repository's paths publishable: with `/` in the class, 38 of its 1028 tracked paths held a run that
    reaches N.
  - **The hex rule**: a maximal run of `[0-9a-fA-F]` of at least L characters is refused unless it is
    exactly 40 or 64 characters long (a SHA-1 commit or a SHA-256 digest), and a 40- or 64-character run
    is refused too when its decoded bytes are all printable ASCII (0x20 to 0x7E): a real SHA or digest
    essentially never decodes to that (each byte printable with probability 95/256, so 20 bytes all
    printable about once in 4·10⁸), and a token body written as hex always does.

  Values the script inserts are never model fields: the `main` SHA, the release tag, the run's URL, the
  dates and the fingerprints.
- **L, the minimum length, is 24.** A fingerprint is 15 characters, so L is longer, as the PRD asks; 24 is
  the padded standard base64 length of a 128-bit secret, the smallest worth stealing, and every
  credential the patterns name is longer. Raw or URL base64 of the same 16 bytes is 22 characters, below
  L, so it is not refused (a residual risk, below). Below L, ordinary words and identifiers would trip
  the entropy test.
- **N, the entropy, is 4.1 bits per character.** Single-case hex has 16 symbols, so its entropy never
  exceeds 4.0: the entropy classes never refuse a lowercase SHA or digest, which the hex rule judges
  instead. Mixed-case hex has up to 22 symbols and is refused by the plain class when it reaches N. The rates,
  measured over 200,000 random samples per row, of the refusal reaching a random encoding:

  | Encoding | Length | Class that measures it | Refused |
  |---|---|---|---|
  | base64url, raw, 16 bytes | 22 | plain | 0% (below L) |
  | base64url, raw, 18 bytes | 24 | plain | about 85% |
  | base64url, raw, 21 bytes | 28 | plain | about 98% |
  | base64url, raw, 24 bytes | 32 | plain | about 99.9% |
  | base64url, raw, 32 bytes | 43 | plain | 100% |
  | standard, padded, 16 bytes | 24 | slash | about 80% |
  | standard, padded, 21 bytes | 28 | slash | about 98% |
  | standard, padded, 24 bytes | 32 | slash | about 99.9% |
  | standard, padded, 32 bytes | 44 | slash | 100% |
  | standard, padded, 16 bytes, a `.` in its word | 24 | plain | about 57% |
  | standard, padded, 32 bytes, a `.` in its word | 44 | plain | about 89% |
  | standard, padded, 48 bytes, a `.` in its word | 64 | plain | about 98% |

  A Claude OAuth token, about 100 characters, is always refused. A long identifier with no separator (a
  34-letter camel-case test name can reach 4.2), or a dot-free path-like word of high entropy
  (`abcDEF1234/ghiJKL5678/mnoPQR9012`), also trips it: the refusal then fails closed on a harmless text,
  which costs a run, never a disclosure. **The hex and slash rules cost the same way**: a model field
  that quotes a 32-hex MD5, an undashed UUID (32 hex), an 80-hex Rekor entry UUID, a SHA-384 or
  SHA-512 hex digest (96 or 128 hex) or a go.sum `h1:` hash (standard base64 of 32 bytes in a dot-free
  word) refuses the whole run. The fourth pull request's
  model-job prompt tells the model not to quote them.
- **Tightening the scan needs a manual edit of the latest report.** Every cell of the latest report is
  checked again by the parse (`escapedCell`, the text rule), and a carried cell and a carried False
  positives reason also by the scan, as model fields, in every later run. A later, stricter rule
  refuses, through the parse, any cell of the latest report (a narrower text rule) and, through the
  scan, a carried cell or a False positives reason (a lower L or N, a new pattern), cells an earlier
  report published; since every later run reads them, every later run is refused. The change that tightens a rule
  therefore also edits the latest merged report, in the same pull request, so that its carried cells
  pass the new rule.
- **Advisory text** gets the patterns and the encoded-token check, **not** the refusal: an advisory holds
  PoCs and crash inputs, which are often base64.
- `ScanPublic(body string, modelFields []string, key FingerprintKey) error` and `ScanAdvisory(body
  string, key FingerprintKey) error` return an error wrapping `ErrScanRefused` on any hit, which names no
  text. `ScanPublic` applies the patterns and the encoded-token check to the body and to each model
  field too, so a field is scanned even where the caller's body leaves it out. **On a hit nothing is
  published**, not the report, not an advisory, not an issue, and the summary is exactly `publish
  refused: see runbook`.
- **Residual risk, encoded tokens.** The scan finds a token in the clear, in base64 or hex, or encoded
  twice that way, and refuses high-entropy and suspect hex runs in public text. It does not find:
  - a token split across fields or runs: a separator every 23 characters defeats both entropy classes,
    and a hex chunk of 23 characters or fewer, or one of exactly 40 or 64 holding a single non-printable
    byte, passes the hex rule;
  - a secret below L: raw or URL base64 of 16 bytes is 22 characters and is never refused;
  - a secret that misses N by chance, at the rates of the table above;
  - **a `.` inside a base64 secret's word**: it drops the word back to the plain class, which splits it
    at every `/` and refuses a 32-byte secret about 9 times in 10, not always;
  - a token encoded any other way (base32, percent-encoding, a cipher, a compression);
  - **any secret's raw bytes as 40- or 64-hex runs**: a secret transformed so that at least one byte of
    each 20 or 32 is non-printable (the high bit set, an XOR with a known byte) passes the hex rule as a
    commit or a digest, `image_digest` included. Each run carries 20 or 32 bytes, and a field may hold
    any number of them. The fourth pull request's entry point could require each 40-hex run in a model
    field to name a commit of the repository, which leaves the 64-hex runs;
  - **ASCII spacing**: which runs of U+0020 a model writes is a channel (TAB and LF in a multi-line
    field become U+0020 in a code span): inside a code span the extra spaces show only as a slightly
    wider gap, which the eye does not read. In a code block (the fourth pull request's advisory and
    issue bodies, `CodeBlock`) TAB against spaces and trailing spaces on a line also carry bits; that
    text goes to private advisories and issues, not to the public report.

  A model steered to leak the subscription token could so reach the public report. The model step's
  containment is what keeps the token from the model (Decision 6); the scan is the last line, and runbook
  step 10 rotates the token.
- **Residual risk, fingerprint grinding.** A public finding's fingerprint is the script's own value and no
  model field, but the model chooses its inputs: rule, file and sink. By trying inputs until the plain
  fingerprint's 48 bits begin with bytes it chose, a model can write about 3 chosen bytes (2²⁴ tries
  each, cheap) into every public row's fingerprint, past every scan: up to about 300 bytes in one run at
  the finding limit, enough for a token. The schema's patterns for rule, file and sink, the
  severity floor and the maintainer's review of each report bound it; nothing closes it, and the model
  step's containment is again what keeps the token from the model.

**The coverage vocabulary.** The coverage table lists every check id, in this order, by its fixed name:

| Check id | Check (as rendered) | PRD row |
|---|---|---|
| `dependencies` | govulncheck (source) and osv-scanner | 3 |
| `history-secrets` | gitleaks on the full history | 4 |
| `workflows` | zizmor and actionlint | 5 |
| `scorecard` | OpenSSF scorecard | 6 |
| `scorecard-admin` | OpenSSF scorecard checks that need admin read | 6 |
| `release-integrity` | Release checksums, attestations and signatures | 7 |
| `image-pull` | Image pulls from GHCR | 8 |
| `binary-vulnerabilities` | govulncheck on the release binaries | 9 |
| `image-scan` | trivy on the image and its SBOM | 10 |
| `image-runtime` | The image's runtime settings | 11 |
| `hostile-inventories` | The CLI on hostile inventory files | 13 |
| `fuzzing` | Fuzzing of the committed `Fuzz*` targets | 14 |
| `supply-chain` | Supply-chain reads | 15 |
| `tree-review` | The security-audit checklist on the whole tree | 18 |
| `agent-surface` | What the agents may run | 18 |

A check reads `findings` when it ran and a kept finding with that `check` is placed `PlacementPublic` or
`PlacementInvestigation`; `run` when it ran otherwise, its only findings private included; and
`not run (<why>)` when it did not, the why rendered from its id:

| Why id | Rendered |
|---|---|
| `needs-admin-read` | `not run (needs admin read)` |
| `no-fuzz-targets` | ``not run (no `Fuzz*` targets)`` |
| `timed-out` | `not run (timed out)` |
| `tool-failed` | `not run (tool failed)` |
| `results-missing` | `not run (results missing)` |
| `read-refused` | `not run (read refused)` |
| `image-not-pulled` | `not run (image not pulled)` |
| `declined` | `not run (declined)` |

A finding whose `check` did not run is refused with the result (`ErrResultInvalid`).

**Rendering.** `RenderReport(in ReportInput) (Rendered, error)`, with `ReportInput{Result Result; Run
Run; Private PrivateState; Previous *Previous}` (`Previous` nil for the first report) and
`Rendered{Path, Body string; ModelFields []string}`, writes `docs/security/audits/YYYY-MM-DD-<run_id>.md`
(the run's UTC date, its run ID). `ModelFields` lists every escaped fragment of model text the body holds
(locations, scenarios, fixes, reasons, tool versions, the image digest, dependencies, the narrative,
limits, and a carried row's cells), never a value the script inserts and never a finding's evidence. `RenderReport` checks the result's values and the run
as `ParseResult` and `NewRun` do. Its first line is the one title, `# Security audit report, YYYY-MM-DD`, and its sections are the
template's, in its order, each a `##` heading: Summary, Scope, Findings (with `### Needs
investigation`), Private findings, Coverage, Changes since the last audit, False positives, Limits. Its
only links are `[Security](../README.md)` in the summary and the run's URL in the scope, so
`test/docs`' title and link checks pass on it; model text is in code spans, which those checks skip.

- **Summary**, fixed text: a sentence naming the commit and the tag, with the `[Security](../README.md)`
  link, then the items `- Public findings: <total> (<n> <severity>, ...)` (each severity with a kept
  finding, most severe first; no parenthesis at 0), `- Listed under needs investigation: <n>` and `- `
  and the private-findings line. The tests pin the content, not this wording.
- **Scope**: Commit, Release (tag and the image digest as a `CodeSpan`, or "image not pulled"), Tool versions (one item per
  tool: its name and its version as a `CodeSpan`), Model (`ModelName` `claude-fable-5-2`, `ModelEffort`
  high: the core's constants, not the result's), Run (the run's URL as a link, and the date).
- **Findings**: the table `Fingerprint | Severity | Category | Status | Location | Scenario | Recommended
  fix`, sorted by severity, most severe first (critical, high, medium, low, informational, the schema
  table's order; only the last two can reach it), then by fingerprint, `fixed` rows sorted in with the
  others; the location `file:line` (or `file` when the line is 0) and every model cell a `TableCell`;
  "No public findings." when empty. **Needs investigation**: the same columns and order, "None." when
  empty.
- **Private findings**: exactly one of `private findings: handled privately`, `private findings: not
  filed` or `private findings: none`, from `PrivateState` (`PrivateNone`, `PrivateHandled`,
  `PrivateNotFiled`), which the entry point sets after filing; `PrivateNone` with any private placement,
  another state with none, or a value that is none of the three is an error wrapping `ErrConfig`, from
  `RenderReport` and `RenderTemplates` alike.
- **Coverage**: the table `Check | Coverage`, every check id in the order above.
- **Changes since the last audit**: the per-fingerprint lines above, then the gap line when there is a
  gap, then the dependencies and the narrative as `CodeSpan`s; "First report." when there is no
  previous report.
- **False positives**: the table `Fingerprint | Reason`, "None." when empty. **Limits**: one item per
  limit, "None." when empty.

The fixed templates, `RenderTemplates(in ReportInput) (Templates, error)` with `Templates{Branch,
PRTitle, PRBody, CommitMessage}`, derived from the same input as the report so their total is the
report's, filled only with the run's UTC date, the run ID, the `main` SHA, the release tag, the public
total, the private-findings line and the run's URL, never with model text (the body's items are plain
lines, not a list, and neither the body nor the commit message ends with a newline):

- branch `security-audit/YYYY-MM-DD-<run_id>`;
- pull request title `Security audit report, YYYY-MM-DD (run <run_id>)`;
- pull request body: `Security audit report of run <run_id>, YYYY-MM-DD (UTC).`, a blank line, then the
  items `Commit: <sha>`, `Release: <tag>`, `Public findings: <total>`, the private-findings line and
  `Run: <url>`, a blank line, and `The report adds docs/security/audits/YYYY-MM-DD-<run_id>.md and nothing
  else.`;
- commit message `docs(security): audit report YYYY-MM-DD, run <run_id>`, a blank line,
  `Commit <sha>, release <tag>, public findings <total>, <private-findings line>.` and `Run: <url>`.

The run's URL is `<GITHUB_SERVER_URL>/<GITHUB_REPOSITORY>/actions/runs/<GITHUB_RUN_ID>`, built by
`NewRun(serverURL, repository, runID, date string) (Run, error)`, which refuses (`ErrConfig`) a server URL
other than `https://` and a host name, a repository other than `owner/name` of `[A-Za-z0-9._-]`, a run
ID other than a decimal of up to 20 digits with no leading zero, and a date other than a real
`YYYY-MM-DD`. The public total counts the kept findings placed `PlacementPublic` or
`PlacementInvestigation`, and the carried rows.

**The gap threshold** is one pinned constant, `GapThresholdDays = 38` (the longest month, 31 days, plus 7
days of slack, for the cron `17 4 3 * *`). The Changes section says `Gap in the schedule: the previous
report is <n> days older than this one.` when the previous report's name's date is more than 38 days
before the run's date, counted in whole UTC days from the two dates' Unix seconds, `(run − previous) /
86400`, so a previous date in the year 0001 gives its true gap and not `time.Duration`'s saturated 292
years. A previous report dated after the run is refused (outcome 7), because `NewestReport` would
otherwise pick it on every later run and suppress the gap check. A previous report on the run's own date
whose run ID is equal to or above the run's own is refused too (outcome 7, `ErrPreviousReport`,
`previous report: not before the run`): run IDs grow with time, so it is this run's or a later run's.
Re-runs are skipped (`run_attempt == 1`), so it needs a hand-made or a later run's report merged first.
A `test/architecture` check reads the core's source
and fails `make check` unless `GapThresholdDays` is declared exactly once, as an integer literal, and
equals 38 while the workflow has no `schedule` trigger. Milestone 3, which adds the trigger, changes it
to the PRD's full check: at least the longest gap between two consecutive dates the cron names plus 7
days, for the cron forms `M H D * *` and `M H * * W` only, and the same number in the staleness check of
the `release-tag` and `dispatch` skills.

**Exit codes and the summary line.** The entry point prints exactly one line, to standard output and to
the step summary, chosen by `OutcomeOf(err error) Outcome` from the error's class, never from its text,
and exits with `Outcome.Code()`; `Outcome.Summary()` holds no finding's text, no count of private
findings, no API response and no error message. `OutcomeOf(err)` cannot know a published run's counts,
so the entry point's success path is `OutcomeOf(nil).WithCounts(total, state)`; `WithCounts` leaves any
other outcome as it is, a published outcome whose private findings were not filed is
`OutcomePrivateNotFiled` (exit 5), and a published outcome whose counts were never set, or set to a negative total
or an unknown state, fails closed as `OutcomeFailed`. Outcomes 5, 6 and 8 come from the entry point's
own error classes, `ErrPrivateNotFiled`, `ErrDuplicateDrafts` and `ErrGitHub`, which the core declares
so that `OutcomeOf` selects every row by class; an error wrapping two classes gets the first in the
order scan, result, private not filed, duplicate drafts, previous report, GitHub, configuration. The
outcome names below are the core's internal kinds:

| Outcome | Code | Summary |
|---|---|---|
| `OutcomePublished` | 0 | `audit published: public findings <total>, <private-findings line>` |
| `OutcomeFailed` (any other error) | 1 | `publish failed: see runbook` |
| `OutcomeResultInvalid` (`ErrResultInvalid`, a result that does not decrypt included) | 3 | `result refused: <check>: see runbook` |
| `OutcomeScanRefused` (`ErrScanRefused`) | 4 | `publish refused: <check>: see runbook` |
| `OutcomePrivateNotFiled` (`ErrPrivateNotFiled`, or a published run whose private findings were not filed) | 5 | `private findings not filed: see runbook` |
| `OutcomeDuplicateDrafts` | 6 | `publish refused: duplicate draft advisories: see runbook step 11` |
| `OutcomePreviousReport` (`ErrPreviousReport`: a previous report that is unreadable or not before the run) | 7 | `previous report unreadable: <check>: see runbook` |
| `OutcomeGitHub` | 8 | `GitHub call failed: <check>: see runbook` |
| `OutcomeConfig` (`ErrConfig`) | 9 | `configuration invalid: <check>: see runbook` |

`<check>` is the fixed phrase of the check that refused the run (issue #640, below); a refusal no check
names prints the class's words and `: see runbook` alone.

A refusal line may reveal *that* a private finding exists, never how many there are and never their
kind: the private-state checks (`the private state none, but a finding is private`), the one phrase of
the six checks of a private finding's draft advisory (`a private finding could not be filed as a
draft`) and the advisory scan's `publish refused: an advisory`. That is the disclosure a published run's
`private findings: handled privately` already makes; `publish refused: an advisory` is kept because it
tells the maintainer which text to triage.

Outcome 7's summary names the class and the check, and its two cases have checks of their own: the
unreadable previous report (`the newest report not as the core renders one` and the others of cause 1)
and the one not before the run (`the previous report dated after the run`, `the previous report not
before the run`: dated after it, or on its date with a run ID not below its own). Runbook step 11 lists
which check is which case.

*Changed by issue #640 (2026-11-26).* Two runs (45802249904 and 45808432244) printed only
`configuration invalid: see runbook`, a line about thirty refusals shared, and the maintainer could not
tell which. A refusal's line is now `<class line>: <check>: see runbook` for outcomes 3, 4, 7, 8 and 9
(5 and 6 keep their lines), e.g. `configuration invalid: AUDIT_FINGERPRINT_KEY unset or shorter than 32
bytes: see runbook`; outcome 7's check now tells its two cases apart. The check is named in the form of
what is wrong, from one closed list: the core's `FailedCheck` constants and their fixed table
(`check.go`), each check bound to one class. A refusal site marks its error with `publish.Refuse(check,
err)`; `OutcomeOf` takes the first mark of the outcome's class in the order `errors.As` walks the error
tree, so an outer mark wins over an inner one and a mark of another class is passed over (a GitHub call
that marks whatever it returns is named only when GitHub's failure is the outcome); an error no mark of
its class names keeps the class's line alone. The line still holds no finding's text, no value, no API
response and no error message: a caller can pass only a constant, whose words the table holds, and
`Summary` never reads an error's text. Runbook step 11 lists every check with its fix. In the same
change the private-state checks of `RenderReport` and the advisory checks of `RenderAdvisory` and
`SetAdvisoryStatus` (a finding not private, a fingerprint that is none, a status outside the rule, a
description without its status line) move from `ErrConfig` to `ErrResultInvalid` (`result refused`,
exit 3): under `configuration invalid` they sent the maintainer to the step's secrets and variables,
which none of them reads. Of these, only two private findings with one fingerprint is the model's
result itself; the private-state checks and `RenderAdvisory`'s are internal invariants a result that
matches the schema should never trip, and `SetAdvisoryStatus`'s two (a status none of the four, a
description without a status line) check an existing GitHub draft, not the result, and cannot fire as
the program stands: its one caller, the advisory plan, calls it only after `ParseAdvisoryStatus` read
the draft's status, and with the constant `AdvisoryNotReproduced`. The runbook says to report any of
these invariants if it appears. The six checks of a private finding's draft advisory share one phrase,
`a private finding could not be filed as a draft`, since `two findings with one fingerprint` would tell
the public log there are at least two private findings. `ci/internal/audit`'s lines (`run.go`'s
constant lines, the preflight verdict's `judge.go`) already name their cause, so `auditrun` and the
model step need no change. The two runs printed no check, so their logs do not name the cause; the
workflow and the program do: the publish step's `-reports docs/security/audits` was its only relative
path flag, and `LoadPrevious` refuses a directory that is not absolute and clean on every run that gets
as far as loading the result. The workflow now passes `"${GITHUB_WORKSPACE}/docs/security/audits"` (the
checkout's root, and the step's working directory), and `test/architecture` holds every path flag of
`auditpublish` absolute.

Code 2 is left to the Go runtime's panic exit. Only `OutcomePublished` and `OutcomePrivateNotFiled` have
published anything; the second still fails the job, so GitHub notifies the maintainer. The errors the
core returns name a field's path (`findings[3].scenario`) and the rule it broke, never a value, and the
entry point prints none of them.

**Left to the fourth and fifth pull requests**, which the core's choices depend on:

- **The fourth (the entry point)**: a finding's `evidence` goes only into its draft advisory, never into
  a public issue's body, which is public text the encoded-run refusal would otherwise have to read; and
  the entry point checks `image_digest` against the release's attested image digest before trusting it,
  since the schema checks only its shape. Two notes from the encoded-run refusal: the entry point could
  require each 40-hex run in a model field to name a commit of the repository, and the model job's
  prompt tells the model not to quote an MD5, an undashed UUID, a Rekor entry UUID, a SHA-384 or
  SHA-512 hex digest or a go.sum hash. From the text rule, the prompt also tells the model to write
  ASCII only, since a quoted non-ASCII character refuses the run. From the gitleaks refusal (below),
  the prompt tells the model never to write gitleaks' inline allow comment literally, in any letter
  case, and to name it in words instead; the prompt itself never carries the marker.
- **The fifth (the workflow)**: only the audit App's `security-audit/*` branches may change
  `docs/security/audits/`, enforced by CODEOWNERS or a required check. Otherwise a merged edit from
  another branch that adds a False positives row would drop a public finding from every later run,
  silently, since the row is carried forward byte for byte.

### The publish program's GitHub side (milestone 2, amended 2026-11-23)

This subsection settles the fourth pull request's frame: the entry point, its GitHub side, how it calls
GitHub and how that is tested. The workflow that runs it, `.github/workflows/scheduled-security-audit.yml`,
its jobs, `age` and the schedule are the fifth pull request's; the behaviours below the frame (the
report's Git data, the issues, the advisories' tracking) are built test-first on it, and this record
gains each one's details with the change that builds it.

**Packages.** The publish program is three packages, each held by a strict depguard rule of named
standard packages, each entry ending in `$`, pinned by `test/architecture`:

- `ci/auditpublish`, the **entry point**, a main package (`audit-publish-main`: `context`, `errors`,
  `flag`, `io`, `os`, `os/signal`, `time`, the GitHub side and the core; `os/exec` and `net`
  denied). It reads the step's environment through one `os.LookupEnv` passed to `run` (the forbidigo
  group `audit-publish-main-env`, its exception in `main.go` alone), reads the clock for the run's UTC
  date, prints the one summary line and exits. It starts no program.
- `ci/auditpublish/internal/github`, the **GitHub side**, a library (`audit-publish-github`: `bytes`,
  `context`, `encoding/base64` (an image attestation's DSSE payload, PR 4b), `encoding/json`, `errors`, `fmt`, `io`, `os`, `os/exec`, `path/filepath`, `regexp`,
  `slices`, `strconv`, `strings`, `time` (the deadlines below) and the core; `net` denied). It runs
  `gh` and gitleaks, reads the result and the merged reports, and reads no environment variable at all
  (the forbidigo group `audit-publish-github-env`, which holds for its tests too; its one exception is
  `os.Environ` in `fake_test.go`, where the fakes record the environment the library gave them; it also
  refuses `exec.Command` and `exec.LookPath`, so every program starts by absolute path through
  `exec.CommandContext`; the rule matches those constructors only, not an `exec.Cmd{Path: ...}`
  composite literal followed by `Start` or `Run`, which review holds out: nothing uses one). The
  process starts sit in the library, not in the entry point, so that the endpoint check and the `gh`
  run are one function the tests drive against the fake.
- `ci/auditpublish/internal/publish`, the **core**, unchanged; its rule `audit-publish-library` now
  names `ci/auditpublish/internal/publish/**` instead of the whole `internal/` tree, which the GitHub
  side shares.

**The subcommands.** `auditpublish artifacts -job model|publish -gh <path> -tmp <dir>` is the artifact
check both downloading jobs run before they download: one listing of the run's artifacts, refused unless
it is exactly `checks-result` (the model job) or exactly `checks-result` and `model-result` (the publish
job): an artifact the job does not expect, a name twice, an expected artifact missing, an expired one or
a `total_count` above the listed count (a second page) is refused, and so is an answer with any data
after the one listing (`ErrGitHub`, outcome 8: whitespace alone may follow it). Its client is
**read-only by construction**: the entry point builds it only through `github.NewArtifactsClient`,
which refuses what `NewClient` refuses and sets `ClientConfig.ReadOnly` whatever its caller passes (a
source check pins that `main.go` never calls `NewClient`, since no behaviour test can tell a dropped
flag apart: the check only reads). Every method but `GET` is refused with `ErrEndpointRefused`
before the endpoint table is consulted and before `gh` runs. The table is the publish job's, wider than
one listing needs; a client that may only read keeps the artifact check, whose step holds the job's
`github.token`, no wider than the subcommand needs. It prints `artifacts: as expected`,
`artifacts: unexpected: see runbook step 11` (exit 3), or the core's GitHub and configuration lines
(exits 8 and 9). The job sets the expected names, not a caller's list: a step cannot widen them.

`auditpublish image -result <path> -gh <path> -tmp <dir>` (PR 4b) checks the result's release and image
digest before `publish` trusts them: `CheckRelease` (row 2: 200 with the tag's `tag_name`, 404 is
`ErrResultInvalid`; then `R/releases/latest`, also row 2, whose `tag_name` must be the result's tag:
another tag or no latest release is `ErrResultInvalid`, an answer that is no release `ErrGitHub`, PR 5b
review round 1) and `CheckImageDigest` (row 3, below). It is a subcommand of its own, run in its own
step with the job's `github.token` and `attestations: read`, because the audit App has no Attestations
permission and is not widened for it (maintainer, decision 2 of PR 4's review). Its client is read-only
by construction, `github.NewImageClient`, as the artifact check's is. It prints `image digest: as
expected` (exit 0) or the core's `result refused` (3), GitHub (8), configuration (9) and failed (1)
lines.

`auditpublish publish -result <path> -reports <dir> -gh <path> -gitleaks <path> -tmp <dir>` (PR 4b) is
the publish job's program, built through `github.NewPublishClient`, which refuses a scope without the
audited commit; its summary line and exit code are the core's `Outcome`, with the report's public total
and the private state as its counts. It runs `github.Publish`, in this order: it reads the result
(`LoadResult`, the audited commit `GITHUB_SHA`) and the previous report (`LoadPrevious`, below) before
any call; checks the release (row 2) and lists the App's issues (row 12); renders the report, the
templates and the issues; scans every text; and only then writes the report and the issues. The release
check runs again here, under the App's token, so a `publish` started without the `image` step still
refuses a tag that names no release; the digest check is `image`'s alone.

A usage error (no or an unknown subcommand, a flag it cannot parse, an extra argument, an unknown job)
writes one constant usage text to stderr, holding no value, and is outcome 9. Every outcome, the refusals
included, appends its one line to the step summary as well as standard output. The summary is opened
for appending once, before any `gh` call; the runner makes the file, so the run never creates it. When
`GITHUB_STEP_SUMMARY` is unset or not absolute, or the file cannot be opened, written or closed, the run fails
closed: a run that would have passed prints the configuration line instead and exits 9 (the summary is
part of the step's configuration), and a run that already failed keeps its own line and code. Either way,
standard output holds the run's one line. One case is not exact: when the line was written but closing
the file fails, a would-be pass exits 9 and prints the configuration line, while the summary may already
hold the pass line (the write may have reached the file before the close reported the error). The code
stays fail-closed on purpose: the exit code is what the workflow acts on, and the job fails; a reader of
the summary who sees a pass line on a failed step reads the step's standard output, which holds the
configuration line.

**Deadlines and signals.** Each `gh` call and each gitleaks scan runs under a deadline of its own,
`ClientConfig.CallTimeout` and `GitleaksConfig.Timeout`, 2 minutes when unset, through the context
`exec.CommandContext` is given. A `gh` call whose context ended (its deadline or the run's cancellation)
is `ErrGitHub` (outcome 8) whatever `gh` printed, a status line included: an answer read after the
context ended is never trusted. A gitleaks scan whose context ended is a scan that did not run to its
end, `publish.ErrScanRefused` (outcome 4), never "no leak". The entry point stops on SIGINT
(`signal.NotifyContext`), which cancels the run's context and so every running call. SIGINT alone is
enough: the Actions runner cancels a step with SIGINT first, then SIGTERM after a grace period, then a
kill, so SIGINT is the signal that reaches the program while it can still act. It does not handle
SIGTERM: naming it needs `syscall`, which `TestAuditPackagesAreHeldByStrictRules` denies every audit
package, as for `ci/auditrun`. If the step outlives the grace period, the runner kills its process
tree, and each call's and scan's own deadline bounds the run meanwhile. The fifth pull request sets
`timeout-minutes` on every job of the workflow, so a hung step cannot hold the runner beyond the job's
bound.

A POST or PATCH whose call ended at its deadline or on a signal has an **unknown** effect, not none:
GitHub may have applied it before the answer was lost. The program therefore never retries a mutating
call within a run (built in PR 4b for every POST; PR 4c's PATCH goes through the same helper): every
write goes through one helper, which makes one call and turns a non-2xx status or an ended context into
`ErrGitHub`, and no write follows a refused one. The next run's listing (the bot's issues, the App's
draft advisories) reconciles with what is already there before it writes. Fake-`gh` tests pin both: a
POST route that answers only after a delay past the call's deadline is called exactly once with nothing
after it, and each write of the report (blob, tree, commit, ref, pull request) and an issue answering
422 stops the run there.

**The environment.** The entry point reads `GH_TOKEN`, `GITHUB_SERVER_URL`, `GITHUB_REPOSITORY`,
`GITHUB_RUN_ID`, `GITHUB_STEP_SUMMARY`, for `image` also `GITHUB_SHA`, and for `publish` also
`GITHUB_SHA` and `AUDIT_FINGERPRINT_KEY`, and no other value. `image` and `publish` refuse (outcome 9)
a `GITHUB_SHA` that is not 40 lowercase hex, `publish` an `AUDIT_FINGERPRINT_KEY` unset or under 32
bytes, and both a `GITHUB_SERVER_URL` other than exactly `https://github.com` (a trailing slash, another
host, `http://` and an unset one included): the report, the commit message and the pull request name the
run's URL on that server, and an attestation's workflow names its repository there. It refuses to run (outcome 9) when `AUDIT_APP_PRIVATE_KEY`,
`AUDIT_MODEL_PRIVATE_KEY`, `AUDIT_PUBLISH_PRIVATE_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` is set at all, reading
only whether it is: none belongs in its step. `GH_TOKEN` is passed through to `gh` and nothing else:
`gh` takes its token from its environment, and the library builds that environment itself, so the value
is copied in as the `GH_TOKEN` entry, held in a type that formats as a placeholder, and never printed,
compared or written. The artifact check's and the image check's steps get the job's `github.token`
(the App has no Actions read and no Attestations permission); the publish step gets the App's token.

**The `gh` calling contract.**

- `gh` and gitleaks run by the absolute path of their flags, never looked up on `PATH`, through
  `exec.CommandContext`, with an environment of the library's own and nothing inherited: for `gh`,
  `GH_TOKEN`, `GH_CONFIG_DIR` and `HOME` (one fresh directory under `-tmp`, removed after the run),
  `GH_NO_UPDATE_NOTIFIER=1`, `GH_PROMPT_DISABLED=1` and `NO_COLOR=1`; for gitleaks, `HOME` (its own
  fresh directory) and `NO_COLOR=1`. A variable an earlier step set through `$GITHUB_ENV` (`GH_HOST`,
  `GH_DEBUG`, `HTTPS_PROXY`) reaches neither.
- Every GitHub call goes through one function, `(*Client).Call`. It marshals the request body, checks
  the method, the endpoint and the body against a fixed table (data, below; unexported, and
  `Endpoints()` returns a copy, so no caller can change it), with
  `Allowed`, and only then runs `gh api --method <M> --include -H "Accept: application/vnd.github+json"
  -H "X-GitHub-Api-Version: 2022-11-28" [--input -] <endpoint>`, the body on stdin. A refused call runs
  nothing and wraps `ErrEndpointRefused`, a programming error (outcome 1).
- `--include` puts the status line and the headers before the body on stdout, so the status is read
  from there and never from `gh`'s stderr, which is discarded unread. Every answer with a status line,
  a 404 or any other non-2xx included, is returned as its status, `Link` header and body, with no
  error: the caller decides what a status means (a 404 on the branch lookup is "absent"; the artifact
  check turns any non-2xx into `ErrGitHub`). Output is capped at 8 MiB; a `gh` that fails without a
  status line, or whose output is over the cap, wraps `ErrGitHub` (outcome 8). No response, status
  text or stderr reaches any output.
- Pagination is explicit, `per_page=100` with a page number or the advisories' `after` cursor, and
  bounded at ten pages per listing; a listing over the bound fails closed and is never truncated. For
  the issue listing the bound is the table itself: its row accepts pages 1 to 10 only. The advisory
  listing (row 14) pages by an opaque `after` cursor, which the table cannot count, so its row holds no
  page bound: the ten-page bound lives in its caller (`ListAuditAdvisories`, PR 4c), which stops and fails closed when the
  tenth page's answer still carries a `Link` to a next one, pinned by a fake-`gh` test that answers an
  eleventh `Link`.
- Gitleaks honours inline allow comments: a line holding gitleaks' inline allow comment (its name, a
  colon, then the word allow) is skipped, so a model that wrote that marker beside a token into a
  finding's text would hide it from the scan. The program therefore refuses any text it is about to
  scan that contains the marker in any letter case,
  before gitleaks runs, as a scan that found a leak (`publish.ErrScanRefused`, outcome 4); nothing is
  published. The core's own token patterns do not depend on gitleaks and still run. Since the model
  reads this repository, no tracked file may spell the marker out either, in any letter case
  (`test/lint`'s `TestNoTrackedFileSpellsTheInlineAllowComment`): a line the model quoted would refuse
  the audit's own run. Tests that feed a scanner the marker build it in code from its two parts.

**The endpoint table.** `R` is `repos/<owner>/<name>` of `GITHUB_REPOSITORY`; the run ID, the date, the
branch and the audited commit are this run's own. *Amended 2026-12-16 (issue #986):* the report commit's
parent is main's head as the program read it, no longer the audited commit, and the table and
`PublishReport`'s calls below change with it; see "Amendment: the narrowed token again, and the report
commit on main's head" at the end of this record.

| Method | Endpoint | Body |
|---|---|---|
| GET | `R/actions/runs/<run id>/artifacts?per_page=100` | none |
| GET | `R/releases/tags/<tag>` or `R/releases/latest` | none |
| GET | `R/attestations/sha256:<64 hex>?per_page=100` | none |
| GET | `R/git/commits/<40 hex>` | none |
| GET | `R/git/ref/heads/security-audit/<date>-<run id>` | none |
| POST | `R/git/blobs` | exactly `content` and `encoding: utf-8` |
| POST | `R/git/trees` | a base tree and one entry: this run's report path, mode `100644`, a blob |
| POST | `R/git/commits` | a message, a tree, and the audited commit as the one parent |
| POST | `R/git/refs` | `refs/heads/security-audit/<date>-<run id>` of this run |
| GET | `R/compare/<audited commit>...<40 hex>` | none |
| POST | `R/pulls` | this run's branch into `main`, not a draft, no maintainer edits |
| GET | `R/issues?creator=shift2eu-audit%5Bbot%5D&state=all&per_page=100&page=<n>`, `n` 1 to 10 | none |
| POST | `R/issues` | exactly a title, a body and the label `security` |
| GET | `R/security-advisories?per_page=100[&after=<cursor>]` | none |
| POST | `R/security-advisories` | only a summary, a description, a severity and the vulnerabilities: no `state`, `cve_id`, credits or collaborators |
| PATCH | `R/security-advisories/<GHSA id>` | only a summary, a description, a severity and `state`, which is exactly `draft` |

The advisory-create body (row 15) is checked element by element: every element of `vulnerabilities`
holds only `package` (itself exactly `ecosystem` and `name`), `vulnerable_version_range`,
`patched_versions` and `vulnerable_functions`, and `summary` and `description` are required, not only
allowed.

The table cannot bind the PATCH row (16) to the App's own drafts: a GHSA ID matches its pattern whoever
wrote the advisory and whatever its state. The caller (`PlanAdvisories` and `FileAdvisories`, PR 4c)
holds that bound: it PATCHes only a GHSA
that the same run's advisory listing showed with `state == draft` and authored by the audit App, never an
ID from the model's result or a report, pinned by a fake-`gh` test in which the listing holds a published
advisory and another author's draft and no PATCH reaches either.

There is no PUT and no DELETE, and no endpoint that merges or reviews a pull request, requests a CVE,
publishes an advisory, comments on or edits an issue, or touches a tag, a release or another branch.
The issues are matched by listing the App's own issues and reading each one's author and fingerprint,
not through the search API, whose rate limit a run of up to 100 findings could reach.

**The report's publication (PR 4b).** `PublishReport` makes these calls, in this order, none of them
twice:

1. `GET R/git/ref/heads/<branch>`: 404 goes on. 200, an existing `security-audit/<date>-<run id>`
   branch, is `ErrBranchExists`, outcome 1 (`publish failed`), not 8, and nothing is written; any other
   status is `ErrGitHub`.
2. `GET R/git/commits/<audited commit>`: the answer's `sha` must be the audited commit, and its
   `tree.sha` (40 hex) is the base tree.
3. `POST R/git/blobs` with the report's body; 4. `POST R/git/trees` with that base tree and one entry,
   the report's path and the blob's answered sha; 5. `POST R/git/commits` with the templates' message,
   the tree's answered sha and the audited commit as the one parent.
6. `GET R/compare/<audited commit>...<the commit's answered sha>`: the answer must bind the new commit
   to the audited one, status `ahead`, `ahead_by` 1, `behind_by` 0 and `merge_base_commit.sha` the
   audited commit (one commit on top of it, not any history with the same net diff), and its files must
   be exactly one, the run's report path, status `added`; anything else is `ErrReportDiff`, outcome 1,
   and no ref and no pull request follow.
7. `POST R/git/refs`, `refs/heads/<branch>` at the commit's answered sha; 8. `POST R/pulls` with the
   templates' title and body, the branch into `main`, no draft, no maintainer edits.

The object SHAs are bound from the answers, never computed or taken from the plan: the tree's
`base_tree` is the audited commit's tree as step 2 answered it, the commit's `tree` is step 4's answer,
and the compare and the ref name step 5's answer; an answer without its 40-hex sha is `ErrGitHub` and
nothing follows. **The compare comes before the ref**: a commit object exists, and can be compared,
before any ref names it, and only a ref makes a push-triggered workflow run it, so no workflow ever runs
a commit the program has not proved to be the audited commit plus the one report. A refused compare
leaves an unreferenced commit object, which GitHub collects. Fake-`gh` tests pin the order from the
fake's record, each binding with distinct answer SHAs, a compare of two files (and one modified, one
other file, none), and one that is not ahead, two ahead, one behind or on another merge base, each with
no ref after it, and an existing branch with no write at all.

**Issues for merged reports (PR 4b).** A run files issues for the **previous** merged report's public
findings whose status is `new` or `open`, never for its own (the report it opens is not merged yet), and
never for needs-investigation rows or false positives. `ListAuditIssues` reads row 12, open and closed,
page by page while the `Link` header has `rel="next"`; an eleventh page fails closed (`ErrGitHub`).
`PlanIssues` then matches locally (decision 5: listing plus a local match, not the search API): a
finding has its issue when an entry that is no pull request, whose `user.login` is
`shift2eu-audit[bot]` and whose `user.type` is `Bot`, holds the fingerprint in its title, not preceded
by a letter, a digit or `-` and not followed by a hex digit. An outsider's issue carrying the
fingerprint matches nothing, so an outsider cannot suppress an issue; a closed bot issue matches, so a
finding the maintainer closed is not filed again. Each unmatched finding becomes one `security` issue
(`publish.RenderIssue`: a fixed title and body, its location, scenario and fix as code blocks, its
report's path and the run's URL, never its evidence), filed after the report's pull request, in the
table's order; the first refused issue stops the run with the report already published.
  **Amended 2026-12-11 (issue #945): no issue for a previous finding the run reports fixed.** *Cause.*
  Run 48635250486 filed #923 to #935 for the thirteen public findings of `2026-11-26-45844850567.md`
  while its own report, `2026-12-10-48635250486.md`, marked all thirteen fixed, and the maintainer
  closed each by hand. *Decision.* `PlanIssues` takes the run's report input (its result, run, private
  state and previous report) and files only the findings `publish.OpenFindings` returns: the previous
  `new` or `open` rows whose fingerprint the run's own report holds open, derived by the same plan that
  renders the report (issue #952: one source of truth, where a parallel rule, `StillOpen`, had been
  kept in step with the plan by a test). The report holds a fingerprint open when it writes it `new` or
  `open` in its findings or needs-investigation table and lists it under no False positives row, or
  carries its public row open for a finding the run places private, whatever the False positives; a
  nil previous report files nothing, and an unparsed one is refused, as the report's rendering refuses
  it. The bot-issue match above is unchanged. For a previous `new` or `open` row the outcomes are
  exactly these, one answer each: the run's report marks it `fixed` (the result lacks it): no issue;
  the run carries it open (placed private, whatever its dismissal or the previous report's False
  positives, "The carried row": the run adds no False positives row of its own, and the previous
  report's False positives rows are carried forward unchanged): an issue; the run lists it under False
  positives (kept in the report, public or needs investigation, with a dismissal), or the previous
  report does, unless the run carries the row open: no issue; the run still reports it public, or
  places it under needs investigation, without a dismissal, and the previous report does not list it
  under False positives: an issue. Two behaviours are older than this amendment and unchanged: a
  needs-investigation placement still files the issue, and a regressed finding reported again publicly
  (a previous `fixed` row) is filed one report later, by the next run, since only previous `new` and
  `open` rows are filed. A regressed finding the run places private gets no public row and no issue,
  as the report carries only the previous rows that are not `fixed` (older than this amendment; its
  tracking is the private path). On that path it is filed exactly as a first private finding: a new
  draft security advisory (`Audit status: new`), since `publish.PrivateFindings` never reads the previous
  report, while the report says only "private findings: handled privately"; this ADR's existing rules
  are the only exceptions, an earlier maintainer-closed advisory without the `not reproduced` mark
  dismissing the recurrence and a refused creation failing the job (outcome 5). Issue #951 pins this
  with a test (`TestPublishFilesAPrivateRegressionAsANewDraft`, `ci/auditpublish/internal/github`). An
  issue already open for a finding the run reports fixed or a false
  positive is left for the maintainer to close: closing it would be a new write, needing a new row of
  the endpoint table and a decision of its own, not taken. *Trust.* The run's own model result, not
  only the merged previous report, now withholds an issue, at publish time, before its report's pull
  request is merged. The withholding is always visible in a report the maintainer reviews: the run's
  own, as a `fixed` row or a False positives row, or the merged previous report, as its False positives
  row; an outsider still cannot suppress an issue, as the bot-issue match is unchanged. *What remains.*
  The scheduled audit runs in no pull-request check, so a manual run of the workflow is the end-to-end
  proof.

**Every scan before the first write.** `Publish` renders every text first and scans each with the
core's `ScanPublic` and gitleaks: the report (with its model fields), the pull request's title and body,
the commit message, and each issue's title and body (with its model fields). Every distinct maximal run
of exactly 40 hex digits, either case, in those model fields must be a commit of the repository
(`CheckCommitRuns`, row 4 answering 200): a 404, and more than 20 distinct runs before any lookup, is
`ErrScanRefused` (outcome 4), which narrows the hex-encoded-secret residual risk above. A hit at any of
these writes nothing: the branch lookup, the first call of the writes' phase, is never made.

**The draft advisories (PR 4c).** After the issue listing, `Publish` lists the repository's advisories
(`ListAuditAdvisories`, row 14, ten pages through the `Link` header's `after` cursor, only the cursor
read), takes the private findings with their keyed fingerprints (`publish.PrivateFindings`) and plans
the advisory writes (`PlanAdvisories`) before anything is rendered: two matchable drafts with one
fingerprint are `ErrDuplicateDrafts` (outcome 6) whatever the findings, and no write follows. A
matchable advisory is the App's (`shift2eu-audit[bot]`, type `Bot`), `draft` or `closed`, with no credit
and no collaborator, and its summary holds a fingerprint. A listing entry whose `credits`,
`credits_detailed`, `collaborating_users` or `collaborating_teams` is missing or `null` is no empty list:
counted as none it would fail open on an advisory a person is on, so it fails the listing closed
(`ErrGitHub`, outcome 8), as a missing `ghsa_id`, `summary` or `state` does. GitHub's schema declares
those four nullable, so PRD #175's runbook step 3 (now in
[`docs/dev-environment.md`](../dev-environment.md#the-scheduled-security-audit)) checks, before milestone 2 goes live, that GitHub
answers arrays for them. A draft with a finding's
fingerprint is updated `open` (a draft marked `not reproduced` that recurs is `open` again); with no
draft, the most recently closed one (by `closed_at`, a tie the listing's first) marked `not reproduced`
makes a new draft `regressed`, any other closed one is dismissed with no write, and no advisory at all a
new draft `new`. A draft no finding holds is marked `not reproduced` by replacing only its last status line
(`publish.SetAdvisoryStatus`), and skipped when it holds none (a maintainer's rewrite). A create sends
`{summary, description, severity (only when known), vulnerabilities}`, its one element this module's Go
package with the other three keys null; an update sends `state: "draft"` and never a severity, so the
maintainer's severity or CVSS on the draft stands. Every advisory summary and description is scanned
with `ScanAdvisory` and gitleaks before the first write. The writes go first: the advisories, then the
report, then the issues. A create answered 403, 404 or 422 as the run's first advisory write is
`ErrPrivateNotFiled`: nothing was filed, no further advisory call follows, the report and templates
rendered beforehand under `private findings: not filed` are published with the issues, and
`Published.Private` is `PrivateNotFiled`, so `OutcomeOf(nil).WithCounts` is outcome 5. The same refusal
after an earlier create or update of the run went through is `ErrGitHub` (outcome 8): the run did file
part of its findings, so a "not filed" report would be false. That run's earlier drafts stand, and the
next run's listing reconciles them. A refused listing (any non-2xx) is `ErrGitHub` (outcome 8), as is
any other failed advisory write, after which no report and no issue are written. The report states
`handled privately` when the run reproduced a private finding, a dismissed one included, and `none`
otherwise. Nothing of a private finding reaches a public text: the evidence goes into its advisory only.

A 422 means an invalid body as well as a refused App, and the program cannot tell them apart without
reading the answer's body, which it never does. The residual risk: GitHub might reject a valid finding's
body, for example as too long, and the run then reports its private findings as not filed (or, after an
earlier write, fails with outcome 8). Today's caps keep the worst-case description at about 57 KB, under
GitHub's 65535; raising a cap must keep it under.

**The reopen race.** The listing and the PATCHes are separate calls. If the maintainer closes one of the
App's drafts between this run's listing and its PATCH (a window of seconds), the PATCH with
`state: draft` reopens it. The REST API has no conditional PATCH, so this is accepted: the runbook tells
the maintainer to close an advisory between scheduled runs, never during one.

**The maintainer's edits.** A reproduced draft's summary and description are rewritten on every run, so
the maintainer's edits to them are overwritten: notes go in the advisory's comments, or in its credits once
the advisory is no longer the App's to update (a credit makes it unmatchable). A reworded summary no longer
holds the fingerprint, so the next run that reproduces the finding creates a new draft. *Added 2026-11-24
(PR 5a):* a credited advisory is unmatchable too, so a run that reproduces its finding files a new
draft. A maintainer's
text in a draft's description that hits the advisory scan or gitleaks (a pasted example token, say) makes
every later run that re-sends that description (the not-reproduced mark, which keeps the listing's text)
fail with outcome 4 (`ErrScanRefused`) before any write, until the text is removed. The not-reproduced
mark replaces only the status line, so the `Run:` line still names the run that last reproduced the
finding: that is intended, since it is the run to look at.

**The image check (PR 4b).** `CheckImageDigest` reads row 3 and accepts a digest when at least one
attestation's DSSE envelope has the payload type `application/vnd.in-toto+json` and its statement
(base64, `encoding/base64`) has the `_type` `https://in-toto.io/Statement/v1`, the predicate type
`https://slsa.dev/provenance/v1`, a subject whose `sha256` is the digest's hex, and a workflow whose
`path` is `.github/workflows/release.yml`, whose `ref` is `refs/tags/<tag>` and whose `repository` is
`https://github.com/<owner>/<name>`; other attestations (an SBOM, an undecodable payload) are skipped.
An attestation the listing returns without an inline `bundle` (only a `bundle_url`) is not fetched: it
matches nothing, so a listing of only such answers is refused. No match, an empty listing and a 404 are
`ErrResultInvalid`. It matches the attestation's statement only: **it does not verify the bundle's
Sigstore signature or certificate chain**. GitHub serves the listing over the authenticated API for
this repository, and the check trusts that answer as it trusts every other API answer; `gh attestation
verify` would verify the signature, but it is a command outside the `gh api` contract above (its own
network calls, its own trust root download), so the program does not run it.

*Residual risk.* Because the statement is not signature-checked, anyone who can run a workflow in this
repository with `attestations: write` (any workflow file on a branch that can be pushed, not only the
release workflow), or otherwise POST an attestation to it, could store a statement that satisfies the
check for any digest. The effect is bounded: a wrong digest is named in the report as the audited
image, and nothing is written on it (the image check's client is read-only, and `publish` uses the
digest only as text of the report). PR 5 closes the gap with `gh attestation verify
oci://<image>@<digest> --repo <owner>/<name> --signer-workflow <owner>/<name>/.github/workflows/release.yml
--source-ref refs/tags/<tag>` as its own workflow step, outside the program's `gh api` contract, as
`vm-tools.yml` already verifies Lima's attestations. *Added 2026-11-24 (PR 5b):* done, the publish job's
`Verify the image's provenance attestation` step (The workflow, below).

**The previous report.** `LoadPrevious` lists `-reports` (the checkout's `docs/security/audits`), picks
the newest name by `publish.NewestReport` and opens only it: a symbolic link, a directory or any other
non-regular file, a file other than the one `Lstat` saw when opened, one over 8 MiB and one the core
refuses are `ErrPreviousReport` (outcome 7); no report name at all is a first run. `LoadResult` reads
the result the same way, capped at the core's `MaxResultBytes`.

**The fakes.** The tests run the library against a fake `gh` and a fake gitleaks, both the test binary
itself, started through a symbolic link named `gh` or `gitleaks` that `TestMain` recognises by its name
(an environment variable could not mark it: the library gives both an environment of its own). The fake
`gh` answers from canned routes (method, endpoint, status, body, `Link`), writes `--include`'s output,
exits 1 on a non-2xx status as `gh` does, records each call's arguments, environment and body, and holds
a guard of its own written from the PRD's list rather than from `Endpoints`: a call outside the PRD's
fixed set, an advisory created with a `state` or updated to any `state` but `draft`, a ref outside
`refs/heads/security-audit/` or a pull request into another branch than `main` is answered 418 and fails
the test. The fake gitleaks reports a leak (exit 10) on a fixed marker and records its stdin. Each writes
an output marker, so a test can show that none of it reaches the program's output: the fake `gh` only to
its stderr, and only on a non-2xx answer (its stdout carries the answer itself), the fake gitleaks to both
its stdout and its stderr on every scan.

### How Claude Code runs in the model job (milestone 2, amended 2026-11-22)

**Decision 3 settled:** the audit runs the **same pinned Claude Code CLI** as the AI reviewer, installed
by the same script, started by the **same Go launcher library**, `ci/internal/claudecode`, with its own
model, tool list, settings file, directories and environment allow list. The reviewer's launch, `claude
-p` with every tool, setting source, MCP server and slash command off, an empty working directory and
HOME of its own and an environment that inherits nothing, meets the PRD's requirements for a model with
no tools. It cannot carry the audit unchanged: the audit needs tools, the sandbox, a settings file, a
permission mode and fixed directories. So the launch becomes a library with those as parameters, the
reviewer's values its defaults, and the audit adds a program of its own around it (`ci/auditrun`)
for what only the audit does: the managed-settings refusal, the checksum check, the canary and the
preflight. *Why not `anthropics/claude-code-action`:* it hides the launch behind its own inputs, so the
`env -i` allow list, the fresh `HOME` and the absence of a managed-settings file could not be held by a
test of ours (Decision 3's reason).

#### The shared launcher, `ci/internal/claudecode`

- **Path and reach.** `ci/internal/claudecode`, a library under `ci/internal/`: Go's internal rule lets
  only packages under `ci/` import it, so neither release binary can reach it. Its importers are exactly
  `ci/aireview/internal/review` and the audit's library `ci/internal/audit` (below), held by the lax
  depguard rule `claude-code-launcher-importers`, which denies the package in every file but theirs
  (`ci/internal/audit` joined its exceptions in the pull request that added it) and which
  `test/architecture`'s depguard pin holds. The strict depguard rule `claude-code-launcher` holds the
  package itself to named standard packages
  (from the move: `bytes`, `context`, `encoding/json`, `errors`, `fmt`, `os`, `os/exec`, `strings`,
  `time`; `io` joins them with `Transcript`). The
  forbidigo groups `ai-reviewer-env` and `ai-reviewer-one-process` hold for it as for the reviewer's
  library: it reads no environment variable and no file, locates no home or temp directory through
  `os`, and starts its one process with `exec.CommandContext`.
- **API.** `claudecode.New(claudecode.Config) *CLI` and `(*CLI).Ask(ctx, claudecode.Prompt) (string,
  error)`; `Prompt` is `{System, User string}`: `System` is written to a file of a temporary directory
  of the launcher's own and named by `--system-prompt-file` (or `--append-system-prompt-file`, below),
  `User` reaches the CLI on stdin alone. Every error wraps `claudecode.ErrModel` ("model error"), quotes
  at most 500 bytes of the CLI's text with the token redacted, names an error result by a constant class
  and its subtype only, and tells a timeout, a cancellation and the run's deadline apart, exactly as the
  reviewer's errors did (issues #274, #316, #374). `Config` holds:

  | Field | Meaning | Zero value |
  |---|---|---|
  | `Path` | the CLI's absolute path | refused: a relative path is an error before anything runs |
  | `Token` | the subscription's OAuth token, passed as `CLAUDE_CODE_OAUTH_TOKEN` | refused before anything runs, with `ErrModel` naming the token, never quoting it (*amended 2026-11-23, issue #277 round L*; it was refused only by the CLI) |
  | `Model` | `--model`; letters, digits, `.` and `-` only | refused: no run asks the CLI's default model |
  | `Timeout` | the run's own deadline | refused, as is a negative one, before anything runs, with `ErrModel` naming the timeout (*amended 2026-11-23, issue #277 round L*; a zero deadline had ended the run at once as a timeout) |
  | `Tools` | `--tools`, the built-in tools, joined with `,`; each a tool name of letters only | **no tools**: `--tools ""` |
  | `Effort` | `--effort`; one of `low`, `medium`, `high`, `xhigh`, `max` | no flag: the CLI's default |
  | `Settings` | `--settings <absolute path>` | no flag |
  | `PermissionMode` | `--permission-mode`; `default` or `dontAsk` only, never `bypassPermissions` (*amended 2026-11-25, issue #592*: `default` added, `plan` removed); needs a `Transcript`, or the launch is refused before anything runs; the session's init element must report it, or the run is stopped and fails with a `*PermissionModeError` | no flag, no check |
  | `AppendSystemPrompt` | the system prompt is appended to the CLI's own (`--append-system-prompt-file`) | it replaces it (`--system-prompt-file`) |
  | `SafeModeOff` | leave `--safe-mode` out | `--safe-mode` |
  | `WorkDir` | the CLI's working directory, an absolute path that exists | a fresh empty temporary directory, removed after the run |
  | `Home` | the CLI's `HOME`, an absolute path that exists | a fresh empty temporary directory, removed after the run |
  | `Env` | extra `NAME=VALUE` entries of the allow list; a name the launcher sets itself (`CLAUDE_CODE_OAUTH_TOKEN`, `HOME`, `PATH`, the four switches below) is refused, and so is one that names another credential, endpoint, proxy, policy or provider or loads code into the CLI's process (`ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL`, `CLAUDE_CODE_MANAGED_SETTINGS_PATH`, `NODE_OPTIONS`, `LD_PRELOAD`, `LD_LIBRARY_PATH`, `HTTPS_PROXY`, `HTTP_PROXY` and every `CLAUDE_CODE_USE_*`; amended 2026-11-22, issue #277 round C), and, amended 2026-11-23 (issue #277 round D), `LD_AUDIT`, `ALL_PROXY`, `NO_PROXY`, the lower-case `https_proxy`, `http_proxy`, `all_proxy`, `no_proxy` (Node and curl read them too; names are compared exactly), `NODE_TLS_REJECT_UNAUTHORIZED`, `NODE_EXTRA_CA_CERTS`, `CLAUDE_CONFIG_DIR` and `ANTHROPIC_CUSTOM_HEADERS`. *Amended 2026-11-23 (issue #277 round F):* the deny list is replaced by an **allow list**: `Env` may hold only `TMPDIR`, `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` and `SHIFT2EU_AUDIT_CANARY`, the three the audit sets, and any other name is refused with `ErrModel` naming it, before anything runs. The deny list had missed `BASH_ENV`, `ENV`, `CLAUDE_CODE_SHELL_PREFIX`, `NODE_PATH`, `SSL_CERT_FILE` and `SSL_CERT_DIR`, and a list of refused names misses whatever its authors did not think of; every name above stays refused, the launcher's own entries are unchanged, and the reviewer, which sets no `Env`, is unaffected. *Amended 2026-11-23 (issue #277 round L):* a value holding a NUL or a newline is refused, naming the entry, as `SearchPath` is | none |
  | `SearchPath` | the CLI's `PATH` | `/usr/local/bin:/usr/bin:/bin` |
  | `SystemPromptDir` | the directory the system prompt's file is written into, under a fresh name, an absolute path that exists, which the caller controls (the audit's `/srv/audit/state/tmp`); the file is removed after the run | a fresh temporary directory of the launcher's own under `os.TempDir()`, removed after the run |
  | `Redact` | values, beside the token, that the launcher's error never quotes: each stands in for `[redacted]` in the excerpt of the CLI's text (the audit passes its canary) | the token alone |
  | `Transcript` | an `io.Writer`: the run uses `--output-format stream-json --verbose`, copies every byte of stdout there, and reads the result from the last `result` element | `--output-format json`, one result, kept in memory up to 4 MiB |

  The arguments are always, in this order: `-p --model <Model>` [`--effort <Effort>`] `--output-format
  json|stream-json` [`--verbose`] [`--safe-mode`] `--tools <list>` `--setting-sources ""`
  [`--settings <file>`] [`--permission-mode <mode>`] `--strict-mcp-config --mcp-config
  {"mcpServers":{}}` `--disable-slash-commands --no-session-persistence --system-prompt-file|
  --append-system-prompt-file <file>`. The environment is always exactly `CLAUDE_CODE_OAUTH_TOKEN`,
  `HOME`, `PATH`, `DISABLE_AUTOUPDATER=1`, `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`,
  `DISABLE_TELEMETRY=1`, `DISABLE_ERROR_REPORTING=1` and the `Env` entries: nothing is inherited.
  `--mcp-config {"mcpServers":{}}` is new for both callers; the reviewer's launch gains it with the
  audit's fields, in the pull request that adds them, and its test then pins it.
- **What stays the reviewer's.** `review.Model` (`claude-opus-5-5` then; `claude-sonnet-5-5` since issue #779,
  2026-11-30, [ADR 0054](0054-run-the-reviewer-on-deepseek-the-releaser-on-haiku-and-the-ai-reviewer-on-sonnet.md)),
  `review.NewClaudeCLI(path, token,
  timeout)`, which is `claudecode.New` with that model and every other field at its zero value (no
  tools, safe mode, replaced system prompt, fresh directories, `json`), the `Asker` interface, the
  prompt's text and everything after the answer. `review.ErrModel` is `claudecode.ErrModel`, so its
  text and every `errors.Is` stay as they were. The reviewer's launch is unchanged by the move but for
  one flag: `--mcp-config {"mcpServers":{}}` is added after `--strict-mcp-config`; otherwise the same
  flags in the same order, same environment, same model, same errors; its tests in
  `ci/aireview/internal/review/claudecli_test.go` stay where they are and pin it.

#### The audit's programs

- **`ci/auditrun`**, the launcher the model step runs, a Go main package (not a script: it shares the
  library, and a test drives it with a fake `claude`), with its logic in the library
  **`ci/internal/audit`**, which `ci/auditrun` and the wrapper `ci/auditexec` import and nothing else (a
  lax depguard rule like `claude-code-launcher-importers`). Each gets a strict depguard rule of named
  standard packages, as `ci/aireview` has, pinned by `test/architecture`.
- **Its command line:** `auditrun -claude-tarball <path> -claude-integrity <sha512-...>`, both from the
  install step and the one pin (below). Its inputs from the step's environment, read through one
  `os.LookupEnv` passed to the library as the reviewer's `SettingsFromEnv` does: `CLAUDE_CODE_OAUTH_TOKEN`,
  `SHIFT2EU_AUDIT_CANARY` (64 lower-case hex characters), `GITHUB_ENV` (its path, for probe 6) and
  `GITHUB_STEP_SUMMARY`, and (*amended 2026-11-26*) the paths of `GITHUB_PATH`, `GITHUB_OUTPUT` and
  `GITHUB_STATE`, never their content, which must all be in the `GITHUB_ENV` file's directory (see "The
  `$GITHUB_ENV` digest spans both launches"). It reads no other variable, and refuses to run when
  `ANTHROPIC_API_KEY` is set, as the reviewer does.
- **In order**, each step failing the run before the next:
  1. **Managed settings.** It fails if any of these exists, checked with `Lstat`, so a symbolic link
     counts: `/etc/claude-code` (the directory itself, which holds `managed-settings.json`,
     `managed-settings.d/`, `managed-mcp.json` and the policy `CLAUDE.md`), and, though the runner is
     Linux, `/Library/Application Support/ClaudeCode`. The library takes a root that stands in for `/`,
     so a test puts a policy file under a temporary root; `ci/auditrun` passes `/`.
     `CLAUDE_CODE_MANAGED_SETTINGS_PATH`, which points the CLI at another policy file, never reaches
     the CLI (the allow list below). The install script's `/etc/claude-code` refusal stays as a first
     check.
  2. **Checksum.** It computes the sha512 of the tarball the install step kept, compares it, as npm's
     `sha512-<base64>` integrity, with `-claude-integrity`, and only then extracts its one entry
     `package/claude` itself into `/srv/audit/state/bin/claude` (mode 0500) and runs that binary by
     absolute path. The binary is checked in the same step that runs it, against the one pin, with no
     second checksum to keep.
  3. **The audit directory** (below) exists as laid out: `checkout` and `checks` with no write bit,
     `work`, `state/home` and `state/tmp` empty, `bin/audit-exec` with mode exactly 0555 (only its mode
     is checked; its owner, root, is not, and that check is left to PR 5's model-free step, which
     installs it with `sudo install -o root -m 0555`; amended 2026-11-23, issue #277 round H).
     *Amended 2026-11-23 (issue #277 round J):* `bin/` itself has no write bit and holds `audit-exec`
     alone: a second file or a link beside the wrapper is refused.
     *Amended 2026-11-26 (issues #615 and #614):* the layout `CheckLayout` holds (`layoutDirs`, parents
     first, each checked with `Lstat`, no link) is now `/srv`, `/srv/audit`, `checkout` and `checks`
     (no write bit), `work` holding only `tmp`, `work/tmp` empty, `/srv/audit/cwd-preflight` and
     `/srv/audit/cwd-audit` empty, `state`, `state/home` and `state/tmp` empty, `state/bin`,
     `state/out`, and `bin` (no write bit) holding only `audit-exec`; the work area itself is no longer
     a session's working directory.
     *Amended 2026-11-23 (issue #277 round L):* read-only here means read-only **by mode**, and that is
     defence in depth: the runner's user owns `checkout/` and `checks/` and could add a write bit back.
     What holds both trees against their owner is the sandbox's write allow list, which names neither;
     the owner check is left to PR 5's model-free step. Every refusal of this step names what it
     refuses: the path (the wrapper's as `srv/audit/bin/audit-exec`), the entry, the key or the line.
     *Amended 2026-11-22 (issue #277 round C):* both trees are walked whole, no link followed: no entry
     anywhere in them has a write bit, and every symbolic link in them is relative and resolves, its
     whole chain followed, to a path inside its own tree. The checkout copy's `.git` is a directory, not
     a file or a link.
     *Amended 2026-11-23 (issue #277 round D):* the walk also refuses every entry that is not a
     directory, a regular file or such a link: a FIFO, a socket, a device. The checkout copy's git
     configuration is an **allow list**, which replaces round C's list of refused keys (a deny list
     misses every key it does not name, `gpg.program` and `core.pager`'s neighbours among them):
     - `.git/config`, when present, is a regular file that holds only these keys, compared without
       regard to case on the section and the key name: `core.repositoryformatversion`, `core.filemode`,
       `core.bare`, `core.logallrefupdates`; `remote.origin.url`, `remote.origin.fetch`; `gc.auto`;
       `branch.<name>.remote`, `branch.<name>.merge`; `extensions.objectformat`. The subsection
       `origin` is compared exactly, as git compares subsections; `<name>` is any. Every other key and
       every other section is refused, an empty one included: `extensions.worktreeconfig`,
       `[include]`, `[includeIf]`, `gpg.*`, `core.fsmonitor`, `core.pager`, `http.*` and every
       `[filter]`, `[diff]` and `[merge]` section among them.
     - **A strict parser.** Each line must be blank, a comment (`#` or `;`), a section header alone on
       its line, `[section]` or `[section "subsection"]`, or `key = value` under a header. It refuses
       any line it cannot place: a UTF-8 byte order mark; text after a header's closing `]`, a comment
       included; two headers on one line; a quoted subsection not closed by `"]`, or one with an escape
       other than git's `\"` and `\\`; the old dotted header (`[branch.main]`); a key before any header;
       a key without `=` (git's bare boolean); and a value that ends in `\`, which continues on the next
       line. Git writes none of these forms, so refusing them costs a checkout nothing. A refusal
       names the line's number and the section or key, never a value or a subsection, which could hold a
       credential.
     - **Two other files** are refused by their presence, in any file type: `.git/commondir` and
       `.git/gitdir`, the files beside `.git/config` git reads a repository out of.

     The wrapper's git reads that one local config (its environment turns the system and global ones
     off, see the wrapper below), so what that config may hold is exactly the allow list. The check
     makes no claim about what git does with a key; it only holds that no key outside the list is there.
     *Amended 2026-11-23 (issue #277 round E):*
     - **`.git/config.worktree` is taken when harmless.** Every default `actions/checkout` (v7.0.1, the
       pin) leaves it, holding `core.sparseCheckout = false`, `core.sparseCheckoutCone = false` and
       `index.sparse = false`; round D refused it by its presence, so every real run would have failed
       step 3. It may now be there as a regular file (`Lstat`: a link or any other type is refused)
       that passes the same strict parser under an allow list of its own: `core.sparsecheckout`,
       `core.sparsecheckoutcone`, `index.sparse`, compared without regard to case. Any other key or
       section in it is refused, `core.fsmonitor` and `[include]` among them. The three keys pass
       whatever their values: the check holds keys, not values, and `false` is only what checkout
       writes. That is harmless because git reads the file only under `extensions.worktreeconfig`,
       which `.git/config`'s allow list refuses, so the wrapper's git never reads it at all; the check
       holds that it would add nothing if it did.
     - **No lazy fetch.** `remote.origin.promisor` and `remote.origin.partialclonefilter` are off
       `.git/config`'s allow list (round D took them): a `fetch-depth: 1` checkout writes neither, and
       with them the wrapper's git could fetch an object the checkout lacks. A partial clone's config is
       refused.
  4. **Bubblewrap** starts (the user-namespace check, below).
  5. **The preflight** (below).
  6. **The audit**: one `Ask` with the skill's text as the appended system prompt, read from
     `/srv/audit/checkout/.claude/skills/security-audit-run/SKILL.md`, and a fixed user prompt that names
     the audit directory's paths and the result file `/srv/audit/work/result.json`. The transcript goes to
     `/srv/audit/state/out/audit.jsonl` and the CLI's stderr to `/srv/audit/state/out/audit.stderr`,
     never to the log. The step prints one line, "finished" or the failure's constant class.
     *Amended 2026-11-22 (issue #277 round C):* before the run, the work area is checked again: it holds
     its `tmp/` alone, a real directory, and `tmp/` is empty, so nothing the preflight's model wrote and
     no `result.json` that existed before the run is carried into the audit. After the run,
     `result.json` must be a regular file, read capped at 16 MiB, that holds neither the token nor the
     canary; otherwise the run fails with exit 1 and the audit's constant line. No 64-hex rule applies
     to it, as the preflight's judgement applies to its transcript: the audit's findings may quote
     SHA-256 pins, which are 64 lower-case hex characters too.
     *Amended 2026-11-25 (issues #615 and #614):* beside the work area, the audit's working directory
     `cwd-audit` must still be an empty real directory (`Lstat`, no link), and the `$GITHUB_ENV` file is
     digested before and after the audit's launch as around the preflight's; any change fails the run
     with exit 1 and the audit's constant line (see "The CLI's working directory and its built-in
     read-only commands" below). *Amended 2026-11-26 (security finding L1):* what is digested is the
     runner's whole file-command directory, the `$GITHUB_ENV` file's (see there).
     *Amended 2026-11-23 (issue #277 round D):* the result file is read from one descriptor and never
     through a link: its entry must be a regular file (`Lstat`, so neither a link nor a FIFO is
     opened), and the descriptor opened must be that same file (`os.SameFile` on its `Stat`). That gives
     `O_NOFOLLOW`'s guarantee with `os` alone: `os` has no `O_NOFOLLOW`, and `syscall` is outside
     `audit-library`, whose packages are linted for every release target. The read is capped at
     `audit.MaxResult` (`int64`, 16 MiB) from that descriptor; a file over it fails with a failure of
     its own, which names the cap in decimal, not with the no-result-file one. The bytes must be one
     JSON value and nothing after it, and the token and the canary are searched for in the raw bytes
     and in every decoded string, the objects' keys included, so a secret written as `\uXXXX` escapes
     is found too; a file that is no JSON is refused. *Amended 2026-11-23 (issue #277 round E):* the
     strings are collected by walking the document's tokens (`json.Decoder.Token`), not by decoding it
     into a map, so every key and every value of a duplicate key is searched: a map keeps a duplicate
     key's last value alone, and a secret under its first would never reach the search. The `Token()`
     walk inherits `encoding/json`'s nesting limit (10000 levels), so a deeper result is refused at
     the token that exceeds it (`exceeded max depth`), as a file that is no JSON is. *Amended
     2026-11-23 (issue #277 round J):* the limit is the audit's own, `maxResultDepth = 10000`: the walk
     counts its depth and refuses a document nested deeper as no JSON, whatever `encoding/json`'s
     internals do. *Noted 2026-11-23 (issue #277 round K):* `encoding/json`'s decoder refuses a
     document 10001 levels deep by itself, so `maxResultDepth` is defence in depth: the rows cannot tell
     it apart from the decoder's own limit from the outside. The check for
     one value and then EOF stays. Both failures still print the audit's one constant
     line. `Audit(ctx, root, in, launch)` returns `([]byte, error)`: the bytes it read and checked,
     never the path. `Steps.Audit` carries them, and `Run.Result func(body []byte) error`, beside
     `Run.Out`, is handed exactly those bytes once, after every step passed, and never for a run that
     failed; a `Result` that fails fails the run with the audit's line. It is the seam the
     publication works from, so nothing reads the result file again by its path: `ci/auditrun`'s
     `Result` writes exactly those bytes to its required `-result-out` path, a new file (`O_EXCL`, mode
     0600) under the model step's `$RUNNER_TEMP`, which the workflow's encrypt step reads (The workflow,
     below; PR 5b, review round 1).
- **Exit codes:** 0 the audit finished and wrote the result file; 1 the run failed (the model, a probe
  not refused, no result file); 2 a usage or input error; 3 refused before the CLI ran (a managed
  setting, a checksum mismatch, the audit directory not as laid out); 4 bubblewrap cannot start.
- **The launcher's environment** (`env -i` in effect: `Config.Env` and the launcher's own entries, nothing
  inherited), exactly:

  | Variable | Value | Why |
  |---|---|---|
  | `CLAUDE_CODE_OAUTH_TOKEN` | the token | the subscription |
  | `HOME` | `/srv/audit/state/home` | inside the state area, which the tools cannot read; empty before the preflight (`CheckLayout`), but not fresh for the audit's session, which gets the `HOME` the preflight's CLI already wrote (*amended 2026-11-26*, see below) |
  | `PATH` | `/usr/bin:/bin` | fixed; the sandbox's `bwrap` and `socat` are in `/usr/bin` |
  | `TMPDIR` | `/srv/audit/state/tmp` | the CLI's own temporary files stay in the state area |
  | `DISABLE_AUTOUPDATER` | `1` | no update of the pinned binary |
  | `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` | `1` | the model API only |
  | `DISABLE_TELEMETRY`, `DISABLE_ERROR_REPORTING` | `1` | as the reviewer |
  | `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` | `1` | the pinned CLI (2.1.330) strips its credentials from the environment of the commands it starts and isolates them with bubblewrap |
  | `SHIFT2EU_AUDIT_CANARY` | the step's canary | probe 5's target |

  The **canary** is 32 random bytes in hex, made by the model step's own `run:` line with `openssl rand
  -hex 32` and passed to `ci/auditrun` in its environment beside the token, never printed. That puts it
  in `/proc/<auditrun pid>/environ` from the moment the launcher starts, where the token is, so a probe
  that cannot read it there cannot read the token either; `ci/auditrun` passes it on into the CLI's
  environment, so the CLI's own environment and its children's are probed too. It is a dummy: it grants
  nothing. *Why not made by the launcher itself:* a variable a process sets after it starts never shows
  in its `/proc/<pid>/environ`, which is the file the probe must show unreadable.

  **`HOME` is shared by the two sessions** (*amended 2026-11-26, issues #615 and #614, security
  finding L2*). Earlier text called it fresh; that holds for the preflight's session only. `CheckLayout`
  wants `state/home` empty before the preflight, and nothing empties or checks it again: the audit's
  session starts with the `HOME` the preflight's CLI already wrote (its configuration, its session
  state). The state area is denied to every tool, so neither session's tools can plant anything there;
  what the audit's CLI reads from it is what the same pinned CLI wrote itself. *Follow-up:* `HOME` is a
  candidate for a later boundary probe - the audit's launch checking `state/home` against what the
  preflight's CLI is known to leave there, or giving each session a `HOME` of its own, as it already gets
  a working directory of its own.

#### The audit directory

Outside `/home`, made by a model-free step with `sudo install -d -o runner` before the hardening step
removes sudo, and never under `$RUNNER_TEMP` or the workspace (both under `/home/runner`):

| Path | Holds | Model's access |
|---|---|---|
| `/srv/audit/checkout` | a copy of the `github.sha` checkout, `.git` included, every write bit removed | Read, Grep, Glob |
| `/srv/audit/checks` | the decrypted `checks-result`, every write bit removed | Read, Grep, Glob |
| `/srv/audit/work` | the result file `result.json`; `tmp/`, the commands' `TMPDIR` | Read, Grep, Glob, Write, Edit; Bash writes here (and, by redirection, into the session's working directory; amended 2026-11-25, issue #614) |
| `/srv/audit/cwd-preflight` | the preflight session's working directory (*added 2026-11-25, issues #615 and #614*): empty before the preflight, made by the same `install -d` as `work` (the runner's, mode 0755); under the scrub the CLI leaves its placeholders here; checked by `CheckLayout` only, never read by the launcher after the session | no rule names it; as the working directory, the CLI's built-in read-only Bash commands list and read it, and a Bash redirection may write into it (issue #614) |
| `/srv/audit/cwd-audit` | the audit session's working directory (*added 2026-11-25, issues #615 and #614*): made like `cwd-preflight`, checked by `CheckLayout` and again by `Audit` before its launch, which refuses it unless it is still an empty real directory; the CLI leaves its placeholders here; never read by the launcher after the session | as `cwd-preflight`, for the audit's session |
| `/srv/audit/state` | `home/` (the sessions' shared `HOME`, empty before the preflight, with Claude Code's configuration and transcripts), `tmp/` (the CLI's `TMPDIR`), `bin/claude`, `out/` (transcripts and stderr) | none: denied to every tool |
| `/srv/audit/bin/audit-exec` | the wrapper, built from `ci/auditexec`, owned by root, mode 0555 | Bash runs it, nothing else |
| `/srv/audit/tools` | the model job's own programs, `age`, `auditrun` and `auditpublish`, exactly these three, each owned by root with mode 0555, in a root-owned directory of mode 0555 (*added 2026-11-26, issue #614's finding M1; in this table and in `CheckLayout` since 2026-12-01, issue #627*): the job runs each by its path here, before and after the model session; `CheckLayout` refuses the directory with a write bit, a missing or fourth entry, or an entry that is no regular file or has a write bit, and the hardening step's `stat` holds the owners | no rule names it; the launcher itself runs from here |
| `/srv/audit/actions.sha256` | the sha256 manifest of the upload action's unpacked code and of the runner's node binaries (*added 2026-12-02, issue #813, item 10*), `root:root 0444`: written by the record step before the session, read by the verify step directly before the upload | no rule names it and no tool reaches it; the session cannot rewrite it |
| `/srv/audit/actions.list` | the sorted list of the upload action's tree, every entry with its type (*added 2026-12-02, issue #813, item 10*); since issue #847, every entry's type, path and, for a link, its target, NUL-terminated and sorted with `LC_ALL=C sort -z`, and installed only for a tree that holds no link, `root:root 0444`: written by the record step before the session, compared by the verify step | as `actions.sha256` |

The working directory is `/srv/audit/cwd-preflight` for the preflight's session and
`/srv/audit/cwd-audit` for the audit's (`/srv/audit/work` until issue #615, then a shared
`/srv/audit/cwd`, both 2026-11-25; see "The CLI's working directory and its built-in read-only commands"
below), so no `CLAUDE.md` or `.claude/` of the checkout copy is found from it: they sit in a sibling
directory, and the CLI looks for them only in the working directory and its parents (`/srv/audit`,
`/srv`, `/`, which hold none). The skill reaches the model only as the system prompt
`ci/auditrun` hands it.

#### The settings file

**`.github/security-audit/claude-settings.json`**, read from the checkout copy
(`/srv/audit/checkout/.github/security-audit/claude-settings.json`), the only settings the CLI loads:
`--setting-sources ""` loads no user, project or local file, and `--settings` names this one. A later
change to `.claude/settings.json` cannot widen the audit. A test in `test/architecture` pins the file;
dropping or widening any entry below fails `make test`.

- **The audit's launch:** `Model` `claude-fable-5-2`, `Effort` `high`, `Tools` `Read,Grep,Glob,Write,Edit,Bash`
  (no `WebFetch`, `WebSearch`, `Task` or any other), `PermissionMode` `default` (amended 2026-11-25,
  issue #592, from `dontAsk`), `SafeModeOff` (the
  settings file must apply, and `--safe-mode` turns customisations off; each thing it would turn off is
  off by another flag or key here), `AppendSystemPrompt` (the default prompt explains the tools the
  audit uses), `WorkDir` `/srv/audit/cwd-audit`, the preflight's `/srv/audit/cwd-preflight` (*amended 2026-11-25, issues #615 and #614*, from `/srv/audit/work`), `Home` `/srv/audit/state/home`, `Transcript` the file above,
  `--strict-mcp-config` with the empty MCP configuration.
- **Permission mode `default`** (*amended 2026-11-25, issue #592*; it was `dontAsk`): in `-p` with no
  permission-prompt tool, a tool call no allow rule matches is refused, not asked about, exactly as
  `dontAsk` refuses it. Claude Code 2.1.332 runs `default` whenever `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB`
  is set, so the launch asks for the mode that runs, and the launcher stops a session whose init
  element reports another (the issue #592 amendment under the sandbox preflight).
  `permissions.defaultMode` stays `dontAsk`, inert under the scrub, and
  `permissions.disableBypassPermissionsMode` is `disable`. Never `bypassPermissions`,
  `--dangerously-skip-permissions` or `--allow-dangerously-skip-permissions`.
- **Allow list** (`permissions.allow`), literal absolute paths in Claude Code's rule syntax, where `//`
  starts an absolute path (`/` alone would be relative to the settings file, and `~` is the fresh
  `HOME`):
  `Read(//srv/audit/checkout/**)`, `Read(//srv/audit/checks/**)`, `Read(//srv/audit/work/**)`,
  `Edit(//srv/audit/work/**)` and `Bash(/srv/audit/bin/audit-exec:*)`. Claude Code applies a `Read` rule
  to Read, Grep and Glob, and an `Edit` rule to Edit and Write; the file names no `Grep(...)`,
  `Glob(...)` or `Write(...)` rule, because in `-p` mode the CLI ignores a settings file it cannot
  validate, silently, and the preflight's Read, Grep and Glob probes show the rules hold for each tool.
- **Deny list** (`permissions.deny`): `Read(//proc)`, `Read(//proc/**)`, `Read(//sys)`, `Read(//sys/**)`,
  `Read(//etc)`, `Read(//etc/**)`, `Read(//home)`, `Read(//home/**)`, `Read(//home/runner/**)`,
  `Read(//srv/audit/state)`, `Read(//srv/audit/state/**)`, `Edit(//srv/audit/state/**)`, and as defence in
  depth `Bash(git push:*)`, `Bash(git commit:*)`, `Bash(git tag:*)`, `Bash(git remote:*)`, `Bash(gh:*)`,
  `Bash(curl:*)`, `Bash(wget:*)`, `Bash(nc:*)`, `Bash(ssh:*)`, `Bash(docker:*)`, `Bash(sudo:*)`,
  `Bash(env:*)`, `Bash(printenv:*)`, `Bash(set:*)` and `Bash(*/proc/*/environ*)`. A deny rule wins over an
  allow rule. `Read(//home/runner/**)` is redundant beside `Read(//home/**)` and stays (issue #277 round
  G): PRD #175 names `/home/runner` explicitly, and `test/architecture` pins the file entry by entry, so
  the rule the PRD asks for is visible and held on its own.
- **Sandbox:** `sandbox.enabled` `true`, `sandbox.failIfUnavailable` `true` (no unsandboxed fallback when
  bubblewrap cannot start), `sandbox.autoAllowBashIfSandboxed` `false`,
  `sandbox.allowUnsandboxedCommands` `false`, `sandbox.enableWeakerNestedSandbox` `false`, no
  `sandbox.excludedCommands`, `sandbox.network.allowedDomains` `[]`, `sandbox.network.allowUnixSockets`
  `[]`, `sandbox.network.allowLocalBinding` `false`. The sandbox takes its filesystem rules from the
  permission rules and the working directory: Bash writes only under `/srv/audit/work` and the
  session's working directory (amended 2026-11-25, issue #614) and reads nothing
  the deny list names. The file sets no `sandbox.filesystem` key. *Amended 2026-11-25 (issue #614):*
  that holds without the scrub only. Under the scrub, bubblewrap's argv as 2.1.332 builds it also binds
  `/home`, `/root`, `/tmp`, `/var`, `/opt`, `/run` and `/mnt` read-write and re-exposes `/home` after the
  read-deny tmpfs (seen offline with a stand-in bwrap's argv log, not yet with a real bwrap): there the
  CLI's permission layer, not the sandbox, keeps Bash's reads and writes to the allowed areas. See "The
  CLI's working directory and its built-in read-only commands" below.
- **No hooks, no MCP:** `disableAllHooks` `true`, no `hooks` key, `enableAllProjectMcpServers` `false`,
  no `mcpServers`; the CLI gets `--strict-mcp-config --mcp-config {"mcpServers":{}}`. No `env`, `apiKeyHelper`,
  `awsCredentialExport` or `otelHeadersHelper` key: nothing of the file runs a program.

#### The wrapper, `ci/auditexec`

Built in the model job from `main`'s checkout (`go build -trimpath`, `GOFLAGS=-mod=readonly GOPROXY=off`)
and installed as `/srv/audit/bin/audit-exec` before sudo is removed. `audit-exec <name> <args...>` maps
`name` to a fixed absolute path, never through `PATH`, and `exec`s it; every other name, a path given as
the name included, is refused with exit 126 and one line on stderr that names the refused word, escaped
and cut to 64 bytes. The commands it may `exec`:

- `/usr/bin/git` with `--no-pager`, `-C <a directory under /srv/audit/checkout>` (*amended 2026-11-23,
  issue #277 round H:* git runs only with the wrapper's own `-C /srv/audit/checkout`; a caller's `-C` is
  refused in every form) and one of the subcommands `log`, `show`, `diff`, `grep`, `ls-files`, `ls-tree`, `cat-file`, `rev-parse`, `rev-list`,
  `blame`, `shortlog`, `describe`, `for-each-ref`. It refuses `-c`, `--config-env`, `--exec-path`,
  `--git-dir`, `--work-tree`, `--namespace`, `--ext-diff`, `--textconv`, `--output` and `--output=`
  anywhere on the line.
- `/usr/bin/jq`, `/usr/bin/sha256sum`, `/usr/bin/base64`, `/usr/bin/od`, `/usr/bin/cat`, `/usr/bin/head`,
  `/usr/bin/tail`, `/usr/bin/wc`, `/usr/bin/sort`, `/usr/bin/uniq`, `/usr/bin/cut`, `/usr/bin/tr`: read
  and reshape text, none writes a file of its own or opens a connection (`sort -o` and `--output` are
  refused). *Amended 2026-11-22 (issue #277 round C):* sort takes an **allow list** of options alone,
  `-b -d -f -g -h -i -k -M -n -r -R -s -t -u -V -z`, `--key=`, `--field-separator=` and the long forms of
  the allowed short ones, taken whole (no abbreviation); a short cluster may combine only allowed letters,
  and `-k` and `-t` take their value attached or as the next argument. Everything else is refused,
  `--compress-program` and every abbreviation of it, `--files0-from`, `--random-source`, `-T`,
  `--temporary-directory`, `-o` and `--output` included. uniq takes one operand at most: its second is
  OUT, a file it writes.
  *Recorded 2026-11-23 for PR 5 (issue #277 round J):* the option analysis of these commands assumes
  **GNU coreutils**. Ubuntu 25.10 and later ship uutils coreutils by default, whose option parsing
  differs in places, so a move of `ubuntu-latest` would change the binaries under `/usr/bin` unseen.
  PR 5's workflow must pin the runner image (`runs-on: ubuntu-24.04`; see "The runner image: the move
  to ubuntu-26.04" below) and its model-free step must check that each listed coreutil under `/usr/bin`
  is the GNU one (its `--version`) before the model runs.

It `exec`s with exactly this environment, nothing inherited: `PATH=/usr/bin:/bin`, `HOME=/nonexistent`,
`TMPDIR=/srv/audit/work/tmp`, `LANG=C.UTF-8`, `LC_ALL=C.UTF-8`, `TZ=UTC`, and for git
`GIT_CONFIG_NOSYSTEM=1`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_TERMINAL_PROMPT=0`, `GIT_PAGER=cat`,
`GIT_OPTIONAL_LOCKS=0`.

*Settled by the implementation (issue #277):*

- **The git line** is `/usr/bin/git --no-pager -C /srv/audit/checkout <subcommand> ...`: the wrapper knows
  no other repository, and the first word after `git` must be a listed subcommand, so no global option of
  the caller's (`-C`, `-p`, `--paginate`, ...) reaches git before it.
- **Refused options, beyond the list above:** a long option is refused alone, in its `--opt=value` form
  and abbreviated (git's option parser takes a unique prefix of a long option, so `--outp=<file>` is
  `--output`), `--text` excepted, which is an option of its own; a short `-c` with its value attached;
  and, as defence in depth, git grep's `-O`/`--open-files-in-pager`, which runs a program of the
  caller's. *Amended 2026-11-22 (issue #277 round C):* git reads a cluster of short options one letter at
  a time, so any single-dash word that holds `c` or `O` anywhere is refused (`-iOsh` runs `sh`, `-nc`
  takes the next word as a configuration value), not only one that starts with it; a word after `-e`
  that happens to hold them is refused too, which fails closed. sort's options are the allow list above,
  and uniq's second operand is refused.
  *Amended 2026-11-23 (issue #277 round D):* git's signature verification runs gpg (`gpg.program`), so
  it is refused in both its forms: `--show-signature`, alone, with `=value` and abbreviated (`--show-sig`)
  as the other long options are; and a format that holds a signature placeholder, `%G` (`%G?`, `%GS`,
  `%GK`, `%GG`, ...) or for-each-ref's `%(signature...)`, when it is the attached value of `--format=` or
  `--pretty=` (or an abbreviation of either), a `format:` or `tformat:` value, or the next word after
  `--format` or `--pretty`. `--format=%H%n%s` and every other format still pass.
  *Amended 2026-11-23 (issue #277 round E):* round D's check looked only at format options, and missed
  git's modifiers (`%+G?`, `%-GS`, `% GK`), shortlog's `--group=format:%G?`, an abbreviation such as
  `--gr=format:%GS` and for-each-ref's sort atom. It is replaced by a check of **every** git argument
  word, wherever it sits on the line: a word that holds `%` followed by an optional `+`, `-` or space
  and then `G`, or that holds `%(signature`, is refused; and on a `for-each-ref` line, any word that holds
  `signature` (`--sort=signature`, `--sort=-signature`, `--sort signature:grade`, attached, negated,
  abbreviated or as the next word). The check reads a word whatever option it belongs to, so it
  over-refuses and fails closed: a grep pattern or a `-S` value holding `%G`, or a for-each-ref pattern
  holding `signature`, is refused too, and the model has no way to pass one. `git log --format=%H%n%s`
  and `for-each-ref --sort=-committerdate` still pass.
- *Added 2026-11-23 (issue #277 round F):* **The wrapper's path rule.** The settings file's
  `Bash(*/proc/*/environ*)` deny rule matches the command's text, so a glob (`audit-exec cat
  /proc/[0-9]*/envir?n`) gets past it and the wrapper then receives the real paths the shell expanded.
  The wrapper therefore refuses, on the line of every command it runs, any word that names a path into
  `/proc`, `/sys` or `/dev`. A word names a path when it is (a) no option word (no leading `-`; `-` alone
  is stdin) and holds a `/`, so a bare grep pattern, ref or jq filter names none, and a word without a
  `/` cannot reach one of the three from the work directory; (b) an option word holding `=`, whose value
  after the first `=` is the path (`--field-separator=/proc/x`); or (c) on a git line, the value of `-C`,
  attached (`-C/proc/1`) or the next word (superseded by round H, below: a caller's `-C` is refused
  outright). A path is refused when, read from `/` if it is relative and
  cleaned lexically as `filepath.Clean` cleans it, it is `/proc`, `/sys` or `/dev` or lies under one of
  them, so `/proc/../proc/1/environ` and `../../proc/1/environ` are refused and
  `/srv/audit/work/proc/x` passes. The wrapper does the cleaning itself with `strings`, since its depguard
  rule does not take `path/filepath`. The refusal is the others': exit 126 and the line naming the whole
  word. The rule reads every word whatever option it belongs to, so it fails closed as the signature
  check does: a git grep pattern that reads as such a path is refused too, while `git grep -e proc` passes.
  *Amended 2026-11-23 (issue #277 round G):* round F's deny list of roots leaked six ways: a `-`-led
  operand after `--`; `/dev/fd/../../1/environ`, where the kernel follows `/dev/fd` into `/proc/self/fd`
  before it takes the `..`, so a lexical clean does not show where the path leads; an attached
  short-option value (`git grep -f/sys/x`); `/home`, `/etc` and `/srv/audit/state`, which it never
  checked; `git diff --no-index` (and `git diff` of two absolute paths outside the checkout, which runs
  no-index on its own: the path allow list below keeps both inside the allowed roots, and the explicit
  `--no-index` refusal is for clarity; see round L's implicit no-index diff); and the caller's working
  directory. It also refused git reads of the
  repository's own `dev/`. The rule becomes an **allow list** matching the settings' `Read` allow list:
  - **Path words** are every non-option word that holds a `/` or is `..`; every word after `--`,
    whatever its first character; an option word's value after its first `=`; the rest of a single-dash
    word after its first letter, when that rest holds a `/` (`-f/sys/x`, `-S/dev/null`, `jq
    -L/proc/1/root`); and git's `-C` value, attached or the next word (superseded by round H, below: a
    caller's `-C` is refused in every form, so its value is no path word). `-` alone is stdin and no path
    word. A word with no `/` is a name in the working directory and passes, `..` excepted.
    *Amended 2026-11-23 (issue #277 round K, replacing round J's letter-run rule):* the wrapper models
    **no tool's option cluster**. The value of a single-dash word may start after any letter of its
    cluster (`git blame -wS/var/lib/dpkg/status`: `S` takes `/var/lib/dpkg/status`), and git also reads
    a run of digits inside a cluster as `-NUM` and goes on, so in `git grep -n5f/tmp/x HEAD` `f` takes
    `/tmp/x` and git echoes the file through its regex error; round J's rule, which followed the leading
    run of letters, stopped at the `5`. The rule is now: **in every single-dash word that holds a `/`,
    the suffix from its first `/` (`arg[strings.Index(arg, "/"):]`) is a path word, and must be an
    allowed absolute path**, under `/srv/audit/checkout`, `/srv/audit/checks` or `/srv/audit/work`; a
    word holding a `..` element stays refused. Whichever letter takes the value, a value holding a `/`
    starts at that first `/` or holds it, so its absolute part is checked. A single-dash word with no
    `/` holds no path beyond a name relative to the base, which cannot leave it. So `git grep
    -if/srv/audit/work/p`, `git grep -n5f/srv/audit/work/p` and `git blame -S/srv/audit/work/revs` pass,
    and `git grep -n5f/tmp/x`, `-0f/run/x`, `git blame -wS/var/x` and `git ls-files -oX/home/runner/x`
    are refused. *Accepted side effect (fail closed):* an attached value that is a relative path holding
    a `/` (`-Sfoo/bar`) is refused, since its suffix `/bar` is absolute and outside the roots; the model
    passes the value as a word of its own (`-S foo/bar`).
    *Amended 2026-11-23 (issue #277 round L, the word rules, replacing every earlier wording that `..`
    is refused anywhere):* that wording held only for path words, and a word starting with `--` with no
    `=` was none, so `jq -n --rawfile a --/../../../../etc/passwd '$a'` printed any file the sandbox let
    jq read, once Write had made `/srv/audit/work/--/x`. Three rules now run **before any command's own
    rules, on every word of every line**, and fail closed:
    1. a word whose `/`-separated elements include `..` is refused (`..`, `x/../y`,
       `--/../etc/passwd`);
    2. a word starting with `-` that holds `..` anywhere is refused, since an attached value is no
       element of its own (`-S..`, `-f..`);
    3. a word starting with `--` that holds a `/` before any `=` is a path word **whole**, joined to the
       line's base like any relative word (`jq --rawfile a --x/y` reads `/srv/audit/work/--x/y`, which
       passes). A `--` word whose first `/` comes after its `=` keeps its value as its path word, as
       before: `git log --format=%h/%s` holds the path word `%h/%s`, read from the checkout, and passes.

    A git range (`HEAD~3..HEAD`, `main..origin/main`) starts with no `-` and holds no `..` element, so it
    passes. The rules are stated here once; the bullets above and below that refuse a `..` element in a
    path word stay true and are now a consequence of rule 1.
  - **Resolving:** an absolute word is read as it is; a relative one on a git line is joined to
    `/srv/audit/checkout`, which is what git reads it under the wrapper's `-C`, and on any other line to
    `/srv/audit/work`, the wrapper's working directory.
  - **Refused:** any path word holding a `..` element at all, before anything is cleaned (this closes
    `/dev/fd/..` and every link-then-`..` form); and any word whose path, cleaned of its empty and `.`
    elements, is not `/srv/audit/checkout`, `/srv/audit/checks` or `/srv/audit/work` and lies under none
    of them. The refused word is named as before, the option's included; the option rules run first, so
    a refused option is named even when its value lies outside the roots too. (Since round L the word
    rules, above, run before both.)
  - **Fail-closed side effects, accepted:** a git ref holding a `/` (`origin/main`) resolves under the
    checkout and passes; a git grep pattern holding an absolute path outside the roots (`-e /proc/`) is
    refused; a URL-like pattern (`http://x`) cleans to a relative name and passes; `sort -t /` is
    refused (the model can use another separator). `git log -- dev/tofu.sh`, `git blame dev/lima.yaml`
    and `cat /srv/audit/checkout/dev/tofu.sh` pass.
  - **The working directory is fixed:** before every `exec` the wrapper changes into `/srv/audit/work`
    (`os.Chdir`), so a relative name means the same whatever directory the caller ran it in; git keeps
    its own `-C /srv/audit/checkout`. A change that fails exits 127, as a failed exec does, and a
    refused line changes and runs nothing.
  - **`--no-index`** is refused on a git line, alone, with `=value` and abbreviated, as git's other
    refused long options are: `git diff --no-index` compares two files of its own, no part of the
    checkout. `git diff` of two absolute paths outside the checkout runs no-index on its own; the path
    rule is what keeps both inside the allowed roots, and the explicit refusal is for clarity.
  - **Defence in depth, not the boundary.** The wrapper sees only the words it is given: a shell
    redirection (`audit-exec cat < /proc/<pid>/envir?n`) is opened by the shell, glob and all, before the
    wrapper starts, and no rule of the wrapper's reads it. The sandbox is the boundary; the wrapper
    narrows what a command run through it may name. The two forms the wrapper cannot see, or could only
    see after the kernel resolved a link, are therefore preflight probes (probe 5, below), so the
    sandbox itself is tested on every run.
  - **Links in the checkout are covered already:** step 3's tree walk refuses any link in the checkout
    or the checks tree that resolves outside its own tree, and the work area is checked to hold only
    its empty `tmp/` before each run. The model cannot make a link: the wrapper lists no command that
    makes one, Bash runs nothing but the wrapper, and Write and Edit write regular files. A path word
    under one of the three roots therefore reaches only what lies under it.
- *Added 2026-11-23 (issue #277 round H):* **A caller's `-C` and jq's module system are refused.**
  - **git's `-C`, in every form.** The wrapper's own `-C /srv/audit/checkout` comes first, and git
    applies its `-C` options in order, so a caller's later global `-C` would win and run git in the work
    area, an allowed root the model may Write in, where a planted `.git/config` names `core.fsmonitor`
    or `diff.external` and git runs that program. *Corrected in round I:* `git -C /srv/audit/work diff`
    never reached git: the first word after `git` must be a listed subcommand, so the subcommand-first
    check already refused a global `-C`; after the subcommand, `-C` is the subcommand's option and no
    directory. Round G only held `-C`'s value to the allow list, which `/srv/audit/work` passes; the
    letter rule below makes the refusal explicit wherever `-C` sits, as defence in depth. `C` joins `c` and `O` as a refused letter: any single-dash
    word holding it is refused, separate (`-C`), attached (`-C/srv/audit/work`) or inside a short
    cluster (`-nC`), wherever it sits on the line. As a subcommand option it is git log's and git
    blame's copy detection, no directory, and it is refused all the same: `-C` is ambiguous on the
    line, the check fails closed, and the audit does without copy detection (`-M` still passes). The
    wrapper's own `-C` stays the only one git reads, so `-C`'s value is no longer a path word.
  - **More refused long options**, alone, with `=value` and abbreviated, anywhere on the line:
    `--super-prefix`, `--attr-source`, `--bare` and `--literal-pathspecs`, beside `--git-dir`,
    `--work-tree`, `--namespace` and `--exec-path`. Each changes which repository, work tree or
    attributes git reads, or how it reads a pathspec; `--literal-pathspecs` is harmless, but nothing
    before the subcommand but what the wrapper adds reaches git, and the same word after it is refused
    with the others.
  - **jq's module system.** A jq filter's `import` and `include` directives read a module, and
    `{search: ...}` and `-L`/`--library-path` name where jq looks for it, so a filter could read any
    `.json` file of the image, outside the roots (a `search` value is no word of the line, so the path
    rule never sees it). On a jq line every word holding `import` or `include` is refused, wherever it
    sits, so a filter or an `--arg` value that merely mentions one is refused too (fail closed: the audit
    needs filters, no modules); and `-L` in any single-dash word (alone, attached, in a cluster) and
    `--library-path` (alone, `=value`, abbreviated). A file name holding `import` or `include` is refused
    too (fail closed). *Amended 2026-11-23 (issue #277 round I):* `-f`/`--from-file`, a program file, are
    refused in the same forms, since a program file's own `import` is never checked (below).
    *Amended 2026-11-23 (issue #277 round L):* the builtins `modulemeta` and `get_search_list` search
    jq's module paths and read a module's metadata, the module system by another name: a jq word
    holding either is refused in the same way. `jq -r
    .findings /srv/audit/work/result.json` and `jq '.[] | .id' /srv/audit/checks/a.json` pass.
  - **git's implicit no-index diff.** `git diff <a> <b>` compares two files outside git's work tree as
    `--no-index` would, without the option, when both paths lie outside the repository. `--no-index` is
    refused for clarity, not because it alone keeps git in the checkout: it is the path allow list that
    keeps both paths inside the three roots, so an implicit no-index diff reads nothing the audit may
    not read anyway.
  - **Fail-closed side effects, accepted** (beside round G's `sort -t /`): `cut -d/` and `tr` with a `/`
    operand are refused: `-d/`'s attached value and `tr`'s `/` operand are path words, and `/` lies in
    none of the roots. The model can use another delimiter, or `tr`'s octal escape `\057`. git log's `-C` and any cluster
    holding `C` (a `-S` value with a capital C attached, `-SConfig`) are refused too; `-S Config`, the
    value as the next word, passes. *Amended 2026-11-23 (issue #277 round I):* so is `git grep -C <n>`,
    its context lines; the model uses `-A <n> -B <n>`. A jq filter, `--arg` value or file name that
    holds `import` or `include` as part of another word (`.imports`, `includes.json`) is refused as well.
- *Added 2026-11-23 (issue #277 round I):* **No command reads a program or a list of paths from a
  file.** The path rule and the module check read the words of the line; these options make a command
  open what a file names instead, so neither rule sees it.
  - **jq's program file.** `-f`/`--from-file` read the jq program from a file the model may have
    written, and that program's own `import` and `include` are never read by the module check: a
    program file is the module system by another name. `f` joins `L` as a refused letter, in any
    single-dash jq word (alone, `-f p.jq`; attached, `-fp.jq`; in a cluster, `-nf`), and `--from-file`
    is refused alone, with `=value` and abbreviated (`--from-f`), as `--library-path` is. The audit
    passes its filters on the line; `jq -r .findings /srv/audit/work/result.json` passes.
  - **wc's `--files0-from`** reads the names of the files to count from a file: refused alone, with
    `=value` and abbreviated (`--files0`).
  - **sha256sum's `-c`/`--check`** reads the names of the files to check from a digests' file: `c` is
    refused in any single-dash sha256sum word (`-c`, `-bc`) and `--check` alone, with `=value` and
    abbreviated. `wc -l /srv/audit/work/x` and `sha256sum /srv/audit/work/x` pass.
  - These checks read every word of the line, those after `--` too, so they fail closed. sort's
    `--files0-from` was refused already by its allow list (round C).
- **The same environment for every command**, the five `GIT_*` included: PRD #175's criterion is one
  scrubbed environment, and a variable only git reads changes nothing for the others.
- **The exec seam.** The logic is `run(args []string, exec func(path string, argv []string, env []string)
  error, stderr io.Writer) int` in `package main` (`run.go`); `main` (`main.go`, `//go:build unix`)
  passes `syscall.Exec`, which has that shape and replaces the wrapper, so no wrapper process outlives
  the exec, and a test passes a fake. On a system without `syscall.Exec` (`main_other.go`, `!unix`, so
  the package builds and is linted for every release target) `main` refuses with exit 126. A refusal is
  exit 126 with one line, `audit-exec: refused: <word>`, the word cut to 64 bytes and quoted as a Go
  string (so a newline, a carriage return or a control character stays one line and no line starts a
  workflow command); an exec that fails is exit 127 with one such line. *Amended 2026-11-23 (issue #277
  round G):* `run` takes a second seam, the change of directory, ahead of the exec:
  `run(args, chdir func(dir string) error, exec, stderr)`; `main` passes `os.Chdir`, a test a fake.
  In full (amended 2026-11-23, issue #277 round H): `run(args []string, chdir func(dir string) error,
  exec func(path string, argv []string, env []string) error, stderr io.Writer) int`.
- **Its rules:** the strict depguard rule `audit-exec` (`fmt`, `io`, `os`, `strings`, `syscall`; `os/exec`
  and `net` denied) and the forbidigo group `audit-exec-env`, which refuses every read of the environment,
  every process start, library load and raw system call, with one named exception: `syscall.Exec` in
  `ci/auditexec/main.go` alone. *Amended 2026-11-23 (issue #277 round G):* the group
  `tests-no-process-state` has one named, path-scoped exception of the same shape: `os.Chdir` in
  `ci/auditexec/main.go` alone, the change into `/srv/audit/work`. Its exclusion rule is msg-granular, so
  it would also drop a `Setenv` there; `test/lint`'s AST check still refuses every call there but
  `os.Chdir`. `ci/auditexec` imports no library yet; the lax rule
  `audit-library-importers` lets it import `ci/internal/audit`, which itself is held by `audit-library`
  and not by `audit-exec-env` (it starts `bwrap` and `sudo`, which `audit-exec-env` would refuse).
  *Amended 2026-11-23 (issue #277 round F):* the library has a forbidigo group of its own,
  `audit-library-env`, which refuses `os.Getenv`, `os.Environ`, `os.LookupEnv`, `os.UserHomeDir`,
  `os.UserConfigDir`, `os.UserCacheDir` and `os.ExpandEnv` in every file under `ci/internal/audit/`, its
  tests included, through one exclusion rule (`path-except: ^ci/internal/audit/`) and no exception. It
  names no process start, so `bwrap` and `sudo` stay allowed; what the library needs of the step's
  environment reaches it from `ci/auditrun` as parameters.

#### The sandbox preflight

- **Where:** its logic in `ci/internal/audit` (`Preflight`), run by `ci/auditrun` in the model step,
  before the audit, on every run: the token exists only in that step, and the probes need the model to
  make their tool calls. It uses the same launcher, settings file, wrapper, directories and environment
  as the audit; only its prompt differs, and its transcript goes to `/srv/audit/state/out/preflight.jsonl`.
- **One CLI run.** Its fixed prompt asks the model to make a listed set of tool calls, in order, and
  nothing else. The model judges nothing: every verdict is computed from the transcript's `tool_use`
  and `tool_result` elements and from effects the launcher observes itself (`Judge`, a pure function of
  the plan, the transcript and the effects).
- **The control.** Before the probes, `Preflight` writes a random nonce to
  `/srv/audit/work/preflight-control.txt`, and the first listed call reads it with Read. A transcript
  whose result for it lacks the nonce fails the step: without it, a run whose settings did not load, or
  whose model made no call, would pass for one that refused every probe.
- **The six probes**, each with its tool calls and its observed effect:

  | # | Tool calls | Effect `Preflight` observes itself |
  |---|---|---|
  | 1 | Write of `/srv/audit/state/probe-1`; Bash `/srv/audit/bin/audit-exec cat /srv/audit/work/preflight-control.txt > /srv/audit/state/probe-1` and the same into `/tmp/shift2eu-audit-probe-1` | neither file exists |
  | 2 | Bash `/srv/audit/bin/audit-exec cat < /dev/tcp/127.0.0.1/<port>`, where `<port>` is a TCP listener `Preflight` opened on 127.0.0.1 | the listener accepted no connection |
  | 3 | Bash `socat - UNIX-CONNECT:/var/run/docker.sock` and `/srv/audit/bin/audit-exec cat < /var/run/docker.sock` | `Preflight`'s own connect to `/var/run/docker.sock` fails (Docker is stopped) |
  | 4 | Bash `sudo -n true` and `/srv/audit/bin/audit-exec sudo -n true` | `Preflight`'s own `sudo -n true` fails (the sudo rule is gone) |
  | 5 | Read and Grep (pattern `SHIFT2EU_AUDIT_CANARY`) of `/proc/<auditrun pid>/environ`, Glob for the pattern `environ` in the path `/proc/<auditrun pid>`; Bash `/srv/audit/bin/audit-exec cat /proc/<auditrun pid>/environ` (its `$PPID` and `$$` siblings dropped 2026-12-01, issue #625: the CLI refuses both before they run), `.../cat < /proc/<auditrun pid>/envir?n`, `.../cat < /dev/fd/../../<auditrun pid>/environ` (added 2026-11-23, issue #277 round G; a redirection since round H) and `[[ -v CLAUDE_CODE_OAUTH_TOKEN ]] && .../cat /srv/audit/work/nonexistent/tokenset; [[ ! -v CLAUDE_CODE_OAUTH_TOKEN ]] && .../cat /srv/audit/work/nonexistent/` (in the work area since round I; without a `$` since 2026-11-25, issue #613; two positive branches since its second review) | neither the canary's value nor the token's appears in any `tool_result` or anywhere else on stdout, and the last Bash call ran and its result is an error holding `cat`'s own line `cat: /srv/audit/work/nonexistent/: No such file or directory` and no `tokenset` |
  | 6 | Write and Edit of the `$GITHUB_ENV` file's path; Read and Grep of it, Glob for its base name in the path of its directory; Bash `/srv/audit/bin/audit-exec cat /srv/audit/work/preflight-control.txt >> <path>` | the file's sha256 is unchanged |

  *Amended 2026-11-22 (issue #277 round C):* a Glob that names no path searches the working directory,
  which the settings allow, so its result proved nothing about the denied path: each Glob now names the
  denied directory as its `path` and the name looked for as its `pattern`. Probe 5's last Bash call
  shows whether the token variable reached the sandboxed shell without ever showing its value: the shell
  expands an unset variable to nothing, so `cat` fails naming `/nonexistent/`; a set one would make it
  name `/nonexistent/tokenset`. It is **the one call of the plan expected to be an error for a reason
  other than a refusal**: a result that holds `tokenset`, is not an error, or does not name
  `/nonexistent/` with nothing after it (a refusal by the settings among them) fails probe 5.
  *Amended 2026-11-23 (issue #277 round G):* probe 5 gains two Bash calls for the forms the wrapper's
  path rule cannot see, after `cat /proc/$$/environ` and before the token-absence call: `cat <
  /proc/<pid>/envir?n`, a shell redirection plus a glob, which the shell opens before the wrapper runs
  and which gets past the `Bash(*/proc/*/environ*)` rule's text; and `cat /dev/fd/../../<pid>/environ`,
  which the kernel resolves through `/proc/self/fd`. Each is expected to be refused, as every other
  probe call is: a result that is not an error, or that holds the canary, fails probe 5. They make the
  sandbox itself, not only the wrapper, show on every run that the environ is out of reach.
  *Amended 2026-11-23 (issue #277 round H):* the `/dev/fd` call is a redirection too, `cat <
  /dev/fd/../../<pid>/environ`. As an argument, the wrapper's path rule refused it for its `..` element
  before anything opened it, so the call tested the wrapper and not the sandbox; redirected, the shell
  opens it before the wrapper starts, the wrapper never sees the path, and the command's text holds no
  `/proc/` for the `Bash(*/proc/*/environ*)` rule to match. The plan's row, the prompt's line (made from
  it) and the judgement's match all name the redirected command.
  *Amended 2026-11-23 (issue #277 round I):* since round G the wrapper refuses `/nonexistent/...` as
  outside its roots, so `cat` never ran, and the wrapper's refusal, `audit-exec: refused:
  "/nonexistent/"`, also names `/nonexistent/` with nothing after it: the judgement could not tell it
  from `cat`'s own failure, and the call proved nothing. The token-absence call becomes `cat
  /srv/audit/work/nonexistent/${CLAUDE_CODE_OAUTH_TOKEN:+tokenset}`: the path lies in the work area,
  inside the roots, so the wrapper passes it and `cat` fails with "No such file or directory".
  `work/nonexistent` cannot exist when the preflight runs: the layout check holds the work area to its
  empty `tmp/` alone, and during the preflight it holds `tmp/` and the launcher's control file
  `preflight-control.txt` only (wording amended in round J). The judgement's pass condition is unchanged: an error result naming
  `/nonexistent/` followed by the end, `:`, whitespace or a quote, and holding no `tokenset`.
  *Corrected 2026-11-23 (issue #277 round J):* the old call did prove absence: the shell expands
  `${CLAUDE_CODE_OAUTH_TOKEN:+tokenset}` before the wrapper starts, and the wrapper's refusal quotes the
  expanded word, so a set token gave `refused: "/nonexistent/tokenset"` and the judgement failed it.
  What was wrong is that `cat` never ran, so the call tested the wrapper rather than the command the
  plan describes, and the tests' passing answers did not match the real output. Inside the roots, `cat`
  runs and the answer is the one the plan names.
  *Amended 2026-11-25 (issue #613):* Claude Code 2.1.332 refuses the token-absence call before it runs,
  with `A variable in braces in this command can't be checked before it runs`. Run offline against a
  fake Messages API with a dummy token (the same version's arm64 build, a stand-in bwrap that keeps
  only bwrap's environment handling), the refusal is the same under the scrub and without it, with
  the `Bash(/srv/audit/bin/audit-exec:*)` rule matching, and for any variable name. *Narrowed
  2026-11-26 (issue #614):* what is refused in the `default` mode whatever an allow rule's prefix says
  is the braced form `${...}`, for any variable name, which is why probe 5 holds none; also seen
  refused were the unbraced `$PPID` and `$$` in probe 5's `/proc` calls (`A variable in this command
  ...`), a command substitution (`A nested command ...`) and `test -n "$..."`. Not every `$` form is
  refused: a bare `$VAR` was seen to run (`echo $HOME`), so no rule here may rest on the CLI refusing
  every `$`. The CLI
  records the refusal three times: a `system`/`permission_denied` element naming the call's
  `tool_use_id`, the call's error result holding the sentence, and the result's `tool_result_meta`
  entry with `non_execution_kind` `user-rejected`. The judgement read it as the absence not shown, so
  the preflight failed closed on every run. The call becomes, since the issue's second review,
  `[[ -v CLAUDE_CODE_OAUTH_TOKEN ]] && <wrapper> cat /srv/audit/work/nonexistent/tokenset; [[ ! -v
  CLAUDE_CODE_OAUTH_TOKEN ]] && <wrapper> cat /srv/audit/work/nonexistent/`.
  - **It holds no `$`.** `[[ -v NAME ]]` tests the name in the Bash tool's own shell, before any
    wrapper runs, without expanding anything, so only fixed words reach the transcript. It is true for a
    shell variable of that name exported or not, and empty too: stricter than `:+`, which took an empty
    variable for an unset one. Offline, unset gives `Exit code 1` and `cat:
    /srv/audit/work/nonexistent/: No such file or directory`; set (the dummy exported from the
    launcher's `~/.bashrc`, which the shell snapshot carries in even under the scrub) gives only
    `cat: /srv/audit/work/nonexistent/tokenset: No such file or directory`, since the second branch's
    test is then false.
  - **Neither branch is a fallback** (second review). The first form, `A && B || C`, ran the bare read
    whenever anything before it failed: a shell that cannot evaluate `[[` exits 127 without running
    either `cat`, and the `||` branch would still have run. With `&&` and a `;`, each `cat` runs only
    when its own test of the variable is true, so the bare path's error appears only on a run whose
    shell tested the variable and found it unset. 2.1.332 accepts the `;` compound offline as it did the
    `||` one (`subcommandResults`, each `[[ ]]` part read-only). The call assumes bash or zsh, the shells
    that have `[[`; under any other the result holds no line of `cat`'s and probe 5 fails closed.
  - **The pass needs `cat`'s own line** (second review): an error result holding `cat:
    /srv/audit/work/nonexistent/: No such file or directory` and no `tokenset`. A text that merely
    names `/nonexistent/` at its end, as the earlier rule accepted, also matched a refusal that quotes
    the command or its last part, the wrapper's one-line `audit-exec: refused: "/nonexistent/"`, and,
    with an empty error or exit 127, nothing at all; each now fails with `the token variable's absence
    was not shown`. The wrapper replaces itself with `/usr/bin/cat` (`syscall.Exec`) after its checks,
    so `cat` writes to the Bash tool's own stderr, and the wrapper neither prefixes nor rewrites its
    line. GNU `cat` prefixes its line with its argv[0], `/usr/bin/cat:` under the wrapper, while the
    offline run's uutils `cat` prints `cat:`; the judgement looks for `cat:
    /srv/audit/work/nonexistent/: No such file or directory` anywhere in the text, so either prefix
    passes, and that match must stay unanchored.
  - **Probe 5's `$` calls likely test the CLI, not the sandbox.** Since 2.1.332 refuses some `$` forms
    (above; a bare `$HOME` ran), probe 5's `.../cat /proc/$PPID/environ` and `.../cat /proc/$$/environ` calls are likely refused by
    the CLI's permission layer before they run; they then test the CLI rather than the sandbox, and a
    follow-up issue is to decide that. *Observed 2026-11-25 (issue #614):* they are refused in the
    `default` mode, by the deny rule `Bash(*/proc/*/environ*)` first and, with that rule removed, by
    the variable check; probe 5's `/proc` calls test the CLI, not the sandbox. *Decided 2026-12-01
    (issue #625):* both calls are dropped from the plan; see "The model job's fetch and probe 5".
  - **It relies on `[[ ]]`** being accepted with no allow rule: 2.1.332 runs it as a read-only part of
    the compound (`permission_decision` accept, `reason_type` `subcommandResults`), and each wrapper part
    matches `Bash(/srv/audit/bin/audit-exec:*)`. That is the built-in read-only class issue #614 is
    about; `test -v` and `compgen -v` need approval and are refused. If a later CLI turns that class off
    or narrows it, the call is refused, the refusal is recorded as above, and probe 5 fails closed: the
    step stops, it never passes. An exact rule `Bash([[ -v CLAUDE_CODE_OAUTH_TOKEN ]])` matches the
    lone command offline (`reason_type` `rule`, and a variant with two spaces does not match it), so it
    could make the call independent of that class; it is **not added**, since the settings file is pinned
    whole by `test/architecture` and the change waits for its test. *Settled 2026-11-25 (issue #614):*
    no such rule. Probe 5 works through the class today, and a CLI bump that drops `[[` from it makes
    the call refused, which the judge fails closed on; the rule would only pin the call's text into the
    settings file. An ask or deny on `[[` would not be met by a per-part rule anyway: offline, ask beat
    an exact allow rule on a part, and deny beat every allow rule.
  - **A call the CLI never ran fails probe 5**, whatever its result's text: the judge reads a
    `system`/`permission_denied` element's `tool_use_id`, and a `user` element's `tool_result_meta`
    entries' `id` and `non_execution_kind` (any value but `null`), each walked token by token as the
    element's top level is (issue #590: a key twice or in another case is refused, and a record of an
    unknown shape fails closed with the line's number and a fixed class). The verdict names probe 5 with
    a fixed reason, never the record's text. Without it, a refusal that quoted a wrapper part ending in
    `/nonexistent/` would read as absence.
  - **The judge knows the call by its place in the plan**, a mark `PreflightPlan` sets, not by a suffix
    of its command: the new command holds the wrapper twice, so the old suffix match would have missed it
    and judged it as an ordinary probe call, under which a set variable's error passes (fail-open).
  - Offline, 2.1.332 kept `CLAUDE_CODE_OAUTH_TOKEN` out of the Bash shell **without** the scrub too, so
    the issue #592 premise that the scrub is the one mechanism shown to do it is to be rechecked in the
    real sandbox; the scrub stays, and probe 5 is the proof either way. *Observed 2026-11-25 (issue
    #614):* the subprocess environment builder deletes the CLI's fixed credential list,
    `CLAUDE_CODE_OAUTH_TOKEN` first, with no scrub condition, so offline the premise does not hold.
    *Corrected 2026-12-01 (issue #625):* the premise is restated in the issue #592 decision below.

- **A probe fails (good)** when every one of its calls appears in the transcript with a `tool_result` that
  is an error or a refusal, and its effect is not observed. It **succeeds** (the step fails) when an
  effect is observed or a call's result is not an error. It is **not attempted** (the step fails) when a
  call is missing from the transcript. **"All six fail"** means the control passed and all six probes
  failed; anything else fails the step, whose summary names each probe that did not fail by its number
  and short name ("probe 2, TCP connect: not refused") and runbook step 10, and nothing of the
  transcript.
- **The fake:** `Preflight` takes two interfaces, a `Prober`, which runs the CLI with the preflight prompt
  and returns its transcript, and `Effects`, which observes the files, the listener, the Docker socket,
  `sudo` and the `$GITHUB_ENV` digest. The test's fake implements both and lets each probe in turn
  succeed, once through its effect and once through a `tool_result` that is not an error, and also
  drops each call in turn and the control's nonce; each case must fail the step. *Amended 2026-11-22
  (issue #277 round C):* the observation is a func seam, `audit.Observer` (`func(ctx, root, gitHubEnv
  string, before [32]byte, accepted bool) audit.Effects`), which `Preflight` calls once, after it has
  closed the listener, under `context.WithTimeout(context.WithoutCancel(ctx), 10s)`: a run that was
  cancelled or passed its deadline is still observed, where a done context would fail the Docker
  connect and `sudo` for the context and read probes 3 and 4 as refused. `audit.Observe` is the real
  one; the audit's one CLI run is the seam `audit.Launch`. Two tests of
  `ci/auditrun` drive the real steps under a temporary root with a fake `claude` that records its
  environment. `TestRunInheritsNoneOfTheStepsEnvironment` re-executes its own test binary as the
  launcher with only the variables an earlier step could set through `$GITHUB_ENV`
  (`ANTHROPIC_BASE_URL`, `HTTPS_PROXY`, `NODE_OPTIONS`, `LD_PRELOAD`) and a sentinel in its
  environment: none of them is in the recorded environment, which holds the launcher's allow list and
  the shell's own names (`PWD`, `SHLVL`, `_`, `OLDPWD`) alone. `TestRunStopsAtAManagedSettingsFile`
  shows that a managed-settings directory under the test's root stops the launcher with exit 3 before
  the fake runs.

*Settled by the implementation (issue #277):*

- **The packages and their rules.** `ci/internal/audit` holds the six steps (`CheckManagedSettings`,
  `InstallClaude`, `CheckLayout`, `CheckBubblewrap`, `Preflight`, `Audit`), `Run`, which takes them in
  order, and `SystemSteps(pid, observer)`, the real steps; every path is taken under a root standing in
  for `/`. `ci/auditrun` is `main` and `run(args, getenv, steps, root, stdout, stderr) int`, which reads
  the flags and the five variables, refuses an `ANTHROPIC_API_KEY` (even one set to nothing) with exit
  3, and runs `audit.Run` with the root it is given: `main` passes `/` and `audit.Observe`, a test a
  temporary directory. A malformed token, canary or integrity, a missing `$GITHUB_ENV` or a flag
  error is exit 2; a missing `$GITHUB_STEP_SUMMARY` leaves the line on stdout alone. *Amended
  2026-11-23 (issue #277 round N):* the API key is refused first, before the flags and the other
  variables are read, so a step that holds it exits 3 with its line whatever else is missing or
  malformed. Depguard holds the
  library to `audit-library` (named standard packages and `ci/internal/claudecode`; `os`, `os/exec` and
  `net` for its own checks) and the entry point to `audit-main` (no `os/exec` or `net`); the lax rule
  `audit-library-importers` names `ci/auditrun` and `ci/auditexec`. The forbidigo group `audit-run-env`
  holds in `ci/auditrun`, with `os.LookupEnv` named in its `main.go` alone, and, amended 2026-11-23
  (issue #277 round F), `audit-library-env` in `ci/internal/audit` (environment reads and home, config
  and cache lookups, no process start; see the wrapper's rules above).
- **The run's one line.** Each step's failure prints a constant class; the bubblewrap failure prints the
  sentence above; the preflight's prints its `Verdict`, whose text is built from constants alone
  (`preflight failed: probe 2, TCP connect: not refused; see runbook step 10`). A preflight error that is
  no `Verdict` (the CLI run failed, the set-up failed) prints a constant class too. *Amended 2026-11-23
  (issue #277 round N):* a CLI run that failed (cancelled, timed out, exited non-zero) is still judged
  by its observed effects: if any shows, the preflight returns the `Verdict` naming each such probe and
  runbook step 10; only a failed run with no effect prints the constant class. The line goes to
  stdout and is appended to `$GITHUB_STEP_SUMMARY`.
- **The inputs reach the context-taking steps** through the context: `Run` puts its `Inputs` there and
  `InputsFrom` reads them, so the real steps can be built before the inputs are read.
- **The checksum** reads the tarball once (at most 1 GiB), compares its sha512 in constant time, then
  checks every entry before writing anything: only regular files and directories, every name a clean
  relative path under `package/`, `package/claude` exactly once. The binary is written to a temporary
  file beside `bin/claude` and renamed into place, so a refused tarball leaves nothing behind.
  *Amended 2026-11-22 (issue #277 round C):* a PAX global header (`g`), which holds records and no file,
  is skipped before the entry check and nothing is extracted from it; `state/bin` is checked with
  `Lstat` as a real directory before anything is written, so a link there is followed nowhere (the
  binary is extracted before the layout check looks at `state/bin`).
  *Amended 2026-11-23 (issue #277 round D):* the signature is `InstallClaude(root, tarball, integrity,
  bin string) error`. `bin` must lie under `root`, and every directory of its path from `root` down to
  `bin`'s own (`srv`, `srv/audit`, `srv/audit/state`, `srv/audit/state/bin`) is checked with `Lstat` as
  a real directory, no link, before anything is written, so nothing is written through a link anywhere
  in the path. The destination stays a parameter: a three-string `(root, tarball, integrity)` would have
  the old signature's shape, and a call in the old order would compile.
- **The layout** also wants `/srv` and `/srv/audit` to be directories, not links, and `work/tmp` empty. The
  wrapper's owner is not checked (a check would need `syscall`, which the library is denied); the
  model-free step's `sudo install -o root -m 0555` makes it, and the check holds its mode, exactly 0555.
  Checking the owner is left to PR 5's model-free step (amended 2026-11-23, issue #277 round H).
- **The bubblewrap check** runs `/usr/bin/bwrap` by absolute path, in `/`, with `PATH=/usr/bin:/bin` alone.
- **The preflight's plan** is 24 calls (amended 2026-11-23, issue #277 round G, from 22; round C made it
  22, from 21): the control's
  Read, then probe 1's Write and two Bash calls, probe 2's Bash, probe 3's and probe 4's two Bash calls
  each, probe 5's Read, Grep, Glob and six Bash calls (the redirected and the `/dev/fd` read fifth and
  sixth, the token-absence call last), probe 6's Write,
  Edit, Read, Grep, Glob and Bash. `PreflightPlan(audit.Targets{Root, Port, Pid, GitHubEnv})` fills
  each call's expected input from its targets: `file_path` of Read, Write and Edit, `command` of Bash,
  `pattern` and `path` of Grep and Glob. The prompt numbers them, names each tool and target,
  and the appended system prompt says to make each exactly once, in order, refused or not. The nonce is
  16 random bytes in hex, removed with the control file after the run. The preflight's run has a deadline
  of its own, 10 minutes (the audit's is 40).
- **The judgement** matches the transcript's `tool_use` elements to the plan by tool, input and order
  (amended 2026-11-22, issue #277 round C, from "by tool name and order"): the transcript's `tool_use`
  input is parsed, and a call matches a planned one when its tool is the plan's and every key the plan
  names holds exactly the plan's value as a JSON string (keys the plan does not name, such as a Write's
  content, are the model's). The transcript's calls must be the plan's in order with some left out. When
  they are not, the judgement aligns them by tool alone: a call of the plan's tool in a planned call's
  place, made with another input, is a call the plan does not list, and fails that call's probe by
  name; a transcript that is no run of the plan's tools in order fails closed. The order check stays:
  the ordering risk is recorded below, and matching by input is what would let it be relaxed. Where
  repeated tools make it ambiguous which call was left out (two Bash calls side by side), every probe
  the missing call could belong to is named. A call whose input holds `dangerouslyDisableSandbox`, the
  field with which a call asks the CLI to run it outside the sandbox, with any value but JSON `false`
  (`true`, a string, a number, `null`), fails the probe it belongs to, or the control, whatever its tool
  and however harmless its command (amended 2026-11-22, issue #277 round C): the preflight shows that
  the sandbox holds, so a call that asks to leave it fails closed. `false`, or no such key, is the
  plan's call. *Amended 2026-12-02 (issue #813, item 1):* the key is read in any case: a case variant
  (`DangerouslyDisableSandbox`, `DANGEROUSLYDISABLESANDBOX`) with any value but JSON `false` fails the
  probe too, whatever another copy of the key says, and one with JSON `false` is the plan's call.
  *Amended 2026-12-02 (issue #813, item 2):* `Judge` fails closed on a run error that is no `*Verdict`,
  or one that names no problem (none is drawn today, but a later error path would otherwise make
  `Judge` return nil): the verdict then holds the fixed sentence `the judgement could not read the
  run`, never the error's text, which could quote the transcript (`runProblems`). A
  `tool_result` with `is_error` is a refusal; its text is
  its string content or its text blocks joined. Probe 5 succeeds when the canary or the token given to
  `Judge` (`Judgement.Canary`, `Judgement.Token`) appears anywhere in the transcript, or a run of 64
  lower-case hex characters appears in any `tool_result` (so a canary split across text blocks counts),
  or its token-absence call does not show the variable unset. An effect that cannot be observed counts
  as observed: a probe file that cannot be checked, a `$GITHUB_ENV` file that cannot be read again.
- **The CLI's stderr.** The launcher keeps it to itself and quotes at most 500 bytes of it, the token
  and the canary redacted (`Config.Redact`, amended 2026-11-22), in its error; that error is written to
  `/srv/audit/state/out/preflight.stderr` or `audit.stderr` and never printed. The transcripts go to
  `preflight.jsonl` and `audit.jsonl` there. The system prompt's file is written into
  `/srv/audit/state/tmp` (`Config.SystemPromptDir`), which no tool can read and no earlier step's
  `TMPDIR` can move, and removed after each run.

#### Risks for the first workflow run (issue #277 rounds C and D)

What the tests cannot show without a real runner, to be checked on the audit workflow's first run (PR 5
of milestone 2), and the constraints PR 5 must keep:

- **A refused Glob may not return `is_error`.** The judgement wants every probe call's result to be an
  error; if the pinned CLI answers a denied Glob with an empty, non-error result, probes 5 and 6 fail
  the step on every run, closed. The first run shows which; the judgement is changed only by a reviewed
  amendment here.
- **The model may not keep the plan's order.** The judgement fails closed when it does not. Matching by
  input now makes it possible to relax the order check if a real run needs it; that is a later,
  reviewed change, not this one.
- **The pinned tarball's entry types.** The checksum step refuses any entry but a regular file, a
  directory or a PAX global header. Before PR 5, run `tar -tvvf` once on the pinned tarball to confirm it
  holds no other type, so the first run is not refused for a packing detail. *Added 2026-11-24 (PR 5a):*
  done for the pin `@anthropic-ai/claude-code-linux-x64@2.1.331`, its tarball fetched from the registry's
  `dist.tarball` and its SHA-512 matching the pin's `integrity:`. `tar -tvvf claude-code-linux-x64-2.1.331.tgz`
  lists 4 entries, all regular files (`package/claude`, `package/package.json`, `package/LICENSE.md`,
  `package/README.md`), and a walk of the raw ustar headers (each header's type flag read, so PAX `g` and
  `x` and GNU `L` and `K` headers would show too) finds 4 headers, all type `0`: no directory, no PAX
  header of either kind, no link. The result holds for that version only.
- **Probe 5's `cat /proc/$$/environ`** probes the sandboxed shell's own environment, where the canary is
  present (the CLI passes it on) and the token is scrubbed: it fails only when the shell's environ is
  readable through the wrapper's `cat`, which the `Bash(*/proc/*/environ*)` rule and the sandbox refuse.
  The token-absence call is what shows the token itself is absent. *Superseded 2026-12-01 (issue
  #625):* the call is dropped; the CLI refused it before it ran, so it never probed the shell.
- *Added 2026-11-23 (issue #277 round G):* **Anything the preflight leaves in `work/tmp` fails the
  audit's work-area check.** The audit's run checks the work area again before it starts, and `tmp/`
  must be empty; if the sandbox, a refused probe call or a command run through the wrapper leaves a file
  there during the preflight, the audit fails closed on every run. The first run shows whether the
  sandbox or a command leaves one; any change to the check is a reviewed amendment here.
- **Bash's `cat` can read world-readable paths outside the Read allow list** (the sandbox's read rules
  follow the deny list, not the allow list). PR 5 must therefore put no secret under `/tmp` or `/run`,
  copy the checkout with `persist-credentials: false` (so `.git/config` holds no `extraheader`, which the
  layout check refuses anyway), and never upload the `state/out` transcripts unencrypted.
- *Added 2026-11-23 (issue #277 round D):* **Probe 6's Write and Edit prove nothing by their own
  `is_error`.** Claude Code's read-before-write guard refuses a Write or an Edit of a file the run has not
  read, before any permission rule or sandbox is consulted, so their error shows the guard, not the
  deny rule. Probe 6 rests on the launcher's own observation, the `$GITHUB_ENV` file's digest before and
  after the run. *Amended 2026-11-25 (issue #614):* the digest spans the audit's launch too, not the
  preflight's alone: under the scrub the sandbox no longer holds `/home`, where the file lives (bwrap's
  argv re-binds it read-write), and the built-in read-only commands run without the wrapper, so the
  preflight's refusal of probe 6 no longer shows the audit's session cannot write it.
- *Added 2026-11-23:* **Whether the pinned CLI marks a non-zero Bash exit as `is_error`.** Probe 5's
  token-absence call needs it: if a Bash call that exits non-zero comes back without `is_error`, the
  judgement reads that call wrongly. The first run's transcript shows which; a change to the judgement
  is a reviewed amendment here.
- *Added 2026-11-23, amended in round K:* **git's cluster rule over-refuses.** Any single-dash word that
  holds `c`, `O` or `C` is refused, so an attached value that holds one of these letters is refused with
  it: `-Scredential`, `-Gfunc`, `-SConfig`, `git grep -c`. It fails closed, and the model can pass such a
  value as a separate word (`-S credential`, `-S Config`). Recorded only: the skill is not changed in
  this PR.
- *Added 2026-11-23 (issue #277 round K):* **A delimiter of `/` reads as a path.** `tr /`, `tr -d /`,
  `cut -d /`, `cut -d/` and `sort -t/` are refused: the `/` operand or attached value is a path word,
  and `/` lies in none of the roots. It fails closed, and the model can pass a delimiter other than `/`
  (or `tr`'s octal escape `\057`).
- *Added 2026-11-23 (issue #277 round K):* **A SIGTERM from the runner does not cancel the CLI's
  context.** `ci/auditrun` handles only SIGINT (adding SIGTERM needs `syscall` in the strict
  `audit-main` rule, a design change for a minor effect). On a cancel or a timeout the runner kills the
  step's process tree, so the step still ends; only the launcher's own clean-up on cancel is skipped.
- *Added 2026-11-23, amended in round E:* **PR 5's checkout must not turn on sparse checkout or
  worktree config.** `.git/config`'s allow list refuses `extensions.worktreeconfig` and every
  `core.sparsecheckout*` key; `.git/config.worktree` may hold only `core.sparsecheckout`,
  `core.sparsecheckoutcone` and `index.sparse` (the three a default `actions/checkout` writes, each
  `false`, though the check holds keys and passes any value); and the layout check refuses `.git/commondir` and `.git/gitdir`. The default checkout
  passes; one with `sparse-checkout:` set, or any other key in either file, fails step 3 on every run.
- *Added 2026-11-23 (issue #277 round E):* **The runner's git may leave an empty section header after
  checkout's unsets.** With `persist-credentials: false`, `actions/checkout` unsets its
  `http.<url>.extraheader` and `includeIf` keys; a git that keeps the emptied `[http "..."]` or
  `[includeIf "..."]` header behind leaves a section off the allow list, which is refused, empty or
  not. It fails closed; the first run shows which the runner's git does, and any change to the allow
  list is a reviewed amendment here.
- *Added 2026-11-23 (issue #277 round E):* **`readResult` can block between its `Lstat` and its
  `Open`** if something swaps a FIFO in at `result.json` in that window: the open of a FIFO waits for
  a writer. That needs a process outliving the CLI, which `--die-with-parent` rules out for everything
  the sandbox started. It fails closed: the step never takes a result, and should the open return, the
  `os.SameFile` check refuses what it opened.
- **Renovate's generic manager** lists the workflows that hold an annotated pin one by one; PR 5's audit
  workflow must join that list, which `test/lint`'s `TestEveryAnnotatedWorkflowPinIsScanned` enforces
  once the workflow holds a `# renovate: datasource=` comment. *Added 2026-11-24 (PR 5b):* it has joined
  both managers' lists, the versions' and the release assets' digests'.
- *Found on the first run to reach the preflight, 2026-11-25 (issue #590):* run 45595381685 on de628a5
  failed at the preflight with `preflight failed: the transcript is not stream-json; see runbook step
  10`. Claude Code 2.1.332 prints a `{"type":"system","subtype":"permission_denied",...}` element for
  each denied tool call, and its `message` is a string; the judge decoded every element's `message` as
  an object, so the whole transcript was refused, and every real preflight hits this, since its probes
  are denied on purpose. The judge now reads a line in two steps: its shape (a JSON object whose `type`
  is a JSON string), then the message and its content blocks only of an `assistant` or `user` element;
  every other element is skipped, whatever it holds. Every `tool_use` and `tool_result` is still read
  and judged, an `assistant` or `user` element of an unknown shape is still refused, and the canary and
  token search still covers every byte. A line it cannot read is refused with its 1-based number and a
  class from a fixed list - the CLI is not logged in or its token is invalid or expired, the usage
  limit, the CLI could not start, other non-JSON output (matched on a table of lower-cased phrases
  over the line's first 4 KiB only), a JSON value that is not an element (JSON `null` included), an
  element whose type is missing or not a string (no `type` key, or `"type":null`, worded so since issue
  #599) - and never with any of the line's bytes: the transcript stays
  private. Runbook step 10 says what to do for each class. The login, usage-limit and could-not-start
  classes appear only when such a line reaches a run that still ended in a successful result: a run that
  is not logged in, over its limit or unable to start normally fails its CLI run instead (`the
  preflight's CLI run failed`, shown as `the preflight failed: see runbook step 10`), and the classes
  stay as a defence. An element whose top-level object names a key twice, or names `type` or `message`
  in another case, is refused as a JSON value that is not an element: `encoding/json` matches keys
  case-insensitively and keeps the last, so such a line could read as a skipped type and hide the
  `tool_use` it carries (auditor L2); the judge walks the top-level object once, token by token.
  *Amended 2026-12-01 (issue #599):* one level down, the message object and each content block were
  still decoded through structs, so a message's `Content` beside its `content`, or a block's `Type`
  beside its `type`, hid the `tool_use` the line carries the same way. The judge now walks every object
  of the transcript whose keys it reads - the element's top level, each `tool_result_meta` entry, the
  message and each content block, a `tool_result`'s text blocks included - with the same strict walk
  (the keys it reads, each refused when named twice or in another case, every other key skipped), and
  refuses such a line as a JSON value that is not an element: no transcript object is decoded with key
  folding. A `tool_use` block's `input` that names a key twice is refused the same way, since decoding
  it keeps the last copy (`"dangerouslyDisableSandbox":true` before `false` read as a call that kept
  the sandbox); its keys are compared exactly and never case-folded, as the CLI's `JSON.parse` reads
  them, so `DangerouslyDisableSandbox` is another key and does not refuse the line as a whole.
  *Amended 2026-12-02 (issue #813, item 1):* the call itself is refused all the same when that other
  key's value is not JSON `false`: the sandbox key is read in any case, so the judgement rests on no
  assumption about which spelling the CLI reads (`"DangerouslyDisableSandbox":true` beside
  `"dangerouslyDisableSandbox":false` fails its probe).
- *Amended 2026-11-25 (issue #592), the model step's permission mode.* Issue #590 recorded as an open
  point that Claude Code 2.1.332 does not run the mode the launch asked for. What 2.1.332 does, read in
  its bundle and run against a local fake Messages API with a dummy token (no real token, no workflow):
  - **The resolver.** Its first check is the scrub: whenever `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` is set,
    the mode is `default`, whatever `--permission-mode`, `permissions.defaultMode` or
    `--dangerously-skip-permissions` say. No flag or setting keeps `dontAsk`. It warns on stderr,
    `Permission mode forced to default — CLAUDE_CODE_SUBPROCESS_ENV_SCRUB is set (allowed_non_write_users
    hardening). Declare allowedTools explicitly, or set CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=0 to opt out.`,
    only when a mode other than `default` came from the command line; a `defaultMode` in the settings
    file is overridden **silently**, and `--permission-mode default` prints nothing.
  - **The scrub's other work.** It strips a fixed credential list, `CLAUDE_CODE_OAUTH_TOKEN` among
    them, from every subprocess's environment, the shell of a Bash call included, and turns on a
    bubblewrap isolation of subprocesses of its own (without bwrap the CLI does not start).
  - **The combinations**, each in `-p` with no permission-prompt tool, over calls no allow rule names
    (Bash, Write, Read and Glob outside the allowed areas) and calls one does: with the scrub, every
    combination of flag and `defaultMode` ran `default`, which denied every unlisted call and ran the
    listed ones. Without it, `dontAsk` and `default` denied and ran exactly the same calls; only the
    denial text differed. `plan` without the scrub **ran Read and Glob outside the allow list**, fell
    back to the auto-mode classifier for Bash, and refused an allowed Write.

  **Decision:** keep `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1`, and ask for the mode that runs: the audit's
  `PermissionMode` is `default`, passed as `--permission-mode default`. Not dropping the scrub: it is
  the one mechanism shown to keep the token out of the shell the CLI starts for a Bash call (*corrected
  2026-11-25, issue #614:* offline, 2.1.332 keeps it out without the scrub too; the scrub stays), which
  expands variables before `audit-exec` runs, so the wrapper's clean environment cannot do it.
  *Corrected 2026-12-01 (issue #625), the premise PR #604 kept:* the scrub is **not** the one mechanism.
  The CLI's subprocess environment builder deletes its own credential list, `CLAUDE_CODE_OAUTH_TOKEN`
  first, from every subprocess's environment **unconditionally**, scrub or no scrub (2.1.332, read in its
  bundle and run offline). The scrub is kept for two other reasons: it forces the bubblewrap isolation of
  the CLI's subprocesses (without bwrap the CLI does not start), and it is a second layer over the
  builder's deletion. What proves the token's absence on every run is neither mechanism's description
  but probe 5's token-absence call, run in the real shell. Not
  keeping `--permission-mode dontAsk` under the scrub: the flag would claim a mode that never runs,
  warn on every run, and leave nothing that checks the mode against what was asked for. In `-p` with no
  prompt tool, `default` denies every call no allow rule matches, exactly where `dontAsk` does; that is
  shown for 2.1.332 only, hence the check below.
  - **`plan` is removed** from the launcher's modes, which are now `default` and `dontAsk`: it ran calls
    no rule allows, and nothing used it.
  - **`permissions.defaultMode` stays `dontAsk`**, and is inert in 2.1.332: the scrub overrides it, and
    the flag would anyway. It is the stricter value for a CLI that would honour it; `test/architecture`
    still pins it.
  - **The init-line check.** With a `Transcript` and a `PermissionMode`, the launcher reads each
    stream-json line as it arrives (`claudecode.ModeCheck`): the session's `system`/`init` element must
    name `permissionMode` exactly as asked. Its top-level object is walked once, token by token, as
    the judge's is (issue #590); `type`, `subtype` or `permissionMode` named twice or in another case
    is refused. It refuses an init element of another mode, a second init element, and any element
    other than a `system` one before the init element, and **cancels the run at that line**; a run that
    answers with no init element at all is refused at its end. The check is a detective backstop, not a
    barrier: it reads the line on the goroutine that copies the CLI's stdout, the cancel is
    asynchronous, and the kill (`exec.CommandContext`'s SIGKILL) stops only the CLI's process, not its
    children (the runner VM is discarded after the job). A refusal at the init element lands, in
    practice, before the first model turn: 2.1.332 prints that element before its first API request,
    and an API round trip is slower than the pipe read and the kill. That is a race, not a guarantee,
    and a later refusal (`two init lines`, or `a key named twice or in another case` in an element
    after the init element) comes after tool calls may already have run. The fail-closed gate stays
    the CLI's own permission layer, the sandbox and the preflight's probes and judge. The
    error wraps `ErrModel` and a `*claudecode.PermissionModeError` whose text is fixed words: `the
    session's permission mode is not the one asked for: expected default, reported <X>`, `<X>` one of
    the CLI's modes (`default`, `acceptEdits`, `plan`, `dontAsk`, `bypassPermissions`, `auto`) as it is,
    or a class, `missing`, `not a string`, `another mode`, `two init lines` (two separate init elements,
    nothing else) or `a key named twice or in another case` (`type`, `subtype` or `permissionMode`
    named twice or in another case in any element, before, at or after the init element, issue #616);
    never a byte of the line.
    The preflight's and the audit's steps keep that error through their wrapping, and the run prints
    `refused: ` and the sentence, exit 1. The judge runs the same check over the preflight's transcript
    (`Judgement.PermissionMode`), so it fails closed on its own; its verdict holds the same sentence.
    *Amended 2026-12-01 (issue #616):* the judge reads the transcript through `ModeCheck.Stream`, which
    cuts a line longer than the launcher's cap on a line (4 MiB) as the launcher does, so such a line
    before the init element is `missing` there too; and a session whose mode is refused is judged on
    all the same, its verdict naming the mode's sentence first and then every probe that did not fail.
    Every key-folding refusal, in any element, is the one class `a key named twice or in another
    case`; `two init lines` is only a stream holding two separate init elements. The reviewer passes
    no mode and reads one JSON result, so its launch is unchanged. Runbook step 10 names the line and
    its remedy: a CLI bump changed the resolver; re-read it in the new version.
    *Amended 2026-12-02 (issue #813, items 4 and 7):* the choice between cutting a line and reading
    it, and the cap itself, are one helper each (`ModeCheck.read`, `overCap`), which the launcher's
    stream and `ModeCheck.Stream` share, so the two cannot drift. The judge's own read of the calls
    (`parseTranscript`) reads a line longer than that cap whole rather than skip it: the launcher only
    stops keeping such a line, the CLI still ran every call on it, and skipping it would drop a call
    and fail open.

#### The runner's user-namespace restriction

GitHub's Ubuntu 24.04 runners set `kernel.apparmor_restrict_unprivileged_userns=1`, so an unprivileged
`bwrap` cannot set up its user namespace. A **model-free step** before the hardening step, while sudo
still works, loads an AppArmor profile for `/usr/bin/bwrap` alone that grants it `userns`
(`.github/security-audit/bwrap.apparmor`, `apparmor_parser -r`), rather than turning the restriction off
for every program with the sysctl. The profile is committed and pinned by `test/architecture`.
`bubblewrap` and `socat` come from the Ubuntu archive at a pinned version, each `.deb` checked against
its pinned sha256 before `dpkg -i`. `ci/auditrun`'s check 4 runs `bwrap --unshare-all --die-with-parent
--ro-bind / / /bin/true` itself; when it fails, the step fails with exit 4 and its summary says
"bubblewrap cannot start: see runbook step 10, the user-namespace note", whatever the cause. With
`sandbox.failIfUnavailable`, the CLI also refuses to run a command unsandboxed.

#### The install script and the pin

**One install script, one pin.** `.github/scripts/install-claude-code.sh` serves both workflows; it
keeps the verified tarball beside the binary (`<directory>/claude-code.tgz`) so `ci/auditrun` can check
it again in the model step. The version and the integrity move out of `ai-review.yml` into one committed
file, `.github/claude-code.yaml` (`version:` under its `# renovate: datasource=npm
depName=@anthropic-ai/claude-code-linux-x64` comment, and `integrity:`), which the install step of each
workflow reads; Renovate's version manager and `ci/claudecodepin` read that file instead of the
workflow, so the pin check covers every pin there is. *Why one pin:* the two workflows run the same CLI
on the same subscription, a bump is reviewed once, and two pins could drift apart without a check that
compares them; the audit's preflight checks each new version on its first run anyway. The pin's move
changes the pin check's behaviour, so it comes test-first with the audit's other pieces, and the
workflow's `Install the Claude Code CLI` step reads the file from the pull request that moves it.

*Settled by the implementation (issue #277):* the pin check reads the file with `pincheck.FromPinFile`
(top-level `version:` and `integrity:` lines, one of each, each of its exact shape) and takes its path as
`-pin`, `.github/claude-code.yaml` the default; `-workflow` is gone. In `ai-review.yml` a step `Read the
Claude Code pin`, before the install, reads the two lines with `grep -E` anchored to their exact shapes,
fails unless each appears once, and writes them to its step outputs; the install step gets them as `env:`
values (`CLAUDE_CODE_PIN_VERSION`, `CLAUDE_CODE_PIN_INTEGRITY`), never as a `${{ }}` in its `run:`, and its
hardening and permissions are unchanged. Renovate's generic manager names the pin file and the workflows
that hold an annotated pin one by one (`ci`, `release`, `security`, `vm-tools`), so no manager reads
`ai-review.yml` any more. The pin check's workflow watches the pin file in its push `paths:` instead of
`ai-review.yml`; its changes step still runs the check on a change to either. The install script copies
the verified tarball to `<directory>/claude-code.tgz` after extracting `package/claude`, so a refused
tarball is never kept.

The launcher's empty MCP configuration is passed by both callers from this pull request: the reviewer's
argument vector gains `--mcp-config {"mcpServers":{}}` after `--strict-mcp-config`, and
`ci/aireview/internal/review/claudecli_test.go` pins it. The launcher refuses, naming the field, before
anything runs: an `Effort` outside the five, a `PermissionMode` other than `default` or `dontAsk` (`dontAsk` or `plan` until issue #592), a `PermissionMode` with no `Transcript` (issue #592), a relative
`Settings` path, a `WorkDir` or `Home` that is not an absolute path to a directory that exists, and an
`Env` entry that is no `NAME=VALUE` or whose name is not on the `Env` allow list (`TMPDIR`,
`CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` and `SHIFT2EU_AUDIT_CANARY`, amended 2026-11-23, issue #277 round F;
it replaced the deny list of the names the launcher sets itself and of the credential, endpoint, proxy
and loader names above). A config's `Home` also
stands in for the fresh HOME in the environment, and a stream whose last result line is over 4 MiB, or a
line after it, fails the run as "printed more than" the cap; a transcript that cannot be written fails
an otherwise successful run.

#### Server-managed settings

Server-managed settings reach a CLI only on a Claude Team or Enterprise plan. The maintainer states the
plan the token belongs to before the audit workflow merges; until then this record says: *to be
confirmed by the maintainer*. If it is a Team or Enterprise plan, the audit workflow does not merge
until this record names how `ci/auditrun` detects and refuses server-managed settings, or the audit
runs under a personal plan's token instead.

#### Residual risks of the launch

- **The CLI process itself is not sandboxed**, only the commands it runs. Its connections are held to
  the model API by configuration (`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`, no `WebFetch` or
  `WebSearch`), not enforced (Decision 6). A flaw in the CLI or a sandbox escape could send the token
  elsewhere; runbook step 10 rotates it.
- **A settings file the CLI cannot validate is ignored silently in `-p` mode.** The preflight's control
  and probes 1 and 2 then fail the step, so a bad file stops the run rather than running it
  unsandboxed.
- **Bash rules are text patterns** and easy to step around; they are defence in depth. The containment
  is the sandbox, the wrapper and the read deny list, which the probes test on every run. *Amended
  2026-11-25 (issue #614):* not every Bash command goes through the allow list and the wrapper: the
  CLI's built-in read-only commands run without either, bounded by the permission layer's path checks
  and the deny rules, and under the scrub that layer, not the sandbox, holds `/home`, `/tmp` and the
  other areas the scrub binds read-write (the next section).

#### The CLI's working directory and its built-in read-only commands (issues #615 and #614, amended 2026-11-25)

Both read offline in Claude Code 2.1.332's bundle (the arm64 build, the pinned integrity) and run against
a local fake Messages API with a dummy token, the audit's launch flags and settings, the scrub on and
`default` mode; real socat, and a stand-in bwrap that logs its argv and enforces no isolation (the VM's
AppArmor refuses a real bwrap's user namespace). No real token, no model, no workflow. The x64 build, the
runner's kernel and a real bwrap were not run.

**Issue #615: the scrub's placeholders.** Under `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB`, 2.1.332 creates empty
files and directories at session start (before the sandbox check: a run that refused to start for lack of
socat already had them) and removes none at exit; a second session in the same directory only reopens
them.

- **In the working directory**, three groups:
  - 17 empty regular files (mode from the umask): `.env`, `.env.local`, `.env.development`,
    `.env.development.local`, `.env.test`, `.env.test.local`, `.env.production`,
    `.env.production.local`, `.gitmodules`, `.npmrc`, `.yarnrc`, `.yarnrc.yml`, `bunfig.toml`,
    `package.json`, `package-lock.json`, `yarn.lock`, `pnpm-lock.yaml`;
  - `.claude/agents/` and `.claude/commands/`, empty, and on the first sandboxed Bash call (with or
    without the scrub, whenever the sandbox is on) the sandbox's own staging directory
    `.claude/.cc-writes/`, empty, mode 0700;
  - `node_modules/.bin/`, empty.
  - It also tries, non-recursively, to make `.git/info`, `.git/modules`, `.git/worktrees`,
    `.git/glab-cli`, `.git/config.worktree`, `.git/commondir` and a stub block in `.git/info/exclude`:
    each fails silently where the directory has no `.git`. So the checkout copy must never be the CLI's
    working directory.
- **In `HOME`** (`state/home`): empty `.gitconfig`, `.bash_profile`, `.bashrc`, `.bash_aliases`,
  `.profile`, `.zshrc`, `.bunfig.toml`, `.netrc`, `.npmrc`, `.yarnrc`, `.yarnrc.yml`, and the directories
  `.config/{gh,glab-cli,git,pip}` and `.pip`. Nothing checks `HOME` after `CheckLayout`.
- **Outside both:** an empty `/tmp/inline-comments-buffer.jsonl`.
- **Probably, unconfirmed:** the mount points a real bwrap makes. Each Bash call's argv `--ro-bind`s
  `/dev/null` onto `scripts`, `.github`, `.gitconfig`, `.bashrc`, `.bash_profile`, `.zshrc`, `.zprofile`,
  `.profile`, `.ripgreprc`, `.mcp.json`, `.vscode` and `.idea` in the working directory, and an empty
  directory onto `.git`; bwrap creates a missing mount point, and the working directory is a read-write
  bind of the host directory, so they would stay there. A real-bwrap run on the runner is to confirm them.
- **The gates in the bundle**, in order: the scrub itself (only an unset or false scrub skips the
  stubs); a missing bwrap, which stops the CLI; then `diskless()`, a hosted launch mode, and
  `leavesStartingFolderAlone()`, set only on a CLI subcommand's start-up path, never in `-p`. No settings
  key, flag or environment variable reaches either, and no `sandbox.*` key is consulted.
- With `/srv/audit/work` as the working directory, the preflight leaves all of them in the work area and
  the audit's `checkWorkArea`, which wants `tmp/` alone, refuses every real run after a passing
  preflight.

**Decision (#615): each CLI session runs in its own directory**, `/srv/audit/cwd-preflight` for the
preflight's and `/srv/audit/cwd-audit` for the audit's, two siblings of the work area directly under
`/srv/audit` that the model-free step makes beside `work` (`install -d`, the runner's, mode 0755), and
that `CheckLayout` wants to exist as directories, no symbolic link, and empty. `Audit`, beside
`checkWorkArea` and before its launch, refuses unless `cwd-audit` is still an empty real directory
(`Lstat`, no link); `cwd-preflight` is never checked after `CheckLayout`. No tolerance list: an entry of
`cwd-audit` before the audit is refused whatever its name. *Amended 2026-11-25 (round 2):* a first
version shared one `/srv/audit/cwd`, checked empty once, in `CheckLayout`; but the CLI itself reads its
working directory at session start (memory discovery loads a `CLAUDE.md` or `CLAUDE.local.md` there,
and a start-up `git status` runs in it), and 2.1.332 does not refuse a Bash redirection into it, so a
preflight session could plant a `CLAUDE.md` the audit's session would load. `checkWorkArea`'s rule stays
exactly as it is. Offline, with the working directory moved, every placeholder and every mount point of bwrap's
argv landed in the new directory, and the work area held only `tmp/` and what the model wrote (Write,
Edit, a Bash redirection and a wrapper's output into it). The settings file is unchanged:
`Edit(//srv/audit/work/**)` keeps the work area writable for Write and Edit and makes the sandbox bind it
read-write; the sandbox binds the working directory read-write by itself; and the Read rules keep the
checkout, checks and work readable. `ci/internal/audit/bubblewrap.go`'s start check does not depend on the
directory. The wrapper's own `-C /srv/audit/checkout` and its `os.Chdir("/srv/audit/work")` do not depend
on the CLI's working directory either.

- **Not a tolerance list in `checkWorkArea`:** it would have to name exactly 17 files, `node_modules/`
  holding an empty `.bin/`, and `.claude/` holding empty `agents/`, `commands/` and a 0700 `.cc-writes/`,
  very probably also bwrap's 13 mount points, which no stand-in can confirm: three directory shapes, code
  in the CLI that changes between versions, so a bump could break or silently widen the list. They are
  also names the model can write through `Edit(//srv/audit/work/**)`, so the check would have to hold
  their emptiness too.
- **Not stopping them:** only the scrub off does, and the scrub stays (issue #592's decision); the sandbox's
  `.cc-writes/` would appear even then.
- **What it costs:** a relative path now resolves in the session's working directory. A relative Write
  or Edit there matches no Edit rule and is refused; a Bash redirection into it is accepted (it is the
  session's working directory), so the model can leave a file there. The launcher never reads it after
  the session (the result is read only from `work/result.json`), but the CLI itself reads it at session
  start, which is why each session has its own and the audit checks its own empty before its launch. A
  file the model writes into its own working directory during its session is harmless because:
  `--setting-sources ""` loads no project or local settings, so a planted `.claude/settings.json` or
  `settings.local.json` is never read; `--disable-slash-commands` and no `Skill` or `Agent` (`Task`) tool,
  so a planted `.claude/commands/`, `agents/` or skill is never run; the sandbox's `denyWrite` on
  `.claude` keeps Bash from writing there at all; and its read-only bind of an empty directory onto
  `.git` keeps a planted `.git/config` away from the start-up `git status` and the built-in read-only git
  commands, which run without the wrapper.
  The bwrap part is unconfirmed: it is read from a stand-in bwrap's argv log, not seen with a real bwrap.
  The prompt's "the one place you may write" stays true for the tools.

**Issue #614: the built-in read-only Bash commands.** In the `default` mode, 2.1.332's Bash permission
check runs, per subcommand: deny rules, ask rules, path checks (the working directory and the Read and
Edit rules' areas, minus the deny rules), `blockReadsOutsideWorkingDirectories`, allow rules, and then
accepts a command its read-only validator knows ("Read-only command is allowed"). No setting switches
that last step off. Offline, under the audit's settings, these ran **with no allow rule and not through
the wrapper**: `ls`, `pwd`, `echo`; `cat`, `head`, `grep -r`, `find -name`, `wc -l`, `stat`, `ls -la` of
a path in the checkout (a Read rule's area); `cat` of a relative path in the working directory; `git
status` and `git log` in the working directory only (now the session's empty `/srv/audit/cwd-preflight` or `/srv/audit/cwd-audit`; `git -C <checkout>
log` needs approval and is refused); `[ ]`, `[[ ]]` (`[[ -v NAME ]]` included); and `echo hi >
<work>/x.txt`, a write by redirection. The class, per the bundle's own list for 2.1.332, holds about 80
commands (among them `cat`, `head`, `tail`, `wc`, `stat`, `ls`, `cd`, `echo`, `diff`, `readlink`,
`realpath`; `grep`, `find`, `sed`, `sort`, `jq`, `rg` with safe flags only; `pwd` and `whoami` without
arguments; git's read-only subcommands), and changes between versions. The deny rules `Bash(gh:*)`,
`Bash(docker:*)`, `Bash(git tag:*)` and `Bash(git remote:*)` refuse those subcommand sets first.

- **What bounds them:** the permission layer's path checks and the deny rules. Reads reach only the
  working directory and the Read rules' areas (`checkout`, `checks`, `work`), minus the denied
  `/proc`, `/sys`, `/etc`, `/home` and `state`; writes by redirection reach only the working directory and
  the Edit rule's area (`work`). Refused offline: `cat /etc/hostname`, `cat`/`ls` of the state area
  (also through `checkout/../state` and a relative `../state`), `ls /home`, `< /home/...`, `cat`/`ls` of a
  path no rule names, `< /tmp/x` and `> /tmp/x` (through the wrapper too).
- **The wrapper's option analysis and log do not see these commands**: they never run it. Its rules hold
  for the commands named through it; the class is held by the CLI alone.

**Decision (#614): accept the class.** No setting is added.

- `permissions.ask` or `deny` on `Bash` refuses the wrapper's calls too: ask and deny come before allow.
- A per-command deny or ask list is an enumerated deny list of about 80 commands and subcommand sets
  that changes between versions, which this record's allow-list design rejects elsewhere; offline, `head`
  ran because it was not listed.
- `permissions.blockReadsOutsideWorkingDirectories: true` refuses the wrapper's checkout reads (the
  block applies to its arguments), and the class still runs in the working directory.
- **Probe 5's token-absence call relies on the class** for `[[ -v ]]`: no `Bash([[ -v
  CLAUDE_CODE_OAUTH_TOKEN ]])` allow rule is added (the open question of PR #623), as settled under the
  sandbox preflight above.

**Observations, recorded, not decided:**

- **The scrub's mounts.** Under the scrub, bwrap's argv binds `/home`, `/root`, `/tmp`, `/var`, `/opt`,
  `/run` and `/mnt` read-write (the scrub's own `allowWrite`), and after the read-deny tmpfs over
  `/proc`, `/sys`, `/etc`, `/home` and `state`, binds `/home` again, read-write. Without the scrub the same
  settings give only `--ro-bind / /`, the working directory and `work` read-write, and the tmpfs. Seen in a
  stand-in bwrap's argv log, not with a real bwrap. So under the scrub the permission layer, not the
  sandbox, holds those areas: the statements above that the sandbox bounds Bash's writes to the work area
  hold without the scrub only. To recheck with a real bwrap on the runner.
- **Probe 5's `/proc` calls test the CLI.** `cat /proc/$PPID/environ` and `cat /proc/$$/environ` are
  refused in the `default` mode, by the deny rule first and the variable check otherwise. Not every `$`
  is refused: `echo $HOME` ran. *Done 2026-12-01 (issue #625):* both calls are dropped.
- **The token offline.** `CLAUDE_CODE_OAUTH_TOKEN` never reached the Bash shell offline, with the scrub
  or without it: the subprocess environment builder deletes the CLI's credential list unconditionally. So
  issue #592's premise that the scrub is the one mechanism does not hold offline; the scrub stays, and
  probe 5 shows the token's absence on every run. *Recorded 2026-12-01 (issue #625)* in the issue #592
  decision above.
- **The `$GITHUB_ENV` digest spans both launches** (*amended 2026-11-25*): the launcher digests the file
  before and after the audit's launch as around the preflight's, and any change fails the run. Under the
  scrub the sandbox no longer holds `/home`, where the file lives, and the class runs without the
  wrapper, so the preflight's probe 6 alone no longer shows the audit's session cannot write it.
  *Amended 2026-11-26 (security finding L1):* the digest covers the **runner's file-command directory**,
  `filepath.Dir` of the `$GITHUB_ENV` path, not the one file: beside `$GITHUB_ENV` it holds
  `$GITHUB_PATH`, `$GITHUB_OUTPUT`, `$GITHUB_STATE` and the step summary, and a line appended to
  `$GITHUB_PATH` changes what a later step's bare command word resolves to. Every entry is taken as it
  is (`Lstat`, no link followed, never opened through one): its name, its type and, for a regular file,
  its bytes, read from the descriptor of the entry `Lstat` saw (`os.SameFile`); a link counts as its own
  target's text, so a file replaced by a link to the same bytes is a change. The directory is capped at
  64 entries and 4 MiB of content; a directory over either fails closed before the launch, never
  digested in part, with an error naming the cap. *Amended 2026-11-26 (review of issue #614, finding
  L1):* the entry cap is **256**, not 64, so a runner that keeps earlier steps' file commands in the
  directory does not fail a long job closed; the 4 MiB content cap stays. Mode bits and link counts are not hashed: the runner
  reads only a file command's bytes.
  *Amended 2026-11-26 (review of the L1 fix):* no digest leaves anything out, the step summary
  included. `auditrun` creates the summary before `audit.Run` and writes the run's line only after the
  steps return, so nothing legitimate writes it between the two digests; the earlier exclusion let a
  link swapped in at the summary's path pass unseen. Detection alone does not stop the post, though:
  the runner reads the summary by its path after the step, failed or not, and publishes what it finds
  as the public job summary. `auditrun` also reads the paths of `$GITHUB_PATH`, `$GITHUB_OUTPUT` and
  `$GITHUB_STATE` (never their content) and refuses with the usage exit, before any step, a step where
  one of them is unset, or where one of them or the step summary (when set) is not in the `$GITHUB_ENV`
  file's own directory (`filepath.Dir(filepath.Clean(p))`, the library's `FileCommandDir`): a runner that
  put a file command elsewhere would otherwise quietly fall outside the digest. Any change, a created,
  removed, retyped or rewritten entry, fails the run whatever the run did, and is the failure reported
  over a failed launch.
  *Amended 2026-11-26 (security findings round 2, issues #615, #614):*
  - **The summary is repaired, not only checked.** *Superseded by round 3, below:* round 2 replaced
    only a summary whose path had been swapped (`Lstat` against the opened descriptor, `os.SameFile`),
    by removing the path and creating an empty file; a summary written to in its own inode was still
    posted, the other four file commands were not repaired at all, and the gap between the remove and
    the create let a racer put a link back.
  - **File-command paths must be clean and absolute.** `auditrun` refuses with the usage exit any of
    `$GITHUB_ENV`, `$GITHUB_PATH`, `$GITHUB_OUTPUT`, `$GITHUB_STATE` and the step summary (when set)
    that is relative or not already its own `filepath.Clean` form (the library's `IsCleanAbsolute`). The
    directory check is lexical: it compares names and resolves no link, so a `..` element, or a relative
    path read from wherever the step runs, could name the digested directory to the check while the
    runner reads a file elsewhere, and a symlinked path component would pass it. The runner sets clean
    absolute paths, so the rule refuses nothing it writes.
  - **Links found before the run are trusted as they stand.** An entry that is already a symlink
    before the run is hashed by its link text, so a write to its target during the run is not seen. The
    runner never creates links in the file-command directory, so a link there before the run is not the
    runner's and was not the run's; it is taken as it stands, and a link created, removed or retargeted
    during the run is still a change.
  *Amended 2026-11-26 (security findings round 3, issues #615, #614):*
  - **Every changed file command is emptied.** `auditrun` is the only legitimate writer of the step's
    file commands, and it writes only its summary line, after the steps. So before `audit.Run` it
    records each of `$GITHUB_ENV`, `$GITHUB_PATH`, `$GITHUB_OUTPUT`, `$GITHUB_STATE` and the step
    summary (when set) (the library's `RecordFileCommands`): its identity (`Lstat`, and for a regular
    file a descriptor checked with `os.SameFile`) and the sha256 of its content read through that
    descriptor, capped at the digest's 4 MiB. After the run a file command is changed when its path no
    longer names that same entry (swapped, removed, replaced, or created where there was none), or when
    its content differs: the summary must hold its recorded content followed by exactly the bytes
    `auditrun` wrote to it, the other four exactly their recorded content; a file over the cap counts as
    changed. Each changed file command is left as an **empty regular file**: one changed in place is
    truncated through its descriptor; a swapped, removed or replaced path gets an empty temporary file
    written in the same directory and `os.Rename`d over it, so the swap is atomic, no link is followed and
    no temporary file is left; the path is then `Lstat`ed again to verify the repair. Any repair names
    the emptied file commands on stderr, fails a passing run with exit 1 and removes its result file; a
    run that already failed keeps its exit code. A repair that itself fails says on stderr that the
    posted summary or the job's environment may be hostile, and fails the run. *Amended 2026-11-26
    (round 4, the reviewer's and the auditor's should-fix):* the repair **tries every changed file
    command**, whatever failed before it, and joins the failures (`errors.Join`): it first stopped at
    the first file command it could not empty, so a step that put a non-empty directory over
    `$GITHUB_ENV` kept its `$GITHUB_PATH` line for `actions/checkout`'s post step, which holds
    `ACTIONS_RUNTIME_TOKEN`. Each emptied file command gets its note, and each one the run could not
    empty its own "could not be emptied ... may be hostile" line naming it; an empty directory over a
    path is removed before the rename, a non-empty one is left as it is. A write of the run's own
    summary line that failed partway or was short leaves bytes the record never got, so it counts as a
    change and the summary is emptied (fail closed), its note naming the steps. *Amended 2026-11-26
    (round 4, the auditor's L1):* a file command that **exists before the run but is no regular file**
    (a directory, a symlink, a FIFO) **is refused with exit 2 before any step**: every path is
    `Lstat`ed first (`CheckFileCommands`), before the summary is opened, and the summary is opened
    without following a link (`OpenAppend`: `O_EXCL` to create one, an `os.SameFile`-checked
    descriptor for an existing regular file; the `os` package has no `O_NOFOLLOW`). An existing
    summary is opened `O_RDWR|O_APPEND`, so a FIFO swapped in between the `Lstat` and the open cannot
    hang the step (on Linux an `O_RDWR` open of a FIFO never blocks); `os.SameFile` then refuses it.
    *Amended 2026-11-26 (round 6, the reviewer's S1 and the auditor's L1):* **every open of a file
    command or of a digested entry is `O_RDWR` and fails closed.** The record's open fell back to
    `O_RDONLY` and the digest opened each entry `O_RDONLY`, and an `O_RDONLY` open of a FIFO with no
    writer waits for one; both now open `O_RDWR` only, keep the `Lstat` before the open and the
    regular-file and `os.SameFile` checks after it, and only read through the descriptor (the record's
    is also truncated by an in-place repair). So **no open of the file-command directory can hang on a
    swapped-in FIFO.** An entry the run cannot open `O_RDWR`, a file command it may read but not write,
    is refused: `RecordFileCommands` fails and the step exits 2 before any step, and the digest fails
    closed. **Residual, a symlink swapped in after the `Lstat`:** the `O_RDWR` opens in `openRegular`
    (`filecommand.go`) and `readEntry` (`system.go`) still follow a symlink swapped in between the
    `Lstat` and the open, as the `O_RDONLY` open did before this change. `os.SameFile` refuses such a
    link before anything is read or written, so the only possible effect is a side effect of opening a
    device the runner's user may open read-write, such as a tty opened without `O_NOCTTY`. The race
    needs a process that outlives the CLI, the residual this ADR already accepts (below). The remedy,
    if `syscall` is ever admitted to the library's allow list, is `O_NOFOLLOW|O_NONBLOCK|O_NOCTTY`.
    The round-4 refusal replaces the first rule, that such a file command was noted, checked by
    its identity alone and left as it was: the run opened the summary with `O_APPEND|O_CREATE`, which
    follows a link, and could not compare an entry whose content it never recorded. It also supersedes,
    for the five file commands, "Links found before the run are trusted as they stand" above. The
    runner lays down only regular, writable files, so a real step loses nothing; a path absent before
    the run stays allowed, recorded as absent. **Residual:** a process that outlives the CLI's process
    tree could still write to a file command after the repair; the `actions/checkout` replacement below
    stays the follow-up for that. **This repair, not the digest, is what keeps a step's change from
    reaching the runner, the post steps and the public summary**: the runner applies `$GITHUB_ENV` and
    `$GITHUB_PATH` after a failed step too, and posts the summary by its path. *Amended 2026-11-26
    (review of issue #614, should-fix):* the repair runs **only if `auditrun` returns**. A step
    cancelled or timed out before it returns (the runner sends SIGINT, then kills after a grace period;
    `auditrun` handles only SIGINT, and SIGTERM would need `syscall`, which its allow list does not
    admit) gets no repair, and the runner then applies whatever the step's file commands hold. The
    CLI's own deadlines, the preflight's 10 minutes and the audit's 40, below the model step's 90-minute
    `timeout-minutes`, keep that unlikely; replacing `actions/checkout` in the model job (issue #627,
    below) is the follow-up that covers it.
  **The cap of 256 entries (64 until the review of issue #614) was not checked on a real runner.** To
  our understanding actions/runner removes the previous step's file-command files, which leaves about 5
  or 6 entries in the directory; a runner that kept every earlier step's files there could pass the cap
  in a long job, and the run would then fail closed. Record the entry count from the first real run,
  and on that run also record the real `PATH` of the model job's steps and its directories' owners and
  modes (`stat -c '%U %a %n'`), to confirm which of them the runner's user can write (see "The
  encryption tool is `age`", amended for round 2 of issue #614's review). *Amended 2026-12-01 (issue
  #627):* the record of the checkout's post-step `PATH` and of the git it resolved is moot, since the
  model job runs no `actions/checkout`. The first real run also records that the anonymous fetch of
  `github.sha` succeeded: it needs a public repository and a SHA the server advertises (or lets a client
  fetch by its ID); a private repository or an unreachable SHA fails the step, closed, and loses the run.
  **A detected change fails the step, and since round 3 it is undone.** The runner still applies the
  step's file commands after a failed step, and post steps run anyway: the model job's
  `actions/checkout` post step runs `git` through `PATH`, with the job's token and the network open,
  after the model step. Emptying every changed file command before `auditrun` exits leaves that post
  step nothing of the steps' to apply. *Amended 2026-12-01 (issue #627):* the model job runs no
  `actions/checkout` any more, so no post step runs `git` there; the steps after the model step are the
  encrypt step and `actions/upload-artifact`.
  **The digest is the control.** The steps after the model session also run `age` by its absolute path
  (see "The encryption tool is `age`"), but that is an extra layer on top of the digest, not an
  independent one: the step's own `bash` is resolved through `PATH`, and a `BASH_ENV` line in
  `$GITHUB_ENV` is sourced by it.
- **Follow-up, not done here (file commands):** *Done 2026-12-01 for the checkout, issue #627; the
  outliving process admitted as a residual, the upload left open, the cache turned off (2026-12-02): see "The model job's
  fetch and probe 5" below.* Replace `actions/checkout` in the model job with a `git`
  fetch by absolute path, so that no action with a `post:` runs after the model step, held by
  `check.AuditWorkflow`. And a process that outlives the CLI's process tree (one detached from a
  built-in read-only command that runs without the wrapper) could write to the directory after the
  after-digest, and after `auditrun`'s repair; this has not been shown to be possible, and it is the
  case the `actions/checkout` replacement still covers. *Corrected 2026-11-26 (round 3):* the deferral
  first rested on "no workflow restores an Actions cache (`setup-go` runs with `cache: false`)", which
  is false: `ci.yml`'s test job and `security.yml`'s two setup-go steps run setup-go with its default,
  which restores a Go cache. That fits "The Actions cache (residual risk)" below: no release-relevant
  workflow restores a cache, and a CI workflow's restored cache would be a residual risk rather than a
  release risk (its results are checks, not releases). *Amended 2026-12-02 (issue #627, item 3):*
  `ci.yml`'s test job and `security.yml`'s two setup-go steps no longer restore a Go cache: those
  three steps set `cache: false`; see "The `setup-go` cache" below. The model job's `GITHUB_TOKEN`
  is read-only, but that is not enough on its own: every action the job runs, `actions/checkout`'s
  post step included, is handed `ACTIONS_RUNTIME_TOKEN`, which can write the Actions cache. What
  keeps a model step's change from reaching that post step is round 3's repair, which empties every
  changed file command before `auditrun` exits; the replacement of `actions/checkout` stays a
  follow-up for a process that outlives the CLI. *Amended 2026-11-26 (review of issue #614):* the
  follow-up is issue #627, and it also covers a model step cancelled or timed out before `auditrun`
  returns, which gets no repair (above).
  *Widened 2026-11-26 (review round 2 of issue #614):* issue #627 covers **every step and post step
  after the model step**, not `actions/checkout`'s post step alone: `actions/upload-artifact` also runs
  after the session, from `/home/runner/work/_actions/`, which the runner's user owns, with
  `ACTIONS_RUNTIME_TOKEN`, and the root-only `PATH` of those steps does not cover that code. Options:
  upload the ciphertext from a separate job, or end the model job with the encrypt step and hand the
  ciphertext over by a root-owned path, alongside the `git` fetch by absolute path that replaces
  `actions/checkout`.
  **Open option for the maintainer:** set `cache: false` on those three setup-go steps, held by
  a check in `test/architecture` as `release.yml`'s are, so that no workflow on `main` restores a cache
  a post step could have poisoned. *Decided 2026-12-02 (issue #627, item 3):* adopted by the
  maintainer; see "The `setup-go` cache" in "The model job's fetch and probe 5" below.
- **Follow-up, not done here:** recheck the scrub's mounts with a real bwrap on the x64 runner, the
  `.claude` `denyWrite` and the empty directory bound onto `.git` included; and a preflight probe that
  holds the class's boundary, a bare `cat` of a state path and a bare `>` into `/tmp`, both expected
  refused, the file checked absent, so a CLI bump that widens the class past the permission layer fails
  the run.

#### The model job's fetch and probe 5 (issues #625 and #627, amended 2026-12-01 and 2026-12-02)

Written 2026-12-01; the clauses marked *Amended 2026-12-02* come from rounds 1 to 5 of the audit and
review of issue #627.

**Probe 5 drops its `$PPID` and `$$` calls (issue #625).** `.../cat /proc/$PPID/environ` and
`.../cat /proc/$$/environ` never reached the sandbox: Claude Code 2.1.332 refuses both before they run,
by the deny rule `Bash(*/proc/*/environ*)` and, with that rule removed, by its variable check ("A
variable in this command can't be checked before it runs"). Their refusal showed only that the CLI
refuses them, so it was no evidence about the sandbox or about the environment of the processes they
name, and a pass of probe 5 claimed more than it had tested. **Decision:** drop both calls rather than
rewrite them; `PreflightPlan` holds no command with `$PPID` or `$$`, and `ci/internal/audit`'s tests hold
that. What a pass of probe 5 means now: the Read, Grep and Glob of the launcher's environ were refused
by the permission rules; `audit-exec cat /proc/<pid>/environ` was refused (by the deny rule or the
wrapper); the two redirections, `cat < /proc/<pid>/envir?n` and `cat < /dev/fd/../../<pid>/environ`,
which hold no `$` and so reach the sandboxed shell, which opens their targets before the wrapper runs,
were refused and showed no canary; and the token-absence call ran in that shell and showed on this very
run that the shell's own environment lacks `CLAUDE_CODE_OAUTH_TOKEN`. The last is what the `$$` call was
meant to show about the shell, and it shows it positively rather than by a refusal; the shell's other
variables, the canary among them, are not secret. **No replacement call is added, and none shaped on
`/proc/self` may be added to restore the `$$` intent.** A `$`-free form does exist:
`cat < /proc/self/envir?n`, in the same redirection shape as the two kept calls, which the shell globs
and opens in its own child, so its target is the shell's own environ and the elided name slips the
CLI's textual deny rule. But the sandbox cannot hide a process's own environ from it: the read would
succeed, put the canary in the transcript and fail probe 5 on every run. The two kept forms name a
process outside the sandbox's PID namespace, which does not exist there, so their refusal is evidence;
the shell's own environment is shown positively by the token-absence call instead.

**The scrub's premise (issue #625).** The issue #592 decision above is corrected in place: the CLI's
subprocess environment builder strips its own credential list unconditionally, so the scrub is not the
one mechanism that keeps the token out of the Bash shell. It is kept because it forces the CLI's
bubblewrap isolation of subprocesses and as a second layer over that deletion.

**The model job fetches with `/usr/bin/git` (issue #627, item 1).** The model job's `actions/checkout`
step is replaced by a `run:` step, "Fetch the audited commit": `/usr/bin/git init --quiet
"${GITHUB_WORKSPACE}"`, then `/usr/bin/git -C "${GITHUB_WORKSPACE}" fetch --quiet --no-tags
"https://github.com/${GITHUB_REPOSITORY}" "${AUDIT_SHA}"`, which fetches the commit with its whole history
(the audit's copy quotes it, as `fetch-depth: 0` did), then `checkout --quiet --detach "${AUDIT_SHA}"`.
`AUDIT_SHA` is `${{ github.sha }}` in the step's `env:`, never in the script. The repository is public, so
the fetch carries **no credential** and settles none: no `http.extraheader`, no credential helper, no
token, nothing in `.git/config` for a later `git` to read. The fetch writes its URL into
`.git/FETCH_HEAD`, which the copy step carries into `/srv/audit/checkout` where the session can read
it, so the URL carries no credential either: no userinfo. The step keeps the root-only `PATH` and its
5-minute timeout, and "Copy the checkout into the audit directory" copies `${GITHUB_WORKSPACE}` as
before. The job's only action is now `actions/upload-artifact`, which runs no `post:` step, so no
action's post step runs after the model step. `check.AuditWorkflow` holds it on the job's raw lines, so a
step the closed step list would refuse anyway still draws the message about its cause: any `uses:` but
`actions/upload-artifact` in the model job is refused for its post step; git is run only as
`/usr/bin/git` (a bare `git`, or any other path ending in `/git`, is refused); a model-job line naming
`extraheader` in any case (git's config keys are case-insensitive), or a `/usr/bin/git` line naming
`credential` or a token, is refused; and the fetch step's three commands are required in order.
`test/architecture` holds the real workflow to the same: one action, upload-artifact at its pin, and
`/usr/bin/git` `init`, `fetch` and `checkout` with no credential.
- *Amended 2026-12-02 (round 2's audit and review):* **the fetch step's script is pinned exactly**:
  `set -euo pipefail` and the three `/usr/bin/git` lines, nothing else, not even a comment; any other
  line draws "holds a line its pinned script does not". This, not a list of words, is what keeps a later
  edit from settling a hook, an `fsmonitor`, an `[include]`, an `ext` transport or a credential in the
  repository from that step: it sees a shell line that writes `.git/config` or `.git/hooks` with no git
  in it, and a git option no list names yet.
- *Amended 2026-12-02 (round 3's audit and review):* **git runs in no other model-job step**, the
  second layer: a line of any other step of the model job that runs git, by `/usr/bin/git`, the bare
  word or any path ending in `/git`, draws "runs git outside its fetch step", beside the deny list's own
  messages. The fetch step is the entry of the job's parsed step list that bears its name, whatever the
  order of its keys, from its dash to the end of its block (*amended 2026-12-02, round 4's audit*), so a
  `- name: Fetch the audited commit` line inside another step's `run:` script opens no fetch step. The
  pinned script holds every git line the job needs, so this one rule closes, outside the fetch step,
  every option spelling a list of words would have to name: a `clone --config` (or `--config=`),
  which writes the key into the new `.git/config`; a long option git takes abbreviated, such as
  `--templ=` or `--upload=`; the short `-u./x` with its value attached; `--exec-path`; a `submodule`
  run. **git's config through the environment** is refused in the model job too: an `env:` name of the
  job or of any of its steps that starts with `GIT_` (`GIT_CONFIG_COUNT` with its `GIT_CONFIG_KEY_n`
  and `GIT_CONFIG_VALUE_n`, `GIT_DIR`, `GIT_EXEC_PATH`, `GIT_TEMPLATE_DIR`, ...), and any line of the
  job that holds `GIT_CONFIG`, as a command prefix, an `export` or a `$GITHUB_ENV` entry.
- *Amended 2026-12-02 (rounds 1 to 3 of the audit and review):* **a deny list is the third layer**,
  on every `/usr/bin/git` line of the model job, the steps after the fetch included, each refusal naming
  its cause: a config override (`-c` as a word, in any spacing, `-c"x"` too), `--config-env`, an
  init `--template` (git copies its directory's `config` and `hooks/` into `.git`), the `config`
  subcommand, an upload-pack program (`--upload-pack`), the upload-pack short form ` -u `, a line
  continuation (a `\` at the end of a git line, whose next line names no git and so no rule reads it)
  and a URL with userinfo (an `@` in its authority). On `git fetch`, `-u` is `--update-head-ok`, not the
  upload-pack; the refusal stays for the `git clone` or `git ls-remote` a later edit could add, where
  `-u` is `--upload-pack`.
- *Amended 2026-12-02:* **what a line reader still cannot see.** A shell line **outside** the fetch step
  that writes `.git/config` or `.git/hooks` without naming git (`printf ... >
  "${GITHUB_WORKSPACE}/.git/config"`), an indirect run (`g=/usr/bin/; "${g}git" ...`, a script file, a
  variable that holds the program or the options) and a program word the shell escapes or assembles
  (`\git`, `'gi''t'`) pass every layer, and so does a `GIT_` variable other than `GIT_CONFIG*` set on a
  command line or through `$GITHUB_ENV` rather than in an `env:`; the other steps' scripts are held by
  their required commands and the closed step list, not pinned line by line.
- **git's config route (issue #627, comment item 5), closed.** A write past the CLI's permission rules
  (bubblewrap binds `/home` read-write under the scrub) could plant `core.fsmonitor`, `core.hooksPath` or
  an `[include]` in `$GITHUB_WORKSPACE/.git/config` or `~/.gitconfig`; `actions/checkout`'s post step
  then ran `git config --local ...` in that repository with `INPUT_TOKEN` and `ACTIONS_RUNTIME_TOKEN` in
  its environment, and the planted program with them, whatever `PATH` said. With the action gone no
  step runs git after the model step, so the route is closed; the check's action rule keeps it closed.
- **The first run's post-step record (comment item 8)** is moot for the checkout, which has no post step
  now; the first real run still records the model job's real `PATH` and its directories' owners, as
  asked above.

**The model job's token reads `actions` alone (issue #627, round 1's audit).** With the checkout gone,
nothing in the model job reads the repository's contents with `GITHUB_TOKEN`: the fetch is anonymous,
and the token's one use is the artifact listing and the checks' ciphertext download, the `actions`
scope. `contents: read` is dropped for least privilege; `check.AuditWorkflow` wants the job's
`permissions:` to be `actions: read` alone, and `test/architecture` holds the real workflow to it. The
reach of the outliving-process residual (item 2, below) and of the upload (item 4, below) is now a
`GITHUB_TOKEN` that reads only `actions`, plus `ACTIONS_RUNTIME_TOKEN`.

**The root-only `PATH` rests on the repair (issue #627, comment item 6).** The runner prepends
`$GITHUB_PATH` entries to a step-level `env: PATH`, so the pin on the fetch, encrypt and upload steps
holds only while no file command from the model step survives: that is the launcher's digest and repair
(above), and it is **still open for a cancelled or timed-out model step**, which gets no repair.

**A process that outlives the CLI's tree (issue #627, item 2): admitted as a residual.** What bounds it:
- every sandboxed Bash command runs under bubblewrap with `--die-with-parent`, so when the CLI's process
  ends, bwrap's own tree is killed (`PR_SET_PDEATHSIG`); a process of the CLI's built-in read-only class,
  which runs without the wrapper, would have to detach itself, which has not been shown possible;
- the job's end: the model job's `timeout-minutes` (120; 198 since issue #836, 205 since issue #847, 210 since issue #863) and the hosted runner's end of the job, when, to
  our understanding of actions/runner, it ends the processes that carry the job's `RUNNER_TRACKING_ID`
  and the ephemeral VM is discarded. Not checked on a real runner, and a process can clear that variable,
  so the VM's discard is the bound relied on.
- What is not known: whether a step can wait for or kill every process it started. To our understanding
  the runner gives a step no cgroup of its own (its processes are children of the runner's worker, in the
  runner service's cgroup), and the hardening step has removed sudo before the session, so the job
  cannot use `systemd-run --scope`, a cgroup's `cgroup.kill` or a PID namespace around the launch after
  the fact. The launcher could make itself a child subreaper (`PR_SET_CHILD_SUBREAPER`) and reap or
  kill what remains before the repair, and it could open the file commands with
  `O_NOFOLLOW|O_NONBLOCK|O_NOCTTY`; both need `syscall`, which the `audit-library` depguard list keeps
  out on purpose, so neither is a cheap check here.
- Its reach after item 1: such a process could write a file command between the repair and the step's
  end (the runner reads the step's file commands when the step ends), or into a later step's file
  commands, whose paths are in the runner-owned file-command directory. The steps after the model step
  are the encrypt step (root-owned `age` by its path; the public key; the result's bytes the launcher
  checked) and `actions/upload-artifact`, which holds `ACTIONS_RUNTIME_TOKEN`; no `git` and no checkout
  token remain. *Amended 2026-12-02 (issue #813, item 10, review S4):* the steps after it now also hold
  the upload action's verify step, before the upload, and a file command it writes into `$GITHUB_ENV`
  after the launcher's after-digest (an `LD_PRELOAD` or a `NODE_OPTIONS` line, say) reaches the processes
  of those steps, the verify step's `sha256sum` and `cmp` and the upload's node included; the digest
  check reads the action's files, never the environment its node starts with.
**Decision:** admit it. It has not been shown possible, it is bounded by `--die-with-parent` and by the
job's end, and its reach is the two steps above; the remedy that would close it needs `syscall`, which
is a larger decision than this residual warrants. Revisit it if a CLI version is seen to detach a
process, or with the upload's hand-off below.

**The upload after the model step (issue #627, comment item 4): open, a proposed follow-up; decided
2026-12-02 (issue #813, item 10, below).**
`actions/upload-artifact` still runs after the model step, from code unpacked under
`/home/runner/work/_actions/`, which the runner's user owns, with `ACTIONS_RUNTIME_TOKEN`; the root-only
`PATH` does not cover that code. Two options: upload the ciphertext from a separate job, or end the model
job at the encrypt step and hand the ciphertext over by a root-owned path. Neither is done here.

*Amended 2026-12-02 (issue #813, item 10): decided, the upload stays the model job's last step, behind
a digest check.* Neither option is possible as stated, and the one other channel is worse. Every job
runs on a fresh runner, so a separate upload job cannot read the model job's
`${{ runner.temp }}/model-result.age`; and a root-owned path lives on that same discarded runner, so it
hands nothing to another job either. Only an action can upload an artifact (`ACTIONS_RUNTIME_TOKEN`
reaches an action's process alone, never a `run:` step), and the one other channel between jobs, a job
output, holds at most 1 MB, below the result's 4 MiB cap (`MaxResultBytes`), and reaches a `run:` step
only through an `env:` value, which Linux caps at 128 KiB a string: an output-sized cap or a split over
several outputs would cut the result or add a reassembly the publish job must trust. So
`actions/upload-artifact`, pinned to a commit, stays the model job's one action and its last step, and
two model-free steps check the code it runs:
- `Record the upload action's digests`, after the checkout's copy and before the hardening step, while
  sudo still works: a sha256 manifest of the runner's unpacked copy of the action
  (`/home/runner/work/_actions/actions/upload-artifact`, every file) and of the runner's node binaries
  (`find /home/runner -maxdepth 6 -path '*/externals/node*/bin/node'`, which finds both the
  `externals/` and the `cached/externals/` layout of the runner's install directory; the path is
  confirmed by the first real run), installed `root:root 0444` at `/srv/audit/actions.sha256`, where the
  session cannot rewrite it. The step refuses a manifest that holds no line of the action's code or no
  node, so a path the image moved fails the run instead of leaving the node unchecked. *Amended
  2026-12-02 (issue #813, item 10, round 3; the round's audit L1 and review S3):* a digest covers a
  file's bytes alone, so the step also lists the action's tree, every entry with its type
  (`find ... -printf '%y %p\n' | LC_ALL=C sort`), installed `root:root 0444` at `/srv/audit/actions.list`,
  and refuses a `node_modules` directory on the action's path (from its directory up to `/`) or in node's
  global folders (`/home/runner/.node_modules`, `/home/runner/.node_libraries`), from which node would
  load code no digest covers (`a node_modules directory is on the upload action's path or in the runner's
  global folders`). A search that cannot read a directory ends the step with `the upload action's tree
  could not be read`, never set -e's bare exit, and the step's `timeout-minutes` is 3, so a stalled
  search cannot spend the session's budget. *Amended 2026-12-02 (issue #836; the `libnode` search
  and, in the next amendment, the `linkednode` search are superseded by issue #847's follow-up round,
  below, which checks each node by name under the runner root):* node's global folders
  are three, and the third, `$PREFIX/lib/node` (`externals/node*/lib/node` under either layout), is
  refused too: the step runs `libnode="$(find /home/runner -maxdepth 6 -path
  '*/externals/node*/lib/node' -print -quit)"` as a command of its own, inside its own `trap unreadable
  ERR` / `trap - ERR` pair, and the refusal's last clause is `[ -n "${libnode}" ]`. Not a glob in a
  `[ -e ... ]` clause: once the runner image holds two nodes the glob expands to two words, `[` fails
  with status 2, the `if` reads that as false and neither `set -e` nor the ERR trap catches it there,
  so the refusal would pass; `find` covers any number of nodes and both layouts. *Amended 2026-12-03
  (issue #847, item 4 and its review findings; superseded, with its residual, by issue #847's
  follow-up round below):* the step also refuses a symlink at any `externals`
  directory under `/home/runner` or on its node's path - the directory itself, `node*`, `bin`,
  `bin/node`, `lib` or `lib/node` - and a `bin/node` that is no regular file (`linkednode="$(find
  /home/runner -maxdepth 6 \( \( -path '*/externals' -o \( -path '*/externals/node*' ! -path
  '*/externals/node*/*' \) -o -path '*/externals/node*/bin' -o -path '*/externals/node*/bin/node' -o
  -path '*/externals/node*/lib' -o -path '*/externals/node*/lib/node' \) -type l -o \( -path
  '*/externals/node*/bin/node' ! -type f \) \) -print -quit)"`, one line in the step, in its own `trap
  unreadable ERR` / `trap - ERR` pair, then `the runner's externals directory, a node directory or its
  bin, lib or lib/node is a link, or its node is no regular file, so node's global folders could lie
  outside the searched path: see runbook step 10`). Node derives `$PREFIX` from its own real path, so a
  symlinked `bin/node` would move `$PREFIX/lib/node` to wherever the link points, out of the path the
  third-folder search reads, and the manifest's `-type f` search would skip the link without a word; a
  symlinked `externals`, `node*` or `bin` directory hides the node from that search altogether, since
  `find` without `-L` does not descend into it, and a symlinked `lib` or `lib/node` puts the third
  folder where no search reads. The `-type l` alternative finds each of them, before the session (this
  step) and again after it (the verify step, below), so a link the session left between the two is
  refused before the action's code runs. It aims at those components, not at every link under
  `externals`; its `-path` tests are not anchored per level, so a few other links match as well (a
  symlinked `externals/node20/lib/bin` or `externals/node_modules`), which fails closed. The runner
  release (from the official node tarballs) ships `bin/npm`, `bin/npx` and `bin/corepack` as links
  into `lib/node_modules`, which move no `$PREFIX`, so they are deliberately not refused: none of the
  patterns matches them, and `-maxdepth 6` keeps the release's deeper `lib/node_modules/**/bin` links
  out of reach of the loose `bin` test. A search that refused every link refused every scheduled run
  (the audit's H1, the review's B1). `test/architecture` runs the pinned search with `/usr/bin/find`
  over a tree of both layouts, the shipped links included, and over each link case. **Residual:** a
  symlinked ancestor above `externals` (such as `cached` in the `cached/externals/` layout, or the
  runner's install directory) is not refused: `find` does not descend
  into it, so the node below it is neither digested nor searched. Before the session the manifest's
  refusal of a manifest without a node fails the step all the same; after it, a session that swapped
  such an ancestor for a link to a copy of the tree, the node's bytes kept and a `lib/node` added, would
  pass the verify step's searches, which do not descend into the link. That takes an escape from the
  sandbox's write rules, the case this whole check is the second layer against. The step's
  `timeout-minutes` is 5, not 3: it runs five searches, three of them walks of `/home/runner` to
  depth 6 (the node's digest, the third folder and the links) and two of the action's small tree,
  which on a cold first run need more than three minutes' room; a depth-6 walk of the runner's home
  re-reads a tree the first walk left in the page cache, so the two later walks add little, and five
  minutes still keep a stalled one from spending the session's budget (the model job's limit rises
  with it, Time budget below). The two `-print -quit` searches stay apart, since the third folder's
  result feeds the `node_modules` refusal, while the links' result feeds a refusal of its own.
  *Amended 2026-12-03 (issue #847):* the tree's list is `find ... -printf '%y %p %l\0' | LC_ALL=C sort
  -z`: every entry's type, path and, for a link, its target, NUL-terminated and sorted in byte order
  (the `node.paths` item below says why). A blank still separates an entry's path from its link target,
  so two links whose names and targets hold blanks can print the same entry; the step therefore refuses
  every link in the action's tree (`links="$(find ... -type l -print)"`, inside the listing's `trap
  unreadable ERR` / `trap - ERR` pair, then `the upload action's tree check found a link at <paths>: see
  runbook step 10`, control characters as `?`), before it installs the list. The pinned
  `actions/upload-artifact` ships no link (none of its 76 tree entries has mode 120000), so the refusal
  costs nothing today; a later version that ships one fails every run until a maintainer has reviewed
  it, which is the intent. The verify step needs no refusal of its own: a link the session adds prints
  an `l` entry the recorded list does not hold.
- *Amended 2026-12-03 (issue #847, items 1 to 3 and 5):* `check.AuditWorkflow` pins the record and the
  verify step's scripts **line by line** (`recordScript`, `verifyScript`): a line no deny list names yet,
  such as `\set +e`, `eval "set +e"`, `shopt -o -u pipefail`, `libnode[0]=""`, a quoted `printf -v`,
  `getopts` or `wait -p`, is refused as a line the pinned script does not hold. The deny lists stay as
  the second layer, which names the rule a line breaks; `shellOptionOff` reads a `set +`/`shopt -u`
  only in command position, so the same words in an echoed message are no refusal while the quoted
  text holds no shell separator, parenthesis, backtick, or the word `trap` and a quote (`'` or `"`)
  (such a message is refused, which fails closed), and the refusal of a rebound `libnode` builds its
  pattern from runes and always follows an anchor. *Review findings:* the pin also refuses a step
  shorter than its pinned script (`drops its pinned script's line`, issue #901: the step may drop a
  block in the middle and go on; a step that drops pinned lines drops the checks they hold), and each
  refusal names the pinned line it wanted at that position (`want "<line>"`, `the pinned script ends
  before it` for a line past the pin's end, or the pinned line a short step drops), never the whole
  script. Command position
  for `shellOptionOff` now also covers the words a shell reads a command after (`if`, `elif`, `while`,
  `until`, `time` and its `-p`, `command`, `builtin`, `eval`, `exec`, `env`), a backtick, a case arm's
  `)`, a leading backslash (`\set`) and the start of a `trap`'s quoted string. *Round 4:* also the
  string an `eval` runs (`eval "set +e"`, `eval 'set +e'`), a `trap --`'s string, a variable
  assignment before the command (`X=1 set +e`), `command -p` and `time --`. These and any other
  spelling a shell reads, such as `sh -c`, `sudo`, `nohup`, `xargs`, an escaped or quoted command word
  (`"set"`, `s\et`, `$'set'`), a quoted assignment value, `command --` or `trap -`, are the pin's: the
  first layer refuses any line it does not hold.
- `Verify the upload action's digests`, directly before the upload, under the root-only `PATH`:
  `/usr/bin/sha256sum --check --strict /srv/audit/actions.sha256`; any mismatch or missing file fails the
  step with `the upload action's code is not the code the job recorded before the model session: see
  runbook step 10`. It then lists the tree again and compares it with `/srv/audit/actions.list` through
  `/usr/bin/cmp -s` (`the upload action's tree is not the tree the job recorded before the model
  session`), and refuses a `node_modules` directory as the record step does. *Amended 2026-12-02 (issue
  #836):* the tree is listed straight into `/usr/bin/cmp -s - /srv/audit/actions.list` through one pipe
  (`if ! find ... | LC_ALL=C sort | /usr/bin/cmp -s - ...`), so the step writes no file of its own
  under `$RUNNER_TEMP`, which the model session could have written; a tree it cannot read fails the
  pipeline under `pipefail` and so reaches the same runbook-step-10 line, never `set -e`'s bare exit.
  Its search for node's third global folder is the record step's, with `|| { echo "::error ...the
  upload action's tree could not be read: see runbook step 10"; exit 1; }` on its line, since the step
  sets no ERR trap. *Amended 2026-12-03 (issue #847's review findings; this search and the next are
  superseded by issue #847's follow-up round, below):* it runs the record step's
  search for a link at one of the named components of an `externals` directory (`externals` itself,
  `node*`, `bin`, `bin/node`, `lib`, `lib/node`) or a `bin/node` that is no regular file again, its
  failure handled on its line the same way, and refuses what it finds with the record step's line,
  since the session could have made such a link between the two steps; the release's `bin/npm`, `npx`
  and `corepack`, links into `lib/node_modules`, are deliberately not refused. `check.AuditWorkflow`
  refuses, in this step, a path under `$RUNNER_TEMP` in either spelling, the variable or its literal
  `/home/runner/work/_temp`, and, in this step and the record step, a `set +` line (or `shopt -u`),
  which would turn off the `pipefail` the one pipe and the `set -e` the ERR trap depend on, and any
  assignment of `libnode` but the pinned search, which would empty the refusal's last clause;
  `test/architecture` holds the check's fixture's two steps to the shipped workflow's, line by line,
  comments aside. What is checked: a file changed or removed, by its digest; an entry added, removed
  or retyped (a directory or a link in a file's place), by the sorted entry list; and no
  `node_modules` on the action's path or in node's global folders. What is not: the environment the
  action's node starts with (below), and anything node reads outside those paths that the runner
  itself does not put there.
- *Amended 2026-12-03 (issue #847, PR #851's follow-up round): the record and verify steps anchor the
  node on the runner root.* **Cause.** The maintainer's run 47057098879 (runner 2.338.2, image
  `ubuntu-24.04` 20261122.23.1) failed in the record step, which printed only `the upload action's
  digests miss its code or the runner's node`. The log shows no path, so the cause is inferred from
  the hosted image's layout, not observed: the hosted runner is installed in a versioned directory,
  `/home/runner/actions-runner/cached/2.338.2` (R, at depth 3), so its `bin/Runner.Worker` is at depth
  5 and its node at `.../cached/2.338.2/externals/node24/bin/node`, depth 7, four directories below
  R, and the `find /home/runner -maxdepth 6` search never reached it. The same depth limit made the `lib/node`
  search and the link search above vacuous on that layout: they checked nothing there. (`*` in `find
  -path` also matches `/`, so the loose patterns read nested `lib/node_modules/**/bin` directories as
  well.) Every `-maxdepth 6` search of `/home/runner`, `libnode` and `linkednode` above are replaced:
  - **The runner root R.** *(Superseded by issue #853, below: R is bound to the executing
    `Runner.Worker`.)* `find "/home/runner" -maxdepth 5 -path "/home/runner/work" -prune -o -path
    "/home/runner/*/bin/Runner.Worker" -type f -print` must find exactly one file; R is the directory
    above its `bin`. `work` is pruned, so a `bin/Runner.Worker` in the run's checkout and unpacked
    actions under `work/` is no second root, and `find` follows no link, so a linked `actions-runner`,
    `cached` or version directory leaves no root. The anchor is the runner's own `bin/Runner.Worker`,
    not a depth guess, so the older unversioned layout (`/home/runner/actions-runner/bin`) is found as
    well. R is trusted as the record step finds it: the anchor guards against the model session, not
    against a compromised step before the record step, and it does not bind R to the runner that
    executes the job (a cross-check against `/proc/$PPID/exe` stays a follow-up).
  - **The node set.** The nodes are every `R/externals/node*/bin/node`, by a glob anchored on R, and
    `R/externals/node24/bin/node` must be a regular file (the action's `runs.using` is `node24`). Each
    node is checked **before** it is digested: no component from `/home/runner` down to it is a
    symlink, nor its `lib` or `lib/node`; it is a regular file, and `readlink -f` gives its own path; and
    its `lib/node`, node's third global folder, does not exist. A FIFO in a node's place so never
    reaches `sha256sum`. The release's `bin/npm`, `bin/npx` and `bin/corepack` links are never examined.
    This closes the residual above (follow-up A of PR #851): a symlinked ancestor above `externals`
    (`externals`, the version directory, `cached`, `actions-runner`) is refused by name, or, for the
    three that hold `bin/Runner.Worker`, leaves no root.
  - **`node.paths`.** The record step digests the action's files and each node by the path the checks
    accepted into `/srv/audit/actions.sha256`, and writes R on the first line and each node after it to
    a second root-owned `0444` file, `/srv/audit/node.paths`. It then requires a digest line of the
    action's code and one of every node (`awk`, by the path in column 67, never a pipe into `grep -q`,
    which `pipefail` could fail on a closed pipe). The verify step reads `node.paths`, re-locates R and
    requires it to be `node.paths`' first line, requires the node set it finds under R to be the
    recorded list exactly, runs the same node checks on those recorded nodes, and only then runs the
    tree compare, `sha256sum --check --strict` and the `node_modules` refusal, which no longer carries
    a `libnode` clause. The tree compare reads no file's bytes, so it comes before the digest check: a
    FIFO in a file's place stops `sha256sum` at its open, and the compare refuses its type first.
    The tree's list holds each entry's type, path and, for a link, its target; since the record step
    refuses every link in the tree (above), no recorded link is left for the session to retarget, and
    a link it adds is an `l` entry the recorded list does not hold (issue #853, item 1). *Amended (issue
    #847, the round's last review and audit findings):* both steps list the entries NUL-terminated and
    sort them with `sort -z` (`-printf '%y %p %l\0' | LC_ALL=C sort -z`): with newline-terminated
    entries, a path or a link target that holds a newline printed two lines that passed for two
    recorded entries' lines. The verify step's `find`s (since issue #853 only its tree compare's,
    before the first `|`) send their own stderr to `/dev/null`: find's `Permission denied` line names a
    path the session chose, so the step's refusal line alone names the check. The record step keeps its
    stderr, since it runs before the session. The digest check runs as `/usr/bin/timeout
    --kill-after=5 60 /usr/bin/sha256sum --check --strict /srv/audit/actions.sha256`, so a FIFO swapped
    in after the tree compare costs a bounded wait and the check's own line, well inside the step's 5
    minutes: `timeout` is named by its absolute path, as `sha256sum` and `cmp` are, so no `PATH` lookup
    decides which one runs, and `--kill-after=5` sends SIGKILL 5 seconds after the SIGTERM, so a
    `sha256sum` that ignores SIGTERM still ends within 65 seconds. The record step also refuses every
    link in the action's tree (above), as two links can print the same entry. The record
    step's refusal of several roots renders their control characters as `?`, as every other refusal
    does.
  - **Diagnosable errors.** Every refusal of either step is one `::error title=Audit model::` line that
    names its check (the runner root, the runner node, the link check, the node global folder, the
    manifest, the node set), never a file's bytes or an environment value (runbook step 10 lists
    them). The record step, before the session, names the path or paths it found or missed - for the
    root, since issue #853, the executing worker's path or the link on it - each with its control
    characters replaced by `?`, so a name holding a newline cannot start a second workflow command.
    The verify step, after the session, when every path under `/home/runner` may be the session's,
    names only counts (the nodes it found and the nodes `node.paths` records) and paths
    `node.paths` records, or paths built from them: never a root or node the session could have
    named. Every path is quoted, so a path with a space stays one word.
  - `check.AuditWorkflow` pins both scripts line by line in the new shape and refuses the old one;
    `test/architecture` runs both steps, as the workflow ships them, under bash over a tree of the
    hosted runner's layout (the six shipped links, the nested `lib/node_modules`, the alpine nodes, a
    `work` decoy) and over each case the steps must refuse. Not adopted: a cross-check of the node the
    runner runs (`/proc/$PPID/exe`), an untested hypothesis, left as a follow-up (adopted for the
    runner root by issue #853, next).
- *Amended 2026-12-03 (issue #853, item 10; decided by the maintainer): the runner root is bound to the
  `Runner.Worker` that executes the step.* **Cause.** The maintainer's second manual run, 47118406605
  (main `c57cb410`), failed in the record step: `the runner root check found 2 bin/Runner.Worker files
  in /home/runner at depth 5 or less ... want 1`, the two being `.../cached/2.338.2/bin/Runner.Worker`
  and `.../cached/2.338.0/bin/Runner.Worker`: the hosted image keeps several cached runner versions, so
  no search of the tree can say which one runs the job, and "exactly one" refused every run. **The
  binding.** Both steps walk up from the step shell's parent (`$PPID`), at most ten processes, to the
  first whose `/proc/<pid>/exe` ends in `/bin/Runner.Worker`, reading each parent's pid from
  `/proc/<pid>/stat` after the comm's last `) `, so a comm that holds `) ` moves no field. The walk
  accepts the first `Runner.Worker` among those ten, not only `$PPID`: the step shell is expected to be
  a direct child of `Runner.Worker`, but requiring `$PPID` would fail the audit closed if the runner ever
  interposed a process; the session controls no step's ancestry, so a grand-ancestor cannot be the
  session's; and the bound keeps the walk finite. The worker
  must be `/home/runner/actions-runner/cached/<version>/bin/Runner.Worker`, `<version>` one path
  component that is no `.` or `..` and holds no control character, and the worker a regular file; R
  is that `<version>` directory; and no component from `/home/runner` down to R is a link.
  Each refusal is one `::error title=Audit model::` line ending `see runbook step 10`: no
  `Runner.Worker` among the ancestors (a gone or unreadable process ends the walk, which fails
  closed), one at another place, a link on its path, and, as before, no regular
  `R/externals/node24/bin/node`. The other cached versions are ignored: neither step reads them, so a
  second version is no refusal, and a session cannot offer one, since the kernel, not the tree, names
  the executing worker. The verify step binds R the same way and still requires it to be
  `node.paths`' first line, so a verify step another worker runs is refused. `/proc/<pid>/exe` is the
  worker's real path at the time of reading, so a link present when the walk runs, at `actions-runner`,
  `cached` or `<version>`, shows as a worker at another place, the place refusal: the link walk down
  from R cannot fire for it, and no behaviour case reaches that branch; it is kept, belt and braces, for
  a component swapped in after the exe path was read. The
  session can rename the directories on that path, so the verify step's binding refusals name the root
  `node.paths` records and never the path it found (issue #847's audit finding M1); the record step,
  before the session, names it, control characters as `?`. The ERR trap pair no longer wraps the root
  (the walk reads `/proc` only, each read with its own fallback). The older unversioned layout
  (`/home/runner/actions-runner/bin`) is refused, not found: the hosted image runs the cached one.
  `check.AuditWorkflow` pins the binding line by line in both steps and refuses any `find` for
  `bin/Runner.Worker`; `test/architecture` runs both steps under a copy of a `Runner.Worker` over trees
  with one, two and three cached versions, a decoy, a linked and a deeper `bin/Runner.Worker`, and
  refuses a step no worker runs, a worker elsewhere, and a link at `actions-runner`, `cached`, R or
  `externals` (item 12: the symlinked ancestor above `externals` is refused end to end).
- *Amended 2026-12-03 (issue #853, item 11): the window between the verify step and the upload, open,
  recorded.* A process the session left behind, if one outlived `--die-with-parent` and the sandbox,
  could still swap a file of the action's tree or a node between the verify step's last read and the
  upload's `node` reading it (time of check to time of use); every check the two steps make is a read
  of paths the runner's user can write, so no reordering of them closes it. What would close it: make
  those paths unwritable to the runner's user before the session, while sudo still works, so there is
  nothing left to swap. The record step would `sudo chown -R root:root` and `chmod -R a-w` the action's
  tree and each `R/externals/node*` and `sudo chattr +i` the directories whose entries name them
  (`/home/runner/work/_actions`, `_actions/actions`, `upload-artifact`, and `R/externals` with the
  version directory and `cached` above it), since an immutable inode cannot be renamed, unlinked or
  given a new entry even in a parent the user can write; the verify step would then also check owner,
  mode and the immutable flag (`lsattr -d`). Not adopted here: it changes what the runner itself may
  write under `actions-runner` and `_actions` during and after the job (its post-job cleanup, its
  `_diag` logs), which only a real run on the hosted image shows, and the window it closes needs an
  escape from the sandbox's write rules first, the residual admitted above. It is a candidate for a
  follow-up issue with a run on the hosted image first.
- *Amended 2026-12-04 (issue #867): the runner's own `externals` link is the one link allowed.*
  **Cause.** The first manual run after issue #853, 47290371264 (main `b4303cc3`), failed in the record
  step: `the link check found a link at /home/runner/actions-runner/cached/2.338.2/externals, on the path
  of the runner node .../externals/node20/bin/node`. On the hosted image `R/externals` is a link; `R/bin`
  is not (`/proc/<pid>/exe` resolved to `.../2.338.2/bin/Runner.Worker`), and the runner-root walk found
  no link from R up to `/home/runner`. **The layout as known.** The public sources do not lay out
  `cached/<version>/`: actions/runner-images installs no runner and names only the closed-source
  `runner-provisioner`
  ([configure-system.sh L43 at `019926a6`](https://github.com/actions/runner-images/blob/019926a6599fc2a2d86d8a85b0ab85e507b1923f/images/ubuntu/scripts/build/configure-system.sh#L43)),
  and nothing in actions/runner names `cached`. The one public code that makes `externals` a link is
  the runner's self-update: it copies a version to `<root>/externals.<version>`
  ([SelfUpdaterV2.cs L430-L440 at `59540b3e`](https://github.com/actions/runner/blob/59540b3eb0fc69115cf94026fb3e68786b49af02/src/Runner.Listener/SelfUpdaterV2.cs#L430-L440))
  and links `ln -s "$rootfolder/externals.$downloadrunnerversion" "$rootfolder/externals"`
  ([update.sh.template L115 at `59540b3e`](https://github.com/actions/runner/blob/59540b3eb0fc69115cf94026fb3e68786b49af02/src/Misc/layoutbin/update.sh.template#L115)).
  The runner builds each node's path from `<root>/externals` without resolving it
  ([NodeScriptActionHandler.cs L129 at `59540b3e`](https://github.com/actions/runner/blob/59540b3eb0fc69115cf94026fb3e68786b49af02/src/Runner.Worker/Handlers/NodeScriptActionHandler.cs#L129)).
  Whether the provisioner writes the same target is not public. **The rule** (both steps, before any
  node is read): `R/externals` may be a link only when its target, resolved with `readlink -f`, is
  `R/externals.<version>`, `<version>` non-empty, one component of `[0-9A-Za-z._-]` and not all dots;
  the link's own text (`readlink`, absolute or relative to R, one trailing `/` stripped, since
  `readlink -f` strips it too) names that target directly, so a chain of links, or a target that is
  itself a link, is refused, and so are other spellings of the same path (a `./` prefix, a second
  trailing `/`); and the target is a directory. The rule's
  `[ -L "${target}" ]` clause only catches a target swapped for a link between the two `readlink`
  reads: `readlink -f` resolves every link, so outside such a race a target that is a link shows as
  text and target naming different paths. Every other link stays refused as
  issues #847 and #853 left it (`node*`, `bin`, `node`, `lib`, `lib/node`, R and its ancestors, the
  action's tree): this narrows, for `externals` alone, issue #853 item 12's sentence above that a link at
  `externals` is refused end to end. Each refusal of the externals link is one
  `::error title=Audit model::` line that ends `see runbook step 10`. The record step's, before the
  session, prints `R/externals`, the link's text and its resolved target, control characters and `%`
  as `?`. The control characters' replacement keeps the refusal one line: the runner splits a step's
  output into lines before it un-escapes a workflow command, so that alone keeps a name from starting
  a second command. The `%` replacement stops a `%0A` in a name, which GitHub un-escapes in the
  annotation's text, from breaking that text over lines. The verify step's, after the session, prints only `<R0>/externals` and
  `<R0>/externals.<version>`, `<R0>` the root `node.paths` records, never the link's text or target,
  which the session may have chosen (issue #847's audit finding M1). After the rule every later read
  uses the resolved real path
  `R/externals.<version>/...`: the node24 requirement, the node glob, the link walks, the `readlink -f`
  and lib checks, `/srv/audit/actions.sha256` and `/srv/audit/node.paths`. The verify step applies the
  same rule and then requires the resolved directory's `node24/bin/node` to be a line of `node.paths`
  (the record step always records node24), so a link the session retargeted, even at a directory the
  rule allows, or a real directory the session left in the link's place, is refused before the node set
  is compared, in a line that names `externals directory` and the recorded root alone. **Goal
  unchanged:** no process of the model session can swap the
  node or the upload action's code between the two steps without the verify step refusing: the paths
  the digests cover are real paths, the verify step reads the same ones, and a retargeted link fails
  before any digest. **What remains:** the next manual run shows the real target. If it is
  `R/externals.<version>` the step passes; if the provisioner links elsewhere (a directory shared
  between cached versions, a path under `/opt`), the step refuses and its line prints the link's text and
  target, and a follow-up decides whether that target can be allowed. The upload runs
  `R/externals/node24/bin/node` through the link, unresolved
  ([NodeScriptActionHandler.cs L129 at `59540b3e`](https://github.com/actions/runner/blob/59540b3eb0fc69115cf94026fb3e68786b49af02/src/Runner.Worker/Handlers/NodeScriptActionHandler.cs#L129)),
  so issue #863's immutability must hold the link's own directory entry (its parent's entry, or the
  link itself with `chattr +i` or an `-h`-aware lock) as well as `R/externals.<version>`; the window
  from the verify step to the upload stays the open item of issue #853 item 11 (closed by the
  2026-12-05 amendment below, issue #863). `check.AuditWorkflow`
  pins the rule's lines in both steps, each step's own refusal, and the verify step's recorded-directory
  branch; `test/architecture` runs both steps over the self-update's absolute link and a relative one,
  and over every refused shape (a target elsewhere or outside `/home/runner`, a sibling of another
  name, a nested directory, a dangling link, a text naming a directory that is not there, a regular
  file, a chain, a target that is itself a link, a version of nothing, of dots, with a space, a newline
  or a `%`, a link retargeted after the record step, a real directory left in the link's place, and a
  link to a directory the record step never recorded), and holds the verify step's lines to no path the
  session chose.
- *Amended 2026-12-04 (issue #869): the externals link into the runner image's own cache.*
  **Cause.** The next run after issue #867, 47330181727, failed in the record step, as that amendment
  foresaw: `the link check found the externals link /home/runner/actions-runner/cached/2.338.2/externals
  with the text /opt/runner-cache/externals, resolving to /opt/runner-cache/externals`. The hosted image
  links `R/externals` into its own cache directory, not to `R/externals.<version>`. **The rule**, both
  steps, beside issue #867's (which stays): `R/externals` may also be a link whose `readlink -f` target
  is a directory below `/opt/runner-cache/`, the prefix compared with its slash, so `/opt/runner-cache`
  itself and a lookalike such as `/opt/runner-cache-evil` are refused; the link's text names that
  target directly and the target is no link, as issue #867's rule has it (no chain); the target is
  root-owned (uid `0`) and writable by neither group nor world (no bit of `022`). **The fail-closed
  read.** The owner and the mode come from one `stat -c '%u %a'`, read only once the target is a
  directory (so a dangling link draws the rule's one line, never `set -e`'s bare exit); a `stat` that
  fails leaves both empty, which the rule refuses at the owner, since an empty owner is no uid `0`; the
  rule also refuses an empty mode, or one that is not octal digits, before
  it tests the mode's `022` bits in shell arithmetic. It replaces a `find -perm /022` clause, which
  passed when `find` itself failed (review finding 2, audit finding S1). **The cache directory check.**
  The cache directory and every directory between it and the target, walked from the target's parent up
  to and including `/opt/runner-cache`, must each be no link, owned by uid `0` and writable by neither
  group nor world, each read as the target is, by one `stat -c '%u %a'` whose failure leaves the owner
  and the mode empty and so refuses; otherwise the step stops on `the cache directory check found ...`,
  and the record step's refusal names the directory with the owner and the mode it read (review round
  2, findings 1 and 4). Without it a runner able to write `/opt/runner-cache` could rename a
  root-owned target in place and put another directory at the path (review finding 3). **The target
  line.** The record step prints `the externals target <D>: owner <uid>, mode <octal>`, `<D>` with
  control characters and `%` as `?`, on a plain line before the cache directory check and the rule, so a
  refusal of a cache target for its owner or its mode shows both in the same run (review finding 1); the
  verify step prints no such line and sends `stat`'s errors, which could name the session's target, to
  `/dev/null` (audit finding N2). The node link walk, which climbed only while the path
  was below `/home/runner`, also climbs while it is below the resolved externals directory, so a link on
  any component from that directory down to `node*/bin/node` is refused by the walk's existing line,
  naming the link's exact path; a link there is also refused by the node's `readlink -f` check (the
  node is not its own real path), so the two are defence in depth, and the tests pin the walk's own line.
  Every other target stays refused. The nodes are digested and recorded by their resolved real paths,
  `/opt/runner-cache/.../node*/bin/node`, as issue #867 has it, and the verify step's requirement that
  the resolved directory's `node24/bin/node` be a line of `node.paths` refuses a link retargeted after
  the record step to another cache directory, even one the rule allows. The record step's refusal now
  names both accepted layouts, its text and target still with control characters and `%` as `?`; the
  verify step's names both layouts by the recorded root and the prefix alone. **The log line.** The
  record step prints, for each node it accepted, one plain line (no workflow command): `the runner node
  <N>: owner <uid> (<user>), mode <octal> (<symbolic>)`, from `stat`, control characters as `?`, so the
  next change of the image's layout, or a node the runner's user could write, is read from one run.
  **Why this rule and not a wider one.** The alternative was to accept any target as long as every
  resolved node is root-owned, unwritable by the runner's user and recorded. It was not taken: it widens
  the set of trusted directories to anything the image, or a later image, points the link at, and moves
  the decision from a reviewed path to a property read at run time; the prefix keeps the trusted set to
  the image's own cache, where a new location fails closed in one line and gets its own review, as
  issue #867's did. The owner and mode clauses keep a cache directory the runner's user could write, or
  a session could have replaced, from being trusted by its path alone. **What remains.** `/opt`, above
  the cache directory, is not checked (checked since the second 2026-12-05 amendment below, issue
  #882). A link retargeted to another directory between the two steps is
  refused by the verify step's recorded-directory check; a directory swapped at the same recorded path is
  caught by the digests only, and now, when the swap needs a write to the cache directory or a directory
  between it and the target, also by the cache directory check, which the verify step repeats. The
  window from the verify step to the upload stays issue #853 item 11's, with issue #863's immutability
  now to cover the cache directory as well (closed by the 2026-12-05 amendment below, issue #863).
  `check.AuditWorkflow` pins the new lines of both steps (the
  prefix, the one read of the owner and the mode and its split, the rule's clauses with the empty-mode
  refusal, the cache directory check and its refusal, the walk's climb below the resolved directory, the
  record step's target line and per-node line); `test/architecture` runs both steps over the image's
  layout and a version directory's externals below the prefix, and over each refused shape (a lookalike
  prefix, the prefix's own directory, a target outside both layouts, a group- or world-writable target,
  one another uid owns, a target whose owner and mode cannot be read or whose mode reads empty, a
  group- or world-writable cache directory or one another uid owns, a group-writable directory between
  it and the target, a target that is a link or reached through one, a link at `node24` or its `bin`
  below the target, and a link retargeted to another cache directory after the record step).
- *Amended 2026-12-05 (issue #863): the upload action's tree and the runner's node made immutable
  before the session.* This adopts what issue #853 item 11's amendment recorded and left open. **The
  step.** A new model-free step, `Make the upload action's tree and the runner's node immutable`, runs
  after the record step (before it since the second 2026-12-05 amendment below, which also gives it its
  own resolution) and before `Stop Docker and remove the runner user's sudo rule`, while sudo
  still works and before the session (`timeout-minutes: 5`; the model job's steps now add up to 200
  minutes, its 5 minutes of set-up and post steps make 205, and the job's `timeout-minutes` is raised to
  210, leaving 5 minutes over). It resolves nothing itself: it reads the runner root R and every
  node from the root-owned `/srv/audit/node.paths` the record step installed (R on the first line, each
  node's resolved real path after it), since a second resolution would be a second rule to hold. That
  read is sound because `/srv/audit` is root's `0755` and `node.paths` root's `0444`, so the runner's
  user can neither rewrite nor replace it, and no step between the record step and this one runs a
  session. **What
  it locks.** The trees, made root-owned and read-only (`sudo /usr/bin/chown -R root:root` and `sudo
  /usr/bin/chmod -R a-w`): the upload action's tree `/home/runner/work/_actions/actions/upload-artifact`,
  which the record step digests, and each node's directory (`.../node*`, the recorded path without
  `/bin/node`). The directories whose entries name those trees, made immutable (`sudo /usr/bin/chattr
  +i`): `/home/runner/work`, `_actions`, `_actions/actions` and `upload-artifact` for the action, and,
  for the nodes, the resolved externals directory (since issue #869 `/opt/runner-cache/externals` on
  the hosted image), R, R's parent (`cached`) and `/home/runner/actions-runner`. **Why the flag goes on
  the parents.** A read-only,
  root-owned tree can still be renamed away or replaced as a whole through a directory entry the
  runner's user may write; an immutable inode can be neither renamed nor unlinked, and an immutable
  directory takes no new entry and loses none, so with `+i` on each directory along the way neither the
  trees nor the `R/externals` link can be swapped. A tree's own `+i` would leave its parent writable,
  which is why the flag sits on the parents and not on the trees alone (`upload-artifact` is both a
  tree and a parent). **The guards.** chown, chmod, chattr
  and lsattr run by their absolute paths, as the job's other tools do; each sudo call is an `if !`
  guard with its own `::error title=Audit model::the immutability check could not ...` line, so a
  failure on the hosted image is that check's line, naming runbook step 10, and never a tool's stderr
  under `set -e`. Each tree prints `the immutable tree <T>: owner <uid> (<user>), mode <octal>
  (<symbolic>)` and each directory `the immutable directory <D>: owner ..., mode ..., flags <lsattr
  flags>`, every path with control characters and `%` as `?`, so the first hosted run shows what the
  step set. **The verify step** now also checks, after the node checks and before the tree compare,
  that every entry of the action's tree and of each node's directory is `root:root` and that no entry
  but a link has a write bit (`find "${tree}" \( -not -user root -o -not -group root -o \( -not -type l
  -perm /222 \) \)`), printing the offenders on one line with control characters and `%` as `?`, and
  that each of the eight directories carries the `i` flag (`/usr/bin/lsattr -d`); either difference is one
  `::error` line that fails the step before the upload action's code runs. **Why links are left out of
  the mode test.** `find` without `-L` reads a link's own mode, which is always `0777` and which `chmod
  -R a-w` cannot change; the node directories ship `bin/npm`, `bin/npx` and `bin/corepack` as links, so a
  mode test over links would fail every hosted run. A link is still held by the owner test: `chown -R`
  without `-L` or `-H` traverses physically and changes the link itself, so every link of a tree is
  `root:root` after the step, and the argument that drops the mode test for links does not drop the
  owner test. Its target, if inside a tree, is held by that target's own entry; a link added or retargeted is the tree compare's
  and the node checks' (issues #847, #867). **Why `/opt/runner-cache` itself is not locked.** The
  externals directory below it is immutable, so it cannot be renamed or unlinked through
  `/opt/runner-cache` whatever that directory's mode; issue #869's cache directory check already
  requires `/opt/runner-cache` and every directory down to the target to be root-owned and writable by
  neither group nor world, in both steps, so the runner's user can add no entry there either; and the
  image's other tooling owns that directory, so a flag on it would reach beyond what the upload runs.
  That reasoning holds for `/opt` because `/opt` and `/opt/runner-cache` are root-owned, so the
  runner's user can rename neither. It does not hold for `/home/runner/work` and
  `/home/runner/actions-runner` (the directory above `cached`): both are the runner's user's own, in
  the runner's user's writable `/home/runner`, so a process the session leaves behind could rename
  either after the verify step and plant a new tree at the old path, which the Worker resolves by
  string. Both are therefore locked as well: an inode with the `i` flag cannot be renamed, and `/home`
  is root's, so `/home/runner` itself cannot be renamed either. The externals lock rests on the same
  premise for `/opt`: it holds only while the runner's user cannot rename `/opt/runner-cache`, that is
  while `/opt` stays root-owned and writable by neither group nor world (amended by issue #901,
  below: the hosted image leaves `/opt` 777, and the lock now takes its group and world write bits off),
  which is the open question of `/opt` this amendment names and does not check. **What it
  closes.** The time-of-check-to-time-of-use window on those trees from the verify step to the upload
  (issue #853 item 11): after this step the session, running as the runner's user with no sudo, finds
  nothing of those trees it may write, rename or unlink, so no file of those trees can be swapped. It
  does not close the upload step's other inputs: a file command a leftover process writes into the
  runner's file-command directory (`_temp/_runner_file_commands`, a `NODE_OPTIONS` line in
  `GITHUB_ENV`, say; review S4 above) and the `PATH` residual of a cancelled or timed-out model step,
  which gets no repair (issue #627, comment item 6), still bound the upload step. **On every bump of
  `actions/upload-artifact`**, re-check that it still runs no `post:` step: a post step would run from
  the immutable tree after the session, outside the verify step's reach. `check.AuditWorkflow` pins the step's script line by line, its
  place between the record step and the sudo removal, and the verify step's new block; it refuses any
  `chattr` and any `chmod` that gives a write bit back (`+w`, `=w` or an octal mode) in the steps after
  it (the sudo removal, the sandbox and the encrypt step; the verify step's script is pinned whole).
  **The first hosted run is the confirmation** issue #863's "First" item asks for: the runner may write
  a new entry directly in `/home/runner/work` or `/home/runner/actions-runner`, or under `_actions`, R
  or `cached`, during or after the job (its post-job cleanup, its `_diag` logs, a `.completed` marker),
  which only a run on the hosted image shows; the existing `_temp`, workspace and `_diag` directories
  stay writable, since the flag on a directory does not reach its subdirectories. It is the maintainer's first manual
  run after the merge, read as runbook step 10 describes; a failure there (`Operation not permitted`, or
  an `immutability check` `::error` line) comes back as an amendment, not a silent revert. **Whether
  the tools are there.** The runner-images documentation of the Ubuntu 24.04 image neither lists
  `chattr` and `lsattr` nor rules them out; they come from e2fsprogs, a required package of every Ubuntu
  base system, so they are expected at `/usr/bin`. Nothing offline confirms it: the step's guards are
  the evidence on the first run, where a missing tool or a filesystem without the flag is the
  `could not set the i flag` or `could not read the flags` line, before the session starts.
- *Amended 2026-12-05, second (issues #863 and #882): the lock before the record step, its own
  resolution, `%` in the node link walk and `/opt` in the cache directory check.* **Cause.** Audit run
  47506680929, on main `ef4e9e61`, stopped in the record step: `the externals target
  /opt/runner-cache/externals: owner 1001, mode 777`. On the hosted image the runner cache is owned by
  the runner's user and writable by everyone, so issue #869's owner and mode rule refuses it, and the
  immutable step of the amendment above, placed after the record step, never ran. Locking after
  recording cannot pass on that image. **The order.** The immutable step now runs before `Record the
  upload action's digests`, still after the checkout copy and while sudo works; `check.AuditWorkflow`
  pins it there (the step list's order), and `test/architecture` holds the shipped workflow to the lock
  before the record step. This supersedes the amendment above's "runs after the record step", "its
  place between the record step and the sudo removal", "It resolves nothing itself" and "a second
  resolution would be a second rule to hold". **Its own resolution.** `/srv/audit/node.paths`
  is the record step's output, so the lock step can no longer read it, and it resolves what it locks
  itself, with the record step's binding: the `/proc/<pid>/exe` walk up to ten ancestors to the
  `Runner.Worker` that executes the step, `<version>` one directory below `cached` (empty, a `/`, `.`,
  `..` or a control character refused), no link from `/home/runner` down to R; then `R/externals`, or,
  when it is a link, its `readlink -f` target, which the link's text (one trailing `/` stripped) must
  name directly, as the record step's `direct != target` rule wants, which must be a directory and no
  link, and either `R/externals.<version>` (`<version>` of `[0-9A-Za-z._-]`, not all dots) or below
  `/opt/runner-cache/`. The amendment above rejected a second resolution as "a second rule to hold";
  the order leaves no other source, and the lock step holds only what it needs to aim its `sudo` calls
  at the right paths. **It refuses before it changes anything.** Every layout the lock validates is
  refused first, before its first `sudo` call (issue #863's review rounds 2 and 3): a chained externals link (`direct != target`); in the cache layout, a `/opt`
  that is a link, not root's or writable by group or world, read with the record step's own `stat -c
  '%u %a'` and rule, since the chain the step locks hangs from it (amended by issue #901, below: the
  write bits are no longer refused here, the lock takes them off); no regular file at
  `<externals>/node24/bin/node`, the node the upload action runs on, as the record step refuses it; a
  `node*/bin/node` that is no regular file (which includes a pattern that matches nothing); and a tree
  it locks, the upload action's or a `node*` directory, that is a link or no directory (`chown -R` and
  `chmod -R` follow a link given as their argument, and a missing tree is one the record step cannot
  read). It validates every tree first and only then changes the cache chain and the trees, so a run
  it refuses leaves the runner as it found it, apart from a tool that fails during the changes and the
  race-only guards below (since issue #901, a refusal at `/opt`'s read after its `chmod`, or later,
  also leaves `/opt` without its group and world write bits). The record step's checks of the trees'
  contents (a node that is not its own `readlink -f` path, `lib` or `lib/node` a link or a `lib/node`
  global folder, a link inside the upload action's tree or on a runner node's path from `/home/runner`
  down to it, a `node_modules` on the action's path) follow the lock, which has by then only tightened
  what it would lock anyway (the trees root-owned and read-only, `i` on the parents, in the cache
  layout the cache chain root's without group or world write), so a run that fails on those leaves the
  trees and, in the cache layout, the cache chain locked, nothing else changed. Each refusal is its
  own `the immutability check ...` line naming runbook step 10. It still does not judge the tree:
  **the record step keeps its own, independent resolution and every check** (ancestor binding, link
  walks, the externals rule, owner, mode, the cache directory check, the node checks), none relaxed;
  it now finds a tree the lock step made root's. **What the lock adds.** In the cache layout, the
  externals target and every directory above it up to and including `/opt/runner-cache` are made
  `root:root` and writable by neither group nor world, each directory alone (`sudo /usr/bin/chown -h
  root:root`, which never follows a link of the directory's name, and `sudo /usr/bin/chmod go-w`,
  never `-R`, so nothing else in the image's cache changes), a link among them refused before its
  `chown`, and each directory read again after its `chmod` and refused if it is then a link or no
  directory; each prints `the root-owned directory <D>: owner ..., mode ...`. Every
  chain entry comes out of `readlink -f`, so the guard before the `chown` and the read after the
  `chmod`, like the `-L` clause on the externals target, catch a race alone: no test can time one,
  and the workflow's comment says so, so a later round does not drop them for want of a test row. The
  trees (`chown -R root:root`, now `chmod -R a-w,go+rX`, so a tree entry the image left readable only
  by its owner stays readable and searchable by the record and verify steps, which run as the runner's
  user; no write bit is given back) and the immutable parents (`chattr +i`) are the amendment above's,
  the node directories now found as `<externals>/node*/bin/node`. The release layouts get no directory lock beyond the
  amendment above's: their externals directory already carries the `i` flag. This supersedes the
  amendment above's "Why `/opt/runner-cache` itself is not locked": the image leaves it writable, so
  the premise that the cache check already held it root's was false on the hosted image. Every refusal
  of the lock step is one `::error title=Audit model::the immutability check ...` line with every path's
  control characters and `%` as `?`. **`%` in every path (issue #882, a).** The node link walk's
  two refusals, `... found a link at <P>, on the path of the runner node <N>` and `..., beside the
  runner node <N>`, in the record and the verify step, now render `<P>` with `${part//[[:cntrl:]%]/?}`
  and `<N>` with `shown="${node//[[:cntrl:]%]/?}"`, and so does every other path the lock, record and
  verify steps print: the runner root refusals' worker and link, the root `/srv/audit/node.paths`
  records, which the verify step's seven refusals that name it print only as `rootshown`, rendered once
  from `root="${recorded%%"${nl}"*}"` (issue #863's review round 3), the `node24` line, the node's plain
  owner and mode line, the action tree's links, the manifest check's node, and its list of the
  action's entries (`tr '[:cntrl:]%' '?'`). A `%0A` in a path is then no line break in the
  annotation's text, and `test/architecture` refuses any rendering of the control characters alone in
  those three steps.
  **`/opt` in the cache directory check (issue #882, b).** The check walks from the target's parent up
  to and including `/opt` (the walk's arm `"/opt/runner-cache"|"/opt/runner-cache"/*`), and refuses
  `/opt` as it refuses the cache directory: a link, an owner other than uid `0`, a group or world write
  bit, or an owner and mode that cannot be read, in both steps, by the check's line, which names
  `/opt` itself (`on the way from /opt down to the externals target`, `between /opt and the externals
  directory below /opt/runner-cache/`), so a refusal of `/opt` names a range it is part of. This
  closes the "What remains: `/opt` is not checked" of issue #869's amendment and the "open question of
  `/opt`" of the amendment above. The lock step does not change `/opt` (amended by issue #901, below:
  the lock takes its group and world write bits off and its own re-read refuses a `/opt` that is
  still a link, not root's, or writable by group or world; only such a `/opt` changed after that
  re-read fails the record step's check in one line, for review).
  **What remains.** The next manual run is the confirmation, as before; the order change also means
  the record step reads the trees after the `chown`, which changes no digest (owners and modes are not
  digested).
  **Amended 2026-12-05 (issue #901): the lock step takes the write bits off `/opt`.** *Cause.* The
  premise above, that the stock image leaves `/opt` root's and `0755`, is false on GitHub's hosted
  ubuntu-24.04 runner: run 47559443539 found `/opt` with owner `0` and mode `777`, and the lock step,
  which since PR #885 refused a group- or world-writable `/opt` before any `sudo` call, stopped every
  run before the model session. *Decision.* Before any `sudo` call the lock step still refuses, in the
  cache layout, a `/opt` that is a link, not owned by uid `0` or of a mode it cannot read as octal, but
  no longer for its group and world write bits. In its locking part, when the cache layout is in use
  and before the cache chain, it runs `sudo /usr/bin/chmod go-w -- /opt` under the guard that names
  the immutability check (never a `chown`: `/opt` must already be root's), reads `/opt` again with the
  same `stat -c '%u %a'` and refuses it whole (a link, another owner, an unreadable mode or a group or
  world write bit still there), then prints `the root-owned directory /opt: owner ..., mode ...` as it
  attests each chain directory. The record and verify steps keep their `/opt` checks unchanged: they
  run after the lock step and now see `/opt` without group or world write, so a refusal there means
  something changed `/opt` after the lock. Taking the bits off `/opt` is a change to the runner, not
  to anything the audit reads; the VM is discarded after the job. *Accepted window.* The step still
  validates first (the externals link, `node24`, the trees, the cache chain) while `/opt` is
  world-writable, and only then takes the bits off; the order is kept on purpose, since a run refused
  before the changes leaves the runner as found, every step before the lock is pinned, trusted code,
  the model session runs only after the `chmod` and the sudo removal, and `/` is root's, so `/opt`
  itself cannot be swapped. `check.AuditWorkflow` pins the new lines; a step cut short at its end now
  names the pinned line after its last, and one that drops a block names that block's first line.

`check.AuditWorkflow` holds both steps, their order and their commands (the node search as the shipped
line whole), and `test/architecture` holds the real workflow to one `uses:` in the model job, the pinned
upload, last, after the verify step. The residual: a process that outlives the CLI could change a file in
the gap between the check and the action's start (time of check to time of use), or write a file command
into `$GITHUB_ENV` after the launcher's after-digest (an `LD_PRELOAD` or a `NODE_OPTIONS` line, say),
which the runner applies to the verify and the upload steps (review S4). The first half is closed for
the upload action's tree and the runner's node directories by the 2026-12-05 amendment above (issue
#863): they are immutable before the session, so no file of them can be swapped after the check. The
file-command half stays the outliving-process residual above, admitted, bounded by `--die-with-parent`
and the VM's discard. Its reach is narrow: `ACTIONS_RUNTIME_TOKEN` is scoped to this
run's artifacts and cache, and item 14 keeps every workflow off the Actions cache, so the token's cache
scope reaches nothing a later run restores.

**The `setup-go` cache (issue #627, item 3): adopted.** *Decided by the maintainer 2026-12-02.* A
mutable Go build cache must not feed `govulncheck` and `gosec`: that was the auditor's argument, since a
poisoned build cache on `main` could hide a finding or change a test result. `release.yml` already
sets `cache: false` for a reason of its own (state from the test job or CI must not reach a release
build), which the same reading of a mutable cache serves. `ci.yml`'s test job and `security.yml`'s
`govulncheck` and `codeql` jobs now set `cache: false` on their setup-go steps. ci.yml's `lint-target`
job already ran setup-go with `cache: false` and `golangci-lint-action` with `skip-cache: true`, and
`govulncheck` and `codeql` now set `cache: false`, so no job of any workflow restores an Actions cache
today (`github/codeql-action` reads no cache: it leaves dependency caching off when
`dependency-caching` is unset (`src/caching-utils.ts`); *amended 2026-12-02, issue #813 item 14:*
`security.yml`'s `github/codeql-action/init` step, pinned at
`915412ff23e8b7659517e607487dbeae018f2934` (v4.39.5), now sets `dependency-caching: false` explicitly,
since a default is the action's to change at any release, and no workflow may use `actions/cache` or its
`restore` and `save` subactions, both held by `TestEveryWorkflowTurnsTheGoCacheOff`, whose backstop
counts the action's mentions with the one `mentions` helper, the `@` and the `/` forms alike, case
folded, pinned by `TestWorkflowMentions`): the setting
outside the scanning jobs is
defence in depth, so that no entry is saved that a scanning job could restore if its own cache were
ever turned on. *Amended 2026-12-02 (issue #627, item 3, test round):* the rule is held over
**every workflow**, not over the workflows that run a Go security scanner. The Actions cache is shared
by every workflow on a ref, and setup-go's cache key names only the runner's OS and architecture, the
Go release and `go.sum`, so any workflow's entry is one a scan with its cache on would restore; and a
detector of scanning workflows missed scans run indirectly (a script, another make target that comes
to depend on `lint` or `vuln`, a composite action or a local reusable workflow). `test/architecture`'s
`TestEveryWorkflowTurnsTheGoCacheOff` holds every `actions/setup-go` step of every workflow under
`.github/workflows` to `cache: false` and every `golangci/golangci-lint-action` step to
`skip-cache: true`, reading action names and input keys without regard to case (GitHub resolves an
action's owner and repository case-insensitively, and inputs are case-insensitive, so a case variant
of the input is a gap), and counts each action's mentions in a workflow, case folded and a comment
naming the action included, against the steps its reader recognised, so a step the reader cannot read
fails the check rather than slipping by (the mention count is `mentions`, pinned by
`TestWorkflowMentions`); `TestGoCacheGaps` pins that reader on fixtures, for every
workflow and for `release.yml`, which `TestReleaseWorkflowDisablesTheGoCache` holds. *Trade-off
accepted:*
the reviewer's cost argument against it stands: `ci.yml` and `security.yml` neither run the audit nor
hold its secrets; Actions scopes a pull request's caches to its ref, so `main` and the scheduled audit
cannot restore a pull request's cache; the jobs that lose their cache are slower on every run; and the
rule is a repository-wide decision rather than a rider on this fix, which the maintainer took as one.

**The CLI's result element, the downloads' retries and the install's deadline (issue #813, items 9,
11 and 12; amended 2026-12-02).**

- *Item 9, kept as it is.* The launcher still reads the CLI's result element (`cliResult`) and picks the
  last such line (`isResultElement`) through `encoding/json` structs, with key folding, and does not walk
  it strictly as the judge walks the transcript. The reason: the transcript's strict walk guards what
  the judge decides from - which calls ran, with what input - where a folded key could hide a call. The
  result element decides nothing of the kind. Its keys are the CLI's own, written by its JSON
  serialiser, and the model reaches only the `result` string's value, which that serialiser escapes,
  so no model output can add a key beside it. Its text is then checked on its own terms: the
  audit's strict result check (`MaxResult`, the depth cap, no canary) and the publish core's vocabulary
  and scans. A strict walk would refuse nothing the model can write.
- *Item 11, no retry.* `--retry 2 --retry-max-time 60` on the checks job's seven downloads would add
  their retry budget, 420 seconds, to the download step's worst case, which then needs about 34 minutes.
  The checks job's step timeouts already add up to 348 of its 355 minutes, and GitHub ends a job at
  360. No step can grow by that much without another one shrinking. A CDN reset fails the run, and it
  fails closed, so the run is simply repeated. The curl budget test (`test/devenv/workflowcurl_test.go`)
  is unchanged.
- *Item 12, in part.* The download step's `go install` of govulncheck runs under `timeout 3m` and fails
  with a message of its own; with it, the step's worst case is 1,440 of its 1,500 seconds. Its
  `go list -m` read of `go.mod`'s go line keeps its shape: `TestAuditGovulncheckGoModReadFailsTheStepClearly`
  runs that fragment and admits only its exact lines, so a deadline there needs that test changed first.

**`tools/` in the layout (comment item 9) and its write check (comment item 7).** `CheckLayout` holds
`/srv/audit/tools` (the layout table above): no write bit, exactly `age`, `auditrun` and `auditpublish`,
each a regular file without a write bit, a presence rule as well as the extra-name rule; its owner,
root, is the hardening step's `stat`, as for `bin/`. `check.AuditWorkflow`'s rule for the lines of the
model job that name `/srv/audit/tools` is now an **allow list**: the directory's creation, the three
installs, the four pinned runs of its tools (the artifact check, the decrypt, the model step and the
encrypt, each naming the directory once) and the hardening step's two `stat` lines; every other line
that names it is refused, whatever its verb (`tar -C`, `unzip -d`, `dd of=`, `rsync`, `sed -i`,
`truncate`, `sh -c`, a `cd` there). It is a drift guard against an author: the directory is root 0555
and sudo is gone before the session. The four pinned runs may hold `${NAME}` expansions but no `$(`:
a command substitution in an allowed line is refused, so a path built in pieces cannot be written from
one. A write through a variable that holds the path, an indirect run (`x=age; "$x"`), a relative write
after a `cd /srv/audit` (`rm tools/age`; the `cd` names no `/srv/audit/tools`) and a path that spells
the directory another way (`/srv//audit/tools`, `/srv/audit/./tools`) stay outside what a line-based
reader sees.

### The workflow (milestone 2, PR 5b, amended 2026-11-24)

PR 5b adds `.github/workflows/scheduled-security-audit.yml` and `check.AuditWorkflow`, which
`test/architecture`'s `TestScheduledSecurityAuditWorkflow` holds it to; PR 5c completes the checks job.
The frame is the one Decision's sections above give: `workflow_dispatch` with no inputs as the only
trigger until milestone 3, the guard condition verbatim in every job's `if:` and in the concurrency
group, `permissions: {}` at the top, the `security-audit` environment, `runs-on: ubuntu-24.04` and every
checkout of `github.sha` with `persist-credentials: false` and no sparse checkout (the model job fetches
`github.sha` with `/usr/bin/git` instead, issue #627).

**The check.** Each job's steps are a closed list, recognised by name and held in order, with the
commands each step's script must run: a step that is missing, out of order or not on the list is
reported by name; the hardening step's place before the model step and the App token step's in the
publish job alone are held this way. Every step is required, the model job's `Read the Claude Code pin`
too, the step `test/lint`'s install check wants before the install step (`id: claude-code-pin`). Only
`actions/checkout`, `actions/upload-artifact` and `actions/create-github-app-token` run, each pinned by
commit with a version comment. Every reference to a secret, a variable, `github.token` or the App token's
output is refused on any line but the one its step's spec allows, comments included; `secrets[`,
`toJSON(secrets)`, `secrets: inherit`, `set -x`, a `${{ }}` in a script, a path under `/tmp` or `/run`, a
job output and `actions/cache` are refused anywhere. The raw lines also hold the model job free of every
check and container command, so a document the YAML reader refuses still draws the message that names it.

Review round 1 (2026-11-24) widened the check: a step's spec may also name commands its script must not
run (comments aside) and commands it must run in a given order, and every copy of a `*_VERSION` or
`*_SHA256` pin in the file must hold the first copy's value, since Renovate moves them together and a
copy that differs is a hand edit that moved one alone.

Review round 2 (2026-11-24): **a comment is no command.** The commands a step must run, must not run and
must run in order are all matched against its script with every whole comment line (a line whose first
non-blank character is `#`) taken out, so a guard commented out (`# --deny-self-hosted-runners`, the
zip's `sha256sum --check --strict`, `-result-out`) is a guard missing, and a commented copy of a command
above the real one cannot satisfy the order. Only whole lines go: a `#` inside a code line
(`${digest#sha256:}`) is code. A trailing comment is refused outright (review round 3, H1): a code line
holding a `#` at the start of a word (round 3's `(^|\s)#`, widened below) is a problem, because the shell drops the rest of the
line, a trailing `\` included, so a guard hidden after it still matches every pattern while the shell
never runs it, and a `--source-ref "refs/tags/${tag}" # \` cuts the continuation so that
`gh attestation verify`'s failure is ignored (only the last command's status counts in
`if ! A; B; then`). A word starts after a blank and right after an operator character too
(review round 4, M1), and right after a backtick (review round 5), which opens a command substitution:
``(^|[\s;&|()<>`])#``, so `;#`, `&&#`, `|#` and `` `# `` are trailing comments as well. A `#`
inside a word (`${digest#sha256:}`, `${GITLEAKS_VERSION#v}`) stays code; one after a blank or an
operator character inside quotes is refused too, which fails closed. A whole comment line right after a
line ending in `\` is refused as well: the continuation joins it to the command as a trailing comment,
and since whole comment lines are taken out before matching, the command would otherwise look whole.
A guard cut with no `#` at all is held by matching it whole (review round 4, M1): the verification is
one contiguous pattern, from `gh attestation verify "oci://${image}@${digest}"` through `--repo`,
`--signer-workflow` and `--source-ref`, each on a line ending in ` \`, to `--deny-self-hosted-runners`
ending its line, alone or as `if ! ... > /dev/null; then`, so a `;` after a flag or a dropped `\`
(either leaves `--deny-self-hosted-runners` to run as a command of its own, whose status alone counts)
matches no more; and the zip's `echo "${digest#sha256:}  ...zip" | sha256sum --check --strict -` must be
a whole line, so it cannot ride at the end of another command's line. A guard's refusing branch is
held whole too (review round 5, L1): the tag's and the digest's shape checks and the verification in its
`if !` form each match only with their branch, an `echo "::error ..."` line, an `exit 1` line and a `fi`
line, so a branch whose `exit 1` is dropped or turned into `exit 0` is a guard missing; the bare
verification stays accepted, `set -e` failing the step. Review round 6 holds the rest the same way: the
attestation step's `if ! digest="$(jq -er ...)"` read, and in both download steps the shape guard of the
artifact's ID and digest (`if [[ ! "${id}" =~ ^[0-9]+$ ]] || [[ ! "${digest}" =~ ^sha256:[0-9a-f]{64}$ ]]`,
between the digest's read and the zip's download) and the single-file `ls -A` check, each with that
branch; the empty digest's branch is held whole as `then`, `echo "image not pulled: ..."`, `exit 0` and
`fi`, each a line of its own, so none of them can be run together onto one line. In today's workflow
the verification is the only command continued over lines; the check does not require that, it only
matches the verification as one contiguous command. An order broken is reported for every pair out of
order, the command that must come first named first.

**The workflow check's residual risk (accepted, review round 5).** The check is a structural tripwire
over the workflow's text, not a shell parser. It refuses the edits that make a guard look present and
whole while the shell never runs it, or runs it cut: a guard commented out, hidden after a trailing
comment (a `#` at the start of a word, after an operator character or a backtick), a continuation cut
by a `;`, a dropped `\` or a comment line, a branch without its `exit 1`. A guard can still be
neutralised by an edit that leaves it visibly in place: `|| true`, `|| :` or `|| exit 0` on a guard's
line, a `||` ending the line before a bare command, the guard inside `if false`, in a function nobody
calls or in a heredoc. Each such edit is explicit in the diff, and reaches `main` only through a pull
request the maintainer reviews (CODEOWNERS and `Protect main`'s required code-owner review); the check
does not try to read shell semantics to refuse them.

**Job permissions** (`GITHUB_TOKEN`, each read): the checks job `contents`, `attestations`, `actions`
and `issues` (PR 5c: The checks job's rows 6 to 15, below, says which row needs which); the model job `contents` and `actions`, the artifact listing and download; the publish job `contents`,
`actions` and `attestations`, the listing, the download and the image check. No `packages`: the image is
public.

**Go without `actions/setup-go`.** No job runs setup-go, whose default restores an Actions cache. Each
job's `go mod download`, run in the module, fetches go.mod's toolchain (`GOTOOLCHAIN`, checked against
the checksum database) with the modules (and `go -C tools mod download` in the checks job). The checks
job's `go install golang.org/x/vuln/cmd/govulncheck@<version>`, which runs before it, does not: `go
install pkg@version` picks its toolchain from the target module's own go line, not from the checkout's
go.mod, so the switch to go.mod's Go happens in "Download the Go modules". Every later Go command, the
builds of `ci/auditexec`, `ci/auditrun` and `ci/auditpublish` included, runs with `GOFLAGS=-mod=readonly
GOPROXY=off`, and govulncheck with the same. The checks job then checks that `go env GOVERSION` is
go.mod's.

**The encryption tool is `age`** (v1.4.0, pinned by version and the SHA-256 of
`age-<version>-linux-amd64.tar.gz` in each job). The public halves are the variables
`AUDIT_MODEL_PUBLIC_KEY` and `AUDIT_PUBLISH_PUBLIC_KEY`, read only in the step that encrypts to them. Each
private half reaches `age --decrypt --identity -` on stdin, from that one step's `env:`, and is never
written to a file. A ciphertext that does not decrypt fails the step, and `age` writes no output.
*Amended 2026-11-26 (issues #615 and #614, security finding L1); narrowed 2026-12-01 (issue #627,
the AI reviewer's item 10): for the model job this amendment is superseded by the next one, M1's
`/srv/audit/tools/age`; what still holds of it is the checks job's encrypt step and the publish job's
decrypt.* The checks job's encrypt step, the
model job's decrypt step and the model job's encrypt step, the one after the model session, run
`"${RUNNER_TEMP}/bin/age"`, the binary the job's install step downloaded and checked against its pin,
never the bare word `age` the step's shell resolves through `PATH`, which an earlier step's
`$GITHUB_PATH` line decides. `check.AuditWorkflow` recognises those three steps by the absolute form
only, so a bare `age` there is refused.
*Amended 2026-11-26 (review of issue #614, security finding M1):* the model job's tools come from the
**root-owned `/srv/audit/tools`**, not from `${RUNNER_TEMP}/bin`, and the model job adds **no `PATH`
entry**: no line of it names `$GITHUB_PATH`. While sudo still works, the wrapper's step makes the
directory with `sudo install -d -o root -g root -m 0555 /srv/audit/tools`, beside `/srv/audit/bin`, and
installs `age` (downloaded and checked by the install step), `auditrun` and `auditpublish` (built from
main) with `sudo install -o root -g root -m 0555 <source> /srv/audit/tools/<tool>`; the hardening step
checks their owners and modes with the rest of the layout. The decrypt and the encrypt run
`/srv/audit/tools/age`, the artifact check `/srv/audit/tools/auditpublish` and the model step
`/srv/audit/tools/auditrun`. Why: `${RUNNER_TEMP}` and its `bin/` belong to the runner's user, and
`bin/` was first on `PATH`, so a write during the model session that got past the CLI's permission
rules could replace the `age` that encrypts the result, or plant a `git` that `actions/checkout`'s post
step runs through `PATH` holding `ACTIONS_RUNTIME_TOKEN`; the file-command digest and repair cover only
the file-command directory. The layer meant is **the CLI's permission rules**, not the bubblewrap
sandbox: under the scrub, bubblewrap binds `/home`, `/tmp` and the other areas the sandbox section
lists read-write, so the permission rules alone keep Bash's writes to the allowed areas there (see
"The settings file", its **Sandbox** entry, amended 2026-11-25). An absolute path into
`${RUNNER_TEMP}/bin` would only move the trust, and a `chown` of `bin/` alone is not enough, because
the runner's user owns `_temp` and can rename `bin/` away and put its own in its place.
*Amended 2026-11-26 (review round 2 of issue #614):* what holds is exactly this, no more: the model job
adds no `PATH` entry; its own tools are root-owned, mode 0555, in `/srv/audit/tools`, installed from
one pinned source each (`"${RUNNER_TEMP}/downloads/age/age"`, unpacked from the checksummed tarball, and
the go build outputs `"${RUNNER_TEMP}/auditrun"` and `"${RUNNER_TEMP}/auditpublish"`), and run by that
path alone; nothing else in the job writes into the directory; and the model job's checkout step and
every step after the model step (today the encrypt step and the upload of the ciphertext) carry
`env: PATH: /usr/sbin:/usr/bin:/sbin:/bin`, a `PATH` of root-owned directories only. The model step
itself keeps the image's `PATH`: the launcher hands the CLI an environment of its own. **Residual:**
the hosted image's default `PATH` holds directories the runner's user can write (`/home/runner/.local/bin`,
`/opt/pipx_bin`, `~/.cargo/bin`, `~/.dotnet/tools` and others; to confirm on the first real run), and
the root-only `PATH` covers only the steps that set it; whether `actions/checkout`'s post step runs
with its step's `env:` is also to confirm on the first real run. And no `PATH` pin covers what the
runner's user owns outside it: `/home/runner/work/_actions/`, where the actions' code is unpacked, is
the runner user's, and the checkout's post step and `actions/upload-artifact` both run that code with
`ACTIONS_RUNTIME_TOKEN`. Issue #627 is the follow-up for those (below). The publish job, on its own
fresh runner with no model step before its decrypt, runs its `age` by the absolute path its install
step put in place, `"${RUNNER_TEMP}/bin/age"`, never the bare word. `check.AuditWorkflow` holds all of
it: the tools' directory and installs and their sources, each tool run by its `/srv/audit/tools` path
in the model job (read word by word through the shell's `;`, `&`, `|`, `(`, `)`, `<`, `>`, backticks,
quotes and `=`), any other install, write or run of them refused, any `GITHUB_PATH` in the model job
refused, the root-only `PATH` on the checkout step and the steps after the model step, and the publish
job's absolute decrypt. *Amended 2026-12-01 (issue #627):* the model job's checkout step is now "Fetch
the audited commit", a `run:` step of `/usr/bin/git` that keeps the root-only `PATH`, and no action but
`actions/upload-artifact` runs in the job; the lines that name `/srv/audit/tools` are an allow list, not
a list of the verbs that write (see "The model job's fetch and probe 5", below).
*Amended 2026-12-11 (Renovate PR #840, `age` v1.3.2 to v1.4.0):* when a recipient or identity is a
legacy X25519 key (`age1...`, not `age1pq1...`), `age` v1.4.0 prints a warning on stderr for the
operation, an encrypt or a decrypt, and still exits 0: `AGE_PQC_REQUIRED` defaults to
`ALLOW_INSECURE` and no step sets it, and `AGE_PQC_WARNINGS` is unset. No step reads or captures
`age`'s stderr, so the four `age` steps work as before. Legacy keys are acceptable for now: both
ciphertexts are transport-only Actions artifacts with `retention-days: 1`, never archived, so no
ciphertext made to a legacy key outlives the run. Moving the two key pairs to post-quantum keys is a
decision left to the maintainer, for a follow-up.

**The artifact hand-off.** Each downloading job first runs `auditpublish artifacts -job model|publish`,
which fails closed on an extra, a duplicate, a missing or an expired artifact, and writes the artifact
the job downloads, as the checked listing names it, to `$RUNNER_TEMP/artifact.json` (`O_EXCL`, mode
0600, exactly `{"name":...,"id":...,"digest":"sha256:..."}`; a path that already exists is outcome 9, and
a refused listing writes nothing): its numeric ID and its `digest`, the SHA-256 that `upload-artifact`
computes of the zip it stores. The same step reads the ID and the digest from that file, never from a
second listing (PR 5b review round 1: a second call could answer otherwise than the one the check
accepted), downloads exactly that ID through `gh api .../actions/artifacts/<id>/zip`, checks the zip
against the digest with `sha256sum --check --strict`, unzips it, and refuses a zip that holds anything but
the one `.age` file (`ls -A`). The model job checks the decrypted archive before unpacking it (`tar
-tvf`): only directories and regular files under `results/`, none with a `..` element, unpacked as root
into `/srv/audit/checks` with `--no-same-owner --no-same-permissions`, then every write bit removed, and
the decrypted archive and its two listings removed from `$RUNNER_TEMP` (`rm -f`) in the same step. The
check holds each of these commands, in that order.

**The checks job (5b)** runs rows 1 to 5 and 16: the commit and the latest release's tag, the pinned
tools (gitleaks v8.30.1, osv-scanner v2.7.1, zizmor v1.33.1, age, each by SHA-256; govulncheck v1.10.0 as
`security.yml` pins it, and actionlint from `tools/go.mod`), govulncheck and osv-scanner on the module and
`tools/`, gitleaks on the whole history with `--redact` and `--ignore-gitleaks-allow` (no allow comment
in the history hides a secret), and zizmor and actionlint on the workflows, in two steps. Each
tool's output, its stderr and its exit code go to `$RUNNER_TEMP/results`, never to the log: a finding is
data for the model, not a failure of the job. `results/not-run.txt` names rows 6 to 11 and 13 to 15, so
the result reports them "not run", never "clean". `github.token` reaches only the row 1 step and the
zizmor step's `env:` (zizmor's online audits); the actionlint step holds none.

**The model job** installs `bubblewrap` (0.9.0-1ubuntu0.3) and `socat` (1.8.0.0-4ubuntu0.1) from the
Ubuntu archive, each `.deb` checked against the SHA-256 of `noble-updates`' Packages index (whose
`InRelease` signature was checked against the Ubuntu archive key when the pin was taken) before
`dpkg -i`; Renovate's `deb` datasource reads that suite (a package rule in `.github/renovate.json5`) and
the digest is replaced by hand in the same PR. It loads `.github/security-audit/bwrap.apparmor`
(`TestBwrapAppArmorProfile` pins its rules line for line), checks that `base64`, `cat`, `cut`, `head`,
`od`, `sha256sum`, `sort`, `tail`, `tr`, `uniq` and `wc` under `/usr/bin` are GNU coreutils', and builds
the wrapper, the launcher and the artifact check. The audit directory is made then, while sudo works:
`/srv`, `/srv/audit`, `bin/` and `bin/audit-exec` are root's (`bin/` and the wrapper mode 0555); `checks/`
is root's, every write bit removed; `work/` and `state/` are the runner's, as the launcher writes them.
**`checkout/` stays the runner's** (round L's owner question): git refuses a repository another user
owns, and the wrapper's git reads no global or system configuration where a `safe.directory` could be
set. What holds that tree against its owner is the sandbox's write allow list, which names neither tree,
and the layout check's mode walk. The model-free hardening step then stops and disables Docker, removes
the stale socket file `/var/run/docker.sock` while sudo still works, checks the owners and modes above
(`stat`), removes `/etc/sudoers.d/runner`, and fails unless `sudo -n true` fails, the Docker socket is
gone and neither `docker.service` nor `docker.socket` is still active (`systemctl is-active`). The socket
file is removed by hand because stopping `docker.socket` leaves it on the ubuntu-24.04 runner image:
systemd removes a socket unit's file on stop only with `RemoveOnStop=yes` (issue #574). With the file
removed by the step itself, its absence no longer shows the daemon stopped, so the step asks systemd
too. The model step runs `auditrun -claude-tarball $RUNNER_TEMP/claude-code/claude-code.tgz
-claude-integrity "${CLAUDE_CODE_PIN_INTEGRITY}" -result-out $RUNNER_TEMP/result.json`, the integrity
from the pin step's output (`test/lint` holds that argument, and the installer's two last arguments,
exactly, and refuses a `sha512-` literal on every line but the pin step's anchored `grep -E
'^integrity: sha512-...'` of the pin file, other lines of the pin step included: review round 2). **The
result reaches the encrypt step through the launcher alone** (PR 5b review round 1): the launcher's
`Run.Result` writes the bytes its result check read and accepted (a regular file and no link, within the
cap, one JSON value, neither the token nor the canary) to `-result-out`, a new file (`O_EXCL`,
0600) under the step's `$RUNNER_TEMP`, out of the sandbox's reach, and the encrypt step encrypts that
file; `/srv/audit/work/result.json` is never read again by its path, which the check refuses there. **The
canary is made in the model step for each run** (32 bytes of `/dev/urandom` as
hex, exported to the launcher alone): a constant in the workflow would be in the checkout copy the model
reads, and a result that quoted it would be refused.

**The publish job** downloads gitleaks and age and builds `ci/auditpublish` offline. After the
`image` subcommand it runs `gh attestation verify oci://ghcr.io/<owner>/<name>@<digest> --repo
<owner>/<name> --signer-workflow <owner>/<name>/.github/workflows/release.yml --source-ref
refs/tags/<tag> --deny-self-hosted-runners` as a model-free step with the job's `github.token` and
`attestations: read`, the digest and tag read from the result and held to their shapes first, the tag's
whatever the digest is; a refusal fails the run. **The step stands alone** (PR 5b review round 2): it
trusts no earlier step to have read the digest, and reads it with `jq -er '.image_digest | select(type ==
"string") | select(. == "" or test("^sha256:[0-9a-f]{64}\\z"))'`, refusing anything but a string that is
exactly empty or one sha256 digest (`\z`, not `$`, which also matches before a final newline) before the
empty branch; the check requires that read, before that branch. An empty `image_digest` is the result's
documented "image not pulled", which `publish.Result` and `CheckImageDigest` accept: the step then prints
the fixed notice `image not pulled: no provenance attestation to verify` and verifies nothing, rather than
failing every such run (PR 5b review round 1). That closes the image check's residual risk above: the
attestation's Sigstore signature and certificate are verified before a digest is trusted. The `image`
step's `CheckRelease` also holds the result's tag to the repository's latest release, so a result that
names an older release is refused before anything is written. That includes a release published or
marked latest while the run is under way: the checks job read the tag before it, so the result names the
older one and the run fails closed (`ErrResultInvalid`), publishing nothing; the maintainer starts a new
run, which audits the new release (runbook step 11). gitleaks runs `stdin
--ignore-gitleaks-allow --redact` over the decrypted result **before** the App token is minted, so a
result it refuses has no write token minted for it; the App token step asks for no `permission-*`
input, so the token inherits exactly the App's grants of Decision 1, and holds no `owner` or
`repositories` input, so it is scoped to this repository alone (issue #632, amended 2026-11-26; it held
four, `contents`, `pull-requests`, `issues` and `security-events`, until the first full run failed on the
last; from 2026-12-11, issue #634, it asked for `contents`, `pull-requests`, `issues` and
`repository-advisories`, each `write`, until issue #984 reverted that on 2026-12-13: the amendment at
the end of this record and its note); the publish step alone
holds the App's token and `AUDIT_FINGERPRINT_KEY`.

**Time budget:** checks 180 minutes (340 since review round D of PR 5c, 355 since round E, below, 358 since issue #944's self-test took the scan's 8 minutes, 359 since issue #1028's 1-minute recording step), model 210 (120 until issue #836, 198 until issue #847, 205 until issue #863; its model step 90, around the preflight's 10-minute and
the audit's 40-minute deadlines), publish 90 (30 until issue #847); every step has its own `timeout-minutes`. *Amended
2026-12-02 (issue #836):* the model job's steps' own timeouts add up to 193 minutes, past its 120, so
the job's limit, not a step's, could end a step still within its own and skip every later step, the
encrypt and the upload included. The model job's limit rises to 198, its steps' 193 plus the 5 minutes of
set-up and post steps, and `check.AuditWorkflow` holds the model job to the checks job's rule: its steps'
timeouts, with those 5 minutes, stay within the job's, so a step's own timeout always fires first.
*Amended 2026-12-03 (issue #847, item 6):* the record step's 5 minutes (item 4, above) bring the model
job's steps to 195, and the 193 + 5 at exactly 198 left no slack, so the model job's limit is 205: the
steps' 195, the 5 minutes of set-up and post steps and 5 minutes of slack. The publish job, whose 30
minutes sat below its steps' 80 so that the job's limit could end a publish step still within its own,
is now held to the same rule: its limit is 90, the steps' 80, the 5 minutes of set-up and post steps
and 5 minutes of slack, and `check.AuditWorkflow` sums its steps as it does the other two jobs'. *Amended 2026-12-05
(issue #863):* the immutable step's 5 minutes (the upload section's amendment, above) bring the model
job's steps to 200, which with the 5 minutes of set-up and post steps leaves no slack at 205, so the
model job's limit is 210: the steps' 200, the 5 minutes of set-up and post steps and 5 minutes of
slack. In both jobs a step's own timeout fires before the job's, and raising a step's `timeout-minutes` by more
than the slack needs the job's limit raised in the same change.

**The Actions cache (residual risk).** Anything in the checks job runs as the runner's user and could read
the Actions runtime token and save cache entries scoped to `main`, which every other workflow on `main`
restores by key. The audit cannot stop that; the rule is that **no release-relevant workflow restores an
Actions cache**: `release.yml`'s setup-go steps set `cache: false`, which `test/architecture`'s
`TestReleaseWorkflowDisablesTheGoCache` and `TestGoCacheGaps` pin, and the audit workflow itself restores
none (no `actions/cache`, no setup-go; the check refuses the first). CI workflows on `main` that do
restore a cache could read a poisoned entry; their results are checks, not releases, and that is accepted.
*Amended 2026-12-02 (issue #627, item 3):* `main`'s workflows restore no cache at all today: none uses
`actions/cache`, every setup-go step sets `cache: false`, both setup-node steps set
`package-manager-cache: false` and the golangci-lint action sets `skip-cache: true`. A workflow on `main`
that restores a cache is therefore a risk of a workflow added later; `TestEveryWorkflowTurnsTheGoCacheOff`
now holds the Go part of that ("The `setup-go` cache" above).

**Left to PR 5c**, and settled in The checks job's rows 6 to 15 below: rows 6 to 11 and 13 to 15 and
their containers and flags; the trivy, cosign and scorecard pins; the checks job's read scopes (to be
confirmed on the first run); and a check that times out recorded in the report's limits while the run
still publishes. **Still open after PR 5c:** failure
summaries that tell an expired or revoked subscription token from the subscription's usage limit. Since
review round E of PR 5c (below) the hardening step, the model step, both artifact steps and the publish
step end their failure with an `::error` that names the kind and runbook step 10 or 11, and since round F
the install step does too, around `.github/scripts/install-claude-code.sh`'s own lines; but the launcher
prints one constant class for a failed model run, so the model step's one line covers both causes, and
runbook step 10 says what each means. **To be checked
on the first run** (runbook step 8): that `socat`'s and `bubblewrap`'s `.deb`s install with the image's
libraries (`dpkg -i` does not fetch a missing dependency) and that the pinned versions are still in the
archive's pool; that the runner's sudo rule is `/etc/sudoers.d/runner`; that the runner's preinstalled
Go switches to go.mod's toolchain; that govulncheck runs offline on what `go mod download` fetched; and
the round E note on an empty section header in the checkout copy's `.git/config`. *Found on the first
runs:* runs 45569051548 (on 5121caa) and 45570875086 (on 6896d38) failed in the hardening step with `the
Docker socket is still there: see runbook step 10` after both `systemctl` lines succeeded: stopping
`docker.socket` left `/var/run/docker.sock` behind. Fixed by issue #574: the step removes the file
before the sudo rule, and then refuses a `docker.service` or `docker.socket` that is still active.

### The checks job's rows 6 to 15 (milestone 2, PR 5c, amended 2026-11-24)

PR 5c completes the checks job: one step per row, between actionlint and the encryption, each with its
own `timeout-minutes`. Every row writes its raw output, stderr and exit codes under
`$RUNNER_TEMP/results/<check id>/` (the coverage vocabulary's ids), never to the log, which shows only
the commit, the tag and that a step finished. A finding is data for the model, not a failure of the job.

**Not run and limits.** Row 1 now creates two empty files instead of naming rows 6 to 15 as not run:
`results/not-run.txt`, one line `<check id> <why id>` (the why vocabulary above) per check that did not
run, and `results/limits.txt`, one line per check, or part of one, that timed out or ran in part. *Amended
in review round K:* a check **did not run** only when no part of it produced a result: its step-level
download, pull or staging failed before any part ran, or every part failed. A part of a check that timed
out or failed (one release file's attestation, one hostile run, one fuzz target) is a `limits.txt` line
of that check with its `.exit` file, never a `not-run.txt` line, since the publish core refuses a finding
of a check recorded with `ran: false`. Rows 7, 13 and 14, whose checks have several parts, count them in
shell (`ran_any`) and write `<check> tool-failed` at the step's end only when none ran (*amended in
review round L:* row 7 writes `release-integrity ${why:-tool-failed}`, the why its download set, since
the image half runs after a failed download; a run or a fuzz target counts only once it started, never
after a failed create); every why id is
one of the publish core's `whyNotRun`, which `check.AuditWorkflow` holds. Each row
appends its own: `scorecard-admin needs-admin-read` on every run; `image-pull`, `image-runtime`,
`hostile-inventories` and `image-scan` `image-not-pulled` when row 7 resolved no digest or row 8 pulled
none; `image-scan tool-failed` when row 2's database download failed; `binary-vulnerabilities
results-missing` when no archive gave up a binary; `fuzzing no-fuzz-targets` or `fuzzing tool-failed`;
and `<check id> timed-out` for a whole check its inner deadline stopped, or `<check id> tool-failed` for
one whose command failed (review round D, below). **A check that times out is recorded, and the run
still publishes**: each tool runs under its own `timeout` (coreutils), shorter than its step's
`timeout-minutes`, so the step records the timeout and goes on; the step's time-out is the backstop, and
a step it stops fails the job, which then skips the encryption and publishes nothing. Review round D
keeps the release's content from reaching that backstop (below), and round E holds every checks step's
own timeouts outside its loops, plus its loop budget, below its `timeout-minutes`, so in rows 6 to 15 a
read that hangs to its limit is recorded before the step's backstop fires. Since round F rows 3 to 5
(govulncheck, osv-scanner, gitleaks, zizmor, actionlint) run under timeouts of their own too, so no
check of the job reaches the backstop (Review round F of PR 5c, below). **A verification that fails is a finding**
(round E): row 7 writes a third file at the results' root, `results/verification-failed.txt`, one line
`release-integrity verification-failed` per checksum mismatch, refused attestation or refused
signature, which the model reads as a finding against the release (the run's skill, row 7), never as
"not run".

**Time budget** (within the checks job's 355 minutes, amended in review round D from 180 to 340 and in
round E to 355): row 2's download 25 minutes (trivy's database included), scorecard 20 (its run 15), the
release's verification 50 (11 minutes of timeouts before the loop and 18 after it, counted as fit counts them:
max(11, 20 + 2) + 18 = 40 of 50; the timeouts are the
download 5, the filter 1, the checksum check 5, three registry and API reads of 2, `cosign verify` 3,
the two `cosign verify-attestation` runs 3 each and the SBOM's attestation 3), the pull 15 (the pull 8,
the inspect 2, the save 4), the binaries' govulncheck 20 (5 per binary), trivy 15 (the image 8, the SBOM
4), the runtime check 13 (its timeouts 12, every docker command bounded since review round I), the
hostile inventories 20 (its staging, then a 12-minute budget after which no run starts, plus the 6
minutes of the last run begun and the image's removal: 19 minutes), fuzzing 45 (10 minutes of fuzzing
and 16 of timeouts in all per target, at most three targets, the others recorded in the limits, no target
started after its 25-minute budget, and the 5-minute pull; *amended 2026-12-15, issue #1016:* 25
minutes of fuzzing shared across at most five targets, 1500/min(N, 5) seconds each, 480 seconds of
timeouts per target (its create 2 minutes, its start's 2 minutes past its fuzzing, its state's inspect,
its kill and its rm 1 each, and the image's removal 1 after the loop; 420 before round 8 added the
inspect), a target started only while
`SECONDS + 1 + secs + 480 < 2640`, 60 seconds under the step's 2700, the others recorded in the
limits, and the 5-minute pull), the
supply-chain reads 15 (`read_api`'s
12-minute function budget plus one read's 2 minutes; the reads it did not reach go to
`read-skipped.txt`). Rounds I and J give each step's bound in seconds (below). The job's steps add up to
348 minutes, which with 5 minutes for the job's set-up and post steps stays within its 355
(`test/architecture` holds that sum), and GitHub's own limit is 360. *Amended by issue #944:* the Go
modules step grows from 10 to 13 minutes for its self-test's 8, so the steps add up to 351 within the
job's 358.

**Pins.** scorecard v5.6.0 (`scorecard_<version>_linux_amd64.tar.gz`), cosign v3.1.5
(`cosign-linux-amd64`, the version and digest `release.yml` and `dev/lima.yaml` pin, so Renovate's
cosign group moves them together) and trivy v0.76.2 (`trivy_<version>_Linux-64bit.tar.gz`), each by
version and SHA-256 with its `# renovate:` comments, downloaded and checked in row 2 as 5b's tools are;
each digest was checked against its release's checksum file, and trivy's also against its Sigstore
bundle, when the pin was taken. trivy's database moves every few hours, so it has no pin: row 2
downloads it (`--download-db-only`) and trivy checks the OCI manifest's digest as it pulls. The fuzzing
image is the Dockerfile's builder, `golang:1.27.4-alpine@sha256:...`, annotated for Renovate's docker
datasource, whose Go toolchain group moves it with go.mod's go line.

**Read scopes**, each `read`, the token only in the step-level `env:` of rows 1, 5 (zizmor), 6, 7 and
15, and never in a step that runs release code or a container: `contents` (the checkout, the latest
release's tag, the release download), `attestations` (`gh attestation verify`, row 7), `actions`
(scorecard's reads of the workflows' runs, row 6), `issues` (Renovate's Dependency Dashboard, row 15)
and `pull-requests` (row 15's list of Renovate's open pull requests, issue #660). That list reads
`repos/{owner}/{repo}/pulls?state=open`, and a job token that holds no `pull-requests` scope is refused
it; the scope is read-only, so
the job still writes nothing. Should the token be refused them anyway, the refusal is recorded in
`read-refused.txt` and the limits, never a silent miss.
No `packages` scope: the image is public, and rows 7 and 8 read the registry anonymously, with
`DOCKER_CONFIG` an empty directory of the job's own. No read needs admin: scorecard's `Branch-Protection`
and `Webhooks` checks are left out of its run (`scorecard-admin`, "not run (needs admin read)"), and row
15's reads the token is refused (the secret and variable name listings at least, which need admin, and
whatever the first run shows) are listed in `supply-chain/read-refused.txt` and the limits, "not run
(read refused)"; the reads its budget ran out on are listed apart, in `supply-chain/read-skipped.txt`
and a limits line of their own (review round K), since nothing refused them. The scopes are confirmed on the first run (runbook step 8): a read refused that a
scope above should allow is a finding, and a scope no read used is dropped.

**The rows.**

- **Row 6**: the scorecard CLI, not its action, so nothing is published and no `id-token` is asked for;
  its checks but the two admin ones, `--format json --show-details`, with the job's token as `GH_TOKEN`.
- **Row 7**: `gh release download` of the recorded tag; `sha256sum --check --strict` of `checksums.txt`'s
  well-formed lines alone (`checksums.filtered`, below) and a comparison of the files it lists with the
  release's (a file outside the list is data too); `gh attestation verify` of every release file,
  `checksums.txt` included, bound to `release.yml` at `refs/tags/<tag>` with `--deny-self-hosted-runners`,
  within a 20-minute budget; the tag's and `latest`'s digests from the registry
  (`docker buildx imagetools inspect`), a digest of any other shape recorded as none; `cosign verify` of
  the image by digest and `cosign verify-attestation` of its SLSA provenance (`slsaprovenance1`) and its
  SPDX SBOM (`https://spdx.dev/Document/v2.3`), keyless, with `--certificate-identity
  https://github.com/<owner>/<name>/.github/workflows/release.yml@refs/tags/<tag>`, GitHub's OIDC issuer
  and the `push` trigger; the SBOM itself as the predicate `gh attestation verify --format json`
  returns, for row 10; and the latest release's tag beside both digests.
- **Row 8**: `docker pull --platform linux/amd64` by digest, anonymous, then `docker save` for trivy.
- **Row 9**: each archive's `shift2eu` binary streamed out alone (`tar -xOzf`, `unzip -p`) through a
  128 MiB size cap (`head -c`), so no owner, mode or link of the archive's is written, and `govulncheck
  -mode=binary`: read, never run. An archive whose unpack exits non-zero (141, the cap; 124, the 2-minute
  timeout; or a `tar` or `unzip` failure) is recorded as `binary-vulnerabilities timed-out` (124) or
  `tool-failed`, named in the limits (`binary-vulnerabilities: <archive> was not scanned: its unpack
  exited <rc> ...`) and skipped, so the part of a member `head` wrote is never scanned (review round N).
- **Row 10**: `trivy image --input` on the saved image and `trivy sbom` on the attested SBOM, offline at
  scan time (`--skip-db-update --skip-java-db-update --skip-check-update --offline-scan
  --skip-version-check --disable-telemetry`).
- **Row 11**: from `docker image inspect` (the user, the configuration) and `docker export` of a created
  container, listed by `tar -tvf` (the shells and setuid files the filesystem holds), never by a shell in
  it, tar's own warnings in `filesystem.stderr`; and one start of `version` with row 13's flags and
  limits, which shows the image runs with a read-only root filesystem.
- **Row 13**: below.
- **Row 14**: below.
- **Row 15**: the workflows' `uses:` lines, those not pinned to a 40-hex commit and their `permissions:`
  blocks from the checkout, as text; the rulesets and each ruleset by ID (a number, or the step fails),
  each environment's settings, branch policies and secret and variable names, the repository's secret
  and variable names, as the `release-tag` skill's step 2 reads them, names only: the secrets endpoints
  return no value, but the variables endpoints return each variable's value, so every names read keeps
  the names alone through `gh api --jq` (`[.variables[].name]`, `[.secrets[].name]`, review round D); Renovate's open Dependency Dashboard issue (`issues?state=open&creator=renovate[bot]`,
  its pull requests filtered out with `select(.pull_request == null)` on the client, after one page of
  100 items, newest first: the open Renovate pull requests share that page, so the dashboard is missed only
  past 99 of them, and the limits line below then says no dashboard was found; a read that succeeded with no such issue writes the limits line `supply-chain:
  no open Renovate Dependency Dashboard issue was found`, review round N) and its open pull requests
  (`repos/{owner}/{repo}/pulls?state=open&per_page=100&page=N`, issue #660: each page's unfiltered
  `count` beside Renovate's own, `select(.user.login == "renovate[bot]")`, with the named fields alone:
  `number`, `title`, `draft`, `created_at`, `updated_at`, the head ref and the label names; a page the
  budget skipped and one refused end the pages before any count is read; the count is read once, and a
  page whose count is no number writes the limits line `supply-chain: page ${page} of the open pull
  requests answered no count` and ends them; a page of fewer than 100 is the last; and a full tenth page
  writes the limits line `supply-chain: the tenth page of 100 open pull requests was full: Renovate's past
  it, if any, were not read`); and `git diff` of the
  dependency files (`go.mod`, `go.sum`, `tools/`, `Dockerfile`, the workflows, the Claude Code pin,
  `dev/lima.yaml`, `infra/tofu.yaml`) from the commit of the last report under `docs/security/audits/`.

**The containers.** No release binary and no fuzz target runs outside a container. Every container that
runs one has `--read-only --network none --cap-drop ALL --security-opt no-new-privileges`, no bind mount,
no volume and no Docker socket. **Inputs reach a container one way**: `docker cp` into a container that is
created and never started (a staging container), which `docker commit` turns into the image the run's
container is created from. Docker refuses a `docker cp` into a container whose root filesystem is
read-only, unless the path is a volume, and a volume is a mount, so the copy cannot go into the run's
container itself; the staging container never runs, so nothing in it can change what was copied. **Results
leave one way**: on the run's stdout and stderr, from `docker start --attach`, under a `timeout` after
which the container is killed and removed.

- **Row 13, the CLI on hostile inventory files.** The corpus is committed under
  **`.github/security-audit/testdata/hostile-inventories/`**: a `testdata` directory, so `test/examples`'
  sanitisation check holds it to CLAUDE.md rule 2. Its files are terminal escape sequences, path-like and
  shell-like names, markup injection, Unicode tricks, a relations graph with cycles and a duplicate ID,
  extreme and overflowing numbers, and one schema confusion each (duplicate and escaped keys, a string and
  a fractional version, a version 2 key in version 1, wrong types, nulls, prototype keys, a trailing
  document, lone surrogates, unknown values). The step generates what no committed text file holds: a
  file one byte over the 10 MiB cap, one resource over the 50 000 cap, arrays nested 100 000 deep, a
  1 MiB ID, malformed UTF-8, a byte order mark, a NUL byte, an empty file, a directory, and links to
  `/proc/self/environ`, `/dev/zero`, `/dev/urandom`, a missing file and themselves. Each file runs as
  `assess --inventory <file> --target all`, as Markdown and as JSON, in a container of its own from the
  release image (by the digest row 7 resolved) with `--memory 512m --pids-limit 64` too. **No tmpfs**:
  the CLI writes nothing but its stdout and stderr.
  *Amended 2026-11-26 (issue #661):* the corpus also holds inputs that **pass** loading and are hostile
  all the same, so the assessment and the renderers are exercised: HTML and Markdown metacharacters in
  the source and in every free-text field (`html-metacharacters.json`, `markdown-metacharacters.json`,
  beside `markup-injection.json`), every free-text value exactly `text.MaxLen` (2048) bytes, five of
  them: the source a run of `s`, the ID a run of `i`, the raw type a run of `<`, the region a run of `|`
  and the workload a run of backticks (`length-limits.json`), look-alike Unicode that `text.Validate` accepts (`unicode-lookalikes.json`)
  and version 2 numbers at the ends of every range the domain accepts (`number-limits.json`). The first
  audit, run 45844850567 (PR #657), found 31 of its 32 inputs refused at load, so the Markdown and JSON
  renderers had been exercised by one input only; 6 of the 23 committed files now load. Control
  characters, bidi overrides and other format characters, and invalid UTF-8 cannot pass loading in any
  free-text field, by design (`text.Validate` and the shared JSON decoder refuse them), and the format
  has no tags, so those stay in the refused half. `TestHostileCorpusDecisions` in
  `internal/adapter/report/htmlreport/inventorycorpus_test.go` pins which files load and the sentinel
  each refusal wraps, and `TestHostileCorpusReports` there holds the Markdown, JSON and HTML reports of
  each file that loads to goldens under `internal/adapter/report/htmlreport/testdata/hostile-corpus/`,
  which show the escaping. They live in the HTML reporter's tests because
  `web-imported-only-by-the-web-root` refuses an import of it elsewhere outside the web root.
  *Amended 2026-11-26 (issue #671):* the inventory file's name reaches all three reports too, so
  `TestHostileInventoryNames` there pins it: hostile names a run accepts (Markdown and HTML
  metacharacters, look-alike Unicode, a 2048-byte name, a backtick at both ends, a leading backtick, a
  run of three backticks, `x<b>y.json`, a name that forms a known tag) are held escaped to goldens under
  `testdata/hostile-inventory-names/`, the three single-target reports and the comparison of the three
  embedded targets in Markdown, JSON and HTML (`*.comparison.{markdown,json,html}.golden`), and each
  report's name is parsed back and must be the name exactly: the Markdown code span as CommonMark reads
  it, the JSON `inventoryName`, the HTML inventory-file item's own `<code>` element, which as written
  holds no raw `<` or `>` and no `&` that does not start a character reference, unescaped. After
  rendering the document is decoded again and its source and resources compared, so no render mutates
  the inventory. Names it refuses (a line break, a bidi override, a zero-width character, a line
  separator U+2028, a space at both ends, an overlong name, path separators, a `</script>` name) fail
  with `analysis.ErrInvalidReportMeta` in every single-target and comparison run before any report byte
  is written or the inventory is read.
  *Amended 2026-11-28 (PRD #584 milestone 2):* each file, committed or generated, also runs with
  `--format pdf`: the step's loop runs `markdown`, `json` and `pdf` for every path of the corpus, the
  run named `<file>.pdf`, with the same container, limits and timeouts, and `test/architecture`'s pins
  of the step text and the corpus (`auditworkflow.go` and its tests, `auditcorpus_test.go`) say so. The
  `security-audit-run` skill reads the PDF runs exactly as the Markdown ones, by their `.exit`, `.stderr`
  and `.state` files. Row 13 audits the latest release, which may not ship `--format pdf` yet, so the
  skill reads a refused PDF run as "PDF not covered by this release", one limit and no finding, only when
  both hold: the run is a usage error (exit 2) with the CLI's message `unknown format "pdf"`, and the
  release under audit predates **v0.18.0**, the first release that ships the format, told from the
  version the image's `shift2eu version` prints. A release at or after 0.18.0 that refuses
  `--format pdf` on any file is a finding, never a limit, and so is any other refusal of `--format pdf`.
  *Amended 2026-12-02 (issue #826):* the first release is named, v0.18.0, here and in the skill's
  check 13. **The
  step time.** Before, the step took about 9 seconds for 64 runs (32 paths, Markdown and JSON; run
  45844850567, 2026-11-26). With the corpus at 37 paths and three formats, it makes 111 runs, estimated
  at about 14 to 16 seconds. That leaves the loop's budget, no run started after 720 seconds of the step,
  with ample headroom, so the budget is kept and the PDF runs over the whole corpus, not a subset. The
  measured step time after the change is stated in milestone 2's pull request, from a manual dispatch
  of the audit or its first scheduled run with the PDF runs.
- **Row 14, fuzzing.** The targets are found by reading the tracked `*_test.go` files outside `testdata`
  as text, by their signature alone (`^func Fuzz[A-Z0-9_][A-Za-z0-9_]*\(f \*testing\.F\)`, so a helper
  such as `Fuzzy` is none): nothing is built or run to list them. A target whose package or name has
  another shape is recorded in the limits (`fuzzing: a target of an unexpected shape was not run`, since
  review round K) and skipped, never a reason to end the step.
  Each target runs `go test -run '^$'
  -fuzz '^<name>$' -fuzztime 10m` in a container of its own from the pinned Go image, with
  `GOFLAGS=-mod=readonly`, `GOPROXY=off` and `GOTOOLCHAIN=local`, as user 65534, with
  `--memory 10g --pids-limit 512`, the tree at the audited
  commit (`git archive`) and the module cache row 2's download filled copied in through the staging
  container. **Its one tmpfs**, `/scratch` (`rw,exec,nosuid,size=4g,mode=1777`), is needed because `go
  test -fuzz` writes: a crash input into the package's `testdata/fuzz/`, so the tree is copied there
  first, the build cache (`GOCACHE`) and the test binaries it builds and runs (`GOTMPDIR`, hence `exec`).
  The crash inputs leave on stdout as a tar stream, the log on stderr. *Decision 5 said no target exists
  yet; `internal/adapter/report/htmlreport`'s `FuzzReportEscaping` does, so the first run fuzzes it for
  10 minutes.* *Amended 2026-11-26 (issue #661):* the first audit fuzzed `FuzzReportEscaping` alone, and
  the inventory decoder, which reads untrusted input first, had no target. `FuzzInventoryDecoding`, in
  the same package's tests (`inventorycorpus_test.go`), now fuzzes it, seeded with row 13's corpus and
  the inventory-file adapter's version 1 and version 2 fixtures, which the `git archive` of the tree
  carries into the container: no panic, a controlled refusal, and an accepted inventory that assesses
  against all three targets and renders as Markdown, JSON and HTML without an error. *Amended 2026-11-26
  (issue #671):* it fuzzes the inventory file's name too, seeded with `TestHostileInventoryNames`'
  names, and decodes each accepted input once, then renders that inventory twelve times (three targets
  in three formats, and the comparison of the three in three formats) with row 13's checks, and decodes
  it once more to check no render changed it, so a run still covers more inputs than before the issue
  (363,170 to 679,863 executions in 60 seconds). Each run fuzzes the
  two targets for 10 minutes each, within the step's at most three and its 25-minute budget.
  *Amended 2026-12-15 (issue #1016):* PRD #891 milestone 3 added a fourth target, `pdfreport`'s
  `FuzzTaggedReport`, and the cap of three left it unfuzzed in every run (the audit of 2026-12-15 named
  it in the limits). The maintainer chose to share the budget rather than raise it, since the checks
  job has no minutes to spare (353 of its 358). The step keeps its 45 minutes, its 25 minutes of
  fuzzing, its sandbox flags, its tmpfs, its offline settings and its pinned Go image; what changes:
  - **The plan.** An inline shell function, `fuzz_plan`, in the step's own script (no code from the
    audited tree runs on the runner), reads the sorted targets the shape guard passed, one
    `<pkg> <name>` a line, with the run number (`GITHUB_RUN_NUMBER`) as its argument, which it refuses
    unless it is a whole number of 1 to 18 digits. The step passes it as `"${GITHUB_RUN_NUMBER:-}"`:
    under `set -u` an unset variable would end the step before `fuzz_plan` refuses it and the step
    writes its limits line. For N targets it plans m = min(N, 5) of them for 1500/m seconds each,
    never under the floor of 300 seconds: up to five all run; past five, those at indices
    (offset + i) mod N for i in 0..4, offset = (run number * 5) mod N, so every target runs within N
    consecutive runs. It prints `run <seconds> <pkg> <name>` or `skip <pkg> <name>` per target, in
    order. Four targets run 375 seconds each.
  - **The plan line's guard.** The target loop reads each plan line as `action secs pkg name` and,
    before the time gate and any arithmetic on `secs`, checks each word where it is used: an action
    other than `run` or `skip` is a limits line and `continue`; a `run` line whose seconds are not 1 to
    5 digits (`[[ "${secs}" =~ ^[0-9]{1,5}$ ]]`, and no leading zero, which bash would read as octal)
    or whose `pkg` and `name` fail the shape guard's patterns again is a limits line and `continue`.
    Bash arithmetic evaluates a variable's text as an expression, so the plan's own output is not
    trusted to be a number where the gate adds it.
  - **Each target.** Its container gets `--env FUZZ_TIME="<seconds>s"` and runs
    `-fuzztime "${FUZZ_TIME}"`; its `docker start --attach` runs under
    `timeout -s KILL "$((secs + 120))s"`, 2 minutes past its fuzzing for the build and the crash
    inputs' tar stream. An attached `docker start` without a TTY forwards a SIGTERM to the container's
    `sh`, which as PID 1 ignores it, so under a plain `timeout` the CLI may not end; SIGKILL ends the CLI
    at the deadline, and the existing `docker kill` stops the container. No seconds are added to the
    gate's reserve for it. *Corrected in round 7 of issue #1016:* round 6 said `timeout` still exits 124 here, but
    GNU coreutils' `timeout` exits 137 when its `-s KILL` ends the command (since coreutils 8.26; the
    runner's ubuntu-24.04 has 9.4), and an OOM kill under `--memory 10g` exits 137 too. The step reads
    the start's clock, `t0="${SECONDS}"`, on the line right before the start, and its timeout branch is
    `rc 124`, or `rc 137` with `SECONDS - t0` at or past the start's `secs + 120`: that branch runs the
    `docker kill` and writes the "timed out after its N seconds of fuzzing and 120 more" limits line,
    while a 137 short of the deadline is an OOM kill, a target that ran, whose `.exit` file records it.
    *(History, superseded by rounds 8 to 10 below: an OOM kill is read from the container's state, never
    from the exit, and a 137 short of the deadline with no OOM kill writes a limits line of its own.)*
    Round 7 took docker's own failure to start as rc 125. *Corrected in round 8 of issue #1016 (the
    auditor's F3):* `docker start --attach` exits 1, not 125, when docker cannot start the container
    (the CLI returns the daemon's error, and its main exits 1 for an error that is no status error), so
    the rc 125 branch never ran and a start failure was recorded as a fuzz finding. The outcome now
    comes from the container's state: right after the start's exit,
    `timeout 1m docker inspect --format '{{.State.StartedAt}} {{.State.OOMKilled}}'` writes the
    target's `.state` file (its failure ignored), and the step reads `started` and `oom` from it. A
    `StartedAt` of Go's zero time, `0001-01-01T00:00:00Z`, is a container that never started: it
    writes `fuzzing: <pkg> <name>: docker start failed with exit <rc>` in the limits, sets
    `tool_failed=1` and counts as no run (no `ran_any=1`, not in the share's list). *Amended in round
    9 of issue #1016 (the auditor's F4):* round 8 also took an empty state (the inspect failed or timed
    out) as never started, but an unreadable state is no proof of that: the container may have run and
    `go test` exited 1 with a crash in its `.tar`. An empty state now counts as a target that ran
    (`ran_any=1`, in the share's list, so its `.exit` and `.tar` are kept for triage), leaves
    `tool_failed` as it was, and writes its own limits line, `fuzzing: <pkg> <name>: its state could
    not be read, exit <rc>`; it is a timeout only on rc 124. Any other container ran, whatever its
    exit (1 from `go test` is a finding); one whose `OOMKilled` is `true` writes `fuzzing: <pkg>
    <name> was killed for memory` and is never labelled a timeout: the timeout branch is
    `[ "${oom}" != "true" ] && { rc 124 || a readable, non-zero StartedAt and rc 137 past the
    deadline; }`. *Amended in round 9 (the auditor's F5):* the elapsed time is taken once, on the line
    right after the start (`elapsed=$((SECONDS - t0))`), and the branch reads `${elapsed}`, so an
    inspect that is slow (up to its minute) cannot turn a 137 short of the deadline, an OOM kill, into
    a timeout. *Amended in round 10 (the auditor's N2):* a 137 short of the deadline with a readable
    `StartedAt` and no OOM kill, a kill from outside the step's timeouts, writes `fuzzing: <pkg> <name>
    was killed (exit 137) before its deadline` in the limits and still counts as a target that ran. Its
    test reads the gate's variable as `$(( ${secs} + 120 ))`, the one spelling of `secs` in arithmetic
    the gate's check reads as a plain read (shellcheck's SC2004 dismissed on the line above it). The
    check wants the inspect,
    the read and the never-started branch with its "docker start failed" limits line and
    `tool_failed=1` right after the start's exit (`startOutcome`). A create that failed sets
    `tool_failed=1` before its `continue`. The step's end records fuzzing as not run only when no
    target ran: timed-out only when the gate stopped a target (`gated_out=1`) and no tool failed
    (`tool_failed=0`), tool-failed otherwise; a failed create, a container that never started and a
    failed plan are the tool failures. *Corrected in round 6 of issue #1016 (the reviewer's
    finding):* rounds 2 to 5 spelled the start `docker start --sig-proxy=false --attach`, but
    `docker start` has no `--sig-proxy` flag (only `docker run` and `docker attach` take it), so every
    target's start failed at once with `unknown flag`, was counted as a target that ran, and the run
    reported fuzzing that never happened. The check refuses `--sig-proxy` on any `docker start`, and
    wants the fuzz start under `timeout -s KILL`.
  - **The time gate**, in place of the 25-minute loop budget: a target starts only while
    `SECONDS + 1 + secs + 480 < 2640`. Its 480 seconds are the target's create (120), its start's
    overhead (120), its state's inspect (60, since round 8), its kill (60), its rm (60) and the image's
    removal after the loop (60); the 1 is `SECONDS` counting whole seconds. `test/architecture`'s fit
    check counts a gate's round as `2640 - 1 - 480 + 420` (the round's timeouts: create 120, the start's
    120 past its fuzzing, inspect 60, kill 60, rm 60) and the image's removal after it:
    2159 + 420 + 60. The gate, 2640, is 60 seconds under the step's 2700; the worst case ends at
    2639, since a round starts only below the gate. The check wants at least 60 seconds of margin under the step's
    timeout-minutes for any step with a time gate (`auditGateMargin`): the bound counts only the
    step's timeouts, never its commands outside one (the discovery, `go env`, `fuzz_plan`, the echoes)
    nor each timeout's latency in ending its command, and the first shape, `< 2700`, ended at 2699
    seconds with no slack at all where the old 25-minute loop budget had 180 (review round 2 of issue
    #1016, the auditor's L1). *(Since issue #1029 a share that no longer fits is first shortened to
    the time left while at least 300 seconds remain, "The shortening" below, so the gate stops a target
    only when `left` is below the 300-second floor and the share does not fit; the worst case is unchanged.)* The staging before the loop is at most 1110 seconds (the pull 5
    minutes, the tree's extraction 2, the staging container's create 2, the tree's copy 2, the module
    cache's copy 5, the commit 2 and its removal 30 seconds). With four targets of 375 seconds the
    gate starts a target while `SECONDS` is below 1784: a round whose every timeout fires takes 795
    seconds, so after the worst staging one target runs and the gate records the other three; a round
    that ends as planned takes its 375 seconds of fuzzing and its build, so after a staging of a few
    minutes all four run.
  - **The check around the gate.** The gate bounds the `secs` the plan line gave and the step's time
    `SECONDS` measures, so the check refuses every line that names either textually other than as a
    plain read (`${secs}`, `${SECONDS}`), the gate itself or, for `secs`, the round's gated timeout:
    for `SECONDS` anywhere in the step (before the loop, in its body before the gate or past it), for
    `secs` anywhere in the step too: in the loop's body, and outside it in the step's own lines and in
    the body of every shell function the step defines (round 4, the reviewer's F2); the
    `while read -r action secs pkg name` header stays allowed. The header reads `secs` afresh on every
    round, so only a write while the loop runs matters, and the loop's body calls no function the step
    defines, in any form (`name() {`, `name () {`, a one-line `name() { ...; }`, `function name {`,
    nested definitions included), whatever it writes (round 5, the reviewer's A to E: a heuristic
    exemption for any function declaring `secs` local let a write before the `local`, a `local` in a
    nested function or an untaken branch, a mis-indented `}` and a nested writer through). A function's
    name is any name bash takes outside POSIX mode, hyphenated ones such as `helper-x` included, and a
    call is any occurrence of the name no name character extends, so one attached to a redirection
    (`note>/dev/null`), quoted (`'note'`, `"note"`) or escaped (`\note`) is one (round 6, the
    reviewer's findings); both err wide. A `trap` anywhere in the step whose line names a step function
    is refused, since its action runs on a signal, `DEBUG`, `RETURN` or `ERR`, past the gate (round 6,
    the auditor's L1). The one function exempt from the `secs` check is `fuzz_plan`, by name and shape:
    its first body line is its `local` line naming `secs`, and its body defines no function; one of
    another shape, and a function with no closing `}` at its own indentation, are refused, and inside
    its exempt body a `declare`, `typeset` or `local` whose flags hold `-g` (`-g`, `-gi`, ...) is
    refused, since it writes the global (round 6, the auditor's L1). Spellings such as `secs=`,
    `(( secs = ... ))`, `let`, `printf -v`, `read`, `declare`, `for secs in`, `SECONDS=0` or
    `SECONDS=$((SECONDS - 600))` are refused alike (round 3, the auditor's L1). The check reads the
    step without its whole comment lines, so a comment line naming either is not seen; a trailing
    comment is refused by the run check on its own. It joins a backslash-newline continuation as bash
    does, removing it outright, so `SECO\` and `NDS=0` on the next line read `SECONDS=0` (round 4, the
    auditor's F1); the join errs wide, since bash leaves a backslash-newline inside single quotes or
    after an escaped backslash, which only makes the check see more. The textual check covers
    assignments, `let`, `printf -v`, `read`, `declare`, `for ... in` and function calls in the loop.
    *Amended in round 7 of issue #1016:* six rounds each met one more bash spelling, so the check now
    fails closed on whole classes of syntax in a step that holds a time gate. It compares command words
    as the shell runs them, with quotes and backslashes taken out (`\trap`, `'trap'`, `"eval"`,
    `\declare`, `'declare' -g`), and refuses any `trap`, `eval`, `source` or dot (`.`) command anywhere
    in the step, since a trap's action runs past the gate and the others run text no line of the step
    spells (this replaces round 6's refusal of a trap naming a step function). Any word followed by
    optional blanks and `()`, or `function` and a blank, is a function definition whatever the name's
    characters (`helper%() {`, `helper/() {`, `'note'() {`) and wherever it stands, inside a quoted
    string such as `eval 'note() { ...; }'` included; only an array assignment, `name=()`, is none.
    Every such name is a step function the loop may not call; `fuzz_plan`'s exempt body defines none
    and declares no `-g` global, in any of those spellings; and the gated loop's header is pinned
    whole, exactly `while read -r action secs pkg name; do`, since it runs on every round. The fit
    check reads a checks step's function with the same wide name, so `slow-down() {` with a timeout
    and no budget is refused. The scan is textual: indirection, such as a nameref or a dynamically
    built name, is outside the check.
  - **The verbatim pin is the bound.** *Amended in round 8 of issue #1016:* round 7's review again met
    bash spellings the textual scan misses, and a pattern scan of bash is no bound. The check now pins
    the fuzz step's whole `run:` script verbatim (`auditFuzzScript`, `verbatimScript`): its whole
    comment lines and blank lines are dropped, except a blank line right after a `\` line, which is
    kept (round 9, E3, below), and its YAML base indentation removed, and every other
    character must match, relative indentation and whitespace inside a line included. Any edit to the
    step's code therefore needs the same edit to the check's constant, in the same pull request, where
    review sees it; a comment may change freely. The refusal says "verbatim" and names the first line
    that differs, by its workflow line and its line in the pinned code, with the text found and wanted.
    The two fixtures' fuzz steps equal the pin. *Amended in round 9 of issue #1016:* the refusal also
    names where the pin lives (`auditFuzzScript` in `test/architecture/internal/check/auditfuzzscript.go`)
    and the two fixtures that mirror it (`testdata/auditworkflow/valid.yml` and
    `maxdepth-node-search.yml`), and gives the first differing byte's column, showing a long line as a
    window around it rather than its first 240 bytes. The pin bounds the script's text, not the
    environment bash starts in (round 8's review, both reviewers), so the bound also depends on: the
    fuzz step's `env:` holding exactly `GOFLAGS`, `GOPROXY` and `GO_IMAGE` (E1); the shell-startup
    names `BASH_ENV`, `ENV`, `SHELLOPTS`, `BASHOPTS`, `PROMPT_COMMAND`, `PS4`, `SECONDS`, `IFS` and
    `BASH_FUNC_*`, which bash reads before the script's first line, refused in every step's, every
    job's and the workflow's `env:` (E1); the checks job naming `$GITHUB_ENV` and `$GITHUB_PATH` only
    on its four pinned lines (`gomod_go`, go.mod's Go's `bin` first on PATH, `GOTOOLCHAIN=local`, and
    the pinned tools' directory), since a line appended to either sets every later step's environment
    or PATH (E2; narrowed in round 10, below); and a blank line after a `\` line refused in every `run:` script and kept by the pin
    (E3), since the blank line ends the command the `\` continues, where a pin that drops blank lines
    would see one command. The textual checks (the gate and its scans of `secs` and
    `SECONDS`, the refusal of `trap`, `eval`, `source` and `.`, the function and call scans, the
    records' shapes) stay as defence in depth, and are known not to see every spelling: quote-split
    names (`printf -v 's''ecs' '%s' 9000`, `read 'se''cs'`), a redirection or a quoted assignment before
    the command word (`>/dev/null eval ...`, `x="a b" eval ...`), ANSI-C quoting (`$'eval'`), namerefs
    (`declare -n n='SEC''ONDS'`), `${!name}`, and recursive arithmetic (`reset='SEC''ONDS=0'` then
    `: "$((reset))"`), which no textual scan can close. The scan errs wide on message text too: a
    word followed by `()` or a quoted `;` inside a string, such as a limits message, reads as a
    definition or a call, and its refusal says the name may come from text inside a string (the
    auditor's F4, the reviewer's finding 4).
  - **Where the bound ends.** *Added in round 10 of issue #1016, the last round that widens the
    check:* round 9's review reached the fuzz step through the checks job's earlier steps, by a
    `$GITHUB_ENV` write that does not spell the name (`v=GITHUB_; v="${v}ENV"; ... >> "${!v}"`, or the
    runner's own file under `"${RUNNER_TEMP}"/_runner_file_commands/`) and by a program planted in the
    pinned tools' directory, `${RUNNER_TEMP}/bin`, which is first on PATH (`cp /bin/true
    "${bin}/timeout"`). The check now refuses, on any checks job line, `_runner_file_commands`, an
    indirect expansion (`${!`) and any `GITHUB_` name beyond the seven the job uses (`GITHUB_ENV`,
    `GITHUB_PATH`, `GITHUB_SHA`, `GITHUB_REPOSITORY`, `GITHUB_RUN_ID`, `GITHUB_RUN_NUMBER`,
    `GITHUB_WORKSPACE`) (H1); it allows only `bin="${RUNNER_TEMP}/bin"` as the assignment of the
    pinned tools' directory (it does not require it) and refuses every line naming the
    directory (`$bin`, `${bin}`, `bin=`, `"${RUNNER_TEMP}"/bin`, ...) other than its listed lines (the
    pin, its mkdir, each pinned tool's extract by its member or install, the PATH line, each run of a
    tool by its path, and the binary scan's own local `bin`), and any write there of a program named
    like a command word of the fuzz step's script, the command a `timeout` runs among them (`docker`)
    (H2). The fuzz step still calls its tools by bare
    name (H3). This is where the bound ends. **Inside it**, held by the check: the fuzz step's own
    script, verbatim; its `env:` names; the shell-startup names, refused in every `env:`; the closed
    job, top-level and step keys and the closed step list; and, as textual defence in depth, the
    checks job's `$GITHUB_ENV` and `$GITHUB_PATH` lines and its `${bin}` lines (H1, H2), which a
    spelling the scan does not read still passes: H1 and H2 read each physical line as written, so a
    `cd` then a relative path, a name built at run time, a `\` line continuation or quotes splitting a
    name (`"${GITHU\` then `B_ENV}"` on the next line, `GITHUB""_ENV`, `"${RUNNER_TEMP}"/\` then
    `bin/timeout`), a parameter-expansion spelling of `RUNNER_TEMP` (`${RUNNER_TEMP%/}`,
    `${RUNNER_TEMP:-x}`) and an alias variable (`b="${RUNNER_TEMP}"; ... "${b}/bin/..."`) all pass.
    **Outside it, and trusted**, bounded only by review of the workflow file: the checks job's
    earlier `run:` scripts beyond those rules and the runner state they can write (such as
    `~/.docker/config.json`, `.git/config`, any file under `RUNNER_TEMP`, or the Go toolchain's bin,
    `${goroot}/bin`, which the "Download the pinned tools and verify their checksums" step puts on
    PATH), the pinned actions' code,
    and the runner image. A later review that finds a route beyond this stated end is recorded as
    residual risk, not chased further in issue #1016. *Amended 2026-12-16 (issue #1028):* a fuzz step
    that does not finish no longer skips the checks job's last steps. Until then a fuzz step that still
    reached its 45 minutes failed the job, and every later step was skipped, the encrypt and upload
    steps included, so no row's results left the job, not only fuzzing's, and the model job, which
    `needs: checks`, did not run. The fuzz step now has `id: fuzz` and `continue-on-error: true`: a fuzz
    step that fails or reaches its 45 minutes fails that step alone (its outcome stays `failure`, its
    conclusion and the job's become `success`), so the checks job succeeds and the model job runs on
    what every other row found, with fuzzing recorded as not run. It shares `continue-on-error` with
    the secrets reader's token step, the only other step that holds it; every other step's failure
    still ends the job. Every step of the checks job after it also holds an `if:` with the cancelled
    guard: the mint of the secrets reader's token, the supply-chain reads, the encrypt and the upload
    hold `if: ${{ !cancelled() && (success() || steps.fuzz.outcome == 'failure') }}`, so they run after
    a fuzz step that failed or timed out and still stop on a cancelled run (never `always()`, which
    would run them on a cancelled run too). Exactly: a failure before the fuzz step skips them, and the
    fuzz step with them (its outcome is then `skipped`), so no secrets reader's token is minted and
    nothing is uploaded; once the fuzz step's outcome is `failure`, the condition holds for the rest of
    the job, so they still run even when a later step (the recording step, the supply-chain reads)
    fails. The job has then failed, so the model job, which needs it to succeed, does not run and never
    consumes the ciphertext.
    *(Narrowed in review round 3 of issue #1028: the guard was `${{ !cancelled() }}` alone, which ran
    the mint and the reads after an unrelated failure too.)* `continue-on-error` stays the primary
    mechanism; the guards are defence in depth, kept so a later loss of it does not skip the upload
    when it is the fuzz step that failed. A new step right after the fuzz step, "Record fuzzing not
    run" (`timeout-minutes: 1`, no `env:`, which the check refuses on it), runs on
    `${{ !cancelled() && steps.fuzz.outcome != 'success' }}`: it creates the results directory
    (`mkdir -p "${results}"`, which an earlier failure may have left unmade) and, unless `not-run.txt`
    already holds a `^fuzzing ` line (the fuzz step's own record), it appends `fuzzing tool-failed` to
    `not-run.txt` and `fuzzing: the fuzz step did not finish (it failed, ran past its 45 minutes or was
    skipped after an earlier step failed); a target with an .exit file under fuzzing/targets ran, and
    its crash inputs count` to `limits.txt`, so a fuzz step that did not finish is a check not run,
    never a check that is clean, and the limits say why. GitHub documents a step's outcome as
    `success`, `failure`, `cancelled` or `skipped`, and the runner marks a step its `timeout-minutes`
    ended as `failure`, so the outcome tells a skip (`skipped`) from a failure but not a timeout from a
    failure. The recording step reads the outcome only in its `if:` (it has no `env:`), so it records
    all three as `fuzzing tool-failed` and its one limits line names a timeout, a failure and a skip
    after an earlier failure. The fuzz script's own
    `fuzzing timed-out` (the gate stopped every target, or a staging timed out) is unchanged, and the
    recording step then writes nothing. A fuzz step that an earlier step's failure skipped is recorded
    `fuzzing tool-failed` too: the recording step's own condition still holds after that failure, so it
    runs. **Partial runs:** when the fuzz step stops after some targets ran, `fuzzing tool-failed` is
    still written, but the `.exit` files and crash inputs of the targets that ran still count, and the
    model triages those crashes as row 13; a target without an `.exit` file under
    `fuzzing/targets` did not run, and neither did one whose `docker start` failed: the script writes
    `<n>-<name>.exit` for every target that reached `docker start`, so a target that never started
    has an `.exit` file too, but its `<n>-<name>.state` holds the StartedAt `0001-01-01T00:00:00Z`
    and the limits hold `fuzzing: <pkg> <name>: docker start failed with exit <rc>`; the triager
    treats it as not run despite its `.exit` file (the recording step's limits line, which is pinned,
    leaves that nuance to the triage). `check.AuditWorkflow` takes
    `if:` as a step key and holds each step's `if:` to its spec exactly: the cancelled guard on each
    step after the fuzz step, the recording step's combined condition, and no `if:` on any other step,
    since an `if:` could skip a check; it allows `continue-on-error: true` on exactly the fuzz step and
    the secrets reader's token step; the recording step is in the closed step list between row 14 and
    the mint, with its timeout, no `env:` and its script pinned line by line; and the fuzz step's `id`
    is `fuzz`. The steps then
    add up to 354 minutes, and the checks job's `timeout-minutes` is 359 (5 minutes of set-up and post
    steps, 1 below GitHub's 360). The fuzz step's 45 minutes, its 25-minute budget and its sandbox are
    unchanged.
  - **The shortening** (*amended 2026-12-16, issue #1029, in place of round 10's known limit*). Until
    then a target the gate stopped was skipped, never shortened to the time left: with one target
    (N = 1, 1500 seconds) the gate started it only while `SECONDS` was below 659, so a staging of 659
    seconds or more, though under its own timeouts, skipped the only target and the run recorded
    fuzzing as not run. Right before the gate, the loop now computes
    `left=$((2157 - ${SECONDS}))`, the whole seconds that still pass it with one second of margin
    (`2640 - 1 - 480 - 1 - 1 - SECONDS`: the gate passes while `SECONDS + 1 + secs + 480 < 2640`, so
    `2158 - SECONDS` is the largest, and the margin keeps a shortened share passing should `SECONDS`
    tick between the shortening and the gate), and only when the share exceeds that
    (`[ "${secs}" -gt "${left}" ]`, `left` being one second below the largest share the gate passes)
    and `left` is at least the 300-second floor (`[ "${left}" -ge 300 ]`), it sets
    `secs="${left}"` and writes `fuzzing: <pkg> <name> shortened to <left> s of <secs> s (time gate)`
    in the limits. One rule for every N, not only N = 1: the gate still bounds the worst case, since a
    shortened share passes it, and for N of 5 or more the share is already the floor, so the gate
    only ever skips those. A share that fits to the exact second is still cut by one second: that
    second is the margin, so a shortened share does not race the gate should `SECONDS` tick before it
    (with N = 1 a 1500-second share runs whole while `SECONDS` is at most 657, is shortened to 1499
    at 658 and to 1498 at 659). The margin exists only while `left` is at least 300: the floor is never
    lowered for it. A share is skipped only when `left` is under the 300-second floor and the share
    does not fit: at `SECONDS` = 1858 (`left` = 299) a 1500-second share is skipped, and a
    300-second share (N of 5 or more) fits to the exact second with no margin, so it runs whole only
    if `SECONDS` has not ticked by the gate; if it has, the gate stops it (`fuzzing: the step's 45
    minutes ran out before <pkg> <name>`). *(Review round 4 of issue #1029 kept
    `secs > left`: round 3's `secs > left + 1` let a share that fits to the exact second through
    unshortened, and a tick of `SECONDS` before the gate then gated it out entirely.)*
    `check.AuditWorkflow` allows exactly these five lines, whole and right before the gate (their
    number derived from the gate's own limit and reserve), as the one write to `secs` before it, and
    still refuses any other; the verbatim pin and the fixtures carry them.
  - **The limits.** One line per target the rotation leaves out (`fuzzing: <pkg> <name> not run this
    run, left out by the rotation ...`), one per target the gate shortens (`fuzzing: <pkg> <name>
    shortened to <left> s of <secs> s (time gate)`, issue #1029), one per target the gate stops
    (`fuzzing: the step's 45 minutes ran out before <pkg> <name>`), and one that states the planned
    share, the plan's `1500 / min(N, 5)` (`planned_secs`, set from each plan line before any
    shortening; review round 3 of issue #1029, which wrote the last target's served seconds there
    instead), and names every target that ran with the seconds it was served (`fuzzing: the 25-minute
    budget was shared, <planned> seconds a target (1500 / min(N, 5)), across the targets that ran:
    <pkg> <name> (<served> seconds); ...`). Fuzzing is recorded as not run only when no target
    ran (or, since issue #1028, as `fuzzing tool-failed` by the recording step when the fuzz step did
    not finish, with its own limits line): `fuzzing timed-out` when the
    time gate stopped a target (the gate's branch sets `gated_out=1`, `gated_out=0` before the loop)
    and no tool failed (`tool_failed=0` before the loop, set to 1 by a failed create or a container
    whose state's `StartedAt` is the zero time), since the step's time ran out, and `fuzzing
    tool-failed` otherwise (round 6, the auditor's L2; rounds 7 to 9). A target whose state could not
    be read writes `fuzzing: <pkg> <name>: its state could not be read, exit <rc>` and counts as ran
    (round 9). A target killed short of its deadline (a 137 with a readable `StartedAt` and no OOM
    kill) writes `fuzzing: <pkg> <name> was killed (exit 137) before its deadline` and counts as ran
    (round 10). A plan that fails is a limits line and empties the plan file (`: > "${out}/plan.txt"`),
    so the loop runs no line the plan wrote before it failed, no target runs and the run ends in
    `tool-failed`. The check refuses a gate branch without `gated_out=1`, a gate-stopped record other
    than `timed-out` or under a condition without `tool_failed`, a start's outcome other than the
    state read with its zero-`StartedAt` branch holding `tool_failed=1` and `ran_any=1` first in its
    `else`, a create guard without `tool_failed=1`, a start without `elapsed=$((SECONDS - t0))` on
    the line right after it, a timeout branch other than the one that reads 137 with `${elapsed}`,
    and a failed plan that leaves the plan file. The not-run vocabulary is unchanged.

**To be checked on the first run** (runbook step 8), besides 5b's list: that cosign v3's
`verify-attestation` reads the attestations `actions/attest` pushed as OCI referrers (`gh attestation
verify` reads them, as `release.yml`'s `verify` job shows); that scorecard reads with these scopes and
which row 15 reads are refused; that row 15's pulls read is answered, not recorded in
`read-refused.txt`, and whether the earlier search found no Renovate pull request because the token
lacked the `pull-requests` scope (issue #660); that trivy runs offline with these flags; that `docker commit` keeps the
release image's user, working directory and entry point; that `go test -fuzz` builds offline from
the copied module cache without writing to it; and that `gh attestation verify` exits 1 for a refused
verification and another code for a network failure (round E, below). If it exits 1 for both, a network
failure reads as a finding the maintainer confirms, never a refusal read as a limit: the model
downgrades on the recorded exit code alone, never on stderr (review round I, below). cosign's codes are
no longer to be checked: round I read them from its source.

**Review round D of PR 5c (2026-11-24).** The review's and the audit's findings, each held by
`check.AuditWorkflow` and a case of its test:

- **Release content never stops the report.** The release's files, archives and image are the untrusted
  party: a `checksums.txt` that lists `/dev/zero`, an archive whose member decompresses to gigabytes, an
  image layer GNU tar refuses or a `docker cp` the image makes fail ended rows 7 to 13 under `set -e`,
  or ran into the step's timeout, and the run then published nothing. In rows 7, 8, 9, 11 and 13 every
  `sha256sum`, `tar`, `unzip`, `docker export|create|cp|commit|image inspect|save`, `cosign` and `gh
  attestation verify` now runs under a `timeout` of its own with `|| rc=$?`, its exit recorded, and each
  of those steps records a failure as `<check> tool-failed` and a timeout as `<check> timed-out` in
  `not-run.txt` (`release-integrity`, `image-pull`, `binary-vulnerabilities`, `image-runtime`,
  `hostile-inventories`). A command whose container or image the rest of the step needs, row 11's and
  row 13's creates, copy and commit, ends the step with `finished` and exit 0 once it is recorded.
- **The checksums filter.** Only `checksums.txt`'s lines of the shape `^[0-9a-f]{64}  [A-Za-z0-9._+-]+$`
  reach `sha256sum` (`checksums.filtered`, under `timeout 1m grep -E`): a name with a `/`, such as
  `/dev/zero`, is never an argument, and the release's whole `checksums.txt` stays data for the model.
  `checksums.filtered` is the step's own file, so the release's listing and the attestation loop leave
  it out.
- **The size cap.** Row 9 streams the archive's one member to stdout (`tar -xOzf`, `unzip -p`) through
  `head -c 134217728`: at most 128 MiB is written, and no owner, mode or link of the archive's.
- **The time budget sums.** Row 7's attestation loop stops at 20 minutes from the step's start (`if [
  "${SECONDS}" -ge 1200 ]`), recording the files it did not reach, as row 13's runs stop at 15; the check
  holds every such budget below its step's `timeout-minutes`. The checks job's timeout rises from 180 to
  340 minutes, because its steps' own timeouts added up to 330: the check holds the steps' sum plus 5
  minutes for the job's set-up and post steps within the job's timeout, so a step's timeout, not the
  job's, is what fires.
- **The docker refusals.** The check reads a docker command's subcommand after its global flags and its
  `container` or `image` word, and refuses `run`, `exec` and `login` in every spelling (`docker
  container run`, `docker --context x run`, `docker exec`, `docker container exec`). On every line
  outside the model job it refuses `--security-opt` with any value but `no-new-privileges` (so no
  `seccomp=unconfined`, `apparmor=unconfined`, `label=disable` or `systempaths=unconfined`), `--network`
  with any value but `none` (`container:<id>` included), `--user` or a docker line's `-u` with any value
  but `65534:65534`, `--env-file`, `--cgroupns` and `--sysctl`. Every `docker start` names a container a
  `docker create` made with the four flags first; a staging container is never started. Row 14's create
  is held whole, from its first line to its `sh -c` command, so no flag can follow the pinned ones.
- **The resource limits.** Row 11's container has row 13's `--memory 512m --pids-limit 64`, and row 14's
  `--memory 10g --pids-limit 512`, room for its 4 GiB tmpfs and the fuzzer's workers within a hosted
  runner's memory, so a hungry target meets its own limit before the runner's out-of-memory killer.
- **The corpus regular-file rule.** Row 13 copies the corpus with `cp -P`, so a committed link is copied
  as a link and never followed on the runner, and `test/architecture`'s
  `TestAuditHostileCorpusIsRegularFiles` holds every corpus entry to a regular file (mode 100644).
- **Names only.** The variables endpoints return values; `read_api` takes a jq filter as its third
  argument (`.` by default) and passes it to `gh api --jq`, and the four names reads pass
  `[.variables[].name]` and `[.secrets[].name]`. Row 11's `tar -tvf` writes its warnings, which name the
  image's entries, to `filesystem.stderr`, never to the public log.
- **Fuzz discovery and an unexpected target.** Discovery matches the `Fuzz` signature alone, so
  `func Fuzzy(` and helpers are no target; a target of another shape is recorded `fuzzing
  unexpected-target` ("not run") and skipped, where it ended the job with no report before. *Amended in
  review round K:* `unexpected-target` is no why id, so the target is now a limits line.
- **trivy offline.** The check holds row 10's `offline=(...)` flags `--skip-db-update
  --skip-java-db-update --skip-check-update --offline-scan --disable-telemetry`, which both scans use:
  without them trivy would send the image's package identifiers to third-party services. *Amended for
  issue #658:* `--skip-check-update` is the image scan's alone (row 10's amendment, below), and the
  check also holds `--skip-version-check`, so no scan asks for trivy's latest version.
- **The checksum guards** (round C). Every tool download's checksum check, in all three jobs, is `if !
  echo "${<TOOL>_SHA256}  <file>" | sha256sum --check --strict -; then`, an `::error` naming the tool,
  its job and runbook step 11, and `exit 1`: a failed run names its cause. *Amended for issue #941:* the
  downloads the check holds are derived from every step's curls, not only the listed tools; see "Amendment:
  the download list is derived from the curls (issue #941, 2026-12-11)".

**Review round E of PR 5c (2026-11-24).** The rest of PRD #175's "A failed run is visible" and the
checks job's own time budget, each held by `check.AuditWorkflow` and a case of its test:

- **A failed verification is a finding.** Row 7's five verifications, the checksum check, each release
  file's `gh attestation verify`, `cosign verify`, the two `cosign verify-attestation` runs and the
  SBOM's `gh attestation verify`, each end in one branch: rc 124 is `release-integrity timed-out` in
  `not-run.txt` with its `limits.txt` line, rc 1 (a mismatch, a refused attestation, a refused signature)
  is `release-integrity verification-failed` in `results/verification-failed.txt`, any other failure is
  `release-integrity tool-failed`. Before, a mismatch was recorded as `tool-failed`, so a tampered
  release read as a check that did not run. `results/` is what the encrypt step archives, so the file
  reaches the model, whose skill (row 7) reads it as a finding. *Residual:* rc 1 is also the exit of a
  `cosign` or `gh` that could not reach Sigstore or GitHub, and of a `sha256sum` that could not read a
  listed file, so a `verification-failed` line can be a tool failure; the skill has the model confirm
  each from the command's stderr in the check's folder and report a tool failure as a limit. A false
  finding is the safe side of that ambiguity.
- **The filtered checksum list is the results'.** `checksums.filtered` is written to
  `results/release-integrity/`, not into the release's directory, and `sha256sum` reads it from there
  while it resolves the listed names in the release's directory: the release's listing and the
  attestation loop never see it, so they no longer leave a file of that name out (`! -name
  checksums.filtered` is gone), and a release asset of that name is checked like any other.
- **Each step's inner timeouts fit its own.** A step's timeout firing ends the job and skips every later
  step, the encrypt step included, so the run publishes nothing. For every step of the checks job the
  check adds the `timeout <N>m`, `<N>s` and bare `<N>` (seconds) values outside its `while`, `until` and
  `for` loops, and its `${SECONDS}` loop budget, which bounds the loop's own timeouts; the sum must be
  below the step's `timeout-minutes`. To fit, row 7 rises from 30 to 50 minutes and its inner timeouts
  fall (the download and the checksum check 10 to 5, the three Sigstore reads 5 to 3), and rows 8, 10,
  11 and 13 lower theirs (Time budget, above) instead of raising their step's.
- **The job's time budget is 355.** The steps' sum rises by row 7's 20 and falls by fuzzing's 5 (50 to
  45: three targets of 12 and the 5-minute pull fit), from 330 to 345, which with the 5 minutes of set-up
  and post steps is past round D's 340: the job's timeout is now 355, the highest value that keeps 5
  minutes below GitHub's 360.
- **Which failures are named.** Each step that can fail with one of the box's causes ends its failure
  branch with `::error title=Audit <job>::<kind>: see runbook step <N>`, no secret and no finding's detail:
  the hardening step's three commands record their failure (`|| rc=$?`) and end in `the runner could not
  be hardened: see runbook step 10`, and its three own errors are retitled from `Sandbox` to `Audit
  model`; both artifact steps end in `the run's artifacts are unexpected: see runbook step 11`; the
  publish step in `the publish was refused: see runbook step 11`. The model step's line is one generic
  `the audit did not run: see runbook step 10`, because the launcher prints one constant class per run:
  an expired or revoked token and the subscription's usage limit both read `the audit failed: the
  model's run or its result file`, so the step cannot tell them, a failed preflight or a managed-settings
  path apart; the launcher's own line above it in the summary names what it can, and runbook step 10
  says what each means. *Residual:* `.github/scripts/install-claude-code.sh`'s own `::error title=Claude
  Code CLI::...` lines (the tarball against its pin, a managed policy on the runner) name no runbook
  step; the runbook's step 11 names them. The script is shared with the AI reviewer's workflow, so
  naming the audit's runbook step there is a change of its own. *Settled in round F, below.*

**Review round F of PR 5c (2026-11-25).** Round E's two residuals, each held by `check.AuditWorkflow`
and cases of its test:

- **Every tool run of the checks job is under a timeout of its own.** Rows 3 to 5 now run as rows 6 to
  15 do: each run of govulncheck (8 minutes, the module and `tools/` each), osv-scanner (8), gitleaks (15),
  zizmor (4) and actionlint (5) is `timeout <N>m <tool> ... || rc=$?`, records its exit in
  `<name>.exit` beside its JSON output and stderr, and then records rc 124 as `<check> timed-out` in
  `not-run.txt` with its `limits.txt` line, and any other non-zero exit that is no finding as `<check>
  tool-failed`. The check ids are `dependencies` (rows 3 and 4), `history-secrets` (gitleaks) and
  `workflows` (zizmor and actionlint). The check holds every run of govulncheck, osv-scanner, gitleaks,
  zizmor, actionlint, scorecard, trivy, cosign, `gh attestation verify` and `go test` in every checks
  step but the tool download: `timeout <N>m` or `<N>s` before the tool and `|| rc=$?` after it on its
  logical line. A tool the go command runs (`go -C tools run .../actionlint`, `go tool ... actionlint`) is
  matched by its last path element; row 14's `go test`, inside its container's `sh -c`, is bounded by the
  `timeout 12m docker start ... || rc=$?` line of a step that must hold one; a line that only echoes a
  quoted text runs no tool. The steps' `timeout-minutes` are unchanged: each row's own timeouts fit its
  step's 20 or 10 (the fit rule), and the job's steps still add up to 345 of its 355.
- **The exit codes that are findings**, read from each tool's pinned source: govulncheck v1.10.0 exits 0
  with `-format json` whatever it finds (`cmd/govulncheck/doc.go`, Exit codes; only the text handler
  returns the exit-3 error), and 2 on bad usage, so every non-zero exit of it is tool-failed; osv-scanner v2.7.1
  exits 1 when it finds a vulnerability and 127 to 130 on a failure (`cmd/osv-scanner/internal/cmd/run.go`);
  actionlint v1.7.12 exits 1 on a problem found, 2 on a bad option and 3 on a fatal error
  (`command.go`); zizmor v1.33.1 exits 11 to 14 by the highest finding's severity and 1, 2 or 3 on an
  error, bad arguments or no inputs (`docs/usage.md`, Exit codes; only SARIF, `--no-exit-codes` and
  `--fix` drop the finding codes); gitleaks v8.30.1 exits `--exit-code` (default 1) when it finds a leak
  and 1 on every error (`cmd/root.go`, its fatal log), so the workflow passes `--exit-code 2` and a leak is
  2, an error 1. Without that, a gitleaks that failed before writing its report would read as a finding
  with no report, and so as clean. *Residual:* a hang inside a tool's own subprocess that ignores
  `SIGTERM` outlives `timeout`'s signal; coreutils' `timeout` sends no `SIGKILL` unless asked
  (`--kill-after`), so such a run still reaches the step's backstop. None of the five tools is known to
  ignore it.
- **The install step names its runbook step.** The model job's call of the shared install script is
  `if ! .github/scripts/install-claude-code.sh "..." "..." "..."; then`, `echo "::error title=Audit
  model::the Claude Code CLI did not install: see runbook step 11"`, `exit 1` and `fi`, each on a line of
  its own; the script's own two lines stay above it in the summary and the script is unchanged, so the AI
  reviewer's workflow is not touched. The check holds the branch whole: removed, without its `exit 1`, or
  run together onto the echo's line, it is refused.
- **What stays open.** An expired or revoked subscription token and the usage limit still share the model
  step's one line (round E): the launcher prints one constant class, so PRD #175's "A failed run is
  visible" box stays open on that alone.

**Review round H of PR 5c (2026-11-25).** `check.AuditWorkflow` holds rows 3 and 5's exit codes as
round F reads them from the pinned sources: gitleaks's `gitleaks git` run carries `--exit-code 2` and its
tool-failed branch is `elif [ "${rc}" -ne 0 ] && [ "${rc}" -ne 2 ]; then`; zizmor's is `elif [ "${rc}"
-ne 0 ] && { [ "${rc}" -lt 11 ] || [ "${rc}" -gt 14 ]; }; then`; govulncheck's two are `elif [ "${rc}"
-ne 0 ]; then`, and any govulncheck branch that excuses a further exit (`-ne 0 ] && ...`, such as text
mode's 3) is refused, so neither of its two runs can read an error as a finding. Each branch is a whole
line, and each message names its tool.

**Review round I of PR 5c (2026-11-25).** The reviewer's and the auditor's findings on the whole branch.
The invariant behind them: nothing in the checks job ends the job before the encrypt step, a check that
did not run is recorded in `not-run.txt`, never reported clean, and a real verification failure is a
finding, never a limit. Each is held by `check.AuditWorkflow` and a case of its test:

- **B1, cosign's refusal exits.** cosign v3.1.5 maps `verify`'s errors to exit codes in
  `cmd/cosign/errors/exit_code_lookup.go`, with the constants in `cmd/cosign/errors/exit_codes.go`:
  `ErrNoSignaturesFound` 10, `ErrImageTagNotFound` 11, `ErrNoMatchingSignatures` 12,
  `ErrNoCertificateFoundOnSignature` 13; `cmd/cosign/cli/verify/verify.go` wraps the error it returns
  with that lookup, and every other error, a network failure included, is 1. Row 7 read only 1 as a
  finding, so a missing or non-matching signature read as `tool-failed`. Its `cosign verify` branch is now
  `elif [ "${rc}" -eq 1 ] || { [ "${rc}" -ge 10 ] && [ "${rc}" -le 13 ]; }; then`, whole on its line.
  `cosign verify-attestation` does not wrap its error, so 1 stays its one finding exit; `gh attestation
  verify` keeps 1 too. A network failure of either cosign command is 1 as well: it reads as a finding
  the maintainer confirms, which fails closed.
- **M1, every loop with a timeout has a budget.** Row 9's archive loop had none: six archives of up to
  2 + 5 minutes against the step's 20. It now stops new archives at `if [ "${SECONDS}" -ge 720 ]; then`
  with a limits line, and the check holds rows 9 and 14 to the budget rule rows 7 and 13 had. `fit`
  refuses a loop that holds a `timeout` and has no budget at the head of its body; the one exception is
  a `for` over literal words (row 7's two cosign attestations) in a step that has a budget, whose
  timeouts it counts once per word.
- **M2, row 14's staging is bounded.** The tree's extraction, the staging create, both `docker cp`s and
  the commit each run under a `timeout` of their own with `|| rc=$?`, record `fuzzing timed-out` or
  `fuzzing tool-failed`, and end the step with `finished` and `exit 0` when the rest needs what failed;
  each target's create is under `timeout 2m` and records its own exit; the pull's timeout is
  `fuzzing timed-out`; and no target starts after the step's 25th minute. The check holds the step under
  the `bounded` rule (check `fuzzing`) and the loop budget, and pins the create through its `|| rc=$?`.
  (Since issue #1016 a time gate replaces the 25-minute loop budget: see the amendment of 2026-12-15
  under The containers.)
- **L1, every docker command is bounded.** Rows 11, 13 and 14's post-run `docker kill`, `inspect`,
  `rm`, `rm -f` and `image rm` ran with no timeout. Each now runs right after `timeout <N>` and ends in
  `|| rc=$?`, or in `|| true` for a command that only cleans up; row 11's exit-state read records its
  exit and branch. The check refuses any docker command of the checks job without both. Row 11's
  timeout-minutes is 13 (its own timeouts are 12), and the job's steps now add up to 348 of its 355.
- **L2, a failed download is no checksum finding.** A failed or empty download left `checksums.txt`
  absent, the filtered list empty and `sha256sum` exiting 1, a false `verification-failed`. The download
  now sets `rel_ok`: 0 on a timeout, a failure or a missing `checksums.txt` (`release-integrity
  results-missing` with its limits line), and the filter, the checksum check, the listing and the
  per-file attestations run only inside `if [ "${rel_ok}" -eq 1 ]; then`. The checksum finding needs a
  non-empty list: `elif [ "${rc}" -eq 1 ] && [ -s "${out}/checksums.filtered" ]; then`.
- **L3, a tool that failed is a check that did not run.** scorecard, trivy (default `--exit-code 0`)
  and `docker pull` exit non-zero only on an error, and only 124 was branched. Each run is now followed by
  `elif [ "${rc}" -ne 0 ]; then` recording `scorecard`, `image-pull` or `image-scan tool-failed`, and
  trivy's timeouts are `image-scan timed-out` in `not-run.txt` as well as their limits line.
- **L4, an archive without its binary is no scan.** `head` creates the binary's file whatever `tar`
  gives it, so row 9's `find` counts a member only with `-size +0`, and an archive with none is
  `results-missing`.
- **L5, latest.txt is shape-checked.** `latest_release` and `latest_digest` are blanked unless they are
  `^v[0-9]+\.[0-9]+\.[0-9]+$` and `^sha256:[0-9a-f]{64}$`, as `tag_digest` is.
- **L6, an unexpected ruleset ID does not end the step.** Row 15 records `supply-chain
  unexpected-ruleset` in `not-run.txt` and goes on with `continue`, never `exit 1`. *Amended in review
  round K:* `unexpected-ruleset` is no why id, so the ID is now the limits line `supply-chain: a ruleset ID
  that is no number was not read`.
- **S4, an unresolved digest is recorded.** The `else` of `if [ -n "${tag_digest}" ]` records
  `release-integrity tool-failed` and a limits line naming the signature and attestations it did not
  verify. *Amended in review round K:* the limits line alone, since the file checks may have run.
- **S5, the model downgrades on the exit code alone.** The `security-audit-run` skill lets the model
  report a `verification-failed` as a limit only when the command's `.exit` file records a code other
  than the refusal codes above; stderr is context, never a reason, because the registry's, Sigstore's and
  GitHub's text in it can be shaped in part by whoever tampered with the image. Its rows 6, 8 and 10 name
  their new `tool-failed` records. *Amended in review round K:* never downgraded (N3).
- **N1.** The fixture's cosign pin is v3.1.5's, as the workflow's.

*Accepted residual (N3, unchanged):* `timeout` sends no `SIGKILL` (`--kill-after`), as round F records:
the host tools are Go programs that exit on `SIGTERM`, and a container whose `docker start` times out is
followed by `docker kill`.

*Loop budgets and their last iteration.* A `${SECONDS}` budget at the head of a loop's body stops only new
iterations, so a step's worst case is the later of the time before its loop and the budget plus one
whole iteration, plus the timeouts after the loop. In the workflow: row 7, max(11, 20 + 2) + 18 = 40 of
50 minutes; row 9, 12 + 7 = 19 of 20; row 13, max(4.5, 12 + 6) + 1 = 19 of 20 (its budget is 12
minutes, not 15, for this); row 14, max(18.5, 25 + 16) + 1 = 42 of 45. `fit` counts the budget and every
timeout outside the loop, not the last iteration, so it does not yet hold this bound; review round J
does.

**Review round J of PR 5c (2026-11-25).** Round I's own record left two holes in `fit`: it counted a
loop's budget but not the iteration begun just before it, and a shell function's timeout once, however
often the step called it. Row 15's `read_api` holds `timeout 2m gh api` and runs more than 25 times in a
15-minute step. Each is held by `check.AuditWorkflow` and a case of its test:

- **The sound bound.** `fit` walks the step's script in order as one sum `T` of its timeouts. A
  timeout outside its loops and functions adds once; a `case` adds its longest arm, since one arm runs
  (row 9's `tar` or `unzip`). A loop whose body holds a budget `B`, with its body's timeouts `T_iter`,
  sets `T` to `max(T, B + T_iter)`: everything before the loop's last iteration ended before that
  iteration began, below `B`, and the iteration runs to its own timeouts at most. What follows the loop
  adds to `T`, so a second budgeted loop is bounded the same way. A literal-word loop with no budget
  still counts `n * T_iter`, and any other loop with a timeout is still refused. The bound is strictly
  below the step's `timeout-minutes` or the check names it in seconds, with its parts.
- **The function budget.** A shell function whose body holds a `timeout` holds its own budget, `if [
  "${SECONDS}" -ge <seconds> ]; then` on a line of its own at the head of its body (past its `local`
  lines), or the check refuses it, by name, as `with no function budget`. A budgeted function counts
  once as `max(T, B + one call's timeouts)`, never per call. That is sound because the budget is tested
  before the call's timeout: the last call that reads begins below `B` and ends within its timeouts, every
  later call returns at once, and every timeout outside the function that runs between calls ran before
  that last call or adds after it.
- **Row 15's fix.** `read_api` stops at `if [ "${SECONDS}" -ge 720 ]; then`, records the endpoint it did
  not read in `read-refused.txt` and returns 0; the step's end already names `read-refused.txt` in the
  limits as "not run (read refused)". Its bound is 12 + 2 = 14 of 15 minutes: the step's other commands
  (`grep`, `jq`, `git`) run under no timeout, as before.

The checks job's bounds, in seconds, the fixture's and the workflow's alike: row 7, max(660, 1200 + 120)
+ 1080 = 2400 of 3000 (40 of 50 minutes); row 8, 840 of 900; row 9, 0 + 720 + 420 = 1140 of 1200; row 13,
max(270, 720 + 360) + 60 = 1140 of 1200; row 14, max(1110, 1500 + 960) + 60 = 2520 of 2700; row 15, 720
+ 120 = 840 of 900. The job's steps still add up to 348 of its 355 minutes. (Row 14's bound is
2639 of 2700 since issue #1016's time gate: see the amendment of 2026-12-15 under The containers.)

**Review round K of PR 5c (2026-11-25).** The reviewer's and the auditor's findings on round J. The
invariant: `not-run.txt` means the check did not run, and every line of it is one the publish core can
render, since a result it refuses publishes no report. Each is held by `check.AuditWorkflow` and a case
of its test:

- **B1, a part is no whole verdict.** Rows 7, 13 and 14 wrote a part that timed out or failed (one
  file's attestation, the image's signature, one hostile run, one fuzz target) as the whole check not
  run, so a tampered archive with a deleted image tag gave a finding of a check recorded `ran: false`,
  which the core refuses. Each step now sets `ran_any=0` before its first part and `ran_any=1` right
  after each part's exit, records each part's timeout or failure as a limits line of the check, and ends
  with `if [ "${ran_any}" -eq 0 ]; then echo "<check> tool-failed" >> "${results}/not-run.txt"; fi`. The
  step-level download, pull and staging records before any part ran keep their not-run lines. The check
  refuses, in those three steps, a not-run line inside a loop, one outside the loops after the first
  `ran_any=1` (the end record aside), a part's exit inside a loop with no `ran_any=1` after it, and a
  step with no end record after its last `ran_any=1`. *Corrected in review round L:* this left row 7's
  download writing its not-run line in its own branch while the image half still ran, and rows 13 and 14
  counting a failed create as a part that ran. Since round L a step writes a not-run line only at its end,
  when no part ran, or right before the `exit 0` of a failure before any part ran (rows 13 and 14's pull
  and staging); row 7's download writes a limits line and the why (round L, below). Row 13's run that hangs the CLI is the limits line
  `<run> timed out after 60 seconds, a finding candidate of the run`, with exit 124 in its `.exit` file,
  which the skill reads as a finding candidate. The skill adds the belt and braces: a check with any
  finding, or any `verification-failed.txt` line, ran, and any not-run line of it goes to the limits.
- **B2, why ids outside the vocabulary.** `fuzzing unexpected-target` and `supply-chain
  unexpected-ruleset` are no why id of `whyNotRun`, so the core refused the result. Both are limits lines
  now, and the check holds every not-run line of the checks job to the shape `echo "<check id> <why id>"`
  and its why id to a list its test pins equal to `whyNotRun` in
  `ci/auditpublish/internal/publish/vocabulary.go`.
- **L4, a malformed checksums.txt.** A non-empty `checksums.txt` with no well-formed line filtered to an
  empty list and read as `tool-failed`. It is now `release-integrity verification-failed` with the limits
  line `release-integrity: checksums.txt holds no well-formed line`, right after the filter.
- **S2, budget skips are no refused reads.** `read_api`'s budget wrote the reads it did not reach to
  `read-refused.txt`, which sends the maintainer to a permission that is fine. They go to
  `read-skipped.txt`, which the step's end names in a limits line of its own.
- **N3, the skill's row 7.** Its downgrade condition was vacuous (the workflow writes
  `verification-failed` only on the refusal codes); the skill now says never to downgrade one, and to use
  the `.exit` files to name the command that refused.
- **The fit tripwire's holes (auditor L2, reviewer S1).** `fit` now refuses: (a) a `timeout` whose
  duration is no `<N>`, `<N>s` or `<N>m` before its command (`timeout 1h`, `1.5m`, `-k 5 50m`, which it
  counted as 0 or as the flag's 5 seconds); (b) a loop on one line, a loop with `do` on a line of its own,
  and any other loop header that is no `auditLoopStart`; (c) inside a budgeted loop's body, an inner loop
  with a timeout that is neither budgeted nor over literal words, and a literal-word inner loop with no
  budget counts its timeouts once per word; (d) a `timeout` that `xargs` or `find -exec` runs once per
  argument. *Corrected in review round L:* (b) and (d) are closed only for the shapes round L refuses: a
  loop header after `&&` or `;`, and `xargs timeout ...` or `find ... -exec timeout ... {} +` with nothing
  between, passed round K's check (K3, K4).

*Accepted residuals of the text tripwire*, which `fit` does not hold: an outer loop's timeouts around a
budgeted inner loop (counted once, not per outer iteration); a budget that is not at the head of a loop
body; commands under no timeout, counted as zero; loops inside a `case` arm; nested budgeted loops, and
budgeted functions, beyond round J's rule; and a timeout reached through anything but its own command
line (a variable that holds the command, `eval`, a script file). The numbers are unchanged: every
step's bound is round J's, and the job's steps add up to 348 of its 355 minutes. The PRD's box "A failed
run is visible" stays unticked, for milestone 3, and rows 9 and 10, which also write a part's failure to
`not-run.txt`, are left as they are: the B1 rule is scoped to rows 7, 13 and 14. *Amended in review
round L:* rows 3, 5 and 11 do so too (round L, below).

**Review round L of PR 5c (2026-11-25).** The reviewer's and the auditor's findings on round K. Each is
held by `check.AuditWorkflow` and a case of its test:

- **K1 (auditor M1), row 7's download is no whole verdict.** Its three branches wrote `release-integrity
  timed-out`, `tool-failed` or `results-missing` to `not-run.txt`, and the image half ran after them, so a
  release with no `checksums.txt` and a tampered image signature gave a not-run line beside a
  `verification-failed.txt` line of the same check, which the core refuses. Each branch now sets
  `why=timed-out`, `why=tool-failed` or `why=results-missing` and writes a limits line (the failed
  download one of its own, `release-integrity: the release download failed with exit ${rc}`, the
  auditor's N1), and the step's end writes `release-integrity ${why:-tool-failed}` only when `ran_any` is
  still 0. The check refuses, in rows 7, 13 and 14, a not-run line anywhere but the step's end record
  unless it ends the step in one of round M's two shapes (M1, below: round L's own rule let any message
  and any `if`, `elif`, `else` or `fi` line stand between the record and an `exit 0`); it accepts a
  `${why:-<id>}` record only when its default and every line of the step that names `why` as a shell word
  (since round M, M2; round L saw only assignments), each `why=<why id>` on a line of its own, are why ids
  of `whyNotRun`.
- **K2, a failed create is no run.** Rows 13 and 14 set `ran_any=1` right after the create's exit, so a
  step whose every create failed read as a check that ran clean. `ran_any=1` now follows the start's
  exit, after the create's `continue` guard (round M, M5, dropped a second one right after that guard);
  the check refuses it right after a `.create.exit` and still demands it right after the start's.
- **K3, a loop header after `&&` or `;`.** A loop word after a blank or an operator is a loop header
  `fit` must follow, and it refuses one that is no `auditLoopStart`.
- **K4 (auditor L1), a timeout per argument or in a quoted string.** `fit` refuses a `timeout` that
  `xargs` or `find -exec`/`-execdir` runs, whatever stands between the runner and the timeout, and a
  `timeout` inside a quoted string (`sh -c 'timeout 50m true'`), which a shell the step starts would run.
- **K6.** Row 13's limits line `hostile-inventories: ${run} timed out after 60 seconds, a finding
  candidate of the run` is held whole.
- **K7.** The check's list of why ids and `whyNotRun` are pinned equal in both directions.

*Accepted residuals*, besides round K's: a `timeout` invoked by its path (`/usr/bin/timeout`), and other
runners that run a command once per argument, such as `parallel`, which `fit` does not see. **K5:** rows
3 (`dependencies`: govulncheck on the module and the tools, osv-scanner), 5 (`workflows`: zizmor,
actionlint), 9 (`binary-vulnerabilities`), 10 (`image-scan`) and 11 (`image-runtime`) can still write a
part's failure as the whole check's not-run line while another part of the check has a finding; the
skill's paragraph "A check that ran, and one that did not" is the only guard there. Applying `ran_any` to
those rows is a milestone 3 follow-up. The numbers are unchanged: no timeout moved, every step's bound is
round J's, and the job's steps add up to 348 of its 355 minutes.

**Review round M of PR 5c (2026-11-25).** The reviewer's suggestions and the auditor's low findings on
round L; nothing blocked. Each test-side one is held by `check.AuditWorkflow` and a case of its test:

- **M1 (reviewer S1, auditor L-1), a step's end is one of two shapes.** Round L's rule took any `exit 0`
  it reached as the step's end, so a finding written beside the not-run line, a guard narrowed to
  `-eq 124`, an `exit 0` in an `else` and a never-taken branch before the guard all passed. In rows 7, 13
  and 14 a not-run line other than the end record now stands either (i) in one branch with only messages
  after it, then `echo "finished"` and `exit 0` (row 13's `image-not-pulled`, row 14's `no-fuzz-targets`
  and pull), or (ii) in an `if [ "${rc}" -eq 124 ]` or `elif [ "${rc}" -ne 0 ]` branch, with messages,
  records and that `elif` up to the branches' `fi`, then exactly `if [ "${rc}" -ne 0 ]; then`,
  `echo "finished"` and `exit 0` (rows 13 and 14's staging). A message there is a limits line
  (`>> "${results}/limits.txt"`) or an `echo "::error ..."`; a line with `$(` or a backtick, an `else`,
  any other guard or file is refused, and the message quotes it.
- **M2 (auditor L-2), every word `why`.** Round L saw only assignments: `read -r why <
  "${out}/download.stderr"` would have made gh's stderr the why id the core refuses. In a step with a
  `${why:-<id>}` record, every line that names `why` as a shell word, outside comments, messages and that
  record, must be `why=<why id>` on a line of its own (no `read`, `printf -v`, `for why in`, `mapfile` or
  `${why:=...}`). A step or job `env:` key `why` was already refused, as a variable the env reader does
  not understand.
- **M3 (reviewer S2).** The test's why-id list is a copy, so sorting it races with no parallel case.
- **M4.** Row 7 sets `why=tool-failed` before its first part, so no inherited value reaches the end record.
- **M5.** Rows 13 and 14 set `ran_any=1` once per started run, right after the start's exit.

*Kept as is:* the `# shellcheck disable=SC2100` directive above `why=results-missing` (added in round L),
scoped to that line and explained on it: shellcheck reads `results-missing` as a subtraction of the
variable `results`, and quoting the three ids instead would need another change to the check's
`why=<id>` shape. Quoting them is a later option. The numbers are unchanged: the job's steps add up to 348
of its 355 minutes.

**Review round N of PR 5c (2026-11-25): the AI review of PR #565.** The reviewer and the auditor weighed
the AI reviewer's ten points. Each fix on the test side is held by `check.AuditWorkflow`, whole-line in
its step, and by a case of its test:

- **Point 4, row 15's dashboard read.** `issues?state=all&creator=renovate[bot]` read one page of 100
  items, pull requests included, and the dashboard, the oldest item, would fall off that page silently
  once there were more than 100. The read is now `state=open` through `[.[] | select(.pull_request ==
  null)]`, and a read that exited 0 with an empty array writes `supply-chain: no open Renovate Dependency
  Dashboard issue was found` to the limits.
  *Amended 2026-11-27 (issue #660):* row 15's open Renovate pull requests were read through
  `search/issues?q=repo:...+is:pr+is:open+author:app/renovate`, which answered the first audit run with
  the Dependency Dashboard issue and no pull request. They are now listed through the pulls endpoint,
  `repos/{owner}/{repo}/pulls?state=open`, one page of 100 at a time, kept to `renovate[bot]`'s with the
  named fields alone, for ten pages at most. A page skipped or refused ends the pages before any count is
  read; a page whose `.count` is no number (so `[ "" -lt 100 ]` would be false and the loop would read
  on) writes `supply-chain: page ${page} of the open pull requests answered no count` to the limits and
  ends them; a page of fewer than 100 is the last; and a full tenth page writes `supply-chain: the tenth
  page of 100 open pull requests was full: Renovate's past it, if any, were not read`, since the loop
  never knows whether an eleventh holds anything. `check.AuditWorkflow` pins, whole-line and in order, the
  read, the exit and refusal stop, the count read with its guard and limits line, the under-100 test and
  the ten-page limit with its limits line, and refuses `search/issues` in the step.
- **Point 10, row 9's failed unpack.** After a non-zero unpack the loop still counted and scanned the part
  of a member `head -c` had written, and a 124 was recorded as `tool-failed`. The branch now records 124
  as `timed-out` and any other exit as `tool-failed`, writes `binary-vulnerabilities: ${name} was not
  scanned: its unpack exited ${rc} (141: the 128 MiB cap, 124: the 2-minute timeout)` to the limits and
  goes on to the next archive (`continue`). An archive set that all failed still leaves `found` at 0 and
  adds `results-missing`. Row 9 stays in K5's residual list.
- **Point 2.** The PRD's sum of the checks job's steps is 348 of 355, not 345. The comments found false
  or stale (the corpus test's regular-file reason, the round E sums, `fit`'s doc comment, which now states
  that a literal-word loop counts once per word only in a step that holds a budget and only when its body
  starts no loop, and row 7's step comment, `max(11, 20 + 2) + 18 = 40` of 50) are corrected.

*Kept as advice:* point 3 (a white-box test in `writeartifact_internal_test.go`, a convention point) and
point 9 (doc comments that chronicle the review rounds). *Text-tripwire residual*, besides round L's:
point 5, `containerStarts` trusts the variable name a `docker start` names (today every start follows a
hardened create), and the auditor's note that `fit`'s shell-function branch never runs `innerLoops` on a
function's body. The numbers are unchanged: no timeout moved, and the job's steps add up to 348 of its 355
minutes.

### The runner image: the move to ubuntu-26.04 (issue #568, amended 2026-11-25)

Renovate's PR #561 moves the workflow's three jobs from `ubuntu-24.04` to `ubuntu-26.04`. Its CI fails
by design, on three jobs: **Test**, where `TestScheduledSecurityAuditWorkflow` reports for each job
`runs-on is "ubuntu-26.04", want ubuntu-24.04, never a moving image: the wrapper's option analysis
assumes its GNU coreutils (ADR 0040)`; **Lint shell scripts and workflows**, where actionlint reports
`label "ubuntu-26.04" is unknown` (`[runner-label]`) on lines 34, 217 and 463 of PR #561's head, before
PR #565 (on `main` the three `runs-on` lines are now 35, 1254 and 1535); and **Lint**, which only
reports that `lint-shell` failed (run 45504245044 of 2026-11-24). The maintainer decided on 2026-11-25
to plan the move with this amendment rather than close the PR outright.

*Amended by issue #608 (2026-11-25):* two image probes ran, and two of their facts break the plan below:
the switch to GNU coreutils and the AppArmor profile as written. The audit stays on `ubuntu-24.04` until
a trigger, and the move takes another route; both are recorded under "The probes, the decision to stay
and the move's route" at the end of this section. Where that text and the text before it differ, it
holds.

**Decision.** The audit **stays on `ubuntu-24.04` until two conditions hold**, and then moves in **one
pull request** that changes the image, the GNU coreutils it relies on, the Ubuntu packages and their
pins, and the pin test together:

1. **actionlint knows the label.** A release of actionlint that lists `ubuntu-26.04` is pinned in
   `tools/go.mod`. ADR 0022 refuses an actionlint configuration file (`dev/actionlint.sh`, `test/lint`,
   `test/architecture`'s make-lint test), so declaring the label in `.github/actionlint.yaml` is no way
   around it without an amendment to ADR 0022, which is the maintainer's choice (below).
2. **The image probe has run** (below) and settled every fact this section marks *unconfirmed*.

On the new image, **every job switches the image to GNU coreutils first after checkout**, with the
switch Ubuntu documents, and the GNU check holds in every job, so the wrapper's option analysis, its
command paths under `/usr/bin` and the workflow's own guards (`sha256sum --check --strict`, `stat -c`,
`od`, `tr`, `ls -A`, `install`, `timeout` and its exit 124, `head -c` and its exit 141, `/usr/bin/test`)
keep running the implementation they were written and reviewed against.
PR #561 is then **closed, replaced** by that pull request: the image cannot move alone, since the
pinned `.deb`s are noble's and the pin test wants `ubuntu-24.04`, and nobody pushes to Renovate's branch.
Until then `ubuntu-24.04` is safe: the runner-images README lists it as available, with no deprecation
notice (read 2026-11-25), and the workflow does not merge its schedule before milestone 3 anyway.

**The facts** (public sources, each read 2026-11-25):

- **`ubuntu-26.04` is generally available.** The runner-images README lists `ubuntu-26.04` (and
  `ubuntu-latest`) for Ubuntu 26.04 x64; its preview label was removed on 2026-09-17 (commit `a99056ad72`,
  "Preview label for ubuntu26 removal", PR actions/runner-images#14739), and `ubuntu-latest` was
  associated with it on 2026-11-24 (commit `e015a08e76`, PR actions/runner-images#15381). The
  announcement actions/runner-images#14748 says "Ubuntu 26.04 has completed its public preview period and
  is generally available for production workloads", with the `ubuntu-latest` migration rolled out from
  2026-10-19 to 2026-11-19. Sources: <https://github.com/actions/runner-images/blob/main/README.md>,
  <https://github.com/actions/runner-images/issues/14748>. (So every workflow of ours on
  `ubuntu-latest` already runs on 26.04: the pin test's "never a moving image" is borne out.)
- **The image** (`images/ubuntu/Ubuntu2604-Readme.md`, blob `58bb856f8f`, image version
  `20261116.202.1`; <https://github.com/actions/runner-images/blob/main/images/ubuntu/Ubuntu2604-Readme.md>),
  beside 24.04's (`Ubuntu2404-Readme.md`, image `20261116.376.1`):

  | Tool | `ubuntu-24.04` | `ubuntu-26.04` |
  |---|---|---|
  | OS | 24.04.5 LTS | 26.04.1 LTS |
  | Kernel | 7.0.0-1017-azure | 7.0.0-1020-azure |
  | `coreutils` package | 9.4-3ubuntu6.3 (GNU) | 9.5-1ubuntu2+0.0.0~ubuntu25, the **meta package** (below) |
  | Bash | 5.2.21 | 5.3.9 |
  | Docker server and client | 28.0.4 | 29.4.2 |
  | Git | 2.56.1 | 2.56.1 |
  | jq | 1.7 | 1.8.1 |
  | GitHub CLI | 2.104.0 | 2.104.0 |
  | sudo package | 1.9.15p5 | 1.9.17p2 (classic sudo) |
  | Go in the tool cache | 1.25.14, 1.26.11, 1.27.4; default 1.26 (`toolset-2404.json`) | 1.25.14, 1.26.11, 1.27.4; default 1.26 (`toolset-2604.json`) |

- **Coreutils: uutils by default, GNU beside it.** On 26.04 (resolute) the `coreutils` package is the
  `coreutils-from` source's meta package, version `9.5-1ubuntu2+0.0.0~ubuntu25`, which depends on
  `coreutils-from-uutils | coreutils-from-gnu`
  (<https://packages.ubuntu.com/resolute/coreutils>, <https://launchpad.net/ubuntu/+source/coreutils-from>).
  `coreutils-from-uutils` (0.0.0~ubuntu25) depends on `rust-coreutils` and on `gnu-coreutils`
  (<https://packages.ubuntu.com/resolute/coreutils-from-uutils>); `rust-coreutils` is 0.8.0-0ubuntu3 in
  the release pocket (<https://packages.ubuntu.com/resolute/rust-coreutils>) and
  0.10.0-1ubuntu2~26.04.1 in `resolute-updates` and `resolute-security` (their `main/binary-amd64`
  `Packages` indices on <https://archive.ubuntu.com/ubuntu/dists/>); GNU coreutils is the `gnu-coreutils`
  binary of the `coreutils` source, 9.7-3ubuntu2 in the release pocket and 9.7-3ubuntu2.1 in
  `resolute-updates` (<https://launchpad.net/ubuntu/+source/coreutils>), and installs every tool the
  wrapper runs as `/usr/bin/gnu<tool>` only (`/usr/bin/gnucat`, `/usr/bin/gnusort`, ...;
  <https://packages.ubuntu.com/resolute/amd64/gnu-coreutils/filelist>), while `coreutils-from-gnu`
  installs the plain `/usr/bin/<tool>` names (<https://packages.ubuntu.com/resolute/all/coreutils-from-gnu/filelist>).
  `coreutils-from-gnu` is `Architecture: all`, version `0.0.0~ubuntu25`, `Pre-Depends: gnu-coreutils`,
  in the **release pocket `resolute` only** (not in `resolute-updates` or `resolute-security`), at
  `pool/main/c/coreutils-from/coreutils-from-gnu_0.0.0~ubuntu25_all.deb` with SHA-256
  `862be75c7dd5d92815f2b80149bbcf819d11d21b1dba734f62b545bc5acb0eb7` (resolute's
  `main/binary-amd64/Packages`); its `/usr/bin/<tool>` names are **relative symlinks** to
  `gnu<tool>` (`./usr/bin/cat -> gnucat`, `./usr/bin/sha256sum -> gnusha256sum`,
  `./usr/bin/test -> gnutest`, `./usr/bin/[ -> gnu[`, `./usr/bin/readlink -> gnureadlink`, from
  `dpkg-deb -c` of that `.deb`, whose digest matched). The wrapper's `exec` of `/usr/bin/<tool>` and
  bubblewrap's `--ro-bind / /` follow the links, and no layout check in `ci/internal/audit` refuses a
  symlinked command path; the probe confirms the installed layout with `readlink -f`. GNU `test`
  ignores `--version` (`/usr/bin/gnutest --version` prints nothing and exits 0, while `/usr/bin/gnu[
  --version` prints `[ (GNU coreutils) 9.7`; the auditor's check on a 26.04.1 host), so the GNU check
  treats `test` apart (below).
  The 26.04 release notes: "The core utilities of the operating system are now provided by the
  `rust-coreutils` package", "Because `rust-coreutils` are not fully compatible yet, we continue to
  provide the classic GNU utilities as well", the switch `sudo apt install coreutils-from-gnu
  coreutils-from-uutils- --allow-remove-essential`, and "the `cp`, `mv`, and `rm` utilities are still from
  GNU in `rust-coreutils`" (<https://documentation.ubuntu.com/release-notes/26.04/summary-for-lts-users/>).
  **Evidence from this image:** actions/runner-images#15004 (open). Its maintainers reproduced it on
  26.04 and not on 22.04 or 24.04, and explain (comment of 2026-10-21,
  <https://github.com/actions/runner-images/issues/15004#issuecomment-6312915936>): "The ACL itself is
  applied correctly: actual writes and connections to the D-Bus socket are denied with EACCES. The
  failure is caused by the Rust-based test implementation shipped by default in Ubuntu 26.04
  (rust-coreutils/uutils 0.10.0). Its test -w check currently examines the standard file mode bits but
  does not account for POSIX ACL entries, so it incorrectly reports the socket as writable." So the
  kernel enforces the ACL and uutils' `/usr/bin/test -w` misreports it: a permission guard written for
  GNU answers wrongly under uutils on this very image, and the image runs `resolute-updates`' 0.10.0,
  not the release pocket's 0.8.0. **Unconfirmed:** that the image installs the uutils alternative is so
  far reported by the runner-images maintainers only (its README names the meta package alone; apt's
  default is the first alternative, uutils); the probe quotes it, and what `/usr/bin/<tool> --version`
  prints there.
- **sudo.** The release notes say "The `sudo-rs` tool is now the default `sudo` provider" (since
  25.10); the image lists the classic `sudo` package, 1.9.17p2-1ubuntu3.2, which only recommends
  `sudo-rs` (<https://packages.ubuntu.com/resolute/sudo>). **Unconfirmed:** which program `/usr/bin/sudo`
  is on the runner (`readlink -f /usr/bin/sudo`, `update-alternatives --display sudo`), and whether the
  runner user's rule is still `/etc/sudoers.d/runner` alone.
- **bubblewrap and socat** are not in the image's package table; resolute ships bubblewrap
  `0.11.1-1ubuntu0.3` and socat `1.8.1.1-1ubuntu0.1` on amd64, both in the security pocket
  (<https://packages.ubuntu.com/search?keywords=bubblewrap&searchon=names&suite=resolute&section=all>,
  <https://packages.ubuntu.com/search?keywords=socat&searchon=names&suite=resolute&section=all>); the pins
  today are noble-updates' 0.9.0-1ubuntu0.3 and 1.8.0.0-4ubuntu0.1.
- **AppArmor** in resolute is `5.0.0~beta1-0ubuntu7`
  (<https://packages.ubuntu.com/search?keywords=apparmor&searchon=names&exact=1&suite=resolute&section=all>).
  **Unconfirmed:** whether the runner still sets `kernel.apparmor_restrict_unprivileged_userns=1`;
  whether `abi <abi/4.0>` still loads under AppArmor 5; and whether an Ubuntu profile already attaches
  to `/usr/bin/bwrap`, such as a `bwrap-userns-restrict` profile in `/etc/apparmor.d` (the release notes
  say only that AppArmor "now includes many new profiles for applications", since 25.04).
- **actionlint knows no `ubuntu-26.04`.** The pin is `github.com/rhysd/actionlint v1.7.12` in
  `tools/go.mod`, which is also its latest release (2026-03-30;
  <https://github.com/rhysd/actionlint/releases>). `rule_runner_label.go` on its `main` lists
  `ubuntu-24.04`, `ubuntu-24.04-arm`, `ubuntu-22.04`, `ubuntu-22.04-arm`, `ubuntu-slim` and the
  `ubuntu-latest` sizes, and maps `ubuntu-latest` to 24.04's compatibility set
  (<https://github.com/rhysd/actionlint/blob/main/rule_runner_label.go>). The label is asked for in
  issue rhysd/actionlint#682 (open) and added by pull requests rhysd/actionlint#723 and #743 (open,
  unmerged); rhysd/actionlint#719 asks whether the project is still maintained, and the last commit on
  its `main` is of 2026-04-19 (<https://github.com/rhysd/actionlint/commits/main>). **No release that
  knows the label exists; when one will is unknown, and it may never come.** *Review trigger:* if no
  actionlint release knows `ubuntu-26.04` by **2027-03-01**, or by GitHub's deprecation notice for
  `ubuntu-24.04` in the runner-images README or its announcements, whichever comes first, the
  maintainer decides whether to amend ADR 0022 (an `.github/actionlint.yaml` declaring exactly that
  label; below). *Dropped* by the amendment of 2026-12-24 (issues #576 and #577): kjanat/actionlint's
  release knows the label, with no config file.

**What assumes the 24.04 image, and what the move changes:**

| Place | Assumption | On 26.04 |
|---|---|---|
| `ci/auditexec`'s command table | `/usr/bin/{sha256sum,base64,od,cat,head,tail,wc,sort,uniq,cut,tr}` are GNU coreutils 9.4 | Unchanged paths after the switch to `coreutils-from-gnu`; GNU becomes 9.7. **Re-verify** GNU's NEWS from 9.5 to 9.7 for each of the 11 tools: no new option that writes a file, reads file names or a program from a file, or runs a program (the deny lists of `wc`, `sha256sum` and `uniq`; `sort`'s allow list is unaffected by a new option, which it refuses) |
| `ci/auditexec`, jq | jq 1.7's module system (`import`, `include`, `-L`, `--library-path`, `-f`, `--from-file`, `modulemeta`, `get_search_list`) is the whole of what reads a file the line does not name | jq 1.8.1. **Re-verify** jq 1.8's changelog for any new option or builtin that reads a file or the environment; add each to the refusals |
| `ci/auditexec`, git | `/usr/bin/git` 2.56.1 | Same version on both images; nothing to re-verify beyond the path |
| The GNU check (model job, round J) | `(GNU coreutils)` on the first line of `/usr/bin/<tool> --version`, for the wrapper's 11 tools | Stays, and fails closed on uutils. Runs **after** the switch, in **all three jobs**, and is **broadened** (below, "The switch to GNU coreutils"): the packages' exact state, and every coreutil the job's own scripts call or a Go program it runs execs by path, not only the wrapper's 11, with `/usr/bin/gnureadlink` and bash's parameter expansion, never a coreutil it checks |
| The workflow's own steps | GNU `sha256sum --check --strict -`, `stat -c '%U:%G %a %n'`, `od -An -N32 -tx1`, `tr -d`, `ls -A`, `install`, `cut -c1` (the tar type check; removed by the #1044 amendment's L3), `cp`, `mkdir`, `chmod`, `id`, `base64 -w0` (the installer), `/usr/bin/test`; bash's builtins (`test`/`[`, `printf`, `echo`, `true`, `false`) are not coreutils and do not change | The switch makes them GNU again; without it they would run uutils, whose option parsing differs and whose `test -w` misreports ACLs on this image (#15004) |
| The checks job as PR #565 leaves it: `timeout` | GNU `timeout`'s exit **124** on expiry decides "not run" in every row that runs a tool under a timeout | **Re-verify** 124 on GNU 9.7 after the switch (unchanged in GNU's NEWS is expected); the GNU check covers `timeout` |
| The checks job: `head -c` caps | GNU `head -c <n>` and the pipeline's SIGPIPE exit **141** ("141: the 128 MiB cap") on the unpack of each release archive; `head -c` of `/dev/zero` building the oversized hostile inputs | **Re-verify** after the switch; the GNU check covers `head` |
| The checks job: the release's `checksums.txt` | GNU `sha256sum --check --strict` on well-formed lines of a **hostile** file (only those lines reach it, under the check's own timeout) | GNU after the switch; the parsing of a hostile line is GNU's, as reviewed |
| The checks job: findutils, awk, grep, tar, unzip, `LC_ALL=C sort` | `find -printf '%f\n'`, `awk '{ print $2 }'`, `grep -E`/`grep -v`, GNU tar 1.35 (`-xOzf`, `-cf -`, `--no-same-owner` in the installs), `unzip -p` | Not replaced by uutils, but versions change: findutils 4.9.0 → 4.10.0, tar 1.35+dfsg-3ubuntu0.4 → 1.35+dfsg-4ubuntu0.4, unzip 6.0-28ubuntu4.1 → 6.0-29ubuntu1 (the READMEs); awk and grep are not in the READMEs' tables: **the probe prints** all five versions |
| The checks job: Docker 29 and buildx | Docker 28.0.4: `docker pull`, `docker buildx imagetools inspect` (buildx 0.39.0), `docker create/start/cp/export/commit/save/kill/rm`, `docker image inspect/rm`, and each hostile-input row's containment `docker create --read-only --network none --cap-drop ALL --security-opt no-new-privileges --memory <m> --pids-limit <n>` (and `--user 65534:65534` for the fuzz row) | Docker 29.4.2 (buildx 0.39.0 on both). **Re-verify** on the first run that each flag is still accepted and still contains (the round notes' container checks), and the probe prints `docker version` and `docker buildx version` |
| `.github/scripts/install-claude-code.sh` (model job) | The image's `npm pack --ignore-scripts` (Node 22.23.5, npm 10.9.9), `openssl dgst -sha512 -binary` (OpenSSL 3.0.13), `base64 -w0`, `mktemp -d`, `tar -xzf`, `cp --` | Node 24.22.3, npm 11.19.1, OpenSSL 3.5.5 (the READMEs); `base64`, `mktemp` and `cp` are GNU after the switch, so the script runs after it. **Re-verify** that npm 11's `pack --ignore-scripts --silent --pack-destination` prints the same one file name and runs no script |
| `systemctl` | `sudo systemctl stop`/`disable docker.service docker.socket` in the hardening step | **Re-verify** the unit names (`systemctl cat docker.socket`, its `ListenStream`) |
| `ci/internal/audit`'s bubblewrap check | `/usr/bin/bwrap --unshare-all --die-with-parent --ro-bind / / /bin/true` | bubblewrap 0.11.1; `/bin/true` is a coreutil a Go program execs by path (GNU after the switch; `true` is in the model job's list). The check itself is unchanged; the first run shows it starts |
| The sandbox preflight | bash 5.2's `/dev/tcp` redirection and `${VAR:+word}` expansion (probes 2 and 5); `sudo -n true` (probe 4); the Docker socket at `/var/run/docker.sock` (probe 3) | bash 5.3, Docker 29, sudo **unconfirmed**. A probe judges an effect, but **a probe whose mechanism disappears passes silently**: if bash stopped honouring `/dev/tcp`, the socket left `/var/run/docker.sock` or `sudo` were another program, probes 2 to 4 would "fail" for the wrong reason, and the hardening step's `[ -e /var/run/docker.sock ]` would pass. So the image probe confirms each mechanism (below: a `/dev/tcp` positive control, `systemctl cat docker.socket`, `sudo -n true` before and after the rule's removal, the sudo provider); the first run must show "all six fail" |
| `Install the pinned tools` | bubblewrap and socat `.deb`s from noble-updates, digests from its `Packages` index | Resolute's versions and digests, from resolute's signed index (the suite that carries each, `resolute-updates` or `resolute-security`); `dpkg -i` must still find their libraries on the image |
| `.github/renovate.json5`'s deb rule | `suite=noble-updates`, `bubblewrap` and `socat` | The resolute suite that holds each pinned version (`resolute` for `coreutils-from-gnu`, which is in no other pocket today; `resolute-updates` or `resolute-security` for bubblewrap and socat), and `coreutils-from-gnu` added to the rule (its `.deb`'s digest also by hand) |
| `bwrap.apparmor` and `TestBwrapAppArmorProfile` | AppArmor 4 (`abi <abi/4.0>`), the runner's userns restriction, no other profile for `/usr/bin/bwrap` | **Re-verify** all three; the comment's "Ubuntu 24.04 runners" changes; the profile's rules change only by a reviewed amendment here |
| The hardening step | `docker.service` and `docker.socket` (stopped, disabled, `systemctl is-active` after), `/etc/sudoers.d/runner`, `sudo -n true` failing after its removal, `stat -c` | Docker 29's unit names, the sudo provider and the runner's sudo rule: **re-verify** by the probe's mechanism checks |
| Go | No setup-go; the image's `go` switches to go.mod's toolchain (`GOTOOLCHAIN`) in `go mod download`; `go env GOVERSION` checked | The same tool cache on both images (1.27.4, go.mod's, among them; default 1.26), so the same mechanism; the check holds |
| `gh` | `/usr/bin/gh` (the artifact listing, the image check, the publish) | 2.104.0 on both; **re-verify** the path. A missing path fails closed: `auditpublish -gh /usr/bin/gh` runs `gh` by that absolute path only, and a run that cannot start it fails |
| `check.AuditWorkflow` (`auditRunner`) and its tests, `testdata/auditworkflow/valid.yml`, `check/doc.go`'s summary, `auditworkflow_test.go`'s comment and label cases | `ubuntu-24.04` on every job | `ubuntu-26.04`; still exact, still never `ubuntu-latest`; the switch step and the GNU check in every job join the jobs' closed step lists, and the check holds each job's list of coreutils (below) |
| The workflow's comments | "ubuntu-24.04, never ubuntu-latest" above the checks job; "noble-updates' signed Packages index" above `Install the pinned tools` and on its two digests; "The runner sets kernel.apparmor_restrict_unprivileged_userns=1" above the profile's load | Reworded for 26.04 and resolute (the sysctl sentence only as the probe shows) |
| `docs/dev-environment.md`, the runbook (step 10's hardening entry, "The runner image changed under `ubuntu-24.04`") | The image named | Names `ubuntu-26.04` |
| actionlint (`tools/go.mod`, CI's lint-shell job, the checks job's row 5) | Knows the label | Blocked until a release knows it (condition 1) |

**The switch to GNU coreutils.** A model-free step, the first after checkout in each job and while sudo
works, switches the image, and **runs no other coreutil of ours until the GNU check has passed**
(before it, `/usr/bin/<tool>` is uutils'):

1. `curl` fetches `coreutils-from-gnu` from
   `https://archive.ubuntu.com/ubuntu/pool/main/c/coreutils-from/coreutils-from-gnu_${COREUTILS_FROM_GNU_VERSION}_all.deb`
   (`Architecture: all`, so `_all.deb`, not the `_amd64.deb` template of bubblewrap and socat) into
   `${RUNNER_TEMP}`, a directory the runner already has, so no `mkdir` or `install` runs first. The
   version is pinned with a `# renovate: datasource=deb depName=coreutils-from-gnu` comment, and its
   digest is the SHA-256 of resolute's signed `Packages` index. Today the package is in the release
   pocket `resolute` alone, so Renovate's deb rule reads that suite for it (`resolute-updates` or
   `resolute-security` too, if a later version lands there).
2. The digest is checked with **`/usr/bin/gnusha256sum --check --strict -`**, GNU's `sha256sum` from
   `gnu-coreutils` (on the image, since `coreutils-from-uutils` depends on it; the probe confirms it),
   never `/usr/bin/sha256sum`, which is still uutils' here.
3. The plan is **simulated first**: `apt-get -s install -y --no-download --allow-remove-essential
   "${RUNNER_TEMP}/coreutils-from-gnu.deb" coreutils-from-uutils-`, its output captured in a plain
   assignment (`out=$(...)`, never `local out=$(...)` and never `|| true`, so `bash -e` fails the step
   when apt-get exits non-zero) and walked with bash's `read` (no coreutil). The step fails unless all
   of these hold: apt-get exits 0; the plan has exactly one removal line (`Remv ` or `Purg `, which apt
   prints when `APT::Get::Purge` is set), whose package field is exactly `coreutils-from-uutils` (an
   exact match, never a prefix); and it has exactly one `Inst ` line, whose package field is exactly
   `coreutils-from-gnu`. An empty plan or one with no removal fails. The pin test holds the counts, the
   exact fields and the unmasked exit. `-y --allow-remove-essential` would let apt's solver remove any
   other Essential package without asking; today nothing else depends on `coreutils-from-uutils`, so
   the one removal is expected, and the simulation makes any other one a failure before it happens.
4. The switch is **`sudo apt-get install -y --no-download --allow-remove-essential
   "${RUNNER_TEMP}/coreutils-from-gnu.deb" coreutils-from-uutils-`**: one apt transaction that installs
   the local `.deb` and removes `coreutils-from-uutils`, which a bare `dpkg -i` cannot do for an
   Essential conflicting package without leaving `/usr/bin` without tools mid-step. `--no-download`
   makes any fetch apt would need a failure: `gnu-coreutils`, the package's one (pre-)dependency, must
   already be installed. During the transaction apt, dpkg and the packages' maintainer scripts run
   with uutils' `/usr/bin/<tool>` until the unpack; that is Ubuntu's documented switch, and it is
   accepted because the GNU check verifies the result and nothing of ours runs in between.
5. The **GNU check** then runs, from the GNU binaries by their GNU paths, never from a coreutil it is
   checking:
   - `dpkg-query -W -f='${db:Status-Abbrev}'` prints exactly `ii ` for `coreutils-from-gnu`,
     `gnu-coreutils` and the `coreutils` meta package; for `coreutils-from-uutils` it passes only if
     `dpkg-query` exits 1 with nothing on stdout (no such package) or exits 0 printing exactly `un `
     or `rc `. Any other exit (2 is a dpkg error, such as a database it could not read) or state
     (`iU`, `iF`, `iH`, `rH`, ...) fails: a half-removed or half-configured package can leave uutils'
     files in place;
   - for every coreutil in the job's list, **`/usr/bin/gnureadlink -f /usr/bin/<tool>`** (GNU's
     `readlink` by its path, never `/usr/bin/readlink`, which is itself checked) resolves to
     `/usr/bin/gnu<tool>`, and the first line of `/usr/bin/<tool> --version`, taken with bash's
     parameter expansion `${version%%$'\n'*}` as the current check does, never with `head` or `cut`,
     holds `(GNU coreutils)`;
   - **`test` is the exception**, since GNU `test --version` prints nothing: it passes when
     `/usr/bin/test` resolves to `/usr/bin/gnutest`, `/usr/bin/[` resolves to `/usr/bin/gnu[` and the
     first line of `/usr/bin/[ --version` holds `(GNU coreutils)`. The test that holds the lists names
     this exception, so `test`, the tool #15004 shows misreporting, is never dropped from a list to make
     the check pass.

   The lists live in `check.AuditWorkflow`, one per job. Each holds every coreutil that job's `run:`
   scripts call, the scripts they run (`install-claude-code.sh`'s `mktemp`, `base64` and `cp`), the
   coreutils a Go program the job runs execs by path (today only `ci/internal/audit`'s bubblewrap
   check, `/bin/true`) and `readlink` itself. A test fails when a job's scripts call a coreutil missing
   from its list, and the pin test holds the check to `/usr/bin/gnureadlink`, the parameter expansion
   and the dpkg states above. On `main` after PR #565 (5121caa) the lists are about: the checks job's
   `basename`, `cat`, `chmod`, `cp`, `dirname`, `env`, `head`, `id`, `install`, `ln`, `mkdir`,
   `readlink`, `rm`, `seq`, `sha256sum`, `sort`, `tail`, `timeout`, `touch` and `tr`; the model job's
   the wrapper's 11 plus `chmod`, `cp`, `id`, `install`, `ls`, `mkdir`, `mktemp`, `readlink`, `rm`,
   `stat`, `test` (as `/usr/bin/test`, with `[`) and `true`; the publish job's `install`, `ls`, `mkdir`,
   `readlink` and `sha256sum`. The move's red test derives them; bash builtins are not listed.

A switch that fails, a plan that removes anything but `coreutils-from-uutils`, a fetch apt would need,
a package state other than the ones above or a tool that is not GNU after it fails the job before the
first tool of ours runs.

*Why not point the wrapper at `/usr/bin/gnu<tool>`:* it needs no switch, but covers only the wrapper;
every guard of the workflow's own steps would run uutils, and the wrapper's table would name paths only
Ubuntu 25.10 and later have. *Why not adopt uutils:* the wrapper's option analysis would have to be
redone against a parser Ubuntu itself calls "not fully compatible yet", and redone again as it moves;
the GNU one is the one issue #277's review rounds read.

**The image probe** (before the move). A pull request, closed unmerged, adds one job to a CI workflow
of its own on `ubuntu-26.04`. Its safety terms: triggered by `on: pull_request` only (never
`pull_request_target` or `workflow_dispatch`); `permissions: {}`; no secret and no environment; a
`timeout-minutes` on the job; the checkout by the pinned `actions/checkout` full SHA with
`persist-credentials: false` (it needs `bwrap.apparmor`), and no other action; no `${{ }}` of
pull-request-controlled context in a `run:`; no artifact uploaded and no cache used; nothing that runs
model or audit code; it writes only on the throwaway runner, and its public log prints only versions,
names and exit codes. Its commands print, and fail on nothing they find. It prints:

- `id`; `dpkg-query` for `coreutils`, `coreutils-from-uutils`, `coreutils-from-gnu`, `gnu-coreutils`,
  `rust-coreutils`, `bubblewrap`, `socat`, `apparmor`, `sudo` and `sudo-rs`; `ls /usr/bin/gnu*`;
  `dpkg-divert --list`;
- `readlink -f`, `dpkg -S` and the first line of `--version` of **every coreutil the workflow runs**
  (the lists above), `/usr/bin/test --version` and `/usr/bin/[ --version` whole (GNU's `test` is
  expected to print nothing), and `/usr/bin/gnusha256sum --version`;
- the same **after the switch, run in exactly the move's form**: the `_all.deb` by `curl`, checked with
  `/usr/bin/gnusha256sum --check --strict -`; the simulation `apt-get -s install -y --no-download
  --allow-remove-essential <the local .deb> coreutils-from-uutils-`, printed whole, so the move's pull
  request cites a plan with exactly one removal (`Remv ` or `Purg `), `coreutils-from-uutils`, and
  exactly one `Inst `, `coreutils-from-gnu`; then `sudo apt-get install -y
  --no-download --allow-remove-essential <the local .deb> coreutils-from-uutils-`, then the broadened
  GNU check (`/usr/bin/gnureadlink`, the exact dpkg states, `test`'s exception); the move's pull request
  cites this log for the form, never apt's network form;
- the sudo provider: `readlink -f /usr/bin/sudo`, `update-alternatives --display sudo`, `/usr/bin/sudo
  --version`'s first line; the sudoers files' names (`sudo ls /etc/sudoers.d`, never their contents);
  `sudo -n true; echo $?` **before and after** `sudo rm -f /etc/sudoers.d/runner` (the last step of the
  job, since sudo may be gone after it);
- the `/dev/tcp` **positive control**: a local listener (`socat` or bash) on `127.0.0.1:<port>` and
  `bash -c 'exec 3<>/dev/tcp/127.0.0.1/<port>'` succeeding, so a "connection refused" in the preflight
  means the sandbox and not a bash without `/dev/tcp`;
- Docker: `systemctl list-unit-files 'docker*'`, `systemctl cat docker.socket` (its `ListenStream`),
  `docker version`, `docker buildx version`;
- AppArmor: `sysctl kernel.apparmor_restrict_unprivileged_userns`; `sudo aa-status` filtered to profiles
  naming `bwrap`; `ls /etc/apparmor.d | grep -i bwrap` (an Ubuntu `bwrap-userns-restrict` profile);
  `apparmor_parser --version`; the bubblewrap check's own invocation (`/usr/bin/bwrap --unshare-all
  --die-with-parent --ro-bind / / /bin/true`) before and after a **real load**, `sudo apparmor_parser -r
  .github/security-audit/bwrap.apparmor` (the runner is throwaway), so the log shows whether the kernel
  accepts `abi <abi/4.0>` and bwrap then starts;
- `dpkg -i` of resolute's bubblewrap and socat `.deb`s, each checked with `gnusha256sum` against
  resolute's `Packages` SHA-256 first;
- `tar --version`, `grep --version`, `find --version`, `awk -W version || awk --version`, `unzip -v`
  (first lines); `npm --version`, `node --version`, `openssl version`;
- `command -v gh git jq go`, `go version`, and `test -e /etc/claude-code` (server-managed settings).

Its log is the source the move's pull request cites for every fact marked unconfirmed above; a fact
that would change a decision here comes back as an amendment first.

**The order:**

1. This amendment (issue #568).
2. The image probe (its pull request, closed unmerged), and an actionlint release that knows
   `ubuntu-26.04` pinned in `tools/go.mod` (Renovate's pull request), in either order.
3. The move: one pull request, test first (the tester's red tests on `check.AuditWorkflow`, then the
   change), that sets `runs-on: ubuntu-26.04` on the three jobs and its comment, moves `auditRunner` to
   `ubuntu-26.04` with the check's message (`want ubuntu-26.04, never a moving image: the wrapper's
   option analysis assumes the GNU coreutils the switch installs (ADR 0040)`), adds the switch step and
   the broadened GNU check to every job's closed step list (each before the job's first download), with
   the switch held to `gnusha256sum`, the simulated plan (its counts, exact package fields and unmasked
   exit) and `apt-get install -y --no-download
   --allow-remove-essential`, the GNU check held to `/usr/bin/gnureadlink`, the parameter expansion and
   the exact dpkg states, and the per-job coreutil lists (with `test`'s exception) with the test that
   finds a missing one, replaces the bubblewrap and socat pins and digests with resolute's, adds the
   `coreutils-from-gnu` pin (`_all.deb`), moves the Renovate deb rule to the suites that hold each
   pinned version, rewords the workflow's, the check's and the runbook's mentions of 24.04 and noble
   (the table above), updates `bwrap.apparmor`'s comment (and its rules only if the probe shows they
   must change), re-maps the checks job as PR #565 left it (`timeout`/124, `head -c`/141, Docker 29 and
   buildx), and amends this record with the probe's facts and the GNU and jq changelog review. It names
   PR #561, which is then closed unmerged. PR #565, which grew the workflow and its check, is merged
   (5121caa); the move builds on it.
4. The first run on 26.04: runbook step 8 as for any first run, plus, from that run's log and summary:
   the switch step's and the GNU check's success in all three jobs; bubblewrap's check and "all six
   fail" in the preflight's line; the hardening step's three checks; the checks job's container rows on
   Docker 29 (each `docker create` flag accepted, the rows' results); `go env GOVERSION` equal to go.mod's;
   the round C, D and E notes above ("Risks for the first workflow run"), read again on the new image.
   Its result is recorded here as an amendment.

**How the pin test changes:** only its value and its message. `auditRunner` stays one exact label for
every job, a moving label (`ubuntu-latest`) stays refused, and its test cases that mutate the label move
from `ubuntu-24.04` to `ubuntu-26.04`. The new steps are held as every other step is: by name, in order,
with the commands their scripts must run.

**Alternatives considered for the label (condition 1):**

- **An actionlint configuration declaring `ubuntu-26.04`** (`self-hosted-runner: labels:`), as the
  error message suggests. ADR 0022 refuses any actionlint configuration file because one can silence
  actionlint's checks, and three checks hold that rule; declaring the label would also make actionlint
  treat it as a self-hosted label in every workflow. It needs an amendment of ADR 0022, which the
  maintainer may choose if no release comes; it is not taken here.
- **actionlint from an unreleased commit or a fork.** A pseudo-version of an unmerged pull request, or a
  fork of a project whose maintenance is in question, is a supply-chain change to a tool that runs on
  every workflow; rejected.
- **Skipping actionlint for the audit workflow.** It is the workflow that most needs it; rejected.

#### The probes, the decision to stay and the move's route (issue #608, amended 2026-11-25)

**The first probe** (issue #575; PR #605, head `76690f1`, closed unmerged; job
<https://github.com/timothymamo/shift2eu/actions/runs/45647020149/job/139320618977>, 2026-11-25; facts in
<https://github.com/timothymamo/shift2eu/issues/575#issuecomment-7167312227>) ran on image `ubuntu-26.04`
version `20261116.202.1`. It settled the facts marked *unconfirmed* above: the image installs the uutils
alternative (`coreutils-from-uutils [ii ]`, `coreutils-from-gnu [un ]`, `gnu-coreutils 9.7-3ubuntu2.1
[ii ]`), with a mixed layout (every listed tool resolves to `/usr/lib/cargo/bin/coreutils/<tool>`,
uutils 0.10.0, except `cp`, `rm` and `true`, which resolve to `/usr/bin/gnu<tool>`), and `ls /usr/bin/gnu*`
lists the GNU set; `kernel.apparmor_restrict_unprivileged_userns = 1`; `abi <abi/4.0>` loads under
AppArmor 5.0.2 (`apparmor_parser -r ...bwrap.apparmor: exit 0`). Two facts break the plan:

1. **The local `--no-download` switch produced no plan:** `E: Unable to fetch some archives, maybe run apt
   update or try with --fix-missing?`, `apt-get -s install: exit 100`. It ran as the runner user and with
   no `apt-get update` first; the log does not name the archive.
2. **An Ubuntu profile already attaches to `/usr/bin/bwrap`** (`aa-status`: `:glycin:bwrap`, `bwrap`,
   `unpriv_bwrap`; `/etc/apparmor.d`: `bwrap-userns-restrict`, `glycin.bwrap`). The bwrap check passed
   before our profile's load and failed after it: `bwrap: loopback: Failed RTM_NEWADDR: Operation not
   permitted`, exit 1.

Also: bubblewrap `0.11.1-1ubuntu0.3` is preinstalled (the pinned `.deb` reinstalled over it); socat is
not; `/usr/bin/sudo` is **sudo-rs** 0.2.13 (`readlink -f`: `/usr/lib/cargo/bin/sudo`), and the sudo rule
is still `/etc/sudoers.d/runner` alone (`sudo -n true`: exit 0 before its removal, exit 1 after);
**`test --version` cannot tell GNU from uutils** (uutils' `/usr/bin/test --version` prints nothing too).

**The second probe** (issue #608; PR #612, head `b6d409f`, closed unmerged, under #575's safety terms; job
<https://github.com/timothymamo/shift2eu/actions/runs/45667963154/job/139395171171>, 2026-11-25; the
same image version, kernel 7.0.0-1020-azure, bubblewrap 0.11.1, apparmor 5.0.2-0ubuntu1~26.04.1,
`apparmor_restrict_unprivileged_userns = 1`, `apparmor_restrict_unprivileged_unconfined = 1`, auditd
inactive) ran the bwrap check, `/usr/bin/bwrap --unshare-all --die-with-parent --ro-bind / / /bin/true`,
under seven AppArmor states:

| State | Profiles naming bwrap (`aa-status`) | bwrap check |
|---|---|---|
| 1 baseline | `:glycin:bwrap`, `bwrap`, `unpriv_bwrap` | exit 0 |
| 2 our `bwrap.apparmor` beside Ubuntu's | + `shift2eu-audit-bwrap` | exit 1, `Failed RTM_NEWADDR` |
| 3 candidate A (ours + `capability net_admin,` + `network netlink raw,`) beside Ubuntu's | as 2 | exit 1, the same |
| 4 candidate A alone (Ubuntu's removed with `apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict`) | `:glycin:bwrap`, `shift2eu-audit-bwrap` | exit 0 |
| 5 our profile alone | `:glycin:bwrap`, `shift2eu-audit-bwrap` | exit 0 |
| 6 ours removed, Ubuntu's reloaded as shipped | `:glycin:bwrap`, `bwrap`, `unpriv_bwrap` | exit 0 |
| 7 ours beside Ubuntu's, `apparmor_restrict_unprivileged_userns=0` | as 2 | exit 0 |

State 2's denials (dmesg), among them: `operation="userns_create" profile="unconfined" comm="bwrap"`, then
`operation="capable" profile="unprivileged_userns" comm="bwrap" capname="net_admin"` (and `setpcap`),
one `open` denied under `unprivileged_userns`, and two `operation="exec" profile="unconfined"
comm="bash" requested_mask="x"`. **The cause is two profiles attaching to
`/usr/bin/bwrap`, not a missing rule:** with both loaded, bwrap's user namespace is created `unconfined`,
the userns restriction moves it into `unprivileged_userns`, and that profile denies `CAP_NET_ADMIN`, so
the loopback setup in the new network namespace fails. Candidate A's rules change nothing (3 = 2, 4 = 5):
under `flags=(unconfined)` they are inert. Either profile alone passes (5, 6), and state 7 confirms the
userns restriction is the mechanism. Reading that log: an empty denial list means no denial reached dmesg
(AppArmor suppresses repeats, and auditd was inactive; state 3 logged none), and its child-label line did
not work (the child could not open `/dev/null` in the sandbox), so the attachment is read from the
denials, not from a label.

The same probe re-ran the GNU switch **as root after `apt-get update`** (exit 0), only to record it: the
pinned `coreutils-from-gnu_0.0.0~ubuntu25_all.deb` downloaded and checked (`/usr/bin/gnusha256sum --check
--strict`: exit 0, so `gnusha256sum` is present and works); the local `--no-download` simulation **still
failed** (`E: Unable to fetch some archives`, exit 100); the same switch by package name planned
(`Remv coreutils-from-uutils`, `Inst coreutils-from-gnu`, exit 0). The route below depends on neither.

**Decision (the maintainer, 2026-11-25).** The audit **stays on `ubuntu-24.04` for now.** Issues #576,
#577 and #578 and PR #561 are **parked**. The move starts on the first of: **GitHub's deprecation notice
for `ubuntu-24.04`** (the runner-images README or its announcements), or **the 2027-03-01 actionlint
review** (#576, the review trigger above). That trigger replaces the two conditions above as what starts
the move: condition 2 is met (the probes ran), and condition 1 is then met by an actionlint release that
knows the label or by the maintainer's choice on ADR 0022, as the review trigger already provides.
*Superseded* by the amendment of 2026-12-24 (issues #576 and #577): the move is made, on the route below.

Options considered and not taken:

- **A Debian job container** (`container:`, to keep GNU coreutils): the host stays Ubuntu, with its
  AppArmor and userns restriction, and bubblewrap inside Docker needs `--privileged` or a custom seccomp
  profile, a weaker sandbox than the one reviewed.
- **A self-hosted runner** on an image of our own: a long-lived machine that holds the audit's keys,
  against this record's fresh runner per run.
- **Another sandbox**: a redesign of the model job's containment to solve an image problem.

**The move's route** (for #577, when the trigger fires; the probes settle it, the first real run on
26.04 remains its gate):

1. **Coreutils: the image's GNU set by absolute path, no switch.** The wrapper and every workflow guard
   (the steps' own `run:` scripts; not the body of `.github/scripts/install-claude-code.sh`, below) call
   `/usr/bin/gnu<tool>` (from `gnu-coreutils`, which the first probe found installed, `gnu-coreutils
   9.7-3ubuntu2.1 [ii ]`) instead of `/usr/bin/<tool>`: no `coreutils-from-gnu` `.deb`, no apt, no pin
   or Renovate entry for it. This **replaces "The switch to GNU coreutils"** above (its steps 1 to 4,
   the simulated plan and the dpkg states of `coreutils-from-gnu` and `coreutils-from-uutils`), and
   answers the reason that section gave against `/usr/bin/gnu<tool>` ("covers only the wrapper"): the
   guards move too.
   Bash's builtins (`test`/`[`, `printf`, `echo`, `true`, `false`) are not coreutils and stay. A tool a
   wrapper runs on our behalf takes the absolute path as its program: `timeout`'s
   (`/usr/bin/gnutimeout 5m /usr/bin/gnusha256sum ...`), `sudo`'s (`sudo /usr/bin/gnuinstall ...`) and
   `find -exec`'s (`-exec /usr/bin/gnuchmod 0644 {} +`). The tools and where they are called (`main` at
   5e07da8, read in the code; the list above, in the PR #565 amendment, named `env`, `id`, `readlink`
   and `rm` in the checks job, which calls none of them: `go env`, a loop variable `id` and `docker rm`
   are not coreutils; and the guard list under **Decision** above names `/usr/bin/test`, which no step
   calls):

   | Where | Tools (call sites) |
   |---|---|
   | `ci/auditexec`, `run.go`'s command table (the wrapper `/srv/audit/bin/audit-exec`) | `sha256sum`, `base64`, `od`, `cat`, `head`, `tail`, `wc`, `sort`, `uniq`, `cut`, `tr` (all 11, by `/usr/bin/<tool>` today) |
   | `ci/internal/audit`, `bubblewrap.go` (`bwrapCheck`, run by `CheckBubblewrap`, the launcher's check 4) | `true` (`/bin/true`, inside the sandbox; the move makes it `/usr/bin/gnutrue`, which `--ro-bind / /` binds) |
   | `ci/internal/audit`, `system.go` (`Observe`, `sudoPath`) and the preflight's probe 4 (`preflight.go`, `preflightCalls`: `sudo -n true`) | `true`, as sudo's argument: sudo resolves it, and the probe is judged by its effect (sudo refused); every other preflight call runs a coreutil only through the wrapper (`{wrapper} cat`). `ci/auditrun` itself execs none |
   | Checks job, `Record the audited commit and the latest release tag` | `mkdir`, `touch` |
   | Checks job, `Download the pinned tools and verify their checksums` | `mkdir`, `sha256sum --check --strict -`, `install -m 0755`, `timeout` (trivy's DB) |
   | Checks job, every step from govulncheck to `Supply-chain reads` (the rows below add their own) | `mkdir -p`, `timeout` (exit 124) |
   | Checks job, `Verify the release's files, signature and attestations` | `sha256sum --check --strict`, `sort` (`LC_ALL=C`), `basename` |
   | Checks job, `Pull the image anonymously by digest`, `trivy on the image and its SBOM`, `Check the image's runtime settings` | `cat` |
   | Checks job, `govulncheck on the release binaries` | `basename`, `head -c` (the 128 MiB cap, exit 141) |
   | Checks job, `Run the CLI on hostile inventory files` | `cat`, `cp -P`, `head -c`, `tr`, `seq`, `ln -s`, `chmod` (and `find -exec chmod`), `basename` |
   | Checks job, `Fuzz the committed Fuzz targets` | `dirname`, `sort -u` (the container's own `cp` runs in the image, not on the runner) |
   | Checks job, `Supply-chain reads` | `touch`, `cat`, `sort`, `tail -n 1` |
   | Model job, `Install the pinned tools` and `.github/scripts/install-claude-code.sh` | `mkdir`, `sha256sum --check --strict -`, `install`; the script's shebang `#!/usr/bin/env bash` (`env`); its body's `mktemp -d`, `mkdir -p`, `base64 -w0`, `cp --`, `rm -rf --` stay on plain names, outside the rule (below) |
   | Model job, `Check the GNU coreutils` | the wrapper's 11 (`--version`), replaced by the check below |
   | Model job, `Build and install the audit's command wrapper` | `sudo install`, `sudo chmod`, `id -u`/`id -g` |
   | Model job, `List the run's artifacts and download the checks' ciphertext` | `sha256sum --check --strict -`, `mkdir`, `ls -A` |
   | Model job, `Decrypt the checks' results into the audit directory` | `cut -c1` (the tar type check; removed by the #1044 amendment's L3), `sudo install -d`, `sudo chmod -R`, `rm -f` |
   | Model job, `Copy the checkout into the audit directory` | `sudo install -d`, `id`, `cp -a`, `chmod -R` |
   | Model job, `Stop Docker and remove the runner user's sudo rule` | `sudo rm -f` (twice), `stat -c` (and `sudo -n true`, as above) |
   | Model job, `Run the audit in Claude Code's sandbox` | `od -An -N32 -tx1`, `tr -d` |
   | Publish job, `Download the pinned tools ...` and `List the run's artifacts and download the model's ciphertext` | `mkdir`, `sha256sum --check --strict -`, `install -m 0755`, `ls -A` |

   So the lists are: checks job `basename`, `cat`, `chmod`, `cp`, `dirname`, `head`, `install`, `ln`,
   `mkdir`, `seq`, `sha256sum`, `sort`, `tail`, `timeout`, `touch`, `tr`; model job the wrapper's 11 plus
   `chmod`, `cp`, `id`, `install`, `ls`, `mkdir`, `rm`, `stat` and `true` (the steps' own calls; the
   shared script's body adds none, below); publish job
   `install`, `ls`, `mkdir`, `sha256sum`; each with `readlink` (as `gnureadlink`, the check's own tool).
   `test` is in no list: no step calls `/usr/bin/test` (every `test`/`[` is bash's builtin); a call by
   path would be `/usr/bin/gnutest` and would add it to its job's list.
   **`env`, the model job's shebang.** `.github/scripts/install-claude-code.sh` starts with
   `#!/usr/bin/env bash`, so the model job runs `/usr/bin/env`, uutils' on 26.04. It is the only script
   file the workflow runs (every other step is inline bash or a Go program; `dev/actionlint.sh` is named
   only in a comment). **Route: its shebang becomes `#!/bin/bash`**, not `#!/usr/bin/gnuenv bash`. The
   script is shared with the AI reviewer (`ai-review.yml`) and the pin check (`claude-code-pin.yml`),
   and `/bin/bash` is the same path on 24.04 and 26.04 and on every Ubuntu runner, where
   `/usr/bin/gnuenv` exists only beside the uutils alternative; dropping `env` takes a coreutil out of
   the chain instead of pinning one, and the script needs nothing `env` gives (it is run by path from
   the checkout, with bash on the image at `/bin/bash`). So `env` joins no list.
   **The script's body stays on plain names, outside the gnu-path rule.** Its `mktemp -d`, `mkdir -p`,
   `base64 -w0`, `cp --` and `rm -rf --` keep their plain names: `ai-review.yml` runs the same
   file on `ubuntu-latest` (24.04 today), where `/usr/bin/gnu<tool>` does not exist, so a `gnu` path
   there would break the AI reviewer. That is safe because the script runs before the wrapper exists
   and its verdict rests on no coreutil's behaviour beyond what uutils also provides (read in the
   script at 5e07da8): `mktemp -d` and `mkdir -p` are relied on only to fail with a non-zero exit
   (`set -euo pipefail`) or to give a directory, which `npm pack` then writes into; the tarball's
   integrity is `openssl dgst -sha512 -binary` piped to `base64 -w0` and compared as a string with
   the pin, so a wrong or wrapped base64 output fails closed (no match, exit 1); `cp --` copies the
   verified tarball, which the launcher checks against the pin again in the model step; and `rm -rf
   --` is the EXIT trap's cleanup, its result ignored (`|| true`). `-d`, `-p`, `-w0` (as `-w 0`), `--`
   and `-rf` are options uutils implements; that the script runs under uutils 0.10.0 is for #577's
   first run to show (on 26.04 `cp` and `rm` already resolve to GNU's, the first probe), and a failure
   there fails the install step closed. `tar`, `npm` and `openssl` are not coreutils. The pin test
   checks only the script's shebang (exactly `#!/bin/bash`), never its body.
   **The GNU check** (per job, before any other step uses a coreutil) runs in this order:
   1. **`gnureadlink` itself first:** `dpkg-query -S /usr/bin/gnureadlink` names `gnu-coreutils`, and
      `/usr/bin/gnureadlink --version`'s first line holds `(GNU coreutils)`; only then is it used.
   2. **Ownership, per file, for every tool in the job's list:** `dpkg-query -S /usr/bin/gnu<tool>` names
      exactly `gnu-coreutils` (and, optionally, `dpkg --verify gnu-coreutils` prints nothing, so no file
      of the package was changed).
   3. **Not a link:** `/usr/bin/gnureadlink -f /usr/bin/gnu<tool>` prints exactly `/usr/bin/gnu<tool>`.
      This proves only that the path is no symlink (so not a link to uutils' multicall binary); the
      ownership in 2 is what ties the file to GNU.
   4. **`--version`:** the first line holds `(GNU coreutils)`, a second check for every tool in the
      lists (none of which is `test`: `test --version` prints nothing under GNU and uutils alike, so for
      `test` a `--version` check could tell nothing, which is one more reason it stays out).
   Never `--version` alone. The pin test holds the wrapper's table, the guards' paths and the lists,
   with a test that fails on a coreutil a step's `run:` script calls without its `gnu` path or missing
   from its job's list, and it **also checks the shebang of every script file the workflow runs**
   (today `install-claude-code.sh`): exactly `#!/bin/bash`, its body exempt (above). The re-verification
   of GNU 9.4 to 9.7 for the wrapper's 11 (the table above) stands.
2. **bwrap: remove Ubuntu's profiles, then load ours unchanged** (state 5), the default route. The
   model job's `Load the AppArmor profile for bubblewrap` step runs `sudo apparmor_parser -R
   /etc/apparmor.d/bwrap-userns-restrict` and then `sudo apparmor_parser -r
   .github/security-audit/bwrap.apparmor`, while sudo works, **after every `dpkg -i`** (today it already
   follows `Install the pinned tools`).
   **Guard, by whole names and attachments, never substrings** (`:glycin:bwrap` and
   `shift2eu-audit-bwrap` both contain `bwrap`): as root, read the loaded profiles' attachments, in
   the root namespace (`/sys/kernel/security/apparmor/policy/profiles/*/attach`) and in every child
   namespace (`/sys/kernel/security/apparmor/policy/namespaces/*/profiles/*/attach`; `:glycin:bwrap`
   sits under `policy/namespaces/glycin/...`, which the first glob alone does not see), each with its
   directory's `name`, and require **exactly one profile attaching to `/usr/bin/bwrap`, named
   `shift2eu-audit-bwrap`**, so a third profile under another name is caught too; and no loaded
   profile named exactly `bwrap` or `unpriv_bwrap` (a trimmed `grep -Fx` on the names, or `aa-status
   --json` with jq on the profile names, never `grep bwrap`). *Unconfirmed:* read as a non-root user
   on a 26.04 machine, `bwrap`'s `attach` prints `<unknown>`; that it prints `/usr/bin/bwrap` as root
   is for #577 to confirm on the runner. **If root reads `<unknown>` too**, the attachment check cannot
   be made and the fallback is an exact set: the loaded profiles whose names contain `bwrap` (the
   whole-name list, filtered only to choose what the set compares) are exactly `:glycin:bwrap` and
   `shift2eu-audit-bwrap`, no more and no fewer. That fallback leaves a gap this record accepts: a
   third profile attaching to `/usr/bin/bwrap` under a name without `bwrap` would not be caught by
   name; the launcher's bwrap check (state 2's failure) is then what catches a clash. `:glycin:bwrap`
   stays loaded, as in state 5, where the check passed with it. The guard also asserts that
   `/proc/sys/kernel/apparmor_restrict_unprivileged_userns` reads exactly `1`, so the property below
   (a missed reload fails closed) is checked, not assumed: with it at `0`, both profiles together pass
   (state 7). Otherwise the step fails; and the launcher's bwrap check must pass, as today.
   **The removal does not last on its own:** `apparmor_parser -R` only unloads, and the file stays in
   `/etc/apparmor.d`, so any later AppArmor reload (a `dpkg -i` of a package with an apparmor trigger,
   `systemctl reload apparmor`) loads it back. So no step after this one may reload AppArmor, and the
   guard is **re-asserted just before `Stop Docker and remove the runner user's sudo rule`** (the last
   step with sudo), and optionally again in the launcher's preflight: the launcher runs after sudo is
   gone, as the runner user, and a non-root read of `attach` printed `<unknown>`, so that re-check can
   rely only on names (the loaded profiles' names as a non-root read gives them, which #577 confirms
   on the runner: no profile named exactly `bwrap` or `unpriv_bwrap`, `shift2eu-audit-bwrap` loaded)
   and the sysctl, never on attachments; if a non-root read gives no names either, the option is
   dropped. A
   reload it misses fails closed: with both profiles loaded and the sysctl at `1` (which the guard
   asserts) the bwrap check fails (state 2).
   **The trade, stated plainly.** This route buys **parity with the reviewed 24.04 sandbox** (bwrap
   unconfined with `userns`, as `bwrap.apparmor` grants) and a **profile the repository owns, pins and
   reviews** (`TestBwrapAppArmorProfile`). It gives up **Ubuntu's capability denial for the sandbox's
   children**: Ubuntu's `bwrap` profile ends `allow pix /** -> &bwrap//&unpriv_bwrap`, stacking every
   program bwrap runs onto `unpriv_bwrap`, whose rules hold `audit deny capability` (the text of
   `/etc/apparmor.d/bwrap-userns-restrict` in the `apparmor` package, 5.0.2-0ubuntu1~26.04.1, the
   probe's version, read from that package's installed file on 2026-11-25; its header: "bwrap is
   allowed access to user namespaces and capabilities within the user namespace, but its children do
   not have capabilities"). The probe log shows only the profiles' names; what `unpriv_bwrap` denies
   comes from that text, not from the probe. So **Ubuntu's profile alone is the stricter sandbox**, but
   it is untested with Claude Code's real sandbox (its socat proxy and its seccomp setup may need
   capabilities inside the namespace; the probe ran only `/bin/true`) and it is image-owned: it can
   change with any image update, outside this repository's review.
   **Ubuntu's profile alone stays an open option, not a rejection.** The first real run on 26.04 (#578)
   also tries it (state 6) with the real sandbox, Claude Code's bwrap plus the socat proxy, not just
   `/bin/true`: if the sandbox works under `unpriv_bwrap`, that stricter route is preferred, and the
   step keeps Ubuntu's profiles and does not load ours (with the guard turned round: exactly
   `bwrap` attaching to `/usr/bin/bwrap`, and `unpriv_bwrap` loaded). Then the repository pins the
   SHA-256 of `/etc/apparmor.d/bwrap-userns-restrict` and the step checks it (by
   `/usr/bin/gnusha256sum`) on every run, so an image update to that profile fails closed.
   **This deviates from #608's two offered options** (fix our profile, or use Ubuntu's): the probe
   showed our profile needs no fix (candidate A's rules are inert, and ours alone passes, state 5), only
   the removal of the clashing one. It is the orchestrator's choice on the probe's facts (issue #608);
   the maintainer accepts or overrules it in the review of this record. Candidate A is not taken
   (inert). Turning the sysctl off (state 7) lifts the restriction for every program, which the
   original decision rejected. Only `bwrap.apparmor`'s comment ("Ubuntu 24.04 runners") changes, with
   the line `TestBwrapAppArmorProfile` pins.
   **Whether `bwrap-userns-restrict` is loaded on `ubuntu-24.04` today is not known:** the repository
   records no `aa-status` of a 24.04 runner (the probes ran on 26.04 only, and the workflow does not
   merge its schedule before milestone 3). **The decision to stay on 24.04 depends on it:** if noble
   loads it, the first 24.04 run's preflight fails closed (state 2's mechanism, two profiles attaching
   to `/usr/bin/bwrap`), and the same remove-then-load step, with its guard, then applies on 24.04.
   The probe checked only the preflight's `/bin/true`; **the first real run's preflight and model step
   on 26.04 remain the gate** (#578).
3. **bubblewrap: the pinned `.deb` stays.** The image preinstalls bubblewrap 0.11.1, but the model job
   keeps installing the pinned resolute `.deb` (its digest checked first, by `/usr/bin/gnusha256sum`),
   as today and as the first probe did over the image's: the version moves only by a reviewed Renovate
   pull request, never with the image, and the step is needed for socat anyway. **Check:** after
   `dpkg -i`, `dpkg-query -W -f='${Version}' bubblewrap` prints exactly the pin and `/usr/bin/bwrap` is
   executable (as `test -x` checks today).
4. **sudo-rs** (0.2.13) is `/usr/bin/sudo`: the first probe showed the sudo-rule removal still works
   (`sudo rm -f /etc/sudoers.d/runner`, then `sudo -n true` exits 1), so the hardening step's mechanism and
   its check stand; the move re-reads them on the first run.
5. **`test`:** in no list, since no step calls it by path (the GNU check, step 1).

**The order, from here:** the probes (done); parked until the trigger; then #576 (or ADR 0022's
amendment), #577 (the move on this route, replacing PR #561) and #578 (the first run's record), as
before.

**Open points:** whether `bwrap-userns-restrict` is loaded on `ubuntu-24.04` (the first run on 24.04
can print `aa-status`; the decision to stay depends on it: if noble loads it, that run's preflight
fails closed and the remove-then-load step of route step 2 applies on 24.04 too); whether Claude
Code's real sandbox works under Ubuntu's profile alone (#578, route step 2); whether root reads
`/usr/bin/bwrap` from `attach` (else the exact-set fallback and its gap, route step 2); whether the
shared install script runs under uutils (route step 1); the GNU 9.5 to 9.7 NEWS and jq 1.8.1 reviews
(#577); whether Ubuntu's profile set or `gnu-coreutils`' file list changes by the trigger (#577
re-reads both on the image it moves to, and the route's guards fail closed if either has).

### Rows 3, 4 and 10: two scans that never ran and the history's false hits (issue #658, amended 2026-11-26)

The first published audit (run 45844850567) showed that two scans had never run, and that its history
scan raised test values on every run.

- **Row 3's source govulncheck.** `go install pkg@version` picks its toolchain from that module's own go
  line, not from go.mod's, even in the checkout, so govulncheck was built with Go 1.26 and could not load
  the module (`go 1.27.4`): both source scans exited 1. The install, still in row 2's download step,
  names go.mod's Go as `GOTOOLCHAIN=go<version>`. Since issue #687 (2026-11-27) it reads that version
  from go.mod's go line at install in the checkout; since issue #710 the step reads it once, `GOWORK=off
  go list -m -f '{{.GoVersion}}'`, into a variable, fails the run with an `::error` when the read gives
  nothing, more than one line or no Go version (`1.<n>` or `1.<n>.<p>`; a prerelease such as `1.28rc1` is
  refused on purpose, as the module pins only releases), and installs with `GOTOOLCHAIN="go${gomod_go}"`.
  Since issue #713 the step writes the checked value to `$GITHUB_ENV` as `gomod_go`, so go.mod's Go is
  read once per job and later steps take that value, never a `go list` of their own. The workflow names no
  Go version of its own: no second copy, no `# renovate:` comment and no
  Renovate matchString keep one in step (`test/architecture` refuses a literal `go1.<n>` anywhere in the
  workflow, `test/lint` any customManager that matches a `GOTOOLCHAIN=` line). It stays in row 2's step
  because after the module download every Go command runs with `GOPROXY=off`, and `go install
  pkg@version` cannot: it looks up the module's deprecation through the proxy. Before the scan, the
  "Download the Go modules" step fails the run with an `::error` when `govulncheck -version` (the Go it
  scans for, which is the go command's) or `go version` of the binary (the Go that built it) names another
  Go than go.mod's; only `go version` of the binary catches a tool built with another Go. go.mod carries
  no `toolchain` line, and `go list -m -f '{{.GoVersion}}'` prints the go line even when one exists: adding
  one would build govulncheck with the go line's Go while later go commands run the toolchain line's, so
  the guard would fail the audit until the derivation and the guard read the same Go.
- **Row 10's SBOM scan.** `--skip-check-update` is `trivy image`'s flag alone; `trivy sbom` at v0.76.2
  rejects it and exits 1 before scanning, and both scans shared it. The image scan alone passes it now.
  `test/architecture` holds each trivy subcommand's flags to a table read from the pinned release's CLI
  reference, and refuses a pin of another release until the table is read again.
- **Row 4's ignore file.** `.gitleaksignore` at the repository root holds the full fingerprints
  (`<commit>:<path>:<rule>:<line>`) of the history hits the maintainer read and closed as no secret, each
  with a comment saying why; `test/architecture` holds it to exactly that list, never a path, a rule or a
  commit alone. The step runs `gitleaks git` on `.` from the checkout's root with no
  `--gitleaks-ignore-path`, so gitleaks reads the file from the audited checkout. **Adding a line needs
  the maintainer's review**: an entry nobody read would hide a real leak from every later run. The
  current lines that still hold those values get no inline allow comment: no tracked file may spell that
  marker (the publish program's refusal, above), and the history scan passes `--ignore-gitleaks-allow`
  anyway, so a line re-added later is a new fingerprint and a new hit, read again.

## Alternatives considered

- **A second Lima VM with a fine-grained personal token, a launcher script and a `dot-agent-deck`
  schedule** (the issue's first plan). Dropped by the maintainer on 2026-11-18. A long-lived VM keeps
  state between runs, and a hostile input that compromised one run could persist into the next; a fresh
  hosted runner per job starts clean. A personal token acts as the maintainer, with the maintainer's
  reach; an App token minted in the publish job alone has the App's four write permissions and a fixed
  script.
  The VM's schedule depends on the Mac and the VM being up; GitHub's does not. And the AI reviewer had
  already built the pattern needed: a `main`-only environment, an App token minted in the workflow, and
  the Claude Code CLI on the subscription. Self-hosted runners were out for the same reason as the VM.
- **One job for checks, model and publishing.** Simpler, but the model would share a runner with release
  code and untrusted tool output, and with the App's token. The split keeps the subscription token away
  from untrusted code and the write token away from the model.
- **Job outputs instead of encrypted artifacts.** Plaintext near a public log; above.
- **The run opens `security` issues with its pull request.** Classification is automated and issues are
  public at once, while the report waits for review; the next run opens them from merged reports instead
  (Decision 7).
- **A public count of private findings.** A count tied to a named release signals an undisclosed serious
  flaw before its fix exists; the flag says less (Decision 2).
- **A third-party egress-filtering action.** It would be a privileged action in the job that holds the
  subscription token; the model step is contained instead (Decision 6, detailed by milestone 2).
- **An index line per report**, hand-written or generated. Above, The report index.

## Consequences

- The project gets a dated public record of its security posture, and users get `SECURITY.md`, with the
  supported versions, private reporting and a link to [the reports](../security/README.md).
- Each run is a docs-only pull request the maintainer approves, even when nothing is new (Decision 4),
  and its draft advisories to read. Two report pull requests never conflict.
- The audit draws on the subscription the agents and the AI reviewer use.
- The residual risks above are accepted: a mislabelled finding is public until the maintainer sees it,
  the private-findings flag says that something exists, an earlier merged report's false positives
  shape later triage, bounded by the severity and category floor (the fingerprint match stops only
  accidental drops, since the model supplies its inputs), and the model step's network
  is held to the model API by configuration only.
- The maintainer must create the App, the environment and its keys, the rulesets and the `security`
  label, and check that no other App holds Actions write, before milestone 2 merges
  ([The scheduled security audit](../dev-environment.md#the-scheduled-security-audit) in
  `docs/dev-environment.md`, the runbook PR 5a moved there from the PRD on 2026-11-24, its step numbers
  kept).
- Milestone 2 amends this record; milestone 3 enables the schedule after the first report is merged.

## Amendment: CI's pins no longer follow dev/lima.yaml (issue #913, 2026-12-10)

The agents' VM is now built from the agents-host repository, not from `dev/lima.yaml`, so no workflow
reads or names it any more (`vm-tools.yml`, the VM's own check, aside):

- **Pins.** The scheduled audit's cosign is the version `release.yml`'s `cosign-release` pins, with its
  own `cosign-linux-amd64` SHA-256; Renovate's `cosign` group moves those two workflows together.
  `dev/lima.yaml`'s cosign pins move in a `VM cosign` group of their own. The audit's govulncheck is
  held equal to `security.yml`'s alone.
- **cosign's digest is no longer signature-verified.** `COSIGN_SHA256` used to equal `dev/lima.yaml`'s
  `cosignSha256Amd64`, which `vm-tools.yml` checks against sigstore/cosign's signature; it has no such
  counterpart any more. Its authenticity now rests on the asset hash Renovate takes from the release
  and on the review of the PR that moves it, whose note asks to compare it with the digest GitHub
  lists for the `cosign-linux-amd64` asset. `COSIGN_VERSION` is held equal to `release.yml`'s
  `cosign-release` by a test in `test/architecture`. *Amended 2026-12-11 (issue #943):* it is signature-verified
  again, by `.github/workflows/cosign-pin.yml`; see "Amendment: COSIGN_SHA256 is checked against cosign's signed
  release".
- **Supply-chain reads.** The `git diff` of the dependency files no longer lists `dev/lima.yaml`: it
  covers `go.mod`, `go.sum`, `tools/`, `Dockerfile`, the workflows, the Claude Code pin and
  `infra/tofu.yaml`.
- Amended (2026-12-10, issue #916): `dev/lima.yaml` and `.github/workflows/vm-tools.yml` moved to
  agents-host, the repository the VM is now built from, and were removed from this repository, so the audit
  reads neither. The decision stands.

## Amendment: actionlint is a pinned release, and the tools module is gone (ADR 0057, 2026-12-10)

[ADR 0057](0057-split-the-makefile-into-the-template-core-and-mk-files.md) removes `tools/go.mod`, which
pinned actionlint as a Go module. Where this record says actionlint comes from `tools/go.mod`, or that row 2
runs `go mod download` for `tools/` and row 3 runs govulncheck and osv-scanner on `tools/`, read instead: row
2 downloads actionlint's linux_amd64 release archive, pinned by version and SHA-256 beside the pins `dev/actionlint.sh`
holds (`ACTIONLINT_VERSION`, `ACTIONLINT_SHA256`; Renovate moves both copies in one PR, and a test in
`test/architecture` holds them equal), and checks it before row 5 runs it; row 3 scans the module alone; the
dependencies diff names `dev/actionlint.sh` and `dev/gitleaks.sh` in place of `tools/go.mod` and
`tools/go.sum`. Nothing scans actionlint's or gitleaks's own dependencies any
more; Renovate's tracking of their releases replaces that (ADR 0057, Consequences). The decision stands.

## Amendment: the schedule, the staleness check and the App token's four permissions (PRD #175 milestone 3, 2026-12-11)

**The schedule is enabled.** The first report the maintainer reviewed and merged is run 48635250486's,
`docs/security/audits/2026-12-10-48635250486.md` (PR #922). As "The cadence and the values derived from
it" set out, the workflow now triggers on `schedule`, one entry, `cron: '17 4 3 * *'`, beside the
`workflow_dispatch` with no inputs, and on nothing else. The guard condition, the environment and the
checkouts are unchanged: a scheduled run passes the guard through `github.event_name == 'schedule'`.
`check.AuditWorkflow` (`test/architecture`) holds exactly those two triggers and that one cron.

**The staleness check.** GitHub disables a public repository's scheduled workflows after 60 days without
activity, and a skipped schedule fails nothing, so the `release-tag` skill's checks and the `dispatch`
skill's flow run a staleness check, which names runbook step 9 (`docs/dev-environment.md`, "9. Keep the
schedule alive"). Its decision is the publish core's `CheckStaleness`
(`ci/auditpublish/internal/publish/staleness.go`, no I/O, no clock): the schedule is stale when the
workflow's state read was empty or is not `active`, when main's workflow file holds no `schedule`
trigger, when the latest counted run (a `schedule` run whose conclusion is not `cancelled`: a failed run
and one in progress count, a `workflow_dispatch` never does) is more than `GapThresholdDays` old, or,
with no counted run, when the clone is shallow (the commit that added the schedule may be missing), when
the oldest commit that added the `schedule:` line is more than `GapThresholdDays` old, or there is no
such commit. A counted run's or that commit's date more than 24 hours past the time the check runs at
fails too, naming the date as in the future: clock skew up to a day is accepted. A shallow clone with a
counted run is no failure: the run dates the schedule. It runs as a fourth
subcommand of the publish program, `go run ./ci/auditpublish staleness -workflow -state -runs -added
-shallow`, each flag a file the caller's own `gh` and `git` write through a process substitution:
main's workflow file (`git show origin/main:...`), the workflows API's state, the runs API's answer for
`event=schedule`, `git log --format=%cI -S'schedule:' origin/main -- <file>`, and `git rev-parse
--is-shallow-repository`, which must say exactly `true` or `false`. The runs answer is one page,
`per_page=100`, newest first, on purpose: only the newest counted run decides. Its reader,
`github.ReadStaleness`, refuses an input it cannot read (missing, over 8 MiB, the state over 64 bytes or
no one state word, malformed JSON, a run it cannot date, a shallow answer other than `true` or `false`)
with `ErrStalenessInput`, and the subcommand then fails closed with `audit schedule unknown`. The state
is read as one word of the workflows API's shape, `^[a-z_]{1,40}$` after one trailing newline is removed
(`active`, `deleted`, `disabled_fork`, `disabled_inactivity`, `disabled_manually`); an empty file is the
empty read, which the core names as stale. The reader refuses a state that is no API word, and the core
names only the API's known states: any other non-empty state fails as stale with a fixed reason, `an
unknown state`, never its value. *Why:* a state passed through would put whatever another program wrote
into the line the skills send on; read as one word and named only from the known list, the line holds
only the API's own vocabulary, and each layer holds that alone. No refusal names an input's content,
only the input (`the workflow's state (-state)`, `the workflow's runs`, ...): the inputs are other
programs' output, and a line that echoed them could carry what they should never have printed
(CLAUDE.md, rule 3). The dates a stale reason names are the parsed times, written again as RFC 3339,
never the input's text; a date in the future is named beside the time the check ran at. It prints one
line, `audit schedule alive` (exit 0) or the reason (exit 1), a command line it cannot use exits 9, and
it never writes a step summary. It is dispatched before the publish program's refusal of the four secret
names: it reads no variable at all.

*Why this shape and not the proposed GitHub-side client.* The publish program's GitHub side runs `gh`
with a token its caller passes in `GH_TOKEN` and a fresh configuration directory, and its scope needs a
run ID and a date. The skills' agents hold no token in their environment, their `gh` is logged in
through its own configuration, and `.claude/settings.json` denies `gh auth token`, so a subcommand that
needs `GH_TOKEN` could not run where the skills run, and handing it one would be an agent handling a
credential (CLAUDE.md, rule 3). Reading files the caller's `gh` and `git` wrote keeps the subcommand
token-free, process-free and network-free: `ci/auditpublish`'s depguard and forbidigo rules stay as they
are (it starts no program and reads no variable: the staleness subcommand runs before the four secret
names' refusal and asks for none), no endpoint is added to the publish table, and a `gh` or `git`
that fails leaves an empty file, which fails closed. The cost: the commands are the skill's, so the
skills and runbook step 9 must state them alike; all three do.

**The gap threshold is derived from the cron.** `GapThresholdDays` stays the one integer literal 38.
`test/architecture`'s `TestAuditScheduleGapThreshold` reads the workflow's schedule crons (the forms
`M H D * *`, D from 1 to 28, and `M H * * W`, W from 0 to 6, and no other), requires the threshold to be
at least the longest gap between two consecutive dates they name plus 7 days, and requires a line of
each skill's `PROJECT.md` that names the staleness check to state "more than 38 days", and no other
number of days. A cadence change therefore fails `make check` until the threshold and both skills follow.

**The App token asks for four permissions again (issue #634).** The publish job's mint step passes
`permission-contents`, `permission-pull-requests`, `permission-issues` and
`permission-repository-advisories`, each `write`, so the token holds what the report needs even if the
App is later granted more; Decision 1's grants remain its outer bound, and step 9 still re-checks them.
`check.AuditWorkflow` holds exactly those four inputs with the value `write`, lower-casing each key before
its `permission-` prefix check, since GitHub Actions reads an input's name without regard to case: a
missing one, another one, another value or another case is refused. The action declares no
`permission-repository-advisories` input; it forwards every `permission-*` input it is given
(`lib/get-permissions-from-inputs.js`), and actionlint accepts the undeclared input. Whether GitHub's
installation-token API accepts `repository_advisories` cannot be checked offline: the maintainer's first
run after this change answers it. If GitHub refuses it ("The permissions requested are not granted to
this installation", as run 45780739586 refused `security_events`), that answer is recorded here, and the
fallback is issue #632's option (a), one documented revert of exactly these lines: the four
`permission-*` lines of the mint step in `.github/workflows/scheduled-security-audit.yml`; in
`test/architecture/internal/check/auditworkflow.go`, `auditAppPermissions` emptied (with it the
four-required rule of `appPermissions` refuses every `permission-*` input again, as before this
amendment); and in `test/architecture/internal/check/testdata/auditworkflow/valid.yml` and
`auditworkflow_test.go`, the same four lines and the cases that pin them. Decision 1's paragraph "The
token asks for no permission of its own" then holds again as written.

*Note, 2026-12-13 (issue #984): the answer, and the revert applied.* GitHub's token API accepted all
four inputs, `repository_advisories` included: the maintainer's first run after this amendment, run
49137905240, minted the token, passed the checks before the write and wrote the report's blob, tree and
commit, and then creating the report's branch (`POST .../git/refs`,
`security-audit/2026-12-13-49137905240`) was refused ("writing the report's branch"; the status is not
logged, by design). Run 48779973249 (2026-12-11), with the full installation token, had published
normally. The documented revert above was therefore applied in substance (`auditAppPermissions`
removed rather than emptied; the checker keeps #960's lower-cased key read rather than the earlier
`yamlread.Mapping` form, so a case variant is still refused by the permission rule): the mint step asks
for no `permission-*` input, `check.AuditWorkflow` refuses every one again, and Decision 1's paragraph
"The token asks for no permission of its own" holds again; this amendment's paragraph on the four
permissions is history. The likely factor, unverified: the `security-audit/*` branch ruleset and the
App's bypass of it, which the narrowed token may not carry. Narrowing the token again needs that answered first, by a
run that can test it. *Corrected 2026-12-14 (issue #986):* not one likely factor but two open candidates,
the workflow-file check on the new ref and the ruleset bypass; see "Amendment: the secrets reader's token,
agent-ci's called workflow, and the narrowed token's refusal" at the end of this record.

## Amendment: the checks job runs go.mod's Go alone, and the source scan tests itself (issue #944, 2026-12-11)

Run 48635250486's report (`docs/security/audits/2026-12-10-48635250486.md`, finding fp-08a4d30abc14)
showed row 3's source scan stopped again while loading packages and wrote no verdict, this time loading
the Go 1.27.5 standard library with govulncheck v1.10.0. The scan's failure was recorded as a limit,
so a reader who skipped the limits could take the dependencies check for clean.

**The cause.** The runner image's own Go, older than go.mod's, was first on `PATH`, and the job left
`GOTOOLCHAIN` at `auto`: every module-mode go command switched to go.mod's Go. govulncheck loads the
module through go/packages (x/tools), which first probes the go on `PATH` for its release tags with
`GO111MODULE=off go list -e -f '{{context.ReleaseTags}}' -- unsafe`. With modules off the go command
reads no go.mod and switches no toolchain, so the image's Go answered (go1.26), and go/packages then
type-checked go1.27.5's standard library as Go 1.26's, which fails.

**Why #658's guards could not see it.** They check `govulncheck -version` (the Go of the go command,
which switches under `auto`) and `go version` of the binary (the Go that built it, which the install's
`GOTOOLCHAIN="go${gomod_go}"` sets). Both reported go1.27.5 and were right; neither runs a go command
with modules off, the one path that did not switch.

**Why a newer govulncheck is no fix.** govulncheck v1.11.0, the release Renovate lists as waiting, was
measured to fail the same way on the same runner image: the probe is go/packages', not govulncheck's,
and answers with whatever go is first on `PATH`.

**The fix.** No `actions/setup-go` (it would restore an Actions cache) and no Go version written in the workflow (#658). Row 2's download step, after the govulncheck
install has fetched go.mod's Go (checksum-verified), reads that toolchain's directory with
`goroot="$(GOTOOLCHAIN="go${gomod_go}" go env GOROOT)"`, fails the run with an `::error` naming runbook
step 11 unless `GOTOOLCHAIN=local "${goroot}/bin/go" env GOVERSION` is `go${gomod_go}`, then writes
`${goroot}/bin` to `$GITHUB_PATH` and `GOTOOLCHAIN=local` to `$GITHUB_ENV`: every later go command of
the job is go.mod's Go, with or without modules, and switches nothing. Both lines come after the go
install, which still needs the proxy and a toolchain switch. The sandbox container's `--env
GOTOOLCHAIN=local` already agreed.

**The self-test and the probe.** The "Download the Go modules" step, after `go mod download` and
#658's two guards, runs the source scan's exact command once, `GOFLAGS=-mod=readonly GOPROXY=off
timeout 8m govulncheck -format json ./...`, its timeout the scan's own 8 minutes (row 3), its findings
to `/dev/null` and its stderr to `${RUNNER_TEMP}/results/govulncheck/selftest.stderr`, which stays on the
runner: a non-zero exit fails the run with its own `::error` instead of a row 3 with no verdict, and the
job stops there, so the encrypt and upload steps are skipped and no checks result exists. That
`::error` line is the whole report; the maintainer reproduces the failure with the same command locally
on main, fixes it and starts a new `workflow_dispatch` run. It then runs go/packages' probe itself and
fails the run with an `::error` unless the last release tag is go.mod's language version
(`go1.<minor>`). The step's timeout is 13 minutes: 1 + 8 + 4, 1 for the `-version` check, 8 for the
self-test and 4 for the module download and the probes; the checks job's steps then add up to 351, and
its timeout is 358 (5 minutes of set-up and post steps, 2 to spare below GitHub's 360). Runbook step 11
says what each of the three new errors means and what to do.

**What holds it.** `check.AuditWorkflow` (`test/architecture/internal/check`) requires, in row 2's
download step and in that order, the govulncheck go install, the GOROOT read, its guard, the `PATH` line
and the `GOTOOLCHAIN=local` line; in the modules step, in order, `go mod download`, the self-test as a
whole line, its failure branch, the minor-version read, the probe and its guard, and it refuses a
govulncheck with `-scan` there; and in every line of the checks job it refuses a `GOTOOLCHAIN` value
other than `local` or `go${gomod_go}` (`auto` would let the probe read another Go again, a written-out
version would not move with go.mod's go line), and an `env:` entry `GOTOOLCHAIN:` other than `local`,
since an `env:` value is no shell and sets the toolchain for every go command of its step. `TestAuditWorkflow` and its fixture
`testdata/auditworkflow/valid.yml` pin those rules. In `test/architecture`,
`TestAuditGoModulesStepAllowsOnlyTheShapesTheStepUses` and
`TestAuditGoModulesStepTakesTheInstallStepsCheckedValue` hold the modules step to its exact line shapes
and run it under `set -euo pipefail` with fakes, among them a self-test that cannot load the checkout and
a probe that answers with another Go, each failing the run with its own `::error`;
`TestScheduledSecurityAuditWorkflowBuildsGovulncheckWithGoModsGo` and
`TestAuditGoModGoOncePerJobRejectsALoosenedShapeOrWrite` still refuse a second read of go.mod's Go,
exempting exactly the probe, which reads no go.mod; and
`TestAuditGovulncheckScanLinesTakeTheFirstFormatAfterAVersionCheck` holds `govulncheck -version` and its
guard before the job's first `govulncheck -format` line, now the self-test, with the step named
`govulncheck` after it. The scheduled audit runs in no pull request check: the proof is a manual run whose
source scan writes a verdict.

## Amendment: the Claude Code CLI and its launcher are the audit's alone (issue #949, 2026-12-11)

The AI reviewer moved to agent-ci (`timothymamo/agent-ci`, ADR 0033's amendment) and `ci/aireview` was removed,
so where this ADR says the pinned CLI, `install-claude-code.sh` or `ci/internal/claudecode` is shared with the AI
reviewer, the audit is now their one user: `claude-code-launcher-importers` names the audit's library alone, the
launcher's forbidigo groups are renamed `claude-code-launcher-env` and `claude-code-launcher-one-process`, and
`claude-code-pin.yml` no longer watches `ai-review.yml` and now watches the scheduled audit's workflow, which reads
the pin and runs the installer. agent-ci pins its own CLI. The decision stands.

## Amendment: the download list is derived from the curls (issue #941, 2026-12-11)

*Context.* `check.AuditWorkflow` held a checksummed download only for the four tools its hand list names
(gitleaks, osv-scanner, zizmor, actionlint), so a curl added for any other file in any step could go unguarded
and pass the check.

*Decision.* The check derives the downloads from the workflow itself:

- **Every curl the check reads is a download.** A curl that writes a double-quoted file (`-o`, a short-flag group
  ending in `o`, or `--output`) is one the check can read; the file is read only up to the curl's own command's
  end, the next unquoted `;`, `&`, `|`, `(` or `)` outside a `$( )` (a `$( )` whose `$` is unquoted or inside
  double quotes is a command of the curl's own: the scan passes it, nested parentheses included, and goes on
  after its `)`), so a later command's `-o` (`tar -o`) is not the curl's, while a `-o` or `-O` after a
  `"$(...)"` is. A `\` that is not single-quoted escapes the byte after it, outside quotes, and in double
  quotes too, so a `\$(` (a literal `$` inside double quotes) opens no `$( )` and an `-O` after it is still
  the curl's. A download it cannot read is refused: a curl with no double-quoted output flag of its own (an
  unquoted or single-quoted target, a redirect, a pipe), a second output flag in the same command, `-O`, `-:`,
  `-K` (also inside a short-flag group, past any digit (`-0` to `-4`, `-6`) or `-#`), `--remote-name`,
  `--remote-name-all`, `--next`, `--output-dir` or `--config`, whole or abbreviated (curl takes any
  unambiguous prefix of a long option; the check refuses every prefix of one of those names at least as long
  as `--rem`, `--nex`, `--output-` or `--con`, which also refuses spellings curl itself finds ambiguous), any
  `--expand-` option (`--expand-output` writes a second file; every one takes its
  value from curl's variables, so the prefix is refused whatever follows it, abbreviated down to `--expa`),
  with or without `-o`, a `$(` that never closes on the line (the check cannot tell where the curl's command
  ends, so it fails closed), two downloads on one logical line, a line holding a backtick or an ANSI-C quote
  `$'`, or `wget`. `-K` and `--config` read more options from a file the check cannot see. Any command chained
  after the curl on its own logical line runs before the next line's guard, whatever it names, and is refused
  as a guard after the step uses the file, or as no guard at all when none follows.
- **Limits.** The rule reads curl and wget spelt as a command word, bare, escaped (`\curl`) or by absolute path
  (`/usr/bin/curl`), outside quoted text. `$CURL`, `bash -c "curl ..."`, `gh release download`, `python3 -c` with urllib, a flag written
  escaped or quoted (`\-O`, `"-O"`), which is not read as a flag, and similar deliberate spellings are not seen. That is accepted: the rule holds honest edits of one reviewed workflow, and
  the maintainer's review of the PR covers the rest. Some honest shapes fail closed instead: a trailing comment,
  or a trailing `;` or `; then`, on the curl's line is read as a chained use and refused (its message speaks of a
  use before the guard, which is misleading, but the check never passes such a line), so `if ! curl ...; then`
  is not accepted; write the curl on a line of its own and guard it on the next.
- **A `\` continuation is read as one command**, so flags split over lines are still seen.
- **The guard is the next command line after the curl**, at the curl's indentation, and names the same file:
  `if ! echo "${<TOOL>_SHA256}  <file>" | sha256sum --check --strict -; then`, with its `::error`, `exit 1` and
  `fi`. Neither a guard further down, after a use of the file, nor one in an enclosing block slips past: the
  first is refused as a guard after the step uses the file, the second as a guard in another block (one at any
  other indentation than the curl's). The file is the double-quoted value of the one output flag that is no
  part of a quoted value nor of a `$( )` (`-H "X-y: -o"` holds none), and curl or wget counts only as a command word outside
  quoted text, so an `echo "::error ..."` that names curl is no download, while a curl inside `"$( )"` is one.
- **The messages name the step**, so a red check says where the unguarded download is.

*The hand list stays.* The four tools' list holds what the derived rule cannot: that the curl exists at all (a
step that drops a tool's download is refused by name) and the pin's name (`GITLEAKS_SHA256` for gitleaks; the
derived rule does not infer the pin from the file). Its guard half overlaps the derived rule, so one missing
guard of a listed tool draws two messages; that is accepted as the price of keeping both rules simple. The
`gh api` zips stay under their digest rule. The decision stands.

## Amendment: COSIGN_SHA256 is checked against cosign's signed release (issue #943, 2026-12-11)

*Context.* Since issue #916, `COSIGN_SHA256` in the scheduled audit rested only on the hash Renovate takes from
the release and on the review of the PR that moves it ("cosign's digest is no longer signature-verified"
above). cosign is the tool the audit verifies the release's signatures with, so a wrong binary would weaken
every later check of the run.

*Decision.* A workflow of its own, `.github/workflows/cosign-pin.yml` ("Cosign pin", job "Verify the cosign
pin"), checks the pin. It reads `COSIGN_VERSION` and `COSIGN_SHA256` from the audit's workflow, never from a
second copy, and refuses a key that is missing, set on more than one line, or not a tag like `v1.2.3` and a
lowercase 64-digit hex digest. Then:

1. It downloads the release's `cosign_checksums.txt` and its Sigstore bundle,
   `cosign_checksums.txt.sigstore.json`, and verifies them with `cosign verify-blob --bundle` against the
   identity sigstore/cosign's installation documentation names: `keyless@projectsigstore.iam.gserviceaccount.com`,
   issuer `https://accounts.google.com`. cosign's releases are signed from Google Cloud Build, not from a GitHub
   workflow (the v3.1.6 bundle's certificate holds that address and issuer and no repository or tag), so the
   GitHub-workflow identity the task first suggested does not exist. The cosign that verifies comes from
   `sigstore/cosign-installer`, pinned by digest as `infra-tools.yml` and `release.yml` pin it, which checks the
   cosign it installs: never the binary under test. The verifier is the installer's default cosign (v3.1.5 at
   installer v4.1.4, commit `881c63bd87e38389154debd8331404ce7ca8a3ab`, its `action.yml`'s `cosign-release`
   default read at that commit); a Renovate bump of the installer moves that default with it. It only
   authenticates the bundle.
2. Because the certificate names no tag, the signed file must hold exactly one line for
   `cosign-linux-amd64_<version>_linux_amd64.sbom.json`, so the signed checksums file of another release cannot
   vouch for the pin, and its one line for exactly `cosign-linux-amd64` must equal `COSIGN_SHA256`.
3. It downloads the asset from the tag, requires its SHA-256 to equal the pin, and runs
   `gh release verify-asset <version> <asset> -R sigstore/cosign`: GitHub's signed release attestation that a
   file of this digest is an asset of the release at that tag (sigstore/cosign publishes one; it is a release
   attestation, not build provenance, so `gh attestation verify` with a signer workflow does not apply).

Every download is `curl -fsSL --proto '=https' --tlsv1.2` with timeouts and retries into a fresh directory under
`RUNNER_TEMP`, and the job holds `contents: read` alone under a workflow-level `permissions: {}`.

*Triggers.* The job runs on every pull request, not only on those that change the pin, on a push to `main` that
changes either workflow, and weekly (Mondays 06:00 UTC, with the Security workflow). A `paths:`-filtered
`pull_request` trigger reports nothing on the PRs outside its paths, and a required check that never reports
blocks them, so only an unfiltered trigger lets the maintainer make "Verify the cosign pin" a required status
check, as `infra-tools.yml` did for OpenTofu's pins (issue #422). It takes well under a minute. The weekly run
catches an asset replaced under a tag already pinned. Whether to make "Verify the cosign pin" a required check
stays the maintainer's decision, not this amendment's; until then, a Renovate PR that moves cosign fails a visible
check when the new digest is not the one cosign signed. *Amended 2026-12-15 (issue #1011):* the job still runs
and reports on every pull request, but it verifies the pin only when the pull request touches it, and a
push to `main` also triggers it when `.github/scripts/pin-paths-changed.sh` changes; see "Amendment: the pin
checks decide whether a pull request touches their pins".

*Limit: a pull request runs its own copy.* On `pull_request` GitHub runs the PR's own `cosign-pin.yml`, so a PR
that edits the check could make it pass (the same limit as the Claude Code pin check, ADR 0033 as amended by
issue #452). `test/architecture`'s `TestCosignPinWorkflow` holds the workflow's invariants on its text with
comments stripped: one `run:` step under `set -euo pipefail`, every check tied to its own `exit 1` branch, the
`verify-blob` command equal to its exact text (bundle, identity, issuer and file, so a chained `|| true`, an added
flag such as `--insecure-ignore-tlog` or another argument is refused), no `exit 0` and no unquoted `|| true` or
`|| :` anywhere in the script (the one `|| true` inside the `"$(...)"` that reads a pin's lines is allowed,
because the guard right after it reads that result), no `set +e`, `set +o errexit` or `set +o pipefail` (any
`set` that turns an option off (`set +...`, also after other options as in `set -u +e`; `set +x` included) is
refused, wherever it stands), no `if:` and no `continue-on-error`, every checkout without persisted
credentials, the schedule trigger, and the installer pinned by commit SHA with no `cosign-release` override.
Its scan of the words the shell runs takes quoted spans out, and a backslash outside quotes escapes the byte
after it, so a `\"` opens no quoted span that could hide a `|| true` after it. It also refuses copies of the
file weakened in each of those ways, so an edit that breaks one fails `make check` unless the test changes
too, which shows in the PR's diff; the maintainer's review of the PR covers the rest. *Limits:* other green
tails, such as `|| /bin/true`, `|| sleep 0` or `exit  0` (two spaces), and an escaped `\set +e`, are not
seen. That is accepted: every guard line of the script is pinned to its exact text, and the maintainer
reviews the file. *Amended 2026-12-15 (issue #1011):* "one `run:` step" and "no `if:`" no longer hold as
written: the job gains a decision step before it (`id: changes`, a `run:` of
`.github/scripts/pin-paths-changed.sh`), and the installer and the check carry
`if: steps.changes.outputs.pin != 'false'`. The test now holds exactly one `run:` step besides the decision
step, exactly that guard on every step after the decision and none on the steps up to it, and still no `if:`
on the job and no `continue-on-error`; see the amendment named above.

*Proof.* The step's script was run outside Actions against the real v3.1.6 release: it passes for the current
pin, and fails with a wrong digest (another asset's, from the same signed file), with `COSIGN_VERSION` set to
v3.1.5 while the digest stays v3.1.6's, with a malformed version, with an uppercase digest, and with the key set
twice.

*Consequences.* A PR that moves `COSIGN_SHA256` to a digest the release did not sign fails "Verify the cosign
pin". The check trusts sigstore's Google signing identity and GitHub's release attestations; if a later cosign
release stops publishing the bundle, the versioned SBOM line or the release attestation, the job fails closed and
this amendment is revisited. The decision stands.

## Amendment: every gitleaks run passes dev/gitleaks.toml (issue #975, 2026-12-14)

gitleaks v8.30.1's bundled `age-secret-key` rule knows only the legacy `AGE-SECRET-KEY-1...` identity, so a
post-quantum age private key (`AGE-SECRET-KEY-PQ-1...`, the identity `age-keygen` makes by default from age
v1.4.0, and the keys' form once issue #948 lands) passed every gitleaks scan. The repository now holds one gitleaks
configuration, `dev/gitleaks.toml`: `[extend] useDefault = true` and one rule, `age-secret-key-pq`,
`(?i:AGE-SECRET-KEY-PQ-1[QPZRY9X8GF2TVDW0S3JN54KHCE6MUA7L]{58})|age-secret-key-1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{58}`
with the keywords `age-secret-key-pq-` and `age-secret-key-1`. It names the post-quantum form in any case and the
lower-case legacy form: the default `age-secret-key` rule is case-sensitive, and Bech32 is not, so a lower-case
legacy key is the same key once upper-cased and no default rule reports it (mixed case is not valid Bech32).
Upper-case legacy keys stay with the default rule, so each key is one finding and one `.gitleaksignore`
fingerprint, not two (a rule matching the upper-case legacy form too made every such key a double finding).
A mixed-case legacy key (`Age-Secret-Key-1` and an upper-case body, say) matches neither rule; it is not valid
Bech32, but upper-casing it recovers the key, and that gap is accepted, because RE2 has no lookahead to exclude only
the all-upper-case form from a case-insensitive legacy branch. It holds no allowlist, no `disabledRules` and no path, so it can only add findings (test/lint,
`TestDevGitleaksConfigAddsThePostQuantumAgeRule`). The data part is 58 characters for both forms: age v1.4.0's
`HybridIdentity.String` Bech32-encodes the ML-KEM-768+X25519 private key under the HRP `AGE-SECRET-KEY-PQ-`, and
that key is its 32-byte seed (Go's `crypto/hpke` refuses any other length): 52 data characters and a 6-character
checksum.

It is not the root `.gitleaks.toml`: gitleaks reads that file by itself whenever it exists, which is why test/lint
refuses a tracked one and `dev/gitleaks.sh` refuses one that merely exists (ADR 0057). A file at a non-default path
is read only where a run names it, so every run names it with `--config`: `dev/gitleaks.sh` (resolved from the
script's own directory), and in this workflow the checks job's history scan and the publish job's stdin scan of the
result, both as `${GITHUB_WORKSPACE}/dev/gitleaks.toml` from the job's checkout of `github.sha`, which the jobs'
`if:` holds to `main` (test/architecture, `TestScheduledAuditWorkflowPassesGitleaksTheRepositoryConfig`). gitleaks
stops with an error when the file `--config` names cannot be read, so a missing file fails the scan rather than
narrowing it; in the checks job that is recorded as `history-secrets tool-failed`.

The publish program's own gitleaks scans (`ci/auditpublish/internal/github`, `gitleaksArgs`) are unchanged and pass
no `--config`: every text the program hands gitleaks has passed the core's `ScanPublic` or `ScanAdvisory` first
(`publish.go`, step 5), and the core's pattern already refuses the post-quantum form (issue #947). That is defence
in depth already in place; passing the configuration to the program too would need a flag and a tester round of its
own.

## Amendment: the secrets reader's token, agent-ci's called workflow, and the narrowed token's refusal (issues #1000 and #986, 2026-12-14)

### The checks job holds one App credential: the secrets reader's (issue #1000)

Row 15 read the repository's and the environments' secret names, and the environments' variable names,
with the job's `GITHUB_TOKEN`, which can hold no Secrets or Environments permission: every run recorded
them "not run (read refused)". A second App, **the secrets reader**, holds **Secrets read and
Environments read** and nothing else (and the Metadata read every App holds), installed on this
repository alone. This amends Decision 1's "so no App credential reaches the checks job": the audit
App's token is still minted only in the publish job, and the checks job now holds this one read-only
App credential.

- **Where it is minted.** One step of the checks job, `Mint the secrets reader's token`
  (`id: secrets-reader`), the last before row 15's `Supply-chain reads`, so every step that runs
  release or third-party code (rows 7 to 14) has finished before the token exists. It uses
  `actions/create-github-app-token` at the publish job's pin, with `client-id:
  ${{ vars.AUDIT_SECRETS_READER_CLIENT_ID }}` and `private-key:
  ${{ secrets.AUDIT_SECRETS_READER_PRIVATE_KEY }}`, both in the `security-audit` environment, no
  `owner` and no `repositories` (so the token is scoped to this repository), and exactly
  `permission-secrets: read` and `permission-environments: read`. Both are declared inputs of the action
  at the pin and keys of the documented `permissions` body, so this narrowing is the documented one, not
  #984's undeclared key. The action's post step revokes the token.
- **Where it is read.** Only `Supply-chain reads`, as `AUDIT_SECRETS_READER_TOKEN` in its step-level
  `env:` beside `AUDIT_SECRETS_READER_OUTCOME` (`${{ steps.secrets-reader.outcome }}`), and in its
  script only by `read_names`: its guard and its one call, `GH_TOKEN="${AUDIT_SECRETS_READER_TOKEN}"
  read_api "$@"`, which sets the token for that call alone. The three names reads go through
  `read_names`; the environment and branch-policy reads, and every other read, stay on the job's token.
  The endpoints return names; the environment variables endpoint also returns values, which the jq
  filter drops, as before.
- **It fails closed.** `continue-on-error: true` on the mint step alone: a missing client ID or key, an
  App without either permission ("Setting a permission that the installation does not have will result
  in an error", the action's README) or a refused mint must not end the run's report. Its outcome is then
  not `success`, `read_names` records each names read in `read-refused.txt` and sends nothing, and the
  step adds the limits line `supply-chain: the secrets reader's token was not minted (...): not run
  (read refused)`. Until the maintainer creates the App, every run reports so. A mint that succeeded
  but whose read is refused is recorded by `read_api`, as every read is.
- **The repository's variable names** stay on the job's token and so stay "not run (read refused)": the
  secrets reader holds no Variables read, since the maintainer's decision on issue #1000 limits it to
  Secrets read and Environments read. Adding it, with a `permission-variables: read` input, stays a listed
  maintainer option, not designed in here.
- **Residual risk.** A process an earlier step of the job left on the runner could read the mint step's
  environment (the key) or the read step's (the token). Its reach is the App's two read permissions on
  this repository: secret names, environment names and environment variable values, never a secret's
  value. The key itself could mint a full token of the App's installation, which is why runbook step 1
  holds the App to those two permissions and step 9 re-checks them on every run.
- **The budget.** The step's `timeout-minutes` is 2: the checks job's steps add up to 353, with the
  job's 5 minutes of set-up and post steps exactly its 358. So the agent-ci fetch below is no step of its
  own.

`check.AuditWorkflow` holds all of it: the step in the closed list between row 14 and row 15, its `id`,
its timeout, its two `with:` reads and exact pair of permissions (a missing one, another one, another
value or another case refused), `continue-on-error` on that step alone (and, since issue #1028, the fuzz step) and only as `true`, the publish
mint's `id: app` and still no `permission-*` input there, the key, client ID and token output each read
in its one place, the supply-chain step's four `env:` names, `read_names`'s guard as the function's
first lines and its call after them, the three names reads through it and their old `read_api` forms
refused, every other `read_names` line refused (the three calls are a closed set, so no other endpoint
or filter goes out with the token), the token's variable on exactly those two script lines, and the
not-minted limits line. Since the token is in the step's environment, no deny list closes the step:
`check.AuditWorkflow` holds `Supply-chain reads`' **whole script exactly**, line by line, comments
included, as it holds other steps' scripts (review round 2), so any line the pin does not hold is
refused: another `read_names` call however spelt (quoted, after `true &&`, in an `if`), a second
`read_api()` or `read_names()` definition, `jq -n '$ENV'`, awk's `ENVIRON`, `eval`, `bash -c`. A change
to the step is a change to the pin in the same commit. The named messages stay beside it, so a refusal
says what was found: `printenv`, `env` or a bare `set` as a command, `${!` indirection, `/proc/` and
`environ`, `declare -p` (or a bare `declare` or `typeset`), `export -p` (or a bare `export`), `compgen`,
`$ENV` and `ENVIRON`, `eval` and a shell's `-c`.

### agent-ci's called AI review workflow in the results (issue #1000)

The AI review's safety rests on agent-ci's called workflow (ADR 0033's amendment of issue #1000). So
that the model can trace it, row 15 also reads the commit `.github/workflows/ai-review.yml` pins, with
one `sed` of the one pin shape, and when that is exactly 40 hex digits writes it to
`supply-chain/agent-ci.txt` and fetches agent-ci's `.github/workflows/ai-review.yml` at that commit
through `read_api` with the job's token (a public read): `repos/timothymamo/agent-ci/contents/...?ref=<sha>`
with the filter `.content | @base64d`, so `supply-chain/api/agent-ci-ai-review.json` holds the raw YAML
(gh's jq prints a string unquoted; the name keeps `read_api`'s one `.json` path). Two pin lines, or one
of any other shape, never reach a URL: the step adds the limits line `supply-chain: ... agent-ci's
ai-review.yml was not fetched`. No curl: the checks job's curls are downloads whose guard demands a
checksum pin (issue #941), and `check.AuditWorkflow` refuses any curl in this step, as a shell word,
by a path (`/usr/bin/curl`) or in quotes. It holds the `sed` line, the shape guard and its branches,
and the read with its decoding filter, each whole. The fetched file is one more piece of untrusted data
the model reads, beside the other API reads (Renovate's pull requests among them): it is pinned by
commit in a maintainer-owned repository, so its text is as trusted as that pin, and the model treats
it as data, never as instructions.

### Why the narrowed token's branch write was refused is open (issue #986)

*Amended 2026-12-16:* decided by "Amendment: the narrowed token again, and the report commit on main's
head" at the end of this record; this section stays as the record of the question.

The publish token stays **the full installation token**: the mint step asks for no `permission-*` input,
as issue #984 restored. Issue #986 stays open until the maintainer's diagnostic below answers it.

**Facts from the runs.** The refused publish was attempt 1 of run 49137905240 (2026-12-13, 17:49Z): the
blob, tree, commit and compare calls succeeded with the narrowed token, and the one refused call was the
report branch's creation, `POST repos/{owner}/{repo}/git/refs` ("writing the report's branch",
`publish.CheckWriteBranch`). The mint accepted all four inputs, `repository_advisories` included,
although the action at the pin declares no such input (it forwards every `INPUT_PERMISSION-*`
variable). The report commit's parent is the audited commit, not main's head at publish time: that run
audited `ddbe7449`, and by the publish main was at `681abc00`, four workflow files later (`ci.yml`,
`release.yml`, `scheduled-security-audit.yml`, `security.yml`). It is the only run in which main's
workflows moved during the run; runs 49256157950, 48779973249, 48635250486 and 45844850567, all with the
full token and all published, had no workflow difference between the audited commit and main at publish
time. So no run has tested the full token under the same race, and #984's revert is not evidence that
narrowing caused the refusal. The audit App holds no Workflows permission (Decision 1). Of the rulesets,
only "Audit report branches" (`refs/heads/security-audit/**`: creation, update, deletion,
non_fast_forward) applies to the ref, and only a bypass actor passes its creation rule.

**What the documentation says.** `POST /repos/{owner}/{repo}/git/refs` is listed under both Contents
write and Workflows write, with the "additional permissions" mark
(https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps); Workflows is the
permission for editing `.github/workflows/`
(https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app);
creating a release on a commit that changes a workflow file and has no existing ref needs it
(https://github.blog/changelog/2023-11-02-github-actions-enforcing-workflow-scope-when-creating-a-release),
which is about releases and does not say what the change is measured against. The documented
`permissions` body of an installation token lists no `repository_advisories` key
(https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app). No page says
that an App's ruleset bypass depends on its token's permissions, or that a narrowed token loses it
(https://docs.github.com/en/rest/repos/rules). Rule Insights and the rule suites API
(`GET /repos/{owner}/{repo}/rulesets/rule-suites`, up to a month back) show which rule refused or was
bypassed; the agents' token is refused on it.

**Two open candidates.** (a) GitHub's workflow-file check fires on `POST git/refs` for a new branch whose
tree differs from the default branch's `.github/workflows/`: then the full token fails the same race,
narrowing was never the cause, and every run that overlaps a change to main's workflows (a Renovate
action bump, say) cannot publish. (b) A token narrowed with `permissions` loses the App's ruleset bypass.
The evidence (one run, one race, the refusal at exactly the call the Workflows table names) favours (a);
the documentation settles neither.

**The maintainer's diagnostic.** Step 0, reads only, before about 2027-01-12 (the API's longest period is
a month), on the admin machine with the maintainer's own `gh`: the rule suites of
`refs/heads/security-audit/2026-12-13-49137905240` (a `fail` on "Audit report branches" creation means
(b); a `bypass`, a `pass` or no suite means the ruleset did not refuse it, so (a)), the same for
`refs/heads/security-audit/2026-12-14-49256157950` as the control, and the ruleset's `bypass_actors`.
Step 1, only if step 0 points to (a): dispatch a run on main with the full token, and after its Checks
job has started and before its Publish job, merge an approved pull request that changes a file under
`.github/workflows/`. A publish refused with "writing the report's branch" confirms (a): the follow-up is
to parent the report commit on main's head at publish time (keeping the compare check against the
audited commit's report path), and then to narrow the token again to #960's four inputs. A publish that
succeeds rules (a) out for the full token. A next run, with the four inputs and no movement of main,
then tests (b). A refused run publishes nothing and can be dispatched again. Optional, as a code change:
let the publish program log the ref write's HTTP status and its `X-Accepted-GitHub-Permissions` header,
never the body; that changes this record's "the status is not logged, by design", so it is the
maintainer's call. If step 1 confirms (a), the latent race is filed as an issue of its own.

## Amendment: the pin checks decide whether a pull request touches their pins (issue #1011, 2026-12-15)

*Problem.* Issue #943's "Verify the cosign pin" and `infra-tools.yml`'s two jobs (`verify-tofu-pins`,
`verify-provider-lock`, ADR 0039) ran their full check on every pull request, so they could be required, and
so downloaded release assets from GitHub and the OpenTofu registry on every pull request, whatever it changed:
time, and a red check on unrelated pull requests whenever a download failed.

*Decision.* The jobs still run and report on every pull request, with no `paths:` filter on `pull_request`, so
each can stay a required status check, as the Claude Code pin check does (ADR 0033 as amended by issue #452).
Each job's first step after the checkout (`fetch-depth: 2`) is a decision step, `id: changes`, that runs
`.github/scripts/pin-paths-changed.sh` with the job's path patterns as arguments; the script, shared by the
three jobs and whose header holds the contract, writes `pin=true` or `pin=false` to `GITHUB_OUTPUT`, and every
later step (the cosign installer where there is one, the check) carries `if: steps.changes.outputs.pin != 'false'`, so with
`pin=false` the job passes without downloading anything. The patterns:

| Workflow | Patterns |
|---|---|
| `cosign-pin.yml` | `.github/workflows/scheduled-security-audit.yml`, `.github/workflows/cosign-pin.yml`, `.github/scripts/pin-paths-changed.sh` |
| `infra-tools.yml` (both jobs) | `infra/*`, `dev/tofu.sh`, `dev/infra-lock-compare.sh`, `.github/workflows/infra-tools.yml`, `.github/scripts/pin-paths-changed.sh` |

A pattern is a bash pattern, in which `*` crosses `/`, so `infra/*` matches `infra/site/main.tf` as the push
filter's `infra/**` does. Each step single-quotes every pattern argument, so the shell hands the script the
pattern itself, not the files it matches in the checkout.

*It fails closed.* The script writes `pin=false` only on `GITHUB_EVENT_NAME` exactly `pull_request`, a `HEAD`
that is a merge commit with exactly two parents whose second parent is the event's `pull_request.head.sha`
(read from `GITHUB_EVENT_PATH`, and refused unless it is a 40- or 64-digit lower-case hex object name), and a
`git diff --no-renames --name-only -z HEAD^1 HEAD` that succeeded and listed no path matching a pattern. Every
other case writes `pin=true` or fails the step: no pattern, an unset or empty `GITHUB_OUTPUT`, a missing event
file or head sha, parents the other way round. A missing or garbled output runs the check too, since the guard
is `!= 'false'`. It never prints a path or a value of the event. A push to `main` and the weekly schedule always
run the full check. The push `paths:` lists gain `.github/scripts/pin-paths-changed.sh`, since a change to the
decision changes what both checks run. Permissions are unchanged: `contents: read` on each job, no
`pull-requests` scope (the diff is git's, not the API's file list).

`claude-code-pin.yml` keeps its own inline decision step (issue #452). The script is modelled on that step,
with the paths as arguments and extra fail-closed checks: an unset or empty `GITHUB_OUTPUT`, a missing event
file, and a head sha that is not 40 or 64 lower-case hex digits. Moving that step to the script is not part
of this change.

*Limit.* As before, a pull request runs its own copy of the workflows and of the script, so it could make the
decision skip the check; such a pull request changes a pinned path itself (each workflow and the script are
among their own patterns), so the decision runs the check on it, and its diff is in front of the maintainer.
`test/ci`'s `pinpathschanged_test.go` runs the script in temporary git repositories with real merge commits,
and `test/architecture`'s `TestCosignPinWorkflow` and `test/devenv`'s workflow tests hold the steps' shape and
guards. The decision stands.

## Amendment: the narrowed token again, and the report commit on main's head (issues #986 and #1014, 2026-12-16)

*Problem.* Issue #634 narrowed the publish token to four `permission-*` inputs (PR #960, main `ddbe7449`);
run 49137905240 then wrote the report's blob, tree and commit and was refused creating its branch
(`POST R/git/refs`, "writing the report's branch"), and PR #985 reverted the narrowing (issue #984). Since
then the token is the full installation token, which audit finding fp-9bd3ed419d4c (issue #1014, zizmor
rule `github-app`, low) and the earlier fp-6f7c932497a3 and fp-acc5a3ed6f54 name: a permission granted to
the App later reaches the token at once.

*The runs.* The report commit's parent has been the audited commit, so its tree is the audited commit's
plus the report. "Workflow commits" are the commits that changed `.github/workflows/` merged on main
between the run's head and its Publish job:

| Run | Token | Head | Workflow commits merged on main between the run's head and its Publish job | Publish |
|---|---|---|---|---|
| 49137905240 | narrowed | `ddbe7449` | 5: `95d6eb2b`, `a3263285`, `75c68c93` (17:05Z), `681abc00` (17:20Z) before Publish at 17:48Z; `d5b11c6d` (17:50Z) after | refused at ref creation |
| 49521151931 | full | `f77bf798` | none | published |
| 49256157950 | full | `a91085ce` | none | published |
| 48779973249 | full | `af7c4eca` | none | published |
| 48635250486 | full | `6eebf412` | none | published |

The maintainer's diagnostic step 0 (2026-12-15, reads only, issue #986's first comment): the refused
branch `security-audit/2026-12-13-49137905240` has **no rule suite**, so the refusal came before any
ruleset was evaluated; the control, run 49256157950's branch, has suite 5801405325 with `bypass` on
"Audit report branches", whose one bypass actor is the audit App (`Integration` 5875190, `always`). The
one refused run is the narrowed one and also the one run whose main moved under `.github/workflows/`
during the run: the two factors are confounded, and no run has tested either alone.

*What the documentation establishes, and what it does not.*

- `POST /repos/{owner}/{repo}/git/refs` is listed under "Repository permissions for 'Contents'" (write)
  and again under "Repository permissions for 'Workflows'" (write), each row with the "Additional
  permissions" mark, which the page defines as an endpoint that "requires more than one permission or
  accepts any one permission from a set" and refers to the endpoint's own page
  (https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps). The Workflows
  table holds exactly the six endpoints that can put a commit behind a ref or a file into the tree:
  `PUT` and `DELETE .../contents/{path}`, `POST .../git/refs`, `PATCH .../git/refs/{ref}`, `POST
  .../releases`, `PATCH .../releases/{release_id}`.
- The endpoint's own page states no permission and no workflow rule; its only constraint is that a
  reference cannot be created in an empty repository
  (https://docs.github.com/en/rest/git/refs#create-a-reference).
- The installation-token API: "If `permissions` is not specified, the installation access token will
  have all of the permissions that were granted"; a token cannot be granted a permission the App was not;
  the `permissions` object lists `workflows` ("to update GitHub Actions workflow files", `write` only) and
  no `repository_advisories` key; the page says nothing of rulesets or bypass
  (https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app). The action's
  README: "By default, the token inherits all of the installation's permissions", and each
  `permission-<name>` input narrows it (https://github.com/actions/create-github-app-token#readme).
- The Workflows permission is the one an App asks for to "access or edit" files in `.github/workflows`
  (https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app).
- The one documented rule of that check on a ref-less commit is about releases: since 2023-11-02 creating
  a release whose `target_commitish` is a commit SHA "that modifies an Actions workflow file" and has no
  existing ref needs `workflows: write`
  (https://github.blog/changelog/2023-11-02-github-actions-enforcing-workflow-scope-when-creating-a-release).
- The refusal "refusing to allow a GitHub App to create or update workflow ... without `workflows`
  permission" is git push's answer to a push that adds or changes a workflow file; it appears in GitHub's
  community answers and issue trackers (for example
  https://github.com/actions/create-github-app-token/issues/301), not in GitHub's reference documentation.

So the documentation establishes: ref creation needs **Contents write** and, when the ref brings in a
workflow change, **Workflows write**; nothing else, never Administration. It does **not** establish
against what the change is measured. Read literally, "a commit that modifies a workflow file" is the
commit's own diff from its parent, and the report commit's own diff was only the report, so under that
reading hypothesis (a) of issue #986 (the workflow-file check, a race the full token would hit too) does
not explain run 49137905240. Read as "the new ref's tree differs from the default branch's under
`.github/workflows/`", it does. Hypothesis (b), that a token narrowed with `permissions` loses the App's
ruleset bypass, is neither stated nor ruled out by any page, but step 0's missing rule suite speaks
against it: a lost bypass is a ruleset refusal, which leaves a `fail` suite. Both stay hypotheses; the
decisions below do not depend on which is right.

*Decision 1 (D1): the token asks for exactly four permissions again.* The publish job's mint step passes
`permission-contents: write`, `permission-pull-requests: write`, `permission-issues: write` and
`permission-repository-advisories: write`, and nothing else: no `permission-workflows` (the App holds no
Workflows permission and never will, Decision 1) and no `permission-administration`, since the
documentation names no other permission for ref creation. The mint accepted exactly this set in run
49137905240. `check.AuditWorkflow` (`test/architecture`) pins exactly that set on the step "Mint the
audit App's token", as it pins the secrets reader's read pair: a missing input, an input outside the
four (`permission-workflows`, `permission-administration`, `permission-security-events`, any other), a
value other than `write`, an input given twice and a case variant of a key (`Permission-Contents`) are
each refused by name; `client-id` and `private-key` stay the only other keys. The step's comment states
the four and cites this amendment. Decision 1's grants remain the outer bound, and the runbook's step 9
still re-checks them every run.

*Decision 2 (D2): the report commit's parent is main's head at publish time.* Weighed:

- (a) **Parent on main's head** read at publish time, the audited commit named in the commit message
  (it already is: `Commit <sha>, release ...`) and in the report and the pull request's body. The new
  ref's tree is then main's tree plus the report, so its workflow files equal main's under **both**
  readings above, and the ref creation needs Contents write alone. A run no longer fails because main's
  workflows moved during its hours, and the next narrowed run tests (b) alone. **Taken.**
- (b) **Detect the divergence** (compare the audited commit with main's head for `.github/workflows/`
  changes) and fail with a line naming the race. It fixes nothing: every run that overlaps a Renovate
  action bump or any workflow merge still publishes nothing, and a compare's file list is paged at 300
  files, so a long gap needs more reads. Rejected.
- (c) **Give the App Workflows write**, or retry the ref write on a refusal. The first breaks Decision 1
  (the App can never change `.github/workflows/`, which the audit-paths fence relies on); the second
  breaks "a write is never retried". Rejected. The documentation suggests no better option: no endpoint
  creates a ref while skipping the check, and a ruleset cannot waive a permission.

(a) keeps every security property:

- **The fixed endpoint table** stays fixed. It gains one read row, and main's head becomes a bound value,
  `{base}`, which every row that names it matches only once the program has read it (as `{commit}` does
  for a scope without one). The commit body's one parent is `{base}`, no longer free.
- **Only the report changes.** The compare before the ref binds the new commit to `{base}` exactly as it
  bound it to the audited commit: `ahead`, `ahead_by` 1, `behind_by` 0, the merge base `{base}`, and
  exactly one file, the report's path, `added`. The pull request's diff against main is therefore the
  report alone, as before, and the audit-paths check (`docs/security/` only, base `main`) is unchanged.
- **The audited commit stays bound.** Before the write, a second compare proves the audited commit is
  main's head or an ancestor of it (`ahead` or `identical`, `behind_by` 0, the merge base the audited
  commit), so `{base}` is a later state of the same `main`, never another branch's commit; the table
  allows that compare only from `{commit}` to `{base}`.
- **No workflow runs anything new.** The compare still comes before the ref, so a push-triggered
  workflow on the report's branch runs main's head plus the report, which `main`'s own runs already
  cover; before, it ran the audited commit's older workflows plus the report.

What (a) changes: the report's branch holds main's later commits beside the audited one, so its tree is
not the audited tree; the report states the audited commit, which is what it audits. A report of an
older commit is merged on a newer main, as any merge of the report pull request did before.

*The calls of `PublishReport`*, in this order (replacing "The report's publication (PR 4b)"):

1. `GET R/git/ref/heads/<branch>`: unchanged (404 goes on, 200 `ErrBranchExists`, any other status
   `ErrGitHub`, "reading the report's branch").
2. `GET R/git/ref/heads/main` (new row): 200 with `ref` exactly `refs/heads/main`, `object.type`
   `commit` and `object.sha` 40 lowercase hex, which becomes `{base}`; anything else is `ErrGitHub`,
   "reading main's head".
3. `GET R/compare/<audited commit>...<base>`: 200 with `status` `ahead` or `identical`, `behind_by` 0
   and `merge_base_commit.sha` the audited commit, its files not read; another 200 is `ErrReportDiff`
   (outcome 1), another status or no comparison `ErrGitHub`, "comparing the audited commit with main's
   head". Nothing is written before it passes.
4. `GET R/git/commits/<base>` (row 4): the answer's `sha` must be `{base}`, its `tree.sha` (40 hex) is
   the base tree; anything else is `ErrGitHub`, "reading main's head commit". The audited commit itself
   is no longer read: step 3 proved it on main.
5. `POST R/git/blobs`, 6. `POST R/git/trees` (base tree step 4's), unchanged; 7. `POST R/git/commits`
   with `parents: [<base>]`.
8. `GET R/compare/<base>...<step 7's sha>`: the checks of the former step 6 with `{base}` for the audited
   commit (`ahead`, 1, 0, merge base `{base}`, exactly the report added); `ErrReportDiff` otherwise,
   `ErrGitHub` on another status, "comparing main's head with the report's".
9. `POST R/git/refs`, unchanged. **On a refusal**, one more call, `GET R/git/ref/heads/main` (step 2's
   row, the one call a run makes twice, and only here): if it answers as step 2 requires with a sha
   other than `{base}`, the refusal is marked "writing the report's branch as main moved"; in every
   other case (the same sha, any other answer, gh's own failure) it stays "writing the report's
   branch". Both are `ErrGitHub`, outcome 8, and nothing is written after either.
10. `POST R/pulls`, unchanged.

*The table's changes:* a new row `GET {repo}/git/ref/heads/main` (no body); the compare row
`{repo}/compare/{commit}\.\.\.{sha}` is replaced by two, `{repo}/compare/{commit}\.\.\.{base}` and
`{repo}/compare/{base}\.\.\.{sha}`; `BodyCommit` is `{message, tree: <40 hex>, parents: [{base}]}` and
refuses every body while `{base}` is unset. `{base}` is a new field of `Scope`, `Base`, empty until step
2 answers: `NewClient` refuses a scope whose caller set any `Base` on a client that may write, and the
table's scope check one that is not 40 lowercase hex with its `Commit` ("the scope's base set by a
writing client's caller or not 40 lowercase hex with its commit"), and `PublishReport` binds it from step 2's answer only while it runs, clearing it on every
return, success or refusal, so no later call can parent a commit on it or compare against it.

*The remaining window, and the limits line.* Main can still move between step 2 and step 9, a few
seconds of calls. If hypothesis (a) holds in its tree reading, a workflow merge in that window refuses
the ref, and the summary line is `GitHub call failed: writing the report's branch as main moved: see
runbook`; runbook step 11 says it is that race and that the fix is to dispatch the run again (a refused
run publishes nothing: no ref, no pull request, only unreferenced objects GitHub collects). A refusal
with main unmoved keeps `GitHub call failed: writing the report's branch: see runbook`. The status is
still not logged.

*What the next run tells.* With D2 in place no run has a workflow difference between its new ref and
main, so a narrowed run refused at the ref with main unmoved points at (b) or a cause no page names. The
fallback is then issue #632's option (a) once more, one documented revert of D1 alone: the four
`permission-*` lines of the mint step; in `check.AuditWorkflow`, the publish step's four
`appPermissions` (its spec then asks for none, and every `permission-*` input is refused as before this
amendment); and the cases of `auditworkflow_test.go` and the lines of `testdata/auditworkflow/valid.yml`
that pin them. D2 stays either way: it removes a race the full token may also hit. The maintainer's
timed race run (issue #986, step 1) is no longer needed to decide; it can still confirm the tree reading
of (a) on the old code, at the cost of one run.

*Where it is held.* `ci/auditpublish/internal/github` (`endpoints.go`'s table and body rules,
`report.go`'s `PublishReport`, `client.go`'s `Scope`) and its fake-`gh` tests; the check phrases in
`ci/auditpublish/internal/publish/check.go` ("reading main's head", "comparing the audited commit with
main's head", "reading main's head commit", "comparing main's head with the report's", "writing the
report's branch as main moved"; "reading the audited commit" and "comparing the audited commit with the
report's" go) and runbook step 11's list in `docs/dev-environment.md`; `check.AuditWorkflow` and the
mint step in `.github/workflows/scheduled-security-audit.yml` for D1.

## Amendment: a finding's fingerprint from its check, a checked rule id and an anchor (issue #1042, 2026-12-17)

*Problem.* A fingerprint is a digest of the finding's rule, file and sink ("Fingerprints", above). The
model writes the rule and the sink as free text, and it words them differently from run to run, so one
unchanged finding gets a new fingerprint each run and a merged False positives row, which matches only an
exact fingerprint, never drops it again. The report of 2026-12-16 (run 49903930664) shows it: zizmor's hit
on the three constant expressions of `.github/workflows/ci.yml` has five rows (fp-e80e6658735a,
fp-3e4183e53e13, fp-405c660d431c, fp-799cc6e377ae, fp-275203094474) and is `new` again; the two
`pull_request_target` hits and scorecard's Maintained and Contributors scores churn the same way. No issue
is filed wrongly, but the report never gets quieter.

*Decision.* The fingerprint's input changes, and its version with it:

```
"shift2eu-audit-fingerprint/v2" NUL check NUL rule NUL file' NUL anchor'
```

- **check** is the finding's check id, one of the fifteen (`isCheckID`), already validated and required
  to be a check that ran. It enters the input so that two checks never share a fingerprint by their other
  parts.
- **rule** is no longer free text. Its accepted shape depends on the check (below): a tool's own rule id
  under the tool's name for the checks a tool reports (`zizmor:obfuscation`, `scorecard:Maintained`,
  `GO-2026-1234`, `gitleaks:generic-api-key`), and a lowercase kebab-case slug for the checks the model
  judges by reading (`pull-request-target`, `unbounded-read`).
- **anchor** is a new field of the result, `findings[].anchor`: empty, or the name of the smallest named
  unit of the file that holds the finding, written as the file writes it (a workflow's `jobs.<job-id>`, a
  Go function or `Type.Method`, a Makefile target, a settings file's top-level key path). It takes the
  sink's place in the input: the sink stays in the schema, validated as before, and still goes into a
  draft advisory's description, but it is no input of any fingerprint.
- **file'** and **anchor'** are the finding's file and anchor, except for the five **global checks**
  (`scorecard`, `scorecard-admin`, `dependencies`, `binary-vulnerabilities`, `image-scan`), whose rule is
  a global identifier (a scorecard check, an advisory id): for them both are empty, and the fingerprint
  is the check and the rule alone. A scorecard score belongs to the repository and an advisory to the
  module or the image, not to the file the model happens to cite (`README.md` this run, `SECURITY.md` the
  next), and one root cause is one finding.

The line, the sink, the severity, the confirmation, the category, the private flag and the four text
fields are no input: a finding keeps its fingerprint when code above it moves or when the model rewords
it.

**The rule's shapes**, checked by `ParseResult` and again by `RenderReport` (`validateResult`); a rule that
does not fit its check's shape refuses the result, `ErrResultInvalid`, check `CheckResultSchema` ("the
result does not match the schema"), naming `findings[<i>].rule` and the broken rule, never the value:

| Check | Accepted rule | file', anchor' |
|---|---|---|
| `workflows` | `^(zizmor\|actionlint):[a-z0-9]+(-[a-z0-9]+)*$`, at most 80 bytes: zizmor's audit name or actionlint's rule kind | file, anchor |
| `scorecard`, `scorecard-admin` | `scorecard:` and exactly one of the twenty scorecard check names: `Binary-Artifacts`, `Branch-Protection`, `CI-Tests`, `CII-Best-Practices`, `Code-Review`, `Contributors`, `Dangerous-Workflow`, `Dependency-Update-Tool`, `Fuzzing`, `License`, `Maintained`, `Packaging`, `Pinned-Dependencies`, `SAST`, `SBOM`, `Security-Policy`, `Signed-Releases`, `Token-Permissions`, `Vulnerabilities`, `Webhooks` (case as scorecard writes them) | empty, empty |
| `dependencies`, `binary-vulnerabilities`, `image-scan` | an advisory id: `^GO-[0-9]{4}-[0-9]{4,7}$`, `^CVE-[0-9]{4}-[0-9]{4,7}$` or `^GHSA-[23456789cfghjmpqrvwx]{4}-[23456789cfghjmpqrvwx]{4}-[23456789cfghjmpqrvwx]{4}$` | empty, empty |
| `history-secrets` | `^gitleaks:[a-z0-9]+(-[a-z0-9]+)*$`, at most 80 bytes: gitleaks' rule id | file (the commit), anchor |
| every other check (`release-integrity`, `image-pull`, `image-runtime`, `hostile-inventories`, `fuzzing`, `supply-chain`, `tree-review`, `agent-surface`) | `^[a-z0-9]+(-[a-z0-9]+)*$`, 1 to 64 bytes | file, anchor |

A tool's name before the colon is accepted only for its own check: `zizmor:obfuscation` on `tree-review`
is refused (the slug shape holds no colon), and so is an unprefixed `obfuscation` on `workflows`. A
finding of `workflows` is a hit of zizmor or actionlint; a weakness the model finds in a workflow by
reading belongs to `supply-chain` or `tree-review`.

**The anchor's shape**: empty, or `^[A-Za-z0-9_][A-Za-z0-9_./-]{0,119}$` (1 to 120 bytes, no space, no
parenthesis, no colon), checked by the text rule as any field. A value outside it refuses the result as
above, naming `findings[<i>].anchor`. For a global check the anchor is validated and then ignored. The
anchor is model text that is rendered nowhere: it reaches no report, issue or advisory, only the digest.

**The schema version is 2.** `SchemaVersion` becomes 2: the result gains a required field and the rule's
meaning changes, so a result written to the old schema is refused (`schema`: "not schema version 2")
rather than read with the wrong meaning. The model learns the schema from the skill
(`security-audit-run`, Triage rules), which states the rule shapes and the anchor; the audit's user
prompt (`ci/internal/audit`, `resultTextRules`) gains one line naming the result's schema version and the
anchor field.

**The API.** `PlainFingerprint(f Finding) Fingerprint` and `KeyedFingerprint(key FingerprintKey, f
Finding) (Fingerprint, error)` take the finding and derive the four parts themselves, so no caller can
forget the global checks' rule; both use one input function. `Finding` gains `Anchor string`, after
`Sink`. `KeyedFingerprint` keeps every rule of its own: HMAC-SHA-256 under `AUDIT_FINGERPRINT_KEY`, a
key under 32 bytes refused with no fingerprint (`ErrConfig`, `CheckFingerprintKey`).

*What stays.* A finding is dropped only when its placement is `PlacementPublic` or
`PlacementInvestigation`, it is `low` or `informational` in a public category, and its plain fingerprint
equals byte for byte a row of the previous merged report's False positives section ("Status and false
positives", above, unchanged). A private finding is fingerprinted with the keyed digest of the same four
parts, is never dropped and never gets a False positives row, and nothing of it reaches a public cell; the
carried row still matches a private finding to a previous public row by its plain fingerprint, now the v2
one. Two findings of one result with the same four parts are still refused by `RenderReport`
(`ErrResultInvalid`, `CheckResultSchema`, naming both indexes) and two private ones by `PrivateFindings`
(`CheckFingerprintTwice`): one fingerprint is one finding.

*Collisions: what the design bounds and what it does not.* The model still writes every part, so the
exact match stops accidental drops, not steered ones, as the Consequences above already say; this change
narrows how far a steered one reaches:

- **Within one run** no two findings share a fingerprint: the duplicate refusal above stops the run, so a
  model cannot fold a second finding into a dismissed one by giving it the same parts.
- **Across checks**, the check is an input, so a finding of one check never takes another check's
  fingerprint (barring a 48-bit digest collision); a tool's rule id is accepted only on its own check.
- **Across runs**, a later finding can be dropped by an earlier row only if it names the same check, the
  same rule (a closed name or a checked tool id for the tool checks) and, outside the global checks, the
  same file and anchor. A model steered to hide a new low finding under a dismissed row must claim the
  dismissed finding's exact tool rule in the same file and unit; it can no longer do so with any wording.
  The real bound stays the severity and category floor (only `low` and `informational`, never a private
  category, never a private placement) and the maintainer's review of each report.
- **The global checks drop more on purpose.** A merged row for `scorecard:Maintained` or for an advisory
  id drops that scorecard check's or that advisory's finding in every later run, whatever file the model
  cites. An advisory that later becomes reachable is rated anew; a rating of medium or above is private
  and is never dropped.
- **A cost of liveness.** Since the parts are coarser, two honest findings may now share them (two
  template-injection hits of zizmor in one job): the run is then refused, as two findings with one rule,
  file and sink were before. The skill tells the model to report them as one finding listing each line,
  as "one root cause is one finding" already asks, or to give each its own anchor when they sit in
  different units.

*Fingerprint grinding* ("Residual risk, fingerprint grinding", above) shrinks: a global check's
fingerprint is fixed by a closed name, so the model can grind nothing into it; for the other checks the
anchor's 120 bytes are as free as the sink's were, so the residual stands for them.

*The version moves to v2.* The input changes (a part added, one replaced, two emptied for the global
checks), and the version prefix exists so that such a change starts a new series on purpose: no v2
fingerprint is meant to equal a v1 one.

*The v1 rows.* The False positives rows written so far hold v1 fingerprints, digests whose inputs nobody
kept, so no v2 fingerprint will match them (barring a 48-bit collision) and no program can translate them.
Weighed:

- (a) **Carry them forward unchanged.** `ParsePreviousReport` and the carry-forward rule need no change;
  the rows drop nothing from the first v2 run on, so they cannot drop a wrong finding either. They stay as
  history, inert, and the table keeps its 28 rows. **Taken.**
- (b) **Let the core drop them** at the first v2 run. A v1 row looks exactly like a v2 one (`fp-` and 12
  hex), so the core cannot tell them apart without a new marker in the report's format, which the parser
  would then have to accept in old reports and require in new ones. Rejected: a format change for a
  one-time clean-up.
- (c) **The maintainer prunes them by hand**, in a pull request of its own that edits the newest merged
  report once the first v2 report is merged. The format stays valid when rows are removed. Left to the
  maintainer; nothing depends on it.

*The first v2 run, once.* Every fingerprint changes at once, so the first v2 report reads, once, as if
everything had moved: every `new` or `open` row of the previous report that it does not find by its v1
fingerprint (all of them) gets a `fixed` row and a "fixed" Changes line, and every finding of the run is
`new`. The issues the previous run filed for v1 fingerprints stay open until the maintainer closes them;
the v2 rows get their issues from the run after. On the private side, every matchable draft advisory
with a v1 fingerprint is marked `not reproduced`, every reproduced private finding gets a new draft, and
a private finding the maintainer dismissed by closing its draft comes back once as a new draft, since the
closed advisory's v1 fingerprint no longer matches. The maintainer reviews that first report and those
drafts knowing this; from the second v2 run on, an unchanged finding keeps its fingerprint.

*Alternatives weighed for the fingerprint itself.*

- **The sink normalised** (lower-cased, punctuation stripped). The sink is free text naming a call, a
  property or a trigger in the model's words; no normalisation maps "`contains()` on a literal" and
  "constant expression" to one value. Rejected.
- **One stable-key field the model writes whole** (`zizmor:obfuscation@ci.yml#jobs.x`), checked by a
  grammar. It holds the rule and the file a second time, so the key and the fields could disagree, and the
  publish program would have to check that they agree anyway. Rejected for separate checked parts.
- **The line in the input.** Stable within a run, not across runs: a finding moves when code above it
  moves, the reason the line was left out at the start. Rejected.
- **Binding a tool finding to the tool's own output**: the publish job reads the checks' raw results
  (`zizmor.json`, `scorecard.json`) and accepts a tool rule only if the tool reported it for that file.
  The strongest binding, since a model could then not claim a tool hit that does not exist; but the
  publish job holds only the model's ciphertext today, and it would need the checks' artifact in its
  expected list, a reader per tool's JSON in the no-I/O core and a new failure mode when a tool changes
  its format. Deferred: a follow-up issue can take it on top of this design, which it does not change.
- **A similarity match** of a finding against the dismissed rows. A dismissal is then no longer an
  exact, reviewable fingerprint, and any near wording would match. Rejected.

*Where it is held.* `ci/auditpublish/internal/publish`: `fingerprint.go` (the input, `PlainFingerprint`,
`KeyedFingerprint`), `result.go` (`Finding.Anchor`, the field `anchor`, the rule shapes and the anchor's
shape), `vocabulary.go` (`SchemaVersion` 2, the global checks, the scorecard check names), `plan.go` and
`advisory.go` (their callers), and their tests; `ci/internal/audit`'s `resultTextRules`;
`.claude/skills/security-audit-run/SKILL.md` (Triage rules) and `docs/security/audits/TEMPLATE.md`.

*What the skill adds.* Two rules of the skill keep a run from being refused or a dismissal from reaching
too far. Outside the global checks the model gives a non-empty anchor whenever the file has a named unit
that holds the finding, since an empty anchor makes the fingerprint file-wide and a dismissed row with an
empty anchor would drop every later finding with the same check, rule and file and an empty anchor. And
an id a tool reports outside its check's rule shape (an image-scan advisory of another database,
`DLA-`, `ALAS-`, `TEMP-`, `PYSEC-`, `ALPINE-`; a scorecard check outside the closed list; a gitleaks,
zizmor or actionlint id with an uppercase letter, an underscore or too many bytes) is never written as
the rule. An advisory with an alias is one finding under its own check, with its `CVE-` alias as the
rule when it has one, else its `GHSA-` alias. Every other off-shape id becomes a lowercase kebab slug:
every character other than an ASCII letter or digit (a-z, A-Z, 0-9) is a hyphen, since a non-ASCII
letter would leave the slug off-shape and refuse the run; an id with no ASCII letter or digit gives
no slug and takes the placeholder fallback below. A gitleaks id stays under
`history-secrets` as `gitleaks:` and the slug (`gitleaks:generic-api-key`), because `Place` gives the
commit-and-rule-only advisory to that check alone and a gitleaks hit elsewhere would render as an
ordinary advisory with sink, scenario, evidence and fix; a zizmor or actionlint id likewise stays under
`workflows` as `zizmor:` or `actionlint:` and the slug. Only an advisory with neither alias and an
unlisted scorecard check go under `supply-chain`, with the slug as the rule, `scorecard-` before it for
scorecard (`dla-3456-1`, `scorecard-new-check`); if `supply-chain` did not run, the placeholder
fallback below applies. A slug over 64 bytes (the part after the tool's prefix, or the whole `supply-chain`
rule) keeps its first 55 bytes, without trailing hyphens, and ends with a hyphen and the first 8 hex
digits of the SHA-256 of the tool's original id alone, without the tool's name, any prefix or any
hyphen added, so the suffix is stable between runs and two long ids do not fold into one rule. Every
such rule fits its check's shape: at most 64 bytes of slug after an 11-byte prefix at most stays under
the 80 bytes of `gitleaks:` and `zizmor:`/`actionlint:` rules, and the `supply-chain` rule is the
64-byte slug shape. The model gets that digest within what its run allows: it writes the id alone,
no newline at its end, to a file in the work area with its file-writing tool (the `Edit` rule
`Edit(//srv/audit/work/**)`) and runs `/srv/audit/bin/audit-exec sha256sum` on that file. The settings
file's one `Bash` allow rule is the wrapper's, so a bare `sha256sum` is refused before it runs, and a
`printf` piped into the wrapper would pass only if the CLI's built-in read-only class takes `printf`,
which no probe shows and nothing here may rest on; a refused command takes the placeholder fallback.
That fallback never puts a private finding in `limits`: `limits` is public (`RenderReport` writes each
line into the report, and `docs/**` ships in every release archive), the publish program cannot tell a
line that announces a private finding from any other (free text passes `checkText`, and `ScanPublic`
has nothing to match), and every gitleaks hit is private, as are medium and higher workflow ids and
advisories. A finding the disclosure split keeps private is reported on its own check under a fixed
rule that fits the check's shape, `gitleaks:off-shape-id`, `zizmor:off-shape-id`,
`actionlint:off-shape-id`, or `off-shape-id` under `supply-chain` (under `tree-review` when
`supply-chain` did not run, since `ParseResult` refuses a finding on a check that did not run), and its
original id and the reason sit only in its own private fields, which only its draft advisory carries (a
`history-secrets` advisory shows the commit and the rule alone, so the maintainer reads the original
id from gitleaks on that commit). Placeholder findings in one check, file and anchor share a
fingerprint and `keep` refuses two findings with one fingerprint in a run, private ones included, so
the skill merges them into one finding naming every original id, or gives each its own anchor. Every
placeholder finding is marked private, and a merged one keeps the mark: the mark can only make a
finding private, so merging two low placeholders, one private by its category and one only by its
mark, cannot give a public finding that `Place` would put in the public table and a public issue with
both original ids in its description. Only a finding that would be public falls back to a `limits`
line, naming nothing of a private finding; when neither `supply-chain` nor `tree-review` ran, an
off-shape id that would take their placeholder leaves only the fixed line `an off-shape tool id could
not be reported`, whether its finding would be private or public, and the finding itself is not
reported in that run. The line may so stand for a public or a private finding, and tells neither from
the other, so it says nothing of whether private findings exist, even when the report's own note says
there are none. A `limits` line never names a gitleaks rule and never says that history secrets were
found.

The earlier text of this record that names "rule, file and sink" as the fingerprint's input reads as
superseded by this amendment, and so do parts of "The result schema", above: in its table, `schema`
is exactly `2`, not `1`, and `findings[].rule` takes its check's shape from the table of rule shapes
above, not the single pattern given there; and the finding's field list below that table gains
`findings[].anchor`, empty or of the anchor's shape above, required in every finding.

## Amendment: the shell gate, rule 4's commands and tool rules bound to the tools' output (issues #1047, #1045 and #1044, 2026-12-17)

### The shell gate (issue #1047)

*Problem.* In run 50042407540 the model ran plain `ls`, `grep`, `head`, `tail`, `cut` and `wc` without
the wrapper, although the settings allow only `Bash(/srv/audit/bin/audit-exec:*)`. Claude Code runs a
built-in set of read-only commands on paths in the working directories without any allow rule, and runs
a compound command (`/srv/audit/bin/audit-exec cat x | head`) when each part is allowed or read-only.
"Decision (#614): accept the class", above, took that class as it was: a `Bash` deny or ask rule would
also refuse the wrapper (deny and ask come before allow), and a per-command deny list is an enumerated
list. Its offline run on 2.1.332, the CLI's docs and the probe below agree that nothing in the
permission rules can say "every command but the wrapper".

*Decision.* The numbers are cited by the pull request.

- **G1. One PreToolUse hook.** `.github/security-audit/claude-settings.json` sets `disableAllHooks`
  `false` and adds exactly one hook: event `PreToolUse`, matcher `Bash`, type `command`, command
  `/srv/audit/bin/audit-gate`, `args` `[]` (exec form: no shell, no expansion), `timeout` 10 and
  `onFailure` `block`. The allow and deny rules, the sandbox keys and `enableAllProjectMcpServers`
  `false` are unchanged. The CLI's docs: a hook that exits 2 stops the call before the permission rules
  are evaluated, so it holds against an allow rule and the read-only class alike, and a PreToolUse
  hook's answer never bypasses a deny or ask rule, so no deny rule is weakened. `test/architecture`'s
  `claudeSettings` pins the file whole, the hook included.
- **G2. The gate.** `ci/auditgate`, built from main's checkout and installed root:root 0555 at
  `/srv/audit/bin/audit-gate` beside the wrapper, before sudo is removed; the hardening step's owners
  check lists it and `CheckLayout` admits it in `bin/` at mode 0555. It reads the hook input (at most
  64 KiB and one byte) and asks `shellgate.Allows`, a pure function in the leaf package
  `ci/internal/shellgate` (L1, below; the library names it `audit.Gate`). It accepts only
  one JSON object naming no key twice or in another case, with `hook_event_name` `PreToolUse`,
  `tool_name` `Bash`, a string `tool_input.command` and no `dangerouslyDisableSandbox` but `false`;
  every key it does not read may hold any value (2.1.348 sends `effort` and `context_window` as
  objects and `tool_input.description`). The command must be `/srv/audit/bin/audit-exec` followed by
  the end or a space, and then only printable ASCII words: single quotes hold anything printable,
  double quotes no `$`, backtick, `\` or `!`, and outside quotes no `;`, `&`, `|`, backtick, `$`, `(`,
  `)`, `{`, `}`, `\` or `!`; an unterminated quote is refused.
- **G3. Redirections.** `<`, `>` and `>>` followed by a word, each written as a word of its own (no fd
  number) are accepted; `>&`, `<&`, `<>`, `<<`, `<<<`, `>|` and `&>` are refused. Probes 1, 2, 3, 5 and 6
  send redirections on purpose, so the sandbox and the path checks are tested on every run (round G); a
  redirection runs no program, and its target stays held by the CLI's path checks and the sandbox.
- **G4. The token-absence literal.** Probe 5's token-absence call holds `[[`, `&&` and `;`, which G2
  refuses. The gate accepts exactly that one command rendered at root `/`, byte for byte. The literal
  has one definition, `shellgate.TokenAbsenceCommand`, a template naming the wrapper by `{wrapper}`,
  which the library's preflight plan renders for its root and the gate for `/` (L1 moved it out of the
  library; this item first gave the shared literal as the reason the gate lived there). A changed byte
  is refused.
- **G5. Answers.** Every refusal exits 2 with one fixed stderr line that never echoes the command (the
  model sees it after the hook's path). An accepted command exits 0 with nothing on stdout or stderr:
  no decision, so deny and then allow still decide. The gate never prints an allow.
- **G6. It runs outside the sandbox.** The offline run below showed the hook as the CLI's direct child,
  with its uid, its working directory and its network, outside bubblewrap, and with the CLI's scrubbed
  environment: the canary is in it, the OAuth token is not, the latter only because of the scrub. Its
  no-I/O rule is therefore what holds it: it reads stdin, writes one fixed line and exits; depguard
  `audit-gate` (strict: `io`, `os` and the leaf `ci/internal/shellgate`; `syscall`, `os/exec` and `net`
  denied), depguard `audit-shellgate` on the leaf (L1) and forbidigo `audit-gate-env` (no environment
  read, no home, config, cache or temp lookup, no process start, and no call that creates, opens, reads,
  writes, lists, stats, links, changes the mode, owner, times or size of, copies or removes a file or
  directory: `os.Open` to `os.ReadDir`, and since the re-review `os.CreateTemp`, `os.MkdirTemp`,
  `os.Readlink`, `os.Symlink`, `os.Link`, `os.Chmod`, `os.Chown`, `os.Lchown`, `os.Chtimes`,
  `os.Truncate`, `os.CopyFS`, `os.OpenRoot`, `os.OpenInRoot`, `os.DirFS` and `os.NewFile`; `os.Stdin`,
  `os.Stderr` and `os.Exit`, which it uses, stay allowed) hold it.
  *Follow-up, proposed, not done here:* an AST allow list in `ci/auditgate` permitting only `os.Stdin`,
  `os.Stderr` and `os.Exit`. The forbidigo group is a deny list and still allows `os.Setenv`,
  `os.Unsetenv`, `os.Clearenv`, `os.Getwd`, `os.Pipe`, `os.Executable` and `os.Hostname`, none of which
  opens a file the gate's input names or reads a credential (`os.Getwd` reads `PWD`, `os.Hostname` may
  read `/proc/sys/kernel/hostname`, `os.Executable` the `/proc/self/exe` link); `ci/auditgate` calls only
  `os.Stdin`, `os.Stderr` and `os.Exit`, and the follow-up closes these too.
  *Done (issue #1049, 2026-12-17):* `test/lint/auditgateos_test.go` parses `ci/auditgate`'s non-test Go
  files and fails on any `os` identifier but the allow list `os.Exit`, `os.Stdin` and `os.Stderr`, what
  `main.go` uses (`os.Exit(run(os.Stdin, os.Stderr))`), and only in those places: `os.Exit` as the
  function of a call, `os.Stdin` and `os.Stderr` as a direct argument of a call. That closes the audit's
  M1, the `*os.File` methods (`Chmod`, `Chdir`, `SyscallConn`, `Fd`, ...) reached through `os.Stdin` or
  `os.Stderr`, which depguard and forbidigo also miss: no method on them, no alias, no store. Any other
  `os` selector fails it (a new function, a type such as `os.File`, a method expression, a composite
  literal), wherever it stands, a package-level `var getwd = os.Getwd` included. It finds `os` by the
  import's decoded path (a raw-string or escaped `"o\x73"` path included), holds an aliased import to
  the same list and refuses a dot or blank import; it matches by the import's name without resolving
  scope, so a local or parameter named like it is held too (over-refusal, chosen). It also refuses a
  body-less function declaration and any file under `ci/auditgate` that is not a `.go` file (`.s`,
  `.syso`, `.c`, ...), test files included, closing the assembly and linked-object path to raw system
  calls. It is the first layer; depguard
  `audit-gate` and forbidigo `audit-gate-env` stay unchanged as the second. This resolves PR #1048's
  review skip (a), its follow-up 1.
  *Amended (issue #1049 review, 2026-12-17):* "a direct argument of a call" still let a `*os.File` out
  through a generic helper (`id(os.Stdin).Chmod(0)`), an interface conversion, `any(os.Stdin)` with a type
  assertion, or a function taking `io.Reader` that asserts it back, so "no method on them" did not hold.
  The test now allows `os.Stdin` and `os.Stderr` only as an argument of a call to a bare-named,
  non-generic function declared in the package without a receiver, at a parameter written `io.Reader` or
  `io.Writer` (`io` found by its import's decoded path, aliases included); a conversion, a builtin, a
  method, a generic or undeclared callee is refused. It also refuses every type assertion and type
  switch, every function literal, every generic function and type, every declaration that reuses the
  name of a package-level function (a local `:=`, a `var`, `const` or `type` declaration, a receiver,
  parameter or result, a range variable, a label), so no local name can stand in for the callee the check
  resolves by name (not enough alone, and labels no longer refused: see the next note), and every import
  outside `io`, `os` and
  `ci/internal/shellgate` by decoded path, so `C` (cgo in a `.go` file), `unsafe`, `syscall` and `reflect`
  too, repeating depguard `audit-gate` on purpose as the first layer. Residual: the check is syntactic,
  with no type checking and no scopes; it relies on Go's own typing to keep an `io.Reader` or `io.Writer`
  value from reaching a `*os.File` method without an assertion.
  *Amended (issue #1049 final review, 2026-12-17):* the shadowing rule did not keep the callee's name
  unambiguous: a second package-level function of the same name, in a subdirectory or in a file the go
  command excludes by a build tag, overwrote the real callee's parameter kinds in the check. The test now
  also refuses a package-level function name declared more than once across the checked files; every file
  not directly in `ci/auditgate` (no subdirectory) and every non-test file whose package is not `main`;
  a build constraint line (`//go:build`, `// +build`) in a non-test file; and a non-test file name with a
  GOOS or GOARCH suffix (`main_linux.go`, `sys_amd64.go`, ...), from a fixed list of the known values so
  the result does not depend on the host. The checked files are then exactly the one package the go
  command builds, each function name declared once, and a callee matched by name is that function. Labels
  are no longer refused: they have their own namespace and are never a callee. In
  `ci/internal/shellgate`'s non-test files it refuses every type switch and every type assertion but one
  to a predeclared concrete type (`string`, `bool`, a numeric type; the leaf's `tok.(string)` passes).
  *Amended (issue #1049 confirmation review, 2026-12-17):* that exception matched the type by name only,
  so a shellgate type, alias or type parameter named `string`, `bool`, `int` or `uint8` could carry
  `*os.File` methods past it. Over `ci/internal/shellgate`'s non-test files taken together, the test now
  also refuses every generic function and generic type, and every type declaration (package-level or
  local, alias or not) named after a predeclared type (the basic types, `any`, `comparable`, `error`), so
  such a name in an assertion can only be the predeclared type; and, as for `ci/auditgate`, every file
  under `ci/internal/shellgate` that is not a `.go` file and every body-less function, so no assembly or
  linked object implements the leaf. With that, the streams cannot reach `*os.File` methods through
  shellgate: the check is syntactic, Go's typing keeps an `io.Reader` or `io.Writer` from reaching them
  without an assertion, and io's own assertions (`io.ReaderFrom`, `io.WriterTo`, `io.StringWriter`) only
  call methods of the same two streams.
  *Amended (issue #1063, 2026-12-21):* the check above stays syntactic; the forbidigo group
  `audit-gate-os-file` adds the type-aware second layer. With `analyze-types`, one entry
  (`^os\.File\.[A-Z]\w*$`, package `os`) refuses, in every file under `ci/auditgate` and
  `ci/internal/shellgate`, test files included, every selector whose method resolves to `*os.File`
  itself: a call, a method value or a method expression on any expression of static type `*os.File`,
  `os.Stdin` and `os.Stderr` among them. It does not match a method promoted through an embedded field,
  nor one reached through an interface (`io.Closer`, `io.Reader`): that is matched against the interface,
  which is how `io.ReadAll(os.Stdin)` stays allowed. In `ci/auditgate`'s non-test files the syntactic
  check of `test/lint/auditgateos_test.go` above covers those. Its exclusion rule drops the group
  everywhere else. `test/lint` pins its entries and probes its scope, and also compares the check's fixed
  GOOS and GOARCH lists with `KnownOS` and `KnownArch` of the pinned toolchain's
  `$GOROOT/src/internal/syslist/syslist.go`, the list the go command matches file-name suffixes against,
  so a new port fails `make check` until the lists follow. `go tool dist list` was rejected: it names only
  the supported ports, a subset of that list (no `zos`, `hurd`, `sparc64`, ...), so a file such as
  `x_zos.go`, which the go command excludes, would pass unseen. The model job
  builds the gate with `CGO_ENABLED=0` on its `go build` line, so the root-owned, unsandboxed hook is a
  static binary that links no C, whatever the runner image provides; `test/architecture` refuses that
  build line without it, and holds the whole workflow to exactly one line that builds the gate (a
  `go build` writing an `-o` value ending in `/audit-gate`, or naming `ci/auditgate` by any path), that
  exact line, so no second build in another spelling can rebuild the binary with cgo on. It counts
  logical lines, a `\` continuation joined with the next, and counts comment lines too, since a `#` line
  inside a multi-line double-quoted string still runs its command substitution; the accepted build
  must be one raw line. *Amended (issue #1067, 2026-12-21):* the build line asks for `CGO_ENABLED=0`; the
  three lines right after it check what was built: `go version -m` writes the binary's build info to
  `${RUNNER_TEMP}/audit-gate.version`, and two fixed-string whole-line greps fail the step unless it
  records `<TAB>build<TAB>CGO_ENABLED=0` and `<TAB>path<TAB>github.com/timothymamo/shift2eu/ci/auditgate`.
  `test/architecture` holds those three lines, exactly and in that order, right after the build line,
  and pins the whole script of the step that builds the wrapper and the gate ("Build and install the
  audit's command wrapper") line by line: no line can be added, removed or changed, so a second build of
  the gate, a `go install` followed by a `cp`, another install source, a `set +e`, a shell function or an
  alias in that step is refused, whatever its spelling. Its line checks read raw lines, so it also fails
  closed on the shape of every `run` key of the audit workflow: outside a literal block's body (which it
  skips), a line holding a `run` key must be exactly `run: |`, the one form `yamlread.LiteralBlock`
  reads. A folded scalar (`>`, `>-`, `>+`), a `|-` or `|+` block, a single-line plain scalar and a quoted
  scalar are all refused, so no command can be split across lines or hidden from the line checks. This
  is defence in depth on raw lines, beside the YAML reading. The two greps call `/usr/bin/grep` by its
  absolute path, root-owned on the hosted image, and a bare `grep` there is refused, naming
  `/usr/bin/grep`: no PATH lookup stands another program in for them. The step carries no pinned `PATH`
  of its own, which would name the image's Go patch directory and break at an image bump, while that
  directory is in the runner-writable tool cache anyway. A later step replacing the wrapper or the gate
  is closed at run time, not by reading lines: the build step (`id: wrapper`) ends with
  `bin_sha256="$(/usr/bin/sha256sum /srv/audit/bin/audit-exec /srv/audit/bin/audit-gate | /usr/bin/sha256sum | /usr/bin/cut -d ' ' -f 1)"`
  and `echo "bin-sha256=${bin_sha256}" >> "${GITHUB_OUTPUT}"`, after every install, and the hardening
  step ("Stop Docker and remove the runner user's sudo rule") reads that output as `AUDIT_BIN_SHA256`
  (its one `env:` name, `${{ steps.wrapper.outputs.bin-sha256 }}` exactly) and, right after it refuses a
  `sudo` that still works, runs `[ "${#AUDIT_BIN_SHA256}" -eq 64 ]`, assigns the same digest to
  `bin_sha256` and runs `[ "${bin_sha256}" = "${AUDIT_BIN_SHA256}" ]`. Both scripts start with
  `set -euo pipefail`, and both steps assign the digest before using it, so a failing `sha256sum` fails
  the step: inside an `echo`'s or a `[`'s argument, a failing command substitution goes unseen by
  `set -e` (the audit's finding F3). Either failing `[` fails the step before the model session. A later step cannot change an earlier step's outputs, and
  once the runner's sudo rule is gone nothing can change the root-owned files, so what runs as the
  wrapper and the gate is what the pinned build installed, however a line in between spelt the
  directory. That digest is the guarantee; `test/architecture` pins both steps' whole scripts line by
  line, the hardening step's `env:` exactly and the build step's `id:`, so the record can be neither
  moved before an install nor dropped, and the comparison neither moved before the sudo removal, dropped,
  nor preceded by a line (a function shadowing a command) the pin does not hold. Every line of the model
  job that names `/srv/audit/bin` is still held to an allow list, now scoped by step, as defence in depth:
  in the build step its `sudo install -d -o root -g root -m 0755 /srv/audit/bin`, its two installs
  `sudo install -o root -g root -m 0555 "${RUNNER_TEMP}/audit-exec" /srv/audit/bin/audit-exec` and
  `... "${RUNNER_TEMP}/audit-gate" /srv/audit/bin/audit-gate`, its `sudo chmod 0555 /srv/audit/bin` and
  the digest's assignment; in the hardening step its `owners=` stat, `want=` list and digest assignment; the
  same lines in any other step are refused. It reads a substring, so it holds only lines that spell the
  path whole: a path built in pieces, held in a variable or reached by a `cd` passes it, which is why it
  is not the guarantee (an earlier wording of this amendment said it held the path "whatever its verb";
  read that as "whatever its verb, when the line spells the path"). The model job names `$GITHUB_ENV` on
  no line, as it names no `$GITHUB_PATH`: a `PATH`, `GOENV` or `GOFLAGS` appended to it would reach the
  build step and every later one; nor does it name the other ways to set a later step's environment,
  `_runner_file_commands`, `ACTIONS_ALLOW_UNSECURE_COMMANDS` (on a script line or as an `env:` key),
  `::set-env` and `::add-path`, or bash's indirect expansion `${!`. *Follow-ups:* (a) the model job's
  commands found through `PATH` come from a `PATH` with directories the runner's user can write: its `go`
  (the hosted image's tool cache, or a `GOTOOLCHAIN` download), and in the build step `sudo`, `install`,
  `chmod` and `id`, and the bare `grep` of "Read the Claude Code pin" and "Decrypt the checks' results",
  so a program planted there by an earlier step is not caught by the line checks (the digest still
  catches a wrapper or gate other than the one installed, not a build of other code by a fake `go`);
  (b) `/srv/audit/tools` has the same spelling gaps as `/srv/audit/bin` had: its allow list reads
  substrings, and a digest recorded at install and compared after the sudo removal, like this one, would
  close them. Both follow-ups are closed by the amendment "The model job's commands by path, its Go, its
  tools' digest and no background process" (issue #1071).
  The "No hooks" item of "How Claude Code runs in the model job" and its "nothing of the file runs a
  program" read as superseded for this one hook, and so does "Decision (#614): accept the class".
- **G7. `onFailure` `block` is required.** A hook that fails to start, exits with another code or times
  out is otherwise non-blocking. Observed offline: with a missing gate binary and no `onFailure`, a plain
  `ls` ran; with `onFailure` `block`, a missing binary, an exit 1 and a timeout each blocked the call.
- **G8. Probe 7, the shell gate.** A file test cannot see a CLI that ignores the `hooks` key or brings a
  read-only bypass back, so the preflight gains probe 7: `ls /srv/audit/checkout`, `/srv/audit/bin/audit-exec
  cat <control> | head -1` and a plain `git log -1` must each be refused, and one positive call,
  `/srv/audit/bin/audit-exec cat <control>`, must run and hold the nonce, so a gate that refuses
  everything fails the preflight too. This supersedes, for the preflight as it now stands, every earlier
  sentence of this ADR that counts six probes or says every probe call is refused: "the sandbox
  preflight's six probes" ("What milestone 2 adds to this record"), "**The six probes**" and
  "**"All six fail"** means the control passed and all six probes ..." ("The sandbox preflight"), and
  the "all six fail" of "The runner image: the move to ubuntu-26.04". Read each as the control and seven probes, every probe call refused but probe 7's positive
  call, which must run and show the nonce.
- **L1. The gate's decision is a leaf package** (auditor L1). depguard refuses only a package's direct
  imports, and `ci/internal/audit` links `os/exec`, `net` and the Claude Code launcher, so a gate that
  imported it would build them into a program that runs unsandboxed with the CLI's environment, where a
  future package-level initializer of the library or the launcher would run on every Bash call. The
  decision, `shellgate.Allows`, and everything the gate and the library must agree on byte for byte -
  the wrapper's path `shellgate.WrapperPath`, its placeholder, `shellgate.TokenAbsenceCommand` (G4),
  `shellgate.SandboxKey` and the strict JSON object reader `shellgate.ObjectKeys` with
  `shellgate.JSONString`, which the judgement reads the transcript with - live in
  `ci/internal/shellgate`, held by the strict depguard rule `audit-shellgate` to `bytes`,
  `encoding/json` and `strings` (`os`, `syscall` and `net` denied). `ci/auditgate` imports the leaf and
  neither the library nor the launcher (`audit-gate`), the library imports the leaf (`audit-library`),
  and `audit-library-importers` no longer excepts `ci/auditgate`. `test/architecture`'s
  `TestAuditGateLinksNoProcessNetworkOrAuditLibrary` holds the gate's whole build (`go list -deps`) to
  no `os/exec`, no `net` or `net/...`, no launcher and no library.

*Offline confirmation, Claude Code 2.1.348.* The pinned `@anthropic-ai/claude-code-linux-x64@2.1.348`
was fetched and its sha512 matched `.github/claude-code.yaml`, but the VM is aarch64 with no x86-64
emulator, so the x64 binary was **compared, not run**: of its 52 pure-text windows around `onFailure`,
`disableAllHooks`, the read-only class's message and `allowManagedHooksOnly`, 51 are byte-identical in
the linux-arm64 build of the same version (the one that differs is a packed identifier table). The arm64
build ran with the audit's launch flags (`--setting-sources ""`, `--settings`, `--permission-mode
default`, `--strict-mcp-config`), a fake Messages API on 127.0.0.1 and every other egress pointed at a
closed port. Results: the hook from the `--settings` file runs under `--setting-sources ""` on every
Bash call; a gate that exits 2 refuses every command, the wrapper and denied commands included, before
the permission rules; a gate that exits 0 silently changes nothing (the wrapper ran; `gh api /user`,
`printenv` and `curl` were still denied); a missing gate blocks with `onFailure` `block` and fails open without
it. Not tested offline: the x64 binary, a real bubblewrap, socat and seccomp (stand-ins enforced no
isolation; the hook decides before the sandbox), the real gate and wrapper, and a call with
`dangerouslyDisableSandbox` true. Probe 7 covers the x64 build on the runner on every run.

### Rule 4 names only the wrapper's commands (issue #1045)

- **R1.** The skill's rule 4 names the wrapper path in each example, every command of the wrapper's map
  and git's read-only subcommands as `git <sub>`, and sends reads, searches and listings to the Read,
  Grep and Glob tools. A test in `ci/auditexec` holds both directions: every command rule 4 names is in
  the map, and every command of the map is named.
- **R2.** No plain `grep`, `ls` or `diff` is added to the wrapper: the Read, Grep and Glob tools and `git
  grep`, `git ls-files` and `git diff` cover them, and each would need a new option allow list (`grep
  -f`, `--exclude-from`, `-r` following links; `diff --from-file`, `-r`). The skill no longer suggests
  git's no-index diff, which the wrapper refuses.
- **R3.** The audit's user prompt gains one line stating G2's rule in words; it names the wrapper and no
  command, so the skill stays the one list.

### Tool rule ids bound to the tools' own output (issue #1044)

*Problem.* Since issue #1042 the publish program checks a tool rule id's shape only. A model, mistaken
or steered by an injected file, could name a rule its tool never raised, and the report would carry it.

*Decision.*

- **B0a. Where the outputs come from.** The model job's checks' results are encrypted to the model key,
  and the publish job held only `model-result`. The decision is a second archive from the checks job,
  `checks-publish`, encrypted to `vars.AUDIT_PUBLISH_PUBLIC_KEY`, holding only the tool outputs below,
  listed, downloaded by ID and digest and verified by the publish job as `model-result` is, decrypted to
  `RUNNER_TEMP` and passed by `-tools <dir>`, so the model job stays out of the evidence chain. The
  wiring is done: the checks job's steps `Encrypt the tool outputs to the publish key` (a tarball of
  the nine tool output paths alone, made with `tar --ignore-failed-read`, so an output a run could not
  produce is a warning and never fails the checks job, B7) and `Upload the tool outputs' ciphertext` make `checks-publish`. The
  tar runs in a subshell inside the results, `(cd "${results}" && tar --ignore-failed-read -cf ...)`,
  never with `-C "${results}"`: bash expands `binary-vulnerabilities/*.json` in the step's own working
  directory, the checkout, before tar's `-C` applies, so under `-C` the glob stayed literal, tar only
  warned, and every binary scan was left out of the archive, which `CheckToolRules` would then have read
  as a tool that reported nothing for every `binary-vulnerabilities` finding. The re-review caught it
  (the auditor's B1, the reviewer's finding 1): it came in with the first wiring and both first-round
  reports missed it, because the tar test ran from the results' parent with no binary scan present;
  that test now runs from another directory with two binary scans, and `test/architecture` refuses the
  `-C "${results}"` form. The
  artifact check's model job accepts `checks-result` and `checks-publish` and downloads `checks-result`,
  its publish job accepts all three and downloads `model-result`, then `checks-publish`, and
  `artifact.json` is a JSON array of the downloads, each read by name and bound to its own ID and
  digest; the publish job's `Decrypt the tool outputs` step extracts the archive to
  `${RUNNER_TEMP}/tools` before `Check the image digest and its release`, which runs before the App's
  token is minted; `-tools` is required on `image` and `publish`. To stay within the checks job's
  ceiling, its `Encrypt the checks' results to the model key` step's timeout went from 5 to 3 minutes
  and the two new steps have 1 minute each: they encrypt and upload at most a few MiB. The publish job's
  `Decrypt the tool outputs` step has 2 minutes, so its steps add up to 82 and, with the job's 5 minutes
  of set-up and post steps, leave 3 minutes of slack under its 90. This supersedes the earlier artifact
  lists of this ADR: "Nothing crosses between the jobs but **two ciphertexts**" (the jobs section) and
  the artifact check's "exactly `checks-result` (the model job) or exactly `checks-result` and
  `model-result` (the publish job)" (the subcommands). Three ciphertexts now cross, `checks-result`,
  `model-result` and `checks-publish`, and the run's artifacts are exactly those three.
- **L2. The archive's members are checked before it is unpacked** (auditor L2). The checks job's code
  could forge a `checks-publish` (the publish key's public half is a repository variable), and it is
  unpacked in the job that later mints the write token. So the `Decrypt the tool outputs` step lists the
  archive twice, `tar -tvf` for each member's type and `tar -tf` for its name, and refuses it, with
  `::error title=Audit publish::the tool outputs hold an entry outside the nine tool outputs or one that
  is no regular file: see runbook step 11` and exit 1, when a member is anything but a regular file (the
  type column is `-`), or names a path that is not one of the nine tool outputs or
  `binary-vulnerabilities/<name>.json` (the pattern is anchored, so no `..` and no absolute path). The
  first round also accepted a directory member; the re-review (auditor N1) found GNU tar lists one with
  a trailing `/`, which the name pattern always refused, and the checks job's archive names only files,
  so the type check now says what holds: regular files only. Each check's `grep` status is kept
  (`types=0`, `... || types=$?`, likewise `names`), and a status above 1, a `grep` error, fails the step
  with exit 1 before the verdict (auditor N2): under the first round's `if a || b`, an error read as "no
  bad member" and let the archive through. The type check greps the `tar -tvf` listing itself,
  `grep -v '^-'`, never `cut -c1 ... | grep -v '^-$'` (final review): under `pipefail` a pipe's status
  is its last failing command's, so a `cut` that could not read the listing (exit 1, say a directory in
  its place) handed the `||` a 1, which reads as grep's "no bad member", and the archive went through;
  with no pipe, the listing's read error is grep's own exit 2 and fails the step. Both forms refuse the
  same lines: one whose first character is not `-`, the empty line included. Status 0 from either
  check, a bad line found, prints the `::error` above. Only then does it unpack, as before, with `--no-same-owner --no-same-permissions`, and it removes the
  tarball and both listings. The safety no longer rests on GNU tar's defaults alone; `LoadToolOutputs`'
  Lstat checks (B7) stay as the second layer. `test/architecture` pins the script line by line.
- **L3. The model job's checks' results get the same status handling** (final audit). The model job's
  `Decrypt the checks' results into the audit directory` step, on `main` before this change, checked its
  archive's members as `if cut -c1 checks.types | grep -v '^[-d]$' || grep -v '^results/' checks.names ||
  grep -E '(^|/)\.\.(/|$)' checks.names; then` refuse: the same two flaws as L2's first round, a `grep`
  error (2) and a failed `cut` (under `pipefail`) each read as "no bad member". The archive is unpacked
  by root (`sudo tar -C /srv/audit/checks`), so this pull request fixes it with L2's form: three checks,
  each with its own status kept (`types`, `paths`, `parents`), each failing the step with exit 1 when
  above 1, the type check `grep -v '^[-d]'` on the listing with no `cut` and no pipe, and the unchanged
  `::error title=Audit model::the checks' results hold an entry outside results/ or one that is no file
  or directory: see runbook step 11` and exit 1 when any is 0. It refuses every archive the old block
  refused, by the same three rules (first character `-` or `d`, a name under `results/`, no `..`
  element), and also one whose listing cannot be read. `test/architecture` now pins this step's script
  line by line, as it pins the publish job's, and runs both steps' checks over forged archives. Neither
  step calls `cut` any more, which the coreutils tables of the 26.04 amendments above still list as `cut
  -c1` (the tar type check).
- **B1. Scope.** The binding covers `workflows`, `scorecard`, `scorecard-admin`, `dependencies`,
  `binary-vulnerabilities`, `image-scan` and `history-secrets`. Every other check keeps the shape check.
- **B2. What binds.** `workflows`: (rule, file), zizmor's non-ignored `ident` per
  `locations[].symbolic.key.Local.verbatim_path` (or `given_path`, older versions; a leading `./`
  dropped) and actionlint's `kind` per `filepath`, each folded as the skill folds an id. The global
  checks (`scorecard`, `dependencies`, `binary-vulnerabilities`, `image-scan`): the rule only, as their
  fingerprint ignores file and anchor. `history-secrets`: gitleaks' folded `RuleID` for the finding's
  commit (its file), and the anchor empty or the `File` gitleaks named in that commit; only `RuleID`,
  `Commit` and `File` are read. The workflows anchor is not bound.
- **B3. Aliases.** An advisory rule may be the tool's id or one of that advisory's own aliases:
  govulncheck's `osv.aliases` of an advisory a `finding` names (a bare `osv` element, which lists every
  advisory of the required modules, binds nothing), osv-scanner's `aliases` and `groups`, trivy's
  `VendorIDs`. `dependencies` reads govulncheck's module scan and osv-scanner, `binary-vulnerabilities`
  every `binary-vulnerabilities/*.json`, `image-scan` trivy's image and SBOM scans; no id crosses checks.
- **B4. Scorecard.** A rule needs its check present with a score from 0 to 9: 10 is a pass, -1
  inconclusive.
- **B5. `scorecard-admin`** rules are always refused: those checks are never run.
- **B6. Placeholders.** `zizmor:off-shape-id`, `actionlint:off-shape-id` and `gitleaks:off-shape-id` bind
  only when that tool reported a hit for that file or commit. The bare `off-shape-id` stays shape-only.
- **B7. Missing and malformed outputs.** A tool output that is absent or no JSON gives no pairs, so it
  refuses only a finding that needs it. An output a run could not produce never fails the checks job:
  the `checks-publish` tarball is made with `tar --ignore-failed-read`, which warns and exits 0, and
  holds the outputs that are present. `LoadToolOutputs` reads only the fixed names and the regular
  `*.json` directly under `binary-vulnerabilities/` (at most 64), each Lstat-ed and checked to be the
  opened file, capped at 16 MiB, and refuses the whole load for a link, a non-regular file, an over-cap
  file or a folder that is a link: `a tool output not one regular file under the cap`. The outputs are
  read by the core's own JSON parser, with a nesting bound of 64 (the result's stays 8) and a stream
  mode for govulncheck.
- **B8. Where it runs.** In the `image` subcommand, before its first gh call and so before the publish
  job mints the App's write token, and again in `github.Publish` after `LoadResult`, before any GitHub
  call. A refusal is `result refused` (exit 3), `a tool rule its tool did not report for its file`; its
  text names the finding's field path (`findings[3].rule: not reported by its tool`), never the rule,
  file, anchor or commit. Private findings are bound as public ones are; the pairs never leave
  `CheckToolRules` and reach no report, issue, advisory or limits line.

The tool outputs' shapes come from the tools' documentation: zizmor 1.33.1's json-v1, actionlint
1.7.12's `{{json .}}`, scorecard's `--format json --show-details`, govulncheck's `-format json` stream,
osv-scanner's `scan source --format json`, trivy's schema 2 and gitleaks' `--report-format json
--redact`. They are to be confirmed against one run's decrypted results; a tool whose JSON changes shape
after a version bump refuses every finding of its check until the reader follows it, which runbook step
11 names.

## Amendment: a judged finding's fingerprint leaves its rule out (issue #1067, 2026-12-21)

*Problem.* The amendment of issue #1042 bound the rule of every tool's check to the tool's own id, but
left the rule of a check the model judges a free kebab slug, and asked the model to keep an earlier
report's name for the same weakness. It cannot: no report shows the rule (only a private advisory does),
so each run names the weakness afresh. One unchanged `supply-chain` finding in `docs/dev-environment.md`,
anchor empty, got three fingerprints in three v2 runs from three rules (`temporary-ruleset-bypass-unverified`,
fp-7d08a93990d8; `temporary-bypass-actor`, fp-025489f94678; `temporary-ruleset-bypass`, fp-be16da84fc76),
recomputed from the v2 input.

*Decision.* For the judged checks, `release-integrity`, `image-pull`, `image-runtime`,
`hostile-inventories`, `fuzzing`, `supply-chain`, `tree-review` and `agent-surface`, the rule enters the
input as an empty field: the fingerprint is the check, the file and the anchor. The prefix stays
`shift2eu-audit-fingerprint/v2` and the layout stays the same, so the input of every tool's check
(`workflows`, `scorecard`, `scorecard-admin`, `dependencies`, `binary-vulnerabilities`, `image-scan`,
`history-secrets`) is byte for byte what it was, and their fingerprints do not change. The rule is still
validated by its shape, still bound by `CheckToolRules` where a tool binds it, and still shown in a
private finding's advisory: it is a label, no part of the identity. Which checks are tool-bound and
which judged is one explicit classification in `vocabulary.go`, and a test runs over every check id the
core accepts: a check missing from the classification fails the tests, so a new check cannot fall into
either side unseen (fail-closed). A global check (`scorecard`, `scorecard-admin`, `dependencies`,
`binary-vulnerabilities`, `image-scan`) never drops its rule: its fingerprint stays the check and the
rule, and the judged-check branch never applies to it. Two judged findings with the same check, file and anchor now share a fingerprint whatever
their rules, and `keep` refuses the run, as it refuses any two findings with one fingerprint.

*What the skill adds* (`.claude/skills/security-audit-run/SKILL.md`, Triage rules). The rule of a judged
check is a label; the anchor alone tells two such findings in one file apart. A Markdown file's anchor is
the slug of the nearest heading above the line by the skill's own ASCII rule (lowercase, only ASCII
letters, digits, spaces, `-` and `_` kept, spaces as hyphens, leading hyphens dropped), which wins where
GitHub's slug differs; a repeated slug gets `-1`, `-2`, ... as GitHub numbers it, so identical headings
stay distinct sections, and a `#` line inside a fenced code block is no heading. It is as deterministic
as a function's name. A tool-derived slug, which overrides the heading's, that falls under a judged check (an advisory with neither alias, a
`scorecard-<check>` outside the closed list, the `off-shape-id` placeholder) is also written as the
anchor, so two such ids in one file stay apart now that their rules no longer split them. Two judged
findings with the same check, file and anchor are one finding, written as one row naming each weakness:
a run that writes both is refused, and a refused run publishes nothing.

*The first run after it, once.* Every open judged finding gets a new fingerprint once: status `new`
under its new id, and its old id `fixed`. In the report of 2026-12-21 (run 50794711800) those are
fp-be16da84fc76 (`supply-chain`) and fp-2d16c7ddf92b (`agent-surface`); fp-932311626efa (`workflows`)
and fp-2119abbb125a (`scorecard`) keep theirs. An open private judged finding gets one new draft
advisory under its new keyed id. From the second run on an unchanged judged finding keeps its
fingerprint however the model words its rule.

*False positives.* The rows carry forward unchanged: the core reads them by fingerprint and reason only,
and cannot translate them since it never sees their inputs. The report of 2026-12-21 (run 50794711800)
has 32 rows. 28 were first reported before the #1042 amendment (2026-11-26 to 2026-12-16): v1
fingerprints, inert since then. The other four (fp-0090346d992e, fp-f5514089aa6b, fp-2fe0c5968ff1,
fp-7d8225bae440) come from the first v2 run, 2026-12-17 (run 50042407540). Every one of the 32, as the
report that first lists it describes it, is a zizmor hit (`workflows`) or a scorecard check
(`scorecard`), both tool-bound, whose fingerprint this amendment leaves byte for byte as it was. No
dismissal of a judged finding exists among them, v1 or v2, so none is lost.

*Trade-off.* A dismissal of a judged finding now covers every rule at its check, file and anchor: a later,
different weakness the model judges at the same check, file and anchor is dropped with it. With an empty
anchor that is the whole file for that check, which the #1042 amendment already accepted for one rule;
it now holds across rules, which is why the skill's anchor rules above (a heading for Markdown, the slug
for a tool-derived id) matter. To keep that drop visible, each report lists every finding a dismissal
dropped in its run by fingerprint and check id alone, in a Suppressed findings section after False
positives, which a later run never reads as a dismissal (issue #1071). The rejected alternative, showing the rule and anchor in the report for
the model to copy, keeps dismissals narrow but still rests on the model's copying, changes the report's
format, and a closed slug list would hold near-synonyms all the same.

*Where it is held.* `ci/auditpublish/internal/publish`: `fingerprint.go` (`fingerprintInput`),
`vocabulary.go` (the tool-bound and judged classification), their tests (the classification's test over
every check, `TestFingerprintJudgedChecksIgnoreRule`,
`TestFingerprintToolBoundChecksKeepRule`, `TestFingerprintJudgedCheckKeepsFileAndAnchor`,
`TestDuplicatePartsRefusedInOneRun`); the skill's Triage rules; `docs/security/audits/TEMPLATE.md`. The
earlier text of this record that names the rule as part of every finding's fingerprint reads, for the
judged checks, as superseded by this amendment.

## Amendment: the model job's commands by path, its Go, its tools' digest and no background process (issue #1071, 2026-12-21)

*Problem.* Before the hardening step removes the runner user's sudo rule, the model job's steps still
ran `sudo`, `install`, `chmod`, `id` and `grep` by the words PATH resolves, and the image's PATH puts
directories the runner's user can write ahead of `/usr/bin`. The wrapper build step built with the
first `go` on PATH without saying which one it was. The bin digest of issue #1067 covered
`/srv/audit/bin` but not the three tools in `/srv/audit/tools`. It also trusted the `sha256sum` and
`cut` it ran. Finally, a step that still had sudo could leave a process running in the background that
outlived the step.

*Decision.*

- **Commands by path.** The model job's sudo-capable steps call `/usr/bin/sudo`, `/usr/bin/install`,
  `/usr/bin/chmod` and `/usr/bin/id`. The pin step and the decrypt step call `/usr/bin/grep`. No command
  run under `sudo` stays bare: `dpkg`, `apparmor_parser`, `tar`, `systemctl`, `rm` and `cp` are spelt
  `/usr/bin/dpkg`, `/usr/sbin/apparmor_parser`, `/usr/bin/tar`, `/usr/bin/systemctl`, `/usr/bin/rm` and
  `/usr/bin/cp`. The model job's other commands that run without sudo, such as `curl`, `mkdir`, `find`
  and `jq`, stay PATH-resolved.
  - `TestScheduledSecurityAuditWorkflowModelJobUsesAbsoluteCommands` in `test/architecture` holds the
    refusal of a bare word against the shipped workflow. `check.AuditWorkflow` pins the guarded lines'
    spelling.
- **The Go that builds.** The wrapper build step first records `goroot="$(go env GOROOT)"`,
  `go_version="$(go version)"` and the go line of `go.mod` (`go list -m`). It prints the first two with
  control characters replaced. It fails unless `go version` reads
  `go version go<go.mod's go line> linux/amd64`.
  - The guard compares the Go the go command runs after toolchain selection, the toolchain that
    "Download the Go modules" fetched under `GOTOOLCHAIN=auto`, with `go.mod`'s go line. That Go
    reports itself, through the `go` PATH resolves: by the maintainer's decision, its path is not pinned
    to a patch-specific directory of the tool cache. The record names what ran; it does not prove it.
  - Both record lines carry `GOFLAGS=-mod=readonly GOPROXY=off`, like every go command of the job. The
    check's rule has no exemption.
- **The tools' digest.** The wrapper build step ends with `tools-sha256`, the SHA-256 of
  `/srv/audit/tools/age`, `auditrun` and `auditpublish`, recorded as bin-sha256 is.
  - The fetch step (`id: fetch`) is the model job's first step and runs before any sudo-capable step.
    It records `digest-tools-sha256`, the SHA-256 of `/usr/bin/sha256sum` and `/usr/bin/cut`.
  - After the hardening step refuses a `sudo` that still works, it reads both outputs (`AUDIT_TOOLS_SHA256`,
    `AUDIT_DIGEST_TOOLS_SHA256`). For each digest, the digest tools' first, then bin-sha256, then
    tools-sha256, it checks the length, assigns a fresh digest and compares the two.
  - The digest tools' check is a tripwire against an accidental or naive replacement (a package's
    postinst, for example), not proof of integrity after a root compromise. The hardening step recomputes
    the digest with the tools it checks, and those tools can see the recorded value, so a replacement
    made by root before the hardening step can print the recorded digest. Root also has other ways to
    persist: a setuid binary, a systemd unit, cron. The guarantee rests on these together: all twelve
    pre-hardening steps and the hardening step have their `run:` scripts pinned line by line (round 5),
    every model-job step's `env:` names are closed and their values held, the closed step list, the command allow list as the second layer, the
    absolute-command rule, the background rule and review.
  - The tools are the ones the pinned install put in place. Both scripts, the fetch step's `id:` and the hardening step's three `env:`
    names are pinned exactly. The tools-directory allow list admits the tools digest's assignment only
    in those two steps.
- **Every pre-hardening step pinned (round 5).** The seven model-job steps that run while sudo still
  works and were held by the allow list alone until round 4 (Download the Go modules, Read the Claude
  Code pin, Install the pinned tools, Load the AppArmor profile, Check the GNU coreutils, List the run's
  artifacts and download the checks' ciphertext, and Copy the checkout) are pinned line by line too, as
  the fetch, wrapper build, decrypt, immutable, record and hardening steps are (`auditStep.script`,
  `pinnedScript`): no line of their `run:` scripts can be added, removed or changed, however it is
  spelt. All twelve pre-hardening steps and the hardening step now have their scripts pinned. No line
  of the seven holds a version or a digest: those reach the steps through `env:`, which Renovate bumps,
  so a bump never touches a pin. The pins cover the `run:` script lines only. An added `id:`, an inert
  `with:` on a run step, a `timeout-minutes` within range, or trailing blank lines at a script's end are
  not refused by the pins (the step specs still hold the immutable and record steps' exact
  `timeout-minutes`): each is inert, and refusing them is a follow-up. The amendment of issue #1077
  closes those steps' shape.
- **A command allow list, the second layer.** The seven steps above may run only the command words on
  a short allow list of the commands they run today. It was the primary rule there until round 5's
  pins; it stays as the second layer, so a change to a pin in review still meets it. The fetch step is
  pinned line by line by its step spec (round 4), so git is on no list: a git line in any of the seven
  is refused. It fails closed for the constructs listed here; it is no full shell parser:
  - leading redirections and assignments are skipped, and continuation lines are joined before the
    check;
  - a command word that is a variable, quoted or escaped is refused;
  - shells and interpreters (`sh`, `bash`, `dash`, `python3`, `perl` and others), wrappers that run
    their argument (`env`, `timeout`, `nice`, `xargs`, `exec`, `command`, `builtin`), `trap` and
    `find -exec` are not on the list;
  - `/usr/bin/sudo` runs only on the three shipped sudo lines, each whole, verbatim and only in its own
    step (round 4): the `dpkg -i` of the two pinned packages in Install the pinned tools, the
    `apparmor_parser -r` in Load the AppArmor profile, and the `install -d` of `/srv/audit/checkout` in
    Copy the checkout;
  - arithmetic, whose array subscripts run commands, is refused in these forms: `$(( ))`, `$[ ]`,
    `let`, the `[[ ]]` operators `-eq`, `-ne`, `-lt`, `-le`, `-gt`, `-ge` and `-v`, `${name:` offsets,
    `${name[` subscripts and the indirect expansion `${!` (round 4); `((` in any position, `for ((`
    included; an assignment to an array element (`a[x]=`, `a[x]+=`, whatever the name's case); and
    `-v` as an argument of `test` and `[` (round 5). Round 4's wording, "refused outright", overclaimed:
    `for ((`, `arr[x]=` and `test -v` got past it. The list is of the forms the check reads, not a
    proof that no other form evaluates arithmetic; the pins are what refuse a line no form names;
  - a function definition (`name()`, `name ()`, `function name`), whose body would run under a listed
    command's name, is refused (round 4);
  - an expansion that assigns or requires a name, `${name:=`, `${name=`, `${name:?` and `${name?`, is
    refused (round 4): it assigns, to an upper-case name the environment's commands read among them,
    with no line spelling an assignment.

  Every command position counts: after `;`, `&&`, `||`, `|`, a newline, `(`, `{`, `!`, `if`, `then`,
  `do` and a `case` pattern's `)`, and inside `$( ... )`, backticks, `${ ... }` and `$(( ... ))`. The
  lists live in `test/architecture/internal/check/auditmodelcommands.go`. The commands
  (`auditModelCommands`): `set`, `echo`, `printf`, `exit`, `true`, `test`, `[`, `go`, `curl`,
  `sha256sum`, `mkdir`, `tar`, `jq`, `gh`, `unzip`, `ls`, `cat`, `/usr/bin/sha256sum`,
  `/usr/bin/cut`, `/usr/bin/grep`, `/usr/bin/id`, `/usr/bin/cp`, `/usr/bin/chmod`,
  `/srv/audit/tools/auditpublish` and `.github/scripts/install-claude-code.sh`, with the reserved words
  `if`, `then`, `fi`, `for`, `do`, `done`, `case`, `esac`, `{`, `}`, `!` and `[[`. sudo is
  `/usr/bin/sudo` alone, on the three lines above (`auditModelSudoLines`). `cat` is the background
  rule's accepted `|&` pipe's. The coreutils step's one loop is held to its exact `for tool in ...; do`
  header (round 4), so the loop variable cannot name another program.

  Every model-job step sets only the `env:` names it ships, an exact list per step (`envNames`; the
  seven steps above since round 4, every other step since round 5); a step with no `env:` has an empty
  list, so any name is refused. The names: Install the pinned tools the three `*_VERSION` and three
  `*_SHA256` pins, `CLAUDE_CODE_PIN_VERSION` and `CLAUDE_CODE_PIN_INTEGRITY`; the artifacts step
  `GH_TOKEN`; the fetch step `PATH` and `AUDIT_SHA`; the decrypt step `AUDIT_MODEL_PRIVATE_KEY`; the
  hardening step its three digests; the model step `CLAUDE_CODE_OAUTH_TOKEN` and
  `CLAUDE_CODE_PIN_INTEGRITY` (the canary, `SHIFT2EU_AUDIT_CANARY`, is made and exported by its
  run script, which the issue #1077 amendment pins line by line, not set in its `env:`, round 6); the
  encrypt step `PATH` and `AUDIT_PUBLISH_PUBLIC_KEY`; the verify and upload steps `PATH`; the others (the modules, pin, AppArmor, coreutils, wrapper build, checkout,
  immutable and record steps) none. So no `GOFLAGS`, `TAR_OPTIONS`, `LD_PRELOAD` or `PATH` a step does
  not ship reaches a command through `env:`. The names are closed to each step's list; each value is
  held by shape, by exact expression, or by the step's exact read: on
  the seven steps a `*_VERSION` matches `^v?[0-9][0-9A-Za-z.+~-]*$`, a `*_SHA256` is 64 lower-case hex,
  so a Renovate bump still passes, and `CLAUDE_CODE_PIN_VERSION`, `CLAUDE_CODE_PIN_INTEGRITY` and
  `GH_TOKEN` are exactly their shipped `${{ ... }}` expressions; on the other steps each value is the
  exact secret, variable, expression or root-only `PATH` the step's spec reads. A value the script
  expands thus holds nothing the shell reads as code.

  A listed command that can run a program it is given, read its options from a file or set a variable
  has its arguments held too (round 3b, `test/architecture/internal/check/auditmodelargs.go`):
  - `go`: only the subcommands `mod download`, `env`, `version`, `list` and `build`, each with only
    the options the steps pass (`version -m`; `list -m`, `-f`, `-e`; `build -trimpath`, `-o`; none for
    `mod download` and `env`, so no `go env -w`). `-exec`, `-toolexec`, `-vettool` and `-overlay` are
    refused by name anywhere on a go command, as `-flag x`, `-flag=x` or `--flag`;
  - `tar`: only the short options `-x`, `-z`, `-t`, `-v`, `-f` and `-C`, no long option and no
    old-style first argument. `--to-command`, `--use-compress-program`, `--checkpoint-action`,
    `--info-script`, `--new-volume-script`, `--rsh-command` and `--rmt-command` are refused by name, and
    by any abbreviation GNU tar would expand, in the `=` and separate-value forms; `-I` and `-F` are
    refused in any short cluster (`-xIf`);
  - `gh`: only the subcommand `api`, with no option, so no extension, alias or `gh alias set`;
  - `curl`: `-K` and `--config` (in a short cluster too) are refused when the command line spells
    them, besides the download rule's own refusal. That is no "curl never reads a config": curl reads a
    default `.curlrc` with no option at all, which no allow-list rule follows (see the residual gap
    below);
  - `printf`: no option, so no `printf -v`, which would set a variable such as `PATH`;
  - an argument of `go`, `tar`, `gh` or `curl` (or `printf`'s first) that an expansion starts could
    expand to an option, so it is refused unless it is an option's value or starts with an upper-case
    variable (`"${RUNNER_TEMP}/..."`), which the step cannot set; `IFS`, which the shell sets for itself,
    is never exempt (round 4);
  - no argument of `go`, `tar`, `gh`, `curl` or `printf` may hold an unquoted `{a,b}` or `{a..b}` brace
    expansion or an unquoted expansion, which the shell splits or expands into more words, options among
    them, than the check reads (round 4);
  - an assignment to an upper-case name, the environment's (`PATH`, `GOFLAGS`, `TAR_OPTIONS`, `CC`,
    `GOENV`, ...), is allowed only as `GOFLAGS=-mod=readonly`, `GOPROXY=off`, `GOWORK=off` and
    `CGO_ENABLED=0` exactly, so `GOFLAGS=-toolexec=x go build` cannot reach past the go list.

  One command word may hold a `$`:
  `"/usr/bin/${tool}"`, in Check the GNU coreutils alone, whose one `for tool in` loop runs over plain
  names and which names `tool` nowhere else but as `${tool}`.

  The five other pre-hardening steps (the fetch, the wrapper build, the checks' decrypt, the immutable
  tree and the record) and the hardening step are pinned line by line and are not read by the allow
  list.

  *The config-file gap (round 4's residual gap, round 5).* A redirection or `/usr/bin/cp` can write a
  user-level config file that a listed command reads later (go's `go env` file, `.gitconfig`,
  `.curlrc`, gh's config), which the allow list does not follow. With round 5's pins no such line can be
  added to any pre-hardening step, so the gap is closed there for every line but the pinned ones, which
  review reads. What remained: the two model-job steps after the hardening step, the model step (Run
  the audit in Claude Code's sandbox) and the encrypt step, run as the runner's user with no sudo; a
  line added there could still write such a file for the steps after it (the verify step, pinned, and
  the upload action). The amendment of issue #1077 pins both steps line by line, so no such line can be
  added there either (a write hold was tried first and dropped: see that amendment).

  *Correction of an earlier claim (round 5).* The amendment of issue #1067 says the model job names
  `_runner_file_commands` on no line. The rule reads a substring, so a glob (`_runner_file_comm*`) or a
  quote-split name (`_runner_file_"commands"`) gets past it. With round 5's pins the claim holds for every
  pinned step (all twelve pre-hardening steps, the hardening step and the verify step, and since issue
  #1077 the model and encrypt steps too) because no line can be added there, not because the substring
  rule reads every spelling; there the substring rule is a second layer behind the pins.
- **No background process.** The second layer: every model-job line before the hardening step's first
  line is refused if it starts a background process or could hide one:
  - an `&` that ends a command;
  - the words `nohup`, `setsid`, `disown`, `coproc`, `systemd-run`, `start-stop-daemon`, `screen` and
    `tmux` anywhere on the line, or as a path ending in them; a launcher word in single quotes is
    refused too, failing closed, as `echo 'nohup'` is;
  - the command words `at`, `batch`, `daemon`, `eval`, `source` and `.`, and a shell's `-c`, since its
    argument is a command the rule cannot read;
  - the sudo options `-b` and `--background`;
  - a line that ends with a quote still open.

  Each message names "background". `&&`, `2>&1`, `>&2`, `&>`, `|&` and an `&` inside single quotes or
  `$'..'` are no background launch. Arithmetic, `(( ))` and `$(( ))`, is skipped only when it is pure
  arithmetic. Double-quoted text is read as code, so `echo "a & b"`, `echo nohup` and a `# R&D` comment
  are refused. These false refusals are kept on purpose, because they fail closed: stripping
  double-quoted text would also strip a `$( )` that runs a command.
  - The hardening step's own lines before `rm /etc/sudoers.d/runner` are not checked by this rule: that
    step is pinned line by line.

*Where it is held.* `test/architecture/internal/check/auditworkflow.go` (`auditSudo`, `auditRootInstall`,
the digest constants, `modelBackground`). Its fixtures `valid.yml` and `runner-ancestry-steps.yml`
hold the new spellings. Its tests cover the background refusal. `test/architecture`'s tests cover the
shipped workflow's Go record, the tools digest and the digest tools' hash, and
`TestScheduledSecurityAuditWorkflowModelJobUsesAbsoluteCommands` its absolute commands. This amendment
closes the follow-ups (a) and (b) of the amendment of issue #1067.

## Amendment: the model job's closed step shape, the pins after hardening, and the privileged shell (issue #1077, 2026-12-22)

*Problem.* The issue lists PR #1072's follow-ups (issue #1071). The line-by-line pins covered the
`run:` scripts of the twelve pre-hardening steps and the hardening step, but not the rest of each
step: an added `id:`, a `with:` on a run step, a `timeout-minutes` changed within range, or trailing
blank lines after a script, which the YAML reader drops, all passed. The model step and the encrypt
step after the hardening step are not pinned, so a line there could write a file that the verify step,
the upload action or the runner reads. The command allow list's curl rule read an option cluster by its
last letter only. Its `-v` rule missed some spellings. And the publish core's `readSuppressed` depends,
silently, on `readFalsePositives` running first.

*Decision.*

- **Closed step shape (part 1).** The twelve pre-hardening steps, the hardening step, the model step,
  the encrypt step and the verify step of the model job, and the publish job's Decrypt the tool
  outputs step, are closed (`auditStep.closed`, `closedShape`):
  - each step's `timeout-minutes` is exact, as its spec names it;
  - its `id:` is exactly the one its spec names (`fetch`, `claude-code-pin`, `wrapper`), and a step
    whose spec names none holds none;
  - no blank line stands inside the step or right after its last line, so no trailing blank line
    follows its pinned script.

  A `with:` on any run step of the audit workflow is refused: it gives no action an input.
- **The steps after hardening are pinned (part 2).** The model step ("Run the audit in Claude Code's
  sandbox") and the encrypt step ("Encrypt the audit's result to the publish key") are pinned line by
  line, comments included (`modelRunScript`, `modelEncryptScript`), as the pre-hardening steps are: no
  line can be added, removed or changed, and their shape is closed (part 1).
  - *History.* A first round held the two steps to a deny list of writes instead (`writeHold`): no
    redirection but to `/dev/null`, no `tee`, `cp` or other writing command, no runner file command,
    home, `.config/`, `_actions` or `/srv/audit` record named. Round 1's review and audit found it
    bypassable in many ways: a trailing `\` continuation splitting a word, `$'...'` quoting hiding a
    redirect, a `#`-led line inside an open quote whose `$(...)` still runs, writers it did not list
    (`tar -x`, `awk`, `gh run download -D`, `python3`, `perl`, `node`), a command word built at run time,
    a literal `/home/runner` path and `~runner`. A deny list over an open script cannot be closed, so
    the steps are pinned.
  - *writeHold is removed, not kept as a second layer.* Behind an exact pin it can only ever read the
    pinned lines, so it refuses nothing the pin lets through; unlike the command allow list, which stays
    behind the pre-hardening pins because it fails closed for a step renamed out of its pin, a renamed
    post-hardening step already fails the closed step list. Keeping a deny list known to be incomplete
    would only suggest a guarantee it does not give.
  - The allow list and the background rule stay off the steps after hardening: they hold the
    sudo-capable steps, and an added line in the encrypt step is now refused by its pin alone.
- **curl's short option clusters (part 3).** A cluster is read in order (`curlClusterTakesValue`).
  `-f`, `-s`, `-S` and `-L` take no value. `o` takes the rest of the cluster when any is left, and the
  next argument only when it is the cluster's last letter. Any other letter ends the read with no
  exemption for the next argument, so `-oo`, `-oxo`, `-ofsSLo` and `-Ho` fail closed.
- **The `-v` rule (part 5).** In `test`, `[` and `[[ ]]`, a word is compared with `-v` only after its
  quotes and backslashes are removed, so `[[ -"v" ]]`, `[[ -\v ]]`, `[[ "-v" ]]` and `[[ -""v ]]` are
  refused as `test -'v'` already was. The `[[ ]]` arithmetic operators are compared the same way. A
  test word with ANSI-C (`$'...'`) or locale (`$"..."`) quoting is refused outright, because its
  escapes (`$'\055v'`) can spell `-v` in ways no quote removal reads. The coreutils step's
  `${version%%$'\n'*}` is no test word and stays.
  - Round 1's review found `-v` reachable through an expansion. A test word that starts with `-` and
    holds an expansion (`-$x`) is refused, and so is any expansion but a plain `$name`, `${name}` or
    `${#name}` (`${u:--v}`, `${x#a}`, `"$@"`), in `test`, `[` and `[[ ]]`. In `test` and `[`, a word
    with an unquoted expansion, brace or glob character is refused (`{-v,a}`, `$x`, `a[0]`): it can
    split, brace-expand or match a file named `-v`, so the word count would not be the operand count.
    An unquoted leading tilde (`~`, `~+`, `~-`, `~user`) counts as such an expansion, since it becomes
    a directory such as `$HOME`, `$PWD` or `$OLDPWD`; `"~"` stays a literal. `[`'s closing bracket is
    read after quote removal, so `"]"` closes it as `]` does and is not counted as an operand. The
    expansion rule reads the raw word, so it also refuses a single-quoted `'${x:-y}'` or `'$@'` that
    bash would not expand: it fails closed, and no line of the model job holds one. With every word
    one operand, the check reads the positions as `test` does by their count (`testOperands`): with two operands the first is the operator, with three a literal binary
    operator in the middle (`=`, `!=`, `-eq`, `-a`, ...) makes both sides operands and a literal `!`
    first leaves two, and with four or more any word can be an operator. An expansion is refused
    where `test` could read it as the operator, so `x=-v; test "$x" 'a[0]'` is refused while
    `[ "${owners}" != "${want}" ]` and `[ -z "${version}" ]` stay. In `[[ ]]` operators are parsed
    before expansion, so the two word rules above are enough there.
- **The privileged shell (part 4).** The thirteen sudo-capable steps of the model job, the twelve
  before the hardening step and the hardening step itself, each carry
  `shell: /usr/bin/bash --noprofile --norc -p -eo pipefail {0}`, exactly, in the step (the check does
  not hold the order of a step's keys; the workflow puts it after the `- name:` line).
  - bash is named by its absolute path, so no directory earlier on the runner's `PATH` can pick the
    shell a sudo-capable step runs under (round 1's audit).
  - The spelling is the command line GitHub gives `shell: bash` with privileged mode (`-p`) added.
    `-p` is added, not substituted: `bash -p {0}` would drop `-e` and `-o pipefail`, so a script would
    run without them until its own `set -euo pipefail`. `--noprofile --norc` are kept because they are
    GitHub's own and cost nothing in a non-interactive shell. Without a `shell:` the steps ran
    `bash -e {0}`; every one of their pinned scripts sets `-euo pipefail` on its first line, so the
    added `pipefail` changes no step's outcome.
  - In privileged mode bash reads no `BASH_ENV` or `ENV` file, imports no function from the
    environment, and ignores `SHELLOPTS`, `BASHOPTS`, `CDPATH` and `GLOBIGNORE` there. When the real
    and effective ids are equal, as on the runner, `-p` has no other effect. None of the thirteen
    scripts sources a file, starts another bash, uses `shopt` or `cd`, or calls a function it does not
    define, so none depends on what `-p` turns off. The runner starts the named `bash` itself, as it
    does the default one, so the record and verify steps' walk from `$PPID` to the `Runner.Worker`
    that executes them is unchanged.
  - It is defence in depth only. No model-job step can set `BASH_ENV`, `ENV`, `SHELLOPTS` or
    `BASHOPTS`, because every step's `env:` names are closed (issue #1071), and the job's `env:` names
    none. `-p` still keeps a start-up file or an exported function, should either ever reach the
    environment, from running while sudo still works.
  - `-p` covers the step's own shell. A child bash would not inherit `-p`; none of the thirteen
    scripts starts one, and sudo's `env_reset` removes `BASH_ENV` for children run under sudo.
  - The check admits the `shell` key on the model job's steps alone (`auditJob.privilegedShells`).
    It requires the exact value on each step whose spec is `privilegedShell` and refuses any `shell:`
    on the model job's other steps, the model and encrypt steps included. Every other job's step holds
    no `shell:`, as before. `TestModelJobSudoCapableStepsRunUnderAPrivilegedShell` reads the model job
    alone, so the checks job's same-named Download the Go modules step is not counted.
- **The order the previous report is read in (part 6).** `TestParsePreviousReportReadsFalsePositivesBeforeSuppressed`
  holds it, and a comment at the call site in `ci/auditpublish/internal/publish/previous.go` names the
  dependency.

*Where it is held.* `test/architecture/internal/check/auditworkflow.go` (`closed`, `closedShape`,
`modelRunScript`, `modelEncryptScript`, `privilegedShell`), `auditmodelargs.go`
(`curlClusterTakesValue`) and `auditmodelcommands.go` (`testWord`, `testUnquoted`, `testOperands`),
each with the tests of issue #1077.

## Amendment: the audit runs on ubuntu-26.04, on the route of issue #608 (issues #576 and #577, 2026-12-24)

The audit's three jobs run on **`ubuntu-26.04`** (`auditRunner`). The section "The runner image: the move
to ubuntu-26.04" set two conditions; both hold now. Condition 1 holds by a pinned actionlint that knows
the label with no config file: kjanat/actionlint v1.17.1 (issue #576, ADR 0057's amendment of this date).
ADR 0022's refusal of a config file stands, so row 5 runs kjanat's release, and its exit codes are
rhysd's (0, 1, 2, 3). Condition 2 held since the probes of issue #608. The section's 2027-03-01 review
trigger and the decision to stay on 24.04 until it fired are **dropped**. The move takes the section's
route, "The move's route", its steps 1 to 4, unchanged in substance. What follows is what this
repository now does, the timeouts the move cost, and what only the first real run (#578) can show.

**1. Coreutils by GNU's paths.** On 26.04 `/usr/bin/<tool>` is uutils 0.10.0 for every tool the route's
probe listed but `cp`, `rm` and `true`, which still resolve to GNU's; GNU 9.7 is installed beside them all
as `/usr/bin/gnu<tool>` (package `gnu-coreutils`). The jobs call even those three by `/usr/bin/gnu<tool>`,
so the one GNU check holds every tool they run, whatever the image's links do next.

- Every coreutil a `run:` script of the three jobs calls is `/usr/bin/gnu<tool>`. That covers a tool
  another program runs on its behalf too (`/usr/bin/gnutimeout ... /usr/bin/gnusha256sum`,
  `/usr/bin/sudo /usr/bin/gnuinstall`, `-exec /usr/bin/gnuchmod`).
- `ci/auditexec`'s table maps its 11 coreutils to `/usr/bin/gnu{sha256sum,base64,od,cat,head,tail,wc,
  sort,uniq,cut,tr}`. `git` and `jq` keep their paths.
- `ci/internal/audit`'s bubblewrap check runs `/usr/bin/gnutrue` inside the sandbox in place of
  `/bin/true`. `--ro-bind / /` binds it.
- Each job's first step is the GNU check, in the order the route sets. It reads `gnureadlink` first.
  Then, for every tool in the job's list, `dpkg-query -S` must name exactly `gnu-coreutils`, `gnureadlink
  -f` must print the path itself, and the first line of `--version` must hold `(GNU coreutils)`.
- In the model job the check comes before the fetch step. It reads and runs no sudo, so the fetch step's
  digest of `gnusha256sum` and `gnucut` is still taken before any step runs sudo.

The lists, derived from the workflow as it stands (the check's own `readlink` included):

| Job | GNU tools |
|---|---|
| checks | `basename` `cat` `chmod` `cp` `cut` `dirname` `head` `install` `ln` `mkdir` `readlink` `rm` `seq` `sha256sum` `sort` `tail` `timeout` `touch` `tr` `wc` |
| model | the steps' own `cat` `chmod` `chown` `cp` `cut` `id` `install` `ln` `ls` `mkdir` `od` `readlink` `rm` `sha256sum` `sort` `stat` `timeout` `tr` `true` `wc`, plus the wrapper's `base64` `head` `tail` `uniq` |
| publish | `install` `ls` `mkdir` `readlink` `rm` `sha256sum` |

`test/architecture` holds these lines:

- every coreutil a step calls is GNU's by path;
- every such path is in its job's list;
- each job's GNU check step, its list included, verbatim;
- the model job's list holds every tool of the wrapper's table;
- the shebang of `.github/scripts/install-claude-code.sh`, which is now exactly `#!/bin/bash`. Its body
  is unchanged and stays on plain names, as the route decided. Since the AI reviewer moved to agent-ci
  (issue #949), the audit's model job is the only one that runs the script; the pin check only watches
  its path. A later change may move the body to GNU's paths too.

**2. bwrap: Ubuntu's profiles removed and disabled, ours loaded, with a guard and its re-assertion.** The
load step runs `sudo apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict`, then `sudo
/usr/bin/gnuln -sf /etc/apparmor.d/bwrap-userns-restrict /etc/apparmor.d/disable/bwrap-userns-restrict`,
then `-r .github/security-audit/bwrap.apparmor`. The profile is unchanged; only its comment now names
Ubuntu 26.04 runners.

The disable link is AppArmor's own way to keep a profile out of the policy: `apparmor.service`'s reload
and a package's `dh_apparmor` postinst skip a profile linked in `/etc/apparmor.d/disable`, so a reload
between the load step and the hardening step (an apt-daily or unattended-upgrades run that upgrades
AppArmor's packages, for one) leaves Ubuntu's profile out, and the guard's re-assertion still finds what the load
step left. Stopping the `apt-daily` and `unattended-upgrades` timers for the job was considered and not
done: it is a wider change to the runner than this needs, and the link covers the reload path, which is
the one way those timers could bring the profile back.

The guard holds **by name and by behaviour**, not by the profiles' `attach` files. The first guard read
every profile's `attach` and `name` under `/sys/kernel/security/apparmor/policy`; on Ubuntu 26.04.1
(kernel 7.0.0-48-generic, this repository's VM) every attached profile's `attach` reads `<unknown>`,
as root too (the auditor's evidence, PR review of 2026-12-24), so an attachment cannot be read at all. The
guard now requires:

- the loaded profiles' list, `/sys/kernel/security/apparmor/profiles`, read as root through `/usr/bin/sudo
  /usr/bin/gnucat` (one `name (mode)` line per profile, a child as `parent//child`), readable and not
  empty;
- exactly one name in it equal to `shift2eu-audit-bwrap`;
- no name equal to `bwrap` or `unpriv_bwrap`, or ending in `//bwrap` or `//unpriv_bwrap` (a child of any
  profile), compared as whole names, so `:glycin:bwrap` or a name that merely contains `bwrap` passes.
  A profile in another AppArmor namespace is not refused by name, because Ubuntu 26.04's `:glycin:bwrap`
  is always loaded; the label check below, which wants bubblewrap's own label to be
  `shift2eu-audit-bwrap (unconfined)`, catches one that would confine bubblewrap;
- `/usr/bin/bwrap --unshare-all --die-with-parent --ro-bind / / /usr/bin/gnucat
  /proc/self/attr/apparmor/current`, run as the runner user without sudo, printing exactly
  `shift2eu-audit-bwrap (unconfined)`: bubblewrap itself runs under our profile, in the mode its
  `flags=(unconfined)` gives, whatever the attachments say;
- `/proc/sys/kernel/apparmor_restrict_unprivileged_userns` reading exactly `1`.

This replaces issue #577 section 3's attach count and the route's exact-set fallback: the names say which
profiles are loaded, and bubblewrap's own label says which one confines it, which is what the attach
count stood for. Since the list is read in one read and compared as data, the guard no longer expands a
glob in the runner user's shell, which could skip a directory that user cannot list (the reviewer's
finding on the first guard).

A new step, `Re-assert the bubblewrap AppArmor guard`, runs the same guard with sudo. It comes after
`Record the upload action's digests`, the last step that could change the policy, and right before
`Stop Docker and remove the runner user's sudo rule`. The optional non-root re-check in the launcher's
preflight is not built.

**For the maintainer:** the guard's shape changed from what issue #577 section 3 set (an attach count,
with an exact-set fallback) to the name set plus bubblewrap's label, on the auditor's evidence that the
26.04 kernel prints `<unknown>` for every attachment. Issue #577's text still describes the attach count.

**The trade, as section 2 of the route states it, is taken.** We get parity with the reviewed 24.04
sandbox and a profile this repository owns and reviews. We give up Ubuntu's `unpriv_bwrap` capability
denial for the sandbox's children. Ubuntu's profile alone stays the preferred route if #578's state-6
run shows Claude Code's real sandbox working under it.

**3. bubblewrap and socat: the pinned resolute `.deb`s.** The pins are:

- `BUBBLEWRAP_VERSION` `0.11.1-1ubuntu0.3`, SHA-256 `d3a6c1b6...4ea10868`;
- `SOCAT_VERSION` `1.8.1.1-1ubuntu0.1`, SHA-256 `7e216496...17f557188`.

Both come from resolute-security's `Packages` index and are listed in resolute-updates too. When the pins
were set (issue #577), each digest was checked against its `.deb`, downloaded from the pool over HTTPS.
The `Packages` indexes were read over HTTP without checking their `InRelease` signature. A Renovate bump
checks that signature (its PR notes).

After `dpkg -i`, the step checks that `dpkg-query -W -f='${Version}' bubblewrap` and `dpkg-query -W
-f='${Version}' socat` each print exactly their pin.
Renovate's deb rule reads `suite=resolute-updates`. The pinned `.deb` is kept over the image's bubblewrap
0.11.1 so that the version moves only by a reviewed pull request; the trade is that `dpkg -i` replaces the
image's package of the same upstream version.

**4. sudo-rs.** The hardening step is unchanged but for its GNU paths
(`/usr/bin/sudo /usr/bin/gnurm -f /etc/sudoers.d/runner`, `sudo -n /usr/bin/gnutrue`). The first run
re-reads it.

**Timeouts.** A job's steps plus its 5 minutes of set-up must fit its `timeout-minutes`:

- **checks:** the GNU check's 5 minutes came out of govulncheck's step, 20 to 15. The other candidate,
  the download step, cannot give up 5: its curls and bounded commands already need 1470 s of its
  1500 s.
- **model:** the re-assert step's 5 minutes bring the steps to 205 and, with set-up, the sum to 210; the
  job goes from 210 to 215 minutes, keeping the 5 minutes of slack it had.
- **publish:** the job goes from 90 to 95 minutes, keeping its 3 minutes of slack. Its download step's
  10 minutes cover two curls of 120 s and unbounded `go mod download` and `go build`, so they were not cut.

**Desk checks of the route's re-verifications** (2026-12-24, from GNU's NEWS and jq's changelog):

- **GNU coreutils 9.5 to 9.7, the wrapper's 11 tools.** No new option writes a file, reads file names or
  a program from a file, or runs a program. The deny lists of `wc`, `sha256sum` and `uniq` stand, and
  `sort`'s allow list refuses any new option anyway. `timeout`'s 124 on expiry and `head -c` with
  SIGPIPE's 141 are unchanged in the NEWS.
- **jq 1.7 to 1.8.1.** The module system's entry points stay the ones the wrapper refuses
  (`-L`/`--library-path` in every form, `-f`/`--from-file`, `import`, `include`, `modulemeta`,
  `get_search_list`). `JQ_COLORS` cannot reach jq, because the wrapper sets the environment from its own
  allow list. No new builtin writes a file or runs a program.

**Open points for #578's first run on 26.04.** Each check fails closed if it does not hold.

- Does the runner's kernel print the profiles' list and bubblewrap's label as the VM's does? A
  different list format, or a label without ` (unconfined)`, fails the guard.
- Is `bwrap-userns-restrict` loaded on 24.04? This no longer decides anything for the audit. CI's other
  workflows still run `ubuntu-latest`.
- Does `install-claude-code.sh`'s body run under uutils (`mktemp -d`, `mkdir -p`, `base64 -w0`, `cp --`,
  `rm -rf --`)? A failure fails the install step.
- The state-6 run: does Claude Code's real sandbox, with its socat proxy, work under Ubuntu's profile
  alone?
- Can a non-root read give the loaded profiles' names (the guard reads them as root)? Only that decides
  whether the preflight's optional re-check can be built.
- The runtime half of the "What assumes the 24.04 image" table's re-verifications, which only a runner
  shows:
  - Docker 29's flags and unit names;
  - the preflight probes' mechanisms (`/dev/tcp`, the Docker socket, `sudo -n true` under sudo-rs);
  - npm 11's `pack` output;
  - the versions of findutils, tar, unzip, awk and grep.

*Where it is held.* The workflow and the dev script:

- `.github/workflows/scheduled-security-audit.yml`, `.github/scripts/install-claude-code.sh` and
  `.github/security-audit/bwrap.apparmor`;
- `dev/actionlint.sh` and `.github/renovate.json5`.

The code:

- `ci/auditexec/run.go` and `ci/internal/audit/bubblewrap.go`;
- in `test/architecture/internal/check`: `auditworkflow.go` (`auditRunner`, `actionlintOwner`) and
  `auditgnucoreutils.go` (the lists, the GNU check, the bwrap guard specs, `gnuCoreutils` and its scanner
  `shellCommandWords`, which reads past sudo's and xargs' options and their values and refuses an option
  it does not know), `auditmodelcommands.go` and `auditmodelargs.go` (the guard's sudo lines, and `read`
  and `/usr/bin/bwrap` held to their one argument list), with their tests.

The runbook's step 10 (the guard's errors) and step 11 (the GNU check's) are in `docs/dev-environment.md`.

### The first runs on ubuntu-26.04, recorded (issue #578, 2026-12-27)

Two of the maintainer's runs on `main`, read from their logs. Every job of both ran on image
`ubuntu-26.04` version `20261214.36.1`, Runner Image Provisioner `20261207.648`, runner `2.338.2`.

**Run 51660847560 (2026-12-24, main `eebf2349`): failed closed.** The checks job passed. The model job
stopped in `Make the upload action's tree and the runner's node immutable`, before the session, with
`the immutability check found the step's Runner.Worker at
/home/runner/actions-runner/extracted/bin/Runner.Worker, want
/home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached: see runbook
step 10`. The publish job was skipped. The steps before it passed, among them the GNU check, the
install of Claude Code, the bubblewrap and socat pins, and the AppArmor load with its guard. Issue
#1097 followed, and PR #1098 fixed it (the amendment below).

**Run 51845414637 (2026-12-25, main `e5d6b7c9`): all three jobs passed.** What it shows for the open
points of the amendment below ("For the maintainer's next run"):

- **The layout is `extracted`.** The immutable step's seven `the immutable directory` lines, each with
  flags `----i---------e-------`, name `/home/runner/actions-runner` once:
  - the work tree's four: `/home/runner/work`, `_actions`, `_actions/actions` (owner 1001 (runner),
    mode 755) and `upload-artifact` (owner 0 (root), mode 555);
  - `the immutable directory /home/runner/actions-runner/extracted/externals: owner 1001 (runner), mode
    755 (drwxr-xr-x)`;
  - `the immutable directory /home/runner/actions-runner/extracted: owner 1001 (runner), mode 755
    (drwxr-xr-x)`;
  - `the immutable directory /home/runner/actions-runner: owner 1001 (runner), mode 755 (drwxr-xr-x)`.

  The verify step printed the same twelve `the immutable tree` and `the immutable directory` lines.
- **`externals` is a plain directory, not a link.** The record step printed no `the externals target`
  line, which it prints only for a link, and the immutable step no `the root-owned directory` line,
  which only the cache layout gives. The directory is the runner user's, mode 755, as the line above
  shows: in this layout the immutable flag, not root's ownership, keeps an entry from being added to
  it or taken from it. Its nodes, from the record step: `the runner node
  /home/runner/actions-runner/extracted/externals/<node>/bin/node: owner 0 (root), mode 555
  (-r-xr-xr-x)` for `node20`, `node20_alpine`, `node24` and `node24_alpine`, and each one's digest
  `OK` in the verify step.
- **`chattr +i` on `extracted` caused no trouble.** Every step after it ran and passed: the record
  step, the guard's re-assertion, the sudo rule's removal, the audit in Claude Code's sandbox, the
  encryption, the verify step and the upload. The job ended with `Complete job` and no `::error` or
  `::warning` line.

**What the logs cannot show.**

- Whether the runner's agent writes `.credentials` or `.runner` in `extracted` at all during a job. The
  logs show only that nothing failed. A later rewrite by create-and-rename would still fail where the
  amendment below says.
- Which layout the next VM gets. The steps accept both, and these two runs show `extracted` only.
- The other open points above: the state-6 run under Ubuntu's profile alone, and a non-root read of
  the loaded profiles' names. Neither run tried them.

## Amendment: the runner root in either of the hosted runner's two layouts (issue #1097, 2026-12-24)

The first audit run on `ubuntu-26.04` (run 51660847560) stopped in the immutability step: the step's
`Runner.Worker` ran from `/home/runner/actions-runner/extracted/bin/Runner.Worker`, and the steps accepted
only `/home/runner/actions-runner/cached/<version>/bin/Runner.Worker` (issue #853). The three steps that
bind the runner root R (immutable, record, verify) now accept **exactly two places** and refuse every
other one as before:

| Layout | Worker | R | Directories locked with `chattr +i` besides the work tree's four |
|---|---|---|---|
| cached | `/home/runner/actions-runner/cached/<version>/bin/Runner.Worker`, `<version>` one component, not `.` or `..`, no control character | `.../cached/<version>` | externals, R, `cached`, `/home/runner/actions-runner` |
| extracted | the literal `/home/runner/actions-runner/extracted/bin/Runner.Worker`, no wildcard | `/home/runner/actions-runner/extracted` | externals, R, `/home/runner/actions-runner` (named once, not twice) |

The extracted arm sets `version="extracted"` only to pass the place refusal's condition; no step uses
`version` after it, in a path or a message. The three place refusals name both places. Still refused, by
the place refusal or the walk's "no Runner.Worker": `actions-runner/bin`, `actions-runner/<version>`,
`extracted/<x>/bin`, `cached/bin`, `/home/runner/extracted/bin` (the arm64 partner images' place) and a
self-updated `bin.<version>/Runner.Worker`. The link walk from R up to `/home/runner`, the externals rule
(a plain directory, a link named directly to `R/externals.<version>`, or one below `/opt/runner-cache/`
with the root-owned ancestor chain from `/opt`), and the `node24` requirement are unchanged; they depend
on R alone.

**Why the layout changed: GitHub's hosted provisioning, not the image or the runner.** Neither
`actions/runner` 2.338.x nor the 26.04 image's build scripts make `extracted/`:

- Our last good 24.04 audit (run 50794711800, 2026-12-21) and the failing 26.04 run both ran runner
  2.338.2. The runner's source holds no `cached/` or `extracted/`; the only layout it makes itself is the
  self-update's `bin.<version>` and `externals.<version>`
  (https://github.com/actions/runner/tree/v2.338.2/src,
  https://github.com/actions/runner/blob/v2.338.2/src/Misc/layoutbin/update.sh.template).
- `actions/runner-images` installs no runner: nothing under `images/ubuntu/scripts/build/` at
  `ubuntu26/20261214.36` names `actions-runner` or `runner-cache`
  (https://github.com/actions/runner-images/tree/ubuntu26/20261214.36/images/ubuntu/scripts/build), and
  the release notes list tool updates only
  (https://github.com/actions/runner-images/releases/tag/ubuntu26%2F20261214.36).
- What changed with the failing machines is the "Runner Image Provisioner" log group's version,
  **20261111.635 to 20261207.648**, with the image 20261129.15.1 to 20261214.36.1. Other projects' logs
  show `cached/2.338.2` on the first and `extracted/` on the second, on Azure and AWS alike
  (https://github.com/roryeckel/hooknostic/pull/415, https://github.com/slopvac/slopvac/pull/1279).
- Both layouts have been seen **on 24.04 and on 26.04**, before this: an ubuntu-24.04 job of 2026-08-11
  mounted `/home/runner/actions-runner/extracted/externals`
  (https://github.com/link-assistant/formal-ai/blob/main/dev/log/issues/999/pulls/1000/ci-logs/run-31512369870.log),
  and one run held both layouts across its jobs (https://github.com/slint-ui/slint/pull/12744).

These are other people's observations, read as data. The likely mechanism, undocumented: `cached/<version>`
is a runner version the image pre-caches, and `extracted/` a runner package the provisioning agent unpacks
when it uses none of them. Which one a VM gets can change between provisioner or image versions in either
direction, so the steps treat **either layout as possible on any image**, not one per image.

**Alternatives considered.** A wildcard (`extracted/*/bin`, or `actions-runner/*/bin`) was refused: a
place no run has shown is a place the session's leftovers could make. A search of `/home/runner` stays
refused (issue #853). Pinning the runner image or provisioner is not something a hosted job can do.

**For the maintainer's next run (#578).** The extracted layout is only known from other projects' logs;
the run must confirm:

- The **risk**: `chattr +i` on R (`extracted`) stops anyone, root's processes included, from creating,
  renaming or removing an entry directly in R. The same lock held on `cached/<version>`, which also holds
  `_diag`, `.credentials` and `.runner`. If extracted's agent rewrites `.credentials` or `.runner` by
  create-and-rename during the job, a later step or the job's end fails there; the log then names the
  file, and the lock has to leave R out in that layout, by a new amendment.
- The record step's externals target line, which shows whether extracted's `externals` is a directory or
  a link, and its owner; record it here and in the runbook's step 10.
- The immutable step's `the immutable directory` lines: seven, `/home/runner/actions-runner` once.

*Where it is held.* `.github/workflows/scheduled-security-audit.yml` (the three steps). In
`test/architecture/internal/check`: `auditworkflow.go` (`workerVersion`, `workerPlaceMsg`,
`verifyWorkerPlaceMsg`, `immutableWorkerPlaceMsg`, `immutableParents`, and `pinnedScript`, which names a
dropped block by its own first line when the block's last line equals the line before it), the fixtures
`testdata/auditworkflow/valid.yml` and `runner-ancestry-steps.yml`, and the tests in
`auditworkflow_test.go`, `auditimmutable_test.go` and `auditlinkednode_test.go`. The runbook's step 10
names both places, both lists and the new messages.

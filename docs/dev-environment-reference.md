# Development environment reference

Reference: the VM's credentials and where each secret lives, the Apps' permissions, the gate and the
rulesets, the Actions event policy, the AI reviewer's and the audit's environments, the Claude Code and
cosign pin checks, the VM's container tools, and the error lines the scheduled audit's steps 8, 10 and 11
point at, as the workflows, `.github/` and agents-host hold them. The steps: [Development
environment](dev-environment.md); why it is so: [Development environment explained](dev-environment-explained.md);
the agents' deny rules: [Agent permissions](agent-permissions.md).

## Credentials

### The VM's variables

agents-host's tooling copies the agents' credentials, read from 1Password for that one command, to
`~/.config/dot-agent-deck/daemon.env` in the VM, readable only by the VM user (issue #916). Two things
read the file:

- the deck's daemon service, through a systemd drop-in, so every agent it starts has the variables;
- every login shell in the VM (`/etc/profile.d/shift2eu.sh`), except one marked `SHIFT2EU_PI_TESTER=1`.

| Variable | Used by | Notes |
|---|---|---|
| `CLAUDE_CODE_OAUTH_TOKEN` | Claude Code roles | From `claude setup-token`. Billed to your Claude subscription (Pro, Max, Ultra, Team or Enterprise), valid for a year, and limited to model requests. |
| `DEEPSEEK_API_KEY` | pi (tester, reviewer) | A key for this project, so it can be revoked on its own, with a low balance. |

- `gh`, and `git push` through `gh auth git-credential`, use the agents App's installation token, which is
  not in `daemon.env` ([The agents App's token](#the-agents-apps-token)). No personal GitHub token of yours
  enters the VM (PRD #161 milestone 3).
- Whenever `ANTHROPIC_API_KEY` is set, Claude Code uses it instead of the token and bills each call. The
  five Claude Code roles share your subscription's usage limits.
- Every Claude Code agent gets every variable, the DeepSeek key included. The tester and the reviewer get
  only their launch wrapper's allow list ([pi's launch wrapper](agent-permissions.md#pis-launch-wrapper)):
  printing pi's environment shows only the DeepSeek key and the pane variables (issue #662,
  [ADR 0044](adr/0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md)).
- The file stays on the VM's disk (under `~/.lima` on the Mac) until the VM is deleted.
- Cloud accounts (for integration tests and real analyses, later): read-only identities only
  (`ReadOnlyAccess` or narrower on AWS, `Reader` on Azure, `roles/viewer` or narrower on GCP).

### Secrets from 1Password

The host's secrets live in 1Password and are read for the one command that needs them (PRD #730,
[ADR 0052](adr/0052-keep-the-host-secrets-for-one-command-and-the-1password-token-out-of-what-it-starts.md)).
shift2eu never calls `op`. The switch that reads them and the targets it runs live in agents-host and in
your private host-config repository (issue #916). Nothing secret is in the host clone's `.envrc`.

| What | Where |
|---|---|
| The items `claude` (`CLAUDE_CODE_OAUTH_TOKEN`) and `deepseek` (`DEEPSEEK_API_KEY`) | The vault `agents-host-shift2eu`, one vault per repository (PRD #730, decision 3) |
| The item `telegram`, fields `bot-token` and `chat-id` | The same vault: the notifier's bot token and chat id (#644, [ADR 0051](adr/0051-notify-the-maintainer-through-a-telegram-digest.md)) |
| The item `honeycomb`, field `credential` | The same vault: the local Collector's Honeycomb ingest key ([Observability](dev-environment-explained.md#observability), PRD #646) |
| The service account `agents-host-crunch-1-shift2eu` | Read-only (`read_items`) on that vault alone, one per repository and host (decision 4), no expiry (decision 7) |
| Its token | A mode 0600 file in the host's per-repo config directory, outside the workspace and outside the host clone; never typed on a command line, never in the VM. Its one saved copy is the item `agents-host-crunch-1-shift2eu-token` in the vault `agents-host-admin`, which no service account is granted; never in `agents-host-shift2eu` |
| The env file of references | Your private host-config repository (decision 10): one `NAME=op://<vault>/<item>/<field>` line per secret, names and paths, no value. Never in shift2eu's git or anywhere the VM mounts |
| The agents App's key | Still a file the mint reads; 1Password holds only its backup, in a vault no service account is granted ([The agents App](dev-environment.md#the-agents-app)) |

- The host has only the `op` CLI (`brew install 1password-cli`, 2.18.0 or later;
  [get started](https://www.1password.dev/cli/get-started/), [verify](https://www.1password.dev/cli/verify/)),
  no desktop app and no Touch ID. The VM has no `op`, and both agents are refused it (AC7 of PRD #730).
- `op run` makes the secrets environment variables "only for the duration of the subprocess", and hides any
  it sees printed as `<concealed by 1Password>`
  ([`op run`](https://www.1password.dev/cli/reference/commands/run/),
  [secrets in the environment](https://www.1password.dev/cli/secrets-environment-variables/),
  [reference syntax](https://www.1password.dev/cli/secret-reference-syntax/)). shift2eu's targets print
  names only, so a `<concealed by 1Password>` in their output means a value was printed.
- `op run` passes `OP_SERVICE_ACCOUNT_TOKEN` on to the command it starts, so what that command passes on
  must leave every `OP_*` variable out of the VM (PRD #730 milestone 2, step 10,
  [ADR 0052](adr/0052-keep-the-host-secrets-for-one-command-and-the-1password-token-out-of-what-it-starts.md)).
  The token reads every item of its vault, from any machine, until it is rotated or revoked
  ([security](https://www.1password.dev/service-accounts/security/)).
- **Rotate Token** on the service account gives a new token with the same permissions, and you choose
  when the old one stops; **Revoke Token** stops it at once; **View Item Usage Report** shows which items
  it read and when ([manage service accounts](https://www.1password.dev/service-accounts/manage-service-accounts/)).
- **Rate limits.** Families, the plan here, allows per token 1,000 reads and 100 writes an hour, and for
  the whole account, every service account together, 1,000 reads and writes a day
  ([rate limits](https://www.1password.dev/service-accounts/rate-limits/)). One run of the switch resolves
  a handful of references, a few times a week (a rotation, a rebuild, a new variable): far under either
  limit. Over a limit `op` fails with 429, for up to an hour (the token's limit) or a day (the account's).
  `op service-account ratelimit`'s counters do not show the reads of one run.
- **An outage** of 1Password leaves the VM running: its `daemon.env`, the App token and the mint need
  nothing from 1Password. Only a run of the switch is affected: copying a credential into the VM, a
  rotation and a rebuild.
- A service account's vault access cannot change, and its token is shown once
  ([get started](https://www.1password.dev/service-accounts/get-started/)). Up to 100 service accounts are
  allowed ([service accounts](https://www.1password.dev/service-accounts/)).

### The agents App's token

The App's key stays on the Mac: a job there, from agents-host (issue #916,
[ADR 0034](adr/0034-run-the-agents-app-token-refresh-as-a-launchdaemon.md)), mints installation tokens,
valid for an hour, and writes them, and the bot's identity, into the VM:

| File | Holds | Read by |
|---|---|---|
| `~/.config/shift2eu/agents-app-token` | The token, then its expiry in Unix seconds, five minutes before GitHub's | `gh`, on every call |
| `~/.config/shift2eu/agents-app-identity` | `<slug>[bot]`, then `<bot user id>+<slug>[bot]@users.noreply.github.com` | The mint, which sets it as the VM user's git identity |

`/usr/local/bin/gh` is a root-owned wrapper; the real gh is `/usr/local/libexec/shift2eu/gh` (both installed by
agents-host). With the token file it runs gh with that token as `GH_TOKEN` and unsets the other GitHub token
variables gh reads first; without the file, or with one that is expired, malformed or not mode 0600, it fails
without running gh and names the file. There is no fallback (PRD #161 milestone 3). The git credential helper
calls the wrapper, so `git push` follows the same rule, and a running agent's next call uses the newest token
without restarting the deck. On the unattended Mac Mini the App's key lives under a separate macOS account
(the **account mode**, issue #227 part 2): the account, its job and their setup live in agents-host.

## App permissions

### The agents App

Installed on this repository only
([ADR 0031](adr/0031-agents-open-pull-requests-as-a-github-app-with-tokens-minted-on-the-mac.md)):

| Permission | Access | Why |
|---|---|---|
| Contents | Read and write | Push branches; releases and their assets |
| Pull requests | Read and write | Open, view and merge pull requests |
| Issues | Read and write | File and read issues |
| Workflows | Write | Agents edit `.github/workflows/` |
| Actions | Read | Runs and environments. Not write: a re-run (`gh run rerun`) stays yours, as write would also let an agent cancel runs, delete runs and logs, and disable or dispatch workflows (ADR 0031, d) |
| Checks | Read | `gh pr checks`, check-run annotations |
| Commit statuses | Read | `gh pr checks` |
| Attestations | Read | `gh attestation verify` in the release-tag skill |
| Metadata | Read | Required; rulesets, the repository itself |

Never Administration: the rulesets' bypass lists need Administration write, which could change
`Protect main`, so those checks stay yours (ADR 0031, d). No Secrets or Variables.

### The reviewer App

Installed on **Only select repositories**, `shift2eu` alone, installable **Only on this account**, no
webhook, no organization or account permission, no event subscription; everything else **No access**:

| Permission | Access | Why |
|---|---|---|
| Pull requests | Read and write | post its review, dismiss its own earlier change request |
| Contents | Read-only | read the diff of the pull request's commits |
| Metadata | Read-only | mandatory for every App |

### The audit App and the secrets reader App

- **`shift2eu-audit`** (Decision 1 of [ADR 0040](adr/0040-audit-the-repository-and-the-latest-release-on-a-schedule.md)):
  Contents, Pull requests, Issues and Repository security advisories write, Metadata read, nothing else (no
  Actions, Attestations, Workflows or Administration), no webhook, this repository alone. These grants are
  the outer bound of the publish job's token: the workflow's mint step asks for exactly
  `permission-contents`, `permission-pull-requests`, `permission-issues` and
  `permission-repository-advisories`, each `write`, for this repository alone, so a grant added to the App
  later does not reach the token (ADR 0040's Decision 1 and its amendment of issues #986 and #1014;
  `test/architecture` refuses any other `permission-*` input). A permission the App does not hold fails the
  mint. `gh api /apps/shift2eu-audit` answers 404 for this private App to your own login (issue #636).
- **The secrets reader App** (issue #1000, ADR 0040's amendment of that issue; the name
  `shift2eu-audit-secrets` is a proposal): Secrets read and Environments read, nothing else (Metadata read
  comes with every App), no webhook, this repository only. Its token is minted in the checks job, for row
  15's secret and environment variable names alone. The workflow asks for exactly those two permissions, so
  a mint the App cannot serve fails, and the run then records those names reads "not run (read refused)"
  instead of ending; until the App exists every run records them so. Variables read, with a
  `permission-variables: read` input, would let the run read the repository's variable names, which stay
  "not run (read refused)" today; that is your choice and not yet designed in.
- **Actions write**: no App installed on the repository other than the release flow's holds it (not the
  agents' App, the AI reviewer's or Renovate). Actions write starts a `workflow_dispatch` run, which spends
  the subscription limit shared with the agents and the AI reviewer and publishes a report PR and
  advisories. The audit workflow's guard condition already skips a run anyone but you starts, and every
  re-run.

## The gate

`Protect main` lets a change reach `main` only with **your approval and your merge**, the single human gate
(PRD #161). `.github/CODEOWNERS` names you as the owner of every path (`*`), itself and `.github/`
included, and `Protect main` requires:

| Rule | Setting |
|---|---|
| Required approvals | at least 1 |
| Require review from Code Owners (`require_code_owner_review`) | on: only your approval counts; one from the agents App, the AI reviewer or any other account does not |
| Dismiss stale approvals on push (`dismiss_stale_reviews_on_push`) | on: a push after your approval needs a new one |
| Require approval of the most recent push (`require_last_push_approval`) | on: whoever pushed last cannot approve it |
| Bypass list | empty: no App, bot, role or token gets past the rules, Renovate's and release-please's pull requests included |

### The gate check

`make gate-check` (`mk/gate-check.mk`) runs agents-host's `protect-main-check.sh` rendered for this
repository (issue #918). It reads the repository `timothymamo/shift2eu` (spelled out, so a fork's remote
or `GH_REPO` cannot change what it checks), its `Protect main` ruleset, `.github/CODEOWNERS` on `main` and
GitHub's CODEOWNERS errors for that file, and prints one line per check: `ok:`, `gap:`, or `unverified:`
for what this token may not read. A gap is `Protect main` not enforced, not targeting branches, not
including `main` or excluding it, an exclude pattern it cannot read (one with `[`, `]`, `{`, `}` or `\`,
which GitHub may match against `main`: `gap: Protect main cannot read exclude pattern <pattern>, so it may
exclude main`), without a pull request rule, with fewer than 1 required approval or one of the three rules
above off, a bypass actor, a bypass list missing on a repository admin's token, a token that may bypass
`Protect main` (`current_user_can_bypass` other than `never`), or a CODEOWNERS file on `main` without
rules, without a `*` rule, with a rule that has no owner, with an owner other than you, or with errors
GitHub reports. The script is agents-host's rendered copy, not a file of this repository: these lines and
the exit statuses below describe it as this repository last held it, and the gap list the release gate
needs is in `.claude/skills/release-tag/PROJECT.md`. A gap always fails the check; there is no transition
mode, and an argument is refused (exit 2).

| Exit | Means |
|---|---|
| 0 | The gate holds |
| 1 | The gate has gaps: the release-tag skill stops the release |
| 2 | It could not check: `jq` is not on `PATH` or does not run (`jq at <path> does not run (<its error>)`, checked with `jq -n 1` before the first read, issue #321), a `gh api` read failed (no access), not exactly one ruleset is named `Protect main`, an answer it did not expect, or an argument (it takes none) |
| 3 | No gap, but a check is `unverified:`: run `make gate-check` yourself, with your own admin token |

GitHub returns a ruleset's bypass list only to a token that may change the ruleset, which the agents App
never gets (ADR 0031, d): GitHub leaves the list out or returns it empty, and either proves nothing. The
check therefore reads the repository's `permissions.admin` first, and on a token that is not a repository
admin it prints an `unverified:` line for `bypass_actors` instead of a verdict. A fine-grained personal
token reports your role on the repository in `permissions.admin`, not what the token itself may do:
without Administration on the token, GitHub leaves the bypass list out and the check reports
`gap: bypass_actors is missing although this token is a repository admin`. A token that returned `[]`
without being able to see the bypass actors would make the check pass falsely, so the check is run only
with `gh auth login`'s token.

## Rulesets

| Ruleset | Target | Rules | Bypass actors |
|---|---|---|---|
| `Protect main` | `main` | [The gate](#the-gate); the required checks **Lint**, **Test**, **govulncheck**, **CodeQL**, **Release please dry run**, **Claude Code pin**, **Co-author trailers (base)** and **Verify the cosign pin**, each from **GitHub Actions** (`integration_id` 15368; [Required checks](dev-environment.md#required-checks)) | none |
| audit-paths | `main` | Requires the check `Audit report paths` (the job of the `Audit paths` workflow, `.github/workflows/audit-paths.yml`) from **GitHub Actions** (`integration_id` 15368), so a status of that name from any other integration does not count: it fails an audit PR touching anything outside `docs/security/` | none |
| `Audit report branches` | `security-audit/**` | `creation`, `update`, `deletion` | the audit App alone (`Integration` 5875190, mode `always`); admins get no implicit bypass |
| The branch ruleset for every other branch | `~ALL`, excluding `~DEFAULT_BRANCH` and `security-audit/**` | `creation`, `update`, `deletion`; active | exactly four, each `always`: the **Repository admin** role (`RepositoryRole` 5; on a user-owned repository a user cannot be a bypass actor), `shift2eu-agents` (`Integration` 5798878), `renovate` (2740) and `shift2eu-release` (5729776); **not** the audit App |
| `**` tag ruleset (optional, Decision 1 of ADR 0040) | tags | | exactly two: the Repository admin role and the release-tag App (`shift2eu-release-tag`) |

- The list endpoint returns no bypass actors; `repos/<repo>/rulesets/<id>` does, to an admin token.
- In `pull_request` mode the branch ruleset's actors could write only through a pull request, which would
  reject the agents' direct pushes and branch deletions, Renovate's branches and release-please's release
  branch; in that mode on `Audit report branches` the publish job could not push its report branch.
- The audit App's Contents write lets it push to any branch; the branch ruleset leaves it only
  `security-audit/**`, and without it the check's sender key is only a one-shot signal (ADR 0040). The
  default branch stays out of that ruleset's target: `Protect main` already guards `main`, and with `main`
  included the `update` rule blocks every merge into it.
- An admin who must write to `security-audit/**` uses [step 4's temporary bypass](dev-environment.md#4-create-the-security-audit-branch-ruleset).
- The App ids: `shift2eu-agents` 5798878, `renovate` 2740, `shift2eu-release` 5729776, `shift2eu-audit`
  5875190.

## The Actions event policy

GitHub blocks `pull_request_target` on public repositories by default unless the repository's Actions event
policy allows it (issue #849; GitHub's docs, "Securely using pull_request_target"). **Settings > Actions >
Policies**:

| Setting | As set |
|---|---|
| Restrict events | on, with every event left allowed (the list can only be narrowed), `pull_request_target` included |
| Restrict actors | off |
| Require lockfile | off |

- Three workflows run under `pull_request_target`: `ai-review.yml`, `coauthor-trailers.yml` (the required
  check **Co-author trailers (base)**) and `audit-paths.yml` (the required check **Audit report paths**).
  Without the policy every run of the three ends in `startup_failure` with "GitHub restricts
  `pull_request_target` on public repositories by default": the two required checks never report and no
  pull request can merge. A startup failure cannot be re-run: no job ever started.
- The events the workflows use: `push`, `pull_request`, `pull_request_target`, `schedule` and
  `workflow_dispatch`. A workflow that adds a trigger needs that event allowed.
- Open point: the repository page offers no "allow" form and no way, found so far, to scope
  `pull_request_target` to workflow files. If GitHub later offers scoping to workflow paths at the
  repository level, scope it to `.github/workflows/ai-review.yml`, `.github/workflows/audit-paths.yml` and
  `.github/workflows/coauthor-trailers.yml`.

## The AI reviewer

`.github/workflows/ai-review.yml` calls agent-ci's reusable workflow
(`timothymamo/agent-ci/.github/workflows/ai-review.yml`, pinned to a commit with its release beside it, which
Renovate bumps in a pull request of its own;
[ADR 0033](adr/0033-review-pull-requests-with-an-ai-reviewer-that-only-comments-or-requests-changes.md)).
Its check is **`review / AI review`**.

| Trigger | Pull requests into `main` from this repository, when opened, reopened, marked ready or pushed to; drafts and forks are skipped; a new push cancels the review in progress |
|---|---|
| Review | One review as the reviewer App: a summary naming the head commit, inline comments on the lines it flags; `COMMENT` or `REQUEST_CHANGES`, never an approval |
| Failed run | GitHub or the model failing, the subscription's usage limit reached, an expired token: a failing check with an `AI review failed` annotation, never a required one |
| Skipped outcome | A diff too large to review or two unusable answers from the model: a `COMMENT` review saying so, an `AI review skipped` warning annotation and a job summary line, with a passing check (ADR 0033, issues #367 and #376) |
| Change requests | A blocking finding (severity `blocker`, or any `prompt-injection` finding) makes the review `REQUEST_CHANGES` when `AI_REVIEW_REQUEST_CHANGES` is `true`, in any letter case; any other value or an unset variable posts `COMMENT`, with no failing run. A later push whose review finds nothing blocking dismisses the reviewer's own earlier change request, never anyone else's |
| Model | Claude Sonnet 5.5 (`claude-sonnet-5-5`), agent-ci's `review.DefaultModel` at the pinned commit (the caller sets no `model:` input; [ADR 0054](adr/0054-run-the-reviewer-on-deepseek-the-releaser-on-haiku-and-the-ai-reviewer-on-sonnet.md)), one CLI run per review, no tools, on your Claude subscription, whose usage limits it shares with the agents and the [scheduled security audit](security/README.md) |
| Actions allowed | If Settings → Actions → General restricts which actions and reusable workflows may run: `timothymamo/agent-ci` and the actions its called job uses (agent-ci's README) |
| Tests | `test/lint/aireviewworkflow_test.go` pins the caller's triggers and keys |

The `ai-review` environment: deployment branches and tags **Selected branches and tags**, one rule, branch
`main`; required reviewers **none**.

| Name | Kind | Value |
|---|---|---|
| `AI_REVIEWER_APP_CLIENT_ID` | environment secret | the reviewer App's Client ID |
| `AI_REVIEWER_APP_PRIVATE_KEY` | environment secret | the whole `.pem` file |
| `CLAUDE_CODE_OAUTH_TOKEN` | environment secret | your Claude subscription token, from `claude setup-token`; it lasts about a year |
| `AI_REVIEW_REQUEST_CHANGES` | repository variable | `false` (or unset): comments only |

The variable is a repository variable because the caller's job calls agent-ci's reusable workflow and so
cannot name the `ai-review` environment, whose variables would never reach it (issue #949); an environment
copy is ignored. No `ANTHROPIC_API_KEY` anywhere: the reviewer refuses to run when one is set.

## The Claude Code pin check

The **Claude Code pin** check (`.github/workflows/claude-code-pin.yml`, which runs `go run ./ci/claudecodepin`,
issue #276) holds `.github/claude-code.yaml`, the scheduled audit's pin of the Claude Code CLI: Renovate bumps
its `version:` but cannot bump its `integrity:`, and the scheduled audit installs from `main`'s copy of the
pin file.

- It runs on every pull request into `main` (issue #452). A first step diffs the pull request's merge commit
  against its first parent (`git diff --no-renames --name-only -z HEAD^1 HEAD`, from a checkout two commits
  deep) and, when none of `.github/claude-code.yaml`, `.github/scripts/install-claude-code.sh`, the
  scheduled audit's workflow (which reads the pin and runs the installer), the check, its workflow or
  `go.mod` (whose go line picks the Go that builds the check) changed, passes without contacting the
  registry, printing that the pin's paths are unchanged.
- It fails closed: any other case (another event, no merge commit, a failing `git diff`) runs the check or
  fails the job, and so does a merge commit whose second parent is not the pull request's head as the event
  file names it (`jq` on `GITHUB_EVENT_PATH`).
- When a pin path changed, and on the push to `main` after a merge that changed one (the push keeps its
  `paths:` filter), it reads both pins and fails unless the npm registry's document of exactly that version
  of `@anthropic-ai/claude-code-linux-x64` publishes the pinned integrity as its `dist.integrity`. Its error
  names the pinned and the published integrity and the command that prints the published one
  (`npm view @anthropic-ai/claude-code-linux-x64@<version> dist.integrity`). A registry that cannot be
  reached, or answers anything else, fails the check too.
- It runs in CI only (the default tests fake the registry), on `pull_request` with a read-only token, reads
  no secret and no environment, and sends the registry one GET of a public document and no credential.
- A Renovate bump of the CLI shows it red until the integrity is replaced; a red **Claude Code pin** check
  means do not merge. Because it reports on every pull request, it is a required check of `Protect main`
  ([Rulesets](#rulesets)), so a missed integrity cannot be merged at all.
- Required from **GitHub Actions**, not any source, so no other App with checks or statuses write can post
  a green check of the same name.
- A pull request with no **Claude Code pin** run (one opened before the check ran on every pull request,
  whose old `paths:` filter never started one) waits on the required check until it gets a new push or
  **Update branch**; re-running its jobs cannot help, since no run exists.
- The known limit (ADR 0033, amended by issue #452): a pull request runs its own copy of the workflow, so it
  could edit the workflow to skip the check; that edit changes a pin path and shows in its diff and its
  reviews.

## The scheduled audit's environment

PRD #175, [ADR 0040](adr/0040-audit-the-repository-and-the-latest-release-on-a-schedule.md). The
`security-audit` environment: deployment branches `main` only (`custom_branch_policies` true,
`protected_branches` false), no required reviewers (a scheduled run cannot wait for one).

| Name | Kind | Value |
|---|---|---|
| `AUDIT_APP_CLIENT_ID` | variable | the audit App's client ID |
| `AUDIT_MODEL_PUBLIC_KEY`, `AUDIT_PUBLISH_PUBLIC_KEY` | variables | the model and publish key pairs' public halves, `age1...` recipients |
| `AUDIT_SECRETS_READER_CLIENT_ID` | variable | the secrets reader App's client ID |
| `AUDIT_APP_PRIVATE_KEY` | secret | the audit App's private key |
| `AUDIT_MODEL_PRIVATE_KEY`, `AUDIT_PUBLISH_PRIVATE_KEY` | secrets | the private halves, legacy `AGE-SECRET-KEY-1...` identities |
| `AUDIT_FINGERPRINT_KEY` | secret | at least 32 random bytes (`openssl rand -hex 32`); replacing it makes the next run file existing private findings as new drafts |
| `AUDIT_SECRETS_READER_PRIVATE_KEY` | secret | the secrets reader App's private key |
| `CLAUDE_CODE_OAUTH_TOKEN` | secret | from `claude setup-token` |

- Repository level holds none of these names.
- The encryption tool is `age` (ADR 0040, The workflow). From age v1.4.0, a bare `age-keygen` writes a
  post-quantum hybrid pair, an `AGE-SECRET-KEY-PQ-1...` identity and an `age1pq1...` recipient: until
  issue #948 decides the move to post-quantum keys, every pair is the legacy one, made with
  `age-keygen -pq=false` on age v1.4.0 or later. The publish scan refuses both forms of private half (ADR
  0040, The secret and encoded-token scan, issue #947).
- The workflow, `scheduled-security-audit.yml`, audits `main` and the latest release with the Claude Code
  CLI on your subscription; its publish job opens a docs-only report PR on its own branch,
  `security-audit/<date>-<run_id>`, files the private findings as draft advisories and the public ones as
  `security` issues ([the security index](security/README.md) lists the reports). Only you can start a
  run: the jobs are skipped for any other triggering actor, and for every re-run. A run started while
  another is in progress waits for it (the concurrency group). Two report PRs open at once touch only their
  own report files, so they merge in either order (issue #280). A commit of yours on the App's branch
  cannot be approved (`require_last_push_approval`) and breaks the audit PR's docs-only check.
- A run's artifacts: `checks-publish`, `checks-result` and `model-result`, all ciphertext.
- A draft advisory: a reproduced draft's summary and description are rewritten on every run; any credit
  makes the App leave it alone, and a credited advisory is unmatchable, so a run that reproduces its
  finding files a new draft; a reworded summary no longer matches, so the next run creates a new draft; a
  draft marked not reproduced keeps its `Run:` line, which names the run that last reproduced the
  finding. The REST API has no conditional update, so a close between a run's listing and its update is
  reopened by the update's `state: draft`.
- GitHub disables a public repository's scheduled workflows after 60 days without activity, and a skipped
  schedule fails nothing.

## Container tools

The VM, built from agents-host (issue #916), runs containers as the VM user, with no root daemon
([ADR 0017](adr/0017-run-a-rootless-container-runtime-in-the-lima-vm.md)); each tool is pinned and
authenticated before it is installed, and its pin, verification and updates live in agents-host:

| Tool | For |
|---|---|
| nerdctl-full: `nerdctl`, containerd, BuildKit, RootlessKit | pulling, running and building images |
| `cosign` (v3 or later) | the image's signature |
| `gh` from its release | `gh attestation verify`, which Ubuntu's older `gh` lacks |
| `crane` | resolving a tag to its digest without pulling the image |
| `shellcheck` | `make lint-core`'s shell script lint, and actionlint's check of the workflows' `run:` scripts ([ADR 0022](adr/0022-lint-shell-scripts-and-workflows-with-shellcheck-and-actionlint.md)) |

- A VM without shellcheck makes `make lint-core` fail with `shellcheck is not installed: report it to the
  maintainer (docs/dev-environment.md, docs/contributing/development.md)`.
- containerd and BuildKit run **rootless**, as the systemd user services `containerd.service` and
  `buildkit.service`, started at boot like the deck's daemon.
- `make image` uses `docker` where it is installed and `nerdctl` otherwise (override with `DOCKER=`). The
  `Dockerfile` cross-compiles, so building for both platforms needs no emulation, but the VM runs only its
  own platform's image: no QEMU is registered, since that needs root.
- No registry login or credential helper is configured: pulls are anonymous, and agents never push
  (`release.yml` does).
- In a rootless runtime, container UID 0 is the VM user, not root; `--user "$(id -u):$(id -g)"` in the VM is
  a subordinate UID.

## Step 8: the Limits lines

A run's report names each check that did not run in its Limits, never as clean (ADR 0040):

- `release-integrity results-missing`: the release download brought no `checksums.txt`, so no file was
  checksummed or attested, and no part of the image's verification ran either: check the release's
  assets. A download that failed while the image was verified is only the limits line
  "release-integrity: no checksums.txt, ..." or "release-integrity: the release download ...".
- `scorecard`, `image-pull` and `image-scan` `tool-failed` or `timed-out`: the tool exited with an error or
  ran out of time; its `.exit` file in the results names it.
- A check that ran in part keeps "run" or "findings", and names each part that did not in a limits line of
  its own: "release-integrity: no image digest, ..." (the tag's image digest did not resolve, so its
  signature and attestations were not verified: check the image's tag on GHCR), one release file's
  attestation or the image's signature that timed out or failed, one hostile run or fuzz target whose
  create failed or that timed out, "supply-chain: a ruleset ID that is no number was not read" (the
  rulesets list held such an ID) and "fuzzing: a target of an unexpected shape was not run".
- `release-integrity` `tool-failed`, `results-missing` or `timed-out`, and `hostile-inventories` or
  `fuzzing` `tool-failed`, alone mean none of the check's parts ran (a run or target whose create failed
  never started, so it is no part that ran).
- Each is a limit to explain, not a run to repeat blindly; a `release-integrity verification-failed` is a
  finding about the release (a checksum mismatch, a refused attestation or signature, or "checksums.txt
  holds no well-formed line"), never one of these.
- A read the checks job's token was refused (Limits, "read refused") that one of its five read scopes
  should allow is a finding to fix. A read listed in `supply-chain/read-skipped.txt` (Limits, "the budget
  of 12 minutes ran out before these reads") was never made, because the step ran out of time: it is no
  permission to fix.
- Every check but `scorecard-admin` should read "run" or "findings".

## Step 10: the error lines

The model job's errors that point at [step 10](dev-environment.md#10-renew-and-rotate) are titled
`Audit model`. What each means, before the new run ([step 11](dev-environment.md#11-recover-a-failed-run)).
Four answers recur, named in bold:

- **Before the session**: no model session ran yet, so nothing to rotate.
- **A possible escape**: the model session ran since the step that recorded the state, so treat it as a
  possible escape from the sandbox: keep the run's log, do not re-run before the cause is known, and
  rotate per step 10 (the safe default) if the session could have reached a secret.
- **A CLI change**: almost always a Claude Code bump; report it as an issue with the line and the CLI
  version pinned in `.github/claude-code.yaml`, and change nothing (the judge, the probe, the launch, the
  scrub or the settings) in the workflow.
- **An image change**: the runner image changed under `ubuntu-26.04`; report it with the line, and do
  not work around it: compare the image with what ADR 0040 records for the step and start the new run
  only once a reviewed change makes the step match the image.

The lines:

- `the preflight failed: see runbook step 10`, or `bubblewrap cannot start: see runbook step 10, the
  user-namespace note`: the sandbox preflight failed; read ADR 0040's note on the runner's user-namespace
  restriction before changing anything.
- `the audit did not run: see runbook step 10`: the launcher failed. Its one line, just above in the
  step summary, names the class: `the audit failed: the model's run or its result file` is an expired
  or revoked token (renew it) or the subscription's usage limit (wait until it resets; nothing
  to rotate); `refused: a Claude Code managed-settings path exists` means the runner image holds an
  admin policy, which the audit never runs under (read ADR 0040's managed-settings refusal, report it,
  do not remove the file in the workflow); `the preflight failed` and `bubblewrap cannot start` are the
  item above; `refused: the Claude Code tarball does not match its pin` is step 11's checksum
  item, for the CLI's pin in `.github/claude-code.yaml`. The line cannot tell a token from the
  usage limit: if the limit has not been reached, renew the token.
- The bubblewrap AppArmor guard (the `Load the AppArmor profile for bubblewrap` step, and `Re-assert the
  bubblewrap AppArmor guard` just before the sudo rule goes, issue #577), each `see runbook step 10`:
  `the loaded AppArmor profiles could not be read` and `no AppArmor profile is loaded, want
  shift2eu-audit-bwrap alone` (the root read of `/sys/kernel/security/apparmor/profiles` failed or gave
  nothing), `the AppArmor profile <name> is still loaded` (`<name>` is `bwrap` or `unpriv_bwrap`, or ends
  in `//bwrap` or `//unpriv_bwrap`; `:glycin:bwrap` passes on purpose: a profile in another AppArmor
  namespace is not refused by name, because glycin's is always loaded, and the label check, which wants
  bubblewrap's own label to be `shift2eu-audit-bwrap (unconfined)`, catches one that would confine
  bubblewrap), `more than one shift2eu-audit-bwrap profile is loaded`, `no
  shift2eu-audit-bwrap profile is loaded, want exactly one`, `bubblewrap runs under AppArmor label
  <label>, want shift2eu-audit-bwrap (unconfined)` (bubblewrap, run as the runner user, reads its own
  label from `/proc/self/attr/apparmor/current`) and `kernel.apparmor_restrict_unprivileged_userns is not
  1`. The load step removes Ubuntu's `bwrap-userns-restrict` profiles and disables them (a link in
  `/etc/apparmor.d/disable`, so a reload of the policy leaves them out) before it loads ours, and the
  guard checks the loaded profiles by name, as root, and bubblewrap's own label; it reads no profile's
  `attach`, which the 26.04 kernel prints as `<unknown>`. **Before the session.** In the re-assert step, a
  profile back that the load step had removed means a step between the two loaded it past the disable
  link (an `apparmor_parser` run on its file by hand, say): find which before the new run. In the load
  step, **an image change** (ADR 0040's 2026-12-24 amendment): Ubuntu's profile set, its file name, the
  profiles list's format or the label bubblewrap reports; a failed `apparmor_parser -R` (the step's first
  line, under `set -e`) means the image no longer ships `/etc/apparmor.d/bwrap-userns-restrict` under that
  name.
- `preflight failed: the transcript is not stream-json at line <n>: <class>; see runbook step 10`: a
  line of the preflight's transcript is no stream-json element. The line names its number (counted from
  1, empty lines too) and its class, never its text, which stays private (ADR 0040, issue #590):
  - `the CLI is not logged in or its token is invalid or expired`: renew the token with `claude
    setup-token` and replace the secret;
  - `the subscription's usage limit`: wait until the limit resets; nothing to rotate;
  - `the CLI could not start`: the sandbox; read the user-namespace note (the first item);
  - `the CLI wrote other non-JSON output`, `a JSON value that is not an element` or `an element whose
    type is missing or not a string` (no `type` key, or `"type":null`): the CLI's output changed. `a
    JSON value that is not an element` also covers an element whose top-level object names a key twice,
    or names `type` or `message` in another case (`TYPE`, `Message`), and a message or a content block
    that does so with a key the judge reads (`Content` beside `content`, `Type` beside `type`, issue
    #599): the judge refuses those, since Go's JSON decoder would read them case-insensitively and keep
    the last. It also covers a tool call whose `input` names a key twice (`dangerouslyDisableSandbox`
    twice); an `input`'s keys are not case-folded, so a key in another case there does not refuse the
    line. The sandbox key is the exception (issue #813): `DangerouslyDisableSandbox`, or the key in any
    other case, with a value other than JSON `false` fails the call's probe as `a call asked to run
    outside the sandbox`, whatever another copy of the key says. **A CLI change**, as is each
    `preflight failed: the transcript at line <n> holds ...` refusal:
    - `holds a message of an unknown shape` (an assistant or user element the judge cannot read);
    - `holds a tool call whose id is empty or repeated`;
    - `holds a tool result of no call, or a second one`;
    - `holds a tool result of an unknown shape`;
    - `holds a permission denial of an unknown shape` (a `system`/`permission_denied` element whose
      `tool_use_id` is no non-empty string, issue #613);
    - `holds a tool result meta of an unknown shape` (a user element's `tool_result_meta` that is no
      list of objects, or an entry with a `non_execution_kind` and no string `id`, issue #613).

  The login, usage-limit and could-not-start classes appear only when such a line reaches a run that
  still ended in a successful result: a run that is not logged in, over its limit or unable to start
  normally fails its CLI run instead (`the preflight's CLI run failed`), which shows as `the preflight
  failed: see runbook step 10`, the first item. The classes stay as a defence. The judge skips the
  elements it does not judge.
- `preflight failed: probe 5, canary: the token-absence call was refused before it ran; see runbook
  step 10`: Claude Code's permission layer refused probe 5's last Bash call, `[[ -v
  CLAUDE_CODE_OAUTH_TOKEN ]] && <wrapper> cat /srv/audit/work/nonexistent/tokenset; [[ ! -v
  CLAUDE_CODE_OAUTH_TOKEN ]] && <wrapper> cat /srv/audit/work/nonexistent/`, so it never showed
  whether the token reached the sandboxed shell (ADR 0040, issue #613). The call holds no `$` because
  Claude Code 2.1.332 refuses any variable expansion before it runs; it relies on the CLI accepting `[[ ]]`
  with no allow rule (issue #614). **A CLI change**; nothing ran, so nothing to rotate. `probe 5, canary: the token
  variable's absence was not shown` instead means the call ran and its result named `tokenset` (the
  token's variable reached the shell, its value unprinted: report it, the audit stopped before its model
  step), was no error, or held no line `cat: /srv/audit/work/nonexistent/: No such file or directory`
  of `cat`'s own (a shell without `[[`, or a refusal quoting the command, among them).
- `refused: the session's permission mode is not the one asked for: expected default, reported <X>`
  (or, from the preflight's judgement, `preflight failed: the session's permission mode is not the one
  asked for: expected default, reported <X>; see runbook step 10`): the CLI's `system/init` element
  reported another permission mode than the launch's `--permission-mode default`, and the run was
  stopped at that line (ADR 0040, issue #592). The stop is a backstop, not a barrier: a refusal at the
  first init element comes, in practice, before the model's first turn; any other (`two init lines`,
  `a key named twice or in another case`) may come after the run made calls. `<X>` is one of Claude Code's
  own modes (`dontAsk`, `plan`, `auto`, `acceptEdits`, `bypassPermissions`) or a class: `missing` (no
  init element before the session's turn or the run's end, one without `permissionMode`, or a line
  over 4 MiB before it), `not a string`, `another mode` (a string Claude Code does not name, compared
  case and all), `two init lines` (two separate init elements, nothing else) or `a key named twice or
  in another case` (`type`, `subtype` or `permissionMode` named twice or in another case in any
  element, before, at or after the init element, issue #616). The preflight's
  verdict names the mode's sentence first and then every probe that did not fail. **A CLI change** in how
  it resolves the mode: read the new version's resolver for `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` (ADR 0040's
  issue #592 amendment says what 2.1.332 does). For a refusal at the first init element,
  nothing ran in practice, so nothing to rotate; for `two init lines`, `a key named twice or in another
  case`, or any refusal after the init element, read the run's transcript for tool calls before concluding
  nothing leaked.
- A verdict that holds `the judgement could not read the run` (after the mode's sentence when the
  mode is also refused): the judge met an error of its own that is no verdict, and failed closed
  rather than pass the run (ADR 0040, issue #813). No transcript draws it today, so it means the
  judge's code changed: report it as **a CLI change** would be.
- The record step (before the session) and the verify step (before the upload) bind the runner's
  install directory, the runner root, to the `Runner.Worker` that executes the step: the step shell's
  parent, or the first of its ancestors (ten at most) whose `/proc/<pid>/exe` ends in
  `/bin/Runner.Worker`, which must be in one of two places. Either
  `/home/runner/actions-runner/cached/<version>/bin/Runner.Worker` with `<version>` one directory, and
  the root is that `<version>` directory; or exactly
  `/home/runner/actions-runner/extracted/bin/Runner.Worker`, and the root is
  `/home/runner/actions-runner/extracted` (issue #1097: GitHub's hosted provisioning gives either
  layout on any image, ADR 0040's amendment of 2026-12-24). Either way no link may sit on the way from
  `/home/runner` down to the root. The other cached runner versions the hosted image keeps are ignored
  (issue #853). The steps then check each
  `externals/node*/bin/node` under the root and record the root and the nodes in
  `/srv/audit/node.paths` (ADR 0040, issue #847). Each refusal names its check. The record step names
  the paths it found or missed, with control characters shown as `?`; the verify step, after the
  session, names only counts and the paths `node.paths` records or paths built from them, never a path
  the session could have left, the externals link's text and target included, so read the tree's
  state from the counts and the recorded paths.
  From the record step: **before the session**, and **an image change**. From the verify step: the
  session changed the tree between the two steps, **a possible escape**. The lines:
  - `the runner root check found no Runner.Worker among the step's ancestor processes`: no ancestor of
    the step's shell, within ten, runs a `bin/Runner.Worker`, so the runner starts steps another way.
    `the runner root check found the step's Runner.Worker at <path>, want
    /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or
    /home/runner/actions-runner/extracted/bin/Runner.Worker` (the verify step's line says `found no
    executing Runner.Worker at /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one
    directory below cached, or /home/runner/actions-runner/extracted/bin/Runner.Worker, want the root
    /srv/audit/node.paths records: <R0>` and names no path it found): the image runs its worker from a
    third place (for one, `actions-runner/bin`, `actions-runner/<version>`, `extracted/<x>/bin`,
    `cached/bin`, `/home/runner/extracted` or a self-updated `bin.<version>`), a version directory
    named `.` or `..` or holding a control character, or a worker that is no regular file; a link at
    `actions-runner`, `cached`, `extracted` or the version directory also shows as this line, since
    `/proc/<pid>/exe` is already the worker's real path. `the
    runner root check found a link at <path>, on the path of the step's Runner.Worker` (the verify
    step's line names no path): one of those directories was swapped for a link after the worker's
    path was read. From the record step, each is **an image change** of its layout (no search, no pick
    of one root). From the verify step
    each also ends `the root /srv/audit/node.paths records: <R0>`. `the runner root check found a root
    other than the one /srv/audit/node.paths records, <R0>` (verify step): the worker that runs the
    verify step is not the one that ran the record step, or its directory moved.
  - `the link check found the externals link <R>/externals with the text <T>, resolving to <D>, want a
    link to the directory <R>/externals.<version> or to a root-owned directory below /opt/runner-cache/
    that neither group nor world can write, itself no link` (record step): `<R>/externals` is the one
    link the steps allow, in two layouts. The first is `<R>/externals.<version>` (`<version>` letters,
    digits, `.`, `_` and `-`, not dots alone), the runner's self-update (issue #867). The second is a
    directory below `/opt/runner-cache/`, the hosted image's own cache (issue #869), owned by root
    (uid 0) and writable by neither group nor world; `/opt/runner-cache` itself and a lookalike such as
    `/opt/runner-cache-evil` are refused. In both the target is a directory named directly by its text
    `<T>` (absolute, or relative to R, one trailing `/` allowed; a `./` prefix or a second `/` is
    refused), so a chain of links or a target that is itself a link is refused (ADR 0040). `<T>` is what
    `readlink` printed and `<D>` what `readlink -f` resolved, control characters and `%` as `?`. On a
    hosted runner it means the image lays its externals out differently again, or its cache directory
    lost its root owner or gained a group or world write bit: do not widen the rule by hand; report the
    line in issue #869 (or a new issue citing it), since the target it prints is what a follow-up
    decides on. Before the rule the record step prints `the externals target <D>: owner <uid>, mode
    <octal>` for a target that is a directory, so the line above shows with the owner and the mode it
    refused; an empty owner and mode mean `stat` could not read the target, which the rule refuses
    (fail closed). `the cache directory check found <A> with owner <uid> and mode <octal>, on the way
    from /opt down to the externals target <D>, want no link, root's ownership and no group or
    world write in each` (record step): the target passed the rule, but `/opt`, `/opt/runner-cache` or a
    directory `<A>` between it and the target is a link, not root's, group- or world-writable, or
    unreadable, so whoever can write it could swap the target (the check walks up to and including
    `/opt`, issue #882; the immutable step, which runs before it, makes the target and every
    directory up to `/opt/runner-cache` root's and go-w, and takes the group and world write bits off
    `/opt` too (issue #901), so `<A>` = `/opt` means something changed `/opt` after that step); each
    directory is read once, by one
    `stat -c '%u %a'`, and an empty owner and mode mean `stat` could not read it, which the check
    refuses (fail closed); report it as the line above. `the cache directory check found a directory between
    /opt and the externals directory below /opt/runner-cache/ under the root <R0>, want ...` (verify step): one of
    those directories changed after the record step; it names no path the session chose; **a possible
    escape**. Each node the record step accepts is printed on a plain line, `the runner node <N>:
    owner <uid> (<user>), mode <octal> (<symbolic>)`, which shows the layout the run saw. `the link
    check found the externals link <R0>/externals, want a link, named directly, to the directory
    <R0>/externals.<version> under the root /srv/audit/node.paths records or to a root-owned directory
    below /opt/runner-cache/ that neither group nor world can write` (verify step): the session changed
    the link or its target after the record step; the line names no path the session chose, so the
    link's text and target are not in the log. `the link check found an externals directory other than the one
    /srv/audit/node.paths records under the root <R0>` (verify step): the link now resolves to another
    directory than the record step digested, even one the rule allows, or a real directory stands in
    the link's place; treat either as the session tampering with the tree.
  - `the runner node check found no regular file at <E>/node24/bin/node` (`<E>` is `<R>/externals`, or
    the directory the externals link resolves to): the node the
    upload action runs on is missing, a link to nothing or no file. `the runner node check found <N>,
    which is no regular file`: a directory, a FIFO or a device in a node's place.
  - `the link check found a link at <path>, on the path of the runner node <N>` (any directory from
    `/home/runner` down to the node, or the node itself), `... beside the runner node <N>` (its `lib`
    or `lib/node`), or `... <N> is not its own real path`: node derives `$PREFIX` from its real path,
    so a link could put its global folders where no check reads. The `bin/npm`, `bin/npx` and
    `bin/corepack` links the runner release ships are never examined.
  - `the node global folder check found <P>/lib/node`: node's third global folder exists, from which
    node would load code no digest covers.
  - `the manifest check found no digest of the upload action's code under ...` (the line lists the
    action directory's entries) or `... of the runner node <N>`: `/srv/audit/actions.sha256` misses
    the action's code or a node the checks accepted.
  - `the node set check found <n> runner nodes where /srv/audit/node.paths records <m>` (verify step):
    a node was added, removed or renamed between the two steps (equal counts mean one was renamed or
    swapped). The line names no node, since the found ones may be the session's.
  - `the node set check could not read /srv/audit/node.paths` (verify step): as the tree line below.
- `the upload action's code is not the code the job recorded before the model session: see runbook
  step 10`: a file of the upload action or a node binary changed, or went missing, between the step
  before the session and the upload, and the upload did not run: **a possible escape**; read the step's
  `sha256sum` lines for the files that differ. What the two steps check: a
  file changed or removed, by its digest; an entry of the action's tree added, removed or retyped, by
  the sorted entry list (next entry); and no `node_modules` directory on the action's path or in node's
  global folders (the entry after it). The verify step stops its `sha256sum --check` after 60 seconds
  (`/usr/bin/timeout --kill-after=5 60`, which kills it 5 seconds later if it ignores the stop), so a
  file whose read stalls (a FIFO swapped in after the tree compare) ends on this line within 65
  seconds, never on the step's own timeout.
- `the upload action's tree is not the tree the job recorded before the model session: see runbook
  step 10`: the action's tree under `/home/runner/work/_actions/actions/upload-artifact` gained, lost
  or retyped an entry (a file added, a directory, a link or a FIFO in a file's place) since the step
  before the session, and the upload did not run. (The record step refuses any link in the tree, so
  there is no recorded link the session could point elsewhere.) The step compares
  the tree, which reads no file's bytes, before the digests, so this line can come where the digests
  too would differ. Both steps list the entries NUL-terminated and sorted with `sort -z`, so a name or
  a link target holding a newline cannot pass for two recorded entries. **A possible escape.** The step lists the tree
  through one pipe into `cmp`, so a tree it could not list (a directory the session made unreadable)
  ends on this line too. The verify step sends its `find`s' own messages to `/dev/null`, since they
  would name a path the session chose, so the refusal line alone names the check, with no `find` line
  above it; treat it the same way.
- `the upload action's tree check found a link at <paths>: see runbook step 10`: in the step before
  the session (the record step), the upload action's tree under
  `/home/runner/work/_actions/actions/upload-artifact` holds a symlink (control characters in its path
  shown as `?`). The pinned action ships none; the step refuses every link, since a blank separates an
  entry's path from its link target in the recorded list and two links could print the same entry.
  **Before the session.** A new action version (a Renovate bump of
  `actions/upload-artifact`) that ships a link fails every run: report it, and do not work around it
  (no exception for the link, no change to the list's format) without a reviewed change to the step,
  `check.AuditWorkflow` and ADR 0040, through a pull request.
- `a node_modules directory is on the upload action's path or in the runner's global folders: see
  runbook step 10`: a `node_modules` directory sits between the action's directory and `/`, or
  `/home/runner/.node_modules` or `/home/runner/.node_libraries` exists, and node would load code from
  it that no digest covers (node's third folder, `lib/node`, has its own line above). From the record
  step, the runner image ships one: **before the session**, **an image change**. From the verify step,
  the session made it: **a possible escape**.
- `the upload action's tree could not be read: see runbook step 10`: in the step before the session, a
  search of the action's tree or of `/home/runner` for the runner root met a directory it could not
  read, or `sha256sum` a file it could not read. The runner image changed its
  permissions under `/home/runner`: the step's log names the path above the line; **before the
  session**. Report it; if the path is no part of the runner's install, narrowing the search is
  a change to the step and to `check.AuditWorkflow`, through a pull request. In the verify step,
  `the runner root check could not read /home/runner` means its search met a directory it could not
  read after the session ran: **a possible escape**.
- The immutability check (issue #863, ADR 0040). The step `Make the upload action's tree and the
  runner's node immutable` runs after the checkout copy and **before the record step**: the hosted image
  leaves `/opt/runner-cache` and its externals target owned by the runner's user and mode 777, which the
  record step refuses. It binds the runner root and resolves the externals directory itself, as the record
  step does (node.paths does not exist yet), and in the cache layout gives the externals target and
  every directory above it up to and including `/opt/runner-cache` to `root:root` without group or
  world write (each directory alone, never `-R`, `chown -h`, each read again after its `chmod`), after
  taking the group and world write bits off `/opt` itself (`chmod go-w`, no `chown`; the hosted image
  ships `/opt` root's with mode 777, issue #901) and reading it again; it
  gives the upload action's tree and each node's directory to `root:root` with no write bit, still
  readable and searchable by group and world (`chmod -R a-w,go+rX`), and sets the immutable flag (`chattr
  +i`) on `/home/runner/work`, `_actions`, `_actions/actions`, `upload-artifact`, the externals
  directory, the runner root, the directory above it (`cached`) and `/home/runner/actions-runner`. In
  the extracted layout (issue #1097) the root is `/home/runner/actions-runner/extracted`, whose parent
  is `/home/runner/actions-runner` itself, so the list is the externals directory, the root and
  `/home/runner/actions-runner`, each once: seven directories, not eight.
  On every bump of `actions/upload-artifact`, re-check that it still runs no `post:` step: a post step
  would run from the immutable tree after the session (ADR 0040). A working run's log shows:
  - in the immutable step, on the hosted image's cache layout, one line per cache directory, `the
    root-owned directory <D>: owner 0 (root), mode <octal> (<symbolic>)` with no `w` for group or
    world, for `/opt` (first, `mode 755` where the image shipped 777), `/opt/runner-cache/externals`
    and `/opt/runner-cache`; then, in the record step, `the externals target /opt/runner-cache/externals:
    owner 0, mode 755` (or another mode without `022`). In the extracted layout `externals` is a plain
    directory, so neither line appears: the immutable step's `the immutable directory
    /home/runner/actions-runner/extracted/externals: owner 1001 (runner), mode 755 (drwxr-xr-x), flags
    ...i...` gives its owner and mode, and the record step's `the runner node ...` lines its nodes (ADR
    0040, issue #578);
  - in the immutable step, one line per tree, `the immutable tree <T>: owner 0 (root), mode <octal>
    (<symbolic>)` with no `w` in the symbolic mode, for `/home/runner/work/_actions/actions/upload-artifact`
    and each `.../externals/node*` directory, and one line per directory, `the immutable directory <D>:
    owner ..., mode ..., flags <flags>` with an `i` in `<flags>` (`----i---------e-------` or the like),
    for the eight directories above (seven in the extracted layout);
  - in the verify step, the same `the immutable tree ...` and `the immutable directory ..., flags ...i...`
    lines, and no `::error` line;
  - the upload step uploading the model's ciphertext, the post-job and `Complete job` steps finishing,
    and the job and the run completing (step 8's checks then apply).

  What a failure means:
  - `the immutability check could not make <T> root-owned`, `... read-only`, `... could not set the i
    flag on <D>` or `... could not read the flags of <D>` (immutable step): `chown`, `chmod`, `chattr` or
    `lsattr` failed, **before the session**. The filesystem may not
    carry the flag (`Operation not supported`), or `/usr/bin/chattr` or `/usr/bin/lsattr` is missing from
    the image (e2fsprogs). `the immutability check could not take the group and world write bits off
    <D>` is the same for a cache directory's `chmod go-w`, and `... could not take the group and world
    write bits off /opt` for `/opt`'s; `... found /opt with owner <uid> and mode <octal>, the directory
    the cache chain it locks hangs from, still a link, not root's or writable by group or world after
    the step took the write bits off, ...` means its `chmod go-w` left `/opt` as it was or it was
    swapped while the step ran: keep the log and report it. `the immutability check found no
    Runner.Worker ...`, `... found the step's Runner.Worker at <W>, want
    /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or
    /home/runner/actions-runner/extracted/bin/Runner.Worker`, `... found a link at <P>,
    on the path of the step's Runner.Worker`, `... found the externals link <R>/externals with the text
    <X>, resolving to <D>, want ...` (also a chain of links, whose text names another path than
    `<D>`), `... found /opt with owner <uid> and mode <octal>, the directory the cache chain it locks
    hangs from, want no link, root's ownership and a mode it reads as octal, before it takes the group
    and world write bits off` (cache layout only: `/opt` is a link, not root's or of a mode `stat`
    could not read; its write bits alone are no refusal here, the step takes them off later), `...
    found no regular file at <E>/node24/bin/node, the node the upload action runs on`, `... found <N>,
    which is no regular file, want each runner node a regular file` (a `<N>` ending in
    `node*/bin/node` means the externals directory holds no node) or `... found <T> a link or no
    directory, want the tree it locks a directory, itself no link` (the upload action's tree or a
    `node*` directory is a link or missing): the step's own checks refused the runner's layout before
    any `sudo` call, so nothing changed, as the record step's runner root, link, cache directory and
    node lines would; read them as those lines above. `... found a link at <D>, on the way from the
    externals target ...` (before the directory's `chown`) and `... found <D> a link or no directory after
    it made it root-owned, want the directory it locked` (after its `chmod`): a cache directory was
    swapped for a link while the step ran, which only a race can do, since every one comes out of
    `readlink -f`; **before the session**, but something on the runner is changing
    `/opt/runner-cache` before the session: keep the log and report it. Report any of these with the log;
    do not drop the step.
  - `Operation not permitted` (or `Read-only file system`, `Permission denied`) from a later step, from
    the upload, or from the job's post steps or `Complete job` cleanup, naming a path under one of the
    eight directories, such as a new entry directly in `/home/runner/work` or
    `/home/runner/actions-runner` (the existing `_temp`, workspace and `_diag` directories below them
    stay writable): the runner itself writes there during or after the job, which the flag now
    forbids. This is the risk issue #863's "First" item names; nothing in the session caused it, so
    nothing to rotate. Report it with the path and the step: the fix is a reviewed change to the step,
    `check.AuditWorkflow` and ADR 0040 (a narrower set of directories), never a `chattr -i` added to a
    later step, which `check.AuditWorkflow` refuses.
  - `the immutability check found <entries> in the tree <T>, want root:root with no write bit on every
    entry` (verify step): an entry of a tree is not `root:root`, or an entry other than a link has a
    write bit, after the session ran (each entry as `<user>:<group> <mode> <path>`, control characters
    and `%` as `?`). `the immutability check found the flags <flags> on <D>, want the i flag the step
    before the model session set` (verify step): a directory lost its flag, or `lsattr` could not read
    it (empty flags). `the immutability check could not read the tree <T>` (verify step): its `find`
    failed. First rule out the benign cause of the owner refusal: if every offender is a link the
    image ships beside `nodeN/bin/node` (`npm`, `npx`, `corepack`) with another owner, the immutable
    step's `chown` did not reach it, which is a reviewed change to that step, nothing to rotate; report
    it with the log. Otherwise, since sudo was gone by then, each means something with root's rights
    changed the tree, or the flag, during the session: **a possible escape**.
- `the runner could not be hardened: see runbook step 10`: stopping or disabling Docker, removing the
  stale socket file `/var/run/docker.sock` or removing `/etc/sudoers.d/runner` failed; `sudo still
  works`, `the Docker socket is still there` and `the audit directory's owners or modes are not as laid
  out` name what is still as it was. The step removes the socket file that stopping `docker.socket`
  leaves behind before it removes the sudo rule (issue #574), so `the Docker socket is still there`
  means the file survived that removal, or something recreated it. `Docker is still running` means
  `systemctl is-active` still reports `docker.service` or `docker.socket` active after the stop and the
  disable succeeded: since the step removes the socket file itself, the file's absence does not show the
  daemon stopped. Check, on a runner of the same image, `systemctl status docker.service docker.socket`
  and `systemctl list-dependencies --reverse docker.service` for a unit that starts Docker again:
  **an image change**.
- After a rotation and its test run: see [step 10's check](dev-environment.md#10-renew-and-rotate).

## Step 11: the error lines

What the errors that point at [step 11](dev-environment.md#11-recover-a-failed-run) mean, and what to do
before the new run.

### The mint, the drafts and the job's tools

- The publish job failed at `Mint the audit App's token` with `The permissions requested are not granted
  to this installation` (issue #632): the step asked for a permission the App does not hold. The step asks
  for exactly `permission-contents`, `permission-pull-requests`, `permission-issues` and
  `permission-repository-advisories`, each `write` (ADR 0040's amendment of issues #986 and #1014), all of
  which the App's grants ([The audit App](#the-audit-app-and-the-secrets-reader-app)) hold, and
  `test/architecture` refuses any other `permission-*` input on it. Check the App's grants
  ([1. Create the audit App](dev-environment.md#1-create-the-audit-app)), then start the new run. A run that
  fails there with another error, such as a wrong client ID or key, is step 10's key rotation.
- The first step of each job checks the GNU coreutils its steps run (issue #577, ADR 0040): on
  `ubuntu-26.04` the bare `/usr/bin/<tool>` is uutils' for every tool but `cp`, `rm` and `true`, so every
  step calls GNU's `/usr/bin/gnu<tool>` (those three included), and the check holds each of those paths to
  the `gnu-coreutils` package; the model job's list includes `ln`, which the AppArmor step's disable link
  runs. Its errors, titled after the job and
  each `see runbook step 11`: `/usr/bin/gnureadlink is not GNU coreutils'` (the check's own tool, read
  first), `/usr/bin/gnu<tool> is not its own path` (a link, so perhaps to uutils' multicall binary) and
  `/usr/bin/gnu<tool> is not GNU coreutils'` (its `--version` names another project); a `dpkg-query` line
  that fails stops the step with no message of its own, and means the file belongs to no package or to
  another than `gnu-coreutils`. **Before the session** and **an image change**
  ([step 10's answers](#step-10-the-error-lines)): on a runner of the same image, `dpkg -L gnu-coreutils`
  and `ls -l /usr/bin/gnu*` show what it holds now, against ADR 0040's list for the job.
- In the model job's `Install the pinned tools` step, a failed line
  `[ "$(/usr/bin/dpkg-query -W -f='${Version}' bubblewrap)" = "${BUBBLEWRAP_VERSION}" ]`, or its twin for
  `socat` and `SOCAT_VERSION`, stops the step under `set -e` with no message of its own: `dpkg -i` installed
  the pinned `.deb`, yet dpkg reports another version (a held or newer package the image ships): **an image
  change**, against the pin and ADR 0040's amendment of 2026-12-24 (its section 3).
- A download step's error `<tool>'s checksum differs from its pin: see runbook step 11` (titled `Audit
  checks`, `Audit model` or `Audit publish`, after the job whose download step it is) means the file
  downloaded is not the one the workflow's `<TOOL>_SHA256` pin names: the step stopped before unpacking or
  installing it, and no later step ran. Do not start the new run at once. Compare the pin with the
  checksum file the tool's release publishes for the pinned version:

  ```bash
  # Mac (admin): the workflow's pin for the tool the error names, e.g. GITLEAKS
  grep -n -A3 'GITLEAKS_VERSION:' .github/workflows/scheduled-security-audit.yml
  # PASS: the version line, its digestVersion= comment naming the same version, and a 64-hex SHA-256
  # FAIL: a digestVersion= other than the version (a hand edit or a half-applied bump): fix it through a pull request
  ```

  If the pin matches the release's checksum file, the release asset changed under the same version: a
  supply-chain finding, not a run to repeat; report it and do not raise the pin by hand. If the pin does not
  match, the pin is wrong: fix it through a pull request to `main` (Renovate moves a version and its digest
  in one PR, CLAUDE.md rule 7), then start the new run.
- `govulncheck could not be installed within 3 minutes: see runbook step 11` (`Audit checks`) is a stalled
  module proxy or Go toolchain fetch: start the new run once, and if it stalls again, check the Go module
  proxy's and the toolchain download's status before a third.
- `the Claude Code CLI did not install: see runbook step 11` (`Audit model`): the model job's install step
  checks the Claude Code CLI's tarball itself (`.github/scripts/install-claude-code.sh`); its own error is
  titled `Claude Code CLI` and names no runbook step, so the workflow adds this line below it. Read the
  script's line above it: `the downloaded tarball does not match the pinned sha512 integrity` is the
  checksum item above, for the pin in `.github/claude-code.yaml` (`ci/claudecodepin` checks it against the
  registry); `... exists on this runner; its managed policy would apply ...` is a managed-settings file on
  the runner image, as step 10's `refused: a Claude Code managed-settings path exists`. With neither line
  above it, read the step's log: an `install-claude-code: ... is not ...` line is a malformed value in
  `.github/claude-code.yaml`, to fix through a pull request; an error of `npm pack` is the download itself
  (no network, no answer from the registry): start the new run.

### The cosign pin check

The audit's cosign is trusted because its SHA-256 is `COSIGN_SHA256` (issue #943, ADR 0040's amendment of
2026-12-11), so `.github/workflows/cosign-pin.yml` (job **Verify the cosign pin**) checks that pin on a push
to `main` that changes it, weekly, and on every pull request, where it reports on every one but checks only
when the pull request touches the audit's workflow, `cosign-pin.yml` or the decision script
`.github/scripts/pin-paths-changed.sh` (issue #1011; the OpenTofu pin and provider lock checks of
`infra-tools.yml` decide the same way for `infra/`, `dev/tofu.sh`, `dev/infra-lock-compare.sh` and their
workflow). It reads `COSIGN_VERSION` and `COSIGN_SHA256` from the audit's workflow, verifies the release's
`cosign_checksums.txt` with its Sigstore bundle against cosign's signing identity (with the installer's
default cosign, v3.1.5 at installer v4.1.4, never the binary under test), requires that file's
line for `cosign-linux-amd64` to equal the pin, downloads the asset and checks its digest and GitHub's
release attestation (`gh release verify-asset`). A red run means the pin is not what cosign signed: compare
`COSIGN_SHA256` with the `cosign-linux-amd64` line of the signed `cosign_checksums.txt` of
`COSIGN_VERSION`, and move the version and its digest together through a Renovate PR, never one without the
other and never by hand (CLAUDE.md rule 7). If the pin matches the signed file and the check still fails on
the asset, the asset changed under the tag: report it as a supply-chain finding. It is a required check
of `Protect main` ([Rulesets](#rulesets)).

### go.mod's Go

Three `Audit checks` errors hold the checks job to go.mod's Go, which its install step fetched (issue
#944, ADR 0040's amendment of 2026-12-11). Each means the run would have scanned with another Go, and
row 3 would have written no verdict:

- `the go on PATH is not go.mod's go<version>: see runbook step 11` (the download step): the toolchain
  the govulncheck install fetched for go.mod's go line does not report that version, so it is not put
  first on PATH. Without it, the runner image's own Go, older than go.mod's, would be first on PATH for
  the rest of the job. Read the step's log for the `go install` and the `go env GOROOT` lines; a
  toolchain fetch that failed or was cut short is a network fault: start the new run once. If it fails
  again, compare go.mod's go line with the Go releases at `https://go.dev/dl/`: a go line naming a
  release that does not exist is fixed through a pull request.
- `govulncheck could not load the checkout's packages with go.mod's Go: see runbook step 11` (the
  module-download step's self-test, the source scan's own command run once before row 3): govulncheck
  failed to load or type-check the module. The job stops at this step, so the encrypt and upload steps
  are skipped and no checks result exists: this `::error` line is the whole report, and govulncheck's
  stderr stays on the runner, never in the log or an artifact. Reproduce it on your machine with the
  same command on main, `GOFLAGS=-mod=readonly GOPROXY=off govulncheck -format json ./... > /dev/null`,
  with go.mod's Go. Errors naming the standard library (`undefined:`, `requires go1.<n>`) mean
  govulncheck loaded it with an older Go than go.mod's: check that no step before this one changes
  `PATH` or `GOTOOLCHAIN`. Any other error is the module's own (a build error on main, a module missing
  from the download): fix it through a pull request, then start a new `workflow_dispatch` run.
- `the GO111MODULE=off probe reports another Go than go.mod's go1.<minor>: see runbook step 11` (same
  step): the step runs the probe go/packages (x/tools, which govulncheck loads the module with) makes, a
  `go list` with `GO111MODULE=off`, which switches no toolchain, and its release tags do not end with
  go.mod's language version. A Go older than go.mod's is first on `PATH`, so a later scan would type-check
  go.mod's standard library as that Go's. Check, as above, that no step changes `PATH` or `GOTOOLCHAIN`,
  and that the runner image has not moved a Go of its own in front of the toolchain's directory; fix the
  workflow through a pull request, never by naming a Go version in it (ADR 0040, issue #658).

### The artifacts and the archives

Two more errors point here, each naming its job: `the run's artifacts are unexpected: see runbook step
11` (`Audit model` or `Audit publish`) is the artifact check's refusal, the first item of
[the publish job's summary line](#the-publish-jobs-summary-line); `the publish
was refused: see runbook step 11` (`Audit publish`) means the publish program failed, and its own summary
line, just above, is one of the items of that section.

One error of the publish job's own steps is no exit code of the publish program: `the tool outputs hold
an entry outside the nine tool outputs or one that is no regular file: see runbook step 11` (`Audit
publish`) fails the `Decrypt the tool outputs` step with exit 1, before anything is unpacked and before
the publish program runs. The decrypted `checks-publish` archive lists a member that is no regular file (a
directory, a link or any other type), or a path that is not one of the nine tool outputs or
`binary-vulnerabilities/<name>.json` (a `..` or an absolute path included). The checks job's archive step
names only those regular files, so the archive did not come from it as it stands: report it, since a
forged archive means code ran in the checks job, and start the new run only once that is understood. The
same step also fails with exit 1 and no `::error` line when `grep` itself fails (exit 2) on either
listing: read the step's log and start the new run.

The model job's `Decrypt the checks' results into the audit directory` step fails the same way: `the
checks' results hold an entry outside results/ or one that is no file or directory: see runbook step 11`
(`Audit model`), with exit 1 and before root unpacks anything, when the decrypted `checks-result` archive
lists a member that is neither a regular file nor a directory, a path outside `results/`, or a `..`
element. The checks job writes no such member: report it as above. Exit 1 with no `::error` line is a
`grep` that could not read a listing (exit 2): read the step's log and start the new run.

### The publish job's summary line

The publish job's summary line names the class of a failure and the check that failed, in fixed words,
never a value or its detail: `<class line>: <check>: see runbook` (ADR 0040, "Exit codes and the summary
line"; issue #640). The class decides what to do, below; the check, listed after the classes, says where
to look. A line with no check between the class and `see runbook` (e.g. `configuration invalid: see
runbook`) is a refusal no check names, an internal invariant of the program (an advisory write that is
neither a creation nor an update, a previous report's read error outside the three it names): read the
class's item, start the new run, and report it if it repeats, since the program needs a fix. A refusal
line may say that a private finding exists (the private-state checks, `a private finding could not be
filed as a draft`, `publish refused: an advisory`), never how many there are or what kind: the same
disclosure a published run's `private findings: handled privately` makes (ADR 0040). What to do for each
class, before the new run:

- `artifacts: unexpected: see runbook step 11` (the artifact check of the model or the publish job):
  exit 3 of the artifact check, not the core's outcome 3 (`result refused`, below). The check refuses
  five things: an artifact the job does not expect, a name twice, an expected artifact missing, an
  expired one, and a total above the listed count (a second page: more than 100 artifacts). Read the
  run's artifact list
  (`gh api repos/timothymamo/shift2eu/actions/runs/<run_id>/artifacts --jq '[.artifacts[] | [.name, .expired]]'`);
  do not download an unexpected one. Check: the new run's list is exactly `checks-result` and
  `checks-publish` at the model job's check, and `checks-result`, `model-result` and `checks-publish` at
  the publish job's (issue #1044). The download steps' own refusals, `<artifact> has no artifact ID and
  SHA-256 digest` and `<artifact> holds more than its ciphertext`, name the artifact (`checks-result`,
  `model-result` or `checks-publish`): the artifact check's file or the artifact itself is not what the
  check accepted; start the new run, and if it repeats read the run's artifact list as above.
- `result refused: <check>: see runbook` (exit 3): the model's result did not decrypt or broke the
  schema, what it holds could not be published as it stands (the private state or a draft advisory it
  leads to), or the release tag or image digest it named did not check out against GitHub. Start the new
  run; if it repeats, read the model job's preflight line and the skill before changing anything. A release
  published or marked latest while the run was under way fails it this way too (the result names the
  release the checks job read, no longer the latest; ADR 0040, The workflow): the new run audits the new
  release.
- `publish refused: <check>: see runbook` (exit 4): a text about to be published did not pass the scans;
  the check names which text. Nothing was published. The line does not say which of three causes it was:
  (1) a scan found a token, a key or an encoded run; (2) the text held gitleaks' inline allow comment,
  which the program refuses before gitleaks runs, in any letter case; (3) gitleaks did not start or did
  not finish within its deadline (2 minutes when unset). Look for (3) first, then (2): a publish step that
  ran for about a scan deadline or longer, or a gitleaks binary missing at the path its flag names on the
  runner, points to (3); fix that and start the new run. For (2), start the new run once: the model writes
  the texts afresh, and a refusal that repeats with no sign of (3) is treated as (1). A real hit (1), or a
  refusal neither (2) nor (3) explains, is a possible leak: rotate per step 10 (the safe default), then
  start the new run. Text of yours in a draft's description that the token scan hits (a pasted example
  token, say) makes every later run that marks the draft not reproduced fail with `publish refused: an
  advisory: see runbook` (exit 4) until you remove it.
- `private findings not filed: see runbook` (exit 5): GitHub refused the run's first advisory write, a
  creation, so nothing was filed; the report says "private findings: not filed" and the private findings
  were written nowhere. Repeat [step 3's advisory check](dev-environment.md#3-create-the-security-label-and-confirm-advisory-creation),
  then start the new run. The report and the issues were published, no advisory call followed the refused
  creation, and the job fails so the run is never green. A 422 can also mean GitHub found a valid
  finding's body invalid (too long, say): if step 3's check passes, that is the residual risk the ADR
  names. A creation refused after an earlier advisory write of the run is `GitHub call failed` (exit 8)
  instead, before the report: that run's earlier drafts stand, and the next run's listing reconciles them.
- `publish refused: duplicate draft advisories: see runbook step 11` (exit 6): the publish job found two
  App-authored draft advisories with one fingerprint. Read both drafts, close the duplicate (keep the older
  one), then start the new run. The closed duplicate does not count as a dismissal: the kept draft takes
  precedence over it while the draft is open.
- `previous report unreadable: <check>: see runbook` (exit 7) has **two causes**, which the check tells
  apart: (1) the newest report in `docs/security/audits/` is unreadable as the publish script renders
  one (a hand edit, a merge that changed a table, a cell outside printable ASCII); (2) the newest report
  is dated **after the run**, or on the run's own date with a run ID **not below the run's own** (a
  hand-made report, or a later run's report merged first). Check: list the directory
  (`ls docs/security/audits/` on `main`) and compare the newest name's date and run ID with the failed
  run's; for (1), diff the newest report against what the publish script wrote in its PR. Fix it through
  a pull request to `main` (for (2), rename or remove the misdated report), then start the new run.
- `GitHub call failed: <check>: see runbook` (exit 8): a GitHub call failed or answered unexpectedly; the
  check names the call by what it does (a write that
  answered anything but 2xx or ran past its deadline included: no write is retried). Check GitHub's
  status. Then first look for this run's `security-audit/<date>-<run_id>` branch and pull request. If
  the report PR is open (an issue write failed after it), review it and merge or close it: the next run
  files the remaining issues of the previous report, since the bot-issue listing matches those already
  filed, a timed-out issue that GitHub applied included. If only the branch exists (a `POST git/refs`
  that timed out but succeeded), delete it, then start the new run. A branch created between the lookup
  and the ref write answers 422 and lands here as well (no write is lost: refs are never forced). A
  refused advisory creation after an earlier advisory write of the run ends here too, the likely case
  being an App that can still update its drafts but can no longer create one: that run's earlier drafts
  stand, and before the next run repeat step 3's advisory check to confirm the App's advisory
  permission.
- `configuration invalid: <check>: see runbook` (exit 9): a variable, flag or secret of the publish step is
  missing or malformed (a `GITHUB_SHA` that is not 40 lowercase hex, an `AUDIT_FINGERPRINT_KEY` unset or
  shorter than 32 bytes, and, for `image` and `publish`, a `GITHUB_SERVER_URL` other than exactly
  `https://github.com` included), or a secret that must not be in the step is set there; the program was
  started with a bad or unknown flag or subcommand; or `GITHUB_STEP_SUMMARY` is unset, not an absolute
  path or cannot be opened. Compare the environment's secrets and variables with
  [the audit's environment](#the-scheduled-audits-environment), and the step's
  command line with the workflow on `main`. An exit 9 after a `publish` step whose summary write or close
  failed after the writes (a rare case, e.g. a full runner disk) may follow a published report: look for
  the run's `security-audit/<date>-<run_id>` branch and pull request first, as on the exit-8 line.
- `publish failed: see runbook` (exit 1): any other failure, among them two the publish program refuses
  before it makes any ref or pull request: an existing `security-audit/<date>-<run_id>` branch (the
  branch lookup answered 200; nothing was written: delete the branch as step 11 says), an audited commit
  that is not main's head or an ancestor of it (the compare of the audited commit with main's head as read
  at publish time; nothing was written), and a report commit whose compare with main's head is not one
  commit ahead of it and none behind, on main's head as its merge base, with exactly one added file, the
  run's report (the blob, tree and commit were written, but no ref and no pull request were made; the
  commit object is unreferenced and GitHub collects it). The report commit's parent is main's head at
  publish time, not the audited commit, which the report and its commit message name (ADR 0040's
  amendment of issues #986 and #1014). Start the new run; if it repeats, the publish program needs a fix
  through a pull request.

### The checks

The checks, by class line and exit code, each with its fix (`ci/auditpublish/internal/publish/check.go`
holds the list; no other words can appear; ADR 0040 records the runs whose lines named no check).

`configuration invalid` (exit 9):

- `a secret that must not be in this step is set`: remove the App key, an age key or the Claude Code token from the step's `env:`.
- `the step summary not appendable`: `GITHUB_STEP_SUMMARY` unset, relative or unwritable; check the runner and its disk.
- `a bad flag or subcommand`: compare the step's command line with the workflow on `main`.
- `GH_TOKEN unset or empty`: check the step's `GH_TOKEN:` line and, for publish, the App token step's output.
- `GITHUB_SERVER_URL not github.com over https` / `GITHUB_SERVER_URL not an https URL with a host name`: the run is not on github.com; run it there.
- `GITHUB_SHA not 40 lowercase hex`: the run's commit variable is overridden; remove the override.
- `GITHUB_REPOSITORY not owner/name` / `GITHUB_REPOSITORY holds a dot segment`: the repository variable is overridden; remove the override.
- `GITHUB_RUN_ID not a decimal of up to 20 digits`: the run ID variable is overridden; remove the override.
- `the run's date not a real YYYY-MM-DD`: the runner's clock; start the new run.
- `the commit argument not 40 lowercase hex` / `the scope's commit not 40 lowercase hex`: as `GITHUB_SHA`.
- `the scope's base set by a writing client's caller or not 40 lowercase hex with its commit`: the program itself (only the report's publish binds main's head as the base, while it runs; no flag sets it); it needs a fix through a pull request.
- `a publish scope without its commit`: as `GITHUB_SHA`; the program needs a fix if `GITHUB_SHA` is set.
- `AUDIT_FINGERPRINT_KEY unset or shorter than 32 bytes`: set the secret (`openssl rand -hex 32`).
- `the gh path not absolute` / `the gh path names no file`: the `-gh` flag; check `gh` is at that path on the runner.
- `the gitleaks path not absolute and clean`: the `-gitleaks` flag; compare with the workflow on `main`.
- `the temporary directory not absolute or no directory`: the `-tmp` flag; it must be `"${RUNNER_TEMP}"`.
- `the result's path not absolute and clean`: the `-result` flag; it must be `"${RUNNER_TEMP}/result.json"`.
- `the reports directory not absolute and clean` / `the reports directory no directory` / `the reports directory not listable`: the `-reports` flag; it must be `"${GITHUB_WORKSPACE}/docs/security/audits"` and the checkout must hold it.
- `gh's configuration directory not made` / `gh's configuration directory not removed` / `gitleaks' home directory not made` / `gitleaks' home directory not removed`: the runner's temporary directory (full disk, permissions); start the new run.
- `the artifact's directory not absolute` / `the artifact file not created`: the artifact step's `-tmp`; an `artifact.json` left there from an earlier step of the job is refused, never overwritten.
- `the job neither model nor publish`, `a negative timeout`, `no open client`, `no open scanner`, `the run is not the client's`: the program itself; it needs a fix through a pull request.

`result refused` (exit 3):

- `the result does not match the schema`: the model's result; start the new run, and read the model job's preflight line if it repeats.
- `the result not one regular file under the cap`: the decrypt step's output; start the new run.
- `the private state none of the three` / `the private state none, but a finding is private` / `the private state set, but no finding is private`: an internal invariant of the program's placement of the result's findings, which a result that matches the schema should never trip; start the new run, and report it if it appears, since the program needs a fix.
- `a private finding could not be filed as a draft`: the one phrase of six checks, so the public log never says which one or how many private findings there are. Its causes: two private findings of the result with one fingerprint (start the new run: the model writes the result afresh); and five internal invariants a valid result should never trip, report any of them: the draft rendered for a finding that is not private, with a fingerprint that is none or a status not new, open or regressed (`RenderAdvisory`), and the not-reproduced status set on an existing draft with a status none of the four or a description without a status line (`SetAdvisoryStatus`, called only after the draft's status line was read and with the constant not-reproduced status, so it cannot fire as the program stands).
- `the release tag not vX.Y.Z` / `no release of the tag` / `no latest release` / `the tag not the latest release's`: the release the result names; see the item above on a release published while the run was under way.
- `the image digest not sha256 with 64 lowercase hex` / `no attestation of the digest` / `no provenance attestation names the digest`: the image check; confirm the release's attestation (`gh attestation verify`), then start the new run.
- `a tool rule its tool did not report for its file`: a finding of a tool's check (`workflows`, `scorecard`, `scorecard-admin`, `dependencies`, `binary-vulnerabilities`, `image-scan`, `history-secrets`) carries a rule its tool's own output in the checks' results does not report for its file, commit or check, or that tool's output is missing or no JSON (issue #1044, ADR 0040). The model's result, or a prompt injection through a reviewed file; start the new run, and if it repeats read the checks job's log of its tool steps (the tool outputs themselves travel only in the encrypted `checks-publish` artifact, never downloaded to read). A tool whose JSON changed shape after a version bump refuses every finding of its check: compare the output with the shapes ADR 0040's #1044 amendment names.
- `a tool output not one regular file under the cap`: the decrypted `checks-publish` archive holds a tool output that is a link, a directory or any other non-regular file, one over 16 MiB, or a `binary-vulnerabilities/` folder of more than 64 entries (stray files and directories count too); the checks job's archive step; start the new run.

`publish refused` (exit 4): `the report`, `an issue`, `an advisory`: the text the scan refused, or the text whose gitleaks run did not start, timed out or did not finish, causes (1) to (3) of the item above; `the report's model fields`: a 40-hex run in a model field that is no commit of the repository, cause (1).

`previous report unreadable` (exit 7):

- `the newest report not as the core renders one` / `the previous report not read by the core`: cause (1).
- `the previous report dated after the run` / `the previous report not before the run`: cause (2).
- `the previous report's fingerprint not a fingerprint` / `... severity outside the public severities` / `... category outside the public categories` / `... status not new or open`: a findings row edited by hand, cause (1).
- `the newest report not a regular file` / `the newest report over the cap` / `the newest report not readable`: the newest name in `docs/security/audits/` is a link or no file, over 8 MiB, or unreadable in the checkout; fix it through a pull request.

`GitHub call failed` (exit 8), the call by what it does, each as the item above:
`listing the audit issues`, `creating the audit issue`, `listing the audit advisories`, `creating an advisory`, `updating an advisory`, `reading the tag's release`, `reading the latest release`, `listing the image's attestations`, `listing the run's artifacts`, `looking up the commit's runs`, `reading the report's branch`, `reading main's head`, `comparing the audited commit with main's head`, `reading main's head commit`, `writing the report's blob`, `writing the report's tree`, `writing the report's commit`, `comparing main's head with the report's`, `writing the report's branch`, `writing the report's branch as main moved`, `opening the report's pull request`. gh's own failure (its path, the runner's network, a call past its deadline) is named by the call it failed, and a gh failure outside any named call prints the class's line alone, `GitHub call failed: see runbook`.
`writing the report's branch as main moved` is the race of ADR 0040's amendment of issues #986 and #1014: the ref write was refused and main's head had moved since the program read it, a few seconds earlier. Nothing was referenced (no ref, no pull request; the written objects are unreferenced and GitHub collects them); the fix is to dispatch the run again. A refusal with main unmoved keeps `writing the report's branch`.

### The image subcommand

The image subcommand (`auditpublish image`, its own step before `publish`, with the job's `github.token`
and `attestations: read`) prints one of these lines:

- `image digest: as expected` (exit 0): the result's tag is a release, and its image digest is empty or
  this repository's attestation listing for it holds an inline in-toto v1 statement of SLSA provenance
  whose subject digest is the digest and whose workflow is `.github/workflows/release.yml` of this
  repository at `refs/tags/<tag>`. The check reads the statement only, not its signature.
- `result refused: <check>: see runbook` (exit 3): the tag names no release, or the digest has no such
  statement (an attestation that carries only a `bundle_url`, no inline bundle, counts as none). Treat it
  as the `result refused` line above.
- `GitHub call failed: <check>: see runbook` (exit 8), `configuration invalid: <check>: see runbook` (exit 9) and
  `publish failed: see runbook` (exit 1): as above.

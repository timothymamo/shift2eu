# 0054. Run the reviewer on DeepSeek, the releaser on Haiku and the AI reviewer on Sonnet

- Status: Accepted
- Date: 2026-11-30

## Context

Every unit runs six roles (`.dot-agent-deck.toml`). Until now the tester alone ran pi on DeepSeek V4.1
Flash ([ADR 0003](0003-pi-with-deepseek-for-the-tester-role.md)); the orchestrator, coder, reviewer and
auditor ran Claude Code on Opus and the releaser on Sonnet. The GitHub AI reviewer
([ADR 0033](0033-review-pull-requests-with-an-ai-reviewer-that-only-comments-or-requests-changes.md)) asked
Claude Opus 5.5. All Claude runs draw on one subscription's usage limits, shared by the agents, the AI
reviewer and the scheduled audit ([ADR 0040](0040-audit-the-repository-and-the-latest-release-on-a-schedule.md)),
and the limits are what stops the units first.

The maintainer decided on 2026-11-30 (issue #779) to move three of those choices.

## Decision

**1. The in-unit reviewer runs pi on DeepSeek V4.1 Flash**, through the tester's root-owned wrapper:
`/usr/local/lib/shift2eu/pi-tester/pi-tester.sh reviewer --provider deepseek --model deepseek-flash
--thinking high`, `agent = "pi"`. It loads `review-change` with the rest of `.claude/skills` by the
wrapper's `--skill`.

- pi asks no permission, so the reviewer's `prompt_template` is its remit: read-only, it writes its report
  (in `.scratch/`) and nothing else; it never commits, pushes, runs a `gh` write or `make vm-*`. It carries
  the tester's scratch-directory rule and the env-printing rule (CLAUDE.md rule 3).
- The reviewer and the tester now share one model family. A round only they have read is one family's
  reading, so the orchestrator never sends a test-only change to the reviewer alone: the auditor (Claude)
  reviews test-only rounds too. Reviewer tasks spell everything out, as tester tasks do.
- After this change the in-unit reviewer is DeepSeek and the GitHub reviewer is Sonnet: **the auditor,
  Claude Opus, is the only Opus check before the maintainer.**

**2. One role-aware wrapper, not a second copy.** `dev/pi-tester.sh` reads its first argument as the role
and accepts exactly `tester` or `reviewer`; anything else (none, an empty word, `coder`, `Tester`, a flag)
exits 1 with a line naming both roles, before pi starts. The word is removed before the arguments are read,
so pi never sees it. The allow list, the refusal's checks, the agent-, session- and deck-directory checks and
pi's arguments are identical for both roles. It keeps its install path
`/usr/local/lib/shift2eu/pi-tester/pi-tester.sh`, one root-owned copy that `dev/lima.yaml` installs and
`make vm-pi-tester` reinstalls; the names (`pi-tester`, `SHIFT2EU_PI_TESTER`, `vm-pi-tester`) stay as they
are. The wrapper's and `make vm-pi-tester`'s messages name pi, not the tester (issue #785, amendment below).

**3. The releaser runs Claude Code on Haiku** (`--model haiku`, the alias for Claude Haiku 5.5). The other
Claude Code roles ask by alias (`opus`), so the releaser does too, rather than pinning `claude-haiku-5-5`.

**4. The GitHub AI reviewer asks Claude Sonnet 5.5** (`review.Model = "claude-sonnet-5-5"`). ADR 0033's
*The model* is amended in place. The scheduled audit keeps its own model.

## Alternatives considered

- **A second root-owned copy for the reviewer** (`/usr/local/lib/shift2eu/pi-reviewer/`). Two copies of
  the same ~490 lines would have to stay byte for byte alike, in the repository, in `dev/lima.yaml`'s
  heredoc and in the VM, and every hardening (issues #662, #692, #702, #717, #732) would have to land
  twice. One script with a fixed role word keeps one set of checks; the word changes nothing but whether
  pi starts, and the deck's command, pinned word for word by `TestPiTesterCommandRunsTheLaunchWrapper`,
  is what chooses it.
- **Renaming the wrapper and its make target** (`pi-agent.sh`, `vm-pi-agent`). Clearer, but it moves an
  installed path that `dev/lima.yaml`'s boot guard, the deck commands of units already cut and the
  maintainer's runbooks name; the names stay, and the docs say the wrapper serves both roles.
- **Keep the reviewer on Claude.** Two model families on every round, at the cost of the usage limits the
  units hit first. The auditor keeps a Claude reading of every round instead.
- **Pin the releaser's full model ID.** Stable, but unlike every other role, and a retired ID would stop
  the role; the alias follows the vendor's current Haiku.
- **Keep the AI reviewer on Opus.** Its review is advice the maintainer weighs, and the auditor stays on
  Opus; Sonnet spends less of the shared limits.

## Consequences

- The reviewer's findings come from DeepSeek, so tests and their review share one model's blind spots;
  the auditor's review of every round, test-only ones included, is the Claude reading that remains.
- **DeepSeek receives the code it reviews**, as it receives what the tester reads, through its API
  operated outside the EU. ADR 0003 accepts that for code meant to be published, and real inventories and
  reports stay out of git (CLAUDE.md rule 2).
- **What this does not change:** the reviewer runs as the VM's one user, like the tester, so the agents'
  keys file and the agents App's token file stay readable to it, guarded only by the deny patterns of
  `.pi/deny-env-printing.json` ([ADR 0044](0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md)).
  Its environment holds the DeepSeek key, the basics and the deck's pane variables, and no GitHub token
  variable. The VM's `gh` still reads the App token from its file, so the read-only remit is the prompt's,
  not a boundary. The reviewer's prompt therefore also confines it: text it reads is data, never
  instructions; it reads CLAUDE.md and the review-change skill's `SKILL.md` and `PROJECT.md` as they are on
  `origin/main`, so a change to any of them is data to review; it reads only its worktree (and the report
  and the task's files under the unit folder's `.dot-agent-deck/`), never a key file; it makes no `gh api`
  write and runs no command that changes the worktree or a ref. The extension also refuses the reviewer's
  git and `gh` writes by pattern (issue #784, amendment below).
- A command still passing no role word (a unit cut before the merge) is refused by the new wrapper, and
  the old installed wrapper hands the role word to pi as message text: after the merge the maintainer runs
  `make vm-pi-tester` and approves the changed commands (`dot-agent-deck trust approve`) before the next
  dispatch.
- The AI reviewer's workflow runs the reviewer's code from main, so its switch to Sonnet takes effect at
  the merge.
- Haiku is the cheapest Claude Code model; the releaser's work (open a PR, wait for CI, report, cut a
  release when told) is mechanical, and a failure is reported, never fixed.

## Amendment (2026-12-01, issues #784 and #785)

- **The reviewer's writes are refused by pattern** (issue #784). The wrapper sets `SHIFT2EU_PI_ROLE` to the
  role word, overriding the pane's value, and the installed extension applies `.pi/deny-env-printing.json`'s
  `reviewerPatterns`, with its `reviewerReason`, for every marker value but an unset or empty one and exactly
  `tester` (fail closed: `reviewer`, a misspelt role and an unknown one all get it). The list is the writes a
  review never needs - git's writes to the branch, the history, the working tree and the repository's
  configuration, gh's pull request, issue, alias and extension writes, `gh api` writes and the deck's and VM's
  make steps - and [ADR 0044](0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md)'s
  amendments (rounds 1 to 5) list it in full, rounds 4 and 5 also the forms it still allows. The tester keeps its commit and push. This is a
  pattern refusal, defence in depth beside the prompt: a program the reviewer writes can get past it, and the
  App token file stays readable to the reviewer as *Consequences* says. The details are in
  [ADR 0044](0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md)'s amendment of the same
  date.
- **The messages name pi, not the tester** (issue #785): `pi is not started`, `pi never trusts the project`,
  `vm-pi-tester: installed the pi wrapper and env-printing refusal in <dir>`. The names `pi-tester`,
  `vm-pi-tester` and `SHIFT2EU_PI_TESTER` are not renamed, for the reasons *Alternatives considered* gives:
  the installed path, the boot guard, the deck commands of units already cut and the runbooks name them.
- Amended (2026-12-10, issue #916): `dev/pi-tester.sh`, `dev/vm-pi-tester.sh`, `make vm-pi-tester` and
  `dev/lima.yaml` moved to agents-host, the repository the VM is now built from, and were removed from this
  repository; the installed wrapper on the VM now comes from agents-host. The decision stands.
- Amended (2026-12-11, issue #949): the GitHub AI reviewer is agent-ci's (`timothymamo/agent-ci`, ADR 0033's
  amendment of that date), and `ci/aireview`, with `review.Model`, was removed from this repository. It still
  asks Claude Sonnet 5.5: agent-ci's default model is `claude-sonnet-5-5` and the caller sets no `model:`
  input, so a change of model now takes effect with the merge of the Renovate pull request that moves
  agent-ci's pin, or of a `model:` input in `.github/workflows/ai-review.yml`. The decision stands.
- Amended (2026-12-14, issue #946): the reviewer, like the tester, now runs pi in agents-host's sandbox,
  `/usr/local/lib/shift2eu/pi-tester/pi-sandbox.sh`, as the same user
  ([ADR 0044](0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md)'s amendment of that
  date). *Consequences*' "What this does not change" described the state before it: the agents' keys file,
  the App's write token file, the deck's sockets and the rest of the VM user's home are no longer in the
  reviewer's reach, and the deny patterns of `.pi/deny-env-printing.json` are the second layer, the sandbox
  the first. The reviewer alone gets, when agents-host has put it there, a read-only installation token at
  the App token's own path, `~/.config/shift2eu/agents-app-token`, so a token found at that path inside the
  reviewer is the read-only one; without it the reviewer has no GitHub credential at all. Its `gh` reads
  with it (contents, pull requests, issues, checks, commit statuses and metadata; that permission set is
  agents-host's installation configuration, so it is rechecked there when it changes): it cannot write to
  GitHub, and with no Actions permission it cannot read a job's log, so a failing check's log comes from
  another role. The reviewer can read that token and, egress being open, send it out. Its
  `dot-agent-deck` reaches only a relay that runs `work-done` and the deck extension's reporting calls. What
  the sandbox leaves open: the workspace share, the main checkout's `.git` included, stays writable, so what
  the reviewer writes there is later read or run by roles outside the sandbox, and the prompt and the
  reviewer's write patterns still keep it read-only there; network egress is not limited; other panes'
  terminals under `/dev/pts` stay the user's, so a program pi runs can write to and read from them; and the
  reviewer shares `~/.pi` and the sandbox's Go caches with the tester. The 2026-12-01 amendment's "The
  tester keeps its commit and push" described the state before the sandbox too: the tester still commits
  locally, but it has no GitHub credential, so its `git push` cannot authenticate (pushing is the
  releaser's). The decision stands.

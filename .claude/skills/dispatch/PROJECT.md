# shift2eu's own rules for the dispatch skill

The `dispatch` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own. The values
the skill names (`<cli>`, `<unit limit>`, `<review limit>`, `<notes dir>`, ...) are in CLAUDE.md's
"Dispatcher" table.

## Notify the maintainer

- The Telegram digest comes from issues #644 and #763 and ADR 0051.
- The installed notifier is installed in the VM from agents-host (issue #916).
- The idle-slot blocker, a free slot that cannot be used because waiting PRs block every queued item,
  comes from issue #850.

## The audit schedule's staleness check

The scheduled security audit (PRD #175 milestone 3, ADR 0040) runs monthly, and GitHub disables a public
repository's scheduled workflows after 60 days without activity; a skipped schedule fails nothing. So once a
day, and after "PR #N merged" for the audit's own report PR, run the staleness check from the repository
root, read-only:

```bash
git fetch origin main
F=.github/workflows/scheduled-security-audit.yml
R=repos/timothymamo/shift2eu/actions/workflows/scheduled-security-audit.yml
go run ./ci/auditpublish staleness \
  -workflow <(git show origin/main:$F) \
  -state <(gh api $R --jq .state) \
  -runs <(gh api "$R/runs?event=schedule&per_page=100") \
  -added <(git log --format=%cI -S'schedule:' origin/main -- $F) \
  -shallow <(git rev-parse --is-shallow-repository)
```

- The staleness check passes (exit 0, `audit schedule alive`) or fails (exit 1) when the workflow is not active, main's file has no schedule trigger, the latest scheduled run that was not cancelled is more than 38 days old, or, with no such run, the commit that added the schedule is.
- It also fails on a run or commit date more than a day in the future, on a shallow clone with no such run,
  and on an empty read of the workflow's state (named as an empty read), and fails closed
  (`audit schedule unknown`) on an input it cannot read: one gh or git could not write, or a state that is
  no single API word.
- A command line it cannot use exits 9; that is the command's mistake, not the schedule's: fix the command
  and run it again, and notify no one.
- On a failure, notify the maintainer at once (`blocker`) with its one line, and point them at runbook step 9
  in `docs/dev-environment.md` ("9. Keep the schedule alive"): re-enabling the workflow and starting a run
  are theirs alone. Never enable, disable or start the workflow yourself.

## Push notices

A push to any branch except `main` and `security-audit/**` prints

```text
remote: Bypassed rule violations for refs/heads/<branch>:
remote: - Cannot update this protected ref.
```

(or the create or delete form of the second line). This is expected. The `Branch writers` ruleset
(27850151) restricts those branches to its bypass list, the agents App is on that list, and GitHub prints
the rule it bypassed. The push landing is the proof. Report it only when the output says `error: GH013` or
the push does not land. Do not change the ruleset.

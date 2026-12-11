# shift2eu's own rules for the dispatch skill

The `dispatch` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own. The values
the skill names (`<cli>`, `<unit limit>`, `<review limit>`, `<notes dir>`, ...) are in CLAUDE.md's
"Dispatcher" table.

## Notify the maintainer

- The Telegram digest comes from issues #644 and #763 and ADR 0051.
- The installed notifier is installed in the VM from agents-host (issue #916).
- The idle-slot blocker, a free slot that cannot be used because waiting PRs block every queued item,
  comes from issue #850.

## Push notices

A push to any branch except `main` and `security-audit/**` prints

```text
remote: Bypassed rule violations for refs/heads/<branch>:
remote: - Cannot update this protected ref.
```

(or the create or delete form of the second line). This is expected. The `Branch writers` ruleset
(27850151) restricts those branches to its bypass list, the agents App is on that list, and GitHub prints
the rule it bypassed. The push landing is the proof. Report it only when the output says `error: GH013` or
the push does not land. Do not change the ruleset (issue #918).

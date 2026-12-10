# shift2eu's own rules for the dispatch skill

The `dispatch` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own. The values
the skill names (`<cli>`, `<unit limit>`, `<review limit>`, `<notes dir>`, ...) are in CLAUDE.md's
"Dispatcher" table.

## Notify the maintainer

- The Telegram digest comes from issues #644 and #763 and ADR 0051.
- The installed notifier is installed in the VM from agents-host (issue #916).
- The idle-slot blocker, a free slot that cannot be used because waiting PRs block every queued item,
  comes from issue #850.

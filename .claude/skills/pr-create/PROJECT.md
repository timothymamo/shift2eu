# shift2eu's own rules for the pr-create skill

The `pr-create` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own.

- The single human gate, the maintainer's approval and merge, is PRD #161's.
- shift2eu's checks that are not required include `Container image` and `Dependency review`.
- shift2eu has the AI reviewer: `.github/workflows/ai-review.yml` calls agent-ci's reusable workflow
  (`timothymamo/agent-ci`; ADR 0033, issue #949), so its check is named `review / AI review` (the
  caller's job, then the called job), and step 8 always reports it.
- A pull request whose author is the maintainer was opened under the maintainer's own token before the
  switch to the agents App.

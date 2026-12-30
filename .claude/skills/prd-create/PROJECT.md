# shift2eu's own rules for the prd-create skill

The `prd-create` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own.

- A PRD plans a feature, a new provider, a new service category, or any change too big for a single PR.
- Acceptance criteria are observable from outside the code as CLI output, report content or an exit code.
- The ubiquitous language of CLAUDE.md: *source* (hyperscaler), *target* (EU provider), *inventory*,
  *catalog*, *taxonomy category*, *mapping*, *assessment*.
- Name the source providers, target providers and taxonomy categories in scope explicitly. The Scope table
  of `template.md` has one row each for them, in place of its generic area row:

  ```markdown
  | | In scope | Out of scope |
  |---|---|---|
  | Source providers | | |
  | Target providers | | |
  | Taxonomy categories | | |
  ```
- `prds/README.md` lists every open PRD under `## Open PRDs`, one line each, in issue-number order:
  `- [PRD #<n>: <title>](<n>-<slug>.md)`. The PRD's own PR adds its line there, in that order.
- The PR that completes a PRD removes its line from `## Open PRDs` in the same commit that moves the PRD to
  `prds/done/`.

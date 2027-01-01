# PRDs

Reference: the open Product Requirements Documents, one per feature, named `<issue-number>-<slug>.md`;
finished ones are in `done/`. Each PRD has a GitHub issue, and the orchestrator plans and delegates from it.
Create one with the `prd-create` skill (template: `.claude/skills/prd-create/template.md`).

A PRD is written in its own `prd/<n>-<slug>` worktree and merged before implementation starts; each
milestone is then built on its own branch and worktree (`start-work` skill). The PR that completes a PRD
moves it to `done/`, removes its line below and closes its issue.

## Open PRDs

- [PRD #646: Observability of the agent setup with Honeycomb](646-observability-honeycomb.md)
- [PRD #828: Inventory scripts per hyperscaler](828-inventory-scripts.md)
- [PRD #1106: Documentation restructured along Diátaxis, concise and without information loss](1106-docs-diataxis.md)

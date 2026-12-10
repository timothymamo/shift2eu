# shift2eu's own rules for the start-work skill

The `start-work` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own.

- A branch name reads like `feat/12-aws-ec2-discovery`.
- In the worktree, `go test ./...` acts on this branch alone too, like `make check`, `make test` and `git`.
- What closing a unit does to its dispatch worktree (this corrects the `## Finish` paragraph of
  `SKILL.md` that begins "A PR worktree inside a dispatch worktree is removed before that unit is
  closed", which says `close` deletes everything in it, nested worktrees included, even dirty or locked
  ones): `dot-agent-deck close` removes the dispatch worktree only when it has no uncommitted changes
  and no other worktrees inside it. A dispatch worktree that still holds a PR's worktree is kept
  (`kept: holds other worktrees`), and one with uncommitted changes is kept (`kept: uncommitted
  changes`); `dot-agent-deck docs closing-agents`, Worktrees. The branches and their commits survive
  either way. Remove the PR's worktree before the unit is closed, so the dispatch worktree can go with
  it: `docs/adr/0010-create-pull-request-worktrees-inside-the-dispatch-worktree.md`.
- The dispatch directories beside the repository (`../shift2eu-dispatch-*`) are dot-agent-deck's:
  `docs/adr/0008-mount-a-workspace-directory-for-dispatcher-mode.md`.

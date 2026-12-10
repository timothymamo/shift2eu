# shift2eu's own rules for the start-work skill

The `start-work` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own.

- A branch name reads like `feat/12-aws-ec2-discovery`.
- In the worktree, `go test ./...` acts on this branch alone too, like `make check`, `make test` and `git`.
- Closing a unit deletes its dispatch worktree with every worktree nested in it, which is why a PR's
  worktree is created inside the dispatch worktree and removed before the unit is closed:
  `docs/adr/0010-create-pull-request-worktrees-inside-the-dispatch-worktree.md`.
- The dispatch directories beside the repository (`../shift2eu-dispatch-*`) are dot-agent-deck's:
  `docs/adr/0008-mount-a-workspace-directory-for-dispatcher-mode.md`.

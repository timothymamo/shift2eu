---
name: review-change
description: Review a change in shift2eu for correctness, architecture, test quality and readability, reporting findings without editing code. Use when asked to review a diff, branch, commit range or pull request.
---

# Review a change

## Get the change

Work in the worktree named in the task: run every non-git command from it (`cd <path> && ...`). Run git
as `git -C <path> ...`, never `cd <path> && git ...`. Write the worktree path out in full and unquoted
(`git -C <path>`, not `git -C "<path>"`): a quoted word before git's verb is refused for the reviewer. Do not
store the path in a shell variable.

- Branch: `git -C <path> fetch origin`, then `git -C <path> diff origin/main...HEAD` and
  `git -C <path> log --oneline origin/main..HEAD`. The local `main` in the repository root can be out of
  date.
- PR: `gh pr diff <n>` and `gh pr view <n>`
- Read the PRD or issue it claims to implement.
- Copies of the repository's tree, or of a file taken from it, go in your scratchpad or temporary directory,
  never inside the worktree (its `.scratch/` included): `make check` reads the worktree on disk, so it scans
  a copy there as part of the branch you are reviewing. The report you write is not such a copy: it goes
  where the work-done instructions say.

Signal only what you started (CLAUDE.md rule 10): stop a run of your own only through your agent's
tool or by the pid and start time you noted; never a process found by name, never a group yourself.

## Check, in this order

1. **Requirements.** Does it do what the PRD's acceptance criteria say, all of them, and nothing unasked?
2. **Correctness.** Edge cases: empty input, unknown values, pagination, partial failures from an
   external API, empty or missing collections, units.
3. **Domain fidelity.** Does the change use the domain's terms and rules (CLAUDE.md, Ubiquitous language)
   as they are defined, and is every claim it makes about the domain justified?
4. **Architecture.** The dependency rule in CLAUDE.md's Architecture section holds (`make lint` catches what
   it can, you catch intent).
5. **Tests.** Behaviour is pinned at the lowest sensible level; tests assert outcomes, not internals;
   fixtures are sanitised; no network or credentials in default tests. The TDD split held: `test(...)`
   commits touch only the tester's remit (its prompt in `.dot-agent-deck.toml`), and later commits did not
   weaken a test to make it pass (`git -C <path> log -p origin/main..HEAD -- <the test files>`).
6. **Readability.** Names use the ubiquitous language; errors carry context; public identifiers documented.

## Report

For each finding: **severity** (blocker / suggestion / nit), `path:line`, what is wrong, and a
concrete fix. Say explicitly when you found nothing in a category. End with a verdict:
*approve*, *approve with suggestions*, or *changes required*. The verdict is never a GitHub approval
(`gh pr review --approve`, never): approving a pull request is the maintainer's alone.

If `.claude/skills/review-change/PROJECT.md` exists, read it too before you start: it holds this project's own rules for this skill, and they apply with the ones above.

# shift2eu's own rules for the review-change skill

The `review-change` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own.
A reviewer that reads the skill as it is on `main` reads this file as it is on `main` too
(`git -C <path> show origin/main:.claude/skills/review-change/PROJECT.md`), never the worktree's copy.

In the skill's checks, in its order:

2. **Correctness.** shift2eu's edge cases: empty inventories, unknown resource types, regions outside the
   EU, pagination, partial failures from a provider API, nil maps and slices, units (GiB vs GB, vCPU vs
   core).
3. **Domain fidelity.** Is a mapping verdict justified? A "direct" equivalence must really be
   feature-compatible; when in doubt it is "partial" with the gap stated.
4. **Architecture.** `make lint` catches imports, you catch intent: no business rules in adapters or the
   CLI, no SDK types crossing the adapter boundary, ports declared by their consumer.
5. **Tests.** The tester's remit is `*_test.go`, `testdata/` and `internal/testutil`: `test(...)` commits
   touch only those, and the test files whose history you read are
   `git -C <path> log -p origin/main..HEAD -- '*_test.go'`.
6. **Readability.** Exported identifiers are documented.

A finding's place is `path/file.go:line` for Go code.

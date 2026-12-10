# shift2eu's own rules for the go-tdd skill

The `go-tdd` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own.

## RED: the test levels

shift2eu's levels, in place of the skill's generic table:

| Level | Where | Use for |
|---|---|---|
| Unit | `*_test.go` next to the code, `package foo_test` | Domain rules, use cases with fakes |
| Contract | `internal/adapter/{source,target}/*test` (`sourcetest`, `targettest`) | Behaviour every provider adapter must share |
| Golden | `testdata/*.golden` next to the test | Report renderers, CLI output |
| Integration | `//go:build integration` | Real cloud APIs, read-only credentials, never in default CI (`make test-integration`) |
| E2E | `test/e2e`, `//go:build e2e` | Build the binary, run it against `testdata/` fixtures |

`e2e` is not shift2eu's only custom build tag: `e2e` and `integration` are the two the tester uses. Never
negate either (`!e2e`, `!integration`): lint always sets both, so a file behind a negated tag is never
linted.

## Commits

The trailer rule and its check: `noreply@pi.dev` belongs to a third-party account (issue #653).

## Conventions

- `github.com/google/go-cmp/cmp` is already a dependency of the module: using it in a test adds none.
- Fixtures in `testdata/` are sanitised: no real account IDs, ARNs, subscription IDs, project IDs, IPs or
  names. Use documentation values (`123456789012`, `192.0.2.0/24`, `example.com`).
- Tests never call real clouds (CLAUDE.md rules 1 and 2).

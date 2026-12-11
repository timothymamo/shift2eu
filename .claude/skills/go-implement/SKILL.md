---
name: go-implement
description: Implementation conventions for shift2eu Go code - layering, errors, context, logging, dependencies. Use when writing or changing production Go code, especially when making a failing test pass.
---

# Implementing Go code

## Before you write code

1. Work in the worktree named in the task (`cd <path> && ...` for every non-git command), never in the
   repository root and never on `main`. Run git as `git -C <path> ...`, never `cd <path> && git ...`.
   Write the worktree path out in full; do not store it in a shell variable.
2. Read the task's PRD or issue and the failing test you were given.
3. Locate the layer (CLAUDE.md, "Architecture") and read the package's `doc.go`.
4. Make the smallest change that makes the test pass, then refactor with the tests green.
5. Change files with your file-editing tool, never with a shell command or script that rewrites them.
   Never `rm` a path held in a variable or built at run time; leave scratch directories for the system
   to clean (CLAUDE.md, rule 9).

If the task needs a tool the VM does not have, report that and stop: never install one (CLAUDE.md, rule 11).

## Layering (enforced by `make lint` via depguard)

Follow the layers and the dependency rules in CLAUDE.md's Architecture section; `.golangci.yml`'s depguard
rules hold them. The usual shape:

- `internal/domain/...`: pure types and functions, the standard library's pure packages only. No I/O, no
  `context`, no clock (pass `time.Time` in), no logging.
- `internal/app/...`: use cases. Declares the port interfaces it consumes, next to the consumer. Imports
  domain only, never adapters.
- `internal/adapter/...`: implements ports. Third-party SDKs live only here; adapters translate external
  models into domain types at the boundary, and SDK types never leak out.
- `cmd/shift2eu`: the composition root, the only place that constructs adapters and injects them. Nothing
  imports it.

A new layer or package with rules of its own gets its depguard rule in `.golangci.yml` in the same change. If
a change seems to need a forbidden import, the design is wrong: add or change a port instead, and mention it in
your work-done summary. Never add `//nolint:depguard`.

## Conventions

- Errors: wrap with context, `fmt.Errorf("read config %s: %w", path, err)`. Sentinel errors as
  `var ErrX = errors.New("...")` in the package that owns the concept; compare with `errors.Is/As`.
  Never `panic` for expected failures.
- `context.Context` is the first parameter of anything that does I/O; respect cancellation.
- Logging: `log/slog`, injected, adapters and the composition root only.
- Constructors return concrete types (`func New(...) *Client`); accept interfaces.
- Keep exported API minimal; every exported identifier has a doc comment, every package a `doc.go` or a
  package comment stating its responsibility.
- New third-party dependency: only with a reason in the commit message; prefer the standard library
  (CLAUDE.md, rule 6). `make tidy` keeps `go.mod` and `go.sum` tidy, and `make check` fails when they are not.
- No global mutable state; no `init()` beyond registering embedded data.

## Done means

`make check` passes, the change is committed with a Conventional Commit message
(`feat(<scope>): ...`, `fix(<scope>): ...`), and `git -C <path> status` is clean.
Signal only what you started (CLAUDE.md rule 10): stop a run of your own only through your agent's tool or by the pid and start time you noted; never a process found by name, never a group yourself.

If `.claude/skills/go-implement/PROJECT.md` exists, read it too before you start: it holds this project's own rules for this skill, and they apply with the ones above.

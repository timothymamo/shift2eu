# shift2eu's own rules for the go-implement skill

The `go-implement` skill (`SKILL.md` beside this file) reads this file. It is not a skill of its own.

## Layering

shift2eu's layers in detail (CLAUDE.md's Architecture table has them all):

- `internal/domain/...`: other domain packages and the pure standard packages on the allow list of the
  `domain-is-pure` rule in `.golangci.yml`. A new standard package needs its own entry there, never one
  that does I/O. A new domain package needs one too, as do the rules that list the domain packages for the
  application layer and the CLI. `forbidigo` (group `domain-is-pure`) refuses the I/O and clock calls of
  `fmt` and `time` there, such as `fmt.Println`, `time.Now`, `time.Local` and `time.Parse`; use `time.UTC`
  and `time.ParseInLocation` with an explicit location instead.
- `internal/app/...`: never imports cloud SDKs.
- `internal/adapter/...`: cloud SDKs live only here, in the provider's own package. Adapters never import
  `internal/cli` or `cmd/`.
- `internal/cli`: parses input, calls use cases, prints output. No business rules. Only `cmd/shift2eu`
  imports it.
- `cmd/shift2eu`: the composition root. Nothing imports it.

## Conventions

- An error wrapped with context reads like `fmt.Errorf("discover ec2 instances in %s: %w", region, err)`.
- Logging: `log/slog`, injected, in adapters and the CLI only.

## Done means

A Conventional Commit message reads like `feat(mapping): ...` or `fix(aws): ...`.

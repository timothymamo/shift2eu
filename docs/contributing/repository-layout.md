# Repository layout

Where everything lives in the repository: the two composition roots, the hexagon's layers under
`internal/`, the repository-wide tests under `test/`, the documentation, and the files that set up the
agents' environment. [Architecture](../architecture.md) explains why it is laid out this way.

```
go.mod, go.sum                The Go module; go.mod's go line pins the toolchain (mk/lang.mk)
cmd/shift2eu/                 CLI entry point and composition root
cmd/shift2eu-web/             The site's WebAssembly module and composition root
internal/
  domain/                     Pure business rules, standard library only
    taxonomy/                   provider-neutral service categories
    inventory/                  what runs in the source today
    catalog/                    what a target offers
    mapping/                    matching resources to offerings
    assessment/                 verdicts, blockers
  app/analysis/               The analyse use case and the ports it needs
  adapter/
    internal/jsondoc            the strict JSON decoder adapters share
    source/inventoryfile        the JSON inventory file
    source/{aws,azure,gcp}      read-only discovery   (+ sourcetest contract suite)
    target/{ovhcloud,scaleway,upcloud}  EU catalogs   (+ targettest contract suite)
    report/{markdown,jsonreport,pdfreport,htmlreport}  renderers
  cli/                        Command-line parsing (driving adapter)
  web/                        The site's driving adapter
  config/                     Configuration loading
  version/                    Build metadata
  testutil/                   Test-only helpers (golden files, fixtures)
test/e2e/                     Black-box tests of the built binary
test/lint/                    Source rules golangci-lint cannot express
test/architecture/            Layer dependencies checked package by package, per release target
test/container/               The Dockerfile's image pinned to go.mod and .goreleaser.yaml
test/docs/                    Every relative link and anchor in the Markdown resolves (no network)
test/examples/                The sample inventories stay valid, sanitised and complete; their report goldens
testdata/                     Shared, sanitised fixtures
examples/                     Dummy sample inventories, one per source, to try shift2eu (docs/guide/try-it.md)
docs/                         User and contributor guides, architecture, ADRs (index: docs/README.md)
docs/research/                Research notes for the maintainer's decisions, one per issue (index: its README.md)
prds/                         Product requirements, one per feature
Dockerfile, .dockerignore     The container image (make image)
.golangci.yml                 golangci-lint's linters, formatters and depguard rules (make lint, make fmt)
mk/                           The make targets the Makefile includes: the Go pack (lang.mk), the gate
                              check (gate-check.mk) and the product's own (shift2eu.mk)
dev/worktree.sh               Creates the worktree for a branch (make worktree)
dev/shellcheck.sh             shellcheck on every tracked shell script (make lint-core)
dev/actionlint.sh             The pinned actionlint, on .github/workflows (make lint-core)
dev/gitleaks.sh               The pinned gitleaks, on the git history (make lint-core)
dev/gitleaks.toml             gitleaks' configuration, the default rules plus post-quantum and lower-case
                              legacy age keys (every scan of the repository passes it with --config)
.cache/                       The pinned tools' downloads (git-ignored)
.githooks/                    Refuse commits and pushes to main (make git-hooks)
.worktrees/                   One git worktree per pull request (git-ignored)
.dot-agent-deck.toml          Multi-agent orchestration
.claude/skills/               Skills used by the agents (Claude Code and pi)
.claude/settings.json         Claude Code's allow and deny rules
.pi/settings.json             Points pi at .claude/skills
.pi/extensions/               pi's project extension refusing env-printing commands (ADR 0044)
.pi/deny-env-printing.json    The patterns that extension refuses
```

The Lima VM the agents run in, and the commands that create, provision and start it, are not in this
repository: they are in `~/agents-host` ([Development environment](../dev-environment.md)). `make gate-check`
(`mk/gate-check.mk`) is the one Mac-side target this repository carries; it runs agents-host's gate check.

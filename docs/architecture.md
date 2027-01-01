# Architecture

An explanation: why `shift2eu` is a hexagon (ports and adapters) around a small, explicit domain model, and
what its rules leave open. Where each file lives: [Repository layout](contributing/repository-layout.md);
every rule and how it is pinned: [Architecture rules](architecture-rules.md). The decision and its
alternatives are in [ADR 0001](adr/0001-hexagonal-architecture-with-provider-neutral-taxonomy.md).

## The problem it solves

With S sources and T targets, direct service-to-service tables need S×T mappings that drift independently.
With a taxonomy, each provider maps once into a shared vocabulary (S+T), and the matching rules live in one
place. The hexagon keeps those rules apart from every provider, file format and interface, so a new source,
target or report touches one adapter.

## How it works

### Layers and the dependency rule

```
            ┌──── cmd/shift2eu, cmd/shift2eu-web (composition roots) ──────────────────────────────────┐
            │                                                                                      │
            │   internal/cli ──────▶ internal/app/analysis ◀────── internal/adapter/...           │
            │   internal/web ──────┘                                                               │
            │   (driving adapters)     (use case + ports)          (driven adapters: implement     │
            │                                 │                     the ports)                     │
            │                                 ▼                           │                        │
            │                         internal/domain/... ◀───────────────┘                        │
            │                         (stdlib only, no I/O)                                         │
            └──────────────────────────────────────────────────────────────────────────────────────┘
```

Arrows are imports. They point inwards only:

- **Domain** (`internal/domain/...`): pure standard packages only; no I/O, no `context`, no clock, no
  logging. The value of the project lives here, so it is the most heavily unit-tested code.
- **Application** (`internal/app/analysis`) orchestrates a use case and declares the ports it needs next to
  where they are consumed. It never imports an adapter, and its tests use fakes, not adapters.
- **Adapters** (`internal/adapter/...`) implement the ports. Each cloud SDK stays in one adapter package,
  its types translated at the boundary; the offline adapters reach nothing beyond what they are given.
- **Driving adapters**, the CLI (`internal/cli`) and the site's WebAssembly adapter (`internal/web`, run in
  the browser so no inventory leaves it), turn input into use-case calls and hold no business rules.
- **Composition roots** (`cmd/shift2eu`, `cmd/shift2eu-web`) construct the adapters; only `ci/sitebuild`
  also constructs the targets, to write their snapshot dates into the site's pages.
- **Outside the product**: the site (`site/`), held by three trust layers
  ([ADR 0036](adr/0036-hold-the-site-to-three-trust-layers-and-test-them-in-a-headless-browser.md)), and
  the CI tooling under `ci/`.

depguard refuses an import that breaks the rule, and `test/architecture` checks it again package by package
for every release target
([ADR 0012](adr/0012-check-layer-dependencies-by-package-for-every-release-target.md)), since a file name,
a build tag or a symlink could hide code from a linter. Imports cannot stop a call, so forbidigo groups and
`test/lint` refuse the calls that reach a cloud write, a process or the environment
([Architecture rules](architecture-rules.md)).

### Domain model

| Package | Holds |
|---|---|
| `taxonomy` | Provider-neutral categories (`compute.vm`, `compute.baremetal` (ADR 0023), `kubernetes.managed`, `storage.object`, `database.postgresql`, `cache.redis`, `serverless.function`, `messaging.queue`, ...) and the capability vocabulary |
| `inventory` | Resources discovered in a source: category, region, size, capabilities used, dependencies, and the raw provider type for traceability |
| `catalog` | Offerings of a target: categories, capabilities, plans and sizes, EU regions, or global (no region the user chooses, ADR 0048) |
| `mapping` | Rules that match a resource to candidate offerings and assign a fit (direct, partial, none) with reasons |
| `estimate` | Plan matching and monthly list prices, with exact money ([ADR 0027](adr/0027-match-plans-and-estimate-monthly-prices-in-a-domain-package.md)) |
| `assessment` | Per-resource and per-workload verdicts, blockers, required changes |
| `text` | Validation and bounded quoting of untrusted free text (IDs, raw types, regions, names); no output-format escaping |

### Ports (declared in `internal/app/analysis`)

The shapes and their alternatives are in [ADR 0005](adr/0005-context-first-ports-and-fstest-style-contract-suites.md).

| Port | Method | Implemented by | Pinned by |
|---|---|---|---|
| `InventorySource` | `Inventory(ctx) (inventory.Inventory, error)` | `adapter/source/inventoryfile` (the JSON inventory file, versions 1 and 2, [ADR 0006](adr/0006-json-inventory-file-format-v1.md), [ADR 0025](adr/0025-json-inventory-file-format-v2.md)), `adapter/source/{aws,azure,gcp}` | Contract suite `adapter/source/sourcetest` |
| `CatalogSource` | `Catalog(ctx) (catalog.Catalog, error)` | `adapter/target/{ovhcloud,scaleway,upcloud}`. OVHcloud, Scaleway and UpCloud each serve an embedded, dated snapshot read through the shared reader `adapter/target/snapshot` ([ADR 0007](adr/0007-shared-target-catalog-snapshot-format-v1.md), schema version 2 since [ADR 0024](adr/0024-add-plans-prices-and-a-default-region-in-target-snapshot-format-v2.md)) | Contract suite `adapter/target/targettest`; the snapshot format once, in `adapter/target/snapshot` |
| `Reporter` | `Report(ctx, w io.Writer, assessment.Assessment, ReportMeta) error` | `adapter/report/markdown` (the default), `adapter/report/jsonreport` (the versioned JSON report, [ADR 0018](adr/0018-version-the-json-report-format-for-the-cli-and-the-api.md)) and `adapter/report/pdfreport` (the PDF report, [ADR 0049](adr/0049-write-the-pdf-report-with-a-standard-library-writer.md)), selected by `--format` | Golden files; the JSON goldens also against their JSON Schemas; the PDF goldens also against the writer's structural invariants |
| `ComparisonReporter` | `ReportComparison(ctx, w io.Writer, assessment.Comparison, ReportMeta) error` | `adapter/report/markdown`, `adapter/report/jsonreport` and `adapter/report/pdfreport`; a second port so a reporter opts in to comparisons ([ADR 0016](adr/0016-compare-targets-through-a-second-reporter-port-and-use-case.md)) | As `Reporter` |

The use case is `analysis.New(inventorySource, catalogSource, reporter)` followed by `Run(ctx, w, meta)`.
Run checks `ReportMeta` (the inventory file's base name must pass `text.Validate`) before any port is called,
loads the inventory and the catalog, assesses, checks the context itself and renders to `w`. The driving
adapter chooses `w` (standard output or a file) and owns it. Blockers are a result, not an error.

A comparison of several targets is
`analysis.NewComparison(inventorySource, []analysis.Target{{Key, Catalog}}, comparisonReporter)` followed by
`Run(ctx, w, meta)`: the inventory is read once, each target's catalog is loaded and assessed in key order,
`assessment.Compare` derives the blockers every target shares, and the comparison is rendered. Any target's
failure fails the run with one line naming the target (ADR 0016).

A contract suite exports `Check(ctx, src, want) error`, which returns every violation joined and named after
its check, and `Run(t, src, want)`, which fails the test on a violation. A target adapter declares its
expectations itself: its display name, its EU regions and the categories its catalog must serve. `targettest`
also holds that every offering region is a declared EU region and that a global offering (`"global": true`
and no region,
[ADR 0048](adr/0048-record-global-offerings-in-target-snapshot-format-v2-and-add-network-dns.md)) serves only
the categories the taxonomy marks global (`network.dns`). A global offering is available in every declared
region, so `--region` never rules it out, and the reports mark it "(global)": no region is claimed for it.

### Testing strategy

| Level | Scope | Location | Runs in CI |
|---|---|---|---|
| Unit | Domain rules, use cases with fakes | next to the code, `package foo_test` | yes |
| Contract | Behaviour every source or target adapter must share | `adapter/source/sourcetest`, `adapter/target/targettest` | yes |
| Golden | Report and CLI output | `testdata/*.golden` | yes |
| Integration | Real provider APIs, read-only | `//go:build integration` | no (manual, credentials) |
| E2E | The built binary against fixtures | `test/e2e`, `//go:build e2e` | yes |
| Source rules | Rules on the Go source and its packages that golangci-lint cannot express, and the probes that prove the cloud-read-only and domain-is-pure lint rules fire | `test/lint`, `test/architecture` | yes |

Most tests sit in the domain, where they are fast and need no fakes. Adapters are tested against recorded,
sanitised API responses through the contract suites, so adding a provider means passing an existing suite
rather than inventing new expectations.

## Trade-offs and limits

### Cloud read-only rule

A source adapter only reads from a cloud (CLAUDE.md rule 1) and never handles a credential itself (rule 3).
An import rule alone cannot hold that: a cloud SDK puts reads and writes on the same client, and the
operator's credential chain may hold more rights than the read-only role. So three lint guardrails hold it
([Architecture rules](architecture-rules.md#cloud-read-only-rule),
[ADR 0014](adr/0014-lint-guardrails-for-read-only-cloud-access.md)). Lint is a guardrail; the read-only role
is the backstop.

#### Gaps that remain

- **Packages only a test imports are not placed.** `test/architecture` holds
  `cloud-adapters-reach-the-cloud-through-the-sdk` package by package on every release target, as depguard
  does in `make lint` and CI: its SDK-root prefix entries, which must end in `/`, matched as depguard matches
  them (only the entry sorted nearest before an import decides), the two directories it excludes and its test
  files, integration tests included.
  - The SDK packages an allowed import reaches, and their own dependencies, are exempt, as depguard lints no
    file of a dependency, unless a package no strict rule holds imports one directly. The exemption trusts
    the import path, which is sound only because the root `go.mod` holds no `replace` directive, read with
    the go command's own parser (`go mod edit -json`), and the repository holds no `go.work`, `go.work.sum`
    or `vendor/` directory, any of which could substitute code for an allowed import path
    (`test/architecture/gomod_test.go`).
  - It reads the strict allow lists only: the lax deny rules (`go-cmp-only-in-tests`,
    `cloud-sdks-only-in-provider-adapters`, `composition-root-tests`) are held by depguard in `make lint`
    alone. A third-party import in `internal/cli` is refused by depguard alone, whose strict rule there allows
    only the standard packages and module packages it names. One in `cmd/shift2eu` is refused by the strict
    rule `composition-root`, which `test/architecture` holds the root to on every release target, cgo mode
    and tag set, apart from the shared layer listing; that listing must hold no package under the module
    path from a module other than the main one, since the rule's prefix entry would allow a nested module.
  - Nor may a composition root reach a package of the module whose path below the module path holds
    `testdata` or an element starting with `_` or `.`: `./...` never walks such a directory, so neither
    depguard nor `test/lint` sees it, yet the go command builds it when a package imports it by explicit
    path. `TestCompositionRootRulesAreHeldToTheirRuleForEveryReleaseTarget`, on the same listing as its
    main-module check, refuses one in `go list -deps` of `cmd/shift2eu`, imported directly or transitively,
    on every release target, cgo mode and tag set, with the finding `<root> reaches <pkg>, which ./... never
    walks but go builds when a package imports it by explicit path: no lint or architecture rule sees it`. A
    probe module (`testdata/hiddenpathprobe`, whose `cmd/shift2eu` imports `testdata/x`, `_x` and `.x`)
    proves it fires.
  - A symlinked directory is another spelling `./...` skips. Two other checks close it, and a change to
    either would reopen the gap: `TestRepositoryHasNoLineDirectives` refuses every symlink git tracks or
    would add, and `TestReleaseTargetDependencies` (`check.Sources`) requires every module package a release
    binary is built from to sit in the directory its import path names, symlinks resolved.
  - `go list -deps` lists the imports of a held package's tests but not those imported packages themselves,
    so a package only a test imports is checked against the test's allow list, not for its own module,
    directory or non-Go sources.
- **Files lint never loads**: a file behind a build tag other than `integration` and `e2e`, a
  `//go:build ignore` helper, and the `testdata`, `_` and `.` directories `./...` skips. `test/lint` fails on
  such a file, and on an imported package in such a directory. A main package there, run with `go run`, is
  not checked. `make lint` and CI lint the host and every release target, and `test/lint` reads the same
  targets from `.goreleaser.yaml`, so a file one release target builds passes it.
- **A write or a credential that uses no SDK type**: a request signed, or given a bearer token, by hand with
  only the standard library. The strict import list leaves no `net` package to send it with, but an SDK's own
  HTTP client could carry it.
- **Endpoint overrides are a reviewer check, an accepted gap.** `aws.Config.BaseEndpoint`,
  `option.WithEndpoint` and an Azure `cloud.Configuration` send a signed request or a bearer token to another
  host. A sovereign cloud region needs one, so lint does not refuse them. A reviewer checks that every
  endpoint an adapter sets comes from configuration naming a known cloud endpoint, never from a constant or
  input that could point elsewhere.
- **An interface from another module** that declares a write and that an adapter could name: the SDK
  interfaces with a write method are refused by name (`manager.UploadAPIClient`), so check a new SDK, a new
  package of one, or a new dependency for such interfaces.
- **Allowed verbs that do more than read.** The secret entries refuse the known ones that mint credentials,
  register an identity, return a secret or a presigned URL; others remain, such as AWS Cost Explorer `Get*`
  calls, billed per request, and the secrets in the fields of an ordinary read (EC2 user data, Lambda and ECS
  environment variables), which the adapter drops. A secret read through a generic interface with its types
  inferred (a `Get*` method) is not refused by name. The secret entries also refuse a few reads that return
  none, such as Azure `GetAuthSettingsV2WithoutSecrets` and the key-vault `SecretsClient` listings.
- **Write verbs outside the source adapters** are a denylist (`writeVerbs` in `test/lint` and the last
  forbidigo entry), so an interface elsewhere named with a verb not on it gets through. A source adapter can
  import only the project packages its depguard rule lists, which keeps that interface out of its reach
  unless one of those packages declares it.

### Composition-root process and environment rule

The CLI's root must import `os` and `syscall`, and both can start a process (shelling out to a cloud CLI) or
read the environment, where credentials live (CLAUDE.md rule 3). A root could also hand such a call to any
module package, one call deeper with lint green. So forbidigo groups refuse the calls wherever `os` or
`syscall` is allowed, and `test/architecture` checks that a strict rule holds every package a root reaches
([Architecture rules](architecture-rules.md#composition-root-process-and-environment-rule)).

#### Known gaps

- **A `/proc` path built at run time.** The source check sees a literal only; a path built at run time
  (`"/pr" + "oc"`, `filepath.Join`) gets through.
- **Implicit reads.** `net/http`'s `DefaultTransport` reads `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` (and
  their lower-case forms) itself. It reads named variables and exposes none, so this is accepted. Likewise
  `os.MkdirTemp("", ...)`, `os.CreateTemp("", ...)` and `t.TempDir()` read `$TMPDIR` through `os.TempDir`:
  they return only a fresh temporary path, never a home, config or credential path, and `t.TempDir` goes
  through the same read, so refusing them would leave a test no way to get a temporary directory. They are
  accepted. `os.TempDir` named directly stays refused where `testutil-no-env`, `cli-no-env-or-process`,
  `inventoryfile-no-env` and `composition-root-env` refuse it, and `audit-publish-main-env` and
  `audit-publish-github-env` refuse `os.CreateTemp` itself, whatever its directory. That refusal is no
  confidentiality control: `filepath.Dir` of any temporary path recovers `$TMPDIR`. It is acceptable because
  `$TMPDIR` holds no secret; the refusal keeps a helper from building paths off the temporary directory by
  habit, nothing more.
- **`os.Getwd` reads `$PWD`.** It returns the working directory only, a path the user chose, and stays
  allowed in the CLI and in tests.
- **A method called through `reflect`.** `reflect.ValueOf(t).MethodByName("Setenv").Call(...)` changes the
  environment past every name rule and the AST selector check; no lint rule here can see a method named by a
  string.

### Domain-is-pure rule

The domain does no I/O and reads no clock, yet it needs `fmt` for `fmt.Errorf` and `time` for `time.Time`,
and both packages hold functions that reach standard I/O, the clock, zoneinfo files or the environment. An
import rule cannot see a call, so a forbidigo group refuses those functions
([Architecture rules](architecture-rules.md#domain-is-pure-rule)).

#### Gaps in the domain rule

forbidigo matches a selector against its static type, so these get through:

- **A call through an interface or a type parameter.** `Local` or an `Unmarshal*` method called on a domain
  interface that a `time.Time` satisfies is matched against the interface, and one called through a type
  parameter has no type name.
- **A method promoted from an embedded `time.Time`**, which is matched against the embedding type.
- **A `time.Time` handed to the domain already in `Local`, or a `*time.Location` handed in that is
  `time.Local`.** Formatting such a time reads `TZ`, and so does building one with `time.Date` or
  `time.ParseInLocation` in that location, or in `t.Location()` of a `Local` time. No call rule can see where
  the value came from. The adapter converts a time with `.UTC()` before handing it in, and passes `time.UTC`
  or a location it loaded, never `time.Local`.
- **A dot import of `time`.** After `import . "time"`, `Local.String()` is not reported, yet it reads `TZ`
  and `/etc/localtime` through `initLocal`. staticcheck's ST1001 refuses dot imports, so this gets through
  only behind a nolint directive that silences it.
- **A receive from a channel handed in.** `<-t.C` on a `time.Timer` or `time.Ticker` is refused through the
  field `C`, but a `<-chan time.Time` passed as a parameter is a plain channel.

## History

Dated notes no ADR holds; [ADR 0012](adr/0012-check-layer-dependencies-by-package-for-every-release-target.md)
records the rest of the rules' history, and
[ADR 0037](adr/0037-retire-the-http-api-and-release-the-cli-alone.md) the retired HTTP API and its
composition root.

- [How forbidigo renders a name](architecture-rules.md#how-forbidigo-renders-a-name) was probed on
  golangci-lint v2.15.0 (forbidigo v2.3.1).
- The audit launcher's forbidigo groups were named `ai-reviewer-env` and `ai-reviewer-one-process` while the
  AI reviewer, then `ci/aireview` in this repository, shared the launcher; issue #949 moved the reviewer to
  `timothymamo/agent-ci`. A second exclusion rule of `tests-no-process-state` dropped the group in one test
  file of the reviewer's library and went with it.
- A merge conflict resolution once dropped the whole `reporters-stay-offline` rule and the exact `jsondoc$`
  allow entry, and no check noticed (issue #80); `TestDepguardRulesArePinned` came from it.
- The audits of issue #152 found that `test/devenv/leak.go` or a new `pkg/leak` stayed lint-green, which
  widened the first strict-coverage property from `internal/` and `cmd/` and brought `test-docs-are-pure` for
  the doc-only `test/*` packages; then that `test/e2e` was held by `e2e-is-black-box` alone, so an untagged
  file there could read `os.Getenv` and start `exec.Command` with lint green.
- The audit workflow's command allow list once said arithmetic was "refused outright", which overclaimed:
  `for ((`, `arr[x]=` and `test -v` got past it.
- Issues with no ADR behind a rule: #185 (`e2e-no-env` refuses `(*exec.Cmd).Environ`) and #195, its
  follow-up on a nil `Env` in e2e test files; #194 (`TestDocPackagesHoldNoNonGoSource`, and no assembly file
  in `test/e2e`); #206 (no root reaches a `testdata`, `_` or `.` package); #345 (`cli-only-in-named-tests`);
  #514 (`os/exec` in `livepage_test.go`); #516 (the audit publisher refuses `os.CreateTemp`).

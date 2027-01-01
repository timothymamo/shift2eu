# Architecture rules

Reference: every rule that holds the layers apart and keeps code from a cloud write, a process or the
environment, as the depguard rules and forbidigo groups of `.golangci.yml`, `test/lint` and
`test/architecture` state them, and how each rule is pinned. Why the layers and these rules exist, and the
gaps they leave: [Architecture](architecture.md). ADRs
[0012](adr/0012-check-layer-dependencies-by-package-for-every-release-target.md),
[0014](adr/0014-lint-guardrails-for-read-only-cloud-access.md) and
[0040](adr/0040-audit-the-repository-and-the-latest-release-on-a-schedule.md) record most of them.

## Layer rules

Imports point inwards only ([the diagram](architecture.md#layers-and-the-dependency-rule)).
`test/architecture` holds every strict rule package by package for every release target.

### Domain

`internal/domain/...` imports only other domain packages and an allow list of pure standard packages
(`domain-is-pure`): no I/O, no `context`, no clock, no logging. The calls it may not make:
[Domain-is-pure rule](#domain-is-pure-rule).

### Application

`internal/app/analysis` declares the ports it consumes and never imports an adapter.

- `app-tests-use-fakes-not-adapters` holds its `_test.go` files to a minimal strict allow list: the
  application package, the domain, `internal/testutil`, `go-cmp` and the standard packages the tests import
  (`bytes`, `context`, `errors`, `io`, `slices`, `strings`, `sync`, `testing`). Any other standard package,
  one Go adds later included, is refused.
- `testutil-imports` holds `internal/testutil`'s imports, its tests included, to a strict allow list, and
  the forbidigo group `testutil-no-env` keeps its helpers from reading the environment, locating the home,
  config, cache or temp directory, or starting a process.
- `tests-no-process-state` refuses `t.Setenv` and `t.Chdir` there, as in the tests of the driving adapters
  and the composition roots ([Tests change no process state](#tests-change-no-process-state)).
- These rules hold imports and named calls; they are no sandbox. An application test can still do what
  `internal/testutil` does through `os` (file access, the golden files), `fmt`, `time` and `flag`, and what
  `testing` offers (`t.TempDir`, test output). No lint rule refuses a hard-coded path, so every new file
  path or `os`, `fmt`, `time` or `flag` call in `internal/testutil` is a widening a reviewer must read.

### Adapters

`internal/adapter/...` implements the ports and never imports the CLI or `cmd/`. Each cloud SDK is confined
to one adapter package, its types translated to domain types at the boundary.

- **Cloud SDKs.** `cloud-sdks-only-in-provider-adapters` refuses a cloud SDK everywhere but its provider's
  package (`source/aws`, `source/azure`, `source/gcp`, `target/ovhcloud`, `target/scaleway`,
  `target/upcloud`), a sibling helper package and `cmd/shift2eu` included. The live sources share the strict
  allow list `cloud-adapters-reach-the-cloud-through-the-sdk` ([Cloud read-only rule](#cloud-read-only-rule)).
- **Shared helpers** live in `internal/adapter/internal/`. Every adapter that reads a JSON document (the
  inventory file, the catalog snapshots) decodes it through the strict decoder `adapter/internal/jsondoc`
  ([ADR 0009](adr/0009-decode-adapter-json-documents-through-one-strict-decoder.md)). Lint holds every package
  there to an allow list of packages that do no I/O; a helper that needs I/O needs a lint rule of its own.
- **`adapters-are-built-in-cmd`** names each helper an adapter may import, never by prefix, so lint flags an
  adapter that imports a helper it does not name, such as one under a `testdata` or `_` directory, which
  lint never visits. The same rule stops any package but the two composition roots from importing an
  adapter: its deny list names each adapter subtree (`report/`, `request/`, `source/`, `target/`) beside
  `internal/`, and the package at each subtree's root by an exact entry (`report$`, ...), which the `/`
  entry does not cover. depguard compares an import only with the entry that sorts nearest before it, so a
  broad `internal/adapter/` entry would be shadowed by `internal/adapter/internal/`. `test/architecture`
  fails on a list entry that is a strict prefix of another and on a directory under `internal/adapter` the
  rule does not name; `test/lint` probes the rule with depguard.
- **Offline adapters.** The inventory-file reader, the snapshot reader, the embedded-snapshot targets and
  the reporters each name their imports in a strict allow list. A reporter writes only to the `io.Writer` it
  is given: it reads no file, no environment and no clock, and makes no network call.
- **The PDF reporter**, `adapter/report/pdfreport`
  ([ADR 0049](adr/0049-write-the-pdf-report-with-a-standard-library-writer.md)), carries its own PDF writer
  on the standard library: integer layout, three embedded subset fonts (Arimo, Arimo Bold and Cousine, a
  generated constant `make pdf-fonts` writes), every value escaped into a literal string, the same bytes on
  every release target.
  - It draws the site's look (ADR 0049 lists its elements and its nineteen content-stream operators), the
    "Planning a migration?" contact banner as plain text on a filled box with no link; each page's
    `/Resources` holds only `/Font`.
  - It is tagged, a structure tree of standard types in reading order with pagination artifacts (ADR 0049),
    embeds its fonts and an XMP metadata stream, and conforms to PDF/UA-1, which `make test-pdfua` checks
    with a pinned veraPDF ([ADR 0058](adr/0058-validate-the-pdf-report-with-a-pinned-verapdf.md)).
  - It cannot import `internal/version`, so the composition root passes the version line its footer shows
    (`pdfreport.New(version.String())`). `cmd/shift2eu` constructs it for `--format pdf`,
    `cmd/shift2eu-web/internal/wire` for the site's one download.
  - Its public render entries recover a panic of the layout and return it as an error, so a layout bug fails
    the CLI's run or the site's download instead of crashing either.

### CLI

`internal/cli` turns user input into use-case calls and prints results; it holds no business rules. Only
`cmd/shift2eu` imports it. Its imports are the strict allow list `cli-gets-adapters-from-cmd`
([The driving adapters](#the-driving-adapters)), and the forbidigo group `cli-no-env-or-process` keeps it
from the environment through `os`.

### Web adapter

`internal/web` is the second driving adapter, the logic the site's page calls
([ADR 0035](adr/0035-run-the-assessment-in-the-browser-as-a-webassembly-driving-adapter.md)).

- It takes an inventory document and the user's options and returns the PDF the page offers as its one
  download, byte for byte what `shift2eu assess --format pdf` writes, and the HTML fragment the page shows,
  rendered by `adapter/report/htmlreport` (held by `reporters-stay-offline`). The site offers no Markdown or
  JSON download; the CLI keeps them.
- It runs in the browser, compiled to WebAssembly, so no inventory leaves it.
- It checks its options by the same application rules as the CLI (`analysis.SelectTargets` and its
  siblings; each driving adapter keeps its own parsing), runs the use case once with one reporter that
  renders every format, and gets every adapter through `web.Deps`.
- Its imports are a strict allow list (`web-gets-adapters-from-cmd`): the application, two domain packages,
  `internal/version` and named pure standard packages; never `os`, `net`, `syscall/js`, an adapter or the
  CLI. Only the site's composition root and its wiring import it or the HTML reporter
  (`web-imported-only-by-the-web-root`).

### The site's composition root

`cmd/shift2eu-web` has two parts.

- The package itself (`js && wasm`) is the thin `syscall/js` glue: it registers one JavaScript function that
  calls `internal/web` and hands the PDF to the page as a `Uint8Array`, byte for byte. It is the only package
  that imports `syscall/js` (`web-composition-root`, `syscall-js-only-in-the-web-root`).
- Its untagged package `cmd/shift2eu-web/internal/wire` (`web-composition-root-wire`) builds into
  `web.Deps` the inventory reader in its in-memory mode, the three embedded-snapshot targets, the PDF
  reporter (`pdfreport.New(web.Version())`) and the HTML reporter. Its allow list names neither the Markdown
  nor the JSON reporter, so the module does not carry them. It builds and is tested natively.
- Its tests may import `internal/cli` (`web-composition-root-wire-tests`) and hold the option parity and the
  PDF download parity with the CLI. Beside them only `internal/cli`'s own tests import the CLI; every other
  test file is refused it (`cli-only-in-named-tests`), and `test/architecture`
  (`TestOnlyNamedPackagesTestTheCLI`) holds that exact set by import path, which the rule's path globs cannot
  anchor.
- `make lint` and CI's lint matrix lint `js/wasm` as an extra target beside the release platforms.
  `test/architecture` holds the module's dependency tree to no `net`, `net/http`, `os/exec` or cloud SDK, and
  the gzip-compressed module script to 3 MiB.

### The CLI's composition root

`cmd/shift2eu` is, with `cmd/shift2eu-web`, the only place that constructs adapters and injects them
(`ci/sitebuild` constructs the three targets only to read their catalogs). Its imports are the strict allow
list `composition-root`: the module's own packages and the standard packages it needs (`context`, `os`,
`os/signal`, `syscall`), and no third-party package. Its calls:
[Composition-root process and environment rule](#composition-root-process-and-environment-rule).

### The site and its tests

`site/` is outside the Go layers
([ADR 0036](adr/0036-hold-the-site-to-three-trust-layers-and-test-them-in-a-headless-browser.md)): its pages,
its stylesheet and its one page script, which loads the module and is the site's only JavaScript of its own.

- **`ci/sitebuild`**, the program `make site` and the release run, is held by `site-builder` to named
  standard packages, the guide library `ci/internal/inventoryguide` and, as its one exception, the three
  embedded-snapshot targets (`ovhcloud`, `scaleway`, `upcloud`), `internal/domain/catalog` and
  `internal/version`. It constructs the three targets to write their snapshot dates and regions, and the
  version, into the pages: the one place outside `cmd/` that constructs adapters, which is why
  `adapters-are-built-in-cmd` leaves it out. It assembles the reproducible bundle: content-addressed files,
  the module embedded in a script of one fixed template, the Subresource Integrity values and the version.
- **Three layers** hold the promise that nothing leaves the browser: `test/site`'s banned-API scan of the
  page script and of the glue's allow list; each page's Content Security Policy (`connect-src 'none'`,
  `img-src 'none'`, `worker-src 'none'`, Trusted Types with the one policy `shift2eu-report`); and the
  reproducible, attested bundle.
- **`test/browser`**, behind `browser && !js`, drives the built bundle in a headless Chromium with
  `chromedp`, which depguard confines to it (`chromedp-only-in-the-browser-test`, `browser-smoke-test`).
  `make test-browser` runs it against a container pinned by digest, with DevTools on 127.0.0.1 only, on a
  port the kernel picks per run; CI runs it as its own job.
- **`test/sitefront`** tests the site's front
  ([ADR 0045](adr/0045-front-the-site-with-a-serverless-container-running-a-pinned-caddy.md)). Its static
  test, under `make test`, pins `infra/site/Caddyfile`. Its behaviour test, behind `sitefront && !js`, runs
  the Caddy image `infra/site/container.tf` pins against a local HTTPS upstream; `make test-sitefront` runs
  it outside `make check` (host network, port 8080, one run at a time). Its test files are held to named
  standard packages and no package of the module (`sitefront-behaviour-test`); its one production file,
  `doc.go`, imports nothing (`sitefront-test-doc`, as `browser-smoke-test-doc` holds `test/browser`'s).

## CI tooling

No part of the product: main packages under `ci/`, which Go refuses to import, with their libraries under
`internal/` directories that Go's internal rule keeps from `cmd/` and `internal/`. Each is held to named
standard packages by strict rules of its own. "Env group" is a forbidigo group that refuses every read of
the environment in the packages named. The AI reviewer is no program of this repository:
`.github/workflows/ai-review.yml` calls `timothymamo/agent-ci`'s reusable workflow at a pinned commit
([ADR 0033](adr/0033-review-pull-requests-with-an-ai-reviewer-that-only-comments-or-requests-changes.md)).

| Package | What it is | Rules |
|---|---|---|
| `ci/internal/claudecode` | The scheduled audit's Claude Code CLI launcher (ADR 0040): one `claude -p` run with the model, the built-in tools and the audit's launch (effort, settings file, permission mode `dontAsk` or `plan`, appended system prompt, safe mode, directories, extra environment entries from an allow list of three names, PATH, streamed transcript) as parameters. The plain launch (no tools) is every parameter's zero value; its environment inherits nothing | `claude-code-launcher`; only `ci/internal/audit` imports it (`claude-code-launcher-importers`); forbidigo `claude-code-launcher-env` and `claude-code-launcher-one-process` |
| `ci/claudecodepin`, `ci/claudecodepin/internal/pincheck` | The Claude Code pin check (ADR 0033): `claude-code-pin.yml` runs its job on every pull request and the check when the pin's paths change. It fails unless the npm registry publishes the pinned integrity for exactly the pinned version of `.github/claude-code.yaml`, the one pin file every workflow that installs the CLI reads. The entry point reads the pin file (`-pin`) and fetches the one public registry document; the library parses the readers it is given and does no I/O | `claude-code-pin-main` (no `os/exec`); `claude-code-pin-library` (no `os` or `net`); env group `claude-code-pin-env` |
| `ci/aireviewcall`, `ci/aireviewcall/internal/calledcheck` | The called AI review workflow check (ADR 0033): `ai-review-called.yml` reads the agent-ci commit `ai-review.yml` pins (`aireviewcall pin`), fetches agent-ci's `ai-review.yml` at that commit read-only with the job's token, and holds it to the caller's safety properties (`aireviewcall check`: action, checkout-ref, guard, environment, secret-before-build, and unreadable for a file its reader cannot follow). The entry point reads the one file its flag names, at most 1 MiB, and starts no process and opens no connection; the library holds the rules and its own reader for a workflow's YAML subset, and does no I/O | `ai-review-call-main` (no `os/exec` or `net`); `ai-review-call-library` (no `os` or `net`); env group `ai-review-call-env` |
| `ci/auditexec` | The scheduled audit's command wrapper, `/srv/audit/bin/audit-exec` ([below](#the-audit-wrapper)) | `audit-exec` (no `os/exec` or `net`); forbidigo `audit-exec-env` refuses every environment read and every other process start, with `syscall.Exec` named in its `main.go` alone |
| `ci/auditrun`, `ci/internal/audit` | The launcher the audit's model step runs ([below](#the-audit-launcher)) | `audit-main` (no `os/exec` or `net`) and forbidigo `audit-run-env`, `os.LookupEnv` named in its `main.go` alone; the library: `audit-library` (named standard packages, the launcher and `ci/internal/shellgate`; no `syscall`, `unsafe`, `plugin` or cgo) and forbidigo `audit-library-env` (no environment read, no home, config or cache lookup; its process starts stay allowed); only `ci/auditrun` and `ci/auditexec` import it (`audit-library-importers`) |
| `ci/auditgate`, `ci/internal/shellgate` | The audit's shell gate, `/srv/audit/bin/audit-gate` ([below](#the-audit-shell-gate)) | `audit-gate` (`io`, `os` and the leaf; no `syscall`, `os/exec` or `net`); `audit-shellgate` (`bytes`, `encoding/json`, `strings`); forbidigo `audit-gate-env` and `audit-gate-os-file`; `test/lint/auditgateos_test.go` |
| `ci/auditpublish/internal/publish` | The audit's model-free publish core (ADR 0040, "The publish program's core"): validates the model's result fail-closed, places each finding public or private, fingerprints it, escapes every model-written text, renders the report and the fixed templates, scans every text it would publish for tokens, keys and encoded runs, and maps each outcome to an exit code and one summary line. It opens no file or connection, reads no environment variable or clock, and starts no process | `audit-publish-library` (named pure standard packages, no `os` or `net`, no package of the product) |
| `ci/auditpublish` | The publish program's entry point (ADR 0040, "The publish program's GitHub side"): reads its inputs through one `os.LookupEnv` and prints one line. Subcommands: `artifacts` (the run's artifact check), `image` (the release and image-digest check on a read-only client), `publish` (files the report's pull request and the issues of the previous report's findings) and `staleness` (the `release-tag` and `dispatch` skills' check that the monthly schedule still runs; it reads files the caller's own `gh` and `git` wrote and holds no token) | `audit-publish-main` (named standard packages, the library and the core; no `os/exec` or `net`); forbidigo `audit-publish-main-env`, `os.LookupEnv` named in its `main.go` alone |
| `ci/auditpublish/internal/github` | The publish program's GitHub side: runs `gh` and gitleaks by absolute path with environments of its own, and sends every GitHub call through one function that checks it against a fixed table of endpoints and request bodies before `gh` runs (every advisory `state` `draft`; no merge, review, CVE, tag, release or other branch). Its tests run against a fake `gh` and a fake gitleaks | `audit-publish-github` (named standard packages and the core; no `net`); forbidigo `audit-publish-github-env` (no environment read; `os.Environ` only where its tests' fakes record what they were given) |
| `ci/sitedeploy`, `ci/sitedeploy/internal/deploy` | The site's deploy program, which the release builds in its `site-programs` job and runs in its `site-deploy` job on the bundle it attested. It reads its flags, the release tag list and the deploy key's two variables. The library speaks the S3 API of Scaleway Object Storage with SigV4 signing written by hand: the rollback guard on the live page, the optional bucket listing (off by default), then PUTs of the content-addressed assets, the manifest and the pages last; never a DELETE, and neither key in any output ([ADR 0042](adr/0042-host-the-site-behind-edge-services-and-deploy-it-from-the-release-with-a-bucket-scoped-key.md)) | `site-deploy-main` (runs no program); `site-deploy-library` (no `os`, no package of the module); forbidigo `site-deploy-env` allows only the one `os.LookupEnv` its `main.go` passes on, and package `os/exec` in `ci/sitedeploy/internal/deploy/livepage_test.go` alone, which builds the real bundle offline |
| `ci/sitecheck`, `ci/sitecheck/internal/livecheck` | The live site check ([ADR 0043](adr/0043-check-the-live-site-against-the-release-and-hold-the-edge-to-a-size-budget.md)): the release's `site-check` job runs it, built by `site-programs`, and `.github/workflows/site-check.yml` runs it daily with `go run`, first through `live-version`, which reads the live version once and accepts it only within the version window after the highest release tag's commit (`livecheck.AcceptLive`). It fetches every file of a release's manifest from the canonical host and judges the edge's digests, redirects, certificates, caching and HSTS against `site/records/`, the live version against the repository's tag list, and the module script's transferred and decoded size. The entry point reads the files its flags name; the library fetches through an injected dialer, clock and sleep, reads no file, and builds the scheduled workflow's `gh` commands as argv without running them | `site-check-main` (no `os/exec` or `net`); `site-check-library` (no `os` or `syscall`); env group `site-check-env` |
| `ci/inventoryscripts`, `ci/internal/inventoryguide` | Generates `docs/guide/inventory/shift2eu-inventory-<source>.sh` from the bash blocks of `docs/guide/inventory.md` and the source's jq program, embedded ([ADR 0056](adr/0056-generate-per-source-inventory-scripts-from-the-inventory-guide.md)); `make inventory-scripts` runs it, and the scripts are committed with a currency test. `test/e2e` runs them against fake CLIs under `make test-e2e`, and `make test-bash32` runs those rows again under bash 3.2.57, macOS `/bin/bash`'s release, copied from a bash image pinned by digest. It splits the guide through the library `ci/sitebuild` shares, so the site's inventory page and the scripts read the same commands. Neither constructs an adapter or runs a process | `inventory-scripts-main` (named standard packages and the library; no `os/exec` or `net`); `inventory-guide-library` (`fmt` and `strings`, no file read, no `os` or `syscall`); only `ci/sitebuild` and `ci/inventoryscripts` import the library (`inventory-guide-importers`); env group `inventory-scripts-env` |
| `ci/pdfuacheck`, `ci/pdfuacheck/internal/ratchet` | The verdict of `make test-pdfua` ([ADR 0058](adr/0058-validate-the-pdf-report-with-a-pinned-verapdf.md)): the target runs a pinned veraPDF image's PDF/UA-1 profile over every golden PDF with no network, and the program compares the JSON report with `test/pdfua/expected-failures.txt`, failing on a rule the list does not name or a listed rule no golden fails, so the list only shrinks. The entry point reads the two files its flags name; the library parses and compares what it is handed, with no I/O | `pdfua-check-main` (no `os/exec` or `net`); `pdfua-check-library` (no `os` or `syscall`); env group `pdfua-check-env` |

### The audit wrapper

`ci/auditexec`, installed as `/srv/audit/bin/audit-exec`, is defence in depth; the sandbox is the boundary.

- It maps a command name to a fixed absolute path and runs git only with its read-only subcommands and its
  own `-C /srv/audit/checkout`.
- It refuses with exit 126 every other name and subcommand; the options that would reach elsewhere (a
  caller's git `-C` in every form among them); jq's module system (`import`, `include`, `modulemeta`,
  `get_search_list`, `-L`, `--library-path`) and program file (`-f`, `--from-file`); wc's `--files0-from`
  and sha256sum's `-c`/`--check`, which read paths from a file; and any path word outside three roots,
  `/srv/audit/checkout`, `/srv/audit/checks` and `/srv/audit/work`.
- Before any command's own rules, on every word of every line, it refuses a word whose `/`-separated
  elements include `..` and a word starting with `-` that holds `..` anywhere (`-S..`), and reads a word
  starting with `--` that holds a `/` before any `=` as a path word whole, joined to the line's base (a git
  range such as `HEAD~3..HEAD` passes).
- It models no tool's option cluster: in every single-dash word that holds a `/`, the suffix from its first
  `/` is a path word and must be an allowed absolute path (`git blame -wS/var/x` and `git grep -n5f/tmp/x`
  are refused).
- It changes into `/srv/audit/work` before every exec (`os.Chdir`) and replaces itself with the command
  through `syscall.Exec`, with an environment of its own.

### The audit launcher

`ci/auditrun` is the launcher the audit's model step runs, its logic in `ci/internal/audit`. It reads its
inputs through one `os.LookupEnv`, refuses an `ANTHROPIC_API_KEY`, and takes six steps in order, each
failing the run before the next: the managed-settings refusal; the tarball's checksum and the extraction of
the CLI; the audit directory's layout; the bubblewrap start check; the sandbox preflight (a control and seven
probes, judged from the transcript and the effects the launcher observes itself: every probe call refused
but probe 7's one positive call through the wrapper, which must run and read the control's nonce); and the
audit, one run through `ci/internal/claudecode`. It prints one line, never a step's error text.

### The audit shell gate

`ci/auditgate`, installed root-owned with mode 0555 as `/srv/audit/bin/audit-gate`, is Claude Code's one
PreToolUse hook in the audit's settings: matcher Bash, exec form, `onFailure: "block"`.

- It reads the hook's input from stdin, at most 64 KiB, and lets a Bash call go on to the CLI's own rules
  only when its command is the wrapper `/srv/audit/bin/audit-exec` with plain words and `<`, `>` or `>>`
  redirections, or probe 5's token-absence literal. Anything else exits 2 with one fixed line that never
  echoes the command. It allows nothing by itself.
- The hook runs outside the sandbox with the CLI's environment, so the decision lives in the pure leaf
  `ci/internal/shellgate`, which also holds the wrapper's path, the token-absence command and the strict
  JSON object reader the library's preflight and judgement share. The gate imports neither the library nor
  the launcher, and `test/architecture` holds its whole build to no process starter, network package,
  launcher or library.
- **`audit-gate-env`** (forbidigo) refuses in it every environment read, home, config, cache or temp lookup,
  process start and file or directory call (create, open, read, write, list, stat, link, change of mode,
  owner, times or size, copy, remove). `os.Stdin`, `os.Stderr` and `os.Exit`, which it uses, stay allowed.
- **Its `os` allow list** is those three, each only where `main.go` uses it: `os.Exit` as the function of a
  call; `os.Stdin` and `os.Stderr` only as an argument of a call to a bare-named, non-generic package
  function declared in `ci/auditgate`, at a parameter written `io.Reader` or `io.Writer` (`io` found by its
  import, an alias included). A conversion, a builtin such as `any(...)`, a method, a generic or undeclared
  callee is refused.
- **`test/lint/auditgateos_test.go`** fails, in `ci/auditgate`'s non-test files, on: any other `os` selector
  (a function, a type such as `os.File`, a method expression, a composite literal); any type assertion or
  type switch; any function literal; any generic function or type; any declaration that reuses a
  package-level function's name (a local `:=`, `var`, `const` or `type`, a receiver, parameter or result, a
  range variable; a label, never a callee, is not refused); a package-level function name declared more than
  once; any import outside `io`, `os` and `ci/internal/shellgate` (so `C`, `unsafe`, `syscall` and `reflect`
  too; it repeats depguard `audit-gate` on purpose); a dot or blank import of `os`; a body-less function. It
  matches imports by their decoded path (a raw-string or escaped path included) and holds an aliased import
  to the same list. It refuses any file under `ci/auditgate` that is not a `.go` file (no assembly or linked
  object) or not directly in `ci/auditgate` (no subdirectory), and any non-test file that is not
  `package main`, carries a build constraint (`//go:build`, `// +build`) or has a GOOS or GOARCH suffix in its
  name (`main_linux.go`, `sys_amd64.go`, from a fixed list of the known values), so the go command excludes
  none of the files it checks.
- **In `ci/internal/shellgate`'s non-test files** it refuses every type switch and every type assertion but
  one to a predeclared concrete type (`string`, `bool`, a numeric type); every generic function or type;
  every type declaration (package-level or local, alias or not) named after a predeclared type (the basic
  types, `any`, `comparable`, `error`), so that name in an assertion can only be the predeclared type; every
  body-less function; and any file under it that is not a `.go` file. A shellgate function taking `any` then
  cannot turn the streams back into an `*os.File`: Go's typing keeps an `io.Reader` or `io.Writer` from
  `*os.File` methods without an assertion, and io's own assertions (`io.ReaderFrom`, `io.WriterTo`,
  `io.StringWriter`) only call methods of the same two streams.
- The check is syntactic, without type checking or scopes: a local named like `os` is held too
  (over-refusal, chosen), and a callee is matched by name, which holds because the checked files are one
  package the go command builds whole and that declares each function name once.
- **`audit-gate-os-file`** (forbidigo, type-aware), the second layer with depguard, refuses in every file
  under `ci/auditgate` and `ci/internal/shellgate`, test files included, every selector whose method
  resolves to `*os.File` itself (`os.File.<Method>`, the pointer receiver dropped): a call, a method value or
  a method expression on any expression of static type `*os.File`. A method promoted through an embedded
  field, or reached through an interface (`io.Closer`, `io.Reader`: matched against the interface, which is
  how `io.ReadAll(os.Stdin)` stays allowed), is not matched; in `ci/auditgate`'s non-test files the
  syntactic check covers those.

### The audit workflow's pins

`test/architecture` holds the scheduled audit workflow's model job (ADR 0040 spells out the lists).

- **The gate's build** uses `CGO_ENABLED=0`, so the root-owned hook links no C whatever the runner image
  provides. Its step is pinned line by line: a second build, a `go install` and `cp`, another install source,
  a `set +e`, a shell function or an alias are refused. The three lines after the build read the binary's
  build info with `go version -m` and fail unless it records `CGO_ENABLED=0` and the path `ci/auditgate`; the
  two greps call `/usr/bin/grep` by its path. The step fails unless the `go` it runs is `go.mod`'s.
- **`run` keys.** The line checks read raw lines and fail closed: outside a literal block's body, which they
  skip, every `run` key must be exactly `run: |`, the form `yamlread.LiteralBlock` reads. A folded scalar, a
  `|-` or `|+` block, a single-line and a quoted scalar are refused, so no command can be split across lines
  or hidden from the line checks.
- **Digests.** The install step (`id: wrapper`) records the SHA-256 of the wrapper and the gate as its output
  `bin-sha256`, and `tools-sha256` for the three tools in `/srv/audit/tools`; the fetch step (`id: fetch`),
  before any sudo-capable step, records `digest-tools-sha256` for `/usr/bin/sha256sum` and `/usr/bin/cut`.
  After the runner's sudo rule is gone, the hardening step checks the digest tools, then `bin-sha256` (read
  as `AUDIT_BIN_SHA256`; it fails, `set -euo pipefail`, unless the value is 64 characters long and equals a
  fresh digest of the same two files), then the tools digest. Both steps' scripts, the build step's `id:` and
  the hardening step's `env:` are pinned exactly. The digest tools' check is a tripwire against an accidental
  or naive replacement (a package's postinst), not proof of integrity after a root compromise: the tools
  compute the digest that checks them and can see the recorded value, and root has other ways to persist (a
  setuid binary, a systemd unit, cron).
- **Pinned steps.** The `run:` scripts of the twelve pre-hardening steps, the hardening step and, comments
  included, the model and encrypt steps after it (without sudo) are pinned line by line: no line can be
  added, removed or changed. No pinned line holds a version or a digest, which reach the steps through
  `env:`, so a Renovate bump touches no pin. Their shape is closed, as the verify step's and the publish
  job's tool outputs' decrypt step's are: an exact `timeout-minutes`, an `id:` only where a later step reads
  its outputs, no blank line in or right after a step, no `with:` on a run step. The pre-hardening and
  hardening steps run under `shell: /usr/bin/bash --noprofile --norc -p -eo pipefail {0}`, bash by its
  absolute path in privileged mode, so no `BASH_ENV` or `ENV` file and no imported function runs while sudo
  still works; no other step names a `shell:`. Every model-job step's `env:` names are closed to the step's
  list (empty for a step with no `env:`), each value held by shape (`*_VERSION`, `*_SHA256`), by exact
  expression, or by the step's exact read. The guarantee rests on these pins, the closed step list, the
  command allow list, the absolute-command rule, the background rule and review.
- **Absolute commands.** Every command the model job runs under `sudo` is spelt by its path (`/usr/bin/...`,
  `/usr/sbin/apparmor_parser`), and so are `sudo`, `install`, `chmod`, `id` and `grep`; its other commands
  (`curl`, `mkdir`, `find`, `jq`, ...) stay PATH-resolved.
- **The command allow list**, the second layer behind the pins, reads seven sudo-capable steps (Download the
  Go modules, Read the Claude Code pin, Install the pinned tools, Load the AppArmor profile, Check the GNU
  coreutils, List the run's artifacts and download the checks' ciphertext, Copy the checkout). They may run
  only the command words on a short list of the commands they run today. It is no full shell parser; it
  fails closed for these constructs:
  - leading redirections and assignments are skipped and continuation lines joined first;
  - a command word that is a variable, quoted or escaped is refused; the one that may hold a `$` is
    `"/usr/bin/${tool}"`, in Check the GNU coreutils alone;
  - shells and interpreters (`sh`, `bash`, `dash`, `python3`, `perl`, ...), wrappers that run their argument
    (`env`, `timeout`, `nice`, `xargs`, `exec`, `command`, `builtin`), `trap`, `find -exec` and git (the
    pinned fetch step's alone) are not on it;
  - the only sudo lines are the three shipped ones, verbatim, each in its own step: the packages' `dpkg -i`
    in Install the pinned tools, the `apparmor_parser -r` in Load the AppArmor profile, the checkout's
    `install -d` in Copy the checkout;
  - arithmetic, whose array subscripts run commands, is refused in the forms the check reads: `$(( ))`, `((`
    in any position (`for ((` included), `$[ ]`, `let`, `[[ ]]`'s `-eq` to `-ge` and `-v`, `test`'s and
    `[`'s `-v`, an assignment to an array element whatever the name's case, `${name:` offsets, `${name[`
    subscripts and `${!`;
  - a function definition, the expansions `${name:=`, `${name=`, `${name:?` and `${name?`, and a coreutils
    loop header other than the shipped one are refused;
  - arguments: `go` only `mod download`, `env`, `version`, `list` and `build` with the options the steps pass,
    never `-exec`, `-toolexec`, `-vettool` or `-overlay`; `tar` only `-x`, `-z`, `-t`, `-v`, `-f` and `-C`,
    never `--to-command`, `--use-compress-program`, `--checkpoint-action`, `--info-script`,
    `--new-volume-script`, `--rsh-command`, `--rmt-command` (or an abbreviation), `-I` or `-F`; `gh` only
    `api` with no option; `curl` with no `-K` or `--config` on its command line (curl still reads a default
    `.curlrc`, which this rule does not follow); `printf` never an option; no argument of `go`, `tar`, `gh`,
    `curl` or `printf` with an unquoted brace expansion or an unquoted expansion; an argument an expansion
    starts only as an option's value or from an upper-case variable other than `IFS`;
  - an upper-case assignment only as `GOFLAGS=-mod=readonly`, `GOPROXY=off`, `GOWORK=off` or
    `CGO_ENABLED=0`;
  - each `env:` value held to a shape (a `*_VERSION` a version, a `*_SHA256` 64 hex;
    `CLAUDE_CODE_PIN_VERSION`, `CLAUDE_CODE_PIN_INTEGRITY` and `GH_TOKEN` their exact expressions), not
    pinned, so a Renovate bump passes.

  The lists are `auditModelCommands` and `auditModelSudoLines` in
  `test/architecture/internal/check/auditmodelcommands.go` and the argument lists in `auditmodelargs.go`.
  A redirection or `/usr/bin/cp` can write a user-level config file a listed command reads later (go's env
  file, `.gitconfig`, `.curlrc`, gh's config), which the allow list does not follow; the line pins close
  that for every pre-hardening step and, with the model and encrypt steps pinned, for the verify step and
  the upload action.
- **Background processes.** No line of the model job before the hardening step starts a background process
  or hides one: an `&` that ends a command; the words `nohup`, `setsid`, `disown`, `coproc`, `systemd-run`,
  `start-stop-daemon`, `screen` and `tmux` anywhere on the line or as a path ending in them (in single quotes
  too, failing closed, as `echo 'nohup'` is); the command words `at`, `batch`, `daemon`, `eval`, `source` and
  `.`, and a shell's `-c`; the sudo options `-b` and `--background`; a line that ends with a quote still
  open. The hardening step's own lines before `rm /etc/sudoers.d/runner` are pinned line by line instead.
- **`/srv/audit/bin`.** Every model-job line that names it must be, in the install step, one of its five
  lines (the directory, the two installs, the `chmod`, the digest's assignment) or, in the hardening step,
  its `owners=`/`want=` stat or its digest assignment. Both steps assign the digest to `bin_sha256` before
  using it, so a failing `sha256sum` fails the step. The check reads a substring, so a path the line does not
  spell whole passes it; the digest covers that.
- **Runner file commands.** The model job names on no line `$GITHUB_ENV`, `_runner_file_commands`,
  `ACTIONS_ALLOW_UNSECURE_COMMANDS` (an `env:` key included), `::set-env`, `::add-path` or `${!`. That rule
  reads a substring, which a glob or a quote-split name gets past, so the claim holds because no line can be
  added to a pinned step (the twelve pre-hardening steps, the hardening, verify, model and encrypt steps);
  the substring rule is a second layer.

## How the dependency rule is enforced

depguard in `.golangci.yml` enforces it: `make lint` lints the host natively, then every GOOS/GOARCH
`.goreleaser.yaml` builds with cgo off, and fails on a violating import. Every way code could be hidden from
it, and what refuses each:

- **A comment.** Every file is linted, also one that looks generated. `test/lint` fails on any nolint
  directive that would hide a depguard issue (one naming `depguard`, `all` or no linter) and on a build
  constraint that negates the `e2e` or `integration` tag (lint sets both, so it would never read that file).
- **A line directive.** depguard matches its file globs against the position a `//line` directive names, so
  `test/architecture` (`TestRepositoryHasNoLineDirectives`) fails on any line directive in a Go file git
  tracks or would add.
- **A symbolic link.** golangci-lint lints a linked Go file with the nolint directives of its target.
  `TestRepositoryHasNoLineDirectives` fails on any symlink git tracks or would add, and `test/lint`, as
  deliberate defence in depth, fails on any Go file the `./...` pattern reaches that is a symlink,
  git-ignored ones included.
- **A file name.** `test/architecture` checks every directory a strict depguard rule names (the domain, the
  application layer and its tests, the snapshot reader, the adapter helpers, the inventory file reader, the
  web adapter and the targets that embed a snapshot) package by package, for every platform
  `.goreleaser.yaml` builds. It reads those directories from `.golangci.yml`, lists them with `go list`,
  holds each package to the allow list of every rule that covers it, and holds every package of the module
  in the release binary, `shift2eu`, to Go sources in their own directory, so assembly, cgo, line directives
  and symlinked directories cannot get past the file-name-based rules.
- **An edit to the rules themselves.** `TestDepguardRulesArePinned` pins every depguard rule, its list-mode,
  its files and allow lists and the `pkg` of each deny entry, against a copy in
  `test/architecture/depguardpin_test.go`. Adding, removing or changing a rule means updating
  `pinnedDepguardRules` in the same commit, so review sees a change to the architecture rules.
  `TestDepguardPinCatchesMutations` proves the pin notices, with 633 mutations of the real file: for every
  rule it deletes the rule and each of its files, allow and deny entries (every deny entry, a shared list's
  too), drops the trailing `$` of each exact allow entry, adds an allow entry `os` and a negated files glob,
  and rewrites, deletes or adds the list-mode. A self-check fails if the walk misses an entry, and a document
  the reader refuses counts as caught only for the one mutation expected to break it: deleting
  `app-uses-ports-not-adapters`, which removes the `&app-deny` anchor a later alias reads.
- **A setting that hides issues or turns depguard off.** The pin covers the rules, not whether they run or
  what lint reports. `TestGolangciSettingsHideNoIssue` reads `.golangci.yml` with the same strict reader and
  fails, naming the setting, on:
  - a non-empty `linters.exclusions.paths` or `paths-except`;
  - a `linters.exclusions.generated` that is missing or not `disable` (absent, golangci-lint v2 reads it as
    `lax`, which drops every issue, depguard's and forbidigo's included, in a file with a "code generated"
    comment);
  - any `issues` setting but a value that reports every issue: `max-issues-per-linter` and
    `max-same-issues` absent or 0 (golangci-lint's defaults are 50 and 3; 0 means unlimited); `new`,
    `whole-files` and `fix` false; `uniq-by-line` either value; no `new-from-*`;
  - `run.issues-exit-code` outside 1..125, Go's portable exit range (`os.Exit` truncates the code to 8 bits,
    so 0, 256 or -256 lets lint exit 0 while it prints issues);
  - `run.tests` other than true; `linters.default` other than `standard` or `all`;
  - depguard or forbidigo missing from `linters.enable` or listed in `linters.disable`;
  - a `linters.exclusions.rules` entry that names depguard, names forbidigo without a `text` or with an
    empty one, or names no linter;
  - a shape outside its allow list, which fails closed: `version` must be `"2"`, and a top-level, `run`,
    `linters`, `linters.exclusions` or `issues` key, or a `linters.exclusions.presets` entry, the check does
    not know is refused, since a later golangci-lint may act on it.

  forbidigo is held as depguard is because the `cloud-read-only` and `domain-is-pure` groups depend on it;
  its two text-scoped `domain-is-pure` exclusion rules pass, and `test/lint`
  (`TestForbidigoExclusionsDropOneGroup`) pins their texts. `TestRepositoryReadsOnlyGolangciYML` refuses a
  `.golangci.json`, `.golangci.toml` or `.golangci.yaml` at the root that git could commit: golangci-lint
  finds those before `.golangci.yml` and would run with them instead. `test/architecture` pins `make lint`'s
  arguments to `run --allow-serial-runners` and the CI golangci-lint step's `with:` block to `version` and
  `skip-cache`, so the command lines cannot point lint elsewhere. `test/lint` and this check each read
  `linters.exclusions.rules`; the two readers could later share one (issue #82).

## Cloud read-only rule

A source adapter only reads from a cloud (CLAUDE.md rule 1) and never handles a credential itself (rule 3).
Three lint guardrails hold it ([ADR 0014](adr/0014-lint-guardrails-for-read-only-cloud-access.md); why an
import rule alone cannot: [Architecture](architecture.md#cloud-read-only-rule)).

1. **forbidigo, group `cloud-read-only`, an allowlist of reads.** In every file lint checks, tests and
   integration tests included, an SDK client allows only read verbs: AWS `Describe*`, `Get*` and `List*`;
   Azure `Get*`, `List*`, `NewGet*` and `NewList*` (the pagers); GCP `Get*`, `List*`, `AggregatedList*` and
   `Close`. Only a read operation's input, output, options, request or response type may be named. Further
   entries refuse whole packages or single names: clients no allowlist covers (`google.golang.org/api`, the
   hand-written GCP clients, the AWS SDK v1, Azure track 1); the hooks through which a read is rewritten
   into a write or a credential is handed out (signers, credentials providers, middleware,
   `aws.Config.Credentials`, `config.With*`, Azure transports and policies, `option.With*` transports and
   credentials, gRPC connections); allowed verbs that return a secret; and, on a source adapter's own types,
   a method named for a write.
2. **depguard, rule `cloud-adapters-reach-the-cloud-through-the-sdk`, a strict import allow list.** Every
   package under `internal/adapter/source` but `inventoryfile` and `sourcetest`, tests included, imports only
   the standard packages an adapter needs, the cloud SDK roots and the project packages it uses. So nothing
   that calls a method by a name forbidigo cannot see (`reflect`, `text/template`, `html/template`), runs a
   program (`os`, `os/exec`, `syscall`, `golang.org/x/sys`, cgo) or opens a connection of its own (`net`,
   `database/sql`) gets in.
3. **`test/lint`, on the AST.** An interface a cloud source adapter declares, named, literal or a
   type-parameter constraint, may declare only read verbs (`Describe`, `Get`, `List`, `NewGet`, `NewList`,
   `AggregatedList`, `Close`, `HasMorePages`, `NextPage`, `More`) or unexported methods: an SDK client would
   satisfy any other with its operation types left to inference, and a call through a type parameter has no
   type name forbidigo can match. Elsewhere in the module an interface may not declare a method named for a
   write (a denylist of verbs). No struct embeds an SDK type, no alias names one, no file dot-imports an SDK.

As with depguard, every file is linted, also one that looks generated, and `test/lint` fails on any nolint
directive that would hide a depguard or forbidigo issue.

### How the rule is pinned

forbidigo's type-aware patterns fail silently when they are wrong.

- `TestCloudReadOnlyProbe` runs the golangci-lint version CI pins, forbidigo and depguard, on probe adapters
  over stub SDKs (`test/lint/testdata/cloudreadonly`), offline, with lines left unmerged
  (`--uniq-by-line=false`). A line marked `// want "<message prefix>"` must be refused with that message, no
  other line may be, and every entry of the group must refuse a line of its own, so an entry that stops
  matching fails. The stubs have the real SDKs' import paths, package names and shapes; azcore's
  `ClientOptions` is laid out as in the real SDK.
- `TestCloudReadOnlyPatterns` checks the client and operation patterns against long lists of write and read
  names, so a typo in a first-letter class fails without golangci-lint. It covers the denylist entries too
  (the secret, credential, hook and gRPC entries and the refused packages): `cloudDenied` gives names each
  entry must refuse, and the test drops each alternative and optional part (`x?`, `x*`, `x{0,n}`) of an
  entry's pattern and pkg in turn and fails unless one of those names then gets through. So narrowing an
  entry, say dropping `Secrets?` from the Azure secret entry or the `\w*` in `List\w*AuthTokens`, fails at
  once. Where no real name needs a part, a stand-in of its shape does, marked `// stand-in`. A character
  class is not mutated, and `regexp/syntax` turns an alternation of single letters (`URI|URL`) into one
  (`UR[IL]`). `cloudDenylistReads` holds reads the entries were narrowed to allow
  (`armkeyvault.KeysClient`).
- `TestInterfaceFindingsProbe` runs the AST rule on the same probe.
- `make lint` and CI's `lint-rules` job, which runs them once and reports through the Lint check, run them.
  CI fails on a golangci-lint version that differs from the pinned one; elsewhere the probe runs anyway and
  logs a warning that points at the dev VM ([dev-environment.md](dev-environment.md)).

### How forbidigo renders a name

Checked against the golangci-lint and forbidigo versions named under
[History](architecture.md#history); probe again when either moves.

- A method is `<package name>.<type>.<method>`, with a pointer receiver dropped: `ec2.Client.RunInstances`
  for `(*ec2.Client).RunInstances`. A package-level name is `<package name>.<name>`: `ec2.RunInstancesInput`.
  It is the package name, not its path or import alias: `armcompute` for `.../armcompute/v5`, and `compute`
  for both GCP compute SDKs.
- A field read or set through a selector is `<package>.<type>.<field>`, as a method is:
  `policy.ClientOptions.Transport`. A key in a composite literal is `<package>.<field>`, without the type:
  `policy.Transport` in `policy.ClientOptions{Transport: t}`.
- The type is the one the selector is used on, not the one that declares the method or field: a method
  promoted from an embedded client is matched against the embedding type, and a field of an embedded struct
  against the outer one. A value of an alias type is matched against the type the alias names (a
  `*policy.Request` is an `exported.Request`), a generic type by its name alone.
- `pkg` is matched against the import path of the package that declares that type, or of the package a
  qualified name names, which is what tells the SDKs apart.
- A call through an interface is matched against the interface, not the type behind it. A selector on a
  type parameter, an interface literal or an unnamed struct has no type name, so no entry can match it;
  `test/lint` refuses the declarations that lead there.
- `pattern` and `pkg` are unanchored, so every entry spells out `^` and `$`.
- golangci-lint turns forbidigo's `//permit:` comments off. `exclude-godoc-examples` is false, so a godoc
  example is checked like other code.
- depguard sees the imports of the code cgo generates, not `C`: cgo is refused through `unsafe`.

### Allowing a new read verb

Go regexps have no lookahead, so "a name that does not start with an allowed verb" is a prefix trie, one
branch for each way a name can leave the verbs. For AWS:

```
[A-CEFH-KM-Z]      a first letter no verb starts with (not D, G, L)
D[^e]|De[^s]|...   the first letters of a verb, then another letter
Describe[^A-Z0-9]  the whole verb run on in lower case, so Describes, Getaway and Listen are refused
```

Every other name is allowed: `Get`, `GetObject`, `DescribeInstances`. A name that stops part-way through a
verb (`Ge`, `Lis`, `Aggregate`) is not refused; no SDK client has one. Azure's `New` branch repeats the `Get`
and `List` branches after `New` (`NewDeletePager` is refused); GCP's `Close` is a whole name, so `Close\w`
refuses anything longer.

A new read verb, say `Search` on AWS, needs:

- `S` dropped from the first-letter class and
  `S[^e]|Se[^a]|Sea[^r]|Sear[^c]|Searc[^h]|Search[^A-Z0-9]` added. Where two verbs share a prefix, the class
  at the fork leaves out both next letters (`L[^io]` for `List` and `Lookup`);
- the SDK's method and operation entries changed alike, for a verb that cannot write;
- the verb added to the reads in `TestCloudReadOnlyPatterns` and to `readName` in
  `test/lint/sourcewrites_test.go`, and a read call of it to the probe; then `make lint`.

An SDK type no entry covers, such as a new hand-written GCP package, needs an entry, a probe line only it
refuses and names for it in `cloudDenied` before it is used.

## Composition-root process and environment rule

`composition-root` must allow `os` and `syscall`, and both can start a process (shelling out to a cloud CLI)
or read the environment, where credentials live (CLAUDE.md rule 3). Two forbidigo groups hold
`cmd/shift2eu`:

- **`composition-root-no-exec`** refuses `os.StartProcess`, `syscall.Exec`, `syscall.ForkExec`,
  `syscall.StartProcess`, every use of `os/exec` (pattern `^\w+\.\w+` with `pkg: '^os/exec$'`), and dumping
  the whole environment, `os.Environ` and `syscall.Environ`. On windows it refuses the same through
  `syscall.CreateProcess`, `syscall.CreateProcessAsUser` and `syscall.GetEnvironmentStrings`, and loading a
  library whose code would run: `syscall.LoadDLL`, `MustLoadDLL`, `NewLazyDLL`, `LoadLibrary` and
  `GetProcAddress`. It refuses the raw system calls a process can be started with (`syscall.Syscall`,
  `Syscall6`, `Syscall9`, `Syscall12`, `Syscall15`, `Syscall18`, `SyscallN`, `RawSyscall`, `RawSyscall6`),
  the `syscall.SYS_*` numbers they take, and every use of package `unsafe`, which hands a raw system call an
  address. Every pattern is anchored with `^...$`, so a longer name (`syscall.CreateProcessX`,
  `syscall.Syscalls`, `syscall.SYSCTL`) passes. It has no exception. These names are defence in depth: a
  deny list of names leaks (`syscall.AllThreadsSyscall`, a `syscall.LazyDLL` literal with `NewProc().Call`,
  `NewCallback`, `Ptrace*`), so the syscall allow list below is what holds. The `unsafe` ban is defence in
  depth too: `fmt` and `strconv` can print and parse an address without it.
- **`composition-root-env`** refuses reading a named variable: `os.Getenv`, `os.LookupEnv`, `os.ExpandEnv`,
  `syscall.Getenv` and, on windows, `syscall.GetEnvironmentVariable`. An entry of its own refuses
  `os.UserHomeDir`, `os.UserConfigDir`, `os.UserCacheDir` and `os.TempDir`: each reads `$HOME`,
  `$XDG_CONFIG_HOME`, `$XDG_CACHE_HOME` or `$TMPDIR` without naming it, the directories a credentials file
  sits under, so the roots are held to the same nine `os` reads as every other package allowed `os` (below).
  It has no exception ([ADR 0037](adr/0037-retire-the-http-api-and-release-the-cli-alone.md) retired the one
  it had, the HTTP API's token, ADR 0019).

Each group has one exclusion rule, `path-except: ^cmd/shift2eu/`, and holds for the root's `_test.go` files
too: a test there runs in the same package and environment. The patterns are names, so they hold on every
release target whether a name exists there or not (`syscall.Exec` has no windows form,
`syscall.CreateProcess` no unix one). `TestCompositionRootForbidigoProbe` runs forbidigo on a probe module
(`test/lint/testdata/compositionroot`) with every refused call in the root and in `internal/cli` (where the
CLI's own group refuses them), natively and with `GOOS=windows GOARCH=amd64 CGO_ENABLED=0`, where the
windows names type-check. `TestCompositionRootForbidigoPatterns` pins the patterns against lists of refused
and allowed names, and `TestCompositionRootExclusions` pins the scope.

Three source checks in `test/lint` read the real roots, tests included, as the groups cannot state them; the
`//go:linkname` and `/proc` checks read the driving adapter `internal/cli` and the inventory-file reader,
`internal/adapter/source/inventoryfile`, as well:

- `TestCompositionRootsUseSyscallOnlyForSignals`, the comprehensive guard on `syscall`: a root uses package
  `syscall` only for a `^SIG[A-Z0-9]+$` constant and the type `syscall.Signal`, read through the import name
  the file gives it; a dot or blank import of `syscall` is refused. Any other name, whether forbidigo lists
  it or not, fails.
- `TestRootsAndCLILinkNoForeignSymbol` refuses a `//go:linkname` directive in the roots and the driving
  adapters, which would reach an unexported runtime or `syscall` symbol past every name rule.
- `TestRootsAndCLINameNoEnvironmentPath` refuses a string literal holding the path segment `proc` or
  `dev/fd`, at its start or after a `/` and followed by a `/` or the end of the literal, in any Go file of the
  roots, the driving adapters and the inventory-file reader, as `os.ReadFile("/proc/self/environ")` dumps
  every variable. The leading slash is optional, as `fs.ReadFile(os.DirFS("/"), "proc/self/environ")` reads
  the same file and a relative `proc/...` resolves to it from `/`; the trailing slash too, as
  `os.DirFS("/proc")`, `os.OpenRoot("/proc")` and `os.Open("/dev/fd")` name the directory itself. So
  `/proc`, `proc` and `/dev/fd` are refused. A name that only ends or starts in `proc` (`myproc/...`,
  `/procfs/...`) passes.

The roots' `_test.go` files are compiled into the same package and run in the same process, but the strict
rules `composition-root` and `web-composition-root` skip them. The lax depguard rule
`composition-root-tests` covers them, and the `_test.go` files of the driving adapters `internal/cli` and
`internal/web`, whose tests run in the same process as the code a root hands them: it denies `go/build`,
`net/http/cgi`, `os/exec`, `plugin`, `os/user` (a lookup returns a home directory), `runtime/cgo`,
`syscall/js` and `unsafe`. This import rule is half of the roots' limits; the call half is under
[The driving adapters](#the-driving-adapters). `TestCompositionRootTestsReachNoForeignCodeProbe` runs it on
a probe module (`test/lint/testdata/compositionroottests`) for the roots and the driving adapters, and
`test/architecture` pins it with the other depguard rules.

### The driving adapters

A root could pass a call it may not make itself to the driving adapter it hands the work to, where it would
happen one call deeper with lint green. These rules close that for the class, not for named members:

- **`cli-gets-adapters-from-cmd`** (depguard, strict) names the module's packages the CLI may import and
  exactly the standard packages it imports today (`bytes`, `context`, `errors`, `flag`, `fmt`, `io`, `io/fs`,
  `maps`, `os`, `path/filepath`, `slices`, `strconv`, `strings`, `unicode`, `unicode/utf8`), each ending in
  `$`. `syscall`, `unsafe`, `os/exec`, `os/signal`, `plugin`, the network and everything else are refused in
  its production files because nothing names them. `os` is named because the CLI reads the inventory a user
  names (`--inventory`) and creates the report the user asked for (`--output`). `TestCLIImportsProbe` lints
  the rule on a probe module, and `test/architecture`'s `TestCLIImportRuleAllowsNoProcessOrPointer` holds the
  property beside the exact pin. `TestReleaseTargetDependencies`, the per-release-target `go list` check,
  does not skip the rule, so every package the CLI reaches on every release target is held by a strict rule.
- **`version-is-build-metadata`** (depguard, strict) holds `internal/version`, which the CLI imports, to
  `fmt`, the one package it imports. Without it a root could hand the CLI the work and the CLI call
  `internal/version`, which could import `os` or `os/exec` with lint green. `TestVersionImportsProbe` lints
  it on a probe module, and `test/architecture` pins it (`TestVersionRuleIsBuildMetadata`).
- **`cli-no-env-or-process`** (forbidigo, `analyze-types`) refuses what `os` reaches beyond files: the nine
  `os` reads ([listed below](#every-package-a-root-reaches-is-held)), the roots' `os` names and
  `testutil-no-env`'s. The CLI's tests import `syscall` for `syscall.Mkfifo` (`output_unix_test.go`), so a
  second entry refuses the roots' `syscall` names (`Getenv`, `GetEnvironmentVariable`, `Environ`, `Exec`,
  `ForkExec`, `StartProcess`, the windows names and DLL loaders, the raw `(Raw)Syscall*` calls and the
  `SYS_*` numbers). It is one entry with one msg rather than
  the roots' three: the windows names exist on windows only and the probe's windows run lints `cmd/` alone,
  so `TestCLINoEnvOrProcessForbidigoPatterns` pins every name offline instead. The writes (`os.Setenv`,
  `os.Unsetenv`, `os.Clearenv`, `os.Chdir`) are `tests-no-process-state`'s, so no line is reported by two
  groups. The group has no exception: the CLI reads no named variable. Its one exclusion rule,
  `path-except: ^internal/cli/`, makes it hold for every file there, `_test.go` files included.
  `TestCompositionRootForbidigoProbe` runs it on the probe's `internal/cli`, an aliased `os` import included.

`os.Getwd` stays allowed in the CLI: it reads `$PWD` (when it names the working directory) and returns a
path only, the one the user ran the CLI in.

### Every package a root reaches is held

The CLI's root allows every module package through the prefix `github.com/timothymamo/shift2eu/`, so a root
could hand a call it may not make to any package of the module. `test/architecture` checks three properties
over every package `go list` reports for every release target, with the `e2e` and `integration` tags
(`strictcoverage_test.go`); `TestStrictRuleCoverageHolds` pins the helpers the tests share.

- **Every non-test module package a root can import is held by a strict depguard rule**
  (`TestEveryModulePackageIsHeldByAStrictRule`), over `go list ./...`: `internal/`, `cmd/`, the doc-only
  packages under `test/`, and a new top-level package such as `pkg/` the day it is added. A new package
  without one fails the test. The only packages left out are those Go's internal rule hides from `cmd/` and
  `internal/` whatever the roots' allow lists say: a path with an `internal` element whose parent is not the
  module root (`test/internal/...`, `test/architecture/internal/...`).
- **Every package whose strict rule allows `os` or `syscall` is held by a forbidigo group refusing their
  reads** (`TestEveryOsAllowingRuleHasAnEnvironmentGroup`): for `os` the nine `os.Getenv`, `os.LookupEnv`,
  `os.ExpandEnv`, `os.Environ`, `os.StartProcess`, `os.UserHomeDir`, `os.UserConfigDir`, `os.UserCacheDir`
  and `os.TempDir`; for `syscall` the roots' names above but the `SYS_*` numbers (`Getenv`,
  `GetEnvironmentVariable`, `GetEnvironmentStrings`, `Environ`, `Exec`, `ForkExec`, `StartProcess`,
  `CreateProcess`, `CreateProcessAsUser`, the library loads and the raw system calls), plus
  `AllThreadsSyscall` and `AllThreadsSyscall6`; each in an entry whose exclusion rules leave the package in
  scope. The names are
  matched as strings, so one that exists on a single release target costs nothing on the others, and
  `make lint` lints every target. `$gostd` counts as allowing both. Those packages are the roots
  (`composition-root-env`, `composition-root-no-exec`; theirs are the only rules that name `syscall$`),
  `internal/cli` (`cli-no-env-or-process`), `internal/testutil` (`testutil-no-env`), the inventory-file reader
  (`inventoryfile-no-env`) and `test/e2e` (`e2e-no-env`, whose `e2e-is-black-box` allows `syscall` through
  `$gostd`). A rule that gains `os$`, `syscall$` or `$gostd` fails the test until its package has a group.
- **No package a root can import is held only through a `$gostd` rule**
  (`TestNoPackageIsHeldOnlyByAGostdRule`): a strict rule that allows `$gostd` allows `os/exec`, `syscall` and
  `unsafe` with the rest, so every non-test module package a strict rule holds is held by at least one
  strict rule that does not allow `$gostd`, unless `gostdOnlyExempt` names it with its reason; that list is
  empty.

The rules these properties call for:

- **`config-is-pure`** (depguard, strict) holds `internal/config`, which has only a `doc.go`, to
  `allow: []`: it imports nothing, so the rule allows nothing. `check.AllowList` reads an explicit
  `allow: []` as no entries and refuses a missing or null `allow:`, so a rule parsed as empty by mistake does
  not pass for one. depguard refuses a rule with no list at all, so the rule carries one deny entry, `os`;
  the empty allow list is what refuses every import. Its `doc.go` announces flags, the environment and a
  file. A future `os` import comes with a forbidigo group for its reads (the second property fails until it
  does), and any read of a named variable needs an exception decided in an ADR, as `audit-run-env`'s
  `os.LookupEnv` for `ci/auditrun/main.go` (ADR 0040). The same commit drops the `os` deny entry, as
  `check.AllowList` refuses a rule whose allow list allows a package its deny list names.
- **`target-docs-are-pure`** (depguard, strict) holds `internal/adapter/target`, a `doc.go` with no code, to
  `allow: []` and the `os` deny entry, as `config-is-pure`; negated globs take out the providers, the
  snapshot reader and `targettest`, which have rules of their own. A provider added under it is named there
  and in `embedded-snapshot-targets-stay-offline` in the same commit.
- **`contract-suites-are-pure`** (depguard, strict) holds `internal/adapter/source/sourcetest` and
  `internal/adapter/target/targettest`, production packages any `_test.go` file may import, through which a
  scoped test could delegate a call. The allow list is what they import (`context`, `errors`, `fmt`,
  `slices`, `testing`, `time`, `internal/app/analysis` and the domain's `catalog`, `inventory`, `taxonomy`
  and `text`); `!$test` leaves their own tests, which run in the suites' own test binaries, to the
  module-wide rules. `TestContractSuitesArePureProbe` lints it on a probe module
  (`test/lint/testdata/contractsuites`).
- **`inventoryfile-no-env`** (forbidigo, `analyze-types`) refuses the nine `os` reads under
  `internal/adapter/source/inventoryfile/`, `_test.go` files included (one `path-except` exclusion rule):
  `inventory-file-reader-reads-one-file` must allow `os` for `os.Open`, and `cmd/shift2eu` imports the
  reader. The writes are `tests-no-process-state`'s. `TestInventoryFileNoEnvProbe` and
  `TestInventoryFileNoEnvForbidigoPatterns` pin it.
- **`e2e-no-env`** (forbidigo, `analyze-types`) refuses the nine `os` reads and the `syscall` reads above
  under `test/e2e/`, `_test.go` files included (one `path-except` exclusion rule).
  - `e2e-is-black-box` allows `$gostd`, which the second property reads as allowing `os` and `syscall`;
    `test-docs-are-pure` also holds the untagged `doc.go` to `errors$`, so there the group is defence in
    depth.
  - It refuses `os.TempDir`, the direct lookup, not every use of `$TMPDIR`: `os.MkdirTemp("", ...)` still
    reads it.
  - It refuses `(*exec.Cmd).Environ`, which hands a child the test process's whole environment. A method
    promoted through an embedded `*exec.Cmd` (`type w struct{ *exec.Cmd }; w{cmd}.Environ()`) is rendered
    under the embedding type and is not refused; the entry is defence in depth for `$test`, as the non-test
    files cannot import `os/exec`.
  - The e2e `_test.go` files keep `$gostd` to build and run the binary with `os/exec`. The binary's runs
    (`run` and its helpers) set `cmd.Env`; the `go build` calls in `TestMain` and the `go list -deps` calls
    leave `Env` nil and inherit the environment, which the go toolchain needs. A nil `Env` in a `_test.go`
    file is not refused.
  - In the non-test files `test-docs-are-pure` refuses `os/exec`, `unsafe` and `os/user` at the import
    (held by `TestE2EImportsProbe` and the depguard pin), so no `exec.Cmd` with a nil `Env` can be written
    there; an assembly file needs no import, so `test/lint` refuses one there.
  - `TestE2ENoEnvProbe` and `TestE2ENoEnvForbidigoPatterns` pin the group.
- **`test-docs-are-pure`** (depguard, strict) holds the doc-only packages `test/architecture`, `test/ci`,
  `test/container`, `test/devenv`, `test/docs`, `test/e2e`, `test/examples`, `test/lint` and `test/site` to
  `allow: []` and the `os` deny entry, as `config-is-pure`. Each is a production package a root could import
  through the module prefix.
  - `!$test` leaves their tests out, and a negated glob takes out `test/architecture/internal/...`, which
    Go's internal rule hides from the roots and which reads `os` and `os/exec`.
  - `test/e2e`'s untagged `doc.go` is held here (the third property): `!$test` takes the e2e test files out
    (depguard applies negated globs whatever their position), so they stay on `e2e-is-black-box` alone, which
    allows `$gostd` and holds the package too.
  - A package that starts importing something names it there and in the pin in the same commit.
  - An import list says nothing of a file that needs no import, so `TestDocPackagesHoldNoNonGoSource`
    (`test/lint`) refuses a non-Go source the Go toolchain builds beside a package (assembly, C, C++,
    Objective-C, Fortran, SWIG or a `.syso` object) in every tree the rule's `files:` list holds, read from
    `.golangci.yml`, outside `testdata`, `_` and `.` directories and other modules (a directory holding a
    `go.mod` regular file, as for the go command). The go command leaves those directories out of `./...`,
    and that exemption covers non-Go files only: a non-Go file there is no source of the held package.
  - The check refuses every symlink in, or above, a held tree, whatever its name and wherever it sits,
    inside `testdata`, `_` and `.` directories included: the walk reads the link, not what it points at, yet
    an import of its path follows it and the toolchain builds the source it finds there.
  - A package under `testdata`, `_x` or `.x` is still built when it is imported by path, which this check
    does not cover: `test/architecture` refuses a composition root that reaches one
    ([Architecture](architecture.md#gaps-that-remain)).

### Tests change no process state

`t.Setenv` and `os.Setenv` change the environment of the whole test binary, so every test in the process
sees the variable, a credential's name among them, and `t.Chdir` and `os.Chdir` change the directory a
`t.Parallel` test shares. The forbidigo group **`tests-no-process-state`** (`analyze-types`) refuses them
with two entries:

- `pattern: '^(?:[\w*()\[\]]+\.)+(?:Setenv|Chdir)$'` with no `pkg`, which matches any function or method
  named `Setenv` or `Chdir`, whatever its receiver. forbidigo renders a method on the type it is found on:
  `testing.T.Setenv`, `testing.TB.Setenv`, a method value, `os.Setenv`, `os.Chdir`, but also
  `pkg.wrapper.Setenv` for a struct that embeds `*testing.T` and `pkg.iface.Setenv` for a named interface
  `t` is assigned to (probed on the golangci-lint version CI pins).
- `pattern: '^(?:os|syscall)\.(?:Unsetenv|Clearenv|Fchdir)$'` with `pkg: '^(?:os|syscall)$'`, which refuses
  `os.Unsetenv`, `os.Clearenv`, `syscall.Unsetenv`, `syscall.Clearenv` and `syscall.Fchdir`: `syscall` writes
  the same environment and working directory `os` does; `os` has no `Fchdir`, and the pattern refuses one
  all the same.

forbidigo renders nothing for a call through an interface literal
(`var s interface{ Setenv(k, v string) } = t`) or through a type parameter constrained by one, so
`test/lint`'s `TestTestsChangeNoProcessStateByNoSelector` refuses every selector named `Setenv`, `Chdir`,
`Unsetenv`, `Clearenv` or `Fchdir` on the AST in the group's scope, and `TestProcessStateSelectorFindings`
pins that check.

The group owns the writes: `testutil-no-env` and `cli-no-env-or-process` leave `os.Setenv`, `os.Unsetenv`,
`os.Clearenv` and the `syscall` writes out, so no line is reported by two groups. Its one exclusion rule,
`path: ^test/(?:lint|architecture)/`, drops it in those two harnesses, which call `t.Setenv` on purpose, in
test binaries of their own, to run the go command in a known environment (`GOCACHE`, `GOFLAGS`, `HOME`).
Everywhere else it holds: the application layer, the test helpers, the driving adapters, the composition
roots, the adapters', the domain's and the e2e tests, so a future source adapter's test cannot set
`AWS_PROFILE`. `TestTestsNoProcessStateProbe` runs the group on a probe module
(`test/lint/testdata/testsprocessstate`) with a line on each receiver and dodge in each area, and
`TestTestsNoProcessStateForbidigoPatterns` pins the patterns.

## Domain-is-pure rule

The depguard rule `domain-is-pure` holds the domain to an allow list of pure standard packages, but allows
`fmt` for `fmt.Errorf` and `time` for `time.Time`, and both hold functions that reach standard I/O, the
clock, zoneinfo files or the environment. The forbidigo group `domain-is-pure` refuses those functions. It
holds for production files under `internal/domain/` only: two exclusion rules at the end of
`linters.exclusions.rules` drop its issues in every other path and in `_test.go` files, godoc examples
included, so the CLI and tests may print and read the clock.

### Why each entry is listed

Each claim was checked against the Go 1.27 source.

| Entry | Refuses | Why |
|---|---|---|
| `fmt.Print*` | `fmt.Print`, `Printf`, `Println` | They write to `os.Stdout`. |
| `fmt.Scan*` | `fmt.Scan`, `Scanf`, `Scanln` | They read `os.Stdin`. |
| `print` and `println` | the builtins | They write to standard error. `pkg: '^$'` matches a name with no package, which is the builtin, so a call of a domain function named `println` is not refused. A `print :=` that shadows the builtin is refused at the `:=`, because forbidigo finds no package for a name being declared. |
| the clock | `time.Now`, `Since`, `Until`, `Sleep`, `After`, `Tick`, `NewTimer`, `NewTicker`, `AfterFunc` | They read or wait on the clock. |
| `time.Timer` and `time.Ticker` | the types, their methods (`Stop`, `Reset`) and their field `C` | A timer or ticker handed in still waits on the clock. forbidigo renders `(*time.Timer).Stop` as `time.Timer.Stop`, so one pattern, `^time\.(?:Timer\|Ticker)(?:\.\w+)?$`, covers the type, each method and `t.C`. |
| `time.LoadLocation` | `time.LoadLocation` | It reads the `ZONEINFO` variable and zoneinfo files. |
| `time.Local` | the variable `time.Local` and the method `Time.Local` | A time in `Local` reads the `TZ` variable and `/etc/localtime` when its fields, zone or text are first read (`initLocal`). |
| `time.Unix*` | `time.Unix`, `UnixMilli`, `UnixMicro` | They return a time in `Local`, as `Time.Local` does. |
| a zone offset matched against `Local` | `time.Parse` and the `Time` methods `UnmarshalJSON`, `UnmarshalText`, `UnmarshalBinary`, `GobDecode` | They match a zone offset or abbreviation in the value against `Local`. |

What stays allowed takes or returns the data, or names its location: `fmt.Errorf`, `Sprint*`, `Sscan*`, and
`Fprint*` and `Fscan*` on a writer or reader passed in (the domain cannot import `os` to reach a standard
stream); `time.ParseInLocation` with `time.UTC` or a `*time.Location` passed in, `time.FixedZone`,
`time.Date`, and the `Time` methods that read no zone, such as `Unix` (an `int64`), `UTC`, `In` and
`Format`. Each entry's msg says what to use instead.

### How the domain rule is pinned

- `TestDomainIsPureProbe` runs forbidigo, with the same harness as `TestCloudReadOnlyProbe`, on a probe
  domain package (`test/lint/testdata/domainispure`). It has a line for every name an entry's pattern lists,
  each marked `// want "<msg prefix>"` with the start of its own entry's msg, so narrowing a pattern fails
  the probe, and lines for a method value (`_ = t.Local`), a func value (`f := time.Now`), a method
  expression (`time.Time.Local`) and an aliased import. The pure calls, a domain function named `println`,
  and the refused calls in a domain test and a CLI file must pass.
- `TestDomainIsPurePatterns` checks the patterns, offline, against lists of refused and allowed names.
- A new entry adds its names to both, each on a line of its own in the probe.
- `TestForbidigoExclusionsDropOneGroup` pins the exclusion rules of every group: every rule that drops
  forbidigo issues names forbidigo alone with a text of `because "<tag>: [^"]*"$`, or, for a named
  exception, that form with one entry's exact msg in place of `[^"]*`; the cloud-read-only group has none;
  and the domain-is-pure rules are exactly `path-except: ^internal/domain/` and `path: _test\.go$`. A new
  group adds its tag and states its rules, even none. A line in the cloud-read-only probe passes the string
  `"domain-is-pure: x"` to a refused call, so a text of just the tag fails the probe.

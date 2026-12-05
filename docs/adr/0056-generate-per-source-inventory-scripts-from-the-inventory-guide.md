# 0056. Generate per-source inventory scripts from the inventory guide

- Status: Accepted
- Date: 2026-12-02
- Amended: 2026-12-05, issue #884: `run_step` shows a step's captured stderr through the shared
  `show_err`, which replaces its control characters with `?` (Decision, Values the clouds and the
  visitor hand the script); issue #887: `show_call` does the same for the calls outside a step and
  the build's `jq`.

## Context

To assess a source, a platform engineer first builds an inventory. The only path today is the inventory
guide, `docs/guide/inventory.md`, and its copy on the site's inventory page: for AWS about 30 commands
per region, for GCP about 25 and for Azure about 15, copied one by one into a shell in the right order,
then `jq -n -f docs/guide/inventory/<source>.jq ...` from a clone or a downloaded program, then
`rm -r inventories/<source>`. Every step is a place to go wrong (a command skipped, a region forgotten,
a variable unset in the shell the next command runs in, the jq program missing), and a first assessment
that takes half an hour of copying loses most visitors before they see a report.

The commands are correct and tested: the read-only scan of the guide (issue #716) and the programs'
fixtures (issue #178). The guide is their one source of truth: `ci/sitebuild` reads the page's commands
from its bash blocks (issue #373), so the page carries no copy of them. Live discovery in Go
(`shift2eu discover`, the source adapters `internal/adapter/source/{aws,azure,gcp}`) would remove the
step altogether, and is not planned. PRD #828
([prds/828-inventory-scripts.md](../../prds/828-inventory-scripts.md)) asks for one script per source
that runs exactly the guide's commands with today's trust model; its decisions 1 to 3 and 8 are the
maintainer's, 2026-12-02, and this record holds them.

## Decision

Ship one bash script per source, `docs/guide/inventory/shift2eu-inventory-<source>.sh`, generated from
the guide's bash blocks with the source's jq program embedded, committed beside the programs and held to
them by a currency test.

### Shell scripts, not a Go binary (PRD #828 decision 1)

A visitor can read a script before running it, which keeps the page's promise, that every command only
lists, describes, gets or queries, checkable by the visitor. The trust model is today's: the visitor's
own `aws`, `gcloud` or `az`, signed in through the CLI's default chain, and `jq`, so credentials never
touch this project's code (CLAUDE.md rule 3). The scripts run bash 3.2 (macOS's `/bin/bash`) and later,
with BSD or GNU tools.

### The jq program is embedded (decision 2)

Each script is one file to download, verify and run, with no clone and no second download. The
generator embeds the program byte for byte as a quoted heredoc (`<<'SHIFT2EU_JQ_PROGRAM'`), which the
script writes to a file in a `mktemp -d` directory it removes on exit, and runs `jq -n -f` on it as the
guide does: no quoting of the program's single quotes, and no difference from the committed `.jq` file.
The generator refuses a program holding the delimiter line.

### Generated from the guide's blocks, committed with a currency test (decision 3)

- **The generator** is a CI program of its own, `ci/inventoryscripts`, run by `make inventory-scripts`,
  standard library only, held by the depguard rule `inventory-scripts-main` and the forbidigo group
  `inventory-scripts-env`. It is not part of `ci/sitebuild`: the scripts are needed in the repository and
  the release archive, not only in the site's bundle, and `ci/sitebuild` constructs adapters, which a
  script generator has no reason to reach.
- **The guide reading** (the heading and fence rules, the section's bash blocks, the split into
  commands) moves from `ci/sitebuild`'s package main to a library both import,
  `ci/internal/inventoryguide`, so the page and the scripts split the guide the same way. It reads no
  file: its callers hand it the guide's bytes (`inventory-guide-library`), and only `ci/sitebuild` and
  `ci/inventoryscripts` import it (`inventory-guide-importers`).
- **Committed, with a currency test.** The scripts are committed under `docs/guide/inventory/`, so a
  visitor can read them on GitHub at a release tag, the release archive ships them with no
  `.goreleaser.yaml` change (`docs/**/*`), and `dev/shellcheck.sh` lints them as every tracked `.sh`
  file. A test fails when a committed script is not what the generator writes from the current guide and
  programs, naming `make inventory-scripts`. `ci/sitebuild` copies the committed files; it does not
  generate.
- **How the blocks become a script.** Each collect command becomes one function, `step_<n>`, named by
  its comment, and is called as `run_step step_<n> <name>`, so a failed command is reported and the run
  goes on (PRD #828 decision 9). `run_step` runs the step in a subshell with `set -o pipefail`, so a
  failed call at a pipeline's head fails the step, and an ERR trap (`set -E`): a command that fails at
  the step's own level ends the step, so its later commands never run, `{ ...; }` groups included,
  while one that fails deeper, inside a loop the guide writes, only marks the step failed and the loop
  goes on, as the guide says its loops do. That holds for every loop, wherever it stands in the step: a
  loop in a pipeline runs in the pipeline's subshell, and the generator runs a loop that stands as a
  statement of its own in a subshell it adds around it, ended with `:` (`( <loop>; : )` over lines), so
  the subshell's own status, which under bash 5 is a failed last call's, is 0 and the step's later
  statements still run (it refuses a step whose later statement reads a variable such a loop assigns,
  since the value would not reach it). Not `( ... ) || :`: bash runs no ERR trap inside a command on the
  left of `||`, a subshell included, and no failed call in the loop would be marked. Every other loop
  the generator refuses, naming where it stands: one inside an `if`, a `{ ...; }` group, a `case` or one
  of the guide's helper functions (or after `&&` at a statement's top level) runs at the step's own
  level, where the trap's exit would end the step at the first failing iteration; "every loop goes on"
  thus holds for every loop the generator accepts. A
  failure the guide's commands handle fails no step, under bash 3.2 as under bash 5: every command
  substitution an assignment in command position assigns (`x=$(...)`, `x="$(...)"` as a command's first
  word: a statement's, or after `if`, `!`, `then`, `do`, `;`, `|`, `&&` or a line break inside a
  compound command) opens with `in_assignment`, which notes the substitution's level, and the trap marks
  nothing at that level. The generator reads the statement's quotes as its splitter does, so a
  substitution an argument holds (`echo a=$(...)`, which the trap marks at the step's level) and text in
  single quotes, the CLI's own, are left as the guide writes them; and it refuses a substitution
  assigned through `local`, `export`, `declare`, `readonly` or `typeset`, whose own status, not the
  substitution's, is the statement's, so a failure inside it would go unmarked. The assignment's own status carries the substitution's
  failure, so the trap still sees it one level up when the guide does not handle it; bash 3.2 runs an
  ERR trap inherited through `set -E` inside a substitution even where the guide handles it (`if !
  page=$(...)`), bash 5 does not, and without `in_assignment` a step whose guide line only warned was
  failed under macOS's `/bin/bash` alone (issue #848, found by `make test-bash32`, a step of CI's Test
  job that runs the fake-CLI rows under bash 3.2.57). The step fails on either; it warns, named in the end-of-run
  summary with exit 0, when it succeeds but writes to stderr, as the guide's paged list does when what
  it collected may be incomplete. `run_step` captures a step's stderr only, shown once the step ends;
  what a step prints to its stdout goes to the script's stdout and is never a warning (issue #845). A
  step may also note a line on fd 4, the script's stderr, which `run_step` opens outside the capture:
  shown at once, it neither warns nor fails the step. The GCP script uses it for a call whose API is
  not enabled in the project: the generator writes the script's `api_read` in front of every `gcloud`
  call of a step but the Cloud Asset listing, with the API the call needs, `api_read <service> gcloud
  <group> ...`, the service from the call's command group through a table of its own (it refuses a
  wrapped call whose group the table does not name), and refuses a step that runs `gcloud` outside command
  position, which the wrapper could not cover (it reads the plain word: `'gcloud'`, `"$VAR"` and
  `sh -c '...'` are residuals, some of which the read-only scan names too). A `SERVICE_DISABLED`
  answer comes back for an API never enabled and for one disabled after use, whose resources remain,
  so it proves nothing missing by itself. `api_read` notes `<step>: the <service> API is not enabled
  in <project>: none collected`, answers `[]` and succeeds only for a call that asks for JSON
  (`--format=json(...)`) whose error holds exactly one `ERROR:` line and no other reason, names one
  plain service name everywhere it names one, the service the generator wrote for the call (an answer
  naming none, or a dependency API such as Service Usage, fails), names the project only by
  the number the sign-in check read from `gcloud projects describe --format=json` (digits only, never
  printed; without it no answer is proven), and only when the run's own asset listing, a regular file,
  holds no asset of that service. Every other failure passes on as the bare call would, and a call that
  asks for a value runs as the bare call. A JSON call's stdout streams to its file rather than being
  held, as the bare call's does; a call failing this way has written nothing to it, since the API
  refused its first request, so `[]` is all it gives (issue #871). The AWS script is not wrapped: its
  guide's reads have no per-service enablement, `--region all` lists only the regions the account
  opted in to, and an account's `OptInRequired` must fail; that is decided from the guide's reads, with
  no captured answer behind it, as Azure's is. Azure's `MissingSubscriptionRegistration`
  (`az servicebus namespace list`, `az storage account list`) is a follow-up: no real captured answer
  yet to pin a matcher on. The script itself keeps
  `pipefail` on throughout. The statements of one step stand one after the other in the generated
  function, not chained with `&&`: the trap's exit at the step's level already runs a statement only
  when the ones before it succeeded, and bash runs no ERR trap for a command inside an element of a
  `&&` chain other than its last, so a failure in a loop or a group there went unmarked under both
  bashes (issue #848). A command whose comment starts `# Optional` runs only
  with `--with-optional`. The first command of each
  *Collect from ...* section, which sets the guide's variables, is replaced by the script's option
  handling; the generator holds that command's exact text and fails when the guide's changes, so a new
  variable cannot slip through unset. The *Build* command keeps its shape, with its `-f` path and its
  output path replaced by the embedded program's and `--out`'s. Since a step runs in a subshell, shell
  state the guide carries from one command to the next has to stay in one shell (milestone 2, GCP): a
  command that only assigns a variable (`types="$(jq ...)"`) and a command that reads a variable an
  earlier command assigned run in that earlier command's step, chained after it, and the generator
  refuses one whose step is not the one just before it; a command that only defines functions
  (GCP's `has() { ...; }`) makes no step and is defined once, at the script's top level, before the
  steps run.
- **One template, three sources.** The scripts share their text but for what their sources do
  differently: the help, the option naming what is collected (AWS `--region`, GCP `--project`, Azure
  `--subscription`), the tool check, the sign-in and the collect loop (AWS's per region, GCP's and
  Azure's once). GCP's project defaults to `gcloud config get-value project`, printed, and an empty one
  exits 2 (decision 12); the sign-in, `gcloud projects describe <project>`, also proves the project
  readable. Azure's subscription defaults to `az account show --query id --output tsv`, the guide's own
  read, which is then the sign-in; with `--subscription` the sign-in is a plain `az account show`, its
  answer discarded, so the CLI's current subscription is never read. The guide passes
  `--subscription "$subscription"` to every `az` call that takes one (decision 10), so the script
  never runs `az account set`. Azure's tool check adds `az extension show --name resource-graph`, a
  local read, made after `--out` is in place, as every CLI call is.
- **`--out` and the clean-up.** The script creates `<out>/<source>` with `mkdir` without `-p` on that last
  component and removes only a directory it created in that run. A `--out` whose `mkdir` fails (its
  parent is a regular file, say) exits 2 before any CLI call and removes nothing. A `--out` that is
  itself a symbolic link is refused, but a symbolic link among the *parents* of `--out` is allowed:
  macOS's `/tmp` is one. A `--out` that resolves to the root directory (`/./`, `/x/../..`, `//`, a
  relative path climbing to it, or a path through a link to `/`) is refused with exit 2 for that
  reason, before any `mkdir` and any CLI call (issue #845). The script resolves it as `mkdir -p` would,
  creating nothing: from the working directory's `pwd -P` for a relative path, each component that
  exists as a directory followed with `cd -P`, a component that does not exist yet appended as written,
  and `..` taking one component off the path built so far. A purely lexical check would miss a link
  to `/` among the components, and a `cd -P` of the whole path cannot follow components that do not
  exist yet. `--out`'s `mkdir -p` comes before any CLI call, and the configured region (AWS) or
  project (GCP) is read by one (`aws configure get region`, `gcloud config get-value project`), so a
  run that finds none exits 2 and leaves an empty `--out` behind. When `<out>/<source>` existed empty
  before the run, it is kept: AWS removes the region directories it created there and names them, and
  GCP and Azure, which write their raw files into `<out>/<source>` itself, keep them and say so. Such a
  directory is accepted only when the visitor owns it (`[ -O ]`), neither its group nor others can write
  to it (its `ls -ldn` mode) and it has no ACL, else exit 2 before any CLI call: under a shared
  `--out`, another local user could have made it and could plant a file or a link where a step writes.
  An ACL is a `+` as the 11th character of that mode string (macOS keeps an ACL's entries out of the
  mode bits, so `drwx------+` can still let another user add a file), or, when that character is an
  `@` (macOS marks extended attributes there and then hides the `+`, so `@` stands for `@+` too), an
  `ls -lde` listing of more than the mode line, since `ls -lde` prints an ACL's entries after it; an
  `@` whose listing is the mode line alone is an attribute, no ACL, and is accepted. A `--out` is held
  to the same owner, mode and ACL checks, except that a sticky one (the mode string's 10th character
  `t` or `T`) may be writable by others but must be owned by the visitor's effective uid or by root
  (the numeric owner `ls -ldn` prints, compared with bash's `$EUID`, the uid `[ -O ]` and the writes
  use): whoever can write to a non-sticky `--out` could rename the visitor's `<out>/<source>` away
  mid-run and put a directory of their own there, and in a sticky one that entry's owner (the visitor,
  who creates it `0700`), the directory's owner and root can rename or remove it, so a sticky `--out`
  another user owns (a `/tmp/shift2eu` of mode 1777 they made, say) would let them do the same. On
  Linux `--out /tmp` is accepted (root's, sticky, no ACL); on macOS `/tmp` is a link to
  `/private/tmp`, and a `--out` that is itself a link is refused, so the visitor passes a directory
  under it, `--out /tmp/<name>` (a link among the parents is allowed), accepted unless it carries an
  ACL. The fake-CLI test covers a sticky `--out` another user owns with a fake `ls` that answers
  another numeric owner for `ls -ldn`. `--out` is checked before `mkdir -p` when it is there, and once
  more after `mkdir -p`, whoever made it, before any CLI call: another local user could make it,
  writable by others, or a symbolic link, between the first check and `mkdir -p`. The check refuses a
  mode string that starts with `l` first, since `mkdir -p` and `[ -O ]` follow a link and macOS's
  `lrwxr-xr-x` would pass the mode test. The scripts check `--out` and `<out>/<source>`, not every
  ancestor: whoever owns `--out`'s parent can still rename `--out` itself, a residual the visitor
  avoids by choosing a `--out` under a directory of their own. A residual of the same class, recorded
  and not changed: a `--out` whose last component is `.` or `..` (`--out foo/.`, say) has its link and
  mode checks applied to the directory it resolves to, so a link another user swaps in at `foo` after
  the check is not refused; it needs an unusual `--out` the visitor types. The steps also run with noclobber
  (`set -C` in `run_step`'s subshell), so no `>` of the guide's opens a regular file, a link or a directory
  that is already there: one planted at a raw file's path fails that step instead of being written to or
  through (no guide command writes one file twice in a run; `>>` is unaffected). Noclobber does not stop
  a FIFO or a device, which is why the directories themselves must be the visitor's alone. Outside the
  steps the script's own `>` writes only files it has just made (`mktemp`).
- **Values the clouds and the visitor hand the script.** `say` prints what it is given, so a line break
  or a terminal escape in a value would forge a line of the script's output. Every value a message
  echoes that comes from an option, the environment or a CLI is checked with the shared `has_control`
  first, and one holding a control character is refused with a message naming where it came from, never
  the value, keeping the check's exit status. A control character is a C0 one or DEL (`[[:cntrl:]]`) or
  a C1 one, U+0080-U+009F (U+009B starts a terminal escape), which `has_control` matches by its UTF-8
  bytes, `0xC2` then `0x80`-`0x9F`, since no character class marks them in every locale. The values:
  `--out`, `TMPDIR` and an unknown option (exit 2); AWS
  `--region`, `AWS_REGION`, `AWS_DEFAULT_REGION` and the `aws configure get region` answer (exit 2) and
  a region `aws ec2 describe-regions` names, checked in its JSON, by code point (below 32, 127, or 128
  to 159), before `jq -r` splits it into lines (exit 4); a name it answers that holds no control
  character but is no region name is refused (exit 4) without naming the value either; GCP `--project` and the `gcloud config get-value project` answer (exit 2); Azure
  `--subscription` (exit 2) and the `az account show` answer (exit 4). The guide's Azure loops that put
  a resource ID into an `az rest` URL (`https://management.azure.com${id}/...`) skip, with a line on
  stderr that names no ID (`skipped an id that is no resource ID`), so the step warns, an ID that does
  not start with `/subscriptions/` or holds `?`, `#`, `@`, `%` (percent-decoding could change the
  Resource Manager path), `\`, white space or a control character, and ask for the others all the same.
  Two residuals are left out of scope: a lone C1 byte, `0x80`-`0x9F` not part of a UTF-8 sequence,
  passes `has_control`, and a few refusals still echo the value they refuse (`--region <value> is no
  region name`, `unknown option: <value>`, the `--out` and `TMPDIR` path messages). The second is
  reachable only through the first: `has_control` runs before every echo, so an echoed value can carry
  no control character but a lone C1 byte. This matters only
  on an 8-bit terminal, where `0x9B` is CSI, and the values are the visitor's own options, environment
  or CLI configuration. Amended 2026-12-05 (issue #884): a CLI's error text, which can carry what an API
  answered, is not refused but shown, so `run_step` writes a step's captured stderr (GCP's `api_read`
  included, which runs inside the step) through the shared `show_err`: `jq -R` reads it as UTF-8 line
  by line and replaces every C0 control but the tab, DEL and every C1 control (U+0080-U+009F) with
  `?`, keeping the line breaks and other non-ASCII text; a byte that is no part of a UTF-8 sequence, a
  lone `0x9B` too, becomes U+FFFD. The bidi and line format characters are replaced too, as a terminal
  that applies them reorders or breaks what it shows (Trojan Source): the marks U+061C, U+200E and
  U+200F, U+2028 and U+2029, U+202A-U+202E and U+2066-U+2069. The invisible format characters
  (U+200B-U+200D, U+2060-U+2064, U+FEFF and U+206A-U+206F) are kept on purpose: they reorder nothing,
  and a message's words may need some of them. A byte filter (`LC_ALL=C tr`) was not taken: it would also
  cut every character with a continuation byte in `0x80`-`0x9F`. Should `jq` fail, a fixed line
  stands in for the text; a `jq` that errors on invalid UTF-8 rather than replacing it lands there
  too, trading the message for safety. The mark and the status are still read from the text as
  captured, and so is `api_read`'s not-enabled match. Amended 2026-12-05 (issue #887): the calls
  made outside a step are filtered too. They run through the shared `show_call`, which passes their
  stdout on, captures their stderr and shows it through `show_err` when it holds text other than white
  space, keeping each call's status, exit code and message: `aws sts get-caller-identity`, `aws ec2
  describe-regions` (`--region all`) and the two `jq` reads of its answer, whose type errors quote
  it, `az account show` (both branches), `gcloud projects describe`, and the build's `jq -n -f
  "$program"`, in whose error messages jq prints U+0080-U+009F raw (exit 5 as before). The other
  calls before the collect, `aws configure get region`, `az extension show`, `gcloud config get-value
  project` and the `jq` that reads the project's number, discard their stderr; the summary's two `jq`
  counts read the inventory the build has just written, and are left as they are. A call's stderr is
  captured and shown only when the call ends, so a prompt a CLI wrote to stderr would stay hidden until
  then, the trade-off `run_step` already makes; none of these calls prompts on stderr (botocore's MFA
  prompt and gcloud's reauth use the terminal through `getpass`, gcloud runs with `--quiet`, and `az
  account show` does not prompt). `show_call` and `show_err` clear the captured text before they
  return, so an API's error text does not outlive the call in a script-wide variable; the GCP script
  clears `project_answer` too, for its own reason: of the sign-in's answer the run keeps the project's
  number alone. The fixed line that stands in when `jq` fails reads
  `shift2eu-inventory: a command wrote to stderr, but its text could not be filtered for control
  characters, so it is not shown`, for a step and a call alike. The refusals that echo the
  value they refuse (above) still go through `say`, not `show_err`, on purpose: `has_control` has
  already refused every control but a lone C1 byte in that value, which `show_err` would turn into
  U+FFFD, and the value is the visitor's own option, environment or CLI configuration, not an answer
  from an API.
- **What the script writes.** It runs under `umask 077`: the raw output's directories are `0700` and its
  files and the inventory `0600`, readable by the visitor alone, as they name the account's resources.
  The temporary directory for the embedded program is made only after the collect, so a `mktemp -d`
  that fails exits 5 with the raw output kept and named. The inventory is built into that directory and,
  only once built, copied to a staged file beside it in `--out` (`mktemp
  "<out>/.<source>.inventory.json.XXXXXX"`, `0600`, the template form bash 3.2's BSD `mktemp` takes),
  then renamed onto `<out>/<source>.inventory.json` with `mv -f`. The rename stays in one file system,
  so it is atomic: a reader sees the earlier inventory or the new one, never a half-written file, and a
  symbolic link planted at the path after the start's check is replaced, not followed. Just before the
  rename the path is checked again to be no symbolic link and no directory (a directory exits 5, since
  `mv` would move the staged file into it), and just after it once more to hold a regular file: a
  directory, or a link to one, planted between the check and the rename got the staged file moved into
  it, so the run removes that file, names the inventory's path and exits 5 with the raw output kept
  (issue #845). Any failure of the build, of `mktemp`, of the copy or of the
  rename exits 5, keeps the raw output, and says when an earlier run's inventory is still there,
  unchanged; the EXIT trap removes a staged file still there, so no run, stopped or failed, leaves one.
- **The help's guide link names `main`, not a tag.** A committed script carries no version (it is
  generated from the guide, not at release), so `--help` and the tool messages link the guide on
  `main`; the release archive's copy is the same file.
- **The fake CLIs' answers.** The fake-CLI test answers from `test/e2e/testdata/inventory-scripts/`,
  and some answers are the guide's own fixtures, reused from `test/e2e/testdata/inventory-guide/`, the
  files the jq programs' test reads.

### The read-only test runs each script against fake CLIs (decision 8)

The test lives in `test/e2e`, as the jq programs' test does, since it needs `bash` and `jq` and runs
each script whole. Fake `aws`, `gcloud` and `az` are small scripts the test writes to a temporary
`PATH` directory: each records its argv, answers from a table of command path to a sanitised response
under `test/e2e/testdata/inventory-scripts/`, and fails on any call missing from the table. The allow
list is the read-only scan's (`cloudCLIs`), so one list holds both checks, mirroring forbidigo's
`cloud-read-only` rule and `docs/architecture.md`'s Cloud read-only rule. The static scan in `test/site`
reads the scripts too, so a write is caught twice: in the text, and when it runs.

## Alternatives considered

- **A Go binary that calls the cloud APIs itself.** That is the live source adapters, a `discover`
  command: it would remove the CLIs and the guide's commands, but it is a different product with its
  own credential handling, and the maintainer does not plan it.
- **A Go binary that shells out to the CLIs.** It has the costs of both (a binary to build, sign and
  trust; the CLIs and their sign-in still needed) and the gains of neither: the visitor cannot read it,
  and it calls no API itself. Rejected.
- **The jq program as a second download, or quoted into a `jq` argument.** A second file to fetch and
  verify, or a program whose single quotes must be escaped and so differs from the committed one.
- **Scripts written by hand.** They would drift from the guide and the page; generating them keeps the
  guide the one source of truth.
- **Generating in `ci/sitebuild`.** The site's builder constructs adapters and writes only the bundle;
  the scripts belong in the repository and the release archive too.
- **Generating at build time, uncommitted.** Nothing to read on GitHub at a tag, a `.goreleaser.yaml`
  hook to write them, and no shellcheck of the files a visitor runs.
- **Calling each step as `if ! step_<n>`, with `&&` chains alone.** `set -e` is ignored in a function
  called from `if`, so a failed call at a pipeline's head, in a `{ ...; }` group or in a loop's
  iteration other than the last went unreported (the first review round). `run_step`'s subshell, with
  `pipefail` and the ERR trap, reports every one of them.
- **`set -e` inside each step's subshell.** It ends a step on its first failure, but it is inherited by
  the loops' pipeline subshells too, so a failed call would end the loop and lose the other buckets,
  load balancers or zones, against the guide's "the loops below go on when one call fails".
- **A step's statements chained with `&&`.** The first rounds chained them, so the text read as what it
  did; but bash runs no ERR trap inside an element of a `&&` chain other than its last, so a failure in
  a loop there was never marked (issue #848). The trap's exit already ends the step at its first failed
  statement.
- **Ignoring every trap firing below the step's level, or every one inside a substitution.** The first
  loses a failed call in a pipeline's loop, which the guide's loops go on after; the second loses a
  failed word list (`for region in $(jq ...)`), whose status no command carries. Only a substitution
  that is an assignment's value has its failure carried by the assignment's status, so only that one
  opens with `in_assignment`.

## Consequences

- One script per source to download and run, reading only what the guide reads, plus the few reads the
  scripts add (the sign-in checks, `aws ec2 describe-regions` for `--region all`, local configuration
  reads); the guide's minimal AWS policy gains `ec2:DescribeRegions`, and its GCP and Azure
  permissions sections name the scripts' own reads.
- The guide's Azure commands name the subscription on every call, so a reader who sets
  `subscription` to another one than the CLI's collects that one alone.
- A change to the guide or a jq program is followed by `make inventory-scripts` in the same commit, or the
  currency test fails. A change that breaks the shapes the generator holds (a setup command, the *Build*
  command, a program holding the heredoc delimiter) fails the generator, naming the heading or program.
- Two CI packages more, each with its named rules (`inventory-scripts-main`, `inventory-guide-library`,
  `inventory-guide-importers`, `inventory-scripts-env`), pinned by `test/architecture` and `test/lint`.
- CI runs the scripts on Linux only; each milestone records one manual run under macOS `/bin/bash` 3.2
  (PRD #828 decision 14).

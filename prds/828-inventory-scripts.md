# PRD #828: Inventory scripts per hyperscaler

**Status:** In progress: milestones 1 (generator, AWS script, its tests, ADR 0056) and 2 (GCP and Azure
scripts, the guide's `--subscription` on every `az` call) done, their manual Mac checks passed on
2026-12-04; milestone 3 (site, manifest, deploy and release) done and shipped in v0.19.0, its macOS run
and site review passed, the Google Cloud Shell run passed; the AWS CloudShell and Azure Cloud Shell runs
stay open, to run before the next release that changes the scripts (*Manual checks (2026-12-04)*)
**Issue:** #828

## Problem

To assess a source, a platform engineer first builds an inventory. Today the only path is the inventory
guide (`docs/guide/inventory.md`) and its copy on the site's inventory page (`site/inventory.html`):
for AWS about 30 separate commands per region (loops, `xargs`, a hand-paged list), for GCP about 25 and
for Azure about 15, copied one by one into a shell in the right order, followed by
`jq -n -f docs/guide/inventory/<source>.jq ...` from a clone of the repository or a downloaded program,
and then `rm -r inventories/<source>`. Every step is a place to go wrong: a command skipped or pasted
twice, an AWS region forgotten, a variable (`out`, `project`, `subscription`) not set in the shell
the next command runs in, the jq program missing because the visitor has no clone, the raw output left
on disk. The commands are correct and tested (the guide's read-only scan, issue #716; the programs'
fixtures, issue #178), but a first assessment that takes half an hour of copying loses most
visitors before they see a report.

This matters now because the site is live (PRD #297) and its inventory page is the step between a
visitor and their first assessment. Live discovery in Go (`shift2eu discover`, the source adapters
`internal/adapter/source/{aws,azure,gcp}`) is what would remove the step altogether, and the maintainer
does not plan it (decision 1). A script per source gives most of that ease with today's trust model.

## Outcome

A visitor downloads one script for their source from the site's inventory page or from a release
archive, reads it if they want to, and runs it in a shell where their provider's CLI is signed in:
`shift2eu-inventory-aws.sh`, `shift2eu-inventory-gcp.sh` or `shift2eu-inventory-azure.sh`. The script
checks its tools and the sign-in, says what it collects, runs exactly the guide's read-only commands,
builds `inventory.json` with the source's jq program embedded in it, deletes the raw output unless asked
to keep it, and prints where the inventory is and what to review in it before sharing it. The scripts are
generated from the guide's command blocks, so the guide, the page's copy-paste commands and the scripts
cannot drift, and a test runs each script against fake CLIs that refuse any call that is not on the
read-only allow list. Nothing changes in the binary, the inventory format, the taxonomy or any report.

## Scope

| | In scope | Out of scope |
|---|---|---|
| Source providers | **AWS**, **GCP**, **Azure**: one script each, running the commands of the guide's *Collect from ...* and *Build the ... inventory* sections | Live discovery in Go (`shift2eu discover`, the source adapters), which is not planned and not filed (decision 1). Any other source |
| Target providers | None: the scripts produce an inventory, and `assess` is unchanged | Any target change |
| Taxonomy categories | None new; the scripts classify exactly what the jq programs classify today | Any category or capability change |
| Inventory | Schema version 2 as the programs write it today | `workload` and `monthlyCost`, still added by hand (guide, *What you add by hand*); a schema version 3 |
| Shells | bash 3.2 (macOS's `/bin/bash`) and later, on macOS and Linux, with BSD or GNU tools; Windows through WSL or the providers' Cloud Shells | PowerShell; `cmd.exe`; any shell but bash for the scripts themselves (the guide's commands stay POSIX `sh`) |
| Cloud access | Only the provider's own CLI, signed in through its default credential chain; only the reads the guide lists, plus the few the scripts add (*The script's own reads*) | Any cloud write (CLAUDE.md rule 1); any network access but the CLI's; any credential read, printed or stored by the script (rule 3) |
| Site | Download and view links per source on `site/inventory.html`, the three scripts as static files of the bundle listed in `manifest.json`, the deploy's headers for them, the privacy and verify wording that lists the bundle's files | A CSP change; a new browser API; a change to `page.js` beyond what the links need (none expected) |
| Release | The three scripts in every CLI release archive, under `docs/guide/inventory/` beside the jq programs | A separate release asset; signing the scripts apart from the archive's attestation and `checksums.txt` |

### The scripts

| Script | Options (besides `--out`, `--keep-raw`, `--with-optional`, `--help`) | Default when not given |
|---|---|---|
| `shift2eu-inventory-aws.sh` | `--region <name>`, repeatable; `--region all` for every region enabled in the account | The CLI's configured region, the environment first: `AWS_REGION`, then `AWS_DEFAULT_REGION`, then the profile's; none set: exit 2 (decision 11) |
| `shift2eu-inventory-gcp.sh` | `--project <id>` | The CLI's current project (`gcloud config get-value project`), printed; empty: exit 2 (decision 12) |
| `shift2eu-inventory-azure.sh` | `--subscription <id>` | The CLI's current subscription (`az account show`, as the guide reads it today), passed as `--subscription` to every `az` call that takes one, never by `az account set` (decision 10) |

Common options:

- `--out <dir>`: where the raw output and the inventory go; default `./inventories`. The script writes
  the raw output to `<dir>/<source>/` (AWS: `<dir>/aws/<region>/`, as the guide does) and the inventory
  to `<dir>/<source>.inventory.json`, the guide's names, which a clone's `.gitignore` already covers. It
  refuses to start when `<dir>/<source>/` exists and is not empty, so two runs never merge their output
  (the jq programs read every file in the directory).
- `--keep-raw`: keep `<dir>/<source>/` after the build. Without it the script deletes it after a
  successful build, and also when it stops early (a trap), and says so. It deletes only the directory it
  created in that run: it creates `<dir>/<source>` with `mkdir` without `-p` on that last component
  (the parents with `mkdir -p`), records that it did, and the trap and the clean-up remove it only when
  that record is set, never a path it did not create. It refuses an empty `--out`, `/`, a value that
  resolves to the root directory (`/./`, `/x/../..`: for that reason, before any `mkdir`), and a value
  that starts with `-`, before any CLI call. It also refuses, with exit 2 before any CLI call, a
  `--out` that is a symbolic link, and a `<dir>/<source>` that exists as one. Its `rm -r` never
  follows a symbolic link: it names the directory it created, not a path through a link, and `rm -r`
  removes a link found inside that directory as a link, never the files it points to.
- `--with-optional`: also run the commands the guide marks optional (their comment starts
  `# Optional`): today AWS's Route 53 routed-record-set count and AWS Config, and GCP's routed-record-set
  count. Without it the script skips them and names each one it skipped and the capability or rows that
  then go missing, as the guide does.
- `--help`: usage, the options, the permissions section of the guide to read (by its URL on `main`: a
  committed script carries no version, ADR 0056), and the promise that every command only lists, describes, gets or queries.
- An unknown option, a missing value or `--region` beside `--region all` stops the script with exit 2
  and a one-line message before any CLI call.

### Behaviour

In order, each step printed on stderr in one line before it runs:

1. **Tools.** The CLI (`aws` version 2, `gcloud`, or `az` with the `resource-graph` extension, as *Before
   you start* asks) and `jq` are on `PATH`; otherwise exit 3, naming what is missing and where the guide
   says to get it. The script checks the extension with `az extension show --name resource-graph`, a
   local read.
2. **Sign-in.** One read that fails when the CLI is not signed in, its output discarded, never printed:
   `aws sts get-caller-identity`, `gcloud projects describe <project>` (which also checks the project is
   readable), `az account show`. A failure exits 4 with the CLI's own message and a pointer to the
   guide's permissions section.
3. **Collect.** The guide's *Collect from ...* commands, in the guide's order, each one a step named by
   its comment (or, without one, by the file it writes). AWS runs them once per region, each region in a
   directory of its own. A command that fails is reported on stderr with its name and the script goes on,
   as the guide's commands do ("The loops below go on when one call fails"); at the end the script lists
   every failed step (decision 9). Each step runs with `pipefail` and an ERR trap (ADR 0056), so a
   failure at a pipeline's head, in a `{ ...; }` group or in any iteration of a loop fails the step; a
   failure at the step's own level ends it, one inside a loop lets the loop go on. That holds for every
   loop, wherever it stands: a loop in a pipeline runs in the pipeline's subshell, and a loop that stands
   as a statement of its own runs in a subshell the generator adds around it and ends with `:`, so its
   own status is 0 and the step's later statements still run (not `|| :`, which would keep bash from
   running the trap inside the loop); the generator refuses a loop anywhere else (inside an `if`, a
   `{ ...; }` group, a `case` or a helper function), which would run at the step's own level; the step's
   statements are not chained with `&&`, which would keep bash from running the trap inside every
   element but the last (issue #848). A failure the guide's commands handle
   (`if ! x=$(...)`, `|| :`) fails no step, under bash 3.2 as under bash 5 (issue #848, ADR 0056): only
   an assignment in command position is marked, and the generator refuses a substitution assigned
   through `local`, `export`, `declare`, `readonly` or `typeset`, whose own status hides the
   substitution's. Steps run with noclobber, so no `>` writes into a file or through a link that is
   already there. A step that succeeds but writes to stderr is listed at the end as warned, with exit 0.
4. **Build.** The guide's *Build the ... inventory* command, with `-f` pointing at the embedded program
   (decision 2), into the temporary directory, then, once built, copied to a staged file in `--out`
   (`mktemp "<out>/.<source>.inventory.json.XXXXXX"`, `0600`) and renamed into
   `<out>/<source>.inventory.json` with `mv -f`, after a second check that the path is no link and no
   directory, and checked once more after the rename to hold a regular file: a directory or a link to
   one planted in between fails the write with exit 5, the staged file the rename moved into it is
   removed and the raw output kept (issue #845); the EXIT trap removes a staged file left behind.
5. **Clean up.** Delete the raw output unless `--keep-raw` (above).
6. **Summary.** The inventory's path, its resource count and how many are `unclassified` (a `jq` read
   of the file just written), the failed steps if any, and the guide's two review reminders: review the
   file before sharing it, and add `workload` and `monthlyCost` by hand if wanted.

Exit codes: 0 when every step ran and the inventory was built; 1 when the inventory was built but a step
failed (decision 9); 2 usage; 3 a tool missing; 4 the CLI's reads failed (the sign-in, or the regions
read for `--region all`); 5 the build or the inventory's write failed, the temporary directory included
(the raw output is then kept, whatever `--keep-raw` says, the message says where it is, and an earlier
run's inventory is left as it was and named).

Rules every script follows, each checked by milestone 1's tests or shellcheck:

- `#!/usr/bin/env bash`, `set -eu`, `set -o pipefail`, `umask 077` (what it writes is the visitor's
  alone: directories `0700`, files `0600`), and no bash 4 feature (no associative arrays, `mapfile`,
  `readarray`, `${var,,}`, `${var^^}`, `|&`, `&>>`, `coproc`, negative array subscripts). The guide's
  commands run inside functions, each run by `run_step` in a subshell with `pipefail` and an ERR trap
  (decision 3, ADR 0056), which is what lets a failed command be reported without ending the run.
- No `eval`, no `source` of anything, no `curl`, `wget`, `nc` or other network tool, no `sudo`. The only
  programs it runs are the CLI, `jq` and POSIX utilities: `mkdir`, `rm` (only on what the run created:
  `<out>/<source>/` when it created it, its temporary directory and its staged inventory), `xargs`,
  `printf`, `mktemp`, `cat` (the embedded program and the staged copy), `ls` (`ls -ldn`, the mode and
  numeric owner of `--out` and of a pre-existing `<out>/<source>/`, and `ls -lde`, the ACL behind a
  macOS `@`) and `mv` (the rename). The visitor's effective uid is bash's own `$EUID`, so no `id` is
  run.
- It never prints, logs or writes a credential, a token or the environment, and never reads a CLI's
  credential or config file (CLAUDE.md rule 3); the sign-in check discards its output.
- It writes only under `--out` and one `mktemp -d` directory for the embedded program, which it removes
  on exit.

### The script's own reads

Beyond the guide's commands, the scripts make these calls, each a read; the guide's permissions sections
and the read-only scan's allow list (`cloudCLIs`, `test/site/inventory_readonly_test.go`) gain the ones
they lack:

| CLI | Call | Why | Permission |
|---|---|---|---|
| `aws` | `sts get-caller-identity` | The sign-in check | None needed (STS allows every principal) |
| `aws` | `ec2 describe-regions` | `--region all`: the regions enabled in the account | `ec2:DescribeRegions`, added to the guide's minimal policy |
| `aws` | `configure get region` | The default region (decision 11) | None: local |
| `gcloud` | `config get-value project` | The default project | None: local |
| `gcloud` | `projects describe <project>` | The sign-in and project check | `resourcemanager.projects.get`, in every role the guide lists |
| `az` | `account show` | The sign-in check and the default subscription | Already in the guide |
| `az` | `extension show --name resource-graph` | The tool check | None: local |

### Portability

- macOS `/bin/bash` 3.2 and Linux bash 4 and 5; BSD and GNU `xargs`, `mktemp`, `sed` alike. The
  guide's commands already use `xargs -r`, which BSD `xargs` must accept (decision 13).
- Windows only through WSL or the providers' Cloud Shells. The page and `--help` say that AWS
  CloudShell, Google Cloud Shell and Azure Cloud Shell (Bash) have the CLI signed in and `jq` installed,
  so they are the easy route, for GCP and Azure especially.
- The read-only and inventory tests run on Linux in CI; each milestone also records, in its PR, one run
  of its scripts' `--help` and of the fake-CLI test under macOS `/bin/bash` 3.2 (decision 14).

### Site and release

- `site/inventory.html`: each source's section gains, above its collect commands, "Download the script"
  (a same-origin link with the `download` attribute) and "View it" (the committed script on GitHub at
  the build's ref, the release tag or `main` for a dev build, in a new tab: decision 15 as
  superseded), and the line that the script runs exactly the commands below. The commands stay below,
  unchanged, for a visitor who prefers to run them one by one.
- The three scripts are files of the bundle under their own names (not content-addressed: the visitor
  saves them by name), listed in `manifest.json` with their SHA-256, so the verify page's steps and the
  live check (ADR 0043) cover them like every other file. `ci/sitebuild`'s list of files, its `doc.go`,
  and `ci/sitedeploy`'s headers table gain them: `text/plain; charset=utf-8` and the short cache of the
  pages, so a direct visit to a script's URL shows it as text and the browser never runs it. No CSP
  change: a link and `download` need none, and `page.js` does not change.
- The privacy page and the verify page say the bundle holds the three scripts, where they list the
  bundle's files.
- The release archive: `.goreleaser.yaml`'s `docs/**/*` already ships every file under
  `docs/guide/inventory/`, so committing the scripts there (decision 3) ships them; milestone 3 checks
  the archive holds them with their executable mode and says so in the guide.

## Acceptance criteria

Script behaviour (each pinned by the fake-CLI test, `test/e2e`, decision 3). A ticked criterion is met
for the AWS script (milestone 1); milestone 2 holds the GCP and Azure scripts to the same ones.

- [x] Given fake `aws`, `gcloud` or `az` and a real `jq` on `PATH`, when a script runs with default
  options, then every CLI call it makes is on the allow list for that CLI (the guide's command paths and
  the table above), the test fails naming any other, and it writes
  `<out>/<source>.inventory.json` byte for byte equal both to its golden
  (`test/e2e/testdata/inventory-scripts/golden/<source>.inventory.golden`) and to what the guide's
  *Build* command writes, run by the test with the committed `.jq` program, from the raw output the same
  run kept with `--keep-raw`.
- [x] Given the same, when the script ends, then `<out>/<source>/` no longer exists; with `--keep-raw`
  it holds the same files the guide's commands write.
- [x] Given `--with-optional`, then the optional commands run (the fakes record their calls) and the
  inventory equals the golden built with their output; without it, they do not run and stderr names
  each one skipped.
- [x] Given AWS `--region eu-central-1 --region eu-west-1`, then the collect commands run once per region
  with `AWS_REGION` set to it, into `<out>/aws/<region>/`; given `--region all`, then
  `ec2 describe-regions` runs first and every region it returns is collected.
- [x] Given GCP `--project p` or Azure `--subscription s`, then every call that names a project or
  subscription names that one, and none reads the CLI's current one.
- [x] Given a fake CLI that fails one collect command, then the script goes on, builds the inventory,
  names the failed step on stderr and exits 1 (decision 9).
- [x] Given a fake CLI that fails the first command of a multi-command collect step, then the step's
  later commands do not run, the step is named on stderr as failed, and the script exits 1.
- [x] Given a fake CLI that fails a call at a pipeline's head, in a `{ ...; }` group, or in a loop's
  iteration that is not the last, then the step is named on stderr as failed, the group's later
  commands do not run, the inventory is built and the script exits 1 (ADR 0056, `run_step`).
- [x] Given a fake whose paged list fails, so the guide's own line warns, then the step is named as
  warned in the end-of-run summary and the script exits 0.
- [x] Given `--region` with a value that starts with `-` (`--region --all`, `--region -`), then exit 2
  and no CLI call.
- [x] Given a `--keep-raw` run, then `<out>/<source>/` and its region directories are `0700` and every
  file there and the inventory `0600` (`umask 077`).
- [x] Given no `jq`, or no CLI, on `PATH`, then exit 3 before any CLI call; given a fake whose sign-in
  read fails, then exit 4 before any collect call.
- [x] Given an unknown option, then exit 2 and no CLI call.
- [x] Given `<out>/<source>/` exists and is not empty, then the script refuses before any CLI call.
- [x] Given `<out>/<source>/` exists, empty, and group- or other-writable (or not the visitor's), then
  exit 2 before any CLI call, naming the path and why; given a link planted at a raw file's path before
  the first step, then that step fails (the steps run with noclobber) and the link's target is left as
  it was. Each of the modes 0777, 0770 and 0707 is refused.
- [x] Given a pre-existing `--out` that another local user could write to (mode 0777 or 0770, not
  sticky; or not the visitor's and not sticky), then exit 2 before any CLI call, naming the path and
  why; given a sticky one (mode 1777) the visitor or root owns, then the run goes on and writes the
  inventory; given a sticky one another user owns (`ls -ldn`'s numeric owner neither the visitor's
  effective uid, `$EUID`, nor 0), then exit 2 before any CLI call, naming the path and saying it is not
  yours: in a sticky directory its owner, root and an entry's owner may rename that entry. On Linux
  `--out /tmp` is accepted (root's, sticky, no ACL); on macOS `/tmp` is a link to `/private/tmp`, and
  a `--out` that is itself a link is refused, so pass a directory under it, `--out /tmp/<name>` (a link
  among the parents is allowed; accepted unless it carries an ACL).
- [x] Given a `--out` another local user makes, writable by others or a symbolic link, between the
  script's check and its `mkdir -p`, then the check after `mkdir -p` exits 2 before any CLI call,
  naming the path.
- [x] Given a pre-existing `--out` or `<out>/<source>/` whose `ls -ldn` mode string carries an ACL (a
  `+` as its 11th character, or an `@` there, macOS's mark that hides the `+`, with an `ls -lde`
  listing of more than the mode line), then exit 2 before any CLI call, naming the path and the ACL;
  an `@` whose `ls -lde` listing is the mode line alone (an extended attribute) is accepted.
- [x] Given Azure `--subscription` holding a control character, then exit 2 before any CLI call; given
  an `az account show` answer holding one, then exit 4 before any collect call.
- [x] Given AWS `--region` or `AWS_REGION` holding a control character, or an `aws configure get
  region` answer holding one, then exit 2; given a region `aws ec2 describe-regions` names holding
  one, then exit 4 before any collect call; given GCP `--project` holding one, then exit 2 before any
  CLI call, and given a `gcloud config get-value project` answer holding one, then exit 2 before any
  collect call. Each message says `control character` and names where the value came from, never the
  value, so no forged line reaches stderr. A control character is a C0 one, DEL or a C1 one
  (U+0080-U+009F, matched by its UTF-8 bytes in any locale). Given a region `aws ec2 describe-regions`
  names that holds none but is no region name, then exit 4, saying `no region name` without the value.
- [x] Given `--out`, `TMPDIR` or an unknown option holding a control character, then exit 2 before any
  CLI call, the message naming where the value came from, never the value.
- [x] Given an Azure account list holding an ID that is no resource ID (not `/subscriptions/...`, or
  holding `?`, `#`, `@`, `%`, `\`, white space or a control character), then no `az rest` call is made
  with it, the step warns with a line that names no ID (`skipped an id that is no resource ID`), no
  control byte reaches stderr, and the other IDs are still asked for.
- [x] Given `--out ''`, `--out /` or `--out -x`, then exit 2 before any CLI call, and nothing on disk
  changes.
- [x] Given a `--out` that is a symbolic link (to a directory the test planted), or a `<out>/<source>`
  that is one, then exit 2 before any CLI call, and nothing on disk changes, the link's target
  included. Given a run whose raw output directory holds a symbolic link to a file outside `--out` (a
  fake that writes one), then the clean-up removes the link and leaves its target as it was. Each is a
  row of the fake-CLI test.
- [x] Given a `--out` whose `mkdir` fails (its parent is a regular file), then exit 2 before any CLI call
  and nothing is removed; a `--out` whose parent is a symbolic link to a directory is accepted (macOS
  `/tmp` is one).
- [x] Given a fake that makes the build fail (the embedded program exits non-zero), then exit 5, the
  inventory file is not left half-written, and `<out>/<source>/` is kept, with or without `--keep-raw`.
- [x] Given an inventory path that is a directory, a directory or a link to one planted there just
  before the rename, or a `mktemp -d` that fails, then exit 5, a message
  naming the inventory or saying where the raw output is, and the raw output kept; neither a successful
  run, nor a failed write, nor a stopped run leaves a staged inventory (`.<source>.inventory.json.*`)
  anywhere under `--out`.
- [x] Given a run stopped during the collect steps (`SIGINT` sent by the test to the script's own pid,
  while a fake CLI blocks), then the directory the run created is removed and every other file under
  `--out`, including a sibling the test planted, is left as it was.
- [x] No run of any test above prints a fake credential the fakes put in their environment (a canary
  value), and none opens a network connection or needs a credential.

Generation and lint:

- [x] Given the guide, when the generator runs, then it writes the three scripts in
  `docs/guide/inventory/` byte for byte as committed; a test fails when a committed script is not what
  the generator writes now, naming the regenerate command. (AWS: met in milestone 1; GCP and Azure:
  milestone 2.)
- [x] Given a guide whose *Collect from ...* setup command no longer has the shape the generator expects,
  or a jq program that holds the embedding's delimiter, then the generator fails naming the heading or
  the program.
- [x] Given a guide command the splitter cannot chain (a single `&`, a here document, two statements on
  one line) or one with no statement, then the generator fails naming the heading; a `case` with its
  patterns' `)` and `;;` splits as one statement; `-h` and `--help` exit 0.
- [x] `make lint` runs shellcheck on the three scripts (they are tracked `.sh` files, so `dev/shellcheck.sh`
  picks them up) with no finding. (AWS: met in milestone 1; GCP and Azure: milestone 2.)
- [x] The guide's read-only scan (`TestInventoryGuideCommandsAreReadOnly`) reads the three scripts as it
  reads the programs the guide ships, with a floor per script, and passes. (AWS: met in milestone 1;
  GCP and Azure: milestone 2.)

Site and release:

- [x] Given the bundle `make site` writes, then it holds the three scripts, byte for byte the committed
  ones, and `manifest.json` lists each with its SHA-256.
- [x] Given `inventory.html`, then each source's section links to its script for download and for
  viewing, and the browser smoke test (`test/browser`) finds the links and fetches each file with status
  200 and `Content-Type: text/plain; charset=utf-8` from its local server.
- [x] `ci/sitedeploy` uploads each script with `text/plain; charset=utf-8` and the short cache, and the
  live check fetches and compares it as it does every manifest file, and also requires the media type
  `text/plain` (ADR 0043, amendment for PRD #828).
- [x] Given a release archive, then it holds `docs/guide/inventory/shift2eu-inventory-{aws,gcp,azure}.sh`
  with mode 0755.

## Milestones

Each milestone ships as one PR, in this order.

1. [x] **Generator, AWS script, its tests and the ADR.** Done; the two manual Mac checks below passed
   on 2026-12-04 (*Manual checks (2026-12-04)*):
   - [x] the BSD `xargs -r` check on the maintainer's Mac (decision 13);
   - [x] the manual macOS `/bin/bash` 3.2 run (decision 14).

    Move the guide reading out of `ci/sitebuild`'s
   `guide.go` into a library both use (decision 3); the generator `ci/inventoryscripts` and its `make`
   target; `docs/guide/inventory/shift2eu-inventory-aws.sh`, committed; the currency test; the fake-CLI
   test for AWS in `test/e2e` against the existing recorded output; the read-only scan reading the
   script; `ec2:DescribeRegions` in the guide's policy; the ADR (*Decisions*). Besides their code, the
   two new packages `ci/inventoryscripts` and `ci/internal/inventoryguide` get what the existing
   `ci/sitebuild` and `ci/sitecheck` entries have: their place in CLAUDE.md's CI-tooling row
   (Architecture table), in `docs/architecture.md`, in `test/architecture`'s rules and in the depguard
   configuration (`.golangci.yml`), each with a named rule, so the architecture rules keep holding every
   package exactly. The BSD `xargs -r` check on the maintainer's Mac (decision 13) and the manual
   macOS `/bin/bash` run (decision 14), both recorded in the PR. Accepted when every AWS-related
   criterion above passes and `make check` and `make test-e2e` pass.
2. [x] **GCP and Azure scripts.** Done; the manual Mac check below passed on 2026-12-04:
   - [x] the manual macOS `/bin/bash` 3.2 run (decision 14).

   The two scripts and their fake-CLI tests; the guide's `--subscription "$subscription"` on every `az`
   call that takes one (decision 10); `make test-bash32` in CI and the fix of issue #848 it found
   (decision 14); the checks of issue #845; the manual macOS `/bin/bash` run (decision 14). Accepted
   when every criterion above passes for GCP and Azure and `make check`, `make test-e2e` and `make
   test-bash32` pass.
3. [ ] **Site, manifest, deploy and release.** Done and shipped in v0.19.0; the Cloud Shell check below
   stays open:
   - [x] the manual macOS `/bin/bash` 3.2 run (decision 14);
   - [x] the site PR review runbook;
   - [ ] each script run once in its provider's Cloud Shell, before the release that ships it
     (decision 16). Google Cloud Shell passed on 2026-12-04: the inventory built (144 resources, 1
     classified), exit 1 only from two APIs never enabled in the project (issue #871). AWS CloudShell
     and Azure Cloud Shell were not run before v0.19.0, by the maintainer's decision; they run before
     the next release that changes the scripts.

   The links on `site/inventory.html`, the scripts in the
   bundle and `manifest.json`, `ci/sitedeploy`'s headers, the browser smoke test, the privacy and verify
   wording, the release archive check, and the guide's *Before you start* and *How the programs work*
   naming the scripts as the shorter path, and the Cloud Shells as the easy route (decision 16); the
   manual macOS `/bin/bash` run (decision 14). Accepted when the site and release criteria pass, `make
   test-browser` passes, and the site PR review runbook is done; before the release that ships it, the
   maintainer runs each script once in its provider's Cloud Shell (decision 16).

### Manual checks (2026-12-04)

The maintainer's, before release v0.19.0 (PR #825), on the admin Mac (macOS 27.2.1), with `main` at
`342ef42a`:

- **Decision 13, BSD `xargs -r`:** `printf '' | /usr/bin/xargs -r echo ran` printed nothing and exited
  0; `printf 'a\n' | /usr/bin/xargs -r echo ran` printed `ran a` and exited 0. BSD `xargs` accepts
  `-r`, so the guide needs no fallback.
- **Decision 14, macOS `/bin/bash`:** `GNU bash, version 3.2.57(1)-release (arm64-apple-darwin26)`.
  The AWS, GCP and Azure scripts' `--help` under `/bin/bash` printed their usage; with `/bin` first on
  `PATH` (`bash` is then `/bin/bash`), `go test -count=1 -tags e2e ./test/e2e -run
  'TestInventoryScript(AWS|GCP|Azure)'` passed (`ok`, 40.8 s). This is the macOS run of milestones 1, 2
  and 3.
- **Site PR review runbook (milestone 3):** the maintainer's site review of PR #857, round 2, passed.
- **Decision 16, Cloud Shells (the scripts at `342ef42a`):**
  - Google Cloud Shell, on a playground project: the inventory built (schema version 2, 144 resources,
    1 classified; the 143 unclassified are all types with no taxonomy category: the default VPC's
    routes, subnetworks, network and firewall rules, enabled services, IAM, logging, project and billing
    settings). Exit 1 only because two steps hit APIs never enabled in the project (Cloud SQL Admin,
    Kubernetes Engine: `SERVICE_DISABLED`); issue #871 follows that up. Counted as passed.
  - AWS CloudShell and Azure Cloud Shell: not run before v0.19.0 (no access at the time); the maintainer
    decided to release with GCP only. Both stay open, to run before the next release that changes the
    scripts.

## Decisions and open questions

### Decisions (the maintainer's, 2026-12-02)

1. **Shell scripts, not a Go binary.** The visitor can read a script before running it, which keeps the
   page's promise that every command only lists, describes or queries checkable by the visitor. The
   trust model is today's: the visitor's own `aws`, `gcloud` or `az`, signed in through the CLI's
   default chain, and `jq`, so credentials never touch this project's code (CLAUDE.md rule 3). The
   commands already exist and are tested (the read-only scan, issue #716; the programs' fixtures, issue
   #178). A Go binary pays off only if it calls the cloud APIs itself, which is the live source adapters
   (`internal/adapter/source/{aws,azure,gcp}`, a `discover` command): out of scope, **not planned and
   not filed** (the maintainer: highly unlikely any time soon). A Go binary that shells out to the CLIs
   is rejected: it has the costs of both (a binary to build, sign and trust; the CLIs and their sign-in
   still needed) and the gains of neither (the visitor cannot read it, and it calls no API itself).
2. **The jq program is embedded in each script.** One file to download, verify and run, with no clone
   and no second download. The generator embeds the program byte for byte as a quoted heredoc
   (`<<'SHIFT2EU_JQ_PROGRAM'`) written to a file in a `mktemp -d` directory the script removes on exit,
   and runs `jq -n -f` on it, as the guide does: no quoting of the program's single quotes, no
   difference from the committed `.jq` file. The generator refuses a program holding the delimiter line.
3. **The scripts are generated from `docs/guide/inventory.md`'s blocks**, the same blocks
   `ci/sitebuild/guide.go` reads, so the guide stays the one source of truth and the scripts and the
   page's commands cannot drift. Within that decision this PRD settles:
   - **Where the generator lives.** A new CI program, `ci/inventoryscripts` (standard library only, a
     depguard rule of its own beside `site-builder`), run by `make inventory-scripts`. The guide reading
     (`sectionCommands`, `splitCommands`, the fence and heading rules) moves from `ci/sitebuild`'s
     package main to a library both import, `ci/internal/inventoryguide`, so the page and the scripts
     split the guide the same way. Not inside `ci/sitebuild`: the scripts are needed in the release
     archive and in the repository, not only in the site's bundle, and `ci/sitebuild` constructs
     adapters, which a script generator has no reason to reach.
   - **Committed, with a currency test.** The generated scripts are committed under
     `docs/guide/inventory/`, beside the jq programs, and a test fails when one is not what the generator
     writes from the current guide and programs. Committing them lets a visitor read them on GitHub
     at the release tag (the page's "View it" opens that copy, decision 15 as superseded), ships them
     in the release archive with no `.goreleaser.yaml` change (`docs/**/*`), and puts them under
     `dev/shellcheck.sh`, which lints every tracked `.sh` file. `ci/sitebuild` copies the committed files into the bundle; it does not generate.
   - **How the guide's blocks become a script.** Each collect command becomes one function, `step_<n>`,
     with its comment as the step's name, called as `if ! step_<n>; then <record the failure>; fi`.
     Within a step, its commands are chained with `&&`: `set -e` does not apply inside a function
     called from `if`, so without the chain a step's later commands would run after an earlier one
     failed (ADR 0056). Superseded during the work: each step is run by `run_step`, whose ERR trap
     ends the step at its first failed statement, and its statements are no longer chained with `&&`
     (issue #848, decision 14, ADR 0056). A
     command whose comment starts `# Optional` runs only with `--with-optional`. The first command of
     each *Collect from ...* section, which sets the guide's variables (`AWS_REGION` and `out`; `project`
     and `out`; `subscription` and `out`), is replaced by the script's option handling: the generator
     holds that command's exact text and fails when the guide's changes, so a new variable cannot slip
     through unset. The *Build* command is used with its `-f` path and its output path replaced by the
     embedded program's and `--out`'s; the generator holds its shape the same way.
4. **Regions, projects and subscriptions.** AWS: `--region` repeatable, `--region all` for every enabled
   region (`aws ec2 describe-regions`, a read), and without `--region` the CLI's configured region. GCP
   `--project` and Azure `--subscription`, each defaulting to the CLI's current one.
5. **Shipped in the release archive too**, beside the jq programs it already ships, and on the site.

### Decisions this PRD makes

6. **The ADR.** Milestone 1 writes it: "Generate per-source inventory scripts from the inventory guide"
   (the next free number), recording decisions 1 to 3, the fake-CLI read-only test, and why not Go.
7. **Lint: the existing shellcheck.** `make lint` already runs the pinned shellcheck (`dev/lima.yaml`'s
   `shellcheckVersion` with its `# renovate:` comment, CI's `lint-shell` job, ADR 0022) on every tracked
   `.sh` file through `dev/shellcheck.sh`. Committed scripts are checked with no new tool, pin or
   container; a pinned container would be a second shellcheck to keep in step with the first.
8. **The read-only test lives in `test/e2e`.** It needs `bash` and `jq` and runs each script whole, as
   `test/e2e/inventory_guide_test.go` runs the jq programs on the recorded output under
   `test/e2e/testdata/inventory-guide/`. Those files are what the guide's commands *write* (a per-bucket
   loop merged into `s3-versioning.json`, `jq -s` over the DNSSEC calls), not each call's answer, so the
   fakes need per-call responses: milestone 1 adds them under `test/e2e/testdata/inventory-scripts/`,
   sanitised (rule 2) and derived from the existing recorded output where a file is one call's answer,
   with the answer the CLI gives after its `--query` or `--format`. The fakes are small scripts the test
   writes to a temporary `PATH` directory: each records its argv to a log, answers from a table of
   command path (and the arguments that pick a fixture, such as a bucket or a zone) to response, and
   fails on any call missing from the table. The allow list is the
   read-only scan's `cloudCLIs` paths, so one list holds both checks; it mirrors forbidigo's
   `cloud-read-only` rule and `docs/architecture.md`'s Cloud read-only rule. The static scan in
   `test/site` also reads the scripts, so a write is caught twice: in the text, and when it runs.

### Former open questions

*Decided by the maintainer (2026-12-02), as recommended.* Each keeps the reasoning it was decided on.

9. **A failed collect step goes on.** The guide's commands go on when one call fails and the guide asks
   the reader to read stderr; a script that stops at the first failure would refuse to work in an
   account with one service disabled in one region (OpenSearch Serverless and MSK answer with an error
   there). The script goes on, builds the inventory, lists every failed step at the end, and exits 1, so
   a caller can tell "built, but incomplete" from success. Azure's DNSSEC loop keeps its `|| :`, so its
   expected `NotFound` is no failure.
10. **Azure `--subscription` on every call.** The guide passes `--subscriptions "$subscription"` only to
    the Resource Graph query; the other `az` calls (Service Bus, storage, `vm list-sizes`, DNSSEC) use
    the CLI's current subscription, so with `--subscription` other than the current one the script
    would mix two subscriptions. Milestone 2 adds `--subscription "$subscription"` to every `az` call in
    the guide that takes one (the `az rest` URLs already carry the subscription in the resource ID), so
    the guide and the script read one subscription; never `az account set`, which changes the visitor's
    CLI state.
11. **AWS default region.** The CLI's configured region can come from `AWS_REGION`,
    `AWS_DEFAULT_REGION` or the profile. The script uses
    `${AWS_REGION:-${AWS_DEFAULT_REGION:-$(aws configure get region)}}`, and exits 2 with "no region:
    pass --region" when all are empty; it then sets `AWS_REGION` for each region, as the guide does.
12. **GCP default project.** `gcloud config get-value project` reads the active configuration, which
    `CLOUDSDK_CORE_PROJECT` overrides. The script uses it, prints the project it chose, and exits 2 when
    it is empty.
13. **BSD `xargs -r`.** The guide's `xargs -r` relies on BSD `xargs` accepting `-r` as GNU's no-op for
    empty input. Milestone 1 checks it on the maintainer's Mac (the macOS release in use) and, if any
    supported macOS lacks it, changes the guide's commands to guard the empty case, which also fixes the
    guide for macOS readers.
14. **Testing bash 3.2.** CI runs Linux only. Shellcheck with `shell=bash`, a test that refuses the
    bash 4 constructs listed under *Behaviour* in the generated scripts, and one manual run on macOS
    `/bin/bash` per milestone, recorded in the PR. A CI job on a macOS runner is a follow-up to propose
    only if the manual runs ever find a difference. Milestone 2 adds `make test-bash32`, a step of CI's
    Test job: the fake-CLI rows of the three scripts under bash 3.2.57, the release macOS ships as
    `/bin/bash`, copied from a pinned image, on Linux. It found issue #848: under bash 3.2 an ERR trap
    inherited through `set -E` runs inside a command substitution whose last command fails even when the
    guide handles the substitution (`if ! page=$(...)`), so a step whose guide line only warned was
    marked failed; and, under both bashes, no ERR trap runs for a failure inside a loop or a group that is
    an element of a `&&` chain other than its last. The fix (ADR 0056): every substitution a step
    assigns to a variable opens with `in_assignment`, which notes its level so the trap marks nothing
    there (the assignment's own status carries the failure, and the trap sees it there when the guide
    does not handle it); the step's statements are no longer chained with `&&`; and a loop that stands as
    a statement runs in a subshell of its own, ended with `:`, so every loop goes on after a failed call
    and so does the step. The review of that fix narrowed it: only an assignment in command position is
    marked, read with the statement's quotes, a substitution assigned through `local`, `export`,
    `declare`, `readonly` or `typeset` is refused, and so is a loop that would run at the step's own
    level (inside an `if`, a `{ ...; }` group, a `case` or a helper function), so "every loop goes on"
    holds for every loop the generator accepts. The manual macOS run stays, as the one check on a real
    Mac.
15. **"View it" opens the bundle's copy.** The bundle's copy is the one the visitor downloads and the
    manifest covers; GitHub's at the release tag shows history and highlighting. "View it" opens the
    bundle's file (served as text), and the page's existing line under each source keeps linking the
    guide on GitHub. One file, one digest. Superseded during the work: the maintainer's site review of
    PR #857 (2026-12-04) saw the same-origin "View it" save the script rather than show it, and asked
    for "View it" to open the committed script on GitHub, where it is maintained (history,
    highlighting), at the build's ref (the release tag, `main` for a dev build) in a new tab. "Download
    the script" stays the same-origin link with `download`, and the digest check is of the downloaded
    file, against the manifest. Separately, the scripts are still served as `text/plain; charset=utf-8`,
    so a direct visit to a script's URL shows it as text and the browser never runs it.
16. **Cloud Shells.** AWS CloudShell, Google Cloud Shell and Azure Cloud Shell run bash with the CLI and
    `jq`. The page names them as the easy route, and the maintainer runs each script once in its
    provider's Cloud Shell before the release that ships milestone 3, as the only real-cloud check
    (agents never run a cloud CLI).

### Open questions

None.

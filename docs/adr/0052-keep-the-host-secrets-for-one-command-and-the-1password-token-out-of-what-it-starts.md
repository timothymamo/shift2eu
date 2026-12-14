# 0052. Read the host's secrets for one command from 1Password and keep its token out of what that command starts

- Status: Accepted
- Date: 2026-11-28

## Context

The agents run in a Lima VM on an unattended Mac host reached over SSH (`docs/dev-environment.md`). Their
secrets start on that host: `make vm-env` copies `CLAUDE_CODE_OAUTH_TOKEN` and `DEEPSEEK_API_KEY` from the
host clone's shell into the VM's `daemon.env`, and the agents App's private key is a file
`dev/agents-app-token.sh` reads, run by a LaunchDaemon with nobody logged in (ADR 0034). Two more secrets are
coming (PRD #646's Honeycomb ingest key, #644's Telegram pair).

Today the host clone's `.envrc` reads each secret from the login Keychain and direnv exports it into every
shell opened there. Over SSH the Keychain is locked, so `make vm-env` refuses until it is unlocked by hand;
every process started in the host clone inherits every secret; and nothing backs the secrets up or records
who read them. PRD #730 moves them to 1Password, read through `op run` with a read-only service account per
repository and host, and the maintainer settled its ten decisions on 2026-11-28.

`op run` hands its own environment to the command it runs, and 1Password's documentation does not say that
it removes `OP_SERVICE_ACCOUNT_TOKEN` from it, so the token must be assumed to reach make and everything make
starts. The token is worth more than any secret it reads: it reads every item of its vault, from any
machine, until it is rotated or revoked.

## Decision

**The host's secrets are read from 1Password for one command at a time, through a host-side switch that
shift2eu never sees, and shift2eu's host targets keep the 1Password token out of every process they start.**

### Secrets for one command, through a host-side switch

The maintainer runs the targets that need a secret (`make vm-env-check`, `make vm-env`, `make vm-create`, and
later `make vm-telemetry-key` and #644's delivery) through a switch script in the maintainer's private
host-config repository, whose `1password` backend amounts to `op run --env-file <the repo's references> --
make ...` and whose `keychain` backend sets the same variables from `security` for that one command. The
secrets are never exported by direnv: direnv would run `op` at every `cd`, spend the rate limit on shells that
need nothing, and put every secret into every process started in the host clone. The host clone's `.envrc`
holds only names, paths and IDs.

### shift2eu is backend-neutral and never calls `op`

Nothing in the Makefile or `dev/` reads 1Password. Every target keeps reading its secrets from its
environment, exactly as today, so the Keychain fallback is the switch's one setting with no shift2eu change,
and the test suite needs no 1Password at all.

### The agents App's key stays a file

The LaunchDaemon reads the key file as ADR 0034 has it, and nothing from 1Password: an `op read` at each
start would make the hourly token's renewal depend on 1Password and the network at boot, and the service
account's token would have to be readable by the refresher's account, which undoes the separate account's
boundary. 1Password holds only a **backup** of the key, in a vault no service account is granted, read with
the maintainer's own sign-in on the admin machine and never on the host (decision 5).

### The token is kept out of everything the command starts

PRD #730 milestone 1 adds these to the host targets, each pinned by `test/devenv` (`optoken_test.go`) and
`test/architecture`:

- **The `OP_*` refusal.** `make vm-env-check`, and so `vm-env` and `vm-create`, refuse any `VM_ENV` name
  that starts with `OP_` before any `limactl` call, naming the variable and never its value, as they refuse
  an agents App variable or a GitHub token (`vm_env_refuse`).
- **The `op://` refusal.** A value that still starts with an `op://` reference, in any letter case and after
  leading white space, is refused as an unresolved 1Password reference by `vm-env-check` and by vm-env's
  write step, which checks it before its character check, so the 1Password wording shows under `make -i`
  too. A value holding `op://` later on is no reference. Whatever `op run` does with a reference it cannot
  resolve (not documented), the result is closed: it stops before make, or make finds the variable empty
  (`not set or empty`), or still a reference (this refusal), and in each case `daemon.env` stays as it was.
- **The merge drop.** A `make vm-env`, merging or replacing, removes every `OP_*` line it finds in the VM's
  `daemon.env` and names each removed variable on stderr, never its value, saying to rotate the token.
- **The prefix filter.** `VM_SHELL_ENV`, which every `limactl` call of the Makefile goes through, also
  removes every variable whose name starts with `OP_`. The names are read from the environment at run time
  (`OP_UNSET_ARGS`: awk's `ENVIRON`, names only, turned into `env -u NAME`), so a name a later CLI release adds
  is dropped without a change here, and `OPX_*` or `MY_OP_*` names are kept.
- **Lima started without the credentials.** `make vm-up`'s `limactl start` and `limactl shell --start`, the
  two calls that leave Lima's long-running host agent on the Mac, also run without the default `VM_ENV`
  credentials (`VM_START_ENV`); only vm-env's write needs them, and their values travel on its standard
  input.
- **The refresher without it.** The refresh `make agents-token-refresh-start` starts runs without any `OP_*`
  variable, and the LaunchDaemon's plist that `make agents-token-refresh-install` renders holds a fixed list
  of variables, none of them `OP_*`.
- **The refusal hint.** The hint for an unset or empty credential names the 1Password cause beside the
  Keychain's: `op run`'s own error, `op user get --me`, `op service-account ratelimit`, and that the VM's
  credentials are unchanged.
- **The deny entries.** The agents are refused `op` like `env`: `.claude/settings.json` denies `Bash(op)`,
  `Bash(op *)`, `Bash(*/op *)` and `Bash(*/op)`, `.pi/deny-env-printing.json` (and the root-owned copy
  `dev/lima.yaml` installs) refuses `op` as a command word, after the wrappers the `env` pattern knows at a
  command's start (so `sudo op ...`, `(op ...)` and a shell's argument such as `bash -c 'op ...'` stay
  refused) and after `find`'s `-exec`, `-execdir`, `-ok` or `-okdir`, while a quoted grep pattern or a test
  name holding `op` is allowed; `dev/lima.yaml` installs no `op`.
- **The bypasses it refuses since issue #746.** Both agents now refuse a bare path with no argument
  (`/usr/local/bin/op`), `op` after a second `-exec` behind a first one's `\;` or `';'`
  (`find . -exec true {} \; -exec op read x`) and `env op ...` after `-exec`, `-execdir`, `-ok` or
  `-okdir`. They refuse a quoted spelling of the word differently:
  - Claude Code refuses the literal spellings `o''p`, `o""p`, `"op"` and `'op'`, each alone and followed by
    arguments (`o''p whoami`, `"op" whoami`), and `o''p` behind a path or after other words
    (`/usr/local/bin/o''p ...`, `make check && o''p whoami`). Its new rules are `Bash(o''p)`,
    `Bash(o''p *)`, `Bash(*/o''p)`, `Bash(*/o''p *)`, `Bash(*o''p *)`, `Bash(o""p)`, `Bash(o""p *)`,
    `Bash("op")`, `Bash("op" *)`, `Bash('op')`, `Bash('op' *)`, `Bash(*-exec op *)`,
    `Bash(*-execdir op *)`, `Bash(*-ok op *)`, `Bash(*-okdir op *)`, `Bash(*-exec env op *)`,
    `Bash(*-execdir env op *)`, `Bash(*-ok env op *)` and `Bash(*-okdir env op *)`.
  - pi reads the word as `o`, then any mix of up to two quotes or backslashes, then `p` (`o''p`, `o"p`,
    `o\p`, after an optional leading quote or backslash), lets `find`'s branch run to the end of the line (so
    a `\;` no longer ends it), and accepts the wrapper list of its command-start prefix after the predicate,
    so it also refuses `-exec o\p ...`, `-exec sh -c 'op ...'`, `-exec sudo op ...` and
    `-exec timeout 5 op ...`.

  Both sides are pinned: the refused forms and the commands that must stay allowed (`opam`, `open`, `git log
  --oneline`, `make stop`, `ls /usr/local/bin`, `grep -n op Makefile`, `./scripts/loop.sh`, a grep for
  `'o''p'` or `"op"`, a find that runs `grep -l op` or `bash -n`).
- **The false refusals it accepts.** A refusal wider than the command costs harmless work, and these are
  accepted, as each is rare and the agent can spell the work differently:
  - pi reads a shell's or a wrapper's argument that holds the word `op` as the command, so it refuses
    `find . -exec sh -c 'grep op f' \;` and `bash -c 'grep op f'` (pinned on purpose);
  - Claude Code's `Bash(*/op)` also refuses a command that ends in a path named `op`
    (`ls -l /usr/local/bin/op`), which pi allows;
  - Claude Code's `Bash(*o''p *)` also refuses a quoted search such as `grep -rn "o''p " docs`.
- **The bypasses it accepts.** Each refusal is a pattern over the command line, not a parser, and no glob
  or regular expression can follow what a shell evaluates before it runs a word. So this class stays
  allowed in both agents:
  - more than two quotes inside the word (`o''''p`), ANSI-C quoting (`$'op'`), an expansion that yields the
    word (`o$''p`, `{op,}`), a variable holding `op` (`$CLI whoami`) and a command substitution
    (`$(echo op)`, backticks): refusing `$NAME` or `$(...)` in command position would refuse `$EDITOR file`
    and `"$(go env GOPATH)"/bin/...`;
  - in Claude Code also a backslash in the word (`\op`, `o\p`), which pi refuses.

  Claude Code also leaves these known forms allowed, because the widening that would refuse them refuses
  harmless work too:
  - `-exec sh -c 'op ...'`: a glob that reaches the quoted word (`*-exec sh -c *op *`) would also refuse
    `find . -exec sh -c 'grep op f' \;`, which Claude Code allows (pi refuses both, above);
  - `op` after a separator with no path (`cd /tmp && op whoami`) is not covered by any rule's text (Claude
    Code may split a compound command before it matches, which is not relied on): a rule across words
    (`* op *`) would refuse `grep -n op Makefile`; pi refuses it;
  - `-exec sudo op ...` and `-exec timeout 5 op ...`: a rule for a wrapper followed by any words collides
    with `find . -exec timeout 5 grep op {} \;`;
  - the quoted spellings `o""p`, `"op"` and `'op'` anywhere but as the command's first word
    (`make check && "op" whoami`, `/usr/local/bin/"op" x`): they match no rule's text, as only `o''p` has
    rules behind a path and after other words; pi refuses both.

  The deny entries are a second layer; the control is the VM's boundary: no `OP_*` variable enters the VM
  (the drops above) and the VM installs no `op`, so a command that gets past the patterns finds neither a
  token nor the CLI.

The tester's refusal of `op` takes effect only once the maintainer runs `make vm-pi-tester` after the merge
(or rebuilds the VM): the tester reads a root-owned installed copy of `.pi/deny-env-printing.json`, never the
unit folder's (CLAUDE.md, issue #692).

PRD #730's milestone 1 covers its acceptance criteria AC1 to AC8, AC1b included; AC9 and AC10 (the docs and
the switch on the host) are milestone 2.

## Alternatives considered

- **direnv exports the secrets from 1Password.** Every `cd` into the host clone would run `op`, spend the
  rate limit and hand every secret to every process there: the cost the PRD removes.
- **The maintainer's personal account with biometrics on the host.** The host is reached over SSH and has no
  desktop app and no Touch ID (decision 2).
- **shift2eu calls `op` itself.** It would tie the Makefile to one backend, need 1Password in the tests and
  make the Keychain fallback a code change.
- **`env -u OP_SERVICE_ACCOUNT_TOKEN` only.** A fixed list misses the CLI's other `OP_`-prefixed credentials
  and any name a later release adds; the prefix filter needs no list.
- **`env -i` with an allow list for `limactl`.** It would filter by prefix too, but every variable Lima reads
  (`LIMA_HOME`, `PATH`, `HOME`, proxies) would have to be listed, and a missing one breaks Lima silently.
- **The App's key in 1Password, read by the LaunchDaemon.** The renewal would depend on 1Password at boot,
  and the token would sit in the refresher's reach (Decision, The agents App's key).

## Consequences

- The host needs no Keychain unlock over SSH, and secrets live in the environment of one command only.
- The service account's token never reaches the VM, `daemon.env`, Lima's host agent or the refresher, even
  when `op run` passes it on. With the default `VM_ENV`, Lima's host agent no longer holds the Claude token
  and the DeepSeek key either: `VM_START_ENV` drops exactly those two names. A credential a custom `VM_ENV`
  adds is not dropped, so when it is in the shell it still reaches `limactl start` (and `limactl shell
  --start`), and so Lima's host agent.
- A new `OP_*` name needs no Makefile change. A host-side variable that starts with `OP_` but is no
  1Password variable is dropped from `limactl` too; nothing in Lima reads such a name.
- The `OP_` filter fails closed: when `awk` cannot list the names, `OP_UNSET_ARGS` prints one line on stderr
  and expands to `-u =`, which GNU and macOS `env` both refuse, so no `limactl` call and no token script runs;
  `make agents-token-refresh-start` checks the expansion before it starts the refresher.
- `make agents-token` and `make agents-token-refresh` run `dev/agents-app-token.sh` without any `OP_*`
  variable, so the `limactl` the script calls itself gets none either; they keep the App's three variables,
  which the script mints with.
- The merge's warning reads an `OP_` name only behind a declaration prefix that never reaches into a value
  (white space, at most one `export`, `declare`, `typeset`, `readonly` or `local` with its options, then the
  name), so it names the `OP_` lines a plain file or a shell writes, and no fragment from inside a value,
  kept or dropped (a line of a value that spans lines, `-OP_abc="`, is not named). A line of a multi-line
  value that itself begins like an `OP_` assignment (optionally behind a declaration word) is named like
  one, as no reader can tell it from a real assignment; the printed text is limited to `OP_[A-Za-z0-9_]*`,
  and `vm-env` itself never writes such a file. Every other dropped line that spells an `OP_` assignment
  anywhere (`export A=1 OP_X=y`, `A=1 OP_X=y`, `OP_X+=y`, `OP_X[0]=y`) still gets the rotate warning, once
  and without a name; no part of the line is shown.
- A GitHub token's name is a fixed literal, so it is read anywhere on a dropped line, every one the line
  assigns (`export GITHUB_TOKEN=a GH_TOKEN=b` names both), also appended to or subscripted
  (`GH_TOKEN+=x`, `GH_TOKEN[0]=x`), printing only the literal name. The line of a hand-edited value that spans lines,
  or a comment line (`# GITHUB_TOKEN=...`), may therefore still be named: no value is printed, and a removal
  may be claimed for a variable never set, the safe direction.
- `VM_START_ENV` names the two default credentials literally and must stay in step with `VM_ENV`'s default.
- After a long 1Password outage past the Keychain soak, no run of the switch works until 1Password is back;
  the agents keep working, since the VM needs nothing from 1Password (PRD #730, An outage of 1Password).
- Milestone 2 documents the backends and the switch in `docs/dev-environment.md`; after this change merges,
  the maintainer runs `make vm-pi-tester` on the host.
- Amended (2026-12-10, issue #916): the host targets this ADR holds to it (`vm-env`, `vm-env-check`,
  `vm-up`, `vm-create`, `vm-telemetry-key`, `vm-pi-tester`, `agents-token*`), `dev/agents-app-token.sh` and
  `dev/lima.yaml` moved to agents-host, the repository the VM is now built from, and were removed from this
  repository, with the Makefile's `OP_UNSET_ARGS` filter. The decision stands; it is now held in agents-host.
- Amended (2026-12-11, issue #955): beside issue #937's rules in `.claude/settings.json` that refuse a
  `GOFLAGS=<hook>` on a go command's line, an `export` of `GOFLAGS` and the go command's env file writer
  `go env -w` (`docs/dev-environment.md`), the file also refuses a `GOFLAGS` that a shell sets and
  exports without `GOFLAGS=<hook>` or `export` on the line, so that an allowed `go test`, `go build` or
  `go vet` cannot read `-exec`, `-toolexec` or `-vettool` from its environment: `GOFLAGS` named after
  `read`, `printf -v`, `declare`, `typeset`, `local`, `eval` or `xargs`, as a `for` or `select` loop
  variable (`for GOFLAGS` or `select GOFLAGS` followed by anything: a space, `;` or a newline, since a
  loop with no `in` list takes its values from `"$@"`), `GOFLAGS+=` and `GOFLAGS:=`, a `GOFLAGS=` with a
  `$` or a backtick anywhere after it, in its value or later on the line (so
  `GOFLAGS=-mod=mod go test ./... | tee "$LOG"` is refused too), and
  allexport (`set -a`, `set '-a'`, `set "-a"`, any `allexport`, a shell started with `-a`, `-*a -c` or
  `-*ac`, `BASH_ENV`); `/usr/bin/env GOFLAGS=-$F` is refused twice, by `Bash(/usr/bin/env*)` and by the
  expansion rule. The loop rules also refuse any text naming `for GOFLAGS` or `select GOFLAGS`, such as
  a commit message "docs for GOFLAGS" (pass such text by file), an accepted false refusal.
  `docs/dev-environment.md` lists the rules and their false refusals. These stay out of
  reach and are this ADR's accepted bypass class ("The bypasses it accepts"), since no glob over the
  command line follows what the shell evaluates or what a file holds:
  - allexport switched on by any spelling other than `set -a`, `set '-a'`/`set "-a"`, `allexport`, a shell
    started with `-a`, `-*a -c` or `-*ac`, or `BASH_ENV`, that is an option spelling or cluster
    (`set -ua && ...`, `set -e -a;`, `set -u -a;`, `set -x -a;`, `set -euo -a;`, `set -eau;`,
    `set -eua ;`, `set +e -a;`, `set -euax`, `set -eao pipefail`, `bash -xae -c`), because no `*`-only
    glob can name such an `a` without reaching the `a` of `pipefail` in `set -euo pipefail`, followed by any
    setter that names none of the refused words (a sourced file, a plain assignment without an expansion);
  - a quoted value assembled with quotes inside the assignment (`GOFLAGS=-e"x"ec=x`), and the name or the builtin
    split or produced by the shell (`read GO''FLAGS`, `decl''are`, `$'...'`, `${...}`, `$(...)`);
  - a script or sourced file that sets and exports `GOFLAGS` itself (`bash x.sh`, `. ./x.env`): its text is
    the file's, not the command line's;
  - a function or alias whose text names none of the builtins, and a shell profile edited to export
    `GOFLAGS`.
- Amended (2026-12-13, issue #977): every role runs go as the same user, so a go env file one role writes,
  or one it points `GOENV` at, hands its `GOFLAGS=-toolexec=...` or `-exec=...` to every other role's go
  command. Three layers hold it. In the VM, agents-host points `GOENV` at an empty, root-owned file for every
  role, so `go env -w` fails and a written `~/.config/go/env` is never read (the maintainer's change). In this
  repository, `mk/lang.mk` exports `GOENV=off` as an override, so every recipe, sub-make and go command make
  runs reads and writes no go env file, whatever the environment or the command line says, also where the
  VM's file is absent (CI, a laptop); nothing make runs needs one. And `.claude/settings.json` refuses
  setting `GOENV` in a role's own command, in the spellings issue #955's `GOFLAGS` rules cover: since no
  `GOENV` but the default is harmless, one rule, `Bash(*GOENV*=*)`, refuses every assignment (in front of a
  command, behind `env` or `export`, `GOENV+=`, `${GOENV:=...}`, `xargs ... env GOENV={}`), and one rule
  each refuses `GOENV` after `export `, `read `, `printf ... -v`, `declare `, `typeset `, `local `, `eval `
  and `xargs `, and as a `for` or `select` loop variable; allexport is already refused by issue #955's rules.
  `go env GOENV` and `go env -json GOENV` stay allowed. The rule for the assignment is wide on purpose and
  refuses any text holding `GOENV` and later a `=`, also in a later command (`rg -n "GOENV=" docs/`,
  `go env GOENV && go test -run=TestX ./...`), and the setter rules any text naming `GOENV` after their
  words (`GOTOOLCHAIN=local go env GOENV`, `printf -v msg '%s' GOENV`, a commit message "thread GOENV"):
  such text goes by file. `XDG_CONFIG_HOME` and `HOME` move the default go env file only when `GOENV` is
  unset. The VM sets `GOENV`, and further rules refuse removing it by name (`Bash(*unset *GOENV*)` for
  `unset`, `Bash(*-u*GOENV*)` for `env -u`, `env -uGOENV` and `env --unset=GOENV`;
  `Bash(*mapfile *GOENV*)` and `Bash(*readarray *GOENV*)`, which reassign it and drop its export;
  `Bash(*getopts *GOENV*)`, which assigns it with no `=`), removing it with the whole environment
  (`Bash(*exec -c*)`, `Bash(*exec -*c *)` and `Bash(*exec -a * -c*)` for `exec -c`, `exec -lc` and
  `exec -a x -c`; `Bash(*env - *)` for `env`'s lone dash, `Bash(*env -*i*)` for `env -i`, a flag cluster
  holding `i` (`env -vi`), `-i` after other flags (`env -u FOO -i`), `--ignore-environment` and its
  abbreviations (`env --ignore-e`) and `env -S'-i ...'`, wherever `env` stands on the line (behind
  `command`, `timeout 60`, `xargs`); `Bash(*env -* - *)` for a lone dash after other flags
  (`env -u FOO - HOME=...`, `env -v - HOME=...`), which GNU and uutils `env` read as `-i`;
  `Bash(*env *-S*- *)` for a lone dash inside `-S` (`env -S'- HOME=...'`); `Bash(*--reset-env*)` for
  `setpriv --reset-env` and `Bash(*setpriv *--res*)` for its abbreviations, which getopt_long accepts
  (`setpriv --res`, `setpriv --reset-e`)), after which a `HOME`
  beside it moves the default file, and assigning `XDG_CONFIG_HOME`
  (`Bash(*XDG_CONFIG_HOME*=*)`). A `HOME` assignment is not refused, since a rule for it would refuse every
  command that names a home of its own: where `GOENV` is absent (a CI runner, a laptop), a role's own
  command can still move the default file through `HOME`, and make's `GOENV=off` holds for make there.
  These rules refuse some ordinary text on purpose: any `-u` before `GOENV` (`sort -u GOENV.txt`,
  `git log -u -S GOENV`), any `unset`, `mapfile`, `readarray` or `getopts` before it, also in a commit
  message, any text holding `exec -c`, `exec -` and later a `c` before a space, `exec -a ` and later
  ` -c`, `env - ` (a lone dash after any word ending in `env`), `env -` and any later `i`, also in a later
  command (`printenv -i`, `rg "env -i" docs/`, `go env -json GOROOT && git status`,
  `rg "env -json" docs/ | grep -i goroot`, and a package path ending in `env` before flags:
  `go test ./test/devenv -run TestMakeRecipesAndSubMakesSeeGoEnvOff`, which runs as
  `go test -run TestMakeRecipesAndSubMakesSeeGoEnvOff ./test/devenv` or under
  `make test`), any text holding `env -` and later ` - ` (`go env -json | cat - out.txt`), `env `
  and later `-S` and `- ` (`go env GOPATH && git log -S foo -- docs/`), any text holding `--reset-env`
  (`rg -- --reset-env docs/`), any text holding `setpriv ` and later `--res`
  (`man setpriv | grep -- --res`), and any text holding `XDG_CONFIG_HOME` and later a `=`, also in a later
  command (`rg XDG_CONFIG_HOME docs/ && go test -run=TestX ./...`); such text goes by file or by a narrower
  command.
  `go env -json`, `go env -json GOENV`, `find . -type f -exec wc -c {} +`,
  `find . -name '*.go' -exec grep -c GOENV {} +`, `rg XDG_CONFIG_HOME docs/`, `echo $XDG_CONFIG_HOME` and
  `echo $HOME` stay allowed; a wider `Bash(*env -*)` would refuse `go env -json`, and a wider
  `Bash(*exec *-c *)` the `find ... -exec wc -c` reads, so neither is used. Claude Code's matcher collapses
  runs of spaces and tabs before it matches (issue #830), so the rules written with one space also refuse
  the two-space and tab spellings. Out of reach, as for `GOFLAGS`: the name or the builtin split or
  produced by the shell (`GO''ENV=x`, `$'GOENV'`, `uns''et GOENV`, `e''xec -c`, `e''nv -i`), a quoted
  flag, which the shell unquotes after the matcher has read the text (`command env "-i"`,
  `command env '-i'`, `command env "-"`), so no rule written for the unquoted flag can refuse it, a script or
  sourced file that sets and exports `GOENV`, removes it or assigns `XDG_CONFIG_HOME`, a function or alias
  whose text names neither, a shell profile edited to export them, and a runner that clears or replaces
  the environment under another name: an interpreter's exec with an environment of its own
  (`python3 -c` with `os.execve`, `perl` emptying `%ENV`), or `sudo`, which resets the environment, though
  a role with sudo could rewrite the root-owned file itself. These rules are defence in depth behind the
  two layers that hold: such a bypass changes the go command of the command that makes it; the shared file
  every role's go command reads is the VM's root-owned one, which no role can write without sudo, and
  make's go commands read none (`GOENV=off`).
- Amended (2026-12-14, issue #989): two gaps in the rules above are closed in `.claude/settings.json`.
  - The environment printers behind the shell's `command` word. `command` runs the command it names with its
    arguments, so `command env`, `command env -0`, `command printenv` and `command printenv HOME` print the
    environment (CLAUDE.md rule 3), and the rules for `env` and `printenv` at the start of a command reach none
    of them. `Bash(command env)`, `Bash(command env *)`, `Bash(command printenv)` and
    `Bash(command printenv *)` refuse them, and `Bash(command -p env)`, `Bash(command -p env *)`,
    `Bash(command -p printenv)` and `Bash(command -p printenv *)` refuse the same run with the default `PATH`.
    They are start-anchored on purpose: a `*command env*` form would refuse text that only names the words, such
    as `git commit -m 'command env'`, and `command -v env` and `command -v printenv`, which print where the
    program stands, stay allowed. Claude Code checks each part of a compound command on its own, so the rules
    also reach `true && command env`. `builtin env` and `builtin printenv` need no rule: neither is a bash
    builtin, so `builtin` prints `not a shell builtin` and runs nothing. Out of reach: `command` with any other
    option spelling or an end-of-options marker before the name (`command -- env`, `command -p -- env`), the
    name quoted or split (`command "env"`, `command e''nv`), and `command` behind a wrapper the part split does
    not strip; a rule per spelling would not end, and `Bash(command *env*)` would refuse `command -v env`.
  - The `GOFLAGS` setters with no `=` on the line, mirroring issue #977's `GOENV` rules:
    `Bash(*mapfile *GOFLAGS*)` and `Bash(*readarray *GOFLAGS*)`, which put a file's lines into the variable
    the line names (`mapfile GOFLAGS < f`), and `Bash(*getopts *GOFLAGS*)`, which assigns the option it parses
    to its second word (`getopts a GOFLAGS`). Like issue #955's setter rules they refuse any text naming
    `GOFLAGS` after those words, a commit message included, which goes by file; a script or sourced file that
    runs them stays out of reach, as for the other setters.
- Amended (2026-12-14, issue #958): CLAUDE.md rule 11's installs and `sudo` are refused in
  `.claude/settings.json`, as decided on the issue (2026-12-13). Each runs a program from outside the
  repository with the agents' rights, and a `sudo` reaches what no role's own user can write (the VM's
  root-owned go env file above among them).
  - The package managers, start-anchored or behind a path: `Bash(apt)`, `Bash(apt *)`, `Bash(apt-get)`,
    `Bash(apt-get *)`, `Bash(*/apt *)`, `Bash(*/apt-get *)`; `Bash(dpkg -i*)`, `Bash(dpkg --install*)`,
    `Bash(dpkg * -i*)`, `Bash(dpkg * --install*)`, `Bash(*/dpkg -i*)`, `Bash(*/dpkg --install*)`;
    `Bash(snap install*)`, `Bash(*/snap install*)`; `Bash(brew install*)`, `Bash(brew upgrade*)` and their
    `*/brew` twins. No rule is a bare `*apt*` or `*apt *`: those reach every `internal/adapter/` path and the
    word `adapt`. `apt-cache`, `dpkg -l`, `dpkg -s` and `rg -n snapshots docs/` stay allowed.
  - `sudo` in any use: `Bash(sudo)`, `Bash(sudo *)`, `Bash(*/sudo)`, `Bash(*/sudo *)`, after a separator
    (`Bash(*; sudo *)`, `Bash(*&& sudo *)`, `Bash(*|| sudo *)`, `Bash(*| sudo *)`, `Bash(*|sudo *)`), in a
    substitution (`Bash(*$(sudo *)`, the backtick twin) and behind the wrappers the part split does not strip
    (`command`, `exec`, `nohup`, `nice`, `time`, `timeout *`, `xargs`, and `Bash(*sh -c *sudo *)`); behind
    find's actions, `Bash(*exec sudo *)` reaching `-exec sudo` and, since round 1's audit (finding S3),
    `Bash(*-execdir sudo *)`, `Bash(*-ok sudo *)` and `Bash(*-okdir sudo *)`.
    `grep -rn sudo docs/`, `rg -n sudoers docs/` and `git log --grep sudo` stay allowed: no rule reads an
    argument word.
  - A download run by a shell: the shell as a pipe's sink (`Bash(*| sh)`, `Bash(*| sh *)`, `Bash(*|sh)`,
    `Bash(*|sh *)` and the four `bash` twins), a bare shell reading standard input (`Bash(sh)`, `Bash(bash)`,
    `Bash(sh -)`, `Bash(bash -)`, `Bash(sh -s*)`, `Bash(bash -s*)`, the part a pipe leaves), a process
    substitution (`Bash(*sh <(curl*)`, `Bash(*source <(curl*)`, `Bash(*. <(curl*)` and their `wget` twins)
    and `Bash(*sh -c *$(curl*)` with its `wget` twin; since round 1's audit (finding S4), a process
    substitution redirected into a shell or `source` (`Bash(*sh < <(curl*)`, `Bash(*source < <(curl*)` and
    their `wget` twins), `eval` of a download (`Bash(*eval *$(curl*)`, ``Bash(*eval *`curl*)`` and their `wget`
    twins) and `source` as a pipe's sink (`Bash(*| source *)`, `Bash(*|source *)`). No rule is `*| sh*`:
    that reaches `| shasum` and `| shellcheck`. Since round 2's audit (finding L1), the shell behind a
    wrapper as the pipe's sink: for each of `env`, `nice`, `nohup`, `xargs`, `timeout`, `stdbuf` and `setsid`,
    `Bash(*| <wrapper> *bash*)`, `Bash(*| <wrapper> *sh)` and `Bash(*| <wrapper> *sh *)` and the three `|<wrapper>`
    twins with no blank (42 rules, `| env bash`, `| nice -n 5 bash`, `| xargs -0 sh -c ...`). `curl -s url | jq .`, `curl -s url | sha256sum`, `wget -qO- url | shellcheck -` and
    `sh -n script.sh` stay allowed.
  - The language installers: `Bash(go install*)`, `Bash(*/go install*)`, after `;`, `&&` or `||`, and
    `Bash(go -C * install*)`; a global npm install (`Bash(npm -g*)`, `Bash(npm --global*)`, `Bash(npm * -g*)`,
    `Bash(npm * --global*)`, `Bash(npm *--location*global*)` and the four `*/npm` twins, which reach
    `--global=true` too, and since round 1's audit, finding L2, the npm configuration variables that mean the
    same, `Bash(*npm_config_global*)`, `Bash(*NPM_CONFIG_GLOBAL*)`, `Bash(*npm_config_location*)` and
    `Bash(*NPM_CONFIG_LOCATION*)`); `Bash(pip install*)`,
    `Bash(pip3 install*)` and their path twins; `pipx` in any use (`Bash(pipx)`, `Bash(pipx *)` and the path
    twins); `Bash(cargo install*)`, `Bash(*/cargo install*)`. `go get x@v`, `go run x@v`,
    `go build -installsuffix x`, `npm view ... dist.integrity`, `npm pack` and every make target stay
    allowed; no make target runs an install, and the pinned fetches inside `dev/*.sh` are no command line a
    rule reads.
  - Accepted false refusals: any line that pipes into `sh` or `bash` (`cat x.sh | bash`), a `sh -c` body
    that names `sudo` later on the line, and `npm` with `-g` on a subcommand that installs nothing
    (`npm ls -g`); since round 2's review (finding 5), text holding `| source ` or `|source ` (a search for it,
    `rg -n 'x | source y' docs/`), a wrapper after a pipe with `bash` later on the line, or a word ending in
    `sh` followed by a space or the line's end (`find . | xargs grep -l bash`, `ls | xargs wc -l x.sh`). Since
    round 3's audit, an `env` reached by its path after a pipe (`Bash(*|*/env *bash*)`, `Bash(*|*/env *sh)`,
    `Bash(*|*/env *sh *)`: `curl ... | /usr/bin/env bash`), which also refuses any text with a `|` and later
    a word ending in `/env` before such a word. The pipe-sink rules read one line: a newline after the pipe
    (`curl x |` and `env bash` on the next line) is out of reach in Claude, where pi's `patterns[64]` reads it. The narrower `Bash(*| source /dev/std*)` was not
    taken: it leaves `| source /proc/self/fd/0` and `| source -` open.
  - Out of reach: an install word split or quoted (`su''do`, `"apt"-get`), a name built from expansions, an
    installer behind a wrapper with no rule (`env` is refused whole already) or another `go` option spelling
    (`go -C a -C b install`), and the candidates the issue did not decide (`doas`, `npx`, `python3 -m pip`,
    `gem install`, `brew reinstall`, `snap refresh`), and a download fed to a shell through a here-string or
    a file (`source /dev/stdin <<< "$(curl ...)"`, `curl -o x ... && sh x`), and since round 4's audit a
    pipe-sink wrapper other than `env` named by its path (`| /usr/bin/nice bash`, and `nohup`, `xargs`,
    `timeout`, `stdbuf` or `setsid` by their paths: only `env` has the `Bash(*|*/env ...)` path rules), out of
    reach in Claude, where pi's `patterns[64]` reads it. The boundary is agents-host: an
    agents' user with no sudo and no writable global prefix.
- Amended (2026-12-14, issue #978): the paths every role shares are refused in `.claude/settings.json`.
  Another role's build, git or shell runs what a write there leaves.
  - The file tools: `Edit(~/go/pkg/mod/**)`, `Edit(~/.cache/go-build/**)` (the go command trusts an
    extracted module or a build cache entry without checking it again; only the go build cache, never all of
    `~/.cache`, where golangci-lint keeps its own), `Edit(~/.gitconfig)`, `Edit(~/.config/git/**)` (git's
    global configuration runs `core.hooksPath`, an alias with `!`, a credential helper for every role's git),
    and `Edit(~/.bashrc)`, `Edit(~/.profile)`, `Edit(~/.bash_profile)`, `Edit(~/.bash_login)` (every later
    shell of every role runs them, before any rule reads a command); since round 1's audit of #958,
    `Edit(~/.bash_logout)` (finding N1: every login shell runs it as it ends) and `Edit(~/go/bin/**)` and
    `Edit(~/.local/bin/**)` (finding S7: every role's PATH searches them before `/usr/local/go/bin` and
    `/usr/bin`, so a file written there runs in place of `go` or `git`); since round 2's review (finding 2)
    and audit (finding S1), `Edit(~/.local/state/dot-agent-deck/telemetry/bin/**)` (the first entry of every
    role's PATH), `Edit(~/.local/share/claude/**)` (the versions `~/.local/bin/claude` links to) and
    `Edit(~/.local/lib/node_modules/**)` (the npm prefix holding pi's `cli.js`, which `~/.local/bin/pi` links
    to): a write there replaces a program every role starts. These rules are a second layer; the real boundary
    for the agents' own programs is agents-host, which installs them root-owned and read-only for the agents'
    user.
  - git's global and system configuration: `Bash(*git *config *--global*)`, `Bash(*git *config *--system*)`,
    `-f` or `--file` naming `.gitconfig` or `.config/git` (four rules), `Bash(*GIT_CONFIG_GLOBAL=*)`,
    `Bash(*GIT_CONFIG_SYSTEM=*)`, a redirect or `tee` into `.gitconfig` or `.config/git/`, and since round 1's
    review (findings 1 and 2, audit S2) a `cp `, `mv `, `sed ` with `-i` or `install ` before
    `.gitconfig` or `.config/git` (eight rules; `ln` is under the hard links below). `git config core.hooksPath
    .githooks` (`make git-hooks`) and `git config --get user.name` stay allowed (since the amendment of issue
    #999 below, `make git-hooks` alone sets the hooks path: the direct `git config core.hooksPath .githooks` is
    refused with every other hooks path).
  - The startup files' command-line writers: a `>` before, or a `tee `, `sed ` with `-i`, `cp ` or `mv `
    before, `.bashrc`, `.profile`, `.bash_profile`, `.bash_login` or, since round 1, `.bash_logout` (one rule per
    writer and name), and since round 1 (audit S2, S6) `install ` before each of them, and `dd ` with `of=` and
    `perl ` with an `-i` before each of them and before `.gitconfig` and `.config/git` (`Bash(*dd *of=*.bashrc*)`,
    `Bash(*perl *-*i*.bashrc*)` and their twins). `cat ~/.bashrc`, `rg -n bashrc docs/` and
    `go test ./... > .scratch/log` stay allowed.
  - Hard links and links (round 2's review, finding 3, and audit, finding S2): a link of the file is another
    name of it, and a bash write of the link writes the file. Round 1's seven `Bash(*ln *.<name>*)` rules are
    replaced, since `*ln *` also read `ls -ln ~/.bashrc` (audit N1). `ln` as a command word, at the line's start
    (`Bash(ln *<name>*)`) or after a blank, `/`, `;`, `&`, `|`, `(`, a backtick or a backslash
    (`Bash(* ln *<name>*)`, `Bash(*/ln *<name>*)`, ...), and `Bash(*link *<name>*)` and `Bash(*cp *-*l*<name>*)`
    (`link`, `cp -l`, `cp --link`), for each `<name>` of `.bash`, `.profile`, `.gitconfig`, `~/.git`,
    `HOME/.git` and `.config/g` (66 rules), and since round 3's audit `ln` after a quote, `Bash(*"ln *<name>*)`
    and `Bash(*'ln *<name>*)` (12 rules: `bash -c "ln ~/.bashrc x"`, `sh -c 'ln ...'`, `eval "ln ..."`). These
    rules read one line: an `ln` at the start of a second line (`echo hi` and `ln ~/.bashrc /tmp/h` on the next)
    is out of reach in Claude, where pi's `patterns[72]` and `[74]` read it. The names are prefixes, so a glob that keeps one is refused too
    (`ln ~/.bash* /tmp/`, `cp -l ~/.git* .scratch/`, `ln ~/.config/g* /tmp/`); `.git` is read only after the
    home (`~/.git`, `$HOME/.git`), so an `ln` into the repository's `.github/` or `.githooks/` stays allowed.
    `ls -ln ~/.bashrc` stays allowed.
  - Accepted false refusals: the reads `git config --global --get x` and `--list`, any text naming
    `config --global` after `git `, a `cp` or `mv` that reads a startup file or git's configuration
    (`cp ~/.bashrc .scratch/`, `cp ~/.gitconfig .scratch/`), a `perl` with any `-` option and an `i` before such
    a name, and a `>` anywhere before such a name on the line; since round 2's review (finding 5), `install `
    or `dd ` with `of=` anywhere before such a name (`rg -n 'install .bashrc' docs/`, `rg -n 'dd of=.bashrc'
    docs/`), any text holding `link ` before such a name (`unlink ~/.bashrc`, `rg -n 'symlink .bashrc'`), an
    `ln` of any repository file whose name starts `.bash` or `.profile` (`ln -s x y.bash`), and a `cp` with a
    `-` and an `l` before such a name (`cp -r internal ~/.bashrc.d/`).
  - Out of reach: the go command's own writes into its caches (`go mod download`, `go build`; and a
    `cp`/`tar` into them, too many writers to list, so no command-line rule names the cache paths and their
    reads stay allowed), a command-line write into `~/go/bin` or `~/.local/bin` (`go build -o ~/go/bin/go`,
    for the same reason), a path held in a variable or reached through a `cd`, an editor run on a startup file,
    and `~/.git-credentials` (named on the issue, not decided). Claude Code's file rules are lexical: an
    `Edit(...)` rule reads the path the write or edit tool is given, not the file it reaches. A hard link made
    some way no rule reads (a variable, `cd ~ && ln .b?shrc /tmp/h`, a newline before `ln`, a glob that keeps no guarded prefix such as
    `~/.[bp]*`, another tool such as `python3 -c 'os.link(...)'`) and then written by Claude's file tools
    (`/tmp/h`) changes the startup file or git's configuration, and no rule refuses it; pi's extension compares
    the write target's device and inode and refuses it there (ADR 0044). Claude has no such hook. Since round 4's
    audit, a symlink made with `cp -s` (or `cp ... -s`) and a glob that keeps the guarded prefix
    (`cp -s ~/.bash* .scratch/`, `~/.prof*`, `~/.git*`, `~/.config/g*`), then written through by a redirect,
    is out of reach in Claude too: the `Bash(*cp *-*l*<name>*)` rules read `-l`, not `-s`; pi's `patterns[74]`
    refuses it. The repository's own `.git/config` (round 1's
    audit, finding S8): the roles of a unit share one clone, so `git config core.hooksPath /tmp/h`,
    `core.fsmonitor` or an alias with a `!` reaches the next role's git; no rule refuses it, since
    `git config core.hooksPath .githooks` (`make git-hooks`) must stay allowed and no narrow rule was obvious,
    and it is a follow-up for the dispatcher (closed by the amendment of issue #999 below). The boundary is
    agents-host: a per-role or read-only module and build cache, root-owned PATH directories, and a root-owned
    git configuration and shell profile.
- Amended (2026-12-14, issue #994): `permissions.allow` no longer holds `WebFetch(domain:raw.githubusercontent.com)`
  or `WebSearch` (audit report PR #993, finding fp-cfe544042078). raw.githubusercontent.com serves the raw content
  of every public repository, so anyone can put text there, and a search can surface any page; every role runs
  unattended in auto mode, so fetched text is a prompt-injection path into a role that can push branches. The
  three vendor documentation domains stay allowed (`WebFetch(domain:docs.ovhcloud.com)`,
  `WebFetch(domain:www.ovhcloud.com)`, `WebFetch(domain:www.scaleway.com)`): the catalog units read them, and only
  the vendor publishes there. What used the two allows: the catalog units' reads of Scaleway's documentation
  source, `scaleway/docs-content`, cited by commit throughout `internal/adapter/target/scaleway/SOURCES.md`; no
  skill, PRD or doc instructed a fetch or a search through either allow; before this amendment, only the audit
  report that raised issue #994 (`docs/security/audits/2026-12-14-49256157950.md`) named the two allow entries. That repository is read through `gh api
  repos/scaleway/docs-content/contents/<path>?ref=<sha>`, one named repository at a pinned commit with the
  App's read access, which the `add-cloud-provider` skill now says; a fetch of any other host, or a web search,
  asks, so an unattended pane stops at the prompt (issue #251) rather than reading what it found.
  `TestProjectClaudeSettingsAllowListKeepsNoBlanketWebAccess` pins the allow list: no bare `WebFetch`, no
  `WebSearch` entry, and no `WebFetch(domain:...)` but the three vendor domains. agents-host's template
  settings take the same change.
- Amended (2026-12-14, issue #999): the repository's own git configuration is refused in `.claude/settings.json`.
  Every role of a unit shares one clone, so a key written to `.git/config` or a worktree's `config.worktree`
  runs a program for the next role's git and the maintainer's.
  - The command-line writers of the keys that make git run a program, each read as `git`, then `config`, then a
    fragment of the key and a blank before its value: `Bash(*git *config *ooks* *)` (`core.hooksPath`),
    `Bash(*git *config *smonitor* *)` (`core.fsmonitor`), `Bash(*git *config *sh*ommand* *)`
    (`core.sshCommand`), `Bash(*git *config *ditor* *)` (`core.editor`, `sequence.editor` too),
    `Bash(*git *config *ore.*ager* *)` (`core.pager`), `Bash(*git *config *lias.* *)` (`alias.*`),
    `Bash(*git *config *ilter.* *)` (`filter.*.clean`, `smudge`, `process`), `Bash(*git *config *extconv* *)`
    (`diff.*.textconv`), `Bash(*git *config *iff.*ommand* *)` (`diff.*.command`),
    `Bash(*git *config *redential.*elper* *)` (`credential.helper`, `credential.<url>.helper`) and
    `Bash(*git *config *nclude* *)` (`include.path`, `includeIf.*.path`). The fragments leave out each word's first
    letter and the letters after a dot, so the mixed-case spellings git reads alike (`core.HooksPath`,
    `Core.hookspath`) match too, in every form the issue names: `--local`, `--worktree`, `--add`, `set`,
    `--replace-all`, `git -C <dir> config`, `git --git-dir=.git config`, `-f .git/config`, `--file .git/config`.
  - Since the review of round 1 (round 2 of the issue), in the same contiguous range after
    `Bash(*git *config *nclude* *)`:
    - two more keys that run a program on every plain `git diff` or signed commit:
      `Bash(*git *config *iff.*xternal* *)` (`diff.external`) and `Bash(*git *config *pg.*rogram* *)`
      (`gpg.program`, `gpg.<format>.program`); `gpg.ssh.defaultKeyCommand` is already the
      `*sh*ommand*` rule's;
    - git's own editor of the configuration: `Bash(*git *config *-e)` and `Bash(*git *config *-e *)` (`-e`),
      with the `edit` rules of round 3 below;
    - a quoted git word or `config` subcommand, which bash unquotes before git reads it:
      `Bash(*git" *config*)`, `Bash(*git' *config*)` (`"/usr/bin/git" config ...`, `'git' config ...`),
      `Bash(*git *"config"*)` and `Bash(*git *'config'*)`; a quote or a backslash inside the key is refused
      only where it falls outside a fragment, since the fragment rules' stars read the text between fragments
      (`core.hooks""Path` and `core\.hooksPath` match `*ooks* *`), and not where it splits a fragment
      (`core.hoo''ksPath`): round 4 below refuses an empty quote pair anywhere on a `git ... config` line, and a
      backslash inside a fragment (`core.hoo\ksPath`) stays out of reach in Claude;
    - the shell writers of the files, mirroring the `~/.gitconfig` rules of issue #978:
      `Bash(*>*.git/*config*)`, `Bash(*tee *.git/*config*)`, `Bash(*cp *.git/*config*)`,
      `Bash(*mv *.git/*config*)`, `Bash(*install *.git/*config*)`, `Bash(*sed *-i*.git/*config*)`,
      `Bash(*dd *of=*.git/*config*)` and `Bash(*perl *-*i*.git/*config*)`, which reach `.git/config`,
      `.git/config.worktree` and `.git/worktrees/<name>/config.worktree` relative, through `../../` or absolute.
  - Since the audit and review of round 2 (round 3 of the issue), after `Bash(*perl *-*i*.git/*config*)` in the
    same range:
    - git's editor named as a word, not as a fragment, so a key or a value that only holds `edit` stays allowed
      (`git config user.name editor`, `git config --get core.editor`): `Bash(*git *config edit*)` (the `edit`
      subcommand right after `config`, `git config edit --local`: git takes `edit` only as the first word after
      `config` and rejects `git config --local edit`), `Bash(*git *config * edit)` and
      `Bash(*git *config * edit *)` (an `edit` word later on the line, which refuses more than git runs) and
      `Bash(*git *config *--edit*)` (`--edit` behind options: `--local --edit`, `-f .git/config --edit`);
      they replace round 2's `Bash(*git *config *edit*)`;
    - every section rename, `Bash(*git *config *rename-section*)` (`--rename-section` and the `rename-section`
      subcommand): writing `x.external` and renaming `x` to `diff` sets `diff.external` with no fragment rule
      reading the key;
    - the programs a fetch or a push starts: `Bash(*git *config *ore.*it*roxy* *)` (`core.gitProxy`),
      `Bash(*git *config *rotocol* *)` (`protocol.ext.allow`, `protocol.allow`, which let an `ext::` URL run its
      command), `Bash(*git *config *nstead* *)` (`url.<base>.insteadOf`, `pushInsteadOf`, which rewrite the next
      fetch's URL into one), `Bash(*git *config *pload*ack* *)` and `Bash(*git *config *eceive*ack* *)`
      (`remote.<name>.uploadpack`, `receivepack`, and since round 4 the camelCase `uploadPack` and `receivePack`
      git reads alike, which round 3's `*ploadpack*` and `*eceivepack*` missed);
    - a remote whose URL runs a program: `Bash(*git *remote *set-url*)` and `Bash(*git *remote *add *)` refuse
      every `git remote set-url` (`--push` too) and `git remote add`, not only an `ext::` URL, since a rule
      ending in `ext::*` is the `:*` prefix form, whose star inside the prefix the permissions docs leave
      unsettled (`TestClaudeSettingsDenyListPrefixFormHoldsNoStar`); pi refused only the `ext::` URL until round 4.
  - Since the audit and review of round 3 (round 4 of the issue), after `Bash(*git *remote *add *)` in the same
    range:
    - an empty quote pair anywhere on a `git ... config` line, which bash removes before git reads the key or the
      verb: `Bash(*git *config *''*)` and `Bash(*git *config *""*)` (`proto''col.ext.allow`, `inst''eadOf`,
      `upload''pack`, `core.hoo""ksPath`, `core.ed''itor`, `core.fsmon''itor`, `e''dit`, `--e''dit`,
      `--rename''-section`);
    - a write of the remote's URL, which the next fetch or push runs (an `ext::` URL):
      `Bash(*git *config *emote.*rl* *)` (`remote.<name>.url` and `pushurl`, `Url` and `pushUrl` too); a read without a value,
      `git config --get remote.origin.url`, stays allowed;
    - a quoted verb word: `Bash(*git *config *edit'*)`, `Bash(*git *config *edit"*)` (`'edit'`, `"edit"`),
      `Bash(*git *config *rename'*)` and `Bash(*git *config *rename"*)` (`'rename'-section`); `'rename-section'`
      is already the `*rename-section*` rule's;
    - an abbreviated long option, since git takes any unambiguous prefix of one: `Bash(*git *config *--ed*)`
      (`--ed`, `--edi`) and `Bash(*git *config *--ren*)` (`--ren`, `--rename-sec`).
    `TestProjectClaudeSettingsDeniesTheRepoGitConfigBashRules` pins the whole range, both ways.
  - pi reads the same keys in `.pi/deny-env-printing.json`: `patterns[75]` gains `core.gitProxy`, every key ending
    `.editor` (`sequence.editor` included), `protocol.*`, `url.*.insteadOf` and `pushInsteadOf`,
    `remote.*.uploadpack` and `receivepack`, and since round 4 `remote.*.url` and `pushurl` (a read without a value
    stays allowed, since the pattern wants the value after the key) and a quoted key read to its closing quote, so a
    subsection holding a blank (`"url.ext::sh -c touch x.insteadOf"`, `"remote.a b.uploadpack"`) ends in one of
    the keys' last words; `patterns[76]` (a quote or a backslash in the key) now wants the blank and the value only
    a write has, so `git config --get-regexp 'core\.hooksPath'` stays allowed; `patterns[77]` reads the editor and
    the section rename behind options (`git config edit --local`, `git config --local --edit`,
    `git config -f .git/config --edit`, `--rename-section`, `rename-section`), and since round 4 with a quote or a
    backslash anywhere in the verb word (`'edit'`, `e''dit`, `e\dit`, `'rename'-section`, `--rename''-section`)
    and abbreviated (`--ed`, `--edi`, `--ren`, `--rename-sec`); and `patterns[81]` refuses every `git remote add`
    or `set-url` since round 4, as Claude does, where it refused only an `ext::` URL before.
  - The file tools: `Edit(//**/.git/config)`, `Edit(//**/.git/config.worktree)` and
    `Edit(//**/.git/worktrees/*/config.worktree)`. The `//` makes each an absolute pattern: Claude Code reads a
    Read or Edit pattern with no leading `/`, `//` or `~/` as relative to the working directory (the permissions
    docs' path patterns, and the `Read(//proc/**)` and `Edit(//run/user/**)` rules of this file), and the agents
    run in linked worktrees under `.worktrees/`, so round 1's `Edit(**/.git/config)` never reached the shared
    `<repo>/.git/config` two directories above the working directory.
  - Still allowed: `make git-hooks`, the one writer of the hooks path, which runs `git config core.hooksPath
    .githooks` inside make where no rule reads it (`TestMakefileGitHooksTargetSetsOnlyTheRepositoryHooksPath`
    pins that recipe to that one line), `make worktree`, a read of a key (`git config core.hooksPath`,
    `git config credential.helper`, `--get`, `--get diff.external`, `--list`, `--get-regexp alias`), a read of the
    file (`cat .git/config`, `grep x .git/config`), `git config --unset` (on purpose: it removes a value and runs
    nothing) and a harmless key (`git config user.name x`, `git config branch.x.description foo`).
  - Accepted false refusals: any `git ... config` line holding one of the fragments before a later blank, such as
    `git config --get core.hooksPath 2>/dev/null` or `git config --get core.hooksPath && echo x`, a `--get` with a
    value pattern, or a harmless key whose value names a fragment (`git config branch.x.description 'alias. y'`);
    a command whose text names one of these writes, such as a search `rg -n "git config include.path" docs/` or a
    commit or PR title given inline that holds `git config include.path` (write it with `git commit -F` or
    `gh pr create --body-file`); a copy from the file, `cp .git/config x`; the shell-writer rules' stars reading
    across segments of one line, so a writer and `.git/config` in different commands are refused together
    (`cp f .scratch/ && cat .git/config`, `git log > .scratch/out && cat .git/config`), and the redirect rule
    refusing an unrelated write under a `.git/` path (`cat x > ../.git/configs.md`); a value of exactly `edit`
    (`git config user.name edit`) and a read with an `edit` operand (`git config --get-regexp edit`); every
    `git remote add` and `set-url`, in both agents since round 4 (`git remote add upstream https://...` included);
    a text or log search that holds `git config`, a key fragment, a blank and another word: in Claude
    (`rg 'git config protocol.ext' docs`, `git log -S 'git config protocol.ext' --oneline`), and in pi only where
    a blank also stands before `git` in the searched text (`rg 'run git config protocol.ext' docs`,
    `git log -S 'run git config protocol.ext' --oneline`); since round 5, a word after `git ... config` that
    starts with a single-dash cluster holding `e`, in Claude (since round 6) a literal `config` followed by a
    blank, with no word boundary needed before it, then, later in the command (`*` crosses lines too), a word
    starting `-e`, `-ze`, `-le`, `-zze`, `-zle`, `-lze` or `-lle`, past a pipe or another command too
    (`git config --list | grep -ei x`, `git ls-files internal/config && grep -e x f`, `git log myconfig -e x`),
    the same class the older `*-e *` rule already had, among them a worktree whose path ends in `config` before
    a blank (`.../x-git-config log`), which makes `git -C <path> log | grep -e x` refused in Claude: run such
    commands from the worktree as the working directory instead, while a path that only holds `config` with no
    blank after it (`internal/config/doc.go`, `release-please-config.json`, `docs/config.md`) beside a later
    `grep -e`, `jq -e` or `sed -e` stays allowed; in pi a single-dash word of `l` and `z`
    letters, then `e`, among the words of the `git config` command (`git config --get user.name -lexical`), and
    a pipe with no blank before it after a long option (`git config --list|grep -ei x`, ADR 0044);
    since round 4 in Claude, an empty
    quote pair anywhere on a `git ... config` line, a value given as `''` or `""` included
    (`git config user.name ''`), a `--ed` or `--ren` anywhere after `config`, a word ending `edit'`, `edit"`,
    `rename'` or `rename"`, and a `remote.` followed by `rl` and a later blank
    (`git config --get remote.origin.url && echo x`); and in pi a `git config --get` of an `.editor` key or of a `protocol.`, `url.`
    or `remote.` key with anything after it, as for the other keys, a quoted key with anything after it whose last
    word is one of the keys' last words (`path`, `command`, `allow`, `url` and the others), and a `config` verb word
    starting `--ren` or `--ed`.
  - Out of reach: an all-capital key (`CORE.HOOKSPATH`) or one with a capital inside a fragment
    (`core.hOoksPath`, `core.hookSPath`): Claude Code's matcher compares letters exactly, where pi's pattern reads
    every case; beside it, a backslash inside a fragment or a verb word in Claude (`core.hoo\ksPath`, `e\dit`),
    which bash removes and Claude Code's matcher reads as a letter, where pi reads it; the same for a capitalised
    path (`.GIT/CONFIG` on a case-insensitive file system); `pager.<cmd>`,
    `core.askPass` and `merge.<driver>.driver`, in both agents: a pager runs only when git writes to a terminal,
    which the agents' git never does, `core.askPass` only when git prompts for a credential, and a merge driver only
    for a path a `.gitattributes` line names, a tracked file the diff shows; other keys not named here;
    `GIT_CONFIG_COUNT`/`GIT_CONFIG_KEY_n` for one command (they change nothing shared); a key or a
    path held in a variable or reached through a `cd`; a quote or a backslash inside the `config` word
    (`co"nfig"`, `co\nfig`); in Claude, a verb or option word split by quotes that its rules do not spell
    (`git remote 'add' upstream https://example.com/r.git`, `git remote se''t-url origin ...`, the empty-pair rules
    reading only `git ... config` lines, `git config ed"it"`, `git config --e"dit"`,
    `git config ren'ame'-section x diff`) and a whole quoted option word (`git config "-ze"`,
    `git config '-e'`, `git config "-ef"`), which Claude Code's matcher reads literally where pi reads the quotes
    away and refuses them (a quoted long `--edit`, `git config "--edit"` or `git config '--edit'`, is still
    refused in Claude, by the `--ed`, `edit"` and `edit'` rules), and a short-option cluster with three or more `l` or `z` letters before its `e`
    (`git config -zzle`) or a quote inside the cluster (`git config -z'e'`), which pi refuses with any number of
    them (round 5 refuses `-e`, `-ze`, `-le`, `-zze`, `-zle`, `-lze` and `-lle` at the start of a word after
    `config` and a blank, whatever follows: `-ef .git/config`, `-ef.git/config`, `-ez`, `-et bool`, `-zef`); and a hard
    link to the file written with the file tools (pi compares no inode for these files either). The boundary
    stays agents-host: a per-role clone or a root-owned configuration.
  - The principle, since round 4 the last round that chases a spelling: these refusals are a second layer that
    matches a command's text, not what the shell makes of it. A determined shell spelling stays out of reach of
    both agents: a backslash in Claude, a key or a verb held in a variable, `eval`, a here-string, more than eight
    options in pi (`patterns[77]`'s and the shared prefix's `{0,8}` bound, ADR 0044), a `-c` given per command
    (`git -c core.hooksPath=... <cmd>`, which changes nothing shared but runs for that command). A gap of that kind
    found later is recorded here, not chased with another rule. The gate is the maintainer's review and merge of
    every pull request, and the agents-host notes, where a per-role clone or a root-owned configuration closes the
    shared file itself.

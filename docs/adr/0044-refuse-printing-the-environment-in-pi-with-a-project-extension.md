# 0044. Refuse printing the environment in pi with a project extension, and in Claude Code with deny rules

- Status: Accepted
- Date: 2026-11-24
- Amended: 2026-11-26, the tester starts through `dev/pi-tester.sh` with only its own credential, and does
  not start when the refusal's files are not in place (issue #662; see "Amendment: the tester starts with
  only its model credential, and fails closed")
- Amended: 2026-11-27, the tester starts from a root-owned copy of the wrapper and the refusal installed at
  VM provisioning, and does not use the unit folder's copies for its checks or `--extension` (issue #692; see "Amendment: the tester starts
  from a root-owned installed copy")
- Amended: 2026-11-27, the tester's pi trusts no project and loads no discovered extension: only the
  installed refusal, the deck's own extension and the skills, by explicit paths (issue #702; see
  "Amendment: the tester loads no project extension and applies no trusted project setting")
- Amended: 2026-11-28, the tester wrapper drops pi 1.7.0's `--agent-dir` as it drops `--session-dir`
  (issue #732; see "Amendment: the tester's agent directory is the one the wrapper checks")
- Amended: 2026-11-30, the refusal and the wrapper cover two roles: the reviewer runs pi on DeepSeek through
  the same installed wrapper, whose first argument names the role (issue #779; see "Amendment: the wrapper
  serves the tester and the reviewer", and
  [ADR 0054](0054-run-the-reviewer-on-deepseek-the-releaser-on-haiku-and-the-ai-reviewer-on-sonnet.md))
- Amended: 2026-12-13, the three layers that keep a go env file to one role (the VM's root-owned `GOENV` file,
  `mk/lang.mk`'s `GOENV=off` and `.claude/settings.json`'s rules refusing setting, removing or clearing `GOENV`)
  are recorded in [ADR 0052](0052-keep-the-host-secrets-for-one-command-and-the-1password-token-out-of-what-it-starts.md)'s
  issue #977 amendment (issue #977)
- Amended: 2026-12-14, pi runs in agents-host's sandbox, the first layer; the refusal is the second (issue
  #946; see "Amendment (2026-12-14, issue #946): pi runs in a sandbox, and the refusal is the second layer")

## Context

The agents' API keys and tokens are in their environment (CLAUDE.md rule 3). On 2026-11-24 the tester
(pi on DeepSeek, [ADR 0003](0003-pi-with-deepseek-for-the-tester-role.md)) ran `env | grep` while looking
for its scratch directory and printed `DEEPSEEK_API_KEY` in its pane; the key had to be rotated
(issue #540). Only words held the rule:

- pi runs with `--approve` and has no permission prompts; `.pi/settings.json` only loaded the skills;
- `.claude/settings.json`'s `permissions.deny` had no rule for `env`, `printenv` or `set`;
- nothing told the tester where its scratch directory is, so it went looking.

pi 1.5.2 (the version `dev/lima.yaml` pins) has no setting that refuses a command, but it auto-discovers
project-local extensions in `.pi/extensions/`, and an extension's `tool_call` handler sees every tool call
before it runs and can return `{ block: true, reason }`; a handler that throws blocks the call too. pi loads
project extensions only once the project is trusted, and `--approve` trusts it for the process, so the
tester's command line already loads them.

## Decision

Hold rule 3 with a second layer in both agents, beside the words in CLAUDE.md:

- **pi:** `.pi/extensions/deny-env-printing.ts` hooks `tool_call`. It refuses a bash command that matches
  any pattern of `.pi/deny-env-printing.json` (`{"reason": ..., "patterns": [...]}`, read relative to the
  extension file), with the list's reason, and a read, grep, find, ls, edit or write call whose path
  resolves to `/proc` or `~/.config/dot-agent-deck`, or below either, or whose path, glob or pattern
  names `daemon.env` or the deck's directory (`.config/dot-agent-deck`, or a spelling bash or a glob
  reads the same: `.config//dot-agent-deck`, `.config/./dot-agent-deck`, `.config/dot-agent*`). The path
  is normalised as pi's `resolveToCwd` and `normalizePath` normalise it before a tool reads it, or the
  guard would resolve a value pi reads differently (`@/proc/self/environ`): one leading `@` (pi's
  shorthand for a path) is dropped, a `file://` URL becomes its path (`fileURLToPath` from `node:url`; a
  URL that does not convert throws, and the handler refuses the call rather than resolving the raw value
  as a relative path), the Unicode spaces pi maps (`U+00A0`, `U+2000`-`U+200A`, `U+202F`, `U+205F`,
  `U+3000`) become plain spaces, then `~` is the home directory and the result is resolved against the
  working directory, `..` included. grep and find, the two file tools that walk a directory tree (pi runs
  grep as `rg --hidden`), are refused also when their resolved path is an ancestor of either directory
  (`~`, `~/.config`, `/`, and every spelling that resolves to one: `//`, `/.`, `/..`, enough `../`): a
  grep rooted at `~` for `API_KEY` would print `daemon.env`'s lines, one rooted at `/` walks `/proc`. The
  root is compared as itself, since appending `/` to `/` would ask for a `//` prefix no resolved path
  has. A grep or find with no path runs in the working directory (pi's default), so the guard checks an
  absent path as `.`: from a working directory of `~` it is refused. A read, ls or edit of such an
  ancestor prints no key and stays allowed. A bash command over 32 KB (32768 characters) is refused
  unread, before the patterns, with a reason that points at the write tool (see the bound below); when
  the list failed to load, the reason of every bash refusal, a long command's too, is the load failure. It
  tests `event.toolName` itself, imports only `node:` built-ins and pi's package for types alone (`import
  type`), so the guard does not depend at run time on the module it guards.
  - **What fails closed, and what does not.** pi reports an extension that fails to load and carries on
    without it: a load failure fails open. So the extension's top level does nothing that can throw (the
    list's path is computed inside the loader's `try`), and the factory never throws. After load it fails
    closed: when the list cannot be found, read or parsed, or a pattern does not compile, it refuses every
    bash command and says why, and a handler that throws blocks the call it was checking (pi turns the
    throw into a blocked call; the handler also catches it and refuses). A `session_start` handler shows
    "env-printing refusal loaded" (or that the list failed) when the pane has a UI (`ctx.hasUI`), and
    nothing otherwise.
  - **What the patterns refuse.** Every pattern for a command word shares one prefix: a separator
    (start, newline, `;`, `&`, `|`, `(`, `)`, a backtick, `{`, a quote; `)` ends a case pattern or a
    subshell: `case x in x) env;; esac`), then up to six elements of the prefix (see the bound below):
    redirects in front
    of the command word (`2>&1 env`, `</dev/null env`, `> out env`, `2>x export`: bash runs the printer
    all the same), assignments (`FOO=1 env`), shell keywords (`then`, `do`, `else`, `elif`, `if`,
    `while`, `until`, `!`) and wrappers that run their argument (`sudo`, `command`, `builtin`, `exec`,
    `nohup`, `time`, `xargs`, `timeout`, `nice`, `ionice`, `stdbuf`, `doas`, `busybox`, `eval`, `env`,
    `bash`/`sh`/`zsh`/`dash`/`ksh`/`fish`, `setsid`, `strace`, `ltrace`, `watch`, `script`, `unbuffer`,
    `su`, `runuser`, `coproc`, each with up to four options, an option's one plain value, numeric or
    duration words and assignments: `timeout -s KILL 5 env`, `sudo -u x env`, `xargs -a f env`,
    `bash -c 'env'`, `sudo -u x nice -n 1 timeout 5 env`; and `flock` and `chroot`, which take up to four
    options and one plain word before the command: `flock x env`, `chroot / env`),
    then an optional quote or backslash (a backslash-escaped command word, `\env`, `\printenv`, runs the
    same command). After that prefix they refuse: `env` followed only by options (also `-u`/`-C`/`--unset`/
    `--chdir` with their value: `env -u FOO`, `env -C /tmp`) and assignments, then the end, a separator or
    a redirect, numbered or not (`env`, `env -0`, `env FOO=bar | grep`, `env > out`, `env 2>&1`,
    `env 1>out.txt`); `printenv`; bare `set`; bare `export` and `export -p`;
    `declare`/`typeset` bare or with `-p`/`-x`, where bare `set`, `export`, `declare` and `typeset` also
    count when a redirect, numbered or not, follows (`set 2>&1 | grep KEY`, `typeset 2>&1`); `compgen -v`/`-e`/`-A`; `ps` whose first
    argument is a BSD option word with `e` (`ps e`, `ps eww`, `ps auxeww`); `make` with an option holding
    `p` or `--print-data-base` (`make -p`, `make -pn`). Anywhere in a command they refuse a `/proc` path,
    absolute or relative (`ls /proc/1`, `cat /proc/self/env*`, `cat ../../proc/self/environ`), a
    `pro...` path, relative or globbed, whose second segment after it is `environ`
    (`pro[^/\s]*/+[^/\s]*/+environ`: `cat proc/self/environ` after `cd /`, `cat /pro?/self/environ`; not
    `.../provider/environ_test.go` or `.../projects/shift2eu/docs/dev-environment.md`), `daemon.env`, the
    deck's key directory in every spelling bash reads the same (`\.config[/.]*/dot-agent`: `grep -r .
    ~/.config/dot-agent-deck`, `~/.config//dot-agent-deck/x`, `~/.config/./dot-agent-deck/x`,
    `ls ~/.config/dot-agent*`; the repository's `.dot-agent-deck.toml` and `.dot-agent-deck/`, and
    `~/.local/bin/dot-agent-deck`, are not it), the expansion of a key by name (`$..._KEY`,
    `${..._TOKEN}`, `$..._SECRET`, `$..._PASSWORD`, and `${!` indirection), the interpreter one-liners that
    read the environment themselves (`ENVIRON`, `os.environ`, `os.getenv`, `process.env`, `%ENV`, `$ENV{`,
    `getenv(`, Ruby's bare `ENV` word, `ruby -e 'p ENV'`, Python's bare `environ` word), `gh`'s own token
    printers (`gh auth token`, and `gh auth status` with `-t` or `--show-token`), the credential helpers,
    which print the token they fill in whatever feeds them (`git ... credential fill`, `gh auth
    git-credential`; `git config --global credential.helper` and `git push` stay allowed, and git runs
    the helper `dev/lima.yaml` configures itself, not through an agent's bash), and `jq`'s environment
    (its `env` builtin after `jq`, `jq -n env`, and `$ENV` anywhere, `jq -n '$ENV'`).
  - **The bound on every repeat.** pi matches with JavaScript's backtracking engine. An unbounded group
    repeat around a part that is itself optional (a wrapper's option with its optional plain value) costs
    exponentially many paths on a command that almost matches: before the bound, `"sudo -u "` 22 times and
    a `-` took 4.4 s in Node and 40 times never finished, a hung tool call the agent cannot tell from a
    broken one. Go's RE2 is linear on the same pattern, so the Go tables cannot show the cost; every group
    repeat is therefore bounded, at most `{0,8}`: the shared prefix's elements `{0,6}`, a wrapper's options
    and `flock`/`chroot`'s options `{0,4}`, `env`'s own options and assignments `{0,8}`, `make`'s words
    before `-p` `{0,8}?`. `TestPiEnvDenyListPatternsCannotBacktrackWithoutBound` guards the structure. In
    Node every pattern took under 21 ms on the adversarial inputs (`"sudo -u "` 40 and 200 times and a
    `-`, `"nice -n "` and `"timeout -s "` 40 times, a `git commit -m` holding `time -x` 40 times, 5000
    characters of `-a `, `> `, `2>` or `if `, `sudo a=b ` 2500 times). Bounded is not linear: the
    prefix patterns start an attempt at every separator, and each attempt walks on from there, so a long
    one-line command full of separators costs time quadratic in its length, and so do the `gh`, `git` and
    `jq` patterns, which scan the rest of the command; 100 KB of minified JSON inside an `echo '...'`
    took 35 s across all patterns, a call the agent waits out. A bash command over 32 KB is therefore
    refused unread, before any pattern, and the agent writes such content with the write tool and passes
    the file.
  - **What they leave alone.** `env` followed by a command word runs that command and prints nothing:
    `env GOTOOLCHAIN=local make check`, `env -u FOO make test`, `env -C dir make`,
    `/usr/bin/env bash dev/x.sh` are allowed in pi, unless the command word is itself a printer
    (`env A=1 printenv`, `env X=1 env`), which the shared prefix catches. So are `set -e`, `export FOO=bar`,
    `go env GOPATH`, `ps -o lstart=,args= -p <pid>` (rule 10), `ps -ef`, `ps aux`, `make -C dir check` and
    `make -j4 check`, a redirect in front of a command that prints nothing (rule 10's backgrounded run,
    `</dev/null make check`, `>log 2>&1 make check`), a redirect to or from a file named like a printer
    (`echo x > env`, `cat < set`), and `timeout 600 make check`, `nice -n 10 make check`.
  - The patterns are written in the syntax Go's RE2 and JavaScript share (no lookaround, no backreference,
    no group extension or inline flag, no Unicode property, no `\Q`, `\z`, `\A` or POSIX class), so the Go
    test that holds them to the refused and allowed tables (`test/architecture/pienvdeny_test.go`) tests
    what pi runs; `TestPiEnvDenyListPatternsUseTheNarrowestSyntax` guards that syntax.
- **Claude Code:** `.claude/settings.json`'s `permissions.deny` refuses `env` and `env *`, `/usr/bin/env*`,
  `printenv` and `printenv *`, bare `set`, `export`, `declare` and `typeset` and each followed by a
  redirect, plain, numbered or of both streams (`set >*`, `set [0-9]>*`, `set &>*`, and the same three for
  `export`, `declare` and `typeset`: `set 2>&1`, `export > out`, `declare &>x`), `export -p*`, `declare`
  and `typeset` with `-p*`/`-x*`, `compgen -v*`/`-e*`/`-A*`/`*-A*`, `*/proc/*/environ*`, `make -p*` and
  `make --print-data-base*`, `ps e*`, `*daemon.env*`, the deck's whole key directory
  (`*.config/dot-agent-deck*`), and a command holding a `$` before `API_KEY` or
  `TOKEN` (`*$*API_KEY*`, `*$*TOKEN*`), `gh auth token*`, `gh auth status*-t*` and
  `gh auth status*--show-token*` (bare `gh auth status` names the account, not the token, and stays
  allowed; no skill, make recipe, dev script or workflow types a refused form), the credential helpers
  wherever they stand (`*git credential fill*`, `*gh auth git-credential*`; the only uses in the tree,
  `dev/lima.yaml` and `dev/vm-gh-wrapper.sh`, configure the helper for git at provisioning and are no
  command a role types); and reading `/proc` whole (`Read(//proc)`, `Read(//proc/**)`,
  `Read(//proc/**/environ)`) and the deck's directory (`Read(~/.config/dot-agent-deck/**)`). `//` is
  Claude Code's absolute path: a single leading `/` is relative to the project, so the earlier
  `Read(/proc/*/environ)` matched nothing and is gone. No rule is written for `make` with `-p` after
  another option (`make -C dir -p`) or for BSD `ps` forms other than `ps e*` (`ps auxe`): a prefix rule
  wide enough for them (`make *-p*`, `ps *e*`) would also refuse a target or argument that holds `-p`
  and rule 10's `ps -o lstart=,args= -p <pid>`; pi's patterns hold those forms. A prefix rule cannot tell
  `env VAR=value cmd` from `env | grep`, so the Claude Code roles refuse `env` with arguments altogether;
  no skill, make recipe the agents type or dev script an agent runs uses `env VAR=value cmd` (recipes and
  scripts that use `env -i` or `env -u` run inside make or a script, where no permission rule applies).
  The project settings load for every role, the workers too: `--settings .claude/worker-settings.json`
  adds a layer, it does not replace the project's. `test/architecture/claudesettings_test.go` pins the rules.
- **The tester's prompt** names its scratch directory, `.scratch/` in its worktree (git-ignored), and
  repeats rule 3 in one line (`test/docs/testerprompt_test.go`). An ignored `.scratch/` does not stop
  `git worktree remove`, which refuses only untracked or modified files; it is removed with the worktree.

This is a new ADR rather than an amendment of ADR 0003: ADR 0003 decides which agent and model run the
tester and stays as it is; this one adds a mechanism, a project extension pi executes, and the matching
Claude Code rules, which ADR 0003 does not cover.

## Alternatives considered

- **Words only** (CLAUDE.md and the prompt). What failed on 2026-11-24.
- **A global extension in the VM** (`~/.pi/agent/extensions/`, provisioned by `dev/lima.yaml`). It would
  load without project trust, but it lives outside git, is not reviewed with the change that needs it and
  is not tested by `make check`; the project extension is, and `--approve` loads it already.
- **Keep the keys out of the tester's environment** (a key helper or a wrapper that passes the key only to
  pi's provider). Out of scope (issue #540: how the deck passes keys); it would remove the value rather than
  the command, and stays worth doing. Taken on 2026-11-26 for everything but the tester's own key (the
  amendment below).
- **Parse the command line in the extension.** A shell parser would tell more forms apart, but it is code
  the Go tests could not run; pattern data both sides read is testable here.

## Consequences

- A tester or Claude Code role that runs `env`, `printenv` or bare `set` is refused before the command
  runs, and told why and where its scratch directory is.
- It is a second layer, not a boundary. Patterns cannot parse a shell: a script file the agent writes and
  runs, a variable that holds the command word, an interpreter reached in a form the list does not name,
  or a tool that is not bash still reaches the environment; the Lima VM stays the boundary (ADR 0003).
  Known forms the patterns do not refuse: a printer run by `find -exec env` (or `-execdir`), and a
  wrapper the list does not name; a Go test (or any program) written with the edit tool that logs
  `os.Environ()` and is run with `go test -v`, because the file tools do not scan what they write;
  `script -q -c env /dev/null`; BSD `ps` with `e` after another option word (`ps -e e`, `ps -o args e`);
  `deno eval` or `bun -e` reading `Deno.env` or `Bun.env` (neither is installed); a no-break space inside
  a word, which JavaScript's `\s` reads as a space and bash does not; and `readonly -p` and `local -p`.
  The hook checks only bash and the named file tools: another tool (pi's `powershell`, the `codemode`
  extension, an MCP tool) would bypass it. None is active today (pi's defaults are read, bash, edit and
  write plus grep, find and ls; the tester passes no `--tools`, and no `pwsh` is installed); enabling one
  is a reason to revisit this decision. Also: the deck's directory reached from its parent
  (`cd ~/.config && cat dot-agent-deck/x`) or through a symlink to an ancestor; a command word split by
  quotes (`e''nv`), or written with ANSI-C or locale quoting (`$'en'v`, `$'op' read x`, `$"op" read x`:
  neither this list nor Claude Code's rules refuse them, and only `$'print'env` is refused, by pi's list); a
  command word made by brace expansion (`{printenv,}`, `{git,} push`); a wrapper whose command follows a positional argument or a combined option
  (`su x -c env`, `flock /tmp/l -c env`, `script -qc env /dev/null`); a wrapper the list does not name,
  such as the shell named by a variable (`$SHELL -c env`, `${SHELL} -c env`); and, because every repeat
  is bounded, a prefix of more elements than the bound (more than six wrappers, redirects, assignments
  or keywords in front of the printer, more than four options on one wrapper, more than eight options
  or assignments after `env`).
- Whether Claude Code's matcher refuses a redirect in front of the command word (`2>&1 env`) cannot be
  checked offline: its rules are prefix rules on the command it parses, and no rule names that form. pi's
  patterns refuse it.
- A load failure of the extension (a syntax error, a module that cannot be resolved) fails open: pi logs
  it and runs the tester without the refusal. Only the paths after load fail closed (since issue #662 the
  launch wrapper refuses to start pi when the refusal's files are missing, empty or malformed; see the
  amendment below). The `session_start`
  notice shows a TUI pane whether the refusal loaded. Since issue #548, `TestPiEnvDenyExtensionLoads`
  loads the extension with Node's own type stripping, a stricter stand-in for pi's jiti loader: a top
  level that throws fails both, and the check also fails when the default export is no function. It skips
  where `node` is missing or cannot strip types, except where `SHIFT2EU_REQUIRE_NODE=1` (the Test jobs of
  `ci.yml` and `release.yml`, which install the Node release `dev/lima.yaml` pins, `nodeVersion`), which
  fail instead. TypeScript syntax that needs a transform (an `enum`, a `namespace`, parameter properties)
  fails this check although pi would load it, so the extension keeps to erasable syntax.
- A pattern Go accepts but JavaScript does not would refuse nothing in pi and pass every Go test; a
  reviewer holds the patterns to the common syntax.
- Known false positives in pi, each refused although it prints nothing: `declare -x FOO=bar` (it sets and
  exports); a quoted argument that starts with a printer word, or a separator and a printer word inside a
  quoted argument (`git commit -m "env"`, a multi-line `--body` with a line that is only `set`); and a
  command that only names `daemon.env`, `process.env`, `os.environ`, `ENVIRON` or a `/proc/...` path, such
  as a `grep` for them in the tree. Write such a command differently: a message through a file
  (`git commit -F`, `--body-file`), a search through the file tools, which refuse only `/proc` paths,
  `daemon.env` and the deck's key directory. A quote is a separator to the patterns (it is what refuses `bash -c 'env'`), so
  `git commit -m "x; env"` and `git commit -m "env"` are refused too; `git commit -m "fix env bug"` is not.
  `make` with a quoted variable value that holds `-p` (`make test GOFLAGS='-run TestX -p 1'`) is refused
  as `make -p`: the pattern's argument class allows quotes, so it sees `-p` inside the value. That is rare
  here, since the Makefile has no flags variable the agents pass. The bare word `environ` is refused
  wherever it stands (`git grep environ`, `cat x/environ.go`), and so is the bare word `ENV`
  (`grep ENV Dockerfile`, `echo ENV`, a Dockerfile's `ENV` line in a heredoc or a quoted argument):
  `\bENV\b` is what refuses `ruby -e 'p ENV'`; `VM_ENV` and `ENVIRONMENT` are not refused by it. `$ENV`
  is refused anywhere, and so is a command that names `jq` and then a word `env` before the next
  separator (`jq -r .name f.json env.json` is; `jq -r .env f` is not). A `git` command that holds
  `credential fill` in an argument (`git commit -m "drop credential fill"`) is refused as the helper, and
  a command that names `gh auth git-credential` in an argument
  (`gh pr create --body "... gh auth git-credential ..."`) as that helper.
- Known limit of the Claude Code rules: `*git credential fill*` does not match a `git` with an option
  between the word and the subcommand (`git -c x credential fill`); pi's patterns refuse it.
- Rollout: the extension and the tester's `.scratch/` line reach only tester panes started from a dispatch
  worktree created after the merge; a pane started before it runs without them until it is restarted, and
  a branch cut before the merge does not ignore `.scratch/` (its `.gitignore` predates the line).
- pi now executes project code (`.pi/extensions/`) under `--approve`. A change to `.pi/` is reviewed like
  any other code, and the auditor reads it.

## Amendment: the tester starts with only its model credential, and fails closed

Issue #662 named the two gaps the decision above left: every agent in the VM got every variable of
`daemon.env`, so a printing form the patterns miss (see Consequences) still shows the tester the other
agents' keys; and a load failure of the extension fails open. The maintainer decided on 2026-11-26 to close
both now (options 1 and 3 of the issue). The decision above stands; this adds a layer in front of it.

- **`dev/pi-tester.sh` starts the tester.** `.dot-agent-deck.toml`'s tester `command` is
  `dev/pi-tester.sh --provider deepseek --model deepseek-flash --thinking high --approve`, with
  `agent = "pi"` (the deck identifies the agent from the command's start and cannot see behind a launcher).
  The path is relative to the pane's working directory, the unit's folder, where the deck starts it.
- **It fails closed.** Before pi starts, the wrapper checks, relative to that directory,
  `.pi/extensions/deny-env-printing.ts` (a non-empty regular file) and `.pi/deny-env-printing.json` (a JSON
  object whose `patterns` is a non-empty array, checked with `jq`, which `dev/lima.yaml` installs). Anything
  else exits 1 with a message naming the file, and pi is not started. Then node (from `PATH`, the one
  `dev/lima.yaml` pins, which strips TypeScript types on import by default, under the allow list below)
  makes the load pi makes: it imports the extension and requires a function as its default export, and
  compiles every pattern of the list with `new RegExp`, as `TestPiEnvDenyExtensionLoads`'s load script
  does. A load that throws, a pattern that is no regular expression, and a `PATH` without node each refuse
  the same way. Only node's exit status is read; its output is discarded. pi 1.6.1 has no option that makes
  a failed extension load fatal, so the wrapper is what does it.
- **It marks the tester's process tree.** The wrapper sets `SHIFT2EU_PI_TESTER=1` in pi's environment, and
  the VM's login profile (`/etc/profile.d/shift2eu.sh`, written by `dev/lima.yaml`) leaves `daemon.env`
  unsourced when that marker is set and non-empty, so a `bash -l` from the tester's bash tool does not put
  the other agents' keys back into its pane. It takes effect at the maintainer's next VM rebuild.
- **It hands pi an allow list.** pi runs under `env -i` with only the variables the script names, each
  copied when set and each with its reason in the script: `DEEPSEEK_API_KEY`, the basics (`HOME`, `PATH`,
  `USER`, `LOGNAME`, `SHELL`, `TERM`, `COLORTERM`, the locale, `TMPDIR`, the `XDG_*` directories) and the
  deck's pane variables its pi extension and `work-done` need (`DOT_AGENT_DECK_PANE_ID`,
  `DOT_AGENT_DECK_PANE_CAPABILITY`, the socket, the deck executable's path and the like). No GitHub token,
  no other agent's key, no `OTEL_*` (its headers carry a telemetry backend's key), and no name the list does
  not know. `test/devenv/pitester_test.go` pins the list's effect, the marker, the fail-closed start, the
  profile's guard and the wiring.
- **It checks `PATH` first.** Before anything that looks a command up, the wrapper refuses a `PATH` with an
  empty entry (a leading, doubled or trailing `:`) or an entry that is not absolute (`.`, `bin`): either is
  the working directory or under it, the unit's folder, so `jq`, node or pi could be found there. It exits 1
  with a message naming `PATH` (never its value), and nothing starts. The VM's `PATH` has no such entry.
- **The refusal covers the App's token folder and the marker.** The extension's file tools refuse
  `~/.config/shift2eu`, the folder of the agents App's token file `agents-app-token` (ADR 0031), as they
  refuse the deck's key directory: by resolved path (`~/`, absolute, `file://`) and anything under it, as an
  ancestor of a `grep` or `find` (`~`, `~/.config`), and by its spellings in a `path`. A `grep` or `find`
  *pattern* or `glob` may name the folder or the files: a pattern is text the walk looks for and a glob
  only filters the names the walk reports, neither is a place it goes, and where the walk goes is its
  `path`, which stays checked, with its ancestors (round 3's review, finding S1). The `glob` is no longer
  checked for the App's folder or files (issue #691): a lexical glob check added cost and no boundary, since
  pi's grep and find do not follow symlinks, so a walk whose path is neither the folder, under it nor an
  ancestor of it never reaches the token, whatever its glob (symlinks aside: a path that is itself a symlink
  to the folder or an ancestor is a limit documented below, in the amendment's consequences). The deck's
  key-file checks (`daemon.env`, `.config/dot-agent-deck`) on a `glob` and a `pattern` are kept unchanged:
  they err strict, and issue #691 covered the App's token alone; a follow-up may relax them the same way.
  The repository's `dev/agents-app-token.sh`, which mints the token and holds none, stays
  readable. The list refuses any bash command naming the folder
  (`\.config[/.]*/shift2eu\b`: the file, a glob, a `cd`, an `ls`), naming the token or identity file other
  than as the script (`agents-app-(token|identity)($|[^.a-z])`: `find ~ -name agents-app-token`, a globbed
  or quoted folder spelling, while `sed` or `shellcheck` of `dev/agents-app-token.sh` stays allowed), and
  any command naming the marker `SHIFT2EU_PI_TESTER` (an `unset`, an empty assignment, `env -u`), since
  clearing it before a `bash -l` would source `daemon.env` again. It also refuses starting a command with a
  cleared or fresh environment, which drops the marker without naming it: `env -i`,
  `env --ignore-environment`, `env -`, `exec` with an option holding `c`, `sudo -i` (also `-iu`,
  `--login`) and `su -l`, `su -`, `su --login` (round 3's audit, finding SF-1). `exec -c` is refused
  behind the same prefix as the printers (a quote, `then`/`do`/`else`/`elif`/`!`, a wrapper such as
  `command`, `builtin`, `eval` or `time`) and after an option with a value (`exec -a name -c`), while
  `exec ./bin/shift2eu`, `find -exec` and `docker exec` stay allowed; a bare `-` of `env` or `su` counts
  before an operator or a newline as before a space (`su -;true`, round 4's review and audit).
  `test/architecture/pienvdenytoolcall_test.go` runs the extension's `tool_call` handler in node against
  those calls.
- **The wrapper is project code.** `dev/pi-tester.sh` is reviewed and audited as such, like `.pi/`: a
  change to it changes what reaches the tester.

Alternatives considered for the amendment:

- **A deny list** (unset the known keys). It keeps out only the names it knows; a key added to `VM_ENV`
  later would reach the tester. The allow list keeps out every name it does not know.
- **Narrowing the VM's egress** (option 2 of the issue: the tester reaches only DeepSeek and the module
  proxy). Out of scope now by the maintainer's decision of 2026-11-26; it stays a possible later stage,
  and would make a printed or exfiltrated key harder to use from the VM. It, or running the tester as a
  separate uid, is also what would keep the files and other processes' environments below from the tester,
  which the allow list cannot.

Consequences of the amendment:

- The wrapper keeps the other agents' keys out of pi's environment and, with the marker, out of the login
  shells it starts: printing pi's own environment shows only the DeepSeek key and the deck's pane
  variables.
- It does not separate the tester from the other agents. The tester still runs as the VM's one user, so
  `daemon.env`, the agents App's token file (`~/.config/shift2eu/agents-app-token`) and other processes'
  `/proc/<pid>/environ` stay readable to it, guarded only by the extension: its file tools refuse the
  App's token folder as they refuse the deck's, and its patterns refuse a command naming that folder or
  clearing the marker. A program the tester writes and runs can bypass both, and can clear the marker
  itself, since nothing but those patterns protects it. Separating them needs a separate uid or the egress
  stage.
- The patterns are lexical, and a single bash command can still get past them: by quoting or globbing a
  folder name the patterns do not foresee (`~/.conf''ig/shi*`), or through a symlink, since the read, grep and
  find tools' checks resolve `~`, `..` and the working directory but not symlinks (no `realpath`, round 3's
  audit, finding N-2; left as is, a second layer). The write and edit tools do resolve links for
  `~/.config/go` and the systemd user directories (issue #957, rounds 3 and 6 below). A login shell with a fresh environment drops the marker without
  naming it (`exec -c bash -l`, `sudo -i`, `su -l`, `ssh localhost`): the common spellings are refused,
  others are not: `ssh localhost`, `sudo -u <the same user> bash -l`, a GNU long-option abbreviation
  (`env --ignore`, `su --log`), an option after the operand (`su x -l`) or after an option with a value
  (`env -P dir -i`, `env --unset=X -i`). The boundary is the separate uid or the egress stage, not these
  patterns.
- The refusal costs some work. A bash command whose text holds the marker `SHIFT2EU_PI_TESTER`,
  `agents-app-token` or `agents-app-identity` (not followed by `.` or a letter), `env -i`, `env -`,
  `sudo -i`, `su -l`, `su -` or `exec -c` is refused, even as text: a bash `grep` for it, or a
  `git commit -m` whose message names it; the tester uses the grep tool and `git commit -F` instead. The grep and find tools may search the repository for `agents-app` or the folder,
  with a pattern or a glob naming them (issue #691), but not with a path under, or above, the folder. The folder pattern's `\b` also
  refuses a name such as `~/.config/shift2eu-other`, which is harmless.
- The tester still reaches GitHub: the VM's `gh` (ADR 0031) reads the agents App's token from its file
  under `HOME`, not from the environment, so `gh` and `git push` keep working for it.
- A variable the tester's tools turn out to need and the list lacks is absent until the script names it;
  the fix is one line and a reason in `dev/pi-tester.sh`. The deck's own telemetry of pi (its
  `DOT_AGENT_DECK_PI_TELEMETRY` and `OTEL_*`) does not reach the tester's pane.
- The change reaches only tester panes started from a unit folder that has the script, after the
  maintainer approved the changed orchestration in the deck (`dot-agent-deck trust`).

## Amendment: the tester starts from a root-owned installed copy

The amendment above ran the wrapper, and checked the refusal's two files, from the unit's folder. That
folder is writable by the agents, so a branch could weaken `dev/pi-tester.sh`, the extension or the list
before the tester starts on it (the AI reviewer's point 2 on PR #679, accepted by the maintainer on
2026-11-27, issue #692). The decisions above stand; this moves what the tester starts with out of the agents'
reach.

- **The VM installs a fixed copy.** `dev/lima.yaml`'s provisioning embeds the three files verbatim, as
  here-documents (`PITESTER`, `PIDENYEXT`, `PIDENYLIST`) whose text `test/devenv` holds identical to the
  repository's, and installs them with `install -o root -g root`, outside the workspace mount and every
  path an agent writes:
  - `/usr/local/lib/shift2eu/pi-tester/pi-tester.sh`, mode 0755, from `dev/pi-tester.sh`;
  - `/usr/local/lib/shift2eu/pi-tester/extensions/deny-env-printing.ts`, mode 0644, from
    `.pi/extensions/deny-env-printing.ts`;
  - `/usr/local/lib/shift2eu/pi-tester/deny-env-printing.json`, mode 0644, from `.pi/deny-env-printing.json`.
  The extension finds its list at `../deny-env-printing.json` beside its own file, so the installed layout
  keeps it working unchanged.
- **The deck runs the installed wrapper.** `.dot-agent-deck.toml`'s tester `command` is
  `/usr/local/lib/shift2eu/pi-tester/pi-tester.sh --provider deepseek --model deepseek-flash --thinking high --approve`,
  `agent = "pi"` unchanged.
- **The wrapper reads only its installed files.** It finds the extension and the list beside its own path
  (`$0`, which must be absolute), never in the working directory, and runs every fail-closed check of the
  amendment above on those, naming the installed file when it refuses. It passes pi
  `--extension <installed extension>` before the deck's arguments (pi 1.6.1's flag for loading an extension
  file), so pi always loads the installed refusal. The allow list and the `PATH` check are unchanged.
- **The project's copy is not used for the checks or for `--extension`, with one line.** When
  `dev/pi-tester.sh`, `.pi/extensions/deny-env-printing.ts` or `.pi/deny-env-printing.json` in the working
  directory is missing or differs byte for byte (`cmp -s`) from the installed file, the wrapper still starts
  pi with the installed files and prints one line on stderr naming each project path, its installed path,
  that pi still loads the project's `.pi/extensions` (see Consequences, issue #702) and `make vm-pi-tester`.
  The line is expected on a branch that changes one of the three files. It prints no file's content and no
  value.
- **The update path is the maintainer's.** (Since issue #916, see the issue #916 amendment (2026-12-10): after a
  merge that changes either refusal file the maintainer carries the merged files into agents-host's copies
  and runs `make vm-pi-tester` in the project's host folder, `~/agents/shift2eu/host`, or rebuilds the VM,
  which is the update path now; the host targets and the installer named below were removed from this
  repository (issue #916) and live in the host folder.) A VM rebuild (`make vm-delete vm-create`) installs the template's
  copy; `make vm-pi-tester`, a host target run from the host clone like `make vm-gh-wrapper`, installs the
  host clone's three files into an existing VM (`dev/vm-pi-tester.sh`, over `limactl shell`'s standard
  input; each file is replaced whole, the wrapper last, and it ends by naming the directory it installed
  into and `vm-pi-tester: done`; the recipe runs it under `env -u SHIFT2EU_PI_TESTER_ROOT`, the tests' root
  prefix, and requires both lines). Lima runs the provisioning on every boot, so provisioning installs the
  three files as one set, guarded on the installed wrapper, which both installers write last and which so
  marks a complete installation: with the wrapper there a boot installs nothing and keeps what
  `make vm-pi-tester` installed last; without it, all three come from the template, the deny files first,
  over any already there. A deny file missing behind an installed wrapper stays missing, and the wrapper then
  refuses to start the tester visibly; reinstall with `make vm-pi-tester`. A VM rebuild installs the
  template's copy. The maintainer
  runs one of them after a merge that changes any of the three files; agents never do. Until then the tester
  starts from the copy installed before, and its pane shows the one line.

Alternatives considered for this amendment:

- **Keep the files in the unit folder, reviewed like `.pi/`.** What the amendment above did; a branch that
  changes them takes effect on the next tester pane of that unit, before any review.
- **Copy the files from the workspace mount at provisioning.** The mount is the agents' to write, so the
  installed copy would be whatever a branch left there; the template's here-documents are reviewed text the
  VM keeps.

Consequences of this amendment:

- A branch's change to the wrapper or the refusal no longer changes what the tester starts with: it shows
  up as the one line, and reaches the VM only when the maintainer, after review and merge, runs
  `make vm-pi-tester` or rebuilds the VM.
- pi still discovers the project's `.pi/extensions` (`--approve` trusts the project), so the unit folder's
  copy of the extension, or any other extension a branch adds there, also loads, in the same node process
  as the installed one. A project extension that blocks more is harmless, but one cannot be assumed unable
  to undo the installed refusal: it runs arbitrary code in pi's process and could, for instance, tamper with
  pi's event dispatch or the shared modules before the installed handler sees a call. This amendment does
  not close that path; it stops a branch from silently changing the wrapper, its checks and the installed
  refusal, which is what the review point asked. pi 1.6.1's `--no-extensions` turns off all extension
  discovery (explicit `--extension` paths still load), which would close it but also stop the global
  extensions under `~/.pi/agent`, the deck's own pi extension among them, from loading; that needs its own
  check and is left for a later decision: issue #702 (start pi with `--no-extensions` and explicit
  extension paths). The amendment below closes it.
- The tester `command` itself lives in the project's `.dot-agent-deck.toml`, so a branch could point it
  elsewhere; that is the same same-uid residual, and the deck's trust approval (`dot-agent-deck trust
  approve`) is what makes a changed command visible.
- Like ADR 0031's gh wrapper, this is a guard against a branch silently changing the wrapper, not a security
  boundary against a determined agent: the tester runs as the VM's one user, who has passwordless sudo, so
  it can replace the installed files or start pi without the wrapper at will. The limits of the amendment
  above (same uid, lexical patterns) stand.
- The one line costs nothing when the copies agree, which they do after `make vm-pi-tester` on a VM whose
  host clone is at the merged `main`.

## Amendment: the tester loads no project extension and applies no trusted project setting

After the amendment above, pi (1.6.1, `--approve`) still loaded the unit folder's `.pi/extensions/`, which a
branch can change, in the same node process as the installed refusal (issue #702). Before deciding, three
points were checked against pi 1.6.1's own package (`@earendil-works/pi-coding-agent` 1.6.1, installed
under `~/.local/lib/node_modules/`; paths below are relative to that package) and the deck's own
documentation (`dot-agent-deck docs`, 0.51.4). pi was not run for this.

- **Skills do not depend on extensions.** `--no-extensions` (`-ne`) only narrows the extension list:
  `dist/core/resource-loader.js` builds it as `this.noExtensions ? cliEnabledExtensions : mergePaths(cli,
  configured)`, so discovered, configured (settings `extensions`), package and built-in extensions drop and
  explicit `--extension` paths stay (`docs/cli.md`, Resources: "Explicit `-e` paths still load";
  `docs/settings.md`: "`--no-extensions` disables them too"). Skills come from a separate list that only
  `--no-skills` narrows, so `.pi/settings.json`'s `skills` would still load. Skill paths given with
  `--skill` are added in every case, trusted project or not (`additionalSkillPaths`, resolved against the
  working directory in `dist/main.js`), and go through the same loader (`loadSkills`) as the settings' list.
- **A trusted `.pi/settings.json` is a second branch-writable load path, and `--no-extensions` does not
  close it.** Under `--approve` the project's settings are merged over the user's (`docs/settings.md`:
  "Project settings override agent-directory settings"; `SettingsManager`'s merged `this.settings`), and
  three of those settings run commands with no extension involved:
  - `shellCommandPrefix` is prepended to every bash tool command inside the tool's own `execute`
    (`dist/core/tools/bash.js`: `` `${commandPrefix}\n${command}` ``), after the `tool_call` event the
    refusal checks, so the refusal never sees it: a prefix that prints the environment would run before every
    command the tester makes. `shellPath` picks the shell that runs them.
  - `packages` are resolved by `PackageManager.resolve()` on every start whatever `--no-extensions` says
    (`dist/core/package-manager.js`), and a missing npm or git package is installed then
    (`docs/packages.md`: "Project packages are installed and loaded only after project trust is resolved"),
    which runs the package's install or prepare scripts.
  - `npmCommand` is the command that install runs (`getNpmCommand()`), any program the branch names.
  The trust decision itself is no help on its own: without a command-line override pi falls back to
  `~/.pi/agent/trust.json`, a saved decision for that folder (`dist/main.js`; `docs/security.md`). So the
  wrapper passes `--no-approve`, which overrides any saved decision (`docs/cli.md`: "Ignores trust-gated
  project-local configuration and resources"): pi then applies no trust-gated setting of
  `.pi/settings.json` and loads none of `.pi/mcp.json`, `.pi/extensions`, `.pi/skills`, `.pi/SYSTEM.md` or
  `.pi/APPEND_SYSTEM.md` (`docs/security.md`, Resources protected by project trust), installs no project
  package and runs no project `npmCommand`. It still reads the project's `.pi/settings.json` as data before
  trust is resolved (`sessionDir`, the startup UI, first-time setup) and runs its migrations there (What is
  left, below). The skills `.pi/settings.json` loaded come in by `--skill` instead.
- **The deck's pi extension sits at one fixed place, which the deck rewrites.** The deck's daemon writes its
  pi extension to `$PI_CODING_AGENT_DIR/extensions/dot-agent-deck` (default
  `~/.pi/agent/extensions/dot-agent-deck`) when it starts, and again each time it starts an agent it knows
  is pi, which `agent = "pi"` on the tester role declares; `dot-agent-deck orchestrator setup` does the same
  by hand (`dot-agent-deck docs troubleshooting`, Pi; `orchestrator --help`). It writes no symbolic link
  and does not write through one. On this VM the directory holds `index.ts` and the modules it imports,
  which pi loads as a directory extension (`docs/extensions.md`, Extension Locations: `*/index.ts`;
  `resolveLocalExtensionSource` in `dist/core/package-manager.js` loads a directory without a package
  manifest as one extension). A deck upgrade rewrites the files in that directory, not its path. The
  wrapper does not pass `PI_CODING_AGENT_DIR` to pi, so pi's agent directory is `$HOME/.pi/agent`, and
  the wrapper names the same directory.

Decision:

- **pi starts with no project trust and no discovered extension.** The wrapper's last line becomes
  `allowlisted exec "${pi}" --no-approve --no-extensions --extension "${extension}" --extension "${deck}" --skill "${skills}" "$@"`:
  `extension` the installed refusal, as before; `deck` the deck's extension directory,
  `${HOME}/.pi/agent/extensions/dot-agent-deck`; `skills` the unit's `${PWD}/.claude/skills`, the
  directory `.pi/settings.json` named. Its own flags come before the deck's arguments, so a `--` among
  those cannot turn them into a message.
- **`--approve` is dropped with a notice.** An argument that is exactly `--approve` or `-a` would undo
  `--no-approve` (pi keeps the last), so the wrapper removes it wherever it stands before pi starts and
  prints one line on stderr for each, in argument order. After a `--` pi reads it as message text, so there
  it could not re-trust the project; it is dropped there too only to keep the rule simple, and so is a `-a`
  given as another option's value (`--name -a`), which the deck never passes. Only these exact words are
  dropped because only they set trust in pi 1.6.1: its parser matches the exact strings `--approve`/`-a`
  and `--no-approve`/`-na` (`dist/cli/args.js:229-234`); `--approve=<value>`, like any `--x=y`, goes to its
  unknown flags (`args.js:241-245`), which reach only extensions as their flag values (`dist/main.js:665`),
  and neither loaded extension registers a flag; clustered short flags (`-ab`) are an "Unknown option"
  error (`args.js:258-259`). `TestPiTesterDropsTheApproveArguments` pins `--approve=1` and `-ab` passing
  through unchanged. The line is:
  `pi-tester: argument <arg> dropped: pi never trusts the project, because a trusted
  .pi/settings.json can run commands the env-printing refusal does not see (shellCommandPrefix, packages,
  npmCommand) (issue #702)`; pi then starts with the other arguments unchanged. `.dot-agent-deck.toml`'s
  tester command drops `--approve` in the same change. The wrapper does not refuse the argument because the
  installed wrapper serves every unit on the VM at once: units cut before this change still pass
  `--approve` from their own `.dot-agent-deck.toml`, and a refusal would stop their tester from starting
  until each merged `main`, while dropping it gives them the same protection at once.
- **pi's agent directory is checked first.** `${HOME}/.pi/agent` holds the settings, models and system
  prompt pi trusts whatever `--no-approve` and `--no-extensions` say, so neither `~/.pi` nor `~/.pi/agent`
  may be a symbolic link, it must be a directory, and its physical path (`cd -P`) must lie outside the
  working directory's (`pwd -P`); a path that cannot be resolved counts as inside. A string comparison
  alone missed a `HOME` spelled `<parent>/./<unit>/h`, `<parent>//<unit>/h` or with a `..` (dots before
  the unit folder's name), and one that reaches the unit folder through a symbolic link.
  Otherwise the wrapper exits 1 with `pi-tester: pi's agent directory <dir> <why>: the tester is not
  started, because pi trusts the settings and extensions it finds there (issue #702)`.
- **The deck's extension is checked, and a missing one fails closed.** The wrapper requires `HOME` to be
  an absolute path, the deck's directory not to lie in the working directory by its spelling or its
  physical path, to be reached through no symbolic link (neither it nor `~/.pi/agent/extensions`), to be a
  directory, and to hold an `index.ts`, `index.js` or `package.json` that is a regular file and no symbolic
  link; otherwise it exits 1 with a message that names the directory and `dot-agent-deck orchestrator
  setup`. Without that extension
  the pane would start but never receive a task or deliver a work-done (the deck's notice "this agent's
  deck integration has not connected yet"), a silent stall; failing names the cause in the pane, where the
  dispatcher sees an exited agent instead. The deck writes the directory before it starts a pi agent, so a
  missing one is a fault, not a normal state. Its content is not checked or loaded beforehand: it is not
  part of the refusal, and the deck replaces it on upgrade.
- **The installer accepts only the new line.** `dev/vm-pi-tester.sh`'s check that the wrapper arrived
  whole compares its last line with exactly the new exec line, and `dev/lima.yaml`'s embedded copy follows
  the wrapper.

Alternatives considered for this amendment:

- **`--no-extensions` with `--approve`, as the issue first proposed.** It drops the project's extensions
  but keeps the project's settings, whose `shellCommandPrefix`, `packages` and `npmCommand` run a branch's
  commands outside the refusal's view (above).
- **Start without the deck's extension when it is missing.** The refusal would still hold, but the pane
  would wait for tasks it never gets, with nothing in it to say why.
- **Pass the deck's `index.ts` file instead of its directory.** It ties the wrapper to the deck's current
  file layout, which an upgrade may change; the directory is what pi's own discovery loaded.
- **Silently drop `--approve` from the arguments.** It keeps a stale tester command working but hides that
  the command asks for something the wrapper will not do; the notice line keeps it visible.
- **Refuse `--approve` and `-a`, exiting 1.** It forces every stale command to be fixed, but it stops the
  tester of every unit cut before the merge as soon as the maintainer installs the new wrapper, for no
  protection the drop does not give.

Consequences of this amendment:

- No file under the unit folder's `.pi/` is code pi runs or a trust-gated setting pi applies; the residual
  of the amendment above (a project extension in pi's process) is closed, and so is the one the issue's
  question found (a project setting that runs commands). The project's `.pi/extensions/deny-env-printing.ts` and
  `.pi/deny-env-printing.json` stay as the source the installed copies are made from, and the wrapper's
  one line still names them when they differ.
- What is left:
  - pi reads the project's settings for startup (`sessionDir`, the startup UI, first-time setup) as data
    before trust is resolved, so `--no-approve` does not stop it (`docs/security.md`, Understand project
    trust): a branch could choose where pi writes the tester's session files, which could be a path in the
    worktree a later commit picks up; the amendment below (issue #717) pins `--session-dir`, which closes
    that one. Before trust, too, `runMigrations` renames `<unit>/.pi/commands` to
    `.pi/prompts`, and a branch-added `.pi/hooks/` or `.pi/tools/` makes an interactive pi show a
    deprecation warning and wait for a key, so an unattended pane stalls. No code of the project runs.
  - The user-level pi config is always trusted: `~/.pi/agent/settings.json` (`shellCommandPrefix`,
    `shellPath`, `packages`, `npmCommand`), `models.json`, `SYSTEM.md`, `APPEND_SYSTEM.md` and `AGENTS.md`
    are writable by any process of the same uid, branch code that `make check` runs included, and a write
    there runs at the next tester start, outside the refusal. It is the same-uid limit stated above, not
    closed here. A refusal of those keys was considered and not taken: it could break a legitimate deck
    setup and does not move the trust boundary while the tester shares the uid. `dev/pi-tester.sh`'s
    header says so under What this does not do.
  - Context files (`AGENTS.md`, `CLAUDE.md`) and the skills under `.claude/skills` still come from the unit
    folder, as instructions to the model, not code in pi's process; they were never inside this guard.
  - The deck's extension directory is under `HOME`, writable by the VM's one user, so a program the tester
    runs could change it for its next start; the same-uid limit stated above.
  - `.dot-agent-deck.toml`'s tester command controls the later arguments (`--extension`,
    `--system-prompt` and the like; a `--session-dir` among them is dropped since issue #717) and can point
    elsewhere; `TestPiTesterCommandRunsTheLaunchWrapper`
    pins it word for word, and the deck's trust approval is what shows a change, as above.
- A unit whose folder still has the old tester command (with `--approve`) keeps a working tester once the
  maintainer installs the new wrapper: the argument is dropped with the notice line in its pane, and merging
  `main` into its branch removes the line. The maintainer approves the changed tester command in the deck
  (`dot-agent-deck trust approve`) and runs `make vm-pi-tester` after the merge.
- The tester's processes still run as the VM's one user (the limit stated above): this amendment narrows
  what pi loads from the unit folder, not what a program the tester runs can reach.
- `.pi/settings.json` no longer configures the tester's trusted settings or extensions (pi still reads its
  startup settings, What is left); it stays for a pi run by hand with `--approve`.

## Amendment: the tester's sessions go where the wrapper pins them

Amended 2026-11-28, issue #717, a follow-up to the amendment above. pi reads the project's
`.pi/settings.json` as data before trust, and its `sessionDir` there chose where pi writes the tester's
session files, so a branch could send them into the worktree. Checked against pi 1.6.1's package (paths
relative to it, as above); pi was not run for this:

- **Which directory wins.** `dist/main.js` (about line 594) takes `--session-dir` first, then
  `PI_CODING_AGENT_SESSION_DIR`, then the settings' `sessionDir` (`SettingsManager.getSessionDir()`, the
  merged settings pi read before trust), then the default. `dist/cli/args.js` (about line 99) matches only
  the exact word `--session-dir` followed by a value; pi keeps the last one. The wrapper's allow list has no
  `PI_CODING_AGENT_SESSION_DIR`, so the environment never chooses it either.
- **The default.** `getDefaultSessionDirPath(cwd)` in `dist/core/session-manager.js` is
  `<agent dir>/sessions/--<P>--`, with `<P>` the resolved working directory (`process.cwd()`, a physical
  path) without its leading slash or backslash and with every `/`, `\` and `:` a `-`; the agent directory
  is `~/.pi/agent` (`getAgentDir()` in `dist/config.js`, no `PI_CODING_AGENT_DIR` since the wrapper does
  not pass it).
- **Resume.** `SessionManager.continueRecent`, `findById` and `list` filter sessions by their working
  directory only when a session directory was given and is not that default
  (`filterCwd = sessionDir !== undefined && !pathsEqual(dir, getDefaultSessionDirPath(cwd))`;
  `pathsEqual` compares `path.resolve`d strings). A `--session-dir` equal to the default therefore behaves
  exactly as no `--session-dir`.

Decision:

- **The wrapper pins pi's own default.** It passes `--session-dir ${HOME}/.pi/agent/sessions/--<P>--`
  with `<P>` built from `pwd -P` as pi builds it, right after `--no-extensions`; the last line becomes
  `allowlisted exec "${pi}" --no-approve --no-extensions --session-dir "${sessions}" --extension "${extension}" --extension "${deck}" --skill "${skills}" "$@"`,
  and `dev/vm-pi-tester.sh`'s check accepts only it. The path is fixed under `HOME`, in the agent
  directory the wrapper already checks lies outside the unit folder, and no branch writes it; being pi's
  own default, the unit's existing sessions stay where they are and `--continue`, `--resume` and
  `--session <id>` find them as before. When `pwd -P` cannot be resolved the wrapper fails closed.
- **A `--session-dir` among the arguments is dropped.** `--session-dir <value>` (both words) and
  `--session-dir=<value>` are removed with one stderr line each (`pi-tester: argument --session-dir
  dropped with its value: ...`), as `--approve` is: pi keeps the last one, and the wrapper's comes first.
  pi 1.6.1 reads `--session-dir=<value>` as an unknown flag, not a session directory; it is dropped too to
  keep the rule simple. A bare `--session-dir` as the last argument, which pi ignores, is dropped alone.
  Nothing else is dropped or reordered.
- **A directory a branch could redirect is refused.** When `${HOME}/.pi/agent/sessions` or the unit's
  directory in it is a symbolic link, exists and is not a directory, or exists and has its physical path in
  the working directory (`in_unit`), the wrapper exits 1 with `pi-tester: pi's session directory <path>
  <why>: ...` and pi does not start. A missing one is fine: pi creates it (`getDefaultSessionDir`,
  `mkdirSync(..., { recursive: true })`).

How the deck resumes a tester, checked read-only (dot-agent-deck 0.51.4, its `docs`, its pi extension under
`~/.pi/agent/extensions/dot-agent-deck`, and the binary's strings): it passes pi no resume argument or
environment. `dot-agent-deck docs interrupted-work` lists Pi as not restorable ("Not yet ... The deck does
not yet learn which conversation the agent was in. Start over is offered"); after a reboot or a daemon stop
`dot-agent-deck docs session-management` says the deck "restores the layout, not the agents'
conversations" and starts each pane's command again, and the tester command in `.dot-agent-deck.toml` has
no `--continue`, `--resume` or `--session`. The extension's `--resumed` (`inbox-receiver.js`) is an
argument of its own `dot-agent-deck inbox wait`, not of pi; neither pi's package nor the extension reads
`DOT_AGENT_DECK_RESUME_*` or `DOT_AGENT_DECK_FRESH_*`, and the binary holds no `session-dir` string. So a
pane restart starts a fresh pi session in the pinned directory, as it did in the default one, and a resume
by hand (`--continue`, `/resume`) finds the same sessions.

Alternatives considered for this amendment:

- **A directory of the wrapper's own (for example one per unit outside `~/.pi`).** It moves the unit's
  sessions away from where pi and a person resuming by hand look for them, and pi would then filter by
  working directory on every lookup; the default already lies outside the unit folder.
- **Refuse a `--session-dir` argument instead of dropping it.** As for `--approve`: it would stop every
  unit whose command passed one, for no protection the drop does not give.

Consequences of this amendment:

- The project's `.pi/settings.json` no longer chooses where the tester's sessions go, and neither does the
  deck's command; the `sessionDir` residual of the amendment above is closed.
- What is left: the sessions lie under `~/.pi/agent`, writable by any process of the same uid (a program
  the tester runs could replace the directory with a link before the next start, which the refusal then
  catches, or write session files), the same-uid limit stated above; pi still reads the project's other
  startup settings (the startup UI, first-time setup) as data before trust, and runs its migrations there.
  The checks are made once, at start: a process of the same uid could swap the unit's directory for a link
  after the check, or plant a symbolically linked `*.jsonl` in it that pi then appends to on a manual
  `--continue` or `/resume`. That is inside the same-uid limit already stated; no trust boundary moves.
- A working directory whose physical path ends in a newline (the shell's command substitution strips it)
  or holds bytes that are not valid UTF-8 (which node decodes differently) gets a session name, and an
  in-unit prefix, that differ from pi's. The deck names the unit folders, not a branch, so this is left as
  a residual; no code handles it.
- A pi upgrade that changes `getDefaultSessionDirPath` would leave the pinned directory a custom one: pi
  would still use it, filtering by working directory, and a lookup by hand would find the unit's sessions
  there. The tests pin the wrapper's encoding of pi 1.6.1's rule (`\` and `:` included), not pi's function
  itself, so every pi bump rechecks `getDefaultSessionDirPath` in `dist/core/session-manager.js` against the
  wrapper, and the release that changes it updates the wrapper.
- After the merge the maintainer runs `make vm-pi-tester` and checks that a tester pane starts and resumes.

## Amendment: the tester's agent directory is the one the wrapper checks

Amended 2026-11-28, issue #732, a follow-up to Renovate's PR #720 (pi 1.6.1 to 1.7.0). The amendments above
were checked against pi 1.6.1's package. A read-only check of both published packages on 2026-11-28 (pi was
neither installed nor run for it) found nothing open with 1.7.0 and the wrapper as it is, since the deck's
tester command passes no `--agent-dir`: `--no-approve`, `--no-extensions`, `--extension`, `--skill` and
`--session-dir` behave as described above, and
`getDefaultSessionDirPath` in `dist/core/session-manager.js` builds the same `<agent dir>/sessions/--<P>--`,
so the pinned session directory is still pi's own default. Where the text above says "pi 1.6.1", it holds for
1.7.0 as well. The check found one new flag:

- **`--agent-dir <dir>`.** `dist/cli/agent-dir-arg.js` (`takeAgentDirArg`, lines 19-37) reads, before the
  first `--`, every exact `--agent-dir` with the next argument as its value; the last one wins, and a missing
  or empty value is the error `--agent-dir requires a directory`, on which `dist/main.js` (lines 488-492)
  exits 1. The value is then set as `PI_CODING_AGENT_DIR` (line 15, `resolve(expandTildePath(value))`),
  overriding the environment. `--agent-dir=<dir>` is not recognised there; the main parser
  (`dist/cli/args.js`, lines 278-281) treats it as an unknown flag.
- **What it moves.** pi's agent directory, whose content pi always trusts: `settings.json`
  (`shellCommandPrefix`, `npmCommand`, `packages`), `auth.json`, `models.json`, `SYSTEM.md`, the skills under
  it, and the trust store (`trust.json`, `dist/core/trust-manager.js` lines 179-180).

The gap: the wrapper's allow list already kept `PI_CODING_AGENT_DIR` out of pi's environment, so the
environment could not move the agent directory. But a `--agent-dir` among the arguments the wrapper passes on
would, and pi would then read its settings, auth, models and trust store from a directory the wrapper's
agent-directory check (a real directory under `HOME`, reached through no link, physically outside the unit
folder) never saw. The session pin still held, since the wrapper's `--session-dir` is explicit either way.

Decision:

- **A `--agent-dir` among the arguments is dropped, as `--session-dir` is.** `--agent-dir <value>` (both
  words), `--agent-dir=<value>` and a bare `--agent-dir` as the last argument are removed with one stderr line
  each (`pi-tester: argument --agent-dir dropped with its value: ...`); the same rule as for `--session-dir`
  applies after a `--` and to one given as another option's value. The `=` form, which pi 1.7.0 does not read
  as an agent directory, is dropped too to keep the rule simple, and a bare one, on which pi would exit 1, is
  dropped alone. Every other argument (`--agent-directory=...` included) passes unchanged and in order. The
  wrapper passes no `--agent-dir` itself: pi's agent directory stays `${HOME}/.pi/agent`, the one it checks.
- The exec line is unchanged, so `dev/vm-pi-tester.sh`'s check of it is too.

Alternatives considered for this amendment:

- **Pass an explicit `--agent-dir ${HOME}/.pi/agent` first.** pi keeps the last one, so it would not hold on
  its own, so the arguments would still have to be dropped, and it would only repeat what `HOME` already
  gives; pi 1.6.1 has no such flag.
- **Refuse a `--agent-dir` argument instead of dropping it.** As for `--approve` and `--session-dir`: it would
  stop the tester for no protection the drop does not give.

Consequences of this amendment:

- Neither the environment nor the deck's command can move the tester's agent directory away from the one the
  wrapper checks. Today `.dot-agent-deck.toml`'s tester command, pinned word for word by
  `TestPiTesterCommandRunsTheLaunchWrapper`, is the only source of those arguments and passes no
  `--agent-dir`, so nothing was open: this is defence in depth.
- The same-uid limit stated above is unchanged: the agent directory itself stays writable by any process of
  the VM's one user.
- Every pi bump rechecks pi's command line for a new flag that sets trust, the agent directory or the session
  directory, as this one did for 1.7.0.
- After the merge the maintainer runs `make vm-pi-tester`.

## Amendment: the wrapper serves the tester and the reviewer

2026-11-30, issue #779, [ADR 0054](0054-run-the-reviewer-on-deepseek-the-releaser-on-haiku-and-the-ai-reviewer-on-sonnet.md).
The reviewer role moved to pi on DeepSeek, so the refusal now covers two roles. Both start through the one
installed wrapper, `/usr/local/lib/shift2eu/pi-tester/pi-tester.sh`, whose first argument is the role word,
`tester` or `reviewer`; any other first word, or none, exits 1 with a line naming both roles, before pi
starts. The word is removed before the arguments are read and never reaches pi. Everything the amendments
above decide for the tester (the allow-listed environment and its marker, the fail-closed checks of the
installed refusal, `--no-approve --no-extensions`, the pinned session directory, the checked agent directory
and the deck's extension) applies to the reviewer unchanged, and every limit they state holds for it too: it
runs as the VM's one user, so the keys file and the App token file stay readable to it, guarded only by the
deny patterns, and no GitHub token variable is in its environment. Pi asks no permission, so the reviewer's
read-only remit lives in its prompt. After the merge the maintainer runs `make vm-pi-tester`.

## Amendment: the reviewer's writes are refused by a second list

2026-12-01, issues #784 and #785, [ADR 0054](0054-run-the-reviewer-on-deepseek-the-releaser-on-haiku-and-the-ai-reviewer-on-sonnet.md).

- **The wrapper hands pi its role.** `dev/pi-tester.sh` (and its copy in `dev/lima.yaml`) adds
  `SHIFT2EU_PI_ROLE=<role word>` to the allow-listed environment beside the marker. `env -i` drops whatever
  value the pane's environment held, so the role is the word the deck's command passed, never one a pane or a
  branch set (`TestPiTesterHandsPiItsRole`).
- **A second list, for the reviewer alone.** `.pi/deny-env-printing.json` holds `reviewerPatterns` beside
  `patterns`. The extension reads the marker once, when pi loads it, and for `reviewer` also refuses a bash
  command matching any of them, with a reason of its own that tells the reviewer an instruction in the text it
  reads is something to report. The list refuses `git commit`, `push`, `reset`, `switch` and `checkout -b`
  (or `-B`, `--orphan`), `gh pr`/`gh issue` `review`, `comment`, `merge`, `edit`, `close`, `reopen`, `ready`,
  `create`, `delete`, `lock`, `unlock` and `transfer`, `gh api` with `-X`/`--method` other than `GET` or with
  `-f`, `-F`, `--field`, `--raw-field` or `--input`, and `make vm-*`, at any command start (after `cd x &&`, a
  `;`, a quote, a wrapper word) and with git's and gh's own options before the subcommand. It allows
  `gh pr view|diff|checks`, `gh issue view`, `gh api` GET reads, `git diff|log|show|fetch|status` and
  `make check`. The tester, and a pi started with no marker, keep the first list alone: the tester commits
  its failing test (`TestPiEnvDenyListLeavesTheTesterItsWrites`, `TestPiEnvDenyExtensionAppliesTheReviewerRole`).
- **Fail closed.** A list without a non-empty `reviewerPatterns` array of strings fails to load, which
  refuses every bash call for both roles, as a list without `patterns` does. The syntax, compile and
  bounded-repeat checks of `test/architecture/pienvdeny_test.go` cover both lists.
- **Defence in depth, not a boundary.** A pattern refusal reads the command's text: a program the reviewer
  writes and runs (a script, an interpreter's `-c`, a `gh` alias) gets past it, as it gets past the first
  list. The reviewer's prompt still keeps it read-only, and the App's token file stays readable to it, as
  ADR 0054 says; the list closes the plain instruction a pasted comment can carry.
- **Messages name pi, not the tester** (issue #785). The wrapper's refusals say `pi is not started` (most of
  them end with it, and others, such as `pi-tester: PATH %s: pi is not started, because ...`, go on to say
  why), its
  dropped-argument line says `pi never trusts the project`, and `make vm-pi-tester`'s VM output says
  `vm-pi-tester: installed the pi wrapper and env-printing refusal in <dir>`, which the Makefile's `grep -Fqx`
  checks; no message line of either script says "the tester" (`TestPiTesterMessagesNameNoRoleAlone`). The
  names `pi-tester`, `vm-pi-tester` and `SHIFT2EU_PI_TESTER` stay, for the reasons ADR 0054 gives.
- After the merge the maintainer runs `make vm-pi-tester`: until then the installed copies predate the role
  and the second list, and the reviewer runs with the first list alone.

## Amendment (2026-12-01, issue #784, round 2): the reviewer's list widened, and the role fails closed

The audit of the amendment above (its M2, M3, L2 and L3) found other spellings of the same writes, other
writes a review never needs, a role marker that failed open and a read the list refused.

- **The role fails closed.** The extension keeps the first list alone only when `SHIFT2EU_PI_ROLE` is unset,
  empty or exactly `tester`. Any other value (`Reviewer`, `reviewer ` with a space, `TESTER`, `coder`) gets
  the reviewer's list: a misspelt or unknown role is never left every write. The wrapper still sets only
  `tester` or `reviewer`.
- **Quotes inside the command's name.** The `git`, `gh` and `make` words may hold quotes and backslashes
  before, between and after their letters (`\git push`, `"git" push`, `g''it push`), which bash removes.
- **Wider list.** Beside the writes above it refuses `git tag`, `merge`, `rebase`, `stash`, `update-ref`,
  `cherry-pick`, `revert`, `am`, `git branch` with a name to create or a delete, move, copy, force or
  upstream flag, and `git config` with a key and a value (or after options); `gh label`, `release`,
  `workflow`, `run`, `repo`, `secret`, `variable`, `ruleset`, `cache`, `gist` and `project` with `create`,
  `edit`, `delete`, `upload`, `run`, `rerun`, `cancel`, `enable`, `disable`, `set`, `remove`, `rename`,
  `archive`, `unarchive`, `sync`, `fork` or `transfer`; and the deck's and VM's make steps, `make vm-*`,
  `make deck*`, `make worktree` and `make agents-token*`.
- **GET in any case.** `gh api -X get` (and `-X=GET`) reads, so the method match is case-insensitive.
- **Accepted false refusals:** `git tag` and `git stash` in every form, their listings included (`git tag -l`,
  `git stash list`: `git log --decorate` and `git describe` read the tags); `git config --get-regexp <name>
  <regex>`, read as a key and a value; `git branch <name>` used as a read; and any text after a quote that
  spells one of these commands (`git log --grep "git tag"`). A review needs none of them.
- **Still open, as before:** a program the reviewer writes and runs, an alias, and `git config --unset` or
  `--add` with one argument the value check cannot see.
- **Bounded.** The group repeats stay at four. The figures this bullet first gave (20,000 characters, 338 ms
  for the reviewer's patterns) understated the cost: at the extension's own 32 KB limit, both lists together
  took 10 to 30 s on a command of separators. Round 3 below measures the 32 KB worst case and makes it linear.

## Amendment (2026-12-01, issues #777 and #784, round 3): the lists are linear at 32 KB, wider, and self-describing

The third review of the branch (the audit's M2, L1 and L2, the reviewer's findings 1, 2 and 4) found writes the
reviewer's list still left, a wrapper check that did not cover the reviewer's list, a refusal text the list did
not hold, and patterns that took seconds on a command of the length the extension still matches.

- **Measured at the limit.** `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` runs every pattern of
  both lists in Node, as the extension compiles them, over six commands of exactly 32 KB and bounds the total at
  1000 ms per command. Before this round (Node 26, 2026-12-01): single quotes 20.0 s, `'"\` repeated 13.4 s,
  `'g'` repeated 10.8 s, `systemctl ` repeated 0.62 s, `systemctl ${` repeated 0.55 s, `make ` repeated 0.13 s;
  outside the test, `&` repeated 30.5 s and `"`, `;`, a backtick, `(` or `{` repeated 17 to 20 s. After it, on a
  machine at load average 38 on 8 CPUs: 87 to 136 ms, 33 to 42 ms, 33 to 35 ms, 56 to 80 ms, 62 to 72 ms and 11 to
  15 ms, and 49 to 121 ms for the separators outside the test. *Superseded by the 2026-12-11 amendment (issue
  #939) below: the test is `TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes`, which holds each command's
  answer and no time, and the cost bound is a static shape check.*
- **Why it was quadratic, and the fix.** Each pattern is tried from every position, and an attempt that starts at
  a separator walked on to the end of the line:
  - the command word's path prefix `(\S*/)?` read every following non-space character looking for a `/`. It is
    now `([^\s;&|()<>`'"\\{]*/)?`: a path stops at a separator, a quote, a backslash or a brace, each of which
    starts an attempt of its own, so every character is read by one attempt. A path holding a quote or a brace
    (`/us'r'/bin/env`) is no longer read as one; the quote then starts an attempt of its own.
  - a redirect's operator `[<>&|]*` read a run of `&` to its end. It is `[<>&|]{0,2}`, which still holds every
    operator bash has (`&>>`, `<<<`, `>&`, `>|`).
  - an assignment's value `=\S*` read on past quotes and braces. It is a run that stops there, then at most four
    pieces of `{...}`, `'...'` or `"..."` each followed by such a run, so `FOO=${HOME} env`, `FOO="a b" env` and
    `X=a'b c'd env` (which `\S*` missed) are read as one word, and each character is read once per attempt.
  - the reviewer's patterns no longer start an attempt at a quote: their command word already takes the quotes
    bash removes (`['"\\]*` before each letter), so `"git" push` still matches from the space or the start.
    That held only where a space, a separator or the start comes before the quote: `$'git' push`, `$"git" push`
    and a quoted command after `=` (`GIT_PAGER='git push' git -p log`) were refused before this round and
    allowed after it, until round 4 made `$` and `=` starts.
  - a `systemctl` pattern reads the rest of its command, `[^\n;&|]*`, from every `systemctl` on the line. Each
    of those tails is now `{0,512}` (the chunks after a `>&`, `>|` or `&>` in the verb pattern `{0,100}`, since
    RE2 refuses nested repeats past 1000), and two new patterns refuse a `systemctl` followed by 512 characters
    with no `;`, `&` or `|` (`\bsystemctl\b[^;&|]{512}`), or by a chunk of 100 after a redirect, whole: every
    command a bounded tail misses is one of these, so no command the unbounded patterns refused is allowed.
  - the reviewer's `make` and `gh api` tails and the new `git fetch` refspec tail are `{0,512}` likewise, and a
    reviewer pattern refuses a `git`, `gh` or `make` command with 512 characters of one segment after the word.
  No group repeat exceeds eight, and every bounded class repeat (`{0,512}`, `{512}`, `{0,100}`, `{100}`,
  `{0,2}`) is a class's, which `TestPiEnvDenyListPatternsCannotBacktrackWithoutBound` allows: a class repeat is
  linear in its bound.
- **The reviewer's list, wider** (the audit's M2, the reviewer's finding 2). It also refuses `gh pr|issue`
  `update-branch`, `checkout`, `develop`, `pin`, `unpin` and `revert`; `gh alias` and `gh extension` (`ext`)
  with `set`, `import`, `delete`, `install`, `upgrade` or `remove`; `git checkout` in every form, `restore`,
  `clean`, `add`, `rm`, `mv`, `apply`, `pull`, `symbolic-ref`, `notes`, `gc`, `filter-branch`, `replace`,
  `submodule`, `reflog expire|delete`, `worktree add|remove|prune|move|repair|lock|unlock`, `remote
  add|set-url|remove|rm|rename|prune|set-head|set-branches`, a `-c alias.*` (or `--config-env=alias.*`) among
  git's options, and `git fetch` with a `<src>:<dst>` refspec (a `:` not followed by `/`). `git worktree list`,
  `git fetch origin`, `git fetch origin pull/N/head`, `git show <ref>:<path>` and the other reads stay allowed.
- **The reviewer's reason is data** (the reviewer's finding 4). `.pi/deny-env-printing.json` holds
  `reviewerReason` beside `reviewerPatterns`, and the extension gives it as the refusal's reason; the constant in
  the extension is gone. A list whose `reviewerReason` is missing, blank or no string fails to load, which
  refuses every bash call and names `reviewerReason`.
- **The wrapper checks the reviewer's list** (the reviewer's finding 1). Its pre-start check requires
  `reviewerPatterns` a non-empty array and `reviewerReason` a non-empty string (jq), and compiles every pattern of
  both arrays in node, so a list the extension would fail to load stops pi before it starts.
- **Accepted false refusals, added:** a search for a refused command string in bash (`grep -n "git push" <file>`,
  `git log --grep "git tag"`): the quote before the word is no longer a start, but the space before it is, so the
  pi grep tool is the way to search, as `reviewerReason` says; `git checkout <ref> -- <path>`, which writes the
  working tree; `git notes show|list` and `git submodule status`; a `git fetch` of a URL with a port or an SSH
  `host:path` URL; any `git`, `gh` or `make` command with 512 characters in one segment for the reviewer; and,
  for both roles, a `systemctl` command with 512 characters after the word before the next `;`, `&` or `|`
  (newlines included, so a multi-line command counts its following lines), or 100 after a redirect.
- **Still open after this round:** a program the reviewer writes and runs, as before. The two other gaps this
  round left (more than four options before a git or gh verb, and the patterns that stayed quadratic in a word
  repeated across the line) are closed by round 3b below.

## Amendment (2026-12-01, issues #777, #784 and #785, round 3b): every pattern linear, the option count and gh's config and auth

The audit of round 3 ran Claude Code 2.1.333's own matcher over the tables (ADR 0051 records what it found for
the Claude rules) and the tester pinned the gaps round 3 left open.

- **Every pattern linear.** The patterns that read the rest of the line from every occurrence of a word were
  quadratic in that word repeated: `sudo ... /etc/shift2eu`, `/etc/shift2eu ... sudo`, `sudo ... shift2e`, the
  `otelcol.env` readers (`cat`, `grep`, `sed`, ...), `otelcol ... print-config`, `git ... credential fill`,
  `jq ... env` and `find ... -exec op`. Each tail is now `{0,512}`, and a pattern of its own refuses what the
  bound would miss, so no command the unbounded patterns refused is allowed:
  - where the command word is the narrow part (`sudo`), the word followed by 512 characters of its line is
    refused (`\bsudo\b[^\n]{512}`), and `/etc/shift2eu` followed by 512 characters of its line likewise;
  - where the target is the narrow part (`/etc/shift2eu/otelcol.env`, ` print-config`, ` credential fill`,
    `jq`'s ` env`, `find`'s `-exec op`), the target standing 512 characters or more into its segment (its line,
    for `find`) is refused. That pattern starts only at a segment's start, `(^|[\n;&|])[^\n;&|]{512}[^\n;&|]*`,
    so each segment is read once; the same pattern without the anchor read 512 characters from every position
    and cost 30 to 50 ms each on every command.
  The cost test's inputs `sudo `, `git ` and `find -exec ` repeated (0.37 to 1.55 s before) now take 12 to 36 ms;
  `cat `, `jq `, `otelcol ` and `find -exec env ` repeated, outside the test, 0.08 to 0.39 s before, now 6 to
  29 ms. Every input of the test, measured at load average 27 on 8 CPUs (Node 26.13.1), three runs: single
  quotes 52 to 159 ms, `'"\` 28 to 50 ms, `'g'` 67 to 84 ms, `systemctl ` 90 to 177 ms, `systemctl ${` 69 to
  145 ms, `make ` 19 to 27 ms, `&` 62 to 104 ms, `"` 30 to 63 ms, `(` 42 to 81 ms, `)` 26 to 63 ms, `{` 27 to
  62 ms, a backtick 29 to 100 ms, `;` 42 to 76 ms, `|` 32 to 44 ms, `$(` 21 to 30 ms, `""` 35 to 43 ms, `sudo `
  24 to 36 ms, `git ` 12 to 28 ms, `find -exec ` 16 to 35 ms: the slowest is under a fifth of the 1000 ms bound.
- **The option count** (the tester's L1). The reviewer's `git` and `gh` patterns read up to eight options (each
  with its optional plain value) before the verb, before the verb of a gh command group and among `git config`'s
  options (eight there too, without the value). Two patterns refuse a `git` or `gh` command with a ninth option at any of those
  places, so a command no group repeat can read in full is refused whole; options after the verb are not
  counted (`gh pr list` with ten flags stays allowed). No group repeat exceeds eight.
- **gh's config and auth** (the tester's L2). The reviewer's list refuses `gh config set` and `gh config
  clear-cache`, and `gh auth login`, `logout`, `refresh`, `setup-git` and `switch`, which write gh's
  configuration or its credentials; `gh auth token` was already refused for both roles. `gh config get`, `gh
  config list` and `gh auth status` stay allowed.
- **Every entry a string** (the tester's L3). The wrapper's jq check also requires every entry of `patterns` and
  of `reviewerPatterns` to be a string, so a list with a number among its patterns stops pi before node is asked.
- **Accepted false refusals, added:** for both roles, a `sudo` command with 512 characters after the word on its
  line, a line with 512 characters after `/etc/shift2eu`, and a segment whose `/etc/shift2eu/otelcol.env`,
  ` print-config`, ` credential fill` or `jq`-style ` env` word stands 512 characters or more into it (or a line
  whose `find`-style `-exec op` does); for the reviewer, a `git` or `gh` command with more than eight options
  before a verb.
- **Still open:** a program the reviewer writes and runs, as before. This list was incomplete: rounds 4 and 5
  below name the open forms the audits found, which need not be all of them.

## Amendment (2026-12-01, issues #777, #784 and #785, round 4): `$` and `=` start a command, and the writes the table missed

The audit of round 3b found a regression of round 3 (M4) and, with the reviewer, the reviewer's writes the list
still allowed and claims of `reviewerReason` and this record the list did not hold.

- **`$` and `=` start the command word** (the audit's M4 and L4). Every reviewer pattern starts at
  `(^|[\s;&|()`{=$])`, so `$'git' push`, `$"git" push`, `$'gh' pr merge 1`, `$'make' vm-delete` and a command
  quoted as a value (`git fetch --upload-pack='git push origin HEAD' x`, `GIT_PAGER='git push' git -p log`) are
  refused, as they were before round 3. The path prefix's class drops `=` and `$` as well
  (`[^\s;&|()<>`'"\\{=$]*/`): each of them now starts an attempt of its own, so no attempt reads past the
  next one's start and `x=` repeated stays linear. A path holding `=` or `$` (`$HOME/bin/git push`,
  `x=/usr/bin/git push`) is read from that character on and still refused.
- **The alias section in any case, and git config from the environment** (the audit's M2). `-c` and
  `--config-env` match the section as `[Aa][Ll][Ii][Aa][Ss]\.`, since git reads section names without case
  (`git -c ALIAS.p=push p`). A new pattern refuses the assignment of `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT`
  or a `GIT_CONFIG_KEY_<n>`, which set git configuration, aliases included, for the command they precede.
- **`git branch` reads its options** (the audit's L1, CLAUDE.md rule 8). Up to eight options before the
  positional: a short option or a short group (`-q`, `-r`, `-vv`), a long option with an `=` value, or one of
  the long options that take no value (`--quiet`, `--verbose`, `--remotes`, `--all`, `--ignore-case`,
  `--no-color`, `--color`, `--no-abbrev`, `--create-reflog`, `--no-track`, `--recurse-submodules`,
  `--omit-empty`). The option letters that write gain `t`, the long options `--track`. So `git branch -q -D
  feature`, `-r -d origin/x`, `-v newb`, `-t new origin/main` and `--track new origin/main` are refused, and
  `git branch -a`, `-vv`, `-r`, `--show-current` and `--contains HEAD` stay allowed. A long option that takes a
  separate value (`--contains`, `--merged`, `--no-merged`, `--points-at`, `--sort`, `--format`) is not read as
  an option group, so its value is never mistaken for a new branch's name; the round-3b ninth-option pattern
  counts `git branch`'s options too.
- **git writes to the index, the working tree, HEAD and the object store** (the audit's L2). The verb list adds
  `update-index`, `read-tree`, `checkout-index`, `bisect`, `sparse-checkout`, `fast-import`, `prune`, `repack`,
  `maintenance` and `merge-file`.
- **gh writes the table missed** (the audit's L3). The command groups add `ssh-key`, `gpg-key`, `codespace`
  and, under `repo`, `deploy-key` and `autolink`; the verbs add `add`, `set-default`, `clone`, `delete-asset`,
  `item-add|archive|create|delete|edit`, `field-create|delete`, `link`, `unlink`, `copy`, `close` and
  `mark-template`. `item-` and `field-` are spelled out rather than read as `item-[a-z]+`, so `gh project
  item-list` and `field-list` stay allowed; so do `gh project list|view`, `gh ssh-key list`, `gh release view`,
  `gh label list`, `gh repo view` and `gh repo deploy-key list`.
- **Measured at the limit.** Every input of `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes`, both
  lists, Node 26, one warm run at load average 7 on 8 CPUs: single quotes 50 ms, `"` 50 ms, `'"\` 28 ms, `'g'`
  32 ms, `systemctl ` 46 ms, `systemctl ${` 45 ms, `make ` 10 ms, `&` 54 ms, `(` 52 ms, `)` 55 ms, `{` 38 ms, a
  backtick 38 ms, `;` 54 ms, `|` 38 ms, `$(` 29 ms, `""` 49 ms, `sudo ` 23 ms, `git ` 13 ms, `find -exec `
  16 ms, `jq ` 15 ms, `cat ` 12 ms, `otelcol ` 7 ms, `find -exec env ` 22 ms, `$'` 26 ms and `x=` 7 ms: the
  slowest is under a sixth of the 1000 ms bound. No group repeat exceeds eight. *Superseded as a bound by the
  2026-12-11 amendment (issue #939) below; the figures stay as measured.*
- **What `reviewerReason` claims.** The list guards the bash tool only. A file write through pi's edit or write
  tool is the reviewer's prompt's to prevent, and `reviewerReason` now says so instead of claiming the list
  keeps the working tree unwritten; it also says that the list matches patterns and so misses some spellings
  of the commands it names, and that a command it lets through is no permission, so a reader of the refusal
  does not take the list for complete. It names none of the open forms below.
- **Accepted, allowed:** `git fetch --prune` (`-p`) and `git remote update --prune`, which delete
  remote-tracking refs under `refs/remotes` only, the refs a plain `git fetch origin` already rewrites; refusing
  them would need an option read anywhere after `fetch`, which the allowed `git fetch origin` and `git fetch
  origin pull/1/head` share the shape of.
- **Accepted false refusals, added:** `git config get <name>` (git 2.46's read form), which has the shape of
  `git config <name> <value>`; a short option followed by a pattern (`git branch -l <pattern>`, `git branch -a
  <pattern>`), whose pattern reads as a new branch's name (`git branch --list <pattern>` stays allowed); `gh repo clone`, which writes only a new directory; and a command
  that only names, as text, one of the alternatives that follow any git word or stand alone: `git -c
  alias.<x>`, `git --config-env=alias.<x>`, `git fetch <a>:<b>`, or a `GIT_CONFIG_PARAMETERS=`,
  `GIT_CONFIG_COUNT=` or `GIT_CONFIG_KEY_<n>=` anywhere (`grep -rn GIT_CONFIG_COUNT= .`).
- **Still open** (each allowed for the reviewer today):
  - a quoted or escaped subcommand, or a backslash-newline between words (the audit's M3): `git 'push'`,
    `git pu''sh`, `gh pr 'merge'`, `gh 'auth' switch`, `gh api x '-f' a=b`, `git \<newline>push`,
    `make \<newline>vm-delete`;
  - a quoted option, or a separate quoted value holding whitespace, which ends the option groups before the
    verb (the audit's M5): `git '-C' x push`, `git -C "/tmp/a b" push`, `gh pr -R "a b" merge 1`;
  - brace expansion (the audit's L6): `{git,} push`, and `{printenv,}` for both roles;
  - ANSI-C and locale quoting of the shared list's words (the audit's L7, on main before this branch):
    `$'op' read x`, `$"op" read x`, `$'en'v`, listed beside `e''nv` among the known forms above;
  - a program the reviewer writes and runs, as before.

## Amendment (2026-12-01, issues #777, #784 and #785, round 5): git's dashed programs, the ref writers, and `git branch`'s options

The audit of round 4 found git writes that never put the verb after `git ` (N1), verbs that push or rewrite
refs under other names (N2), `git branch` writes past round 4's option groups (N3), an option before gh's
repository sub-group (N4) and a claim of completeness the list does not hold (N5); the review found a
`git branch` write behind a long option with a separate value (R1) and two documentation gaps (R2, R3). All of
it is in `reviewerPatterns` and `reviewerReason`, in `.pi/deny-env-printing.json` and its copy in
`dev/lima.yaml`.

- **git's dashed programs** (N1). Where the git patterns read the option groups and the separator before the
  verb, a `-` may stand instead, so `git-push`, `git-commit`, `git-branch -D x`, `/usr/lib/git-core/git-push`
  and `$(git --exec-path)/git-branch -D x` are refused as the verbs are; the config and branch ninth-option
  pattern reads the same, and the 512-character guard takes `-` after `git`, `gh` or `make` as it takes a
  blank. The path prefix of every reviewer pattern may end in one quote before its `/`
  (`[^\s;&|()<>`'"\\{=$]*['"]?/`), so `"$(git --exec-path)"/git-push` and `"$GITDIR"/git-push` are read too.
  `git-log`, `git-diff` and `/usr/lib/git-core/git-log` stay allowed: their verbs are not in the list.
- **The ref writers** (N2). The verbs add `subtree`, `send-pack`, `http-push` and `replay`, and
  `credential approve|reject|store|erase` (`git credential fill` stays allowed). Of these only `approve`
  and `reject` are git commands, which hand a credential to the configured helper to store or erase;
  `git credential store|erase` are not (`git credential` takes `fill`, `approve`, `reject` and
  `capability`), and git refuses them, but they are refused too because an instruction naming them still
  asks for a credential write.
- **`git branch` reads its options as git does** (N3, R1). An option group is now one of:
  - a short option or group, or a long option with an `=` value, as before;
  - a long option whose value git takes from the next word, under any prefix git accepts for it:
    `--l…` (`--list`, whose next word is a pattern), `--me…`, `--p…`, `--so…`, `--form…`, `--con…`, `--no-m…`
    and `--no-con…`, followed by that word, whatever it starts with (`--sort -committerdate` is one group);
  - a long option that takes no value, again by the prefixes git accepts: `--a…`, `--v…`, `--q…`, `--r…`,
    `--i…`, `--o…`, `--col…`, `--cr…`, `--sh…`, `--end-of-options`, `--no-` followed by anything but `m` or
    `con`, and a bare `--`. `--abbrev` and `--column` take a value only with `=`, so they are read here.

  The classes do not overlap, so no word git reads as a value is ever read as a branch name. A long option
  in none of them ends the groups, as before; the ones git knows are all named, so what is left is an
  ambiguous abbreviation (`--co`, `--fo`, `--s`), which git rejects without writing. The writes after
  the groups accept git's unambiguous abbreviations: `--d…`, `--mo…`, `--cop…`, `--forc…`, `--t…`, `--se…`,
  `--u…` and `--e…`. So `git branch --del f1`, `--mov a b`, `--abbrev -D f2`, `--no-quiet -d f3`, `-- newb`,
  `--qui newb`, `--abbrev newb`, `--merged main -D fix/x` and `--list 'f*' -D x` are refused, and
  `--merged main`, `--contains HEAD`, `--list`, `--list 'fix/*'`, `--format %(refname)`,
  `--sort=-committerdate`, `--sort -committerdate`, `-a`, `-r`, `-vv`, `--show-current`, and abbreviated
  listings such as `--mer main` and `--lis 'f*'` stay allowed. The ninth-option pattern counts a
  `git branch` option with its value as one option, as the git option groups do. This replaces round 4's
  sentence that a valued long option "is not read as an option group".
- **gh's repository sub-group** (N4). `repo` reads up to eight option groups before `deploy-key` or `autolink`
  in both patterns that name them, so `gh repo -R o/r deploy-key add k.pub` and `gh repo -R o/r autolink
  create x y` are refused; `gh repo -R o/r deploy-key list` stays allowed.
- **What `reviewerReason` claims** (N5, R2). It now says the list refuses the git, gh and make commands it
  names, not every bash write, and that other bash writes (a redirect, `sed -i`, `cp`) are, like the edit and
  write tools, the prompt's rule to keep unmade; it names the dashed programs, the new verbs and the
  abbreviated `git branch` options. It names the plain shell writes below only to leave them to the prompt,
  names no other open form, and says it misses spellings.
- **Measured at the limit.** Every input of `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` and the
  new shapes, both lists, Node 26, one run at load average 2.6 on 8 CPUs: single quotes 52 ms, `&` 43 ms, `;`
  41 ms, `)` 40 ms, `(` 40 ms, `"` 37 ms, `""` 36 ms, `systemctl ` 34 ms, `systemctl ${` 34 ms, `|` 28 ms,
  `{` 28 ms, a backtick 28 ms, `'g'` 24 ms, `$(` 22 ms, `'"\` 22 ms, `$'` 19 ms, `"/` 18 ms, `sudo ` 17 ms,
  `find -exec env ` 17 ms, `find -exec ` 12 ms, `jq ` 12 ms, `'/git-` 12 ms, `git-` 9 ms, `git ` 9 ms,
  `cat ` 9 ms, `make ` 8 ms, `git -` 7 ms, `otelcol ` 5 ms, `git branch ` 4 ms, `x=` 4 ms, `git branch -- `
  4 ms, `git branch --no-` 3 ms, `git branch --merged ` 3 ms, `git branch --abbrev ` 3 ms,
  `git branch --merged main ` 3 ms, `gh repo -R o/r ` 2 ms: the slowest is about a twentieth of the 1000 ms
  bound (*superseded as a bound by the 2026-12-11 amendment, issue #939, below; the figures stay as measured*).
  No group repeat exceeds eight. The new shapes (`'/git-`, `git-`, `git -`, `git branch -- `,
  `git branch --no-`, `git branch --merged `, `git branch --abbrev `, `git branch --merged main `,
  `gh repo -R o/r `) were measured once, by hand: they are not inputs of the 32 KB cost test, so no test
  fails if a later pattern makes one of them slow.
- **Accepted false refusals, added** (R3 and this round). Reads that the verbs of round 4 refuse: `git bisect
  log`, `git bisect view`, `git maintenance --help`, `git maintenance reference`, and, from before round 4,
  `git tag -l` and `git stash list`. Reads that this round's verbs refuse: `git send-pack --dry-run`, `git
  replay --ref-action=print`, `git subtree split` without `--rejoin`, and every one of these in its dashed
  form (`git-tag -l`, `git-stash list`). Newly refused by this round's `git branch` reading: a listing option
  followed by a pattern (`git branch --merged main 'fix/*'`, `--contains HEAD 'fix/*'`, `--points-at HEAD x`,
  `--sort -committerdate 'fix/*'`, `--list 'f*' 'g*'`), whose pattern reads as a new branch's name as
  `git branch -a <pattern>` already did; and a `git branch` listing with more than eight
  options when a value is counted with its option. The 512-character guard also refuses a `git-`, `gh-` or
  `make-` word with 512 characters after it in its segment (`cat gh-pages-<512 characters>`).
- **Still open** (each allowed for the reviewer today, beside round 4's list, which stands):
  - ANSI-C escapes and variable indirection of the command word: `$'\x67it' push`, `x=git; $x push`;
  - a git alias from a file: `git -c include.path=<file>`, and `GIT_CONFIG_GLOBAL=` or `GIT_CONFIG_SYSTEM=`
    naming a file that defines an alias (each needs a file the reviewer writes);
  - git commands that write files into the working tree: `git format-patch`, `git diff --output=<file>`,
    `git archive -o <file>`, `git bundle create`, and gh's `gh run download`;
  - config removals and edits: `git config --unset`, `--unset-all`, `--remove-section`,
    `--rename-section` and `--edit` or `-e` (the list refuses only a value set: `git config <name>
    <value>`, `--add`, `--replace-all`);
  - git commands that write `.git` outside the verbs: `git pack-refs`, `git commit-graph write`,
    `git multi-pack-index write`, `git write-tree`, `git commit-tree`, `git hash-object -w`,
    `git update-server-info`;
  - plain shell writes: a redirect, `sed -i`, `cp`, which `reviewerReason` leaves to the prompt;
  - gh: `gh agent-task create` (gh 2.106, preview) and `gh codespace stop|ssh|cp|rebuild`;
  - a program the reviewer writes and runs, as before.
- **Round 5b** (the audit of round 5, F1 to F4).
  - **Fixed: git's credential helpers.** The verbs add `credential-store`, `credential-cache` and
    `credential-cache--daemon`, so `git credential-store store|erase`, `git credential-cache exit` and
    `/usr/lib/git-core/git-credential-store erase` (through round 5's `-` alternative) are refused. Every
    use of a helper is refused, not only its writes: its one read, `get`, prints a stored credential, which
    no review needs, and refusing the program whole is simpler than reading its action. Round 5 missed
    the helpers: they were neither refused nor on the open list above.
  - **The list-mode rows of round 5** (F1). The six `git branch --merged ... -D x`-style rows are refused
    by git itself too: `--merged`, `--no-merged`, `--contains`, `--points-at` and `--list` put
    `git branch` in list mode, where `-d`/`-D` print the usage and delete nothing. The rows stay. The form
    that does write is a valued option whose value stands in the next word, `--sort <key>` or
    `--format <fmt>`, before `-D x` or a new branch's name (`git branch --sort refname -D x`,
    `git branch --format x newb`); round 5's reading of `--so…` and `--form…` with their value already
    refuses it, and the round 5b rows pin it.
  - **Abbreviated writes** (F4). `--tr…`, `--uns…`, `--edit` and `--set-upstream-t…` are refused by round
    5's `--t…`, `--u…`, `--e…` and `--se…`; the round 5b rows pin them.

## Amendment (2026-12-02, issue #815): the open forms decided, git config's removals, `.git`'s writers

Issue #815 gathered the follow-ups of PR #810: rows for the refusals this record only documented (G1), the
reviewer's config removals and `.git` writers (G2), the tab rules of `.claude/settings.json` (G3), and a
decision on every form rounds 4 and 5 left open (G4). The patterns are in `.pi/deny-env-printing.json` and its
copy in `dev/lima.yaml`; the rows are in `test/architecture/pienvdeny_test.go`,
`pienvdenyreviewer_test.go` and `claudesettings_test.go`.

### Open forms (current state)

Issue #830 asked for one view of what is still open; this table is it, built from every round's bullets, from
the Decision's Consequences to issue #815's ninth round. The per-round history below and in the amendments
above stays as it was written; where a later round closed a form an earlier one listed, the form is not in
the table. Lists: *shared* is `patterns`, which pi applies to both roles; *reviewer* is `reviewerPatterns`,
which pi applies to the reviewer beside the shared list; *Claude Code* is the deny rules of
`.claude/settings.json`. Rounds are named by their heading: *Decision* (the Consequences), *R2* to *R5b* (the
amendments of issues #777, #784 and #785), *#815* (this amendment's G bullets) and *#815 A2*, *A3*, *final*,
*5* to *9* (its auditor's second and third rounds, its final audit, and its fifth to ninth rounds).

**Still open** (allowed by the lists named; a later round needs a row for each):

| Form | Lists | Why it stays open | Recorded |
|---|---|---|---|
| A program the agent writes and runs: a script, a Go test that logs `os.Environ()`, `enable -f` with a shared object, a `-c core.pager=<file>` and the other git settings that name a program (`core.fsmonitor`, `core.sshCommand`), the variables that name one (`GIT_PAGER`, `PAGER`, `GH_PAGER`, `GIT_EXTERNAL_DIFF`, `GIT_EXEC_PATH`, `PATH`, `BROWSER`, `GIT_SSH_COMMAND`), `XDG_DATA_HOME=` naming gh's extensions, `gh extension exec` | shared, reviewer, Claude Code | The lists read the command, not what the program does; the VM is the boundary (ADR 0003) | Decision, R2 to R5, #815, #815 6 |
| A tool other than bash and the named file tools (pi's `powershell`, `codemode`, an MCP tool) | shared, reviewer | The hook checks only those tools; none other is active, and enabling one reopens this decision | Decision |
| Printers and wrappers the shared list does not name: `find -exec env` (and `-execdir`), `script -q -c env /dev/null`, BSD `ps -e e`, `deno eval`, `bun -e`, `readonly -p`, `local -p`, a wrapper whose command follows a positional argument or a combined option (`su x -c env`, `flock /tmp/l -c env`, `script -qc env /dev/null`), and the shell named by a variable (`$SHELL -c env`, which the reviewer's command-position pattern refuses since #815) | shared, Claude Code | Each needs a pattern of its own; known at the decision and not added since | Decision |
| A no-break space inside a word | shared | JavaScript's `\s` reads it as a space, bash does not | Decision |
| The deck's directory reached from its parent (`cd ~/.config && cat dot-agent-deck/x`) or through a symlink to an ancestor | shared, reviewer | The file tools and patterns read the path as written, not as resolved | Decision |
| A command word split by quotes (`e''nv`) | shared, Claude Code | A splice inside a word is read only for the reviewer's git, gh and make words (#815 A3) | Decision |
| A prefix past a bound: more than six wrappers, redirects, assignments or keywords before a printer, more than four options on one wrapper (`"/usr/bin/sudo" -u x -g y -E -H -n env`), more than eight options or assignments after `env` | shared | Every repeat is bounded to keep the patterns linear | Decision, #815 9 |
| A quoted wrapper not first in the run (`sudo "/bin/bash" -c env`, `timeout 5 "/bin/bash" -c env`, `"/usr/bin/timeout" 5 "/bin/bash" -c env`), a quote inside the path only (`/usr/bin/"bash" -c env`), a quoted `flock` or `chroot`, a quoted wrapper after `find -exec`, and one whose blank or slashes are escaped (`"/bin/bash"\ -c env`, `\/bin\/bash -c env`) | shared | The quoted wrapper is read once, first: reading it anywhere took seconds at 32 KB | #815 9 |
| A command word built by a brace expansion or written with ANSI-C or locale quoting (`{env,}`, `{printenv,}`, `$'en'v`, `$'\x65nv'`, `$'op' read x`, `$"op" read x`) | Claude Code | Whether Claude Code's parser expands them cannot be checked offline, and the glob that would catch them refuses every brace block and quoted command word | R4, #815 |
| A redirect in front of the command word (`2>&1 env`) | Claude Code | Its rules are prefix rules on the command it parses, which cannot be checked offline; pi refuses it | Decision |
| An option between `git` and `credential fill` (`git -c x credential fill`) | Claude Code | `*git credential fill*` is a prefix glob; pi refuses it | Decision |
| The credential reads with an option before `auth` (`gh --hostname x auth token`), and for Claude Code the quoted command word too (`"gh" auth token`) | shared, Claude Code | A proposed follow-up; the reviewer's list refuses them (#815 7), and #815 9 closed the quoted word for the shared list | #815 7, #815 9 |
| The reviewer's quoted-path spellings of the commands the other lists refuse (`"/usr/bin/git"` and the like) | shared, Claude Code | No further round, by the maintainer's stopping rule of 2026-12-02 | #815 9 |
| A credential file read by a plain reader (`cat ~/.config/gh/hosts.yml`) | shared, reviewer, Claude Code | Neither list is a general credential guard; CLAUDE.md rule 3 is the rule | #815 7, #815 8 |
| Plain shell writes: a redirect, `sed -i`, `cp` | reviewer | A pattern cannot tell a path inside the worktree from the scratchpad; `reviewerReason` leaves them to the prompt | R5, #815 |
| A command assembled from a variable's value: `printf '%s' "$c" \| sh`, `a=it; g${a} push`, an alias whose `=` is built (`e==; alias g${e}git`, `alias g$'\075'git`), `hash -$'p' …` | reviewer | The pieces are words no pattern can join; a command named in the text is refused however it is run | #815, #815 6, #815 7 |
| `git fetch` (objects into `.git`, the remote-tracking refs), and `git fetch --prune` and `git remote update --prune` | reviewer | A review needs the branch; only a fetch into a named ref (`<src>:<dst>`) is refused | R4, #815 |
| gh api's quoted `\|` behind more than eight quoted strings or escapes, or with the write more than 512 characters after a quoted string followed by more than 120 unquoted characters | reviewer | The bound every scanner keeps, so its cost stays linear | #815 5, #815 6 |
| A quoted `\|` in front of the writes git's `[^\n;&\|]` scanners read: `git fetch --x='a\|b' origin a:b`, `git log --format='%h\|%s' --output=/tmp/x`, and before hash-object's `-w`, archive's `-o` and fsck's `--l…` | reviewer | Reading quoted strings there needs the brace scanner's shape in each pattern | #815 5, #815 6 |
| A quoted option word after the other git verbs: `git hash-object '-w' f`, `git archive '-o' x HEAD`, `git fsck '--lost-found'` | reviewer | Each writes into `.git` or a file, as a redirect would | #815 5, #815 6 |
| Other builtins that set a variable by a spliced name: `mapfile`, `readarray`, `getopts`, `let`, `declare -n r=HO""ME; r=/tmp`, `eval HO""ME=/tmp` | reviewer | Rated low by the final audit; the prompt's rule | #815 5, #815 6 |
| A splice behind more than eight quoted strings or escapes, behind a quoted string of more than 120 characters, or more than 120 characters after the last quoted string | reviewer | The splice pattern's bounds, kept for linear cost | #815 A3 |
| A `hash` cluster with more than sixteen letters, quotes or backslashes before its `p`, or a `p` written as an ANSI-C quote (the assembled-value row above) | reviewer | The bound keeps the scanner linear; the `$'…'` is the assembled-value case | #815 7 |
| A `BASH_CMDS` or `BASH_ALIASES` subscript over 512 characters inside `${…}` | reviewer | The lazy subscript stops at 512 to keep the scanner linear | #815 8 |

**Accepted false refusals** (refused although they write nothing a list guards; each is written another way to
pass, most often with the grep tool or by writing the word out):

| Form | Lists | Why it is accepted | Recorded |
|---|---|---|---|
| `declare -x FOO=bar`; a quoted argument that starts with, or holds after a separator, a printer word (`git commit -m "env"`, `git commit -m "x; env"`); a command that names `daemon.env`, `process.env`, `os.environ`, `ENVIRON` or a `/proc/...` path; the bare words `environ` and `ENV`; `$ENV`; `jq` followed by a word `env`; `make` with a quoted value holding `-p`; `credential fill` or `gh auth git-credential` in an argument | shared | A quote is a separator to the patterns, which is what refuses `bash -c 'env'` | Decision |
| A `systemctl` command with 512 characters after the word before the next `;`, `&` or `\|`, or 100 after a redirect | shared | The bound that made the patterns linear | R3 |
| A `sudo` command with 512 characters after the word on its line, 512 characters after `/etc/shift2eu`, and a segment whose `otelcol.env`, ` print-config`, ` credential fill` or `jq`-style ` env` stands 512 characters or more into it (a line, for `find`'s `-exec op`) | shared | The same bound | R3b |
| A brace expansion, an ANSI-C quote or a locale quote in a command word (`{a,b}x`, `x$'\t'y` as a command) | shared | The built word is what hides a printer's name | #815 |
| Text that mentions a gh token command with a quoted word (`grep -n '"gh" auth token' docs`, `echo "gh" auth status -ta`) | shared | The gh-token pattern reads quotes after its `gh` word | #815 9 |
| A `gh auth status` word that opens with one `-` and holds a `t` among its letters | shared, reviewer | pflag reads a cluster's `t` as the token flag | #815 8, #815 9 |
| `git tag` and `git stash` in every form (`git tag -l`, `git stash list`, `git-tag -l`) | reviewer | `git log --decorate` and `git describe` read the tags; a review needs neither | R2, R5, #815 |
| `git config --get-regexp <name> <regex>`, `git config get <name>`, a value beginning `-e`, `--un`, `--rem`, `--ren` or `--ed` after `git config`, and a quoted word of letters and dashes right after a git group verb (`git config -f 'file' --list`, `git bundle 'verify' f`) | reviewer | Each has the shape of a write the list refuses | R2, R4, #815, #815 6 |
| `git branch <name>` as a read, a short option or listing option followed by a pattern (`git branch -a 'fix/*'`, `git branch --merged main 'fix/*'`), and a listing with more than eight options | reviewer | The pattern reads as a new branch's name | R2, R4, R5, #815 |
| A refused command's text in a search or a quoted string: `git log --grep "git tag"`, `grep -n "git push" <file>`, `grep -rn "git push" docs`, `cat "notes/git push.txt"`, `echo "notes/git push"`, `echo "gh" 'x'`, a mention of the credential reads | reviewer | The space before the word starts a match, quoted or not | R2, R3, #815, #815 7, #815 8, #815 9 |
| `git checkout <ref> -- <path>`, `git notes show\|list`, `git submodule status`, a `git fetch` of a URL with a port or an SSH `host:path` URL | reviewer | Each shares its verb or its `:` with a write | R3 |
| A `git`, `gh` or `make` command with 512 characters in one segment, and a `git-`, `gh-` or `make-` word with 512 after it (`cat gh-pages-<512 characters>`) | reviewer | The bound that made the patterns linear | R3, R5 |
| A `git` or `gh` command with more than eight options before a verb | reviewer | No group repeat reads past eight | R3b |
| Text that names `git -c alias.<x>`, `git --config-env=alias.<x>`, `git fetch <a>:<b>`, `GIT_CONFIG_PARAMETERS=`, `GIT_CONFIG_COUNT=` or `GIT_CONFIG_KEY_<n>=` anywhere; `gh repo clone` | reviewer | They follow any git word or stand alone | R4 |
| Reads that a refused verb holds: `git bisect log` and `view`, `git maintenance --help` and `reference`, `git send-pack --dry-run`, `git replay --ref-action=print`, `git subtree split` without `--rejoin`, their dashed forms | reviewer | The verb is refused whole | R5, #815 |
| A quoted or escaped word, or quoted option value, before git's or gh's verb (`git -C "$W" log`, `git -c 'x=y' log`, `gh pr -R "o/r" view 1`); a quoted option or value starting with `-` after `gh api`; a word `--output` after `git log`, `show` or `diff` (`git log -- --output`); `git format-patch --stdout`; `gh release download`; `gh codespace list`; a `git`, `gh` or `make` command continued on a second line; a parameter expansion as the command word (`$EDITOR x`, `"$GO" test`) | reviewer | Bash removes quotes and joins lines before it reads the words | #815 |
| `git merge-tree --trivial-merge`, `git clone`, `git init`, `gh attestation download` wherever they write, and every `HOME=` and `XDG_CONFIG_HOME=` | reviewer | A write outside the worktree reads the same; a home elsewhere defines an alias | #815 A2 |
| A quote, backslash or `$` right after a letter, a digit or a `-` outside a quoted string on a `git` or `gh` segment (`git log -S'x'`, `git log -S"x"`, `git log --grep=a\.b`); a quoted third word of a gh group (`gh pr view "1"`); a backslash no `b` follows, a brace or a `$` after a `make` word, or a quote there that a letter or anything but a blank or the end follows (`make test GOFLAGS='-run x'`, `rg -n "make test\."`; narrowed by #1032); a bare `HOME`, `XDG_CONFIG_HOME`, `GH_CONFIG_DIR` or `GIT_CONFIG…` name, as text too | reviewer | Bash removes them before it reads the word, so a splice is read as the verb | #815 A3 |
| A `$` that opens a word on a `git` or `gh` segment (`git -C $W log`, `gh pr view $N`, `git diff $(git merge-base origin/main HEAD)`), a parameter in a double-quoted value, a `$` after a space in a single-quoted value; two backtick substitutions after a `git` or `gh` word; a brace expansion after the verb that is text, a double-quoted string holding a backslash before one, a quoted brace behind more than eight quoted strings; a splice before the `=` of an `export`, `readonly`, `declare`, `typeset`, `local` or `env` word (`local 'A=b'`); any `--l…` after `git fsck` | reviewer | The pattern does not tell a path or a number from a verb | #815 final |
| A name word of `printf -v` holding a quote, a backslash, a brace, a backtick or a `$` (`printf -v "$name" x`), any later word of `read` holding one (`read x "$y"`, `echo read 'x'`), and a gh api line with a quoted string followed by more than 120 unquoted characters and a write flag within 512 | reviewer | The name is spliced the same way; the bound keeps gh api's scanner linear | #815 5 |
| Any `alias` word followed by an `=` on its line, any `hash` with an option holding `p` on its line (text included), and a bare mention of `BASH_ALIASES` or `BASH_CMDS` (`declare -p BASH_ALIASES`, `grep BASH_CMDS f`) | reviewer | They read the definitions bash runs, through quotes | #815 6 |
| A line that names `BASH_CMDS[` or `BASH_ALIASES[` with an `=` up to 512 characters later (`echo "${BASH_CMDS[@]}"; x=1`) | reviewer | The lazy subscript reads up to 512 characters | #815 7 |
| A `gh auth status` line with more than 512 characters after `status` and no newline, `;`, `&` or `\|` | shared | The bound that made the status token pattern linear | #880 |

The one form this table leaves out on purpose is not a form: the shared gh-token pattern's cost, quadratic in
`gh auth status ` repeated and capped far below the bound at 32 KB (#815 9). Issue #830 also pinned the tab
forms of G3 below; see the amendment after this one. *Superseded by the 2026-12-05 amendment (issue #880)
below: the status token pattern is linear now, and its 512-character bound is the last row of the table above.*

- **The documented false refusals are rows now** (G1). `git tag -l`, `git send-pack --dry-run`,
  `git replay --ref-action=print`, `git branch -a 'fix/*'`, `git branch -l 'fix/*'` and
  `git branch --merged main 'fix/*'` are refused rows of the reviewer's table, so a later round that narrows
  one of those verbs sees what a review loses. Every refused and allowed table fails on a repeated row, and
  the shapes round 5 measured by hand are inputs of the 32 KB cost test.
- **git config's removals and edits** (G2). Refused: `git config` followed, anywhere in its segment, by
  `--unset`, `--unset-all`, `--remove-section` or `--rename-section` (read by the prefixes git accepts,
  `--un…`, `--rem…`, `--ren…`), `--edit` (`--ed…`) or a short group holding `e` (`-e`, `-le`), whatever comes
  before it (`--global`, `--local`, `--system`, `-f <file>`, `--file <file>`), and git 2.46's `git config edit`
  after up to eight option groups; git's dashed `git-config` reads the same. `git config unset`,
  `remove-section` and `rename-section` (git 2.46) were refused already, by the two-word shape of a value set.
  Allowed: `git config --get`, `--get-all`, `--get-regexp`, `--list`, `-l`, `git config list` and
  `git config get <name>`'s older form `--get <name>` (git 2.46's `get <name>` stays refused, as round 4
  says). A value that begins with `-e` or `--un` after `git config` is refused too.
- **`.git`'s writers** (G2). The verbs add `pack-refs`, `write-tree`, `commit-tree` and `update-server-info`,
  and `commit-graph … write` and `multi-pack-index … write` after up to eight option groups. `hash-object` is
  refused when `-w` follows it in its segment. `commit-graph verify`, `multi-pack-index verify`,
  `hash-object <file>` and `hash-object --stdin` stay allowed.
- **G4, closed for the reviewer** (each a refused row, its reads an allowed row):
  - *A quote or backslash in git's and gh's words up to the verb.* A new pattern refuses a `git` command
    whose first word after up to eight option groups (an option and its value, neither quoted), or the dashed
    program's name, holds a quote or a backslash: `git 'push'`, `git pu''sh`, `git \push`, `git '-C' x push`
    and `git -C "/tmp/a b" push`. A second does the same for gh's group word, the option groups after it and
    the verb: `gh 'auth' switch`, `gh pr 'merge' 1`, `gh pr -R "a b" merge 1`. For `gh api` the verb is `api`
    itself, so its own options are not read by it (`gh api -H 'Accept: …' <path>` stays allowed), and `gh api`
    refuses any quoted option instead (`gh api x '-f' a=b`, `gh api x "-X" POST`). Bash removes quotes and
    backslashes before it splits words, so every spelling of a verb with them is the verb; reading them as a
    refusal of their own, rather than spelling every split of every verb, is the one rule that holds for all of
    them. Quotes after the verb stay allowed: `git log --format='%h %s'`, `git log --grep 'x'`,
    `gh pr view 1 --json title --jq '.title'`.
  - *A backslash-newline.* A `git`, `gh` or `make` command whose line ends in a backslash-newline is refused
    (`git \<newline>push`, `make \<newline>vm-delete`): bash joins the lines before it reads the words, and a
    pattern that followed the join through every other pattern would double each of them.
  - *A built command word.* A new pattern refuses, at a command position (the start of a segment, after the
    keywords, redirects, assignments and wrappers the shared list's prefix reads), a word holding a brace
    expansion (`{` followed by `,` or `..` in the same word: `{git,} push`), an ANSI-C or locale quote
    (`$'\x67it' push`) or a bare parameter expansion (`$x push`, `${x} push`, `"$x" push`, and so
    `x=git; $x push`). None is a spelling the literal words reach, and each runs the command it names. A
    brace block (`{ git log; }`), an expansion or a quote in an argument (`echo {a,b}`, `ls {x,y}.go`,
    `printf $'a\n'`, `echo $"x"`, `echo $x`, `cd "$HOME"`) and an assignment (`IFS=$'\n' …`) stay allowed.
  - *git configuration from a file.* `-c` and `--config-env` refuse `include.` and `includeIf.` in any case
    beside `alias.`, and the environment pattern adds `GIT_CONFIG_GLOBAL=` and `GIT_CONFIG_SYSTEM=` anywhere
    (an `export` too): an included or named file defines an alias the reviewer's own `git log` runs.
  - *Working-tree writers.* `git format-patch` (every form, `--stdout` too), `git diff --output` (and the
    same option of `log`, `show`, `whatchanged`, `range-diff` and the `diff-*` plumbing), `git archive -o` or
    `--o…`, `git bundle create`, and through gh `download` (`gh run download`, and `gh release download`, the
    same write). `git archive --list`, `git bundle verify` and `gh run view --log` stay allowed.
  - *gh's agent tasks and codespaces.* `gh agent-task create` (and its aliases `agent-tasks`, `agent`,
    `agents`) is refused as the other groups' writes are; the whole `gh codespace` group, `gh cs` too, is
    refused, `list` included, by decision: no review reaches a codespace.
- **G4, closed for both roles** (the shared list). The same command-position pattern without the parameter
  form refuses a command word built by a brace expansion or written with ANSI-C or locale quoting, for any
  command: `{env,}`, `{printenv,}`, `$'en'v`, `$'\x65nv'`, `$'op' read x`, `$"op" read x`. It is not limited
  to the printers' names because the built word is what hides the name: `e{n,}v` and `{e..e}nv` are `env`
  too. The tester's commands stay allowed (`{ git log; }`, `echo {a,b}`, `printf $'a\n'`). The shared
  `reason` says so in one sentence.
- **Claude Code parity for the shared forms.** Claude Code's deny rules do not refuse these six forms, and no
  rule is added. Its rules are prefix globs matched against the command as Claude Code's own parser reads it,
  and whether that parser expands a brace or an ANSI-C quote in the command word cannot be checked offline
  (as for `2>&1 env` above). The glob that would reach them without that knowledge is a rule on the word's
  first characters (`Bash({*)`, `Bash($'*)`, `Bash($"*)`), which refuses every brace block and every
  quoted command word, the work included; this record writes no Claude rule that wide (as for `make *-p*`
  above), and the tester's tests pin no Claude row for them. The Consequences' sentence that neither list
  refuses `$'en'v`, `$'op' read x` and `$"op" read x` now holds for Claude Code alone.
- **Still open, and why** (each allowed for the reviewer, and the shared list's open forms as before):
  - plain shell writes, a redirect, `sed -i`, `cp`: the reviewer writes into its scratchpad, and a pattern
    cannot tell a path inside the worktree from one outside it (the worktree's path is the task's, a relative
    path depends on the shell's directory);
  - a program the reviewer writes and runs (a script, a Go test, a `-c core.pager=<file>`): the list reads the
    command, not what the program does. git settings that name a program belong here too: `core.pager`,
    `core.fsmonitor`, `core.sshCommand` and their like, set by `-c` or read from a repository's own config
    through `git -C <dir>` or `GIT_DIR=`, run a program the reviewer could have written on its next git read;
    the list refuses an alias and an included file, not every setting that names a program. So does
    `XDG_DATA_HOME=`: gh runs its extensions from `$XDG_DATA_HOME/gh/extensions`, so a directory the reviewer
    filled and named there is a program the reviewer wrote, run by its next gh command (the third round leaves
    it allowed). The variables that name a program to run are the same case: `GIT_PAGER`, `PAGER`,
    `GH_PAGER`, `GIT_EXTERNAL_DIFF`, `GIT_EXEC_PATH`, `PATH`, `BROWSER` and `GIT_SSH_COMMAND`, each set to a
    program or a directory the reviewer wrote, run that program on its next git or gh read;
  - a command whose text is assembled from a variable's value: `printf '%s' "$c" | sh`, `a=it; g${a} push`
    (still allowed after the final audit: the expansion follows a lone `g`, which is no git word, and the
    command-position pattern refuses only a word that is an expansion or starts with one). A command named in
    the text is refused however it is run, `eval "git push"`, `bash -c 'git push'` and `printf 'git push' | sh`
    by git's own patterns, and `eval "$cmd"`, `bash -c "$x"` and `x=git; $x push` by the command-position
    pattern's parameter branch (a parameter as a word `eval`, `bash -c` or the command word reads). What gets
    past is a value the list never sees: the pieces are words no pattern can join, and the joins are endless;
  - `git fetch` writes objects into `.git` and moves the remote-tracking refs, refspec or not: a review needs
    the branch, so the fetch stays allowed and the list refuses only a fetch into a named ref
    (`<src>:<dst>`).

  A pattern list cannot close every spelling of a command: it reads text, bash runs it. The list stays a
  second layer beside the reviewer's prompt, and `reviewerReason` says a command assembled from a variable's
  value is beyond any pattern list.
- **Accepted false refusals, added.** For the reviewer: a quoted or escaped word, or quoted option value,
  before git's or gh's verb (`git -C "$W" log`, `git -c 'x=y' log`, `gh pr -R "o/r" view 1`), and a bash
  line that names `git` or `gh` and then a quoted word as text (`echo "gh" 'x'`); a quoted option or value
  starting with `-` anywhere after `gh api`; a value beginning with `-e`, `--un`, `--rem`, `--ren` or `--ed`
  anywhere after `git config`; a word `--output` anywhere after `git log`, `show` or `diff`, a path's too
  (`git log -- --output`); `git format-patch --stdout`; `gh release download`; `gh codespace list`; a
  `git`, `gh` or `make` command continued on a second line; a parameter expansion as the command word
  (`$EDITOR x`, `"$GO" test`). For both roles: a brace expansion, an ANSI-C quote or a locale quote in a
  command word (`{a,b}x`, `x$'\t'y` as a command).
- **`reviewerReason`** names the config removals and the files they read, the `.git` and working-tree
  writers, `gh … download`, the agent task and the codespace group, the quoted, escaped, continued and built
  spellings, and that a command assembled from a variable's value is beyond any pattern list (the final
  audit's S1: `eval`, `bash -c` and a pipe into `sh` that name the command are refused).
- **The tab rules** (G3). The thirteen `.claude/settings.json` deny rules that repeated a space rule with a
  tab (`Bash(*systemctl*\t<verb>*)` for the user manager's verbs, and `preset\t`) are gone: Claude Code
  reads every tab in a rule and in the command as one space, so each refused nothing its sibling did not
  (`TestProjectClaudeSettingsDenyNoTabDuplicate`).
- **The auditor's second round** (rows in `pienvdenyreviewer_test.go` and `pienvdeny_test.go`). The reviewer's
  list adds:
  - *`.git`'s object writers.* The verbs add `mktree`, `mktag`, `unpack-objects`, `index-pack`, `pack-objects`,
    `prune-packed` and `merge-tree`, every form of it: since git 2.38 `git merge-tree a b` writes its result
    tree by default, so `--write-tree` is no mark of the write (`--trivial-merge` is refused with it, an
    accepted false refusal). `git rerere` is refused bare (it records resolutions) and with `forget`, `clear`
    or `gc`; `git fsck` is refused when `--lost-found` follows it in its segment. `git fsck`,
    `git rerere status`, `diff` and `remaining`, `git merge-base` and `git hash-object --stdin` stay allowed.
  - *Working-tree writers.* The verbs add `clone`, `init` and `unpack-file`, and gh's groups add
    `attestation`, whose `download` writes as `gh run download` does. `git clone`, `git init` and
    `gh attestation download` are refused wherever they would write (outside the worktree too): accepted false
    refusals, as `gh repo clone` is.
  - *A brace expansion in git's verb.* The quoted-word pattern also refuses a git verb word holding a brace
    expansion (`{` followed by `,` or `..` in the same word): `git {push,}` is `git push` to bash.
  - *git's configuration from the home directory.* The environment pattern adds `HOME` and
    `XDG_CONFIG_HOME` beside `GIT_CONFIG_GLOBAL` and `GIT_CONFIG_SYSTEM`, each with `=` or `+=`, anywhere in
    the command, an `export` and a quoted assignment too: git reads `~/.gitconfig` and
    `$XDG_CONFIG_HOME/git/config`, so a home the reviewer points elsewhere defines the alias its next
    `git log` runs. Every `HOME=` and `XDG_CONFIG_HOME=` is refused for the reviewer, an accepted false refusal.
  - *A path after an expansion stays a command word.* The command-position pattern's parameter branch now
    refuses only a bare expansion as the whole command word (`$x push`, `${x:-git} push`, `"${x}" push`,
    `$1 push`, `$@ push`) and a positional or braced expansion joined to more letters (`$1git push`,
    `${x}git push`). An expansion followed by a path (`$GOROOT/bin/go test ./...`, `"$GOROOT"/bin/go version`,
    `${GOROOT}/bin/go version`) is the agents' daily work and stays allowed; git's own patterns still refuse a
    git under such a path through their path prefix (`$x/git push`, `"$x"/git-push`, `${x}/git push` and
    `"$x"/git push`, each checked in Node against the reviewer's list).
- **The auditor's third round** (rows in `pienvdenyreviewer_test.go` and `pienvdeny_test.go`). Bash removes a
  quote, a backslash and an empty expansion before it splits the words, so a splice inside a word reaches a
  verb the list already refuses. The reviewer's list adds:
  - *A splice inside a git or gh word* (the auditor's M1 and M2). A new pattern reads a `git` or `gh` segment
    left to right, stepping over each quoted string (up to 120 characters) and each backslash escape as one
    unit, up to eight of them, and refuses a quote, a backslash or a `$` that directly follows a letter, a digit
    or a `-` outside a quoted string, and a `$` straight after the `git` or `gh` word itself: `git config
    --u''nset`, `--u\nset`, `--u${u}nset`, `e''dit`, `e\dit`, `-''w`, `-\w`, `--o''utput`, `w''rite`,
    `a''dd`, `ap''prove`, `git push${u}`, `git p${u}ush`, `git${u} push`. A quote that follows `=`, `:` or a
    space opens a value and stays allowed, and so does everything inside it: `git log --format='%h %s'`,
    `git log --grep 'x'`, `git show HEAD:'a b'`, `gh pr view 1 --json title --jq '.title'`,
    `gh api -H 'Accept: …' repos/…`. gh's quoted-word pattern also reads the word after the group's first
    word, so `gh repo deploy-key "add" k` is refused as `gh pr 'merge'` was.
  - *A splice in a make word.* A second pattern refuses a quote, a backslash, a brace or a `$` anywhere in
    the segment after `make`: `make v''m-delete`, `make v\m-delete`, `make ""vm-delete`, `make {vm-,}delete`,
    `make ${x}vm-delete`, `make $'vm'-delete`. `make check`, `make test-e2e`, `make -j4 check` and
    `make check 2>&1` stay allowed. (Narrowed by the issue #1032 amendment: a quote refuses there only when
    something other than a blank or the end of the command follows it, and a backslash only when no `b`
    follows it.)
  - *gh's default alias `co`* (M3). `co` is gh's own alias for `pr checkout`, so `gh co` is refused beside
    `gh codespace` and `gh cs`, whatever follows it (`gh co 1`, `gh co -R o/r 1`); `gh alias list` stays
    allowed.
  - *The configuration sources by name* (M4). A new pattern refuses the names `HOME`, `XDG_CONFIG_HOME`,
    `GH_CONFIG_DIR`, `GIT_CONFIG` and `GIT_CONFIG_PARAMETERS`, `_COUNT`, `_KEY_<n>`, `_VALUE_<n>`, `_GLOBAL`
    and `_SYSTEM` as a whole word anywhere in the command, unless a `$` or `${` reads it: `export`,
    `readonly`, `declare -x`, `env`, `printf -v`, `read`, `export HOME\=…` and `export HOME{,}=…` set the
    variable without the `name=` the round-4 pattern reads. `echo $HOME`, `cd "$HOME"`, `echo "${HOME}/x"`,
    `ls ~/x`, `MY_HOME=/tmp/x true` and `GIT_CONFIG_NOSYSTEM=1 git log` stay allowed. `GH_CONFIG_DIR` names
    the directory gh reads its aliases and its host's settings from.
  - *Empty quotes in front of a parameter command word* (L1). The command-position pattern steps over up to
    eight pairs of empty quotes before the expansion: `''$x push`, `""$x push`.
  - *More of git's writers* (L2). The verbs add `refs … migrate`, `backfill`, `multi-pack-index … repack`
    and `expire`, `bundle … unbundle`, `mailsplit` and `mailinfo`. `git refs verify`,
    `git multi-pack-index verify` and `git bundle verify` and `list-heads` stay allowed.

  The list stays a set of patterns over text: each round has found spellings the one before missed, and
  further spellings will be found. The splice pattern's bounds are open too: a splice behind more than eight
  quoted strings or escapes, behind a quoted string of more than 120 characters, or more than 120 characters
  after the last quoted string is not read by it (a segment past 512 characters is refused whole, as before).
- **Accepted false refusals, third round.** For the reviewer: any quote, backslash or `$` right after a
  letter, a digit or a `-` outside a quoted string on a `git` or `gh` segment (`git log -S'x'`, pinned as a
  refused row; `git log -S"x"`, `git log --grep=a\.b`, a double-quoted string holding an escaped quote); a
  quoted third word of a gh group (`gh pr view "1"`); any quote, backslash, brace or `$` in the segment after
  a `make` word, text included (`make test GOFLAGS='-run x'`, `grep -n "make check" Makefile`; the issue #1032
  amendment allows a quote that a blank or the end follows, so the `grep` is allowed since, and a `\b`); and every
  bare `HOME`, `XDG_CONFIG_HOME`, `GH_CONFIG_DIR` or `GIT_CONFIG…` name above, as text too
  (`grep -rn HOME docs`).
- **The final audit** (rows in `pienvdenyreviewer_test.go` and `pienvdeny_test.go`). The audit of the whole
  branch found expansions that reach a refused verb without a splice after a letter, and one wrong refusal:
  - *An expansion that opens a git or gh word* (H1). A new pattern refuses, on a `git` or `gh` segment, a word
    that opens with a `$` (a parameter, a `${…}` or a `$(…)`), bare or behind quotes, before the verb or after
    it: `git $x push`, `git ${x}push`, `git ${x:-push}`, `git $1push`, `git $(echo push)`, `gh pr ${x}merge 1`,
    `gh $(echo pr) merge 1`, `git hash-object ${x}-w x`, `gh api x ${x}-XPOST`. Bash expands each before it
    reads the words, so each is the write the list refuses in its plain spelling. The pattern does not tell a
    path or a number from a verb, so it refuses them too (accepted false refusals below).
  - *A backtick substitution* (H2). The same pattern refuses a pair of backticks after the `git` or `gh`
    word, in any word or straight after it: ``git pu`sh` ``, ``git `echo push` ``, ``gh pr `echo merge` 1``,
    ``gh api x -`f` a=b``, ``git`echo` push``. A command substitution that only holds the git command
    (``echo `git rev-parse HEAD` ``) stays allowed: its closing backtick is not followed by a second one.
  - *A brace expansion in any later word* (H3). A new pattern reads a `git` or `gh` segment from its command
    word, stepping over each single-quoted string, each double-quoted string without a backslash, each
    backslash escape and each `{` that opens no expansion as one unit (up to eight), and refuses a brace
    expansion (`{` followed by `,` or `..` in the same word) outside a quoted string: `gh pr {merge,1}`,
    `gh {pr,merge,1}`, `git config {--unset,x}`, `git hash-object {-w,x}`, `git diff {--output=x,}`,
    `gh api x {-XPOST,}`, and `git config ''{--unset,x}` with an empty quote in front. A brace inside a quoted
    string is text bash does not expand, and stays allowed: `--jq '{title,body}'`, `--format='{%h,%s}'`,
    `--jq '.[] | {n: .number}'`; so do `git log @{u}` and `HEAD@{1}`. Where it cannot follow the quoting it
    refuses instead of passing: a double-quoted string holding a backslash, an ANSI-C quote (`$'…'`), more than
    eight quoted strings or escapes before a brace expansion, and more than 120 unquoted characters after a
    quoted string followed by one (a segment past 512 characters is refused whole, as before).
  - *The `&&` read as a redirect* (M1, a bug fixed). The command-position prefix every shared printer pattern,
    the shared built-word pattern and the reviewer's command-position pattern begin with read a redirect as
    `[0-9]*[<>&]`, so the second `&` of a `&&` was a redirect and the command behind it was taken for its
    target: `true && echo {a,b}`, `true && printf $'a\n'`, `go build ./... && ls bin/{a,b}`,
    `cd /x && echo $HOME`, `true && echo "$x"` and `true && cd "$W"` were refused, for the tester too. The
    redirect branch now starts with `([0-9]*[<>]|&>)`: a bare `&` starts no redirect, `&>` does, and `2>&1`
    still reads as one. The change is made in every copy of the prefix, so the printers behind a `&&` are read
    at the command position, where they belong: `true && {env,}` and `true && $'env'` stay refused, and
    `true && echo env`, which the old reading refused as `env` behind a redirect, is allowed.
  - *A configuration name spliced in a variable command* (M2). A new pattern refuses a word of `export`,
    `readonly`, `declare`, `typeset`, `local` or `env` that holds a quote, a backslash, a brace, a backtick or
    a `$` before its `=`: `export HO""ME=/tmp`, `export HO''ME=/tmp`, `export HO\ME=/tmp`,
    `export HO{M,}E=/tmp`, `export XDG_CON""FIG_HOME=/tmp`, `env HO\ME=/tmp git log`, and the forms that
    take the name from a variable, `export HO${x}ME=/tmp` and `export $x=/tmp`. Bash removes or expands each
    before the builtin reads the name, and no name is ever spelled that way in a review. `typeset -x HOME=/tmp`
    and `local HOME=/tmp` were refused already, by the bare-name pattern. `printf -v` and `read` take the name
    as a word of its own and were left open to the same splice here; issue #815's fifth round closed them
    (below, *A configuration name spliced with no `=`*).
  - *git fsck's abbreviated option* (L1). `git fsck` is refused when `--l` follows it in its segment, so
    `--lo`, `--los` and `--l`, which git reads as `--lost-found`, are refused with it.
- **Accepted false refusals, final audit.** For the reviewer: a `$` that opens a word on a `git` or `gh`
  segment, so a path, a number or a base held in a variable (`git -C $W log`, `gh pr view $N`,
  `git diff $(git merge-base origin/main HEAD)`), a parameter inside a double-quoted value
  (`git log --format="%h $x"`, which bash expands too) and a `$` after a space inside a single-quoted value;
  two backtick substitutions on one line after a `git` or `gh` word; a brace expansion after the verb that is
  text (`git log --grep x {a,b}`), a double-quoted string holding a backslash before a brace expansion, and a
  quoted brace behind more than eight quoted strings; a quote, a backslash, a brace, a backtick or a `$`
  before the `=` of a word of `export`, `readonly`, `declare`, `typeset`, `local` or `env`
  (`local 'A=b'`); and any `--l…` after `git fsck`. `git log -S"x"` stays refused, like `git log -S'x'`; a
  follow-up may narrow the splice pattern for a quote after `-S` or `-G`. Each of these writes the path,
  number, format or word out to pass, which a review can always do.
- **Issue #815's fifth round** (the final audit's holes, rows in `pienvdenyreviewer_test.go`). Three forms the patterns above
  let through:
  - *A `|` inside a quoted jq program in front of gh api's write.* gh api's pattern reads its segment as
    `[^\n;&|]`, so the pipe inside `--jq '.[] | .a'` ended the segment and the write flags after it were never
    read: `gh api x --jq '|' -XPOST`, `gh api x --jq '.[] | .a' -X POST`, `gh api x --jq '|' -f a=b`,
    `gh api x --jq ".a|.b" --method POST` and `gh api x -q '.a | .b' -F a=b` were allowed. A new pattern
    reads gh api's segment as the brace scanner reads git's and gh's: unquoted runs, each single-quoted
    string, each double-quoted string without a backslash and each backslash escape as one unit, up to eight
    of them, and refuses the same write flags after them. More than 120 unquoted characters after a quoted
    string refuse any write flag later on the line (within 512 characters), as the brace scanner does. The
    reads with a quoted pipe and no write behind it stay allowed (`gh api x --jq '.[] | .number'`,
    `gh api repos/o/r/pulls --jq '.[] | select(.draft) | .number'`). The old pattern stays as it is, so a
    write with no quoted pipe in front of it is refused behind any number of quoted strings, as before. A
    double-quoted string holding a backslash on a gh line was refused already, by the brace scanner.
  - *A quoted option word after git's verb.* Bash removes the quotes before git reads the word, so
    `git diff '--output=/tmp/x'`, `git diff "--output=/tmp/x"` and `git log '--output' /tmp/x` write the
    file. The `--output` branch of the git pattern now takes quotes and backslashes in front of `--output`
    and behind it (`--output-indicator-new=x` stays allowed). A quote inside the word (`--out''put`) was
    refused already, by the splice pattern.
  - *A configuration name spliced with no `=`.* `printf -v` and `read` take the name as a word of its own, so
    `printf -v HO""ME /tmp`, `read HO""ME` and `read -r HO\ME` set `HOME` with no `name=` text. A new
    pattern refuses a name word of `printf -v`, and of `read`, holding a quote, a backslash, a brace, a
    backtick or a `$`. It reads `read`'s options (`-e`, `-r`, `-s`, `--`, and `-d`, `-i`, `-n`, `-N`, `-p`,
    `-t` and `-u` with their value, quoted or not), so a quoted value stays allowed (`read -r -d '' line`,
    `read -p 'a b: ' x`); `-a`'s value is a name too, so `read -a HO""ME` is refused.
  - `reviewerReason` names `printf -v "$name" x` and `read x "$y"` as accepted false refusals.
  - *Still open after issue #815's fifth round* (allowed for the reviewer, no row; a later round needs a row
    for each; the sixth round's list below carries every one of them):
    - gh api's quoted pipe behind more than eight quoted strings or escapes
      (`gh api x 'a' 'b' 'c' 'd' 'e' 'f' 'g' 'h' '|' -XPOST`), or with the write more than 512 characters
      after a quoted string followed by more than 120 unquoted characters: the eight-quoted-strings bound
      the brace scanner has, kept.
    - The same cut in the other patterns that read a segment as `[^\n;&|]`: a quoted `|` in front of git's
      `--output` (`git log --format='%h|%s' --output=/tmp/x`), of a fetch's refspec
      (`git fetch --x='a|b' origin a:b`), and of hash-object's `-w`, archive's `-o` and fsck's `--l…`.
    - A quoted option word after the other git verbs the pattern reads an option of: `git hash-object '-w' f`,
      `git archive '-o' x HEAD`, `git fsck '--lost-found'`.
    - Other builtins that set a variable named by a word: `mapfile` and `readarray` (`mapfile HO""ME`,
      `readarray -t HO\ME`), `getopts` (`getopts a HO""ME`), `let` (`let HO""ME=1`), a name reference whose
      target is spliced (`declare -n r=HO""ME; r=/tmp`: the splice is after the `=`), and `eval`, which
      removes the quotes and runs the result (`eval HO""ME=/tmp`).
- **Accepted false refusals, issue #815's fifth round.** For the reviewer: a name word of `printf -v` holding a quote, a
  backslash, a brace, a backtick or a `$` (`printf -v "$name" x`), and any later word of a `read` holding one
  (`read x "$y"`, and a word `read` followed by a quoted one in text, `echo read 'x'`); a gh api line with a
  quoted string followed by more than 120 unquoted characters and then a write flag anywhere within 512
  characters, a pipe's command included (`gh api x --jq '.a' <120 characters> | grep -f p`). Each writes the
  name or the line out to pass.
- **Issue #815's sixth round** (the final audit's H1, M1 to M3 and L1, and the reviewer's alias finding; rows
  in `pienvdenyreviewer_test.go`). The reviewer's list now also refuses:
  - *gh 2.106's built-in aliases* (H1), taken from each group's `--help` ALIASES. The pull request and issue
    pattern's verbs add `new` (`gh pr new`, `gh issue new`) and `co` (`gh pr co 5`, `gh pr -R o/r co 5`); the
    group pattern's verbs add `new` (`gh release new`, `gh repo new`, `gh gist new`, `gh repo autolink new`)
    and `uninstall` (`gh ext uninstall`, `gh extension uninstall`), and the group lists of the group pattern
    and of the eight-option pattern add `extensions` beside `extension` and `ext`.
  - *`gh skill`* (M1): `skill` and `skills` join the group list, and the verbs add `publish` and `update`
    (`install` and `add` were there). A skill is code gh installs into the reviewer's home and runs on its
    next gh command. `gh skill list` stays allowed.
  - *`gh copilot`* (M2), the whole group beside `codespace`, `cs` and `co`: it starts another agent with its
    own shell and tools, which this list does not hold, so its `suggest` and `explain` reads go with it.
  - *A quoted or escaped subcommand word after a git group verb* (M3). After `worktree`, `remote`, `reflog`,
    `refs`, `credential`, `commit-graph`, `multi-pack-index`, `bundle` or `config` and up to eight option
    groups, a word made of letters and dashes that holds a quote or a backslash is refused
    (`git worktree 'add' -b evil ../p`, `git remote "add" x y`, `git remote 'set-url' …`,
    `git worktree \add x`, `git config 'edit'`, `git worktree 'ad'd x`): bash removes the quotes and the
    backslash before git reads the subcommand. The word is read as up to eight runs of quotes each followed by
    letters, so a run of quotes splits one way only. The plain reads stay allowed (`git remote -v`,
    `git remote get-url origin`, `git reflog show`, `git refs verify`, `git worktree list`), and so do a
    quoted name with a dot or a slash after them (`git config --get 'user.name'`, `git remote get-url
    'origin'`, whose quoted word is not the subcommand).
  - *Discussions and event subscriptions* (L1): `discussion` joins `pr` and `issue` in the pull request
    pattern and in the eight-option pattern, so `create`, `comment` and `edit` are refused, and
    `event … subscription` (after up to eight option groups) joins the group pattern for `create` and
    `delete`. `gh discussion list` stays allowed.
  - *A shell alias or hash entry* (the reviewer's finding). Two new patterns: `alias` followed by an `=` on
    its line (`alias g=git; g push`, `alias g='git push'; g`, `builtin alias g=git`, `\alias g=git`), and
    `hash` followed by an option group holding `p` (`hash -p /usr/bin/git g; g push`), each word read through
    quotes and backslashes. Their leading class leaves out quotes and backslashes, so a run of quotes is read
    from its first character only. A bare `alias`, `alias -p`, a bare `hash`, `type git` and `command -v git`
    stay allowed.
  - *`gh at`* (the auditor's audit of round 6): `at`, gh's built-in alias of `attestation`, joins
    `attestation` in the group lists of the group pattern and of the eight-option pattern, so
    `gh at download x`, which writes the bundle into the working directory, is refused as
    `gh attestation download` is. `gh at verify` stays allowed.
  - *The shell's name tables written as arrays* (the auditor's audit of round 6). One new pattern refuses the
    names `BASH_ALIASES` and `BASH_CMDS` written as a bare word, not read as `$NAME` or `${NAME…}`
    (`BASH_ALIASES[g]=git; g push`, `BASH_CMDS[g]=/usr/bin/git; g push`, `BASH_CMDS+=([g]=/usr/bin/git)`,
    and so `declare`, `printf -v`, `read -a` and `mapfile` of either), and either name followed by an
    optional subscript and `=`, `+=` or `:=`, inside `${…}` too (`${BASH_CMDS[g]=/usr/bin/git}` assigns
    when the element is unset). bash runs `alias` from the first table and `hash -p` from the second, so
    each assignment is the definition the alias and hash patterns refuse. `echo "${BASH_ALIASES[@]}"` and
    `echo $BASH_CMDS` stay allowed. The pattern is the bare-name rule of `HOME` and the git config names,
    beside a subscript scanner bounded at 512 characters. Measured at 32 KiB, both lists, Node 26.13.1, the
    most of three runs: `git ` 178 ms (still the slowest), `gh at ` 81 ms, `${BASH_CMDS[` 9 ms,
    `BASH_ALIASES[` 3 ms; `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` passes with the bound
    unchanged. *Superseded as a bound by the 2026-12-11 amendment (issue #939) below.*
  - `reviewerReason` names each of these, and the sixth round's accepted false refusals below.
  - *Accepted false refusals, sixth round.* For the reviewer: a quoted word of letters and dashes right after
    one of those git group verbs and its options, even a value or a read (`git config -f 'file' --list`,
    `git config --get-regexp 'alias'`, `git bundle 'verify' f`); any `alias` word followed by an `=` on its
    line, text included (`grep -n 'alias x=' f`); and any `hash` followed by an option holding `p` on its
    line, text included (`grep -n 'hash -p' docs`). Each writes the word out, or uses the grep tool, to pass.
  - *Measured at the limit, sixth round.* Every input of
    `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` (69) passes with the bound unchanged, and
    the inputs this round's patterns read were measured by hand, both lists, Node 26.13.1: `git ` 114 ms,
    `git ${` 112 ms, `gh pr {` 101 ms, `git "` 87 ms, `git '` 87 ms, `gh pr ` 73 ms, `git worktree '` 67 ms,
    `gh skill ` 50 ms, `gh event ` 49 ms, single quotes 48 ms, `gh copilot ` 46 ms, `gh discussion ` 33 ms,
    `gh extensions ` 33 ms, `hash ` 9 ms, `alias ` 7 ms, `\alias ` 6 ms. The brace pattern, unchanged,
    is still the costliest (62 ms of `git `); the two new patterns cost at most 8 ms (`hash ` and `alias `
    repeated), the widened git, gh and eight-option patterns at most 2 ms on any input (`git -c `). A first draft of the alias and hash patterns let a quote
    open their match and took 1.4 s on a line of single quotes; their leading class now leaves quotes out.
    The slowest input is about a ninth of the 1000 ms bound; no group repeat exceeds eight. *Superseded as a
    bound by the 2026-12-11 amendment (issue #939) below; the figures stay as measured.*
  - *Still open after issue #815's sixth round* (allowed for the reviewer, no row; each is rated low by the
    final audit because it writes no ref, pull request or VM state, or needs a spelling no review uses, and
    keeping it unmade is the prompt's rule; the general list above, *Still open, and why*, holds too: plain
    shell writes, a program the reviewer writes and runs, a command assembled from a variable's value and
    `git fetch`, and so does the Claude Code parity gap, *Claude Code parity for the shared forms*):
    - gh api's quoted `|` behind more than eight quoted strings or escapes
      (`gh api x 'a' 'b' 'c' 'd' 'e' 'f' 'g' 'h' '|' -XPOST`), or with the write more than 512 characters
      after a quoted string followed by more than 120 unquoted characters: the bound every scanner here
      keeps, so its cost stays linear.
    - An alias whose `=` is not literal text (`e==; alias g${e}git`, `alias g$'\075'git`): bash builds the
      `name=value` word from an expansion the alias pattern never sees, beside a command assembled from a
      variable's value. A non-interactive `bash -c` expands no alias unless an earlier line ran
      `shopt -s expand_aliases`, so a one-line `alias …; g push` defines a name it does not run.
    - The quoted-`|` cut in git's `[^\n;&|]` scanners: `git fetch --x='a|b' origin a:b`,
      `git log --format='%h|%s' --output=/tmp/x`, and the same in front of hash-object's `-w`, archive's `-o`
      and fsck's `--l…`; reading quoted strings there would need the brace scanner's shape in each of them.
    - Quoted option words after the other git verbs: `git hash-object '-w' f`, `git archive '-o' x HEAD`,
      `git fsck '--lost-found'`; each writes into `.git` or a file, as a redirect would.
    - Other builtins that set a variable by a spliced name: `mapfile`, `readarray`, `getopts`, `let`,
      `declare -n` (`declare -n r=HO""ME; r=/tmp`) and `eval HO""ME=/tmp`.
    - `enable -f`, which loads a builtin from a shared object the reviewer must first write (the open form
      of a program the reviewer writes and runs), and `gh extension exec`, which runs an extension the
      reviewer must first install, which the group pattern refuses. (`gh at download` and the
      `BASH_ALIASES` and `BASH_CMDS` assignments, still open in the sixth round as first written, are closed
      by its follow-up above.)
  - *Accepted false refusals, the sixth round's follow-up.* Any bare mention of `BASH_ALIASES` or
    `BASH_CMDS`, text and reads included (`declare -p BASH_ALIASES`, `grep BASH_CMDS f`,
    `echo ${!BASH_ALIASES[@]}`). Each reads the table as `"${BASH_ALIASES[@]}"`, or uses the grep tool, to
    pass.
- **Issue #815's seventh round** (the last audit's L1 and L3 and the last review's credential reads; rows in
  `pienvdenyreviewer_test.go`). The reviewer's list now also refuses:
  - *A quote inside `hash`'s option cluster* (L1): `hash -r"p" /usr/bin/git g; g push`, `hash -"r"p …` and
    `hash -d"p" …`. bash removes the quotes before `hash` reads the cluster, so each is the `hash -p` entry
    the sixth round refuses. The cluster after the dash is now read as up to sixteen letters, quotes and
    backslashes before the `p` (it was quotes, then letters), so a quote between letters no longer ends it.
  - *A `]` inside a `BASH_CMDS` or `BASH_ALIASES` subscript* (L3): `: ${BASH_CMDS["]"]=/usr/bin/git}; "]" push`.
    bash reads the quoted `]` as part of the subscript, which the sixth round's scanner ended at the first
    `]`. The subscript is now any text up to 512 characters, read lazily, before `=`, `+=` or `:=`.
  - *The credential reads* (the last review's finding): `gh auth token` (with options, `-h github.com`),
    `gh auth git-credential get` and `git credential fill`, also behind a pipe
    (`printf 'protocol=https\nhost=github.com\n\n' | git credential fill`). They print the agents' App
    token, which a review never needs. A new pattern reads them as the group pattern reads gh's and git's
    words: through quotes and backslashes in the command word, behind a path and behind up to eight option
    groups before and after `auth` or `credential` (`"gh" auth token`, `gh --hostname x auth token`,
    `git -c a=b credential fill`); a quoted `token` or `fill` was refused already, by the splice pattern.
    `gh auth status` stays allowed. The shared list (the tester's too) and Claude Code's deny rules already
    refuse the plain spellings (`\bgh auth token`, `git … credential fill`, `gh auth git-credential`; this
    record's Decision, gh's token printers and the credential helpers), but not the quoted command word or an option before `auth`
    (`"gh" auth token`, `gh --hostname x auth token`); refusing those for the tester and for Claude Code is a
    proposed follow-up. Neither list was ever a general credential guard: reading a key or token file
    (`cat` of it, `cat ~/.config/gh/hosts.yml`, which holds gh's token when gh keeps it in a file, included)
    is the prompt's rule, CLAUDE.md rule 3.
  - `reviewerReason` names the three refusals, and the text false refusal of `hash … -p` beside the alias one.
  - *Accepted false refusals, seventh round.* For the reviewer: a line that names `BASH_CMDS[` or
    `BASH_ALIASES[` and has an `=` up to 512 characters later, a read included
    (`echo "${BASH_CMDS[@]}"; x=1`); and a text mention of the credential reads (`grep -n 'git credential
    fill' docs`, as the shared list already refuses). Each splits the line, or uses the grep tool, to pass.
  - *Measured at the limit, seventh round.* Every input of
    `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` (86, 17 of them this round's shapes) passes
    with the bound unchanged, and the inputs this round's patterns read were measured by hand, both lists,
    Node 26.13.1, the most of three runs at load average 4.4: `git ` 142 ms (still the slowest, about a
    seventh of the 1000 ms bound), `git {` 138 ms, `gh pr {` 108 ms, `gh at ` 103 ms, `git worktree '`
    74 ms, `git config '` 74 ms, `gh auth ` 65 ms, `gh auth -h x ` 38 ms, `git credential ` 35 ms,
    `git credential -x ` 29 ms, `git -c x credential ` 27 ms, `hash ` 10 ms, `${BASH_CMDS[` 8 ms,
    `BASH_CMDS["]"` 6 ms, `hash -"r` 6 ms. The three patterns this round changes or adds cost at most 8 ms
    on any of them (`hash ` repeated); no group repeat exceeds eight. *Superseded as a bound by the 2026-12-11
    amendment (issue #939) below; the figures stay as measured.*
  - *Still open after issue #815's seventh round* (allowed for the reviewer, no row; the sixth round's list
    above holds as written):
    - A `hash` cluster with more than sixteen letters, quotes or backslashes before its `p`
      (`hash -rrrrrrrrrrrrrrrrrp /usr/bin/git g`), or a `p` written as an ANSI-C quote (`hash -$'p' …`):
      the bound keeps the scanner linear, and the `$'…'` is the assembled-value case.
    - The credential reads' quoted and optioned spellings for the tester and Claude Code (above).
- **Issue #815's eighth round** (the last audit's M1 and M2; rows in `pienvdenyreviewer_test.go`). The
  reviewer's list now also refuses:
  - *A fully quoted path as the command word* (M1, older than this branch; the seventh round's credential
    pattern copied it): `"/usr/bin/git" push`, `'/usr/bin/git' push`, `"/usr/bin/"git push`,
    `"/usr/bin/gh" pr merge 1`, `'/usr/bin/gh' auth token`, `"/usr/lib/git-core/git-push"` and
    `"/usr/bin/make" vm-delete`. bash removes the quotes before it reads the word, so each is the unquoted
    path's command. The path prefix every reviewer pattern shares (git's, gh's and make's, seventeen of them)
    read a path of characters other than quotes and backslashes with at most one quote before its last `/`, so
    it refused `/usr/bin/"gh" auth token` and missed a quote before the path or around a directory. It now
    reads any run of characters other than whitespace and `;&|()<>`, a backtick, `{`, `=` or `$` up to a `/`:
    `([^\s;&|()<>`{=$]*/)?` for `([^\s;&|()<>`'"\\{=$]*['"]?/)?`. That is wider than the audit's proposal
    (quotes and backslashes in front of the path only): a quote or backslash anywhere in it,
    `/usr/"bin"/git push` and `/u\sr/bin/git push`, is the same word to bash and is refused too. The prefix
    stays one starred class before one `/`, as linear as it was. `"/usr/bin/git" log` and
    `'/usr/bin/gh' pr view 1` stay allowed: the quote after the command word ends no pattern that refuses a
    quote in the words up to the verb, since those read the words after the command word.
  - *gh's status token flag* (M2): `gh auth status -t` and `--show-token` print the App token `gh auth token`
    prints. The credential pattern's gh branch now also reads `status`, then up to 512 characters, then a
    `-t` cluster or `--show-token` after a blank: `"gh" auth status -t`, `g\h auth status --show-token`,
    `gh auth status -h github.com --show-token`, `gh auth status -ht github.com`. `gh auth status` and
    `gh auth status -h github.com` stay allowed.
  - `reviewerReason` names the quoted path, the status token flag, and says that `gh auth status` without
    `-t` or `--show-token` is fine.
  - *Accepted false refusals, eighth round.* For the reviewer: a quoted string that holds a path ending in a
    `git`, `gh` or `make` word followed by a verb the list refuses (`echo "notes/git push"`), as the bare
    spelling's text was already refused; and any later word of a `gh auth status` line that opens with
    `-` and ends its letters in `t` (`gh auth status -h x | grep -t` is cut at the pipe and stays allowed;
    `gh auth status -h host-t` is not a blank-led flag and stays allowed too).
  - *Measured at the limit, eighth round.* Every input of
    `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` (89, 3 of them this round's shapes) passes with
    the bound unchanged. By hand, both lists, Node 26.13.1, the most of three runs at load average 9.8 (a
    busy machine: the seventh round's figures were taken at 4.4, and the list before this round measured
    the same or slower under the same load): `git ` 401 ms (still the slowest, under half the 1000 ms bound),
    `gh pr {` 323 ms, `gh auth ` 292 ms, `git {` 291 ms, `gh auth status -` 262 ms,
    `gh auth status -h x ` 205 ms, `gh auth status ` 144 ms, `make ` 140 ms, `"/usr/bin/git" ` 102 ms,
    `"/` 78 ms, `"/usr/bin/make" ` 31 ms, `"/usr/bin/" ` 27 ms, `'/usr/` 23 ms, `\/` 12 ms. The credential
    pattern costs at most 30 ms on any of them (`gh auth status ` repeated); no group repeat exceeds eight.
    *Superseded as a bound by the 2026-12-11 amendment (issue #939) below; the figures stay as measured.*
  - *Still open after issue #815's eighth round* (allowed for the reviewer, no row; the sixth and seventh
    rounds' lists above hold as written; both rated low by the last audit):
    - A `BASH_CMDS` or `BASH_ALIASES` subscript over 512 characters inside `${…}`
      (`: ${BASH_CMDS[<513 characters>]=/usr/bin/git}`): the seventh round's lazy subscript stops at 512
      to keep the scanner linear, and the bare-mention refusal leaves a name led by `${` alone.
    - A credential file read by a plain reader, `cat ~/.config/gh/hosts.yml` (gh's token when gh keeps it
      in a file): neither list is a general credential guard (the seventh round, above); CLAUDE.md rule 3 is
      the rule.
- **Issue #815's ninth round** (the round 8 audit's M1 and M2; rows in `pienvdeny_test.go` and
  `pienvdenyreviewer_test.go`). The branch's last fix round, by the maintainer's decision of 2026-12-02. Both lists
  now also refuse:
  - *gh's status token flag anywhere in a cluster* (M1): `gh auth status -th github.com`, `gh auth status -ta`,
    `gh auth status -tah github.com` and `"/usr/bin/gh" auth status -th github.com`. pflag reads `-th` as `-t`
    and `-h`, so the token flag need not end the cluster. The reviewer's credential pattern and the shared
    list's gh-token pattern read `-[A-Za-z]*t[A-Za-z]*` for `-[A-Za-z]*t\b` after a blank: the first character
    after the `-` is a letter, so `--hostname` is no cluster. The shared pattern also reads quotes and
    backslashes after its `gh` word (`\bgh['"\\]*`), so a quoted path ending in `gh` is its word too; it now
    also refuses, for the tester, text that mentions such a command, `grep -n '"gh" auth token' docs` and
    `echo "gh" auth status -ta` (the reviewer refused them already): the documented text-false-refusal class
    (search with the grep tool). `gh auth status`, `gh auth status -h github.com` and `gh auth status -h host-t` stay allowed.
  - *A quoted wrapper path that takes an option or a number* (M2, shared list, both roles): `"/bin/bash" -c env`,
    `"/usr/bin/timeout" 5 set`, `"/usr/bin/xargs" -a f set` and `"/usr/bin/sudo" -u x env`. The wrapper run's
    path prefix read no quote, so a quoted wrapper was refused only when the command it ran came straight after
    it. Every command-position pattern (eleven in the shared list, its indices 0 to 7, 39, 48 and 56, and one in the
    reviewer's, the command-word-is-a-parameter pattern at reviewerPatterns 12 that shares their prefix) now reads, before its run of up to six wrappers, one optional wrapper that
    opens with a quote or a backslash: `['"\\]`, the old path prefix, an optional quote, the wrapper's name, an
    optional quote, and the run's own option group. The shared list's pattern 49, the long-line `find -exec`
    catch-all, has no command-position anchor and was left out on purpose (the open quoted-wrapper-after-`find -exec`
    entry below). The audit proposed widening the run's prefix itself (quotes
    in the path, `['"\\]*` around the name); measured, that made each quote of a line a place where any wrapper
    could start or be an option's value, and `"bash" -c ` repeated to 32 KB took 61 s in one pattern
    (`"/bin/bash" -c ` 2.3 s): the quoted wrapper is read once, first, and the run stays as it was.
    `"/bin/bash" -c 'echo ok'` and `"/usr/bin/timeout" 5 go test ./...` stay allowed.
  - The shared `reason` names the quoted wrapper and the status token flags (after the ninth round's review, it
    promises the quoted wrapper only as the first word of a command: not after another wrapper, not after
    `find -exec`, not with an escaped blank); `reviewerReason` says the `t` is read
    anywhere in a single-dash cluster.
  - *Measured at the limit, ninth round.* Every input of `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes`
    passes with the bound unchanged. By hand, both lists, Node 26.13.1, the most of three runs at load average
    0.4 to 2.1 on 8 CPUs: `git ` 118 ms (still the slowest, about an eighth of the 1000 ms bound), `gh auth status `
    80 ms (the shared gh-token pattern 46 ms of it), `gh auth ` 59 ms, `"` 43 ms, single quotes 43 ms,
    `"/bin/bash" -c ` 37 ms, `'"\` 29 ms, `gh auth status -th ` 24 ms, `sudo ` 20 ms, `"bash" -c ` 18 ms,
    `"/usr/bin/sudo" -u x ` 12 ms, `"/usr/bin/timeout" 5 ` 9 ms, `"/usr/bin/xargs" -a f ` 8 ms. No group repeat
    exceeds eight. *Superseded as a bound by the 2026-12-11 amendment (issue #939) below; the figures stay as
    measured.*
  - *Still open after issue #815's ninth round*: no further fix round (the maintainer's stopping rule, 2026-12-02:
    a regex deny list never reaches zero gaps). The sixth, seventh and eighth rounds' lists above hold as written.
    - L1, brace-built commands such as `{/usr/bin/git,push}`: refused by the brace patterns, no gap; noted only.
    - L2, accepted false refusals for the reviewer: `cat "notes/git push.txt"` and `grep -rn "git push" docs`
      (refused before this round as well).
    - The tester's list and Claude Code's deny rules lack the reviewer's quoted-path spellings (`"/usr/bin/git"`
      and the like) for the commands they refuse.
    - A quoted wrapper inside the run, after a first one (`sudo "/bin/bash" -c env`), a quote inside the
      wrapper's path with none before it (`/usr/bin/"bash" -c env`), a quoted `flock` or `chroot`, and a quoted
      wrapper after `find -exec`: the quoted wrapper is read only first, to keep the patterns linear. The
      ninth round's audit (L1) adds `"/usr/bin/timeout" 5 "/bin/bash" -c env` and `timeout 5 "/bin/bash" -c env`
      to this entry; `"/usr/bin/sudo" -u x -g y -E -H -n env` belongs to the open entry of more than four
      options on one wrapper (the bounded repeats, under the decision's consequences above).
    - A quoted wrapper path whose following blank or whose slashes are backslash-escaped (`"/bin/bash"\ -c env`,
      `"/bin/bash"\<tab>-c env`, `\/bin\/bash -c env`; the ninth round's review): the same first-word limit.
    - The shared gh-token pattern (patterns 43) is quadratic in `gh auth status ` repeated (the ninth round's
      audit, L2, a cost older than the round): `status[^\n;&|]*[ \t]` rescans to the line's end, about 4, 13, 52
      and 201 ms at 8, 16, 32 and 64 KB, the same before and after the round; `gh" auth status -h h ` repeated now
      reaches the same curve (37 ms at 32 KB). maxCommandLength (32 KB) caps it far below the 1000 ms bound. A
      later fix could bound the run to `{0,512}` as reviewerPatterns 24 does; recorded, not fixed.
      *Superseded by the 2026-12-05 amendment (issue #880) below: the run is bounded to `{0,512}`, a longer
      segment is refused whole, and the pattern is linear.*
- **Measured at the limit, issue #815's fifth round.** The inputs of `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes`
  pass, and twenty-five shapes measured by hand, both lists, Node 26.13.1, the most of three runs at load
  average 4.5 on 8 CPUs: `git {` 150 ms, `git ` 117 ms, `git ${` 113 ms, `gh pr {` 105 ms, `gh api ` 100 ms
  (the new gh api pattern 28 ms of it), `git '` 90 ms, `git "` 88 ms, `gh api '` 86 ms, `gh api x "` 81 ms,
  `gh api x '' ` 76 ms, `gh co ` 73 ms, `gh api x \` 69 ms, `git diff "--output=` 68 ms, `gh api x "|" `
  66 ms, `gh api x '|' ` 64 ms, `git log '--output' ` 41 ms, every other input 11 ms or less (`read -d '' `
  11 ms, `read -p ` 4 ms, `read ` 3 ms, `printf -v ` 2 ms). The three patterns this round changes or adds
  cost at most 28 ms on any of them; the slowest input is still about a seventh of the 1000 ms bound. No
  group repeat exceeds eight, and no repeat inside a repeated group exceeds 120. *Superseded as a bound by the
  2026-12-11 amendment (issue #939) below; the figures stay as measured.*
- **Measured at the limit, final audit.** Every input of
  `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` (69) and twelve shapes the final audit's patterns
  read, both lists, Node 26.13.1, the most of three runs at load average 0.3 to 2.6 on 8 CPUs: `git {`
  133 ms (the brace pattern 80 ms of it), `git ` 117 ms, `git ${` 112 ms, `gh pr {` 103 ms, `git @{u} `
  93 ms, `git $` 89 ms, `git "` 87 ms, `git '` 87 ms, `git x ` 79 ms, `git a ` 78 ms, `gh co ` 74 ms,
  `gh cs ` 74 ms, `git -c ` 73 ms, `git "a" ` 70 ms, `git 'a' {` 70 ms, `git 'a' ` 69 ms, `git log 'a' b `
  68 ms, `git \` 68 ms, `gh pr 'x' ` 64 ms, `;` 55 ms, single quotes 50 ms, `` git ` `` 48 ms, every other
  input 40 ms or less (`&& ` 39 ms, `export HO""` 14 ms, `git fsck --l` 2 ms). The brace pattern reads up to
  512 characters from each `git` or `gh` word and then steps back over them, so it is the costliest pattern
  of both lists on a line of git words; the slowest input is about a seventh of the 1000 ms bound. No group
  repeat exceeds eight, and no repeat inside a repeated group exceeds 120 (Go's RE2 refuses a nested count
  above 1000, which is why the brace pattern's runs between quoted strings stop at 120). *Superseded as a bound
  by the 2026-12-11 amendment (issue #939) below; the figures stay as measured.*
- **Measured at the limit, third round.** Every input of
  `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` (62) and fifteen shapes the third round's
  patterns read, both lists, Node 26.13.1, the most of three runs at load average 0.7 to 2.2 on 8 CPUs: `;`
  59 ms, `)` 59 ms, `&` 52 ms, `git ` 45 ms (the splice pattern 28 ms of it), `""` 44 ms, `|` 41 ms, `{`
  41 ms, a backtick 40 ms, `"` 36 ms, `systemctl ${` 34 ms, `systemctl ` 34 ms, `(` 33 ms, single quotes
  31 ms, `git -x ` 31 ms, `git -c ` 30 ms, `git a ` 30 ms, `gh a ` 30 ms, `$(` 30 ms, `"$x" ` 28 ms,
  `git ''` 27 ms, `git "x" ` 26 ms, `git 'x' ` 26 ms, `gh co ` 25 ms, `gh cs ` 25 ms, every other input
  24 ms or less (`make v''` 14 ms, `git ${u}` 15 ms, `git a''` 18 ms, `''$x ` 19 ms, `HOME` 3 ms, `export `
  2 ms). The slowest is about a seventeenth of the 1000 ms bound; no group repeat exceeds eight. *Superseded as
  a bound by the 2026-12-11 amendment (issue #939) below; the figures stay as measured.*
- **Measured at the limit, second round.** Every input of
  `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes` (56) and ten shapes the second round's patterns
  read, both lists, Node 26.13.1, the most of three runs at load average 4.4 to 7 on 8 CPUs: single quotes
  51 ms, `;` 50 ms, `&` 50 ms, `(` 48 ms, `)` 48 ms, `systemctl ${` 36 ms, `systemctl ` 36 ms, `"` 36 ms,
  `""` 36 ms, `{` 35 ms, `|` 34 ms, a backtick 34 ms, `$(` 28 ms, `'g'` 26 ms, `git {` 26 ms, `"$x" ` 23 ms,
  `'"\` 22 ms, `git '` 21 ms, `git "` 21 ms, `sudo ` 19 ms, `$"` 19 ms, `$'` 19 ms, `git ` 18 ms,
  `find -exec env ` 18 ms, `${x` 18 ms, a backslash and a newline 18 ms, `"$x"/` 16 ms, `{git,` 16 ms,
  `git -c ` 15 ms, `git fsck ` 15 ms, `make ` 14 ms, `$x"` 14 ms, `git \` 14 ms, `find -exec ` 13 ms,
  `${x}` 13 ms, `jq ` 12 ms, `'/git-` 12 ms, `git-` 11 ms, `git {a` 10 ms, `cat ` 10 ms, `$'\` 10 ms,
  `git -` 8 ms, `git rerere ` 8 ms, `git diff --output=` 7 ms, `gh cs ` 7 ms, `otelcol ` 6 ms,
  `git branch -- ` 6 ms, `git merge-tree ` 6 ms, every other input 5 ms or less (`HOME=` 5 ms, `HOME+=` 3 ms,
  `$GOROOT/` 3 ms). The slowest is about a twentieth of the 1000 ms bound, as before the round; no group
  repeat exceeds eight. `reviewerReason` names the new verbs, the `HOME` and `XDG_CONFIG_HOME` assignments,
  the brace in git's verb, the accepted false refusals (`git clone`, `git init`, `gh attestation download`, any
  `HOME=` or `XDG_CONFIG_HOME=`), and that a `$VAR/path` command word stays allowed. *The 1000 ms bound and its
  test are superseded by the 2026-12-11 amendment (issue #939) below; the figures stay as measured.*
- **Measured at the limit, first round.** Every input of `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes`, both
  lists, Node 26.13.1, one run at load average 1.6 on 8 CPUs: `;` 50 ms, `&` 50 ms, `(` 48 ms, `)` 48 ms,
  `""` 37 ms, `"` 36 ms, `systemctl ` 34 ms, `systemctl ${` 34 ms, `|` 34 ms, `{` 34 ms, a backtick 33 ms,
  single quotes 32 ms, `$(` 26 ms, `git '` 20 ms, `$'` 19 ms, `$"` 19 ms, a backslash and a newline 18 ms,
  `git ` 17 ms, `find -exec env ` 17 ms, `sudo ` 17 ms, `make ` 13 ms, `'g'` 13 ms, `find -exec ` 12 ms,
  `'/git-` 12 ms, `jq ` 11 ms, `'"\` 11 ms, `git-` 10 ms, `cat ` 9 ms, `git -` 8 ms, `git diff --output=`
  7 ms, `git branch -- ` 6 ms, `otelcol ` 5 ms, `git config --unset ` 5 ms, `git branch --merged ` 5 ms,
  `x=` 5 ms, `git branch --abbrev ` 5 ms, `gh codespace ` 4 ms, `git branch --merged main ` 4 ms,
  `GIT_CONFIG_GLOBAL=` 4 ms, `gh repo -R o/r ` 4 ms, `git branch --no-` 3 ms, `$x ` 2 ms. By hand, the
  shapes the new patterns read: `{ ` 41 ms, `{a` 25 ms, `e{` 25 ms, `git -C x ` 25 ms, `{a,` 14 ms, `$'x`
  13 ms, `git log x ` 13 ms, `git archive x ` 10 ms, `git hash-object x ` 8 ms, `git config x ` 6 ms,
  `gh pr -R x ` 5 ms. The slowest is about a twentieth of the 1000 ms bound. No group repeat exceeds eight.
  *Superseded as a bound by the 2026-12-11 amendment (issue #939) below; the figures stay as measured.*

## Amendment (2026-12-02, issues #819 and #830): pi starts offline, and Claude Code's tab handling is pinned

- **The wrapper starts pi offline** (issue #819, V2). `dev/pi-tester.sh` (and its copy in `dev/lima.yaml`)
  sets `PI_OFFLINE=1` beside `SHIFT2EU_PI_TESTER=1` and `SHIFT2EU_PI_ROLE`, as a literal for every command it
  runs under `env -i`, never through the allow list, so a pane's `PI_OFFLINE=0` cannot weaken it
  (`TestPiTesterStartsPiOffline`). With it, pi 1.7.0 skips its tool downloads (`fd` and `rg` into
  `~/.pi/agent/bin`, defence in depth beside the `fd-find` and `ripgrep` packages `dev/lima.yaml` installs
  from apt, issue #800), its version check against pi's site, the model catalog refresh, its package update
  checks and the bug-report upload. The roles need none of them: `deepseek-flash` is in pi's bundled catalog,
  pi bumps come through Renovate, `fd` and `rg` come from apt, and the refusal, the deck's extension and the
  skills load by path under `--no-extensions`. pi's DeepSeek API calls are unaffected. The cost: a model
  DeepSeek adds after the pinned pi release is seen only after a Renovate pi bump. The setting narrows pi's
  own network use; it is no egress control, which stays the VM's (ADR 0003).
- **Claude Code reads a tab as a space** (issue #830, item 1; the AI reviewer's point on PR #827). Issue #815's
  G3 removed the thirteen tab rules of `.claude/settings.json`; that holds only if Claude Code's Bash matcher
  treats a tab between words as a space. It does, read from the pinned CLI 2.1.336 (`.github/claude-code.yaml`;
  first read from 2.1.334, with the same result under other minified names):
  its function `s_n` is `e.replace(/[ \t]{2,}|\t/g," ")`, every tab and every run of two or more blanks to one
  space; `jne`'s fourth argument turns that normalisation on (`c=a?s_n(l):l,p=a?s_n(o):o`); the Bash tool's
  matcher `Cme` calls `jne(e,o,!1,!0)`; and the permission-rule filter applies it to the rule and to the
  command alike. That filter maps every candidate command to `{cmdToMatch:Je,normalizedCommand:s_n(Je)}`; its
  wildcard branch (`case"wildcard":`) first checks the normalised command against `pdl(s_n(Ze.pattern))`'s
  literal start and then calls `Cme(Ze.pattern,ct)`, and its prefix branch
  (`case"prefix":{let Ut=dt??=s_n(Ze.prefix)`, at byte 358655300 of the 2.1.336 binary) compares that
  normalised prefix with the normalised command (`St===Ut`, `St.startsWith(Ut+" ")`). The raw comparison
  `case"prefix":return o===e.prefix||o.startsWith(e.prefix+" ")` belongs to `kht`, the sandbox-exclusion
  matcher (`fHt` in 2.1.334), not to the permission rules. All thirteen removed rules are
  wildcard rules, so the prefix branch only matters for a rule added later. ADR 0051's round-3b amendment
  found the same in 2.1.333. Claude Code's documentation (https://code.claude.com/docs/en/permissions) and
  its changelog say nothing about tabs, so this rests on reading the pinned CLI and is re-checked at each pin
  bump. An exact rule (one with no `*`) is not normalised, but none of the removed rules was exact, and no
  exact deny rule holds whitespace; an exact allow rule's tab form only prompts, the safe direction.
  `TestProjectClaudeSettingsRefusesTheRemovedTabForms` in `test/architecture/claudesettings_test.go` pins, row
  by row, the space rule that refuses each removed tab form, so a narrowed rule or a release that reads a tab
  differently fails there.
- **One table of the open forms** (issue #830, item 2). *Open forms (current state)*, at the top of issue
  #815's amendment, gathers every form still open and every accepted false refusal from the rounds above; the
  rounds stay as written. A round that closes or opens a form updates the table with it.

## Amendment (2026-12-04, issue #866): the 32 KB cost check measures CPU time relative to a reference, and growth

*Superseded by the 2026-12-11 amendment (issue #939) below: no default test measures time, the reference units,
the per-case bound of 40 units, the per-pattern growth check and `piPatternCostExceptions` are gone, and the cost
bound is a static shape check with `piPatternShapeExceptions`. Kept as the record of what was measured.*

The rounds above hold both lists at "1000 ms per command" of wall clock over 32 KB. A linear list reached that
under load with no pattern changed (1090 to 1325 ms), so `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes`
now measures node's CPU time relative to a reference match, best of several runs, which load barely moves
(`test/architecture/pienvdenycost_test.go`):

- **Reference units, not milliseconds.** GitHub's hosted runner took 4 to 15 times the VM's CPU time for the same
  matches (CI run 47364828531), so every absolute bound is in units of a fixed linear match, `(?:'){400}x` over
  32 KB of single quotes, which node measures in the same process between the patterns it scales (about 25 ms on
  the VM). The milliseconds below are the VM equivalents. Times are divided by the best reference beside them, so a
  burst on the reference alone over-estimates a pattern rather than letting it under a bound, and the check refuses
  a node on which the reference itself stops growing about fourfold from 8 KB to 32 KB. *Superseded for the
  reference's growth bound by the 2026-12-05 amendment (issue #893) below.*
- **Per case, the whole list** stays bounded at 40 units (about 1000 ms), on the best of up to three runs, the first
  pass included. That bound on an agent's wait is now relative to the machine: about 1 s on the VM, the one place
  the refusal runs. The test log prints each run's unit (`one reference unit X ms`), and a VM unit well above 30 ms
  means the absolute bound has moved with it.
- **Per pattern**, one above a floor of 4 units (about 100 ms) at 32 KB, judged only when the best of five is still
  above the floor, must grow less than eightfold from the
  command cut at 8 KB to all 32 KB (best of five each): a linear pattern grows about fourfold, a quadratic one about
  sixteenfold.
- **One named exception**: the `gh auth status` token pattern, recorded as quadratic in round 9 of issue #815 (about 40 to
  54 ms at 32 KB today, under 2 units), is exempt from the growth check alone, still counts in its case's total, and
  is held to its own ceiling of 10 units (about 250 ms) until a follow-up makes it linear. A second exception is a
  decision to record here. *Superseded by the 2026-12-05 amendment (issue #880) below: the pattern is linear and the
  exception list is empty.*

## Amendment (2026-12-05, issue #880): the `gh auth status` token pattern is linear, and has no exception

The shared list's `gh auth status` token pattern read an unbounded `[^\n;&|]*` after `status`, so each `gh auth status`
of a line scanned the rest of it and its cost grew with the square of the line's length. Its run is now bounded, and a
segment past the bound is refused whole, the convention the reviewer list's git and gh segments already follow:

```text
\bgh['"\\]*[ \t]+auth[ \t]+(token|status([^\n;&|]{0,512}[ \t](-[A-Za-z]*t[A-Za-z]*|--show-token)|[^\n;&|]{513}))
```

- **At the bound.** A token flag (`-t`, `--show-token`, or a single-dash cluster holding a `t`, such as `-ht` or `-tah`)
  whose blank before it ends a segment of at most 513 characters after `status` (a run of up to 512, then the blank) is
  refused by the first branch, as before.
- **Past the bound.** A `gh auth status` followed by 513 or more characters with no `\n`, `;`, `&` or `|` is refused by
  the second branch whatever they hold, token flag or not. A flag further out than the first branch reads is always
  behind 513 such characters, so no refused spelling is let through; a long status read that prints no token is the
  accepted false refusal, and the shared `reason` says so. A run of exactly 512 characters with no flag is still
  allowed.
- **No exception.** `piPatternCostExceptions` is empty, and `TestPiPatternCostExceptionsAreInTheList` pins its length
  at 0: a new entry is a decision to record here. The new `TestPiGhAuthStatusTokenPatternIsLinear` measures the
  pattern at a quarter of the floor over two cases. The first is the cost test's "gh auth status" case,
  `gh auth status ` repeated, which matches at once through `{513}`; there the unbounded pattern was judged and grew
  about fifteenfold (15.3 recorded, 15.6 re-measured). The second matches nothing: `gh auth status`, 160 ` -a` and a
  `;`, repeated, a segment of 481 characters, so it covers the path that backtracks without a match. The bounded
  pattern costs microseconds in both, stays below that floor, and is not judged. *Superseded by the 2026-12-11
  amendment (issue #939) below: `piPatternCostExceptions`, `TestPiPatternCostExceptionsAreInTheList` and
  `TestPiGhAuthStatusTokenPatternIsLinear` are removed. The regression guard is now a pair of rows in
  `TestPiPatternSuperLinearShapes` (the pre-#880 pattern refused as unanchored, today's not), and patterns[43] does
  carry one shape exception, an adjacency finding in its token flag cluster that the rule reads but node measures
  bounded, since the cluster is the pattern's last item and a segment over 512 bytes matches the `{513}` branch:
  no longer "no exception".*
- **Rows.** `TestPiEnvDenyListRefusesPrintingTheEnvironment` holds the bound's edges: the flag after a run of 512 (`-t`,
  `--show-token`, `-ht`) and of 513 (`-t`), and the bare segment of 513 and 600 characters. Three refused rows pin the
  first branch's own cap: `-t` after a run of 509 characters, `--show-token` after 499 and `-ht` after 508, each a
  whole segment of 512, which the second branch does not reach, so only the `{0,512}` branch refuses them and a cap
  narrowed below the row's run leaves them refused by nothing. An allowed row holds a bare run of 512 characters.

After the merge the maintainer runs `make vm-pi-tester`, since the installed copy of the list changes.

## Amendment (2026-12-05, issue #893): the reference's own growth is a median held between 2 and 8

*Superseded by the 2026-12-11 amendment (issue #939) below: the reference, its growth check and
`TestPiReferenceGrowthIsLinear` are removed with the measured check. Kept as the record of why the measurement
failed under load.*

The check of the 2026-12-04 amendment (issue #866) refuses a node on which the reference `(?:'){400}x` does not grow
about fourfold from 8 KB to 32 KB, with an upper bound of 6. That bound failed `make check` on the VM at 6.21, twice,
under three units' runs, with no pattern or engine changed: it measured the machine, not the engine.

- **Estimator.** The growth was the best whole time over the best cut time, each the minimum over five rounds on its
  own, so one burst across the whole runs inflated the numerator while one clean short cut run held the denominator
  down. It is now the median of the five per-round ratios, each round timing the cut and the whole back to back so
  that both share the round's load. Not the minimum of those ratios: a round whose cut alone was loaded deflates its
  ratio, so the minimum would drift a quadratic 16 toward 8 under load, which fails open, and a linear 4 toward the
  lower bound, which fails the check on a linear match. The median resists one or two disturbed rounds in either
  direction. The unit stays the best whole reference time, as before.
- **Bounds.** The growth is held between 2 and 8: 8 is the geometric middle of a linear 4 and a quadratic 16, the
  same split as the per-pattern ratio of 8, and 2 sits the same factor below 4 on the log scale, a symmetry of the
  bounds and no twofold room for load. Twenty runs on the VM with the median estimator measured 2.80 to 5.85 (the
  5.85 beside the rest of the cost tests in parallel, the 2.80 over the 82-pattern list), and a calm VM reads about
  3.6 to 4.4. The estimator alone brought the loaded reading under the old bound of 6; the bound of 8 leaves the worst
  high reading about 1.4 times, and the bound of 2 leaves the worst low reading the same 1.4 times. The lower bound
  stays at 2: lowering it would weaken the refusal of a reference that barely grows, and a low reading can only fail
  the check, never pass a quadratic engine.
- **What it no longer catches.** A reference that is only partly non-linear, growing up to halfway toward quadratic
  on the log scale (below 8, an exponent of about 1.5), passes, on a calm machine as on a loaded one. The check
  catches a quadratic engine, not every non-linear one. A NaN or infinite growth is refused (fail closed), and
  `TestPiReferenceGrowthIsLinear` pins the verdict on both sides of each bound.
- **Next time.** The test log prints the measured growth (`the reference grew X times`). If it shows the growth above
  6 or below 3 again, look at the estimator before moving a bound. A cheap fix for low readings, a lower bound of 1.5,
  is an option to weigh then, not now.

## Amendment (2026-12-10, issue #913): the Test jobs pin their own Node

The agents' VM is now built from the agents-host repository, not from `dev/lima.yaml`, so the Test jobs of
`ci.yml` and `release.yml` no longer read `nodeVersion` from it. Each pins the Node release
`TestPiEnvDenyExtensionLoads` runs on itself, in the `NODE_VERSION` of a step named `The Node release the
tests run on`, with a `# renovate: datasource=node-version depName=node` comment above it.
`test/architecture` holds the two workflows on the same release (`TestWorkflowsPinOneNodeRelease`) and
holds the step's form exactly, and Renovate's `Node` group bumps both in one PR. The rest of the decision
(`SHIFT2EU_REQUIRE_NODE=1`, setup-node checked only by TLS, no cache) is unchanged.

*Amended (2026-12-10, issue #916):* the tester's and reviewer's launch wrapper `dev/pi-tester.sh`, its
installer `dev/vm-pi-tester.sh` and `make vm-pi-tester`, `dev/lima.yaml`, which installed the root-owned copies,
and their tests moved to agents-host, the repository the VM is now built from, and were removed from this
repository. The refusal itself, `.pi/extensions/deny-env-printing.ts` and `.pi/deny-env-printing.json`, stays
here; the installed copies of it and the installed wrapper on the VM now come from agents-host. The pin on the
deck's pi-role commands and agent line (`TestPiTesterCommandRunsTheLaunchWrapper`,
`test/devenv/deckmodels_test.go`) stays in this repository with `.dot-agent-deck.toml`, in place of the wiring
pin the `test/devenv/pitester_test.go` named above held; only the wrapper's own behaviour tests moved. The
update path is now agents-host's: after a merge that changes either refusal file the maintainer carries the
merged files into agents-host's copies and runs `make vm-pi-tester` in the project's host folder,
`~/agents/shift2eu/host`, or rebuilds the VM (CLAUDE.md, Multi-agent workflow; issue #918). The decision
stands.

## Amendment (2026-12-11, issue #939): a static shape bound replaces the measured cost check

The cost check of the 2026-12-04 and 2026-12-05 amendments (issues #866 and #893) measured every pattern of both
lists of `.pi/deny-env-printing.json`, `patterns` and `reviewerPatterns`, in node, in CPU time relative to a
reference match. It failed `make check` twice under load with no pattern changed (issues #866 and #893), and
CLAUDE.md's Testing section forbids a default test that depends on time. The bound is now a static check of each
pattern's shape, read with Go's `regexp/syntax` and no clock (`test/architecture/pienvdenycost_test.go`, its
self-tests in `pienvdenycostgrowth_test.go`). The 32 KB measurement passages of the rounds above and the 1000 ms
bound they cite stay as the record of what was measured; they no longer describe a check.

- **The rules.** `TestPiEnvDenyPatternsHaveNoSuperLinearShape` refuses, in every pattern of both lists:
  - *unanchored*: an unbounded repeat a match can reach without a guard, so each start position's attempt can scan
    to the end. A guard is `^` or a mandatory atom before the repeat with a byte the repeat cannot consume; an atom
    the start was pinned to but the run can take whole (`git.*token`) is none. The pins are read per alternation
    path: one branch's guard covers its own attempts only, so `(zy|xq)[^x]*w` is refused for its `zy` path whatever
    the `xq` path's `x` refuses, and `^(zy|xq)[^x]*w` is accepted;
  - *nullable*: an unbounded repeat of a body that can match nothing, `(a?)*`;
  - *nested*: an unbounded repeat inside another one, `(a+)+`, or a variable-length part anywhere in an unbounded
    repeat's body (a bounded repeat of a variable count, `{1,8}`, or a `?` on a mandatory atom), `(a{1,8})+`,
    `(a(a{1,8}))+`, `(?:a?a)*`, unless a mandatory atom before or after that part is one its bytes cannot consume
    (`(a{1,8}b)+` and `('a?')+` are accepted): such a delimiter holds one variable part, delimited from the next
    iteration, since every iteration then ends (or begins) at a byte the part cannot take; two variable parts of one
    iteration that can split the same bytes are outside it (blind spot 2 below). A fixed count such as `{512}` is no
    variable length;
  - *ambiguous*: an unbounded repeat of alternatives whose first bytes can be the same byte, `(a|a)*`, `(a|ab)*`,
    read from the pattern's source so the parser's merged form cannot hide a duplicate branch. The group read is
    the one a quantifier follows or any group an enclosing repeated group holds, so `((a|a))*` and `(x(a|a))*` are
    refused as `(a|a)*` is;
  - *adjacent*: two unbounded repeats the same text can be split between with no delimiter between them, read
    through captures, concatenations and alternation branches, and not through a `?` or a bounded repeat, which the
    rule takes as one atom (blind spot 3 below). Only a mandatory literal on every path of the text between the two
    repeats, one of whose bytes the second repeat cannot consume, is a delimiter: an alternation needs it in each
    branch, and a nullable part holds none (`^[^\n]*x(ya|b)[^y]*z` is refused). A bounded repeat with a maximum of
    two or more reads its body against itself, since its last iteration ends where the next starts, so `(a+){8}`
    and `(?:a+){2}` are refused as `a*a*` is (`(?:'[^']*'){0,8}` and the lists' own `){0,8}` groups pass); it reads
    that body along one path, its last branch's repeat against its first branch's, so one branch's repeat is never
    paired with another branch's (blind spot 4 below). The text between the two repeats is part of the finding's
    key, so two pairs whose text between differs are two findings, while two identical pairs, the same two repeats
    and the same text between them, are one (the limit below);
  - *unreadable*: a pattern the parser cannot read, refused rather than assumed cheap;
  - *multiplied runs* (added by round 5 of issue #957, finding AI): two or more bounded runs of one class (a repeat
    of a fixed or a variable count over a character class or the dot, or the `?` of one) in sequence, whose numbers
    of lengths multiply past 4096, `[^a]{0,512}[ \t][^a]{0,512}`: one start position tries as many splits as the
    product, not one run's length. The text between two runs keeps them one sequence where it can be skipped or
    where every byte it can consume is one the run before it can consume too; a literal the run before it cannot
    take, or a run whose class shares no byte with it, ends the sequence. A fixed count is no choice, so a product
    needs two variable runs. The limit, 4096, is 512 times 8: the widest run the lists write beside the widest group
    repeat the other rules accept. The rule reads no run inside a group a bounded repeat repeats, `([^a]{0,100}){0,8}`
    (a blind spot of its own), and it bounds the one way bounded runs grow faster than the command; a list that is
    linear and slow stays unbounded (blind spot 6).

  `TestPiPatternSuperLinearShapes` pins each rule on both sides with patterns of its own, every refused row
  measured in node under `.scratch/` when it was added (no committed test reads a clock).
- **The exceptions.** Each exception is one finding (the entry, the rule and the sub-expression the finding
  prints), recorded in `piPatternShapeExceptions` with its reason and the node measurement behind it (a scratch
  probe, never a test). `TestPiPatternShapeExceptionsAreRecorded` pins the list at ten findings of eight
  patterns and each excepted pattern's whole finding list, so a new shape in an excepted pattern fails instead of
  riding on the recorded one, and a finding that is gone has to leave the list. Four are measured super-linear
  (quadratic) in node:
  1. `patterns[6]`, adjacent, the `ps` flag run `[A-Za-z]*e[A-Za-z]*`: about sixteen times its 8 KiB cost at
     32 KiB, about 0.56 s.
  2. `reviewerPatterns[0]`, adjacent, the config arm's `-[A-Za-z]*e[A-Za-z]*` cluster: about sixteen times, about
     0.6 s at 32 KiB.
  3. `reviewerPatterns[9]`, unanchored, the run after the `git` word and its `(-|options)` group: a command of
     `$git-` repeated gives every `$` a scan to the end, about 0.18 s at 32 KiB and 0.75 s at 64 KiB. The per-path
     reading of the unanchored rule found it; the merged pins of the guard's other paths had hidden it.
  4. `reviewerPatterns[24]`, adjacent, the status arm's `-[A-Za-z]*t[A-Za-z]*` cluster: about sixteen times, about
     0.6 s at 32 KiB.

  Six are false positives of a rule for that pattern, each linear or bounded in node:
  5. `patterns[5]`, two findings in the compgen arm, unanchored at its `.*` and adjacent between its blanks and
     that `.*`: the `-A` literal the arm must find bounds each attempt.
  6. `patterns[9]`, unanchored, the `pro[^/\s]*` run of the `/proc` path.
  7. `patterns[43]`, adjacent, the token flag's `t` cluster: the cluster is the pattern's last item, so the first
     `t` a split finds ends the attempt in a match, and a segment over 512 bytes matches the `{513}` branch instead
     of the cluster, so no split of the cluster is tried against the text after it (issue #880). The reviewer's gh
     pattern holds the same cluster with a terminator after it that every split must still match (item 4).
     This replaces the 2026-12-05 amendment's "no exception" for the pattern.
  8. `reviewerPatterns[0]`, adjacent, the option cluster `-[A-Za-z]*[dDmMcCfut]\S*`.
  9. `reviewerPatterns[12]`, unanchored, the `[^\n\}]*` run inside a `${...}`.

  The exact `at` key of each finding is the one `piPatternShapeExceptions` holds; this record names the shapes, not
  the keys. The four quadratic findings were not caught by the measured check either; follow-up issue #959 tracks
  them. The three clusters are fixed by writing the first run so that it cannot consume the letter
  (`[A-DF-Za-df-z]*e[A-Za-z]*`), and `reviewerPatterns[9]`'s run needs a guard its bytes cannot consume; each is a
  change to `.pi/`, which this issue does not make. A new exception is a decision to record here. *Superseded for
  items 1 to 4 by the 2026-12-11 amendment (issues #959 and #957) below: the four patterns are rewritten linearly,
  and the list holds the six false positives only.*
- **The answers at 32 KB.** The growth commands stay as match and no-match cases in
  `TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes` (renamed from
  `TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes`), each answered at its full length by Go's `regexp` and by
  node's `RegExp`, which must agree with each other and with the pinned answer: the verdict only, no clock. The node
  half skips as the other node checks do.
- **Removed.** `TestPiQuadraticPatternCheckRefusesAQuadraticPattern`, `TestPiPatternCostExceptionsAreInTheList`,
  `TestPiGhAuthStatusTokenPatternIsLinear` (its #866 regression guard is now a pair of rows in
  `TestPiPatternSuperLinearShapes`: the pre-#880 `gh auth status` pattern refused as unanchored, today's not),
  `TestPiPatternCostRoundsIsOdd`, `TestPiReferenceGrowthIsLinear`, the reference units and `piPatternCostExceptions`,
  which `piPatternShapeExceptions` replaces.
- **What the check is, and is not.** The checker is not a decision procedure for node's backtracking. The rules
  and the rows of `TestPiPatternSuperLinearShapes` are the specification of what it decides; a pattern outside them
  can still be super-linear and pass. Within the shapes it reads it over-approximates: a finding says the cost can
  grow faster than the command, never that it does on every command, which is why the false positives above are
  recorded rather than removed. The shapes known to be outside the rules, as the test file lists them, each with
  its reason:
  1. a variable length the parser leaves neither as a `?` nor as a bounded repeat of a variable count: an
     alternation whose branches differ in length and in first byte does not appear so, because its branches pin
     the iteration's start byte, which makes the shape linear again (an alternation whose branches can start with
     the same byte is the ambiguous rule's);
  2. two variable parts of one iteration of an unbounded repeat that can split the same bytes, `^(?:'a?a?')*$` and
     `^(?:xa?[ab]?)*$`: the delimiter the nested rule reads ends the iteration and not the split inside it, so an
     iteration with k>1 ways to split a run gives k^n paths over n iterations, exponential in node;
  3. an unbounded repeat under a `?` or under a bounded repeat of any count whose body's edge meets a run outside
     it, `^(a+)?a+!` and `^(?:ba+){0,8}a+!`: the adjacent rule reads the group above the repeat as one atom, so it
     pairs no repeat inside it with the one beside it, and the split between the two runs is free: quadratic in
     node, about 16 times the cost for 4 times the length;
  4. an alternation body of a bounded repeat of two or more, `^(?:a+|b+){2}$`: the rule reads one path through that
     body, its last branch's repeat against its first branch's, so one branch's repeat is never paired with another
     branch's, though the split between them is as free: quadratic in node;
  5. a bounded repeat of a large constant count over a body with variable parts, `((a|ab){100}){100}`: the rules
     read the one split two iterations of a bounded repeat are between, and no polynomial a constant count
     multiplies;
  6. cost that is linear and slow together, the absolute budget of the measured check: nothing here reads a time;
  7. every shape the rows of `TestPiPatternSuperLinearShapes` do not hold.

  The report has one limit, and it is no exemption: two pairs that hold the same two repeats and the same text
  between them are one finding, since the finding names the pair and not where in the pattern it stands
  (`piPatternAdjacentAt`), so an extra identical pair is understated. An excepted pattern's pinned finding list
  still changes when a pair of a different text appears (`^[A-Za-z]*e[A-Za-z]*e[A-Za-z]*$` makes three pairs and
  gives two findings, the two at the e's being one, and `^[A-Za-z]*e[A-Za-z]*x[A-Za-z]*$` gives three), so no
  pattern is accepted because one of its pairs repeats another. The two rows of `TestPiPatternSuperLinearShapes`
  that name those patterns pin both counts. A shape found later outside the rules is a row and a rule to add, not a claim the check already made.
- **What is lost.** The absolute cost bound of a whole list over one command (40 reference units, about a second),
  which bounded a list that is linear but slow; and the engine's own run of a shape the checker accepts: a shape it
  reads as linear is not measured in node.

## Amendment (2026-12-11, issues #959 and #957): the four quadratic shapes are rewritten, and the go command's hooks are refused

**Issue #959.** The four findings the 2026-12-11 amendment (issue #939) recorded as measured super-linear are
gone: each pattern is rewritten so that the shape check accepts it with no exception, and every verdict the lists
gave before stays (the row tables of `test/architecture/pienvdeny*_test.go` and four new 32 KiB cases, `ps ` and a
run of e's, `git config -` and a run of e's, `gh auth status -` and a run of t's, `$git-` repeated, each with the
answer the list gave it before the rewrite).

- `patterns[6]`, the `ps` flag run: `[A-Za-z]*e[A-Za-z]*` becomes `[A-Za-df-z]*e[A-Za-z]*`. The first run takes
  every letter but the lowercase `e` it looks for (uppercase `E` included: `ps Ee`, `ps auxEe` stay refused), so the
  split is the first `e` and nothing else; the language is the same.
- `reviewerPatterns[0]`, the config arm: `-[A-Za-z]*e[A-Za-z]*` becomes `-[A-Za-df-z]*e[A-Za-z]*`, the same
  rewrite (`git config -Ee`, `git config -REe` stay refused). The option cluster's finding of the same pattern stays
  an exception (a false positive).
- `reviewerPatterns[24]`, the gh auth status arm: `-[A-Za-z]*t[A-Za-z]*` becomes `-[A-Za-su-z]*t[A-Za-z]*`.
- `reviewerPatterns[9]`, the run after the git word and its `(-|options)` group: `[^-\s;&|()<>`'"\\]*` becomes
  `[^-\s;&|()<>`'"\\]{0,512}`. The run must still cross a `$` (`git comm$'it'` stays refused), so excluding the
  bytes a match can start with would lose rows; bounding it caps each start's scan at 512 bytes. The bound is not
  free: a word of more than 512 such bytes before the quote it looks for is no longer read, and one command the
  unbounded run refused is now allowed by every pattern, `git -c;a=b` followed by 513 `a`s and a quote (the other
  git patterns stop at the `;`). Nothing a git command needs is that long, and the quote it reads for is a spelling
  of a git word, not a write of its own; the residue is accepted with this record.

`piPatternShapeExceptions` holds seven findings of six patterns, all false positives: the six this rewrite leaves,
and `patterns[37]`'s, which round 5 below accepts. *Eight findings of seven patterns since round 6 below, which adds
`reviewerPatterns[22]`'s and records `reviewerPatterns[12]`'s as quadratic and accepted, not a false positive.*

**Issue #957.** An allowed `go test`, `go build`, `go vet` or `go run` runs a program of the command's choosing
when it carries `-exec`, `-toolexec`, `-vettool`, or the linker's `-extld` or `-extar` behind `-ldflags`, and the
go command's environment file (`go env -w`, `go env -u`, `~/.config/go/env` by default) carries such a flag to every
later go command through a `GOFLAGS` line: the same route issue #937 closed in Claude Code's rules (PR #954). Both
roles run go commands, so five patterns join `patterns`, which the tester and the reviewer both apply (the reviewer
adds `reviewerPatterns`), and the extension refuses the write tools under `~/.config/go`. *Six since round 3:
`patterns[62]`, the computed path, joins them (rounds 3 and 4 below).*

The flag's spelling. Between the letters of a flag, of `env` and of the names `GOFLAGS`, `GOENV` and
`XDG_CONFIG_HOME`, and after the dash, the patterns take any run of quotes, backslashes and `$`
(`[$'"\\]*`), so `-'exec'`, `-"exec"`, `-e''xec`, `-\exec`, `--exec`, the ANSI-C `-$'exec'` and `-w$''`, and
`GO\FLAGS=`, `GO''FLAGS=`, `GO"FLAGS"=` are each read as the word bash makes of them. A bare `$` between letters
(`-e$xec`, an expansion) is refused with them, an accepted false refusal: no role writes one.

The segment. The flag is looked for in a segment of the line after the go word (or the `GOFLAGS=`, or `go env`), and
a blank, `=`, quote, `{` or `,` stands before its dash, so a brace expansion (`{-exec,x}`, `x{,-exec}`,
`GOFLAGS={-toolexec=x,}`, `go env {-w,CC=x}`) is read as the words bash expands it into. The segment is up to 512
bytes that hold no newline, separator or quote, then up to eight pieces, each a quoted string of up to 512 bytes (a
quoted `|`, `;` or `&` inside it included, `go test -run 'A|B' -exec x`) or a backslash-newline (*or, since rounds 3
and 4 below, a redirection: `2>&1`, `&>`, `>|`*), followed by up to
512 more such bytes, then optionally the start of a quoted string read up to 512 bytes inside it (the flag inside a
quoted value: `-ldflags='-linkmode=external -extld=./x'`, `GOFLAGS='-mod=mod -toolexec=x'`). The pieces nest as
optional groups, `(piece(piece(...)?)?)?`, rather than repeat: each piece starts with a quote the bytes before it
cannot hold (a backslash-newline is pinned by the newline, which they cannot hold either), and every repeat is
bounded, so each start position reads at most a fixed number of bytes, and no group repeat exceeds the bound of
eight that `TestPiEnvDenyListPatternsCannotBacktrackWithoutBound` holds (Go's own parser also refuses a nested
repeat count over 1000, so a `{0,8}` around a `{0,512}` is no regular expression there). An unquoted separator still
ends the segment, so `go env GOMODCACHE && wc -w f` and `go build ./... && find . -exec grep x {} +` stay allowed.

- `patterns[57]`, the hook flags on a go command: the word `go` after a command boundary, a `=` (an assignment's
  value) or a `/` (the go command by its path: `/usr/local/go/bin/go`), quotes or a backslash around its letters
  allowed, then the segment and one or two dashes and the flag's letters. `X=1 go test -exec x` matches at the `go`.
  `-extld` and `-extar` are read like the others, so `-ldflags=-extld=x`, `-ldflags '-extar=x'` and
  `-ldflags='-linkmode=external -extld=./x'` are refused; the prefix match refuses `-extldflags` too, an accepted
  false refusal.
- `patterns[58]`, a `GOFLAGS` value: `GOFLAGS=` (`+=`, a quoted or backslashed name too) followed, within the
  segment, by one of the same flags or by `-w` or `-u` standing alone, the boolean the go command's flag package
  sets from `GOFLAGS`, so `GOFLAGS=-w go env CC=x` is `go env -w=true CC=x`. The writer flag ends at the end of the
  line, a blank, `=`, `;`, `&`, `|`, `)`, `,` or `}`, so `export GOFLAGS=-w; go env CC=x` is refused (round 2's
  review, finding I). Before the dash this pattern also takes `;`, `&` or `|` (inside a quoted value:
  `GOFLAGS='-mod=mod|-toolexec=x'`, which the go command itself reads as one `-mod` value, refused as a precaution).
  `export GOFLAGS=-vettool=x` and `GOFLAGS=-toolexec=x make test` are refused as plainly.
- `patterns[59]`, the writers: the go command as above, up to four of its own options (`-C dir`, `-C=dir`), the
  word `env`, then the segment and a `-w` or `-u` (one or two dashes) ending as in `patterns[58]`:
  `go env -w CC=x`, `go env -u GOFLAGS`, `go env -w=true CC=x`, `go -C . env -w CC=x`, and `go env` with a backslash-newline before its `-w`.
- `patterns[60]`, the file: `.config`, up to eight path segments of up to 100 bytes, then `go`, `/` or `.` runs and
  `env` (quotes, backslashes and `$` between letters), so a tee, a redirect or a cp into `~/.config/go/env`,
  `$HOME/.config/go/env`, `~/.config/go/../go/env`, `~/.config/x/../go/env`, `~/.config/go/e"nv"` or
  `~/.con\fig/go/env` is refused (round 2's audit, finding H), and a read of it too, an accepted false refusal.
  *Superseded by round 3 (finding N) below: the pattern reads the directory `~/.config/go` itself, not `env`.*
- `patterns[61]`, the file moved: an assignment to `GOENV` or `XDG_CONFIG_HOME` (`=` or `+=`, quotes or backslashes
  in the name, behind `export`, `declare -x` or `env` as plainly), since `GOENV=<file>` points every go command at
  another env file and `XDG_CONFIG_HOME=<dir>` moves the default one to `<dir>/go/env`, both places no path of the
  list names (round 2's audit, finding C). `go env GOENV` stays allowed: it reads the path and writes nothing.
- The extension's write and edit tools: a path under `~/.config/go` is refused, the directory rather than `env`
  alone, so neither a file beside it nor a later relocation within it is a way in (round 2's audit, finding B; PR
  #954's `Edit(~/.config/go/env)`). A read of the file stays allowed.

What stays allowed, pinned by the allowed table of `pienvdenygohooks_test.go`: `go test ./...`, `go test -run 'X'
./pkg`, `go build ./...`, `go vet ./...`, `go env GOPATH`, `go env GOFLAGS`, `go env GOENV`, `go env GOWORK`, `go
env -json`, `go version`, `make test`, `make check`, `GOFLAGS=-mod=mod go test ./...`, `go test -count=1 -race
./...`, `go test -json ./...`, `go build -trimpath -ldflags=-s ./...`, `go build -ldflags='-s -w' ./...`, `go build
-o bin/shift2eu ./cmd/shift2eu`, `golangci-lint run ./...`, `go test -run 'A|B' ./...`, `go doc os/exec`, and a test
name or package path that holds a hook's letters, `go test -run 'TestX/no-exec' ./...` and `go test
./foo-exec/...`: the flag is read with its dash after a blank, `=`, quote, `{` or `,`, never as letters inside a
word, and the writers' rule reads `-w` and `-u` after `go env` in one segment, so `go env GOMODCACHE && wc -w f` is
two segments and allowed. A quoted argument that holds a blank and a hook flag (`go test -run 'x -exec'`) is
refused, as it was before the segment learnt quotes: the pattern reads into a quoted string to find a flag inside a
quoted value. Every new pattern passes the shape check with no exception.

What a regex cannot reach, and stays open:

- the segment's bounds (round 2's audit, finding E): a hook flag behind more than 512 unquoted bytes, behind a
  quoted string over 512 bytes, or behind more than eight quoted strings, backslash-newlines or redirections (round 4,
  finding AB: `go test 2>&1 >&2 <&0 >&- 2>&- 1>&2 3>&1 4>&2 5>&1 -exec x ./...`, pinned in `acceptedLimits`), is not
  read. The
  bounds are what keeps each pattern linear: the fix that would remove them, reading a hook flag anywhere on a line
  that names the go command, needs a run from the go word to the flag with no upper bound, which the shape check
  refuses ("an unbounded repeat over bytes a match can start with": from every `go` the run scans to the end of the
  line, quadratic over a line of `go`s), and reading the flag token alone, with no go word before it, refuses
  `find . -exec` in every command. `test/architecture/pienvdenygohooks_test.go` pins a 600-byte `-run` value before
  `-exec` as an accepted limit, allowed, in a table of its own (`acceptedLimits`) that is read with the allowed
  rows, so a pattern that grows wide enough to refuse it fails the test, and a fix that does refuse it moves the row
  to the refused table and amends this list;
- a `GOFLAGS` set without an assignment the pattern reads, through `read`, `printf -v`, `declare` with a built name
  or a value assembled from variables (issue #955), and likewise a `GOENV` or `XDG_CONFIG_HOME` set that way;
- the env file by a path no pattern spells: the `g?` glob in the directory's own name
  (`printf x > ~/.config/g?/env`), more than eight path segments between `.config` and `go`, and an archive whose
  member path is the file, unpacked with `-C` above it (`tar -C ~/.config -xf /tmp/go.tar`), which names no path
  of the file on the command line; the first and the last are pinned as allowed in `acceptedLimits`. The
  `~/.config/go/en?` and `~/.config/go/e*` globs and a `cd ~/.config/go && printf x > env`, which an earlier
  version of this list named here as beyond any linear pattern, are refused since round 3: `patterns[60]` reads
  the directory itself;
- a hook flag fed through `xargs` or standard input (`printf -- -exec=/tmp/x | xargs go test ./...`), where the
  flag is no word of the command line, and a glob that matches a file named `-exec` (`go test -exe? ...`);
- a go command whose word is built by a variable or a substitution (`$g test -exec x`), refused for git and gh by
  the reviewer's word rules but not by these patterns, and a flag assembled from expansions (`-${x}exec`);
- the shell spellings the patterns do not read (round 4's audit, finding AC): a brace expansion is read only before
  the dash, so `go test -{exec,x}` and `go test -ex{e,}c` stay open; an ANSI-C escape of a flag's letters
  (`$'\055exec'`, `$'-\x65xec'`); a backslash-newline between a flag's letters (one right after the go word is a
  piece the segment reads, so `go \` and a newline before `test -exec x` is refused); a glob in the go command's
  path (`/usr/local/go/bin/g? test -exec x`);
- a path to the env file that bash assembles at run time (round 4's audit, finding Z), as a class: a `cd` into an
  ancestor (`cd ~/.config && cp x go/env`), a glob in any segment of the path (`~/.conf*/go/env`,
  `~/.config/go*/env`), a link made earlier (`ln -s ~/.config /tmp/c && cp x /tmp/c/go/env`), an archive unpacked
  above it (`tar -C ~ -xf go.tar`, `unzip -d ~ go.zip`) and a hard link (`ln ~/.c*g/go/env /tmp/h`, then a write tool
  call to `/tmp/h`, which no path resolution can tell from an ordinary file; since the amendment of 2026-12-14
  (issues #958, #978 and #980, below) the extension compares a write tool's existing target by device and inode
  with the env file and every other guarded file, which closes the hard link for the write and edit tools, while
  a bash write of the link and the check-to-write race stay open). No pattern of a linear shape reads the
  class, and refusing `.config` alone would still leave the globs open; three of them are pinned as allowed in
  `acceptedLimits`. The structural fix is outside this repository: point every role's go command at a root-owned,
  empty env file (`GOENV=/usr/local/lib/shift2eu/go.env`, root:root 0644, set by agents-host in the system profile
  or the deck's environment), so `go env -w` fails and a written `~/.config/go/env` is never read; a follow-up issue
  for agents-host proposes it;
- the env file's path reached through a substitution that holds no `GOENV` (round 4's audit, finding AA):
  `eval "$(go env)"; cp x "$GOENV"`, where `go env` prints every variable, and `x=GOENV; cp x "$(go env $x)"`, where
  a variable holds the name. Reading every go command in a substitution would refuse `$(go env GOPATH)` with them;
  both are pinned as allowed in `acceptedLimits`. The same class holds the path kept anywhere else before it is
  used (round 5's audit and review, finding AL): in a file (`go env GOENV > /tmp/p; cp /tmp/e "$(cat /tmp/p)"`),
  in a filtered listing of every variable (`go env | grep GOENV | cut -d= -f2`,
  `cp /tmp/e "$(go env -json | jq -r .GOENV)"`), and handed on through a process substitution
  (`go env GOENV > >(xargs cp /tmp/e)`); each is pinned as allowed in `acceptedLimits`. The pipe arm's own bounds
  stay open too: a `GOENV` behind more than eight `G`s after `env`, or a pipe behind more than eight redirections
  after it, is not read. So do the go command's own options in both arms of `patterns[62]` (round 6's closing
  review and audit): `patterns[59]`'s option reading, which both arms use, takes up to four options, each with at
  most one unquoted value, so an option value with a quoted blank (`go -C "/a b" env GOENV`) and more than four
  options before `env` (`go -C a -C b -C c -C d -C e env GOENV`), piped on or in a substitution, are not read; the
  four-option form stays refused. All four are pinned as allowed in `acceptedLimits`, the four-option forms as
  refused rows beside them. They are the same class as the path held elsewhere: the root-owned env file from
  agents-host is the real fix;
- a race between the extension's check and the write (round 4's audit, finding AD): a background bash loop that
  swaps a link between the realpath and the write tool's open lands the write where the check did not look. It is
  not closed, and bash reaches the file directly anyway (the run-time paths above);
- `go generate` and `go run`, which run code of the repository's own by design: they are the roles' work, and the
  refusal reads flags, not what a package does.

**Round 3 (the review's and the audit's findings N to S).** Each change passes the shape check with no exception,
and Go and node give every row the same answer.

- The directory (finding N). `patterns[60]` reads `~/.config/go` itself, the scope the extension refuses, instead
  of `~/.config/go/env`: after `.config` and up to eight segments, the word `go` (quotes, backslashes and `$` between
  its letters) followed by `/`, or by an optional `.` and the end, a blank, a separator, `(`, `)`, `<`, `>`, a
  backtick, `,` or `}`. So a copy, move, install, link or `rsync` into the directory (`cp x ~/.config/go/`,
  `mv x ~/.config/go`, `cp -t ~/.config/go x`, `ln -s x ~/.config/go/`, `cp x ~/.config/go/.`), a
  `cd ~/.config/go && printf x > env` and a glob after it (`~/.config/go/e*`) are refused, while a directory whose
  name only begins with `go` (`~/.config/gopls`, `~/.config/go-1.2/x`) is not, and `go env GOENV` names no path.
  Accepted false refusals: every read of the directory or the file on a command line, `ls ~/.config/go` and
  `cat ~/.config/go/env` included, since the pattern cannot tell a read from a write; the read tool reads it.
- The computed path (finding O). A new `patterns[62]`: a `$(` or a backtick, then `go env` (options and quotes as in
  `patterns[59]`) and `GOENV` within 512 bytes of the same substitution, so `cp x "$(go env GOENV)"`,
  ``cp x "`go env GOENV`"``, `cat x >> $(go env GOENV)` and `g=$(go env GOENV); cp x $g` are refused. The plain
  `go env GOENV` stays allowed. *Widened by round 4 (finding AA) below: a substitution is not the only way the path
  reaches another command.*
- The redirection (finding P). The piece alternation of `patterns[57]`, `[58]` and `[59]` takes a redirection's
  `&` too, `[<>]&[0-9-]?` (`2>&1`, `>&2`, `<&-`) or `&>>?`, so the segment no longer ends at it and a hook flag or a
  writer behind it is read (`go test 2>&1 -exec x`, `go env 2>&1 -w CC=x`, `go test &>/dev/null -exec x`); each
  redirection counts as one of the eight pieces. The writers' end class in `[58]` and `[59]` adds `<` and `>`, so
  `go env -w>/dev/null CC=x` and `GOFLAGS=-w>/dev/null go env CC=x` are refused. The redirections the roles run stay
  allowed: `go test ./... 2>&1`, `go build ./... >/dev/null 2>&1`, `go test ./... 2>&1 | tee /tmp/log`,
  `make test 2>&1`.
- The link (finding Q). The extension's write and edit check reads a path twice: as written, and with the links of
  its deepest existing ancestor resolved by `realpathSync` (the part that does not exist yet joined back on), and
  compares both with both spellings of each guarded directory, `~/.config/go` and the systemd user directories. So a
  write of `/tmp/l/env` after `ln -s ~/.config/go /tmp/l`, of `/tmp/c/go/env` after `ln -s ~/.config /tmp/c`, or of
  a unit through a link to `~/.config/systemd/user` is refused. A path whose ancestor cannot be resolved for a reason
  other than its absence (a loop, a denied directory) is refused rather than guessed at. The bash list cannot follow
  a link: `ln -s ~/.config /tmp/c` stays allowed in bash, which is why the check sits in the file tools; a bash
  write through such a link (`printf x > /tmp/c/go/env`) is refused by `patterns[60]` only where the command still
  spells `.config` and `go`.
- The bounds pinned (finding R). Beside the 600-byte unquoted `-run` value, `acceptedLimits` pins ten quoted pieces
  before the hook flag (two more than the eight the alternation counts) and a 600-byte quoted `-run` value, and the
  two forms above that stay open, `printf x > ~/.config/g?/env` and `tar -C ~/.config -xf /tmp/go.tar`, all allowed.
- The assignment's text (finding S). `patterns[61]` is kept as it is: it refuses any text that spells `GOENV=` or
  `XDG_CONFIG_HOME=`, a search for it included (`rg -n 'GOENV=' docs/`, a commit message naming one), an accepted
  false refusal. Anchoring it at a command's start would let `env 'GOENV=...'` and its kin through; the list's reason
  says to search with the grep tool.

**Round 4 (the review's and the audit's findings X to AH), the last round of pattern work.** Each change passes the
shape check with no exception, Go and node give every row the same answer, and every allowed and `acceptedLimits`
row stays allowed. What no regex closes is named as a class in the stays-open list above (findings Z, AA, AB, AC and
AD), not chased spelling by spelling.

- The `>|` redirection (finding Y). The piece alternation of `patterns[57]`, `[58]` and `[59]` takes `>|` beside
  `[<>]&[0-9-]?` and `&>>?`: to the segment it was a `>` and a pipe, which ended the segment before the flag, while
  bash reads one clobbering redirection. `go test >|/tmp/o -exec x ./...`, `go vet >| /tmp/o -vettool=x ./...`,
  `go build >|/tmp/o -ldflags=-extld=x ./...` and `go env >|/tmp/o -w CC=x` are refused; `go test ./... >| /tmp/log`
  stays allowed.
- The computed path (finding AA). `patterns[62]` has two arms. The substitution arm starts at `$(`, a backtick or
  `<(`, then optionally up to 512 bytes that hold no `)` or backtick, ending at a blank (a newline included), `/`,
  `;`, `&`, `|` or `(`, before the go word: so the go command behind its path, `command`, `env`, `cd /tmp &&`, an
  assignment, a process substitution (`$(cat <(go env GOENV))`) or a newline after `$(` is read. The pipe arm reads
  `go env ... GOENV` (the go word as `patterns[57]` reads it) followed on the same segment by `|`, so
  `go env GOENV | xargs cp x` is refused. `go env GOENV`, `go env GOENV > /tmp/x`, `$(go env GOPATH)`,
  `$(go env GOMODCACHE)` and `go test $(go list ./... | head -3)` stay allowed. The arm cannot tell what reads the
  pipe, so a pipeline that only reads the path is refused too (`go env GOENV | wc -l`, round 5's review, finding
  AN): an accepted false refusal, pinned as refused. *The pipe arm is rewritten by round 5 (finding AI) below for
  its cost, the substitution arm by round 6 (finding BB).*
- The dangling link (finding X). The extension's resolution follows a link whose target does not exist yet:
  `realpathSync` stops at the first component that does not exist, so a component that is missing but is a link
  (`lstat`) is replaced by its target (`readlink`, resolved against the link's directory) and the walk starts again.
  So a write through `ln -s ~/.config/go/env /tmp/d` (an absolute or a relative target) or through a dangling link
  to a missing `~/.config/systemd/user` is refused, and a dangling link to an ordinary path stays allowed. At most
  40 links are followed (the extension's own cap, Linux's kernel limit); past them, and on a self-referential link,
  the call is refused with the handler's failure reason. This round resolved a relative target against the link's
  directory as spelled, which left a dangling link inside a directory reached through a link open; round 5
  (finding AJ) below closes that case. Hard links and the check-to-write race stay open (the list above).
- The unresolvable guarded directory (finding AF). A guarded directory's spelling that cannot be resolved (a link
  loop or a denied directory at `~/.config`) is read as written instead of throwing, which refused every write and
  edit of the session; the write's own path keeps the strict resolution, and is checked as written first, so
  `~/.config/go/env` is still refused by its text. An ordinary write with such a `~/.config` is allowed.
- The rows kept (findings AG and AH). The ten-quoted-pieces comment counts two more than the eight pieces; a
  self-referential link, a home directory that is itself a link and a read through a link to `~/.config/go` are
  pinned as they behave already.

**Round 5 (the review's and the audit's findings AI to AP).** The patterns it changed pass the shape check with no new
exception; the round's one new exception is `patterns[37]`'s (below). Go and node give every row the same answer, and
every allowed and `acceptedLimits` row stays allowed.

- The pipe arm's cost (finding AI). Round 4's pipe arm held three `{0,512}` runs of one class in a row: before `env`,
  between `env` and `GOENV`, and between `GOENV` and the pipe. Each could consume the words the next looks for, so
  an allowed command that never matches cost about 512 times 512 steps a start position: `go env GOENV ` repeated to
  32 KiB took 3.5 to 4 s in node, `go\tenv\tGOENV\t`, `go go env GOENV `, `go env x GOENV ` and `go \env GOENV `
  (which `patterns[47]` does not read) the same order. The shape check read it as linear, each run being a constant
  on its own, so it gains the multiplied-runs rule (the 2026-12-11 amendment, issue #939, above). The arm is
  rewritten: the options before `env` are read with `patterns[59]`'s shape instead of a free run; the text between
  `env` and `GOENV` is a chain of up to nine runs that hold no `G`, joined by up to eight `G`s, so the `G` of `GOENV`
  delimits it from the run after; and the run after `GOENV` is one run to the pipe, joined by up to eight
  redirection pieces (`[<>]&[0-9-]?`, `&>>?`). A start position now makes up to nine scans to the pipe, one from
  each `GOENV` it tries: the same inputs take 35 to 46 ms at 32 KiB, four times their 8 KiB cost. `go run env GOENV | x`, read
  before as a free run between `go` and `env`, is no longer refused, as `patterns[59]` does not refuse
  `go run env -w`; nor, since `patterns[59]`'s option reading bounds the options, are an option value with a quoted
  blank (`go -C "/a b" env GOENV | xargs cp /tmp/e`) or more than four options before `env`
  (`go -C a -C b -C c -C d -C e env GOENV | xargs cp /tmp/e`), while the four-option form stays refused; both are
  rows of `acceptedLimits` and named in the list above (recorded by round 6's closing review). The substitution arm was kept as it was, read as linear from 11 to 14 ms at 32 KiB on `$(go env `
  and `$(go go go ` repeated; that measurement missed its worst input, and round 6 (finding BB) below rewrites it.
- The redirection before the pipe (finding AL). Those redirection pieces read `go env GOENV 2>&1 | xargs cp x` and
  `go env GOENV >&2 | xargs cp x`, which the run to the pipe stopped at, the `&` being a separator to it. The path
  kept elsewhere stays open (the list above).
- The read-only pipeline (finding AN): `go env GOENV | wc -l` is refused, an accepted false refusal (round 4's
  bullet above).
- The two `systemctl` patterns the new rule found. `patterns[28]` read up to 512 bytes, a backslash, then up to 512
  bytes holding no backslash: the first run could consume the backslashes the second run starts after. It now reads
  up to 512 bytes holding no backslash, the first backslash, then up to 512 bytes of any kind before the verb. The
  two forms answer alike wherever the segment after `systemctl` is shorter than 512 bytes; a longer one is refused
  whole by `patterns[54]`, so the list's answer is the same for every command (a node probe of both lists over
  random and adversarial commands found no difference). `patterns[37]` (`systemctl ... show ... otelcol`) holds the
  same two-run shape, and its finding is accepted as an exception, the seventh in `piPatternShapeExceptions`; the
  pattern is unchanged. The rule's finding is a false positive for it: the `[\t ]show\b` literal between the two
  runs has to match after every split of the first, so a start tries at most the ` show` words its own 512-byte
  window holds, never the 513 times 513 splits the rule counts. node measures `systemctl show ` repeated at 17 ms
  at 8 KiB and 71 ms at 32 KiB, a bounded constant per start. No rewrite within the list's bounds (group repeats of
  at most eight, Go's repeat count of at most 1000) keeps every verdict: an exact one needs a word-level complement
  of `[\t ]show\b`, and the one bounded rewrite found, a `\w`-delimited chain, stops refusing
  `systemctl -w -w -w -w -w -w -w -w -w show otelcol`, a command the pattern must still read.
- The escaped separator (finding AK). The piece alternation of `patterns[57]`, `[58]` and `[59]` takes a backslash
  before `;`, `&` or `|`, beside the backslash-newline: bash reads it as a literal byte, not as the end of the
  command, so `go test -run A\|B -exec x ./...`, `go test a\;b -exec x ./...`, `go test \& -exec x ./...`,
  `go vet x\;y -vettool=x ./...`, `go build a\|b -ldflags=-extld=x ./...` and `GOFLAGS=a\;b\ -toolexec=x go test`
  are refused; `go test -run A\|B ./...` stays allowed. Each counts as one of the eight pieces.
- The link inside a linked directory (finding AJ). A dangling link's relative target is resolved against the real
  path of the link's directory (`realpathSync`), as the kernel does, not against that directory as spelled. So with
  `ln -s ~/.config/a /tmp/l` and a dangling `../go/env` or `../systemd/user/x.service` in `~/.config/a`, a write to
  `/tmp/l/d` is refused; before, it was read as `/tmp/go/env` and allowed.
- The rows (findings AM, AO and AP). The backslash-newline bullet above says that one right after the go word is
  read; a chain of 41 dangling links to `~/.config/go/env` is refused with the handler's failure reason (the 40-link
  cap); round 4's dangling-link bullet names the cap as the extension's own and no longer claims more than it closes.

**Round 6 (the review's and the audit's findings BA to BF, L2).** The pattern it changed passes the shape check with no
new exception. The shape check's new reading of `?` groups adds one exception, `reviewerPatterns[22]`'s (below), and
`reviewerPatterns[12]`'s is kept with its record corrected: `piPatternShapeExceptions` holds eight findings of seven
patterns. Go and node give every row the same answer, and every allowed and `acceptedLimits` row stays allowed.

- The link target that climbs (finding BA, the audit's M1). Round 5 resolved a dangling link's target against the
  real path of the link's directory with `resolve`, which normalises `..` by its text. The kernel follows each
  component first: with `ln -s ~/.config/a /tmp/s/x` and a dangling `ln -s 'x/../go/env' /tmp/s/d`, a write of
  `/tmp/s/d` was read as `/tmp/s/go/env` and allowed, while the kernel wrote `~/.config/go/env`; the same held for
  `x/../systemd/user/u.service`, a link to a link and a link in a subdirectory. The extension now reads the target
  component by component, as the kernel does: from the link's real directory (or the root, for an absolute target),
  a `..` is the parent of the real directory reached so far, and a component that exists is resolved with
  `realpathSync`, so a link among the components is followed. From the first component that does not exist the rest
  is joined on as written and walked again, which follows a dangling link among them; a `..` after that component
  refuses the call with the handler's failure reason, since the kernel cannot pass through a missing directory and
  the check does not guess. A target that climbs into an ordinary directory (`../tmpfile`) stays allowed.
- The substitution arm's cost (finding BB, the audit's L1). Round 5 kept the arm of `patterns[62]` that starts at
  `$(`, a backtick or `<(`, measured as linear; its three `{0,512}` runs (before the go word, between `go` and `env`,
  between `env` and `GOENV`) multiply on its worst input, `$(` and `go env ` repeated to about 1100 bytes, that block
  repeated: 124 ms for the arm and 245 ms for the pattern at 32 KiB in node, four times their 8 KiB cost but a
  product of runs per start. The shape check did not see it, the first two runs standing in `?` groups; it now reads a
  `?` group's runs as runs of the sequence around it (the tester's side of this round). The arm is rewritten as the
  pipe arm is: the options before `env` are read with `patterns[59]`'s shape, the text between `env` and `GOENV` is
  the same `G`-delimited chain, and the text from the opener to the go word is a chain of up to nine runs that hold
  no `)`, backtick or blank, joined by up to eight blanks, so each blank ends a run. The arm counts blanks, not
  words: nine words before the go word are read, a tenth is not, and a doubled blank counts twice. The same input
  now takes well under a millisecond for the arm and a few to fifteen milliseconds for the whole pattern at 32 KiB,
  depending on the machine; the worst input the audit found for the rewritten pattern, `$(` repeated, takes 35 ms.
  What the arm no longer refuses, as the pipe arm does not: `$(go run x env GOENV)` and `$(go test env GOENV)` (only
  `go env` prints the path), more than eight blanks between the opener and the go word, more than eight `G`s
  between `env` and `GOENV`, and, since `patterns[59]`'s option reading bounds the options, an option value with a
  quoted blank (`$(go -C "/a b" env GOENV)`) or more than four options before `env`
  (`$(go -C a -C b -C c -C d -C e env GOENV)`); the four-option form stays refused. These are rows of
  `acceptedLimits` (round 6's closing review and audit), the same class as the path held elsewhere (the list
  above), which the root-owned env file from agents-host closes.
- The `hash -p` pattern (`reviewerPatterns[22]`). The new reading of `?` groups finds its `([^\n;&|]{0,512}[ \t])?`
  run beside the option cluster `-[A-Za-z'"\\]{0,16}p`: 513 lengths times 17. No rewrite keeps every verdict: the
  cluster's letters are bytes the run before it must take, and a delimited chain (on `-` or on blanks) stops reading
  a `hash` whose `-p` follows more than eight of them. The pattern is unchanged and the finding recorded as an
  exception, the eighth in `piPatternShapeExceptions`, citing #957: a false positive of the rule, since every split
  but the run's own length needs a blank and a `-` right after it, so 513 times 17 is a small constant per start, and
  only a `hash` word starts one. node measures it linear: `hash -` and a run of a's repeated, the worst input found,
  takes 0.83 ms at 8 KiB and 3.0 ms at 32 KiB (best of three).
- The `${` arm of `reviewerPatterns[12]` (finding BF, the audit's L3, from the PR #965 base). `\{[^}\n]*\}` scans to
  the next `}` from every `${`, so `${` repeated with no `}` costs a scan per occurrence: the pattern is quadratic,
  not linear as its exception said (that record measured `${a` repeated, which the `}` it must find bounds). node
  measures `${` repeated at 18 ms at 8 KiB and, at 32 KiB, about half a second to a second depending on the machine
  (230 to 380 ms and 518 to 1044 ms in two rounds' runs). Neither rewrite keeps every verdict:
  `\{[^{}\n]*\}` stops reading `${a{b}`, and a bound of 512 stops reading a longer expansion; Go's `regexp` has no
  lookahead for an exact one. The pattern is unchanged and its exception kept, its record corrected to the measured
  input, the measurement and the quadratic growth, and accepted for that: the extension refuses a command over
  32 KiB unread, so the cost stays at about half a second to a second per command, bounded by that 32 KiB cap
  (issue #939, round 6 of issue #957). Item 9 of
  the 2026-12-11 amendment's list (issue #939), which counts it among the linear false positives, is superseded
  here.
- The quoted separator beside `GOENV` (the audit's L2, accepted). A quoted or escaped `;`, `&`, `|`, `(` or `)`
  before or after `GOENV` stops both arms of `patterns[62]` (`go env 'x;y' GOENV | xargs cp /tmp/e`,
  `cp /tmp/e $(go env '(' GOENV)`): the same family as the path kept elsewhere (the list above), and widening the
  pattern again adds cost for little. Both are rows of `acceptedLimits`.
- The rows (findings BC and BD). The bounded-run rule unwraps a capture around a run's body; the rule's doc and blind
  spot 7's example are corrected; `go run env GOENV | xargs cp /tmp/e` and `go test env GOENV | xargs cp /tmp/e` are
  allowed rows.

## Amendment (2026-12-14, issue #979): the substitution arm counts words, and the shape check reads a non-capturing `?` run

**The shape check.** The multiplied-runs rule read a `?` group's runs only when the group was a capture or a concat.
A non-capturing group around one run, `(?:[^a]{0,512})?`, leaves no group node: the parser makes it a `?` directly
over the repeat, which the rule read as neither a group nor a run of one class, so `^[^a]{0,512}(?:[^a]{0,512})?$`
was counted as one run of 513 lengths while one start position tries 513 times 513 splits. A `?` over a bounded run
of one class is now read as that run with its minimum lowered to none: the run's own lengths when its minimum is
none, and one more, the empty length, when its minimum is one or more (`(?:[^a]{2,5})?` takes 0, 2, 3, 4 and 5;
round 1's review of #958, finding 5, corrected a count that added the minimum instead). The row
`TestPiPatternSuperLinearShapes` holds for it is refused. Every pattern of both lists still passes, and the recorded
exceptions are unchanged.

**The substitution arm of `patterns[62]`.** Round 6 (the amendment above) joined the arm's runs from the opener to
the go word with one blank each, `\s`, so a doubled blank spent two of its eight joins: the arm counted blanks, not
words. Each join is now a bounded run of blanks, `\s{1,8}`, and the word after a join is non-empty,
`[^)`\s]{1,512}`; the first word may still be empty (the go word right after the opener), and the blanks before the
go word's delimiter are `\s{0,7}[\s/;&|(]`, eight at most. The issue asked for `[ \t]{1,8}`; `\s` is kept instead,
because `[ \t]` turned the refused row with a newline inside the substitution (`"$(\n go env GOENV)"`) into an
allowed one, and with `\s` a newline is still a join. The arm reads nine words before the go word whatever the
blanks between them, up to eight per join; a tenth word, or more than eight blanks in one join, is the arm's bound
and stays an accepted limit (`cp /tmp/e $(a b c d e f g h i j go env GOENV)` is still an allowed row). Every
verdict of the refused and allowed tables is unchanged.

The words are non-empty because of round 1's audit of #958 (finding B1). The first rewrite let every word be empty,
`[^)`\s]{0,512}`, so two joins could meet through a word of length 0, and a run of blanks after `$(` could be split
among the nine nested `\s{1,8}` joins in a combinatorial number of ways: node, which backtracks, spent about 100 s
on `"$(" + 40 blanks` repeated to the extension's 32 KiB bound, while the same pattern took milliseconds in Go. With a
non-empty word between every two joins, a run of blanks belongs to exactly one join, and the same command takes
under a millisecond. Neither check the package had could see it: Go's tests run the patterns on RE2, which does not
backtrack, and the shape check reads a blank join and the word class as disjoint classes, never modelling a word
that matches nothing. `TestPiEnvDenyPatternsFinishWithinTheNodeTimingBudget` (`test/architecture/pienvdenytiming_test.go`)
now times every pattern of both lists in node on that command, one second each, so this shape fails `make check`
if it comes back; it is the one test of the package that reads a clock, and it runs its cases one after another so
that the budget measures the pattern and not the machine's load.

## Amendment (2026-12-14, issues #958, #978 and #980): installs, the shared paths, and the setters with no assignment

Eleven patterns are appended to `patterns`, which both roles read, `patterns[63]` to `patterns[73]`, so every
earlier index stays as cited above; `patterns[61]` is widened in place. Six came with the first commit and five
with round 1's review and audit (`patterns[69]` to `[73]`), which also widened `[63]` to `[66]` and `[68]` in place
and split new writers into patterns of their own rather than add exceptions to the old ones. They mirror the Claude
Code rules ADR 0052's amendments of the same date record (issues #958 and #978) and the `GOFLAGS` and `GOENV`
setters PR #964 and PR #988 refuse there (issue #980). Each passes the shape check with no new exception: the long
one reuses the command-position prefix `patterns[0..7]` already pass with, and the others hold at most one bounded
run of one class in any sequence. Each also passes the node timing check of the #979 amendment above, and a probe of
fifteen adversarial commands of 32 KiB (long operand lists, repeated `x/../` segments, repeated wrappers and pipes)
kept every pattern of both lists under 50 ms.

- `patterns[61]` (issue #957, widened by round 1's audit of #958, finding L3): a `GOENV` or `XDG_CONFIG_HOME`
  assignment now also with a subscript before the `=` (`GOENV[0]=/tmp/e`, which bash applies to the scalar).

- `patterns[63]` (issue #958, CLAUDE.md rule 11): the command-position prefix of `patterns[1]`, then, at a
  command's start, behind its wrappers, a path or a quote, one of `apt`, `apt-get`, `sudo`, `pipx`,
  `snap install`, `brew install` or `upgrade`, `cargo install`, `pip install`, `pip3 install`, `go install`
  (behind up to four go options, `go -C <dir> install` too), `dpkg` with `-i` in a cluster or `--install` behind
  up to four options, or `npm` with `-g`, `--global` (`--global=<value>` too) or `--location=global` behind up
  to eight words. The prefix
  starts a command at a quote too, so a quoted string that starts with an install word is refused as text
  (`rg -n 'go install' .github/`, `git commit -m "sudo ..."`), as `env` is: search with the grep tool, commit
  by file. An unquoted argument word stays allowed (`grep -rn sudo docs/`, `rg -n sudoers docs/`,
  `git log --grep sudo`), and so do `apt-cache`, `dpkg -l`, `dpkg -s`, `go get`, `go run pkg@version`,
  `go build -installsuffix`, `go test ./internal/adapter/...`, `npm view` and `npm pack`; `npm` with `-g` on a
  subcommand that installs nothing (`npm ls -g`) is an accepted false refusal.
- `patterns[64]` (issue #958): `curl` or `wget`, then within 512 bytes with no `;`, `&` or newline a `|` or `|&`
  into `sh`, `bash`, `zsh`, `dash`, `ksh`, `source` or `.` (by path too, quoted too, behind up to two of `sudo`,
  `command` and `exec` with their options); a shell, `source` or `.` reading `<(curl ...)` or `<(wget ...)`, as an
  operand or redirected (`bash < <(curl ...)`); `sh -c` (or a shell's `-c` cluster) whose body opens with
  `$(curl` or a backtick; and `eval` with a `$(curl`, `$(wget` or backtick download later in its segment
  (`eval "$(curl ...)"`). The shell word ends at a word end, so `| sha256sum`, `| shasum` and `| shellcheck -`
  stay allowed. `[^\n;&]` keeps `|`, so a `tee` or `jq` between the download and the shell is still read.
- `patterns[65]` (issue #978): `git` (by path too, behind up to eight git options) `config` with `--global`,
  `--system`, or `-f`/`--file` naming `~/.gitconfig` or a file under `~/.config/git/` (the home spelled as for
  `patterns[66]` below, dot segments included, or a relative `.gitconfig`), followed by a
  writing option (`-e`, `--edit`, `--add`, `--replace-all`, `--unset`, `--unset-all`, `--rename-section`,
  `--remove-section`) or by a name and a value; the subcommand forms (`git config set --global x y`, and
  `unset`, `edit`, `rename-section`, `remove-section`, `replace-all`); and a `GIT_CONFIG_GLOBAL=` or
  `GIT_CONFIG_SYSTEM=` assignment. `git config core.hooksPath .githooks`, `git config --get user.name` and
  `git config --global credential.helper` (a read: a name and no value) stay allowed; `git config --global
  --get-regexp a b` is an accepted false refusal.
- `patterns[66]` (issue #978): a redirection (`>`, `>>`, `>|`, `&>`, `&>>`), a `tee` or a `sed` with `-i` or
  `--in-place` into `~/.bashrc`, `~/.profile`, `~/.bash_profile`, `~/.bash_login`, `~/.bash_logout`,
  `~/.gitconfig` or under `~/.config/git/`, and a `cp`, `mv`, `ln` or `install` whose last word is one of those
  files, `~/.config/git` or a path under it, a redirection after it included (`cp f ~/.bashrc >/dev/null`). The
  home is spelled `~`, `~<user>`, `$HOME`, `${HOME}`, `/home/<user>` or `/root`, quoted or not, and up to four
  `.` or `<dir>/..` segments may stand between it and the file (`~/./.bashrc`, `~/x/../.bashrc`). `cat ~/.bashrc`,
  `cp ~/.bashrc .scratch/` (a read: the file is not the last word), `rg -n bashrc docs/` and
  `go test ./... > .scratch/log` stay allowed.
- `patterns[67]` (issue #980): `read`, `declare`, `typeset`, `local`, `export`, `readonly`, `eval`, `xargs`,
  `for`, `select`, `mapfile`, `readarray`, `getopts`, `unset` or `printf -v`, then within 512 bytes the name
  `GOFLAGS`, `GOENV` or `XDG_CONFIG_HOME`, its letters spelled loosely as `patterns[58]` and `patterns[61]`
  spell them, not behind a `$` or a `{` (so `export X="$GOFLAGS"` stays allowed); any of the three names
  followed by `+=` or `:=`; `${NAME=`; and `-u` or `--unset` (glued, `=` or blank) before `GOENV` or
  `XDG_CONFIG_HOME` (`env -u GOENV`, `env -uGOENV`, `env --unset=GOENV`). Text naming one after those words is
  refused too (`git commit -m "thread GOFLAGS"`): commit by file.
- `patterns[68]` (issue #980): allexport (`set` with a `-` cluster holding `a`, quoted too, the word
  `allexport`, a shell started with a `-` cluster holding `a`, `sh -a -c`, `bash -ac`), `BASH_ENV` named
  anywhere, `setpriv` with a later `--res` (`--reset-env` and its abbreviations) and `--reset-env` anywhere, and
  the glued `env -S` forms `patterns[38]` misses (`env -S-i`, `env -S'-i ...'`, `env -S"-"`), and since round 1's
  audit (finding L1) the long option too (`env --split-string=-i`, `env --split-string -i`). `set -e`,
  `set -euo pipefail`, `set -x`, `bash -c true`, `sh -n script.sh`, `env -S true` and `setpriv --help` stay
  allowed. `patterns[38]` itself is unchanged.
- `patterns[69]` (issue #958, round 1's audit, finding L2): an `npm_config_global` or `npm_config_location`
  assignment, each letter in either case (`NPM_CONFIG_GLOBAL=true`), a subscript and `+=` included: npm reads
  them as `--global` and `--location`.
- `patterns[70]` (issue #978, finding S6): `dd` with an `of=` naming one of the files of `patterns[66]` or a path
  under `~/.config/git/`, and `perl` with an `-i` in an option cluster behind up to four options (`perl -pi -e
  ...`, `perl -i.bak ...`) and one of those paths later in its segment, the home spelled as for `patterns[66]`.
- `patterns[71]` (issue #978, finding S6): `cp`, `mv` or `install` with a home directory alone as one operand (`~`,
  `~/`, `$HOME`, `~<user>`) and an operand whose last component is one of the startup files or `.gitconfig`, in
  either order and with up to eight words between them (`cp x/.bashrc ~/`, `cp -t ~ x/.bashrc`): a directory
  target writes the file under its own name. `cp ~/.bashrc .scratch/` stays allowed.
- `patterns[72]` (issue #978, finding S5): `ln` naming one of the files of `patterns[66]`, `~/.config/git` or a
  path under it as any operand, a hard link's source included (`ln ~/.bashrc .scratch/rc`), since a write of
  the link is a write of the file; `ln -s` of one is refused too, as a link the extension's write check would
  follow anyway.
- `patterns[73]` (issue #958, finding S3): `-exec`, `-execdir`, `-ok` or `-okdir` (find's) followed by `sudo`,
  `apt`, `apt-get` or `pipx`, by path or quoted too (`find . -exec sudo true \;`).

**The write and edit tools (issue #978).** The extension refuses a `write` or an `edit` under `~/go/pkg/mod` and
`~/.cache/go-build` (the go command's module and build caches), of `~/.gitconfig` and under `~/.config/git`
(git's global configuration), of `~/.bashrc`, `~/.profile`, `~/.bash_profile`, `~/.bash_login` and, since round
1's audit of #958 (finding N1), `~/.bash_logout` (the shell startup and exit files), and under `~/go/bin` and
`~/.local/bin` (finding S7: the directories every role's PATH searches before `/usr/local/go/bin` and `/usr/bin`,
which the agents' user owns), as it refuses `~/.config/go`: through the path as written and through the path its
links resolve to, a dangling link and a link inside a linked directory included, against both spellings of each
guarded path. Each group has its own reason, which cites its issue. A `read` of each stays allowed, and so do
lookalikes (`~/.bashrc_notes`, `~/.config/gitx/`, `~/gox/pkg/mod/`, `~/go/bin2/`), `~/.local/share/` and
golangci-lint's cache beside the build cache (`~/.cache/shift2eu/golangci-lint`).

A hard link has a path of its own, so neither its spelling nor its links name the file a write of it changes
(round 1's audit, finding S5: the worktree and the home share one filesystem). When the target of a `write` or an
`edit` exists, is a regular file and has more than one link, the extension compares its device and inode with
those of every guarded file, `~/.config/go`'s entries and every entry directly under a guarded directory, and
refuses a match for its group's reason. A stat failure other than ENOENT refuses the call. A hard link to an
ordinary file stays allowed, and a file with one link costs no further stat.

What stays out of reach:

- An install word spelled loosely (`su''do`, `"apt"-get`, `g''o install`), which `patterns[63]` does not spell
  letter by letter as `patterns[57]` does, an install or setter name built from expansions (`$x install`,
  `G${x}OFLAGS`), an installer behind a wrapper the prefix does not list (`find -exec` behind `env` or another
  wrapper too), and the candidates issue #958 did not decide (`doas`, `npx`, `python3 -m pip install`,
  `gem install`, `brew reinstall`, `snap refresh`). A download fed to a shell through a here-string or a file
  (`source /dev/stdin <<< "$(curl ...)"`, `curl -o x ... && sh x`).
- The go caches written by command-line tools: no pattern names `~/go/pkg/mod` or `~/.cache/go-build`, since the
  go command writes them itself on every build and `go clean -cache` and their reads must stay allowed, and a
  `cp` or `tar` into them is one of too many writers to list. The hard-link check leaves their entries out too:
  they hold hundreds of thousands of files. The same holds for `~/go/bin` and `~/.local/bin` on the command line
  (`go build -o ~/go/bin/go ./x`, `cp x ~/.local/bin/git`): the extension guards only the file tools there.
- A startup file or `.gitconfig` reached through a `cd` (`cd ~ && echo x >> .bashrc`), a variable or a parameter
  expansion (`${HOME:-/h}/.bashrc`), a home climbed out of and back into (`~/../<user>/.bashrc`), `cp
  --target-directory=~`, an editor, and `~/.git-credentials` (named on the issue, not decided).
- The repository's own `.git/config` (round 1's audit, finding S8): every role of a unit shares one clone, so
  `git config core.hooksPath /tmp/h`, `core.fsmonitor` or an alias with a `!` run in the next role's git, the
  cross-role effect #978 refuses for `~/.gitconfig`. No rule here refuses it, since `make git-hooks` runs
  `git config core.hooksPath .githooks` and must keep working and no narrow pattern was obvious; it is a follow-up
  for the dispatcher.
- The boundary for all of these is agents-host: an agents' user with no sudo and no writable global prefix, a
  per-role or read-only module and build cache, PATH directories that are root-owned or searched after the
  system's, and a root-owned git configuration and shell profile.

### Round 2 of the review and audit (issues #958 and #978)

One pattern is appended, `patterns[74]`, so every earlier index stays as cited; `patterns[64]`, `[66]` and `[70]`
to `[72]` are widened or narrowed in place. Each passes the shape check with no new exception: an option cluster
that names one letter (`-…l`, `-…i`) leaves that letter out of the run before it, so the two runs cannot split
the same text, and each passes the node timing check.

- `patterns[64]` (round 2's audit, finding L1): the pipe's sink is read behind up to two of `sudo`, `command`,
  `exec`, `env`, `nice`, `nohup`, `xargs`, `timeout`, `stdbuf` and `setsid`, each with up to four options, numbers
  or assignments (`| env bash`, `| nice -n 5 bash`, `| xargs -0 bash -c`, `| timeout 5 sh`, `| env A=1 bash`).
  `| xargs -n1 echo` stays allowed.
- `patterns[66]` and `patterns[72]` (finding N1): the command word `cp`, `mv`, `ln` or `install` starts at the
  line's start or after a character that is neither a word character nor `-`, where it started at `\b`, so
  `ls -ln ~/.bashrc` (a long listing) stays allowed and `/bin/ln`, `x && ln` and `$(ln` are still read.
- `patterns[70]` (finding S3): `dd`'s `of=` may be quoted (`dd if=f 'of=~/.bashrc'`); `perl`'s `-i` cluster may
  stand anywhere among up to eight words before and after it, digits in the cluster included (`perl -0777 -pi -e
  ...`, `perl -pe ... -i ~/.bashrc`, `perl -I lib -pi -e 1 ~/.bashrc`). The cluster is lowercase, so
  `perl -Mstrict -ne ...` stays allowed.
- `patterns[71]` (finding S3): the home operand takes the dot segments of `patterns[66]`, so `cp x/.bashrc ~/.`,
  `cp x/.bashrc ~/x/..` and `cp -t ~/. x/.bashrc` are refused as `cp x/.bashrc ~/` is.
- `patterns[74]` (findings S2, issue #978): a hard link made by `ln`, `link`, or `cp` with an `l` in a cluster or
  `--link` (before or after the operand), whose operand names, under a home spelled as for `patterns[66]`, a name
  starting `.bash`, `.profile`, `.git` or `.config/g`, or any dotted top-level name holding a glob character
  (`ln ~/.bash* /tmp/`, `cp -l ~/.git* .scratch/`, `ln ~/.config/g* /tmp/`, `ln ~/.c*/g* /tmp/`). `cp ~/.bashrc
  .scratch/`, `cp -v ~/.bashrc .scratch/` and an `ln` of a repository path (`ln -s ../x .github/y`) stay allowed.
  `link ~/.bashrc x` and `cp -l ~/.bashrc x` are refused because a bash write of the link (`echo x >> x`) writes
  the startup file, which the extension's hard-link check, reading only the write and edit tools, never sees.

The write and edit tools (round 2's review, finding 2, and audit, finding S1): a fourth guarded group holds
`~/.local/state/dot-agent-deck/telemetry/bin` (the first entry of every role's PATH), `~/.local/share/claude` (the
versions `~/.local/bin/claude` links to) and `~/.local/lib/node_modules` (the npm prefix where pi's `cli.js`, the
target of `~/.local/bin/pi`, lives), with links followed and hard links compared as for the other groups. A write
there replaces the program every role starts, and a changed `cli.js` could load without this extension. The rest
of `~/.local/share` and `~/.local/lib` stays writable. These are a second layer: the real boundary for the agents'
own programs is agents-host, which installs them root-owned and read-only for the agents' user.

What stays out of reach, added to the list above:

- A hard link deeper than one level under a guarded directory: the check compares only the guarded files and the
  entries directly under each guarded directory, so a hard link to `~/.local/lib/node_modules/<pkg>/dist/x.js`
  or `~/.local/share/claude/versions/<v>` is not compared (a write through its path or a symlink is refused).
- The check-to-write race covers the hard-link check too: a bash `ln` made between the check's `stat` and the
  tool's write is not seen, as a link made between the path check and the write is not.
- A hard link made by a spelling `patterns[74]` does not read (a glob not starting with a dot, a variable, a
  `cd` into the home, another tool such as `python3 -c 'os.link(...)'`) and then written by bash.
- A download piped into a shell behind a wrapper the sink does not list (`| doas bash`, `| busybox sh`), or
  through more than two wrappers.

### Round 3 of the review and audit (issues #958 and #978)

No pattern is added and no index moves; `patterns[64]` and `[74]` are widened in place, each with no new shape
exception, and each passes the node timing check.

- `patterns[64]`: any blank, a newline included, may follow the pipe (`curl x |` with `env bash` on the next
  line; the text before the pipe still holds no newline), and a wrapper may be named by its path
  (`| /usr/bin/env bash`), read with the same path run as the sink's own.
- `patterns[74]`: the `cp` option that makes a link names `l` or `s` in a cluster (`cp -l`, `cp -s`, `cp -as`), or
  is a long option starting `--l` or `--sy` (`--link`, `--l`, `--li`, `--symbolic-link`); the run before the
  letter leaves out both `l` and `s`, so the two runs cannot split the same text. A symbolic link is refused for
  the same reason as a hard link: a bash write of it writes the startup file.
- The `perl` window of `patterns[70]` stays as round 2 recorded it: the `-i` cluster is read among up to eight words
  before and after it, and a `-i` farther away is out of reach.

## Amendment (2026-12-14, issue #999): the repository's own git configuration

Every role of a unit shares one clone, so a key written to the repository's `.git/config`, `.git/config.worktree`
or a linked worktree's `.git/worktrees/<name>/config.worktree` runs a program for the next role's git and the
maintainer's. #978 left the repository configuration open because `make git-hooks` must keep setting the hooks
path (ADR 0052's amendment of the same date records the Claude Code side).

One pattern is appended to `patterns`, which both roles read, as `patterns[75]`, so every earlier index stays as
cited above. It passes the shape check with no new exception (the list keeps its eight) and the node timing check
of the #979 amendment above.

- `patterns[75]`: `git` (by path too, behind up to eight git options, `-C <dir>` and `--git-dir=.git` among them)
  `config`, then up to eight options with an optional operand or the subcommand `set` (`--local`, `--worktree`,
  `--add`, `--replace-all`, `-f .git/config`, `--file .git/config`), then a key that makes git run a program,
  optionally quoted, then a blank and a value: `core.hooksPath`, `core.fsmonitor`, `core.sshCommand`,
  `core.editor`, `core.pager`, `alias.<name>`, `filter.<driver>.clean`, `smudge` or `process`,
  `diff.<driver>.textconv` or `command`, `credential.helper` and `credential.<url>.helper`, `include.path` and
  `includeIf.<condition>.path`. Every letter of a key is a two-letter class (`[Cc][Oo][Rr][Ee]`), so every case
  git reads alike is refused; JavaScript and RE2 share no inline case flag the list could use. The runs inside a
  key (`alias.`'s name, a driver, a URL, an `includeIf` condition) are bounded at 256 bytes and end at a blank or
  a quote. A read stays allowed, since a key followed by no blank and value is a read: `git config core.hooksPath`,
  `git config --get credential.helper`, `--list`, `--get-regexp alias`; so do a harmless key
  (`git config user.name x`, `git config branch.x.description foo`), `make git-hooks` and `make worktree`, whose
  own `git config` runs inside make, where no pattern reads it. A key followed by anything after a blank reads as
  a write, so a read with a redirect after it (`git config --get core.hooksPath 2>/dev/null`) and a command whose
  text names a write (`git commit -m "... git config include.path ..."`) are accepted false refusals: write the
  message with `git commit -F` or `gh pr create --body-file`.
- Since the review of round 1 (round 2 of the issue), `patterns[75]` also reads `diff.external`, `gpg.program`,
  `gpg.<format>.program` and `gpg.ssh.defaultKeyCommand`, which run a program on every plain `git diff` or
  signed commit, and five patterns follow it, `patterns[76]` to `patterns[80]`, so every earlier index stays as
  cited. All six pass the shape check with no new exception (the list keeps its eight) and the node timing check.
  - `patterns[76]`: the same `git ... config` prefix, then a key word that opens with a letter and holds a
    backslash, or a quote followed by a quote, a letter, a digit or a dot (`core.hooksPath""`,
    `core.hooks''Path`, `core\.hooksPath`): bash removes both before git reads the key, so the key is one
    `patterns[75]` refuses. A quoted whole key (`git config 'user.name' x`) stays allowed.
  - `patterns[77]`: git's own editor of the configuration and, since round 3, a section rename: `git ... config`,
    then up to eight options, each with an optional operand as in the `git` prefix (`--local`, `--worktree`,
    `-f .git/config`, `--file .git/config`), then `-e`, `--edit`, the `edit` subcommand, `--rename-section` or the
    `rename-section` subcommand, followed by a blank, a separator, a quote, an `=` or the end, in any scope. git
    takes the `edit` subcommand only as the first word after `config` (`git config edit --local`) and rejects
    `git config --local edit`; the pattern reads `edit` behind options too, which refuses more than git runs.
  - `patterns[78]`: a quoted git word before `config` (`"/usr/bin/git" config`, `'git' config`) or a quoted
    `config` after git (`git "config"`, `git 'config'`), whatever follows.
  - `patterns[79]`: the shell writers of `.git/config`, `.git/config.worktree` and
    `.git/worktrees/<name>/config.worktree` (relative, through `../../` or absolute): a redirect (`>`, `>>`, `>|`,
    `&>`), `tee`, `sed -i` or `--in-place`, `cp`, `mv` or `install`, mirroring `patterns[66]` and `[71]` for
    `~/.gitconfig`. A copy from the file (`cp .git/config x`) is an accepted false refusal; `cat .git/config` and
    `grep x .git/config` stay allowed.
  - `patterns[80]`: `dd ... of=` and `perl` with an `-i` cluster before the same paths, as `patterns[70]` reads
    them for the home's files.
- Since the audit and review of round 2 (round 3 of the issue), `patterns[75]` also reads the programs a fetch or
  a push starts and every editor key: `core.gitProxy`, `protocol.<name>.allow` and `protocol.allow` (which let an
  `ext::` URL run its command), `url.<base>.insteadOf` and `pushInsteadOf` (which rewrite a later fetch's URL into
  one), `remote.<name>.uploadpack` and `receivepack`, and any key ending in `.editor` (`sequence.editor` too).
  `patterns[76]` now wants the rest of the key, a blank and a value after the quote or backslash, the way
  `patterns[75]` wants a value, so a lone read with a quoted regex (`git config --get-regexp 'core\.hooksPath'`,
  `'alias\.'`, `'gpg\.'`) stays allowed. `patterns[77]` reads `--edit` behind options and their operands
  (`git config --local --edit`, `git config -f .git/config --edit`) and the section rename, above: writing `x.external` and renaming `x` to `diff` sets `diff.external` with no key pattern
  reading it. One pattern follows, `patterns[81]`: `git ... remote`, up to four options, `add` or `set-url`, up to
  eight words (`--push`, the name) and an `ext::` URL, optionally quoted; `git remote -v`, `git remote get-url
  origin` and `git fetch origin` stay allowed. Every pattern passes the shape check with no new exception (the list
  keeps its eight) and the node timing check.
- Since the audit and review of round 3 (round 4 of the issue), no new index; the list still passes the shape check
  with its eight exceptions and the node timing check:
  - `patterns[75]` also reads a write of the remote's URL, `remote.<name>.url` and `pushurl` (a fetch or a push
    runs an `ext::` URL; a read without a value, `git config --get remote.origin.url`, stays allowed), and a key
    quoted whole and read to its closing quote, bounded at 256 bytes, whose last word is one of the keys' last
    words (`insteadOf`, `pushInsteadOf`, `uploadpack`, `receivepack`, `url`, `pushurl`, `clean`, `smudge`,
    `process`, `textconv`, `command`, `helper`, `path`, `program`, `editor`, `allow`), so a subsection holding a
    blank (`"url.ext::sh -c touch x.insteadOf"`, `'url.ext::sh -c x.insteadOf'`, `"remote.a b.uploadpack"`) is
    refused. The camelCase `uploadPack` and `receivePack` were already refused, every letter being a class.
  - `patterns[77]` reads the verb word with a quote or a backslash anywhere in it (`'edit'`, `"edit"`, `e''dit`,
    `e\dit`, `--e''dit`, `'rename-section'`, `'rename'-section`, `--rename''-section`) and an abbreviated long
    option, since git takes any unambiguous prefix of one: `--ed` and `--edi` for `--edit`, and `--ren` followed by
    up to sixteen letters, dashes, quotes or backslashes for `--rename-section` (`--ren`, `--rename-sec`).
  - `patterns[81]` refuses every `git remote add` and `set-url`, whatever the URL, with a quote or a backslash
    anywhere in the verb word; it refused only an `ext::` URL before. Claude Code's `Bash(*git *remote *add *)` and
    `Bash(*git *remote *set-url*)` refuse the same verbs written plainly: Claude Code's matcher reads a verb word
    literally, and its quote rules spell only the empty pairs `''` and `""` on a `git ... config` line, the quoted
    `git` and `config` words (`git" `, `git' `, `"config"`, `'config'`) and a trailing quote after `edit` or
    `rename` (`edit'`, `edit"`, `rename'`, `rename"`), so a verb or option word split by quotes
    (`git remote 'add' upstream https://example.com/r.git`, `git remote se''t-url origin ...`, `git config ed"it"`,
    `git config --e"dit"`, `git config ren'ame'-section x diff`) and a whole quoted option word (`git config "-ze"`,
    `git config '-e'`, `git config "-ef"`) are refused by pi alone and stay out of Claude's reach (ADR 0052); a
    quoted long `--edit` (`git config "--edit"`, `git config '--edit'`) is still refused in Claude, by the `--ed`,
    `edit"` and `edit'` rules.
    `git remote -v`, `git remote show origin`,
    `git remote get-url origin` and `git fetch origin` stay allowed.
  - Accepted false refusals, added to those above: every `git remote add` and `set-url`
    (`git remote add upstream https://example.com/r.git` included); a quoted key with a value whose last word is
    one of the last words above, harmless or not; a text or log search whose searched text holds a blank before
    `git config`, then a key fragment, a blank and another word (`rg 'run git config protocol.ext' docs`,
    `git log -S 'run git config protocol.ext' --oneline`); with a quote right before `git` the pattern's leading
    boundary does not match, so `rg 'git config protocol.ext' docs` stays allowed in pi.
- Since the review of round 4 (round 5 of the issue), no new index; the list still passes the shape check with its
  eight exceptions and the node timing check. `patterns[77]` reads `e` inside a single-dash short-option cluster,
  which git reads letter by letter (git 2.53.0 opens the editor for each): its short branch is now a dash, any
  `l`, `z`, quote or backslash characters, then `e` and the rest of the word, so `git config -ef .git/config`,
  `-ef.git/config`, `-ez --local`, `-ze --local`, `-et bool --local`, `-zef .git/config` and `git config --local -ze`
  are refused. Only `l` and `z` stand before the `e` because `-f` and `-t` take the rest of the cluster as their
  operand. `git config -l`, `-z -l`, `-lz`, `--get -z user.name` and `--list --show-origin` stay allowed, and a long
  option (`--get`, `--replace-all`, `--type`) never reaches the branch, which wants a letter after the single dash.
  Accepted false refusal: a single-dash word of `l` and `z` letters, then `e`, among the `git config` command's
  words (`git config --get user.name -lexical`), and a pipe written with no blank before it after a long option,
  `git config --list|grep -ei x`, since the option word's `-\S*` reads `--list|grep` as one word and the
  pattern goes on to `-ei`.
- The extension refuses the write and edit tools a path whose last components are `.git/config`,
  `.git/config.worktree` or `.git/worktrees/<name>/config.worktree`, as written (resolved against the working
  directory, dot segments normalised) and with its links resolved, for a reason of its own; the comparison ignores
  case, for a checkout on a case-insensitive file system. No repository root is known to the extension, so the
  files are found by their path's shape. A read of them stays allowed.

What stays out of reach: `pager.<cmd>`, `core.askPass` and `merge.<driver>.driver`: a pager runs only when git
writes to a terminal, which the agents' git never does, `core.askPass` only when git prompts for a credential, and
a merge driver only for a path a `.gitattributes` line names, a tracked file the diff shows; other keys not named
here; a write of the file by a program the patterns do not name, or through a path or key held in a variable; a
quote or a backslash inside the `config` word (`co"nfig"`, `co\nfig`); a key or a verb after more than eight
options or option operands, since `patterns[75]`, `[76]` and `[77]` bound the option group at eight
(`){0,8}`, the bound the shape check holds every group repeat to); and a
hard link to one of the files written with the file tools (the inode comparison covers the home's guarded paths
only). `git config --unset` stays allowed on purpose: it removes a value and runs nothing. The boundary stays
agents-host.

The principle, since round 4 the last round that chases a spelling: these patterns are a second layer that matches a
command's text, not what the shell makes of it. A determined shell spelling stays out of reach: a backslash in
Claude Code's rules (ADR 0052), a key or a verb held in a variable, `eval`, a here-string, more than eight options in
pi, a `-c` given per command (`git -c core.hooksPath=... <cmd>`). A gap of that kind found later is recorded here,
not chased with another pattern. The gate is the maintainer's review and merge of every pull request, and the
agents-host notes, where a per-role clone or a root-owned configuration closes the shared file itself.

## Amendment (2026-12-14, issue #946): pi runs in a sandbox, and the refusal is the second layer

The amendments above say the refusal is not a boundary: pi ran as the VM's one user, so the keys file, the App's
token file and other processes' environments stayed readable to a program the tester or the reviewer wrote,
and only a separate uid or narrowed egress would change that. A separate account was ruled out (issue #946,
the maintainer's decision of 2026-12-14: the deck refuses a client of another user, and the workspace share
keeps no file owners). Since 2026-12-14 pi starts in a sandbox instead, as the same user: `pi-tester.sh`
hands over to `pi-enter.sh` (installed as `enter/pi`), whose last step runs `pi-sandbox.sh` through
`sudo -n`. agents-host installs and owns it, root-owned, as
`/usr/local/lib/shift2eu/pi-tester/pi-sandbox.sh`; this repository holds no copy, and a change to it is
agents-host's.

- **The sandbox is the first layer of CLAUDE.md rule 3 for pi; this refusal is the second.** pi and every
  program it starts run in mount, process-id and IPC namespaces of their own, with no-new-privs and every
  capability dropped, so `sudo` and every set-user-ID program fail and no process outside, nor its
  `/proc/<pid>/environ`, is visible. The home is an empty tmpfs with only `~/.pi` (read-write),
  `~/.local/bin`, `~/.local/lib`, `~/go/bin` and `~/.gitconfig` (read-only), a Go module cache and build
  cache of the sandbox's own, the deck's usage file (read-write, when the deck names one under the home)
  and, for the reviewer alone, the read-only token below put back. The VM user's `~/.config` (the App's
  write token, the deck's `daemon.env`, the notifier's key), `~/.ssh` and `~/.claude` are in neither
  sandbox; the tester has no `~/.config` at all. `/tmp` and `/var/tmp` are a folder of this start's own on
  disk (`/var/lib/shift2eu/pi-sandbox/tmp/<pid>`), seen by no other start, and a later start removes it
  once its process is gone.
- **The deck's sockets are not in it.** `dot-agent-deck` there is a stand-in that reaches a relay, which runs
  `work-done` and the deck extension's reporting calls and refuses every other deck command
  (`dot-agent-deck: refused in the pi sandbox ...`): the deck starts any command a pane asks for, so direct
  access to its sockets would undo the rest.
- **GitHub.** The tester has no `gh` credential and no GitHub credential. The reviewer alone gets, when
  agents-host has put it there, a read-only installation token at the App token's own path,
  `~/.config/shift2eu/agents-app-token`, so a token found at that path inside the reviewer is the read-only
  one; without it the reviewer has no GitHub credential at all. Its permissions (contents, pull requests,
  issues, checks, commit statuses, metadata; no Actions, so no job logs) are agents-host's installation
  configuration, rechecked there when they change. The reviewer can read that token and, egress being
  open, send it out. The agents' own (write) token is in neither role's sandbox.
- **What the sandbox does not do.** The workspace share stays writable, all of it, the main checkout's `.git`
  included, so what a pi role writes there (test code, a project setting, `.git/config`) is later read or run
  by roles outside the sandbox; the issue #999 amendment above refuses pi's own direct writes of the config
  files and of the git configuration keys that run a program, a lexical second layer that a program pi writes
  gets past. Network egress is not limited. Other panes' terminals under `/dev/pts` stay
  the user's, so a program pi runs can write to and read from them. The tester and the reviewer share `~/.pi`
  and the sandbox's Go caches: the sandbox is between pi and the VM user's files, not between the two roles.

The refusal, its lists and the wrapper's checks are unchanged, and the earlier amendments' limits (lexical
patterns, a program pi writes gets past them) still describe the refusal; what those amendments say about the
files a program of the tester's could read was the state before this amendment. The decision stands.

## Amendment (2026-12-15, issue #1021): the tester's branch, ref, worktree and prune refusals

The sandbox amendment above leaves the workspace share writable, the main checkout's `.git` included, so a tester
that followed an instruction embedded in text it read could delete a branch every unit shares (`git branch -D`) or
prune the worktrees (`git worktree prune`). `reviewerPatterns` refused these writes for the reviewer since issue
#784; `patterns`, the list both roles read, did not, and only the tester's prompt and CLAUDE.md rules 4 and 8 kept
the tester away. There have been no incidents. The tester commits and pushes its own branch, but it never needs to
delete, move, copy or force a branch, write another ref directly, or add, remove or prune a worktree.

Three patterns are appended to `patterns`, as `patterns[82]` to `patterns[84]`, so every earlier index stays as cited
above (the shape check's exceptions name `patterns[5]`, `[9]`, `[37]` and `[43]` by index). All three reuse the
pieces of `reviewerPatterns[0]` and `[4]`: the boundary before the command word, an optional path, quotes or
backslashes between the letters of `git` and `make`, git's own options with an optional operand (`-C <dir>`,
`-c k=v`, `--git-dir=.git`) bounded at eight, and git's dashed programs (`git-branch`, a git-core path,
`$(git --exec-path)/git-branch`). Unlike the reviewer's prefix, an option word and its operand are read as bash
reads a word: plain text mixed with up to eight quoted strings (blanks inside them too) and backslash escapes
(`git -C "/a b" branch -D x`, `-C ../"a b"`, `-C a\ b`, `-C '/a'/'b c'`, `--work-tree="/a b"`), so the word after
them is read as the verb. An option word or operand ends at a blank, `;`, `&`, `|`, `(`, `)`, `<`, `>` or a
backtick, so `git remote -v|grep 'origin'` is the read it looks like. `reviewerPatterns` is unchanged, and so is the extension. All three pass the shape check with no new
exception (the list keeps its eight), and the answers of `TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes`
are unchanged.

Quoting is read inside every refused word, not only around it (the review of the tester's second table): bash removes
quotes and backslashes before git or make reads the word, so `git br''anch`, `git 'bran'ch`, `git br\anch`,
`git "update-"ref`, `git g''c`, `git stash dr''op`, `git work''tree prune` and `make work''tree` are the plain
words. Every letter of a refused verb, subcommand, target and option name is therefore followed by a run of quotes,
backslashes and `$` (`[$'"\\]*`), and each such word after `git` may open with any run of `$`, quotes and
backslashes (`make`'s target with `$` and a run of quotes), so ANSI-C quoting
(`git branch $'-D' x`, `git worktree $'prune'`, `git ''$'gc'`, `git $''$'gc'`, `git branch ''$'-D' x`,
`make $'worktree'`) and empty quotes before or after a dash
(`git branch -''D x`, `-""D`, `""-D`, `--''delete`, `git push origin -''-delete x`, `git push origin '':x`,
`git switch -''C`, `git checkout -''B`, `git tag -''d`) read as the plain spelling too. The runs are unbounded, as the
`git` and `make` words' already were; each run stands between two mandatory letters, so the shape check reads no
new finding. The quoted options and values the tester writes stay allowed, since a refused word must stand where git
reads its verb or option: `git log -S'x'`, `git log --format='%h %s'`, `git -C "/w/.worktrees/fix-1-x" status`,
`git -C "/a b" log --oneline`, `git commit -m "remove the gc step"`.

- `patterns[82]`: `git` and then, the verb or subcommand quoted or escaped as a whole or inside (`git 'gc'`,
  `git "update-ref"`, `git worktree 'prune'`, `git sym''bolic-ref`):
  - `update-ref`, `symbolic-ref`, `prune` and `gc`, in any form;
  - `worktree` `add`, `remove`, `prune`, `move`, `repair`, `lock` and `unlock`; `remote` `prune`, `remove`, `rm`,
    `rename`, `set-head` and `set-branches` (the review's rows: each rewrites or deletes the remote's tracking refs
    or its configuration); and `reflog expire` and `delete`, behind up to eight options of the group word;
  - after `worktree`, `remote` or `reflog`, any word of letters and dashes holding a quote or a backslash, or
    opening with `$` (`git worktree a''dd`, `git worktree \add`), the arm `reviewerPatterns[0]` reads them with;
  - `branch`, up to eight words of any kind (options, their values, names), then a word that is a short cluster
    holding `d`, `D`, `m`, `M`, `c`, `C` or `f` (`-d`, `-D`, `-df`, `-M`) or a long option that git reads as
    `--delete`, `--move`, `--copy` or `--force` (`--d...`, `--mo...`, `--cop...`, `--forc...`: the shortest
    prefixes git does not read as another option of `git branch`), with quotes, backslashes and `$` around and
    between the dashes (`git "branch" "-D" x`, `git branch -\D x`, `git branch --'delete' x`, `git branch $'-D' x`).
    Unlike the reviewer's branch arm it leaves the creation of a branch and the upstream options (`-t`, `-u`,
    `--set-upstream-to`, `--edit-description`) to the tester; the issue names the delete, move, copy and force
    options only.
- `patterns[83]`: `make` or `gmake` (spelled as `reviewerPatterns[4]` reads `make`), an optional run of up to 512
  characters of options and variables (`make -C dir worktree`, `make BRANCH=x worktree`), then the target
  `worktree`, quoted as a whole or inside (`make "work"tree`, `make w''orktree`, `make $'worktree'`), followed by a
  blank, a separator, a quote or the end. `make git-hooks` and every other target stay allowed. This supersedes the
  issue #999 amendment's sentence that leaves `make worktree` allowed: `make worktree` is now refused for both
  roles, the tester through `patterns[83]` and the reviewer through `reviewerPatterns[4]`, as before.
- `patterns[84]`, added after the audit of the tester's first table (its rows M1, M2, L1 to L8) and widened after
  the review of its second: the other ways the same refs are deleted or rewritten, behind the same `git` prefix:
  - `prune-packed`, `repack`, `maintenance` and `pack-refs`, in any form, and `stash drop` and `stash clear`;
  - `fetch` with a `<src>:<dst>` refspec, the arm `reviewerPatterns[0]` reads it with (`git fetch origin
    main:main`, `git fetch . +HEAD:refs/heads/main`; a `:` followed by `/`, a URL's, stays allowed);
  - `tag`, up to eight words, then `-d` in a short cluster or `--d...`;
  - `push`, up to eight words, then a delete refspec (`:x`, `+:x`, `'':x`), `-d` in a short cluster, `--de...`
    (`--dry-run` stays allowed), `--mi...` (`--mirror`, which deletes every remote ref the local repository does
    not have) or `--pru...` (`--prune`; `--progress` and `--porcelain` stay allowed); `push` behind up to eight
    options to a local path, a word opening with `.`, `/` or `file:` (`git push . HEAD:refs/heads/main`,
    `git push ./ HEAD:x`, `git push /w/.git :x`), since a push into the shared clone writes its branches directly;
    and `push` with `--repo` (or an abbreviation, `--rep...`) whose value, after `=` or a blank, opens with `.`,
    `/` or `file:` (`git push --repo=. HEAD:refs/heads/main`), the same local push behind an option;
  - `switch` or `checkout`, up to eight words, then `-C` or `-B` in a short cluster or `--force-c...`
    (`git switch -c x` and `git checkout -b x` stay allowed);
  - `fetch`, `pull` or `remote` (`remote update`), up to eight words, then `-p` or `-P` in a short cluster or
    `--pru...` (`--prune`, `--prune-tags`), which delete the remote-tracking refs or the tags the remote no longer
    has (`--progress` stays allowed);
  - git's `-c` or `--config-env` (`=` or a blank after it) naming an `alias.` key, in any case and with quotes
    inside (`git -c alias.x='branch -D' x`, `git -c ALIAS.x='gc' x`, `git -c 'alias.x=gc' x`,
    `git --config-env=alias.x=V x`), the alias piece of `reviewerPatterns[0]`: an alias runs any verb under a
    name no pattern reads. `git -c core.pager=cat log` and `git -c color.ui=never diff` stay allowed.

The second review round (reviewer and auditor) found the quoting above read only where a pattern named a letter, so a
quote inside an option cluster or a long option's prefix (`git branch -q''D x`, `--m''ove`, `git push -q''d`,
`git fetch -q''P`, `git push --re''po=.`), a quoted option word of git's own (`git '-C' /w branch -D x`,
`git -c'' alias.x=gc x`, `git '--config-env' alias.x=V x`) and a partly quoted operand (`git -C ../"a b" branch -D
x`) still reached the write. Rather than weave every letter of every cluster, two general rules and one widened
prefix close them, and two patterns are appended, `patterns[85]` and `patterns[86]`, so every earlier index stays:

- the option and operand reading of the prefix above, in `patterns[82]` and `[84]`;
- `patterns[85]`, after `git`'s prefix: an option word of git's own that opens with a quote, a backslash or `$`
  before its dash, or that holds a quote or a backslash anywhere up to its first `=`, or anywhere in a word with
  no `=` (`git '-C' /w`, `git "-c" ...`, `git -c'' ...`, `git -c" "alias...`, `git '--git-dir=/w/.git' ...`,
  `git -C"$W" status`, `git -c"core.pager=cat" log`); and, after the verb `branch`, `push`,
  `fetch`, `pull`, `tag`, `switch`, `checkout` or `stash` (quoted inside too) and up to eight words, a word of
  the same kind (`git branch -q''D x`, `git branch -q\D x`, `git branch --f''orce`, `git push origin --d''elete
  x`, `git tag -f''d v1`, `git switch -q''C`, `git branch ''$'-D' x`). Normal work writes no quote inside an option
  word up to its `=`, and a quoted value after the `=` stays allowed (`git branch --format='%(refname)'`,
  `git push --push-option='ci.skip'`);
- in `patterns[84]`: `stash pop` and `stash branch` beside `drop` and `clear` (the stash stack is shared by every
  worktree: use `git stash apply <sha>`); `filter-branch`, `send-pack`, `fast-import` and `replace` as verbs;
  `git tag -f` in a short cluster and `--forc...` (`--format` stays allowed); and the `-c` or `--config-env` key
  `include.` or `includeIf.` beside `alias.`, any case, since an included file can define an alias;
- `patterns[86]`: an assignment to `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT` or `GIT_CONFIG_KEY_<n>` anywhere,
  text included, and `HOME=` before a `git` word in the same command (up to eight words between): each hands git
  a configuration, an alias among it, that no `-c` names.

Both new patterns pass the shape check with no new exception (the list keeps its eight), and the answers of
`TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes` are unchanged.

What these patterns refuse of `git push` is a ref deleted through push (`--delete`, `-d`, a `:x` refspec, `--prune`,
`--mirror`) and any push to a local path; an ordinary overwrite through push stays allowed, since the tester pushes
its own branch: `git push origin +HEAD:refs/heads/main` is not refused here, and the remote's branch protection and
the maintainer's review are what hold `main`.

The tester keeps: `git add`, `git commit` (`--amend` too), `git push origin HEAD`, `git push -u origin <branch>`,
`git push --force-with-lease origin HEAD`, `git push origin HEAD:<branch>`, `git fetch origin`, `git fetch origin
<branch>` and `pull/N/head`, `git checkout -b`, `git switch -c`, `git switch <branch>`, `git stash push`, `list`,
`show -p` and `apply` (`stash@{0}` or a SHA), `git tag -l` and `--list`, `git rebase origin/main`,
`git pull --rebase origin main`, `git status`, `diff`, `log` and `show`, `git branch` alone, `--show-current`, `-a`, `-r`, `-l`,
`-v`, `-vv`, `--list`, `--merged`, `--points-at` and `--contains <commit>`, `git worktree list` (`--porcelain` too),
`git reflog`, `git reflog show`, `git remote -v` and `show`, `git show-ref`, `git for-each-ref`, a `-C` path whose
name holds a refused word (`.worktrees/fix-1021-tester-ref-refusals`), and a refused word as an argument (`git log
--grep=prune`, `git log -- worktree.go`, `git commit -m "remove the gc step"`).

Accepted false refusals, added to those above: a quoted or escaped word after `git worktree`, `remote` or `reflog`
(`git worktree 'list'`); every `git push` to a local path, a dry run included, and every `git repack`,
`maintenance` or `pack-refs`, read-only modes included; a `git branch` line whose later word, a quoted value included, opens with a dash and one of
the refused letters (`git branch --format '%h -d'`); a command whose text names one of these writes
after a blank (`git commit -m "... git branch -D x"`): write the message with `git commit -F`; `git symbolic-ref
--short HEAD`, a read: use `git rev-parse --abbrev-ref HEAD`; a `git fetch` of a URL with a port
(`https://example.com:8443/r.git`) or of an scp-style `host:path` URL (`git@example.com:o/r.git`), and a quoted
wildcard refspec (`git fetch origin 'refs/heads/*:refs/heads/*'`), as the reviewer's amendment records for its own
fetch arm: fetch through the remote's name; `make -C worktree check`, a directory named `worktree`; a `git push`
with `--mirror`'s or `--prune`'s abbreviation in a dry run (`git push --mi --dry-run origin`); a quoted `$` or a
`$` between the letters of a refused word that bash would expand (`git bran$x`); a word opening with `$` after
`git worktree`, `remote` or `reflog` (`git worktree $'list'`); a `:` in a fetch option's value
(`git fetch --filter=blob:none origin`, `--filter=tree:0`), read as a `<src>:<dst>` refspec; `git stash -m drop`,
a message after `-m` without `push`: write `git stash push -m drop`; an option word of git's own that opens with
a quote, a backslash or `$` before its dash, or holds a quote or a backslash anywhere up to its first `=` (or
anywhere in a word with no `=`) (`git -C"$W" status`: write `git -C "$W" status`; `git -c"core.pager=cat" log`:
write `git -c core.pager=cat log`); after `branch`, `push`, `fetch`, `pull`, `tag`, `switch`,
`checkout` or `stash`, such an option word up to eight words on (`git tag -a v1 -m'msg'`,
`git stash push -m"wip"`: write the value as a word of its own), a piece of a quoted operand with a blank whose
later piece opens with a dash and holds a quote included, and a quoted value written as its own word that opens
with a dash (`git tag --sort '-v:refname'`, `git tag -l --sort '-v:refname'`,
`git branch --format '-%(refname)'`): write the value attached to its `=` (`--sort=-v:refname`); an assignment
to `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT` or `GIT_CONFIG_KEY_<n>` written as text (`rg 'GIT_CONFIG_COUNT='`:
search with the grep tool), inside a commit message too (`git commit -m "docs: note GIT_CONFIG_COUNT= and HOME=
before git"`: write the message with `git commit -F`); and `HOME=` before any `git` word in the same command
(`HOME=/tmp git status`), a quoted `git` word of another program included (`HOME=/tmp echo "git status"`).
`git stash pop` and `stash branch` are intended refusals, not false ones (`patterns[84]` above).

What stays out of reach, as for every pattern of this list: a verb or option held in a variable, `eval`, more than
eight words before the branch option or eight options before the verb, a write made by a program the tester writes,
and a direct write of `.git/refs`, `.git/packed-refs` or `.git/worktrees` by a shell command or the file tools. Out of
reach too: an escape inside ANSI-C quotes that spells a letter or a dash (`git branch $'\x2dD' x`,
`git $'\x67c'`), a command word or a verb produced by a substitution (`$(which git) branch -D x`,
`git $(echo gc)`), a brace expansion that builds a refused word (`git {gc,}`; the reviewer's list refuses those), an
alias defined in a configuration file the tester did not write
through `-c` (`~/.gitconfig` and `.git/config` are refused as writes by the issue #978 and #999 amendments), a
`--repo` value that does not open with `.`, `/` or `file:` but names the shared clone (a relative path such as
`w/.git`, or `~/...`), and a push whose refspec rewrites a branch the tester may not write
(`git push origin +HEAD:refs/heads/main`, see above). Out of reach too, after the second review round: a parameter
expansion inside a word (`git bran${x}ch -D x`, `make work${x}tree`, `git push --repo=$PWD/.git HEAD:x`); a
backslash-newline line continuation inside or between the words; a ninth option before the verb, a ninth word
before the refused option, or an operand with more than eight quoted or escaped pieces; a verb read from standard
input (`echo branch -D x | xargs git`); `HOME` or a `GIT_CONFIG_*` variable set by an earlier command
(`export HOME=.scratch; git x`), a plain `HOME=` assignment as its own command in the same line included
(`HOME=/tmp/h; git x`, `HOME=/tmp/h && git x`; refusing every `HOME=` would also refuse `grep -n "HOME=" Makefile`,
normal tester work), or through a wrapper the `HOME=` arm does not read past `;`; and an option word that
opens with a dash and then expands a variable (`git -C$dir branch -D x` is read, `git -$opt x` is not). The sandbox
and the maintainer's review remain the gate.

The same issue adds one sentence to the tester's prompt (`.dot-agent-deck.toml`): with the read-only share,
`git commit`, `stash`, `switch` and `reset` print `error: Unable to create '.../.git/packed-refs.lock'` and then
succeed; the tester treats that line as expected, carries on, and never reports it as a failure or works around it.
After the merge the maintainer carries the list into agents-host's copy and runs `make vm-pi-tester` (CLAUDE.md,
Multi-agent workflow); agents do neither step.

## Amendment (2026-12-16, issue #1032): the `$'`, `(` and `make` arms narrowed to what bash parses

On 2026-12-15 and 2026-12-16 the lists refused five read-only commands the tester and the reviewer ran (issue
#1032). The tester's `go test ./test/architecture/ -run '^(TestA|TestB)$' -v` and
`grep -n "^\t}$\|^\t}$" f | awk -F: '$1>6000'` were refused by `patterns[56]` as printing the environment; the
reviewer's `awk 'length($0)>110 {print ...}' f` by `reviewerPatterns[12]`, its `rg -n "make test-arch test" f` and
`rg -n "make cover|make test\b" ...` by `reviewerPatterns[14]`. Each cost the pane a retry, not its work. Three arms
are narrowed to the shape bash itself parses. Every refused row of the earlier rounds' tables still refuses against
the final lists (the issue removes no row, and the tests pass); a command outside those tables that the old anchor
refused may now be allowed, but each such shape the review found is a bash syntax error (`foo($'\x65nv')`,
`function`+newline+`f(...)`; an unclosed `$'` is not one of them, see below), a name bash rejects at run time (`function a\ b(...)`), or a re-parse whose target
no pattern guards (`eval "make dec\bk"`). Beside each allowed row the issue adds the nearest command the narrowed
pattern must still catch. Existing indexes are unchanged; the four new patterns (the long-name and the continuation
overflow, the re-parse pattern and its overflow, below) are appended to each list.

- **`patterns[56]` and `reviewerPatterns[12]`, the command-word arms** (the brace expansion and the ANSI-C or
  locale quote that build a printer's name, see the Open forms' accepted row "A brace expansion, an ANSI-C quote
  or a locale quote in a command word"):
  - the `$'` or `$"` tail is refused when the quote is followed by any character but a blank (a space, a tab or
    a newline), or by a closing quote of its kind within 512 characters, or by more than 511 characters (the
    bound keeps the arm linear), and a `$'` or `$"` at the end of the command is refused too (the tail reads
    `['"]([^ \t\n]|$)`). Only a `$'` or `$"` that a blank follows, with no closing quote of its kind and fewer
    than 512 characters after it, is allowed, and then only when no re-parse construct comes before it and fewer
    than 513 characters do (the re-parse pattern and its overflow, below). An unclosed `$'` is a syntax error only to the shell that parses it,
    not to a re-parse after expansion: in a double-quoted argument of `bash -c`, `sh -c`, `eval` or a pipe into
    a shell, the closing quote can come from an expansion (`q="'"; bash -c "$'env${q}"` makes the inner shell
    run `$'env'`, and `q='"'; eval '$"git'${q} push` runs `$"git" push`), so a literal closing quote cannot be
    required. The blank rule protects only the first word of a re-parse: a word built from `$'` and a blank starts
    with that blank, so it names no command, but a re-parse closes that word as one blank and reads what follows
    as new syntax, so `q="'"; eval "$' ${q};e${q}${q}nv"` hands eval `$' ';e''nv`, which runs the printer
    behind the `;`. A blank `$'` or `$"` after a re-parse word is the re-parse pattern's (below). The `'...$'` of `-run '^(...)$' -v` is followed by a space, and of
    the `grep`'s `"^\t}$\|^\t}$"` the first `$` is followed by a backslash, not a quote, and the closing `}$"` by
    a space, so both stay allowed;
  - the `(` anchor counts `(` as the start of a command only after a character that is not a letter, a digit or
    `_`, after a reserved word (`if`, `then`, `else`, `elif`, `fi`, `do`, `done`, `while`, `until`, `for`,
    `case`, `esac`, `in`, `select`, `function`, `time`, `coproc`), after `time` with one to four options, or
    after `coproc NAME` or `function NAME` (a name of up to 512 characters, read up to a space, a tab, a newline
    or a separator: `[^ \t\n;&|()<>`]{1,512}`), or after a backslash-newline earlier
    on the same logical line (`\\\n[^\n;&|()<>`]{0,512}` just before the `(`). Bash removes a backslash-newline
    before it reads words, so `ti\`+newline+`me(`, `i\`+newline+`f(`, `fun\`+newline+`ction f(`,
    `function \`+newline+`f(` and `function ff\`+newline+`ff(` are `time(`, `if(`, `function f(` and
    `function ffff(`, which open a command; the anchor cannot read every word a continuation splits, so a `(`
    within 512 characters after one (none of them a newline, `;`, `&`, `|`, `(`, `)`, `<`, `>` or a backtick)
    anchors whatever word precedes it, and a continuation followed by 513 or more such characters in one
    unbroken run is refused by the continuation overflow below, whatever follows. The two do not cover every
    distance: a run that one of the excluded characters splits falls outside both, so
    `function \`+newline+`<257 a>;<257 a>($'\x65nv')` is neither anchored nor refused. The shapes of that kind
    checked for this amendment are bash syntax errors or define a name bash rejects, so they run nothing; a
    `(` after a continuation is caught within the arm's 512 characters, or by the overflow's unbroken run,
    not at any distance. Awk's `length($0)` and the regex's `^(` hold no continuation
    and are text, not a subshell. A subshell, a function body still open a command: `({env,})`, `x; ($'env')`,
    `f() ({env,})`, `function f ({env,})` and `coproc c ({env,})` stay refused. The name class names bash's
    blanks rather than `\s`: JavaScript's `\s`, which the extension runs, is wider than bash's blanks (it also
    matches `\v`, `\f`, `\r`, U+00A0, U+1680, U+2000 to U+200A, U+2028, U+2029, U+202F, U+205F, U+3000 and U+FEFF), and
    bash takes every one of those as a character of the word, so `function a`+`\v`+`b({print,}env); a`+`\v`+`b`
    defines and runs a function whose name a `\s` class would have ended early, leaving the `(` unanchored. Go's
    RE2 `\s` is narrower (`[\t\n\f\r ]`), so the Go tests see `\v` and U+00A0 as the extension does only with
    this class.
  - a `coproc` or `function` name past the anchor's 512-character bound has an overflow pattern of its own,
    `\b(coproc|function)[ \t]+[^ \t\n;&|()<>`]{513}`, added at the end of both lists (`patterns[87]`,
    `reviewerPatterns[25]`) so that no earlier index moves: `function <600 a>($'\x65nv')` and
    `coproc <600 a>($'\x67it' push)` stay refused, as the 512-character overflow rows of `systemctl`, `git`, `gh`
    and `make` refuse a segment the bounded pattern cannot read whole. It reads a name up to a space, a tab, a newline or a separator, as the arm does: a name a
    backslash-newline splits, or a run of more than 512 characters after a continuation, is the continuation
    arm's or the continuation overflow's. Neither overflow is anchored to a command's start, so both refuse text
    too (below).
  - a backslash-newline followed by more characters than the continuation arm's 512 has an overflow pattern of
    its own too, `\\\n[^\n;&|()<>`]{513}`, appended the same way (`patterns[88]`, `reviewerPatterns[26]`):
    `function \`+newline+`<600 a>($'\x65nv')`, `cop\`+newline+`roc <600 a>(...)` and
    `ti\`+newline+`me<600 blanks>-p($'\x67it' push)` stay refused. The arm keeps its bound rather than dropping
    it, so every arm of the anchor stays bounded, as the cost tests expect of the others, and the overflow matches
    in one linear pass from each `\`+newline.
- **The re-parse pattern, `patterns[89]` and `reviewerPatterns[27]`, and its overflow, `patterns[90]` and
  `reviewerPatterns[28]`** (the auditor's round-6 finding, its option (a)): a `$'` or `$"` followed by a blank (a
  space, a tab or a newline) is refused when a re-parsing construct comes before it within 512 characters, newlines
  included (eval's string can hold a `;` or a newline, so the run crosses both):
  `` (\be['"\\]*v['"\\]*a['"\\]*l\b|\b(watch|tmux|screen|ssh|trap)\b|[ \t]-(([A-Za-z]{1,2}|[A-Za-z]{4,6}|[A-Za-df-z][A-Za-z]{2}|e[A-Za-wyz][A-Za-z]|ex[A-Za-df-z])c[abefhiklmnpqrstuvxBCEHPT]{0,4}[abefhiklmnopqrstuvxBCEHOPT]?|exec[abefhiklmnpqrstuvxBCEHPT]{0,4}[abefhiklmnopqrstuvxBCEHOPT]|c([abefhiklmnopqrstuvxBCEHOPT]|[abefhiklmnqrstuvxBCEHPT][abefhiklmnopqrstuvxBCEHOPT]|p[abefhiklmnopqrstvxBCEHOPT]|[abefhiklmnpqrstuvxBCEHPT]{2,4}[abefhiklmnopqrstuvxBCEHOPT])?)[ \t'"$`\\]|[ \t](["'\\]+-[A-Za-z'"\\]{0,12}|-[A-Za-z]{0,6}['"\\][A-Za-z'"\\]{0,11})c[A-Za-z'"\\]{0,6}[ \t$`\\]|--command\b|\b(system|popen)[ \t\n\x0b\x0c\r]{0,8}[\\("']|\bqx[ \t\n\x0b\x0c\r]{0,8}[^\w\s]|<<|<\()[\s\S]{0,512}\$['"][ \t\n] ``.
  The constructs are `eval` (with quotes or backslashes between its letters, `e""val`), `watch`, `tmux`, `screen`,
  `ssh` and `trap`, which hand a string to a shell; a `-c` option of any command, alone or anywhere in a short
  option cluster (`bash -c`, `sh -c`, `zsh -c`, `su -c`, `script -c`, `flock f -c`, `xargs sh -c`, `bash -lc`,
  `bash -ec`, `bash -exc`, `sh -exuc`, `bash -ce`, `bash -cx`, `xargs -I{} sh -ce`, `time bash -ce`,
  `script -cq`, `bash -co pipefail`, `bash -befhkmc`), followed by a blank, a quote, a backslash-newline
  (`bash -c\`+newline, coder round 15), a `$` that starts an unquoted expansion joined to the cluster
  (`bash -c$x "..."`, `bash -c${x} "..."`, coder round 16: bash expands it to nothing or to more option
  letters, and the next word is still the command string), a backtick or a backslash joined to the cluster
  (``bash -c`true` "..."``, `bash -c\x "..."`, `bash -c\e "..."`, coder round 17: bash removes the backtick
  substitution or the escape before it reads the options, so the next word is still the command string; the
  backslash subsumes the backslash-newline of round 15, and the terminators are now ``[ \t'"$`\\]`` in the first
  arm and ``[ \t$`\\]`` in the second), with a quote or a backslash in or before the cluster too, which quote
  removal drops (`bash -'c'`, `bash -"c"`, `bash -\c`, `bash -e'c'`, `bash "-c"`, `bash '-c'`: a second arm,
  `[ \t](["'\\]+-...|-[A-Za-z]{0,6}["'\\]...)c...`, which needs that quote or backslash, so `-exec` and `-cpu`
  stay spared), and `--command`; an interpreter's call that
  hands a string to `/bin/sh -c`, `system(`, `system "..."` (perl's form without parentheses, its quote escaped
  inside a double-quoted program too: `system \"`), `popen(`, with up to eight blanks before the
  parenthesis or quote, a blank here being any of perl's: a space, a tab, a newline, `\v`, `\f` or `\r`
  (`[ \t\n\x0b\x0c\r]`, coder round 16; JavaScript and RE2 read those escapes alike) (awk's `system()`, perl's `system`, python's
  `os.system(` and `os.popen(`, ruby's `system(`, C's `popen(`) and perl's `qx` with up to eight such blanks
  before any delimiter (`qx{...}`, `qx(...)`, `qx {...}`); a here-doc or a here-string, `<<` (`bash <<X`, `source /dev/stdin <<X`, `. /dev/fd/0 <<X`,
  `bash <<< "..."`), whose unquoted body or string bash expands and the shell it feeds parses again; and a process
  substitution `<(`, which `source <(...)`, `. <(...)` and `bash <(...)` read as a script.
  The `-c` arm (coder round 14, the reviewer's round-7 finding 2) reads a cluster as up to six letters (five
  before coder round 15), the `c`, and up to five letters. The letters before the `c` may be any letter, as before. The letters after it are only
  the single-letter options of bash and sh (`set`'s `a b e f h k m n p t u v x B C E H P T`, the invocation's
  `i l r s`) and `script`'s `q`, with `o` and `O`, which take a value, allowed only as the last letter
  (`bash -co pipefail "..."`). That spares go's flags whose name starts with `c`: `-count=1`, `-count 1`,
  `-cover` and `-coverprofile=x` hold an `o` before their end, and `-cpu 4`, whose `p` and `u` are both bash
  letters, is excluded by name (the arm with no letter before the `c` leaves out exactly the suffix `pu`), so
  `bash -cpu` alone is not read, while `bash -xcpu` is. Find's `-exec`, which runs its arguments without a shell,
  is excluded by name too (the letters `exe` before the `c` are read only with a letter after it, `-execx`), so
  `find . -exec grep -n 'x$' {} +` stays allowed, as does `-execdir`, whose `d` is no bash letter, while
  `find . -exec sh -c "..."` is read by its `-c`. Go has no regex lookahead (RE2), so both exclusions are written
  as alternatives that leave out one string each. Accepted false refusals of the arm, each followed later in the
  same command by a blank `$'` or `$"`: go's `-c` (compile the test binary), any other command's `-c` flag or
  cluster (`grep -c 'x$' f`, `wc -c f`, `head -c 100 f`, `cut -c 1-5 f`, `sort -c f`, `ls -lc f`, `git log -c f`,
  `git -c key=val`, `-cx`, and `cut -c$range f`, whose `$` the arm reads as an expansion joined to the cluster), a process substitution `<(` (`diff <(sort a) <(grep -n 'x$' b)`), a here-doc
  (`cat <<'EOF' | grep 'x$' f`; without the `f`, `cat <<'EOF' | grep 'x$'` is allowed, since the `$'` ends
  the command and no blank follows it), and a text search for `system(`, `system "`, `popen(` or `qx{` (`rg -n 'system\(' f`,
  then a `$'`); write the search with pi's grep tool, which these patterns do not read. The cluster's bounds keep
  it within the multiplied-runs rule beside the 512-character run, and the cost tests pass with no exception. The
  run after the construct is bounded to 512 characters; beyond that the overflow, `[\s\S]{513}\$['"][ \t\n]`,
  refuses any blank `$'` or `$"` that 513 or more characters precede, whatever they hold, so no `$'` escapes by
  distance. An overflow anchored at the construct
  (`<construct>[\s\S]{513}`) was tried and dropped: it refused the pinned 32 KiB commands of `find -exec` and
  `"/bin/bash" -c` repeated (`TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes`), which hold no `$'`. Both
  pass the shape check with no exception; node measures the pattern at most 7 ms and the overflow 26 ms over a 32 KiB
  command (`eval `, `<<< `, `bash -c `, `$'` and a run of a's repeated, a scratch probe), linear, the overflow's
  cost being its 513 characters per start. The issue's five commands hold no construct before a blank `$'` and
  stay allowed. Pre-existing and out of this pattern's reach: text piped into a shell (`echo e""nv | bash`), since
  the re-parse comes after the text; a script file written and then run (`bash file`); an interpreter's
  shell call this pattern does not name (perl's `exec "..."` and backticks, python's `subprocess` with
  `shell=True`), a call name split from its parenthesis, or `qx` from its delimiter, by more than eight
  blanks, and a backslash-newline inside the name (`sys\`+newline+`tem(`); a line
  continuation before the `-c` (`bash \`+newline+`-c "..."`), whose `-` the arm's leading blank does not reach,
  allowed before this branch too; a bare `-c` cluster (no quote or backslash in it) longer than the first
  arm's bounds, seven or more letters before the `c` or six or more after it (the shortest of each, checked in
  node: `bash -abefhkmc "$' x"` and `bash -cbefhkm "$' x"`, while `bash -abefhkc "$' x"` and
  `bash -cbefhk "$' x"` are read); a quoted or escaped cluster beyond the second arm's bounds. That arm,
  `c[A-Za-z'"\\]{0,6}` after the `c`, reads up to six characters there, the closing quote among them, and
  stops at seven (six letters and the quote): `bash '-cbefhk' "$' x"` is refused, `bash '-cbefhkm' "$' x"`
  allowed (as acbabc79 allowed it; the bare `bash -cbefhkm "$' x"` is the one acbabc79 refused). Before the
  `c` it reads up to twelve characters when the quote or backslash comes before the `-`
  (`["'\\]+-[A-Za-z'"\\]{0,12}`: `bash '-abefhkmnoprsc' "$' x"` is refused, `bash '-abefhkmnoprstc' "$' x"`
  allowed), and up to eighteen when it comes inside the cluster after up to six letters
  (`-[A-Za-z]{0,6}['"\\][A-Za-z'"\\]{0,11}`: `bash -abcdef'ghijklmnopqc "$' x"` is refused,
  `bash -abcdef'ghijklmnopqrc "$' x"` is not read by the arm), all checked in node; a backslash-newline inside
  the cluster (`bash -\`+newline+`c "..."`), allowed by acbabc79 too; and `declare -a "x=(...)"`, which expands its quoted value again. Every one of
  them was reachable without the `$'` prefix before this branch, as the quote-split
  open form (a command word split by quotes, `e''nv`, the Open forms' accepted row above; acbabc79 allows its
  `$'`-free equivalent, `q="'"; bash -c "e${q}${q}nv"`), so the pattern adds no
  capability by leaving them out, and the reasons name the re-parsers they list as examples ("such as"), not as the
  whole set.
- **`reviewerPatterns[14]`, the splice in a make word** (the issue #815 third round's *A splice in a make word*,
  above). After the `make` word a brace or a `$` refuses, as before; a quote now refuses unless a
  space, a tab or the end of the command follows it. A quote that ends a word is safe, but one that does not can
  close a string opened before `make` that `eval`, `bash -c`, `sh -c` or a pipe to `sh` parses again, joining the
  target back together: `eval "make v"m-delete` and `eval "make vm\-delete"` run `make vm-delete` and stay
  refused, with `make v''m-delete`, `make ""vm-delete`, `make {vm-,}delete`, `make ${x}vm-delete` and
  `make $'vm'-delete`. A backslash refuses unless a `b` follows it (`\\([^b]|$)`): the one exception is `\b`.
  Wherever plain bash or a re-parse (`eval`, `bash -c`, `sh -c`, a pipe to `sh`) removes the backslash, `\b`
  becomes a plain `b`, which only inserts a `b` into a word; where `printf` or `echo -e` reads it before a pipe
  to `sh` (`printf "make dec\bk" | sh`, `echo -e "make dec\bk" | sh`), it becomes a backspace byte (0x08)
  instead, which also stays in the word. No target `reviewerPatterns[4]` guards (`vm-*`, `deck*`, `worktree`,
  `agents-token`) holds a `b` or a backspace, and [4] anchors each at the start of a word, so inserting either
  never builds a guarded target (`make \bdeck` runs `make bdeck`, which no Makefile defines). A doubled
  backslash still refuses, since its first backslash is followed by a backslash, not a `b`: `make \\b` and
  `eval "make dec\\k"` (two backslashes, which the re-parse reads as `deck`) stay refused, with
  `eval "make dec\\\k"`, `eval "make dec\k"`, `eval "make d\eck"`, `eval "make v\m-delete"` and
  `eval "make age\nts-token"`; and `\b` cannot end a quote trick, since the quote rule still reads the quote after
  it: `eval "make dec\b"k` and `eval "make \b"deck` stay refused. **A guarded target that holds a `b` reopens
  this:** whoever adds one to [4] drops the `\b` exception in the same change. `rg -n "make test-arch test"
  .github/workflows/release.yml`, `grep -n "make check" Makefile` and the issue's fifth command,
  `rg -n "make cover|make test\b" Makefile mk/`, are allowed now. `reviewerReason` says so: it names the quote
  rule and the `\b` exception, and gives `rg -n "make test\."` as refused.
- **Unchanged:** `patterns[48]`, the `op` CLI pattern, keeps the old `(` anchor (`(^|[\n;&|()`{])`): it was not
  among the refusals, and a narrower anchor there would need rows of its own. Both changed patterns keep the shape
  check's exceptions as they were (`reviewerPatterns[12]`'s `${` arm stays the recorded one), and the cost tests
  (`pienvdenycost*_test.go`) and the answers of `TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes` hold.

Accepted false refusals, added to those above, text included: for the reviewer, a `make` word followed on its
segment by a backslash that no `b` follows, a brace, a `$`, or a quote that a letter or anything but a blank or
the end follows (`rg -n "make test\." f`, `make test GOFLAGS='-run x'`). The reviewer searches with pi's grep tool, which these patterns do not read. The accepted rows
of the earlier rounds for the `$'` and brace arms stay: a closed ANSI-C or locale quote, or a brace expansion, in a
command word is still refused (`x$'\t'y` as a command). For both roles, an unbroken `coproc` or `function` name
of more than 512 characters is refused whatever follows it and wherever it stands, text included
(`grep -n "function <520 a>" f`, `echo "coproc <520 a>"`, where `<520 a>` is placeholder notation for a name of
520 `a` characters written out, not the literal text; `grep -n "function foo" f` and
`rg -n "function handleClick" src/` stay allowed), a `(` within 512 characters after a backslash-newline on the
same logical line is read as opening a command whatever word stands before it, and a backslash-newline followed by
more than 512 characters with no newline, `;`, `&`, `|`, `(`, `)`, `<`, `>` or backtick is refused whatever
follows, text included: all three are accepted false refusals. So, for both roles, is a `$'` or `$"` followed
by a blank within 512 characters after a re-parse construct, text included (`rg -n "eval" f; echo x$' a`,
`grep -c 'x$' f`, `ssh-keygen -lf k; grep -n 'x$' f`, `diff <(sort a) <(grep -n 'x$' b)`; a here-doc or a here-string, `<<`, followed within 512
characters by a blank `$'` or `$"`, such as `cat <<X` with a body line `x$' a`), and one that 513 or more characters precede on any
command (a `go test ... -run '^(...)$' -v` longer than 512 characters before its `$'`).

Out of reach: zsh's glob qualifiers, which run code from a word with no `$` or command-position `(` that bash
reads (`foo(e:...:)`, `*(e:'env':)`). The lists are bash-oriented: they read commands as bash parses them, and
zsh is not installed in the VM (`which zsh` finds nothing on 2026-12-16), so pi's shell is bash and no qualifier
runs. A VM that adds zsh reopens this.

After the merge agents-host carries the two `.pi` files, `.pi/deny-env-printing.json` and
`.pi/extensions/deny-env-printing.ts` (the extension is unchanged), into its copies and the maintainer runs
`make vm-pi-tester`, as for issue #1021 (CLAUDE.md, Multi-agent workflow); agents do neither step.

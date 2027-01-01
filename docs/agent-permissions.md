# Agent permissions

Reference: each role's permission mode, the rules of the Claude Code settings files, and pi's refusal and
launch wrapper, as `.dot-agent-deck.toml`, `.claude/settings.json`, `.claude/worker-settings.json`,
agents-host's VM settings and `.pi/deny-env-printing.json` hold them. Why they are so:
[Development environment explained](dev-environment-explained.md#agent-permissions); the steps after a
change: [Development environment](dev-environment.md#agent-permissions).

## Roles and modes

Each role's command in `.dot-agent-deck.toml` sets its permission mode explicitly, so no role depends
on the machine's default:

| Role | Agent | Starts in |
|---|---|---|
| orchestrator | Claude Code (Opus) | `--permission-mode auto` |
| coder, auditor | Claude Code (Opus) | `--permission-mode auto --settings .claude/worker-settings.json` |
| releaser | Claude Code (Haiku, the `haiku` alias: Claude Haiku 5.5) | `--permission-mode auto --settings .claude/worker-settings.json` |
| tester, reviewer | pi (DeepSeek V4.1 Flash) | no permission modes ([pi's refusal](#pis-refusal)); the reviewer's prompt keeps it read-only |

The reviewer and the tester share one model family
([ADR 0054](adr/0054-run-the-reviewer-on-deepseek-the-releaser-on-haiku-and-the-ai-reviewer-on-sonnet.md)),
so the orchestrator sends every test-only round to the auditor too: the auditor (Claude Opus) is the one
Opus check before the maintainer.

In auto mode Claude Code checks every action before it runs. It approves routine actions, such as
reading files, editing in the worktree and running `make`, `go`, `git` and `gh`, without a prompt. It
still refuses actions it judges risky. A worker reports a refused action rather than working around it. A
single refusal does not wait for anyone, but after 3 refusals in a row, or 20 in one session, auto mode
pauses and asks a human.

Three places hold the rules below: `.claude/settings.json`, `.claude/worker-settings.json` and the VM's
`~/.claude/settings.json`.

## `.claude/settings.json`

Checked in. Permission rules apply on top of the mode: an allow rule skips the check, and a deny rule
refuses the action. The deny rules (`--no-verify`, force pushes,
`git branch -D` and `--delete`, see CLAUDE.md rule 8; the commands that print the environment, `env`,
`printenv`, also behind `command` or `command -p` (`command env`, `command printenv HOME`; `command -v env`
stays allowed, issue #989), bare `set` and `export`, `export -p`, `declare`/`typeset -p`/`-x`, `compgen -v`/`-e`/`-A`,
`ps e*`, `make -p`/`--print-data-base`, the go command's hook flags `-exec`, `-toolexec` and `-vettool`
and the linker's `-extld` and `-extar` (anywhere on a command line that holds `go `: with go named by its
path, behind an assignment such as `X=1 go test`, behind `GOFLAGS`, and in their cheap shell spellings: a
quote hugging the dash, two empty quotes or one backslash inside the flag, each also inside a `GOFLAGS`
value, such as `GOFLAGS=-'exec'=x`; issue #937), the go command's env file writers `go env -w` and
`go env -u` and their `=` spellings (`go env -w=true`, `go env -u=1`: both flags take a boolean), also behind
go's `-C` (`go -C . env -w CC=x`, `go -C=dir env -u GOFLAGS`) and carried by `GOFLAGS`, which `go env`
applies to its own `-w` and `-u`, bare or with `=` (`GOFLAGS=-w go env CC=x`,
`GOFLAGS=-w=true go env CC=x`): any `go env` whose command's text names `GOFLAGS` before it, or an
assignment to `GOFLAGS` after it (a function's body carries the carrier too, as bash exports a temporary
assignment to a function's commands: `f(){ go env CC=x; }; GOFLAGS='-w' f`, also with `GOFLAGS+=`), is
refused, and so is an `export` of `GOFLAGS` (`export GOFLAGS=-w; go env CC=x`; `go env GOFLAGS`,
`go env GOENV`, `go env GOPATH`, `go env -json`, `GOFLAGS=-mod=mod go test ./...` and `go version` stay
unrefused; a `GOFLAGS` split by a quote or a backslash is ADR 0052's class). Claude Code's Bash tool keeps
no exported variable from one call to the next, so the export rule is belt and braces for a chained
command. A `GOFLAGS` a shell sets and exports with no `GOFLAGS=<hook>` and no `export` on the line is
refused too (issue #955): any command whose text names `GOFLAGS` after `read `, `printf ... -v`,
`declare `, `typeset `, `local `, `eval `, `xargs `, `mapfile `, `readarray ` or `getopts `
(`read GOFLAGS <<<"$F"`, `printf -v GOFLAGS -- "$F"`, `declare -gx GOFLAGS="$F"`,
`f(){ local -x GOFLAGS="$F"; ...; }`, `xargs -I{} env GOFLAGS={} go test`, `mapfile GOFLAGS < f`,
`getopts a GOFLAGS`; the last three issue #989),
`GOFLAGS` as a loop variable (`for GOFLAGS` or `select GOFLAGS` followed by anything, a space, `;` or a
newline: `for GOFLAGS in ...`, `for GOFLAGS; do`, whose values come from `"$@"`, exported under
allexport; any text naming `for GOFLAGS` or `select GOFLAGS` is refused too, such as a commit message
"docs for GOFLAGS": pass such text by file), an append or a default (`GOFLAGS+=`, `${GOFLAGS:=...}`), a
`GOFLAGS=` with a `$` or a backtick anywhere after it, in its value or later on the line (`GOFLAGS=$F`,
`GOFLAGS="$F"`, `GOFLAGS=-x$F`, `` GOFLAGS=`cat f` ``, `GOFLAGS=$(cat f)`, and also
`GOFLAGS=-mod=mod go test ./... | tee "$LOG"`), and the
shell's allexport, which exports every later assignment and every sourced file's: `set -a` (also `-ae`,
`-ax`), the quoted `set '-a'` and `set "-a"`, any text naming `allexport` (`set -o allexport`,
`bash -o allexport`, `shopt -os allexport`, `SHELLOPTS=allexport`), a shell started with it (`bash -a`,
`sh -ac`, `bash -eua -c`, `bash -e -a -c`) and `BASH_ENV`, the file bash sources before a non-interactive
shell's command. `read -r` loops, `printf -v` of another name, `set -e`, `set -u`, `set -x`,
`set -euo pipefail` (also `set -euo pipefail; ls testdata; go test ./...`), `bash -c`,
`bash -euo pipefail -c`, `sh -c` and `bash dev/tofu.sh` stay allowed. A role that needs a `GOFLAGS` writes
it on the go command's own line, with no expansion in it (`GOFLAGS=-mod=mod go test ./...`). Setting
`GOENV`, which names the go env file the go command reads at every start, is refused in every spelling
the `GOFLAGS` rules cover (issue #977): every role runs go as the same user, so a role that points `GOENV`
at a file of its own gives every allowed `go test`, `go build` and `go vet` that file's
`GOFLAGS=-toolexec=...`. Unlike `GOFLAGS`, no assignment to `GOENV` is harmless, so any text holding
`GOENV` and later a `=` is refused (`GOENV=/tmp/x go build ./...`, `env GOENV=...`, `export GOENV=...`,
`GOENV+=`, `${GOENV:=...}`, `xargs -I{} env GOENV={}`), and so is `GOENV` after `export `, `read `,
`printf ... -v`, `declare `, `typeset `, `local `, `eval ` or `xargs `, or after `for ` or `select ` as a
loop variable. `go env GOENV` and `go env -json GOENV` stay allowed. `XDG_CONFIG_HOME` and `HOME` move the
default go env file only when `GOENV` is unset: the VM sets it, and removing it by name is refused too
(`GOENV` after `unset `, a `-u` such as `env -u`, `env -uGOENV` or `env --unset=GOENV`, `mapfile ` or
`readarray `, which reassign it and drop its export, or `getopts `), so is removing it with the whole
environment, after which a `HOME` beside it moves the default file (`exec -c`, `exec -lc`, `exec -a x -c`,
`env -`, `env -i`, a cluster or later flag holding `i` such as `env -vi` or `env -u FOO -i`,
`env --ignore-environment` and its abbreviations, `env -S'-i ...'`, wherever `env` stands on the line,
behind `command`, `timeout` or `xargs` too, a lone `-` after other flags such as `env -u FOO -` or
`env -v -`, or inside `-S` such as `env -S'- ...'`, which GNU and uutils `env` read as `-i`, and
`setpriv --reset-env` and its abbreviations such as `setpriv --res`), and so is any text holding
`XDG_CONFIG_HOME` and later a `=`. A `HOME`
assignment is not refused, since a rule for it would refuse every command that names a home of its own:
where `GOENV` is absent (a CI runner, a laptop), a role's own command can still move the default file
through `HOME`, and make's `GOENV=off` holds for make there. `rg XDG_CONFIG_HOME docs/`,
`echo $XDG_CONFIG_HOME` and `echo $HOME` stay allowed. Every make target runs its go commands
with `GOENV=off` (`mk/lang.mk`, an exported override no environment or command line changes), so make
reads and writes no go env file even where the VM's empty, root-owned one is absent (CI, a laptop). The
cost for a caller: a setting a developer keeps in a go env file (`GOPROXY`, `GOPRIVATE`, `GOFLAGS`,
`GOMODCACHE`) no longer reaches make's go commands; put it in the environment instead. Any
command naming `daemon.env`, `.config/dot-agent-deck`, `telegram.env`, `shift2eu-notify` or the go
command's env file `.config/go/env` (so `cp`, `tee` or a `>>` redirect cannot write it) or expanding a
`$..._API_KEY` or `$..._TOKEN`, reading `/proc`,
`~/.config/dot-agent-deck/` or `~/.config/shift2eu-notify/`, and editing or writing
`~/.config/shift2eu-notify/`, `~/.curlrc` or `~/.config/go/env` with the file tools; and, for the
notifier's timer (issue #754), `systemctl` `set-environment`, `unset-environment`, `import-environment`,
`edit`, `daemon-reload` and `daemon-reexec` and the symlink-writing `link`, `enable`, `reenable`,
`add-wants`, `add-requires`, `preset`, `preset-all` and `mask`, which write into `~/.config/systemd/user`
and reload the manager implicitly (quoted too; `is-enabled` and `list-unit-files` stay allowed),
`dbus-update-activation-environment`, any command naming `org.freedesktop.systemd1`, `systemd/user`,
`/run/user/<uid>/systemd` (any spelling of the uid), `$XDG_RUNTIME_DIR/systemd` (also
`"$XDG_RUNTIME_DIR"/systemd`, a quote before the slash: Claude Code by its glob, pi by its pattern) or
`environment.d`, and editing or writing `~/.config/systemd/`, `~/.local/share/systemd/`, `/run/user/`,
`/var/run/user/` (the same directory through the `/var/run` symlink) or `~/.config/environment.d/`; for
CLAUDE.md rule 11 (issue #958), the installs at a command's start or behind a path (`apt`, `apt-get`,
`dpkg -i`/`--install`, `snap install`, `brew install`/`upgrade`, `go install`, also `go -C <dir> install`
and after `;`, `&&` or `||`, a global `npm` install with `-g`, `--global` or `--location=global`, or an
`npm_config_global` or `npm_config_location` variable in either case, `pip install`, `pip3 install`,
`pipx` in any use and `cargo install`), `sudo` in any use (at the start, by its path, after `;`, `&&`,
`||` or a pipe, in a substitution, behind `command`, `exec`, `nohup`, `nice`, `time`, `timeout`, `xargs`
or `sh -c`, and behind find's `-exec`, `-execdir`, `-ok` or `-okdir`), a pipe into `sh`, `bash` or
`source`, also behind `env`, `nice`, `nohup`, `xargs`, `timeout`, `stdbuf` or `setsid` (`| env bash`), a
bare `sh` or `bash` reading standard input, `sh`/`bash`/`source`/`.` of a `<(curl ...)` or
`<(wget ...)`, as an operand or redirected (`bash < <(curl ...)`), `sh -c "$(curl ...)"`, and `eval` of a
`$(curl ...)` or `$(wget ...)` (a wrapper other than `env` named by its path, `| /usr/bin/nice bash`, is
out of reach in Claude; pi reads it); `go get`, `go run pkg@version`, `npm view`, `npm pack`, `dpkg -l`,
`apt-cache`, `sh -n`, `curl ... | jq`, `curl ... | sha256sum` and every make target stay allowed; and, for
issue #978, the paths every role shares: `git config` with `--global` or `--system`, or `-f`/`--file`
naming `.gitconfig` or `.config/git`, a `GIT_CONFIG_GLOBAL=` or `GIT_CONFIG_SYSTEM=` assignment, a
redirect, `tee`, `sed -i`, `cp`, `mv`, `install`, `dd of=` or `perl -i` naming `.gitconfig`,
`.config/git`, `.bashrc`, `.profile`, `.bash_profile`, `.bash_login` or `.bash_logout`, an `ln` (as a
command word, so `ls -ln ~/.bashrc` stays allowed), `link`, `cp -l` or `cp --link` naming a name that starts
`.bash`, `.profile`, `.gitconfig` or `.config/g`, or `.git` after the home (`ln ~/.bash* /tmp/`, a glob
included; an `ln` after a quote too, `bash -c "ln ~/.bashrc x"`, by the 12 rules `Bash(*"ln *<name>*)` and
`Bash(*'ln *<name>*)`; these rules read one line, so an `ln` starting a second line is out of reach), and editing or writing `~/go/pkg/mod/`, `~/.cache/go-build/`, `~/.gitconfig`, `~/.config/git/`,
`~/.bashrc`, `~/.profile`, `~/.bash_profile`, `~/.bash_login`, `~/.bash_logout`, `~/go/bin/`,
`~/.local/bin/`, `~/.local/state/dot-agent-deck/telemetry/bin/` (the first PATH entry),
`~/.local/share/claude/` or `~/.local/lib/node_modules/` (where the `claude` and `pi` that `~/.local/bin`
links to live) with the file tools (`make git-hooks`, `git config --get user.name`,
`cat ~/.bashrc` and `go clean -cache` stay allowed); and, for issue #999, the repository's own git
configuration: `git config` with a value for a key that makes git run a program (`core.hooksPath`,
`core.fsmonitor`, `core.sshCommand`, `core.editor`, `core.pager`, `alias.*`, `filter.*`, `diff.*.textconv`,
`diff.*.command`, `diff.external`, `gpg.program`, `gpg.<format>.program`, `gpg.ssh.defaultKeyCommand`,
`credential.helper`, `credential.<url>.helper`, `include.path`, `includeIf.*.path`, and the programs a fetch or a
push starts: `core.gitProxy`, `protocol.*` (`protocol.ext.allow`, `protocol.allow`), `url.<base>.insteadOf` and
`pushInsteadOf`, `remote.<name>.uploadpack` and `receivepack` (camelCase `uploadPack` and `receivePack` too),
`remote.<name>.url` and `pushurl` (a read without a value, `git config --get remote.origin.url`, stays allowed),
and `sequence.editor` in pi, where Claude's
`*ditor*` rule already reads it; in every form, `--local`,
`--worktree`, `--add`, `set`, `--replace-all`, `-C`, `--git-dir`, `-f .git/config`, with a quoted git word or
`config` subcommand, with an empty quote pair inside the key (`core.hoo''ksPath`: Claude refuses `''` and `""`
anywhere on a `git ... config` line), with a quoted key whose subsection holds a blank (pi reads it to the
closing quote), and in the mixed-case spellings git reads alike whose capitals fall on a word's first letter
or on the first letter after a dot (e.g. `Core.hooksPath`, `core.HooksPath`), by the
`Bash(*git *config *<fragment>* *)` rules), every `git config --rename-section` or `rename-section` (writing
`x.external` and renaming `x` to `diff` sets `diff.external`), every `git remote add` or `set-url` (`--push` too,
in both agents: a URL can run a program, `ext::`, and a Claude rule ending in `ext::*` is read as
the `:*` prefix form), `git config --edit`, `-e`, a short-option cluster holding `e`, which git reads letter by
letter (`-ef .git/config`, `-ef.git/config`, `-ez`, `-ze`, `-et bool`, `-zef`, `git config --local -ze`; Claude
refuses a word starting `-e`, `-ze`, `-le`, `-zze`, `-zle`, `-lze` or `-lle` after `config` and a blank, pi any number of `l` and `z`
before the `e`; `git config -l`, `-z -l`, `-lz` and `--get -z user.name` stay allowed) and
`git config edit` (git takes `edit` only as the first word after `config`, `git config edit --local`; `--edit`
behind options too, `git config --local --edit`, `git config -f .git/config --edit`), the verb words quoted or
split (`'edit'`, `"edit"`, `e''dit`, `'rename'-section`, `--rename''-section`) and the abbreviated long options
git accepts as unambiguous prefixes (`--ed`, `--edi`, `--ren`, `--rename-sec`), the shell writers of these files (a redirect, `tee`, `cp`, `mv`, `install`, `sed -i`,
`dd of=`, `perl -i`), and editing or writing `.git/config`, `.git/config.worktree` or
`.git/worktrees/*/config.worktree` with the file tools, by the absolute `Edit(//**/.git/...)` rules, since the
agents work in linked worktrees (`make git-hooks`, `make worktree`, the reads `git config core.hooksPath`,
`git config --get diff.external`, `git config --list`, `cat .git/config` and `grep x .git/config`, and
`git config user.name x`, `git config user.name editor`, `git config --get core.editor`,
`git config --get-regexp 'core\.hooksPath'`, `git config --get user.email`, `git config --list --show-origin`,
`git config --get protocol.version`, `git remote -v`, `git remote show origin`, `git remote get-url origin` and
`git fetch origin` stay allowed; an all-capital key, or a capital inside a fragment (`core.hOoksPath`,
`core.hookSPath`), a backslash inside a fragment or a verb word (`core.hoo\ksPath`, `e\dit`), a verb or option
split by quotes that are not an empty pair on a `git ... config` line (`git remote 'add' upstream ...`,
`git remote se''t-url origin ...`, `git config ed"it"`, `git config --e"dit"`,
`git config ren'ame'-section x diff`), a whole quoted option word (`git config "-ze"`, `git config '-e'`,
`git config "-ef"`; a quoted long `--edit` is still refused in Claude, by the `--ed`, `edit"` and `edit'`
rules) and a short-option cluster with three or more `l` or `z` before its `e` or a
quote inside it (`-zzle`, `-z'e'`) are out of reach in Claude, where pi's `patterns[75]` to `[77]` and `[81]` read
every case, the backslash, the quotes and the cluster; these refusals match a
command's text, so a determined shell spelling (a key or a verb held in a variable, `eval`, a here-string, more
than eight options in pi, a `-c` given per command) stays out of reach in both agents, and the gate is the
maintainer's review and merge and the agents-host notes; `pager.<cmd>`, `core.askPass` and the merge drivers
`merge.<driver>.driver` stay out of reach in both agents: a pager runs only on a terminal, which the agents' git
never has, `core.askPass` only when git prompts for a credential, which the App token's helper answers first, and
a merge driver only for a path a `.gitattributes` line names, a tracked file a reviewer sees in the diff; ADR 0052
lists the accepted false refusals). These file rules are lexical: a hard link to a guarded
file made some way no rule reads (a variable, `cd ~ && ln .b?shrc /tmp/h`, a glob with no guarded prefix, another tool) and then
written with the file tools is out of reach in Claude Code, where pi's extension compares device and inode.
So is a symlink made with `cp -s` (or `cp ... -s`) and a glob that keeps the guarded prefix
(`cp -s ~/.bash* .scratch/`, `~/.prof*`, `~/.git*`, `~/.config/g*`), then written through by a redirect
(pi reads it).
The real boundary for the agents' own programs and these files is agents-host (root-owned, read-only for the
agents' user); see CLAUDE.md rule 3 and
[ADR 0044](adr/0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md)) and the allow rules
that name no path (the fixed `make` targets, `go test/build/vet`, `golangci-lint run`,
`dot-agent-deck work-done` and the three provider documentation sites, `docs.ovhcloud.com`,
`www.ovhcloud.com` and `www.scaleway.com`; since issue #994 no web search and no
`raw.githubusercontent.com`, whose text anyone can publish: `scaleway/docs-content` is read with `gh api`,
ADR 0052) live here, so every checkout
has them, including the dispatch worktrees the deck creates.

### What the rules do not reach

The go hook denies are defence in depth, not a
boundary: an allowed `go test` or `make test` still runs code the agent writes, and a quote pair with a
character inside the flag, `$'...'`, a variable or a command substitution still reaches the flag, the bypass
class ADR 0052 accepts; so do a quoted subcommand (`go 'env' -w`), a `HOME` that moves the default
go env file where `GOENV` is absent (a CI runner, a laptop; with the VM's `GOENV` it is inert against
the spellings the rules refuse: removing `GOENV` by name, and clearing the environment with `exec -c`,
`exec -lc`, `exec -a x -c`, `env -`, `env -i` and its clusters, later flags, `--ignore-environment`
abbreviations and `-S'-i ...'` wherever `env` stands on the line (`Bash(*env - *)`, `Bash(*env -*i*)`),
a lone `-` after other flags or inside `-S` (`Bash(*env -* - *)`, `Bash(*env *-S*- *)`), or
`setpriv --reset-env` and its abbreviations (`Bash(*--reset-env*)`, `Bash(*setpriv *--res*)`); they
also refuse `env -` with any later `i`, such as
`go env -json GOROOT && git status` or `rg "env -json" docs/ | grep -i goroot`, and any text naming
`--reset-env`, while `go env -json` stays allowed; the matcher collapses runs of spaces and tabs, issue
#830, so the two-space and tab spellings are refused too), a runner that clears or replaces the
environment under another name (an interpreter's exec with an environment of its own, `python3 -c` with
`os.execve` or `perl` emptying `%ENV`, or `sudo`, which resets it, though a role with sudo could rewrite
the root-owned file anyway; these rules are defence in depth behind the VM's root-owned file and make's
`GOENV=off`), a `GOENV`
whose name or builtin is split or produced by the shell (`GO''ENV=x`, `$'GOENV'`, `uns''et GOENV`,
`e''xec -c`, `e''nv -i`), a quoted flag, which the shell unquotes after the rules have read the text
(`command env "-i"`, `command env '-i'`, `command env "-"`), so no rule for the unquoted flag can refuse it,
a script or sourced file that sets and exports `GOENV`, removes it or assigns
`XDG_CONFIG_HOME` itself (`. ./x.env` with an `export` inside; issue #977, held for make by its
`GOENV=off` and in the VM by the root-owned file), a function or alias whose text names no `go env`
(`f(){ go "$@"; }; GOFLAGS=-w f env CC=x`), a shell profile (`~/.bashrc`, `~/.profile`) edited to export
`GOFLAGS`, `GOENV` or `XDG_CONFIG_HOME`, allexport switched on by an option spelling or cluster, which no
`*` glob can tell from the `a` of `pipefail` in `set -euo pipefail` (`set -ua && ...`, `set -e -a;`,
`set -u -a;`, `set -x -a;`, `set -euo -a;`, `set -eau;`, `set -eua ;`, `set +e -a;`, `set -euax`,
`set -eao pipefail`, `bash -xae -c`), followed by a setter that names none of
the refused words (a sourced file, a plain assignment without an expansion), a script or sourced file that sets and exports `GOFLAGS` itself (`bash x.sh`,
`. ./x.env` with an `export` inside: the file's text, not the line's), a `GOFLAGS` name or builtin split
by quotes or an expansion (`read GO''FLAGS`, `decl''are`, `$'GOFLAGS'`, `${N}`), a value assembled with
quotes inside the assignment (`GOFLAGS=-e"x"ec=x`) and a function or alias whose text names none of the
builtins (issue #955), and the env file's path written another way: `~/.config//go/env`
(a pattern could reach that spelling, and the list accepts it), while a write relative to a `cd`
(`cd ~/.config/go && ... env`) is beyond any pattern list (a tab between words is refused: the CLI
collapses tabs and runs of whitespace to one space before it matches, issue #830).

### What the rules refuse on purpose

Because the rules read a
command's text, they also refuse some ordinary commands on purpose: two adjacent quotes anywhere
(`go test -run ''`), a backslash
(`go test -run 'TestA\|TestB'`), a hook's letters in a subtest or path name (`go test -run 'TestX/no-exec'`,
`go test ./foo-exec/...`), and, because the rules start with a star, any other command whose text holds
`go ` and then a hook's letters, a quote pair or a backslash, in a quoted argument or a later piped or
chained command: `cargo test -exec`, `git commit -m "... go test -exec"`, `gh pr create --body "..."`,
`dot-agent-deck work-done --task "... go env -w ..."`, `rg -n "go env -w CC=x" docs/`,
`go env | sort -u f`, `go env GOMODCACHE && wc -w f`, and a harmless `GOFLAGS` before a `go env`, after
it or in an `export`: `GOFLAGS=-mod=mod go env GOPATH`, `go env GOPATH; GOFLAGS=-mod=mod go test ./...`,
`export GOFLAGS=-mod=mod`; and, for issue #955's rules, any text naming `GOFLAGS` after the letters
`read `, `declare `, `typeset `, `local `, `eval `, `printf ... -v` or `xargs ` (`rg -n "read GOFLAGS" docs/`,
`git commit -m "thread GOFLAGS"`), the words `for GOFLAGS` or `select GOFLAGS`, followed by anything,
any `GOFLAGS+=` or `GOFLAGS:=` (`GOFLAGS+=-mod=mod go test ./...`), any `GOFLAGS=` with a `$` or a
backtick anywhere later on the line, also in a later command and with no hook in the variable
(`GOFLAGS=-mod=mod go test ./... | tee "$LOG"`), any text holding `set -a`, `set '-a` or `set "-a`
(`git reset -a`) or naming `allexport` or `BASH_ENV`, any text holding `sh -a`, that is any word ending in
`sh` before ` -a...` (`ssh -a`, `git stash -a`, `git stash push -a`, `./bin/push -addr :8080`), and one
that holds `sh -` and later `a -c` or `ac ` (`bash -c 'go test -a -count=1 ./...'`, `sh -c 'ls mac x'`);
and, for issue #977's rules, any text holding `GOENV` and later a `=` anywhere on the line, also in a
later command (`rg -n "GOENV=" docs/`, `go env GOENV && go test -run=TestX ./...`), and any text naming
`GOENV` after the letters `export `, `read `, `declare `, `typeset `, `local `, `eval `, `printf ... -v`,
`xargs `, `for `, `select `, `unset `, `mapfile `, `readarray `, `getopts `, `--unset` or any `-u`
(`git commit -m "thread GOENV"`, `GOTOOLCHAIN=local go env GOENV`, `printf -v msg '%s' GOENV`,
`sort -u GOENV.txt`, `git log -u -S GOENV`), any text holding `exec -c`, `exec -` and later a `c` before
a space, `exec -a ` and later ` -c`, `env - `, `env -` and any later `i`, also in a later command
(`printenv -i`, `rg "env -i" docs/`, `go env -json GOROOT && git status`,
`rg "env -json" docs/ | grep -i goroot`, and a package path ending in `env` before flags:
`go test ./test/devenv -run TestMakeRecipesAndSubMakesSeeGoEnvOff`; put the flags first,
`go test -run TestMakeRecipesAndSubMakesSeeGoEnvOff ./test/devenv`, or
run `make test`), any text holding `env -` and later ` - ` (`go env -json | cat - out.txt`), `env ` and
later `-S` and `- ` (`go env GOPATH && git log -S foo -- docs/`), any text holding `--reset-env`
(`rg -- --reset-env docs/`), any text holding `setpriv ` and later `--res`
(`man setpriv | grep -- --res`), and any text holding `XDG_CONFIG_HOME` and later a `=`, also in a later
command (`rg XDG_CONFIG_HOME docs/ && go test -run=TestX ./...`); and, for issues #958 and #978, a line
that pipes anything into `sh` or `bash` (`cat x.sh | bash`), any text holding `sh -c ` and later `sudo `
(`git commit -m "bash -c: no sudo here"`), any text holding `cp ` or `mv ` and later a startup
file's name or git's configuration (`cp ~/.bashrc .scratch/`, `cp ~/.gitconfig .scratch/`, reads), any text
holding `perl ` and later `-`, an `i` and such a name, any text holding `install ` or `dd ` and `of=` before
such a name (`rg -n 'install .bashrc' docs/`), any text holding `link ` before such a name (`unlink`), a
`cp` with a `-` and an `l` before such a name, an `ln` of a repository file named `.bash...` or
`.profile...`, a `>` anywhere before `.profile` or `.bashrc`, the reads `git config --global --get` and
`--list`, `npm` with `-g` on any subcommand (`npm ls -g`), any text naming `npm_config_global` or
`npm_config_location`, any text holding `| source ` or `|source ` (`rg -n 'x | source y' docs/`), and a
pipe into `env`, `nice`, `nohup`, `xargs`, `timeout`, `stdbuf`, `setsid` or a word ending in `/env`
(`| /usr/bin/env bash`, the three `Bash(*|*/env ...)` rules) with `bash` later, or a word ending in `sh`
followed by a space or the line's end (`find . | xargs grep -l bash`); the pipe rules read one line, so a
newline after the pipe is out of reach in Claude (pi reads it);
`go env -json`, `go env -json GOENV`,
`find . -type f -exec wc -c {} +` and `find . -name '*.go' -exec grep -c GOENV {} +` stay allowed.
Run the same test or build through
`make` or rewrite the pattern, and pass such text by file: `git commit -F <file>`,
`gh pr create --body-file <file>`, `dot-agent-deck work-done --task-file <file>`, a pattern file for `rg -f`.
`-extld` also refuses `-extldflags`, on purpose: that flag can choose the linker too.

### Allow rules

No allow rule may
start with a command runner (`xargs`, `sh`, `env`, `time`, ...) or a `VAR=value` assignment, be `go run`,
`git -c`, `git --config-env` or `git --exec-path`, or leave go's or git's subcommand to a star
(`Bash(go *)`, `Bash(git *)`, the prefix forms `Bash(go:*)`, `Bash(git:*)`, `Bash(go*)`, `Bash(git*)`,
`Bash(go :*)`, `Bash(go -C:*)`, and the rules that spell no whole subcommand, `Bash(go r*)`, `Bash(go [r]un *)`):
each grants whatever runs behind it; `test/architecture` holds these lists (issue #937). There are no
`git -C <path> ...` allow rules (#132): the `*` that stands for the path also matches git options, so
`git -C <ws>/x -c core.pager=... log` or `diff --output=<file>` would skip the check, and the path varies,
so no exact rule fits; every Claude Code role runs in auto mode, where the classifier reviews those calls
instead. For the same reason there is no `make worktree BRANCH=*` rule: make accepts options such as
`--eval` or `-f` after the target. Allow rules end in a `*` only where the trailing arguments cannot
reach a shell, and never put one in the middle of a pattern.

## `.claude/worker-settings.json`

Checked in, loaded by the workers only. It denies `AskUserQuestion`, `EnterPlanMode` and
`ExitPlanMode`, the tools that stop a session until a human answers. Only the orchestrator talks to the
user, so it keeps them.

## `~/.claude/settings.json` in the VM

From agents-host, which writes in the workspace path and merges its template into the VM user's settings
(issue #916). It holds what cannot be checked in as settings:

- **One `cd` allow rule for the workspace.** It names the workspace's absolute path, which a checked-in
  file cannot know. The merge only adds rules.
- **`autoMode` context for the classifier:** that it runs in this VM, that tasks come from the
  orchestrator through the deck, which repository and domains are trusted, and that committing catalog
  snapshots from the providers' public pages to this public repository is normal work. Claude Code
  reads `autoMode` only from user settings, never from a repository, so that a repository cannot loosen
  its own checks. Every list keeps `"$defaults"`, so the built-in rules still apply. In the VM,
  `claude auto-mode config` shows the effective rules and `claude auto-mode critique` reviews them.
- **A `PermissionDenied` hook** that appends each refusal (time, directory, tool, input, reason) to
  `~/.local/state/claude-code/permission-denied.jsonl` in the VM.

## pi's refusal

pi, which runs the tester and the reviewer, has no permission prompts at all: it reads, edits and runs
commands without asking. Its wrapper starts it with `--no-approve --no-extensions` (issue #702): pi trusts
no project, so it applies no trust-gated setting of `.pi/settings.json` (whose `shellCommandPrefix`,
`packages` or `npmCommand` could run commands the refusal never sees), and discovers no extension; it still
reads that file as data before trust (the startup UI, first-time setup), though its `sessionDir` no longer
counts: the wrapper pins `--session-dir` (issue #717). It loads exactly the root-owned installed copy
of `.pi/extensions/deny-env-printing.ts` and the deck's own extension
(`~/.pi/agent/extensions/dot-agent-deck`) by `--extension`, and the skills of the unit folder's
`.claude/skills` by `--skill`. The refusal refuses a bash command that prints the environment (the
patterns in `.pi/deny-env-printing.json`, `env VAR=value cmd` allowed), a command word of any command built by
a brace expansion or written with ANSI-C or locale quoting (`{env,}`, `$'en'v`, `$"op" read x`; issue #815),
a go command's hook flags (`-exec`, `-toolexec`, `-vettool`, the linker's `-extld` and `-extar`), carried by GOFLAGS
too, behind an escaped separator such as `\|` too, and the writers of its environment file (`go env -w`,
`go env -u`, its directory `~/.config/go` named on a command line, a read included, `$(go env GOENV)` with the go
command behind up to nine other words too, up to eight blanks between two of them (issue #979), `go env GOENV` piped on, behind a redirection such as `2>&1` too, an assignment to
`GOENV` or `XDG_CONFIG_HOME`, its text in a search too; issue #957; a path bash assembles at run time, by a `cd`, a
glob, a link, an archive or a hard link, or holds elsewhere, in a file or a filtered `go env` listing, stays open,
and the fix for that class is a root-owned env file from agents-host), the `GOFLAGS`, `GOENV` and
`XDG_CONFIG_HOME` setters that name no assignment (`read`, `printf -v`, `declare`, `local`, `eval`, `xargs`, a
loop, `mapfile`, `readarray`, `getopts` or `unset` naming one, `GOFLAGS+=`, `${GOFLAGS:=...}`, `env -u GOENV`,
allexport in `set -a`, `set -o allexport`, `sh -a` and `BASH_ENV`, `setpriv --reset-env`, `env -S-i` and
`env --split-string=-i`, and a `GOENV[0]=` subscript; issue #980), the installs and `sudo` of CLAUDE.md rule 11
at a command's start, behind a wrapper, a path, a quote or find's `-exec` (issue #958), a download piped or
redirected into a shell or `source` (behind `env`, `nice`, `nohup`, `xargs`, `timeout`, `stdbuf` or `setsid` too,
one named by its path, `| /usr/bin/env bash`, and with a newline after the pipe),
or run by `eval`, git's global or system configuration written by
`git config`, and a redirect, `tee`, `sed -i`, `cp`, `mv`, `ln`, `install`, `dd of=` or `perl -i` into a shell
startup file, `~/.bash_logout`, `~/.gitconfig` or `~/.config/git` (the home spelled `~`, `~<user>`, `$HOME` or
by its path, with `.` and `x/..` segments too), a `cp`, `mv` or `install` of such a file into the home directory
itself, and an `ln`, `link`, `cp -l`, `cp --link`, `cp -s` or `cp --symbolic-link` naming one, a glob of one included (`ln ~/.bash* /tmp/`;
`ls -ln ~/.bashrc` stays allowed; issue #978), a write or edit tool call under `~/.config/go`, a systemd user
directory, `~/go/pkg/mod`, `~/.cache/go-build`, `~/.gitconfig`, `~/.config/git`, a shell startup or exit file
(`~/.bashrc`, `~/.profile`, `~/.bash_profile`, `~/.bash_login`, `~/.bash_logout`; issue #978), `~/go/bin`,
`~/.local/bin`, `~/.local/state/dot-agent-deck/telemetry/bin`, `~/.local/share/claude` or
`~/.local/lib/node_modules` (issue #958; the real boundary for the agents' own programs is agents-host), through a link to one too, a dangling link included, one inside a
directory reached through a link too (a guarded directory that cannot be resolved is read as written), and
through a hard link to one of those files,
a branch delete, move, copy or force (`git branch -d`, `-D`, `-m`, `-c`, `-f` and their long and abbreviated
forms), `git update-ref`, `git symbolic-ref`, a `git worktree` write (`git worktree list` stays allowed),
`git prune`, `git gc`, `git remote prune`, `remove`, `rm`, `rename`, `set-head` or `set-branches`,
`git reflog expire` or `delete`, a branch deleted through `git push` (`--delete`, a `:x` refspec), a
`--mirror` or `--prune` push, a push to a local path (`--repo=.` too), `git fetch` into a ref,
`git switch -C` or `git checkout -B`, a `-p`, `-P` or `--prune` of `fetch`, `pull` or `remote update`,
`git tag -d`, `-f` or `--force`, `git stash drop`, `clear`, `pop` or `branch` (`git stash apply <sha>` stays
allowed), `git repack`, `maintenance`, `pack-refs`, `prune-packed`, `filter-branch`, `send-pack`, `fast-import` and
`replace`, a `git -c` or `--config-env` of an `alias.*`, `include.*` or `includeIf.*` key, an assignment to
`GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT` or `GIT_CONFIG_KEY_<n>`, `HOME=` before a `git` word, and
`make worktree` (`gmake` too), each with quotes, backslashes or `$'...'` inside its words too
(`git br''anch -D x`, `git branch $'-D' x`, `git ''$'gc'`), an option word of git's own opening with a quote, a
backslash or `$` before its dash or holding a quote or a backslash anywhere up to its first `=` (anywhere in a word
with no `=`: `git '-C' /w ...`, `git -c'' ...`, `git -C"$W" status`), and, after `branch`, `push`, `fetch`, `pull`,
`tag`, `switch`, `checkout` or `stash`, an option word of that kind (`git branch -q''D x`,
`git push origin --d''elete x`), which the shared list now refuses for the tester too (issue #1021),
and a file tool call on a path
under `/proc` or `~/.config/dot-agent-deck`, or naming `daemon.env` or that directory
([ADR 0044](adr/0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md)). That refusal
is a second layer beside CLAUDE.md rule 3, not a boundary: for the tester and the reviewer the first layer is
the sandbox pi runs in ([The pi roles' sandbox](dev-environment-explained.md#the-pi-roles-sandbox)), and the
VM is the boundary around every role, so never start the deck outside it. An extension that fails to load is
logged and skipped, so the refusal then fails open; a TUI pane shows "env-printing refusal loaded" when it is
in place. Only tester panes started from a dispatch worktree created after the change was merged load it.

### The reviewer's list

The deck does not start pi directly: the tester's and the reviewer's `command` in `.dot-agent-deck.toml` is
`/usr/local/lib/shift2eu/pi-tester/pi-tester.sh` with the role word (`tester` or `reviewer`) first and pi's
arguments after it, and `agent = "pi"` tells the deck which agent runs behind it (issue #662, issue #779).
One installed copy serves both roles: the wrapper refuses any other first word (none, `coder`, `Tester`, a
flag) before pi starts, never passes the word to pi as an argument, and gives both roles the same checks,
the same allow-listed environment and the same pi arguments
([ADR 0054](adr/0054-run-the-reviewer-on-deepseek-the-releaser-on-haiku-and-the-ai-reviewer-on-sonnet.md)),
but for one variable: it sets `SHIFT2EU_PI_ROLE` to the role word, whatever the pane's environment held, and
the installed refusal reads it once, at load. For `reviewer` the refusal also applies the list's
`reviewerPatterns`, and refuses with the list's `reviewerReason`: the git, gh and make commands it names, which
are git's writes to the branch, the history, the working tree and the repository's configuration (`commit`,
`push` (and `subtree`, `send-pack`, `http-push`), `replay`, `reset`, `switch`, `checkout` in every form,
`restore`, `clean`, `add`, `rm`, `mv`, `apply`, `pull`, `tag`, `merge`, `rebase`, `stash`, `update-ref`,
`symbolic-ref`, a branch create, move or delete (options before the name read too, abbreviated long options
such as `--del` as well), a config value set (`git config <name> <value>`, `--add`, `--replace-all`), a
config removal or edit (`git config --unset`, `--unset-all`, `--remove-section`, `--rename-section`, `--edit`,
`-e`, also behind `--global`, `--local` or `-f <file>`, and `git config edit`; `--get`, `--get-regexp`,
`--list` and `-l` stay allowed), a `git credential approve|reject` (and the non-commands `store|erase`), any
use of git's credential helpers (`git credential-store`, `git credential-cache`), a credential read that
prints the agents' App token (`gh auth token` with its options, `gh auth git-credential get`,
`git credential fill`, behind a pipe too; `gh auth status` stays allowed), a `-c alias.*`,
`-c include.path` or `-c includeIf.*.path` in any case, or the names `HOME`, `XDG_CONFIG_HOME`,
`GH_CONFIG_DIR`, `GIT_CONFIG`, `GIT_CONFIG_PARAMETERS`, `GIT_CONFIG_COUNT`, `GIT_CONFIG_KEY_<n>`,
`GIT_CONFIG_VALUE_<n>`, `GIT_CONFIG_GLOBAL` or `GIT_CONFIG_SYSTEM` as a bare word anywhere, which an
assignment, `export`, `readonly`, `declare`, `env`, `printf -v` or `read` sets (text too, `grep HOME`;
`echo $HOME`, `cd "$HOME"` and `ls ~/x` stay allowed), and any word of `export`, `readonly`, `declare`,
`typeset`, `local` or `env` holding a quote, a backslash, a brace, a backtick or a `$` before its `=`
(`export HO""ME=/tmp`, `env HO\ME=/tmp git log`, `export HO{M,}E=/tmp`), and a name word of `printf -v` or
`read` holding one of them (`printf -v HO""ME /tmp`, `read -r HO\ME`; `printf -v "$name" x` and
`read x "$y"` are accepted false refusals: write the name out), `notes`, `replace`, `gc`,
`reflog expire`, `filter-branch`, `submodule`, `update-index`, `read-tree`, `checkout-index`, `bisect`,
`sparse-checkout`, `fast-import`, `prune`, `repack`, `maintenance`, `merge-file`, the `.git` writers
`pack-refs`, `commit-graph write`, `multi-pack-index write|repack|expire`, `refs migrate`, `backfill`,
`bundle unbundle`, `write-tree`, `commit-tree`, `hash-object -w`, `update-server-info`, `mktree`, `mktag`,
`unpack-objects`, `index-pack`, `pack-objects`, `prune-packed`, `merge-tree`, `rerere` (bare, `forget`,
`clear`, `gc`) and `fsck --lost-found` (any `--l…` after `git fsck`, which git reads as it; their `verify`
modes, `hash-object` without `-w`, `git fsck`, `git rerere status|diff` and `git merge-base` stay allowed),
the working-tree writers `format-patch`, `diff --output` (`log` and `show` too), `archive -o|--output`,
`bundle create`, `mailsplit`, `mailinfo`, `clone`, `init` and `unpack-file` (`archive --list`,
`bundle verify` and `refs verify` stay allowed), the worktree and remote writes, a quoted or escaped
subcommand word after `worktree`, `remote`, `reflog`, `refs`, `credential`, `commit-graph`,
`multi-pack-index`, `bundle` or `config` (`git worktree 'add' x`, `git remote "set-url" …`,
`git worktree \add x`; `git remote -v`, `git remote get-url origin`, `git reflog show` and `git worktree list`
stay allowed, `git config -f 'file' --list` is an accepted false refusal), and a fetch with a
`<src>:<dst>` refspec), also when the command word is written `$'git'`, `$"git"`, follows an `=` or is git's
dashed program (`git-push`, `/usr/lib/git-core/git-push`, `$(git --exec-path)/git-branch`); `gh pr`,
`gh issue` and `gh discussion` writes (`review`, `comment`, `merge`, `edit`, `close`, `reopen`, `ready`,
`create`, `delete`, `lock`, `unlock`, `transfer`, `update-branch`, `checkout`, `develop`, `pin`, `unpin`, and
gh's built-in aliases `new` and `co`: `gh pr new`, `gh pr co 5`; `gh discussion list` stays allowed); gh's
label, release, workflow, run, repository (deploy keys and autolinks too), project, SSH key, GPG key, agent
task, alias, extension (`extension`, `ext` or `extensions`, `uninstall` too), skill (`gh skill` or
`gh skills` `publish`, `install`, `add`, `update`; `gh skill list` stays allowed) and event subscription
writes, the built-in alias `new` of their `create` (`gh release new`, `gh repo new`, `gh gist new`,
`gh repo autolink new`), `gh run download`, `gh release download` and `gh attestation download` (`gh at
download` too), the whole
`gh codespace` and `gh copilot` groups (`list` and `suggest` too), and `gh co`, gh's own alias of
`gh pr checkout` (`gh alias list` stays allowed); a shell alias defined with an `=` or a `hash -p` entry
(`alias g=git; g push`, `builtin alias g=git`, `\alias g=git`, `hash -p /usr/bin/git g`, `hash -r"p" …`;
a bare `alias`, `alias -p`, a bare `hash`, `type git` and `command -v git` stay allowed), and the same
written into bash's tables `BASH_ALIASES` and `BASH_CMDS` (any bare mention of either name,
`BASH_CMDS[g]=/usr/bin/git` and a quoted `]` in the subscript too;
`echo "${BASH_ALIASES[@]}"` stays allowed); `gh config set` and `clear-cache`, and `gh auth login`, `logout`, `refresh`, `setup-git` and
`switch` (`gh config get` and `gh auth status` stay allowed); `gh api` with a method other than `GET` (in any
case), with `-f`, `-F`, `--field`, `--raw-field` or `--input`, or with any quoted option; `make` with the
targets the list names (agents-host's VM, deck and token targets, and `make worktree`); a `git`, `gh` or
`make` command with 512 characters in one segment; a `git` or `gh` command with more than eight options
before its verb; a `git` or `gh` command with a quote or a backslash in a word up to and including its verb, option values included, or a brace
expansion in git's verb (`git {push,}`, `git 'push'`, `git -C "/tmp/a b" push`, `gh pr 'merge' 1`; for
`gh api` the verb is `api`, so `gh api -H 'Accept: x' <path>` stays allowed); a `git`, `gh` or `make` command
whose line ends in a backslash-newline; and a command word built by a brace expansion, an ANSI-C or locale
quote or a parameter (`{git,} push`, `$'\x67it' push`, `$x push`, `"$x" push`, `''$x push`; an expansion
followed by a path, `$GOROOT/bin/go`, stays allowed); on a `git` or `gh` command, a quote, a backslash or a
`$` directly after a letter, a digit or a `-` outside a quoted string (`git config --u''nset`,
`git config e\dit`, `git p${u}ush`, `git${u} push`; a quote after `=`, `:` or a space opens a value and stays
allowed, `git log --format='%h %s'`, `git show HEAD:'a b'`, and `git log -S'x'` is an accepted false
refusal), a word that opens with a `$`, quoted or not, before the verb or after it (`git $x push`,
`git ${x}push`, `git $(echo push)`, `gh pr ${x}merge 1`, `gh api x ${x}-XPOST`; `git -C $W log`,
`gh pr view $N`, `git diff $(git merge-base origin/main HEAD)` and `git log --format="%h $x"` are accepted
false refusals), a backtick substitution in any word (`` git pu`sh` ``, `` gh api x -`f` a=b ``), a brace
expansion in any word outside a quoted string (`gh pr {merge,1}`, `git config {--unset,x}`;
`--jq '{title,body}'` and `--format='{%h,%s}'` stay allowed), and a quoted word after a gh group's first word
(`gh repo deploy-key "add"`); and on a `make` command, any quote, backslash, brace or `$` after `make`
(`make v''m-delete`, `make {vm-,}delete`, `make ${x}vm-delete`; `make check`, `make test-e2e` and
`make -j4 check` stay allowed) (issues #784 and #815, ADR 0044, whose amendments list it in full; the list
stays a set of patterns, and further spellings will be found). A bash search for one of these strings
(`grep -n "git push" x`) is refused too: the reviewer searches with pi's grep tool. Only the tester (exactly
`tester`), and a pi started with no or an empty marker, keep the first list alone, since the tester commits
its failing test; any other value gets the reviewer's list. It is a pattern refusal of the bash tool, defence
in depth, and no pattern list can close every spelling: other bash writes (a redirect, `sed -i`, `cp`), a file
written with pi's edit or write tool, a program the reviewer writes and runs (one that `core.pager` names, or
`GIT_PAGER`, `PAGER`, `GH_PAGER`, `GIT_EXTERNAL_DIFF`, `GIT_EXEC_PATH`, `PATH`, `BROWSER` or
`GIT_SSH_COMMAND`, and an `XDG_DATA_HOME=` that points gh at extensions it wrote), the objects `git fetch`
writes, which a review needs, and a command whose text is assembled from a variable's value
(`printf '%s' "$c" | sh`, `a=it; g${a} push`) get past it, as ADR 0044's amendment of issue #815 says, and
keeping those writes unmade is its prompt's rule, as the prompt keeps it read-only. These spellings are refused,
though, and are no part of what gets past: `eval "git push"`, `bash -c 'git push'`, `printf 'git push' | sh`,
`eval "$cmd"`, `bash -c "$x"` and `x=git; $x push`. A list without `reviewerPatterns` or `reviewerReason` fails to load, which refuses every bash
call for both roles.

## pi's launch wrapper

Everything said of the tester holds for the reviewer too. The wrapper's path is the root-owned launch
wrapper that agents-host installs in the VM (issues #692 and #916), beside root-owned copies of the
refusal's two files (`extensions/deny-env-printing.ts` and `deny-env-printing.json` in the same directory),
outside every path an agent can write (issue #692, ADR 0044's amendment of 2026-11-27). The wrapper reads
only those installed files and hands pi `--extension` with the installed extension; a copy of either
refusal file in the unit's folder that is missing or differs is not used for the checks or for
`--extension`, and the pane's stderr shows one line naming the project and installed paths; the line is
expected on a branch that changes one of them. pi loads no extension and no trusted setting of the project
(`--no-extensions`, `--no-approve`, issue #702); the skills it reads by `--skill` are still the branch's
text. What stays open (ADR 0044, What is left): pi reads the project's settings as data before trust and
runs its migrations there (a branch's `.pi/hooks` or `.pi/tools` makes it wait for a key); the user-level
config under `~/.pi/agent` (`settings.json`, `models.json`, `SYSTEM.md`, `APPEND_SYSTEM.md`, `AGENTS.md`)
is always trusted and writable by any process of the same uid, so a write there runs at the next tester
start; and the deck's tester command in `.dot-agent-deck.toml` controls pi's later arguments, pinned word
for word by `TestPiTesterCommandRunsTheLaunchWrapper`. A merged change to either refusal file reaches a VM
only through agents-host; until then the tester starts with the copy installed before. Like the gh
wrapper, this guards against a branch silently
changing what the tester starts with; it is no boundary against the VM user, who has sudo.

The wrapper:

- refuses to start anything, exiting 1 with a message naming `PATH`, when `PATH` has an empty entry (a
  leading, doubled or trailing `:`) or an entry that is not absolute (`.`, `bin`), since either finds
  commands in the unit's folder; the VM's `PATH` has none;
- refuses to start, exiting 1, unless it was run by its absolute path, since it finds its installed files
  beside itself;
- refuses to start pi, exiting 1 with a message naming the installed file, unless the installed
  `extensions/deny-env-printing.ts` is a non-empty file and the installed `deny-env-printing.json` is a
  JSON object with non-empty `patterns` and `reviewerPatterns` arrays of strings and a non-empty `reviewerReason`
  string (checked with `jq`), and unless node, found on `PATH`, imports the extension with a function as its
  default export and compiles every pattern of both arrays with `new RegExp` (no node refuses too), and
  prints `pi-tester: ... pi is not started`;
- drops every argument that is exactly `--approve` or `-a`, printing one line
  `pi-tester: argument <arg> dropped: ...` for each, and starts pi without it: a unit cut before issue #702's
  merge still passes `--approve` from its `.dot-agent-deck.toml`, and the last of `--approve` and
  `--no-approve` would win (issue #702). After a `--` pi reads it as message text, so it could not re-trust
  the project there; it is dropped there too only to keep the rule simple, as is a `-a` given as another
  option's value (`--name -a`), which the deck never passes;
- drops `--session-dir <value>` (both words) and `--session-dir=<value>`, printing one line
  `pi-tester: argument --session-dir dropped ...` for each, since it pins pi's session directory itself and
  pi keeps the last one; a bare `--session-dir` as the last argument is dropped alone (issue #717);
- drops `--agent-dir <value>` (both words), `--agent-dir=<value>` and a bare `--agent-dir` as the last
  argument the same way, printing one line `pi-tester: argument --agent-dir dropped ...` for each: pi 1.7.0
  sets `PI_CODING_AGENT_DIR` from the last `--agent-dir`, which would move the agent directory checked below,
  with its settings, auth, models and trust store, to one the wrapper never checked (issue #732);
- refuses to start, exiting 1, when `HOME` is not an absolute path, and when pi's agent directory
  `~/.pi/agent`, whose settings pi always trusts, is reached through a symbolic link (`~/.pi` or itself),
  is no directory, or lies physically (`cd -P`, `pwd -P`) in the working directory, so a `HOME` spelled
  `<parent>/./<unit>/h`, `<parent>//<unit>/h` or with a `..` before the unit folder's name, or one that
  reaches the unit folder through a symbolic link, is refused too;
- refuses to start, exiting 1, when the deck's pi extension `~/.pi/agent/extensions/dot-agent-deck` lies in
  the working directory by its spelling or its physical path, is reached through a symbolic link (itself or
  `~/.pi/agent/extensions`), is no directory or holds no `index.ts`, `index.js` or `package.json` that is a
  regular file and no symbolic link; the message names the step that writes it,
  `dot-agent-deck orchestrator setup`, after which the pane is restarted;
- refuses to start, exiting 1 with `pi-tester: pi's session directory <path> ...`, when
  `~/.pi/agent/sessions` or the unit's directory in it is a symbolic link, is no directory, or lies
  physically in the working directory; a missing one is fine, pi creates it. A working directory whose
  physical path (`pwd -P`) cannot be resolved is refused before that, by the agent directory's check
  (`pi-tester: pi's agent directory ... lies in the working directory, the unit folder`);
- starts pi as `pi --no-approve --no-extensions --session-dir ~/.pi/agent/sessions/--<P>-- --extension
  <installed refusal> --extension <deck extension> --skill <unit folder>/.claude/skills <the remaining
  arguments>`, where `<P>` is the unit folder's physical path (`pwd -P`) without its leading `/` and with
  every `/`, `\` and `:` a `-`: pi's own default session directory for that folder (pi 1.6.1 and 1.7.0), so
  its sessions stay where they were and `--continue` or `/resume` finds them as before (the deck itself
  resumes no pi session; ADR 0044, amendment for issue #717), under `env -i` with only the variables it
  lists, each with its reason: `DEEPSEEK_API_KEY`, `HOME`, `PATH`, the terminal, locale, `TMPDIR` and
  `XDG_*` variables, and the deck's pane variables (`DOT_AGENT_DECK_PANE_ID`,
  `DOT_AGENT_DECK_PANE_CAPABILITY`, the socket and the like) that its pi extension and
  `dot-agent-deck work-done` need, plus the marker `SHIFT2EU_PI_TESTER=1`, which makes
  `/etc/profile.d/shift2eu.sh` leave `daemon.env` unsourced in the tester's login shells, and
  `PI_OFFLINE=1`, set by the wrapper whatever the pane holds and never on the allow list (issue #819): pi
  then downloads no tool (`fd` and `rg` come from apt), checks no version, refreshes no model catalog and
  uploads no bug report, while its DeepSeek calls go on as before; a model added after the pinned pi
  release shows up only with a Renovate pi bump. The other agents' keys, the GitHub token variables and
  the telemetry headers are not in pi's environment, so printing it shows only the DeepSeek key and the
  pane variables. Behind [the sandbox](dev-environment-explained.md#the-pi-roles-sandbox), pi's refusal
  stays as the second layer: its file tools refuse the App token folder `~/.config/shift2eu` (by path and
  as an ancestor of a `grep` or `find`; a glob may name it) as they refuse the deck's, and its patterns
  refuse a command naming that folder, the token or identity file or the marker `SHIFT2EU_PI_TESTER`, or
  starting a command with a cleared or fresh environment (`env -i`, `env -`, `exec -c`, `sudo -i`,
  `su -l`, `su -`); a program the tester writes and runs can bypass both.

pi looks for `fd` at its start: `~/.pi/agent/bin/fd` first, then `fd` and `fdfind` on the `PATH`, and with
none of them it downloads the latest fd release from GitHub into `~/.pi/agent/bin`, unpinned and unchecked.
The VM therefore has Ubuntu's `fd-find`, linked as `/usr/local/bin/fd` (installed by agents-host; issue
#800). pi prefers `~/.pi/agent/bin` over the `PATH`, so a copy it downloaded earlier would shadow apt's.

## The refusal's limits and costs

ADR 0044, the amendment's consequences:

- It is lexical. A single bash command can still get past it by quoting or globbing a folder name, or
  through a symlink (the file tools resolve `~` and `..`, not symlinks); a login shell with a fresh
  environment that the patterns do not spell drops the marker without naming it: `ssh localhost`,
  `sudo -u <the same user> bash -l`, a GNU long-option abbreviation (`env --ignore`, `su --log`), an option
  after the operand (`su x -l`) or after an option with a value (`env -P dir -i`, `env --unset=X -i`).
  The boundary is the sandbox, not these patterns.
- A bash command whose text holds the marker `SHIFT2EU_PI_TESTER`, `agents-app-token` or
  `agents-app-identity` (not followed by `.` or a letter), `env -i`, `env -`, `sudo -i`, `su -l`, `su -`
  or `exec -c` is refused even as text (a bash `grep`, a `git commit -m`): use the grep tool and
  `git commit -F`. The grep and find tools may search the repository with a pattern
  or glob naming `agents-app` or the folder (issue #691), but not with a path under or above
  `~/.config/shift2eu`.
- A changed tester, reviewer or releaser command in `.dot-agent-deck.toml` starts no pane until the
  maintainer approves it in the deck.

# 0051. Notify the maintainer through a Telegram digest sent by a root-owned shell script on a timer

- Status: Proposed
- Date: 2026-11-28

## Context

The maintainer wants to hear on their phone when the dispatcher needs them (issue #644): a PR ready for
merge, a decision, a restarted unit, a CI job that failed again after its one re-run, the scheduled audit or
a release finishing, the brief file written while they are away. They want the moments bunched into one
message every `digest_minutes` (two hours by default), not one message per event, and a switch they can
flip without editing the repository. Notifications are off until they turn them on.

Three constraints shape the answer:

- The bot token sends messages as the bot. It must never reach an agent (CLAUDE.md rule 3), the
  repository, a log, or a command line, where `ps` shows it to every process of the VM. Every agent in the
  VM reads `~/.config/dot-agent-deck/daemon.env`, so the token cannot live there (the maintainer's decision
  on issue #644).
- A notifier is a way out of the VM. It should be the narrowest one possible: one endpoint, nothing
  inbound. dot-agent-deck's MCP-based notification server orphaned itself and burned a CPU core for
  36 hours, so no long-running process either.
- The sender must keep working when the dispatcher stalls: it is the dispatcher's stall the maintainer most
  needs to hear about.

## Decision

A POSIX shell script, `dev/notify.sh`, installed root-owned at `/usr/local/lib/shift2eu/notify/notify.sh`
by `dev/lima.yaml` (and reinstalled by `make vm-notify` after a merge), run every five minutes by the VM
user's systemd timer `shift2eu-notify.timer` (units root-owned in `/etc/systemd/user`). The dispatcher
queues a moment with `notify.sh queue <kind> "<text>"`; the timer's `notify.sh send` sends the queue as one
digest.

- **Shell, not Go.** It needs no build step, runs straight from a systemd unit and from the dispatcher's
  shell, and the VM has `curl`; it matches dot-agent-deck's own `scripts/notify.sh`. It is held by
  shellcheck (`make lint`) and by `test/devenv/notify_test.go`, which runs it against a fake `curl`, a
  temporary home and a fixed clock (`SHIFT2EU_NOTIFY_NOW`).
- **Installed copy.** The timer and the dispatch skill run the root-owned copy, never the workspace's, so a
  branch's edit of `dev/notify.sh` changes nothing until the maintainer reviews, merges and runs
  `make vm-notify`, as for the tester's wrapper (issue #692). `dev/lima.yaml` embeds the script byte for
  byte, and a test holds the two copies together.
- **Files, outside every workspace.** Settings `~/.config/shift2eu-notify/notify.conf` (`enabled`,
  `digest_minutes` 1 to 1440; off and 120 when absent); secrets `~/.config/shift2eu-notify/telegram.env`
  (mode 0600, `TELEGRAM_BOT_TOKEN=` and `TELEGRAM_CHAT_ID=`); queue and last-send stamp under
  `~/.local/state/shift2eu-notify/`. Both config files are parsed line by line and never sourced, and a
  value of the wrong shape counts as missing. Appends and the send run under one `mkdir` lock.
- **The switch is the script's** `on`, `off` and `status`, writing the settings file: it works from a VM
  shell without a checkout, and no make target or repository edit is involved.
- **Off means not queued.** While off, `queue` drops the moment (one stderr line, exit 0) and `send`
  sends nothing, so turning notifications on never brings a burst of stale moments, and nothing is stored
  while the maintainer did not ask for it.
- **An `urgent` kind** skips the digest wait (still one message, still the whole queue), for the moments
  that are too late two hours on: the audit's publish failing twice, a stall of more than an hour.
- **Fixed moments.** Eight kinds; a text of at most 200 characters from `[A-Za-z0-9 #.,:;()/_+=-]`,
  anything else refused with exit 2 and never echoed. The dispatch skill fixes each moment's shape and
  forbids secrets, findings, file contents, branch or unit names and anything from a unit's report.
- **One way out.** The only endpoint is `https://api.telegram.org/bot<token>/sendMessage`, POSTed with
  `chat_id` and `text` form fields, `--proto =https`, `--max-time 20`. No `getUpdates`, no webhook, no
  inbound path at all. curl's output is discarded.
- **Token off argv.** The URL and the fields reach curl as its config on standard input (`curl --config -`),
  written by the shell's builtin `printf`, so the token is on no process's command line. `--disable` comes
  first, so curl never reads `~/.curlrc`, where a trace, a proxy or `--insecure` could send the token and
  the text elsewhere; agents are denied editing that file too.
- **Failure is quiet and retried.** A missing secrets file, token or chat id, or a failing curl, prints one
  line naming what is missing (never a value), keeps the queue for the next tick and exits 0, so the timer's
  unit never fails. This holds for `send`, the timer's run; `test`, the maintainer's setup check, fails
  loudly instead (amendment of 2026-11-28 below), and `send` exits 1 when its state directory fails it
  (amendment of 2026-11-30 below). The digest is capped at Telegram's 4096 characters, the
  oldest moments shown whole and the rest counted in a last `and M more` line. Those M moments leave the
  queue with the rest: they are dropped, not carried to the next digest.
- **Delivery of the pair (PRD #730, decision 8 (a)).** A host target, `make vm-notify-key`, reads
  `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID` from its environment on the Mac (wherever the host clone's
  `.envrc` gets them: the Keychain today, 1Password after PRD #730) and writes the sender's file in the VM
  over standard input, like `make vm-env` and PRD #646's `make vm-telemetry-key`. It refuses a missing or
  malformed value before calling limactl, says "Nothing was written", and never shows a value. It survives a
  rebuild and never touches `daemon.env`.

## Alternatives considered

- **A Go program under `ci/` or `dev/`.** Stronger typing and the project's test conventions, but a build
  step and a binary to install and keep in step with the source in the VM, for a few dozen lines of queue
  handling around one curl call.
- **The token in `daemon.env`.** One file fewer, but every agent in the VM reads it (the deck passes it to
  every pane), so every agent could take the bot over. Refused by the maintainer.
- **Queue while off, drop at the next send.** Leaves moments on disk the maintainer never asked for and
  makes "on" a moment of surprise; not queuing is simpler and says plainly what happened.
- **Sending from the dispatcher's own loop.** No timer to provision, but a stalled dispatcher would then
  also stall its notifications.
- **A make target as the switch.** Needs a checkout on the Mac and a VM call for a one-line file the VM
  user can write directly.
- **Typing the pair by hand in the VM (decision 8 (b)).** Lost at every rebuild, and a token pasted into a
  VM shell lands in its history.

## Consequences

- The maintainer gets at most one message per `digest_minutes`, sooner only for an urgent moment, and none
  while notifications are off. `notify.sh test` sends one fixed message on demand, whatever the switch.
- New host targets `make vm-notify-key` and `make vm-notify`, both in `HOST_TARGETS`, refusing a run outside
  the host clone. After a merge that changes `dev/notify.sh` or the units, the maintainer runs
  `make vm-notify` (or rebuilds the VM); agents never do.
- Rule 3 has new deny entries: `.claude/settings.json` refuses commands naming `telegram.env` or
  `shift2eu-notify`, and reads, edits and writes under `~/.config/shift2eu-notify/` and edits and writes of
  `~/.curlrc`; pi's list refuses commands naming `telegram.env` or `shift2eu-notify` (and, as before,
  `~/.config/shift2eu*`). The dispatcher's call, `/usr/local/lib/shift2eu/notify/notify.sh queue ...`,
  names neither and stays allowed. The deny entries are a guard, not a boundary: agents run as the VM user,
  who owns the secrets file. They also refuse the timer's journal and `systemctl --user status
  shift2eu-notify.timer`, which are the maintainer's to read.
- `make vm-notify-key` is one of the `.envrc` guard's targets (issue #402), as it carries the bot token
  from the maintainer's shell; `make vm-notify` carries no credential and is not. Its VM side also refuses
  a `~/.config/shift2eu-notify` that is a symlink or no folder, before it creates or writes anything.
- The dispatch skill gains one call per moment; units still never notify.

## Amendment (2026-11-28, issue #743)

- **`notify.sh test` fails loudly.** `test` is the run a maintainer makes after `make vm-notify-key` to see
  that the pair works, so a missing or malformed token or chat id now exits 1 with a line of its own,
  `notify.sh: test notification not sent: <name> missing or malformed in ...`, naming the variable and
  never its value, and calls no curl. `send` keeps exit 0 and the queue in the same cases, as decided above.
- **curl gets an allow-listed environment.** The one call that leaves the VM runs as
  `env -i PATH="${PATH}" LC_ALL=C curl ...`: curl reads proxies, CA bundles, a config directory and a TLS
  key log from its environment, and the user manager's environment is the VM user's to set. An allow list,
  not `env -u`, because a deny list misses the lowercase variants (`https_proxy`), `CURL_HOME`,
  `SSLKEYLOGFILE` (which would write the TLS session keys, and so the token, to disk) and whatever variables
  curl reads in a later release. It is a guard, not a boundary: the same VM user can read `telegram.env`.
  PATH is carried so curl is found, and LC_ALL=C keeps its messages stable.
- **PATH is pinned where the notifier is run, not in `notify.sh`.** `env` and curl are both looked up
  through PATH, and the VM profile puts the agent-writable `~/.local/bin` first, so a planted `curl` or
  `env` there would get the token on its standard input. "Same user" does not settle it: an agent's only
  guard on `telegram.env` is the deny patterns, and a planted binary bypasses them. So
  `shift2eu-notify.service` sets `Environment=PATH=/usr/bin:/bin`, and the maintainer's documented commands
  (and `make vm-notify-key`'s hint) run `/usr/bin/env PATH=/usr/bin:/bin .../notify.sh`. `notify.sh` itself
  keeps the caller's PATH, so the tests can supply their fake curl through it. What remains: a run of
  `notify.sh` by hand without the pin, and the dispatcher's `queue` runs, which never call curl. The pin
  closes a planted binary on PATH, not these same-user routes, which the deny patterns do not catch either:
  a user unit or drop-in under `~/.config/systemd/user/` (`shift2eu-notify.service` or
  `shift2eu-notify.service.d/*.conf`), which takes precedence over `/etc/systemd/user` and can reset PATH or
  `ExecStart` after a `daemon-reload`; `systemctl --user set-environment` (`LD_PRELOAD`, say), which
  `Environment=PATH` does not clear, and `/bin/sh` reads `telegram.env` in-process (only curl is behind
  `env -i`); and the VM user's shell startup files, which can redefine even `/usr/bin/env` as a function in
  an interactive bash, so the documented pinned command is only as good as the maintainer's shell. The
  first two are now denied (amendment of issue #754, below).

## Amendment (2026-11-29, issue #754)

- **The systemd routes into the timer are denied.** Both agents refuse, as commands, `systemctl`
  `set-environment`, `unset-environment`, `import-environment`, `edit`, `daemon-reload` and `daemon-reexec`
  (matched on the verb, so `systemctl --no-pager --user set-environment` is refused too, and so is a verb in
  quotes, after a tab or, in pi, after a backslash); the verbs that write a unit symlink into
  `~/.config/systemd/user` and reload the manager implicitly as they do it, `link`, `enable`, `reenable`,
  `add-wants`, `add-requires`, `preset`, `preset-all` and `mask`, matched the same way, while `is-enabled`
  and `list-unit-files` stay allowed (Claude Code's rules spell `enable`, `link` and `mask` with the
  separator before them, so `is-enabled` is not caught); `dbus-update-activation-environment` anywhere in a
  command and any command naming `org.freedesktop.systemd1`, which covers `busctl`, `gdbus` and `dbus-send`
  calling the manager's `SetEnvironment` or `Reload`; and any command naming `systemd/user` (also with a
  doubled separator), the manager's directory under `/run/user/<uid>/systemd` (the uid spelled in any way,
  `$(id -u)` too) or `$XDG_RUNTIME_DIR/systemd` (also with a brace or a quote before the slash,
  `"$XDG_RUNTIME_DIR"/systemd`: Claude Code by its glob, pi by its pattern, issue #754), or `environment.d`. As
  file-tool calls, both refuse an edit or a write under the whole of `~/.config/systemd/` (not `user/` alone:
  `user.conf`, `user.conf.d/` and `user.control/` sit beside it), `~/.local/share/systemd/`, `/run/user/`
  and `/var/run/user/` (`/var/run` is a symlink to `/run`, and both checks compare spellings), and
  `~/.config/environment.d/` (Claude Code's `Edit`/`Write` rules, `//run/user/**` and `//var/run/user/**` for
  the absolute paths; pi's extension, by resolved path, `~` and absolute alike, `/run/user` and
  `/var/run/user` whole so that no uid is looked up).
  The whole of each directory is refused, not the notifier's unit names: a top-level drop-in under
  `service.d/` applies to every user service, and a file in `~/.config/environment.d/`, configuration the
  user manager's environment generator reads, sets a variable for every unit the manager starts.
  `unset-environment` and `preset-all` are refused by rules of their own (issue #770, below). Reading a unit
  stays allowed to pi's read tool, and `systemctl --user status`, `list-timers`, `restart` of another unit
  (pinned by the tests), `busctl --user list` and `journalctl --user` stay allowed to both agents. The broad
  `shift2eu-notify` rule of issue #644 is kept as it is: a security fix does not narrow a deny.
- **The service drops the loader's and glibc's variables.** `shift2eu-notify.service` sets
  `UnsetEnvironment=LD_PRELOAD LD_LIBRARY_PATH LD_AUDIT GCONV_PATH LOCPATH` in both copies (`dev/lima.yaml`,
  `dev/vm-notify.sh`), so a value an earlier `set-environment` left in the user manager's environment does
  not reach the sender: `LD_AUDIT` loads a shared object as `LD_PRELOAD` does, and `GCONV_PATH` and
  `LOCPATH` point glibc at modules it loads. `Environment=PATH=/usr/bin:/bin` stays its only `Environment=`
  line. Not taken: wrapping `ExecStart` in `env -i` would not help against `LD_AUDIT`, since `/usr/bin/env` is
  itself dynamically linked and the variable takes effect before it runs.
- **What still stays open.** The agents run as the same user as the timer, so all of this guards an agent's
  ordinary tool calls; it is not a boundary. The stock D-Bus CLIs are refused, but a program or an
  interpreter that calls the user manager's D-Bus API itself (`SetEnvironment`, `Reload`) is not, nor one
  that writes the unit files directly, and a spelling the patterns do not name (`$XDG_CONFIG_HOME`, where
  `$XDG_RUNTIME_DIR` is now refused; a verb quoted inside the word, `ed''it` or `ed"it"`; a path built at run
  time) slips them. pi's path check is lexical (`path.resolve`), not symlink-resolving: a
  symlink made earlier to a systemd directory under a name the list misses gets past it. Refusing
  `daemon-reload` delays a drop-in, it does not close it: one written anyway takes effect at the next start
  of the user manager (a VM restart). The shell startup files of the amendment above stay open; `BASH_ENV`
  is no route here, as `notify.sh` runs under `/bin/sh` (dash), which ignores it and reads `ENV` only when
  interactive. A boundary would need the sender to run under another user, as a system service: a possible
  follow-up.

## Amendment (2026-11-29, issue #763)

The maintainer's redesign: the digest is the current state at fixed weekday slots, not a log of moments
every `digest_minutes`. It replaces the decision's `digest_minutes`, `urgent` kind, eight fixed moments and
the cap that dropped what it left out; everything else above (the installed copy, the files' parsing, the
switch, the one way out, the token off argv, the allow-listed curl, the PATH pin, quiet failure for a
missing secret or a failing curl) stands.

- **When.** Monday to Friday, 10:00 to 18:00, in the zone `notify.conf` names with `tz=` (Europe/Amsterdam
  when absent or not a zone file the VM's zoneinfo holds, one opening with the `TZif` header; never the
  VM's clock zone, so the sender unsets `TZDIR` and `TZ` and runs `date` under its own `TZ`; if even the
  default zone is missing, `send` sends nothing, keeps the queue and says so in one stderr line). The timer
  fires every five minutes of every day, `OnCalendar=*:0/5`, in both copies of the unit (`dev/lima.yaml`,
  `dev/vm-notify.sh`), and owns no weekday, window or zone: `tz=` alone decides, and the sender decides
  which tick is a slot: 10:00, 12:00, 14:00, 16:00 and 18:00, each due for its first ten minutes. A slot
  goes out once (`last-slot` under the state directory holds the last one sent, written through a temporary
  file and `mv`); a send that fails, for curl or for a missing secret, does not mark it, so the slot's next
  tick tries again. The service unsets `SHIFT2EU_NOTIFY_NOW`, `TZDIR` and `TZ` beside the loader
  variables, so the user manager's environment cannot move the clock or the zone.
- **What.** One entry per target: `queue pr <n> "<at most six words>"` and
  `queue decision <n> <pr|issue> "<one short sentence>"`; queuing the same target again replaces its text and
  keeps its position, and `resolve pr <n>` / `resolve decision <n> <pr|issue>` removes it (exit 0 when there
  is none). A slot sends the open entries in a fixed format, with no time and no date:
  `There are P PRs and D Decisions waiting on you:`, naming only the non-empty sections' counts, a count of
  one in the singular and `There is` when the first count is one (`There is 1 PR and 2 Decisions waiting on
  you:`, `There are 2 PRs and 1 Decision waiting on you:`, `There is 1 Decision waiting on you:`; the
  maintainer on 2026-11-30), then each non-empty section after a blank line, the
  PRs as `PR #<n> <text>` and the decisions as `Decision <i> for PR #<n>:` (or `Issue #<n>`) with the text on
  the next line, both in first-queued order, the counts and the numbers computed at send time. With nothing
  open, nothing is sent. Entries stay open until resolved, so every slot sends them again.
- **Immediate kinds.** `queue blocker "<text>"` (a CI job that failed again after its re-run, a unit stuck
  on something only the maintainer can fix, the audit's publish failing twice, a full disk; never a
  decision) and `queue restart-ready`. Between slots, from 10:00 to before 18:00 on a weekday, each goes
  out within five minutes (the next tick) as one line, `Blocker: <text>` or `Ready for restart`, at most
  three per tick, oldest first, so one send never holds the lock long enough to be cleared as stale; each
  is removed once sent; the same blocker text or a second restart-ready is one entry. At any other time,
  after the 18:00 slot included, they wait and lead the next slot's message, their lines, a blank line,
  then the digest (just their lines when nothing else is open), and that send removes them. A send removes
  what it delivered by kind, key and text, never by a line position counted before the post, so an entry
  queued or resolved while a post ran is not lost.
- **The old queue format.** A line of the format before this amendment (`<epoch><TAB><kind><TAB><text>`)
  is never counted or sent, and the next `queue` or `resolve` rewrite drops it, saying how many on stderr,
  never their text.
- **The cap.** A message stays within Telegram's 4096 characters: the header keeps the full counts, the
  oldest entries are shown whole and a last `and N more` line counts the rest. Unlike the decision above,
  the cap consumes nothing: what it left out stays open for the next slot.
- **Dropped.** Unit restarts, CI moments other than blockers, the audit's and releases' outcomes and the
  brief file no longer go to Telegram; `ready`, `restart`, `ci`, `audit`, `release`, `brief` and `urgent`
  are refused with exit 2, so a dispatcher still on the old table hears it. Every other shape (a number
  that is not 1 to 9 digits, a target that is neither `pr` nor `issue`, a PR text of more than six words, a
  text outside the character set or over 200 characters) is refused the same way, and a refused text is
  never printed.
- **`digest_minutes` is removed.** An installed `notify.conf` that still holds the line keeps working: the
  sender ignores it, and `on` and `off`, which write `enabled=` and keep `tz=`, drop it. No migration step.
- **Not taken.** Systemd's own calendar for the slots (`Mon..Fri 10..18/2:00`) alone: it would leave the
  window, the once-per-slot check and the immediate kinds between slots to a second timer, and the sender
  would still need the zone to tell a slot from a retry. One timer every five minutes keeps every rule in
  the sender, where the tests run it against a fixed clock.

## Amendment (2026-11-30, issue #781)

- **`send` fails visibly on a failing state directory.** A missing or malformed secret or a failing curl
  stays quiet as decided above: nothing went out, the queue is kept, exit 0. A state directory that fails
  the sender is no longer quiet: `send` exits 1 without the success line, so the timer's
  unit fails and the maintainer can see it.
- **Files before the post.** Both send paths make the temporary files the drop needs (the delivered list
  and the new queue) before the first post. When they cannot be made, nothing is posted: every entry stays
  queued and the slot stays due.
- **After the post.** When the sender cannot record what it sent, drop the sent entries or write
  `last-slot`, the post has gone out and `send` exits 1; the next tick posts it again, at every tick while
  it is due, until the write succeeds (a full disk, say): an immediate entry at every tick it may go out, a
  slot's digest at the remaining ticks of the slot's ten-minute window and then at the next slot. A repost is preferred to a lost message.
- **No leftovers.** The temporary files are removed on exit and on a signal, before the lock is released.

## Amendment (2026-11-30, issue #770)

- **The verb rules are anchored, and name every start bash builds the verb after.** The `*systemctl*<verb>*`
  globs of issue #754 refused `systemctl --user status && git commit -F .scratch/edit-msg`, so Claude Code's
  rules now name the verb only after a character that starts a word for bash. For each of the fourteen verbs
  (`set-environment`, `unset-environment`, `import-environment`, `edit`, `daemon-reload`, `daemon-reexec`,
  `link`, `enable`, `reenable`, `add-wants`, `add-requires`, `preset`, `preset-all`, `mask`) a rule
  `*systemctl*<c><verb>*` exists for every start `<c>` of: a space, a tab, `'`, `"`, `\`, `}` (the end of
  `${e}`), a backtick, `$(` (any `$(...)` before the verb), `{` and `,` (a brace expansion, `{verb,}`,
  `{,verb}`, `{--user,verb}`) and a newline (a bare one, or the second half of a line continuation; a JSON `\n`
  in the rule, which the test's `claudeBashRuleMatches` compares as one literal character; whether Claude
  Code's own matcher lets a `*` and that literal reach across a newline is not visible from this repository,
  see below). `unset-environment` and `preset-all` have rules of their own, not only a prefix of
  `set-environment` and `preset`; `preset-all`'s non-space starts are those of `preset`, which reach it as a
  prefix. `preset` alone is also bounded at its end, so `presets` stays allowed: after the space start it must
  be followed by a space, a tab, `'`, `"`, `$`, a backtick, `{` (`preset{,}`, which bash expands to
  `preset preset`), a newline, or end the command; `>` and `<` (a redirection glued to the verb,
  `preset>/dev/null`) and `\` and a newline (`preset\` continued on the next line) end it too. A
  parameter expansion holding the verb as its default, alternative or assigned value (`${x:-edit}`,
  `${x-daemon-reload}`, `${x:=link}`, `${x:+enable}`) is refused by a rule `*systemctl*${*<verb>*` for each of
  the fourteen verbs, in the style of the `$(` rules.
- **pi's starts, exactly.** pi's one pattern reaches the verb, after `systemctl`, across any text but a
  newline, `;`, `&` or `|`, and across up to eight separators in all, each a line continuation (`\` and a
  newline) or a redirection whose own characters would otherwise end the scan (`2>&1`, `>&2`, `<&3`, `>|f`,
  `&>f`). The verb must then start after one of: a space, a tab, a newline, `{`, `,`, `}` (the end of `${e}`
  or of a brace, `{{,}edit,}`), a backtick (`` `:`edit ``) or `)` (`$(:)edit`), or after a parameter
  expansion's operator, `${` and a name followed by `-`, `=`, `+` or `?` (with or without `:`), or by a
  `/pattern/` or `//pattern/` substitution (`${x/a/edit}`). Any run of `'`, `"`, `\` and `$` may sit between
  that start and the verb, so `$'edit'` is reached. The verb ends at the end of the command or at a space, `;`,
  `&`, `|`, `(`, `)`, `<`, `>`, a backtick, `'`, `"`, `{`, `}`, `,`, `\` or `$`. pi lacked three starts
  Claude Code's rules have (closed by the amendment of issue #777, below): a `$(` whose substitution holds a `;`, `&` or `|` before the verb
  (`$(:;echo edit)`), since the scan stops at those characters; a verb after more than eight separators; and a
  `'`, `"` or `\` right after a word character (`"$x"edit`, `$x"edit"`, `$x'edit'`, `$x\edit`, for every one
  of the fourteen verbs), since pi counts a quote or backslash only after one of its own starts, while Claude
  Code's `'<verb>`, `"<verb>` and `\<verb>` rules take it anywhere after `systemctl`.
  The parameter expansion is written as a name and an operator, not as any text up to `}`: the looser form
  cost Node 7.9 s on 20,000 characters of repeated `systemctl ${`, the bounded one 87 ms, and no worst case
  measured on 20,000 characters (long runs of spaces, of continuations, of redirections, of `${`, and repeated
  `systemctl`) took more than 110 ms, against 74 ms for the pattern before this change, so `TestPiEnvDenyListPatternsCannotBacktrackWithoutBound`
  (issue #540) holds by structure and by measurement.
- **A bare newline is a false refusal, not a bypass.** `systemctl --user` followed by a newline and
  `daemon-reload` is refused by both agents, but bash runs the second line as a command of its own, not as
  systemctl's verb: the refusal costs a command nobody needs. Only the backslash-newline continuation
  (`systemctl --user \` and `daemon-reload` on the next line) is a real spelling of the verb.
- **What stays open.** Claude Code splits a compound command, and may split a command substitution, before it
  matches a rule against each part; how it does so is not visible from this repository, so the rules for a
  bare newline and for `$(`/backtick starts guard the spelling the test pins, not a verified behaviour of
  Claude Code (review finding S3). A verb built at run time still slips both agents, as the amendment of
  issue #754 says. The empty-quote and brace spellings inside the verb (`ed''it`, `ed{,}it`), a positional or
  special parameter that expands to nothing glued before it (`systemctl --user $@edit x.service`, `$1edit`,
  `$*mask`: bash runs each as the verb, `printf '[%s]\n' $@edit $1edit $*mask` prints `[edit]`, `[edit]`,
  `[mask]`) and the quote-after-a-word starts pi lacked are closed by the amendment of issue #777, below.
- **Accepted false refusals.** The `$(*<verb>*` and `${*<verb>*` rules reach anything after a `$(` or `${`,
  so `systemctl status $(cat x) && git commit -F .scratch/edit-msg` is refused. The `,` start refuses
  `systemctl --user list-units --type=service,mask`, a read whose type list names `mask`. And a read-only
  command whose argument holds a rule's text is refused like the command it names: a `grep` for
  `systemctl --user edit` in the repository, for one, is refused in both agents; search with the agent's grep
  tool instead.
  The pattern's change reaches pi only after the maintainer runs `make vm-pi-tester`, since the tester runs the
  installed, root-owned copy.

## Amendment (2026-12-01, issue #777)

- **Patterns, not a shell parser, in both agents.** The gaps the amendment of issue #770 left open are closed
  in the pattern and in the globs. A parser would read the command as bash does, but neither agent can run
  one in its refusal (Claude Code matches globs, pi's extension matches the list's regular expressions in
  Node), and a parser of our own would be a second, larger thing to keep right. The rules stay a second layer
  beside CLAUDE.md rule 3; the VM is the boundary.
- **pi, four patterns in place of one.** The verb rule keeps its scan and its bound of eight separators, and
  now takes `'`, `"` and `\` as starts of their own, so a quote or backslash right after a word character
  (`"$x"edit`, `$x"edit"`, `$x'edit'`, `$x\edit`) reaches the verb for all fourteen verbs, and lets up to
  eight of `'`, `"`, `\`, `$` and the special parameters `$@`, `$*`, `$!`, `$0`-`$9` sit between the start and
  the verb (`$@edit`, `$1edit`, `$*mask`). Three patterns join it, with the same start, run, verbs and end:
  one crosses any number of continuations (`systemctl`, any text but `;`, `&` and `|`, newlines included, a
  `\`, then text with no `\`), so nine or twelve `\`-newline continuations before the verb are reached; one
  enters a `$(` and reads to its `)` or the next `(`, whatever `;`, `&` or `|` it holds
  (`$(:;echo edit)`); and one refuses a `systemctl` command holding an empty quote pair or a brace
  alternative anywhere (`''`, `""`, `{,`, `,}`), which covers `ed''it`, `e""dit`, `ed{,}it` and `ma{,}sk`.
- **Claude Code.** For each of the fourteen verbs a rule `*systemctl*$*<verb>*` (the `$` followed by
  anything, so `$@`, `$1` and `$*` before the verb are reached, as `$(` and `${` already were), the same
  four empty-pair and brace rules (`*systemctl*''*`, `*systemctl*""*`, `*systemctl*{,*`, `*systemctl*,}*`),
  and `preset` ended by `)`, `}`, `,`, `;`, `&` or `|` (`(systemctl --user preset)`,
  `{ systemctl --user preset;}`, `systemctl --user preset,x`); `presets` stays allowed in both agents.
  Whether Claude Code's own parser reads a rule holding `)` before its closing paren, `Bash(*systemctl*
  preset)*)`, as the test's matcher does is not visible from this repository, as for the `$(` rules.
- **Bounded, by structure and by measurement.** No pattern repeats a group more than eight times
  (`TestPiEnvDenyListPatternsCannotBacktrackWithoutBound`, which now checks `reviewerPatterns` too). Measured
  in Node on 20,000 characters (2026-12-01, the inputs of the amendment of issue #770 plus repeated
  `systemctl $(`, repeated `systemctl \`, a `$(` followed by text, a continuation followed by lines and runs
  of quotes and of `$@` after `systemctl`), the worst case of the systemctl patterns is 205 ms (repeated
  `systemctl ${`), against 120 ms for the same input before this change; repeated `systemctl \` costs 152 ms,
  repeated `systemctl $(` 118 ms, repeated `systemctl` 162 ms, every other input under 3 ms. The slowest input
  of the whole list, 20,000 characters of alternating quotes after `systemctl`, costs 1.7 s in one of the
  shared env prefix patterns, as it did before this change (1.8 s); the extension's 32 KB limit bounds it.
- **Accepted false refusals.** pi refuses a `systemctl` command holding an empty quote pair or a brace
  alternative anywhere before a `;`, `&`, `|` or newline, and a multi-line command that names `systemctl`,
  holds a `\` later and a verb at a word start after that; Claude Code's `$*<verb>*` rules refuse any
  `systemctl` command with a `$` before a verb's text (`systemctl --user status $u && cat linker.md`), and
  its empty-pair rules refuse `systemctl ... ""`. None of these is a command the agents need.
- **What stays open.** A verb built at run time (`v=ed; systemctl --user ${v}it`, `eval`, a script the agent
  writes) slips both agents: no pattern can follow a value. A quote pair with text inside the verb
  (`e'd'it`) is closed by the round-2 amendment below.
  More than eight redirections joined by `&` or `|` characters (`2>&1` nine times) before the verb are past
  pi's bound, since its continuation pattern stops at those characters.

## Amendment (2026-12-01, issue #777, round 2): the spellings inside the verb

The audit of the amendment above (its L4) found the spellings that put a backslash, an expansion, a
substitution or a quote with text between the verb's letters: `ed\it`, `ed${x}it`, `ed$(:)it`,
``ed`:`it``, `e"d"it`, and their `mask` and `enable` twins. bash removes each before it splits the words,
so each runs the verb whole, and neither agent refused them.

- **pi, one pattern for every verb.** A `systemctl` command (up to a `;`, `&`, `|` or newline) in which a
  letter is followed right away by a backslash and a letter or a newline, by `${` or `$(`, by a backtick, or
  by a `'` or `"` and a letter is refused: `\bsystemctl\b[^\n;&|]*[A-Za-z](\\[A-Za-z\n]|\$[{(]|`|["'][A-Za-z])`.
  It names no verb, so it reaches every split of all fourteen verbs, and of any verb systemctl adds.
- **Claude Code, six rules.** Globs have no letter class, so Claude Code refuses a `systemctl` command
  holding any backslash, `${`, `$(`, backtick, `"` or `'` after `systemctl` (`*systemctl*\\\\*`, see round 3
  below for that spelling, `*systemctl*${*`, `*systemctl*$(*`, ``*systemctl*`*``, `*systemctl*"*`,
  `*systemctl*'*`). The older per-verb quote, backslash and substitution rules stay; these cover them.
- **Accepted false refusals.** pi refuses a `systemctl` command with a letter glued to a quote, a backslash or
  a substitution anywhere in it (`systemctl --user status a"b"`, `systemctl --user cat x${u}`). Claude Code
  refuses every `systemctl` command that quotes, escapes or substitutes anything, and anything after it in
  the same command line that does (`systemctl --user status "x.service"`,
  `systemctl --user status && git commit -m 'x'`): the agents name units bare and commit with `-F`, so none
  of these is a command they need, and `status`, `list-timers`, `is-enabled`, `list-unit-files` and
  `restart` with bare names stay allowed in both.
- **Bounded.** The pattern has no group repeat. Measured in Node on 20,000 characters (2026-12-01), its
  worst input is repeated `systemctl ` at 36 ms (repeated `systemctl \` 32 ms, `systemctl ${` 29 ms,
  `systemctl $(` 28 ms); the slowest input of the whole list is still alternating quotes in the shared env
  prefix patterns, 0.58 s, as before this change, bounded by the extension's 32 KB limit. Those figures were
  taken at 20,000 characters; at the 32 KB limit the list took seconds, which round 3 below and
  [ADR 0044](0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md)'s round-3 amendment fix.

## Amendment (2026-12-01, issue #777, round 3): Claude Code's rule escapes, and bounded `systemctl` tails

- **Claude Code unescapes a rule twice** (the audit's M1, read from the installed Claude Code 2.1.333). The rule's
  content is what lies between the first unescaped `(` after `Bash` and the final `)`. First the rule's own
  escapes come off: `\(` is `(`, `\)` is `)` and `\\` is one backslash. Then the wildcard matcher reads `\*` as a
  literal `*`, `\\` as a literal backslash and a backslash before any other character as a literal backslash;
  `*` is the only wildcard, so `?` is a literal character. Round 2's `Bash(*systemctl*\\*)` (JSON), the content
  `*systemctl*\*`, therefore refused only a literal `*` after `systemctl`, and `ed\it`, `ma\sk` and `en\able`
  were refused by no rule. The rule is now `"Bash(*systemctl*\\\\\\\\*)"` in JSON, the content
  `*systemctl*\\\\*`, which the first step turns into `*systemctl*\\*` and the second reads as a literal
  backslash followed by the wildcard. The per-verb `*systemctl*\<verb>*` rules were right already: the first
  step leaves `\e` alone, and the second reads it as a literal backslash before `e`. No other rule of the file
  holds a `?`, an escaped parenthesis or a doubled backslash. `claudeBashRuleMatches` in
  `test/architecture/claudesettings_test.go` models both steps, and `TestClaudeBashRuleMatchesReadsTheRuleAsTheCLI`
  pins it.
- **pi's `systemctl` tails are bounded.** Every `systemctl` pattern read the rest of its command from each
  `systemctl` on the line, which cost seconds at the extension's 32 KB limit on a line of repeated `systemctl `.
  Each tail is now at most 512 characters (100 after a `>&`, `>|` or `&>`), and two patterns refuse a
  `systemctl` followed by 512 characters of one segment (no `;`, `&` or `|`), or by 100 after such a redirect,
  so every command the unbounded tails refused is still refused. Accepted false refusal: a `systemctl` command
  that long. Measured at 32 KB, load average 38 on 8 CPUs: repeated `systemctl ` 56 to 80 ms and `systemctl ${`
  62 to 72 ms across both lists (0.62 s and 0.55 s before); ADR 0044's round-3 amendment has the rest.

## Amendment (2026-12-01, issue #777, round 3b): Claude Code's whitespace, and the tab `preset` rule

- **Claude Code normalises whitespace before it matches** (the audit, read from the installed Claude Code
  2.1.333). Before the two unescape steps of round 3, the rule's content is trimmed, and every tab and every
  run of two or more spaces or tabs becomes one space; the command is normalised the same way. A tab in a rule
  is therefore a space, and a command written with a tab meets the space-written rules. A final ` *` is read
  as "a space and anything, or the end of the command": `Bash(env *)` refuses the bare `env` too (but not
  `envx`). `claudeBashRuleMatches` in `test/architecture/claudesettings_test.go` models both, and
  `TestClaudeBashRuleMatchesReadsTheRuleAsTheCLI` pins them.
- **The tab `preset` rule is gone.** `Bash(*systemctl*\tpreset*)` read as `*systemctl* preset*`, which refused
  `systemctl --user status presets.service` and `systemctl --user list-timers && ls presets`, the reads the
  bounded `preset` rules of issue #770 exist to allow. Its tab spelling, `systemctl --user<TAB>preset
  x.service`, is refused by `*systemctl* preset *` once the tab is a space, so the rule is removed and nothing
  it refused is allowed. The other tab rules (`*systemctl*\t<verb>*` for the thirteen other verbs and
  `*systemctl* preset\t*`) read as their space-written twins: they stay, duplicates that refuse nothing more and
  nothing less. No rule holds a double space or a leading or trailing space. Every final ` *` in the file
  only gains the bare command: for the deny rules (`env *`, `printenv *`, the `op *` spellings, the
  `-exec ... op *` rules, `*systemctl* preset *`) that refuses the same command without arguments, which
  `Bash(env)`, `Bash(op)` and `*systemctl* preset` refused already; for the allow rules (`go build *`, `go test
  *`, `go vet *`, `dot-agent-deck work-done *`) it allows the bare `go build`, `go test`, `go vet` and
  `dot-agent-deck work-done`, which write nothing the argument forms do not.

## Amendment (2026-12-03, issue #850): an idle slot is a blocker

- **A fifth blocker.** The *Immediate kinds* of the 2026-11-29 amendment (issue #763) name four blockers: a
  CI job that failed again after its re-run, a unit stuck on something only the maintainer can fix, the
  audit's publish failing twice, a full disk. The maintainer asked on 2026-12-03 for a fifth: a free slot
  that cannot be used because waiting PRs block every queued item. A slot is free (fewer than the unit
  limit's units running) and every approved queue item waits on a waiting PR: it needs that PR merged,
  touches the same files, or the review limit is reached.
- **Its text** names the free slots and the PR numbers, never a branch or unit name, e.g. `1 free slot
  idle: next items wait for PR #838 to merge`.
- **Its limits.** The dispatcher queues it once per situation, and again only when the number of free slots
  or the blocking PRs change. It does not apply to an empty queue, held or parked items, or items waiting
  for a decision (those are decisions). The dispatcher checks for it at every unit close, merge, queue
  change and stall check (the `dispatch` skill, *Notify the maintainer*).
- **The notifier is unchanged.** `queue blocker "<text>"` already sends within five minutes from 10:00 to
  before 18:00 on a weekday, and otherwise leads the next slot's message, as for the other blockers.
- Amended (2026-12-10, issue #916): the notifier `dev/notify.sh`, its installer `dev/vm-notify.sh`, the
  targets `vm-notify` and `vm-notify-key`, and `dev/lima.yaml` moved to agents-host, the repository the VM is
  now built from, and were removed from this repository. The decision stands; the notifier now lives in
  agents-host.

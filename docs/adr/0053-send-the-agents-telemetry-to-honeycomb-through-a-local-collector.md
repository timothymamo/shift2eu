# 0053. Send the agents' telemetry to Honeycomb's EU region through a local OpenTelemetry Collector that holds the key

- Status: Proposed
- Date: 2026-11-28

## Context

What the agent setup costs and where it stalls is known only from what the maintainer happens to see in the
deck's panes, the dispatcher's notes and GitHub (PRD #646). dot-agent-deck can already send OpenTelemetry:
its `agent.run` traces and warning logs, and, through the variables it passes to every agent, Claude Code's
metrics and events and pi's usage logs. Nothing is set up, because no endpoint is configured.

Three forces shape how to switch it on:

- **The key.** Honeycomb authenticates an OTLP request by a header holding the ingest key. If the daemon
  sends directly, the header must be in its environment, and the deck passes its `OTEL_*` variables to every
  agent it starts: every agent process would hold the key, and every tool it runs could print it.
  `daemon.env` is no place for it either: every login shell and every agent in the VM reads it, and
  `make vm-env` rewrites the whole file.
- **What must not leave.** Claude Code tags every metric and event with `user.email` (no switch turns it
  off), the Anthropic account ids and a stable per-install `user.id`. A sender can switch some of that off;
  nothing on the sending side can drop all of it at every level an attribute arrives at.
- **The port.** Lima forwards every TCP port a guest process listens on at `127.0.0.1` to the Mac's
  `127.0.0.1` unless a `portForwards` rule says otherwise, so a listener inside the VM is reachable from the Mac.

The PRD's twelve decisions were accepted by the maintainer on 2026-11-26; this ADR records the ones milestone 1
implements.

## Decision

Run **one local OpenTelemetry Collector** in the VM, `otelcol-contrib`, as the **system** service `otelcol`
under its own system account `otelcol` (no home, `nologin`), which receives OTLP over HTTP on `127.0.0.1:4318`
only, trims what must not leave, batches, and exports with `otlp_http` to **Honeycomb's EU region**
(`https://api.eu1.honeycomb.io`, free plan, one environment for the agents; PRD #646 decisions 1, 2 and 10).
The daemon, and through it every agent, gets only the endpoint `http://127.0.0.1:4318`: no key, no header.

- **The pin.** `dev/lima.yaml` pins `otelcol-contrib` v0.165.0 (published 2026-11-07: at least two weeks old
  when chosen, as decision 10 asks; v0.166.0 of 2026-11-24 was too new) by version and by the SHA-256 of
  `otelcol-contrib_0.165.0_linux_<arch>.tar.gz` per architecture, taken from the release's own
  `<asset>.sha256` files (the release publishes no single checksums file for contrib), each with its Renovate
  comment (`github-releases` for the version, `github-release-attachments` with `digestVersion` for the
  digests), as gh's, cosign's and shellcheck's pins are (ADR 0017). Provisioning checks the digest with
  `check_pinned_sha256`, then the release's keyless signature with the pinned cosign installed before it
  (`cosign verify-blob --bundle <asset>.sigstore.json`, issuer `https://token.actions.githubusercontent.com`,
  identity
  `https://github.com/open-telemetry/opentelemetry-collector-releases/.github/workflows/base-release.yaml@refs/tags/<version>`,
  HOME and the TUF cache under the step's temporary folder), before it extracts the archive, and installs the
  binary root-owned in `/usr/local/bin`. The release publishes a `.sigstore.json` bundle beside every archive;
  the certificates of v0.160.0, v0.164.0 and v0.165.0 all name that reusable workflow (called from
  `release-contrib.yaml`) at the release's tag, so the exact identity is built from the version param and a
  Renovate bump keeps it exact. The digest pins the bytes; the signature names who built them, so a digest
  bumped to an archive the project's release never built fails provisioning. The v0.165.0 amd64 archive and
  bundle were verified this way with cosign v3.1.6 when the check was written (an identity naming another tag
  fails).
- **The configuration** is `dev/otelcol.yaml`, written as a JSON document (valid YAML, which the Collector
  loads and `test/devenv` decodes), installed root-owned at `/etc/shift2eu/otelcol.yaml` from an inline copy
  in `dev/lima.yaml` that the tests hold byte-identical. One receiver (`otlp`, `http` only, `127.0.0.1:4318`),
  no extension, the Collector's own metrics off (`service.telemetry.metrics.level: none`, so nothing listens on
  `:8888`), its logs at `info`, no `debug` or `logging` exporter, so no exported data or header reaches the
  journal. Three pipelines (traces, metrics, logs): `memory_limiter`, `resource/trim`, `transform/trim`,
  `batch`, then `otlp_http/honeycomb`, the one exporter. `otlp_http` is the type otelcol-contrib v0.165.0's
  OTLP HTTP exporter names (`exporter/otlphttpexporter/metadata.yaml`: `type: otlp_http`,
  `deprecated_type: otlphttp`); the deprecated alias is not used, so a later release that drops it changes
  nothing here.
- **The trim** (the PRD's Privacy table, M1.3), at every level an attribute can arrive at: the `resource`
  processor deletes `user.email`, `user.account_uuid`, `user.account_id`, `organization.id`, `user.id`,
  `prompt`, `prompt_text`, `response`, `tool_parameters`, `tool_input`, `error`, `body`, the exception's
  `exception.stacktrace` and `exception.message`, the process's `process.command_args`,
  `process.command_line`, `process.command`, `process.executable.path` and `process.owner`, `user.name`,
  `host.id`, `host.ip`, `host.mac`, and the GenAI content names `gen_ai.input.messages`,
  `gen_ai.output.messages`, `gen_ai.system_instructions`, `gen_ai.prompt` and `gen_ai.completion`, and upserts
  `host.name=vm-shift2eu` and `deployment.environment.name=agents`; the `transform` processor
  (`error_mode: ignore`) deletes the same names, and `host.name` and `deployment.environment.name`, from the
  attributes of every scope (in each of `trace_statements`, `metric_statements` and `log_statements`), span,
  span event, metric data point and log record. Claude Code's content switches stay unset, so prompts,
  responses, tool details and raw API bodies are never produced; the trim is the second fence. Branch,
  repository, skill, role and dispatch names are kept (decision 7: the repository is public), and so are
  `agent.operation` and `agent.status` (decision 6).
- **The path backstop.** The agents work in the maintainer's home folder, and a command line, a file path or an
  error carries it, and with it the maintainer's user name. In the `resource` and `scope` contexts of all three
  statement lists and in the `span`, `spanevent`, `datapoint` and `log` contexts, the transform runs
  `replace_all_patterns(attributes, "value", "/(Users|home)/[^/[:space:]\"'=:;,&|()<>]+", "~")`, so
  `/Users/<name>/x` and `/home/<name>/x` (a name with dots too) become `~/x`, and then the same statement with
  `-(Users|home)-` in place of `/(Users|home)/`, as Claude Code names a project's folder by turning its slashes
  into dashes (`~/.claude/projects/-Users-<name>-agents-x`, `/tmp/claude-501/-home-<name>-x`): the whole
  dash-encoded segment after the marker becomes `~`, as the class does not stop at a dash, so the name goes
  with the rest of the folder's name, while `claude-opus-5-5`, `deck.run.id` and
  `/usr/local/bin/otelcol-contrib` stay as they are. In the `log` context two `replace_pattern(body, ...)`
  statements do the same to a string body, and in the `span` context
  `set(status.message, "")` clears the error message a failed span carries. The pattern and the replacement
  hold no `$`, so the Collector's `${...}`/`$$` expansion of configuration strings does not touch them, and
  the class is POSIX `[:space:]`, so no backslash escape has to survive JSON, OTTL's string unquoting and the
  tests' reading alike.
- **The statements were checked against v0.165.0's sources** (open-telemetry/opentelemetry-collector-contrib at
  tag v0.165.0): `processor/transformprocessor/README.md` lists the contexts `resource`, `scope`, `span` and
  `spanevent` for `trace_statements`, `resource`, `scope`, `metric`, `datapoint` and `exemplar` for
  `metric_statements`, and `resource`, `scope` and `log` for `log_statements`;
  `pkg/ottl/ottlfuncs/func_replace_all_patterns.go` takes `(target pcommon.Map, mode "key"|"value", regex,
  replacement, Optional[function], Optional[format])`; `pkg/ottl/ottlfuncs/func_replace_pattern.go` gets the
  target, sets it only when the value is a string and returns no error otherwise, so a map body is left as it
  is; `pkg/ottl/parser.go` unquotes OTTL string literals (`participle.Unquote("String")`);
  `pkg/ottl/contexts/ottlspan/README.md` lists `span.status.message` (a string) and
  `pkg/ottl/contexts/ottllog/README.md` `log.body` (any type). `error_mode: ignore` logs and skips a
  statement that errors at run time.
- **Known gaps of the trim.** Span links have no context in the v0.165.0 transform processor (the
  `xspanlink` OTTL context exists in `pkg/ottl/contexts` but the processor does not offer it), so a span
  link's attributes are neither trimmed nor redacted; nothing the agents emit today sets them. Exemplars'
  filtered attributes (the `exemplar` context) and a map-valued log body's nested strings (only a string body
  is redacted) are not covered either. A path under another root than `/Users` or `/home` (a `/tmp` folder
  named after the user, say) is not redacted. The backstop over-redacts on the other side: a URL with a
  `/home/` or `/Users/` path segment loses that segment and the one after it
  (`https://example.com/home/page` becomes `https://example.com~`), and so does a value with `-home-` or
  `-Users-` in it (`my-home-server` becomes `my~`, and a flag such as `--home-dir=/x` becomes `-~=/x`). The
  deny rules are not complete either: a line continuation (`sudo cat \`, a newline, then the path) splits the
  command where the rules look for `sudo` and the folder on one line, and passes them. They over-refuse on the
  other side: they read the command's text, not the commands it runs, so any command with the word `sudo`
  before a path naming `shift2e` is refused even when it runs no sudo, and the workspace path itself
  (`/Users/.../shift2eu/...`) names it: `grep -n sudo /Users/.../shift2eu/.../dev/lima.yaml` is refused. The
  workaround is the grep tool, or a relative path after a `cd`. Each of these is a later change if the data
  shows one.
- **The key** lives only in `/etc/shift2eu/otelcol.env`, as `HONEYCOMB_API_KEY=<key>`, `root:otelcol`, mode
  0640, in `/etc/shift2eu` (`root:root`, 0755). systemd reads it through the unit's `EnvironmentFile=`, and the
  exporter's one header is `x-honeycomb-team: ${env:HONEYCOMB_API_KEY}`, a reference the Collector resolves
  from its own environment. Provisioning never writes the file. `make vm-telemetry-key`, a host target in
  `HOST_TARGETS` and `ENVRC_GUARD_TARGETS` (decision 5), reads `HONEYCOMB_API_KEY` from the host clone's
  environment (the Keychain through `.envrc` today; PRD #730 milestone 3 moves it to 1Password with the target
  unchanged), refuses an unset, empty or malformed value before any limactl call, and sends the one line on
  limactl's standard input; the VM side refuses a symlinked or missing folder, a target that is no regular
  file, and a VM without the `otelcol` group, then writes a temporary file beside the target through sudo,
  sets its owner, group and mode, and moves it into place. The key never reaches a command line or an output.
- **The unit** `otelcol.service` runs `/usr/local/bin/otelcol-contrib --config /etc/shift2eu/otelcol.yaml` as
  `User=otelcol`, with `ConditionPathExists=/etc/shift2eu/otelcol.env`, `Restart=on-failure` and
  `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `PrivateDevices=yes`, an
  empty capability set and the kernel protections, `SystemCallFilter=@system-service` and
  `SystemCallArchitectures=native`, `SystemCallErrorNumber=EPERM` (a call outside the filter fails with
  `EPERM` and the Collector stays up, where the kernel's default `SIGSYS` would kill it),
  `ProtectProc=invisible` and `ProcSubset=pid` (it sees only its own
  processes in `/proc`, and no system-wide file there: `memory_limiter` with a fixed `limit_mib` never reads
  the machine's total memory, per `internal/memorylimiter/memorylimiter.go` of the collector at v0.165.0),
  `UMask=0077`, and the address families `AF_INET`, `AF_INET6` and `AF_UNIX` only. `AF_NETLINK` is not
  allowed: the configured components (the OTLP receiver on a loopback TCP port, the `otlp_http` exporter over
  TCP, Go's own DNS resolver over UDP and TCP) list no network interfaces, and the components that do (the
  `hostmetrics` receiver, resource detection) are not configured; milestone 3's `hostmetrics` did not need it
  back, and milestone 3 lifts `ProcSubset=pid` and keeps `ProtectProc=invisible` (below).
  Memory is capped twice: `MemoryMax=384M` for the unit, `Environment=GOMEMLIMIT=230MiB` for Go's collector,
  and `memory_limiter`'s 256 MiB limit in between, so the Collector refuses data before the kernel kills it.
  It is enabled, so a VM that boots with the key file in place starts the Collector.
- **The switch** (decision 4c): one switch, the key file. `dev/telemetry-switch.sh`, installed root-owned at
  `/usr/local/lib/shift2eu/telemetry/telemetry-switch.sh` from an inline copy the tests hold byte-identical,
  runs as the VM user and only tests that the key file exists (it cannot read it). With the file it first
  runs the Collector's own `otelcol-contrib validate --config /etc/shift2eu/otelcol.yaml` as the VM user (no
  sudo; `SHIFT2EU_OTELCOL_BIN` and `SHIFT2EU_OTELCOL_CONFIG` move both paths for the tests). The VM user has
  no `HONEYCOMB_API_KEY`, and the Collector's env provider resolves an unset `${env:...}` to an empty value
  with a warning, not an error (`confmap/provider/envprovider` at v0.165.0; checked against the release
  binary), so the missing key alone does not fail it and its output can hold no key. A refusal fails the
  switch before any restart: `sudo systemctl stop otelcol.service` (its failure ignored, so a unit left from
  before does not crash-loop), the drop-in removed, and one line naming the configuration and the validate,
  below the Collector's own error. Provisioning runs the same validate once after it installs the
  configuration, as the `otelcol` account, and only warns. After a validate that passes it runs
  `sudo systemctl restart otelcol.service`, waits `SHIFT2EU_OTELCOL_WAIT` seconds (3 by default; the tests set
  0), asks `sudo systemctl is-active --quiet otelcol.service`, as `Type=simple` reports a restart done as soon
  as the process starts, and only then writes the daemon's drop-in `telemetry.conf`
  (`OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318`, `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`,
  `OTEL_METRICS_INCLUDE_ACCOUNT_UUID=false`, `OTEL_METRIC_EXPORT_INTERVAL=60000`; the deck switches Claude
  Code's and pi's telemetry on for each agent it starts, `CLAUDE_CODE_ENABLE_TELEMETRY=1` and the OTLP
  exporters, pi's through its pi extension, content switches off, as its `docs/telemetry.md` says under
  "Agents' own telemetry", so the drop-in only gives the endpoint); without it it stops
  `otelcol` and removes the drop-in, so the daemon and the agents start with no `OTEL_*` variable at all. Both
  then reload the user manager. A Collector that does not start, or starts and exits (a bad key file), fails
  the switch: it
  removes a drop-in left from before (and reloads), so no agent is pointed at a loopback address nothing
  answers, stops `otelcol` first (`sudo systemctl stop otelcol.service`, its failure ignored), so a Collector
  that refuses its configuration does not crash-loop under `Restart=on-failure`, and exits non-zero with one
  line naming `journalctl -u otelcol`. The provisioning's user step runs
  it, and so does `make deck-restart` before its reload and restart, guarded so that a VM without the
  installed copy restarts as before; a failed switch is reported there and the deck still restarts, with
  telemetry off.
  `ConditionPathExists` only keeps a stopped Collector from starting; the switch is what stops a running one.
- **The port forward** (decision 9, M1.3a): the first rule of `dev/lima.yaml`'s `portForwards` is
  `guestPort: 4318`, `proto: any`, `ignore: true`. Lima checks the rules in order until the first match and
  appends its default rule (`127.0.0.1`, every port, forwarded to the Mac's `127.0.0.1`) after them, so this
  rule withholds port 4318 alone: every other port is forwarded exactly as before. No process on the Mac can
  spend the maintainer's key through the VM's Collector; only the optional milestone 4 may lift the rule.
- **The deny rules** (M1.5), rule 3's second layer: `.claude/settings.json` and `.pi/deny-env-printing.json`
  refuse reading `/etc/shift2eu` (`Read(//etc/shift2eu/**)`, and pi's extension refuses the folder for every
  file tool, under it and above it for grep and find), the key file's shell reads (`cat`, `less`, `head`,
  `tail`, `grep`, `sudo` and in pi a longer list of printers and a `<` redirect), any `sudo` on a command that
  names `/etc/shift2eu` (Claude Code `Bash(*sudo */etc/shift2eu*)`, `Bash(*/etc/shift2eu*sudo*)` and
  `Bash(*sudo*otelcol.env*)`; pi two patterns, `sudo` before or after `/etc/+shift2eu` on the command, so a
  copy, an archive, a glob that keeps the folder's name or a `cd` first are refused too) and any `sudo` on a
  command that names `shift2e` (Claude Code `Bash(*sudo*shift2e*)`, pi `\bsudo\b[^\n]*shift2e`), which also
  catches a glob in the folder's last letters (`/etc/shift2e?`); a glob over the folder's name itself
  (`/e*/shift2*`, say) or the folder reached without naming it is not caught, and the list is not complete:
  with passwordless sudo (ADR 0031) it guards against accidents, not against an agent set on the key. Also
  refused are the `$HONEYCOMB*` and `${HONEYCOMB*` expansions, the Collector's `print-config`
  (which can resolve the key into its output) and `systemctl show ... otelcol`, refused as a precaution: it
  prints only `EnvironmentFiles=<path>`, not the values. Commands that only name the path, such as
  the tests, `grep -n otelcol.env dev/lima.yaml` and `journalctl -u otelcol`, stay allowed. CLAUDE.md rule 3
  names the file beside `daemon.env`. The pi extension's installed copy changes, so after the merge the maintainer
  carries the merged files into agents-host's copies and runs `make vm-pi-tester` in the project's host folder,
  `~/agents/shift2eu/host` (CLAUDE.md, Multi-agent workflow).

**What this boundary is.** The agents run as the VM user, who has passwordless sudo (ADR 0031): the key is
outside the agents' files and their processes' environment, which keeps an agent from it by rule and by
accident, not against an agent set on reading it, as ADR 0031 already says of the App token. The deny rules are
the second layer. An ingest key can only write data, never read it, so a leak costs junk data and quota, not
the record. The receiver has no authentication: any process in the VM can push data through it with the key;
that is no new writer (under a direct export every agent would hold the key), the `memory_limiter` and the
batch limits cap the rate, and milestone 5's usage trigger is what catches it.

## Alternatives considered

- **Direct export (option A).** The daemon, the agents and the per-run collector send to Honeycomb themselves.
  Nothing to install, but the key must be in the daemon's environment and so in every agent's, and nothing can
  drop `user.email` or the account ids. Rejected (decision 2).
- **The Collector as a user service of the VM user.** Simpler (no sudo in the switch), but the key file would
  then be the VM user's, readable by every agent as a plain file. Rejected: a system account keeps it out of
  the agents' files.
- **A Collector of our own build** (OpenTelemetry Collector Builder with only the components used). Smaller and
  fewer CVEs, but a build to maintain and verify. Rejected for now (decision 10); revisit if its size or CVEs
  become a burden.
- **The key in `daemon.env`.** Every agent and every login shell reads it, and `make vm-env` replaces the whole
  file. Rejected (decision 5).
- **The drop-in written always, or by hand** (decision 4a and 4b). Always would switch Claude Code's telemetry
  on with nowhere to send it while the key is absent; by hand is a second switch to forget. Rejected for 4c.
- **The configuration as YAML proper.** Read by the Collector alike, but the tests would need a YAML parser and
  the repository takes no third-party dependency for that; JSON is valid YAML and decodes with the standard
  library.

## Consequences

- One more pinned binary, one more system service and one more root-owned script in the VM; Renovate keeps the
  version and both digests moving in one PR, and `test/devenv` fails when a pin loses its digest or comment,
  the receiver listens beyond `127.0.0.1`, the trim loses a name at a level, a content switch or a header value
  appears, the port forward goes, or the deny rules stop covering the key file in either agent.
- A Collector stopped or misconfigured loses data silently; the runbook's check (`docs/dev-environment.md`,
  Observability) and milestone 5's trigger cover it. A configuration the Collector refuses is caught by its
  own validate before the switch restarts anything; a Collector that does not come up leaves telemetry off:
  the switch removes the drop-in and points at the validate's error or the journal, and `make deck-restart` reports it and restarts the
  deck all the same.
- Make's `VM_SHELL_ENV` also unsets `HONEYCOMB_API_KEY`, so no limactl call carries the host's key into the VM;
  `make vm-telemetry-key` reads it before its limactl call and sends it on standard input.
- Honeycomb files OTLP metrics without an `x-honeycomb-dataset` header in its default metrics dataset. The
  exporter carries the one header the tests allow, so a named metrics dataset needs a later change.
- A VM created before this change has no Collector; it is rebuilt from the new template. The config and the
  switch are rewritten from the template on every boot, so a VM changed with `limactl edit` picks up a new
  version at its next start.
- Turning it off is removing the key file and `make deck-restart`; deleting the data is deleting the
  environment in Honeycomb.
- Milestone 2 (the per-run resource collector) changes no decision above, only adds a sender behind the same
  switch: `dot-agent-deck-collector`, an asset of the deck's release on the deck's own pin `dotAgentDeckVersion`
  (no pin of its own, so one Renovate bump moves both), checked against that release's `checksums.txt` like the
  deck (integrity, not authenticity: both files come from the same release), with no signature check: the
  release has no signature file, and its build attestation needs a trusted `gh` and a token at provisioning,
  as for the deck. A root-owned user unit runs it every 60 s (decision 8) without `--send-worktree-paths`,
  `--all-users` or `--stdout`, against the loopback endpoint alone (an environment file with no key, and
  `UnsetEnvironment=` for the OTLP variables the file does not set, the export switches `OTEL_SDK_DISABLED`
  and `OTEL_METRICS_EXPORTER`, which would turn the export off while the key file, the one switch, reads on,
  and `OTEL_SERVICE_NAME`, which would replace the `service.name` the runbook queries). Root-owned is plumbing, not a security
  boundary: the VM user can override the unit from `~/.config/systemd/user`, writes the binary's
  `~/.local/bin` and has sudo; what keeps a path or a user id from leaving is the root-owned Collector's trim
  and its `/(Users|home)/` backstop. The switch enables and starts it after `otelcol` is up and stops and
  disables it whenever telemetry goes off or the switch fails. The trim adds `deck.worktree.path` and
  `deck.run.uid`.
- Milestone 3 (the VM's machine metrics) adds the `hostmetrics` receiver to the Collector and to the metrics
  pipeline alone, behind the same trim and switch: a scrape every 60 s with the `cpu`, `disk`, `filesystem`,
  `load`, `memory`, `network`, `paging` and `processes` scrapers (never `process`), the disk scraper limited to
  `vda` and the network scraper to `eth0`, strictly, and the filesystem scraper to the mount points `/` and
  `${env:SHIFT2EU_WORKSPACE_MOUNT}`, strictly (`include_mount_points`; v0.165.0's filesystem scraper has no
  `include` key, its filters are ANDed, and `include_virtual_filesystems: true` keeps the workspace's
  `virtiofs` mount, which the default drops as nodev). The workspace's path holds the maintainer's user name, so
  no file holds it: provisioning writes it on every boot into a root-owned drop-in of the unit,
  `otelcol.service.d/workspace-mount.conf`, from the VM's one `virtiofs` mount, and removes the drop-in when
  there is not exactly one with a plain path (no `.` or `..` segment either), or when that path lies under
  `/home`, `/root` or `/run/user`, which `ProtectHome=yes` hides from the unit; the reference then resolves to
  an empty string, which no mount matches, and `/` alone is scraped. Both branches run `systemctl
  daemon-reload` on a change and restart nothing: the drop-in reaches the Collector through the telemetry
  switch's restart, which runs after `otelcol-contrib validate` on every provision. A restart in the block
  would run the Collector on a configuration this boot has not validated yet, and under `set -e` a failing
  one would abort the rest of the step. Two data-point statements, before the `/(Users|home)/` backstop, set `mountpoint` to the label
  `workspace` where it is set and not `/` (`attributes["mountpoint"] != nil and ... != "/"`: OTTL reads an
  absent attribute as nil, and `nil != "/"` is true, so the unguarded form labelled every cpu, memory, agent
  and per-run point `workspace`), and then `device` to `workspace` on those points, since the `virtiofs`
  mount's device name is the workspace's path on the Mac. About 95 to 125 points a scrape (four CPUs), 140,000
  to 180,000 a day, inside the PRD's estimate.

  The Go build cache's size (M3.2) is a point of its own: the cache is part of the root file system's `used`
  state, and `deck.worktree.disk.usage` counts the worktrees alone. Every five minutes the VM user's
  `go-build-cache-size.timer` runs a oneshot service whose `ExecStart` is the root-owned
  `/usr/local/lib/shift2eu/go-build-cache-size.sh` (units root-owned in `/etc/systemd/user`, like the
  notifier's). The script measures `${GOCACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/go-build}` with `du -sb` (no
  agent sets `GOCACHE`, so it is Go's default under the user manager's `HOME`, the cache the builds fill) and
  posts one OTLP/HTTP JSON gauge, `go.build_cache.size`, unit `By`, with one data point holding the time and
  the size and no attribute, to `http://127.0.0.1:4318/v1/metrics` alone, with a curl isolated as the
  notifier's `post()` is (issue #743): `env -i PATH=/usr/bin:/bin LC_ALL=C curl --disable --noproxy '*'
  --proto =http --max-time 10`, so no proxy or CA variable and no `~/.curlrc` of the VM user's reaches it. The
  service sets `NoNewPrivileges=yes`, the one hardening a user manager applies without unprivileged user
  namespaces, which Ubuntu restricts (so no `ProtectSystem=`, `PrivateTmp=` or `RestrictAddressFamilies=`). The
  payload holds no path and no home directory, the script reads no key and sends no header but its content
  type, and a Collector that is off or a cache that does not exist yet sends nothing and exits 0. The Collector
  adds `host.name` and the trim as for every point: 288 data points a day, so the milestone's total stays
  140,000 to 180,000 a day.

  The unit's `/proc` is now the machine's system-wide files and no more: `ProcSubset=pid` is gone, since it
  hides the system-wide `/proc` files the scrapers read through gopsutil (`stat`, `meminfo`, `loadavg`,
  `vmstat`, `swaps`, `diskstats`, `net/dev`), and `ProtectProc=invisible` stays, so the process that holds the
  ingest key sees no other process's `/proc` entry (its command line, mount table or status). `invisible`
  also hides `/proc/1/mountinfo`, gopsutil's default mount table (PID 1's), so the unit sets
  `Environment=HOST_PROC_MOUNTINFO=/proc/self/mountinfo`, the variable gopsutil reads that path from: the
  unit's own mount table, which still holds `/` and the workspace mount (`ProtectSystem=strict` remounts them
  read-only, it does not drop them). The audit traced that gopsutil already falls back to `/proc/self` when
  `/proc/1` is unreadable, so the variable is belt and braces: it names the table the scraper reads instead of
  relying on that fallback. `default` or `ptraceable` would also have kept the scraper working, at the
  cost of every other process's world-readable `/proc` entries. This is unverified until the first VM boot with
  it: should the pinned Collector's gopsutil ignore the variable, the filesystem scraper fails, no filesystem
  point arrives (the runbook's disk query shows nothing) and nothing leaks; the fix is then a decision of its
  own. Every other line of the sandbox stays: the user, the key file's `EnvironmentFile=` and
  `ConditionPathExists=`, `NoNewPrivileges=`, the system-call filter, `UMask=`, the memory caps,
  `ProtectSystem=strict`, `ProtectHome=yes` and the three address families. `AF_NETLINK` stays out: the
  configured scrapers read files only (`network` reads `/proc/net/dev` and, for its connection counts,
  `/proc/net/tcp` and `tcp6` and also tries `/proc/<pid>/fd` to tie sockets to processes, which `invisible`
  and the unprivileged user deny for every other user's process; it exports only each count's protocol and
  state; `processes` reads `/proc/stat` and the `/proc/<pid>` directories it can see), and none lists
  interfaces through a netlink socket.

  The machine metrics (the `hostmetrics` receiver and `go-build-cache-size.timer`) have a switch of their own,
  so they can go off while the rest of the telemetry keeps flowing (the maintainer's decision of 2026-11-29,
  PR #768): `make vm-machine-metrics MACHINE_METRICS=off` (or `on`; no value shows the setting) runs the
  root-owned copy of `dev/machine-metrics.sh`, `/usr/local/lib/shift2eu/telemetry/machine-metrics.sh`, in the VM
  as the VM user. The setting is one root-owned file, `/etc/shift2eu/machine-metrics` (0644, `on` or `off`, no
  secret); no file is on, the default. `dev/otelcol.yaml` stays the one source of the configuration:
  provisioning installs it unchanged as the template `/usr/local/lib/shift2eu/telemetry/otelcol.yaml`, and the
  live `/etc/shift2eu/otelcol.yaml` is its render for the setting, where off removes `hostmetrics` from the
  metrics pipeline's receivers and changes nothing else (the receiver's settings stay, unused). The render is one
  `sed` on the one receivers line that names `hostmetrics`, in the same function in both scripts and the same
  expression in provisioning, and it fails, rather than installs a configuration with the machine metrics on, when
  the template no longer holds that line. Two hand-kept configurations, with and without `hostmetrics`, were the
  alternative: 400 lines each, and every change to the trim would have had to be made twice, with only a test to
  notice a drift. Every writer reads the setting and only the switch writes it: provisioning renders the live
  configuration and enables the timer only while it is not off, and the telemetry switch renders the live
  configuration before it validates and enables (`--now`) the timer while on and disables it while off, so a
  reboot, a re-provision and `make deck-restart` keep the maintainer's choice. Validate guards every restart: the
  switch validates its render as the VM user and writes nothing (setting, configuration, timer, restart) when
  `otelcol-contrib validate` refuses it, saying the previous state keeps running; the telemetry switch validates
  its render beside the live file before it moves it into place and restarts; and the machine-metrics switch
  restarts `otelcol` only while the key file is there, so with telemetry off its setting waits for the next
  telemetry switch run; `on` likewise enables the timer only while the key file is there, and `off` disables
  it whatever the key file (issue #777). After its restart the machine-metrics switch waits `SHIFT2EU_OTELCOL_WAIT` seconds and
  asks `systemctl is-active`, as the telemetry switch does, and fails naming the journal. It records the
  setting before the live configuration and touches the timer last, so a failure part-way leaves the setting
  saying what the maintainer asked for, every later writer converges on it, and the run says what did apply.
  Every writer stages a root-owned file under a unique name in its folder (`mktemp`) and moves it into place,
  never at a fixed `.new` name two overlapping runs (a `make vm-machine-metrics` during `make deck-restart` or a
  boot) would share; the install writes into the file `mktemp` created, by the name it returned, and the scripts
  keep that name in a variable their EXIT, INT and TERM trap removes through `sudo rm -f` while it is set, so
  neither a failed nor an interrupted run leaves a staged file. With the setting off, a template the render
  cannot change installs nothing anywhere: provisioning keeps the previous live configuration and warns (with
  none yet, it says there is no live configuration and runs no validate on the missing file), and the telemetry
  switch refuses and leaves telemetry off, so no writer sends the machine metrics against an off setting.

  Unique staged names alone still let two writers interleave: an overlapping `make deck-restart` and
  `make vm-machine-metrics MACHINE_METRICS=off` can each render, then install in the other order, and end with
  the setting off and a live configuration that sends the machine metrics. So the three writers take one
  advisory lock around read-setting, render, validate, install and restart: util-linux's `flock(1)` on
  `/etc/shift2eu/otelcol.lock`, held on file descriptor 9 until the run ends (the provisioning's subshell, the
  whole telemetry switch, the machine-metrics switch's `on` and `off`). Provisioning creates the file once,
  `root:root` and `0644`, and never re-creates it while it exists, since a new inode would be a second lock beside
  a run holding the first. Root-owned, because the lock file is what the serialisation is taken on: a file the VM
  user (and so every agent) could replace or remove would let any of them take the writers' lock away; 0644 and a
  read-only descriptor, because `flock(2)` takes an exclusive lock on any open descriptor, so the VM user's
  scripts need to read the file and nothing more, and nobody but root writes it. It lives in `/etc/shift2eu`,
  beside the files it guards, rather than in `/run` (gone at every reboot, so the lock would need re-creating
  before every writer) or the VM user's home (writable by every agent). The scripts wait at most
  `SHIFT2EU_OTELCOL_LOCK_WAIT` seconds (default 30, a whole number, else exit 2) and then exit 1 with one line,
  `another run holds <lock> (...); nothing was changed`, before they write or ask systemd for anything, not even the
  stop the telemetry switch's other failures run, which would stop the Collector the lock holder is restarting;
  provisioning, root and unattended, waits 120 seconds and then fails the step the same way. That line is for
  flock's exit 1 alone (its wait ran out); any other exit is flock's own failure (2, or 127 when it is missing),
  which no other run caused, so the line says `flock failed (exit <N>)` on the lock instead, and the run still
  changes nothing and exits 1. A VM provisioned
  before the lock existed has no lock file: the scripts warn in one line naming it and go on without the lock,
  rather than refuse every run until a re-provision, because such a VM ran without the lock until now and the
  next provisioning creates it. `SHIFT2EU_OTELCOL_LOCK` moves the path for the tests.
- Milestones 2 to 6 (the per-run collector, host metrics, the Mac, the queries and the trigger, CI timings)
  build on this Collector; milestone 3's `hostmetrics` receiver and milestone 4's lifted port forward each
  change a rule the tests now pin.

## Amendment (2026-12-01, issue #777): the switch's key-file guard is structural

The telemetry switch only tests that the key file exists, and `TestTelemetrySwitchNeverReadsTheKeyFile` holds
it to that (issues #755 and #771). Its check listed the uses a line may make of the file and followed the
variables the path was assigned to, line by line; issue #777 showed seven shapes it missed: `set -a` before a
later assignment, `command export`, `builtin declare -n`, a glob over the folder (`otelcol.e*`), an `eval`
through an indirection (`n=key_file`), and a path joined across two lines (`a=/etc/shift2eu/otelcol`, then
`"$a.env"`).

- **Decision: a structural rule, not a parser.** A line names the key file when one of its words holds the
  path, a part of it after `/etc/` cut short by a glob, an expansion, a quote or the word's end,
  `SHIFT2EU_OTELCOL_ENV`, an indirect expansion `${!`, or the name of a variable the path was assigned to,
  expanded or bare. Such a line is allowed in exactly the two shapes the switch has: the whole line one
  assignment of the path to a lowercase name (`key_file="${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}"`
  or the bare path), and simple commands that are exactly `[ -f <file> ]` or `test -f <file>`, after `if`,
  `elif`, `while`, `until` or `!`, with nothing but a redirection to the null device or a descriptor after
  them, on a line that defines no function. Anything else that names the file is refused, whatever it does:
  a copy of the variable under a new name, an export, a nameref, a glob, an `eval`'s indirection. The rule
  never asks what a command does with the name, so a new shell feature that hands a name on is refused
  without a row of its own; a parser would have to model every such feature to follow a name.
- **Only `-f`.** The check used to allow `-r`, `-s` and `-e` while its comment, message and this ADR named
  `-f` alone; the switch tests with `-f` only, so the check now allows `-f` alone.
- **What stays open:** a name built at run time from pieces none of which names the file (`n=key_; eval
  "cat \"\$${n}file\""`), and the folder reached through a path that never spells `/etc/` (`cd /; cd etc`).
  The check reads the switch's text, which is reviewed; it is a second layer beside the VM user's lack of
  read access to the key file, which is the boundary.
- **The machine-metrics switch's timer** (issue #777 point 3): `on` enables `go-build-cache-size.timer` only
  while the key file is there; without it no Collector runs, so the timer stays as it is and the telemetry
  switch enables it when telemetry is turned on. `off` disables it whatever the key file.
- **allexport, in any spelling** (round 2, the audit's L5). A `set` that turns allexport on names no path,
  yet it exports the one assignment the rule allows. In a script that assigns the path, a line whose `set`
  (bare, quoted or escaped, after `builtin` or `command`) carries a one-dash flag word holding `a` (`set -a`,
  `set -ea`) or `-o allexport` (also after a flag word ending in `o`) is refused, wherever it stands; the
  switch runs `set -eu` alone. A `set +a`, `set -- -a` and a script that never assigns the path are not
  refused.
- Amended (2026-12-10, issue #916): the Collector's configuration `dev/otelcol.yaml`, `dev/telemetry-switch.sh`,
  `dev/machine-metrics.sh`, `dev/lima.yaml`, the targets `deck-restart`, `vm-telemetry-key` and
  `vm-machine-metrics` with the Makefile's host guards, and their tests moved to agents-host, the repository the
  VM is now built from, and were removed from this repository. The decision stands; the Collector and its
  switch now live in agents-host.

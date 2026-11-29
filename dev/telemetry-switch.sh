#!/bin/sh
# The telemetry switch of the Lima VM (PRD #646 milestone 1, decision 4, ADR 0053). dev/lima.yaml installs a
# copy of this file, root-owned, as /usr/local/lib/shift2eu/telemetry/telemetry-switch.sh; the user step of the
# provisioning and make deck-restart run that copy, as the VM user (not under sudo: it writes the VM user's
# drop-in and talks to the VM user's systemd manager). One switch, the Collector's key file:
#
#   - the key file is there: ask the Collector's own binary to validate its configuration (as the VM user, not
#     under sudo: the configuration is world-readable and holds no value, and the key's ${env:...} reference
#     stays unset, which validate accepts), then start (or restart) the system service otelcol through sudo,
#     wait a moment and ask systemd whether it still runs, then write the deck daemon's drop-in
#     telemetry.conf, which points the daemon - and so every agent it starts and Claude Code's and pi's own
#     telemetry - at the local Collector, and ask the user manager to reload; last, enable and (re)start the
#     per-run resource collector's user service, dot-agent-deck-collector.service (PRD #646 milestone 2), which
#     sends each run's CPU, memory and worktree disk to the Collector now running. A configuration validate
#     refuses fails the switch before any restart, with validate's own error and one line naming the
#     configuration; a Collector that did not come up (a bad key file) fails it after the restart and names
#     the journal. Each of them stops otelcol, so Restart=on-failure does not start it again every RestartSec,
#     removes the drop-in, so no OTEL_* reaches the agents with nothing behind the loopback address, and stops
#     and disables the per-run collector, so nothing samples the runs for a Collector that is down;
#   - the key file is gone: stop otelcol, remove telemetry.conf, ask the user manager to reload, and stop and
#     disable the per-run collector, so the daemon and the agents start with no OTEL_* variable at all,
#     nothing samples the runs, and nothing leaves the VM.
#
# The per-run collector is a help, not the switch's subject: a failure to enable, start, stop or disable it
# (its unit not installed yet, a user manager not reachable) is reported on standard error and does not fail
# the switch. Its journal: journalctl --user -u dot-agent-deck-collector.
#
# The daemon reads its environment once, so the change reaches it at its next restart: make deck-restart
# restarts it right after this script. The switch only tests that the key file exists; it never reads it
# (the VM user cannot: it is root:otelcol, mode 0640), and the drop-in holds no key, no header and no
# content switch: the Collector adds the key to what it exports, from its own EnvironmentFile=.
#
# Five variables move its paths and its wait, for the tests (test/devenv/telemetryswitch_test.go):
#   SHIFT2EU_OTELCOL_ENV           the key file (default /etc/shift2eu/otelcol.env)
#   SHIFT2EU_OTELCOL_BIN           the Collector's binary (default /usr/local/bin/otelcol-contrib)
#   SHIFT2EU_OTELCOL_CONFIG        the Collector's configuration (default /etc/shift2eu/otelcol.yaml)
#   SHIFT2EU_TELEMETRY_DROPIN_DIR  the daemon's drop-in folder (default ~/.config/systemd/user/dot-agent-deck.service.d)
#   SHIFT2EU_OTELCOL_WAIT          seconds to wait after the restart before asking systemd (default 3, 0 = no wait):
#                                  a Collector that refuses its configuration exits within that time, and
#                                  Type=simple reports a restart as done as soon as the process is started
set -eu

key_file="${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}"
otelcol_bin="${SHIFT2EU_OTELCOL_BIN:-/usr/local/bin/otelcol-contrib}"
otelcol_config="${SHIFT2EU_OTELCOL_CONFIG:-/etc/shift2eu/otelcol.yaml}"
dropin_dir="${SHIFT2EU_TELEMETRY_DROPIN_DIR:-${HOME:?HOME is not set}/.config/systemd/user/dot-agent-deck.service.d}"
dropin="${dropin_dir}/telemetry.conf"
wait_seconds="${SHIFT2EU_OTELCOL_WAIT:-3}"
case "${wait_seconds}" in
  '' | *[!0-9]*)
    echo "telemetry-switch: SHIFT2EU_OTELCOL_WAIT=${wait_seconds} is no whole number of seconds" >&2
    exit 2
    ;;
esac

# reload asks the VM user's systemd manager to read the daemon's drop-ins again. A manager not reachable yet
# (the first boot's provisioning) reads them when it starts, and make deck-restart reloads again before its
# restart, so a failure here is reported and is no reason to stop.
reload() {
  if ! systemctl --user daemon-reload; then
    echo "telemetry-switch: the user manager did not reload; make deck-restart reloads it before the deck's restart" >&2
  fi
}

# collector_on enables the per-run resource collector's user service, so the user manager starts it again at
# boot, and restarts it, so a unit or a binary changed since its last start takes effect. Run only once
# otelcol is up, so its first samples have somewhere to go.
collector_on() {
  if ! systemctl --user enable dot-agent-deck-collector.service ||
    ! systemctl --user restart dot-agent-deck-collector.service; then
    echo "telemetry-switch: the per-run resource collector did not start (journalctl --user -u dot-agent-deck-collector shows why); otelcol and the deck's telemetry are on all the same" >&2
  fi
}

# collector_off stops and disables the per-run resource collector's user service, so it samples nothing and
# does not come back at the next boot while no Collector forwards what it sends.
collector_off() {
  if ! systemctl --user disable --now dot-agent-deck-collector.service; then
    echo "telemetry-switch: the per-run resource collector did not stop (systemctl --user status dot-agent-deck-collector shows why)" >&2
  fi
}

# fail_off removes the drop-in a Collector that is not running would leave behind, so the deck's next restart
# starts the agents with no OTEL_* variable, stops the per-run collector, which would send into a Collector
# that is down, and stops the switch with one line: $1 says what failed and where to look.
fail_off() {
  if [ -e "${dropin}" ]; then
    rm -f "${dropin}"
    reload
  fi
  collector_off
  echo "telemetry-switch: $1; the deck's drop-in is removed, so telemetry stays off" >&2
  exit 1
}

if [ -f "${key_file}" ]; then
  # A Collector that failed is stopped before the switch fails (a failed stop changes nothing), so a
  # configuration it refuses does not crash-loop under Restart=on-failure: one a unit of an earlier run
  # still runs, or one it left failed.
  #
  # validate reads the configuration and builds every component's settings without starting any, so it
  # sends nothing. The VM user has no HONEYCOMB_API_KEY: the env provider resolves an unset variable to an
  # empty value with a warning, not an error (opentelemetry-collector's confmap/provider/envprovider), so
  # the missing key alone does not fail it, and its errors can hold no key value. Its own error goes to
  # standard error as it is.
  if ! "${otelcol_bin}" validate --config "${otelcol_config}" >&2; then
    sudo systemctl stop otelcol.service || true
    fail_off "${otelcol_bin} did not validate ${otelcol_config} (its error is above); otelcol is not restarted"
  fi
  if ! sudo systemctl restart otelcol.service; then
    sudo systemctl stop otelcol.service || true
    fail_off "otelcol did not start (sudo journalctl -u otelcol -n 50 shows why)"
  fi
  if [ "${wait_seconds}" -gt 0 ]; then
    sleep "${wait_seconds}"
  fi
  if ! sudo systemctl is-active --quiet otelcol.service; then
    sudo systemctl stop otelcol.service || true
    fail_off "otelcol started and did not stay up (sudo journalctl -u otelcol -n 50 shows why)"
  fi

  mkdir -p "${dropin_dir}"
  tmp="$(mktemp "${dropin_dir}/.telemetry.conf.XXXXXX")"
  trap 'rm -f "${tmp}"' EXIT
  # The endpoint is the Collector's loopback listener and no secret; the account switch keeps Claude Code's
  # account id out of its metrics (the Collector drops it too), and the protocol and interval are the ones
  # the deck and Claude Code read. The deck switches Claude Code's and pi's telemetry on for each agent it
  # starts (CLAUDE_CODE_ENABLE_TELEMETRY=1 and the OTLP exporters, pi's through its pi extension, content
  # switches off: its docs/telemetry.md, "Agents' own telemetry"), so the drop-in only gives the endpoint.
  printf '%s\n' \
    '[Service]' \
    'Environment=OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318' \
    'Environment=OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf' \
    'Environment=OTEL_METRICS_INCLUDE_ACCOUNT_UUID=false' \
    'Environment=OTEL_METRIC_EXPORT_INTERVAL=60000' >"${tmp}"
  if cmp -s "${tmp}" "${dropin}"; then
    rm -f "${tmp}"
  else
    chmod 0644 "${tmp}"
    mv -f "${tmp}" "${dropin}"
  fi
  trap - EXIT
  reload
  collector_on
  echo "telemetry-switch: on - otelcol runs, ${dropin} points the deck at http://127.0.0.1:4318 and the per-run resource collector sends there"
else
  if ! sudo systemctl stop otelcol.service; then
    echo "telemetry-switch: otelcol did not stop; the deck's drop-in is removed all the same" >&2
  fi

  rm -f "${dropin}"
  reload
  collector_off
  echo "telemetry-switch: off - no key file, otelcol and the per-run resource collector stopped and ${dropin} removed"
fi

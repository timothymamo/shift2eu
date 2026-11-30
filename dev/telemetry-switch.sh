#!/bin/sh
# The telemetry switch of the Lima VM (PRD #646 milestone 1, decision 4, ADR 0053). dev/lima.yaml installs a
# copy of this file, root-owned, as /usr/local/lib/shift2eu/telemetry/telemetry-switch.sh; the user step of the
# provisioning and make deck-restart run that copy, as the VM user (not under sudo: it writes the VM user's
# drop-in and talks to the VM user's systemd manager). One switch, the Collector's key file:
#
#   - the key file is there: render the Collector's configuration from the template, the installed copy of
#     dev/otelcol.yaml, per the machine metrics' setting /etc/shift2eu/machine-metrics (PRD #646 milestone 3:
#     off removes hostmetrics from the metrics pipeline, on or no setting keeps the template as it is; the
#     setting is dev/machine-metrics.sh's, which make vm-machine-metrics runs, and this switch only reads it)
#     and install it beside the live one through sudo; ask the Collector's own binary to validate it (as the VM user, not
#     under sudo: the configuration is world-readable and holds no value, and the key's ${env:...} reference
#     stays unset, which validate accepts), then start (or restart) the system service otelcol through sudo,
#     wait a moment and ask systemd whether it still runs, then write the deck daemon's drop-in
#     telemetry.conf, which points the daemon - and so every agent it starts and Claude Code's and pi's own
#     telemetry - at the local Collector, and ask the user manager to reload; last, enable and (re)start the
#     per-run resource collector's user service, dot-agent-deck-collector.service (PRD #646 milestone 2), which
#     sends each run's CPU, memory and worktree disk to the Collector now running, and enable and start
#     go-build-cache-size.timer while the setting is on, or stop and disable it while it is off (a failure of
#     either is reported, like the per-run collector's, and does not fail the switch). A configuration validate
#     refuses fails the switch before any restart, with validate's own error and one line naming the
#     configuration; a Collector that did not come up (a bad key file) fails it after the restart and names
#     the journal. Each of them stops otelcol, so Restart=on-failure does not start it again every RestartSec,
#     removes the drop-in, so no OTEL_* reaches the agents with nothing behind the loopback address, and stops
#     and disables the per-run collector and go-build-cache-size.timer, so nothing samples the runs or the
#     build cache for a Collector that is down;
#   - the key file is gone: stop otelcol, remove telemetry.conf, ask the user manager to reload, and stop and
#     disable the per-run collector and go-build-cache-size.timer, so the daemon and the agents start with no
#     OTEL_* variable at all, nothing samples the runs or the build cache, and nothing leaves the VM. It never
#     enables go-build-cache-size.timer here; the key file's return and the next run enable it again.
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
# The whole run holds the Collector's lock /etc/shift2eu/otelcol.lock (root:root, 0644, created by provisioning)
# with util-linux's flock(1) on a read-only descriptor, as dev/machine-metrics.sh and the provisioning's live-config
# block do (PRD #646 M3), so an overlapping make vm-machine-metrics never interleaves its render, install and
# restart with this run's. A run that cannot take it within SHIFT2EU_OTELCOL_LOCK_WAIT seconds changes nothing -
# no configuration, no systemctl call, not even a stop - and exits 1; a VM provisioned before the lock file existed
# has none, and the run says so in one line and goes on without it. A file it staged beside the live configuration
# is removed by its EXIT, INT and TERM trap too, so an interrupted run leaves none behind.
#
# Nine variables move its paths and its waits, for the tests (test/devenv/telemetryswitch_test.go):
#   SHIFT2EU_OTELCOL_ENV           the key file (default /etc/shift2eu/otelcol.env)
#   SHIFT2EU_OTELCOL_BIN           the Collector's binary (default /usr/local/bin/otelcol-contrib)
#   SHIFT2EU_OTELCOL_CONFIG        the Collector's configuration (default /etc/shift2eu/otelcol.yaml)
#   SHIFT2EU_OTELCOL_TEMPLATE      the template it is rendered from (default /usr/local/lib/shift2eu/telemetry/otelcol.yaml)
#   SHIFT2EU_MACHINE_METRICS_SETTING  the machine metrics' setting (default /etc/shift2eu/machine-metrics)
#   SHIFT2EU_TELEMETRY_DROPIN_DIR  the daemon's drop-in folder (default ~/.config/systemd/user/dot-agent-deck.service.d)
#   SHIFT2EU_OTELCOL_WAIT          seconds to wait after the restart before asking systemd (default 3, 0 = no wait):
#                                  a Collector that refuses its configuration exits within that time, and
#                                  Type=simple reports a restart as done as soon as the process is started
#   SHIFT2EU_OTELCOL_LOCK          the lock the writers of the live configuration share (default /etc/shift2eu/otelcol.lock)
#   SHIFT2EU_OTELCOL_LOCK_WAIT     seconds to wait for that lock (default 30, 0 = do not wait)
set -eu

key_file="${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}"
otelcol_bin="${SHIFT2EU_OTELCOL_BIN:-/usr/local/bin/otelcol-contrib}"
otelcol_config="${SHIFT2EU_OTELCOL_CONFIG:-/etc/shift2eu/otelcol.yaml}"
otelcol_template="${SHIFT2EU_OTELCOL_TEMPLATE:-/usr/local/lib/shift2eu/telemetry/otelcol.yaml}"
setting_file="${SHIFT2EU_MACHINE_METRICS_SETTING:-/etc/shift2eu/machine-metrics}"
dropin_dir="${SHIFT2EU_TELEMETRY_DROPIN_DIR:-${HOME:?HOME is not set}/.config/systemd/user/dot-agent-deck.service.d}"
dropin="${dropin_dir}/telemetry.conf"
wait_seconds="${SHIFT2EU_OTELCOL_WAIT:-3}"
case "${wait_seconds}" in
  '' | *[!0-9]*)
    echo "telemetry-switch: SHIFT2EU_OTELCOL_WAIT=${wait_seconds} is no whole number of seconds" >&2
    exit 2
    ;;
esac
otelcol_lock="${SHIFT2EU_OTELCOL_LOCK:-/etc/shift2eu/otelcol.lock}"
lock_wait="${SHIFT2EU_OTELCOL_LOCK_WAIT:-30}"
case "${lock_wait}" in
  '' | *[!0-9]*)
    echo "telemetry-switch: SHIFT2EU_OTELCOL_LOCK_WAIT=${lock_wait} is no whole number of seconds" >&2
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

# machine_metrics_setting prints the setting: on (also for a missing file, the default), off, or unknown.
# Keep it identical in dev/machine-metrics.sh and dev/telemetry-switch.sh.
machine_metrics_setting() {
  if [ ! -e "$1" ]; then
    echo on
    return
  fi
  case "$(cat -- "$1" 2>/dev/null || true)" in
    on) echo on ;;
    off) echo off ;;
    *) echo unknown ;;
  esac
}

# render_otelcol_config <name> <template> <on|off> <out> writes the Collector's configuration for the setting to
# <out>: the template as it is for on, and for off the template with hostmetrics removed from the one receivers list
# that names it, the metrics pipeline's; the receiver's own settings stay, unused. It fails when off finds no
# such line, so a template that changed shape is never installed as if the machine metrics were off; its one line
# starts with <name>, the caller's, as take_otelcol_lock's does. Keep it identical in dev/machine-metrics.sh and
# dev/telemetry-switch.sh, and its sed in dev/lima.yaml's provisioning.
render_otelcol_config() {
  if [ "$3" = off ]; then
    sed 's/^\([[:space:]]*"receivers": \["otlp"\), "hostmetrics"\],$/\1],/' "$2" >"$4"
    if cmp -s "$2" "$4"; then
      echo "$1: $2 holds no metrics pipeline line \"receivers\": [\"otlp\", \"hostmetrics\"], to remove the machine metrics from" >&2
      return 1
    fi
  else
    cat -- "$2" >"$4"
  fi
}

# take_otelcol_lock <name> <lock> <seconds> takes the lock the writers of the Collector's live configuration and the
# machine metrics' setting share (dev/machine-metrics.sh, dev/telemetry-switch.sh and dev/lima.yaml's provisioning)
# on file descriptor 9, which the run keeps open until it exits: flock(1) on a read-only descriptor, since the lock
# file is root's and the VM user only reads it. It waits at most <seconds>, and fails with one line when another run
# still holds the lock then (flock's exit 1). Any other exit is flock's own failure (2, or 127 when it is not there),
# which no other run caused: one line names it and the status instead. A missing lock file (a VM provisioned before it
# existed) is one warning line and no lock. Keep it identical in dev/machine-metrics.sh and dev/telemetry-switch.sh.
take_otelcol_lock() {
  if [ ! -e "$2" ]; then
    echo "$1: the lock file $2 is not there (a VM provisioned before it existed; the next provisioning creates it), so this run goes on without the lock" >&2
    return 0
  fi
  if [ ! -r "$2" ]; then
    echo "$1: the lock file $2 is not readable; nothing was changed" >&2
    return 1
  fi
  exec 9<"$2"
  if flock -w "$3" 9; then
    return 0
  else
    otelcol_flock_status=$?
  fi
  if [ "${otelcol_flock_status}" -eq 1 ]; then
    echo "$1: another run holds $2 (make deck-restart, make vm-machine-metrics or a provisioning); nothing was changed, run it again once that one is done" >&2
  else
    echo "$1: flock failed (exit ${otelcol_flock_status}) on $2, so this run took no lock; nothing was changed" >&2
  fi
  return 1
}

# remove_staged removes the file a run staged beside the setting or the live configuration (sudo mktemp) and has not
# moved into place yet, and forgets its name: the failure paths call it, and so does the run's EXIT, INT and TERM
# trap, so neither a failed nor an interrupted run leaves a root-owned file nobody moves.
# Keep it identical in dev/machine-metrics.sh and dev/telemetry-switch.sh.
remove_staged() {
  if [ -n "${staged}" ]; then
    sudo rm -f "${staged}" || true
    staged=""
  fi
}

# cache_timer_follow enables and starts go-build-cache-size.timer while the machine metrics are on, and stops and
# disables it while they are off. Like the per-run collector, the timer is a help: a failure is reported and
# does not fail the switch.
cache_timer_follow() {
  if [ "${machine_metrics}" = off ]; then
    verb=disable
  else
    verb=enable
  fi
  if ! systemctl --user "${verb}" --now go-build-cache-size.timer; then
    echo "telemetry-switch: go-build-cache-size.timer did not ${verb} (systemctl --user status go-build-cache-size.timer shows why); otelcol and the deck's telemetry are on all the same" >&2
  fi
}

# cache_timer_off stops and disables go-build-cache-size.timer while no Collector runs, so it measures nothing and
# posts nothing into the loopback, and does not come back at the next boot: disabled, not only stopped, as the
# per-run collector is, since an enabled timer starts again with timers.target. The switch's on path
# (cache_timer_follow) and provisioning enable it again with the machine metrics on. A help: a failure is one line.
cache_timer_off() {
  if ! systemctl --user disable --now go-build-cache-size.timer; then
    echo "telemetry-switch: go-build-cache-size.timer did not stop (systemctl --user status go-build-cache-size.timer shows why)" >&2
  fi
}

# fail_off removes the drop-in a Collector that is not running would leave behind, so the deck's next restart
# starts the agents with no OTEL_* variable, stops the per-run collector and the cache's timer, which would send
# into a Collector that is down, and stops the switch with one line: $1 says what failed and where to look.
fail_off() {
  if [ -e "${dropin}" ]; then
    rm -f "${dropin}"
    reload
  fi
  collector_off
  cache_timer_off
  echo "telemetry-switch: $1; the deck's drop-in is removed, so telemetry stays off" >&2
  exit 1
}

if ! take_otelcol_lock telemetry-switch "${otelcol_lock}" "${lock_wait}"; then
  exit 1
fi

# One trap for every file the run creates: the file staged beside the live configuration (root's, so through sudo),
# the render's folder and the drop-in's temporary file. INT and TERM exit through it, so an interrupted run leaves
# none of them behind.
staged=""
render_dir=""
tmp=""
trap 'remove_staged; if [ -n "${render_dir}" ]; then rm -rf "${render_dir}"; fi; if [ -n "${tmp}" ]; then rm -f "${tmp}"; fi' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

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
  #
  # The configuration validated is the one rendered from the template per the machine metrics' setting (PRD
  # #646 M3): installed beside the live one under a unique name (sudo mktemp) when it differs from it, validated
  # there, and moved into place only once validate accepts it, so an overlapping make vm-machine-metrics never
  # has its staged file moved by this run, nor this run's by it. The staged file is removed on every failure.
  machine_metrics="$(machine_metrics_setting "${setting_file}")"
  if [ "${machine_metrics}" = unknown ]; then
    echo "telemetry-switch: unknown setting in ${setting_file}; the machine metrics stay on, the default (make vm-machine-metrics MACHINE_METRICS=on or off writes a good one)" >&2
    machine_metrics=on
  fi
  render_dir="$(mktemp -d "${TMPDIR:-/tmp}/telemetry-switch.XXXXXX")"
  if ! render_otelcol_config telemetry-switch "${otelcol_template}" "${machine_metrics}" "${render_dir}/otelcol.yaml"; then
    sudo systemctl stop otelcol.service || true
    fail_off "the Collector's configuration could not be rendered from ${otelcol_template} (above); otelcol is not restarted"
  fi
  candidate="${otelcol_config}"
  if ! cmp -s "${render_dir}/otelcol.yaml" "${otelcol_config}"; then
    if ! staged="$(sudo mktemp "${otelcol_config}.XXXXXX")"; then
      staged=""
      sudo systemctl stop otelcol.service || true
      fail_off "no file could be staged beside ${otelcol_config} (above); otelcol is not restarted"
    fi
    candidate="${staged}"
    if ! sudo install -o root -g root -m 0644 "${render_dir}/otelcol.yaml" "${staged}"; then
      remove_staged
      sudo systemctl stop otelcol.service || true
      fail_off "the rendered configuration could not be installed as ${candidate} (above); otelcol is not restarted"
    fi
  fi
  rm -rf "${render_dir}"
  render_dir=""
  if ! "${otelcol_bin}" validate --config "${candidate}" >&2; then
    remove_staged
    sudo systemctl stop otelcol.service || true
    fail_off "${otelcol_bin} did not validate ${candidate} (its error is above); otelcol is not restarted"
  fi
  if [ -n "${staged}" ]; then
    if ! sudo mv -f "${staged}" "${otelcol_config}"; then
      remove_staged
      sudo systemctl stop otelcol.service || true
      fail_off "the validated configuration could not be moved to ${otelcol_config} (above); otelcol is not restarted"
    fi
    staged=""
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
  tmp=""
  reload
  collector_on
  cache_timer_follow
  echo "telemetry-switch: on - otelcol runs, ${dropin} points the deck at http://127.0.0.1:4318 and the per-run resource collector sends there"
else
  if ! sudo systemctl stop otelcol.service; then
    echo "telemetry-switch: otelcol did not stop; the deck's drop-in is removed all the same" >&2
  fi

  rm -f "${dropin}"
  reload
  collector_off
  cache_timer_off
  echo "telemetry-switch: off - no key file, otelcol, the per-run resource collector and go-build-cache-size.timer stopped and ${dropin} removed"
fi

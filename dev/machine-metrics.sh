#!/bin/sh
# The machine metrics' switch of the Lima VM (PRD #646 milestone 3, ADR 0053). dev/lima.yaml installs a copy of
# this file, root-owned, as /usr/local/lib/shift2eu/telemetry/machine-metrics.sh, beside the telemetry switch;
# make vm-machine-metrics runs that copy in the VM, as the VM user (not under sudo: it talks to the VM user's
# systemd manager, and uses sudo only for the root-owned files and the system service). The machine metrics are
# the Collector's hostmetrics receiver and the VM user's go-build-cache-size.timer; everything else the
# telemetry sends (the deck's spans, Claude Code's and pi's events and metrics, the per-run resource collector)
# is not this switch's and keeps flowing whatever it says.
#
#   status  prints `machine-metrics: on` or `machine-metrics: off` and changes nothing. The setting is the file
#           /etc/shift2eu/machine-metrics (root:root, 0644, `on` or `off`); no file is the default, on. Any
#           other content (only a hand edit leaves one) is refused with exit 1.
#   on|off  renders the Collector's configuration from the template, the installed copy of dev/otelcol.yaml
#           (off: hostmetrics removed from the metrics pipeline's receivers, nothing else changed; on: the
#           template as it is), asks the Collector's own binary to validate it as the VM user, and only then
#           records the setting and installs the configuration as the live one, in that order (both
#           root-owned, each through a file of a unique name in its folder and a move), restarts otelcol while
#           the key file is there and checks it still runs after SHIFT2EU_OTELCOL_WAIT seconds, and last
#           disables (off) or enables (on) go-build-cache-size.timer with --now. Without the key file telemetry
#           is off: otelcol stays stopped, on leaves the timer as it is (issue #777), and the setting applies
#           when the telemetry switch starts it, timer included. A
#           configuration validate refuses changes nothing - no setting, no configuration, no timer, no
#           restart - and says so; a later step that fails says what did apply and exits 1.
#
# on and off hold the Collector's lock /etc/shift2eu/otelcol.lock (root:root, 0644, created by provisioning) from
# before the render to the end, with util-linux's flock(1) on a read-only descriptor: the telemetry switch and the
# provisioning's live-config block take the same lock, so overlapping runs never interleave their render, install
# and restart (the last writer would win, and the setting could say off while the live configuration sends the
# machine metrics). A run that cannot take it within SHIFT2EU_OTELCOL_LOCK_WAIT seconds says another run holds it,
# changes nothing and exits 1; a VM provisioned before the lock file existed has none, and the run says so in one
# line and goes on without it. A staged file (see install_staged) is removed by the run's EXIT, INT and TERM trap
# too, so an interrupted run leaves none behind.
#
# The setting persists: provisioning (dev/lima.yaml) and the telemetry switch read it and never write it, so a
# reboot, a re-provision and make deck-restart keep it. The script only tests that the key file exists; it never
# reads it.
#
# Eight variables move its paths and its waits, for the tests (test/devenv/machinemetrics_test.go):
#   SHIFT2EU_MACHINE_METRICS_SETTING  the setting (default /etc/shift2eu/machine-metrics)
#   SHIFT2EU_OTELCOL_TEMPLATE         the full configuration (default /usr/local/lib/shift2eu/telemetry/otelcol.yaml)
#   SHIFT2EU_OTELCOL_CONFIG           the live configuration (default /etc/shift2eu/otelcol.yaml)
#   SHIFT2EU_OTELCOL_BIN              the Collector's binary (default /usr/local/bin/otelcol-contrib)
#   SHIFT2EU_OTELCOL_ENV              the key file (default /etc/shift2eu/otelcol.env)
#   SHIFT2EU_OTELCOL_WAIT             seconds to wait after the restart before asking systemd (default 3, 0 = no wait)
#   SHIFT2EU_OTELCOL_LOCK             the lock the writers of the live configuration share (default /etc/shift2eu/otelcol.lock)
#   SHIFT2EU_OTELCOL_LOCK_WAIT        seconds to wait for that lock (default 30, 0 = do not wait)
set -eu

setting_file="${SHIFT2EU_MACHINE_METRICS_SETTING:-/etc/shift2eu/machine-metrics}"
otelcol_template="${SHIFT2EU_OTELCOL_TEMPLATE:-/usr/local/lib/shift2eu/telemetry/otelcol.yaml}"
otelcol_config="${SHIFT2EU_OTELCOL_CONFIG:-/etc/shift2eu/otelcol.yaml}"
otelcol_bin="${SHIFT2EU_OTELCOL_BIN:-/usr/local/bin/otelcol-contrib}"
key_file="${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}"
otelcol_lock="${SHIFT2EU_OTELCOL_LOCK:-/etc/shift2eu/otelcol.lock}"

usage() {
  echo "machine-metrics: usage: machine-metrics.sh on|off|status" >&2
  exit 2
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

if [ "$#" -ne 1 ]; then
  usage
fi

case "$1" in
  status)
    setting="$(machine_metrics_setting "${setting_file}")"
    if [ "${setting}" = unknown ]; then
      echo "machine-metrics: unknown setting in ${setting_file}; run make vm-machine-metrics MACHINE_METRICS=on or off" >&2
      exit 1
    fi
    echo "machine-metrics: ${setting}"
    exit 0
    ;;
  on | off) want="$1" ;;
  *) usage ;;
esac

wait_seconds="${SHIFT2EU_OTELCOL_WAIT:-3}"
case "${wait_seconds}" in
  '' | *[!0-9]*)
    echo "machine-metrics: SHIFT2EU_OTELCOL_WAIT=${wait_seconds} is no whole number of seconds" >&2
    exit 2
    ;;
esac
lock_wait="${SHIFT2EU_OTELCOL_LOCK_WAIT:-30}"
case "${lock_wait}" in
  '' | *[!0-9]*)
    echo "machine-metrics: SHIFT2EU_OTELCOL_LOCK_WAIT=${lock_wait} is no whole number of seconds" >&2
    exit 2
    ;;
esac

# The lock is held from here to the end, so the render, the validate, both installs, the restart and the timer are
# one step against an overlapping telemetry switch or provisioning.
if ! take_otelcol_lock machine-metrics "${otelcol_lock}" "${lock_wait}"; then
  exit 1
fi

staged=""
tmp="$(mktemp -d "${TMPDIR:-/tmp}/machine-metrics.XXXXXX")"
trap 'remove_staged; rm -rf "${tmp}"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Nothing is written before the Collector accepts the configuration: a refusal leaves the setting, the live
# configuration, the timer and otelcol as they were. validate runs as the VM user (the key's ${env:...}
# reference stays unset, which validate accepts, as the telemetry switch's header says); what it prints is shown
# only when it refuses.
if ! render_otelcol_config machine-metrics "${otelcol_template}" "${want}" "${tmp}/otelcol.yaml"; then
  echo "machine-metrics: nothing was changed; the previous state keeps running" >&2
  exit 1
fi
if ! out="$("${otelcol_bin}" validate --config "${tmp}/otelcol.yaml" 2>&1)"; then
  printf '%s\n' "${out}" >&2
  echo "machine-metrics: ${otelcol_bin} did not validate the configuration with the machine metrics ${want} (its error is above); nothing was changed, the previous state keeps running" >&2
  exit 1
fi

# install_staged <source> <destination> installs <source> root-owned as <destination>: into a file of a unique
# name in the destination's folder, then moved into place, so two overlapping runs (this one during make
# deck-restart or a re-provision) never move each other's file. The staged file is removed when a step fails, and
# by the trap when the run is interrupted before the move.
install_staged() {
  if ! staged="$(sudo mktemp "$2.XXXXXX")"; then
    staged=""
    return 1
  fi
  if ! sudo install -o root -g root -m 0644 "$1" "${staged}" || ! sudo mv -f "${staged}" "$2"; then
    remove_staged
    return 1
  fi
  staged=""
}

# The setting is recorded first, the live configuration second: a failure between the two leaves the setting
# saying what the maintainer asked for, and the next run, telemetry switch or provisioning converges on it.
printf '%s\n' "${want}" >"${tmp}/setting"
if ! install_staged "${tmp}/setting" "${setting_file}"; then
  echo "machine-metrics: could not record the setting in ${setting_file} (sudo's error is above); nothing was changed, the previous state keeps running" >&2
  exit 1
fi
if ! install_staged "${tmp}/otelcol.yaml" "${otelcol_config}"; then
  echo "machine-metrics: the setting ${want} is recorded in ${setting_file}, but the live configuration ${otelcol_config} is unchanged (sudo's error is above); run make vm-machine-metrics MACHINE_METRICS=${want} again (or make deck-restart)" >&2
  exit 1
fi

if [ "${want}" = off ]; then
  timer_verb=disable
  timer_done="go-build-cache-size.timer stopped and disabled"
  pipeline="hostmetrics removed from the Collector's metrics pipeline"
else
  timer_verb=enable
  timer_done="go-build-cache-size.timer enabled"
  pipeline="hostmetrics back in the Collector's metrics pipeline"
fi

# otelcol restarts only while the key file is there; a Collector that refuses its configuration starts and
# exits while systemd reports the restart as done, so the run waits and asks whether it still runs. A failure
# leaves the setting and the configuration installed: the maintainer fixes the Collector and runs again.
if [ -f "${key_file}" ]; then
  if ! sudo systemctl restart otelcol.service; then
    echo "machine-metrics: otelcol did not restart (sudo journalctl -u otelcol -n 50 shows why); the setting ${want} and the configuration are installed; not applied: the timer; run make vm-machine-metrics MACHINE_METRICS=${want} again once it is fixed" >&2
    exit 1
  fi
  if [ "${wait_seconds}" -gt 0 ]; then
    sleep "${wait_seconds}"
  fi
  if ! sudo systemctl is-active --quiet otelcol.service; then
    echo "machine-metrics: otelcol started and did not stay up (sudo journalctl -u otelcol -n 50 shows why); the setting ${want} and the configuration are installed; not applied: the timer; run make vm-machine-metrics MACHINE_METRICS=${want} again once it is fixed" >&2
    exit 1
  fi
  collector="otelcol restarted"
else
  collector="no key file, so otelcol stays stopped and the setting applies when telemetry is turned on"
fi

# The timer is the last step: when it fails, the setting, the configuration and otelcol are already applied. on
# enables it only while the key file is there (issue #777): without it telemetry is off and no Collector runs, so
# the timer would post to nothing; the telemetry switch enables it when the key file returns and the setting is on.
# off disables it whatever the key file.
if [ "${want}" = on ] && [ ! -f "${key_file}" ]; then
  timer_done="go-build-cache-size.timer left as it is until telemetry is on"
elif ! systemctl --user "${timer_verb}" --now go-build-cache-size.timer; then
  echo "machine-metrics: go-build-cache-size.timer did not ${timer_verb} (systemctl --user status go-build-cache-size.timer shows why)" >&2
  echo "machine-metrics: applied: the setting ${want} and the Collector's configuration (${pipeline}), ${collector}; not applied: the timer; run make vm-machine-metrics MACHINE_METRICS=${want} again" >&2
  exit 1
fi

echo "machine-metrics: ${want} - ${pipeline}, ${timer_done}, ${collector}"

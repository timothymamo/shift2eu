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
#           installs it as the live configuration and records the setting (both root-owned, through a
#           temporary file and a move), disables (off) or enables (on) go-build-cache-size.timer with --now, and
#           restarts otelcol while the key file is there. Without the key file telemetry is off: otelcol stays
#           stopped, and the setting applies when the telemetry switch starts it. A configuration validate
#           refuses changes nothing - no setting, no configuration, no timer, no restart - and says so.
#
# The setting persists: provisioning (dev/lima.yaml) and the telemetry switch read it and never write it, so a
# reboot, a re-provision and make deck-restart keep it. The script only tests that the key file exists; it never
# reads it.
#
# Five variables move its paths, for the tests (test/devenv/machinemetrics_test.go):
#   SHIFT2EU_MACHINE_METRICS_SETTING  the setting (default /etc/shift2eu/machine-metrics)
#   SHIFT2EU_OTELCOL_TEMPLATE         the full configuration (default /usr/local/lib/shift2eu/telemetry/otelcol.yaml)
#   SHIFT2EU_OTELCOL_CONFIG           the live configuration (default /etc/shift2eu/otelcol.yaml)
#   SHIFT2EU_OTELCOL_BIN              the Collector's binary (default /usr/local/bin/otelcol-contrib)
#   SHIFT2EU_OTELCOL_ENV              the key file (default /etc/shift2eu/otelcol.env)
set -eu

setting_file="${SHIFT2EU_MACHINE_METRICS_SETTING:-/etc/shift2eu/machine-metrics}"
otelcol_template="${SHIFT2EU_OTELCOL_TEMPLATE:-/usr/local/lib/shift2eu/telemetry/otelcol.yaml}"
otelcol_config="${SHIFT2EU_OTELCOL_CONFIG:-/etc/shift2eu/otelcol.yaml}"
otelcol_bin="${SHIFT2EU_OTELCOL_BIN:-/usr/local/bin/otelcol-contrib}"
key_file="${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}"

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

# render_otelcol_config <template> <on|off> <out> writes the Collector's configuration for the setting to <out>:
# the template as it is for on, and for off the template with hostmetrics removed from the one receivers list
# that names it, the metrics pipeline's; the receiver's own settings stay, unused. It fails when off finds no
# such line, so a template that changed shape is never installed as if the machine metrics were off. Keep it
# identical in dev/machine-metrics.sh and dev/telemetry-switch.sh, and its sed in dev/lima.yaml's provisioning.
render_otelcol_config() {
  if [ "$2" = off ]; then
    sed 's/^\([[:space:]]*"receivers": \["otlp"\), "hostmetrics"\],$/\1],/' "$1" >"$3"
    if cmp -s "$1" "$3"; then
      echo "machine-metrics: $1 holds no metrics pipeline line \"receivers\": [\"otlp\", \"hostmetrics\"], to remove the machine metrics from" >&2
      return 1
    fi
  else
    cat -- "$1" >"$3"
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

tmp="$(mktemp -d "${TMPDIR:-/tmp}/machine-metrics.XXXXXX")"
trap 'rm -rf "${tmp}"' EXIT

# Nothing is written before the Collector accepts the configuration: a refusal leaves the setting, the live
# configuration, the timer and otelcol as they were. validate runs as the VM user (the key's ${env:...}
# reference stays unset, which validate accepts, as the telemetry switch's header says); what it prints is shown
# only when it refuses.
if ! render_otelcol_config "${otelcol_template}" "${want}" "${tmp}/otelcol.yaml"; then
  echo "machine-metrics: nothing was changed; the previous state keeps running" >&2
  exit 1
fi
if ! out="$("${otelcol_bin}" validate --config "${tmp}/otelcol.yaml" 2>&1)"; then
  printf '%s\n' "${out}" >&2
  echo "machine-metrics: ${otelcol_bin} did not validate the configuration with the machine metrics ${want} (its error is above); nothing was changed, the previous state keeps running" >&2
  exit 1
fi

printf '%s\n' "${want}" >"${tmp}/setting"
if ! sudo install -o root -g root -m 0644 "${tmp}/otelcol.yaml" "${otelcol_config}.new" ||
  ! sudo mv -f "${otelcol_config}.new" "${otelcol_config}" ||
  ! sudo install -o root -g root -m 0644 "${tmp}/setting" "${setting_file}.new" ||
  ! sudo mv -f "${setting_file}.new" "${setting_file}"; then
  echo "machine-metrics: could not install ${otelcol_config} or ${setting_file} (sudo's error is above); run make vm-machine-metrics MACHINE_METRICS=${want} again" >&2
  exit 1
fi

failed=0
if [ "${want}" = off ]; then
  timer_verb=disable
  timer_done="go-build-cache-size.timer stopped and disabled"
  pipeline="hostmetrics removed from the Collector's metrics pipeline"
else
  timer_verb=enable
  timer_done="go-build-cache-size.timer enabled"
  pipeline="hostmetrics back in the Collector's metrics pipeline"
fi
if ! systemctl --user "${timer_verb}" --now go-build-cache-size.timer; then
  echo "machine-metrics: go-build-cache-size.timer did not ${timer_verb} (systemctl --user status go-build-cache-size.timer shows why)" >&2
  failed=1
fi

if [ -f "${key_file}" ]; then
  if sudo systemctl restart otelcol.service; then
    collector="otelcol restarted"
  else
    echo "machine-metrics: otelcol did not restart (sudo journalctl -u otelcol -n 50 shows why); run make deck-restart" >&2
    exit 1
  fi
else
  collector="no key file, so otelcol stays stopped and the setting applies when telemetry is turned on"
fi

if [ "${failed}" -ne 0 ]; then
  exit 1
fi
echo "machine-metrics: ${want} - ${pipeline}, ${timer_done}, ${collector}"

#!/bin/sh
# The telemetry switch of the Lima VM (PRD #646 milestone 1, decision 4, ADR 0053). dev/lima.yaml installs a
# copy of this file, root-owned, as /usr/local/lib/shift2eu/telemetry/telemetry-switch.sh; the user step of the
# provisioning and make deck-restart run that copy, as the VM user (not under sudo: it writes the VM user's
# drop-in and talks to the VM user's systemd manager). One switch, the Collector's key file:
#
#   - the key file is there: start (or restart) the system service otelcol through sudo, then write the deck
#     daemon's drop-in telemetry.conf, which points the daemon - and so every agent it starts and Claude
#     Code's and pi's own telemetry - at the local Collector, and ask the user manager to reload;
#   - the key file is gone: stop otelcol, remove telemetry.conf, and ask the user manager to reload, so the
#     daemon and the agents start with no OTEL_* variable at all and nothing leaves the VM.
#
# The daemon reads its environment once, so the change reaches it at its next restart: make deck-restart
# restarts it right after this script. The switch only tests that the key file exists; it never reads it
# (the VM user cannot: it is root:otelcol, mode 0640), and the drop-in holds no key, no header and no
# content switch: the Collector adds the key to what it exports, from its own EnvironmentFile=.
#
# Two variables move its paths, for the tests (test/devenv/telemetryswitch_test.go):
#   SHIFT2EU_OTELCOL_ENV           the key file (default /etc/shift2eu/otelcol.env)
#   SHIFT2EU_TELEMETRY_DROPIN_DIR  the daemon's drop-in folder (default ~/.config/systemd/user/dot-agent-deck.service.d)
set -eu

key_file="${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}"
dropin_dir="${SHIFT2EU_TELEMETRY_DROPIN_DIR:-${HOME:?HOME is not set}/.config/systemd/user/dot-agent-deck.service.d}"
dropin="${dropin_dir}/telemetry.conf"

# reload asks the VM user's systemd manager to read the daemon's drop-ins again. A manager not reachable yet
# (the first boot's provisioning) reads them when it starts, and make deck-restart reloads again before its
# restart, so a failure here is reported and is no reason to stop.
reload() {
  if ! systemctl --user daemon-reload; then
    echo "telemetry-switch: the user manager did not reload; make deck-restart reloads it before the deck's restart" >&2
  fi
}

if [ -f "${key_file}" ]; then
  if ! sudo systemctl restart otelcol.service; then
    echo "telemetry-switch: otelcol did not start (sudo journalctl -u otelcol shows why); the deck's drop-in is unchanged" >&2
    exit 1
  fi

  mkdir -p "${dropin_dir}"
  tmp="$(mktemp "${dropin_dir}/.telemetry.conf.XXXXXX")"
  trap 'rm -f "${tmp}"' EXIT
  # The endpoint is the Collector's loopback listener and no secret; the account switch keeps Claude Code's
  # account id out of its metrics (the Collector drops it too), and the protocol and interval are the ones
  # the deck and Claude Code read.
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
  echo "telemetry-switch: on - otelcol runs and ${dropin} points the deck at http://127.0.0.1:4318"
else
  if ! sudo systemctl stop otelcol.service; then
    echo "telemetry-switch: otelcol did not stop; the deck's drop-in is removed all the same" >&2
  fi

  rm -f "${dropin}"
  reload
  echo "telemetry-switch: off - no key file, otelcol stopped and ${dropin} removed"
fi

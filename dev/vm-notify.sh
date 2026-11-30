#!/bin/sh
# Prints the script make vm-notify runs in the Lima VM over limactl's standard input (issue #644,
# docs/adr/0051-notify-the-maintainer-through-a-telegram-digest.md): it installs the dispatcher's Telegram
# notifier, root-owned, at /usr/local/lib/shift2eu/notify/notify.sh and its two user units in /etc/systemd/user,
# as dev/lima.yaml does for a new VM, without recreating the VM, and enables the timer for the VM user. The
# maintainer runs it from the host clone after a merge that changes dev/notify.sh or the units; agents never do.
#
# Usage: dev/vm-notify.sh <dev/notify.sh> | limactl shell --workdir / <instance> sh -s
# (make vm-notify generates the script first and sends it only when it is whole.)
#
# The script is one function, called on its last line, so a stream cut short runs nothing. The sender travels
# byte for byte inside its own here-document; a file that holds the delimiter line, or does not end with a
# newline, is refused here, before anything is printed. Run as the VM user (who has passwordless sudo), the
# function writes the three files to a temporary directory, refuses the sender unless sh -n parses it, installs
# each root-owned as a hidden .<name>.new beside its destination and moves it into place with mv -f, reloads the
# user manager, enables the timer, and prints "vm-notify: done", which the make recipe requires. Keep the two
# units identical to dev/lima.yaml's NOTIFYSERVICE and NOTIFYTIMER here-documents. Running it again changes
# nothing.
set -eu

sender="${1:?usage: $0 <dev/notify.sh>}"

[ -f "${sender}" ] && [ -s "${sender}" ] || {
  echo "vm-notify: ${sender} is not a file or is empty" >&2
  exit 1
}
if grep -qx SHIFT2EU_NOTIFY_SENDER "${sender}"; then
  echo "vm-notify: ${sender} holds the line SHIFT2EU_NOTIFY_SENDER, which would end its here-document early" >&2
  exit 1
fi
if [ -n "$(tail -c 1 "${sender}")" ]; then
  echo "vm-notify: ${sender} does not end with a newline, so its here-document would not carry it byte for byte" >&2
  exit 1
fi

cat <<'INSTALL'
vm_notify() {
  set -eu
  dir=/usr/local/lib/shift2eu/notify
  units=/etc/systemd/user
  tmp="$(mktemp -d)"
  trap 'rm -rf "${tmp}"' EXIT
  cat >"${tmp}/notify.sh" <<'SHIFT2EU_NOTIFY_SENDER'
INSTALL
cat "${sender}"
cat <<'INSTALL'
SHIFT2EU_NOTIFY_SENDER
  cat >"${tmp}/shift2eu-notify.service" <<'SHIFT2EU_NOTIFY_SERVICE'
[Unit]
Description=shift2eu: send the dispatcher's Telegram digest when it is due (issue #644)

[Service]
Type=oneshot
Environment=PATH=/usr/bin:/bin
UnsetEnvironment=LD_PRELOAD LD_LIBRARY_PATH LD_AUDIT GCONV_PATH LOCPATH SHIFT2EU_NOTIFY_NOW TZDIR TZ
ExecStart=/usr/local/lib/shift2eu/notify/notify.sh send
SHIFT2EU_NOTIFY_SERVICE
  cat >"${tmp}/shift2eu-notify.timer" <<'SHIFT2EU_NOTIFY_TIMER'
[Unit]
Description=shift2eu: run the Telegram digest sender every five minutes; the sender owns the weekdays, the window, the slots and the zone (issues #644, #763)

[Timer]
OnCalendar=*:0/5
Persistent=true

[Install]
WantedBy=timers.target
SHIFT2EU_NOTIFY_TIMER
  if ! sh -n "${tmp}/notify.sh"; then
    echo "vm-notify: the sender does not parse; nothing installed" >&2
    return 1
  fi
  sudo install -d -o root -g root -m 0755 /usr/local/lib/shift2eu "${dir}" "${units}"
  for unit in shift2eu-notify.service shift2eu-notify.timer; do
    sudo install -o root -g root -m 0644 "${tmp}/${unit}" "${units}/.${unit}.new"
    sudo mv -f "${units}/.${unit}.new" "${units}/${unit}"
  done
  sudo install -o root -g root -m 0755 "${tmp}/notify.sh" "${dir}/.notify.sh.new"
  sudo mv -f "${dir}/.notify.sh.new" "${dir}/notify.sh"
  systemctl --user daemon-reload
  systemctl --user enable --now shift2eu-notify.timer
  echo "vm-notify: installed the notifier in ${dir} and its units in ${units}"
  echo "vm-notify: done"
}
vm_notify
INSTALL

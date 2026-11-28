#!/bin/sh
# The dispatcher's Telegram notifier (issue #644, docs/adr/0051-notify-the-maintainer-through-a-telegram-digest.md):
# the dispatcher queues a moment the maintainer should know about (a PR ready for merge, a decision, a
# restarted unit, a CI job that failed again after its re-run, the scheduled audit, a release, a brief file,
# or something urgent), and a systemd user timer runs `send` every five minutes, which sends the queued
# moments as one digest message once digest_minutes have passed since the last one (at once when an urgent
# moment is queued). The VM runs the root-owned copy dev/lima.yaml installs at
# /usr/local/lib/shift2eu/notify/notify.sh, never this file: make vm-notify reinstalls it after a merge.
#
# Usage: notify.sh queue <kind> <text>   queue one moment (kinds below; the text one line of at most 200
#                                        characters of [A-Za-z0-9 #.,:;()/_+=-]); exit 2 on a refusal
#        notify.sh send                  what the timer runs: send the digest when it is due
#        notify.sh on | off              turn notifications on or off (off: nothing is queued or sent)
#        notify.sh status                the switch, the digest's window, the queued count, the last send
#        notify.sh test                  send "shift2eu: test notification" now, whatever the switch and queue
#
# Files (the VM user's, outside every workspace; XDG_CONFIG_HOME and XDG_STATE_HOME are honoured):
#   ~/.config/shift2eu-notify/notify.conf     enabled=true|false and digest_minutes=1..1440 (default: off, 120)
#   ~/.config/shift2eu-notify/telegram.env    TELEGRAM_BOT_TOKEN= and TELEGRAM_CHAT_ID=, mode 0600, written by
#                                             make vm-notify-key on the Mac
#   ~/.local/state/shift2eu-notify/queue      one <epoch><TAB><kind><TAB><text> line per moment
#   ~/.local/state/shift2eu-notify/last-send  the epoch of the last successful send
# Both files under ~/.config are parsed line by line, never sourced or evaluated. Appends and the send run
# under one lock, a directory beside the queue. SHIFT2EU_NOTIFY_NOW (an epoch) replaces the clock, for tests.
#
# The one way out is the bot's sendMessage endpoint. The token never reaches a command line, where ps shows it
# to every process of the VM: the URL and the form fields go to curl as its config on standard input, written
# by the shell's builtin printf. Nothing curl prints reaches this script's output. There is no inbound path:
# the notifier reads no update from Telegram and sets no hook.
set -u
umask 077
LC_ALL=C
export LC_ALL

kinds="ready decision restart ci audit release brief urgent"
allowed="A-Za-z0-9 #.,:;()/_+=-"
limit=4096
me="notify.sh"

: "${HOME:?set HOME}"
config_home="${XDG_CONFIG_HOME:-}"
case "${config_home}" in /*) ;; *) config_home="${HOME}/.config" ;; esac
state_home="${XDG_STATE_HOME:-}"
case "${state_home}" in /*) ;; *) state_home="${HOME}/.local/state" ;; esac

config_dir="${config_home}/shift2eu-notify"
state_dir="${state_home}/shift2eu-notify"
settings="${config_dir}/notify.conf"
secrets="${config_dir}/telegram.env"
queue="${state_dir}/queue"
last_send="${state_dir}/last-send"
lock_dir="${state_dir}/lock"
locked=0

usage() {
  echo "usage: ${me} queue <kind> <text> | send | on | off | status | test (kinds: ${kinds})" >&2
  exit 2
}

# now prints the epoch: SHIFT2EU_NOTIFY_NOW when it is one, the clock otherwise.
now() {
  case "${SHIFT2EU_NOTIFY_NOW:-}" in
  '' | *[!0-9]*) date +%s ;;
  *) printf '%s\n' "${SHIFT2EU_NOTIFY_NOW}" ;;
  esac
}

# read_settings sets enabled and digest_minutes from the settings file, off and 120 when it names neither.
read_settings() {
  enabled=false
  digest_minutes=120
  [ -f "${settings}" ] || return 0
  while IFS= read -r line || [ -n "${line}" ]; do
    case "${line}" in
    enabled=true) enabled=true ;;
    enabled=false) enabled=false ;;
    digest_minutes=*)
      value="${line#digest_minutes=}"
      case "${value}" in
      '' | 0* | *[!0-9]*) ;;
      *) if [ "${#value}" -le 4 ] && [ "${value}" -ge 1 ] && [ "${value}" -le 1440 ]; then digest_minutes="${value}"; fi ;;
      esac
      ;;
    esac
  done <"${settings}"
}

# write_settings <true|false> writes the switch and keeps digest_minutes, through a temporary file and mv.
write_settings() {
  read_settings
  mkdir -p "${config_dir}" || exit 1
  tmp="$(mktemp "${config_dir}/.notify.conf.XXXXXX")" || exit 1
  if printf 'enabled=%s\ndigest_minutes=%s\n' "$1" "${digest_minutes}" >"${tmp}" && mv -f "${tmp}" "${settings}"; then
    echo "${me}: notifications are $(if [ "$1" = true ]; then echo on; else echo off; fi) (digest every ${digest_minutes} minutes)"
  else
    rm -f "${tmp}"
    echo "${me}: could not write ${settings}" >&2
    exit 1
  fi
}

# lock takes the lock directory, waiting up to 30 seconds (a send holds it for at most curl's 20), and clears
# a lock more than five minutes old, which a killed run left behind.
lock() {
  mkdir -p "${state_dir}" || return 1
  tries=0
  until mkdir "${lock_dir}" 2>/dev/null; do
    if [ -n "$(find "${lock_dir}" -maxdepth 0 -type d -mmin +5 2>/dev/null)" ]; then
      rmdir "${lock_dir}" 2>/dev/null
      continue
    fi
    tries=$((tries + 1))
    [ "${tries}" -lt 30 ] || return 1
    sleep 1
  done
  locked=1
}

unlock() {
  if [ "${locked}" -eq 1 ]; then
    rmdir "${lock_dir}" 2>/dev/null
    locked=0
  fi
}

trap unlock EXIT
trap 'exit 1' HUP INT TERM

# queued_count prints the number of moments in the queue.
queued_count() {
  if [ -f "${queue}" ]; then
    grep -c . "${queue}" 2>/dev/null || true
  else
    echo 0
  fi
}

# read_secrets sets token and chat_id from the secrets file, or sets missing to the names of what is missing
# or malformed (never a value) and returns 1; the caller prints its own line. A value of the wrong shape counts
# as missing.
read_secrets() {
  token=
  chat_id=
  if [ -f "${secrets}" ] && [ -r "${secrets}" ]; then
    while IFS= read -r line || [ -n "${line}" ]; do
      case "${line}" in
      TELEGRAM_BOT_TOKEN=*) token="${line#TELEGRAM_BOT_TOKEN=}" ;;
      TELEGRAM_CHAT_ID=*) chat_id="${line#TELEGRAM_CHAT_ID=}" ;;
      esac
    done <"${secrets}"
  fi
  case "${token}" in
  *[!0-9A-Za-z_:-]* | :* | *: | *:*:*) token= ;;
  *:*) case "${token%%:*}" in *[!0-9]*) token= ;; esac ;;
  *) token= ;;
  esac
  case "${chat_id#-}" in
  '' | *[!0-9]*) chat_id= ;;
  esac
  missing=
  [ -n "${token}" ] || missing="TELEGRAM_BOT_TOKEN"
  [ -n "${chat_id}" ] || missing="${missing:+${missing} and }TELEGRAM_CHAT_ID"
  [ -z "${missing}" ]
}

# post <escaped text> sends one message to the chat: the URL and both fields reach curl as its config on
# standard input, the text with the config's escapes (\n) already in it. curl's output is discarded. --disable,
# first, keeps curl from reading ~/.curlrc, which could add a trace, a proxy or --insecure. curl runs under
# env -i with an allow list, not a deny list (issue #743): the user manager's environment could carry proxy and
# CA variables (HTTPS_PROXY, https_proxy, ALL_PROXY, NO_PROXY, CURL_CA_BUNDLE, SSL_CERT_FILE, SSL_CERT_DIR,
# CURL_HOME, SSLKEYLOGFILE, ...). PATH is carried so curl is found, LC_ALL=C keeps its messages stable.
post() {
  printf 'url = "https://api.telegram.org/bot%s/sendMessage"\ndata-urlencode = "chat_id=%s"\ndata-urlencode = "text=%s"\n' \
    "${token}" "${chat_id}" "$1" |
    env -i PATH="${PATH}" LC_ALL=C curl --disable --config - --fail --silent --max-time 20 --proto =https --output /dev/null >/dev/null 2>&1
}

# digest prints the queue as one message, its newlines as the config's \n escapes: the count, the counts per
# kind in the fixed order, a blank line and the moments oldest first, capped at the limit with "and M more".
digest() {
  awk -F '\t' -v kinds="${kinds}" -v limit="${limit}" '
    BEGIN { nk = split(kinds, order, " "); for (i = 1; i <= nk; i++) known[order[i]] = 1 }
    NF >= 3 && $1 ~ /^[0-9]+$/ && ($2 in known) {
      text = $0
      sub(/^[^\t]*\t[^\t]*\t/, "", text)
      gsub(/[^A-Za-z0-9 #.,:;()\/_+=-]/, "?", text)
      e = $1 + 0
      n++
      count[$2]++
      line[n] = sprintf("%02d:%02d UTC %s: %s", int((e % 86400) / 3600), int((e % 3600) / 60), $2, text)
    }
    END {
      if (n == 0) exit 1
      head = "shift2eu: " n " moment(s)"
      counts = ""
      for (i = 1; i <= nk; i++) if (count[order[i]] > 0) counts = counts (counts == "" ? "" : ", ") order[i] " " count[order[i]]
      used = length(head) + length(counts) + 2
      total = used
      for (i = 1; i <= n; i++) total += 1 + length(line[i])
      shown = n
      if (total > limit) {
        shown = 0
        while (shown < n) {
          tail = "and " (n - shown - 1) " more"
          if (used + 1 + length(line[shown + 1]) + 1 + length(tail) > limit) break
          used += 1 + length(line[shown + 1])
          shown++
        }
      }
      out = head "\\n" counts "\\n"
      for (i = 1; i <= shown; i++) out = out "\\n" line[i]
      if (shown < n) out = out "\\nand " (n - shown) " more"
      print out
    }' "${queue}"
}

cmd_queue() {
  [ "$#" -eq 2 ] || usage
  kind="$1"
  text="$2"
  case "${kind}" in
  '' | *[!a-z]*) kind_ok=0 ;;
  *) case " ${kinds} " in *" ${kind} "*) kind_ok=1 ;; *) kind_ok=0 ;; esac ;;
  esac
  if [ "${kind_ok}" -ne 1 ]; then
    echo "${me}: refused: unknown kind (the kinds are: ${kinds}); nothing queued" >&2
    exit 2
  fi
  case "${text}" in
  '' | *[!A-Za-z0-9' #.,:;()/_+=-']*)
    echo "${me}: refused: the text is empty or holds a character outside [${allowed}] (a newline included); nothing queued, the text is not shown" >&2
    exit 2
    ;;
  esac
  if [ "${#text}" -gt 200 ]; then
    echo "${me}: refused: the text is longer than 200 characters; nothing queued, the text is not shown" >&2
    exit 2
  fi
  read_settings
  if [ "${enabled}" != true ]; then
    echo "${me}: notifications are off; moment not queued" >&2
    exit 0
  fi
  at="$(now)"
  if ! lock; then
    echo "${me}: the queue is locked by another run; moment not queued" >&2
    exit 1
  fi
  printf '%s\t%s\t%s\n' "${at}" "${kind}" "${text}" >>"${queue}" || exit 1
}

cmd_send() {
  read_settings
  [ "${enabled}" = true ] || exit 0
  [ -s "${queue}" ] || exit 0
  if ! lock; then
    echo "${me}: the queue is locked by another run; nothing sent, retried at the next tick" >&2
    exit 0
  fi
  [ -s "${queue}" ] || exit 0
  at="$(now)"
  if ! awk -F '\t' '$2 == "urgent" { found = 1 } END { exit !found }' "${queue}"; then
    last="$(head -n 1 "${last_send}" 2>/dev/null)"
    case "${last}" in
    '' | *[!0-9]*) ;;
    *) [ $((at - last)) -ge $((digest_minutes * 60)) ] || exit 0 ;;
    esac
  fi
  if ! read_secrets; then
    echo "${me}: not sent: ${missing} missing or malformed in ${secrets} (make vm-notify-key writes it); the queue is kept" >&2
    exit 0
  fi
  sent="$(wc -l <"${queue}" | tr -d ' ')"
  if ! message="$(digest)"; then
    : >"${queue}"
    exit 0
  fi
  if ! post "${message}"; then
    echo "${me}: not sent: curl failed; the queue is kept and retried at the next tick" >&2
    exit 0
  fi
  tmp="$(mktemp "${state_dir}/.queue.XXXXXX")" || exit 0
  tail -n "+$((sent + 1))" "${queue}" >"${tmp}" && mv -f "${tmp}" "${queue}"
  printf '%s\n' "${at}" >"${last_send}"
  echo "${me}: sent a digest of ${sent} moment(s)"
}

cmd_status() {
  read_settings
  last="$(head -n 1 "${last_send}" 2>/dev/null)"
  case "${last}" in
  '' | *[!0-9]*) last=never ;;
  *) last="${last} ($((($(now) - last) / 60)) minutes ago)" ;;
  esac
  printf 'enabled: %s\ndigest_minutes: %s\nqueued: %s\nlast_send: %s\n' \
    "${enabled}" "${digest_minutes}" "$(queued_count)" "${last}"
}

# cmd_test is the maintainer's setup check after make vm-notify-key, so a secret it cannot use fails it loudly
# (exit 1, issue #743), unlike send, which the timer runs and which keeps exit 0 and the queue (ADR 0051).
cmd_test() {
  if ! read_secrets; then
    echo "${me}: test notification not sent: ${missing} missing or malformed in ${secrets} (make vm-notify-key writes it)" >&2
    exit 1
  fi
  if post "shift2eu: test notification"; then
    echo "${me}: test notification sent"
  else
    echo "${me}: test notification not sent: curl failed" >&2
    exit 1
  fi
}

[ "$#" -ge 1 ] || usage
command="$1"
shift
if [ "${command}" = queue ]; then
  cmd_queue "$@"
  exit 0
fi
[ "$#" -eq 0 ] || usage
case "${command}" in
send) cmd_send ;;
on) write_settings true ;;
off) write_settings false ;;
status) cmd_status ;;
test) cmd_test ;;
*) usage ;;
esac

#!/bin/sh
# The dispatcher's Telegram notifier (issues #644 and #763, docs/adr/0051-notify-the-maintainer-through-a-telegram-digest.md):
# the dispatcher keeps the current state of what waits on the maintainer here - one entry per PR waiting to be
# merged and one per open decision, which it removes with resolve - plus the immediate entries, a blocker and
# the "ready for restart". A systemd user timer runs `send` every five minutes from 10:00 to 18:00, Monday to
# Friday. The sender itself checks the clock in notify.conf's tz= (Europe/Amsterdam by default, never the VM's
# clock zone): at the slots 10:00, 12:00, 14:00, 16:00 and 18:00, each due for its first ten minutes, it sends
# the open entries as one digest, once per slot, and nothing when nothing is open; between the slots, inside the
# window, it sends each immediate entry at once as one line of its own. Outside the window nothing is sent, and
# the immediate entries lead the next slot's message. The VM runs the root-owned copy dev/lima.yaml installs at
# /usr/local/lib/shift2eu/notify/notify.sh, never this file: make vm-notify reinstalls it after a merge.
#
# Usage: notify.sh queue pr <n> <text>                   a PR waiting to be merged, in at most six words
#        notify.sh queue decision <n> <pr|issue> <text>  a decision on PR or issue <n>, in one short sentence
#        notify.sh queue blocker <text>                  a blocker, sent at once inside the window
#        notify.sh queue restart-ready                   "Ready for restart", sent at once inside the window
#        notify.sh resolve pr <n> | resolve decision <n> <pr|issue>   remove that entry (none there: no error)
#        notify.sh send                  what the timer runs: send what is due at this tick
#        notify.sh on | off              turn notifications on or off (off: nothing is queued or sent)
#        notify.sh status                the switch, the zone, the queued count, the last slot sent
#        notify.sh test                  send "shift2eu: test notification" now, whatever the switch and queue
# A text is one line of at most 200 characters of [A-Za-z0-9 #.,:;()/_+=-]; a number is 1 to 9 digits. Queuing
# the same PR, the same decision, the same blocker text or a second restart-ready replaces the entry in place.
# Every call of another shape is refused with exit 2, and a refused text is never printed.
#
# Files (the VM user's, outside every workspace; XDG_CONFIG_HOME and XDG_STATE_HOME are honoured):
#   ~/.config/shift2eu-notify/notify.conf     enabled=true|false and tz=<zone> (default: off, Europe/Amsterdam);
#                                             a digest_minutes= line from before issue #763 is ignored, and on
#                                             and off drop it
#   ~/.config/shift2eu-notify/telegram.env    TELEGRAM_BOT_TOKEN= and TELEGRAM_CHAT_ID=, mode 0600, written by
#                                             make vm-notify-key on the Mac
#   ~/.local/state/shift2eu-notify/queue      one <kind><TAB><key><TAB><text> line per entry, first queued first
#   ~/.local/state/shift2eu-notify/last-slot  the slot last sent, <date> <hour> in the zone
# Both files under ~/.config are parsed line by line, never sourced or evaluated. Every change to the queue and
# the send run under one lock, a directory beside the queue. SHIFT2EU_NOTIFY_NOW (an epoch) replaces the clock,
# for tests.
#
# The one way out is the bot's sendMessage endpoint. The token never reaches a command line, where ps shows it
# to every process of the VM: the URL and the form fields go to curl as its config on standard input, written
# by the shell's builtin printf. Nothing curl prints reaches this script's output. There is no inbound path:
# the notifier reads no update from Telegram and sets no hook.
set -u
umask 077
LC_ALL=C
export LC_ALL

kinds="pr decision blocker restart-ready"
allowed="A-Za-z0-9 #.,:;()/_+=-"
default_tz="Europe/Amsterdam"
limit=4096
me="notify.sh"
tab="$(printf '\t')"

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
last_slot_file="${state_dir}/last-slot"
lock_dir="${state_dir}/lock"
locked=0

usage() {
  echo "usage: ${me} queue pr <n> <text> | queue decision <n> <pr|issue> <text> | queue blocker <text> | queue restart-ready | resolve pr <n> | resolve decision <n> <pr|issue> | send | on | off | status | test" >&2
  exit 2
}

# now prints the epoch: SHIFT2EU_NOTIFY_NOW when it is one, the clock otherwise.
now() {
  case "${SHIFT2EU_NOTIFY_NOW:-}" in
  '' | *[!0-9]*) date +%s ;;
  *) printf '%s\n' "${SHIFT2EU_NOTIFY_NOW}" ;;
  esac
}

# zone_ok <zone> succeeds for a zone name of the tz database's shape that the VM's zoneinfo holds (when it has
# one): an unknown name would make date fall back to UTC without a word.
zone_ok() {
  case "$1" in
  '' | /* | *..* | *[!A-Za-z0-9/_+-]*) return 1 ;;
  esac
  [ ! -d /usr/share/zoneinfo ] || [ -f "/usr/share/zoneinfo/$1" ]
}

# read_settings sets enabled and tz from the settings file: off and Europe/Amsterdam when it names neither, and
# Europe/Amsterdam for a tz= that is no zone. Any other line, digest_minutes= included, is ignored.
read_settings() {
  enabled=false
  tz="${default_tz}"
  [ -f "${settings}" ] || return 0
  while IFS= read -r line || [ -n "${line}" ]; do
    case "${line}" in
    enabled=true) enabled=true ;;
    enabled=false) enabled=false ;;
    tz=*) if zone_ok "${line#tz=}"; then tz="${line#tz=}"; fi ;;
    esac
  done <"${settings}"
}

# write_settings <true|false> writes the switch and keeps the zone, through a temporary file and mv.
write_settings() {
  read_settings
  mkdir -p "${config_dir}" || exit 1
  tmp="$(mktemp "${config_dir}/.notify.conf.XXXXXX")" || exit 1
  if printf 'enabled=%s\ntz=%s\n' "$1" "${tz}" >"${tmp}" && mv -f "${tmp}" "${settings}"; then
    echo "${me}: notifications are $(if [ "$1" = true ]; then echo on; else echo off; fi) (slots in ${tz})"
  else
    rm -f "${tmp}"
    echo "${me}: could not write ${settings}" >&2
    exit 1
  fi
}

# lock takes the lock directory, waiting up to 30 seconds (a send holds it for at most a few of curl's 20), and
# clears a lock more than five minutes old, which a killed run left behind.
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

# queued_count prints the number of entries in the queue.
queued_count() {
  if [ -f "${queue}" ]; then
    grep -c . "${queue}" 2>/dev/null || true
  else
    echo 0
  fi
}

# refuse <reason> prints the refusal, which never holds the text, and exits 2.
refuse() {
  echo "${me}: refused: $1; nothing queued, the text is not shown" >&2
  exit 2
}

# check_number <n> refuses a number that is not 1 to 9 digits without a leading zero.
check_number() {
  case "$1" in
  '' | 0* | *[!0-9]*) refuse "the number is not a number of 1 to 9 digits" ;;
  esac
  [ "${#1}" -le 9 ] || refuse "the number is not a number of 1 to 9 digits"
}

# check_target <pr|issue> refuses any other decision target.
check_target() {
  case "$1" in
  pr | issue) ;;
  *) refuse "a decision is on a pr or an issue" ;;
  esac
}

# check_text <text> refuses an empty text, one that holds a character outside the allowed set (a newline
# included) and one longer than 200 characters.
check_text() {
  case "$1" in
  '' | *[!A-Za-z0-9' #.,:;()/_+=-']*)
    refuse "the text is empty or holds a character outside [${allowed}] (a newline included)"
    ;;
  esac
  [ "${#1}" -le 200 ] || refuse "the text is longer than 200 characters"
}

# replace_queue <kind> <key> <text> replaces the entry of that kind and key in place, or appends it.
replace_queue() {
  tmp="$(mktemp "${state_dir}/.queue.XXXXXX")" || return 1
  if { [ ! -f "${queue}" ] || cat "${queue}"; } | awk -F '\t' -v OFS='\t' -v kind="$1" -v key="$2" -v text="$3" '
    $1 == kind && $2 == key { if (!done) print kind, key, text; done = 1; next }
    { print }
    END { if (!done) print kind, key, text }' >"${tmp}" && mv -f "${tmp}" "${queue}"; then
    return 0
  fi
  rm -f "${tmp}"
  return 1
}

# drop_lines <line numbers> removes those lines of the queue (the entries a send delivered).
drop_lines() {
  [ -n "$1" ] || return 0
  tmp="$(mktemp "${state_dir}/.queue.XXXXXX")" || return 1
  if awk -v drop=" $1 " 'index(drop, " " NR " ") == 0' "${queue}" >"${tmp}" && mv -f "${tmp}" "${queue}"; then
    return 0
  fi
  rm -f "${tmp}"
  return 1
}

cmd_queue() {
  [ "$#" -ge 1 ] || usage
  kind="$1"
  shift
  case "${kind}" in
  pr)
    [ "$#" -eq 2 ] || usage
    check_number "$1"
    check_text "$2"
    [ "$(printf '%s\n' "$2" | awk '{ print NF }')" -le 6 ] || refuse "a PR's text is at most six words"
    key="$1"
    text="$2"
    ;;
  decision)
    [ "$#" -eq 3 ] || usage
    check_number "$1"
    check_target "$2"
    check_text "$3"
    key="$1:$2"
    text="$3"
    ;;
  blocker)
    [ "$#" -eq 1 ] || usage
    check_text "$1"
    key="$1"
    text="$1"
    ;;
  restart-ready)
    [ "$#" -eq 0 ] || usage
    key=-
    text=-
    ;;
  *)
    echo "${me}: refused: unknown kind (the kinds are: ${kinds}); nothing queued" >&2
    exit 2
    ;;
  esac
  read_settings
  if [ "${enabled}" != true ]; then
    echo "${me}: notifications are off; entry not queued" >&2
    exit 0
  fi
  if ! lock; then
    echo "${me}: the queue is locked by another run; entry not queued" >&2
    exit 1
  fi
  replace_queue "${kind}" "${key}" "${text}" || exit 1
}

cmd_resolve() {
  [ "$#" -ge 1 ] || usage
  kind="$1"
  shift
  case "${kind}" in
  pr)
    [ "$#" -eq 1 ] || usage
    check_number "$1"
    key="$1"
    ;;
  decision)
    [ "$#" -eq 2 ] || usage
    check_number "$1"
    check_target "$2"
    key="$1:$2"
    ;;
  *) usage ;;
  esac
  [ -f "${queue}" ] || exit 0
  if ! lock; then
    echo "${me}: the queue is locked by another run; nothing resolved" >&2
    exit 1
  fi
  awk -F '\t' -v kind="${kind}" -v key="${key}" '$1 == kind && $2 == key { found = 1 } END { exit !found }' "${queue}" || exit 0
  tmp="$(mktemp "${state_dir}/.queue.XXXXXX")" || exit 1
  if awk -F '\t' -v kind="${kind}" -v key="${key}" '!($1 == kind && $2 == key)' "${queue}" >"${tmp}" && mv -f "${tmp}" "${queue}"; then
    exit 0
  fi
  rm -f "${tmp}"
  exit 1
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

# local_time <epoch> prints "<weekday 1-7> <hour> <minute> <date>" in the zone tz, whatever TZ the VM has.
local_time() {
  TZ=":${tz}" date -d "@$1" '+%u %H %M %Y-%m-%d' 2>/dev/null || TZ=":${tz}" date -r "$1" '+%u %H %M %Y-%m-%d'
}

# immediate prints one <line number><TAB><message> line per immediate entry, in queue order.
immediate() {
  awk -F '\t' '
    $1 == "blocker" { t = $3; gsub(/[^A-Za-z0-9 #.,:;()\/_+=-]/, "?", t); print NR "\tBlocker: " t }
    $1 == "restart-ready" { print NR "\tReady for restart" }' "${queue}"
}

# digest prints the slot's message, its newlines as the config's \n escapes, after a first line with the line
# numbers of the immediate entries it holds ("-" for none): the immediate lines and a blank line first, then the
# header with both counts, each non-empty section after a blank line, the PRs and then the decisions in the
# order they were first queued, the decisions numbered 1..D. Capped at the limit: the header keeps the full
# counts, the oldest entries are shown whole, and "and N more" closes it. It exits 1 when nothing is queued.
digest() {
  awk -F '\t' -v limit="${limit}" '
    function clean(s) { gsub(/[^A-Za-z0-9 #.,:;()\/_+=-]/, "?", s); return s }
    $1 == "blocker" { ni++; iline[ni] = "Blocker: " clean($3); inr[ni] = NR; next }
    $1 == "restart-ready" { ni++; iline[ni] = "Ready for restart"; inr[ni] = NR; next }
    $1 == "pr" && $2 ~ /^[0-9]+$/ { np++; pr[np] = "PR #" $2 " " clean($3); next }
    $1 == "decision" && $2 ~ /^[0-9]+:(pr|issue)$/ {
      nd++
      split($2, d, ":")
      dlabel[nd] = (d[2] == "pr" ? "PR #" : "Issue #") d[1]
      dtext[nd] = clean($3)
    }
    END {
      if (ni + np + nd == 0) exit 1
      # The immediate lines that fit, with room left for a header and its cap line.
      prefix = ""
      plen = 0
      nrs = ""
      for (i = 1; i <= ni; i++) {
        if (plen + length(iline[i]) + 1 > limit - 200) break
        prefix = prefix (prefix == "" ? "" : "\\n") iline[i]
        plen += length(iline[i]) + (i > 1 ? 1 : 0)
        nrs = nrs (nrs == "" ? "" : " ") inr[i]
      }
      if (nrs == "") nrs = "-"
      if (np + nd == 0) { print nrs; print prefix; exit 0 }
      # The units: a PR line each, then a decision of two lines each, numbered as they are sent.
      n = 0
      for (i = 1; i <= np; i++) { n++; unit[n] = pr[i]; ulen[n] = length(pr[i]); usec[n] = 1 }
      for (i = 1; i <= nd; i++) {
        n++
        l1 = "Decision " i " for " dlabel[i] ":"
        unit[n] = l1 "\\n" dtext[i]
        ulen[n] = length(l1) + 1 + length(dtext[i])
        usec[n] = 2
      }
      head = "There are " (np + 0) " PRs and " (nd + 0) " Decisions waiting on you:"
      used = (plen > 0 ? plen + 2 : 0) + length(head)
      # Each unit costs its newline, and the first of a section the blank line before it too.
      total = used
      for (i = 1; i <= n; i++) total += ulen[i] + 1 + (i == 1 || usec[i] != usec[i - 1] ? 1 : 0)
      shown = n
      if (total > limit) {
        shown = 0
        while (shown < n) {
          i = shown + 1
          cost = ulen[i] + 1 + (i == 1 || usec[i] != usec[i - 1] ? 1 : 0)
          tail = "and " (n - i) " more"
          if (used + cost + 1 + length(tail) > limit) break
          used += cost
          shown++
        }
      }
      out = (plen > 0 ? prefix "\\n\\n" : "") head
      for (i = 1; i <= shown; i++) out = out "\\n" (i == 1 || usec[i] != usec[i - 1] ? "\\n" : "") unit[i]
      if (shown < n) out = out "\\nand " (n - shown) " more"
      print nrs
      print out
    }' "${queue}"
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
  if ! clock="$(local_time "$(now)")"; then
    echo "${me}: not sent: could not read the clock in ${tz}" >&2
    exit 0
  fi
  # shellcheck disable=SC2086 # split on purpose: the four fields local_time prints
  set -- ${clock}
  weekday="$1"
  hour="${2#0}"
  minute="${3#0}"
  slot="$4 $2"
  # The window: Monday to Friday, 10:00 up to 18:10 in the zone.
  case "${weekday}" in [1-5]) ;; *) exit 0 ;; esac
  minutes=$((hour * 60 + minute))
  [ "${minutes}" -ge 600 ] && [ "${minutes}" -lt 1090 ] || exit 0
  due=0
  case "${hour}" in
  10 | 12 | 14 | 16 | 18) [ "${minute}" -ge 10 ] || due=1 ;;
  esac
  if [ "${due}" -eq 1 ] && [ "$(head -n 1 "${last_slot_file}" 2>/dev/null)" = "${slot}" ]; then
    due=0
  fi
  if [ "${due}" -eq 1 ]; then
    send_slot
  else
    send_immediate
  fi
}

# send_slot sends the slot's one message, drops the immediate entries it held and marks the slot as sent. A
# send that fails leaves everything queued and the slot due, so the next tick of the slot sends it.
send_slot() {
  if ! built="$(digest)"; then
    exit 0
  fi
  nrs="$(printf '%s\n' "${built}" | head -n 1)"
  message="$(printf '%s\n' "${built}" | tail -n +2)"
  if ! read_secrets; then
    echo "${me}: not sent: ${missing} missing or malformed in ${secrets} (make vm-notify-key writes it); the queue is kept" >&2
    exit 0
  fi
  if ! post "${message}"; then
    echo "${me}: not sent: curl failed; the queue is kept and the slot retried at the next tick" >&2
    exit 0
  fi
  [ "${nrs}" = - ] || drop_lines "${nrs}"
  printf '%s\n' "${slot}" >"${last_slot_file}"
  echo "${me}: sent the ${slot}:00 slot's message"
}

# send_immediate sends each immediate entry as a message of its own and drops the ones that went out; a failed
# call stops there and keeps the rest for the next tick.
send_immediate() {
  pending="$(immediate)"
  [ -n "${pending}" ] || exit 0
  if ! read_secrets; then
    echo "${me}: not sent: ${missing} missing or malformed in ${secrets} (make vm-notify-key writes it); the queue is kept" >&2
    exit 0
  fi
  sent="$(printf '%s\n' "${pending}" | while IFS="${tab}" read -r nr line; do
    if post "${line}"; then
      printf '%s ' "${nr}"
    else
      echo "${me}: not sent: curl failed; the entry is kept and retried at the next tick" >&2
      break
    fi
  done)"
  drop_lines "${sent% }"
  [ -z "${sent}" ] || echo "${me}: sent the immediate entries"
}

cmd_status() {
  read_settings
  last="$(head -n 1 "${last_slot_file}" 2>/dev/null)"
  [ -n "${last}" ] || last=never
  printf 'enabled: %s\ntz: %s\nqueued: %s\nlast_slot: %s\n' \
    "${enabled}" "${tz}" "$(queued_count)" "${last}"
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
case "${command}" in
queue)
  cmd_queue "$@"
  exit 0
  ;;
resolve) cmd_resolve "$@" ;;
esac
[ "$#" -eq 0 ] || usage
case "${command}" in
send) cmd_send ;;
on) write_settings true ;;
off) write_settings false ;;
status) cmd_status ;;
test) cmd_test ;;
*) usage ;;
esac

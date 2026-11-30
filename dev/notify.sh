#!/bin/sh
# The dispatcher's Telegram notifier (issues #644 and #763, docs/adr/0051-notify-the-maintainer-through-a-telegram-digest.md):
# the dispatcher keeps the current state of what waits on the maintainer here - one entry per PR waiting to be
# merged and one per open decision, which it removes with resolve - plus the immediate entries, a blocker and
# the "ready for restart". A systemd user timer runs `send` every five minutes of every day, and the sender
# alone decides what a tick does, by the clock in notify.conf's tz= (Europe/Amsterdam by default, never the VM's
# clock zone): Monday to Friday, at the slots 10:00, 12:00, 14:00, 16:00 and 18:00, each due for its first ten
# minutes, it sends the open entries as one digest, once per slot, and nothing when nothing is open; between the
# slots, from 10:00 to before 18:00, it sends each immediate entry at the next tick as one line of its own, at
# most three per tick, oldest first. At any other time nothing is sent, and the immediate entries lead the next
# slot's message. The VM runs the root-owned copy dev/lima.yaml installs at
# /usr/local/lib/shift2eu/notify/notify.sh, never this file: make vm-notify reinstalls it after a merge.
#
# Usage: notify.sh queue pr <n> <text>                   a PR waiting to be merged, in at most six words
#        notify.sh queue decision <n> <pr|issue> <text>  a decision on PR or issue <n>, in one short sentence
#        notify.sh queue blocker <text>                  a blocker: next tick 10:00 to before 18:00, else next slot
#        notify.sh queue restart-ready                   "Ready for restart", sent like a blocker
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
#   ~/.local/state/shift2eu-notify/queue      one <kind><TAB><key><TAB><text> line per entry, first queued first;
#                                             any other line (the <epoch><TAB><kind><TAB><text> of before issue
#                                             #763) is never counted or sent, and the next rewrite drops it
#   ~/.local/state/shift2eu-notify/last-slot  the slot last sent, <date> <hour> in the zone
# Both files under ~/.config are parsed line by line, never sourced or evaluated. Every change to the queue and
# the send run under one lock, a directory beside the queue, and every write goes through a temporary file and
# mv. SHIFT2EU_NOTIFY_NOW (an epoch) replaces the clock, for tests; the service's unit unsets it, TZ and TZDIR.
#
# The one way out is the bot's sendMessage endpoint. The token never reaches a command line, where ps shows it
# to every process of the VM: the URL and the form fields go to curl as its config on standard input, written
# by the shell's builtin printf. Nothing curl prints reaches this script's output. There is no inbound path:
# the notifier reads no update from Telegram and sets no hook.
set -u
umask 077
LC_ALL=C
export LC_ALL
# date reads its zones from TZDIR when set: only the VM's zoneinfo, which zone_ok checks, may decide the slots.
unset TZDIR TZ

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
# delivered and queue_tmp hold the paths make_send_files makes, and tmp the one write_settings, rewrite_queue or
# write_last_slot makes before its mv, each empty until then; the EXIT trap removes them.
delivered=
queue_tmp=
tmp=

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

# zone_ok <zone> succeeds for a zone name of the tz database's shape whose file in the VM's zoneinfo opens with
# the TZif magic of a zone file: an unknown name, or a file under zoneinfo that is no zone (leapseconds,
# zone.tab), would make date fall back to UTC without a word. Without that file it fails, whatever the name.
zone_ok() {
  case "$1" in
  '' | /* | *..* | *[!A-Za-z0-9/_+-]*) return 1 ;;
  esac
  [ -f "/usr/share/zoneinfo/$1" ] && [ "$(head -c 4 "/usr/share/zoneinfo/$1" 2>/dev/null)" = TZif ]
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
    tmp=
    echo "${me}: notifications are $(if [ "$1" = true ]; then echo on; else echo off; fi) (slots in ${tz})"
  else
    rm -f "${tmp}"
    echo "${me}: could not write ${settings}" >&2
    exit 1
  fi
}

# lock takes the lock directory, waiting up to 90 seconds: a send holds it for up to three posts at curl's
# --max-time 20, 60 seconds, plus the queue's rewrite, so a queue or resolve outwaits the longest send. A lock
# more than five minutes old is what a killed run left behind; a waiter clears it by moving it into a directory
# of its own and removing it there, so when two waiters find the same stale lock only the one whose move
# succeeds removes anything, and the other, finding no lock to move, waits a try and tries mkdir again; only a
# waiter that checked the age before another one replaced the stale lock can still move the fresh one, and only
# after a killed run. A failed move counts a try like a held lock, so the 90 tries bound it too. A run killed
# between mktemp and the last rmdir, or a moved lock that is not empty, leaves a .lock.stale.* holder behind:
# harmless, 0700, and never in the way of the lock.
lock() {
  mkdir -p "${state_dir}" || return 1
  tries=0
  until mkdir "${lock_dir}" 2>/dev/null; do
    if [ -n "$(find "${lock_dir}" -maxdepth 0 -type d -mmin +5 2>/dev/null)" ]; then
      if ! stale="$(mktemp -d "${state_dir}/.lock.stale.XXXXXX")"; then
        echo "${me}: could not make a directory in shift2eu-notify to clear a stale lock" >&2
        return 1
      fi
      if mv "${lock_dir}" "${stale}/lock" 2>/dev/null; then
        rmdir "${stale}/lock" 2>/dev/null
        rmdir "${stale}" 2>/dev/null
        continue
      fi
      rmdir "${stale}" 2>/dev/null
    fi
    tries=$((tries + 1))
    [ "${tries}" -lt 90 ] || return 1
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

# cleanup removes the temporary files, if any are left (a signal between a mktemp and the file's mv or removal),
# then releases the lock. A successful mv of tmp clears tmp, so cleanup never removes a name this run gave up and
# another run (on and off take no lock) may have made since; a queue_tmp an mv already took is missing, which rm -f
# ignores.
cleanup() {
  [ -z "${delivered}" ] || rm -f "${delivered}"
  [ -z "${queue_tmp}" ] || rm -f "${queue_tmp}"
  [ -z "${tmp}" ] || rm -f "${tmp}"
  unlock
}

trap cleanup EXIT
trap 'exit 1' HUP INT TERM

# entry_awk is the awk function every reader of the queue shares: entry() is true for a line of the current
# <kind><TAB><key><TAB><text> format, and false for any other, the old <epoch><TAB><kind><TAB><text> included.
# shellcheck disable=SC2016 # awk's own fields, not the shell's
entry_awk='function entry() {
  if (NF != 3 || $3 == "") return 0
  if ($1 == "pr") return $2 ~ /^[0-9]+$/
  if ($1 == "decision") return $2 ~ /^[0-9]+:(pr|issue)$/
  if ($1 == "blocker") return $2 == $3
  if ($1 == "restart-ready") return $2 == "-" && $3 == "-"
  return 0
}'

# queued_count prints the number of entries in the queue, any line of another format left out.
queued_count() {
  if [ -f "${queue}" ]; then
    awk -F '\t' "${entry_awk}"' entry() { n++ } END { print n + 0 }' "${queue}" 2>/dev/null || echo 0
  else
    echo 0
  fi
}

# rewrite_queue <awk rules> <kind> <key> <text> writes the queue through the rules, which see only the lines
# entry() accepts and the variables kind, key and text, to a temporary file and moves it over the queue. A line
# of another format is dropped, and its count, never its text, goes to stderr.
rewrite_queue() {
  tmp="$(mktemp "${state_dir}/.queue.XXXXXX")" || return 1
  if { [ ! -f "${queue}" ] || cat "${queue}"; } | awk -F '\t' -v OFS='\t' -v me="${me}" -v kind="$2" -v key="$3" -v text="$4" "${entry_awk}"'
    !entry() { if ($0 != "") old++; next }
    '"$1"'
    END { if (old) print me ": dropped " old " queue line(s) of another format (before issue #763); their text is not shown" > "/dev/stderr" }' >"${tmp}" && mv -f "${tmp}" "${queue}"; then
    tmp=
    return 0
  fi
  rm -f "${tmp}"
  return 1
}

# refuse <reason> prints the refusal, which never holds the text, and exits 2.
refuse() {
  echo "${me}: refused: $1; nothing changed, the text is not shown" >&2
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
  # shellcheck disable=SC2016 # awk's own fields and variables, not the shell's
  rewrite_queue '
    $1 == kind && $2 == key { if (!done) print kind, key, text; done = 1; next }
    { print }
    END { if (!done) print kind, key, text }' "$1" "$2" "$3"
}

# make_send_files makes the two temporary files a send needs after its posts, before it posts anything:
# delivered, the list of the entries that went out, and queue_tmp, the new queue drop_entries writes. A state
# directory the sender cannot create files in (a read-only file system, wrong permissions) means no post at all,
# so no tick posts the same digest or blocker again for that reason (issue #781); a write or mv that fails after
# the post (a full disk) exits 1, and the next tick posts it again, at every tick while it is due (a slot's digest
# for the rest of its ten-minute window, then at the next slot), until the write succeeds. When
# either file cannot be made it says so on stderr, leaves neither behind and returns 1.
make_send_files() {
  if ! delivered="$(mktemp "${state_dir}/.sent.XXXXXX")"; then
    echo "${me}: could not make a temporary file in ${state_dir}; nothing sent, the queue is kept" >&2
    return 1
  fi
  if ! queue_tmp="$(mktemp "${state_dir}/.queue.XXXXXX")"; then
    rm -f "${delivered}"
    echo "${me}: could not make a temporary file in ${state_dir}; nothing sent, the queue is kept" >&2
    return 1
  fi
}

# drop_entries <file> <tmp> removes from the queue each entry the file holds as a whole line, the entries a send
# delivered: by their kind, key and text, never by a position counted before the post, so an entry queued,
# replaced or resolved while the post ran is never lost to another's removal. A replaced entry's new text stays.
# It writes the new queue in <tmp>, which make_send_files made before the post, and moves it over the queue; the
# caller removes <tmp> whatever the outcome (a no-op once the move took it).
drop_entries() {
  [ -s "$1" ] || return 0
  if awk 'FNR == NR { sent[$0] = 1; next } !($0 in sent)' "$1" "${queue}" >"$2" && mv -f "$2" "${queue}"; then
    return 0
  fi
  echo "${me}: could not remove the sent entries from ${queue}" >&2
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
  # Nothing to rewrite when the entry is not there and every line is of the current format.
  awk -F '\t' -v kind="${kind}" -v key="${key}" "${entry_awk}"'
    !entry() && $0 != "" { found = 1 }
    $1 == kind && $2 == key { found = 1 }
    END { exit !found }' "${queue}" || exit 0
  # shellcheck disable=SC2016 # awk's own fields and variables, not the shell's
  rewrite_queue '!($1 == kind && $2 == key)' "${kind}" "${key}" - || exit 1
  exit 0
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

# immediate prints the first three immediate entries, in queue order, each as its queue line: three is what one
# tick may post, so one send never holds the lock long enough for another run to clear it as stale.
immediate() {
  awk -F '\t' "${entry_awk}"'
    entry() && ($1 == "blocker" || $1 == "restart-ready") && n < 3 { n++; print }' "${queue}"
}

# digest prints the slot's message on its first line, its newlines as the config's \n escapes, and then the
# queue lines of the immediate entries it holds, which the send removes: the immediate lines and a blank line
# first, then the header with the count of each non-empty section, each such section after a blank line, the
# PRs and then the decisions in the order they were first queued, the decisions numbered 1..D. Capped at the
# limit: the header keeps the full counts, the oldest entries are shown whole, and "and N more" closes it. It
# exits 1 when nothing is queued.
digest() {
  awk -F '\t' -v limit="${limit}" "${entry_awk}"'
    function clean(s) { gsub(/[^A-Za-z0-9 #.,:;()\/_+=-]/, "?", s); return s }
    !entry() { next }
    $1 == "blocker" { ni++; iline[ni] = "Blocker: " clean($3); iraw[ni] = $0; next }
    $1 == "restart-ready" { ni++; iline[ni] = "Ready for restart"; iraw[ni] = $0; next }
    $1 == "pr" { np++; pr[np] = "PR #" $2 " " clean($3); next }
    $1 == "decision" {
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
      held = 0
      for (i = 1; i <= ni; i++) {
        if (plen + length(iline[i]) + 1 > limit - 200) break
        prefix = prefix (prefix == "" ? "" : "\\n") iline[i]
        plen += length(iline[i]) + (i > 1 ? 1 : 0)
        held = i
      }
      if (np + nd == 0) {
        print prefix
        for (i = 1; i <= held; i++) print iraw[i]
        exit 0
      }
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
      # Only the non-empty sections are counted, in the singular for one; the verb follows the first count.
      head = ""
      if (np > 0) head = np (np == 1 ? " PR" : " PRs")
      if (nd > 0) head = head (head == "" ? "" : " and ") nd (nd == 1 ? " Decision" : " Decisions")
      head = ((np > 0 ? np : nd) == 1 ? "There is " : "There are ") head " waiting on you:"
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
      print out
      for (i = 1; i <= held; i++) print iraw[i]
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
  if ! zone_ok "${tz}"; then
    echo "${me}: not sent: the zone ${tz} is not in /usr/share/zoneinfo; the queue is kept" >&2
    exit 0
  fi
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
  elif [ "${minutes}" -lt 1080 ]; then
    # Between the slots the immediate kinds go out only from 10:00 to before 18:00: after the 18:00 slot they
    # wait and lead the next weekday's 10:00 message.
    send_immediate
  fi
}

# write_last_slot marks the slot as sent, through a temporary file and mv as the queue is written.
write_last_slot() {
  tmp="$(mktemp "${state_dir}/.last-slot.XXXXXX")" || {
    echo "${me}: could not write ${last_slot_file}; the slot may be sent again" >&2
    return 1
  }
  if printf '%s\n' "${slot}" >"${tmp}" && mv -f "${tmp}" "${last_slot_file}"; then
    tmp=
    return 0
  fi
  rm -f "${tmp}"
  echo "${me}: could not write ${last_slot_file}; the slot may be sent again" >&2
  return 1
}

# send_slot sends the slot's one message, drops the immediate entries it held and marks the slot as sent. It
# makes the files the drop needs (make_send_files) before the post, so a state directory the sender cannot create
# files in exits 1 with nothing posted and the slot due. A send that fails leaves everything queued and the slot due, so
# the next tick of the slot sends it. A post that went out but whose entries cannot be recorded or dropped, or
# whose slot cannot be marked, exits 1 without the success line.
send_slot() {
  if ! built="$(digest)"; then
    exit 0
  fi
  message="$(printf '%s\n' "${built}" | head -n 1)"
  if ! read_secrets; then
    echo "${me}: not sent: ${missing} missing or malformed in ${secrets} (make vm-notify-key writes it); the queue is kept" >&2
    exit 0
  fi
  make_send_files || exit 1
  if ! post "${message}"; then
    rm -f "${delivered}" "${queue_tmp}"
    echo "${me}: not sent: curl failed; the queue is kept and the slot retried at the next tick" >&2
    exit 0
  fi
  if ! printf '%s\n' "${built}" | tail -n +2 >"${delivered}"; then
    rm -f "${delivered}" "${queue_tmp}"
    echo "${me}: could not record the sent entries in ${state_dir}" >&2
    exit 1
  fi
  if ! drop_entries "${delivered}" "${queue_tmp}"; then
    rm -f "${delivered}" "${queue_tmp}"
    exit 1
  fi
  rm -f "${delivered}" "${queue_tmp}"
  write_last_slot || exit 1
  echo "${me}: sent the ${slot}:00 slot's message"
}

# send_immediate sends each immediate entry immediate picks as a message of its own and drops the ones that
# went out; a failed call stops there and keeps the rest for the next tick. It makes the files the drop needs
# (make_send_files) before the first post, so a state directory the sender cannot create files in exits 1 with
# nothing posted, instead of reposting the same blocker at every tick. A sent entry that cannot be recorded stops
# the posts there; the recorded ones are still dropped. Sent entries that cannot be recorded or dropped (a write
# or mv that fails after the post, a full disk) make the run exit 1 without the success line, and the next tick
# posts them again, at every tick while they are due, until the write succeeds.
send_immediate() {
  pending="$(immediate)"
  [ -n "${pending}" ] || exit 0
  if ! read_secrets; then
    echo "${me}: not sent: ${missing} missing or malformed in ${secrets} (make vm-notify-key writes it); the queue is kept" >&2
    exit 0
  fi
  make_send_files || exit 1
  # The loop reads a here-document, not a pipe, so it runs in this shell and unrecorded reaches the code after it.
  unrecorded=0
  while IFS="${tab}" read -r kind key text; do
    case "${kind}" in
    blocker) line="Blocker: $(printf '%s\n' "${text}" | tr -c 'A-Za-z0-9 #.,:;()/_+=\n-' '?')" ;;
    *) line="Ready for restart" ;;
    esac
    if ! post "${line}"; then
      echo "${me}: not sent: curl failed; the entry is kept and retried at the next tick" >&2
      break
    fi
    if ! printf '%s\t%s\t%s\n' "${kind}" "${key}" "${text}" >>"${delivered}"; then
      echo "${me}: could not record the sent entries in ${state_dir}" >&2
      unrecorded=1
      break
    fi
  done <<EOF
${pending}
EOF
  sent=0
  [ ! -s "${delivered}" ] || sent=1
  if ! drop_entries "${delivered}" "${queue_tmp}"; then
    rm -f "${delivered}" "${queue_tmp}"
    exit 1
  fi
  rm -f "${delivered}" "${queue_tmp}"
  [ "${unrecorded}" -eq 0 ] || exit 1
  [ "${sent}" -eq 0 ] || echo "${me}: sent the immediate entries"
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

#!/bin/sh
# Prints the script make vm-pi-tester runs in the Lima VM over limactl's standard input (issue #692,
# docs/adr/0044-refuse-printing-the-environment-in-pi-with-a-project-extension.md, issue #779, ADR 0054): it
# installs the launch wrapper the tester and the reviewer both start through (one copy, the role its first argument)
# and the env-printing refusal it loads, root-owned, in /usr/local/lib/shift2eu/pi-tester, as
# dev/lima.yaml does for a new VM, without recreating the VM. The maintainer runs it from the host clone after
# a merge that changes dev/pi-tester.sh, .pi/extensions/deny-env-printing.ts or .pi/deny-env-printing.json;
# agents never do.
#
# Usage: dev/vm-pi-tester.sh <dev/pi-tester.sh> <.pi/extensions/deny-env-printing.ts> <.pi/deny-env-printing.json> |
#          limactl shell --workdir / <instance> env -u SHIFT2EU_PI_TESTER_ROOT sh -s
# (make vm-pi-tester generates the script first and sends it only when it is whole.)
#
# The script replaces each of the three files whole, the wrapper last. It is one function, called on its last line, so a
# stream cut short runs nothing: a here-document or function cut before its end is a syntax error, and
# without the last line nothing is called. Each file travels byte for byte inside its own here-document, never
# on a command line; a file that holds its here-document's delimiter line, or does not end with a newline, is
# refused here, before anything is printed. Run as the VM user (who has passwordless sudo), the function:
#   1. writes the three files to a temporary directory, and refuses them unless sh -n parses the wrapper and
#      its last line is the wrapper's exec line;
#   2. creates /usr/local/lib/shift2eu/pi-tester and its extensions directory, root-owned 0755;
#   3. installs each file, root-owned (the two refusal files 0644 first, then the wrapper 0755), as a hidden
#      .<name>.new file beside its destination (dev/lima.yaml's step uses the visible <name>.new instead) and
#      moves it over the destination with mv -f, so a tester or reviewer started meanwhile finds either the
#      old file or the new one, never none or half of one;
#   4. prints the directory it installed into and "vm-pi-tester: done", which the make recipe requires.
# Running it again changes nothing. SHIFT2EU_PI_TESTER_ROOT, empty by default, is a prefix for
# /usr/local/lib/shift2eu, so the tests can run the script against a temporary root; make vm-pi-tester runs it
# under env -u SHIFT2EU_PI_TESTER_ROOT, so in the VM it is always unset, and the line naming the directory shows
# where a run installed.
set -eu

usage="usage: $0 <dev/pi-tester.sh> <.pi/extensions/deny-env-printing.ts> <.pi/deny-env-printing.json>"
wrapper="${1:?${usage}}"
extension="${2:?${usage}}"
list="${3:?${usage}}"

# check_file <file> <delimiter> refuses a file the here-document it travels in would not carry byte for byte.
check_file() {
  [ -f "$1" ] || {
    echo "vm-pi-tester: $1 is not a file" >&2
    exit 1
  }
  [ -s "$1" ] || {
    echo "vm-pi-tester: $1 is empty" >&2
    exit 1
  }
  if grep -qx "$2" "$1"; then
    echo "vm-pi-tester: $1 holds the line $2, which would end its here-document early" >&2
    exit 1
  fi
  if [ -n "$(tail -c 1 "$1")" ]; then
    echo "vm-pi-tester: $1 does not end with a newline, so its here-document would not carry it byte for byte" >&2
    exit 1
  fi
}

check_file "${wrapper}" SHIFT2EU_PITESTER_WRAPPER
check_file "${extension}" SHIFT2EU_PITESTER_EXTENSION
check_file "${list}" SHIFT2EU_PITESTER_LIST

cat <<'INSTALL'
vm_pi_tester() {
  set -eu
  dir="${SHIFT2EU_PI_TESTER_ROOT:-}/usr/local/lib/shift2eu/pi-tester"
  tmp="$(mktemp -d)"
  trap 'rm -rf "${tmp}"' EXIT
  cat >"${tmp}/pi-tester.sh" <<'SHIFT2EU_PITESTER_WRAPPER'
INSTALL
cat "${wrapper}"
cat <<'INSTALL'
SHIFT2EU_PITESTER_WRAPPER
  cat >"${tmp}/deny-env-printing.ts" <<'SHIFT2EU_PITESTER_EXTENSION'
INSTALL
cat "${extension}"
cat <<'INSTALL'
SHIFT2EU_PITESTER_EXTENSION
  cat >"${tmp}/deny-env-printing.json" <<'SHIFT2EU_PITESTER_LIST'
INSTALL
cat "${list}"
cat <<'INSTALL'
SHIFT2EU_PITESTER_LIST
  if ! sh -n "${tmp}/pi-tester.sh"; then
    echo "vm-pi-tester: the tester's wrapper does not parse; nothing installed" >&2
    return 1
  fi
  if [ "$(tail -n 1 "${tmp}/pi-tester.sh")" != 'allowlisted exec "${pi}" --no-approve --no-extensions --session-dir "${sessions}" --extension "${extension}" --extension "${deck}" --skill "${skills}" "$@"' ]; then
    echo "vm-pi-tester: the tester's wrapper does not end with its exec line, so it arrived cut short; nothing installed" >&2
    return 1
  fi
  sudo install -d -o root -g root -m 0755 "${dir}" "${dir}/extensions"
  sudo install -o root -g root -m 0644 "${tmp}/deny-env-printing.ts" "${dir}/extensions/.deny-env-printing.ts.new"
  sudo mv -f "${dir}/extensions/.deny-env-printing.ts.new" "${dir}/extensions/deny-env-printing.ts"
  sudo install -o root -g root -m 0644 "${tmp}/deny-env-printing.json" "${dir}/.deny-env-printing.json.new"
  sudo mv -f "${dir}/.deny-env-printing.json.new" "${dir}/deny-env-printing.json"
  sudo install -o root -g root -m 0755 "${tmp}/pi-tester.sh" "${dir}/.pi-tester.sh.new"
  sudo mv -f "${dir}/.pi-tester.sh.new" "${dir}/pi-tester.sh"
  echo "vm-pi-tester: installed the tester's wrapper and env-printing refusal in ${dir}"
  echo "vm-pi-tester: done"
}
vm_pi_tester
INSTALL

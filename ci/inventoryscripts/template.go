package main

import "strings"

// This file holds what every source's script shares around the guide's
// commands (PRD #828, Behaviour and the rules every script follows, ADR 0056):
// the helpers, run_step, the option loop's common options, the --out checks,
// the EXIT trap, the build and its staged write, the clean-up and the summary.
// Each source's file supplies the rest as a scriptParts, and composeTemplate
// puts them in one order, so the three scripts differ only where their sources
// do: the help, the option that names what is collected (regions, a project, a
// subscription), the tool check, the sign-in and the collect loop.
//
// In the shared text, {{KEY}} is the source's key (aws, gcp, azure) and
// {{SCOPE}} the prefix of each step's line (AWS names the region). The
// placeholders the generator fills from the guide, {{STEPS}}, {{DEFINITIONS}},
// {{SKIPPED}}, {{CALLS}}, {{BUILD}} and {{PROGRAM}}, stay for generate.

// scriptParts are a source's own parts of its script, in the order
// composeTemplate places them.
type scriptParts struct {
	// head is the shebang, the header comment, the set lines, script= and
	// guide=, and usage().
	head string
	// validate defines the function that checks the value of the option naming
	// what is collected.
	validate string
	// scope is what run_step writes before a step's name in each line, with
	// its separator: AWS's region, or nothing.
	scope string
	// callHelpers are the functions a source's wrapper of its steps' CLI
	// calls needs (GCP's api_read, issue #871), after run_step; empty for a
	// source with no wrapper.
	callHelpers string
	// stepsComment is the comment above the step functions.
	stepsComment string
	// optionVars are the source's option variables, after the common ones.
	optionVars string
	// optionCases are the source's cases in the option loop, before the
	// common ones.
	optionCases string
	// optionChecks are the checks after the option loop, before --out's.
	optionChecks string
	// tools is the tool check.
	tools string
	// rawVars are the run's state variables and remove_raw.
	rawVars string
	// collect chooses what to collect, checks the sign-in and runs the steps.
	collect string
}

// composeTemplate returns a source's script template: its parts and the shared
// text in the scripts' one order.
func composeTemplate(key string, p scriptParts) string {
	text := p.head +
		sharedHelpers +
		p.validate +
		sharedStepRunner +
		p.callHelpers +
		p.stepsComment +
		"{{STEPS}}{{DEFINITIONS}}\n# The options.\nout_dir=inventories\nkeep_raw=0\nwith_optional=0\n" +
		p.optionVars +
		"\nwhile [ \"$#\" -gt 0 ]; do\n  case $1 in\n" +
		p.optionCases +
		sharedOptionCases +
		"  esac\ndone\n\n" +
		p.optionChecks +
		sharedOutChecks +
		p.tools +
		sharedOutDirectory +
		p.rawVars +
		sharedExitTrap +
		p.collect +
		sharedBuildAndSummary

	return strings.NewReplacer("{{KEY}}", key, "{{SCOPE}}", p.scope).Replace(text)
}

// sharedHelpers are say, usage_error, has_control, dir_is_empty and
// unsafe_dir.
const sharedHelpers = `say() {
  printf '%s: %s\n' "$script" "$*" >&2
}

usage_error() {
  say "$*; run $script --help for its options"
  exit 2
}

# has_control reports whether its argument holds a control character. A value
# from an option, the environment or a CLI is checked with it before any
# message echoes it: say prints what it is given, so a line break or a
# terminal escape in a value would forge a line of the script's own output.
# The refusal names where the value came from, never the value. The C1
# controls, U+0080-U+009F, are matched by their UTF-8 bytes (0xC2, then 0x80 to
# 0x9F), which no character class marks in every locale: a terminal takes
# U+009B as the start of an escape sequence.
has_control() {
  case $1 in
    *[[:cntrl:]]*) return 0 ;;
    *$'\xc2'[$'\x80'-$'\x9f']*) return 0 ;;
  esac
  return 1
}

# dir_is_empty reports whether a directory holds no entry, hidden ones included.
dir_is_empty() {
  for entry in "$1"/* "$1"/.[!.]* "$1"/..?*; do
    if [ -e "$entry" ] || [ -L "$entry" ]; then
      return 1
    fi
  done
}

# private_dir refuses the pre-existing directory $1, named $2 in the messages,
# when another local user could write to it: one that is not yours, one whose
# mode lets the group or others write, and one with an ACL, which macOS keeps
# out of the mode bits. First it refuses $1 when it is a symbolic link (its mode
# string in ls -ldn starts with l): one swapped in after an earlier [ -L ] check
# would be followed by mkdir -p and by [ -O ]. When $3 is 1 and it is sticky
# (the 10th character of its mode string t or T, as /tmp's), its mode may let
# others write, but it must be owned by your effective uid or by root (the
# numeric owner ls -ldn prints third, against $EUID, the uid [ -O ] and the
# writes use): in a sticky directory an entry's own owner, the directory's owner
# and root can rename that entry, so a sticky directory another user owns lets
# them swap what this run writes there. ls -ldn marks an ACL with a + after the
# mode bits (the 11th
# character); macOS marks extended attributes with an @ there instead, hiding
# the +, so behind an @ ls -lde is read, which prints an ACL's entries after the
# mode line: more than that line is an ACL. $4 says what such a user could do,
# for the messages.
private_dir() {
  if ! dir_mode=$(ls -ldn -- "$1"); then
    usage_error "cannot read the mode of $2 with ls -ldn"
  fi
  case $dir_mode in
    l*)
      usage_error "$2 is a symbolic link: another local user could swap it in after the check, and the run would follow it; move it away, or pass the directory it points to as --out"
      ;;
  esac
  case $3$dir_mode in
    1?????????[tT]*)
      # The third field: skip the mode and the link count, and their blanks.
      dir_owner=${dir_mode#*[[:blank:]]}
      dir_owner=${dir_owner#"${dir_owner%%[![:blank:]]*}"}
      dir_owner=${dir_owner#*[[:blank:]]}
      dir_owner=${dir_owner#"${dir_owner%%[![:blank:]]*}"}
      dir_owner=${dir_owner%%[[:blank:]]*}
      if [ "$dir_owner" != "$EUID" ] && [ "$dir_owner" != 0 ]; then
        usage_error "$2 is sticky and not yours: whoever owns it can rename what this run writes there; $4, so move it away or pass another --out"
      fi
      ;;
    *)
      if [ ! -O "$1" ]; then
        usage_error "$2 is not yours: $4, so move it away or pass another --out"
      fi
      case $dir_mode in
        ?????w* | ????????w*)
          case $3 in
            1) usage_error "$2 is group- or other-writable and not sticky: $4, so move it away or pass another --out" ;;
            *) usage_error "$2 is group- or other-writable: $4, so move it away or pass another --out" ;;
          esac
          ;;
      esac
      ;;
  esac
  case $dir_mode in
    ??????????+*)
      usage_error "$2 has an ACL (the + after its mode in ls -ldn), which can let another local user write to it: $4, so move it away or pass another --out"
      ;;
    ??????????@*)
      # A command substitution drops the trailing line break, so a line break
      # left in the listing means a line after the mode line.
      if ! dir_acl=$(ls -lde -- "$1"); then
        usage_error "cannot read the ACL of $2 with ls -lde"
      fi
      case $dir_acl in
        *$'\n'*)
          usage_error "$2 has an ACL (the entries ls -lde prints after its mode line), which can let another local user write to it: $4, so move it away or pass another --out"
          ;;
      esac
      ;;
  esac
}

`

// sharedStepRunner is resolves_to_root, the failed and warned lists,
// step_skipped, step_mark, in_assignment, step_note, show_err, show_call and
// run_step.
const sharedStepRunner = `# resolves_to_root reports whether the directory path $1 resolves to the root
# directory, the way mkdir -p and the kernel resolve it, and creates nothing: a
# relative path starts at the working directory's physical path, a component
# that exists as a directory is followed through cd -P, so a symbolic link
# counts as where it points, and a component that does not exist yet is
# appended as written, since mkdir -p would create it as a real directory. ..
# then goes up one component of the path built so far, which is physical up to
# there; . and empty components are skipped.
resolves_to_root() {
  case $1 in
    /*) root_path=/ ;;
    *)
      if ! root_path=$(pwd -P); then
        return 1
      fi
      ;;
  esac
  root_rest=$1
  while [ -n "$root_rest" ]; do
    case $root_rest in
      */*)
        root_part=${root_rest%%/*}
        root_rest=${root_rest#*/}
        ;;
      *)
        root_part=$root_rest
        root_rest=
        ;;
    esac
    case $root_part in
      '' | .) ;;
      ..)
        root_path=${root_path%/*}
        if [ -z "$root_path" ]; then
          root_path=/
        fi
        ;;
      *)
        if [ "$root_path" = / ]; then
          root_next="/$root_part"
        else
          root_next="$root_path/$root_part"
        fi
        if [ -d "$root_next" ] && root_resolved=$(cd -P -- "$root_next" 2> /dev/null && pwd -P); then
          root_path=$root_resolved
        else
          root_path=$root_next
        fi
        ;;
    esac
  done
  [ "$root_path" = / ]
}

failed=
warned=

step_skipped() {
  say "skipped without --with-optional: $1"
}

# step_mark is the line run_step's ERR trap writes to the step's stderr when a
# command of the step fails, at any depth: a loop's failed call too.
step_mark='shift2eu-inventory: a command of this step failed'

# in_assignment opens each command substitution whose output a step assigns to
# a variable (x=$(...)): it notes the substitution's level, where run_step's ERR
# trap then marks nothing. The assignment's own status carries the
# substitution's failure, and the trap sees it there unless the guide handles
# it (if ! x=$(...)); bash 3.2 runs the trap inside the substitution even then,
# bash 5 does not, so without this a handled failure failed the step under
# macOS's /bin/bash alone (issue #848).
in_assignment() {
  assignment_level=$BASH_SUBSHELL
}

# step_note prints one line about the step being run, after its name, on fd 4,
# the script's stderr, which run_step opens outside the step's captured stderr:
# it is shown at once and never counts as a warning or a failure. It is the
# shared facility for a source's call helpers: the GCP script's call wrapper
# uses it, and a source without such helpers ships it unused.
step_note() {
  say "{{SCOPE}}$step_name: $*" 2>&4
}

# show_err writes a step's or a call's captured stderr, $1, to the script's
# stderr with its control characters replaced by ? (issue #884): a CLI's error
# text can carry what an API answered, and an ESC, a BEL, a carriage return or
# a C1 control there would move the reader's cursor over the script's own lines
# or forge one. A line break and a tab are kept. jq, which every script needs
# anyway, reads the text as UTF-8 line by line (-R): a C0 control but the tab,
# DEL and a C1 control, U+0080-U+009F, become ?, other non-ASCII text stays, and
# a byte that is no part of a UTF-8 sequence, such as a lone 0x9B (CSI on an
# 8-bit terminal), becomes U+FFFD, none of whose bytes is a control. The bidi
# and line format characters become ? as well, since a terminal that applies
# them reorders or breaks what it shows (Trojan Source): U+061C, U+200E and
# U+200F (the marks), U+2028 and U+2029 (the line and paragraph separators),
# U+202A-U+202E (the embeddings and overrides) and U+2066-U+2069 (the isolates).
# The filter's code points, in decimal: 1564, 8206-8207, 8232-8233, 8234-8238
# and 8294-8297. The invisible format characters, such as U+200B-U+200D,
# U+2060-U+2064, U+206A-U+206F and U+FEFF, are kept: they reorder nothing. A byte
# filter (LC_ALL=C tr) would also cut every UTF-8 character with a continuation
# byte 0x80-0x9F, garbling a message's non-ASCII words. Should jq fail, a jq
# that refuses invalid UTF-8 too, a fixed line stands in for the text: an error
# text is never shown unfiltered, at the cost of its message. It is the one
# place a CLI's or jq's captured stderr reaches the terminal: what a source's
# call helper shows runs inside a step, so run_step captures it and shows it
# through here, and every call outside a step runs through show_call, which
# does the same (issue #887).
show_err() {
  if ! show_err_text=$(printf '%s\n' "$1" | jq -Rr 'explode | map(
      if (. < 32 and . != 9) or (. >= 127 and . < 160)
        or . == 1564 or (. >= 8206 and . <= 8207) or (. >= 8232 and . <= 8238)
        or (. >= 8294 and . <= 8297)
      then 63 else . end) | implode' 2> /dev/null); then
    show_err_text='shift2eu-inventory: a command wrote to stderr, but its text could not be filtered for control characters, so it is not shown'
  fi
  printf '%s\n' "$show_err_text" >&2
  show_err_text=
}

# show_call runs one command outside a step, "$@", a CLI's sign-in check, the
# --region all regions read and its jq, or the build's jq, and returns its
# status. Its stdout is passed straight on, through fd 3, opened outside the
# substitution, so a caller can redirect it or capture it (x=$(show_call ...)).
# Its stderr is captured and shown once it ends through show_err, as run_step
# shows a step's, and only when it holds text other than white space: a CLI's
# or jq's error text can carry what an API answered (issue #887). Called inside
# a substitution, it shows that text on the script's stderr, which the
# substitution leaves as it is. As the stderr is shown only when the call
# ends, a prompt a CLI wrote there would stay hidden until then, the trade-off
# run_step makes too; none of these calls prompts on stderr (botocore's MFA
# prompt and the Google Cloud CLI's reauth use the terminal through getpass,
# that CLI runs with --quiet, and the Azure CLI's account show does not
# prompt). The captured text is cleared before it returns, here and in
# show_err, so an API's error text does not outlive the call in a script-wide
# variable; the GCP script clears project_answer too, for its own reason: of
# the sign-in's answer the run keeps the project's number alone.
show_call() {
  show_call_status=0
  {
    show_call_err=$("$@" 2>&1 1>&3 3>&-) || show_call_status=$?
  } 3>&1
  case $show_call_err in
    *[![:space:]]*) show_err "$show_call_err" ;;
  esac
  show_call_err=
  return "$show_call_status"
}

# run_step runs one collect step, $1, named $2, and reports it. The step runs in
# a subshell with pipefail, so a failed call at a pipeline's head fails it, and
# an ERR trap: a command that fails at the step's own level ends the step, so
# its later commands never run, and one that fails deeper, in a loop the guide
# writes, is marked and the loop goes on, as the guide says its loops do. Every
# loop runs deeper: a pipeline's loop in the pipeline's subshell, and a loop
# that stands as a statement of its own in a subshell the generator adds, whose
# status is ignored; the generator refuses a loop anywhere else. The step runs
# with noclobber (set -C), so no > of the guide's opens a regular file, a link
# or a directory that is already there: one planted in <out> fails the step
# instead of being written through (noclobber does not stop a FIFO or a device,
# which is why <out> and --out must be yours alone). The step fails when it
# ends with a failure or a mark; it warns when it succeeds but writes to
# stderr, which the guide's commands do when what they collected may be
# incomplete. Its stderr is shown once it ends, through show_err, with its
# control characters replaced; the mark and the status are read from the text
# as captured. Only its stderr is captured: fd
# 3 is the script's stdout, opened outside the substitution, so what the step
# prints to its stdout goes there and never counts as a warning. fd 4 is the
# script's stderr, also opened outside the substitution, and step_name the
# step's name: a line the step writes to fd 4 is shown at once and never counts
# as a warning or a failure.
run_step() {
  say "{{SCOPE}}$2"
  step_name=$2
  set +e
  {
    step_err=$( (
      set -C -E -o pipefail
      step_level=$BASH_SUBSHELL
      assignment_level=
      trap 'if [ "$BASH_SUBSHELL" != "$assignment_level" ]; then printf "%s\n" "$step_mark" >&2; if [ "$BASH_SUBSHELL" = "$step_level" ]; then exit 1; fi; fi' ERR
      "$1"
    ) 2>&1 1>&3 3>&-)
  } 3>&1 4>&2
  step_status=$?
  set -e
  case $step_err in
    *"$step_mark"*) step_status=1 ;;
  esac
  step_err=${step_err//"$step_mark"$'\n'/}
  step_err=${step_err//"$step_mark"/}
  case $step_err in
    *[![:space:]]*) show_err "$step_err" ;;
    *) step_err= ;;
  esac
  if [ "$step_status" != 0 ]; then
    say "{{SCOPE}}failed: $2"
    failed="$failed
  {{SCOPE}}$2"
  elif [ -n "$step_err" ]; then
    say "{{SCOPE}}warned: $2"
    warned="$warned
  {{SCOPE}}$2"
  fi
}

`

// sharedOptionCases are the option loop's cases every script takes.
const sharedOptionCases = `    --out)
      if [ "$#" -lt 2 ]; then
        usage_error "--out needs a value"
      fi
      out_dir=$2
      shift 2
      ;;
    --keep-raw)
      keep_raw=1
      shift
      ;;
    --with-optional)
      with_optional=1
      shift
      ;;
    --help | -h)
      usage
      exit 0
      ;;
    *)
      if has_control "$1"; then
        usage_error "an unknown option holds a control character"
      fi
      usage_error "unknown option: $1"
      ;;
`

// sharedOutChecks are the checks of --out, <out>/<key> and the inventory's
// path, all before any CLI call.
const sharedOutChecks = `# --out: never empty, never /, never an option, never a symbolic link itself,
# never a path that resolves to the root directory (/./, /x/../..). Neither
# --out nor TMPDIR, which messages echo, holds a control character.
if has_control "$out_dir"; then
  usage_error "--out holds a control character: pass a plain directory path"
fi
if has_control "${TMPDIR:-}"; then
  usage_error "TMPDIR holds a control character: set it to a plain directory path, or unset it"
fi
case $out_dir in
  '') usage_error "--out is empty" ;;
  -*) usage_error "--out $out_dir starts with -" ;;
esac
while [ "$out_dir" != / ] && [ "${out_dir%/}" != "$out_dir" ]; do
  out_dir=${out_dir%/}
done
if [ "$out_dir" = / ]; then
  usage_error "--out / is refused: pass a directory of its own"
fi
if [ -L "$out_dir" ]; then
  usage_error "--out $out_dir is a symbolic link: pass the directory it points to"
fi
if resolves_to_root "$out_dir"; then
  usage_error "--out $out_dir resolves to the root directory, /, and is refused: pass a directory of its own"
fi
# A --out that is there already is yours alone: whoever can write to it could
# rename the raw output's directory in it away mid-run and put one of their own
# in its place. A sticky one is safe from that only when it is yours or root's,
# as /tmp is on Linux: there an entry's own owner, the directory's owner and
# root can rename it. It is checked again once mkdir -p has made it.
if [ -d "$out_dir" ]; then
  private_dir "$out_dir" "--out $out_dir" 1 "another local user could swap the raw output's directory in it for one of their own while this run writes into it"
fi

raw="$out_dir/{{KEY}}"
inventory="$out_dir/{{KEY}}.inventory.json"

if [ -L "$raw" ]; then
  usage_error "$raw is a symbolic link: move it away or pass another --out"
fi
if [ -e "$raw" ]; then
  if [ ! -d "$raw" ]; then
    usage_error "$raw exists and is no directory: move it away or pass another --out"
  fi
  # A directory another local user owns or can write to, sticky or not, could
  # get a file or a link planted where this run writes, so it is refused.
  private_dir "$raw" "$raw" 0 "another local user could plant a file this run writes into"
  if ! dir_is_empty "$raw"; then
    usage_error "$raw is not empty: two runs never merge their output, so move it away or pass another --out"
  fi
fi
if [ -L "$inventory" ]; then
  usage_error "$inventory is a symbolic link: move it away or pass another --out"
fi

`

// sharedOutDirectory creates --out and checks it again.
const sharedOutDirectory = `# The output directories: <out>/{{KEY}}/ is created without -p, and only a
# directory this run created is ever removed. --out is checked again once it is
# there, whoever made it: another local user could have made it between the
# check above and mkdir -p.
if ! mkdir -p -- "$out_dir"; then
  usage_error "cannot create --out $out_dir"
fi
private_dir "$out_dir" "--out $out_dir" 1 "another local user could swap the raw output's directory in it for one of their own while this run writes into it"

`

// sharedExitTrap is the EXIT trap and the signals' traps, then <out>/<key>,
// created without -p.
const sharedExitTrap = `on_exit() {
  status=$?
  trap - EXIT INT TERM HUP
  set +e
  if [ "$raw_keep" = 0 ]; then
    remove_raw
  fi
  if [ -n "$tmp_dir" ]; then
    rm -r -- "$tmp_dir"
  fi
  if [ -n "$staged" ] && [ -f "$staged" ]; then
    rm -f -- "$staged"
  fi
  exit "$status"
}

trap on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

if [ ! -d "$raw" ]; then
  if ! mkdir -- "$raw"; then
    usage_error "cannot create $raw"
  fi
  raw_created=1
fi

`

// singleDirectoryRawVars are the run's state and remove_raw of a script that
// collects into <out>/<key>/ itself, with no directory per region: GCP's and
// Azure's. A <out>/<key>/ the run did not create (it was there, empty) is never
// removed, and neither is what the run wrote into it.
const singleDirectoryRawVars = `raw_created=0
raw_keep=$keep_raw
tmp_dir=
staged=

# remove_raw removes the raw output this run wrote: <out>/{{KEY}}/ when the run
# created it. A <out>/{{KEY}}/ that was there before the run, empty, is kept with
# what the run wrote into it, since the run removes only a directory it created.
remove_raw() {
  if [ "$raw_created" = 1 ]; then
    rm -r -- "$raw"
    raw_created=0
    removed="the raw output in $raw"
  else
    removed="nothing: $raw was there before this run, so it is kept with the raw output in it; delete that once you are done"
  fi
}

`

// sharedBuildAndSummary reports the steps, writes the embedded program, builds
// the inventory, writes it through a staged file, cleans up and prints the
// summary.
const sharedBuildAndSummary = `report_steps() {
  if [ -n "$failed" ]; then
    say "these steps failed, and the inventory lacks what they collect (their errors are above):$failed"
  fi
  if [ -n "$warned" ]; then
    say "these steps warned, and what they collected may be incomplete (their warnings are above):$warned"
  fi
}

# build_failed ends a run whose inventory could not be built or written: the
# raw output is kept, and an earlier run's inventory is left as it was.
build_failed() {
  raw_keep=1
  report_steps
  say "$1, so no inventory was written; the raw output is kept in $raw"
  if [ -f "$inventory" ]; then
    say "$inventory is an earlier run's inventory, left as it was"
  fi
  exit 5
}

# The guide's program, {{KEY}}.jq, byte for byte, in a temporary directory made
# only now, so a failure to make it keeps what the collect wrote.
if ! tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/shift2eu-inventory.XXXXXX"); then
  tmp_dir=
  build_failed "cannot create a temporary directory for the embedded {{KEY}}.jq (TMPDIR=${TMPDIR:-/tmp})"
fi
program="$tmp_dir/{{KEY}}.jq"
built="$tmp_dir/inventory.json"
if ! cat > "$program" <<'SHIFT2EU_JQ_PROGRAM'
{{PROGRAM}}SHIFT2EU_JQ_PROGRAM
then
  build_failed "cannot write the embedded {{KEY}}.jq to $program"
fi

# Build into the temporary directory, then write the inventory from there
# through a staged file beside it in --out (0600 under umask 077), renamed into
# place: a failed build or write leaves an earlier inventory as it was, a
# rename replaces the inventory's path instead of following it, and the path is
# checked again just before the rename, since mv would move the staged file
# into a directory, and once more after it, for a directory or a link to one
# planted in between: the staged file the rename moved into it is removed. The
# EXIT trap removes a staged file left behind.
say "building $inventory with the embedded {{KEY}}.jq"
if ! show_call {{BUILD}}; then
  build_failed "the build failed"
fi
if [ -L "$inventory" ] || { [ -e "$inventory" ] && [ ! -f "$inventory" ]; }; then
  build_failed "$inventory exists and is no regular file: move it away"
fi
if ! staged=$(mktemp "$out_dir/.{{KEY}}.inventory.json.XXXXXX"); then
  staged=
  build_failed "cannot create a staged file for the inventory in $out_dir"
fi
if ! cat -- "$built" > "$staged"; then
  build_failed "cannot write the staged inventory $staged"
fi
if [ -L "$inventory" ] || { [ -e "$inventory" ] && [ ! -f "$inventory" ]; }; then
  build_failed "$inventory exists and is no regular file: move it away"
fi
if ! mv -f -- "$staged" "$inventory"; then
  build_failed "cannot rename $staged to $inventory"
fi
if [ -L "$inventory" ] || [ ! -f "$inventory" ]; then
  moved="$inventory/${staged##*/}"
  if [ -f "$moved" ] && [ ! -L "$moved" ]; then
    rm -f -- "$moved"
  fi
  build_failed "$inventory is no regular file after the rename (a directory or a link was put there meanwhile): move it away"
fi
staged=

# Clean up.
if [ "$keep_raw" = 1 ]; then
  say "kept the raw output in $raw (--keep-raw): it holds your provider's own answers, so delete it once you are done"
else
  remove_raw
  say "deleted $removed"
fi

# Summary.
report_steps
resources=$(jq '.resources | length' "$inventory")
unclassified=$(jq '[.resources[] | select(.category == "unclassified")] | length' "$inventory")
printf 'Inventory: %s\n' "$inventory"
printf 'Resources: %s, of which %s unclassified.\n' "$resources" "$unclassified"
printf 'Review %s before you share it: it names your resources and how they are set up.\n' "$inventory"
printf 'Add workload and monthlyCost by hand if you want them (the guide'\''s "What you add by hand").\n'
if [ -n "$failed" ]; then
  exit 1
fi
`

package check_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// This file holds issue #863: the window between the verify step and the upload, in which a process the model
// session left behind could still replace a file of the upload action's tree or of the runner's
// externals/node*, is closed by a new model-free step. It runs before "Record the upload action's digests"
// and before "Stop Docker and remove the runner user's sudo rule", while sudo still works: it makes the
// upload action's tree and each node's directory root's (chown -R root:root) and read-only (chmod -R a-w),
// and makes the directories whose entries name them immutable (chattr +i), so nothing can be renamed,
// unlinked or given a new entry under them either. Each of those three calls is a guard that names the
// check, never a bare sudo the step's set -e would end on the tool's stderr. The verify step then also
// checks the owner, the mode and the immutable flag, and refuses any difference before the upload action's
// code runs (issue #853, item 11; ADR 0040). Its mode test reads no link's own mode: a link's is always
// 0777 and chmod -R a-w cannot change it, and the runner's node directory ships bin/npm, bin/npx and
// bin/corepack as links (issue #869), so the owner test keeps them and the mode test leaves them out.
//
// The step's lines are pinned, as the record and the verify step's are: every line of its script must be the
// pinned line at its place, and a line changed, dropped or added is refused. It runs before the record step,
// which the hosted image's runner-owned, world-writable externals target fails: nothing may be recorded
// before the trees are locked, so the step cannot read what the record step records - /srv/audit/node.paths
// is that step's own output - and resolves the runner root and the externals directory itself.

// auditModelImmutableStep is the model job's new step, before the record step and before the step that
// removes the runner user's sudo rule (issue #863).
const auditModelImmutableStep = "Make the upload action's tree and the runner's node immutable"

// auditModelImmutableBlock is the new step, whole, as the accepted shape writes it: its head, its
// timeout-minutes and its script, line by line.
const auditModelImmutableBlock = "      - name: " + auditModelImmutableStep + "\n" +
	auditPrivilegedShellLine +
	"        timeout-minutes: 5\n" +
	"        run: |\n" +
	auditModelImmutableScript

// auditModelImmutableChown, auditModelImmutableChmod and auditModelImmutableChattr are the new step's three
// sudo calls over the trees and the directories whose entries name them, each under the guard that names the
// check when it fails (issue #863): under set -e alone a bare call ends the step on the tool's own line and
// with the tool's stderr, so nothing tells the maintainer that the runbook's step 10 is what the run failed
// on, and the runbook's "immutability check" title is where the next hosted run looks first. The chown and
// the chmod name the tree, and the chattr the directory, whose control characters and % are replaced by ?, so
// a name holding a newline cannot start a second workflow command.
//
// auditModelImmutableChownCache and auditModelImmutableChmodCache are the two guards the step runs over each
// directory of the externals target's cache chain, the target and every directory above it up to and
// including /opt/runner-cache: the hosted image leaves them the runner's user's and writable by everyone
// ("the externals target /opt/runner-cache/externals: owner 1001, mode 777"), which the record step refuses,
// so the lock runs before anything is recorded (issue #863's follow-up, amendment of 2026-12-05). One
// directory at a time, never with -R, so nothing else in the image's cache changes, and /opt itself is never
// changed.
const (
	auditModelImmutableChown = `            if ! /usr/bin/sudo /usr/bin/gnuchown -R root:root -- "${tree}"; then
              echo "::error title=Audit model::the immutability check could not make ${tree//[[:cntrl:]%]/?} root-owned: see runbook step 10"
              exit 1
            fi`
	auditModelImmutableChmod = `            if ! /usr/bin/sudo /usr/bin/gnuchmod -R a-w,go+rX -- "${tree}"; then
              echo "::error title=Audit model::the immutability check could not make ${tree//[[:cntrl:]%]/?} read-only: see runbook step 10"
              exit 1
            fi`
	auditModelImmutableChattr = `            if ! /usr/bin/sudo /usr/bin/chattr +i -- "${parent}"; then
              echo "::error title=Audit model::the immutability check could not set the i flag on ${parent//[[:cntrl:]%]/?}: see runbook step 10"
              exit 1
            fi`
	auditModelImmutableChownCache = `            if ! /usr/bin/sudo /usr/bin/gnuchown -h root:root -- "${dir}"; then
              echo "::error title=Audit model::the immutability check could not make ${dir//[[:cntrl:]%]/?} root-owned: see runbook step 10"
              exit 1
            fi`
	auditModelImmutableChmodCache = `            if ! /usr/bin/sudo /usr/bin/gnuchmod go-w -- "${dir}"; then
              echo "::error title=Audit model::the immutability check could not take the group and world write bits off ${dir//[[:cntrl:]%]/?}: see runbook step 10"
              exit 1
            fi`
)

// auditModelImmutableNone, auditModelImmutablePlace, auditModelImmutableWorkerLink, auditModelImmutableLink
// and auditModelImmutableExternals are the new step's own refusals, as the accepted shape writes them: it runs
// before the record step, whose /srv/audit/node.paths is that step's own output, so it binds the runner root
// to the Runner.Worker that executes it and resolves R/externals itself, and refuses a step no Runner.Worker
// runs, a worker at a path other than R/bin/Runner.Worker, a link on the worker's path, a link on the cache
// chain and an externals link that resolves to neither R/externals.<version> nor a directory below
// /opt/runner-cache/ (issue #863's follow-up, amendment of 2026-12-05). Each names the immutability check,
// prints every path with its control characters and % replaced by ?, and ends with runbook step 10.
const (
	auditModelImmutableNone       = `            echo "::error title=Audit model::the immutability check found no Runner.Worker among the step's ancestor processes, want the one that runs this step: see runbook step 10"`
	auditModelImmutablePlace      = `            echo "::error title=Audit model::the immutability check found the step's Runner.Worker at ${worker//[[:cntrl:]%]/?}, want /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or /home/runner/actions-runner/extracted/bin/Runner.Worker: see runbook step 10"`
	auditModelImmutableWorkerLink = `              echo "::error title=Audit model::the immutability check found a link at ${part//[[:cntrl:]%]/?}, on the path of the step's Runner.Worker: see runbook step 10"`
	auditModelImmutableLink       = `              echo "::error title=Audit model::the immutability check found a link at ${dir//[[:cntrl:]%]/?}, on the way from the externals target ${externals//[[:cntrl:]%]/?} up to /opt/runner-cache: see runbook step 10"`
	auditModelImmutableExternals  = `              echo "::error title=Audit model::the immutability check found the externals link ${runner//[[:cntrl:]%]/?}/externals with the text ${text//[[:cntrl:]%]/?}, resolving to ${target//[[:cntrl:]%]/?}, want a directory, itself no link, that the link's text names directly, ${runner//[[:cntrl:]%]/?}/externals.<version> or below /opt/runner-cache/: see runbook step 10"`
	// auditModelImmutableExternalsCond is the rule the externals link is refused by: the link's text, one
	// trailing / stripped, must name its target directly, the target is a directory and no link, and either
	// R/externals.<version>, one component of [0-9A-Za-z._-] that is not all dots, or a directory below
	// /opt/runner-cache/ (issues #867, #869 and #882).
	auditModelImmutableExternalsCond = `            if [ "${direct}" != "${target}" ] || [ -L "${target}" ] || [ ! -d "${target}" ] || { { [ "${release}" = "${target}" ] || [ -z "${release}" ] || [ "${release}" != "${release//[^0-9A-Za-z._-]/}" ] || [ -z "${release//./}" ]; } && [ "${cached}" = "${target}" ]; }; then`
	// auditModelImmutableNode, auditModelImmutableTreeLink and auditModelImmutableChainSwap are the step's
	// refusals that validate every tree before it changes anything (issue #863's review round 2, finding B):
	// a node*/bin/node that is no regular file, a tree the step locks that is a link or no directory, and a
	// directory of the cache chain that is a link or no directory after the step made it root's (issue #863's
	// review findings 4 and 7, issue #882).
	auditModelImmutableNode = `            if [ ! -f "${node}" ]; then
              echo "::error title=Audit model::the immutability check found ${node//[[:cntrl:]%]/?}, which is no regular file, want each runner node a regular file: see runbook step 10"
              exit 1
            fi`
	auditModelImmutableTreeLink = `            if [ -L "${tree}" ] || [ ! -d "${tree}" ]; then
              echo "::error title=Audit model::the immutability check found ${tree//[[:cntrl:]%]/?} a link or no directory, want the tree it locks a directory, itself no link: see runbook step 10"
              exit 1
            fi`
	// auditModelImmutableNode24 is the step's refusal of an externals directory with no node24, the node the
	// upload action runs on: the step runs before the record step, whose node24 check would refuse it after the
	// step changed the tree, so it refuses it first and changes nothing (issue #882).
	auditModelImmutableNode24 = `          if [ ! -f "${externals}/node24/bin/node" ]; then
            echo "::error title=Audit model::the immutability check found no regular file at ${externals//[[:cntrl:]%]/?}/node24/bin/node, the node the upload action runs on: see runbook step 10"
            exit 1
          fi`
	// auditModelImmutableOpt is the step's refusal of the directory the cache chain hangs from, before its first
	// sudo call: /opt, the directory the hosted image's cache hangs from, is a directory no run may move, so a
	// link there, another owner, or a mode it cannot read as octal is refused while the step has changed nothing.
	// The group and world write bits are no refusal here: the hosted image leaves /opt root's and 777, which the
	// step takes off itself in its locking part, before the chain (issue #882, issue #901).
	auditModelImmutableOpt = `              ancestor="/opt"
              ainfo="$(/usr/bin/gnustat -c '%u %a' -- "${ancestor}")" || ainfo=""
              aowner="${ainfo% *}"
              amode="${ainfo#* }"
              if [ -L "${ancestor}" ] || [ "${aowner}" != 0 ] || [ -z "${amode}" ] || [ "${amode}" != "${amode//[^0-7]/}" ]; then
                echo "::error title=Audit model::the immutability check found ${ancestor//[[:cntrl:]%]/?} with owner ${aowner} and mode ${amode}, the directory the cache chain it locks hangs from, want no link, root's ownership and a mode it reads as octal, before it takes the group and world write bits off: see runbook step 10"
                exit 1
              fi`
	// auditModelImmutableOptLock is the step's own change to /opt, in its locking part and before the cache chain
	// loop: the hosted image leaves /opt 777, which the record and verify steps' cache directory walk refuses, so
	// the lock takes the group and world write bits off it once, under the guard that names the check, then reads
	// /opt again and refuses it whole - a link, another owner, a mode it cannot read as octal, or a group or world
	// write bit still there - naming the owner and the mode it read, and attests the directory it found, as it
	// attests each directory of the chain below (issue #901). It runs only when the cache layout is in use, the
	// one layout whose chain hangs from /opt.
	auditModelImmutableOptLock = `          if [ "${#cache[@]}" -ne 0 ]; then
            if ! /usr/bin/sudo /usr/bin/gnuchmod go-w -- /opt; then
              echo "::error title=Audit model::the immutability check could not take the group and world write bits off /opt: see runbook step 10"
              exit 1
            fi
            ancestor="/opt"
            ainfo="$(/usr/bin/gnustat -c '%u %a' -- "${ancestor}")" || ainfo=""
            aowner="${ainfo% *}"
            amode="${ainfo#* }"
            if [ -L "${ancestor}" ] || [ "${aowner}" != 0 ] || [ -z "${amode}" ] || [ "${amode}" != "${amode//[^0-7]/}" ] || (( 8#${amode} & 8#022 )); then
              echo "::error title=Audit model::the immutability check found ${ancestor//[[:cntrl:]%]/?} with owner ${aowner} and mode ${amode}, the directory the cache chain it locks hangs from, still a link, not root's or writable by group or world after the step took the write bits off, want no link, root's ownership and no group or world write: see runbook step 10"
              exit 1
            fi
            info="$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- "${ancestor}")" || info="owner and mode unreadable"
            echo "the root-owned directory ${ancestor//[[:cntrl:]%]/?}: ${info}"
          fi`
	// auditModelImmutableOptRefused is the lock step's /opt handling as PR #885 shipped it, the shape the audit's
	// run 47559443539 failed on: /opt is read once, before any sudo call, and refused for the group and world
	// write bits the hosted image's own /opt carries, so every run on the runner stops before the audit
	// (issue #901).
	auditModelImmutableOptRefused = `              ancestor="/opt"
              ainfo="$(/usr/bin/gnustat -c '%u %a' -- "${ancestor}")" || ainfo=""
              aowner="${ainfo% *}"
              amode="${ainfo#* }"
              if [ -L "${ancestor}" ] || [ "${aowner}" != 0 ] || [ -z "${amode}" ] || [ "${amode}" != "${amode//[^0-7]/}" ] || (( 8#${amode} & 8#022 )); then
                echo "::error title=Audit model::the immutability check found ${ancestor//[[:cntrl:]%]/?} with owner ${aowner} and mode ${amode}, the directory the cache chain it locks hangs from, want no link, root's ownership and no group or world write: see runbook step 10"
                exit 1
              fi`
	// auditModelImmutableChainSwap is the step's reading of a cache chain directory after it made it root's:
	// chown and chmod follow a link swapped in after the no-link guard, so the step refuses rather than print
	// a line for a directory it did not lock (issue #863's review findings 4 and 7).
	auditModelImmutableChainSwap = `            if [ -L "${dir}" ] || [ ! -d "${dir}" ]; then
              echo "::error title=Audit model::the immutability check found ${dir//[[:cntrl:]%]/?} a link or no directory after it made it root-owned, want the directory it locked: see runbook step 10"
              exit 1
            fi`
)

// auditModelImmutableScript is the new step's script, line by line (issue #863's follow-up): the runner root,
// bound to the Runner.Worker that executes the step and resolved here, since it runs before the record step
// whose /srv/audit/node.paths holds the root; R/externals resolved to the directory the nodes are really in,
// with the link's own refusals; in the cache layout, /opt given no group or world write bit, then every
// directory from that target up to and including /opt/runner-cache given to root:root without group or world
// write, one at a time and before the trees, so the record step's owner and mode checks find what the hosted
// image leaves runner-owned and 777 already
// locked; the upload action's tree and each node's directory, chowned to root:root and made read-only; the
// directories whose entries name those trees, made immutable; and, for each directory, each tree and each
// parent, one plain line with the owner, the mode and the flags it was given, so a failure of the first
// hosted run is read from one log. chown, chmod, chattr and lsattr are run by their absolute paths, as the
// job's other tools are, and each sudo call is a guard of its own, so its failure ends the step on the
// immutability check's line and never on the tool's.
const auditModelImmutableScript = "          set -euo pipefail\n" +
	"          worker=\"\"\n" +
	"          pid=\"${PPID}\"\n" +
	"          for _ in 1 2 3 4 5 6 7 8 9 10; do\n" +
	"            exe=\"$(/usr/bin/gnureadlink \"/proc/${pid}/exe\" 2>/dev/null)\" || exe=\"\"\n" +
	"            case \"${exe}\" in\n" +
	"              */bin/Runner.Worker) worker=\"${exe}\"; break ;;\n" +
	"            esac\n" +
	"            stat=\"$(/usr/bin/gnucat \"/proc/${pid}/stat\" 2>/dev/null)\" || break\n" +
	"            read -r _ pid _ <<< \"${stat##*) }\" || break\n" +
	"          done\n" +
	"          if [ -z \"${worker}\" ]; then\n" +
	auditModelImmutableNone + "\n" +
	"            exit 1\n" +
	"          fi\n" +
	"          case \"${worker}\" in\n" +
	"            /home/runner/actions-runner/cached/*/bin/Runner.Worker) version=\"${worker#/home/runner/actions-runner/cached/}\" && version=\"${version%/bin/Runner.Worker}\" ;;\n" +
	"            /home/runner/actions-runner/extracted/bin/Runner.Worker) version=\"extracted\" ;;\n" +
	"            *) version=\"\" ;;\n" +
	"          esac\n" +
	"          if [ -z \"${version}\" ] || [ \"${version}\" != \"${version%%/*}\" ] || [ \"${version}\" = \".\" ] || [ \"${version}\" = \"..\" ] || [ \"${version}\" != \"${version//[[:cntrl:]]/}\" ] || [ ! -f \"${worker}\" ]; then\n" +
	auditModelImmutablePlace + "\n" +
	"            exit 1\n" +
	"          fi\n" +
	"          runner=\"${worker%/bin/Runner.Worker}\"\n" +
	"          part=\"${runner}\"\n" +
	"          while :; do\n" +
	"            if [ -L \"${part}\" ]; then\n" +
	auditModelImmutableWorkerLink + "\n" +
	"              exit 1\n" +
	"            fi\n" +
	"            case \"${part}\" in\n" +
	"              \"/home/runner\"/*) part=\"${part%/*}\" ;;\n" +
	"              *) break ;;\n" +
	"            esac\n" +
	"          done\n" +
	"          externals=\"${runner}/externals\"\n" +
	"          cache=()\n" +
	"          if [ -L \"${externals}\" ]; then\n" +
	"            text=\"$(/usr/bin/gnureadlink \"${externals}\")\" || text=\"\"\n" +
	"            target=\"$(/usr/bin/gnureadlink -f \"${externals}\")\" || target=\"\"\n" +
	"            case \"${text}\" in\n" +
	"              /*) direct=\"${text%/}\" ;;\n" +
	"              *) direct=\"${runner}/${text%/}\" ;;\n" +
	"            esac\n" +
	"            release=\"${target#\"${runner}\"/externals.}\"\n" +
	"            cached=\"${target#/opt/runner-cache/}\"\n" +
	auditModelImmutableExternalsCond + "\n" +
	auditModelImmutableExternals + "\n" +
	"              exit 1\n" +
	"            fi\n" +
	"            if [ \"${cached}\" != \"${target}\" ]; then\n" +
	auditModelImmutableOpt + "\n" +
	"              ancestor=\"${target}\"\n" +
	"              while :; do\n" +
	"                cache+=(\"${ancestor}\")\n" +
	"                case \"${ancestor}\" in\n" +
	"                  \"/opt/runner-cache\"/*) ancestor=\"${ancestor%/*}\" ;;\n" +
	"                  *) break ;;\n" +
	"                esac\n" +
	"              done\n" +
	"            fi\n" +
	"            externals=\"${target}\"\n" +
	"          fi\n" +
	"          trees=(\"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	auditModelImmutableNode24 + "\n" +
	"          for node in \"${externals}\"/node*/bin/node; do\n" +
	auditModelImmutableNode + "\n" +
	"            trees+=(\"${node%/bin/node}\")\n" +
	"          done\n" +
	"          for tree in \"${trees[@]}\"; do\n" +
	auditModelImmutableTreeLink + "\n" +
	"          done\n" +
	"          parents=(\"/home/runner/work\" \"/home/runner/work/_actions\" \"/home/runner/work/_actions/actions\" \"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          if [ \"${runner%/*}\" = \"/home/runner/actions-runner\" ]; then\n" +
	"            parents+=(\"${externals}\" \"${runner}\" \"/home/runner/actions-runner\")\n" +
	"          else\n" +
	"            parents+=(\"${externals}\" \"${runner}\" \"${runner%/*}\" \"/home/runner/actions-runner\")\n" +
	"          fi\n" +
	auditModelImmutableOptLock + "\n" +
	"          for dir in \"${cache[@]}\"; do\n" +
	"            if [ -L \"${dir}\" ]; then\n" +
	auditModelImmutableLink + "\n" +
	"              exit 1\n" +
	"            fi\n" +
	auditModelImmutableChownCache + "\n" +
	auditModelImmutableChmodCache + "\n" +
	auditModelImmutableChainSwap + "\n" +
	"            info=\"$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- \"${dir}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the root-owned directory ${dir//[[:cntrl:]%]/?}: ${info}\"\n" +
	"          done\n" +
	"          for tree in \"${trees[@]}\"; do\n" +
	auditModelImmutableChown + "\n" +
	auditModelImmutableChmod + "\n" +
	"            info=\"$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- \"${tree}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}\"\n" +
	"          done\n" +
	"          for parent in \"${parents[@]}\"; do\n" +
	auditModelImmutableChattr + "\n" +
	"            if ! flags=\"$(/usr/bin/lsattr -d -- \"${parent}\")\"; then\n" +
	"              echo \"::error title=Audit model::the immutability check could not read the flags of ${parent//[[:cntrl:]%]/?}: see runbook step 10\"\n" +
	"              exit 1\n" +
	"            fi\n" +
	"            flags=\"${flags%%[[:space:]]*}\"\n" +
	"            info=\"$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- \"${parent}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable directory ${parent//[[:cntrl:]%]/?}: ${info}, flags ${flags}\"\n" +
	"          done\n"

// auditModelVerifyOffendersFind, auditModelVerifyOffendersSplit and auditModelVerifyOffendersEcho are the
// verify step's reading of a tree's offenders, as the accepted shape writes them (issue #863): find names every
// entry that is no link's mode test - a link's own mode is always 0777 and chmod -R a-w cannot change it, so
// the mode test leaves links out and the owner test keeps them in (the runner's node directory ships
// bin/npm, bin/npx and bin/corepack as links, ADR 0040, issue #869) - and the echo joins the entries' lines
// into one, then replaces what a name holds beyond a plain one, control characters and % included, so a path
// the session chose cannot break the annotation's text over lines nor start a second workflow command.
const (
	auditModelVerifyOffendersFind  = `            if ! offenders="$(find "${tree}" \( -not -user root -o -not -group root -o \( -not -type l -perm /222 \) \) -printf '%u:%g %m %p\n' 2>/dev/null)"; then`
	auditModelVerifyOffendersSplit = `            offenders="${offenders//"${nl}"/ }"`
	auditModelVerifyOffendersEcho  = `              echo "::error title=Audit model::the immutability check found ${offenders//[[:cntrl:]%]/?} in the tree ${tree//[[:cntrl:]%]/?}, want root:root with no write bit on every entry: see runbook step 10"`
)

// auditModelVerifyImmutableChecks is the verify step's immutability checks, whole, as the accepted shape
// writes them (issue #863): every entry of the upload action's tree and of each node's directory is root:root
// with no write bit, a link's owner aside, and each directory whose entry names those trees carries the
// immutable flag the step before the session set. Each tree and each directory is printed with what the step
// found, and any difference is one ::error line that names it and fails the step before the upload action's
// code runs.
const auditModelVerifyImmutableChecks = "          trees=(\"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          for node in \"${nodes[@]}\"; do\n" +
	"            trees+=(\"${node%/bin/node}\")\n" +
	"          done\n" +
	"          for tree in \"${trees[@]}\"; do\n" +
	auditModelVerifyOffendersFind + "\n" +
	"              echo \"::error title=Audit model::the immutability check could not read the tree ${tree//[[:cntrl:]%]/?}: see runbook step 10\"\n" +
	"              exit 1\n" +
	"            fi\n" +
	auditModelVerifyOffendersSplit + "\n" +
	"            if [ -n \"${offenders}\" ]; then\n" +
	auditModelVerifyOffendersEcho + "\n" +
	"              exit 1\n" +
	"            fi\n" +
	"            info=\"$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- \"${tree}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}\"\n" +
	"          done\n" +
	"          parents=(\"/home/runner/work\" \"/home/runner/work/_actions\" \"/home/runner/work/_actions/actions\" \"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          if [ \"${runner%/*}\" = \"/home/runner/actions-runner\" ]; then\n" +
	"            parents+=(\"${externals}\" \"${runner}\" \"/home/runner/actions-runner\")\n" +
	"          else\n" +
	"            parents+=(\"${externals}\" \"${runner}\" \"${runner%/*}\" \"/home/runner/actions-runner\")\n" +
	"          fi\n" +
	"          for parent in \"${parents[@]}\"; do\n" +
	"            flags=\"$(/usr/bin/lsattr -d -- \"${parent}\" 2>/dev/null)\" || flags=\"\"\n" +
	"            flags=\"${flags%%[[:space:]]*}\"\n" +
	"            info=\"$(/usr/bin/gnustat -c 'owner %u (%U), mode %a (%A)' -- \"${parent}\" 2>/dev/null)\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable directory ${parent//[[:cntrl:]%]/?}: ${info}, flags ${flags}\"\n" +
	"            if [ -z \"${flags}\" ] || [ \"${flags}\" = \"${flags//i/}\" ]; then\n" +
	"              echo \"::error title=Audit model::the immutability check found the flags ${flags} on ${parent//[[:cntrl:]%]/?}, want the i flag the step before the model session set: see runbook step 10\"\n" +
	"              exit 1\n" +
	"            fi\n" +
	"          done\n"

// auditModelSudoStep is the model job's step that removes the runner user's sudo rule, the one the immutable
// step must run before; auditModelSandboxStep and auditModelEncryptStep are the steps after it that a case
// plants an un-immutable line in (issue #863).
const (
	auditModelSudoStep    = "Stop Docker and remove the runner user's sudo rule"
	auditModelSandboxStep = "Run the audit in Claude Code's sandbox"
	auditModelEncryptStep = "Encrypt the audit's result to the publish key"
)

// auditModelChattrOff and auditModelChmodOn are lines that give back what the immutable step took away: the
// flag an operator or a later step would remove, and a write bit the session could use again. The model job
// holds neither after the immutable step, since the session runs with the runner user's rights and the step's
// whole point is that it finds nothing of those trees left to write (issue #863).
const (
	auditModelChattrOff = "          sudo /usr/bin/chattr -i /home/runner/work/_actions/actions/upload-artifact\n"
	auditModelChmodOn   = "          sudo /usr/bin/chmod -R u+w /home/runner/work/_actions/actions/upload-artifact\n"
)

// TestAuditWorkflowAcceptsTheImmutableUploadTreeStep holds the accepted shape to issue #863: the immutable
// step exists, before the record step and before the step that removes the runner user's sudo rule, and the
// verify step carries the immutability checks. The step's script and the verify step's checks are pinned line
// by line by check.AuditWorkflow, so the shape below is the one the audit's workflow takes, and every case of
// TestAuditWorkflowPinsTheImmutableUploadTreeStep mutates it.
//
// The step runs before the record step since issue #863's follow-up: the hosted image leaves its externals
// target below /opt/runner-cache owned by the runner's user and writable by everyone ("the externals target
// /opt/runner-cache/externals: owner 1001, mode 777"), which the record step's owner and mode checks refuse,
// so a job that records the digests first fails every run on the hosted runner. Nothing may be recorded
// before the trees are locked.
func TestAuditWorkflowAcceptsTheImmutableUploadTreeStep(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	if got := check.AuditWorkflow([]byte(acceptedWorkflow)); len(got) != 0 {
		t.Errorf("AuditWorkflow(%s) = %q, want no message: the fixture holds the immutable step before the record step and before the sudo removal, and the verify step's immutability checks, the shape issue #863 asks for (ADR 0040, issue #853 item 11)", auditWorkflowFixture, got)
	}

	lines := strings.Split(acceptedWorkflow, "\n")

	record := slices.Index(lines, "      - name: "+auditModelRecordStep)
	immutable := slices.Index(lines, "      - name: "+auditModelImmutableStep)
	sudo := slices.Index(lines, "      - name: "+auditModelSudoStep)

	if record < 0 || immutable < 0 || sudo < 0 {
		t.Fatalf("the accepted shape %s holds the immutable step at line %d, the record step at line %d and the sudo removal at line %d, want all three, in that order: the lock runs before anything is recorded, since the record step refuses the hosted image's runner-owned, world-writable externals target, and it runs while sudo still works (issue #863)", auditWorkflowFixture, immutable+1, record+1, sudo+1)
	}

	if immutable >= record || record >= sudo {
		t.Errorf("the accepted shape %s runs the immutable step at line %d, the record step at line %d and the sudo removal at line %d, want the lock first: the hosted image leaves its externals target below /opt/runner-cache owned by the runner's user and writable by everyone, which the record step refuses, so the record step runs only after the step that made it root's and read-only, and the lock needs sudo (issue #863)", auditWorkflowFixture, immutable+1, record+1, sudo+1)
	}
}

// TestAuditWorkflowPinsTheImmutableUploadTreeStep pins the immutable step's place, its lines and the verify
// step's immutability checks (issue #863): dropping the step, moving it out of its place, or changing,
// dropping or adding one line of its script - the owner, the mode, the immutable flag, the directories it
// locks, the lines it prints - draws the check's refusal naming the step and the pinned line. The last cases
// pin the other direction: after the immutable step no step of the model job turns the flag off or gives a
// write bit back.
func TestAuditWorkflowPinsTheImmutableUploadTreeStep(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	// withoutTheLines returns the accepted workflow with the immutable step's pinned lines - one line, or a run
	// of consecutive lines, found by the first line's text, indentation aside - replaced by line, or removed from
	// the step's block when line is "": the step's block is the anchor, so the case cannot rewrite another
	// step's lines of the same words.
	withoutTheLines := func(t *testing.T, pinned, line string) string {
		t.Helper()

		block := strings.Split(strings.TrimSuffix(auditModelImmutableBlock, "\n"), "\n")
		want := strings.Split(strings.TrimSuffix(pinned, "\n"), "\n")

		at := -1

		for i := 0; i+len(want) <= len(block) && at < 0; i++ {
			if !strings.HasPrefix(strings.TrimSpace(block[i]), strings.TrimSpace(want[0])) {
				continue
			}

			at = i

			for j, w := range want[1:] {
				if strings.TrimSpace(block[i+1+j]) != strings.TrimSpace(w) {
					at = -1

					break
				}
			}
		}

		if at < 0 {
			t.Fatalf("the pinned immutable step holds no line %q, want the line the case rewrites (issue #863)", pinned)
		}

		var replacement []string
		if line != "" {
			replacement = []string{line}
		}

		mutated := strings.Join(slices.Concat(block[:at], replacement, block[at+len(want):]), "\n") + "\n"

		return mutate(t, acceptedWorkflow, auditModelImmutableBlock, mutated)
	}

	// cutShortBefore returns the accepted workflow with the immutable step's block cut off right before the
	// pinned line pinned starts, the step's block being the anchor: a step that stops before the pin's end
	// with every line it holds the pin's head, so no line of its own differs and only the pin's own end can
	// refuse it, and whose last line is one the pin holds again at its own end - the cut a case takes after a
	// loop the step ends on the pin's own last word (issue #901's review round 2).
	cutShortBefore := func(t *testing.T, pinned string) string {
		t.Helper()

		block := strings.Split(strings.TrimSuffix(auditModelImmutableBlock, "\n"), "\n")

		at := slices.IndexFunc(block, func(l string) bool {
			return strings.HasPrefix(strings.TrimSpace(l), pinned)
		})
		if at < 0 {
			t.Fatalf("the pinned immutable step holds no line %q, want the line the case cuts the step short at (issue #901)", pinned)
		}

		return mutate(t, acceptedWorkflow, auditModelImmutableBlock, strings.Join(block[:at], "\n")+"\n")
	}

	// withoutTheCauseLine returns one of the step's sudo guards without its ::error line, the guard, its exit 1
	// and its fi left: a case about a failure the run reads as the tool's stderr alone (issue #863).
	withoutTheCauseLine := func(t *testing.T, guard string) string {
		t.Helper()

		lines := strings.Split(guard, "\n")

		at := slices.IndexFunc(lines, func(l string) bool {
			return strings.Contains(l, `echo "::error title=Audit model::the immutability check could not`)
		})
		if at < 0 {
			t.Fatalf("the pinned guard %q holds no ::error line, want the line the case drops (issue #863)", guard)
		}

		return strings.Join(slices.Concat(lines[:at], lines[at+1:]), "\n")
	}

	// withoutTheVerifyLine returns the accepted workflow with the verify step's pinned check at its place
	// replaced by line.
	withoutTheVerifyLine := func(t *testing.T, pinned, line string) string {
		t.Helper()

		checks := strings.Replace(auditModelVerifyImmutableChecks, pinned, line, 1)
		if checks == auditModelVerifyImmutableChecks {
			t.Fatalf("the pinned verify step's immutability checks hold no line %q, want the line the case rewrites (issue #863)", pinned)
		}

		return mutate(t, acceptedWorkflow, auditModelVerifyImmutableChecks, checks)
	}

	for _, tc := range []struct {
		name string
		doc  string
		want []string
		what string
	}{
		{
			name: "a workflow without the immutable step",
			doc:  mutate(t, acceptedWorkflow, auditModelImmutableBlock, ""),
			want: []string{auditModelImmutableStep},
			what: "the model job with no step that makes the upload action's tree and the runner's nodes root's, read-only and immutable before the model session: every check the record and verify steps make is a read of paths the session can write, so nothing stops it swapping one between them (issue #863)",
		},
		{
			name: "the immutable step after the sudo removal",
			doc: mutate(t, mutate(t, acceptedWorkflow, auditModelImmutableBlock, ""),
				"      - name: "+auditModelSandboxStep+"\n", auditModelImmutableBlock+"      - name: "+auditModelSandboxStep+"\n"),
			want: []string{auditModelImmutableStep, "want it before"},
			what: "the immutable step after the step that removes the runner user's sudo rule, where chown, chmod and chattr cannot run at all (issue #863)",
		},
		{
			name: "the immutable step after the record step",
			doc: mutate(t, mutate(t, acceptedWorkflow, auditModelImmutableBlock, ""),
				auditModelRecordBlock, auditModelRecordBlock+auditModelImmutableBlock),
			want: []string{auditModelImmutableStep, "want it before"},
			what: "the immutable step after the record step, which the hosted image's externals target fails: the record step refuses a target its runner user owns and everyone can write (\"the externals target /opt/runner-cache/externals: owner 1001, mode 777\"), so nothing may be recorded before the lock made that tree root's and read-only (issue #863)",
		},
		{
			name: "an immutable step that reads the record step's node.paths",
			doc:  withoutTheLines(t, `          worker=""`, `          recorded="$(/usr/bin/gnucat /srv/audit/node.paths)"`),
			want: []string{auditModelImmutableStep, "/srv/audit/node.paths"},
			what: "the immutable step that reads /srv/audit/node.paths, the record step's own output: the lock runs before that step, so the file is the previous run's or none at all, and the root and the nodes it names are the ones a session may already have moved (issue #863's follow-up, amendment of 2026-12-05)",
		},
		{
			name: "an immutable step whose no-worker refusal names no worker to want",
			doc:  withoutTheLines(t, auditModelImmutableNone, `            echo "::error title=Audit model::the immutability check found no Runner.Worker among the step's ancestor processes: see runbook step 10"`),
			want: []string{auditModelImmutableStep, "want the one that runs this step"},
			what: "the immutable step's refusal of a step no Runner.Worker runs without the sentence saying which worker it wanted, so the maintainer's first hosted run names the check but not the process whose place the run needed (issue #863's follow-up, amendment of 2026-12-05)",
		},
		{
			name: "an immutable step that makes no cache chain directory root's",
			doc:  withoutTheLines(t, auditModelImmutableChownCache, ""),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/gnuchown -h root:root --", "${dir}"},
			what: "the immutable step that leaves the externals target and the directories above it up to /opt/runner-cache the runner's user's, which the hosted image leaves them: the record step refuses that target and mode 777, so nothing may be recorded before the lock made the chain root's (issue #863's follow-up, amendment of 2026-12-05)",
		},
		{
			name: "an immutable step that leaves the cache chain's write bits on",
			doc:  withoutTheLines(t, auditModelImmutableChmodCache, ""),
			want: []string{auditModelImmutableStep, "chmod go-w", "${dir}"},
			what: "the immutable step that makes the cache chain root's but leaves the group and world write bits on it, so a process the session leaves behind can still rename the externals target inside the directory whose entry names it (issue #863's follow-up, amendment of 2026-12-05)",
		},
		{
			name: "an immutable step whose cache chain stops at the externals target",
			doc:  withoutTheLines(t, `cache+=("${ancestor}")`, `                cache=("${target}")`),
			want: []string{auditModelImmutableStep, "cache+=(", "${ancestor}"},
			what: "the immutable step that locks the externals target alone and none of the directories above it up to /opt/runner-cache, so the session's leftovers can rename a directory on the way to the target, or /opt/runner-cache itself, and put a target of their own where the record step then reads one (issue #863's follow-up, amendment of 2026-12-05)",
		},
		{
			name: "an immutable step that reads no /opt before its sudo calls",
			doc:  withoutTheLines(t, auditModelImmutableOpt, ""),
			want: []string{auditModelImmutableStep, "/opt"},
			what: "the immutable step that locks the cache chain below /opt/runner-cache without reading /opt before its first sudo call, the directory the chain hangs from: a /opt that is a link or another user's is then chmodded where the run can no longer refuse it, and a runner that may write it can rename /opt/runner-cache and plant a target of its own, which every check on the chain then reads as the image's (issue #882, issue #901)",
		},
		{
			// Today's shape, the one run 47559443539 failed on: the step reads /opt before any sudo call and
			// refuses the group and world write bits the hosted image's own /opt carries (mode 777), and it never
			// takes them off, so the audit stops before the model session on every run (issue #901).
			name: "an immutable step that refuses /opt's group and world write bits instead of taking them off",
			doc:  mutate(t, mutate(t, acceptedWorkflow, auditModelImmutableOpt, auditModelImmutableOptRefused), auditModelImmutableOptLock+"\n", ""),
			want: []string{auditModelImmutableStep, "drops its pinned script", `if [ "${#cache[@]}" -ne 0 ]; then`},
			what: "the lock step of PR #885, which reads /opt before any sudo call and refuses it for the group and world write bits the hosted image leaves on it (root's, mode 777), and never takes those bits off: /opt is the directory the cache chain hangs from, and the step holds sudo, so it takes the bits off itself and re-reads /opt, rather than refuse every run on the runner (issue #901)",
		},
		{
			name: "an immutable step that takes /opt's group and world write bits off and never reads /opt again",
			doc: withoutTheLines(t, `            if [ -L "${ancestor}" ] || [ "${aowner}" != 0 ] || [ -z "${amode}" ] || [ "${amode}" != "${amode//[^0-7]/}" ] || (( 8#${amode} & 8#022 )); then`+"\n"+
				`              echo "::error title=Audit model::the immutability check found ${ancestor//[[:cntrl:]%]/?} with owner ${aowner} and mode ${amode}, the directory the cache chain it locks hangs from, still a link, not root's or writable by group or world after the step took the write bits off, want no link, root's ownership and no group or world write: see runbook step 10"`+"\n"+
				`              exit 1`+"\n"+
				`            fi`, ""),
			want: []string{auditModelImmutableStep, "still a link, not root's or writable by group or world"},
			what: "the immutable step that chmods /opt and never reads it again: chmod dereferences its argument and a chmod that failed has changed nothing, so the step reads /opt back and refuses a link, another owner, a mode it cannot read as octal or a group or world write bit still there, before it locks the chain that hangs from it (issue #901)",
		},
		{
			name: "an immutable step that chmods /opt with no ::error line",
			doc: withoutTheLines(t, `            if ! /usr/bin/sudo /usr/bin/gnuchmod go-w -- /opt; then`+"\n"+
				`              echo "::error title=Audit model::the immutability check could not take the group and world write bits off /opt: see runbook step 10"`+"\n"+
				`              exit 1`+"\n"+
				`            fi`, `            /usr/bin/sudo /usr/bin/gnuchmod go-w -- /opt`),
			want: []string{auditModelImmutableStep, "could not take the group and world write bits off /opt"},
			what: "the immutable step's chmod of /opt without the guard that names the check, so under set -e a chmod that fails ends the step on the tool's own stderr and the runbook's immutability check title names nothing the maintainer can look for (issue #901)",
		},
		{
			name: "an immutable step cut short before the directories it locks",
			doc:  cutShortBefore(t, `parents=("/home/runner/work"`),
			want: []string{auditModelImmutableStep, "drops its pinned script's line", "`parents=(\"/home/runner/work\""},
			what: "the immutable step that stops after the trees it validates, before the list of directories whose entries name them, the chmod of /opt and the cache chain whose every directory it locks: every line it holds is the pin's head and its last line is a done the pin holds again at its own end, so the line its refusal names is the parents list the step never reached, never the done the step happens to end with (issue #901's review round 2)",
		},
		{
			name: "an immutable step that gives nothing to root",
			doc:  withoutTheLines(t, auditModelImmutableChown, ""),
			want: []string{auditModelImmutableStep, "/usr/bin/gnuchown -R root:root"},
			what: "the immutable step that leaves the trees the runner user's, so the session can replace every file the digests cover (issue #863)",
		},
		{
			name: "an immutable step that removes no write bit",
			doc:  withoutTheLines(t, auditModelImmutableChmod, strings.Replace(auditModelImmutableChmod, "a-w,go+rX", "a+rX", 1)),
			want: []string{auditModelImmutableStep, "chmod -R a-w"},
			what: "the immutable step that leaves the trees writable by the user the session runs as (issue #863)",
		},
		{
			name: "an immutable step whose chmod keeps the user's write bit",
			doc:  withoutTheLines(t, auditModelImmutableChmod, strings.Replace(auditModelImmutableChmod, "a-w,go+rX", "a-w,u+w", 1)),
			want: []string{auditModelImmutableStep, "chmod -R a-w"},
			what: "the immutable step that gives the user's write bit straight back, so a file of the tree stays the session's to replace (issue #863)",
		},
		{
			name: "an immutable step that accepts a chained externals link",
			doc: withoutTheLines(t, auditModelImmutableExternalsCond,
				strings.Replace(auditModelImmutableExternalsCond, `            if [ "${direct}" != "${target}" ] || `, `            if `, 1)),
			want: []string{auditModelImmutableStep, "${direct}"},
			what: "the immutable step whose externals rule drops the clause requiring the link's own text to name its target directly, so a chained link - R/externals naming ./x, and R/x the image's cache directory - passes readlink -f's resolution and the step locks a target the record step refuses afterwards, after the run changed the layout of a run that records nothing (issue #863's review round 2, finding B)",
		},
		{
			name: "an immutable step that locks a node*/bin/node that is no regular file",
			doc:  withoutTheLines(t, auditModelImmutableNode, ""),
			want: []string{auditModelImmutableStep, "${node}"},
			what: "the immutable step that takes every path an externals directory's node*/bin/node glob names for a tree it locks, so a glob that names no regular file - an externals directory with no node, or a node that is a directory or a FIFO - is chowned before the record step refuses it: the step validates every tree first, so a run that fails changes nothing (issue #863's review round 2, finding B)",
		},
		{
			name: "an immutable step that locks a tree that is a link",
			doc:  withoutTheLines(t, auditModelImmutableTreeLink, ""),
			want: []string{auditModelImmutableStep, "${tree}"},
			what: "the immutable step that chowns and chmods a tree that is itself a link - the upload action's tree or a node's directory - without refusing it, so chmod -R walks the link's target while the step's own line names the link: the step validates every tree first, so a run that fails changes nothing (issue #863's review round 2, finding B)",
		},
		{
			name: "an immutable step that locks a tree that is no directory",
			doc: withoutTheLines(t, auditModelImmutableTreeLink,
				strings.Replace(auditModelImmutableTreeLink, `[ -L "${tree}" ] || [ ! -d "${tree}" ]`, `[ -L "${tree}" ]`, 1)),
			want: []string{auditModelImmutableStep, "! -d"},
			what: "the immutable step that refuses a tree that is a link alone and not one that is no directory, so a node*/bin/node glob that names no directory - an externals directory with no node24's own directory, say - is chowned and chmodded as a tree that is not there, and the run changes the directories above it before the record step refuses it (issue #882)",
		},
		{
			name: "an immutable step that refuses no externals directory without node24",
			doc:  withoutTheLines(t, auditModelImmutableNode24, ""),
			want: []string{auditModelImmutableStep, "node24"},
			what: "the immutable step that locks the trees of an externals directory with no node24, the node the upload action runs on: the record step refuses that directory afterwards, after this run changed the runner, so the step refuses it first, before its first sudo call and any change (issue #882)",
		},
		{
			name: "an immutable step that reads no cache chain directory after it made it root's",
			doc:  withoutTheLines(t, auditModelImmutableChainSwap, ""),
			want: []string{auditModelImmutableStep, "! -d"},
			what: "the immutable step that chowns and chmods a cache chain directory and never reads it again: chown and chmod dereference their argument, so a directory swapped for a link between the step's no-link guard and the call makes the tool act on the link's target while the step's line names the directory, and the run would attest to something that did not happen (issue #863's review findings 4 and 7)",
		},
		{
			name: "an immutable step that chowns through no sudo",
			doc:  withoutTheLines(t, auditModelImmutableChown, strings.Replace(auditModelImmutableChown, "/usr/bin/sudo /usr/bin/gnuchown", "/usr/bin/gnuchown", 1)),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/gnuchown -R root:root"},
			what: "the immutable step's chown without sudo, which the runner's user cannot run: it fails the step on chown's own line rather than naming the check (issue #863)",
		},
		{
			name: "an immutable step that chowns by no absolute path",
			doc:  withoutTheLines(t, auditModelImmutableChown, strings.Replace(auditModelImmutableChown, "/usr/bin/gnuchown", "chown", 1)),
			want: []string{auditModelImmutableStep, "/usr/bin/gnuchown -R root:root"},
			what: "the immutable step's chown resolved through PATH, a word the runner's user can put ahead of /usr/bin's (issue #863)",
		},
		{
			name: "an immutable step that chowns with no ::error line",
			doc:  withoutTheLines(t, auditModelImmutableChown, `            /usr/bin/sudo /usr/bin/gnuchown -R root:root -- "${tree}"`),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/gnuchown -R root:root", "if !"},
			what: "the immutable step's chown without the guard that names the check, so under set -e a chown that fails ends the step on the tool's own stderr and the runbook's immutability check title names nothing the maintainer can look for (issue #863)",
		},
		{
			name: "an immutable step that names no cause for a failed chown",
			doc:  withoutTheLines(t, auditModelImmutableChown, withoutTheCauseLine(t, auditModelImmutableChown)),
			want: []string{auditModelImmutableStep, "could not make", "root-owned"},
			what: "the immutable step's guard without its ::error line, so a chown that fails ends the step with no line naming the check nor runbook step 10 (issue #863)",
		},
		{
			name: "an immutable step that chmods with no ::error line",
			doc:  withoutTheLines(t, auditModelImmutableChmod, `            /usr/bin/sudo /usr/bin/gnuchmod -R a-w,go+rX -- "${tree}"`),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/gnuchmod -R a-w", "if !"},
			what: "the immutable step's chmod without the guard that names the check, so a chmod that fails ends the step on the tool's own stderr (issue #863)",
		},
		{
			name: "an immutable step that sets no immutable flag",
			doc:  withoutTheLines(t, auditModelImmutableChattr, ""),
			want: []string{auditModelImmutableStep, "/usr/bin/chattr +i"},
			what: "the immutable step that makes the trees root's and read-only but leaves the directories whose entries name them writable, so the session can rename or unlink the trees themselves (issue #863)",
		},
		{
			name: "an immutable step that turns the immutable flag off",
			doc:  withoutTheLines(t, auditModelImmutableChattr, strings.Replace(auditModelImmutableChattr, "/usr/bin/chattr +i", "/usr/bin/chattr -i", 1)),
			want: []string{auditModelImmutableStep, "/usr/bin/chattr +i"},
			what: "the immutable step's chattr that takes the flag off in place of setting it (issue #863)",
		},
		{
			name: "an immutable step that chatters by no absolute path",
			doc:  withoutTheLines(t, auditModelImmutableChattr, strings.Replace(auditModelImmutableChattr, "/usr/bin/chattr", "chattr", 1)),
			want: []string{auditModelImmutableStep, "/usr/bin/chattr +i"},
			what: "the immutable step's chattr resolved through PATH (issue #863)",
		},
		{
			name: "an immutable step that chatters with no ::error line",
			doc:  withoutTheLines(t, auditModelImmutableChattr, `            /usr/bin/sudo /usr/bin/chattr +i -- "${parent}"`),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/chattr +i", "if !"},
			what: "the immutable step's chattr without the guard that names the check, so a chattr that fails ends the step on the tool's own stderr and leaves the directories whose entries name the trees writable with no line saying so (issue #863)",
		},
		{
			name: "an immutable step that reads no flags",
			doc:  withoutTheLines(t, `if ! flags="$(/usr/bin/lsattr -d -- "${parent}")"; then`, `            if ! flags=""; then`),
			want: []string{auditModelImmutableStep, "/usr/bin/lsattr -d"},
			what: "the immutable step that reads no lsattr flags, so the first hosted run cannot show whether the flag was set nor whether the filesystem carries it (issue #863)",
		},
		{
			name: "an immutable step that prints no owner and mode",
			doc:  withoutTheLines(t, `echo "the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}"`, ""),
			want: []string{auditModelImmutableStep, "the immutable tree"},
			what: "the immutable step that prints neither the owner nor the mode it set, which the maintainer's first hosted run reads (issue #863)",
		},
		{
			name: "an immutable step that prints no flags",
			doc:  withoutTheLines(t, `echo "the immutable directory ${parent//[[:cntrl:]%]/?}: ${info}, flags ${flags}"`, ""),
			want: []string{auditModelImmutableStep, "the immutable directory"},
			what: "the immutable step that prints no flags for the directories it locked (issue #863)",
		},
		{
			name: "an immutable step that locks no directory above the runner root",
			doc:  withoutTheLines(t, `parents+=("${externals}" "${runner}" "${runner%/*}" "/home/runner/actions-runner")`, `          parents+=("${externals}" "${runner}" "/home/runner/actions-runner")`),
			want: []string{auditModelImmutableStep, `${runner%/*}`},
			what: "the immutable step that locks the externals directory alone, leaving the runner root's cached directory writable, so the whole version directory can be renamed out from under R (issue #863)",
		},
		{
			name: "an immutable step that locks no action directory",
			doc:  withoutTheLines(t, `parents=("/home/runner/work" "/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`, "          parents=()"),
			want: []string{auditModelImmutableStep, "upload-artifact"},
			what: "the immutable step that locks no directory whose entry names the upload action's tree, so the tree's own directory can be renamed or given a new entry by the session (issue #863)",
		},
		{
			name: "an immutable step that locks no /home/runner/work",
			doc:  withoutTheLines(t, `parents=("/home/runner/work" "/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`, `          parents=("/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`),
			want: []string{auditModelImmutableStep, "/home/runner/work"},
			what: "the immutable step that locks the action's own directories alone, leaving /home/runner/work above them the runner user's to rename: a process the session leaves behind moves the work directory aside and plants the action's tree and a node afresh, and the Worker builds the action's path from strings at run time, so the upload runs the planted code (issue #863's review round 2, finding A)",
		},
		{
			name: "an immutable step that locks no actions-runner directory",
			doc:  withoutTheLines(t, `parents+=("${externals}" "${runner}" "${runner%/*}" "/home/runner/actions-runner")`, `          parents+=("${externals}" "${runner}" "${runner%/*}")`),
			want: []string{auditModelImmutableStep, "/home/runner/actions-runner"},
			what: "the immutable step that locks the runner root's cached and version directories alone, leaving /home/runner/actions-runner the runner user's to rename: the session's leftovers move it aside and plant cached/<version>/externals of their own, which the Worker's own path derivation of the action's node finds (issue #863's review round 2, finding A)",
		},
		{
			name: "a verify step that locks no /home/runner/work",
			doc:  withoutTheVerifyLine(t, `parents=("/home/runner/work" "/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`, `          parents=("/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`),
			want: []string{auditModelVerifyStep, "/home/runner/work"},
			what: "the verify step that reads no immutable flag on /home/runner/work, so the directory whose entry names the upload action's tree can be renamed out from under it between the step that locked it and the upload (issue #863's review round 2, finding A)",
		},
		{
			name: "a verify step that locks no actions-runner directory",
			doc:  withoutTheVerifyLine(t, `parents+=("${externals}" "${runner}" "${runner%/*}" "/home/runner/actions-runner")`, `          parents+=("${externals}" "${runner}" "${runner%/*}")`),
			want: []string{auditModelVerifyStep, "/home/runner/actions-runner"},
			what: "the verify step that reads no immutable flag on /home/runner/actions-runner, so the directory whose entry names the runner's whole tree can be moved aside before the upload action runs (issue #863's review round 2, finding A)",
		},
		{
			name: "an immutable step that locks no node directory",
			doc:  withoutTheLines(t, `trees+=("${node%/bin/node}")`, ""),
			want: []string{auditModelImmutableStep, `trees+=(`, `${node%/bin/node}`},
			what: "the immutable step that takes the action's tree for the runner's nodes, whose directories the session can still write and swap a node in before the upload action runs (issue #863)",
		},
		{
			name: "an immutable step with a line of its own",
			doc: withoutTheLines(t, auditModelImmutableChown,
				auditModelImmutableChown+"\n            sudo /usr/bin/chattr +i -- \"${tree}\""),
			want: []string{auditModelImmutableStep, `chattr +i --`, `${tree}`},
			what: "the immutable step with an extra line the pin does not hold: an immutable tree's own entries can no longer be written, but its parent can, which is why the flag belongs on the parent and not on the tree (issue #863)",
		},
		{
			name: "a verify step without the owner and group check",
			doc: withoutTheVerifyLine(t, auditModelVerifyOffendersFind,
				`            if ! offenders="$(find "${tree}" \( -not -type l -perm /222 \) -printf '%u:%g %m %p\n' 2>/dev/null)"; then`),
			want: []string{auditModelVerifyStep, "-not -user root"},
			what: "the verify step that checks no owner, so a tree the session took for itself passes as the one the immutable step set (issue #863)",
		},
		{
			name: "a verify step without the write-bit check",
			doc: withoutTheVerifyLine(t, auditModelVerifyOffendersFind,
				`            if ! offenders="$(find "${tree}" \( -not -user root -o -not -group root \) -printf '%u:%g %m %p\n' 2>/dev/null)"; then`),
			want: []string{auditModelVerifyStep, "-perm /222"},
			what: "the verify step that checks no write bit, so a tree the session made writable again passes as read-only (issue #863)",
		},
		{
			name: "a verify step whose write-bit test tests a link's own mode",
			doc: withoutTheVerifyLine(t, auditModelVerifyOffendersFind,
				`            if ! offenders="$(find "${tree}" \( -not -user root -o -not -group root -o -perm /222 \) -printf '%u:%g %m %p\n' 2>/dev/null)"; then`),
			want: []string{auditModelVerifyStep, "-not -type l"},
			what: "the verify step whose mode test reads every entry's own mode, links included: find without -L reads a link's own mode, always 0777, and chmod -R a-w cannot change it, so the runner's node directory ships bin/npm, bin/npx and bin/corepack as links and every hosted run would fail the check (ADR 0040, issue #869)",
		},
		{
			name: "a verify step that echoes the offenders as find printed them",
			doc: withoutTheVerifyLine(t, auditModelVerifyOffendersEcho,
				`              echo "::error title=Audit model::the immutability check found ${offenders//"${nl}"/ } in the tree ${tree//[[:cntrl:]%]/?}, want root:root with no write bit on every entry: see runbook step 10"`),
			want: []string{auditModelVerifyStep, "${offenders//[[:cntrl:]%]/?}"},
			what: "the verify step that prints the offenders' paths with only their newlines replaced, so a path the session chose that holds a %0A GitHub un-escapes in an annotation's text breaks it over lines, and a control character starts a second workflow command (issue #863)",
		},
		{
			name: "a verify step that joins no offender line",
			doc:  withoutTheVerifyLine(t, auditModelVerifyOffendersSplit, ""),
			// The pinned line's quotes reach the refusal's %q escaped, so the case names the join by the parts a
			// quoted line still prints as they are (issue #863).
			want: []string{auditModelVerifyStep, "${offenders//", "${nl}"},
			what: "the verify step that reads no offenders' lines into one, so every offender after the first is cut from the ::error line the check prints (issue #863)",
		},
		{
			name: "a verify step that checks no tree",
			doc:  withoutTheVerifyLine(t, `for tree in "${trees[@]}"; do`, `          for tree in "${trees[@]}"; do :`),
			want: []string{auditModelVerifyStep, "for tree in"},
			what: "the verify step that checks no tree, leaving the immutability the step before the session set unchecked after it (issue #863)",
		},
		{
			name: "a verify step without the immutable flag's check",
			doc:  withoutTheVerifyLine(t, `if [ -z "${flags}" ] || [ "${flags}" = "${flags//i/}" ]; then`, `            if [ -z "${flags}" ]; then`),
			want: []string{auditModelVerifyStep, `${flags//i/}`},
			what: "the verify step that refuses an unreadable lsattr but no missing i flag, so the directories whose entries name the trees stay the session's to rename (issue #863)",
		},
		{
			name: "a verify step whose root refusal prints the recorded file's line as it stands",
			doc: mutate(t, acceptedWorkflow, auditModelVerifyBlock,
				mutate(t, auditModelVerifyBlock,
					`              echo "::error title=Audit model::the cache directory check found a directory between /opt and the externals directory below /opt/runner-cache/ under the root ${rootshown}, want no link, root's ownership and no group or world write in each: see runbook step 10"`,
					`              echo "::error title=Audit model::the cache directory check found a directory between /opt and the externals directory below /opt/runner-cache/ under the root ${recorded%%"${nl}"*}, want no link, root's ownership and no group or world write in each: see runbook step 10"`)),
			want: []string{auditModelVerifyStep, "rootshown"},
			what: "the verify step that prints the recorded root as /srv/audit/node.paths holds it in place of rootshown, its control characters and % replaced by ?: the file is the record step's own output read after the model session, so a root whose name holds a newline starts a second workflow command and one that holds a %0A breaks the annotation's text over lines (issue #882)",
		},
		{
			name: "a verify step that reads no flags",
			doc:  withoutTheVerifyLine(t, `flags="$(/usr/bin/lsattr -d -- "${parent}" 2>/dev/null)" || flags=""`, `            flags=""`),
			want: []string{auditModelVerifyStep, "/usr/bin/lsattr -d"},
			what: "the verify step that reads the immutable flag by no absolute path, or not at all (issue #863)",
		},
		{
			name: "a verify step that prints nothing it found",
			doc:  withoutTheVerifyLine(t, `echo "the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}"`, ""),
			want: []string{auditModelVerifyStep, "the immutable tree"},
			what: "the verify step that prints neither the owner nor the mode it found, so a refusal shows no value (issue #863)",
		},
		{
			name: "the immutable step's own chattr that turns the flag off",
			doc:  auditStepGainingALine(t, acceptedWorkflow, auditModelImmutableStep, auditModelChattrOff),
			want: []string{auditModelImmutableStep, "chattr -i"},
			what: "the immutable step with a chattr that turns the immutable flag off (issue #863)",
		},
		{
			name: "a chattr that turns the flag off in the sudo step after the immutable step",
			doc:  auditStepGainingALine(t, acceptedWorkflow, auditModelSudoStep, auditModelChattrOff),
			want: []string{"chattr -i"},
			what: "a line in the model job after the immutable step that turns the immutable flag off, which gives the session's leftovers the trees back before the upload runs (issue #863)",
		},
		{
			name: "a chattr that turns the flag off in the sandbox step",
			doc:  auditStepGainingALine(t, acceptedWorkflow, auditModelSandboxStep, auditModelChattrOff),
			want: []string{"chattr -i"},
			what: "a chattr that turns the immutable flag off in the step that runs the model session (issue #863)",
		},
		{
			name: "a chattr that turns the flag off in the encrypt step after the session",
			doc:  auditStepGainingALine(t, acceptedWorkflow, auditModelEncryptStep, auditModelChattrOff),
			want: []string{"chattr -i"},
			what: "a chattr that turns the immutable flag off after the model session, which no step of the job may hold (issue #863)",
		},
		{
			name: "a chmod that gives a write bit back in the sandbox step",
			doc:  auditStepGainingALine(t, acceptedWorkflow, auditModelSandboxStep, auditModelChmodOn),
			want: []string{"chmod -R u+w"},
			what: "a chmod that gives the runner user a write bit on the upload action's tree after the immutable step took it away (issue #863)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(tc.doc)), tc.want, tc.what)
		})
	}
}

// TestAuditWorkflowShipsTheImmutableUploadTreeStep holds the workflow the schedule runs to issue #863's step:
// it is in the model job, before "Record the upload action's digests" and before the step that removes the
// runner user's sudo rule; it binds the runner root to the Runner.Worker that executes it, since it runs
// before the record step whose /srv/audit/node.paths holds the root, and resolves the externals directory
// itself; it runs chown, chmod, chattr and lsattr by their absolute paths, gives the cache chain and both
// trees root:root with no group or world write, takes the group and world write bits off /opt itself, the
// directory the chain hangs from, before it locks the chain, takes every write bit and sets the immutable flag
// on the directories whose entries name the trees; and it prints, for each directory, each tree and each
// parent, the owner, the mode and the flags it set. After it, no step of the model job turns the flag off or
// gives a write bit back. The check's pins hold the step line by line; this test names the tokens the pins are
// about, so the shape is read from one run even while the pin is being rewritten.
//
// /opt is the fix issue #901 asks for: the hosted image leaves it root's and 777, which the record and verify
// steps' cache directory walk refuses, so the step takes the group and world write bits off it under the guard
// that names the check, reads it again and refuses only a /opt that is still a link, another owner's, a mode
// it cannot read as octal, or writable by group or world - the refusal that stopped run 47559443539 before the
// model session, since PR #885's step refused /opt's own write bits instead of taking them off.
func TestAuditWorkflowShipsTheImmutableUploadTreeStep(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile(filepath.FromSlash("../../../../.github/workflows/scheduled-security-audit.yml"))
	if err != nil {
		t.Fatalf("read the shipped workflow: %v, want the document the check pins (issue #863)", err)
	}

	document := string(src)
	lines := strings.Split(document, "\n")

	head := "      - name: " + auditModelImmutableStep

	at := slices.Index(lines, head)
	if at < 0 {
		t.Fatalf("the shipped workflow holds no step whose line is %q, want the model-free step between the record step and the sudo removal that makes the upload action's tree and the runner's node immutable while sudo still works (issue #863)", head)
	}

	record := slices.Index(lines, "      - name: "+auditModelRecordStep)
	sudo := slices.Index(lines, "      - name: "+auditModelSudoStep)

	if record < 0 || at < 0 || at >= record || record >= sudo {
		t.Errorf("the shipped workflow runs the immutable step at line %d, the record step at line %d and the sudo removal at line %d, want the immutable step first, then the record step, then the sudo removal: the hosted image leaves the runner's externals target below /opt/runner-cache owned by the runner's user and writable by everyone, which the record step's owner and mode checks refuse (\"the externals target /opt/runner-cache/externals: owner 1001, mode 777\"), so nothing may be recorded before the lock has made that target and the directories above it root's, and the lock needs sudo (issue #863's follow-up, amendment of 2026-12-05)", at+1, record+1, sudo+1)
	}

	code := auditWorkflowStepCode(t, document, auditModelImmutableStep)

	for _, want := range []string{
		`worker=""`,
		`pid="${PPID}"`,
		`/home/runner/actions-runner/cached/*/bin/Runner.Worker`,
		`runner="${worker%/bin/Runner.Worker}"`,
		`found no Runner.Worker among the step's ancestor processes`,
		`ancestor="/opt"`,
		`before it takes the group and world write bits off`,
		`if [ "${#cache[@]}" -ne 0 ]; then`,
		`if ! /usr/bin/sudo /usr/bin/gnuchmod go-w -- /opt; then`,
		`could not take the group and world write bits off /opt`,
		`still a link, not root's or writable by group or world`,
		`echo "the root-owned directory ${ancestor//[[:cntrl:]%]/?}: ${info}"`,
		`found no regular file at ${externals//[[:cntrl:]%]/?}/node24/bin/node`,
		`if [ -L "${tree}" ] || [ ! -d "${tree}" ]`,
		`a link or no directory`,
		`if ! /usr/bin/sudo /usr/bin/gnuchown -h root:root -- "${dir}"`,
		`if ! /usr/bin/sudo /usr/bin/gnuchmod go-w -- "${dir}"`,
		`if ! /usr/bin/sudo /usr/bin/gnuchown -R root:root -- "${tree}"`,
		`if ! /usr/bin/sudo /usr/bin/gnuchmod -R a-w,go+rX -- "${tree}"`,
		`if ! /usr/bin/sudo /usr/bin/chattr +i -- "${parent}"`,
		`could not make`,
		`could not take the group and world write bits off`,
		`could not set the i flag on`,
		`/usr/bin/lsattr -d -- "${parent}"`,
		`parents=("/home/runner/work" "/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`,
		`parents+=("${externals}" "${runner}" "${runner%/*}" "/home/runner/actions-runner")`,
		`the root-owned directory`,
		`echo "the immutable tree`,
		`echo "the immutable directory`,
	} {
		if auditLineHolding(code, want) == "" {
			t.Errorf("the immutable step's script holds no line with %q, want: the step binds the runner root to the Runner.Worker that executes it, since it runs before the record step whose node.paths holds the root, resolves the externals directory itself, gives the cache chain root:root without group or world write and then the upload action's tree and each node's directory to root:root with no write bit, sets the immutable flag on the directories whose entries name them, and prints each directory's, each tree's and each parent's owner, mode and flags, each sudo call under the guard that names the immutability check when it fails (issue #863's follow-up, amendment of 2026-12-05)", want)
		}
	}

	for i, line := range code {
		if strings.Contains(line, "/srv/audit/node.paths") {
			t.Errorf("the immutable step's line %d is %q, a read of the record step's own output: the lock runs before that step, so the file it would read is the previous run's or none at all, and the step binds the runner root to the Runner.Worker that executes it instead (issue #863's follow-up, amendment of 2026-12-05)", i+1, line)
		}
	}

	// The cache chain is locked before the trees: the record step's owner and mode checks refuse the hosted
	// image's runner-owned, world-writable target, so the step it runs after finds the chain root's and go-w
	// already (issue #863's follow-up, amendment of 2026-12-05).
	lineAt := func(text string) int {
		return slices.IndexFunc(code, func(line string) bool { return strings.Contains(line, text) })
	}

	chainChown := lineAt(`sudo /usr/bin/gnuchown -h root:root -- "${dir}"`)
	chainChmod := lineAt(`sudo /usr/bin/gnuchmod go-w -- "${dir}"`)
	treeChown := lineAt(`sudo /usr/bin/gnuchown -R root:root -- "${tree}"`)
	treeChmod := lineAt(`sudo /usr/bin/gnuchmod -R a-w,go+rX -- "${tree}"`)

	// /opt's own write bits come off before the chain that hangs from it, and /opt is read back after that
	// chmod: the hosted image leaves /opt root's and 777, so a step that refused the bits instead of taking
	// them off - PR #885's shape - stops every run on the runner before the audit, and a step that took them
	// off and never read /opt again cannot tell a chmod that failed from one that worked (issue #901).
	optChmod := lineAt(`sudo /usr/bin/gnuchmod go-w -- /opt`)
	optRecheck := lineAt(`(( 8#${amode} & 8#022 ))`)

	// The read of /opt comes before the chain too, not only after the chmod: a re-read that ran after the
	// chain's chown or chmod would attest a /opt the step had already locked the directories below, so a
	// chmod that failed is read after the run has changed the image (issue #901).
	if optChmod < 0 || optRecheck < 0 || optChmod > optRecheck || optChmod > chainChown || optChmod > chainChmod || optRecheck > chainChown || optRecheck > chainChmod {
		t.Errorf("the immutable step chmods /opt at line %d and reads it back at line %d, and runs its cache chain chown at line %d and chmod at line %d, want the chmod of /opt first, then the read of /opt, then the chain: the hosted image leaves /opt root's with mode 777, which the step takes the group and world write bits off before it locks the chain below, and a chmod that left them on is refused by the read that follows it, before the chain it hangs from is locked (issue #901)", optChmod+1, optRecheck+1, chainChown+1, chainChmod+1)
	}

	if n := strings.Count(strings.Join(code, "\n"), `(( 8#${amode} & 8#022 ))`); n != 1 {
		t.Errorf("the immutable step reads %d lines with %q, want one: the write bits are no refusal before the step's first sudo call - the hosted image's own /opt carries them - and one rule after the chmod of /opt, which refuses them still there (issue #901)", n, `(( 8#${amode} & 8#022 ))`)
	}

	if chainChown < 0 || chainChmod < 0 || treeChown < 0 || treeChmod < 0 || chainChown > treeChown || chainChmod > treeChmod {
		t.Errorf("the immutable step runs its cache chain chown at line %d and chmod at line %d and the trees' chown at line %d and chmod at line %d, want the chain first: the target and the directories above it up to /opt/runner-cache are the runner's user's and writable by everyone on the hosted image, and the step that records the digests refuses them, so the chain is root's and go-w before any tree is read (issue #863's follow-up, amendment of 2026-12-05)", chainChown+1, chainChmod+1, treeChown+1, treeChmod+1)
	}

	for _, line := range linesAfterTheModelJob(t, document, auditModelImmutableStep) {
		if strings.Contains(line, "chattr") && strings.Contains(line, "-i") {
			t.Errorf("the shipped workflow's line %q, after the immutable step, turns the immutable flag off: the trees and the directories whose entries name them stay immutable until the job ends, so a process the session left behind cannot put back what the step took away (issue #863)", strings.TrimSpace(line))
		}

		if strings.Contains(line, "chmod") && strings.Contains(line, "+w") {
			t.Errorf("the shipped workflow's line %q, after the immutable step, gives a write bit back: the session runs as the runner's user, so a tree it may write again is a tree it can swap before the upload action runs (issue #863)", strings.TrimSpace(line))
		}
	}
}

// linesAfterTheModelJob returns the workflow's lines after the step name, up to the next job: the lines that
// could undo the step, comments aside (issue #863).
func linesAfterTheModelJob(t *testing.T, document, name string) []string {
	t.Helper()

	lines := strings.Split(document, "\n")

	start := slices.Index(lines, "      - name: "+name)
	if start < 0 {
		t.Fatalf("the document holds no step whose line is %q, want the step the case scans after (issue #863)", "      - name: "+name)
	}

	end := len(lines)

	for i := start + 1; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], " ") && strings.HasSuffix(lines[i], ":") {
			end = i

			break
		}
	}

	out := make([]string, 0, end-start)

	for _, line := range lines[start+1 : end] {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}

		out = append(out, line)
	}

	return out
}

// auditStepGainingALine returns doc with line added as the last line of the step's script, before the blank
// line and the comment block the step after it starts with: a case about a command no step of the model job
// may hold after the immutable step plants it in that step (issue #863).
func auditStepGainingALine(t *testing.T, doc, step, line string) string {
	t.Helper()

	lines := strings.Split(doc, "\n")

	start := slices.Index(lines, "      - name: "+step)
	if start < 0 {
		t.Fatalf("the document holds no step whose line is %q, want the step the case plants a line in (issue #863)", "      - name: "+step)
	}

	end := len(lines)

	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "      - ") || strings.HasPrefix(lines[i], "      #") {
			end = i

			break
		}
	}

	at := end
	for at > start+1 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}

	return strings.Join(slices.Concat(lines[:at], []string{line}, lines[at:]), "\n")
}

// TestTheVerifyStepFindsWritableEntriesAndNoLink pins the offenders search itself, over a real tree (issue
// #863): find without -L reads a link's own mode, always 0777, and chmod -R a-w cannot change it, so the mode
// clause of the pinned expression leaves links out while the owner clause keeps them in - a regular file the
// step left read-only is no offender, a writable one is, and a link whose target is writable is none either.
// The expression is read from the pinned line, its owner and group tests pointed at the user and the group
// this case runs as (the step checks root's, which no case that writes its own tree can give it) and its \(
// and \) read as find's grouping words. A machine whose find is no GNU find skips the case
// (auditStepRequireGNUFind).
func TestTheVerifyStepFindsWritableEntriesAndNoLink(t *testing.T) {
	t.Parallel()

	auditStepRequireGNUFind(t)

	root := filepath.Join(t.TempDir(), "upload-artifact")
	bin := filepath.Join(root, "bin")

	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatalf("os.MkdirAll(%q) = %v, want the upload action's tree the case checks (issue #863)", bin, err)
	}

	readOnly := filepath.Join(root, "index.js")
	writable := filepath.Join(root, "kept-writable.js")
	readOnlyLink := filepath.Join(bin, "npm")
	writableLink := filepath.Join(bin, "npx")

	if err := os.WriteFile(readOnly, []byte("module.exports = 1\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) = %v, want a file the step made read-only (issue #863)", readOnly, err)
	}

	if err := os.WriteFile(writable, []byte("module.exports = 2\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) = %v, want a file the step left writable (issue #863)", writable, err)
	}

	// The runner's node directory ships bin/npm and bin/npx as links (ADR 0040, issue #869): one target is
	// read-only and one writable, so the link's own mode is what the mode clause would read.
	if err := os.Symlink("../index.js", readOnlyLink); err != nil {
		t.Fatalf("os.Symlink(%q) = %v, want the link a node's bin directory carries (issue #863)", readOnlyLink, err)
	}

	if err := os.Symlink("../kept-writable.js", writableLink); err != nil {
		t.Fatalf("os.Symlink(%q) = %v, want the link beside it (issue #863)", writableLink, err)
	}

	// The step's chmod -R a-w over the case's own tree: the read-only file it left so, the writable one it did
	// not, and the directories it made read-only (auditStepMode, which the runner tree's cases share).
	auditStepMode(t, readOnly, 0o444)
	auditStepMode(t, writable, 0o644)
	auditStepMode(t, root, 0o555)
	auditStepMode(t, bin, 0o555)

	t.Cleanup(func() {
		// The temp directory's own cleanup removes the tree, which needs the write bit back on its directories.
		auditStepMode(t, root, 0o750)
		auditStepMode(t, bin, 0o750)
	})

	for _, tc := range []struct {
		name string
		// exemption is the pinned clause read as it is pinned, links left out of the mode test; false is the
		// clause without it, which is the defect the case exists to refuse.
		exemption bool
		offenders []string
		clean     []string
	}{
		{
			name:      "the pinned clause reports the writable file alone",
			exemption: true,
			offenders: []string{writable},
			clean:     []string{readOnly, readOnlyLink, writableLink},
		},
		{
			name:      "the clause without the link exemption reports both links",
			offenders: []string{writable, readOnlyLink, writableLink},
			clean:     []string{readOnly},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			expression := auditOffendersExpression(t, auditModelVerifyOffendersFind)

			if !tc.exemption {
				at := -1

				for i := 0; i+2 < len(expression); i++ {
					if expression[i] == "-not" && expression[i+1] == "-type" && expression[i+2] == "l" {
						at = i

						break
					}
				}

				if at < 0 {
					t.Fatalf("the pinned offenders expression %q holds no -not -type l, want the clause that leaves a link's own mode out (issue #863)", strings.Join(expression, " "))
				}

				expression = slices.Concat(expression[:at], expression[at+3:])
			}

			argv := append(append([]string{root}, expression...), "-printf", "%p\n")

			out, err := exec.CommandContext(t.Context(), "/usr/bin/find", argv...).CombinedOutput()
			if err != nil {
				t.Fatalf("/usr/bin/find %q = %v, %q, want the offenders the pinned clause reports over the case's tree (issue #863)", argv, err, out)
			}

			got := strings.Fields(string(out))

			for _, path := range tc.offenders {
				if !slices.Contains(got, path) {
					t.Errorf("find %q reports %q, want %q among them: the step left it a write bit the session could use (issue #863)", strings.Join(expression, " "), got, path)
				}
			}

			for _, path := range tc.clean {
				if slices.Contains(got, path) {
					t.Errorf("find %q reports %q, want it left out: the step made it read-only, or it is a link, whose own mode is always 0777 and which chmod -R a-w cannot change (ADR 0040, issue #869)", strings.Join(expression, " "), path)
				}
			}
		})
	}
}

// auditOffendersExpression returns the words of the offenders search the pinned line runs over "${tree}", its
// owner and group tests pointed at the user and the group this case runs as and its \( and \) read as find's
// grouping words: the step checks root's ownership, which no case that writes its own tree can give it (issue
// #863).
func auditOffendersExpression(t *testing.T, line string) []string {
	t.Helper()

	const (
		open   = `find "${tree}" `
		leaves = ` -printf `
	)

	from := strings.Index(line, open)
	if from < 0 {
		t.Fatalf("the pinned offenders line %q holds no find of \"${tree}\", want the search the step runs over the tree (issue #863)", line)
	}

	to := strings.Index(line[from+len(open):], leaves)
	if to < 0 {
		t.Fatalf("the pinned offenders line %q holds no -printf after its find, want the search's end (issue #863)", line)
	}

	expr := line[from+len(open) : from+len(open)+to]
	expr = strings.ReplaceAll(expr, `\(`, "(")
	expr = strings.ReplaceAll(expr, `\)`, ")")
	expr = strings.ReplaceAll(expr, " -user root", " -user "+strconv.Itoa(os.Getuid()))
	expr = strings.ReplaceAll(expr, " -group root", " -group "+strconv.Itoa(os.Getgid()))

	return strings.Fields(expr)
}

// TestTheImmutableStepLocksTheUploadActionTreeAndEachNodesDirectory runs the shipped immutable step's script
// over the runner tree (issue #863's review round 2, finding B): the step is pinned as text by
// check.AuditWorkflow and again by the consts of this file, so a wrong derivation of one of its paths - a
// directory locked and verified that is not the one the upload action's tree or a node's directory hangs
// from - would pass both. The case reads back the exact argv of every chown, chmod, chattr and lsattr the
// step made: in the cache layout, the externals target and every directory above it up to and including
// /opt/runner-cache, given to root:root without group or world write before the trees (issue #863's
// follow-up, amendment of 2026-12-05); the trees it gave to root:root with no write bit, in order; and the
// directories whose entries name them, for one node and for two, behind R/externals a real directory, behind
// the runner's own self-update link R/externals -> R/externals.<version> (issue #867) and behind the image's
// cache directory (issue #869).
func TestTheImmutableStepLocksTheUploadActionTreeAndEachNodesDirectory(t *testing.T) {
	t.Parallel()

	// The three layouts of R/externals the hosted image is known to leave, each returning the directory the
	// nodes are really in: a real directory, the runner's own self-update link to R/externals.<version>
	// (issue #867), and the image's link into its own cache directory (issue #869).
	realExternals := func(_ *testing.T, tree *auditRunnerTree) string {
		return filepath.Join(tree.runner, "externals")
	}
	runnerLink := func(t *testing.T, tree *auditRunnerTree) string {
		t.Helper()

		target := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)

		return auditStepExternalsLink(t, tree, target, target)
	}
	cacheLink := func(t *testing.T, tree *auditRunnerTree) string {
		t.Helper()

		return auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
	}
	// extracted wraps one layout with the runner root at actions-runner/extracted, the other layout GitHub's
	// hosted provisioning may leave (issue #1097).
	extracted := func(layout func(t *testing.T, tree *auditRunnerTree) string) func(t *testing.T, tree *auditRunnerTree) string {
		return func(t *testing.T, tree *auditRunnerTree) string {
			t.Helper()

			auditStepExtractedRunner(t, tree)

			return layout(t, tree)
		}
	}

	for _, tc := range []struct {
		name   string
		layout func(t *testing.T, tree *auditRunnerTree) string
		// kept are the nodes the case leaves under that directory: the trees the step locks follow the
		// directories the externals directory holds, so one node and two are two shapes.
		kept []string
		// chain is whether the layout puts the externals directory below the runner image's own cache
		// directory, whose chain the step gives to root:root without group or world write before the trees
		// (issue #863's follow-up, amendment of 2026-12-05).
		chain bool
		// writableOpt is whether the case's /opt starts 0777, the mode the hosted image leaves it, and the stub
		// applies the step's chmod go-w as a real chmod does: /opt is then 755 when the step reads it back, and
		// the mode it attests is the one the step made, not the one the case planted (issue #901).
		writableOpt bool
	}{
		{
			name:   "one node behind R/externals",
			layout: realExternals,
			kept:   []string{"node24"},
		},
		{
			name:   "two nodes behind R/externals",
			layout: realExternals,
			kept:   []string{"node20", "node24"},
		},
		{
			name:   "two nodes behind the runner's externals link",
			layout: runnerLink,
			kept:   []string{"node20", "node24"},
		},
		{
			name:   "two nodes behind the image's cache link",
			layout: cacheLink,
			kept:   []string{"node20", "node24"},
			chain:  true,
		},
		{
			name:   "one node behind R/externals of the extracted runner",
			layout: extracted(realExternals),
			kept:   []string{"node24"},
		},
		{
			name:   "two nodes behind the extracted runner's externals link",
			layout: extracted(runnerLink),
			kept:   []string{"node20", "node24"},
		},
		{
			name:   "two nodes behind the image's cache link from the extracted runner",
			layout: extracted(cacheLink),
			kept:   []string{"node20", "node24"},
			chain:  true,
		},
		{
			// The layout of the hosted image, whose /opt the runner's user may write: the step takes the group
			// and world write bits off it and then reads it back, so the run that refused 47559443539 passes and
			// attests the mode it made (issue #901).
			name:        "two nodes behind the image's cache link and a /opt its group and the world may write",
			layout:      cacheLink,
			kept:        []string{"node20", "node24"},
			chain:       true,
			writableOpt: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)

			dir := tc.layout(t, tree)
			auditImmutableKeepNodes(t, dir, tc.kept)

			record := tree.stepCode(t, auditModelRecordStep)

			auditStepRequireRunnerCacheSeams(t, auditModelRecordStep, record)

			if out, err := tree.run(t, record); err != nil {
				t.Fatalf("the record step over the tree of %s failed: %v, output %q: the immutable step reads the runner root and the nodes it records, and this case runs the immutable step over the tree the record step accepted (issue #863)", tc.name, err, out)
			}

			nodes := make([]string, 0, len(tc.kept))

			for _, node := range tc.kept {
				nodes = append(nodes, filepath.Join(dir, node, "bin", "node"))
			}

			tree.requireNodePaths(t, nodes)

			// /opt is loosened after the record step, which refuses the cached image's group- and world-writable
			// directories on the way down to the target, and before the immutable step, which takes the bits off
			// it and attests it: that is the 777 -> 755 transition the hosted image's own /opt draws (issue #901).
			if tc.writableOpt {
				auditImmutableWritableOpt(t, tree)
			}

			calls, out, err := auditImmutableRunStubbed(t, tree)
			if err != nil {
				t.Fatalf("the immutable step over %s failed: %v, output %q: it gives the upload action's tree and each node's directory to root:root with no write bit and sets the immutable flag on the directories whose entries name them (issue #863)", tc.name, err, out)
			}

			want := auditImmutableCalls(t, tree, auditImmutableNodePaths(t, tree), tc.chain)

			if diff := cmp.Diff(want, calls); diff != "" {
				t.Errorf("the calls the immutable step made over %s differ from the ones issue #863 asks for (-want +got):\n%s\nthe step locks the externals target and the directories above it up to /opt/runner-cache in the cache layout, then gives the upload action's tree and each node's directory to root:root with no write bit, and then sets the immutable flag on the directories whose entries name them and reads the flags back after each: /home/runner/work, its _actions, actions and upload-artifact, the externals directory the nodes are recorded under, the runner root, its cached directory and /home/runner/actions-runner (issue #863's review round 2, findings A and B, and its follow-up, amendment of 2026-12-05)", tc.name, diff)
			}

			// The step attests the directory it locked with the mode it found: a /opt the hosted image leaves 777
			// is 755 after the step's chmod, and the run's log is what the next hosted run reads (issue #901).
			if tc.writableOpt {
				opt := filepath.Dir(tree.cache)
				attested := auditLineHolding(strings.Split(out, "\n"), "the root-owned directory "+opt+": ")

				if attested == "" {
					t.Errorf("the immutable step over %s printed no %q line, output %q: the step attests the directory it took the group and world write bits off, so a run's log holds the owner and the mode /opt was left with (issue #901)", tc.name, "the root-owned directory "+opt+": ", out)
				} else if !strings.Contains(attested, "mode 755") {
					t.Errorf("the immutable step over %s attests %q, want the /opt its chmod left with mode 755: the hosted image leaves /opt root's and 777, the step takes the group and world write bits off it, reads it back and prints what it found, so a run that took them off and one that did not are two logs (issue #901)", tc.name, attested)
				}
			}
		})
	}
}

// TestTheImmutableStepRefusesAnExternalsDirectoryThatHoldsNoNode pins the immutable step's refusal of a tree
// whose nodes it cannot find (issue #863's follow-up, amendment of 2026-12-05): the nodes are every
// node*/bin/node under the externals directory the step resolved itself, and an externals directory that
// holds none leaves the glob the trees are read with naming a path no file has, which the step validates
// before it changes anything. The step refuses it before any sudo call - a run that fails leaves the trees
// as it found them - with one ::error line naming the immutability check, the path that is no regular file
// and runbook step 10, rather than locking the upload action's tree alone and letting the upload action run
// on a node the session could still write (issue #863's review round 2, finding B).
func TestTheImmutableStepRefusesAnExternalsDirectoryThatHoldsNoNode(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)

	for _, node := range []string{"node20", "node20_alpine", "node24", "node24_alpine"} {
		auditStepRemove(t, filepath.Join(tree.runner, "externals", node))
	}

	calls, out, err := auditImmutableRunStubbed(t, tree)
	if err == nil {
		t.Fatalf("the immutable step over an externals directory that holds no node passed, want its refusal: the glob its trees are read with names no regular file, so the step must stop rather than leave the upload action's node the session's to write (issue #863's follow-up, amendment of 2026-12-05)")
	}

	lines := auditStepCommandLines(out)

	if len(lines) != 1 {
		t.Fatalf("the immutable step's refusal holds the :: lines %q, want exactly one: one ::error title=Audit model:: line that names the immutability check and runbook step 10 (issue #863)", lines)
	}

	for _, want := range []string{"::error title=Audit model::", "the immutability check", "no regular file"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("the immutable step's refusal line %q holds no %q, want it: the node loop validates every tree before the step changes anything, so the path the glob names that is no regular file is the line the maintainer reads (issue #863's review round 2, finding B)", lines[0], want)
		}
	}

	if !strings.HasSuffix(lines[0], "see runbook step 10") {
		t.Errorf("the immutable step's refusal line %q ends no %q, want it: the runbook step the maintainer recovers from ends every refusal the step prints (issue #863)", lines[0], "see runbook step 10")
	}

	if len(calls) != 0 {
		t.Errorf("the immutable step made the calls %q over an externals directory that holds no node, want none: it validates every tree first and refuses before it locks anything, so a run that fails leaves the trees as it found them (issue #863's review round 2, finding B)", calls)
	}
}

// TestTheImmutableStepRefusesAPathItCannotLock pins the immutable step's own binding, resolution and the
// layouts it refuses (issue #863's follow-up, amendment of 2026-12-05, and its review round 2's findings L1,
// 3 and N1): since it runs before the record step, whose /srv/audit/node.paths is that step's own output, it
// binds the runner root to the Runner.Worker that executes it and resolves R/externals itself, and it refuses
// - one ::error line naming the immutability check and runbook step 10, before any chown - a step no
// Runner.Worker runs, a worker whose path a link moved, an externals link that resolves to neither
// R/externals.<version> nor a directory below /opt/runner-cache/, and every layout the record step would
// refuse although readlink -f resolves it: an externals link that reaches its target through a second link
// (the record step's direct != target), a node* directory under externals that is itself a link, a
// node*/bin/node that is no regular file, and the upload action's tree behind a link. A lock that accepted
// one of those would chown and chmod a tree the run then fails on, i.e. it would change the layout of a run
// that records nothing. Each case asserts that no call follows the refusal: a run that fails leaves the
// trees as it found them.
func TestTheImmutableStepRefusesAPathItCannotLock(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// build puts the case's layout in place before the step runs.
		build func(t *testing.T, tree *auditRunnerTree)
		// framed runs the step below more live frames of the shell than the tree's walk climbs, as a step
		// no Runner.Worker runs under, like the record and the verify step's case (issue #853).
		framed bool
		// opt is whether the case rests on the step's rule for the directory the image's cache hangs from,
		// /opt: the tree's rewrite puts the test's own uid in place of the uid 0 that rule compares the owner
		// with, so the case requires the rule's own comparison (auditStepCacheOwnerSeam) in the step's script
		// (issue #863's review round 3, audit finding A2).
		opt bool
		// chmodsOpt is whether the case's /opt carries the group and world write bits when the step reaches its
		// locking part: the step chmods /opt there, and this is the one case the stub keeps from applying the
		// mode, so the /opt the case loosened is still 777 when the step reads it back, which is the one call a
		// case may make before its refusal - every other case has the stub take the bits off, as a real chmod
		// does (issue #901).
		chmodsOpt bool
		// failsOptChmod is whether the case's stub makes the step's chmod of /opt exit 1, as a real chmod does
		// on a file system that mounts the directory read-only or on a directory an operator made immutable: the
		// step's own guard names the check and ends the step before it locks one directory of the cache chain,
		// so the one call the case makes is the chmod that failed (issue #901's review round 2).
		failsOptChmod bool
		want          []string
	}{
		{
			name:   "a step no Runner.Worker runs",
			framed: true,
			want:   []string{"found no Runner.Worker among the step's ancestor processes"},
		},
		{
			name: "the Runner.Worker behind a link on its path",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				// /proc/<pid>/exe is already the worker's real path, so the link shows as a worker elsewhere,
				// the branch a link at actions-runner, cached or the version directory draws.
				drift := auditTreeDrift{kind: auditDriftLink, at: "{cached}"}

				drift.apply(t, tree)
			},
			want: []string{"found the step's Runner.Worker at", "one directory below cached"},
		},
		{
			name: "an externals link to a directory outside the runner and its cache",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				outside := filepath.Join(filepath.Dir(tree.root), "outside")

				auditStepExternalsLink(t, tree, outside, outside)
			},
			want: []string{"found the externals link", "want a directory, itself no link"},
		},
		{
			// A chained externals link: R/externals names ./x, and R/x names the image's cache directory.
			// readlink -f resolves both links, so the lock step's rule sees a directory below
			// /opt/runner-cache/ and would accept it, and the record step's rule refuses it afterwards by the
			// link's own text (direct != target): the lock must refuse the layout the record step refuses
			// before it gives the cache chain to root (issue #863's audit finding L1, review finding 3 and
			// audit finding N1).
			name: "an externals link that reaches its target through a second link",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				dir := auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
				externals := filepath.Join(tree.runner, "externals")

				auditStepRemove(t, externals)
				auditStepSymlink(t, externals, "./x")
				auditStepSymlink(t, filepath.Join(tree.runner, "x"), dir)
			},
			want: []string{"the immutability check"},
		},
		{
			// The record step's node link walk refuses a node* directory that is a link, since the node's
			// PREFIX and with it node's third global folder move out of the path the step read: the lock must
			// refuse it too, rather than chown and chmod the link (issue #863's audit finding L1).
			name: "a node directory that is itself a link",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				outside := filepath.Join(filepath.Dir(tree.root), "linked-node")

				auditStepFile(t, filepath.Join(outside, "bin", "node"), auditStepNodeCanary+"\n")
				auditStepSymlink(t, filepath.Join(tree.runner, "externals", "node22"), outside)
			},
			want: []string{"the immutability check"},
		},
		{
			// The record step digests a node only as a regular file that is its own real path, so a
			// node*/bin/node that is no file is a layout it refuses: the lock must refuse it before it locks
			// the directory the glob names (issue #863's audit finding L1).
			name: "a node that is no regular file",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepDir(t, filepath.Join(tree.runner, "externals", "node22", "bin", "node"))
			},
			want: []string{"the immutability check"},
		},
		{
			// The upload action's tree behind a link: the record step's tree check refuses a link in the
			// action's tree, and a chmod -R on a link as its argument walks the link's target, so the lock
			// must refuse the link before it chowns anything (issue #863's audit finding L1).
			name: "the upload action's tree behind a link",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				action := filepath.Join(tree.root, "work", "_actions", "actions", "upload-artifact")
				moved := filepath.Join(filepath.Dir(tree.root), "moved-upload-artifact")

				if err := os.Rename(action, moved); err != nil {
					t.Fatalf("os.Rename(%q, %q) = %v, want the upload action's tree where a link to it can stand (issue #863)", action, moved, err)
				}

				auditStepSymlink(t, action, moved)
			},
			want: []string{"the immutability check"},
		},
		{
			// The record step refuses a tree it cannot read, so a lock that chowned and chmodded the trees
			// around a missing upload action would change a layout the run then fails on: the tree loop's own
			// directory test refuses it before any sudo call (issue #863's review round 3, audit finding A2).
			name: "the upload action's tree missing",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRemove(t, filepath.Join(tree.root, "work", "_actions", "actions", "upload-artifact"))
			},
			want: []string{"the immutability check"},
		},
		{
			// The record step refuses a node set that misses node24, the node the upload action runs on: the
			// lock must refuse it too, rather than give the chain and the trees to root and let the record step
			// refuse the layout afterwards (issue #863's review round 3, audit finding A2).
			name: "an externals directory whose nodes miss node24",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditImmutableKeepNodes(t, filepath.Join(tree.runner, "externals"), []string{"node20"})
			},
			want: []string{"the immutability check"},
		},
		{
			// The image's cache directory hangs from /opt, and a /opt its group or the world may write is one a
			// process of the runner's user can swap under the chain the step locks: the step takes the bits off
			// itself - the hosted image's own /opt is 777 - and then reads /opt back and refuses the bits still
			// there, before it locks the chain that hangs from it, since this case's stub, unlike every other,
			// leaves the mode the chmod names unapplied (issue #863's review round 3, audit finding A2, issue #901).
			name: "a /opt its group and the world may write, which the step's chmod leaves writable",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
				auditStepWritableDir(t, filepath.Dir(tree.cache))
			},
			opt:       true,
			chmodsOpt: true,
			want:      []string{"still a link, not root's or writable by group or world"},
		},
		{
			// The hosted image's /opt is root's and 777, and the step takes the group and world write bits off it
			// itself: a chmod that fails - a file system that mounts the directory read-only, or an immutable
			// flag an operator set on it - must end the step on its own ::error line, naming the check, before it
			// gives one directory of the cache chain to root and locks it (issue #901's review round 2).
			name: "a /opt whose group and world write bits the step's chmod cannot take off",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
				auditImmutableWritableOpt(t, tree)
			},
			failsOptChmod: true,
			want:          []string{"could not take the group and world write bits off"},
		},
		{
			// /opt must be root's, as the record and verify steps require: the case makes the directory's owner
			// read as another user's by pointing the rule's own comparison at the next uid (tree.cacheOwner), the
			// way the record step's rows about a cache directory another user owns do, since no directory of the
			// tree is root's (issue #869's review finding 3, issue #863's review round 3, audit finding A2).
			name: "a /opt another user owns",
			build: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))

				tree.cacheOwner = strconv.Itoa(os.Getuid() + 1)
			},
			opt:  true,
			want: []string{"the immutability check"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)

			if tc.build != nil {
				tc.build(t, tree)
			}

			after := ""
			if tc.failsOptChmod {
				after = "if [ \"${tool}\" = \"/usr/bin/gnuchmod\" ] && [ \"${2:-}\" = \"go-w\" ] && [ \"${last}\" = '" + filepath.Dir(tree.cache) + "' ]; then\n" +
					"  exit 1\n" +
					"fi\n"
			}

			code, log := auditImmutableStubWith(t, tree, after, !tc.chmodsOpt && !tc.failsOptChmod)

			var (
				out string
				err error
			)

			if tc.framed {
				tree.requireFramedAncestry(t)

				out, err = tree.runFramed(t, code)
			} else {
				out, err = tree.run(t, code)
			}

			calls := auditImmutableCallsMade(t, log)

			want := tc.want

			if tc.failsOptChmod {
				// The guard's ::error line names the directory the step could not change, which the tree's rewrite
				// makes its own stand-in for /opt, so the case names the tree's directory and the colon after it,
				// and requires it beside the check's own words: the check's words alone would let a line that names
				// another directory pass, and the failure's line is the one the maintainer recovers from (issue
				// #901's review).
				want = slices.Concat(want, []string{"off " + filepath.Dir(tree.cache) + ":"})

				requireOneRefusalLineHoldingEvery(t, "the immutable step", out, err, want)
			} else {
				requireOneRefusalLine(t, "the immutable step", out, err, want)
			}

			var wantCalls []string
			if tc.chmodsOpt || tc.failsOptChmod {
				wantCalls = []string{"/usr/bin/gnuchmod go-w -- " + filepath.Dir(tree.cache)}
			}

			if diff := cmp.Diff(wantCalls, calls); diff != "" {
				t.Errorf("the calls the immutable step made over %s differ from the ones it makes up to its refusal (-want +got):\n%s\nit refuses before it locks anything, but for the chmod of /opt of a case whose /opt still carries the group and world write bits - a real chmod takes them off - or of the case whose chmod of /opt fails, whose guard ends the step before the chain's first directory, so a run that fails leaves /opt's chain and the trees as it found them (issue #863, issue #901)", tc.name, diff)
			}

			if tc.opt {
				auditImmutableRequireTheOptOwnerSeam(t, code)
			}
		})
	}
}

// TestTheImmutableStepRefusesWorkerPathsOutsideTheTwoLayoutsAndLinksOnTheExtractedPath pins issue #1097 in
// the immutable step: only the cached <version> worker and the literal actions-runner/extracted/bin/Runner.Worker
// bind a root, every other worker path and a link at the extracted root or at actions-runner are refused with
// both accepted places named, and no chown, chmod or chattr call follows.
func TestTheImmutableStepRefusesWorkerPathsOutsideTheTwoLayoutsAndLinksOnTheExtractedPath(t *testing.T) {
	t.Parallel()

	for _, path := range auditRefusedWorkerPaths {
		t.Run("the immutable step refuses "+path, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)
			auditStepExtractedRunner(t, tree)

			at := tree.expand(path)
			drift := auditTreeDrift{kind: auditDriftWorkerMoved, at: path, worker: path}
			drift.apply(t, tree)

			code, log := auditImmutableStubWith(t, tree, "", true)

			out, err := tree.runAs(t, at, code, auditStepLimit)
			if strings.HasSuffix(path, "/bin/Runner.Worker") {
				requireOneRefusalLineHoldingEvery(t, "the immutable step", out, err, []string{
					"the immutability check found the step's Runner.Worker at",
					auditTwoWorkerPlaces(tree),
				})
			} else {
				requireOneRefusalLineHoldingEvery(t, "the immutable step", out, err, []string{
					"the immutability check found no Runner.Worker among the step's ancestor processes",
				})
			}

			if calls := auditImmutableCallsMade(t, log); len(calls) != 0 {
				t.Errorf("the immutable step made the calls %q over the refused worker path %q, want none: it refuses the worker before any sudo call (issue #1097)", calls, path)
			}
		})
	}

	for _, at := range []string{"{R}", "{actions-runner}"} {
		t.Run("the immutable step refuses a link at "+at, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)
			auditStepExtractedRunner(t, tree)

			drift := auditTreeDrift{kind: auditDriftLink, at: at}
			drift.apply(t, tree)

			code, log := auditImmutableStubWith(t, tree, "", true)

			out, err := tree.run(t, code)
			requireOneRefusalLineHoldingEvery(t, "the immutable step", out, err, []string{
				"the immutability check found the step's Runner.Worker at",
				auditTwoWorkerPlaces(tree),
			})

			if calls := auditImmutableCallsMade(t, log); len(calls) != 0 {
				t.Errorf("the immutable step made the calls %q over the link at %s, want none: it refuses the worker before any sudo call (issue #1097)", calls, at)
			}
		})
	}
}

// auditImmutableRequireTheOptOwnerSeam fails unless the lock step's /opt rule compares the owner it read with
// the rule's own `"${aowner}" != 0` (auditStepCacheOwnerSeam), the literal the tree's rewrite puts the test's
// own uid in place of, since no directory the tree holds is root's, and that a case about a /opt another user
// owns points at the next uid: a rule that spells a comparison of its own, or reads its values into variables
// of its own, compares the test's uid with the uid 0 the workflow hard-codes and refuses every case of the
// step, including the ones its layout passes (issue #863's review round 3, audit finding A2).
func auditImmutableRequireTheOptOwnerSeam(t *testing.T, code []string) {
	t.Helper()

	if !strings.Contains(strings.Join(code, "\n"), auditStepCacheOwnerSeam) {
		t.Fatalf("the immutable step's script holds no line with %q, the comparison its /opt rule must read the directory with: the tree's rewrite puts its own uid in place of the 0 (auditStepCacheOwnerSeam, as the record and verify steps' ancestor walk has it), and a case about a /opt another user owns points that comparison at the next uid, which no other spelling lets it do (issue #863's review round 3, audit finding A2)", auditStepCacheOwnerSeam)
	}
}

// auditStepWritableDir makes path a directory the group and the world may write, as a hosted image that leaves
// /opt 0777 leaves it, and puts its mode back when the case ends: the case is a read-only one, so the
// directory's mode is the only thing it changes, and nothing of the tree outlives it with a loosened mode
// (issue #863's review round 3, audit finding A2).
func auditStepWritableDir(t *testing.T, path string) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("os.Stat(%q) = %v, want the directory the case loosens (issue #863's review round 3)", path, err)
	}

	//nolint:gosec // G302: the directory stands in for the hosted image's /opt that its group and the world may write, the layout the case refuses, and its own mode is put back when the case ends
	if err := os.Chmod(path, 0o777); err != nil {
		t.Fatalf("os.Chmod(%q, 0777) = %v, want the directory the group and the world may write (issue #863's review round 3)", path, err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(path, info.Mode().Perm()); err != nil {
			t.Errorf("os.Chmod(%q, %04o) = %v, want the directory's mode back, so no loosened directory outlives the case (issue #863's review round 3)", path, info.Mode().Perm(), err)
		}
	})
}

// auditImmutableWritableOpt starts the tree's stand-in for /opt at 0777, the mode the hosted image leaves the
// directory the cache chain hangs from, and puts the owner's write bit back when the case ends: the immutable
// step's chmod go-w takes the group and world write bits off it, which the stub applies as a real chmod does
// (auditImmutableStubWith), so the step reads 755 back and attests it, the 777 -> 755 transition issue #901
// is about. A directory a failed run left 0555 is one no later run of the suite can clean up, so the cleanup
// gives the owner u+rwx rather than the mode the case found (issue #901).
func auditImmutableWritableOpt(t *testing.T, tree *auditRunnerTree) {
	t.Helper()

	opt := filepath.Dir(tree.cache)

	//nolint:gosec // G302: the directory stands in for the hosted image's /opt that its group and the world may write, the layout the case locks, and its own mode is put back when the case ends
	if err := os.Chmod(opt, 0o777); err != nil {
		t.Fatalf("os.Chmod(%q, 0777) = %v, want the directory the group and the world may write, as the hosted image leaves /opt (issue #901)", opt, err)
	}

	t.Cleanup(func() {
		//nolint:gosec // G302: the owner needs u+rwx on the directory it stands the hosted image's /opt in, or the test's own temp directory cannot be removed
		if err := os.Chmod(opt, 0o700); err != nil {
			t.Errorf("os.Chmod(%q, 0700) = %v, want the owner's write bit back on the directory the step's chmod may have left without one, so the test's temp directory can be removed (issue #901)", opt, err)
		}
	})
}

// TestTheImmutableStepRefusesACacheDirectorySwappedForALink pins the re-read issue #863's review finding 4
// asks for: after the chown and the chmod of each directory of the cache chain, the step reads the directory
// again and refuses one that is no longer a directory or has become a link. chown and chmod dereference
// their argument, so a directory swapped for a link between the step's no-link guard and the call makes the
// tool act on the link's target while the step's own line names the directory: the run would attest to
// something that did not happen, and the record step's owner and mode checks would read a tree nothing
// locked. No case can win that race from outside the step, so the stub stands in for it: it swaps the
// directory for a link to the case's own directory when the step chmods it, after the chown and the chmod
// have run on the real directory, and the step's next lines must refuse, before it locks the chain's next
// directory or a tree.
func TestTheImmutableStepRefusesACacheDirectorySwappedForALink(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)

	dir := auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
	swapped := filepath.Join(filepath.Dir(tree.root), "swapped-externals")

	after := "if [ \"${tool}\" = \"/usr/bin/gnuchmod\" ] && [ \"${last}\" = '" + dir + "' ]; then\n" +
		"  /bin/mv -- '" + dir + "' '" + swapped + "'\n" +
		"  /bin/ln -s -- '" + swapped + "' '" + dir + "'\n" +
		"fi\n"

	code, log := auditImmutableStubWith(t, tree, after, true)

	out, err := tree.run(t, code)

	calls := auditImmutableCallsMade(t, log)

	requireOneRefusalLine(t, "the immutable step", out, err, []string{"the immutability check"})

	want := []string{
		"/usr/bin/gnuchmod go-w -- " + filepath.Dir(tree.cache),
		"/usr/bin/gnuchown -h root:root -- " + dir,
		"/usr/bin/gnuchmod go-w -- " + dir,
	}

	if diff := cmp.Diff(want, calls); diff != "" {
		t.Errorf("the calls the immutable step made over a cache directory the case swapped for a link while it chmodded it differ from the ones it makes up to its refusal (-want +got):\n%s\nit takes the group and world write bits off /opt first, gives the directory to root without following a link of its name, takes the group and world write bits off, reads the directory again, and refuses the link it finds where its directory was, before it locks the chain's next directory or a tree (issue #863's review finding 4, issue #901)", diff)
	}
}

// auditImmutableRunStubbed runs the shipped immutable step over the tree and returns the argv of every sudo
// call and every lsattr read it made, in the order it made them, with its output (issue #863's review round
// 2, finding B). The step runs as the workflow ships it but for the seams the test puts in place of its own
// words: the /usr/bin/sudo its calls start with (issue #1071), and the absolute /usr/bin/lsattr its flags read names, both
// pointed at one stub (auditImmutableStub). The case therefore needs no root and no filesystem that carries
// the immutable flag, and the workflow keeps sudo and the tools' absolute paths as they ship. The tree's own
// rewrite then puts its directories in place of /home/runner, /srv/audit and /opt/runner-cache.
func auditImmutableRunStubbed(t *testing.T, tree *auditRunnerTree) ([]string, string, error) {
	t.Helper()

	code, log := auditImmutableStub(t, tree)

	out, err := tree.run(t, code)

	return auditImmutableCallsMade(t, log), out, err
}

// auditImmutableStub writes the stub the immutable step's sudo calls and its lsattr read run and the log it
// appends the argv of every call to, and returns the step's script with those calls pointed at the stub,
// with the log's path (issue #863's follow-up). The stub is a fake of the tools, not a call counter: it
// prints the flags line lsattr prints, it applies the step's chmod go-w to the tree's own /opt as a real
// chmod does, so the 777 the hosted image leaves there is 755 after the step's call, and it fails a chown or
// a chmod of a path that does not exist, as the tools do, so a case whose tree answers the glob the step
// locks the nodes with with no path at all draws the step's own guard rather than a call the real tool would
// have refused.
func auditImmutableStub(t *testing.T, tree *auditRunnerTree) ([]string, string) {
	t.Helper()

	return auditImmutableStubWith(t, tree, "", true)
}

// auditImmutableStubWith is auditImmutableStub with after run by the stub after it has logged a call, with
// tool, the tool the step ran by its absolute path, and last, the call's last argument, in its shell: a case
// that changes the tree between two of the step's calls, which no run of the step's own lines can be timed to
// (issue #863's review finding 4). applyOpt is whether the stub applies the step's chmod go-w to the tree's
// own /opt, as a real chmod does: every case takes the mode, but the one about a chmod that left the group and
// world write bits on /opt - a real chmod takes them off, so a stub that applied them would leave the step no
// /opt to refuse (issue #901).
func auditImmutableStubWith(t *testing.T, tree *auditRunnerTree, after string, applyOpt bool) ([]string, string) {
	t.Helper()

	log := filepath.Join(tree.scripts, "immutable-calls.log")
	stub := filepath.Join(tree.scripts, "immutable-exec")
	opt := filepath.Dir(tree.cache)

	auditStepFile(t, log, "")

	script := "#!/usr/bin/bash\n" +
		"printf '%s\\n' \"$*\" >> '" + log + "'\n" +
		"tool=\"${1:-}\"\n" +
		"last=\"${@: -1}\"\n" +
		after

	if applyOpt {
		auditStepRequireTool(t, "/usr/bin/gnuchmod")

		script += "if [ \"${tool}\" = \"/usr/bin/gnuchmod\" ] && [ \"${2:-}\" = \"go-w\" ] && [ \"${last}\" = '" + opt + "' ]; then\n" +
			"  /usr/bin/gnuchmod go-w -- '" + opt + "' || exit 1\n" +
			"fi\n"
	}

	auditStepFile(t, stub, script+
		"if [ \"${tool}\" = \"/usr/bin/lsattr\" ]; then printf -- '----i---------e-------\\n'; exit 0; fi\n"+
		"if [ \"${tool}\" = \"/usr/bin/gnuchown\" ] || [ \"${tool}\" = \"/usr/bin/gnuchmod\" ]; then\n"+
		"  [ -e \"${last}\" ] || exit 1\n"+
		"fi\n"+
		"exit 0\n")

	//nolint:gosec // G302: the stub stands in for sudo and for the lsattr read, which the step's own script execs
	if err := os.Chmod(stub, 0o700); err != nil {
		t.Fatalf("os.Chmod(%q, 0700) = %v, want the stub the immutable step's sudo calls and its lsattr read run (issue #863)", stub, err)
	}

	code := tree.stepCode(t, auditModelImmutableStep)

	for i, line := range code {
		line = strings.ReplaceAll(line, "/usr/bin/sudo ", stub+" ")

		code[i] = strings.ReplaceAll(line, "/usr/bin/lsattr", stub+" /usr/bin/lsattr")
	}

	return code, log
}

// auditImmutableCallsMade returns the argv the stub logged, in the order the step made the calls.
func auditImmutableCallsMade(t *testing.T, log string) []string {
	t.Helper()

	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("read the stub's log %q: %v, want the argv of every call the immutable step made (issue #863)", log, err)
	}

	var calls []string

	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line != "" {
			calls = append(calls, line)
		}
	}

	return calls
}

// auditImmutableNodePaths returns the lines /srv/audit/node.paths records: the runner root on the first line,
// each node's path after it, as the immutable step reads them back (issue #863).
func auditImmutableNodePaths(t *testing.T, tree *auditRunnerTree) []string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(tree.audit, "node.paths"))
	if err != nil {
		t.Fatalf("read node.paths: %v, want the runner root and the node paths the immutable step reads (issue #863)", err)
	}

	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// auditImmutableCalls returns the argv of every call the immutable step makes over recorded, the lines
// /srv/audit/node.paths holds (issue #863): in the cache layout, one chmod taking the group and world write
// bits off /opt, the directory the chain hangs from (issue #901), then one chown and one chmod per directory of
// the externals target's cache chain, the target and every directory above it up to and including
// /opt/runner-cache, the chown taking the directory itself and never what a link of its name may point at
// (chown -h, issue #863's audit finding L1); then one chown and one chmod per tree - the upload action's,
// then each node's directory in the recorded order - the chmod taking the write bits off and leaving group
// and world able to read and to search, so a tree the image left its owner's alone does not become one the
// record and verify steps cannot read (chmod -R a-w,go+rX, its review finding 5); and then one chattr and one
// lsattr per directory whose entry names a tree: /home/runner/work and the action's own three directories
// below it, the externals directory the nodes are recorded under, the runner root, and then the directory
// between the runner root and /home/runner/actions-runner when there is one: in the cache layout R sits under
// cached/<version>, so cached is named and then /home/runner/actions-runner, while in the extracted layout R
// sits directly under /home/runner/actions-runner, its parent, which is named once (issue #863's follow-up,
// amendment of 2026-12-05; issue #1097).
func auditImmutableCalls(t *testing.T, tree *auditRunnerTree, recorded []string, chain bool) []string {
	t.Helper()

	if len(recorded) < 2 {
		t.Fatalf("node.paths records %q, want the runner root on its first line and each node's path after it (issue #863)", recorded)
	}

	work := filepath.Join(tree.root, "work")
	action := filepath.Join(work, "_actions", "actions", "upload-artifact")
	externals := filepath.Dir(strings.TrimSuffix(recorded[1], "/bin/node"))

	trees := []string{action}

	for _, node := range recorded[1:] {
		trees = append(trees, strings.TrimSuffix(node, "/bin/node"))
	}

	var calls []string

	if chain {
		// /opt itself first: the hosted image leaves it root's and 777, the one directory of the chain that is
		// no longer the runner's, and the step takes the group and world write bits off it before the chain
		// below it, then reads it back (issue #901).
		calls = append(calls, "/usr/bin/gnuchmod go-w -- "+filepath.Dir(tree.cache))

		for _, dir := range []string{externals, tree.cache} {
			calls = append(calls,
				"/usr/bin/gnuchown -h root:root -- "+dir,
				"/usr/bin/gnuchmod go-w -- "+dir)
		}
	}

	for _, locked := range trees {
		calls = append(calls,
			"/usr/bin/gnuchown -R root:root -- "+locked,
			"/usr/bin/gnuchmod -R a-w,go+rX -- "+locked)
	}

	parents := []string{
		work,
		filepath.Join(work, "_actions"),
		filepath.Join(work, "_actions", "actions"),
		action,
		externals,
		tree.runner,
	}
	// The cached layout locks R's parent too, its cached directory; the extracted layout's R sits directly under
	// /home/runner/actions-runner, so that directory is named once, no duplicate entry (issue #1097).
	if parent := filepath.Dir(tree.runner); parent != filepath.Join(tree.root, "actions-runner") {
		parents = append(parents, parent)
	}
	parents = append(parents, filepath.Join(tree.root, "actions-runner"))

	for _, parent := range parents {
		calls = append(calls,
			"/usr/bin/chattr +i -- "+parent,
			"/usr/bin/lsattr -d -- "+parent)
	}

	return calls
}

// auditImmutableKeepNodes removes every node but kept from the externals directory dir, so the case's
// node.paths holds the nodes it kept and no other (issue #863).
func auditImmutableKeepNodes(t *testing.T, dir string, kept []string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("os.ReadDir(%q) = %v, want the nodes the case's externals directory holds (issue #863)", dir, err)
	}

	for _, entry := range entries {
		if slices.Contains(kept, entry.Name()) {
			continue
		}

		auditStepRemove(t, filepath.Join(dir, entry.Name()))
	}
}

// TestAuditWorkflowRefusesTheRecordStepBeforeTheLock pins the order issue #863's follow-up asks of the model
// job: the step that makes the upload action's tree and the runner's node root's, read-only and immutable runs
// before "Record the upload action's digests". The hosted image keeps the runner's externals directory in its
// own cache, /opt/runner-cache/externals, owned by the runner's user and writable by everyone, which the
// record step's owner and mode checks refuse ("the externals target /opt/runner-cache/externals: owner 1001,
// mode 777"), so a job that records the digests first fails every hosted run and nothing tells the maintainer
// what the lock would have made pass. The accepted shape holds the lock first; the case puts it back after
// the record step, the order the workflow shipped in PR #885, and the check must name the step that runs out
// of order.
func TestAuditWorkflowRefusesTheRecordStepBeforeTheLock(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))
	lock := auditStepBlock(t, acceptedWorkflow, "      - name: "+auditModelImmutableStep)
	record := auditStepBlock(t, acceptedWorkflow, "      - name: "+auditModelRecordStep)

	if strings.Index(acceptedWorkflow, lock) > strings.Index(acceptedWorkflow, record) {
		t.Fatalf("the accepted shape %s runs the lock step %q after the record step %q, want it before: the record step refuses the hosted image's runner-owned, world-writable externals target, so nothing may be recorded before the lock has run (issue #863)",
			auditWorkflowFixture, auditModelImmutableStep, auditModelRecordStep)
	}

	accepted := check.AuditWorkflow([]byte(acceptedWorkflow))

	if len(accepted) != 0 {
		t.Fatalf("the accepted shape %s draws %d messages, want none (%q is the first): a case about the order of the lock and the record step rests on the checker's pin of the wanted shape, so it cannot decide the order while the check refuses that shape for another reason (issue #863)",
			auditWorkflowFixture, len(accepted), accepted[0])
	}

	doc := mutate(t, mutate(t, acceptedWorkflow, lock, ""), record, record+lock)

	auditRequireNewRefusalOf(t, accepted, check.AuditWorkflow([]byte(doc)),
		[]string{auditModelImmutableStep, "want it before"},
		"the model job that records the upload action's digests before it makes the trees root's, read-only and immutable: the hosted image leaves the externals target the record step checks owned by the runner's user and writable by everyone, so the record step fails every hosted run until the lock has run (issue #863)")
}

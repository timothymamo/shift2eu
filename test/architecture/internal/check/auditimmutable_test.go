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
	"        timeout-minutes: 5\n" +
	"        run: |\n" +
	auditModelImmutableScript

// auditModelImmutableChown, auditModelImmutableChmod and auditModelImmutableChattr are the new step's three
// sudo calls, each under the guard that names the check when it fails (issue #863): under set -e alone a bare
// call ends the step on the tool's own line and with the tool's stderr, so nothing tells the maintainer that
// the runbook's step 10 is what the run failed on, and the runbook's "immutability check" title is where the
// next hosted run looks first. The chown and the chmod name the tree, and the chattr the directory, whose
// control characters and % are replaced by ?, so a name holding a newline cannot start a second workflow
// command.
const (
	auditModelImmutableChown = `            if ! sudo /usr/bin/chown -R root:root -- "${tree}"; then
              echo "::error title=Audit model::the immutability check could not make ${tree//[[:cntrl:]%]/?} root-owned: see runbook step 10"
              exit 1
            fi`
	auditModelImmutableChmod = `            if ! sudo /usr/bin/chmod -R a-w -- "${tree}"; then
              echo "::error title=Audit model::the immutability check could not make ${tree//[[:cntrl:]%]/?} read-only: see runbook step 10"
              exit 1
            fi`
	auditModelImmutableChattr = `            if ! sudo /usr/bin/chattr +i -- "${parent}"; then
              echo "::error title=Audit model::the immutability check could not set the i flag on ${parent//[[:cntrl:]%]/?}: see runbook step 10"
              exit 1
            fi`
)

// auditModelImmutableScript is the new step's script, line by line (issue #863): the runner root and every
// node path the record step installed, read back from /srv/audit/node.paths, never re-resolved; the upload
// action's tree the record step digests and each node's directory, chowned to root:root and made read-only;
// the directories whose entries name those trees, made immutable; and, for each tree and each directory, one
// plain line with the owner, the mode and the flags it was given, so a failure of the first hosted run is
// read from one log. chown, chmod, chattr and lsattr are run by their absolute paths, as the job's other
// tools are, and each of the three sudo calls is a guard of its own, so its failure ends the step on the
// immutability check's line and never on the tool's.
const auditModelImmutableScript = "          set -euo pipefail\n" +
	"          nl=$'\\n'\n" +
	"          recorded=\"$(cat /srv/audit/node.paths)\" || { echo \"::error title=Audit model::the immutability check could not read /srv/audit/node.paths, the paths the record step resolved: see runbook step 10\"; exit 1; }\n" +
	"          runner=\"${recorded%%\"${nl}\"*}\"\n" +
	"          if [ -z \"${runner}\" ] || [ \"${runner}\" = \"${recorded}\" ]; then\n" +
	"            echo \"::error title=Audit model::the immutability check found no node on the lines /srv/audit/node.paths records, want the runner root on its first line and each node after it: see runbook step 10\"\n" +
	"            exit 1\n" +
	"          fi\n" +
	"          trees=(\"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          while read -r node; do\n" +
	"            trees+=(\"${node%/bin/node}\")\n" +
	"          done <<< \"${recorded#*\"${nl}\"}\"\n" +
	"          parents=(\"/home/runner/work\" \"/home/runner/work/_actions\" \"/home/runner/work/_actions/actions\" \"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          externals=\"${trees[1]%/*}\"\n" +
	"          parents+=(\"${externals}\" \"${runner}\" \"${runner%/*}\" \"/home/runner/actions-runner\")\n" +
	"          for tree in \"${trees[@]}\"; do\n" +
	auditModelImmutableChown + "\n" +
	auditModelImmutableChmod + "\n" +
	"            info=\"$(stat -c 'owner %u (%U), mode %a (%A)' -- \"${tree}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}\"\n" +
	"          done\n" +
	"          for parent in \"${parents[@]}\"; do\n" +
	auditModelImmutableChattr + "\n" +
	"            if ! flags=\"$(/usr/bin/lsattr -d -- \"${parent}\")\"; then\n" +
	"              echo \"::error title=Audit model::the immutability check could not read the flags of ${parent//[[:cntrl:]%]/?}: see runbook step 10\"\n" +
	"              exit 1\n" +
	"            fi\n" +
	"            flags=\"${flags%%[[:space:]]*}\"\n" +
	"            info=\"$(stat -c 'owner %u (%U), mode %a (%A)' -- \"${parent}\")\" || info=\"owner and mode unreadable\"\n" +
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
	"            info=\"$(stat -c 'owner %u (%U), mode %a (%A)' -- \"${tree}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}\"\n" +
	"          done\n" +
	"          parents=(\"/home/runner/work\" \"/home/runner/work/_actions\" \"/home/runner/work/_actions/actions\" \"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          parents+=(\"${externals}\" \"${runner}\" \"${runner%/*}\" \"/home/runner/actions-runner\")\n" +
	"          for parent in \"${parents[@]}\"; do\n" +
	"            flags=\"$(/usr/bin/lsattr -d -- \"${parent}\" 2>/dev/null)\" || flags=\"\"\n" +
	"            flags=\"${flags%%[[:space:]]*}\"\n" +
	"            info=\"$(stat -c 'owner %u (%U), mode %a (%A)' -- \"${parent}\" 2>/dev/null)\" || info=\"owner and mode unreadable\"\n" +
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
			name: "an immutable step that reads no recorded path",
			doc:  withoutTheLines(t, `recorded="$(cat /srv/audit/node.paths)" || {`, `          recorded="" || { echo "::error title=Audit model::the immutability check could not read /srv/audit/node.paths: see runbook step 10"; exit 1; }`),
			want: []string{auditModelImmutableStep, "/srv/audit/node.paths"},
			what: "the immutable step that reads no runner root and no node from /srv/audit/node.paths, so it resolves the paths itself: a second resolution is a second rule to hold (issue #863)",
		},
		{
			name: "an immutable step that gives nothing to root",
			doc:  withoutTheLines(t, auditModelImmutableChown, ""),
			want: []string{auditModelImmutableStep, "/usr/bin/chown -R root:root"},
			what: "the immutable step that leaves the trees the runner user's, so the session can replace every file the digests cover (issue #863)",
		},
		{
			name: "an immutable step that removes no write bit",
			doc:  withoutTheLines(t, auditModelImmutableChmod, strings.Replace(auditModelImmutableChmod, "chmod -R a-w", "chmod -R a+rX", 1)),
			want: []string{auditModelImmutableStep, "chmod -R a-w"},
			what: "the immutable step that leaves the trees writable by the user the session runs as (issue #863)",
		},
		{
			name: "an immutable step whose chmod keeps the user's write bit",
			doc:  withoutTheLines(t, auditModelImmutableChmod, strings.Replace(auditModelImmutableChmod, "chmod -R a-w", "chmod -R a-w,u+w", 1)),
			want: []string{auditModelImmutableStep, "chmod -R a-w"},
			what: "the immutable step that gives the user's write bit straight back, so a file of the tree stays the session's to replace (issue #863)",
		},
		{
			name: "an immutable step that chowns through no sudo",
			doc:  withoutTheLines(t, auditModelImmutableChown, strings.Replace(auditModelImmutableChown, "sudo /usr/bin/chown", "/usr/bin/chown", 1)),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/chown -R root:root"},
			what: "the immutable step's chown without sudo, which the runner's user cannot run: it fails the step on chown's own line rather than naming the check (issue #863)",
		},
		{
			name: "an immutable step that chowns by no absolute path",
			doc:  withoutTheLines(t, auditModelImmutableChown, strings.Replace(auditModelImmutableChown, "/usr/bin/chown", "chown", 1)),
			want: []string{auditModelImmutableStep, "/usr/bin/chown -R root:root"},
			what: "the immutable step's chown resolved through PATH, a word the runner's user can put ahead of /usr/bin's (issue #863)",
		},
		{
			name: "an immutable step that chowns with no ::error line",
			doc:  withoutTheLines(t, auditModelImmutableChown, `            sudo /usr/bin/chown -R root:root -- "${tree}"`),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/chown -R root:root", "if !"},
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
			doc:  withoutTheLines(t, auditModelImmutableChmod, `            sudo /usr/bin/chmod -R a-w -- "${tree}"`),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/chmod -R a-w", "if !"},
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
			doc:  withoutTheLines(t, auditModelImmutableChattr, `            sudo /usr/bin/chattr +i -- "${parent}"`),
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
// it is in the model job, between the record step and the step that removes the runner user's sudo rule; it
// reads the runner root and the nodes the record step resolved rather than resolving them a second time; it
// runs chown, chmod, chattr and lsattr by their absolute paths, gives both trees to root:root, takes every
// write bit and sets the immutable flag on the directories whose entries name the trees; and it prints, for
// each tree and each directory, the owner, the mode and the flags it set. After it, no step of the model job
// turns the flag off or gives a write bit back. The check's pins hold the step line by line; this test names
// the tokens the pins are about, so the shape is read from one run even while the pin is being rewritten.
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

	if record < 0 || record >= at || at >= sudo {
		t.Errorf("the shipped workflow runs the immutable step at line %d, the record step at line %d and the sudo removal at line %d, want the record step first, then the immutable step, then the sudo removal: the immutable step reads the paths the record step resolved and needs sudo (issue #863)", at+1, record+1, sudo+1)
	}

	code := auditWorkflowStepCode(t, document, auditModelImmutableStep)

	for _, want := range []string{
		`recorded="$(cat /srv/audit/node.paths)"`,
		`if ! sudo /usr/bin/chown -R root:root -- "${tree}"`,
		`if ! sudo /usr/bin/chmod -R a-w -- "${tree}"`,
		`if ! sudo /usr/bin/chattr +i -- "${parent}"`,
		`could not make`,
		`could not set the i flag on`,
		`/usr/bin/lsattr -d -- "${parent}"`,
		`parents=("/home/runner/work" "/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`,
		`parents+=("${externals}" "${runner}" "${runner%/*}" "/home/runner/actions-runner")`,
		`echo "the immutable tree`,
		`echo "the immutable directory`,
	} {
		if auditLineHolding(code, want) == "" {
			t.Errorf("the immutable step's script holds no line with %q, want: the step reads the runner root and the nodes the record step resolved, gives the upload action's tree and each node's directory to root:root with no write bit, sets the immutable flag on the directories whose entries name them, and prints each tree's and each directory's owner, mode and flags, each of the three sudo calls under the guard that names the immutability check when it fails (issue #863)", want)
		}
	}

	for i, line := range code {
		if strings.Contains(line, "Runner.Worker") || strings.Contains(line, "/proc/") {
			t.Errorf("the immutable step's line %d is %q, a second resolution of the runner root: the record step already binds the root to the Runner.Worker that executes it and resolves the externals link, so this step reads the paths /srv/audit/node.paths records, and a second resolution is a second rule to hold (issue #863)", i+1, line)
		}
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
// step made: the trees it gave to root:root with no write bit, in order, and the directories whose entries
// name them, for one node and for two, behind R/externals a real directory, behind the runner's own
// self-update link R/externals -> R/externals.<version> (issue #867) and behind the image's cache directory
// (issue #869).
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

	for _, tc := range []struct {
		name   string
		layout func(t *testing.T, tree *auditRunnerTree) string
		// kept are the nodes the case leaves under that directory: the trees the step locks follow the lines
		// node.paths records, so one node and two are two shapes.
		kept []string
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

			calls, out, err := auditImmutableRunStubbed(t, tree)
			if err != nil {
				t.Fatalf("the immutable step over %s failed: %v, output %q: it gives the upload action's tree and each node's directory to root:root with no write bit and sets the immutable flag on the directories whose entries name them (issue #863)", tc.name, err, out)
			}

			want := auditImmutableCalls(t, tree, auditImmutableNodePaths(t, tree))

			if diff := cmp.Diff(want, calls); diff != "" {
				t.Errorf("the calls the immutable step made over %s differ from the ones issue #863 asks for (-want +got):\n%s\nthe step gives the upload action's tree and each node's directory, in the order node.paths records them, to root:root with no write bit, and then sets the immutable flag on the directories whose entries name them and reads the flags back after each: /home/runner/work, its _actions, actions and upload-artifact, the externals directory the nodes are recorded under, the runner root, its cached directory and /home/runner/actions-runner (issue #863's review round 2, findings A and B)", tc.name, diff)
			}
		})
	}
}

// TestTheImmutableStepRefusesANodePathsThatHoldsNoNode pins the immutable step's first refusal (issue #863):
// node.paths that holds the runner root alone names no node, so the step locks nothing at all and names the
// file and runbook step 10, rather than locking the upload action's tree alone and leaving every node's
// directory the session's to write before the upload action runs on one of them.
func TestTheImmutableStepRefusesANodePathsThatHoldsNoNode(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)

	auditStepFile(t, filepath.Join(tree.audit, "node.paths"), tree.runner+"\n")

	calls, out, err := auditImmutableRunStubbed(t, tree)
	if err == nil {
		t.Fatalf("the immutable step over node.paths holding the runner root %q alone passed, want its refusal: the file names no node, so the step has no node's directory to lock and must refuse rather than lock the upload action's tree alone (issue #863)", tree.runner)
	}

	lines := auditStepCommandLines(out)

	if len(lines) != 1 {
		t.Fatalf("the immutable step's refusal holds the :: lines %q, want exactly one: one ::error title=Audit model:: line that names the check, the file it found no node on and runbook step 10 (issue #863)", lines)
	}

	for _, want := range []string{"::error title=Audit model::", "found no node on the lines " + filepath.Join(tree.audit, "node.paths") + " records", "see runbook step 10"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("the immutable step's refusal line %q holds no %q, want it: the step names the check, the file it read no node from and the runbook step the maintainer recovers from (issue #863)", lines[0], want)
		}
	}

	if len(calls) != 0 {
		t.Errorf("the immutable step made the calls %q over a node.paths that holds no node, want none: it refuses before it locks anything, so a run that fails locks no directory of the tree (issue #863)", calls)
	}
}

// auditImmutableRunStubbed runs the shipped immutable step over the tree and returns the argv of every sudo
// call and every lsattr read it made, in the order it made them, with its output (issue #863's review round
// 2, finding B). The step runs as the workflow ships it but for the two seams the test puts in place of its
// own words: the bare sudo its three calls start with, and the absolute /usr/bin/lsattr its flags read names,
// both pointed at one stub that appends its argv to a log and prints the flags line lsattr prints. The case
// therefore needs no root and no filesystem that carries the immutable flag, and the workflow keeps sudo and
// the tools' absolute paths as they ship. The tree's own rewrite then puts its directories in place of
// /home/runner, /srv/audit and /opt/runner-cache.
func auditImmutableRunStubbed(t *testing.T, tree *auditRunnerTree) ([]string, string, error) {
	t.Helper()

	log := filepath.Join(tree.scripts, "immutable-calls.log")
	stub := filepath.Join(tree.scripts, "immutable-exec")

	auditStepFile(t, log, "")

	auditStepFile(t, stub, "#!/usr/bin/bash\n"+
		"printf '%s\\n' \"$*\" >> '"+log+"'\n"+
		"if [ \"${1:-}\" = \"/usr/bin/lsattr\" ]; then printf -- '----i---------e-------\\n'; fi\n")

	//nolint:gosec // G302: the stub stands in for sudo and for the lsattr read, which the step's own script execs
	if err := os.Chmod(stub, 0o700); err != nil {
		t.Fatalf("os.Chmod(%q, 0700) = %v, want the stub the immutable step's sudo calls and its lsattr read run (issue #863)", stub, err)
	}

	code := tree.stepCode(t, auditModelImmutableStep)

	for i, line := range code {
		line = strings.ReplaceAll(line, "sudo ", stub+" ")

		code[i] = strings.ReplaceAll(line, "/usr/bin/lsattr", stub+" /usr/bin/lsattr")
	}

	out, err := tree.run(t, code)

	data, readErr := os.ReadFile(log)
	if readErr != nil {
		t.Fatalf("read the stub's log %q: %v, want the argv of every call the immutable step made (issue #863)", log, readErr)
	}

	var calls []string

	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line != "" {
			calls = append(calls, line)
		}
	}

	return calls, out, err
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
// /srv/audit/node.paths holds (issue #863): one chown and one chmod per tree - the upload action's, then each
// node's directory in the recorded order - and then one chattr and one lsattr per directory whose entry names
// a tree: /home/runner/work and the action's own three directories below it, the externals directory the
// nodes are recorded under, the runner root, its cached directory and /home/runner/actions-runner.
func auditImmutableCalls(t *testing.T, tree *auditRunnerTree, recorded []string) []string {
	t.Helper()

	if len(recorded) < 2 {
		t.Fatalf("node.paths records %q, want the runner root on its first line and each node's path after it (issue #863)", recorded)
	}

	work := filepath.Join(tree.root, "work")
	action := filepath.Join(work, "_actions", "actions", "upload-artifact")

	trees := []string{action}

	for _, node := range recorded[1:] {
		trees = append(trees, strings.TrimSuffix(node, "/bin/node"))
	}

	var calls []string

	for _, locked := range trees {
		calls = append(calls,
			"/usr/bin/chown -R root:root -- "+locked,
			"/usr/bin/chmod -R a-w -- "+locked)
	}

	parents := []string{
		work,
		filepath.Join(work, "_actions"),
		filepath.Join(work, "_actions", "actions"),
		action,
		filepath.Dir(strings.TrimSuffix(recorded[1], "/bin/node")),
		tree.runner,
		filepath.Dir(tree.runner),
		filepath.Join(tree.root, "actions-runner"),
	}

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

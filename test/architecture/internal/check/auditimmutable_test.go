package check_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// This file holds issue #863: the window between the verify step and the upload, in which a process the model
// session left behind could still replace a file of the upload action's tree or of the runner's
// externals/node*, is closed by a new model-free step. It runs after "Record the upload action's digests" and
// before "Stop Docker and remove the runner user's sudo rule", while sudo still works: it reads the runner
// root and the nodes the record step resolved into /srv/audit/node.paths, makes the upload action's tree and
// each node's directory root's (chown -R root:root) and read-only (chmod -R a-w), and makes the directories
// whose entries name them immutable (chattr +i), so nothing can be renamed, unlinked or given a new entry
// under them either. The verify step then also checks the owner, the mode and the immutable flag, and refuses
// any difference before the upload action's code runs (issue #853, item 11; ADR 0040).
//
// The step's lines are pinned, as the record and the verify step's are: every line of its script must be the
// pinned line at its place, and a line changed, dropped or added is refused. The step re-resolves nothing:
// the record step already bound the runner root to the Runner.Worker that executes it and resolved the
// externals link, so this step reads the paths it recorded rather than walking /proc or reading links of its
// own (a second resolution is a second rule to hold).

// auditModelImmutableStep is the model job's new step, between the record step and the step that removes the
// runner user's sudo rule (issue #863).
const auditModelImmutableStep = "Make the upload action's tree and the runner's node immutable"

// auditModelImmutableBlock is the new step, whole, as the accepted shape writes it: its head, its
// timeout-minutes and its script, line by line.
const auditModelImmutableBlock = "      - name: " + auditModelImmutableStep + "\n" +
	"        timeout-minutes: 5\n" +
	"        run: |\n" +
	auditModelImmutableScript

// auditModelImmutableScript is the new step's script, line by line (issue #863): the runner root and every
// node path the record step installed, read back from /srv/audit/node.paths, never re-resolved; the upload
// action's tree the record step digests and each node's directory, chowned to root:root and made read-only;
// the directories whose entries name those trees, made immutable; and, for each tree and each directory, one
// plain line with the owner, the mode and the flags it was given, so a failure of the first hosted run is
// read from one log. chown, chmod, chattr and lsattr are run by their absolute paths, as the job's other
// tools are.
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
	"          parents=(\"/home/runner/work/_actions\" \"/home/runner/work/_actions/actions\" \"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          externals=\"${trees[1]%/*}\"\n" +
	"          parents+=(\"${externals}\" \"${runner}\" \"${runner%/*}\")\n" +
	"          for tree in \"${trees[@]}\"; do\n" +
	"            sudo /usr/bin/chown -R root:root -- \"${tree}\"\n" +
	"            sudo /usr/bin/chmod -R a-w -- \"${tree}\"\n" +
	"            info=\"$(stat -c 'owner %u (%U), mode %a (%A)' -- \"${tree}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}\"\n" +
	"          done\n" +
	"          for parent in \"${parents[@]}\"; do\n" +
	"            sudo /usr/bin/chattr +i -- \"${parent}\"\n" +
	"            if ! flags=\"$(/usr/bin/lsattr -d -- \"${parent}\")\"; then\n" +
	"              echo \"::error title=Audit model::the immutability check could not read the flags of ${parent//[[:cntrl:]%]/?}: see runbook step 10\"\n" +
	"              exit 1\n" +
	"            fi\n" +
	"            flags=\"${flags%%[[:space:]]*}\"\n" +
	"            info=\"$(stat -c 'owner %u (%U), mode %a (%A)' -- \"${parent}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable directory ${parent//[[:cntrl:]%]/?}: ${info}, flags ${flags}\"\n" +
	"          done\n"

// auditModelVerifyImmutableChecks is the verify step's immutability checks, whole, as the accepted shape
// writes them (issue #863): every entry of the upload action's tree and of each node's directory is root:root
// with no write bit, and each directory whose entry names those trees carries the immutable flag the step
// before the session set. Each tree and each directory is printed with what the step found, and any
// difference is one ::error line that names it and fails the step before the upload action's code runs.
const auditModelVerifyImmutableChecks = "          trees=(\"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          for node in \"${nodes[@]}\"; do\n" +
	"            trees+=(\"${node%/bin/node}\")\n" +
	"          done\n" +
	"          for tree in \"${trees[@]}\"; do\n" +
	"            if ! offenders=\"$(find \"${tree}\" \\( -not -user root -o -not -group root -o -perm /222 \\) -printf '%u:%g %m %p\\n' 2>/dev/null)\"; then\n" +
	"              echo \"::error title=Audit model::the immutability check could not read the tree ${tree//[[:cntrl:]%]/?}: see runbook step 10\"\n" +
	"              exit 1\n" +
	"            fi\n" +
	"            if [ -n \"${offenders}\" ]; then\n" +
	"              echo \"::error title=Audit model::the immutability check found ${offenders//\"${nl}\"/ } in the tree ${tree//[[:cntrl:]%]/?}, want root:root with no write bit on every entry: see runbook step 10\"\n" +
	"              exit 1\n" +
	"            fi\n" +
	"            info=\"$(stat -c 'owner %u (%U), mode %a (%A)' -- \"${tree}\")\" || info=\"owner and mode unreadable\"\n" +
	"            echo \"the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}\"\n" +
	"          done\n" +
	"          parents=(\"/home/runner/work/_actions\" \"/home/runner/work/_actions/actions\" \"/home/runner/work/_actions/actions/upload-artifact\")\n" +
	"          parents+=(\"${externals}\" \"${runner}\" \"${runner%/*}\")\n" +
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
// step exists, after the record step and before the step that removes the runner user's sudo rule, and the
// verify step carries the immutability checks. The step's script and the verify step's checks are pinned line
// by line by check.AuditWorkflow, so the shape below is the one the audit's workflow takes, and every case of
// TestAuditWorkflowPinsTheImmutableUploadTreeStep mutates it.
func TestAuditWorkflowAcceptsTheImmutableUploadTreeStep(t *testing.T) {
	t.Parallel()

	acceptedWorkflow := string(auditWorkflowFixtureBytes(t))

	if got := check.AuditWorkflow([]byte(acceptedWorkflow)); len(got) != 0 {
		t.Errorf("AuditWorkflow(%s) = %q, want no message: the fixture holds the immutable step between the record step and the sudo removal, and the verify step's immutability checks, the shape issue #863 asks for (ADR 0040, issue #853 item 11)", auditWorkflowFixture, got)
	}

	lines := strings.Split(acceptedWorkflow, "\n")

	record := slices.Index(lines, "      - name: "+auditModelRecordStep)
	immutable := slices.Index(lines, "      - name: "+auditModelImmutableStep)
	sudo := slices.Index(lines, "      - name: "+auditModelSudoStep)

	if record < 0 || immutable < 0 || sudo < 0 {
		t.Fatalf("the accepted shape %s holds the record step at line %d, the immutable step at line %d and the sudo removal at line %d, want all three, in that order: the immutable step reads what the record step resolved, and it runs while sudo still works (issue #863)", auditWorkflowFixture, record+1, immutable+1, sudo+1)
	}

	if record >= immutable || immutable >= sudo {
		t.Errorf("the accepted shape %s runs the immutable step at line %d, after the record step at line %d and before the sudo removal at line %d: it must run between them, since it reads the paths the record step resolved and needs sudo (issue #863)", auditWorkflowFixture, immutable+1, record+1, sudo+1)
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

	// withoutTheLine returns the accepted workflow with the immutable step's pinned line pinned - found by its
	// text, its indentation aside - replaced by line, or removed from the step's block when line is "": the
	// step's block is the anchor, so the case cannot rewrite another step's line of the same words.
	withoutTheLine := func(t *testing.T, pinned, line string) string {
		t.Helper()

		block := strings.Split(strings.TrimSuffix(auditModelImmutableBlock, "\n"), "\n")

		at := slices.IndexFunc(block, func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), strings.TrimSpace(pinned)) })
		if at < 0 {
			t.Fatalf("the pinned immutable step holds no line %q, want the line the case rewrites (issue #863)", pinned)
		}

		var replacement []string
		if line != "" {
			replacement = []string{line}
		}

		mutated := strings.Join(slices.Concat(block[:at], replacement, block[at+1:]), "\n") + "\n"

		return mutate(t, acceptedWorkflow, auditModelImmutableBlock, mutated)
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
			name: "the immutable step before the record step",
			doc: mutate(t, mutate(t, acceptedWorkflow, auditModelImmutableBlock, ""),
				"      - name: "+auditModelRecordStep+"\n", auditModelImmutableBlock+"      - name: "+auditModelRecordStep+"\n"),
			want: []string{auditModelRecordStep, "want it before"},
			what: "the immutable step before the record step, where /srv/audit/node.paths holds no runner root and no node yet, so the step reads the paths the session must not write from a file the record step never wrote (issue #863)",
		},
		{
			name: "an immutable step that reads no recorded path",
			doc:  withoutTheLine(t, `recorded="$(cat /srv/audit/node.paths)" || {`, `          recorded="" || { echo "::error title=Audit model::the immutability check could not read /srv/audit/node.paths: see runbook step 10"; exit 1; }`),
			want: []string{auditModelImmutableStep, "/srv/audit/node.paths"},
			what: "the immutable step that reads no runner root and no node from /srv/audit/node.paths, so it resolves the paths itself: a second resolution is a second rule to hold (issue #863)",
		},
		{
			name: "an immutable step that gives nothing to root",
			doc:  withoutTheLine(t, `sudo /usr/bin/chown -R root:root -- "${tree}"`, ""),
			want: []string{auditModelImmutableStep, "/usr/bin/chown -R root:root"},
			what: "the immutable step that leaves the trees the runner user's, so the session can replace every file the digests cover (issue #863)",
		},
		{
			name: "an immutable step that removes no write bit",
			doc:  withoutTheLine(t, `sudo /usr/bin/chmod -R a-w -- "${tree}"`, `            sudo /usr/bin/chmod -R a+rX -- "${tree}"`),
			want: []string{auditModelImmutableStep, "chmod -R a-w"},
			what: "the immutable step that leaves the trees writable by the user the session runs as (issue #863)",
		},
		{
			name: "an immutable step whose chmod keeps the user's write bit",
			doc:  withoutTheLine(t, `sudo /usr/bin/chmod -R a-w -- "${tree}"`, `            sudo /usr/bin/chmod -R a-w,u+w -- "${tree}"`),
			want: []string{auditModelImmutableStep, "chmod -R a-w"},
			what: "the immutable step that gives the user's write bit straight back, so a file of the tree stays the session's to replace (issue #863)",
		},
		{
			name: "an immutable step that chowns through no sudo",
			doc:  withoutTheLine(t, `sudo /usr/bin/chown -R root:root -- "${tree}"`, `            /usr/bin/chown -R root:root -- "${tree}"`),
			want: []string{auditModelImmutableStep, "sudo /usr/bin/chown -R root:root"},
			what: "the immutable step's chown without sudo, which the runner's user cannot run: it fails the step on chown's own line rather than naming the check (issue #863)",
		},
		{
			name: "an immutable step that chowns by no absolute path",
			doc:  withoutTheLine(t, `sudo /usr/bin/chown -R root:root -- "${tree}"`, `            sudo chown -R root:root -- "${tree}"`),
			want: []string{auditModelImmutableStep, "/usr/bin/chown -R root:root"},
			what: "the immutable step's chown resolved through PATH, a word the runner's user can put ahead of /usr/bin's (issue #863)",
		},
		{
			name: "an immutable step that sets no immutable flag",
			doc:  withoutTheLine(t, `sudo /usr/bin/chattr +i -- "${parent}"`, ""),
			want: []string{auditModelImmutableStep, "/usr/bin/chattr +i"},
			what: "the immutable step that makes the trees root's and read-only but leaves the directories whose entries name them writable, so the session can rename or unlink the trees themselves (issue #863)",
		},
		{
			name: "an immutable step that turns the immutable flag off",
			doc:  withoutTheLine(t, `sudo /usr/bin/chattr +i -- "${parent}"`, `            sudo /usr/bin/chattr -i -- "${parent}"`),
			want: []string{auditModelImmutableStep, "/usr/bin/chattr +i"},
			what: "the immutable step's chattr that takes the flag off in place of setting it (issue #863)",
		},
		{
			name: "an immutable step that chatters by no absolute path",
			doc:  withoutTheLine(t, `sudo /usr/bin/chattr +i -- "${parent}"`, `            sudo chattr +i -- "${parent}"`),
			want: []string{auditModelImmutableStep, "/usr/bin/chattr +i"},
			what: "the immutable step's chattr resolved through PATH (issue #863)",
		},
		{
			name: "an immutable step that reads no flags",
			doc:  withoutTheLine(t, `if ! flags="$(/usr/bin/lsattr -d -- "${parent}")"; then`, `            if ! flags=""; then`),
			want: []string{auditModelImmutableStep, "/usr/bin/lsattr -d"},
			what: "the immutable step that reads no lsattr flags, so the first hosted run cannot show whether the flag was set nor whether the filesystem carries it (issue #863)",
		},
		{
			name: "an immutable step that prints no owner and mode",
			doc:  withoutTheLine(t, `echo "the immutable tree ${tree//[[:cntrl:]%]/?}: ${info}"`, ""),
			want: []string{auditModelImmutableStep, "the immutable tree"},
			what: "the immutable step that prints neither the owner nor the mode it set, which the maintainer's first hosted run reads (issue #863)",
		},
		{
			name: "an immutable step that prints no flags",
			doc:  withoutTheLine(t, `echo "the immutable directory ${parent//[[:cntrl:]%]/?}: ${info}, flags ${flags}"`, ""),
			want: []string{auditModelImmutableStep, "the immutable directory"},
			what: "the immutable step that prints no flags for the directories it locked (issue #863)",
		},
		{
			name: "an immutable step that locks no directory above the runner root",
			doc:  withoutTheLine(t, `parents+=("${externals}" "${runner}" "${runner%/*}")`, `          parents+=("${externals}")`),
			want: []string{auditModelImmutableStep, `${runner%/*}`},
			what: "the immutable step that locks the externals directory alone, leaving the runner root's cached directory writable, so the whole version directory can be renamed out from under R (issue #863)",
		},
		{
			name: "an immutable step that locks no action directory",
			doc:  withoutTheLine(t, `parents=("/home/runner/work/_actions" "/home/runner/work/_actions/actions" "/home/runner/work/_actions/actions/upload-artifact")`, "          parents=()"),
			want: []string{auditModelImmutableStep, "upload-artifact"},
			what: "the immutable step that locks no directory whose entry names the upload action's tree, so the tree's own directory can be renamed or given a new entry by the session (issue #863)",
		},
		{
			name: "an immutable step that locks no node directory",
			doc:  withoutTheLine(t, `trees+=("${node%/bin/node}")`, ""),
			want: []string{auditModelImmutableStep, `trees+=(`, `${node%/bin/node}`},
			what: "the immutable step that takes the action's tree for the runner's nodes, whose directories the session can still write and swap a node in before the upload action runs (issue #863)",
		},
		{
			name: "an immutable step with a line of its own",
			doc: withoutTheLine(t, `sudo /usr/bin/chown -R root:root -- "${tree}"`,
				"            sudo /usr/bin/chown -R root:root -- \"${tree}\"\n            sudo /usr/bin/chattr +i -- \"${tree}\""),
			want: []string{auditModelImmutableStep, `chattr +i --`, `${tree}`},
			what: "the immutable step with an extra line the pin does not hold: an immutable tree's own entries can no longer be written, but its parent can, which is why the flag belongs on the parent and not on the tree (issue #863)",
		},
		{
			name: "a verify step without the owner and group check",
			doc:  withoutTheVerifyLine(t, `\( -not -user root -o -not -group root -o -perm /222 \)`, `\( -perm /222 \)`),
			want: []string{auditModelVerifyStep, "-not -user root"},
			what: "the verify step that checks no owner, so a tree the session took for itself passes as the one the immutable step set (issue #863)",
		},
		{
			name: "a verify step without the write-bit check",
			doc:  withoutTheVerifyLine(t, `\( -not -user root -o -not -group root -o -perm /222 \)`, `\( -not -user root -o -not -group root \)`),
			want: []string{auditModelVerifyStep, "-perm /222"},
			what: "the verify step that checks no write bit, so a tree the session made writable again passes as read-only (issue #863)",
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
		`sudo /usr/bin/chown -R root:root -- "${tree}"`,
		`sudo /usr/bin/chmod -R a-w -- "${tree}"`,
		`sudo /usr/bin/chattr +i -- "${parent}"`,
		`/usr/bin/lsattr -d -- "${parent}"`,
		`parents+=("${externals}" "${runner}" "${runner%/*}")`,
		`echo "the immutable tree`,
		`echo "the immutable directory`,
	} {
		if auditLineHolding(code, want) == "" {
			t.Errorf("the immutable step's script holds no line with %q, want: the step reads the runner root and the nodes the record step resolved, gives the upload action's tree and each node's directory to root:root with no write bit, sets the immutable flag on the directories whose entries name them, and prints each tree's and each directory's owner, mode and flags (issue #863)", want)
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

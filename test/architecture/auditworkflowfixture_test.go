package architecture_test

import (
	"slices"
	"strings"
	"testing"
)

// auditWorkflowFixture is the check package's accepted shape, the document every case of its
// TestAuditWorkflow mutates: it stands in for .github/workflows/scheduled-security-audit.yml, and the checks
// that pin the model job's five model-free steps hold the shape this file carries.
const auditWorkflowFixture = "test/architecture/internal/check/testdata/auditworkflow/valid.yml"

// auditModelFreeStepHeads are the model job's model-free steps that the checks pin line by line: the
// record step, which digests the upload action's tree before the model session, the immutable step, which
// gives that tree and each node's directory to root with no write bit and locks the directories whose entries
// name them (issue #863), the wrapper build step, which issue #1067's check pins line by line, the hardening
// step, which pins its whole script and env and compares the installed binaries' digest with the one the
// wrapper build step recorded (issue #1067), and the verify step, which compares the tree with what the
// record step installed and runs directly before the upload. Their heads are the step's own "      - name:"
// line in both documents.
var auditModelFreeStepHeads = []string{
	"      - name: Record the upload action's digests",
	"      - name: Make the upload action's tree and the runner's node immutable",
	"      - name: Build and install the audit's command wrapper",
	"      - name: Stop Docker and remove the runner user's sudo rule",
	"      - name: Verify the upload action's digests",
}

// TestScheduledSecurityAuditWorkflowFixtureHoldsThePinnedSteps holds the check package's accepted shape to
// the workflow it stands in for (issue #836): the checks that pin the model-free steps - the record step, the
// lock, the wrapper build step, the hardening step, and the verify step - read that fixture, so a step the fixture keeps as the
// workflow drops it - or the reverse - pins a shape the shipped workflow no longer has, and the check passes a
// workflow it should refuse.
// The steps are compared line by line, comments aside, since a comment names no command; the first line they
// differ at is named with the step it is in.
func TestScheduledSecurityAuditWorkflowFixtureHoldsThePinnedSteps(t *testing.T) {
	t.Parallel()

	shipped := string(readRepositoryFile(t, auditWorkflow))
	fixture := string(readRepositoryFile(t, auditWorkflowFixture))

	for _, head := range auditModelFreeStepHeads {
		name := strings.TrimPrefix(head, "      - name: ")

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want := auditStepCode(t, shipped, auditWorkflow, head)
			got := auditStepCode(t, fixture, auditWorkflowFixture, head)

			line, wantLine, gotLine := auditFirstDifference(want, got)
			if line < 0 {
				return
			}

			t.Fatalf("%s's %q step and %s's differ at line %d of the step: the workflow has %q, the fixture %q: "+
				"the fixture is the accepted shape every case of the check package's TestAuditWorkflow mutates, so "+
				"the checks that pin this step read the shape the workflow ships (issue #836)",
				auditWorkflow, name, auditWorkflowFixture, line+1, wantLine, gotLine)
		})
	}
}

// TestScheduledSecurityAuditWorkflowFixtureHoldsTheModelJobsTimeout holds the fixture's model job to the
// shipped workflow's (issue #863): the job's timeout-minutes is the
// ceiling its steps stay under, and a step the workflow adds or a timeout it raises is refused by the check's
// rule only when the sum of the steps' own timeouts, with the job's minutes of set-up and post steps, is past
// it. The fixture stands in for the workflow, so the ceiling is the one the workflow declares: the immutable
// step the audit gained took the model job's steps to 200 minutes, and the bubblewrap guard's re-assertion
// (issue #577) to 205; with the job's 5 minutes of set-up and post steps that is 210, where a job timeout of
// 210 would leave no slack, so the job declares 215.
func TestScheduledSecurityAuditWorkflowFixtureHoldsTheModelJobsTimeout(t *testing.T) {
	t.Parallel()

	shipped := string(readRepositoryFile(t, auditWorkflow))
	fixture := string(readRepositoryFile(t, auditWorkflowFixture))

	want := auditJobTimeout(t, shipped, auditWorkflow, "model")
	got := auditJobTimeout(t, fixture, auditWorkflowFixture, "model")

	if want != got {
		t.Fatalf("%s's model job declares %q, %s's %q: the fixture is the accepted shape every case of the check "+
			"package's TestAuditWorkflow mutates, so the job's ceiling is the one the workflow declares; the model "+
			"job's steps add up to 205 minutes and the job's 5 minutes of set-up and post steps leave 5 to spare at "+
			"215, where 210 leaves none (issues #863 and #577)",
			auditWorkflow, want, auditWorkflowFixture, got)
	}
}

// auditJobTimeout returns the timeout-minutes line of the job key in document, as it stands: the job's own
// ceiling, which its steps stay under.
func auditJobTimeout(t *testing.T, document, name, job string) string {
	t.Helper()

	lines := strings.Split(document, "\n")

	head := "  " + job + ":"

	start := slices.Index(lines, head)
	if start < 0 {
		t.Fatalf("%s holds no line %q, want the job the case reads (issue #863)", name, head)
	}

	for _, line := range lines[start+1:] {
		if line != "" && !strings.HasPrefix(line, "    ") {
			break
		}

		if strings.HasPrefix(strings.TrimSpace(line), "timeout-minutes:") {
			return strings.TrimSpace(line)
		}
	}

	t.Fatalf("%s's job %q holds no timeout-minutes line, want the ceiling its steps stay under (issue #863)", name, job)

	return ""
}

// auditStepCode returns the lines of the step whose head is head in document, comments aside: a comment
// line, whose first non-blank character is #, names no command, so a comment the fixture or the workflow
// carries alone is no drift between them.
func auditStepCode(t *testing.T, document, name, head string) []string {
	t.Helper()

	lines := strings.Split(document, "\n")

	start := auditStepStart(lines, head)
	if start < 0 {
		t.Fatalf("%s holds no step whose line is %q, want the step the checks pin (issue #836)", name, head)
	}

	return auditCodeLines(lines[start:auditStepEnd(lines, start)])
}

// auditFirstDifference returns the index of the first line want and got differ at, with both lines, or -1
// and two empty lines when they hold the same lines: a line one side alone carries is the other side's empty
// line, so a step that lost its last line is reported rather than passed.
func auditFirstDifference(want, got []string) (int, string, string) {
	for i := 0; i < len(want) || i < len(got); i++ {
		var wantLine, gotLine string

		if i < len(want) {
			wantLine = want[i]
		}

		if i < len(got) {
			gotLine = got[i]
		}

		if wantLine != gotLine {
			return i, wantLine, gotLine
		}
	}

	return -1, "", ""
}

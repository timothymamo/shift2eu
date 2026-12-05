package architecture_test

import (
	"strings"
	"testing"
)

// auditAnnotationSteps are the model job's three model-free steps whose lines name the paths they read
// (issue #863): the step that locks the upload action's tree and the runner's nodes, the step that records
// their digests, and the step that verifies them. They run before and after the model session, and every
// path they print is one the runner image, the workflow, or a process the session left behind chose.
var auditAnnotationSteps = []string{
	"Make the upload action's tree and the runner's node immutable",
	"Record the upload action's digests",
	"Verify the upload action's digests",
}

// TestScheduledSecurityAuditWorkflowRendersThePercentOfEveryAnnotationPath pins one rule over the model
// job's three model-free steps: every path an ::error line prints, and every name those lines read - the
// node a step shows beside its path, the entries of the upload action's tree - renders the path's control
// characters AND % as ? (issue #882's two items, issue #863's review round 2, findings 1 and 2).
//
// Replacing the control characters keeps a refusal one line, so a name holding a newline starts no second
// workflow command. Replacing % as well is what keeps a name holding a literal %0A from breaking the
// annotation's text over lines: GitHub un-escapes %0A after it has parsed the command line, so the text the
// maintainer reads is not the text the step printed. The two renderings are one rule and one substitution
// each (${x//[[:cntrl:]%]/?}, tr '[:cntrl:]%' '?'), so the step that renders a name with the control
// characters alone - the shape the four node refusals had before issue #882, and the rest of the two steps'
// names still have - is refused here, in whichever of the three steps it sits.
func TestScheduledSecurityAuditWorkflowRendersThePercentOfEveryAnnotationPath(t *testing.T) {
	t.Parallel()

	document := string(readRepositoryFile(t, auditWorkflow))

	for _, name := range auditAnnotationSteps {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for i, line := range auditStepCode(t, document, auditWorkflow, "      - name: "+name) {
				if strings.Contains(line, "[[:cntrl:]]/?}") {
					t.Errorf("%s's step %q renders a name on its line %d as %q, with the control characters alone: want every path expansion of the step to replace %s, so a name holding a %%0A, which GitHub un-escapes in an annotation's text, breaks no line of it (issue #882, issue #863's review round 2, findings 1 and 2)", auditWorkflow, name, i+1, strings.TrimSpace(line), "${x//[[:cntrl:]%]/?}")
				}

				if strings.Contains(line, "tr '[:cntrl:]' '?'") {
					t.Errorf("%s's step %q prints the upload action's entries on its line %d as %q, with a tr that replaces the control characters alone: want the tr to replace %s too, so an entry holding a %%0A breaks no line of the annotation's text (issue #882, issue #863's review round 2, finding 2)", auditWorkflow, name, i+1, strings.TrimSpace(line), "tr '[:cntrl:]%' '?'")
				}
			}
		})
	}
}

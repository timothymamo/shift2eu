// Pins runbook step 11's list of the audit publish program's GitHub call
// phrases to the report publication's amendment (ADR 0040, issues #986 and
// #1014): the report reads main's head at publish time, so runbook step 11
// names the main-head phrases and drops the audited-commit ones. The list is
// the one line a maintainer searches the runbook with, so a phrase the
// program prints must be listed there and an old phrase cannot linger.
package docs_test

import (
	"os"
	"strings"
	"testing"
)

// devEnvironmentReferencePage holds runbook step 11's error lines since PRD
// #1106 milestone 4 moved them there from docs/dev-environment.md, whose step
// 11 links them.
const devEnvironmentReferencePage = "docs/dev-environment-reference.md"

// TestRunbookListsTheReportMainHeadPhrases pins runbook step 11's phrase list
// in docs/dev-environment-reference.md: every new phrase appears in the `GitHub
// call failed` (exit 8) list itself and neither removed phrase does.
func TestRunbookListsTheReportMainHeadPhrases(t *testing.T) {
	t.Parallel()

	page := readDoc(t, os.DirFS(repoRoot), devEnvironmentReferencePage)
	list := runbookGitHubCallPhraseList(t, page)

	for _, phrase := range []string{
		"reading main's head",
		"comparing the audited commit with main's head",
		"reading main's head commit",
		"comparing main's head with the report's",
		"writing the report's branch as main moved",
	} {
		quoted := "`" + phrase + "`"
		if !strings.Contains(list, quoted) {
			t.Errorf("%s does not list %s in runbook step 11's GitHub call failed phrase list, want the report publication's main-head phrase (ADR 0040, issues #986 and #1014)", devEnvironmentReferencePage, quoted)
		}
	}

	for _, phrase := range []string{
		"reading the audited commit",
		"comparing the audited commit with the report's",
	} {
		quoted := "`" + phrase + "`"
		if strings.Contains(list, quoted) {
			t.Errorf("%s still lists %s in runbook step 11's GitHub call failed phrase list, want the phrase replaced by the main-head phrases (ADR 0040, issues #986 and #1014)", devEnvironmentReferencePage, quoted)
		}
	}
}

// runbookGitHubCallPhraseList returns the line holding runbook step 11's
// `GitHub call failed` (exit 8) phrase list of docs/dev-environment-reference.md, so the
// phrases are asserted in that list alone and not anywhere else in the page.
func runbookGitHubCallPhraseList(t *testing.T, page string) string {
	t.Helper()

	const header = "`GitHub call failed` (exit 8), the call by what it does, each as the item above:"

	lines := strings.Split(page, "\n")

	for i, line := range lines {
		if !strings.HasPrefix(line, header) {
			continue
		}

		for _, next := range lines[i+1:] {
			trimmed := strings.TrimSpace(next)
			if trimmed == "" {
				continue
			}

			if !strings.HasPrefix(trimmed, "`listing the audit issues`") {
				t.Fatalf("%s: the line after runbook step 11's `GitHub call failed` (exit 8) header is %q, want the backticked phrase list starting with `listing the audit issues`", devEnvironmentReferencePage, trimmed)
			}

			return trimmed
		}

		t.Fatalf("%s: runbook step 11's `GitHub call failed` (exit 8) header is followed by no phrase list", devEnvironmentReferencePage)
	}

	t.Fatalf("%s holds no `GitHub call failed` (exit 8) header, want runbook step 11's phrase list", devEnvironmentReferencePage)

	return ""
}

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

// TestRunbookListsTheReportMainHeadPhrases pins runbook step 11's phrase list
// in docs/dev-environment.md: every new phrase appears in backticks and neither
// removed phrase does.
func TestRunbookListsTheReportMainHeadPhrases(t *testing.T) {
	t.Parallel()

	page := readDoc(t, os.DirFS(repoRoot), devEnvironmentPage)

	for _, phrase := range []string{
		"reading main's head",
		"comparing the audited commit with main's head",
		"reading main's head commit",
		"comparing main's head with the report's",
		"writing the report's branch as main moved",
	} {
		quoted := "`" + phrase + "`"
		if !strings.Contains(page, quoted) {
			t.Errorf("%s holds no %s, want runbook step 11's GitHub call phrases to list the report publication's main-head phrase (ADR 0040, issues #986 and #1014)", devEnvironmentPage, quoted)
		}
	}

	for _, phrase := range []string{
		"reading the audited commit",
		"comparing the audited commit with the report's",
	} {
		quoted := "`" + phrase + "`"
		if strings.Contains(page, quoted) {
			t.Errorf("%s still holds %s, want the phrase replaced by the main-head phrases (ADR 0040, issues #986 and #1014)", devEnvironmentPage, quoted)
		}
	}
}

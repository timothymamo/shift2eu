// Pins the security audit's low finding on R12's fourth block, the rollback (PRD #828 milestone 3): an inventory script
// a pre-#828 $GOOD does not list is never deleted by the block; it prints a delete-object line for the maintainer
// instead. That line writes a delete marker, so the script's current version is gone while the versions the bucket
// keeps for the record stay, $GOOD's predecessor's among them. Running the block again as its notes ask would find
// that version in the restore branch, the one whose body runs `copy-object`, and copy it back, silently undoing the
// removal the maintainer made.
//
// The block must therefore settle that case before the restore branch: a script $GOOD does not list (`keep` set) with
// no current version (`cur` empty) is never copied back, the block prints a PASS line for it instead, saying that the
// key is not served and that $GOOD does not list it: the branch cannot know why the current version is gone, and a
// cause would be a claim it cannot make. The check reads the shell text, so it needs neither aws nor a bucket.
package docs_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// rollbackHeading is the R12 section of siteRunbookPath whose fourth block this file pins (PRD #828 milestone 3).
const rollbackHeading = "## R12. Recovery"

// rollbackPassEcho matches the echo of a PASS line in a shell block, whatever the quotes around the word.
var rollbackPassEcho = regexp.MustCompile(`echo\s+["']?PASS\b`)

// TestSiteRunbookRollbackNeverRestoresAnUnlistedScriptThatIsNotServed pins the rollback's branch for the case the
// fourth block's delete-object line creates: a key $GOOD does not list and whose current version is gone. That branch
// comes before the restore branch and prints a PASS line instead of copying the old version back, so a rerun leaves
// the removal the maintainer made in place.
func TestSiteRunbookRollbackNeverRestoresAnUnlistedScriptThatIsNotServed(t *testing.T) {
	t.Parallel()

	block := runbookBlockNaming(t, runbookSectionOf(t, rollbackHeading), "Fourth")

	const expected = "R12's fourth block must settle the case its own delete-object line creates - a key $GOOD does not list (keep set) with no current version (cur empty) - in a branch of its own before the restore branch, `elif [ -n \"$keep\" ] && [ -z \"$cur\" ]; then echo \"PASS $k: not served, and $GOOD does not list it\"`: the restore branch would otherwise copy the older version back and undo the removal the notes ask for (PRD #828 milestone 3)"

	keepAt := slices.IndexFunc(block, func(line string) bool {
		trimmed := strings.TrimSpace(line)

		return strings.HasPrefix(trimmed, "elif ") &&
			strings.Contains(trimmed, `-n "$keep"`) &&
			strings.Contains(trimmed, `-z "$cur"`)
	})

	if keepAt < 0 {
		t.Fatalf("%s: %s: %s\n  read:\n    %s", siteRunbookPath, rollbackHeading, expected, strings.Join(block, "\n    "))
	}

	t.Run("the branch prints a PASS line and copies nothing back", func(t *testing.T) {
		t.Parallel()

		branch := runbookBranchOf(block, keepAt)

		if !rollbackPassEcho.MatchString(branch) {
			t.Errorf("%s: %s: %s\n  read: %q", siteRunbookPath, rollbackHeading, expected, branch)
		}

		if !strings.Contains(branch, "not served") || !strings.Contains(branch, "does not list it") {
			t.Errorf("%s: %s: %s\n  read: %q", siteRunbookPath, rollbackHeading, expected, branch)
		}

		if strings.Contains(branch, "copy-object") {
			t.Errorf("%s: %s: %s\n  read: %q", siteRunbookPath, rollbackHeading, expected, branch)
		}
	})

	t.Run("the branch comes before the restore branch", func(t *testing.T) {
		t.Parallel()

		restoreAt := runbookBranchRunning(block, "copy-object")

		if restoreAt < 0 {
			t.Fatalf("%s: %s: %s\n  the block holds no if or elif branch whose body runs copy-object, so there is no restore branch to compare with\n  read:\n    %s", siteRunbookPath, rollbackHeading, expected, strings.Join(block, "\n    "))
		}

		if keepAt > restoreAt {
			t.Errorf("%s: %s: %s\n  the branch sits after the restore branch: %q\n  read: %q",
				siteRunbookPath, rollbackHeading, expected, strings.TrimSpace(block[restoreAt]), strings.TrimSpace(block[keepAt]))
		}
	})
}

// runbookBlockNaming returns the body of the first fenced code block of a section that names marker in a comment line.
// R12's five cleanup blocks are told apart by the ordinal their opening comment gives them ("First:", "Fourth:"), so
// the block is found by that word and a reordering of the section does not read another block.
func runbookBlockNaming(t *testing.T, section []string, marker string) []string {
	t.Helper()

	for _, block := range keyBlocks(section) {
		if slices.ContainsFunc(block.body, func(line string) bool {
			return strings.HasPrefix(strings.TrimSpace(line), "# "+marker)
		}) {
			return block.body
		}
	}

	t.Fatalf("%s: %s holds no fenced block whose comment names %q, so this check pins nothing: R12's fourth block is the rollback a maintainer runs after a bad release (PRD #828 milestone 3)",
		siteRunbookPath, rollbackHeading, marker)

	return nil
}

// runbookBranchRunning returns the index in block of the first if or elif line whose branch, as runbookBranchOf reads
// it, names needle. The rollback's restore branch is the one whose body runs copy-object, so finding it by what it does
// keeps the check from breaking on a reworded test line.
func runbookBranchRunning(block []string, needle string) int {
	for at, line := range block {
		trimmed := strings.TrimSpace(line)

		if !strings.HasPrefix(trimmed, "elif ") && !strings.HasPrefix(trimmed, "if ") {
			continue
		}

		if strings.Contains(runbookBranchOf(block, at), needle) {
			return at
		}
	}

	return -1
}

// runbookBranchOf returns the text of the shell branch that starts at block[at], an if or elif line: that line and the
// lines under it, up to the next elif, else or fi line of the block. A trailing comment of the opening line stays in,
// as a one-line branch puts its echo there.
func runbookBranchOf(block []string, at int) string {
	lines := []string{strings.TrimSpace(block[at])}

	for _, line := range block[at+1:] {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "elif ") || strings.HasPrefix(trimmed, "else") || trimmed == "fi" || strings.HasPrefix(trimmed, "fi ") {
			break
		}

		lines = append(lines, trimmed)
	}

	return strings.Join(lines, "\n")
}

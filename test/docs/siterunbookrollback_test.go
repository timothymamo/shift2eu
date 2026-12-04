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

// rollbackUnlistedAndUnserved is the one substring the keep branch's PASS line must carry: the branch cannot know why
// the key's current version is gone - a delete marker another writer put there, or a script that was never written,
// read the same - so it says what it sees, that the key is not served, and what the comparison says, that $GOOD does
// not list it, and nothing more (issue #864: one substring, matched once).
const rollbackUnlistedAndUnserved = "not served, and $GOOD does not list it"

// TestSiteRunbookRollbackNeverRestoresAnUnlistedScriptThatIsNotServed pins the rollback's branch for the case the
// fourth block's delete-object line creates: a key $GOOD does not list and whose current version is gone. That branch
// comes before the restore branch and prints a PASS line instead of copying the old version back, so a rerun leaves
// the removal the maintainer made in place.
func TestSiteRunbookRollbackNeverRestoresAnUnlistedScriptThatIsNotServed(t *testing.T) {
	t.Parallel()

	block := runbookBlockNaming(t, runbookSectionOf(t, rollbackHeading), "Fourth")

	const expected = "R12's fourth block must settle the case its own delete-object line creates - a key $GOOD does not list (keep set) with no current version (cur empty) - in a branch of its own before the restore branch, `elif [ -n \"$keep\" ] && [ -z \"$cur\" ]; then echo \"PASS $k: not served, and $GOOD does not list it\"`: the restore branch would otherwise copy the older version back and undo the removal the notes ask for (PRD #828 milestone 3)"

	keepAt := slices.IndexFunc(block, func(line string) bool {
		if _, ok := opensShellBranch(line); !ok {
			return false
		}

		return strings.Contains(line, `-n "$keep"`) && strings.Contains(line, `-z "$cur"`)
	})

	if keepAt < 0 {
		t.Fatalf("%s: %s: %s\n  read:\n    %s", siteRunbookPath, rollbackHeading, expected, strings.Join(block, "\n    "))
	}

	t.Run("the branch prints a PASS line and copies nothing back", func(t *testing.T) {
		t.Parallel()

		branch := runbookBranchOf(block, keepAt)

		if !rollbackPassEcho.MatchString(branch) {
			t.Errorf("the branch prints no PASS line: %s: %s: %s\n  read: %q", siteRunbookPath, rollbackHeading, expected, branch)
		}

		if !strings.Contains(branch, rollbackUnlistedAndUnserved) {
			t.Errorf("the branch's PASS line does not read %q: %s: %s: %s\n  read: %q",
				rollbackUnlistedAndUnserved, siteRunbookPath, rollbackHeading, expected, branch)
		}

		if strings.Contains(branch, "copy-object") {
			t.Errorf("the branch copies a version back with copy-object: %s: %s: %s\n  read: %q",
				siteRunbookPath, rollbackHeading, expected, branch)
		}
	})

	t.Run("the branch comes before the restore branch", func(t *testing.T) {
		t.Parallel()

		restoreAt := runbookBranchRunning(block, "copy-object")

		if restoreAt < 0 {
			t.Fatalf("the block holds no if or elif branch whose body runs copy-object, so there is no restore branch to compare with: %s: %s: %s\n  read:\n    %s",
				siteRunbookPath, rollbackHeading, expected, strings.Join(block, "\n    "))
		}

		if keepAt >= restoreAt {
			t.Errorf("the branch sits at or after the restore branch, want it strictly before: %s: %s: %s\n  the restore branch starts at line %d: %q\n  the branch starts at line %d: %q",
				siteRunbookPath, rollbackHeading, expected, restoreAt+1, strings.TrimSpace(block[restoreAt]), keepAt+1, strings.TrimSpace(block[keepAt]))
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

// runbookBranchRunning returns the index in block of the first shell branch opener whose branch, as runbookBranchOf
// reads it, names needle. The rollback's restore branch is the one whose body runs copy-object, so finding it by what
// it does keeps the check from breaking on a reworded test line.
func runbookBranchRunning(block []string, needle string) int {
	for at, line := range block {
		if _, ok := opensShellBranch(line); !ok {
			continue
		}

		if strings.Contains(runbookBranchOf(block, at), needle) {
			return at
		}
	}

	return -1
}

// opensShellBranch reports whether line opens a shell branch, and the word that opens it: if or elif as the line's
// first word, which is where a shell branch opens, never the word inside a comment, a quoted string or a longer name
// (issue #864: only shell branch openers).
func opensShellBranch(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "#") {
		return "", false
	}

	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return "", false
	}

	switch opener := strings.TrimSuffix(fields[0], ";"); opener {
	case "if", "elif":
		return opener, true
	default:
		return "", false
	}
}

// closesShellBranch reports whether line ends the branch runbookBranchOf is reading: else, elif or fi as the line's
// first word, and not one of those words in a comment, a quoted string or a longer name such as elsewhere.
func closesShellBranch(line string) bool {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "#") {
		return false
	}

	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return false
	}

	switch strings.TrimSuffix(fields[0], ";") {
	case "elif", "else", "fi":
		return true
	default:
		return false
	}
}

// runbookBranchOf returns the text of the shell branch that starts at block[at], a line opensShellBranch names as a
// branch opener: that line and the lines under it, up to the next line closesShellBranch names. A trailing comment of
// the opening line stays in, as a one-line branch puts its echo there.
func runbookBranchOf(block []string, at int) string {
	lines := []string{strings.TrimSpace(block[at])}

	for _, line := range block[at+1:] {
		if closesShellBranch(line) {
			break
		}

		lines = append(lines, strings.TrimSpace(line))
	}

	return strings.Join(lines, "\n")
}

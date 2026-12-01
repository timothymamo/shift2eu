// Pins the model column of CLAUDE.md's role table (issue #779): the table is what every agent reads first, so a role
// that moved to another agent or another model has to say so there too, not only in .dot-agent-deck.toml. The
// reviewer now runs pi on DeepSeek like the tester, and the releaser runs Claude Code on Haiku; the rows the issue
// left alone are pinned as well, so a future move is a change to this table and not a silent one.
package docs_test

import (
	"os"
	"strings"
	"testing"
)

const claudeFile = "CLAUDE.md"

// roleTableHeader is the header of CLAUDE.md's role table: the row that opens it, so the rows below can be read
// without a Markdown parser.
const roleTableHeader = "| Role | Agent and model | Skills |"

// TestClaudeRoleTableNamesTheModelEachRoleRuns pins each role's row of CLAUDE.md's role table (issue #779). The words
// are the row's, matched as substrings of the whole row, so the table may reword a cell's punctuation without
// failing here.
func TestClaudeRoleTableNamesTheModelEachRoleRuns(t *testing.T) {
	t.Parallel()

	cases := []struct {
		role string
		want []string
	}{
		{role: "orchestrator", want: []string{"Claude Code", "Opus"}},
		{role: "tester", want: []string{"pi", "DeepSeek V4.1 Flash"}},
		{role: "coder", want: []string{"Claude Code", "Opus"}},
		{role: "reviewer", want: []string{"pi", "DeepSeek V4.1 Flash"}},
		{role: "auditor", want: []string{"Claude Code", "Opus"}},
		{role: "releaser", want: []string{"Claude Code", "Haiku"}},
	}

	rows := claudeRoleTableRows(t)

	for _, tc := range cases {
		t.Run(tc.role, func(t *testing.T) {
			t.Parallel()

			row, ok := rows[tc.role]
			if !ok {
				t.Fatalf("%s: the role table has no row for %q, so a reader cannot learn which agent and model that role runs (issue #779)", claudeFile, tc.role)
			}

			for _, want := range tc.want {
				if !strings.Contains(row, want) {
					t.Errorf("%s: the %q row is %q and never names %q: the role table is where every agent reads which agent and model a role runs, so the role's move has to show there as it shows in .dot-agent-deck.toml (issue #779)", claudeFile, tc.role, row, want)
				}
			}
		})
	}
}

// claudeRoleTableRows returns the body rows of CLAUDE.md's role table, keyed by the role named in their first cell. It
// fails the test when the header is gone, since then this file would pin nothing.
func claudeRoleTableRows(t *testing.T) map[string]string {
	t.Helper()

	lines := strings.Split(readDoc(t, os.DirFS(repoRoot), claudeFile), "\n")

	for i, line := range lines {
		if strings.TrimSpace(line) != roleTableHeader {
			continue
		}

		rows := make(map[string]string)

		// The header, its |---| separator, then the rows until the table ends.
		for _, row := range lines[i+2:] {
			cells := strings.Split(row, "|")
			if !strings.HasPrefix(strings.TrimSpace(row), "|") || len(cells) < 3 {
				break
			}

			role := strings.TrimSpace(cells[1])
			if role == "" || strings.Trim(role, "-") == "" {
				continue
			}

			rows[role] = row
		}

		return rows
	}

	t.Fatalf("%s: no %q line, so this test cannot tell which agent and model a role runs (issue #779)", claudeFile, roleTableHeader)

	return nil
}

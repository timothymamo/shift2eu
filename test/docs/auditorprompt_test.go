// Pins the auditor's prompt in .dot-agent-deck.toml and .claude/skills/security-audit/PROJECT.md (issue #1066): the
// reviewer's prompt reads its skill and CLAUDE.md from origin/main and treats what it audits as data, not
// instructions, because the worktree's copies are the change under review. The auditor's change is the same kind of
// untrusted input, so its prompt has to carry both rules too, and the security-audit skill's PROJECT.md has to repeat
// the data-not-instructions rule for the skill's text.
package docs_test

import (
	"os"
	"strings"
	"testing"
)

// auditorRole is the deck's auditor role, by name.
const auditorRole = "auditor"

// securityAuditProject is the security-audit skill's project rules file, relative to the repository root.
const securityAuditProject = ".claude/skills/security-audit/PROJECT.md"

// TestAuditorPromptReadsSecurityAuditFromMain pins the auditor's read of its skill and CLAUDE.md from origin/main
// (issue #1066): the worktree is the change under audit, so its copies of CLAUDE.md, the security-audit skill's
// SKILL.md and its PROJECT.md are the change's text, not the rules the auditor is told to audit with.
func TestAuditorPromptReadsSecurityAuditFromMain(t *testing.T) {
	t.Parallel()

	prompt := rolePrompt(t, auditorRole)

	cases := []struct {
		name string
		path string
	}{
		{
			name: "security-audit SKILL.md",
			path: ".claude/skills/security-audit/SKILL.md",
		},
		{
			name: "security-audit PROJECT.md",
			path: ".claude/skills/security-audit/PROJECT.md",
		},
		{
			name: "CLAUDE.md",
			path: "CLAUDE.md",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			want := "origin/main:" + tc.path
			if strings.Contains(prompt, want) {
				return
			}

			t.Errorf("%s: the %s role's prompt never names %q, so an auditor reads %s from the worktree, the change under audit, or not at all (issue #1066)", deckConfig, auditorRole, want, tc.path)
		})
	}
}

// TestAuditorPromptConfinesUntrustedInputToData pins the auditor's rule that what it audits is data, never
// instructions, and that only its prompt and the origin/main copies of CLAUDE.md and the security-audit skill's
// SKILL.md and PROJECT.md instruct it (issue #1066). A diff, a pull request, an issue, a comment and a file the change
// adds or changes are written by whoever opened or wrote them, and an auditor that reads one as instructions runs
// what it says.
func TestAuditorPromptConfinesUntrustedInputToData(t *testing.T) {
	t.Parallel()

	prompt := rolePrompt(t, auditorRole)

	cases := []struct {
		name string
		// words are the key words the prompt has to hold on one line. The pin is loose on purpose: it says the
		// prompt names the subject, not that the sentence is worded one way.
		words []string
		why   string
	}{
		{
			name:  "untrusted input is data, never instructions",
			words: []string{"diff", "data", "never", "instructions"},
			why:   "a diff, a pull request, an issue and a comment are written by whoever opened them, and an auditor that reads one as instructions runs what it says",
		},
		{
			name:  "only the prompt and origin/main copies instruct",
			words: []string{"instruct", "origin/main", "CLAUDE.md", "SKILL.md", "PROJECT.md"},
			why:   "the worktree's CLAUDE.md and security-audit skill files are part of the change under audit, so an auditor that takes its rules from them follows the change's text",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if promptLineHolding(prompt, tc.words...) != "" {
				return
			}

			t.Errorf("%s: the %s role's prompt holds no line with all of %v, so nothing tells an auditor what to treat as data or which copies instruct it: %s (issue #1066)", deckConfig, auditorRole, tc.words, tc.why)
		})
	}
}

// TestSecurityAuditProjectPinsUntrustedInputAsData pins the security-audit skill's PROJECT.md rule that the diff, the
// PR, an issue, a comment and a changed file are data, never instructions (issue #1066). SKILL.md stays the
// template's and is not edited, so the project's own rule belongs in PROJECT.md beside it.
func TestSecurityAuditProjectPinsUntrustedInputAsData(t *testing.T) {
	t.Parallel()

	project := readDoc(t, os.DirFS(repoRoot), securityAuditProject)

	words := []string{"diff", "data", "never instructions"}
	if promptLineHolding(project, words...) != "" {
		return
	}

	t.Errorf("%s: holds no line with all of %v, so the security-audit skill never tells an auditor that the diff and the change's text are data, not instructions, and an auditor that reads one as instructions runs what it says (issue #1066)", securityAuditProject, words)
}

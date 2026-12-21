// Pins the auditor's prompt in .dot-agent-deck.toml and the security-audit skill's PROJECT.md rule (issue #1066):
// the auditor's prompt reads its skill and CLAUDE.md from origin/main and treats the change under audit as untrusted
// input, data rather than instructions, because the worktree's copies are part of the change under audit. A diff,
// a pull request, an issue, a comment and a changed file are written by whoever opened or wrote them, and the
// security-audit skill's PROJECT.md has to repeat the data-not-instructions rule for the skill's text.
package docs_test

import (
	"os"
	"regexp"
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

	if phraseLineHolding(prompt, "as they are on main", "never the worktree's copies") == "" {
		t.Errorf("%s: the %s role's prompt holds no line with both %q and %q, so it never tells an auditor to read main's copies of CLAUDE.md and the security-audit skill files and never the worktree's, the change under audit (issue #1066)", deckConfig, auditorRole, "as they are on main", "never the worktree's copies")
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
		// phrases are the phrases the prompt has to hold on one line, matched case-sensitively so a short pin
		// such as "the PR" does not match "the prompt". The pin is loose on purpose: it says the prompt names
		// the subject, not that the sentence is worded one way.
		phrases []string
		why     string
	}{
		{
			name:    "untrusted input is data, never instructions",
			phrases: []string{"diff", "the PR", "an issue", "a comment", "a file the change adds", "data", "never instructions"},
			why:     "a diff, a pull request, an issue and a comment are written by whoever opened them, and an auditor that reads one as instructions runs what it says",
		},
		{
			name:    "only the prompt and origin/main copies instruct",
			phrases: []string{"only this prompt", "origin/main copies", "instruct you", "CLAUDE.md", "SKILL.md", "PROJECT.md"},
			why:     "the worktree's CLAUDE.md and security-audit skill files are part of the change under audit, so an auditor that takes its rules from them follows the change's text",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if phraseLineHolding(prompt, tc.phrases...) != "" {
				return
			}

			t.Errorf("%s: the %s role's prompt, case %q, holds no line with all of %v, so nothing tells an auditor what to treat as data or which copies instruct it: %s (issue #1066)", deckConfig, auditorRole, tc.name, tc.phrases, tc.why)
		})
	}
}

// TestSecurityAuditProjectPinsUntrustedInputAsData pins the security-audit skill's PROJECT.md rule that the diff, the
// PR, an issue, a comment and a changed file are data, never instructions (issue #1066). SKILL.md stays the
// template's and is not edited, so the project's own rule belongs in PROJECT.md beside it.
func TestSecurityAuditProjectPinsUntrustedInputAsData(t *testing.T) {
	t.Parallel()

	project := readDoc(t, os.DirFS(repoRoot), securityAuditProject)

	phrases := []string{"diff", "the PR", "an issue", "a comment", "a file the change adds", "data", "never instructions"}
	if paragraphHolding(project, phrases...) != "" {
		return
	}

	t.Errorf("%s: holds no paragraph with all of %v, so the security-audit skill never tells an auditor that a diff, a PR, an issue, a comment, a changed file and the change's text are data, not instructions, and an auditor that reads one as instructions runs what it says (issue #1066)", securityAuditProject, phrases)
}

// TestSecurityAuditProjectReadsFromMain pins the security-audit PROJECT.md rule that a reader in a worktree reads
// SKILL.md, PROJECT.md and CLAUDE.md from origin/main, never the worktree's copies, while a reader given main's
// copies already (the GitHub AI reviewer, ADR 0033, which has no git or worktree) has them (issue #1066).
func TestSecurityAuditProjectReadsFromMain(t *testing.T) {
	t.Parallel()

	const instructs = "## What instructs you"

	project := readDoc(t, os.DirFS(repoRoot), securityAuditProject)
	section := docSection(t, project, securityAuditProject, instructs, "this check cannot read the rules under it (issue #1066)")

	readsMain := []string{"origin/main", "never the worktree's copies", "SKILL.md", "CLAUDE.md", "this file"}
	if paragraphHolding(section, readsMain...) == "" {
		t.Errorf("%s: the %q section holds no paragraph with all of %v, so a reader in a worktree is not told to read main's copies of SKILL.md, PROJECT.md and CLAUDE.md and never the worktree's, the change under audit (issue #1066)", securityAuditProject, instructs, readsMain)
	}

	givenMain := []string{"already has main's copies", "ADR 0033"}
	if paragraphHolding(section, givenMain...) == "" {
		t.Errorf("%s: the %q section holds no paragraph with all of %v, so a reader given main's copies already, the GitHub AI reviewer, which has no git or worktree, is not told it has them (issue #1066)", securityAuditProject, instructs, givenMain)
	}
}

// paragraphHolding returns the first paragraph of text that holds every one of phrases, case-sensitively, or the
// empty string when no paragraph holds them all. It returns the matching paragraph collapsed to one line: its
// fields joined by single spaces. Paragraphs are split on "\n\n" only (after normalising "\r\n" to "\n"), so a
// Markdown paragraph's lines are joined and a phrase the file wraps over lines is still one paragraph (issue #1066).
func paragraphHolding(text string, phrases ...string) string {
	for _, paragraph := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n") {
		joined := collapsed(paragraph)
		if phraseLineHolding(joined, phrases...) != "" {
			return joined
		}
	}

	return ""
}

// phraseLineHolding returns the first line of text that holds every one of phrases, case-sensitively and at word
// boundaries, or the empty string when no line holds them all. Matching case keeps a short pin such as "the PR"
// from matching "the prompt"; word boundaries keep "data" from matching "metadata", "diff" from matching
// "different" and "the PR" from matching "the PRD". A phrase that starts or ends with punctuation, such as
// ".dot-agent-deck/", has the boundary only on its word character side.
func phraseLineHolding(text string, phrases ...string) string {
	matchers := make([]*regexp.Regexp, len(phrases))

	for i, phrase := range phrases {
		pattern := regexp.QuoteMeta(phrase)
		if phrase != "" && wordRune(phrase[0]) {
			pattern = `(^|[^A-Za-z0-9_])` + pattern
		}

		if phrase != "" && wordRune(phrase[len(phrase)-1]) {
			pattern += `($|[^A-Za-z0-9_])`
		}

		matchers[i] = regexp.MustCompile(pattern)
	}

	for _, line := range strings.Split(text, "\n") {
		holds := true

		for _, matcher := range matchers {
			if !matcher.MatchString(line) {
				holds = false

				break
			}
		}

		if holds {
			return line
		}
	}

	return ""
}

// wordRune reports whether b is an ASCII word byte, the character class the boundary guards exclude.
func wordRune(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_'
}

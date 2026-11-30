// Pins the reviewer's prompt in .dot-agent-deck.toml (issue #779): the reviewer moved from Claude Code on Opus to pi
// on DeepSeek, and a pi role asks for nothing and approves nothing before it runs a command. The prompt is therefore
// the only place that keeps the reviewer read-only - it writes its report and nothing else - and the one that repeats
// the two rules a pi role has to be told: where its scratch directory is, and that printing the environment is
// forbidden (CLAUDE.md rule 3; the tester's prompt has both since issue #540, and this one has to carry them too).
//
// The orchestrator's prompt is pinned here as well: with the reviewer and the tester on one model family, a round
// whose findings come only from those two is no second opinion, so the orchestrator sends a test-only round to the
// auditor, the one Claude Code check left then.
//
// The role's block is found by its name in the TOML's text, not by a TOML decoder, as test/docs/testerprompt_test.go
// does: the repository takes no dependency it does not need.
package docs_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

const (
	// reviewerRole is the deck's reviewer role, by name.
	reviewerRole = "reviewer"
	// orchestratorRole is the deck's orchestrator role, by name.
	orchestratorRole = "orchestrator"
)

// promptForbiddenWord is a word that forbids what its line names: an agent's prompt states its remit in the negative,
// and the assertion below is that the subject and the prohibition stand on one line, not that the sentence is worded
// one way.
var promptForbiddenWord = regexp.MustCompile(`(?i)\b(never|not|no)\b`)

// TestReviewerPromptStaysReadOnly pins the reviewer's remit (issue #779): it writes its report and nothing else. The
// prompt has to name the read-only remit, and on one line each forbid committing, pushing, a `gh` write and `make
// vm-*` - the commands that would change the repository, the pull request or the VM the reviewer runs in.
func TestReviewerPromptStaysReadOnly(t *testing.T) {
	t.Parallel()

	prompt := rolePrompt(t, reviewerRole)

	if !regexp.MustCompile(`(?i)read.only`).MatchString(prompt) {
		t.Errorf("%s: the %s role's prompt never states that the role is read-only, so a pi agent that asks nothing before it writes edits the worktree it was asked to review (issue #779)", deckConfig, reviewerRole)
	}

	cases := []struct {
		name string
		what *regexp.Regexp
		why  string
	}{
		{
			name: "committing",
			what: regexp.MustCompile(`(?i)\bcommit`),
			why:  "a reviewer that commits puts its own change on the branch it was asked to judge, and the PR's diff then holds work nobody reviewed",
		},
		{
			name: "pushing",
			what: regexp.MustCompile(`(?i)\bpush`),
			why:  "a push by an agent is one the maintainer cannot approve (require_last_push_approval), so it blocks the PR instead of unblocking it",
		},
		{
			name: "a gh write",
			what: regexp.MustCompile(`(?i)\bgh\b`),
			why:  "gh can comment on, approve or merge a pull request, and only the maintainer approves and merges (PRD #161)",
		},
		{
			name: "make vm-*",
			what: regexp.MustCompile(`make vm-`),
			why:  "make vm-* reinstalls the wrappers and extensions the VM runs, which only the maintainer does: an agent that changes them changes what every later agent runs",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if promptForbids(prompt, tc.what) {
				return
			}

			t.Errorf("%s: the %s role's prompt has no line that names %s and forbids it (never, not or no): %s (issue #779)", deckConfig, reviewerRole, tc.name, tc.why)
		})
	}
}

// TestReviewerPromptNamesItsScratchDirectoryAndRule3 pins the two rules the tester's prompt carries since issue #540
// and the reviewer's has to carry now that it is a pi role too: the scratch directory under the worktree, so the
// reviewer has no reason to look for one itself, and the line that forbids printing the environment, the search that
// printed DEEPSEEK_API_KEY once.
func TestReviewerPromptNamesItsScratchDirectoryAndRule3(t *testing.T) {
	t.Parallel()

	prompt := rolePrompt(t, reviewerRole)

	if !strings.Contains(prompt, testerScratchDir) {
		t.Errorf("%s: the %s role's prompt never names its scratch directory %q, so a pi reviewer looks for one itself, and looking in the environment is how the tester broke rule 3 (issue #779, issue #540)", deckConfig, reviewerRole, testerScratchDir)
	}

	if !scratchWord.MatchString(prompt) {
		t.Errorf("%s: the %s role's prompt never says the word %q, so the directory it names is not recognisably the task's scratch directory (issue #779, issue #540)", deckConfig, reviewerRole, "scratch")
	}

	for _, line := range strings.Split(prompt, "\n") {
		if strings.Contains(line, "printenv") && strings.Contains(line, "rule 3") {
			return
		}
	}

	t.Errorf("%s: the %s role's prompt holds no line with both %q and %q, so the rule that a pi reviewer has to be told is not repeated in the text it starts from (CLAUDE.md, rule 3; issue #779)", deckConfig, reviewerRole, "printenv", "rule 3")
}

// TestOrchestratorSendsTestOnlyRoundsToTheAuditor pins the orchestrator's prompt after the reviewer moved to the
// tester's model family (issue #779): a round the tester and the reviewer alone have looked at is one model family's
// reading, so the prompt has to name a test-only round and the auditor as the role that also reviews it.
func TestOrchestratorSendsTestOnlyRoundsToTheAuditor(t *testing.T) {
	t.Parallel()

	prompt := rolePrompt(t, orchestratorRole)
	lower := strings.ToLower(prompt)

	if !strings.Contains(lower, "test-only") && !strings.Contains(lower, "test only") {
		t.Errorf("%s: the %s role's prompt never names a test-only round, so nothing tells a dispatcher or the orchestrator that such a round needs a second reader (issue #779)", deckConfig, orchestratorRole)
	}

	if !strings.Contains(lower, "auditor") {
		t.Errorf("%s: the %s role's prompt never names the auditor as the role that also reviews a test-only round, so a change the tester and the reviewer both read from one model family reaches the maintainer with no other check (issue #779)", deckConfig, orchestratorRole)
	}
}

// promptForbids reports whether prompt holds a line that names what and forbids it with never, not or no.
func promptForbids(prompt string, what *regexp.Regexp) bool {
	for _, line := range strings.Split(prompt, "\n") {
		if what.MatchString(line) && promptForbiddenWord.MatchString(line) {
			return true
		}
	}

	return false
}

// rolePrompt returns role's prompt_template from the deck's configuration. The role blocks are split on their table
// header, and the block named role is the one holder of the prompt.
func rolePrompt(t *testing.T, role string) string {
	t.Helper()

	const (
		roleHeader = "[[orchestrations.roles]]"
		promptOpen = "prompt_template = \"\"\""
		promptEnd  = "\"\"\""
	)

	blocks := strings.Split(readDoc(t, os.DirFS(repoRoot), deckConfig), roleHeader)

	for _, block := range blocks[1:] {
		if !strings.Contains(block, "\nname = \""+role+"\"") {
			continue
		}

		start := strings.Index(block, promptOpen)
		if start < 0 {
			t.Fatalf("%s: the %s role holds no %s", deckConfig, role, promptOpen)
		}

		rest := block[start+len(promptOpen):]

		end := strings.Index(rest, promptEnd)
		if end < 0 {
			t.Fatalf("%s: the %s role's prompt_template never closes", deckConfig, role)
		}

		return rest[:end]
	}

	t.Fatalf("%s: no role block is named %q", deckConfig, role)

	return ""
}

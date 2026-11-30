// Pins the model each of the deck's roles runs (issue #779): the reviewer joins the tester on pi with DeepSeek, the
// releaser moves from Sonnet to Haiku, and every role asks for its model by an alias rather than a pinned ID, so a
// vendor's release does not leave a role on a model that is gone. The pi roles' commands and their agent lines are
// pinned word for word in pitester_test.go; this file pins the models of the Claude Code roles beside them, in the
// package that parses the deck's configuration.
package devenv_test

import (
	"slices"
	"strings"
	"testing"
)

// deckClaudeAliases are the words the Claude Code CLI's --model takes for a model family, rather than a pinned ID
// (issue #779): the deck's Claude Code roles ask by alias, as they already asked for `opus`.
var deckClaudeAliases = []string{"opus", "sonnet", "haiku"}

// deckPiModel is the model both pi roles of the deck ask for by --model (issue #779): DeepSeek V4.1 Flash, the one
// family the tester and the reviewer share, so their tests and reviews are both outside the Claude Code roles' family
// (ADR 0003).
const deckPiModel = "deepseek-flash"

// TestDeckRolesAskForTheirModel pins the --model each role's command carries (issue #779). A Claude Code role names a
// family alias, never an ID: the alias is what the vendor keeps pointing at its current model, and a pinned ID in the
// deck's configuration is what this test would then have to be edited to follow.
func TestDeckRolesAskForTheirModel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		role string
		want string
	}{
		{role: "orchestrator", want: "opus"},
		{role: "coder", want: "opus"},
		{role: deckTesterRole, want: deckPiModel},
		{role: deckReviewerRole, want: deckPiModel},
		{role: "auditor", want: "opus"},
		{role: "releaser", want: "haiku"},
	}

	for _, tc := range cases {
		t.Run(tc.role, func(t *testing.T) {
			t.Parallel()

			words := strings.Fields(deckRoleSetting(t, tc.role, deckCommandLine))

			at := slices.Index(words, "--model")
			if at < 0 || at+1 >= len(words) {
				t.Fatalf("%s: the %s role's command %q holds no --model with a value, so it runs whatever the CLI or the wrapper defaults to rather than %s (issue #779)",
					deckConfigPath, tc.role, strings.Join(words, " "), tc.want)
			}

			model := words[at+1]
			if model != tc.want {
				t.Errorf("%s: the %s role's command asks for --model %s, want %s: the role's model is a decision of the maintainer's, and the deck's configuration is where it is written (issue #779)",
					deckConfigPath, tc.role, model, tc.want)
			}

			// The Claude Code roles ask by alias; a pi role asks for its model by the name its provider gives it.
			if words[0] == "claude" && !slices.Contains(deckClaudeAliases, model) {
				t.Errorf("%s: the %s role's command asks for --model %s, want one of the aliases %v: an alias follows the vendor's current model, while a pinned ID leaves the role on a model the vendor can retire (issue #779)",
					deckConfigPath, tc.role, model, deckClaudeAliases)
			}
		})
	}
}

// TestDeckReleaserRunsHaiku pins the releaser's command word for word (issue #779): it moves from Sonnet to Haiku, the
// cheapest Claude Code model, since opening a pull request, waiting for CI and cutting a release is mechanical work.
// The other roles' commands are unchanged, and the settings file and permission mode with them.
func TestDeckReleaserRunsHaiku(t *testing.T) {
	t.Parallel()

	command := deckRoleSetting(t, "releaser", deckCommandLine)
	words := strings.Fields(command)

	want := []string{"claude", "--model", "haiku", "--permission-mode", "auto", "--settings", ".claude/worker-settings.json"}

	if got, wantLen := len(words), len(want); got != wantLen {
		t.Fatalf("%s: the releaser role's command %q has %d words, want %d (%v): the role's command is its permissions and its model, so a word more or less is a change nobody asked for (issue #779)",
			deckConfigPath, command, got, wantLen, want)
	}

	for i, word := range want {
		if words[i] != word {
			t.Errorf("%s: word %d of the releaser role's command %q is %q, want %q (%v): the role runs Claude Code on the haiku alias, in the auto permission mode, with the worker settings file (issue #779)",
				deckConfigPath, i+1, command, words[i], word, want)
		}
	}

	if strings.Contains(command, "sonnet") {
		t.Errorf("%s: the releaser role's command %q still asks for sonnet: issue #779 moved the releaser to haiku, and a command naming both leaves the last --model to the CLI (issue #779)",
			deckConfigPath, command)
	}
}

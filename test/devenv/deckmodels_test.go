// Pins the model each of the deck's roles runs (issue #779): the reviewer joins the tester on pi with DeepSeek, the
// releaser moves from Sonnet to Haiku, and every role asks for its model by an alias rather than a pinned ID, so a
// vendor's release does not leave a role on a model that is gone. It also pins the pi roles' commands word for word
// and their agent line (TestPiTesterCommandRunsTheLaunchWrapper): .dot-agent-deck.toml stays in this repository, so
// that pin stays with it. Only the launch wrapper's own behaviour, and the tests of it, moved to agents-host with the
// rest of the VM's tooling (issue #916); nothing here reads a file of agents-host.
package devenv_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// deckConfigPath is the deck's configuration, whose role blocks name each role's command.
const deckConfigPath = ".dot-agent-deck.toml"

// The deck's two pi roles, by name (issue #779).
const (
	deckTesterRole   = "tester"
	deckReviewerRole = "reviewer"
)

// deckRoleSettingLine matches a `key = "value"` line of a role block of the deck's configuration, and the value
// it holds.
func deckRoleSettingLine(key string) *regexp.Regexp {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(key) + ` *= *"(.*)"$`)
}

// deckCommandLine matches the command line of a role block of the deck's configuration, and the command it holds.
var deckCommandLine = deckRoleSettingLine("command")

// deckAgentLine matches the agent line of a role block of the deck's configuration, and the agent it names.
var deckAgentLine = deckRoleSettingLine("agent")

// piTesterInstalledScript is the root-owned path the deck's pi roles start the launch wrapper from (issue #692): the
// copy agents-host installs in the VM, never the unit folder's, so a branch cannot weaken what it checks.
const piTesterInstalledScript = "/usr/local/lib/shift2eu/pi-tester/pi-tester.sh"

// piTesterArgs are the arguments .dot-agent-deck.toml's commands pass the wrapper after the role word (issue #779),
// which must reach pi unchanged. The commands carry no `--approve` since issue #702.
var piTesterArgs = []string{"--provider", "deepseek", "--model", "deepseek-flash", "--thinking", "high"}

// piTesterRoles are the roles the one wrapper starts (issue #779): the tester and the reviewer, both pi on DeepSeek.
var piTesterRoles = []string{deckTesterRole, deckReviewerRole}

// deckTesterAgent is the agent the pi roles' agent line names (issue #691): the deck cannot see the agent behind a
// launcher, so the line is the only place it learns the role runs pi.
const deckTesterAgent = "pi"

// TestPiTesterCommandRunsTheLaunchWrapper pins the wiring for both roles the wrapper starts (issue #691, issue #779):
// the deck's tester and reviewer roles run the installed wrapper by its absolute, root-owned path, never the unit
// folder's copy, or a branch could weaken what it checks before it starts (issue #662, issue #692); the wrapper's
// first argument is the role word, then the same provider, model and thinking flags for both, and nothing else - the
// whole word list is compared - and the role's agent line names the agent the deck cannot see behind that launcher
// (issue #691). A command that adds an argument of its own is no small matter: a trailing `--skill /tmp/x/.claude/
// skills/review-change` passed a pin that allowed an `--skill` after the flags, and the wrapper then reads that path
// as one of its own (issue #779). The test reads the deck's configuration only (issue #916).
func TestPiTesterCommandRunsTheLaunchWrapper(t *testing.T) {
	t.Parallel()

	for _, role := range piTesterRoles {
		t.Run(role, func(t *testing.T) {
			t.Parallel()

			command := deckRoleSetting(t, role, deckCommandLine)

			// The whole word list, word for word: any argument after the flags is one the wrapper reads as its own
			// (issue #779).
			want := append([]string{piTesterInstalledScript, role}, piTesterArgs...)

			if diff := cmp.Diff(want, strings.Fields(command)); diff != "" {
				t.Errorf("%s: the %s role's command is %q, want it to start with the installed wrapper %s and the role word %q, then pass it %v: a command starting anywhere else runs a copy the unit folder can change, and the wrapper is what keeps the pane's environment to its own credential and stops it when the env-printing refusal cannot be loaded (issue #779, -want +got):\n%s",
					deckConfigPath, role, command, piTesterInstalledScript, role, piTesterArgs, diff)
			}

			if agent := deckRoleSetting(t, role, deckAgentLine); agent != deckTesterAgent {
				t.Errorf("%s: the %s role's agent is %q, want %q: the role starts %s, a launcher, and the deck cannot see the agent behind a launcher, so the agent line is the only place the deck learns this role runs pi (issue #691, ADR 0044, issue #779)",
					deckConfigPath, role, agent, deckTesterAgent, piTesterInstalledScript)
			}
		})
	}
}

// deckRoleSetting returns one setting of role from the deck's configuration, or the empty string when the role block
// names it nowhere. The role blocks are split on their table header, and the block named role is the one holder of
// the setting; a setting it does not hold is reported by the test that asked for it.
func deckRoleSetting(t *testing.T, role string, line *regexp.Regexp) string {
	t.Helper()

	const roleHeader = "[[orchestrations.roles]]"

	blocks := strings.Split(readRepoFile(t, deckConfigPath), roleHeader)

	for _, block := range blocks[1:] {
		if !strings.Contains(block, "\nname = \""+role+"\"") {
			continue
		}

		for _, blockLine := range strings.Split(block, "\n") {
			if match := line.FindStringSubmatch(strings.TrimSpace(blockLine)); match != nil {
				return match[1]
			}
		}

		return ""
	}

	t.Fatalf("%s: no role block is named %q", deckConfigPath, role)

	return ""
}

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

// Pins the shell gate leaf's public decision on its own (issue #1047): Allows
// accepts the wrapper's plain commands and the token-absence literal at root /
// alone, and refuses other commands, a compound command and an input past
// InputCap. The audit library and ci/auditgate build on the same decision.
package shellgate_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/ci/internal/shellgate"
)

// shellgateHookInput returns the hook stdin JSON for a Bash command.
func shellgateHookInput(t *testing.T, command string) []byte {
	t.Helper()

	input, err := json.Marshal(map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": command},
	})
	if err != nil {
		t.Fatalf("marshal the hook input: %v", err)
	}

	return input
}

// TestAllows pins a handful of rows of the leaf's decision: the wrapper alone
// and with plain arguments, a plain command outside it, a compound command, the
// exact token-absence literal at root /, the template with its placeholder, and
// an input over the cap.
func TestAllows(t *testing.T) {
	t.Parallel()

	wrapper := "/" + shellgate.WrapperPath
	tokenAbsence := strings.ReplaceAll(shellgate.TokenAbsenceCommand, shellgate.WrapperPlaceholder, wrapper)

	cases := []struct {
		name    string
		command string
		want    bool
	}{
		{name: "the wrapper alone", command: wrapper, want: true},
		{name: "the wrapper with plain arguments", command: wrapper + " git log -1 --format=%H", want: true},
		{name: "a plain ls outside the wrapper", command: "ls /srv/audit/checkout", want: false},
		{name: "a compound command after the wrapper", command: wrapper + " cat a; ls", want: false},
		{name: "the token-absence literal at root", command: tokenAbsence, want: true},
		{name: "the token-absence template with its placeholder", command: shellgate.TokenAbsenceCommand, want: false},
		{name: "an input over the cap", command: wrapper + " cat " + strings.Repeat("a", shellgate.InputCap+1), want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			input := shellgateHookInput(t, tc.command)
			if got := shellgate.Allows(input); got != tc.want {
				t.Errorf("Allows(%s) = %t, want %t: the leaf accepts the wrapper's plain commands and the token-absence literal at root / alone (issue #1047)", input, got, tc.want)
			}
		})
	}
}

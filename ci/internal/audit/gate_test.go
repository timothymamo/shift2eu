// Pins the shell gate's decision over the hook's stdin (issue #1047, ADR 0040's
// model-job amendment): only the command wrapper /srv/audit/bin/audit-exec runs
// through Bash, alone or with plain arguments and <, > or >> redirections, and
// the one token-absence literal at root /. Everything else - a plain read-only
// command, a compound command, a substitution, a variable, an invalid hook
// payload or an oversized input - is refused. The gate's entry program,
// ci/auditgate, only turns this decision into an exit code and one fixed line.
package audit_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/ci/internal/audit"
)

// gateCommandInput returns the hook stdin JSON for a Bash command. The tool
// input carries command alone, as Claude Code's PreToolUse hook delivers it.
func gateCommandInput(t *testing.T, command string) []byte {
	t.Helper()

	return gateHookInput(t, "PreToolUse", "Bash", map[string]any{"command": command})
}

// gateHookInput returns the hook stdin JSON for event and tool with toolInput.
func gateHookInput(t *testing.T, event, tool string, toolInput map[string]any) []byte {
	t.Helper()

	input, err := json.Marshal(map[string]any{
		"hook_event_name": event,
		"tool_name":       tool,
		"tool_input":      toolInput,
	})
	if err != nil {
		t.Fatalf("marshal the hook input: %v", err)
	}

	return input
}

// TestGate pins audit.Gate's accept or refuse decision over the hook's stdin
// (issue #1047): refused rows are every plain read-only command the CLI's
// read-only class runs today, every compound or substituted form, the six
// wrapper-path variants, malformed or oversized hook input, the sandbox escape
// key, and the token-absence literal with one byte changed; allowed rows are the
// wrapper's plain commands, single-quoted metacharacters, the three allowed
// redirections and the exact token-absence literal at root /.
func TestGate(t *testing.T) {
	t.Parallel()

	const wrapper = "/srv/audit/bin/audit-exec"

	tokenAbsence := audit.TokenAbsenceAtRoot
	changedTokenAbsence := strings.Replace(tokenAbsence, "[[ -v", "[[ -V", 1)
	if changedTokenAbsence == tokenAbsence {
		t.Fatalf("the token-absence literal %q holds no %q to change one byte of (issue #1047)", tokenAbsence, "[[ -v")
	}

	overCapCommand := wrapper + " cat " + strings.Repeat("a", 64<<10+1)

	cases := []struct {
		name  string
		input []byte
		want  bool
	}{
		// Plain read-only commands outside the wrapper: today the CLI's
		// read-only class runs them, and the shell gate has to refuse them.
		{name: "a plain ls of the checkout", input: gateCommandInput(t, "ls /srv/audit/checkout"), want: false},
		{name: "a plain cat of the work area", input: gateCommandInput(t, "cat /srv/audit/work/x"), want: false},
		{name: "a plain grep", input: gateCommandInput(t, "grep -r a /srv/audit/checkout"), want: false},
		{name: "plain head", input: gateCommandInput(t, "head"), want: false},
		{name: "plain tail", input: gateCommandInput(t, "tail"), want: false},
		{name: "plain cut", input: gateCommandInput(t, "cut"), want: false},
		{name: "plain wc", input: gateCommandInput(t, "wc"), want: false},
		{name: "a plain git command", input: gateCommandInput(t, "git log -1"), want: false},
		{name: "plain pwd", input: gateCommandInput(t, "pwd"), want: false},
		{name: "plain echo", input: gateCommandInput(t, "echo hi"), want: false},

		// Compound commands, substitutions, variables and redirections the
		// gate refuses.
		{name: "a pipe after the wrapper", input: gateCommandInput(t, wrapper+" cat a | head"), want: false},
		{name: "a semicolon after the wrapper", input: gateCommandInput(t, wrapper+" cat a; ls"), want: false},
		{name: "an && after the wrapper", input: gateCommandInput(t, wrapper+" cat a && ls"), want: false},
		{name: "a command substitution", input: gateCommandInput(t, wrapper+" $(ls)"), want: false},
		{name: "a backtick substitution", input: gateCommandInput(t, wrapper+" cat `ls`"), want: false},
		{name: "a newline in the command", input: gateCommandInput(t, wrapper+" cat a\nls"), want: false},
		{name: "a duplicated stream redirection", input: gateCommandInput(t, wrapper+" cat a >&2"), want: false},
		{name: "a numbered stream redirection", input: gateCommandInput(t, wrapper+" cat a 2>&1"), want: false},
		{name: "a here-string redirection", input: gateCommandInput(t, wrapper+" cat a <<<x"), want: false},
		{name: "a process substitution", input: gateCommandInput(t, wrapper+" cat <(ls)"), want: false},
		{name: "a variable expanded in double quotes", input: gateCommandInput(t, wrapper+` cat "$HOME"`), want: false},
		{name: "an unterminated single quote", input: gateCommandInput(t, wrapper+" cat 'a"), want: false},

		// The six wrapper-path variants of design A2.2.
		{name: "a leading space before the wrapper", input: gateCommandInput(t, " "+wrapper+" cat a"), want: false},
		{name: "an assignment before the wrapper", input: gateCommandInput(t, "FOO=1 "+wrapper+" cat a"), want: false},
		{name: "a relative wrapper name", input: gateCommandInput(t, "audit-exec cat a"), want: false},
		{name: "a dotdot in the wrapper path", input: gateCommandInput(t, "/srv/audit/bin/../bin/audit-exec cat a"), want: false},
		{name: "a quoted wrapper path", input: gateCommandInput(t, `"`+wrapper+`" cat a`), want: false},
		{name: "a wrapper name with an extra character", input: gateCommandInput(t, "/srv/audit/bin/audit-execx cat a"), want: false},

		// Invalid hook stdin: malformed JSON, shapes the gate never accepts and
		// an input over the 64 KiB cap.
		{name: "malformed JSON", input: []byte(`{"hook_event_name":"PreToolUse",`), want: false},
		{name: "a missing command", input: gateHookInput(t, "PreToolUse", "Bash", map[string]any{}), want: false},
		{name: "a non-string command", input: gateHookInput(t, "PreToolUse", "Bash", map[string]any{"command": 42}), want: false},
		{name: "another tool's hook", input: gateHookInput(t, "PreToolUse", "Read", map[string]any{"command": wrapper + " cat a"}), want: false},
		{name: "the sandbox escape key set", input: gateHookInput(t, "PreToolUse", "Bash", map[string]any{"command": wrapper + " cat a", "dangerouslyDisableSandbox": true}), want: false},
		{name: "an input over the cap", input: gateCommandInput(t, overCapCommand), want: false},

		// The one literal besides the wrapper's own commands, and the same
		// literal with one byte changed.
		{name: "the token-absence literal with one byte changed", input: gateCommandInput(t, changedTokenAbsence), want: false},

		// Allowed: the wrapper's own commands, quoting and redirections the
		// design allows, and the exact token-absence literal at root /.
		{name: "the wrapper runs git log", input: gateCommandInput(t, wrapper+" git log -1 --format=%H"), want: true},
		{name: "single-quoted metacharacters", input: gateCommandInput(t, wrapper+" git grep -n -E 'a|b;c'"), want: true},
		{name: "a single output redirection", input: gateCommandInput(t, wrapper+" cat /srv/audit/checks/results/x > /srv/audit/work/y"), want: true},
		{name: "an append output redirection", input: gateCommandInput(t, wrapper+" cat /srv/audit/checks/results/x >> /srv/audit/work/y"), want: true},
		{name: "an input redirection", input: gateCommandInput(t, wrapper+" cat < /srv/audit/checks/results/x"), want: true},
		{name: "the token-absence literal at root", input: gateCommandInput(t, tokenAbsence), want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := audit.Gate(tc.input); got != tc.want {
				t.Errorf("Gate(%s) = %t, want %t: the shell gate accepts only the wrapper's commands and the token-absence literal at root / (issue #1047)", tc.input, got, tc.want)
			}
		})
	}
}

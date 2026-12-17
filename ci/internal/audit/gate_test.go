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
	"github.com/timothymamo/shift2eu/ci/internal/shellgate"
)

// gateCommandInput returns the hook stdin JSON for a Bash command. The tool
// input carries command alone, as Claude Code's PreToolUse hook delivers it.
func gateCommandInput(t *testing.T, command string) []byte {
	t.Helper()

	return gateHookInput(t, "PreToolUse", "Bash", map[string]any{"command": command})
}

// gateRealisticHookInput returns a hook stdin JSON close to the ~1.3 KiB
// payload Claude Code 2.1.348 writes for a Bash call: its own top-level keys,
// objects for effort and context_window, and a tool_input description beside
// the command (issue #1047's offline probe).
func gateRealisticHookInput(t *testing.T, command string) []byte {
	t.Helper()

	input, err := json.Marshal(map[string]any{
		"session_id":      "00000000-0000-4000-8000-000000000001",
		"transcript_path": "/home/runner/.claude/projects/" + strings.Repeat("p", 700) + "/00000000-0000-4000-8000-000000000001.jsonl",
		"cwd":             "/srv/audit/cwd-audit",
		"prompt_id":       "00000000-0000-4000-8000-000000000002",
		"permission_mode": "default",
		"effort":          map[string]any{"level": "high"},
		"model":           map[string]any{"id": "claude-fable-5-2", "display_name": "Claude Fable 5.2"},
		"context_window":  map[string]any{"used_tokens": 12345, "total_tokens": 200000, "remaining_tokens": 187655},
		"hook_event_name": "PreToolUse",
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": command, "description": "Show the most recent commit's full hash"},
		"tool_use_id":     "toolu_010000000000000000000000",
	})
	if err != nil {
		t.Fatalf("marshal the realistic hook input: %v", err)
	}

	return input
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

	overCapCommand := wrapper + " cat " + strings.Repeat("a", shellgate.InputCap+1)
	realistic := gateRealisticHookInput(t, wrapper+" git log -1 --format=%H")
	if len(realistic) < 1024 || len(realistic) > 2048 {
		t.Fatalf("the realistic hook input is %d bytes, want about 1.3 KiB (issue #1047's offline probe)", len(realistic))
	}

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
		{name: "a here-document redirection", input: gateCommandInput(t, wrapper+" cat a << b"), want: false},
		{name: "a read-write redirection", input: gateCommandInput(t, wrapper+" cat a <> b"), want: false},
		{name: "a clobber redirection", input: gateCommandInput(t, wrapper+" cat a >| b"), want: false},
		{name: "a combined output redirection", input: gateCommandInput(t, wrapper+" cat a &> b"), want: false},
		{name: "a tab in the command", input: gateCommandInput(t, wrapper+" cat a\tb"), want: false},
		{name: "a carriage return in the command", input: gateCommandInput(t, wrapper+" cat a\rb"), want: false},
		{name: "a NUL byte in the command", input: gateCommandInput(t, wrapper+" cat a\x00b"), want: false},
		{name: "a non-ASCII byte in the command", input: gateCommandInput(t, wrapper+" cat café"), want: false},
		{name: "a brace expansion", input: gateCommandInput(t, wrapper+" cat {a,b}"), want: false},
		{name: "a bare backslash", input: gateCommandInput(t, wrapper+` cat \`), want: false},
		{name: "a history expansion", input: gateCommandInput(t, wrapper+" cat !a"), want: false},
		{name: "a backslash inside double quotes", input: gateCommandInput(t, wrapper+` cat "a\b"`), want: false},
		{name: "a redirection with no word after it", input: gateCommandInput(t, wrapper+" cat a >"), want: false},
		{name: "a redirection with no space before it", input: gateCommandInput(t, wrapper+" cat a>b"), want: false},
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
		{name: "a duplicate command key", input: []byte(`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"/srv/audit/bin/audit-exec cat a","command":"ls /srv/audit/checkout"}}`), want: false},
		{name: "an other-case Command key", input: []byte(`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"Command":"/srv/audit/bin/audit-exec cat a"}}`), want: false},

		// The one literal besides the wrapper's own commands, and the same
		// literal with one byte changed.
		{name: "the token-absence literal with one byte changed", input: gateCommandInput(t, changedTokenAbsence), want: false},

		// Allowed: the wrapper's own commands, quoting and redirections the
		// design allows, and the exact token-absence literal at root /.
		{name: "the wrapper alone with no arguments", input: gateCommandInput(t, wrapper), want: true},
		{name: "the sandbox escape key set to false", input: gateHookInput(t, "PreToolUse", "Bash", map[string]any{"command": wrapper + " cat a", "dangerouslyDisableSandbox": false}), want: true},
		{name: "a realistic PreToolUse hook payload", input: realistic, want: true},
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

// TestShellGateLeafMatchesTheLayout pins that the pure leaf and the audit's
// layout name one work area and one wrapper path (issue #1047, auditor N3): the
// gate's token-absence template holds the layout's work area, and the literal
// the gate accepts renders the layout's wrapper path, which is the leaf's.
func TestShellGateLeafMatchesTheLayout(t *testing.T) {
	t.Parallel()

	cmd := shellgate.TokenAbsenceCommand
	if want := "/" + audit.WorkDir + "/nonexistent/"; !strings.Contains(cmd, want) {
		t.Errorf("shellgate.TokenAbsenceCommand = %q, want it to contain %q: the gate's token-absence template names the layout's work area (issue #1047)", shellgate.TokenAbsenceCommand, want)
	}

	literal := audit.TokenAbsenceAtRoot
	if want := "/" + shellgate.WrapperPath + " cat "; !strings.Contains(literal, want) {
		t.Errorf("audit.TokenAbsenceAtRoot = %q, want it to contain %q: the gate's token-absence literal renders the layout's wrapper path, which is the leaf's WrapperPath (issue #1047)", literal, want)
	}
}

// Pins the shell gate program's entry (issue #1047): run reads the hook's stdin,
// answers 2 with one fixed stderr line on a refusal, never echoing the command,
// and answers 0 with empty stderr when the gate accepts the command. The tests
// are white-box (package main): ci/auditgate is a main package, so only its own
// test file reaches run.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// hookInput returns the hook stdin JSON for a Bash command.
func hookInput(t *testing.T, command string) string {
	t.Helper()

	input, err := json.Marshal(map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Bash",
		"tool_input":      map[string]any{"command": command},
	})
	if err != nil {
		t.Fatalf("marshal the hook input: %v", err)
	}

	return string(input)
}

// TestRun pins run's exit code and stderr for a refused and an accepted command,
// an input over the cap and a failed read (issue #1047): a refusal is exit 2
// with exactly one line that never contains the command, and an accepted
// command is exit 0 with empty stderr.
func TestRun(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		command string
		// stdin, when set, supplies the reader instead of the command's hook
		// input, so a case can make the read fail or run past the cap.
		stdin    func() io.Reader
		wantCode int
		// wantLine is whether stderr holds the refusal's one fixed line.
		wantLine bool
	}{
		{
			name:     "a command the shell gate refuses",
			command:  "ls /srv/audit/checkout",
			wantCode: 2,
			wantLine: true,
		},
		{
			name:     "a command the wrapper may run",
			command:  "/srv/audit/bin/audit-exec cat /srv/audit/checks/results/x",
			wantCode: 0,
		},
		{
			name:     "an input over the cap",
			command:  "ls /srv/audit/checkout",
			stdin:    func() io.Reader { return strings.NewReader(strings.Repeat("a", 64<<10+1)) },
			wantCode: 2,
			wantLine: true,
		},
		{
			name:     "a failed read of stdin",
			command:  "ls /srv/audit/checkout",
			stdin:    func() io.Reader { return iotest.ErrReader(errors.New("read failed")) },
			wantCode: 2,
			wantLine: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var stdin io.Reader
			if tc.stdin != nil {
				stdin = tc.stdin()
			} else {
				stdin = strings.NewReader(hookInput(t, tc.command))
			}

			var stderr bytes.Buffer

			code := run(stdin, &stderr)
			if code != tc.wantCode {
				t.Errorf("run(%q) = %d, want %d: a refusal exits 2 and an accepted command exits 0 (issue #1047)", tc.command, code, tc.wantCode)
			}

			got := stderr.String()

			if !tc.wantLine {
				if got != "" {
					t.Errorf("run(%q) stderr = %q, want empty: an accepted command exits 0 without printing a decision (issue #1047)", tc.command, got)
				}

				return
			}

			if got != refusalLine {
				t.Errorf("run(%q) stderr = %q, want the one fixed refusal line %q (issue #1047)", tc.command, got, refusalLine)
			}

			if strings.Contains(got, tc.command) {
				t.Errorf("run(%q) stderr = %q, want it to hold nothing of the command: the gate never echoes the command (issue #1047)", tc.command, got)
			}
		})
	}
}

// TestRunRefusalLineIsFixed pins that two different refused commands draw the
// same one stderr line (issue #1047): the line is a fixed sentence, not a text
// built from the command.
func TestRunRefusalLineIsFixed(t *testing.T) {
	t.Parallel()

	commands := []string{
		"ls /srv/audit/checkout",
		"cat /srv/audit/work/x; grep -r a /srv/audit/checkout",
	}

	var first string

	for _, command := range commands {
		var stderr bytes.Buffer

		code := run(strings.NewReader(hookInput(t, command)), &stderr)
		if code != 2 {
			t.Fatalf("run(%q) = %d, want 2: the shell gate refuses a command outside the wrapper (issue #1047)", command, code)
		}

		if first == "" {
			first = stderr.String()

			continue
		}

		if got := stderr.String(); got != first {
			t.Errorf("run(%q) stderr = %q, want %q, the same fixed line the first refusal wrote: the refusal line names nothing of the command (issue #1047)", command, got, first)
		}
	}
}

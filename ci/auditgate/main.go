package main

import (
	"io"
	"os"

	"github.com/timothymamo/shift2eu/ci/internal/shellgate"
)

// exitRefused is the exit code with which Claude Code's PreToolUse hook
// refuses the tool call.
const exitRefused = 2

// refusalLine is the one line a refusal writes: fixed, so nothing of the
// command reaches the model's view of the refusal.
const refusalLine = "audit-gate: refused: run one plain command through /srv/audit/bin/audit-exec\n"

// main runs the gate over the hook's stdin.
func main() {
	os.Exit(run(os.Stdin, os.Stderr))
}

// run reads at most one byte over shellgate.InputCap from stdin and returns
// 0, writing nothing, when shellgate.Allows accepts it, and exitRefused with
// refusalLine on stderr otherwise, a failed read included.
func run(stdin io.Reader, stderr io.Writer) int {
	input, err := io.ReadAll(io.LimitReader(stdin, shellgate.InputCap+1))
	if err == nil && shellgate.Allows(input) {
		return 0
	}

	// A failed write changes nothing: the exit code alone refuses the call.
	_, _ = io.WriteString(stderr, refusalLine)

	return exitRefused
}

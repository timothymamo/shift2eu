// Times pi's refusal patterns in node, the engine that runs them in a pane (issue #958's round 1 audit, finding B1).
//
// The static checks in pienvdenycost_test.go read each pattern's shape and decide whether its cost can grow with the
// command, and Go's own regexp engine compiles the patterns beside them: RE2 does not backtrack, so a shape that costs
// node a hundred seconds compiles and matches here in milliseconds. A command pi is handed can therefore stall a pane
// for minutes with no test in this package seeing it. Round 1's audit measured exactly that on the shape issue #979
// left in `patterns[62]`: `"$(" + 40 blanks` repeated to the extension's 32 KiB bound took 98 s in node, while the
// shape check read the joins as disjoint classes, because a word between two joins may be empty.
//
// So this check runs every pattern of both lists against one adversarial command in node, and holds each pattern to a
// fixed budget. The command is the auditor's: `$(` and forty blanks, repeated to the bound every command pi refuses
// unread, which is the input the substitution arm's empty words and blank joins split combinatorially. A pattern over
// the budget fails the test with its index, its time and the number of bytes, so a later round reads what was measured
// rather than a shape it has to reason about again.
//
// The budget is per pattern and measured in node's own clock around one `test` call, the extension's `re.test(command)`
// without the refusal's other work. A pattern that neither list holds measured over 20 ms at this size when the check
// was written, and the slowest recorded exception of the shape check's table is not exercised by this input: the 1 s
// budget leaves each of them fifty times its measured cost, and it is still a sixtieth of the 98 s the audit found. A
// node that does not finish in three minutes is killed, so the test fails with the pattern's index and the deadline
// instead of hanging; that is the failure the catastrophic shape produces at the sizes above a machine's speed.
//
// The test runs its cases one after the other and does not call t.Parallel: a budget in wall-clock milliseconds is a
// measurement of the machine as well as of the pattern, and a suite that ran these node processes at the same time as
// other packages' would report the load of the machine as a slow pattern. The static check beside it decides the same
// shapes without a clock, which is why it stays the one that runs in every build.
package architecture_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// piPatternTimingScript is the program node runs: it compiles one pattern, times one `test` call on the command in the
// document at process.argv[1], and prints the milliseconds as JSON. The pattern and the command travel in a file, so no
// pattern, quote or backslash of the list is part of a program's text.
const piPatternTimingScript = `
const { readFileSync } = await import("node:fs");
const doc = JSON.parse(readFileSync(process.argv[1], "utf8"));
const re = new RegExp(doc.pattern);
const start = performance.now();
re.test(doc.input);
process.stdout.write(JSON.stringify({ ms: performance.now() - start }));
`

// The bounds of the timing check: the extension refuses a command longer than 32 KiB unread (maxCommandLength), so this
// is the longest command every pattern can be handed; one second of node's clock is the budget a pattern may spend on
// it; and three minutes is when a pattern that has not answered is killed, so a catastrophic one fails the test instead
// of hanging it.
const (
	piPatternTimingCommandLength = 32 * 1024
	piPatternTimingBudget        = time.Second
	piPatternTimingDeadline      = 3 * time.Minute
)

// TestPiEnvDenyPatternsFinishWithinTheNodeTimingBudget times every pattern of both lists in node against one
// adversarial command, and fails a pattern that spends more than the budget on it (issue #958's round 1 audit, finding
// B1). The rows are the lists themselves, so a pattern added anywhere is timed here without a second table to keep.
func TestPiEnvDenyPatternsFinishWithinTheNodeTimingBudget(t *testing.T) {
	nodePath := piNodePathThatRunsTheCases(t)

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	if len(list.Patterns) == 0 || len(list.ReviewerPatterns) == 0 {
		t.Fatalf("%s: patterns holds %d entries and reviewerPatterns %d, so the list one of the two roles runs was never written and this check would time no pattern (issue #784, issue #958)", piEnvDenyListPath, len(list.Patterns), len(list.ReviewerPatterns))
	}

	command := piPatternTimingCommand()

	roles := []struct {
		name     string
		patterns []string
	}{
		{name: "patterns", patterns: list.Patterns},
		{name: "reviewerPatterns", patterns: list.ReviewerPatterns},
	}

	for _, role := range roles {
		for i, pattern := range role.patterns {
			// The subtests run one after the other, so each pattern's time is its own: the budget is a measurement of a
			// single match, and two node processes on the CPU would measure each other.
			t.Run(fmt.Sprintf("%s/%d", role.name, i), func(t *testing.T) {
				elapsed, err := piPatternTiming(t, nodePath, pattern, command)
				if err != nil {
					t.Fatalf("the pattern %d of %s did not answer in node: %v. Every pattern of the list is run by the extension on every bash call, so one that cannot finish is a pane that stops working on a command of %d bytes (issue #958, ADR 0044)",
						i, role.name, err, piPatternTimingCommandLength)
				}

				if elapsed > piPatternTimingBudget {
					t.Errorf("the pattern %d of %s spent %s in node on a command of %d bytes, over the %s budget. The extension tests every pattern on every bash call, so this pattern stalls the pane that runs it, and a command can be crafted to do it on purpose; the shapes the static check reads (pienvdenycost_test.go) are not enough for a shape whose words may be empty, such as the substitution arm of patterns[62] before the audit's rewrite (issue #958, ADR 0044)",
						i, role.name, elapsed, piPatternTimingCommandLength, piPatternTimingBudget)
				}
			})
		}
	}
}

// piPatternTimingCommand returns the adversarial command the audit of issue #958 measured the substitution arm's
// backtracking on: `$(` followed by forty blanks, repeated to the extension's bound. Every pattern that looks into a
// substitution, a backtick or a process substitution reads a command of blanks the way the shell could split it, and a
// word between two blank joins may be empty, so the engine has more ways to split the same text than any input of
// ordinary words gives it.
func piPatternTimingCommand() string {
	return strings.Repeat("$("+strings.Repeat(" ", 40), piPatternTimingCommandLength/(2+40)+1)[:piPatternTimingCommandLength]
}

// piPatternTiming times one pattern on one command in node, and returns how long the `test` call took. The command
// travels in a file, node's environment is the allow list the load cases use, and the deadline is the test's own, so a
// pattern that backtracks catastrophically is killed rather than left to run.
func piPatternTiming(t *testing.T, nodePath, pattern, command string) (time.Duration, error) {
	t.Helper()

	doc, err := json.Marshal(struct {
		Pattern string `json:"pattern"`
		Input   string `json:"input"`
	}{Pattern: pattern, Input: command})
	if err != nil {
		t.Fatalf("encode the pattern %q of %s: %v", pattern, piEnvDenyListPath, err)
	}

	patternPath := filepath.Join(t.TempDir(), "pattern.json")

	if err := os.WriteFile(patternPath, doc, 0o600); err != nil {
		t.Fatalf("write the pattern %q of %s: %v", pattern, piEnvDenyListPath, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), piPatternTimingDeadline)
	defer cancel()

	cmd := exec.CommandContext(ctx, nodePath, "--input-type=module", "-e", piPatternTimingScript, patternPath)
	cmd.Dir = repositoryRoot(t)
	cmd.Env = piNodeEnv()

	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return 0, fmt.Errorf("node did not finish within %s: %w", piPatternTimingDeadline, ctx.Err())
	}

	if err != nil {
		return 0, fmt.Errorf("node could not run the pattern: %w\n%s", err, out)
	}

	var said struct {
		MS float64 `json:"ms"`
	}

	if err := json.Unmarshal(out, &said); err != nil {
		return 0, fmt.Errorf("node answered %q, which is no timing: %w", out, err)
	}

	return time.Duration(said.MS * float64(time.Millisecond)), nil
}

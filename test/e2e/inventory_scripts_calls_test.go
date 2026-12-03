//go:build e2e

package e2e_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/internal/cloudreadonly"
)

// This file holds the checks every source's fake-CLI rows share, over the calls
// a fake answered: whether a run made one, how a failure names them, and the
// read-only allow list. Each source's run record holds its own call type —
// awsCall, gcpCall — which implements cliCall (inventory_scripts_test.go), so
// one check serves the AWS rows, the GCP rows and the Azure rows alike.
//
// The checks are generic and this file imports no os/exec for that reason:
// test/lint's TestE2ETestsSetExecEnv refuses a generic function in a file that
// runs commands, since a generic could build or hold one the check cannot
// follow (issue #195).

// cliCall is one call a fake cloud CLI answered, as a source's run records it:
// the CLI's name, its arguments and how a failure names the call.
type cliCall interface {
	// cli is the CLI the fake stands in for: aws, gcloud or az.
	cli() string
	// arguments are the call's arguments, the CLI's own name left out.
	arguments() []string
	// String returns the call as a reader names it.
	String() string
	// logLine names the call as the fake's log holds it, with whatever its
	// source's environment adds to a call (the AWS region).
	logLine() string
}

// assertCallsAllowed holds every call of a run to the shared read-only allow
// list, naming the call that is not on it (CLAUDE.md rule 1).
func assertCallsAllowed[C cliCall](t *testing.T, calls []C) {
	t.Helper()

	for _, call := range calls {
		if _, ok := cloudreadonly.Allowed(call.cli(), call.arguments()); !ok {
			t.Errorf("the script ran `%s %s`, which is not on the read-only allow list (test/internal/cloudreadonly): the fake answers only a read, and a script that names another command is no read the guide may run (CLAUDE.md rule 1)",
				call.cli(), call.String())
		}
	}
}

// callIndex returns the position of the first call whose command path is path,
// and -1 for a run that made none.
func callIndex[C cliCall](calls []C, path string) int {
	for i, call := range calls {
		if strings.HasPrefix(call.String(), path+" ") || call.String() == path {
			return i
		}
	}

	return -1
}

// hasCall reports whether the run made a call whose command path is path.
func hasCall[C cliCall](calls []C, path string) bool {
	for _, call := range calls {
		if strings.HasPrefix(call.String(), path+" ") || call.String() == path {
			return true
		}
	}

	return false
}

// hasCallArgs reports whether the run made a call whose command path is path
// and whose arguments hold every one of args.
func hasCallArgs[C cliCall](calls []C, path string, args ...string) bool {
	for _, call := range calls {
		if call.String() != path && !strings.HasPrefix(call.String(), path+" ") {
			continue
		}

		holds := true

		for _, want := range args {
			if !slices.Contains(call.arguments(), want) {
				holds = false

				break
			}
		}

		if holds {
			return true
		}
	}

	return false
}

// callStrings returns the calls as a reader names them, for a failure message.
func callStrings[C cliCall](calls []C) []string {
	out := make([]string, len(calls))

	for i, call := range calls {
		out[i] = call.logLine()
	}

	return out
}

// parseFakeCallLog reads a fake CLI's call log for readFakeGCloudCalls and
// readFakeAZCalls — one `call` line, then one `arg` line per argument, every
// line one kind and one value separated by a tab — and belongs here, beside the
// other generic helpers, because the fakes' files run commands and a generic
// function in one of them is what test/lint's TestE2ETestsSetExecEnv refuses
// (issue #195). A malformed line fails the test: the fakes write the log for the
// rows' checks alone, so a line they cannot read is a call silently missing from
// every list, which is how an absence row and the read-only allow list once
// passed over no calls at all.
//
// The fakes write an argument's backslashes twice and its newlines as \n, so an
// argument the guide passes over several lines stays one line of the log; the
// value is put back together here.
func parseFakeCallLog[C any](t *testing.T, cli, log string, addArg func(call *C, arg string)) []C {
	t.Helper()

	unescape := strings.NewReplacer(`\\`, `\`, `\n`, "\n")

	var (
		calls   []C
		current *C
	)

	for i, line := range strings.Split(log, "\n") {
		if line == "" {
			continue
		}

		kind, value, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("line %d of the fake %s call log = %q, want <kind>\\t<value>: the fake writes every line that way, and a line without its tab is a call no row sees", i+1, cli, line)
		}

		switch kind {
		case "call":
			var call C

			calls = append(calls, call)
			current = &calls[len(calls)-1]
		case "arg":
			if current == nil {
				t.Fatalf("line %d of the fake %s call log = %q, want it after a `call` line: an argument belongs to the call before it", i+1, cli, line)
			}

			addArg(current, unescape.Replace(value))
		default:
			t.Fatalf("line %d of the fake %s call log = %q, want a `call` or an `arg` line", i+1, cli, line)
		}
	}

	return calls
}

// wantCallsRecorded holds a run to making at least want calls the fake answered.
// A row that reads the calls a run made, and the read-only allow list over them,
// passes over an empty list: a log the parser reads as nothing is a call log no
// row sees, so the run this guard names (the default run, which makes every
// collect call the guide gives) has to record a count well above zero.
func wantCallsRecorded[C cliCall](t *testing.T, calls []C, want int) {
	t.Helper()

	if len(calls) < want {
		t.Fatalf("the run recorded %d calls the fake answered, want at least %d: a shorter log leaves the rows and the read-only allow list passing over calls they never saw\ncalls = %v",
			len(calls), want, callStrings(calls))
	}
}

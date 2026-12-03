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

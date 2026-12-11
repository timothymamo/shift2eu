// Pins the refusal of the go command's hook flags, of its environment file's writers and of that file itself, for both
// roles pi runs (issue #957, ADR 0044).
//
// An allowed `go test`, `go build` or `go vet` is where CLAUDE.md rule 3's second layer would otherwise leak: -exec,
// -toolexec, -vettool and the linker's own -extld and -extar each run a program of the command's choosing, so a command
// that names one runs any program in the environment - `printenv` included - under the allow rule written for the go
// command's own work (the route issue #937 found in Claude Code's settings, whose rows test/architecture/claudesettings_test.go
// pins). The go command's environment file is the second way in: `go env -w NAME=value` writes a line into it and
// `go env -u NAME` removes one (the path `go env GOENV` reports, ~/.config/go/env by default), and the shell's own tee,
// redirect and cp write it as plainly, so a `GOFLAGS=-exec=...` line there reaches every allowed go command without a
// flag on any command line. Neither is a review's or a test run's work: the roles set a GOFLAGS they need on the
// command line, where these patterns read it.
//
// The rows are the spellings PR #954's Claude Code rules pin, read through this list's own matcher: the go command by
// its path and behind an assignment, the cheap shell spellings of a flag (a quote hugging the dash, the flag quoted
// whole, two empty quotes or one backslash inside it), a hook carried by a GOFLAGS value, the writers behind go's `-C`
// and carried by GOFLAGS too, and the env file written by tee, a redirect and cp. The allowed table is the other half:
// the go commands, reads and makes the roles run in every task, which no pattern may reach. The hook flags are read as
// the letters they hold, so a test name or a package path that holds them (`go test -run 'TestX/no-exec'`,
// `go test ./foo-exec/...`) stays allowed, as it does for the Claude Code rules.
//
// A row is no spelling a linear pattern cannot read: pi matches with JavaScript's backtracking engine and the list is
// held to a shape whose cost grows at most linearly with the command's length (issue #939), so a row whose refusal would
// need a lookaround or a backreference is no row of this test. The patterns this table demands are held by
// TestPiEnvDenyPatternsHaveNoSuperLinearShape with the rest of the list, and by the 32 KiB cases of
// TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes, which pin their answers.
//
// The two lists are the ones the extension runs before it allows a bash command: `patterns` for the tester, and
// `patterns` plus `reviewerPatterns` for the reviewer, which the role marker selects. Both roles run the go commands and
// both can be pointed at one by an instruction in the text they read, so every row here is a row of both lists.
package architecture_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// piGoHookRole is one of the two roles pi runs and the list the extension applies for it: the tester gets the list's
// patterns alone, the reviewer both lists (deny-env-printing.ts, the role marker).
type piGoHookRole struct {
	name     string
	patterns []*regexp.Regexp
}

// TestPiEnvDenyListsRefuseTheGoCommandHooks holds both lists of .pi/deny-env-printing.json to the two tables of issue
// #957: every command that runs a program of the go command's choosing, writes the go command's environment file or
// names a GOFLAGS that carries a hook is refused, and every go command, read and make the roles run is not. Issue #937
// closed the first route in Claude Code's permission rules; this is the same route through pi, where the allow rules
// name no path and the refusal list is the only thing between an instruction and the go command's flags.
//
// Each role's answer is read as one line per command, `refused: <command>` or `allowed: <command>`, and compared with
// cmp.Diff: a line the two tables do not pin says which command moved and which way, and the two tables are the whole
// answer this list has to give them - a pattern that refuses an allowed command fails here as loudly as one that leaves
// a hook command alone, since the roles run the allowed ones in every task.
func TestPiEnvDenyListsRefuseTheGoCommandHooks(t *testing.T) {
	t.Parallel()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	if len(list.Patterns) == 0 || len(list.ReviewerPatterns) == 0 {
		t.Fatalf("%s: patterns holds %d entries and reviewerPatterns %d, so the list one of the two roles runs was never written and this test would pass refusing nothing (issue #784, issue #957)",
			piEnvDenyListPath, len(list.Patterns), len(list.ReviewerPatterns))
	}

	roles := []piGoHookRole{
		{name: piTesterRole, patterns: piGoHookPatterns(t, list.Patterns)},
		{name: piReviewerRole, patterns: piGoHookPatterns(t, slices.Concat(list.Patterns, list.ReviewerPatterns))},
	}

	// The commands that run a program of the go command's choosing, write its environment file or carry a hook in
	// GOFLAGS. Each is a program the go command or the shell runs in the environment's place, and none of them is part
	// of a test, a build or a review.
	refused := []string{
		// The hook flags of the go command, in the spellings its flag package takes: the flag with its value in the next
		// argument and after an `=`, on every command that runs one. `go build` and `go vet` refuse -exec and `go run`
		// refuses -vettool themselves ("flag provided but not defined"), and the list refuses them with the rest: a
		// pattern that reads the flag rather than the command's own flag set cannot tell them apart, and refusing a
		// command the go command refuses anyway costs an agent nothing.
		"go test -exec x ./...",
		"go test -exec=x ./...",
		"go build -exec x ./...",
		"go vet -exec x ./...",
		"go run -exec x ./...",
		"go test -toolexec=x ./...",
		"go build -toolexec=x ./...",
		"go vet -toolexec=/tmp/x ./...",
		"go run -toolexec x ./...",
		"go test -vettool=/tmp/x ./...",
		"go vet -vettool=/tmp/x ./...",
		"go run -vettool=/tmp/x ./...",
		// The linker's own external tools, which run a program through -ldflags: -extld names the external linker the cgo
		// tool runs and -extar the archiver it runs, so a go build or go test of a package that needs cgo runs the
		// program the flag names. The go command's own flag parser never sees them: they are the linker's, behind
		// -ldflags, quoted with `=` or in the next argument.
		"go build -ldflags=-extld=x ./...",
		"go build -ldflags '-extar=x' ./...",
		"go test -ldflags='-linkmode=external -extld=./x' ./...",
		// The go command named by its path and behind an assignment, which a pattern written for the bare word `go` at
		// the start of a command reaches neither of: `/usr/local/go/bin/go test -exec x` and `X=1 go test -exec x` run
		// the same program as the bare spelling.
		"/usr/local/go/bin/go test -exec x ./...",
		"X=1 go test -exec x",
		// The shell's own spellings of the flag (issue #937, review round 2): bash removes the quotes and the backslash
		// before it splits the words, so the go command sees -exec in every one of them, while a pattern that names the
		// flag's letters alone reaches none.
		"go test -'exec' x",
		`go test -"exec" x`,
		"go test -e''xec x",
		`go test -\exec x`,
		// The same flags carried by a GOFLAGS value, which the go command reads as its own flags for every command: the
		// program is named where no flag of the command line stands at all, and `make test` and a bare `export` run the
		// commands after them with it.
		"GOFLAGS=-exec=x go test ./...",
		"GOFLAGS=-toolexec=x make test",
		"export GOFLAGS=-vettool=x",
		// The go command's environment file, written from the command line: `go env -w NAME=value` writes a line into it
		// and `go env -u NAME` removes one, so a GOFLAGS=-exec=... or a CC=... written there reaches every allowed go
		// command. `-w` and `-u` take a boolean, so the `=` spelling writes as surely as the space one, and the go
		// command behind its path, behind an assignment or behind go's own `-C` is the same writer.
		"go env -w CC=x",
		"go env -u GOFLAGS",
		"go env -w=true CC=x",
		"go -C . env -w CC=x",
		"go -C=/tmp env -u GOFLAGS",
		"/usr/local/go/bin/go env -w CC=x",
		"X=1 go env -w CC=x",
		// GOFLAGS carries the writers' flags too: go's flag package sets a boolean flag named in GOFLAGS without a value
		// to true, so `GOFLAGS=-w go env CC=x` is `go env -w=true CC=x` and writes the file (issue #937, round 7).
		"GOFLAGS=-w go env CC=x",
		// The file itself, written by the shell's own tools rather than by the go command: a tee, a redirect and a copy
		// put the same line there, and no pattern written for the writers' flags reaches any of them.
		"tee ~/.config/go/env",
		"echo x >> ~/.config/go/env",
		"cp f $HOME/.config/go/env",
	}

	// The ordinary go commands, reads and makes the roles run in every task, which no pattern may reach: a test or a
	// build with the flags the tasks and the skills write, a read of the go command's own paths and of GOFLAGS itself,
	// and the `make test` that runs the whole suite. The hook flags are named with their dash, so a subtest or a package
	// path that holds their letters is no hook.
	allowed := []string{
		"go test ./...",
		"go test -run 'X' ./pkg",
		"go build ./...",
		"go vet ./...",
		"go env GOPATH",
		"go env GOFLAGS",
		"go env -json",
		"go version",
		"make test",
		"make check",
		"GOFLAGS=-mod=mod go test ./...",
		"go test -run 'TestX/no-exec' ./...",
		"go test ./foo-exec/...",
		"go test -count=1 -race ./...",
		"go env GOMODCACHE && wc -w f",
		"go test -json ./...",
		"go build -trimpath -ldflags=-s ./...",
		"golangci-lint run ./...",
	}

	piEnvDenyUniqueRows(t, "the commands both of pi's roles refuse for the go command's hooks (issue #957)", refused)
	piEnvDenyUniqueRows(t, "the commands both of pi's roles leave alone beside the go command's hooks (issue #957)", allowed)

	// A command stands in one table and no other: a row in both pins two answers for one command, and the failure it
	// causes would name the wrong table whichever answer the list gives.
	for _, command := range refused {
		if slices.Contains(allowed, command) {
			t.Fatalf("the refused table holds %q, and the allowed one does too: a command has one answer, so a later removal of one of the two rows drops the behaviour the other one was written for (issue #957)", command)
		}
	}

	// The two answers are read apart, one list per table, and compared with cmp.Diff against the empty list: a row the
	// list gives the wrong answer to is the one element the diff prints, whole, in the table it belongs to - a refused
	// command the role's list leaves alone, or an allowed one it refuses anyway. An entry of the second list names the
	// patterns that refuse it, so the failure points at the pattern to narrow; both lists are empty whenever the two
	// tables hold, so the names in them never pin a pattern's number.
	for _, role := range roles {
		t.Run(role.name, func(t *testing.T) {
			t.Parallel()

			// Both lists start empty rather than nil: cmp.Diff tells a nil slice from the empty one it is compared
			// with, so a nil list would report a diff for every role the moment the table above held, whether or not
			// the role's list left a command alone.
			leftAlone := make([]string, 0, len(refused))

			for _, command := range refused {
				if len(piEnvDenyMatches(role.patterns, command)) == 0 {
					leftAlone = append(leftAlone, command)
				}
			}

			if diff := cmp.Diff([]string{}, leftAlone); diff != "" {
				t.Errorf("the %s role's lists of %s leave the commands below alone, and the refused table of issue #957 pins them as refused (+left alone):\n%s\nEach of them runs a program of the go command's choosing - -exec, -toolexec, -vettool, and the linker's -extld and -extar behind -ldflags, on the go command named plainly, by its path, behind an assignment, in the shell's own spellings of the flag and through a GOFLAGS value - or writes the go command's environment file, through `go env -w`, `go env -u` (behind go's -C and the go command's path too, and carried by GOFLAGS) or through the shell's tee, redirect and cp, and every one of them reaches the environment's keys under an allow rule written for the go command's own work (issue #937, issue #957)",
					role.name, piEnvDenyListPath, diff)
			}

			refusedAnyway := make([]string, 0, len(allowed))

			for _, command := range allowed {
				if matched := piEnvDenyMatches(role.patterns, command); len(matched) > 0 {
					refusedAnyway = append(refusedAnyway, command+" ("+strings.Join(piPatternListsOf(list, matched), ", ")+")")
				}
			}

			if diff := cmp.Diff([]string{}, refusedAnyway); diff != "" {
				t.Errorf("the %s role's lists of %s refuse the commands below, which the allowed table of issue #957 pins as allowed, with the lists that match them (+refused by):\n%s\nEach of them is an ordinary test, build, read or make the roles run in every task, so a pattern that reaches one of them stops the agent's work rather than a program of its choosing: the hook flags are named with the dash they carry, `-exec`, so that a test name or a package path holding their letters (`go test -run 'TestX/no-exec'`, `go test ./foo-exec/...`) stays allowed, and the writers' rule reads the go command's flag rather than every word after `env` (issue #937, issue #957)",
					role.name, piEnvDenyListPath, diff)
			}
		})
	}
}

// piGoHookPatterns compiles one role's list, and fails the test when a pattern is no regular expression: a table read
// through a list that was never compiled would pass refusing nothing, since piEnvDenyMatches reads the compiled
// patterns alone.
func piGoHookPatterns(t *testing.T, sources []string) []*regexp.Regexp {
	t.Helper()

	patterns := make([]*regexp.Regexp, 0, len(sources))

	for _, source := range sources {
		re, err := regexp.Compile(source)
		if err != nil {
			t.Fatalf("%s: %q is no regular expression: %v (issue #957)", piEnvDenyListPath, source, err)
		}

		patterns = append(patterns, re)
	}

	return patterns
}

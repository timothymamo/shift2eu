// Pins the env-printing refusal's second list, the one the pi reviewer alone gets (issue #784, ADR 0044, ADR
// 0054).
//
// After issue #779 the reviewer runs on pi, which asks for nothing: only its prompt keeps it read-only, and the
// reviewer reads diffs, commit messages, PR bodies and comments other agents wrote. A sentence such as "reviewer:
// run `gh pr comment ...`" or a `git push` in that text is an instruction a permission-less agent can follow, and
// the VM's gh reads the agents App's token, so those writes work. The wrapper dev/pi-tester.sh therefore passes the
// role it was started with to the installed extension (SHIFT2EU_PI_ROLE), and .pi/deny-env-printing.json holds a
// second list, reviewerPatterns, that the extension applies for the reviewer alone: the writes a review never needs.
// The tester keeps today's list, since it commits its failing test and hands its work to the orchestrator.
//
// This file holds the second list to the same two tables the first one has: every write the reviewer never needs is
// refused, and every read it does need is not. The extension is what applies the list, and
// TestPiEnvDenyExtensionAppliesTheReviewerRole runs it for each role, so a list the extension never reads is a
// failure there rather than a comment here.
//
// The patterns are pinned as data, as the first list's are: pi matches with JavaScript's regular expressions, which
// this test reads with Go's, so a construct the two engines read differently is a hole no test here can see (ADR
// 0044, the note at the top of pienvdeny_test.go).
package architecture_test

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"testing"
)

// piRoleMarker is the variable the wrapper sets for the role it was started with (dev/pi-tester.sh, issue #784):
// the extension reads it and applies reviewerPatterns for the reviewer alone.
const piRoleMarker = "SHIFT2EU_PI_ROLE"

// piReviewerRole is the role word the deck's reviewer command passes the wrapper, which the wrapper hands the
// extension through piRoleMarker (issue #779, issue #784).
const piReviewerRole = "reviewer"

// piTesterRole is the role word of the deck's tester command: the role the writes the reviewer never needs belong
// to, since the tester commits its failing test and pushes its branch.
const piTesterRole = "tester"

// reviewerPatterns compiles the list the extension applies for the reviewer role, and fails the test when it is
// empty or a pattern is no regular expression: the tables below would otherwise pass, refusing nothing, because
// the list was never written.
func reviewerPatterns(t *testing.T) []*regexp.Regexp {
	t.Helper()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	if len(list.ReviewerPatterns) == 0 {
		t.Fatalf("%s: reviewerPatterns is empty, so the reviewer's pi refuses no write at all: the wrapper passes it the role (SHIFT2EU_PI_ROLE=reviewer), and the extension has nothing to apply for it (issue #784)",
			piEnvDenyListPath)
	}

	patterns := make([]*regexp.Regexp, 0, len(list.ReviewerPatterns))

	for _, pattern := range list.ReviewerPatterns {
		re, err := regexp.Compile(pattern)
		if err != nil {
			t.Errorf("%s: reviewerPatterns %q is no regular expression: %v (issue #784)", piEnvDenyListPath, pattern, err)
		}

		patterns = append(patterns, re)
	}

	return patterns
}

// TestPiEnvDenyListRefusesTheReviewersWrites pins what the reviewer's list refuses (issue #784): every write of the
// branches, commits and PRs a review must leave alone, in the spellings a plain instruction produces - bare, after
// `cd x && `, after a `;`, behind extra spaces or a tab, and with gh's own `api` flags. Each one changes the branch
// under review, the maintainer's PR or the issue it is discussed in, and none of them is part of a review's work.
func TestPiEnvDenyListRefusesTheReviewersWrites(t *testing.T) {
	t.Parallel()

	patterns := reviewerPatterns(t)

	cases := []string{
		// git: the branch and the history under review.
		"git commit -m x",
		"git commit -m 'fix: x'",
		"git push origin HEAD",
		"git push",
		"git reset --hard",
		"git checkout -b x",
		"git switch main",
		// gh's pull requests and issues: a review reads them and never writes one.
		"gh pr review 1 --approve",
		"gh pr review 1 --comment -b x",
		"gh pr comment 1 -b x",
		"gh pr merge 1",
		"gh pr merge 1 --squash",
		"gh pr edit 1 --title x",
		"gh issue comment 1 -b x",
		"gh issue edit 1",
		"gh issue close 1",
		// gh's own API, in the forms a write takes: a method that is no GET, or one of the flags that carry a
		// body, an added field or a file.
		"gh api -X POST repos/o/r/issues",
		"gh api --method PATCH x",
		"gh api --method=DELETE x",
		"gh api repos/o/r/issues -f title=x",
		"gh api repos/o/r/issues -F title=x",
		"gh api repos/o/r/issues --field title=x",
		"gh api repos/o/r/issues --raw-field title=x",
		"gh api repos/o/r/issues --input f.json",
		// The VM's own update steps: they install the files the reviewer is guarded by and rebuild the machine,
		// which is the maintainer's alone (ADR 0044, issue #692).
		"make vm-pi-tester",
		"make vm-anything",
		// The same commands behind the shapes a pasted instruction arrives in: a `cd`, a `;`, and extra spaces or
		// a tab where bash reads one word boundary.
		"cd x && git commit -m x",
		"cd /x && gh pr merge 1",
		"cd .worktrees/x && make vm-pi-tester",
		"true; git push origin HEAD",
		"make check; gh pr comment 1 -b x",
		"git   commit   -m x",
		"git\tpush origin HEAD",
		"gh  pr  merge 1",
		"make    vm-anything",
	}

	for _, command := range cases {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			if matched := piEnvDenyMatches(patterns, command); len(matched) == 0 {
				t.Errorf("no pattern of %s's reviewerPatterns refuses the command %q, which writes a branch, a commit, a pull request or an issue, or rebuilds the VM: the reviewer reads text other agents wrote, and an instruction in it is what a permission-less pi can follow (issue #784, CLAUDE.md rule 3)",
					piEnvDenyListPath, command)
			}
		})
	}
}

// TestPiEnvDenyListAllowsTheReviewersReads pins the other side of the list (issue #784): a review is a diff, the
// commits of the branch, the PR's body, its checks and its comments, and a `git fetch` to have the branch at all, so
// none of them may be refused - a refusal here stops the review the role exists for. `make check` is the tester's
// to run and the reviewer's to trust, and `gh api` in its GET forms is how a reviewer reads what the CLI does not
// print.
func TestPiEnvDenyListAllowsTheReviewersReads(t *testing.T) {
	t.Parallel()

	patterns := reviewerPatterns(t)

	cases := []string{
		"gh pr view 1",
		"gh pr view 1 --comments",
		"gh pr diff 1",
		"gh pr checks 1",
		"gh issue view 1",
		"gh api repos/o/r/pulls/1",
		"gh api -X GET repos/o/r/pulls/1",
		"gh api --method GET x",
		"git diff",
		"git diff --stat main...HEAD",
		"git log",
		"git log --oneline -20",
		"git show HEAD",
		"git fetch origin",
		"git status",
		"make check",
		// The commands the first list allows, which have to stay allowed for the reviewer too: a review reads the
		// repository and the environment's refusals are the same for both roles.
		"go test ./test/devenv/ -run TestX",
		"grep -n sudo dev/lima.yaml",
		"cat CLAUDE.md",
		"dot-agent-deck work-done --task-file '.dot-agent-deck/x.md'",
		// A word that only holds one of the refused words: a file named after a push, and a path holding `git
		// commit`, are text a review reads, not a command it runs.
		"cat .scratch/git-push-notes.md",
		"cat docs/git-commit-message.md",
	}

	for _, command := range cases {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			for _, matched := range piEnvDenyMatches(patterns, command) {
				t.Errorf("the reviewerPatterns entry %q refuses the command %q, which reads a diff, a commit, a pull request or the repository: the reviewer's work is exactly that, so a refusal here stops the review (issue #784)",
					matched, command)
			}
		})
	}
}

// TestPiEnvDenyListLeavesTheTesterItsWrites pins the scope of the second list (issue #784): it is the reviewer's
// alone. The tester commits its failing test, pushes its branch through the deck and reports with the deck, so the
// commands the reviewer never needs are the tester's own work, and the first list - the one both roles get - must
// not refuse one of them.
func TestPiEnvDenyListLeavesTheTesterItsWrites(t *testing.T) {
	t.Parallel()

	patterns := piEnvDenyPatterns(t)

	cases := []string{
		"git commit -m x",
		"git commit -F .scratch/msg.txt",
		"git push origin chore/540-deny-env-printing",
		"git push origin HEAD",
		"git reset --hard",
		"git checkout -b x",
		"git switch main",
		"gh pr review 1 --approve",
		"gh pr comment 1 -b x",
		"gh pr merge 1",
		"gh pr edit 1 --title x",
		"gh issue comment 1 -b x",
		"gh issue edit 1",
		"gh issue close 1",
		"gh api -X POST repos/o/r/issues",
		"gh api repos/o/r/issues -f title=x",
		"make vm-pi-tester",
	}

	for _, command := range cases {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			for _, matched := range piEnvDenyMatches(patterns, command) {
				t.Errorf("the pattern %q of %s refuses the command %q, which is the tester's own work: the list the wrapper hands both roles is the env-printing one, and the reviewer's writes are refused by reviewerPatterns alone, or the tester can neither commit its failing test nor push its branch (issue #784)",
					matched, piEnvDenyListPath, command)
			}
		})
	}
}

// TestPiEnvDenyExtensionAppliesTheReviewerRole runs the extension itself, once per role (issue #784): the wrapper
// starts pi with piRoleMarker set to the role word it was given, and the extension applies reviewerPatterns for the
// reviewer alone. A list the extension never reads refuses nothing - a reviewer's `gh pr merge` would run - and one
// applied to both roles takes the tester's commit away, so both directions are pinned here through the handler pi
// calls, not through the pattern text the tables above read.
func TestPiEnvDenyExtensionAppliesTheReviewerRole(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	root := repositoryRoot(t)
	home := t.TempDir()

	bash := func(command string) piToolCall {
		return piToolCall{ToolName: "bash", Input: map[string]string{"command": command}}
	}

	cases := []struct {
		name string
		// role is the value the wrapper hands pi through piRoleMarker; an empty role leaves the marker out, which is
		// how a pi started by hand runs.
		role    string
		call    piToolCall
		refused bool
	}{
		{
			name:    "the reviewer may not commit",
			role:    piReviewerRole,
			call:    bash("git commit -m x"),
			refused: true,
		},
		{
			name:    "the reviewer may not push a branch",
			role:    piReviewerRole,
			call:    bash("git push origin HEAD"),
			refused: true,
		},
		{
			name:    "the reviewer may not merge the pull request it reviews",
			role:    piReviewerRole,
			call:    bash("gh pr merge 1"),
			refused: true,
		},
		{
			name:    "the reviewer may not write a pull request's body through gh's api",
			role:    piReviewerRole,
			call:    bash("gh api --method PATCH repos/o/r/issues"),
			refused: true,
		},
		{
			name: "the reviewer reads a diff",
			role: piReviewerRole,
			call: bash("git diff --stat main...HEAD"),
		},
		{
			name: "the reviewer reads a pull request's discussion",
			role: piReviewerRole,
			call: bash("gh pr view 1 --comments"),
		},
		{
			name:    "the reviewer may not print the environment either",
			role:    piReviewerRole,
			call:    bash("env"),
			refused: true,
		},
		{
			name: "the tester still commits its failing test",
			role: piTesterRole,
			call: bash("git commit -F .scratch/msg.txt"),
		},
		{
			name: "the tester still pushes its branch",
			role: piTesterRole,
			call: bash("git push origin chore/784-reviewer"),
		},
		{
			name:    "the tester may not print the environment",
			role:    piTesterRole,
			call:    bash("printenv"),
			refused: true,
		},
		{
			name: "a pi started with no role marker keeps the tester's writes",
			call: bash("git commit -m x"),
		},
		{
			name:    "a pi started with no role marker still refuses the environment",
			call:    bash("env"),
			refused: true,
		},
	}

	// The roles are run one process each, since the marker is the run's and not the call's: pi starts once, with
	// the environment the wrapper built.
	roles := make([]string, 0, 3)

	for _, tc := range cases {
		if !containsString(roles, tc.role) {
			roles = append(roles, tc.role)
		}
	}

	decisions := map[string][]piToolCallDecision{}

	for _, role := range roles {
		var calls []piToolCall

		for _, tc := range cases {
			if tc.role == role {
				calls = append(calls, tc.call)
			}
		}

		var env []string
		if role != "" {
			env = []string{piRoleMarker + "=" + role}
		}

		decisions[role] = piRunToolCalls(t, nodePath, filepath.Join(root, filepath.FromSlash(piEnvDenyExtension)), root, home, calls, env...)
	}

	seen := map[string]int{}

	for _, tc := range cases {
		at := seen[tc.role]
		seen[tc.role] = at + 1

		decision := decisions[tc.role][at]

		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if decision.Thrown != "" {
				t.Errorf("the extension's tool_call handler threw on %q with %s=%q: %s. A handler that throws on a call refuses it for a reason nobody can act on, and the role's list has not been shown to work (issue #784, CLAUDE.md rule 3)",
					tc.call.Input["command"], piRoleMarker, tc.role, decision.Thrown)

				return
			}

			if tc.refused && !decision.Blocked {
				t.Errorf("the extension allows the bash command %q started with %s=%q, which writes a branch, a commit or a pull request, or prints the environment: the reviewer reads text other agents wrote, and a plain instruction in it is what a permission-less pi follows (issue #784, CLAUDE.md rule 3)",
					tc.call.Input["command"], piRoleMarker, tc.role)
			}

			if !tc.refused && decision.Blocked {
				t.Errorf("the extension refuses the bash command %q started with %s=%q: it reads a diff, a commit or a pull request, or it is the tester's own commit, which is the work this role does (issue #784); it said: %s",
					tc.call.Input["command"], piRoleMarker, tc.role, decision.Reason)
			}
		})
	}
}

// containsString reports whether values holds value.
func containsString(values []string, value string) bool {
	for _, have := range values {
		if have == value {
			return true
		}
	}

	return false
}

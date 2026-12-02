package architecture_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// cacheAction is actions/cache's repository and the reader's name for it: any step that uses it, at any ref
// of it, uses the Actions cache.
const cacheAction = "actions/cache"

// usesTheActionsCache reports whether action, a uses: repository as workflowSteps reads it (lower case,
// without its ref), is the cache action or one of its subactions: actions/cache/restore and
// actions/cache/save are the same action's code, and a restore or a save alone saves or restores an entry
// just the same.
func usesTheActionsCache(action string) bool {
	return action == cacheAction || strings.HasPrefix(action, cacheAction+"/")
}

// codeqlInitAction is GitHub's CodeQL initialisation action, the one step whose dependency-caching input
// turns the Actions cache on when the input is left unset.
const codeqlInitAction = "github/codeql-action/init"

// TestUsesTheActionsCache pins the reader's rule for the cache action, which no workflow on the tree draws
// today: the action itself and its restore and save subactions are the one action, and no other repository
// is. The ref is already cut and the case folded when the rule sees an action (actionName), so the reader
// catches `Actions/Cache@<ref>` alike. Without this table the rule of TestEveryWorkflowTurnsTheGoCacheOff
// would pass on a reader that recognised no action at all.
func TestUsesTheActionsCache(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		want   bool
	}{
		{action: "actions/cache", want: true},
		{action: "actions/cache/restore", want: true},
		{action: "actions/cache/save", want: true},
		{action: "actions/cachex", want: false},
		{action: "actions/upload-artifact", want: false},
		{action: "example/cache", want: false},
		{action: "", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()

			if got := usesTheActionsCache(tc.action); got != tc.want {
				t.Errorf("usesTheActionsCache(%q) = %t, want %t: a uses: repository without its ref, in the lower case the reader folds it to, is the cache action exactly or one of its subactions", tc.action, got, tc.want)
			}
		})
	}
}

// TestEveryWorkflowTurnsTheGoCacheOff pins issue #627's item 3, which the maintainer adopted: every step of
// every workflow under .github/workflows that uses actions/setup-go sets cache: false, the input that turns
// its module and build cache off, and every step that uses golangci/golangci-lint-action sets its own,
// skip-cache: true. A mutable Go build cache must not feed govulncheck or gosec (gosec runs inside
// golangci-lint, one of its linters): the scan of a resource reads the objects a build put there, so an
// entry one run leaves is a finding another run misses.
//
// The rule is held over every workflow, not over the ones that name a scanner, for two reasons. The Actions
// cache is shared by every workflow on a ref, and setup-go's cache key names the runner's OS and
// architecture, the Go release and go.sum: any workflow's entry is one a scan with its cache on would
// restore. And a detector of the workflows that scan read some scans as none at all: a make target that
// starts depending on lint or vuln, a script, an argument in quotes, a composite action, a local reusable
// workflow and a make line continued with a backslash all named a scanner it did not see.
//
// The scanning jobs restore no cache today: ci.yml's lint-target sets cache: false on setup-go and
// skip-cache: true on golangci-lint-action, and security.yml's govulncheck sets cache: false. Turning the
// cache off on every step is therefore defence in depth: no entry is saved that a scanning job could restore
// if its own cache were ever turned on. Every workflow writes the same cache, so every workflow is held.
//
// The reader is releasecache_test.go's, whose check states the same rule for the release workflow: goCacheGaps
// reports every step of the two actions that does not turn its cache off, stepsUsing hands the backstop the
// steps it recognised, and cacheOffInputs names each action's input and its value. The check here is the
// same read over every workflow the repository has, and the reader reads an action's name and its inputs
// without regard to case, as GitHub and the runner do, so a step written in another case is held alike.
//
// Two rules of issue #813's item 14 sit beside it, over the same read: no step of any workflow uses
// actions/cache, its restore and save subactions included, and every github/codeql-action/init step sets
// dependency-caching: false explicitly, since an input left unset is off only while the action's own default
// is off.
func TestEveryWorkflowTurnsTheGoCacheOff(t *testing.T) {
	t.Parallel()

	root := repositoryRoot(t)

	paths, err := workflowPaths(root)
	if err != nil {
		t.Fatalf("list .github/workflows: %v", err)
	}

	if len(paths) == 0 {
		t.Fatal("no workflow under .github/workflows, so this test would hold no workflow to the rule")
	}

	// A listing that read no CodeQL init step holds nothing in security.yml, the workflow that runs CodeQL:
	// the dependency-caching rule below would pass on every workflow and check none.
	codeqlInits := 0

	// A listing that read only one spelling, or stopped reading the directory, would pass every check below
	// on nothing: ci.yml runs the test and lint gates and security.yml runs govulncheck and CodeQL (issue
	// #627), and both are workflows GitHub runs.
	for _, path := range []string{
		".github/workflows/ci.yml",
		".github/workflows/security.yml",
	} {
		if !slices.Contains(paths, path) {
			t.Errorf("%s is a workflow the rule holds, but workflowPaths listed %v: a check over the workflows it did read holds nothing in this one", path, paths)
		}
	}

	for _, path := range paths {
		src := readRepositoryFile(t, path)

		// Issue #813, item 14: no step of any workflow uses actions/cache, whatever the ref, and its restore
		// and save subactions are the same action's code. A step that saves or restores an entry is the one
		// spelling of the cache the two rules below do not read: setup-go and golangci-lint-action must turn
		// their own cache off, and no rule says a workflow may not go around them.
		for _, step := range workflowSteps(src) {
			if !usesTheActionsCache(step.action) {
				continue
			}

			t.Errorf("%s:%d: the step uses %s, want no step of any workflow to use the Actions cache: setup-go and golangci-lint-action must turn their own cache off, and a step that saves or restores an entry beside them is the entry a scanning job would restore, so a mutable Go build cache would feed govulncheck or gosec after all (issue #627, issue #813 item 14, ADR 0040)",
				path, step.line, step.action)
		}

		// Issue #813, item 14: every github/codeql-action/init step sets dependency-caching: false
		// explicitly. Left unset, the input is off only because the action's default is off: a default is
		// the action's to change at any release, and the step that names it is the one the rule reads.
		inits := stepsUsing(src, codeqlInitAction)

		if named := mentions(src, codeqlInitAction); len(inits) != named {
			t.Errorf("%s names %s@ %d times, but the reader recognised %d steps of it, want the same number: a step the reader does not recognise is a step no cache check reads, and a mention is not a step, since a comment that names the action counts as a mention too, so reword it", path, codeqlInitAction, named, len(inits))
		}

		for _, step := range inits {
			value, set := step.with["dependency-caching"]

			if !set || value != "false" || namesInputInAnotherCase(step.with, "dependency-caching") {
				t.Errorf("%s:%d: the %s step sets no with: dependency-caching: false, so its cache is off only while the action's default is off: a mutable Go build cache must not feed the analysis, and an input left unset is one a later release of the action may turn on (issue #813, item 14, issue #627, ADR 0040)",
					path, step.line, codeqlInitAction)
			}
		}

		codeqlInits += len(inits)

		// A step the reader does not recognise is a step no cache check reads, so it would keep whatever
		// cache it keeps unseen by every error below: each mention of an action's repository in the file
		// must be a step the reader hands the check. The count is quote-insensitive, so a uses: value an
		// editor put in quotes names a step just the same, and it folds the case and counts a comment's
		// mention too (mentions): the reader is what fails a style it cannot read rather than the file.
		for _, action := range slices.Sorted(maps.Keys(cacheOffInputs)) {
			if named, read := mentions(src, action), len(stepsUsing(src, action)); read != named {
				t.Errorf("%s names %s@ %d times, but the reader recognised %d steps of it, want the same number: a step the reader does not recognise is a step no cache check reads, and a mention is not a step, since a comment that names the action counts as a mention too, so reword it", path, action, named, read)
			}
		}

		gaps := goCacheGaps(src)

		if len(gaps) == 0 {
			continue
		}

		jobs, err := workflowJobs(string(src))
		if err != nil {
			t.Fatalf("%s: read its jobs, for the message of each gap: %v", path, err)
		}

		for _, gap := range gaps {
			id, name := workflowJobAt(jobs, gap.line)

			input := cacheOffInputs[gap.action]

			t.Errorf("%s:%d: the %s step of job %s sets no with: %s, so it turns no cache off: a mutable Go build cache must not feed a govulncheck or gosec run (gosec runs inside golangci-lint), and the Actions cache is shared by every workflow on a ref, keyed by the runner's OS and architecture, the Go release and go.sum, so an entry saved here is one a scanning job could restore if its own cache were ever turned on: turning the cache off everywhere is defence in depth (issue #627, ADR 0040)",
				path, gap.line, gap.action, jobLabel(id, name), input.key+": "+input.value)
		}
	}

	if codeqlInits == 0 {
		t.Errorf("no workflow holds a %s step, so the dependency-caching rule holds nothing: security.yml runs CodeQL (issue #627), and a rule that reads no step passes on every workflow", codeqlInitAction)
	}
}

// workflowJobAt returns the id of the job whose block holds line of the document, and the name: the job
// reports as its check, which is empty when it reports none or when no job holds the line.
func workflowJobAt(jobs map[string][]ciLine, line int) (id, name string) {
	for _, job := range jobIDs(jobs) {
		block := jobs[job]

		if len(block) == 0 || line < block[0].num || line > block[len(block)-1].num {
			continue
		}

		return job, ciJobName(block)
	}

	return "", ""
}

// ciJobName returns the value of the name: key of a job's block: the name the job reports as its check, and
// empty when the job holds no name:.
func ciJobName(block []ciLine) string {
	indent := ciKeyIndent(block)

	for _, l := range block {
		if l.indent == indent && strings.HasPrefix(l.text, "name: ") {
			return unquoteYAMLScalar(strings.TrimSpace(strings.TrimPrefix(l.text, "name: ")))
		}
	}

	return ""
}

// jobLabel returns the job id and, when the job reports a name of its own, its name, for the message of a
// gap: the id a reader finds the job by, and the name its check runs under.
func jobLabel(id, name string) string {
	if name == "" || name == id {
		return id
	}

	return id + " (" + name + ")"
}

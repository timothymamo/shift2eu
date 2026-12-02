package architecture_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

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

		// A step the reader does not recognise is a step no cache check reads, so it would keep whatever
		// cache it keeps unseen by every error below: each mention of an action's repository in the file
		// must be a step the reader hands the check. The count is quote-insensitive, so a uses: value an
		// editor put in quotes names a step just the same, and it folds the case, as the reader does, since
		// GitHub resolves an action's owner and repository case-insensitively: the reader is what fails a
		// style it cannot read rather than the file.
		lowered := strings.ToLower(string(src))

		for _, action := range slices.Sorted(maps.Keys(cacheOffInputs)) {
			if named, read := strings.Count(lowered, action+"@"), len(stepsUsing(src, action)); read != named {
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

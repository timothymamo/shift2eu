package architecture_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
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
// same read over every workflow the repository has.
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
		// editor put in quotes names a step just the same, and the reader is what fails a style it cannot
		// read rather than the file.
		for _, action := range slices.Sorted(maps.Keys(cacheOffInputs)) {
			if named, read := strings.Count(string(src), action+"@"), len(stepsUsing(src, action)); read != named {
				t.Errorf("%s names %s@ %d times, but the reader recognised %d steps of it, want the same number: a step the reader does not recognise is a step no cache check reads", path, action, named, read)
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

// TestWorkflowGoCacheGaps pins the read the check above is stated in, over both actions it names and in the
// styles the workflows are written in: a step of actions/setup-go or of golangci/golangci-lint-action is
// reported at the line of its dash when it does not set its own action's cache-off input, and not when it
// does. setup-go's input is cache: false and the lint action's is skip-cache: true: neither step's cache is
// turned off by the other action's word, by a cache: key outside the step's with:, or by nothing at all, and
// a step's with: is read in the block style and in the flow style alike.
//
// setup-go's input is read through @actions/core's getBooleanInput, which accepts False and FALSE as false
// too: the test asks for the exact false, which errs on the safe side, a step that wrote FALSE failing this
// check rather than passing it with a cache the check read as on.
func TestWorkflowGoCacheGaps(t *testing.T) {
	t.Parallel()

	const (
		// pin is the action's repository pin alone, for the uses: value an editor quoted and for the flow
		// style, where a trailing comment after the release would end the mapping at the #.
		pin = "@0123456789abcdef0123456789abcdef01234567"
		// pinned is the form every action in the workflows has: a repository, a commit and the release it is,
		// as a trailing comment.
		pinned = pin + " # v0.0.0"
		// setup is the step the rule is about, with its pin and its Go version and no cache line.
		setup = "      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n"
		// setupOff is the same step with its cache turned off.
		setupOff = "      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          cache: false\n"
		// lint is the step that runs golangci-lint, and so gosec, with its version and no skip-cache line.
		lint = "      - uses: golangci/golangci-lint-action" + pinned + "\n        with:\n          version: v0.0.0\n"
		// lintOff is the same step with its cache turned off.
		lintOff = "      - uses: golangci/golangci-lint-action" + pinned + "\n        with:\n          version: v0.0.0\n          skip-cache: true\n"
	)

	tests := []struct {
		name     string
		workflow string
		want     []goCacheGap
	}{
		{
			name:     "a setup-go step without cache",
			workflow: "jobs:\n  test:\n    steps:\n" + setup,
			want:     []goCacheGap{{line: 4, action: goSetupAction}},
		},
		{
			name: "a setup-go step with cache: true",
			workflow: "jobs:\n  test:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          cache: true\n",
			want: []goCacheGap{{line: 4, action: goSetupAction}},
		},
		{
			name:     "a setup-go step with cache: false",
			workflow: "jobs:\n  test:\n    steps:\n" + setupOff,
		},
		{
			// The value of the input is a scalar like any other, and a quoted one is the same word: a reader
			// that only knew the bare form would report a step that turns its cache off.
			name: "a setup-go step with cache: 'false'",
			workflow: "jobs:\n  test:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          cache: 'false'\n",
		},
		{
			name: "a setup-go step with cache: \"false\"",
			workflow: "jobs:\n  test:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          cache: \"false\"\n",
		},
		{
			// A step's env: holds its environment, not its inputs: cache: false there turns nothing off.
			name: "a setup-go step with cache: false under env:",
			workflow: "jobs:\n  test:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        env:\n          cache: false\n",
			want: []goCacheGap{{line: 4, action: goSetupAction}},
		},
		{
			name:     "a flow-style setup-go step without cache",
			workflow: "jobs:\n  test:\n    steps:\n      - {uses: actions/setup-go" + pin + ", with: {go-version-file: go.mod}}\n",
			want:     []goCacheGap{{line: 4, action: goSetupAction}},
		},
		{
			name:     "a flow-style setup-go step with cache: false",
			workflow: "jobs:\n  test:\n    steps:\n      - {uses: actions/setup-go" + pin + ", with: {go-version-file: go.mod, cache: false}}\n",
		},
		{
			// skip-cache is the lint action's input, not setup-go's: a step that sets only that has the Go
			// cache on.
			name: "a setup-go step with skip-cache: true only",
			workflow: "jobs:\n  test:\n    steps:\n" +
				"      - uses: actions/setup-go" + pinned + "\n        with:\n          go-version-file: go.mod\n          skip-cache: true\n",
			want: []goCacheGap{{line: 4, action: goSetupAction}},
		},
		{
			name:     "a golangci-lint step without skip-cache",
			workflow: "jobs:\n  lint:\n    steps:\n" + lint,
			want:     []goCacheGap{{line: 4, action: "golangci/golangci-lint-action"}},
		},
		{
			name:     "a golangci-lint step with skip-cache: true",
			workflow: "jobs:\n  lint:\n    steps:\n" + lintOff,
		},
		{
			// The lint action has no cache input: cache: false is a word its inputs do not know, and the
			// action's cache stays on.
			name: "a golangci-lint step with cache: false only",
			workflow: "jobs:\n  lint:\n    steps:\n" +
				"      - uses: golangci/golangci-lint-action" + pinned + "\n        with:\n          version: v0.0.0\n          cache: false\n",
			want: []goCacheGap{{line: 4, action: "golangci/golangci-lint-action"}},
		},
		{
			// The shape ci.yml has: the job that lints and the job that tests, each with its own step, and
			// both are reported in the order they run when neither turns its cache off.
			name:     "both actions in one workflow, neither cache off",
			workflow: "jobs:\n  lint-target:\n    steps:\n" + setup + "  test:\n    steps:\n" + lint,
			want: []goCacheGap{
				{line: 4, action: goSetupAction},
				{line: 9, action: "golangci/golangci-lint-action"},
			},
		},
		{
			name:     "both actions in one workflow, both caches off",
			workflow: "jobs:\n  lint-target:\n    steps:\n" + setupOff + "  test:\n    steps:\n" + lintOff,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// A gap is a value with no unexported state: two are the same step when they name the same line
			// and action, which is what the reader is pinned on.
			if diff := cmp.Diff(tc.want, goCacheGaps([]byte(tc.workflow)), cmpopts.EquateComparable(goCacheGap{})); diff != "" {
				t.Errorf("goCacheGaps() mismatch (-want +got):\n%s\n%q", diff, tc.workflow)
			}
		})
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

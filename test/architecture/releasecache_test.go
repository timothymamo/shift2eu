package architecture_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// TestReleaseWorkflowDisablesTheGoCache pins that every step of the release workflow that uses one of
// the two actions it knows, actions/setup-go and golangci/golangci-lint-action, turns the repository's
// Actions cache off: setup-go with cache: false, which turns its module and build cache off, and
// golangci-lint-action with skip-cache: true, the only input that action has for it. It checks those two
// actions only: a step of any other action that reads or writes the cache, such as actions/cache, is not
// checked. release.yml says why on its goreleaser job: the Go cache would carry state over from the test job or
// from CI on main into a job that builds what the release publishes, so every step that sets Go up there
// turns it off. A step added later that forgets it would bring that state back unseen, and a
// golangci-lint step writes the same cache, so both are held to the rule.
func TestReleaseWorkflowDisablesTheGoCache(t *testing.T) {
	t.Parallel()

	const workflow = ".github/workflows/release.yml"

	src := readRepositoryFile(t, workflow)

	// A check over the steps its reader never recognises would pass and hold nothing: today the workflow
	// sets Go up in every job that tests, builds the site's programs, lints or releases. The count is
	// quote-insensitive, so a uses: value an editor put in quotes names a step just the same, and every
	// setup-go step the file names must be a step the reader hands the check.
	named := mentions(src, goSetupAction)

	if named < 5 {
		t.Fatalf("%s names actions/setup-go@ %d times, want at least 5: the release tests, lints, builds and releases in jobs of its own and sets Go up in each", workflow, named)
	}

	// Every action the cache guard knows is held to that backstop, setup-go and the lint action alike: a
	// golangci-lint step added to the workflow later writes the same cache, and a step of either action
	// the reader does not recognise is a step no cache check reads. The lint action has no step in the
	// workflow today, so its count is 0 and a step of it added later is one the reader must hand the
	// check from the day it lands.
	for _, action := range slices.Sorted(maps.Keys(cacheOffInputs)) {
		named := mentions(src, action)

		if read := len(stepsUsing(src, action)); read != named {
			t.Errorf("%s names %s@ %d times, but the reader recognised %d steps of it, want the same number: a step the reader does not recognise is a step no cache check reads, and a mention is not a step, since a comment that names the action counts as a mention too, so reword it", workflow, action, named, read)
		}
	}

	for _, gap := range goCacheGaps(src) {
		t.Errorf("%s:%d: the %s step turns no cache off, want one: setup-go's cache would carry state over from the test job or from CI on main into the job that builds the release (the comment on the goreleaser job), and the Actions cache of a lint step is the same cache",
			workflow, gap.line, gap.action)
	}
}

// TestGoCacheGaps pins the read the check above is stated in: a step that uses actions/setup-go or
// golangci/golangci-lint-action and does not turn the Actions cache off is reported at the line of its
// dash, and a step that does turn it off is not: setup-go's input for it is cache: false, the lint
// action's is skip-cache: true, and neither step's cache is turned off by the other's word, by a cache:
// key outside the step's with:, or by nothing at all. The step is the same step in the block style, in the
// flow style, and with its uses: key quoted, which GitHub reads as one mapping. Neither is another
// action's step, or a step whose run: block happens to hold a line that looks like one.
//
// The one action is read in any case: GitHub resolves an action's owner and repository case-insensitively,
// so Actions/Setup-Go is the action setup-go is and a step of it with its cache on is a gap. The inputs are
// read that way too, since the runner folds an input's name to INPUT_<NAME> in the upper case: a with: key
// that names the cache-off input in another case, beside the exact one or alone, is a gap, the check
// failing closed rather than reading a cache that is on as off. The input's value is read for the exact
// word instead: setup-go reads it through @actions/core's getBooleanInput, which accepts False and FALSE as
// false too, so a step that writes one of those is a gap here, the check erring on the safe side.
func TestGoCacheGaps(t *testing.T) {
	t.Parallel()

	const (
		// pin is the action's repository pin alone, for the uses: value an editor quoted: the release
		// is then a trailing comment after the closing quote.
		pin = "@0123456789abcdef0123456789abcdef01234567"
		// pinned is the form every action in the workflow has: a repository, a commit and the release
		// it is, as a trailing comment.
		pinned = pin + " # v0.0.0"
	)

	tests := []struct {
		name     string
		workflow string
		want     []goCacheGap
	}{
		{
			name: "a setup-go step without cache",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "a setup-go step with cache: true",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: true\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name:     "a setup-go step with no with: at all",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n",
			want:     []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "a setup-go step with cache: false",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: false\n",
		},
		{
			// A quoted value is the same scalar: the reader unquotes it, and setup-go's getBooleanInput
			// reads a quoted false as false too, so the step's cache is off.
			name: "a setup-go step with cache: 'false'",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: 'false'\n",
		},
		{
			name: "a setup-go step with cache: \"false\"",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: \"false\"\n",
		},
		{
			// The value is read for the exact word, so a step that writes the word in another case has
			// its cache off at the runner but is a gap here: setup-go reads the value through
			// @actions/core's getBooleanInput, which accepts False and FALSE as false too, so the
			// check errs on the safe side rather than read a cache that is on as off.
			name: "a setup-go step with cache: False",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: False\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// The lint action's input is read for the exact word too: skip-cache: True skips its
			// cache at the runner, but the check reads only true as the cache off, erring on the
			// safe side as for setup-go's False.
			name: "a golangci-lint step with skip-cache: True",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: golangci/golangci-lint-action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n          skip-cache: True\n",
			want: []goCacheGap{{line: 4, action: "golangci/golangci-lint-action"}},
		},
		{
			// A trailing comment is no part of the scalar: the value is still false, as release.yml
			// and site-check.yml write it, so the step's cache is off and the step is no gap.
			name: "a setup-go step with cache: false and a trailing comment",
			workflow: "jobs:\n  goreleaser:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: false # see the comment on the goreleaser job\n",
		},
		{
			name: "a golangci-lint step without cache",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: actions/checkout" + pinned + "\n" +
				"      - uses: golangci/golangci-lint-action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n",
			want: []goCacheGap{{line: 5, action: "golangci/golangci-lint-action"}},
		},
		{
			// The uses: value of a step is a scalar like any other, and a quoted one names the same
			// action: a reader that only knows the bare form would pass a setup-go step whose cache is
			// on, which is the step this check exists for.
			name: "a double-quoted uses with no cache",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: \"actions/setup-go" + pin + "\" # v0.0.0\n" +
				"        with:\n          go-version-file: go.mod\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "a single-quoted uses with no cache",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: 'actions/setup-go" + pin + "' # v0.0.0\n" +
				"        with:\n          go-version-file: go.mod\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// The key of a mapping line is a scalar too, and a quoted one names the same key: a reader
			// that only knows the bare key would not see the step at all, and a step no check sees is
			// the step this check exists for.
			name: "a double-quoted uses key with no cache",
			workflow: "jobs:\n  test:\n    steps:\n      - \"uses\": actions/setup-go" + pin + "\n" +
				"        with:\n          go-version-file: go.mod\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "a single-quoted uses key with no cache",
			workflow: "jobs:\n  test:\n    steps:\n      - 'uses': actions/setup-go" + pin + "\n" +
				"        with:\n          go-version-file: go.mod\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "a double-quoted uses key with cache: false",
			workflow: "jobs:\n  test:\n    steps:\n      - \"uses\": actions/setup-go" + pin + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: false\n",
		},
		{
			// A step written in the flow style is a mapping like any other: the very step this check
			// exists for, written on one line, must still be the step it reports.
			name:     "a flow-style setup-go step without cache",
			workflow: "jobs:\n  test:\n    steps:\n      - {uses: actions/setup-go" + pin + ", with: {go-version-file: go.mod}}\n",
			want:     []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name:     "a flow-style setup-go step with cache: false",
			workflow: "jobs:\n  test:\n    steps:\n      - {uses: actions/setup-go" + pin + ", with: {go-version-file: go.mod, cache: false}}\n",
		},
		{
			// skip-cache is the lint action's input, not setup-go's: a step that sets only that has the
			// Go cache on and is a gap.
			name: "a setup-go step with skip-cache: true only",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          skip-cache: true\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// A step's env: holds its environment, not its inputs: a cache: key there is a variable
			// the step's script may read, and turns nothing off.
			name: "a setup-go step with cache: false under env:",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        env:\n          cache: false\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "a setup-go step with cache: false in a flow env:",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        env: {cache: false}\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// The lint action has no cache input: cache: false is a word its inputs do not know, and
			// the Action's cache stays on. skip-cache: true is the input that turns it off.
			name: "a golangci-lint step with cache: false only",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: golangci/golangci-lint-action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n          cache: false\n",
			want: []goCacheGap{{line: 4, action: "golangci/golangci-lint-action"}},
		},
		{
			name: "a golangci-lint step with skip-cache: true",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: golangci/golangci-lint-action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n          skip-cache: true\n",
		},
		{
			name: "a golangci-lint step with skip-cache: false",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: golangci/golangci-lint-action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n          skip-cache: false\n",
			want: []goCacheGap{{line: 4, action: "golangci/golangci-lint-action"}},
		},
		{
			name:     "a flow-style golangci-lint step without skip-cache",
			workflow: "jobs:\n  lint:\n    steps:\n      - {uses: golangci/golangci-lint-action" + pin + ", with: {version: v0.0.0}}\n",
			want:     []goCacheGap{{line: 4, action: "golangci/golangci-lint-action"}},
		},
		{
			name:     "a flow-style golangci-lint step with skip-cache: true",
			workflow: "jobs:\n  lint:\n    steps:\n      - {uses: golangci/golangci-lint-action" + pin + ", with: {version: v0.0.0, skip-cache: true}}\n",
		},
		{
			name: "another action's step with no cache",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/checkout" + pinned + "\n" +
				"        with:\n          persist-credentials: false\n",
		},
		{
			name: "two offending steps, in the order they run",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n" +
				"      - uses: golangci/golangci-lint-action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n",
			want: []goCacheGap{
				{line: 4, action: "actions/setup-go"},
				{line: 7, action: "golangci/golangci-lint-action"},
			},
		},
		{
			// The shape ci.yml has: the job that lints and the job that tests, each with its own step, and
			// both are reported in the order they run when neither turns its cache off.
			name: "both actions in one workflow, neither cache off",
			workflow: "jobs:\n  lint-target:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n" +
				"  test:\n    steps:\n      - uses: golangci/golangci-lint-action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n",
			want: []goCacheGap{
				{line: 4, action: "actions/setup-go"},
				{line: 9, action: "golangci/golangci-lint-action"},
			},
		},
		{
			name: "both actions in one workflow, both caches off",
			workflow: "jobs:\n  lint-target:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: false\n" +
				"  test:\n    steps:\n      - uses: golangci/golangci-lint-action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n          skip-cache: true\n",
		},
		{
			// GitHub resolves an action's owner and repository case-insensitively: Actions/Setup-Go is the
			// same action as actions/setup-go, and a step of it with its cache on is the step this check
			// exists for, whichever case the workflow was written in.
			name: "an Actions/Setup-Go step without cache",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: Actions/Setup-Go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			name: "an Actions/Setup-Go step with cache: false",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: Actions/Setup-Go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: false\n",
		},
		{
			name: "a Golangci/Golangci-Lint-Action step without skip-cache",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: Golangci/Golangci-Lint-Action" + pinned + "\n" +
				"        with:\n          version: v0.0.0\n",
			want: []goCacheGap{{line: 4, action: "golangci/golangci-lint-action"}},
		},
		{
			// Action inputs are case-insensitive: the runner reads cache: and CACHE: as the same input.
			// A step that turns the cache off and names the input again in another case has a cache the
			// check cannot read as off, so it is a gap.
			name: "a setup-go step with cache: false and CACHE: true beside it",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          cache: false\n          CACHE: true\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// A cache-off input written in another case alone, with no exact cache: line, is not the word
			// the check reads: the step fails closed and is reported.
			name: "a setup-go step with Cache: false only",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: actions/setup-go" + pinned + "\n" +
				"        with:\n          go-version-file: go.mod\n          Cache: false\n",
			want: []goCacheGap{{line: 4, action: "actions/setup-go"}},
		},
		{
			// A run: block is a script, not a mapping: a line of it that reads like a step with a Go setup
			// is no step, and the cache: line beside it is no cache: false of the step that runs it.
			name: "a step whose run block holds a step that sets Go up",
			workflow: "jobs:\n  test:\n    steps:\n      - name: Echo a step\n        run: |\n" +
				"          - uses: actions/setup-go" + pinned + "\n" +
				"          cache: false\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// The gaps are values with no unexported state to read: two gaps are the same step when they
			// name the same line and action, which is what the reader is pinned on.
			if diff := cmp.Diff(tc.want, goCacheGaps([]byte(tc.workflow)), cmpopts.EquateComparable(goCacheGap{})); diff != "" {
				t.Errorf("goCacheGaps() mismatch (-want +got):\n%s\n%q", diff, tc.workflow)
			}
		})
	}
}

// TestWorkflowStepsUsing pins the reader the workflow's count is checked with for every action the cache
// guard knows: the steps that use the action asked for, in document order, and no other action's step. A
// step it fails to recognise is a step no gap check reads, so the flow style and a quoted key, which
// GitHub reads as the same step, are read as one, and a line of a run: block is text, not a step. Both
// actions the guard knows are read by the one function, stepsUsing: setup-go's steps and the lint
// action's.
func TestWorkflowStepsUsing(t *testing.T) {
	t.Parallel()

	const (
		// pin is an action's pin alone: a trailing comment, which the block form carries, would end a flow
		// mapping at the # and leave the step unclosed.
		pin = "@0123456789abcdef0123456789abcdef01234567"
		// lint is the action whose steps the cache guard reads besides the Go setup's.
		lint = "golangci/golangci-lint-action"
	)

	tests := []struct {
		name     string
		workflow string
		action   string
		want     int
	}{
		{
			name:     "a block-style lint step",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: " + lint + pin + "\n",
			action:   lint,
			want:     1,
		},
		{
			name:     "a flow-style lint step",
			workflow: "jobs:\n  lint:\n    steps:\n      - {uses: " + lint + pin + ", with: {version: v0.0.0}}\n",
			action:   lint,
			want:     1,
		},
		{
			name:     "a double-quoted uses key naming the lint action",
			workflow: "jobs:\n  lint:\n    steps:\n      - \"uses\": " + lint + pin + "\n",
			action:   lint,
			want:     1,
		},
		{
			name:     "a single-quoted uses key naming the lint action",
			workflow: "jobs:\n  lint:\n    steps:\n      - 'uses': " + lint + pin + "\n",
			action:   lint,
			want:     1,
		},
		{
			// The count is per action: a setup-go step is no lint step, and a step of the action asked
			// for alone is counted.
			name:     "a setup-go step when the lint action is asked for",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: " + goSetupAction + pin + "\n",
			action:   lint,
			want:     0,
		},
		{
			name:     "a lint step when setup-go is asked for",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: " + lint + pin + "\n",
			action:   goSetupAction,
			want:     0,
		},
		{
			// Two lint steps in two jobs, in the two styles: every one counts, or the count backstop is
			// that many steps short.
			name: "two lint steps, one in each style",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: " + lint + pin + "\n" +
				"  lint-site:\n    steps:\n      - {uses: " + lint + pin + "}\n",
			action: lint,
			want:   2,
		},
		{
			// A run: block is a script, not a mapping: a line of it that reads like a lint step is no
			// step, and must not reach the count.
			name: "a run block that holds a lint step",
			workflow: "jobs:\n  lint:\n    steps:\n      - name: Echo a step\n        run: |\n" +
				"          - uses: " + lint + pin + "\n",
			action: lint,
			want:   0,
		},

		// The same reader, held to the Go setup's steps: every step that uses actions/setup-go is a step
		// it hands the cache check, whichever style the step is written in, and one it fails to recognise
		// is a step no gap check reads.
		{
			name:     "a block-style setup-go step",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: " + goSetupAction + pin + "\n",
			action:   goSetupAction,
			want:     1,
		},
		{
			name:     "a flow-style setup-go step",
			workflow: "jobs:\n  test:\n    steps:\n      - {uses: " + goSetupAction + pin + ", with: {go-version-file: go.mod}}\n",
			action:   goSetupAction,
			want:     1,
		},
		{
			name:     "a double-quoted uses key naming setup-go",
			workflow: "jobs:\n  test:\n    steps:\n      - \"uses\": " + goSetupAction + pin + "\n",
			action:   goSetupAction,
			want:     1,
		},
		{
			name:     "a single-quoted uses key naming setup-go",
			workflow: "jobs:\n  test:\n    steps:\n      - 'uses': " + goSetupAction + pin + "\n",
			action:   goSetupAction,
			want:     1,
		},
		{
			// The setup-guard's count is what the release workflow's setup-go steps are held to, so one
			// dropped step is one gap check short, whichever job it is in and whichever style writes it.
			name: "two setup-go steps, one in each style",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: " + goSetupAction + pin + "\n" +
				"  build:\n    steps:\n      - {uses: " + goSetupAction + pin + "}\n",
			action: goSetupAction,
			want:   2,
		},
		{
			// GitHub resolves an action's owner and repository case-insensitively, so a step written in
			// another case is a step of the action asked for: one the count misses is one gap check short.
			name:     "a setup-go step whose uses is in another case",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: Actions/Setup-Go" + pin + "\n",
			action:   goSetupAction,
			want:     1,
		},
		{
			name:     "a lint step whose uses is in another case",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: Golangci/Golangci-Lint-Action" + pin + "\n",
			action:   lint,
			want:     1,
		},
		{
			name:     "another action in the flow style, when setup-go is asked for",
			workflow: "jobs:\n  test:\n    steps:\n      - {uses: actions/checkout" + pin + "}\n",
			action:   goSetupAction,
			want:     0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := len(stepsUsing([]byte(tc.workflow), tc.action)); got != tc.want {
				t.Errorf("stepsUsing() read %d %s steps, want %d:\n%q", got, tc.action, tc.want, tc.workflow)
			}
		})
	}
}

// TestWorkflowMentions pins the count both cache backstops compare the steps their reader recognised
// against: how many times a workflow names an action's repository, case folded as GitHub resolves it, a
// comment's mention included. A step the count sees and the reader does not is a step no cache check
// reads, so the check fails on the difference rather than passing on it, and a mention that is no step
// counts too: a comment naming the action makes the two differ, which fails the backstop and asks for the
// comment's wording, the second cause its message names.
func TestWorkflowMentions(t *testing.T) {
	t.Parallel()

	const (
		// pin is an action's pin alone: a trailing comment, which the block form carries, would end a flow
		// mapping at the # and leave the step unclosed.
		pin = "@0123456789abcdef0123456789abcdef01234567"
		// lint is the lint action, the second of the two the cache guard knows.
		lint = "golangci/golangci-lint-action"
	)

	tests := []struct {
		name     string
		workflow string
		action   string
		// want is the number of the workflow's mentions of the action, case folded and the comment's
		// included.
		want int
		// steps is the number of steps of the action the same reader recognised: the backstop compares the
		// two, so a row on which they differ is a row on which the check fails.
		steps int
	}{
		{
			// GitHub resolves an action's owner and repository case-insensitively, so a workflow that
			// spells setup-go's name in another case names the action; a count that only knows the exact
			// spelling misses a step the reader did recognise.
			name:     "a setup-go step in another case",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: Actions/Setup-Go" + pin + "\n",
			action:   goSetupAction,
			want:     1,
			steps:    1,
		},
		{
			name:     "a lint step in another case",
			workflow: "jobs:\n  lint:\n    steps:\n      - uses: Golangci/Golangci-Lint-Action" + pin + "\n",
			action:   lint,
			want:     1,
			steps:    1,
		},
		{
			name: "a comment naming the action beside one step",
			workflow: "jobs:\n  test:\n    steps:\n      # actions/setup-go" + pin + " sets Go up, and this step's cache is off\n" +
				"      - uses: " + goSetupAction + pin + "\n",
			action: goSetupAction,
			want:   2,
			steps:  1,
		},
		// The cache action's own rows, which TestActionsCacheSteps holds for the reader: the count sees the
		// action itself and its restore and save subactions, in any case, and nothing of a repository that
		// only starts like it. A mention in a comment or in a script's own line is a mention and no step, so
		// the two differ and the backstop fails on the difference (issue #813, item 14).
		{
			name:     "a cache step the reader reads",
			workflow: "jobs:\n  test:\n    steps:\n      - name: Cache\n        uses: " + cacheAction + pin + "\n",
			action:   cacheAction,
			want:     1,
			steps:    1,
		},
		{
			name:     "a cache subaction",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: " + cacheAction + "/save" + pin + "\n",
			action:   cacheAction + "/save",
			want:     1,
			steps:    1,
		},
		{
			name:     "a cache step in another case",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: Actions/Cache" + pin + "\n",
			action:   cacheAction,
			want:     1,
			steps:    1,
		},
		{
			name:     "a repository that only starts like the cache's",
			workflow: "jobs:\n  test:\n    steps:\n      - uses: " + cacheAction + "x" + pin + "\n",
			action:   cacheAction,
		},
		{
			name:     "a comment that names the cache action",
			workflow: "jobs:\n  test:\n    steps:\n      # " + cacheAction + pin + " is not used here\n      - name: Build\n        run: |\n          go build ./...\n",
			action:   cacheAction,
			want:     1,
		},
		{
			name:     "a script line that names the cache action",
			workflow: "jobs:\n  test:\n    steps:\n      - name: Build\n        run: |\n          grep -rn 'uses: " + cacheAction + "@' .github/workflows || true\n",
			action:   cacheAction,
			want:     1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := mentions([]byte(tc.workflow), tc.action); got != tc.want {
				t.Errorf("mentions() counted %d %s mentions, want %d:\n%q", got, tc.action, tc.want, tc.workflow)
			}

			if got := len(stepsUsing([]byte(tc.workflow), tc.action)); got != tc.steps {
				t.Errorf("stepsUsing() read %d %s steps, want %d: the backstop compares the two counts, so they differ on this row and the check fails on it\n%q", got, tc.action, tc.steps, tc.workflow)
			}
		})
	}

	// The cache action's restore and save subactions are the same action's code, so a workflow that names one
	// names the action: the count reads the repository followed by a slash alike, which is what the item 14
	// backstop compares its own reader's steps against (issue #813, item 14).
	if got := mentions([]byte("jobs:\n  test:\n    steps:\n      - uses: "+cacheAction+"/restore"+pin+"\n"), cacheAction); got != 1 {
		t.Errorf("mentions() counted %d %s mentions of a workflow whose one step uses %s/restore, want 1: the backstop compares its count with the steps whose action is the cache action or one of its subactions, so a subaction it does not count makes the check fail on a workflow that uses the action alone", got, cacheAction, cacheAction)
	}
}

// goSetupAction is the action that sets Go up, the step the release workflow's count is checked on.
const goSetupAction = "actions/setup-go"

// cacheOffInput is the input and the value that turn an action's Actions cache off.
type cacheOffInput struct {
	key   string
	value string
}

// cacheOffInputs are the actions whose steps must turn the Actions cache off, each with the one input
// that does: the Go setup's module and build cache goes off with cache: false, and the lint action, which
// reads and writes the same cache and has no cache input, turns its own off with skip-cache: true.
var cacheOffInputs = map[string]cacheOffInput{
	goSetupAction:                   {key: "cache", value: "false"},
	"golangci/golangci-lint-action": {key: "skip-cache", value: "true"},
}

// goCacheGap is one step of a workflow that would use the Actions cache and does not turn it off.
type goCacheGap struct {
	// line is the line the step's dash is on, counted from 1.
	line int
	// action is the action the step uses, without its pin.
	action string
}

// goCacheGaps returns, in the order they run, the steps of the workflow that use one of cacheOffInputs'
// actions and do not set that action's cache-off input to its value directly under the step's with:. A
// value other than the one that turns the cache off, the other action's input, a key under env: or
// nested deeper, and a missing with: alike leave the step in the result: only one word per action turns
// its cache off. So does a key that spells the input in another case: the runner folds an input's name to
// INPUT_<NAME> in the upper case, so cache: and CACHE: are one input and the value the action read is not
// the one the exact key shows, and the step fails closed.
func goCacheGaps(workflow []byte) []goCacheGap {
	var gaps []goCacheGap

	for _, s := range workflowSteps(workflow) {
		input, ok := cacheOffInputs[s.action]
		if !ok {
			continue
		}

		value, set := s.with[input.key]

		if !set || value != input.value || namesInputInAnotherCase(s.with, input.key) {
			gaps = append(gaps, goCacheGap{line: s.line, action: s.action})
		}
	}

	return gaps
}

// namesInputInAnotherCase reports whether with holds a key that spells key in another case: the runner
// reads cache: and CACHE: as the one input INPUT_CACHE, so the value the step's cache-off input ended up
// with is not the one the exact key shows, whichever of the two the runner took.
func namesInputInAnotherCase(with map[string]string, key string) bool {
	for k := range with {
		if k != key && strings.EqualFold(k, key) {
			return true
		}
	}

	return false
}

// stepsUsing returns, in document order, every step of the workflow whose action, the repository it
// uses without its pin and in the lower case, equals action, whatever its inputs: the steps of that
// action the cache check reads, counted against the workflow's text. GitHub resolves an action's owner
// and repository case-insensitively, and workflowSteps folds the case, so a step written in another case
// is a step of the action asked for and not a step the count misses.
func stepsUsing(workflow []byte, action string) []workflowStep {
	var steps []workflowStep

	for _, s := range workflowSteps(workflow) {
		if s.action == action {
			steps = append(steps, s)
		}
	}

	return steps
}

// mentions returns how many times a workflow names the action's repository, case folded as GitHub resolves
// it and a comment's mention counted too: the repository followed by its ref's @ or by one of its
// subactions' slash, since actions/cache/restore is the cache action's code and a repository that only
// starts like it, actions/cachex, names neither. It is the count each cache backstop compares the steps its
// reader recognised against, so that no step written in another case is one the count misses and a mention
// that is no step fails the check.
func mentions(src []byte, action string) int {
	text := strings.ToLower(string(src))

	return strings.Count(text, action+"@") + strings.Count(text, action+"/")
}

// workflowStep is one step of a workflow as the cache check reads it.
type workflowStep struct {
	// line is the line the step's dash is on, counted from 1.
	line int
	// action is the repository of the action the step uses, without its pin and in the lower case, empty
	// for none.
	action string
	// with holds the step's inputs, the keys directly under its with:, their values unquoted.
	with map[string]string
}

// workflowSteps reads every block sequence entry of a workflow as a step, in document order. It reads no
// YAML, by indentation: a step starts at a dash at or left of the open step's key column and holds the
// lines indented past it; its uses: and with: are the keys at its key column, bare or quoted, and its
// inputs the keys at the first indent under with: or the entries of a flow mapping after it. A step
// written in the flow style, - {uses: ..., with: {...}}, is read from its line, up to the brace that
// closes it or a # that starts a comment. The lines of a literal or folded block (run: |) are text, not
// a mapping, so a line of one that reads like a step or an input sets nothing.
func workflowSteps(workflow []byte) []workflowStep {
	var (
		steps []workflowStep
		// open is whether the last step still takes lines.
		open bool
		// keyCol is the open step's key column.
		keyCol int
		// section is the open step's key the deeper lines belong to.
		section string
		// withCol is the indent of the inputs under with:, -1 before the first.
		withCol = -1
		// block is the indent of a key whose value is a literal block, -1 for none.
		block = -1
	)

	for i, raw := range strings.Split(string(workflow), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		text := strings.TrimLeft(line, " ")
		indent := len(line) - len(text)

		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}

		if block >= 0 {
			if indent > block {
				continue
			}

			block = -1
		}

		if startsAStep(text) && (!open || indent < keyCol) {
			steps = append(steps, workflowStep{line: i + 1, with: map[string]string{}})
			open = true
			keyCol = indent + 2
			section = ""
			withCol = -1
			text = strings.TrimSpace(strings.TrimPrefix(text, "-"))
			indent = keyCol

			if text == "" {
				continue
			}

			if strings.HasPrefix(text, "{") {
				readFlowStep(&steps[len(steps)-1], text)

				open = false

				continue
			}
		}

		if !open {
			continue
		}

		if indent < keyCol {
			open = false

			continue
		}

		key, value, ok := mappingLine(text)
		if !ok {
			continue
		}

		if strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">") {
			block = indent
		}

		step := &steps[len(steps)-1]

		if indent == keyCol {
			section = key
			withCol = -1

			switch key {
			case "uses":
				step.action = actionName(unquoteScalar(inlineValue(value)))
			case "with":
				if strings.HasPrefix(value, "{") {
					for k, v := range flowMapping(value) {
						step.with[k] = v
					}
				}
			}

			continue
		}

		if section != "with" {
			continue
		}

		if withCol < 0 {
			withCol = indent
		}

		if indent == withCol {
			step.with[key] = unquoteScalar(inlineValue(value))
		}
	}

	return steps
}

// readFlowStep reads a step written as a flow mapping into step: its uses: and the entries of its with:.
func readFlowStep(step *workflowStep, text string) {
	entries := flowMapping(text)

	step.action = actionName(entries["uses"])

	if with := entries["with"]; strings.HasPrefix(with, "{") {
		for k, v := range flowMapping(with) {
			step.with[k] = v
		}
	}
}

// flowMapping returns the entries of the flow mapping text starts with, its keys and scalar values
// unquoted and a nested collection's value as its text: the mapping ends at the brace that closes it, at a
// # that follows a blank outside a quoted scalar, or at the end of the text, and an entry cut short keeps
// what it read. A quote opens a quoted scalar only where a scalar starts, as hasScheduleTrigger reads it,
// and a colon separates a key only when a blank, a comma or a brace follows it.
func flowMapping(text string) map[string]string {
	entries := map[string]string{}

	if !strings.HasPrefix(text, "{") {
		return entries
	}

	var (
		depth int
		quote byte
		last  byte
		start = 1
		colon = -1
	)

	entry := func(end int) {
		if colon < 0 {
			return
		}

		entries[unquoteScalar(text[start:colon])] = unquoteScalar(text[colon+1 : end])
	}

	for i := 0; i < len(text); i++ {
		c := text[i]

		switch {
		case quote == '"' && c == '\\':
			i++

			continue
		case quote != 0:
			if c == quote {
				quote = 0
				last = c
			}

			continue
		case c == ' ' || c == '\t':
			continue
		case (c == '"' || c == '\'') && startsAScalar(last):
			quote = c

			continue
		case c == '#' && (text[i-1] == ' ' || text[i-1] == '\t'):
			entry(i)

			return entries
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			depth--
			if depth == 0 {
				entry(i)

				return entries
			}
		case c == ',' && depth == 1:
			entry(i)

			start, colon = i+1, -1
		case c == ':' && depth == 1 && colon < 0 && (i+1 == len(text) || strings.IndexByte(" \t,}", text[i+1]) >= 0):
			colon = i
		}

		last = c
	}

	entry(len(text))

	return entries
}

// startsAStep reports whether text starts a block sequence entry: a dash alone or followed by a space.
func startsAStep(text string) bool {
	return text == "-" || strings.HasPrefix(text, "- ")
}

// mappingLine splits a line of a step into its key, unquoted when it is quoted, and the value after it,
// trimmed, and reports whether the line is a mapping line at all.
func mappingLine(text string) (key, value string, ok bool) {
	var rest string

	if q := text[0]; q == '"' || q == '\'' {
		end := strings.IndexByte(text[1:], q)
		if end < 0 {
			return "", "", false
		}

		key = text[1 : end+1]
		rest, ok = strings.CutPrefix(text[end+2:], ":")

		if !ok {
			return "", "", false
		}
	} else {
		key, rest, ok = strings.Cut(text, ":")
		if !ok || key == "" {
			return "", "", false
		}
	}

	if rest != "" && !strings.HasPrefix(rest, " ") && !strings.HasPrefix(rest, "\t") {
		return "", "", false
	}

	return key, strings.TrimSpace(rest), true
}

// unquoteScalar returns a scalar with its blanks trimmed and, when it is double- or single-quoted,
// without its quotes.
func unquoteScalar(scalar string) string {
	scalar = strings.TrimSpace(scalar)

	if len(scalar) >= 2 && (scalar[0] == '"' || scalar[0] == '\'') && scalar[len(scalar)-1] == scalar[0] {
		return scalar[1 : len(scalar)-1]
	}

	return scalar
}

// actionName returns the repository a uses: value names, its @ pin removed, in the lower case: GitHub
// resolves an action's owner and repository case-insensitively, so Actions/Setup-Go and
// actions/setup-go name the one action and are held alike by every check that reads a step's action.
func actionName(uses string) string {
	name, _, _ := strings.Cut(uses, "@")

	return strings.ToLower(name)
}

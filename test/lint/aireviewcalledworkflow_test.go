// Pins the shape of .github/workflows/ai-review-called.yml, the workflow that
// fetches agent-ci's called AI review workflow at the commit ai-review.yml pins
// and runs ci/aireviewcall's rules on it (issue #1000, ADR 0033's amendment).
// The check is advice, never a required check: it runs on pull requests, on
// pushes to main and weekly, with a read-only token, no secret and no
// environment, and it fetches the called workflow with the job's own token
// through gh api and never curl.
package lint_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

const (
	aiReviewCalledWorkflowPath = ".github/workflows/ai-review-called.yml"
	aiReviewCalledWorkflowName = "AI review called workflow"
	aiReviewCalledJobID        = "called"
	aiReviewCalledJobName      = "AI review called workflow"
	aiReviewCalledCron         = "23 5 * * 1"
)

var aiReviewCalledPaths = []string{
	".github/workflows/ai-review.yml",
	".github/workflows/ai-review-called.yml",
	"ci/aireviewcall/**",
	"go.mod",
}

var aiReviewCalledTopKeys = []string{
	"concurrency",
	"jobs",
	"name",
	"on",
	"permissions",
}

var aiReviewCalledTriggers = []string{"pull_request", "push", "schedule"}

var aiReviewCalledJobKeys = []string{
	"name",
	"permissions",
	"runs-on",
	"steps",
	"timeout-minutes",
}

var aiReviewCalledUsesLine = regexp.MustCompile(`^ *-? *uses: [A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*@[0-9a-f]{40} # v[0-9]+\.[0-9]+\.[0-9]+$`)

// aiReviewCalledSecretsWord matches the word secrets in any case, anywhere in
// the workflow: the workflow reads no secret, in any spelling (issue #1000).
var aiReviewCalledSecretsWord = regexp.MustCompile(`(?i)\bsecrets\b`)

// aiReviewTB is the part of a test the called workflow's shape assertions and
// the shared YAML helpers use, so the mutation table can run the same
// assertions over mutated copies of the workflow's text and record failures.
type aiReviewTB interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
}

func readAIReviewCalledWorkflow(t *testing.T) []byte {
	t.Helper()

	root := moduleRoot(t)

	src, err := os.ReadFile(filepath.Join(root, aiReviewCalledWorkflowPath))
	if err != nil {
		t.Fatalf("read %s: %v; issue #1000 adds the workflow that checks agent-ci's called AI review workflow", aiReviewCalledWorkflowPath, err)
	}

	return src
}

func parseAIReviewCalledWorkflow(tb aiReviewTB, src []byte) ([]string, []yamlread.Line, yamlread.Entry, []yamlread.Item) {
	tb.Helper()

	lines, err := yamlread.SplitLines(src)
	if err != nil {
		tb.Fatalf("%s: read the workflow: %v", aiReviewCalledWorkflowPath, err)
	}

	jobs, ok := aiReviewEntry(tb, lines, "jobs")
	if !ok {
		tb.Fatalf("%s: the workflow has no jobs:", aiReviewCalledWorkflowPath)
	}

	jobsFields := aiReviewFields(tb, jobs.Block, "jobs:")
	if len(jobsFields) != 1 {
		tb.Fatalf("%s: jobs: holds %d jobs, want the one job %q", aiReviewCalledWorkflowPath, len(jobsFields), aiReviewCalledJobID)
	}

	if jobsFields[0].Key != aiReviewCalledJobID {
		tb.Fatalf("%s: jobs: holds %s, want %s", aiReviewCalledWorkflowPath, jobsFields[0].Key, aiReviewCalledJobID)
	}

	steps, ok := aiReviewEntry(tb, jobsFields[0].Block, "steps")
	if !ok {
		tb.Fatalf("%s: job %s has no steps:", aiReviewCalledWorkflowPath, aiReviewCalledJobID)
	}

	items, err := yamlread.Sequence(steps.Block)
	if err != nil {
		tb.Fatalf("%s: read steps:: %v", aiReviewCalledWorkflowPath, err)
	}

	return strings.Split(string(src), "\n"), lines, jobsFields[0], items
}

func TestAIReviewCalledWorkflowShape(t *testing.T) {
	t.Parallel()

	validateAIReviewCalledWorkflow(t, readAIReviewCalledWorkflow(t))
}

func validateAIReviewCalledWorkflow(tb aiReviewTB, src []byte) {
	tb.Helper()

	raw, lines, job, steps := parseAIReviewCalledWorkflow(tb, src)

	// Name and top-level keys.
	name, ok := aiReviewEntry(tb, lines, "name")
	if !ok {
		tb.Fatalf("%s: the workflow has no name:", aiReviewCalledWorkflowPath)
	}

	if got := aiReviewScalar(tb, name); got != aiReviewCalledWorkflowName {
		tb.Errorf("%s: name: %q, want %q", aiReviewCalledWorkflowPath, got, aiReviewCalledWorkflowName)
	}

	top := aiReviewFields(tb, lines, "the workflow's keys")
	keys := make([]string, 0, len(top))
	for _, field := range top {
		keys = append(keys, field.Key)
	}

	slices.Sort(keys)
	if !slices.Equal(aiReviewCalledTopKeys, keys) {
		tb.Errorf("%s: the workflow's keys are %v, want exactly %v", aiReviewCalledWorkflowPath, keys, aiReviewCalledTopKeys)
	}

	concurrency, ok := aiReviewEntry(tb, lines, "concurrency")
	if !ok || concurrency.Value != "" {
		tb.Fatalf("%s: want a top-level concurrency: block", aiReviewCalledWorkflowPath)
	}

	concurrencyFields := aiReviewFields(tb, concurrency.Block, "concurrency:")
	concurrencyKeys := make([]string, 0, len(concurrencyFields))
	for _, field := range concurrencyFields {
		concurrencyKeys = append(concurrencyKeys, field.Key)
	}

	slices.Sort(concurrencyKeys)
	if want := []string{"cancel-in-progress", "group"}; !slices.Equal(concurrencyKeys, want) {
		tb.Errorf("%s: concurrency: keys are %v, want exactly %v", aiReviewCalledWorkflowPath, concurrencyKeys, want)
	}

	for _, want := range []struct{ key, value string }{
		{key: "group", value: "${{ github.workflow }}-${{ github.ref }}"},
		{key: "cancel-in-progress", value: "${{ github.event_name == 'pull_request' }}"},
	} {
		field, ok := aiReviewFind(concurrencyFields, want.key)
		if !ok || aiReviewScalar(tb, field) != want.value {
			tb.Errorf("%s: concurrency: %s is not %q", aiReviewCalledWorkflowPath, want.key, want.value)
		}
	}

	// Triggers and paths.
	on, ok := aiReviewEntry(tb, lines, "on")
	if !ok || on.Value != "" {
		tb.Fatalf("%s: want an on: block of triggers", aiReviewCalledWorkflowPath)
	}

	triggers := aiReviewFields(tb, on.Block, "on:")
	gotTriggers := make([]string, 0, len(triggers))
	for _, trigger := range triggers {
		gotTriggers = append(gotTriggers, trigger.Key)
	}

	slices.Sort(gotTriggers)
	if !slices.Equal(aiReviewCalledTriggers, gotTriggers) {
		tb.Errorf("%s: on: holds %v, want exactly %v", aiReviewCalledWorkflowPath, gotTriggers, aiReviewCalledTriggers)
	}

	for _, key := range []string{"pull_request", "push"} {
		trigger, ok := aiReviewEntry(tb, on.Block, key)
		if !ok {
			tb.Errorf("%s: on: has no %s: trigger", aiReviewCalledWorkflowPath, key)

			continue
		}

		fields := aiReviewFields(tb, trigger.Block, "on: "+key+":")

		branches, ok := aiReviewFind(fields, "branches")
		if !ok {
			tb.Errorf("%s: on: %s: has no branches:, want [main]", aiReviewCalledWorkflowPath, key)
		} else if got, err := yamlread.List(branches); err != nil || !slices.Equal(got, []string{"main"}) {
			tb.Errorf("%s: on: %s: branches: %v (%v), want [main]", aiReviewCalledWorkflowPath, key, got, err)
		}

		paths, ok := aiReviewFind(fields, "paths")
		if !ok {
			tb.Errorf("%s: on: %s: has no paths:, want exactly %v", aiReviewCalledWorkflowPath, key, aiReviewCalledPaths)

			continue
		}

		got, err := yamlread.List(paths)
		if err != nil {
			tb.Errorf("%s: on: %s: read paths:: %v", aiReviewCalledWorkflowPath, key, err)

			continue
		}

		slices.Sort(got)
		want := slices.Clone(aiReviewCalledPaths)
		slices.Sort(want)

		if !slices.Equal(got, want) {
			tb.Errorf("%s: on: %s: paths: %v, want exactly %v", aiReviewCalledWorkflowPath, key, got, want)
		}
	}

	schedule, ok := aiReviewEntry(tb, on.Block, "schedule")
	if !ok {
		tb.Errorf("%s: on: has no schedule: trigger", aiReviewCalledWorkflowPath)
	} else {
		items, err := yamlread.Sequence(schedule.Block)
		if err != nil {
			tb.Fatalf("%s: on: schedule: read its entries: %v", aiReviewCalledWorkflowPath, err)
		}

		if len(items) != 1 {
			tb.Fatalf("%s: on: schedule: holds %d entries, want one cron", aiReviewCalledWorkflowPath, len(items))
		}

		fields := aiReviewFields(tb, items[0].Lines, "on: schedule: entry")
		if len(fields) != 1 || fields[0].Key != "cron" {
			tb.Errorf("%s: on: schedule: holds %v, want cron alone", aiReviewCalledWorkflowPath, fields)
		} else if got := aiReviewScalar(tb, fields[0]); got != aiReviewCalledCron {
			tb.Errorf("%s: on: schedule: cron is %q, want %q", aiReviewCalledWorkflowPath, got, aiReviewCalledCron)
		}
	}

	// Permissions, secrets and environment.
	permissions, ok := aiReviewEntry(tb, lines, "permissions")
	if !ok || permissions.Value != "{}" {
		tb.Errorf("%s: top-level permissions: is not {}, want nothing granted at the workflow level", aiReviewCalledWorkflowPath)
	}

	jobPermissions, ok := aiReviewEntry(tb, job.Block, "permissions")
	if !ok {
		tb.Fatalf("%s: job %s declares no permissions:", aiReviewCalledWorkflowPath, aiReviewCalledJobID)
	}

	scopes := aiReviewFields(tb, jobPermissions.Block, "job permissions:")
	if len(scopes) != 1 || scopes[0].Key != "contents" || aiReviewScalar(tb, scopes[0]) != "read" {
		tb.Errorf("%s: job %s: permissions: %v, want contents: read alone", aiReviewCalledWorkflowPath, aiReviewCalledJobID, scopes)
	}

	for i, line := range raw {
		if aiReviewCalledSecretsWord.MatchString(line) {
			tb.Errorf("%s: line %d: %q names secrets, and the workflow uses no secret", aiReviewCalledWorkflowPath, i+1, strings.TrimSpace(line))
		}
	}

	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line.Text), "environment:") {
			tb.Errorf("%s: line %d: %q names an environment, and the workflow names none", aiReviewCalledWorkflowPath, line.Num, line.Text)
		}
	}

	// The job and its steps.
	jobFields := aiReviewFields(tb, job.Block, "the job's keys")
	jobKeys := make([]string, 0, len(jobFields))
	for _, field := range jobFields {
		jobKeys = append(jobKeys, field.Key)
	}

	slices.Sort(jobKeys)
	if !slices.Equal(aiReviewCalledJobKeys, jobKeys) {
		tb.Errorf("%s: job %s's keys are %v, want exactly %v", aiReviewCalledWorkflowPath, aiReviewCalledJobID, jobKeys, aiReviewCalledJobKeys)
	}

	jobName, ok := aiReviewEntry(tb, job.Block, "name")
	if !ok || aiReviewScalar(tb, jobName) != aiReviewCalledJobName {
		tb.Errorf("%s: job %s: name: is not %q", aiReviewCalledWorkflowPath, aiReviewCalledJobID, aiReviewCalledJobName)
	}

	jobTimeout, ok := aiReviewFind(jobFields, "timeout-minutes")
	if !ok || aiReviewScalar(tb, jobTimeout) != "10" {
		tb.Errorf("%s: job %s: timeout-minutes is not 10", aiReviewCalledWorkflowPath, aiReviewCalledJobID)
	}

	jobRunsOn, ok := aiReviewFind(jobFields, "runs-on")
	if !ok || aiReviewScalar(tb, jobRunsOn) != "ubuntu-latest" {
		tb.Errorf("%s: job %s: runs-on is not %q", aiReviewCalledWorkflowPath, aiReviewCalledJobID, "ubuntu-latest")
	}

	if len(steps) != 5 {
		tb.Fatalf("%s: job %s has %d steps, want 5", aiReviewCalledWorkflowPath, aiReviewCalledJobID, len(steps))
	}

	wantStepKeys := [][]string{
		{"uses", "with"},
		{"uses", "with"},
		{"id", "name", "run"},
		{"env", "name", "run", "timeout-minutes"},
		{"name", "run"},
	}
	for i, step := range steps {
		fields := aiReviewStepFields(tb, step)
		keys := make([]string, 0, len(fields))
		for _, field := range fields {
			keys = append(keys, field.Key)
		}

		slices.Sort(keys)
		if !slices.Equal(keys, wantStepKeys[i]) {
			tb.Errorf("%s: step %d's keys are %v, want exactly %v: no if, continue-on-error, shell or working-directory beyond the current shape", aiReviewCalledWorkflowPath, i+1, keys, wantStepKeys[i])
		}
	}

	var usesLines []string
	for _, line := range raw {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "uses:") && !strings.HasPrefix(trimmed, "- uses:") {
			continue
		}

		usesLines = append(usesLines, line)
		if !aiReviewCalledUsesLine.MatchString(line) {
			tb.Errorf("%s: %q is no action pinned to a 40-hex commit with a # vX.Y.Z comment", aiReviewCalledWorkflowPath, trimmed)
		}
	}

	if len(usesLines) != 2 {
		tb.Errorf("%s: holds %d uses: lines, want the two actions of the two first steps", aiReviewCalledWorkflowPath, len(usesLines))
	}

	first := aiReviewStepFields(tb, steps[0])
	if uses, ok := aiReviewUses(tb, first); !ok || !strings.HasPrefix(uses, "actions/checkout@") {
		tb.Errorf("%s: step 1 uses %q, want actions/checkout at a pinned commit", aiReviewCalledWorkflowPath, uses)
	}

	if v, ok := aiReviewWithScalar(tb, first, "persist-credentials"); !ok || v != "false" {
		tb.Errorf("%s: step 1's persist-credentials is %q (set %t), want false", aiReviewCalledWorkflowPath, v, ok)
	}

	second := aiReviewStepFields(tb, steps[1])
	if uses, ok := aiReviewUses(tb, second); !ok || !strings.HasPrefix(uses, "actions/setup-go@") {
		tb.Errorf("%s: step 2 uses %q, want actions/setup-go at a pinned commit", aiReviewCalledWorkflowPath, uses)
	}

	if v, ok := aiReviewWithScalar(tb, second, "cache"); !ok || v != "false" {
		tb.Errorf("%s: step 2's cache is %q (set %t), want false", aiReviewCalledWorkflowPath, v, ok)
	}

	pinStep := aiReviewStepFields(tb, steps[2])
	pinID, ok := aiReviewFind(pinStep, "id")
	if !ok || aiReviewScalar(tb, pinID) != "pin" {
		tb.Errorf("%s: step 3's id is not pin", aiReviewCalledWorkflowPath)
	}

	pinRun, ok := aiReviewFind(pinStep, "run")
	if !ok {
		tb.Fatalf("%s: step 3 has no run:", aiReviewCalledWorkflowPath)
	}

	wantPinRun := "set -euo pipefail\n" +
		"sha=\"$(go run ./ci/aireviewcall pin -caller .github/workflows/ai-review.yml)\"\n" +
		"echo \"sha=${sha}\" >> \"${GITHUB_OUTPUT}\""
	if got := aiReviewCalledRunText(tb, raw, pinRun); got != wantPinRun {
		tb.Errorf("%s: step 3 runs %q, want exactly %q", aiReviewCalledWorkflowPath, got, wantPinRun)
	}

	for i, step := range steps[2:5] {
		if _, ok := aiReviewFind(aiReviewStepFields(tb, step), "with"); ok {
			tb.Errorf("%s: step %d holds a with:, want none on steps 3 to 5", aiReviewCalledWorkflowPath, i+3)
		}
	}

	for _, i := range []int{0, 1, 2, 4} {
		if _, ok := aiReviewFind(aiReviewStepFields(tb, steps[i]), "env"); ok {
			tb.Errorf("%s: step %d holds an env:, want env: on step 4 alone", aiReviewCalledWorkflowPath, i+1)
		}
	}

	fetchStep := aiReviewStepFields(tb, steps[3])
	fetchTimeout, ok := aiReviewFind(fetchStep, "timeout-minutes")
	if !ok || aiReviewScalar(tb, fetchTimeout) != "3" {
		tb.Errorf("%s: step 4's timeout-minutes is not 3", aiReviewCalledWorkflowPath)
	}

	fetchEnvEntry, ok := aiReviewFind(fetchStep, "env")
	if !ok || fetchEnvEntry.Value != "" {
		tb.Fatalf("%s: step 4 has no env: block, want GH_TOKEN and AGENT_CI_SHA", aiReviewCalledWorkflowPath)
	}

	envValues := map[string]string{}
	var envKeys []string
	for _, l := range fetchEnvEntry.Block {
		name, rest, found := strings.Cut(l.Text, ": ")
		if l.Indent != fetchEnvEntry.Block[0].Indent || !found || name == "" {
			tb.Fatalf("%s: line %d: %q is not one env entry this test understands", aiReviewCalledWorkflowPath, l.Num, l.Text)
		}

		value, err := yamlread.Scalar(strings.TrimSpace(rest))
		if err != nil {
			tb.Fatalf("%s: line %d: %s: %v", aiReviewCalledWorkflowPath, l.Num, name, err)
		}

		envKeys = append(envKeys, name)
		envValues[name] = value
	}

	slices.Sort(envKeys)
	if wantKeys := []string{"AGENT_CI_SHA", "GH_TOKEN"}; !slices.Equal(envKeys, wantKeys) {
		tb.Errorf("%s: step 4's env: keys are %v, want exactly %v", aiReviewCalledWorkflowPath, envKeys, wantKeys)
	}

	wantAuth, wantSHA := "${{ github.token }}", "${{ steps.pin.outputs.sha }}"
	if envValues["GH_TOKEN"] != wantAuth || envValues["AGENT_CI_SHA"] != wantSHA {
		tb.Errorf("%s: step 4's env: is %v, want GH_TOKEN=%q, AGENT_CI_SHA=%q", aiReviewCalledWorkflowPath, envValues, wantAuth, wantSHA)
	}

	fetchRun, ok := aiReviewFind(fetchStep, "run")
	if !ok {
		tb.Fatalf("%s: step 4 has no run:", aiReviewCalledWorkflowPath)
	}

	wantFetchScript := "set -euo pipefail\n" +
		"if [[ ! \"${AGENT_CI_SHA}\" =~ ^[0-9a-f]{40}$ ]]; then\n" +
		"  echo \"::error title=AI review called workflow::the agent-ci pin is no 40-hex commit\"\n" +
		"  exit 1\n" +
		"fi\n" +
		"timeout 2m gh api -H 'Accept: application/vnd.github.raw+json' \\\n" +
		"  \"repos/timothymamo/agent-ci/contents/.github/workflows/ai-review.yml?ref=${AGENT_CI_SHA}\" \\\n" +
		"  > \"${RUNNER_TEMP}/agent-ci-ai-review.yml\""
	if got := aiReviewCalledRunText(tb, raw, fetchRun); got != wantFetchScript {
		tb.Errorf("%s: step 4 runs %q, want exactly %q", aiReviewCalledWorkflowPath, got, wantFetchScript)
	}

	checkStep := aiReviewStepFields(tb, steps[4])
	checkRun, ok := aiReviewFind(checkStep, "run")
	if !ok {
		tb.Fatalf("%s: step 5 has no run:", aiReviewCalledWorkflowPath)
	}

	wantCheckRun := `go run ./ci/aireviewcall check -called "${RUNNER_TEMP}/agent-ci-ai-review.yml"`
	if got := aiReviewCalledRunText(tb, raw, checkRun); got != wantCheckRun {
		tb.Errorf("%s: step 5 runs %q, want exactly %q", aiReviewCalledWorkflowPath, got, wantCheckRun)
	}

	for i, line := range raw {
		if !strings.Contains(line, "github.token") {
			continue
		}

		if strings.TrimSpace(line) != "GH_TOKEN: ${{ github.token }}" {
			tb.Errorf("%s: line %d: %q names github.token away from the fetch step's GH_TOKEN env entry", aiReviewCalledWorkflowPath, i+1, strings.TrimSpace(line))
		}
	}

	if !strings.Contains(string(src), "persist-credentials: false") {
		tb.Errorf("%s: no persist-credentials: false", aiReviewCalledWorkflowPath)
	}
}

// aiReviewStopped is the panic a recording aiReviewTB uses to stop where a
// *testing.T's Fatalf would stop the test.
type aiReviewStopped struct{}

type aiReviewRecorder struct {
	errs []string
}

func (*aiReviewRecorder) Helper() {}

func (r *aiReviewRecorder) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

func (r *aiReviewRecorder) Fatalf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))

	panic(aiReviewStopped{})
}

func aiReviewCalledReplace(t *testing.T, src, old, new string) string {
	t.Helper()

	if n := strings.Count(src, old); n != 1 {
		t.Fatalf("mutation: %q occurs %d times in %s, want exactly once", old, n, aiReviewCalledWorkflowPath)
	}

	return strings.Replace(src, old, new, 1)
}

// TestAIReviewCalledWorkflowShapePinsFire holds the shape test's pins to fire:
// each mutated copy of the real workflow must draw at least one failure from
// the same assertions, so no pin can be weakened into a test that passes
// whatever the file says.
func TestAIReviewCalledWorkflowShapePinsFire(t *testing.T) {
	t.Parallel()

	src := string(readAIReviewCalledWorkflow(t))

	tests := []struct {
		name   string
		mutate func(t *testing.T, src string) string
	}{
		{
			name: "if: on step 5",
			mutate: func(t *testing.T, src string) string {
				t.Helper()

				return aiReviewCalledReplace(t, src,
					"      - name: Check the called workflow\n        run:",
					"      - name: Check the called workflow\n        if: true\n        run:")
			},
		},
		{
			name: "continue-on-error on step 5",
			mutate: func(t *testing.T, src string) string {
				t.Helper()

				return aiReviewCalledReplace(t, src,
					"      - name: Check the called workflow\n        run:",
					"      - name: Check the called workflow\n        continue-on-error: true\n        run:")
			},
		},
		{
			name: "toJSON( secrets ) in a comment",
			mutate: func(t *testing.T, src string) string {
				t.Helper()

				return src + "\n# ${{ toJSON( secrets ) }}\n"
			},
		},
		{
			name: "timeout-minutes changed",
			mutate: func(t *testing.T, src string) string {
				t.Helper()

				return aiReviewCalledReplace(t, src, "    timeout-minutes: 10\n", "    timeout-minutes: 15\n")
			},
		},
		{
			name: "runs-on self-hosted",
			mutate: func(t *testing.T, src string) string {
				t.Helper()

				return aiReviewCalledReplace(t, src, "    runs-on: ubuntu-latest\n", "    runs-on: self-hosted\n")
			},
		},
		{
			name: "concurrency changed",
			mutate: func(t *testing.T, src string) string {
				t.Helper()

				return aiReviewCalledReplace(t, src,
					"group: ${{ github.workflow }}-${{ github.ref }}",
					"group: ${{ github.workflow }}")
			},
		},
		{
			name: "an extra line in the fetch script",
			mutate: func(t *testing.T, src string) string {
				t.Helper()

				return aiReviewCalledReplace(t, src,
					"          > \"${RUNNER_TEMP}/agent-ci-ai-review.yml\"",
					"          > \"${RUNNER_TEMP}/agent-ci-ai-review.yml\"\n          echo extra")
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mutated := tc.mutate(t, src)
			if mutated == src {
				t.Fatalf("mutation %s changed nothing", tc.name)
			}

			rec := &aiReviewRecorder{}

			func() {
				defer func() {
					if r := recover(); r != nil {
						if _, ok := r.(aiReviewStopped); !ok {
							panic(r)
						}
					}
				}()

				validateAIReviewCalledWorkflow(rec, []byte(mutated))
			}()

			if len(rec.errs) == 0 {
				t.Errorf("the shape assertions accepted %s, want it refused", tc.name)
			}
		})
	}
}

func aiReviewCalledRunText(tb aiReviewTB, raw []string, run yamlread.Entry) string {
	tb.Helper()

	if !aiReviewBlockIndicator(run.Value) {
		return strings.TrimSpace(aiReviewText(run))
	}

	script, err := yamlread.LiteralBlock(raw, run)
	if err != nil {
		tb.Fatalf("%s: line %d: read the run: script: %v", aiReviewCalledWorkflowPath, run.Num, err)
	}

	return script
}

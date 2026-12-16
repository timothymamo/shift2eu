package architecture_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/test/internal/releasetarget"
)

// ciMatrixEntry matches one entry of the lint-target matrix as the workflow
// writes it: a flow mapping on one line, with a quoted cgo value.
var ciMatrixEntry = regexp.MustCompile(`^- \{ goos: ([a-z0-9]+), goarch: ([a-z0-9]+), cgo: "([^"]*)" \}$`)

// githubJobID is GitHub's job-id grammar: a letter or _, then letters, digits,
// _ and -. workflowJobs holds every id to it once unquoted, so a spelling the
// guards would read as another id (an escape, a space before the colon, a
// quote on one side, an empty id) is an error, never a job no rule matches
// (issue #723).
var githubJobID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// golangciLintActionPin matches a golangci-lint action step's uses: as the
// workflow pins it: a 40-hex commit and the version comment Renovate moves with
// it. A tag or branch floats, and a pin without the comment hides which release
// the SHA is (issue #1009).
var golangciLintActionPin = regexp.MustCompile(`^golangci/golangci-lint-action@[0-9a-f]{40}[ \t]+# v[0-9]+\.[0-9]+\.[0-9]+$`)

// ciLine is one content line of a workflow: neither blank nor only a comment,
// with the number of spaces before it.
type ciLine struct {
	// num is the line number, counted from 1.
	num int
	// indent is the number of spaces before text.
	indent int
	// text is the line, with white space trimmed from both ends.
	text string
}

// matrixEntry is one platform the lint-target matrix lints.
type matrixEntry struct {
	// num is the line number of the entry.
	num    int
	goos   string
	goarch string
	cgo    string
}

// ciKey is one key of a workflow mapping: its name, without the colon and the
// value, and the line it sits on.
type ciKey struct {
	num  int
	name string
}

// ciItem is one item of a workflow list: the line it starts on and the lines
// that belong to it, its first line read as a key of the item rather than as
// the marker of a list.
type ciItem struct {
	// num is the line number of the item's first line.
	num   int
	lines []ciLine
}

// TestCILintMatrixCoversEveryReleaseTarget pins the CI lint matrix to the
// release: .github/workflows/ci.yml lints every goos/goarch pair
// .goreleaser.yaml builds with cgo off, plus one native entry with cgo on, and
// keeps the one Lint job that is a required status check on main over the
// matrix. A target missing from the matrix ships with its files unlinted, and a
// Lint job renamed away leaves the check main requires unreported (issue #39).
func TestCILintMatrixCoversEveryReleaseTarget(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	// .goreleaser.yaml is the one source of the release platforms: the matrix
	// is checked against it rather than against a copy pinned here.
	goreleaser, err := os.ReadFile(filepath.Join(root, ".goreleaser.yaml"))
	if err != nil {
		t.Fatalf("read .goreleaser.yaml: %v", err)
	}

	targets, err := releasetarget.Read(goreleaser)
	if err != nil {
		t.Fatalf("releasetarget.Read(.goreleaser.yaml): %v", err)
	}

	if len(targets) == 0 {
		t.Fatal("releasetarget.Read(.goreleaser.yaml) returned no target, so this test would pin nothing")
	}

	// wantRelease is the goos/goarch of every matrix entry with cgo "0", sorted:
	// the release platforms plus js/wasm, the site's target, which no release
	// build lists. An entry without it leaves the site's js && wasm files
	// unlinted in CI, so it is required here as an explicit extra target (PRD
	// #297).
	wantRelease := wantLintTargets(targets)

	ci, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	jobs, err := workflowJobs(string(ci))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	// The top level is a closed schema too: a workflow-level env: (GOFLAGS,
	// GOEXPERIMENT, ...) or defaults: reaches every step of every job, the
	// golangci-lint step's included, and decides what it lints.
	topLines, err := ciLines(string(ci))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	for _, l := range topLines {
		if l.indent != 0 {
			continue
		}

		for _, key := range []string{"env", "defaults"} {
			if l.text == key+":" || strings.HasPrefix(l.text, key+": ") {
				t.Errorf("line %d: .github/workflows/ci.yml holds a top-level %s:, which reaches the golangci-lint step and decides what it lints: set the step's own env: instead",
					l.num, key)
			}
		}
	}

	wantKeys(t, "top level of .github/workflows/ci.yml", topLines, "name", "on", "permissions", "concurrency", "jobs")

	job, ok := jobs["lint-target"]
	if !ok {
		t.Fatalf(".github/workflows/ci.yml has no lint-target job under jobs:, so no CI run lints a release target; jobs found: %s",
			strings.Join(jobIDs(jobs), ", "))
	}

	// The job is read as a closed schema: a key beyond the ones named here holds
	// a condition, an environment, a runner change or an excuse for a failing
	// entry that would decide what CI lints without this test seeing it.
	wantKeys(t, "lint-target job", job, "name", "runs-on", "timeout-minutes", "strategy", "steps")

	// The cgo "1" matrix entry lints the runner's own platform, so the runner
	// must be the one that entry names.
	if num, got, ok := ciScalar(job, "runs-on"); !ok {
		t.Errorf("the lint-target job holds no runs-on:, so nothing pins the runner its cgo \"1\" entry assumes")
	} else if got != "ubuntu-latest" {
		t.Errorf("line %d: the lint-target job runs on %q, want %q: the cgo \"1\" entry is that runner's platform",
			num, got, "ubuntu-latest")
	}

	strategy, ok := ciBlock(job, "strategy")
	if !ok {
		t.Fatalf("the lint-target job holds no strategy: mapping, so it has no matrix of targets")
	}

	wantKeys(t, "lint-target job's strategy", strategy, "fail-fast", "matrix")

	// One failing target must not cancel the runs of the others: their results
	// are what tells a red Lint which platforms are clean.
	if num, got, ok := ciScalar(strategy, "fail-fast"); !ok {
		t.Errorf("the lint-target job's strategy: holds no fail-fast:, so one failing target may cancel the runs of the others")
	} else if got != "false" {
		t.Errorf("line %d: strategy: fail-fast is %q, want %q, so one failing target does not cancel the runs of the others",
			num, got, "false")
	}

	matrix, ok := ciBlock(strategy, "matrix")
	if !ok {
		t.Fatalf("the lint-target job's strategy: holds no matrix: mapping, so it has no list of targets")
	}

	// A base axis beside include: folds the two together, and a linted target
	// that the axis does not place drops out of the matrix.
	wantKeys(t, "lint-target job's strategy: matrix", matrix, "include")

	include, ok := ciBlock(matrix, "include")
	if !ok {
		t.Fatalf("the lint-target job's strategy: matrix: holds no include: list, so it lints no target")
	}

	if len(include) == 0 {
		t.Fatalf("the lint-target job's strategy: matrix: include: list is empty, so it lints no target")
	}

	entries := parseMatrixEntries(t, include)

	// An entry with cgo "0" is a release target; the one with cgo "1" is the
	// runner's native run, which make test's -race build compiles.
	var release []string

	var native []matrixEntry

	for _, entry := range entries {
		switch entry.cgo {
		case "0":
			release = append(release, entry.goos+"/"+entry.goarch)
		case "1":
			native = append(native, entry)
		default:
			t.Errorf("line %d: the %s/%s entry has cgo %q, want \"0\" for a release target or \"1\" for the native run",
				entry.num, entry.goos, entry.goarch, entry.cgo)
		}
	}

	slices.Sort(release)

	if diff := cmp.Diff(wantRelease, release); diff != "" {
		t.Errorf("the entries with cgo \"0\" (-want +got):\n%s\nThe release platforms come from .goreleaser.yaml; every one needs a matrix entry or it ships unlinted",
			diff)
	}

	if len(native) != 1 {
		t.Errorf("%d entries with cgo \"1\", want exactly one native entry for linux/amd64", len(native))
	} else if entry := native[0]; entry.goos != "linux" || entry.goarch != "amd64" {
		t.Errorf("line %d: the entry with cgo \"1\" is %s/%s, want linux/amd64, the runner's platform",
			entry.num, entry.goos, entry.goarch)
	}

	// The golangci-lint step passes the entry's platform to the linter, and
	// skips the action's cache, which keys on the runner OS alone and would
	// let one target's cache entry hide another's issues.
	wantJobLines := []string{
		"GOOS: ${{ matrix.goos }}",
		"GOARCH: ${{ matrix.goarch }}",
		"CGO_ENABLED: ${{ matrix.cgo }}",
		"skip-cache: true",
	}

	for _, want := range wantJobLines {
		if !slices.ContainsFunc(job, func(l ciLine) bool { return l.text == want }) {
			t.Errorf("the lint-target job holds no line %q, so its golangci-lint step would not lint the matrix entry's platform",
				want)
		}
	}

	// The steps are read as a closed schema too: the platform a run lints must
	// come from the one golangci-lint step's own env: block, and no other step
	// of the job may set it, skip a target or excuse a failure.
	steps, ok := ciBlock(job, "steps")
	if !ok {
		t.Fatalf("the lint-target job holds no steps: list, so it runs no golangci-lint")
	}

	items, err := ciItems(steps)
	if err != nil {
		t.Fatalf("the lint-target job's steps: %v", err)
	}

	lintStep := -1

	for i, item := range items {
		num, uses, ok := ciScalar(item.lines, "uses")
		if !ok || !strings.HasPrefix(uses, "golangci/golangci-lint-action@") {
			continue
		}

		if lintStep >= 0 {
			t.Errorf("line %d: a second step runs %q, want exactly one step running the linter", num, uses)

			continue
		}

		lintStep = i
	}

	if lintStep < 0 {
		t.Fatalf("no step of the lint-target job uses golangci/golangci-lint-action@…, so CI lints nothing")
	}

	for _, item := range items {
		keys, err := ciKeys(item.lines)
		if err != nil {
			t.Errorf("the lint-target job's steps: %v", err)

			continue
		}

		// Neither a skipped step nor an excused one may hide a target's
		// issues from the Lint check.
		for _, key := range keys {
			if key.name == "continue-on-error" || key.name == "if" {
				t.Errorf("line %d: a step of the lint-target job holds %q, want no step skipped or excused: one failing target must fail Lint",
					key.num, key.name)
			}
		}
	}

	for i, item := range items {
		if i == lintStep {
			continue
		}

		env, ok := ciBlock(item.lines, "env")
		if !ok {
			continue
		}

		keys, err := ciKeys(env)
		if err != nil {
			t.Errorf("line %d: the env: block of a step of the lint-target job: %v", item.num, err)

			continue
		}

		for _, key := range keys {
			if slices.Contains(lintStepSettings, key.name) {
				t.Errorf("line %d: the env: block of the step on line %d sets %s, want the platform set in the golangci-lint step's own env: block only",
					key.num, item.num, key.name)
			}
		}
	}

	// A run with args: of its own or an install-mode: would take itself out of
	// the platform the entry names, or out of the version CI pins.
	with, ok := ciBlock(items[lintStep].lines, "with")
	if !ok {
		t.Fatalf("line %d: the golangci-lint step holds no with: block, so its version floats",
			items[lintStep].num)
	}

	wantKeys(t, "golangci-lint step's with: block", with, "version", "skip-cache")

	if num, got, ok := ciScalar(with, "version"); !ok || got == "" {
		t.Errorf("line %d: the golangci-lint step's with: block holds no version, so the linter version floats", num)
	}

	if num, got, ok := ciScalar(with, "skip-cache"); !ok {
		t.Errorf("the golangci-lint step's with: block holds no skip-cache:, want true: the action's cache key names only the runner OS, so an entry of one target can hide another target's issues")
	} else if got != "true" {
		t.Errorf("line %d: the golangci-lint step's skip-cache is %q, want %q: the action's cache key names only the runner OS, so an entry of one target can hide another target's issues",
			num, got, "true")
	}

	env, ok := ciBlock(items[lintStep].lines, "env")
	if !ok {
		t.Fatalf("line %d: the golangci-lint step holds no env: block, so it would lint the runner's platform for every entry",
			items[lintStep].num)
	}

	// Beside the platform, the step pins the build settings make lint
	// exports, so CI and a local make lint type-check the same files.
	wantExactLines(t, fmt.Sprintf("env: block of the golangci-lint step on line %d", items[lintStep].num), env, []string{
		"GOOS: ${{ matrix.goos }}",
		"GOARCH: ${{ matrix.goarch }}",
		"CGO_ENABLED: ${{ matrix.cgo }}",
		"GOFLAGS: -mod=readonly",
		"GOAMD64: v1",
		"GOARM64: v8.0",
		`GOWORK: "off"`, // quoted: a YAML 1.1 reader takes a bare off for false
		`GOEXPERIMENT: ""`,
	})

	// The setup-go step skips its cache: its key names only the runner OS and
	// go.sum, so a matrix entry would save a cache shared with the Test job
	// that lacks the -race build output Test restores it for.
	setupGo := slices.IndexFunc(items, func(item ciItem) bool {
		_, uses, ok := ciScalar(item.lines, "uses")

		return ok && strings.HasPrefix(uses, "actions/setup-go@")
	})
	if setupGo < 0 {
		t.Fatalf("no step of the lint-target job uses actions/setup-go@…, so the go version the linter type-checks with floats")
	}

	setupWith, ok := ciBlock(items[setupGo].lines, "with")
	if !ok {
		t.Fatalf("line %d: the setup-go step holds no with: block, want go-version-file: go.mod and cache: false", items[setupGo].num)
	}

	wantExactLines(t, fmt.Sprintf("with: block of the setup-go step on line %d", items[setupGo].num), setupWith, []string{
		"go-version-file: go.mod",
		"cache: false",
	})

	// test/lint runs once, in a job of its own (issue #1009): no step of
	// lint-target runs it, so the matrix's eight entries do not run the same
	// probes eight times and one target cannot stand for all of them.
	for _, item := range items {
		script, ok, err := ciRunScript(item.lines)
		if err != nil {
			t.Errorf("line %d: the lint-target job's run: step: %v", item.num, err)

			continue
		}

		if !ok {
			continue
		}

		for _, l := range script {
			if strings.Contains(l.text, "./test/lint/") {
				t.Errorf("line %d: the lint-target job runs ./test/lint/, want it in one job of its own outside the matrix: the lint probes depend on no target (issue #1009)",
					l.num)
			}
		}
	}

	// The job that runs test/lint once, outside the matrix: the Lint check
	// needs it beside lint-target and lint-shell.
	testLintJobs := ciJobsRunningTestLint(t, jobs)

	probeID := ""

	for _, id := range testLintJobs {
		if id == "lint-target" {
			continue
		}

		if probeID != "" {
			t.Errorf("ci.yml runs go test ... ./test/lint/ in more than one job outside lint-target (%s and %s), want exactly one (issue #1009)",
				probeID, id)

			continue
		}

		probeID = id
	}

	if probeID == "" {
		t.Fatalf("no job of ci.yml outside lint-target runs go test ... ./test/lint/, so the lint probes would run nowhere once they leave the matrix (issue #1009)")
	}

	// Lint is a required status check on main, and a matrix reports one check
	// per entry: the lint job reports the matrix under that one name.
	aggregate, ok := jobs["lint"]
	if !ok {
		t.Fatalf(".github/workflows/ci.yml has no lint job under jobs:, so the Lint status check main requires is never reported")
	}

	wantAggregateLines := []string{
		"name: Lint",
		"if: ${{ always() }}",
	}

	for _, want := range wantAggregateLines {
		if !slices.ContainsFunc(aggregate, func(l ciLine) bool { return l.text == want }) {
			t.Errorf("the lint job holds no line %q, want the matrix reported as the one Lint check main requires",
				want)
		}
	}

	// The aggregate job is read as a closed schema: a key of its own could
	// change what the required Lint check reports, or excuse a failing run.
	wantKeys(t, "lint job", aggregate, "name", "needs", "if", "runs-on", "steps")

	for _, want := range []struct{ key, value string }{
		{"name", "Lint"},
		// always(): a run cancelled by a newer push must fail the required
		// Lint check, which GitHub counts as passing when it is skipped. A
		// failed or skipped entry still runs this job too, which fails.
		{"if", "${{ always() }}"},
	} {
		if num, got, ok := ciScalar(aggregate, want.key); !ok {
			t.Errorf("the lint job holds no %s: key, want %q", want.key, want.value)
		} else if got != want.value {
			t.Errorf("line %d: the lint job's %s is %q, want %q", num, want.key, got, want.value)
		}
	}

	// lint-shell runs shellcheck, actionlint and gitleaks once (issue #164,
	// docs/adr/0057), and the job that runs the lint probes runs once (issue
	// #1009): the Lint check gates them all as it gates the matrix. It needs
	// no co-author job (issue #723): that check is coauthor-trailers.yml's own
	// and required on its own, so the Lint check must report nothing about it,
	// which a Lint that still waited on it would either block or report wrongly.
	needs, hasNeeds, err := jobNeeds(aggregate)
	if err != nil {
		t.Errorf("the lint job's needs: %v", err)
	}

	if !hasNeeds {
		t.Errorf("the lint job holds no needs: key, want lint-target, lint-shell and %s", probeID)
	} else {
		wantNeeds := []string{"lint-target", "lint-shell", probeID}
		slices.Sort(wantNeeds)

		gotNeeds := slices.Clone(needs)
		slices.Sort(gotNeeds)

		if diff := cmp.Diff(wantNeeds, gotNeeds); diff != "" {
			t.Errorf("the lint job's needs (-want +got):\n%s\nWant the matrix, lint-shell and %s, the job that runs the lint probes, and nothing else",
				diff, probeID)
		}
	}

	aggregateSteps, ok := ciBlock(aggregate, "steps")
	if !ok {
		t.Fatalf("the lint job holds no steps: list, so it reports a result it never checks")
	}

	aggregateItems, err := ciItems(aggregateSteps)
	if err != nil {
		t.Fatalf("the lint job's steps: %v", err)
	}

	if len(aggregateItems) != 1 {
		t.Fatalf("the lint job holds %d steps, want exactly one step reading the matrix result", len(aggregateItems))
	}

	step := aggregateItems[0]

	for _, key := range []string{"continue-on-error", "if"} {
		if _, _, ok := ciScalar(step.lines, key); ok {
			t.Errorf("line %d: the lint job's step holds %q, want no step skipped or excused: the Lint check must fail whenever a target did",
				step.num, key)
		}
	}

	stepEnv, ok := ciBlock(step.lines, "env")
	if !ok {
		t.Fatalf("line %d: the lint job's step holds no env: block, so it reads no matrix result", step.num)
	}

	stepEnvValues, err := ciEnvMapping(stepEnv)
	if err != nil {
		t.Fatalf("line %d: env: block of the lint job's step: %v", step.num, err)
	}

	wantFixedEnv := map[string]string{
		"RESULT":       "${{ needs.lint-target.result }}",
		"SHELL_RESULT": "${{ needs.lint-shell.result }}",
	}

	probeVar := ""

	for name, value := range stepEnvValues {
		if want, ok := wantFixedEnv[name]; ok {
			if value != want {
				t.Errorf("line %d: the lint job's step env: %s is %q, want %q", step.num, name, value, want)
			}

			delete(wantFixedEnv, name)

			continue
		}

		if value == fmt.Sprintf("${{ needs.%s.result }}", probeID) {
			if probeVar != "" {
				t.Errorf("line %d: the lint job's step env: reads %s's result twice (%s and %s), want once", step.num, probeID, probeVar, name)
			}

			probeVar = name

			continue
		}

		t.Errorf("line %d: the lint job's step env: %s is %q, want %q, %q or ${{ needs.%s.result }}",
			step.num, name, value, "${{ needs.lint-target.result }}", "${{ needs.lint-shell.result }}", probeID)
	}

	for name := range wantFixedEnv {
		t.Errorf("line %d: the lint job's step env: holds no %s", step.num, name)
	}

	if probeVar == "" {
		t.Errorf("line %d: the lint job's step env: holds no variable reading ${{ needs.%s.result }}, want it to check the lint probe job's result as it checks lint-target and lint-shell (issue #1009)",
			step.num, probeID)
	}

	run, ok := ciBlock(step.lines, "run")
	if !ok {
		t.Fatalf("line %d: the lint job's step holds no run: script, so it fails on nothing", step.num)
	}

	// The script is pinned whole, block by block: a check by substring lets
	// `... && false; then` or `exit 1 || true` through.
	if num, got, _ := ciScalar(step.lines, "run"); got != "|" {
		t.Errorf("line %d: the lint job's step opens its run: with %q, want a plain block scalar %q", num, got, "|")
	}

	script := make([]string, 0, len(run))
	for _, l := range run {
		script = append(script, l.text)
	}

	type resultCheck struct {
		job      string
		variable string
	}

	wantChecks := []resultCheck{
		{job: "lint-target", variable: "RESULT"},
		{job: "lint-shell", variable: "SHELL_RESULT"},
	}
	if probeVar != "" {
		wantChecks = append(wantChecks, resultCheck{job: probeID, variable: probeVar})
	}

	var wantBlocks, gotBlocks []string

	for _, check := range wantChecks {
		wantBlocks = append(wantBlocks, strings.Join([]string{
			`if [ "$` + check.variable + `" != "success" ]; then`,
			`echo "` + check.job + ` finished with result '$` + check.variable + `', want 'success'" >&2`,
			`exit 1`,
			`fi`,
		}, "\n"))
	}

	if len(script)%4 != 0 || len(script) == 0 {
		t.Errorf("the lint job's run: script on line %d holds %d lines, want whole 4-line result checks, one per needed job",
			step.num, len(script))
	} else {
		for i := 0; i < len(script); i += 4 {
			gotBlocks = append(gotBlocks, strings.Join(script[i:i+4], "\n"))
		}
	}

	slices.Sort(wantBlocks)
	slices.Sort(gotBlocks)

	if diff := cmp.Diff(wantBlocks, gotBlocks); diff != "" {
		t.Errorf("the lint job's run: script on line %d (-want +got):\n%s\nWant a non-success result of the matrix, of lint-shell or of %s, the job that runs the lint probes, to fail the Lint check, and nothing else: the co-author check is its own required workflow (issue #723), so no result of it can excuse or fail this one",
			step.num, diff, probeID)
	}

	checkLintShellJob(t, jobs)
}

// wantExactScript asserts that a run: script is exactly want, line by line and
// in that order: a script runs in order, so a pin that ignored the order would
// let a second cd, a second command or a || true through.
func wantExactScript(t *testing.T, what string, script []ciLine, want []string) {
	t.Helper()

	got := make([]string, 0, len(script))
	for _, l := range script {
		got = append(got, l.text)
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the %s (-want +got):\n%s", what, diff)
	}
}

// ciRunScript returns the lines a step's run: hands the shell: the value of a
// `run: command` line as its one line, or the lines of a `run: |` block scalar.
// Any other block indicator is an error naming the style it found: a folded or
// chomped block hands the shell other text than the lines it holds (issue #706).
func ciRunScript(step []ciLine) (script []ciLine, ok bool, err error) {
	num, value, ok := ciScalar(step, "run")
	if !ok {
		return nil, false, nil
	}

	if value == "|" {
		script, _ = ciBlock(step, "run")

		return script, true, nil
	}

	if strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">") {
		return nil, true, fmt.Errorf("line %d: run: uses the block indicator %q, want a literal `run: |` block or a "+
			"one-line command: any other style hands the shell other text than the lines it holds (issue #706)", num, value)
	}

	return []ciLine{{num: num, indent: 0, text: value}}, true, nil
}

// TestCIRunScriptAcceptsOnlyALiteralBlockScalar pins ciRunScript to the styles
// a workflow's run: may use and nothing else (issue #706): a `run: |` block
// hands the shell exactly the lines it holds, a `run: command` line its one
// command, and every other block indicator is refused with an error that names
// it. A folded `run: >` joins its lines instead of keeping them apart, and the
// chomping indicators of `|+`, `|-`, `>-` and `>+` change the value's trailing
// newlines, so a pin read from one of them would pin a script the step never
// runs: the coauthor-trailers pins are read through here (issue #689).
func TestCIRunScriptAcceptsOnlyALiteralBlockScalar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// doc is the YAML snippet of a step, fed to ciRunScript as its lines.
		doc string
		// want is the text of the lines the step's run: hands the shell, and nil
		// when the style is refused or the step holds no run: at all.
		want []string
		// wantRun is whether the step holds a run:, whatever the style of its value.
		wantRun bool
		// refuses is the block indicator the run: uses, which the refusal's error
		// must name, and empty for a step ciRunScript accepts.
		refuses string
	}{
		{
			name:    "a literal block scalar",
			doc:     "run: |\n  make lint\n",
			want:    []string{"make lint"},
			wantRun: true,
		},
		{
			name: "a literal block scalar of several lines",
			doc:  "run: |\n  cd \"$RUNNER_TEMP/work\"\n  go test ./test/lint/\n",
			want: []string{
				`cd "$RUNNER_TEMP/work"`,
				"go test ./test/lint/",
			},
			wantRun: true,
		},
		{
			name:    "a one-line command",
			doc:     "run: make lint\n",
			want:    []string{"make lint"},
			wantRun: true,
		},
		{
			name:    "a folded block scalar",
			doc:     "run: >\n  make lint\n",
			wantRun: true,
			refuses: ">",
		},
		{
			name:    "a literal block scalar keeping its final newlines",
			doc:     "run: |+\n  make lint\n",
			wantRun: true,
			refuses: "|+",
		},
		{
			name:    "a literal block scalar stripping its final newline",
			doc:     "run: |-\n  make lint\n",
			wantRun: true,
			refuses: "|-",
		},
		{
			name:    "a folded block scalar stripping its final newline",
			doc:     "run: >-\n  make lint\n",
			wantRun: true,
			refuses: ">-",
		},
		{
			name:    "a folded block scalar keeping its final newlines",
			doc:     "run: >+\n  make lint\n",
			wantRun: true,
			refuses: ">+",
		},
		{
			name: "a step with no run:",
			doc:  "uses: actions/checkout@v4\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			step, err := ciLines(tc.doc)
			if err != nil {
				t.Fatalf("ciLines(%q): %v", tc.doc, err)
			}

			script, ok, err := ciRunScript(step)

			if ok != tc.wantRun {
				t.Fatalf("ciRunScript(%q) reported that the step holds a run: %t, want %t", tc.doc, ok, tc.wantRun)
			}

			if tc.refuses != "" {
				if err == nil {
					t.Fatalf("ciRunScript(%q) accepted the block indicator %q, want an error naming it: a run: of that style "+
						"does not hand the shell the lines it holds (issue #706)", tc.doc, tc.refuses)
				}

				if !strings.Contains(err.Error(), tc.refuses) {
					t.Errorf("ciRunScript(%q) refused the block with %q, want the error to name the indicator %q it found",
						tc.doc, err, tc.refuses)
				}

				if len(script) != 0 {
					t.Errorf("ciRunScript(%q) refused the block and still returned %d script line(s), want none",
						tc.doc, len(script))
				}

				return
			}

			if err != nil {
				t.Fatalf("ciRunScript(%q) returned %v, want no error", tc.doc, err)
			}

			var got []string

			for _, l := range script {
				got = append(got, l.text)
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ciRunScript(%q) script lines (-want +got):\n%s", tc.doc, diff)
			}
		})
	}
}

// checkLintShellJob pins the lint-shell job the Lint check needs (issue #164):
// it runs dev/shellcheck.sh, dev/actionlint.sh and dev/gitleaks.sh, make
// lint-core's three steps (docs/adr/0057), and neither the job nor a step of it
// may be skipped or excused. dev/actionlint.sh hands actionlint the shellcheck on
// PATH and fails without one, so CI cannot pass with actionlint's shellcheck
// check switched off; TestMakeLintCoreRunsShellcheckActionlintAndGitleaks pins
// its arguments.
func checkLintShellJob(t *testing.T, jobs map[string][]ciLine) {
	t.Helper()

	job, ok := jobs["lint-shell"]
	if !ok {
		t.Fatalf(".github/workflows/ci.yml has no lint-shell job under jobs:, so CI runs neither shellcheck nor actionlint")
	}

	for _, key := range []string{"if", "continue-on-error"} {
		if num, _, ok := ciScalar(job, key); ok {
			t.Errorf("line %d: the lint-shell job holds %q, want it never skipped or excused: a finding must fail Lint", num, key)
		}
	}

	steps, ok := ciBlock(job, "steps")
	if !ok {
		t.Fatalf("the lint-shell job holds no steps: list, so it lints nothing")
	}

	items, err := ciItems(steps)
	if err != nil {
		t.Fatalf("the lint-shell job's steps: %v", err)
	}

	var shellcheck, actionlint, gitleaks bool

	for _, item := range items {
		keys, err := ciKeys(item.lines)
		if err != nil {
			t.Errorf("the lint-shell job's steps: %v", err)

			continue
		}

		for _, key := range keys {
			if key.name == "continue-on-error" || key.name == "if" {
				t.Errorf("line %d: a step of the lint-shell job holds %q, want no step skipped or excused", key.num, key.name)
			}
		}

		if _, run, ok := ciScalar(item.lines, "run"); ok && run == "dev/actionlint.sh" {
			actionlint = true
		}

		if _, run, ok := ciScalar(item.lines, "run"); ok && run == "dev/gitleaks.sh" {
			gitleaks = true
		}

		if block, ok := ciBlock(item.lines, "run"); ok {
			for _, l := range block {
				if l.text == "dev/shellcheck.sh" {
					shellcheck = true
				}
			}
		}
	}

	if !shellcheck {
		t.Errorf("no step of the lint-shell job runs dev/shellcheck.sh on a line of its own, so CI shellchecks no script")
	}

	if !actionlint {
		t.Errorf("no step of the lint-shell job runs dev/actionlint.sh, so CI checks no workflow, or checks it without shellcheck")
	}

	if !gitleaks {
		t.Errorf("no step of the lint-shell job runs dev/gitleaks.sh, so CI scans no history for secrets as make lint-core does (docs/adr/0057)")
	}

	// dev/gitleaks.sh scans the history reachable from HEAD, so the job's
	// checkout must hold the whole history: a shallow clone, actions/checkout's
	// default of one commit, would make the scan pass on nothing it should have
	// read.
	checkouts := 0

	for _, item := range items {
		num, uses, ok := ciScalar(item.lines, "uses")
		if !ok || !strings.HasPrefix(uses, "actions/checkout@") {
			continue
		}

		checkouts++

		with, ok := ciBlock(item.lines, "with")
		if !ok {
			t.Errorf("line %d: the lint-shell job's checkout step holds no with: block, want fetch-depth: 0: gitleaks reads the whole history, and one commit is no history", num)

			continue
		}

		depthLine, depth, ok := ciScalar(with, "fetch-depth")
		if !ok {
			t.Errorf("line %d: the lint-shell job's checkout step sets no fetch-depth, want fetch-depth: 0: gitleaks scans the history reachable from HEAD, and a shallow clone holds one commit", num)

			continue
		}

		if depth != "0" {
			t.Errorf("line %d: the lint-shell job's checkout step sets fetch-depth: %s, want fetch-depth: 0: gitleaks scans the history reachable from HEAD, and a shallow clone holds one commit", depthLine, depth)
		}
	}

	if checkouts == 0 {
		t.Errorf("the lint-shell job's steps hold no actions/checkout step, so the job checks out no history and gitleaks scans nothing")
	}
}

// lintStepSettings are the variables only the golangci-lint step's own env:
// may set: the platform of the matrix entry and the build settings make lint
// exports.
var lintStepSettings = []string{"GOOS", "GOARCH", "CGO_ENABLED", "GOFLAGS", "GOAMD64", "GOARM64", "GOWORK", "GOEXPERIMENT"}

// parseMatrixEntries reads the include: list of the lint-target matrix. Every
// line must be one flow entry; anything else is reported and skipped.
func parseMatrixEntries(t *testing.T, lines []ciLine) []matrixEntry {
	t.Helper()

	entries := make([]matrixEntry, 0, len(lines))

	for _, l := range lines {
		match := ciMatrixEntry.FindStringSubmatch(l.text)
		if match == nil {
			t.Errorf("line %d: %q is not a one-line entry of the form `- { goos: X, goarch: Y, cgo: \"Z\" }`",
				l.num, l.text)

			continue
		}

		entries = append(entries, matrixEntry{num: l.num, goos: match[1], goarch: match[2], cgo: match[3]})
	}

	return entries
}

// workflowJobs returns the jobs of a workflow document: each id under the
// top-level jobs: mapping, with the content lines of its block. A job is the
// line at two spaces whose text ends in a colon; its block is every line below
// it indented deeper, up to the next job or the next top-level key. It fails
// closed: a document with no jobs: mapping, a line under jobs: that is not a
// job id ending in a colon, an id (quoted ids unquoted) outside GitHub's
// job-id grammar, and a line between the two indents are errors.
func workflowJobs(doc string) (map[string][]ciLine, error) {
	lines, err := ciLines(doc)
	if err != nil {
		return nil, err
	}

	start := slices.IndexFunc(lines, func(l ciLine) bool { return l.indent == 0 && l.text == "jobs:" })
	if start < 0 {
		return nil, errors.New("no jobs: mapping at the top level")
	}

	jobs := make(map[string][]ciLine)

	const jobIndent = 2

	current := ""

	for _, l := range lines[start+1:] {
		switch {
		case l.indent < jobIndent:
			if l.indent != 0 {
				return nil, fmt.Errorf("line %d: indented %d spaces, want %d for a job or 0 for a top-level key",
					l.num, l.indent, jobIndent)
			}

			return jobs, nil
		case l.indent == jobIndent:
			id, ok := strings.CutSuffix(l.text, ":")
			if !ok || id == "" {
				return nil, fmt.Errorf("line %d: %q is not a job id ending in a colon", l.num, l.text)
			}

			// GitHub reads a quoted key as the id it holds: `"coauthor-trailers":`
			// is the job coauthor-trailers, so every caller compares that id
			// (issue #723).
			id = unquoteYAMLScalar(id)
			if !githubJobID.MatchString(id) {
				return nil, fmt.Errorf("line %d: %q is not a job id GitHub accepts, want letters, digits, _ and -",
					l.num, id)
			}

			current = id
			jobs[id] = nil
		default:
			if current == "" {
				return nil, fmt.Errorf("line %d: the lines under jobs: start inside no job", l.num)
			}

			jobs[current] = append(jobs[current], l)
		}
	}

	return jobs, nil
}

// ciBlock returns the lines below the first line of parent that is key: — the
// lines after it indented deeper, up to the next line at its indentation or
// less — and whether parent holds the key at all. A `key: value` line, a block
// scalar such as `run: |` included, holds the lines below it just the same.
func ciBlock(parent []ciLine, key string) ([]ciLine, bool) {
	for i, l := range parent {
		if l.text != key+":" && !strings.HasPrefix(l.text, key+": ") {
			continue
		}

		var block []ciLine

		for _, below := range parent[i+1:] {
			if below.indent <= l.indent {
				break
			}

			block = append(block, below)
		}

		return block, true
	}

	return nil, false
}

// ciLines returns the content lines of a workflow document: neither blank nor
// only a comment, with their indentation. A tab in the indentation is an error.
func ciLines(doc string) ([]ciLine, error) {
	var out []ciLine

	for i, raw := range strings.Split(doc, "\n") {
		num := i + 1
		raw = strings.TrimSuffix(raw, "\r")
		text := strings.TrimLeft(raw, " ")
		indent := len(raw) - len(text)

		if strings.HasPrefix(text, "\t") {
			return nil, fmt.Errorf("line %d: a tab in the indentation", num)
		}

		text = strings.TrimSpace(text)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}

		out = append(out, ciLine{num: num, indent: indent, text: text})
	}

	return out, nil
}

// jobIDs returns the ids of jobs, sorted, for an assertion message.
func jobIDs(jobs map[string][]ciLine) []string {
	ids := make([]string, 0, len(jobs))

	for id := range jobs {
		ids = append(ids, id)
	}

	slices.Sort(ids)

	return ids
}

// ciKeyIndent returns the indentation of the keys of a block: the shallowest
// indentation in it, since every line deeper belongs to a key's own value.
func ciKeyIndent(block []ciLine) int {
	indent := block[0].indent

	for _, l := range block {
		if l.indent < indent {
			indent = l.indent
		}
	}

	return indent
}

// ciKeys returns the keys of a block, in order, each with its line number. It
// fails closed: a line at the keys' indentation that carries no key is an error.
func ciKeys(block []ciLine) ([]ciKey, error) {
	if len(block) == 0 {
		return nil, nil
	}

	indent := ciKeyIndent(block)

	keys := make([]ciKey, 0, len(block))

	for _, l := range block {
		if l.indent != indent {
			continue
		}

		name, _, ok := strings.Cut(l.text, ":")
		if !ok || name == "" {
			return nil, fmt.Errorf("line %d: %q is not a key, want `name:` or `name: value`", l.num, l.text)
		}

		keys = append(keys, ciKey{num: l.num, name: name})
	}

	return keys, nil
}

// ciScalar returns the value of the first `name: value` line of block, and its
// line number, and whether block holds the key at all.
func ciScalar(block []ciLine, name string) (int, string, bool) {
	if len(block) == 0 {
		return 0, "", false
	}

	indent := ciKeyIndent(block)

	for _, l := range block {
		if l.indent != indent {
			continue
		}

		if value, ok := strings.CutPrefix(l.text, name+": "); ok {
			return l.num, value, true
		}
	}

	return 0, "", false
}

// wantKeys asserts that block holds exactly want as its keys, in any order,
// naming every key that is not wanted and every wanted key that is missing.
func wantKeys(t *testing.T, what string, block []ciLine, want ...string) {
	t.Helper()

	keys, err := ciKeys(block)
	if err != nil {
		t.Errorf("the %s: %v", what, err)

		return
	}

	have := make([]string, 0, len(keys))

	for _, key := range keys {
		if !slices.Contains(want, key.name) {
			t.Errorf("line %d: the %s holds the key %q, want only %s",
				key.num, what, key.name, strings.Join(want, ", "))
		}

		have = append(have, key.name)
	}

	for _, name := range want {
		if !slices.Contains(have, name) {
			t.Errorf("the %s holds no %q key, want exactly %s", what, name, strings.Join(want, ", "))
		}
	}
}

// wantExactLines asserts that block is exactly want, as many lines, in any
// order, and reports the lines that differ.
func wantExactLines(t *testing.T, what string, block []ciLine, want []string) {
	t.Helper()

	got := make([]string, 0, len(block))
	for _, l := range block {
		got = append(got, l.text)
	}

	sortedWant := slices.Clone(want)

	slices.Sort(sortedWant)
	slices.Sort(got)

	if diff := cmp.Diff(sortedWant, got); diff != "" {
		t.Errorf("the %s (-want +got):\n%s", what, diff)
	}
}

// ciItems returns the items of a block that is a YAML list, each with the lines
// that belong to it and its first line read as a key at the item's own
// indentation. It fails closed: a line at the list's indentation that is not an
// item is an error, as is content before the first item.
func ciItems(block []ciLine) ([]ciItem, error) {
	var items []ciItem

	indent := -1

	for _, l := range block {
		rest, ok := strings.CutPrefix(l.text, "- ")
		if !ok {
			if len(items) == 0 {
				return nil, fmt.Errorf("line %d: %q comes before the list's first item", l.num, l.text)
			}

			if l.indent <= indent {
				return nil, fmt.Errorf("line %d: %q sits at the list's own indentation but is not an item", l.num, l.text)
			}

			items[len(items)-1].lines = append(items[len(items)-1].lines, l)

			continue
		}

		if indent < 0 {
			indent = l.indent
		} else if l.indent != indent {
			return nil, fmt.Errorf("line %d: the item is indented %d spaces, want %d as the items above it",
				l.num, l.indent, indent)
		}

		items = append(items, ciItem{
			num:   l.num,
			lines: []ciLine{{num: l.num, indent: l.indent + 2, text: rest}},
		})
	}

	return items, nil
}

// TestCILintProbesRunOnce pins test/lint's move out of the lint-target matrix
// (issue #1009): no step of lint-target runs ./test/lint/, exactly one other
// job of ci.yml runs `go test -count=1 -timeout 20m ./test/lint/` with
// SHIFT2EU_LINT_PROBES: require, and before that go test it installs the same
// pinned golangci-lint action as lint-target (same uses: commit and comment,
// same version, with skip-cache: true and install-only: true), so the probes
// find the binary they run. The probe job is read as a closed schema: no job
// key beyond name, runs-on, timeout-minutes and steps, and no step skipped or
// excused, as no step of lint-target may.
func TestCILintProbesRunOnce(t *testing.T) {
	t.Parallel()

	ci := readRepositoryFile(t, ".github/workflows/ci.yml")

	jobs, err := workflowJobs(string(ci))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	lintTarget, ok := jobs["lint-target"]
	if !ok {
		t.Fatalf(".github/workflows/ci.yml has no lint-target job under jobs:")
	}

	lintItems := ciStepsOf(t, "the lint-target job of .github/workflows/ci.yml", lintTarget)

	for _, item := range lintItems {
		script, ok, err := ciRunScript(item.lines)
		if err != nil {
			t.Errorf("line %d: the lint-target job's run: step: %v", item.num, err)

			continue
		}

		if ok && ciScriptRunsTestLint(script) {
			t.Errorf("line %d: a step of lint-target runs ./test/lint/, want no step of the matrix to run it (issue #1009)", item.num)
		}
	}

	var probeIDs []string

	for _, id := range ciJobsRunningTestLint(t, jobs) {
		if id != "lint-target" {
			probeIDs = append(probeIDs, id)
		}
	}

	if len(probeIDs) != 1 {
		t.Fatalf("ci.yml runs go test ... ./test/lint/ in %d job(s) outside lint-target (%v), want exactly one (issue #1009)", len(probeIDs), probeIDs)
	}

	probeID := probeIDs[0]
	probeItems := ciStepsOf(t, probeID+" job of .github/workflows/ci.yml", jobs[probeID])

	// The probe job is read as a closed schema: a job-level condition,
	// environment, runner change or excuse for a failure could decide whether
	// the lint probes run or fail without this test seeing it.
	wantKeys(t, probeID+" job", jobs[probeID], "name", "runs-on", "timeout-minutes", "steps")

	// The same rule cilint_test.go holds lint-target to: no step skipped or
	// excused, so a probe job cannot pass without running the probes.
	for _, item := range probeItems {
		keys, err := ciKeys(item.lines)
		if err != nil {
			t.Errorf("the %s job's steps: %v", probeID, err)

			continue
		}

		for _, key := range keys {
			if key.name == "continue-on-error" || key.name == "if" {
				t.Errorf("line %d: a step of the %s job holds %q, want no step skipped or excused: the lint probes must fail Lint (issue #1009)",
					key.num, probeID, key.name)
			}
		}
	}

	testLintStep := -1

	var testLintScript []ciLine

	for i, item := range probeItems {
		script, ok, err := ciRunScript(item.lines)
		if err != nil {
			t.Errorf("line %d: the %s job's run: step: %v", item.num, probeID, err)

			continue
		}

		if !ok || !ciScriptRunsTestLint(script) {
			continue
		}

		if testLintStep >= 0 {
			t.Errorf("line %d: a second step of the %s job runs ./test/lint/, want exactly one", item.num, probeID)
		}

		testLintStep = i
		testLintScript = script
	}

	if testLintStep < 0 {
		t.Fatalf("no step of the %s job runs go test ... ./test/lint/, so CI never runs the lint probes", probeID)
	}

	// The probe step's command is pinned whole, line by line: the loose
	// matcher above finds it and forbids it elsewhere, so a command that runs
	// a narrower or a different test set fails here (issue #1009).
	wantExactScript(t, fmt.Sprintf("run: script of the %s job's test/lint step on line %d", probeID, probeItems[testLintStep].num), testLintScript, []string{
		"go test -count=1 -timeout 20m ./test/lint/",
	})

	probesEnv, ok := ciBlock(probeItems[testLintStep].lines, "env")
	if !ok {
		t.Errorf("line %d: the test/lint step holds no env: block, want SHIFT2EU_LINT_PROBES: require so the probes fail rather than skip",
			probeItems[testLintStep].num)
	} else if _, got, ok := ciScalar(probesEnv, "SHIFT2EU_LINT_PROBES"); !ok || got != "require" {
		t.Errorf("line %d: the test/lint step sets SHIFT2EU_LINT_PROBES to %q (set %t), want require so the probes fail rather than skip",
			probeItems[testLintStep].num, got, ok)
	}

	lintTargetUses := ""
	lintTargetVersion := ""

	for _, item := range lintItems {
		_, uses, ok := ciScalar(item.lines, "uses")
		if !ok || !strings.HasPrefix(uses, "golangci/golangci-lint-action@") {
			continue
		}

		uses = strings.TrimSpace(uses)
		if lintTargetUses != "" && uses != lintTargetUses {
			t.Errorf("line %d: lint-target holds two golangci-lint pins (%s and %s)", item.num, lintTargetUses, uses)
		}

		lintTargetUses = uses

		with, ok := ciBlock(item.lines, "with")
		if !ok {
			t.Fatalf("line %d: the lint-target job's golangci-lint step holds no with: block, so its version floats", item.num)
		}

		num, got, ok := ciScalar(with, "version")
		version := unquoteYAMLScalar(strings.TrimSpace(got))
		if !ok || version == "" {
			t.Errorf("line %d: the lint-target job's golangci-lint step sets no version, want a non-empty version the probes pin too", num)
		} else {
			lintTargetVersion = version
		}
	}

	if lintTargetUses == "" {
		t.Fatalf("lint-target holds no golangci/golangci-lint-action@ step to take the pin from")
	}

	if lintTargetVersion == "" {
		t.Fatalf("lint-target's golangci-lint step pins no version, so the probes have no version to match")
	}

	lintProbeStep := -1

	for i, item := range probeItems {
		_, uses, ok := ciScalar(item.lines, "uses")
		if !ok || !strings.HasPrefix(uses, "golangci/golangci-lint-action@") {
			continue
		}

		if lintProbeStep >= 0 {
			t.Errorf("line %d: a second step of the %s job uses golangci-lint, want one", item.num, probeID)
		}

		lintProbeStep = i

		uses = strings.TrimSpace(uses)
		if !golangciLintActionPin.MatchString(uses) {
			t.Errorf("line %d: the %s job's golangci-lint step uses %q, want golangci/golangci-lint-action@<40-hex commit> # vX.Y.Z", item.num, probeID, uses)
		}

		if uses != lintTargetUses {
			t.Errorf("line %d: the %s job's golangci-lint step uses %s, lint-target pins %s: the probes run the same pinned action as the matrix, comment included (issue #1009)",
				item.num, probeID, uses, lintTargetUses)
		}

		with, ok := ciBlock(item.lines, "with")
		if !ok {
			t.Errorf("line %d: the %s job's golangci-lint step holds no with: block, want version, skip-cache: true and install-only: true", item.num, probeID)

			continue
		}

		wantKeys(t, fmt.Sprintf("golangci-lint step's with: block of the %s job", probeID), with, "version", "skip-cache", "install-only")

		num, got, ok := ciScalar(with, "version")
		version := unquoteYAMLScalar(strings.TrimSpace(got))
		if !ok || version == "" {
			t.Errorf("line %d: the %s job's golangci-lint step sets no version, want lint-target's %s", num, probeID, lintTargetVersion)
		} else if version != lintTargetVersion {
			t.Errorf("line %d: the %s job's golangci-lint step sets version to %q, lint-target pins %q: the probes run the linter the matrix pins (issue #1009)", num, probeID, version, lintTargetVersion)
		}

		for _, want := range []struct{ key, value, why string }{
			{"skip-cache", "true", "the action's cache key names only the runner OS"},
			{"install-only", "true", "the probes find golangci-lint on the PATH, so the action must install it and run no lint itself"},
		} {
			if num, got, ok := ciScalar(with, want.key); !ok || unquoteYAMLScalar(strings.TrimSpace(got)) != want.value {
				t.Errorf("line %d: the %s job's golangci-lint step sets %s to %q (set %t), want %s: %s", num, probeID, want.key, got, ok, want.value, want.why)
			}
		}
	}

	if lintProbeStep < 0 {
		t.Fatalf("no step of the %s job uses golangci/golangci-lint-action@..., so the lint probes find no linter to run (issue #1009)", probeID)
	}

	if lintProbeStep > testLintStep {
		t.Errorf("line %d: the %s job runs golangci-lint after the go test on line %d, want the linter installed before the probes run (issue #1009)",
			probeItems[lintProbeStep].num, probeID, probeItems[testLintStep].num)
	}
}

// TestCIJobTimeouts pins issue #1009's timeouts on ci.yml's longest jobs: the
// four parallel jobs issues #1010 and #1030 split the Test job into each keep
// the Test job's 40 minutes, so a stuck step fails rather than waits out the
// runner's default, and lint-target keeps 20 minutes.
func TestCIJobTimeouts(t *testing.T) {
	t.Parallel()

	ci := readRepositoryFile(t, ".github/workflows/ci.yml")

	jobs, err := workflowJobs(string(ci))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	for _, tc := range []struct {
		name string
		job  string
		want string
	}{
		{name: "the test-arch job", job: ciTestArchJob, want: "40"},
		{name: "the test-race job", job: ciTestRaceJob, want: "40"},
		{name: "the test-cover job", job: ciTestCoverJob, want: "40"},
		{name: "the test-tools job", job: ciTestToolsJob, want: "40"},
		{name: "the lint-target job", job: "lint-target", want: "20"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			block, ok := jobs[tc.job]
			if !ok {
				t.Fatalf(".github/workflows/ci.yml has no %s job under jobs:", tc.job)
			}

			num, got, ok := ciScalar(block, "timeout-minutes")
			if !ok {
				t.Errorf("the %s job holds no timeout-minutes:, want timeout-minutes: %s (issue #1009)", tc.job, tc.want)

				return
			}

			if got != tc.want {
				t.Errorf("line %d: the %s job's timeout-minutes is %s, want %s (issue #1009)", num, tc.job, got, tc.want)
			}
		})
	}
}

// ciStepsOf returns the steps: list of a job's block, failing the test when the
// job has none or its list has a shape ciItems cannot read.
func ciStepsOf(t *testing.T, what string, job []ciLine) []ciItem {
	t.Helper()

	steps, ok := ciKeyBlock(job, "steps")
	if !ok {
		t.Fatalf("%s holds no steps: list", what)
	}

	items, err := ciItems(steps)
	if err != nil {
		t.Fatalf("the steps of %s: %v", what, err)
	}

	return items
}

// ciEnvMapping returns the NAME: value entries of an env: block, failing on a
// line that is no entry, an empty name or a name set twice.
func ciEnvMapping(block []ciLine) (map[string]string, error) {
	out := make(map[string]string)
	if len(block) == 0 {
		return out, nil
	}

	indent := ciKeyIndent(block)

	for _, l := range block {
		if l.indent != indent {
			continue
		}

		name, value, ok := strings.Cut(l.text, ": ")
		if !ok || name == "" {
			return nil, fmt.Errorf("line %d: %q is not a `NAME: value` entry", l.num, l.text)
		}

		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("line %d: %s is set twice", l.num, name)
		}

		out[name] = value
	}

	return out, nil
}

// jobNeeds returns the job ids a job's needs: key names, reading the scalar,
// flow-list and block-list forms, and whether the job holds needs: at all.
func jobNeeds(block []ciLine) ([]string, bool, error) {
	if len(block) == 0 {
		return nil, false, nil
	}

	indent := ciKeyIndent(block)

	for i, l := range block {
		if l.indent != indent {
			continue
		}

		if l.text != "needs:" && !strings.HasPrefix(l.text, "needs: ") {
			continue
		}

		value := strings.TrimSpace(strings.TrimPrefix(l.text, "needs:"))
		if value != "" {
			if strings.HasPrefix(value, "[") {
				if !strings.HasSuffix(value, "]") {
					return nil, true, fmt.Errorf("line %d: needs: %q is not a closed flow list", l.num, value)
				}

				inner := strings.TrimSpace(value[1 : len(value)-1])
				if inner == "" {
					return nil, true, nil
				}

				var out []string

				for _, part := range strings.Split(inner, ",") {
					item := unquoteYAMLScalar(strings.TrimSpace(part))
					if item == "" {
						return nil, true, fmt.Errorf("line %d: needs: %q holds an empty job id", l.num, value)
					}

					out = append(out, item)
				}

				return out, true, nil
			}

			return []string{unquoteYAMLScalar(value)}, true, nil
		}

		var list []ciLine

		for _, below := range block[i+1:] {
			if below.indent <= l.indent {
				break
			}

			list = append(list, below)
		}

		items, err := ciItems(list)
		if err != nil {
			return nil, true, fmt.Errorf("line %d: needs: %w", l.num, err)
		}

		var out []string

		for _, item := range items {
			if len(item.lines) == 0 {
				return nil, true, fmt.Errorf("line %d: empty needs: item", item.num)
			}

			out = append(out, unquoteYAMLScalar(strings.TrimSpace(item.lines[0].text)))
		}

		return out, true, nil
	}

	return nil, false, nil
}

// ciScriptRunsTestLint reports whether a run: script runs go test with
// ./test/lint/.
func ciScriptRunsTestLint(script []ciLine) bool {
	for _, l := range script {
		if strings.Contains(l.text, "go test") && strings.Contains(l.text, "./test/lint/") {
			return true
		}
	}

	return false
}

// ciJobsRunningTestLint returns the ids, sorted, of the jobs of a workflow
// whose steps run go test with ./test/lint/.
func ciJobsRunningTestLint(t *testing.T, jobs map[string][]ciLine) []string {
	t.Helper()

	var ids []string

	for _, id := range jobIDs(jobs) {
		steps, ok := ciKeyBlock(jobs[id], "steps")
		if !ok {
			continue
		}

		items, err := ciItems(steps)
		if err != nil {
			t.Errorf("the %s job's steps: %v", id, err)

			continue
		}

		for _, item := range items {
			script, ok, err := ciRunScript(item.lines)
			if err != nil {
				t.Errorf("line %d: the %s job's run: step: %v", item.num, id, err)

				continue
			}

			if ok && ciScriptRunsTestLint(script) {
				ids = append(ids, id)

				break
			}
		}
	}

	return ids
}

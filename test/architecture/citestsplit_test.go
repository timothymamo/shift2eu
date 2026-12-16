// Pins issue #1010's split of ci.yml's Test job into parallel jobs behind a
// summary job, and issue #1030's split of its race and coverage run into a
// race job without coverage and a coverage job without the race detector.
//
// The Test check stays the required status check by its exact name, Test, and
// is reported by a summary job of that id which runs no checkout and no Go and
// fails unless the four parallel jobs all succeeded, as the Lint summary job
// does. The four jobs carry the security shape the Test job had: pinned
// actions, a checkout keeping no credential, setup-go with the build cache off,
// a timeout, and no job or step skipped or excused.
package architecture_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// The four parallel jobs of issues #1010 and #1030 and their names: the ids
// the summary Test job needs and the clear names the checks on GitHub show.
const (
	ciTestArchJob  = "test-arch"
	ciTestCoverJob = "test-cover"
	ciTestRaceJob  = "test-race"
	ciTestToolsJob = "test-tools"

	ciTestArchJobName  = "Test architecture"
	ciTestCoverJobName = "Test coverage"
	ciTestRaceJobName  = "Test with the race detector"
	ciTestToolsJobName = "Test tools and builds"

	// The two packages test-arch runs, without the race detector and without
	// coverage, and that make test and make cover exclude so the two jobs cover
	// ./... with nothing run twice and nothing dropped.
	ciTestArchImportPath       = "github.com/timothymamo/shift2eu/test/architecture"
	ciTestArchCheckImportPath  = "github.com/timothymamo/shift2eu/test/architecture/internal/check"
	ciModuleImportPath         = "github.com/timothymamo/shift2eu"
	ciTestSummaryStepName      = "Every test job passed"
	ciTestSplitJobTimeout      = "40"
	ciTestSplitRunsOn          = "ubuntu-latest"
	ciTestSetupGoGoVersionFile = "go-version-file: go.mod"
	ciTestSetupGoCacheOff      = "cache: false"
)

// TestCITestSplitSummaryJob pins the summary job issue #1010 leaves under the
// required check's id: jobs: test keeps the exact name Test, needs exactly
// test-arch, test-race, test-cover and test-tools, runs after a failed, skipped or
// cancelled run (if: always()) so a cancelled run fails the required check
// rather than skipping it, checks each needed job's result in the same
// four-line shape as the Lint summary job, and has no checkout, no Go and no
// second step.
func TestCITestSplitSummaryJob(t *testing.T) {
	t.Parallel()

	ci := readRepositoryFile(t, ".github/workflows/ci.yml")

	jobs, err := workflowJobs(string(ci))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	summary, ok := jobs["test"]
	if !ok {
		t.Fatalf(".github/workflows/ci.yml has no test job under jobs:, so the Test status check main requires is never reported; jobs found: %s",
			strings.Join(jobIDs(jobs), ", "))
	}

	wantKeys(t, "test job", summary, "name", "needs", "if", "runs-on", "steps")

	for _, want := range []struct{ key, value string }{
		{"name", "Test"},
		// always(): a run cancelled by a newer push must fail the required
		// Test check, which GitHub counts as passing when it is skipped. A
		// failed or skipped job still runs this job too, which fails.
		{"if", "${{ always() }}"},
		{"runs-on", ciTestSplitRunsOn},
	} {
		if num, got, ok := ciScalar(summary, want.key); !ok {
			t.Errorf("the test job holds no %s: key, want %q", want.key, want.value)
		} else if got != want.value {
			t.Errorf("line %d: the test job's %s is %q, want %q", num, want.key, got, want.value)
		}
	}

	needs, hasNeeds, err := jobNeeds(summary)
	if err != nil {
		t.Errorf("the test job's needs: %v", err)
	}

	if !hasNeeds {
		t.Errorf("the test job holds no needs: key, want exactly %s, %s, %s and %s", ciTestArchJob, ciTestRaceJob, ciTestCoverJob, ciTestToolsJob)
	} else {
		wantNeeds := []string{ciTestArchJob, ciTestRaceJob, ciTestCoverJob, ciTestToolsJob}
		slices.Sort(wantNeeds)

		gotNeeds := slices.Clone(needs)
		slices.Sort(gotNeeds)

		if diff := cmp.Diff(wantNeeds, gotNeeds); diff != "" {
			t.Errorf("the test job's needs (-want +got):\n%s\nWant exactly %s, %s, %s and %s, the four parallel jobs the summary report", diff, ciTestArchJob, ciTestRaceJob, ciTestCoverJob, ciTestToolsJob)
		}
	}

	items := ciStepsOf(t, "the test job of .github/workflows/ci.yml", summary)
	if len(items) != 1 {
		t.Fatalf("the test job holds %d steps, want exactly one step reading the four jobs' results", len(items))
	}

	step := items[0]

	wantKeys(t, "test summary step", step.lines, "name", "env", "run")

	if num, got, ok := ciScalar(step.lines, "name"); !ok {
		t.Errorf("the test job's step holds no name:, want %q", ciTestSummaryStepName)
	} else if got != ciTestSummaryStepName {
		t.Errorf("line %d: the test job's step is named %q, want %q", num, got, ciTestSummaryStepName)
	}

	for _, key := range []string{"continue-on-error", "if", "uses"} {
		if _, _, ok := ciScalar(step.lines, key); ok {
			t.Errorf("line %d: the test job's step holds %q, want no step skipped, excused or running an action: the summary only reads the four results",
				step.num, key)
		}
	}

	stepEnv, ok := ciBlock(step.lines, "env")
	if !ok {
		t.Fatalf("line %d: the test job's step holds no env: block, so it reads no job result", step.num)
	}

	gotEnv, err := ciEnvMapping(stepEnv)
	if err != nil {
		t.Fatalf("line %d: env: block of the test job's step: %v", step.num, err)
	}

	wantEnv := map[string]string{
		"ARCH_RESULT":  "${{ needs." + ciTestArchJob + ".result }}",
		"RACE_RESULT":  "${{ needs." + ciTestRaceJob + ".result }}",
		"COVER_RESULT": "${{ needs." + ciTestCoverJob + ".result }}",
		"TOOLS_RESULT": "${{ needs." + ciTestToolsJob + ".result }}",
	}

	if diff := cmp.Diff(wantEnv, gotEnv); diff != "" {
		t.Errorf("line %d: the test job's step env: block (-want +got):\n%s\nWant one variable reading each needed job's result and nothing else", step.num, diff)
	}

	run, ok := ciBlock(step.lines, "run")
	if !ok {
		t.Fatalf("line %d: the test job's step holds no run: script, so it fails on nothing", step.num)
	}

	if num, got, _ := ciScalar(step.lines, "run"); got != "|" {
		t.Errorf("line %d: the test job's step opens its run: with %q, want a plain block scalar %q", num, got, "|")
	}

	checks := []struct{ job, variable string }{
		{job: ciTestArchJob, variable: "ARCH_RESULT"},
		{job: ciTestRaceJob, variable: "RACE_RESULT"},
		{job: ciTestCoverJob, variable: "COVER_RESULT"},
		{job: ciTestToolsJob, variable: "TOOLS_RESULT"},
	}

	var wantScript []string

	for _, check := range checks {
		wantScript = append(wantScript,
			`if [ "$`+check.variable+`" != "success" ]; then`,
			`echo "`+check.job+` finished with result '$`+check.variable+`', want 'success'" >&2`,
			`exit 1`,
			`fi`,
		)
	}

	wantExactScript(t, fmt.Sprintf("run: script of the test job's summary step on line %d", step.num), run, wantScript)
}

// TestCITestSplitParallelJobs pins the four jobs issues #1010 and #1030 split
// the go tests into: test-arch runs the two architecture packages without the
// race detector and without coverage, test-race runs every other package with
// -race and no coverage, test-cover runs every other package with coverage and
// without the race detector, and test-tools runs every build, tool and release
// check the Test job ran before. Every one keeps the security shape the Test
// job had, and each of the Test job's steps is in exactly one of them.
func TestCITestSplitParallelJobs(t *testing.T) {
	t.Parallel()

	ci := readRepositoryFile(t, ".github/workflows/ci.yml")

	jobs, err := workflowJobs(string(ci))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	// The top-level permissions stay contents: read; the four jobs inherit
	// them and declare no permissions block of their own (check.CITestJobNode
	// refuses permissions on test-arch).
	topLines, err := ciLines(string(ci))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	permissions, ok := ciKeyBlock(topLines, "permissions")
	if !ok {
		t.Fatalf(".github/workflows/ci.yml holds no top-level permissions:, want contents: read")
	}

	wantExactLines(t, "permissions: block of .github/workflows/ci.yml", permissions, []string{"contents: read"})

	wantJobs := []struct{ id, name string }{
		{id: ciTestArchJob, name: ciTestArchJobName},
		{id: ciTestRaceJob, name: ciTestRaceJobName},
		{id: ciTestCoverJob, name: ciTestCoverJobName},
		{id: ciTestToolsJob, name: ciTestToolsJobName},
	}

	jobSteps := map[string][]ciItem{}

	for _, tc := range wantJobs {
		job, ok := jobs[tc.id]
		if !ok {
			t.Fatalf(".github/workflows/ci.yml has no %s job under jobs:, so the Test summary reports nothing for %s", tc.id, tc.name)
		}

		keys, err := ciKeys(job)
		if err != nil {
			t.Errorf("the %s job's keys: %v", tc.id, err)
		}

		allowed := []string{"name", "runs-on", "timeout-minutes", "steps"}

		have := map[string]bool{}

		for _, key := range keys {
			if !slices.Contains(allowed, key.name) {
				t.Errorf("line %d: the %s job holds %q, want only %s", key.num, tc.id, key.name, strings.Join(allowed, ", "))
			}

			have[key.name] = true
		}

		for _, required := range []string{"name", "runs-on", "timeout-minutes", "steps"} {
			if !have[required] {
				t.Errorf("the %s job holds no %s: key, want it: every parallel job of the Test split keeps the Test job's security shape",
					tc.id, required)
			}
		}

		if num, got, ok := ciScalar(job, "name"); !ok {
			t.Errorf("the %s job holds no name:, want %q", tc.id, tc.name)
		} else if got != tc.name {
			t.Errorf("line %d: the %s job's name is %q, want %q", num, tc.id, got, tc.name)
		}

		if num, got, ok := ciScalar(job, "runs-on"); !ok {
			t.Errorf("the %s job holds no runs-on:, want %q", tc.id, ciTestSplitRunsOn)
		} else if got != ciTestSplitRunsOn {
			t.Errorf("line %d: the %s job runs on %q, want %q", num, tc.id, got, ciTestSplitRunsOn)
		}

		if num, got, ok := ciScalar(job, "timeout-minutes"); !ok {
			t.Errorf("the %s job holds no timeout-minutes:, want timeout-minutes: %s (issue #1009)", tc.id, ciTestSplitJobTimeout)
		} else if got != ciTestSplitJobTimeout {
			t.Errorf("line %d: the %s job's timeout-minutes is %q, want %q (issue #1009)", num, tc.id, got, ciTestSplitJobTimeout)
		}

		items := ciStepsOf(t, "the "+tc.id+" job of .github/workflows/ci.yml", job)
		jobSteps[tc.id] = items

		checkouts, setupGos, setupNodes := 0, 0, 0

		for _, item := range items {
			stepKeys, err := ciKeys(item.lines)
			if err != nil {
				t.Errorf("the %s job's step at line %d: %v", tc.id, item.num, err)

				continue
			}

			for _, key := range stepKeys {
				if key.name == "continue-on-error" || key.name == "if" {
					t.Errorf("line %d: a step of the %s job holds %q, want no step skipped or excused: a failing check must fail Test", key.num, tc.id, key.name)
				}

				// Every step of the race and coverage jobs, not only the run
				// steps that call make test and make cover, refuses env:: an
				// env: on any of them (checkout and setup-go included) such as
				// GOFLAGS: -race or GOFLAGS: -covermode=atomic could silently
				// change the go test flags those jobs run. Job-level env: is
				// already refused by the allowed-keys check above.
				if (tc.id == ciTestRaceJob || tc.id == ciTestCoverJob) && key.name == "env" {
					t.Errorf("line %d: a step of the %s job holds %q, want no step env: an env such as GOFLAGS would change the go test flags the Makefile test pins",
						key.num, tc.id, key.name)
				}
			}

			_, uses, isUses := ciScalar(item.lines, "uses")
			if !isUses {
				continue
			}

			uses = strings.TrimSpace(uses)
			if !actionPinWithVersion.MatchString(uses) {
				t.Errorf("line %d: a step of the %s job uses %q, want <owner>/<action>@<40-hex commit> # vX.Y.Z", item.num, tc.id, uses)
			}

			action, _, _ := strings.Cut(uses, "@")

			switch action {
			case "actions/checkout":
				checkouts++
				with, ok := ciBlock(item.lines, "with")
				if !ok {
					t.Errorf("line %d: the %s job's checkout holds no with: block, want persist-credentials: false", item.num, tc.id)

					continue
				}

				if num, got, ok := ciScalar(with, "persist-credentials"); !ok || got != "false" {
					t.Errorf("line %d: the %s job's checkout sets persist-credentials to %q (set %t), want false (issue #1009)", num, tc.id, got, ok)
				}
			case "actions/setup-go":
				setupGos++
				with, ok := ciBlock(item.lines, "with")
				if !ok {
					t.Fatalf("line %d: the %s job's setup-go step holds no with: block, want go-version-file: go.mod and cache: false", item.num, tc.id)
				}

				wantExactLines(t, fmt.Sprintf("with: block of the %s job's setup-go step on line %d", tc.id, item.num), with, []string{
					ciTestSetupGoGoVersionFile,
					ciTestSetupGoCacheOff,
				})
			case "actions/setup-node":
				setupNodes++
			}
		}

		if checkouts != 1 {
			t.Errorf("the %s job runs %d actions/checkout step(s), want exactly one", tc.id, checkouts)
		}

		if setupGos != 1 {
			t.Errorf("the %s job runs %d actions/setup-go step(s), want exactly one, with cache: false (issue #627)", tc.id, setupGos)
		}

		if tc.id == ciTestArchJob {
			if setupNodes != 1 {
				t.Errorf("the %s job runs %d actions/setup-node step(s), want exactly one: TestPiEnvDenyExtensionLoads runs in test/architecture and needs the pinned Node (issue #548)", tc.id, setupNodes)
			}
		} else if setupNodes != 0 {
			t.Errorf("the %s job runs %d actions/setup-node step(s), want none: only the architecture run runs TestPiEnvDenyExtensionLoads (issue #548)", tc.id, setupNodes)
		}
	}

	runLines := map[string][]string{}
	runLineCounts := map[string]int{}

	for _, tc := range wantJobs {
		for _, item := range jobSteps[tc.id] {
			script, ok, err := ciRunScript(item.lines)
			if err != nil {
				t.Errorf("line %d: the %s job's run: step: %v", item.num, tc.id, err)

				continue
			}

			if !ok {
				continue
			}

			for _, l := range script {
				runLines[tc.id] = append(runLines[tc.id], l.text)
				runLineCounts[l.text]++
			}
		}
	}

	// The steps the old Test job ran, each in exactly one of the four jobs:
	// nothing it ran is dropped and nothing runs twice. The Node steps and the
	// GoReleaser install are pinned separately below.
	stepsByJob := []struct {
		id       string
		commands []string
	}{
		{id: ciTestArchJob, commands: []string{"make test-arch"}},
		{id: ciTestRaceJob, commands: []string{"go mod tidy -diff", "make test"}},
		{id: ciTestCoverJob, commands: []string{"make cover"}},
		{id: ciTestToolsJob, commands: []string{
			"make build",
			"make test-e2e",
			"make test-bash32",
			"make test-pdfua",
			"make infra-check",
			"make site",
			"make site-programs",
			".github/scripts/verify-archives.sh",
		}},
	}

	for _, tc := range stepsByJob {
		for _, command := range tc.commands {
			if !slices.Contains(runLines[tc.id], command) {
				t.Errorf("the %s job runs no step %q, want it there: issues #1010 and #1030 split the Test job's steps across %s, %s, %s and %s",
					tc.id, command, ciTestArchJob, ciTestRaceJob, ciTestCoverJob, ciTestToolsJob)
			}

			if got := runLineCounts[command]; got != 1 {
				t.Errorf("the four parallel test jobs run %q %d time(s) among them, want exactly once", command, got)
			}
		}
	}

	// test-race and test-cover run exactly the commands of their split, in
	// order: the tidy check then the race run, and the coverage run alone.
	for _, tc := range []struct {
		id   string
		want []string
	}{
		{id: ciTestRaceJob, want: []string{"go mod tidy -diff", "make test"}},
		{id: ciTestCoverJob, want: []string{"make cover"}},
	} {
		if diff := cmp.Diff(tc.want, runLines[tc.id]); diff != "" {
			t.Errorf("the %s job's run: scripts (-want +got):\n%s\nWant exactly %s, in this order", tc.id, diff, strings.Join(tc.want, ", "))
		}
	}

	// The architecture job's test step is the one TestPiEnvDenyExtensionLoads
	// runs in, so it carries SHIFT2EU_REQUIRE_NODE: "1".
	archTestStep := -1

	for i, item := range jobSteps[ciTestArchJob] {
		script, ok, err := ciRunScript(item.lines)
		if err != nil {
			t.Errorf("line %d: the %s job's run: step: %v", item.num, ciTestArchJob, err)

			continue
		}

		if !ok || !slices.ContainsFunc(script, func(l ciLine) bool { return l.text == "make test-arch" }) {
			continue
		}

		if archTestStep >= 0 {
			t.Errorf("line %d: a second step of the %s job runs make test-arch, want exactly one", item.num, ciTestArchJob)
		}

		archTestStep = i
	}

	if archTestStep < 0 {
		t.Fatalf("no step of the %s job runs make test-arch, so the architecture packages never run", ciTestArchJob)
	}

	archStep := jobSteps[ciTestArchJob][archTestStep]

	env, ok := ciBlock(archStep.lines, "env")
	if !ok {
		t.Errorf("line %d: the %s job's make test-arch step holds no env: block, want SHIFT2EU_REQUIRE_NODE: \"1\" so TestPiEnvDenyExtensionLoads fails rather than skips (issue #548)",
			archStep.num, ciTestArchJob)
	} else if _, got, ok := ciScalar(env, "SHIFT2EU_REQUIRE_NODE"); !ok || got != `"1"` {
		t.Errorf("line %d: the %s job's make test-arch step sets SHIFT2EU_REQUIRE_NODE to %q (set %t), want \"1\" (issue #548)",
			archStep.num, ciTestArchJob, got, ok)
	}

	// The GoReleaser install and the archive check sit in test-tools, the
	// install before the check, as they sat in the Test job before.
	toolsGoreleaser, toolsArchive := -1, -1

	for i, item := range jobSteps[ciTestToolsJob] {
		if _, uses, ok := ciScalar(item.lines, "uses"); ok && strings.HasPrefix(strings.TrimSpace(uses), "goreleaser/goreleaser-action@") {
			if toolsGoreleaser >= 0 {
				t.Errorf("line %d: a second step of the %s job uses goreleaser/goreleaser-action, want exactly one", item.num, ciTestToolsJob)
			}

			toolsGoreleaser = i
		}

		script, ok, err := ciRunScript(item.lines)
		if err != nil {
			t.Errorf("line %d: the %s job's run: step: %v", item.num, ciTestToolsJob, err)

			continue
		}

		if !ok || !slices.ContainsFunc(script, func(l ciLine) bool { return l.text == ".github/scripts/verify-archives.sh" }) {
			continue
		}

		if toolsArchive >= 0 {
			t.Errorf("line %d: a second step of the %s job runs the archive check, want exactly one", item.num, ciTestToolsJob)
		}

		toolsArchive = i
	}

	if toolsGoreleaser < 0 {
		t.Errorf("the %s job holds no goreleaser/goreleaser-action step, want the release's GoReleaser installed there for the archive snapshot", ciTestToolsJob)
	}

	if toolsArchive < 0 {
		t.Errorf("the %s job runs no archive check, want .github/scripts/verify-archives.sh there", ciTestToolsJob)
	}

	if toolsGoreleaser >= 0 && toolsArchive >= 0 && toolsGoreleaser > toolsArchive {
		t.Errorf("the %s job installs GoReleaser on line %d after the archive check on line %d, want it before: the archive check runs the GoReleaser it installs",
			ciTestToolsJob, jobSteps[ciTestToolsJob][toolsGoreleaser].num, jobSteps[ciTestToolsJob][toolsArchive].num)
	}

	// The Node pin stays in test-arch alone: no other parallel job installs it.
	for _, id := range []string{ciTestCoverJob, ciTestRaceJob, ciTestToolsJob} {
		for _, item := range jobSteps[id] {
			if _, uses, ok := ciScalar(item.lines, "uses"); ok && strings.HasPrefix(strings.TrimSpace(uses), "actions/setup-node@") {
				t.Errorf("line %d: the %s job uses actions/setup-node@..., want the Node pin only in %s, where TestPiEnvDenyExtensionLoads runs",
					item.num, id, ciTestArchJob)
			}
		}
	}
}

// TestMakeTestTargetsSplitTheArchitecturePackages pins issues #1010 and #1030's
// Makefile half by running make with a fake go that records each go test call:
// make test-arch runs exactly the two architecture packages with neither -race
// nor coverage, make test runs every other package with -race and no coverage,
// and make cover runs those same packages with -covermode=set and a coverage
// profile and without -race.
func TestMakeTestTargetsSplitTheArchitecturePackages(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("find go on PATH: %v", err)
	}

	realGo, err = filepath.Abs(realGo)
	if err != nil {
		t.Fatalf("resolve the go command: %v", err)
	}

	if strings.Contains(realGo, "'") {
		t.Fatalf("the go command's path %q holds a single quote, which the fake go cannot quote", realGo)
	}

	// The packages go list sees, the one source of the expected split: every
	// package except the two architecture packages runs under make test and
	// make cover, and those two alone run under make test-arch.
	listCmd := exec.CommandContext(t.Context(), realGo, "list", "./...")
	listCmd.Dir = root
	listCmd.Env = makeEnv(nil)

	listOut, err := listCmd.Output()
	if err != nil {
		t.Fatalf("go list ./... in %s: %v", root, err)
	}

	allPackages := strings.Fields(string(listOut))
	if len(allPackages) == 0 {
		t.Fatal("go list ./... listed no package, so this test would pin nothing")
	}

	archPackages := []string{ciTestArchImportPath, ciTestArchCheckImportPath}

	var wantOther []string

	for _, pkg := range allPackages {
		if !slices.Contains(archPackages, pkg) {
			wantOther = append(wantOther, pkg)
		}
	}

	slices.Sort(archPackages)
	slices.Sort(wantOther)

	if len(wantOther) == 0 {
		t.Fatalf("go list ./... listed no package outside %v, so the race run would have nothing to test", archPackages)
	}

	makePath, err := exec.LookPath("make")
	if err != nil {
		t.Fatalf("find make on PATH: %v; CI runs this test through make test-arch, so make is installed there", err)
	}

	fakeDir := t.TempDir()
	fakeGo := strings.ReplaceAll(fakeTestSplitGo, "__REAL_GO__", "'"+realGo+"'")
	writeExecutable(t, filepath.Join(fakeDir, "go"), []byte(fakeGo))

	tests := []struct {
		name string
		// target is the make target to run.
		target string
		// wantPackages is the exact set of packages the go test call must
		// name, sorted, as canonical import paths.
		wantPackages []string
		// wantRace is whether the go test call must pass -race.
		wantRace bool
		// wantCoverage is whether the go test call must pass
		// -covermode=set and -coverprofile=coverage.out.
		wantCoverage bool
	}{
		{
			name:         "make test-arch",
			target:       "test-arch",
			wantPackages: archPackages,
			wantRace:     false,
			wantCoverage: false,
		},
		{
			name:         "make test",
			target:       "test",
			wantPackages: wantOther,
			wantRace:     true,
			wantCoverage: false,
		},
		{
			name:         "make cover",
			target:       "cover",
			wantPackages: wantOther,
			wantRace:     false,
			wantCoverage: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			record := filepath.Join(t.TempDir(), "go-calls")

			cmd := exec.CommandContext(t.Context(), makePath, "-s", "-C", root, tc.target)
			cmd.Env = makeEnv(map[string]string{
				"PATH":                    fakeDir + string(os.PathListSeparator) + os.Getenv("PATH"),
				"SHIFT2EU_FAKE_GO_RECORD": record,
			})

			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("make -s -C %s %s failed: %v\n%s", root, tc.target, err, out)
			}

			calls := readFakeGoTestCalls(t, record)
			if len(calls) != 1 {
				t.Fatalf("make %s made %d go test call(s), want exactly 1: %v\n%s", tc.target, len(calls), calls, out)
			}

			args := calls[0]
			flags, given, packages := parseGoTestArgs(t, args)

			if race := given["-race"]; race != tc.wantRace {
				t.Errorf("make %s runs go test %q: -race is %t, want %t", tc.target, strings.Join(args, " "), race, tc.wantRace)
			}

			if got := flags["-count"]; got != "1" {
				t.Errorf("make %s runs go test %q: -count is %q, want %q", tc.target, strings.Join(args, " "), got, "1")
			}

			if got := flags["-timeout"]; got != "20m" {
				t.Errorf("make %s runs go test %q: -timeout is %q, want %q", tc.target, strings.Join(args, " "), got, "20m")
			}

			for name := range given {
				if strings.HasPrefix(name, "-cover") && tc.wantCoverage && name != "-covermode" && name != "-coverprofile" {
					t.Errorf("make %s passes %s, want only -covermode=set and -coverprofile=coverage.out", tc.target, name)
				}
			}

			if tc.wantCoverage {
				if got := flags["-covermode"]; got != "set" {
					t.Errorf("make %s sets -covermode to %q, want %q", tc.target, got, "set")
				}

				if got := flags["-coverprofile"]; got != "coverage.out" {
					t.Errorf("make %s sets -coverprofile to %q, want %q", tc.target, got, "coverage.out")
				}
			} else {
				for name := range given {
					if strings.HasPrefix(name, "-cover") {
						t.Errorf("make %s runs go test %q: it passes %s, want no coverage in this run (issue #1010)", tc.target, strings.Join(args, " "), name)
					}
				}
			}

			gotPackages := make([]string, 0, len(packages))

			for _, pkg := range packages {
				gotPackages = append(gotPackages, canonicalGoPackage(t, pkg))
			}

			slices.Sort(gotPackages)

			if diff := cmp.Diff(tc.wantPackages, gotPackages); diff != "" {
				t.Errorf("make %s's go test packages (-want +got):\n%s\nWant %s to run exactly %s and make test/make cover exactly every other package, so the two jobs together cover ./... with nothing dropped and nothing run twice",
					tc.target, diff, tc.target, strings.Join(tc.wantPackages, ", "))
			}
		})
	}
}

// fakeTestSplitGo is go as the Makefile split test finds it on PATH: a go test
// or go tool call is recorded with its arguments, one tab-separated line per
// call, and succeeds; go list and every other call go to the real go command,
// whose path replaces __REAL_GO__ single-quoted, so a target computing its
// package list with go list sees the same packages the test expects.
const fakeTestSplitGo = `#!/bin/sh
case "$1" in
test|tool)
	{
		printf '%s' "$1"
		shift
		for arg in "$@"; do
			printf '\t%s' "$arg"
		done
		printf '\n'
	} >> "${SHIFT2EU_FAKE_GO_RECORD}"
	exit 0
	;;
list|*)
	exec __REAL_GO__ "$@"
	;;
esac
`

// readFakeGoTestCalls returns the argument lists of every go test call the fake
// go recorded in path.
func readFakeGoTestCalls(t *testing.T, path string) [][]string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the fake go's record %s: %v", path, err)
	}

	var calls [][]string

	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}

		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			t.Fatalf("the fake go's record line %q holds no arguments", line)
		}

		if fields[0] != "test" {
			continue
		}

		calls = append(calls, fields[1:])
	}

	return calls
}

// parseGoTestArgs splits a go test argument list into the flags that take a
// value, the flags that are present (with or without a value) and the package
// patterns. A flag written as -name=value is one argument; the bool flags go
// test accepts without a value do not swallow the package after them.
func parseGoTestArgs(t *testing.T, args []string) (map[string]string, map[string]bool, []string) {
	t.Helper()

	boolFlags := map[string]bool{
		"-race": true, "-v": true, "-short": true, "-failfast": true,
		"-a": true, "-x": true, "-n": true, "-c": true, "-json": true,
		"-cover": true, "-work": true, "-msan": true, "-asan": true,
		"-i": true,
	}

	values := map[string]string{}
	given := map[string]bool{}

	var packages []string

	for i := 0; i < len(args); i++ {
		arg := args[i]

		if arg == "--" {
			packages = append(packages, args[i+1:]...)

			break
		}

		if !strings.HasPrefix(arg, "-") {
			packages = append(packages, arg)

			continue
		}

		if name, value, ok := strings.Cut(arg, "="); ok {
			values[name] = value
			given[name] = true

			continue
		}

		if boolFlags[arg] {
			given[arg] = true

			continue
		}

		if i+1 >= len(args) {
			t.Fatalf("go test argument %q has no value", arg)
		}

		values[arg] = args[i+1]
		given[arg] = true
		i++
	}

	return values, given, packages
}

// canonicalGoPackage maps a go test package argument, whether a relative
// pattern or an import path, to its import path. A pattern that is no package
// of the module (./... or another module's package) is a failure: the split
// must name the two architecture packages and every other package exactly.
func canonicalGoPackage(t *testing.T, pkg string) string {
	t.Helper()

	pkg = strings.TrimSpace(pkg)

	switch {
	case pkg == ".":
		return ciModuleImportPath
	case pkg == "./..." || strings.HasSuffix(pkg, "/..."):
		t.Fatalf("go test names the package pattern %q, want the package list split from ./... so the two architecture packages are excluded exactly", pkg)
	case strings.HasPrefix(pkg, "./"):
		rel := strings.TrimPrefix(pkg, "./")
		rel = strings.TrimSuffix(rel, "/")
		if rel == "" || rel == "." {
			return ciModuleImportPath
		}

		return ciModuleImportPath + "/" + rel
	}

	pkg = strings.TrimSuffix(pkg, "/")
	if pkg != ciModuleImportPath && !strings.HasPrefix(pkg, ciModuleImportPath+"/") {
		t.Fatalf("go test names %q, which is no package of %s", pkg, ciModuleImportPath)
	}

	return pkg
}

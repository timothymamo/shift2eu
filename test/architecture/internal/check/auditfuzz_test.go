package check_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// auditFuzzWorkflow is the shipped scheduled security audit workflow: row 14's
// fuzz step changes to issue #1016's shared budget.
const auditFuzzWorkflow = "../../../../.github/workflows/scheduled-security-audit.yml"

// auditFuzzStepName is row 14's step, the one whose fuzz_plan function and
// limits lines issue #1016 pins.
const auditFuzzStepName = "Fuzz the committed Fuzz targets"

// Issue #1028: the fuzz step's id, the cancelled guard every later step of the
// checks job carries, and the step that records fuzzing as not run when the
// fuzz step itself did not finish.
const (
	auditFuzzStepID          = "fuzz"
	auditCancelledGuard      = "${{ !cancelled() && (success() || steps.fuzz.outcome == 'failure') }}"
	auditRecordFuzzStepName  = "Record fuzzing not run"
	auditRecordFuzzCondition = "${{ !cancelled() && steps.fuzz.outcome != 'success' }}"
	auditRecordFuzzLimits    = "fuzzing: the fuzz step did not finish (it failed, ran past its 45 minutes or was skipped after an earlier step failed); a target with an .exit file under fuzzing/targets ran, and its crash inputs count"
	auditRecordFuzzScript    = `set -euo pipefail
results="${RUNNER_TEMP}/results"
/usr/bin/gnumkdir -p "${results}"
if grep -q '^fuzzing ' "${results}/not-run.txt" 2> /dev/null; then
  echo "finished"
  exit 0
fi
echo "fuzzing tool-failed" >> "${results}/not-run.txt"
echo "fuzzing: the fuzz step did not finish (it failed, ran past its 45 minutes or was skipped after an earlier step failed); a target with an .exit file under fuzzing/targets ran, and its crash inputs count" >> "${results}/limits.txt"
echo "finished"
`
	auditRecordFuzzStep = "      - name: Record fuzzing not run\n" +
		"        timeout-minutes: 1\n" +
		"        if: ${{ !cancelled() && steps.fuzz.outcome != 'success' }}\n" +
		"        run: |\n" +
		"          set -euo pipefail\n" +
		"          results=\"${RUNNER_TEMP}/results\"\n" +
		"          /usr/bin/gnumkdir -p \"${results}\"\n" +
		"          if grep -q '^fuzzing ' \"${results}/not-run.txt\" 2> /dev/null; then\n" +
		"            echo \"finished\"\n" +
		"            exit 0\n" +
		"          fi\n" +
		"          echo \"fuzzing tool-failed\" >> \"${results}/not-run.txt\"\n" +
		"          echo \"fuzzing: the fuzz step did not finish (it failed, ran past its 45 minutes or was skipped after an earlier step failed); a target with an .exit file under fuzzing/targets ran, and its crash inputs count\" >> \"${results}/limits.txt\"\n" +
		"          echo \"finished\"\n"
)

// auditFuzzWorkflowBytes reads the shipped workflow.
func auditFuzzWorkflowBytes(t *testing.T) []byte {
	t.Helper()

	src, err := os.ReadFile(filepath.FromSlash(auditFuzzWorkflow))
	if err != nil {
		t.Fatalf("read the shipped workflow: %v, want the document issue #1016 changes", err)
	}

	return src
}

// auditFuzzPlan extracts the inline fuzz_plan shell function from row 14's run
// script, from its opening line through its closing }: the function must stay
// inline, since ADR 0040 runs no code from the audited tree on the runner.
func auditFuzzPlan(t *testing.T) string {
	t.Helper()

	code := auditWorkflowStepCode(t, string(auditFuzzWorkflowBytes(t)), auditFuzzStepName)

	opening := regexp.MustCompile(`^\s*fuzz_plan\(\)\s*\{\s*$`)
	start := -1

	for i, line := range code {
		if opening.MatchString(line) {
			start = i

			break
		}
	}

	if start < 0 {
		t.Fatalf("the shipped workflow's %q step holds no inline fuzz_plan() { ... } function, want the planner of issue #1016: row 14's script must define it inline (ADR 0040 runs no code from the audited tree on the runner)", auditFuzzStepName)
	}

	indent := code[start][:len(code[start])-len(strings.TrimLeft(code[start], " \t"))]

	for i := start + 1; i < len(code); i++ {
		if strings.TrimSpace(code[i]) != "}" {
			continue
		}

		lineIndent := code[i][:len(code[i])-len(strings.TrimLeft(code[i], " \t"))]
		if lineIndent == indent {
			return strings.Join(code[start:i+1], "\n")
		}
	}

	t.Fatalf("the shipped workflow's %q step opens fuzz_plan() { at line %d of its script and closes it with no } at the same indentation, want the whole inline function of issue #1016", auditFuzzStepName, start+1)

	return ""
}

// auditFuzzTargets returns n sorted shape-valid targets, one "<pkg> <name>" per
// element.
func auditFuzzTargets(n int) []string {
	targets := make([]string, n)
	for i := range targets {
		targets[i] = fmt.Sprintf("internal/fuzz/pkg%02d FuzzTarget%02d", i, i)
	}

	return targets
}

// auditWantFuzzPlan returns the plan issue #1016 specifies for targets and run
// number: a shared budget of 1500 seconds across min(N, 5) targets, and a
// rotation of five consecutive targets offset by (run * 5) mod N when N > 5.
func auditWantFuzzPlan(targets []string, run int) []string {
	n := len(targets)
	if n == 0 {
		return nil
	}

	m := n
	if m > 5 {
		m = 5
	}

	secs := 1500 / m
	chosen := make(map[int]bool, m)

	if n <= 5 {
		for i := range targets {
			chosen[i] = true
		}
	} else {
		offset := (run * 5) % n
		for i := 0; i < 5; i++ {
			chosen[(offset+i)%n] = true
		}
	}

	out := make([]string, 0, n)

	for i, target := range targets {
		if chosen[i] {
			out = append(out, fmt.Sprintf("run %d %s", secs, target))
		} else {
			out = append(out, "skip "+target)
		}
	}

	return out
}

// auditBash finds the bash the step's script runs on, the PATH's bash, and
// fails when the host has none: evaluating a guard or the gate needs only
// arithmetic and [[, no mapfile builtin.
func auditBash(t *testing.T) string {
	t.Helper()

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatalf("find bash on PATH: %v, want the bash that runs the workflow's fuzz step (issue #1016)", err)
	}

	return bash
}

// auditFuzzPlanBash finds the bash the step's script runs on, the PATH's bash,
// and skips when it has no mapfile builtin: the Mac's /bin/bash is 3.2 and has
// none, while the workflow runs the step on ubuntu-24.04's bash.
func auditFuzzPlanBash(t *testing.T) string {
	t.Helper()

	bash := auditBash(t)

	if out, err := exec.CommandContext(t.Context(), bash, "-c", "type -t mapfile").Output(); err != nil || strings.TrimSpace(string(out)) != "builtin" {
		t.Skipf("%s has no mapfile builtin, so it cannot run the step's script", bash)
	}

	return bash
}

// auditRunFuzzPlanString runs the extracted fuzz_plan function under bash with
// runNumber as its $1 and targets on stdin, as the workflow runs it: under set
// -euo pipefail. It returns everything the function wrote to stdout and stderr
// and its exit error.
func auditRunFuzzPlanString(t *testing.T, fn, runNumber string, targets []string) (string, string, error) {
	t.Helper()

	bash := auditFuzzPlanBash(t)

	stdin := ""
	if len(targets) > 0 {
		stdin = strings.Join(targets, "\n") + "\n"
	}

	var stdout, stderr bytes.Buffer

	cmd := exec.CommandContext(t.Context(), bash, "-c", "set -euo pipefail\n"+fn+"\nfuzz_plan \"$1\"\n", "_", runNumber)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	return stdout.String(), stderr.String(), err
}

// auditRunFuzzPlan runs the extracted fuzz_plan function under bash with
// runNumber as its $1 and targets on stdin, and returns its output lines.
func auditRunFuzzPlan(t *testing.T, fn string, runNumber int, targets []string) []string {
	t.Helper()

	out, stderr, err := auditRunFuzzPlanString(t, fn, strconv.Itoa(runNumber), targets)
	if err != nil {
		t.Fatalf("running the workflow's fuzz_plan with run number %d and targets %q failed: %v, stderr %q, want the plan of issue #1016", runNumber, targets, err, stderr)
	}

	if stderr != "" {
		t.Fatalf("running the workflow's fuzz_plan with run number %d and targets %q wrote stderr %q, want none: the planner prints the plan on stdout alone (issue #1016)", runNumber, targets, stderr)
	}

	if len(out) == 0 {
		return nil
	}

	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

// TestAuditFuzzPlanSharesTheBudgetAcrossEveryTarget pins issue #1016's planner:
// row 14's inline fuzz_plan function shares the 25-minute budget of 1500
// seconds across every discovered target, each getting 1500/min(N, 5) seconds,
// and when more than five targets exist runs five consecutive targets in a
// deterministic rotation by run number, marking every other target skip.
func TestAuditFuzzPlanSharesTheBudgetAcrossEveryTarget(t *testing.T) {
	t.Parallel()

	fn := auditFuzzPlan(t)

	t.Run("the contract's table", func(t *testing.T) {
		t.Parallel()

		for _, n := range []int{0, 1, 2, 3, 4, 5, 6, 7, 11} {
			targets := auditFuzzTargets(n)

			for _, runNumber := range []int{0, 1, 2, 5, 7} {
				t.Run(fmt.Sprintf("N=%d/run=%d", n, runNumber), func(t *testing.T) {
					t.Parallel()

					got := auditRunFuzzPlan(t, fn, runNumber, targets)
					want := auditWantFuzzPlan(targets, runNumber)

					if diff := cmp.Diff(want, got); diff != "" {
						t.Errorf("fuzz_plan with %d targets and run number %d differs from issue #1016's plan (-want +got):\n%s\nwant one line per input target in input order, `run <seconds> <pkg> <name>` or `skip <pkg> <name>`, with seconds = 1500/min(N, 5) and five targets rotated by (run * 5) mod N when N > 5", n, runNumber, diff)
					}
				})
			}
		}
	})

	t.Run("the issue's examples", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name      string
			n         int
			runNumber int
			wantPlan  []string
		}{
			{
				name:      "N=1 runs one target for 1500 seconds",
				n:         1,
				runNumber: 0,
				wantPlan: []string{
					"run 1500 internal/fuzz/pkg00 FuzzTarget00",
				},
			},
			{
				name:      "N=2 runs both for 750 seconds",
				n:         2,
				runNumber: 0,
				wantPlan: []string{
					"run 750 internal/fuzz/pkg00 FuzzTarget00",
					"run 750 internal/fuzz/pkg01 FuzzTarget01",
				},
			},
			{
				name:      "N=3 runs all three for 500 seconds",
				n:         3,
				runNumber: 0,
				wantPlan: []string{
					"run 500 internal/fuzz/pkg00 FuzzTarget00",
					"run 500 internal/fuzz/pkg01 FuzzTarget01",
					"run 500 internal/fuzz/pkg02 FuzzTarget02",
				},
			},
			{
				name:      "N=4 runs all four for 375 seconds",
				n:         4,
				runNumber: 0,
				wantPlan: []string{
					"run 375 internal/fuzz/pkg00 FuzzTarget00",
					"run 375 internal/fuzz/pkg01 FuzzTarget01",
					"run 375 internal/fuzz/pkg02 FuzzTarget02",
					"run 375 internal/fuzz/pkg03 FuzzTarget03",
				},
			},
			{
				name:      "N=5 runs all five for 300 seconds",
				n:         5,
				runNumber: 0,
				wantPlan: []string{
					"run 300 internal/fuzz/pkg00 FuzzTarget00",
					"run 300 internal/fuzz/pkg01 FuzzTarget01",
					"run 300 internal/fuzz/pkg02 FuzzTarget02",
					"run 300 internal/fuzz/pkg03 FuzzTarget03",
					"run 300 internal/fuzz/pkg04 FuzzTarget04",
				},
			},
			{
				name:      "N=6 run 0 runs indices 0 to 4 and skips 5",
				n:         6,
				runNumber: 0,
				wantPlan: []string{
					"run 300 internal/fuzz/pkg00 FuzzTarget00",
					"run 300 internal/fuzz/pkg01 FuzzTarget01",
					"run 300 internal/fuzz/pkg02 FuzzTarget02",
					"run 300 internal/fuzz/pkg03 FuzzTarget03",
					"run 300 internal/fuzz/pkg04 FuzzTarget04",
					"skip internal/fuzz/pkg05 FuzzTarget05",
				},
			},
			{
				name:      "N=6 run 1 offset 5 runs indices 5, 0, 1, 2, 3 and skips 4",
				n:         6,
				runNumber: 1,
				wantPlan: []string{
					"run 300 internal/fuzz/pkg00 FuzzTarget00",
					"run 300 internal/fuzz/pkg01 FuzzTarget01",
					"run 300 internal/fuzz/pkg02 FuzzTarget02",
					"run 300 internal/fuzz/pkg03 FuzzTarget03",
					"skip internal/fuzz/pkg04 FuzzTarget04",
					"run 300 internal/fuzz/pkg05 FuzzTarget05",
				},
			},
			{
				name:      "N=7 run 2 offset 3 runs indices 3, 4, 5, 6, 0 and skips 1, 2",
				n:         7,
				runNumber: 2,
				wantPlan: []string{
					"run 300 internal/fuzz/pkg00 FuzzTarget00",
					"skip internal/fuzz/pkg01 FuzzTarget01",
					"skip internal/fuzz/pkg02 FuzzTarget02",
					"run 300 internal/fuzz/pkg03 FuzzTarget03",
					"run 300 internal/fuzz/pkg04 FuzzTarget04",
					"run 300 internal/fuzz/pkg05 FuzzTarget05",
					"run 300 internal/fuzz/pkg06 FuzzTarget06",
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				targets := auditFuzzTargets(tc.n)
				got := auditRunFuzzPlan(t, fn, tc.runNumber, targets)

				if diff := cmp.Diff(tc.wantPlan, got); diff != "" {
					t.Errorf("fuzz_plan with %d targets and run number %d differs from the issue's example (-want +got):\n%s", tc.n, tc.runNumber, diff)
				}
			})
		}
	})

	t.Run("bad run numbers are refused", func(t *testing.T) {
		t.Parallel()

		targets := auditFuzzTargets(11)

		for _, tc := range []struct {
			name      string
			runNumber string
		}{
			{name: "empty", runNumber: ""},
			{name: "letters", runNumber: "abc"},
			{name: "digits with a letter", runNumber: "12x"},
			{name: "negative", runNumber: "-1"},
			{name: "nineteen digits", runNumber: "1234567890123456789"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				stdout, stderr, err := auditRunFuzzPlanString(t, fn, tc.runNumber, targets)
				if err == nil {
					t.Errorf("fuzz_plan with run number %q succeeded and printed %q, want a non-zero exit: the run number must be a whole number (issue #1016)", tc.runNumber, stdout)
				}

				if stdout != "" {
					t.Errorf("fuzz_plan with run number %q wrote stdout %q, want nothing on stdout: a refused run number prints no plan (issue #1016)", tc.runNumber, stdout)
				}

				if strings.TrimSpace(stderr) == "" {
					t.Errorf("fuzz_plan with run number %q wrote no stderr, want the refusal on stderr (issue #1016)", tc.runNumber)
				}
			})
		}
	})

	t.Run("a zero-padded run number is accepted as its value", func(t *testing.T) {
		t.Parallel()

		targets := auditFuzzTargets(11)

		stdout, stderr, err := auditRunFuzzPlanString(t, fn, "007", targets)
		if err != nil {
			t.Fatalf("fuzz_plan with run number 007 failed: %v, stderr %q, want it accepted as run 7 (issue #1016)", err, stderr)
		}

		if stderr != "" {
			t.Fatalf("fuzz_plan with run number 007 wrote stderr %q, want none: the planner prints the plan on stdout alone (issue #1016)", stderr)
		}

		var got []string
		if stdout != "" {
			got = strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
		}

		want := auditWantFuzzPlan(targets, 7)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("fuzz_plan with run number 007 differs from the plan of run 7 (-want +got):\n%s", diff)
		}
	})

	t.Run("an eighteen-digit run number is accepted", func(t *testing.T) {
		t.Parallel()

		targets := auditFuzzTargets(11)
		const runNumber = 999999999999999999

		got := auditRunFuzzPlan(t, fn, runNumber, targets)
		want := auditWantFuzzPlan(targets, runNumber)

		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("fuzz_plan with eighteen-digit run number %d differs from the plan of that run (-want +got):\n%s", runNumber, diff)
		}
	})
}

// TestAuditFuzzPlanRotatesEveryTargetAndStaysWithinTheBudget pins issue #1016's
// rotation property: for N in 6..12, over N consecutive run numbers every
// target runs at least once, no run schedules more than five targets, and the
// seconds a run schedules never sum past the 1500-second budget.
func TestAuditFuzzPlanRotatesEveryTargetAndStaysWithinTheBudget(t *testing.T) {
	t.Parallel()

	fn := auditFuzzPlan(t)

	for _, n := range []int{6, 7, 8, 9, 10, 11, 12} {
		t.Run(fmt.Sprintf("N=%d", n), func(t *testing.T) {
			t.Parallel()

			targets := auditFuzzTargets(n)
			ran := make(map[string]int, n)

			for runNumber := 0; runNumber < n; runNumber++ {
				lines := auditRunFuzzPlan(t, fn, runNumber, targets)
				if len(lines) != n {
					t.Errorf("fuzz_plan with %d targets at run number %d printed %d lines %q, want one line per target", n, runNumber, len(lines), lines)
				}

				runs := 0
				total := 0

				for _, line := range lines {
					fields := strings.Fields(line)

					switch {
					case len(fields) == 4 && fields[0] == "run":
						secs, err := strconv.Atoi(fields[1])
						if err != nil {
							t.Errorf("fuzz_plan with %d targets at run number %d printed %q, want a whole number of seconds second field", n, runNumber, line)

							continue
						}

						runs++
						total += secs
						ran[fields[2]+" "+fields[3]]++
					case len(fields) == 3 && fields[0] == "skip":
					default:
						t.Errorf("fuzz_plan with %d targets at run number %d printed %q, want `run <seconds> <pkg> <name>` or `skip <pkg> <name>`", n, runNumber, line)
					}
				}

				if runs > 5 {
					t.Errorf("fuzz_plan with %d targets at run number %d planned %d run targets, want at most 5 (the 1500-second budget at the 300-second floor)", n, runNumber, runs)
				}

				if n > 5 && runs != 5 {
					t.Errorf("fuzz_plan with %d targets at run number %d planned %d run targets, want 5: the floor of 300 seconds fits 1500/300 = 5 targets in the budget", n, runNumber, runs)
				}

				if total > 1500 {
					t.Errorf("fuzz_plan with %d targets at run number %d planned %d seconds of fuzzing, want at most the 1500-second budget", n, runNumber, total)
				}
			}

			for _, target := range targets {
				if ran[target] == 0 {
					t.Errorf("target %q never ran over %d consecutive run numbers, want every target run at least once by the rotation of issue #1016", target, n)
				}
			}
		})
	}
}

// auditFuzzComparableLines returns the step's script with its whole comment
// lines and blank lines dropped and its base indentation removed, every other
// character exact, as the verbatim pin compares the fuzz step (issue #1016).
func auditFuzzComparableLines(t *testing.T, doc string) []string {
	t.Helper()

	code := auditWorkflowStepCode(t, doc, auditFuzzStepName)

	out := make([]string, 0, len(code))

	for _, line := range code {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		out = append(out, line)
	}

	return out
}

// TestAuditWorkflowPinsTheSharedFuzzBudget pins issue #1016's new shape in the
// shipped workflow: row 14's inline fuzz_plan planner, the per-target fuzztime
// and start timeout derived from its plan, the time gate that keeps the step
// inside its 45 minutes, the limits lines that name the share and every skipped
// target, and the unchanged sandbox flags, pinned Go image, step timeout and
// job timeout. It pins the commands of the shipped workflow alone, so it fails
// while the workflow still carries the old fixed ten-minute, three-target shape.
func TestAuditWorkflowPinsTheSharedFuzzBudget(t *testing.T) {
	t.Parallel()

	src := auditFuzzWorkflowBytes(t)
	step := auditStepBlock(t, string(src), "      - name: "+auditFuzzStepName)

	code := auditWorkflowStepCode(t, string(src), auditFuzzStepName)

	commands := make([]string, 0, len(code))
	for _, line := range code {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}

		commands = append(commands, line)
	}

	script := strings.Join(commands, "\n")
	trimmed := make([]string, len(commands))
	for i, line := range commands {
		trimmed[i] = strings.TrimSpace(line)
	}

	t.Run("row 14 defines fuzz_plan inline", func(t *testing.T) {
		t.Parallel()

		auditFuzzPlan(t)
	})

	t.Run("the fixtures' fuzz step mirrors the shipped script", func(t *testing.T) {
		t.Parallel()

		shipped := auditFuzzComparableLines(t, string(auditFuzzWorkflowBytes(t)))

		for _, fixture := range []struct {
			name string
			path string
		}{
			{"valid.yml", auditWorkflowFixture},
			{"maxdepth-node-search.yml", auditDepthLimitedNodeSearchFixture},
		} {
			src, err := os.ReadFile(filepath.FromSlash(fixture.path))
			if err != nil {
				t.Fatalf("read %s: %v, want the fixture that mirrors the shipped fuzz step (issue #1016)", fixture.path, err)
			}

			got := auditFuzzComparableLines(t, string(src))
			if diff := cmp.Diff(shipped, got); diff != "" {
				t.Errorf("the %q step of %s differs from the shipped workflow's (-shipped +fixture):\n%s\nwant both fixtures to mirror the shipped fuzz step so the verbatim pin and the fixtures agree (issue #1016)", auditFuzzStepName, fixture.name, diff)
			}
		}
	})

	t.Run("the plan is called with the workflow run number", func(t *testing.T) {
		t.Parallel()

		found := false
		for _, line := range commands {
			trimmedLine := strings.TrimSpace(line)
			if strings.Contains(trimmedLine, "fuzz_plan") && !strings.HasPrefix(trimmedLine, "fuzz_plan()") &&
				strings.Contains(trimmedLine, `fuzz_plan "${GITHUB_RUN_NUMBER:-}"`) {
				found = true

				break
			}
		}

		if !found {
			t.Errorf("the %q step holds no call to `fuzz_plan \"${GITHUB_RUN_NUMBER:-}\"`, want the run number as the planner's $1, written with :- so an unset variable is passed empty and refused by fuzz_plan rather than aborting under set -u (issue #1016)", auditFuzzStepName)
		}
	})

	t.Run("the container fuzzes for the planned FUZZ_TIME", func(t *testing.T) {
		t.Parallel()

		if !strings.Contains(script, `-fuzztime "${FUZZ_TIME}"`) {
			t.Errorf("the %q step holds no `-fuzztime \"${FUZZ_TIME}\"`, want the container's sh -c script to read the planned seconds from FUZZ_TIME (issue #1016)", auditFuzzStepName)
		}

		if !strings.Contains(script, "--env FUZZ_TIME=") {
			t.Errorf("the %q step holds no --env FUZZ_TIME= on its docker create, want the planned seconds handed to the container (issue #1016)", auditFuzzStepName)
		}

		wantShC := `sh -c 'cp -R /src /scratch/src && cd /scratch/src && go test -run "^$" -fuzz "^${FUZZ_NAME}\$" -fuzztime "${FUZZ_TIME}" "./${FUZZ_PKG}" >&2; rc=$?; tar -C /scratch/src -cf - "${FUZZ_PKG}/testdata/fuzz" 2> /dev/null; exit "${rc}"'`
		if !strings.Contains(script, wantShC) {
			t.Errorf("the %q step's container command differs from %q, want the existing copy, go test and tar command with only -fuzztime changed to \"${FUZZ_TIME}\" (issue #1016)", auditFuzzStepName, wantShC)
		}
	})

	t.Run("the docker start timeout is the planned seconds plus 120 under -s KILL", func(t *testing.T) {
		t.Parallel()

		wantStart := `timeout -s KILL "$((secs + 120))s" docker start --attach "${cid}"`
		if !strings.Contains(script, wantStart) {
			t.Errorf("the %q step holds no %q, want the start timeout derived from the planned seconds under -s KILL: docker start has no --sig-proxy flag, so SIGKILL ends the CLI at the deadline and the existing docker kill stops the container (issue #1016)", auditFuzzStepName, wantStart)
		}

		if strings.Contains(script, "--sig-proxy") {
			t.Errorf("the %q step still holds --sig-proxy, want the start bounded with timeout -s KILL: docker start has no --sig-proxy flag (issue #1016)", auditFuzzStepName)
		}
	})

	t.Run("the plan loop guards the action and seconds before the gate", func(t *testing.T) {
		t.Parallel()

		loopIndex := -1
		for i, line := range commands {
			if strings.Contains(line, "while read -r action secs pkg name") {
				loopIndex = i

				break
			}
		}

		if loopIndex < 0 {
			t.Fatalf("the %q step holds no `while read -r action secs pkg name` loop over plan.txt, want the loop that runs the planned targets (issue #1016)", auditFuzzStepName)
		}

		gateIndex := -1
		for i := loopIndex + 1; i < len(commands); i++ {
			if strings.Contains(commands[i], "SECONDS") && strings.Contains(commands[i], "secs") && strings.Contains(commands[i], "480") {
				gateIndex = i

				break
			}
		}

		if gateIndex < 0 {
			t.Fatalf("the %q step holds no time gate after its plan loop, want the gate that bounds the planned seconds (issue #1016)", auditFuzzStepName)
		}

		const wantActionGuard = `if [ "${action}" != "run" ] && [ "${action}" != "skip" ]; then`

		secsGuard := -1
		actionGuard := -1

		for i := loopIndex + 1; i < gateIndex; i++ {
			trimmedLine := strings.TrimSpace(commands[i])

			if strings.Contains(trimmedLine, `"${secs}" =~ ^[0-9]{1,5}$`) && secsGuard < 0 {
				secsGuard = i
			}

			if trimmedLine == wantActionGuard {
				actionGuard = i
			}
		}

		if secsGuard < 0 {
			t.Errorf("the %q step's plan loop holds no `[[ \"${secs}\" =~ ^[0-9]{1,5}$ ]]` guard before its time gate (line %d): a plan line whose seconds are not 1 to 5 digits is a limits line and continue, never arithmetic on an arbitrary word (issue #1016)", auditFuzzStepName, gateIndex)
		}

		if actionGuard < 0 {
			t.Errorf("the %q step's plan loop holds no action check for run or skip before its time gate (line %d): an action other than run or skip is a limits line and continue, never one that falls through to the gate (issue #1016)", auditFuzzStepName, gateIndex)
		}

		if secsGuard < 0 {
			return
		}

		// The seconds guard is exercised as the workflow writes it, before any
		// arithmetic: a run line of 0300 would reach the gate as octal 192
		// without the leading-zero refusal.
		guardLine := strings.TrimSpace(commands[secsGuard])
		if !strings.HasPrefix(guardLine, "if ") || !strings.HasSuffix(guardLine, "; then") {
			t.Fatalf("the %q step's secs guard line %q is not `if <condition>; then`, want the shape guard that refuses a malformed plan line before the time gate (issue #1016)", auditFuzzStepName, guardLine)
		}

		condition := strings.TrimSuffix(strings.TrimPrefix(guardLine, "if "), "; then")
		bash := auditBash(t)

		for _, tc := range []struct {
			name     string
			secs     string
			wantSkip bool
		}{
			{name: "300 seconds is accepted", secs: "300", wantSkip: false},
			{name: "1500 seconds is accepted", secs: "1500", wantSkip: false},
			{name: "five digits is accepted", secs: "99999", wantSkip: false},
			{name: "a leading zero is refused", secs: "0300", wantSkip: true},
			{name: "zero is refused", secs: "0", wantSkip: true},
			{name: "a leading zero on a five-digit number is refused", secs: "03000", wantSkip: true},
			{name: "a sign is refused", secs: "+300", wantSkip: true},
			{name: "six digits is refused", secs: "100000", wantSkip: true},
			{name: "an arithmetic expression is refused", secs: "300+1", wantSkip: true},
			{name: "empty seconds is refused", secs: "", wantSkip: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				script := fmt.Sprintf("set -euo pipefail; secs=$1; name=FuzzTarget00; pkg=internal/fuzz/pkg00; if %s; then echo refuse; else echo accept; fi", condition)
				out, err := exec.CommandContext(t.Context(), bash, "-c", script, "_", tc.secs).Output()
				if err != nil {
					t.Fatalf("evaluating the %q step's secs guard at secs=%q failed: %v, want bash to evaluate the plan-line shape guard before any arithmetic (issue #1016)", auditFuzzStepName, tc.secs, err)
				}

				got := strings.TrimSpace(string(out))
				if got != "refuse" && got != "accept" {
					t.Fatalf("evaluating the %q step's secs guard at secs=%q printed %q, want refuse or accept (issue #1016)", auditFuzzStepName, tc.secs, got)
				}

				if gotRefuse := got == "refuse"; gotRefuse != tc.wantSkip {
					want := "accept"
					if tc.wantSkip {
						want = "refuse"
					}

					t.Errorf("the %q step's secs guard at secs=%q yielded %q, want %q: a plan line's seconds must be 1 to 5 digits with no leading zero, a limits line and continue before the gate's arithmetic (issue #1016)", auditFuzzStepName, tc.secs, got, want)
				}
			})
		}
	})

	t.Run("the time gate is SECONDS plus the planned seconds plus 480 at most 2640", func(t *testing.T) {
		t.Parallel()

		bash := auditBash(t)

		gateLine := regexp.MustCompile(`^\s*if\s+\[\s*"\$\(\((.+)\)\)"\s+(-[a-z]+)\s+([0-9]+)\s*\]\s*;\s*then\s*$`)
		arithmetic := regexp.MustCompile(`^(?:SECONDS|secs|[0-9]+|\s+|[()+*/-])+$`)

		gateIndex := -1
		for i, line := range commands {
			if strings.Contains(line, "SECONDS") && strings.Contains(line, "secs") &&
				strings.Contains(line, "480") {
				gateIndex = i

				break
			}
		}

		if gateIndex < 0 {
			t.Fatalf("the %q step holds no line gating a target on SECONDS + secs + 480, want the time gate that reserves 480 seconds after a target's fuzzing (create 120, start overhead 120, inspect 60, kill 60, rm 60, image removal 60) and keeps a 60-second margin under the step's 45 minutes (issue #1016)", auditFuzzStepName)
		}

		match := gateLine.FindStringSubmatch(commands[gateIndex])
		if match == nil {
			t.Fatalf("the %q step's time gate line %q is not `if [ \"$((...))\" <op> <threshold> ]; then`, want `if [ \"$((SECONDS + 1 + secs + 480))\" -ge 2640 ]; then` (issue #1016)", auditFuzzStepName, strings.TrimSpace(commands[gateIndex]))
		}

		condition, op, threshold := match[1], match[2], match[3]
		if !arithmetic.MatchString(condition) {
			t.Fatalf("the %q step's time gate arithmetic %q uses something besides SECONDS, secs and whole numbers, want the gate computed from the step's elapsed seconds and the target's planned seconds (issue #1016)", auditFuzzStepName, condition)
		}

		if condition != "SECONDS + 1 + secs + 480" {
			t.Errorf("the %q step's time gate arithmetic is %q, want SECONDS + 1 + secs + 480: the 1 bounds SECONDS counting whole seconds and the 480 reserves the target's create, start overhead, inspect, kill, rm and the image's removal (issue #1016)", auditFuzzStepName, condition)
		}

		if op != "-ge" {
			t.Errorf("the %q step's time gate compares with %q, want -ge so the skip fires at the threshold itself (issue #1016)", auditFuzzStepName, op)
		}

		if threshold != "2640" {
			t.Errorf("the %q step's time gate skips from %s seconds, want 2640: the gate keeps a 60-second margin under the step's 2700 seconds, so the worst case ends by 2639 seconds, 61 seconds under the 45 minutes (issue #1016)", auditFuzzStepName, threshold)
		}

		skipped := false
		for i := gateIndex + 1; i < len(commands); i++ {
			line := strings.TrimSpace(commands[i])
			if line == "fi" || strings.HasPrefix(line, "fi ") || strings.HasPrefix(line, "fi;") {
				break
			}

			if line == "continue" {
				skipped = true
			}
		}

		if !skipped {
			t.Fatalf("the %q step's time gate line %q has no continue in its then branch, want a target past the budget skipped rather than started (issue #1016)", auditFuzzStepName, strings.TrimSpace(commands[gateIndex]))
		}

		for _, tc := range []struct {
			name     string
			seconds  int
			secs     int
			wantSkip bool
		}{
			{"a 300-second target at the start of the step starts", 0, 300, false},
			{"a 1500-second target at the start of the step starts", 0, 1500, false},
			{"a target whose fuzzing and reserve end one second under 2640 starts", 1858, 300, false},
			{"a target whose fuzzing and reserve reach 2640 is skipped", 1859, 300, true},
			{"a target that would end minutes past the budget is skipped", 2280, 300, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				script := fmt.Sprintf("set -euo pipefail; SECONDS=%d; secs=%d; if [ \"$((%s))\" %s %s ]; then echo skip; else echo start; fi", tc.seconds, tc.secs, condition, op, threshold)
				out, err := exec.CommandContext(t.Context(), bash, "-c", script).Output()
				if err != nil {
					t.Fatalf("evaluating the %q step's time gate %q at SECONDS=%d, secs=%d failed: %v, want bash to evaluate the gate's arithmetic and comparison (issue #1016)", auditFuzzStepName, condition, tc.seconds, tc.secs, err)
				}

				got := strings.TrimSpace(string(out))
				if got != "skip" && got != "start" {
					t.Fatalf("evaluating the %q step's time gate %q at SECONDS=%d, secs=%d printed %q, want skip or start (issue #1016)", auditFuzzStepName, condition, tc.seconds, tc.secs, got)
				}

				if gotSkip := got == "skip"; gotSkip != tc.wantSkip {
					want := "start"
					if tc.wantSkip {
						want = "skip"
					}

					t.Errorf("the %q step's time gate %q at SECONDS=%d, secs=%d yielded %q, want %q: a target may start only while its fuzzing and the 480-second reserve end below 2640 seconds, 60 seconds under the step's 2700 seconds (issue #1016)", auditFuzzStepName, condition, tc.seconds, tc.secs, got, want)
				}
			})
		}
	})

	t.Run("a run the time gate stopped every target of records fuzzing timed-out", func(t *testing.T) {
		t.Parallel()

		loopAt := slices.Index(trimmed, "while read -r action secs pkg name; do")
		if loopAt < 0 {
			t.Fatalf("the %q step holds no `while read -r action secs pkg name; do` target loop, want the loop the flags are cleared before (issue #1016)", auditFuzzStepName)
		}

		for _, flag := range []string{"gated_out=0", "tool_failed=0"} {
			at := slices.Index(trimmed, flag)
			if at < 0 || at > loopAt {
				t.Errorf("the %q step holds no %s on a line of its own before its target loop, want the flag %s cleared before the loop so the step's end records a fully gated run as fuzzing timed-out only when no tool failed (issue #1016)", auditFuzzStepName, flag, flag)
			}
		}

		gateIndex := -1
		for i, line := range commands {
			if strings.Contains(line, "SECONDS") && strings.Contains(line, "secs") &&
				strings.Contains(line, "480") {
				gateIndex = i

				break
			}
		}

		if gateIndex < 0 {
			t.Fatalf("the %q step holds no time gate, want the gate that marks gated_out=1 when it stops a target (issue #1016)", auditFuzzStepName)
		}

		gatedSet := false

		for i := gateIndex + 1; i < len(commands); i++ {
			line := strings.TrimSpace(commands[i])
			if line == "fi" || strings.HasPrefix(line, "fi ") || strings.HasPrefix(line, "fi;") {
				break
			}

			if line == "gated_out=1" {
				gatedSet = true
			}
		}

		if !gatedSet {
			t.Errorf("the %q step's time gate line %q does not set gated_out=1 in its then branch, want a run the gate stopped every target of recorded fuzzing timed-out rather than tool-failed (issue #1016)", auditFuzzStepName, strings.TrimSpace(commands[gateIndex]))
		}

		wantEnd := "if [ \"${ran_any}\" -eq 0 ]; then\n" +
			"  if [ \"${gated_out}\" -eq 1 ] && [ \"${tool_failed}\" -eq 0 ]; then\n" +
			"    echo \"fuzzing timed-out\" >> \"${results}/not-run.txt\"\n" +
			"  else\n" +
			"    echo \"fuzzing tool-failed\" >> \"${results}/not-run.txt\"\n" +
			"  fi\n" +
			"fi\n"
		if !strings.Contains(script, wantEnd) {
			t.Errorf("the %q step's end record differs from %q, want a run whose time gate stopped every target recorded fuzzing timed-out only when no tool failed, and tool-failed otherwise (issue #1016)", auditFuzzStepName, wantEnd)
		}
	})

	t.Run("the start timeout reads the elapsed time and accepts rc 137", func(t *testing.T) {
		t.Parallel()

		t0At := slices.Index(trimmed, "t0=\"${SECONDS}\"")
		if t0At < 0 {
			t.Fatalf("the %q step holds no `t0=\"${SECONDS}\"` beside its target's docker start, want the start's clock read just before the start so a timeout's SIGKILL (rc 137 past the elapsed time) is told from an OOM kill (issue #1016)", auditFuzzStepName)
		}

		wantStart := `/usr/bin/gnutimeout -s KILL "$((secs + 120))s" docker start --attach "${cid}"`
		if t0At+1 >= len(trimmed) || !strings.HasPrefix(trimmed[t0At+1], wantStart) {
			next := "the step's end"
			if t0At+1 < len(trimmed) {
				next = trimmed[t0At+1]
			}

			t.Errorf("the %q step's line after t0=\"${SECONDS}\" is %q, want the start line %q: the clock is read just before the start (issue #1016)", auditFuzzStepName, next, wantStart)
		}

		const wantElapsed = "elapsed=$((SECONDS - t0))"
		if t0At+2 >= len(trimmed) || trimmed[t0At+2] != wantElapsed {
			next := "the step's end"
			if t0At+2 < len(trimmed) {
				next = trimmed[t0At+2]
			}

			t.Errorf("the %q step's line after its docker start is %q, want %q: the elapsed time is read once right after the start, so a slow inspect cannot turn a non-OOM 137 into a timeout (issue #1016)", auditFuzzStepName, next, wantElapsed)
		}

		wantBranch := "  if [ \"${oom}\" != \"true\" ] && { [ \"${rc}\" -eq 124 ] || { [ \"${started}\" != \"\" ] && [ \"${started}\" != \"0001-01-01T00:00:00Z\" ] && [ \"${rc}\" -eq 137 ] && [ \"${elapsed}\" -ge \"$((secs + 120))\" ]; }; }; then\n" +
			"    /usr/bin/gnutimeout 1m docker kill \"${cid}\" > /dev/null 2>&1 || true\n" +
			"    echo \"fuzzing: ${pkg} ${name} timed out after its ${secs} seconds of fuzzing and 120 more\" >> \"${results}/limits.txt\"\n" +
			"  fi\n"
		if !strings.Contains(script, wantBranch) {
			t.Errorf("the %q step's start timeout branch differs from %q, want rc 124, or rc 137 past the elapsed time with a readable state and no OOM kill, to kill the container and write the timed-out limits line: GNU coreutils timeout -s KILL exits 137, and a plain 137 is also an OOM kill under --memory 10g (issue #1016)", auditFuzzStepName, wantBranch)
		}
	})

	t.Run("the start reads the container's state and records a target that never started", func(t *testing.T) {
		t.Parallel()

		wantInspect := `/usr/bin/gnutimeout 1m docker inspect --format '{{.State.StartedAt}} {{.State.OOMKilled}}' "${cid}" > "${out}/targets/${n}-${name}.state" 2>/dev/null || true`
		if !slices.Contains(trimmed, wantInspect) {
			t.Errorf("the %q step holds no state read %q, want the bounded docker inspect that writes each target's StartedAt and OOMKilled to its .state file (issue #1016)", auditFuzzStepName, wantInspect)
		}

		wantOutcome := "  started=\"\"\n" +
			"  oom=\"\"\n" +
			"  read -r started oom < \"${out}/targets/${n}-${name}.state\" || true\n" +
			"  if [ \"${started}\" = \"0001-01-01T00:00:00Z\" ]; then\n" +
			"    echo \"fuzzing: ${pkg} ${name}: docker start failed with exit ${rc}\" >> \"${results}/limits.txt\"\n" +
			"    tool_failed=1\n" +
			"  else\n" +
			"    ran_any=1\n" +
			"    ran_targets=\"${ran_targets} ${pkg} ${name} (${secs} seconds);\"\n" +
			"    if [ -z \"${started}\" ]; then\n" +
			"      echo \"fuzzing: ${pkg} ${name}: its state could not be read, exit ${rc}\" >> \"${results}/limits.txt\"\n" +
			"    fi\n" +
			"    if [ \"${oom}\" = \"true\" ]; then\n" +
			"      echo \"fuzzing: ${pkg} ${name} was killed for memory\" >> \"${results}/limits.txt\"\n" +
			"    fi\n" +
			"    if [ \"${oom}\" != \"true\" ] && [ -n \"${started}\" ] && [ \"${rc}\" -eq 137 ] && [ \"${elapsed}\" -lt \"$(( ${secs} + 120 ))\" ]; then\n" +
			"      echo \"fuzzing: ${pkg} ${name} was killed (exit 137) before its deadline\" >> \"${results}/limits.txt\"\n" +
			"    fi\n" +
			"  fi\n"
		if !strings.Contains(script, wantOutcome) {
			t.Errorf("the %q step's start outcome differs from %q, want a StartedAt of 0001-01-01T00:00:00Z recorded as docker start failed in the limits with tool_failed=1 and no ran_any or ran_targets, and an empty or unreadable state recorded as its state could not be read while counted as ran with an OOM kill recorded as killed for memory (issue #1016)", auditFuzzStepName, wantOutcome)
		}

		if strings.Contains(script, `if [ "${rc}" -eq 125 ]; then`) {
			t.Errorf("the %q step still branches on %q, want the dead rc 125 branch replaced by the container's StartedAt read (issue #1016)", auditFuzzStepName, `if [ "${rc}" -eq 125 ]; then`)
		}

		wantCreate := "  if [ \"${rc}\" -ne 0 ]; then\n" +
			"    tool_failed=1\n" +
			"    continue\n" +
			"  fi\n"
		if !strings.Contains(script, wantCreate) {
			t.Errorf("the %q step's failed create guard differs from %q, want a create that failed to set tool_failed=1 before its continue, so the end record names the tool failure (issue #1016)", auditFuzzStepName, wantCreate)
		}
	})

	t.Run("the start outcome decides from the container's state", func(t *testing.T) {
		t.Parallel()

		code := auditWorkflowStepCode(t, string(auditFuzzWorkflowBytes(t)), auditFuzzStepName)
		trimmedCode := make([]string, len(code))
		for i, line := range code {
			trimmedCode[i] = strings.TrimSpace(line)
		}

		elapsedAt := slices.Index(trimmedCode, "elapsed=$((SECONDS - t0))")
		if elapsedAt < 0 {
			t.Fatalf("the %q step holds no elapsed line %q, want the elapsed time read once right after the start (issue #1016)", auditFuzzStepName, "elapsed=$((SECONDS - t0))")
		}
		rmAt := slices.Index(trimmedCode, `/usr/bin/gnutimeout 1m docker rm -f "${cid}" > /dev/null || true`)
		if rmAt <= elapsedAt {
			t.Fatalf("the %q step holds no start outcome between its elapsed time and its docker rm, want the state read, never-started, unreadable-state, OOM and timeout records between them (issue #1016)", auditFuzzStepName)
		}

		// The step runs GNU's timeout by its absolute path (issue #577), which bash never looks up as a
		// function: the stand-in below takes the bare name, so the block calls it by that name.
		block := strings.ReplaceAll(strings.Join(code[elapsedAt:rmAt], "\n"), "/usr/bin/gnutimeout ", "timeout ")
		bash := auditBash(t)

		for _, tc := range []struct {
			name          string
			state         string
			inspectRC     int
			rc            int
			seconds       int
			inspectDelay  int
			wantRan       string
			wantToolFail  string
			wantRanTarget bool
			wantLimits    []string
			notLimits     []string
		}{
			{
				name:  "a target killed for memory is never labelled a timeout",
				state: "2026-01-01T00:00:00Z true", rc: 137, seconds: 420,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 was killed for memory"},
				notLimits:  []string{"timed out after", "before its deadline"},
			},
			{
				name:  "an rc 137 at the deadline is a timeout",
				state: "2026-01-01T00:00:00Z false", rc: 137, seconds: 420,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"timed out after its 300 seconds of fuzzing and 120 more"},
				notLimits:  []string{"was killed for memory", "before its deadline"},
			},
			{
				name:  "an rc 137 short of the deadline is no timeout",
				state: "2026-01-01T00:00:00Z false", rc: 137, seconds: 400,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 was killed (exit 137) before its deadline"},
				notLimits:  []string{"timed out after", "was killed for memory"},
			},
			{
				name:  "an rc 137 past the elapsed deadline only after a slow inspect is no timeout",
				state: "2026-01-01T00:00:00Z false", rc: 137, seconds: 400, inspectDelay: 100,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 was killed (exit 137) before its deadline"},
				notLimits:  []string{"timed out after", "was killed for memory"},
			},
			{
				name:  "an rc 124 is a timeout",
				state: "2026-01-01T00:00:00Z false", rc: 124, seconds: 10,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"timed out after its 300 seconds of fuzzing and 120 more"},
				notLimits:  []string{"was killed for memory", "before its deadline"},
			},
			{
				name:  "a finding is a target that ran",
				state: "2026-01-01T00:00:00Z false", rc: 1, seconds: 10,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				notLimits: []string{"timed out after", "was killed for memory", "docker start failed", "its state could not be read"},
			},
			{
				name:  "a zero StartedAt is a start failure that is no run",
				state: "0001-01-01T00:00:00Z false", rc: 1, seconds: 10,
				wantRan: "0", wantToolFail: "1",
				wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00: docker start failed with exit 1"},
				notLimits:  []string{"timed out after", "its state could not be read"},
			},
			{
				name:  "an empty inspect is a target that ran whose state could not be read",
				state: "", rc: 1, seconds: 10,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00: its state could not be read, exit 1"},
				notLimits:  []string{"timed out after", "was killed for memory", "docker start failed"},
			},
			{
				name:  "a failed inspect is a target that ran whose state could not be read",
				state: "", inspectRC: 1, rc: 1, seconds: 10,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00: its state could not be read, exit 1"},
				notLimits:  []string{"timed out after", "was killed for memory", "docker start failed"},
			},
			{
				name:  "an empty state is never a timeout on rc 137",
				state: "", rc: 137, seconds: 440,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00: its state could not be read, exit 137"},
				notLimits:  []string{"timed out after", "was killed for memory", "docker start failed"},
			},
			{
				name:  "an empty state on rc 124 is still a timeout",
				state: "", rc: 124, seconds: 10,
				wantRan: "1", wantToolFail: "0", wantRanTarget: true,
				wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00: its state could not be read, exit 124", "timed out after its 300 seconds of fuzzing and 120 more"},
				notLimits:  []string{"was killed for memory", "docker start failed"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				results := filepath.Join(dir, "results")
				out := filepath.Join(results, "fuzzing")
				if err := os.MkdirAll(filepath.Join(out, "targets"), 0o750); err != nil {
					t.Fatalf("create the target output directory: %v", err)
				}

				script := fmt.Sprintf(`set -euo pipefail
results=%s
out=%s
pkg=internal/fuzz/pkg00
name=FuzzTarget00
n=1
cid=cid
secs=300
rc=%d
unset SECONDS
SECONDS=%d
t0=0
tool_failed=0
ran_any=0
ran_targets=""
share_secs=0
state=%s
timeout() {
  case "$*" in
    *"docker inspect"*) printf '%%s' "${state}"; SECONDS=$((SECONDS + %d)); return %d ;;
  esac
  return 0
}
%s
printf 'ran_any=%%s\ntool_failed=%%s\nran_targets=%%s\nshare_secs=%%s\n' "${ran_any}" "${tool_failed}" "${ran_targets}" "${share_secs}"
`, strconv.Quote(results), strconv.Quote(out), tc.rc, tc.seconds, strconv.Quote(tc.state), tc.inspectDelay, tc.inspectRC, block)

				var stdout, stderr bytes.Buffer

				cmd := exec.CommandContext(t.Context(), bash, "-c", script)
				cmd.Stdout = &stdout
				cmd.Stderr = &stderr

				if err := cmd.Run(); err != nil {
					t.Fatalf("running the %q step's start outcome failed: %v, stdout %q, stderr %q", auditFuzzStepName, err, stdout.String(), stderr.String())
				}

				got := make(map[string]string)
				for _, line := range strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n") {
					key, value, _ := strings.Cut(line, "=")
					got[key] = value
				}

				if got["ran_any"] != tc.wantRan {
					t.Errorf("the %q step's start outcome with state %q, rc %d and SECONDS %d recorded ran_any=%s, want %s (issue #1016)", auditFuzzStepName, tc.state, tc.rc, tc.seconds, got["ran_any"], tc.wantRan)
				}

				if got["tool_failed"] != tc.wantToolFail {
					t.Errorf("the %q step's start outcome with state %q, rc %d and SECONDS %d recorded tool_failed=%s, want %s (issue #1016)", auditFuzzStepName, tc.state, tc.rc, tc.seconds, got["tool_failed"], tc.wantToolFail)
				}

				if ranTarget := got["ran_targets"] != ""; ranTarget != tc.wantRanTarget {
					t.Errorf("the %q step's start outcome with state %q, rc %d and SECONDS %d recorded ran_targets %q, want non-empty=%t (issue #1016)", auditFuzzStepName, tc.state, tc.rc, tc.seconds, got["ran_targets"], tc.wantRanTarget)
				}

				data, err := os.ReadFile(filepath.Join(results, "limits.txt"))
				if err != nil && !os.IsNotExist(err) {
					t.Fatalf("read the limits file: %v", err)
				}

				limits := string(data)
				for _, want := range tc.wantLimits {
					if !strings.Contains(limits, want) {
						t.Errorf("the %q step's start outcome with state %q, rc %d and SECONDS %d wrote limits %q, want %q (issue #1016)", auditFuzzStepName, tc.state, tc.rc, tc.seconds, limits, want)
					}
				}

				for _, not := range tc.notLimits {
					if strings.Contains(limits, not) {
						t.Errorf("the %q step's start outcome with state %q, rc %d and SECONDS %d wrote limits %q, want none holding %q (issue #1016)", auditFuzzStepName, tc.state, tc.rc, tc.seconds, limits, not)
					}
				}
			})
		}
	})

	t.Run("a failed plan enters no target loop iteration", func(t *testing.T) {
		t.Parallel()

		wantPlanFailure := "if [ \"${rc}\" -ne 0 ]; then\n" +
			"  echo \"fuzzing: the plan of the shared budget failed with exit ${rc}, so no target was run\" >> \"${results}/limits.txt\"\n" +
			"  : > \"${out}/plan.txt\"\n" +
			"fi\n"
		if !strings.Contains(script, wantPlanFailure) {
			t.Errorf("the %q step's failed plan branch differs from %q, want the plan file emptied in it so the target loop runs no iteration and the limits line that no target was run is true (issue #1016)", auditFuzzStepName, wantPlanFailure)
		}
	})

	t.Run("the limits name the share and every skipped target", func(t *testing.T) {
		t.Parallel()

		shareFound := false
		for _, line := range commands {
			if strings.Contains(line, "limits.txt") &&
				strings.Contains(line, "the 25-minute budget was shared") &&
				strings.Contains(line, "${planned_secs} seconds a target") {
				shareFound = true

				break
			}
		}

		if !shareFound {
			t.Errorf("the %q step writes no limits.txt line saying the 25-minute budget was shared and naming ${planned_secs} seconds a target, want the limits to state the planned share and every target that ran with its served seconds (issue #1016)", auditFuzzStepName)
		}

		rotationFound := false
		for _, line := range commands {
			if strings.Contains(line, "limits.txt") && strings.Contains(line, "rotation") &&
				strings.Contains(line, "${pkg}") && strings.Contains(line, "${name}") {
				rotationFound = true

				break
			}
		}

		if !rotationFound {
			t.Errorf("the %q step writes no limits.txt line naming ${pkg} ${name} as not run this run by the rotation, want every target the rotation skipped named in the limits (issue #1016)", auditFuzzStepName)
		}
	})

	t.Run("the summary states the planned share and each target's served seconds", func(t *testing.T) {
		t.Parallel()

		bash := auditBash(t)
		code := auditWorkflowStepCode(t, string(auditFuzzWorkflowBytes(t)), auditFuzzStepName)

		start := slices.IndexFunc(code, func(line string) bool { return strings.TrimSpace(line) == "n=0" })
		if start < 0 {
			t.Fatalf("the %q step holds no n=0 line, want the target loop's initialisation the summary follows (issue #1029)", auditFuzzStepName)
		}

		summary := slices.IndexFunc(code, func(line string) bool {
			return strings.Contains(line, "the 25-minute budget was shared")
		})
		if summary < start {
			t.Fatalf("the %q step holds no limits line saying the 25-minute budget was shared after n=0, want the summary of the shared budget (issue #1029)", auditFuzzStepName)
		}

		end := -1
		for i := summary; i < len(code); i++ {
			if strings.TrimSpace(code[i]) == "fi" {
				end = i + 1

				break
			}
		}

		if end < 0 {
			t.Fatalf("the %q step's shared-budget summary opens an if with no fi, want the summary block whole (issue #1029)", auditFuzzStepName)
		}

		dir := t.TempDir()
		results := filepath.Join(dir, "results")
		out := filepath.Join(results, "fuzzing")
		if err := os.MkdirAll(filepath.Join(out, "targets"), 0o750); err != nil {
			t.Fatalf("create the results tree: %v", err)
		}

		const plan = "run 750 internal/fuzz/pkgA FuzzA\nrun 750 internal/fuzz/pkgB FuzzB\n"
		if err := os.WriteFile(filepath.Join(out, "plan.txt"), []byte(plan), 0o600); err != nil {
			t.Fatalf("write the two-target plan: %v", err)
		}

		script := fmt.Sprintf(`set -euo pipefail
results=%s
out=%s
GITHUB_RUN_ID=1
unset SECONDS
SECONDS=0
timeout() {
  case "$*" in
    *"docker create"*) printf 'cid\n' ;;
    *"docker start"*) SECONDS=$((SECONDS + 1800)) ;;
    *"docker inspect"*) printf '2026-01-01T00:00:00Z false\n' ;;
  esac
  return 0
}
%s
`, strconv.Quote(results), strconv.Quote(out),
			// GNU's timeout by its absolute path (issue #577) is never looked up as a function: the stand-in
			// above takes the bare name, so the loop calls it by that name.
			strings.ReplaceAll(strings.Join(code[start:end], "\n"), "/usr/bin/gnutimeout ", "timeout "))

		var stdout, stderr bytes.Buffer

		cmd := exec.CommandContext(t.Context(), bash, "-c", script)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		if err := cmd.Run(); err != nil {
			t.Fatalf("running the %q step's target loop and summary failed: %v, stdout %q, stderr %q", auditFuzzStepName, err, stdout.String(), stderr.String())
		}

		data, err := os.ReadFile(filepath.Join(results, "limits.txt"))
		if err != nil {
			t.Fatalf("read the limits file: %v", err)
		}

		limits := string(data)
		for _, want := range []string{
			"fuzzing: internal/fuzz/pkgB FuzzB shortened to 357 s of 750 s (time gate)",
			"fuzzing: the 25-minute budget was shared, 750 seconds a target (1500 / min(N, 5)), across the targets that ran: internal/fuzz/pkgA FuzzA (750 seconds); internal/fuzz/pkgB FuzzB (357 seconds);",
		} {
			if !strings.Contains(limits, want) {
				t.Errorf("the %q step's loop and summary over two 750-second targets with the second shortened at SECONDS=1800 wrote limits %q, want it to hold %q: the summary names the planned share and every target's served seconds, never the last shortened value as everyone's share (issue #1029)", auditFuzzStepName, limits, want)
			}
		}
	})

	t.Run("the sandbox flags and offline settings stay byte-for-byte", func(t *testing.T) {
		t.Parallel()

		for _, want := range []string{
			`cid="$(/usr/bin/gnutimeout 2m docker create --read-only --network none --cap-drop ALL --security-opt no-new-privileges --memory 10g --pids-limit 512 --user 65534:65534 \`,
			`--tmpfs /scratch:rw,exec,nosuid,size=4g,mode=1777 \`,
			`--env GOFLAGS --env GOPROXY --env GOTOOLCHAIN=local --env GOMODCACHE=/modcache --env GOCACHE=/scratch/go-build \`,
		} {
			if !slices.Contains(trimmed, want) {
				t.Errorf("the %q step's docker create has no line %q, want the existing sandbox flags and offline settings byte-for-byte (issue #1016 keeps them unchanged)", auditFuzzStepName, want)
			}
		}

		const wantFuzzEnv = `--env GOTMPDIR=/scratch --env TMPDIR=/scratch --env HOME=/scratch --env FUZZ_PKG="${pkg}" --env FUZZ_NAME="${name}"`
		if !strings.Contains(script, wantFuzzEnv) {
			t.Errorf("the %q step's docker create holds no %q, want the existing per-target env hand-off kept (issue #1016 keeps it unchanged, adding FUZZ_TIME alongside it)", auditFuzzStepName, wantFuzzEnv)
		}

		for _, tc := range []struct {
			name string
			text string
		}{
			{"the step's timeout-minutes stays 45", "        timeout-minutes: 45\n"},
			{"the checks job's total timeout stays 359", "    timeout-minutes: 359\n"},
			{"the step's GOFLAGS stays -mod=readonly", "          GOFLAGS: -mod=readonly\n"},
			{"the step's GOPROXY stays off", "          GOPROXY: \"off\"\n"},
		} {
			if !strings.Contains(step, tc.text) && !strings.Contains(string(src), tc.text) {
				t.Errorf("the shipped workflow holds no %q, want %s (issue #1016 keeps it unchanged)", tc.text, tc.name)
			}
		}

		goImage := regexp.MustCompile(`(?m)^[ \t]*GO_IMAGE: "[^"\n]+@sha256:[0-9a-f]{64}"[ \t]*$`)
		if !goImage.MatchString(step) {
			t.Errorf("the %q step holds no GO_IMAGE pinned by tag and @sha256:<64 hex> digest, want the pinned Go image kept (issue #1016 keeps it unchanged)", auditFuzzStepName)
		}
	})

	t.Run("the old fixed ten-minute three-target shape is gone", func(t *testing.T) {
		t.Parallel()

		for _, old := range []string{
			`-fuzztime 10m`,
			`"${n}" -gt 3`,
			`over the budget of three targets`,
			`if [ "${SECONDS}" -ge 1500 ]; then`,
			`timeout 12m docker start`,
		} {
			t.Run(fmt.Sprintf("no %q", old), func(t *testing.T) {
				t.Parallel()

				if strings.Contains(script, old) {
					t.Errorf("the %q step's commands still hold %q, want issue #1016's shared-budget shape instead of the old fixed ten-minute, three-target cap", auditFuzzStepName, old)
				}
			})
		}
	})
}

// TestAuditWorkflowRequiresTheCancelledGuardAfterTheFuzzStep pins issue #1028's
// guard: every step of the checks job after the fuzz step carries the cancelled
// guard, combined with any condition the step already has, so a cancelled run
// refuses every later step and a failed or timed-out fuzz step still records
// its outcome.
func TestAuditWorkflowRequiresTheCancelledGuardAfterTheFuzzStep(t *testing.T) {
	t.Parallel()

	src := string(auditFuzzWorkflowBytes(t))
	lines := strings.Split(src, "\n")

	fuzzHead := "      - name: " + auditFuzzStepName
	fuzzAt := slices.Index(lines, fuzzHead)
	if fuzzAt < 0 {
		t.Fatalf("the shipped workflow holds no step whose line is %q, want the fuzz step of issue #1016", fuzzHead)
	}

	modelAt := slices.Index(lines, "  model:")
	if modelAt <= fuzzAt {
		t.Fatalf("the shipped workflow holds no model job after %q, want the end of the checks job's steps", fuzzHead)
	}

	fuzzBlock := auditStepBlock(t, src, fuzzHead)
	if !slices.Contains(strings.Split(fuzzBlock, "\n"), "        id: "+auditFuzzStepID) {
		t.Errorf("the shipped workflow's %q step holds no id: %s, want the id the recording step reads steps.%s.outcome through (issue #1028)", auditFuzzStepName, auditFuzzStepID, auditFuzzStepID)
	}

	if !slices.Contains(strings.Split(fuzzBlock, "\n"), "        continue-on-error: true") {
		t.Errorf("the shipped workflow's %q step holds no continue-on-error: true, want a timed-out fuzz step not to fail the checks job so its results are still encrypted and uploaded and the model job runs (issue #1028)", auditFuzzStepName)
	}

	later := []struct {
		name      string
		condition string
	}{
		{auditRecordFuzzStepName, auditRecordFuzzCondition},
		{"Mint the secrets reader's token", auditCancelledGuard},
		{"Supply-chain reads", auditCancelledGuard},
		{"Encrypt the checks' results to the model key", auditCancelledGuard},
		{"Upload the checks' ciphertext", auditCancelledGuard},
	}

	for _, want := range later {
		head := "      - name: " + want.name
		if slices.Index(lines[fuzzAt+1:modelAt], head) < 0 {
			t.Errorf("the checks job holds no step %q after the fuzz step, want it before the encrypt step carries the results (issue #1028)", want.name)

			continue
		}

		block := auditStepBlock(t, src, head)
		wantLine := "        if: " + want.condition
		if !slices.Contains(strings.Split(block, "\n"), wantLine) {
			t.Errorf("the checks job's %q step holds no %q, want the cancelled guard combined with the step's own condition (issue #1028)", want.name, wantLine)
		}
	}

	for i := fuzzAt + 1; i < modelAt; i++ {
		if !strings.HasPrefix(lines[i], "      - name: ") {
			continue
		}

		name := strings.TrimPrefix(lines[i], "      - name: ")
		known := false
		for _, want := range later {
			if want.name == name {
				known = true

				break
			}
		}

		if known {
			continue
		}

		block := auditStepBlock(t, src, lines[i])
		condition := ""

		for _, line := range strings.Split(block, "\n") {
			if strings.HasPrefix(line, "        if: ") {
				condition = strings.TrimPrefix(line, "        if: ")
			}
		}

		if condition != auditCancelledGuard {
			t.Errorf("the step %q after the fuzz step carries if: %q, want %q: a cancelled run is refused, and the step runs when the job has not failed or the fuzz step failed, never on always() or bare !cancelled() after any earlier failure (issue #1028)", name, condition, auditCancelledGuard)
		}
	}
}

// TestAuditWorkflowPinsTheFuzzStepNotRunRecord pins issue #1028's recording step:
// the exact step, its condition and its script, its place before the encrypt
// step, and that it writes fuzzing tool-failed to not-run.txt and its limits
// line once, without duplicating a fuzzing line the fuzz step already wrote.
func TestAuditWorkflowPinsTheFuzzStepNotRunRecord(t *testing.T) {
	t.Parallel()

	src := string(auditFuzzWorkflowBytes(t))
	head := "      - name: " + auditRecordFuzzStepName
	if !strings.Contains(src, head+"\n") {
		t.Fatalf("the shipped workflow holds no step %q, want the step that records fuzzing not run when the fuzz step did not finish (issue #1028)", auditRecordFuzzStepName)
	}

	recordAt := strings.Index(src, head+"\n")
	encryptHead := "      - name: Encrypt the checks' results to the model key\n"
	encryptAt := strings.Index(src, encryptHead)
	if encryptAt < 0 {
		t.Fatalf("the shipped workflow holds no step whose line is %q, want the step the record must precede (issue #1028)", strings.TrimSpace(encryptHead))
	}

	if recordAt > encryptAt {
		t.Errorf("the shipped workflow's %q step stands after %q, want it before it so the encrypt step reads fuzzing in not-run.txt (issue #1028)", auditRecordFuzzStepName, strings.TrimSpace(encryptHead))
	}

	step := auditStepBlock(t, src, head)
	for _, want := range []string{
		head + "\n",
		"        timeout-minutes: 1\n",
		"        if: " + auditRecordFuzzCondition + "\n",
		"        run: |\n",
	} {
		if !strings.Contains(step, want) {
			t.Errorf("the shipped workflow's %q step holds no %q, want the recording step's exact condition and timeout (issue #1028)", auditRecordFuzzStepName, want)
		}
	}

	for _, not := range []string{"        env:\n", "FUZZ_OUTCOME"} {
		if strings.Contains(step, not) {
			t.Errorf("the shipped workflow's %q step holds %q, want no env: and no FUZZ_OUTCOME: steps.fuzz.outcome is only success, failure, cancelled or skipped, so a timed_out branch is dead and the step records tool-failed and its limits line (issue #1028)", auditRecordFuzzStepName, not)
		}
	}

	code := auditWorkflowStepCode(t, src, auditRecordFuzzStepName)
	got := strings.Join(code, "\n") + "\n"
	if diff := cmp.Diff(auditRecordFuzzScript, got); diff != "" {
		t.Errorf("the shipped workflow's %q step's script differs from the pinned recording script (-want +got):\n%s\nwant the exact script of issue #1028", auditRecordFuzzStepName, diff)
	}

	bash := auditBash(t)

	for _, tc := range []struct {
		name           string
		existing       string
		missingResults bool
		wantNotRun     string
		wantLimits     string
	}{
		{
			name:       "a fuzz step that did not finish records tool-failed and its limits line",
			wantNotRun: "fuzzing tool-failed\n",
			wantLimits: auditRecordFuzzLimits + "\n",
		},
		{
			name:           "a missing results directory is created and gets both files",
			missingResults: true,
			wantNotRun:     "fuzzing tool-failed\n",
			wantLimits:     auditRecordFuzzLimits + "\n",
		},
		{
			name:       "an existing fuzzing tool-failed line is not duplicated",
			existing:   "fuzzing tool-failed\n",
			wantNotRun: "fuzzing tool-failed\n",
		},
		{
			name:       "an existing no-fuzz-targets line is not duplicated",
			existing:   "fuzzing no-fuzz-targets\n",
			wantNotRun: "fuzzing no-fuzz-targets\n",
		},
		{
			name:       "an existing fuzzing line beside another check's is not duplicated",
			existing:   "release-integrity tool-failed\nfuzzing timed-out\n",
			wantNotRun: "release-integrity tool-failed\nfuzzing timed-out\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			results := filepath.Join(dir, "results")
			if !tc.missingResults {
				if err := os.MkdirAll(results, 0o750); err != nil {
					t.Fatalf("create the results directory: %v", err)
				}
			}

			notRun := filepath.Join(results, "not-run.txt")
			if tc.existing != "" {
				if err := os.WriteFile(notRun, []byte(tc.existing), 0o600); err != nil {
					t.Fatalf("write the existing not-run.txt: %v", err)
				}
			}

			script := fmt.Sprintf("RUNNER_TEMP=%s\n%s", strconv.Quote(dir), auditRecordFuzzScript)

			out, err := exec.CommandContext(t.Context(), bash, "-c", script).CombinedOutput()
			if err != nil {
				t.Fatalf("running the %q step's script failed: %v, output %q", auditRecordFuzzStepName, err, out)
			}

			data, err := os.ReadFile(notRun)
			if err != nil {
				t.Fatalf("read the recording step's not-run.txt: %v", err)
			}

			if got := string(data); got != tc.wantNotRun {
				t.Errorf("the %q step's script with existing not-run.txt %q wrote %q, want %q: fuzzing is recorded once (issue #1028)", auditRecordFuzzStepName, tc.existing, got, tc.wantNotRun)
			}

			limitsData, err := os.ReadFile(filepath.Join(results, "limits.txt"))
			if err != nil && !os.IsNotExist(err) {
				t.Fatalf("read the recording step's limits.txt: %v", err)
			}

			if got := string(limitsData); got != tc.wantLimits {
				t.Errorf("the %q step's script with existing not-run.txt %q wrote limits %q, want %q: a fuzz step that did not finish is named in the limits once, unless not-run.txt already holds a fuzzing line (issue #1028)", auditRecordFuzzStepName, tc.existing, got, tc.wantLimits)
			}
		})
	}
}

// TestAuditFuzzTimeGateShortensToTheTimeLeft pins issue #1029's arithmetic on
// the shipped fuzz step's plan-loop prelude: a full share that still passes the
// gate runs whole; one that exceeds the time left is shortened to the time
// left (2157 - SECONDS), provided that is at least the 300-second floor, with a
// limits line naming the shortened seconds; below the floor the target is
// skipped as before.
func TestAuditFuzzTimeGateShortensToTheTimeLeft(t *testing.T) {
	t.Parallel()

	code := auditWorkflowStepCode(t, string(auditFuzzWorkflowBytes(t)), auditFuzzStepName)

	loopAt := -1
	for i, line := range code {
		if strings.TrimSpace(line) == "while read -r action secs pkg name; do" {
			loopAt = i

			break
		}
	}

	if loopAt < 0 {
		t.Fatalf("the %q step holds no `while read -r action secs pkg name; do` loop, want the plan loop the time gate bounds (issue #1029)", auditFuzzStepName)
	}

	nextAt := -1
	for i := loopAt + 1; i < len(code); i++ {
		if strings.TrimSpace(code[i]) == "n=$((n + 1))" {
			nextAt = i

			break
		}
	}

	if nextAt <= loopAt {
		t.Fatalf("the %q step holds no n=$((n + 1)) after its plan loop header, want the line just past the time gate (issue #1029)", auditFuzzStepName)
	}

	prelude := strings.Join(code[loopAt+1:nextAt], "\n")
	bash := auditBash(t)

	for _, tc := range []struct {
		name       string
		seconds    int
		secs       int
		delay      bool
		wantRan    bool
		wantSecs   string
		wantGated  string
		wantLimits []string
		notLimits  []string
	}{
		{
			name: "N=1 full slice fits", seconds: 0, secs: 1500,
			wantRan: true, wantSecs: "1500", wantGated: "0", notLimits: []string{"shortened to", "ran out before"},
		},
		{
			name: "N=3 full slice fits", seconds: 0, secs: 500,
			wantRan: true, wantSecs: "500", wantGated: "0", notLimits: []string{"shortened to", "ran out before"},
		},
		{
			name: "N=1 full slice that still passes the gate at its last second is not shortened", seconds: 657, secs: 1500,
			wantRan: true, wantSecs: "1500", wantGated: "0", notLimits: []string{"shortened to", "ran out before"},
		},
		{
			name: "N=1 full slice one second past the gate is shortened to the time left", seconds: 658, secs: 1500,
			wantRan: true, wantSecs: "1499", wantGated: "0",
			wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 shortened to 1499 s of 1500 s (time gate)"},
			notLimits:  []string{"ran out before"},
		},
		{
			name: "N=1 full slice two seconds past the gate is shortened to the time left", seconds: 659, secs: 1500,
			wantRan: true, wantSecs: "1498", wantGated: "0",
			wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 shortened to 1498 s of 1500 s (time gate)"},
			notLimits:  []string{"ran out before"},
		},
		{
			name: "N=1 full slice no longer fits is shortened to the time left", seconds: 1000, secs: 1500,
			wantRan: true, wantSecs: "1157", wantGated: "0",
			wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 shortened to 1157 s of 1500 s (time gate)"},
			notLimits:  []string{"ran out before"},
		},
		{
			name: "N=1 full slice no longer fits is shortened to the time left two seconds after the seed", seconds: 1000, secs: 1500, delay: true,
			wantRan: true, wantSecs: "1157", wantGated: "0",
			wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 shortened to 1157 s of 1500 s (time gate)"},
			notLimits:  []string{"ran out before"},
		},
		{
			name: "N=3 full slice no longer fits is shortened to the time left", seconds: 1800, secs: 500,
			wantRan: true, wantSecs: "357", wantGated: "0",
			wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 shortened to 357 s of 500 s (time gate)"},
			notLimits:  []string{"ran out before"},
		},
		{
			name: "N=1 target with exactly the floor left is shortened to 300 seconds", seconds: 1857, secs: 1500,
			wantRan: true, wantSecs: "300", wantGated: "0",
			wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 shortened to 300 s of 1500 s (time gate)"},
			notLimits:  []string{"ran out before"},
		},
		{
			name: "N=3 target with exactly the floor left is shortened to 300 seconds", seconds: 1857, secs: 500,
			wantRan: true, wantSecs: "300", wantGated: "0",
			wantLimits: []string{"fuzzing: internal/fuzz/pkg00 FuzzTarget00 shortened to 300 s of 500 s (time gate)"},
			notLimits:  []string{"ran out before"},
		},
		{
			name: "N=5 floor share that still passes the gate at its last second runs whole", seconds: 1858, secs: 300,
			wantRan: true, wantSecs: "300", wantGated: "0", notLimits: []string{"shortened to", "ran out before"},
		},
		{
			name: "N=1 target below the floor is skipped", seconds: 1858, secs: 1500,
			wantRan: false, wantGated: "1",
			wantLimits: []string{"fuzzing: the step's 45 minutes ran out before internal/fuzz/pkg00 FuzzTarget00"},
			notLimits:  []string{"shortened to"},
		},
		{
			name: "N=3 target below the floor is skipped", seconds: 1858, secs: 500,
			wantRan: false, wantGated: "1",
			wantLimits: []string{"fuzzing: the step's 45 minutes ran out before internal/fuzz/pkg00 FuzzTarget00"},
			notLimits:  []string{"shortened to"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			results := filepath.Join(dir, "results")
			out := filepath.Join(results, "fuzzing")
			if err := os.MkdirAll(filepath.Join(out, "targets"), 0o750); err != nil {
				t.Fatalf("create the results tree: %v", err)
			}

			plan := fmt.Sprintf("run %d internal/fuzz/pkg00 FuzzTarget00\n", tc.secs)

			// Bash's SECONDS keeps counting from its seed, so a prelude that
			// ran a second after the seed (a loaded machine) read one second
			// more than the case's and missed its exact want (issue #1089).
			// Unset, SECONDS loses its special meaning: the seed is a plain
			// variable that holds the case's value however long the prelude
			// takes, and the delay row shows it.
			delay := ""
			if tc.delay {
				delay = "sleep 2"
			}

			script := fmt.Sprintf(`set -euo pipefail
results=%s
out=%s
n=0
unset SECONDS
SECONDS=%d
%s
gated_out=0
tool_failed=0
ran_any=0
ran_targets=""
share_secs=0
while read -r action secs pkg name; do
%s
  n=$((n + 1))
  ran_any=1
  printf 'ran %%s\n' "${secs}"
done <<'PLAN'
%sPLAN
printf 'gated_out=%%s\n' "${gated_out}"
`, strconv.Quote(results), strconv.Quote(out), tc.seconds, delay, prelude, plan)

			var stdout, stderr bytes.Buffer

			cmd := exec.CommandContext(t.Context(), bash, "-c", script)
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			if err := cmd.Run(); err != nil {
				t.Fatalf("running the %q step's plan-loop prelude at SECONDS=%d, secs=%d failed: %v, stdout %q, stderr %q", auditFuzzStepName, tc.seconds, tc.secs, err, stdout.String(), stderr.String())
			}

			gotRan, gotGated := "", ""

			for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
				switch {
				case strings.HasPrefix(line, "ran "):
					gotRan = strings.TrimPrefix(line, "ran ")
				case strings.HasPrefix(line, "gated_out="):
					gotGated = strings.TrimPrefix(line, "gated_out=")
				default:
					t.Fatalf("running the %q step's plan-loop prelude printed unexpected line %q", auditFuzzStepName, line)
				}
			}

			if tc.wantRan {
				if gotRan != tc.wantSecs {
					t.Errorf("the %q step's plan loop at SECONDS=%d with planned secs=%d ran %q seconds, want %q seconds (issue #1029)", auditFuzzStepName, tc.seconds, tc.secs, gotRan, tc.wantSecs)
				}
			} else if gotRan != "" {
				t.Errorf("the %q step's plan loop at SECONDS=%d with planned secs=%d ran for %q seconds, want the target skipped (issue #1029)", auditFuzzStepName, tc.seconds, tc.secs, gotRan)
			}

			if gotGated != tc.wantGated {
				t.Errorf("the %q step's plan loop at SECONDS=%d with planned secs=%d set gated_out=%q, want %q (issue #1029)", auditFuzzStepName, tc.seconds, tc.secs, gotGated, tc.wantGated)
			}

			data, err := os.ReadFile(filepath.Join(results, "limits.txt"))
			if err != nil && !os.IsNotExist(err) {
				t.Fatalf("read the limits file: %v", err)
			}

			limits := string(data)
			for _, want := range tc.wantLimits {
				if !strings.Contains(limits, want) {
					t.Errorf("the %q step's plan loop at SECONDS=%d with planned secs=%d wrote limits %q, want %q (issue #1029)", auditFuzzStepName, tc.seconds, tc.secs, limits, want)
				}
			}

			for _, not := range tc.notLimits {
				if strings.Contains(limits, not) {
					t.Errorf("the %q step's plan loop at SECONDS=%d with planned secs=%d wrote limits %q, want none holding %q (issue #1029)", auditFuzzStepName, tc.seconds, tc.secs, limits, not)
				}
			}
		})
	}
}

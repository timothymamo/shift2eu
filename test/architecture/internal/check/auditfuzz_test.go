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

// auditRunFuzzPlan runs the extracted fuzz_plan function under /bin/bash with
// runNumber as its $1 and targets on stdin, and returns its output lines.
func auditRunFuzzPlan(t *testing.T, fn string, runNumber int, targets []string) []string {
	t.Helper()

	stdin := ""
	if len(targets) > 0 {
		stdin = strings.Join(targets, "\n") + "\n"
	}

	var stderr bytes.Buffer

	cmd := exec.CommandContext(t.Context(), "/bin/bash", "-c", fn+"\nfuzz_plan \"$1\"\n", "_", strconv.Itoa(runNumber))
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("running the workflow's fuzz_plan with run number %d and targets %q failed: %v, stderr %q, want the plan of issue #1016", runNumber, targets, err, stderr.String())
	}

	if stderr.Len() != 0 {
		t.Fatalf("running the workflow's fuzz_plan with run number %d and targets %q wrote stderr %q, want none: the planner prints the plan on stdout alone (issue #1016)", runNumber, targets, stderr.String())
	}

	if len(out) == 0 {
		return nil
	}

	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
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

	t.Run("the plan is called with the workflow run number", func(t *testing.T) {
		t.Parallel()

		found := false
		for _, line := range commands {
			trimmedLine := strings.TrimSpace(line)
			if strings.Contains(trimmedLine, "fuzz_plan") && !strings.HasPrefix(trimmedLine, "fuzz_plan()") && strings.Contains(trimmedLine, "GITHUB_RUN_NUMBER") {
				found = true

				break
			}
		}

		if !found {
			t.Errorf("the %q step holds no call to fuzz_plan with ${GITHUB_RUN_NUMBER}, want the run number as the planner's $1 so the rotation changes per run (issue #1016)", auditFuzzStepName)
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

	t.Run("the docker start timeout is the planned seconds plus 120", func(t *testing.T) {
		t.Parallel()

		wantStart := regexp.MustCompile(`timeout[ \t]+"\$\(\([^)]*\+[ \t]*120\)\)s"[ \t]+docker start`)
		if !wantStart.MatchString(script) {
			t.Errorf("the %q step holds no docker start whose timeout is the plan's seconds plus 120 (timeout \"$((secs + 120))s\" docker start ...), want the start timeout derived from the planned seconds so every target's fuzzing fits the step's 45 minutes (issue #1016)", auditFuzzStepName)
		}
	})

	t.Run("the time gate is SECONDS plus the planned seconds plus 420 at most 2700", func(t *testing.T) {
		t.Parallel()

		gateLine := regexp.MustCompile(`^\s*if\s+\[\s*"\$\(\((.+)\)\)"\s+(-[a-z]+)\s+([0-9]+)\s*\]\s*;\s*then\s*$`)
		arithmetic := regexp.MustCompile(`^(?:SECONDS|secs|[0-9]+|\s+|[()+*/-])+$`)

		gateIndex := -1
		for i, line := range commands {
			if strings.Contains(line, "SECONDS") && strings.Contains(line, "secs") &&
				strings.Contains(line, "420") && strings.Contains(line, "2700") {
				gateIndex = i

				break
			}
		}

		if gateIndex < 0 {
			t.Fatalf("the %q step holds no line gating a target on SECONDS + secs + 420 <= 2700, want the time gate that reserves 420 seconds after a target's fuzzing (create 120, start overhead 120, kill 60, rm 60, image removal 60) so the step never exceeds its 45 minutes (issue #1016)", auditFuzzStepName)
		}

		match := gateLine.FindStringSubmatch(commands[gateIndex])
		if match == nil {
			t.Fatalf("the %q step's time gate line %q is not `if [ \"$((...))\" <op> <threshold> ]; then`, want the gate that skips a target whose fuzzing and 420-second reserve would pass the step's 45 minutes (issue #1016)", auditFuzzStepName, strings.TrimSpace(commands[gateIndex]))
		}

		condition, op, threshold := match[1], match[2], match[3]
		if !arithmetic.MatchString(condition) {
			t.Fatalf("the %q step's time gate arithmetic %q uses something besides SECONDS, secs and whole numbers, want the gate computed from the step's elapsed seconds and the target's planned seconds (issue #1016)", auditFuzzStepName, condition)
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
			{"a target whose fuzzing and reserve fit with a second to spare starts", 1978, 300, false},
			{"a target that would end one second past the 45 minutes is skipped", 1981, 300, true},
			{"a target that would end minutes past the 45 minutes is skipped", 2280, 300, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				script := fmt.Sprintf("SECONDS=%d; secs=%d; if [ \"$((%s))\" %s %s ]; then echo skip; else echo start; fi", tc.seconds, tc.secs, condition, op, threshold)
				out, err := exec.CommandContext(t.Context(), "/bin/bash", "-c", script).Output()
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

					t.Errorf("the %q step's time gate %q at SECONDS=%d, secs=%d yielded %q, want %q: a target may start only while its fuzzing and the 420-second reserve end within the step's 2700 seconds (issue #1016)", auditFuzzStepName, condition, tc.seconds, tc.secs, got, want)
				}
			})
		}
	})

	t.Run("the limits name the share and every skipped target", func(t *testing.T) {
		t.Parallel()

		shareFound := false
		for _, line := range commands {
			if strings.Contains(line, "limits.txt") && strings.Contains(line, "secs") {
				shareFound = true

				break
			}
		}

		if !shareFound {
			t.Errorf("the %q step writes no limits.txt line naming a target's planned seconds (the shared budget's share), want the limits to state the share and every target that ran with its seconds (issue #1016)", auditFuzzStepName)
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

	t.Run("the sandbox flags and offline settings stay byte-for-byte", func(t *testing.T) {
		t.Parallel()

		for _, want := range []string{
			`cid="$(timeout 2m docker create --read-only --network none --cap-drop ALL --security-opt no-new-privileges --memory 10g --pids-limit 512 --user 65534:65534 \`,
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
			{"the checks job's total timeout stays 358", "    timeout-minutes: 358\n"},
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

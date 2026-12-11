package main

// The staleness subcommand (PRD #175 milestone 3, ADR 0040, "The staleness
// check"): the release-tag and dispatch skills run it with the files their own
// gh and git write, and it prints one line and exits 0 when the audit's
// schedule is alive, 1 when it is stale or an input cannot be read.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stalenessWorkflow is a workflow file whose on: block holds the schedule.
const stalenessWorkflow = "name: Scheduled security audit\non:\n  workflow_dispatch:\n  schedule:\n    - cron: '17 4 3 * *'\njobs: {}\n"

// stalenessRecentRun is a runs answer whose one counted run is 2026-12-03, the
// day runProgram's clock reads: the schedule is alive.
const stalenessRecentRun = `{"total_count":1,"workflow_runs":[{"event":"schedule","conclusion":"success","created_at":"2026-12-03T04:17:00Z"}]}`

// stalenessFiles writes the five inputs into a test directory and returns the
// subcommand's command line.
func stalenessFiles(t *testing.T, workflow, state, runs, added, shallow string) []string {
	t.Helper()

	dir := t.TempDir()
	args := []string{"staleness"}

	for _, f := range []struct{ flag, body string }{
		{"workflow", workflow},
		{"state", state},
		{"runs", runs},
		{"added", added},
		{"shallow", shallow},
	} {
		path := filepath.Join(dir, f.flag)
		if err := os.WriteFile(path, []byte(f.body), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}

		args = append(args, "-"+f.flag, path)
	}

	return args
}

func TestRunStaleness(t *testing.T) {
	t.Parallel()

	// fixedClock is 2026-12-03T09:00Z.
	recentRun := stalenessRecentRun
	oldRun := `{"total_count":1,"workflow_runs":[{"event":"schedule","conclusion":"success","created_at":"2026-09-01T04:17:00Z"}]}`
	noRuns := `{"total_count":0,"workflow_runs":[]}`

	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		// wantNot is text the one line must not hold: input the check read
		// and another program wrote, which the line never echoes.
		wantNot string
	}{
		{
			name:     "a recent scheduled run",
			args:     stalenessFiles(t, stalenessWorkflow, "active\n", recentRun, "", "false\n"),
			wantCode: 0,
			wantOut:  stalenessAlive,
		},
		{
			name:     "an old scheduled run",
			args:     stalenessFiles(t, stalenessWorkflow, "active\n", oldRun, "", "false\n"),
			wantCode: 1,
			wantOut:  "runbook step 9",
		},
		{
			name:     "a disabled workflow",
			args:     stalenessFiles(t, stalenessWorkflow, "disabled_inactivity\n", recentRun, "", "false\n"),
			wantCode: 1,
			wantOut:  "disabled_inactivity",
		},
		{
			name:     "no run and a young schedule commit",
			args:     stalenessFiles(t, stalenessWorkflow, "active\n", noRuns, "2026-11-30T12:00:00+01:00\n", "false\n"),
			wantCode: 0,
			wantOut:  stalenessAlive,
		},
		{
			name:     "a workflow file without the schedule",
			args:     stalenessFiles(t, "on:\n  workflow_dispatch:\njobs: {}\n", "active\n", recentRun, "", "false\n"),
			wantCode: 1,
			wantOut:  "schedule",
		},
		{
			// A shallow clone is no failure by itself: the counted run dates
			// the schedule, and the core decides on it.
			name:     "a shallow clone with a recent scheduled run",
			args:     stalenessFiles(t, stalenessWorkflow, "active\n", recentRun, "", "true\n"),
			wantCode: 0,
			wantOut:  stalenessAlive,
		},
		{
			// Without a counted run, a shallow clone may hold no commit that
			// added the schedule: the core fails closed on the clone alone.
			name:     "a shallow clone with no counted run",
			args:     stalenessFiles(t, stalenessWorkflow, "active\n", noRuns, "", "true\n"),
			wantCode: 1,
			wantOut:  "shallow",
		},
		{
			name:     "a shallow answer that is neither true nor false",
			args:     stalenessFiles(t, stalenessWorkflow, "active\n", recentRun, "", "yes\n"),
			wantCode: 1,
			wantOut:  stalenessUnknown,
		},
		{
			// The state file is the API's answer, written by the caller's own
			// gh: a file holding more than the one state word is refused as an
			// unreadable input, and the marker it holds reaches no line.
			name:     "a state file holding more than one state word",
			args:     stalenessFiles(t, stalenessWorkflow, "active\nzzstatemarkerzz\n", recentRun, "", "false\n"),
			wantCode: 1,
			wantOut:  stalenessUnknown,
			wantNot:  "zzstatemarkerzz",
		},
		{
			name:     "an empty runs answer, as a failed gh leaves it",
			args:     stalenessFiles(t, stalenessWorkflow, "active\n", "", "", "false\n"),
			wantCode: 1,
			wantOut:  stalenessUnknown,
		},
		{
			name:     "a missing flag",
			args:     []string{"staleness", "-workflow", "x"},
			wantCode: 9,
			wantOut:  "a bad flag or subcommand",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := runProgram(t, tc.args, map[string]string{})

			if got.code != tc.wantCode {
				t.Errorf("run() = %d, want %d (stdout %q)", got.code, tc.wantCode, got.stdout)
			}

			if strings.Count(got.stdout, "\n") != 1 || !strings.Contains(got.stdout, tc.wantOut) {
				t.Errorf("run() stdout = %q, want one line holding %q", got.stdout, tc.wantOut)
			}

			if tc.wantNot != "" && strings.Contains(got.stdout, tc.wantNot) {
				t.Errorf("run() stdout = %q, want no %q in it: the line names the input, never what the file holds", got.stdout, tc.wantNot)
			}

			if len(got.asked) != 0 {
				t.Errorf("run() asked for %q, want none: the staleness check is dispatched before the secret-name refusal and reads no environment", got.asked)
			}
		})
	}
}

// TestRunStalenessComesBeforeTheSecretRefusal pins that the staleness subcommand
// is dispatched before the run's refusal of an environment that holds one of the
// four secret names (PRD #175 milestone 3, ADR 0040): the check is the skills',
// holds no token and writes no step summary, so a secret name set in its
// environment is no configuration of a run it refuses, and the maintainer's
// check still answers. The other subcommands still refuse, which
// TestEntryPointRefusalNamesTheFailedCheck pins for each of the four names.
func TestRunStalenessComesBeforeTheSecretRefusal(t *testing.T) {
	t.Parallel()

	args := stalenessFiles(t, stalenessWorkflow, "active\n", stalenessRecentRun, "", "false\n")

	for _, name := range secretVariables {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := runProgram(t, args, map[string]string{name: "invented-value-never-a-key"})

			if got.code != 0 {
				t.Errorf("run(staleness, %s set) = %d, want 0 (stdout %q, stderr %q)", name, got.code, got.stdout, got.stderr)
			}

			if got.stdout != stalenessAlive+"\n" {
				t.Errorf("run(staleness, %s set) stdout = %q, want %q: the staleness check is no step of the workflow, so the secret-name refusal does not reach it", name, got.stdout, stalenessAlive)
			}

			if len(got.asked) != 0 {
				t.Errorf("run(staleness, %s set) asked for %q, want none: the staleness check reads no environment", name, got.asked)
			}
		})
	}
}

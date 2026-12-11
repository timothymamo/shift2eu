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
	recentRun := `{"total_count":1,"workflow_runs":[{"event":"schedule","conclusion":"success","created_at":"2026-12-03T04:17:00Z"}]}`
	oldRun := `{"total_count":1,"workflow_runs":[{"event":"schedule","conclusion":"success","created_at":"2026-09-01T04:17:00Z"}]}`
	noRuns := `{"total_count":0,"workflow_runs":[]}`

	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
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
			name:     "a shallow clone",
			args:     stalenessFiles(t, stalenessWorkflow, "active\n", recentRun, "", "true\n"),
			wantCode: 1,
			wantOut:  stalenessUnknown,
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

			if len(got.asked) != len(secretVariables) {
				t.Errorf("run() asked for %q, want the secret names alone: the staleness check reads no other variable", got.asked)
			}
		})
	}
}

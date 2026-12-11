package github_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/github"
)

// writeFile writes body to dir/name and returns its path.
func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	return path
}

// TestHasScheduleTrigger pins the workflow-file read of the staleness check:
// a schedule: key directly under the top-level on: block, and nothing else.
func TestHasScheduleTrigger(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		workflow string
		want     bool
	}{
		{"the schedule under on:", "on:\n  workflow_dispatch:\n  schedule:\n    - cron: '17 4 3 * *'\n", true},
		{"a comment between the triggers", "on:\n  workflow_dispatch:\n  # Monthly.\n  schedule:\n    - cron: x\n", true},
		{"no schedule", "on:\n  workflow_dispatch:\njobs: {}\n", false},
		{"a commented-out schedule", "on:\n  workflow_dispatch:\n  # schedule:\n", false},
		{"a schedule key outside on:", "on:\n  workflow_dispatch:\njobs:\n  schedule:\n    runs-on: x\n", false},
		{"a schedule nested deeper under on:", "on:\n  workflow_dispatch:\n    schedule:\n", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := github.HasScheduleTrigger([]byte(tc.workflow)); got != tc.want {
				t.Errorf("HasScheduleTrigger() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestReadStalenessRefusesWhatItCannotRead pins that every unreadable input
// fails closed with ErrStalenessInput, and that the shallow answer is no
// unreadable input: a clone that answers true is handed to the core, which
// decides it, while an answer that is neither true nor false is refused.
func TestReadStalenessRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	good := map[string]string{
		"workflow": "on:\n  schedule:\n    - cron: x\n",
		"state":    "active\n",
		"runs":     `{"workflow_runs":[{"event":"schedule","conclusion":null,"created_at":"2026-12-03T04:17:00Z"}]}`,
		"added":    "2026-12-11T12:00:04+01:00\n",
		"shallow":  "false\n",
	}

	files := func(over map[string]string) github.StalenessFiles {
		t.Helper()

		paths := map[string]string{}

		for name, body := range good {
			if b, ok := over[name]; ok {
				body = b
			}

			paths[name] = writeFile(t, dir, name+"-"+t.Name(), body)
		}

		return github.StalenessFiles{
			Workflow: paths["workflow"], State: paths["state"], Runs: paths["runs"],
			Added: paths["added"], Shallow: paths["shallow"],
		}
	}

	in, err := github.ReadStaleness(files(nil))
	if err != nil {
		t.Fatalf("ReadStaleness(good inputs) = %v, want nil", err)
	}

	if in.WorkflowState != "active" || !in.HasScheduleTrigger || len(in.Runs) != 1 || in.Runs[0].Conclusion != "" || len(in.ScheduleCommitDates) != 1 {
		t.Errorf("ReadStaleness(good inputs) = %+v, want the state, the trigger, one run in progress and one date", in)
	}

	if in.Shallow {
		t.Errorf("ReadStaleness(good inputs) = %+v, want a clone that is no shallow clone", in)
	}

	// A shallow clone is the core's to decide: a counted run dates the
	// schedule whatever the clone holds, and only the core knows whether one
	// does.
	shallowIn, err := github.ReadStaleness(files(map[string]string{"shallow": "true\n"}))
	if err != nil {
		t.Fatalf("ReadStaleness(a shallow clone) = %v, want nil: the shallow answer is the core's to decide", err)
	}

	if !shallowIn.Shallow {
		t.Errorf("ReadStaleness(a shallow clone) = %+v, want Shallow set", shallowIn)
	}

	for name, over := range map[string]map[string]string{
		"a shallow answer that is neither true nor false": {"shallow": "yes\n"},
		"no shallow answer":         {"shallow": ""},
		"runs that are no JSON":     {"runs": "not json"},
		"no workflow_runs":          {"runs": `{"total_count":0}`},
		"a run without its time":    {"runs": `{"workflow_runs":[{"event":"schedule"}]}`},
		"a run time not RFC 3339":   {"runs": `{"workflow_runs":[{"event":"schedule","created_at":"yesterday"}]}`},
		"a commit date not git %cI": {"added": "Fri Dec 11 2026\n"},
	} {
		if _, err := github.ReadStaleness(files(over)); !errors.Is(err, github.ErrStalenessInput) {
			t.Errorf("ReadStaleness(%s) = %v, want ErrStalenessInput", name, err)
		}
	}

	// The state is one word of the workflows API's shape, and nothing else:
	// the core names a disabled state as the API spells it, so the file is read
	// as that one word, never passed through. An empty file is the empty read
	// the core names, and every other shape is refused, its content never
	// echoed.
	stateMarker := "zzstatemarkerzz"

	for _, tc := range []struct{ name, body, want string }{
		{"a state word with its newline", "active\n", "active"},
		{"a state word without a newline", "active", "active"},
		{"a disabled state word", "disabled_manually\n", "disabled_manually"},
		{"a state of a deleted workflow", "deleted\n", "deleted"},
		{"a state file a failed gh left empty", "", ""},
	} {
		in, err := github.ReadStaleness(files(map[string]string{"state": tc.body}))
		if err != nil {
			t.Errorf("ReadStaleness(a state file of %s) = %v, want nil: it is one state word", tc.name, err)

			continue
		}

		if in.WorkflowState != tc.want {
			t.Errorf("ReadStaleness(a state file of %s) = %+v, want WorkflowState %q", tc.name, in, tc.want)
		}
	}

	for _, tc := range []struct{ name, body string }{
		{"two lines", "active\n" + stateMarker + "\n"},
		{"an upper-case letter", stateMarker + "Upper\n"},
		{"a space inside the word", stateMarker + " " + stateMarker + "\n"},
		{"a leading space", " " + stateMarker + "\n"},
		{"a trailing space", stateMarker + " \n"},
		{"a key=value line", "state=" + stateMarker + "\n"},
		{"a state word over forty characters", strings.Repeat(stateMarker, 4) + "\n"},
		{"a state file over the sixty-four-byte cap", strings.Repeat(stateMarker, 5) + "\n"},
		{"a second, empty line", stateMarker + "\n\n"},
	} {
		_, err := github.ReadStaleness(files(map[string]string{"state": tc.body}))
		if !errors.Is(err, github.ErrStalenessInput) {
			t.Errorf("ReadStaleness(a state file of %s) = %v, want ErrStalenessInput: it is no state word", tc.name, err)

			continue
		}

		if strings.Contains(err.Error(), stateMarker) {
			t.Errorf("ReadStaleness(a state file of %s) = %v, want none of the file's content in it: the state is another program's output and reaches no line", tc.name, err)
		}
	}

	if _, err := github.ReadStaleness(github.StalenessFiles{}); !errors.Is(err, github.ErrStalenessInput) {
		t.Errorf("ReadStaleness(no paths) = %v, want ErrStalenessInput", err)
	}
}

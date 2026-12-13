package publish

import (
	"errors"
	"fmt"
	"time"
)

// ErrStale is a scheduled audit the staleness check finds dead: GitHub
// disables a public repository's scheduled workflows after 60 days without
// activity, and a skipped schedule fails nothing, so only this check reports it
// (PRD #175 milestone 3, ADR 0040).
var ErrStale = errors.New("audit schedule stale")

// stalenessRunbook is what every staleness error names: the runbook step that
// brings the schedule back (docs/dev-environment.md, "9. Keep the schedule
// alive").
const stalenessRunbook = "runbook step 9"

// workflowActive is the workflows API's state of a workflow that runs.
const workflowActive = "active"

// knownInactiveStates are the workflows API's states of a workflow that does
// not run: the only values a staleness error names. Any other value is told as
// an unknown state, and never echoed (rule 3).
var knownInactiveStates = map[string]bool{
	"deleted":             true,
	"disabled_fork":       true,
	"disabled_inactivity": true,
	"disabled_manually":   true,
}

// clockSkew is the furthest a counted run's or the schedule commit's date may
// sit past the time the check runs at: a clock skewed by up to a day is
// accepted, and a date further ahead fails the check.
const clockSkew = 24 * time.Hour

// WorkflowRun is one run of scheduled-security-audit.yml, as the workflow runs
// API lists it: the event that started it, its conclusion ("" while it is in
// progress) and when it was created.
type WorkflowRun struct {
	Event      string
	Conclusion string
	CreatedAt  time.Time
}

// StalenessInput is what the staleness check decides from, all of it read by
// the entry point: the workflow's state, whether its file on main holds a
// schedule trigger, whether the clone the commit dates come from is shallow,
// its runs, the committer dates of the commits that added the schedule: line,
// and the time the check runs at. The core reads no clock.
type StalenessInput struct {
	// WorkflowState is the workflow's state as the workflows API reports it:
	// active, deleted, disabled_fork, disabled_inactivity or
	// disabled_manually, or "" when the read gave nothing. The core names a
	// state other than active only when it is one of those words; any other
	// value fails as an unknown state and is never echoed, a defence in depth
	// beside the reader's refusal of a state that is no one state word.
	WorkflowState      string
	HasScheduleTrigger bool
	// Shallow says the clone the schedule commit dates were read from is
	// shallow, so the commit that added the schedule may be missing. It
	// decides only when no counted run dates the schedule.
	Shallow             bool
	Runs                []WorkflowRun
	ScheduleCommitDates []time.Time
	Now                 time.Time
}

// CheckStaleness returns nil when the audit's schedule is alive, and an error
// wrapping ErrStale that names runbook step 9 and the reason when it is not:
// the workflow's state is empty or not active, its file holds no schedule
// trigger, the latest counted run is more than GapThresholdDays old, or, with
// no counted run, the clone is shallow, or the oldest commit that added the
// schedule is more than GapThresholdDays old, or there is none. A date more
// than clockSkew past Now, a counted run's or that commit's, fails too: it
// has not happened yet, so it dates nothing. A counted run is a schedule event
// whose conclusion is not cancelled: a failed run and one in progress count, a
// workflow_dispatch never does.
func CheckStaleness(in StalenessInput) error {
	if in.WorkflowState == "" {
		return stale("the read of the workflow's state was empty")
	}

	if in.WorkflowState != workflowActive {
		if !knownInactiveStates[in.WorkflowState] {
			return stale("the workflow's state is an unknown state, want %s", workflowActive)
		}

		return stale("the workflow's state is %s, want %s", in.WorkflowState, workflowActive)
	}

	if !in.HasScheduleTrigger {
		return stale("the workflow file on main holds no schedule trigger")
	}

	threshold := time.Duration(GapThresholdDays) * 24 * time.Hour

	if latest, ok := latestCountedRun(in.Runs); ok {
		if in.Now.Add(clockSkew).Before(latest) {
			return stale("the latest scheduled run is dated %s, in the future: the check ran at %s", latest.Format(time.RFC3339), in.Now.Format(time.RFC3339))
		}

		if in.Now.Sub(latest) > threshold {
			return stale("the latest scheduled run is more than %d days old", GapThresholdDays)
		}

		return nil
	}

	if in.Shallow {
		return stale("no scheduled run, and the clone is shallow, so the commit that added the schedule may be missing")
	}

	oldest, ok := oldestTime(in.ScheduleCommitDates)
	if !ok {
		return stale("no scheduled run and no commit that added the schedule, so its age is unknown")
	}

	if in.Now.Add(clockSkew).Before(oldest) {
		return stale("no scheduled run, and the commit that added the schedule is dated %s, in the future: the check ran at %s", oldest.Format(time.RFC3339), in.Now.Format(time.RFC3339))
	}

	if in.Now.Sub(oldest) > threshold {
		return stale("no scheduled run, and the schedule was added more than %d days ago", GapThresholdDays)
	}

	return nil
}

// latestCountedRun returns the creation time of the latest counted run.
func latestCountedRun(runs []WorkflowRun) (time.Time, bool) {
	var (
		latest time.Time
		found  bool
	)

	for _, r := range runs {
		if r.Event != "schedule" || r.Conclusion == "cancelled" {
			continue
		}

		if !found || r.CreatedAt.After(latest) {
			latest, found = r.CreatedAt, true
		}
	}

	return latest, found
}

// oldestTime returns the earliest of times.
func oldestTime(times []time.Time) (time.Time, bool) {
	if len(times) == 0 {
		return time.Time{}, false
	}

	oldest := times[0]

	for _, t := range times[1:] {
		if t.Before(oldest) {
			oldest = t
		}
	}

	return oldest, true
}

// stale returns an error wrapping ErrStale with the reason and the runbook
// step.
func stale(format string, args ...any) error {
	return fmt.Errorf("%w: %s: see %s", ErrStale, fmt.Sprintf(format, args...), stalenessRunbook)
}

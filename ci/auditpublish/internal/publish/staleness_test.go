package publish_test

import (
	"strings"
	"testing"
	"time"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// stalenessNow is the time the staleness check runs at, in every case below: the
// core reads no clock, so the run's time reaches it as a value of its input and
// no case depends on wall-clock time (PRD #175 milestone 3, ADR 0040).
var stalenessNow = time.Date(2026, 12, 10, 4, 17, 0, 0, time.UTC)

// stalenessDaysAgo returns the same time of day, n days before stalenessNow.
func stalenessDaysAgo(n int) time.Time { return stalenessNow.AddDate(0, 0, -n) }

// stalenessAtThreshold returns the time exactly GapThresholdDays before
// stalenessNow: the oldest a run or a schedule commit may be and the schedule
// still count as alive, since the check fails only when it is more than that
// many days old.
func stalenessAtThreshold() time.Time {
	return stalenessNow.Add(-time.Duration(publish.GapThresholdDays) * 24 * time.Hour)
}

// stalenessPastThreshold returns the time one second further back than
// stalenessAtThreshold: the first moment the threshold is passed.
func stalenessPastThreshold() time.Time {
	return stalenessAtThreshold().Add(-time.Second)
}

// stalenessStateMarker is a state no workflows API answer holds: a case that
// gives the core one pins that a state the API does not report is named as
// unknown, and that the value itself reaches no line of the reason (rule 3).
const stalenessStateMarker = "zzstatemarkerzz"

// stalenessSkew is the furthest a run's or a schedule commit's date may sit
// ahead of the time the check runs at: a clock skewed by up to a day is
// accepted, and a date further ahead is one the check refuses.
const stalenessSkew = 24 * time.Hour

// stalenessAhead returns the same time of day, d forward of stalenessNow.
func stalenessAhead(d time.Duration) time.Time { return stalenessNow.Add(d) }

// stalenessSkewBound returns the first date past the clock-skew bound: one
// second more than stalenessSkew ahead of stalenessNow.
func stalenessSkewBound() time.Time { return stalenessAhead(stalenessSkew + time.Second) }

// TestCheckStaleness pins the staleness decision the release-tag and dispatch
// skills state (PRD #175 milestone 3, ADR 0040): GitHub disables a public
// repository's scheduled workflows after 60 days without activity and a skipped
// schedule fails nothing, so the check fails when the workflow's state is not
// active, when its file on main holds no schedule trigger, when the last
// counted run is more than GapThresholdDays old, or, with no counted run, when
// the commit that added the schedule trigger is. A counted run is a
// scheduled-security-audit.yml run with event schedule whose conclusion is not
// cancelled: a failed run counts, a run still in progress counts, and a
// workflow_dispatch run never does. A shallow clone is decided by the runs: a
// counted run inside the threshold keeps the schedule alive, and without one the
// check fails closed, since the commit that added the schedule may be missing.
// Every refusal names runbook step 9 and the reason, and no case reads a real
// clock.
func TestCheckStaleness(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// state is the workflows API's state of scheduled-security-audit.yml;
		// "" is active.
		state string
		// emptyState says the workflows API's answer held no state at all, as
		// a read that gave nothing leaves it: the check must name that, not
		// read the nothing as a state.
		emptyState bool
		// noScheduleTrigger says the workflow file on main has no schedule
		// trigger at all: the check then fails closed.
		noScheduleTrigger bool
		// shallow says the clone the schedule commit was read from is
		// shallow, so the commit that added the schedule may be missing.
		shallow bool
		// runs are the workflow's runs, in no order: the check takes the latest
		// counted one.
		runs []publish.WorkflowRun
		// commits are the committer dates of the commits that added the
		// schedule: line, in no order: the check takes the oldest one.
		commits []time.Time
		// wantErr are the phrases the error must hold; nil when the schedule is
		// alive.
		wantErr []string
		// wantNot are the phrases the error must not hold: the words of a
		// refusal the case exists to replace.
		wantNot []string
	}{
		{
			name: "an active workflow with a run from a week ago",
			runs: []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(7)}},
		},
		{
			name: "an active workflow with a run exactly at the threshold",
			runs: []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessAtThreshold()}},
		},
		{
			name:    "an active workflow whose latest run is past the threshold",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessPastThreshold()}},
			wantErr: []string{"runbook step 9"},
		},
		{
			// A clock skewed by up to a day is no failure: the run still dates
			// the schedule, and refusing it would fail a check the maintainer
			// cannot fix. The bound itself is accepted.
			name: "a scheduled run dated exactly the clock-skew bound ahead",
			runs: []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessAhead(stalenessSkew)}},
		},
		{
			// A run dated more than a day ahead has not happened yet: the
			// check names the date, and the time the check read it against,
			// and fails closed rather than call the schedule alive on a date
			// it cannot trust.
			name: "a scheduled run dated past the clock-skew bound ahead",
			runs: []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessSkewBound()}},
			wantErr: []string{
				"runbook step 9", "future", stalenessSkewBound().Format(time.RFC3339),
				stalenessNow.Format(time.RFC3339),
			},
		},
		{
			name:    "an active workflow whose latest run is a month past the threshold",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(publish.GapThresholdDays + 26)}},
			wantErr: []string{"runbook step 9"},
		},
		{
			name:    "a workflow disabled for inactivity",
			state:   "disabled_inactivity",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr: []string{"runbook step 9", "disabled_inactivity"},
		},
		{
			name:    "a workflow disabled by hand",
			state:   "disabled_manually",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr: []string{"runbook step 9", "disabled_manually"},
		},
		{
			// A deleted workflow is one of the states the workflows API reports,
			// so the reason names it as the API spells it, as a disabled one's.
			name:    "a deleted workflow",
			state:   "deleted",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr: []string{"runbook step 9", "deleted"},
		},
		{
			name:    "a workflow disabled for a fork",
			state:   "disabled_fork",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr: []string{"runbook step 9", "disabled_fork"},
		},
		{
			// A state that is no state the workflows API reports is no state the
			// reason can name: it is told as unknown, and the value - a read's
			// leftovers, another program's output - reaches no line of the reason
			// (rule 3).
			name:    "a state word the workflows API does not know",
			state:   stalenessStateMarker,
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr: []string{"runbook step 9", "unknown state"},
			wantNot: []string{stalenessStateMarker},
		},
		{
			name:    "an upper-case state word the workflows API does not know",
			state:   strings.ToUpper(stalenessStateMarker),
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr: []string{"runbook step 9", "unknown state"},
			wantNot: []string{strings.ToUpper(stalenessStateMarker)},
		},
		{
			name:    "a state value with a space in it",
			state:   stalenessStateMarker + " " + stalenessStateMarker,
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr: []string{"runbook step 9", "unknown state"},
			wantNot: []string{stalenessStateMarker},
		},
		{
			name:    "a state value over two lines",
			state:   stalenessStateMarker + "\n" + stalenessStateMarker,
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr: []string{"runbook step 9", "unknown state"},
			wantNot: []string{stalenessStateMarker},
		},
		{
			// A read that gave nothing is no state: a run whose answer is an
			// empty file must be told so, not be told the state it read is no
			// active state.
			name:       "a state read that gave nothing",
			emptyState: true,
			runs:       []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr:    []string{"runbook step 9", "empty"},
			wantNot:    []string{"want active"},
		},
		{
			// Closed on the workflow file alone: a schedule trigger the check
			// does not find is no schedule it can call alive.
			name:              "a workflow file with no schedule trigger",
			noScheduleTrigger: true,
			runs:              []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			wantErr:           []string{"runbook step 9", "schedule"},
		},
		{
			// A failed run still counts: GitHub's failed-workflow notification
			// reports it, so the schedule is alive.
			name: "a failed scheduled run one day old",
			runs: []publish.WorkflowRun{{Event: "schedule", Conclusion: "failure", CreatedAt: stalenessDaysAgo(1)}},
		},
		{
			// A run still in progress counts too: the schedule ran, and its
			// conclusion is not known yet.
			name: "a scheduled run still in progress",
			runs: []publish.WorkflowRun{{Event: "schedule", Conclusion: "", CreatedAt: stalenessDaysAgo(1)}},
		},
		{
			// A dispatch is the maintainer's, never the schedule's: a newer one
			// does not keep a schedule that stopped running alive.
			name: "a dispatch run newer than an old scheduled run",
			runs: []publish.WorkflowRun{
				{Event: "workflow_dispatch", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)},
				{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(publish.GapThresholdDays + 12)},
			},
			wantErr: []string{"runbook step 9"},
		},
		{
			// A cancelled scheduled run is no counted run: a newer one does not
			// rescue the old one it never completed.
			name: "a cancelled scheduled run newer than an old one",
			runs: []publish.WorkflowRun{
				{Event: "schedule", Conclusion: "cancelled", CreatedAt: stalenessDaysAgo(1)},
				{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(publish.GapThresholdDays + 12)},
			},
			wantErr: []string{"runbook step 9"},
		},
		{
			// The latest counted run is the latest in time, whatever the order
			// the runs arrive in: an old run listed last is no failure.
			name: "the latest counted run comes last in the list",
			runs: []publish.WorkflowRun{
				{Event: "schedule", Conclusion: "failure", CreatedAt: stalenessDaysAgo(2)},
				{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(3)},
			},
		},
		{
			// No counted run at all: the commit that added the schedule trigger
			// dates the schedule, and one at the threshold is young enough.
			name:    "no counted run, the schedule commit at the threshold",
			runs:    []publish.WorkflowRun{{Event: "workflow_dispatch", Conclusion: "success", CreatedAt: stalenessDaysAgo(1)}},
			commits: []time.Time{stalenessAtThreshold()},
		},
		{
			name:    "no counted run, the schedule commit past the threshold",
			commits: []time.Time{stalenessPastThreshold()},
			wantErr: []string{"runbook step 9"},
		},
		{
			// The same clock-skew bound holds a schedule commit: one within a
			// day ahead dates the schedule, one further ahead fails closed.
			name:    "no counted run, the schedule commit dated exactly the clock-skew bound ahead",
			commits: []time.Time{stalenessAhead(stalenessSkew)},
		},
		{
			// The reason names the commit's date and the time the check read,
			// as the run's does.
			name:    "no counted run, the schedule commit dated past the clock-skew bound ahead",
			commits: []time.Time{stalenessSkewBound()},
			wantErr: []string{
				"runbook step 9", "future", stalenessSkewBound().Format(time.RFC3339),
				stalenessNow.Format(time.RFC3339),
			},
		},
		{
			// The oldest commit is the one that added the trigger: a later
			// commit that touched the line does not make the schedule younger,
			// in whatever order the dates arrive.
			name:    "no counted run, the oldest schedule commit past the threshold",
			commits: []time.Time{stalenessDaysAgo(1), stalenessDaysAgo(publish.GapThresholdDays + 22)},
			wantErr: []string{"runbook step 9"},
		},
		{
			name:    "no counted run, the oldest schedule commit young",
			commits: []time.Time{stalenessDaysAgo(publish.GapThresholdDays - 1), stalenessDaysAgo(2)},
		},
		{
			// A shallow clone or a renamed file finds no such commit: the check
			// fails closed rather than call a schedule of unknown age alive.
			name:    "no counted run and no schedule commit",
			wantErr: []string{"runbook step 9"},
		},
		{
			// A cancelled scheduled run is no counted run, so the schedule
			// commit is what dates the schedule.
			name:    "a cancelled scheduled run and a young schedule commit",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "cancelled", CreatedAt: stalenessDaysAgo(90)}},
			commits: []time.Time{stalenessDaysAgo(10)},
		},
		{
			name:    "a cancelled scheduled run and an old schedule commit",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "cancelled", CreatedAt: stalenessDaysAgo(90)}},
			commits: []time.Time{stalenessPastThreshold()},
			wantErr: []string{"runbook step 9"},
		},
		{
			// A shallow clone is no failure by itself: a counted run inside the
			// threshold dates the schedule, whatever the clone holds.
			name:    "a shallow clone with a counted run from a week ago",
			shallow: true,
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(7)}},
		},
		{
			// The runs decide, not the clone: a counted run past the threshold
			// is stale in a shallow clone as in any other.
			name:    "a shallow clone with a counted run past the threshold",
			shallow: true,
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessPastThreshold()}},
			wantErr: []string{"runbook step 9"},
		},
		{
			// With no counted run, a shallow clone may hold no commit that
			// added the schedule: the check fails closed and names the clone,
			// never a schedule of unknown age it calls alive.
			name:    "a shallow clone with no counted run",
			shallow: true,
			wantErr: []string{"runbook step 9", "shallow"},
		},
		{
			// A counted run decides alone: an old schedule commit with a run a
			// week ago keeps the schedule alive.
			name:    "a counted run younger than an old schedule commit",
			runs:    []publish.WorkflowRun{{Event: "schedule", Conclusion: "success", CreatedAt: stalenessDaysAgo(7)}},
			commits: []time.Time{stalenessPastThreshold()},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			state := tc.state
			switch {
			case tc.emptyState:
				state = ""
			case state == "":
				state = "active"
			}

			err := publish.CheckStaleness(publish.StalenessInput{
				WorkflowState:       state,
				HasScheduleTrigger:  !tc.noScheduleTrigger,
				Shallow:             tc.shallow,
				Runs:                tc.runs,
				ScheduleCommitDates: tc.commits,
				Now:                 stalenessNow,
			})

			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("CheckStaleness() = %v, want nil: the schedule is alive", err)
				}

				return
			}

			if err == nil {
				t.Fatalf("CheckStaleness() = nil, want an error holding %q: the schedule is stale (PRD #175 milestone 3, ADR 0040)", tc.wantErr)
			}

			for _, want := range tc.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("CheckStaleness() = %v, want an error holding %q", err, want)
				}
			}

			for _, not := range tc.wantNot {
				if strings.Contains(err.Error(), not) {
					t.Errorf("CheckStaleness() = %v, want no %q in it", err, not)
				}
			}
		})
	}
}

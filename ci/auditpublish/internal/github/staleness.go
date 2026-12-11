package github

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// ErrStalenessInput is an input of the staleness check that cannot be read
// as the check reads it: a file that is missing, over the cap or malformed, a
// state that is no one state word, a shallow-clone answer that is neither
// true nor false. The check fails closed on it: a schedule of unknown age is
// never called alive. Its text names the input, never the input's content.
var ErrStalenessInput = errors.New("staleness input unreadable")

// maxStalenessInput caps each file the staleness check reads but the state.
const maxStalenessInput = 8 << 20

// maxStateInput caps the state file: one word of at most maxStateWord
// characters and its newline fit well inside it.
const maxStateInput = 64

// maxStateWord is the longest state word the check reads: the workflows API
// spells a state in lower-case letters and underscores, as active or
// disabled_inactivity, far below it.
const maxStateWord = 40

// StalenessFiles are the files the staleness subcommand reads, each written by
// the caller's own gh or git (a process substitution's /dev/fd path does): the
// check holds no token and starts no program (PRD #175 milestone 3, ADR 0040,
// "The staleness check").
type StalenessFiles struct {
	// Workflow is scheduled-security-audit.yml as main holds it.
	Workflow string
	// State is the workflows API's state of that workflow: one word.
	State string
	// Runs is the workflow runs API's answer for that workflow's scheduled
	// runs, newest first. The skills ask for one page of per_page=100 on
	// purpose and follow no further page: only the newest counted run decides,
	// and at one scheduled run a month a page holds years of them.
	Runs string
	// Added is git log --format=%cI's committer dates of the commits that
	// added or removed the schedule: line, one per line, possibly none.
	Added string
	// Shallow is git rev-parse --is-shallow-repository's answer, exactly true
	// or false. A shallow clone may not hold the commit that added the
	// schedule, which the core weighs only when no counted run dates it.
	Shallow string
}

// ReadStaleness reads the staleness check's inputs and returns them as the
// core's StalenessInput, its Now left for the caller to set. Every refusal
// wraps ErrStalenessInput and names the input, never its content.
func ReadStaleness(f StalenessFiles) (publish.StalenessInput, error) {
	var in publish.StalenessInput

	shallow, err := readStalenessFile(f.Shallow, "the shallow-clone answer", maxStalenessInput)
	if err != nil {
		return in, err
	}

	switch strings.TrimSpace(string(shallow)) {
	case "true":
		in.Shallow = true
	case "false":
	default:
		return in, fmt.Errorf("staleness: the shallow-clone answer is neither true nor false: %w", ErrStalenessInput)
	}

	workflow, err := readStalenessFile(f.Workflow, "the workflow file", maxStalenessInput)
	if err != nil {
		return in, err
	}

	state, err := readStalenessFile(f.State, "the workflow's state (-state)", maxStateInput)
	if err != nil {
		return in, err
	}

	runs, err := readStalenessFile(f.Runs, "the workflow's runs", maxStalenessInput)
	if err != nil {
		return in, err
	}

	added, err := readStalenessFile(f.Added, "the schedule's commit dates", maxStalenessInput)
	if err != nil {
		return in, err
	}

	if in.WorkflowState, err = parseState(state); err != nil {
		return in, err
	}

	in.HasScheduleTrigger = HasScheduleTrigger(workflow)

	if in.Runs, err = parseWorkflowRuns(runs); err != nil {
		return in, err
	}

	if in.ScheduleCommitDates, err = parseCommitDates(added); err != nil {
		return in, err
	}

	return in, nil
}

// parseState reads the state file as one word of the workflows API's shape,
// ^[a-z_]{1,40}$, after one trailing newline is removed: the core names a
// state that is not active as it reads it, so the file is never passed
// through. An empty read is returned as "", which the core names as such;
// every other shape is refused, its content never echoed (rule 3).
func parseState(data []byte) (string, error) {
	word := strings.TrimSuffix(string(data), "\n")
	if word == "" {
		return "", nil
	}

	if len(word) > maxStateWord || strings.ContainsFunc(word, func(r rune) bool { return (r < 'a' || r > 'z') && r != '_' }) {
		return "", fmt.Errorf("staleness: the workflow's state (-state) is no one state word of the workflows API: %w", ErrStalenessInput)
	}

	return word, nil
}

// readStalenessFile reads path, capped at limit bytes: a file over the cap is
// refused, never truncated. A pipe is read too, since the caller's process
// substitution hands one.
func readStalenessFile(path, what string, limit int64) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("staleness: %s: no path: %w", what, ErrStalenessInput)
	}

	//nolint:gosec // G304: a path the maintainer's own command line names, read only, capped
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("staleness: %s: not readable: %w", what, ErrStalenessInput)
	}

	data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	closeErr := file.Close()

	if readErr != nil || closeErr != nil {
		return nil, fmt.Errorf("staleness: %s: not readable: %w", what, ErrStalenessInput)
	}

	if int64(len(data)) > limit {
		return nil, fmt.Errorf("staleness: %s: over the cap: %w", what, ErrStalenessInput)
	}

	return data, nil
}

// HasScheduleTrigger reports whether workflow, a workflow file, holds a
// schedule: key directly under its top-level on: block.
func HasScheduleTrigger(workflow []byte) bool {
	inOn := false
	indent := -1

	for raw := range strings.SplitSeq(string(workflow), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		text := strings.TrimLeft(line, " ")

		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}

		depth := len(line) - len(text)

		if depth == 0 {
			inOn = text == "on:"
			indent = -1

			continue
		}

		if !inOn {
			continue
		}

		if indent < 0 {
			indent = depth
		}

		if depth == indent && (text == "schedule:" || strings.HasPrefix(text, "schedule: ") || strings.HasPrefix(text, "schedule:#")) {
			return true
		}
	}

	return false
}

// workflowRuns is the part of the workflow runs API's answer the check reads.
type workflowRuns struct {
	WorkflowRuns *[]struct {
		Event      *string `json:"event"`
		Conclusion *string `json:"conclusion"`
		CreatedAt  *string `json:"created_at"`
	} `json:"workflow_runs"`
}

// parseWorkflowRuns reads the runs API's answer. A run without an event or a
// creation time, or with one that is not RFC 3339, refuses the whole answer:
// a run the check cannot date is no run it can count or skip.
func parseWorkflowRuns(data []byte) ([]publish.WorkflowRun, error) {
	var answer workflowRuns

	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&answer); err != nil || answer.WorkflowRuns == nil {
		return nil, fmt.Errorf("staleness: the workflow's runs are no runs listing: %w", ErrStalenessInput)
	}

	runs := make([]publish.WorkflowRun, 0, len(*answer.WorkflowRuns))

	for _, r := range *answer.WorkflowRuns {
		if r.Event == nil || r.CreatedAt == nil {
			return nil, fmt.Errorf("staleness: a run without its event or creation time: %w", ErrStalenessInput)
		}

		created, err := time.Parse(time.RFC3339, *r.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("staleness: a run's creation time is not RFC 3339: %w", ErrStalenessInput)
		}

		conclusion := ""
		if r.Conclusion != nil {
			conclusion = *r.Conclusion
		}

		runs = append(runs, publish.WorkflowRun{Event: *r.Event, Conclusion: conclusion, CreatedAt: created})
	}

	return runs, nil
}

// parseCommitDates reads one strict ISO 8601 committer date (git's %cI) per
// line; blank lines are skipped, and a line that is no such date refuses all.
func parseCommitDates(data []byte) ([]time.Time, error) {
	var dates []time.Time

	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		d, err := time.Parse(time.RFC3339, line)
		if err != nil {
			return nil, fmt.Errorf("staleness: a schedule commit date is not git's %%cI: %w", ErrStalenessInput)
		}

		dates = append(dates, d)
	}

	return dates, nil
}

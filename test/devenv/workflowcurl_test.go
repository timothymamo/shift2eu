// Pins the deadlines of the curls the workflows download with, and that their worst cases fit the step and the
// job that run them (issue #434's rule, extended by issue #795).
//
// A curl that waits for a stalled connection, or for a server that stops sending, has no deadline of its own,
// and --retry repeats a whole attempt: a call's worst case is --retry-max-time plus --max-time, because the last
// attempt may start just before the retry budget runs out and then take a full --max-time, as the budget
// comments of .github/workflows/vm-tools.yml state theirs. A run whose downloads stall past its step's or its
// job's timeout-minutes is killed there, and what it did is lost.
//
// The workflows are read as text, through the small part of YAML these checks need - a job under jobs: at two
// spaces, its keys at four, its step items at six, a step's keys at eight, a run: script's lines deeper still -
// because the module holds no YAML reader, its tests included, and a check of flags and budgets needs no more.
// Nothing here runs a shell or a curl, and nothing of it reaches the network.
package devenv_test

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	// ciWorkflow is the workflow whose lint-shell job installs the pinned shellcheck with a curl of its own.
	ciWorkflow = ".github/workflows/ci.yml"
	// auditWorkflow is the scheduled security audit (ADR 0040): it downloads its pinned tools, the audit's
	// sandbox packages and, in its publish job, the two tools it scans with.
	auditWorkflow = ".github/workflows/scheduled-security-audit.yml"
	// defaultJobMinutes is the timeout-minutes GitHub gives a job that names none: a budget counted for a job
	// has to fit that one too.
	defaultJobMinutes = 360
	// The indentation of a workflow's own shape: a job's key under jobs:, a job's keys, a step's item, a step's
	// keys. A run: script's lines are deeper than a step's keys.
	workflowJobIndent     = 2
	workflowJobKeyIndent  = 4
	workflowStepIndent    = 6
	workflowStepKeyIndent = 8
)

// workflowCurlFiles are the workflows whose downloads have deadlines: every workflow of the repository that
// downloads anything with curl (issue #434's rule, extended to the rest of them by issue #795).
var workflowCurlFiles = []string{tofuWorkflow, vmToolsWorkflow, ciWorkflow, auditWorkflow}

// workflowShellLoop opens a shell loop that can run a command more than once, and workflowShellLoopEnd closes
// one: a run: script is read line by line, so a curl inside a loop has to be counted once per pass.
var (
	workflowShellLoop    = regexp.MustCompile(`^(for|while|until)\s`)
	workflowShellLoopEnd = regexp.MustCompile(`^done\b`)
	// workflowJobKey is a job's key under jobs:, the name GitHub and needs: use.
	workflowJobKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// workflowCurlLoop is a shell loop that runs the curls of a job more than once: the loop's own line, which the
// job must still hold, and the passes it makes.
type workflowCurlLoop struct {
	workflow string
	job      string
	line     string
	repeat   int
}

// workflowCurlLoops declares the repeats of the loops that hold curls. A job whose curls now run inside a loop
// no declaration covers fails TestInfraWorkflowCurlBudgetsFitTheirTimeouts rather than being counted once, so a
// new loop cannot undercount a budget unseen; so does a declaration whose loop the job no longer holds.
var workflowCurlLoops = []workflowCurlLoop{
	// The three files of the signed SHA256SUMS, one pass per file.
	{workflow: tofuWorkflow, job: "verify-tofu-pins", line: `for f in "${sums}" "${sums}.sig" "${sums}.pem"; do`, repeat: 3},
	// cosign, gh and otelcol-contrib, one pass per architecture.
	{workflow: vmToolsWorkflow, job: "verify-pins", line: "for arch in amd64 arm64; do", repeat: 2},
}

// TestInfraWorkflowCurlBudgetsFitTheirTimeouts pins that the worst case of every curl a workflow makes fits the
// step and the job that run it: a step's own timeout-minutes when it names one, and the job's, GitHub's 360
// minutes when it names none. A curl inside a shell loop runs once per pass, so its worst case is counted that
// many times (issue #795: without this, a raised download budget silently overruns the job that owns it, as
// verify-pins did until PR #792 raised it by hand).
func TestInfraWorkflowCurlBudgetsFitTheirTimeouts(t *testing.T) {
	t.Parallel()

	for _, workflow := range workflowCurlFiles {
		t.Run(filepath.Base(workflow), func(t *testing.T) {
			t.Parallel()

			text := readRepoFile(t, workflow)
			if len(workflowCurlLines(text)) == 0 {
				t.Fatalf("%s holds no curl line, so its budgets are unchecked: its jobs download their assets with curl", workflow)
			}

			for _, problem := range workflowCurlBudgetProblems(workflow, text, workflowCurlLoops) {
				t.Error(problem)
			}
		})
	}
}

// workflowCurlSite is where in a workflow a line sits: the job and the step that hold it, with the
// timeout-minutes each names, and how many shell loops of its run: script the line is inside.
type workflowCurlSite struct {
	job         string
	jobLine     int
	jobMinutes  int // defaultJobMinutes when the job names none
	jobTimed    bool
	step        string
	stepLine    int
	stepMinutes int
	stepTimed   bool
	loops       int
}

// workflowCurlSites reads a workflow's jobs and steps by their indentation and returns the site of every line,
// by its number. A job's key sits under jobs: at two spaces, its own keys at four, a step's item at six and a
// step's keys at eight, so a script's lines are deeper than any of them and cannot read as a step or a job; a
// blank line and a comment change no structure. Only what these checks read is read: a job's and a step's
// timeout-minutes, the step a line belongs to, and the shell loops it is inside.
func workflowCurlSites(workflow string) map[int]workflowCurlSite {
	sites := make(map[int]workflowCurlSite)

	var (
		inJobs  bool
		inSteps bool
		site    workflowCurlSite
	)

	for i, line := range strings.Split(workflow, "\n") {
		text := strings.TrimSpace(line)
		indent := workflowIndentation(line)

		switch {
		case text == "", strings.HasPrefix(text, "#"):
			// A blank line and a comment hold nothing of the workflow's shape: the site around them stands.

		case site.step != "" && indent > workflowStepKeyIndent:
			// Deeper than a step's keys: a line of its run: script, which is where a curl sits. The loops are
			// counted here, so the site of a curl's own line already holds the loops that opened above it.
			switch {
			case workflowShellLoop.MatchString(text):
				site.loops++
			case workflowShellLoopEnd.MatchString(text) && site.loops > 0:
				site.loops--
			}

		case indent == 0:
			// The workflow's own keys: jobs: opens the part these checks read, and no other key does.
			inJobs = text == "jobs:"
			inSteps = false

		case !inJobs:
			// Above the jobs: nothing these checks read.

		case indent == workflowJobIndent:
			if job, ok := strings.CutSuffix(text, ":"); ok && workflowJobKey.MatchString(job) {
				site = workflowCurlSite{job: job, jobLine: i + 1, jobMinutes: defaultJobMinutes}
				inSteps = false
			}

		case site.job == "":
			// Under jobs:, above the first job: nothing these checks read.

		case indent == workflowJobKeyIndent:
			key, value, _ := strings.Cut(text, ":")
			switch strings.TrimSpace(key) {
			case "timeout-minutes":
				if minutes, ok := workflowPositiveInt(value); ok {
					site.jobMinutes, site.jobTimed = minutes, true
				}
			case "steps":
				inSteps = true
			}

		case indent == workflowStepIndent && inSteps:
			if item, ok := strings.CutPrefix(text, "- "); ok {
				site.step, site.stepLine = workflowStepName(item), i+1
				site.stepMinutes, site.stepTimed, site.loops = 0, false, 0
			}

		case indent == workflowStepKeyIndent && site.step != "":
			if key, value, ok := strings.Cut(text, ":"); ok && strings.TrimSpace(key) == "timeout-minutes" {
				if minutes, ok := workflowPositiveInt(value); ok {
					site.stepMinutes, site.stepTimed = minutes, true
				}
			}
		}

		sites[i+1] = site
	}

	return sites
}

// workflowStepName returns a step item's name, which its - name: writes, and "" for a step of an action, which
// writes none.
func workflowStepName(item string) string {
	if name, ok := strings.CutPrefix(strings.TrimSpace(item), "name:"); ok {
		return strings.TrimSpace(name)
	}

	return ""
}

// workflowPositiveInt reads a timeout-minutes value and reports whether it is a positive whole number of
// minutes.
func workflowPositiveInt(value string) (int, bool) {
	minutes, err := strconv.Atoi(strings.TrimSpace(value))

	return minutes, err == nil && minutes > 0
}

// workflowCurlFlagProblems returns one problem per flag a curl of the workflow lacks or sets wrongly, and
// nothing when each of its curls carries all five.
func workflowCurlFlagProblems(workflow, text string) []string {
	var problems []string

	for _, call := range workflowCurlLines(text) {
		problems = append(problems, workflowCurlCallFlagProblems(workflow, call)...)
	}

	return problems
}

// workflowCurlCallFlagProblems checks one curl's flags: --proto '=https' and --tlsv1.2, so a redirect cannot
// downgrade a download to http or to an older TLS, and --connect-timeout, --max-time and --retry-max-time, each
// a positive number of seconds, so a stalled download ends by curl's own error instead of holding the job until
// its timeout-minutes (issue #434; --retry-max-time by issue #795, without which --retry repeats for as long as
// the socket allows).
func workflowCurlCallFlagProblems(workflow string, call workflowCurl) []string {
	var problems []string

	where := fmt.Sprintf("%s:%d", workflow, call.line)
	args := strings.Fields(call.text)

	if value, ok := curlFlagValue(args, "--proto"); !ok {
		problems = append(problems, fmt.Sprintf("%s: curl holds no --proto '=https', so a redirect could downgrade the download to http: %s (issue #795)", where, call.text))
	} else if strings.Trim(value, `'"`) != "=https" {
		problems = append(problems, fmt.Sprintf("%s: curl sets --proto %q, want '=https', so a redirect could downgrade the download to http: %s (issue #795)", where, value, call.text))
	}

	if !slices.Contains(args, "--tlsv1.2") {
		problems = append(problems, fmt.Sprintf("%s: curl holds no --tlsv1.2, so its download would accept a server that falls back to an older TLS: %s (issue #795)", where, call.text))
	}

	for _, flag := range []string{"--connect-timeout", "--max-time", "--retry-max-time"} {
		value, ok := curlFlagValue(args, flag)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: curl holds no %s, so a download that stalls would hold the job, and the pull request waiting on it, with no deadline (issue #434): %s", where, flag, call.text))

			continue
		}

		if seconds, err := strconv.Atoi(value); err != nil || seconds <= 0 {
			problems = append(problems, fmt.Sprintf("%s: curl sets %s %q, want a positive number of seconds: %s", where, flag, value, call.text))
		}
	}

	return problems
}

// workflowCurlWorstCase returns the longest one call of a curl can run before it gives up on its own: --max-time
// plus --retry-max-time, because the last attempt may start just before the retry budget runs out and then take
// a full --max-time, as .github/workflows/vm-tools.yml states its own budgets. --connect-timeout is not added:
// it bounds one connection attempt, which --max-time bounds as part of the whole transfer.
func workflowCurlWorstCase(call workflowCurl) (int, bool) {
	worst := 0

	for _, flag := range []string{"--max-time", "--retry-max-time"} {
		value, ok := curlFlagValue(strings.Fields(call.text), flag)
		if !ok {
			return 0, false
		}

		seconds, err := strconv.Atoi(value)
		if err != nil || seconds <= 0 {
			return 0, false
		}

		worst += seconds
	}

	return worst, true
}

// workflowCurlBudgetProblems returns one problem per curl whose worst case does not fit the step or the job that
// runs it, per loop no declared repeat covers, and per declaration whose loop its job no longer holds; nothing
// when every budget fits. The sums are per step and per job, strictly below the timeout: a step's timeout that
// fires ends the job and skips every step after it, so a budget that reaches it is a budget that has already
// failed.
func workflowCurlBudgetProblems(workflow, text string, loops []workflowCurlLoop) []string {
	var problems []string

	sites := workflowCurlSites(text)
	lines := strings.Split(text, "\n")

	repeats := make(map[string]workflowCurlLoop)

	for _, loop := range loops {
		if loop.workflow != workflow {
			continue
		}

		repeats[loop.job] = loop

		if !workflowJobHolds(lines, sites, loop.job, loop.line) {
			problems = append(problems, fmt.Sprintf("%s: job %s no longer holds the line %q its repeat of %d is declared for in workflowCurlLoops, so the budget below counts passes the job does not make: declare the loop the job runs now (issue #795)",
				workflow, loop.job, loop.line, loop.repeat))
		}
	}

	type stepKey struct {
		job  string
		line int
	}

	var (
		stepOrder []stepKey
		stepSum   = make(map[stepKey]int)
		stepSite  = make(map[stepKey]workflowCurlSite)
		jobOrder  []string
		jobSum    = make(map[string]int)
		jobSite   = make(map[string]workflowCurlSite)
	)

	for _, call := range workflowCurlLines(text) {
		site, ok := sites[call.line]
		if !ok || site.job == "" {
			problems = append(problems, fmt.Sprintf("%s:%d: this curl sits outside every job these checks read, so nothing counts its budget: %s",
				workflow, call.line, call.text))

			continue
		}

		passes := 1

		if site.loops > 0 {
			loop, declared := repeats[site.job]
			if !declared {
				problems = append(problems, fmt.Sprintf("%s:%d: job %s runs this curl inside a shell loop and workflowCurlLoops declares no repeat for that job, so the budget would count one pass of a loop that makes more: declare the loop's repeat (issue #795): %s",
					workflow, call.line, site.job, call.text))

				continue
			}

			passes = loop.repeat
		}

		worst, ok := workflowCurlWorstCase(call)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s:%d: this curl's --max-time and --retry-max-time are not both a positive number of seconds, so its worst case cannot be counted (issue #795): %s",
				workflow, call.line, call.text))

			continue
		}

		if _, counted := jobSum[site.job]; !counted {
			jobOrder = append(jobOrder, site.job)
			jobSite[site.job] = site
		}

		jobSum[site.job] += worst * passes

		if site.stepLine == 0 {
			continue
		}

		key := stepKey{job: site.job, line: site.stepLine}
		if _, counted := stepSum[key]; !counted {
			stepOrder = append(stepOrder, key)
			stepSite[key] = site
		}

		stepSum[key] += worst * passes
	}

	for _, key := range stepOrder {
		site := stepSite[key]
		if !site.stepTimed {
			continue
		}

		limit := site.stepMinutes * 60
		if sum := stepSum[key]; sum >= limit {
			problems = append(problems, fmt.Sprintf("%s: job %s, step %q: its curls' worst cases add up to %d s (--max-time plus --retry-max-time, times the passes of the loops they run in), not below its timeout-minutes of %d, %d s: a download that stalls would outlast the step, whose timeout ends the job and skips every step after it (issue #795)",
				workflow, key.job, site.step, sum, site.stepMinutes, limit))
		}
	}

	for _, job := range jobOrder {
		site := jobSite[job]
		limit := site.jobMinutes * 60

		if sum := jobSum[job]; sum >= limit {
			ceiling := "its timeout-minutes"
			if !site.jobTimed {
				ceiling = "the timeout-minutes GitHub gives a job that names none"
			}

			problems = append(problems, fmt.Sprintf("%s: job %s: its curls' worst cases add up to %d s (--max-time plus --retry-max-time, times the passes of the loops they run in), not below %s of %d minutes, %d s: a download that stalls would run into the job's timeout and lose what the job did (issue #795)",
				workflow, job, sum, ceiling, site.jobMinutes, limit))
		}
	}

	return problems
}

// workflowJobHolds reports whether the job still holds the line a loop's repeat is declared for: a loop edited
// in the job fails the budget test rather than being counted with a repeat that belongs to another loop.
func workflowJobHolds(lines []string, sites map[int]workflowCurlSite, job, loopLine string) bool {
	for i, line := range lines {
		if site, ok := sites[i+1]; ok && site.job == job && strings.TrimSpace(line) == loopLine {
			return true
		}
	}

	return false
}

// TestWorkflowCurlChecksBite pins the checks the two tests above run, on workflow texts small enough to see what
// each case changes: a curl missing one flag, a step or job whose budget its curl overruns, a loop's repeat that
// turns a budget that fits into one that does not, a loop with no declared repeat, and a declaration whose loop
// its job no longer holds. Each case must report the fault it is about, and the workflow that holds every flag
// and fits both of its budgets must report nothing.
func TestWorkflowCurlChecksBite(t *testing.T) {
	t.Parallel()

	const (
		curl = `curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --connect-timeout 20 --max-time 100 --retry-max-time 100 -o "${RUNNER_TEMP}/tool" "https://example.com/tool"`
		loop = "for arch in amd64 arm64; do"
	)

	declared := []workflowCurlLoop{{workflow: "test.yml", job: "build", line: loop, repeat: 2}}

	tests := []struct {
		name        string
		workflow    string
		loops       []workflowCurlLoop
		flagCheck   bool
		budgetCheck bool
		want        []string
	}{
		{
			name:        "every flag and both budgets fit",
			workflow:    workflowCurlFixture("10", "5", curl),
			flagCheck:   true,
			budgetCheck: true,
		},
		{
			name:      "no retry-max-time",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, " --retry-max-time 100", "", 1)),
			flagCheck: true,
			want:      []string{"--retry-max-time"},
		},
		{
			name:      "no proto",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, "--proto '=https' ", "", 1)),
			flagCheck: true,
			want:      []string{"--proto"},
		},
		{
			name:      "proto allows http",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, "--proto '=https'", "--proto '=http,https'", 1)),
			flagCheck: true,
			want:      []string{"want '=https'"},
		},
		{
			name:      "no tlsv1.2",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, " --tlsv1.2", "", 1)),
			flagCheck: true,
			want:      []string{"--tlsv1.2"},
		},
		{
			name:      "max-time is not a number of seconds",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, "--max-time 100", "--max-time soon", 1)),
			flagCheck: true,
			want:      []string{"positive number of seconds"},
		},
		{
			name:        "step budget overrun",
			workflow:    workflowCurlFixture("10", "3", curl),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "200", "180"},
		},
		{
			name:        "job budget overrun",
			workflow:    workflowCurlFixture("3", "", curl),
			budgetCheck: true,
			want:        []string{"job build", "200", "180"},
		},
		{
			name:        "loop repeat makes the budget overrun",
			workflow:    workflowCurlFixture("10", "5", loop, curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "400", "300"},
		},
		{
			name:        "loop repeat not declared",
			workflow:    workflowCurlFixture("10", "30", loop, curl, "done"),
			budgetCheck: true,
			want:        []string{"no repeat for that job"},
		},
		{
			name:        "declaration whose loop the job no longer holds",
			workflow:    workflowCurlFixture("10", "5", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{"no longer holds the line"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var problems []string

			if tc.flagCheck {
				problems = append(problems, workflowCurlFlagProblems("test.yml", tc.workflow)...)
			}

			if tc.budgetCheck {
				problems = append(problems, workflowCurlBudgetProblems("test.yml", tc.workflow, tc.loops)...)
			}

			if len(tc.want) == 0 {
				for _, problem := range problems {
					t.Errorf("%s reports on a workflow that holds no fault: %s", tc.name, problem)
				}
			}

			for _, want := range tc.want {
				if !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, want) }) {
					t.Errorf("%s: no problem it reports holds %q, so the check misses the fault this case is about: %q", tc.name, want, problems)
				}
			}
		})
	}
}

// workflowCurlFixture builds a workflow of one job and one step, for the bite cases: the job's
// timeout-minutes when jobMinutes is not empty, the step's when stepMinutes is not, and the lines of the step's
// run: script. The shape is the one the repository's workflows write, so the bite cases drive the same readers
// the real workflows do.
func workflowCurlFixture(jobMinutes, stepMinutes string, script ...string) string {
	var fixture strings.Builder

	fixture.WriteString("jobs:\n  build:\n    name: Build\n    runs-on: ubuntu-latest\n")

	if jobMinutes != "" {
		fmt.Fprintf(&fixture, "    timeout-minutes: %s\n", jobMinutes)
	}

	fixture.WriteString("    steps:\n      - name: Download the tool\n")

	if stepMinutes != "" {
		fmt.Fprintf(&fixture, "        timeout-minutes: %s\n", stepMinutes)
	}

	fixture.WriteString("        run: |\n          set -euo pipefail\n")

	for _, line := range script {
		fixture.WriteString("          " + line + "\n")
	}

	return fixture.String()
}

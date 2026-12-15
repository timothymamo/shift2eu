// Holds .github/workflows/make381.yml to its shape (issue #1009): the make 3.81
// job moves out of ci.yml, behind a decide job on ubuntu-latest that requests
// no macOS runner when nothing touched a make path (a Makefile or GNUmakefile
// in any case, a *.mk file anywhere, mk/, test/devenv/, dev/, infra/tofu.yaml,
// infra/site/, go.mod or this workflow itself), and runs weekly besides. ci.yml
// keeps no schedule trigger and no macOS job.
package architecture_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// make381WorkflowPath is the workflow that runs the make 3.81 job.
const make381WorkflowPath = ".github/workflows/make381.yml"

// make381JobName is the exact name of the macOS job, unchanged from ci.yml: it
// is what the check reported and what the maintainer reads.
const make381JobName = "Makefile tests under make 3.81"

// make381IfOutputExpr reads the decide job's output name from the macOS job's
// if:.
var make381IfOutputExpr = regexp.MustCompile(`needs\.([A-Za-z_][A-Za-z0-9_-]*)\.outputs\.([A-Za-z_][A-Za-z0-9_-]*)`)

// make381OutputValueExpr matches the one value a decide job output may hold:
// the expression reading the decide step's own output, with that key.
var make381OutputValueExpr = regexp.MustCompile(`^\$\{\{ steps\.([A-Za-z_][A-Za-z0-9_-]*)\.outputs\.([A-Za-z_][A-Za-z0-9_-]*) \}\}$`)

// readMake381 reads .github/workflows/make381.yml, failing clearly when the
// workflow does not exist yet.
func readMake381(t *testing.T) []byte {
	t.Helper()

	path := filepath.Join(repositoryRoot(t), filepath.FromSlash(make381WorkflowPath))

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (issue #1009 moves the make 3.81 job into this workflow)", make381WorkflowPath, err)
	}

	return data
}

// ciJobIDsWithName returns the ids, sorted, of the jobs of a workflow whose
// name: is exactly name.
func ciJobIDsWithName(jobs map[string][]ciLine, name string) []string {
	var ids []string

	for _, id := range jobIDs(jobs) {
		if ciJobName(jobs[id]) == name {
			ids = append(ids, id)
		}
	}

	return ids
}

// isMacOSRunner reports whether runs-on: names a macOS runner.
func isMacOSRunner(runsOn string) bool {
	value := strings.ToLower(unquoteYAMLScalar(strings.TrimSpace(runsOn)))

	return strings.HasPrefix(value, "macos")
}

// ciScriptText joins a run: script's lines for the structural assertions and
// for running the decide script.
func ciScriptText(script []ciLine) string {
	lines := make([]string, 0, len(script))
	for _, l := range script {
		lines = append(lines, l.text)
	}

	return strings.Join(lines, "\n")
}

// TestMake381WorkflowShape pins issue #1009's make381.yml: the macOS job keeps
// its exact name, runs on macos-26 only behind a decide job, and its job-level
// if: reads that job's output. The decide job runs on ubuntu-latest, checks out
// without persisted credentials, names every make path of the decide script (a
// Makefile or GNUmakefile in any case, a *.mk file anywhere, mk/, test/devenv/,
// dev/, infra/tofu.yaml, infra/site/, go.mod and make381.yml itself), handles
// pull_request and push, and runs on any other event. The workflow grants
// contents: read alone, triggers on pull_request, push to main and one weekly
// schedule cron, and has no job that widens the permissions.
func TestMake381WorkflowShape(t *testing.T) {
	t.Parallel()

	doc := readMake381(t)

	jobs, err := workflowJobs(string(doc))
	if err != nil {
		t.Fatalf("read %s: %v", make381WorkflowPath, err)
	}

	macIDs := ciJobIDsWithName(jobs, make381JobName)
	if len(macIDs) != 1 {
		t.Fatalf("%s holds %d job(s) named %q, want exactly one; jobs: %s",
			make381WorkflowPath, len(macIDs), make381JobName, strings.Join(jobIDs(jobs), ", "))
	}

	macJob := jobs[macIDs[0]]

	// Both the macOS and the decide job are read as closed schemas: a key of
	// their own could move the runner, skip the job or change its result
	// without this test seeing it.
	wantKeys(t, "the "+macIDs[0]+" job of "+make381WorkflowPath, macJob, "name", "needs", "if", "runs-on", "timeout-minutes", "steps")

	if num, got, ok := ciScalar(macJob, "runs-on"); !ok {
		t.Errorf("the %q job holds no runs-on:, want macos-26", make381JobName)
	} else if got != "macos-26" {
		t.Errorf("line %d: the %q job runs on %q, want macos-26: macOS /usr/bin/make is GNU Make 3.81", num, make381JobName, got)
	}

	needs, hasNeeds, err := jobNeeds(macJob)
	if err != nil {
		t.Fatalf("read the %q job's needs: %v", make381JobName, err)
	}

	if !hasNeeds || len(needs) != 1 {
		t.Fatalf("the %q job has needs: %v (set %t), want exactly one job id: the decide job that gates the macOS runner",
			make381JobName, needs, hasNeeds)
	}

	decideID := needs[0]

	decideJob, ok := jobs[decideID]
	if !ok {
		t.Fatalf("%s's %q job needs %q, which is no job of the workflow; jobs: %s",
			make381WorkflowPath, make381JobName, decideID, strings.Join(jobIDs(jobs), ", "))
	}

	wantKeys(t, "the "+decideID+" job of "+make381WorkflowPath, decideJob, "name", "runs-on", "timeout-minutes", "outputs", "steps")

	_, ifLine, ok := ciScalar(macJob, "if")
	if !ok {
		t.Errorf("the %q job holds no job-level if:, want one reading needs.%s.outputs", make381JobName, decideID)
	}

	match := make381IfOutputExpr.FindStringSubmatch(ifLine)
	if match == nil {
		t.Errorf("the %q job's if: is %q, want it to read needs.%s.outputs.<output>", make381JobName, ifLine, decideID)
	} else {
		if match[1] != decideID {
			t.Errorf("the %q job's if: reads needs.%s.outputs.%s, want needs.%s.outputs: it gates on its own decide job",
				make381JobName, match[1], match[2], decideID)
		}

		gotIf := stripGitHubExpression(ifLine)
		wantIf := fmt.Sprintf("needs.%s.outputs.%s == 'true'", decideID, match[2])
		if gotIf != wantIf {
			t.Errorf("the %q job's if: is %q, want exactly %q: the macOS job runs only when the decide job's output is true", make381JobName, ifLine, wantIf)
		}
	}

	problems, err := make381DecideOutputProblems(doc)
	if err != nil {
		t.Errorf("%s: %v", make381WorkflowPath, err)
	} else {
		for _, problem := range problems {
			t.Error(problem)
		}
	}

	if num, got, ok := ciScalar(decideJob, "runs-on"); !ok {
		t.Errorf("the %s job holds no runs-on:, want ubuntu-latest: the decision never runs on macOS", decideID)
	} else if isMacOSRunner(got) {
		t.Errorf("line %d: the %s job runs on %q, a macOS runner: the decision must run on ubuntu-latest", num, decideID, got)
	} else if got != "ubuntu-latest" {
		t.Errorf("line %d: the %s job runs on %q, want ubuntu-latest", num, decideID, got)
	}

	decideItems := ciStepsOf(t, "the "+decideID+" job of "+make381WorkflowPath, decideJob)

	checkouts := 0
	decideScripts := 0

	scriptText := ""

	for _, item := range decideItems {
		keys, err := ciKeys(item.lines)
		if err != nil {
			t.Errorf("line %d: the %s job's step of %s: %v", item.num, decideID, make381WorkflowPath, err)

			continue
		}

		// Neither a skipped step nor an excused one may hide a change from
		// the decide job, or excuse a failed decision.
		for _, key := range keys {
			if key.name == "continue-on-error" || key.name == "if" {
				t.Errorf("line %d: a step of the %s job holds %q, want no step skipped or excused: the decide job must always decide",
					key.num, decideID, key.name)
			}
		}

		_, uses, ok := ciScalar(item.lines, "uses")
		if ok && strings.HasPrefix(uses, "actions/checkout@") {
			checkouts++

			with, ok := ciBlock(item.lines, "with")
			if !ok {
				t.Errorf("line %d: the %s job's checkout holds no with: block, want persist-credentials: false", item.num, decideID)

				continue
			}

			if num, got, ok := ciScalar(with, "persist-credentials"); !ok {
				t.Errorf("line %d: the %s job's checkout sets no persist-credentials, want false", item.num, decideID)
			} else if got != "false" {
				t.Errorf("line %d: the %s job's checkout sets persist-credentials: %s, want false", num, decideID, got)
			}
		}

		script, ok, err := ciRunScript(item.lines)
		if err != nil {
			t.Errorf("line %d: the %s job's run: step: %v", item.num, decideID, err)

			continue
		}

		if !ok {
			continue
		}

		text := ciScriptText(script)
		if strings.Contains(text, "GITHUB_EVENT_NAME") {
			decideScripts++
			scriptText = text
		}
	}

	if checkouts == 0 {
		t.Errorf("the %s job holds no actions/checkout step, so it reads neither the event file nor the git history", decideID)
	}

	if decideScripts != 1 {
		t.Fatalf("the %s job holds %d run: step(s) reading GITHUB_EVENT_NAME, want exactly one decide script", decideID, decideScripts)
	}

	// The decide script names every path class of issue #1009's path set: a
	// Makefile or GNUmakefile in any case, a *.mk file anywhere, and the
	// directories and files below. A missing name is reported here; the
	// behavioural tests in make381_test.go pin each path matches.
	lowerScript := strings.ToLower(scriptText)

	for _, want := range []string{
		"makefile",
		"gnumakefile",
		".mk",
		"mk/",
		"test/devenv/",
		"dev/",
		"infra/tofu.yaml",
		"infra/site/",
		"go.mod",
		".github/workflows/make381.yml",
	} {
		if !strings.Contains(lowerScript, want) {
			t.Errorf("the %s job's run script does not name %q: it decides whether the change touches the make paths (issue #1009)", decideID, want)
		}
	}

	for _, want := range []string{"pull_request", "push"} {
		if !strings.Contains(scriptText, want) {
			t.Errorf("the %s job's run script does not handle %q: it must decide for a pull request, a push to main, and run on any other event", decideID, want)
		}
	}

	// "runs on any other event": run the decide script itself for another
	// event. It must succeed and write the output the macOS job's if: reads.
	if match != nil {
		output := runDecideScriptForEvent(t, scriptText, "workflow_dispatch")
		if want := match[2] + "=true"; !slices.Contains(strings.Split(strings.TrimSpace(output), "\n"), want) {
			t.Errorf("the %s job's decide script for event workflow_dispatch wrote %q, want a line %q: any other event runs the make 3.81 job",
				decideID, output, want)
		}
	}

	// The workflow's permissions are contents: read alone, and no job widens
	// them.
	topLines, err := ciLines(string(doc))
	if err != nil {
		t.Fatalf("read %s: %v", make381WorkflowPath, err)
	}

	wantKeys(t, "top level of "+make381WorkflowPath, topLines, "name", "on", "permissions", "concurrency", "jobs")

	permissions, ok := ciKeyBlock(topLines, "permissions")
	if !ok {
		t.Errorf("%s holds no top-level permissions:, want contents: read", make381WorkflowPath)
	} else {
		wantExactLines(t, "permissions: block of "+make381WorkflowPath, permissions, []string{"contents: read"})
	}

	for _, id := range jobIDs(jobs) {
		block := jobs[id]

		if _, value, ok := ciScalar(block, "permissions"); ok {
			if value != "{}" {
				t.Errorf("the %s job sets permissions: %s, want no job-level permissions: the workflow grants contents: read only", id, value)
			}

			continue
		}

		if jobPermissions, ok := ciKeyBlock(block, "permissions"); ok {
			wantExactLines(t, "permissions: block of the "+id+" job", jobPermissions, []string{"contents: read"})
		}
	}

	// Triggers: pull_request, push to main, and exactly one weekly schedule
	// cron with the day-of-week field set.
	onBlock, ok := ciKeyBlock(topLines, "on")
	if !ok {
		t.Fatalf("%s holds no top-level on: block", make381WorkflowPath)
	}

	wantKeys(t, "on: block of "+make381WorkflowPath, onBlock, "pull_request", "push", "schedule")

	pushBlock, ok := ciKeyBlock(onBlock, "push")
	if !ok {
		t.Fatalf("%s's on: block holds no push:", make381WorkflowPath)
	}

	branches := ciList(t, make381WorkflowPath+"'s on: push: branches", pushBlock, "branches")
	if !slices.Equal(branches, []string{"main"}) {
		t.Errorf("%s's on: push: branches is %v, want [main]: a push to main re-checks the 3.81 job", make381WorkflowPath, branches)
	}

	crons, err := scheduleCrons(doc)
	if err != nil {
		t.Fatalf("%s's schedule trigger: %v (want one weekly cron)", make381WorkflowPath, err)
	}

	if len(crons) != 1 {
		t.Fatalf("%s holds %d schedule crons (%v), want exactly one (weekly)", make381WorkflowPath, len(crons), crons)
	}

	fields := strings.Fields(crons[0])
	if len(fields) != 5 {
		t.Errorf("%s's cron %q has %d fields, want 5 (minute hour day-of-month month day-of-week)", make381WorkflowPath, crons[0], len(fields))
	} else {
		if fields[2] != "*" {
			t.Errorf("%s's cron %q sets day-of-month to %q, want *: the schedule runs weekly on a day of the week", make381WorkflowPath, crons[0], fields[2])
		}

		if fields[4] == "*" || fields[4] == "?" || fields[4] == "" {
			t.Errorf("%s's cron %q has day-of-week %q, want it set so the schedule runs weekly", make381WorkflowPath, crons[0], fields[4])
		}
	}
}

// make381DecideOutputProblems returns every way doc's decide job fails to wire
// its make output to the step that decides it (issue #1009's audit finding):
// the outputs: block holds exactly the one key the macOS job's if: reads, and
// its value, quotes stripped, is exactly ${{ steps.<id>.outputs.<key> }} with
// the same key and with <id> the id: of the one step whose run: script reads
// GITHUB_EVENT_NAME; and that step holds only the keys it has today: name,
// id, env and run, each exactly once. It returns an error when doc's macOS
// job, its needs: or its if: cannot be read.
func make381DecideOutputProblems(doc []byte) ([]string, error) {
	jobs, err := workflowJobs(string(doc))
	if err != nil {
		return nil, err
	}

	macIDs := ciJobIDsWithName(jobs, make381JobName)
	if len(macIDs) != 1 {
		return nil, fmt.Errorf("%s holds %d job(s) named %q, want exactly one", make381WorkflowPath, len(macIDs), make381JobName)
	}

	macJob := jobs[macIDs[0]]

	needs, hasNeeds, err := jobNeeds(macJob)
	if err != nil {
		return nil, fmt.Errorf("read the %q job's needs: %w", make381JobName, err)
	}

	if !hasNeeds || len(needs) != 1 {
		return nil, fmt.Errorf("the %q job has needs: %v (set %t), want exactly one job id", make381JobName, needs, hasNeeds)
	}

	decideID := needs[0]

	decideJob, ok := jobs[decideID]
	if !ok {
		return nil, fmt.Errorf("the %q job needs %q, which is no job of the workflow", make381JobName, decideID)
	}

	_, ifLine, ok := ciScalar(macJob, "if")
	if !ok {
		return nil, fmt.Errorf("the %q job holds no if: key", make381JobName)
	}

	match := make381IfOutputExpr.FindStringSubmatch(ifLine)
	if match == nil || match[1] != decideID {
		return nil, fmt.Errorf("the %q job's if: is %q, want it to read needs.%s.outputs.<output>", make381JobName, ifLine, decideID)
	}

	outName := match[2]

	var problems []string

	// The decide step: the one run: script reading GITHUB_EVENT_NAME.
	var decideSteps []ciItem

	if steps, ok := ciKeyBlock(decideJob, "steps"); !ok {
		problems = append(problems, fmt.Sprintf("the %s job holds no steps: list, want the decide step", decideID))
	} else if items, err := ciItems(steps); err != nil {
		return nil, fmt.Errorf("read the steps of the %s job: %w", decideID, err)
	} else {
		for _, item := range items {
			script, ok, err := ciRunScript(item.lines)
			if err != nil {
				return nil, fmt.Errorf("line %d: the %s job's run: step: %w", item.num, decideID, err)
			}

			if ok && strings.Contains(ciScriptText(script), "GITHUB_EVENT_NAME") {
				decideSteps = append(decideSteps, item)
			}
		}
	}

	if len(decideSteps) != 1 {
		problems = append(problems, fmt.Sprintf("the %s job holds %d run: step(s) reading GITHUB_EVENT_NAME, want exactly one decide step", decideID, len(decideSteps)))
	}

	stepID := ""

	if len(decideSteps) == 1 {
		step := decideSteps[0]

		if num, raw, ok := ciScalar(step.lines, "id"); !ok {
			problems = append(problems, fmt.Sprintf("line %d: the %s job's decide step holds no id:, want the id: the outputs: value reads", step.num, decideID))
		} else if id := unquoteYAMLScalar(strings.TrimSpace(raw)); id == "" {
			problems = append(problems, fmt.Sprintf("line %d: the %s job's decide step sets id: to %q, want a step id the outputs: value reads", num, decideID, id))
		} else {
			stepID = id
		}

		keys, err := ciKeys(step.lines)
		if err != nil {
			problems = append(problems, fmt.Sprintf("the %s job's decide step: %v", decideID, err))
		} else {
			wantStepKeys := []string{"name", "id", "env", "run"}

			counts := make(map[string]int, len(keys))
			lastLine := make(map[string]int, len(keys))
			names := make([]string, 0, len(keys))

			for _, key := range keys {
				if counts[key.name] == 0 {
					names = append(names, key.name)
				}

				counts[key.name]++
				lastLine[key.name] = key.num

				if !slices.Contains(wantStepKeys, key.name) {
					problems = append(problems, fmt.Sprintf("line %d: the %s job's decide step holds the key %q, want only %s", key.num, decideID, key.name, strings.Join(wantStepKeys, ", ")))
				}
			}

			for _, name := range names {
				if counts[name] > 1 {
					problems = append(problems, fmt.Sprintf("line %d: the %s job's decide step holds the key %q %d times, want it once", lastLine[name], decideID, name, counts[name]))
				}
			}

			for _, name := range wantStepKeys {
				if counts[name] == 0 {
					problems = append(problems, fmt.Sprintf("the %s job's decide step holds no %q key, want exactly %s", decideID, name, strings.Join(wantStepKeys, ", ")))
				}
			}
		}
	}

	outputs, ok := ciKeyBlock(decideJob, "outputs")
	if !ok {
		problems = append(problems, fmt.Sprintf("the %s job holds no outputs: block, want exactly the one key %q its if: reads", decideID, outName))

		return problems, nil
	}

	keys, err := ciKeys(outputs)
	if err != nil {
		return nil, fmt.Errorf("read the %s job's outputs: %w", decideID, err)
	}

	if len(keys) != 1 {
		names := make([]string, 0, len(keys))
		for _, key := range keys {
			names = append(names, key.name)
		}

		problems = append(problems, fmt.Sprintf("the %s job's outputs: holds %d keys (%s), want exactly the one key %q its if: reads", decideID, len(keys), strings.Join(names, ", "), outName))
	} else if keys[0].name != outName {
		problems = append(problems, fmt.Sprintf("line %d: the %s job's outputs: holds %q, want exactly %q, which the %q job's if: reads", keys[0].num, decideID, keys[0].name, outName, make381JobName))
	}

	num, rawValue, ok := ciScalar(outputs, outName)
	if !ok {
		problems = append(problems, fmt.Sprintf("the %s job's outputs: holds no %q, which the %q job's if: reads", decideID, outName, make381JobName))

		return problems, nil
	}

	value := unquoteYAMLScalar(strings.TrimSpace(rawValue))

	expr := make381OutputValueExpr.FindStringSubmatch(value)
	if expr == nil {
		problems = append(problems, fmt.Sprintf("line %d: the %s job's outputs: %s is %q, want exactly ${{ steps.<id>.outputs.<key> }}: the macOS job's if: must read the decide step's own output", num, decideID, outName, value))

		return problems, nil
	}

	if expr[2] != outName {
		problems = append(problems, fmt.Sprintf("line %d: the %s job's outputs: %s is %q, want steps.<id>.outputs.%s (same key): the macOS job's if: reads %s", num, decideID, outName, value, outName, outName))
	}

	if stepID != "" && expr[1] != stepID {
		problems = append(problems, fmt.Sprintf("line %d: the %s job's outputs: %s reads step %q, want the decide step's id %q: the output must come from the step whose run script reads GITHUB_EVENT_NAME", num, decideID, outName, expr[1], stepID))
	}

	return problems, nil
}

// TestMake381DecideOutputProblemsBite mutates make381.yml to show that
// make381DecideOutputProblems rejects each way the decide job's output wiring
// could lie: a second output, a constant value, an output reading another
// step or key, a renamed decide step id, an extra key on the decide step, a
// missing step id, a second decide step, a missing env key, an output key the
// macOS job's if: does not read, and a duplicated step key. It also checks that
// a quoted exact value is accepted, because quotes are stripped before the
// comparison.
func TestMake381DecideOutputProblemsBite(t *testing.T) {
	t.Parallel()

	doc := string(readMake381(t))

	for _, tc := range []struct {
		name        string
		old         string
		replacement string
		wantProblem string
	}{
		{
			name:        "an extra outputs key",
			old:         "    outputs:\n      make: ${{ steps.changes.outputs.make }}\n",
			replacement: "    outputs:\n      make: ${{ steps.changes.outputs.make }}\n      other: ${{ steps.changes.outputs.make }}\n",
			wantProblem: "want exactly the one key",
		},
		{
			name:        "a constant output value",
			old:         "      make: ${{ steps.changes.outputs.make }}\n",
			replacement: "      make: ${{ 'false' }}\n",
			wantProblem: "want exactly ${{ steps.<id>.outputs.<key> }}",
		},
		{
			name:        "an output reading another step",
			old:         "      make: ${{ steps.changes.outputs.make }}\n",
			replacement: "      make: ${{ steps.other.outputs.make }}\n",
			wantProblem: "the decide step's id",
		},
		{
			name:        "an output reading another key",
			old:         "      make: ${{ steps.changes.outputs.make }}\n",
			replacement: "      make: ${{ steps.changes.outputs.other }}\n",
			wantProblem: "same key",
		},
		{
			name:        "a renamed decide step id",
			old:         "        id: changes\n",
			replacement: "        id: decision\n",
			wantProblem: "the decide step's id",
		},
		{
			name:        "an extra key on the decide step",
			old:         "        id: changes\n",
			replacement: "        id: changes\n        continue-on-error: true\n",
			wantProblem: "want only",
		},
		{
			name:        "a missing decide step id",
			old:         "        id: changes\n",
			replacement: "",
			wantProblem: `holds no id:`,
		},
		{
			name:        "a second decide step",
			old:         "          echo \"No make path changed: the make 3.81 job is skipped and no macOS runner is requested.\"\n          echo \"make=false\" >> \"$GITHUB_OUTPUT\"\n",
			replacement: "          echo \"No make path changed: the make 3.81 job is skipped and no macOS runner is requested.\"\n          echo \"make=false\" >> \"$GITHUB_OUTPUT\"\n      - name: A second decide step\n        run: echo \"$GITHUB_EVENT_NAME\"\n",
			wantProblem: "want exactly one decide step",
		},
		{
			name:        "a missing env key on the decide step",
			old:         "        env:\n          BEFORE: ${{ github.event.before }}\n          AFTER: ${{ github.event.after }}\n",
			replacement: "",
			wantProblem: `holds no "env" key`,
		},
		{
			name:        "an output key the macOS if: does not read",
			old:         "    outputs:\n      make: ${{ steps.changes.outputs.make }}\n",
			replacement: "    outputs:\n      decision: ${{ steps.changes.outputs.decision }}\n",
			wantProblem: `outputs: holds "decision", want exactly "make"`,
		},
		{
			name:        "a duplicated decide step id",
			old:         "        id: changes\n",
			replacement: "        id: changes\n        id: changes\n",
			wantProblem: `holds the key "id" 2 times, want it once`,
		},
		{
			name:        "a quoted exact value is accepted",
			old:         "      make: ${{ steps.changes.outputs.make }}\n",
			replacement: "      make: \"${{ steps.changes.outputs.make }}\"\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mutated := strings.Replace(doc, tc.old, tc.replacement, 1)
			if mutated == doc {
				t.Fatalf("mutation did not change %s: %q not found", make381WorkflowPath, tc.old)
			}

			problems, err := make381DecideOutputProblems([]byte(mutated))
			if err != nil {
				t.Fatalf("read mutated %s: %v", make381WorkflowPath, err)
			}

			if tc.wantProblem == "" {
				if len(problems) != 0 {
					t.Errorf("the mutated workflow drew problems %v, want none: quotes are stripped before the value is compared", problems)
				}

				return
			}

			if !slices.ContainsFunc(problems, func(problem string) bool {
				return strings.Contains(problem, tc.wantProblem)
			}) {
				t.Errorf("problems = %v, want one containing %q: the shape check must reject the mutation", problems, tc.wantProblem)
			}
		})
	}
}

// TestMake381IsTheOnlyMacOSJob pins issue #1009's move: ci.yml keeps no make
// 3.81 job and no macOS runner, and every workflow under .github/workflows
// holds one macOS job, make381.yml's "Makefile tests under make 3.81".
func TestMake381IsTheOnlyMacOSJob(t *testing.T) {
	t.Parallel()

	ci := readRepositoryFile(t, ".github/workflows/ci.yml")

	ciJobs, err := workflowJobs(string(ci))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	for _, id := range jobIDs(ciJobs) {
		if ciJobName(ciJobs[id]) == make381JobName {
			t.Errorf("ci.yml still holds job %s named %q, want the job moved to %s (issue #1009)", id, make381JobName, make381WorkflowPath)
		}

		if _, runsOn, ok := ciScalar(ciJobs[id], "runs-on"); ok && isMacOSRunner(runsOn) {
			t.Errorf("ci.yml job %s runs on %q, a macOS runner, want no macOS job left in ci.yml (issue #1009)", id, runsOn)
		}
	}

	paths, err := workflowPaths(repositoryRoot(t))
	if err != nil {
		t.Fatalf("list .github/workflows: %v", err)
	}

	type macJob struct {
		file   string
		id     string
		name   string
		runsOn string
	}

	var macOSJobs []macJob

	for _, path := range paths {
		src := readRepositoryFile(t, path)

		jobs, err := workflowJobs(string(src))
		if err != nil {
			t.Errorf("read %s: %v", path, err)

			continue
		}

		for _, id := range jobIDs(jobs) {
			_, runsOn, ok := ciScalar(jobs[id], "runs-on")
			if !ok || !isMacOSRunner(runsOn) {
				continue
			}

			macOSJobs = append(macOSJobs, macJob{file: path, id: id, name: ciJobName(jobs[id]), runsOn: runsOn})
		}
	}

	if len(macOSJobs) != 1 {
		t.Errorf("the workflows hold %d job(s) on a macOS runner (%v), want exactly one: %s's %q (issue #1009)",
			len(macOSJobs), macOSJobs, make381WorkflowPath, make381JobName)

		return
	}

	got := macOSJobs[0]
	if got.file != make381WorkflowPath || got.name != make381JobName || got.runsOn != "macos-26" {
		t.Errorf("the only macOS job is %s job %s named %q on %q, want %s job named %q on macos-26 (issue #1009)",
			got.file, got.id, got.name, got.runsOn, make381WorkflowPath, make381JobName)
	}
}

// TestCIHasNoScheduleTrigger pins issue #1009's choice of a workflow of its
// own: ci.yml keeps no schedule trigger, which would run every CI job weekly,
// and make381.yml holds the schedule instead.
func TestCIHasNoScheduleTrigger(t *testing.T) {
	t.Parallel()

	ci := readRepositoryFile(t, ".github/workflows/ci.yml")
	if hasScheduleTrigger(ci) {
		t.Error(".github/workflows/ci.yml holds a schedule trigger, want none: the weekly make 3.81 run belongs to make381.yml, so ci.yml's jobs stay off a weekly timer (issue #1009)")
	}

	make381 := readMake381(t)
	if !hasScheduleTrigger(make381) {
		t.Errorf("%s holds no schedule trigger, want the weekly make 3.81 run there (issue #1009)", make381WorkflowPath)
	}
}

// ciList returns the values of a list key of block: the flow form [a, b] and
// the block form - a on its own line, quoted or plain.
func ciList(t *testing.T, what string, block []ciLine, key string) []string {
	t.Helper()

	value, ok, err := ciListValue(block, key)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}

	if !ok {
		t.Fatalf("%s holds no %s: key", what, key)
	}

	return value
}

// ciListValue reads key from block in its flow-list, scalar or block-list
// form, and whether block holds key at all.
func ciListValue(block []ciLine, key string) ([]string, bool, error) {
	if len(block) == 0 {
		return nil, false, nil
	}

	indent := ciKeyIndent(block)

	for i, l := range block {
		if l.indent != indent {
			continue
		}

		if l.text != key+":" && !strings.HasPrefix(l.text, key+": ") {
			continue
		}

		value := strings.TrimSpace(strings.TrimPrefix(l.text, key+":"))
		if strings.HasPrefix(value, "[") {
			if !strings.HasSuffix(value, "]") {
				return nil, true, fmt.Errorf("line %d: %q is not a closed flow list", l.num, l.text)
			}

			inner := strings.TrimSpace(value[1 : len(value)-1])
			if inner == "" {
				return nil, true, nil
			}

			var out []string

			for _, part := range strings.Split(inner, ",") {
				item := unquoteYAMLScalar(strings.TrimSpace(part))
				if item == "" {
					return nil, true, fmt.Errorf("line %d: %q holds an empty item", l.num, l.text)
				}

				out = append(out, item)
			}

			return out, true, nil
		}

		if value != "" {
			return []string{unquoteYAMLScalar(value)}, true, nil
		}

		var list []ciLine

		for _, below := range block[i+1:] {
			if below.indent <= l.indent {
				break
			}

			list = append(list, below)
		}

		items, err := ciItems(list)
		if err != nil {
			return nil, true, err
		}

		var out []string

		for _, item := range items {
			if len(item.lines) == 0 {
				return nil, true, fmt.Errorf("line %d: an empty list item", item.num)
			}

			out = append(out, unquoteYAMLScalar(strings.TrimSpace(item.lines[0].text)))
		}

		return out, true, nil
	}

	return nil, false, nil
}

// runDecideScriptForEvent runs the decide job's run script for event in a
// temporary git repository, with GITHUB_OUTPUT a temporary file, and returns
// the output file's contents. The script is given only PATH, HOME,
// RUNNER_TEMP, GITHUB_EVENT_NAME and GITHUB_OUTPUT, never the whole
// environment.
func runDecideScriptForEvent(t *testing.T, script, event string) string {
	t.Helper()

	dir := t.TempDir()
	output := filepath.Join(dir, "github-output")

	if err := os.WriteFile(output, nil, 0o600); err != nil {
		t.Fatalf("write %s: %v", output, err)
	}

	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatalf("write file.txt: %v", err)
	}

	make381Git(t, dir, "init", "-q")
	make381Git(t, dir, "add", "file.txt")
	make381Git(t, dir, "commit", "-q", "-m", "initial")

	cmd := exec.CommandContext(t.Context(), "bash", "-c", script)
	cmd.Dir = dir
	cmd.Env = make381ChildEnv(dir,
		"RUNNER_TEMP="+dir,
		"GITHUB_EVENT_NAME="+event,
		"GITHUB_OUTPUT="+output,
	)

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the decide script for event %q exited with %v, want it to run the make 3.81 job:\n%s", event, err, out)
	}

	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read %s: %v", output, err)
	}

	return string(data)
}

// stripGitHubExpression returns value without an outer ${{ ... }} wrapper,
// trimmed, so a condition written with or without the expression wrapper reads
// the same.
func stripGitHubExpression(value string) string {
	trimmed := strings.TrimSpace(value)
	if inner, ok := strings.CutPrefix(trimmed, "${{"); ok {
		if rest, ok := strings.CutSuffix(strings.TrimSpace(inner), "}}"); ok {
			return strings.TrimSpace(rest)
		}
	}

	return trimmed
}

// actionPinWithVersion matches an action step's uses: as the workflows pin it:
// a 40-hex commit and the version comment Renovate moves with it (issue #1009).
var actionPinWithVersion = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+@[0-9a-f]{40}[ \t]+# v[0-9]+\.[0-9]+\.[0-9]+$`)

// workflowStepUse is one uses: entry of one job's steps.
type workflowStepUse struct {
	job    string
	num    int
	action string
	value  string
	lines  []ciLine
}

// workflowStepUses returns every uses: entry of every job's steps in doc.
func workflowStepUses(t *testing.T, doc []byte, path string) []workflowStepUse {
	t.Helper()

	jobs, err := workflowJobs(string(doc))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	var out []workflowStepUse

	for _, id := range jobIDs(jobs) {
		steps, ok := ciKeyBlock(jobs[id], "steps")
		if !ok {
			continue
		}

		items, err := ciItems(steps)
		if err != nil {
			t.Fatalf("the %s job's steps of %s: %v", id, path, err)
		}

		for _, item := range items {
			_, uses, ok := ciScalar(item.lines, "uses")
			if !ok {
				continue
			}

			action, _, _ := strings.Cut(uses, "@")
			out = append(out, workflowStepUse{
				job:    id,
				num:    item.num,
				action: strings.TrimSpace(action),
				value:  strings.TrimSpace(uses),
				lines:  item.lines,
			})
		}
	}

	return out
}

// TestMake381PinsMacOSStepsAndActions pins the macOS job's steps and the
// workflow's action pins (issue #1009): checkout without persisted credentials,
// setup-go with go.mod's version and no cache, and the test/devenv step under
// /usr/bin/make with SHIFT2EU_TEST_MAKE_VERSION 3.81 and its -timeout 25m
// command, as the job ran in ci.yml. Every uses: in make381.yml is a 40-hex
// commit with a version comment and equals ci.yml's pin of the same action, and
// every checkout of the workflow sets persist-credentials: false.
func TestMake381PinsMacOSStepsAndActions(t *testing.T) {
	t.Parallel()

	doc := readMake381(t)

	jobs, err := workflowJobs(string(doc))
	if err != nil {
		t.Fatalf("read %s: %v", make381WorkflowPath, err)
	}

	macIDs := ciJobIDsWithName(jobs, make381JobName)
	if len(macIDs) != 1 {
		t.Fatalf("%s holds %d job(s) named %q, want exactly one; jobs: %s",
			make381WorkflowPath, len(macIDs), make381JobName, strings.Join(jobIDs(jobs), ", "))
	}

	items := ciStepsOf(t, "the "+make381JobName+" job of "+make381WorkflowPath, jobs[macIDs[0]])
	if len(items) != 3 {
		t.Fatalf("the %q job holds %d steps, want 3: the checkout, setup-go and the test/devenv step",
			make381JobName, len(items))
	}

	// Neither a skipped step nor an excused one may hide a make 3.81 failure
	// from the macOS job.
	for _, item := range items {
		keys, err := ciKeys(item.lines)
		if err != nil {
			t.Errorf("line %d: the %q job's step of %s: %v", item.num, make381JobName, make381WorkflowPath, err)

			continue
		}

		for _, key := range keys {
			if key.name == "continue-on-error" || key.name == "if" {
				t.Errorf("line %d: a step of the %q job holds %q, want no step skipped or excused: the macOS job must run every step or fail",
					key.num, make381JobName, key.name)
			}
		}
	}

	_, checkoutUses, ok := ciScalar(items[0].lines, "uses")
	if !ok || !strings.HasPrefix(checkoutUses, "actions/checkout@") {
		t.Errorf("line %d: the first step of the %q job uses %q (set %t), want actions/checkout@<commit>", items[0].num, make381JobName, checkoutUses, ok)
	}

	checkoutWith, ok := ciBlock(items[0].lines, "with")
	if !ok {
		t.Errorf("line %d: the %q job's checkout holds no with: block, want persist-credentials: false", items[0].num, make381JobName)
	} else if num, got, ok := ciScalar(checkoutWith, "persist-credentials"); !ok || got != "false" {
		t.Errorf("line %d: the %q job's checkout sets persist-credentials to %q (set %t), want false", num, make381JobName, got, ok)
	}

	_, setupUses, ok := ciScalar(items[1].lines, "uses")
	if !ok || !strings.HasPrefix(setupUses, "actions/setup-go@") {
		t.Errorf("line %d: the second step of the %q job uses %q (set %t), want actions/setup-go@<commit>", items[1].num, make381JobName, setupUses, ok)
	}

	setupWith, ok := ciBlock(items[1].lines, "with")
	if !ok {
		t.Errorf("line %d: the %q job's setup-go step holds no with: block, want go-version-file: go.mod and cache: false", items[1].num, make381JobName)
	} else {
		wantExactLines(t, fmt.Sprintf("with: block of the %q job's setup-go step on line %d", make381JobName, items[1].num), setupWith, []string{
			"go-version-file: go.mod",
			"cache: false",
		})
	}

	env, ok := ciBlock(items[2].lines, "env")
	if !ok {
		t.Fatalf("line %d: the %q job's test/devenv step holds no env: block, want SHIFT2EU_TEST_MAKE: /usr/bin/make and SHIFT2EU_TEST_MAKE_VERSION: \"3.81\"",
			items[2].num, make381JobName)
	}

	wantKeys(t, fmt.Sprintf("env: block of the %q job's test/devenv step on line %d", make381JobName, items[2].num), env, "SHIFT2EU_TEST_MAKE", "SHIFT2EU_TEST_MAKE_VERSION")

	envValues, err := ciEnvMapping(env)
	if err != nil {
		t.Fatalf("line %d: env: block of the %q job's test/devenv step: %v", items[2].num, make381JobName, err)
	}

	for _, want := range []struct{ name, value string }{
		{"SHIFT2EU_TEST_MAKE", "/usr/bin/make"},
		{"SHIFT2EU_TEST_MAKE_VERSION", "3.81"},
	} {
		got, ok := envValues[want.name]
		if !ok {
			t.Errorf("line %d: the %q job's test/devenv step env: holds no %s, want %q", items[2].num, make381JobName, want.name, want.value)

			continue
		}

		if got = unquoteYAMLScalar(strings.TrimSpace(got)); got != want.value {
			t.Errorf("line %d: the %q job's test/devenv step sets %s to %q, want %q", items[2].num, make381JobName, want.name, got, want.value)
		}
	}

	script, ok, err := ciRunScript(items[2].lines)
	if err != nil {
		t.Fatalf("line %d: the %q job's test/devenv step run: %v", items[2].num, make381JobName, err)
	}

	if !ok {
		t.Errorf("line %d: the %q job's test/devenv step holds no run: command", items[2].num, make381JobName)
	} else {
		wantExactScript(t, fmt.Sprintf("run: script of the %q job's test/devenv step on line %d", make381JobName, items[2].num), script, []string{
			"go test -race -count=1 -timeout 25m ./test/devenv/...",
		})
	}

	ci := readRepositoryFile(t, ".github/workflows/ci.yml")

	ciPins := map[string]string{}
	for _, use := range workflowStepUses(t, ci, ".github/workflows/ci.yml") {
		ciPins[use.action] = use.value
	}

	makeUses := workflowStepUses(t, doc, make381WorkflowPath)

	for _, use := range makeUses {
		if !actionPinWithVersion.MatchString(use.value) {
			t.Errorf("line %d: the %s job of %s uses %q, want <owner>/<action>@<40-hex commit> # vX.Y.Z", use.num, use.job, make381WorkflowPath, use.value)
		}

		want, ok := ciPins[use.action]
		if !ok {
			t.Errorf("line %d: the %s job of %s uses %s, which ci.yml does not pin: every action of this workflow is ci.yml's pin", use.num, use.job, make381WorkflowPath, use.action)

			continue
		}

		if use.value != want {
			t.Errorf("line %d: the %s job of %s uses %s, ci.yml pins %s: both workflows run the same pinned action (issue #1009)", use.num, use.job, make381WorkflowPath, use.value, want)
		}
	}

	checkouts := 0

	for _, use := range makeUses {
		if use.action != "actions/checkout" {
			continue
		}

		checkouts++

		with, ok := ciBlock(use.lines, "with")
		if !ok {
			t.Errorf("line %d: the %s job's checkout holds no with: block, want persist-credentials: false", use.num, use.job)

			continue
		}

		if num, got, ok := ciScalar(with, "persist-credentials"); !ok || got != "false" {
			t.Errorf("line %d: the %s job's checkout sets persist-credentials to %q (set %t), want false", num, use.job, got, ok)
		}
	}

	if checkouts == 0 {
		t.Errorf("%s holds no actions/checkout step, want every checkout with persist-credentials: false", make381WorkflowPath)
	}
}

// make381DecideScript returns the run: script of make381.yml's decide job (the
// one that reads GITHUB_EVENT_NAME) and that job's id.
func make381DecideScript(t *testing.T, doc []byte) (string, string) {
	t.Helper()

	jobs, err := workflowJobs(string(doc))
	if err != nil {
		t.Fatalf("read %s: %v", make381WorkflowPath, err)
	}

	jobID, scriptText := "", ""

	for _, id := range jobIDs(jobs) {
		steps, ok := ciKeyBlock(jobs[id], "steps")
		if !ok {
			continue
		}

		items, err := ciItems(steps)
		if err != nil {
			t.Fatalf("the %s job's steps of %s: %v", id, make381WorkflowPath, err)
		}

		for _, item := range items {
			script, ok, err := ciRunScript(item.lines)
			if err != nil {
				t.Fatalf("line %d: the %s job's run: step of %s: %v", item.num, id, make381WorkflowPath, err)
			}

			if !ok {
				continue
			}

			text := ciScriptText(script)
			if !strings.Contains(text, "GITHUB_EVENT_NAME") {
				continue
			}

			if jobID != "" {
				t.Fatalf("%s holds two decide scripts (in jobs %s and %s), want one", make381WorkflowPath, jobID, id)
			}

			jobID, scriptText = id, text
		}
	}

	if jobID == "" {
		t.Fatalf("%s holds no decide script reading GITHUB_EVENT_NAME, want the job that decides whether the change touches the make paths", make381WorkflowPath)
	}

	return jobID, scriptText
}

// make381RequireTools fails rather than skips when bash, git or jq is absent:
// the decide step runs in a shell with all three, the dev VM's template
// installs them and the job runs on ubuntu-latest, so their absence is a broken
// machine and a skip would let every row below pass unrun.
func make381RequireTools(t *testing.T) {
	t.Helper()

	for _, tool := range []string{"bash", "git", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s is not on PATH, and the decide step needs bash, git and jq: the dev VM's template installs all three and the job runs on ubuntu-latest, so a machine without them fails here rather than skipping the rows below: %v", tool, err)
		}
	}
}

// make381GitConfig keeps git out of the host's configuration and clock: no
// global or system config (so no hook and no template of the machine), a fixed
// identity and one fixed date, so the histories the decide step reads are the
// same everywhere, and no network.
var make381GitConfig = []string{
	"GIT_CONFIG_GLOBAL=/dev/null",
	"GIT_CONFIG_SYSTEM=/dev/null",
	"TZ=UTC",
	"GIT_AUTHOR_NAME=shift2eu test",
	"GIT_AUTHOR_EMAIL=test@example.com",
	"GIT_COMMITTER_NAME=shift2eu test",
	"GIT_COMMITTER_EMAIL=test@example.com",
	"GIT_AUTHOR_DATE=2024-01-02T03:04:05+0000",
	"GIT_COMMITTER_DATE=2024-01-02T03:04:05+0000",
}

// make381ChildEnv returns the environment of a child process: PATH and HOME,
// the git isolation above, then extra.
func make381ChildEnv(home string, extra ...string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
	}

	if tmp, ok := os.LookupEnv("TMPDIR"); ok {
		env = append(env, "TMPDIR="+tmp)
	}

	env = append(env, make381GitConfig...)

	return append(env, extra...)
}

// make381Git runs git args in dir with the test's fixed author and committer,
// the host's configuration out of the way, and fails when git does.
func make381Git(t *testing.T, dir string, args ...string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = make381ChildEnv(dir)

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s in %s: %v:\n%s", strings.Join(args, " "), dir, err, out)
	}
}

// make381Write writes value to the file at path under dir, with the directories
// above it.
func make381Write(t *testing.T, dir, path, value string) {
	t.Helper()

	abs := filepath.Join(dir, filepath.FromSlash(path))

	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		t.Fatalf("create the directory of %s: %v", path, err)
	}

	if err := os.WriteFile(abs, []byte(value), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// make381RevParse returns the sha rev names in the repository dir.
func make381RevParse(t *testing.T, dir, rev string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", "rev-parse", rev)
	cmd.Dir = dir
	cmd.Env = make381ChildEnv(dir)

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse %s in %s: %v", rev, dir, err)
	}

	return strings.TrimSpace(string(out))
}

// make381Decision is what the decide step must do for one history.
type make381Decision int

const (
	// make381Skipped: the step writes make=false, so the macOS job is skipped.
	make381Skipped make381Decision = iota
	// make381Runs: the step writes make=true, so the macOS job runs.
	make381Runs
	// make381StepFails: the step exits non-zero, never writing make=false.
	make381StepFails
)

// make381EventHead names whose tip the event file reports as the pull request's
// head, and the case in which the run has no event file at all.
type make381EventHead int

const (
	make381HeadPRTip make381EventHead = iota
	make381HeadBase
	make381HeadNoFile
)

// make381PushBefore names the before value of a push event.
type make381PushBefore int

const (
	make381BeforeValid make381PushBefore = iota
	make381BeforeAllZeros
	make381BeforeMissing
	make381BeforeMalformed
	make381BeforeUnknown
)

// make381Case is one history the decide step runs in, and what it must do.
type make381Case struct {
	name string
	// event is the GITHUB_EVENT_NAME of the run.
	event string
	// baseFiles are extra files the base commit holds, for a case that renames
	// or deletes one.
	baseFiles []string
	// changed are the paths the pull request's branch adds or changes.
	changed []string
	// deleted are paths the branch deletes.
	deleted []string
	// renamed is a path the branch renames, and its new name.
	renamed [2]string
	// singleParent leaves HEAD at the branch's tip (one parent) instead of a
	// merge commit with two parents.
	singleParent bool
	// head names whose tip the event file reports as the pull request's head.
	head make381EventHead
	// before names the push event's before value.
	before make381PushBefore
	// afterMismatch sets the push event's after to a commit other than HEAD.
	afterMismatch bool
	// decision is what the step must do for the history.
	decision make381Decision
	// assertNoWorkflowCommand checks that no output line starts with ::.
	assertNoWorkflowCommand bool
}

const (
	make381PullRequest = "pull_request"
	make381Push        = "push"
)

// make381History is the repository one case is run in, with the shas the event
// file and the push event are about.
type make381History struct {
	dir   string
	base  string
	prTip string
}

// make381Repo builds the history tc describes in a temporary git repository: a
// base commit on main, the pull request's branch a commit on top of it, and for
// a pull request either the branch's tip (one parent) or a merge commit whose
// first parent is main and whose second is the branch, as actions/checkout
// gives the step on a pull request.
func make381Repo(t *testing.T, tc make381Case) make381History {
	t.Helper()

	dir := t.TempDir()

	make381Git(t, dir, "init", "--quiet", "--initial-branch=main")

	make381Write(t, dir, "README.md", "base\n")
	for _, path := range tc.baseFiles {
		make381Write(t, dir, path, "base\n")
	}

	make381Git(t, dir, "add", "--all")
	make381Git(t, dir, "commit", "--quiet", "--message=base")

	history := make381History{dir: dir, base: make381RevParse(t, dir, "HEAD")}

	make381Git(t, dir, "checkout", "--quiet", "-b", "pull-request")

	for _, path := range tc.changed {
		make381Write(t, dir, path, "changed by the pull request\n")
	}

	for _, path := range tc.deleted {
		make381Git(t, dir, "rm", "--quiet", path)
	}

	if tc.renamed != [2]string{} {
		newAbs := filepath.Join(dir, filepath.FromSlash(tc.renamed[1]))
		if err := os.MkdirAll(filepath.Dir(newAbs), 0o750); err != nil {
			t.Fatalf("create the directory of %s: %v", tc.renamed[1], err)
		}

		make381Git(t, dir, "mv", tc.renamed[0], tc.renamed[1])
	}

	if len(tc.changed)+len(tc.deleted) > 0 || tc.renamed != [2]string{} {
		make381Git(t, dir, "add", "--all")
		make381Git(t, dir, "commit", "--quiet", "--message=pull request")
		history.prTip = make381RevParse(t, dir, "HEAD")
	} else {
		history.prTip = history.base
	}

	if tc.event != make381PullRequest || tc.singleParent {
		return history
	}

	make381Git(t, dir, "checkout", "--quiet", "main")
	make381Git(t, dir, "merge", "--quiet", "--no-ff", "--message=merge", "pull-request")

	return history
}

// make381EventFile writes the event file the runner gives the step and returns
// its path: the sha of the pull request's head the history's event names, or the
// path of a file it never writes for a run with no event file at all.
func make381EventFile(t *testing.T, history make381History, head make381EventHead) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "event.json")

	sha := ""
	switch head {
	case make381HeadPRTip:
		sha = history.prTip
	case make381HeadBase:
		sha = history.base
	case make381HeadNoFile:
		return path
	}

	doc := `{"pull_request":{"head":{"sha":"` + sha + `"}}}`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatalf("write the step's GITHUB_EVENT_PATH file: %v", err)
	}

	return path
}

// make381PushEnv returns the BEFORE and AFTER variables of a push event.
func make381PushEnv(history make381History, tc make381Case) []string {
	if tc.event != make381Push {
		return nil
	}

	after := history.prTip
	if tc.afterMismatch {
		after = history.base
	}

	var env []string

	switch tc.before {
	case make381BeforeValid:
		env = append(env, "BEFORE="+history.base)
	case make381BeforeAllZeros:
		env = append(env, "BEFORE="+strings.Repeat("0", 40))
	case make381BeforeMissing:
		// No BEFORE variable, as on an event the runner did not fill in.
	case make381BeforeMalformed:
		env = append(env, "BEFORE=not-a-commit")
	case make381BeforeUnknown:
		env = append(env, "BEFORE="+strings.Repeat("a", 40))
	}

	return append(env, "AFTER="+after)
}

// make381Run runs the decide step's script in the repository dir with the given
// event and event file, and returns the make output, its output and its error.
func make381Run(t *testing.T, dir, event, eventPath, script string, extra ...string) (string, []byte, error) {
	t.Helper()

	output := filepath.Join(t.TempDir(), "github-output")

	if err := os.WriteFile(output, nil, 0o600); err != nil {
		t.Fatalf("create the step's GITHUB_OUTPUT file: %v", err)
	}

	env := append([]string{
		"GITHUB_EVENT_NAME=" + event,
		"GITHUB_EVENT_PATH=" + eventPath,
		"GITHUB_OUTPUT=" + output,
	}, extra...)

	cmd := exec.CommandContext(t.Context(), "bash", "-e", "-c", script)
	cmd.Dir = dir
	cmd.Env = make381ChildEnv(dir, env...)

	out, err := cmd.CombinedOutput()

	return make381MakeOutput(t, output), out, err
}

// make381MakeOutput returns the value the step wrote for make to its
// GITHUB_OUTPUT file, the last one it wrote, and "" when it wrote none.
func make381MakeOutput(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the step's GITHUB_OUTPUT file: %v", err)
	}

	value := ""
	for _, line := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(line, "make="); ok {
			value = rest
		}
	}

	return value
}

// runMake381DecideCases runs every case against the decide script.
func runMake381DecideCases(t *testing.T, script string, cases []make381Case) {
	t.Helper()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			history := make381Repo(t, tc)
			eventPath := make381EventFile(t, history, tc.head)

			got, out, err := make381Run(t, history.dir, tc.event, eventPath, script, make381PushEnv(history, tc)...)

			switch tc.decision {
			case make381StepFails:
				if err == nil {
					t.Errorf("the decide step succeeded for %q, want a failed step (never make=false): wrote make=%q\n%s", tc.name, got, out)
				}

				if got == "false" {
					t.Errorf("the decide step wrote make=false for %q, want a failed step, never make=false\n%s", tc.name, out)
				}
			case make381Skipped:
				if err != nil {
					t.Fatalf("the decide step failed for %q, want make=false: %v\n%s", tc.name, err, out)
				}

				if got != "false" {
					t.Errorf("the decide step wrote make=%q for %q, want make=false\n%s", got, tc.name, out)
				}
			case make381Runs:
				if err != nil {
					t.Fatalf("the decide step failed for %q, want make=true: %v\n%s", tc.name, err, out)
				}

				if got != "true" {
					t.Errorf("the decide step wrote make=%q for %q, want make=true\n%s", got, tc.name, out)
				}
			}

			if tc.assertNoWorkflowCommand {
				for _, line := range strings.Split(string(out), "\n") {
					if strings.HasPrefix(line, "::") {
						t.Errorf("the decide step printed a line starting with %q for %q, want every matched path escaped so no name can start a workflow command\n%s", line, tc.name, out)
					}
				}
			}
		})
	}
}

// TestMake381ChangesStepDecides pins the decide step's behaviour that already
// holds (issue #1009): a pull request that touches no make path skips the macOS
// job, a rename out of mk/ or a deletion of the Makefile runs it, a HEAD that
// is no merge or whose second parent is not the event's head runs it, a missing
// event file fails the step, a push diffs its pushed range and fails closed on
// an all-zero, missing, malformed or unknown before or an after that is not
// HEAD, and any other event, schedule included, runs the job.
func TestMake381ChangesStepDecides(t *testing.T) {
	t.Parallel()

	make381RequireTools(t)

	_, script := make381DecideScript(t, readMake381(t))

	cases := []make381Case{
		{
			name:     "a pull request that touches no make path skips the make 3.81 job",
			event:    make381PullRequest,
			changed:  []string{"README.md"},
			decision: make381Skipped,
		},
		{
			name:      "a pull request that renames a file out of mk/ runs the make 3.81 job",
			event:     make381PullRequest,
			baseFiles: []string{"mk/a"},
			renamed:   [2]string{"mk/a", "docs/a"},
			decision:  make381Runs,
		},
		{
			name:      "a pull request that deletes the Makefile runs the make 3.81 job",
			event:     make381PullRequest,
			baseFiles: []string{"Makefile"},
			deleted:   []string{"Makefile"},
			decision:  make381Runs,
		},
		{
			name:         "a pull request whose HEAD has one parent runs the make 3.81 job",
			event:        make381PullRequest,
			changed:      []string{"README.md"},
			singleParent: true,
			decision:     make381Runs,
		},
		{
			name:     "a pull request whose event head is not HEAD's second parent runs the make 3.81 job",
			event:    make381PullRequest,
			changed:  []string{"README.md"},
			head:     make381HeadBase,
			decision: make381Runs,
		},
		{
			name:     "a pull request with no event file fails the step",
			event:    make381PullRequest,
			changed:  []string{"README.md"},
			head:     make381HeadNoFile,
			decision: make381StepFails,
		},
		{
			name:     "a push whose before is valid and that changes mk/ runs the make 3.81 job",
			event:    make381Push,
			changed:  []string{"mk/b"},
			before:   make381BeforeValid,
			decision: make381Runs,
		},
		{
			name:     "a push whose before is valid and that touches no make path skips the make 3.81 job",
			event:    make381Push,
			changed:  []string{"README.md"},
			before:   make381BeforeValid,
			decision: make381Skipped,
		},
		{
			name:     "a push whose before is all zeros runs the make 3.81 job",
			event:    make381Push,
			changed:  []string{"README.md"},
			before:   make381BeforeAllZeros,
			decision: make381Runs,
		},
		{
			name:     "a push with no before runs the make 3.81 job",
			event:    make381Push,
			changed:  []string{"README.md"},
			before:   make381BeforeMissing,
			decision: make381Runs,
		},
		{
			name:     "a push whose before is malformed runs the make 3.81 job",
			event:    make381Push,
			changed:  []string{"README.md"},
			before:   make381BeforeMalformed,
			decision: make381Runs,
		},
		{
			name:     "a push whose before is not in the history runs the make 3.81 job",
			event:    make381Push,
			changed:  []string{"README.md"},
			before:   make381BeforeUnknown,
			decision: make381Runs,
		},
		{
			name:          "a push whose after is not HEAD runs the make 3.81 job",
			event:         make381Push,
			changed:       []string{"README.md"},
			before:        make381BeforeValid,
			afterMismatch: true,
			decision:      make381Runs,
		},
		{
			name:     "a schedule run runs the make 3.81 job",
			event:    "schedule",
			changed:  []string{"README.md"},
			decision: make381Runs,
		},
		{
			name:     "any other event runs the make 3.81 job",
			event:    "workflow_dispatch",
			changed:  []string{"README.md"},
			decision: make381Runs,
		},
	}

	runMake381DecideCases(t, script, cases)
}

// TestMake381ChangesStepTouchesEveryMakePath pins issue #1009's path set: a
// pull request runs the make 3.81 job when it changes a Makefile or GNUmakefile
// in any case, a *.mk file anywhere, a file under mk/, test/devenv/ or dev/,
// infra/tofu.yaml, a file under infra/site/, go.mod or make381.yml itself.
func TestMake381ChangesStepTouchesEveryMakePath(t *testing.T) {
	t.Parallel()

	make381RequireTools(t)

	_, script := make381DecideScript(t, readMake381(t))

	paths := []string{
		"Makefile",
		"makefile",
		"GNUmakefile",
		"sub/MakeFile",
		"sub/gnumakefile",
		"x/y.mk",
		"x/A.MK",
		"mk/a/b",
		"MK/a",
		"test/devenv/x",
		"Test/devenv/x",
		"dev/x.sh",
		"Dev/x.sh",
		"infra/tofu.yaml",
		"infra/site/x.tf",
		"INFRA/site/x.tf",
		"go.mod",
		"Go.mod",
		".github/workflows/make381.yml",
	}

	cases := make([]make381Case, 0, len(paths))

	for _, path := range paths {
		cases = append(cases, make381Case{
			name:     "a pull request that changes " + path + " runs the make 3.81 job",
			event:    make381PullRequest,
			changed:  []string{path},
			decision: make381Runs,
		})
	}

	runMake381DecideCases(t, script, cases)
}

// TestMake381ChangesStepPrintsMatchedPathSafely pins issue #1009's escaping: a
// matched path holding a space, a quote or a newline still runs the make 3.81
// job, and no output line starts with ::, so a crafted file name cannot inject
// a workflow command into the log.
func TestMake381ChangesStepPrintsMatchedPathSafely(t *testing.T) {
	t.Parallel()

	make381RequireTools(t)

	_, script := make381DecideScript(t, readMake381(t))

	paths := []string{
		"mk/with space",
		"mk/it's",
		`mk/double"quote`,
		"mk/weird\n::error::injected",
	}

	cases := make([]make381Case, 0, len(paths))

	for _, path := range paths {
		cases = append(cases, make381Case{
			name:                    "a deeply named make path runs the make 3.81 job without a workflow command line: " + fmt.Sprintf("%q", path),
			event:                   make381PullRequest,
			changed:                 []string{path},
			decision:                make381Runs,
			assertNoWorkflowCommand: true,
		})
	}

	runMake381DecideCases(t, script, cases)
}

// TestMake381AggregateJob pins issue #1009's aggregate job (A1): the job named
// exactly "Make 3.81" needs both the decide job and the macOS job, runs on
// ubuntu-latest with if: ${{ !cancelled() }}, reads the needed results and the
// decide output through env (never ${{ }} in run:), and is read as a closed
// schema like the Lint aggregate. Its script is run behaviourally for every
// combination of results: it passes only when changes succeeded and either the
// macOS job succeeded or it was skipped and the decide output is exactly false.
func TestMake381AggregateJob(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("bash"); err != nil {
		t.Fatalf("bash is not on PATH, and the aggregate job's step needs it: %v", err)
	}

	doc := readMake381(t)

	jobs, err := workflowJobs(string(doc))
	if err != nil {
		t.Fatalf("read %s: %v", make381WorkflowPath, err)
	}

	macIDs := ciJobIDsWithName(jobs, make381JobName)
	if len(macIDs) != 1 {
		t.Fatalf("%s holds %d job(s) named %q, want exactly one; jobs: %s",
			make381WorkflowPath, len(macIDs), make381JobName, strings.Join(jobIDs(jobs), ", "))
	}

	macID := macIDs[0]
	macJob := jobs[macID]

	macNeeds, hasNeeds, err := jobNeeds(macJob)
	if err != nil {
		t.Fatalf("read the %q job's needs: %v", make381JobName, err)
	}

	if !hasNeeds || len(macNeeds) != 1 {
		t.Fatalf("the %q job has needs: %v (set %t), want exactly one job id: the decide job", make381JobName, macNeeds, hasNeeds)
	}

	decideID := macNeeds[0]

	_, ifLine, ok := ciScalar(macJob, "if")
	if !ok {
		t.Fatalf("the %q job holds no job-level if:, so this test cannot read the decide output it gates on", make381JobName)
	}

	ifMatch := regexp.MustCompile(`needs\.([A-Za-z_][A-Za-z0-9_-]*)\.outputs\.([A-Za-z_][A-Za-z0-9_-]*) == 'true'`).FindStringSubmatch(stripGitHubExpression(ifLine))
	if ifMatch == nil || ifMatch[1] != decideID {
		t.Fatalf("the %q job's if: is %q, want needs.%s.outputs.<output> == 'true'", make381JobName, ifLine, decideID)
	}

	outName := ifMatch[2]

	aggregateIDs := ciJobIDsWithName(jobs, "Make 3.81")
	if len(aggregateIDs) != 1 {
		t.Fatalf("%s holds %d job(s) named %q, want exactly one aggregate job; jobs: %s",
			make381WorkflowPath, len(aggregateIDs), "Make 3.81", strings.Join(jobIDs(jobs), ", "))
	}

	aggregateID := aggregateIDs[0]
	aggregate := jobs[aggregateID]

	// Closed schema, as cilint_test.go holds the Lint aggregate: a key of its
	// own could change what the check reports or excuse a failing run.
	wantKeys(t, "the "+aggregateID+" aggregate job", aggregate, "name", "needs", "if", "runs-on", "timeout-minutes", "steps")

	if num, got, ok := ciScalar(aggregate, "name"); !ok || got != "Make 3.81" {
		t.Errorf("line %d: the %s job's name is %q (set %t), want %q", num, aggregateID, got, ok, "Make 3.81")
	}

	if num, got, ok := ciScalar(aggregate, "if"); !ok || got != "${{ !cancelled() }}" {
		t.Errorf("line %d: the %s job's if is %q (set %t), want %q: a cancelled run must not report a red Make 3.81, and a failed or skipped job still runs this one", num, aggregateID, got, ok, "${{ !cancelled() }}")
	}

	if num, got, ok := ciScalar(aggregate, "runs-on"); !ok || got != "ubuntu-latest" {
		t.Errorf("line %d: the %s job's runs-on is %q (set %t), want ubuntu-latest", num, aggregateID, got, ok)
	}

	timeoutNum, timeoutValue, ok := ciScalar(aggregate, "timeout-minutes")
	if !ok {
		t.Errorf("the %s job holds no timeout-minutes:, want a small timeout: the job only checks results", aggregateID)
	} else if minutes, err := strconv.Atoi(strings.TrimSpace(timeoutValue)); err != nil || minutes < 1 || minutes > 15 {
		t.Errorf("line %d: the %s job's timeout-minutes is %q, want a small positive integer (at most 15): the job only checks results", timeoutNum, aggregateID, timeoutValue)
	}

	aggregateNeeds, hasNeeds, err := jobNeeds(aggregate)
	if err != nil {
		t.Errorf("the %s job's needs: %v", aggregateID, err)
	}

	if !hasNeeds {
		t.Errorf("the %s job holds no needs:, want %s and %s", aggregateID, decideID, macID)
	} else {
		wantNeeds := []string{decideID, macID}
		slices.Sort(wantNeeds)

		gotNeeds := slices.Clone(aggregateNeeds)
		slices.Sort(gotNeeds)

		if !slices.Equal(wantNeeds, gotNeeds) {
			t.Errorf("the %s job's needs are %v, want %v: it gates the decide job and the macOS job", aggregateID, gotNeeds, wantNeeds)
		}
	}

	stepItems := ciStepsOf(t, "the "+aggregateID+" aggregate job of "+make381WorkflowPath, aggregate)
	if len(stepItems) != 1 {
		t.Fatalf("the %s job holds %d steps, want exactly one step checking the results", aggregateID, len(stepItems))
	}

	step := stepItems[0]

	for _, key := range []string{"continue-on-error", "if"} {
		if num, _, ok := ciScalar(step.lines, key); ok {
			t.Errorf("line %d: the %s job's step holds %q, want no step skipped or excused: the Make 3.81 check must fail whenever it should", num, aggregateID, key)
		}
	}

	stepEnv, ok := ciBlock(step.lines, "env")
	if !ok {
		t.Fatalf("line %d: the %s job's step holds no env: block, want the results and the decide output passed through env", step.num, aggregateID)
	}

	envValues, err := ciEnvMapping(stepEnv)
	if err != nil {
		t.Fatalf("line %d: env: block of the %s job's step: %v", step.num, aggregateID, err)
	}

	wantExprs := map[string]string{
		fmt.Sprintf("${{ needs.%s.result }}", decideID):              "the decide job's result",
		fmt.Sprintf("${{ needs.%s.result }}", macID):                 "the macOS job's result",
		fmt.Sprintf("${{ needs.%s.outputs.%s }}", decideID, outName): "the decide job's output",
	}

	exprVars := map[string]string{}

	for name, value := range envValues {
		value = unquoteYAMLScalar(strings.TrimSpace(value))

		desc, ok := wantExprs[value]
		if !ok {
			t.Errorf("line %d: the %s job's step env: %s is %q, want %q, %q or %q", step.num, aggregateID, name, value,
				fmt.Sprintf("${{ needs.%s.result }}", decideID),
				fmt.Sprintf("${{ needs.%s.result }}", macID),
				fmt.Sprintf("${{ needs.%s.outputs.%s }}", decideID, outName))

			continue
		}

		if other, dup := exprVars[value]; dup {
			t.Errorf("line %d: the %s job's step env: reads %s twice (%s and %s), want once", step.num, aggregateID, desc, other, name)
		}

		exprVars[value] = name
	}

	for expr, desc := range wantExprs {
		if _, ok := exprVars[expr]; !ok {
			t.Errorf("line %d: the %s job's step env: holds no variable reading %s (%s)", step.num, aggregateID, expr, desc)
		}
	}

	script, ok, err := ciRunScript(step.lines)
	if err != nil {
		t.Fatalf("line %d: the %s job's step run: %v", step.num, aggregateID, err)
	}

	if !ok {
		t.Fatalf("line %d: the %s job's step holds no run: script, so it checks nothing", step.num, aggregateID)
	}

	scriptText := ciScriptText(script)
	if strings.Contains(scriptText, "${{") {
		t.Errorf("line %d: the %s job's run: script interpolates ${{ ... }}, want every result passed through env", step.num, aggregateID)
	}

	if len(exprVars) != len(wantExprs) {
		t.Fatalf("the %s job's step env: reads %d of %d expressions, so this test cannot run the script for every case", aggregateID, len(exprVars), len(wantExprs))
	}

	changesVar := exprVars[fmt.Sprintf("${{ needs.%s.result }}", decideID)]
	macVar := exprVars[fmt.Sprintf("${{ needs.%s.result }}", macID)]
	makeVar := exprVars[fmt.Sprintf("${{ needs.%s.outputs.%s }}", decideID, outName)]

	type aggregateCase struct {
		name          string
		changesResult string
		macResult     string
		decideOutput  string
		wantPass      bool
	}

	for _, tc := range []aggregateCase{
		{
			name:          "a failed decide job fails Make 3.81",
			changesResult: "failure",
			macResult:     "success",
			decideOutput:  "true",
			wantPass:      false,
		},
		{
			name:          "a failed decide job with decide false and a skipped macOS job fails Make 3.81",
			changesResult: "failure",
			macResult:     "skipped",
			decideOutput:  "false",
			wantPass:      false,
		},
		{
			name:          "decide false and a skipped macOS job passes Make 3.81",
			changesResult: "success",
			macResult:     "skipped",
			decideOutput:  "false",
			wantPass:      true,
		},
		{
			name:          "decide true and a successful macOS job passes Make 3.81",
			changesResult: "success",
			macResult:     "success",
			decideOutput:  "true",
			wantPass:      true,
		},
		{
			name:          "decide true and a skipped macOS job fails Make 3.81",
			changesResult: "success",
			macResult:     "skipped",
			decideOutput:  "true",
			wantPass:      false,
		},
		{
			name:          "decide true and a failed macOS job fails Make 3.81",
			changesResult: "success",
			macResult:     "failure",
			decideOutput:  "true",
			wantPass:      false,
		},
		{
			name:          "decide true and a cancelled macOS job fails Make 3.81",
			changesResult: "success",
			macResult:     "cancelled",
			decideOutput:  "true",
			wantPass:      false,
		},
		{
			name:          "decide false and a successful macOS job passes Make 3.81",
			changesResult: "success",
			macResult:     "success",
			decideOutput:  "false",
			wantPass:      true,
		},
		{
			name:          "decide false and a failed macOS job fails Make 3.81",
			changesResult: "success",
			macResult:     "failure",
			decideOutput:  "false",
			wantPass:      false,
		},
		{
			name:          "decide false and a cancelled macOS job fails Make 3.81",
			changesResult: "success",
			macResult:     "cancelled",
			decideOutput:  "false",
			wantPass:      false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cmd := exec.CommandContext(t.Context(), "bash", "-e", "-c", scriptText)
			cmd.Dir = t.TempDir()
			cmd.Env = []string{
				"PATH=" + os.Getenv("PATH"),
				"HOME=" + t.TempDir(),
				changesVar + "=" + tc.changesResult,
				macVar + "=" + tc.macResult,
				makeVar + "=" + tc.decideOutput,
			}

			out, err := cmd.CombinedOutput()

			if tc.wantPass && err != nil {
				t.Errorf("the %s job's step failed for %q, want it to pass: %v\n%s", aggregateID, tc.name, err, out)
			}

			if !tc.wantPass && err == nil {
				t.Errorf("the %s job's step passed for %q, want it to fail:\n%s", aggregateID, tc.name, out)
			}
		})
	}
}

// Holds .github/workflows/make381.yml to its shape (issue #1009): the make 3.81
// job moves out of ci.yml, behind a decide job on ubuntu-latest that requests
// no macOS runner when nothing touched the Makefile, mk/ or test/devenv/, and
// runs weekly besides. ci.yml keeps no schedule trigger and no macOS job.
package architecture_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// make381WorkflowPath is the workflow that runs the make 3.81 job.
const make381WorkflowPath = ".github/workflows/make381.yml"

// make381JobName is the exact name of the macOS job, unchanged from ci.yml: it
// is what the check reported and what the maintainer reads.
const make381JobName = "Makefile tests under make 3.81"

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
// without persisted credentials, names Makefile, mk/ and test/devenv/, handles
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

	_, ifLine, ok := ciScalar(macJob, "if")
	if !ok {
		t.Errorf("the %q job holds no job-level if:, want one reading needs.%s.outputs", make381JobName, decideID)
	}

	ifOutput := regexp.MustCompile(`needs\.([A-Za-z_][A-Za-z0-9_-]*)\.outputs\.([A-Za-z_][A-Za-z0-9_-]*)`)

	match := ifOutput.FindStringSubmatch(ifLine)
	if match == nil {
		t.Errorf("the %q job's if: is %q, want it to read needs.%s.outputs.<output>", make381JobName, ifLine, decideID)
	} else {
		if match[1] != decideID {
			t.Errorf("the %q job's if: reads needs.%s.outputs.%s, want needs.%s.outputs: it gates on its own decide job",
				make381JobName, match[1], match[2], decideID)
		}

		if !strings.Contains(ifLine, "true") {
			t.Errorf("the %q job's if: is %q, want it to run when the decide job's output is true", make381JobName, ifLine)
		}

		outputs, ok := ciKeyBlock(decideJob, "outputs")
		if !ok {
			t.Errorf("the %s job holds no outputs: block, want the output its if: reads (%s)", decideID, match[2])
		} else if keys, err := ciKeys(outputs); err != nil {
			t.Errorf("the %s job's outputs: %v", decideID, err)
		} else if !slices.ContainsFunc(keys, func(k ciKey) bool { return k.name == match[2] }) {
			t.Errorf("the %s job's outputs: holds no %q, which the %q job's if: reads", decideID, match[2], make381JobName)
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

	for _, want := range []string{"Makefile", "mk/", "test/devenv/"} {
		if !strings.Contains(scriptText, want) {
			t.Errorf("the %s job's run script does not name %q: it decides whether the change touches the make paths", decideID, want)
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

	baseEnv := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + dir,
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	}

	run := func(name string, args ...string) {
		t.Helper()

		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = baseEnv

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
		}
	}

	run("git", "init", "-q")
	run("git", "add", "file.txt")
	run("git", "commit", "-q", "-m", "initial")

	cmd := exec.Command("bash", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(slices.Clone(baseEnv),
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

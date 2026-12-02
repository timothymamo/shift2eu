package devenv_test

import (
	"fmt"
	"math"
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
	// sandbox packages and, in its publish job, the two tools it scans with. Its budgets, sized in PR #801 from
	// the real asset sizes at a slowest rate of about 0.5 MB/s, with curls that do not retry (so no
	// --retry-max-time): the checks job's download step gives gitleaks 60 s, osv-scanner 120, zizmor 60, age 60,
	// scorecard 60, cosign 180 and trivy 120, 660 s, plus the trivy database's timeout 10m, 1260 s of its 25
	// minutes (1500 s); the model job's install step gives the bubblewrap and socat .debs and age 120 s each, 360
	// s of 1200 s; the publish job's download step gives gitleaks and age 120 s each, 240 s of 600 s. The test
	// reads these numbers from the workflow, never from here: this comment only says why they are what they are.
	auditWorkflow = ".github/workflows/scheduled-security-audit.yml"
	// workflowDir holds the repository's workflows, every one of which these checks read.
	workflowDir = ".github/workflows"
	// defaultJobMinutes is the timeout-minutes GitHub gives a job that names none: a budget counted for a job
	// has to fit that one too.
	defaultJobMinutes = 360
	// The indentation of a workflow's own shape: a job's key under jobs:, a job's keys, a step's item, a step's
	// keys. A run: script's lines are deeper than a step's keys.
	workflowJobIndent     = 2
	workflowJobKeyIndent  = 4
	workflowStepIndent    = 6
	workflowStepKeyIndent = 8
	// The two kinds of command a step's and a job's timeout-minutes must have time for.
	workflowCurlKind    = "curl"
	workflowTimeoutKind = "timeout command"
)

// workflowKnownCurlFiles are the workflows that download with curl today (issue #434's rule, extended to the
// rest of them by issue #795): the "Infra tools" workflow, the "VM tools" workflow, ci.yml's lint-shell job and
// the scheduled security audit. Every workflow file is read, so one added later is checked without this list
// naming it; each of these must still hold a curl, so a scan that stopped finding them fails instead of passing
// over nothing.
var workflowKnownCurlFiles = []string{tofuWorkflow, vmToolsWorkflow, ciWorkflow, auditWorkflow}

// workflowFiles returns every workflow file of the repository, both .yml and .yaml, sorted: the checks cover a
// workflow added later without this test naming it (issue #795).
func workflowFiles(t *testing.T) []string {
	t.Helper()

	var files []string

	for _, pattern := range []string{"*.yml", "*.yaml"} {
		matches, err := filepath.Glob(filepath.Join(moduleRoot, workflowDir, pattern))
		if err != nil {
			t.Fatalf("list %s/%s: %v", workflowDir, pattern, err)
		}

		for _, match := range matches {
			files = append(files, filepath.Join(workflowDir, filepath.Base(match)))
		}
	}

	if len(files) == 0 {
		t.Fatalf("%s holds no workflow file, so nothing checks the downloads of the CI", workflowDir)
	}

	slices.Sort(files)

	return files
}

// workflowShellLoop is a shell loop of a run: script that can run a command more than once: the line it opens
// on, and that line's script text, which is the key its repeat is declared by.
type workflowShellLoop struct {
	line int
	text string
}

var (
	// workflowCurlCommand matches curl as a shell command: the word at the start of a command, or after a
	// separator, an opening bracket, a slash, a backtick or a quote, so /usr/bin/curl, `curl, "curl" and
	// 'curl' are all found, and a comment (the scan skips comment lines) and a URL are not.
	workflowCurlCommand = regexp.MustCompile("(^|[\\s;&|(/`\"'])curl[\"']?\\s")
	// workflowShellLoopPaired is a shell loop's opener that the scan pairs with its do: a for, while or until
	// that writes "; do" on the same line, which is how every loop of these workflows is written. It is matched
	// from where the opener's word starts, which can be anywhere a command starts, so a loop that opens mid-line,
	// as "... | while read x; do" does, is paired too. Its second group is the do it pairs. A C-style
	// "for ((...)); do" writes a ";" inside its opener and is not paired, so it is reported (issue #814).
	workflowShellLoopPaired = regexp.MustCompile(`^(for|while|until)\s[^;]*;\s*(do)(\s|$)`)
	// workflowTimeoutCommand starts a GNU timeout command, wherever a command can start: at the start of the
	// line, after a separator or a pipe, inside $(...) or (cd ... && ...), or in a case branch ("*.zip) timeout").
	workflowTimeoutCommand = regexp.MustCompile(`(^|[\s;&|()/])timeout\s`)
	// workflowDuration matches the duration GNU timeout reads: a number of seconds, or one with an s, m, h or d
	// unit.
	workflowDuration = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)([smhd]?)$`)
	// workflowJobKey is a job's key under jobs:, the name GitHub and needs: use.
	workflowJobKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// workflowCurlLoop is a shell loop that runs the counted commands of a job more than once: the loop's own line,
// which the job must still hold, and the passes it makes. The passes of nested loops multiply, and a command in
// a loop no declaration covers is reported rather than counted once, so a new loop cannot undercount a budget
// unseen.
type workflowCurlLoop struct {
	workflow string
	job      string
	line     string
	repeat   int
}

// workflowCurlLoops declares the repeats of the loops that hold counted commands - a curl, or a GNU timeout
// command in a step that runs a curl. A job whose counted command now runs inside a loop no declaration covers
// fails TestInfraWorkflowCurlBudgetsFitTheirTimeouts rather than being counted once; so does a declaration whose
// loop the job no longer holds.
var workflowCurlLoops = []workflowCurlLoop{
	// The three files of the signed SHA256SUMS, one pass per file.
	{workflow: tofuWorkflow, job: "verify-tofu-pins", line: `for f in "${sums}" "${sums}.sig" "${sums}.pem"; do`, repeat: 3},
	// cosign, gh and otelcol-contrib, one pass per architecture.
	{workflow: vmToolsWorkflow, job: "verify-pins", line: "for arch in amd64 arm64; do", repeat: 2},
}

// TestInfraWorkflowCurlBudgetsFitTheirTimeouts pins that the worst case of every curl, and the duration of every
// GNU timeout command, fits the step and the job that run them: a step's own timeout-minutes when it names one,
// and the job's, GitHub's 360 minutes when it names none. A command inside a shell loop runs once per pass, so
// it is counted that many times, nested loops multiplied (issue #795: without this, a raised download budget
// silently overruns the job that owns it, as verify-pins did until PR #792 raised it by hand).
//
// The GNU timeout commands are counted in a step only when that step also runs a curl: the budget this issue
// guards is the downloads', so a step that downloads nothing is outside it, and its loops (the 600 s check
// loops the scheduled security audit guards with SECONDS) need no declared repeat here. For the audit workflow
// alone, those steps' own timeouts are held by test/architecture's fit; no other workflow's are (issue #795).
func TestInfraWorkflowCurlBudgetsFitTheirTimeouts(t *testing.T) {
	t.Parallel()

	for _, workflow := range workflowFiles(t) {
		t.Run(filepath.Base(workflow), func(t *testing.T) {
			t.Parallel()

			for _, problem := range workflowCurlBudgetProblems(workflow, readRepoFile(t, workflow), workflowCurlLoops) {
				t.Error(problem)
			}
		})
	}
}

// workflowCurlSite is where in a workflow a line sits: the job and the step that hold it, with the
// timeout-minutes each names, whether the line is one of its step's run: script, and the shell loops of that
// script a command on the line runs inside.
type workflowCurlSite struct {
	job         string
	jobMinutes  int // defaultJobMinutes when the job names none
	jobTimed    bool
	step        string // "" for a step that names none, of an action or written as "- run: |"
	stepLine    int    // 0 until the workflow's first step
	stepMinutes int
	stepTimed   bool
	script      bool // a line of the step's run: script, the only lines a shell runs (issue #814)
	loops       []workflowShellLoop
}

// workflowCurlScan is what reading a workflow's shape gives: the site of every line by its number, and the
// problems of the shape itself, a timeout-minutes these checks cannot read.
type workflowCurlScan struct {
	sites    map[int]workflowCurlSite
	problems []string
}

// workflowCurlSites reads a workflow's jobs and steps by their indentation and returns the site of every line,
// by its number. A job's key sits under jobs: at two spaces, its own keys at four, a step's item at six and a
// step's keys at eight, so a script's lines are deeper than any of them and cannot read as a step or a job; a
// blank line and a comment change no structure. A step item is a step whether it names a name: or not, so a step
// written as "- run: |" or "- uses: ..." counts its loops and its timeout-minutes all the same. Only what these
// checks read is read: a job's and a step's timeout-minutes, the step a line belongs to, whether the line is one
// of the step's run: script, and the shell loops a command on it runs inside.
//
// A step's keys that open a block of their own - run: |, env:, with: - write that block's lines deeper than the
// keys, all at the same depth, so the depth alone cannot tell a run: script from the env: or with: beside it: the
// block a deeper line belongs to is the one the last such key of its step opened, and only run:'s is a script
// (issue #814). A key with a value on its own line, such as timeout-minutes: 5, opens no block. A run: key, also
// written in quotes, opens the script block whatever follows it on its line - a block indicator, an anchor, a tag,
// a comment or a command - and a command written there is the script's first line, continued on the deeper lines
// under it. A curl or a timeout command on a deeper line under any block key other than run:, env: and with:, or
// under none, sits where these checks cannot place it, so they report it rather than pass over it.
func workflowCurlSites(workflow, text string) workflowCurlScan {
	scan := workflowCurlScan{sites: make(map[int]workflowCurlSite)}

	var (
		inJobs  bool
		inSteps bool
		block   string // the step key whose block the step's deeper lines belong to, "" for none
		site    workflowCurlSite
	)

	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		indent := workflowIndentation(line)

		// Whether the line is one of a run: script, and the loops a command on it runs inside when it is.
		var (
			scriptLine bool
			lineLoops  []workflowShellLoop
		)

		scanScript := func(script string) {
			problems, loops, inside := workflowScriptLine(workflow, i+1, script, site.loops)
			scan.problems = append(scan.problems, problems...)
			site.loops, lineLoops, scriptLine = loops, inside, true
		}

		// stepKey reads one of a step's keys, written at a step's key depth or after its item's "- ": a key that
		// opens a block names the block the step's deeper lines belong to; a run: always opens the script block,
		// and a command on its own line is the script's first line.
		stepKey := func(entry string) {
			key, value, ok := strings.Cut(entry, ":")
			if !ok {
				return
			}

			key, value = strings.Trim(strings.TrimSpace(key), `"'`), workflowKeyValue(value)
			opens := value == "" || strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">")

			switch {
			case key == "run":
				block = key

				if !opens {
					scanScript(value)
				}
			case opens:
				block = key
			}
		}

		switch {
		case trimmed == "", strings.HasPrefix(trimmed, "#"):
			// A blank line and a comment hold nothing of the workflow's shape: the site around them stands.

		case site.stepLine != 0 && indent > workflowStepKeyIndent:
			// Deeper than a step's keys: a line of the block its last block key opened. Only a run: script's
			// line is where a curl and a timeout command run; an env: or a with: value runs nothing, and
			// neither its done nor its timeout is read (issue #814). Under any other key, or none, a curl or a
			// timeout command is reported: the scan cannot tell whether a shell runs it.
			switch block {
			case "run":
				scanScript(trimmed)
			case "env", "with":
			default:
				if workflowCurlCommand.MatchString(trimmed) || workflowTimeoutCommand.MatchString(trimmed) {
					under := "no key that opens a block"
					if block != "" {
						under = "its " + block + ": key"
					}

					scan.problems = append(scan.problems, fmt.Sprintf("%s:%d: %s writes a curl or a timeout command deeper than %s, which is no run: script, so these checks cannot place it in one and count its budget: write it in the step's run: script (issue #814): %s",
						workflow, i+1, workflowStepLabel(site), under, trimmed))
				}
			}

		case indent == 0:
			// The workflow's own keys: jobs: opens the part these checks read, and no other key does.
			inJobs = trimmed == "jobs:"
			inSteps = false

		case !inJobs:
			// Above the jobs: nothing these checks read.

		case indent == workflowJobIndent:
			if job, ok := strings.CutSuffix(trimmed, ":"); ok && workflowJobKey.MatchString(job) {
				site = workflowCurlSite{job: job, jobMinutes: defaultJobMinutes}
				inSteps, block = false, ""
			}

		case site.job == "":
			// Under jobs:, above the first job: nothing these checks read.

		case indent == workflowJobKeyIndent:
			// A job's own key ends the block of its last step: nothing deeper than it is that step's script.
			block = ""
			key, value, _ := strings.Cut(trimmed, ":")

			switch strings.TrimSpace(key) {
			case "timeout-minutes":
				minutes, ok := workflowPositiveInt(value)
				if !ok {
					scan.problems = append(scan.problems, fmt.Sprintf("%s:%d: job %s sets timeout-minutes %q, which is no positive whole number of minutes, so nothing counts its budget against it (issue #795)", workflow, i+1, site.job, strings.TrimSpace(value)))

					continue
				}

				site.jobMinutes, site.jobTimed = minutes, true
			case "steps":
				inSteps = true
			}

		case indent == workflowStepIndent && inSteps:
			if item, ok := strings.CutPrefix(trimmed, "- "); ok {
				site.step, site.stepLine = workflowStepName(item), i+1
				site.stepMinutes, site.stepTimed, site.loops = 0, false, nil
				block = ""

				stepKey(item)
			}

		case indent == workflowStepKeyIndent && site.stepLine != 0:
			stepKey(trimmed)

			if key, value, ok := strings.Cut(trimmed, ":"); ok && strings.TrimSpace(key) == "timeout-minutes" {
				minutes, ok := workflowPositiveInt(value)
				if !ok {
					scan.problems = append(scan.problems, fmt.Sprintf("%s:%d: %s sets timeout-minutes %q, which is no positive whole number of minutes, so nothing counts its budget against it (issue #795)", workflow, i+1, workflowStepLabel(site), strings.TrimSpace(value)))

					continue
				}

				site.stepMinutes, site.stepTimed = minutes, true
			}
		}

		stored := site
		stored.script = scriptLine
		stored.loops = slices.Clone(site.loops)

		if scriptLine {
			stored.loops = lineLoops
		}

		scan.sites[i+1] = stored
	}

	return scan
}

// workflowScriptLine reads one line of a run: script: the problems of a loop these checks cannot pair, the loops
// still open after the line, and the loops a command on the line runs inside. It reads the line's code, the line
// with its quoted text blanked and its trailing comment cut (workflowShellCode), so a done or a for inside a string
// or a comment is no command. A for, while or until that starts a command and is not paired with its "; do" on the
// line - continued on a backslash, a C-style for, a do: on the next line - and a command that starts with the
// word do outside such a pair are reported: the scan would count one pass of the loop (issue #814).
//
// The line's loop opens and closes are walked in the order it writes them (issue #814): a done closes the
// innermost loop open at that point, so a loop that opens and closes on the line ("for a in x y; do curl ...;
// done") holds the line's command and no later line's, and a command on a line that closes a loop opened above it
// ("done") or opens one ("... | while read x; do") is outside the first and inside the second. A command on a line
// that closes a loop of its own and then writes another command after the done is counted inside that loop all
// the same: more passes, never fewer.
func workflowScriptLine(workflow string, line int, script string, open []workflowShellLoop) (problems []string, loops, inside []workflowShellLoop) {
	code := workflowShellCode(script)

	type loopEvent struct {
		at    int
		opens bool // a paired opener; a done otherwise
	}

	var (
		events  []loopEvent
		pairDos = make(map[int]bool)
	)

	for _, at := range workflowCommandWords(code, "for", "while", "until") {
		match := workflowShellLoopPaired.FindStringSubmatchIndex(code[at:])
		if match == nil {
			reason := "writes no \"; do\" on its line that these checks can pair it with"
			if strings.HasSuffix(strings.TrimSpace(code), `\`) {
				reason = "continues on a backslash to the next line, which these checks cannot pair with its do:"
			}

			problems = append(problems, fmt.Sprintf("%s:%d: a shell loop's opener %s, so they would count one pass of it: write the loop as \"for ...; do\" on one line (issue #814): %s", workflow, line, reason, script))

			continue
		}

		pairDos[at+match[4]] = true
		events = append(events, loopEvent{at: at, opens: true})
	}

	for _, at := range workflowCommandWords(code, "do") {
		if !pairDos[at] {
			problems = append(problems, fmt.Sprintf("%s:%d: a shell loop writes its do: on a line of its own, which these checks cannot pair with its opener, so they would count one pass of it: write the loop as \"...; do\" (issue #814): %s", workflow, line, script))
		}
	}

	for _, at := range workflowCommandWords(code, "done") {
		events = append(events, loopEvent{at: at})
	}

	slices.SortStableFunc(events, func(a, b loopEvent) int { return a.at - b.at })

	loops = slices.Clone(open)

	var closedHere []workflowShellLoop

	for _, event := range events {
		switch {
		case event.opens:
			loops = append(loops, workflowShellLoop{line: line, text: script})
		case len(loops) > 0:
			if innermost := loops[len(loops)-1]; innermost.line == line {
				closedHere = append(closedHere, innermost)
			}

			loops = loops[:len(loops)-1]
		}
	}

	return problems, loops, append(slices.Clone(loops), closedHere...)
}

// workflowCommandStart are the characters after which a shell command can start: whitespace, a separator, a pipe,
// an opening bracket or a backtick. A word after then, do, else, ! or time follows whitespace, so it is found too.
const workflowCommandStart = " \t;&|({`"

// workflowCommandWords returns where each of the words starts a command in a line's code: at the line's start or
// after a workflowCommandStart character, followed by the line's end, whitespace, a separator or a bracket. It
// reads more than a shell would - "echo wait for it" holds a for - which reports a loop that is none rather than
// pass over one that is.
func workflowCommandWords(code string, words ...string) []int {
	var starts []int

	for at := range len(code) {
		if at > 0 && !strings.ContainsRune(workflowCommandStart, rune(code[at-1])) {
			continue
		}

		for _, word := range words {
			if !strings.HasPrefix(code[at:], word) {
				continue
			}

			if end := at + len(word); end == len(code) || strings.ContainsRune(" \t;&|()`", rune(code[end])) {
				starts = append(starts, at)
			}
		}
	}

	return starts
}

// workflowShellCode returns a script line's code: the line as long as it is, with the text inside single and
// double quotes and each character a backslash escapes blanked to "_", and nothing from a comment's "#" on. A
// backtick or a $( inside double quotes opens code again until it closes. A backslash that ends the line is kept,
// so a continued line still reads as one. The line is read alone: a string or a substitution that spans lines is
// read line by line, as the scan's limits in doc.go say.
func workflowShellCode(line string) string {
	const (
		code      = iota // the line's own code, a backtick's or a $( substitution's
		single           // inside '...'
		double           // inside "..."
		backtick         // inside `...`
		substProc        // inside $(...)
	)

	var (
		out   = []byte(line)
		stack = []int{code}
		depth []int // the open brackets of each $( substitution
	)

	for i := 0; i < len(line); i++ {
		state := stack[len(stack)-1]
		c := line[i]

		switch {
		case state == single:
			if c == '\'' {
				stack = stack[:len(stack)-1]
			} else {
				out[i] = '_'
			}
		case c == '\\':
			if i+1 < len(line) {
				i++
				out[i] = '_'
			}
		case state == double && c == '"':
			stack = stack[:len(stack)-1]
		case c == '`' && state == backtick:
			stack = stack[:len(stack)-1]
		case c == '`':
			stack = append(stack, backtick)
		case c == '$' && i+1 < len(line) && line[i+1] == '(':
			stack, depth = append(stack, substProc), append(depth, 0)
			i++
		case state == double:
			out[i] = '_'
		case c == '\'':
			stack = append(stack, single)
		case c == '"':
			stack = append(stack, double)
		case c == '#' && (i == 0 || strings.ContainsRune(workflowCommandStart, rune(line[i-1]))):
			return string(out[:i])
		case state == substProc && c == '(':
			depth[len(depth)-1]++
		case state == substProc && c == ')':
			if depth[len(depth)-1] == 0 {
				stack, depth = stack[:len(stack)-1], depth[:len(depth)-1]
			} else {
				depth[len(depth)-1]--
			}
		}
	}

	return string(out)
}

// workflowKeyValue returns a step key's value as the scan reads it: without the anchors (&a) and tags (!!str)
// written before it, and empty when only a comment follows them.
func workflowKeyValue(value string) string {
	value = strings.TrimSpace(value)

	for strings.HasPrefix(value, "&") || strings.HasPrefix(value, "!") {
		_, value, _ = strings.Cut(value, " ")
		value = strings.TrimSpace(value)
	}

	if strings.HasPrefix(value, "#") {
		return ""
	}

	return value
}

// workflowStepName returns a step item's name, which its - name: writes, and "" for a step that names none: an
// action's step and one written as "- run: |" hold no name of their own.
func workflowStepName(item string) string {
	if name, ok := strings.CutPrefix(strings.TrimSpace(item), "name:"); ok {
		return strings.TrimSpace(name)
	}

	return ""
}

// workflowStepLabel names a step for a message: its name when it writes one, and the line that opens it when it
// does not.
func workflowStepLabel(site workflowCurlSite) string {
	if site.step != "" {
		return fmt.Sprintf("step %q", site.step)
	}

	return fmt.Sprintf("step at line %d", site.stepLine)
}

// workflowPositiveInt reads a timeout-minutes value and reports whether it is a positive whole number of
// minutes.
func workflowPositiveInt(value string) (int, bool) {
	minutes, err := strconv.Atoi(strings.TrimSpace(value))

	return minutes, err == nil && minutes > 0
}

// workflowCurlFlagProblems returns one problem per flag a curl of the workflow lacks, sets wrongly or gives
// twice, and nothing when each of its curls is sound.
func workflowCurlFlagProblems(workflow, text string) []string {
	var problems []string

	for _, call := range workflowCurlLines(text) {
		problems = append(problems, workflowCurlCallFlagProblems(workflow, call)...)
	}

	return problems
}

// workflowCurlFlags are the flags these checks read. curl uses the last occurrence of a flag it is given twice,
// so a curl that writes one twice is reported: the earlier one reads as a setting that holds, and is dead.
var workflowCurlFlags = []string{"--proto", "--connect-timeout", "--max-time", "--retry", "--retry-max-time"}

// workflowCurlCallFlagProblems checks one curl's flags: --proto '=https' and --tlsv1.2, so a redirect cannot
// downgrade a download to http or to an older TLS, and --connect-timeout and --max-time, each a positive number
// of seconds, so a stalled download ends by curl's own error instead of holding the job until its
// timeout-minutes (issue #434). --retry is what makes --retry-max-time a budget, so a curl that retries must set
// it, and a curl that does not retry must not set it: the flag then reads as a retry that is not enabled (issue
// #795).
func workflowCurlCallFlagProblems(workflow string, call workflowCurl) []string {
	var problems []string

	where := fmt.Sprintf("%s:%d", workflow, call.line)
	args := strings.Fields(call.text)

	for _, flag := range workflowCurlFlags {
		if values := curlFlagValues(args, flag); len(values) > 1 {
			problems = append(problems, fmt.Sprintf("%s: curl gives %s %d times, and curl uses the last one, so the earlier one reads as a setting that holds and does not: %s (issue #795)", where, flag, len(values), call.text))
		}
	}

	if value, ok := curlFlagValue(args, "--proto"); !ok {
		problems = append(problems, fmt.Sprintf("%s: curl holds no --proto '=https', so a redirect could downgrade the download to http: %s (issue #795)", where, call.text))
	} else if strings.Trim(value, `'"`) != "=https" {
		problems = append(problems, fmt.Sprintf("%s: curl sets --proto %q, want '=https', so a redirect could downgrade the download to http: %s (issue #795)", where, value, call.text))
	}

	if !slices.Contains(args, "--tlsv1.2") {
		problems = append(problems, fmt.Sprintf("%s: curl holds no --tlsv1.2, so its download would accept a server that falls back to an older TLS: %s (issue #795)", where, call.text))
	}

	retrying := false

	if attempts, ok := curlFlagValue(args, "--retry"); ok {
		if count, err := strconv.Atoi(attempts); err != nil || count <= 0 {
			problems = append(problems, fmt.Sprintf("%s: curl sets --retry %q, want a positive number of attempts: %s", where, attempts, call.text))
		} else {
			retrying = true
		}
	}

	switch budget, ok := curlFlagValue(args, "--retry-max-time"); {
	case !ok && retrying:
		problems = append(problems, fmt.Sprintf("%s: curl retries with --retry and holds no --retry-max-time, so a download that keeps failing would repeat for as long as the socket allows: %s (issue #795)", where, call.text))
	case ok && !retrying:
		problems = append(problems, fmt.Sprintf("%s: curl sets --retry-max-time %q without --retry, where curl never retries, so the flag reads as a retry budget that is not enabled: %s (issue #795)", where, budget, call.text))
	case ok:
		if seconds, err := strconv.Atoi(budget); err != nil || seconds <= 0 {
			problems = append(problems, fmt.Sprintf("%s: curl sets --retry-max-time %q, want a positive number of seconds: %s", where, budget, call.text))
		}
	}

	for _, flag := range []string{"--connect-timeout", "--max-time"} {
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

// workflowCurlSeconds reads a curl flag's positive number of seconds.
func workflowCurlSeconds(args []string, flag string) (int, bool) {
	value, ok := curlFlagValue(args, flag)
	if !ok {
		return 0, false
	}

	seconds, err := strconv.Atoi(value)

	return seconds, err == nil && seconds > 0
}

// workflowCurlWorstCase returns the longest one call of a curl can run before it gives up on its own: --max-time
// alone when it does not retry, and --max-time plus --retry-max-time when it does, because the last attempt may
// start just before the retry budget runs out and then take a full --max-time. curl's backoff sleeps between
// attempts are outside that sum, and the margin each workflow's timeout leaves absorbs them. --connect-timeout is
// not added: it bounds one connection attempt, which --max-time bounds as part of the whole transfer.
func workflowCurlWorstCase(call workflowCurl) (int, bool) {
	args := strings.Fields(call.text)

	worst, ok := workflowCurlSeconds(args, "--max-time")
	if !ok {
		return 0, false
	}

	attempts, retrying := curlFlagValue(args, "--retry")
	if !retrying {
		return worst, true
	}

	if count, err := strconv.Atoi(attempts); err != nil || count <= 0 {
		return 0, false
	}

	retryBudget, ok := workflowCurlSeconds(args, "--retry-max-time")
	if !ok {
		return 0, false
	}

	return worst + retryBudget, true
}

// workflowBudgetItem is one command of a workflow that a step's and a job's timeout-minutes must have time for:
// a curl, whose own flags bound it, or a GNU timeout command, whose duration bounds the check it wraps.
type workflowBudgetItem struct {
	line    int
	text    string
	kind    string
	seconds int
	problem string // why its duration cannot be counted, "" when it can
}

// workflowBudgetItems returns the commands a workflow text's steps must have time for, in the order the file
// writes them: every curl, and every GNU timeout command. A comment line runs nothing, so no command of it is
// counted.
func workflowBudgetItems(text string) []workflowBudgetItem {
	var items []workflowBudgetItem

	for _, call := range workflowCurlLines(text) {
		item := workflowBudgetItem{line: call.line, text: call.text, kind: workflowCurlKind}

		seconds, ok := workflowCurlWorstCase(call)
		if !ok {
			item.problem = "this curl's --max-time, and its --retry-max-time when it retries, is not a positive number of seconds, so its worst case cannot be counted (issue #795)"
		}

		item.seconds = seconds
		items = append(items, item)
	}

	items = append(items, workflowTimeoutCalls(text)...)

	slices.SortStableFunc(items, func(a, b workflowBudgetItem) int {
		if a.line != b.line {
			return a.line - b.line
		}

		return strings.Compare(a.text, b.text)
	})

	return items
}

// workflowTimeoutCalls returns the GNU timeout commands a workflow's run: scripts wrap their tools in, each with
// the duration it hands timeout: the command's first form at the start of a line, after a separator, a pipe or a
// bracket, and in a case branch.
func workflowTimeoutCalls(text string) []workflowBudgetItem {
	var items []workflowBudgetItem

	for _, command := range workflowCommands(text) {
		for _, match := range workflowTimeoutCommand.FindAllStringIndex(command.text, -1) {
			args := strings.Fields(command.text[match[1]:])
			item := workflowBudgetItem{line: command.line, text: command.text, kind: workflowTimeoutKind}

			seconds, ok := workflowTimeoutSeconds(args)
			if !ok {
				item.problem = "this timeout command's duration is no positive number of seconds with a suffix, so its budget cannot be counted (issue #795)"
			}

			item.seconds = seconds
			items = append(items, item)
		}
	}

	return items
}

// workflowTimeoutSeconds reads the duration a GNU timeout command is given from its arguments, the tokens after
// the command's own name: a bare number of seconds, or one with an s, m, h or d unit. -k and --kill-after add
// their own duration, because timeout may then wait that much longer before it kills the child; -s and --signal
// are skipped with their signal, as are --preserve-status, --foreground and --verbose, which take no duration.
func workflowTimeoutSeconds(args []string) (int, bool) {
	total := 0

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-k" || arg == "--kill-after":
			if i+1 >= len(args) {
				return 0, false
			}

			seconds, ok := workflowDurationSeconds(args[i+1])
			if !ok {
				return 0, false
			}

			total += seconds
			i++
		case strings.HasPrefix(arg, "--kill-after="):
			seconds, ok := workflowDurationSeconds(strings.TrimPrefix(arg, "--kill-after="))
			if !ok {
				return 0, false
			}

			total += seconds
		case arg == "-s" || arg == "--signal":
			i++
		case strings.HasPrefix(arg, "-"):
			// An option these checks read no duration from: --signal's signal is skipped with it, and
			// --preserve-status, --foreground and --verbose take none.
		default:
			seconds, ok := workflowDurationSeconds(arg)
			if !ok {
				return 0, false
			}

			return total + seconds, true
		}
	}

	return 0, false
}

// workflowDurationSeconds reads a GNU timeout duration as a whole number of seconds, rounding up a fraction of
// one: 10m is 600, 60 is 60, and 1.5s is 2.
func workflowDurationSeconds(duration string) (int, bool) {
	match := workflowDuration.FindStringSubmatch(strings.TrimSpace(duration))
	if match == nil {
		return 0, false
	}

	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil || value <= 0 {
		return 0, false
	}

	multiplier := 1

	switch match[2] {
	case "m":
		multiplier = 60
	case "h":
		multiplier = 60 * 60
	case "d":
		multiplier = 24 * 60 * 60
	}

	return int(math.Ceil(value * float64(multiplier))), true
}

// workflowCurlBudgetProblems returns one problem per curl and timeout command whose worst case does not fit the
// step or the job that runs it, per loop no declared repeat covers, and per declaration whose loop its job no
// longer holds; nothing when every budget fits. The sums are per step and per job, strictly below the timeout: a
// step's timeout that fires ends the job and skips every step after it, so a budget that reaches it is a budget
// that has already failed. A step's sum names its curls' worst cases and its timeout commands' durations
// separately, so a step that outran its budget says which of the two outran it. A step's GNU timeout commands
// are counted only when the step also runs a curl, because the budget this guards is the downloads': a step with
// a timeout command and no curl is counted for nothing, its loops included, so it needs no declared repeat.
func workflowCurlBudgetProblems(workflow, text string, loops []workflowCurlLoop) []string {
	var problems []string

	scan := workflowCurlSites(workflow, text)
	problems = append(problems, scan.problems...)

	lines := strings.Split(text, "\n")

	type stepKey struct {
		job  string
		line int
	}

	// A step's GNU timeout commands are counted only in a step that also runs a curl: the budget the issue
	// guards is the downloads', and the timeouts of the steps that download nothing are held by
	// test/architecture's fit for the audit workflow (issue #795). So a step that holds a timeout command and no
	// curl is outside this check, and so are its loops: a loop needs a declared repeat only when it encloses a
	// counted command.
	curlSteps := make(map[stepKey]bool)

	for _, item := range workflowBudgetItems(text) {
		if item.kind != workflowCurlKind {
			continue
		}

		if site, ok := scan.sites[item.line]; ok && site.job != "" && site.script {
			curlSteps[stepKey{job: site.job, line: site.stepLine}] = true
		}
	}

	declared := make(map[string]workflowCurlLoop)

	for _, loop := range loops {
		if loop.workflow != workflow {
			continue
		}

		declared[workflowLoopKey(loop.job, loop.line)] = loop

		if !workflowJobHolds(lines, scan.sites, loop.job, loop.line) {
			problems = append(problems, fmt.Sprintf("%s: job %s no longer holds the loop %q its repeat of %d is declared for in workflowCurlLoops, so the budget would count passes the job does not make: declare the loop the job runs now (issue #795)",
				workflow, loop.job, loop.line, loop.repeat))
		}
	}

	var (
		stepOrder      []stepKey
		stepSite       = make(map[stepKey]workflowCurlSite)
		stepCurlSum    = make(map[stepKey]int)
		stepTimeoutSum = make(map[stepKey]int)
		jobOrder       []string
		jobSite        = make(map[string]workflowCurlSite)
		jobCurlSum     = make(map[string]int)
		jobTimeoutSum  = make(map[string]int)
		undeclared     = make(map[string]bool)
	)

	for _, item := range workflowBudgetItems(text) {
		site, ok := scan.sites[item.line]
		if !ok || site.job == "" {
			problems = append(problems, fmt.Sprintf("%s:%d: this %s sits outside every job these checks read, so nothing counts its budget: %s (issue #795)",
				workflow, item.line, item.kind, item.text))

			continue
		}

		if !site.script {
			// Inside a job but on no line of a run: script - an env: or a with: value, a job's or a step's key:
			// no shell runs it, so it is no command of the step's budget (issue #814).
			continue
		}

		if item.kind == workflowTimeoutKind && !curlSteps[stepKey{job: site.job, line: site.stepLine}] {
			// No curl of the step this timeout command sits in: nothing of it is counted, so neither its own
			// duration nor an unreadable one is reported, and no loop it runs in needs a declared repeat.
			continue
		}

		passes := 1

		loopless := true

		for _, loop := range site.loops {
			key := workflowLoopKey(site.job, loop.text)

			repeat, covered := declared[key]
			if !covered {
				if !undeclared[key] {
					undeclared[key] = true

					problems = append(problems, fmt.Sprintf("%s:%d: job %s runs a %s inside the shell loop at line %d (%q) and workflowCurlLoops declares no repeat for that loop, so the budget would count one pass of a loop that makes more: declare the loop's repeat there (issue #795)",
						workflow, loop.line, site.job, item.kind, loop.line, loop.text))
				}

				loopless = false

				continue
			}

			passes *= repeat.repeat
		}

		if !loopless {
			continue
		}

		if item.problem != "" {
			problems = append(problems, fmt.Sprintf("%s:%d: %s: %s", workflow, item.line, item.problem, item.text))

			continue
		}

		if _, counted := jobSite[site.job]; !counted {
			jobOrder = append(jobOrder, site.job)
			jobSite[site.job] = site
		}

		if item.kind == workflowCurlKind {
			jobCurlSum[site.job] += item.seconds * passes
		} else {
			jobTimeoutSum[site.job] += item.seconds * passes
		}

		if site.stepLine == 0 {
			continue
		}

		key := stepKey{job: site.job, line: site.stepLine}
		if _, counted := stepSite[key]; !counted {
			stepOrder = append(stepOrder, key)
			stepSite[key] = site
		}

		if item.kind == workflowCurlKind {
			stepCurlSum[key] += item.seconds * passes
		} else {
			stepTimeoutSum[key] += item.seconds * passes
		}
	}

	for _, key := range stepOrder {
		site := stepSite[key]
		if !site.stepTimed {
			continue
		}

		limit := site.stepMinutes * 60

		if sum := stepCurlSum[key] + stepTimeoutSum[key]; sum >= limit {
			problems = append(problems, fmt.Sprintf("%s: job %s, %s: its curls' worst cases add up to %d s and its timeout commands to %d s, %d s together (times the passes of the loops they run in), not below its timeout-minutes of %d, %d s: a download or a check that stalls would outlast the step, whose timeout ends the job and skips every step after it (issue #795)",
				workflow, key.job, workflowStepLabel(site), stepCurlSum[key], stepTimeoutSum[key], sum, site.stepMinutes, limit))
		}
	}

	for _, job := range jobOrder {
		site := jobSite[job]
		limit := site.jobMinutes * 60

		if sum := jobCurlSum[job] + jobTimeoutSum[job]; sum >= limit {
			ceiling := "its timeout-minutes"
			if !site.jobTimed {
				ceiling = "the timeout-minutes GitHub gives a job that names none"
			}

			problems = append(problems, fmt.Sprintf("%s: job %s: its curls' worst cases add up to %d s and its timeout commands to %d s, %d s together (times the passes of the loops they run in), not below %s of %d minutes, %d s: a download or a check that stalls would run into the job's timeout and lose what the job did (issue #795)",
				workflow, job, jobCurlSum[job], jobTimeoutSum[job], sum, ceiling, site.jobMinutes, limit))
		}
	}

	return problems
}

// workflowLoopKey is the key a loop's repeat is declared by: the job that runs it, and the line that opens it.
func workflowLoopKey(job, line string) string {
	return job + "\x00" + line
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
// each case changes: a curl missing one flag, a curl that retries without a budget and one that sets a budget
// without retrying, a flag given twice, a step or job whose budget its curl or its timeout command overruns, a
// step that names no name and one whose timeout-minutes is no number, a loop's repeat that turns a budget that
// fits into one that does not, loops nested and undeclared, a loop that opens mid-line, a timeout command in a
// step that runs no curl (counted for nothing, so neither its loop nor its duration is reported), a curl written
// as /usr/bin/curl or inside backticks, a loop that opens and closes on one line, a loop whose opener continues on
// a backslash, a step whose env: or with: block sits beside its run: script, a loop that writes its do: on a line of
// its own, a run: behind an anchor, a tag or a comment, with its key in quotes, as a block scalar that strips its
// last newline or with its command on the key's line, a run: command whose script continues under an env: block, a
// curl deeper than a key that is no run:, a loop opener that continues on a backslash after then, after a semicolon
// or inside backticks, a do: with a command or a comment on its line, a C-style loop, a done inside a string or a
// trailing comment, a --retry that is no number of attempts and a --retry-max-time that is no number of seconds
// (issue #814), a loop opener after a ${#..} length, an ANSI-C string or a string the previous line opened, a loop
// inside a bash -c string, a done written as an argument, in a heredoc body or as a case pattern, a timeout command
// or a curl deeper than a key that is no run: (anchored or not), a run: whose command starts on its key's line with
// a deeper continuation, a folded run:, a run: written as one YAML-quoted line, a curl in a step's flow mapping, a
// curl command under a with: key, and a step's timeout-minutes written in quotes (issue #814), and a curl outside
// every job. Each case must report the fault it is about, and the workflow that holds every flag and fits both of
// its budgets must report nothing.
func TestWorkflowCurlChecksBite(t *testing.T) {
	t.Parallel()

	const (
		curl  = `curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --connect-timeout 20 --max-time 100 --retry-max-time 100 -o "${RUNNER_TEMP}/tool" "https://example.com/tool"`
		loop  = "for arch in amd64 arm64; do"
		inner = "for format in markdown json pdf; do"
		// inLine is a loop that opens and closes on the line it writes its command on: the command it holds runs
		// twice, and the lines after it run once (issue #814).
		inLine = "for a in x y; do " + curl + "; done"
		// plainCurl is the same curl with no quote in its flags: a workflow may hold it in a value YAML writes in
		// quotes - a one-line run: or a step's flow mapping - where a double quote inside the value would end the
		// scalar before its time (issue #814).
		plainCurl = `curl -fsSL --proto '=https' --tlsv1.2 --retry 3 --connect-timeout 20 --max-time 100 --retry-max-time 100 -o tool https://example.com/tool`
		// plainInline is a loop that opens and closes on the line it writes plainCurl on.
		plainInline = "for a in x y; do " + plainCurl + "; done"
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
			name:      "retry without retry-max-time",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, " --retry-max-time 100", "", 1)),
			flagCheck: true,
			want:      []string{"--retry", "no --retry-max-time"},
		},
		{
			name:      "retry-max-time without retry",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, " --retry 3", "", 1)),
			flagCheck: true,
			want:      []string{"--retry-max-time", "not enabled"},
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
			want:      []string{"--max-time", "positive number of seconds"},
		},
		{
			name:      "connect-timeout is not a number of seconds",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, "--connect-timeout 20", "--connect-timeout later", 1)),
			flagCheck: true,
			want:      []string{"--connect-timeout", "positive number of seconds"},
		},
		{
			name:      "max-time given twice",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, "--max-time 100", "--max-time 100 --max-time 40", 1)),
			flagCheck: true,
			want:      []string{"--max-time 2 times"},
		},
		{
			name:      "curl written as /usr/bin/curl",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(strings.Replace(curl, " --tlsv1.2", "", 1), "curl ", "/usr/bin/curl ", 1)),
			flagCheck: true,
			want:      []string{"--tlsv1.2"},
		},
		{
			name:      "curl written inside backticks",
			workflow:  workflowCurlFixture("10", "5", "tool=\"`"+strings.Replace(curl, " --tlsv1.2", "", 1)+"`\""),
			flagCheck: true,
			want:      []string{"--tlsv1.2"},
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
			name:        "two curls add up past the step's budget",
			workflow:    workflowCurlFixture("10", "5", curl, curl),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "400", "300"},
		},
		{
			name:        "timeout command adds to the step's budget",
			workflow:    workflowCurlFixture("10", "5", curl, `timeout 10m "${RUNNER_TEMP}/tool" image --download-db-only`),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 200 s", "timeout commands to 600 s", "800", "300"},
		},
		{
			name:        "kill-after adds to the timeout's duration",
			workflow:    workflowCurlFixture("10", "5", curl, "timeout -k 1m 5m sleep 60"),
			budgetCheck: true,
			want:        []string{"timeout commands to 360 s", "300"},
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
			want:        []string{"declares no repeat", "for arch in amd64 arm64; do"},
		},
		{
			name:        "second loop not declared",
			workflow:    workflowCurlFixture("10", "30", loop, curl, "done", inner, curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{"declares no repeat", "for format in markdown json pdf; do"},
		},
		{
			name:        "nested loop repeats multiply",
			workflow:    workflowCurlFixture("30", "10", loop, inner, curl, "done", "done"),
			loops:       append(slices.Clone(declared), workflowCurlLoop{workflow: "test.yml", job: "build", line: inner, repeat: 3}),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "1200", "600"},
		},
		{
			name:        "loop that opens mid-line is counted",
			workflow:    workflowCurlFixture("10", "5", "printf '%s\\n' arch | while read -r name; do", curl, "done"),
			loops:       []workflowCurlLoop{{workflow: "test.yml", job: "build", line: "printf '%s\\n' arch | while read -r name; do", repeat: 2}},
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "400", "300"},
		},
		{
			// The loop opens and closes on its own line: its curl runs twice, and the curl written after it runs
			// once, so the step's curls are 600 s, not the 800 s a repeat that leaks past the line's done: gives
			// it (issue #814).
			name:        "loop that opens and closes on one line leaks no repeat",
			workflow:    workflowCurlFixture("15", "5", inLine, curl),
			loops:       []workflowCurlLoop{{workflow: "test.yml", job: "build", line: inLine, repeat: 2}},
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// A loop whose opener continues on a backslash writes no "; do" on the line it opens on, so nothing
			// pairs it: the check must report it rather than count the loop once (issue #814).
			name:        "loop opener continued with a backslash",
			workflow:    workflowCurlFixture("10", "5", "for arch in amd64 \\", "  arm64; do", curl, "done"),
			budgetCheck: true,
			want:        []string{"backslash", "one pass"},
		},
		{
			// A step's env: and with: blocks write their values deeper than the step's keys, as a run: script's
			// lines do: only the run: block is a script, so neither block changes what the step's budget counts,
			// and this step is the same as the one without its env: block, which reports nothing (issue #814).
			name:        "env block beside the run script is no script line",
			workflow:    workflowCurlKeyedFixture("10", "10", "env", []string{"NOTE: done", "TIMEOUT: timeout 10m"}, loop, curl, "done"),
			loops:       declared,
			budgetCheck: true,
		},
		{
			// The same for a with: block, which sits beside a run: script at the same depth (issue #814).
			name:        "with block beside the run script is no script line",
			workflow:    workflowCurlKeyedFixture("10", "10", "with", []string{"NOTE: done", "TIMEOUT: timeout 10m"}, loop, curl, "done"),
			loops:       declared,
			budgetCheck: true,
		},
		{
			// The do: of a loop on a line of its own cannot be paired with its opener, so the loop would be
			// counted once: the check reports it instead (issue #814).
			name:        "do on a line of its own",
			workflow:    workflowCurlFixture("10", "5", "for arch in amd64 arm64", "do", curl, "done"),
			budgetCheck: true,
			want:        []string{"do: on a line of its own", "one pass"},
		},
		{
			// A run: whose block opens behind an anchor still runs a script: the anchor is no part of the block's
			// lines, and a scan that reads the key's value alone finds no script there and counts nothing (issue
			// #814).
			name:        "run with an anchor",
			workflow:    workflowCurlStepFixture("10", "3", []string{"run: &a |"}, []string{curl}),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to"},
		},
		{
			// The same for a tag on the key's line (issue #814).
			name:        "run with a tag",
			workflow:    workflowCurlStepFixture("10", "3", []string{"run: !!str |"}, []string{curl}),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to"},
		},
		{
			// The same for a comment on the key's line, which holds no script of its own: the script is on the
			// lines under it (issue #814).
			name:        "run with a comment on its line",
			workflow:    workflowCurlStepFixture("10", "3", []string{"run: # download"}, []string{curl}),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to"},
		},
		{
			// The same for the key written in quotes, which names the same run: (issue #814).
			name:        "run key in quotes",
			workflow:    workflowCurlStepFixture("10", "3", []string{`"run": |`}, []string{curl}),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to"},
		},
		{
			// The same for a block scalar that strips its last newline: |- opens a block as | does (issue #814).
			name:        "run as a block scalar that strips its last newline",
			workflow:    workflowCurlStepFixture("10", "3", []string{"run: |-"}, []string{curl}),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to"},
		},
		{
			// A run: whose command starts on its own line is that one-line script, and the curl on it runs and
			// counts (issue #814).
			name:        "run command on the key's own line",
			workflow:    workflowCurlStepFixture("10", "3", []string{"run: " + curl}, nil),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to"},
		},
		{
			// An env: block beside a run: whose command starts on the key's own line: the lines under the run:
			// are that script's continuation lines, whatever block the keys before it opened (issue #814).
			name: "run command after an env block continues under it",
			workflow: workflowCurlStepFixture("10", "3",
				[]string{"env:", "  NOTE: start", "run: echo start"}, []string{curl}),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to"},
		},
		{
			// The env: block's own timeout command is no script line, so the step's budget counts its curl alone:
			// 400 s of it over the step's 3 minutes, and 0 s of timeout commands (issue #814).
			name:        "env block beside a run script the step outruns",
			workflow:    workflowCurlKeyedFixture("10", "3", "env", []string{"NOTE: done", "TIMEOUT: timeout 10m"}, loop, curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s", "timeout commands to 0 s"},
		},
		{
			// The same for a with: block (issue #814).
			name:        "with block beside a run script the step outruns",
			workflow:    workflowCurlKeyedFixture("10", "3", "with", []string{"NOTE: done", "TIMEOUT: timeout 10m"}, loop, curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s", "timeout commands to 0 s"},
		},
		{
			// A curl written deeper than a key that is not run: runs in no script these checks know, so they
			// report it as one they cannot place instead of passing over it (issue #814).
			name:        "curl deeper than a key that is no run",
			workflow:    workflowCurlStepFixture("10", "5", []string{"working-directory: |"}, []string{curl}),
			budgetCheck: true,
			want:        []string{"cannot place", "run:"},
		},
		{
			// The opener continues on a backslash after then, where a command starts as it does at the line's
			// start: nothing pairs it with its do:, so the loop is reported rather than counted once (issue #814).
			name:        "loop opener continued after then",
			workflow:    workflowCurlFixture("10", "5", "if true; then for a in x y \\", "  z; do", curl, "done"),
			budgetCheck: true,
			want:        []string{"backslash", "one pass"},
		},
		{
			// The same inside a backtick, where a command starts too (issue #814).
			name:        "loop opener continued inside backticks",
			workflow:    workflowCurlFixture("10", "5", "tool=\"`for arch in amd64 \\", " arm64; do echo x; done`\""),
			budgetCheck: true,
			want:        []string{"backslash", "one pass"},
		},
		{
			// The opener writes its do: on the next line after a backslash: one pass is what the scan can see of
			// the loop, so it reports it instead (issue #814). The opener's own problem is what has to be reported:
			// a do: reported as one on a line of its own would satisfy "one pass" without the opener being seen.
			name:        "loop opener continued after a semicolon",
			workflow:    workflowCurlFixture("10", "5", "for arch in amd64 arm64; \\", "  do "+curl+"; done"),
			budgetCheck: true,
			want:        []string{"a shell loop's opener", "one pass"},
		},
		{
			// A do: with a command on its line cannot be paired with its opener either, so the loop would be
			// counted once: the check reports it instead (issue #814).
			name:        "do with a command on its line",
			workflow:    workflowCurlFixture("10", "5", "for a in x y z", "do "+curl),
			budgetCheck: true,
			want:        []string{"do: on a line of its own", "one pass"},
		},
		{
			// The same for a do: with a comment on its line (issue #814).
			name:        "do with a comment on its line",
			workflow:    workflowCurlFixture("10", "5", "for a in x y z", "do # download", curl, "done"),
			budgetCheck: true,
			want:        []string{"do: on a line of its own", "one pass"},
		},
		{
			// A C-style for writes its passes in the opener itself, where the scan reads no "; do" to pair: it
			// reports the loop rather than count one pass of it (issue #814). The opener's own problem is what has
			// to be reported: a do: on a line of its own would satisfy "one pass" without the opener being seen.
			name:        "C-style loop",
			workflow:    workflowCurlFixture("10", "5", "for ((i=0; i<3; i++)); do", curl, "done"),
			budgetCheck: true,
			want:        []string{"a shell loop's opener", "one pass"},
		},
		{
			// A done inside a string closes no loop: the loop still holds the curl, whose two passes overrun the
			// step's 5 minutes (issue #814). The done is written with a word after it, so a scan that finds it in
			// the raw line - where no quote masks it - reports the step's 400 s all the same, which is what the
			// strict command start of issue #814's done reading is for.
			name:        "done inside a string closes no loop",
			workflow:    workflowCurlFixture("10", "5", loop, `echo "all done here"`, curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// A ${#name[@]} length writes a "#" after a "{", where the masking reads a comment's start: the rest
			// of the line, the loop included, is dropped, so the loop is never seen and its passes go uncounted. A
			// loop's opener has to be read off the raw line, and a loop no declaration covers reported, rather
			// than passed over (issue #814).
			name:        "loop opener after a parameter expansion length",
			workflow:    workflowCurlFixture("10", "30", "n=${#arr[@]}; for a in x y; do "+curl+"; done"),
			budgetCheck: true,
			want:        []string{"declares no repeat"},
		},
		{
			// A $'..\'..' string hides the loop from the masking the same way, through a quote the shell reads
			// the backslash in and the scan does not (issue #814).
			name:        "loop opener after an ANSI-C quoted string",
			workflow:    workflowCurlFixture("10", "30", `x=$'a\'b'; for a in x y; do `+curl+`; done`),
			budgetCheck: true,
			want:        []string{"declares no repeat"},
		},
		{
			// A double-quoted string the previous line opens and this one closes is no string to a line read
			// alone: the masking swallows the loop this line opens, so its passes go uncounted. The loop's opener
			// has to be read off the raw line (issue #814).
			name:        "loop opener after a string opened on the previous line",
			workflow:    workflowCurlFixture("10", "30", `echo "a \`, `b" ; for a in x y; do`, curl, "done"),
			budgetCheck: true,
			want:        []string{"declares no repeat"},
		},
		{
			// A loop inside a bash -c string runs the curl it holds once per pass, and no declaration covers it:
			// a scan that believes the quotes counts one pass and reports nothing, so the opener is read off the
			// raw line and the loop it opens reported as one no repeat is declared for (issue #814).
			name:        "loop inside a bash -c string",
			workflow:    workflowCurlFixture("10", "30", `bash -c "for a in amd64 arm64; do `+curl+`; done"`),
			budgetCheck: true,
			want:        []string{"declares no repeat"},
		},
		{
			// A done after a plain argument closes no loop: "echo done" runs the loop's body, it does not end
			// the loop, so the loop still holds the curl after it, and its two passes overrun the step's 5 minutes
			// (issue #814).
			name:        "done as an argument closes no loop",
			workflow:    workflowCurlFixture("15", "5", loop, "echo done", curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// A heredoc body is data: the done on a line of it closes nothing, so the loop still holds the curl
			// after the heredoc, and its two passes overrun the step's 5 minutes (issue #814).
			name:        "done in a heredoc body closes no loop",
			workflow:    workflowCurlFixture("15", "5", loop, "cat <<EOF", "done", "EOF", curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// Inside case ... esac a "done)" is a pattern, not a loop's close: the loop still holds the curl
			// after the esac, and its two passes overrun the step's 5 minutes (issue #814).
			name:        "done as a case pattern closes no loop",
			workflow:    workflowCurlFixture("15", "5", loop, "case $a in", "done) echo x ;;", "esac", curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// A timeout command deeper than a key that is not run: runs in no script these checks know, so they
			// report it as one they cannot place instead of passing over it (issue #814).
			name:        "timeout command deeper than a key that is no run",
			workflow:    workflowCurlStepFixture("10", "5", []string{"working-directory: |"}, []string{"timeout 10m tool"}),
			budgetCheck: true,
			want:        []string{"cannot place", "timeout command"},
		},
		{
			// The same under a key whose value an anchor precedes: the anchor is no part of the value, so the
			// block it opens is the same one (issue #814).
			name:        "curl deeper than an anchored key that is no run",
			workflow:    workflowCurlStepFixture("10", "5", []string{"working-directory: &w |"}, []string{curl}),
			budgetCheck: true,
			want:        []string{"cannot place", "working-directory"},
		},
		{
			// A run: whose command starts on its own line folds the deeper lines into that one shell line, so the
			// longer --max-time written under it is no second line of the script and cannot be placed or counted
			// (issue #814).
			name:        "run command on its key's line with a deeper continuation",
			workflow:    workflowCurlStepFixture("10", "5", []string{"run: " + curl + " --max-time 10"}, []string{"--max-time 900"}),
			budgetCheck: true,
			want:        []string{"cannot place"},
		},
		{
			// A folded run: value joins its deeper lines into one shell line too, so the curl under it is no line
			// of a script these checks read (issue #814).
			name:        "run folded with a curl on a deeper line",
			workflow:    workflowCurlStepFixture("10", "5", []string{"run: >"}, []string{curl}),
			budgetCheck: true,
			want:        []string{"cannot place"},
		},
		{
			// A run: written as one YAML-quoted line is a script like any other: with its one pair of surrounding
			// quotes stripped, the loop it writes is the declared one, and its two passes overrun the step's 5
			// minutes (issue #814).
			name:        "run as a YAML-quoted one-line script",
			workflow:    workflowCurlStepFixture("15", "5", []string{`run: "` + plainInline + `"`}, nil),
			loops:       []workflowCurlLoop{{workflow: "test.yml", job: "build", line: plainInline, repeat: 2}},
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// A step written as a flow mapping holds its curl on the step's own line, which is no line of a run:
			// script: the checks report it as one they cannot place rather than passing over it (issue #814).
			name:        "curl in a flow-mapping step",
			workflow:    workflowCurlFlowStepFixture(`{ name: Get, run: "` + plainCurl + `" }`),
			budgetCheck: true,
			want:        []string{"cannot place"},
		},
		{
			// A with: input that writes a curl command may be run as shell by the action it is handed to, so a
			// curl under a with: key is reported rather than skipped (issue #814).
			name:        "curl command under a with key",
			workflow:    workflowCurlKeyedFixture("10", "5", "with", []string{"command: " + plainInline}, "echo ok"),
			budgetCheck: true,
			want:        []string{"cannot place"},
		},
		{
			// A step's timeout-minutes written in quotes is the same key: the step's 3 minutes are read, and its
			// curl's 200 s overrun them (issue #814).
			name:        "quoted timeout-minutes is read",
			workflow:    workflowCurlStepFixture("10", "", []string{`"timeout-minutes": 3`, "run: |"}, []string{curl}),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "200", "180"},
		},
		{
			// The same for a done in a trailing comment (issue #814).
			name:        "done inside a trailing comment closes no loop",
			workflow:    workflowCurlFixture("10", "5", loop, "echo x # done", curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			name:      "retry is not a number of attempts",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, "--retry 3", "--retry lots", 1)),
			flagCheck: true,
			want:      []string{`--retry "lots"`, "positive number of attempts"},
		},
		{
			name:      "retry-max-time is not a number of seconds",
			workflow:  workflowCurlFixture("10", "5", strings.Replace(curl, "--retry-max-time 100", "--retry-max-time soon", 1)),
			flagCheck: true,
			want:      []string{`--retry-max-time "soon"`, "positive number of seconds"},
		},
		{
			name:        "timeout command in a step without a curl is counted for nothing",
			workflow:    workflowCurlTwoStepFixture(curl, loop, "timeout 10m ./tool check", "done"),
			budgetCheck: true,
		},
		{
			name:        "declaration whose loop the job no longer holds",
			workflow:    workflowCurlFixture("10", "5", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{"no longer holds the loop"},
		},
		{
			name:        "step that names no name",
			workflow:    workflowCurlUnnamedFixture("10", "5", loop, curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{"step at line 7", "400", "300"},
		},
		{
			name:        "step timeout-minutes is no number",
			workflow:    workflowCurlFixture("10", "${{ inputs.t }}", curl),
			budgetCheck: true,
			want:        []string{"timeout-minutes", "${{ inputs.t }}"},
		},
		{
			name:        "curl outside every job",
			workflow:    "name: Test\n\n" + curl + "\n\njobs:\n  build:\n    name: Build\n    runs-on: ubuntu-latest\n    steps:\n      - name: Download the tool\n        run: |\n          echo finished\n",
			budgetCheck: true,
			want:        []string{"outside every job"},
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

// workflowCurlFixture builds a workflow of one job and one step named "Download the tool", for the bite cases:
// the job's timeout-minutes when jobMinutes is not empty, the step's when stepMinutes is not, and the lines of
// the step's run: script. The shape is the one the repository's workflows write, so the bite cases drive the
// same readers the real workflows do.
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

// workflowCurlKeyedFixture builds the workflow of workflowCurlFixture with a block of a step's own keys beside
// the step's run: script - an env: or a with:, whose values sit deeper than the step's keys, as both blocks write
// them - between the step's timeout-minutes and its run: script. Those values read as a run: script's lines to a
// scan that knows only the indentation, which is the gap issue #814 closes: only the run: block is a script.
func workflowCurlKeyedFixture(jobMinutes, stepMinutes, key string, values []string, script ...string) string {
	var fixture strings.Builder

	fixture.WriteString("jobs:\n  build:\n    name: Build\n    runs-on: ubuntu-latest\n")

	if jobMinutes != "" {
		fmt.Fprintf(&fixture, "    timeout-minutes: %s\n", jobMinutes)
	}

	fixture.WriteString("    steps:\n      - name: Download the tool\n")

	if stepMinutes != "" {
		fmt.Fprintf(&fixture, "        timeout-minutes: %s\n", stepMinutes)
	}

	fmt.Fprintf(&fixture, "        %s:\n", key)

	for _, value := range values {
		fixture.WriteString("          " + value + "\n")
	}

	fixture.WriteString("        run: |\n          set -euo pipefail\n")

	for _, line := range script {
		fixture.WriteString("          " + line + "\n")
	}

	return fixture.String()
}

// workflowCurlStepFixture builds a workflow of one job and one step named "Download the tool", for the bite cases
// that write the step's keys themselves: the job's timeout-minutes when jobMinutes is not empty, the step's when
// stepMinutes is not, the step's key lines as keys, each at a step's key depth, and the lines the script sits on as
// script, deeper than any step key. A block a key opens writes its value with the two spaces its own block gives
// it, as keys writes "env:" and "  NOTE: 1" (issue #814).
func workflowCurlStepFixture(jobMinutes, stepMinutes string, keys, script []string) string {
	var fixture strings.Builder

	fixture.WriteString("jobs:\n  build:\n    name: Build\n    runs-on: ubuntu-latest\n")

	if jobMinutes != "" {
		fmt.Fprintf(&fixture, "    timeout-minutes: %s\n", jobMinutes)
	}

	fixture.WriteString("    steps:\n      - name: Download the tool\n")

	if stepMinutes != "" {
		fmt.Fprintf(&fixture, "        timeout-minutes: %s\n", stepMinutes)
	}

	for _, key := range keys {
		fmt.Fprintf(&fixture, "        %s\n", key)
	}

	for _, line := range script {
		fixture.WriteString("          " + line + "\n")
	}

	return fixture.String()
}

// workflowCurlFlowStepFixture builds a workflow of one job (15 minutes) whose one step is the flow mapping a
// workflow may write a step as, on one line: "{ name: Get, run: \"curl ...\" }". A curl written there sits on
// the step's own line, which is no line of a run: script, and the job's budget counts nothing of it (issue #814).
func workflowCurlFlowStepFixture(step string) string {
	return "jobs:\n  build:\n    name: Build\n    runs-on: ubuntu-latest\n    timeout-minutes: 15\n    steps:\n      - " + step + "\n"
}

// workflowCurlTwoStepFixture builds a workflow of one job (10 minutes) and two steps of 5 minutes each: the
// download step the fixtures above write, running the given script, then a second step named "Run the checks"
// that holds second. A bite case reads a step that runs no curl, with its own timeouts and loops, through it
// (issue #795).
func workflowCurlTwoStepFixture(first string, second ...string) string {
	var fixture strings.Builder

	fixture.WriteString("jobs:\n  build:\n    name: Build\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n")
	fixture.WriteString("    steps:\n      - name: Download the tool\n        timeout-minutes: 5\n        run: |\n          set -euo pipefail\n          " + first + "\n")
	fixture.WriteString("      - name: Run the checks\n        timeout-minutes: 5\n        run: |\n          set -euo pipefail\n")

	for _, line := range second {
		fixture.WriteString("          " + line + "\n")
	}

	return fixture.String()
}

// workflowCurlUnnamedFixture builds the same workflow for a step that names no name, written as "- run: |": a
// step the workflow shape has to count all the same (issue #795).
func workflowCurlUnnamedFixture(jobMinutes, stepMinutes string, script ...string) string {
	var fixture strings.Builder

	fixture.WriteString("jobs:\n  build:\n    name: Build\n    runs-on: ubuntu-latest\n")

	if jobMinutes != "" {
		fmt.Fprintf(&fixture, "    timeout-minutes: %s\n", jobMinutes)
	}

	fixture.WriteString("    steps:\n      - run: |\n")

	if stepMinutes != "" {
		fmt.Fprintf(&fixture, "        timeout-minutes: %s\n", stepMinutes)
	}

	fixture.WriteString("          set -euo pipefail\n")

	for _, line := range script {
		fixture.WriteString("          " + line + "\n")
	}

	return fixture.String()
}

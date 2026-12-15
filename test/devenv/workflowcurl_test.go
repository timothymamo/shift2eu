package devenv_test

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

const (
	// ciWorkflow is the workflow whose lint-shell job installs the pinned shellcheck with a curl of its own.
	ciWorkflow = ".github/workflows/ci.yml"
	// auditWorkflow is the scheduled security audit (ADR 0040): it downloads its pinned tools, the audit's
	// sandbox packages and, in its publish job, the two tools it scans with. Its budgets, sized in PR #801 from
	// the real asset sizes at a slowest rate of about 0.5 MB/s, with curls that do not retry (so no
	// --retry-max-time): the checks job's download step gives gitleaks 60 s, osv-scanner 120, zizmor 60,
	// actionlint 30 (docs/adr/0057), age 60, scorecard 60, cosign 180 and trivy 120, 690 s, plus the trivy
	// database's timeout 10m and govulncheck's install timeout 3m, 1470 s of its 25
	// minutes (1500 s); the model job's install step gives the bubblewrap and socat .debs and age 120 s each, 360
	// s of 1200 s; the publish job's download step gives gitleaks and age 120 s each, 240 s of 600 s. The test
	// reads these numbers from the workflow, never from here: this comment only says why they are what they are.
	auditWorkflow = ".github/workflows/scheduled-security-audit.yml"
	// cosignPinWorkflow checks the audit's cosign pin against cosign's own signed release (issue #943): it
	// downloads three files of that release, and its one job's 10 minutes hold the three budgets
	// (3 x (120 + 60) s = 540 s).
	cosignPinWorkflow = ".github/workflows/cosign-pin.yml"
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
// rest of them by issue #795): the "Infra tools" workflow, ci.yml's lint-shell job, the scheduled security audit
// and the check of the audit's cosign pin (issue #943). Every workflow file is read, so one added later is
// checked without this list naming it; each of these must still hold a curl, so a scan that stopped finding
// them fails instead of passing over nothing.
var workflowKnownCurlFiles = []string{tofuWorkflow, ciWorkflow, auditWorkflow, cosignPinWorkflow}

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
	script      bool   // a line of the step's run: script, the only lines a shell runs (issue #814)
	text        string // the script text a script line is read as: its YAML quotes stripped, "" for a folded line
	folded      bool   // a line of a run: value YAML folds into one shell line: counted, and reported (issue #814)
	block       string // the key whose line this is, or whose block it sits in: "env" and "with" run nothing
	keyLine     bool   // the line of a key of the workflow's shape, not deeper than one
	loops       []workflowShellLoop
}

// workflowRunFold is how a step's run: value reads its deeper lines: as the lines of a literal block script, or
// folded by YAML into one shell line with the value on the key's line.
type workflowRunFold int

const (
	// workflowRunLiteral is a literal block (|, |- or |+, or nothing on the key's line): each deeper line is a
	// script line.
	workflowRunLiteral workflowRunFold = iota
	// workflowRunInline is a value on the key's line, plain or in one pair of YAML quotes: a one-line script
	// until a deeper line comes, which YAML folds into it.
	workflowRunInline
	// workflowRunFolded is a value YAML folds: a folded block (>, >-) or a quoted value that does not close on
	// the key's line, or an inline one a deeper line continued.
	workflowRunFolded
)

// workflowHeredoc is a heredoc a script line opened: the word its terminator line writes, whether it was opened
// as <<- (whose terminator line may start with tabs), and the line it opened on.
type workflowHeredoc struct {
	word string
	dash bool
	line int
}

// workflowShellQuotes is what a script line leaves open at its end for the next to start inside: the strings and
// substitutions workflowShellCode reads (its stack, the code state at the bottom) and the open brackets of each
// $( substitution among them. The zero value is a line that starts in code.
type workflowShellQuotes struct {
	stack []int
	depth []int
}

// workflowNest is one region workflowHeredocWords reads a line's code inside, beyond the line's own code: an
// arithmetic, (( ... )) or $(( ... )), whose << is a shift, or a $( ... ) substitution written inside one, whose
// << opens a heredoc again. depth counts the brackets opened inside the region and not yet closed, and cases a
// substitution's case ... esac still open, whose pattern's ")" closes nothing (issue #835).
type workflowNest struct {
	subst bool
	depth int
	cases int
	line  int // the line the region opened on
}

// workflowScriptState is what a run: script's lines carry to the next: the loops still open, the heredocs whose
// bodies are still to come, first first, the case ... esac still open, the strings and substitutions a line
// left open, so the next line starts inside them (issue #814), and the arithmetic, with the substitutions inside
// it, a line left open, so a << on the next line is still a shift (issue #835).
type workflowScriptState struct {
	loops      []workflowShellLoop
	heredocs   []workflowHeredoc
	cases      int
	quotes     workflowShellQuotes
	arithmetic []workflowNest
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
// written in quotes, opens the script whatever follows it on its line - a block indicator, an anchor, a tag, a
// comment or a command. Only a literal block (|, |-, |+, or nothing but a comment on the key's line) holds script
// lines a line apart: a command on the key's line is a one-line script, its one pair of surrounding YAML quotes
// stripped, until a deeper line comes, which YAML folds into it; a folded block (>) and a quoted value that does
// not close on the key's line fold all their lines. A folded line is counted, inside the loops open before it,
// and reported, because the scan cannot read the one shell line YAML makes of it (issue #814).
//
// Every other line of a job is no script line, and the site says where it sits: on a key's line, or under the key
// whose block it is in. The budget check reports a curl or a timeout command on such a line as one it cannot
// place, except under an env: (a value no shell runs) and a timeout under a with: (issue #814).
func workflowCurlSites(workflow, text string) workflowCurlScan {
	scan := workflowCurlScan{sites: make(map[int]workflowCurlSite)}

	var (
		inJobs  bool
		inSteps bool
		block   string // the key whose block the deeper lines belong to, "" for none
		fold    workflowRunFold
		runLine int // the line of the step's run: key
		bodyAt  int // the literal block's own indentation, set by its first line, 0 before it
		state   workflowScriptState
		site    workflowCurlSite
	)

	// finish ends the script being read: a heredoc it opened and never ended swallowed the rest of it as data,
	// whose loops the scan did not read, so it is reported rather than passed over (issue #814). So is an
	// arithmetic it opened and never closed: the scan read the rest of the script inside it, where a << opens no
	// heredoc (issue #835).
	finish := func() {
		for _, heredoc := range state.heredocs {
			scan.problems = append(scan.problems, fmt.Sprintf("%s:%d: a heredoc opened here (<<%s) never reaches its %s line before its run: script ends, so these checks read the rest of the script as its body and would miss the loops there: end the heredoc with a line that is its word alone (issue #814)",
				workflow, heredoc.line, heredoc.word, heredoc.word))
		}

		if len(state.arithmetic) > 0 {
			scan.problems = append(scan.problems, fmt.Sprintf("%s:%d: an arithmetic (( opened here is never closed by its )) before its run: script ends, so these checks read the rest of the script inside it, where a << opens no heredoc: close the arithmetic, or write it on one line (issue #835)",
				workflow, state.arithmetic[0].line))
		}

		state = workflowScriptState{}
		site.loops = nil
	}

	for i, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		indent := workflowIndentation(line)

		// Whether the line is one of a run: script, the loops a command on it runs inside when it is, and where
		// it sits when it is not.
		var (
			scriptLine bool
			lineLoops  []workflowShellLoop
			lineText   string
			lineBlock  = block
			keyLine    bool
			folded     bool
		)

		scanScript := func(script string) {
			problems, next, inside := workflowScriptLine(workflow, i+1, script, state)
			scan.problems = append(scan.problems, problems...)
			state, site.loops = next, next.loops
			lineLoops, lineText, scriptLine = inside, strings.TrimSpace(script), true
		}

		// foldLine reads the line as one of a run: value YAML folds: counted inside the loops open before it,
		// and reported.
		foldLine := func() {
			scriptLine, folded, lineLoops = true, true, slices.Clone(site.loops)
		}

		// stepKey reads one of a step's keys, written at a step's key depth or after its item's "- ": a key that
		// opens a block names the block the step's deeper lines belong to; a run: always opens the script, and
		// how it reads its deeper lines depends on what its own line writes.
		stepKey := func(entry string) {
			keyLine = true

			key, value, ok := strings.Cut(entry, ":")
			if !ok {
				lineBlock = ""

				return
			}

			key, value = workflowKeyName(key), workflowKeyValue(value)
			lineBlock = key

			switch {
			case key == "run":
				block, runLine, fold, bodyAt = key, i+1, workflowRunLiteral, 0

				switch inner, quoted, closed := workflowYAMLQuoted(value); {
				case value == "" || strings.HasPrefix(value, "|"):
				case strings.HasPrefix(value, ">"), quoted && !closed:
					fold = workflowRunFolded

					foldLine()
				case quoted:
					fold = workflowRunInline

					scanScript(inner)
				default:
					fold = workflowRunInline

					scanScript(value)
				}
			case workflowKeyOpens(value):
				block = key
			}
		}

		switch {
		case trimmed == "", strings.HasPrefix(trimmed, "#"):
			// A blank line and a comment hold nothing of the workflow's shape: the site around them stands.

		case inSteps && site.stepLine != 0 && indent > workflowStepKeyIndent:
			// Deeper than a step's keys: a line of the block its last block key opened. Only a run: script's
			// line is where a curl and a timeout command run, and only a literal block's lines are read one by
			// one; the site of any other says where it sits (issue #814).
			if block != "run" {
				break
			}

			switch fold {
			case workflowRunLiteral:
				// The script's line is the block's line without the block's own indentation, which its first
				// line sets: a heredoc's terminator must be its word alone, past that indentation (issue #814).
				if bodyAt == 0 {
					bodyAt = indent
				}

				scanScript(line[min(indent, bodyAt):])
			case workflowRunInline:
				// The first deeper line folds the command on the key's line into one shell line with it.
				fold = workflowRunFolded

				if key, ok := scan.sites[runLine]; ok {
					key.folded, key.text = true, ""
					scan.sites[runLine] = key
				}

				foldLine()
			case workflowRunFolded:
				foldLine()
			}

		case indent == 0:
			// The workflow's own keys: jobs: opens the part these checks read, and no other key does.
			finish()

			inJobs, inSteps, block, lineBlock, keyLine = trimmed == "jobs:", false, "", "", true

		case !inJobs:
			// Above the jobs: nothing these checks read.

		case indent == workflowJobIndent:
			finish()

			lineBlock, keyLine = "", true

			if job, ok := strings.CutSuffix(trimmed, ":"); ok && workflowJobKey.MatchString(job) {
				site = workflowCurlSite{job: job, jobMinutes: defaultJobMinutes}
				inSteps, block = false, ""
			}

		case site.job == "":
			// Under jobs:, above the first job: nothing these checks read.

		case indent == workflowJobKeyIndent:
			// A job's own key ends the block of its last step: nothing deeper than it is that step's script, and
			// a key other than steps: ends the steps, whose step its deeper lines no longer belong to.
			finish()

			key, value, _ := strings.Cut(trimmed, ":")
			key = workflowKeyName(key)
			lineBlock, keyLine, block, inSteps = key, true, "", key == "steps"

			if workflowKeyOpens(workflowKeyValue(value)) && !inSteps {
				block = key
			}

			if !inSteps {
				site.step, site.stepLine, site.stepMinutes, site.stepTimed = "", 0, 0, false
			}

			if key == "timeout-minutes" {
				minutes, ok := workflowPositiveInt(value)
				if !ok {
					scan.problems = append(scan.problems, fmt.Sprintf("%s:%d: job %s sets timeout-minutes %q, which is no positive whole number of minutes, so nothing counts its budget against it (issue #795)", workflow, i+1, site.job, strings.TrimSpace(value)))

					continue
				}

				site.jobMinutes, site.jobTimed = minutes, true
			}

		case indent == workflowStepIndent && inSteps:
			if item, ok := strings.CutPrefix(trimmed, "- "); ok {
				finish()

				site.step, site.stepLine = workflowStepName(item), i+1
				site.stepMinutes, site.stepTimed = 0, false
				block = ""

				stepKey(item)
			}

		case indent == workflowStepKeyIndent && inSteps && site.stepLine != 0:
			finish()
			stepKey(trimmed)

			if key, value, ok := strings.Cut(trimmed, ":"); ok && workflowKeyName(key) == "timeout-minutes" {
				minutes, ok := workflowPositiveInt(value)
				if !ok {
					scan.problems = append(scan.problems, fmt.Sprintf("%s:%d: %s sets timeout-minutes %q, which is no positive whole number of minutes, so nothing counts its budget against it (issue #795)", workflow, i+1, workflowStepLabel(site), strings.TrimSpace(value)))

					continue
				}

				site.stepMinutes, site.stepTimed = minutes, true
			}
		}

		stored := site
		stored.script, stored.text, stored.folded = scriptLine, lineText, folded
		stored.block, stored.keyLine = lineBlock, keyLine
		stored.loops = slices.Clone(site.loops)

		if scriptLine {
			stored.loops = lineLoops
		}

		scan.sites[i+1] = stored
	}

	finish()

	return scan
}

// workflowScriptLine reads one line of a run: script: the problems of a loop these checks cannot pair, the state
// the line leaves for the next (the loops still open, the heredocs still to come, the case ... esac still open),
// and the loops a command on the line runs inside. Wherever the scan is unsure it reads more passes, never fewer
// (issue #814):
//
//   - A for, while, until and do are read off the raw line, at any command start, a quote included, so a loop in
//     a bash -c string, or after a $'..\'..' or a string the previous line opened - each of which the line's code
//     would hide - is still seen. An opener not paired with its "; do" on the line - continued on a
//     backslash, a C-style for, a do: on the next line - and a do outside such a pair are reported: the scan
//     would count one pass of the loop.
//   - A done closes a loop only when it is read on the line's code (workflowShellCode: no string, no comment) at
//     a strict command start (workflowStrictCommandStart), and inside case ... esac not as a "done)" pattern: a
//     done the scan misreads leaves a loop open, which counts more passes.
//   - A heredoc's body, up to its terminator line, is data: no loop word of it is read.
//   - No loop word written inside arithmetic, (( ... )) or $(( ... )) and outside a $( ... ) written in it, is read,
//     raw line and code alike: there "done" is a variable's name (issue #835).
//
// The line's arithmetic is read before its loop words (workflowHeredocWords), and a # the line's code cut as a
// comment while an arithmetic is open there is reported: bash starts no comment inside arithmetic (issue #835).
//
// The line's loop opens and closes are walked in the order it writes them: a done closes the innermost loop open
// at that point, so a loop that opens and closes on the line ("for a in x y; do curl ...; done") holds the line's
// command and no later line's, and a command on a line that closes a loop opened above it ("done") or opens one
// ("... | while read x; do") is outside the first and inside the second. A command on a line that closes a loop of
// its own and then writes another command after the done is counted inside that loop all the same: more passes,
// never fewer.
func workflowScriptLine(workflow string, line int, body string, state workflowScriptState) (problems []string, next workflowScriptState, inside []workflowShellLoop) {
	next = workflowScriptState{loops: slices.Clone(state.loops), heredocs: slices.Clone(state.heredocs), cases: state.cases, quotes: state.quotes, arithmetic: slices.Clone(state.arithmetic)}

	if len(next.heredocs) > 0 {
		// A heredoc's body: data, up to and with its terminator line, which is the word alone - after its leading
		// tabs for a <<- heredoc - and no line that only holds it among spaces (issue #814).
		terminator := body
		if next.heredocs[0].dash {
			terminator = strings.TrimLeft(terminator, "\t")
		}

		if terminator == next.heredocs[0].word {
			next.heredocs = next.heredocs[1:]
		}

		return nil, next, slices.Clone(next.loops)
	}

	script := strings.TrimSpace(body)

	var (
		code string
		cut  bool
	)

	code, next.quotes, cut = workflowShellCode(script, state.quotes)

	// The arithmetic first: its regions, from the one the lines before left open, decide where a << is a shift,
	// and no loop word written inside one is read (issue #835).
	heredocs, arithmetic, closed, inArithmetic := workflowHeredocWords(script, code, line, state.arithmetic)
	if !closed {
		problems = append(problems, fmt.Sprintf("%s:%d: a ) closes no bracket of the arithmetic (( opened on an earlier line and no )) follows it, so bash reads that (( as nested subshells, whose << would open heredocs these checks did not read: write the arithmetic on one line (issue #835): %s", workflow, line, script))
	}

	if n := len(arithmetic); cut && n > 0 && !arithmetic[n-1].subst {
		// Inside arithmetic a # starts no comment: bash reads on, and the rest of the line is the arithmetic's,
		// whose )) may close it there. The scan cut the line at that #, so it cannot tell where the arithmetic
		// ends, nor read a << after it (issue #835).
		problems = append(problems, fmt.Sprintf("%s:%d: a # inside an arithmetic (( ... )) still open on this line reads to these checks as a comment, which bash does not start there, so they cannot tell where the arithmetic closes nor read a << after it: write the arithmetic without a comment, or on one line (issue #835): %s", workflow, line, script))
	}

	next.arithmetic = arithmetic
	code = workflowOutsideArithmetic(code, inArithmetic)
	raw := workflowOutsideArithmetic(script, inArithmetic)

	const (
		opens = iota
		closes
		caseOpens
		caseCloses
	)

	type loopEvent struct {
		at   int
		kind int
	}

	var (
		events  []loopEvent
		pairDos = make(map[int]bool)
	)

	for _, at := range workflowCommandWords(raw, workflowRawCommandStart, "for", "while", "until") {
		if !workflowStrictCommandStart(raw, at, workflowRawSeparators) {
			continue
		}

		match := workflowShellLoopPaired.FindStringSubmatchIndex(raw[at:])
		if match == nil {
			reason := "writes no \"; do\" on its line that these checks can pair it with"
			if strings.HasSuffix(strings.TrimSpace(raw), `\`) {
				reason = "continues on a backslash to the next line, which these checks cannot pair with its do:"
			}

			problems = append(problems, fmt.Sprintf("%s:%d: a shell loop's opener %s, so they would count one pass of it: write the loop as \"for ...; do\" on one line (issue #814): %s", workflow, line, reason, script))

			continue
		}

		pairDos[at+match[4]] = true
		events = append(events, loopEvent{at: at, kind: opens})
	}

	for _, at := range workflowCommandWords(raw, workflowRawCommandStart, "do") {
		if !pairDos[at] && workflowStrictCommandStart(raw, at, workflowRawSeparators) {
			problems = append(problems, fmt.Sprintf("%s:%d: a shell loop writes its do: on a line of its own or with a command or a comment after it, where these checks cannot pair it with its opener, so they would count one pass of it: write the loop as \"for ...; do\" on one line (issue #814): %s", workflow, line, script))
		}
	}

	for _, closer := range []struct {
		word string
		kind int
	}{{"done", closes}, {"case", caseOpens}, {"esac", caseCloses}} {
		for _, at := range workflowCommandWords(code, workflowCommandStart, closer.word) {
			if workflowStrictCommandStart(code, at, workflowCodeSeparators) {
				events = append(events, loopEvent{at: at, kind: closer.kind})
			}
		}
	}

	slices.SortFunc(events, func(a, b loopEvent) int { return a.at - b.at })

	var closedHere []workflowShellLoop

	for _, event := range events {
		switch event.kind {
		case opens:
			next.loops = append(next.loops, workflowShellLoop{line: line, text: script})
		case caseOpens:
			next.cases++
		case caseCloses:
			next.cases = max(next.cases-1, 0)
		case closes:
			if rest := strings.TrimLeft(code[event.at+len("done"):], " \t"); next.cases > 0 && (strings.HasPrefix(rest, ")") || strings.HasPrefix(rest, "|")) {
				// A case pattern, not a loop's close.
				continue
			}

			if len(next.loops) == 0 {
				continue
			}

			if innermost := next.loops[len(next.loops)-1]; innermost.line == line {
				closedHere = append(closedHere, innermost)
			}

			next.loops = next.loops[:len(next.loops)-1]
		}
	}

	for _, heredoc := range heredocs {
		heredoc.line = line
		next.heredocs = append(next.heredocs, heredoc)
	}

	return problems, next, append(slices.Clone(next.loops), closedHere...)
}

// The characters around a command word. They differ on purpose, each on the side that reads more passes:
//
//   - workflowCommandStart may precede a word in a line's code: whitespace, a separator, a pipe, an opening
//     bracket or a backtick. A word after then, do, else, ! or time follows whitespace, so it is found too.
//   - workflowRawCommandStart may precede a loop's opener or do on the raw line: the same, and a quote, so a loop
//     inside a string (bash -c "for ...") is still read.
//   - workflowWordEnd may follow a word: whitespace, a separator, a pipe, a bracket or a backtick. A "{" is no
//     end (a "for{" is no loop word), and a "}" is none either, so a ${done} closes no loop; a ")" is one, so the
//     done of a $(for ...; done) closes its loop. Only a done's close can undercount, which is why a done is held
//     to workflowStrictCommandStart as well.
const (
	workflowCommandStart    = " \t;&|({`"
	workflowRawCommandStart = workflowCommandStart + `"'`
	workflowWordEnd         = " \t;&|()`"
)

// workflowCommandWords returns where each of the words starts a command in a line: at the line's start or after
// one of starts' characters, followed by the line's end or a workflowWordEnd character. It reads more than a shell
// would - "echo wait for it" holds a for - which reports a loop that is none rather than pass over one that is.
func workflowCommandWords(text, starts string, words ...string) []int {
	var found []int

	for at := range len(text) {
		if at > 0 && !strings.ContainsRune(starts, rune(text[at-1])) {
			continue
		}

		for _, word := range words {
			if !strings.HasPrefix(text[at:], word) {
				continue
			}

			if end := at + len(word); end == len(text) || strings.ContainsRune(workflowWordEnd, rune(text[end])) {
				found = append(found, at)
			}
		}
	}

	return found
}

// The separators after which workflowStrictCommandStart reads a command's start, with only whitespace between.
//
//   - workflowCodeSeparators are a done's, a case's and an esac's, on a line's code: a ;, &, |, ( or backtick.
//     A ")" is none: after it a done would be an argument ("$(x) done"), and a close read there could undercount.
//   - workflowRawSeparators are a loop opener's and a do's, on the raw line: the same, a ")" (a case branch's
//     "a) for ...") and a quote (bash -c "for ..."), each of which can only read more loops.
const (
	workflowCodeSeparators = ";&|(`"
	workflowRawSeparators  = workflowCodeSeparators + `)"'`
)

// workflowStrictCommandStart reports whether the word at `at` of a line starts a command for certain: it is the
// line's first word, or it follows one of separators, a { written as a word of its own, or a then, else, do, time
// or ! that itself starts a command, with only whitespace between. A word anywhere else - "echo done", "echo
// waits for it" - starts nothing (issue #814).
func workflowStrictCommandStart(text string, at int, separators string) bool {
	before := strings.TrimRight(text[:at], " \t")
	if before == "" {
		return true
	}

	spaced := len(before) < at

	switch last := before[len(before)-1]; {
	case strings.ContainsRune(separators, rune(last)):
		return true
	case last == '{':
		return spaced && (len(before) == 1 || strings.ContainsRune(workflowCommandStart, rune(before[len(before)-2])))
	}

	for _, word := range []string{"then", "else", "do", "time", "!"} {
		start := len(before) - len(word)
		if !spaced || !strings.HasSuffix(before, word) {
			continue
		}

		if (start == 0 || strings.ContainsRune(workflowCommandStart, rune(before[start-1]))) && workflowStrictCommandStart(text, start, separators) {
			return true
		}
	}

	return false
}

// workflowCaseStarts reports whether the case word at `at` of a line's code, inside a $( ... ) inside arithmetic,
// starts a case statement: at a strict command start (workflowStrictCommandStart), right after the ) at ender (a
// pattern's close, whether written "a)" or "(a)"), or after a then, else, do, time, time -p, time --, time -p --, !,
// if, elif, while or until that itself starts a command by this same rule, with only whitespace between. A case
// there opens a statement whose pattern's ) closes nothing of the substitution. After a substitution's ) a case is
// an argument of the same command and opens none (issue #846). The words overlap with the strict start's on
// purpose: the strict start's list has no if, elif, while or until, so it reads no chain that mixes them, such as
// "if ! case", and this list keeps both sets.
func workflowCaseStarts(code string, at, ender int) bool {
	if workflowStrictCommandStart(code, at, workflowCodeSeparators) {
		return true
	}

	// workflowWordAt has read a space, a tab or a bracket before the word, so a keyword or the ) ends before it.
	before := strings.TrimRight(code[:at], " \t")
	if len(before) == ender+1 {
		return true
	}

	// time's options stand between it and the case as bash's grammar orders them, time [-p] [--]: a -p, a -- or a
	// -p then a --. Read the case from the first option's place, where the keyword list below finds the time.
	if start, ok := workflowTimeOptionsStart(before); ok && workflowCaseStarts(code, start, ender) {
		return true
	}

	for _, word := range []string{"then", "else", "do", "time", "!", "if", "elif", "while", "until"} {
		start := len(before) - len(word)
		if !strings.HasSuffix(before, word) {
			continue
		}

		if (start == 0 || strings.ContainsRune(workflowCommandStart, rune(before[start-1]))) && workflowCaseStarts(code, start, ender) {
			return true
		}
	}

	return false
}

// workflowTimeOptionsStart reports the place of the first of time's options that end `before`, a line's code up
// to a case with the whitespace before the case trimmed, when they are a -p, a -- or a -p then a --, each a word
// of its own, and the code before them ends in "time". That is all it checks: whether that time starts a command
// is the caller's to decide, whose recursion reads the case from the options' place, so "runtime -p" passes this
// helper and workflowCaseStarts rejects it. A time -p -p or a time -- -p is no such run: bash reads the second
// option as the command. No row pins that shape, because no bash-valid fixture has it: with the second option
// word the command, the case after it is that command's argument, and its pattern's ) is a syntax error.
func workflowTimeOptionsStart(before string) (int, bool) {
	start, rest := -1, before

	for _, option := range []string{"--", "-p"} {
		at := len(rest) - len(option)
		if at < 1 || !strings.HasSuffix(rest, option) || !strings.ContainsRune(" \t", rune(rest[at-1])) {
			continue
		}

		start, rest = at, strings.TrimRight(rest[:at], " \t")
	}

	return start, start >= 0 && strings.HasSuffix(rest, "time")
}

// workflowNester walks one line's code (workflowNesting) and remembers, by the place of each (( it decided,
// whether bash reads it as arithmetic, so a line of nested arithmetic decides each (( once and the walk stays
// quadratic at worst in the line's length, never exponential in its depth (issue #835).
type workflowNester struct {
	code  string
	line  int
	opens map[int]bool
}

// arithmeticOpens reports whether bash reads the (( at `at` of the line's code as arithmetic, given the code
// after it on its line: the first ) that closes no bracket opened inside it decides. Followed by a second ), it is
// the arithmetic's )), and the (( is arithmetic; alone, bash reads the (( as two nested subshells. A line that ends
// before that ) - its own end, or a comment's "#", which workflowScriptLine reports - leaves the arithmetic open
// into the next lines, as bash reads it. A $( ... ) inside the arithmetic is read as one unit, whose own brackets
// and case patterns' ")" close nothing of the arithmetic (issue #835).
func (w *workflowNester) arithmeticOpens(at int) bool {
	if opens, ok := w.opens[at]; ok {
		return opens
	}

	_, closed := w.walk(at+2, []workflowNest{{}}, true, nil, nil)
	w.opens[at] = closed

	return closed
}

// workflowSubstitutionOpens reports whether the code at `at` opens a $( ... ) substitution: a $( not followed by
// a second (, which opens a $(( ... )) arithmetic instead.
func workflowSubstitutionOpens(code string, at int) bool {
	return code[at] == '$' && at+1 < len(code) && code[at+1] == '(' && (at+2 == len(code) || code[at+2] != '(')
}

// workflowWordAt reports whether the word starts a command word at `at` of a line's code, as
// workflowCommandWords reads one.
func workflowWordAt(code string, at int, word string) bool {
	if !strings.HasPrefix(code[at:], word) || (at > 0 && !strings.ContainsRune(workflowCommandStart, rune(code[at-1]))) {
		return false
	}

	end := at + len(word)

	return end == len(code) || strings.ContainsRune(workflowWordEnd, rune(code[end]))
}

// workflowNesting walks a line's code from inside the regions open at its start (none: the line's own code) and
// returns the regions it leaves open at its end. It calls heredoc, when not nil, with the place of each << that
// opens a heredoc: one in the line's own code or in a substitution, never one in arithmetic, where it is a shift,
// and never a <<< here-string. It calls arithmetic, when not nil, with the place of each character read inside
// arithmetic, outside the substitutions written in it, so the loop words can be read only outside arithmetic. A ((
// in code or in a substitution opens arithmetic when arithmeticOpens says bash reads it as such. Only inside
// arithmetic is a $( ... ) read as a region of its own (issue #835): elsewhere its << opens a heredoc all the
// same, and workflowShellCode carries it across lines. Inside such a substitution, a case and an esac count only
// at a strict command start (workflowStrictCommandStart), as the loop words do, so a "grep -c case" opens no case
// statement; a case also counts after a !, a time, a time -p, a time -- or a time -p -- and after an if, elif,
// while or until that starts a command, and right after the close of a case pattern, whether written "a)" or
// "(a)", never after a substitution's ) (workflowCaseStarts, issue #846).
//
// A ) that closes no bracket of an arithmetic and no )) means bash reads that (( as nested subshells: the second
// result is false.
func workflowNesting(code string, open []workflowNest, line int, heredoc, arithmetic func(at int)) ([]workflowNest, bool) {
	w := &workflowNester{code: code, line: line, opens: make(map[int]bool)}

	return w.walk(0, open, false, heredoc, arithmetic)
}

// walk is workflowNesting's walk from `from`. With untilClosed, it is arithmeticOpens' lookahead and stops at the
// first region opened before it that closes, or at a ) that closes no bracket of an arithmetic and no ));
// without it, the arithmetic ends at such a ) and the walk goes on.
func (w *workflowNester) walk(from int, open []workflowNest, untilClosed bool, heredoc, arithmetic func(at int)) ([]workflowNest, bool) {
	var (
		code   = w.code
		line   = w.line
		nests  = slices.Clone(open)
		closed = true
		ender  = -1 // the place of the last ) inside a substitution that ended a case pattern
	)

	for at := from; at < len(code); at++ {
		c := code[at]
		twice := at+1 < len(code) && code[at+1] == c

		if n := len(nests); n > 0 && !nests[n-1].subst {
			// Inside arithmetic: brackets and substitutions count, and nothing else, a << among the rest, does.
			top := &nests[n-1]

			if arithmetic != nil {
				arithmetic(at)
			}

			switch {
			case workflowSubstitutionOpens(code, at):
				nests = append(nests, workflowNest{subst: true, line: line})
				at++
			case c == '(':
				top.depth++
			case c != ')':
				// Any other character of arithmetic: a << among them is a shift.
			case top.depth > 0:
				top.depth--
			case twice:
				nests = nests[:n-1]
				at++

				if untilClosed && len(nests) == 0 {
					return nil, true
				}
			default:
				if untilClosed {
					return nil, false
				}

				closed = false
				nests = nests[:n-1]
			}

			continue
		}

		switch {
		case c == '(' && twice && w.arithmeticOpens(at):
			nests = append(nests, workflowNest{line: line})
			at++

			continue
		case c == '<' && twice:
			if at+2 < len(code) && code[at+2] == '<' {
				at += 2

				continue
			}

			if heredoc != nil {
				heredoc(at)
			}

			at++

			continue
		}

		n := len(nests)
		if n == 0 {
			continue
		}

		// Inside a substitution inside arithmetic: its own brackets, its case ... esac and the ) that closes it.
		top := &nests[n-1]

		switch {
		case workflowSubstitutionOpens(code, at):
			nests = append(nests, workflowNest{subst: true, line: line})
			at++
		case c == '(':
			top.depth++
		case c == ')':
			switch {
			case top.depth > 0:
				top.depth--

				if top.depth == 0 && top.cases > 0 {
					// The close of a parenthesised pattern, such as the (a) of "case $x in (a) ...", ends it as
					// a) does. A ( ... ) group or a=( ... ) in a branch, which bash allows no case right after,
					// is read the same way and reads only more cases; f() case ... is one bash allows.
					ender = at
				}
			case top.cases > 0:
				// A case pattern's close, such as the a) of "case $x in a) ...": it closes no bracket.
				ender = at
			default:
				nests = nests[:n-1]
			}
		case workflowWordAt(code, at, "case") && workflowCaseStarts(code, at, ender):
			top.cases++
		case workflowWordAt(code, at, "esac") && workflowStrictCommandStart(code, at, workflowCodeSeparators):
			top.cases = max(top.cases-1, 0)
		}
	}

	return nests, closed
}

// workflowHeredocWords returns the heredocs a script line opens, in the order it writes them: a << outside a
// string, a comment (read on the line's code) and arithmetic ($(( ... )) or (( ... )), whose << is a shift), not a
// <<< here-string, followed by an optional -, then the word, bare or in quotes (read on the raw line, without its
// backslashes). A bare word must start with a letter or an underscore. The line starts inside the arithmetic, and
// the substitutions inside it, that the lines before left open (open), and the second result is what it leaves
// open for the next (workflowNesting): a (( that bash reads as arithmetic, closed by its )) on this line or on a
// later one, holds shifts, and a $( ... ) inside it heredocs again; a (( that bash reads as nested subshells, whose
// first unmatched ) on its line is no )), holds heredocs. The third is false when a ) on this line ends an
// arithmetic opened on an earlier one without a )), which bash would have read as subshells. The fourth marks the
// places of the code read inside arithmetic, outside the substitutions written in it, where no loop word is read
// (issue #835).
func workflowHeredocWords(raw, code string, line int, open []workflowNest) ([]workflowHeredoc, []workflowNest, bool, []bool) {
	var (
		heredocs []workflowHeredoc
		starts   []int
		inside   = make([]bool, len(code))
	)

	left, closed := workflowNesting(code, open, line, func(at int) { starts = append(starts, at) }, func(at int) { inside[at] = true })

	for _, at := range starts {
		rest, dash := strings.CutPrefix(raw[at+2:], "-")
		rest = strings.TrimLeft(rest, " \t")

		if rest == "" {
			continue
		}

		if quote := rest[0]; quote == '\'' || quote == '"' {
			if end := strings.IndexByte(rest[1:], quote); end > 0 {
				heredocs = append(heredocs, workflowHeredoc{word: rest[1 : 1+end], dash: dash})
			}

			continue
		}

		end := strings.IndexAny(rest, " \t;&|<>()`")
		if end < 0 {
			end = len(rest)
		}

		word := strings.ReplaceAll(rest[:end], `\`, "")
		if word != "" && (word[0] == '_' || ('A' <= word[0] && word[0] <= 'Z') || ('a' <= word[0] && word[0] <= 'z')) {
			heredocs = append(heredocs, workflowHeredoc{word: word, dash: dash})
		}
	}

	return heredocs, left, closed, inside
}

// workflowOutsideArithmetic returns text with each letter, digit and underscore at a place inside marks blanked to
// a space, so no loop word written inside arithmetic - (( done = n << 1 )) - is read as one; its brackets and
// separators stand. text is the line's code or the raw line, as long as the code or longer: a comment the code
// cut stays as it is (issue #835).
func workflowOutsideArithmetic(text string, inside []bool) string {
	out := []byte(text)

	for at, in := range inside {
		if c := out[at]; in && (c == '_' || ('0' <= c && c <= '9') || ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z')) {
			out[at] = ' '
		}
	}

	return string(out)
}

// workflowShellCode returns a script line's code: the line as long as it is, with the text inside single and
// double quotes and each character a backslash escapes blanked to "_", and nothing from a comment's "#" on. A #
// starts a comment at the line's start or after a character a command word may follow, a { excepted: a { is no
// shell metacharacter, so the # of a ${#arr[@]} length or a {#} starts none (issue #835). A backtick or a $( inside
// double quotes opens code again until it closes. A backslash that ends the line is kept, so a continued line
// still reads as one. The line starts inside the strings and substitutions the line before left open (open), and
// the second result is what it leaves open for the next, so a done inside a string that spans lines is no code
// (issue #814); a comment ends the line with them as they stand, and the third result says the line was cut
// there, which workflowScriptLine reports when an arithmetic, where bash starts no comment, is open at the cut
// (issue #835). The order of the cases
// below is load-bearing: inside single quotes nothing but the closing quote counts, so that case comes first; a
// backslash escapes the next character in code and in double quotes alike, so it comes before the quotes and the
// substitutions; and inside double quotes only a closing quote, a backtick and a $( count, so those come before
// the case that blanks the rest of a double-quoted string, which comes before the cases that read code alone.
func workflowShellCode(line string, open workflowShellQuotes) (string, workflowShellQuotes, bool) {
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
		depth = slices.Clone(open.depth) // the open brackets of each $( substitution
	)

	if len(open.stack) > 0 {
		stack = slices.Clone(open.stack)
	}

	left := func() workflowShellQuotes {
		if len(stack) == 1 && len(depth) == 0 {
			return workflowShellQuotes{}
		}

		return workflowShellQuotes{stack: stack, depth: depth}
	}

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
		case c == '#' && (i == 0 || (line[i-1] != '{' && strings.ContainsRune(workflowCommandStart, rune(line[i-1])))):
			return string(out[:i]), left(), true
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

	return string(out), left(), false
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

// workflowKeyName returns a key as the scan reads it: without its surrounding spaces and the quotes it may be
// written in, so "timeout-minutes" and "run" name the same keys as timeout-minutes and run (issue #814).
func workflowKeyName(key string) string {
	return strings.Trim(strings.TrimSpace(key), `"'`)
}

// workflowKeyOpens reports whether a key's value, as workflowKeyValue reads it, opens a block on the lines under
// the key: nothing on the key's line, or a block indicator.
func workflowKeyOpens(value string) bool {
	return value == "" || strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">")
}

// workflowYAMLQuoted reads a value written in YAML quotes: its text without the one pair of surrounding quotes,
// whether it starts with a quote, and whether that quote closes on the line, with nothing after it but a " #"
// comment. The closing quote is the first one no escape covers: a backslash's in double quotes, a doubled ”
// in single quotes. A value the line does not close continues on the next one, which YAML folds into it (issue
// #814).
func workflowYAMLQuoted(value string) (inner string, quoted, closed bool) {
	if value == "" || (value[0] != '"' && value[0] != '\'') {
		return value, false, false
	}

	quote := value[0]

	for at := 1; at < len(value); at++ {
		switch {
		case quote == '"' && value[at] == '\\':
			at++
		case value[at] != quote:
		case quote == '\'' && at+1 < len(value) && value[at+1] == '\'':
			at++
		default:
			rest := value[at+1:]
			if trimmed := strings.TrimLeft(rest, " \t"); trimmed == "" || (len(trimmed) < len(rest) && trimmed[0] == '#') {
				return value[1:at], true, true
			}

			return value, true, false
		}
	}

	return value, true, false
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

		if site.folded || !site.script {
			// Inside a job but on no line of a run: script the scan reads one by one (issue #814): an env:
			// value runs nothing, and a with: value's timeout is no command; a curl handed to an action under
			// with: may be run as shell, and anything else - a key's line, a flow-mapping step, a block under
			// another key, a run: value YAML folds - the scan cannot place in a script, so it reports it. A
			// folded line is still counted below: more, never less.
			if !site.folded && (site.block == "env" || (site.block == "with" && item.kind == workflowTimeoutKind)) {
				continue
			}

			problems = append(problems, fmt.Sprintf("%s:%d: %s writes a %s %s, which is no line of a run: script these checks read, so they cannot place it in one and count its budget: write it in the step's run: script as a literal block (run: |) (issue #814): %s",
				workflow, item.line, workflowSiteLabel(site), item.kind, workflowSitePlace(site), item.text))

			if !site.script {
				continue
			}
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
// in the job fails the budget test rather than being counted with a repeat that belongs to another loop. A script
// line is compared as the scan read it, so a one-line run: written in YAML quotes holds its loop without them
// (issue #814).
func workflowJobHolds(lines []string, sites map[int]workflowCurlSite, job, loopLine string) bool {
	for i, line := range lines {
		site, ok := sites[i+1]
		if !ok || site.job != job {
			continue
		}

		if strings.TrimSpace(line) == loopLine || (site.script && site.text == loopLine) {
			return true
		}
	}

	return false
}

// workflowSiteLabel names where a line sits for a message: its step, or its job when it belongs to no step.
func workflowSiteLabel(site workflowCurlSite) string {
	if site.stepLine == 0 {
		return "job " + site.job
	}

	return workflowStepLabel(site)
}

// workflowSitePlace says where a line that is no script line the scan reads sits, for a message (issue #814).
func workflowSitePlace(site workflowCurlSite) string {
	switch {
	case site.folded:
		return "in a run: value that is no literal block (|, |- or |+), which YAML folds into one shell line with the lines around it"
	case site.keyLine:
		return "on a key's line of the workflow, such as a step written as a flow mapping"
	case site.block != "":
		return "deeper than its " + site.block + ": key"
	default:
		return "on a line that sits under no key opening a block"
	}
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
//
// The cases at the end pin how the scan reads a script's heredocs, quotes and one-line run: values (issue #814): a
// heredoc its script never ends, an indented line that ends no heredoc, a <<- and a quoted heredoc's own
// terminators, a shift inside arithmetic, which opens no heredoc, a (( that no )) closes on its line, which
// opens nested subshells and a real heredoc, a string left open at a line's end, which holds
// the done written after it, a one-line run: in YAML quotes with a comment after the quotes, which is no folded
// value, and a loop opener after "time -p", which no do: can pair.
//
// Among them sit the cases that pin how the scan reads arithmetic (issue #835): a shift, bare or by a number, on
// the first line of an arithmetic whose )) sits on a later line, which opens no heredoc and ends none at its word;
// a case pattern inside a $( ... ) inside arithmetic, with and without its parentheses, which closes no bracket of
// it, also for a case written after an if, elif, while or until, a !, a time, a time -p, a time -- or a
// time -p --, or right after the close of a case pattern there, whether written "a)" or "(a)", while a case after
// a substitution's ) is that command's argument and opens none (issue #846); an arithmetic
// the script never closes and a carried one a later line ends with a single ), the two shapes the scan reports rather
// than reads; a heredoc inside a substitution inside arithmetic, whose done is data; a
// case that is grep's argument there, no case statement; a ${#arr[@]} length, whose # starts no comment, on its
// own and inside the subshells around a heredoc whose done is data; a done that names an arithmetic's variable,
// no loop's close; and 40 substitutions nested inside one arithmetic, which the walk reads in time.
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

	// deepArithmetic is one shell line of 40 substitutions, each holding an arithmetic, inside the arithmetic the
	// line opens: balanced, and a line bash 5.3.9 reads and runs (auditor finding 2, issue #835).
	deepArithmetic := "(( " + strings.Repeat("$( (( ", 40) + "1" + strings.Repeat(" )) )", 40) + " ))"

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
			workflow:    workflowCurlFixture("10", "30", "arr=()", "n=${#arr[@]}; for a in x y; do "+curl+"; done"),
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
		{
			// A heredoc its script never ends swallows the rest of the script as its body, whose loops the scan
			// cannot read: the script's end is reported rather than the loops there passed over (issue #814). This
			// pins the report the scan makes today, which a finer terminator reading must keep.
			name:        "heredoc never terminated before the script ends",
			workflow:    workflowCurlFixture("10", "30", loop, "cat <<EOF", curl, "done"),
			budgetCheck: true,
			want:        []string{"never reaches"},
		},
		{
			// A <<word heredoc ends on the word itself: the two spaces the line "  EOF" carries past the literal
			// block's own indentation keep it in the body, so the done: below it is data too and the loop stays
			// open over the curl after the heredoc, which it runs twice with no declaration to cover it (issue
			// #814). A scan that trims the line ends the heredoc there and reads the loop as closed.
			name:        "indented terminator does not end a heredoc",
			workflow:    workflowCurlFixture("10", "30", loop, "cat <<EOF", "  EOF", "done", "EOF", curl, "done"),
			budgetCheck: true,
			want:        []string{"declares no repeat", loop},
		},
		{
			// A <<- heredoc ends on its word once the line's leading tabs are stripped, and a quoted <<'EOF' on
			// the word its quotes write: the curl after both runs once, 200 s of the step's 300 (issue #814). This
			// pins what the scan reads today.
			name:        "dash and quoted heredoc terminators end their heredocs",
			workflow:    workflowCurlFixture("10", "5", "cat <<-EOF", "\tEOF", "cat <<'EOF'", "EOF", curl),
			budgetCheck: true,
		},
		{
			// A << inside arithmetic is a left shift, no heredoc: the loop's done is a done, so the curl before it
			// runs twice and the one after it once, 600 s over the step's 300 (issue #814). The sum says which
			// reading the scan took: a false heredoc swallows the done, and both curls then read as the loop's,
			// 800 s.
			name:        "shift inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("15", "5", loop, "n=$(( a << n ))", curl, "done", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// The same for a shift by a number, which the scan reads today: the declared loop's two passes are
			// counted, and their 400 s overrun the step's 300 (issue #814).
			name:        "shift by a number opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=$((1<<2))", loop, curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// A (( that bash does not close with )) on its line is no arithmetic: bash reads two nested subshells,
			// and the <<EOF after them opens a real heredoc whose body is the done line (issue #814). The loop
			// stays open over the curl, whose two passes no declaration covers. A scan that reads every (( as
			// arithmetic opens no heredoc, takes that done as the loop's, and counts the curl once.
			name:        "heredoc inside nested subshells opened by (( is still a heredoc",
			workflow:    workflowCurlFixture("10", "30", loop, "((cd /tmp && cat <<EOF) > f)", "done", "EOF", curl, "done"),
			budgetCheck: true,
			want:        []string{"declares no repeat", loop},
		},
		{
			// A << on the first line of a (( whose )) is on a later line is a shift: bash reads the (( as
			// arithmetic over its lines, and the script writes no heredoc. The done below it is a done, so the
			// loop holds the curl before it twice and the one after it once, 600 s over the step's 300 (issues
			// #835, #814). A scan that reads the << as a heredoc reads the done as its body, keeps the loop open
			// over both curls, and reports 800 s and a heredoc that never ends.
			name:        "shift on the first line of a multi-line arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("15", "5", loop, "(( x = n << shift", "))", curl, "done", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// The same, with a later line that is exactly the word the false heredoc would take: that line ends
			// it, so the false heredoc is not even reported as one never terminated, and the done it swallowed
			// is still no done (issues #835, #814). The sum says which reading the scan took: the false heredoc
			// keeps the loop open over both curls, 800 s, where the shift gives the loop's 400 s and the curl
			// after it 200 s, and the row wants the 600 s.
			name:        "shift on the first line of a multi-line arithmetic ends no heredoc at its word",
			workflow:    workflowCurlFixture("15", "5", loop, "(( x = n << shift", "))", curl, "done", "shift", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// A shift by a number on the first line of a multi-line arithmetic opens no heredoc today either: a
			// heredoc's bare word has to start with a letter or an underscore, so the "2" is no word of one. The
			// loop's two passes and the curl after it are 600 s of the step's 300 (issues #835, #814), and the row
			// pins that reading the arithmetic over its lines keeps them.
			name:        "shift by a number on the first line of a multi-line arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("15", "5", loop, "echo $(( n << 2", "))", curl, "done", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// The same with a later line that is exactly the "2": it is no heredoc word, so the done below it is
			// the loop's and the curls are 600 s of the step's 300 (issues #835, #814).
			name:        "shift by a number on a multi-line arithmetic ends no heredoc at its word",
			workflow:    workflowCurlFixture("15", "5", loop, "echo $(( n << 2", "))", curl, "done", "2", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// A case pattern's ")" inside a $( ... ) inside a (( ... )) closes no bracket of the arithmetic, so the
			// ) after the esac is the arithmetic's close and the << after it is a shift: the script writes no
			// heredoc, and the done below stands (issues #835, #814). A scan that counts that ")" against its
			// bracket depth takes the << b for a heredoc, whose body is the curl and the done below it up to the "b"
			// line, and keeps the loop open over both curls, 800 s where the row wants the loop's 400 s and the
			// curl after it 200 s. Bash 5.3.9 accepts this script unchanged: it runs the loop's body twice and
			// evaluates the arithmetic as a shift, so the row pins a script a shell does run. Its own lines set x to
			// the a the pattern matches, so the case writes the 1 the arithmetic shifts, and b, the fixture writing
			// them under "set -euo pipefail", which fails an unset name in arithmetic; b is a function too, so the b
			// line, which only the reading this row rules out takes for a heredoc's terminator, runs as a command
			// all the same. The pattern's own parentheses are what it needs: bash misreads the same arithmetic
			// written as $(( ... )) and takes the << b there for a heredoc, which is why no row pins that form. This
			// row is a pin: it passes before the scan reads a substitution inside arithmetic as a region of its own
			// and after, the pattern's own ( balancing its ) in any bracket depth, and it holds that reading of the
			// case statement.
			name:        "parenthesised case pattern inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("15", "5", "x=a", "b=0", "b() { :; }", loop, "(( $(case $x in (a) echo 1;; esac) << b ))", curl, "done", "b", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// The same pattern without its parentheses: bash 5.3.9 reads the ")" after the esac as the
			// substitution's close and the << after it as the arithmetic's shift, so it accepts this script and
			// runs the loop's body twice, with no heredoc warning, x, b and the b function set as the row above sets
			// them (issues #835, #814). The scan reads the a) as the pattern's close of the case statement it counts,
			// so only the ")" after the esac closes the substitution, the << b stays the arithmetic's shift, and the
			// step holds the loop's 400 s and the
			// curl after it 200 s, which the row wants. A scan that counted that a) against the $() its bracket
			// depth held open read the ")" after the esac as closing nothing, no )) following, and the (( as two
			// subshells: the << b was then a heredoc whose body held the curl and the done below it up to the
			// "b" line, both curls counted as the loop's, and the step's 800 s stood.
			name:        "unparenthesised case pattern inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("15", "5", "x=a", "b=0", "b() { :; }", loop, "(( $(case $x in a) echo 1;; esac) << b ))", curl, "done", "b", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// Inside the arithmetic's $( ... ), an if starts its case statement: the case is no command's first word,
			// where the substitution's case words are read, so the a) is no pattern's close to the scan: it closes
			// the substitution, the ) after the fi closes the arithmetic as no )), and the << true then reads as a
			// heredoc whose body holds the loop opener and its curl, up to the true line, so the loop is never seen
			// and the curl counts once, 200 s of the step's 300 (issue #846). The row's own lines set x and true
			// before the arithmetic, because the fixture writes its lines under "set -euo pipefail", which fails an
			// unset name in the case's word and in the arithmetic's shift alike: with both set and x not the a the
			// case matches, the case runs no branch and the if's then does, bash 5.3.9 reads the line as arithmetic
			// and runs the loop twice, 400 s of that step, which the row wants.
			name:        "case after an if inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=1", "true=0", "(( n = $(if case $x in a) true;; esac; then echo 2; fi) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// The same for the case an elif holds (issue #846), with x and true set as the row above sets them.
			name:        "case after an elif inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=1", "true=0", "(( n = $(if true; then echo 1; elif case $x in a) true;; esac; then echo 2; fi) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// The same for the case a while's condition holds (issue #846), which bash 5.3.9 reads as arithmetic
			// with x and true set as the row above sets them. The loop the scan reads on the raw line writes its
			// case's "false;;" before its "; do", which that reading cannot pair, so it reports the opener as one it
			// would count one pass of: a report of its own, over and above the curl the loop of the row's script
			// holds twice. x is set to a, the case's one branch, so that branch's false is the while's condition and
			// the substitution writes the 2 the arithmetic shifts.
			name:        "case after a while inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=a", "true=0", "(( n = $(while case $x in a) false;; esac; do echo 2; break; done; echo 2) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s", "a shell loop's opener"},
		},
		{
			// The same for the case an until's condition holds (issue #846), which bash 5.3.9 reads as arithmetic
			// with x and true set as the row above sets them, with the report the raw line's loop reading makes of
			// that opener, as the row above notes.
			name:        "case after an until inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=1", "true=0", "(( n = $(until case $x in a) true;; esac; do echo 2; break; done; echo 2) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s", "a shell loop's opener"},
		},
		{
			// A case statement written after a case pattern's ")" starts no command either: the scan reads the
			// inner case as none, so the b) that closes its pattern closes the substitution, and the << true after
			// the outer esac opens a false heredoc that swallows the loop opener and its curl (issue #846). With x
			// set to the c of the outer case's second branch, through which the substitution writes the 4 the
			// arithmetic shifts, and y and true set as the rows above set them, bash 5.3.9 reads the line as
			// arithmetic and runs the loop twice: 400 s of the step's 300.
			name:        "case after a case pattern inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=c", "y=1", "true=0", "(( n = $(case $x in a) case $y in b) echo 3;; esac;; c) echo 4;; esac) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// The ) of a parenthesised pattern, the (a) of this case, closes no bracket of the substitution. A scan
			// that counts that ( against the substitution's depth keeps no pattern's close for the (a)'s ), and a )
			// is no command start either, so it counts no case written after it, as the body of that pattern's
			// branch (reviewer finding, issue #846). The b) after that case's own pattern then stands for a pattern's
			// close, the esac after it closes the case the scan did count, the c) after the outer pattern closes the
			// substitution, and the ) after the outer esac closes no )): the << true reads as a heredoc that swallows
			// the loop opener and its curl, which counts once, 200 s of the step's 300. Bash 5.3.9 reads the line as
			// arithmetic and runs the loop below twice: with x the c of the outer case's second branch, its echo 4 is
			// what the substitution writes and what the arithmetic shifts by the true set to 0, and y, no b, runs no
			// echo 3 in the inner case, so the step holds 400 s, which the row wants.
			name:        "case after a parenthesised case pattern inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=c", "y=1", "true=0", "(( n = $(case $x in (a) case $y in b) echo 3;; esac;; c) echo 4;; esac) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// After a substitution's ")" bash reads a case as the argument of the command around it, no statement
			// (issue #846): its pattern's ) closes nothing, so the ) after the substitution is the substitution's
			// own close, the << true stays the arithmetic's shift, and the loop the row writes below stands, its
			// curl running twice, 400 s over the step's 300, which the row wants. A scan that took that case for a
			// statement counts the ) after the substitution as its pattern's close, keeps the substitution open,
			// reads the << true as a heredoc that swallows the loop opener and its curl, counts the curl once (200
			// s of the step's 300) and reports the arithmetic never closed: the row wants the 400 s, and that
			// "never closed" report is the one it rules out, which this table has no field for. The substitution
			// holds a substitution of its own, whose ) is the one bash never reads a case after. true is set before
			// the arithmetic because the fixture's "set -euo pipefail" fails an unset name in its shift.
			name:        "case after a substitution inside arithmetic is an argument",
			workflow:    workflowCurlFixture("10", "5", "true=0", "(( n = $(echo $(echo 1) case | wc -w) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// A ! before the case of an if's condition starts no command word the scan reads, so it reads no case
			// after "if !" either: the substitution's ) then closes the substitution, the ) after the fi closes
			// the arithmetic as no )), and the << true reads as a heredoc over the loop opener and its curl, so the
			// loop is never seen and the curl counts once, 200 s of the step's 300 (issue #846). Bash 5.3.9 reads
			// the line as arithmetic with x and true set as the rows above set them: with x the a the case matches,
			// that branch's false is what the ! negates into the if's 0, so the substitution writes the 2 the
			// arithmetic shifts and the loop below runs twice, 400 s, which the row wants.
			name:        "case after a ! inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=a", "true=0", "(( n = $(if ! case $x in a) false;; esac; then echo 2; fi) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// The same for the case written after "time", which prefixes the if's condition with a pipeline bash
			// times and the scan reads as no word before the case: the ) after the fi closes the arithmetic as no
			// )), and the << true reads as the heredoc of the row above (issue #846). With x and true set as the
			// rows above set them, and x not the a the case matches, the if's then runs and the loop below twice,
			// 400 s, which the row wants.
			name:        "case after a time inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=1", "true=0", "(( n = $(if time case $x in a) true;; esac; then echo 2; fi) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// The same for a case written after "time -p": the option word leaves no time right before the case, so
			// the scan reads neither a time nor a command start there and counts no case, the ) after the fi closes
			// the arithmetic as no )), and the << true reads as the heredoc of the rows above, which swallows the
			// loop opener and its curl and counts the curl once, 200 s of the step's 300 (auditor finding, issue
			// #846). Bash 5.3.9 takes the -p and times the if's condition through it, reading the line as arithmetic:
			// with x, set as the rows above set it, not the a the case matches, that case runs no branch and the
			// if's then writes the 2 the arithmetic shifts by the true set to 0, so the loop below runs twice, 400 s,
			// which the row wants.
			name:        "case after a time -p inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=1", "true=0", "(( n = $(if time -p case $x in a) true;; esac; then echo 2; fi) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// The same for "time --", the other way bash 5.3.9 takes an option word of its own before the case: the
			// scan reads no time right before the case there either, so the heredoc and the curl it counts once are
			// the row above's, and the row wants the loop's 400 s of the step's 300 (issue #846).
			name:        "case after a time -- inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=1", "true=0", "(( n = $(if time -- case $x in a) true;; esac; then echo 2; fi) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// Bash 5.3.9 reads "time -p --" as the time keyword with both of its options before the command, so
			// the case is a statement there and its pattern's ) closes nothing of the arithmetic: the ) after the
			// fi closes the arithmetic as no )), the << true stays the arithmetic's shift, and the loop the row
			// writes below stands, its curl running twice, 400 s over the step's 300 (issue #846). With x, set as
			// the rows above set it, not the a the case matches, that case runs no branch and the if's then writes
			// the 2 the arithmetic shifts by the true set to 0. A scan that read only the last option word before
			// the case, finding no time right before it, counts no case there: the a) then closes the substitution,
			// the ) after the fi closes the arithmetic as no )), and the << true reads as a heredoc that ends at the
			// true below and swallows the loop opener and its curl, which counts once, 200 s of the step's 300, so
			// it reports nothing at all, where the row wants the loop's 400 s.
			name:        "case after a time -p -- inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=1", "true=0", "(( n = $(if time -p -- case $x in a) true;; esac; then echo 2; fi) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// The same for a while's condition that a ! negates (issue #846), with x and true set as the rows
			// above set them: with x not the a the case matches, the ! makes that 0 into a 1, the while's body
			// does not run, and the substitution writes the 2 the echo after the loop prints.
			name:        "case after a ! inside a while inside arithmetic opens no heredoc",
			workflow:    workflowCurlFixture("10", "5", "x=1", "true=0", "(( n = $(while ! case $x in a) false;; esac; do echo 2; break; done; echo 2) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// An if written as a command's argument starts no statement either, so the case after it is that
			// command's argument too: the ) after wc closes the substitution and the << true stays the arithmetic's
			// shift, which leaves the loop the row writes below standing, its curl running twice, 400 s over the
			// step's 300 (issue #846). A scan that read the case as a statement, counting it after the if before
			// it, would take that ) for the case pattern's close, read the << true as a heredoc that swallows the
			// loop and its curl, and count the curl once, 200 s, which fits the step and reports nothing.
			name:        "if as an argument leaves the following case uncounted",
			workflow:    workflowCurlFixture("10", "5", "true=0", "(( n = $(echo if case | wc -w) << true ))", loop, curl, "true", "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// An arithmetic the script never closes carries over every line after it, where a << would read as a
			// shift and the rest of the script as arithmetic the scan cannot read: the script's end is reported
			// rather than the lines there passed over (issue #835). A scan that drops the arithmetic at the end of
			// the line that opens it reads the echo hi below as code and reports nothing, the script holding no
			// curl, so the row, which wants the arithmetic's report, fails it.
			name:        "arithmetic the script never closes is reported",
			workflow:    workflowCurlFixture("10", "30", "(( x = n << shift", "echo hi"),
			budgetCheck: true,
			want:        []string{"an arithmetic (( opened here is never closed"},
		},
		{
			// A carried arithmetic needs its )) to be arithmetic: a later line that ends it with a ) and no ))
			// is one bash reads as the close of nested subshells, whose << would open heredocs the scan did not
			// read, so the line is reported (issue #835). A scan that ends the arithmetic at that ) and reports
			// nothing here fails the row, which wants the report.
			name:        "carried arithmetic a later line ends with a single ) is reported",
			workflow:    workflowCurlFixture("10", "30", "(( x = n << y", ") > f)", "y"),
			budgetCheck: true,
			want:        []string{"a ) closes no bracket of the arithmetic (( opened on an earlier line"},
		},
		{
			// A << inside a $( ... ) inside arithmetic opens a real heredoc, whose body is data: the done written
			// there closes no loop, so the loop holds the curl before it twice and the one after it once, 600 s
			// over the step's 300 (issues #835, #814). The shape is the one bash reads: the arithmetic's )) sits on
			// a line of its own, after the heredoc's word. This row passes today, where the arithmetic is not read
			// over its lines and the << opens a heredoc anyway, and it pins that carrying the arithmetic does not
			// turn that heredoc into a shift, whose dropped body would let the done close the loop (400 s).
			name:        "heredoc inside a substitution inside arithmetic hides its done",
			workflow:    workflowCurlFixture("15", "5", loop, "n=$(( $(cat <<END", "done", "END", ") + 1 ))", curl, "done", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// A string left open at a line's end carries into the next line, so the done it holds is text and
			// closes nothing: the loop stays open over the curl, whose two passes no declaration covers (issue
			// #814). A scan that reads each line alone closes the loop at that done and counts the curl once.
			name:        "done inside a string that spans lines closes no loop",
			workflow:    workflowCurlFixture("10", "30", loop, `echo "first`, "done", `last"`, curl, "done"),
			budgetCheck: true,
			want:        []string{"declares no repeat", loop},
		},
		{
			// A run: written in YAML quotes with a comment after the closing quote is a one-line script: the
			// comment is no part of the value and the quote closes on the line. The curl runs once, 200 s of the
			// step's 300, so nothing is reported (issue #814). A scan that reads the whole line as the value finds
			// the quote unclosed, reads the run: as folded, and reports a curl it cannot place.
			name:        "one-line quoted run with a trailing comment",
			workflow:    workflowCurlStepFixture("10", "5", []string{`run: "` + plainCurl + `" # download`}, nil),
			budgetCheck: true,
		},
		{
			// The same step under 3 minutes: the curl is counted once, and its 200 s overrun the step (issue
			// #814). This passes today, a folded line being counted all the same, so what it pins is that the run:
			// reads as the one-line script it is, not as a value YAML folds.
			name:        "one-line quoted run with a trailing comment the step outruns",
			workflow:    workflowCurlStepFixture("10", "3", []string{`run: "` + plainCurl + `" # download`}, nil),
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 200 s"},
		},
		{
			// A for after "time -p" starts no command these checks read, so its do: pairs with no opener and is
			// reported rather than the loop counted once (issue #814). This pins today's backstop.
			name:        "loop opener after time -p is reported by its do",
			workflow:    workflowCurlFixture("10", "30", "time -p for x in a b; do "+curl+"; done"),
			budgetCheck: true,
			want:        []string{"do:"},
		},
		{
			// Inside the $( ... ) of this arithmetic, "case" is the argument of grep, no case statement: the )
			// after grep's word closes the substitution and the )) after it closes the arithmetic, on its line,
			// as bash 5.3.9 reads it. The loop runs the curl before its done twice and the curl after it once,
			// 600 s of the step's 15 minutes, so nothing is reported (reviewer finding 1, issues #835, #814). A
			// scan that takes that case for a case statement counts the substitution's ) as a pattern's, closes
			// neither the substitution nor the arithmetic, and reports the arithmetic never closed.
			name:        "case as an argument inside arithmetic is no case statement",
			workflow:    workflowCurlFixture("30", "15", loop, "(( n = $(grep -c case f) ))", curl, "done", curl),
			loops:       declared,
			budgetCheck: true,
		},
		{
			// The # of a ${#arr[@]} length sits after a {, no separator a comment can start at, so it starts no
			// comment: the )) on the line closes the arithmetic, as bash 5.3.9 reads it, and the loop's two
			// passes plus the curl after it are 600 s of the step's 15 minutes (auditor finding 1, issues #835,
			// #814). A scan that reads that # as a comment start cuts the line's code at the ${, carries the
			// unclosed arithmetic over the lines below, and reports it never closed. arr holds one element, so the
			// length is 1 and the arithmetic is a status 0: an empty arr would make its 0 a status 1, which the
			// fixture's "set -euo pipefail" ends the script at, before the loop and its curl run at all.
			name:        "length in arithmetic is closed on its line",
			workflow:    workflowCurlFixture("30", "15", "arr=(a)", loop, "(( n = ${#arr[@]} ))", curl, "done", curl),
			loops:       declared,
			budgetCheck: true,
		},
		{
			// The arithmetic of the first line, inside the two subshells it opens, holds a ${#arr[@]} length
			// whose )) closes it on that line; the cat <<EOF below opens a real heredoc, whose body writes a
			// done that is data and closes no loop. bash 5.3.9 runs this body twice, with no heredoc warning,
			// so the loop holds the curl before true )) twice and the curl after its done once, 600 s of the
			// step's 7 minutes (auditor finding 1, issues #835, #814). A scan that cuts the first line's code at
			// the ${ of the length carries that arithmetic over the <<EOF, where a << is a shift and opens no
			// heredoc: the done after it closes the loop, and the step's 400 s fit its budget, so nothing is
			// reported. arr holds one element, so the length is 1 and the arithmetic a status 0; an empty arr's 0
			// is a status 1, which the fixture's "set -euo pipefail" ends the script at, that first line alone.
			name: "subshells around an arithmetic length keep the heredoc and the loop",
			workflow: workflowCurlFixture("30", "7",
				"arr=(a)", loop, "( ( (( n = ${#arr[@]} ))", "cat <<EOF", "done", "EOF", curl, "true ))", "done", curl),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 600 s"},
		},
		{
			// A done written as the variable of an arithmetic is no loop's close: inside (( ... )) bash 5.3.9
			// reads done as a name, and the )) after it ends the line's arithmetic. The loop's two passes over
			// the curl are 400 s, over the step's 5 minutes (reviewer finding 2, issues #835, #814). A scan that
			// reads that word as a done closes the loop on the arithmetic's line, counts the curl once, and
			// reports nothing, 200 s of the step's 300.
			name:        "loop word inside arithmetic closes no loop",
			workflow:    workflowCurlFixture("10", "5", loop, "(( done = n << 1 ))", curl, "done"),
			loops:       declared,
			budgetCheck: true,
			want:        []string{`step "Download the tool"`, "curls' worst cases add up to 400 s"},
		},
		{
			// One line of 40 substitutions, each holding an arithmetic, inside the arithmetic the line opens:
			// balanced, and bash 5.3.9 accepts it and runs the loop's body twice. The loop holds the curl twice,
			// 400 s of the step's 15 minutes, so nothing is reported (auditor finding 2, issues #835, #814). The
			// row pins that the walk finishes at all: the lookahead on each (( re-read the rest of the line, four
			// times over per level, so this line alone took longer than any run may (see deepArithmetic).
			name:        "deeply nested substitutions inside arithmetic are read in time",
			workflow:    workflowCurlFixture("30", "15", loop, deepArithmetic, curl, "done"),
			loops:       declared,
			budgetCheck: true,
		},
		{
			// The # on the arithmetic's second line starts no comment in bash, which reads it as arithmetic's own
			// text; the scan cuts the line's code there and cannot tell where the arithmetic, open on the line,
			// closes, so it reports rather than reads on (issue #835). A scan that reads the rest of the line as
			// arithmetic closes it at the )), finds nothing to report, and would pass over a shape it cannot read.
			name:        "comment inside an arithmetic open on its line is reported",
			workflow:    workflowCurlFixture("10", "30", "(( x = 1 +", "2 #)) || true", "+ 3 ))"),
			budgetCheck: true,
			want:        []string{"a # inside an arithmetic (( ... )) still open on this line reads to these checks as a comment"},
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

// pinPathsChangedScript is the shared decision script the cosign pin check and
// the OpenTofu pin checks run to see whether their pins changed (issue #1011).
const pinPathsChangedScript = ".github/scripts/pin-paths-changed.sh"

// infraToolsPinPaths are the path patterns the "Infra tools" workflow hands the
// decision script in both jobs: everything under infra/, the two scripts its
// jobs run, this workflow, and the decision script itself so a pull request that
// changes the decision runs the full checks.
var infraToolsPinPaths = []string{
	"infra/*",
	"dev/tofu.sh",
	"dev/infra-lock-compare.sh",
	".github/workflows/infra-tools.yml",
	pinPathsChangedScript,
}

// infraToolsPushPaths are the paths the "Infra tools" workflow's push trigger
// must list: infra/** for the push filter's recursive glob, the two scripts its
// jobs run, this workflow, and the decision script itself.
var infraToolsPushPaths = []string{
	"infra/**",
	"dev/tofu.sh",
	"dev/infra-lock-compare.sh",
	".github/workflows/infra-tools.yml",
	pinPathsChangedScript,
}

// The two decision step names the "Infra tools" workflow writes.
const (
	infraTofuPinsDecisionName     = "Decide whether this change touches the OpenTofu pins"
	infraProviderLockDecisionName = "Decide whether this change touches the provider lock file"
)

// workflowPinStep is one step of a workflow job as these tests read it: the keys
// they assert on, its run: script, and its with: values.
type workflowPinStep struct {
	line     int
	name     string
	id       string
	uses     string
	run      string
	hasIf    bool
	ifValue  string
	hasShell bool
	shell    string
	with     map[string]string
}

// TestInfraToolsWorkflowRunsPinChecksOnlyWhenPinsChange pins the shape issue
// #1011 gives the "Infra tools" workflow: each job runs its checkout two
// commits deep, then a changes step that runs the shared script with exactly
// the pin paths, and every later step carries the guard of that step's pin
// output; no job has an if:, pull_request has no path filter, and the push paths
// and weekly schedule stay.
func TestInfraToolsWorkflowRunsPinChecksOnlyWhenPinsChange(t *testing.T) {
	t.Parallel()

	workflow := readRepoFile(t, tofuWorkflow)

	t.Run("triggers", func(t *testing.T) {
		t.Parallel()

		for _, problem := range infraToolsPinTriggerProblems(workflow) {
			t.Error(problem)
		}
	})

	for _, tc := range []struct {
		job      string
		decision string
	}{
		{job: "verify-tofu-pins", decision: infraTofuPinsDecisionName},
		{job: providerLockWorkflowJob, decision: infraProviderLockDecisionName},
	} {
		t.Run(tc.job, func(t *testing.T) {
			t.Parallel()

			for _, problem := range infraToolsPinDecisionProblems(workflow, tc.job, tc.decision, infraToolsPinPaths) {
				t.Error(problem)
			}
		})
	}
}

// TestInfraToolsPinDecisionRefusesWeakenedCopies pins that the check refuses
// copies of the "Infra tools" workflow weakened in the ways issue #1011's
// review named: an unquoted glob pattern, a shell: override, an if: on the
// checkout, a changes step with more than one command line and one whose
// command continues on a backslash.
func TestInfraToolsPinDecisionRefusesWeakenedCopies(t *testing.T) {
	t.Parallel()

	workflow := readRepoFile(t, tofuWorkflow)

	jobs := []struct {
		job      string
		decision string
	}{
		{job: "verify-tofu-pins", decision: infraTofuPinsDecisionName},
		{job: providerLockWorkflowJob, decision: infraProviderLockDecisionName},
	}

	mutations := []struct {
		name   string
		mutate func(t *testing.T, job string) string
		want   string
	}{
		{
			name: "an unquoted wildcard pattern",
			mutate: func(t *testing.T, job string) string {
				t.Helper()

				if strings.Contains(job, "'infra/*'") {
					return strings.ReplaceAll(job, "'infra/*'", "infra/*")
				}

				if !strings.Contains(job, "infra/*") {
					t.Fatalf("%s's job holds no infra/* pattern to unquote: a mutation unquotes the wildcard the decision step passes", tofuWorkflow)
				}

				return job
			},
			want: "without single quotes",
		},
		{
			name: "a changes step that overrides the shell",
			mutate: func(t *testing.T, job string) string {
				t.Helper()

				const id = "        id: changes\n"
				if !strings.Contains(job, id) {
					t.Fatalf("%s's job holds no changes step id: a mutation adds a shell: override beside it", tofuWorkflow)
				}

				return strings.Replace(job, id, id+"        shell: bash --noprofile --norc -euo pipefail -f {0}\n", 1)
			},
			want: "shell:",
		},
		{
			name: "a checkout gated by if: false",
			mutate: func(t *testing.T, job string) string {
				t.Helper()

				line := infraToolsStepUsesLine(t, job, "actions/checkout@")

				return strings.Replace(job, line, line+"        if: false\n", 1)
			},
			want: "if:",
		},
		{
			name: "a changes step that runs a set line before its command",
			mutate: func(t *testing.T, job string) string {
				t.Helper()

				line, indent, value := infraToolsChangesRunLine(t, job)
				block := indent + "run: |\n" + indent + "  set -euo pipefail\n" + indent + "  " + value

				return strings.Replace(job, line, block, 1)
			},
			want: "more than one command line",
		},
		{
			name: "a changes step whose command continues on a backslash",
			mutate: func(t *testing.T, job string) string {
				t.Helper()

				line, _, _ := infraToolsChangesRunLine(t, job)

				return strings.Replace(job, line, line+" \\", 1)
			},
			want: "backslash",
		},
	}

	for _, tc := range mutations {
		for _, j := range jobs {
			t.Run(tc.name+"/"+j.job, func(t *testing.T) {
				t.Parallel()

				doc := infraToolsMutateJob(t, workflow, j.job, func(job string) string {
					return tc.mutate(t, job)
				})

				got := infraToolsPinDecisionProblems(doc, j.job, j.decision, infraToolsPinPaths)
				if len(got) == 0 {
					t.Fatalf("%s with %s in %s draws no message, want one holding %q (issue #1011)", tofuWorkflow, tc.name, j.job, tc.want)
				}

				if joined := strings.Join(got, "\n"); !strings.Contains(joined, tc.want) {
					t.Errorf("infraToolsPinDecisionProblems() = %q for %s in %s, want a message holding %q", got, tc.name, j.job, tc.want)
				}
			})
		}
	}
}

// TestInfraToolsChangesStepPassesPatternsWithoutExpansion runs each job's
// actual changes step run: line under bash -e -c, the shell GitHub uses when a
// step names no shell:, in a fixture checkout that holds files under infra/ so
// an unquoted infra/* would expand. The workflow runs the script relative to the
// checkout root; here the run line's .github/scripts/pin-paths-changed.sh word
// is replaced by the repository script's absolute path, so the real script runs
// against the fixture repository. The pull request changes only
// infra/site/x.tf, which must match the single-quoted infra/* pattern and
// decide pin=true.
func TestInfraToolsChangesStepPassesPatternsWithoutExpansion(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"bash", "git", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH: running the changes step needs it", tool)
		}
	}

	workflow := readRepoFile(t, tofuWorkflow)

	script, err := filepath.Abs(filepath.Join(moduleRoot, pinPathsChangedScript))
	if err != nil {
		t.Fatalf("resolve %s: %v", pinPathsChangedScript, err)
	}

	for _, tc := range []struct {
		job      string
		decision string
	}{
		{job: "verify-tofu-pins", decision: infraTofuPinsDecisionName},
		{job: providerLockWorkflowJob, decision: infraProviderLockDecisionName},
	} {
		t.Run(tc.job, func(t *testing.T) {
			t.Parallel()

			stepRun := infraToolsChangesStepRun(t, workflow, tc.job, tc.decision)
			runLine := strings.Replace(stepRun, pinPathsChangedScript, script, 1)
			if runLine == stepRun {
				t.Fatalf("%s's %s job's changes step runs %q, which names no %s to replace with the repository script", tofuWorkflow, tc.job, stepRun, pinPathsChangedScript)
			}

			base := t.TempDir()
			repo := filepath.Join(base, "repo")
			home := filepath.Join(base, "home")
			tmp := filepath.Join(base, "tmp")

			for _, dir := range []string{repo, home, tmp} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatalf("create %s: %v", dir, err)
				}
			}

			env := map[string]string{
				"PATH":                os.Getenv("PATH"),
				"HOME":                home,
				"TMPDIR":              tmp,
				"LANG":                "C",
				"LC_ALL":              "C",
				"GIT_CONFIG_NOSYSTEM": "1",
				"GIT_CONFIG_GLOBAL":   os.DevNull,
				"GIT_AUTHOR_NAME":     "shift2eu pin-paths test",
				"GIT_AUTHOR_EMAIL":    "pin-paths@example.com",
				"GIT_COMMITTER_NAME":  "shift2eu pin-paths test",
				"GIT_COMMITTER_EMAIL": "pin-paths@example.com",
				"GIT_TERMINAL_PROMPT": "0",
			}

			git := func(args ...string) string {
				t.Helper()

				cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
				cmd.Env = envList(env)

				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %s in %s: %v\n%s", strings.Join(args, " "), repo, err, out)
				}

				return strings.TrimSpace(string(out))
			}

			git("init", "--quiet", "--initial-branch=main")

			writeFileMode(t, filepath.Join(repo, "README.md"), []byte("# A fixture for the changes step.\n"), 0o600)
			writeFileMode(t, filepath.Join(repo, "infra", "site", "main.tf"), []byte("# The site root.\n"), 0o600)
			writeFileMode(t, filepath.Join(repo, "infra", "tofu.yaml"), []byte("tofuVersion: v1.0.0\n"), 0o600)

			git("add", "--all")
			git("commit", "--quiet", "--message", "the base commit")
			git("checkout", "--quiet", "-b", "pr")

			writeFileMode(t, filepath.Join(repo, "infra", "site", "x.tf"), []byte("# A new site file.\n"), 0o600)

			git("add", "--all")
			git("commit", "--quiet", "--message", "the head commit")

			headSHA := git("rev-parse", "HEAD")

			git("checkout", "--quiet", "main")
			git("merge", "--quiet", "--no-ff", "--message", "the merge commit", "pr")

			eventPath := filepath.Join(base, "event.json")
			writeFileMode(t, eventPath, []byte(fmt.Sprintf("{\"pull_request\":{\"head\":{\"sha\":\"%s\"}}}\n", headSHA)), 0o600)

			outputPath := filepath.Join(base, "github-output")

			runEnv := make(map[string]string, len(env)+3)
			for name, value := range env {
				runEnv[name] = value
			}

			runEnv["GITHUB_EVENT_NAME"] = "pull_request"
			runEnv["GITHUB_EVENT_PATH"] = eventPath
			runEnv["GITHUB_OUTPUT"] = outputPath

			cmd := exec.Command("bash", "-e", "-c", runLine)
			cmd.Dir = repo
			cmd.Env = envList(runEnv)

			var stdout, stderr bytes.Buffer

			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			if err := cmd.Run(); err != nil {
				t.Fatalf("run the changes step under bash -e -c: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
			}

			got, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatalf("read GITHUB_OUTPUT %s: %v", outputPath, err)
			}

			if string(got) != "pin=true\n" {
				t.Errorf("GITHUB_OUTPUT = %q, want exactly %q: a pull request changing only infra/site/x.tf must match the infra/* pattern, and single quotes keep bash from expanding infra/* into the checkout's files (issue #1011)", got, "pin=true\n")
			}
		})
	}
}

// infraToolsMutateJob returns doc with the named job's lines replaced by
// mutate's result, so a mutation touches that job alone.
func infraToolsMutateJob(t *testing.T, doc, jobName string, mutate func(string) string) string {
	t.Helper()

	lines := strings.Split(doc, "\n")
	start := slices.Index(lines, "  "+jobName+":")
	if start < 0 {
		t.Fatalf("%s holds no %s job to mutate", tofuWorkflow, jobName)
	}

	end := len(lines)

	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}

		if workflowIndentation(lines[i]) <= workflowJobIndent {
			end = i

			break
		}
	}

	job := strings.Join(lines[start:end], "\n")
	mutated := mutate(job)

	out := make([]string, 0, len(lines))
	out = append(out, lines[:start]...)
	out = append(out, strings.Split(mutated, "\n")...)
	out = append(out, lines[end:]...)

	return strings.Join(out, "\n")
}

// infraToolsStepUsesLine returns the whole line of job that holds the step using
// the action, with its indentation and its line end, for a mutation to add a
// key beside it.
func infraToolsStepUsesLine(t *testing.T, job, action string) string {
	t.Helper()

	for _, line := range strings.Split(job, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "- uses: "+action) {
			return line + "\n"
		}
	}

	t.Fatalf("%s holds no step using %s to mutate", tofuWorkflow, action)

	return ""
}

// infraToolsChangesRunLine returns the line of job that runs the decision
// script, its indentation and its run: value, for a mutation to rewrite it.
func infraToolsChangesRunLine(t *testing.T, job string) (line, indent, value string) {
	t.Helper()

	for _, raw := range strings.Split(job, "\n") {
		trimmed := strings.TrimSpace(raw)
		if !strings.HasPrefix(trimmed, "run:") {
			continue
		}

		value := strings.TrimSpace(strings.TrimPrefix(trimmed, "run:"))
		if !strings.Contains(value, pinPathsChangedScript) {
			continue
		}

		indent := raw[:len(raw)-len(strings.TrimLeft(raw, " "))]

		return raw, indent, value
	}

	t.Fatalf("%s holds no run: line naming %s to mutate", tofuWorkflow, pinPathsChangedScript)

	return "", "", ""
}

// infraToolsChangesStepRun returns the run: script of the named job's changes
// step, failing when the workflow holds none.
func infraToolsChangesStepRun(t *testing.T, workflow, jobName, decisionName string) string {
	t.Helper()

	job := workflowJobLines(workflow, jobName)
	if job == nil {
		t.Fatalf("%s holds no %s job", tofuWorkflow, jobName)
	}

	for _, step := range workflowPinSteps(job) {
		if step.id == "changes" {
			if step.run == "" {
				t.Fatalf("%s's %s job's changes step holds no run: script", tofuWorkflow, jobName)
			}

			return step.run
		}
	}

	t.Fatalf("%s's %s job holds no changes step named %q", tofuWorkflow, jobName, decisionName)

	return ""
}

// infraToolsPinDecisionProblems returns one line per fact the named job of the
// "Infra tools" workflow breaks about the pin-path decision: no job-level if:,
// a checkout two commits deep without credentials, a changes step right after
// it running the shared script with exactly patterns, and every later step
// gated by the changes output.
func infraToolsPinDecisionProblems(workflow, jobName, decisionName string, patterns []string) []string {
	job := workflowJobLines(workflow, jobName)
	if job == nil {
		return []string{fmt.Sprintf("%s holds no %s job, so nothing decides whether its pin paths changed", tofuWorkflow, jobName)}
	}

	var problems []string

	fail := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	for _, line := range job {
		if workflowIndentation(line) == workflowJobKeyIndent && strings.HasPrefix(strings.TrimSpace(line), "if:") {
			fail("%s's %s job carries a job-level if: (%q): a skipped job reports nothing on the run it skips, so it cannot be a required check (issue #1011)",
				tofuWorkflow, jobName, strings.TrimSpace(line))
		}
	}

	steps := workflowPinSteps(job)

	checkoutIdx := -1

	for i, step := range steps {
		if !strings.HasPrefix(step.uses, "actions/checkout@") {
			continue
		}

		if checkoutIdx < 0 {
			checkoutIdx = i
		}

		if got := step.with["fetch-depth"]; got != "2" {
			fail("%s's %s job checkout sets fetch-depth: %q, want 2: the changes step diffs the merge commit against its first parent (issue #1011)",
				tofuWorkflow, jobName, got)
		}

		if got := step.with["persist-credentials"]; got != "false" {
			fail("%s's %s job checkout sets persist-credentials: %q, want false: the job reads a public pin and writes nothing back (issue #1011)",
				tofuWorkflow, jobName, got)
		}
	}

	if checkoutIdx < 0 {
		fail("%s's %s job holds no actions/checkout step, so there is no checkout for the changes step to follow (issue #1011)", tofuWorkflow, jobName)

		return problems
	}

	changesIdx := checkoutIdx + 1
	if changesIdx >= len(steps) {
		fail("%s's %s job holds no step after the checkout, want the changes step %q (issue #1011)", tofuWorkflow, jobName, decisionName)

		return problems
	}

	decision := steps[changesIdx]
	if decision.name != decisionName {
		fail("%s's %s job step after the checkout is named %q, want %q (issue #1011)", tofuWorkflow, jobName, decision.name, decisionName)
	}

	if decision.id != "changes" {
		fail("%s's %s job's %q step has id: %q, want changes (issue #1011)", tofuWorkflow, jobName, decisionName, decision.id)
	}

	for i, step := range steps {
		if i > changesIdx {
			break
		}

		if !step.hasIf {
			continue
		}

		if i == changesIdx {
			fail("%s's %s job's changes step carries if: %q, want none: the decision must run on every event (issue #1011)",
				tofuWorkflow, jobName, step.ifValue)

			continue
		}

		fail("%s's %s job step %q on line %d before the changes step carries if: %q, want none: every step up to and including the decision must run on every event so the decision reads the checkout's merge commit (issue #1011)",
			tofuWorkflow, jobName, step.name, step.line, step.ifValue)
	}

	if decision.hasShell {
		fail("%s's %s job's changes step carries shell: %q, want none: the step runs under bash's default shell, and every pattern argument is single-quoted so no shell override is needed (issue #1011)",
			tofuWorkflow, jobName, decision.shell)
	}

	// The one-line form is the pinned contract: exactly one command line, no
	// backslash continuation, no second command and no set line, with every
	// pattern argument single-quoted so bash expands no pattern into the
	// checkout's files.
	words, reason := workflowPinDecisionWords(decision.run)

	switch {
	case reason != "":
		fail("%s's %s job's changes step runs %q, %s (issue #1011)",
			tofuWorkflow, jobName, decision.run, reason)
	case len(words) == 0 || words[0] != pinPathsChangedScript:
		fail("%s's %s job's changes step runs %q, want %s with exactly the pin paths %v (issue #1011)",
			tofuWorkflow, jobName, decision.run, pinPathsChangedScript, patterns)
	default:
		got := slices.Clone(words[1:])
		slices.Sort(got)
		want := slices.Clone(patterns)
		slices.Sort(want)

		if !slices.Equal(got, want) {
			fail("%s's %s job's changes step runs %s with paths %v, want exactly %v: a pull request that changes the decision script or a path it watches runs the full check (issue #1011)",
				tofuWorkflow, jobName, pinPathsChangedScript, got, want)
		}
	}

	const guard = "steps.changes.outputs.pin != 'false'"

	for i := changesIdx + 1; i < len(steps); i++ {
		step := steps[i]

		if !step.hasIf {
			fail("%s's %s job step %q on line %d has no if: guard %q: it runs only when the changes step says the pin may have changed (issue #1011)",
				tofuWorkflow, jobName, step.name, step.line, guard)

			continue
		}

		if step.ifValue != guard && step.ifValue != "${{ "+guard+" }}" {
			fail("%s's %s job step %q on line %d carries if: %q, want %q (issue #1011)",
				tofuWorkflow, jobName, step.name, step.line, step.ifValue, guard)
		}
	}

	return problems
}

// infraToolsPinTriggerProblems returns one line per fact the "Infra tools"
// workflow's triggers break about the pin-path decision: pull_request has no
// paths or paths-ignore filter, push names main and lists every pin path plus
// the decision script, and the weekly schedule keeps its Monday cron.
func infraToolsPinTriggerProblems(workflow string) []string {
	lines := strings.Split(workflow, "\n")

	onIdx := -1

	for i, line := range lines {
		if strings.TrimSpace(line) == "on:" && workflowIndentation(line) == 0 {
			onIdx = i

			break
		}
	}

	if onIdx < 0 {
		return []string{fmt.Sprintf("%s has no on: trigger block", tofuWorkflow)}
	}

	onEnd := len(lines)

	for i := onIdx + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if workflowIndentation(lines[i]) == 0 {
			onEnd = i

			break
		}
	}

	onLines := lines[onIdx+1 : onEnd]

	type trigger struct {
		key   string
		block []string
	}

	var triggers []trigger

	for i := 0; i < len(onLines); i++ {
		trimmed := strings.TrimSpace(onLines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || workflowIndentation(onLines[i]) != 2 {
			continue
		}

		key := strings.TrimSuffix(trimmed, ":")
		end := len(onLines)

		for j := i + 1; j < len(onLines); j++ {
			t := strings.TrimSpace(onLines[j])
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}

			if workflowIndentation(onLines[j]) <= 2 {
				end = j

				break
			}
		}

		triggers = append(triggers, trigger{key: key, block: onLines[i+1 : end]})
		i = end - 1
	}

	var problems []string

	fail := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	var hasPullRequest, hasPush, hasSchedule bool

	for _, trig := range triggers {
		switch trig.key {
		case "pull_request":
			hasPullRequest = true

			for _, line := range trig.block {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "paths:") || strings.HasPrefix(trimmed, "paths-ignore:") {
					fail("%s's on.pull_request carries %q: a paths filter reports nothing on the pull requests outside its paths, so the job could not be required (issue #1011)",
						tofuWorkflow, trimmed)
				}
			}
		case "push":
			hasPush = true

			var paths, branches []string

			inPaths, inBranches := false, false

			for _, line := range trig.block {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "#") {
					continue
				}

				indent := workflowIndentation(line)
				if indent == workflowJobKeyIndent {
					inPaths = strings.HasPrefix(trimmed, "paths:")
					inBranches = strings.HasPrefix(trimmed, "branches:")

					if inBranches {
						branches = append(branches, workflowPinFlowList(strings.TrimSpace(strings.TrimPrefix(trimmed, "branches:")))...)
					}

					if inPaths {
						paths = append(paths, workflowPinFlowList(strings.TrimSpace(strings.TrimPrefix(trimmed, "paths:")))...)
					}

					continue
				}

				if indent == workflowStepIndent && strings.HasPrefix(trimmed, "- ") {
					item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))

					switch {
					case inPaths:
						paths = append(paths, item)
					case inBranches:
						branches = append(branches, item)
					}
				}
			}

			if !slices.Contains(branches, "main") {
				fail("%s's on.push.branches %v does not name main: a push to main re-checks what was merged (issue #1011)", tofuWorkflow, branches)
			}

			for _, want := range infraToolsPushPaths {
				if !slices.Contains(paths, want) {
					fail("%s's on.push.paths %v misses %q: the push paths must list every path the checks watch, including the decision script (issue #1011)",
						tofuWorkflow, paths, want)
				}
			}
		case "schedule":
			hasSchedule = true

			var crons []string

			for _, line := range trig.block {
				trimmed := strings.TrimSpace(line)

				for _, prefix := range []string{"- cron:", "cron:"} {
					if !strings.HasPrefix(trimmed, prefix) {
						continue
					}

					value := strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
					if scalar, err := yamlread.Scalar(value); err == nil {
						crons = append(crons, scalar)
					} else {
						crons = append(crons, value)
					}

					break
				}
			}

			if !slices.Contains(crons, "0 6 * * 1") {
				fail("%s's on.schedule cron %v, want \"0 6 * * 1\": the weekly run catches an asset replaced under a tag already pinned (issue #1011)", tofuWorkflow, crons)
			}
		}
	}

	if !hasPullRequest {
		fail("%s does not run on pull_request (issue #1011)", tofuWorkflow)
	}

	if !hasPush {
		fail("%s has no push: trigger: a push to main re-checks what was merged (issue #1011)", tofuWorkflow)
	}

	if !hasSchedule {
		fail("%s has no schedule: trigger: the weekly run catches an asset replaced under a tag already pinned (issue #1011)", tofuWorkflow)
	}

	return problems
}

// workflowPinSteps parses a job's steps from its lines, the indentation the
// workflow shape gives them: a step item at six spaces, its keys at eight, and
// deeper lines as the block a run: or with: key opened.
func workflowPinSteps(job []string) []workflowPinStep {
	var steps []workflowPinStep

	for i := 0; i < len(job); i++ {
		trimmed := strings.TrimSpace(job[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if workflowIndentation(job[i]) != workflowStepIndent || !strings.HasPrefix(trimmed, "- ") {
			continue
		}

		end := len(job)

		for j := i + 1; j < len(job); j++ {
			t := strings.TrimSpace(job[j])
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}

			if workflowIndentation(job[j]) <= workflowStepIndent {
				end = j

				break
			}
		}

		steps = append(steps, workflowPinStepFromLines(job[i:end], i+1))
		i = end - 1
	}

	return steps
}

// workflowPinStepFromLines reads one step's lines, with its item line's dash
// normalised to a key's indentation so the mapping reads as the step's keys.
func workflowPinStepFromLines(lines []string, line int) workflowPinStep {
	step := workflowPinStep{line: line, with: map[string]string{}}

	block := ""
	blockIndent := 0

	var runBody []string

	finishBlock := func() {
		if block == "run" {
			step.run = strings.Join(dedentLines(runBody), "\n")
		}

		block = ""
		runBody = nil
	}

	for i, raw := range lines {
		normalized := raw
		if i == 0 {
			if at := strings.Index(normalized, "- "); at >= 0 {
				normalized = normalized[:at] + "  " + normalized[at+2:]
			}
		}

		trimmed := strings.TrimSpace(normalized)
		indent := workflowIndentation(normalized)

		if trimmed == "" {
			if block == "run" {
				runBody = append(runBody, normalized)
			}

			continue
		}

		if strings.HasPrefix(trimmed, "#") && block != "run" {
			continue
		}

		if block != "" {
			if indent > blockIndent {
				switch block {
				case "run":
					runBody = append(runBody, normalized)
				case "with":
					if key, value, ok := strings.Cut(trimmed, ":"); ok {
						key, value = strings.TrimSpace(key), strings.TrimSpace(value)
						if scalar, err := yamlread.Scalar(value); err == nil {
							step.with[key] = scalar
						} else {
							step.with[key] = value
						}
					}
				}

				continue
			}

			finishBlock()
		}

		if indent != workflowStepKeyIndent {
			continue
		}

		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}

		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)

		switch key {
		case "name":
			step.name = value
		case "id":
			step.id = value
		case "uses":
			step.uses = value
		case "if":
			step.hasIf = true
			step.ifValue = value
		case "shell":
			step.hasShell = true
			step.shell = value
		case "run":
			if value == "|" {
				block = "run"
				blockIndent = indent
				runBody = nil
			} else {
				step.run = value
			}
		case "with":
			if value == "" {
				block = "with"
				blockIndent = indent
			}
		}
	}

	if block == "run" {
		step.run = strings.Join(dedentLines(runBody), "\n")
	}

	return step
}

// workflowPinFlowList reads the entries of an inline YAML flow list or a
// single plain value: "[main]" gives main, and an empty value gives none.
func workflowPinFlowList(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}

	value = strings.TrimPrefix(value, "[")
	value = strings.TrimSuffix(value, "]")

	var items []string

	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		if scalar, err := yamlread.Scalar(part); err == nil {
			items = append(items, scalar)
		} else {
			items = append(items, part)
		}
	}

	return items
}

// workflowPinShellWord is one shell word of a changes step command line: its
// text with one level of single quotes stripped, and whether that pair covered
// the whole word.
type workflowPinShellWord struct {
	text         string
	singleQuoted bool
}

// workflowPinShellWordList splits one command line into shell words, stripping
// one level of single quotes from a word written in them, and returns the
// reason when a quote does not close or stands inside a word. Whitespace
// separates words; the decision step writes its pattern arguments in single
// quotes alone.
func workflowPinShellWordList(line string) ([]workflowPinShellWord, string) {
	var words []workflowPinShellWord

	for i := 0; i < len(line); {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}

		if i >= len(line) {
			break
		}

		if line[i] == '\'' {
			end := strings.IndexByte(line[i+1:], '\'')
			if end < 0 {
				return nil, fmt.Sprintf("a single quote never closes in %q", line)
			}

			closeAt := i + 1 + end
			if closeAt+1 < len(line) && line[closeAt+1] != ' ' && line[closeAt+1] != '\t' {
				return nil, fmt.Sprintf("a single-quoted word has text after its closing quote in %q", line)
			}

			words = append(words, workflowPinShellWord{text: line[i+1 : closeAt], singleQuoted: true})
			i = closeAt + 1

			continue
		}

		start := i
		for i < len(line) && line[i] != ' ' && line[i] != '\t' {
			if line[i] == '\'' {
				return nil, fmt.Sprintf("a single quote stands inside a word in %q; write each pattern argument as one single-quoted word", line)
			}

			i++
		}

		words = append(words, workflowPinShellWord{text: line[start:i]})
	}

	return words, ""
}

// workflowPinDecisionWords returns the shell words of the changes step's run:
// script and the reason when it is not one command line with every pattern
// argument single-quoted. The one-line form is the pinned contract: a second
// command line, a set line or a backslash continuation is refused, as is any
// word holding a glob character (*, ? or [) without single quotes, so bash
// expands no pattern into the checkout's files.
func workflowPinDecisionWords(run string) ([]string, string) {
	var line string

	for _, raw := range strings.Split(run, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if line != "" {
			return nil, fmt.Sprintf("runs more than one command line (%q and %q), want exactly one: a second command line, a set line or a continuation is no part of the decision step (issue #1011)", line, trimmed)
		}

		if strings.HasSuffix(trimmed, `\`) {
			return nil, fmt.Sprintf("continues its command onto another line with a backslash (%q), want exactly one command line: the one-line form is the pinned contract (issue #1011)", trimmed)
		}

		line = trimmed
	}

	if line == "" {
		return nil, "runs no command line, want exactly one (issue #1011)"
	}

	tokens, reason := workflowPinShellWordList(line)
	if reason != "" {
		return nil, fmt.Sprintf("cannot read its command line: %s (issue #1011)", reason)
	}

	words := make([]string, len(tokens))

	for i, token := range tokens {
		if strings.ContainsAny(token.text, "*?[") && !token.singleQuoted {
			return nil, fmt.Sprintf("passes %q without single quotes, want '%s': bash would expand a glob character (*, ? or [) into the checkout's files before the script sees it (issue #1011)", token.text, token.text)
		}

		if i > 0 && !token.singleQuoted {
			return nil, fmt.Sprintf("passes %q without single quotes, want '%s': single-quote every pattern argument so bash hands the pattern itself to the script (issue #1011)", token.text, token.text)
		}

		words[i] = token.text
	}

	return words, ""
}

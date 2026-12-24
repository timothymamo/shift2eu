package architecture_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// This file holds the two checks issue #658 adds to the audit workflow's pins:
// that the checks job builds govulncheck with go.mod's Go and holds the built
// tool to it, and that every trivy subcommand receives only flags the pinned
// release accepts for it (ADR 0040). Issue #687 reads the Go of the first one
// from go.mod at run time: the install derives it, so the workflow names no
// version of its own anywhere. Issue #710 reads it once, into a variable, with
// GOWORK=off, and fails the run with a clear ::error when the read gives nothing
// or more than one line, so a failed read cannot end the step with a bare
// non-zero exit and a two-line read cannot build the tool with a value that is
// no Go version. The value those two checks let through is held to the shapes
// go.mod's go line takes by issue #713's third check, the shape pin of
// auditworkflowgomodread_test.go: here, the empty-value and the one-line check
// are read out of the step, and there the whole fragment runs.

// auditGoDirective matches go.mod's go line: the Go version every build of the
// module uses, and the one the checks job must build govulncheck with (issue
// #658).
var auditGoDirective = regexp.MustCompile(`(?m)^go[ \t]+([0-9][0-9A-Za-z.-]*)[ \t]*$`)

// auditGoModGo returns go.mod's go version, read from go.mod itself: the test
// pins no version of its own, so a bump of the module's Go needs no change here
// (issue #658).
func auditGoModGo(t *testing.T) string {
	t.Helper()

	mod := strings.ReplaceAll(string(readRepositoryFile(t, "go.mod")), "\r\n", "\n")

	m := auditGoDirective.FindStringSubmatch(mod)
	if m == nil {
		t.Fatalf("go.mod holds no go line: the checks job builds govulncheck with go.mod's Go (issue #658)")
	}

	return m[1]
}

// auditJobStep is one step of a job: its position among the job's steps, the
// name its line gives it when it has one, and its own lines.
type auditJobStep struct {
	index int
	name  string
	lines []string
}

// auditJobSteps splits a job's lines into the steps it runs: each starts at a
// "      - " line and runs to the line before the next one, so a step's run
// block, its arrays and its flags are read on their own (issue #658).
func auditJobSteps(lines []string) []auditJobStep {
	const head = "      - "

	var steps []auditJobStep

	for i, line := range lines {
		if !strings.HasPrefix(line, head) {
			continue
		}

		end := len(lines)

		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(lines[j], head) {
				end = j

				break
			}
		}

		step := auditJobStep{index: len(steps), lines: lines[i:end]}

		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "- name: "); ok {
			step.name = name
		}

		steps = append(steps, step)
	}

	return steps
}

// auditCommand returns the words after the first word of line that runs tool: a
// word that names the tool alone, or a path or variable that ends in it, then
// the command's own arguments as the shell splits them. A comment line runs
// nothing.
func auditCommand(line, tool string) ([]string, bool) {
	if strings.HasPrefix(strings.TrimSpace(line), "#") {
		return nil, false
	}

	words := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(auditToolSeparators, r) })

	for i, word := range words {
		if word == tool || strings.HasSuffix(word, "/"+tool) {
			return words[i+1:], true
		}
	}

	return nil, false
}

// auditGovulncheckModule is the module the checks job installs govulncheck
// from. It is a Go program, so the go command that builds it decides which
// standard library its findings are about (issue #658).
const auditGovulncheckModule = "golang.org/x/vuln/cmd/govulncheck"

// auditGovulncheckInstall returns the step that installs govulncheck in a job,
// the index of the line that installs it among that step's lines, the line
// itself trimmed, and whether the job installs it at all.
func auditGovulncheckInstall(steps []auditJobStep) (auditJobStep, int, string, bool) {
	for _, step := range steps {
		for i, line := range step.lines {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}

			if strings.Contains(line, "go install") && strings.Contains(line, auditGovulncheckModule+"@") {
				return step, i, strings.TrimSpace(line), true
			}
		}
	}

	return auditJobStep{}, 0, "", false
}

// auditGovulncheckScanStepName is the name of the checks job's step that scans
// with govulncheck and writes the run's verdict (issue #658).
const auditGovulncheckScanStepName = "govulncheck"

// auditGovulncheckScanLine returns the step of a job that holds the first line
// running govulncheck with -format, that line's index among the step's lines, and
// whether the job runs one at all: a line that runs govulncheck with -format is a
// scan, and no version check prints one. Since issue #944 the module-download
// step's self-test runs the source scan's exact command too, so the scan the
// version check must guard is the first such line of the job, in whichever step
// it sits (issues #658 and #944).
func auditGovulncheckScanLine(steps []auditJobStep) (auditJobStep, int, bool) {
	for _, step := range steps {
		for i, line := range step.lines {
			if args, ok := auditCommand(line, "govulncheck"); ok && slices.Contains(args, "-format") {
				return step, i, true
			}
		}
	}

	return auditJobStep{}, 0, false
}

// auditGovulncheckVersionLine returns the step that holds the last line before
// the scan at (scan, at) running govulncheck -version, that line's index among
// the step's lines, and whether the job runs one before the scan at all: an
// earlier step, or an earlier line of the scan's own step. A govulncheck -version
// after the first -format line guards nothing, so it is no version check for that
// scan (issues #658 and #944).
func auditGovulncheckVersionLine(steps []auditJobStep, scan auditJobStep, at int) (auditJobStep, int, bool) {
	var (
		found   auditJobStep
		foundAt int
		ok      bool
	)

	for _, step := range steps {
		if step.index > scan.index {
			break
		}

		for i, line := range step.lines {
			if step.index == scan.index && i >= at {
				break
			}

			if args, isGovulncheck := auditCommand(line, "govulncheck"); isGovulncheck && slices.Contains(args, "-version") {
				found, foundAt, ok = step, i, true
			}
		}
	}

	return found, foundAt, ok
}

// auditGoModGoAssignment matches a shell assignment's name: the variable a
// step's line gives the value it reads.
var auditGoModGoAssignment = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=`)

// auditGoModGoVariable returns the name of the shell variable a step holds
// go.mod's Go in, and whether it holds one: the name an assignment that reads
// go.mod's go line - naming go.mod, GoVersion or go mod edit - gives its value,
// or the name an assignment that takes the value the install step read and
// checked gives it, through gomod_go and $GITHUB_ENV (issue #713). The version
// guard compares the built tool's Go with that variable, never with a version
// written into the workflow (issue #658).
func auditGoModGoVariable(lines []string) (string, bool) {
	for _, line := range auditCodeLines(lines) {
		trimmed := strings.TrimSpace(line)

		if m := auditGoModulesValueAssignment.FindStringSubmatch(trimmed); m != nil {
			return m[1], true
		}

		if !strings.Contains(line, "go.mod") && !strings.Contains(line, "GoVersion") && !strings.Contains(line, "go mod edit") {
			continue
		}

		if m := auditGoModGoAssignment.FindStringSubmatch(trimmed); m != nil {
			return m[1], true
		}
	}

	return "", false
}

// auditVariableOperators are the shell's operators a braced expansion applies
// to the variable's value, and the brace that ends one without an operator:
// ${name}, ${name##pattern}, ${name%pattern}, ${name:-word}. A read of the
// variable is a read whatever follows its name, and the workflow's own guard
// compares ${built##* }, the binary's build word alone (issue #658).
const auditVariableOperators = "}:#%/^,@-=+?*"

// auditNamesVariable reports whether line reads the shell variable name, in
// either the unbraced form, $name, or a braced expansion of it, ${name} and the
// forms that apply an operator to its value.
func auditNamesVariable(line, name string) bool {
	if strings.Contains(line, "$"+name+" ") || strings.Contains(line, "$"+name+"\"") ||
		strings.Contains(line, "$"+name+"\t") || strings.HasSuffix(strings.TrimSpace(line), "$"+name) {
		return true
	}

	for _, op := range auditVariableOperators {
		if strings.Contains(line, "${"+name+string(op)) {
			return true
		}
	}

	return false
}

// auditComparisons are the shell's ways of comparing two words: the [ ] and
// [[ ]] operators of strings and of numbers. A line that only prints the built
// Go, or that assigns it, holds none of them.
var auditComparisons = []string{"!=", "-ne", "==", "-eq"}

// auditComparesVariables reports whether line compares the shell variables names
// with one another: a comparison operator, and a read of every one of the names.
// A comparison that reads only go.mod's Go holds the built tool to nothing (issue
// #658).
func auditComparesVariables(line string, names ...string) bool {
	for _, name := range names {
		if !auditNamesVariable(line, name) {
			return false
		}
	}

	for _, op := range auditComparisons {
		if strings.Contains(line, op) {
			return true
		}
	}

	return false
}

// auditGovulncheckVersionGuard returns what a step that runs govulncheck
// -version lacks to hold the tool to go.mod's Go: the step reads the wanted
// version from go.mod, runs go version on the govulncheck binary itself, holds
// what that prints in a variable of its own, compares that variable with
// go.mod's in the if that is the first code line after the assignment, and
// fails the run inside that block - exit 1, after an ::error naming govulncheck
// that the run's log names the cause with - on a mismatch, so a govulncheck
// built with another Go than go.mod's stops the run instead of scanning with it
// (issue #658). A comparison that reads go.mod's Go alone holds the built tool
// to nothing, so the comparison must name both variables. The block's own
// bounds decide what the ::error and the exit 1 are: an ::error or an exit 1
// after the block's fi is another check's line, and a guard that lost its own
// would then only warn (issue #658).
//
// go version on the binary is what catches a tool built with another Go:
// govulncheck -version's "Go:" line is the go command's own go env GOVERSION,
// which says which Go the tool would scan for, never which Go the go command
// that built it used, and only the binary's build information tells the two
// apart.
func auditGovulncheckVersionGuard(step auditJobStep, want string) []string {
	var (
		problems []string
		where    = fmt.Sprintf("%s's checks job, step %q", auditWorkflow, step.name)
	)

	lines := auditCodeLines(step.lines)

	modVar, namesGoMod := auditGoModGoVariable(step.lines)
	if !namesGoMod {
		problems = append(problems, fmt.Sprintf("%s runs govulncheck -version but holds no line that reads go.mod's go line into a variable (one naming go.mod, GoVersion or go mod edit): the wanted Go is go.mod's own, never a version written into the workflow (issue #658)", where))
	}

	// go version on the govulncheck binary: a path that ends in /govulncheck.
	goVersion, builtBy := -1, ""

	for i, line := range lines {
		args, ok := auditCommand(line, "go")
		if !ok || len(args) == 0 || args[0] != "version" {
			continue
		}

		for _, arg := range args[1:] {
			if strings.HasSuffix(strings.TrimRight(arg, `"')`), "/govulncheck") {
				goVersion, builtBy = i, arg

				break
			}
		}

		if goVersion >= 0 {
			break
		}
	}

	if goVersion < 0 {
		problems = append(problems, fmt.Sprintf("%s runs govulncheck -version but holds no line that runs go version on the govulncheck binary itself (a path ending in /govulncheck): govulncheck -version names the Go the go command reports for it, not the Go that built it, so only go version on the binary shows a tool built with another Go than go.mod's %q, and a govulncheck built with an older Go cannot load the module at all (issue #658)", where, want))
	} else {
		// go version's output goes into a variable the comparison names: the
		// comparison is what holds the built tool to go.mod's Go, and a
		// comparison that reads go.mod's Go alone passes for it whatever the
		// binary was built with (issue #658).
		builtVar := ""

		if m := auditGoModGoAssignment.FindStringSubmatch(strings.TrimSpace(lines[goVersion])); m != nil {
			builtVar = m[1]
		}

		// The comparison is the first code line after the assignment, blank and
		// comment lines aside: that if block, and no line further down the step,
		// is the guard (issue #658).
		first := -1

		for i := goVersion + 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) != "" {
				first = i

				break
			}
		}

		compared, guard := false, -1

		if first >= 0 && strings.HasPrefix(strings.TrimSpace(lines[first]), "if ") {
			guard = first
			compared = auditComparesVariables(lines[first], modVar, builtVar)
		}

		switch {
		case builtVar == "":
			problems = append(problems, fmt.Sprintf("%s runs go version on the govulncheck binary (%q) without holding what it prints in a variable of its own (an assignment such as built=\"$(go version %s)\"): no comparison then reads the built tool's Go, so any line that reads go.mod's %q passes for holding it there (issue #658)", where, strings.TrimSpace(lines[goVersion]), builtBy, want))
		case first < 0:
			problems = append(problems, fmt.Sprintf("%s runs go version on the govulncheck binary into %q but holds no line after it at all, so no comparison names both it and go.mod's Go (%q, the variable %q the step reads go.mod into): the step must compare what the binary prints with go.mod's Go, right after it (issue #658)", where, builtVar, "go"+want, modVar))
		case guard < 0:
			problems = append(problems, fmt.Sprintf("%s runs go version on the govulncheck binary into %q and then runs %q before any if that compares the two: the comparison must be the first code line after the go version line, blank and comment lines aside, or the ::error and exit 1 this guard needs are lines of another check further down the step and a mismatch only warns (issue #658)", where, builtVar, strings.TrimSpace(lines[first])))
		case !compared:
			problems = append(problems, fmt.Sprintf("%s runs go version on the govulncheck binary into %q but holds no comparison that names both it and go.mod's Go (%q, the variable %q the step reads go.mod into): the comparison must read both, or a line such as [ \"${%s}\" != \"\" ] reads go.mod's Go alone and holds the built tool to nothing, so a govulncheck built with another Go than go.mod's %q scans anyway (issue #658)", where, builtVar, "go"+want, modVar, modVar, want))
		}

		// The failure the block holds: an ::error naming govulncheck, then exit
		// 1, both inside the block that if opens and before its fi. One after
		// the fi is whatever the step runs next, so the guard's own lines must
		// be the ones inside the block (issue #658).
		if guard >= 0 {
			// The block runs to its fi: the first line after the if that is a
			// lone fi, which is the end of a block that opens no if of its own.
			end := len(lines)

			for i := guard + 1; i < len(lines); i++ {
				if strings.TrimSpace(lines[i]) == "fi" {
					end = i

					break
				}
			}

			cause := -1

			for i := guard + 1; i < end; i++ {
				if strings.Contains(lines[i], "::error") && strings.Contains(lines[i], "govulncheck") {
					cause = i

					break
				}
			}

			fails := false

			if cause >= 0 {
				for i := cause + 1; i < end; i++ {
					if strings.Contains(lines[i], "exit 1") {
						fails = true

						break
					}
				}
			}

			switch {
			case cause < 0:
				problems = append(problems, fmt.Sprintf("%s runs go version on the govulncheck binary but holds no ::error naming govulncheck inside the if block that compares the two (between that if and its fi): the run's log names the cause, and an ::error after the block's fi is another check's, so a mismatch would only warn instead of failing the run (issue #658)", where))
			case !fails:
				problems = append(problems, fmt.Sprintf("%s names the govulncheck cause in an ::error inside the if block but no exit 1 follows it before the block's fi: an exit 1 after the fi is another check's, so the run would not fail on a mismatch and would scan with a govulncheck built with another Go than go.mod's %q (issue #658)", where, want))
			}
		}
	}

	return problems
}

// auditGovulncheckGuardCase is one case of
// TestAuditGovulncheckVersionGuardHoldsTheBuiltGoItself: the go version line a
// step holds, the comparison the case puts after it, an unrelated code line a
// case slips between the two when it has one, whether the case leaves the
// guard's ::error or its exit 1 to after the block's fi, and the count of
// problems the guard must then report (issue #658).
type auditGovulncheckGuardCase struct {
	name         string
	goVersion    string
	comparison   string
	between      string
	errorAfterFi bool
	exitAfterFi  bool
	want         int
}

// auditGovulncheckGuardStep returns a checks job step shaped like the workflow's
// own "Download the Go modules" step, with its go version line, the comparison
// after it and the guard's block written as a case asks: every other line is
// what the guard needs to find inside that block, so a problem it reports is
// about the lines the case moved (issue #658).
func auditGovulncheckGuardStep(c auditGovulncheckGuardCase) auditJobStep {
	lines := []string{
		"      - name: Download the Go modules",
		"        run: |",
		"          set -euo pipefail",
		`          want="go$(go list -m -f '{{.GoVersion}}')"`,
		"          " + c.goVersion,
	}

	if c.between != "" {
		lines = append(lines, "          "+c.between)
	}

	lines = append(lines, "          "+c.comparison)

	// The block's failure, each line where the case puts it: inside the if
	// block that compares the two, or after its fi, where it belongs to
	// whatever comes next in the step instead (issue #658).
	if !c.errorAfterFi {
		lines = append(lines, `            echo "::error title=Audit checks::govulncheck was not built with go.mod's ${want}: see runbook step 11"`)
	}

	if !c.exitAfterFi {
		lines = append(lines, "            exit 1")
	}

	lines = append(lines, "          fi")

	if c.errorAfterFi {
		lines = append(lines, `          echo "::error title=Audit checks::govulncheck was not built with go.mod's ${want}: see runbook step 11"`)
	}

	if c.exitAfterFi {
		lines = append(lines, "          exit 1")
	}

	return auditJobStep{index: 1, name: "Download the Go modules", lines: lines}
}

// TestAuditGovulncheckVersionGuardHoldsTheBuiltGoItself pins the guard's
// comparison to go version's own output (round 2 of issue #658's review): a line
// that compared go.mod's Go with anything at all - the empty string above all -
// passed for holding the built tool to it, so the version check's three lines
// could be weakened to nothing and the test stay green. The go version line must
// assign what it prints to a variable of its own, and the comparison must name
// both that variable and go.mod's.
//
// It also pins the guard's block itself (round 3 of issue #658's review): the
// comparison must be the first code line after the go version line, and the
// ::error naming govulncheck and the exit 1 after it must be inside the block
// that if opens, before its fi. A guard checked against any later line of the
// step passed with its own exit 1 dropped: an unrelated exit 1 further down the
// same step stood in for it, and a mismatch only warned.
func TestAuditGovulncheckVersionGuardHoldsTheBuiltGoItself(t *testing.T) {
	t.Parallel()

	const (
		builtLine = `built="$(go version "${RUNNER_TEMP}/bin/govulncheck")"`
		bothLine  = `if [ "${built##* }" != "${want}" ]; then`
	)

	for _, tc := range []auditGovulncheckGuardCase{
		{
			name:       "the comparison names the built tool's Go and go.mod's",
			goVersion:  builtLine,
			comparison: bothLine,
		},
		{
			name:       "the comparison names go.mod's Go alone",
			goVersion:  builtLine,
			comparison: `if [ "${want}" != "" ]; then`,
			want:       1,
		},
		{
			name:       "the comparison names the built tool's Go alone",
			goVersion:  builtLine,
			comparison: `if [ "${built##* }" != "" ]; then`,
			want:       1,
		},
		{
			name:       "go version's output is held in no variable",
			goVersion:  `go version "${RUNNER_TEMP}/bin/govulncheck"`,
			comparison: bothLine,
			want:       1,
		},
		{
			name:       "an unrelated code line sits between the go version line and the comparison",
			goVersion:  builtLine,
			comparison: bothLine,
			between:    `echo "checking the built govulncheck"`,
			want:       1,
		},
		{
			name:         "the ::error sits after the block's fi, with an exit 1 after it",
			goVersion:    builtLine,
			comparison:   bothLine,
			errorAfterFi: true,
			exitAfterFi:  true,
			want:         1,
		},
		{
			name:        "the exit 1 sits after the block's fi",
			goVersion:   builtLine,
			comparison:  bothLine,
			exitAfterFi: true,
			want:        1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := auditGovulncheckVersionGuard(auditGovulncheckGuardStep(tc), "1.25.0")
			if len(problems) != tc.want {
				t.Errorf("auditGovulncheckVersionGuard(%q, %q, between %q, ::error after fi %t, exit 1 after fi %t) reported %d problem(s), want %d:\n%s",
					tc.goVersion, tc.comparison, tc.between, tc.errorAfterFi, tc.exitAfterFi, len(problems), tc.want, strings.Join(problems, "\n"))
			}
		})
	}
}

// auditGoModReadMarkers are the words a command that reads go.mod's go line
// names: the go commands that print it, and the file itself (issue #687).
var auditGoModReadMarkers = []string{"go mod edit", "go list -m", "go.mod", "GoVersion"}

// auditOtherGoMod matches a command that reads another module's go.mod than the
// root one: go's own -C flag and the shell's cd run the command in another
// directory, and a path before go.mod names another file, tools/go.mod above all
// (issue #687).
var auditOtherGoMod = regexp.MustCompile(`(?:^|[\s;&|(])(?:-C|cd)[ \t]|[^\s"']*/go\.mod`)

// auditCommandSubstitution returns the text inside a line's first command
// substitution, $(...), up to its matching ), and whether the line holds one: the
// command the shell runs, and nothing the line says after the closing ) - a
// comment such as " # go.mod" above all (issue #687).
func auditCommandSubstitution(line string) (string, bool) {
	open := strings.Index(line, "$(")
	if open < 0 {
		return "", false
	}

	depth := 0

	for i := open + 2; i < len(line); i++ {
		switch line[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return line[open+2 : i], true
			}

			depth--
		}
	}

	return "", false
}

// auditReadsGoModsGo reports whether line runs a command that reads the root
// go.mod's go line: a command substitution, $(...), whose own command names one
// of the markers above, and no command that reads another module's go.mod - -C,
// cd or a path before go.mod (issue #687). A line that only prints the word
// go.mod, that mentions it after the substitution's closing ), or that reads a
// variable such as GOMOD, runs no such command and reads nothing.
func auditReadsGoModsGo(line string) bool {
	sub, ok := auditCommandSubstitution(line)
	if !ok {
		return false
	}

	if auditOtherGoMod.MatchString(sub) {
		return false
	}

	for _, marker := range auditGoModReadMarkers {
		if strings.Contains(sub, marker) {
			return true
		}
	}

	return false
}

// auditShellExpansion matches the first shell expansion of a value: the $( that
// opens a command substitution, whose command the rest of the line then holds,
// or a read of a variable, $name or ${name} (issue #687).
var auditShellExpansion = regexp.MustCompile(`\$\(|\$\{?[A-Za-z_][A-Za-z0-9_]*\}?`)

// auditSoleVariableRead matches an expansion that is one variable's value alone:
// $name or ${name}, with nothing before it and nothing after it (issue #687).
var auditSoleVariableRead = regexp.MustCompile(`^\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?$`)

// auditGoToolchainLiteral matches a Go toolchain version written out, go1.<n> or
// go1.<n>.<n>: the GOTOOLCHAIN=go<version> the checks job carried before issue
// #687, and any other copy of go.mod's go line in the workflow.
var auditGoToolchainLiteral = regexp.MustCompile(`go1\.[0-9]+(?:\.[0-9]+)?`)

// auditToolchainAssignment returns the value a line gives GOTOOLCHAIN, from an
// assignment at a word start to the end of the line, and whether it assigns it
// at all: the checks job's install line, the one line that carries the value
// (issue #687).
func auditToolchainAssignment(line string) (string, bool) {
	const name = "GOTOOLCHAIN="

	for i := 0; i < len(line); i++ {
		if i > 0 && !strings.ContainsRune(" \t\"'", rune(line[i-1])) {
			continue
		}

		if rest, ok := strings.CutPrefix(line[i:], name); ok {
			return rest, true
		}
	}

	return "", false
}

// auditAssignmentValue returns the value a shell assignment gives, with the
// quotes around it trimmed.
func auditAssignmentValue(line string) string {
	_, rest, _ := strings.Cut(strings.TrimSpace(line), "=")

	return strings.Trim(strings.TrimSpace(rest), `"'`)
}

// auditToolchainDerivation returns what a GOTOOLCHAIN value lacks to name the Go
// go.mod's go line names, read at run time rather than written into the workflow
// (issue #687). The value is read as go<version>, the form go takes: the go
// prefix stands in the value itself, go$(...) and go${name}, or in the variable
// it reads, ${name} whose assignment starts with go. A literal version is no
// derivation, a command that reads another version than go.mod's is none either,
// and a variable no earlier line of the step sets from go.mod is a value that
// comes from nowhere. lines are the step's own lines and at is the index of the
// line that carries the value in them, so the assignment the value reads must be
// one of the lines above it. where names the step in every message.
func auditToolchainDerivation(value string, lines []string, at int, where, want string) []string {
	if literal := auditGoToolchainLiteral.FindString(value); literal != "" {
		return []string{fmt.Sprintf("%s gives GOTOOLCHAIN the literal %q: govulncheck is a Go program, so the go command that builds it decides which standard library its findings are about, and go.mod's go line is the one Go the module uses (%q). Derive it at run time instead, as GOTOOLCHAIN=\"go$(go list -m -f '{{.GoVersion}}')\", so go.mod holds the one version and no copy of it drifts (issue #687)", where, literal, want)}
	}

	loc := auditShellExpansion.FindStringIndex(value)
	if loc == nil {
		return []string{fmt.Sprintf("%s gives GOTOOLCHAIN the value %q, which runs no command and reads no variable: want go<version> derived from go.mod's go line, such as GOTOOLCHAIN=\"go$(go list -m -f '{{.GoVersion}}')\", never local or auto, which build the tool with whatever Go the runner has (issue #687)", where, strings.TrimSpace(value))}
	}

	var (
		problems []string
		prefix   = strings.Trim(strings.TrimSpace(value[:loc[0]]), `"'`)
		token    = auditShellExpansion.FindString(value)
	)

	if strings.HasPrefix(token, "$(") {
		if !auditReadsGoModsGo(value[loc[0]:]) {
			problems = append(problems, fmt.Sprintf("%s derives GOTOOLCHAIN's value with %q, which runs no command that reads the root go.mod's go line (go mod edit, go list -m, the root go.mod or the module's GoVersion, with no -C, cd or path before go.mod): a toolchain read from anywhere else is a Go the module may not use, and go.mod's go line is where the one version lives (issue #687)", where, strings.TrimSpace(value[loc[0]:])))
		}

		if prefix != "go" {
			problems = append(problems, fmt.Sprintf("%s gives GOTOOLCHAIN %q, which does not read as the go<version> form go takes: write the derivation as go$(...), since a bare version such as 1.27.4 is no toolchain name go.mod's go line could be (issue #687)", where, strings.TrimSpace(value)))
		}

		return problems
	}

	name := ""
	if m := auditSoleVariableRead.FindStringSubmatch(token); m != nil {
		name = m[1]
	}

	if name == "" {
		return append(problems, fmt.Sprintf("%s gives GOTOOLCHAIN %q, whose expansion this check cannot read: want a command substitution that reads go.mod's go line, or a variable the step sets from it (issue #687)", where, strings.TrimSpace(value)))
	}

	assigned := -1

	for i := at - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if m := auditGoModGoAssignment.FindStringSubmatch(trimmed); m != nil && m[1] == name {
			assigned = i

			break
		}
	}

	switch {
	case assigned < 0:
		problems = append(problems, fmt.Sprintf("%s reads GOTOOLCHAIN's value from %s, a variable no earlier line of the step sets: the Go govulncheck is built with must be read from go.mod's go line in this step, as GOTOOLCHAIN=\"go$(go list -m -f '{{.GoVersion}}')\", and not come from nowhere (issue #687)", where, token))
	case !auditReadsGoModsGo(lines[assigned]):
		problems = append(problems, fmt.Sprintf("%s sets %s on %q, which runs no command that reads the root go.mod's go line (go mod edit, go list -m, the root go.mod or the module's GoVersion, with no -C, cd or path before go.mod): the toolchain must be go.mod's own, read at run time (issue #687)", where, name, strings.TrimSpace(lines[assigned])))
	case prefix != "go" && !strings.HasPrefix(auditAssignmentValue(lines[assigned]), "go"):
		problems = append(problems, fmt.Sprintf("%s gives GOTOOLCHAIN %q from %q with no go prefix anywhere: go takes the go<version> form, so either the value or the variable must stand as go1.<n>, and a bare version is no toolchain name (issue #687)", where, strings.TrimSpace(value), strings.TrimSpace(lines[assigned])))
	}

	return problems
}

// auditGovulncheckToolchainFromGoMod returns what the checks job's install of
// govulncheck lacks to build the tool with the Go go.mod's go line names, read at
// run time (issue #687): the install must name GOTOOLCHAIN as a derivation from
// go.mod on its own install line, in the same step. The version exists once, in
// go.mod, so no literal and no Renovate matchString keeps a copy of it in step.
func auditGovulncheckToolchainFromGoMod(steps []auditJobStep, want string) []string {
	step, at, line, ok := auditGovulncheckInstall(steps)
	if !ok {
		return []string{fmt.Sprintf("%s's checks job holds no go install of %s@: the job builds the tool its govulncheck rows run (issue #658)", auditWorkflow, auditGovulncheckModule)}
	}

	where := fmt.Sprintf("%s's checks job, step %q", auditWorkflow, step.name)

	value, assigned := auditToolchainAssignment(line)
	if assigned {
		return auditToolchainDerivation(value, step.lines, at, where, want)
	}

	return []string{fmt.Sprintf("%s installs govulncheck with no GOTOOLCHAIN of its own: go install pkg@version picks the toolchain from the module's own go line, not go.mod's, and a govulncheck built with another Go than go.mod's %q cannot load the module at all. Give the install go.mod's Go as GOTOOLCHAIN=\"go$(go list -m -f '{{.GoVersion}}')\" on the same line (issue #687)", where, want)}
}

// auditGoModReadAssignment returns the name of the shell variable a step's line
// fills with go.mod's Go, and whether the line is such an assignment: a line that
// assigns a command substitution reading the root go.mod's go line, as
// gomod_go="$(GOWORK=off go list -m -f '{{.GoVersion}}')" does (issue #710).
func auditGoModReadAssignment(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "#") || !auditReadsGoModsGo(trimmed) {
		return "", false
	}

	m := auditGoModGoAssignment.FindStringSubmatch(trimmed)
	if m == nil {
		return "", false
	}

	return m[1], true
}

// auditOpensIf reports whether a trimmed shell line opens an if block: the word
// itself, which may stand alone with its condition on the lines after it, or the
// one-line form that ends in then (issue #710).
func auditOpensIf(trimmed string) bool {
	return trimmed == "if" || strings.HasPrefix(trimmed, "if ") || strings.HasPrefix(trimmed, "if\t")
}

// auditShellIfBlock is one if block of a step's script: the index of the line
// that opens it and the block's own lines, from that if to the fi that closes it
// (issue #710).
type auditShellIfBlock struct {
	open int
	body []string
}

// auditShellIfBlocks returns the if blocks of a step's lines, each from its if to
// the fi that closes it and nesting included, in the order they open: a check
// finds the block whose condition it holds, and reads the body it must carry its
// ::error and its exit 1 in (issue #710).
func auditShellIfBlocks(lines []string) []auditShellIfBlock {
	var (
		blocks []auditShellIfBlock
		starts []int
	)

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}

		if auditOpensIf(trimmed) {
			starts = append(starts, i)
		}

		if trimmed != "fi" || len(starts) == 0 {
			continue
		}

		open := starts[len(starts)-1]
		starts = starts[:len(starts)-1]

		blocks = append(blocks, auditShellIfBlock{open: open, body: lines[open : i+1]})
	}

	slices.SortFunc(blocks, func(a, b auditShellIfBlock) int { return a.open - b.open })

	return blocks
}

// auditIfBlockCondition returns the condition of an if block: its own lines from
// the if up to and including the one that ends in then (issue #710).
func auditIfBlockCondition(body []string) string {
	var condition strings.Builder

	for _, line := range body {
		condition.WriteString(strings.TrimSpace(line))
		condition.WriteString("\n")

		if strings.HasSuffix(strings.TrimSpace(line), "then") {
			break
		}
	}

	return condition.String()
}

// auditChecksEmptyVariable reports whether an if block's condition tests whether
// name's value is empty: -z on the variable, or the ! -n spelling of the same
// test (issue #710).
func auditChecksEmptyVariable(condition, name string) bool {
	return auditNamesVariable(condition, name) && (strings.Contains(condition, "-z") || strings.Contains(condition, "! -n"))
}

// auditChecksOneLine reports whether an if block's condition tests that name's
// value is one line: a line count, as wc -l compared with 1, or the newline a
// second line puts into the value (issue #710).
func auditChecksOneLine(condition, name string) bool {
	return auditNamesVariable(condition, name) && (strings.Contains(condition, "wc -l") || strings.Contains(condition, `\n`))
}

// auditBlockExitsOne reports whether an if block's own lines hold an exit 1. The
// step's set -e ends it silently on a failed command, so the block that reports a
// failed read must carry the exit that stops the install itself (issue #710).
func auditBlockExitsOne(body []string) bool {
	for _, line := range body {
		if strings.HasPrefix(strings.TrimSpace(line), "exit 1") {
			return true
		}
	}

	return false
}

// auditAssignmentWord returns the one shell word a GOTOOLCHAIN assignment gives:
// the quotes around it trimmed, and nothing that follows the word itself, which
// is the rest of the install line (issue #710).
func auditAssignmentWord(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}

	if quote := trimmed[0]; quote == '"' || quote == '\'' {
		if end := strings.IndexByte(trimmed[1:], quote); end >= 0 {
			return trimmed[1 : 1+end]
		}

		return trimmed[1:]
	}

	if end := strings.IndexAny(trimmed, " \t"); end >= 0 {
		return trimmed[:end]
	}

	return trimmed
}

// auditGovulncheckToolchainReadsTheVariable returns what the install line lacks
// to take GOTOOLCHAIN as go<the variable the step filled from go.mod>: the version
// exists once, in that variable, so no second substitution and no copy of it
// stands on the install line (issue #710).
func auditGovulncheckToolchainReadsTheVariable(install, name, where string) []string {
	value, ok := auditToolchainAssignment(install)
	if !ok {
		return []string{fmt.Sprintf("%s installs govulncheck with no GOTOOLCHAIN of its own: the tool is built with go.mod's Go, which the step read into %s, so the install names it as GOTOOLCHAIN=\"go${%s}\" (issue #710)", where, name, name)}
	}

	word := auditAssignmentWord(value)

	loc := auditShellExpansion.FindStringIndex(word)
	if loc == nil {
		return []string{fmt.Sprintf("%s gives GOTOOLCHAIN %q, which reads no variable: the install takes the version the step read from go.mod, as GOTOOLCHAIN=\"go${%s}\" (issue #710)", where, word, name)}
	}

	m := auditSoleVariableRead.FindStringSubmatch(auditShellExpansion.FindString(word))

	prefix, trail := word[:loc[0]], word[loc[1]:]

	if m == nil || m[1] != name || prefix != "go" || trail != "" {
		return []string{fmt.Sprintf("%s gives GOTOOLCHAIN %q, want \"go${%s}\": the install takes the version the step read from go.mod, so the read fills %s and the install adds the go prefix to it, and no second substitution or copy of the version stands on the install line (issue #710)",
			where, word, name, name)}
	}

	return nil
}

// auditGoModReadCheck is one of the two checks the read of go.mod's Go needs here:
// the condition that identifies its if block, and the block the step holds for it,
// which is nil until one matches (issue #710). The read's third check - that the
// value is a Go version - is issue #713's shape pin in
// auditworkflowgomodread_test.go's auditInstallGoModGoShapeCheck, which compares
// the block's opening line with the one form the check takes.
type auditGoModReadCheck struct {
	label string
	match func(condition string) bool
	block *auditShellIfBlock
}

// auditGovulncheckGoModReadChecks returns what the step lacks to fail the run with
// an ::error when the read of go.mod's Go gives nothing or more than one line: an
// if block between the read and the install for each, with the block's own
// ::error and exit 1 (issue #710). It checks those two and no more: the third
// check of the read, that the value is a Go version, is issue #713's shape pin,
// auditInstallGoModGoShapeCheck in auditworkflowgomodread_test.go, and the
// fragment that runs all three is that file's
// TestAuditGovulncheckGoModReadFailsTheStepClearly. The step runs under set -euo pipefail, so a
// check that only prints, or that exits outside its block, either ends the step
// with no message or goes on to build govulncheck with a value that is no Go
// version at all.
func auditGovulncheckGoModReadChecks(lines []string, readAt, installAt int, name, where string) []string {
	checks := []*auditGoModReadCheck{
		{
			label: "the empty-value check (a read that gave nothing)",
			match: func(condition string) bool { return auditChecksEmptyVariable(condition, name) },
		},
		{
			label: "the one-line check (a read that gave more than one line)",
			match: func(condition string) bool { return auditChecksOneLine(condition, name) },
		},
	}

	for _, block := range auditShellIfBlocks(lines) {
		if block.open <= readAt || block.open >= installAt {
			continue
		}

		condition := auditIfBlockCondition(block.body)

		for _, check := range checks {
			if check.block == nil && check.match(condition) {
				matched := block
				check.block = &matched

				break
			}
		}
	}

	var problems []string

	for _, check := range checks {
		if check.block == nil {
			problems = append(problems, fmt.Sprintf("%s holds no if block between its read of go.mod's Go and the install that checks %s of %s: the step runs under set -euo pipefail, so a read that gives nothing or several versions must fail the run with an ::error and an exit 1 of its own, not build govulncheck with a value that is no Go version (issue #710)", where, check.label, name))

			continue
		}

		block := check.block

		if !strings.Contains(strings.Join(block.body, "\n"), "::error") {
			problems = append(problems, fmt.Sprintf("%s's %s holds no ::error: the run must say which read of go.mod's go line failed, in an ::error workflow command on stdout, or it ends with a bare non-zero exit nobody can read (issue #710)", where, check.label))
		}

		if !auditBlockExitsOne(block.body) {
			problems = append(problems, fmt.Sprintf("%s's %s holds no exit 1 of its own (the block opens on %q): the exit belongs inside the same if block as its ::error, or the step goes on and installs govulncheck with a value that is no Go version (issue #710)", where, check.label, strings.TrimSpace(lines[block.open])))
		}
	}

	return problems
}

// auditGovulncheckGoModRead returns what the checks job's install step lacks to
// read go.mod's Go once, into a variable, and to fail the run with a clear
// ::error when that read gives nothing, more than one line, or a line that is no
// Go version (issue #710). A go list that fails in the install's prefix
// assignment does not end the step under set -euo pipefail: it leaves the install
// with GOTOOLCHAIN=go, and the install then fails with a confusing go error
// instead of a message of its own. The step therefore needs || gomod_go="" on the
// assignment, and a go list that read a go.work or another module's go.mod would
// give another Go than the module's: the read names GOWORK=off, and the install
// takes the variable the step filled, never a substitution of its own.
func auditGovulncheckGoModRead(steps []auditJobStep) []string {
	step, at, install, ok := auditGovulncheckInstall(steps)
	if !ok {
		return []string{fmt.Sprintf("%s's checks job holds no go install of %s@: the job builds the tool its govulncheck rows run (issue #658)", auditWorkflow, auditGovulncheckModule)}
	}

	where := fmt.Sprintf("%s's checks job, step %q", auditWorkflow, step.name)

	readAt, name := -1, ""

	for i := at - 1; i >= 0; i-- {
		if assigned, ok := auditGoModReadAssignment(step.lines[i]); ok {
			readAt, name = i, assigned

			break
		}
	}

	if readAt < 0 {
		return []string{fmt.Sprintf("%s reads go.mod's go line on no line of its own above the install: read it once into a variable with GOWORK=off go list -m -f '{{.GoVersion}}', check that value in an if block of its own - an ::error and an exit 1 - for nothing and for more than one line, and build the tool as GOTOOLCHAIN=\"go${<that variable>}\" (issue #710)", where)}
	}

	var problems []string

	read := strings.TrimSpace(step.lines[readAt])

	if !strings.Contains(read, "go list -m") || !strings.Contains(read, "GoVersion") {
		problems = append(problems, fmt.Sprintf("%s reads go.mod's Go on %q, which runs no go list -m over the module's GoVersion: the one command that prints go.mod's go line is GOWORK=off go list -m -f '{{.GoVersion}}' (issue #710)", where, read))
	}

	if !auditReadsWithGOWORKOff(step.lines, readAt) {
		problems = append(problems, fmt.Sprintf("%s reads go.mod's Go without GOWORK=off (%q): a go.work file in the checkout would then answer for another directory's module, and the install would build govulncheck with a Go go.mod does not name (issue #710)", where, read))
	}

	problems = append(problems, auditGovulncheckToolchainReadsTheVariable(install, name, where)...)
	problems = append(problems, auditGovulncheckGoModReadChecks(step.lines, readAt, at, name, where)...)

	return problems
}

// auditReadsWithGOWORKOff reports whether the read on line at sets GOWORK=off:
// on the read itself, in the form GOWORK=off go list -m, or on a line above it
// that exports it for the whole step (issue #710). A GOWORK=off that some other
// command of the step carries says nothing about the go list that reads go.mod's
// Go: that go list still lets a go.work of the checkout answer for another
// module.
func auditReadsWithGOWORKOff(lines []string, at int) bool {
	if at < 0 || at >= len(lines) {
		return false
	}

	if strings.Contains(lines[at], "GOWORK=off") {
		return true
	}

	for i := 0; i < at; i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "export GOWORK=off") {
			return true
		}
	}

	return false
}

// auditGoModReadStep is the install step's read of go.mod's Go and the two checks
// that fail the run when it gives nothing or more than one line, as the case's
// lines give them: the base shape every case of
// TestAuditGovulncheckGoModReadFailsClearly is written from (issue #710). The
// read's third check, that the value is a Go version, is issue #713's shape pin in
// auditworkflowgomodread_test.go, whose cases add those lines to this base.
var auditGoModReadStep = []string{
	`gomod_go="$(GOWORK=off go list -m -f '{{.GoVersion}}')" || gomod_go=""`,
	`if [ -z "${gomod_go}" ]; then`,
	`  echo "::error title=Audit checks::go.mod's go line could not be read"`,
	`  exit 1`,
	`fi`,
	`if [ "$(printf '%s\n' "${gomod_go}" | /usr/bin/gnuwc -l)" -ne 1 ]; then`,
	`  echo "::error title=Audit checks::go.mod's go line is not one line"`,
	`  exit 1`,
	`fi`,
}

// auditGoModReadInstall is the install line the base shape feeds: the go prefix
// added to the version the step read (issue #710).
const auditGoModReadInstall = `GOTOOLCHAIN="go${gomod_go}" ` + auditGovulncheckInstallWords

// TestAuditGovulncheckGoModReadFailsClearly pins how the checks job reads
// go.mod's Go (issue #710): once, into a variable, with GOWORK=off so no go.work
// of the checkout answers instead, and with an if block of its own for a read
// that gave nothing and one for a read that gave more than one line, each holding
// the ::error and the exit 1 the step's set -euo pipefail needs to fail the run
// with a message. The install takes that variable, so no second substitution and
// no copy of the version stands on its line. Each way the shape loses one of
// those is a case here, and the behaviour of the fragment against a failing go
// command is TestAuditGovulncheckGoModReadFailsTheStepClearly's.
func TestAuditGovulncheckGoModReadFailsClearly(t *testing.T) {
	t.Parallel()

	for _, tc := range []auditGovulncheckToolchainCase{
		{
			name:    "the step reads go.mod's Go once and checks what it read",
			derive:  auditGoModReadStep,
			install: auditGoModReadInstall,
		},
		{
			name: "the read runs without GOWORK=off",
			derive: slices.Concat(
				[]string{`gomod_go="$(go list -m -f '{{.GoVersion}}')" || gomod_go=""`},
				auditGoModReadStep[1:],
			),
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name: "another command of the step sets GOWORK=off, the read does not",
			derive: slices.Concat(
				[]string{`GOWORK=off go mod tidy`},
				[]string{`gomod_go="$(go list -m -f '{{.GoVersion}}')" || gomod_go=""`},
				auditGoModReadStep[1:],
			),
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name: "the step exports GOWORK=off above the read",
			derive: slices.Concat(
				[]string{`export GOWORK=off`},
				[]string{`gomod_go="$(go list -m -f '{{.GoVersion}}')" || gomod_go=""`},
				auditGoModReadStep[1:],
			),
			install: auditGoModReadInstall,
		},
		{
			name:    "the read names no go list -m of the module's GoVersion",
			derive:  slices.Concat([]string{`gomod_go="$(GOWORK=off go mod edit -json | jq -r .Go)" || gomod_go=""`}, auditGoModReadStep[1:]),
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name:    "the read is not checked for a value at all",
			derive:  slices.Concat(auditGoModReadStep[:1], auditGoModReadStep[5:]),
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name:    "the read is not checked for more than one line",
			derive:  auditGoModReadStep[:5],
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name: "the empty-value check prints no ::error",
			derive: []string{
				auditGoModReadStep[0],
				`if [ -z "${gomod_go}" ]; then`,
				`  exit 1`,
				`fi`,
				auditGoModReadStep[5],
				auditGoModReadStep[6],
				auditGoModReadStep[7],
				auditGoModReadStep[8],
			},
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name: "the empty-value check exits outside its if block",
			derive: []string{
				auditGoModReadStep[0],
				`if [ -z "${gomod_go}" ]; then`,
				auditGoModReadStep[2],
				`fi`,
				`exit 1`,
				auditGoModReadStep[5],
				auditGoModReadStep[6],
				auditGoModReadStep[7],
				auditGoModReadStep[8],
			},
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name:    "the one-line check prints no ::error",
			derive:  slices.Concat(auditGoModReadStep[:6], []string{`  exit 1`, `fi`}),
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name:    "the one-line check's exit 1 stands outside its if block",
			derive:  slices.Concat(auditGoModReadStep[:7], []string{`fi`, `exit 1`}),
			install: auditGoModReadInstall,
			want:    1,
		},
		{
			name:    "the install derives its own copy of go.mod's Go instead of reading the variable",
			derive:  auditGoModReadStep,
			install: `GOTOOLCHAIN="go$(GOWORK=off go list -m -f '{{.GoVersion}}')" ` + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the install reads another variable than the read fills",
			derive:  auditGoModReadStep,
			install: `GOTOOLCHAIN="go${toolchain}" ` + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the step reads go.mod inline on the install line alone",
			install: `GOTOOLCHAIN="go$(GOWORK=off go list -m -f '{{.GoVersion}}')" ` + auditGovulncheckInstallWords,
			want:    1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			steps := []auditJobStep{auditGovulncheckToolchainStep(tc)}

			problems := auditGovulncheckGoModRead(steps)
			if len(problems) != tc.want {
				t.Errorf("auditGovulncheckGoModRead(before %q, install %q) reported %d problem(s), want %d:\n%s",
					tc.derive, tc.install, len(problems), tc.want, strings.Join(problems, "\n"))
			}
		})
	}
}

// auditGovulncheckToolchainCase is one case of
// TestAuditGovulncheckToolchainDerivationReadsGoMod and of
// TestAuditGovulncheckGoModReadFailsClearly: the lines of the install step above
// the install, the install line itself, and the count of problems the check must
// then report (issues #687 and #710).
type auditGovulncheckToolchainCase struct {
	name    string
	derive  []string
	install string
	want    int
}

// auditGovulncheckInstallWords are the words the install line carries after its
// GOTOOLCHAIN assignment: the install of the govulncheck module into the step's
// bin directory (issue #687).
const auditGovulncheckInstallWords = `GOBIN="${bin}" go install "` + auditGovulncheckModule + `@${GOVULNCHECK_VERSION}"`

// auditGovulncheckToolchainStep returns a checks job install step for a case: a
// step shaped like the workflow's own "Download the pinned tools and verify their
// checksums", with the case's derivation lines above its install line (issue
// #687).
func auditGovulncheckToolchainStep(c auditGovulncheckToolchainCase) auditJobStep {
	lines := []string{
		"      - name: Download the pinned tools and verify their checksums",
		"        run: |",
		"          set -euo pipefail",
		`          bin="${RUNNER_TEMP}/bin"`,
	}

	for _, line := range c.derive {
		lines = append(lines, "          "+line)
	}

	lines = append(lines, "          "+c.install)

	return auditJobStep{name: "Download the pinned tools and verify their checksums", lines: lines}
}

// TestAuditGovulncheckToolchainDerivationReadsGoMod pins how the install's
// GOTOOLCHAIN value is read (issue #687): the Go govulncheck is built with is
// go.mod's, derived at run time from go.mod's go line, so the install accepts a
// command substitution over the root go.mod, inline or through a variable the
// step sets, and the go prefix go's own toolchain names need. A literal version, a
// command that reads another Go than go.mod's, a variable nothing sets from
// go.mod, and a value without the go prefix are the four ways the derivation
// stops being go.mod's Go, and each is reported. The substitution is read on its
// own, up to its closing ): a go.mod named after it - a trailing comment above
// all - is no read, and neither is another module's file, tools/go.mod or one a
// cd or go's -C reaches.
func TestAuditGovulncheckToolchainDerivationReadsGoMod(t *testing.T) {
	t.Parallel()

	for _, tc := range []auditGovulncheckToolchainCase{
		{
			name:    "the install derives go.mod's Go inline",
			install: `GOTOOLCHAIN="go$(go mod edit -json | jq -r .Go)" ` + auditGovulncheckInstallWords,
		},
		{
			name:    "the step derives go.mod's Go into a variable the install reads",
			derive:  []string{`toolchain="go$(go list -m -f '{{.GoVersion}}')"`},
			install: `GOTOOLCHAIN="${toolchain}" ` + auditGovulncheckInstallWords,
		},
		{
			name:    "the go prefix stands in the value and the version in a variable",
			derive:  []string{`version="$(go mod edit -json | jq -r .Go)"`},
			install: `GOTOOLCHAIN="go${version}" ` + auditGovulncheckInstallWords,
		},
		{
			name:    "the install names go.mod's Go as the literal version",
			install: `GOTOOLCHAIN=go1.27.4 ` + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the install names no toolchain at all",
			install: auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the install leaves the toolchain to whatever Go the runner has",
			install: "GOTOOLCHAIN=local " + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the derivation reads the go command's own version, not go.mod's",
			install: `GOTOOLCHAIN="go$(go env GOVERSION)" ` + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "a go.mod after the substitution's closing ) is no read of it",
			install: `GOTOOLCHAIN="go$(go env GOVERSION)" ` + auditGovulncheckInstallWords + ` # go.mod`,
			want:    1,
		},
		{
			name:    "the derivation reads another module's go.mod",
			install: `GOTOOLCHAIN="go$(sed -n 's/^go //p' tools/go.mod)" ` + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the derivation runs the go command in another module with cd",
			install: `GOTOOLCHAIN="go$(cd tools && go list -m -f '{{.GoVersion}}')" ` + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the derivation drops the go prefix go's toolchain names need",
			install: `GOTOOLCHAIN="$(go mod edit -json | jq -r .Go)" ` + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the variable the install reads is set nowhere",
			install: `GOTOOLCHAIN="${toolchain}" ` + auditGovulncheckInstallWords,
			want:    1,
		},
		{
			name:    "the variable the install reads is set from another source than go.mod",
			derive:  []string{`toolchain="go$(go env GOVERSION)"`},
			install: `GOTOOLCHAIN="${toolchain}" ` + auditGovulncheckInstallWords,
			want:    1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			steps := []auditJobStep{auditGovulncheckToolchainStep(tc)}

			problems := auditGovulncheckToolchainFromGoMod(steps, "1.25.0")
			if len(problems) != tc.want {
				t.Errorf("auditGovulncheckToolchainFromGoMod(before %q, install %q) reported %d problem(s), want %d:\n%s",
					tc.derive, tc.install, len(problems), tc.want, strings.Join(problems, "\n"))
			}
		})
	}
}

// auditGovulncheckScanOrderCase is one case of
// TestAuditGovulncheckScanLinesTakeTheFirstFormatAfterAVersionCheck: a job's
// steps, the step this file must find the job's first govulncheck -format line
// in, and the step it must find the last govulncheck -version line before that
// one in, each empty for a line the job holds none of (issues #658 and #944).
type auditGovulncheckScanOrderCase struct {
	name      string
	steps     []auditJobStep
	wantScan  string
	wantGuard string
}

// auditGovulncheckOrderSteps returns a job of the given steps, in the order the
// case gives them: each step's index is its position, which is how the two
// readers tell an earlier step from a later one.
func auditGovulncheckOrderSteps(steps ...auditJobStep) []auditJobStep {
	for i := range steps {
		steps[i].index = i
	}

	return steps
}

// TestAuditGovulncheckScanLinesTakeTheFirstFormatAfterAVersionCheck pins which
// lines of a job the version check's guard is held to (issues #658 and #944). The
// scan is the job's first govulncheck -format line, wherever it sits: since issue
// #944 that is the module-download step's self-test, which scans with the built
// tool exactly as the scan step does. The version check is the last govulncheck
// -version line before it, in an earlier step or earlier in the same one, and a
// job that runs -format with no -version before it is refused, so a self-test that
// slipped above the guard is a failing test and not a run that scans with a tool
// built with another Go than go.mod's.
func TestAuditGovulncheckScanLinesTakeTheFirstFormatAfterAVersionCheck(t *testing.T) {
	t.Parallel()

	const (
		versionLine = `timeout 1m govulncheck -version > "${RUNNER_TEMP}/govulncheck-version.txt" 2>&1 || rc=$?`
		selfTest    = `GOFLAGS=-mod=readonly GOPROXY=off timeout 5m govulncheck -format json ./... > /dev/null 2> "${RUNNER_TEMP}/results/govulncheck/selftest.stderr" || rc=$?`
		scanLine    = `govulncheck -format json ./... > "${out}/module.json" 2> "${out}/module.stderr" || rc=$?`
	)

	for _, tc := range []auditGovulncheckScanOrderCase{
		{
			name: "the self-test in the modules step, the version check in the install step",
			steps: auditGovulncheckOrderSteps(
				auditJobStep{name: "Download the pinned tools", lines: []string{versionLine}},
				auditJobStep{name: "Download the Go modules", lines: []string{`go mod download`, selfTest}},
				auditJobStep{name: auditGovulncheckScanStepName, lines: []string{`mkdir -p "${out}"`, scanLine}},
			),
			wantScan:  "Download the Go modules",
			wantGuard: "Download the pinned tools",
		},
		{
			name: "the version check earlier in the scan's own step",
			steps: auditGovulncheckOrderSteps(
				auditJobStep{name: "Download the Go modules", lines: []string{versionLine, selfTest}},
			),
			wantScan:  "Download the Go modules",
			wantGuard: "Download the Go modules",
		},
		{
			name: "the last version check before the scan is the one its guard is held to",
			steps: auditGovulncheckOrderSteps(
				auditJobStep{name: "Download the pinned tools", lines: []string{versionLine}},
				auditJobStep{name: "Download the Go modules", lines: []string{versionLine, selfTest}},
			),
			wantScan:  "Download the Go modules",
			wantGuard: "Download the Go modules",
		},
		{
			name: "the version check after the scan in the same step",
			steps: auditGovulncheckOrderSteps(
				auditJobStep{name: "Download the Go modules", lines: []string{selfTest, versionLine}},
			),
			wantScan: "Download the Go modules",
		},
		{
			name: "the version check only in a step after the scan",
			steps: auditGovulncheckOrderSteps(
				auditJobStep{name: "Download the Go modules", lines: []string{selfTest}},
				auditJobStep{name: "Download the pinned tools", lines: []string{versionLine}},
			),
			wantScan: "Download the Go modules",
		},
		{
			name: "a comment that names govulncheck -format runs nothing",
			steps: auditGovulncheckOrderSteps(
				auditJobStep{name: "Download the Go modules", lines: []string{`# the scan runs govulncheck -format json ./... and govulncheck -version first`}},
			),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			scan, scanAt, ok := auditGovulncheckScanLine(tc.steps)

			switch {
			case tc.wantScan == "" && ok:
				t.Errorf("auditGovulncheckScanLine(the job of a case whose steps hold no govulncheck -format line) found it in step %q on %q, want none: a comment names no line the job runs (issues #658 and #944)",
					scan.name, strings.TrimSpace(scan.lines[scanAt]))
			case tc.wantScan != "" && !ok:
				t.Fatalf("auditGovulncheckScanLine(the job of this case) found no govulncheck -format line, want it in step %q: the scan is the job's first such line, the self-test included (issues #658 and #944)", tc.wantScan)
			case tc.wantScan != "" && scan.name != tc.wantScan:
				t.Fatalf("auditGovulncheckScanLine(the job of this case) = step %q, want the first govulncheck -format line's step %q: the self-test scans with the built tool exactly as the scan step does (issues #658 and #944)",
					scan.name, tc.wantScan)
			}

			if !ok {
				return
			}

			guard, _, found := auditGovulncheckVersionLine(tc.steps, scan, scanAt)

			switch {
			case tc.wantGuard == "" && found:
				t.Errorf("auditGovulncheckVersionLine(the job of a case whose steps run govulncheck -version only after the scan) = step %q, want none: a version check after the first -format line guards no scan (issues #658 and #944)",
					guard.name)
			case tc.wantGuard != "" && !found:
				t.Errorf("auditGovulncheckVersionLine(the job of this case) found no govulncheck -version before the scan in step %q, want the one in step %q: the version check and its guard precede the first -format line, in an earlier step or earlier in the same one (issues #658 and #944)",
					scan.name, tc.wantGuard)
			case tc.wantGuard != "" && guard.name != tc.wantGuard:
				t.Errorf("auditGovulncheckVersionLine(the job of this case) = step %q, want the step %q that holds the last govulncheck -version line before the scan: a version check further up the job is not the one the guard before the scan is held to (issues #658 and #944)",
					guard.name, tc.wantGuard)
			}
		})
	}
}

// TestScheduledSecurityAuditWorkflowBuildsGovulncheckWithGoModsGo pins issue
// #658's first fix: the checks job installs govulncheck as a Go module, and the
// go command that builds it decides which standard library its findings are
// about. The install ran before the step that switches the job to go.mod's
// toolchain, so the tool was built with an older Go and could not load the
// module at all. Since issue #687 the install derives that Go from go.mod's go
// line at run time, so the workflow names no version of its own, and a step
// before the scan holds the built tool to go.mod's Go and fails the run when the
// two differ: a build that slipped back to another Go is a failure and not a scan
// whose findings are about a standard library the module does not use (ADR 0040).
func TestScheduledSecurityAuditWorkflowBuildsGovulncheckWithGoModsGo(t *testing.T) {
	t.Parallel()

	steps := auditJobSteps(auditJobLines(t, "checks"))
	wantGo := auditGoModGo(t)

	// The install derives the toolchain from go.mod at run time (issue #687):
	// the version exists once, in go.mod's go line, so neither the workflow nor
	// a Renovate matchString keeps a copy of it in step.
	t.Run("the install derives go.mod's Go from go.mod at run time", func(t *testing.T) {
		t.Parallel()

		for _, problem := range auditGovulncheckToolchainFromGoMod(steps, wantGo) {
			t.Error(problem)
		}
	})

	// The read fails the run clearly (issue #710): a go list that fails in the
	// install's prefix assignment does not end the step under set -euo pipefail -
	// it leaves the install with GOTOOLCHAIN=go, and the install fails with a
	// confusing go error instead of a message of its own - and a read that gave
	// two lines, or one line that is no Go version, would build the tool with a
	// value go fetches no toolchain for. The step reads go.mod's Go once, into a
	// variable, with GOWORK=off, checks it in a block of its own for nothing, for
	// more than one line and for a value that is no Go version - each with its
	// ::error and its exit 1 - and the install takes that variable.
	t.Run("the read of go.mod's Go fails the run clearly", func(t *testing.T) {
		t.Parallel()

		for _, problem := range auditGovulncheckGoModRead(steps) {
			t.Error(problem)
		}
	})

	// The read of go.mod's Go is the job's one read of it (issue #713): the
	// install step hands the value it checked to the steps after it through
	// $GITHUB_ENV, and the modules step takes it from there instead of computing
	// it a second time, with no GOWORK=off and no checks of its own - a second
	// read fails the run with a misleading message for an empty one and with no
	// message at all for a failed one.
	t.Run("the job reads go.mod's Go once and hands the value on", func(t *testing.T) {
		t.Parallel()

		for _, problem := range auditGoModGoOncePerJob(t, steps) {
			t.Error(problem)
		}
	})

	// The install and modules steps' scripts are shell the steps run, so nothing
	// in them may be a ${{ }} expression: Actions expands that before the shell
	// starts, and the go.mod version these steps read is no value an expression
	// could name (issues #710 and #713).
	t.Run("the install and modules steps' scripts hold no ${{ }} expression", func(t *testing.T) {
		t.Parallel()

		install, _, _, ok := auditGovulncheckInstall(steps)
		if !ok {
			t.Fatalf("%s's checks job holds no go install of %s@: the step's script is what this case reads (issue #710)",
				auditWorkflow, auditGovulncheckModule)
		}

		modules, ok := auditGoModulesStep(steps)
		if !ok {
			t.Fatalf("%s's checks job holds no %q step: that step is the one that reads the version the install step checked, and its script is what this case reads (issue #713)",
				auditWorkflow, auditGoModulesStepName)
		}

		for _, step := range []auditJobStep{install, modules} {
			for _, line := range auditStepScript(t, step) {
				if strings.Contains(line, "${{") {
					t.Errorf("%s's checks job, step %q, holds %q: a ${{ }} expression is expanded before the step's shell runs, so what it names is no value the step reads from go.mod, and the version these steps share reaches the shell through the step's env: and through $GITHUB_ENV alone (issues #710 and #713)",
						auditWorkflow, step.name, strings.TrimSpace(line))
				}
			}
		}
	})

	// No literal Go version anywhere: a GOTOOLCHAIN=go<version> line, a copy in
	// a comment or any other go1.<n> is a second version that only a hand keeps
	// in step with go.mod's go line (issue #687). Comments count on purpose: the
	// workflow's own explanation of the derivation must not grow a version of its
	// own that a later reader copies into the install, so do not loosen this to
	// skip comment lines (issue #687).
	t.Run("the workflow names no Go version of its own", func(t *testing.T) {
		t.Parallel()

		document := string(readRepositoryFile(t, auditWorkflow))

		for i, line := range strings.Split(document, "\n") {
			if literal := auditGoToolchainLiteral.FindString(line); literal != "" {
				t.Errorf("%s line %d names the Go toolchain %q: the audit's govulncheck is built with the Go go.mod's go line names, read at run time, so go.mod holds the one version and no copy of it can drift away from it. Derive it, as GOTOOLCHAIN=\"go$(go list -m -f '{{.GoVersion}}')\", rather than writing the version here (issue #687)\n  %s",
					auditWorkflow, i+1, literal, strings.TrimSpace(line))
			}
		}
	})

	// The value reaches the shell through go.mod and the step's own env: or a
	// file it writes, never through a ${{ }} expression: Actions expands that
	// before the step's shell runs, so what it names is no value read from
	// go.mod at run time (issue #687).
	t.Run("no ${{ }} expression hands the shell the toolchain", func(t *testing.T) {
		t.Parallel()

		for _, step := range steps {
			for _, line := range step.lines {
				if !strings.Contains(line, "GOTOOLCHAIN") || !strings.Contains(line, "${{") {
					continue
				}

				t.Errorf("%s's checks job, step %q, holds %q: a ${{ }} expression is expanded before the step's shell runs, so the toolchain it names is no value read from go.mod at run time. Read go.mod's go line in the step and pass the value on through env: or a file of the step's own (issue #687)",
					auditWorkflow, step.name, strings.TrimSpace(line))
			}
		}
	})

	// The scan is the first line the job runs govulncheck -format on. Since issue
	// #944 that is the module-download step's self-test, which runs the source
	// scan's exact command with its findings thrown away: it scans with the built
	// tool exactly as the scan step does, so the version check and its guard must
	// precede that line, in an earlier step or earlier in the same one, and the
	// step that writes the run's verdict (the one named "govulncheck") must follow
	// it. The version check holds the built tool to go.mod's Go: govulncheck
	// -version names the Go it would scan for, the line after it runs go version on
	// the binary itself, compares what that prints with go.mod's value, and fails
	// the run with an ::error naming govulncheck and an exit 1 when the two differ
	// (issues #658 and #944).
	t.Run("govulncheck's built Go is held to go.mod's Go before the scan", func(t *testing.T) {
		t.Parallel()

		scan, scanAt, ok := auditGovulncheckScanLine(steps)
		if !ok {
			t.Fatalf("%s's checks job runs no govulncheck -format: a line that runs govulncheck with -format is a scan, and the version check guards every one of them (issues #658 and #944)", auditWorkflow)
		}

		guard, _, ok := auditGovulncheckVersionLine(steps, scan, scanAt)
		if !ok {
			t.Fatalf(`%s's checks job runs govulncheck -format in step %q on %q but runs no govulncheck -version before that line, in an earlier step or earlier in that one: the run must fail when the built tool's Go is not go.mod's, before it scans with it (issues #658 and #944)`,
				auditWorkflow, scan.name, strings.TrimSpace(scan.lines[scanAt]))
		}

		for _, problem := range auditGovulncheckVersionGuard(guard, wantGo) {
			t.Error(problem)
		}

		// The scan step proper: the self-test throws its findings away and
		// writes no verdict, so the step that writes the run's must follow it
		// (issues #658 and #944).
		proper := auditJobStep{index: -1}

		for _, step := range steps {
			if step.name == auditGovulncheckScanStepName {
				proper = step

				break
			}
		}

		switch {
		case proper.index < 0:
			t.Errorf("%s's checks job holds no step named %q: the self-test of the source scan writes no verdict, so the run still needs the step that writes row 3's (issue #944)",
				auditWorkflow, auditGovulncheckScanStepName)
		case proper.index <= scan.index:
			t.Errorf("%s's checks job runs govulncheck -format first in step %q (%q), and the step named %q does not follow it: the self-test comes first, and the step that writes the run's verdict after it (issue #944)",
				auditWorkflow, scan.name, strings.TrimSpace(scan.lines[scanAt]), auditGovulncheckScanStepName)
		}
	})
}

// auditTrivyFlagsCheckedAgainst is the trivy release the flag table below was
// read from. The test refuses to hold a workflow that pins another version to
// this table, so a Renovate bump of trivy is a failing test and not a scan that
// silently stops running (issue #658).
const auditTrivyFlagsCheckedAgainst = "v0.77.0"

// auditTrivySubcommandFlags is one trivy subcommand the workflow runs and the
// flags that release accepts for it.
type auditTrivySubcommandFlags struct {
	sub      string
	accepted map[string]bool
}

// auditFlagSet returns flags as a set of flag names, so a lookup of a flag the
// workflow passes reads as one.
func auditFlagSet(flags ...string) map[string]bool {
	set := make(map[string]bool, len(flags))

	for _, flag := range flags {
		set[flag] = true
	}

	return set
}

// auditTrivyAcceptedFlags holds, for each trivy subcommand the workflow runs,
// the flags trivy v0.77.0 accepts for it. The lists are that release's own
// reference, docs/guide/references/configuration/cli/trivy_image.md and
// trivy_sbom.md at tag v0.77.0: every flag the workflow passes, beside the
// neighbouring ones a scan of the audit's kind is likely to grow. v0.77.0
// registers the same flag names for both subcommands as v0.76.2; its reference
// only writes a boolean flag as --name[=true|false].
// --skip-check-update is trivy image's flag, for the Rego check bundle, and
// trivy sbom does not register it: the SBOM scan there is a vulnerability scan
// alone, and the flag made it exit 1 before it scanned (issue #658).
var auditTrivyAcceptedFlags = []auditTrivySubcommandFlags{
	{
		sub: "image",
		accepted: auditFlagSet(
			"--cache-dir", "--config", "--debug", "--quiet", "--timeout",
			"--exit-code", "--severity", "--ignore-unfixed",
			"--format", "--scanners", "--input", "--output", "--download-db-only",
			"--offline-scan", "--no-progress",
			"--skip-db-update", "--skip-java-db-update", "--skip-check-update", "--skip-version-check",
			"--disable-telemetry",
		),
	},
	{
		sub: "sbom",
		accepted: auditFlagSet(
			"--cache-dir", "--config", "--debug", "--quiet", "--timeout",
			"--exit-code", "--severity", "--ignore-unfixed",
			"--format", "--scanners", "--output", "--download-db-only",
			"--offline-scan", "--no-progress",
			"--skip-db-update", "--skip-java-db-update", "--skip-version-check",
			"--disable-telemetry",
		),
	},
}

// auditTrivyVersionPin matches the workflow's trivy pin: the Renovate comment
// that names the release, then the line that pins it. The attachment comment of
// the checksum names the same release and is no pin of its own, so the comment
// ends at trivy.
var auditTrivyVersionPin = regexp.MustCompile(`(?m)^[ \t]*# renovate: datasource=github-releases depName=aquasecurity/trivy[ \t]*\r?\n[ \t]*TRIVY_VERSION:[ \t]*"?(v?[0-9][^"\s]*)"?`)

// auditPinnedTrivyVersion returns the release the workflow pins trivy to, and
// fails the test when the workflow pins none.
func auditPinnedTrivyVersion(t *testing.T, document string) string {
	t.Helper()

	m := auditTrivyVersionPin.FindStringSubmatch(document)
	if m == nil {
		t.Fatalf("%s holds no TRIVY_VERSION pin under its Renovate comment: the flag table is keyed to the pinned release (issue #658)", auditWorkflow)
	}

	return m[1]
}

// auditTrivyRun matches one trivy invocation: the character before the command
// word, which bounds the word, the command word itself, which may be quoted and
// may be a path or a variable rather than the bare name, and then the
// subcommand.
var auditTrivyRun = regexp.MustCompile(`(^|[\s|(;])"?[^\s|;&()]*trivy"?[ \t]+([a-z][a-z0-9-]*)`)

// auditArrayDefinition matches a shell array's definition, name=(elements), as
// the step that expands it writes it.
var auditArrayDefinition = regexp.MustCompile(`^[ \t]*([A-Za-z_][A-Za-z0-9_]*)=\((.*)\)[ \t]*$`)

// auditArrayExpansion matches a word that is one element-wise expansion of a
// shell array, ${name[@]}, quoted or not.
var auditArrayExpansion = regexp.MustCompile(`^"?\$\{([A-Za-z_][A-Za-z0-9_]*)\[@\]\}"?$`)

// auditYAMLHead matches a workflow line that is a YAML key or a sequence item
// rather than a line of a run block. The name of a step says what the scan is,
// as "trivy on the image and its SBOM" does, and names no command.
var auditYAMLHead = regexp.MustCompile(`^[ \t]*(-[ \t]|[A-Za-z_][A-Za-z0-9_-]*:[ \t])`)

// auditTrivyInvocation is one trivy invocation of the workflow: the line it runs
// on, its subcommand, the flags it hands that subcommand, the array expansions
// this check could not read, and the line itself for the message that reports a
// problem with it.
type auditTrivyInvocation struct {
	line       int
	sub        string
	flags      []string
	unresolved []string
	source     string
}

// auditShellWords splits a shell command's words at its spaces, keeping a
// quoted run together with its quotes, and stops at the word after which the
// command ends: a pipe, &&, || or ;, or a redirection, which the workflow's trivy
// lines use for their stderr.
func auditShellWords(command string) []string {
	var (
		out    []string
		word   strings.Builder
		quoted bool
	)

	flush := func() {
		if word.Len() == 0 {
			return
		}

		out = append(out, word.String())
		word.Reset()
	}

	for _, r := range command {
		switch {
		case r == '"' || r == '\'':
			quoted = !quoted
			word.WriteRune(r)
		case (r == ' ' || r == '\t') && !quoted:
			flush()
		case !quoted && (r == ';' || r == '|' || r == '&' || r == '>'):
			flush()

			return out
		default:
			word.WriteRune(r)
		}
	}

	flush()

	return out
}

// auditTrivyInvocations returns every trivy invocation of the workflow, in its
// order, with the flags it hands the subcommand. A "${name[@]}" word is replaced
// by the words of that array's definition earlier in the same step, so a shared
// list of flags is read as the scan receives it; a word naming an array the step
// does not define is kept as unresolved, so a scan whose flags this check cannot
// see is reported rather than read as one with no flags.
func auditTrivyInvocations(document string) []auditTrivyInvocation {
	var (
		out    []auditTrivyInvocation
		arrays = map[string][]string{}
	)

	for i, line := range strings.Split(document, "\n") {
		trimmed := strings.TrimSpace(line)

		// A step's arrays are its own: the run block that expands one defines it
		// in the same step.
		if strings.HasPrefix(line, "      - ") {
			arrays = map[string][]string{}
		}

		if trimmed == "" || strings.HasPrefix(trimmed, "#") || auditYAMLHead.MatchString(line) {
			continue
		}

		if m := auditArrayDefinition.FindStringSubmatch(line); m != nil {
			arrays[m[1]] = auditShellWords(m[2])

			continue
		}

		m := auditTrivyRun.FindStringSubmatchIndex(line)
		if m == nil {
			continue
		}

		inv := auditTrivyInvocation{line: i + 1, sub: line[m[4]:m[5]], source: trimmed}

		var words []string

		for _, word := range auditShellWords(line[m[1]:]) {
			expanded := auditArrayExpansion.FindStringSubmatch(word)
			if expanded == nil {
				words = append(words, word)

				continue
			}

			elements, ok := arrays[expanded[1]]
			if !ok {
				inv.unresolved = append(inv.unresolved, word)

				continue
			}

			words = append(words, elements...)
		}

		for _, word := range words {
			if !strings.HasPrefix(word, "-") {
				continue
			}

			flag, _, _ := strings.Cut(word, "=")
			inv.flags = append(inv.flags, flag)
		}

		out = append(out, inv)
	}

	return out
}

// auditTrivyFlagHint says which subcommand the flag belongs to, when another of
// the table's subcommands accepts it: the workflow's shared offline list is how a
// flag of one scan reached another (issue #658).
func auditTrivyFlagHint(sub, flag string) string {
	for _, other := range auditTrivyAcceptedFlags {
		if other.sub != sub && other.accepted[flag] {
			return fmt.Sprintf(": trivy %s accepts %s and trivy %s does not, so it belongs in the invocation that needs it, not in a list both scans share", other.sub, flag, sub)
		}
	}

	return ""
}

// TestScheduledSecurityAuditWorkflowPassesTrivyOnlyTheFlagsThePinAccepts pins
// issue #658's second fix: the offline flags the audit's two trivy scans share
// held --skip-check-update, which trivy image accepts and trivy sbom rejects as
// an unknown flag, so the SBOM half of row 10 exited 1 before it scanned and
// every later run lost it. Each subcommand's flags are held to the table of the
// flags the pinned release accepts for it, and the table is keyed to that
// release: a Renovate bump of trivy fails this test until the table is
// re-checked against the new release's help, so no bump can drop a scan (ADR
// 0040).
func TestScheduledSecurityAuditWorkflowPassesTrivyOnlyTheFlagsThePinAccepts(t *testing.T) {
	t.Parallel()

	document := string(readRepositoryFile(t, auditWorkflow))

	if version := auditPinnedTrivyVersion(t, document); version != auditTrivyFlagsCheckedAgainst {
		t.Fatalf("%s pins trivy %s, but the flag table was checked against %s: re-check each subcommand's flags against trivy %s --help (trivy %s image --help and trivy %s sbom --help) and update auditTrivyAcceptedFlags, so a flag the new release dropped, renamed or no longer registers for a subcommand is not a scan that silently stops running (issue #658)",
			auditWorkflow, version, auditTrivyFlagsCheckedAgainst, version, version, version)
	}

	invocations := auditTrivyInvocations(document)
	if len(invocations) == 0 {
		t.Fatalf("%s holds no trivy invocation: row 2 downloads the vulnerability database with it and row 10 scans the image and its SBOM with it (ADR 0040)", auditWorkflow)
	}

	known := map[string]bool{}

	for _, tc := range auditTrivyAcceptedFlags {
		known[tc.sub] = true
	}

	for _, inv := range invocations {
		for _, word := range inv.unresolved {
			t.Errorf("%s line %d runs trivy %s with %s, an array this check cannot read in that step, so it cannot see the flags the scan receives: define the array in the same step, or pass the flags on the line (issue #658)\n  %s",
				auditWorkflow, inv.line, inv.sub, word, inv.source)
		}

		if !known[inv.sub] {
			t.Errorf("%s line %d runs trivy %s, which the flag table does not know: add the subcommand with the flags trivy %s %s accepts (issue #658)",
				auditWorkflow, inv.line, inv.sub, auditTrivyFlagsCheckedAgainst, inv.sub)
		}
	}

	for _, tc := range auditTrivyAcceptedFlags {
		t.Run(tc.sub, func(t *testing.T) {
			t.Parallel()

			for _, inv := range invocations {
				if inv.sub != tc.sub {
					continue
				}

				for _, flag := range inv.flags {
					if tc.accepted[flag] {
						continue
					}

					t.Errorf("%s line %d passes %s to trivy %s, which trivy %s does not accept there%s: remove it from that scan's flags (issue #658)\n  %s",
						auditWorkflow, inv.line, flag, tc.sub, auditTrivyFlagsCheckedAgainst, auditTrivyFlagHint(tc.sub, flag), inv.source)
				}
			}
		})
	}
}

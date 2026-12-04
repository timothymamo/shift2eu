package main

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/timothymamo/shift2eu/ci/internal/inventoryguide"
)

// This file turns a source's guide sections into the parts of its script (PRD
// #828 decision 3, ADR 0056): the collect steps, each a function step_<n> whose
// statements run one after the other, the Build command with its program and output
// replaced, and the jq program as a quoted heredoc's body (decision 2).

// jqProgramDelimiter is the quoted heredoc's delimiter the program is embedded
// with: a program holding it as a line would end the heredoc early.
const jqProgramDelimiter = "SHIFT2EU_JQ_PROGRAM"

// optionalMark opens the comment of a command the guide marks optional: the
// script runs it only with --with-optional.
const optionalMark = "# Optional"

// step is one collect step: the function the script defines and calls, the
// name it reports it by, the guide's comment it carries and whether it is
// optional.
type step struct {
	number   int
	name     string
	comment  []string
	optional bool
	body     []statement
	// wrapper, when set, is the script's function the generator writes in
	// front of each of the step's CLI calls (wrapCalls).
	wrapper *callWrapper
}

// callWrapper is a source's script function that runs a collect step's CLI
// call and decides what its failure means (GCP's api_read, issue #871): the
// generator writes its name and the API the call needs, `api_read <service>`,
// in front of every call of the CLI in command position in a step, but for the
// calls bare names.
type callWrapper struct {
	// cli is the source's CLI, name the wrapper's function.
	cli, name string
	// bare are the calls left unwrapped, each the words after the CLI it
	// starts with.
	bare []string
	// services maps each command group a wrapped call may start with, the
	// word after the CLI, to the service name of the API the call needs, which
	// the generator writes between the wrapper's name and the call: the
	// wrapper takes a not enabled answer for none collected only when the
	// answer names that API, never a dependency API's (issue #871).
	services map[string]string
}

// wrapCalls sets the wrapper on every step, after refusing a step whose CLI
// stands outside command position, where no wrapper in front of it could cover
// the call, a step's wrapped call whose command group the wrapper names no API
// for, and a helper function that calls the CLI at all, since the wrapper
// covers only a step's own calls.
func wrapCalls(heading string, w *callWrapper, steps []step, definitions []definition) error {
	for i := range steps {
		for _, st := range steps[i].body {
			found, err := scanStatementCalls(st.lines, w.cli)
			if err != nil {
				return fmt.Errorf("the inventory guide %s holds a command under %q %w", inventoryguide.File, heading, err)
			}

			if found.cliArgument {
				return fmt.Errorf("the inventory guide %s holds a command under %q whose step %q runs %s outside command position (as the program another command runs): the script's %s goes in front of every %s call of a step, and could not cover that one, so its failure would stay a failure (issue #871); call %s as a command of its own\n%s",
					inventoryguide.File, heading, steps[i].name, w.cli, w.name, w.cli, w.cli, strings.Join(st.lines, "\n"))
			}

			for line, text := range st.lines {
				for _, at := range found.calls[line] {
					rest := text[at+len(w.cli):]
					if w.isBare(rest) {
						continue
					}

					if _, ok := w.service(rest); !ok {
						return fmt.Errorf("the inventory guide %s holds a command under %q whose step %q calls %s with the command group %q, for which the script's %s names no API: the wrapper takes a not enabled answer for none collected only when it names the API the call needs (issue #871), so the generator needs the group's API (ci/inventoryscripts/gcp.go) and the group on the call's own line\n%s",
							inventoryguide.File, heading, steps[i].name, w.cli, commandGroup(rest), w.name, strings.Join(st.lines, "\n"))
					}
				}
			}
		}

		steps[i].wrapper = w
	}

	for _, d := range definitions {
		for _, st := range d.body {
			found, err := scanStatementCalls(st.lines, w.cli)
			if err != nil {
				return fmt.Errorf("the inventory guide %s holds a command under %q %w", inventoryguide.File, heading, err)
			}

			if found.cliArgument || len(found.calls) > 0 {
				return fmt.Errorf("the inventory guide %s holds a command under %q that defines a function calling %s: the script's %s goes in front of a step's own calls only, so its failure would stay a failure (issue #871); call %s in the step\n%s",
					inventoryguide.File, heading, w.cli, w.name, w.cli, strings.Join(st.lines, "\n"))
			}
		}
	}

	return nil
}

// backtickDirective silences shellcheck's SC2016 on a step whose single-quoted
// --query holds a JMESPath literal in backticks: the splitter refuses a backtick
// outside single quotes, so every one a step holds is the CLI's, not the shell's.
const backtickDirective = "# shellcheck disable=SC2016 # a JMESPath literal in a single-quoted --query, for the CLI, not the shell"

// quotesBacktick reports whether the step's statements hold a backtick, which
// the splitter took only inside single quotes.
func (s step) quotesBacktick() bool {
	for _, st := range s.body {
		for _, line := range st.lines {
			if strings.Contains(line, "`") {
				return true
			}
		}
	}

	return false
}

// function returns the step's shell function's name.
func (s step) function() string {
	return fmt.Sprintf("step_%d", s.number)
}

// collectSteps returns the steps of a source's collect commands after the setup
// command, which the caller has held and taken off. Each command's leading
// comment lines are its comment; its code is split into top-level statements,
// and a statement that starts with the source's CLI, after the first, starts a
// step of its own, so the guide's independent calls fail apart while the
// statements that read what a call just wrote stay chained to it. A step is
// named by its command's comment, when it is the command's first step and the
// command has one, and otherwise by the first file under $out it names. The
// guide's helper functions, which collectCommands returns beside the steps, are
// left out.
func collectSteps(heading, cli string, commands []string) ([]step, error) {
	steps, _, err := collectCommands(heading, cli, commands)

	return steps, err
}

// definition is a command of the guide that defines helper functions and runs
// nothing: its comment and its statements, each a function's definition.
type definition struct {
	comment []string
	body    []statement
}

// definesFunctions reports whether a command's statements define functions, a
// statement that starts name() each: every one of them, or none. A command that
// mixes the two is refused, since a step runs in a subshell of its own and a
// function it defined would reach no other step.
func definesFunctions(statements []statement) (bool, error) {
	defines := 0

	for _, st := range statements {
		if strings.HasSuffix(st.firstWord(), "()") {
			defines++
		}
	}

	switch defines {
	case 0:
		return false, nil
	case len(statements):
		return true, nil
	default:
		return false, errors.New("that defines a function beside other statements: a step runs in a subshell of its own, so the function would reach no other step; give the definition a command of its own")
	}
}

// collectCommands returns the steps of a source's collect commands after the
// setup command, as collectSteps says, and the guide's helper functions: a
// command whose every statement defines a function makes no step, and the
// script defines it once, before the steps run.
func collectCommands(heading, cli string, commands []string) ([]step, []definition, error) {
	var (
		steps       []step
		definitions []definition
	)

	for _, command := range commands {
		lines := strings.Split(command, "\n")

		var comment []string
		for len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "#") {
			comment = append(comment, lines[0])
			lines = lines[1:]
		}

		statements, err := splitStatements(lines)
		if err != nil {
			return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q the generator cannot chain: %w\n%s",
				inventoryguide.File, heading, err, command)
		}

		if len(statements) == 0 {
			return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q with no statement, only comments or blank lines, so it makes no step\n%s",
				inventoryguide.File, heading, command)
		}

		if err := checkScans(statements); err != nil {
			return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q %w\n%s",
				inventoryguide.File, heading, err, command)
		}

		defines, err := definesFunctions(statements)
		if err != nil {
			return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q %w\n%s",
				inventoryguide.File, heading, err, command)
		}

		// A command that defines the guide's helper functions makes no step: the
		// script defines them once, before the steps run, so every step's
		// subshell has them.
		if defines {
			definitions = append(definitions, definition{comment: comment, body: statements})

			continue
		}

		optional := len(comment) > 0 && strings.HasPrefix(strings.TrimSpace(comment[0]), optionalMark)

		// A command that reads a variable an earlier command assigned runs in
		// that command's step, chained after it: a step runs in a subshell of
		// its own, so a variable it set reaches no later step.
		// So does a command that only assigns variables, which computes them
		// from what the step before it wrote: chained to that step, it runs
		// only when the step succeeded.
		carried, ok := carriedFrom(steps, command)
		if !ok && len(steps) > 0 && assignsOnly(statements) {
			carried, ok = len(steps)-1, true
		}

		if ok {
			if carried != len(steps)-1 {
				return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q that reads a variable %s assigned, which is not the step just before it: the steps would run out of the guide's order\n%s",
					inventoryguide.File, heading, steps[carried].name, command)
			}

			if optional != steps[carried].optional {
				return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q that reads a variable %s assigned, and only one of the two is optional\n%s",
					inventoryguide.File, heading, steps[carried].name, command)
			}

			statements[0].comment = comment
			steps[carried].body = append(steps[carried].body, statements...)

			continue
		}

		first := len(steps)

		for i, st := range statements {
			if i == 0 || st.firstWord() == cli {
				steps = append(steps, step{number: len(steps) + 1, optional: optional})
			}

			steps[len(steps)-1].body = append(steps[len(steps)-1].body, st)
		}

		if len(comment) > 0 {
			steps[first].comment = comment
		}

		for i := first; i < len(steps); i++ {
			name, err := stepName(steps[i])
			if err != nil {
				return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q %w\n%s",
					inventoryguide.File, heading, err, command)
			}

			steps[i].name = name
		}
	}

	if err := checkLoopSubshells(steps); err != nil {
		return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q %w", inventoryguide.File, heading, err)
	}

	if err := checkNestedLoops(steps, definitions); err != nil {
		return nil, nil, fmt.Errorf("the inventory guide %s holds a command under %q %w", inventoryguide.File, heading, err)
	}

	return steps, definitions, nil
}

// carriedFrom returns the index of the latest step that assigns, at its top
// level, a variable the command reads and does not assign itself: the step the
// command has to run in.
func carriedFrom(steps []step, command string) (int, bool) {
	for i := len(steps) - 1; i >= 0; i-- {
		for _, st := range steps[i].body {
			name, _, found := strings.Cut(st.firstWord(), "=")
			if !found || !isAssignment(st.firstWord()) {
				continue
			}

			if readsVariable(command, name) && !assignsVariable(command, name) {
				return i, true
			}
		}
	}

	return 0, false
}

// readsVariable reports whether text expands the variable name: $name or
// ${name, not followed by another character of a name.
func readsVariable(text, name string) bool {
	for _, prefix := range []string{"$", "${"} {
		rest := text

		for {
			at := strings.Index(rest, prefix+name)
			if at < 0 {
				break
			}

			rest = rest[at+len(prefix)+len(name):]
			if rest == "" || !isNameByte(rest[0]) {
				return true
			}
		}
	}

	return false
}

// assignsVariable reports whether text assigns the variable name: name= at the
// start of a word.
func assignsVariable(text, name string) bool {
	rest := text
	offset := 0

	for {
		at := strings.Index(rest, name+"=")
		if at < 0 {
			return false
		}

		if start := offset + at; start == 0 || strings.ContainsRune(" \t\n;&|(", rune(text[start-1])) {
			return true
		}

		rest = rest[at+1:]
		offset += at + 1
	}
}

// isNameByte reports whether c can continue a shell variable's name.
func isNameByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// assignsOnly reports whether every statement is one variable assignment and
// nothing else: name=value, its value one shell word.
func assignsOnly(statements []statement) bool {
	for _, st := range statements {
		text := strings.Join(st.lines, "\n")

		name, value, found := strings.Cut(text, "=")
		if !found || !isAssignment(name+"=") || strings.ContainsAny(name, " \t\n") || !oneWord(value) {
			return false
		}
	}

	return true
}

// oneWord reports whether text is one shell word: no white space outside its
// quotes and its $( ) substitutions, each of which opens a quoting context of
// its own.
func oneWord(text string) bool {
	// stack holds the open contexts, innermost last: ' and " quotes, $( and (.
	var stack []byte

	top := func() byte {
		if len(stack) == 0 {
			return 0
		}

		return stack[len(stack)-1]
	}

	for i := 0; i < len(text); i++ {
		c := text[i]

		switch top() {
		case '\'':
			if c == '\'' {
				stack = stack[:len(stack)-1]
			}

			continue
		case '"':
			switch {
			case c == '\\':
				i++
			case c == '"':
				stack = stack[:len(stack)-1]
			case c == '$' && i+1 < len(text) && text[i+1] == '(':
				stack = append(stack, '$')
				i++
			}

			continue
		}

		switch {
		case c == '\\':
			i++
		case c == '\'' || c == '"':
			stack = append(stack, c)
		case c == '$' && i+1 < len(text) && text[i+1] == '(':
			stack = append(stack, '$')
			i++
		case c == '(' && len(stack) > 0:
			stack = append(stack, '(')
		case c == ')' && len(stack) > 0:
			stack = stack[:len(stack)-1]
		case (c == ' ' || c == '\t' || c == '\n') && len(stack) == 0:
			return false
		}
	}

	return len(stack) == 0
}

// writeDefinitions writes the guide's helper functions as the guide writes
// them, each command after a blank line and its comment.
func writeDefinitions(b *bytes.Buffer, definitions []definition) {
	for _, d := range definitions {
		b.WriteString("\n")

		for _, line := range d.comment {
			b.WriteString(strings.TrimSpace(line) + "\n")
		}

		for _, st := range d.body {
			for _, line := range st.lines {
				b.WriteString(line + "\n")
			}
		}
	}
}

// stepName returns the name a step is reported by: its comment's first line, or
// the first file under $out its statements name.
func stepName(s step) (string, error) {
	if len(s.comment) > 0 {
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s.comment[0]), "#")), nil
	}

	const marker = `"$out/`

	for _, st := range s.body {
		for _, line := range st.lines {
			at := strings.Index(line, marker)
			if at < 0 {
				continue
			}

			rest := line[at+len(marker):]
			if end := strings.IndexByte(rest, '"'); end > 0 {
				return rest[:end], nil
			}
		}
	}

	return "", fmt.Errorf(`whose step has no comment and names no file under "$out/", so it has no name to be reported by`)
}

// commentText returns a comment's lines as one line of text, without their #s.
func commentText(comment []string) string {
	words := make([]string, 0, len(comment))

	for _, line := range comment {
		words = append(words, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#")))
	}

	return strings.Join(words, " ")
}

// loopWords open a loop in command position.
var loopWords = []string{"for", "while", "until"}

// isLoop reports whether the statement is a loop: its first word opens one.
func (s statement) isLoop() bool {
	return slices.Contains(loopWords, s.firstWord())
}

// loopSubshellComment is the comment, three lines, written above a loop the generator runs in a
// subshell of its own. The subshell ends with a `:` line before its ), so its
// status is 0 and cannot end the step: a loop that ends by its own condition
// after a failing last call would otherwise leave the subshell non-zero at the
// step's own level, where bash 5's ERR trap ends the step (S2, ADR 0056).
const loopSubshellComment = `# In a subshell of its own, so a failed call in the loop marks the step and the
# loop goes on (run_step). Its closing : keeps the loop's status from ending the
# step.`

// inAssignment is what markStatement writes after the $( of a substitution a
// variable is assigned.
const inAssignment = "in_assignment; "

// insertion is a text markStatement writes at an offset of a line.
type insertion struct {
	at   int
	text string
}

// markStatement returns a statement's lines with every command substitution an
// assignment in command position assigns as its whole value, name=$( or
// name="$( as a command's first word (a statement's, or after if, !, then, do,
// ;, |, && or a line break inside a compound command), opened with
// in_assignment, the template's, so run_step's ERR trap ignores a failure
// inside it and sees only the assignment's own status: bash 3.2 runs the trap
// inside the substitution even where the guide handles the assignment, bash 5
// does not (issue #848). It reads the statement's quotes as the splitter does,
// so a substitution an argument holds (echo a=$(...), which the trap marks at
// the step's level) and text inside single quotes, the CLI's own, are left as
// the guide writes them. collectCommands has refused what scanStatement cannot
// read, so a statement it cannot read is returned as it is.
//
// With a wrapper, it also writes the wrapper's name in front of every call of
// its CLI in command position but the bare ones (issue #871).
// Both take their offsets from the lines as the guide writes them, and are
// written from each line's end back, so the earlier offsets still hold; where
// both fall on one offset, as in name=$(gcloud ...), in_assignment comes
// first, so it still opens the substitution.
func markStatement(lines []string, w *callWrapper) []string {
	cli := ""
	if w != nil {
		cli = w.cli
	}

	found, err := scanStatementCalls(lines, cli)
	if err != nil {
		return lines
	}

	marked := slices.Clone(lines)

	for i := range marked {
		var inserts []insertion

		// Appended before the marks, so at one offset the wrapper is written
		// first and in_assignment then lands in front of it.
		if w != nil {
			for _, at := range found.calls[i] {
				rest := lines[i][at+len(w.cli):]
				if w.isBare(rest) {
					continue
				}

				// wrapCalls refused a call whose group names no API, so
				// every wrapped call has its service here.
				if service, ok := w.service(rest); ok {
					inserts = append(inserts, insertion{at: at, text: w.name + " " + service + " "})
				}
			}
		}

		for _, at := range found.marks[i] {
			inserts = append(inserts, insertion{at: at, text: inAssignment})
		}

		// From the last offset back; a stable sort keeps the order above at
		// one offset.
		slices.SortStableFunc(inserts, func(a, b insertion) int { return b.at - a.at })

		line := marked[i]
		for _, in := range inserts {
			line = line[:in.at] + in.text + line[in.at:]
		}

		marked[i] = line
	}

	return marked
}

// isBare reports whether the text after a call's CLI word starts one of the
// calls the wrapper leaves bare. It reads that one line only: a bare call
// whose command path a \ continuation splits across lines is not seen as
// bare, and gets wrapped. test/site's TestInventoryScriptGCPWrapsEveryStepCall
// guards it, since it wants exactly the Cloud Asset listing left bare.
func (w *callWrapper) isBare(rest string) bool {
	rest = strings.TrimLeft(rest, " \t")

	for _, call := range w.bare {
		if rest == call || strings.HasPrefix(rest, call+" ") || strings.HasPrefix(rest, call+"\t") {
			return true
		}
	}

	return false
}

// commandGroup returns the call's command group: the first word of the text
// after a call's CLI word, on that line alone, or "" when the line ends there.
// A group a \ continuation moves to the next line reads as "\" or "", which
// names no API.
func commandGroup(rest string) string {
	rest = strings.TrimLeft(rest, " \t")
	if end := strings.IndexAny(rest, " \t"); end >= 0 {
		return rest[:end]
	}

	return rest
}

// service returns the service name of the API a call needs, from its command
// group (commandGroup of the text after its CLI word), and whether the
// wrapper names one for that group.
func (w *callWrapper) service(rest string) (string, bool) {
	service, ok := w.services[commandGroup(rest)]

	return service, ok
}

// checkScans refuses a command's statements that scanStatement finds a shape
// in the generator does not run: a command substitution assigned through a
// declaration builtin, whose own status hides the substitution's.
func checkScans(statements []statement) error {
	for _, st := range statements {
		found, err := scanStatement(st.lines)
		if err != nil {
			return err
		}

		if found.declared != "" {
			return fmt.Errorf("that assigns a command substitution through %[1]s: %[1]s's own status is not the substitution's, so a failure inside it would go unmarked; write name=$(...) as an assignment of its own", found.declared)
		}
	}

	return nil
}

// nestedLoopReason is why the generator refuses a loop that runs at the step's
// own level, after where it stands.
const nestedLoopReason = "so run_step's ERR trap ends the step at its first failing iteration instead of marking it and going on; give the loop a statement of its own, or a pipeline's"

// checkNestedLoops refuses a step's loop, or one in the guide's helper
// functions, that is neither its statement's first word nor a pipeline element
// nor inside a subshell, such as one inside an if, a { } group, a case or a
// function: it runs at the step's own level, where the first failed call ends
// the step, so the rule that every loop goes on would not hold for it.
func checkNestedLoops(steps []step, definitions []definition) error {
	for _, s := range steps {
		for _, st := range s.body {
			found, err := scanStatement(st.lines)
			if err != nil {
				return err
			}

			if found.nestedLoop != "" {
				return fmt.Errorf("the step %q holds a loop %s: it runs at the step's own level, %s", s.name, found.nestedLoop, nestedLoopReason)
			}
		}
	}

	for _, d := range definitions {
		for _, st := range d.body {
			found, err := scanStatement(st.lines)
			if err != nil {
				return err
			}

			if found.nestedLoop != "" {
				return fmt.Errorf("that defines a function holding a loop %s: it runs at the level of the step that calls the function, %s", found.nestedLoop, nestedLoopReason)
			}
		}
	}

	return nil
}

// isName reports whether text is a shell variable's name.
func isName(text string) bool {
	if text == "" || text[0] >= '0' && text[0] <= '9' {
		return false
	}

	for i := range len(text) {
		if !isNameByte(text[i]) {
			return false
		}
	}

	return true
}

// loopAssigns returns the names of the variables a loop's text assigns: name=
// at the start of a word, a for's variable and read's names.
func loopAssigns(text string) []string {
	var names []string

	spacer := strings.NewReplacer(";", " ; ", "|", " | ", "(", " ( ", ")", " ) ")

	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(spacer.Replace(line))

		for i, field := range fields {
			switch {
			case field == "for" && i+2 < len(fields) && fields[i+2] == "in":
				names = append(names, fields[i+1])
			case field == "read":
				for _, name := range fields[i+1:] {
					if strings.HasPrefix(name, "-") {
						continue
					}

					if !isName(name) {
						break
					}

					names = append(names, name)
				}
			default:
				if name, _, found := strings.Cut(field, "="); found && isName(name) {
					names = append(names, name)
				}
			}
		}
	}

	return names
}

// checkLoopSubshells refuses a step whose statement reads a variable that a
// loop before it assigns: the loop runs in a subshell of its own, so the value
// would never reach the statement.
func checkLoopSubshells(steps []step) error {
	for _, s := range steps {
		for i, st := range s.body {
			if !st.isLoop() {
				continue
			}

			for _, name := range loopAssigns(strings.Join(st.lines, "\n")) {
				for _, later := range s.body[i+1:] {
					if readsVariable(strings.Join(later.lines, "\n"), name) {
						return fmt.Errorf("the step %q reads $%s after a loop that assigns it: the script runs the loop in a subshell of its own, so the value would not reach it; give the read a command of its own that sets the variable again, or keep it inside the loop", s.name, name)
					}
				}
			}
		}
	}

	return nil
}

// writeStepFunctions writes each step's function: its comment, the guide's own
// or the name it is reported by, then its statements, verbatim, one after the
// other: run_step's ERR trap ends the step at its first failed statement, so a
// statement runs only when the ones before it succeeded. They are not chained
// with &&, since bash runs no ERR trap for a command inside an element of a &&
// chain but its last, so a failure in a loop there went unmarked (issue #848).
// Two changes only: a loop that stands as a statement runs in a subshell of its
// own whose status is ignored (`( ... ) || :`), so a failed call in it marks
// the step and the loop and the step go on, as a pipeline's loop does, and
// every command substitution an assignment in command position assigns opens
// with in_assignment. A step with a wrapper also gets the wrapper's name in
// front of each CLI call in command position (markStatement).
func writeStepFunctions(b *bytes.Buffer, steps []step) {
	for _, s := range steps {
		b.WriteString("\n")

		if len(s.comment) > 0 {
			for _, line := range s.comment {
				b.WriteString(strings.TrimSpace(line) + "\n")
			}
		} else {
			fmt.Fprintf(b, "# Writes %s.\n", s.name)
		}

		if s.quotesBacktick() {
			b.WriteString(backtickDirective + "\n")
		}

		fmt.Fprintf(b, "%s() {\n", s.function())

		for _, st := range s.body {
			for _, line := range st.comment {
				b.WriteString(strings.TrimSpace(line) + "\n")
			}

			if st.isLoop() {
				b.WriteString(loopSubshellComment + "\n(\n")
			}

			for _, line := range markStatement(st.lines, s.wrapper) {
				b.WriteString(line + "\n")
			}

			// The : ends the subshell with status 0: under bash 5 a loop whose
			// last call failed would otherwise fail the subshell at the step's
			// level, and the trap would end the step before its later
			// statements. Not `( ... ) || :`: bash runs no ERR trap inside a
			// command on the left of ||, a subshell's included, so no failed
			// call in the loop would be marked.
			if st.isLoop() {
				b.WriteString(":\n)\n")
			}
		}

		b.WriteString("}\n")
	}
}

// writeStepCalls writes the calls of the steps for one region, each as
// `run_step step_<n> <name>`, the optional ones only with --with-optional,
// indented for the region loop they stand in. run_step, the template's, runs
// the step with pipefail and fail-fast and reports a failure or a warning.
func writeStepCalls(b *bytes.Buffer, steps []step) {
	for _, s := range steps {
		indent := "  "

		if s.optional {
			b.WriteString("  if [ \"$with_optional\" = 1 ]; then\n")

			indent = "    "
		}

		fmt.Fprintf(b, "%srun_step %s %s\n", indent, s.function(), shellQuote(s.name))

		if s.optional {
			b.WriteString("  fi\n")
		}
	}
}

// writeSkippedOptional writes the lines that name, before the collect starts,
// each optional step a run without --with-optional skips and what it then
// lacks, in the guide's own comment.
func writeSkippedOptional(b *bytes.Buffer, steps []step) {
	for _, s := range steps {
		if s.optional && len(s.comment) > 0 {
			fmt.Fprintf(b, "  step_skipped %s\n", shellQuote(commentText(s.comment)))
		}
	}
}

// shellQuote returns text as one single-quoted shell word.
func shellQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// embedProgram returns the program as the body of the quoted heredoc that
// embeds it, byte for byte: it refuses a program holding the delimiter's line,
// which would end the heredoc early, and one that does not end with a line
// break, which the heredoc would add.
func embedProgram(path string, program []byte) (string, error) {
	text := string(program)

	if !strings.HasSuffix(text, "\n") {
		return "", fmt.Errorf("the jq program %s does not end with a line break: the heredoc that embeds it would add one", path)
	}

	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if line == jqProgramDelimiter {
			return "", fmt.Errorf("the jq program %s holds the line %s, on line %d, the delimiter of the quoted heredoc that embeds it (PRD #828 decision 2): rename the line",
				path, jqProgramDelimiter, i+1)
		}
	}

	return text, nil
}

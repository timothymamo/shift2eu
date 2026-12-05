package main

import (
	"errors"
	"slices"
	"strings"
)

// This file splits one command of the guide, the text a visitor copies at once,
// into its top-level shell statements: the units a step runs one after the
// other, never chained with &&, where run_step's ERR trap ends the step at its
// first failed statement, while a loop that stands as a statement runs in a
// subshell whose status is ignored, so a failed call in it marks the step and the
// loop and the step go on (PRD #828 decision 3, ADR 0056). scanStatement reads a
// statement a second time for what the generator writes and refuses: the
// assignments in command position whose substitution opens with in_assignment, a
// substitution assigned through a declaration builtin, and a loop that would run
// at the step's own level. It reads only as much shell as the guide writes: quotes,
// backslash escapes and continuations, ${...} and $(...), a $(...) inside double
// quotes too, subshells, { } groups, a function's definition (name() { ...; }),
// the compound commands (if, while, until, for, case, with a case's patterns,
// their ) and ;;) and comments. A statement ends at a line break outside every
// quote and every nesting, unless the line goes on with a trailing \, | , && or
// ||. What it cannot read safely (a here document, a backtick substitution, two
// statements on one line, a command run in the background with a single &, a
// comment at a statement's end) it refuses, so a guide change the generator cannot chain fails
// the generation instead of shipping a script that runs something else.

// The shell words that open and close a compound command, read in command
// position only.
var (
	compoundOpeners = []string{"if", "while", "until", "for", "case", "select"}
	compoundClosers = []string{"fi", "done", "esac"}
	// commandStarters keep the next word in command position.
	commandStarters = []string{"then", "do", "else", "elif", "!", "time"}
)

// quotedSubstitution is the kind of a $( opened inside double quotes, whose )
// returns to them.
const quotedSubstitution = `"$(`

// errUnsupported marks guide text the splitter does not read.
var errUnsupported = errors.New("unsupported shell")

// statement is one top-level shell statement: its lines, as the guide writes
// them.
type statement struct {
	lines []string
	// comment is the guide's comment of a command carried into an earlier
	// command's step, written before its first statement.
	comment []string
}

// firstWord returns the statement's first word: the first field of its first
// line.
func (s statement) firstWord() string {
	fields := strings.Fields(s.lines[0])
	if len(fields) == 0 {
		return ""
	}

	return fields[0]
}

// splitter holds the shell state that carries over from one line of a command to
// the next.
type splitter struct {
	inSingle, inDouble bool
	// nesting counts the open compound commands, { } groups, subshells and
	// $(...) substitutions; frames holds them, innermost last.
	nesting int
	frames  []frame
	// commandPosition is whether the next word starts a command.
	commandPosition bool
	word            strings.Builder
	// wordAtCommand is whether the word being read started in command position.
	wordAtCommand bool
	// scan, when set, collects what scanStatement reads; the next fields serve
	// it. line is the index of the line being read.
	scan *scan
	line int
	// atStart is whether no word of the statement was read yet, and afterPipe
	// whether the last thing read was a pipeline's single |.
	atStart, afterPipe bool
	// declarer is the declaration builtin (local, export, ...) the current
	// command starts with, or empty.
	declarer string
	// function is the name of a function whose name() was just read: the {
	// that follows opens its body.
	function string
	// cli, when set, is the source's CLI, whose words scanStatementCalls notes;
	// pos is the index of the character being read and wordStart that of the
	// word being read's first character.
	cli            string
	pos, wordStart int
}

// frame is one open nesting: the word or character that opened it and, for a
// case, whether its in was read and whether a pattern is being read, where a )
// ends the pattern instead of a subshell and ;; starts the next one. function
// names the function a { } group is the body of.
type frame struct {
	kind             string
	sawIn, inPattern bool
	function         string
}

// declarers are the builtins whose own status, not the substitution's, is an
// assignment's status when they assign a command substitution.
var declarers = []string{"local", "export", "declare", "readonly", "typeset"}

// scan is what scanStatement reads in one statement.
type scan struct {
	// marks holds, per line index, the byte offsets just after the $( of each
	// substitution an assignment in command position assigns.
	marks map[int][]int
	// declared is the first declaration builtin that assigns a command
	// substitution, or empty.
	declared string
	// nestedLoop says where the first loop that is neither its statement's
	// first word nor a pipeline element, nor inside a subshell, stands, or is
	// empty.
	nestedLoop string
	// calls holds, per line index, the byte offsets of each word that is the
	// source's CLI in command position (a statement's first word, after then,
	// do, else, ;, |, && or a line break inside a compound command, or a
	// substitution's first): the calls a wrapper goes in front of. Only
	// scanStatementCalls fills it.
	calls map[int][]int
	// cliArgument is whether the CLI's word stands outside command position,
	// as the program xargs runs: a call no wrapper in front of it could cover.
	cliArgument bool
}

// scanStatement reads a statement's lines, which splitStatements took as one
// statement, for what the generator writes and refuses (the scan's fields).
func scanStatement(lines []string) (scan, error) {
	return scanStatementCalls(lines, "")
}

// scanStatementCalls reads a statement's lines as scanStatement does, and when
// cli is set also notes where the source's CLI stands: its calls in command
// position and whether it stands anywhere else.
func scanStatementCalls(lines []string, cli string) (scan, error) {
	found := scan{marks: map[int][]int{}, calls: map[int][]int{}}
	s := splitter{commandPosition: true, atStart: true, scan: &found, cli: cli}

	for i, line := range lines {
		s.line = i

		if _, err := s.readLine(line); err != nil {
			return scan{}, err
		}
	}

	return found, nil
}

// loopContext returns where a loop word read in command position stands, when
// it would run at the step's own level: inside an if, a { } group, a case or a
// function, or after something else at the statement's top level. It returns
// "" for a loop that runs in a subshell: its statement's first word, which the
// generator wraps, a pipeline element, or a loop inside a subshell, a
// substitution or another loop.
func (s *splitter) loopContext() string {
	if s.afterPipe {
		return ""
	}

	for _, f := range s.frames {
		switch f.kind {
		case "(", "$(", quotedSubstitution, "for", "while", "until":
			return ""
		}
	}

	if len(s.frames) == 0 {
		if s.atStart {
			return ""
		}

		return "that is neither its statement's first word nor a pipeline element"
	}

	top := s.frames[len(s.frames)-1]

	switch {
	case top.function != "":
		return "inside the function " + top.function
	case top.kind == "{":
		return "inside a { } group"
	case top.kind == "if":
		return "inside an if"
	default:
		return "inside a " + top.kind
	}
}

// noteAssignment notes, while scanning, the $( at i of a command substitution
// that the word being read assigns as its whole value, name=$( or name="$(: in
// command position its offset after the $(, after a declaration builtin the
// builtin. An arithmetic $(( is no substitution.
func (s *splitter) noteAssignment(line string, i int) {
	if s.scan == nil || strings.HasPrefix(line[i:], "$((") {
		return
	}

	name, value, found := strings.Cut(s.word.String(), "=")
	if !found || !isName(name) || value != "$" && value != `"` {
		return
	}

	switch {
	case s.wordAtCommand:
		s.scan.marks[s.line] = append(s.scan.marks[s.line], i+2)
	case s.declarer != "" && s.scan.declared == "":
		s.scan.declared = s.declarer
	}
}

// open opens a nesting of the given kind.
func (s *splitter) open(kind string) {
	s.nesting++
	s.frames = append(s.frames, frame{kind: kind})
}

// close closes the innermost nesting.
func (s *splitter) close() {
	s.nesting--

	if len(s.frames) > 0 {
		s.frames = s.frames[:len(s.frames)-1]
	}
}

// top returns the innermost open nesting, or nil.
func (s *splitter) top() *frame {
	if len(s.frames) == 0 {
		return nil
	}

	return &s.frames[len(s.frames)-1]
}

// splitStatements splits a command's code lines (its leading comment lines
// already taken off) into its top-level statements.
func splitStatements(code []string) ([]statement, error) {
	var (
		statements []statement
		current    []string
		state      = splitter{commandPosition: true}
	)

	for _, line := range code {
		comment, err := state.readLine(line)
		if err != nil {
			return nil, err
		}

		current = append(current, line)

		if state.inSingle || state.inDouble || state.nesting > 0 || continues(line) {
			if comment && !state.inSingle && !state.inDouble && state.nesting == 0 {
				return nil, errors.Join(errUnsupported, errors.New("a comment ends a line the next one continues"))
			}

			continue
		}

		if comment {
			if hasCode(current) {
				return nil, errors.Join(errUnsupported, errors.New("a comment inside or after a statement: the guide's comments open a command"))
			}

			continue
		}

		if strings.TrimSpace(line) == "" && !hasCode(current) {
			current = nil

			continue
		}

		statements = append(statements, statement{lines: current})
		current = nil
		state.commandPosition = true
	}

	if state.inSingle || state.inDouble || state.nesting != 0 || len(current) > 0 && hasCode(current) {
		return nil, errors.Join(errUnsupported, errors.New("a statement is left open at the command's end"))
	}

	return statements, nil
}

// hasCode reports whether any of the lines holds more than a comment or white
// space.
func hasCode(lines []string) bool {
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			return true
		}
	}

	return false
}

// continues reports whether a line goes on with the next one: it ends with a
// backslash, a pipe, && or ||.
func continues(line string) bool {
	trimmed := strings.TrimRight(line, " \t")

	return strings.HasSuffix(trimmed, "\\") || strings.HasSuffix(trimmed, "|") || strings.HasSuffix(trimmed, "&&")
}

// readLine reads one line into the splitter's state and reports whether the line
// ends in a comment read outside every quote.
func (s *splitter) readLine(line string) (comment bool, err error) {
	for i := 0; i < len(line) && !comment; i++ {
		c := line[i]
		s.pos = i

		switch {
		case s.inSingle:
			if c == '\'' {
				s.inSingle = false
			}
		case s.inDouble:
			switch c {
			case '\\':
				i++
			case '"':
				s.inDouble = false
			case '`':
				return false, errors.Join(errUnsupported, errors.New("a backtick substitution"))
			case '$':
				i, err = s.dollar(line, i)
				if err != nil {
					return false, err
				}
			}
		default:
			i, comment, err = s.unquoted(line, i)
			if err != nil {
				return false, err
			}
		}
	}

	// A line break ends the word being read and, inside a compound command or a
	// group, starts a command, unless a backslash continues the line.
	if !s.inSingle && !s.inDouble {
		s.endWord()

		if s.nesting > 0 && !strings.HasSuffix(strings.TrimRight(line, " \t"), "\\") {
			s.commandPosition = true
		}
	}

	return comment, nil
}

// unquoted reads the character at i outside every quote and returns the index
// of the last character it took, and whether the rest of the line is a comment.
func (s *splitter) unquoted(line string, i int) (int, bool, error) {
	c := line[i]

	switch c {
	case '\\':
		s.addWord(c)

		return i + 1, false, nil
	case '\'':
		s.addWord(c)
		s.inSingle = true
	case '"':
		s.addWord(c)
		s.inDouble = true
	case '`':
		return i, false, errors.Join(errUnsupported, errors.New("a backtick substitution"))
	case '$':
		s.addWord(c)

		next, err := s.dollar(line, i)

		return next, false, err
	case '#':
		if s.word.Len() == 0 {
			return i, true, nil
		}

		s.addWord(c)
	case ' ', '\t':
		s.endWord()
	case ';':
		s.endWord()

		s.afterPipe = false

		if s.nesting == 0 {
			return i, false, errors.Join(errUnsupported, errors.New("two statements on one line"))
		}

		// A case item's ;; ends its commands: the next item's pattern follows.
		if top := s.top(); top != nil && top.kind == "case" && strings.HasPrefix(line[i:], ";;") {
			top.inPattern = true
			i++
		}

		s.commandPosition = true
	case '|', '&':
		s.endWord()

		// A pipeline's single | makes what follows a pipeline element, which
		// runs in a subshell; || and && do not.
		s.afterPipe = c == '|' && !strings.HasPrefix(line[i:], "||") && (i == 0 || line[i-1] != '|')

		// The & of a redirection (2>&1, >&2, &>) starts no command.
		if c == '&' && (i > 0 && (line[i-1] == '>' || line[i-1] == '<') || strings.HasPrefix(line[i:], "&>")) {
			break
		}

		// A single & runs what comes before it in the background: its failure
		// would reach no step's status.
		if c == '&' && !strings.HasPrefix(line[i:], "&&") && (i == 0 || line[i-1] != '&') {
			return i, false, errors.Join(errUnsupported, errors.New("a command run in the background with a single &"))
		}

		s.commandPosition = true
	case '<':
		s.endWord()

		if strings.HasPrefix(line[i:], "<<") {
			return i, false, errors.Join(errUnsupported, errors.New("a here document"))
		}
	case '>':
		s.endWord()
	case '(':
		// name() defines a function: its () opens nothing, and the { that
		// follows opens its body as a group.
		if s.word.Len() > 0 && s.wordAtCommand && strings.HasPrefix(line[i:], "()") {
			name := s.word.String()
			s.endWord()
			s.function = name
			s.commandPosition = true

			return i + 1, false, nil
		}

		s.endWord()

		// A case pattern's optional opening parenthesis opens nothing.
		if top := s.top(); top != nil && top.kind == "case" && top.inPattern {
			break
		}

		s.open("(")
		s.commandPosition = true
	case ')':
		s.endWord()

		// A case pattern's ) ends the pattern: the item's commands follow.
		if top := s.top(); top != nil && top.kind == "case" && top.inPattern {
			top.inPattern = false
			s.commandPosition = true

			break
		}

		closesQuoted := false
		if top := s.top(); top != nil && top.kind == quotedSubstitution {
			closesQuoted = true
		}

		s.close()

		if s.nesting < 0 {
			return i, false, errors.Join(errUnsupported, errors.New("a ) with no ( before it"))
		}

		s.commandPosition = false

		// The ) of a $( opened inside double quotes returns to them.
		if closesQuoted {
			s.inDouble = true
		}
	default:
		s.addWord(c)
	}

	return i, false, nil
}

// dollar reads a $ at i: ${...} to its closing brace, $(...) as one more level
// of nesting, anything else as part of the word. It returns the index of the
// last character it took.
func (s *splitter) dollar(line string, i int) (int, error) {
	if i+1 >= len(line) {
		return i, nil
	}

	switch line[i+1] {
	case '{':
		quoted := false

		for j := i + 2; j < len(line); j++ {
			switch {
			case line[j] == '"':
				quoted = !quoted
			case line[j] == '}' && !quoted:
				s.word.WriteString(line[i+1 : j+1])

				return j, nil
			}
		}

		return i, errors.Join(errUnsupported, errors.New("a ${ left open at the line's end"))
	case '(':
		s.noteAssignment(line, i)
		s.word.WriteByte('(')

		// A $( inside double quotes starts a quoting context of its own, which
		// its ) ends: the double quotes go on after it.
		if s.inDouble {
			s.inDouble = false
			s.open(quotedSubstitution)
		} else {
			s.open("$(")
		}

		s.endWord()
		s.commandPosition = true

		return i + 1, nil
	}

	return i, nil
}

// addWord adds a character to the word being read, noting whether the word
// started in command position.
func (s *splitter) addWord(c byte) {
	if s.word.Len() == 0 {
		s.wordAtCommand = s.commandPosition
		s.wordStart = s.pos
	}

	s.word.WriteByte(c)
}

// isAssignment reports whether a word is a variable assignment, name=value: an
// = with no quote or $ before it.
func isAssignment(word string) bool {
	name, _, found := strings.Cut(word, "=")

	return found && name != "" && !strings.ContainsAny(name, "\"'$")
}

// endWord ends the word being read: a compound command's opening or closing word,
// or a { } group's brace, in command position changes the nesting.
func (s *splitter) endWord() {
	if s.word.Len() == 0 {
		return
	}

	word := s.word.String()
	s.word.Reset()

	if s.scan != nil && s.wordAtCommand && slices.Contains(loopWords, word) && s.scan.nestedLoop == "" {
		s.scan.nestedLoop = s.loopContext()
	}

	if s.scan != nil && s.cli != "" && word == s.cli {
		if s.wordAtCommand {
			s.scan.calls[s.line] = append(s.scan.calls[s.line], s.wordStart)
		} else {
			s.scan.cliArgument = true
		}
	}

	function := s.function
	s.atStart, s.afterPipe, s.function = false, false, ""

	// A case's in starts its first pattern.
	if top := s.top(); top != nil && top.kind == "case" && !top.sawIn && word == "in" {
		top.sawIn = true
		top.inPattern = true
		s.commandPosition = true

		return
	}

	if !s.wordAtCommand {
		return
	}

	switch {
	case slices.Contains(compoundOpeners, word), word == "{":
		s.open(word)
		s.commandPosition = true
		s.declarer = ""

		// The { after name() opens the function's body.
		if word == "{" {
			s.top().function = function
		}
		// The words up to a case's in are its subject, in no command position.
		if word == "case" {
			s.commandPosition = false
		}
	case slices.Contains(compoundClosers, word), word == "}":
		s.close()
		s.commandPosition = false
	case slices.Contains(commandStarters, word):
		s.commandPosition = true
		s.declarer = ""
	case isAssignment(word):
		// An assignment before a command leaves the next word in command
		// position.
		s.commandPosition = true
	default:
		s.commandPosition = false
		s.declarer = ""

		if slices.Contains(declarers, word) {
			s.declarer = word
		}
	}
}

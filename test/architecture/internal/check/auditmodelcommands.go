package check

import (
	"slices"
	"strconv"
	"strings"
)

// The model job's command allow list (issue #1071 rounds 3 to 5, ADR 0040).
// The model job's steps before the hardening step run while the runner's user
// can still sudo; all twelve and the hardening step are pinned line by line
// (round 5). Seven of them (Download the Go modules, Read the Claude Code pin,
// Install the pinned tools, Load the AppArmor profile for bubblewrap, Check
// the GNU coreutils, List the run's artifacts and download the checks'
// ciphertext, and Copy the checkout into the audit directory) are also held
// to the command words below, the second layer behind their pins; the other
// five (auditModelPinnedSteps) are left to their pins alone. The lists hold
// what those steps run today, in the shipped workflow and in the check's
// accepted fixture, and nothing more: a step that needs another command adds
// it here, in review.
var (
	// auditModelCommands are the command words the seven steps may run, by
	// name or by path exactly as written. No shell, interpreter or wrapper
	// that runs its argument as a command (eval, source, ., exec, command,
	// builtin, trap, env, timeout, nice, xargs, find, sh, bash, python3, ...)
	// is on it, nor git, which runs only in the pinned fetch step. sudo and
	// grep are on it by path alone. cat is no step's: the background rule's
	// accepted |& pipe reads into it. go, tar, gh, curl and printf have their
	// arguments held too (auditModelArgCommands).
	auditModelCommands = []string{
		"set", "echo", "printf", "exit", "true", "test", "[",
		"go", "curl", "sha256sum", "mkdir", "tar", "jq", "gh", "unzip", "ls", "cat",
		"/usr/bin/sha256sum", "/usr/bin/cut", "/usr/bin/grep",
		"/usr/bin/id", "/usr/bin/cp", "/usr/bin/chmod",
		"/srv/audit/tools/auditpublish", ".github/scripts/install-claude-code.sh",
	}
	// auditModelSudoLines are the only lines that may run sudo in the seven
	// steps, each whole and verbatim and each only in its own step: the pinned
	// packages' install, the bubblewrap AppArmor profile's load and the audit
	// checkout directory's creation. sudo with other arguments could install a
	// setuid program or a sudoers file that outlives the sudo rule's removal.
	auditModelSudoLines = []struct{ step, line string }{
		{step: "Install the pinned tools", line: `/usr/bin/sudo /usr/bin/dpkg -i "${dl}/bubblewrap.deb" "${dl}/socat.deb"`},
		{step: "Load the AppArmor profile for bubblewrap", line: `/usr/bin/sudo /usr/sbin/apparmor_parser -r .github/security-audit/bwrap.apparmor`},
		{step: "Copy the checkout into the audit directory", line: `/usr/bin/sudo /usr/bin/install -d -o "$(/usr/bin/id -u)" -g "$(/usr/bin/id -g)" -m 0755 /srv/audit/checkout`},
	}
	// auditModelPinnedSteps are the model job's pre-hardening steps the allow
	// list leaves to their line-by-line pins alone; the seven others are
	// pinned too, and read by the allow list as well.
	auditModelPinnedSteps = []string{
		auditFetchStep,
		auditWrapperStep,
		"Decrypt the checks' results into the audit directory",
		auditImmutableStep,
		"Record the upload action's digests",
	}
)

// auditCoreutilsStep is the one step whose command word may hold a $: it
// runs each GNU coreutil by "/usr/bin/${tool}" --version, only between the
// one for header (auditCoreutilsLoop) and its done, which nothing else in the
// step sets.
const (
	auditCoreutilsStep = "Check the GNU coreutils"
	auditCoreutilsWord = `"/usr/bin/${tool}"`
	// auditCoreutilsLoop is the one for header the coreutils step may have.
	auditCoreutilsLoop = "for tool in base64 cat cut head od sha256sum sort tail tr uniq wc; do"
	// auditModelSudo is the one word that runs sudo: its absolute path.
	auditModelSudo = "/usr/bin/sudo"
)

var (
	// auditToolName finds the loop variable's name in a line.
	auditToolName = mustCompile(`(^|[^A-Za-z0-9_])tool([^A-Za-z0-9_]|$)`)
	// auditArithmeticTests are the [[ ]] operators that evaluate their
	// operands as arithmetic, where an array subscript runs a command.
	auditArithmeticTests = []string{"-eq", "-ne", "-lt", "-le", "-gt", "-ge"}
	// auditQuoteRemover drops every quote and backslash from a word, wherever
	// it stands, so -\v, -""v and -'v' read as the -v the shell runs (issue
	// #1071 round 6).
	auditQuoteRemover = strings.NewReplacer(`'`, "", `"`, "", `\`, "")
)

const auditAllowWhy = "want only the commands on the allow list of the model job's sudo-capable steps it reads behind their pins, since a command they run as root outlives the sudo rule's removal and reaches the model session (ADR 0040, issue #1071)"

// modelCommands holds the model job's sudo-capable steps outside
// auditModelPinnedSteps to the command allow list, the second layer behind
// their line-by-line pins (issue #1071 round 5): every run line before
// hardeningStart outside auditModelPinnedSteps. A renamed pinned step falls
// under the list too, failing closed. Each step's script is read whole, its
// \ continuations joined first as logicalLines joins them, and every command
// position of it is checked: after ;, &, &&, ||, |, |&, a newline, (, {, !,
// if, then, do, a case pattern's ), and inside $( ... ), backticks, ${ ... }
// and $(( ... )). Leading assignments and redirections, with their targets,
// are skipped. A command word that holds a quote, a backslash or a $ is
// refused, but for auditCoreutilsWord with --version alone inside
// auditCoreutilsStep's one loop. sudo runs only in a line that is its step's
// line of auditModelSudoLines, whole and verbatim. Arithmetic, which runs the
// commands an array subscript holds, is refused in the forms this scan reads:
// $(( )), (( )) in any parser state (for (( included), $[ ], let, the [[ ]]
// operators auditArithmeticTests and -v, -v as an argument of test and [, an
// assignment to an array element whatever its name's case, ${name: offsets,
// ${name[ subscripts and ${! indirection; so are a function definition, whose
// body would run under the name of a listed command, and the expansions that
// assign or require a name (${name:=, ${name=, ${name:?, ${name?). The
// arguments of go, tar, gh, curl and printf may not brace-expand or hold an
// unquoted expansion and are held to their own lists (auditModelArgCommands),
// and an assignment to an upper-case name to auditModelAssignments. The
// background rule (modelBackground) is a further layer. It fails closed for
// the constructs listed; it is no full shell parser, and a redirection or
// /usr/bin/cp could write a user-level config file a listed command reads
// later (go env, .gitconfig, .curlrc, gh's config), which it does not follow:
// the pins are what keep such a line out of these steps.
func (a *auditReader) modelCommands(modelRun map[int]bool, hardeningStart int) {
	pinned := map[int]bool{}

	for _, name := range auditModelPinnedSteps {
		for num := range a.modelStepLines(name) {
			pinned[num] = true
		}
	}

	coreutils := a.modelStepLines(auditCoreutilsStep)

	// sudoAt holds, by line, the one sudo line the step that line is in may
	// run.
	sudoAt := map[int]string{}

	for _, sudo := range auditModelSudoLines {
		for num := range a.modelStepLines(sudo.step) {
			sudoAt[num] = sudo.line
		}
	}

	var group []int

	flush := func() {
		if len(group) > 0 {
			a.modelScript(group, coreutils[group[0]], sudoAt)
		}

		group = nil
	}

	for num := 1; num < hardeningStart && num <= len(a.r.raw); num++ {
		if !modelRun[num] || pinned[num] {
			flush()

			continue
		}

		if len(group) > 0 && (group[len(group)-1] != num-1 || coreutils[num] != coreutils[group[0]]) {
			flush()
		}

		group = append(group, num)
	}

	flush()
}

// modelScript checks one step's script, the raw lines nums, against the
// allow list.
func (a *auditReader) modelScript(nums []int, coreutils bool, sudoAt map[int]string) {
	var (
		src    strings.Builder
		lineAt []int
		inLoop bool
	)

	toolLoop := map[int]bool{}

	for _, num := range nums {
		line := strings.TrimLeft(a.r.raw[num-1], " \t")

		if coreutils {
			trimmed := strings.TrimSpace(line)
			a.coreutilsTool(num, trimmed)

			switch {
			case trimmed == auditCoreutilsLoop:
				inLoop = true
			case inLoop && trimmed == "done":
				inLoop = false
			case inLoop:
				toolLoop[num] = true
			}
		}

		body, joined := strings.CutSuffix(line, `\`)
		src.WriteString(body)

		for range body {
			lineAt = append(lineAt, num)
		}

		if !joined {
			src.WriteByte('\n')

			lineAt = append(lineAt, num)
		}
	}

	s := &commandScan{src: src.String(), lineAt: lineAt, toolLoop: toolLoop, sudoAt: sudoAt, a: a, reported: map[string]bool{}}
	s.commands(0)
}

// coreutilsTool refuses a line of the coreutils step that names the loop
// variable tool anywhere but in the one for header and as ${tool}: a value set
// elsewhere (tool=, printf -v tool, ${tool:=...}) would make
// auditCoreutilsWord run another program.
func (a *auditReader) coreutilsTool(num int, trimmed string) {
	if strings.HasPrefix(trimmed, "#") || !auditToolName.MatchString(trimmed) {
		return
	}

	if strings.HasPrefix(trimmed, "for ") {
		if trimmed != auditCoreutilsLoop {
			a.r.fail("line %d: the step %q loops with %q, not %q, so the %s it runs is not on the allow list of the model job's sudo-capable steps: "+auditAllowWhy,
				num, auditCoreutilsStep, trimmed, auditCoreutilsLoop, auditCoreutilsWord)
		}

		return
	}

	rest := strings.ReplaceAll(trimmed, "${tool}", "")
	if auditToolName.MatchString(rest) {
		a.r.fail("line %d: the step %q sets or reads tool otherwise than as ${tool} (%q), so the %s it runs is not on the allow list of the model job's sudo-capable steps: "+auditAllowWhy,
			num, auditCoreutilsStep, trimmed, auditCoreutilsWord)
	}
}

// The token kinds commandScan reads.
const (
	tokWord = iota
	tokOp
	tokRedir
	tokEnd
)

// The states of commandScan's parser: what the next word is.
const (
	// atCommand: the next word is a command word, an assignment, a reserved
	// word or a redirection.
	atCommand = iota
	// inArgs: the command word is read; words up to the next operator are its
	// arguments.
	inArgs
	// inTest: inside [[ ... ]], whose words run nothing.
	inTest
	// inCaseHead: after case, up to its in.
	inCaseHead
	// inPattern: a case pattern, up to its ).
	inPattern
)

// shellToken is a word, an operator or a redirection of a script, and where
// it starts.
type shellToken struct {
	kind int
	text string
	at   int
}

// commandScan reads one step's script as the shell does, to the depth the
// allow list needs: words with their quotes, substitutions and expansions
// kept whole, operators, and redirections.
type commandScan struct {
	src    string
	pos    int
	lineAt []int
	// toolLoop holds the coreutils step's lines inside its one loop, where
	// auditCoreutilsWord may run.
	toolLoop map[int]bool
	// sudoAt holds, by raw line, the one sudo line of auditModelSudoLines the
	// step that line is in may run.
	sudoAt map[int]string
	a      *auditReader
	// term is the terminator of the commands being read: 0 for the script, )
	// for $( ... ) and ` for a backtick substitution.
	term     byte
	peeked   *shellToken
	reported map[string]bool
}

// commands reads commands up to term: the end of the script, the ) that
// closes a $( or the backtick that closes a backtick substitution.
func (s *commandScan) commands(term byte) {
	saved := s.term
	s.term = term

	defer func() { s.term = saved }()

	state, depth := atCommand, 0

	// cmd is the command being read whose arguments are checked, checked
	// whole at the operator or end that ends it.
	var cmd *argCommand

	// testing is set while the words read are the arguments of test or [.
	testing := false

	for {
		tok := s.next()

		switch tok.kind {
		case tokEnd:
			s.checkArgs(cmd)

			return
		case tokRedir:
			if target := s.next(); target.kind != tokWord {
				s.peeked = &target
			}
		case tokOp:
			s.checkArgs(cmd)
			cmd = nil
			testing = false

			if tok.text == ")" && state != inPattern && depth == 0 && term == ')' {
				return
			}

			// (( in any state: for (( reads its header as arithmetic too
			// (issue #1071 round 5).
			if tok.text == "(" && strings.HasPrefix(s.src[s.pos:], "(") {
				s.refuse(shellToken{kind: tokOp, text: "((", at: tok.at}, "runs %q, an arithmetic command, whose array subscripts run commands, so not on the allow list of the model job's sudo-capable steps", "((")
			}

			state, depth = operatorState(tok.text, state, depth)
		case tokWord:
			if testing && state == inArgs {
				s.testWord(tok, "")
			}

			if cmd != nil && state == inArgs {
				cmd.args = append(cmd.args, tok)

				continue
			}

			if state == atCommand && s.functionDefinition(tok) {
				continue
			}

			next := s.word(tok, state)
			if _, ok := auditModelArgCommands[tok.text]; ok && state == atCommand && next == inArgs {
				cmd = &argCommand{word: tok}
			}

			if state == atCommand && next == inArgs && (tok.text == "test" || tok.text == "[") {
				testing = true
			}

			state = next
		}
	}
}

// operatorState returns the parser's state and subshell depth after an
// operator.
func operatorState(op string, state, depth int) (int, int) {
	switch state {
	case inPattern:
		if op == ")" {
			return atCommand, depth
		}

		return state, depth
	case inCaseHead:
		return state, depth
	case inTest:
		if slices.Contains([]string{";", "\n", "&", "|"}, op) {
			return atCommand, depth
		}

		return state, depth
	}

	switch op {
	case "(":
		return atCommand, depth + 1
	case ")":
		return inArgs, depth - 1
	case ";;", ";&", ";;&":
		return inPattern, depth
	}

	return atCommand, depth
}

// word handles a word in state and returns the next state.
func (s *commandScan) word(tok shellToken, state int) int {
	w := tok.text

	switch state {
	case inArgs:
		return inArgs
	case inTest:
		if w == "]]" {
			return inArgs
		}

		if slices.Contains(auditArithmeticTests, auditQuoteRemover.Replace(w)) {
			s.refuse(tok, "compares with %q in [[ ]], which evaluates its operands as arithmetic, whose array subscripts run commands, so not on the allow list of the model job's sudo-capable steps", w)
		}

		s.testWord(tok, " in [[ ]]")

		return inTest
	case inCaseHead:
		if w == "in" {
			return inPattern
		}

		return inCaseHead
	case inPattern:
		if w == "esac" {
			return inArgs
		}

		return inPattern
	}

	if auditAssignWord.MatchString(w) {
		s.assignment(tok)

		return atCommand
	}

	switch w {
	case "if", "then", "do", "!", "{":
		return atCommand
	case "fi", "done", "esac", "}", "for":
		return inArgs
	case "case":
		return inCaseHead
	case "[[":
		return inTest
	}

	if w == auditCoreutilsWord && s.toolLoop[s.lineOf(tok)] {
		return inArgs
	}

	if strings.ContainsAny(w, "'\"\\$`") {
		s.refuse(tok, "runs %q, a command word with a quote, a backslash or a $ that this check cannot read, so not on the allow list of the model job's sudo-capable steps", w)

		return inArgs
	}

	if w == auditModelSudo {
		if want, ok := s.sudoAt[s.lineOf(tok)]; !ok || want != s.logicalLine(tok) {
			s.refuse(tok, "runs sudo in a line that is not its step's sudo line on the allow list of the model job's sudo-capable steps, each whole, verbatim and in its own step: %s", auditSudoLineList())
		}

		return inArgs
	}

	if !slices.Contains(auditModelCommands, w) {
		s.refuse(tok, "runs %q, a command not on the allow list of the model job's sudo-capable steps", w)
	}

	return inArgs
}

// testWord refuses a word of test, [ or [[ ]] (where says which) that is -v
// however it is quoted or escaped, and one with ANSI-C ($'...') or locale
// ($"...") quoting, whose escapes (\055v, \x2dv) can spell -v in ways no
// quote removal reads: no test word of the model job's steps needs either
// (issue #1077 part 5).
func (s *commandScan) testWord(tok shellToken, where string) {
	if strings.Contains(tok.text, "$'") || strings.Contains(tok.text, `$"`) {
		s.refuse(tok, "tests with %q%s, an ANSI-C or locale quoted word whose escapes could spell -v, which evaluates an array subscript as arithmetic, so not on the allow list of the model job's sudo-capable steps", tok.text, where)

		return
	}

	if auditQuoteRemover.Replace(tok.text) == "-v" {
		s.refuse(tok, "tests with %q%s, which evaluates an array subscript as arithmetic, whose array subscripts run commands, so not on the allow list of the model job's sudo-capable steps", "-v", where)
	}
}

// auditSudoLineList names each sudo line on the allow list with its step.
func auditSudoLineList() string {
	lines := make([]string, 0, len(auditModelSudoLines))
	for _, sudo := range auditModelSudoLines {
		lines = append(lines, sudo.line+" in "+strconv.Quote(sudo.step))
	}

	return strings.Join(lines, ", ")
}

// functionDefinition refuses a function definition at a command position,
// name(), name () or function name, whose body would run under the name of a
// listed command, and reports whether tok starts one. It reads past the
// definition's name and (), so the body's commands are checked too.
func (s *commandScan) functionDefinition(tok shellToken) bool {
	keyword := tok.text == "function"

	if !keyword && (auditAssignWord.MatchString(tok.text) || !s.emptyParensFollow()) {
		return false
	}

	s.refuse(tok, "defines the function %q, whose body would run under a command's name, and no function definition is on the allow list of the model job's sudo-capable steps", tok.text)

	if keyword {
		if name := s.next(); name.kind != tokWord {
			s.peeked = &name

			return true
		}
	}

	if s.emptyParensFollow() {
		s.next()
		s.next()
	}

	return true
}

// emptyParensFollow reports whether the script goes on with (), blanks
// allowed before and inside it.
func (s *commandScan) emptyParensFollow() bool {
	if s.peeked != nil {
		return false
	}

	rest := strings.TrimLeft(s.src[s.pos:], " \t")

	inner, ok := strings.CutPrefix(rest, "(")

	return ok && strings.HasPrefix(strings.TrimLeft(inner, " \t"), ")")
}

// lineOf returns the raw line number a token starts on.
func (s *commandScan) lineOf(tok shellToken) int {
	return s.lineAt[min(tok.at, len(s.lineAt)-1)]
}

// logicalLine returns the logical line, continuations joined, that a token
// is on, blanks trimmed.
func (s *commandScan) logicalLine(tok shellToken) string {
	at := min(tok.at, len(s.src))
	start := strings.LastIndexByte(s.src[:at], '\n') + 1

	end := strings.IndexByte(s.src[at:], '\n')
	if end < 0 {
		end = len(s.src)
	} else {
		end += at
	}

	return strings.TrimSpace(s.src[start:end])
}

// refuse reports a token once per line and text.
func (s *commandScan) refuse(tok shellToken, format string, args ...any) {
	num := s.lineOf(tok)

	key := strings.Join([]string{format, tok.text, strconv.Itoa(num)}, "\x00")
	if s.reported[key] {
		return
	}

	s.reported[key] = true

	line := strings.TrimSpace(s.a.r.raw[num-1])
	args = append([]any{num}, args...)
	args = append(args, line)
	s.a.r.fail("line %d: a sudo-capable step of the model job "+format+" (%q): "+auditAllowWhy, args...)
}

// next returns the next token, past blanks and comments.
func (s *commandScan) next() shellToken {
	if s.peeked != nil {
		tok := *s.peeked
		s.peeked = nil

		return tok
	}

	for s.pos < len(s.src) {
		c := s.src[s.pos]
		if c == ' ' || c == '\t' {
			s.pos++

			continue
		}

		if c == '#' {
			for s.pos < len(s.src) && s.src[s.pos] != '\n' {
				s.pos++
			}

			continue
		}

		break
	}

	at := s.pos
	if at >= len(s.src) {
		return shellToken{kind: tokEnd, at: at}
	}

	if s.term == '`' && s.src[at] == '`' {
		s.pos++

		return shellToken{kind: tokEnd, at: at}
	}

	if op, kind := s.operator(); op != "" {
		s.pos += len(op)

		return shellToken{kind: kind, text: op, at: at}
	}

	return shellToken{kind: tokWord, text: s.readWord(), at: at}
}

// auditShellOperators are the shell's control and redirection operators,
// longest first, each with its kind.
var auditShellOperators = []struct {
	text string
	kind int
}{
	{";;&", tokOp},
	{"<<<", tokRedir},
	{"<<-", tokRedir},
	{"&>>", tokRedir},
	{";;", tokOp},
	{";&", tokOp},
	{"&&", tokOp},
	{"||", tokOp},
	{"|&", tokOp},
	{"<<", tokRedir},
	{"<&", tokRedir},
	{"<>", tokRedir},
	{">>", tokRedir},
	{">&", tokRedir},
	{">|", tokRedir},
	{"&>", tokRedir},
	{";", tokOp},
	{"&", tokOp},
	{"|", tokOp},
	{"(", tokOp},
	{")", tokOp},
	{"\n", tokOp},
	{"<", tokRedir},
	{">", tokRedir},
}

// operator returns the operator at the scanner's position, a file
// descriptor's number before a redirection included, and its kind; "" when a
// word starts there.
func (s *commandScan) operator() (string, int) {
	rest := s.src[s.pos:]

	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}

	prefix := ""
	if digits > 0 && digits < len(rest) && (rest[digits] == '<' || rest[digits] == '>') {
		prefix = rest[:digits]
		rest = rest[digits:]
	}

	for _, op := range auditShellOperators {
		if strings.HasPrefix(rest, op.text) && (prefix == "" || op.kind == tokRedir) {
			return prefix + op.text, op.kind
		}
	}

	return "", tokWord
}

// readWord reads a word whole: its quotes, its substitutions, whose commands
// it checks, and its expansions.
func (s *commandScan) readWord() string {
	start := s.pos

	for s.pos < len(s.src) {
		c := s.src[s.pos]

		switch {
		case strings.IndexByte(" \t\n;&|()<>", c) >= 0:
			return s.src[start:s.pos]
		case c == '`':
			if s.term == '`' {
				return s.src[start:s.pos]
			}

			s.pos++
			s.commands('`')
		case c == '\\':
			s.pos += 2
		case c == '\'':
			s.pos++
			s.singleQuoted(false)
		case c == '"':
			s.pos++
			s.doubleQuoted()
		case c == '$':
			s.dollar()
		default:
			s.pos++
		}
	}

	return s.src[start:min(s.pos, len(s.src))]
}

// singleQuoted skips to the end of a single-quoted string; in a $'...' one
// (ansi), a backslash escapes the next character.
func (s *commandScan) singleQuoted(ansi bool) {
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		s.pos++

		if ansi && c == '\\' {
			s.pos++
		} else if c == '\'' {
			return
		}
	}
}

// doubleQuoted skips to the end of a double-quoted string, checking the
// commands of its substitutions.
func (s *commandScan) doubleQuoted() {
	for s.pos < len(s.src) {
		switch s.src[s.pos] {
		case '"':
			s.pos++

			return
		case '\\':
			s.pos += 2
		case '`':
			if s.term == '`' {
				return
			}

			s.pos++
			s.commands('`')
		case '$':
			s.dollar()
		default:
			s.pos++
		}
	}
}

// dollar reads what a $ starts: a command substitution, a braced expansion or
// a $'...' or $"..." string; any other $ is one character. Arithmetic, $((
// and $[, is refused, and the scan goes on: $(( as a command substitution
// that starts with a subshell, so a $(( that no )) closes hides nothing.
func (s *commandScan) dollar() {
	rest := s.src[s.pos:]

	switch {
	case strings.HasPrefix(rest, "$(("), strings.HasPrefix(rest, "$["):
		what := "$(("
		if strings.HasPrefix(rest, "$[") {
			what = "$["
		}

		s.refuse(shellToken{kind: tokWord, text: what, at: s.pos}, "expands %q, arithmetic, whose array subscripts run commands, so not on the allow list of the model job's sudo-capable steps", what)

		if what == "$[" {
			s.pos++

			return
		}

		s.pos += 2
		s.commands(')')
	case strings.HasPrefix(rest, "$("):
		s.pos += 2
		s.commands(')')
	case strings.HasPrefix(rest, "${"):
		s.pos += 2
		s.braced()
	case strings.HasPrefix(rest, "$'"):
		s.pos += 2
		s.singleQuoted(true)
	case strings.HasPrefix(rest, `$"`):
		s.pos += 2
		s.doubleQuoted()
	default:
		s.pos++
	}
}

var (
	// auditBracedArithmetic matches the start of a ${ ... } body that
	// evaluates arithmetic: a name, or a length's #name, followed by a
	// subscript's [ or by a : that starts an offset, not :-, :+, :? or :=.
	auditBracedArithmetic = mustCompile(`^#?[A-Za-z0-9_]+(?:\[|:(?:[^-+?=]|$))`)
	// auditBracedDefault matches the start of a ${ ... } body that assigns
	// its name a default (:= and =) or fails the shell when it is unset (:?
	// and ?): an assignment no line spells as one, to an upper-case name the
	// environment's commands read among them.
	auditBracedDefault = mustCompile(`^[A-Za-z0-9_]+:?[=?]`)
)

// braced skips to the } that ends ${ ... }, checking the commands of any
// substitution in it. A subscript or an offset, arithmetic whose array
// subscripts run commands, an indirect expansion ${!, and a default
// assignment or required value (${name:=, ${name=, ${name:?, ${name?) are
// refused.
func (s *commandScan) braced() {
	body := s.src[s.pos:]

	switch {
	case strings.HasPrefix(body, "!"):
		s.refuse(shellToken{kind: tokWord, text: "${!", at: s.pos - 2}, "expands %q, an indirect expansion, which reads or evaluates a name no line spells, an array subscript's arithmetic among them, so not on the allow list of the model job's sudo-capable steps", "${!")
	case auditBracedDefault.MatchString(body):
		what := "${" + auditBracedDefault.FindString(body)
		s.refuse(shellToken{kind: tokWord, text: what, at: s.pos - 2}, "expands %q, which assigns a default or fails on an unset name, an assignment no line spells, so not on the allow list of the model job's sudo-capable steps", what)
	case auditBracedArithmetic.MatchString(body):
		what := "${" + auditBracedArithmetic.FindString(body)
		s.refuse(shellToken{kind: tokWord, text: what, at: s.pos - 2}, "expands %q, an offset or a subscript, arithmetic whose array subscripts run commands, so not on the allow list of the model job's sudo-capable steps", what)
	}

	depth := 1

	for s.pos < len(s.src) {
		c := s.src[s.pos]

		switch c {
		case '{':
			depth++
			s.pos++
		case '}':
			depth--
			s.pos++

			if depth == 0 {
				return
			}
		case '\\':
			s.pos += 2
		case '\'':
			s.pos++
			s.singleQuoted(false)
		case '"':
			s.pos++
			s.doubleQuoted()
		case '`':
			if s.term == '`' {
				return
			}

			s.pos++
			s.commands('`')
		case '$':
			s.dollar()
		default:
			s.pos++
		}
	}
}

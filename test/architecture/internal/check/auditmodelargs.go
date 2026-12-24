package check

import (
	"slices"
	"strings"
)

// The model job's argument allow lists (issue #1071 round 3b, ADR 0040). A
// command on auditModelCommands that can run a program it is given (go, tar,
// gh), read its options from a file (curl) or set a variable (printf) has its
// arguments held too, as has the coreutils step's /usr/bin/gnu${tool}, to
// --version alone: go and gh to the subcommands the seven steps run and
// the options those take, tar to the short options the steps use, and curl
// and printf without the option that would reach past the list. An argument
// that an expansion starts could expand to an option, so it is refused unless
// it is an option's value or starts with an environment variable, whose name
// is upper case and so cannot be assigned in the step (auditModelAssignments),
// IFS excepted. No argument of theirs may brace-expand or hold an unquoted
// expansion, which the shell turns into more words than the check reads
// (issue #1071 round 4).
var (
	// auditModelGoSubcommands are the go subcommands the steps run, each with
	// its options, true for one that takes a value. mod is held to mod
	// download, with no option.
	auditModelGoSubcommands = map[string]map[string]bool{
		"mod":     {},
		"env":     {},
		"version": {"m": false},
		"list":    {"m": false, "f": true, "e": false},
		"build":   {"trimpath": false, "o": true},
	}
	// auditModelGoDenied are the go options that run a program they name or
	// swap in other source, refused anywhere on a go command by name.
	auditModelGoDenied = []string{"exec", "toolexec", "vettool", "overlay"}
	// auditModelGhSubcommands are the gh subcommands the steps run, with no
	// option.
	auditModelGhSubcommands = []string{"api"}
	// auditModelTarShort are the tar short options the steps use, true for one
	// that takes a value; tar takes no long option there.
	auditModelTarShort = map[byte]bool{'x': false, 'z': false, 't': false, 'v': false, 'f': true, 'C': true}
	// auditModelTarDenied are the tar options that run a program, refused by
	// name, and by any abbreviation GNU tar would expand: the long ones, and
	// -I and -F in any short cluster.
	auditModelTarDenied = []string{
		"to-command", "use-compress-program", "checkpoint-action", "info-script",
		"new-volume-script", "rsh-command", "rmt-command",
	}
	// auditModelAssignments are the upper-case variables the steps may set,
	// each to the one value they set it to: an upper-case name is the
	// environment's (PATH, GOFLAGS, TAR_OPTIONS, CC, GOENV, ...), which a
	// command reads its options or programs from.
	auditModelAssignments = map[string]string{
		"GOFLAGS":     "-mod=readonly",
		"GOPROXY":     "off",
		"GOWORK":      "off",
		"CGO_ENABLED": "0",
		// IFS= before the bubblewrap guard's read, which keeps each line of
		// the loaded profiles whole (issue #577 section 3): only as read's
		// prefix (assignment).
		"IFS": "",
	}
	// auditModelBwrapArgs are the one argument list the bubblewrap guard runs
	// /usr/bin/bwrap with: bwrap runs the program it is given, so its
	// arguments are held whole (issue #577 section 3).
	auditModelBwrapArgs = strings.Fields("--unshare-all --die-with-parent --ro-bind / / /usr/bin/gnucat /proc/self/attr/apparmor/current")
	// auditModelReadName is the variable read may set: a plain lower-case
	// name, no array element, whose subscript the shell would evaluate.
	auditModelReadName = mustCompile(`^[a-z_][a-z0-9_]*$`)
)

// auditModelArgCommands are the commands whose arguments are checked, each
// with its check.
var auditModelArgCommands = map[string]func(*commandScan, shellToken, []shellToken){
	"go":     (*commandScan).goArgs,
	"tar":    (*commandScan).tarArgs,
	"gh":     (*commandScan).ghArgs,
	"curl":   (*commandScan).curlArgs,
	"printf": (*commandScan).printfArgs,
	"read":   (*commandScan).readArgs,
	// /usr/bin/bwrap runs the program it is given, so it takes the guard's
	// one argument list alone.
	"/usr/bin/bwrap": (*commandScan).bwrapArgs,
	// auditCoreutilsWord runs whichever coreutil the loop names, so it takes
	// --version alone.
	auditCoreutilsWord: (*commandScan).coreutilsArgs,
}

// argCommand is a command whose arguments are checked: its command word and
// the arguments read so far.
type argCommand struct {
	word shellToken
	args []shellToken
}

// checkArgs checks a finished command's arguments: none may brace-expand or
// hold an unquoted expansion, which the shell splits into more words, options
// among them, than the check reads; then each command's own list.
func (s *commandScan) checkArgs(cmd *argCommand) {
	if cmd == nil {
		return
	}

	for _, tok := range cmd.args {
		bare := unquotedText(tok.text)

		if auditBraceExpansion.MatchString(bare) {
			s.refuse(tok, "runs %s with %q, an argument the shell brace-expands into more words, options among them, than this check reads, so not on the allow list of the model job's sudo-capable steps", cmd.word.text, tok.text)
		}

		if strings.ContainsAny(bare, "$`") {
			s.refuse(tok, "runs %s with %q, an unquoted expansion the shell splits into more words, options among them, than this check reads, so not on the allow list of the model job's sudo-capable steps", cmd.word.text, tok.text)
		}
	}

	auditModelArgCommands[cmd.word.text](s, cmd.word, cmd.args)
}

// auditBraceExpansion matches a brace expansion in a word's unquoted text: a
// { ... } holding a comma or a .. range.
var auditBraceExpansion = mustCompile(`\{[^{}]*(?:,|\.\.)[^{}]*\}`)

// unquotedText returns what of a word the shell reads unquoted: every quoted
// character, escaped character and character of an expansion's body is
// replaced by _, and each expansion keeps only its $ (or its opening
// backtick), so a brace or a $ left in the text is the shell's to expand.
func unquotedText(w string) string {
	b := []byte(w)

	blank := func(from, to int) {
		for k := from; k < to && k < len(b); k++ {
			b[k] = '_'
		}
	}

	for i := 0; i < len(w); {
		c := w[i]

		switch {
		case c == '\\':
			blank(i, i+2)
			i += 2
		case c == '\'':
			end := closing(w, i+1, '\'')
			blank(i, end)
			i = end
		case c == '"':
			end := closing(w, i+1, '"')
			blank(i, end)
			i = end
		case c == '`':
			end := closing(w, i+1, '`')
			blank(i+1, end)
			i = end
		case c == '$' && i+1 < len(w) && (w[i+1] == '\'' || w[i+1] == '"'):
			end := closing(w, i+2, w[i+1])
			blank(i, end)
			i = end
		case c == '$' && i+1 < len(w) && (w[i+1] == '{' || w[i+1] == '('):
			end := balanced(w, i+1)
			blank(i+1, end)
			i = end
		case c == '$':
			end := i + 1
			for end < len(w) && (w[end] == '_' || w[end] >= 'A' && w[end] <= 'Z' || w[end] >= 'a' && w[end] <= 'z' || w[end] >= '0' && w[end] <= '9') {
				end++
			}

			blank(i+1, end)
			i = max(end, i+1)
		default:
			i++
		}
	}

	return string(b)
}

// closing returns the index just past the quote that closes a string opened
// before from, a backslash escaping the next character but in a single-quoted
// one; len(w) when none closes it.
func closing(w string, from int, quote byte) int {
	for i := from; i < len(w); i++ {
		switch {
		case w[i] == '\\' && quote != '\'':
			i++
		case w[i] == quote:
			return i + 1
		}
	}

	return len(w)
}

// balanced returns the index just past the bracket that closes the { or ( at
// open, counting nested ones and skipping quoted text; len(w) when none
// closes it.
func balanced(w string, open int) int {
	opener := w[open]
	closer := byte('}')

	if opener == '(' {
		closer = ')'
	}

	depth := 0

	for i := open; i < len(w); i++ {
		switch c := w[i]; c {
		case '\\':
			i++
		case '\'', '"':
			i = closing(w, i+1, c) - 1
		case opener:
			depth++
		case closer:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}

	return len(w)
}

// shellArg is what this check reads of an argument: the text before its first
// expansion, quotes removed, and whether an expansion follows.
type shellArg struct {
	known   string
	dynamic bool
}

// readArg reads an argument word: its quotes and escapes removed, up to its
// first $ or backtick.
func readArg(w string) shellArg {
	var (
		b      strings.Builder
		single bool
		double bool
	)

	for i := 0; i < len(w); i++ {
		c := w[i]

		switch {
		case single:
			if c == '\'' {
				single = false
			} else {
				b.WriteByte(c)
			}
		case c == '$' || c == '`':
			return shellArg{known: b.String(), dynamic: true}
		case c == '\\' && i+1 < len(w):
			i++
			b.WriteByte(w[i])
		case c == '"':
			double = !double
		case c == '\'' && !double:
			single = true
		default:
			b.WriteByte(c)
		}
	}

	return shellArg{known: b.String()}
}

// auditEnvStart matches an argument an upper-case variable starts, inside a
// double quote or not, and captures its name.
var auditEnvStart = mustCompile(`^"?\$(?:\{([A-Z_][A-Z0-9_]*)\}|([A-Z_][A-Z0-9_]*))`)

// startsOpen reports whether an expansion this check cannot read starts the
// word: one that could expand to an option. An upper-case variable is the
// environment's and cannot be assigned in the step, but IFS, which the shell
// sets for itself and holds a blank, is never exempt.
func startsOpen(w string) bool {
	a := readArg(w)
	if !a.dynamic || a.known != "" {
		return false
	}

	m := auditEnvStart.FindStringSubmatch(w)

	return m == nil || m[1]+m[2] == "IFS"
}

// openOption reports whether an option word is cut by an expansion before its
// name ends, so its name cannot be read.
func openOption(a shellArg) bool {
	return a.dynamic && !strings.Contains(a.known, "=")
}

// goArgs holds a go command to auditModelGoSubcommands and their options, and
// refuses auditModelGoDenied anywhere on it.
func (s *commandScan) goArgs(word shellToken, args []shellToken) {
	if len(args) == 0 {
		s.refuse(word, "runs go with no subcommand: only %s are on the go allow list of the model job's sudo-capable steps", auditGoSubList())

		return
	}

	sub := args[0]
	opts, ok := auditModelGoSubcommands[sub.text]

	if !ok {
		s.refuse(sub, "runs go %q: only the go subcommands %s are on the go allow list of the model job's sudo-capable steps", sub.text, auditGoSubList())

		return
	}

	rest := args[1:]

	if sub.text == "mod" {
		if len(rest) == 0 || rest[0].text != "download" {
			s.refuse(sub, "runs go mod without download: only go mod download is on the go allow list of the model job's sudo-capable steps")

			return
		}

		rest = rest[1:]
	}

	for i := 0; i < len(rest); i++ {
		tok := rest[i]
		a := readArg(tok.text)

		if !strings.HasPrefix(a.known, "-") {
			if startsOpen(tok.text) {
				s.refuse(tok, "runs go with %q, an argument an expansion starts, which could be an option not on the go allow list of the model job's sudo-capable steps", tok.text)
			}

			continue
		}

		name, _, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(a.known, "-"), "-"), "=")

		switch takes, known := opts[name]; {
		case slices.Contains(auditModelGoDenied, name):
			s.refuse(tok, "runs go with %q, an option that runs or swaps in a program (-exec, -toolexec, -vettool, -overlay), which is on no go allow list of the model job's sudo-capable steps", tok.text)
		case openOption(a):
			s.refuse(tok, "runs go with %q, an option whose name an expansion cuts, so not on the go allow list of the model job's sudo-capable steps", tok.text)
		case !known:
			s.refuse(tok, "runs go %s with %q: not on the go allow list of the model job's sudo-capable steps", sub.text, tok.text)
		case takes && !hasValue:
			i++
		}
	}
}

// auditGoSubList names the go subcommands on the allow list.
func auditGoSubList() string {
	return "mod download, env, version, list and build"
}

// tarArgs holds a tar command to auditModelTarShort and refuses
// auditModelTarDenied, -I and -F by name.
func (s *commandScan) tarArgs(_ shellToken, args []shellToken) {
	if len(args) > 0 {
		if a := readArg(args[0].text); !strings.HasPrefix(a.known, "-") && !a.dynamic {
			s.refuse(args[0], "runs tar with the old-style options %q, which are not on the tar allow list of the model job's sudo-capable steps", args[0].text)

			return
		}
	}

	for i := 0; i < len(args); i++ {
		tok := args[i]
		a := readArg(tok.text)

		switch {
		case a.known == "-" && !a.dynamic:
			continue
		case strings.HasPrefix(a.known, "--"):
			s.tarLong(tok, a)
		case strings.HasPrefix(a.known, "-"):
			if s.tarCluster(tok, a) {
				i++
			}
		case startsOpen(tok.text):
			s.refuse(tok, "runs tar with %q, an argument an expansion starts, which could be an option not on the tar allow list of the model job's sudo-capable steps", tok.text)
		}
	}
}

// tarLong refuses a tar long option: auditModelTarDenied and their
// abbreviations by name, any other as not on the list.
func (s *commandScan) tarLong(tok shellToken, a shellArg) {
	name, _, _ := strings.Cut(strings.TrimPrefix(a.known, "--"), "=")

	for _, denied := range auditModelTarDenied {
		if name != "" && strings.HasPrefix(denied, name) {
			s.refuse(tok, "runs tar with %q, an option that runs a program (--%s), which is on no tar allow list of the model job's sudo-capable steps", tok.text, denied)

			return
		}
	}

	s.refuse(tok, "runs tar with the long option %q: the tar allow list of the model job's sudo-capable steps holds no long option", tok.text)
}

// tarCluster checks a tar short-option cluster and reports whether the next
// argument is its last option's value.
func (s *commandScan) tarCluster(tok shellToken, a shellArg) bool {
	letters := a.known[1:]

	for j := 0; j < len(letters); j++ {
		c := letters[j]

		if c == 'I' || c == 'F' {
			s.refuse(tok, "runs tar with %q, whose -%c runs a program, which is on no tar allow list of the model job's sudo-capable steps", tok.text, c)

			return false
		}

		takes, ok := auditModelTarShort[c]
		if !ok {
			s.refuse(tok, "runs tar with %q, whose -%c is not on the tar allow list of the model job's sudo-capable steps", tok.text, c)

			return false
		}

		if takes {
			return j == len(letters)-1 && !a.dynamic
		}
	}

	if a.dynamic {
		s.refuse(tok, "runs tar with %q, an option cluster an expansion cuts, so not on the tar allow list of the model job's sudo-capable steps", tok.text)
	}

	return false
}

// ghArgs holds a gh command to auditModelGhSubcommands, with no option.
func (s *commandScan) ghArgs(word shellToken, args []shellToken) {
	if len(args) == 0 || !slices.Contains(auditModelGhSubcommands, args[0].text) {
		at, what := word, ""
		if len(args) > 0 {
			at, what = args[0], args[0].text
		}

		s.refuse(at, "runs gh %q: only the gh subcommand api is on the gh allow list of the model job's sudo-capable steps", what)

		return
	}

	for _, tok := range args[1:] {
		a := readArg(tok.text)

		switch {
		case strings.HasPrefix(a.known, "-"):
			s.refuse(tok, "runs gh %s with the option %q: no gh option is on the gh allow list of the model job's sudo-capable steps", args[0].text, tok.text)
		case startsOpen(tok.text):
			s.refuse(tok, "runs gh with %q, an argument an expansion starts, which could be an option not on the gh allow list of the model job's sudo-capable steps", tok.text)
		}
	}
}

// curlArgs refuses curl's -K and --config, which read its options, and so
// any program or file, from a file, and an argument an expansion starts,
// which could be one.
func (s *commandScan) curlArgs(_ shellToken, args []shellToken) {
	for i, tok := range args {
		a := readArg(tok.text)

		if startsOpen(tok.text) && (i == 0 || !curlTakesValue(readArg(args[i-1].text))) {
			s.refuse(tok, "runs curl with %q, an argument an expansion starts, which could be an option not on the curl allow list of the model job's sudo-capable steps", tok.text)
		}

		long, _, _ := strings.Cut(a.known, "=")
		short := strings.HasPrefix(a.known, "-") && !strings.HasPrefix(a.known, "--") && strings.ContainsRune(a.known, 'K')

		if long == "--config" || short {
			s.refuse(tok, "runs curl with %q, which reads curl's options from a file: -K and --config are on no curl allow list of the model job's sudo-capable steps", tok.text)
		}
	}
}

// auditModelCurlValued are the curl options the steps write with their value
// in the next argument; a short cluster whose o is its last letter takes one
// too (curlClusterTakesValue).
var auditModelCurlValued = []string{"-o", "--output", "--proto", "--connect-timeout", "--max-time"}

// auditModelCurlFlags are the short curl options the steps cluster before an
// o that take no value: -f, -s, -S and -L.
const auditModelCurlFlags = "fsSL"

// curlTakesValue reports whether a curl argument, read whole, is an option
// whose value is the next argument.
func curlTakesValue(a shellArg) bool {
	if a.dynamic {
		return false
	}

	if slices.Contains(auditModelCurlValued, a.known) {
		return true
	}

	if !strings.HasPrefix(a.known, "-") || strings.HasPrefix(a.known, "--") {
		return false
	}

	return curlClusterTakesValue(a.known[1:])
}

// curlClusterTakesValue reads a short option cluster's letters in order, as
// curl does (issue #1077 part 3): a flag of auditModelCurlFlags takes no value
// and the cluster goes on; o takes the rest of the cluster as its value when
// any is left, which ends the cluster, and the next argument only when it is
// the last letter. Any other letter could take a value of its own, the rest
// of the cluster or the next argument, so a cluster that holds one takes no
// next argument this check exempts: it fails closed.
func curlClusterTakesValue(cluster string) bool {
	for i := 0; i < len(cluster); i++ {
		switch c := cluster[i]; {
		case c == 'o':
			return i == len(cluster)-1
		case strings.IndexByte(auditModelCurlFlags, c) >= 0:
			continue
		default:
			return false
		}
	}

	return false
}

// printfArgs refuses printf with an option (printf -v sets a variable,
// PATH among them) or a first argument an expansion starts.
func (s *commandScan) printfArgs(_ shellToken, args []shellToken) {
	if len(args) == 0 {
		return
	}

	first := args[0]

	if strings.HasPrefix(readArg(first.text).known, "-") || startsOpen(first.text) {
		s.refuse(first, "runs printf with %q, an option or an argument that could be one (printf -v sets a variable): no printf option is on the allow list of the model job's sudo-capable steps", first.text)
	}
}

// coreutilsArgs holds auditCoreutilsWord to the one argument --version.
func (s *commandScan) coreutilsArgs(word shellToken, args []shellToken) {
	if len(args) == 1 && args[0].text == "--version" {
		return
	}

	words := make([]string, 0, len(args))
	for _, tok := range args {
		words = append(words, tok.text)
	}

	s.refuse(word, "runs %s with %q: only --version is on its allow list of the model job's sudo-capable steps", auditCoreutilsWord, strings.Join(words, " "))
}

// readArgs holds read to -r and one plain lower-case name: read -a, or a name
// with a subscript, sets an array element, whose subscript the shell
// evaluates as arithmetic, whose array subscripts run commands.
func (s *commandScan) readArgs(word shellToken, args []shellToken) {
	if len(args) == 2 && args[0].text == "-r" && auditModelReadName.MatchString(args[1].text) {
		return
	}

	s.refuse(word, "runs read with %q: only read -r with one plain lower-case name is on its allow list of the model job's sudo-capable steps", joinTokens(args))
}

// bwrapArgs holds /usr/bin/bwrap to auditModelBwrapArgs, whole and in order.
func (s *commandScan) bwrapArgs(word shellToken, args []shellToken) {
	got := make([]string, 0, len(args))
	for _, tok := range args {
		got = append(got, tok.text)
	}

	if slices.Equal(got, auditModelBwrapArgs) {
		return
	}

	s.refuse(word, "runs /usr/bin/bwrap with %q: only %q is on its allow list of the model job's sudo-capable steps, since bwrap runs the program it is given", strings.Join(got, " "), strings.Join(auditModelBwrapArgs, " "))
}

// joinTokens returns the tokens' text, space-separated.
func joinTokens(toks []shellToken) string {
	words := make([]string, 0, len(toks))
	for _, tok := range toks {
		words = append(words, tok.text)
	}

	return strings.Join(words, " ")
}

// assignment refuses an assignment to an array element, whatever its name's
// case, and holds an assignment to an upper-case name to
// auditModelAssignments.
func (s *commandScan) assignment(tok shellToken) {
	lhs, value, _ := strings.Cut(tok.text, "=")
	name, appends := strings.CutSuffix(lhs, "+")

	// The shell evaluates an indexed array's subscript as arithmetic, whose
	// own array subscripts run commands (issue #1071 round 5).
	if strings.Contains(name, "[") {
		s.refuse(tok, "sets %q, an array element whose subscript the shell evaluates as arithmetic, whose array subscripts run commands, so not on the allow list of the model job's sudo-capable steps", tok.text)

		return
	}

	if strings.ToLower(name) == name {
		return
	}

	if want, ok := auditModelAssignments[lhs]; !ok || appends || want != value {
		s.refuse(tok, "sets %q, an upper-case variable the environment's commands read, not on the assignment allow list of the model job's sudo-capable steps (GOFLAGS=-mod=readonly, GOPROXY=off, GOWORK=off, CGO_ENABLED=0, IFS= before read)", tok.text)

		return
	}

	// IFS= only as read's own prefix (while IFS= read -r line): set alone,
	// it would change how every later expansion of the step splits.
	if lhs == "IFS" {
		next := s.next()
		s.peeked = &next

		if next.kind != tokWord || next.text != "read" {
			s.refuse(tok, "sets IFS= other than as the prefix of read (while IFS= read -r line), so not on the assignment allow list of the model job's sudo-capable steps (GOFLAGS=-mod=readonly, GOPROXY=off, GOWORK=off, CGO_ENABLED=0, IFS= before read)")
		}
	}
}

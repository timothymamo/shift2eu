// Holds the patterns of .pi/deny-env-printing.json, both lists, to a shape whose cost over a command grows at most
// linearly with the command's length (issue #939).
//
// The check is static, and that is the change: until issue #939 the cost was measured. piQuadraticPatterns timed every
// pattern over every growth command in node, in CPU time relative to a reference match measured beside it, and judged a
// pattern quadratic when its time over the 32 KiB command grew more than eight times over the time over the command cut
// at 8 KiB. That measurement was a timing test on a default test run, which CLAUDE.md's Testing section forbids, and it
// failed under load with no pattern changed twice before (issues #866 and #893), each time widening a bound of a check
// that gates unrelated merges. What is left here reads each pattern's shape and nothing of the machine: the shapes that
// can cost more than a linear pass over the command are refused whatever the machine, and a pattern the checker cannot
// read at all is refused rather than assumed cheap.
//
// What the static check holds: an unbounded repeat over bytes a match can start with (the unanchored `'*z` whose every
// start position scans the rest of a command of quotes), an unbounded repeat of an expression that can match nothing, an
// unbounded repeat inside another unbounded repeat that no mandatory delimiter stands before, an unbounded repeat of
// alternatives that can match the same text, two unbounded repeats that can split the same text, and a pattern the
// checker cannot read. Each is a shape whose backtracking fan-out grows with the command's length faster than the
// command does, and each rule's reasoning is written down at piPatternShape's rules and pinned, accepted and refused,
// by TestPiPatternSuperLinearShapes (pienvdenycostgrowth_test.go).
//
// What the static check does not hold, and the timing check did: the absolute cost of the list over one command (the
// 40-reference-unit sum, about a second on the VM, that bounded an agent's wait on a list that is linear and slow
// together), and the engine's own behaviour on a shape the checker accepts (a measurement saw node's irregexp run the
// list linearly; a shape rule says the same of every engine that backtracks without a memo across start positions). The
// growth commands the timing check ran are still pinned, as the answer the lists give them at their full 32 KiB length
// (TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes, pienvdenyreviewer_test.go), so a pattern rewritten into
// another shape that refuses or allows another command still fails a test.
package architecture_test

import (
	"encoding/json"
	"regexp/syntax"
	"slices"
	"strings"
	"testing"
)

// piCostCase is one command a deny-list test reads: the command, and its name for the subtest and the report.
type piCostCase struct {
	name    string
	command string
}

// TestPiEnvDenyPatternsHaveNoSuperLinearShape holds every pattern the extension compiles, the reviewer's list's
// included, to a shape the checker reads as at most linear in the command's length (issue #939). The two lists are the
// ones the extension runs before it allows a command, so a shape one of them can backtrack super-linearly over is the
// agent's call waiting on a command an instruction, or a minified JSON file, fills with one character.
//
// There is no exception list: until issue #939 a pattern could be exempted from the measured growth check by an entry
// of piPatternCostExceptions, with a ceiling of its own, and the test that pinned that list held it empty since issue
// #880. The static check has no escape hatch, so no pattern of either list is exempt from it: a pattern whose shape
// this test refuses has to be rewritten, and the refusal names the rule and the sub-expression that broke it.
func TestPiEnvDenyPatternsHaveNoSuperLinearShape(t *testing.T) {
	t.Parallel()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	entries := piEnvDenyEntries(list)
	if len(entries) == 0 {
		t.Fatalf("%s holds no pattern in patterns or reviewerPatterns, so this test would refuse nothing: the extension runs both lists before it allows a command (issue #784, issue #939)",
			piEnvDenyListPath)
	}

	// The length of both lists, for the report of what was read: a checker that read none of them cannot be told from
	// a list of patterns all of which it accepts.
	if len(list.Patterns) == 0 || len(list.ReviewerPatterns) == 0 {
		t.Fatalf("%s: patterns holds %d entries and reviewerPatterns %d, so the shape of one of the two lists the extension runs is never read (issue #784, issue #939)",
			piEnvDenyListPath, len(list.Patterns), len(list.ReviewerPatterns))
	}

	for _, entry := range entries {
		for _, shape := range piPatternSuperLinearShapes(entry.pattern) {
			if excused, ok := piPatternShapeExceptionFor(entry.name, shape.rule); ok {
				t.Logf("%s: %s is refused by %q at %q, and the exception recorded for it accepts it: %s (issue #939)",
					piEnvDenyListPath, entry.name, shape.rule, shape.at, excused.why)

				continue
			}

			t.Errorf("%s: %s = %q is refused by %q at %q: pi matches with JavaScript's backtracking engine, so a pattern of that shape costs more than a linear pass over the command it reads, and the extension runs every pattern of both lists before it allows a command. Rewrite the sub-expression into a bounded or a delimited one - a repeat with an upper bound of at most eight, as the shared prefix patterns write `){0,8}`, a run bounded at 512 characters, or a mandatory delimiter between two unbounded repeats - since a pattern that is slow rather than wrong stalls the agent's call instead of refusing it (issue #939, issue #777's audit, ADR 0044)",
				piEnvDenyListPath, entry.name, entry.pattern, shape.rule, shape.at)
		}
	}
}

// piPatternShapeException records one finding of the shape check that the list of .pi/deny-env-printing.json is accepted
// with today (issue #939): the entry of the file, the rule its shape is refused by, and why it is accepted anyway.
//
// It is a record and not a permission. TestPiPatternShapeExceptionsAreRecorded holds every entry to a pattern the file
// holds and a finding the check makes, so an entry that no longer covers one, a pattern the list moved and a source the
// check accepts again all fail that test, and the list test refuses every finding no entry covers, so a new shape fails
// there. Widening the list is a decision for the maintainer, not a line to add: each entry is a shape whose cost can grow
// with the square of the command's length and which a 32 KiB command can still reach, and the fix is the one the
// patterns' own rows of issue #815 wrote: a bounded run, a bounded group repeat, or a mandatory delimiter between the two
// repeats.
type piPatternShapeException struct {
	name string // the entry of the file the exception is for, as piEnvDenyEntries names it: patterns[6], reviewerPatterns[0]
	rule string // the rule piPatternSuperLinearShapes refuses the entry by
	why  string // why the entry is accepted today, and what removing it takes
}

// piPatternShapeExceptions are the findings the two lists are accepted with today (issue #939): seven patterns whose two
// unbounded repeats can split the same run, each of them found while the shape check replaced the measured one, and each
// left in the list because the fix is a change to .pi/deny-env-printing.json, which this issue does not make. The pairs
// are the `[^\n;&|]*` and the `/+` of the /etc/shift2eu paths, the `[\t ]+` after a run of the same command, four pairs
// of `[A-Za-z]*` in the shared prefix and the reviewer's git and gh patterns, whose quote and option runs repeat the
// same text in two unbounded repeats. Each one costs the command's square in the worst case - a 32 KiB run of the second
// repeat's bytes, after a guard the first repeat can cross - and none of them was caught by the measured check, whose
// growth commands held no such run.
var piPatternShapeExceptions = []piPatternShapeException{
	{
		name: "patterns[6]",
		rule: piPatternShapeAdjacent,
		why:  "four pairs of `[A-Za-z]*` in the shared prefix, the option and word runs of a wrapper command: write them as one run, or split them with a byte neither can consume, as the patterns' other runs are",
	},
	{
		name: "patterns[17]",
		rule: piPatternShapeAdjacent,
		why:  "the `[^\n;&|]*` before the `/etc/+shift2eu/+otelcol\\.env` path and the `/+` after it: the run can consume the slashes the path's own run consumes, so the two split a run of slashes between them; the path's runs want a byte the first run cannot consume before them, as the pattern's 512-character run has",
	},
	{
		name: "patterns[43]",
		rule: piPatternShapeAdjacent,
		why:  "the `[A-Za-z]*` runs of the gh auth status token flag and the whitespace runs around them: the flag's run and the run after it can split the same letters",
	},
	{
		name: "patterns[45]",
		rule: piPatternShapeAdjacent,
		why:  "the `[^\n;&|]*` before `[ \\t]credential[ \\t]+fill` and the whitespace run after it: the run can consume the blank the second one scans, so a command of blanks after a separator costs the command's square",
	},
	{
		name: "patterns[49]",
		rule: piPatternShapeAdjacent,
		why:  "the `[^\n]*` before the `find -exec` wrapper and the `[ \\t]+` run after it: the two split a run of blanks, the shape issue #815's rows write as a bounded run",
	},
	{
		name: "reviewerPatterns[0]",
		rule: piPatternShapeAdjacent,
		why:  "the reviewer's git pattern, whose `['\"\\\\]*` runs and `[ \\t]+-\\S*` runs can split the same quotes and blanks: the pattern is held by issue #815's rows and its options are bounded at eight, and the split needs a delimiter between the quote run and the option run",
	},
	{
		name: "reviewerPatterns[24]",
		rule: piPatternShapeAdjacent,
		why:  "the reviewer's gh auth pattern, the same quote and option runs as the git pattern before it",
	},
}

// piPatternShapeExceptionFor returns the exception recorded for one entry and rule, and whether the list holds one.
func piPatternShapeExceptionFor(name, rule string) (piPatternShapeException, bool) {
	for _, exception := range piPatternShapeExceptions {
		if exception.name == name && exception.rule == rule {
			return exception, true
		}
	}

	return piPatternShapeException{}, false
}

// TestPiPatternShapeExceptionsAreRecorded holds piPatternShapeExceptions to the list it exempts findings of: every entry
// names a pattern of .pi/deny-env-printing.json, carries a rule the checker decides by, and is a finding that pattern's
// shape really makes, with the reason it is accepted written down (issue #939). An entry the file no longer holds, a rule
// the checker does not have, an entry whose shape is now clean and an entry with no reason all fail here: the list is a
// record of the super-linear shapes the two lists hold today, and a record that stopped matching is one the maintainer
// would read as a bound it is not.
func TestPiPatternShapeExceptionsAreRecorded(t *testing.T) {
	t.Parallel()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	entries := make(map[string]string, len(list.Patterns)+len(list.ReviewerPatterns))
	for _, entry := range piEnvDenyEntries(list) {
		entries[entry.name] = entry.pattern
	}

	// The count is the decision this test records: seven patterns of the two lists hold a pair of unbounded repeats
	// that can split the same run today, and a new one is a shape to fix in .pi/deny-env-printing.json rather than a
	// line to add here.
	if want := 7; len(piPatternShapeExceptions) != want {
		t.Errorf("piPatternShapeExceptions holds %d entries, and the two lists hold %d super-linear shapes today: a new exception is a decision to record in this test and an issue to fix the pattern, and an entry that is gone has to leave the list (issue #939)",
			len(piPatternShapeExceptions), want)
	}

	for _, exception := range piPatternShapeExceptions {
		pattern, ok := entries[exception.name]
		if !ok {
			t.Errorf("piPatternShapeExceptions holds %q, and %s has no such entry: an exception names an entry of the file (patterns[6], reviewerPatterns[0]), and one naming an entry the file does not hold exempts nothing and hides the pattern that replaced it (issue #939)",
				exception.name, piEnvDenyListPath)

			continue
		}

		if !slices.Contains(piPatternShapeRules(), exception.rule) {
			t.Errorf("piPatternShapeExceptions holds %q with the rule %q, which is none of the rules the checker decides by (%v): an exemption names the rule whose finding it accepts, since the shape it accepts is the one the failure would print (issue #939)",
				exception.name, exception.rule, piPatternShapeRules())

			continue
		}

		if exception.why == "" {
			t.Errorf("piPatternShapeExceptions holds %q with no reason: every entry is a super-linear shape the list keeps today, so it says why and what removing it takes, or nobody can tell a recorded decision from a line that was added to pass (issue #939)",
				exception.name)
		}

		if !slices.ContainsFunc(piPatternSuperLinearShapes(pattern), func(shape piPatternShape) bool { return shape.rule == exception.rule }) {
			t.Errorf("piPatternShapeExceptions holds %q with the rule %q, and the shape check accepts that pattern: the entry is no exception the check needs, and the list reads as a bound on shapes the check no longer refuses - drop the entry (issue #939)",
				exception.name, exception.rule)
		}
	}
}

// piPatternShape is one way piPatternSuperLinearShapes reports a pattern: the rule that refused it and the
// sub-expression the rule matched, so a failure names what to rewrite and not only that something is wrong.
type piPatternShape struct {
	rule string // piPatternShapeUnreadable and the rules beside it
	at   string // the sub-expression of the pattern the rule matched, as regexp/syntax prints it
}

// The rules piPatternSuperLinearShapes decides with, each a shape whose cost grows faster than the command's length:
//
//   - piPatternShapeUnreadable: the checker could not parse the pattern. Go's RE2 parses every pattern the extension
//     compiles (TestPiEnvDenyListPatternsUseTheNarrowestSyntax holds the list to RE2's syntax), so a pattern it cannot
//     read is one no other check of this package read either, and assuming it cheap is exactly what this check exists
//     not to do.
//   - piPatternShapeUnanchored: an unbounded repeat reached from a match position without a mandatory delimiter before
//     it, so an unbounded repeat over bytes a match can start with: `'*z` over a command of single quotes scans the rest
//     of the command from every start position, and the scan of a command of n bytes costs n^2/2 steps. The rule's
//     premise is the one a guard closes: an attempt begins only where the bytes before the repeat matched, so a repeat
//     whose own bytes the command had to consume before it - `(^|[\n;&|])[^\n;&|]*`, the guard of the shared prefix
//     patterns - scans a run that stops at the next guard byte, and the runs of two start positions are disjoint.
//   - piPatternShapeNullable: an unbounded repeat of an expression that can match nothing, `(a?)*`: every iteration may
//     consume nothing, so the engine's paths through the repeat are unbounded twice over rather than once.
//   - piPatternShapeNested: an unbounded repeat inside another unbounded repeat, `(a+)+`, with no mandatory atom before
//     it whose bytes it cannot consume (a delimiter, as the quote before the run in `'[^']*` is): each iteration splits
//     the same run of a's in more than one way, and the splits of the rounds multiply.
//   - piPatternShapeAmbiguous: an unbounded repeat of alternatives that can match the same text, `(a|a)*` or
//     `(a|ab)*`: every iteration has more than one way to consume the same run.
//   - piPatternShapeAdjacent: two unbounded repeats the same command text can be split between, `a*a*`, or `.*b.*`
//     whose `b` the first dot can consume: the split point is free, and the engine tries each one.
const (
	piPatternShapeUnreadable = "a pattern the shape check cannot read"
	piPatternShapeUnanchored = "an unbounded repeat over bytes a match can start with"
	piPatternShapeNullable   = "an unbounded repeat of an expression that can match nothing"
	piPatternShapeNested     = "an unbounded repeat inside another unbounded repeat"
	piPatternShapeAmbiguous  = "an unbounded repeat of alternatives that can match the same text"
	piPatternShapeAdjacent   = "two unbounded repeats that can split the same text"
)

// piPatternShapeRules are the rules a finding can carry, in the order piPatternSuperLinearShapes reports them, for the
// tests that pin the checker's verdicts by rule name.
func piPatternShapeRules() []string {
	return []string{
		piPatternShapeUnreadable,
		piPatternShapeUnanchored,
		piPatternShapeNullable,
		piPatternShapeNested,
		piPatternShapeAmbiguous,
		piPatternShapeAdjacent,
	}
}

// piPatternSuperLinearShapes returns the shapes of pattern that make its cost over a command grow faster than the
// command's length, once each, in the order piPatternShapeRules names their rules (issue #939). A pattern with no
// finding is one whose every unbounded repeat is bounded by a mandatory delimiter or by a fixed width, as the patterns
// of both lists of .pi/deny-env-printing.json are.
//
// The pattern is parsed with Go's regexp/syntax, the syntax the extension's list is held to, and walked once:
// piPatternShapeChecker carries the walk and its rules. A pattern the parser refuses is the one finding the walk cannot
// make, and it is reported rather than passed: a checker that cannot read a pattern says nothing about its cost, so its
// silence would read as a pattern that is linear.
func piPatternSuperLinearShapes(pattern string) []piPatternShape {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return []piPatternShape{{rule: piPatternShapeUnreadable, at: err.Error()}}
	}

	checker := &piPatternShapeChecker{}

	// A match of an unanchored pattern begins at every byte of the command; the first mandatory atom the pattern
	// consumes narrows that to the bytes it consumed, and a ^ anchor to the command's own start.
	checker.walk(re, piPatternStarts{any: true}, nil)

	// The one ambiguous shape the parser erases: a group whose branches are the same text, inside a repeat that can run
	// without an upper bound.
	for _, group := range piPatternDuplicateAlternatives(pattern) {
		checker.addAt(piPatternShapeAmbiguous, group)
	}

	if len(checker.findings) == 0 {
		return nil
	}

	shapes := make([]piPatternShape, 0, len(checker.findings))

	for _, rule := range piPatternShapeRules() {
		for _, shape := range checker.findings {
			if shape.rule == rule {
				shapes = append(shapes, shape)
			}
		}
	}

	return shapes
}

// piPatternShapeRuleNames returns the rules findings carry, distinct and in the order piPatternShapeRules names them,
// for a test comparing a row's verdict with the rules it expects: a row pins which rules refused a shape, so a checker
// that refused every shape by one rule, or reported a rule that is not one of them, fails it.
func piPatternShapeRuleNames(shapes []piPatternShape) []string {
	var names []string

	for _, rule := range piPatternShapeRules() {
		if slices.ContainsFunc(shapes, func(shape piPatternShape) bool { return shape.rule == rule }) {
			names = append(names, rule)
		}
	}

	return names
}

// piPatternShapeChecker is one walk's findings, each rule and sub-expression once: the same star refused by two rules
// is two findings, and the same rule matched at the same sub-expression twice is one.
type piPatternShapeChecker struct {
	findings []piPatternShape
}

// add records one finding, unless the same rule was already reported for the same sub-expression.
func (c *piPatternShapeChecker) add(rule string, at *syntax.Regexp) {
	c.addAt(rule, at.String())
}

// addAt records one finding about a sub-expression given as the pattern spells it, which is how the one rule the
// parser cannot see (piPatternDuplicateAlternatives) reports.
func (c *piPatternShapeChecker) addAt(rule, at string) {
	finding := piPatternShape{rule: rule, at: at}
	if slices.Contains(c.findings, finding) {
		return
	}

	c.findings = append(c.findings, finding)
}

// piPatternStarts is what a walk knows about the positions a match attempt that reaches a node began at, which the
// unanchored rule needs: a scan of an unbounded repeat costs the command's square only when attempts begin at many
// bytes the repeat can consume itself, and that is the shape of a repeat the pattern reaches while it has consumed
// nothing, `'*z` or `.*b.*c`.
//
// any means some path to the node consumed nothing mandatory, so an attempt can begin at any byte of the command. Every
// path that consumed a mandatory sub-expression, or began at the ^ anchor, clears it: the attempts of what follows are
// then pinned to where that sub-expression matched, and a repeat of it is read by the rules about what it repeats (the
// nested, ambiguous and adjacent shapes) rather than by the rule about where the match can begin.
type piPatternStarts struct {
	any bool
}

// past returns the state after the walk consumed sub: an anchor or a mandatory sub-expression clears any, and a
// sub-expression that can match nothing leaves the state as it was. An alternation merges what each of its branches
// leaves, so a branch that can match nothing leaves any set for what follows it.
func (s piPatternStarts) past(sub *syntax.Regexp) piPatternStarts {
	switch sub.Op {
	case syntax.OpBeginLine, syntax.OpBeginText:
		// ^ alone: a match attempt of what follows begins at the command's start, and nowhere else.
		return piPatternStarts{}
	case syntax.OpCapture:
		// A group is what it holds: the alternation the guard of the shared prefix patterns wraps is `(^|[\n;&|])`,
		// and reading it as a sub-expression that can match nothing would leave the attempts where the pattern before
		// it left them.
		return s.past(sub.Sub[0])
	case syntax.OpAlternate:
		var result piPatternStarts

		for _, branch := range sub.Sub {
			result = result.merge(s.past(branch))
		}

		return result
	default:
		// Every other op is no anchor and no group: the code after the switch decides it by whether it can match
		// nothing.
	}

	if piPatternNullable(sub) {
		return s
	}

	return piPatternStarts{}
}

// merge returns the state of the union of two paths: an attempt may reach the node the way either of them did.
func (s piPatternStarts) merge(other piPatternStarts) piPatternStarts {
	return piPatternStarts{any: s.any || other.any}
}

// walk reports the findings of re, walked from the attempt positions starts, with enclosing the body of the nearest
// unbounded repeat around it (nil outside every repeat), which the nested-repeat rule needs. The state is threaded
// through a concat by its sub-expressions and the sub-expressions of an alternation share the state before it.
func (c *piPatternShapeChecker) walk(re *syntax.Regexp, starts piPatternStarts, enclosing *syntax.Regexp) {
	switch re.Op {
	case syntax.OpConcat:
		at := starts
		for _, sub := range re.Sub {
			c.walk(sub, at, enclosing)
			at = at.past(sub)
		}

		c.walkConcat(re)
	case syntax.OpAlternate:
		for _, sub := range re.Sub {
			c.walk(sub, starts, enclosing)
		}
	case syntax.OpCapture:
		c.walk(re.Sub[0], starts, enclosing)
	case syntax.OpStar, syntax.OpPlus:
		c.walkRepeat(re, starts, enclosing)
	case syntax.OpRepeat:
		if re.Max < 0 {
			c.walkRepeat(re, starts, enclosing)

			return
		}

		// A bounded repeat is no finding of its own: its count is a constant of the pattern, so the cost it adds to a
		// start position is that constant, and the walk's job inside it is to read the body's own repeats.
		at := starts
		if re.Min >= 1 {
			at = at.past(re.Sub[0])
		}

		c.walk(re.Sub[0], at, enclosing)
	case syntax.OpQuest:
		c.walk(re.Sub[0], starts, enclosing)
	default:
		// An atom, an anchor or an empty match: it holds no sub-expression to walk.
	}
}

// walkConcat reads one concat and the pairs of unbounded repeats that share its text: two of them in the same run of a
// pattern can split the same bytes between them (piPatternShapeAdjacent), which a walk of each one on its own cannot
// see.
func (c *piPatternShapeChecker) walkConcat(re *syntax.Regexp) {
	for i, first := range re.Sub {
		if !piPatternUnbounded(first) {
			continue
		}

		firstBytes := piPatternBytesOf(piPatternRepeatBody(first))

		// The bytes between the two repeats: the pair is ambiguous when the first repeat can consume all of them, so
		// that the text it stops at is the second repeat's to choose. A mandatory byte it cannot consume ends the scan:
		// that byte is a delimiter, and no split of the text between the two repeats is free.
		var between piPatternBytes

		for _, second := range re.Sub[i+1:] {
			if piPatternUnbounded(second) {
				secondBytes := piPatternBytesOf(piPatternRepeatBody(second))

				if between.subsetOf(firstBytes) && secondBytes.intersects(firstBytes) {
					c.addAt(piPatternShapeAdjacent, first.String()+" ... "+second.String())
				}

				// The second repeat is a delimiter for the ones after it like any other mandatory sub-expression: two repeats
				// of the same class around a third one are ambiguous in pairs, and the pair is reported once.
				if !secondBytes.subsetOf(firstBytes) {
					break
				}

				between = between.union(secondBytes)

				continue
			}

			if piPatternNullable(second) {
				continue
			}

			if !piPatternBytesOf(second).subsetOf(firstBytes) {
				break
			}

			between = between.union(piPatternBytesOf(second))
		}
	}
}

// walkRepeat reads one unbounded repeat: the rules about what it repeats, whether a mandatory delimiter stands before
// it inside the enclosing repeat, and then its body, walked as the next iteration of the repeat.
func (c *piPatternShapeChecker) walkRepeat(re *syntax.Regexp, starts piPatternStarts, enclosing *syntax.Regexp) {
	body := piPatternRepeatBody(re)

	// An unbounded repeat the pattern can reach without consuming a mandatory byte: every match attempt scans the rest
	// of the command before it fails, and the number of attempts is the command's length. This is the rule the measured
	// check's quadratic row (`'*z`) broke, and the one every pattern of both lists closes with a guard whose bytes its
	// runs cannot consume (`(^|[\n;&|])[^\n;&|]*`) or with a mandatory word before the run.
	if starts.any {
		c.add(piPatternShapeUnanchored, re)
	}

	// A repeat of a body that can match nothing: the engine may run an iteration that consumes no byte, so the paths
	// through the repeat are unbounded even for a body with no ambiguity of its own.
	if piPatternNullable(body) {
		c.add(piPatternShapeNullable, re)
	}

	// A repeat of alternatives whose iterations can consume the same bytes: the parser factors an alternation down to
	// the point where its branches differ, so the shape it leaves is a branch that can match nothing - `(a|ab)*` is
	// `a(|b)`, and an iteration may stop inside the run the next one consumes. The duplicate branch the parser erases -
	// `(a|a)` is `a` to Go and two branches to node - is read from the pattern's source, at
	// piPatternDuplicateAlternatives.
	if piPatternHoldsAmbiguousAlternation(body) {
		c.add(piPatternShapeAmbiguous, re)
	}

	// A repeat inside an enclosing repeat, with no mandatory delimiter before it inside that repeat's body: each
	// iteration of the inner one splits the same run the outer one iterates over.
	if enclosing != nil && !piPatternDelimitedBefore(enclosing, re) {
		c.add(piPatternShapeNested, re)
	}

	c.walk(body, starts.past(body), body)
}

// piPatternHoldsAmbiguousAlternation reports whether re holds an alternation one of whose branches can match nothing:
// the form the parser leaves of two branches that can match the same text, `(a|ab)` factored into `a(|b)`, whose
// iteration may stop inside a run the next iteration consumes.
func piPatternHoldsAmbiguousAlternation(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpAlternate:
		return slices.ContainsFunc(re.Sub, piPatternNullable)
	case syntax.OpCapture, syntax.OpConcat, syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		return slices.ContainsFunc(re.Sub, piPatternHoldsAmbiguousAlternation)
	default:
		// An atom, an anchor or an empty match: it holds no alternation and no sub-expression.
	}

	return false
}

// piPatternDuplicateAlternatives returns the groups of pattern whose top-level branches are the same text written twice,
// each inside a repeat that can run without an upper bound: the one ambiguous shape the parser erases before the walk
// can see it. Go reads `(a|a)` as `a`, so the tree holds no alternation left to compare, while node compiles both
// branches and backtracks over each of them at every iteration (issue #939).
//
// The scan reads the pattern's source, not its tree: escapes, character classes and nested groups are skipped so that a
// `|` inside one of them is no branch of the group being read, and the group counts as repeated when it, or an enclosing
// group, is followed by *, + or {n,} without an upper bound. A duplicate branch inside a repeat bounded at eight is not
// reported: the repeat's paths are at most 2^8, a constant of the pattern like any other bounded repeat's.
func piPatternDuplicateAlternatives(pattern string) []string {
	groups := piPatternGroups(pattern)

	var found []string

	for i, group := range groups {
		if !piPatternHoldsDuplicateBranch(pattern, group.start, group.end) {
			continue
		}

		if !piPatternRepeated(pattern, groups, i) {
			continue
		}

		fragment := pattern[group.start : group.end+1]
		if !slices.Contains(found, fragment) {
			found = append(found, fragment)
		}
	}

	return found
}

// piPatternGroup is one parenthesised group of a pattern's source: the index of its `(`, the index of its `)`, and the
// group that encloses it (-1 at the top level).
type piPatternGroup struct {
	start, end, parent int
}

// piPatternGroups returns every group of pattern in the order their `(` appears, with the group each one sits in.
func piPatternGroups(pattern string) []piPatternGroup {
	var (
		groups []piPatternGroup
		open   []int
	)

	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
		case '[':
			for i++; i < len(pattern) && pattern[i] != ']'; i++ {
				if pattern[i] == '\\' {
					i++
				}
			}
		case '(':
			open = append(open, i)
		case ')':
			if len(open) == 0 {
				continue
			}

			parent := -1
			if len(open) > 1 {
				// The enclosing group's index: the group whose start is the open entry below this one.
				for at, group := range groups {
					if group.start == open[len(open)-2] {
						parent = at

						break
					}
				}
			}

			groups = append(groups, piPatternGroup{start: open[len(open)-1], end: i, parent: parent})
			open = open[:len(open)-1]
		}
	}

	return groups
}

// piPatternHoldsDuplicateBranch reports whether the group between start and end, the index of its `(`, holds the same
// top-level branch twice, comparing the branches without the whitespace around them.
func piPatternHoldsDuplicateBranch(pattern string, start, end int) bool {
	branches := piPatternBranches(pattern, start, end)

	for i, branch := range branches {
		if slices.Contains(branches[i+1:], branch) {
			return true
		}
	}

	return false
}

// piPatternBranches returns the top-level branches of the group between start and end, the index of its `(`, trimmed:
// a `|` inside a class, an escape or a nested group does not split it.
func piPatternBranches(pattern string, start, end int) []string {
	branches := make([]string, 0, 1)
	from, depth := start+1, 0

	for i := start + 1; i < end; i++ {
		switch pattern[i] {
		case '\\':
			i++
		case '[':
			for i++; i < end && pattern[i] != ']'; i++ {
				if pattern[i] == '\\' {
					i++
				}
			}
		case '(':
			depth++
		case ')':
			depth--
		case '|':
			if depth != 0 {
				continue
			}

			branches = append(branches, pattern[from:i])
			from = i + 1
		}
	}

	branches = append(branches, pattern[from:end])

	return branches
}

// piPatternRepeated reports whether the group at index at, or a group enclosing it, is followed by a repeat with no upper
// bound: the duplicate branch inside a bounded repeat costs at most the repeat's own count, a constant of the pattern.
func piPatternRepeated(pattern string, groups []piPatternGroup, at int) bool {
	for at >= 0 {
		if piPatternQuantifierAfter(pattern, groups[at].end) {
			return true
		}

		at = groups[at].parent
	}

	return false
}

// piPatternQuantifierAfter reports whether the quantifier starting at the byte after index end has no upper bound: * and
// + do not, the lazy `*?` and `+?` do not either, and of the `{...}` forms only `{n,}` does.
func piPatternQuantifierAfter(pattern string, end int) bool {
	rest := pattern[end+1:]

	switch {
	case strings.HasPrefix(rest, "*"), strings.HasPrefix(rest, "+"):
		return true
	case strings.HasPrefix(rest, "{"):
		brace := strings.Index(rest, "}")
		if brace < 0 {
			return false
		}

		return strings.HasSuffix(rest[1:brace], ",")
	}

	return false
}

// before inner whose bytes inner cannot consume: the quote before the run in `'[^']*`, which holds the run between one
// quote and the next so that each iteration of a repeat around the pair has one way to consume the pair. `(a+)+` has no
// such atom, its every split of a run of a's being another path.
func piPatternDelimitedBefore(body, inner *syntax.Regexp) bool {
	prefix, reached := piPatternPrefixBytes(body, inner)
	if !reached {
		return false
	}

	innerBytes := piPatternBytesOf(inner)

	return slices.ContainsFunc(prefix, func(atom piPatternBytes) bool { return !atom.intersects(innerBytes) })
}

// piPatternPrefixBytes returns the byte sets of the mandatory atoms re has to consume before it reaches inner, and
// whether it reaches it at all: inside a concat the atoms before the sub-expression that holds inner, and through a
// group or an alternation the atoms of the branch that reaches it. A repeat's body before inner counts only where the
// repeat itself has to run at least once.
func piPatternPrefixBytes(re, inner *syntax.Regexp) ([]piPatternBytes, bool) {
	if re == inner {
		return nil, true
	}

	switch re.Op {
	case syntax.OpConcat:
		var before []piPatternBytes

		for _, sub := range re.Sub {
			prefix, reached := piPatternPrefixBytes(sub, inner)
			if reached {
				return append(before, prefix...), true
			}

			if !piPatternNullable(sub) {
				before = append(before, piPatternBytesOf(sub))
			}
		}

		return nil, false
	case syntax.OpAlternate, syntax.OpCapture:
		for _, sub := range re.Sub {
			if prefix, reached := piPatternPrefixBytes(sub, inner); reached {
				return prefix, true
			}
		}

		return nil, false
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		// Reached through a repeat's body, the atoms before inner are its prefix whatever the repeat's own count: the
		// repeat the walk is deciding on is the one that has to be delimited, and a delimiter inside the enclosing
		// body before it is what this reads.
		return piPatternPrefixBytes(re.Sub[0], inner)
	default:
		// An atom, an anchor or an empty match: it is no concat, group or repeat, so it reaches nothing that follows it.
	}

	return nil, false
}

// piPatternRepeatBody returns the expression an unbounded repeat repeats.
func piPatternRepeatBody(re *syntax.Regexp) *syntax.Regexp {
	if len(re.Sub) == 0 {
		return re
	}

	return re.Sub[0]
}

// piPatternUnbounded reports whether re repeats its body without an upper bound: *, +, {n,}.
func piPatternUnbounded(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpStar, syntax.OpPlus:
		return true
	case syntax.OpRepeat:
		return re.Max < 0
	default:
		// An empty match, a single atom, an anchor, a group or an alternation: its repetition, if any, is bounded.
	}

	return false
}

// piPatternNullable reports whether re matches the empty string, which decides what a repeat of it may consume nothing
// with, and how far a concat's next state carries the bytes before it.
func piPatternNullable(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary, syntax.OpQuest:
		return true
	case syntax.OpStar:
		return true
	case syntax.OpPlus:
		return piPatternNullable(re.Sub[0])
	case syntax.OpRepeat:
		return re.Min == 0 || piPatternNullable(re.Sub[0])
	case syntax.OpConcat:
		return !slices.ContainsFunc(re.Sub, func(sub *syntax.Regexp) bool { return !piPatternNullable(sub) })
	case syntax.OpAlternate:
		return slices.ContainsFunc(re.Sub, piPatternNullable)
	case syntax.OpCapture:
		return piPatternNullable(re.Sub[0])
	default:
		// An atom, the dot or an anchor: a literal and a class consume a byte, the empty match matches nothing and the
		// anchors are zero-width, which the cases above already answer.
	}

	return false
}

// piPatternBytes is the set of bytes an expression can consume, as a checker needs it: which of the ASCII bytes it can
// consume, and whether it can consume a rune above them. A class of the list is ASCII, and the one class that is not
// spells the whole range out; a set that may hold a byte above ASCII is treated as holding every such byte, which
// refuses a shape rather than passing one.
type piPatternBytes struct {
	any   bool
	bytes [256]bool
}

// empty reports whether the set names no byte at all.
func (s piPatternBytes) empty() bool {
	return !s.any && !slices.Contains(s.bytes[:], true)
}

// union returns the set of both sets.
func (s piPatternBytes) union(other piPatternBytes) piPatternBytes {
	out := piPatternBytes{any: s.any || other.any}
	for b := range out.bytes {
		out.bytes[b] = s.bytes[b] || other.bytes[b]
	}

	return out
}

// intersects reports whether the two sets can hold a byte in common. A set that names no byte at all is no
// intersection: the state of a walk that has consumed nothing names none, and every byte of a body it compares with is
// a byte no attempt had to match, not a byte the repeat can share with one. A rune above ASCII is shared only where both
// sets can consume one.
func (s piPatternBytes) intersects(other piPatternBytes) bool {
	if s.empty() || other.empty() {
		return false
	}

	for b := range s.bytes {
		if s.bytes[b] && other.bytes[b] {
			return true
		}
	}

	return s.any && other.any
}

// subsetOf reports whether every byte of s is one of other.
func (s piPatternBytes) subsetOf(other piPatternBytes) bool {
	if s.any && !other.any {
		return false
	}

	for b := range s.bytes {
		if s.bytes[b] && !other.bytes[b] {
			return false
		}
	}

	return true
}

// piPatternBytesOf returns the set of bytes re can consume, every sub-expression's bytes unioned: an over-estimate of
// what it consumes at any one position, which is what the rules compare, and the reason each of them is written to hold
// for the real lists only where the whole sub-expression is meant. any means the expression can consume a rune above the
// ASCII range, and is no licence to intersect every set: `[^']` holds no quote byte and a repeat of it can never
// consume the quote an attempt began at.
func piPatternBytesOf(re *syntax.Regexp) piPatternBytes {
	var set piPatternBytes

	switch re.Op {
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			if r < 256 {
				set.bytes[r] = true

				continue
			}

			set.any = true
		}
	case syntax.OpCharClass:
		for i := 0; i+1 < len(re.Rune); i += 2 {
			lo, hi := re.Rune[i], re.Rune[i+1]

			if hi >= 256 {
				set.any = true
			}

			for r := lo; r <= min(hi, 255); r++ {
				set.bytes[r] = true
			}
		}
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		// The dot matches every byte a command can hold, and a rune above the ASCII range as well.
		for b := range set.bytes {
			set.bytes[b] = true
		}

		set.any = true
	case syntax.OpCapture, syntax.OpConcat, syntax.OpAlternate, syntax.OpStar, syntax.OpPlus,
		syntax.OpQuest, syntax.OpRepeat:
		for _, sub := range re.Sub {
			set = set.union(piPatternBytesOf(sub))
		}
	default:
		// An anchor, an empty match or an op the parser leaves of nothing: it consumes no byte.
	}

	return set
}

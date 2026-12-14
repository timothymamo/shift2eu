// Holds the patterns of .pi/deny-env-printing.json, both lists, to a shape whose cost over a command grows at most
// linearly with the command's length (issue #939).
//
// The check is static, and that is the change: until issue #939 the cost was measured. piQuadraticPatterns timed every
// pattern over every growth command in node, in CPU time relative to a reference match measured beside it, and judged a
// pattern quadratic when its time over the 32 KiB command grew more than eight times over the time over the command cut
// at 8 KiB. That measurement was a timing test on a default test run, which CLAUDE.md's Testing section forbids, and it
// failed under load with no pattern changed twice before (issues #866 and #893), each time widening a bound of a check
// that gates unrelated merges. What is left here reads each pattern's shape and nothing of the machine, and a pattern
// the checker cannot read at all is refused rather than assumed cheap.
//
// What the static check holds, one rule each, all of them a backtracking fan-out that grows with the command's length
// faster than the command does: an unbounded repeat whose bytes a match attempt can start with, `'*z`, or one that can
// consume the bytes of the mandatory atom that pinned the attempt, `x[^y]*z` and `git.*token`
// (piPatternShapeUnanchored); an unbounded repeat of an expression that can match nothing, `(a?)*`
// (piPatternShapeNullable); an unbounded repeat inside another unbounded repeat that no mandatory delimiter stands
// before, `(a+)+`, or a variable length inside one, `(a{1,8})+` and `(?:a?a)*` (piPatternShapeNested); an unbounded repeat
// of alternatives that can match the same text, `(a|a)*` and `(a|b|ab)*`, read from the pattern's source so that the form
// the parser merges the branches into cannot hide it (piPatternShapeAmbiguous); two unbounded repeats that can split
// the same text, `a*a*` and `x(.*)(.*)y`, read through the groups around them and through a bounded repeat of two or more
// over its own body, `(a+){8}` (piPatternShapeAdjacent); two bounded runs of one class in sequence whose numbers of
// lengths multiply past 4096, `[^a]{0,512}[ \t][^a]{0,512}`, the product of bounded runs that is a constant to every
// rule above while it is seconds to the engine pi runs, read through the `?` groups and the captures around the runs
// (piPatternShapeMultipliedRuns, round 5's audit, finding AI, and round 6's audit, finding L1, and review, finding BC,
// issue #957); and a pattern
// the checker cannot read (piPatternShapeUnreadable). Each rule's reasoning is written down at piPatternShape's rules
// and pinned, accepted and refused, by TestPiPatternSuperLinearShapes (pienvdenycostgrowth_test.go).
//
// What the static check does not hold, and the timing check did: the absolute cost of the list over one command (the
// 40-reference-unit sum, about a second on the VM, that bounded an agent's wait on a list that is linear and slow
// together), and the engine's own behaviour on any one command (a shape rule says the same of every engine that
// backtracks without a memo across start positions, and nothing of the constant an attempt costs). A shape the check
// refuses is therefore not always a slower command: it is a shape whose cost can grow faster than the command's length,
// and piPatternShapeExceptions records the findings the two lists are accepted with today, each with the node
// measurement behind its reason (a scratch probe, never a test: no default test reads a clock, CLAUDE.md's Testing).
// The growth commands the timing check ran are still pinned, as the answer the lists give them at their full 32 KiB
// length (TestPiEnvDenyListsAnswerTheCommandsAtThirtyTwoKilobytes, pienvdenyreviewer_test.go), so a pattern rewritten
// into another shape that refuses or allows another command still fails a test. The pipe arm of patterns[62] cost
// seconds over a command of `go env GOENV ` repeated to the bound, and the rule that refuses that shape reads it
// statically, as the runs whose lengths multiply (piPatternShapeMultipliedRuns, round 5's audit, finding AI).
//
// This is no decision procedure for node's backtracking, and it does not claim to be one. Each rule reads the shapes its
// own doc and the rows of TestPiPatternSuperLinearShapes name, and it says nothing about a shape those rows do not hold:
// the rules and the rows are the specification, and a pattern outside them can still be super-linear and pass here. The
// shapes known to be outside them are listed at piPatternShapeRules, with the reason each is left out; one that is found
// later is a row and a rule to add, not a claim this check already made. It is also an over-approximation of the shapes
// it does read and of nothing more: a finding says the cost can grow faster than the command, never that it does on every
// command, which is why a false positive of a rule for one pattern is recorded rather than removed.
package architecture_test

import (
	"encoding/json"
	"regexp/syntax"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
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
// An exception is one finding and not one pattern or one rule: piPatternShapeExceptions names the entry of the file, the
// rule, and the sub-expression the finding prints, so a new super-linear shape in a pattern that already holds an
// exception fails here instead of riding on the recorded one. Each recorded reason says why the rule's finding is a
// false positive for that pattern, with the node measurement behind it, and
// TestPiPatternShapeExceptionsAreRecorded pins the whole finding list of every excepted pattern. Until issue #939 a
// pattern was exempted from the measured check whole, by an entry of piPatternCostExceptions with a ceiling of its own;
// that escape hatch is gone.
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
			if excused, ok := piPatternShapeExceptionFor(entry.name, shape.rule, shape.at); ok {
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
// with today (issue #939): the entry of the file, the rule its shape is refused by, the sub-expression the finding prints,
// and why it is accepted anyway.
//
// It is a record and not a permission. TestPiPatternShapeExceptionsAreRecorded holds every entry to a pattern the file
// holds and a finding the check makes, and pins the whole finding list of every pattern an entry names, so an entry that
// no longer covers one, a pattern the list moved, a source the check accepts again and a finding added beside a recorded
// one all fail that test. The list test refuses every finding no entry covers, so a new shape fails there. Widening the
// list is a decision for the maintainer, not a line to add: each entry is a shape whose cost can grow with the square of
// the command's length and which a 32 KiB command can still reach, and the fix is the one the patterns' own rows of issue
// #815 wrote: a bounded run, a bounded group repeat, or a mandatory delimiter between the two repeats.
type piPatternShapeException struct {
	name string // the entry of the file the exception is for, as piEnvDenyEntries names it: patterns[5], reviewerPatterns[0]
	rule string // the rule piPatternSuperLinearShapes refuses the entry by
	at   string // the sub-expression the finding prints, as piPatternShape.at holds it: the finding accepted, not its rule
	why  string // why the entry is accepted today: why the rule's finding is a false positive for that pattern, or, where node measures it slow, the measurement and the reason it is accepted anyway
}

// piPatternShapeExceptions are the findings the two lists are accepted with today (issue #939): eight findings of seven
// patterns, each of them found while the shape check replaced the measured one, and each accepted with the reason its
// pattern keeps it: the two compgen-arm findings of patterns[5], the `/proc` run of patterns[9], the
// `systemctl ... show ... otelcol` pair of patterns[37], the bounded `t` cluster of patterns[43], the option cluster of
// reviewerPatterns[0], the `${...}` run of reviewerPatterns[12] and the option run of the `hash ... -p` pattern,
// reviewerPatterns[22]. Most are false positives of a rule for the pattern that holds it rather than a cost node
// measures; reviewerPatterns[12]'s is not, and says so, with the reason it is accepted anyway (round 6 of issue #957).
// Each says why with the node measurement behind it (a node run under .scratch/, never a committed test: no default test
// reads a clock); patterns[37]'s and reviewerPatterns[22]'s say too why the rewrite the rule asks for costs a verdict,
// an exact one needing a word-level complement or a byte-level one that the lists' bounds cannot hold.
//
// The four findings node measured super-linearly and issue #959 rewrites are not recorded here: the `[A-Za-z]*e[A-Za-z]*`
// flag cluster of
// patterns[6] and the same cluster in reviewerPatterns[0]'s config arm, the `[A-Za-z]*t[A-Za-z]*` cluster of
// reviewerPatterns[24]'s status arm, and the run after reviewerPatterns[9]'s options. Issue #959 rewrites those four
// patterns so that their cost over the commands the 32 KiB cases pin grows at most linearly, and
// TestPiEnvDenyPatternsHaveNoSuperLinearShape refuses the list again if one of the four shapes comes back.
var piPatternShapeExceptions = []piPatternShapeException{
	{
		name: "patterns[5]",
		rule: piPatternShapeUnanchored,
		at:   "(?-s:.*)",
		why:  "the compgen arm's `.*[ \t]-A`: the dot can consume the `compgen` word and the blanks after it, so the rule reads every start position's attempt as one scanning to the end. node measures the pattern linear over the command of that shape, 0.01 ms at 8 KiB against 0.05 ms at 32 KiB of `compgen ` and a run of a's (a scratch probe), since the engine refuses the shape by the `-A` literal it must find: a false positive of the rule, not a slow pattern",
	},
	{
		name: "patterns[5]",
		rule: piPatternShapeAdjacent,
		at:   "[\\t ]+ ... (?-s:.*)",
		why:  "the same compgen arm, `compgen[ \\t]+.*[ \\t]-A`: the blanks and the dot star are two unbounded repeats with nothing between them, so the rule reads the star as one the blanks can split. node measures the pattern linear over the command of that shape, 0.01 ms at 8 KiB against 0.05 ms at 32 KiB of `compgen ` and a run of a's, 0.01 ms against 0.05 ms of `compgen ` and a run of a's and `-A` (a scratch probe): the `-A` literal the arm must find bounds each attempt, so this is a false positive of the rule, not a slow pattern",
	},
	{
		name: "patterns[9]",
		rule: piPatternShapeUnanchored,
		at:   "[^\\t\\n\\f\\r /]*",
		why:  "the `pro[^/\\s]*` run before the `/+` of the `/proc` path: the run can consume the `pro` the start is pinned to, so the rule reads every start position of a command of `pro`s as one scanning to the end. node measures the pattern linear there, 0.012 ms at 8 KiB against 0.048 ms at 32 KiB (a scratch probe), since the engine refuses the shape by the `/environ` literal it must find: a false positive of the rule",
	},
	{
		name: "patterns[37]",
		rule: piPatternShapeMultipliedRuns,
		at:   "[^\\n&;\\|]{0,512} ... [\\t ] ... show ... \\b ... [^\\n&;\\|]{0,512}",
		why:  "the `systemctl ... show ... otelcol` pair, a false positive of the rule for this pattern (round 5 of issue #957, finding AI): the `[\\t ]show\\b` literal between the two runs has to match after every split of the first, so a start tries at most the ` show` words its own 512-byte window holds and never the 513 times 513 splits the rule counts. node measures the pattern linear over the command of that shape, 17 ms at 8 KiB against 71 ms at 32 KiB of `systemctl show ` repeated (a scratch probe, round 5 of issue #957): a bounded constant per start, not a cost that grows faster than the command. An exact linear rewrite does not fit the lists' bounds either (a group repeat of at most eight, Go's repeat count of at most 1000), since it needs a word-level complement of `[\\t ]show\\b`, and the one bounded rewrite found, a `\\w`-delimited chain, stops refusing `systemctl -w -w -w -w -w -w -w -w -w show otelcol`, a command the pattern must still read. The finding is accepted with this record and the pattern is not rewritten (issue #957)",
	},
	{
		name: "patterns[43]",
		rule: piPatternShapeAdjacent,
		at:   "[A-Za-z]* ... t ... [A-Za-z]*",
		why:  "the token flag's `-[A-Za-z]*t[A-Za-z]*`, a false positive of the rule for this pattern: the cluster is the pattern's last item, so the first `t` a split finds ends the attempt in a match, and a segment over 512 bytes matches the `{513}` branch instead of the cluster, so no split of the cluster is tried against the text after it. node measures the pattern at 3 times its 8 KiB cost on 32 KiB (0.01 ms against 0.02 ms on `gh auth status -` and a run of t's, a scratch probe). The reviewer's gh auth status pattern holds the same cluster with a terminator after it that every split must still match, and there node measures 16 times: that cluster's first run is the one issue #959 rewrote, where this one stays as it is, since no split of it costs anything",
	},
	{
		name: "reviewerPatterns[0]",
		rule: piPatternShapeAdjacent,
		at:   "[A-Za-z]* ... [CDMcdfmtu] ... [^\\t\\n\\f\\r ]*",
		why:  "the option cluster `-[A-Za-z]*[dDmMcCfut]\\S*`, a false positive of the rule: the class letter the two runs split is not the text the second run then scans, `\\S*` being every non-blank byte, so a command that repeats the cluster costs one scan per occurrence, and node measures the pattern at 4 times its 8 KiB cost on 32 KiB (0.12 ms against 0.49 ms on `-ad` repeated, 0.17 against 0.66 ms on `-aC` repeated, a scratch probe)",
	},
	{
		name: "reviewerPatterns[12]",
		rule: piPatternShapeUnanchored,
		at:   "[^\\n\\}]*",
		why:  "the `\\$\\{` arm's `[^\\n\\}]` run inside a `${...}`: the run can consume the `{` the start is pinned to, so the rule reads every expansion of a command of `${`s as one scanning to the next `}`. This one is not a false positive: node measures the pattern quadratic there, 18 ms at 8 KiB against 32 KiB of `${` repeated at a cost that varies with the machine, 230 to 380 ms in one round's run and 518 to 1044 ms in the other's (round 6's audit and review of issue #957, scratch probes), and the growth is the square of the command's length. It is accepted with that measured, and not as linear: the extension refuses a command over 32 KiB unread, so 32 KiB bounds the input, and the measured cost there is about half a second to a second per command, bounded by that cap; and no verdict-preserving rewrite exists in Go's `regexp`, which has no lookahead: `\\{[^{}\\n]*\\}` stops refusing `${a{b}`, and a `{0,512}` bound around the run stops refusing a longer expansion, both commands the arm must still read. The finding is accepted with this record and the pattern is not rewritten (issue #939, round 6 of issue #957)",
	},
	{
		name: "reviewerPatterns[22]",
		rule: piPatternShapeMultipliedRuns,
		at:   "[^\\n&;\\|]{0,512} ... [\\t ] ... [\"'\\\\]* ... - ... [\"'A-Z\\\\a-z]{0,16}",
		why:  "the `hash ... -p` pattern's optional 512-byte run before the quoted `-` cluster, a false positive of the rule (round 6 of issue #957): the run holds every byte the cluster's `[\"'A-Z\\\\a-z]{0,16}` can take, so the rule counts the 513 splits of the run times the 17 lengths of the cluster, while every split but the run's own length needs a `[\\t ]` and a `-` right after it and ends the attempt where it finds none. node measures the pattern linear over the command of that shape, `hash -` and a run of a's repeated: best of three, 0.83 ms at 8 KiB against 3.0 ms at 32 KiB, the worst input found, about four times the 8 KiB cost. An exact linear rewrite does not fit the lists' bounds either: every byte of the `-` cluster's text is a byte the 512-byte run takes, so no delimiter can stand between them, and a delimited chain of at most eight levels stops refusing a `-p` after more than eight dashes or words, a command the pattern must still read. The finding is accepted with this record and the pattern is not rewritten (issue #957)",
	},
}

// piPatternShapeExceptionFor returns the exception recorded for one finding, and whether the list holds one: the entry
// of the file, the rule and the sub-expression together, so an exception accepts the finding it names and no other one of
// that rule in that pattern.
func piPatternShapeExceptionFor(name, rule, at string) (piPatternShapeException, bool) {
	for _, exception := range piPatternShapeExceptions {
		if exception.name == name && exception.rule == rule && exception.at == at {
			return exception, true
		}
	}

	return piPatternShapeException{}, false
}

// TestPiPatternShapeExceptionsAreRecorded holds piPatternShapeExceptions to the list it exempts findings of: every entry
// names a pattern of .pi/deny-env-printing.json, carries a rule the checker decides by, is the finding that pattern's
// shape really makes at the sub-expression the entry names, and holds the reason it is accepted written down (issue
// #939). An entry the file no longer holds, a rule the checker does not have, an entry whose shape is now clean, an entry
// with no reason and a finding the entry's pattern makes that no entry names all fail here: the list is a record of the
// super-linear shapes the two lists hold today, and a record that stopped matching is one the maintainer would read as a
// bound it is not.
//
// The rows pin each excepted pattern's whole finding list, not only the one entry of it, with cmp.Diff: an exception is
// one finding, so a shape added beside a recorded one - a second adjacent pair in patterns[5], say - has to be recorded
// too, and a shape the entry's pattern no longer makes has to leave the list (issue #939).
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

	// The count is the decision this test records: seven patterns of the two lists hold eight findings today, and a new one is
	// a shape to fix in .pi/deny-env-printing.json rather than a line to add here.
	if want := 8; len(piPatternShapeExceptions) != want {
		t.Errorf("piPatternShapeExceptions holds %d entries, and the two lists hold %d findings today: a new exception is a decision to record in this test and an issue to fix the pattern, and an entry that is gone has to leave the list (issue #939)",
			len(piPatternShapeExceptions), want)
	}

	// want is the finding list each excepted pattern has to make: the entries as the file writes them, which is the
	// rules' order, each spelled by piPatternShapeLine.
	want := make(map[string][]string, len(piPatternShapeExceptions))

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

		if exception.at == "" {
			t.Errorf("piPatternShapeExceptions holds %q with the rule %q and no sub-expression: an exception accepts one finding, so it names the sub-expression the failure prints, or it exempts every finding of that rule in that pattern (issue #939)",
				exception.name, exception.rule)
		}

		if exception.why == "" {
			t.Errorf("piPatternShapeExceptions holds %q with no reason: every entry is a finding the list keeps today, so it says why and whether node measures it slow, or nobody can tell a recorded decision from a line that was added to pass (issue #939)",
				exception.name)
		}

		finding := piPatternShape{rule: exception.rule, at: exception.at}
		if !slices.Contains(piPatternSuperLinearShapes(pattern), finding) {
			t.Errorf("piPatternShapeExceptions holds %q with the rule %q at %q, and the shape check makes no such finding for that pattern: the entry is no exception the check needs, and the list reads as a bound on shapes the check no longer refuses - drop the entry (issue #939)",
				exception.name, exception.rule, exception.at)
		}

		want[exception.name] = append(want[exception.name], piPatternShapeLine(finding))
	}

	for name, findings := range want {
		if diff := cmp.Diff(findings, piPatternShapeLines(piPatternSuperLinearShapes(entries[name]))); diff != "" {
			t.Errorf("%s makes the findings below, and piPatternShapeExceptions records the ones the first list of this diff names (-recorded +made):\n%s\nAn exception accepts one finding: record the one that is new, with why node measures it slow or why the rule is a false positive for this pattern, or drop the entry of the finding the pattern no longer makes (issue #939)",
				name, diff)
		}
	}
}

// piPatternShapeLine spells one finding as one line, so a test can compare two findings with cmp.Diff: piPatternShape
// holds unexported fields, and the diff it prints is the rule and the sub-expression, which is what the lines hold.
func piPatternShapeLine(shape piPatternShape) string {
	return shape.rule + ": " + shape.at
}

// piPatternShapeLines spells the findings as the lines piPatternShapeLine writes, in their order.
func piPatternShapeLines(shapes []piPatternShape) []string {
	lines := make([]string, 0, len(shapes))

	for _, shape := range shapes {
		lines = append(lines, piPatternShapeLine(shape))
	}

	return lines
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
//     it, so an unbounded repeat over bytes a match can start with, or one every mandatory atom of one path since the start
//     can be consumed into: `'*z` over a command of single quotes scans the rest of the command from every start position,
//     and the scan of a command of n bytes costs n^2/2 steps, and so does `git.*token` over a command of git's, whose dot
//     can take the whole `git` the attempt began at and the run's own text with it, so that the split between the word
//     and the run is free. The rule's premise is the one a guard closes: an attempt begins only where the bytes before
//     the repeat matched, so a repeat whose own bytes the command had to consume before it - `(^|([\n;&|]))[^\n;&|]*`,
//     the guard of the shared prefix patterns - scans a run that stops at the next guard byte, and the runs of two start
//     positions are disjoint. One atom the run cannot consume is such a guard, `^` or a byte its class refuses; a
//     mandatory atom the start was pinned to but the run can take whole is none. The pins are read per path: one
//     alternation branch's guard covers its own attempts and not another branch's, so `(zy|xq)[^x]*w` is refused for the
//     `zy` path whose run takes the whole pin, whatever the `xq` path's `x` refuses.
//   - piPatternShapeNullable: an unbounded repeat of an expression that can match nothing, `(a?)*`: every iteration may
//     consume nothing, so the engine's paths through the repeat are unbounded twice over rather than once.
//   - piPatternShapeNested: an unbounded repeat inside another unbounded repeat, `(a+)+`, or a variable length anywhere in
//     a repeat's body, `(a{1,8})+`, `(a(a{1,8}))+` and `(?:a?a)*`, with no mandatory atom before or after it whose bytes
//     it cannot consume (a delimiter, as the quotes around the run in `('a?')+` are, and the `b` after the run of
//     `(a{1,8}b)+`): each iteration splits the same run of a's in more than one way, and the splits of the rounds
//     multiply. A variable length is a variable bounded repeat, whose count can differ between iterations, `{1,8}`, or a
//     `?` on a mandatory atom, so that a body's length differs from one iteration to the next, `a?a`; a fixed count and a
//     body of one length split the run nowhere. A delimiter holds one variable part, delimited from the next iteration:
//     every iteration then ends (or begins) at a byte the part cannot take. Two variable parts of one iteration that can
//     split the same bytes are outside that, and the blind spots below name the shape. A `?` body itself is no row of
//     this rule: it can match nothing, and the nullable rule refuses it as the heavier finding of the same shape.
//   - piPatternShapeAmbiguous: an unbounded repeat of alternatives that can match the same text, `(a|a)*` or `(a|ab)*`:
//     every iteration has more than one way to consume the same run. The rule reads the branches of every repeated group
//     from the pattern's source, since the parser merges `(a|[a])` and `(a|\x61)` into one class and a duplicate branch
//     into one branch, and refuses a group whose branches' first bytes can be the same byte - the group being the one a
//     quantifier follows, or any group an enclosing group's quantifier repeats, so `((a|a))*` is refused as `(a|a)*` is.
//   - piPatternShapeAdjacent: two unbounded repeats the same command text can be split between, `a*a*`, or `.*b.*`
//     whose `b` the first dot can consume: the split point is free, and the engine tries each one. The rule reads the
//     repeats through the groups around them - captures, concatenations and alternation branches - so `x(.*)(.*)y` and
//     `^(a*)(a*)$` are refused as `a*a*` is; it reads no repeat through a `?` or a bounded repeat, which it takes as one
//     atom (a blind spot below). It reads a mandatory literal between the repeats as a delimiter where a byte of that
//     literal is one the second repeat cannot consume, the literal having to be on every path through the text between
//     the repeats: the second run then stops before each occurrence of the literal, so the expensive splits of the first
//     run cannot share a byte of the command. A bounded repeat of two or more reads its body twice, since its last
//     iteration ends where its next one starts, so `(a+){8}` is the pair `a+ ... a+` as `a*a*` is; it reads that body
//     along one path, its last branch's repeat against its first branch's, so one branch's repeat is never paired with
//     another branch's (a blind spot below). Each finding names the text between the two repeats, so two pairs whose
//     text between differs are two findings, while two pairs that print the same are one (the limit below).
//   - piPatternShapeMultipliedRuns: two or more bounded runs of one class in sequence, whose numbers of lengths multiply
//     past 4096, `[^a]{0,512}[ \t][^a]{0,512}` and the substitution arm of patterns[62]: a bounded run costs a constant of
//     the pattern at one start position, and the constant is the run's own length, but two of them with no byte between
//     them that either cannot consume have a split point the engine may set anywhere, so one start position tries as
//     many splits as their lengths multiply rather than as many as one run's length - over a command of n start
//     positions that is n times the product, seconds where the pattern reads as a constant per start position. The
//     rule reads the runs through the groups around them and the text between them item by item: a bounded run is a
//     repeat of a fixed or a variable count, `{512}`, `{0,512}`, `{2,8}`, or the `?` of one, over a character class or
//     the dot - one class, so that its bytes are what a split of it takes, and the class the one the captures around
//     the body hold, `([^a]){0,512}` being the run `[^a]{0,512}` (round 6's review, finding BC) - and the text between
//     two of them keeps the sequence only where it is on every path (a part that can match nothing is skipped) and where
//     consume is one the run before it can consume too: a literal one of the runs cannot take is a delimiter the
//     sequences end at, as the `a` of `[^a]{0,512}a[^a]{0,512}` is, since the second run then stops at it and no split
//     of the first crosses it. Two runs whose classes share no byte end the sequence as a delimiter does: the
//     expensive splits are the ones a run's bytes can take from the next run's. A repeat with a fixed count contributes
//     one length and no choice of its own, `[^a]{512}` being no variable split, and a sequence is read as a product only
//     where two of its runs have a choice to make: a fixed run beside one variable run is one window, whatever the fixed
//     run's length. The limit is 4096, eight 512-byte runs' worth of lengths: it is 512 times 8, the widest run the two
//     lists write, 512, beside the widest group repeat the other rules here accept, eight, so a product at or under it is
//     no more than a start position's work the shapes the list already writes give it - the 4 096 bytes one run of a
//     group repeat bounded at eight over a 512-byte run reads, and the rows of the list that are accepted today. A
//     product above it is a start position's work beyond that, and the extension still answers commands of 32 KiB, which
//     is where the constant of those runs was measured; round 5's audit measured the small case of the shape, a 512-byte
//     run beside the `?` of one class, at 1026 lengths a start position, and the maintainer set the limit at 4096 rather
//     than 512 for it. A `?` over a group whose body holds such runs is no skippable atom to the rule: the group may be
//     skipped or may consume exactly what its runs consume, so the runs inside it are runs of the sequence around it,
//     the text before the group meeting the text after it where the group consumed nothing - the substitution arm of
//     patterns[62] is the shape, whose first two runs stand in `(...)?` groups (round 6's audit, finding L1), and a `?`
//     over a cluster, whose body holds no run of one class, stays the one atom it was. A non-capturing group around one
//     run, `(?:[^a]{0,512})?`, leaves no group node, the `?` standing over the repeat itself: it is read as that run with
//     its minimum lowered to none: the run's lengths, and one more, the empty one, when the run's minimum is one or
//     more (issue #979, round 1's review of #958, finding 5). The rule reads no run inside a
//     group that a bounded repeat repeats (the blind spots below).
//
// Within the shapes they read, the rules err toward refusing rather than toward passing: a finding says the shape can grow
// faster than the command, never that it does on every command, and a shape they do not read is no claim at all - the
// rules and the rows of TestPiPatternSuperLinearShapes are the specification of what is decided, and a pattern outside
// them can still be super-linear and pass here. The shapes known to be outside them, and the one limit of their report,
// each with the reason beside it:
//
//  1. a variable length that the parser neither leaves as a `?` nor as a bounded repeat of a variable count: an
//     alternation whose branches differ in length and in first byte does not appear so, because its branches pin the
//     iteration's start byte, which is what makes the shape linear again (an alternation whose branches can start with
//     the same byte is the ambiguous rule's).
//  2. two variable parts of one iteration of an unbounded repeat that can split the same bytes, `^(?:'a?a?')*$` and
//     `^(?:xa?[ab]?)*$`: the delimiter the nested rule reads ends the iteration and not the split inside it, so an
//     iteration with k>1 ways to split a run gives k^n paths over n iterations, exponential in node.
//  3. an unbounded repeat under a `?` or under a bounded repeat of any count whose body's edge meets a run outside it,
//     `^(a+)?a+!` and `^(?:ba+){0,8}a+!`: the adjacency rule reads the group above the repeat as one atom, so it pairs
//     no repeat inside it with the one beside it, and the split between the two runs is free: quadratic in node, about
//     16 times the cost for 4 times the length.
//  4. an alternation body of a bounded repeat of two or more, `^(?:a+|b+){2}$`: the rule reads one path through that
//     body, its last branch's repeat against its first branch's, so one branch's repeat is never paired with another
//     branch's, though the split between them is as free: quadratic in node.
//  5. a bounded repeat of a large constant count over a body with variable parts, `((a|ab){100}){100}`: the rules read
//     the one split two iterations of a bounded repeat are between, and no polynomial a constant count multiplies.
//  6. cost that is linear and slow together: a single bounded run costs its length a start position, and nothing here
//     reads a time, so a list that is slow and linear together is bounded by no test since issue #939 removed the
//     measured check's budget (CLAUDE.md, Testing: no default test reads a clock). The one way two bounded runs make
//     that cost grow faster than the command - their lengths multiplying, which is how the pipe arm of patterns[62]
//     cost seconds - is the multiplied-runs rule's, and a product of at most 4096 lengths a start position stays a
//     constant of the pattern, as one 512-byte run does:
//  7. a class run inside a group a bounded repeat repeats, `([^a]{0,100}){0,8}`: the rule reads a repeated group as one
//     atom of the concat it stands in, and a concat inside the group of one run, so the eight rounds the group's count
//     gives the run are no product it multiplies (round 5's audit, finding AI, named the pipe arm's three runs, which
//     stand in no repeated group).
//  8. every shape the rows of TestPiPatternSuperLinearShapes do not hold.
//
// The report's one limit, and no exemption: two pairs that hold the same two repeats and the same text between them are
// one finding, since the finding names the pair and not where in the pattern it stands (piPatternAdjacentAt), so an
// extra identical pair is understated. An excepted pattern's pinned finding list still changes when a pair of a
// different text appears - `^[A-Za-z]*e[A-Za-z]*e[A-Za-z]*$` makes three pairs and gives two findings, the two at the
// e's being one, and `^[A-Za-z]*e[A-Za-z]*x[A-Za-z]*$` gives three - so no pattern is accepted because one of its pairs
// repeats another. The two rows of TestPiPatternSuperLinearShapes that name those patterns pin both counts.
const (
	piPatternShapeUnreadable = "a pattern the shape check cannot read"
	piPatternShapeUnanchored = "an unbounded repeat over bytes a match can start with"
	piPatternShapeNullable   = "an unbounded repeat of an expression that can match nothing"
	piPatternShapeNested     = "an unbounded repeat inside another unbounded repeat"
	piPatternShapeAmbiguous  = "an unbounded repeat of alternatives that can match the same text"
	piPatternShapeAdjacent   = "two unbounded repeats that can split the same text"
	// piPatternShapeMultipliedRuns is the shape two bounded runs make together, not one of them alone: the product of
	// their lengths is what a start position tries, so the rule needs the pair and not the run (round 5's audit,
	// finding AI, issue #957). Its limit is 512 times 8, the widest run beside the widest group repeat either list
	// writes.
	piPatternShapeMultipliedRuns = "bounded runs in sequence whose lengths multiply past 4096"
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
		piPatternShapeMultipliedRuns,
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

	// The ambiguous shapes the parser erases: a group whose branches can consume the same first byte, inside a repeat
	// that can run without an upper bound.
	for _, group := range piPatternAmbiguousAlternatives(pattern) {
		checker.addAt(piPatternShapeAmbiguous, group)
	}

	// The bounded runs a start position reads one after another: each is a constant of the pattern, and two whose
	// lengths multiply past piPatternMultipliedChoices are a product of two constants that is the command's cost per
	// start position.
	checker.walkMultipliedRuns(re)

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
// parser cannot see (piPatternAmbiguousAlternatives) reports.
func (c *piPatternShapeChecker) addAt(rule, at string) {
	finding := piPatternShape{rule: rule, at: at}
	if slices.Contains(c.findings, finding) {
		return
	}

	c.findings = append(c.findings, finding)
}

// piPatternStarts is what a walk knows about the positions a match attempt that reaches a node began at, which the
// unanchored rule needs: a scan of an unbounded repeat costs the command's square only when attempts begin at many bytes
// the repeat can consume itself, and that is the shape of a repeat the pattern reaches while it has consumed nothing,
// `'*z` or `.*b.*c`, or of one that can consume the bytes of the atom that pinned the attempt, `x[^y]*z`.
//
// any means some path to the node consumed nothing mandatory, so an attempt can begin at any byte of the command. Every
// path that consumed a mandatory sub-expression, or began at the ^ anchor, clears it: the attempts of what follows are
// then pinned to where that sub-expression matched, and a repeat of it is read by the rules about what it repeats (the
// nested, ambiguous and adjacent shapes) as well as by the rule about where the match can begin.
type piPatternStarts struct {
	any bool
	// anchored says every path to the node began at the ^ anchor and nothing has widened it since: one match attempt
	// reaches the node, so a repeat there scans the command once whatever its bytes, `^a*b*c$`'s second star included.
	anchored bool
	// pinned is what the attempt positions are pinned to when they are not anchored: one entry per path an attempt may
	// have reached the node by, each holding the mandatory atoms that path consumed since the start, `git` and its
	// `[ \t]+` in `git[ \t]+.*token`. A repeat whose body can consume all of one path's atoms shares its text with the
	// atoms that pinned that attempt - the split between their matches and the repeat's run is free, and the attempt's
	// start positions are not disjoint - while one atom whose bytes the run cannot consume, the `'` of `'[^']*` or the
	// `[ \t]+` before `\S*`, holds the run before every one of its occurrences. The pins are kept per path and not as one
	// merged list: a branch of an alternation whose pin the run cannot consume says nothing about the other branch's
	// attempts, whose pins the run can take whole, `(zy|xq)[^x]*w`'s `zy`.
	pinned [][]*syntax.Regexp
}

// past returns the state after the walk consumed sub: an anchor or a mandatory sub-expression clears any, and a
// sub-expression that can match nothing leaves the state as it was. An alternation merges what each of its branches
// leaves, so a branch that can match nothing leaves any set for what follows it.
//
// A mandatory sub-expression is appended to what pinned the attempts of every path, and a repeat of a bounded count is
// no new pin: it moves the position by a bounded number of bytes, so the atoms before it are still the ones a run after
// it shares its text with, and the body of that bounded repeat is read against them rather than against itself.
func (s piPatternStarts) past(sub *syntax.Regexp) piPatternStarts {
	switch sub.Op {
	case syntax.OpBeginLine, syntax.OpBeginText:
		// ^ alone: a match attempt of what follows begins at the command's start, and nowhere else.
		return piPatternStarts{anchored: true}
	case syntax.OpCapture:
		// A group is what it holds: the alternation the guard of the shared prefix patterns wraps is `(^|[\n;&|])`,
		// and reading it as a sub-expression that can match nothing would leave the attempts where the pattern before
		// it left them.
		return s.past(sub.Sub[0])
	case syntax.OpAlternate:
		result := piPatternStarts{anchored: true}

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

	if s.any {
		return piPatternStarts{pinned: [][]*syntax.Regexp{{sub}}}
	}

	if s.anchored {
		return s
	}

	if sub.Op == syntax.OpRepeat && sub.Max >= 0 {
		return s
	}

	return piPatternStarts{pinned: s.pinnedPast(sub)}
}

// pinnedPast returns the state's pins with sub appended to each path's, which is what a mandatory sub-expression the
// walk consumed adds to every path an attempt may have taken.
func (s piPatternStarts) pinnedPast(sub *syntax.Regexp) [][]*syntax.Regexp {
	pinned := make([][]*syntax.Regexp, len(s.pinned))

	for i, path := range s.pinned {
		pinned[i] = append(slices.Clone(path), sub)
	}

	return pinned
}

// merge returns the state of the union of two paths: an attempt may reach the node the way either of them did, so the
// pins are those paths' pins and no branch's guard covers another's.
func (s piPatternStarts) merge(other piPatternStarts) piPatternStarts {
	return piPatternStarts{
		any:      s.any || other.any,
		anchored: s.anchored && other.anchored,
		pinned:   slices.Concat(s.pinned, other.pinned),
	}
}

// pinnedByConsumableGuard reports whether some path to the node pinned every attempt of it to atoms a run of set's bytes
// can consume whole, which is what makes the splits at the run's start free: `x[^y]*z`'s guard is one byte the run can
// take, `git.*token`'s word is three the dot takes, and the `gh`, `auth` and `status` of the #866 pattern are letters and
// blanks its class takes too. One atom the run cannot consume closes the shape for that path, `.config` before `[/.]*`,
// the `[ \t]+` before `\S*`, or `'` before `[^']*`; and one path whose pins are all consumable is enough to refuse the
// pattern, whatever the other paths' pins are, since that path's attempts are the ones the run shares its text with.
//
// A state that consumed nothing mandatory holds no path of pins at all, and a run reached there is the one the
// unanchored rule refuses whole: its attempts begin wherever a match does.
func (s piPatternStarts) pinnedByConsumableGuard(set piPatternBytes) bool {
	if len(s.pinned) == 0 {
		return true
	}

	return slices.ContainsFunc(s.pinned, func(path []*syntax.Regexp) bool {
		return !slices.ContainsFunc(path, func(atom *syntax.Regexp) bool { return !piPatternConsumedBy(atom, set) })
	})
}

// piPatternConsumedBy reports whether a run of set's bytes can consume some text re matches without leaving it: every
// byte of a literal, one of a class's bytes, and every part of a group, a concat or a repeat of one. An expression that
// can match nothing is consumed by nothing.
func piPatternConsumedBy(re *syntax.Regexp, set piPatternBytes) bool {
	switch re.Op {
	case syntax.OpLiteral:
		return len(re.Rune) > 0 && !slices.ContainsFunc(re.Rune, func(r rune) bool { return !set.holds(r) })
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return piPatternBytesOf(re).intersects(set)
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return false
	default:
		// A capture, a concat, an alternation or a repeat holds what it can be made of: every part of it is consumed,
		// and an alternation's one branch suffices, since one branch's text is enough to build the command.
	}

	if re.Op == syntax.OpStar || re.Op == syntax.OpQuest || (re.Op == syntax.OpRepeat && re.Min == 0) {
		return false
	}

	if re.Op == syntax.OpAlternate {
		return slices.ContainsFunc(re.Sub, func(sub *syntax.Regexp) bool { return piPatternConsumedBy(sub, set) })
	}

	return !slices.ContainsFunc(re.Sub, func(sub *syntax.Regexp) bool { return !piPatternConsumedBy(sub, set) })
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

		// A repeat of a bounded count is no finding of its own: its count is a constant of the pattern, so the cost its
		// count adds to a start position is that constant, and the walk's job inside it is to read the body's own
		// repeats. Its count is no constant of the body, though: two iterations meet at a split of the text, which the
		// body's trailing and leading repeats share as two adjacent repeats do (`(a+){8}`).
		at := starts
		if re.Min >= 1 {
			at = at.past(re.Sub[0])
		}

		c.walk(re.Sub[0], at, enclosing)

		if re.Max >= 2 {
			c.walkRepeatBoundary(re.Sub[0])
		}
	case syntax.OpQuest:
		c.walk(re.Sub[0], starts, enclosing)
	default:
		// An atom, an anchor or an empty match: it holds no sub-expression to walk.
	}
}

// walkConcat reads one concat and the pairs of unbounded repeats that share its text: two of them in the same run of a
// pattern can split the same bytes between them (piPatternShapeAdjacent), which a walk of each one on its own cannot
// see. It reads the repeats through the groups around them (piPatternConcatItems): a repeat the pattern holds in a
// group, `x(.*)(.*)y` or `^(a*)(a*)$`, is as adjacent to the next one as `x.*.*y`'s is, and the walk of one concat's
// direct children never saw the pair.
func (c *piPatternShapeChecker) walkConcat(re *syntax.Regexp) {
	c.walkPairs(piPatternConcatItems(re))
}

// walkRepeatBoundary reads the split between two iterations of a bounded repeat of two or more: the body's last
// iteration ends where its next one starts, so its trailing repeat and its own leading repeat are two unbounded repeats
// the same text can be split between, `(a+){8}`'s run of a's divided into eight rounds and `(?:a+){2}`'s into two, and
// the number of splits is the command's length to the power of the count. The body's sub-expressions are read twice, as
// the two iterations are, so the pair the rule is about is one walkPairs sees.
func (c *piPatternShapeChecker) walkRepeatBoundary(body *syntax.Regexp) {
	items := piPatternUnwrapped(body)

	c.walkPairs(slices.Concat(items, items))
}

// walkPairs reads the pairs of unbounded repeats items holds, each item being one sub-expression of a run of the
// pattern, and reports each pair the same text can be split between.
func (c *piPatternShapeChecker) walkPairs(items []*syntax.Regexp) {
	for i, first := range items {
		firstRepeat, ok := piPatternTrailingRepeat(first)
		if !ok {
			continue
		}

		firstBytes := piPatternBytesOf(piPatternRepeatBody(firstRepeat))

		// The bytes between the two repeats: the pair is ambiguous when the first repeat can consume all of them, so
		// that the text it stops at is the second repeat's to choose. A mandatory byte it cannot consume ends the scan:
		// that byte is a delimiter, and no split of the text between the two repeats is free. So does a multi-byte
		// literal one of whose bytes the second repeat cannot consume: the second run stops before every occurrence of
		// that literal, so the splits of the first run that are expensive cannot share a byte of the command.
		var between piPatternBytes

		for j := i + 1; j < len(items); j++ {
			second := items[j]

			if secondRepeat, ok := piPatternLeadingRepeat(second); ok {
				secondBytes := piPatternBytesOf(piPatternRepeatBody(secondRepeat))

				if between.subsetOf(firstBytes) && secondBytes.intersects(firstBytes) {
					c.addAt(piPatternShapeAdjacent, piPatternAdjacentAt(firstRepeat, items[i+1:j], secondRepeat))
				}

				// The second repeat is a delimiter for the ones after it like any other mandatory sub-expression: two repeats
				// of the same class around a third one are ambiguous in pairs, and the pair is reported once.
				if !secondBytes.subsetOf(firstBytes) {
					break
				}

				between = between.union(secondBytes)

				if !piPatternUnbounded(second) {
					break
				}

				continue
			}

			if piPatternNullable(second) {
				continue
			}

			if !piPatternBytesOf(second).subsetOf(firstBytes) {
				break
			}

			if repeatBytes, ok := piPatternNextRepeatBytes(items, j+1); ok && piPatternHoldsBlockingLiteral(second, repeatBytes) {
				break
			}

			between = between.union(piPatternBytesOf(second))
		}
	}
}

// piPatternMultipliedChoices is the largest number of ways one start position may split the text between the bounded
// runs of one sequence, the product of the numbers of lengths the runs can take: 4096, which is 512 times 8 - the widest
// run either list writes, one 512-byte run, beside the widest group repeat the other rules here accept, eight - so a
// product at or under it is no more than the start position's work the shapes the list already writes give it, while a
// product above it is work beyond the 512-byte window every other rule here accepts as one start position's constant
// (piPatternShapeMultipliedRuns, round 5's audit, finding AI, issue #957).
const piPatternMultipliedChoices = 4096

// walkMultipliedRuns reads every concat of re, and every concat a group, an alternation or a repeat holds, for the
// sequences of bounded runs whose lengths multiply past piPatternMultipliedChoices (piPatternShapeMultipliedRuns, round
// 5's audit, finding AI, issue #957). The runs are read through the groups around them, as the adjacency rule reads its
// repeats: a bounded run inside a capture is a run of the concat the capture stands in, and a `?` group's runs are runs
// of the sequence around it (piPatternRunSequence, round 6's audit, finding L1).
func (c *piPatternShapeChecker) walkMultipliedRuns(re *syntax.Regexp) {
	if re.Op == syntax.OpConcat {
		c.walkBoundedRuns(piPatternRunSequence(piPatternConcatItems(re)))
	}

	for _, sub := range re.Sub {
		c.walkMultipliedRuns(sub)
	}
}

// walkBoundedRuns reads one run of a concat's sub-expressions for the sequences of bounded runs it holds, and reports each
// whose lengths multiply past piPatternMultipliedChoices.
//
// A sequence grows with a bounded run whose class shares a byte with the run before it, so that a split of one run's text
// is a split of the other's; the text between the two runs keeps it only where that text can be skipped, or where every
// byte it can consume is one the run before it can consume too. Any other part ends the sequence: a text the run cannot
// take has to be consumed before the next run, so the next run stops at it and no split of the run before it crosses that
// text, and two runs whose classes share no byte cannot split one another's text.
func (c *piPatternShapeChecker) walkBoundedRuns(items []*syntax.Regexp) {
	var (
		sequence []*syntax.Regexp // the sequence's runs and the text between them, in the pattern's order
		runs     int
		variable int // the runs of the sequence whose count leaves more than one length
		choices  = 1
		last     piPatternBytes
		between  []*syntax.Regexp // the text read since the sequence's last run
	)

	finish := func() {
		if variable >= 2 && choices > piPatternMultipliedChoices {
			c.addAt(piPatternShapeMultipliedRuns, piPatternMultipliedRunsAt(sequence))
		}

		sequence, runs, variable, choices, last, between = nil, 0, 0, 1, piPatternBytes{}, nil
	}

	for _, item := range items {
		lengths, set, ok := piPatternBoundedRunChoices(item)
		if ok {
			if runs > 0 && (!piPatternTextKeepsRuns(between, last) || !set.intersects(last)) {
				finish()
			}

			sequence = append(append(sequence, between...), item)
			between = nil
			runs++
			if lengths > 1 {
				variable++
			}

			choices = piPatternMultipliedBy(choices, lengths)
			last = set

			continue
		}

		// The text before the sequence's first run is no text between two runs.
		if runs == 0 {
			continue
		}

		if !piPatternTextKeepsRuns([]*syntax.Regexp{item}, last) {
			finish()

			continue
		}

		between = append(between, item)
	}

	finish()
}

// piPatternTextKeepsRuns reports whether a text a concat reads between two bounded runs keeps them one sequence: a text
// that can match nothing leaves the second run where the first one stops, and a text whose every byte the run before it
// can consume too is one the first run may take instead, so the split between the two runs is free either way.
func piPatternTextKeepsRuns(text []*syntax.Regexp, run piPatternBytes) bool {
	for _, item := range text {
		if piPatternNullable(item) {
			continue
		}

		if !piPatternBytesOf(item).subsetOf(run) {
			return false
		}
	}

	return true
}

// piPatternMultipliedBy returns the product of one sequence's numbers of lengths and the next run's, holding the value
// above piPatternMultipliedChoices instead of multiplying it further: the sequence is refused for any product over the
// limit, and a long sequence of runs must not overflow the count it is refused by.
func piPatternMultipliedBy(choices, lengths int) int {
	if choices > piPatternMultipliedChoices {
		return choices
	}

	return choices * lengths
}

// piPatternBoundedRunChoices returns the number of lengths re can take at one start position, the bytes of the text it
// consumes, and whether re is a bounded run of one class: a repeat of a fixed or a variable count over a character class
// or the dot, `[^a]{0,512}`, `[^a]{512}` and `[^a]{2,8}`, the `?` of one class, `[^a]?`, or the `?` of such a repeat,
// `(?:[^a]{1,512})?`, which takes the repeat's lengths and none (issue #979). A repeat over anything else - the
// body of a cluster such as the option groups of `patterns[59]` - is no one class, and a run of it is no split of one
// text; a repeat with no upper bound is the rules above this one's.
func piPatternBoundedRunChoices(re *syntax.Regexp) (int, piPatternBytes, bool) {
	var body *syntax.Regexp

	switch re.Op {
	case syntax.OpQuest:
		body = re.Sub[0]
	case syntax.OpRepeat:
		if re.Max < 0 {
			return 0, piPatternBytes{}, false
		}

		body = re.Sub[0]
	default:
		return 0, piPatternBytes{}, false
	}

	// A capture around the body is what it holds: `([^a]){0,512}` is the run `[^a]{0,512}`, the class's bytes being the
	// text a split of it takes either way (round 6's review, finding BC, issue #957).
	for body.Op == syntax.OpCapture {
		body = body.Sub[0]
	}

	// A `?` whose body is itself a bounded run, `(?:[^a]{0,512})?`, which the parser leaves as the `?` over the repeat
	// with no group around it: the `?` may skip the run or consume any length the run takes, so it takes the run's
	// lengths and the empty one: the run's own count when its minimum is none, which already holds the empty length,
	// and one more when its minimum is one or more, `(?:[^a]{2,5})?` taking 0, 2, 3, 4 and 5 (issue #979, round 1's
	// review of #958, finding 5).
	if re.Op == syntax.OpQuest && body.Op == syntax.OpRepeat {
		lengths, set, ok := piPatternBoundedRunChoices(body)
		if !ok {
			return 0, piPatternBytes{}, false
		}

		if body.Min == 0 {
			return lengths, set, true
		}

		return lengths + 1, set, true
	}

	switch body.Op {
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		// One class: a split of the run at any of its bytes is a split of one text, which the rules above read.
	default:
		return 0, piPatternBytes{}, false
	}

	if re.Op == syntax.OpQuest {
		// The `?`: none of the class's bytes or one of them.
		return 2, piPatternBytesOf(body), true
	}

	return re.Max - re.Min + 1, piPatternBytesOf(body), true
}

// piPatternMultipliedRunsAt spells the finding about one sequence of bounded runs: its runs and the text between them in
// the pattern's order, so that the failure names the runs whose lengths multiply and what stands between two of them.
func piPatternMultipliedRunsAt(sequence []*syntax.Regexp) string {
	spelled := make([]string, 0, len(sequence))

	for _, item := range sequence {
		spelled = append(spelled, item.String())
	}

	return strings.Join(spelled, " ... ")
}

// piPatternAdjacentAt spells the finding about one pair of repeats: the two repeats and the text between them as
// regexp/syntax prints its sub-expressions, so that two pairs whose repeats print the same are two findings and not one
// where the text between them differs. The finding has to name the pair it is about: `[A-Za-z]*e[A-Za-z]*x[A-Za-z]*`
// splits at the `e` and again at the `x`, and a key of the two repeats alone would record the second split as the first
// one's. An adjacent pair has no text between it and prints the two repeats alone. The key holds no position, so a pair
// that prints exactly what another pair prints is that pair's finding: an extra identical pair is understated, and the
// rules doc's blind spots record the limit.
func piPatternAdjacentAt(first *syntax.Regexp, between []*syntax.Regexp, second *syntax.Regexp) string {
	var text strings.Builder

	for _, item := range between {
		text.WriteString(item.String())
	}

	if text.Len() == 0 {
		return first.String() + " ... " + second.String()
	}

	return first.String() + " ... " + text.String() + " ... " + second.String()
}

// piPatternNextRepeatBytes returns the bytes of the body of the first unbounded repeat items[from:] leads with, and
// whether there is one: the second repeat of the pair a delimiter between the two is read for.
func piPatternNextRepeatBytes(items []*syntax.Regexp, from int) (piPatternBytes, bool) {
	for ; from < len(items); from++ {
		if repeat, ok := piPatternLeadingRepeat(items[from]); ok {
			return piPatternBytesOf(piPatternRepeatBody(repeat)), true
		}
	}

	return piPatternBytes{}, false
}

// piPatternHoldsBlockingLiteral reports whether re holds a mandatory literal byte that consumable does not: a mandatory
// literal between two unbounded repeats, one of whose bytes the second run cannot consume, is a delimiter for the pair,
// since the second run stops before each occurrence of that literal, so no two splits of the first run that cost more
// than a constant share a byte of the command. A class is no literal: the pattern chooses no one byte there, and a run
// that can cross it has no delimiter.
//
// The literal has to be on every path through re. An alternation holds one only when each of its branches does - the `y`
// of `(ya|b)` is no delimiter, the `b` branch being free of it - and a part that can match nothing holds none, a `?`, a
// `*` or a `{0,n}` around it - `(y|)q`'s `y` is no delimiter either, the branch beside it consuming nothing. Only a concat
// part that has to consume counts: a nullable part may be skipped, so its literal is not one the text between the repeats
// must hold.
func piPatternHoldsBlockingLiteral(re *syntax.Regexp, consumable piPatternBytes) bool {
	switch re.Op {
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			if !consumable.holds(r) {
				return true
			}
		}

		return false
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL, syntax.OpQuest, syntax.OpStar:
		return false
	case syntax.OpRepeat:
		return re.Min > 0 && piPatternHoldsBlockingLiteral(re.Sub[0], consumable)
	case syntax.OpAlternate:
		return len(re.Sub) > 0 && !slices.ContainsFunc(re.Sub, func(sub *syntax.Regexp) bool {
			return !piPatternHoldsBlockingLiteral(sub, consumable)
		})
	case syntax.OpConcat, syntax.OpCapture, syntax.OpPlus:
		return slices.ContainsFunc(re.Sub, func(sub *syntax.Regexp) bool {
			return !piPatternNullable(sub) && piPatternHoldsBlockingLiteral(sub, consumable)
		})
	default:
		// An anchor, an empty match or an op the parser leaves of nothing: it holds no byte.
	}

	return false
}

// piPatternRunSequence returns one concat's items with the runs a `?` group holds spliced in where the group stands: a
// `?` may consume nothing, so the text before its group meets the text after it, and it may consume exactly what its
// body's runs consume, so those runs are runs of the sequence around it (round 6's audit, finding L1, issue #957). A `?`
// of one class is a run of its own (piPatternBoundedRunChoices), and a `?` of a cluster, whose body holds no run of one
// class, is the one atom it was: both stand where they are.
func piPatternRunSequence(items []*syntax.Regexp) []*syntax.Regexp {
	sequence := make([]*syntax.Regexp, 0, len(items))

	for _, item := range items {
		body, ok := piPatternOptionalRunGroup(item)
		if !ok {
			sequence = append(sequence, item)

			continue
		}

		sequence = append(sequence, piPatternRunSequence(piPatternUnwrapped(body))...)
	}

	return sequence
}

// piPatternOptionalRunGroup returns the body of a `?` group whose runs belong to the sequence around it, and whether
// item is one: a `?` over a group that holds a bounded run of one class.
func piPatternOptionalRunGroup(re *syntax.Regexp) (*syntax.Regexp, bool) {
	if re.Op != syntax.OpQuest || (re.Sub[0].Op != syntax.OpCapture && re.Sub[0].Op != syntax.OpConcat) {
		return nil, false
	}

	body := re.Sub[0]

	if !slices.ContainsFunc(piPatternUnwrapped(body), func(sub *syntax.Regexp) bool {
		_, _, ok := piPatternBoundedRunChoices(sub)

		return ok
	}) {
		return nil, false
	}

	return body, true
}

// piPatternConcatItems returns the sub-expressions of one concat in the order the pattern reads them, each group
// replaced by what it holds: a capture is its body, and a concat inside one is spliced where the group stands.
func piPatternConcatItems(re *syntax.Regexp) []*syntax.Regexp {
	var items []*syntax.Regexp

	for _, sub := range re.Sub {
		items = append(items, piPatternUnwrapped(sub)...)
	}

	return items
}

// piPatternUnwrapped returns the sub-expressions re stands for once the groups around them are read: what a capture
// holds, and the children of a concat inside one, spliced in its place.
func piPatternUnwrapped(re *syntax.Regexp) []*syntax.Regexp {
	switch re.Op {
	case syntax.OpCapture:
		return piPatternUnwrapped(re.Sub[0])
	case syntax.OpConcat:
		return piPatternConcatItems(re)
	default:
		// Every other op stands for itself: a repeat, an alternation and an atom are read where they stand.
	}

	return []*syntax.Regexp{re}
}

// piPatternLeadingRepeat returns the first unbounded repeat re reads, which is the repeat a split at re's start is
// between: re itself, the body a group holds, a branch of an alternation that opens with one, or the first repeat of a
// concat after the atoms before it that can match nothing. An alternation that opens with a repeat is read as one of
// its branches, which refuses `x((a*)|b)(a*)y` as `x(.*)(.*)y` is refused.
func piPatternLeadingRepeat(re *syntax.Regexp) (*syntax.Regexp, bool) {
	if piPatternUnbounded(re) {
		return re, true
	}

	switch re.Op {
	case syntax.OpCapture, syntax.OpAlternate:
		for _, sub := range re.Sub {
			if repeat, ok := piPatternLeadingRepeat(sub); ok {
				return repeat, true
			}
		}
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			if repeat, ok := piPatternLeadingRepeat(sub); ok {
				return repeat, true
			}

			if !piPatternNullable(sub) {
				break
			}
		}
	default:
		// An atom, an anchor or an empty match: it holds no repeat and no sub-expression.
	}

	return nil, false
}

// piPatternTrailingRepeat returns the last unbounded repeat re reads, which is the repeat a split at re's end is
// between: re itself, the body a group holds, a branch of an alternation that ends with one, or the last repeat of a
// concat before the atoms after it that can match nothing.
func piPatternTrailingRepeat(re *syntax.Regexp) (*syntax.Regexp, bool) {
	if piPatternUnbounded(re) {
		return re, true
	}

	switch re.Op {
	case syntax.OpCapture, syntax.OpAlternate:
		for i := len(re.Sub) - 1; i >= 0; i-- {
			if repeat, ok := piPatternTrailingRepeat(re.Sub[i]); ok {
				return repeat, true
			}
		}
	case syntax.OpConcat:
		for i := len(re.Sub) - 1; i >= 0; i-- {
			if repeat, ok := piPatternTrailingRepeat(re.Sub[i]); ok {
				return repeat, true
			}

			if !piPatternNullable(re.Sub[i]) {
				break
			}
		}
	default:
		// An atom, an anchor or an empty match: it holds no repeat and no sub-expression.
	}

	return nil, false
}

// walkRepeat reads one unbounded repeat: the rules about what it repeats, whether a mandatory delimiter stands before
// it inside the enclosing repeat, and then its body, walked as the next iteration of the repeat.
func (c *piPatternShapeChecker) walkRepeat(re *syntax.Regexp, starts piPatternStarts, enclosing *syntax.Regexp) {
	body := piPatternRepeatBody(re)
	bodyBytes := piPatternBytesOf(body)

	// An unbounded repeat the pattern can reach without consuming a mandatory byte: every match attempt scans the rest
	// of the command before it fails, and the number of attempts is the command's length. This is the rule the measured
	// check's quadratic row (`'*z`) broke, and the one every pattern of both lists closes with a guard whose bytes its
	// runs cannot consume (`(^|[\n;&|])[^\n;&|]*`) or with a mandatory word before the run.
	//
	// The same holds for a repeat reached after a mandatory atom whose bytes it can consume: `x[^y]*z`'s run can take
	// the x the guard matched, so a command of x's gives every start position a scan to the end, and `git.*token`'s dot
	// does the same with the git word. A guard whose bytes the run cannot consume - `'` before `[^']*`, or a separator
	// the run's class refuses - is the one that closes the shape: the runs of two start positions are disjoint.
	if starts.any || (!starts.anchored && starts.pinnedByConsumableGuard(bodyBytes)) {
		c.add(piPatternShapeUnanchored, re)
	}

	// A repeat of a body that can match nothing: the engine may run an iteration that consumes no byte, so the paths
	// through the repeat are unbounded even for a body with no ambiguity of its own.
	if piPatternNullable(body) {
		c.add(piPatternShapeNullable, re)
	}

	// A repeat of alternatives whose iterations can consume the same bytes: the parser factors an alternation down to
	// the point where its branches differ, so the shape it leaves is a branch that can match nothing - `(a|ab)*` is
	// `a(|b)`, and an iteration may stop inside the run the next one consumes. The branches the parser merges or erases -
	// `(a|[a])`, `(a|\x61)` and `(a|a)` - are read from the pattern's source, at piPatternAmbiguousAlternatives.
	if piPatternHoldsAmbiguousAlternation(body) {
		c.add(piPatternShapeAmbiguous, re)
	}

	// A repeat inside an enclosing repeat, with no mandatory delimiter before it inside that repeat's body: each
	// iteration of the inner one splits the same run the outer one iterates over.
	if enclosing != nil && !piPatternDelimitedBefore(enclosing, re) {
		c.add(piPatternShapeNested, re)
	}

	// A variable length inside the body, `(a{1,8})+`, `(a(a{1,8}))+` and `(?:a?a)*`: each iteration of the outer repeat
	// chooses how many of a run's bytes its variable part takes, so the splits of the run multiply with the rounds, while
	// a body of one length at every iteration, `(a{512})+`, splits the run nowhere. A variable part that a mandatory atom
	// its own bytes cannot consume holds - before or after it, as the quotes hold the `a?` of `('a?')+` and the `b` holds
	// the run of `(a{1,8}b)+` - is one variable part delimited from the next iteration, since every iteration then ends
	// (or begins) at a byte the part cannot take. Two variable parts of one iteration that can split the same bytes are
	// outside that, and the rules doc's blind spots name the shape. A body that can match nothing is no row of this rule:
	// the nullable rule refuses it as the heavier finding of the same shape.
	if !piPatternNullable(body) {
		for _, variable := range piPatternVariableLengths(body) {
			if !piPatternDelimited(body, variable) {
				c.add(piPatternShapeNested, variable)
			}
		}
	}

	c.walk(body, starts.past(body), body)
}

// piPatternVariableLengths returns the sub-expressions of re whose length can differ between two iterations of an
// unbounded repeat around it, through the groups around them: a `?` on a mandatory atom, `(?:a?a)*` and the `a(?:b)?`
// the parser factors `(a|ab)*` into, and a bounded repeat of a variable count, `a{1,8}` in `(a{1,8}a)+`. A bounded repeat
// of one count is no variable length: every iteration of `(a{512})+` consumes 512 bytes, and the splits of its run are
// the same at every round. The scan stops at a repeat and at a `?`: what such a node holds is read by the walk of that
// node's own body.
func piPatternVariableLengths(re *syntax.Regexp) []*syntax.Regexp {
	switch re.Op {
	case syntax.OpQuest:
		return []*syntax.Regexp{re}
	case syntax.OpRepeat:
		if re.Max > re.Min {
			return []*syntax.Regexp{re}
		}

		return nil
	case syntax.OpCapture, syntax.OpConcat, syntax.OpAlternate:
		var found []*syntax.Regexp

		for _, sub := range re.Sub {
			found = append(found, piPatternVariableLengths(sub)...)
		}

		return found
	default:
		// A star, a plus, an atom, an anchor or an empty match: it holds no variable length of its own, and what it
		// holds is the walk's to read.
	}

	return nil
}

// piPatternDelimited reports whether body holds a mandatory atom before or after inner whose bytes inner cannot consume:
// the quotes around the `a?` of `('a?')`, which hold every iteration of a repeat around the pair between one quote and
// the next, and the `b` after the run of `(a{1,8}b)+`, which holds each iteration's run before the next iteration
// starts. `(a{1,8}a)+` has no such atom, its `a` after the run being one the run can take, and so has `(?:a?a)*`.
func piPatternDelimited(body, inner *syntax.Regexp) bool {
	innerBytes := piPatternBytesOf(inner)

	before, beforeReached := piPatternPrefixBytes(body, inner)
	if beforeReached && slices.ContainsFunc(before, func(atom piPatternBytes) bool { return !atom.intersects(innerBytes) }) {
		return true
	}

	after, afterReached := piPatternSuffixBytes(body, inner)

	return afterReached && slices.ContainsFunc(after, func(atom piPatternBytes) bool { return !atom.intersects(innerBytes) })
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

// piPatternAmbiguousAlternatives returns the groups of pattern whose top-level branches can start with the same byte,
// each inside a repeat that can run without an upper bound: the ambiguous shape the parser merges or erases before the
// walk can see it. Go reads `(a|a)` as `a`, `(a|[a])` as `[a]` and `(a|\x61)` as `a`, so the tree holds no alternation
// left to compare, while node compiles every branch and backtracks over each of them at every iteration (issue #939).
//
// The scan reads the pattern's source, not its tree: escapes, character classes and nested groups are skipped so that a
// `|` inside one of them is no branch of the group being read, the group's own flags (`?:`, `?P<name>`) are stripped from
// its first branch before that branch is parsed, and the group counts as repeated when it, or an enclosing group, is
// followed by *, + or {n,} without an upper bound. A branch inside a repeat bounded at eight is not reported: the
// repeat's paths are at most 2^8, a constant of the pattern like any other bounded repeat's.
func piPatternAmbiguousAlternatives(pattern string) []string {
	groups := piPatternGroups(pattern)

	var found []string

	for i, group := range groups {
		// A `(` the source never closes holds no branch list: the pattern is unreadable, and the walk refuses it as
		// such rather than this scan reading a body that is not there.
		if group.end < 0 {
			continue
		}

		if len(piPatternBranches(pattern, group.start, group.end)) < 2 {
			continue
		}

		if !piPatternHoldsAmbiguousBranch(pattern, group.start, group.end) {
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

// piPatternGroups returns every group of pattern in the order their `(` appears, with the index of the group each one
// sits in: the group open at its `(` whose body holds it, which is the one that may be the repeat around it.
func piPatternGroups(pattern string) []piPatternGroup {
	var (
		groups []piPatternGroup
		open   []int // the indices of the groups whose `(` is open, innermost last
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
			// A group is recorded where it opens, so that the groups open around it are already known: the one below
			// it on the stack is the group whose body holds it, and the quantifier after its own `)` is not yet read.
			parent := -1
			if len(open) > 0 {
				parent = open[len(open)-1]
			}

			groups = append(groups, piPatternGroup{start: i, end: -1, parent: parent})
			open = append(open, len(groups)-1)
		case ')':
			if len(open) == 0 {
				continue
			}

			groups[open[len(open)-1]].end = i
			open = open[:len(open)-1]
		}
	}

	return groups
}

// piPatternHoldsAmbiguousBranch reports whether two of the group's top-level branches, between start and end (the index
// of its `(`), can begin with the same byte, or whether one of them can match nothing: a reader that compiles both
// branches has more than one way to consume the same run from the first iteration on, while the parser factors such a
// pair into a branch that can match nothing or merges it whole.
func piPatternHoldsAmbiguousBranch(pattern string, start, end int) bool {
	branches := piPatternBranches(pattern, start, end)
	firsts := make([]piPatternBytes, len(branches))

	for i, branch := range branches {
		if i == 0 {
			branch = piPatternStripGroupFlags(branch)
		}

		re, err := syntax.Parse(branch, syntax.Perl)
		if err != nil {
			// A branch the parser refuses is no branch this scan can read: the walk reports the pattern as unreadable.
			return false
		}

		if piPatternNullable(re) {
			return true
		}

		firsts[i] = piPatternFirstBytes(re)
	}

	for i, first := range firsts {
		for _, other := range firsts[i+1:] {
			if first.intersects(other) {
				return true
			}
		}
	}

	return false
}

// piPatternFirstBytes returns the set of bytes re can start with: the bytes of the first atom of a concat that is not
// nullable, every branch's first bytes of an alternation, and the body's when the group opens with a repeat or an
// optional expression.
func piPatternFirstBytes(re *syntax.Regexp) piPatternBytes {
	switch re.Op {
	case syntax.OpCapture, syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		return piPatternFirstBytes(re.Sub[0])
	case syntax.OpConcat:
		var set piPatternBytes

		for _, sub := range re.Sub {
			set = set.union(piPatternFirstBytes(sub))

			if !piPatternNullable(sub) {
				break
			}
		}

		return set
	case syntax.OpAlternate:
		var set piPatternBytes

		for _, sub := range re.Sub {
			set = set.union(piPatternFirstBytes(sub))
		}

		return set
	default:
		// An atom, the dot or an anchor: what it can consume is what it can start with, and an anchor consumes nothing.
	}

	return piPatternBytesOf(re)
}

// piPatternStripGroupFlags returns the branch without the group flags it starts with: the `?:` of a non-capturing group
// and the `?P<name>`, `?<name>` or `?'name'` of a named one, which belong to the group and not to its first branch.
func piPatternStripGroupFlags(branch string) string {
	if strings.HasPrefix(branch, "?:") {
		return branch[2:]
	}

	if !strings.HasPrefix(branch, "?") {
		return branch
	}

	if at := strings.Index(branch, ">"); at >= 0 && (strings.HasPrefix(branch, "?P<") || strings.HasPrefix(branch, "?<")) {
		return branch[at+1:]
	}

	if strings.HasPrefix(branch, "?'") {
		if at := strings.Index(branch[2:], "'"); at >= 0 {
			return branch[2+at+1:]
		}
	}

	return branch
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

// piPatternDelimitedBefore reports whether body holds a mandatory atom before inner whose bytes inner cannot consume:
// the quote before the run in `'[^']*`, which holds the run between one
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

// piPatternSuffixBytes returns the byte sets of the mandatory atoms re has to consume after it reaches inner, and
// whether it reaches it at all: inside a concat the atoms after the sub-expression that holds inner, and through a
// group or an alternation the atoms of the branch that reaches it. A repeat's body after inner counts only where the
// repeat itself has to run at least once.
func piPatternSuffixBytes(re, inner *syntax.Regexp) ([]piPatternBytes, bool) {
	if re == inner {
		return nil, true
	}

	switch re.Op {
	case syntax.OpConcat:
		var after []piPatternBytes

		for i := len(re.Sub) - 1; i >= 0; i-- {
			suffix, reached := piPatternSuffixBytes(re.Sub[i], inner)
			if reached {
				return append(after, suffix...), true
			}

			if !piPatternNullable(re.Sub[i]) {
				after = append(after, piPatternBytesOf(re.Sub[i]))
			}
		}

		return nil, false
	case syntax.OpAlternate, syntax.OpCapture:
		for _, sub := range re.Sub {
			if suffix, reached := piPatternSuffixBytes(sub, inner); reached {
				return suffix, true
			}
		}

		return nil, false
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		// Reached through a repeat's body, the atoms after inner are its suffix whatever the repeat's own count: the
		// repeat the walk is deciding on is the one that has to be delimited.
		return piPatternSuffixBytes(re.Sub[0], inner)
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

// holds reports whether r is one of the bytes the set names.
func (s piPatternBytes) holds(r rune) bool {
	if r < 256 {
		return s.bytes[r]
	}

	return s.any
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

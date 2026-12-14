// Pins the verdict of the shape check piPatternSuperLinearShapes decides with: a shape whose cost grows with the
// command's square or worse is refused, a shape whose cost grows with the command is not, and each finding names the
// rule that refused it (issue #939).
//
// The rows are the shapes the timing check of issue #866 caught and the ones it could not: `'*z`, the quadratic row of
// TestPiQuadraticPatternCheckRefusesAQuadraticPattern before this test replaced it, `.*b.*c`, `(a+)+` and `(a|a)*`, whose
// cost grows with the square of the command's length; the runs that can consume the atom that pinned their start,
// `x[^y]*z` and `git.*token`, the shape issue #866's `gh auth status` pattern was (the row of the pattern as it stood
// before issue #880 bound it); the repeats a group or an alternation hides, `x(.*)(.*)y` and `^(a|b|ab)*$`; and the shapes
// the two lists of .pi/deny-env-printing.json are written in, each of which the check has to accept: a guard whose bytes
// a run cannot consume, a run bounded at 512 characters or a group repeat bounded at eight, two stars separated by a
// mandatory byte neither can consume, and a pattern anchored at the text's start. The rows of issue #939's review hold
// the shapes those rules read once they read them per path, per body item and per iteration: a duplicate branch in a group
// inside the repeated group, `((a|a))*`; a run behind an alternation one of whose paths' pins it can take whole,
// `(zy|xq)[^x]*w`; a variable length after or inside the body, `(a{1,8}a)+` and `(?:a?a)*`; a bounded repeat of two or more
// over a run of its own, `(a+){8}`; a literal that is in only one path of the text between two runs, `x(ya|b)`; and the
// three shapes those rules have to keep accepting, `(a{1,8}b)+`, `(?:'a?')*` and `(?:'[^']*'){0,8}`. The check reads no
// clock: the verdict is a property of the pattern alone, so the same table decides the same way on any machine and under
// any load, which the measured check could not (CLAUDE.md, Testing; issues #866, #893 and #939).
//
// Round 5's audit named the shape no rule read: two bounded runs in sequence, each a constant of the pattern on its own,
// whose lengths multiply into a start position's cost past one 512-byte window - the pipe arm of patterns[62], which cost
// 2.5 to 4 seconds over a command of `go env GOENV ` repeated to the 32 KiB bound (a scratch probe). The rows pin the
// rule at both ends of its limit, 4096 lengths a start position, 512 times 8: the pipe arm as round 4 wrote it,
// two runs of one class in sequence, a bounded run beside a bounded repeat just over the limit, and a run beside the `?`
// of one class are refused, while the option reading of patterns[59] followed by one run, one run alone, two runs
// separated by a literal neither can consume, a fixed run beside one variable run and a bounded run beside a bounded
// repeat exactly at the limit are accepted (issue #957).
package architecture_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestPiPatternSuperLinearShapes pins piPatternSuperLinearShapes: every refused row names the rule that refused it, every
// accepted row comes back with no finding at all, and a finding names the sub-expression it matched rather than only the
// pattern the rule is about, so the failure of TestPiEnvDenyPatternsHaveNoSuperLinearShape tells the maintainer what to
// rewrite (issue #939).
func TestPiPatternSuperLinearShapes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		pattern string
		// want is the rules the checker has to answer with, in piPatternShapeRules' order: nil for a pattern the check
		// holds linear, which is the verdict every pattern of both lists gets.
		want []string
		// wantFindings is the count of findings the checker has to answer with, for the rows whose point is that two
		// shapes in one pattern are two findings: 0 leaves the count to the rules the row names.
		wantFindings int
		// why says what the shape costs and why the verdict follows from it: the failure message carries it, so a
		// verdict that moves says what the shape is, not only which rule name differed.
		why string
	}{
		{
			name:    "an unanchored run of quotes before a letter",
			pattern: `'*z`,
			want:    []string{piPatternShapeUnanchored},
			why:     "the star sits where a match begins, so an unanchored match tries every start position of a command of single quotes and each try scans the rest of it: n positions and n bytes each is n^2/2 steps, 16 times the 2 KiB command's 8 KiB one (measured 13 to 15 times in node, issue #939)",
		},
		{
			name:    "an unanchored run of a class before a letter",
			pattern: `[^a]*a`,
			why:     "the same shape written as a class instead of a literal byte: over a command of b's no position holds the a the run looks for, so every start position scans to the end before it fails",
			want:    []string{piPatternShapeUnanchored},
		},
		{
			name:    "two dot stars around a letter",
			pattern: `.*b.*c`,
			why:     "the first `.*` sits where a match begins, so each start position scans the command for the b; the two dot stars also split the same run, since the first one can consume the b the second one looks past",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAdjacent},
		},
		{
			name:    "two adjacent stars of the same class, anchored",
			pattern: `^a*a*$`,
			why:     "the split of a run of a's between the two stars is free, and the engine tries each one; anchoring the pattern at the text's start holds the attempt count at one, which the unanchored rule does not read, so the adjacency rule is the one that has to refuse it",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a star of dots around a letter, anchored",
			pattern: `^.*b.*$`,
			why:     "the first dot star can consume the b the second one is looking for past, so the split of a command with no b is free: anchored or not, the engine tries every split point of the run",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a plus inside a plus",
			pattern: `^(a+)+$`,
			why:     "every iteration of the outer plus chooses how many groups the run of a's is split into, and the paths through the two repeated groups multiply: the audit's N1 shape, exponential in the command's length where one pass is linear",
			want:    []string{piPatternShapeNested},
		},
		{
			name:    "a star inside a star",
			pattern: `^(a*)*$`,
			why:     "a star of an expression that can match nothing, inside a star: every iteration of the outer one may consume nothing, so the count of paths through the repeat is unbounded twice over, and the nullable body alone is the heavier finding",
			want:    []string{piPatternShapeNullable, piPatternShapeNested},
		},
		{
			name:    "an unbounded repeat of a nullable body",
			pattern: `^(a?){2,}$`,
			why:     "the body of the repeat matches the empty string, so each iteration may consume nothing and the engine's paths through the repeat multiply without the command growing: a repeat with no lower bound of one consumed byte is refused whatever its count",
			want:    []string{piPatternShapeNullable},
		},
		{
			name:    "a star of identical alternatives",
			pattern: `^(a|a)*$`,
			why:     "the repeat of a group whose branches match the same text: each iteration chooses a branch that consumes the same byte, and the choices multiply over the run",
			want:    []string{piPatternShapeAmbiguous},
		},
		{
			name:    "a star of identical alternatives in a group of their own",
			pattern: `^((a|a))*$`,
			why:     "the duplicate branch sits in a group inside the repeated group, and the group around it is the one the star repeats: a scan that read only the repeated group's own branches would read one branch there, while node compiles both and backtracks over each at every iteration (measured exponential: 11.7 ms at 20 a's, 151 ms at 24 and 715 ms at 26, a scratch probe)",
			want:    []string{piPatternShapeAmbiguous},
		},
		{
			name:    "a star of identical alternatives in a non-capturing group of their own",
			pattern: `^((?:a|a))*$`,
			why:     "the same shape written with `?:`: the enclosing group is the repeat's body, and the duplicate branch inside it is what the parser erases and node compiles (measured exponential: 0.1 ms at 14 a's against 345 ms at 26, a scratch probe)",
			want:    []string{piPatternShapeAmbiguous},
		},
		{
			name:    "a star of a group of identical alternatives followed by a letter",
			pattern: `^((a|a)x)*$`,
			why:     "the enclosing group holds the duplicate branch and a letter after it, so the branch is no repeat of its own: the group around it is repeated, and every iteration splits the same letter two ways (measured exponential: 0.04 ms at 24 characters against 8.8 ms at 40, a scratch probe)",
			want:    []string{piPatternShapeAmbiguous},
		},
		{
			name:    "a star of a letter and a group of identical alternatives",
			pattern: `^(x(a|a))*$`,
			why:     "the duplicate branch stands after the letter of the repeated group: the group it sits in is the one the star repeats, and node's two ways of consuming its a multiply with the iterations (measured exponential: 0.04 ms at 24 characters against 8.9 ms at 40, a scratch probe)",
			want:    []string{piPatternShapeAmbiguous},
		},
		{
			name:    "a star of alternatives one of which is a prefix of the other",
			pattern: `^(a|ab)*$`,
			why:     "the branches can both match an a, so the boundary between one iteration and the next is free wherever an a stands; a repeat of a group whose branches' bytes overlap is refused, the branches' text being equal or not",
			want:    []string{piPatternShapeAmbiguous},
		},
		{
			name:    "a star of three alternatives the parser cannot factor",
			pattern: `^(a|b|ab)*$`,
			why:     "two branches can both match an a, and with a third branch the parser factors nothing, so the tree holds no nullable branch to report: the rule reads the group's source, where the branches' first bytes `a`, `b` and `a` are the ones the repeat can split",
			want:    []string{piPatternShapeAmbiguous},
		},
		{
			name:    "a star of the same three alternatives in the other order",
			pattern: `^(ab|a|b)*$`,
			why:     "the order of the branches decides nothing: `ab` and `a` can both begin an iteration, so a boundary inside an a is free wherever one stands",
			want:    []string{piPatternShapeAmbiguous},
		},
		{
			name:    "a star of a group the parser merges into a class",
			pattern: `(a|[a])*`,
			why:     "Go reads `(a|[a])` as `[a]`, one class with one way to consume a byte, while node compiles both branches and backtracks over each of them at every iteration: the rule parses the group's branches from the pattern's source, where both start with an a",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAmbiguous},
		},
		{
			name:    "a star of a group whose branches differ only in the escape that spells the same byte",
			pattern: `(a|\x61)*`,
			why:     "`\x61` is an a, so the two branches match the same text and the parser merges them the way it merges `(a|[a])`: a rule that compared the source's branches as text would read two different branches",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAmbiguous},
		},
		{
			name:    "a star of a class and a byte of it",
			pattern: `([ab]|b)*`,
			why:     "the first branch's bytes hold the second branch's, so an iteration may take the b either way and the boundary between iterations is free",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAmbiguous},
		},
		{
			name:    "a star of a class and the class of two of its bytes",
			pattern: `(\s|[ \t])*`,
			why:     "`[ \t]` is part of `\\s`, so the branches' first bytes overlap and a blank's iteration has two ways to consume it",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAmbiguous},
		},
		{
			name:    "a star of a branch in a group and the same byte beside it",
			pattern: `((a)|a)*`,
			why:     "a capture around one branch is no second branch to the parser alone: the rule unwraps the branch's group, so the two a's are two branches of the repeat",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAmbiguous},
		},
		{
			name:    "a star of a non-capturing group's identical alternatives",
			pattern: `(?:a|a)*`,
			why:     "the `?:` belongs to the group and not to its first branch: a rule comparing the branches as text would read `?:a` and `a` as different branches, so the scan strips the group's flags before it compares them",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAmbiguous},
		},
		{
			name:    "a run of a class the letter before it can be consumed into",
			pattern: `x[^y]*z`,
			why:     "the guard `x` is a byte the run `[^y]*` can consume, so a command of x's gives every x a scan of the rest of the command for the z: the attempt positions are not disjoint, and the cost is the command's square, which is what the rule's premise about a guard that closes the run is checked for now",
			want:    []string{piPatternShapeUnanchored},
		},
		{
			name:    "a run of a class behind an alternation one of whose branches the class can consume",
			pattern: `(zy|xq)[^x]*w`,
			why:     "the attempts are pinned to `zy` or to `xq`, and the run can consume the whole `zy` of one path while it stops at the `x` of the other: a command of `zy`s gives every `zy` a scan of the rest of the command, so the paths' pins have to be read one by one, and the branch whose run cannot take the pin masks nothing (a scratch probe measured 12.7 ms at 8 KiB, 42.7 times its 1 KiB cost)",
			want:    []string{piPatternShapeUnanchored},
		},
		{
			name:    "a run of a class behind an alternation of two words the class can consume",
			pattern: `(?:yy|xx)[^y]*z`,
			why:     "the `yy` path's pin is consumable and the `xx` path's is a guard: the rule refuses the pattern for the path whose attempt positions are not disjoint, as the auditor's probe measured it quadratic over a command of x's (26 ms at 8 KiB against 460 ms at 32 KiB)",
			want:    []string{piPatternShapeUnanchored},
		},
		{
			name:    "a run of a class behind an alternation of a separator and a word the class can consume",
			pattern: `(?:;|git)[^;]*token`,
			why:     "the `;` path's pin is a byte the run cannot consume, and the `git` path's three are ones it can: the run shares its text with the `git` an attempt began at, and a command of `git`s scans the rest of the command from every one of them (measured quadratic: 8.5 ms at 8 KiB, 46.6 times the 1 KiB cost, a scratch probe)",
			want:    []string{piPatternShapeUnanchored},
		},
		{
			name:    "a run of a class behind an alternation the pattern is anchored at",
			pattern: `^(zy|xq)[^x]*w`,
			why:     "the same alternation behind the `^` anchor: one match attempt reaches the run whatever its bytes, so the pins of its paths are no start positions to share and the rule about them does not fire - the row is what keeps the alternation's per-path pins from refusing every anchored pattern that holds one",
		},
		{
			name:    "a dot star behind the word it can consume",
			pattern: `git.*token`,
			why:     "the dot can consume the `git` the attempt started at, so a command of git's gives every attempt a scan to the end: the shape the timing check's growth command over `git` repeated read, and the one the static check must refuse without reading the time",
			want:    []string{piPatternShapeUnanchored},
		},
		{
			name:    "the gh auth status token flag without its 512-character bound",
			pattern: `\bgh['"\\]*[ \t]+auth[ \t]+(token|status[^\n;&|]*[ \t](-[A-Za-z]*t[A-Za-z]*|--show-token))`,
			why:     "the pattern of issue #866, before issue #880 bounded the run after `status`: the run's class can consume the `gh`, `auth` and `status` the attempt started at, so a command of `gh auth status ` repeated scans the rest of the line at every word, and the list paid about 2.6 ms at 8 KiB and 40 to 54 ms at 32 KiB for it. This row is the guard issue #880's change needs: the bounded pattern below is refused by nothing of this rule, and this one has to be refused by it, so a later edit that unbounds the run fails here rather than in a timing test on a loaded machine",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAdjacent},
		},
		{
			name:    "the gh auth status token flag as issue #880 bounded it",
			pattern: `\bgh['"\\]*[ \t]+auth[ \t]+(token|status([^\n;&|]{0,512}[ \t](-[A-Za-z]*t[A-Za-z]*|--show-token)|[^\n;&|]{513}))`,
			why:     "the pattern the list holds since issue #880: the run after `status` is bounded at 512 characters and a longer segment is refused whole, so the scans of two start positions are a constant's length and the unanchored rule is cleared - the flag cluster's own two runs are the finding TestPiPatternShapeExceptionsAreRecorded records",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "two dot stars in groups of their own",
			pattern: `x(.*)(.*)y`,
			why:     "a group is what it holds: the pair `.*` and `.*` is the `.*b.*` split of the same run, and a walk of the concat's direct children sees two groups there and no repeat at all. The dot star after `x` is also one every start position scans, since its bytes can consume the x",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAdjacent},
		},
		{
			name:    "two class stars in groups of their own",
			pattern: `x([^a]*)([^a]*)y`,
			why:     "the same pair written with a class instead of the dot, inside two groups: the split of a run of non-a bytes between the two stars is free wherever the run stands",
			want:    []string{piPatternShapeUnanchored, piPatternShapeAdjacent},
		},
		{
			name:    "two pairs of the same two class stars, split at different letters",
			pattern: `^[A-Za-z]*e[A-Za-z]*x[A-Za-z]*t[A-Za-z]*$`,
			why:     "three runs of letters split at the `e`, the `x` and the `t`, and each pair of them is a split of the same text: the pairs' reviews print the same two runs, so a finding keyed by the two of them alone records the second and the third split as the first one's. Each split of the command's letters is a scan of the rest of the run, and node measures 2.7 ms at 1 KiB against 79 ms at 8 KiB over a command of e's (a scratch probe)",
			want:    []string{piPatternShapeAdjacent},
			// Three runs make three pairs of neighbours and three pairs with one run between them: the point of the row is
			// that they are six findings and not one, since the text between the two repeats is part of the finding.
			wantFindings: 6,
		},
		{
			name:    "two splits of one run at the same letter",
			pattern: `^[A-Za-z]*e[A-Za-z]*e[A-Za-z]*$`,
			why:     "three runs of letters split at the two e's, and the two splits that are one occurrence apart hold the same two repeats with the same text between them: the finding names the pair and not where in the pattern it stands, so those two pairs are one finding and the pair across both e's is the second. The counts of this row and the next pin the limit the shape check's documentation states: an extra identical pair is understated, and a pair of a different text is not",
			want:    []string{piPatternShapeAdjacent},
			// Three runs make three pairs, and two of them print the same two repeats and the same text between them.
			wantFindings: 2,
		},
		{
			name:    "two splits of one run at different letters",
			pattern: `^[A-Za-z]*e[A-Za-z]*x[A-Za-z]*$`,
			why:     "the same three runs split at the `e` and the `x`, and no two of the three pairs hold the same text between them: three findings against the two of the row above it, which is the count the documentation has to give",
			want:    []string{piPatternShapeAdjacent},
			// Three runs make three pairs, and each prints a text between the repeats the others do not.
			wantFindings: 3,
		},
		{
			name:    "two stars in groups, anchored",
			pattern: `^(a*)(a*)$`,
			why:     "the shape `^a*a*$` written through two groups: anchoring holds the attempt count at one, and the split of a run of a's between the two stars is free, so the adjacency rule is the one that has to refuse it",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a repeat whose branch of a group is a star, before another star",
			pattern: `x((a*)|b)(a*)y`,
			why:     "the group's first branch opens with a star, so an attempt may reach the next star with the first one's run split free between them: a rule that read only a whole-group repeat as the first of a pair would see an atom there",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a literal in one branch of the text between two runs",
			pattern: `^[^\n]*x(ya|b)[^y]*z`,
			why:     "the `y` of the `ya` branch is no delimiter between the two runs: the `b` branch is free of it, and the second run then takes the rest of the command. A literal has to be on every path through the text between the runs to hold them, and node measures the shape quadratic over a command of `xb`s (15.4 ms at 8 KiB, 50 times the 1 KiB cost, a scratch probe)",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a literal in the nullable branch of the text between two runs",
			pattern: `^[^\n]*x(y|)q[^y]*z`,
			why:     "the parser reads `(y|)` as an optional `y`, and a part that can match nothing holds no delimiter: the branch beside it consumes no byte, so the second run again takes the rest of the command (measured quadratic: 12.3 ms at 8 KiB, 42 times the 1 KiB cost, a scratch probe)",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a literal in one branch of an alternation between two runs",
			pattern: `^[abX]*(?:Xb|a)a*!`,
			why:     "the `X` sits only in the `Xb` branch, so the `a` branch leaves the two runs `[abX]*` and `a*` to split the run of a's between them: node measures 2.1 ms at 1 KiB against 43 ms at 8 KiB over a command of a's (a scratch probe)",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a literal in the optional part of the text between two runs",
			pattern: `^[aX]*(?:X?a)a*!`,
			why:     "the `?` around the `X` makes it a literal the text between the runs may skip, so it holds nothing: the split of a run of a's between the two runs is free, and node measures 0.7 ms at 1 KiB against 43 ms at 8 KiB (a scratch probe)",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a bounded repeat of a variable count inside an unbounded one",
			pattern: `^(a{1,8})+$`,
			why:     "each iteration of the outer plus chooses how many bytes its `a{1,8}` takes, so a run of a's is split into rounds in as many ways as there are lengths: the paths multiply with the rounds, and a rule that read only an unbounded repeat inside an unbounded one would accept it",
			want:    []string{piPatternShapeNested},
		},
		{
			name:    "a bounded repeat of a variable count after a letter of the body",
			pattern: `^(a{1,8}a)+$`,
			why:     "the variable count stands after the body's first letter rather than at its start, and the `a` after it is one it can consume: nothing holds the split of the run, so each iteration chooses its length and the paths multiply (measured exponential: 0.15 ms at 22 a's against 2.4 ms at 28, a scratch probe)",
			want:    []string{piPatternShapeNested},
		},
		{
			name:    "a bounded repeat of a variable count inside a group of the body",
			pattern: `^(a(a{1,8}))+$`,
			why:     "the variable count is one group deep and its body's letter before it is the one it can consume: a rule that read the body's own first item would see a letter there and no variable length at all (measured exponential: 0.11 ms at 22 a's against 1.8 ms at 28, a scratch probe)",
			want:    []string{piPatternShapeNested},
		},
		{
			name:    "two bounded repeats of a variable count in one body",
			pattern: `^(a{1,8}a{1,8})+$`,
			why:     "neither of the body's two variable counts is held by a mandatory atom the other cannot consume, so each iteration chooses two lengths and the paths multiply: the auditor measured 0.87 s at 24 characters and 3.8 s at 30, exponential on a command of a's",
			want:    []string{piPatternShapeNested},
		},
		{
			name:    "an unbounded repeat of a body with an optional letter",
			pattern: `^(?:a?a)*$`,
			why:     "the body's `?` makes each iteration consume one or two bytes, so a run of a's is split into rounds in as many ways as there are lengths - the textbook exponential shape - and no mandatory atom holds the optional letter (measured exponential: 0.19 ms at 22 a's against 3.4 ms at 28, a scratch probe)",
			want:    []string{piPatternShapeNested},
		},
		{
			name:    "an unbounded repeat of a body with an optional letter before a variable repeat",
			pattern: `^(?:b?a{1,2})*$`,
			why:     "the optional letter is held by the `a` after it, and the variable repeat after that is held by nothing: one variable length the body cannot pin is enough (measured exponential: 0.16 ms at 22 a's against 3.0 ms at 28, a scratch probe)",
			want:    []string{piPatternShapeNested},
		},
		{
			name:    "a bounded repeat of a variable count held by a letter after it",
			pattern: `^(a{1,8}b)+$`,
			why:     "every iteration's run of a's has to end at a `b`, a byte the run cannot consume, so the run's splits are the positions of the b's and the paths are one: the row is what keeps the rule from refusing every variable repeat inside an unbounded one",
		},
		{
			name:    "an unbounded repeat of an optional letter between two quotes",
			pattern: `^(?:'a?')*$`,
			why:     "the quotes before and after the optional letter are bytes it cannot consume, so each iteration's quote holds where it starts and where it ends, and the run of a's is split once: the second row the variable-length rule has to accept",
		},
		{
			name:    "a bounded repeat of two or more over a run of a's",
			pattern: `^(a+){8}$`,
			why:     "the body's one run of a's is divided into eight rounds, so a command of a's that no round count consumes is split eight ways, a polynomial of the command's length with degree eight: the auditor measured 4.3 ms at 20 a's and 455 ms at 40, and a fixed count is no constant of the body's split",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a bounded repeat of two over a run of a's",
			pattern: `^(?:a+){2}$`,
			why:     "the same shape at the smallest count that repeats the body twice, and the split of the run between the two rounds is free wherever it stands: the auditor's probe measured 3.3 ms at 1 KiB and 3 s at 64 KiB, a quadratic where one pass is linear",
			want:    []string{piPatternShapeAdjacent},
		},
		{
			name:    "a bounded repeat of a run between quotes",
			pattern: `^(?:'[^']*'){0,8}$`,
			why:     "the quotes around the run hold every iteration between one quote and the next, so the split between two rounds is no split of the same text: the shared prefix patterns of both lists repeat a body in this shape, and the row is what keeps the bounded repeat's own pair from refusing them",
		},
		{
			name:    "a bounded repeat of a fixed count inside an unbounded one",
			pattern: `^(a{512})+$`,
			why:     "every iteration consumes exactly 512 bytes, so the split of a run of a's is fixed at every 512th byte and the count of paths is one: a fixed-width body is no variable length to split, and the row is what keeps the nested rule from refusing every bounded repeat inside an unbounded one",
		},
		{
			name:    "a pattern the checker cannot parse",
			pattern: `(?<'name'>a)`,
			why:     "Go's RE2 parses every pattern the extension compiles, so a pattern it cannot read is one no check of this package read either: a checker that treated it as cheap would pass the one pattern whose cost nothing here can name",
			want:    []string{piPatternShapeUnreadable},
		},
		{
			name:    "an anchored star of a class followed by another star of a class",
			pattern: `^a*b*c$`,
			why:     "two unbounded repeats whose bytes are disjoint: neither can consume the text the other scans, so the split point between them is not free and the cost is one pass over the command",
		},
		{
			name:    "a star of a class a guard cannot be",
			pattern: `(^|[\n;&|])[^\n;&|]*z`,
			why:     "the guard consumes one byte of a set the run cannot consume, so the run after it stops at the next guard byte and the runs of two start positions never overlap: the shape of the shared prefix patterns of the list, and the reason they are linear over a command of separators",
		},
		{
			name:    "a star behind a quote delimiter",
			pattern: `'[^']*x`,
			why:     "the run cannot consume the quote that opens it, so every start position's scan is bounded by the next quote and the runs are disjoint",
		},
		{
			name:    "an unanchored class of quotes between two letters, behind its guard",
			pattern: `(^|[\s;&|])['"\\]*g['"\\]*i['"\\]*t`,
			why:     "the reviewer's git pattern's shape: the guard consumes one byte the quote star cannot consume, and each star of quotes is separated from the next by a mandatory letter it cannot consume either, so no text is split between two of them and no start position scans a run another one scans",
		},
		{
			name:    "a bounded run then an unbounded one",
			pattern: `(^|[\n;&|])[^\n;&|]{512}[^\n;&|]*x`,
			why:     "the fixed 512 bytes are a constant of the pattern, not a factor of the command's length, and the star after them stops at the guard byte as the row above it does: the cost is linear with a constant of 512 per start position, which the bound on a command's length holds",
		},
		{
			name:    "two bounded runs of one class in sequence",
			pattern: `^[^a]{0,512}[ \t][^a]{0,512}$`,
			why:     "each run is a constant of the pattern at one start position, and a product of two constants is a constant too - but it is 513 times 513, a start position's work beyond the 512 bytes one run's window holds, and a command of 32 KiB gives the engine as many start positions as it has occurrences of the word before them. The blank between the two runs is a byte both classes hold, so the first run may take it and the second may read it again: the split point is free, and the engine tries each one (round 5's audit, finding AI, the shape the pipe arm of patterns[62] had)",
			want:    []string{piPatternShapeMultipliedRuns},
		},
		{
			name:    "a bounded run and the question of one class",
			pattern: `^[^a]{0,512}[^b]?$`,
			why:     "the `?` of one class is a bounded run of two lengths, and beside a 513-length window it multiplies to 1026: under the limit of 4096 one start position's product of lengths stays a constant of the pattern, as one 512-byte run's 513 lengths do, so the small case of the shape is accepted (the list's `find` arm holds one, round 5's audit's finding; the limit is the maintainer's call, and the row pins where it stands)",
		},
		{
			name:    "a non-capturing optional group of a bounded run after a bounded run",
			pattern: `^[^a]{0,512}(?:[^a]{0,512})?$`,
			why:     "the second bounded run stands in a non-capturing `?` group, `(?:[^a]{0,512})?`: the parser leaves no capture around it, so the group's body is the run itself and the group may be skipped or may consume exactly what the run holds, which makes the two runs one sequence around it as the substitution arm of patterns[62]'s `(...)?` groups are (round 6's audit, finding L1). A rule that reads a `?` group only when its body is a capture or a concat sees no second run and counts only the first run's 513 lengths, while one start position tries 513 times 513 splits of the text (issue #979)",
			want:    []string{piPatternShapeMultipliedRuns},
		},
		{
			name:    "a non-capturing optional bounded run after a run just over the limit",
			pattern: `^[^a]{0,900}(?:[^a]{2,5})?$`,
			why:     "the `?` over the bounded run `[^a]{2,5}` takes the run's four lengths and the empty one, five lengths in all, so the first run's 901 lengths beside them multiply to 4505, past the limit of 4096: a count that dropped the `?`'s empty length would read 4 and count 3604, which is under the limit and accepted (issue #979, round 1's review of #958, finding 5)",
			want:    []string{piPatternShapeMultipliedRuns},
		},
		{
			name:    "a non-capturing optional bounded run after a run under the limit",
			pattern: `^[^a]{0,818}(?:[^a]{2,5})?$`,
			why:     "819 lengths of the first run beside the 5 the `?` over `[^a]{2,5}` takes (0, 2, 3, 4 and 5) is 4095, at or under the limit of 4096, so the row pins the exact count from below too: a count of 6 would read 4914 and refuse it (issue #979, round 1's review of #958, finding 5)",
		},
		{
			name:    "a bounded run and a bounded repeat of one class just over the limit",
			pattern: `^[^a]{0,512}[^b]{0,8}$`,
			why:     "513 lengths beside 9 is 4617, past the limit of 4096 lengths one start position may split a text into: the two runs' classes share every byte, so the split point between them is free and the engine tries each one, and the row is what keeps the limit from growing without a refused row to hold it",
			want:    []string{piPatternShapeMultipliedRuns},
		},
		{
			name:    "a bounded run and a bounded repeat of one class at the limit",
			pattern: `^[^a]{0,511}[^b]{0,7}$`,
			why:     "512 lengths beside 8 is exactly 4096, the limit itself: the rule refuses a product past 4096 and not one at it, so a start position's work is held to the 4096 lengths the widest run of the list and its group repeat, 512 times 8, already give it",
		},
		{
			name:    "the substitution arm of the list's go env GOENV pattern",
			pattern: "(\\$\\(|`|<\\()([^)`]{0,512}[\\s/;&|(])?['\"\\\\]*g['\"\\\\]*o[$'\"\\\\]*[ \\t]([^\\n;&|()`]{0,512}[ \\t])?['\"\\\\]*e[$'\"\\\\]*n[$'\"\\\\]*v[$'\"\\\\]*[ \\t][^\\n;&|()`]{0,512}G[$'\"\\\\]*O[$'\"\\\\]*E[$'\"\\\\]*N[$'\"\\\\]*V\\b",
			why:     "patterns[62]'s substitution arm as round 6 found it: its first two 512-byte runs stand in `(...)?` groups, which the rule read as atoms it could skip, while the arm may consume exactly what they hold - so the three runs of one class are one sequence, 513 lengths three times over, over a hundred million ways for one start position to split the text, and node measured the arm at 139 ms and the whole entry at 265 ms over `$(go env ` repeated to 32 KiB (round 6's audit, finding L1). The arm is refused here and the row stays after the rewrite, as the pipe arm's does: a run that comes back into a `?` group fails here rather than in a command the agent waits on",
			want:    []string{piPatternShapeMultipliedRuns},
		},
		{
			name:    "a bounded run whose class is one capture deep",
			pattern: `^[^a]{0,512}([^a]){0,512}$`,
			why:     "the second run's class sits in a capture, `([^a]){0,512}`, which is the run `[^a]{0,512}`: a rule that read only a repeat whose body is the class itself saw a repeat of a group there and no run at all, while node splits the text between the two runs as freely as it does between two bare ones - 21 s at 32 KiB with no capture in the way of the second run (round 6's review, finding BC). The row holds the capture's own bytes as the split's text, and the first run's class takes every one of them",
			want:    []string{piPatternShapeMultipliedRuns},
		},
		{
			name:    "the pipe arm of the list's go env GOENV pattern",
			pattern: "(^|[\\s;&|()`{=/])['\"\\\\]*g['\"\\\\]*o[$'\"\\\\]*[ \\t]([^\\n;&|()`]{0,512}[ \\t])?['\"\\\\]*e[$'\"\\\\]*n[$'\"\\\\]*v[$'\"\\\\]*[ \\t][^\\n;&|()`]{0,512}G[$'\"\\\\]*O[$'\"\\\\]*E[$'\"\\\\]*N[$'\"\\\\]*V\\b[^\\n;&|()`]{0,512}\\|",
			why:     "patterns[62]'s pipe arm as round 4 wrote it: the two 512-byte runs after the words the arm looks for can each consume `GOENV` and the blanks around it, and the run before `env` reads them too, so a command of `go env GOENV ` repeated to 32 KiB cost the pattern 2 473 to 4 074 ms in node (round 5's audit, finding AI) while every rule above read the arm as a constant per start position. The row is the arm and not the whole entry: a rewrite of the substitution arm leaves it as it is, and the entry's own shape is pinned here once",
			want:    []string{piPatternShapeMultipliedRuns},
		},
		{
			name:    "option reading of the go env shape followed by one free run",
			pattern: `(^|[\s;&|])['"\\]*g['"\\]*o[$'"\\]*([ \t]+-\S*([ \t]+[^-\s;&|()]\S*)?){0,4}[ \t]+[^\n;&|'"]{0,512}GOENV`,
			why:     "the shape patterns[59] reads the go command's options in, followed by one run of the 512-byte window the list writes: the option group repeats a cluster rather than one class, so the rule reads no run of it, and the one run after the blanks has no second run beside it to multiply with - this is the row that keeps the rule from refusing the shape the pipe arm is rewritten into",
		},
		{
			name:    "one bounded run",
			pattern: `\bsystemctl\b[^\n;&|]{0,512}otelcol`,
			why:     "the shape most of the list's patterns read a word in: a 512-byte window is the constant one start position pays, and 513 lengths of one run are within the 512 bytes the rules accept as that constant - the row is what keeps the rule from refusing every pattern that stays under 512 bytes a start position",
		},
		{
			name:    "two bounded runs separated by a literal neither can consume",
			pattern: `^[^a]{0,512}a[^a]{0,512}$`,
			why:     "the `a` between the two runs is a byte neither class holds, so the second run stops before every `a` and no split of the first run crosses it: the text is split at the literal's positions and not at one of the run's own, as the delimiter of the adjacency rule holds its two repeats",
		},
		{
			name:    "a bounded repeat of a shape with a letter after it",
			pattern: `\bsystemctl\b[^\n;&|]{0,512}((\\\n|[<>]&|>\||&>)[^\n;&|]{0,100}){0,8}(edit|enable)$`,
			why:     "the systemctl write patterns' shape: a bounded run and a group repeat bounded at eight, so the whole pattern reads at most a constant number of bytes past each command word, and the cost is linear in the command",
		},
		{
			name:    "a bounded repeat of a literal",
			pattern: `'{400}x`,
			why:     "the reference match of the measured check (piPatternCostReference before issue #939): 400 quotes and a letter that never comes, a fixed number of steps a start position, which is linear in the command",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			shapes := piPatternSuperLinearShapes(tc.pattern)

			if diff := cmp.Diff(tc.want, piPatternShapeRuleNames(shapes)); diff != "" {
				t.Errorf("piPatternSuperLinearShapes(%q) answered the rules below, want the ones the row names (-want +got):\n%s\n%s",
					tc.pattern, diff, tc.why)
			}

			if tc.wantFindings != 0 && len(shapes) != tc.wantFindings {
				t.Errorf("piPatternSuperLinearShapes(%q) answered %d findings (%q), want %d: a finding names the pair of repeats and the text between them, so two pairs whose text between differs are two findings and not one, while two pairs that print the same are one\n%s",
					tc.pattern, len(shapes), piPatternShapeLines(shapes), tc.wantFindings, tc.why)
			}

			for _, shape := range shapes {
				if shape.rule == piPatternShapeUnreadable {
					continue
				}

				if shape.at == "" {
					t.Errorf("piPatternSuperLinearShapes(%q) answered the rule %q with no sub-expression: a finding that names no sub-expression leaves the maintainer to find the shape the check refused in a pattern of up to a few thousand characters, which is what the failure of TestPiEnvDenyPatternsHaveNoSuperLinearShape says to rewrite (issue #939)",
						tc.pattern, shape.rule)
				}
			}
		})
	}
}

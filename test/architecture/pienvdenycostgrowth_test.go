// Pins the verdict of the shape check piPatternSuperLinearShapes decides with: a shape whose cost grows with the
// command's square or worse is refused, a shape whose cost grows with the command is not, and each finding names the
// rule that refused it (issue #939).
//
// The rows are the shapes the timing check of issue #866 caught and the ones it could not: `'*z`, the quadratic row of
// TestPiQuadraticPatternCheckRefusesAQuadraticPattern before this test replaced it, `.*b.*c`, `(a+)+` and `(a|a)*`, whose
// cost grows with the square of the command's length; and the shapes the two lists of .pi/deny-env-printing.json are
// written in, each of which the check has to accept: a guard whose bytes a run cannot consume, a run bounded at 512
// characters or a group repeat bounded at eight, two stars separated by a mandatory byte neither can consume, and a
// pattern anchored at the text's start. The check reads no clock: the verdict is a property of the pattern alone, so
// the same table decides the same way on any machine and under any load, which the measured check could not
// (CLAUDE.md, Testing; issues #866, #893 and #939).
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
			name:    "a star of alternatives one of which is a prefix of the other",
			pattern: `^(a|ab)*$`,
			why:     "the branches can both match an a, so the boundary between one iteration and the next is free wherever an a stands; a repeat of a group whose branches' bytes overlap is refused, the branches' text being equal or not",
			want:    []string{piPatternShapeAmbiguous},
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

// Pins the verdict of the deny-list patterns' cost check: a pattern whose cost grows with the square of the command's
// length is a violation, a linear one is not, and the measure is the growth between two lengths of the same command
// rather than the time one run takes (issue #866).
//
// TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes (pienvdenyreviewer_test.go) bounds the wall-clock time all
// patterns of .pi/deny-env-printing.json together take over a 32 KiB command at 1000 ms. That bound is what a linear
// pattern reaches under load with no pattern changed: CI run 47290752686 (a gh digest bump, subtest git_repeated) took
// 1090 ms, and two local make check runs of two units on 2026-12-04 took 1080 to 1325 ms, both passing when run alone.
// What the bound is there to catch is a pattern whose cost grows with the square of the command's length - the prefix
// patterns with a run of optional groups before a word, the systemctl and make patterns with their repeated separators
// - and that cost is a ratio of two lengths of the same command, not a time: a quadratic pattern roughly quadruples
// from 16 KiB to 32 KiB, a linear one roughly doubles, and the machine's load scales both times alike.
//
// piQuadraticPatterns measures that ratio per pattern and per case, re-measures a suspicious pair best-of-N at both
// lengths before it reports it, and keeps one loose absolute backstop for a pattern that is slow at the bound alone.
// The coder rewires the cost test above onto it (issue #866). This file pins its verdict before that rewiring, on a
// pattern written for the purpose: the pattern of a quadratic scan is a violation, and the patterns that stay linear
// over the same command are not, the expensive one included, which load has to leave alone.
package architecture_test

import (
	"slices"
	"strings"
	"testing"
)

// TestPiQuadraticPatternCheckRefusesAQuadraticPattern pins piQuadraticPatterns' verdict per pattern: an unanchored run
// of quotes before a letter scans the rest of a run of single quotes from every start position, so its cost over the
// case's 32 KiB command is the square of its cost over the same command cut at 16 KiB and the check has to report it.
// The same pattern anchored, a bare letter, and a pattern whose cost is large but doubles with the length have to come
// back as no violation: the first two stay below the noise floor, where the check reports nothing, and the last one is
// exactly the linear pattern whose 32 KiB time grew to seconds under load without a pattern changing (issue #866).
func TestPiQuadraticPatternCheckRefusesAQuadraticPattern(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	// The command the cost test measures its case of single quotes over: the extension still matches a command of the
	// bound's length, and a run of one character is what an instruction or a minified file fills it with.
	command := strings.Repeat("'", piMaxCommandLength)
	cases := []piPatternCost{{name: "single quotes", command: command}}

	tests := []struct {
		name string
		// patterns is the list the row hands the check, as both of the extension's lists arrive there.
		patterns []string
		// quadratic is the patterns of that list the row expects to come back, by their place in it.
		quadratic []string
	}{
		{
			name:      "an unanchored run of quotes before a letter",
			patterns:  []string{"'*z"},
			quadratic: []string{"'*z"},
		},
		{
			// The check answers per pattern, so one quadratic pattern beside a linear one is one violation and not a
			// verdict on the list.
			name:      "the quadratic pattern beside an anchored one",
			patterns:  []string{"^'*z", "'*z"},
			quadratic: []string{"'*z"},
		},
		{
			name:      "an anchored run of quotes and a bare letter",
			patterns:  []string{"^'*z", "z"},
			quadratic: nil,
		},
		{
			// A linear pattern whose cost is above the noise floor: it compares two hundred quotes at every start
			// position, so the time is large in absolute terms and still doubles with the length. This is the row a
			// loaded machine fails if the check keeps any bound on the time alone - the 1090 to 1325 ms of the cost
			// test's git case under load - and the row its ratio of two lengths has to leave alone (issue #866).
			name:      "an expensive pattern whose cost still doubles with the length",
			patterns:  []string{"(?:'){2000}z"},
			quadratic: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			violations := piQuadraticPatterns(t, nodePath, tc.patterns, cases)

			reported := make([]string, 0, len(violations))

			for _, violation := range violations {
				if violation.caseName != cases[0].name {
					t.Errorf("the check reports the pattern %q of the case %q, which is no case it was given: the case's name is what says which of the cost test's commands a slow pattern stands in the way of, and a violation under another name points the maintainer at the wrong row (issue #866)",
						violation.pattern, violation.caseName)

					continue
				}

				if !slices.Contains(tc.patterns, violation.pattern) {
					t.Errorf("the check reports the pattern %q, which is no pattern of this row: a violation names a pattern of the list it measured, and one of another row's leaves the maintainer to look for a pattern that is not there (issue #866)",
						violation.pattern)
				}

				// The two times are the measurement the verdict rests on: the case's command cut at 16 KiB and at 32 KiB,
				// node's best of several runs. A violation with no time, or with the longer command the faster of the two,
				// is a measurement taken the wrong way round, and its verdict says nothing about a quadratic pattern.
				if violation.short <= 0 || violation.long <= 0 {
					t.Errorf("the check reports the pattern %q with %v ms over 16 KiB and %v ms over 32 KiB: both times are node's, so both are positive, and a report that carries none of the measurement cannot be checked against the growth the check is about (issue #866)",
						violation.pattern, violation.short, violation.long)

					continue
				}

				if violation.long <= violation.short {
					t.Errorf("the check reports the pattern %q with %v ms over 16 KiB and %v ms over 32 KiB, which is no growth: the command at 32 KiB is the one at 16 KiB repeated twice, so a pattern of any cost takes longer over it, and the two times the wrong way round are the measurement's own bug (issue #866)",
						violation.pattern, violation.short, violation.long)
				}

				reported = append(reported, violation.pattern)
			}

			if len(violations) != len(tc.quadratic) {
				t.Errorf("the check reports %d violations over the case %q, and %d of the row's %d patterns grow with the square of the command's length: the quadratic ones are %v and it answered %v. The bound the check replaces held the patterns of both lists together at 1000 ms over this command and failed under load with no pattern changed, so the verdict has to be the growth of each pattern and nothing else (issue #866)",
					len(violations), cases[0].name, len(tc.quadratic), len(tc.patterns), tc.quadratic, reported)
			}

			for _, pattern := range tc.patterns {
				if got, want := slices.Contains(reported, pattern), slices.Contains(tc.quadratic, pattern); got != want {
					t.Errorf("the check answers %t for the pattern %q, and it has to be %t: the cost test's bound exists for a pattern whose cost grows with the square of the command's length, and a check that reads a linear pattern as quadratic fails the list under load again, with no pattern changed (issue #866)",
						got, pattern, want)
				}
			}
		})
	}
}

// piPatternViolation is one pair of a case and a pattern whose cost grows with the square of the case's command
// length, with what the check measured over that command cut at the two lengths: node's best of several runs, in
// milliseconds, which is what keeps a loaded machine from reading a linear pattern as a quadratic one.
type piPatternViolation struct {
	caseName string
	pattern  string
	short    float64 // best-of-N ms over 16 KiB
	long     float64 // best-of-N ms over 32 KiB
}

// piQuadraticPatterns returns, for every case, the patterns whose cost over the case's command grows with the square of
// its length, as a violation each; an empty result means every pattern stays linear.
//
// STUB (issue #866): the coder replaces this body with the measurement - node timing every pattern over each case's
// command cut at 16 KiB and at 32 KiB, the pair a violation once its 32 KiB time is above a noise floor and its ratio
// above 3, a suspicious pair re-measured best-of-N at both lengths before it is reported, and one loose absolute
// backstop for a pattern that is slow at the bound alone. It answers nothing so that the test above states the
// contract the measurement has to meet: the quadratic row fails against this body and the linear rows pass, and the
// cost test is rewired onto the answer once the body measures.
func piQuadraticPatterns(_ *testing.T, _ string, _ []string, _ []piPatternCost) []piPatternViolation {
	return nil
}

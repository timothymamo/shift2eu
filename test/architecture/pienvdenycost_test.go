// Pins the verdict of the deny-list patterns' cost check: a pattern whose cost grows with the square of the command's
// length is a violation, a linear one is not, and the measure is the growth between two lengths of the same command
// rather than the time one run takes (issue #866).
//
// TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes (pienvdenyreviewer_test.go) used to bound the wall-clock time
// all patterns of .pi/deny-env-printing.json together took over a 32 KiB command at 1000 ms. That single run is what a
// linear list reaches under load with no pattern changed: CI run 47290752686 (a gh digest bump, subtest git_repeated)
// took 1090 ms, and two local make check runs of two units on 2026-12-04 took 1080 to 1325 ms, both passing when run
// alone. What that bound is there to catch on its own is a pattern whose cost grows with the square of the command's
// length - the prefix patterns with a run of optional groups before a word, the systemctl and make patterns with their
// repeated separators - and that cost is a ratio of two lengths of the same command, not a time: a quadratic pattern
// grows sixteenfold from 8 KiB to 32 KiB, a linear one fourfold, and the machine's load nearly leaves the ratio of the
// best runs alone.
//
// piQuadraticPatterns measures that ratio per pattern and per case in CPU time, re-measures a pair above a floor
// best-of-N at both lengths before it reads the ratio, and answers the violations it found beside how many pairs it
// measured and judged, so a run of node that timed nothing cannot pass for a list with nothing to report. What it
// guarantees is a pattern that is quadratic AND above the floor at the bound: a quadratic pattern under the floor costs
// too little to stall a call on its own, and its share of the time is the total's. The cost test asks it for
// both lists (issue #866). The bound on the sum stays as piPatternCostTotal, on the best run of the whole list rather
// than on one loaded one, since the extension runs every pattern of both lists before it allows a command, and the one
// pattern of today's list that is quadratic - the gh auth status token pattern, which sits under the floor today - is a
// named exception to the growth check (issue #866, the review's findings 1, 3 and 4). The tests below pin that verdict on
// patterns written for the purpose: the pattern of a quadratic scan is a growth violation, the patterns that stay
// linear over the same command are not, the expensive one included, which load has to leave alone, and a list of linear
// patterns whose times are each under the total and together over it is one total violation.
package architecture_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestPiQuadraticPatternCheckRefusesAQuadraticPattern pins piQuadraticPatterns' verdict per pattern and per list: an
// unanchored run of quotes before a letter scans the rest of a run of single quotes from every start position, so its
// cost grows sixteenfold from the case's command cut at 8 KiB to all of it, where a linear pattern's grows fourfold, and
// the check has to report it as a growth violation.
// The same pattern anchored, a bare letter, and a pattern whose cost is large but grows with the length have to come
// back as no violation: the first two stay under piPatternCostFloor, where the check measures and judges nothing, and the
// last one is exactly the linear pattern whose 32 KiB time grew to seconds under load without a pattern changing (issue
// #866).
// A list of linear patterns, each one far under both piPatternCostFloor and piPatternCostTotal and together over the
// total, is one total violation: the bound on the sum that the cost test held before issue #866, which the extension's
// running of every pattern of both lists before it allows a command still needs, and the one bound a list of patterns
// that are cheap on their own can fail (the review's finding 1).
// Every row also pins how much the check measured: piPatternCheck.measured is every pattern/case pair, so a run of node
// that timed nothing fails here instead of passing with no violation to report (the review's finding 3), and
// piPatternCheck.judged is the pairs above the floor, which is what tells a row pinning an expensive linear pattern from
// one whose pattern slipped under the floor (the review's finding 2).
func TestPiQuadraticPatternCheckRefusesAQuadraticPattern(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	// The command the cost test measures its case of single quotes over: the extension still matches a command of the
	// bound's length, and a run of one character is what an instruction or a minified file fills it with.
	command := strings.Repeat("'", piMaxCommandLength)
	cases := []piCostCase{{name: "single quotes", command: command}}

	// The total row's list: ninety linear patterns that each scan four hundred quotes, measured on 2026-12-04 at about
	// 24 ms over the 32 KiB command (best of five, a ratio of 4.1 from the command cut at 8 KiB). Each one is well
	// under piPatternCostFloor, so the check judges none of them and pays for no re-measurement, and together they take
	// about 2200 ms, twice piPatternCostTotal. That is what makes them the row for the bound on the list: no pattern of
	// it is expensive enough to be a growth violation, and the whole list over the bound is the one verdict it can get.
	// It is also the package's most expensive row: a first pass of about 2.2 to 2.5 s, then the whole list again
	// piPatternCostTotalRounds (3) times, since every run stays over the bound, so node measures the list four times,
	// about 9 to 10 s of the package's CPU time (the review's S1).
	linearPatterns := make([]string, 90)
	for i := range linearPatterns {
		linearPatterns[i] = fmt.Sprintf(`(?:'){400}%c`, 'a'+rune(i%26))
	}

	tests := []struct {
		name string
		// patterns is the list the row hands the check, as both of the extension's lists arrive there.
		patterns []string
		// exceptions is the row's own exemption table, a pattern's exact source to the ceiling in milliseconds its best
		// 32 KiB time has to stay under: nil for a row whose patterns are all judged, and the exemption is by exact
		// source, so a key one character off exempts nothing.
		exceptions map[string]float64
		// growth is the patterns of that list the row expects to come back as a violation of their growth.
		growth []string
		// exception is the patterns of that list the row expects to come back as an exception violation: exempt, and
		// over the ceiling its exemption holds it to.
		exception []string
		// total is how many total violations the row expects: the bound is on the case's whole list, so a case has at
		// most one.
		total int
		// judged is how many of the row's pattern/case pairs the check has to re-measure and read the ratio of: the ones
		// whose first 32 KiB time is above piPatternCostFloor, the exceptions aside.
		judged int
	}{
		{
			name:     "an unanchored run of quotes before a letter",
			patterns: []string{"'*z"},
			growth:   []string{"'*z"},
			total:    0,
			judged:   1,
		},
		{
			// The check answers per pattern, so one quadratic pattern beside a linear one is one growth violation and
			// not a verdict on the list.
			name:     "the quadratic pattern beside an anchored one",
			patterns: []string{"^'*z", "'*z"},
			growth:   []string{"'*z"},
			total:    0,
			judged:   1,
		},
		{
			name:     "an anchored run of quotes and a bare letter",
			patterns: []string{"^'*z", "z"},
			growth:   nil,
			total:    0,
			judged:   0,
		},
		{
			// A linear pattern whose cost is above piPatternCostFloor: it compares five thousand quotes at every start
			// position, so the time is large in absolute terms and still grows with the length. This is the row a loaded
			// machine fails if the check keeps any bound on the time alone - the 1090 to 1325 ms of the cost test's git
			// case under load - and the row its ratio of two lengths has to leave alone (issue #866). Measured on
			// 2026-12-04, best of five: 263 to 300 ms over the 32 KiB command against 46 ms over it cut at 8 KiB, a ratio
			// of 5.3 to 5.7, so it sits about three times above the floor with its ratio still well under 8. Two thousand
			// quotes were this row before, at 101 to 120 ms - 1.5 times above the floor, and under it on a faster machine,
			// which is the review's finding 2.
			name:     "an expensive pattern whose cost still grows with the length",
			patterns: []string{"(?:'){5000}z"},
			growth:   nil,
			total:    0,
			judged:   1,
		},
		{
			// The bound on the sum, which the extension needs because it runs every pattern of both lists before it
			// allows a command: linearPatterns, a list of ninety pattern/case pairs whose first-pass times add up to twice
			// piPatternCostTotal and whose patterns each take about a quarter of the floor, so the check judges none of
			// them. The sum is the only bound such a list can fail, and its own slowest pattern is far from it.
			name:     "a list of linear patterns that is over the total alone",
			patterns: linearPatterns,
			growth:   nil,
			total:    1,
			judged:   0,
		},
		{
			// An exception with a ceiling far above today's cost: the quadratic pattern is exempt from the growth check and
			// its first-pass 32 KiB time (about 370 to 410 ms, and the 498 ms the reviewer measured at load 4.5) is far
			// under the 10000 ms ceiling, so the row has to come back with no violation at all and no pair judged. The
			// ceiling is the row's own and not a list's: piPatternCostTotal bounds the real lists and does not apply to
			// rows, and a ceiling only twice the pattern's cost would fail this row on a slower or loaded machine, which
			// is not what the row is about. A check that reports the growth anyway exempts nothing, and one that reports
			// the exemption as over a ceiling it is under fails a list it has to leave alone (issue #866).
			name:       "a quadratic pattern exempt under its ceiling",
			patterns:   []string{"'*z"},
			exceptions: map[string]float64{"'*z": 10000},
			growth:     nil,
			exception:  nil,
			total:      0,
			judged:     0,
		},
		{
			// The exception's own bound, the one a 15 to 20 times regression of the quadratic pattern would pass under
			// the case total alone (about 850 ms at 32 KiB): the same quadratic pattern, exempt with a ceiling of 100 ms,
			// is measured best-of-piPatternCostRounds at both lengths and reported as one exception violation, never as a
			// growth one. The ceiling is what keeps the exemption an exemption and not a hole in the check (issue #866,
			// the review's finding 1).
			name:       "a quadratic pattern exempt over its ceiling",
			patterns:   []string{"'*z"},
			exceptions: map[string]float64{"'*z": 100},
			growth:     nil,
			exception:  []string{"'*z"},
			total:      0,
			judged:     0,
		},
		{
			// The exemption is the pattern's exact source and nothing looser: a ceiling keyed by "'*z " (a trailing
			// space) is no key of the pattern "'*z", so the pattern is judged as any other and its growth is the usual
			// growth violation. A check that trims or prefixes the key would exempt a pattern the list does not name
			// (issue #866, the review's finding 4).
			name:       "a quadratic pattern whose exemption is another source",
			patterns:   []string{"'*z"},
			exceptions: map[string]float64{"'*z ": 1000},
			growth:     []string{"'*z"},
			exception:  nil,
			total:      0,
			judged:     1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			check := piQuadraticPatterns(t, nodePath, tc.patterns, tc.exceptions, cases)

			// node answers a time for every pair the check measures, so a run that measured nothing cannot look like a
			// list with nothing to report: the count is what tells the two apart (issue #866, the review's finding 3).
			if want := len(tc.patterns) * len(cases); check.measured != want {
				t.Errorf("the check measured %d pattern/case pairs, and it has to measure %d, every one of the row's %d patterns over the one case: a check that measured fewer answers its rows with no violation to report, which is exactly how it would pass a quadratic pattern it never timed (issue #866)",
					check.measured, want, len(tc.patterns))
			}

			var growth []string

			var exceptions []string

			totals := 0

			for _, violation := range check.violations {
				if violation.caseName != cases[0].name {
					t.Errorf("the check reports a violation of the case %q, which is no case it was given: the case's name is what says which of the cost test's commands a slow pattern stands in the way of, and a violation under another name points the maintainer at the wrong row (issue #866)",
						violation.caseName)

					continue
				}

				switch violation.kind {
				case piPatternGrowthKind:
					if !slices.Contains(tc.patterns, violation.pattern) {
						t.Errorf("the check reports the pattern %q, which is no pattern of this row: a growth violation names a pattern of the list it measured, and one of another row's leaves the maintainer to look for a pattern that is not there (issue #866)",
							violation.pattern)

						continue
					}

					// The two times are the measurement the verdict rests on: the case's command cut at 8 KiB
					// (piPatternCostShortLength) and all of it, node's best of several runs. A violation with no time, or
					// with the longer command the faster of the two, is a measurement taken the wrong way round, and its
					// verdict says nothing about a quadratic pattern.
					if violation.short <= 0 || violation.long <= 0 {
						t.Errorf("the check reports the pattern %q with %v ms over the command cut at 8 KiB and %v ms over all 32 KiB: both times are node's, so both are positive, and a report that carries none of the measurement cannot be checked against the growth the check is about (issue #866)",
							violation.pattern, violation.short, violation.long)

						continue
					}

					if violation.long <= violation.short {
						t.Errorf("the check reports the pattern %q with %v ms over the command cut at 8 KiB and %v ms over all 32 KiB, which is no growth: the command at 32 KiB is the one at 8 KiB repeated four times, so a pattern of any cost takes longer over it, and the two times the wrong way round are the measurement's own bug (issue #866)",
							violation.pattern, violation.short, violation.long)

						continue
					}

					growth = append(growth, violation.pattern)

				case piPatternExceptionKind:
					if !slices.Contains(tc.patterns, violation.pattern) {
						t.Errorf("the check reports the pattern %q as over its exemption's ceiling, and it is no pattern of this row: an exception violation names a pattern of the list it measured, and one of another row's leaves the maintainer to look for a pattern that is not there (issue #866)",
							violation.pattern)

						continue
					}

					ceiling, exempt := tc.exceptions[violation.pattern]
					if !exempt {
						t.Errorf("the check reports the pattern %q as over its exemption's ceiling, and this row exempts no such pattern: an exempt pair is never a growth violation, so one that comes back as an exception violation instead is a growth the report no longer names (issue #866)",
							violation.pattern)

						continue
					}

					// The two times are the measurement the verdict rests on, node's best of several runs over the command cut
					// at piPatternCostShortLength and over all of it: an exception over its ceiling carries both, so the
					// maintainer sees the growth the exception's bound caught (issue #866).
					if violation.short <= 0 || violation.long <= 0 {
						t.Errorf("the check reports the exempt pattern %q with %v ms over the command cut at 8 KiB and %v ms over all 32 KiB: both times are node's, so both are positive, and a report that carries none of the measurement cannot be checked against the ceiling the exemption holds the pattern to (issue #866)",
							violation.pattern, violation.short, violation.long)

						continue
					}

					if violation.long <= violation.short {
						t.Errorf("the check reports the exempt pattern %q with %v ms over the command cut at 8 KiB and %v ms over all 32 KiB, which is no growth: the command at 32 KiB is the one at 8 KiB repeated four times, so a pattern of any cost takes longer over it, and the two times the wrong way round are the measurement's own bug (issue #866)",
							violation.pattern, violation.short, violation.long)

						continue
					}

					if violation.long <= ceiling {
						t.Errorf("the check reports the exempt pattern %q with %v ms over the whole command, and its ceiling is %.0f ms: an exception holds a pattern under its own ceiling, so a report of a time under it is a bound the check does not hold, and the cost test would fail a pattern the exemption leaves alone (issue #866)",
							violation.pattern, violation.long, ceiling)

						continue
					}

					exceptions = append(exceptions, violation.pattern)

				case piPatternTotalKind:
					totals++

					// A total violation is about the list and not about one of its patterns: it carries the whole list's time
					// and an empty pattern, since naming the slow one here would point the maintainer at a pattern that is
					// linear on its own (issue #866).
					if violation.pattern != "" {
						t.Errorf("the check reports a total violation naming the pattern %q: the whole list is over the total and not that one pattern, and a total violation's times measure the list, so the pattern it carries is a name the maintainer has nothing to look at (issue #866)",
							violation.pattern)
					}

					if violation.short != 0 {
						t.Errorf("the check reports a total violation with %v ms over the command cut at 8 KiB: the total bound is over the case's whole command alone, so short is 0 there, and a time in it is a growth measurement in the wrong report (issue #866)",
							violation.short)
					}

					if violation.long <= piPatternCostTotal {
						t.Errorf("the check reports a total violation for %v ms over the case's whole command, and the whole list is held under %.0f ms: a total violation under the bound is a bound the check does not hold, and the cost test would pass a list that is over it (issue #866)",
							violation.long, piPatternCostTotal)
					}

				default:
					t.Errorf("the check answers the kind %q for a violation of the case %q: a violation is a growth one (%q), an exception one (%q) or a total one (%q), and the cost test tells the three apart by their kind alone (issue #866)",
						violation.kind, violation.caseName, piPatternGrowthKind, piPatternExceptionKind, piPatternTotalKind)
				}
			}

			if len(growth) != len(tc.growth) {
				t.Errorf("the check reports %d growth violations over the case %q, and %d of the row's %d patterns grow with the square of the command's length: the quadratic ones are %v and it answered %v. What the check answers has to be the growth of each pattern and nothing else (issue #866)",
					len(growth), cases[0].name, len(tc.growth), len(tc.patterns), tc.growth, growth)
			}

			for _, pattern := range tc.patterns {
				if got, want := slices.Contains(growth, pattern), slices.Contains(tc.growth, pattern); got != want {
					t.Errorf("the check answers %t for the pattern %q, and it has to be %t: the check exists for a pattern whose cost grows with the square of the command's length, and a check that reads a linear pattern as quadratic fails the lists under load again, with no pattern changed (issue #866)",
						got, pattern, want)
				}
			}

			if len(exceptions) != len(tc.exception) {
				t.Errorf("the check reports %d exception violations over the case %q, and %d of the row's exempt patterns are over the ceiling their exemption holds them to: the exempt ones are %v and it answered %v. An exception is a pattern exempt from the growth check alone, and a pattern over its ceiling has to come back as this violation and not as a growth one (issue #866, the review's finding 1)",
					len(exceptions), cases[0].name, len(tc.exception), tc.exception, exceptions)
			}

			for _, pattern := range tc.patterns {
				if got, want := slices.Contains(exceptions, pattern), slices.Contains(tc.exception, pattern); got != want {
					t.Errorf("the check answers %t for the exempt pattern %q over its ceiling, and it has to be %t: the exemption's ceiling is the only bound such a pattern has, and a regression it does not report is one the case total alone (%.0f ms) would let through (issue #866)",
						got, pattern, want, piPatternCostTotal)
				}
			}

			if totals != tc.total {
				t.Errorf("the check reports %d total violations over the case %q, and the row expects %d: the extension runs every pattern of both lists before it decides on a command, so the whole list's time over the command is its own bound, and a list that is linear and slow together has to fail it (issue #866, the review's finding 1)",
					totals, cases[0].name, tc.total)
			}

			// judged is the other half of the answer: a pair above piPatternCostFloor is one the check re-measured and read
			// the ratio of, the exceptions aside, and a pair below it is never judged. The row that pins an expensive linear
			// pattern fails here once its pattern slips under the floor (issue #866, the review's finding 2).
			if check.judged != tc.judged {
				t.Errorf("the check judged %d of the row's %d pattern/case pairs, and it has to judge %d, the ones whose first 32 KiB time is above %.0f ms, the exceptions aside: a pair it does not judge is a pair whose growth it never read, and a pair it judges below the floor is one the noise of a few milliseconds decides (issue #866)",
					check.judged, len(tc.patterns), tc.judged, piPatternCostFloor)
			}
		})
	}
}

// TestPiPatternCostExceptionsAreInTheList pins piPatternCostExceptions' entries and its length: an exception is a
// pattern of .pi/deny-env-printing.json character for character, so one the file no longer holds exempts nothing and
// hides whatever pattern replaced it, and a fixed pattern would keep an exemption for a growth it does not have (issue
// #866, the review's finding 4). Every entry's ceiling is a time the whole list already has to stay under: a ceiling of
// zero exempts nothing above it, and one above piPatternCostTotal is looser than the bound the case already holds, so
// neither is a bound. The list is one entry long on purpose: widening the escape hatch past the one pattern that is
// quadratic today is a decision to record (ADR 0044, issue #866), and the length here is what makes widening it fail a
// test rather than pass silently (the review's finding N4).
func TestPiPatternCostExceptionsAreInTheList(t *testing.T) {
	t.Parallel()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	patterns := slices.Concat(list.Patterns, list.ReviewerPatterns)

	for exception, ceiling := range piPatternCostExceptions {
		if !slices.Contains(patterns, exception) {
			t.Errorf("piPatternCostExceptions holds %q, and %s holds no such pattern in its patterns or reviewerPatterns: the exemption is the pattern's exact source, so an entry the file does not hold any more exempts nothing and hides the pattern that replaced it, and a pattern that is fixed has to leave the list (issue #866)",
				exception, piEnvDenyListPath)
		}

		if ceiling <= 0 || ceiling > piPatternCostTotal {
			t.Errorf("piPatternCostExceptions holds %q with a ceiling of %v ms, and a ceiling is a time above 0 and at most piPatternCostTotal's %.0f ms: a ceiling of 0 leaves no exempt pattern under it, and one over the total is looser than the bound the pattern's case already holds, so neither bounds the pattern the exemption leaves out of the growth check (issue #866, the review's finding 1)",
				exception, ceiling, piPatternCostTotal)
		}
	}

	// The length is the decision this test records, in both directions: a second exception has to be argued for in
	// ADR 0044 and issue #866 first, and the maintainer sees that decision here rather than as a pattern that quietly
	// left the check; removing the only one is the same decision, and a follow-up that makes the pattern linear does
	// exactly that, updating this pin and ADR 0044's amendment together.
	if len(piPatternCostExceptions) != 1 {
		t.Errorf("piPatternCostExceptions holds %d exceptions, and it has to hold 1, the gh auth status token pattern: every entry is a quadratic pattern the growth check no longer reports, so adding a second one and removing this one are both decisions to record in ADR 0044 and issue #866, not lines to add or drop - a follow-up that makes the pattern linear removes the entry and updates this pin and ADR 0044's amendment together (the review's finding N4)",
			len(piPatternCostExceptions))
	}
}

// The kinds of the check's verdict (issue #866): a growth violation is about one pattern of a case, an exception one
// about a pattern of piPatternCostExceptions over the ceiling its exemption holds it to, and a total one about the
// case's whole list.
const (
	piPatternGrowthKind    = "growth"
	piPatternExceptionKind = "exception"
	piPatternTotalKind     = "total"
)

// piPatternViolation is one verdict of the cost check over one case: a pair of the case and a pattern whose cost grows
// with the square of the case's command length (piPatternGrowthKind), an exempt pair whose best 32 KiB time is over the
// ceiling its exemption holds it to (piPatternExceptionKind), or the whole list's time over that command
// (piPatternTotalKind), with what the check measured, node's best of several runs in milliseconds of the process's CPU
// time, which is what keeps a loaded machine from reading a linear pattern as a quadratic one.
type piPatternViolation struct {
	kind     string // piPatternGrowthKind, piPatternExceptionKind, or piPatternTotalKind for the whole list's time on one case
	caseName string
	pattern  string  // a growth or exception violation's pattern; empty for a total one, which is about the whole list
	short    float64 // growth and exception: best-of-N CPU ms over the command cut at piPatternCostShortLength (8 KiB); total: 0
	long     float64 // growth: best-of-N CPU ms over the whole command (32 KiB); exception: the same, to be read against its ceiling; total: the same for the whole list
}

// piPatternCheck is what piQuadraticPatterns measured and answered, and the count of what it measured beside the
// violations it found: a check that measured nothing has no violation to report, and without the count its silence
// would read as a list with nothing wrong (issue #866, the review's finding 3).
type piPatternCheck struct {
	violations []piPatternViolation
	// measured is the count of pattern/case pairs node timed in its first pass, as node counted them: every pair when
	// the script is right, and fewer when it skips some.
	measured int
	// judged is the count of pairs above piPatternCostFloor that node re-measured best-of-N and read the ratio of,
	// the exceptions aside.
	judged int
}

// piCostCase is one command of the cost check: the command, and its name for the subtest and for the violations
// piQuadraticPatterns reports over it.
type piCostCase struct {
	name    string
	command string
}

// The numbers of the check (issue #866). Every time is node's CPU time for the match (process.cpuUsage), not the wall
// clock: a loaded machine hands the process the CPU less often, which stretched the wall clock of the same match
// from 400 ms to over 1.6 s on the VM with twelve matches running on its three CPUs, while the CPU time stayed within
// 1.5 times of its unloaded value. What load still adds to the CPU time (shared caches, a busy core) only ever adds,
// so the best of several runs is the closest a loaded machine gets to the pattern's own cost.
const (
	// piPatternCostShortLength is the length the command is cut at for the shorter of the two measurements: a quarter
	// of the bound, so a linear pattern grows about fourfold to the bound and a quadratic one about sixteenfold. Half
	// the bound (2 against 4) was tried first and was too close: under that load the best-of-five ratio of the
	// check's own quadratic row fell to 2.8 in one run of twelve, under any threshold that also passes the linear
	// row.
	piPatternCostShortLength = piMaxCommandLength / 4

	// piPatternCostFloor is the 32 KiB time, in milliseconds, under which a pair is never a growth violation: the
	// check's guarantee is a pattern that is quadratic AND above the floor at the bound. A pattern that takes less
	// than that stalls no call on its own whatever its growth (the sum is piPatternCostTotal's), and below it a few
	// milliseconds of noise are a large part of the time, so the ratio of two such times says little. The quadratic
	// patterns issue #777 found took hundreds of milliseconds to seconds each at the bound, and the check's own
	// quadratic row about 370 to 400 ms, all above it. One pattern of today's list does grow with the square of the
	// length, the gh auth status token pattern over "gh auth status repeated": at about 40 to 54 ms over the bound it
	// stays under half the floor today, and it is a named exception to the growth check so that a slower runner
	// lifting it over the floor fails nothing (piPatternCostExceptions, below).
	piPatternCostFloor = 100.0

	// piPatternCostRatio is the growth from piPatternCostShortLength to 32 KiB above which a pair is quadratic: a
	// linear pattern grows fourfold, a quadratic one sixteenfold, and 8 is their geometric middle. Measured on the VM
	// with twelve matches on three CPUs, best of five: the check's own linear row 3.8 to 5.1, its quadratic row 11.8
	// to 16.2, so each side keeps a margin of more than 1.4 times.
	piPatternCostRatio = 8.0

	// piPatternCostTotal is the CPU time, in milliseconds, the whole list may take over one case's command at the
	// bound: the longest an agent's call may wait on the refusal for one command, since the extension runs every
	// pattern of both lists before it allows a command (the review's finding 1). It is the bound the cost test held
	// the sum of both lists at before issue #866, now in CPU time. Today's slowest whole list is about 140 ms, over
	// "git repeated", so the bound leaves about seven times that. A single pattern over it trips it too. Like the
	// floor it is a filter first: a case whose first-pass sum is over it is measured again, the whole list up to
	// piPatternCostTotalRounds times, and fails only when the best of those runs is still over it, so the load that
	// took one wall-clock run of a linear list to 1090 to 1325 ms does not reach it.
	piPatternCostTotal = 1000.0

	// piPatternCostRounds is how many times a pair above the floor, or an exempt pair above its ceiling, is measured
	// at both lengths, alternating, before its ratio or its ceiling is read: load only adds time, so the best of five
	// runs is close to the pattern's own cost whichever run the load hit, and the extra runs stay with the few pairs
	// above the floor (about two seconds for a quadratic pattern). Today's list rarely has any: the git prefix pattern
	// at about 80 ms over "git repeated" can cross the floor under load, and is then measured again and judged linear,
	// which costs a second and fails nothing.
	piPatternCostRounds = 5

	// piPatternCostTotalRounds is how many times, at most, a case whose first-pass sum is over piPatternCostTotal is
	// measured whole, and the case fails only when every one of those runs is over the bound (one run under it stops
	// the rounds). It is fewer than piPatternCostRounds because each round is a whole list, not one pair: the bound
	// sits about seven times above today's slowest list (140 ms), so what can lift a sound list over it is load, which
	// three runs on a loaded machine still see through, and the check's own total row pays for every round (the
	// review's S1). Three rather than two keeps a second chance after a run the load hit twice.
	piPatternCostTotalRounds = 3
)

// piPatternCostExceptions are the patterns of .pi/deny-env-printing.json that grow with the square of a command's length
// today and are exempt from the growth check alone: still measured, still counted in their case's total, they are not
// reported as a growth violation and their pair is not judged. Each one carries its own ceiling, the best 32 KiB CPU
// time in milliseconds it has to stay under: a pattern over it is re-measured best-of-piPatternCostRounds at both lengths
// and reported as piPatternExceptionKind's violation, since without a bound of its own an exemption leaves a 15 to 20
// times regression of the pattern to the case total alone (issue #866, the review's finding 1).
//
// One pattern is on the list: the `gh auth status` token pattern of that file, whose runs of quotes, backslashes
// and whitespace before `auth` backtrack over the cost test's own case of "gh auth status " repeated. Measured on
// 2026-12-04, best of five: 39.8 ms over that case's whole command against 2.6 ms over the same command cut at 8 KiB, a
// ratio of 15.3 (15 to 16 over several runs), and 36.8 to 53.6 ms on a single pass - so against a floor of 100 ms it is
// no violation today and no row of the cost test fails on it. ADR 0044's ninth round recorded the same growth by hand:
// 4, 13, 52 and 201 ms at 8, 16, 32 and 64 KB (issue #815). It is on this list because a slower runner pushes those 40
// ms over the floor, and then the ratio the check reads there fails the cost test with no pattern changed. It still
// counts in its case's total, where its 40 ms are far from piPatternCostTotal. Its 250 ms ceiling is about five times
// its 32 KiB time today (about 40 to 54 ms), so a slower runner stays well under it, while a regression of the accepted
// quadratic pattern is caught at a quarter of the case total instead of only once it alone fills that total (the
// audit's L1). A follow-up issue makes the pattern linear and removes this entry; TestPiPatternCostExceptionsAreInTheList fails
// once it is no pattern of the file, or once a second exception joins it without the decision being recorded (ADR 0044,
// issue #866).
var piPatternCostExceptions = map[string]float64{
	`\bgh['"\\]*[ \t]+auth[ \t]+(token|status[^\n;&|]*[ \t](-[A-Za-z]*t[A-Za-z]*|--show-token))`: 250,
}

// piQuadraticPatterns measures every pattern over every case's command and returns the violations it found with the
// count of what it measured: one growth violation for a pair whose best 32 KiB time is over piPatternCostFloor and grew
// more than piPatternCostRatio from the command cut at piPatternCostShortLength, one exception violation for a pattern of
// exceptions whose best 32 KiB time is over the ceiling its entry holds it to, and one total violation for a case whose
// whole list took more than piPatternCostTotal on its best run at the bound. A pattern of exceptions is exempt from the
// growth check and from being judged, and is held by its ceiling alone.
//
// One node process times every pattern over each case's whole 32 KiB command, in the process's CPU time around the
// match alone, compiling the patterns as the extension does (`new RegExp`). A pair whose time is above
// piPatternCostFloor is suspicious, and is measured piPatternCostRounds times at both lengths, the command cut at
// piPatternCostShortLength and whole; it is reported, with its best times, when the best 32 KiB time is still above the
// floor and the ratio of the two best times is above piPatternCostRatio (issue #866). The ratio is never read from a
// single run: a short run the load slowed would make a quadratic pair look linear and skip it. A pattern of exceptions
// is timed in the first pass and never re-measured or judged, and one whose first-pass 32 KiB time is over its ceiling
// is measured piPatternCostRounds times at both lengths and reported when its best 32 KiB time is still over the
// ceiling: fail-safe like the floor, so one loaded first pass does not exempt a pattern no longer under its bound.
//
// The first pass's times of a case add up to its total. A case whose total is over piPatternCostTotal is measured
// again, the whole list up to piPatternCostTotalRounds times, and reported when the best of those runs is still over it: the sum
// the cost test held before issue #866 stays held, on the best run rather than on a loaded one, and a case under the
// bound costs no run more.
//
// node counts the pairs of its first pass and the pairs it judged itself, so a script that skips pairs answers a count
// the callers see (the review's finding 3). It names the pair it is on, on stderr, before each measurement, so a
// quadratic pattern that runs into the process's timeout - the stall the check exists for - is named in the failure.
func piQuadraticPatterns(t *testing.T, nodePath string, patterns []string, exceptions map[string]float64, cases []piCostCase) piPatternCheck {
	t.Helper()

	commands := make([]string, 0, len(cases))
	for _, tc := range cases {
		commands = append(commands, tc.command)
	}

	// The exemption is the pattern's exact source: a key of exceptions exempts its pattern and no other, and the
	// ceiling beside it is the bound the exemption holds the pattern to.
	exempt := make([]bool, 0, len(patterns))
	ceilings := make([]float64, 0, len(patterns))

	for _, pattern := range patterns {
		ceiling, isExempt := exceptions[pattern]
		exempt = append(exempt, isExempt)
		ceilings = append(ceilings, ceiling)
	}

	doc, err := json.Marshal(struct {
		Patterns []string  `json:"patterns"`
		Exempt   []bool    `json:"exempt"`
		Ceilings []float64 `json:"ceilings"`
		Commands []string  `json:"commands"`
		Short    int       `json:"short"`
		Floor    float64   `json:"floor"`
		Ratio    float64   `json:"ratio"`
		Total    float64   `json:"total"`
		Rounds   int       `json:"rounds"`
		// TotalRounds is piPatternCostTotalRounds, the whole list's own count of re-measurements.
		TotalRounds int `json:"totalRounds"`
	}{
		Patterns:    patterns,
		Exempt:      exempt,
		Ceilings:    ceilings,
		Commands:    commands,
		Short:       piPatternCostShortLength,
		Floor:       piPatternCostFloor,
		Ratio:       piPatternCostRatio,
		Total:       piPatternCostTotal,
		Rounds:      piPatternCostRounds,
		TotalRounds: piPatternCostTotalRounds,
	})
	if err != nil {
		t.Fatalf("encode the patterns and the commands: %v", err)
	}

	docPath := filepath.Join(t.TempDir(), "cost.json")

	if err := os.WriteFile(docPath, doc, 0o600); err != nil {
		t.Fatalf("write %s: %v", docPath, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, nodePath, "--input-type=module", "-e", piQuadraticPatternsScript, docPath)
	cmd.Dir = repositoryRoot(t)
	cmd.Env = []string{"PATH=" + filepath.Dir(nodePath) + ":/usr/bin:/bin", "TMPDIR=" + t.TempDir()}

	// stdout carries the answer alone; stderr carries node's progress and its errors, kept out of the JSON and shown
	// with every failure.
	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	started := time.Now()

	out, err := cmd.Output()
	if ctx.Err() != nil {
		t.Fatalf("node did not finish the matches before the timeout, which is the stall the cases exist for: %v; %s",
			ctx.Err(), piNodeWasAt(stderr.String(), patterns, cases))
	}

	if err != nil {
		t.Fatalf("node could not compile the patterns or could not run them: %v; %s", err, piNodeWasAt(stderr.String(), patterns, cases))
	}

	t.Logf("node measured %d patterns over %d commands in %s", len(patterns), len(cases), time.Since(started).Round(time.Millisecond))
	var answer struct {
		Measured   int `json:"measured"`
		Judged     int `json:"judged"`
		Violations []struct {
			Kind    string  `json:"kind"`
			Case    int     `json:"case"`
			Pattern int     `json:"pattern"`
			Short   float64 `json:"short"`
			Long    float64 `json:"long"`
		} `json:"violations"`
	}

	if err := json.Unmarshal(out, &answer); err != nil {
		t.Fatalf("node answered %q, which is no JSON object of counts and violations: %v; %s", out, err, piNodeWasAt(stderr.String(), patterns, cases))
	}

	violations := make([]piPatternViolation, 0, len(answer.Violations))

	for _, v := range answer.Violations {
		if v.Case < 0 || v.Case >= len(cases) {
			t.Fatalf("node answered a violation of case %d, which is none of the %d cases it was given: %q", v.Case, len(cases), out)
		}

		violation := piPatternViolation{kind: v.Kind, caseName: cases[v.Case].name, short: v.Short, long: v.Long}

		// A growth or exception violation names its pattern by index; a total one names none (-1), and an unknown kind
		// is passed on as it is, for the callers to refuse by its kind.
		if v.Kind == piPatternGrowthKind || v.Kind == piPatternExceptionKind {
			if v.Pattern < 0 || v.Pattern >= len(patterns) {
				t.Fatalf("node answered a growth or exception violation of pattern %d, which is none of the %d patterns it was given: %q", v.Pattern, len(patterns), out)
			}

			violation.pattern = patterns[v.Pattern]
		}

		violations = append(violations, violation)
	}

	return piPatternCheck{violations: violations, measured: answer.Measured, judged: answer.Judged}
}

// piNodeWasAt reads node's stderr after a failed run of piQuadraticPatternsScript: its last progress line names the
// case and the pattern it was measuring, which is the pattern that stalled when the run hit the timeout, and its last
// lines carry node's own error when it failed otherwise.
func piNodeWasAt(stderr string, patterns []string, cases []piCostCase) string {
	lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n")

	if strings.TrimSpace(stderr) == "" {
		return "node printed nothing on stderr"
	}

	where := "node printed no progress line"

	for _, line := range slices.Backward(lines) {
		var c, p int

		var stage string

		// A line of the pattern form is read as that form alone: one whose indexes are out of range is no progress
		// line, and is never read again as the list form below (the review's N2).
		if strings.Contains(line, " pattern ") {
			if n, _ := fmt.Sscanf(line, "case %d pattern %d %s", &c, &p, &stage); n == 3 && c >= 0 && c < len(cases) && p >= 0 && p < len(patterns) {
				where = fmt.Sprintf("node was last measuring the pattern %q over the case %q (%s)", patterns[p], cases[c].name, stage)

				break
			}

			continue
		}

		// The list form only on a strict match: the whole line is "case <c> list" and nothing else.
		if n, _ := fmt.Sscanf(line, "case %d list", &c); n == 1 && line == fmt.Sprintf("case %d list", c) && c >= 0 && c < len(cases) {
			where = fmt.Sprintf("node was last measuring the whole list over the case %q (best of up to %d)", cases[c].name, piPatternCostTotalRounds)

			break
		}
	}

	// Enough lines for node's own error: the message, its stack through the script, and node's version line.
	const tail = 12

	return fmt.Sprintf("%s; node's last lines on stderr:\n%s", where, strings.Join(lines[max(0, len(lines)-tail):], "\n"))
}

// piQuadraticPatternsScript is piQuadraticPatterns' measurement in node. Each pattern runs once over an empty string
// first, so no first match pays for the compilation of the pattern rather than for the command. Then, per case: every
// pattern over the whole command (the first pass, counted in measured and added to the case's sum); a pair above the
// floor and not exempt measured best-of-rounds over the command cut short and whole, alternating (counted in judged),
// and a growth violation when its best times are one; an exempt pair over its ceiling measured the same way (never
// counted in judged) and an exception violation when its best 32 KiB time is still over the ceiling; and, when the
// first pass's sum is over the total, the whole list measured best-of-totalRounds and a total violation when that best
// is still over it. Before each measurement it writes "case <c> pattern <p> <stage>" or "case <c> list" to stderr,
// which piNodeWasAt reads.
const piQuadraticPatternsScript = `
const { readFileSync } = await import("node:fs");

const doc = JSON.parse(readFileSync(process.argv[1], "utf8"));
const patterns = doc.patterns.map((pattern) => new RegExp(pattern));

for (const pattern of patterns) {
	pattern.test("");
}

const time = (pattern, subject) => {
	const started = process.cpuUsage();
	pattern.test(subject);
	const used = process.cpuUsage(started);
	return (used.user + used.system) / 1e3;
};

// The best times of a pair over the command cut short and whole, measured alternating so load hits both alike.
const best = (pattern, cut, command) => {
	let bestCut = Infinity;
	let bestCommand = Infinity;
	for (let round = 0; round < doc.rounds; round++) {
		bestCut = Math.min(bestCut, time(pattern, cut));
		bestCommand = Math.min(bestCommand, time(pattern, command));
	}
	return [bestCut, bestCommand];
};

const progress = (line) => process.stderr.write(line + "\n");

let measured = 0;
let judged = 0;
const violations = [];

doc.commands.forEach((command, c) => {
	const cut = command.slice(0, doc.short);
	let sum = 0;

	patterns.forEach((pattern, p) => {
		progress("case " + c + " pattern " + p + " first");
		const first = time(pattern, command);
		measured++;
		sum += first;
		if (doc.exempt[p]) {
			// An exempt pair is never judged and never a growth violation: its ceiling is its one bound, read on the
			// best of the rounds so one loaded first pass does not fail it.
			if (first <= doc.ceilings[p]) {
				return;
			}
			progress("case " + c + " pattern " + p + " exception");
			const [bestCut, bestCommand] = best(pattern, cut, command);
			if (bestCommand > doc.ceilings[p]) {
				violations.push({ kind: "exception", case: c, pattern: p, short: bestCut, long: bestCommand });
			}
			return;
		}
		if (first <= doc.floor) {
			return;
		}

		judged++;
		progress("case " + c + " pattern " + p + " growth");
		const [bestCut, bestCommand] = best(pattern, cut, command);
		if (bestCommand > doc.floor && bestCommand / bestCut > doc.ratio) {
			violations.push({ kind: "growth", case: c, pattern: p, short: bestCut, long: bestCommand });
		}
	});

	if (sum <= doc.total) {
		return;
	}

	progress("case " + c + " list");
	// One run under the total is a best under it, so the rounds stop there.
	let bestList = Infinity;
	for (let round = 0; round < doc.totalRounds && bestList > doc.total; round++) {
		let total = 0;
		for (const pattern of patterns) {
			total += time(pattern, command);
		}
		bestList = Math.min(bestList, total);
	}
	if (bestList > doc.total) {
		violations.push({ kind: "total", case: c, pattern: -1, short: 0, long: bestList });
	}
});

process.stdout.write(JSON.stringify({ measured, judged, violations }));
`

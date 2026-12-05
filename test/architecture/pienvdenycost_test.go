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
// pattern of the list at issue #866 that was quadratic - the gh auth status token pattern, which sat under the floor -
// was a named exception to the growth check until issue #880 bounded its run at 512 characters and made it linear (issue
// #866, the review's findings 1, 3 and 4; piPatternCostExceptions). The tests below pin that verdict on
// patterns written for the purpose: the pattern of a quadratic scan is a growth violation, the patterns that stay
// linear over the same command are not, the expensive one included, which load has to leave alone, and a list of linear
// patterns whose times are each under the total and together over it is one total violation.
//
// The floor, the total and the exceptions' ceilings are in reference units, the CPU time of a fixed linear match node
// measures beside the patterns (piPatternCostReference), not in milliseconds: GitHub's hosted runner took 4 to 15 times
// the VM's CPU time for the same matches, enough to lift a linear pattern over a floor in milliseconds and a single
// pattern over a total in milliseconds on every run, while every ratio held (CI run 47364828531, issue #866).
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

	// The total row's list: sixty linear patterns that each scan four hundred quotes, measured on 2026-12-04 at about
	// 24 ms over the 32 KiB command (best of five, a ratio of 4.1 from the command cut at 8 KiB). Each one has the shape
	// of piPatternCostReference, so it is about one reference unit on any machine, a quarter of piPatternCostFloor: the
	// check judges none of them, and together they take about 60 units, one and a half times piPatternCostTotal (40).
	// That is what makes them the row for the bound on the list: no pattern of it is expensive enough to be a growth
	// violation, and the whole list over the bound is the one verdict it can get. It is also the package's most
	// expensive row: a first pass of about 1.3 s, then the whole list again until piPatternCostTotalRounds (3) runs, since
	// every run stays over the bound, so node measures the list three times, with the reference a ninth on top: 5.5 to
	// 6 s of node on the VM (measured 2026-12-04; 40 s under --regexp-interpret-all), the review's S1 and F4. Ninety
	// patterns were this row until the units landed: on GitHub's runner it took 3m52s of node, most of the package's
	// share of go test's ten-minute timeout, and 60 units hold the same verdict with about two thirds of the time (CI
	// run 47364828531, issue #866). The margin on CI: at the 27 times the VM's wall clock this row and the cost test saw
	// there, the package needs about 375 s of go test's default 600 s and this row about 155 s, against node's own
	// timeout of the test's deadline less piPatternCostNodeHeadroom, so a stall is named by piNodeWasAt and not by go
	// test's panic; the CI time of this head is to be read after the push.
	linearPatterns := make([]string, 60)
	for i := range linearPatterns {
		linearPatterns[i] = fmt.Sprintf(`(?:'){400}%c`, 'a'+rune(i%26))
	}

	tests := []struct {
		name string
		// patterns is the list the row hands the check, as both of the extension's lists arrive there.
		patterns []string
		// exceptions is the row's own exemption table, a pattern's exact source to the ceiling in reference units its best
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
		// whose first 32 KiB time is above piPatternCostFloor and whose best one still is, the exceptions aside.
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
			// of 5.3 to 5.7, about ten reference units, so it sits two and a half times above the floor (4 units) with its
			// ratio still well under 8; in units it stays there on a slower runner, where its milliseconds did not. Two thousand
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
			// allows a command: linearPatterns, a list of sixty pattern/case pairs whose first-pass times add up to one and a
			// half times piPatternCostTotal and whose patterns each take about a quarter of the floor, so the check judges none of
			// them. The sum is the only bound such a list can fail, and its own slowest pattern is far from it.
			name:     "a list of linear patterns that is over the total alone",
			patterns: linearPatterns,
			growth:   nil,
			total:    1,
			judged:   0,
		},
		{
			// An exception with a ceiling far above today's cost: the quadratic pattern is exempt from the growth check and
			// its first-pass 32 KiB time (about 370 to 410 ms, and the 498 ms the reviewer measured at load 4.5, about 15
			// to 16 reference units) is far under the ceiling of 400 units (the 10000 ms of this row before the units,
			// on the VM), so the row has to come back with no violation at all and no pair judged. The
			// ceiling is the row's own and not a list's: piPatternCostTotal bounds the real lists and does not apply to
			// rows, and a ceiling only twice the pattern's cost would fail this row on a slower or loaded machine, which
			// is not what the row is about. A check that reports the growth anyway exempts nothing, and one that reports
			// the exemption as over a ceiling it is under fails a list it has to leave alone (issue #866).
			name:       "a quadratic pattern exempt under its ceiling",
			patterns:   []string{"'*z"},
			exceptions: map[string]float64{"'*z": 400},
			growth:     nil,
			exception:  nil,
			total:      0,
			judged:     0,
		},
		{
			// The exception's own bound, the one a 15 to 20 times regression of the quadratic pattern would pass under
			// the case total alone (about 850 ms at 32 KiB): the same quadratic pattern, about 15 to 16 reference units,
			// exempt with a ceiling of 4 units (the 100 ms of this row before the units, on the VM), is measured best-of-piPatternCostRounds at both lengths and reported as one exception violation, never as a
			// growth one. The ceiling is what keeps the exemption an exemption and not a hole in the check (issue #866,
			// the review's finding 1).
			name:       "a quadratic pattern exempt over its ceiling",
			patterns:   []string{"'*z"},
			exceptions: map[string]float64{"'*z": 4},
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
			exceptions: map[string]float64{"'*z ": 40},
			growth:     []string{"'*z"},
			exception:  nil,
			total:      0,
			judged:     1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			check := piQuadraticPatterns(t, nodePath, tc.patterns, tc.exceptions, cases, piPatternCostFloor)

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
						t.Errorf("the check reports the pattern %q with %v reference units over the command cut at 8 KiB and %v over all 32 KiB: both times are node's, so both are positive, and a report that carries none of the measurement cannot be checked against the growth the check is about (issue #866)",
							violation.pattern, violation.short, violation.long)

						continue
					}

					if violation.long <= violation.short {
						t.Errorf("the check reports the pattern %q with %v reference units over the command cut at 8 KiB and %v over all 32 KiB, which is no growth: the command at 32 KiB is the one at 8 KiB repeated four times, so a pattern of any cost takes longer over it, and the two times the wrong way round are the measurement's own bug (issue #866)",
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
						t.Errorf("the check reports the exempt pattern %q with %v reference units over the command cut at 8 KiB and %v over all 32 KiB: both times are node's, so both are positive, and a report that carries none of the measurement cannot be checked against the ceiling the exemption holds the pattern to (issue #866)",
							violation.pattern, violation.short, violation.long)

						continue
					}

					if violation.long <= violation.short {
						t.Errorf("the check reports the exempt pattern %q with %v reference units over the command cut at 8 KiB and %v over all 32 KiB, which is no growth: the command at 32 KiB is the one at 8 KiB repeated four times, so a pattern of any cost takes longer over it, and the two times the wrong way round are the measurement's own bug (issue #866)",
							violation.pattern, violation.short, violation.long)

						continue
					}

					if violation.long <= ceiling {
						t.Errorf("the check reports the exempt pattern %q with %v reference units over the whole command, and its ceiling is %.0f units: an exception holds a pattern under its own ceiling, so a report of a time under it is a bound the check does not hold, and the cost test would fail a pattern the exemption leaves alone (issue #866)",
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
						t.Errorf("the check reports a total violation with %v reference units over the command cut at 8 KiB: the total bound is over the case's whole command alone, so short is 0 there, and a time in it is a growth measurement in the wrong report (issue #866)",
							violation.short)
					}

					if violation.long <= piPatternCostTotal {
						t.Errorf("the check reports a total violation for %v reference units over the case's whole command, and the whole list is held under %.0f units: a total violation under the bound is a bound the check does not hold, and the cost test would pass a list that is over it (issue #866)",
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
					t.Errorf("the check answers %t for the exempt pattern %q over its ceiling, and it has to be %t: the exemption's ceiling is the only bound such a pattern has, and a regression it does not report is one the case total alone (%.0f reference units) would let through (issue #866)",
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
				t.Errorf("the check judged %d of the row's %d pattern/case pairs, and it has to judge %d, the ones whose 32 KiB time is above %.0f reference units on the first pass and on the best of the re-measurements, the exceptions aside: a pair it does not judge is a pair whose growth it never read, and a pair it judges below the floor is one the noise of a few milliseconds decides (issue #866)",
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
// neither is a bound. The list is empty on purpose since issue #880: the one pattern that was quadratic, the `gh auth
// status` token pattern, is linear since the run its `[^\n;&|]` reads is bounded at 512 characters, so an entry would
// exempt a pattern the growth check already holds. Widening the escape hatch again is a decision to record (ADR 0044,
// issue #866), and the length here is what makes widening it fail a test rather than pass silently (the review's finding
// N4).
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
			t.Errorf("piPatternCostExceptions holds %q with a ceiling of %v reference units, and a ceiling is a time above 0 and at most piPatternCostTotal's %.0f units: a ceiling of 0 leaves no exempt pattern under it, and one over the total is looser than the bound the pattern's case already holds, so neither bounds the pattern the exemption leaves out of the growth check (issue #866, the review's finding 1)",
				exception, ceiling, piPatternCostTotal)
		}
	}

	// The length is the decision this test records, in both directions: a new exception has to be argued for in ADR 0044
	// and issue #866 first, and the maintainer sees that decision here rather than as a pattern that quietly left the
	// check. It is 0 since issue #880: the gh auth status token pattern is linear now, so no pattern of the file is
	// quadratic and the growth check holds every one of them, while an entry exempts a pattern the check already holds
	// from the one verdict its own growth would give it. A pattern that is quadratic again moves this pin and ADR 0044's
	// amendment together.
	//
	// The pin is the whole guard this test can make: no entry at all, and a future one is a recorded decision. Whether an
	// entry's pattern is still quadratic is measured, not read here: TestPiGhAuthStatusTokenPatternIsLinear reads the ratio
	// of the one pattern issue #866 exempted at a quarter of piPatternCostFloor, since the floor itself is what a pattern
	// this cheap sits under, and an entry for a linear pattern would have to bring a measurement of its own (issue #880).
	if len(piPatternCostExceptions) != 0 {
		t.Errorf("piPatternCostExceptions holds %d exceptions, and it has to hold 0 since issue #880 made the gh auth status token pattern linear: every entry is a quadratic pattern the growth check no longer reports, so adding one is a decision to record in ADR 0044 and issue #866, not a line to add, and an entry left for a pattern that is linear exempts a pattern the check already holds from its own verdict (the review's finding N4, issue #880)",
			len(piPatternCostExceptions))
	}
}

// TestPiGhAuthStatusTokenPatternIsLinear pins the growth the exemption of issue #866 left out of the report and issue #880
// removes. The pattern is the shared list's status token pattern, the one that refuses `gh auth status -t` and leaves the
// bare `gh auth status` a review reads alone, measured over the cost test's own "gh auth status " case and over a second
// case the bounded pattern does not match at all (issue #880).
//
// The floor is a quarter of piPatternCostFloor rather than the floor itself: this test knows the pattern's cost over the
// case's whole command while the run after `status` is unbounded, measured on 2026-12-04 at 36.8 to 53.6 ms in a single
// pass, under 2 reference units of 25 to 30 ms each, and again on 2026-12-05 at 54 to 59 ms against a 23 to 28 ms unit,
// 2.1 to 2.4 units - and a few microseconds once issue #880 bounds that run at 512 characters, well under a thousandth
// of a unit. At the cost test's own floor of 4 units the pair is never judged, whatever the machine's unit, which is why
// issue #866 exempted it instead of failing on it, and why the cost test cannot fail on it either way; a quarter of the
// floor judges the unbounded pattern and leaves the bounded one alone, so no ratio of two three-microsecond matches is
// ever read. What a judged pair answers is the verdict the exemption left out: a linear pattern grows about fourfold
// from 8 KiB to 32 KiB and an unbounded run after `status` about fifteenfold, so this test fails while that run is
// unbounded and passes once it is bounded and the segment past the bound refused whole (issue #880, issue #866, issue
// #815).
//
// The second case is the long command the bounded pattern does not match at all: the first one matches at once through the
// pattern's `{513}` branch, so on its own the test never times a no-match over a command longer than that branch's run
// (issue #880's review, finding 1). It measures that path, not the verdict, and no ratio is read from it either: with
// every segment of it under 513 characters the unbounded pattern is a no-match over it too and stops at the same `;`, so
// its cost is linear there as well, but a pair of tens to hundreds of microseconds scatters - on 2026-12-05, CPU time,
// best of 200 runs: 0.026 ms at 8 KiB against 0.090 ms at 32 KiB (3.5) for the unbounded pattern and 0.048 against
// 0.175 ms (3.6) for the bounded one, where the review's run of the same measurement read 0.044 against 0.180 ms (4.1).
// The first case is the one that answers whether the run is unbounded, and the second is the one that watches the path a
// long command with no match takes.
func TestPiGhAuthStatusTokenPatternIsLinear(t *testing.T) {
	t.Parallel()

	nodePath := piToolCallNode(t)

	patterns := piEnvDenyPatterns(t)

	// The pattern is the one the list behaves as, not a source spelled out here: of the shared patterns it is the one that
	// refuses the token flag and leaves the bare status read alone. A row that pinned its source would need editing
	// beside every rewording of the pattern, which is the change it exists to hold.
	flags := piEnvDenyMatches(patterns, "gh auth status -t")

	reads := piEnvDenyMatches(patterns, "gh auth status")

	var tokens []string

	for _, source := range flags {
		if !slices.Contains(reads, source) {
			tokens = append(tokens, source)
		}
	}

	if len(tokens) != 1 {
		t.Fatalf("%s holds %d patterns that refuse `gh auth status -t` and allow `gh auth status` (%v): the list has to hold exactly one, the status token pattern whose run issue #880 bounds, since this test measures that one pattern and a row of them would leave the maintainer to guess which growth it read (issue #880)",
			piEnvDenyListPath, len(tokens), tokens)
	}

	// The case the growth was found over (issue #815's ninth round, ADR 0044): the pattern's own words repeated to the
	// 32 KB bound, which is what an instruction or a file fills a command with. The bounded pattern matches it at the first
	// `status` through the `{513}` branch.
	//
	// The second case is the same command with a status read that carries no token flag: 160 `-a` flags and the `;` that
	// ends the segment, whose 481 characters stay under the 512 the run after `status` is bounded at, so the `{513}` branch
	// cannot fire and the pattern walks the run's `[ \t]` positions, failing the token flag at every one of them, instead of
	// matching at the first character it reads. The whole unit is repeated to the bound, so the path is measured over a
	// command of the bound's length rather than over a short one.
	cases := []piCostCase{
		{name: "gh auth status repeated", command: piCommandAtTheLimit("gh auth status ")},
		{name: "gh auth status with flags repeated", command: piCommandAtTheLimit("gh auth status " + strings.Repeat(" -a", 160) + ";")},
	}

	// A quarter of the floor the list's own check holds, for the reason the doc comment gives: the unbounded pattern is
	// judged here and the bounded one is not.
	const floor = piPatternCostFloor / 4

	check := piQuadraticPatterns(t, nodePath, tokens, nil, cases, floor)

	if want := len(cases); check.measured != want {
		t.Fatalf("the check measured %d pattern/case pairs of %q, and it has to measure %d, every pattern over the case: a run that measured none reports no growth for a pattern it never timed (issue #866)",
			check.measured, tokens[0], want)
	}

	// The length of each case's command, for the failure's own report of what was measured.
	lengths := make(map[string]int, len(cases))
	for _, tc := range cases {
		lengths[tc.name] = len(tc.command)
	}

	for _, violation := range check.violations {
		if violation.kind != piPatternGrowthKind {
			t.Errorf("the check answered the %q violation over the case %q for the pattern %q: the pattern and the cases hold no exemption and no list, so a growth violation is the only verdict they can carry (issue #880)",
				violation.kind, violation.caseName, tokens[0])

			continue
		}

		t.Errorf("the pattern %q of %s grows %.2f times over the case %q from the command cut at %d characters (%.2f reference units) to all %d (%.2f), best of %d runs each (one unit was %.1f ms between its runs), and a linear pattern grows about fourfold, the bound being %.0f: the run the pattern reads after `status` is unbounded, so each `gh auth status ` of the line scans the rest of it and the cost grows with the square of the line's length - the growth issue #880 bounds at 512 characters, refusing the segment past the bound whole (issue #866, issue #815)",
			tokens[0], piEnvDenyListPath, violation.long/violation.short, violation.caseName, piPatternCostShortLength, violation.short, lengths[violation.caseName], violation.long, piPatternCostRounds, violation.reference, piPatternCostRatio)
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
// (piPatternTotalKind), with what the check measured, node's best of several runs of the process's CPU time in
// reference units (piPatternCostReference), which is what keeps a loaded machine from reading a linear pattern as a
// quadratic one and a slow one from reading a cheap pattern as an expensive one.
type piPatternViolation struct {
	kind     string // piPatternGrowthKind, piPatternExceptionKind, or piPatternTotalKind for the whole list's time on one case
	caseName string
	pattern  string  // a growth or exception violation's pattern; empty for a total one, which is about the whole list
	short    float64 // growth and exception: best-of-N CPU time in reference units over the command cut at piPatternCostShortLength (8 KiB); total: 0
	long     float64 // growth: best-of-N CPU time in reference units over the whole command (32 KiB); exception: the same, to be read against its ceiling; total: the same for the whole list
	// reference is the best reference in ms the verdict divided by, so the message multiplies back to node's
	// milliseconds: for a growth or exception violation the best measured between the pair's own runs, for a total one
	// the best of the case's own whole-list runs, which can be above piPatternCheck.unit, the best of the process.
	reference float64
}

// piPatternCheck is what piQuadraticPatterns measured and answered, and the count of what it measured beside the
// violations it found: a check that measured nothing has no violation to report, and without the count its silence
// would read as a list with nothing wrong (issue #866, the review's finding 3).
type piPatternCheck struct {
	violations []piPatternViolation
	// measured is the count of pattern/case pairs node timed in its first pass, as node counted them at each timing:
	// every pair when the script is right, and fewer when it skips some.
	measured int
	// judged is the count of pairs above piPatternCostFloor that node re-measured best-of-N and read the ratio of,
	// the exceptions aside: a pair whose first pass was over the floor and whose best time is not is re-measured and
	// not judged.
	judged int
	// unit is what one reference unit took on this run, the best CPU time of piPatternCostReference in milliseconds,
	// so a failure can say what its units were on the machine that measured them.
	unit float64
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
//
// The CPU time is not the pattern's own cost everywhere, though: on GitHub's hosted runner, with the whole `./...`
// suite under the race detector beside it, the same matches took 4 to 15 times their VM's CPU time (CI run
// 47364828531), so a pattern of about 25 ms crossed a floor of 100 ms and one of about 400 ms a total of 1000 ms, every
// run of three - while every ratio of two lengths held. A time in milliseconds is a property of the machine and its
// load, and only a time relative to a known workload measured beside it on the same core is a property of the
// pattern. So every absolute bound of the check is in reference units: one unit is the CPU time of
// piPatternCostReference over piPatternCostReferenceLength single quotes, a linear match node measures in the same
// process, interleaved with what it scales (piPatternCostSegment), so the load that inflates a pattern's time inflates
// the unit beside it alike and the quotient keeps the pattern's cost. The ratios were never absolute and stay as they
// are. The VM equivalents below are for one unit of about 25 to 30 ms (node v26 on the VM, 2026-12-04).
const (
	// piPatternCostReference is the reference pattern whose CPU time over piPatternCostReferenceLength single quotes is
	// one reference unit: four hundred quotes and a letter that never comes, compared at every start position, so its
	// cost is linear in the subject (400 steps a position) and has no backtracking that an engine optimisation could
	// change the growth of. It is the shape of the total row's patterns on purpose, so that row is about sixty units on
	// any machine. The unit is a proxy for the machine's speed, not for each subject's: a node that sped up runs of one
	// character and not runs of words would move a non-quote case's units by that engine's factor while the
	// reference's stayed, a risk every verdict here sits 1.5 times or more away from (the review's F6).
	piPatternCostReference = `(?:'){400}x`

	// piPatternCostReferenceGrowthLow and piPatternCostReferenceGrowthHigh hold the reference's own growth from
	// piPatternCostShortLength to piPatternCostReferenceLength: a linear match grows about fourfold (4.1 on the VM),
	// and a node outside these bounds runs the reference otherwise, which would move every bound in its units, so the
	// check refuses to read them (the audit's N1).
	//
	// The estimator is the median of piPatternCostRounds per-round ratios, each round timing the cut and the whole
	// back to back so that both share the round's load. Until issue #893 it was the best whole time over the best cut
	// time, each the minimum over the rounds on its own: one burst across the whole runs inflated the numerator while
	// one clean short cut run held the denominator down, the likely shape of the 6.21 the VM measured twice under the
	// load of three units' make check runs. Not the minimum of the per-round ratios either: a round whose cut alone was
	// loaded deflates its ratio, so the minimum would drift a quadratic 16 toward 8 under load, which fails open, and a
	// linear 4 toward the lower bound, which fails the check on a linear match; the median of five resists one or two
	// disturbed rounds in either direction.
	//
	// The upper bound was 6 until issue #893 and is 8 now, the geometric middle of a linear match's 4 and a quadratic
	// one's 16, as piPatternCostRatio is. On the failing side, twenty runs on the VM with the median estimator measured
	// 2.80 to 5.85 (the 5.85 beside the rest of the cost tests in parallel, the 2.80 over the 82-pattern list), and a
	// calm VM reads about 3.6 to 4.4: the estimator alone brought the loaded reading under the old bound of 6, the bound
	// of 8 leaves the worst high reading about 1.4 times, and the bound of 2 leaves the worst low reading the same 1.4
	// times, not the twofold the arithmetic against a calm 4 suggests on either side. On the passing side, a reference
	// that is only partly non-linear, growing up to halfway toward quadratic on the log scale (below 8), passes it, on a
	// calm machine as on a loaded one: the check catches a quadratic engine, not every non-linear one. The lower bound,
	// 2, sits the same factor below 4 on the log scale, a symmetry of the bounds and no twofold room for load: a match
	// that barely grows with its subject is no linear one either (piReferenceGrowthIsLinear,
	// TestPiReferenceGrowthIsLinear). It stays at 2: lowering it would weaken the refusal of a reference that barely
	// grows, and a low reading can only fail the check, never pass a quadratic engine. If the log line shows the growth
	// above 6 or below 3 again, look at the estimator before moving a bound.
	piPatternCostReferenceGrowthLow  = 2.0
	piPatternCostReferenceGrowthHigh = 8.0

	// piPatternCostNodeTimeout is the longest one node process of the check may run, and piPatternCostNodeHeadroom
	// what it leaves before the test's deadline when that comes sooner: a stall then ends in piNodeWasAt's message,
	// which names the pattern, rather than in go test's timeout panic (the review's F2, the audit's S3).
	piPatternCostNodeTimeout  = 10 * time.Minute
	piPatternCostNodeHeadroom = 30 * time.Second

	// piPatternCostReferenceLength is the length of the reference's subject, the bound of a command: one unit is the
	// reference over a command of the length the check's 32 KiB times are taken at.
	piPatternCostReferenceLength = piMaxCommandLength

	// piPatternCostSegment is how many reference units of patterns node times between two measurements of the
	// reference in its first pass and in a whole-list round: a run of pairs is closed once its times add up to that
	// many units of the last reference, and the reference is measured again. Every time of the pass is then divided by
	// the best reference of the whole pass, the one load raised least, so a burst on a reference alone over-estimates
	// the pairs beside it, which costs a re-measurement, and never lets one under a bound (the audit's S1). Eight units
	// keep the references to about a ninth of the time and spread over the pass (a quarter of a second apart on the
	// VM), so the best of them is a calm one.
	piPatternCostSegment = 8.0

	// piPatternCostShortLength is the length the command is cut at for the shorter of the two measurements: a quarter
	// of the bound, so a linear pattern grows about fourfold to the bound and a quadratic one about sixteenfold. Half
	// the bound (2 against 4) was tried first and was too close: under that load the best-of-five ratio of the
	// check's own quadratic row fell to 2.8 in one run of twelve, under any threshold that also passes the linear
	// row.
	piPatternCostShortLength = piMaxCommandLength / 4

	// piPatternCostFloor is the 32 KiB time, in reference units (about 100 to 120 ms on the VM), under which a pair is
	// never a growth violation: the check's guarantee is a pattern that is quadratic AND above the floor at the bound. A
	// pattern that takes less than that stalls no call on its own whatever its growth (the sum is piPatternCostTotal's),
	// and below it a few milliseconds of noise are a large part of the time, so the ratio of two such times says
	// little. The quadratic patterns issue #777 found took hundreds of milliseconds to seconds each at the bound, and
	// the check's own quadratic row about 370 to 470 ms (about 15 to 16 units), all above it. The one quadratic
	// pattern issue #866 found in the list, the gh auth status token pattern over "gh auth status repeated", stayed at
	// about 40 to 54 ms over the bound - under 2 reference units of 25 to 30 ms each, measured on 2026-12-04 - under
	// half the floor, and was a named exception to the growth check so that a change of engine lifting it over the
	// floor failed nothing; issue #880 bounded the run the pattern reads and the pattern is linear now, so the exception
	// is gone and the cost test judges no pair of that pattern at its own floor (TestPiGhAuthStatusTokenPatternIsLinear
	// reads its ratio below it). A pair is judged, its ratio read, only when its best 32 KiB time, against the best
	// reference measured between its runs, is still above the floor: a first pass that one burst of load lifted over it
	// is re-measured and left unjudged.
	piPatternCostFloor = 4.0

	// piPatternCostRatio is the growth from piPatternCostShortLength to 32 KiB above which a pair is quadratic: a
	// linear pattern grows fourfold, a quadratic one sixteenfold, and 8 is their geometric middle. Measured on the VM
	// with twelve matches on three CPUs, best of five: the check's own linear row 3.8 to 5.1, its quadratic row 11.8
	// to 16.2, so each side keeps a margin of more than 1.4 times.
	piPatternCostRatio = 8.0

	// piPatternCostTotal is the CPU time, in reference units (about 1000 to 1200 ms on the VM), the whole list may take
	// over one case's command at the bound: the longest an agent's call may wait on the refusal for one command, since
	// the extension runs every pattern of both lists before it allows a command (the review's finding 1). It is the
	// bound the cost test held the sum of both lists at before issue #866, 1000 ms, now in CPU time relative to the
	// reference, so the wait it bounds is relative to the machine too: about 1 s on the VM, the one place the refusal
	// runs, and proportionally longer on a slower node. The test log prints each run's unit, and a VM unit well above
	// 30 ms means the absolute bound has moved with it. Today's slowest whole list is about 140 ms (about 5 units), over "git repeated", so the bound leaves
	// about seven times that. A single pattern over it trips it too. Like the floor it is a filter first: a case whose
	// first-pass sum is over it is measured again, the whole list until piPatternCostTotalRounds runs with the first
	// pass, and fails only when the best of those runs is still over it, so the load that took one wall-clock run of a
	// linear list to 1090 to 1325 ms does not reach it.
	piPatternCostTotal = 40.0

	// piPatternCostRounds is how many times a pair above the floor, or an exempt pair above its ceiling, is measured
	// at both lengths, alternating, before its ratio or its ceiling is read: load only adds time, so the best of five
	// runs is close to the pattern's own cost whichever run the load hit, and the extra runs stay with the few pairs
	// above the floor (about two seconds for a quadratic pattern). Today's list rarely has any: the git prefix pattern
	// at about 80 ms over "git repeated" can cross the floor under load, and is then measured again and judged linear,
	// which costs a second and fails nothing. It must stay odd: the reference's growth is the median of this many
	// per-round ratios, and the script's median takes the middle one of an odd count (issue #893).
	piPatternCostRounds = 5

	// piPatternCostTotalRounds is how many whole-list runs, at most, a case's total is read on, the first pass
	// counting as the first: a case whose first-pass sum is over piPatternCostTotal is measured whole again until that
	// many runs, and fails only when every one of them is over the bound (one run under it stops the rounds). It is
	// fewer than piPatternCostRounds because each round is a whole list, not one pair: the bound sits about seven times
	// above today's slowest list (140 ms), and in reference units what is left to lift a sound list over it is noise
	// between a run and the references beside it, which three runs see through. The first pass counts as a run like a
	// round: the check's own total row pays for every run, and on the runner that row took nearly four minutes of the
	// package's ten (the review's S1, CI run 47364828531). The verdict is the best sum in milliseconds over the best
	// reference of the same runs, as a pair's is, never the best of each run's quotient, which a burst on one run's
	// references alone would lower (the audit's S2).
	piPatternCostTotalRounds = 3
)

// piPatternCostExceptions are the patterns of .pi/deny-env-printing.json that grow with the square of a command's length
// today and are exempt from the growth check alone: still measured, still counted in their case's total, they are not
// reported as a growth violation and their pair is not judged. Each one carries its own ceiling, the best 32 KiB CPU
// time in reference units (piPatternCostReference) it has to stay under: a pattern over it is re-measured best-of-piPatternCostRounds at both lengths
// and reported as piPatternExceptionKind's violation, since without a bound of its own an exemption leaves a 15 to 20
// times regression of the pattern to the case total alone (issue #866, the review's finding 1).
//
// One pattern was on the list until issue #880: the `gh auth status` token pattern of that file, whose unbounded
// `[^\n;&|]*` after `status` backtracked over the cost test's own case of "gh auth status " repeated.
// Measured on 2026-12-04, best of five: 39.8 ms over that case's whole command against 2.6 ms over the same command cut
// at 8 KiB, a ratio of 15.3 (15 to 16 over several runs), and 36.8 to 53.6 ms on a single pass, under 2 reference units
// (one unit was 25 to 30 ms on the VM then) - so against a floor of 4 units (about 100 ms on the VM) it was no violation
// and no row of the cost test failed on it.
// ADR 0044's ninth round recorded the same growth by hand: 4, 13, 52 and 201 ms at 8, 16, 32 and 64 KB (issue #815). It
// was on this list because a quadratic pattern this close to the floor crosses it on a node whose engine runs it slower
// against the reference, and then the ratio the check reads there fails the cost test with no pattern changed; its
// ceiling of 10 reference units (about 250 to 300 ms on the VM) was about five times its 32 KiB time, so a slower runner
// stayed well under it while a regression of the accepted quadratic pattern was caught at a quarter of the case total
// (the audit's L1). Issue #880 bounds the run after `status` at 512 characters and refuses a longer segment whole, which
// makes the pattern linear, so the entry is gone and this list is empty: the mechanism stays for the next pattern that
// needs it, and a second entry is still a decision for ADR 0044 and issue #866, not a line to add
// (TestPiPatternCostExceptionsAreInTheList).
var piPatternCostExceptions = map[string]float64{}

// piQuadraticPatterns measures every pattern over every case's command and returns the violations it found with the
// count of what it measured: one growth violation for a pair whose best 32 KiB time is over piPatternCostFloor and grew
// more than piPatternCostRatio from the command cut at piPatternCostShortLength, one exception violation for a pattern of
// exceptions whose best 32 KiB time is over the ceiling its entry holds it to, and one total violation for a case whose
// whole list took more than piPatternCostTotal on its best run at the bound. A pattern of exceptions is exempt from the
// growth check and from being judged, and is held by its ceiling alone.
//
// One node process times every pattern over each case's whole 32 KiB command, in the process's CPU time around the
// match alone, compiling the patterns as the extension does (`new RegExp`), and reads every time in reference units:
// the first pass runs through every pair of every case in one stream, measuring piPatternCostReference again once the
// pairs since its last measurement add up to piPatternCostSegment units, and divides each pair's time by the best
// reference of the pass, so the first pass's filters over-estimate rather than under-estimate. A pair whose first-pass time is above piPatternCostFloor is suspicious, and is measured
// piPatternCostRounds times at both lengths, the command cut at piPatternCostShortLength and whole, with the reference
// in every round; it is judged when its best 32 KiB time over the best reference is still above the floor, and
// reported, with its best times in units, when the ratio of its two best times is above piPatternCostRatio (issue
// #866). The ratio is never read from a single run: a short run the load slowed would make a quadratic pair look linear
// and skip it. A pattern of exceptions is timed in the first pass and never judged, and one whose first-pass time is
// over its ceiling is measured piPatternCostRounds times the same way and reported when its best 32 KiB time is still
// over the ceiling: fail-safe like the floor, so one loaded first pass does not exempt a pattern no longer under its
// bound.
//
// The first pass's times of a case add up to its total. A case whose total is over piPatternCostTotal is measured
// again, the whole list until piPatternCostTotalRounds runs with the first pass, the reference between its runs of pairs, and reported
// when the best sum of those runs over the best reference of the same runs is still over it: the sum the cost test held before issue #866 stays held, on the best
// run rather than on a loaded one, and a case under the bound costs no run more.
//
// The rows of the check and the cost test still run their node processes side by side, each the others' load: the
// reference sees that load as it sees any other, and one node process at a time would add up the rows' times on the
// runner (about 440 s on CI run 47364828531, the cost test aside), too close to go test's default timeout of ten
// minutes for the package.
//
// node counts the pairs of its first pass as it times each one, and the pairs it judged, so a script that skips pairs
// answers a count the callers see (the review's finding 3). It also answers the reference's own growth from the cut to
// the whole subject, which has to be the fourfold of a linear match before any bound in its units is read (the
// audit's N1). It names the pair it is on, on stderr, before each measurement, so a
// quadratic pattern that runs into the process's timeout - the stall the check exists for - is named in the failure.
//
// floor is the 32 KiB time, in reference units, above which a pair is judged at all: the cost test passes
// piPatternCostFloor, and a caller that has to read the growth of a pattern the list's own check never judges - the
// status token pattern issue #880 bounds, whose 2026-12-04 time over the cost test's case was under 2 reference units
// (25 to 30 ms each) and so under the floor - passes a lower one, so the ratio is read there
// (TestPiGhAuthStatusTokenPatternIsLinear, a quarter of the floor).
func piQuadraticPatterns(t *testing.T, nodePath string, patterns []string, exceptions map[string]float64, cases []piCostCase, floor float64) piPatternCheck {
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
		// TotalRounds is piPatternCostTotalRounds, the whole list's own count of runs, the first pass included.
		TotalRounds int `json:"totalRounds"`
		// Reference, ReferenceLength and Segment are the reference unit every bound above is in.
		Reference       string  `json:"reference"`
		ReferenceLength int     `json:"referenceLength"`
		Segment         float64 `json:"segment"`
	}{
		Patterns:        patterns,
		Exempt:          exempt,
		Ceilings:        ceilings,
		Commands:        commands,
		Short:           piPatternCostShortLength,
		Floor:           floor,
		Ratio:           piPatternCostRatio,
		Total:           piPatternCostTotal,
		Rounds:          piPatternCostRounds,
		TotalRounds:     piPatternCostTotalRounds,
		Reference:       piPatternCostReference,
		ReferenceLength: piPatternCostReferenceLength,
		Segment:         piPatternCostSegment,
	})
	if err != nil {
		t.Fatalf("encode the patterns and the commands: %v", err)
	}

	docPath := filepath.Join(t.TempDir(), "cost.json")

	if err := os.WriteFile(docPath, doc, 0o600); err != nil {
		t.Fatalf("write %s: %v", docPath, err)
	}

	// node's own timeout ends before go test's, so a stall is named by piNodeWasAt rather than by go test's panic,
	// which prints no verdict: ten minutes, or the test's deadline less the headroom the failure message needs.
	// A deadline closer than the headroom leaves node no time at all: it would be killed before its first progress
	// line, and the failure would name no pattern, so the check says so at once instead.
	timeout := piPatternCostNodeTimeout
	if deadline, ok := t.Deadline(); ok {
		left := time.Until(deadline)
		if left <= piPatternCostNodeHeadroom {
			t.Fatalf("the test's deadline is %s away, within the %s the check keeps for its failure message, so node cannot run the matches: run the cost check with a longer -timeout (issue #866)",
				left.Round(time.Second), piPatternCostNodeHeadroom)
		}

		timeout = min(timeout, left-piPatternCostNodeHeadroom)
	}

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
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

	var answer struct {
		Measured int `json:"measured"`
		Judged   int `json:"judged"`
		// Unit is the best time node measured for the reference, in ms: what one reference unit is on this machine.
		Unit float64 `json:"unit"`
		// ReferenceGrowth is the median over the rounds of the reference's time over its whole subject against its time
		// over the subject cut at piPatternCostShortLength in the same round: about 4 for the linear match it is. A NaN
		// or infinite growth arrives as JSON null, so 0, which the verdict refuses.
		ReferenceGrowth float64 `json:"referenceGrowth"`
		Violations      []struct {
			Kind      string  `json:"kind"`
			Case      int     `json:"case"`
			Pattern   int     `json:"pattern"`
			Short     float64 `json:"short"`
			Long      float64 `json:"long"`
			Reference float64 `json:"reference"`
		} `json:"violations"`
	}

	if err := json.Unmarshal(out, &answer); err != nil {
		t.Fatalf("node answered %q, which is no JSON object of counts and violations: %v; %s", out, err, piNodeWasAt(stderr.String(), patterns, cases))
	}

	// Every bound is in units of the reference, so a run that never measured it has no bound to read.
	if answer.Unit <= 0 {
		t.Fatalf("node answered a reference unit of %v ms, and the reference takes time: every bound of the check is in its units: %q", answer.Unit, out)
	}

	// The reference is the yardstick of every bound, so it has to stay the linear match it was chosen as: a node whose
	// engine runs it otherwise would move the floor, the total and every ceiling with it, silently (the audit's N1).
	// A NaN or infinite growth arrives as JSON null, so 0, as does a missing key or a median of zero: no yardstick at
	// all, which is no engine that barely grows, and the check stops on it with its own message, still failing closed
	// (the audit's L1).
	if answer.ReferenceGrowth == 0 {
		t.Fatalf("node answered no finite growth of the reference %q from %d characters to %d (a JSON null for a NaN or infinite median of %d rounds' ratios, such as most rounds' cuts timed at zero, or a growth of 0 through a missing referenceGrowth key or a zero median), so the check has no yardstick: every bound of the check is in the reference's units, and a growth it cannot read is no evidence the reference is the linear match it was chosen as (issue #893): %q",
			piPatternCostReference, piPatternCostShortLength, piPatternCostReferenceLength, piPatternCostRounds, out)
	}

	if !piReferenceGrowthIsLinear(answer.ReferenceGrowth) {
		t.Fatalf("node's reference %q grew %.2f times from %d characters to %d, the median of %d rounds' ratios, and a linear match grows about 4 times, a quadratic one about 16 (held between %.0f and %.0f: the bound of 8 leaves the worst loaded reading measured about 1.4 times, and a partly non-linear reference stays below it, so a growth this far out is most likely an engine near quadratic or one that barely grows, though a machine loaded past that margin reads the same): node runs the reference otherwise than the match it was chosen as, and every bound of the check is in its units, so choose a reference that is linear on this node and re-measure the bounds' VM equivalents (issues #866 and #893)",
			piPatternCostReference, answer.ReferenceGrowth, piPatternCostShortLength, piPatternCostReferenceLength, piPatternCostRounds,
			piPatternCostReferenceGrowthLow, piPatternCostReferenceGrowthHigh)
	}

	t.Logf("node measured %d patterns over %d commands in %s, one reference unit %.1f ms, the reference grew %.2f times",
		len(patterns), len(cases), time.Since(started).Round(time.Millisecond), answer.Unit, answer.ReferenceGrowth)

	violations := make([]piPatternViolation, 0, len(answer.Violations))

	for _, v := range answer.Violations {
		if v.Case < 0 || v.Case >= len(cases) {
			t.Fatalf("node answered a violation of case %d, which is none of the %d cases it was given: %q", v.Case, len(cases), out)
		}

		violation := piPatternViolation{kind: v.Kind, caseName: cases[v.Case].name, short: v.Short, long: v.Long, reference: v.Reference}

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

	return piPatternCheck{violations: violations, measured: answer.Measured, judged: answer.Judged, unit: answer.Unit}
}

// piReferenceGrowthIsLinear is the verdict the cost check reads the reference's own growth with, from
// piPatternCostShortLength to piPatternCostReferenceLength: true when it lies between piPatternCostReferenceGrowthLow
// and piPatternCostReferenceGrowthHigh, and false for a growth a linear match cannot produce: one that barely grows
// with its subject, or one that grows more than halfway toward a quadratic match's sixteenfold on the log scale, or
// none at all (NaN). The bound of 8 is twice a calm linear growth of 4, but leaves the worst loaded reading measured
// only about 1.4 times, and a reference that is only partly non-linear, below 8, is accepted, calm or loaded: the
// verdict catches a quadratic engine, not every non-linear one (issue #893, the audit's N1).
func piReferenceGrowthIsLinear(growth float64) bool {
	return growth >= piPatternCostReferenceGrowthLow && growth <= piPatternCostReferenceGrowthHigh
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

// piQuadraticPatternsScript is piQuadraticPatterns' measurement in node, every time in reference units. Each pattern
// and the reference run once over an empty string first, so no first match pays for the compilation of the pattern
// rather than for the command. Then: the reference's own growth from the cut to the whole subject; every pattern over
// every case's whole command in one stream (the first pass, counted in measured as it is timed and added to its case's
// sum in ms), the reference between its stretches and every time divided by the pass's best reference; a pair above the floor and not
// exempt measured best-of-rounds over the command cut short and whole with the reference, and counted in judged and a
// growth violation when its best times are still above the floor and one; an exempt pair over its ceiling measured the
// same way (never counted in judged) and an exception violation when its best 32 KiB time is still over the ceiling;
// and, for a case whose first-pass sum is over the total, the whole list measured best-of-totalRounds and a total
// violation when its best sum over the best reference of those runs is still over it. Before each measurement it writes "case <c> pattern <p> <stage>" or "case
// <c> list" to stderr, which piNodeWasAt reads.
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

// The reference, the linear match one unit is the time of, over a subject of the check's own; unit is the best time
// it took in this process, reported for the messages and never a bound.
const reference = new RegExp(doc.reference);
const referenceSubject = "'".repeat(doc.referenceLength);
reference.test("");
let unit = Infinity;
const referenceTime = () => {
	const used = time(reference, referenceSubject);
	unit = Math.min(unit, used);
	return used;
};

// The median of an odd count of numbers, the middle one, and NaN for none: doc.rounds is piPatternCostRounds, odd by
// design, which this median relies on.
const median = (values) => {
	if (values.length === 0) {
		return NaN;
	}
	const sorted = [...values].sort((a, b) => a - b);
	return sorted[Math.floor(sorted.length / 2)];
};

// The reference's own growth from the cut to the whole subject, the median of the rounds' ratios: each round times the
// cut and the whole back to back, so both share the round's load, and the median resists one or two disturbed rounds
// in either direction. A linear match grows about fourfold, and an engine that changed how it runs the reference
// answers something else here, which the caller refuses instead of reading every bound in a yardstick that moved.
const referenceCut = referenceSubject.slice(0, doc.short);
const referenceRatios = [];
for (let round = 0; round < doc.rounds; round++) {
	const cut = time(reference, referenceCut);
	referenceRatios.push(referenceTime() / cut);
}
const referenceGrowth = median(referenceRatios);

// Times every pair of a run once, in milliseconds, with the reference measured before the run, again whenever the
// pairs since add up to doc.segment of its last time, and after the last pair. It answers the times, how many pairs
// it timed, and the best reference of the run, which the caller divides by: the smallest reference is the one load
// raised least, so a time over it over-estimates a pair's units rather than under-estimating them, and a burst on
// the reference alone can only send a pair to be measured again, never let it under a bound.
const pass = (pairs, label) => {
	const ms = new Array(pairs.length);
	let timed = 0;
	let last = referenceTime();
	let reference = last;
	let spent = 0;
	pairs.forEach(({ pattern, subject }, i) => {
		label(i);
		ms[i] = time(patterns[pattern], subject);
		timed++;
		spent += ms[i];
		if (spent < doc.segment * last && i < pairs.length - 1) {
			return;
		}
		last = referenceTime();
		reference = Math.min(reference, last);
		spent = 0;
	});
	return { ms, timed, reference };
};

// The best times of a pair over the command cut short and whole, in reference units, and the best reference in ms
// they are divided by: the reference, the cut and the whole command measured in turn every round, so load hits all
// three alike, and each best divided by the best reference, a ratio of minimums, each of which load only raises.
const best = (pattern, cut, command) => {
	let bestReference = Infinity;
	let bestCut = Infinity;
	let bestCommand = Infinity;
	for (let round = 0; round < doc.rounds; round++) {
		bestReference = Math.min(bestReference, referenceTime());
		bestCut = Math.min(bestCut, time(pattern, cut));
		bestCommand = Math.min(bestCommand, time(pattern, command));
	}
	return [bestCut / bestReference, bestCommand / bestReference, bestReference];
};

const progress = (line) => process.stderr.write(line + "\n");

let judged = 0;
const violations = [];

// The first pass: every pattern over every case's whole command, one stream of pairs, so a reference stretch spans
// cases whose patterns cost little.
const pairs = [];
doc.commands.forEach((subject, c) => {
	patterns.forEach((_, pattern) => {
		pairs.push({ c, pattern, subject });
	});
});
const first = pass(pairs, (i) => progress("case " + pairs[i].c + " pattern " + pairs[i].pattern + " first"));
const measured = first.timed;
// The first pass's sums stay in milliseconds, the first of a case's whole-list runs, divided only beside the others'.
const sums = doc.commands.map(() => 0);

pairs.forEach(({ c, pattern: p, subject: command }, i) => {
	sums[c] += first.ms[i];
	const units = first.ms[i] / first.reference;
	const cut = command.slice(0, doc.short);
	if (doc.exempt[p]) {
		// An exempt pair is never judged and never a growth violation: its ceiling is its one bound, read on the
		// best of the rounds so one loaded first pass does not fail it.
		if (units <= doc.ceilings[p]) {
			return;
		}
		progress("case " + c + " pattern " + p + " exception");
		const [bestCut, bestCommand, bestReference] = best(patterns[p], cut, command);
		if (bestCommand > doc.ceilings[p]) {
			violations.push({ kind: "exception", case: c, pattern: p, short: bestCut, long: bestCommand, reference: bestReference });
		}
		return;
	}
	if (units <= doc.floor) {
		return;
	}

	progress("case " + c + " pattern " + p + " growth");
	const [bestCut, bestCommand, bestReference] = best(patterns[p], cut, command);
	// A pair whose best time is under the floor was over it on a loaded first pass alone: its ratio is not read.
	if (bestCommand <= doc.floor) {
		return;
	}
	judged++;
	if (bestCommand / bestCut > doc.ratio) {
		violations.push({ kind: "growth", case: c, pattern: p, short: bestCut, long: bestCommand, reference: bestReference });
	}
});

doc.commands.forEach((command, c) => {
	// The best whole list over the best reference of the same runs, as best() reads a pair: a ratio of two minimums,
	// each of which load only raises, rather than the minimum of each run's quotient, which a burst on one run's
	// references alone would lower.
	let bestSum = sums[c];
	let bestReference = first.reference;
	let bestList = bestSum / bestReference;
	if (bestList <= doc.total) {
		return;
	}

	progress("case " + c + " list");
	const list = patterns.map((_, pattern) => ({ c, pattern, subject: command }));
	// One reading under the total stops the rounds: it is the best of the runs so far, and the verdict.
	for (let round = 1; round < doc.totalRounds && bestList > doc.total; round++) {
		const run = pass(list, () => {});
		bestSum = Math.min(bestSum, run.ms.reduce((sum, ms) => sum + ms, 0));
		bestReference = Math.min(bestReference, run.reference);
		bestList = bestSum / bestReference;
	}
	if (bestList > doc.total) {
		violations.push({ kind: "total", case: c, pattern: -1, short: 0, long: bestList, reference: bestReference });
	}
});

process.stdout.write(JSON.stringify({ measured, judged, unit, referenceGrowth, violations }));
`

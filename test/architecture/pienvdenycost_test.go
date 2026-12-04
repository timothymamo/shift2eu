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
// grows sixteenfold from 8 KiB to 32 KiB, a linear one fourfold, and the machine's load leaves the ratio of the best
// runs alone.
//
// piQuadraticPatterns measures that ratio per pattern and per case in CPU time, re-measures a pair above a floor
// best-of-N at both lengths before it reads the ratio, and answers the violations it found beside how many pairs it
// measured, so a run of node that timed nothing cannot pass for a list with nothing to report. The cost test asks it for
// both lists (issue #866). The bound on the sum stays as piPatternCostTotal, on the best run of the whole list rather
// than on one loaded one, since the extension runs every pattern of both lists before it allows a command, and the one
// pattern of today's list that is quadratic - the gh auth status token pattern, which sits under the floor today - is a
// named exception to the growth check (issue #866, the review's findings 1, 3 and 4). The tests below pin that verdict on
// patterns written for the purpose: the pattern of a quadratic scan is a growth violation, the patterns that stay
// linear over the same command are not, the expensive one included, which load has to leave alone, and a list of linear
// patterns whose times are each under the total and together over it is one total violation.
package architecture_test

import (
	"context"
	"encoding/json"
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
// A list of such linear patterns, each well under piPatternCostTotal and together over it, is one total violation: the
// bound on the sum that the cost test held before issue #866, which the extension's running of every pattern of both
// lists before it allows a command still needs (the review's finding 1).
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
	cases := []piPatternCost{{name: "single quotes", command: command}}

	tests := []struct {
		name string
		// patterns is the list the row hands the check, as both of the extension's lists arrive there.
		patterns []string
		// growth is the patterns of that list the row expects to come back as a violation of their growth.
		growth []string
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
			// allows a command: nine linear patterns of four thousand quotes, measured on 2026-12-04 at 199 to 241 ms each
			// over the 32 KiB command, best of five, a ratio of 4.6 to 6.0. Each of them is well under
			// piPatternCostTotal and together they are about two thousand milliseconds over it, twice the bound.
			name: "a list of linear patterns that is over the total alone",
			patterns: []string{
				"(?:'){4000}z", "(?:'){4000}y", "(?:'){4000}x", "(?:'){4000}w", "(?:'){4000}v",
				"(?:'){4000}u", "(?:'){4000}t", "(?:'){4000}s", "(?:'){4000}r",
			},
			growth: nil,
			total:  1,
			judged: 9,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			check := piQuadraticPatterns(t, nodePath, tc.patterns, cases)

			// node answers a time for every pair the check measures, so a run that measured nothing cannot look like a
			// list with nothing to report: the count is what tells the two apart (issue #866, the review's finding 3).
			if want := len(tc.patterns) * len(cases); check.measured != want {
				t.Errorf("the check measured %d pattern/case pairs, and it has to measure %d, every one of the row's %d patterns over the one case: a check that measured fewer answers its rows with no violation to report, which is exactly how it would pass a quadratic pattern it never timed (issue #866)",
					check.measured, want, len(tc.patterns))
			}

			var growth []string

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
					t.Errorf("the check answers the kind %q for a violation of the case %q: a violation is a growth one (%q) or a total one (%q), and the cost test tells the two apart by their kind alone (issue #866)",
						violation.kind, violation.caseName, piPatternGrowthKind, piPatternTotalKind)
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

// TestPiPatternCostExceptionsAreInTheList pins every entry of piPatternCostExceptions as the exact source of a pattern
// of the list the extension applies: an exception is a pattern of .pi/deny-env-printing.json character for character, so
// one the file no longer holds exempts nothing and hides whatever pattern replaced it, and a fixed pattern would keep an
// exemption for a growth it does not have (issue #866, the review's finding 4).
func TestPiPatternCostExceptionsAreInTheList(t *testing.T) {
	t.Parallel()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	patterns := slices.Concat(list.Patterns, list.ReviewerPatterns)

	for _, exception := range piPatternCostExceptions {
		if !slices.Contains(patterns, exception) {
			t.Errorf("piPatternCostExceptions holds %q, and %s holds no such pattern in its patterns or reviewerPatterns: the exemption is the pattern's exact source, so an entry the file does not hold any more exempts nothing and hides the pattern that replaced it, and a pattern that is fixed has to leave the list (issue #866)",
				exception, piEnvDenyListPath)
		}
	}
}

// The kinds of the check's verdict (issue #866): a growth violation is about one pattern of a case, a total one about
// the case's whole list.
const (
	piPatternGrowthKind = "growth"
	piPatternTotalKind  = "total"
)

// piPatternViolation is one verdict of the cost check over one case: a pair of the case and a pattern whose cost grows
// with the square of the case's command length (piPatternGrowthKind), or the whole list's time over that command
// (piPatternTotalKind), with what the check measured, node's best of several runs in milliseconds of the process's CPU
// time, which is what keeps a loaded machine from reading a linear pattern as a quadratic one.
type piPatternViolation struct {
	kind     string // piPatternGrowthKind, or piPatternTotalKind for the whole list's time on one case
	caseName string
	pattern  string  // a growth violation's pattern; empty for a total one, which is about the whole list
	short    float64 // growth: best-of-N CPU ms over the command cut at piPatternCostShortLength (8 KiB); total: 0
	long     float64 // growth: best-of-N CPU ms over the whole command (32 KiB); total: the same for the whole list
}

// piPatternCheck is what piQuadraticPatterns measured and answered, and the count of what it measured beside the
// violations it found: a check that measured nothing has no violation to report, and without the count its silence
// would read as a list with nothing wrong (issue #866, the review's finding 3).
type piPatternCheck struct {
	violations []piPatternViolation
	measured   int // pattern/case pairs of the first pass: always len(patterns) * len(cases)
	judged     int // pairs above piPatternCostFloor that were re-measured best-of-N and had their ratio read, the exceptions aside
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

	// piPatternCostFloor is the 32 KiB time, in milliseconds, under which a pair is never a violation: a pattern that
	// takes less than that at the bound stalls no call whatever its growth (the whole list was allowed 1000 ms before
	// issue #866), and below it a few milliseconds of noise are a large part of the time, so the ratio of two such
	// times says little. The quadratic patterns issue #777 found took hundreds of milliseconds to seconds each at the
	// bound, and the check's own quadratic row about 400 ms, all above it. One pattern of today's list does grow with
	// the square of the length, the gh auth status token pattern over "gh auth status repeated": at about 40 to 54 ms
	// over the bound it stays under half the floor, which is why it is a named exception to the growth check rather than
	// a violation (piPatternCostExceptions, below).
	piPatternCostFloor = 100.0

	// piPatternCostRatio is the growth from piPatternCostShortLength to 32 KiB above which a pair is quadratic: a
	// linear pattern grows fourfold, a quadratic one sixteenfold, and 8 is their geometric middle. Measured on the VM
	// with twelve matches on three CPUs, best of five: the check's own linear row 3.8 to 5.1, its quadratic row 11.8
	// to 16.2, so each side keeps a margin of more than 1.4 times.
	piPatternCostRatio = 8.0

	// piPatternCostTotal is the CPU time, in milliseconds, the whole list may take over one case's command at the
	// bound, best of several runs: the bound the cost test held the sum of both lists at before issue #866 (1000 ms),
	// which it has to keep, since the extension runs every pattern of both lists before it allows a command (the
	// review's finding 1). A single pattern over it trips it too. It is on the best run, as every time here, so the
	// load that took one run of a linear list to 1090 to 1325 ms does not reach it.
	piPatternCostTotal = 1000.0

	// piPatternCostRounds is how many times a pair above the floor is measured at both lengths, alternating, before
	// its ratio is read: load only adds time, so the best of five runs at each length is close to the pattern's own
	// cost whichever run the load hit, and the extra runs stay with the few pairs above the floor (about two seconds
	// for a quadratic pattern, none for today's list).
	piPatternCostRounds = 5
)

// piPatternCostExceptions are the patterns of .pi/deny-env-printing.json that grow with the square of a command's length
// today and are exempt from the growth check alone: still measured, still counted in their case's total, they are not
// reported as a growth violation and their pair is not judged (issue #866, the review's finding 4).
//
// One pattern is on the list: the gh auth status token one, patterns[43] of that file, whose runs of quotes, backslashes
// and whitespace before `auth` backtrack over the cost test's own case of "gh auth status " repeated. Measured on
// 2026-12-04, best of five: 39.8 ms over that case's whole command against 2.6 ms over the same command cut at 8 KiB, a
// ratio of 15.3, and 36.8 to 53.6 ms on a single pass - so against a floor of 100 ms it is no violation today and no row
// of the cost test fails on it. It is on this list because a slower runner pushes those 40 ms over the floor, and then
// the ratio the check reads there fails the cost test with no pattern changed. A follow-up issue makes the pattern
// linear and removes this entry; TestPiPatternCostExceptionsAreInTheList fails once it is no pattern of the file.
var piPatternCostExceptions = []string{
	`\bgh['"\\]*[ \t]+auth[ \t]+(token|status[^\n;&|]*[ \t](-[A-Za-z]*t[A-Za-z]*|--show-token))`,
}

// piQuadraticPatterns measures every pattern over every case's command and returns the violations it found with the
// count of what it measured: one growth violation for a pair whose best 32 KiB time is over piPatternCostFloor and grew
// more than piPatternCostRatio from the command cut at piPatternCostShortLength, and one total violation for a case
// whose whole list took more than piPatternCostTotal on its best run at the bound. A pattern of piPatternCostExceptions
// is exempt from the growth check alone.
//
// One node process times every pattern over each case's whole 32 KiB command, in the process's CPU time around the
// match alone, compiling the patterns as the extension does (`new RegExp`). A pair whose time is above
// piPatternCostFloor is suspicious, and is measured piPatternCostRounds times at both lengths, the command cut at
// piPatternCostShortLength and whole; it is reported, with its best times, when the best 32 KiB time is still above the
// floor and the ratio of the two best times is above piPatternCostRatio (issue #866). The ratio is never read from a
// single run: a short run the load slowed would make a quadratic pair look linear and skip it. The list's total is the
// same measure over every pattern of the case, best of the same number of runs, so the sum the cost test held before
// issue #866 stays held, on the best run rather than on a loaded one.
// A quadratic pattern still has to finish within the process's timeout: the stall the check exists for fails it there.
//
// STUB (issue #866): the coder replaces this body. What it does today is the growth measure alone, without the pairs it
// judged, without the pass over each case's whole list and without the exceptions, so the rows of the test above that
// pin those fail against it and the rows that pin what already works pass.
func piQuadraticPatterns(t *testing.T, nodePath string, patterns []string, cases []piPatternCost) piPatternCheck {
	t.Helper()

	commands := make([]string, 0, len(cases))
	for _, tc := range cases {
		commands = append(commands, tc.command)
	}

	doc, err := json.Marshal(struct {
		Patterns []string `json:"patterns"`
		Commands []string `json:"commands"`
		Short    int      `json:"short"`
		Floor    float64  `json:"floor"`
		Ratio    float64  `json:"ratio"`
		Rounds   int      `json:"rounds"`
	}{
		Patterns: patterns,
		Commands: commands,
		Short:    piPatternCostShortLength,
		Floor:    piPatternCostFloor,
		Ratio:    piPatternCostRatio,
		Rounds:   piPatternCostRounds,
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

	started := time.Now()

	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("node did not finish the matches before the timeout, which is the stall the cases exist for: %v\n%s", ctx.Err(), out)
	}

	if err != nil {
		t.Fatalf("node could not compile the patterns or could not run them: %v\n%s", err, out)
	}

	t.Logf("node measured %d patterns over %d commands in %s", len(patterns), len(cases), time.Since(started).Round(time.Millisecond))

	var measured []struct {
		Case    int     `json:"case"`
		Pattern int     `json:"pattern"`
		Short   float64 `json:"short"`
		Long    float64 `json:"long"`
	}

	if err := json.Unmarshal(out, &measured); err != nil {
		t.Fatalf("node answered %q, which is no JSON array of violations: %v", out, err)
	}

	violations := make([]piPatternViolation, 0, len(measured))

	for _, m := range measured {
		if m.Case < 0 || m.Case >= len(cases) || m.Pattern < 0 || m.Pattern >= len(patterns) {
			t.Fatalf("node answered a violation of case %d and pattern %d, which are none of the %d cases and %d patterns it was given: %q",
				m.Case, m.Pattern, len(cases), len(patterns), out)
		}

		violations = append(violations, piPatternViolation{
			kind:     piPatternGrowthKind,
			caseName: cases[m.Case].name,
			pattern:  patterns[m.Pattern],
			short:    m.Short,
			long:     m.Long,
		})
	}

	// STUB (issue #866): the coder answers the pairs it re-measured and judged here, the ones above the floor whose ratio
	// it read with the exceptions left out, and adds the pass over each case's whole list that reports a total violation.
	// measured is the one part of the answer the measurement already has.
	return piPatternCheck{violations: violations, measured: len(patterns) * len(cases)}
}

// piQuadraticPatternsScript is piQuadraticPatterns' measurement in node: every pattern over each whole command, a pair
// above the floor measured best-of-rounds at the short length and whole, alternating, and one entry per pair whose
// best times are a violation. Each pattern runs once over an empty string first, so no first
// match pays for the compilation of the pattern rather than for the command.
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

const violation = (short, long) => long > doc.floor && long / short > doc.ratio;

const violations = [];
doc.commands.forEach((long, c) => {
	const short = long.slice(0, doc.short);
	patterns.forEach((pattern, p) => {
		if (time(pattern, long) <= doc.floor) {
			return;
		}
		let bestShort = Infinity;
		let bestLong = Infinity;
		for (let round = 0; round < doc.rounds; round++) {
			bestShort = Math.min(bestShort, time(pattern, short));
			bestLong = Math.min(bestLong, time(pattern, long));
		}
		if (violation(bestShort, bestLong)) {
			violations.push({ case: c, pattern: p, short: bestShort, long: bestLong });
		}
	});
});

process.stdout.write(JSON.stringify(violations));
`

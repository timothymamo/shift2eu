// Pins the verdict of the deny-list patterns' cost check: a pattern whose cost grows with the square of the command's
// length is a violation, a linear one is not, and the measure is the growth between two lengths of the same command
// rather than the time one run takes (issue #866).
//
// TestPiEnvDenyListsFollowTheCommandsAtThirtyTwoKilobytes (pienvdenyreviewer_test.go) bounded the wall-clock time all
// patterns of .pi/deny-env-printing.json together took over a 32 KiB command at 1000 ms. That bound is what a linear
// pattern reaches under load with no pattern changed: CI run 47290752686 (a gh digest bump, subtest git_repeated) took
// 1090 ms, and two local make check runs of two units on 2026-12-04 took 1080 to 1325 ms, both passing when run alone.
// What the bound is there to catch is a pattern whose cost grows with the square of the command's length - the prefix
// patterns with a run of optional groups before a word, the systemctl and make patterns with their repeated separators
// - and that cost is a ratio of two lengths of the same command, not a time: a quadratic pattern grows sixteenfold
// from 8 KiB to 32 KiB, a linear one fourfold, and the machine's load leaves the ratio of the best runs alone.
//
// piQuadraticPatterns measures that ratio per pattern and per case in CPU time, re-measures a pair above a floor
// best-of-N at both lengths before it reads the ratio, and keeps one loose absolute backstop for a pattern that is
// slow at the bound alone; the cost test asks it for both lists (issue #866). The test below pins its verdict on
// patterns written for the purpose: the pattern of a quadratic scan is a violation, and the patterns that stay linear
// over the same command are not, the expensive one included, which load has to leave alone.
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

// TestPiQuadraticPatternCheckRefusesAQuadraticPattern pins piQuadraticPatterns' verdict per pattern: an unanchored run
// of quotes before a letter scans the rest of a run of single quotes from every start position, so its cost grows
// sixteenfold from the case's command cut at 8 KiB to all of it, where a linear pattern's grows fourfold, and the check
// has to report it.
// The same pattern anchored, a bare letter, and a pattern whose cost is large but doubles with the length have to come
// back as no violation: the first two stay under piPatternCostFloor, where the check measures nothing, and the last one
// is exactly the linear pattern whose 32 KiB time grew to seconds under load without a pattern changing (issue #866).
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
			// A linear pattern whose cost is above piPatternCostFloor: it compares two thousand quotes at every start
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

				// The two times are the measurement the verdict rests on: the case's command cut at 8 KiB
				// (piPatternCostShortLength) and all of it, node's best of several runs. A violation with no time, or with
				// the longer command the faster of the two, is a measurement taken the wrong way round, and its verdict says
				// nothing about a quadratic pattern.
				if violation.short <= 0 || violation.long <= 0 {
					t.Errorf("the check reports the pattern %q with %v ms over the command cut at 8 KiB and %v ms over all 32 KiB: both times are node's, so both are positive, and a report that carries none of the measurement cannot be checked against the growth the check is about (issue #866)",
						violation.pattern, violation.short, violation.long)

					continue
				}

				if violation.long <= violation.short {
					t.Errorf("the check reports the pattern %q with %v ms over the command cut at 8 KiB and %v ms over all 32 KiB, which is no growth: the command at 32 KiB is the one at 8 KiB repeated four times, so a pattern of any cost takes longer over it, and the two times the wrong way round are the measurement's own bug (issue #866)",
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
// milliseconds of the process's CPU time, which is what keeps a loaded machine from reading a linear pattern as a
// quadratic one.
type piPatternViolation struct {
	caseName string
	pattern  string
	short    float64 // best-of-N CPU ms over the command cut at piPatternCostShortLength (8 KiB)
	long     float64 // best-of-N CPU ms over the whole command (32 KiB)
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
	// the square of the length, the gh auth status token pattern over "gh auth status repeated" (about 42 ms at 32 KiB,
	// a ratio of 4.2 from 16 KiB, on 2026-12-04): it is why the floor is not lower, and it stays under half the floor.
	piPatternCostFloor = 100.0

	// piPatternCostRatio is the growth from piPatternCostShortLength to 32 KiB above which a pair is quadratic: a
	// linear pattern grows fourfold, a quadratic one sixteenfold, and 8 is their geometric middle. Measured on the VM
	// with twelve matches on three CPUs, best of five: the check's own linear row 3.8 to 5.1, its quadratic row 11.8
	// to 16.2, so each side keeps a margin of more than 1.4 times.
	piPatternCostRatio = 8.0

	// piPatternCostCeiling is the 32 KiB time, in milliseconds, one pattern may take alone whatever its growth: the
	// loose backstop for a pattern that is linear but slow at the bound. It is five times the bound the whole list
	// had before issue #866 (1000 ms, which a linear list reached under load), for one pattern and on its best run, so
	// no load reaches it, and still under the 9 s the auditor measured for the quadratic reviewer patterns of issue
	// #777.
	piPatternCostCeiling = 5000.0

	// piPatternCostRounds is how many times a pair above the floor is measured at both lengths, alternating, before
	// its ratio is read: load only adds time, so the best of five runs at each length is close to the pattern's own
	// cost whichever run the load hit, and the extra runs stay with the few pairs above the floor (about two seconds
	// for a quadratic pattern, none for today's list).
	piPatternCostRounds = 5
)

// piQuadraticPatterns returns, for every case, the patterns whose cost over the case's command grows with the square of
// its length, as a violation each; an empty result means every pattern stays linear. A pattern whose best 32 KiB time
// is over piPatternCostCeiling is a violation too, whatever its growth.
//
// One node process times every pattern over each case's whole 32 KiB command, in the process's CPU time around the
// match alone, compiling the patterns as the extension does (`new RegExp`). A pair whose time is above
// piPatternCostFloor is suspicious, and is measured piPatternCostRounds times at both lengths, the command cut at
// piPatternCostShortLength and whole; it is reported, with its best times, when the best 32 KiB time is still above
// the floor and either the ratio of the two best times is above piPatternCostRatio or the best 32 KiB time is above
// piPatternCostCeiling (issue #866). The ratio is never read from a single run: a short run the load slowed would
// make a quadratic pair look linear and skip it.
// A quadratic pattern still has to finish within the process's timeout: the stall the check exists for fails it there.
func piQuadraticPatterns(t *testing.T, nodePath string, patterns []string, cases []piPatternCost) []piPatternViolation {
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
		Ceiling  float64  `json:"ceiling"`
		Rounds   int      `json:"rounds"`
	}{
		Patterns: patterns,
		Commands: commands,
		Short:    piPatternCostShortLength,
		Floor:    piPatternCostFloor,
		Ratio:    piPatternCostRatio,
		Ceiling:  piPatternCostCeiling,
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
			caseName: cases[m.Case].name,
			pattern:  patterns[m.Pattern],
			short:    m.Short,
			long:     m.Long,
		})
	}

	return violations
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

const violation = (short, long) => long > doc.floor && (long / short > doc.ratio || long > doc.ceiling);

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

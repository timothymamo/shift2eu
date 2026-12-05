// Pins the growth verdict of the cost check's reference on its own, without node and without timing (issue #893, the
// audit's N1): it reads piReferenceGrowthIsLinear alone, where pienvdenycost_test.go's cost test measures the growth on
// the machine it runs on and fails or passes on that measurement, and holds piPatternCostRounds at the odd count that
// verdict's estimator needs.
package architecture_test

import (
	"math"
	"testing"
)

// TestPiPatternCostRoundsIsOdd pins that the rounds the reference's growth is measured over stay an odd count. The
// reference's growth is the median of piPatternCostRounds per-round ratios, each round timing the cut and the whole
// subject back to back, and the node script's median keeps only the middle of an odd count: with an even count it would
// silently take the upper middle of the sorted ratios, the larger of the two middle ones, and every bound of the check
// is read in that growth's units (issue #893).
func TestPiPatternCostRoundsIsOdd(t *testing.T) {
	t.Parallel()

	if piPatternCostRounds%2 == 0 {
		t.Fatalf("piPatternCostRounds = %d, want an odd count: the reference's growth is the median of that many per-round ratios, and the cost check's median keeps only the middle of an odd count, so an even count would silently take the upper middle of the sorted ratios and move the growth, and every bound read in its units, without a word (issue #893)",
			piPatternCostRounds)
	}
}

// TestPiReferenceGrowthIsLinear pins the verdict the cost check reads the reference's own growth with: a linear match
// makes 400 steps a start position and grows about fourfold from piPatternCostShortLength to
// piPatternCostReferenceLength, a quadratic one about sixteenfold. The verdict is held to accepting what a linear
// match measures on a calm or a loaded machine, and refusing what lies past the geometric middle (8) toward a
// quadratic 16, or below 2 (the audit's N1): a node whose engine runs the reference otherwise would move the floor,
// the total and every ceiling in its units, silently.
func TestPiReferenceGrowthIsLinear(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		growth float64 // the reference's measured growth from piPatternCostShortLength to piPatternCostReferenceLength
		want   bool    // whether the check may read its bounds on that measurement
		// why says what the measurement is and why that verdict follows from it: the failure message carries it, so a
		// verdict that moves says what the growth measured, not only which number differed.
		why string
	}{
		{
			name:   "a linear match on a calm machine",
			growth: 4.1,
			want:   true,
			why:    "a linear match makes 400 steps a start position, so four times the subject is about four times the time (4.1 measured on the VM, issue #866)",
		},
		{
			name:   "a linear match under three units' make checks",
			growth: 6.21,
			want:   true,
			why:    "issue #893 measured 6.21 twice under the load of three make check runs, with no pattern or engine changed, and load can add more CPU time to the longer run than to the shorter one",
		},
		{
			name: "the upper bound itself",
			// The literal duplicates piPatternCostReferenceGrowthHigh on purpose: widening the bound has to touch this
			// table, so the verdict cannot move without a case saying so.
			growth: 8,
			want:   true,
			why:    "eight times is a linear match's fourfold growth inflated twofold, the margin the bound argues for, and a growth on the bound is one the check accepts",
		},
		{
			name:   "just above the upper bound",
			growth: 8.01,
			want:   false,
			why:    "just above the upper bound: eight times is where the linear match's margin ends, and 8.01 is past it",
		},
		{
			name:   "a quadratic match",
			growth: 16,
			want:   false,
			why:    "a quadratic match grows sixteenfold where a linear one grows fourfold, so an engine that runs the reference so runs it otherwise than the match it was chosen as",
		},
		{
			name:   "a quadratic match deflated by a quarter",
			growth: 12,
			want:   false,
			why:    "a quadratic match's 16 deflated by a quarter is 12, the margin the bound of 8 leaves load or noise, and a growth that far over a linear match's is no linear match's either",
		},
		{
			name:   "no growth at all",
			growth: 1.0,
			want:   false,
			why:    "a match the engine does not run over the subject takes as long over the whole subject as over a quarter of it, and no reference unit stands for the machine's speed then",
		},
		{
			name: "the lower bound itself",
			// The literal duplicates piPatternCostReferenceGrowthLow on purpose: narrowing the bound has to touch this
			// table, so the verdict cannot move without a case saying so.
			growth: 2,
			want:   true,
			why:    "the lower bound is a linear fourfold growth halved, the same factor the upper bound sits above it, and a growth on the bound is one the check accepts",
		},
		{
			name:   "just below the lower bound",
			growth: 1.9,
			want:   false,
			why:    "the lower bound sits the same factor below a linear match's 4 as the upper one sits above it, and a growth of 1.9 is below it, so the check refuses it as it refuses no growth at all",
		},
		{
			name:   "no measurement at all",
			growth: math.NaN(),
			want:   false,
			why:    "a reference the check never timed has no growth, and the verdict has to fail closed: a bound written as !(growth < low || growth > high) would accept it",
		},
		{
			name:   "a cut time of zero",
			growth: math.Inf(1),
			want:   false,
			why:    "a short run timed at zero divides the long run's time by zero and the growth is infinite, and no reference unit stands for the machine's speed then",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := piReferenceGrowthIsLinear(tc.growth)

			if got == tc.want {
				return
			}

			wanted := "read its bounds on it"
			if !tc.want {
				wanted = "refuse to read its bounds on it"
			}

			t.Fatalf("piReferenceGrowthIsLinear(%.2f) = %t, want %t: node's reference %q grew %.2f times from %d characters to %d, and %s; the verdict is held to accepting what a linear match measures on a calm or a loaded machine, between %.0f and %.0f, and to refusing what lies past %.0f toward a quadratic match's 16, or below %.0f, since every bound of the check is in the reference's units: a verdict the other way fails make check on a measurement of the machine, or lets an engine that runs the reference non-linearly move every bound with it, silently, so the check must %s (issue #893, the audit's N1)",
				tc.growth, got, tc.want, piPatternCostReference, tc.growth, piPatternCostShortLength, piPatternCostReferenceLength, tc.why,
				piPatternCostReferenceGrowthLow, piPatternCostReferenceGrowthHigh, piPatternCostReferenceGrowthHigh, piPatternCostReferenceGrowthLow, wanted)
		})
	}
}

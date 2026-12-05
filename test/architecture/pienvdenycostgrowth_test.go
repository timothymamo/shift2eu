// Pins the growth verdict of the cost check's reference on its own, without node and without timing: the reference
// pattern (piPatternCostReference) has to stay the linear match every bound of the check is measured in, so a growth
// from piPatternCostShortLength to piPatternCostReferenceLength that a linear match answers - noise of a loaded
// machine included - is accepted, and one only a quadratic match reaches, or one no match at all reaches, is refused
// (issue #893, the audit's N1).
//
// It reads piReferenceGrowthIsLinear alone: pienvdenycost_test.go's cost test measures the growth in node on the
// machine it runs on and fails or passes on that measurement, which under the load of several make check runs took
// 6.21 twice, while this test fixes the verdict itself on both sides of it.
package architecture_test

import "testing"

// TestPiReferenceGrowthIsLinear pins the verdict the cost check reads the reference's own growth with: a linear match
// makes 400 steps a start position and grows about fourfold from piPatternCostShortLength to
// piPatternCostReferenceLength, a quadratic one about sixteenfold, so the accepted range has to carry the linear
// match's growth under the load of a busy machine (6.21 measured on the VM on 2026-12-05, issue #893) and still refuse
// everything a linear match cannot produce, quadratic growth included (the audit's N1): a node whose engine runs the
// reference otherwise would move the floor, the total and every ceiling in its units, silently.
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
			why:    "load only adds CPU time, and it added it to the whole subject more than to the cut one; issue #893 measured 6.21 twice under the load of three make check runs, with no pattern or engine changed",
		},
		{
			name:   "a quadratic match",
			growth: 16,
			want:   false,
			why:    "a quadratic match grows sixteenfold where a linear one grows fourfold, so an engine that runs the reference so runs it otherwise than the match it was chosen as",
		},
		{
			name:   "no growth at all",
			growth: 1.0,
			want:   false,
			why:    "a match the engine does not run over the subject takes as long over the whole subject as over a quarter of it, and no reference unit stands for the machine's speed then",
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

			t.Fatalf("piReferenceGrowthIsLinear(%.2f) = %t, want %t: node's reference %q grew %.2f times from %d characters to %d, and %s; the check must %s, since every bound of the check is in the reference's units: a verdict the other way fails make check on a measurement of the machine, or lets an engine that runs the reference non-linearly move every bound with it, silently (issue #893, the audit's N1)",
				tc.growth, got, tc.want, piPatternCostReference, tc.growth, piPatternCostShortLength, piPatternCostReferenceLength, tc.why, wanted)
		})
	}
}

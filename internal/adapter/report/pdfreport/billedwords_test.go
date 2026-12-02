package pdfreport_test

// The billed count and size the Monthly estimate cell adds (ADR 0055), pinned at
// the words level: hand-built verdicts, no laid-out document and no golden, as
// the Markdown report pins the same words.

import (
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/catalog"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// billedWordsSize is the type size the cell is rendered at; the words do not
// depend on it.
const billedWordsSize = 9

// countOf returns v as an inventory count.
func countOf(v int) *int { return &v }

// billedVerdict returns a verdict on a cache resource of size, with the estimate
// e, the way an assessment holds one: exactly what the Monthly estimate cell
// reads.
func billedVerdict(size *inventory.Size, e estimate.Estimate) assessment.Verdict {
	return assessment.Verdict{
		Resource: inventory.Resource{
			ID:       "resource-example",
			RawType:  "AWS::ElastiCache::CacheCluster",
			Category: taxonomy.CacheRedis,
			Region:   "eu-west-1",
			Size:     size,
		},
		Estimate: &e,
	}
}

// TestEstimateCellBilledWords pins the four wordings ADR 0055 puts in the PDF's
// Monthly estimate cell, as the Markdown report words them: "the offering runs
// exactly N", "the offering's minimum", "the offering's maximum; the resource has
// N" and the minimum billed size, with one node in the singular. The note follows
// the count the report assumed and comes before the hours note; an estimate with
// no billing rule leaves the cell as it was.
func TestEstimateCellBilledWords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		size *inventory.Size
		set  func(*estimate.Estimate)
		want string
	}{
		{
			name: "an offering that runs exactly two nodes",
			size: &inventory.Size{MemoryGiB: sized(8), Count: countOf(1)},
			set: func(e *estimate.Estimate) {
				e.BilledCount, e.NodeCount = 2, catalog.NodeCount{Min: 2, Max: 2}
			},
			want: "€40.88 (billed at 2 nodes: the offering runs exactly 2) (730 hours assumed)",
		},
		{
			name: "an offering that bills at least three nodes",
			size: &inventory.Size{MemoryGiB: sized(8), Count: countOf(1)},
			set: func(e *estimate.Estimate) {
				e.BilledCount, e.NodeCount = 3, catalog.NodeCount{Min: 3, Max: 7}
			},
			want: "€40.88 (billed at 3 nodes: the offering's minimum) (730 hours assumed)",
		},
		{
			// The target runs two nodes and the resource has three, so the cell
			// says which of the two numbers the offering's is.
			name: "an offering billed at its maximum, with the resource's three",
			size: &inventory.Size{MemoryGiB: sized(8), Count: countOf(3)},
			set: func(e *estimate.Estimate) {
				e.BilledCount, e.NodeCount = 2, catalog.NodeCount{Min: 2, Max: 2}
			},
			want: "€40.88 (billed at 2 nodes: the offering's maximum; the resource has 3) (730 hours assumed)",
		},
		{
			name: "a maximum of one node is singular",
			size: &inventory.Size{MemoryGiB: sized(8), Count: countOf(2)},
			set: func(e *estimate.Estimate) {
				e.BilledCount, e.NodeCount = 1, catalog.NodeCount{Min: 1, Max: 1}
			},
			want: "€40.88 (billed at 1 node: the offering's maximum; the resource has 2) (730 hours assumed)",
		},
		{
			name: "a minimum billed size",
			size: &inventory.Size{StorageGiB: sized(50)},
			set: func(e *estimate.Estimate) {
				e.BilledStorageGiB = 250
				e.HoursAssumed = false
				e.Plan = nil
				e.Breakdown = estimate.Breakdown{Storage: e.Monthly}
			},
			want: "€40.88 (billed at 250 GiB: the offering's minimum)",
		},
		{
			// The billed count follows the count the report had to assume.
			name: "the billed count follows the assumed count",
			size: &inventory.Size{MemoryGiB: sized(8)},
			set: func(e *estimate.Estimate) {
				e.CountAssumed = true
				e.BilledCount, e.NodeCount = 2, catalog.NodeCount{Min: 2, Max: 2}
			},
			want: "€40.88 (count assumed 1) (billed at 2 nodes: the offering runs exactly 2) (730 hours assumed)",
		},
		{
			name: "no billing rule leaves the cell as it was",
			size: &inventory.Size{MemoryGiB: sized(8), Count: countOf(1)},
			set:  func(*estimate.Estimate) {},
			want: "€40.88 (730 hours assumed)",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			e := estimate.Estimate{
				Region:       testutil.PricedDefaultRegion,
				Estimated:    true,
				Offering:     "Example Cache",
				Monthly:      estimate.FromAmount(408800),
				Breakdown:    estimate.Breakdown{Plan: estimate.FromAmount(408800)},
				HoursAssumed: true,
			}
			test.set(&e)

			if got := pdfreport.EstimateCellWords(billedWordsSize, billedVerdict(test.size, e)); got != test.want {
				t.Errorf("the Monthly estimate cell = %q, want %q", got, test.want)
			}
		})
	}
}

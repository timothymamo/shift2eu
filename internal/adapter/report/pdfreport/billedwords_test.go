package pdfreport_test

// The billed count and size the Monthly estimate cell adds (ADR 0055), pinned at
// the words level: hand-built verdicts, no laid-out document and no golden, as
// the Markdown report pins the same words.

import (
	"strings"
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

// billedCaseWords renders the Monthly estimate cell of a cache resource of size,
// whose estimate the test sets up on.
func billedCaseWords(t *testing.T, size *inventory.Size, set func(*estimate.Estimate)) string {
	t.Helper()

	e := estimate.Estimate{
		Region:       testutil.PricedDefaultRegion,
		Estimated:    true,
		Offering:     "Example Cache",
		Monthly:      estimate.FromAmount(408800),
		Breakdown:    estimate.Breakdown{Plan: estimate.FromAmount(408800)},
		HoursAssumed: true,
	}
	set(&e)

	return pdfreport.EstimateCellWords(billedWordsSize, billedVerdict(size, e))
}

// billedCellWordsFile is the golden file of the words a Monthly estimate cell adds
// for the billing cases of ADR 0055, shared with the Markdown report's test: each
// reporter words the note in its own code, and both must give the same words,
// which one file both read keeps from drifting (the review of #557 and #558).
// Update it with -update in one package, then run the other package without it.
const billedCellWordsFile = "../testdata/billed-cell-words.golden"

// TestEstimateCellBilledWords pins the four wordings ADR 0055 puts in the PDF's
// Monthly estimate cell, as the Markdown report words them: "the offering runs
// exactly N", "the offering's minimum", "the offering's maximum; the resource has
// N" and the minimum billed size -- the offering's for a resource priced by its
// size, the plan's own for one priced by a plan (issue #817) -- with one node in
// the singular. A count and a plan's minimum billed together share one
// parenthesis, the count note first, joined by "; " (issue #817, item 2b). The
// note follows the count the report assumed and comes before the hours note; an
// estimate with no billing rule leaves the cell as it was.
//
// It also holds the cells to the words file both reporters read, so the same
// verdicts worded by the Markdown report's cell must give these bytes.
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
			// A plan's own minimum, not the offering's: UpCloud sells its database
			// plans with no less than 10, 80 or 500 GiB whichever size the
			// resource asks for, so an estimate that chose a plan names the plan
			// (issue #817, item 2b).
			name: "a plan's own minimum billed size",
			size: &inventory.Size{StorageGiB: sized(50)},
			set: func(e *estimate.Estimate) {
				e.BilledStorageGiB = 80
				e.HoursAssumed = false
				e.Plan = &estimate.Plan{
					Name:           "RED1-XS",
					VCPUs:          4,
					MemoryMilliGiB: 8000,
					Priced:         true,
					Price:          e.Monthly,
				}
			},
			want: "€40.88 (billed at 80 GiB: the plan's minimum)",
		},
		{
			// Both bills, one parenthesis: a node count the offering raises and
			// the plan's own minimum raised together say so after the count note
			// (issue #817, item 2b).
			name: "a billed count and a plan's minimum together",
			size: &inventory.Size{StorageGiB: sized(50), Count: countOf(1)},
			set: func(e *estimate.Estimate) {
				e.BilledCount, e.NodeCount = 2, catalog.NodeCount{Min: 2, Max: 3}
				e.BilledStorageGiB = 80
				e.HoursAssumed = false
				e.Plan = &estimate.Plan{
					Name:           "RED1-XS",
					VCPUs:          4,
					MemoryMilliGiB: 8000,
					Priced:         true,
					Price:          e.Monthly,
				}
			},
			want: "€40.88 (billed at 2 nodes: the offering's minimum; billed at 80 GiB: the plan's minimum)",
		},
		{
			// A count the offering lowers to its maximum and the plan's own
			// minimum, one parenthesis: the count note names the resource's own
			// count, and the size note follows it (issue #817, items 2b and 4).
			name: "a count lowered to the maximum and a plan's minimum together",
			size: &inventory.Size{StorageGiB: sized(5), Count: countOf(5)},
			set: func(e *estimate.Estimate) {
				e.BilledCount, e.NodeCount = 3, catalog.NodeCount{Min: 1, Max: 3}
				e.BilledStorageGiB = 10
				e.HoursAssumed = false
				e.Plan = &estimate.Plan{
					Name:           "rdb.standard.2CPU-8GB",
					VCPUs:          2,
					MemoryMilliGiB: 8000,
					Priced:         true,
					Price:          e.Monthly,
				}
			},
			want: "€40.88 (billed at 3 nodes: the offering's maximum; the resource has 5; billed at 10 GiB: the plan's minimum)",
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

			if got := billedCaseWords(t, test.size, test.set); got != test.want {
				t.Errorf("the Monthly estimate cell = %q, want %q", got, test.want)
			}
		})
	}

	// The same verdicts, cell by cell, as one file: the Markdown report's test
	// compares its own cells with it, so a reporter that changes a word alone fails
	// there or here.
	var words strings.Builder

	for _, test := range tests {
		words.WriteString("# " + test.name + "\n" + billedCaseWords(t, test.size, test.set) + "\n")
	}

	testutil.Golden(t, billedCellWordsFile, []byte(words.String()))
}

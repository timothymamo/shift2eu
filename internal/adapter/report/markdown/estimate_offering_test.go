package markdown_test

// The offering an estimate is on when it is not the verdict's best offering
// (ADR 0055), pinned at the words level: hand-built verdicts, no rendered
// document and no golden. Since ADR 0055 a tied offering's plan may be the one
// the estimate prices, so the Plan cell names that offering beside the plan.

import (
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/markdown"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/catalog"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
)

// planCellVerdict returns a cache verdict whose best offering is best and whose
// estimate is e, the way an assessment holds one: exactly what the Plan cell
// reads.
func planCellVerdict(best string, e *estimate.Estimate) assessment.Verdict {
	return assessment.Verdict{
		Resource: inventory.Resource{
			ID:       "cache-example",
			RawType:  "AWS::ElastiCache::CacheCluster",
			Category: taxonomy.CacheRedis,
			Region:   "eu-west-1",
			Size:     &inventory.Size{MemoryGiB: sized(8), Count: counted(2)},
		},
		Fit:          mapping.Direct,
		BestOffering: best,
		Estimate:     e,
	}
}

// TestPlanCellNamesTheEstimatesOffering pins the Plan cell of an estimate that is
// on another offering than the verdict's best one (ADR 0055): the cell is the
// plan's name and size followed by ", on `<offering>`", so the reader is not left
// with a plan beside an offering that does not sell it. A plan the best offering
// sells, or an estimate that names no offering at all, leaves the cell as it was,
// and an estimate that names no plan says nothing.
func TestPlanCellNamesTheEstimatesOffering(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		best string
		e    *estimate.Estimate
		want string
	}{
		{
			name: "a plan from the best offering is not qualified",
			best: "Example Cache",
			e: &estimate.Estimate{
				Estimated: true,
				Offering:  "Example Cache",
				Plan: &estimate.Plan{
					Name: "CACHE-8", VCPUs: 2, MemoryMilliGiB: 8000,
					Priced: true, Price: estimate.FromAmount(100000),
				},
			},
			want: "`CACHE-8` (2 vCPU, 8 GiB)",
		},
		{
			// The tier that runs two nodes sells the plan, and the best offering
			// is the single-node one: the cell says which offering the plan is
			// from.
			name: "a plan from a tied offering names that offering",
			best: "Example Cache",
			e: &estimate.Estimate{
				Estimated: true,
				Offering:  "Example Cache Multi-node",
				Plan: &estimate.Plan{
					Name: "CACHE-8", VCPUs: 2, MemoryMilliGiB: 8000,
					Priced: true, Price: estimate.FromAmount(100000),
				},
				BilledCount: 2,
				NodeCount:   catalog.NodeCount{Min: 2, Max: 2},
			},
			want: "`CACHE-8` (2 vCPU, 8 GiB), on `Example Cache Multi-node`",
		},
		{
			// A hand-built verdict often leaves the estimate's offering empty,
			// and an empty offering means the plan is the best offering's: the
			// cell says nothing rather than name an offering it does not know.
			name: "an estimate with no offering is taken as on the best offering",
			best: "Example Cache",
			e: &estimate.Estimate{
				Estimated: true,
				Plan: &estimate.Plan{
					Name: "CACHE-8", VCPUs: 2, MemoryMilliGiB: 8000,
					Priced: true, Price: estimate.FromAmount(100000),
				},
			},
			want: "`CACHE-8` (2 vCPU, 8 GiB)",
		},
		{
			// The largest plan is taken from every best candidate, ties
			// included, so it can be a tied offering's too.
			name: "a largest plan from a tied offering names that offering",
			best: "Example Cache",
			e: &estimate.Estimate{
				Reason:   estimate.NoPlanLargeEnough,
				Offering: "Example Cache Multi-node",
				Largest:  &estimate.Plan{Name: "CACHE-L", VCPUs: 4, MemoryMilliGiB: 16000},
			},
			want: "no plan large enough (largest: `CACHE-L`, 4 vCPU, 16 GiB), on `Example Cache Multi-node`",
		},
		{
			// A plan the target sells but publishes no price for in the estimate
			// region is named all the same (reason NoPrice): the reader still
			// sees which offering the plan is from.
			name: "a no-price estimate on a tied offering names that offering",
			best: "Example Cache",
			e: &estimate.Estimate{
				Reason:   estimate.NoPrice,
				Offering: "Example Cache Multi-node",
				Plan:     &estimate.Plan{Name: "CACHE-8", VCPUs: 2, MemoryMilliGiB: 8000},
			},
			want: "`CACHE-8` (2 vCPU, 8 GiB), on `Example Cache Multi-node`",
		},
		{
			name: "a largest plan from the best offering is not qualified",
			best: "Example Cache",
			e: &estimate.Estimate{
				Reason:   estimate.NoPlanLargeEnough,
				Offering: "Example Cache",
				Largest:  &estimate.Plan{Name: "CACHE-L", VCPUs: 4, MemoryMilliGiB: 16000},
			},
			want: "no plan large enough (largest: `CACHE-L`, 4 vCPU, 16 GiB)",
		},
		{
			name: "an estimate that names no plan says nothing",
			best: "Example Cache",
			e:    &estimate.Estimate{Reason: estimate.NoFit},
			want: "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := markdown.PlanCell(planCellVerdict(test.best, test.e)); got != test.want {
				t.Errorf("Plan cell = %q, want %q", got, test.want)
			}
		})
	}
}

package pdfreport_test

// The offering an estimate is on when it is not the verdict's best offering
// (ADR 0055), pinned at the words level for a plan sized in vCPUs and memory:
// hand-built verdicts, no laid-out document and no golden, as the Markdown report
// pins the same words and the registry test beside it pins a storage plan's. Since
// ADR 0055 a tied offering's plan may be the one the estimate prices, so the Plan
// cell names that offering beside the plan.

import (
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
)

// cachePlanVerdict returns a cache verdict whose best offering is best and whose
// estimate is e, the way an assessment holds one: exactly what the Plan cell
// reads.
func cachePlanVerdict(best string, e *estimate.Estimate) assessment.Verdict {
	return assessment.Verdict{
		Resource: inventory.Resource{
			ID:       "cache-example",
			RawType:  "AWS::ElastiCache::CacheCluster",
			Category: taxonomy.CacheRedis,
			Region:   "eu-west-1",
			Size:     &inventory.Size{MemoryGiB: sized(8), Count: countOf(2)},
		},
		BestOffering: best,
		Estimate:     e,
	}
}

// TestPlanCellNamesTheEstimatesOffering pins the Plan cell of a cache estimate
// sized in vCPUs and memory (ADR 0055): a plan the verdict's best offering sells
// leaves the cell as it was, and a plan from a tied offering — which the target
// bills at two nodes, say — ends it with ", on" and that offering, as the
// Markdown report's cell does. A plan shown by the storage it includes is the
// registry test's, beside this one.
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
			want: "CACHE-8 (2 vCPU, 8 GiB)",
		},
		{
			// The plan is the tied offering's, so the cell names it beside the
			// plan rather than leave it under the best offering's name.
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
			},
			want: "CACHE-8 (2 vCPU, 8 GiB), on Example Cache Multi-node",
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
			want: "CACHE-8 (2 vCPU, 8 GiB), on Example Cache Multi-node",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := pdfreport.PlanCellWords(billedWordsSize, cachePlanVerdict(test.best, test.e)); got != test.want {
				t.Errorf("the Plan cell = %q, want %q", got, test.want)
			}
		})
	}
}

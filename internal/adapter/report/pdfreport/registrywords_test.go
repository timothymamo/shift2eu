package pdfreport_test

// The PDF report's registry cells (issue #557, ADR 0055), pinned at the words
// level: hand-built verdicts, no laid-out document and no golden, as the
// Markdown report pins the same words. A registry estimate shows its plan by the
// GiB it includes, and one that is not estimated says why in the same words the
// Markdown report uses.

import (
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
)

// registryVerdict returns a verdict on a registry resource that stores 150 GiB,
// with the estimate e, the way an assessment holds one.
func registryVerdict(e estimate.Estimate) assessment.Verdict {
	return assessment.Verdict{
		Resource: inventory.Resource{
			ID:       "registry-example",
			RawType:  "AWS::ECR::Repository",
			Category: taxonomy.RegistryContainer,
			Region:   "eu-west-1",
			Size:     &inventory.Size{StorageGiB: sized(150)},
		},
		Estimate: &e,
	}
}

// offeredVerdict returns v with best as its best offering, so a test can make
// the estimate's offering differ from it (ADR 0055).
func offeredVerdict(v assessment.Verdict, best string) assessment.Verdict {
	v.BestOffering = best

	return v
}

// TestRegistryPlanCellWords pins the Plan cell of a registry estimate: the plan
// is shown by its name and the GiB it includes, never by the vCPUs and memory a
// registry plan does not state, and a size no plan holds shows the largest plan
// the same way, so the reader sees how far off the images are (ADR 0055). Since
// ADR 0055 a tied offering may be the one whose plan the estimate prices, and the
// cell then names that offering after the plan, as the Markdown report's does; an
// estimate that names no offering is taken as on the best one.
func TestRegistryPlanCellWords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		best string
		e    *estimate.Estimate
		want string
	}{
		{
			name: "a registry plan is shown by the storage it includes",
			best: "Example Container Registry",
			e: &estimate.Estimate{
				Estimated: true,
				Offering:  "Example Container Registry",
				Plan: &estimate.Plan{
					Name:               "S",
					IncludedStorageGiB: 200,
					Priced:             true,
					Price:              estimate.FromAmount(173010),
				},
			},
			want: "S (200 GiB included)",
		},
		{
			// The plan is the tied offering's, so the cell names it beside the
			// plan rather than leave it under the best offering's name.
			name: "a plan from a tied offering names that offering",
			best: "Example Container Registry",
			e: &estimate.Estimate{
				Estimated: true,
				Offering:  "Example Container Registry Premium",
				Plan: &estimate.Plan{
					Name:               "S",
					IncludedStorageGiB: 200,
					Priced:             true,
					Price:              estimate.FromAmount(173010),
				},
			},
			want: "S (200 GiB included), on Example Container Registry Premium",
		},
		{
			// A registry plan the target sells but publishes no price for in the
			// estimate region is named all the same (reason NoPrice): the reader
			// still sees which offering the plan is from.
			name: "a no-price estimate on a tied offering names that offering",
			best: "Example Container Registry",
			e: &estimate.Estimate{
				Reason:   estimate.NoPrice,
				Offering: "Example Container Registry Premium",
				Plan:     &estimate.Plan{Name: "S", IncludedStorageGiB: 200},
			},
			want: "S (200 GiB included), on Example Container Registry Premium",
		},
		{
			// A hand-built verdict often leaves the estimate's offering empty,
			// and an empty offering means the plan is the best offering's: the
			// cell says nothing rather than name an offering it does not know.
			name: "an estimate with no offering is taken as on the best offering",
			best: "Example Container Registry",
			e: &estimate.Estimate{
				Estimated: true,
				Plan: &estimate.Plan{
					Name:               "S",
					IncludedStorageGiB: 200,
					Priced:             true,
					Price:              estimate.FromAmount(173010),
				},
			},
			want: "S (200 GiB included)",
		},
		{
			name: "a size no plan holds shows the largest plan's storage",
			best: "Example Container Registry",
			e: &estimate.Estimate{
				Offering: "Example Container Registry",
				Reason:   estimate.NoPlanLargeEnough,
				Largest:  &estimate.Plan{Name: "L", IncludedStorageGiB: 5120},
			},
			want: "no plan large enough (largest: L, 5120 GiB included)",
		},
		{
			// The largest plan is taken from every best candidate, ties included,
			// so the cell names the tied offering it comes from.
			name: "a largest plan from a tied offering names that offering",
			best: "Example Container Registry",
			e: &estimate.Estimate{
				Offering: "Example Container Registry Premium",
				Reason:   estimate.NoPlanLargeEnough,
				Largest:  &estimate.Plan{Name: "L", IncludedStorageGiB: 5120},
			},
			want: "no plan large enough (largest: L, 5120 GiB included), on Example Container Registry Premium",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			v := offeredVerdict(registryVerdict(*test.e), test.best)

			if got := pdfreport.PlanCellWords(billedWordsSize, v); got != test.want {
				t.Errorf("the Plan cell = %q, want %q", got, test.want)
			}
		})
	}
}

// TestRegistryEstimateCellWords pins the Monthly estimate cell of a registry: the
// amount alone, since a registry takes no count and no hours, and, when it is not
// estimated, the reason in the Markdown report's own words — "size unknown" for a
// registry that gives no size, which the category is now priced by (ADR 0055).
func TestRegistryEstimateCellWords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		e    estimate.Estimate
		want string
	}{
		{
			name: "a registry priced by plan",
			e: estimate.Estimate{
				Estimated: true,
				Offering:  "Example Container Registry",
				Plan: &estimate.Plan{
					Name:               "S",
					IncludedStorageGiB: 200,
					Priced:             true,
					Price:              estimate.FromAmount(173010),
				},
				Monthly:   estimate.FromAmount(173010),
				Breakdown: estimate.Breakdown{Plan: estimate.FromAmount(173010)},
			},
			want: "€17.30",
		},
		{
			name: "a registry priced by the GiB stored",
			e: estimate.Estimate{
				Estimated: true,
				Offering:  "Example Container Registry",
				Monthly:   estimate.Ratio(405, 100),
				Breakdown: estimate.Breakdown{Storage: estimate.Ratio(405, 100)},
			},
			want: "€4.05",
		},
		{
			name: "a size no plan holds",
			e: estimate.Estimate{
				Reason:   estimate.NoPlanLargeEnough,
				Offering: "Example Container Registry",
				Largest:  &estimate.Plan{Name: "L", IncludedStorageGiB: 5120},
			},
			want: "not estimated: no plan large enough",
		},
		{
			name: "a registry without a size",
			e:    estimate.Estimate{Reason: estimate.NoSize},
			want: "not estimated: size unknown",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := pdfreport.EstimateCellWords(billedWordsSize, registryVerdict(test.e)); got != test.want {
				t.Errorf("the Monthly estimate cell = %q, want %q", got, test.want)
			}
		})
	}
}

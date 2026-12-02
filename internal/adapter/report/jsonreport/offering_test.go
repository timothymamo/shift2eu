package jsonreport_test

// The offering an estimate is on when it is not the verdict's best offering
// (ADR 0055), pinned on hand-built assessments: the estimate object's optional
// offering key, its place in both version 3 schema files, and the version 2
// document, which writes no such key.

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/internal/adapter/report/jsonreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/catalog"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// tiedOffering is the offering an estimate is on when it is not the verdict's
// best offering: the two-node tier of the best offering, which sells the plan.
const tiedOffering = "Example Cache Multi-node"

// offeringAssessment is an assessment with six verdicts whose plans the test
// can place on the best offering, on a tied one, or on none (ADR 0055): an
// estimated cache priced by plan and one whose offering the target publishes no
// price for, both on a tied offering, a cache no plan is large enough for, and
// two estimated caches whose estimate is on the best offering, one naming it and
// one leaving it empty, plus a no-price cache on the best offering. Only the
// estimates on another offering than the best one write the key.
func offeringAssessment() assessment.Assessment {
	plan := func() *estimate.Plan {
		return &estimate.Plan{
			Name: "CACHE-8", VCPUs: 2, MemoryMilliGiB: 8000, Priced: true, Price: estimate.FromAmount(100000),
		}
	}

	// sizedPlan is the estimate of a cache whose plan the target bills at two
	// nodes, on offering.
	sizedPlan := func(offering string) *estimate.Estimate {
		return &estimate.Estimate{
			Region:       testutil.PricedDefaultRegion,
			Estimated:    true,
			Offering:     offering,
			Plan:         plan(),
			Monthly:      estimate.FromAmount(200000),
			Breakdown:    estimate.Breakdown{Plan: estimate.FromAmount(200000)},
			HoursAssumed: true,
			BilledCount:  2,
			NodeCount:    catalog.NodeCount{Min: 2, Max: 2},
		}
	}

	// noPrice is the estimate of a cache whose target sells the plan but publishes
	// no price for it in the estimate region: its reason is NoPrice, and it names
	// the plan and the offering all the same, so the document writes the plan and
	// must say whose it is.
	noPrice := func(offering string) *estimate.Estimate {
		return &estimate.Estimate{
			Region:   testutil.PricedDefaultRegion,
			Reason:   estimate.NoPrice,
			Offering: offering,
			Plan:     &estimate.Plan{Name: "CACHE-8", VCPUs: 2, MemoryMilliGiB: 8000},
		}
	}

	resource := func(id string) inventory.Resource {
		return inventory.Resource{
			ID: id, RawType: "AWS::ElastiCache::ReplicationGroup",
			Category: taxonomy.CacheRedis, Region: "eu-west-1",
			Size: &inventory.Size{MemoryGiB: sized(8), Count: counted(2)},
		}
	}

	return assessment.Assessment{
		Target:         reportTarget,
		Snapshot:       testutil.PricedSnapshot(),
		Source:         sourceName,
		EstimateRegion: testutil.PricedDefaultRegion,
		Summary:        assessment.Summary{Direct: 6, Total: 6},
		Verdicts: []assessment.Verdict{
			{
				Resource:     resource("plan-from-tie"),
				Fit:          mapping.Direct,
				BestOffering: "Example Cache",
				Estimate:     sizedPlan(tiedOffering),
			},
			{
				Resource:     resource("plan-from-best"),
				Fit:          mapping.Direct,
				BestOffering: "Example Cache",
				Estimate:     sizedPlan("Example Cache"),
			},
			{
				// A hand-built verdict often leaves the estimate's offering empty,
				// which means the plan is the best offering's: no key either.
				Resource:     resource("plan-with-no-offering"),
				Fit:          mapping.Direct,
				BestOffering: "Example Cache",
				Estimate:     sizedPlan(""),
			},
			{
				Resource:     resource("largest-from-tie"),
				Fit:          mapping.Direct,
				BestOffering: "Example Cache",
				Estimate: &estimate.Estimate{
					Region:   testutil.PricedDefaultRegion,
					Reason:   estimate.NoPlanLargeEnough,
					Offering: tiedOffering,
					Largest: &estimate.Plan{
						Name: "CACHE-L", VCPUs: 4, MemoryMilliGiB: 16000,
						Priced: true, Price: estimate.FromAmount(400000),
					},
				},
			},
			{
				// A plan the target sells but publishes no price for in the estimate
				// region: the document writes the plan, so it must say which offering
				// it comes from, as the estimated case does.
				Resource:     resource("no-price-from-tie"),
				Fit:          mapping.Direct,
				BestOffering: "Example Cache",
				Estimate:     noPrice(tiedOffering),
			},
			{
				Resource:     resource("no-price-from-best"),
				Fit:          mapping.Direct,
				BestOffering: "Example Cache",
				Estimate:     noPrice("Example Cache"),
			},
		},
		Total: &estimate.Total{Monthly: estimate.FromAmount(600000), Estimated: 3, Resources: 6},
	}
}

// TestReportEstimateOffering pins the optional offering key ADR 0055 adds to an
// estimate in schemaVersion 3: the offering the estimate is on, written only when
// it differs from the verdict's best offering, whenever the estimate names a plan
// — an estimated resource, one whose largest plan no plan is large enough for,
// and one the target publishes no price for (reason NoPrice). A plan the best
// offering sells, or an estimate that names no offering at all, writes no key, so
// a reader of an unchanged document finds what it always did, and version 2,
// which predates the key, writes none of it.
func TestReportEstimateOffering(t *testing.T) {
	t.Parallel()

	t.Run("version 3 names the estimate's own offering when it is not the best one", func(t *testing.T) {
		t.Parallel()

		got := renderVersion(t, offeringAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName},
			jsonreport.Version3)
		checkDocument(t, got)

		// The version 3 schema declares the key and allows no other, so this
		// also pins that a reader of the document finds it there.
		checkDocumentAgainstSchema(t, got, "assessment-v3.schema.json")

		document := decodeJSON(t, got)

		if diff := cmp.Diff(float64(3), valueAt(t, document, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		for _, id := range []string{"plan-from-tie", "no-price-from-tie", "largest-from-tie"} {
			t.Run(id, func(t *testing.T) {
				t.Parallel()

				at := extend(resourceIndex(t, document, id), "estimate")

				if diff := cmp.Diff(tiedOffering, valueAt(t, document, extend(at, "offering")...)); diff != "" {
					t.Errorf("%q estimate offering mismatch (-want +got):\n%s", id, diff)
				}
			})
		}
	})

	t.Run("a plan the best offering sells writes no key", func(t *testing.T) {
		t.Parallel()

		got := renderVersion(t, offeringAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName},
			jsonreport.Version3)
		checkDocument(t, got)

		document := decodeJSON(t, got)

		for _, id := range []string{"plan-from-best", "plan-with-no-offering", "no-price-from-best"} {
			t.Run(id, func(t *testing.T) {
				t.Parallel()

				keys := objectKeysAt(t, document, extend(resourceIndex(t, document, id), "estimate")...)

				if slices.Contains(keys, "offering") {
					t.Errorf("%q estimate keys = %q, want no offering: the key is written only when the "+
						"estimate is on another offering than the best one", id, keys)
				}
			})
		}
	})

	t.Run("version 2 writes no key", func(t *testing.T) {
		t.Parallel()

		got := render(t, offeringAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName})
		checkDocument(t, got)
		checkDocumentAgainstSchema(t, got, "assessment-v2.schema.json")

		document := decodeJSON(t, got)

		if diff := cmp.Diff(float64(2), valueAt(t, document, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		for _, id := range []string{"plan-from-tie", "no-price-from-tie", "largest-from-tie"} {
			keys := objectKeysAt(t, document, extend(resourceIndex(t, document, id), "estimate")...)

			if slices.Contains(keys, "offering") {
				t.Errorf("%q estimate keys = %q, want no offering: version 2 predates the key", id, keys)
			}
		}
	})
}

// TestReportComparisonEstimateOffering pins that a comparison writes the
// estimate's offering key in its schemaVersion 3 documents too: the comparison
// builds each target's resources and their estimates through its own path, so
// the key is pinned there as the single-target document pins it, and the document
// matches the comparison version 3 schema, which declares it.
func TestReportComparisonEstimateOffering(t *testing.T) {
	t.Parallel()

	c := assessment.Compare([]assessment.TargetAssessment{
		{Key: reportKey, Assessment: offeringAssessment()},
	})

	got := renderComparisonVersion(t, c, analysis.ReportMeta{InventoryName: inventoryFileName}, jsonreport.Version3)
	checkDocument(t, got)

	// The version 3 schema declares the key and allows no other, so this also
	// pins that a reader of the comparison finds it where the single-target
	// document writes it.
	checkDocumentAgainstSchema(t, got, "comparison-v3.schema.json")

	document := decodeJSON(t, got)

	tied := resourceIndexAt(t, document, []any{"targets", 0}, "plan-from-tie")

	if diff := cmp.Diff(tiedOffering, valueAt(t, document, extend(tied, "estimate", "offering")...)); diff != "" {
		t.Errorf("the tied estimate's offering mismatch (-want +got):\n%s", diff)
	}

	best := resourceIndexAt(t, document, []any{"targets", 0}, "plan-from-best")
	keys := objectKeysAt(t, document, extend(best, "estimate")...)

	if slices.Contains(keys, "offering") {
		t.Errorf("the best offering's estimate keys = %q, want no offering: the key is written only when the "+
			"estimate is on another offering than the best one", keys)
	}

	// A plan the target publishes no price for is written all the same, so its
	// offering is named here too.
	unpriced := resourceIndexAt(t, document, []any{"targets", 0}, "no-price-from-tie")

	if diff := cmp.Diff(tiedOffering, valueAt(t, document, extend(unpriced, "estimate", "offering")...)); diff != "" {
		t.Errorf("the no-price estimate's offering mismatch (-want +got):\n%s", diff)
	}

	unpricedBest := resourceIndexAt(t, document, []any{"targets", 0}, "no-price-from-best")

	if keys := objectKeysAt(t, document, extend(unpricedBest, "estimate")...); slices.Contains(keys, "offering") {
		t.Errorf("the best offering's no-price estimate keys = %q, want no offering: the key is written only "+
			"when the estimate is on another offering than the best one", keys)
	}
}

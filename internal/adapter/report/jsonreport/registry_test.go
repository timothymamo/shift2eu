package jsonreport_test

// What a registry.container resource writes in the version 3 document (issue
// #557, ADR 0055): the plan that holds its images, with no vCPUs and no memory,
// and, when it is not estimated, the reason its size is missing rather than the
// reason a category that is never priced gives.

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/internal/adapter/report/jsonreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// registryAssessment is an assessment with two registry.container verdicts: one
// sized, priced by the plan that holds its images, and one that gives no size.
func registryAssessment() assessment.Assessment {
	sized := inventory.Resource{
		ID:       "registry-sized",
		RawType:  "AWS::ECR::Repository",
		Category: taxonomy.RegistryContainer,
		Region:   "eu-west-1",
		Size:     &inventory.Size{StorageGiB: sized(150)},
	}

	unsized := inventory.Resource{
		ID:       "registry-unsized",
		RawType:  "AWS::ECR::Repository",
		Category: taxonomy.RegistryContainer,
		Region:   "eu-west-1",
	}

	estimated := &estimate.Estimate{
		Region:    testutil.PricedDefaultRegion,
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
	}

	notEstimated := &estimate.Estimate{
		Region: testutil.PricedDefaultRegion,
		Reason: estimate.NoSize,
	}

	return assessment.Assessment{
		Target:         reportTarget,
		Snapshot:       testutil.PricedSnapshot(),
		Source:         sourceName,
		EstimateRegion: testutil.PricedDefaultRegion,
		Summary:        assessment.Summary{Direct: 2, Total: 2},
		Verdicts: []assessment.Verdict{
			{
				Resource:     sized,
				Fit:          mapping.Direct,
				BestOffering: "Example Container Registry",
				Estimate:     estimated,
			},
			{
				Resource:     unsized,
				Fit:          mapping.Direct,
				BestOffering: "Example Container Registry",
				Estimate:     notEstimated,
			},
		},
		Total: &estimate.Total{Monthly: estimated.Monthly, Estimated: 1, Resources: 2},
	}
}

// TestReportRegistryEstimate pins the version 3 document's registry estimate: the
// plan writes "vcpus": 0 and "memoryGiB": "0", which the schema allows for a plan
// matched on storage alone, with the GiB it includes and its price; the estimate
// writes the amount and no billed key, because a registry bills by neither a node
// count nor a minimum size; and a registry without a size writes "no-size", the
// reason that tells the reader what to add, not "not-priced". The document matches
// assessment-v3's schema.
func TestReportRegistryEstimate(t *testing.T) {
	t.Parallel()

	got := renderVersion(t, registryAssessment(),
		analysis.ReportMeta{InventoryName: inventoryFileName}, jsonreport.Version3)
	checkDocument(t, got)
	checkDocumentAgainstSchema(t, got, "assessment-v3.schema.json")

	document := decodeJSON(t, got)

	sized := resourceIndex(t, document, "registry-sized")
	plan := extend(sized, "plan")

	tests := []struct {
		name string
		path []any
		want any
	}{
		{name: "the plan's name", path: extend(plan, "name"), want: "S"},
		{name: "the plan's vCPUs", path: extend(plan, "vcpus"), want: float64(0)},
		{name: "the plan's memory", path: extend(plan, "memoryGiB"), want: "0"},
		{name: "the plan's included storage", path: extend(plan, "includedStorageGiB"), want: float64(200)},
		{name: "the plan's price", path: extend(plan, "price"), want: "17.30"},
		{name: "the estimate's amount", path: extend(sized, "estimate", "amount"), want: "17.30"},
		{name: "the estimate's plan part", path: extend(sized, "estimate", "breakdown", "plan"), want: "17.30"},
		{name: "the estimate's storage part", path: extend(sized, "estimate", "breakdown", "storage"), want: "0.00"},
		// A registry takes no count and no hours, so neither was assumed.
		{name: "no count assumed", path: extend(sized, "estimate", "countAssumed"), want: false},
		{name: "no hours assumed", path: extend(sized, "estimate", "hoursAssumed"), want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
				t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
			}
		})
	}

	// A registry bills by neither a node count nor a minimum size, so neither
	// billed key is written (ADR 0055).
	keys := objectKeysAt(t, document, extend(sized, "estimate")...)

	for _, key := range []string{"billedCount", "billedStorageGiB"} {
		if slices.Contains(keys, key) {
			t.Errorf("the registry's estimate keys = %q, want no %s", keys, key)
		}
	}

	unsized := resourceIndex(t, document, "registry-unsized")

	if diff := cmp.Diff("no-size", valueAt(t, document, extend(unsized, "estimate", "reason")...)); diff != "" {
		t.Errorf("the unsized registry's reason mismatch (-want +got):\n%s", diff)
	}

	if diff := cmp.Diff(false, valueAt(t, document, extend(unsized, "estimate", "estimated")...)); diff != "" {
		t.Errorf("the unsized registry's estimated flag mismatch (-want +got):\n%s", diff)
	}
}

package pdfreport_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/catalog"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// The reporter must be usable wherever the use cases expect the two reporter
// ports: the golden files pin its output, these pin the shape of what it
// renders.
var (
	_ analysis.Reporter           = pdfreport.New(versionLine)
	_ analysis.ComparisonReporter = pdfreport.New(versionLine)
)

const (
	// versionLine is what the composition roots pass New: the line shift2eu
	// version prints (internal/version.String). The PDF shows it in every page
	// footer and in About this report, never from a clock or a build stamp of
	// its own.
	versionLine = "shift2eu 0.15.0 (commit 1a2b3c4d5e6f, built 2026-11-25T00:00:00Z)"
	// otherVersionLine is a second version line, so a test can see that the
	// line the PDF shows is the one the constructor took.
	otherVersionLine = "shift2eu 9.9.9 (commit 000000000000, built 2020-01-01T00:00:00Z)"

	// inventoryFileName is the base name of the fixture inventory file.
	inventoryFileName = "inventory.json"
	// sourceName is the source the ordinary fixture inventories were taken from.
	sourceName = "aws"

	// reportTarget, reportSourceURL and reportRetrievedOn are testutil.ReportCatalog's
	// target, its snapshot's source URL and its retrieval date as a UTC calendar
	// date: invented values, so a test can state each of them exactly.
	reportTarget      = "Example Cloud"
	reportSourceURL   = "https://www.example.com/pricing/"
	reportRetrievedOn = "2026-11-13"

	// The keys the comparison fixtures select their targets with: the CLI's keys,
	// lower case and one word, not the catalogs' display names.
	ovhcloudKey = "ovhcloud"
	scalewayKey = "scaleway"
	upcloudKey  = "upcloud"

	// longResourcesCount is how many resources the long-report fixture holds: far
	// more than one A4 page of the resources table holds, so the table breaks
	// inside itself and has to repeat its header row.
	longResourcesCount = 120

	// hostileTarget and hostileOtherTarget are catalog display names full of the
	// PDF's own syntax: unbalanced parentheses, a backslash, an operator that
	// would close a text run, a stream end and a name.
	hostileTarget      = "Evil ) Tj ET (x"
	hostileOtherTarget = "Evil /JavaScript \\ obj"
	// hostileSource is an inventory source full of the same syntax.
	hostileSource = "aws) Tj ET (x"
	// hostileInventoryName is an inventory file name that spells PDF syntax.
	hostileInventoryName = "inv(1) ) Tj ET endstream.pdf"
	// hostileSourceURL is a catalog source URL with the metacharacters the
	// hardened domain still accepts: parentheses, a percent escape that decodes
	// to ordinary text, and a query string. It is shown as text, never as a link.
	hostileSourceURL = "https://example.com/a(b)*c*_d_~e~f?x=1&y=2%60%5B"
	// hostileRegion is a target region that spells PDF syntax.
	hostileRegion = "eu(west)-1"
)

// sized is a given float64, as an inventory size and a monthly cost carry it.
func sized(v float64) *float64 { return &v }

// newInventory builds the only kind of inventory the domain lets through.
func newInventory(tb testing.TB, source string, resources []inventory.Resource) inventory.Inventory {
	tb.Helper()

	inv, err := inventory.New(source, resources)
	if err != nil {
		tb.Fatalf("inventory.New() returned unexpected error: %v", err)
	}

	return inv
}

// renderReport writes the PDF report of a and meta and returns its bytes.
func renderReport(tb testing.TB, a assessment.Assessment, meta analysis.ReportMeta) []byte {
	tb.Helper()

	var out bytes.Buffer
	if err := pdfreport.New(versionLine).Report(tb.Context(), &out, a, meta); err != nil {
		tb.Fatalf("Report() returned unexpected error: %v", err)
	}

	return out.Bytes()
}

// renderReportWithVersion writes the report with the version line given.
func renderReportWithVersion(tb testing.TB, a assessment.Assessment, meta analysis.ReportMeta, line string) []byte {
	tb.Helper()

	var out bytes.Buffer
	if err := pdfreport.New(line).Report(tb.Context(), &out, a, meta); err != nil {
		tb.Fatalf("Report() returned unexpected error: %v", err)
	}

	return out.Bytes()
}

// renderComparison writes the PDF comparison report of c and meta and returns
// its bytes.
func renderComparison(tb testing.TB, c assessment.Comparison, meta analysis.ReportMeta) []byte {
	tb.Helper()

	var out bytes.Buffer
	if err := pdfreport.New(versionLine).ReportComparison(tb.Context(), &out, c, meta); err != nil {
		tb.Fatalf("ReportComparison() returned unexpected error: %v", err)
	}

	return out.Bytes()
}

// estimateResources is the inventory the estimate fixtures assess, the one
// inventory a report has to tell every estimate state apart in:
//
//   - bucket-storage is storage.object, priced by the stored GiB;
//   - cluster-small is kubernetes.managed with a plan and a fixed fee;
//   - server-small and worker-jobs are compute.vm on the smallest plan;
//   - server-huge is compute.vm larger than the largest plan, so it has no plan
//     large enough;
//   - legacy-nosize is compute.vm without a size, so its size is unknown;
//   - function-orders is serverless.function, which is priced by usage;
//   - queue-jobs is messaging.queue, which no offering serves, so it is blocked
//     and has no estimate, and worker-jobs depends on it and is a replica of
//     server-small, so it carries relations and an "affected by" note.
//
// Three workloads are named, one of them without a source cost for all of its
// resources, and the resources without a workload are the "No workload" group.
// The monthly costs are in two currencies, so no report converts one into the
// other.
func estimateResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:           "bucket-storage",
			RawType:      "AWS::S3::Bucket",
			Category:     taxonomy.StorageObject,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Size:         &inventory.Size{StorageGiB: sized(50000)},
			Workload:     "shop",
			MonthlyCost:  &inventory.Cost{Amount: sized(2400), Currency: "EUR"},
		},
		{
			ID:           "cluster-small",
			RawType:      "Scaleway::Kubernetes::Cluster",
			Category:     taxonomy.KubernetesManaged,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.Autoscaling},
			Size:         &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2)},
			Workload:     "shop",
			MonthlyCost:  &inventory.Cost{Amount: sized(40), Currency: "USD"},
		},
		{
			ID:       "function-orders",
			RawType:  "AWS::Lambda::Function",
			Category: taxonomy.ServerlessFunction,
			Region:   "eu-west-1",
			Workload: "orders",
		},
		{
			ID:           "legacy-nosize",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Workload:     "orders",
			MonthlyCost:  &inventory.Cost{Amount: sized(1200), Currency: "USD"},
		},
		{
			ID:       "queue-jobs",
			RawType:  "AWS::SQS::Queue",
			Category: taxonomy.MessagingQueue,
			Region:   "eu-west-1",
			Workload: "orders",
		},
		{
			ID:           "server-huge",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Size:         &inventory.Size{VCPUs: sized(16), MemoryGiB: sized(64)},
			MonthlyCost:  &inventory.Cost{Amount: sized(200), Currency: "USD"},
		},
		{
			ID:           "server-small",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Size:         &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2)},
			Workload:     "shop",
			MonthlyCost:  &inventory.Cost{Amount: sized(15), Currency: "EUR"},
		},
		{
			ID:           "worker-jobs",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Size:         &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2)},
			Workload:     "orders",
			Relations: []inventory.Relation{
				{Type: inventory.DependsOn, Target: "queue-jobs"},
				{Type: inventory.ReplicaOf, Target: "server-small"},
			},
		},
	}
}

// estimateAssessment assesses the estimate fixture against the report fixture
// catalog, with estimates on or off, in the region given (empty for the
// catalog's default for estimates).
func estimateAssessment(tb testing.TB, region string, estimate bool) assessment.Assessment {
	tb.Helper()

	return assessment.AssessWith(newInventory(tb, sourceName, estimateResources()),
		testutil.ReportCatalog(tb), assessment.Options{Region: region, Estimate: estimate})
}

// nonePricedResources is an inventory the report prices none of, with estimates
// on: a serverless function, which the catalog prices by usage, and a messaging
// queue, which no offering serves, so the report's monthly total is none of two
// resources and its amount is never €0.00 (PRD #584 milestone 1b, F4).
func nonePricedResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:       "function-orders",
			RawType:  "AWS::Lambda::Function",
			Category: taxonomy.ServerlessFunction,
			Region:   "eu-west-1",
		},
		{
			ID:       "queue-jobs",
			RawType:  "AWS::SQS::Queue",
			Category: taxonomy.MessagingQueue,
			Region:   "eu-west-1",
		},
	}
}

// partlyPricedResources is an inventory the report prices one of two resources
// of, with estimates on: a compute instance on the catalog's smallest plan, and
// a serverless function, which it prices by usage (PRD #584 milestone 1b, F4).
func partlyPricedResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:           "server-small",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Size:         &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2)},
		},
		{
			ID:       "function-orders",
			RawType:  "AWS::Lambda::Function",
			Category: taxonomy.ServerlessFunction,
			Region:   "eu-west-1",
		},
	}
}

// workloadResources is the inventory the workloads fixture assesses: two named
// workloads plus the resources that name none, so the report has a Workloads
// section with a "No workload" group.
func workloadResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:       "orders-1",
			RawType:  "AWS::EC2::Instance",
			Category: taxonomy.ComputeVM,
			Region:   "eu-west-1",
			Workload: "orders",
		},
		{
			ID:       "orders-2",
			RawType:  "AWS::SQS::Queue",
			Category: taxonomy.MessagingQueue,
			Region:   "eu-west-1",
			Workload: "orders",
		},
		{
			ID:       "shop-1",
			RawType:  "AWS::EC2::Instance",
			Category: taxonomy.ComputeVM,
			Region:   "eu-west-1",
			Workload: "shop",
		},
		{
			ID:       "spare-1",
			RawType:  "AWS::CloudFormation::CustomResource",
			Category: taxonomy.Unclassified,
			Region:   "eu-west-1",
		},
	}
}

// longResources is the inventory of the long report: resources of one compute
// category with IDs that sort into the drawing order, enough of them to break
// the resources table across several pages.
func longResources() []inventory.Resource {
	resources := make([]inventory.Resource, 0, longResourcesCount)

	for i := range longResourcesCount {
		resources = append(resources, inventory.Resource{
			ID:           fmt.Sprintf("instance-%c-%04d", 'a'+i%26, i),
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Size:         &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2)},
		})
	}

	return resources
}

// paddedResources is the inventory of the heading-near-the-page-bottom fixtures:
// count resources of one compute category, all of them in one workload, so the
// report holds a resources table whose every row is one line and the sections
// under it, Workloads and Resource details included, move down the page by one
// table line (13 pt) per resource. A sweep over count walks each of those
// headings through every position above the bottom margin, the last thirty-six
// points of a page included.
func paddedResources(count int) []inventory.Resource {
	resources := make([]inventory.Resource, 0, count)

	for i := range count {
		resources = append(resources, inventory.Resource{
			ID:           fmt.Sprintf("instance-%04d", i),
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Workload:     "shop",
		})
	}

	return resources
}

// deepRowResources is the inventory of the heading-near-the-page-bottom fixture's
// table variant: one resource whose ID wraps the resources table's first row onto
// three lines, so the table asks for its header row and three lines (43 pt) where
// the writer reserves 36 pt under the heading above it. Padding the inventory file
// name then moves that heading down towards the foot of the first page.
func deepRowResources() []inventory.Resource {
	return []inventory.Resource{{
		ID:           "instance-" + strings.Repeat("x", 72),
		RawType:      "AWS::EC2::Instance",
		Category:     taxonomy.ComputeVM,
		Region:       "eu-west-1",
		Capabilities: []taxonomy.Capability{taxonomy.IPv6},
	}}
}

// paddedInventoryName returns an inventory file name of length bytes: the report
// shows it on the facts line under the title, in Courier, which wraps the name
// into one more line about every ninety-one characters, twelve points of body
// leading each. A sweep over lengths that adds a line at a time therefore moves
// the Summary and Resources headings below it down the page twelve points a step,
// and twelve shares no factor with the nine points a level-1 heading followed by a
// table needs over what the writer reserves for it.
func paddedInventoryName(length int) string {
	const suffix = ".json"

	return "inv-" + strings.Repeat("x", length-len("inv-")-len(suffix)) + suffix
}

// polishResources is the inventory of the polish round's grouping fixtures: two
// resources of a direct fit and eight of a partial or none fit, so its report
// holds a blockers box and a required-changes box that each group two issues, and
// three workload cards that group their own:
//
//   - bucket-a is storage.object with ipv6, which the fixture catalog's object
//     offering offers, so it is direct;
//   - fn-a is serverless.function without capabilities, so it is direct;
//   - k8s-a is kubernetes.managed with node-high-availability, which its
//     offering lacks, so it is partial;
//   - vm-a is compute.vm with node-high-availability, which the compute offering
//     lacks, so it is partial;
//   - vm-b is compute.vm with dnssec and udp, which the compute offering lacks,
//     so it is partial with two missing capabilities;
//   - queue-a is messaging.queue, which no offering serves, so it is none;
//   - topic-a is messaging.topic, which no offering serves, so it is none;
//   - spare-a, spare-b and spare-c are unclassified, so they are none.
//
// The IDs sort into the order the box lines are compared in, and every line of
// the boxes stays on one line of the PDF, so a test states each one whole.
func polishResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:           "bucket-a",
			RawType:      "AWS::S3::Bucket",
			Category:     taxonomy.StorageObject,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
		},
		{
			ID:       "fn-a",
			RawType:  "AWS::Lambda::Function",
			Category: taxonomy.ServerlessFunction,
			Region:   "eu-west-1",
			Workload: "shop",
		},
		{
			ID:           "k8s-a",
			RawType:      "Scaleway::Kubernetes::Cluster",
			Category:     taxonomy.KubernetesManaged,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			Workload:     "orders",
		},
		{
			ID:       "queue-a",
			RawType:  "AWS::SQS::Queue",
			Category: taxonomy.MessagingQueue,
			Region:   "eu-west-1",
			Workload: "orders",
		},
		{
			ID:       "spare-a",
			RawType:  "AWS::CloudFormation::CustomResource",
			Category: taxonomy.Unclassified,
			Region:   "eu-west-1",
		},
		{
			ID:       "spare-b",
			RawType:  "AWS::CloudFormation::CustomResource",
			Category: taxonomy.Unclassified,
			Region:   "eu-west-1",
			Workload: "orders",
		},
		{
			ID:       "spare-c",
			RawType:  "AWS::CloudFormation::CustomResource",
			Category: taxonomy.Unclassified,
			Region:   "eu-west-1",
			Workload: "shop",
		},
		{
			ID:       "topic-a",
			RawType:  "AWS::SNS::Topic",
			Category: taxonomy.MessagingTopic,
			Region:   "eu-west-1",
		},
		{
			ID:           "vm-a",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			Workload:     "orders",
		},
		{
			ID:           "vm-b",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.DNSSEC, taxonomy.UDP},
			Workload:     "shop",
		},
	}
}

// polishAssessment assesses polishResources against the report fixture catalog,
// without estimates.
func polishAssessment(tb testing.TB) assessment.Assessment {
	tb.Helper()

	return assessment.Assess(newInventory(tb, sourceName, polishResources()), testutil.ReportCatalog(tb))
}

// regionScopedRegion is the region the not-offered-in-region fixture assesses
// in: no offering of its catalog lists it, so every resource of a category the
// catalog serves elsewhere is none, with the reason "not offered in
// <region>" (mapping.MapIn). It is the region the other fixtures' resources run
// in, so the fixture states one invented region throughout.
const regionScopedRegion = "eu-west-1"

// regionScopedResources is the inventory of the not-offered-in-region fixture:
// three compute resources, two of them in the region the assessment names and one
// in another, so a test sees that the box groups them by the region the
// assessment names, not by the region each resource runs in.
func regionScopedResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:       "vm-example-a",
			RawType:  "AWS::EC2::Instance",
			Category: taxonomy.ComputeVM,
			Region:   regionScopedRegion,
		},
		{
			ID:       "vm-example-b",
			RawType:  "AWS::EC2::Instance",
			Category: taxonomy.ComputeVM,
			Region:   regionScopedRegion,
		},
		{
			ID:       "vm-example-c",
			RawType:  "AWS::EC2::Instance",
			Category: taxonomy.ComputeVM,
			Region:   "eu-west-2",
		},
	}
}

// regionScopedCatalog returns a catalog whose one offering serves compute.vm in
// the report fixture's second region only, so a resource assessed in another
// region is not offered there.
func regionScopedCatalog(tb testing.TB) catalog.Catalog {
	tb.Helper()

	cat, err := catalog.New(reportTarget, testutil.PricedSnapshot(), []catalog.Offering{{
		Name:         "Example Virtual Machines",
		Categories:   []taxonomy.Category{taxonomy.ComputeVM},
		Capabilities: []taxonomy.Capability{taxonomy.IPv6},
		Regions:      []string{testutil.ReportSecondRegion},
	}})
	if err != nil {
		tb.Fatalf("catalog.New() returned unexpected error: %v", err)
	}

	return cat
}

// paddedBlockedResources is the inventory of the blockers box's page-break
// sweep: count compute resources of a direct fit, all in one workload, then three
// blocked queues, so the box holds a heading, an issue heading and three bullets,
// and its position walks down the page by one table row per count.
func paddedBlockedResources(count int) []inventory.Resource {
	resources := paddedResources(count)

	for _, id := range []string{"queue-a", "queue-b", "queue-c"} {
		resources = append(resources, inventory.Resource{
			ID:       id,
			RawType:  "AWS::SQS::Queue",
			Category: taxonomy.MessagingQueue,
			Region:   "eu-west-1",
		})
	}

	return resources
}

// paddedPartialResources is the inventory of the required-changes box's
// page-break sweep: count compute resources of a direct fit, all in one
// workload, then two of a partial fit, so the box holds a heading, an issue
// heading and two bullets, and its position walks down the page by one table row
// per count.
func paddedPartialResources(count int) []inventory.Resource {
	resources := paddedResources(count)

	for _, id := range []string{"vm-a", "vm-b"} {
		resources = append(resources, inventory.Resource{
			ID:           id,
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		})
	}

	return resources
}

// partialDetailResources is the inventory of the Resource details page-break
// sweep: count resources of a partial fit, each a block of its own, so a sweep
// over count walks every block's boundary through a page break.
func partialDetailResources(count int) []inventory.Resource {
	resources := make([]inventory.Resource, 0, count)

	for i := range count {
		resources = append(resources, inventory.Resource{
			ID:           fmt.Sprintf("partial-%04d", i),
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		})
	}

	return resources
}

// longDetailOfferingCount is how many offerings the long detail block's catalog
// holds: enough candidate rows, with the reasons, the required changes and the
// blockers around them, to make one resource's block taller than a page's body.
const longDetailOfferingCount = 60

// longDetailCatalog returns a catalog whose sixty offerings all serve
// compute.vm without offering node-high-availability, so a resource that uses it
// is partial against every one of them and its block lists them all.
func longDetailCatalog(tb testing.TB) catalog.Catalog {
	tb.Helper()

	offerings := make([]catalog.Offering, 0, longDetailOfferingCount)

	for i := range longDetailOfferingCount {
		offerings = append(offerings, catalog.Offering{
			Name:         fmt.Sprintf("Example Compute %02d", i+1),
			Categories:   []taxonomy.Category{taxonomy.ComputeVM},
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Regions:      []string{"eu-west-1"},
		})
	}

	cat, err := catalog.New("Example Cloud", catalog.Snapshot{
		SourceURL:     reportSourceURL,
		RetrievedOn:   time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC),
		DefaultRegion: "eu-west-1",
	}, offerings)
	if err != nil {
		tb.Fatalf("catalog.New() returned unexpected error: %v", err)
	}

	return cat
}

// longDetailResources is the inventory of the long detail block: one resource of
// a partial fit, whose block lists the long detail catalog's every offering.
func longDetailResources() []inventory.Resource {
	return []inventory.Resource{{
		ID:           "vm-long",
		RawType:      "AWS::EC2::Instance",
		Category:     taxonomy.ComputeVM,
		Region:       "eu-west-1",
		Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
	}}
}

// longDetailAfterShortBlocks is the inventory of the long detail block's heading
// sweep: count unclassified resources, which the long detail catalog serves in no
// region, so each is a short block of its own, then the long detail block, so a
// sweep over count walks that block's heading down the page by the height of one
// short block a step, past a page break.
func longDetailAfterShortBlocks(count int) []inventory.Resource {
	resources := make([]inventory.Resource, 0, count+1)

	for i := range count {
		resources = append(resources, inventory.Resource{
			ID:       fmt.Sprintf("spare-%04d", i),
			RawType:  "AWS::CloudFormation::CustomResource",
			Category: taxonomy.Unclassified,
			Region:   "eu-west-1",
		})
	}

	return append(resources, longDetailResources()...)
}

// longDetailHeadingSweepCount is how many short blocks the long detail block's
// heading sweep draws before it: one short block moves the long block's heading
// down the page by about its own height, some 135 pt, so the sweep walks the
// heading down the page in steps coarser than a point and crosses several page
// breaks, at a different distance above each page's bottom margin every time.
const longDetailHeadingSweepCount = 40

// hostileResources is an inventory whose every text field spells PDF syntax:
// resource IDs, raw types, regions and workloads with unbalanced parentheses, a
// backslash, an operator that would close a text run, a stream end, an end of
// file marker, a name, a dictionary and an object keyword, a non-Latin letter,
// a character above U+FFFF, the WinAnsi look-alikes, a no-break space, a soft
// hyphen and a value of text.MaxLen bytes of two-byte runes (the wrap and row
// split case of the PRD's Tables and page breaks).
//
// The resource whose raw type is the WinAnsi look-alikes needs
// node-high-availability, which the hostile catalogs' offerings lack, so it is of
// a partial fit and Resource details draws the raw type's block: only a partial
// or a none resource has one (PRD #584 milestone 3, 6). Every other resource whose
// raw type appears nowhere else in the report needs it too, for the same reason: a
// raw type is drawn in the resources table's rows and in that resource's own block,
// so a direct resource's raw type would never reach the PDF (PRD #584 milestone 3,
// 6).
func hostileResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:           "id(1)",
			RawType:      "endstream",
			Category:     taxonomy.ComputeVM,
			Region:       hostileRegion,
			Capabilities: []taxonomy.Capability{taxonomy.IPv6, taxonomy.NodeHighAvailability},
			Workload:     "ws) Tj ET",
		},
		{
			ID:           "id) Tj ET",
			RawType:      "%%EOF",
			Category:     taxonomy.StorageObject,
			Region:       hostileRegion,
			Capabilities: []taxonomy.Capability{taxonomy.IPv6, taxonomy.NodeHighAvailability},
		},
		{
			ID:           `id\path`,
			RawType:      "/JavaScript",
			Category:     taxonomy.ComputeVM,
			Region:       hostileRegion,
			Capabilities: []taxonomy.Capability{taxonomy.Snapshots},
		},
		{
			ID:       "obj << >>",
			RawType:  "trailer",
			Category: taxonomy.Unclassified,
			Region:   hostileRegion,
		},
		{
			ID:           "ЖЖ ж",
			RawType:      "é€‘’“”",
			Category:     taxonomy.ComputeVM,
			Region:       hostileRegion,
			Capabilities: []taxonomy.Capability{taxonomy.IPv6, taxonomy.NodeHighAvailability},
		},
		{
			ID:           "😀 sm:)e",
			RawType:      "x\u00a0y",
			Category:     taxonomy.StorageObject,
			Region:       hostileRegion,
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		},
		{
			ID:           "id((x))",
			RawType:      "(( )) )) (",
			Category:     taxonomy.ComputeVM,
			Region:       hostileRegion,
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		},
		{
			ID:           strings.Repeat("Ж", textMaxLen/2),
			RawType:      "a(b",
			Category:     taxonomy.StorageObject,
			Region:       hostileRegion,
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		},
	}
}

// textMaxLen is text.MaxLen, spelled out so the fixtures state the byte count
// the PRD's Tables and page breaks names.
const textMaxLen = 2048

// hostileValues returns every value the hostile single-target report puts in a
// field the PDF shows, so a test can require each of them to be shown as its
// escaped form: the target, the source, the inventory file name, the snapshot's
// source URL, the region, every offering name, and every resource field.
func hostileValues() []string {
	return []string{
		hostileTarget,
		hostileSource,
		hostileInventoryName,
		hostileSourceURL,
		hostileRegion,
		"endstream",
		"%%EOF",
		"a(b)c \\ obj",
		"id(1)",
		"ws) Tj ET",
		"id) Tj ET",
		`id\path`,
		"/JavaScript",
		"obj << >>",
		"trailer",
		"ЖЖ ж",
		"é€‘’“”",
		"😀 sm:)e",
		"x\u00a0y",
		"id((x))",
		"(( )) )) (",
		strings.Repeat("Ж", textMaxLen/2),
		"a(b",
	}
}

// hostileComparisonValues is every value the hostile comparison shows: the
// single-target report's values in each target's section, plus the second
// target's display name.
func hostileComparisonValues() []string {
	return append(hostileValues(), hostileOtherTarget)
}

// hostileCatalog returns a catalog of the target given whose offerings, regions
// and snapshot all spell PDF syntax. Its retrieval date is just after midnight
// in a zone east of UTC, so a report that forgets to format it in UTC shows the
// day after.
func hostileCatalog(tb testing.TB, target string) catalog.Catalog {
	tb.Helper()

	cat, err := catalog.New(target, catalog.Snapshot{
		SourceURL:     hostileSourceURL,
		RetrievedOn:   time.Date(2026, 11, 2, 0, 30, 0, 0, time.FixedZone("CET", 60*60)),
		DefaultRegion: hostileRegion,
	}, []catalog.Offering{
		{
			Name:         "endstream",
			Categories:   []taxonomy.Category{taxonomy.ComputeVM},
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Regions:      []string{hostileRegion},
		},
		{
			Name:         "%%EOF",
			Categories:   []taxonomy.Category{taxonomy.StorageObject},
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			Regions:      []string{hostileRegion},
		},
		{
			Name:       "a(b)c \\ obj",
			Categories: []taxonomy.Category{taxonomy.ComputeVM},
			Regions:    []string{hostileRegion},
		},
	})
	if err != nil {
		tb.Fatalf("catalog.New() returned unexpected error: %v", err)
	}

	return cat
}

// comparisonResources is the inventory the three-target comparison golden
// assesses: a direct fit, a partial fit on one target only, and resources
// blocked on every target, so the comparison has shared blockers to report.
func comparisonResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:           "bucket-example",
			RawType:      "AWS::S3::Bucket",
			Category:     taxonomy.StorageObject,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.ObjectVersioning},
		},
		{
			ID:           "db-example",
			RawType:      "AWS::RDS::DBInstance",
			Category:     taxonomy.DatabasePostgreSQL,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.PointInTimeRestore, taxonomy.ReadReplicas},
		},
		{
			ID:       "fn-example",
			RawType:  "AWS::Lambda::Function",
			Category: taxonomy.ServerlessFunction,
			Region:   "eu-west-1",
		},
		{
			ID:       "misc-example",
			RawType:  "AWS::CloudFormation::CustomResource",
			Category: taxonomy.Unclassified,
			Region:   "eu-west-1",
		},
		{
			ID:           "partial-example",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability, taxonomy.Snapshots},
		},
	}
}

// twoTargetResources is the inventory the two-target comparison golden assesses:
// OVHcloud and Scaleway serve everything in it, so the comparison has no blocker
// on every target and its shared-blocker section says "None.".
func twoTargetResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:           "bucket-example",
			RawType:      "AWS::S3::Bucket",
			Category:     taxonomy.StorageObject,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.ObjectVersioning},
		},
		{
			ID:           "db-example",
			RawType:      "AWS::RDS::DBInstance",
			Category:     taxonomy.DatabasePostgreSQL,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.PointInTimeRestore, taxonomy.ReadReplicas},
		},
		{
			ID:           "partial-example",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability, taxonomy.Snapshots},
		},
	}
}

// comparisonFixtureCatalog returns the fixture catalog of one target key.
func comparisonFixtureCatalog(tb testing.TB, key string) catalog.Catalog {
	tb.Helper()

	switch key {
	case ovhcloudKey:
		return testutil.OVHcloudCatalog(tb)
	case scalewayKey:
		return testutil.ScalewayCatalog(tb)
	case upcloudKey:
		return testutil.UpCloudCatalog(tb)
	default:
		tb.Fatalf("no fixture catalog for target key %q", key)

		return catalog.Catalog{}
	}
}

// assessTargets assesses inv against the fixture catalog of each key, without
// estimates.
func assessTargets(tb testing.TB, inv inventory.Inventory, keys []string) []assessment.TargetAssessment {
	tb.Helper()

	return assessTargetsWith(tb, inv, keys, assessment.Options{})
}

// assessTargetsWith assesses inv against the fixture catalog of each key with
// opts, so a test can turn estimates on for every target.
func assessTargetsWith(tb testing.TB, inv inventory.Inventory, keys []string, opts assessment.Options) []assessment.TargetAssessment {
	tb.Helper()

	targets := make([]assessment.TargetAssessment, 0, len(keys))
	for _, key := range keys {
		targets = append(targets, assessment.TargetAssessment{
			Key:        key,
			Assessment: assessment.AssessWith(inv, comparisonFixtureCatalog(tb, key), opts),
		})
	}

	return targets
}

// threeTargetKeys is the target list the three-target comparison golden compares.
func threeTargetKeys() []string { return []string{ovhcloudKey, scalewayKey, upcloudKey} }

// hostileComparisonTargets is the comparison of the hostile inventory against two
// hostile catalogs, whose keys spell PDF syntax too, as the other reporters'
// hostile comparison fixtures do.
func hostileComparisonTargets(tb testing.TB) []assessment.TargetAssessment {
	tb.Helper()

	inv := newInventory(tb, hostileSource, hostileResources())

	return []assessment.TargetAssessment{
		{Key: "ovh(cloud", Assessment: assessment.Assess(inv, hostileCatalog(tb, hostileTarget))},
		{Key: "scaleway) Tj ET", Assessment: assessment.Assess(inv, hostileCatalog(tb, hostileOtherTarget))},
	}
}

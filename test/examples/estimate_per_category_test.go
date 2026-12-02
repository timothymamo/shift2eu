package examples_test

// This file pins one worked estimate per (target, taxonomy category the target
// offers) on the real embedded catalog snapshots, the acceptance criterion PRD
// #190 records: "A test table pins one example per priced category on each
// target." TestFor (internal/domain/estimate) pins the same formula on an
// invented catalog and the sample goldens pin real inventories; this table pins
// the plan and the amount the real snapshots give one representative resource
// of every category.
//
// The targets and their categories come from the snapshots themselves, never
// from a hand-written list: a category added to a snapshot grows a row, and one
// that has no representative size here fails the test until a size is chosen
// for it. The rows run through assessment.AssessWith with estimates on, the
// path `shift2eu assess` takes (internal/app/analysis), so the plan, the amount
// and the reason come from the domain, not from parsing a rendered report.

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/catalog"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// representative is the one sized resource a category gets in the table: the
// size, capabilities and usage the category takes in inventory format version 2.
// A nil size or usage is "not given", as in the format (ADR 0025), and only a
// field the category allows may be set (inventory's allowedFields): vcpus on
// storage.object, say, is refused by inventory.New. Capabilities are empty for a
// category whose offering the table can reach without one; a cache and a search
// cluster list node-level high availability because the tier that serves them is
// the interesting half of their row (PRD #552, PRD #571).
type representative struct {
	size         *inventory.Size
	capabilities []taxonomy.Capability
	usage        *inventory.Usage
}

// representatives is the representative resource of every taxonomy category the
// embedded snapshots offer. The sizes are this table's choice, within PRD
// #190's sizing fields (inventory format version 2, ADR 0025); see the golden's
// header for the same table in prose:
//
//   - compute.vm: 2 vCPU, 4 GiB of memory, count 1, 730 hours a month;
//   - compute.baremetal: 4 vCPU, 32 GiB of memory, count 1, 730 hours a month,
//     the smallest plan OVHcloud's and Scaleway's bare-metal offerings cover
//     (UpCloud offers no compute.baremetal; the cheapest OVHcloud and Scaleway
//     offerings start at 4 vCPU and 32 GiB, so the compute.vm size would be "no
//     plan large enough" there);
//   - kubernetes.managed: 2 vCPU, 4 GiB of memory per node, 3 nodes, 730 hours
//     a month;
//   - database.postgresql and database.mysql: 2 vCPU, 4 GiB of memory, 50 GiB of
//     storage, count 1, 730 hours a month;
//   - database.mongodb: as a managed database, with 100 GiB of storage and count
//     3, the number of nodes a MongoDB replica set runs;
//   - search.opensearch and messaging.kafka: 2 vCPU and 8 GiB of memory per
//     node, count 3, the nodes a search or a Kafka cluster runs; 80 GiB of
//     storage per node for search, the storage UpCloud's 3-node 8 GiB plan
//     includes per node (UpCloud publishes no per-GiB OpenSearch storage price,
//     so more would be "no storage price" there, PRD #571 milestone 6), and
//     100 GiB per node for Kafka. The search row lists node-high-availability,
//     as the cache does: three nodes are the multi-node tier, and OVHcloud's
//     single-node Discovery plan is no 3-node cluster (PRD #571 milestone 5),
//     so the row is priced on Production. Every Kafka plan is multi-node, so its
//     row needs no capability. Both read the 1-AZ tier the default region
//     serves (the 3-AZ variants are in MIL and PAR only);
//   - cache.redis: 6 GiB of memory per node, count 2 and 730 hours a month, and
//     node-high-availability, since a replicated cache is what the tier is for;
//     no vCPUs, which the category does not take (a cache is matched on memory
//     alone, ADR 0046);
//   - storage.block: one 100 GiB volume (count 1);
//   - storage.object: 100 GiB stored;
//   - storage.file: one 500 GiB share, above UpCloud's 250 GiB minimum billed
//     size, so the row prices the GiB the inventory names;
//   - serverless.function: a function of 1 GiB of memory, the only size field
//     the category takes;
//   - messaging.queue, messaging.topic, serverless.container,
//     network.loadbalancer and network.dns: no size: the load balancer is billed
//     by usage and a DNS zone is not priced at all. registry.container also
//     gives none here, on purpose: a registry is priced by the GiB of images it
//     stores (ADR 0055), so an unsized one is `no-size`, which is what a reader
//     must add.
var representatives = map[taxonomy.Category]representative{
	taxonomy.ComputeVM: {
		size:  &inventory.Size{VCPUs: number(2), MemoryGiB: number(4), Count: count(1)},
		usage: &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.ComputeBareMetal: {
		size:  &inventory.Size{VCPUs: number(4), MemoryGiB: number(32), Count: count(1)},
		usage: &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.KubernetesManaged: {
		size:  &inventory.Size{VCPUs: number(2), MemoryGiB: number(4), Count: count(3)},
		usage: &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.DatabasePostgreSQL: {
		size:  &inventory.Size{VCPUs: number(2), MemoryGiB: number(4), StorageGiB: number(50), Count: count(1)},
		usage: &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.DatabaseMySQL: {
		size:  &inventory.Size{VCPUs: number(2), MemoryGiB: number(4), StorageGiB: number(50), Count: count(1)},
		usage: &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.DatabaseMongoDB: {
		size:  &inventory.Size{VCPUs: number(2), MemoryGiB: number(8), StorageGiB: number(100), Count: count(3)},
		usage: &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.SearchOpenSearch: {
		size:         &inventory.Size{VCPUs: number(2), MemoryGiB: number(8), StorageGiB: number(80), Count: count(3)},
		capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		usage:        &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.MessagingKafka: {
		size:  &inventory.Size{VCPUs: number(2), MemoryGiB: number(8), StorageGiB: number(100), Count: count(3)},
		usage: &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.CacheRedis: {
		size:         &inventory.Size{MemoryGiB: number(6), Count: count(2)},
		capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		usage:        &inventory.Usage{HoursPerMonth: number(730)},
	},
	taxonomy.StorageBlock: {
		size: &inventory.Size{StorageGiB: number(100), Count: count(1)},
	},
	taxonomy.StorageObject: {
		size: &inventory.Size{StorageGiB: number(100)},
	},
	taxonomy.StorageFile: {
		size: &inventory.Size{StorageGiB: number(500)},
	},
	taxonomy.ServerlessFunction: {
		size: &inventory.Size{MemoryGiB: number(1)},
	},
	taxonomy.MessagingQueue:      {},
	taxonomy.MessagingTopic:      {},
	taxonomy.ServerlessContainer: {},
	taxonomy.NetworkLoadBalancer: {},
	taxonomy.RegistryContainer:   {},
	taxonomy.NetworkDNS:          {},
}

// TestEstimatePerTargetAndCategory renders one estimate per target and taxonomy
// category into a golden: the plan chosen, the monthly amount in EUR rounded to
// the cent, and, for a resource that is not estimated, the reason. The target
// and its categories are read from each embedded snapshot, and the rows are
// sorted by target, then category, so the golden is stable. Regenerate it with
// `go test ./test/examples -update`.
func TestEstimatePerTargetAndCategory(t *testing.T) {
	t.Parallel()

	var out strings.Builder

	cats := make([]catalog.Catalog, 0, len(targets))

	out.WriteString("# Monthly estimates: one representative resource per target and taxonomy category\n\n")
	out.WriteString("One row per target and taxonomy category the target's embedded snapshot offers, through\n")
	out.WriteString("`assessment.AssessWith` with estimates on (the path `shift2eu assess` takes), never through a\n")
	out.WriteString("rendered report. The plan is the cheapest covering plan the estimate chose, the amount is the\n")
	out.WriteString("monthly list price in EUR rounded to the cent, and a resource that is not estimated gives its\n")
	out.WriteString("reason instead. Regenerate with `go test ./test/examples -update`.\n\n")

	out.WriteString("Sizes, chosen for this table within PRD #190's sizing fields (inventory format version 2,\n")
	out.WriteString("ADR 0025): a virtual machine is 2 vCPU, 4 GiB of memory, count 1 and 730 hours a month; a\n")
	out.WriteString("bare-metal server is 4 vCPU and 32 GiB, the smallest plan OVHcloud's and Scaleway's bare-metal\n")
	out.WriteString("offerings cover (UpCloud offers none); Kubernetes counts 3 nodes of the virtual-machine size; a\n")
	out.WriteString("managed database is 2 vCPU, 4 GiB of memory and 50 GiB of storage; block storage is one 100 GiB\n")
	out.WriteString("volume, object storage 100 GiB stored and a file share 500 GiB provisioned; a function is 1 GiB of\n")
	out.WriteString("memory; a queue, a topic and a serverless container take no size.\n")
	out.WriteString("A MongoDB database is 2 vCPU, 8 GiB of memory, 100 GiB of storage and count 3, the nodes of a\n")
	out.WriteString("replica set; a search cluster and a Kafka cluster are 2 vCPU and 8 GiB of memory per node at\n")
	out.WriteString("count 3, with 80 GiB of storage per node for search (what UpCloud's 3-node 8 GiB plan includes\n")
	out.WriteString("per node; UpCloud publishes no per-GiB OpenSearch storage price) and 100 GiB for Kafka, on the\n")
	out.WriteString("1-AZ tier the default region serves; the search cluster also lists `node-high-availability`, as a\n")
	out.WriteString("cache does, because three nodes are the multi-node tier and OVHcloud's single-node Discovery plan\n")
	out.WriteString("is no 3-node cluster; a cache is 6 GiB of memory per node, count 2 and `node-high-availability`,\n")
	out.WriteString("so it is priced on the multi-node tier's per-node price, where that tier serves the cache or ties\n")
	out.WriteString("with the base offering (Scaleway's Redis Cluster lists no `node-high-availability`: see its\n")
	out.WriteString("SOURCES.md, *Estimate effect*), and its capability is shown after its size; a load balancer and a\n")
	out.WriteString("DNS zone take no size and are not priced, and a container registry is priced by the GiB of images\n")
	out.WriteString("it stores, so a registry with no size reads `no-size` (ADR 0055).\n\n")

	for _, target := range targets {
		cat, err := target.catalog().Catalog(t.Context())
		if err != nil {
			t.Fatalf("%s: Catalog: %v", target.key, err)
		}

		snap := cat.Snapshot()

		out.WriteString("- `" + cat.Target() + "`: prices retrieved " + snap.RetrievedOn.UTC().Format(time.DateOnly) +
			" from `" + snap.SourceURL + "`, estimated in `" + snap.DefaultRegion + "` (its default region)\n")

		cats = append(cats, cat)
	}

	out.WriteString("\n| Target | Category | Size | Offering | Plan | Monthly estimate | Reason |\n")
	out.WriteString("|---|---|---|---|---|---|---|\n")

	used := make(map[taxonomy.Category]bool, len(representatives))

	// The categories are rendered per target, each target's sorted, so the table
	// reads target by target, category by category.
	for _, cat := range cats {
		for _, category := range offeredCategories(cat) {
			used[category] = true

			out.WriteString(estimateRow(t, cat, category))
		}
	}

	// A representative no snapshot offers any more shows no row, so without this
	// check it would linger in this file and in the golden's header unnoticed.
	stale := make([]taxonomy.Category, 0, len(representatives))

	for category := range representatives {
		if !used[category] {
			stale = append(stale, category)
		}
	}

	slices.Sort(stale)

	for _, category := range stale {
		t.Errorf("representative for %q is offered by no snapshot: remove it here and from the golden's header", category)
	}

	testutil.Golden(t, "testdata/estimates-per-category.md.golden", []byte(out.String()))
}

// offeredCategories returns every taxonomy category cat's offerings serve,
// sorted, so the table's rows follow from the snapshot rather than a list.
func offeredCategories(cat catalog.Catalog) []taxonomy.Category {
	seen := make(map[taxonomy.Category]bool)

	for _, o := range cat.Offerings() {
		for _, c := range o.Categories {
			seen[c] = true
		}
	}

	categories := make([]taxonomy.Category, 0, len(seen))

	for c := range seen {
		categories = append(categories, c)
	}

	slices.Sort(categories)

	return categories
}

// estimateRow assesses the representative resource of category against cat and
// renders it as one row of the golden's table: the size assessed, the offering
// and plan the estimate names, the monthly amount, and the reason a resource
// that is not estimated gives.
func estimateRow(t *testing.T, cat catalog.Catalog, category taxonomy.Category) string {
	t.Helper()

	rep, ok := representatives[category]
	if !ok {
		t.Fatalf("category %q is offered by %s's snapshot but has no representative size: add one to representatives in this file and state it in the golden's header",
			category, cat.Target())
	}

	inv, err := inventory.New("aws", []inventory.Resource{{
		ID:           "res-example",
		RawType:      "Example::Resource",
		Category:     category,
		Region:       "eu-west-1",
		Capabilities: rep.capabilities,
		Size:         rep.size,
		Usage:        rep.usage,
	}})
	if err != nil {
		t.Fatalf("%s %q: inventory.New: %v", cat.Target(), category, err)
	}

	a := assessment.AssessWith(inv, cat, assessment.Options{Estimate: true})

	// The golden's header promises the default region, so pin it here rather than
	// trusting the snapshots to keep the estimate's region equal to it.
	if want := cat.Snapshot().DefaultRegion; a.EstimateRegion != want {
		t.Fatalf("%s %q: estimated in %q, want the snapshot's default region %q",
			cat.Target(), category, a.EstimateRegion, want)
	}

	if verdicts := len(a.Verdicts); verdicts != 1 || a.Verdicts[0].Estimate == nil {
		t.Fatalf("%s %q: AssessWith gave %d verdict(s), fit %q of the first with estimate %t, want one verdict with an estimate",
			cat.Target(), category, verdicts, firstFit(a.Verdicts), hasEstimate(a.Verdicts))
	}

	e := a.Verdicts[0].Estimate

	plan := "none"
	if e.Plan != nil {
		plan = "`" + e.Plan.Name + "`"
	}

	offering := "none"
	if e.Offering != "" {
		offering = "`" + e.Offering + "`"
	}

	monthly := "—"

	reason := ""
	if e.Estimated {
		monthly = euros(e.Monthly)
	} else {
		reason = "`" + string(e.Reason) + "`"
	}

	return "| `" + cat.Target() + "` | `" + string(category) + "` | " + rep.String() + " | " +
		offering + " | " + plan + " | " + monthly + " | " + reason + " |\n"
}

// String renders the representative resource as the table's Size cell: its size
// and usage fields in the order the inventory format lists them, then the
// capabilities it lists, backticked like every other name in the table, or
// "none" for a category that takes no size and lists no capability.
func (r representative) String() string {
	var parts []string

	if r.size != nil {
		if r.size.VCPUs != nil {
			parts = append(parts, decimal(*r.size.VCPUs)+" vCPU")
		}

		if r.size.MemoryGiB != nil {
			parts = append(parts, decimal(*r.size.MemoryGiB)+" GiB memory")
		}

		if r.size.StorageGiB != nil {
			parts = append(parts, decimal(*r.size.StorageGiB)+" GiB storage")
		}

		if r.size.Count != nil {
			parts = append(parts, "count "+strconv.Itoa(*r.size.Count))
		}
	}

	if r.usage != nil && r.usage.HoursPerMonth != nil {
		parts = append(parts, decimal(*r.usage.HoursPerMonth)+" h/month")
	}

	for _, capability := range r.capabilities {
		parts = append(parts, "`"+string(capability)+"`")
	}

	if len(parts) == 0 {
		return "none"
	}

	return strings.Join(parts, ", ")
}

// number returns v as the inventory's optional float64 fields take it.
func number(v float64) *float64 { return &v }

// count returns v as the inventory's optional count takes it.
func count(v int) *int { return &v }

// firstFit returns the fit of verdicts' first verdict, or "" when there is none,
// so a failure message can name it without the pointer addresses %v of the whole
// slice would print.
func firstFit(verdicts []assessment.Verdict) mapping.Fit {
	if len(verdicts) == 0 {
		return ""
	}

	return verdicts[0].Fit
}

// hasEstimate reports whether verdicts' first verdict carries an estimate, and
// false when there is no verdict.
func hasEstimate(verdicts []assessment.Verdict) bool {
	return len(verdicts) > 0 && verdicts[0].Estimate != nil
}

// decimal renders v as the decimal it was written as, without an exponent or
// trailing zeros: 2 is "2", 0.5 is "0.5".
func decimal(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// euros renders an amount in euros as the reports do: "€1,234.56", rounded to
// the cent by estimate.Money.String. This format is this table's own, not a
// contract with the reports' renderers.
func euros(m estimate.Money) string {
	return "€" + thousands(m.String())
}

// thousands inserts the thousands separators of a plain decimal: "1234.56" is
// "1,234.56".
func thousands(decimal string) string {
	whole, fraction, found := strings.Cut(decimal, ".")

	var b strings.Builder

	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}

		b.WriteRune(digit)
	}

	if found {
		b.WriteString("." + fraction)
	}

	return b.String()
}

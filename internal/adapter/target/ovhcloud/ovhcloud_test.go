// Package ovhcloud_test pins the OVHcloud catalog adapter: the target contract in
// internal/adapter/target/targettest, the snapshot header the catalog reports, the
// plans, prices and fixed monthly fees the snapshot records and the default region
// they estimate in, a
// golden change detector for the parsed catalog, the declared EU regions, that a
// cancelled run reads nothing, that no error of one target names the other, and
// the two verdicts PRD 11 asks of the data: categories OVHcloud does not serve
// are a blocker, and a resource needing high availability is pointed at the
// offering whose tier provides it. Since ADR 0011 that tier is the 3-AZ variant
// for zone level and a multi-node plan for the databases, and a capability is
// listed only where the documentation states it in full, which puts read replicas
// on the Advanced database plan alone. Since PRD #552 milestone 5 the snapshot
// also serves the cache, MongoDB, load balancer and registry categories, prices
// the first two by plan and records no price for the last two (decided question
// 6). Since PRD #571 milestone 5 it serves the OpenSearch and Kafka search and
// messaging categories as well, per node and per GiB of node storage. Since PRD
// #581 milestone 5 it serves network.dns through one global offering, DNS zone,
// which lists dnssec alone and carries no plan because a zone is not priced. The
// storage an offering charges beyond what
// a plan includes is pinned against the embedded snapshot too (issue #219): a
// compute.vm with a disk is estimated with its storage priced, and every offering
// in scope carries a per-GiB storage price or says in SOURCES.md why it has none.
// The snapshot document
// format itself, its strictness, its errors and
// the SOURCES.md rule are pinned once, in the shared reader's own tests
// (internal/adapter/target/snapshot). It is black-box: only the package's
// exported API is used.
package ovhcloud_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/internal/adapter/target/ovhcloud"
	"github.com/timothymamo/shift2eu/internal/adapter/target/snapshot"
	"github.com/timothymamo/shift2eu/internal/adapter/target/targettest"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/catalog"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/domain/text"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// The adapter implements the catalog source port: pin that at compile time.
var _ analysis.CatalogSource = ovhcloud.New()

// The catalog the adapter embeds, and the golden file its parsed form renders to.
// Both are relative to this package's directory.
const (
	catalogFile = "catalog.json"
	sourcesFile = "SOURCES.md"
	goldenFile  = "testdata/catalog.golden"
)

// wantRegions is the EU region list catalog.json declares, written out here so
// the test cannot agree with a wrong declaration by construction: the contract
// expectations below and TestRegions compare against this list, never against
// what Regions() returns.
func wantRegions() []string {
	return []string{"GRA", "LIM", "MIL", "PAR", "RBX", "SBG", "WAW"}
}

// oneAZRegions are the OVHcloud regions with a single availability zone: the
// regions a 1-AZ offering of the snapshot is available in, in the order reports
// list them.
func oneAZRegions() []string {
	return []string{"GRA", "LIM", "RBX", "SBG", "WAW"}
}

// genTwoRegions are the 1-AZ regions OVHcloud still prices the Gen 2 (DB1)
// flavours in: GRA, LIM, SBG and WAW, with no Roubaix price, as for the Gen 2
// flavours of the databases beside them.
func genTwoRegions() []string {
	return []string{"GRA", "LIM", "SBG", "WAW"}
}

// threeAZRegions are the OVHcloud regions where Paris and Milan sit: each holds
// three availability zones, so a product deployed there can be highly available
// across zones. PRD 11 lists the 3-AZ variants of such a product in these regions
// only.
func threeAZRegions() []string {
	return []string{"MIL", "PAR"}
}

// nonEURegions are OVHcloud region codes outside the EU: the United Kingdom,
// Canada, the United States and Asia-Pacific. PRD 11 keeps the catalog to EU
// member states, so no declared region may be one of these. The guard is
// readable on purpose: it names what a refresh must not add.
var nonEURegions = []string{"ERI", "UK", "LON", "BHS", "TOR", "HIL", "VIN", "SGP", "SYD", "MUM", "YNM"}

// TestCatalogContract runs the target contract suite every target adapter must
// pass: the display name, every offering only in a declared EU region, the six
// categories PRD 11 requires, the four PRD #552 milestone 5 adds, the two
// PRD #571 milestone 5 adds and the one PRD #581 milestone 5 adds, the same
// catalog on every call, and cancellation. A global offering serves a global
// category only, which the suite checks and internal/domain/catalog refuses
// already.
func TestCatalogContract(t *testing.T) {
	t.Parallel()

	targettest.Run(t, ovhcloud.New(), targettest.Expectations{
		Target:        "OVHcloud",
		Regions:       wantRegions(),
		DefaultRegion: "GRA",
		Categories: []taxonomy.Category{
			taxonomy.ComputeVM,
			taxonomy.KubernetesManaged,
			taxonomy.StorageObject,
			taxonomy.StorageBlock,
			taxonomy.DatabasePostgreSQL,
			taxonomy.DatabaseMySQL,
			taxonomy.CacheRedis,
			taxonomy.DatabaseMongoDB,
			taxonomy.NetworkLoadBalancer,
			taxonomy.RegistryContainer,
			taxonomy.SearchOpenSearch,
			taxonomy.MessagingKafka,
			taxonomy.NetworkDNS,
		},
	})
}

// catalogOf returns the catalog a fresh source serves.
func catalogOf(t *testing.T) catalog.Catalog {
	t.Helper()

	cat, err := ovhcloud.New().Catalog(t.Context())
	if err != nil {
		t.Fatalf("Catalog() returned unexpected error: %v", err)
	}

	return cat
}

// TestCatalogSnapshotHeader pins that the snapshot comes from the file header: the
// documentation root the data was compiled from, and its retrieval date as UTC
// midnight. A report states both, so neither may be invented by the adapter.
func TestCatalogSnapshotHeader(t *testing.T) {
	t.Parallel()

	snapshot := catalogOf(t).Snapshot()

	// The English EUR edition of the prices page: the /en/ edition shows USD and
	// this one excludes VAT, so an estimate is in the currency ADR 0024 expects.
	const wantSourceURL = "https://www.ovhcloud.com/en-ie/public-cloud/prices/"
	if snapshot.SourceURL != wantSourceURL {
		t.Errorf("Snapshot().SourceURL = %s, want %s", text.Quote(snapshot.SourceURL), text.Quote(wantSourceURL))
	}

	wantRetrievedOn := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	if !snapshot.RetrievedOn.Equal(wantRetrievedOn) {
		t.Errorf("Snapshot().RetrievedOn = %s, want %s",
			snapshot.RetrievedOn.Format(time.RFC3339), wantRetrievedOn.Format(time.RFC3339))
	}

	if got := snapshot.RetrievedOn.Location(); got != time.UTC {
		t.Errorf("Snapshot().RetrievedOn location = %v, want time.UTC", got)
	}
}

// TestCatalogPlansAndPrices pins PRD #190 milestone 3: the snapshot records what an
// estimate needs (ADR 0024). Every offering of a category priced by plan sells at
// least one plan, every offering of a category priced per GiB of storage lists at
// least one storage price, every price is a positive monthly amount in EUR, and
// every offering available in the default region can be priced there, so an
// estimate for that region never borrows another region's price and never reads a
// missing price as zero. leftOut names the offerings the two coverage rules below
// are waived for, with the reason, because OVHcloud publishes no price for them.
func TestCatalogPlansAndPrices(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	// The region estimates use when the user names none: it is among the regions
	// hosting the most of the snapshot's offerings (12, tied with LIM and SBG,
	// against 11 in RBX and WAW and 9 in PAR and MIL) and is the existing default.
	const wantRegion = "GRA"
	if got := cat.Snapshot().DefaultRegion; got != wantRegion {
		t.Errorf("Snapshot().DefaultRegion = %s, want %s", text.Quote(got), text.Quote(wantRegion))
	}

	// planCategories are the categories PRD #190 prices by plan: a server or a
	// managed cluster runs on one, and so does a managed database node.
	planCategories := []taxonomy.Category{
		taxonomy.ComputeVM,
		taxonomy.ComputeBareMetal,
		taxonomy.KubernetesManaged,
		taxonomy.DatabasePostgreSQL,
		taxonomy.DatabaseMySQL,
		taxonomy.CacheRedis,
		taxonomy.DatabaseMongoDB,
		taxonomy.SearchOpenSearch,
		taxonomy.MessagingKafka,
	}

	// storageCategories are the categories PRD #190 prices per GiB of storage
	// kept: block volumes, objects, and the storage a managed database or an
	// analytics service uses.
	storageCategories := []taxonomy.Category{
		taxonomy.StorageBlock,
		taxonomy.StorageObject,
		taxonomy.DatabasePostgreSQL,
		taxonomy.DatabaseMySQL,
		taxonomy.DatabaseMongoDB,
		taxonomy.SearchOpenSearch,
		taxonomy.MessagingKafka,
	}

	// leftOut exempts an offering from the two coverage rules, never from the
	// price rules, and gives the reason. An entry is a finding to explain in this
	// test and in SOURCES.md, not a way past a refresh.
	leftOut := map[string]string{
		"Block Storage LUKS":       "OVHcloud publishes no price for encrypted (LUKS) volumes; the prices page lists only the unencrypted classes",
		"Block Storage LUKS Zonal": "OVHcloud publishes no price for encrypted (LUKS) volumes; the prices page lists only the unencrypted classes",
	}

	for _, o := range cat.Offerings() {
		reason, exempt := leftOut[o.Name]
		if exempt {
			t.Logf("offering %s is left out of the plan and storage-price rules: %s", text.Quote(o.Name), reason)
		}

		if !exempt && servesAny(o, planCategories) && len(o.Plans) == 0 {
			t.Errorf("offering %s serves a category priced by plan but lists no plan, want at least one",
				text.Quote(o.Name))
		}

		if !exempt && servesAny(o, storageCategories) && len(o.StoragePrices) == 0 {
			t.Errorf("offering %s serves a category priced per GiB of storage but lists no storage price, want at least one",
				text.Quote(o.Name))
		}

		// ADR 0029: a plan billing cap is UpCloud's alone. OVHcloud publishes an
		// hourly price for every plan and calls its monthly figure that price ×
		// 730, with no maximum, so no offering may cap the hours it bills a plan
		// for.
		if o.PlanBillingCapHours != 0 {
			t.Errorf("offering %s has PlanBillingCapHours %d, want 0: OVHcloud records no monthly billing cap",
				text.Quote(o.Name), o.PlanBillingCapHours)
		}

		for _, p := range o.Plans {
			for i, price := range p.Prices {
				checkPrice(t, o, fmt.Sprintf("plan %s prices[%d]", text.Quote(p.Name), i), price)
			}

			if slices.Contains(o.Regions, wantRegion) && !anyPriceAppliesIn(p.Prices, wantRegion) {
				t.Errorf("offering %s plan %s lists no price for the default region %s, want one applying there: its prices apply to %s",
					text.Quote(o.Name), text.Quote(p.Name), text.Quote(wantRegion), regionsListed(p.Prices))
			}
		}

		for i, price := range o.StoragePrices {
			checkPrice(t, o, fmt.Sprintf("storagePrices[%d]", i), price)
		}

		if slices.Contains(o.Regions, wantRegion) && len(o.StoragePrices) > 0 && !anyPriceAppliesIn(o.StoragePrices, wantRegion) {
			t.Errorf("offering %s lists storage prices but none for the default region %s, want one applying there: they apply to %s",
				text.Quote(o.Name), text.Quote(wantRegion), regionsListed(o.StoragePrices))
		}
	}
}

// TestCatalogFixedFees pins the fixed monthly fee per Kubernetes cluster the
// snapshot records (ADR 0026): OVHcloud charges the Standard control plane
// 0.09 EUR an hour in RBX, PAR and MIL, which is 65.70 EUR a month at 730 hours,
// and includes it in GRA, LIM, SBG and WAW, where the offering stands for the
// Free plan. Every other offering charges no fixed fee, so no estimate adds one
// where OVHcloud publishes none. One cluster on Managed Kubernetes Service in RBX
// therefore carries 65.70 EUR, and the free regions carry 0.00 and not "no fee":
// the boolean of FixedFee tells the two apart.
func TestCatalogFixedFees(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	// feePerRegion is the control-plane fee each offering charges in each of its
	// regions: the Standard plan's 65.70 EUR where it is the plan the offering
	// stands for, and 0.00 where OVHcloud includes the control plane.
	const standardControlPlane = catalog.Amount(657000)

	feePerRegion := map[string]map[string]catalog.Amount{
		"Managed Kubernetes Service": {
			"GRA": 0,
			"LIM": 0,
			"RBX": standardControlPlane,
			"SBG": 0,
			"WAW": 0,
		},
		// The 3-AZ offering sells the Standard plan only, so it charges its
		// control plane in both of its regions.
		"Managed Kubernetes Service 3-AZ": {
			"MIL": standardControlPlane,
			"PAR": standardControlPlane,
		},
	}

	for _, o := range cat.Offerings() {
		want, charges := feePerRegion[o.Name]

		if !charges {
			if o.FixedFees != nil {
				t.Errorf("offering %s lists fixed fees %v, want none: OVHcloud publishes a control-plane fee for its Kubernetes offerings only",
					text.Quote(o.Name), o.FixedFees)
			}

			for _, region := range o.Regions {
				if fee, ok := o.FixedFee(region); ok {
					t.Errorf("offering %s reports a fixed fee %s in region %s, want none",
						text.Quote(o.Name), fee, text.Quote(region))
				}
			}

			continue
		}

		for _, region := range o.Regions {
			wantFee, ok := want[region]
			if !ok {
				t.Errorf("offering %s: the expectation has no fee for its region %s",
					text.Quote(o.Name), text.Quote(region))

				continue
			}

			got, ok := o.FixedFee(region)
			if !ok {
				t.Errorf("offering %s reports no fixed fee in region %s, want %s",
					text.Quote(o.Name), text.Quote(region), wantFee)

				continue
			}

			if got != wantFee {
				t.Errorf("offering %s: FixedFee(%s) = %s, want %s",
					text.Quote(o.Name), text.Quote(region), got, wantFee)
			}
		}

		for region := range want {
			if !slices.Contains(o.Regions, region) {
				t.Errorf("offering %s: the expectation has a fee for region %s, which is not one of its regions %v",
					text.Quote(o.Name), text.Quote(region), o.Regions)
			}
		}
	}
}

// checkPrice pins what every price of the snapshot must be, wherever it appears: a
// positive monthly amount in EUR, applying only to regions its offering is
// available in (ADR 0024). where names the price inside its offering.
func checkPrice(t *testing.T, o catalog.Offering, where string, price catalog.Price) {
	t.Helper()

	if price.Currency != catalog.EUR {
		t.Errorf("offering %s %s: currency = %s, want %s",
			text.Quote(o.Name), where, text.Quote(price.Currency), text.Quote(catalog.EUR))
	}

	if price.Amount <= 0 {
		t.Errorf("offering %s %s: amount = %s, want more than 0: a price is never zero for unknown",
			text.Quote(o.Name), where, price.Amount)
	}

	for _, region := range price.Regions {
		if !slices.Contains(o.Regions, region) {
			t.Errorf("offering %s %s: applies to region %s, want one of the offering's regions %v",
				text.Quote(o.Name), where, text.Quote(region), o.Regions)
		}
	}
}

// servesAny reports whether o serves one of categories.
func servesAny(o catalog.Offering, categories []taxonomy.Category) bool {
	for _, c := range categories {
		if slices.Contains(o.Categories, c) {
			return true
		}
	}

	return false
}

// anyPriceAppliesIn reports whether one of prices applies in region: a price that
// lists no region applies to every region of its offering (ADR 0024).
func anyPriceAppliesIn(prices []catalog.Price, region string) bool {
	return slices.ContainsFunc(prices, func(p catalog.Price) bool {
		return len(p.Regions) == 0 || slices.Contains(p.Regions, region)
	})
}

// regionsListed formats the regions prices apply to, one entry per price, for an
// error message.
func regionsListed(prices []catalog.Price) string {
	listed := make([]string, len(prices))
	for i, p := range prices {
		if len(p.Regions) == 0 {
			listed[i] = "every region"

			continue
		}

		listed[i] = strings.Join(p.Regions, ", ")
	}

	return strings.Join(listed, "; ")
}

// TestCatalogGolden pins the whole parsed catalog against a hand-written golden
// file: the snapshot header and its default region, then every offering with its
// categories, capabilities, regions, plans and prices, in the order and canonical
// form the domain gives them. It is a change detector for the snapshot data and
// for the parsing, so a refresh of catalog.json has to update this file in the
// same review, and a price may not change unnoticed.
func TestCatalogGolden(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	testutil.Golden(t, goldenFile, dump(cat))

	// The embed and the shared reader must agree: the golden file is the
	// specification of both, and the analysis may reach the catalog either way.
	data, err := os.ReadFile(catalogFile)
	if err != nil {
		t.Fatalf("reading the embedded catalog %s: %v", text.Quote(catalogFile), err)
	}

	parsed, err := snapshot.Parse(data)
	if err != nil {
		t.Fatalf("snapshot.Parse() of %s returned unexpected error: %v", text.Quote(catalogFile), err)
	}

	if diff := cmp.Diff(string(dump(cat)), string(dump(parsed.Catalog))); diff != "" {
		t.Errorf("snapshot.Parse() of the embedded file differs from Catalog() (-Catalog +Parse):\n%s", diff)
	}
}

// dump renders cat as the golden file's lines: a header with where and when the
// data was taken and the region estimates use, then one block per offering,
// sorted by name: the offering's line, with the node count it bills and the fewest
// GiB it bills when ADR 0055 gives it either, then one line per plan and one per
// storage price. Every list is comma-separated and an empty one is shown as "-",
// the plans and storage prices included. Lines below an offering are indented so
// the file reads as blocks. Everything comes from slices in the domain's canonical
// order, so the file is the same on every run.
func dump(cat catalog.Catalog) []byte {
	var b strings.Builder

	snapshot := cat.Snapshot()

	fmt.Fprintf(&b, "target: %s\n", cat.Target())
	fmt.Fprintf(&b, "sourceURL: %s\n", snapshot.SourceURL)
	fmt.Fprintf(&b, "retrievedOn: %s\n", snapshot.RetrievedOn.UTC().Format(time.DateOnly))
	fmt.Fprintf(&b, "defaultRegion: %s\n", snapshot.DefaultRegion)

	for _, o := range cat.Offerings() {
		fmt.Fprintf(&b, "%s | %s | %s | %s",
			o.Name, join(o.Categories), join(o.Capabilities), join(o.Regions))

		// The two facts ADR 0055 adds to an offering: the node count it bills one
		// service at and the fewest GiB it bills. Each is written only when the
		// offering states it, so a change to either shows in the golden file.
		if !o.NodeCount.IsZero() {
			fmt.Fprintf(&b, " | nodes: %d-%d", o.NodeCount.Min, o.NodeCount.Max)
		}

		if o.MinimumStorageGiB != 0 {
			fmt.Fprintf(&b, " | min storage: %d GiB", o.MinimumStorageGiB)
		}

		b.WriteString("\n")

		if len(o.Plans) == 0 {
			b.WriteString("  plans: -\n")
		}

		for _, p := range o.Plans {
			fmt.Fprintf(&b, "  plan: %s | %d vcpu | %s GiB | %d GiB storage | %s\n",
				p.Name, p.VCPUs, gib(p.MemoryMilliGiB), p.IncludedStorageGiB, joinPrices(p.Prices))
		}

		if len(o.StoragePrices) == 0 {
			b.WriteString("  storage prices: -\n")
		}

		for _, p := range o.StoragePrices {
			fmt.Fprintf(&b, "  storage price: %s\n", formatPrice(p))
		}
	}

	return []byte(b.String())
}

// joinPrices formats prices as the golden file shows them on a plan's line: each
// price as formatPrice renders it, in the domain's order, separated by "; ", or
// "-" when there are none.
func joinPrices(prices []catalog.Price) string {
	if len(prices) == 0 {
		return "-"
	}

	rendered := make([]string, len(prices))
	for i, p := range prices {
		rendered[i] = formatPrice(p)
	}

	return strings.Join(rendered, "; ")
}

// formatPrice renders a monthly list price as "<amount> <currency> @ <regions>",
// with the amount as catalog.Amount.String formats it and the regions
// comma-separated. A price that lists no region applies to every region of its
// offering, and the "-" says so.
func formatPrice(p catalog.Price) string {
	return fmt.Sprintf("%s %s @ %s", p.Amount, p.Currency, join(p.Regions))
}

// gib formats milliGiB, a memory size in thousandths of a GiB as the domain holds
// it, as a decimal number of GiB with trailing zeros dropped from the fraction:
// 8000 is "8", 7500 is "7.5". A plan's memory is always positive: the domain
// refuses anything below one thousandth of a GiB.
func gib(milliGiB int64) string {
	whole, frac := milliGiB/1_000, milliGiB%1_000

	digits := strings.TrimRight(fmt.Sprintf("%03d", frac), "0")
	if digits == "" {
		return fmt.Sprint(whole)
	}

	return fmt.Sprintf("%d.%s", whole, digits)
}

// join formats values as a comma-separated list, or "-" when there are none.
func join[S ~string](values []S) string {
	if len(values) == 0 {
		return "-"
	}

	strs := make([]string, len(values))
	for i, v := range values {
		strs[i] = string(v)
	}

	return strings.Join(strs, ", ")
}

// TestRegions pins the declared EU region list the reviewer checks against
// OVHcloud's published regions page, and that callers get a copy: a driving
// adapter cannot change what the adapter declares. The order is the file's, since
// the snapshot declares the regions in the order reports list them.
func TestRegions(t *testing.T) {
	t.Parallel()

	want := wantRegions()

	got := ovhcloud.Regions()
	if !slices.Equal(got, want) {
		t.Fatalf("Regions() = %v, want %v", got, want)
	}

	for _, region := range got {
		if slices.Contains(nonEURegions, region) {
			t.Errorf("Regions() declares %s, an OVHcloud region outside the EU: PRD 11 keeps the catalog to EU member states",
				text.Quote(region))
		}
	}

	for i := range got {
		got[i] = "tampered"
	}

	if again := ovhcloud.Regions(); !slices.Equal(again, want) {
		t.Errorf("Regions() after changing the returned slice = %v, want %v: the result is not a copy", again, want)
	}
}

// TestComputeCategoriesSeparateVirtualMachinesFromBareMetal pins the taxonomy split
// issue #187 asks for: compute.vm is a virtual machine only, and a dedicated
// physical server is compute.baremetal. Metal Instances is a bare-metal server, so
// it must not tie with Instances for a VM workload. The category values are
// written out as catalog.json holds them: an offering's categories are snapshot
// data, not a reference to a Go constant.
func TestComputeCategoriesSeparateVirtualMachinesFromBareMetal(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		name     string
		category taxonomy.Category
		want     []string
	}{
		{
			name:     "virtual machines",
			category: taxonomy.Category("compute.vm"),
			want:     []string{"Instances"},
		},
		{
			name:     "bare metal servers",
			category: taxonomy.Category("compute.baremetal"),
			want:     []string{"Metal Instances"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var got []string

			for _, o := range cat.Offerings() {
				if slices.Contains(o.Categories, tc.category) {
					got = append(got, o.Name)
				}
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("offerings serving %s mismatch (-want +got):\n%s", text.Quote(string(tc.category)), diff)
			}
		})
	}
}

// TestCatalogHonoursCancelledContext pins that a cancelled run reads nothing, and
// that the error names the embedded OVHcloud catalog and its file on one line.
func TestCatalogHonoursCancelledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := ovhcloud.New().Catalog(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Catalog() with a cancelled context returned error %v, want one wrapping %v", err, context.Canceled)
	}

	if strings.ContainsAny(err.Error(), "\r\n") {
		t.Errorf("Catalog() error = %q, want a single line", err.Error())
	}

	for _, want := range []string{"embedded OVHcloud catalog", catalogFile} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Catalog() error = %q, want it to name %q", err.Error(), want)
		}
	}
}

// TestCatalogErrorNamesNoOtherTarget pins PRD 11's rule that no error says
// "Scaleway" or "UpCloud" when the target is OVHcloud. The other adapters' own
// tests pin the other directions.
func TestCatalogErrorNamesNoOtherTarget(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := ovhcloud.New().Catalog(ctx)
	if err == nil {
		t.Fatalf("Catalog() with a cancelled context returned no error, want one naming the OVHcloud catalog")
	}

	for _, other := range []string{"Scaleway", "UpCloud"} {
		if strings.Contains(err.Error(), other) {
			t.Errorf("Catalog() error = %q, want no other target's name in it, but it names %q", err.Error(), other)
		}
	}
}

// newResource builds r the way an inventory holds it, so the domain gets the
// canonical form: an inventory validates and normalises its resources, and
// mapping.Map expects one that went through it.
func newResource(t *testing.T, id string, category taxonomy.Category, capabilities ...taxonomy.Capability) inventory.Resource {
	t.Helper()

	r := inventory.Resource{
		ID:           id,
		RawType:      "AWS::Example::Resource",
		Category:     category,
		Region:       "eu-west-1",
		Capabilities: capabilities,
	}

	inv, err := inventory.New("aws", []inventory.Resource{r})
	if err != nil {
		t.Fatalf("inventory.New() returned unexpected error: %v", err)
	}

	return inv.Resources()[0]
}

// TestNoOfferingForUnservedCategories pins PRD 11's criterion that a resource of
// a category OVHcloud does not serve gets fit none, the target-neutral reason
// naming OVHcloud and the category, and is listed as a blocker. The snapshot
// serves neither serverless functions nor message queues, and of the categories
// PRD #552 adds it serves neither a publish-subscribe topic nor a serverless
// container: issue #817 adds the storage.file share (File Storage), so that
// category is served and pinned in TestFileStorageOffering.
func TestNoOfferingForUnservedCategories(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	// PRD 11 and PRD #552 expect no generally available OVHcloud offering to serve
	// these. A later change that adds one updates the PRD with the snapshot, so
	// this test fails first and the review sees it.
	unserved := []taxonomy.Category{
		taxonomy.ServerlessFunction,
		taxonomy.MessagingQueue,
		taxonomy.MessagingTopic,
		taxonomy.ServerlessContainer,
	}

	for _, o := range cat.Offerings() {
		for _, category := range o.Categories {
			if slices.Contains(unserved, category) {
				t.Errorf("offering %s serves %s, want no OVHcloud offering to serve it",
					text.Quote(o.Name), text.Quote(string(category)))
			}
		}
	}

	for _, category := range unserved {
		t.Run(string(category), func(t *testing.T) {
			t.Parallel()

			r := newResource(t, "res-example", category)

			got := mapping.Map(r, cat)
			if got.Fit != mapping.None {
				t.Errorf("Map() fit = %q, want %q: OVHcloud serves no %s",
					got.Fit, mapping.None, text.Quote(string(category)))
			}

			wantReasons := []mapping.Reason{{Code: mapping.NoOffering, Target: "OVHcloud", Category: category}}
			if diff := cmp.Diff(wantReasons, got.Reasons); diff != "" {
				t.Errorf("Map() reasons mismatch (-want +got):\n%s", diff)
			}

			wantSentence := "no offering in the OVHcloud catalog for " + string(category)
			if reasons := got.Reasons; len(reasons) == 1 && reasons[0].String() != wantSentence {
				t.Errorf("reason = %q, want %q", reasons[0].String(), wantSentence)
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			gotBlockers := assessment.Assess(inv, cat).Blockers
			wantBlockers := []assessment.Blocker{{ResourceID: r.ID, Reason: wantReasons[0]}}
			if diff := cmp.Diff(wantBlockers, gotBlockers); diff != "" {
				t.Errorf("Assess() blockers mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// offeringNamed returns the catalog's offering called name, and fails the test if
// there is none.
func offeringNamed(t *testing.T, cat catalog.Catalog, name string) catalog.Offering {
	t.Helper()

	for _, o := range cat.Offerings() {
		if o.Name == name {
			return o
		}
	}

	t.Fatalf("the catalog has no offering called %s: the snapshot must serve it for this test", text.Quote(name))

	return catalog.Offering{}
}

// candidateFit pairs the name of a candidate with its fit, which is what the
// tests below pin without copying the snapshot's capability lists into them. Its
// fields are exported because cmp cannot compare a struct with unexported ones.
type candidateFit struct {
	Name string
	Fit  mapping.Fit
}

// fits returns candidates' names and fits, best first.
func fits(candidates []mapping.Candidate) []candidateFit {
	out := make([]candidateFit, len(candidates))
	for i, c := range candidates {
		out[i] = candidateFit{Name: c.Offering.Name, Fit: c.Fit}
	}

	return out
}

// TestThreeAZVariantsServeHighAvailability pins PRD 11's criterion that a
// resource needing high availability is pointed at the offering's 3-AZ variant,
// at the level ADR 0011 gives it: surviving the loss of a zone. OVHcloud makes
// Object Storage, Block Storage, Managed Kubernetes and its databases available
// across zones only in Paris and Milan, so the snapshot lists a 3-AZ variant there
// beside the single-zone offering, and that variant is the zone-level one. It also
// pins the structure behind that verdict, so a refresh of the data has to keep
// both halves true.
func TestThreeAZVariantsServeHighAvailability(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	// The products OVHcloud makes highly available across zones only in its 3-AZ
	// regions, and the variant the snapshot lists for them there. For the databases
	// the tier that reaches zone level is the multi-node plan; for Block Storage it
	// is the Regional Classic volume class. The databases carry the tier before the
	// 3-AZ suffix so that the 1-AZ multi-node offering, which is a prefix of them,
	// wins a tie by name.
	variants := []struct {
		category taxonomy.Category
		name     string
		// secondZoneLevelTier says the product reaches zone level in more than one
		// tier: the databases offer it on the Business multi-node plan and on the
		// Advanced one. The Advanced plan's name sorts behind the Business plan's,
		// which stays the best candidate, but it is a Direct candidate too, and it
		// must still be 3-AZ only.
		secondZoneLevelTier bool
	}{
		{category: taxonomy.DatabaseMySQL, name: "Managed MySQL Multi-node 3-AZ", secondZoneLevelTier: true},
		{category: taxonomy.DatabasePostgreSQL, name: "Managed PostgreSQL Multi-node 3-AZ", secondZoneLevelTier: true},
		{category: taxonomy.KubernetesManaged, name: "Managed Kubernetes Service 3-AZ"},
		{category: taxonomy.StorageBlock, name: "Block Storage 3-AZ Regional Classic"},
		{category: taxonomy.StorageObject, name: "Object Storage 3-AZ"},
	}

	for _, tc := range variants {
		t.Run(string(tc.category), func(t *testing.T) {
			t.Parallel()

			o := offeringNamed(t, cat, tc.name)

			if !o.Has(taxonomy.ZoneHighAvailability) {
				t.Errorf("offering %s does not offer %s, want the 3-AZ variant to",
					text.Quote(o.Name), text.Quote(string(taxonomy.ZoneHighAvailability)))
			}

			if !slices.Contains(o.Categories, tc.category) {
				t.Errorf("offering %s categories = %v, want them to include %s",
					text.Quote(o.Name), o.Categories, text.Quote(string(tc.category)))
			}

			for _, region := range o.Regions {
				if !slices.Contains(threeAZRegions(), region) {
					t.Errorf("offering %s is available in region %s, want only the 3-AZ regions %v",
						text.Quote(o.Name), text.Quote(region), threeAZRegions())
				}
			}

			if len(o.Regions) == 0 {
				t.Errorf("offering %s lists no region, want the 3-AZ regions %v", text.Quote(o.Name), threeAZRegions())
			}

			r := newResource(t, "res-example", tc.category, taxonomy.ZoneHighAvailability)

			got := mapping.Map(r, cat)
			if got.Fit != mapping.Direct {
				t.Errorf("Map() fit = %q, want %q for a resource needing only %s",
					got.Fit, mapping.Direct, text.Quote(string(taxonomy.ZoneHighAvailability)))
			}

			best, ok := got.Best()
			if !ok {
				t.Fatalf("Map() returned no candidate, want offering %s to be the best one", text.Quote(tc.name))
			}

			if best.Offering.Name != tc.name {
				t.Errorf("Map() best offering = %s, want %s: a resource needing %s must be pointed at the 3-AZ variant",
					text.Quote(best.Offering.Name), text.Quote(tc.name), text.Quote(string(taxonomy.ZoneHighAvailability)))
			}

			for _, c := range got.Candidates[min(1, len(got.Candidates)):] {
				if c.Fit != mapping.Direct {
					continue
				}

				if !tc.secondZoneLevelTier {
					t.Errorf("Map() also fits %s directly, want %s to be the only direct candidate: no 1-AZ offering meets %s",
						text.Quote(c.Offering.Name), text.Quote(tc.name), text.Quote(string(taxonomy.ZoneHighAvailability)))

					continue
				}

				for _, region := range c.Offering.Regions {
					if !slices.Contains(threeAZRegions(), region) {
						t.Errorf("Map() also fits %s directly, and it is available in region %s, want every direct candidate beside %s to be 3-AZ only, in %v",
							text.Quote(c.Offering.Name), text.Quote(region), text.Quote(tc.name), threeAZRegions())
					}
				}
			}
		})
	}
}

// TestDatabaseMultiNodeVariantsServeHighAvailability pins ADR 0011's tier rule for
// OVHcloud's databases. A multi-node plan adds high availability, so the snapshot
// lists a Multi-node variant beside each base offering, at node level in the 1-AZ
// regions and at zone level in the 3-AZ ones. The base offering is the Discovery
// plan, one node, which is highly available at neither level. ADR 0011 splits the
// multi-node plan further by tier: the Business plan (`Multi-node`) and the
// Advanced one (`Multi-node Advanced`) both survive the loss of a node, and both
// have a 3-AZ variant that survives the loss of a zone. The 3-AZ variants carry
// the tier before the 3-AZ suffix, so a resource that needs only node-level high
// availability is pointed at the 1-AZ multi-node plan, which exists in every
// region, rather than at a 3-AZ one that exists only in MIL and PAR. For a
// resource that needs zone level, the Business plan's 3-AZ variant wins the tie
// against the Advanced one by name.
//
// It replaces TestDatabaseVariantsBothServeHighAvailability, whose name no longer
// fits: the two variants no longer both serve high availability at the level the
// resource may need, so exactly one of them is the answer.
func TestDatabaseMultiNodeVariantsServeHighAvailability(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		name       string
		category   taxonomy.Category
		capability taxonomy.Capability
		want       []candidateFit
	}{
		{
			name:       "postgresql/node-high-availability",
			category:   taxonomy.DatabasePostgreSQL,
			capability: taxonomy.NodeHighAvailability,
			want: []candidateFit{
				{Name: "Managed PostgreSQL Multi-node", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL Multi-node 3-AZ", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL Multi-node Advanced", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL Multi-node Advanced 3-AZ", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL", Fit: mapping.Partial},
			},
		},
		{
			name:       "postgresql/zone-high-availability",
			category:   taxonomy.DatabasePostgreSQL,
			capability: taxonomy.ZoneHighAvailability,
			want: []candidateFit{
				{Name: "Managed PostgreSQL Multi-node 3-AZ", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL Multi-node Advanced 3-AZ", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL", Fit: mapping.Partial},
				{Name: "Managed PostgreSQL Multi-node", Fit: mapping.Partial},
				{Name: "Managed PostgreSQL Multi-node Advanced", Fit: mapping.Partial},
			},
		},
		{
			name:       "mysql/node-high-availability",
			category:   taxonomy.DatabaseMySQL,
			capability: taxonomy.NodeHighAvailability,
			want: []candidateFit{
				{Name: "Managed MySQL Multi-node", Fit: mapping.Direct},
				{Name: "Managed MySQL Multi-node 3-AZ", Fit: mapping.Direct},
				{Name: "Managed MySQL Multi-node Advanced", Fit: mapping.Direct},
				{Name: "Managed MySQL Multi-node Advanced 3-AZ", Fit: mapping.Direct},
				{Name: "Managed MySQL", Fit: mapping.Partial},
			},
		},
		{
			name:       "mysql/zone-high-availability",
			category:   taxonomy.DatabaseMySQL,
			capability: taxonomy.ZoneHighAvailability,
			want: []candidateFit{
				{Name: "Managed MySQL Multi-node 3-AZ", Fit: mapping.Direct},
				{Name: "Managed MySQL Multi-node Advanced 3-AZ", Fit: mapping.Direct},
				{Name: "Managed MySQL", Fit: mapping.Partial},
				{Name: "Managed MySQL Multi-node", Fit: mapping.Partial},
				{Name: "Managed MySQL Multi-node Advanced", Fit: mapping.Partial},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := newResource(t, "res-example", tc.category, tc.capability)

			got := mapping.Map(r, cat)
			if got.Fit != mapping.Direct {
				t.Errorf("Map() fit = %q, want %q: the Multi-node 3-AZ variant offers %s",
					got.Fit, mapping.Direct, text.Quote(string(tc.capability)))
			}

			if diff := cmp.Diff(tc.want, fits(got.Candidates)); diff != "" {
				t.Errorf("Map() candidates mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestOnlyAdvancedDatabaseVariantsServeReadReplicas pins ADR 0011's target rule
// that a capability is listed only where the documentation states it in full.
// OVHcloud's PostgreSQL and MySQL product pages name read replicas on the Advanced
// plan only, not on the Business one, so the snapshot lists read-replicas on
// `Multi-node Advanced` and on `Multi-node Advanced 3-AZ` alone. A resource that
// needs read replicas is therefore pointed at the 1-AZ Advanced plan, which exists
// in every region, while the Business plan's 3-AZ variant is only Partial.
func TestOnlyAdvancedDatabaseVariantsServeReadReplicas(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		name                string
		category            taxonomy.Category
		withoutReadReplicas []string
		want                []candidateFit
	}{
		{
			name:     "postgresql",
			category: taxonomy.DatabasePostgreSQL,
			withoutReadReplicas: []string{
				"Managed PostgreSQL Multi-node",
				"Managed PostgreSQL Multi-node 3-AZ",
			},
			want: []candidateFit{
				{Name: "Managed PostgreSQL Multi-node Advanced", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL Multi-node Advanced 3-AZ", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL", Fit: mapping.Partial},
				{Name: "Managed PostgreSQL Multi-node", Fit: mapping.Partial},
				{Name: "Managed PostgreSQL Multi-node 3-AZ", Fit: mapping.Partial},
			},
		},
		{
			name:     "mysql",
			category: taxonomy.DatabaseMySQL,
			withoutReadReplicas: []string{
				"Managed MySQL Multi-node",
				"Managed MySQL Multi-node 3-AZ",
			},
			want: []candidateFit{
				{Name: "Managed MySQL Multi-node Advanced", Fit: mapping.Direct},
				{Name: "Managed MySQL Multi-node Advanced 3-AZ", Fit: mapping.Direct},
				{Name: "Managed MySQL", Fit: mapping.Partial},
				{Name: "Managed MySQL Multi-node", Fit: mapping.Partial},
				{Name: "Managed MySQL Multi-node 3-AZ", Fit: mapping.Partial},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			for _, name := range tc.withoutReadReplicas {
				o := offeringNamed(t, cat, name)
				if o.Has(taxonomy.ReadReplicas) {
					t.Errorf("offering %s lists %s, want only the Advanced multi-node plan to list it: OVHcloud states it on the Advanced plan alone",
						text.Quote(o.Name), text.Quote(string(taxonomy.ReadReplicas)))
				}
			}

			r := newResource(t, "res-example", tc.category, taxonomy.ReadReplicas)

			got := mapping.Map(r, cat)
			if got.Fit != mapping.Direct {
				t.Errorf("Map() fit = %q, want %q: the Advanced multi-node plan offers %s",
					got.Fit, mapping.Direct, text.Quote(string(taxonomy.ReadReplicas)))
			}

			if diff := cmp.Diff(tc.want, fits(got.Candidates)); diff != "" {
				t.Errorf("Map() candidates mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestKubernetesTierVariantIsBestOffering pins ADR 0011's tier rule for Managed
// Kubernetes Service: high availability exists only in the 3-AZ regions, where
// every cluster runs on the Standard plan, so the zone-level variant is the answer
// for a cluster that needs it. A cluster that needs nothing the tier adds is
// pointed at the base offering, with the variant tied behind it by name.
func TestKubernetesTierVariantIsBestOffering(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		name         string
		capabilities []taxonomy.Capability
		want         []candidateFit
	}{
		{
			name:         "zone-high-availability",
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			want: []candidateFit{
				{Name: "Managed Kubernetes Service 3-AZ", Fit: mapping.Direct},
				{Name: "Managed Kubernetes Service", Fit: mapping.Partial},
			},
		},
		{
			name: "no capabilities",
			want: []candidateFit{
				{Name: "Managed Kubernetes Service", Fit: mapping.Direct},
				{Name: "Managed Kubernetes Service 3-AZ", Fit: mapping.Direct},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := newResource(t, "res-example", taxonomy.KubernetesManaged, tc.capabilities...)

			got := mapping.Map(r, cat)
			if got.Fit != mapping.Direct {
				t.Errorf("Map() fit = %q, want %q", got.Fit, mapping.Direct)
			}

			if diff := cmp.Diff(tc.want, fits(got.Candidates)); diff != "" {
				t.Errorf("Map() candidates mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// bestFit is the candidate a mapping is expected to pick: the name of its
// offering, its fit, and the capabilities the offering lacks, which a partial
// fit names. Its fields are exported because cmp cannot compare a struct with
// unexported ones.
type bestFit struct {
	Name    string
	Fit     mapping.Fit
	Missing []taxonomy.Capability
}

// bestOf renders the candidate a mapping picked as a bestFit.
func bestOf(c mapping.Candidate) bestFit {
	return bestFit{Name: c.Offering.Name, Fit: c.Fit, Missing: c.Missing}
}

// TestCategoryBestOfferingAndFit pins the mapping criterion of PRD #552
// milestone 5 and PRD #571 milestone 5 for the categories those milestones add,
// and PRD #581 milestone 5's for network.dns: a resource of each is pointed at
// the offering that takes it over, with fit direct when the offering lists every
// capability the resource lists and partial naming each capability it lacks
// otherwise. Every row goes through mapping.Map on
// the embedded catalog, so the offering's capabilities, the tiers the snapshot
// records and the mapping's ordering (direct before partial, then by offering
// name) are pinned together.
//
// The capabilities are the ones a tier variant exists for: OVHcloud adds node
// level high availability on the Valkey, MongoDB, OpenSearch and Kafka multi-node
// plans and zone level in the 3-AZ regions, serves point-in-time restore on the
// Advanced MongoDB plan alone, forwards UDP on its load balancer, and records
// neither sharding on a cache ("Cluster mode (sharding) is not supported") nor
// IPv6 on a load balancer. A private registry has no tier: PRD #552 milestone 5
// records one offering, because no quoted page says it keeps serving through the
// loss of a zone, so a zone-level request is partial there. OpenSearch and Kafka
// have no Advanced tier: PRD #571 milestone 5 records no capability it adds over
// Production, so the plain offering is already direct for every capability the
// vocabulary holds.
//
// The rows that list both node-high-availability and zone-high-availability
// guard the naming convention: a 3-AZ offering records zone level alone, because
// ADR 0011 makes zone level imply node level, and a resource that lists both is
// still direct there. A capability both a 1-AZ and a 3-AZ offering list, such as
// Kafka's node level, which every Kafka plan provides, is answered by the 1-AZ
// one: the mapping orders the two direct candidates by name, and "Analytics for
// Kafka" comes before "Analytics for Kafka 3-AZ".
func TestCategoryBestOfferingAndFit(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		name         string
		category     taxonomy.Category
		capabilities []taxonomy.Capability
		want         bestFit
	}{
		{
			name:     "cache.redis/no capabilities",
			category: taxonomy.CacheRedis,
			want:     bestFit{Name: "Databases for Valkey", Fit: mapping.Direct},
		},
		{
			name:         "cache.redis/node-high-availability",
			category:     taxonomy.CacheRedis,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			want:         bestFit{Name: "Databases for Valkey Multi-node", Fit: mapping.Direct},
		},
		{
			name:         "cache.redis/zone-high-availability",
			category:     taxonomy.CacheRedis,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			want:         bestFit{Name: "Databases for Valkey Multi-node 3-AZ", Fit: mapping.Direct},
		},
		{
			name:     "cache.redis/zone-high-availability and node-high-availability",
			category: taxonomy.CacheRedis,
			capabilities: []taxonomy.Capability{
				taxonomy.NodeHighAvailability,
				taxonomy.ZoneHighAvailability,
			},
			want: bestFit{Name: "Databases for Valkey Multi-node 3-AZ", Fit: mapping.Direct},
		},
		{
			name:         "cache.redis/sharding",
			category:     taxonomy.CacheRedis,
			capabilities: []taxonomy.Capability{taxonomy.Sharding},
			want: bestFit{
				Name:    "Databases for Valkey",
				Fit:     mapping.Partial,
				Missing: []taxonomy.Capability{taxonomy.Sharding},
			},
		},
		{
			name:     "database.mongodb/no capabilities",
			category: taxonomy.DatabaseMongoDB,
			want:     bestFit{Name: "Managed MongoDB", Fit: mapping.Direct},
		},
		{
			name:         "database.mongodb/point-in-time-restore",
			category:     taxonomy.DatabaseMongoDB,
			capabilities: []taxonomy.Capability{taxonomy.PointInTimeRestore},
			want:         bestFit{Name: "Managed MongoDB Advanced", Fit: mapping.Direct},
		},
		{
			name:         "database.mongodb/zone-high-availability",
			category:     taxonomy.DatabaseMongoDB,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			want:         bestFit{Name: "Managed MongoDB 3-AZ", Fit: mapping.Direct},
		},
		{
			name:         "database.mongodb/zone-high-availability and point-in-time-restore",
			category:     taxonomy.DatabaseMongoDB,
			capabilities: []taxonomy.Capability{taxonomy.PointInTimeRestore, taxonomy.ZoneHighAvailability},
			want:         bestFit{Name: "Managed MongoDB Advanced 3-AZ", Fit: mapping.Direct},
		},
		{
			name:     "database.mongodb/zone-high-availability and node-high-availability",
			category: taxonomy.DatabaseMongoDB,
			capabilities: []taxonomy.Capability{
				taxonomy.NodeHighAvailability,
				taxonomy.ZoneHighAvailability,
			},
			want: bestFit{Name: "Managed MongoDB 3-AZ", Fit: mapping.Direct},
		},
		{
			name:     "network.loadbalancer/no capabilities",
			category: taxonomy.NetworkLoadBalancer,
			want:     bestFit{Name: "Load Balancer", Fit: mapping.Direct},
		},
		{
			name:         "network.loadbalancer/udp",
			category:     taxonomy.NetworkLoadBalancer,
			capabilities: []taxonomy.Capability{taxonomy.UDP},
			want:         bestFit{Name: "Load Balancer", Fit: mapping.Direct},
		},
		{
			name:         "network.loadbalancer/zone-high-availability",
			category:     taxonomy.NetworkLoadBalancer,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			want:         bestFit{Name: "Load Balancer 3-AZ", Fit: mapping.Direct},
		},
		{
			name:         "network.loadbalancer/node-high-availability",
			category:     taxonomy.NetworkLoadBalancer,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			want:         bestFit{Name: "Load Balancer 3-AZ", Fit: mapping.Direct},
		},
		{
			name:     "network.loadbalancer/zone-high-availability and node-high-availability",
			category: taxonomy.NetworkLoadBalancer,
			capabilities: []taxonomy.Capability{
				taxonomy.NodeHighAvailability,
				taxonomy.ZoneHighAvailability,
			},
			want: bestFit{Name: "Load Balancer 3-AZ", Fit: mapping.Direct},
		},
		{
			name:         "network.loadbalancer/ipv6",
			category:     taxonomy.NetworkLoadBalancer,
			capabilities: []taxonomy.Capability{taxonomy.IPv6},
			want: bestFit{
				Name:    "Load Balancer",
				Fit:     mapping.Partial,
				Missing: []taxonomy.Capability{taxonomy.IPv6},
			},
		},
		{
			name:     "search.opensearch/no capabilities",
			category: taxonomy.SearchOpenSearch,
			want:     bestFit{Name: "Analytics for OpenSearch", Fit: mapping.Direct},
		},
		{
			name:         "search.opensearch/node-high-availability",
			category:     taxonomy.SearchOpenSearch,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			want:         bestFit{Name: "Analytics for OpenSearch Multi-node", Fit: mapping.Direct},
		},
		{
			name:         "search.opensearch/zone-high-availability",
			category:     taxonomy.SearchOpenSearch,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			want:         bestFit{Name: "Analytics for OpenSearch Multi-node 3-AZ", Fit: mapping.Direct},
		},
		{
			name:     "messaging.kafka/no capabilities",
			category: taxonomy.MessagingKafka,
			want:     bestFit{Name: "Analytics for Kafka", Fit: mapping.Direct},
		},
		{
			name:         "messaging.kafka/node-high-availability",
			category:     taxonomy.MessagingKafka,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			want:         bestFit{Name: "Analytics for Kafka", Fit: mapping.Direct},
		},
		{
			name:         "messaging.kafka/snapshots",
			category:     taxonomy.MessagingKafka,
			capabilities: []taxonomy.Capability{taxonomy.Snapshots},
			want: bestFit{
				Name:    "Analytics for Kafka",
				Fit:     mapping.Partial,
				Missing: []taxonomy.Capability{taxonomy.Snapshots},
			},
		},
		{
			name:         "messaging.kafka/zone-high-availability",
			category:     taxonomy.MessagingKafka,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			want:         bestFit{Name: "Analytics for Kafka 3-AZ", Fit: mapping.Direct},
		},
		{
			name:     "registry.container/no capabilities",
			category: taxonomy.RegistryContainer,
			want:     bestFit{Name: "Managed Private Registry", Fit: mapping.Direct},
		},
		{
			name:         "registry.container/encryption-at-rest",
			category:     taxonomy.RegistryContainer,
			capabilities: []taxonomy.Capability{taxonomy.EncryptionAtRest},
			want: bestFit{
				Name:    "Managed Private Registry",
				Fit:     mapping.Partial,
				Missing: []taxonomy.Capability{taxonomy.EncryptionAtRest},
			},
		},
		{
			name:         "registry.container/zone-high-availability",
			category:     taxonomy.RegistryContainer,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			want: bestFit{
				Name:    "Managed Private Registry",
				Fit:     mapping.Partial,
				Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			},
		},
		{
			name:     "network.dns/no capabilities",
			category: taxonomy.NetworkDNS,
			want:     bestFit{Name: "DNS zone", Fit: mapping.Direct},
		},
		{
			// OVHcloud's DNSSEC guide signs a zone for a domain registered
			// elsewhere, so a signed zone is still direct.
			name:         "network.dns/dnssec",
			category:     taxonomy.NetworkDNS,
			capabilities: []taxonomy.Capability{taxonomy.DNSSEC},
			want:         bestFit{Name: "DNS zone", Fit: mapping.Direct},
		},
		{
			// The one OVHcloud product that routes answers, the Global Load
			// Balancer (its geolocation, weighted and failover routing
			// policies), is in alpha, and the snapshot records only generally
			// available products (SOURCES.md, *DNS zone*). The Anycast option
			// only sends a query to the nearest name server, which answers the
			// same records, so the offering claims no dns-routing and a routed
			// zone is partial.
			name:         "network.dns/dns-routing",
			category:     taxonomy.NetworkDNS,
			capabilities: []taxonomy.Capability{taxonomy.DNSRouting},
			want: bestFit{
				Name:    "DNS zone",
				Fit:     mapping.Partial,
				Missing: []taxonomy.Capability{taxonomy.DNSRouting},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := newResource(t, "res-example", tc.category, tc.capabilities...)

			got := mapping.Map(r, cat)

			best, ok := got.Best()
			if !ok {
				t.Fatalf("Map() returned no candidate, want offering %s: the snapshot must serve %s",
					text.Quote(tc.want.Name), text.Quote(string(tc.category)))
			}

			if diff := cmp.Diff(tc.want, bestOf(best)); diff != "" {
				t.Errorf("Map() best candidate mismatch (-want +got):\n%s", diff)
			}

			if got.Fit != best.Fit {
				t.Errorf("Map() fit = %s, want the best candidate's %s",
					text.Quote(string(got.Fit)), text.Quote(string(best.Fit)))
			}
		})
	}
}

// TestDNSZoneOffering pins PRD #581 milestone 5 on the embedded snapshot: one
// offering serves network.dns, DNS zone, and it is global (PRD #581's region
// model, option A): it names no region of its own, is available in every
// declared OVHcloud region, and a region an assessment is scoped to still
// reaches it, because a zone is served from OVHcloud's own name servers and not
// from a region the user picks. It lists dnssec, which OVHcloud's DNSSEC guide
// signs for a domain registered elsewhere through POST
// /domain/zone/{zoneName}/dnssec, and not dns-routing: the one OVHcloud product
// that routes answers, the Global Load Balancer, is in alpha and the snapshot
// records only generally available products (SOURCES.md, *DNS zone*), and the
// Anycast option only sends a query to the nearest name server, which answers
// the same records. A zone is not priced, so the offering carries no plan, no
// storage price and no fixed fee: an estimate reports estimate.NeverPriced for it
// (ADR 0046).
func TestDNSZoneOffering(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	const dnsZone = "DNS zone"

	t.Run("the offering", func(t *testing.T) {
		t.Parallel()

		o := offeringNamed(t, cat, dnsZone)

		if diff := cmp.Diff([]taxonomy.Category{taxonomy.NetworkDNS}, o.Categories); diff != "" {
			t.Errorf("offering %s categories mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
		}

		if !o.Global {
			t.Errorf("offering %s Global = false, want true: OVHcloud serves a zone from its own name servers, not from a region the user picks (PRD #581)",
				text.Quote(o.Name))
		}

		if len(o.Regions) != 0 {
			t.Errorf("offering %s lists regions %v, want none: a global offering is in no declared region",
				text.Quote(o.Name), o.Regions)
		}

		if diff := cmp.Diff([]taxonomy.Capability{taxonomy.DNSSEC}, o.Capabilities); diff != "" {
			t.Errorf("offering %s capabilities mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
		}

		if o.Has(taxonomy.DNSRouting) {
			t.Errorf("offering %s lists capability %s, want none: no OVHcloud page offers geolocation, weighted or failover answers, and Anycast only routes queries to the nearest name server",
				text.Quote(o.Name), text.Quote(string(taxonomy.DNSRouting)))
		}

		if len(o.Plans) != 0 {
			t.Errorf("offering %s lists plans %v, want none: network.dns is never priced",
				text.Quote(o.Name), planNames(o.Plans))
		}

		if len(o.StoragePrices) != 0 {
			t.Errorf("offering %s lists storage prices %v, want none: network.dns is never priced",
				text.Quote(o.Name), o.StoragePrices)
		}

		if len(o.FixedFees) != 0 {
			t.Errorf("offering %s lists fixed fees %v, want none: network.dns is never priced",
				text.Quote(o.Name), o.FixedFees)
		}

		for _, region := range wantRegions() {
			if !o.AvailableIn(region) {
				t.Errorf("offering %s reports AvailableIn(%s) = false, want true: a global offering is available in every declared region",
					text.Quote(o.Name), text.Quote(region))
			}
		}

		if o.AvailableIn("") {
			t.Errorf("offering %s reports AvailableIn(\"\") = true, want false: no region asked, no availability claimed",
				text.Quote(o.Name))
		}
	})

	// The regions a scoped assessment (--region) reaches are the ones the
	// offering must survive: mapping.MapIn drops every offering not available in
	// the region, so a global offering has to be a candidate in each of them. The
	// file has no region-scoped helper, so this goes through mapping.MapIn
	// directly, as the domain's own tests do.
	t.Run("best offering in every declared region", func(t *testing.T) {
		t.Parallel()

		want := []candidateFit{{Name: dnsZone, Fit: mapping.Direct}}

		for _, region := range wantRegions() {
			t.Run(region, func(t *testing.T) {
				t.Parallel()

				got := mapping.MapIn(newResource(t, "res-example", taxonomy.NetworkDNS), cat, region)

				if got.Fit != mapping.Direct {
					t.Errorf("MapIn(..., %s) fit = %s, want %s: a global offering is a candidate in every declared region",
						text.Quote(region), text.Quote(string(got.Fit)), text.Quote(string(mapping.Direct)))
				}

				if diff := cmp.Diff(want, fits(got.Candidates)); diff != "" {
					t.Errorf("MapIn(..., %s) candidates mismatch (-want +got):\n%s", text.Quote(region), diff)
				}
			})
		}
	})

	// A zone is never priced (ADR 0048): no inventory field sizes it, so even a
	// resource that maps direct onto the offering has no estimate, and the
	// estimate says so rather than pricing it at 0 EUR.
	t.Run("a zone with a fit is not estimated", func(t *testing.T) {
		t.Parallel()

		result := mapping.Map(newResource(t, "res-example", taxonomy.NetworkDNS), cat)
		if result.Fit != mapping.Direct {
			t.Fatalf("Map() fit = %s, want %s: the offering serves network.dns with no capability missing",
				text.Quote(string(result.Fit)), text.Quote(string(mapping.Direct)))
		}

		region := cat.Snapshot().DefaultRegion
		got := estimate.For(result, region)

		if got.Reason != estimate.NeverPriced {
			t.Errorf("For() reason = %s, want %s: network.dns is never priced (ADR 0048)",
				text.Quote(string(got.Reason)), text.Quote(string(estimate.NeverPriced)))
		}

		if got.Estimated {
			t.Errorf("For() Estimated = true with monthly %v, want false: a zone is never priced, and a resource that is not estimated is never counted as 0 EUR",
				got.Monthly)
		}

		if got.Offering != "" {
			t.Errorf("For() Offering = %s, want none: the estimate reached no plan and no storage price",
				text.Quote(got.Offering))
		}
	})
}

// TestValkeyAndMongoDBPlansAndPrices pins PRD #552 milestone 5's prices for the two
// categories OVHcloud prices by plan, on the embedded snapshot. A plan's price is
// the prices page's "Price (excl. VAT / hour / node)" x 730, stored per node and
// in ten-thousandths of a EUR (ADR 0024): the Valkey Discovery, Essential and
// Production plans and the MongoDB Production and Advanced ones, with their
// memory and vCPUs, so a swapped per-node and total price (the page's total is
// per node x the node count) or plan fails here. The MongoDB offerings price the
// storage above what a plan includes per GiB: 0.657 EUR on Production and 0.876
// on Advanced, the page's hourly price x 3 nodes x 730.
func TestValkeyAndMongoDBPlansAndPrices(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	t.Run("plans", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name               string
			offering           string
			plan               string
			region             string
			wantVCPUs          int64
			wantMemoryMilliGiB int64
			wantIncludedGiB    int64
			wantAmount         catalog.Amount
		}{
			{
				name:               "valkey/discovery-b3-4",
				offering:           "Databases for Valkey",
				plan:               "Discovery B3-4",
				region:             "GRA",
				wantVCPUs:          1,
				wantMemoryMilliGiB: 4_000,
				wantAmount:         catalog.Amount(567_210),
			},
			{
				name:               "valkey/essential-db1-4",
				offering:           "Databases for Valkey",
				plan:               "Essential DB1-4",
				region:             "GRA",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 4_000,
				wantAmount:         catalog.Amount(473_040),
			},
			{
				name:               "valkey-multi-node/production-b3-8",
				offering:           "Databases for Valkey Multi-node",
				plan:               "Production B3-8",
				region:             "GRA",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantAmount:         catalog.Amount(1_077_480),
			},
			{
				name:               "valkey-multi-node-3az/production-b3-8",
				offering:           "Databases for Valkey Multi-node 3-AZ",
				plan:               "Production B3-8",
				region:             "PAR",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantAmount:         catalog.Amount(1_140_990),
			},
			{
				name:               "mongodb/production-b3-8",
				offering:           "Managed MongoDB",
				plan:               "Production B3-8",
				region:             "GRA",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantIncludedGiB:    40,
				wantAmount:         catalog.Amount(813_220),
			},
			{
				name:               "mongodb-3az/production-b3-8",
				offering:           "Managed MongoDB 3-AZ",
				plan:               "Production B3-8",
				region:             "PAR",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantIncludedGiB:    40,
				wantAmount:         catalog.Amount(861_400),
			},
			{
				name:               "mongodb-advanced/advanced-b3-16",
				offering:           "Managed MongoDB Advanced",
				plan:               "Advanced B3-16",
				region:             "GRA",
				wantVCPUs:          4,
				wantMemoryMilliGiB: 16_000,
				wantIncludedGiB:    80,
				wantAmount:         catalog.Amount(1_619_140),
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)
				p := planNamed(t, o, tc.plan)

				if p.VCPUs != tc.wantVCPUs {
					t.Errorf("offering %s plan %s vCPUs = %d, want %d: the prices page's vCore column, per node",
						text.Quote(o.Name), text.Quote(p.Name), p.VCPUs, tc.wantVCPUs)
				}

				if p.MemoryMilliGiB != tc.wantMemoryMilliGiB {
					t.Errorf("offering %s plan %s memory = %d thousandths of a GiB, want %d",
						text.Quote(o.Name), text.Quote(p.Name), p.MemoryMilliGiB, tc.wantMemoryMilliGiB)
				}

				if p.IncludedStorageGiB != tc.wantIncludedGiB {
					t.Errorf("offering %s plan %s included storage = %d GiB, want %d",
						text.Quote(o.Name), text.Quote(p.Name), p.IncludedStorageGiB, tc.wantIncludedGiB)
				}

				got, ok := o.PlanPrice(tc.plan, tc.region)
				if !ok {
					t.Fatalf("offering %s lists no price for plan %s in region %s, want %s a month",
						text.Quote(o.Name), text.Quote(tc.plan), text.Quote(tc.region), tc.wantAmount)
				}

				if got != tc.wantAmount {
					t.Errorf("offering %s plan %s price in region %s = %s, want %s: the page's price per node per hour x 730, never the page's total for the tier's nodes",
						text.Quote(o.Name), text.Quote(tc.plan), text.Quote(tc.region), got, tc.wantAmount)
				}
			})
		}
	})

	t.Run("mongodb storage prices", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			offering string
			want     catalog.Amount
		}{
			{offering: "Managed MongoDB", want: catalog.Amount(6_570)},
			{offering: "Managed MongoDB 3-AZ", want: catalog.Amount(6_570)},
			{offering: "Managed MongoDB Advanced", want: catalog.Amount(8_760)},
			{offering: "Managed MongoDB Advanced 3-AZ", want: catalog.Amount(8_760)},
		}

		for _, tc := range tests {
			t.Run(tc.offering, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)

				for _, region := range o.Regions {
					got, ok := o.StoragePrice(region)
					if !ok {
						t.Errorf("offering %s lists no storage price in region %s, want %s a GiB a month",
							text.Quote(o.Name), text.Quote(region), tc.want)

						continue
					}

					if got != tc.want {
						t.Errorf("offering %s storage price in region %s = %s, want %s: the page's price per GiB per hour x the tier's 3 nodes x 730",
							text.Quote(o.Name), text.Quote(region), got, tc.want)
					}
				}
			})
		}
	})
}

// TestOpenSearchAndKafkaOfferings pins PRD #571 milestone 5's offerings on the
// embedded snapshot: the five OVHcloud sells for the two categories the snapshot
// gains (PRD #571 milestone 5, decision D5), each with the category it serves, the regions it is
// available in and the capabilities the Analytics pages state. The base offering
// is the single-node Discovery plan beside its Gen 2 Essential flavours; the
// multi-node one is Production beside the Gen 2 Business flavours, which survives
// the loss of a node; the 3-AZ one is Production alone, which survives the loss of
// a zone in Paris and Milan. snapshots is the hourly backup every OpenSearch plan
// takes, and Kafka takes none ("We don't backup Kafka data"), so the messaging
// offerings list it nowhere.
//
// The Advanced tiers get no offering of their own (PRD #571 milestone 5, decision
// D1): they add
// no capability the vocabulary holds, only two more nodes, a longer backup
// retention and a higher SLA, so the tier-variant rule (ADR 0011) never prefers
// them over the Production plan they share every per-node flavour with. The
// second table pins that: exactly these five offerings serve the two categories.
func TestOpenSearchAndKafkaOfferings(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		name         string
		offering     string
		category     taxonomy.Category
		regions      []string
		capabilities []taxonomy.Capability
	}{
		{
			name:         "search.opensearch/single node",
			offering:     "Analytics for OpenSearch",
			category:     taxonomy.SearchOpenSearch,
			regions:      oneAZRegions(),
			capabilities: []taxonomy.Capability{taxonomy.EncryptionAtRest, taxonomy.Snapshots},
		},
		{
			name:     "search.opensearch/multi-node",
			offering: "Analytics for OpenSearch Multi-node",
			category: taxonomy.SearchOpenSearch,
			regions:  oneAZRegions(),
			capabilities: []taxonomy.Capability{
				taxonomy.EncryptionAtRest,
				taxonomy.NodeHighAvailability,
				taxonomy.Snapshots,
			},
		},
		{
			name:     "search.opensearch/multi-node 3-AZ",
			offering: "Analytics for OpenSearch Multi-node 3-AZ",
			category: taxonomy.SearchOpenSearch,
			regions:  threeAZRegions(),
			capabilities: []taxonomy.Capability{
				taxonomy.EncryptionAtRest,
				taxonomy.NodeHighAvailability,
				taxonomy.Snapshots,
				taxonomy.ZoneHighAvailability,
			},
		},
		{
			name:     "messaging.kafka/multi-node",
			offering: "Analytics for Kafka",
			category: taxonomy.MessagingKafka,
			regions:  oneAZRegions(),
			capabilities: []taxonomy.Capability{
				taxonomy.EncryptionAtRest,
				taxonomy.NodeHighAvailability,
			},
		},
		{
			name:     "messaging.kafka/3-AZ",
			offering: "Analytics for Kafka 3-AZ",
			category: taxonomy.MessagingKafka,
			regions:  threeAZRegions(),
			capabilities: []taxonomy.Capability{
				taxonomy.EncryptionAtRest,
				taxonomy.NodeHighAvailability,
				taxonomy.ZoneHighAvailability,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			o := offeringNamed(t, cat, tc.offering)

			if diff := cmp.Diff([]taxonomy.Category{tc.category}, o.Categories); diff != "" {
				t.Errorf("offering %s categories mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
			}

			if diff := cmp.Diff(tc.capabilities, o.Capabilities); diff != "" {
				t.Errorf("offering %s capabilities mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
			}

			if diff := cmp.Diff(tc.regions, o.Regions); diff != "" {
				t.Errorf("offering %s regions mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
			}
		})
	}

	served := []struct {
		category taxonomy.Category
		want     []string
	}{
		{
			category: taxonomy.SearchOpenSearch,
			want: []string{
				"Analytics for OpenSearch",
				"Analytics for OpenSearch Multi-node",
				"Analytics for OpenSearch Multi-node 3-AZ",
			},
		},
		{
			category: taxonomy.MessagingKafka,
			want:     []string{"Analytics for Kafka", "Analytics for Kafka 3-AZ"},
		},
	}

	for _, tc := range served {
		t.Run("offerings serving "+string(tc.category), func(t *testing.T) {
			t.Parallel()

			var got []string

			for _, o := range cat.Offerings() {
				if slices.Contains(o.Categories, tc.category) {
					got = append(got, o.Name)
				}
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("offerings serving %s mismatch (-want +got):\n%s", text.Quote(string(tc.category)), diff)
			}
		})
	}
}

// TestOpenSearchAndKafkaPlansAndPrices pins PRD #571 milestone 5's plans and
// prices on the embedded snapshot. A plan's price is the prices page's per-node
// hourly price x 730, stored per node and in ten-thousandths of a EUR (ADR 0024),
// never the page's total for the tier's nodes: a Gen 3 (B3) flavour is priced at
// one amount in all five 1-AZ regions and at a higher one in the 3-AZ regions, and
// a Gen 2 (DB1) flavour in GRA, LIM, SBG and WAW only, with no Roubaix price. Every
// plan is checked in each region of its offering, so a price that drifts into a
// region the page does not quote it in fails here too.
//
// The included storage is per node (PRD #571 milestone 5, decision D2): the
// "Usable storage" lower bound divided by the tier's nodes for a Gen 2 flavour,
// which is derived; the page's own per-node figure for Kafka Gen 3, which the
// Analytics pricing guide states ("180 GB x 30 days x 24 hours x 3 nodes"); and
// the same lower bound for OpenSearch Gen 3's single-node Discovery plans, where
// one node makes the range's lower bound that node's storage, as the product page
// states ("Discovery ... 1 node included ... 40 GB storage", Discovery B3-4's
// lower bound). OpenSearch Gen 3's 3-node Production plans read 0: the page quotes
// the same range for the same flavour at 1, 3 and 6 nodes but never says it is per
// node at three, where the lower bound could be the cluster's total, and decision
// D2 records no inferred figure. Each plan's vCPUs and memory are the page's
// columns for one node.
//
// The storage price is the page's hourly price per GiB per node x 730 and is never
// multiplied by the tier's node count (PRD #571 milestone 5, decision D4): 0.292
// EUR for the Essential/Discovery tier and 0.365 for Business/Production and for
// Kafka, whose two plans share one storage price.
func TestOpenSearchAndKafkaPlansAndPrices(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	t.Run("plans", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name               string
			offering           string
			plan               string
			wantVCPUs          int64
			wantMemoryMilliGiB int64
			wantIncludedGiB    int64
			wantPricedRegions  []string
			wantAmount         catalog.Amount
		}{
			{
				name:               "opensearch/discovery-b3-4",
				offering:           "Analytics for OpenSearch",
				plan:               "Discovery B3-4",
				wantVCPUs:          1,
				wantMemoryMilliGiB: 4_000,
				wantIncludedGiB:    40,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(659_190),
			},
			{
				name:               "opensearch/discovery-b3-8",
				offering:           "Analytics for OpenSearch",
				plan:               "Discovery B3-8",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantIncludedGiB:    80,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(1_252_680),
			},
			{
				name:               "opensearch/discovery-b3-16",
				offering:           "Analytics for OpenSearch",
				plan:               "Discovery B3-16",
				wantVCPUs:          4,
				wantMemoryMilliGiB: 16_000,
				wantIncludedGiB:    160,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(2_504_630),
			},
			{
				name:               "opensearch/discovery-b3-32",
				offering:           "Analytics for OpenSearch",
				plan:               "Discovery B3-32",
				wantVCPUs:          8,
				wantMemoryMilliGiB: 32_000,
				wantIncludedGiB:    320,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(5_008_530),
			},
			{
				name:               "opensearch/discovery-b3-64",
				offering:           "Analytics for OpenSearch",
				plan:               "Discovery B3-64",
				wantVCPUs:          16,
				wantMemoryMilliGiB: 64_000,
				wantIncludedGiB:    640,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(10_016_330),
			},
			{
				name:               "opensearch/essential-db1-7",
				offering:           "Analytics for OpenSearch",
				plan:               "Essential DB1-7",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 7_000,
				wantIncludedGiB:    80,
				wantPricedRegions:  genTwoRegions(),
				wantAmount:         catalog.Amount(1_198_660),
			},
			{
				name:               "opensearch-multi-node/production-b3-8",
				offering:           "Analytics for OpenSearch Multi-node",
				plan:               "Production B3-8",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(1_314_730),
			},
			{
				name:               "opensearch-multi-node/production-b3-32",
				offering:           "Analytics for OpenSearch Multi-node",
				plan:               "Production B3-32",
				wantVCPUs:          8,
				wantMemoryMilliGiB: 32_000,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(5_259_650),
			},
			{
				name:               "opensearch-multi-node/business-db1-60",
				offering:           "Analytics for OpenSearch Multi-node",
				plan:               "Business DB1-60",
				wantVCPUs:          16,
				wantMemoryMilliGiB: 60_000,
				wantIncludedGiB:    640,
				wantPricedRegions:  genTwoRegions(),
				wantAmount:         catalog.Amount(10_395_200),
			},
			{
				name:               "opensearch-3az/production-b3-8",
				offering:           "Analytics for OpenSearch Multi-node 3-AZ",
				plan:               "Production B3-8",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantPricedRegions:  threeAZRegions(),
				wantAmount:         catalog.Amount(1_392_110),
			},
			{
				name:               "opensearch-3az/production-b3-64",
				offering:           "Analytics for OpenSearch Multi-node 3-AZ",
				plan:               "Production B3-64",
				wantVCPUs:          16,
				wantMemoryMilliGiB: 64_000,
				wantPricedRegions:  threeAZRegions(),
				wantAmount:         catalog.Amount(11_139_070),
			},
			{
				name:               "kafka/production-b3-8",
				offering:           "Analytics for Kafka",
				plan:               "Production B3-8",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantIncludedGiB:    320,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(2_030_860),
			},
			{
				name:               "kafka/production-b3-32",
				offering:           "Analytics for Kafka",
				plan:               "Production B3-32",
				wantVCPUs:          8,
				wantMemoryMilliGiB: 32_000,
				wantIncludedGiB:    1_280,
				wantPricedRegions:  oneAZRegions(),
				wantAmount:         catalog.Amount(8_124_900),
			},
			{
				name:               "kafka/business-db1-4",
				offering:           "Analytics for Kafka",
				plan:               "Business DB1-4",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 4_000,
				wantIncludedGiB:    160,
				wantPricedRegions:  genTwoRegions(),
				wantAmount:         catalog.Amount(1_176_760),
			},
			{
				name:               "kafka-3az/production-b3-8",
				offering:           "Analytics for Kafka 3-AZ",
				plan:               "Production B3-8",
				wantVCPUs:          2,
				wantMemoryMilliGiB: 8_000,
				wantIncludedGiB:    320,
				wantPricedRegions:  threeAZRegions(),
				wantAmount:         catalog.Amount(2_133_060),
			},
			{
				name:               "kafka-3az/production-b3-16",
				offering:           "Analytics for Kafka 3-AZ",
				plan:               "Production B3-16",
				wantVCPUs:          4,
				wantMemoryMilliGiB: 16_000,
				wantIncludedGiB:    640,
				wantPricedRegions:  threeAZRegions(),
				wantAmount:         catalog.Amount(4_265_390),
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)
				p := planNamed(t, o, tc.plan)

				if p.VCPUs != tc.wantVCPUs {
					t.Errorf("offering %s plan %s vCPUs = %d, want %d: the prices page's vCore column, per node",
						text.Quote(o.Name), text.Quote(p.Name), p.VCPUs, tc.wantVCPUs)
				}

				if p.MemoryMilliGiB != tc.wantMemoryMilliGiB {
					t.Errorf("offering %s plan %s memory = %d thousandths of a GiB, want %d: the prices page's memory column, per node",
						text.Quote(o.Name), text.Quote(p.Name), p.MemoryMilliGiB, tc.wantMemoryMilliGiB)
				}

				if p.IncludedStorageGiB != tc.wantIncludedGiB {
					t.Errorf("offering %s plan %s included storage = %d GiB, want %d, per node: the page's per-node figure for Kafka Gen 3, the \"Usable storage\" lower bound divided by the tier's nodes for Gen 2, that lower bound itself for a single-node OpenSearch Gen 3 plan, and 0 where only an inference covers it",
						text.Quote(o.Name), text.Quote(p.Name), p.IncludedStorageGiB, tc.wantIncludedGiB)
				}

				for _, region := range o.Regions {
					got, ok := o.PlanPrice(tc.plan, region)

					if !slices.Contains(tc.wantPricedRegions, region) {
						if ok {
							t.Errorf("offering %s plan %s is priced in region %s at %s, want no price there: the page prices it in %v only",
								text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), got, tc.wantPricedRegions)
						}

						continue
					}

					if !ok {
						t.Errorf("offering %s lists no price for plan %s in region %s, want %s a month",
							text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), tc.wantAmount)

						continue
					}

					if got != tc.wantAmount {
						t.Errorf("offering %s plan %s price in region %s = %s, want %s: the page's price per node per hour x 730, never the page's total for the tier's nodes",
							text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), got, tc.wantAmount)
					}
				}
			})
		}
	})

	t.Run("storage prices", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			offering string
			want     catalog.Amount
		}{
			{offering: "Analytics for OpenSearch", want: catalog.Amount(2_920)},
			{offering: "Analytics for OpenSearch Multi-node", want: catalog.Amount(3_650)},
			{offering: "Analytics for OpenSearch Multi-node 3-AZ", want: catalog.Amount(3_650)},
			{offering: "Analytics for Kafka", want: catalog.Amount(3_650)},
			{offering: "Analytics for Kafka 3-AZ", want: catalog.Amount(3_650)},
		}

		for _, tc := range tests {
			t.Run(tc.offering, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)

				for _, region := range o.Regions {
					got, ok := o.StoragePrice(region)
					if !ok {
						t.Errorf("offering %s lists no storage price in region %s, want %s a GiB a month",
							text.Quote(o.Name), text.Quote(region), tc.want)

						continue
					}

					if got != tc.want {
						t.Errorf("offering %s storage price in region %s = %s, want %s: the page's price per GiB per node per hour x 730, never multiplied by the tier's node count (PRD #571 milestone 5, decision D4)",
							text.Quote(o.Name), text.Quote(region), got, tc.want)
					}
				}
			})
		}
	})
}

// TestNotPricedOfferingsCarryNoPrice pins PRD #552's decided question 6 on the
// embedded snapshot: OVHcloud bills a load balancer by size, and a size is not
// recorded in an inventory, so no method could price it (the category's reason is
// "not priced"). A plan in the snapshot format carries a price, so the offering
// may list no plan, no per-GiB storage price and no fixed fee: an estimate never
// reads a missing price as zero. The private registry, which this test pinned
// beside it until issue #557, is priced by plan now (ADR 0055).
func TestNotPricedOfferingsCarryNoPrice(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		offering string
		category taxonomy.Category
	}{
		{offering: "Load Balancer", category: taxonomy.NetworkLoadBalancer},
		{offering: "Load Balancer 3-AZ", category: taxonomy.NetworkLoadBalancer},
	}

	for _, tc := range tests {
		t.Run(tc.offering, func(t *testing.T) {
			t.Parallel()

			o := offeringNamed(t, cat, tc.offering)

			if !slices.Contains(o.Categories, tc.category) {
				t.Errorf("offering %s categories = %v, want them to include %s",
					text.Quote(o.Name), o.Categories, text.Quote(string(tc.category)))
			}

			if len(o.Plans) != 0 {
				t.Errorf("offering %s lists plans %s, want none: OVHcloud prices a load balancer by size, which an inventory records nowhere, so the snapshot records no plan (PRD #552 decided question 6)",
					text.Quote(o.Name), planNames(o.Plans))
			}

			if len(o.StoragePrices) != 0 {
				t.Errorf("offering %s lists %d storage prices, want none: the category is not estimated",
					text.Quote(o.Name), len(o.StoragePrices))
			}

			if len(o.FixedFees) != 0 {
				t.Errorf("offering %s lists fixed fees, want none: OVHcloud publishes a control-plane fee for its Kubernetes offerings only",
					text.Quote(o.Name))
			}
		})
	}
}

// planNamed returns o's plan called name, and fails the test if there is none.
func planNamed(t *testing.T, o catalog.Offering, name string) catalog.Plan {
	t.Helper()

	for _, p := range o.Plans {
		if p.Name == name {
			return p
		}
	}

	t.Fatalf("offering %s has no plan called %s: it sells %s",
		text.Quote(o.Name), text.Quote(name), planNames(o.Plans))

	return catalog.Plan{}
}

// planNames lists the names of plans for a message, or says there are none.
func planNames(plans []catalog.Plan) string {
	if len(plans) == 0 {
		return "none"
	}

	names := make([]string, len(plans))
	for i, p := range plans {
		names[i] = p.Name
	}

	return strings.Join(names, ", ")
}

// TestExtraStorageEstimateThroughEmbeddedCatalog pins issue #219 on the snapshot
// the adapter embeds: a compute.vm resource with more disk than the plan it fits
// includes is estimated with that storage priced, and not reported "not
// estimated" with estimate.NoStoragePrice (ADR 0027). The resource is 2 vCPU and
// 8 GiB, which the Gen 3 plan b3-8 covers at the lowest monthly price (b2-7 has
// only 7 GiB); a Gen 3 instance boots from a Block Storage volume, so its plan
// includes no storage (storageGiB 0) and the resource's 100 GiB is extra storage
// the Instances offering prices per GiB at that volume's price. Both the plan and
// the amount are pinned: 100 GiB x 0.0431 EUR/GiB-month = 4.31 EUR, the Classic
// Block Storage volume price SOURCES.md sources (EUR 0.000059/GB-hour x 730), so
// a wrong or swapped price — the 0.1064 EUR/GiB-month Local Storage volume, say —
// fails here.
func TestExtraStorageEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	// The resource is a source hyperscaler's virtual machine: the estimate is
	// through the target's catalog, so only the category and the size matter.
	r := inventory.Resource{
		ID:       "res-example",
		RawType:  "AWS::EC2::Instance",
		Category: taxonomy.ComputeVM,
		Region:   "eu-west-1",
		Size: &inventory.Size{
			VCPUs:      number(2),
			MemoryGiB:  number(8),
			StorageGiB: number(100),
		},
	}

	inv, err := inventory.New("aws", []inventory.Resource{r})
	if err != nil {
		t.Fatalf("inventory.New() returned unexpected error: %v", err)
	}

	got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

	if got.Reason == estimate.NoStoragePrice {
		t.Fatalf("For() reason = %s, want an estimate: offering %s has no per-GiB storage price in region %s, so the storage above what plan %s includes cannot be priced (issue #219)",
			text.Quote(string(got.Reason)), text.Quote(got.Offering), text.Quote(region), planName(got.Plan))
	}

	if !got.Estimated {
		t.Fatalf("For() Estimated = false, reason %s, want the resource estimated on a plan with its storage",
			text.Quote(string(got.Reason)))
	}

	if got.Reason != "" {
		t.Errorf("For() Reason = %s on an estimate, want it empty", text.Quote(string(got.Reason)))
	}

	if got.Plan == nil {
		t.Fatalf("For() Plan = nil, want the plan the estimate priced")
	}

	if !got.Plan.Priced {
		t.Errorf("For() Plan.Priced = false for plan %s, want a priced plan", text.Quote(got.Plan.Name))
	}

	if got.Offering != "Instances" {
		t.Errorf("For() Offering = %s, want %s: a Gen 3 instance is an Instances offering and that offering prices its extra storage",
			text.Quote(got.Offering), text.Quote("Instances"))
	}

	if got.Plan.Name != "b3-8" {
		t.Errorf("For() Plan.Name = %s, want %s: it is the cheapest plan covering 2 vCPU and 8 GiB, whose Block Storage volume the extra disk is billed at",
			text.Quote(got.Plan.Name), text.Quote("b3-8"))
	}

	// The storage part is what the extra 100 GiB cost at the Instances offering's
	// Block Storage volume price: 100 GiB x 0.0431 EUR/GiB-month = 4.31 EUR.
	wantStorage := estimate.Ratio(431, 100)

	if diff := cmp.Diff(wantStorage, got.Breakdown.Storage); diff != "" {
		t.Errorf("For() Breakdown.Storage mismatch for 100 GiB on plan %s (-want +got):\n%s",
			text.Quote(got.Plan.Name), diff)
	}

	wantMonthly := got.Breakdown.Plan.Add(wantStorage).Add(got.Breakdown.FixedFee)
	if diff := cmp.Diff(wantMonthly, got.Monthly); diff != "" {
		t.Errorf("For() Monthly mismatch, want the breakdown's sum (plan + storage + fixed fee) (-want +got):\n%s", diff)
	}
}

// planName names p for a message, or says there is none.
func planName(p *estimate.Plan) string {
	if p == nil {
		return "none"
	}

	return text.Quote(p.Name)
}

// number returns v as the inventory number the size fields take: a pointer to it.
func number(v float64) *float64 {
	return &v
}

// noStoragePriceMarker is the convention an offering's section of SOURCES.md
// follows when the snapshot deliberately records no per-GiB storage price for it:
// a bullet whose text, once the Markdown bullet and any bold markers are removed,
// begins with these words (today's form is "- **No storage price.** ..."). The
// bullet states which page was read and why no price follows from it (ADR 0024),
// so a missing price is a finding, never an omission.
const noStoragePriceMarker = "No storage price"

// TestFileStorageOffering pins the offering issue #817 adds to the snapshot:
// OVHcloud's File Storage, a storage.file share sold by the GiB-month in every
// region, with no plan, and billed at least 150 GiB (its SOURCES.md cites the
// product page). It lists snapshots, its only feature: the page states neither
// encryption at rest, nor IPv6, nor object versioning for it.
func TestFileStorageOffering(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	const fileStorage = "File Storage"

	t.Run("the offering", func(t *testing.T) {
		t.Parallel()

		o := offeringNamed(t, cat, fileStorage)

		if diff := cmp.Diff([]taxonomy.Category{taxonomy.StorageFile}, o.Categories); diff != "" {
			t.Errorf("offering %s categories mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
		}

		if diff := cmp.Diff([]taxonomy.Capability{taxonomy.Snapshots}, o.Capabilities); diff != "" {
			t.Errorf("offering %s capabilities mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
		}

		if diff := cmp.Diff(wantRegions(), o.Regions); diff != "" {
			t.Errorf("offering %s regions mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
		}

		if o.Global {
			t.Errorf("offering %s Global = true, want false: a share is hosted in the region the user picks",
				text.Quote(o.Name))
		}

		if len(o.Plans) != 0 {
			t.Errorf("offering %s lists plans %s, want none: OVHcloud sells File Storage by the GiB-month, in no plan",
				text.Quote(o.Name), planNames(o.Plans))
		}

		if len(o.FixedFees) != 0 {
			t.Errorf("offering %s lists fixed fees %v, want none: the share charges no monthly fee of its own",
				text.Quote(o.Name), o.FixedFees)
		}

		// One price, in every region: 0.1416 EUR a GiB a month.
		if len(o.StoragePrices) != 1 {
			t.Fatalf("offering %s lists %d storage prices, want one applying in every region",
				text.Quote(o.Name), len(o.StoragePrices))
		}

		if diff := cmp.Diff([]string(nil), o.StoragePrices[0].Regions); diff != "" {
			t.Errorf("offering %s storage price regions mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
		}

		for _, region := range wantRegions() {
			got, ok := o.StoragePrice(region)
			if !ok {
				t.Errorf("offering %s has no storage price in region %s, want 0.1416 EUR a GiB there",
					text.Quote(o.Name), text.Quote(region))

				continue
			}

			if want := catalog.Amount(1416); got != want {
				t.Errorf("offering %s storage price in region %s = %s, want %s",
					text.Quote(o.Name), text.Quote(region), got, want)
			}
		}

		if got, want := o.MinimumStorageGiB, int64(150); got != want {
			t.Errorf("offering %s MinimumStorageGiB = %d, want %d: OVHcloud bills no share of fewer GiB",
				text.Quote(o.Name), got, want)
		}
	})

	// The one offering a storage.file resource maps onto, and the one its
	// estimate reaches: a share is matched on the category alone.
	t.Run("the offering a file share maps onto", func(t *testing.T) {
		t.Parallel()

		got := mapping.Map(newResource(t, "res-example", taxonomy.StorageFile), cat)

		if got.Fit != mapping.Direct {
			t.Errorf("Map() fit = %s, want %s: File Storage serves storage.file with no capability missing",
				text.Quote(string(got.Fit)), text.Quote(string(mapping.Direct)))
		}

		want := []candidateFit{{Name: fileStorage, Fit: mapping.Direct}}

		if diff := cmp.Diff(want, fits(got.Candidates)); diff != "" {
			t.Errorf("Map() candidates mismatch (-want +got):\n%s", diff)
		}
	})
}

// TestFileStorageMinimumEstimateThroughEmbeddedCatalog pins issue #817's minimum
// billed size on the snapshot the adapter embeds: OVHcloud bills at least 150 GiB
// of File Storage, so a 100 GiB share is priced at 150 × 0.1416 = 21.24 EUR, not
// the 14.16 its own size gives, and a 500 GiB one at 500 × 0.1416 = 70.80 EUR,
// with no note. The domain rule and the snapshot data are pinned apart, in
// internal/domain/estimate and TestFileStorageOffering; this joins the two
// through the real embedded catalog, mapped and estimated the way an assessment
// does it.
func TestFileStorageMinimumEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	tests := []struct {
		name          string
		capacityGiB   float64
		wantMonthly   string
		wantBilledGiB int64
	}{
		{
			name:          "a 100 GiB share is billed the 150 GiB minimum",
			capacityGiB:   100,
			wantMonthly:   "21.24",
			wantBilledGiB: 150,
		},
		{
			name:        "a 500 GiB share is billed its own size",
			capacityGiB: 500,
			wantMonthly: "70.80",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := inventory.Resource{
				ID:       "share-example",
				RawType:  "AWS::EFS::FileSystem",
				Category: taxonomy.StorageFile,
				Region:   "eu-west-1",
				Size:     &inventory.Size{StorageGiB: number(tc.capacityGiB)},
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

			if !got.Estimated {
				t.Fatalf("For() Estimated = false, reason %s, want an estimate on the File Storage offering",
					text.Quote(string(got.Reason)))
			}

			if got.Offering != "File Storage" {
				t.Errorf("For() Offering = %s, want %s: the only offering serving storage.file",
					text.Quote(got.Offering), text.Quote("File Storage"))
			}

			if got.Plan != nil {
				t.Errorf("For() Plan = %v, want none: a share is priced by the GiB", got.Plan)
			}

			if got.Monthly.String() != tc.wantMonthly {
				t.Errorf("For() Monthly.String() = %q, want %q", got.Monthly.String(), tc.wantMonthly)
			}

			if got.BilledStorageGiB != tc.wantBilledGiB {
				t.Errorf("For() BilledStorageGiB = %d, want %d", got.BilledStorageGiB, tc.wantBilledGiB)
			}

			// File Storage charges no fixed fee, so the storage is the whole
			// estimate.
			if diff := cmp.Diff(estimate.Breakdown{Storage: got.Monthly}, got.Breakdown); diff != "" {
				t.Errorf("For() Breakdown mismatch, want the storage alone (-want +got):\n%s", diff)
			}
		})
	}
}

// TestCatalogStoragePriceCoverage pins issue #219's acceptance on the embedded
// snapshot: every offering in scope either has a per-GiB storage price applying in
// each of its regions, so an estimate can price the storage above what a plan
// includes (ADR 0027), or its own section of SOURCES.md says why it has none.
// Instances, Managed Kubernetes Service and its 3-AZ variant must have the price:
// their Gen 3 (B3, C3, R3) plans include no storage and boot from a Block Storage
// volume, whose per-GiB price OVHcloud publishes. Metal Instances and the LUKS volumes may
// have none if SOURCES.md says why: Metal plans include their local SSD, and the
// prices page lists no encrypted volume class. A price the snapshot gains must
// still be sourced in SOURCES.md, which TestEveryOfferingHasASourcesSection pins.
func TestCatalogStoragePriceCoverage(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	sections := sourcesSections(t)

	tests := []struct {
		offering string
		// wantPrice is true for the offerings issue #219 requires a storage price
		// on, which a SOURCES.md reason may not waive: OVHcloud publishes the
		// Block Storage volume price their extra storage is billed at.
		wantPrice bool
	}{
		{offering: "Instances", wantPrice: true},
		{offering: "Managed Kubernetes Service", wantPrice: true},
		{offering: "Managed Kubernetes Service 3-AZ", wantPrice: true},
		{offering: "Metal Instances"},
		{offering: "Block Storage LUKS"},
		{offering: "Block Storage LUKS Zonal"},
	}

	for _, tc := range tests {
		t.Run(tc.offering, func(t *testing.T) {
			t.Parallel()

			o := offeringNamed(t, cat, tc.offering)

			var missing []string

			for _, region := range o.Regions {
				if _, ok := o.StoragePrice(region); !ok {
					missing = append(missing, region)
				}
			}

			if len(missing) == 0 {
				return
			}

			if tc.wantPrice {
				t.Errorf("offering %s has no per-GiB storage price in region(s) %s, want one in each of its regions %v: extra storage beyond what its plans include cannot be priced otherwise (issue #219)",
					text.Quote(o.Name), strings.Join(missing, ", "), o.Regions)

				return
			}

			body, documented := sections[tc.offering]
			if !documented {
				t.Errorf("offering %s has no per-GiB storage price in region(s) %s and no section %s in %s, want a section saying why it has none",
					text.Quote(o.Name), strings.Join(missing, ", "), text.Quote("### "+o.Name), text.Quote(sourcesFile))

				return
			}

			if !hasNoStoragePriceMarker(body) {
				t.Errorf("offering %s has no per-GiB storage price in region(s) %s and its section of %s does not say why, want a bullet whose text begins %q (the reason no price is recorded, and the page it was looked for on)",
					text.Quote(o.Name), strings.Join(missing, ", "), text.Quote(sourcesFile), noStoragePriceMarker)
			}
		})
	}
}

// sourcesSections returns the body lines of each "### <name>" section of the
// SOURCES.md beside the snapshot, by the heading's name: the lines under it, up to
// the next heading of the same or a higher level.
func sourcesSections(t *testing.T) map[string][]string {
	t.Helper()

	data, err := os.ReadFile(sourcesFile)
	if err != nil {
		t.Fatalf("reading %s: %v", text.Quote(sourcesFile), err)
	}

	sections := make(map[string][]string)

	current := ""

	for _, line := range strings.Split(string(data), "\n") {
		if name, ok := strings.CutPrefix(line, "### "); ok {
			current = strings.TrimSpace(name)
			sections[current] = nil

			continue
		}

		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "# ") {
			current = ""

			continue
		}

		if current != "" {
			sections[current] = append(sections[current], line)
		}
	}

	return sections
}

// hasNoStoragePriceMarker reports whether body, the lines of one offering's
// section of SOURCES.md, carries the convention's bullet: a line whose text, after
// the Markdown bullet and any leading bold markers, begins with
// noStoragePriceMarker.
func hasNoStoragePriceMarker(body []string) bool {
	for _, line := range body {
		rest := strings.TrimSpace(line)
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "-"))

		for strings.HasPrefix(rest, "**") {
			rest = strings.TrimPrefix(rest, "**")
		}

		if strings.HasPrefix(rest, noStoragePriceMarker) {
			return true
		}
	}

	return false
}

// TestCatalogNodeCountsAndMinimumStorage pins ADR 0055's data: the nodes each
// Valkey, MongoDB, MySQL, PostgreSQL, OpenSearch and Kafka tier bills one service
// at, and the fewest GiB the File Storage offering bills a share for (issue #817).
// OVHcloud's SOURCES.md cites each figure, and no other offering of the snapshot
// states either key, so a refresh that adds one is caught here before it changes
// an estimate.
func TestCatalogNodeCountsAndMinimumStorage(t *testing.T) {
	t.Parallel()

	want := map[string]struct {
		count   catalog.NodeCount
		minimum int64
	}{
		"Databases for Valkey":                 {count: catalog.NodeCount{Min: 1, Max: 1}},
		"Databases for Valkey Multi-node":      {count: catalog.NodeCount{Min: 2, Max: 2}},
		"Databases for Valkey Multi-node 3-AZ": {count: catalog.NodeCount{Min: 2, Max: 2}},
		"Managed MongoDB":                      {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Managed MongoDB 3-AZ":                 {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Managed MongoDB Advanced":             {count: catalog.NodeCount{Min: 3, Max: 7}},
		"Managed MongoDB Advanced 3-AZ":        {count: catalog.NodeCount{Min: 3, Max: 7}},
		// Issue #817: the prices page's "Dedicated node(s)" column, and its data's
		// total ÷ per-node price, give the tier 1, 2 or 3 nodes (SOURCES.md).
		"Managed MySQL":                               {count: catalog.NodeCount{Min: 1, Max: 1}},
		"Managed PostgreSQL":                          {count: catalog.NodeCount{Min: 1, Max: 1}},
		"Managed MySQL Multi-node":                    {count: catalog.NodeCount{Min: 2, Max: 2}},
		"Managed MySQL Multi-node 3-AZ":               {count: catalog.NodeCount{Min: 2, Max: 2}},
		"Managed PostgreSQL Multi-node":               {count: catalog.NodeCount{Min: 2, Max: 2}},
		"Managed PostgreSQL Multi-node 3-AZ":          {count: catalog.NodeCount{Min: 2, Max: 2}},
		"Managed MySQL Multi-node Advanced":           {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Managed MySQL Multi-node Advanced 3-AZ":      {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Managed PostgreSQL Multi-node Advanced":      {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Managed PostgreSQL Multi-node Advanced 3-AZ": {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Analytics for OpenSearch":                    {count: catalog.NodeCount{Min: 1, Max: 1}},
		"Analytics for OpenSearch Multi-node":         {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Analytics for OpenSearch Multi-node 3-AZ":    {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Analytics for Kafka":                         {count: catalog.NodeCount{Min: 3, Max: 3}},
		"Analytics for Kafka 3-AZ":                    {count: catalog.NodeCount{Min: 3, Max: 3}},
		// Issue #817: File Storage bills no share of fewer than 150 GiB.
		"File Storage": {minimum: 150},
	}

	offerings := catalogOf(t).Offerings()

	seen := make(map[string]bool, len(want))

	for _, o := range offerings {
		w, listed := want[o.Name]

		if !listed {
			if o.NodeCount != (catalog.NodeCount{}) {
				t.Errorf("offering %s has NodeCount %+v, want none: ADR 0055 records a count for no other OVHcloud offering",
					text.Quote(o.Name), o.NodeCount)
			}

			if o.MinimumStorageGiB != 0 {
				t.Errorf("offering %s has MinimumStorageGiB %d, want 0: ADR 0055 records a minimum billed size for File Storage alone",
					text.Quote(o.Name), o.MinimumStorageGiB)
			}

			continue
		}

		seen[o.Name] = true

		if o.NodeCount != w.count {
			t.Errorf("offering %s has NodeCount %+v, want %+v", text.Quote(o.Name), o.NodeCount, w.count)
		}

		if o.MinimumStorageGiB != w.minimum {
			t.Errorf("offering %s has MinimumStorageGiB %d, want %d",
				text.Quote(o.Name), o.MinimumStorageGiB, w.minimum)
		}
	}

	for name := range want {
		if !seen[name] {
			t.Errorf("the catalog has no offering called %s, want one: ADR 0055 records a count or a minimum for it",
				text.Quote(name))
		}
	}
}

// TestNodeCountEstimateThroughEmbeddedCatalog pins ADR 0055's node counts on the
// snapshot the adapter embeds: a Valkey Production service runs exactly two nodes
// and every MongoDB tier at least three, so a one-node cache or a one-instance
// cluster is priced at what OVHcloud bills, not at a fraction of it. Issue #817
// records the same for the MySQL, PostgreSQL, OpenSearch and Kafka tiers: their
// 1, 2 and 3 nodes decide the plan price of a service that runs fewer. The domain
// rule and the snapshot data are pinned apart, in internal/domain/estimate and
// TestCatalogNodeCountsAndMinimumStorage; this joins the two through the real
// embedded catalog, mapped and estimated the way an assessment does it.
func TestNodeCountEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	tests := []struct {
		name            string
		category        taxonomy.Category
		capabilities    []taxonomy.Capability
		vcpus           float64
		memoryGiB       float64
		storageGiB      *float64
		count           *int
		wantOffering    string
		wantPlan        string
		wantMonthly     string
		wantExact       string
		wantBilledCount int64
		wantNodeCount   catalog.NodeCount
		wantPlanPart    string
		wantStoragePart string
	}{
		{
			// A cache with node-high-availability fits only the multi-node tiers,
			// and both run exactly two nodes: 2 × 107.748 = 215.496.
			name:            "a one-node cache with node-high-availability is billed two nodes",
			category:        taxonomy.CacheRedis,
			capabilities:    []taxonomy.Capability{taxonomy.NodeHighAvailability},
			memoryGiB:       8,
			count:           countInt(1),
			wantOffering:    "Databases for Valkey Multi-node",
			wantPlan:        "Production B3-8",
			wantMonthly:     "215.50",
			wantExact:       "26937/125",
			wantBilledCount: 2,
			wantNodeCount:   catalog.NodeCount{Min: 2, Max: 2},
			wantPlanPart:    "26937/125",
			wantStoragePart: "0",
		},
		{
			// A three-node cache cannot be run by the 2-node tier, which bills
			// its two nodes anyway: the estimate says the target drops a replica.
			name:            "a three-node cache is billed the two nodes the tier runs",
			category:        taxonomy.CacheRedis,
			capabilities:    []taxonomy.Capability{taxonomy.NodeHighAvailability},
			memoryGiB:       8,
			count:           countInt(3),
			wantOffering:    "Databases for Valkey Multi-node",
			wantPlan:        "Production B3-8",
			wantMonthly:     "215.50",
			wantExact:       "26937/125",
			wantBilledCount: 2,
			wantNodeCount:   catalog.NodeCount{Min: 2, Max: 2},
			wantPlanPart:    "26937/125",
			wantStoragePart: "0",
		},
		{
			// A cache that needs no capability fits the 1-node Discovery tier,
			// which bills the one node it has: 107.748, as before ADR 0055.
			name:            "a one-node cache without node-high-availability keeps the 1-node tier",
			category:        taxonomy.CacheRedis,
			memoryGiB:       8,
			count:           countInt(1),
			wantOffering:    "Databases for Valkey",
			wantPlan:        "Discovery B3-8",
			wantMonthly:     "107.75",
			wantExact:       "26937/250",
			wantPlanPart:    "26937/250",
			wantStoragePart: "0",
		},
		{
			// Every MongoDB tier runs at least three nodes: 3 × 81.322 = 243.966
			// of plan, plus the 60 GiB above the 40 the plan includes, priced once
			// at 0.657 EUR a GiB = 39.42.
			name:            "a one-instance MongoDB cluster is billed three nodes",
			category:        taxonomy.DatabaseMongoDB,
			vcpus:           2,
			memoryGiB:       8,
			storageGiB:      number(100),
			count:           countInt(1),
			wantOffering:    "Managed MongoDB",
			wantPlan:        "Production B3-8",
			wantMonthly:     "283.39",
			wantExact:       "141693/500",
			wantBilledCount: 3,
			wantNodeCount:   catalog.NodeCount{Min: 3, Max: 3},
			wantPlanPart:    "121983/500",
			wantStoragePart: "1971/50",
		},
		{
			// The Advanced tier runs exactly three nodes (issue #817), so a
			// one-node PostgreSQL cluster that needs read replicas is billed its
			// three: 3 × 175.492 = 526.476 of plan, plus the 40 GiB above the 160
			// the plan includes at 1.533 = 61.32.
			name:            "a one-node PostgreSQL cluster with read replicas is billed three nodes",
			category:        taxonomy.DatabasePostgreSQL,
			capabilities:    []taxonomy.Capability{taxonomy.ReadReplicas},
			vcpus:           2,
			memoryGiB:       8,
			storageGiB:      number(200),
			count:           countInt(1),
			wantOffering:    "Managed PostgreSQL Multi-node Advanced",
			wantPlan:        "Advanced B3-8",
			wantMonthly:     "587.80",
			wantExact:       "146949/250",
			wantBilledCount: 3,
			wantNodeCount:   catalog.NodeCount{Min: 3, Max: 3},
			wantPlanPart:    "131619/250",
			wantStoragePart: "1533/25",
		},
		{
			// A replicated MySQL cluster fits the Production tier, which runs
			// exactly two nodes: 2 × 162.79 = 325.58 of plan, as the tier's own
			// "Dedicated node(s)" column says (issue #817).
			name:            "a one-node MySQL cluster with node-high-availability is billed two nodes",
			category:        taxonomy.DatabaseMySQL,
			capabilities:    []taxonomy.Capability{taxonomy.NodeHighAvailability},
			vcpus:           2,
			memoryGiB:       8,
			storageGiB:      number(160),
			count:           countInt(1),
			wantOffering:    "Managed MySQL Multi-node",
			wantPlan:        "Production B3-8",
			wantMonthly:     "325.58",
			wantExact:       "16279/50",
			wantBilledCount: 2,
			wantNodeCount:   catalog.NodeCount{Min: 2, Max: 2},
			wantPlanPart:    "16279/50",
			wantStoragePart: "0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// The resource is a source hyperscaler's service: the estimate is
			// through the target's catalog, so only the category, the size and the
			// capabilities matter.
			r := inventory.Resource{
				ID:           "res-example",
				RawType:      "AWS::Example::Service",
				Category:     tc.category,
				Region:       "eu-west-1",
				Capabilities: tc.capabilities,
				Size: &inventory.Size{
					VCPUs:      maybe(tc.vcpus),
					MemoryGiB:  number(tc.memoryGiB),
					StorageGiB: tc.storageGiB,
					Count:      tc.count,
				},
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

			if !got.Estimated {
				t.Fatalf("For() Estimated = false, reason %s, want an estimate",
					text.Quote(string(got.Reason)))
			}

			if got.Offering != tc.wantOffering {
				t.Errorf("For() Offering = %s, want %s", text.Quote(got.Offering), text.Quote(tc.wantOffering))
			}

			if got.Plan == nil || got.Plan.Name != tc.wantPlan {
				t.Fatalf("For() Plan = %v, want %s", got.Plan, text.Quote(tc.wantPlan))
			}

			if got.Monthly.String() != tc.wantMonthly {
				t.Errorf("For() Monthly.String() = %q, want %q", got.Monthly.String(), tc.wantMonthly)
			}

			if want := tc.wantExact; got.Monthly.Exact() != want {
				t.Errorf("For() Monthly.Exact() = %q, want %q", got.Monthly.Exact(), want)
			}

			if want := tc.wantPlanPart; got.Breakdown.Plan.Exact() != want {
				t.Errorf("For() Breakdown.Plan.Exact() = %q, want %q", got.Breakdown.Plan.Exact(), want)
			}

			if want := tc.wantStoragePart; got.Breakdown.Storage.Exact() != want {
				t.Errorf("For() Breakdown.Storage.Exact() = %q, want %q", got.Breakdown.Storage.Exact(), want)
			}

			if !got.Breakdown.FixedFee.IsZero() {
				t.Errorf("For() Breakdown.FixedFee = %s, want 0: the offering charges no fixed monthly fee",
					got.Breakdown.FixedFee)
			}

			if got.BilledCount != tc.wantBilledCount {
				t.Errorf("For() BilledCount = %d, want %d", got.BilledCount, tc.wantBilledCount)
			}

			if got.NodeCount != tc.wantNodeCount {
				t.Errorf("For() NodeCount = %+v, want %+v", got.NodeCount, tc.wantNodeCount)
			}
		})
	}
}

// TestCatalogRegistryPlans pins what ADR 0055 records for OVHcloud's *Managed
// Private Registry*: three plans, each the GiB of images it holds and no vCPUs or
// memory (its price page gives neither), priced at the page's hourly price ×
// 730 — the page's own monthly figure — in Gravelines and Limburg (GRA, LIM) and,
// a little dearer, in Milan and Paris (MIL, PAR). The offering records plans or a
// storage price, never both, since no registry page publishes a price per GiB.
func TestCatalogRegistryPlans(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	o := offeringNamed(t, cat, "Managed Private Registry")

	plans := []struct {
		plan     string
		included int64
		cheap    catalog.Amount
		dear     catalog.Amount
	}{
		{plan: "S", included: 200, cheap: 173_010, dear: 190_530},
		{plan: "M", included: 600, cheap: 392_740, dear: 432_160},
		{plan: "L", included: 5_120, cheap: 1_861_500, dear: 2_087_800},
	}

	if len(o.Plans) != len(plans) {
		t.Fatalf("offering %s lists %d plans, want %d: SOURCES.md's S, M and L",
			text.Quote(o.Name), len(o.Plans), len(plans))
	}

	for _, tc := range plans {
		t.Run(tc.plan, func(t *testing.T) {
			t.Parallel()

			p := planNamed(t, o, tc.plan)

			if p.IncludedStorageGiB != tc.included {
				t.Errorf("offering %s plan %s included storage = %d GiB, want %d",
					text.Quote(o.Name), text.Quote(p.Name), p.IncludedStorageGiB, tc.included)
			}

			// A registry plan states neither: the page gives none, and a figure the
			// source does not state may not be invented (ADR 0011).
			if p.VCPUs != 0 || p.MemoryMilliGiB != 0 {
				t.Errorf("offering %s plan %s records %d vCPUs and %d thousandths of a GiB, want 0 and 0: a registry plan is matched on the storage it includes alone",
					text.Quote(o.Name), text.Quote(p.Name), p.VCPUs, p.MemoryMilliGiB)
			}

			for _, region := range []string{"GRA", "LIM"} {
				got, ok := o.PlanPrice(tc.plan, region)
				if !ok {
					t.Fatalf("offering %s lists no price for plan %s in region %s, want %s a month",
						text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), tc.cheap)
				}

				if got != tc.cheap {
					t.Errorf("offering %s plan %s price in region %s = %s, want %s: the page's hourly price x 730",
						text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), got, tc.cheap)
				}
			}

			for _, region := range []string{"MIL", "PAR"} {
				got, ok := o.PlanPrice(tc.plan, region)
				if !ok {
					t.Fatalf("offering %s lists no price for plan %s in region %s, want %s a month",
						text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), tc.dear)
				}

				if got != tc.dear {
					t.Errorf("offering %s plan %s price in region %s = %s, want %s: the page's hourly price x 730",
						text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), got, tc.dear)
				}
			}
		})
	}

	if len(o.StoragePrices) != 0 {
		t.Errorf("offering %s lists %d storage prices beside its plans, want none: a registry offering records plans or a storage price, never both (ADR 0055)",
			text.Quote(o.Name), len(o.StoragePrices))
	}
}

// TestRegistryEstimateThroughEmbeddedCatalog pins issue #557 on the snapshot the
// adapter embeds: a registry.container resource is priced from the GiB of images
// it stores, by the smallest plan of *Managed Private Registry* that holds them,
// in the price of the region the estimate is for. A size beyond the L plan is not
// estimated at it, but names it, so the reader sees how far off the images are,
// and a registry without a size is not estimated for its size (ADR 0055). The
// domain rule and the snapshot data are pinned apart, in internal/domain/estimate
// and TestCatalogRegistryPlans; this joins the two through the real embedded
// catalog, mapped and estimated the way an assessment does it.
func TestRegistryEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		name            string
		storageGiB      *float64
		region          string
		wantOffering    string
		wantPlan        string
		wantIncludedGiB int64
		wantMonthly     string
		wantExact       string
		wantReason      estimate.Reason
		wantLargest     string
		wantLargestGiB  int64
	}{
		{
			// 150 GiB fits the S plan's 200: 0.0237 an hour × 730 = 17.301.
			name:            "150 GiB in the default region is the S plan",
			storageGiB:      number(150),
			wantOffering:    "Managed Private Registry",
			wantPlan:        "S",
			wantIncludedGiB: 200,
			wantMonthly:     "17.30",
			wantExact:       "17301/1000",
		},
		{
			// The same 150 GiB in Paris, where the page lists 0.0261 an hour:
			// 19.053.
			name:            "150 GiB in Paris is the S plan at the Paris price",
			storageGiB:      number(150),
			region:          "PAR",
			wantOffering:    "Managed Private Registry",
			wantPlan:        "S",
			wantIncludedGiB: 200,
			wantMonthly:     "19.05",
			wantExact:       "19053/1000",
		},
		{
			// 300 GiB no longer fits 200, so the M plan's 600 holds it: 39.274.
			name:            "300 GiB is the M plan",
			storageGiB:      number(300),
			wantOffering:    "Managed Private Registry",
			wantPlan:        "M",
			wantIncludedGiB: 600,
			wantMonthly:     "39.27",
			wantExact:       "19637/500",
		},
		{
			name:            "1000 GiB is the L plan",
			storageGiB:      number(1000),
			wantOffering:    "Managed Private Registry",
			wantPlan:        "L",
			wantIncludedGiB: 5_120,
			wantMonthly:     "186.15",
			wantExact:       "3723/20",
		},
		{
			// 6000 GiB is beyond the L plan's 5120, and a plan that cannot hold
			// the images is not what OVHcloud bills for them.
			name:           "6000 GiB outgrows every plan",
			storageGiB:     number(6000),
			wantOffering:   "Managed Private Registry",
			wantReason:     estimate.NoPlanLargeEnough,
			wantLargest:    "L",
			wantLargestGiB: 5_120,
		},
		{
			name:       "a registry with no size is not estimated for its size",
			wantReason: estimate.NoSize,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			region := tc.region
			if region == "" {
				region = cat.Snapshot().DefaultRegion
			}

			r := inventory.Resource{
				ID:       "registry-example",
				RawType:  "AWS::ECR::Repository",
				Category: taxonomy.RegistryContainer,
				Region:   "eu-west-1",
				Size:     &inventory.Size{StorageGiB: tc.storageGiB},
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

			if tc.wantReason != "" {
				if got.Estimated {
					t.Fatalf("For() estimated %s, want no estimate: reason %s",
						got.Monthly, text.Quote(string(tc.wantReason)))
				}

				if got.Reason != tc.wantReason {
					t.Fatalf("For() Reason = %s, want %s", text.Quote(string(got.Reason)), text.Quote(string(tc.wantReason)))
				}

				if got.Offering != tc.wantOffering {
					t.Errorf("For() Offering = %s, want %s", text.Quote(got.Offering), text.Quote(tc.wantOffering))
				}

				// Largest is set for NoPlanLargeEnough alone: a reason that names no
				// largest plan, such as a registry without a size, has none.
				if tc.wantReason == estimate.NoPlanLargeEnough {
					if got.Largest == nil || got.Largest.Name != tc.wantLargest {
						t.Fatalf("For() Largest = %v, want %s: the plan that holds the most images", got.Largest, text.Quote(tc.wantLargest))
					}

					if got.Largest.IncludedStorageGiB != tc.wantLargestGiB {
						t.Errorf("For() Largest.IncludedStorageGiB = %d, want %d",
							got.Largest.IncludedStorageGiB, tc.wantLargestGiB)
					}

					return
				}

				if got.Largest != nil {
					t.Errorf("For() Largest = %+v, want nil: only no-plan-large-enough names the plan that holds the most images", got.Largest)
				}

				return
			}

			if !got.Estimated {
				t.Fatalf("For() Estimated = false, reason %s, want an estimate", text.Quote(string(got.Reason)))
			}

			if got.Offering != tc.wantOffering {
				t.Errorf("For() Offering = %s, want %s", text.Quote(got.Offering), text.Quote(tc.wantOffering))
			}

			if got.Plan == nil || got.Plan.Name != tc.wantPlan {
				t.Fatalf("For() Plan = %v, want %s", got.Plan, text.Quote(tc.wantPlan))
			}

			if got.Plan.IncludedStorageGiB != tc.wantIncludedGiB {
				t.Errorf("For() Plan.IncludedStorageGiB = %d, want %d", got.Plan.IncludedStorageGiB, tc.wantIncludedGiB)
			}

			if got.Monthly.String() != tc.wantMonthly {
				t.Errorf("For() Monthly.String() = %q, want %q", got.Monthly.String(), tc.wantMonthly)
			}

			if got.Monthly.Exact() != tc.wantExact {
				t.Errorf("For() Monthly.Exact() = %q, want %q", got.Monthly.Exact(), tc.wantExact)
			}

			// A registry takes no count and no hours, so no note about either may
			// appear under its amount.
			if got.CountAssumed || got.HoursAssumed {
				t.Errorf("For() CountAssumed and HoursAssumed = %t and %t, want false and false: a registry is billed by what it stores",
					got.CountAssumed, got.HoursAssumed)
			}
		})
	}
}

// maybe returns v as a pointer when v is not 0, and nil when it is: an unset
// inventory number is absent, never 0.
func maybe(v float64) *float64 {
	if v == 0 {
		return nil
	}

	return number(v)
}

// countInt returns v as a count pointer.
func countInt(v int) *int {
	return &v
}

// Package upcloud_test pins the UpCloud catalog adapter: the target contract in
// internal/adapter/target/targettest, the snapshot header the catalog reports, the
// plans, prices and fixed monthly fees the snapshot records and the default region
// they estimate in, the monthly billing cap of its server and node plans (ADR 0029)
// and the estimate that cap gives through the embedded catalog, the rule the
// multi-node database prices follow from the single-node ones, a golden change
// detector for the parsed catalog, the declared EU zones, that a
// cancelled run reads nothing, that no error of one target names another, and the
// verdicts PRD 77 asks of the data: categories UpCloud does not serve are a
// blocker, no offering claims zone-level high availability, and every capability
// that holds only on some plans lives on a tier variant named after that plan,
// with the base offering not listing it (ADR 0011). Since PRD #552 milestone 7 the
// snapshot also serves cache.redis (Valkey, on a 1-node offering and a per-node
// 2-node tier), network.loadbalancer (unpriced, with neither udp nor ipv6, and a
// Production tier that adds node-high-availability) and
// storage.file (an NFS share and its encrypted variant, priced the GiB-month), and
// it serves no MongoDB, topic, serverless container or registry. Since PRD #571
// milestone 6 it also serves search.opensearch: *Managed OpenSearch*, the 1-node
// Development plans, and *Managed OpenSearch Multi-node*, the 3-node Business
// ones, which adds node-high-availability; it still serves no messaging.kafka,
// because UpCloud runs no Kafka. The snapshot document format
// itself, its strictness, its errors and the SOURCES.md rule are pinned once, in
// the shared reader's own tests (internal/adapter/target/snapshot). It is
// black-box: only the package's exported API is used.
package upcloud_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/internal/adapter/target/snapshot"
	"github.com/timothymamo/shift2eu/internal/adapter/target/targettest"
	"github.com/timothymamo/shift2eu/internal/adapter/target/upcloud"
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
var _ analysis.CatalogSource = upcloud.New()

// The catalog the adapter embeds, and the golden file its parsed form renders to.
// Both are relative to this package's directory.
const (
	catalogFile = "catalog.json"
	goldenFile  = "testdata/catalog.golden"
)

// wantRegions is the EU zone list catalog.json declares, written out here so the
// test cannot agree with a wrong declaration by construction: the contract
// expectations below and TestRegions compare against this list, never against
// what Regions() returns. A zone is one UpCloud data centre, and PRD 77 keeps the
// catalog to zones in EU member states, in the order the file lists them.
func wantRegions() []string {
	return []string{"de-fra1", "dk-cph1", "es-mad1", "fi-hel1", "fi-hel2", "nl-ams1", "pl-waw1", "se-sto1"}
}

// nonEUZones are UpCloud zones outside the EU: London and Stavanger, which PRD 77
// leaves out with the United Kingdom and Norway, and the Americas and
// Asia-Pacific. The guard is readable on purpose: it names what a refresh must
// not add.
var nonEUZones = []string{"uk-lon1", "no-svg1", "us-nyc1", "us-chi1", "us-sjo1", "sg-sin1", "au-syd1"}

// objectStorageZones are the zones that host one of UpCloud's Managed Object
// Storage regions: EUROPE-1 in fi-hel2, EUROPE-2 in de-fra1, EUROPE-3 in se-sto1
// and EUROPE-4 in dk-cph1. The snapshot places Object Storage by the zone hosting
// each region, the way PRD 77 decides, so it is the one offering that is not in
// every declared zone.
func objectStorageZones() []string {
	return []string{"de-fra1", "dk-cph1", "fi-hel2", "se-sto1"}
}

// TestCatalogContract runs the target contract suite every target adapter must
// pass: the display name, every offering only in a declared EU zone, the six
// categories PRD 77 requires, the same catalog on every call, and cancellation.
func TestCatalogContract(t *testing.T) {
	t.Parallel()

	targettest.Run(t, upcloud.New(), targettest.Expectations{
		Target:        "UpCloud",
		Regions:       wantRegions(),
		DefaultRegion: "de-fra1",
		Categories: []taxonomy.Category{
			taxonomy.ComputeVM,
			taxonomy.KubernetesManaged,
			taxonomy.StorageObject,
			taxonomy.StorageBlock,
			taxonomy.DatabasePostgreSQL,
			taxonomy.DatabaseMySQL,
			taxonomy.CacheRedis,
			taxonomy.NetworkLoadBalancer,
			taxonomy.StorageFile,
			taxonomy.SearchOpenSearch,
		},
	})
}

// catalogOf returns the catalog a fresh source serves.
func catalogOf(t *testing.T) catalog.Catalog {
	t.Helper()

	cat, err := upcloud.New().Catalog(t.Context())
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

	snap := catalogOf(t).Snapshot()

	// The prices were read from the maintainer's saved browser copy of the pricing
	// page, because upcloud.com refuses automated clients outside /docs/ (403). So
	// the snapshot cites that page exactly, not the documentation root it cited
	// before prices, which no price comes from (ADR 0024).
	const wantSourceURL = "https://upcloud.com/pricing/"
	if snap.SourceURL != wantSourceURL {
		t.Errorf("Snapshot().SourceURL = %s, want %s",
			text.Quote(snap.SourceURL), text.Quote(wantSourceURL))
	}

	// The date the prices were taken, not the date the catalog capabilities were
	// last refreshed (ADR 0024).
	wantRetrievedOn := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	if !snap.RetrievedOn.Equal(wantRetrievedOn) {
		t.Errorf("Snapshot().RetrievedOn = %s, want %s",
			snap.RetrievedOn.Format(time.RFC3339), wantRetrievedOn.Format(time.RFC3339))
	}

	if got := snap.RetrievedOn.Location(); got != time.UTC {
		t.Errorf("Snapshot().RetrievedOn location = %v, want time.UTC", got)
	}
}

// TestCatalogPlansAndPrices pins PRD #190 milestone 5: the snapshot records what an
// estimate needs (ADR 0024). Every offering of a category priced by plan sells at
// least one plan, every offering of a category priced per GiB of storage lists at
// least one storage price, every price is a positive monthly amount in EUR, and
// every offering available in the default region can be priced there, so an
// estimate for that region never borrows another region's price and never reads a
// missing price as zero. An offering that sells plans for servers or clusters
// also lists a storage price, so the estimate can price the disk above what the
// plan includes from the same offering. leftOut names the offerings those rules
// are waived for, with the reason, because the snapshot cannot express their price
// as a plan or a storage price; it is empty today and an entry is a finding to
// explain in SOURCES.md. extraStorageLeftOut waives that storage-price rule
// alone for an offering whose plans must still be pinned. A waiver only holds while
// the rule it waives would still fail: an entry that names no offering of the
// catalog, or that waives a rule the data now meets, fails the test, so a refresh
// cannot leave a waiver silently in place.
func TestCatalogPlansAndPrices(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	// The zone estimates use when the user names none: de-fra1 hosts every
	// offering in the snapshot, Managed Object Storage included (EUROPE-2 lives
	// there), so no offering is unpriceable in the default region, and it is the
	// existing default.
	const wantRegion = "de-fra1"
	if got := cat.Snapshot().DefaultRegion; got != wantRegion {
		t.Errorf("Snapshot().DefaultRegion = %s, want %s", text.Quote(got), text.Quote(wantRegion))
	}

	// planCategories are the categories PRD #190 prices by plan: a server or a
	// managed cluster runs on one, so does a managed database node, so does a
	// cache node (PRD #552, ADR 0046), and so does an OpenSearch data node (PRD
	// #571, ADR 0047). UpCloud sells no bare metal, so compute.baremetal is absent
	// (ADR 0023). A database, cache or search plan's price is the price of one
	// node, because ADR 0025 counts nodes in size.count and the estimate
	// multiplies the plan price by it.
	planCategories := []taxonomy.Category{
		taxonomy.ComputeVM,
		taxonomy.KubernetesManaged,
		taxonomy.DatabasePostgreSQL,
		taxonomy.DatabaseMySQL,
		taxonomy.CacheRedis,
		taxonomy.SearchOpenSearch,
	}

	// storageCategories are the categories PRD #190 prices per GiB of storage
	// kept: block volumes, objects, a file share (PRD #552) and the storage a
	// managed database uses. Valkey sells no storage volume, so its offerings are
	// not one of them, and neither is OpenSearch's: UpCloud bundles the storage
	// into each plan and publishes no per-GiB price for more, so an OpenSearch
	// offering is priced by plan alone (PRD #571 milestone 6).
	storageCategories := []taxonomy.Category{
		taxonomy.StorageBlock,
		taxonomy.StorageObject,
		taxonomy.StorageFile,
		taxonomy.DatabasePostgreSQL,
		taxonomy.DatabaseMySQL,
	}

	// planStorageCategories are the categories whose plans come with disk that a
	// resource may outgrow: a server, a managed cluster and an OpenSearch data
	// node (PRD #571 milestone 6), whose plan includes storage per node, but not a
	// managed database, whose storage volume is priced on its own offerings
	// already, and not a managed cache, whose plans include no storage at all.
	planStorageCategories := []taxonomy.Category{
		taxonomy.ComputeVM,
		taxonomy.KubernetesManaged,
		taxonomy.SearchOpenSearch,
	}

	// leftOut exempts an offering from the coverage and plan-storage rules, never
	// from the price rules, and gives the reason. It is empty today: an entry is a
	// finding to explain in this test and in SOURCES.md, not a way past a refresh.
	leftOut := map[string]string{}

	// kubernetesWorkerStorageLeftOut is why both managed Kubernetes offerings are
	// waived from the extra-storage rule: the reason is the same for both.
	const kubernetesWorkerStorageLeftOut = "UpCloud publishes no per-GiB price for worker-node storage, " +
		"and its node-group example does not match a Cloud Server storage tier; see SOURCES.md"

	// openSearchNodeStorageLeftOut is why both managed OpenSearch offerings are
	// waived from the extra-storage rule: the reason is the same for both.
	const openSearchNodeStorageLeftOut = "additional disk is sold (changelog 2025-05-26) but unpriced on the " +
		"pricing page; see SOURCES.md"

	// extraStorageLeftOut waives only the extra-storage rule, never the plan rule or
	// the price rules, and gives the reason. The managed Kubernetes offerings keep
	// the plans their nodes run on pinned, because the snapshot does price those;
	// only the storage above what a plan includes has no price the snapshot can
	// record. Both managed OpenSearch offerings are waived the same way: their
	// plans include storage per node, and UpCloud sells additional disk without
	// pricing it, so the GiB above a plan has no price to record. It is a finding
	// to explain in this test and in SOURCES.md, not a way past a refresh.
	extraStorageLeftOut := map[string]string{
		"Managed Kubernetes":            kubernetesWorkerStorageLeftOut,
		"Managed Kubernetes Production": kubernetesWorkerStorageLeftOut,
		managedOpenSearchName:           openSearchNodeStorageLeftOut,
		openSearchMultiNodeName:         openSearchNodeStorageLeftOut,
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

		// PRD #190 estimates a resource as the plan price times its count and the
		// hours it runs, plus the storage above what the plan includes, priced per
		// GiB. That second summand can only come from a storage price of the same
		// offering as the plan, so an offering that sells plans servers and
		// clusters run on needs both, or every sized resource asking for more disk
		// than the plan includes would be "not estimated".
		extraStorageReason, extraStorageExempt := extraStorageLeftOut[o.Name]
		if extraStorageExempt {
			t.Logf("offering %s is left out of the extra-storage rule: %s", text.Quote(o.Name), extraStorageReason)
		}

		if !exempt && !extraStorageExempt && servesAny(o, planStorageCategories) && len(o.Plans) > 0 && len(o.StoragePrices) == 0 {
			t.Errorf("offering %s lists plans but no storage price, want at least one: the monthly estimate prices the storage above a plan's included storage per GiB, from the same offering",
				text.Quote(o.Name))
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

	// A waiver is a finding, not a way past a refresh: it is only valid while the
	// rule it waives would still fail for that offering. A refresh renames or prices
	// offerings, and a waiver that outlived its finding would silently skip a rule the
	// data now meets, so each entry is checked against the catalog instead of trusted.
	// The names are iterated in sorted order, so a failure names the same offering on
	// every run whatever the map order.
	byName := make(map[string]catalog.Offering, len(cat.Offerings()))
	for _, o := range cat.Offerings() {
		byName[o.Name] = o
	}

	for _, name := range slices.Sorted(maps.Keys(leftOut)) {
		o, found := byName[name]
		if !found {
			t.Errorf("leftOut names offering %s, want an offering of the catalog: the waiver names no offering and should be removed",
				text.Quote(name))

			continue
		}

		// leftOut waives the plan rule and the storage-price rule, so it is still
		// needed only while one of them would fail: the offering serves a category
		// priced by plan or per GiB of storage and lists neither a plan nor a storage
		// price. Once it lists either, remove the entry and its reason.
		needsWaiver := (servesAny(o, planCategories) || servesAny(o, storageCategories)) &&
			len(o.Plans) == 0 && len(o.StoragePrices) == 0
		if !needsWaiver {
			t.Errorf("offering %s is now priced; remove its waiver from leftOut: it serves %v and lists %d plans and %d storage prices",
				text.Quote(name), o.Categories, len(o.Plans), len(o.StoragePrices))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(extraStorageLeftOut)) {
		o, found := byName[name]
		if !found {
			t.Errorf("extraStorageLeftOut names offering %s, want an offering of the catalog: the waiver names no offering and should be removed",
				text.Quote(name))

			continue
		}

		// The extra-storage rule fails only for an offering that lists a plan and no
		// storage price, so the waiver is still needed only while the offering lists
		// plans and no storage price. Once it lists a storage price, remove the entry
		// and its reason.
		needsWaiver := len(o.Plans) > 0 && len(o.StoragePrices) == 0
		if !needsWaiver {
			t.Errorf("offering %s is now priced; remove its waiver from extraStorageLeftOut: it lists %d plans and %d storage prices",
				text.Quote(name), len(o.Plans), len(o.StoragePrices))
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

// TestCatalogFixedFees pins the fixed monthly fee per Kubernetes cluster the
// snapshot records (ADR 0026, PRD #190 milestone 5): UpCloud charges the
// Production control plane per cluster in every zone, and includes the
// Development control plane of the base offering, which its pricing page lists
// as "€0/mo" and its billing page as "Free of charge". The Production plan is
// billed by the hour, and its pricing page's "€60/mo" is a 30-day estimate
// ("Monthly prices are estimates based on a 30-day month"), so the fee is
// converted the way ADR 0024's prices are, at 730 hours: 60 × 730 / 720 = 60.8333.
// The free fee is recorded as 0.00 and not left out: the boolean of FixedFee
// tells a free control plane from one the snapshot has no fee for. Every other
// offering charges no fixed fee, so no estimate adds one where UpCloud publishes
// none.
func TestCatalogFixedFees(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	// feePerOffering is the control-plane fee each offering charges per cluster in
	// every one of its zones: the Production plan's hourly fee converted to
	// 60.8333 EUR, and 0.00 where the base offering stands for the Development
	// plan, which UpCloud includes.
	const (
		productionControlPlane  = catalog.Amount(608_333)
		developmentControlPlane = catalog.Amount(0)
	)

	feePerOffering := map[string]catalog.Amount{
		"Managed Kubernetes Production": productionControlPlane,
		"Managed Kubernetes":            developmentControlPlane,
	}

	for _, o := range cat.Offerings() {
		want, charges := feePerOffering[o.Name]

		if !charges {
			if o.FixedFees != nil {
				t.Errorf("offering %s lists fixed fees %v, want none: UpCloud publishes a control-plane fee for its Kubernetes offerings only",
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

		// The fee is the same in every zone of the offering, so the regions come
		// from the catalog: a zone added to the offering carries the fee too, and a
		// snapshot that leaves the fee out there fails here instead of reading as a
		// free control plane in that zone (ADR 0026).
		for _, region := range o.Regions {
			got, ok := o.FixedFee(region)
			if !ok {
				t.Errorf("offering %s reports no fixed fee in region %s, want %s",
					text.Quote(o.Name), text.Quote(region), want)

				continue
			}

			if got != want {
				t.Errorf("offering %s: FixedFee(%s) = %s, want %s",
					text.Quote(o.Name), text.Quote(region), got, want)
			}
		}

		// And the fees name those regions and no others: an every-region fee names
		// all of them, a per-zone list holds exactly these.
		if diff := cmp.Diff(o.Regions, feeRegions(o)); diff != "" {
			t.Errorf("offering %s: the regions its fixed fees name are not its regions (-want +got):\n%s",
				text.Quote(o.Name), diff)
		}
	}

	// The expectation names the two Kubernetes offerings alone, so an entry that
	// outlived a rename is a finding rather than a silent pass. The names are
	// iterated in sorted order, so a failure names the same offering on every run
	// whatever the map order.
	byName := make(map[string]catalog.Offering, len(cat.Offerings()))
	for _, o := range cat.Offerings() {
		byName[o.Name] = o
	}

	for _, name := range slices.Sorted(maps.Keys(feePerOffering)) {
		if _, found := byName[name]; !found {
			t.Errorf("feePerOffering names offering %s, want an offering of the catalog: the entry names no offering and should be removed",
				text.Quote(name))
		}
	}
}

// The new offerings' names, as the snapshot writes them, shared by the tests
// PRD #552 milestone 7 adds.
const (
	managedValkeyName          = "Managed Valkey"
	valkeyMultiNodeName        = "Managed Valkey Multi-node"
	loadBalancerName           = "Managed Load Balancer"
	loadBalancerProductionName = "Managed Load Balancer Production"
	fileStorageName            = "File Storage"
	fileEncryptedName          = "File Storage Encrypted"
)

// fileStorageZones are the zones the availability page marks File Storage
// available in (read 2026-11-27): every declared EU zone but Madrid and Warsaw.
func fileStorageZones() []string {
	return []string{"de-fra1", "dk-cph1", "fi-hel1", "fi-hel2", "nl-ams1", "se-sto1"}
}

// The OpenSearch offerings' names, as the snapshot writes them, shared by the
// tests PRD #571 milestone 6 adds.
const (
	managedOpenSearchName   = "Managed OpenSearch"
	openSearchMultiNodeName = "Managed OpenSearch Multi-node"
)

// TestNewCategoryOfferingPrices pins PRD #552 milestone 7 on the embedded
// snapshot: the offerings the three new categories gain, the zones each is
// available in, and the plans and prices UpCloud publishes for them.
//
// Both Valkey tiers are the configurations page's plans at the pricing page's
// monthly price, converted at 730/720 like every database price (ADR 0024).
// *Managed Valkey* sells the eight 1-node plans, the €8 1x1xCPU-1GB one included
// (milestone 7's decision D2). *Managed Valkey Multi-node* sells the seven
// 2-node plans, whose page price covers the whole service, at the per-node price
// the page price ÷ 2 × 730 / 720 gives, rounded once (decision D1). File Storage
// is sold per GiB, at the page's €0.15 a GiB a month converted to 0.1521, the
// same for both of its variants since encryption at rest is free (decision D3).
// Neither load balancer offering is sold by plan and neither carries a price:
// the maintainer's 2026-11-27 reversal of decision D4, which the saved product
// page's High-availability nodes and its rolling updates justify, gives the
// product a Production tier variant and leaves D4's pricing half alone, so the
// estimate of a load balancer stays "not priced" rather than zero.
//
// PRD #571 milestone 6 adds the two OpenSearch offerings the subtests below pin:
// the pricing page's "Search and analytics" tabs, read 2026-11-27, with
// *Managed OpenSearch* selling the Development table's 1-node plans and *Managed
// OpenSearch Multi-node* the Business table's 3-node ones. The 6- to 15-node
// Business plans and the Premium tab are not plans of the snapshot: their node
// counts are not catalog fields a resource could prefer them by (ADR 0011), and
// SOURCES.md records that.
func TestNewCategoryOfferingPrices(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	t.Run("regions", func(t *testing.T) {
		t.Parallel()

		// Both Valkey tiers and both load balancer offerings are available in every
		// declared EU zone, the Production variant included: a tier adds nodes, not
		// data centres; File Storage is not in Madrid or Warsaw yet (its
		// availability page marks those two unavailable), and both OpenSearch tiers
		// are in all eight, the availability page listing the product's zones with
		// no per-plan caveat.
		tests := []struct {
			offering string
			want     []string
		}{
			{offering: managedValkeyName, want: wantRegions()},
			{offering: valkeyMultiNodeName, want: wantRegions()},
			{offering: loadBalancerName, want: wantRegions()},
			{offering: loadBalancerProductionName, want: wantRegions()},
			{offering: fileStorageName, want: fileStorageZones()},
			{offering: fileEncryptedName, want: fileStorageZones()},
			{offering: managedOpenSearchName, want: wantRegions()},
			{offering: openSearchMultiNodeName, want: wantRegions()},
		}

		for _, tc := range tests {
			t.Run(tc.offering, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)

				if diff := cmp.Diff(tc.want, o.Regions); diff != "" {
					t.Errorf("offering %s zones mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
				}
			})
		}
	})

	t.Run("valkey plans", func(t *testing.T) {
		t.Parallel()

		// The memory is per node and the price is the price of one node: ADR 0025
		// counts the nodes of a cache in size.count, and the estimate multiplies
		// the plan price by it, so a 2-node plan's stored price is half the page's
		// whole-service figure, not the whole figure.
		tests := []struct {
			name               string
			offering           string
			plan               string
			wantVCPUs          int64
			wantMemoryMilliGiB int64
			wantAmount         catalog.Amount
		}{
			// Managed Valkey: the 1-node table's monthly price × 730 / 720.
			{name: "managed-valkey/1x1xCPU-1GB", offering: managedValkeyName, plan: "1x1xCPU-1GB", wantVCPUs: 1, wantMemoryMilliGiB: 1_000, wantAmount: catalog.Amount(81_111)},
			{name: "managed-valkey/1x1xCPU-2GB", offering: managedValkeyName, plan: "1x1xCPU-2GB", wantVCPUs: 1, wantMemoryMilliGiB: 2_000, wantAmount: catalog.Amount(506_944)},
			{name: "managed-valkey/1x2xCPU-4GB", offering: managedValkeyName, plan: "1x2xCPU-4GB", wantVCPUs: 2, wantMemoryMilliGiB: 4_000, wantAmount: catalog.Amount(912_500)},
			{name: "managed-valkey/1x2xCPU-8GB", offering: managedValkeyName, plan: "1x2xCPU-8GB", wantVCPUs: 2, wantMemoryMilliGiB: 8_000, wantAmount: catalog.Amount(1_216_667)},
			{name: "managed-valkey/1x2xCPU-14GB", offering: managedValkeyName, plan: "1x2xCPU-14GB", wantVCPUs: 2, wantMemoryMilliGiB: 14_000, wantAmount: catalog.Amount(1_622_222)},
			{name: "managed-valkey/1x4xCPU-28GB", offering: managedValkeyName, plan: "1x4xCPU-28GB", wantVCPUs: 4, wantMemoryMilliGiB: 28_000, wantAmount: catalog.Amount(3_041_667)},
			{name: "managed-valkey/1x8xCPU-56GB", offering: managedValkeyName, plan: "1x8xCPU-56GB", wantVCPUs: 8, wantMemoryMilliGiB: 56_000, wantAmount: catalog.Amount(5_981_944)},
			{name: "managed-valkey/1x16xCPU-112GB", offering: managedValkeyName, plan: "1x16xCPU-112GB", wantVCPUs: 16, wantMemoryMilliGiB: 112_000, wantAmount: catalog.Amount(11_761_111)},
			// Managed Valkey Multi-node: the 2-node table's whole-plan price ÷ 2 × 730 / 720, per node, rounded once.
			{name: "managed-valkey-multi-node/2x1xCPU-2GB", offering: valkeyMultiNodeName, plan: "2x1xCPU-2GB", wantVCPUs: 1, wantMemoryMilliGiB: 2_000, wantAmount: catalog.Amount(506_944)},
			{name: "managed-valkey-multi-node/2x2xCPU-4GB", offering: valkeyMultiNodeName, plan: "2x2xCPU-4GB", wantVCPUs: 2, wantMemoryMilliGiB: 4_000, wantAmount: catalog.Amount(861_806)},
			{name: "managed-valkey-multi-node/2x2xCPU-8GB", offering: valkeyMultiNodeName, plan: "2x2xCPU-8GB", wantVCPUs: 2, wantMemoryMilliGiB: 8_000, wantAmount: catalog.Amount(1_165_972)},
			{name: "managed-valkey-multi-node/2x2xCPU-14GB", offering: valkeyMultiNodeName, plan: "2x2xCPU-14GB", wantVCPUs: 2, wantMemoryMilliGiB: 14_000, wantAmount: catalog.Amount(1_571_528)},
			{name: "managed-valkey-multi-node/2x4xCPU-28GB", offering: valkeyMultiNodeName, plan: "2x4xCPU-28GB", wantVCPUs: 4, wantMemoryMilliGiB: 28_000, wantAmount: catalog.Amount(3_041_667)},
			{name: "managed-valkey-multi-node/2x8xCPU-56GB", offering: valkeyMultiNodeName, plan: "2x8xCPU-56GB", wantVCPUs: 8, wantMemoryMilliGiB: 56_000, wantAmount: catalog.Amount(5_931_250)},
			{name: "managed-valkey-multi-node/2x16xCPU-112GB", offering: valkeyMultiNodeName, plan: "2x16xCPU-112GB", wantVCPUs: 16, wantMemoryMilliGiB: 112_000, wantAmount: catalog.Amount(11_761_111)},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)
				p := planNamed(t, o, tc.plan)

				if p.VCPUs != tc.wantVCPUs {
					t.Errorf("offering %s plan %s vCPUs = %d, want %d: the configurations page's CPU-core column, per node",
						text.Quote(o.Name), text.Quote(p.Name), p.VCPUs, tc.wantVCPUs)
				}

				if p.MemoryMilliGiB != tc.wantMemoryMilliGiB {
					t.Errorf("offering %s plan %s memory = %d thousandths of a GiB, want %d: the page's memory column, per node",
						text.Quote(o.Name), text.Quote(p.Name), p.MemoryMilliGiB, tc.wantMemoryMilliGiB)
				}

				// No Valkey plan is sold with storage: UpCloud sells no separate
				// volume for it.
				if p.IncludedStorageGiB != 0 {
					t.Errorf("offering %s plan %s included storage = %d GiB, want 0: UpCloud includes no storage volume in a Valkey plan",
						text.Quote(o.Name), text.Quote(p.Name), p.IncludedStorageGiB)
				}

				for _, region := range o.Regions {
					got, ok := o.PlanPrice(tc.plan, region)
					if !ok {
						t.Errorf("offering %s lists no price for plan %s in zone %s, want %s a month",
							text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), tc.wantAmount)

						continue
					}

					if got != tc.wantAmount {
						t.Errorf("offering %s plan %s price in zone %s = %s, want %s: the page's monthly price per node × 730 / 720 (milestone 7's decision D1 for the 2-node tier)",
							text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), got, tc.wantAmount)
					}
				}
			})
		}
	})

	t.Run("opensearch plans", func(t *testing.T) {
		t.Parallel()

		// UpCloud bundles the storage into an OpenSearch plan, so a plan carries the
		// storage its page price covers, and the page's figure is the tier's total:
		// 120, 240 and 420 GiB for a three-node Business plan, 40, 80 and 140 GiB a
		// node. The snapshot records it per node, the way ADR 0025 counts a
		// cluster's nodes in size.count and the estimate prices the storage above
		// the included figure per node. Cores and memory are per node, as for
		// Valkey, and the stored price is the price of one node: the Development
		// table's monthly price × 730 / 720 for the 1-node tier, the Business
		// table's whole-service price ÷ 3 × 730 / 720 for the 3-node one, rounded
		// once (ADR 0024). The plan names are UpCloud's own identifiers, node count
		// first and the tier's total storage last; the configurations page's
		// backup-days suffix (`-1D`, `-3D`) is not part of the name, because backup
		// retention is no catalog field.
		tests := []struct {
			name               string
			offering           string
			plan               string
			wantVCPUs          int64
			wantMemoryMilliGiB int64
			wantStorageGiB     int64
			wantAmount         catalog.Amount
		}{
			// Managed OpenSearch: the Development table's 1-node monthly price × 730 / 720.
			{name: "managed-opensearch/1x2xCPU-4GB-80GB", offering: managedOpenSearchName, plan: "1x2xCPU-4GB-80GB", wantVCPUs: 2, wantMemoryMilliGiB: 4_000, wantStorageGiB: 80, wantAmount: catalog.Amount(1_013_889)},
			{name: "managed-opensearch/1x2xCPU-8GB-160GB", offering: managedOpenSearchName, plan: "1x2xCPU-8GB-160GB", wantVCPUs: 2, wantMemoryMilliGiB: 8_000, wantStorageGiB: 160, wantAmount: catalog.Amount(1_520_833)},
			// Managed OpenSearch Multi-node: the Business 3-node table's whole-service price ÷ 3 × 730 / 720, per node, rounded once.
			{name: "managed-opensearch-multi-node/3x2xCPU-4GB-120GB", offering: openSearchMultiNodeName, plan: "3x2xCPU-4GB-120GB", wantVCPUs: 2, wantMemoryMilliGiB: 4_000, wantStorageGiB: 40, wantAmount: catalog.Amount(946_296)},
			{name: "managed-opensearch-multi-node/3x2xCPU-8GB-240GB", offering: openSearchMultiNodeName, plan: "3x2xCPU-8GB-240GB", wantVCPUs: 2, wantMemoryMilliGiB: 8_000, wantStorageGiB: 80, wantAmount: catalog.Amount(1_351_852)},
			{name: "managed-opensearch-multi-node/3x2xCPU-14GB-420GB", offering: openSearchMultiNodeName, plan: "3x2xCPU-14GB-420GB", wantVCPUs: 2, wantMemoryMilliGiB: 14_000, wantStorageGiB: 140, wantAmount: catalog.Amount(1_960_185)},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)
				p := planNamed(t, o, tc.plan)

				if p.VCPUs != tc.wantVCPUs {
					t.Errorf("offering %s plan %s vCPUs = %d, want %d: the pricing page's cores column, per node",
						text.Quote(o.Name), text.Quote(p.Name), p.VCPUs, tc.wantVCPUs)
				}

				if p.MemoryMilliGiB != tc.wantMemoryMilliGiB {
					t.Errorf("offering %s plan %s memory = %d thousandths of a GiB, want %d: the page's memory column, per node",
						text.Quote(o.Name), text.Quote(p.Name), p.MemoryMilliGiB, tc.wantMemoryMilliGiB)
				}

				// The page's storage column is the tier's total; per node it is that
				// figure ÷ the tier's nodes, which is the figure the estimate compares a
				// resource's per-node storage against.
				if p.IncludedStorageGiB != tc.wantStorageGiB {
					t.Errorf("offering %s plan %s included storage = %d GiB, want %d: the page's storage column ÷ the tier's nodes",
						text.Quote(o.Name), text.Quote(p.Name), p.IncludedStorageGiB, tc.wantStorageGiB)
				}

				for _, region := range o.Regions {
					got, ok := o.PlanPrice(tc.plan, region)
					if !ok {
						t.Errorf("offering %s lists no price for plan %s in zone %s, want %s a month",
							text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), tc.wantAmount)

						continue
					}

					if got != tc.wantAmount {
						t.Errorf("offering %s plan %s price in zone %s = %s, want %s: the page's monthly price of one node × 730 / 720, the whole-service price ÷ the tier's nodes first for the 3-node one",
							text.Quote(o.Name), text.Quote(tc.plan), text.Quote(region), got, tc.wantAmount)
					}
				}
			})
		}
	})

	t.Run("plan counts", func(t *testing.T) {
		t.Parallel()

		// The plans subtests walk the plans their tables name, so a plan present in
		// the snapshot and absent here would go unnoticed: pin each offering's count
		// too, 8 on the 1-node Valkey offering and the seven 2-node plans on its
		// multi-node tier (decision D1), the two Development plans on *Managed
		// OpenSearch* and the three 3-node Business plans on *Managed OpenSearch
		// Multi-node* (PRD #571 milestone 6: the 6- to 15-node plans and the
		// Premium tab are left out).
		tests := []struct {
			offering string
			want     int
		}{
			{offering: managedValkeyName, want: 8},
			{offering: valkeyMultiNodeName, want: 7},
			{offering: managedOpenSearchName, want: 2},
			{offering: openSearchMultiNodeName, want: 3},
		}

		for _, tc := range tests {
			t.Run(tc.offering, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)

				if len(o.Plans) != tc.want {
					t.Errorf("offering %s lists %d plans, want %d: %v",
						text.Quote(o.Name), len(o.Plans), tc.want, planNames(o.Plans))
				}
			})
		}
	})

	t.Run("file storage price", func(t *testing.T) {
		t.Parallel()

		// The page's "€0.15 per GiB" for a 30-day month, converted at 730/720:
		// 0.1521 a GiB a month, the same in every zone that hosts the share and
		// on both variants, since encryption at rest is free (decision D3).
		const want = catalog.Amount(1_521)

		for _, name := range []string{fileStorageName, fileEncryptedName} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, name)

				if len(o.Plans) != 0 {
					t.Errorf("offering %s lists plans %v, want none: a file share is priced per GiB, not by plan",
						text.Quote(o.Name), planNames(o.Plans))
				}

				for _, region := range o.Regions {
					got, ok := o.StoragePrice(region)
					if !ok {
						t.Errorf("offering %s lists no storage price in zone %s, want %s a GiB a month",
							text.Quote(o.Name), text.Quote(region), want)

						continue
					}

					if got != want {
						t.Errorf("offering %s storage price in zone %s = %s, want %s: the page's €0.15 a GiB a month × 730 / 720",
							text.Quote(o.Name), text.Quote(region), got, want)
					}
				}
			})
		}
	})

	t.Run("no price on the load balancers", func(t *testing.T) {
		t.Parallel()

		// Decision D4's pricing half: UpCloud sells the load balancer by an
		// Essentials, Development or Production plan whose price depends on a size
		// an inventory never records, so the snapshot records no plan and no price
		// on either offering, and the estimate says "not priced" rather than zero.
		// The maintainer's 2026-11-27 reversal of D4, for failover, adds the
		// Production variant and changes nothing about the pricing: a tier adds
		// nodes, not a published price the snapshot could record.
		for _, name := range []string{loadBalancerName, loadBalancerProductionName} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, name)

				if !slices.Contains(o.Categories, taxonomy.NetworkLoadBalancer) {
					t.Errorf("offering %s categories = %v, want them to include %s",
						text.Quote(o.Name), o.Categories, text.Quote(string(taxonomy.NetworkLoadBalancer)))
				}

				if len(o.Plans) != 0 {
					t.Errorf("offering %s lists plans %v, want none: the snapshot prices no load balancer plan",
						text.Quote(o.Name), planNames(o.Plans))
				}

				if len(o.StoragePrices) != 0 {
					t.Errorf("offering %s lists %d storage prices, want none", text.Quote(o.Name), len(o.StoragePrices))
				}

				if len(o.FixedFees) != 0 {
					t.Errorf("offering %s lists fixed fees %v, want none: UpCloud charges no fee on top of a load balancer plan",
						text.Quote(o.Name), o.FixedFees)
				}
			})
		}
	})

	t.Run("capabilities", func(t *testing.T) {
		t.Parallel()

		// ADR 0011's tier-variant rule read off the new categories: an offering
		// lists the capabilities every tier of its product provides, and a tier
		// variant lists those and the one it adds. No page read documents a
		// forwarding capability for UpCloud's load balancer -- its frontend network
		// is IPv4 only and it forwards tcp or http, never udp (decision D4) -- so
		// the base offering's list is exactly empty and neither offering claims
		// udp or ipv6, which is why a load balancer needing either is partial on
		// both. The one capability a tier adds is failover: the Production plan
		// runs a high-availability cluster of several nodes and updates it as
		// rolling updates, so node-high-availability lives on the Production
		// variant alone (decision D4, reversed by the maintainer on 2026-11-27).
		// OpenSearch (PRD #571 milestone 6) states encryption at rest with LUKS for
		// instances and backups and hourly and daily backups on every plan, so both
		// tiers list encryption-at-rest and snapshots; the multi-node tier alone
		// lists node-high-availability, because UpCloud places its nodes on
		// physically separated hosts and its high-availability page says "In the
		// event of a node failure, the remaining operational nodes continue to
		// handle client requests without interruption". Neither lists
		// point-in-time-restore: the backups page says there is none.
		tests := []struct {
			offering string
			want     []taxonomy.Capability
		}{
			{offering: loadBalancerName, want: nil},
			{offering: loadBalancerProductionName, want: []taxonomy.Capability{taxonomy.NodeHighAvailability}},
			{offering: managedValkeyName, want: []taxonomy.Capability{taxonomy.EncryptionAtRest, taxonomy.Snapshots}},
			{offering: valkeyMultiNodeName, want: []taxonomy.Capability{taxonomy.EncryptionAtRest, taxonomy.NodeHighAvailability, taxonomy.Snapshots}},
			{offering: fileStorageName, want: nil},
			{offering: fileEncryptedName, want: []taxonomy.Capability{taxonomy.EncryptionAtRest}},
			{offering: managedOpenSearchName, want: []taxonomy.Capability{taxonomy.EncryptionAtRest, taxonomy.Snapshots}},
			{offering: openSearchMultiNodeName, want: []taxonomy.Capability{taxonomy.EncryptionAtRest, taxonomy.NodeHighAvailability, taxonomy.Snapshots}},
		}

		for _, tc := range tests {
			t.Run(tc.offering, func(t *testing.T) {
				t.Parallel()

				o := offeringNamed(t, cat, tc.offering)

				if diff := cmp.Diff(tc.want, o.Capabilities); diff != "" {
					t.Errorf("offering %s capabilities mismatch, want exactly the product's own and its tier's (-want +got):\n%s",
						text.Quote(o.Name), diff)
				}
			})
		}
	})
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

// TestCatalogPlanBillingCapHours pins ADR 0029's data: UpCloud bills Cloud
// Servers and Kubernetes nodes by the hour, capped at 672 hours (24 h × 28 days)
// a month, so the three offerings whose plans are server or node plans carry
// that cap. Its databases, Valkey, OpenSearch, block storage, object storage and
// File Storage are charged by the hour with no cap, their monthly figures being
// for a 30-day, 730-hour month, so they carry none. The map names every offering,
// so a refresh that adds one cannot slip past the rule.
func TestCatalogPlanBillingCapHours(t *testing.T) {
	t.Parallel()

	want := map[string]int64{
		"Cloud Servers":                    672,
		"Managed Kubernetes":               672,
		"Managed Kubernetes Production":    672,
		"Block Storage":                    0,
		"Block Storage Encrypted":          0,
		"Managed Object Storage":           0,
		"Managed PostgreSQL":               0,
		"Managed PostgreSQL Multi-node":    0,
		"Managed MySQL":                    0,
		"Managed MySQL Multi-node":         0,
		"Managed Valkey":                   0,
		"Managed Valkey Multi-node":        0,
		"Managed Load Balancer":            0,
		"Managed Load Balancer Production": 0,
		"File Storage":                     0,
		"File Storage Encrypted":           0,
		"Managed OpenSearch":               0,
		"Managed OpenSearch Multi-node":    0,
	}

	offerings := catalogOf(t).Offerings()
	if len(offerings) != len(want) {
		t.Fatalf("Catalog.Offerings() returned %d offerings, want %d: every offering needs a billing-cap expectation",
			len(offerings), len(want))
	}

	for _, o := range offerings {
		hours, found := want[o.Name]
		if !found {
			t.Errorf("offering %s has no plan billing cap expectation, want one: the catalog changed",
				text.Quote(o.Name))

			continue
		}

		if o.PlanBillingCapHours != hours {
			t.Errorf("offering %s has PlanBillingCapHours %d, want %d",
				text.Quote(o.Name), o.PlanBillingCapHours, hours)
		}
	}
}

// TestBillingCapEstimateThroughEmbeddedCatalog pins ADR 0029's acceptance on the
// snapshot the adapter embeds: UpCloud bills one Cloud Servers server for at most
// 672 hours a month, so a server that runs half of that is estimated at half its
// plan's monthly price, and one that runs the cap, or the 730 hours of an average
// month, at all of it. The domain rule and the snapshot data are pinned apart, in
// internal/domain/estimate and TestCatalogPlanBillingCapHours; this joins the two
// through the real embedded catalog, mapped and estimated the way an assessment
// does it.
func TestBillingCapEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	// STARTER-1xCPU-1GB is the cheapest Cloud Servers plan that covers the one
	// vCPU and one GiB the resource has, at 3.00 EUR a month, and it includes the
	// 10 GiB the resource has, so the plan price is the whole estimate.
	tests := []struct {
		name        string
		hours       float64
		wantMonthly string
		wantExact   string
	}{
		{
			name:        "336 hours is half the 672-hour cap, so half the plan price",
			hours:       336,
			wantMonthly: "1.50",
			wantExact:   "3/2",
		},
		{
			name:        "672 hours, the cap, is the whole plan price",
			hours:       672,
			wantMonthly: "3.00",
			wantExact:   "3",
		},
		{
			name:        "730 hours, an average month, is the whole plan price",
			hours:       730,
			wantMonthly: "3.00",
			wantExact:   "3",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := inventory.Resource{
				ID:       "server-example",
				RawType:  "AWS::EC2::Instance",
				Category: taxonomy.ComputeVM,
				Region:   "eu-west-1",
				Size: &inventory.Size{
					VCPUs:      number(1),
					MemoryGiB:  number(1),
					StorageGiB: number(10),
					Count:      countOf(1),
				},
				Usage: &inventory.Usage{HoursPerMonth: number(tc.hours)},
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

			if !got.Estimated {
				t.Fatalf("For() Estimated = false, reason %s, want an estimate on a Cloud Servers plan",
					text.Quote(string(got.Reason)))
			}

			if got.Offering != "Cloud Servers" {
				t.Errorf("For() Offering = %s, want %s", text.Quote(got.Offering), text.Quote("Cloud Servers"))
			}

			const wantPlan = "STARTER-1xCPU-1GB"
			if got.Plan == nil || got.Plan.Name != wantPlan {
				t.Fatalf("For() Plan = %v, want %s", got.Plan, text.Quote(wantPlan))
			}

			if want := tc.wantMonthly; got.Monthly.String() != want {
				t.Errorf("For() Monthly.String() = %q, want %q", got.Monthly.String(), want)
			}

			if want := tc.wantExact; got.Monthly.Exact() != want {
				t.Errorf("For() Monthly.Exact() = %q, want %q", got.Monthly.Exact(), want)
			}

			// The plan is the whole estimate: it includes the resource's 10 GiB of
			// storage and Cloud Servers charges no fixed monthly fee.
			if diff := cmp.Diff(estimate.Breakdown{Plan: got.Monthly}, got.Breakdown); diff != "" {
				t.Errorf("For() Breakdown mismatch, want the plan alone (-want +got):\n%s", diff)
			}
		})
	}
}

// TestNodeCountEstimateThroughEmbeddedCatalog pins ADR 0055's node counts on the
// snapshot the adapter embeds: *Managed Valkey* bills exactly one node and
// *Managed Valkey Multi-node* bills two to three, so the estimate prices the plan
// at the resource's count clamped to those bounds, and chooses the tier that runs
// the resource's count, or, when neither runs it, the tier that runs the most
// nodes. A one-node 4 GiB cache is the 1-node tier's `1x2xCPU-4GB`
// at 91.25, which the multi-node tier's per-node 86.1806 can no longer undercut --
// decision D6 of PRD #552 milestone 7 priced it there, 5.6% low, and ADR 0055
// answers it -- a three-node one is three times the multi-node per-node
// price, and a four-node one is billed the multi-node tier's maximum of three,
// not the one node the 1-node tier would pretend to run. The domain rule and the
// snapshot data are pinned apart, in
// internal/domain/estimate and TestCatalogNodeCountsAndMinimumStorage; this joins
// the two through the real embedded catalog, mapped and estimated the way an
// assessment does it.
func TestNodeCountEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	// The per-node price of `2x2xCPU-4GB`: the pricing page's EUR 170 a month for
	// the whole 2-node service / 2 x 730 / 720, rounded once (decision D1).
	const (
		multiNodePlan   = "2x2xCPU-4GB"
		singleNodePlan  = "1x2xCPU-4GB"
		perNodeAmount   = catalog.Amount(861_806)
		singleNodePrice = catalog.Amount(912_500)
	)

	// The two tiers still tie: the 1-node tier's 4 GiB plan, which the tier
	// matching prefers (*Managed Valkey* comes first by name), costs 91.25
	// against the multi-node tier's per-node 86.1806. If a refresh flipped them,
	// the cases below would read as wrong expectations rather than a changed tie.
	singleNode := offeringNamed(t, cat, managedValkeyName)

	if got, ok := singleNode.PlanPrice(singleNodePlan, region); !ok || got != singleNodePrice {
		t.Fatalf("offering %s lists plan %s at %s in zone %s, want %s: the dearer of the two tied 4 GiB candidates",
			text.Quote(singleNode.Name), text.Quote(singleNodePlan), got, text.Quote(region), singleNodePrice)
	}

	tests := []struct {
		name            string
		count           int
		wantOffering    string
		wantPlan        string
		wantPlanPrice   catalog.Amount
		wantAmount      catalog.Amount
		wantBilledCount int64
		wantNodeCount   catalog.NodeCount
	}{
		{
			// Both tiers run one node, so the base tier's own plan wins: its
			// 91.25 against the multi-node tier's 2 × 86.1806.
			name:          "a one-node cache is priced at the 1-node tier",
			count:         1,
			wantOffering:  managedValkeyName,
			wantPlan:      singleNodePlan,
			wantPlanPrice: singleNodePrice,
			wantAmount:    singleNodePrice,
		},
		{
			// The 1-node tier cannot run two nodes, so only the multi-node tier
			// is considered, and it bills the two the resource has.
			name:          "a two-node cache is priced at the multi-node tier",
			count:         2,
			wantOffering:  valkeyMultiNodeName,
			wantPlan:      multiNodePlan,
			wantPlanPrice: perNodeAmount,
			wantAmount:    perNodeAmount * 2,
		},
		{
			name:          "a three-node cache is priced at the multi-node tier",
			count:         3,
			wantOffering:  valkeyMultiNodeName,
			wantPlan:      multiNodePlan,
			wantPlanPrice: perNodeAmount,
			wantAmount:    perNodeAmount * 3,
		},
		{
			// Neither tier runs four nodes, so the tier that runs the most nodes
			// wins and bills its maximum of three: 3 × 86.1806 = 258.5418, not the
			// 1-node tier's 91.25 for a service that runs a third of the nodes.
			name:            "a count no tier runs is billed at the maximum of the tier that runs the most nodes",
			count:           4,
			wantOffering:    valkeyMultiNodeName,
			wantPlan:        multiNodePlan,
			wantPlanPrice:   perNodeAmount,
			wantAmount:      perNodeAmount * 3,
			wantBilledCount: 3,
			wantNodeCount:   catalog.NodeCount{Min: 2, Max: 3},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// A cache needs no capability, so both tiers are direct candidates
			// and the node counts decide.
			r := inventory.Resource{
				ID:       "cache-example",
				RawType:  "AWS::ElastiCache::CacheCluster",
				Category: taxonomy.CacheRedis,
				Region:   "eu-west-1",
				Size: &inventory.Size{
					MemoryGiB: number(4),
					Count:     countOf(tc.count),
				},
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

			if !got.Estimated {
				t.Fatalf("For() Estimated = false, reason %s, want an estimate on a Valkey plan",
					text.Quote(string(got.Reason)))
			}

			if got.Offering != tc.wantOffering {
				t.Errorf("For() Offering = %s, want %s: the tier that runs the resource's count, chosen by its billed price",
					text.Quote(got.Offering), text.Quote(tc.wantOffering))
			}

			if got.Plan == nil || got.Plan.Name != tc.wantPlan {
				t.Fatalf("For() Plan = %v, want %s: the cheapest 4 GiB plan of the chosen tier",
					got.Plan, text.Quote(tc.wantPlan))
			}

			if want := estimate.FromAmount(tc.wantPlanPrice); !got.Plan.Price.Equal(want) {
				t.Errorf("For() Plan.Price = %s, want %s a month: the plan's price for one node",
					got.Plan.Price, want)
			}

			want := estimate.FromAmount(tc.wantAmount)

			if !got.Monthly.Equal(want) {
				t.Errorf("For() Monthly = %s, want %s: %d node(s) at the chosen tier's plan price",
					got.Monthly, want, tc.count)
			}

			if got.BilledCount != tc.wantBilledCount {
				t.Errorf("For() BilledCount = %d, want %d", got.BilledCount, tc.wantBilledCount)
			}

			if got.NodeCount != tc.wantNodeCount {
				t.Errorf("For() NodeCount = %+v, want %+v", got.NodeCount, tc.wantNodeCount)
			}

			// The plan is the whole estimate: a Valkey plan includes no storage
			// and neither tier charges a fixed monthly fee.
			if diff := cmp.Diff(estimate.Breakdown{Plan: want}, got.Breakdown); diff != "" {
				t.Errorf("For() Breakdown mismatch, want the plan alone (-want +got):\n%s", diff)
			}
		})
	}

	// The database tiers take the same key (issue #817): the base offering is the
	// single-node tier, the multi-node one runs two to three nodes, and a plan
	// includes no storage, so the 200 GiB is priced once — at 0.1014 a GiB on the
	// base tier and at the 2-node 0.2028 on the multi-node one.
	t.Run("database tiers", func(t *testing.T) {
		t.Parallel()

		databases := []struct {
			name            string
			count           int
			wantOffering    string
			wantPlanPrice   catalog.Amount
			wantMonthly     string
			wantExact       string
			wantBilledCount int64
			wantNodeCount   catalog.NodeCount
			wantPlanPart    string
			wantStoragePart string
		}{
			{
				// The 1-node tier is what a one-node cluster can buy: 60.8333 of
				// plan, not the multi-node tier's cheaper 57.7916 a node that only a
				// 2-node service can buy.
				name:            "a one-node PostgreSQL cluster is priced at the 1-node tier",
				count:           1,
				wantOffering:    "Managed PostgreSQL",
				wantPlanPrice:   608_333,
				wantMonthly:     "81.11",
				wantExact:       "811133/10000",
				wantPlanPart:    "608333/10000",
				wantStoragePart: "507/25",
			},
			{
				// The 1-node tier cannot run two nodes, so the multi-node tier is
				// the only candidate, and it bills the two: 2 × 57.7916 = 115.5832,
				// plus the 200 GiB once at the tier's 2-node 0.2028 = 40.56.
				name:            "a two-node PostgreSQL cluster is billed the multi-node tier's two nodes",
				count:           2,
				wantOffering:    "Managed PostgreSQL Multi-node",
				wantPlanPrice:   577_916,
				wantMonthly:     "156.14",
				wantExact:       "195179/1250",
				wantPlanPart:    "144479/1250",
				wantStoragePart: "1014/25",
			},
			{
				// Neither tier runs four nodes, so the tier that runs the most
				// nodes wins and bills its maximum of three: 3 × 57.7916 = 173.3748,
				// plus the same 40.56 of storage.
				name:            "a four-node PostgreSQL cluster is billed the multi-node tier's maximum of three",
				count:           4,
				wantOffering:    "Managed PostgreSQL Multi-node",
				wantPlanPrice:   577_916,
				wantMonthly:     "213.93",
				wantExact:       "534837/2500",
				wantBilledCount: 3,
				wantNodeCount:   catalog.NodeCount{Min: 2, Max: 3},
				wantPlanPart:    "433437/2500",
				wantStoragePart: "1014/25",
			},
		}

		for _, tc := range databases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// A plain PostgreSQL cluster needs no capability, so both tiers are
				// direct candidates and the node counts decide.
				r := inventory.Resource{
					ID:       "db-example",
					RawType:  "AWS::RDS::DBInstance",
					Category: taxonomy.DatabasePostgreSQL,
					Region:   "eu-west-1",
					Size: &inventory.Size{
						VCPUs:      number(2),
						MemoryGiB:  number(8),
						StorageGiB: number(200),
						Count:      countOf(tc.count),
					},
				}

				inv, err := inventory.New("aws", []inventory.Resource{r})
				if err != nil {
					t.Fatalf("inventory.New() returned unexpected error: %v", err)
				}

				got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

				if !got.Estimated {
					t.Fatalf("For() Estimated = false, reason %s, want an estimate on a PostgreSQL plan",
						text.Quote(string(got.Reason)))
				}

				if got.Offering != tc.wantOffering {
					t.Errorf("For() Offering = %s, want %s: the tier that runs the resource's count, chosen by its billed price",
						text.Quote(got.Offering), text.Quote(tc.wantOffering))
				}

				if got.Plan == nil || got.Plan.Name != "rdb.standard.2CPU-8GB" {
					t.Fatalf("For() Plan = %v, want %s: the cheapest 8 GiB plan of the chosen tier",
						got.Plan, text.Quote("rdb.standard.2CPU-8GB"))
				}

				if want := estimate.FromAmount(tc.wantPlanPrice); !got.Plan.Price.Equal(want) {
					t.Errorf("For() Plan.Price = %s, want %s a month: the plan's price for one node",
						got.Plan.Price, want)
				}

				if got.Monthly.String() != tc.wantMonthly {
					t.Errorf("For() Monthly.String() = %q, want %q", got.Monthly.String(), tc.wantMonthly)
				}

				if got.Monthly.Exact() != tc.wantExact {
					t.Errorf("For() Monthly.Exact() = %q, want %q", got.Monthly.Exact(), tc.wantExact)
				}

				if got.Breakdown.Plan.Exact() != tc.wantPlanPart {
					t.Errorf("For() Breakdown.Plan.Exact() = %q, want %q", got.Breakdown.Plan.Exact(), tc.wantPlanPart)
				}

				if got.Breakdown.Storage.Exact() != tc.wantStoragePart {
					t.Errorf("For() Breakdown.Storage.Exact() = %q, want %q", got.Breakdown.Storage.Exact(), tc.wantStoragePart)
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
	})
}

// TestCatalogNodeCountsAndMinimumStorage pins ADR 0055's data: the nodes each
// Valkey, MySQL, PostgreSQL and OpenSearch tier bills one service at, and the
// fewest GiB the two File Storage offerings bill for. UpCloud's SOURCES.md cites
// each figure, and no other offering of the snapshot states either key, so a
// refresh that adds one is caught here before it changes an estimate.
func TestCatalogNodeCountsAndMinimumStorage(t *testing.T) {
	t.Parallel()

	want := map[string]struct {
		count   catalog.NodeCount
		minimum int64
	}{
		managedValkeyName:   {count: catalog.NodeCount{Min: 1, Max: 1}},
		valkeyMultiNodeName: {count: catalog.NodeCount{Min: 2, Max: 3}},
		fileStorageName:     {minimum: 250},
		fileEncryptedName:   {minimum: 250},
		// Issue #817: the pricing page's plan tables say "Nodes 1" for the base
		// database tiers, "Nodes 1 - 3" for the multi-node ones, and "Nodes 3 - 15"
		// for the OpenSearch Business and Premium tiers (SOURCES.md).
		"Managed MySQL":                 {count: catalog.NodeCount{Min: 1, Max: 1}},
		"Managed PostgreSQL":            {count: catalog.NodeCount{Min: 1, Max: 1}},
		"Managed MySQL Multi-node":      {count: catalog.NodeCount{Min: 2, Max: 3}},
		"Managed PostgreSQL Multi-node": {count: catalog.NodeCount{Min: 2, Max: 3}},
		managedOpenSearchName:           {count: catalog.NodeCount{Min: 1, Max: 1}},
		openSearchMultiNodeName:         {count: catalog.NodeCount{Min: 3, Max: 15}},
	}

	offerings := catalogOf(t).Offerings()

	seen := make(map[string]bool, len(want))

	for _, o := range offerings {
		w, expected := want[o.Name]

		if !expected {
			if o.NodeCount != (catalog.NodeCount{}) {
				t.Errorf("offering %s has NodeCount %+v, want none: ADR 0055 records a count for no other UpCloud offering",
					text.Quote(o.Name), o.NodeCount)
			}

			if o.MinimumStorageGiB != 0 {
				t.Errorf("offering %s has MinimumStorageGiB %d, want 0: ADR 0055 records a minimum for no other UpCloud offering",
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

// TestCatalogDatabasePlanMinimumStorage pins issue #817's data: the fewest GiB
// of storage UpCloud sells a plan of one of its four database offerings with,
// which its MySQL and PostgreSQL configuration pages state as a range per compute
// plan ("The storage column shows the range of storage you can select with each
// compute plan."). The minimum is the same for a 1, 2 or 3 node service, so all
// four offerings state it on every one of their 19 plans, and no other UpCloud
// offering states a plan minimum at all: a refresh that moves one plan to another
// range, or adds the key elsewhere, fails here before it changes an estimate.
func TestCatalogDatabasePlanMinimumStorage(t *testing.T) {
	t.Parallel()

	// wantMinGiB is the fewest GiB each plan is sold with: 10 for the two smallest
	// standard plans and the smallest memory one, 80 for the nine plans up to 32
	// vCPU or 16 vCPU of memory, and 500 for the three largest standard plans (48,
	// 64 and 80 vCPU) and the four largest memory ones.
	wantMinGiB := map[string]int64{
		"rdb.standard.2CPU-8GB":    10,
		"rdb.standard.4CPU-16GB":   10,
		"rdb.memory.2CPU-16GB":     10,
		"rdb.standard.8CPU-32GB":   80,
		"rdb.standard.12CPU-48GB":  80,
		"rdb.standard.16CPU-64GB":  80,
		"rdb.standard.24CPU-96GB":  80,
		"rdb.standard.32CPU-128GB": 80,
		"rdb.memory.4CPU-32GB":     80,
		"rdb.memory.8CPU-64GB":     80,
		"rdb.memory.12CPU-96GB":    80,
		"rdb.memory.16CPU-128GB":   80,
		"rdb.standard.48CPU-192GB": 500,
		"rdb.standard.64CPU-256GB": 500,
		"rdb.standard.80CPU-320GB": 500,
		"rdb.memory.24CPU-192GB":   500,
		"rdb.memory.32CPU-256GB":   500,
		"rdb.memory.48CPU-384GB":   500,
		"rdb.memory.64CPU-512GB":   500,
	}

	// databaseOfferings are the four offerings whose plans the pages price, and
	// the only UpCloud offerings that state a plan minimum.
	databaseOfferings := []string{
		"Managed MySQL",
		"Managed MySQL Multi-node",
		"Managed PostgreSQL",
		"Managed PostgreSQL Multi-node",
	}

	cat := catalogOf(t)
	seen := make(map[string]bool, len(wantMinGiB))

	for _, name := range databaseOfferings {
		for _, p := range offeringNamed(t, cat, name).Plans {
			want, expected := wantMinGiB[p.Name]
			if !expected {
				t.Errorf("offering %s sells plan %s, want no plan the configuration pages' table does not state a range for",
					text.Quote(name), text.Quote(p.Name))

				continue
			}

			seen[p.Name] = true

			if p.MinimumStorageGiB != want {
				t.Errorf("offering %s plan %s has MinimumStorageGiB %d, want %d",
					text.Quote(name), text.Quote(p.Name), p.MinimumStorageGiB, want)
			}
		}
	}

	for name := range wantMinGiB {
		if !seen[name] {
			t.Errorf("the four database offerings sell no plan called %s, want one: the configuration pages state its storage range",
				text.Quote(name))
		}
	}

	// The other offerings' plans bill no minimum: UpCloud's server, Kubernetes,
	// Valkey and OpenSearch plans are sold with their storage or without one, and
	// no page states a minimum for them.
	for _, o := range cat.Offerings() {
		if slices.Contains(databaseOfferings, o.Name) {
			continue
		}

		for _, p := range o.Plans {
			if p.MinimumStorageGiB != 0 {
				t.Errorf("offering %s plan %s has MinimumStorageGiB %d, want 0: only the four database offerings state a plan minimum",
					text.Quote(o.Name), text.Quote(p.Name), p.MinimumStorageGiB)
			}
		}
	}
}

// TestMinimumStorageEstimateThroughEmbeddedCatalog pins ADR 0055's minimum billed
// size on the snapshot the adapter embeds: UpCloud bills at least 250 GiB of File
// Storage, so a 50 GiB share is priced at 250 × 0.1521 = 38.03, not at the 7.61
// its own size gives, and a 300 GiB one at its own size. The domain rule and the
// snapshot data are pinned apart, in internal/domain/estimate and
// TestCatalogNodeCountsAndMinimumStorage; this joins the two through the real
// embedded catalog, mapped and estimated the way an assessment does it.
func TestMinimumStorageEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	tests := []struct {
		name          string
		capacityGiB   float64
		capabilities  []taxonomy.Capability
		wantOffering  string
		wantMonthly   string
		wantBilledGiB int64
	}{
		{
			name:          "a 50 GiB share is billed the 250 GiB minimum",
			capacityGiB:   50,
			wantOffering:  fileStorageName,
			wantMonthly:   "38.03",
			wantBilledGiB: 250,
		},
		{
			name:         "a 300 GiB share is billed its own size",
			capacityGiB:  300,
			wantOffering: fileStorageName,
			wantMonthly:  "45.63",
		},
		{
			name:          "an encrypted share is billed the same minimum",
			capacityGiB:   50,
			capabilities:  []taxonomy.Capability{taxonomy.EncryptionAtRest},
			wantOffering:  fileEncryptedName,
			wantMonthly:   "38.03",
			wantBilledGiB: 250,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := inventory.Resource{
				ID:           "share-example",
				RawType:      "AWS::EFS::FileSystem",
				Category:     taxonomy.StorageFile,
				Region:       "eu-west-1",
				Capabilities: tc.capabilities,
				Size:         &inventory.Size{StorageGiB: number(tc.capacityGiB)},
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

			if !got.Estimated {
				t.Fatalf("For() Estimated = false, reason %s, want an estimate on a File Storage offering",
					text.Quote(string(got.Reason)))
			}

			if got.Offering != tc.wantOffering {
				t.Errorf("For() Offering = %s, want %s: the cheaper per-GiB price, ties by name",
					text.Quote(got.Offering), text.Quote(tc.wantOffering))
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

// TestDatabasePlanMinimumEstimateThroughEmbeddedCatalog pins issue #817's plan
// minimum on the snapshot the adapter embeds: UpCloud sells the plans of its
// four database offerings with at least 10, 80 or 500 GiB of storage, so a 5 GiB
// MySQL service on the cheapest plan (`rdb.standard.2CPU-8GB`, 60.8333 a month)
// is billed that plan's 10 GiB minimum: 10 × 0.1014 = 1.014 of storage, so
// 60.8333 + 1.014 = 61.8473. A service of 20 GiB is billed its own size instead,
// 20 × 0.1014 = 2.028, and no billed size at all. The domain rule and the
// snapshot data are pinned apart, in internal/domain/estimate and
// TestCatalogDatabasePlanMinimumStorage; this joins the two through the real
// embedded catalog, mapped and estimated the way an assessment does it.
func TestDatabasePlanMinimumEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	// The cheapest plan of the single-node tier, and the tier's per-GiB storage
	// price: both are what the amounts below are worked out from, so a refresh
	// that moved either fails here rather than reading as a wrong expectation.
	const planName = "rdb.standard.2CPU-8GB"

	single := offeringNamed(t, cat, "Managed MySQL")

	planPrice, ok := single.PlanPrice(planName, region)
	if !ok {
		t.Fatalf("offering %s lists no plan %s in zone %s, want the cheapest plan of the 1-node tier",
			text.Quote(single.Name), text.Quote(planName), text.Quote(region))
	}

	storagePrice, ok := single.StoragePrice(region)
	if !ok {
		t.Fatalf("offering %s has no storage price in zone %s, want one: its plans include no storage",
			text.Quote(single.Name), text.Quote(region))
	}

	const minimumGiB = 10

	tests := []struct {
		name          string
		storageGiB    float64
		wantMonthly   string
		wantExact     string
		wantBilledGiB int64
	}{
		{
			name:          "a 5 GiB service is billed the plan's 10 GiB minimum",
			storageGiB:    5,
			wantMonthly:   "61.85",
			wantExact:     "618473/10000",
			wantBilledGiB: minimumGiB,
		},
		{
			name:        "a 20 GiB service is billed its own size",
			storageGiB:  20,
			wantMonthly: "62.86",
			wantExact:   "628613/10000",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// One node and small vCPUs and memory, so the cheapest plan of the
			// 1-node tier is the one chosen, and that plan states the 10 GiB
			// minimum.
			r := inventory.Resource{
				ID:       "db-example",
				RawType:  "AWS::RDS::DBInstance",
				Category: taxonomy.DatabaseMySQL,
				Region:   "eu-west-1",
				Size: &inventory.Size{
					VCPUs:      number(1),
					MemoryGiB:  number(1),
					StorageGiB: number(tc.storageGiB),
					Count:      countOf(1),
				},
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

			if !got.Estimated {
				t.Fatalf("For() Estimated = false, reason %s, want an estimate on a MySQL plan",
					text.Quote(string(got.Reason)))
			}

			if got.Offering != "Managed MySQL" {
				t.Errorf("For() Offering = %s, want %s: the 1-node tier, cheaper than the multi-node tier's two nodes",
					text.Quote(got.Offering), text.Quote("Managed MySQL"))
			}

			if got.Plan == nil || got.Plan.Name != planName {
				t.Fatalf("For() Plan = %v, want %s: the cheapest plan of the 1-node tier",
					got.Plan, text.Quote(planName))
			}

			if want := estimate.FromAmount(planPrice); !got.Plan.Price.Equal(want) {
				t.Errorf("For() Plan.Price = %s, want %s a month: the plan's price", got.Plan.Price, want)
			}

			if got.Monthly.String() != tc.wantMonthly {
				t.Errorf("For() Monthly.String() = %q, want %q", got.Monthly.String(), tc.wantMonthly)
			}

			if got.Monthly.Exact() != tc.wantExact {
				t.Errorf("For() Monthly.Exact() = %q, want %q", got.Monthly.Exact(), tc.wantExact)
			}

			if got.BilledStorageGiB != tc.wantBilledGiB {
				t.Errorf("For() BilledStorageGiB = %d, want %d", got.BilledStorageGiB, tc.wantBilledGiB)
			}

			// The storage is the GiB billed -- the plan's minimum or the service's
			// own size, whichever is larger -- times the offering's per-GiB price,
			// once for the whole service (ADR 0055).
			billedGiB := max(int64(tc.storageGiB), minimumGiB)
			wantStorage := estimate.FromAmount(storagePrice * catalog.Amount(billedGiB))

			if !got.Breakdown.Storage.Equal(wantStorage) {
				t.Errorf("For() Breakdown.Storage = %s, want %s: %d GiB at %s a GiB",
					got.Breakdown.Storage, wantStorage, billedGiB, storagePrice)
			}

			if got.BilledCount != 0 {
				t.Errorf("For() BilledCount = %d, want 0: the 1-node tier bills the one node the service has",
					got.BilledCount)
			}

			if !got.Breakdown.FixedFee.IsZero() {
				t.Errorf("For() Breakdown.FixedFee = %s, want 0: the offering charges no fixed monthly fee",
					got.Breakdown.FixedFee)
			}

			// The plan and the storage are the whole estimate: a plan includes no
			// storage, so the GiB billed is all of it.
			want := estimate.Breakdown{Plan: estimate.FromAmount(planPrice), Storage: wantStorage}
			if diff := cmp.Diff(want, got.Breakdown); diff != "" {
				t.Errorf("For() Breakdown mismatch, want the plan and the storage (-want +got):\n%s", diff)
			}
		})
	}
}

// TestOpenSearchTierEstimateThroughEmbeddedCatalog pins what PRD #571 milestone
// 6's two OpenSearch tiers do to an estimate on the embedded snapshot: *Managed
// OpenSearch* is the one-node Development tier and *Managed OpenSearch
// Multi-node* the three-to-fifteen-node Business one (ADR 0055, issue #817), so a
// search cluster that needs no capability is direct on both tiers, mapping names
// *Managed OpenSearch* as the best offering (the tie breaks by name), and
// estimate.For prices each tier at the node count it bills. A cluster of one data
// node, or one that gives no count, is priced on the Development plan UpCloud
// sells it on — 152.0833 at 8 GiB — and a three-node cluster on the Business plan
// the 3-node service's EUR 400 a month gives per node, 3 × 135.1852 = 405.5556.
// Before the counts, the estimate took the Business tier's cheaper per-node price
// at any count, pricing a single node 11.1% below its Development plan (135.1852
// against 152.0833); ADR 0055's billed count is what fixes that.
func TestOpenSearchTierEstimateThroughEmbeddedCatalog(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	// The per-node price of `3x2xCPU-8GB-240GB`: the pricing page's EUR 400 a
	// month for the whole three-node service / 3 x 730 / 720, rounded once, and
	// the Development `1x2xCPU-8GB-160GB` plan of the 1-node tier.
	const (
		multiNodePlan   = "3x2xCPU-8GB-240GB"
		singleNodePlan  = "1x2xCPU-8GB-160GB"
		perNodeAmount   = catalog.Amount(1_351_852)
		singleNodePrice = catalog.Amount(1_520_833)
	)

	// The Development plan is still the dearer of the two per node: if a refresh
	// flipped the prices, the estimates below would read as wrong expectations
	// rather than as a changed snapshot.
	singleNode := offeringNamed(t, cat, managedOpenSearchName)

	if got, ok := singleNode.PlanPrice(singleNodePlan, region); !ok || got != singleNodePrice {
		t.Fatalf("offering %s lists plan %s at %s in zone %s, want %s: the dearer of the two 8 GiB candidates per node",
			text.Quote(singleNode.Name), text.Quote(singleNodePlan), got, text.Quote(region), singleNodePrice)
	}

	multiNode := offeringNamed(t, cat, openSearchMultiNodeName)

	if got, ok := multiNode.PlanPrice(multiNodePlan, region); !ok || got != perNodeAmount {
		t.Fatalf("offering %s lists plan %s at %s in zone %s, want %s: the 3-node service's per-node price",
			text.Quote(multiNode.Name), text.Quote(multiNodePlan), got, text.Quote(region), perNodeAmount)
	}

	tests := []struct {
		name            string
		count           *int
		wantOffering    string
		wantPlan        string
		wantPlanPrice   catalog.Amount
		wantMonthly     string
		wantExact       string
		wantNodeCount   catalog.NodeCount
		wantBilledCount int64
	}{
		{
			// One data node is what the Development tier sells, at 152.0833, not
			// the Business tier's cheaper per-node price a 3-node service buys.
			name:          "a one-node cluster is priced on the 1-node tier's plan",
			count:         countOf(1),
			wantOffering:  managedOpenSearchName,
			wantPlan:      singleNodePlan,
			wantPlanPrice: singleNodePrice,
			wantMonthly:   "152.08",
			wantExact:     "1520833/10000",
		},
		{
			// ADR 0025's rule: a resource that gives no count is taken as one
			// node, so it is priced as count 1 is.
			name:          "no count is taken as 1 and priced on the 1-node tier's plan",
			wantOffering:  managedOpenSearchName,
			wantPlan:      singleNodePlan,
			wantPlanPrice: singleNodePrice,
			wantMonthly:   "152.08",
			wantExact:     "1520833/10000",
		},
		{
			// The 1-node tier cannot run three nodes, so the Business tier is the
			// only candidate, and it bills the three the resource has: 3 ×
			// 135.1852 = 405.5556.
			name:          "a three-node cluster is billed three times the multi-node per-node price",
			count:         countOf(3),
			wantOffering:  openSearchMultiNodeName,
			wantPlan:      multiNodePlan,
			wantPlanPrice: perNodeAmount,
			wantMonthly:   "405.56",
			wantExact:     "1013889/2500",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Two cores and 8 GiB a data node, which both tiers cover, and 80 GiB
			// of storage a node, within both tiers' included storage for 8 GiB
			// (160 and 80 GiB): no storage is priced above it, and neither
			// offering has a per-GiB price to price one with. The cluster needs no
			// capability, so both tiers are direct candidates.
			r := inventory.Resource{
				ID:       "search-example",
				RawType:  "AWS::OpenSearchService::Domain",
				Category: taxonomy.SearchOpenSearch,
				Region:   "eu-west-1",
				Size: &inventory.Size{
					VCPUs:      number(2),
					MemoryGiB:  number(8),
					StorageGiB: number(80),
					Count:      tc.count,
				},
			}

			inv, err := inventory.New("aws", []inventory.Resource{r})
			if err != nil {
				t.Fatalf("inventory.New() returned unexpected error: %v", err)
			}

			result := mapping.Map(inv.Resources()[0], cat)

			// The tie the estimate then breaks by price: the best offering is the
			// 1-node tier, not the one the estimate is about to price.
			if best, ok := result.Best(); !ok || best.Offering.Name != managedOpenSearchName {
				t.Fatalf("Map() best offering = %v, want %s: the tiers tie, and the name breaks the tie",
					best.Offering.Name, text.Quote(managedOpenSearchName))
			}

			got := estimate.For(result, region)

			if !got.Estimated {
				t.Fatalf("For() Estimated = false, reason %s, want an estimate on an OpenSearch plan",
					text.Quote(string(got.Reason)))
			}

			if got.Offering != tc.wantOffering {
				t.Errorf("For() Offering = %s, want %s: the tier that runs the resource's count",
					text.Quote(got.Offering), text.Quote(tc.wantOffering))
			}

			if got.Plan == nil || got.Plan.Name != tc.wantPlan {
				t.Fatalf("For() Plan = %v, want %s: the cheapest 8 GiB plan of the chosen tier",
					got.Plan, text.Quote(tc.wantPlan))
			}

			if want := estimate.FromAmount(tc.wantPlanPrice); !got.Plan.Price.Equal(want) {
				t.Errorf("For() Plan.Price = %s, want %s a month", got.Plan.Price, want)
			}

			if got.Monthly.String() != tc.wantMonthly {
				t.Errorf("For() Monthly.String() = %q, want %q", got.Monthly.String(), tc.wantMonthly)
			}

			if got.Monthly.Exact() != tc.wantExact {
				t.Errorf("For() Monthly.Exact() = %q, want %q", got.Monthly.Exact(), tc.wantExact)
			}

			if got.BilledCount != tc.wantBilledCount {
				t.Errorf("For() BilledCount = %d, want %d", got.BilledCount, tc.wantBilledCount)
			}

			if got.NodeCount != tc.wantNodeCount {
				t.Errorf("For() NodeCount = %+v, want %+v", got.NodeCount, tc.wantNodeCount)
			}

			// A resource that gives no count is priced as one node, and the
			// estimate says the count was assumed.
			if wantAssumed := tc.count == nil; got.CountAssumed != wantAssumed {
				t.Errorf("For() CountAssumed = %t, want %t", got.CountAssumed, wantAssumed)
			}

			// The plan is the whole estimate: it includes the 80 GiB a node the
			// resource gives, and neither tier charges a fixed monthly fee.
			if diff := cmp.Diff(estimate.Breakdown{Plan: got.Monthly}, got.Breakdown); diff != "" {
				t.Errorf("For() Breakdown mismatch, want the plan alone (-want +got):\n%s", diff)
			}
		})
	}
}

// TestOpenSearchExtraStorageIsNotEstimated pins the estimate side of PRD #571
// milestone 6: an OpenSearch plan's price includes storage per node, and UpCloud
// sells additional disk (changelog 2025-05-26) but prices none on the pricing
// page, so a cluster sized above the storage the cheapest covering plan includes
// must be reported with estimate.NoStoragePrice, never priced from a price the
// snapshot does not have (ADR 0024, ADR 0027). Two cores and 8 GiB a data node
// are covered by `3x2xCPU-8GB-240GB`, whose 80 GiB a node the resource's 100 GiB
// exceed by 20 GiB; neither OpenSearch offering prices a GiB, so there is no
// storage part.
func TestOpenSearchExtraStorageIsNotEstimated(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)
	region := cat.Snapshot().DefaultRegion

	// The plan the estimate lands on: the cheapest 8 GiB plan of the two tied
	// tiers, which includes 80 GiB a node. A storage price appearing in the
	// snapshot would turn the reason below into an estimate, and
	// TestCatalogPlansAndPrices then fails on the stale waiver for both offerings.
	const wantPlan = "3x2xCPU-8GB-240GB"

	r := inventory.Resource{
		ID:       "search-example",
		RawType:  "AWS::OpenSearchService::Domain",
		Category: taxonomy.SearchOpenSearch,
		Region:   "eu-west-1",
		Size: &inventory.Size{
			VCPUs:      number(2),
			MemoryGiB:  number(8),
			StorageGiB: number(100),
			Count:      countOf(3),
		},
	}

	inv, err := inventory.New("aws", []inventory.Resource{r})
	if err != nil {
		t.Fatalf("inventory.New() returned unexpected error: %v", err)
	}

	got := estimate.For(mapping.Map(inv.Resources()[0], cat), region)

	if got.Reason != estimate.NoStoragePrice {
		t.Errorf("For() reason = %s, want %s: neither OpenSearch offering prices a GiB, so the 20 GiB above plan %s's 80 GiB a node cannot be priced (PRD #571 milestone 6)",
			text.Quote(string(got.Reason)), text.Quote(string(estimate.NoStoragePrice)), text.Quote(wantPlan))
	}

	if got.Estimated {
		t.Errorf("For() Estimated = true with monthly %v, want false: no storage price means no estimate, never one at 0 EUR",
			got.Monthly)
	}

	if got.Plan == nil || got.Plan.Name != wantPlan {
		t.Fatalf("For() Plan = %v, want %s: the cheapest plan covering 2 vCPU and 8 GiB, whose 80 GiB a node the resource's 100 GiB exceed",
			got.Plan, text.Quote(wantPlan))
	}

	if got.Offering != openSearchMultiNodeName {
		t.Errorf("For() Offering = %s, want %s: it holds the cheapest plan of the tied OpenSearch tiers",
			text.Quote(got.Offering), text.Quote(openSearchMultiNodeName))
	}
}

// number returns v as the inventory number the size and usage fields take: a
// pointer to it.
func number(v float64) *float64 {
	return &v
}

// countOf returns n as the count of a resource's size.
func countOf(n int) *int {
	return &n
}

// feeRegions lists, sorted, the regions o's fixed fees name, with an every-region
// fee expanded to every region of the offering (ADR 0026).
func feeRegions(o catalog.Offering) []string {
	regions := make(map[string]struct{}, len(o.Regions))

	for _, fee := range o.FixedFees {
		if fee.Regions == nil {
			for _, region := range o.Regions {
				regions[region] = struct{}{}
			}

			continue
		}

		for _, region := range fee.Regions {
			regions[region] = struct{}{}
		}
	}

	return slices.Sorted(maps.Keys(regions))
}

// TestMultiNodeDatabasePrices pins the rule the snapshot records for UpCloud's
// multi-node database plans (maintainer decision 2026-11-14, in SOURCES.md): a
// plan of *Managed MySQL Multi-node* or *Managed PostgreSQL Multi-node* is priced
// per node at two nodes' list price with the documented 5% multi-node discount,
// that is the stored amount of the same-named single-node plan times 95/100,
// rounded half up to ADR 0024's four decimal places. The golden file pins those
// amounts too, but it is regenerated with -update on every refresh, so a refresh
// that changes a single-node price and forgets its multi-node counterpart passes
// there; this test derives each multi-node amount from the single-node one the
// snapshot stores and cannot. It pins what a multi-node plan is besides its
// price: the same plan names, the same vCPUs, memory and included storage, and a
// per-GiB storage price for two nodes, twice its single-node offering's.
func TestMultiNodeDatabasePrices(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	// The discount is 95 of 100, applied to catalog.Amount's integer
	// ten-thousandths, so the arithmetic below never uses a float (ADR 0024).
	const (
		discountNumerator   = 95
		discountDenominator = 100
	)

	// Each row pairs a multi-node database offering with the single-node offering
	// it is priced from. The rows are in this order so a failure reads the same way
	// on every run: UpCloud sells MySQL and PostgreSQL with the same plans.
	tests := []struct {
		multiNode  string
		singleNode string
	}{
		{multiNode: "Managed MySQL Multi-node", singleNode: "Managed MySQL"},
		{multiNode: "Managed PostgreSQL Multi-node", singleNode: "Managed PostgreSQL"},
	}

	for _, tc := range tests {
		t.Run(tc.multiNode, func(t *testing.T) {
			t.Parallel()

			multi := offeringNamed(t, cat, tc.multiNode)
			single := offeringNamed(t, cat, tc.singleNode)

			multiPlans := plansByName(multi)
			singlePlans := plansByName(single)

			// The same set of plans, not just one plan: a multi-node offering that
			// sells a size its single-node counterpart does not (or the other way
			// round) has no price to check against, so it is a finding of its own.
			wantNames := slices.Sorted(maps.Keys(singlePlans))
			gotNames := slices.Sorted(maps.Keys(multiPlans))

			if diff := cmp.Diff(wantNames, gotNames); diff != "" {
				t.Errorf("offering %s: plan names differ from offering %s, want the same set (-single-node +multi-node):\n%s",
					text.Quote(multi.Name), text.Quote(single.Name), diff)
			}

			// Sorted plan names, so the failures below name the plans in the same
			// order on every run, whatever order the catalog holds them in.
			for _, name := range gotNames {
				multiPlan := multiPlans[name]

				singlePlan, found := singlePlans[name]
				if !found {
					t.Errorf("offering %s plan %s: offering %s has no plan of that name, want the same plans in both offerings",
						text.Quote(multi.Name), text.Quote(name), text.Quote(single.Name))

					continue
				}

				// A multi-node plan is the same size as its single-node plan: only the
				// price differs, so a refreshed size that reached one offering alone fails.
				if multiPlan.VCPUs != singlePlan.VCPUs {
					t.Errorf("offering %s plan %s: vCPUs = %d, want %d, the vCPUs of offering %s plan %s",
						text.Quote(multi.Name), text.Quote(name), multiPlan.VCPUs, singlePlan.VCPUs,
						text.Quote(single.Name), text.Quote(name))
				}

				if multiPlan.MemoryMilliGiB != singlePlan.MemoryMilliGiB {
					t.Errorf("offering %s plan %s: memory = %d milliGiB, want %d, the memory of offering %s plan %s",
						text.Quote(multi.Name), text.Quote(name), multiPlan.MemoryMilliGiB, singlePlan.MemoryMilliGiB,
						text.Quote(single.Name), text.Quote(name))
				}

				if multiPlan.IncludedStorageGiB != singlePlan.IncludedStorageGiB {
					t.Errorf("offering %s plan %s: included storage = %d GiB, want %d, the included storage of offering %s plan %s",
						text.Quote(multi.Name), text.Quote(name), multiPlan.IncludedStorageGiB, singlePlan.IncludedStorageGiB,
						text.Quote(single.Name), text.Quote(name))
				}

				if len(multiPlan.Prices) != len(singlePlan.Prices) {
					t.Errorf("offering %s plan %s: %d prices, want %d, one per price of offering %s plan %s",
						text.Quote(multi.Name), text.Quote(name), len(multiPlan.Prices), len(singlePlan.Prices),
						text.Quote(single.Name), text.Quote(name))

					continue
				}

				for i, singlePrice := range singlePlan.Prices {
					multiPrice := multiPlan.Prices[i]

					// Half up in integer units: the numerator is at most MaxAmount times
					// 95, far inside int64, and adding half the denominator rounds a
					// remainder of exactly one half away from zero, which is up here
					// because every amount is positive.
					wantAmount := catalog.Amount((int64(singlePrice.Amount)*discountNumerator + discountDenominator/2) / discountDenominator)

					if multiPrice.Amount != wantAmount {
						t.Errorf("offering %s plan %s: prices[%d].amount = %s, want %s: the amount %s of offering %s plan %s times %d/%d, rounded half up to 4 decimal places",
							text.Quote(multi.Name), text.Quote(name), i, multiPrice.Amount, wantAmount, singlePrice.Amount,
							text.Quote(single.Name), text.Quote(name), discountNumerator, discountDenominator)
					}

					if multiPrice.Currency != singlePrice.Currency {
						t.Errorf("offering %s plan %s: prices[%d].currency = %s, want %s, the currency of offering %s plan %s",
							text.Quote(multi.Name), text.Quote(name), i, text.Quote(multiPrice.Currency), text.Quote(singlePrice.Currency),
							text.Quote(single.Name), text.Quote(name))
					}

					if diff := cmp.Diff(singlePrice.Regions, multiPrice.Regions); diff != "" {
						t.Errorf("offering %s plan %s: prices[%d].regions differ from offering %s plan %s, want the same regions (-single-node +multi-node):\n%s",
							text.Quote(multi.Name), text.Quote(name), i, text.Quote(single.Name), text.Quote(name), diff)
					}
				}
			}

			// UpCloud bills a cluster's storage per node: its configuration pages say
			// the per-GiB storage price "applies to each node". They do not say how
			// many nodes a multi-node plan runs, so the snapshot infers the two its
			// plan prices are already quoted for and doubles the per-GiB amount, in
			// catalog.Amount's integer units and without a float (ADR 0024). That
			// overestimates a three-node cluster's storage, which is then estimated a
			// third low, and the snapshot prefers a dearer target to a cheaper one.
			const storageNodeCount = 2

			if len(multi.StoragePrices) != len(single.StoragePrices) {
				t.Errorf("offering %s: %d storage prices, want %d, one per storage price of offering %s",
					text.Quote(multi.Name), len(multi.StoragePrices), len(single.StoragePrices), text.Quote(single.Name))
			}

			for i, singlePrice := range single.StoragePrices {
				if i >= len(multi.StoragePrices) {
					break
				}

				multiPrice := multi.StoragePrices[i]

				// Twice the single-node amount, exactly: 2 x 1014 = 2028, that is
				// 0.2028 EUR per GiB per month.
				wantAmount := singlePrice.Amount * storageNodeCount

				if multiPrice.Amount != wantAmount {
					t.Errorf("offering %s: storagePrices[%d].amount = %s, want %s: the amount %s of offering %s times %d nodes",
						text.Quote(multi.Name), i, multiPrice.Amount, wantAmount, singlePrice.Amount,
						text.Quote(single.Name), storageNodeCount)
				}

				if multiPrice.Currency != singlePrice.Currency {
					t.Errorf("offering %s: storagePrices[%d].currency = %s, want %s, the currency of offering %s",
						text.Quote(multi.Name), i, text.Quote(multiPrice.Currency), text.Quote(singlePrice.Currency),
						text.Quote(single.Name))
				}

				if diff := cmp.Diff(singlePrice.Regions, multiPrice.Regions); diff != "" {
					t.Errorf("offering %s: storagePrices[%d].regions differ from offering %s, want the same regions (-single-node +multi-node):\n%s",
						text.Quote(multi.Name), i, text.Quote(single.Name), diff)
				}
			}
		})
	}
}

// plansByName indexes an offering's plans by name, in one pass, so a plan of the
// other offering is found without a scan per plan.
func plansByName(o catalog.Offering) map[string]catalog.Plan {
	plans := make(map[string]catalog.Plan, len(o.Plans))

	for _, p := range o.Plans {
		plans[p.Name] = p
	}

	return plans
}

// TestCatalogGolden pins the whole parsed catalog against a golden file: every
// offering with its categories, capabilities and zones, and its plans and
// storage prices with the monthly amount, currency and regions each applies to,
// in the order and canonical form the domain gives them. It is a change detector
// for the snapshot data and for the parsing, so a refresh of catalog.json has to
// update this file in the same review. The golden file is generated with -update
// once catalog.json exists; it is not hand-written, so a wrong snapshot cannot
// quietly become the spec.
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
// data was taken, then one line per offering, sorted by name, with every list
// comma-separated and an empty list shown as "-", and the node count it bills and
// the fewest GiB it bills when ADR 0055 gives it either. Under each offering come
// its plans, one line each with the plan's numbers and prices and the fewest GiB
// the plan bills when ADR 0055 gives it one, then its fixed
// fees, one line each per cluster with the fee and the regions it applies to, and
// then its storage prices, so the golden file pins every price the snapshot holds
// and the region it applies to, the fixed monthly fees included. Plans, fees and
// prices are already in the domain's order, so the output never depends on map
// iteration.
func dump(cat catalog.Catalog) []byte {
	var b strings.Builder

	snap := cat.Snapshot()

	fmt.Fprintf(&b, "target: %s\n", cat.Target())
	fmt.Fprintf(&b, "sourceURL: %s\n", snap.SourceURL)
	fmt.Fprintf(&b, "retrievedOn: %s\n", snap.RetrievedOn.UTC().Format(time.DateOnly))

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
			fmt.Fprintf(&b, "  plan: %s | %d vcpu | %s GiB | %d GiB storage | %s",
				p.Name, p.VCPUs, gib(p.MemoryMilliGiB), p.IncludedStorageGiB, joinPrices(p.Prices))

			// The plan's own fewest GiB (ADR 0055, issue #817), written only
			// when the plan states it, so the golden file pins it too.
			if p.MinimumStorageGiB != 0 {
				fmt.Fprintf(&b, " | min storage: %d GiB", p.MinimumStorageGiB)
			}

			b.WriteString("\n")
		}

		if len(o.FixedFees) == 0 {
			b.WriteString("  fixed fees: -\n")
		}

		for _, fee := range o.FixedFees {
			fmt.Fprintf(&b, "  fixed fee: %s\n", formatPrice(fee))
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

// TestRegions pins the declared EU zone list the reviewer checks against
// UpCloud's locations page, that callers get a copy, and that no offering is
// placed outside that list: no offering lists London, Stavanger or any zone in
// the Americas or Asia-Pacific. It also pins Managed Object Storage to the four
// zones that host one of its regions, the one offering that is not in every zone.
func TestRegions(t *testing.T) {
	t.Parallel()

	want := wantRegions()

	got := upcloud.Regions()
	if !slices.Equal(got, want) {
		t.Fatalf("Regions() = %v, want %v", got, want)
	}

	for _, zone := range got {
		if slices.Contains(nonEUZones, zone) {
			t.Errorf("Regions() declares %s, an UpCloud zone outside the EU: PRD 77 keeps the catalog to EU member states",
				text.Quote(zone))
		}
	}

	for i := range got {
		got[i] = "tampered"
	}

	if again := upcloud.Regions(); !slices.Equal(again, want) {
		t.Errorf("Regions() after changing the returned slice = %v, want %v: the result is not a copy", again, want)
	}

	cat := catalogOf(t)

	for _, o := range cat.Offerings() {
		for _, zone := range o.Regions {
			if !slices.Contains(want, zone) {
				t.Errorf("offering %s is available in zone %s, want one of the declared EU zones %v",
					text.Quote(o.Name), text.Quote(zone), want)
			}
		}
	}

	o := offeringNamed(t, cat, objectStorageName)

	if diff := cmp.Diff(objectStorageZones(), o.Regions); diff != "" {
		t.Errorf("offering %s zones mismatch (-want +got):\n%s", text.Quote(o.Name), diff)
	}
}

// objectStorageName is the one offering PRD 77 places by the zone that hosts each
// of its regions rather than in every zone.
const objectStorageName = "Managed Object Storage"

// TestNoOfferingForUnservedCategories pins PRD 77's criterion that a resource of a
// category UpCloud does not serve gets fit none, the target-neutral reason naming
// UpCloud and the category, and is listed as a blocker. The snapshot serves
// neither serverless functions nor message queues: UpCloud's documentation has no
// FaaS or queue product. Of the categories PRD #552 adds it serves neither a
// MongoDB-compatible database, nor a publish-subscribe topic, nor a serverless
// container, nor a container registry, whose open beta PRD #552 leaves out
// (milestone 7). Of PRD #571's it serves OpenSearch but not Kafka: its product
// list has no Kafka, streaming or broker product, its managed databases being
// MySQL, PostgreSQL, Valkey and OpenSearch (milestone 6).
func TestNoOfferingForUnservedCategories(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	// PRD 77, PRD #552 and PRD #571 expect no generally available UpCloud
	// offering to serve these. A later change that adds one updates the PRD with
	// the snapshot, so this test fails first and the review sees it.
	unserved := []taxonomy.Category{
		taxonomy.ServerlessFunction,
		taxonomy.MessagingQueue,
		taxonomy.DatabaseMongoDB,
		taxonomy.MessagingTopic,
		taxonomy.ServerlessContainer,
		taxonomy.RegistryContainer,
		taxonomy.MessagingKafka,
	}

	for _, o := range cat.Offerings() {
		for _, category := range o.Categories {
			if slices.Contains(unserved, category) {
				t.Errorf("offering %s serves %s, want no UpCloud offering to serve it",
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
				t.Errorf("Map() fit = %q, want %q: UpCloud serves no %s",
					got.Fit, mapping.None, text.Quote(string(category)))
			}

			wantReasons := []mapping.Reason{{Code: mapping.NoOffering, Target: "UpCloud", Category: category}}
			if diff := cmp.Diff(wantReasons, got.Reasons); diff != "" {
				t.Errorf("Map() reasons mismatch (-want +got):\n%s", diff)
			}

			wantSentence := "no offering in the UpCloud catalog for " + string(category)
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

// TestNoOfferingClaimsZoneHighAvailability pins PRD 77's criterion that no
// offering lists zone-high-availability unless its SOURCES.md section quotes
// documentation that states the service keeps serving through the loss of a whole
// zone or data centre without manual failover (ADR 0011's target rule). Each
// UpCloud zone is one data centre, so two nodes in one zone survive the loss of a
// node, not of the zone, and the list is empty. When a refresh makes it non-empty,
// this test fails first and the review sees the documentation that justifies it.
func TestNoOfferingClaimsZoneHighAvailability(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	var claiming []string

	for _, o := range cat.Offerings() {
		if o.Has(taxonomy.ZoneHighAvailability) {
			claiming = append(claiming, o.Name)
		}
	}

	if diff := cmp.Diff([]string(nil), claiming); diff != "" {
		t.Errorf("offerings claiming %s mismatch (-want +got):\n%s",
			text.Quote(string(taxonomy.ZoneHighAvailability)), diff)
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

// candidateExpectation is what the tests below pin about one candidate: its
// name, its fit, and the capabilities it lacks. Its fields are exported because
// cmp cannot compare a struct with unexported ones.
type candidateExpectation struct {
	Name    string
	Fit     mapping.Fit
	Missing []taxonomy.Capability
}

// candidatesOf lists the candidates a mapping returned, best first. Ties are not
// a field of mapping's answer: two candidates tie when they have the same fit and
// the same number of missing capabilities, and mapping lists them in offering
// name order. Pinning the whole ordered list therefore pins both the ranking and
// the ties, which is what points a resource at a base offering when its variant
// adds nothing the resource needs.
func candidatesOf(candidates []mapping.Candidate) []candidateExpectation {
	out := make([]candidateExpectation, len(candidates))
	for i, c := range candidates {
		out[i] = candidateExpectation{Name: c.Offering.Name, Fit: c.Fit, Missing: c.Missing}
	}

	return out
}

// checkMapping fails unless got has the wanted fit and exactly the wanted
// candidates, in order.
func checkMapping(t *testing.T, got mapping.Result, wantFit mapping.Fit, want []candidateExpectation) {
	t.Helper()

	r := got.Resource

	if got.Fit != wantFit {
		t.Errorf("Map() of %s with capabilities %v: fit = %q, want %q",
			text.Quote(string(r.Category)), r.Capabilities, got.Fit, wantFit)
	}

	if diff := cmp.Diff(want, candidatesOf(got.Candidates)); diff != "" {
		t.Errorf("Map() of %s with capabilities %v: candidates mismatch (-want +got):\n%s",
			text.Quote(string(r.Category)), r.Capabilities, diff)
	}
}

// TestTierVariantIsBestOffering pins ADR 0011's tier-variant rule for UpCloud: a
// capability that holds only on some plans is listed on a variant named after that
// plan, and the base offering does not list it. A resource that needs the
// capability is pointed at the variant; one that needs nothing the variant adds is
// pointed at the base offering, which wins the tie by name, and the variant ties
// behind it. A resource that needs zone level is partial on both, because neither
// survives the loss of a data centre, and the base is named. Since PRD #552
// milestone 7 the rule is pinned for the cache, the load balancer and the file
// share as well: *Managed Valkey Multi-node* adds node-high-availability on the 2-
// and 3-node plans (decision D1), *File Storage Encrypted* adds encryption at rest
// (decision D3), and *Managed Load Balancer Production* adds node-high-availability
// on the Production plan's high-availability cluster (decision D4, reversed by the
// maintainer on 2026-11-27). Neither Valkey tier lists sharding, and neither load
// balancer offering lists udp or ipv6, which UpCloud documents nowhere. Since
// PRD #571 milestone 6 the rule is pinned for the search cluster too: *Managed
// OpenSearch Multi-node* adds node-high-availability on the 3-node Business
// plans, and a zone-level request is partial on both, because an UpCloud zone is
// one data centre and no page says an OpenSearch cluster survives the loss of
// one. A resource that needs point-in-time restore is partial on both as well:
// the backups page says UpCloud's OpenSearch has hourly and daily backups and no
// recovery to a moment.
func TestTierVariantIsBestOffering(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		name         string
		category     taxonomy.Category
		capabilities []taxonomy.Capability
		wantFit      mapping.Fit
		want         []candidateExpectation
	}{
		{
			name:     "block storage needs nothing",
			category: taxonomy.StorageBlock,
			wantFit:  mapping.Direct,
			want: []candidateExpectation{
				{Name: "Block Storage", Fit: mapping.Direct},
				{Name: "Block Storage Encrypted", Fit: mapping.Direct},
			},
		},
		{
			name:         "block storage needs encryption at rest",
			category:     taxonomy.StorageBlock,
			capabilities: []taxonomy.Capability{taxonomy.EncryptionAtRest},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: "Block Storage Encrypted", Fit: mapping.Direct},
				{Name: "Block Storage", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.EncryptionAtRest}},
			},
		},
		{
			name:     "kubernetes needs nothing",
			category: taxonomy.KubernetesManaged,
			wantFit:  mapping.Direct,
			want: []candidateExpectation{
				{Name: "Managed Kubernetes", Fit: mapping.Direct},
				{Name: "Managed Kubernetes Production", Fit: mapping.Direct},
			},
		},
		{
			name:         "kubernetes needs node-level high availability",
			category:     taxonomy.KubernetesManaged,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: "Managed Kubernetes Production", Fit: mapping.Direct},
				{Name: "Managed Kubernetes", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.NodeHighAvailability}},
			},
		},
		{
			name:         "kubernetes needs autoscaling, which no tier lists",
			category:     taxonomy.KubernetesManaged,
			capabilities: []taxonomy.Capability{taxonomy.Autoscaling},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: "Managed Kubernetes", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.Autoscaling}},
				{Name: "Managed Kubernetes Production", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.Autoscaling}},
			},
		},
		{
			name:     "postgresql needs nothing",
			category: taxonomy.DatabasePostgreSQL,
			wantFit:  mapping.Direct,
			want: []candidateExpectation{
				{Name: "Managed PostgreSQL", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL Multi-node", Fit: mapping.Direct},
			},
		},
		{
			name:         "postgresql needs node-level high availability",
			category:     taxonomy.DatabasePostgreSQL,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: "Managed PostgreSQL Multi-node", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.NodeHighAvailability}},
			},
		},
		{
			name:         "postgresql needs read replicas",
			category:     taxonomy.DatabasePostgreSQL,
			capabilities: []taxonomy.Capability{taxonomy.ReadReplicas},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: "Managed PostgreSQL Multi-node", Fit: mapping.Direct},
				{Name: "Managed PostgreSQL", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ReadReplicas}},
			},
		},
		{
			name:         "postgresql needs zone-level high availability",
			category:     taxonomy.DatabasePostgreSQL,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: "Managed PostgreSQL", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
				{Name: "Managed PostgreSQL Multi-node", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
			},
		},
		{
			name:         "postgresql needs zone-level high availability and read replicas",
			category:     taxonomy.DatabasePostgreSQL,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability, taxonomy.ReadReplicas},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: "Managed PostgreSQL Multi-node", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
				{Name: "Managed PostgreSQL", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ReadReplicas, taxonomy.ZoneHighAvailability}},
			},
		},
		{
			name:     "mysql needs nothing",
			category: taxonomy.DatabaseMySQL,
			wantFit:  mapping.Direct,
			want: []candidateExpectation{
				{Name: "Managed MySQL", Fit: mapping.Direct},
				{Name: "Managed MySQL Multi-node", Fit: mapping.Direct},
			},
		},
		{
			name:         "mysql needs node-level high availability",
			category:     taxonomy.DatabaseMySQL,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: "Managed MySQL Multi-node", Fit: mapping.Direct},
				{Name: "Managed MySQL", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.NodeHighAvailability}},
			},
		},
		{
			name:         "mysql needs read replicas",
			category:     taxonomy.DatabaseMySQL,
			capabilities: []taxonomy.Capability{taxonomy.ReadReplicas},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: "Managed MySQL Multi-node", Fit: mapping.Direct},
				{Name: "Managed MySQL", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ReadReplicas}},
			},
		},
		{
			name:         "mysql needs zone-level high availability",
			category:     taxonomy.DatabaseMySQL,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: "Managed MySQL", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
				{Name: "Managed MySQL Multi-node", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
			},
		},
		{
			name:         "mysql needs zone-level high availability and read replicas",
			category:     taxonomy.DatabaseMySQL,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability, taxonomy.ReadReplicas},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: "Managed MySQL Multi-node", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
				{Name: "Managed MySQL", Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ReadReplicas, taxonomy.ZoneHighAvailability}},
			},
		},
		{
			name:     "valkey needs nothing",
			category: taxonomy.CacheRedis,
			wantFit:  mapping.Direct,
			want: []candidateExpectation{
				{Name: managedValkeyName, Fit: mapping.Direct},
				{Name: valkeyMultiNodeName, Fit: mapping.Direct},
			},
		},
		{
			// Both tiers back their data up every 12 hours, and UpCloud encrypts
			// an instance's volume and its backups at rest whatever the plan, so
			// neither capability picks a tier.
			name:         "valkey needs encryption at rest and snapshots",
			category:     taxonomy.CacheRedis,
			capabilities: []taxonomy.Capability{taxonomy.EncryptionAtRest, taxonomy.Snapshots},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: managedValkeyName, Fit: mapping.Direct},
				{Name: valkeyMultiNodeName, Fit: mapping.Direct},
			},
		},
		{
			name:         "valkey needs node-level high availability",
			category:     taxonomy.CacheRedis,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: valkeyMultiNodeName, Fit: mapping.Direct},
				{Name: managedValkeyName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.NodeHighAvailability}},
			},
		},
		{
			name:         "valkey needs zone-level high availability",
			category:     taxonomy.CacheRedis,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: managedValkeyName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
				{Name: valkeyMultiNodeName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
			},
		},
		{
			// No page read documents cluster mode or sharding: "clustered" on the
			// configurations page means a primary and a standby.
			name:         "valkey needs sharding",
			category:     taxonomy.CacheRedis,
			capabilities: []taxonomy.Capability{taxonomy.Sharding},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: managedValkeyName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.Sharding}},
				{Name: valkeyMultiNodeName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.Sharding}},
			},
		},
		{
			name:     "load balancer needs nothing",
			category: taxonomy.NetworkLoadBalancer,
			wantFit:  mapping.Direct,
			want: []candidateExpectation{
				{Name: loadBalancerName, Fit: mapping.Direct},
				{Name: loadBalancerProductionName, Fit: mapping.Direct},
			},
		},
		{
			// The Production plan runs several load-balancing nodes as a
			// high-availability cluster and rolls its updates out with zero downtime,
			// so it keeps serving through the loss of a node; the Essentials and
			// Development plans run one node (decision D4, reversed by the maintainer
			// on 2026-11-27 for failover).
			name:         "load balancer needs node-level high availability",
			category:     taxonomy.NetworkLoadBalancer,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: loadBalancerProductionName, Fit: mapping.Direct},
				{Name: loadBalancerName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.NodeHighAvailability}},
			},
		},
		{
			// A frontend forwards tcp or http only, so a load balancer that needs
			// to forward UDP is partial on both offerings, whichever plan it runs
			// (decision D4).
			name:         "load balancer needs udp",
			category:     taxonomy.NetworkLoadBalancer,
			capabilities: []taxonomy.Capability{taxonomy.UDP},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: loadBalancerName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.UDP}},
				{Name: loadBalancerProductionName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.UDP}},
			},
		},
		{
			// Its frontend network is IPv4 only, so neither direction of ipv6 is
			// met, on either offering (decision D4).
			name:         "load balancer needs ipv6",
			category:     taxonomy.NetworkLoadBalancer,
			capabilities: []taxonomy.Capability{taxonomy.IPv6},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: loadBalancerName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.IPv6}},
				{Name: loadBalancerProductionName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.IPv6}},
			},
		},
		{
			name:     "file storage needs nothing",
			category: taxonomy.StorageFile,
			wantFit:  mapping.Direct,
			want: []candidateExpectation{
				{Name: fileStorageName, Fit: mapping.Direct},
				{Name: fileEncryptedName, Fit: mapping.Direct},
			},
		},
		{
			name:         "file storage needs encryption at rest",
			category:     taxonomy.StorageFile,
			capabilities: []taxonomy.Capability{taxonomy.EncryptionAtRest},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: fileEncryptedName, Fit: mapping.Direct},
				{Name: fileStorageName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.EncryptionAtRest}},
			},
		},
		{
			// No page read mentions a snapshot of a share, so a share that needs
			// one is partial on both variants.
			name:         "file storage needs snapshots",
			category:     taxonomy.StorageFile,
			capabilities: []taxonomy.Capability{taxonomy.Snapshots},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: fileStorageName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.Snapshots}},
				{Name: fileEncryptedName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.Snapshots}},
			},
		},
		{
			// Both tiers encrypt at rest and back their data up, so neither
			// capability picks a tier; the base offering wins the tie by name.
			name:         "opensearch needs encryption at rest and snapshots",
			category:     taxonomy.SearchOpenSearch,
			capabilities: []taxonomy.Capability{taxonomy.EncryptionAtRest, taxonomy.Snapshots},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: managedOpenSearchName, Fit: mapping.Direct},
				{Name: openSearchMultiNodeName, Fit: mapping.Direct},
			},
		},
		{
			name:     "opensearch needs nothing",
			category: taxonomy.SearchOpenSearch,
			wantFit:  mapping.Direct,
			want: []candidateExpectation{
				{Name: managedOpenSearchName, Fit: mapping.Direct},
				{Name: openSearchMultiNodeName, Fit: mapping.Direct},
			},
		},
		{
			// UpCloud's high-availability page places a cluster's nodes on
			// physically separated backend hosts and fails a node over
			// automatically, which a 1-node Development plan cannot do.
			name:         "opensearch needs node-level high availability",
			category:     taxonomy.SearchOpenSearch,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
			wantFit:      mapping.Direct,
			want: []candidateExpectation{
				{Name: openSearchMultiNodeName, Fit: mapping.Direct},
				{Name: managedOpenSearchName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.NodeHighAvailability}},
			},
		},
		{
			// An UpCloud zone is one data centre and the high-availability page
			// speaks of hosts, never of zones, so a zone-level request is partial
			// on both tiers, the base named first.
			name:         "opensearch needs zone-level high availability",
			category:     taxonomy.SearchOpenSearch,
			capabilities: []taxonomy.Capability{taxonomy.ZoneHighAvailability},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: managedOpenSearchName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
				{Name: openSearchMultiNodeName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.ZoneHighAvailability}},
			},
		},
		{
			// The backups page: hourly and daily backups, no point in time
			// recovery, on either tier.
			name:         "opensearch needs point-in-time restore",
			category:     taxonomy.SearchOpenSearch,
			capabilities: []taxonomy.Capability{taxonomy.PointInTimeRestore},
			wantFit:      mapping.Partial,
			want: []candidateExpectation{
				{Name: managedOpenSearchName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.PointInTimeRestore}},
				{Name: openSearchMultiNodeName, Fit: mapping.Partial, Missing: []taxonomy.Capability{taxonomy.PointInTimeRestore}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			checkMapping(t, mapping.Map(newResource(t, "res-example", tc.category, tc.capabilities...), cat), tc.wantFit, tc.want)
		})
	}
}

// TestBaseOfferingsOmitVariantCapabilities pins the other half of ADR 0011's
// tier-variant rule: a capability that a tier variant adds is listed on the
// variant alone. If a base offering carried it too, a resource needing nothing
// would tie with the variant for the wrong reason, and the variant would stop
// meaning anything.
func TestBaseOfferingsOmitVariantCapabilities(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	tests := []struct {
		offering     string
		capabilities []taxonomy.Capability
	}{
		{
			offering:     "Block Storage",
			capabilities: []taxonomy.Capability{taxonomy.EncryptionAtRest},
		},
		{
			offering:     "Managed Kubernetes",
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		},
		{
			offering:     "Managed PostgreSQL",
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability, taxonomy.ReadReplicas},
		},
		{
			offering:     "Managed MySQL",
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability, taxonomy.ReadReplicas},
		},
		{
			offering:     managedValkeyName,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		},
		{
			offering:     loadBalancerName,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		},
		{
			offering:     fileStorageName,
			capabilities: []taxonomy.Capability{taxonomy.EncryptionAtRest},
		},
		{
			offering:     managedOpenSearchName,
			capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
		},
	}

	for _, tc := range tests {
		t.Run(tc.offering, func(t *testing.T) {
			t.Parallel()

			o := offeringNamed(t, cat, tc.offering)

			for _, capability := range tc.capabilities {
				if o.Has(capability) {
					t.Errorf("offering %s lists %s, want it on the tier variant that adds it alone",
						text.Quote(o.Name), text.Quote(string(capability)))
				}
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

	t.Fatalf("the catalog has no offering called %s, want one: a test names it", text.Quote(name))

	return catalog.Offering{}
}

// TestCatalogHonoursCancelledContext pins that a cancelled run reads nothing, and
// that the error names the embedded UpCloud catalog and its file on one line.
func TestCatalogHonoursCancelledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := upcloud.New().Catalog(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Catalog() with a cancelled context returned error %v, want one wrapping %v", err, context.Canceled)
	}

	if strings.ContainsAny(err.Error(), "\r\n") {
		t.Errorf("Catalog() error = %q, want a single line", err.Error())
	}

	for _, want := range []string{"embedded UpCloud catalog", catalogFile} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Catalog() error = %q, want it to name %q", err.Error(), want)
		}
	}
}

// TestCatalogErrorNamesNoOtherTarget pins PRD 77's rule that no error says
// "OVHcloud" or "Scaleway" when the target is UpCloud. The other adapters' own
// tests pin the other directions.
func TestCatalogErrorNamesNoOtherTarget(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := upcloud.New().Catalog(ctx)
	if err == nil {
		t.Fatalf("Catalog() with a cancelled context returned no error, want one naming the UpCloud catalog")
	}

	for _, other := range []string{"OVHcloud", "Scaleway"} {
		if strings.Contains(err.Error(), other) {
			t.Errorf("Catalog() error = %q, want no other target's name in it", err.Error())
		}
	}
}

// TestSizedRegistryIsNoFit pins that issue #557 leaves UpCloud as it is: it
// serves no registry at all, so a registry that gives the GiB of images stored,
// which ADR 0055 now prices on the targets that sell one, finds no offering and
// is not estimated for lack of a fit rather than for a size.
func TestSizedRegistryIsNoFit(t *testing.T) {
	t.Parallel()

	cat := catalogOf(t)

	r := inventory.Resource{
		ID:       "registry-example",
		RawType:  "AWS::ECR::Repository",
		Category: taxonomy.RegistryContainer,
		Region:   "eu-west-1",
		Size:     &inventory.Size{StorageGiB: number(150)},
	}

	inv, err := inventory.New("aws", []inventory.Resource{r})
	if err != nil {
		t.Fatalf("inventory.New() returned unexpected error: %v", err)
	}

	mapped := mapping.Map(inv.Resources()[0], cat)
	if mapped.Fit != mapping.None {
		t.Errorf("Map() fit = %q, want %q: no UpCloud offering serves %s",
			mapped.Fit, mapping.None, text.Quote(string(taxonomy.RegistryContainer)))
	}

	got := estimate.For(mapped, cat.Snapshot().DefaultRegion)

	if got.Estimated {
		t.Fatalf("For() estimated %s, want no estimate", got.Monthly)
	}

	if got.Reason != estimate.NoFit {
		t.Errorf("For() Reason = %s, want %s", text.Quote(string(got.Reason)), text.Quote(string(estimate.NoFit)))
	}
}

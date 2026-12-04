//go:build e2e

package e2e_test

// This file pins the three-target comparison of every taxonomy category PRDs
// #552, #571 and #581 add: their last milestone, "Comparison, docs and close",
// asks for one fixture inventory with a resource of every new category,
// assessed against OVHcloud, Scaleway and UpCloud, golden for Markdown and for
// JSON, so each target's direct, partial and none for the new categories show
// side by side. One fixture serves all three PRDs, because the three milestones
// ask for the same comparison and one report shows the ten new categories
// together.
//
// The fixture is inventory format version 2, so its resources can carry sizes,
// and every category the estimate prices is sized, so the comparison shows an
// amount rather than "size unknown". Its three network.dns resources are the
// global ones (PRD #581): a public, a signed and a routed zone, written with no
// region and no size, because a zone is served from the provider's own name
// servers and no inventory field sizes it.
//
// OVHcloud's DNS zone is global and lists dnssec alone (PRD #581 milestone 5),
// so a public and a signed zone are direct there and a routed one is partial;
// UpCloud has none (its SOURCES.md records the omission under *Left out on
// purpose*), so its DNS rows are fit none. A target that serves none of a
// category is none too, which is what UpCloud's rows for messaging.topic,
// serverless.container, registry.container, database.mongodb and messaging.kafka
// and Scaleway's rows for storage.file show.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/testutil"
)

const (
	// newCategoriesInventory is the one fixture all three PRDs' comparison
	// milestones share: one resource of every category they add.
	newCategoriesInventory = "new-categories.json"
	// newCategoriesMarkdownGolden and newCategoriesJSONGolden are what
	// `assess --target all` writes of it: the comparison report as Markdown, and
	// the comparison document as the version 3 JSON document (ADR 0018, ADR
	// 0030).
	newCategoriesMarkdownGolden = "new-categories-all.golden"
	newCategoriesJSONGolden     = "new-categories-all.json.golden"
	// newCategoryResourceCount is how many resources the fixture holds: one of
	// each of the ten new categories, and network.dns three times, because a
	// public, a signed and a routed zone are what tell the fits apart.
	newCategoryResourceCount = 12
	// comparisonResourcesHeading is the heading that starts the comparison's
	// table of fits, one row per resource and a column per target. It is one
	// heading level below the single-target table of fits.
	comparisonResourcesHeading = "### Resources"
	// noFitReason is the estimate reason a target that serves no offering of a
	// resource's category records: fits none, so nothing could be priced.
	noFitReason = "no-fit"
)

// newCategories are the taxonomy categories the three PRDs add: seven for PRD
// #552, two for PRD #571 and one for PRD #581. The fixture holds at least one
// resource of each, and nothing of any other category.
func newCategories() []string {
	return []string{
		"cache.redis",
		"database.mongodb",
		"network.loadbalancer",
		"registry.container",
		"storage.file",
		"messaging.topic",
		"serverless.container",
		"search.opensearch",
		"messaging.kafka",
		"network.dns",
	}
}

// globalDNSOffering is one target's network.dns offering that is global: the
// offering's name, and the --target key of the target that serves it.
type globalDNSOffering struct {
	key      string
	offering string
}

// globalDNSOfferings returns the targets that serve network.dns from a global
// offering, in the order targets() compares them in: OVHcloud's DNS zone and
// Scaleway's Domains and DNS are served from the provider's own name servers
// and read by no region the user picks, so the comparison marks both (ADR
// 0048). UpCloud hosts no zone, and a target whose DNS offering is not global
// has no row here.
func globalDNSOfferings() []globalDNSOffering {
	return []globalDNSOffering{
		{key: ovhcloudKey, offering: "DNS zone"},
		{key: scalewayKey, offering: "Domains and DNS"},
	}
}

// globalOfferingCell is how the comparison marks a global best offering: the
// offering's name in a code span, then the mark (ADR 0048).
func globalOfferingCell(offering string) string {
	return "`" + offering + "` (global)"
}

// newCategoryCase is one resource of the fixture, the category it holds and the
// fit each target's catalog gives it, keyed by --target value.
//
// The fits are what the catalogs decide, not what the report happens to print:
// a target's fit is direct when its best offering lists every capability the
// resource uses, partial when it lacks some, and none when no offering of the
// target serves the category at all. Each resource below was chosen for the
// difference it shows, in its doc comment.
type newCategoryCase struct {
	id       string
	category string
	fits     map[string]string
}

// newCategoryCases returns the fixture's resources and the fits its capabilities
// give on each target.
func newCategoryCases() []newCategoryCase {
	return []newCategoryCase{
		{
			// A cache that shards: Scaleway's Cluster mode lists sharding and is
			// direct, and every OVHcloud and UpCloud Valkey offering lacks it
			// ("Cluster mode (sharding) is not supported" on OVHcloud), so those
			// are partial.
			id:       "cache-shop",
			category: "cache.redis",
			fits:     fits("partial", "direct", "partial"),
		},
		{
			// A container scaled by requests: only Scaleway serves
			// serverless.container, and it is priced by usage.
			id:       "containers-shop",
			category: "serverless.container",
			fits:     fits("none", "direct", "none"),
		},
		{
			// A document database restored to a point in time and read from
			// replicas: OVHcloud's Managed MongoDB Advanced lists both and is
			// direct, Scaleway's MongoDB offerings list neither and are partial,
			// and UpCloud runs no MongoDB (its managed databases are PostgreSQL,
			// MySQL, Valkey and OpenSearch), so it is none.
			id:       "db-docs",
			category: "database.mongodb",
			fits:     fits("direct", "partial", "none"),
		},
		{
			// A file share with snapshots: OVHcloud's File Storage is a managed NFS
			// share and lists snapshots, so it is direct; UpCloud's File Storage is
			// NFS too and lists no snapshots, so it is partial; Scaleway serves no
			// storage.file (virtiofs, not NFS), so it is none.
			id:       "files-shared",
			category: "storage.file",
			fits:     fits("direct", "none", "partial"),
		},
		{
			// A broker cluster that encrypts at rest: OVHcloud's Analytics for
			// Kafka lists encryption-at-rest and is direct, Scaleway's Kafka
			// clusters list neither encryption at rest nor backups and are
			// partial, and UpCloud runs no Kafka, so it is none.
			id:       "kafka-events",
			category: "messaging.kafka",
			fits:     fits("direct", "partial", "none"),
		},
		{
			// A load balancer that forwards UDP: OVHcloud's load balancer has UDP
			// listeners and is direct, and Scaleway's and UpCloud's document TCP
			// and HTTP frontends only, so both are partial.
			id:       "lb-edge",
			category: "network.loadbalancer",
			fits:     fits("direct", "partial", "partial"),
		},
		{
			// A private registry with no capability: OVHcloud's Managed Private
			// Registry and Scaleway's Container Registry are generally available
			// and direct, and UpCloud's is in open beta and not in the snapshot,
			// so it is none.
			id:       "registry-images",
			category: "registry.container",
			fits:     fits("direct", "direct", "none"),
		},
		{
			// A search cluster with node level high availability and snapshots:
			// OVHcloud's and UpCloud's multi-node offerings list both and are
			// direct, and Scaleway's High Availability offering lists node level
			// high availability but neither snapshots nor backups, so it is
			// partial.
			id:       "search-catalog",
			category: "search.opensearch",
			fits:     fits("direct", "partial", "direct"),
		},
		{
			// A topic: only Scaleway's Topics and Events serves messaging.topic,
			// and it is priced by usage.
			id:       "topic-events",
			category: "messaging.topic",
			fits:     fits("none", "direct", "none"),
		},
		{
			// A public zone with no capability: OVHcloud's DNS zone and Scaleway's
			// Domains and DNS are direct, and both are global, so the comparison
			// marks each; UpCloud hosts no zone (its SOURCES.md, *Left out on
			// purpose*), so it is none.
			id:       "zone-public",
			category: "network.dns",
			fits:     fits("direct", "direct", "none"),
		},
		{
			// A zone that routes its answers: Scaleway's weighted, Geo IP,
			// health-check and view records list dns-routing, so it is still
			// direct there, and OVHcloud's one product that routes answers, the
			// Global Load Balancer, is in alpha and the snapshot records only
			// generally available products (SOURCES.md, *DNS zone*), so it is
			// partial there.
			id:       "zone-routed",
			category: "network.dns",
			fits:     fits("partial", "direct", "none"),
		},
		{
			// A signed zone: OVHcloud's DNSSEC guide signs a zone for a domain
			// registered elsewhere, so it is direct there, and Scaleway's DNSSEC
			// page covers internal domains alone, so signing an external zone is
			// not stated and the offering claims no dnssec, which makes it
			// partial there.
			id:       "zone-signed",
			category: "network.dns",
			fits:     fits("direct", "partial", "none"),
		},
	}
}

// fits returns the fit each target gives one resource, keyed by --target value
// in the order the targets are compared in: OVHcloud, Scaleway, UpCloud.
func fits(ovhcloud, scaleway, upcloud string) map[string]string {
	return map[string]string{
		ovhcloudKey: ovhcloud,
		scalewayKey: scaleway,
		upcloudKey:  upcloud,
	}
}

// notEstimatedReason returns the estimate reason a target that serves category
// must report, and "" for a category the estimate prices.
//
// network.loadbalancer (ADR 0046) and network.dns (ADR 0048) are never priced,
// and messaging.topic and serverless.container are priced by usage
// (estimate.PricingOf). registry.container is priced by the GiB of images it
// stores (ADR 0055), and the fixture's registry gives no size, so it reads
// no-size. Every resource of a priced category in the fixture is sized, so one
// served by a target is estimated there and the comparison shows an amount.
func notEstimatedReason(category string) string {
	switch category {
	case "network.loadbalancer", "network.dns":
		return "not-priced"
	case "registry.container":
		return "no-size"
	case "messaging.topic", "serverless.container":
		return "usage-priced"
	default:
		return ""
	}
}

// TestAssessNewCategoriesComparison pins the comparison of PRDs #552, #571 and
// #581 end to end: the built binary, run with no environment, assesses the one
// fixture inventory against every target as Markdown and as JSON, and each run
// writes its golden file. The goldens are the specification of the report; the
// assertions beside them hold every fit to what the catalogs decide, so -update
// cannot accept a changed verdict, and they pin that each target's rows show
// direct, partial and none for the new categories side by side.
func TestAssessNewCategoriesComparison(t *testing.T) {
	t.Parallel()

	inventory := filepath.Join("testdata", newCategoriesInventory)

	t.Run("the fixture holds one resource of every new category", func(t *testing.T) {
		t.Parallel()

		checkNewCategoriesFixture(t)
	})

	t.Run("the Markdown comparison", func(t *testing.T) {
		t.Parallel()

		got := assess(t, allKey, inventory)

		if got.code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", got.code, got.stderr)
		}

		if got.stderr != "" {
			t.Errorf("stderr = %q, want empty", got.stderr)
		}

		testutil.Golden(t, goldenPath(newCategoriesMarkdownGolden), []byte(got.stdout))

		checkComparisonTitle(t, got.stdout)
		checkNewCategoryFits(t, got.stdout)
	})

	t.Run("the JSON comparison", func(t *testing.T) {
		t.Parallel()

		got := assess(t, allKey, inventory, "--format", jsonFormat)

		if got.code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", got.code, got.stderr)
		}

		if got.stderr != "" {
			t.Errorf("stderr = %q, want empty", got.stderr)
		}

		testutil.Golden(t, goldenPath(newCategoriesJSONGolden), []byte(got.stdout))

		checkNewCategoryDocument(t, got.stdout)
	})
}

// fixtureResource is the part of a fixture resource the test checks: its ID, the
// category it holds and whether it gives a region or a size.
type fixtureResource struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Region   string `json:"region"`
	Size     *struct {
		VCPUs int `json:"vcpus"`
	} `json:"size"`
}

// checkNewCategoriesFixture checks the fixture itself: it is inventory format
// version 2, it holds each of newCategories at least once and nothing of any
// other category, its IDs and categories are the ones newCategoryCases names,
// and its three network.dns zones give no region and no size, as a global
// resource is written (PRD #581, ADR 0048). The rules table above and the file
// therefore cannot drift apart.
func checkNewCategoriesFixture(t *testing.T) {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", newCategoriesInventory))
	if err != nil {
		t.Fatalf("read the fixture: %v", err)
	}

	var doc struct {
		SchemaVersion int               `json:"schemaVersion"`
		Resources     []fixtureResource `json:"resources"`
	}

	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode the fixture: %v", err)
	}

	if doc.SchemaVersion != schemaVersionV2 {
		t.Errorf("the fixture's schemaVersion = %d, want %d: its resources carry sizes and usage",
			doc.SchemaVersion, schemaVersionV2)
	}

	if len(doc.Resources) != newCategoryResourceCount {
		t.Errorf("the fixture holds %d resources, want %d", len(doc.Resources), newCategoryResourceCount)
	}

	categorized := make(map[string]string)

	for _, r := range doc.Resources {
		if _, twice := categorized[r.ID]; twice {
			t.Errorf("the fixture holds the resource %q twice", r.ID)
		}

		categorized[r.ID] = r.Category

		if !slices.Contains(newCategories(), r.Category) {
			t.Errorf("the fixture's resource %q holds the category %q, want one of the new categories %v",
				r.ID, r.Category, newCategories())
		}

		if r.Category != "network.dns" {
			continue
		}

		if r.Region != "" {
			t.Errorf("the fixture's zone %q gives the region %q, want none: a zone is a global resource",
				r.ID, r.Region)
		}

		if r.Size != nil {
			t.Errorf("the fixture's zone %q gives a size, want none: network.dns's row in the size-field table holds no field",
				r.ID)
		}
	}

	for _, category := range newCategories() {
		if !slices.ContainsFunc(doc.Resources, func(r fixtureResource) bool { return r.Category == category }) {
			t.Errorf("the fixture holds no resource of the category %q", category)
		}
	}

	for _, tc := range newCategoryCases() {
		if got, ok := categorized[tc.id]; !ok {
			t.Errorf("the fixture holds no resource %q, which newCategoryCases names", tc.id)
		} else if got != tc.category {
			t.Errorf("the fixture's resource %q holds the category %q, want %q", tc.id, got, tc.category)
		}
	}
}

// checkNewCategoryFits checks the comparison's Resources table: every fixture
// resource has a row with its category and each target's fit, and each zone's
// best offering on every target whose DNS offering is global carries the mark,
// because OVHcloud's DNS zone and Scaleway's Domains and DNS are served from
// the provider's own name servers and not from a region the user picks (ADR
// 0048).
func checkNewCategoryFits(t *testing.T, report string) {
	t.Helper()

	columns := make(map[string]int)

	for i, name := range tableColumns(t, report, comparisonResourcesHeading) {
		columns[name] = i
	}

	for _, name := range []string{"ID", "Category"} {
		if _, ok := columns[name]; !ok {
			t.Fatalf("the comparison's Resources table has no %q column: %v", name, columns)
		}
	}

	rows := make(map[string][]string)

	for _, cells := range tableDataRows(t, report, comparisonResourcesHeading) {
		if len(cells) != len(columns) {
			t.Fatalf("the comparison's row %q has %d cells, the header has %d",
				strings.Join(cells, " | "), len(cells), len(columns))
		}

		rows[codeSpanText(cells[columns["ID"]])] = cells
	}

	if len(rows) != newCategoryResourceCount {
		t.Errorf("the comparison holds %d resource rows, want %d: one per resource of the fixture",
			len(rows), newCategoryResourceCount)
	}

	for _, tc := range newCategoryCases() {
		row, ok := rows[tc.id]
		if !ok {
			t.Errorf("the comparison holds no row for %q", tc.id)

			continue
		}

		if got := codeSpanText(row[columns["Category"]]); got != tc.category {
			t.Errorf("%s category = %q, want %q", tc.id, got, tc.category)
		}

		for _, target := range targets() {
			column := "`" + target.name + "` fit"
			if _, ok := columns[column]; !ok {
				t.Fatalf("the comparison's Resources table has no %q column: %v", column, columns)
			}

			if got := row[columns[column]]; got != tc.fits[target.key] {
				t.Errorf("%s fit on %s = %q, want %q", tc.id, target.key, got, tc.fits[target.key])
			}
		}

		if tc.category != "network.dns" {
			continue
		}

		// Each target whose DNS offering is global, looked up by key, marks the
		// zones' best offering (ADR 0048).
		for _, offering := range globalDNSOfferings() {
			index := slices.IndexFunc(targets(), func(target targetCase) bool {
				return target.key == offering.key
			})
			if index < 0 {
				t.Fatalf("the targets hold no %q, which serves the zones from the global offering %q",
					offering.key, offering.offering)
			}

			column := "`" + targets()[index].name + "` best offering"
			if _, ok := columns[column]; !ok {
				t.Fatalf("the comparison's Resources table has no %q column: %v", column, columns)
			}

			if got, want := row[columns[column]], globalOfferingCell(offering.offering); got != want {
				t.Errorf("%s best offering on %s = %q, want %q: a zone is served from the provider's own name servers (ADR 0048)",
					tc.id, offering.key, got, want)
			}
		}
	}
}

// TestAssessNewCategoriesRegion pins --region on the binary against OVHcloud's
// global network.dns offering (PRD #581, ADR 0048): the built binary assesses
// the fixture in a declared region it names, and each zone's best offering is
// the global DNS zone with the mark, in whatever region the run chose, because
// the offering is bound to no region the user picks. The zones' fits stay
// direct / partial / direct, and no zone's reasons say it is not offered in the
// chosen region.
func TestAssessNewCategoriesRegion(t *testing.T) {
	t.Parallel()

	inventory := filepath.Join("testdata", newCategoriesInventory)

	var (
		ovhcloudDNS globalDNSOffering
		found       bool
	)

	for _, offering := range globalDNSOfferings() {
		if offering.key == ovhcloudKey {
			ovhcloudDNS, found = offering, true

			break
		}
	}

	if !found {
		t.Fatalf("the global DNS offerings hold no %q: the zones' best offering is its global one",
			ovhcloudKey)
	}

	for _, region := range []string{"GRA", "WAW"} {
		t.Run(region, func(t *testing.T) {
			t.Parallel()

			got := assess(t, ovhcloudKey, inventory, "--region", ovhcloudKey+"="+region)
			if got.code != 0 {
				t.Fatalf("exit code = %d, want 0; stderr = %q", got.code, got.stderr)
			}

			if got.stderr != "" {
				t.Errorf("stderr = %q, want empty", got.stderr)
			}

			if want := "- Region: `" + region + "` (chosen with `--region`)"; !strings.Contains(got.stdout, want) {
				t.Errorf("the report does not name the chosen region %q:\n%s", region, got.stdout)
			}

			rows := make(map[string]resourceRow)

			for _, row := range resourceRows(t, got.stdout) {
				rows[row.id] = row
			}

			for _, tc := range newCategoryCases() {
				if tc.category != "network.dns" {
					continue
				}

				row, ok := rows[tc.id]
				if !ok {
					t.Errorf("the report holds no row for %q in %s", tc.id, region)

					continue
				}

				if want := tc.fits[ovhcloudKey]; row.fit != want {
					t.Errorf("%s fit in %s = %q, want %q", tc.id, region, row.fit, want)
				}

				if want := globalOfferingCell(ovhcloudDNS.offering); row.offering != want {
					t.Errorf("%s best offering in %s = %q, want %q: a zone is served from the provider's own name servers, not from the region the run chose (ADR 0048)",
						tc.id, region, row.offering, want)
				}

				if strings.Contains(row.reason, "not offered in") {
					t.Errorf("%s reasons in %s = %q, want no %q: the global offering is offered in every region the target lists",
						tc.id, region, row.reason, "not offered in")
				}
			}
		})
	}
}

// comparisonResource is the part of one resource of the version 3 JSON
// comparison document the test checks: its category, its fit, its best offering
// with the global mark and its estimate.
type comparisonResource struct {
	ID                 string `json:"id"`
	Category           string `json:"category"`
	Fit                string `json:"fit"`
	BestOffering       string `json:"bestOffering"`
	BestOfferingGlobal bool   `json:"bestOfferingGlobal"`
	Estimate           struct {
		Estimated bool   `json:"estimated"`
		Amount    string `json:"amount"`
		Reason    string `json:"reason"`
	} `json:"estimate"`
}

// comparisonDocument is the part of the version 3 JSON comparison document the
// test checks: the header, and each target's resources.
type comparisonDocument struct {
	SchemaVersion int    `json:"schemaVersion"`
	Kind          string `json:"kind"`
	InventoryName string `json:"inventoryName"`
	Targets       []struct {
		Key       string               `json:"key"`
		Resources []comparisonResource `json:"resources"`
	} `json:"targets"`
}

// checkNewCategoryDocument checks the JSON comparison document: it is a version
// 3 comparison of the fixture, it holds one entry per target in the order the
// CLI compares them in, every resource with its category and each target's fit,
// each zone's best offering on every target whose DNS offering is global with
// "bestOfferingGlobal": true (ADR 0048), and the estimate
// each category takes: an amount for a priced category on a target that serves
// it, and the never-priced or usage-priced reason for the others.
func checkNewCategoryDocument(t *testing.T, document string) {
	t.Helper()

	var doc comparisonDocument

	if err := json.Unmarshal([]byte(document), &doc); err != nil {
		t.Fatalf("decode the comparison document: %v", err)
	}

	if doc.SchemaVersion != schemaVersionCurrent {
		t.Errorf("schemaVersion = %d, want %d", doc.SchemaVersion, schemaVersionCurrent)
	}

	if doc.Kind != "comparison" {
		t.Errorf("kind = %q, want %q", doc.Kind, "comparison")
	}

	if doc.InventoryName != newCategoriesInventory {
		t.Errorf("inventoryName = %q, want %q", doc.InventoryName, newCategoriesInventory)
	}

	if len(doc.Targets) != len(targets()) {
		t.Fatalf("the document holds %d targets, want %d", len(doc.Targets), len(targets()))
	}

	for i, entry := range doc.Targets {
		if want := targets()[i].key; entry.Key != want {
			t.Errorf("target %d = %q, want %q: the CLIs compare in key order", i, entry.Key, want)
		}
	}

	for _, tc := range newCategoryCases() {
		for _, target := range targets() {
			found, ok := findTargetResource(doc, target.key, tc.id)
			if !ok {
				t.Errorf("%s holds no resource %q", target.key, tc.id)

				continue
			}

			if found.Category != tc.category {
				t.Errorf("%s %s category = %q, want %q", target.key, tc.id, found.Category, tc.category)
			}

			if found.Fit != tc.fits[target.key] {
				t.Errorf("%s %s fit = %q, want %q", target.key, tc.id, found.Fit, tc.fits[target.key])
			}

			checkNewCategoryEstimate(t, found, tc, target.key)
		}

		if tc.category != "network.dns" {
			continue
		}

		for _, offering := range globalDNSOfferings() {
			// A missing resource is reported by the loop above.
			found, ok := findTargetResource(doc, offering.key, tc.id)
			if !ok {
				continue
			}

			if found.BestOffering != offering.offering {
				t.Errorf("%s %s bestOffering = %q, want %q",
					offering.key, tc.id, found.BestOffering, offering.offering)
			}

			if !found.BestOfferingGlobal {
				t.Errorf("%s %s does not hold bestOfferingGlobal: true, want the mark of a global offering (ADR 0048)",
					offering.key, tc.id)
			}
		}
	}
}

// findTargetResource returns the resource with id in the entry of the target
// with key, and whether the document holds it. It is named apart from
// findResource, which searches an inventory.
func findTargetResource(doc comparisonDocument, key, id string) (comparisonResource, bool) {
	for _, entry := range doc.Targets {
		if entry.Key != key {
			continue
		}

		for _, r := range entry.Resources {
			if r.ID == id {
				return r, true
			}
		}
	}

	return comparisonResource{}, false
}

// checkNewCategoryEstimate checks one target's estimate for one resource: a
// target that serves a priced category estimates the sized resource and holds an
// amount; a target that does not serve the category estimates nothing and gives
// the reason no-fit; and a category no target prices holds the reason the
// estimate gives it.
func checkNewCategoryEstimate(t *testing.T, got comparisonResource, tc newCategoryCase, target string) {
	t.Helper()

	if tc.fits[target] == "none" {
		if got.Estimate.Estimated {
			t.Errorf("%s %s is estimated at %q although no offering serves its category",
				target, tc.id, got.Estimate.Amount)
		}

		if got.Estimate.Reason != noFitReason {
			t.Errorf("%s %s estimate reason = %q, want %q: no offering serves its category",
				target, tc.id, got.Estimate.Reason, noFitReason)
		}

		return
	}

	if reason := notEstimatedReason(tc.category); reason != "" {
		if got.Estimate.Estimated {
			t.Errorf("%s %s is estimated at %q, want no estimate: the category is %s",
				target, tc.id, got.Estimate.Amount, reason)
		}

		if got.Estimate.Reason != reason {
			t.Errorf("%s %s estimate reason = %q, want %q", target, tc.id, got.Estimate.Reason, reason)
		}

		return
	}

	if !got.Estimate.Estimated {
		t.Errorf("%s %s is not estimated (reason %q), want an estimate: the resource is sized and the category priced",
			target, tc.id, got.Estimate.Reason)
	}

	if got.Estimate.Estimated && got.Estimate.Amount == "" {
		t.Errorf("%s %s is estimated without an amount", target, tc.id)
	}
}

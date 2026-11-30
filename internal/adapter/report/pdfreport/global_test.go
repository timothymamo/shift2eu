package pdfreport_test

// The global-services note of the PDF report (PRD #581, The region model,
// Reports): a report that shows a global offering says once, under the
// Resources table, what "(global)" means. The note says the provider serves the
// offering from its own locations, which may be outside the EU, and that the
// target's SOURCES.md names them or records them as not stated (the audit of PR
// #783: Scaleway records its name servers' location as not stated). A target
// that records an absence must not be reported as if it had stated a location.

import (
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

const (
	// globalNoteOpening is how the note starts: what the mark means.
	globalNoteOpening = "not bound to a region you choose"
	// globalNoteLocations is the clause that says a target may record where the
	// offering is served as not stated, which the note has to carry.
	globalNoteLocations = "names, or records as not stated"
)

// dnsResources is the inventory this test renders: two public DNS zones with no
// region (PRD #581), which map onto testutil.DNSCatalog's global offerings, so
// the report shows the mark and writes the note.
func dnsResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:       "zone-public",
			RawType:  "AWS::Route53::HostedZone",
			Category: taxonomy.NetworkDNS,
		},
		{
			ID:           "zone-signed",
			RawType:      "AWS::Route53::HostedZone",
			Category:     taxonomy.NetworkDNS,
			Capabilities: []taxonomy.Capability{taxonomy.DNSSEC},
		},
	}
}

// TestReportGlobalNote pins the note the PDF writes when a table shows a global
// offering: said once, and saying that SOURCES.md names the offering's locations
// or records them as not stated.
func TestReportGlobalNote(t *testing.T) {
	t.Parallel()

	a := assessment.Assess(newInventory(t, sourceName, dnsResources()), testutil.DNSCatalog(t))

	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))
	text := file.squashed()

	if count := strings.Count(text, squash(globalNoteOpening)); count != 1 {
		t.Errorf("the PDF says what (global) means %d times, want once; its text is:\n%s", count, text)
	}

	if count := strings.Count(text, squash(globalNoteLocations)); count != 1 {
		t.Errorf("the PDF says %q %d times, want once: a target may record a location as not stated; its text is:\n%s",
			globalNoteLocations, count, text)
	}
}

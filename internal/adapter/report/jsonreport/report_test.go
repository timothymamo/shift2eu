package jsonreport_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

// The JSON reporter renders the same content as the Markdown report, so it must
// be usable wherever the use cases expect a reporter: the goldens pin what it
// writes, this pins the ports it implements. It implements both, because a run
// with several targets writes a comparison document (docs/adr/0016). A reporter
// writes the schemaVersion it was built with, so both ports are pinned in the
// two versions this package writes.
var (
	_ analysis.Reporter           = jsonreport.New(jsonreport.Version2)
	_ analysis.ComparisonReporter = jsonreport.New(jsonreport.Version2)
	_ analysis.Reporter           = jsonreport.New(jsonreport.Version3)
	_ analysis.ComparisonReporter = jsonreport.New(jsonreport.Version3)
)

const (
	// inventoryFileName is the base name of the fixture inventory file, and what
	// a document shows as inventoryName.
	inventoryFileName = "inventory.json"
	// sourceName is the source the ordinary fixture inventory was taken from.
	sourceName = "aws"
	// scalewayTarget is the display name of the fixture catalog.
	scalewayTarget = "Scaleway"
	// scalewaySourceURL is the source URL of the fixture catalog's snapshot.
	scalewaySourceURL = "https://www.scaleway.com/en/pricing/"
	// scalewayRetrievedOn is the retrieval date of the fixture catalog's
	// snapshot, as the document prints it.
	scalewayRetrievedOn = "2026-11-01"
)

// awsResources is one inventory covering every fit: direct, partial, none for a
// category no offering serves, and unclassified. It is the inventory of the
// Markdown report's report.golden, so the two documents carry the same content.
func awsResources() []inventory.Resource {
	return []inventory.Resource{
		{
			ID:           "bucket-example",
			RawType:      "AWS::S3::Bucket",
			Category:     taxonomy.StorageObject,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6, taxonomy.ObjectVersioning},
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
			ID:           "i-0123456789abcdef0",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
		},
		{
			ID:       "misc-example",
			RawType:  "AWS::CloudFormation::CustomResource",
			Category: taxonomy.Unclassified,
			Region:   "eu-west-1",
		},
		{
			// Two missing capabilities, so the resource is partial and lists two
			// required changes.
			ID:           "partial-example",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability, taxonomy.Snapshots},
		},
	}
}

// newInventory builds the only kind of inventory the domain lets through.
func newInventory(t *testing.T, source string, resources []inventory.Resource) inventory.Inventory {
	t.Helper()

	inv, err := inventory.New(source, resources)
	if err != nil {
		t.Fatalf("inventory.New() returned unexpected error: %v", err)
	}

	return inv
}

// render writes the schemaVersion 2 document of a and meta and returns it: the
// goldens this package pinned before version 3 existed, which stay byte for byte
// what they were (docs/adr/0018, docs/adr/0030).
func render(tb testing.TB, a assessment.Assessment, meta analysis.ReportMeta) []byte {
	tb.Helper()

	return renderVersion(tb, a, meta, jsonreport.Version2)
}

// renderVersion writes the document of a and meta in version and returns it.
func renderVersion(tb testing.TB, a assessment.Assessment, meta analysis.ReportMeta, version int) []byte {
	tb.Helper()

	var out bytes.Buffer
	if err := jsonreport.New(version).Report(tb.Context(), &out, a, meta); err != nil {
		tb.Fatalf("Report() in schemaVersion %d returned unexpected error: %v", version, err)
	}

	return out.Bytes()
}

// TestReporterRefusesAnUnsupportedSchemaVersion pins that a reporter writes one of
// the versions this package defines and refuses any other when it reports:
// version 1 is the frozen first format and version 4 does not exist, so neither
// is a document this package may write (docs/adr/0018, docs/adr/0030). The
// refusal happens at report time, writes nothing, and names the version it was
// built with and the ones it writes.
func TestReporterRefusesAnUnsupportedSchemaVersion(t *testing.T) {
	t.Parallel()

	a := assessment.Assess(newInventory(t, sourceName, awsResources()), testutil.ScalewayCatalog(t))
	c := assessment.Compare(assessTargets(t, comparisonInventory(t), threeTargetKeys()))
	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	tests := []struct {
		name    string
		version int
	}{
		{name: "the frozen version 1", version: 1},
		{name: "a version that does not exist", version: 4},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			reporter := jsonreport.New(tc.version)

			var single bytes.Buffer

			err := reporter.Report(t.Context(), &single, a, meta)
			if err == nil {
				t.Fatalf("Report() in schemaVersion %d = nil, want an error", tc.version)
			}

			if single.Len() != 0 {
				t.Errorf("Report() in schemaVersion %d wrote %d bytes, want none:\n%s",
					tc.version, single.Len(), single.String())
			}

			var comparison bytes.Buffer

			err = reporter.ReportComparison(t.Context(), &comparison, c, meta)
			if err == nil {
				t.Fatalf("ReportComparison() in schemaVersion %d = nil, want an error", tc.version)
			}

			if comparison.Len() != 0 {
				t.Errorf("ReportComparison() in schemaVersion %d wrote %d bytes, want none:\n%s",
					tc.version, comparison.Len(), comparison.String())
			}
		})
	}
}

// TestReporterRefusalNamesTheVersionsItWrites pins the message of the refusal: a
// caller that asked for a version this package does not write learns which ones
// it does, so it can pick one without reading the source.
func TestReporterRefusalNamesTheVersionsItWrites(t *testing.T) {
	t.Parallel()

	a := assessment.Assess(newInventory(t, sourceName, awsResources()), testutil.ScalewayCatalog(t))

	var out bytes.Buffer

	err := jsonreport.New(4).Report(t.Context(), &out, a, analysis.ReportMeta{InventoryName: inventoryFileName})
	if err == nil {
		t.Fatal("Report() in schemaVersion 4 = nil, want an error")
	}

	msg := err.Error()

	for _, want := range []string{"schemaVersion", "4", "2", "3"} {
		if !strings.Contains(msg, want) {
			t.Errorf("Report() error = %q, want it to mention %q", msg, want)
		}
	}
}

// TestReport pins the whole document against the Scaleway fixture catalog: the
// version and kind, the metadata, the summary, one resource per verdict in the
// assessment's order, and the blockers, with the same content as the Markdown
// report's report.golden.
func TestReport(t *testing.T) {
	t.Parallel()

	scaleway := testutil.ScalewayCatalog(t)

	tests := []struct {
		name       string
		inventory  inventory.Inventory
		meta       analysis.ReportMeta
		goldenFile string
	}{
		{
			name:       "every fit with the inventory file name",
			inventory:  newInventory(t, sourceName, awsResources()),
			meta:       analysis.ReportMeta{InventoryName: inventoryFileName},
			goldenFile: "testdata/report.golden",
		},
		{
			name:       "no inventory file name writes an empty name",
			inventory:  newInventory(t, sourceName, awsResources()),
			meta:       analysis.ReportMeta{},
			goldenFile: "testdata/report-no-inventory-name.golden",
		},
		{
			name:       "empty inventory keeps empty arrays and no blockers",
			inventory:  newInventory(t, sourceName, nil),
			meta:       analysis.ReportMeta{InventoryName: inventoryFileName},
			goldenFile: "testdata/report-empty.golden",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := render(t, assessment.Assess(test.inventory, scaleway), test.meta)
			testutil.Golden(t, test.goldenFile, got)

			checkDocument(t, got)
		})
	}
}

// checkDocument asserts the properties every document of the format has: it is
// valid JSON, it is valid UTF-8, and it ends with exactly one newline.
func checkDocument(t *testing.T, out []byte) {
	t.Helper()

	if !json.Valid(out) {
		t.Errorf("the document is not valid JSON:\n%s", out)
	}

	if !utf8.Valid(out) {
		t.Errorf("the document is not valid UTF-8:\n%q", out)
	}

	if !bytes.HasSuffix(out, []byte("\n")) || bytes.HasSuffix(out, []byte("\n\n")) {
		t.Errorf("the document must end with exactly one newline, it ends with %q",
			out[max(0, len(out)-2):])
	}
}

// snapshotDate is the date the document writes for a snapshot, as the Markdown
// report prints it: the retrieval date in UTC, YYYY-MM-DD.
func snapshotDate(snapshot catalog.Snapshot) string {
	return snapshot.RetrievedOn.UTC().Format("2006-01-02")
}

// TestReportSnapshotDateIsUTC pins that the retrieval date is the UTC date, as
// the Markdown report prints it: a snapshot taken just after midnight in a zone
// east of UTC must not show the previous day.
func TestReportSnapshotDateIsUTC(t *testing.T) {
	t.Parallel()

	a := assessment.Assessment{
		Target: scalewayTarget,
		Snapshot: catalog.Snapshot{
			SourceURL:   scalewaySourceURL,
			RetrievedOn: time.Date(2026, 11, 2, 0, 30, 0, 0, time.FixedZone("CET", 60*60)),
		},
		Source: sourceName,
	}

	want := snapshotDate(a.Snapshot)
	if want != "2026-11-01" {
		t.Fatalf("snapshotDate() = %q for a date just after midnight CET, want the previous UTC day", want)
	}

	document := decodeJSON(t, render(t, a, analysis.ReportMeta{}))

	if got := valueAt(t, document, "target", "snapshot", "retrieved"); got != want {
		t.Errorf("target.snapshot.retrieved = %v, want the UTC date %q", got, want)
	}
}

// TestReportDocumentShape pins the document's schema without a golden file: the
// schema version and kind, the metadata, the summary, the resources in the
// assessment's order with the ties and required changes the Markdown report
// shows, the blockers, and the exact key set of every object, because the
// schemas allow no key the format does not define.
func TestReportDocumentShape(t *testing.T) {
	t.Parallel()

	scaleway := testutil.ScalewayCatalog(t)
	a := assessment.Assess(newInventory(t, sourceName, awsResources()), scaleway)

	document := decodeJSON(t, render(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	t.Run("fields", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			path []any
			want any
		}{
			// encoding/json decodes every JSON number into a float64.
			// The document is the frozen version 2 one render writes.
			{name: "schema version", path: []any{"schemaVersion"}, want: float64(jsonreport.Version2)},
			{name: "kind", path: []any{"kind"}, want: "assessment"},
			{name: "inventory name", path: []any{"inventoryName"}, want: inventoryFileName},
			{name: "source", path: []any{"source"}, want: sourceName},
			{name: "target name", path: []any{"target", "name"}, want: scalewayTarget},
			{name: "snapshot source", path: []any{"target", "snapshot", "source"}, want: scalewaySourceURL},
			{
				name: "snapshot retrieval date is the date the Markdown report prints",
				path: []any{"target", "snapshot", "retrieved"},
				want: scalewayRetrievedOn,
			},
			{name: "summary direct", path: []any{"summary", "direct"}, want: float64(3)},
			{name: "summary partial", path: []any{"summary", "partial"}, want: float64(1)},
			{name: "summary none", path: []any{"summary", "none"}, want: float64(2)},
			{name: "summary total", path: []any{"summary", "total"}, want: float64(6)},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
					t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
				}
			})
		}
	})

	t.Run("object keys", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			path []any
			want []string
		}{
			{
				name: "the document",
				path: nil,
				want: []string{
					"blockers", "inventoryName", "kind", "resources", "schemaVersion", "source", "summary",
					"target", "workloads",
				},
			},
			{name: "the target", path: []any{"target"}, want: []string{"name", "snapshot"}},
			{
				name: "the snapshot",
				path: []any{"target", "snapshot"},
				want: []string{"retrieved", "source"},
			},
			{
				name: "the summary",
				path: []any{"summary"},
				want: []string{"direct", "none", "partial", "total"},
			},
			{
				name: "a direct resource",
				path: []any{"resources", 0},
				want: []string{
					"affectedBy", "bestOffering", "category", "fit", "id", "rawType", "reasons", "region",
					"relations", "requiredChanges", "ties",
				},
			},
			{
				name: "a reason that sets only code and offering",
				path: []any{"resources", 0, "reasons", 0},
				want: []string{"code", "offering", "text"},
			},
			{
				name: "a reason that sets code, offering and capability",
				path: []any{"resources", 5, "reasons", 0},
				want: []string{"capability", "code", "offering", "text"},
			},
			{
				name: "a reason that sets nothing but its code",
				path: []any{"blockers", 1, "reason"},
				want: []string{"code", "text"},
			},
			{
				name: "a reason that sets code, target and category",
				path: []any{"blockers", 0, "reason"},
				want: []string{"category", "code", "target", "text"},
			},
			{name: "a blocker", path: []any{"blockers", 0}, want: []string{"reason", "resourceId"}},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				if diff := cmp.Diff(test.want, objectKeysAt(t, document, test.path...)); diff != "" {
					t.Errorf("%v keys mismatch (-want +got):\n%s", test.path, diff)
				}
			})
		}
	})

	t.Run("resources", func(t *testing.T) {
		t.Parallel()

		// The expected content of the fixture's resources, in resource ID order,
		// as the Markdown report's report.golden shows it. ties and
		// requiredChanges are always set, to an empty slice where the resource has
		// none, because the format writes [] and never null: arrayAt above fails a
		// document that writes null for either.
		tests := []struct {
			id              string
			fit             string
			bestOffering    string
			ties            []string
			requiredChanges []string
			reasonCodes     []string
			reasonTexts     []string
		}{
			{
				id:              "bucket-example",
				fit:             "direct",
				bestOffering:    "Object Storage",
				ties:            []string{},
				requiredChanges: []string{},
				reasonCodes:     []string{"all-capabilities"},
				reasonTexts:     []string{"Object Storage offers every capability the resource uses"},
			},
			{
				id:              "db-example",
				fit:             "direct",
				bestOffering:    "Managed Database for PostgreSQL",
				ties:            []string{"Managed Database for PostgreSQL and MySQL"},
				requiredChanges: []string{},
				reasonCodes:     []string{"all-capabilities"},
				reasonTexts:     []string{"Managed Database for PostgreSQL offers every capability the resource uses"},
			},
			{
				id:              "fn-example",
				fit:             "none",
				ties:            []string{},
				requiredChanges: []string{},
				reasonCodes:     []string{"no-offering"},
				reasonTexts:     []string{"no offering in the Scaleway catalog for serverless.function"},
			},
			{
				id:              "i-0123456789abcdef0",
				fit:             "direct",
				bestOffering:    "Instances",
				ties:            []string{},
				requiredChanges: []string{},
				reasonCodes:     []string{"all-capabilities"},
				reasonTexts:     []string{"Instances offers every capability the resource uses"},
			},
			{
				id:              "misc-example",
				fit:             "none",
				ties:            []string{},
				requiredChanges: []string{},
				reasonCodes:     []string{"not-classified"},
				reasonTexts:     []string{"not classified"},
			},
			{
				id:              "partial-example",
				fit:             "partial",
				bestOffering:    "Instances",
				ties:            []string{},
				requiredChanges: []string{"node-high-availability", "snapshots"},
				reasonCodes:     []string{"missing-capability", "missing-capability"},
				reasonTexts: []string{
					"Instances does not offer node-high-availability",
					"Instances does not offer snapshots",
				},
			},
		}

		resources := arrayAt(t, document, "resources")
		if len(resources) != len(a.Verdicts) {
			t.Fatalf("the document has %d resources, the assessment has %d verdicts",
				len(resources), len(a.Verdicts))
		}

		if len(tests) != len(a.Verdicts) {
			t.Fatalf("the test lists %d resources, the assessment has %d verdicts",
				len(tests), len(a.Verdicts))
		}

		for i, test := range tests {
			t.Run(test.id, func(t *testing.T) {
				t.Parallel()

				at := []any{"resources", i}

				// The order is the assessment's verdict order.
				if got := valueAt(t, document, extend(at, "id")...); got != a.Verdicts[i].Resource.ID {
					t.Errorf("resources[%d].id = %v, want the assessment's verdict %q",
						i, got, a.Verdicts[i].Resource.ID)
				}

				if got := valueAt(t, document, extend(at, "fit")...); got != test.fit {
					t.Errorf("%q fit = %v, want %q", test.id, got, test.fit)
				}

				if got := valueAt(t, document, extend(at, "bestOffering")...); got != test.bestOffering {
					t.Errorf("%q bestOffering = %v, want %q", test.id, got, test.bestOffering)
				}

				if diff := cmp.Diff(test.ties, stringsAt(t, document, extend(at, "ties")...)); diff != "" {
					t.Errorf("%q ties mismatch (-want +got):\n%s", test.id, diff)
				}

				changes := stringsAt(t, document, extend(at, "requiredChanges")...)
				if diff := cmp.Diff(test.requiredChanges, changes); diff != "" {
					t.Errorf("%q requiredChanges mismatch (-want +got):\n%s", test.id, diff)
				}

				var codes, texts []string

				for j := range arrayAt(t, document, extend(at, "reasons")...) {
					atReason := extend(at, "reasons", j)

					code, ok := valueAt(t, document, extend(atReason, "code")...).(string)
					if !ok {
						t.Fatalf("%q reasons[%d].code is not a string", test.id, j)
					}

					text, ok := valueAt(t, document, extend(atReason, "text")...).(string)
					if !ok {
						t.Fatalf("%q reasons[%d].text is not a string", test.id, j)
					}

					codes = append(codes, code)
					texts = append(texts, text)
				}

				if diff := cmp.Diff(test.reasonCodes, codes); diff != "" {
					t.Errorf("%q reason codes mismatch (-want +got):\n%s", test.id, diff)
				}

				if diff := cmp.Diff(test.reasonTexts, texts); diff != "" {
					t.Errorf("%q reason texts mismatch (-want +got):\n%s", test.id, diff)
				}
			})
		}
	})

	t.Run("blockers", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			resourceID string
			code       string
			text       string
			target     string
			category   string
		}{
			{
				resourceID: "fn-example",
				code:       "no-offering",
				text:       "no offering in the Scaleway catalog for serverless.function",
				target:     scalewayTarget,
				category:   "serverless.function",
			},
			{resourceID: "misc-example", code: "not-classified", text: "not classified"},
		}

		blockers := arrayAt(t, document, "blockers")
		if len(blockers) != len(tests) {
			t.Fatalf("the document has %d blockers, want %d", len(blockers), len(tests))
		}

		for i, test := range tests {
			t.Run(test.resourceID, func(t *testing.T) {
				t.Parallel()

				at := []any{"blockers", i}
				if got := valueAt(t, document, extend(at, "resourceId")...); got != test.resourceID {
					t.Errorf("blockers[%d].resourceId = %v, want %q", i, got, test.resourceID)
				}

				reason := extend(at, "reason")
				if got := valueAt(t, document, extend(reason, "code")...); got != test.code {
					t.Errorf("%q blocker code = %v, want %q", test.resourceID, got, test.code)
				}

				if got := valueAt(t, document, extend(reason, "text")...); got != test.text {
					t.Errorf("%q blocker text = %v, want %q", test.resourceID, got, test.text)
				}

				// The target and the category are written only when the reason
				// sets them, which the key set above pins.
				if test.target != "" {
					if got := valueAt(t, document, extend(reason, "target")...); got != test.target {
						t.Errorf("%q blocker target = %v, want %q", test.resourceID, got, test.target)
					}
				}

				if test.category != "" {
					if got := valueAt(t, document, extend(reason, "category")...); got != test.category {
						t.Errorf("%q blocker category = %v, want %q", test.resourceID, got, test.category)
					}
				}
			})
		}
	})

	t.Run("an empty assessment keeps empty arrays", func(t *testing.T) {
		t.Parallel()

		empty := assessment.Assess(newInventory(t, sourceName, nil), scaleway)
		emptyDocument := decodeJSON(t, render(t, empty, analysis.ReportMeta{InventoryName: inventoryFileName}))

		for _, name := range []string{"resources", "blockers"} {
			array, ok := valueAt(t, emptyDocument, name).([]any)
			if !ok {
				t.Errorf("%q is not an array; an array is never null:\n%s", name, render(t, empty, analysis.ReportMeta{}))
			}

			if len(array) != 0 {
				t.Errorf("%q holds %d elements, want an empty array", name, len(array))
			}
		}

		want := map[string]any{
			"direct":  float64(0),
			"partial": float64(0),
			"none":    float64(0),
			"total":   float64(0),
		}
		if diff := cmp.Diff(want, valueAt(t, emptyDocument, "summary")); diff != "" {
			t.Errorf("the empty assessment's summary mismatch (-want +got):\n%s", diff)
		}
	})

	// The same assessment in version 3, the version a run writes when it names
	// none: without estimates the two versions write the same document but for
	// the version it declares, and that document is one the version 3 schema
	// describes (docs/adr/0018, issue #307).
	t.Run("version 3", func(t *testing.T) {
		t.Parallel()

		got := renderVersion(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}, jsonreport.Version3)
		v3 := decodeJSON(t, got)

		if diff := cmp.Diff(float64(jsonreport.Version3), valueAt(t, v3, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff(objectKeysAt(t, document), objectKeysAt(t, v3)); diff != "" {
			t.Errorf("the version 3 document's keys differ from version 2's, want only the version to differ:\n%s",
				diff)
		}

		checkDocumentAgainstSchema(t, got, schemaFileFor("assessment", jsonreport.Version3))
	})
}

// TestReportWritesEmptyValues pins the fields the format writes even when they
// hold nothing: an inventory that did not come from a file, a resource with no
// raw type and no region, a verdict without a best offering, and every array
// present and empty rather than null.
func TestReportWritesEmptyValues(t *testing.T) {
	t.Parallel()

	// The verdict holds no reasons, so the resources[0].reasons array the loop
	// below checks really is empty; the blocker still carries the reason.
	reason := mapping.Reason{Code: mapping.NotClassified}
	a := assessment.Assessment{
		Target:   scalewayTarget,
		Snapshot: testutil.ScalewaySnapshot(),
		Source:   sourceName,
		Verdicts: []assessment.Verdict{{
			Resource: inventory.Resource{
				ID:       "global-example",
				Category: taxonomy.StorageObject,
			},
			Fit: mapping.None,
		}},
		Blockers: []assessment.Blocker{{ResourceID: "global-example", Reason: reason}},
		Summary:  assessment.Summary{Total: 1, None: 1},
	}

	document := decodeJSON(t, render(t, a, analysis.ReportMeta{}))

	tests := []struct {
		name string
		path []any
		want string
	}{
		{name: "an inventory that is not a file has an empty name", path: []any{"inventoryName"}, want: ""},
		{name: "a resource without a raw type keeps the key", path: []any{"resources", 0, "rawType"}, want: ""},
		{name: "a resource without a region keeps the key", path: []any{"resources", 0, "region"}, want: ""},
		{name: "a verdict without a candidate has an empty best offering", path: []any{"resources", 0, "bestOffering"}, want: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
				t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
			}
		})
	}

	for _, name := range []string{"ties", "requiredChanges", "reasons"} {
		array, ok := valueAt(t, document, "resources", 0, name).([]any)
		if !ok {
			t.Errorf("resources[0].%s is not an array; an array is never null", name)

			continue
		}

		if len(array) != 0 {
			t.Errorf("resources[0].%s holds %d elements, want an empty array", name, len(array))
		}
	}
}

// The hostile fixture: every value the document shows carries a quote, a
// backslash, a control character, a line ending, a tab, a line separator, a
// paragraph separator, an HTML end tag, an ampersand and a byte that is not valid
// UTF-8, so a report that concatenated strings instead of JSON-encoding them
// would not be valid JSON. The domain constructors refuse several of these
// values, so the assessment is built by hand, as the Markdown reporter's escaping
// tests build theirs.
var (
	// hostileInventoryName is the inventory's base name as the run reports it.
	hostileInventoryName = "inv\"\\\n\t\x00\x1b\u2028</script>\xff.json"
	// hostileSource is the inventory's source.
	hostileSource = "aws\"\\\n\t\x00\x1b\u2028</script>\xff"
	// hostileTarget is the catalog's display name.
	hostileTarget = "Evil \"target\" \\ \t\x00\x1b\u2028</script>\xff"
	// hostileSourceURL is the catalog snapshot's source.
	hostileSourceURL = "https://example.com/a\"b\\c\nd\te\x00\x1b\u2028</script>\xff"
	// hostileID, hostileRawType and hostileRegion are the direct resource's
	// values. hostileID also carries a paragraph separator and an ampersand, the
	// characters JSON escapes besides < and >.
	hostileID      = "i-\"1\"\\x\n\t\x00\x1b\u2028\u2029</script>&x\xff"
	hostileRawType = "AWS::\"X\"\\Y\t\x00\x1b\u2028</script>\xff"
	hostileRegion  = "eu-\"west\"\\1\n\x00\x1b\u2028</script>\xff"
	// hostileOffering is the best offering's name, and hostileTie the name of the
	// other candidate the direct verdict ties with.
	hostileOffering = "Off\"er\\ing\x00\x1b\u2028</script>\xff"
	hostileTie      = "Tie\"\\\n\t\x00\x1b\u2028</script>\xff"
	// hostileCapability is the capability the partial verdict's offering lacks.
	hostileCapability = taxonomy.Capability("cap\"a\\b\n\t\x00\x1b\u2028</script>\xff")
	// hostileReasonCode is a code the domain does not know, so the reason's text
	// is the code itself.
	hostileReasonCode = mapping.ReasonCode("reason\"\\\n\t\x00\x1b\u2028</script>\xff")
	// hostileBlockedID is the blocked resource's ID, which the blocker repeats.
	hostileBlockedID = "fn\"\\\n\t\x00\x1b\u2028</script>\xff"
	// hostileWorkload is a workload name, which a report shows as a heading in
	// Markdown and as the name of a workload object in JSON.
	hostileWorkload = "ws|`x`[a](b)\"\\\n\t\x00\x1b\u2028</script>\xff"
	// hostileRelationTarget is the ID a relation points at, which a report shows
	// in a table cell in Markdown and as the target of a relation object in JSON.
	hostileRelationTarget = "db-\"rel\"\\\n\t\x00\x1b\u2028</script>\xff"
)

// hostileCategory is the category of the hostile resources: a value the
// document writes as given.
func hostileCategory() taxonomy.Category {
	return taxonomy.Category("cat\"\\\n\t\x00\x1b\u2028</script>\xff")
}

// hostileMetadata is the metadata of the hostile document.
func hostileMetadata() analysis.ReportMeta {
	return analysis.ReportMeta{InventoryName: hostileInventoryName}
}

// hostileAssessment is an assessment whose every text value is hostile: a direct
// verdict with two tied candidates, a partial verdict with a missing capability,
// and a blocked verdict with an unknown reason code and a no-offering reason
// that repeats the hostile target and category. Its blockers repeat the blocked
// resource's hostile ID, its direct resource names a hostile workload and
// relates to a hostile ID, and one workload group carries that name.
func hostileAssessment() assessment.Assessment {
	category := hostileCategory()

	noOffering := mapping.Reason{Code: mapping.NoOffering, Target: hostileTarget, Category: category}

	return assessment.Assessment{
		Target:   hostileTarget,
		Snapshot: catalog.Snapshot{SourceURL: hostileSourceURL, RetrievedOn: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)},
		Source:   hostileSource,
		Verdicts: []assessment.Verdict{
			{
				Resource: inventory.Resource{
					ID:           hostileID,
					RawType:      hostileRawType,
					Category:     category,
					Region:       hostileRegion,
					Capabilities: []taxonomy.Capability{hostileCapability},
					Workload:     hostileWorkload,
					Relations:    []inventory.Relation{{Type: inventory.DependsOn, Target: hostileRelationTarget}},
				},
				Fit:          mapping.Direct,
				BestOffering: hostileOffering,
				Candidates: []mapping.Candidate{
					{
						Offering: catalog.Offering{Name: hostileOffering, Categories: []taxonomy.Category{category}},
						Fit:      mapping.Direct,
					},
					{
						Offering: catalog.Offering{Name: hostileTie, Categories: []taxonomy.Category{category}},
						Fit:      mapping.Direct,
					},
				},
				Reasons: []mapping.Reason{{Code: mapping.AllCapabilities, Offering: hostileOffering}},
			},
			{
				Resource: inventory.Resource{
					ID:       "partial-example",
					RawType:  "AWS::EC2::Instance",
					Category: category,
				},
				Fit:          mapping.Partial,
				BestOffering: hostileOffering,
				Reasons: []mapping.Reason{{
					Code:       mapping.MissingCapability,
					Offering:   hostileOffering,
					Capability: hostileCapability,
				}},
				RequiredChanges: []taxonomy.Capability{hostileCapability},
			},
			{
				Resource: inventory.Resource{
					ID:       hostileBlockedID,
					RawType:  hostileRawType,
					Category: category,
					Region:   hostileRegion,
				},
				Fit:     mapping.None,
				Reasons: []mapping.Reason{{Code: hostileReasonCode}, noOffering},
			},
		},
		Blockers: []assessment.Blocker{
			{ResourceID: hostileBlockedID, Reason: mapping.Reason{Code: hostileReasonCode}},
			{ResourceID: hostileBlockedID, Reason: noOffering},
		},
		Summary: assessment.Summary{Total: 3, Direct: 1, Partial: 1, None: 1},
		Workloads: []assessment.WorkloadSummary{{
			Name:        hostileWorkload,
			ResourceIDs: []string{hostileID},
			Summary:     assessment.Summary{Total: 1, Direct: 1},
		}},
	}
}

// TestReportHostileValues pins that no value reaches the document unencoded: the
// output is valid JSON and valid UTF-8, and decoding it gives every value back,
// with each invalid UTF-8 byte replaced by U+FFFD as encoding/json does.
func TestReportHostileValues(t *testing.T) {
	t.Parallel()

	got := render(t, hostileAssessment(), hostileMetadata())

	testutil.Golden(t, "testdata/report-hostile.golden", got)
	checkDocument(t, got)
	checkJSONEscapes(t, got)

	document := decodeJSON(t, got)

	// want is the string the document holds before JSON encoding: the hostile
	// value as the assessment carries it, or the sentence the format builds from
	// it.
	tests := []struct {
		name string
		path []any
		want string
	}{
		{name: "inventory name", path: []any{"inventoryName"}, want: hostileInventoryName},
		{name: "source", path: []any{"source"}, want: hostileSource},
		{name: "target name", path: []any{"target", "name"}, want: hostileTarget},
		{name: "snapshot source", path: []any{"target", "snapshot", "source"}, want: hostileSourceURL},
		{name: "resource ID", path: []any{"resources", 0, "id"}, want: hostileID},
		{
			name: "relation type",
			path: []any{"resources", 0, "relations", 0, "type"},
			want: string(inventory.DependsOn),
		},
		{
			name: "relation target",
			path: []any{"resources", 0, "relations", 0, "target"},
			want: hostileRelationTarget,
		},
		{name: "workload name", path: []any{"workloads", 0, "name"}, want: hostileWorkload},
		{name: "raw type", path: []any{"resources", 0, "rawType"}, want: hostileRawType},
		{name: "region", path: []any{"resources", 0, "region"}, want: hostileRegion},
		{name: "category", path: []any{"resources", 0, "category"}, want: string(hostileCategory())},
		{name: "best offering", path: []any{"resources", 0, "bestOffering"}, want: hostileOffering},
		{name: "tie", path: []any{"resources", 0, "ties", 0}, want: hostileTie},
		{
			name: "required change",
			path: []any{"resources", 1, "requiredChanges", 0},
			want: string(hostileCapability),
		},
		{
			name: "missing capability reason text",
			path: []any{"resources", 1, "reasons", 0, "text"},
			want: hostileOffering + " does not offer " + string(hostileCapability),
		},
		{
			name: "unknown reason code",
			path: []any{"resources", 2, "reasons", 0, "code"},
			want: string(hostileReasonCode),
		},
		{
			name: "unknown reason text is the code",
			path: []any{"resources", 2, "reasons", 0, "text"},
			want: string(hostileReasonCode),
		},
		{
			name: "no-offering reason text",
			path: []any{"resources", 2, "reasons", 1, "text"},
			want: "no offering in the " + hostileTarget + " catalog for " + string(hostileCategory()),
		},
		{
			name: "no-offering reason target",
			path: []any{"resources", 2, "reasons", 1, "target"},
			want: hostileTarget,
		},
		{
			name: "no-offering reason category",
			path: []any{"resources", 2, "reasons", 1, "category"},
			want: string(hostileCategory()),
		},
		{name: "blocker resource ID", path: []any{"blockers", 0, "resourceId"}, want: hostileBlockedID},
		{
			name: "blocker reason text",
			path: []any{"blockers", 0, "reason", "text"},
			want: string(hostileReasonCode),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, ok := valueAt(t, document, test.path...).(string)
			if !ok {
				t.Fatalf("%v is not a string", test.path)
			}

			if want := strings.ToValidUTF8(test.want, "\uFFFD"); got != want {
				t.Errorf("%v = %q, want %q", test.path, got, want)
			}
		})
	}
}

// TestReportIsDeterministic pins that the same assessment always renders the
// same bytes: a document never depends on the clock, the environment or map
// iteration.
func TestReportIsDeterministic(t *testing.T) {
	t.Parallel()

	scaleway := testutil.ScalewayCatalog(t)
	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	first := render(t, assessment.Assess(newInventory(t, sourceName, awsResources()), scaleway), meta)
	second := render(t, assessment.Assess(newInventory(t, sourceName, awsResources()), scaleway), meta)

	if !bytes.Equal(first, second) {
		t.Errorf("two documents of the same assessment differ:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

// failingWriter is a writer that always fails, so a test can see that Report
// reports a write failure instead of swallowing it.
type failingWriter struct {
	err error
}

// Write returns the writer's error and writes nothing.
func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

// TestReportReturnsWriteError pins that a failing writer is reported to the
// caller, wrapped or as it came, never ignored: the driving adapter decides what
// to do with a partial document.
func TestReportReturnsWriteError(t *testing.T) {
	t.Parallel()

	writeErr := errors.New("disk is full")
	a := assessment.Assess(newInventory(t, sourceName, awsResources()), testutil.ScalewayCatalog(t))

	err := jsonreport.New(jsonreport.Version2).Report(t.Context(), failingWriter{err: writeErr}, a,
		analysis.ReportMeta{InventoryName: inventoryFileName})
	if !errors.Is(err, writeErr) {
		t.Fatalf("Report() error = %v, want an error wrapping %v", err, writeErr)
	}
}

// TestReportsCancelledContext pins that a cancelled context stops both documents
// before anything is encoded: the caller gets the cancellation, and the writer
// never sees a report the caller has stopped waiting for.
func TestReportsCancelledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	a := assessment.Assess(newInventory(t, sourceName, awsResources()), testutil.ScalewayCatalog(t))
	c := assessment.Compare(assessTargets(t, comparisonInventory(t), threeTargetKeys()))
	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	tests := []struct {
		name  string
		write func(io.Writer) error
	}{
		{
			name: "the single-target document",
			write: func(w io.Writer) error {
				return jsonreport.New(jsonreport.Version2).Report(ctx, w, a, meta)
			},
		},
		{
			name: "the comparison document",
			write: func(w io.Writer) error {
				return jsonreport.New(jsonreport.Version2).ReportComparison(ctx, w, c, meta)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer

			if err := tc.write(&out); !errors.Is(err, context.Canceled) {
				t.Fatalf("%s: error = %v, want an error wrapping context.Canceled", tc.name, err)
			}

			if out.Len() != 0 {
				t.Errorf("%s wrote %d bytes to the writer, want none:\n%s", tc.name, out.Len(), out.String())
			}
		})
	}
}

// checkJSONEscapes asserts that the document holds the escaped form of the
// characters a reader could act on and never the raw character: the golden is
// read by a browser and a log reader as well as by a JSON parser, so U+2029 and &
// must reach it as the escapes encoding/json writes.
func checkJSONEscapes(t *testing.T, out []byte) {
	t.Helper()

	for _, escaped := range []string{`\u2029`, `\u0026`} {
		if !bytes.Contains(out, []byte(escaped)) {
			t.Errorf("the document does not hold the escape %s:\n%s", escaped, out)
		}
	}

	for _, raw := range []string{"\u2029", "&"} {
		if bytes.Contains(out, []byte(raw)) {
			t.Errorf("the document holds the raw character %q:\n%s", raw, out)
		}
	}
}

// decodeJSON decodes data into the generic form encoding/json produces, which is
// how a test sees the shape of the document itself rather than of a Go struct.
func decodeJSON(tb testing.TB, data []byte) map[string]any {
	tb.Helper()

	if !json.Valid(data) {
		tb.Fatalf("the document is not valid JSON:\n%s", data)
	}

	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		tb.Fatalf("the document is not a JSON object: %v\n%s", err, data)
	}

	return document
}

// valueAt returns the value at path in document, where a string is an object key
// and an int an array index. It fails the test when the path is missing, because
// a document without a field the format promises is a failure of its own.
func valueAt(tb testing.TB, document any, path ...any) any {
	tb.Helper()

	at := "$"

	for _, step := range path {
		switch key := step.(type) {
		case string:
			object, ok := document.(map[string]any)
			if !ok {
				tb.Fatalf("%s is %T, not an object, so %q cannot be read from it", at, document, key)
			}

			value, ok := object[key]
			if !ok {
				tb.Fatalf("%s holds no %q key", at, key)
			}

			document = value
			at += "." + key
		case int:
			array, ok := document.([]any)
			if !ok {
				tb.Fatalf("%s is %T, not an array, so index %d cannot be read from it", at, document, key)
			}

			if key < 0 || key >= len(array) {
				tb.Fatalf("%s holds %d elements, so index %d cannot be read from it", at, len(array), key)
			}

			document = array[key]
			at += "[" + strconv.Itoa(key) + "]"
		default:
			tb.Fatalf("unsupported path step %T", step)
		}
	}

	return document
}

// arrayAt returns the array at path in document.
func arrayAt(tb testing.TB, document any, path ...any) []any {
	tb.Helper()

	value := valueAt(tb, document, path...)

	array, ok := value.([]any)
	if !ok {
		tb.Fatalf("%v is %T, want an array", path, value)
	}

	return array
}

// stringsAt returns the string array at path in document.
func stringsAt(tb testing.TB, document any, path ...any) []string {
	tb.Helper()

	array := arrayAt(tb, document, path...)
	out := make([]string, 0, len(array))

	for i, element := range array {
		str, ok := element.(string)
		if !ok {
			tb.Fatalf("%v[%d] is %T, want a string", path, i, element)
		}

		out = append(out, str)
	}

	return out
}

// objectKeysAt returns the keys of the object at path in document, sorted, so a
// test can assert the key set the format defines.
func objectKeysAt(tb testing.TB, document any, path ...any) []string {
	tb.Helper()

	object, ok := valueAt(tb, document, path...).(map[string]any)
	if !ok {
		tb.Fatalf("%v is not an object", path)
	}

	return slices.Sorted(maps.Keys(object))
}

// extend returns base with steps appended, so a subtest can build a path from one
// it shares without changing that one.
func extend(base []any, steps ...any) []any {
	return append(slices.Clone(base), steps...)
}

// The report fixture's target, and the snapshot its catalog says the prices were
// taken from: invented values, so a test can state each estimate exactly.
const (
	reportTarget      = "Example Cloud"
	reportSourceURL   = "https://www.example.com/pricing/"
	reportRetrievedOn = "2026-11-13"
)

// sized is a given float64, as an inventory size and a monthly cost carry it.
func sized(v float64) *float64 { return &v }

// estimateResources is the inventory the estimate tests write. It is the one
// inventory a document has to tell every estimate state apart in:
//
//   - bucket-storage is storage.object, priced by the stored GiB;
//   - cluster-small is kubernetes.managed with a fixed fee;
//   - server-small and worker-jobs are compute.vm on the smallest plan;
//   - server-huge is compute.vm larger than the largest plan;
//   - legacy-nosize is compute.vm without a size;
//   - function-orders is serverless.function, which is priced by usage;
//   - queue-jobs is messaging.queue, which no offering serves, so it is blocked,
//     and worker-jobs depends on it and is a replica of server-small, so it
//     carries relations and an "affected by" note.
//
// Three workloads are named, one of them without a source cost for all of its
// resources, and the resources without a workload are the "No workload" group.
// The monthly costs are in two currencies, so the source cost is never
// converted.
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

// assessEstimates assesses the estimate fixture with estimates on, in the
// fixture's default region unless region is given.
func assessEstimates(t *testing.T, region string) assessment.Assessment {
	t.Helper()

	return assessment.AssessWith(newInventory(t, sourceName, estimateResources()), testutil.ReportCatalog(t),
		assessment.Options{Region: region, Estimate: true})
}

// TestReportWithEstimates pins the schema version 2 document of a sized
// inventory with estimates on: the estimate basis and its total, the plan, the
// estimate and its breakdown, the relations and the "affected by" notes per
// resource, the source cost per currency and the workloads.
func TestReportWithEstimates(t *testing.T) {
	t.Parallel()

	got := render(t, assessEstimates(t, ""), analysis.ReportMeta{InventoryName: inventoryFileName})
	checkDocument(t, got)

	document := decodeJSON(t, got)

	t.Run("the document", func(t *testing.T) {
		t.Parallel()

		if diff := cmp.Diff(float64(2), valueAt(t, document, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff("assessment", valueAt(t, document, "kind")); diff != "" {
			t.Errorf("kind mismatch (-want +got):\n%s", diff)
		}

		wantKeys := []string{
			"blockers", "estimate", "inventoryName", "kind", "resources", "schemaVersion", "source",
			"sourceCost", "summary", "target", "workloads",
		}
		if diff := cmp.Diff(wantKeys, objectKeysAt(t, document)); diff != "" {
			t.Errorf("document keys mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("the estimate basis and its total", func(t *testing.T) {
		t.Parallel()

		wantKeys := []string{
			"currency", "excluded", "hoursBasis", "priceDate", "region", "regionChosen", "total",
		}
		if diff := cmp.Diff(wantKeys, objectKeysAt(t, document, "estimate")); diff != "" {
			t.Errorf("estimate keys mismatch (-want +got):\n%s", diff)
		}

		tests := []struct {
			name string
			path []any
			want any
		}{
			{name: "the region the prices are for", path: []any{"estimate", "region"}, want: "xx-par"},
			{name: "no region was chosen", path: []any{"estimate", "regionChosen"}, want: false},
			{name: "the price date", path: []any{"estimate", "priceDate"}, want: reportRetrievedOn},
			{name: "the currency", path: []any{"estimate", "currency"}, want: "EUR"},
			{name: "the hours basis", path: []any{"estimate", "hoursBasis"}, want: float64(730)},
			{name: "the total", path: []any{"estimate", "total", "amount"}, want: "2535.00"},
			{name: "how many resources were estimated", path: []any{"estimate", "total", "estimated"}, want: float64(4)},
			{name: "how many resources there are", path: []any{"estimate", "total", "resources"}, want: float64(8)},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
					t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
				}
			})
		}

		if diff := cmp.Diff([]string{"VAT", "discounts"}, stringsAt(t, document, "estimate", "excluded")); diff != "" {
			t.Errorf("estimate.excluded mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff([]string{"amount", "estimated", "resources"},
			objectKeysAt(t, document, "estimate", "total")); diff != "" {
			t.Errorf("estimate.total keys mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("a resource with a plan", func(t *testing.T) {
		t.Parallel()

		at := resourceIndex(t, document, "worker-jobs")

		wantKeys := []string{
			"affectedBy", "bestOffering", "category", "estimate", "fit", "id", "plan", "rawType", "reasons",
			"region", "relations", "requiredChanges", "ties",
		}
		if diff := cmp.Diff(wantKeys, objectKeysAt(t, document, extend(at)...)); diff != "" {
			t.Errorf("resource keys mismatch (-want +got):\n%s", diff)
		}

		plan := extend(at, "plan")
		if diff := cmp.Diff([]string{"includedStorageGiB", "memoryGiB", "name", "price", "vcpus"},
			objectKeysAt(t, document, plan...)); diff != "" {
			t.Errorf("plan keys mismatch (-want +got):\n%s", diff)
		}

		tests := []struct {
			path []any
			want any
		}{
			{path: extend(plan, "name"), want: "EX-S"},
			{path: extend(plan, "vcpus"), want: float64(1)},
			{path: extend(plan, "memoryGiB"), want: "2"},
			{path: extend(plan, "includedStorageGiB"), want: float64(20)},
			{path: extend(plan, "price"), want: "10.00"},
			{path: extend(at, "estimate", "estimated"), want: true},
			{path: extend(at, "estimate", "amount"), want: "10.00"},
			{path: extend(at, "estimate", "breakdown", "plan"), want: "10.00"},
			{path: extend(at, "estimate", "breakdown", "storage"), want: "0.00"},
			{path: extend(at, "estimate", "breakdown", "fixedFee"), want: "0.00"},
			// The resource gives no count and no hours, so the estimate says it
			// priced one instance running 730 hours (ADR 0025).
			{path: extend(at, "estimate", "countAssumed"), want: true},
			{path: extend(at, "estimate", "hoursAssumed"), want: true},
		}

		for _, test := range tests {
			if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
				t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
			}
		}

		// The relations are the inventory's, in its order, and the one blocked
		// target is the one affected note.
		wantRelations := []map[string]any{
			{"type": "depends-on", "target": "queue-jobs"},
			{"type": "replica-of", "target": "server-small"},
		}

		var relations []map[string]any

		for i := range arrayAt(t, document, extend(at, "relations")...) {
			relations = append(relations, map[string]any{
				"type":   valueAt(t, document, extend(at, "relations", i, "type")...),
				"target": valueAt(t, document, extend(at, "relations", i, "target")...),
			})
		}

		if diff := cmp.Diff(wantRelations, relations); diff != "" {
			t.Errorf("relations mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff([]string{"queue-jobs"}, stringsAt(t, document, extend(at, "affectedBy")...)); diff != "" {
			t.Errorf("affectedBy mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("a fixed fee is part of the estimate", func(t *testing.T) {
		t.Parallel()

		at := resourceIndex(t, document, "cluster-small")

		if diff := cmp.Diff([]string{"amount", "breakdown", "countAssumed", "estimated", "hoursAssumed"},
			objectKeysAt(t, document, extend(at, "estimate")...)); diff != "" {
			t.Errorf("estimate keys mismatch (-want +got), an estimated resource says what it assumed:\n%s", diff)
		}

		tests := []struct {
			path []any
			want any
		}{
			{path: extend(at, "estimate", "amount"), want: "15.00"},
			{path: extend(at, "estimate", "breakdown", "plan"), want: "10.00"},
			{path: extend(at, "estimate", "breakdown", "fixedFee"), want: "5.00"},
			{path: extend(at, "plan", "name"), want: "KN-S"},
			{path: extend(at, "estimate", "countAssumed"), want: true},
			{path: extend(at, "estimate", "hoursAssumed"), want: true},
		}

		for _, test := range tests {
			if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
				t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
			}
		}
	})

	t.Run("a resource priced by storage has no plan", func(t *testing.T) {
		t.Parallel()

		at := resourceIndex(t, document, "bucket-storage")

		if diff := cmp.Diff([]string{"amount", "breakdown", "countAssumed", "estimated", "hoursAssumed"},
			objectKeysAt(t, document, extend(at, "estimate")...)); diff != "" {
			t.Errorf("estimate keys mismatch (-want +got):\n%s", diff)
		}

		tests := []struct {
			path []any
			want any
		}{
			{path: extend(at, "estimate", "amount"), want: "2500.00"},
			{path: extend(at, "estimate", "breakdown", "plan"), want: "0.00"},
			{path: extend(at, "estimate", "breakdown", "storage"), want: "2500.00"},
			{path: extend(at, "estimate", "breakdown", "fixedFee"), want: "0.00"},
			// Object storage is priced by the GiB stored, so it assumes neither a
			// count nor a number of hours.
			{path: extend(at, "estimate", "countAssumed"), want: false},
			{path: extend(at, "estimate", "hoursAssumed"), want: false},
		}

		for _, test := range tests {
			if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
				t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
			}
		}
	})

	t.Run("a resource that is not estimated says why and has no amount", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			id     string
			reason string
		}{
			{id: "function-orders", reason: "usage-priced"},
			{id: "legacy-nosize", reason: "no-size"},
			{id: "queue-jobs", reason: "no-fit"},
			{id: "server-huge", reason: "no-plan-large-enough"},
		}

		for _, test := range tests {
			t.Run(test.id, func(t *testing.T) {
				t.Parallel()

				at := resourceIndex(t, document, test.id)

				if diff := cmp.Diff([]string{"estimated", "reason"},
					objectKeysAt(t, document, extend(at, "estimate")...)); diff != "" {
					t.Errorf("%q estimate keys mismatch (-want +got), a resource that is not estimated "+
						"has no amount and no breakdown:\n%s", test.id, diff)
				}

				if diff := cmp.Diff(false, valueAt(t, document, extend(at, "estimate", "estimated")...)); diff != "" {
					t.Errorf("%q estimate.estimated mismatch (-want +got):\n%s", test.id, diff)
				}

				if diff := cmp.Diff(test.reason, valueAt(t, document, extend(at, "estimate", "reason")...)); diff != "" {
					t.Errorf("%q estimate.reason mismatch (-want +got):\n%s", test.id, diff)
				}
			})
		}
	})

	t.Run("the plan a resource has no plan large enough for", func(t *testing.T) {
		t.Parallel()

		at := resourceIndex(t, document, "server-huge")

		tests := []struct {
			path []any
			want any
		}{
			{path: extend(at, "plan", "name"), want: "EX-L"},
			{path: extend(at, "plan", "vcpus"), want: float64(4)},
			{path: extend(at, "plan", "memoryGiB"), want: "8"},
			{path: extend(at, "plan", "price"), want: "40.00"},
		}

		for _, test := range tests {
			if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
				t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
			}
		}
	})

	t.Run("a resource without a plan keeps no plan key", func(t *testing.T) {
		t.Parallel()

		for _, id := range []string{"function-orders", "legacy-nosize", "queue-jobs"} {
			at := resourceIndex(t, document, id)

			if keys := objectKeysAt(t, document, extend(at)...); slices.Contains(keys, "plan") {
				t.Errorf("%q holds a plan key, want none: %q", id, keys)
			}
		}
	})

	t.Run("the source cost per currency", func(t *testing.T) {
		t.Parallel()

		if diff := cmp.Diff([]string{"covered", "currencies", "resources"},
			objectKeysAt(t, document, "sourceCost")); diff != "" {
			t.Errorf("sourceCost keys mismatch (-want +got):\n%s", diff)
		}

		tests := []struct {
			path []any
			want any
		}{
			{path: []any{"sourceCost", "covered"}, want: float64(5)},
			{path: []any{"sourceCost", "resources"}, want: float64(8)},
			{path: []any{"sourceCost", "currencies", 0, "currency"}, want: "EUR"},
			{path: []any{"sourceCost", "currencies", 0, "amount"}, want: "2415.00"},
			{path: []any{"sourceCost", "currencies", 0, "resources"}, want: float64(2)},
			{path: []any{"sourceCost", "currencies", 1, "currency"}, want: "USD"},
			{path: []any{"sourceCost", "currencies", 1, "amount"}, want: "1440.00"},
			{path: []any{"sourceCost", "currencies", 1, "resources"}, want: float64(3)},
		}

		for _, test := range tests {
			if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
				t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
			}
		}

		if diff := cmp.Diff([]string{"amount", "currency", "resources"},
			objectKeysAt(t, document, "sourceCost", "currencies", 0)); diff != "" {
			t.Errorf("currency cost keys mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("the workloads", func(t *testing.T) {
		t.Parallel()

		workloads := arrayAt(t, document, "workloads")
		if len(workloads) != 3 {
			t.Fatalf("the document has %d workloads, want 3", len(workloads))
		}

		wantKeys := []string{"blockers", "estimate", "name", "noWorkload", "resources", "sourceCost", "summary"}
		if diff := cmp.Diff(wantKeys, objectKeysAt(t, document, "workloads", 0)); diff != "" {
			t.Errorf("workload keys mismatch (-want +got):\n%s", diff)
		}

		tests := []struct {
			name        string
			noWorkload  bool
			resources   float64
			direct      float64
			none        float64
			amount      string
			estimated   float64
			sourceCosts []map[string]any
			blockers    []string
		}{
			{
				name:      "orders",
				direct:    3,
				none:      1,
				amount:    "10.00",
				resources: 4, estimated: 1,
				sourceCosts: []map[string]any{{"currency": "USD", "amount": "1200.00", "resources": float64(1)}},
				blockers:    []string{"queue-jobs"},
			},
			{
				name:      "shop",
				direct:    3,
				amount:    "2525.00",
				resources: 3, estimated: 3,
				sourceCosts: []map[string]any{
					{"currency": "EUR", "amount": "2415.00", "resources": float64(2)},
					{"currency": "USD", "amount": "40.00", "resources": float64(1)},
				},
				blockers: []string{},
			},
			{
				name:       "No workload",
				noWorkload: true,
				direct:     1,
				amount:     "0.00",
				resources:  1, estimated: 0,
				sourceCosts: []map[string]any{{"currency": "USD", "amount": "200.00", "resources": float64(1)}},
				blockers:    []string{},
			},
		}

		for i, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				at := []any{"workloads", i}

				if test.noWorkload {
					if diff := cmp.Diff("", valueAt(t, document, extend(at, "name")...)); diff != "" {
						t.Errorf("name mismatch (-want +got):\n%s", diff)
					}

					if diff := cmp.Diff(true, valueAt(t, document, extend(at, "noWorkload")...)); diff != "" {
						t.Errorf("noWorkload mismatch (-want +got):\n%s", diff)
					}
				} else if diff := cmp.Diff(test.name, valueAt(t, document, extend(at, "name")...)); diff != "" {
					t.Errorf("name mismatch (-want +got):\n%s", diff)
				}

				tests := []struct {
					path []any
					want any
				}{
					{path: extend(at, "resources"), want: test.resources},
					{path: extend(at, "summary", "direct"), want: test.direct},
					{path: extend(at, "summary", "none"), want: test.none},
					{path: extend(at, "estimate", "amount"), want: test.amount},
					{path: extend(at, "estimate", "estimated"), want: test.estimated},
					{path: extend(at, "estimate", "resources"), want: test.resources},
					{path: extend(at, "sourceCost", "resources"), want: test.resources},
				}

				for _, check := range tests {
					if diff := cmp.Diff(check.want, valueAt(t, document, check.path...)); diff != "" {
						t.Errorf("%v mismatch (-want +got):\n%s", check.path, diff)
					}
				}

				// A group without blockers writes [], so the collected list is
				// empty rather than nil.
				blocked := []string{}

				for j := range arrayAt(t, document, extend(at, "blockers")...) {
					id, ok := valueAt(t, document, extend(at, "blockers", j, "resourceId")...).(string)
					if !ok {
						t.Fatalf("%q blockers[%d].resourceId is not a string", test.name, j)
					}

					blocked = append(blocked, id)
				}

				if diff := cmp.Diff(test.blockers, blocked); diff != "" {
					t.Errorf("%q blockers mismatch (-want +got):\n%s", test.name, diff)
				}

				var costs []map[string]any

				for j := range arrayAt(t, document, extend(at, "sourceCost", "currencies")...) {
					cost := extend(at, "sourceCost", "currencies", j)
					costs = append(costs, map[string]any{
						"currency":  valueAt(t, document, extend(cost, "currency")...),
						"amount":    valueAt(t, document, extend(cost, "amount")...),
						"resources": valueAt(t, document, extend(cost, "resources")...),
					})
				}

				if diff := cmp.Diff(test.sourceCosts, costs); diff != "" {
					t.Errorf("%q source costs mismatch (-want +got):\n%s", test.name, diff)
				}
			})
		}
	})

	testutil.Golden(t, "testdata/report-estimates.golden", got)
}

// reportNotOfferedRegion is a region the report fixture's offerings are not sold
// in: a catalog whose snapshot names it as the region estimates are for prices
// nothing there, while every fitted resource is still offered somewhere.
const reportNotOfferedRegion = "xx-none"

// reportNotOfferedDocument renders the document of a and meta in version of an
// inventory the report fixture's catalog cannot price in region, where a region
// names no offering at all: a compute.vm resource and a storage.object one, both
// with a fit and neither estimated.
func reportNotOfferedDocument(t *testing.T, region string, version int) []byte {
	t.Helper()

	return renderVersion(t, reportNotOfferedAssessment(t, region), analysis.ReportMeta{InventoryName: inventoryFileName}, version)
}

// reportNotOfferedAssessment assesses the not-offered fixture with estimates on in
// region, where nothing is priced.
func reportNotOfferedAssessment(t *testing.T, region string) assessment.Assessment {
	t.Helper()

	snapshot := testutil.PricedSnapshot()
	snapshot.DefaultRegion = region

	inv := newInventory(t, sourceName, []inventory.Resource{
		{
			ID:       "server-small",
			RawType:  "AWS::EC2::Instance",
			Category: taxonomy.ComputeVM,
			Region:   "eu-west-1",
			Size:     &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2)},
			Workload: "shop",
		},
		{
			ID:       "bucket-storage",
			RawType:  "AWS::S3::Bucket",
			Category: taxonomy.StorageObject,
			Region:   "eu-west-1",
			Size:     &inventory.Size{StorageGiB: sized(1000)},
			Workload: "shop",
		},
	})

	return assessment.AssessWith(inv, testutil.ReportCatalogIn(t, reportTarget, snapshot),
		assessment.Options{Estimate: true})
}

// checkDocumentAgainstSchema fails the test when document does not match the
// named schema of this package, as checkGoldenAgainstSchema does for a file.
func checkDocumentAgainstSchema(t *testing.T, document []byte, file string) {
	t.Helper()

	s := readSchema(t, filepath.Join("schema", file))

	var decoded any
	if err := json.Unmarshal(document, &decoded); err != nil {
		t.Fatalf("the document is not valid JSON: %v", err)
	}

	for _, problem := range s.validate(decoded, "$") {
		t.Errorf("the document does not match schema/%s: %s", file, problem)
	}
}

// TestReportWithCachePlansAndNeverPricedResources pins what a document says
// about the two things PRD #552 adds to an estimate (ADR 0046): a plan the
// target gives no vCPU count for is written with "vcpus": 0, and a category that
// is never priced gets the reason code "not-priced", which is not
// "usage-priced". Such a resource is not counted as 0 in the total.
//
// The catalog and the amounts are invented, so a test states them exactly.
func TestReportWithCachePlansAndNeverPricedResources(t *testing.T) {
	t.Parallel()

	cat, err := catalog.New(scalewayTarget, testutil.ScalewaySnapshot(), []catalog.Offering{
		{
			Name:       "Example Cache",
			Categories: []taxonomy.Category{taxonomy.CacheRedis},
			Regions:    []string{"fr-par"},
			Plans: []catalog.Plan{
				{
					Name:           "CACHE-8",
					VCPUs:          0,
					MemoryMilliGiB: 8000,
					Prices:         []catalog.Price{{Amount: 200000, Currency: catalog.EUR}},
				},
			},
		},
		{
			Name:       "Example Load Balancer",
			Categories: []taxonomy.Category{taxonomy.NetworkLoadBalancer},
			Regions:    []string{"fr-par"},
		},
	})
	if err != nil {
		t.Fatalf("catalog.New() returned unexpected error: %v", err)
	}

	resources := []inventory.Resource{
		{
			ID:       "cache-example",
			RawType:  "AWS::ElastiCache::ReplicationGroup",
			Category: taxonomy.CacheRedis,
			Region:   "eu-west-1",
			Size:     &inventory.Size{MemoryGiB: sized(8), Count: counted(2)},
		},
		{
			ID:       "lb-example",
			RawType:  "AWS::ElasticLoadBalancingV2::LoadBalancer",
			Category: taxonomy.NetworkLoadBalancer,
			Region:   "eu-west-1",
		},
	}

	a := assessment.AssessWith(newInventory(t, sourceName, resources), cat, assessment.Options{Estimate: true})
	got := render(t, a, analysis.ReportMeta{InventoryName: inventoryFileName})

	checkDocument(t, got)

	document := decodeJSON(t, got)

	t.Run("a plan without vCPUs is written as vcpus 0", func(t *testing.T) {
		t.Parallel()

		plan := extend(resourceIndex(t, document, "cache-example"), "plan")

		tests := []struct {
			name string
			path []any
			want any
		}{
			{name: "the name", path: extend(plan, "name"), want: "CACHE-8"},
			// 0 is the document's one spelling of "the target gives no count":
			// every schema allows it and requires the key (ADR 0046).
			{name: "the vCPU count", path: extend(plan, "vcpus"), want: float64(0)},
			{name: "the memory", path: extend(plan, "memoryGiB"), want: "8"},
			{name: "the price", path: extend(plan, "price"), want: "20.00"},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
					t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
				}
			})
		}

		// The cache is priced per node: two nodes, 730 hours assumed.
		if diff := cmp.Diff("40.00", valueAt(t, document,
			extend(resourceIndex(t, document, "cache-example"), "estimate", "amount")...)); diff != "" {
			t.Errorf("cache-example estimate.amount mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("a resource that is never priced says why", func(t *testing.T) {
		t.Parallel()

		at := resourceIndex(t, document, "lb-example")

		if diff := cmp.Diff([]string{"estimated", "reason"}, objectKeysAt(t, document, extend(at, "estimate")...)); diff != "" {
			t.Errorf("lb-example estimate keys mismatch (-want +got), a resource that is not estimated "+
				"has no amount and no breakdown:\n%s", diff)
		}

		if diff := cmp.Diff("not-priced", valueAt(t, document, extend(at, "estimate", "reason")...)); diff != "" {
			t.Errorf("lb-example estimate.reason mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff(false, valueAt(t, document, extend(at, "estimate", "estimated")...)); diff != "" {
			t.Errorf("lb-example estimate.estimated mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("a resource that is never priced is not counted as 0", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			path []any
			want any
		}{
			{path: []any{"estimate", "total", "amount"}, want: "40.00"},
			{path: []any{"estimate", "total", "estimated"}, want: float64(1)},
			{path: []any{"estimate", "total", "resources"}, want: float64(2)},
		}

		for _, test := range tests {
			if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
				t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
			}
		}
	})
}

// TestReportNotOfferedReason pins the reason code of a resource whose offering is
// not offered in the estimate region (issue #243): the document says
// "not-offered", not "no-price", and says nothing else about its estimate. It
// also pins that a total which estimates nothing keeps a machine-readable count —
// estimated 0 of its resources — and stays a document of the version 2 format
// (ADR 0018), whose amount is required.
func TestReportNotOfferedReason(t *testing.T) {
	t.Parallel()

	got := reportNotOfferedDocument(t, reportNotOfferedRegion, jsonreport.Version2)
	checkDocument(t, got)

	document := decodeJSON(t, got)

	t.Run("a resource not offered in the region says so", func(t *testing.T) {
		t.Parallel()

		for _, id := range []string{"server-small", "bucket-storage"} {
			t.Run(id, func(t *testing.T) {
				t.Parallel()

				at := resourceIndex(t, document, id)

				if diff := cmp.Diff([]string{"estimated", "reason"},
					objectKeysAt(t, document, extend(at, "estimate")...)); diff != "" {
					t.Errorf("%q estimate keys mismatch (-want +got), a resource that is not estimated "+
						"has no amount and no breakdown:\n%s", id, diff)
				}

				if diff := cmp.Diff(false, valueAt(t, document, extend(at, "estimate", "estimated")...)); diff != "" {
					t.Errorf("%q estimate.estimated mismatch (-want +got):\n%s", id, diff)
				}

				if diff := cmp.Diff("not-offered", valueAt(t, document, extend(at, "estimate", "reason")...)); diff != "" {
					t.Errorf("%q estimate.reason mismatch (-want +got):\n%s", id, diff)
				}
			})
		}
	})

	t.Run("a total that estimates nothing keeps a count", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			path []any
			want any
		}{
			{name: "the report counts no estimate", path: []any{"estimate", "total", "estimated"}, want: float64(0)},
			{name: "the report counts its resources", path: []any{"estimate", "total", "resources"}, want: float64(2)},
			{name: "the workload counts no estimate", path: []any{"workloads", 0, "estimate", "estimated"}, want: float64(0)},
			{name: "the workload counts its resources", path: []any{"workloads", 0, "estimate", "resources"}, want: float64(2)},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				if diff := cmp.Diff(test.want, valueAt(t, document, test.path...)); diff != "" {
					t.Errorf("%v mismatch (-want +got):\n%s", test.path, diff)
				}
			})
		}
	})

	t.Run("the document matches the version 2 schema", func(t *testing.T) {
		t.Parallel()

		if diff := cmp.Diff(float64(2), valueAt(t, document, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		checkDocumentAgainstSchema(t, got, "assessment-v2.schema.json")
	})
}

// TestReportV3WithoutAmountWhenNothingEstimated pins the schemaVersion 3 rule for
// a total that estimated nothing (issue #307): when estimated is 0, the total
// writes no amount at all, because a key that is absent cannot be misread as a
// price of 0.00 (docs/adr/0018, docs/adr/0030). Its counts stay, so a consumer
// still learns how many resources there are and how many of them were estimated,
// and the document matches the version 3 schema.
func TestReportV3WithoutAmountWhenNothingEstimated(t *testing.T) {
	t.Parallel()

	got := reportNotOfferedDocument(t, reportNotOfferedRegion, jsonreport.Version3)
	checkDocument(t, got)

	document := decodeJSON(t, got)

	t.Run("the document is version 3", func(t *testing.T) {
		t.Parallel()

		if diff := cmp.Diff(float64(3), valueAt(t, document, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		checkDocumentAgainstSchema(t, got, "assessment-v3.schema.json")
	})

	t.Run("a total that estimated nothing writes no amount", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name      string
			path      []any
			resources float64
		}{
			{
				name:      "the report's total",
				path:      []any{"estimate", "total"},
				resources: 2,
			},
			{
				name:      "the workload's total",
				path:      []any{"workloads", 0, "estimate"},
				resources: 2,
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				if diff := cmp.Diff([]string{"estimated", "resources"}, objectKeysAt(t, document, test.path...)); diff != "" {
					t.Errorf("%s keys mismatch (-want +got), a total that estimated nothing writes no amount:\n%s",
						test.name, diff)
				}

				checks := []struct {
					step string
					want any
				}{
					{step: "estimated", want: float64(0)},
					{step: "resources", want: test.resources},
				}

				for _, check := range checks {
					if diff := cmp.Diff(check.want, valueAt(t, document, extend(test.path, check.step)...)); diff != "" {
						t.Errorf("%s.%s mismatch (-want +got):\n%s", test.name, check.step, diff)
					}
				}
			})
		}
	})

	testutil.Golden(t, "testdata/report-no-amount-v3.golden", got)
}

// TestReportV3WithEstimates pins the schemaVersion 3 document of the estimate
// fixture (issue #307): every total that estimated something keeps its amount,
// exactly as version 2 writes it, and the one workload whose estimate estimated
// nothing writes no amount. The document matches the version 3 schema, whose
// total no longer requires an amount.
func TestReportV3WithEstimates(t *testing.T) {
	t.Parallel()

	got := renderVersion(t, assessEstimates(t, ""), analysis.ReportMeta{InventoryName: inventoryFileName},
		jsonreport.Version3)
	checkDocument(t, got)

	document := decodeJSON(t, got)

	t.Run("the document is version 3", func(t *testing.T) {
		t.Parallel()

		if diff := cmp.Diff(float64(3), valueAt(t, document, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		checkDocumentAgainstSchema(t, got, "assessment-v3.schema.json")
	})

	t.Run("a total that estimated something keeps its amount", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			path []any
			want string
		}{
			{name: "the report's total", path: []any{"estimate", "total"}, want: "2535.00"},
			{name: "the shop workload's total", path: []any{"workloads", 1, "estimate"}, want: "2525.00"},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				if diff := cmp.Diff(test.want, valueAt(t, document, extend(test.path, "amount")...)); diff != "" {
					t.Errorf("%s.amount mismatch (-want +got):\n%s", test.name, diff)
				}
			})
		}
	})

	t.Run("a workload that estimated nothing writes no amount", func(t *testing.T) {
		t.Parallel()

		at := []any{"workloads", 2}

		if diff := cmp.Diff([]string{"estimated", "resources"}, objectKeysAt(t, document, extend(at, "estimate")...)); diff != "" {
			t.Errorf("the workload without an estimate keys mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff(float64(0), valueAt(t, document, extend(at, "estimate", "estimated")...)); diff != "" {
			t.Errorf("the workload's estimated mismatch (-want +got):\n%s", diff)
		}
	})

	testutil.Golden(t, "testdata/report-estimates-v3.golden", got)
}

// TestReportEstimateAssumptionFlags pins that an estimated resource says in the
// document itself what the estimate assumed: whether it priced a count the
// resource does not give as one, and whether it priced a resource that gives no
// hoursPerMonth as running 730 (ADR 0025). Both flags are always written on an
// estimated resource, false when nothing was assumed, so a consumer can read
// them without a default.
func TestReportEstimateAssumptionFlags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		size         *inventory.Size
		usage        *inventory.Usage
		countAssumed bool
		hoursAssumed bool
	}{
		{
			name:  "a count and hours the resource gives",
			size:  &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2), Count: counted(2)},
			usage: &inventory.Usage{HoursPerMonth: sized(730)},
		},
		{
			name:         "no count, so one instance is assumed",
			size:         &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2)},
			usage:        &inventory.Usage{HoursPerMonth: sized(730)},
			countAssumed: true,
		},
		{
			name:         "no hours, so 730 are assumed",
			size:         &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2), Count: counted(2)},
			hoursAssumed: true,
		},
		{
			name:         "neither a count nor hours, so both are assumed",
			size:         &inventory.Size{VCPUs: sized(1), MemoryGiB: sized(2)},
			countAssumed: true,
			hoursAssumed: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			inv := newInventory(t, sourceName, []inventory.Resource{{
				ID:       "server-small",
				RawType:  "AWS::EC2::Instance",
				Category: taxonomy.ComputeVM,
				Region:   "eu-west-1",
				Size:     test.size,
				Usage:    test.usage,
			}})

			got := render(t, assessment.AssessWith(inv, testutil.ReportCatalog(t),
				assessment.Options{Estimate: true}), analysis.ReportMeta{InventoryName: inventoryFileName})
			checkDocument(t, got)

			document := decodeJSON(t, got)
			at := resourceIndex(t, document, "server-small")

			if diff := cmp.Diff([]string{"amount", "breakdown", "countAssumed", "estimated", "hoursAssumed"},
				objectKeysAt(t, document, extend(at, "estimate")...)); diff != "" {
				t.Errorf("estimate keys mismatch (-want +got), an estimated resource writes both flags:\n%s", diff)
			}

			checks := []struct {
				path []any
				want any
			}{
				{path: extend(at, "estimate", "countAssumed"), want: test.countAssumed},
				{path: extend(at, "estimate", "hoursAssumed"), want: test.hoursAssumed},
			}

			for _, check := range checks {
				if diff := cmp.Diff(check.want, valueAt(t, document, check.path...)); diff != "" {
					t.Errorf("%v mismatch (-want +got):\n%s", check.path, diff)
				}
			}
		})
	}
}

// TestReportBillingCapHours pins that an estimate priced by plan on an offering
// that bills a plan for at most a number of hours a month says so in the
// document itself (billingCapHours, ADR 0029), and that no other estimate
// writes the key: a consumer that reads it learns of a cap and never of the
// absence of one.
func TestReportBillingCapHours(t *testing.T) {
	t.Parallel()

	got := render(t, assessment.AssessWith(newInventory(t, sourceName, estimateResources()),
		testutil.ReportCappedCatalog(t), assessment.Options{Estimate: true}),
		analysis.ReportMeta{InventoryName: inventoryFileName})
	checkDocument(t, got)

	document := decodeJSON(t, got)

	// server-small and worker-jobs are the compute.vm resources, which this
	// catalog prices by plan on its capped offering.
	for _, id := range []string{"server-small", "worker-jobs"} {
		at := extend(resourceIndex(t, document, id), "estimate")

		if diff := cmp.Diff([]string{"amount", "billingCapHours", "breakdown", "countAssumed", "estimated", "hoursAssumed"},
			objectKeysAt(t, document, at...)); diff != "" {
			t.Errorf("%q estimate keys mismatch (-want +got):\n%s", id, diff)
		}

		if diff := cmp.Diff(float64(testutil.ReportCapHours), valueAt(t, document, extend(at, "billingCapHours")...)); diff != "" {
			t.Errorf("%q billingCapHours mismatch (-want +got):\n%s", id, diff)
		}
	}

	// No other resource's estimate carries the key: bucket-storage is priced by
	// storage, cluster-small is on the fixture's uncapped Kubernetes offering,
	// and server-huge is not estimated at all.
	for _, id := range []string{"bucket-storage", "cluster-small", "server-huge"} {
		keys := objectKeysAt(t, document, extend(resourceIndex(t, document, id), "estimate")...)
		if slices.Contains(keys, "billingCapHours") {
			t.Errorf("%q estimate keys = %q, want none of them billingCapHours", id, keys)
		}
	}
}

// TestReportStorageNotIncluded pins the two optional keys that say an estimate
// leaves out storage its plan does not include (ADR 0032): storageNotIncluded on
// a resource's estimate, after billingCapHours and before breakdown, and on a
// total, after resources. Neither key is written when there is nothing to say,
// and adding them keeps schemaVersion 2, because a reader that ignores a key it
// does not know reads the document as before (ADR 0018).
//
// The assessment is hand-built: the document pins where the format writes the
// keys, and when the domain's rule fires is pinned in internal/domain/estimate.
func TestReportStorageNotIncluded(t *testing.T) {
	t.Parallel()

	got := render(t, storageNoteAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName})
	checkDocument(t, got)

	document := decodeJSON(t, got)

	if diff := cmp.Diff(float64(2), valueAt(t, document, "schemaVersion")); diff != "" {
		t.Errorf("schemaVersion mismatch (-want +got), the added keys are optional:\n%s", diff)
	}

	t.Run("the total counts the estimates that leave storage out", func(t *testing.T) {
		t.Parallel()

		want := []string{"amount", "estimated", "resources", "storageNotIncluded"}
		if diff := cmp.Diff(want, objectKeysAt(t, document, "estimate", "total")); diff != "" {
			t.Errorf("estimate.total keys mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff(float64(2), valueAt(t, document, "estimate", "total", "storageNotIncluded")); diff != "" {
			t.Errorf("estimate.total.storageNotIncluded mismatch (-want +got):\n%s", diff)
		}

		estimateObject := objectIn(t, string(got), 0, 1, "estimate")
		total := objectIn(t, estimateObject, 0, 2, "total")

		assertKeyOrder(t, total, "amount", "estimated", "resources", "storageNotIncluded")
	})

	t.Run("each estimate names the storage it leaves out", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			id   string
			want string
		}{
			{id: "server-small", want: "boot-volume"},
			{id: "db-small", want: "data-storage"},
		}

		for _, test := range tests {
			t.Run(test.id, func(t *testing.T) {
				t.Parallel()

				at := extend(resourceIndex(t, document, test.id), "estimate")

				if diff := cmp.Diff(test.want, valueAt(t, document, extend(at, "storageNotIncluded")...)); diff != "" {
					t.Errorf("%q storageNotIncluded mismatch (-want +got):\n%s", test.id, diff)
				}
			})
		}

		// The key sits where the format puts it: after the cap an estimate may
		// write and before the breakdown. The assessment's first resource is the
		// one that carries both.
		from := strings.Index(string(got), `"id": "server-small"`)
		if from < 0 {
			t.Fatalf("the document holds no server-small resource:\n%s", got)
		}

		assertKeyOrder(t, objectIn(t, string(got), from, 3, "estimate"),
			"billingCapHours", "storageNotIncluded", "breakdown")
	})

	t.Run("an estimate and a total with nothing to say write no key", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			path []any
			want []string
		}{
			{
				name: "a resource priced by storage",
				path: extend(resourceIndex(t, document, "bucket-storage"), "estimate"),
				want: []string{"amount", "breakdown", "countAssumed", "estimated", "hoursAssumed"},
			},
			{
				name: "a resource that is not estimated",
				path: extend(resourceIndex(t, document, "server-nosize"), "estimate"),
				want: []string{"estimated", "reason"},
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				if diff := cmp.Diff(test.want, objectKeysAt(t, document, test.path...)); diff != "" {
					t.Errorf("%s keys mismatch (-want +got):\n%s", test.name, diff)
				}
			})
		}
	})

	t.Run("a workload's total counts its own estimates", func(t *testing.T) {
		t.Parallel()

		// A workload's estimate is its total itself, so the key sits after
		// resources there too.
		want := []string{"amount", "estimated", "resources", "storageNotIncluded"}
		if diff := cmp.Diff(want, objectKeysAt(t, document, "workloads", 0, "estimate")); diff != "" {
			t.Errorf("the shop workload's estimate keys mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff(float64(2),
			valueAt(t, document, "workloads", 0, "estimate", "storageNotIncluded")); diff != "" {
			t.Errorf("the shop workload's storageNotIncluded mismatch (-want +got):\n%s", diff)
		}

		// The "No workload" group's estimates carry no note, so its total writes
		// no key at all.
		withoutNote := []string{"amount", "estimated", "resources"}
		if diff := cmp.Diff(withoutNote,
			objectKeysAt(t, document, "workloads", 1, "estimate")); diff != "" {
			t.Errorf("the No workload group's estimate keys mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("the document matches schema version 2", func(t *testing.T) {
		t.Parallel()

		s := readSchema(t, filepath.Join("schema", "assessment-v2.schema.json"))

		for _, problem := range s.validate(document, "$") {
			t.Errorf("the document does not match schema/assessment-v2.schema.json: %s", problem)
		}
	})
}

// objectIn returns the text of the JSON object named key at nesting level depth
// in a document this package wrote, from its opening brace to its matching one,
// searching at or after from. The document is pretty-printed with two spaces per
// level, so the depth tells the object apart from one deeper in the document that
// has the same key.
func objectIn(tb testing.TB, text string, from, depth int, key string) string {
	tb.Helper()

	marker := "\n" + strings.Repeat("  ", depth) + `"` + key + `": {`

	start := strings.Index(text[from:], marker)
	if start < 0 {
		tb.Fatalf("the document holds no %q object at depth %d", key, depth)
	}

	return objectFrom(tb, text, from+start+len(marker)-1)
}

// objectFrom returns the object that begins at the brace at from in text. The
// fixtures' string values hold no brace, so counting braces finds its end.
func objectFrom(tb testing.TB, text string, from int) string {
	tb.Helper()

	depth := 0

	for i := from; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			depth--

			if depth == 0 {
				return text[from : i+1]
			}
		}
	}

	tb.Fatalf("the object at byte %d is not closed", from)

	return ""
}

// assertKeyOrder fails unless object writes keys in the given order, each one
// after the one before it, so a test pins where the format puts a key beside its
// neighbours.
func assertKeyOrder(tb testing.TB, object string, keys ...string) {
	tb.Helper()

	previous := -1

	for _, key := range keys {
		at := strings.Index(object, `"`+key+`":`)
		if at < 0 {
			tb.Fatalf("the object holds no %q key:\n%s", key, object)
		}

		if at <= previous {
			tb.Errorf("the object writes %q out of order, want %q in this order:\n%s", key, keys, object)
		}

		previous = at
	}
}

// storageNoteAssessment is a hand-built assessment with estimates for the
// storage-note document: a server whose estimate leaves out its boot volume, a
// database whose estimate leaves out its data storage, a bucket priced by
// storage with no note, and a server with no size that is not estimated. The two
// sized resources name the workload "shop", whose total counts its own notes,
// and the bucket is in the "No workload" group. Every amount is invented.
func storageNoteAssessment() assessment.Assessment {
	const (
		serverAmount   = 100000
		databaseAmount = 200000
		bucketAmount   = 50000
		totalAmount    = 350000
		shopAmount     = 300000
	)

	server := &estimate.Estimate{
		Region:    testutil.PricedDefaultRegion,
		Estimated: true,
		Offering:  "Example Virtual Machines",
		Plan: &estimate.Plan{
			Name: "EX-S", VCPUs: 1, MemoryMilliGiB: 2000, IncludedStorageGiB: 0,
			Priced: true, Price: estimate.FromAmount(serverAmount),
		},
		Monthly:            estimate.FromAmount(serverAmount),
		Breakdown:          estimate.Breakdown{Plan: estimate.FromAmount(serverAmount)},
		CountAssumed:       true,
		HoursAssumed:       true,
		BillingCapHours:    testutil.ReportCapHours,
		StorageNotIncluded: estimate.BootVolume,
	}

	database := &estimate.Estimate{
		Region:    testutil.PricedDefaultRegion,
		Estimated: true,
		Offering:  "Example PostgreSQL",
		Plan: &estimate.Plan{
			Name: "PG-S", VCPUs: 1, MemoryMilliGiB: 2000, IncludedStorageGiB: 0,
			Priced: true, Price: estimate.FromAmount(databaseAmount),
		},
		Monthly:            estimate.FromAmount(databaseAmount),
		Breakdown:          estimate.Breakdown{Plan: estimate.FromAmount(databaseAmount)},
		CountAssumed:       true,
		HoursAssumed:       true,
		StorageNotIncluded: estimate.DataStorage,
	}

	bucket := &estimate.Estimate{
		Region:       testutil.PricedDefaultRegion,
		Estimated:    true,
		Offering:     "Example Object Storage",
		Monthly:      estimate.FromAmount(bucketAmount),
		Breakdown:    estimate.Breakdown{Storage: estimate.FromAmount(bucketAmount)},
		CountAssumed: true,
	}

	return assessment.Assessment{
		Target:         reportTarget,
		Snapshot:       testutil.PricedSnapshot(),
		Source:         sourceName,
		EstimateRegion: testutil.PricedDefaultRegion,
		Summary:        assessment.Summary{Direct: 4, Total: 4},
		Verdicts: []assessment.Verdict{
			{
				Resource: inventory.Resource{
					ID: "server-small", RawType: "AWS::EC2::Instance", Category: taxonomy.ComputeVM,
					Region: "eu-west-1", Workload: "shop",
				},
				Fit:          mapping.Direct,
				BestOffering: "Example Virtual Machines",
				Estimate:     server,
			},
			{
				Resource: inventory.Resource{
					ID: "db-small", RawType: "AWS::RDS::DBInstance", Category: taxonomy.DatabasePostgreSQL,
					Region: "eu-west-1", Workload: "shop",
				},
				Fit:          mapping.Direct,
				BestOffering: "Example PostgreSQL",
				Estimate:     database,
			},
			{
				Resource: inventory.Resource{
					ID: "bucket-storage", RawType: "AWS::S3::Bucket", Category: taxonomy.StorageObject,
					Region: "eu-west-1",
				},
				Fit:          mapping.Direct,
				BestOffering: "Example Object Storage",
				Estimate:     bucket,
			},
			{
				Resource: inventory.Resource{
					ID: "server-nosize", RawType: "AWS::EC2::Instance", Category: taxonomy.ComputeVM,
					Region: "eu-west-1",
				},
				Fit:      mapping.Direct,
				Estimate: &estimate.Estimate{Region: testutil.PricedDefaultRegion, Reason: estimate.NoSize},
			},
		},
		Workloads: []assessment.WorkloadSummary{
			{
				Name:        "shop",
				ResourceIDs: []string{"server-small", "db-small"},
				Summary:     assessment.Summary{Direct: 2, Total: 2},
				Total: &estimate.Total{
					Monthly: estimate.FromAmount(shopAmount), Estimated: 2, Resources: 2, StorageNotIncluded: 2,
				},
			},
			{
				Name:        "",
				NoWorkload:  true,
				ResourceIDs: []string{"bucket-storage", "server-nosize"},
				Summary:     assessment.Summary{Direct: 2, Total: 2},
				Total:       &estimate.Total{Monthly: estimate.FromAmount(bucketAmount), Estimated: 1, Resources: 2},
			},
		},
		Total: &estimate.Total{
			Monthly: estimate.FromAmount(totalAmount), Estimated: 3, Resources: 4, StorageNotIncluded: 2,
		},
	}
}

// counted is a given int, as an inventory count carries it.
func counted(v int) *int { return &v }

// TestReportNamesTheChosenRegion pins that a document names the region a run
// chose, at the top level, with or without estimates (PRD #190 milestone 8: the
// report header names the region per target), and names none when no region was
// chosen: the estimate basis is not in a document without estimates, so the
// top-level key is all such a document has to say about the region. It pins both
// versions this package writes, each against the schema file of its own version
// (docs/adr/0018, issue #307).
func TestReportNamesTheChosenRegion(t *testing.T) {
	t.Parallel()

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	tests := []struct {
		name string
		opts assessment.Options
		// want is the region the document must name, and "" for no region key.
		want string
	}{
		{
			name: "a chosen region without estimates",
			opts: assessment.Options{Region: testutil.ReportSecondRegion},
			want: testutil.ReportSecondRegion,
		},
		{
			name: "no chosen region without estimates",
			opts: assessment.Options{},
			want: "",
		},
		{
			name: "a chosen region with estimates",
			opts: assessment.Options{Region: testutil.ReportSecondRegion, Estimate: true},
			want: testutil.ReportSecondRegion,
		},
	}

	for _, version := range writtenSchemaVersions {
		for _, tc := range tests {
			t.Run(tc.name+" in schemaVersion "+strconv.Itoa(version), func(t *testing.T) {
				t.Parallel()

				a := assessment.AssessWith(newInventory(t, sourceName, estimateResources()), testutil.ReportCatalog(t), tc.opts)
				got := renderVersion(t, a, meta, version)
				checkDocument(t, got)

				document := decodeJSON(t, got)

				if _, ok := document["region"]; ok != (tc.want != "") {
					t.Errorf("the document holds a region key = %t, want %t: %q",
						ok, tc.want != "", objectKeysAt(t, document))
				}

				if tc.want != "" {
					if diff := cmp.Diff(tc.want, valueAt(t, document, "region")); diff != "" {
						t.Errorf("region mismatch (-want +got):\n%s", diff)
					}
				}

				// The document must stay one the schema file of its version
				// describes: a key it declares no property for fails closed objects.
				s := readSchema(t, filepath.Join("schema", schemaFileFor("assessment", version)))

				for _, problem := range s.validate(document, "$") {
					t.Errorf("the document does not match the schema: %s", problem)
				}
			})
		}
	}
}

// TestReportWithoutEstimateKeys pins that a document without estimates holds no
// estimate key at all: no basis, no total, no plan, no amount and no source cost,
// while the relations and the workloads, which are not prices, stay.
func TestReportWithoutEstimateKeys(t *testing.T) {
	t.Parallel()

	scaleway := testutil.ScalewayCatalog(t)
	got := render(t, assessment.AssessWith(newInventory(t, sourceName, awsResources()), scaleway,
		assessment.Options{}), analysis.ReportMeta{InventoryName: inventoryFileName})
	checkDocument(t, got)

	document := decodeJSON(t, got)

	if diff := cmp.Diff(float64(2), valueAt(t, document, "schemaVersion")); diff != "" {
		t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
	}

	wantKeys := []string{
		"blockers", "inventoryName", "kind", "resources", "schemaVersion", "source", "summary", "target",
		"workloads",
	}
	if diff := cmp.Diff(wantKeys, objectKeysAt(t, document)); diff != "" {
		t.Errorf("document keys mismatch (-want +got), a document without estimates holds no estimate "+
			"and no source cost:\n%s", diff)
	}

	wantResourceKeys := []string{
		"affectedBy", "bestOffering", "category", "fit", "id", "rawType", "reasons", "region", "relations",
		"requiredChanges", "ties",
	}
	if diff := cmp.Diff(wantResourceKeys, objectKeysAt(t, document, "resources", 0)); diff != "" {
		t.Errorf("resource keys mismatch (-want +got), a resource without estimates holds no plan and "+
			"no estimate:\n%s", diff)
	}

	// Nothing anywhere in the document is a price.
	for _, name := range []string{"estimate", "plan", "amount", "breakdown", "price", "sourceCost", "currency"} {
		if keys := allKeys(t, document); slices.Contains(keys, name) {
			t.Errorf("a document without estimates holds a %q key: %q", name, keys)
		}
	}

	// The workloads still report their fits and blockers.
	workload := objectKeysAt(t, document, "workloads", 0)
	if !slices.Contains(workload, "summary") || !slices.Contains(workload, "blockers") {
		t.Errorf("a workload holds no summary or no blockers: %q", workload)
	}
}

// resourceIndex returns the path of the resource with ID id, failing the test
// when the document holds no such resource.
func resourceIndex(tb testing.TB, document any, id string) []any {
	tb.Helper()

	resources := arrayAt(tb, document, "resources")

	for i := range resources {
		if got := valueAt(tb, document, "resources", i, "id"); got == id {
			return []any{"resources", i}
		}
	}

	tb.Fatalf("the document holds no resource %q", id)

	return nil
}

// allKeys returns every object key of document, once each, sorted: a test can
// assert that a key a document without estimates must not write appears nowhere.
func allKeys(tb testing.TB, document any) []string {
	tb.Helper()

	seen := make(map[string]struct{})

	var walk func(value any)

	walk = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			for key, member := range v {
				seen[key] = struct{}{}

				walk(member)
			}
		case []any:
			for _, member := range v {
				walk(member)
			}
		}
	}

	walk(document)

	return slices.Sorted(maps.Keys(seen))
}

// TestReportIsDeterministicWithEstimates pins that a document with estimates is
// byte-identical however often it is rendered, whatever order the inventory was
// given in.
func TestReportIsDeterministicWithEstimates(t *testing.T) {
	t.Parallel()

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	first := render(t, assessEstimates(t, ""), meta)
	second := render(t, assessEstimates(t, ""), meta)
	if !bytes.Equal(first, second) {
		t.Errorf("two documents of the same assessment differ:\nfirst:\n%s\nsecond:\n%s", first, second)
	}

	shuffled := estimateResources()
	slices.Reverse(shuffled)

	reordered := render(t, assessment.AssessWith(newInventory(t, sourceName, shuffled), testutil.ReportCatalog(t),
		assessment.Options{Estimate: true}), meta)
	if !bytes.Equal(first, reordered) {
		t.Errorf("the document depends on the order resources were given in:\nfirst:\n%s\nreordered:\n%s",
			first, reordered)
	}
}

// billedCountAssessment is an assessment with three estimates that pin the two
// optional keys ADR 0055 adds: one priced at a billed node count, one priced at a
// billed size, and one with no billing rule at all.
func billedCountAssessment() assessment.Assessment {
	cache := &estimate.Estimate{
		Region:    testutil.PricedDefaultRegion,
		Estimated: true,
		Offering:  "Example Cache",
		Plan: &estimate.Plan{
			Name: "CACHE-8", MemoryMilliGiB: 8000, Priced: true, Price: estimate.FromAmount(100000),
		},
		Monthly:      estimate.FromAmount(200000),
		Breakdown:    estimate.Breakdown{Plan: estimate.FromAmount(200000)},
		HoursAssumed: true,
		BilledCount:  2,
		NodeCount:    catalog.NodeCount{Min: 2, Max: 2},
	}

	share := &estimate.Estimate{
		Region:           testutil.PricedDefaultRegion,
		Estimated:        true,
		Offering:         "Example File Storage",
		Monthly:          estimate.FromAmount(250000),
		Breakdown:        estimate.Breakdown{Storage: estimate.FromAmount(250000)},
		BilledStorageGiB: 250,
	}

	plain := &estimate.Estimate{
		Region:    testutil.PricedDefaultRegion,
		Estimated: true,
		Offering:  "Example Cache",
		Plan: &estimate.Plan{
			Name: "CACHE-8", MemoryMilliGiB: 8000, Priced: true, Price: estimate.FromAmount(100000),
		},
		Monthly:      estimate.FromAmount(100000),
		Breakdown:    estimate.Breakdown{Plan: estimate.FromAmount(100000)},
		HoursAssumed: true,
	}

	return assessment.Assessment{
		Target:         reportTarget,
		Snapshot:       testutil.PricedSnapshot(),
		Source:         sourceName,
		EstimateRegion: testutil.PricedDefaultRegion,
		Summary:        assessment.Summary{Direct: 3, Total: 3},
		Verdicts: []assessment.Verdict{
			{
				Resource: inventory.Resource{
					ID: "cache-example", RawType: "AWS::ElastiCache::ReplicationGroup",
					Category: taxonomy.CacheRedis, Region: "eu-west-1",
					Size: &inventory.Size{MemoryGiB: sized(8), Count: counted(1)},
				},
				Fit:          mapping.Direct,
				BestOffering: "Example Cache",
				Estimate:     cache,
			},
			{
				Resource: inventory.Resource{
					ID: "share-example", RawType: "AWS::EFS::FileSystem",
					Category: taxonomy.StorageFile, Region: "eu-west-1",
					Size: &inventory.Size{StorageGiB: sized(50)},
				},
				Fit:          mapping.Direct,
				BestOffering: "Example File Storage",
				Estimate:     share,
			},
			{
				Resource: inventory.Resource{
					ID: "plain-example", RawType: "AWS::ElastiCache::ReplicationGroup",
					Category: taxonomy.CacheRedis, Region: "eu-west-1",
					Size: &inventory.Size{MemoryGiB: sized(8), Count: counted(1)},
				},
				Fit:          mapping.Direct,
				BestOffering: "Example Cache",
				Estimate:     plain,
			},
		},
		Total: &estimate.Total{Monthly: estimate.FromAmount(550000), Estimated: 3, Resources: 3},
	}
}

// TestReportBilledCount pins the two optional keys schemaVersion 3 adds for an
// estimate the target bills at a different node count or size than the resource
// has (ADR 0055): billedCount and billedStorageGiB. Each is written only when the
// estimate set it, and version 2, which predates them, writes neither, so a
// consumer of an old document reads what it always did (ADR 0018).
func TestReportBilledCount(t *testing.T) {
	t.Parallel()

	t.Run("version 3 writes the billed count and the billed size", func(t *testing.T) {
		t.Parallel()

		got := renderVersion(t, billedCountAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName},
			jsonreport.Version3)
		checkDocument(t, got)

		// The version 3 schema declares the keys and allows no other, so this
		// also pins that a reader of the document finds them there.
		checkDocumentAgainstSchema(t, got, "assessment-v3.schema.json")

		document := decodeJSON(t, got)

		if diff := cmp.Diff(float64(3), valueAt(t, document, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		tests := []struct {
			id   string
			key  string
			want float64
		}{
			{id: "cache-example", key: "billedCount", want: 2},
			{id: "share-example", key: "billedStorageGiB", want: 250},
		}

		for _, test := range tests {
			t.Run(test.id, func(t *testing.T) {
				t.Parallel()

				at := extend(resourceIndex(t, document, test.id), "estimate")

				if diff := cmp.Diff(test.want, valueAt(t, document, extend(at, test.key)...)); diff != "" {
					t.Errorf("%q %s mismatch (-want +got):\n%s", test.id, test.key, diff)
				}
			})
		}

		// Each estimate writes its own key and not the other one.
		cacheKeys := objectKeysAt(t, document, extend(resourceIndex(t, document, "cache-example"), "estimate")...)
		if !slices.Contains(cacheKeys, "billedCount") || slices.Contains(cacheKeys, "billedStorageGiB") {
			t.Errorf("the cache estimate keys = %q, want billedCount and no billedStorageGiB", cacheKeys)
		}

		shareKeys := objectKeysAt(t, document, extend(resourceIndex(t, document, "share-example"), "estimate")...)
		if !slices.Contains(shareKeys, "billedStorageGiB") || slices.Contains(shareKeys, "billedCount") {
			t.Errorf("the share estimate keys = %q, want billedStorageGiB and no billedCount", shareKeys)
		}
	})

	t.Run("no billing rule writes no key", func(t *testing.T) {
		t.Parallel()

		got := renderVersion(t, billedCountAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName},
			jsonreport.Version3)
		checkDocument(t, got)

		document := decodeJSON(t, got)

		keys := objectKeysAt(t, document, extend(resourceIndex(t, document, "plain-example"), "estimate")...)

		for _, key := range []string{"billedCount", "billedStorageGiB"} {
			if slices.Contains(keys, key) {
				t.Errorf("the plain estimate keys = %q, want none of them %s", keys, key)
			}
		}
	})

	t.Run("version 2 writes neither key", func(t *testing.T) {
		t.Parallel()

		got := render(t, billedCountAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName})
		checkDocument(t, got)
		checkDocumentAgainstSchema(t, got, "assessment-v2.schema.json")

		document := decodeJSON(t, got)

		if diff := cmp.Diff(float64(2), valueAt(t, document, "schemaVersion")); diff != "" {
			t.Errorf("schemaVersion mismatch (-want +got):\n%s", diff)
		}

		for _, id := range []string{"cache-example", "share-example"} {
			keys := objectKeysAt(t, document, extend(resourceIndex(t, document, id), "estimate")...)

			for _, key := range []string{"billedCount", "billedStorageGiB"} {
				if slices.Contains(keys, key) {
					t.Errorf("%q estimate keys = %q, want none of them %s: version 2 predates the key", id, keys, key)
				}
			}
		}
	})
}

// planMinimumAssessment is an assessment with three resources: one whose
// chosen plan the target sells with no fewer than 80 GiB of storage, one whose
// plan states no minimum, and one no plan is large enough for, whose largest
// plan the target sells with no fewer than 250 GiB (issue #870, ADR 0055).
func planMinimumAssessment() assessment.Assessment {
	database := &estimate.Estimate{
		Region:    testutil.PricedDefaultRegion,
		Estimated: true,
		Plan: &estimate.Plan{
			Name:              "DB-M",
			VCPUs:             2,
			MemoryMilliGiB:    4000,
			MinimumStorageGiB: 80,
			Priced:            true,
			Price:             estimate.FromAmount(200000),
		},
		Monthly:          estimate.FromAmount(260000),
		Breakdown:        estimate.Breakdown{Plan: estimate.FromAmount(200000), Storage: estimate.FromAmount(60000)},
		CountAssumed:     true,
		HoursAssumed:     true,
		BilledStorageGiB: 80,
	}

	plain := &estimate.Estimate{
		Region:    testutil.PricedDefaultRegion,
		Estimated: true,
		Plan: &estimate.Plan{
			Name: "DB-S", VCPUs: 2, MemoryMilliGiB: 4000, Priced: true, Price: estimate.FromAmount(200000),
		},
		Monthly:      estimate.FromAmount(200000),
		Breakdown:    estimate.Breakdown{Plan: estimate.FromAmount(200000)},
		CountAssumed: true,
		HoursAssumed: true,
	}

	// No plan is large enough: the estimate names no chosen plan but the largest
	// one, which is the plan the document writes and takes the minimum from.
	largest := &estimate.Estimate{
		Region: testutil.PricedDefaultRegion,
		Reason: estimate.NoPlanLargeEnough,
		Largest: &estimate.Plan{
			Name:              "DB-XL",
			VCPUs:             8,
			MemoryMilliGiB:    32000,
			MinimumStorageGiB: 250,
			Priced:            true,
			Price:             estimate.FromAmount(800000),
		},
	}

	return assessment.Assessment{
		Target:         reportTarget,
		Snapshot:       testutil.PricedSnapshot(),
		Source:         sourceName,
		EstimateRegion: testutil.PricedDefaultRegion,
		Summary:        assessment.Summary{Direct: 3, Total: 3},
		Verdicts: []assessment.Verdict{
			{
				Resource: inventory.Resource{
					ID: "db-minimum", RawType: "AWS::RDS::DBInstance",
					Category: taxonomy.DatabasePostgreSQL, Region: "eu-west-1",
					Size: &inventory.Size{VCPUs: sized(2), MemoryGiB: sized(4), StorageGiB: sized(5)},
				},
				Fit:          mapping.Direct,
				BestOffering: "Example PostgreSQL",
				Estimate:     database,
			},
			{
				Resource: inventory.Resource{
					ID: "db-plain", RawType: "AWS::RDS::DBInstance",
					Category: taxonomy.DatabasePostgreSQL, Region: "eu-west-1",
					Size: &inventory.Size{VCPUs: sized(2), MemoryGiB: sized(4)},
				},
				Fit:          mapping.Direct,
				BestOffering: "Example PostgreSQL",
				Estimate:     plain,
			},
			{
				Resource: inventory.Resource{
					ID: "db-largest", RawType: "AWS::RDS::DBInstance",
					Category: taxonomy.DatabasePostgreSQL, Region: "eu-west-1",
					Size: &inventory.Size{VCPUs: sized(8), MemoryGiB: sized(32), StorageGiB: sized(400)},
				},
				Fit:          mapping.Direct,
				BestOffering: "Example PostgreSQL",
				Estimate:     largest,
			},
		},
		Total: &estimate.Total{Monthly: estimate.FromAmount(460000), Estimated: 2, Resources: 3},
	}
}

// TestReportPlanMinimumStorageGiB pins the minimum the target sells a plan with
// in the report's plan object (issue #870, ADR 0055): schemaVersion 3 writes
// minimumStorageGiB, an integer, when the plan states one and no key at all when
// it does not, and version 2, which predates the key, never writes it. The
// version 3 schema allows no other key in the plan object, so its acceptance of
// the document pins that the key is declared there.
func TestReportPlanMinimumStorageGiB(t *testing.T) {
	t.Parallel()

	t.Run("version 3 writes the plan's minimum", func(t *testing.T) {
		t.Parallel()

		got := renderVersion(t, planMinimumAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName},
			jsonreport.Version3)
		checkDocument(t, got)
		checkDocumentAgainstSchema(t, got, "assessment-v3.schema.json")

		document := decodeJSON(t, got)

		wantKeys := []string{
			"includedStorageGiB", "memoryGiB", "minimumStorageGiB", "name", "price", "vcpus",
		}
		if diff := cmp.Diff(wantKeys, objectKeysAt(t, document, extend(resourceIndex(t, document, "db-minimum"),
			"plan")...)); diff != "" {
			t.Errorf("the plan object's keys mismatch (-want +got):\n%s", diff)
		}

		if diff := cmp.Diff(float64(80), valueAt(t, document,
			extend(resourceIndex(t, document, "db-minimum"), "plan", "minimumStorageGiB")...)); diff != "" {
			t.Errorf("plan.minimumStorageGiB mismatch (-want +got):\n%s", diff)
		}

		// The document names the largest plan when no plan is large enough: the
		// minimum is that plan's, so reading the chosen plan here would write
		// nothing at all.
		if diff := cmp.Diff(float64(250), valueAt(t, document,
			extend(resourceIndex(t, document, "db-largest"), "plan", "minimumStorageGiB")...)); diff != "" {
			t.Errorf("the largest plan's minimumStorageGiB mismatch (-want +got):\n%s", diff)
		}

		t.Run("a plan without a minimum writes no key", func(t *testing.T) {
			t.Parallel()

			keys := objectKeysAt(t, document, extend(resourceIndex(t, document, "db-plain"), "plan")...)
			if slices.Contains(keys, "minimumStorageGiB") {
				t.Errorf("the plain plan's keys = %q, want no minimumStorageGiB: the plan states no minimum", keys)
			}
		})

		testutil.Golden(t, "testdata/report-plan-minimum-v3.golden", got)
	})

	t.Run("version 2 writes no minimum", func(t *testing.T) {
		t.Parallel()

		got := render(t, planMinimumAssessment(), analysis.ReportMeta{InventoryName: inventoryFileName})
		checkDocument(t, got)
		checkDocumentAgainstSchema(t, got, "assessment-v2.schema.json")

		document := decodeJSON(t, got)

		for _, id := range []string{"db-minimum", "db-plain", "db-largest"} {
			keys := objectKeysAt(t, document, extend(resourceIndex(t, document, id), "plan")...)
			if slices.Contains(keys, "minimumStorageGiB") {
				t.Errorf("%q plan keys = %q, want no minimumStorageGiB: version 2 predates the key", id, keys)
			}
		}
	})
}

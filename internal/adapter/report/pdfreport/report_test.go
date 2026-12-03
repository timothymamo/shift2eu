package pdfreport_test

// The single-target report: the ten golden files, the sections each variant
// shows and does not show, the text extracted from each page, the page header
// and footer, and the header row a table repeats when it breaks.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// analysisSections is the order of the sections every single-target report
// shows: the Markdown report's sections, then the detail sections the PDF adds
// (PRD, Single-target report). A report of an assessment with workloads adds the
// Workloads section, and one with estimates the Cost estimate section.
func analysisSections() []string {
	return []string{
		"Summary",
		"Resources",
		"Required changes",
		"Blockers",
		"Resource details",
		"How this report is worked out",
		"About this report",
	}
}

// estimateSections is analysisSections with the Workloads and Cost estimate
// sections, in the order the PRD puts them.
func estimateSections() []string {
	return []string{
		"Summary",
		"Resources",
		"Required changes",
		"Blockers",
		"Workloads",
		"Cost estimate",
		"Resource details",
		"How this report is worked out",
		"About this report",
	}
}

// workloadSections is analysisSections with the Workloads section and without the
// Cost estimate section, for an assessment with workloads but no estimates.
func workloadSections() []string {
	return []string{
		"Summary",
		"Resources",
		"Required changes",
		"Blockers",
		"Workloads",
		"Resource details",
		"How this report is worked out",
		"About this report",
	}
}

// TestReport pins the whole single-target PDF against its golden file and checks
// the structural invariants, the page header and footer and the title block of
// every variant: with estimates and without, with a region chosen, with
// workloads, and with an empty inventory.
func TestReport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		a        assessment.Assessment
		meta     analysis.ReportMeta
		golden   string
		sections []string
	}{
		{
			name:     "estimates on",
			a:        estimateAssessment(t, "", true),
			meta:     analysis.ReportMeta{InventoryName: inventoryFileName},
			golden:   "testdata/report-estimates.golden.pdf",
			sections: estimateSections(),
		},
		{
			name:     "estimates off",
			a:        estimateAssessment(t, "", false),
			meta:     analysis.ReportMeta{InventoryName: inventoryFileName},
			golden:   "testdata/report-no-estimates.golden.pdf",
			sections: workloadSections(),
		},
		{
			name:     "region chosen with --region",
			a:        estimateAssessment(t, testutil.ReportSecondRegion, true),
			meta:     analysis.ReportMeta{InventoryName: inventoryFileName},
			golden:   "testdata/report-region.golden.pdf",
			sections: estimateSections(),
		},
		{
			name:     "with workloads",
			a:        assessment.Assess(newInventory(t, sourceName, workloadResources()), testutil.ReportCatalog(t)),
			meta:     analysis.ReportMeta{InventoryName: inventoryFileName},
			golden:   "testdata/report-workloads.golden.pdf",
			sections: workloadSections(),
		},
		{
			name:     "empty inventory",
			a:        assessment.AssessWith(newInventory(t, sourceName, nil), testutil.ReportCatalog(t), assessment.Options{Estimate: true}),
			meta:     analysis.ReportMeta{InventoryName: inventoryFileName},
			golden:   "testdata/report-empty.golden.pdf",
			sections: analysisSections(),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			out := renderReport(t, test.a, test.meta)
			testutil.Golden(t, test.golden, out)

			file := checkPDFStructure(t, out)
			assertTitleBlock(t, file, test.a.Target)
			assertPageFurniture(t, file, test.a.Target)
			assertOrder(t, file, test.sections...)

			if test.meta.InventoryName != "" {
				assertShown(t, file, "Inventory file:", test.meta.InventoryName)
			} else {
				assertNotShown(t, file, "Inventory file:")
			}

			assertShown(t, file, "Source:", test.a.Source, "Catalog:", test.a.Snapshot.SourceURL, reportRetrievedOn)
		})
	}
}

// TestReportText checks the text extracted from the single-target report with
// estimates on: every resource's ID, fit and best offering, every candidate with
// its fit and missing capabilities, the blockers, the required changes, each
// estimate's breakdown, How this report is worked out, and About this report
// with the version line and the snapshot's source URL and retrieval date.
func TestReportText(t *testing.T) {
	t.Parallel()

	a := estimateAssessment(t, "", true)
	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	assertAssessmentShown(t, file, a, true)

	// The Cost estimate section gives the total, in the Markdown report's words.
	if a.Total == nil {
		t.Fatalf("the assessment with estimates on holds no total")
	}

	assertShown(t, file, euros(a.Total.Monthly))

	// Every candidate's fit and missing capabilities, and the resource's
	// required changes, are shown in Resource details, which lists the resources
	// of a partial or a none fit alone: a direct resource moves as it is and its
	// row of the resources table is all the report gives it (PRD #584 milestone 3,
	// 6).
	for _, v := range a.Verdicts {
		if v.Fit == mapping.Direct {
			continue
		}

		for _, candidate := range v.Candidates {
			assertShown(t, file, candidate.Offering.Name)
		}

		for _, change := range v.ChangesToList() {
			assertShown(t, file, string(change))
		}
	}

	// How this report is worked out explains the fits, the best offering and its
	// ties, required changes, blockers, workloads, estimates and the escapes, and
	// says that there is no readiness score.
	how := sectionText(t, file, "How this report is worked out", "About this report")
	for _, want := range []string{"direct", "partial", "tie", "required change", "blocker", "workload", "730", "Courier", "readiness score"} {
		if !strings.Contains(strings.ToLower(how), strings.ToLower(want)) {
			t.Errorf("How this report is worked out does not explain %q; the section is:\n%s", want, how)
		}
	}

	// About this report names the build and what produced the report: the version
	// line, the snapshot's source URL and retrieval date, the options and the
	// inventory.
	about := sectionText(t, file, "About this report", "")
	for _, want := range []string{
		versionLine,
		a.Snapshot.SourceURL,
		reportRetrievedOn,
		inventoryFileName,
		a.Source,
		a.Target,
		a.EstimateRegion,
		"Estimates: on",
	} {
		if !strings.Contains(about, squash(want)) {
			t.Errorf("About this report does not name %q; the section is:\n%s", want, about)
		}
	}
}

// assertAssessmentShown checks that the document shows every resource's ID and
// fit in the resources table, and, for a resource of a partial or a none fit, its
// best offering, its candidates with their missing capabilities, its blockers and
// its estimate in Resource details. Resource details lists only those resources,
// so a direct resource's best offering is its table cell, in a column narrow
// enough to wrap it (PRD #584 milestone 3, 6).
func assertAssessmentShown(tb testing.TB, file *testPDF, a assessment.Assessment, estimated bool) {
	tb.Helper()

	for _, verdict := range a.Verdicts {
		assertShown(tb, file, verdict.Resource.ID, fitWord(verdict.Fit))

		if verdict.Fit == mapping.Direct {
			continue
		}

		if verdict.BestOffering != "" {
			assertShown(tb, file, verdict.BestOffering)
		}

		for _, candidate := range verdict.Candidates {
			assertShown(tb, file, candidate.Offering.Name)

			for _, capability := range candidate.Missing {
				assertShown(tb, file, string(capability))
			}
		}

		for _, blocker := range verdict.Reasons {
			assertShown(tb, file, blocker.String())
		}

		if estimated {
			assertEstimateShown(tb, file, verdict.Estimate)
		}
	}

	for _, blocker := range a.Blockers {
		assertShown(tb, file, blocker.Reason.String())
	}
}

// fitWord returns the word a fit badge carries: the fit, capitalised, as the
// report draws it in a table's Fit cell, a summary tile and a workload card.
func fitWord(fit mapping.Fit) string {
	if fit == "" {
		return ""
	}

	return strings.ToUpper(string(fit)[:1]) + string(fit)[1:]
}

// assertEstimateShown checks that the document shows one estimate's breakdown:
// the plan or the largest plan, the parts and the monthly total, the assumed
// count and hours, or "not estimated" and the reason in plain words.
func assertEstimateShown(tb testing.TB, file *testPDF, e *estimate.Estimate) {
	tb.Helper()

	if e == nil {
		tb.Errorf("a verdict with estimates on holds no estimate")

		return
	}

	if !e.Estimated {
		assertShown(tb, file, "not estimated", plainReason(e))

		if e.Largest != nil {
			assertShown(tb, file, e.Largest.Name)
		}

		return
	}

	assertShown(tb, file, euros(e.Monthly))

	if e.Plan != nil {
		assertShown(tb, file, e.Plan.Name)
	}

	for _, part := range []estimate.Money{e.Breakdown.Plan, e.Breakdown.Storage, e.Breakdown.FixedFee} {
		if part.IsZero() {
			continue
		}

		assertShown(tb, file, euros(part))
	}

	if e.CountAssumed || e.HoursAssumed {
		assertShown(tb, file, "assumed")
	}
}

// plainReason is why an estimate was not made, in the plain words the Markdown
// report uses (internal/adapter/report/markdown/estimate.go), which the PDF
// follows.
func plainReason(e *estimate.Estimate) string {
	switch e.Reason {
	case estimate.NoFit:
		return "no fit"
	case estimate.UsagePriced:
		return "usage-priced"
	case estimate.NeverPriced:
		return "not priced"
	case estimate.NoSize:
		return "size unknown"
	case estimate.NoPlan:
		return "no plan"
	case estimate.NoPlanLargeEnough:
		return "no plan large enough"
	case estimate.NotOffered:
		return "not offered in " + e.Region
	case estimate.NoPrice:
		return "no price in " + e.Region
	case estimate.NoStoragePrice:
		return "no storage price in " + e.Region
	default:
		return string(e.Reason)
	}
}

// euros renders an amount as the Markdown report words it, which the PDF
// follows: the euro sign and a comma between each group of three digits, so
// 2500.00 is €2,500.00.
func euros(m estimate.Money) string {
	return "\u20ac" + thousands(m.String())
}

// thousands puts a comma between each group of three digits of a plain decimal,
// as estimate.Money.String writes it.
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
		b.WriteByte('.')
		b.WriteString(fraction)
	}

	return b.String()
}

// TestReportWithoutEstimates checks the --no-estimate variant: no plan, no
// amount, no Cost estimate section and no breakdown, and the sentence that
// estimates were off.
func TestReportWithoutEstimates(t *testing.T) {
	t.Parallel()

	withEstimates := estimateAssessment(t, "", true)
	without := estimateAssessment(t, "", false)

	file := checkPDFStructure(t, renderReport(t, without, analysis.ReportMeta{InventoryName: inventoryFileName}))

	assertOrder(t, file, workloadSections()...)
	assertNotShown(t, file, "Cost estimate")
	assertNotShown(t, file, "not estimated")
	assertNotShown(t, file, "no plan large enough")
	assertNotShown(t, file, "usage-priced")
	assertNotShown(t, file, "assumed")
	assertNotShown(t, file, "\u20ac")

	for _, verdict := range withEstimates.Verdicts {
		e := verdict.Estimate
		if e == nil {
			continue
		}

		assertNotShown(t, file, thousands(e.Monthly.String()))

		if e.Plan != nil {
			assertNotShown(t, file, e.Plan.Name)
		}

		if e.Largest != nil {
			assertNotShown(t, file, e.Largest.Name)
		}
	}

	// The report says estimates were off, in one sentence, in How this report is
	// worked out.
	how := strings.ToLower(sectionText(t, file, "How this report is worked out", "About this report"))
	if !strings.Contains(how, "estimates were off") && !strings.Contains(how, "estimates are off") {
		t.Errorf("How this report is worked out does not say that estimates were off; the section is:\n%s", how)
	}

	about := sectionText(t, file, "About this report", "")
	if !strings.Contains(about, squash("Estimates: off")) {
		t.Errorf("About this report does not say that estimates were off; the section is:\n%s", about)
	}
}

// TestReportRegion checks the --region variant: the region line says "chosen
// with --region" and names the region, and About this report names it too.
func TestReportRegion(t *testing.T) {
	t.Parallel()

	a := estimateAssessment(t, testutil.ReportSecondRegion, true)
	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	assertShown(t, file, "chosen with --region", testutil.ReportSecondRegion)

	about := sectionText(t, file, "About this report", "")
	if !strings.Contains(about, testutil.ReportSecondRegion) {
		t.Errorf("About this report does not name the region chosen with --region (%q); the section is:\n%s",
			testutil.ReportSecondRegion, about)
	}
}

// TestReportVersionLineComesFromTheConstructor checks that the version line in
// every footer and in About this report is the line New took, never a constant of
// the writer and never a build stamp.
func TestReportVersionLineComesFromTheConstructor(t *testing.T) {
	t.Parallel()

	a := estimateAssessment(t, "", false)

	for _, line := range []string{versionLine, otherVersionLine} {
		out := renderReportWithVersion(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}, line)
		file := checkPDFStructure(t, out)

		if len(file.pages) == 0 {
			t.Fatalf("the PDF has no pages")
		}

		for page := range file.pages {
			text := squash(file.pageText(page))
			if !strings.Contains(text, squash(line)) {
				t.Errorf("page %d's footer does not carry the version line %q the constructor took; its text is:\n%s",
					page+1, line, text)
			}

			if strings.Contains(text, squash(otherVersionLine)) && line == versionLine {
				t.Errorf("page %d shows the other version line; its text is:\n%s", page+1, text)
			}
		}

		about := sectionText(t, file, "About this report", "")
		if !strings.Contains(about, squash(line)) {
			t.Errorf("About this report does not carry the version line %q; the section is:\n%s", line, about)
		}
	}
}

// TestReportLong pins the long report: a table longer than a page breaks inside
// itself and repeats its header row on every page it continues on.
func TestReportLong(t *testing.T) {
	t.Parallel()

	a := assessment.Assess(newInventory(t, sourceName, longResources()), testutil.ReportCatalog(t))
	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	out := renderReport(t, a, meta)
	testutil.Golden(t, "testdata/report-long.golden.pdf", out)

	file := checkPDFStructure(t, out)
	assertTitleBlock(t, file, a.Target)
	assertPageFurniture(t, file, a.Target)
	assertOrder(t, file, analysisSections()...)

	if len(file.pages) < 2 {
		t.Fatalf("the long report has %d page(s), so it does not break inside its resources table", len(file.pages))
	}

	assertTableHeaderRepeats(t, file, "Resources", "Required changes", []string{"ID", "Category", "Best offering"})

	// Every resource of the long inventory is drawn, the first and the last too.
	assertShown(t, file, a.Verdicts[0].Resource.ID, a.Verdicts[len(a.Verdicts)-1].Resource.ID)
}

// The three values of TestReportTallestHeader, each textMaxLen bytes of a
// character whose escaped form is widest for the bytes it takes: Ж escapes to six
// characters, 😀 to ten, a backslash to two. The header that names the target and
// the title band escape each character of the name in turn, so the header takes
// more of the page than any other value the domain admits.
var (
	tallestTarget  = strings.Repeat("Ж", textMaxLen/2)
	tallestID      = strings.Repeat("😀", textMaxLen/4)
	tallestRawType = strings.Repeat(`\`, textMaxLen)
)

// TestReportTallestHeader pins the report against the tallest page header the
// domain admits: a target name, a resource ID and a raw type each of textMaxLen
// bytes of the widest escape, so the page header is sixty lines and the body under
// it is 130 pt tall. The Resource details ID heading of such a value is a heading
// no page holds whole, and it is drawn at its own size and with its band over as
// many pages as its lines need.
//
// Criterion (PRD #584 milestone 1b, Unit): boxes across pages, and a heading longer
// than a page keeps its own size and its shape — the report renders, its structure
// holds, and every character of the three values is drawn, with the layout
// finishing whatever the header leaves of the page.
func TestReportTallestHeader(t *testing.T) {
	t.Parallel()

	for _, fixture := range []struct {
		name  string
		value string
	}{
		{"the target name", tallestTarget},
		{"the resource ID", tallestID},
		{"the raw type", tallestRawType},
	} {
		if got := len(fixture.value); got != textMaxLen {
			t.Fatalf("the fixture's %s is %d bytes long, want text.MaxLen's %d", fixture.name, got, textMaxLen)
		}
	}

	cat := testutil.ReportCatalogIn(t, tallestTarget, testutil.PricedSnapshot())
	// The resource is of a partial fit, so Resource details draws its block: a
	// direct resource is not listed (PRD #584 milestone 3, 6).
	inv := newInventory(t, sourceName, []inventory.Resource{{
		ID: tallestID, RawType: tallestRawType, Category: taxonomy.ComputeVM, Region: "eu-west-1",
		Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
	}})

	a := assessment.Assess(inv, cat)
	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	checks := []struct {
		name string
		want string
		take func(run pdfTextRun) bool
	}{
		{ // The ID heading, as details.go draws it: Courier at a level-2 heading's size.
			name: "the resource ID's heading",
			want: pdfreport.EscapeValue(tallestID),
			take: func(run pdfTextRun) bool { return run.Font == "F3" && run.Size == pdfreport.HeadingSize(2) },
		},
		{ // The target's name in the title band: Courier at the title's size.
			name: "the target's name in the title",
			want: pdfreport.EscapeValue(tallestTarget),
			take: func(run pdfTextRun) bool { return run.Font == "F3" && run.Size == pdfreport.TitleSize() },
		},
		{ // The raw type: Courier at the body's size, and its escaped form holds only backslashes.
			name: "the raw type",
			want: pdfreport.EscapeValue(tallestRawType),
			take: func(run pdfTextRun) bool {
				return run.Font == "F3" && run.Size == pdfreport.BodySize() && strings.Trim(run.Text, `\`) == ""
			},
		},
	}

	for _, check := range checks {
		if got := joinedMatchingRuns(file, check.take); got != check.want {
			t.Errorf("the report of the tallest header draws %d characters for %s, want its escaped form's %d: %s",
				len(got), check.name, len(check.want), reportTextDifference(check.want, got))
		}
	}

	// The ID heading is the heading no page holds whole this fixture is about: its
	// lines take more than one page of the 130 pt body the header leaves.
	pages := 0

	for _, page := range file.pages {
		for _, run := range page.runs {
			if run.Font == "F3" && run.Size == pdfreport.HeadingSize(2) {
				pages++

				break
			}
		}
	}

	if pages < 2 {
		t.Fatalf("the Resource details ID heading of %s is drawn on %d page(s), want two or more: the header does not leave the body short enough for the heading no page holds whole that this test is about",
			shortened(pdfreport.EscapeValue(tallestID)), pages)
	}
}

// joinedMatchingRuns returns the text of the runs take takes, joined in the order
// the writer drew them: a value that wraps over lines and pages, or that a heading
// no page holds whole is split across, joins back into its escaped form.
func joinedMatchingRuns(file *testPDF, take func(pdfTextRun) bool) string {
	var b strings.Builder

	for _, page := range file.pages {
		for _, run := range page.runs {
			if take(run) {
				b.WriteString(run.Text)
			}
		}
	}

	return b.String()
}

// reportTextDifference describes where two texts first differ, with a window of
// each around the difference: a value of textMaxLen bytes is far too long to print
// whole.
func reportTextDifference(want, got string) string {
	at := 0
	for at < len(want) && at < len(got) && want[at] == got[at] {
		at++
	}

	window := func(text string) string {
		return text[max(0, at-24):min(len(text), at+24)]
	}

	return fmt.Sprintf("they first differ at character %d, where the value reads %q and the document's %q",
		at, window(want), window(got))
}

// TestReportEmptyInventory checks the empty inventory's text: no resources, no
// workload section and "None." where the lists are empty.
func TestReportEmptyInventory(t *testing.T) {
	t.Parallel()

	a := assessment.AssessWith(newInventory(t, sourceName, nil), testutil.ReportCatalog(t), assessment.Options{Estimate: true})
	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	assertOrder(t, file, analysisSections()...)
	assertShown(t, file, inventoryFileName, "None.")
}

// TestReportNoInventoryName checks that the inventory file line is left out when
// the metadata holds no name, exactly as the Markdown report leaves it out.
func TestReportNoInventoryName(t *testing.T) {
	t.Parallel()

	file := checkPDFStructure(t, renderReport(t, estimateAssessment(t, "", false), analysis.ReportMeta{}))

	assertNotShown(t, file, "Inventory file:")
	assertShown(t, file, "Source:", sourceName)
}

// TestReportResourceWithNoRegion checks the region line of Resource details for a
// resource whose inventory gives no region: like the best offering line when there
// is none, it shows the plain word none, never a label with nothing after it. The
// resource is of a partial fit, because Resource details lists only those (PRD
// #584 milestone 3, 6).
func TestReportResourceWithNoRegion(t *testing.T) {
	t.Parallel()

	a := assessment.Assess(newInventory(t, sourceName, []inventory.Resource{{
		ID:           "instance-example",
		RawType:      "AWS::EC2::Instance",
		Category:     taxonomy.ComputeVM,
		Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
	}}), testutil.ReportCatalog(t))

	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	details := sectionText(t, file, "Resource details", "How this report is worked out")
	if !strings.Contains(details, "Region: none") {
		t.Errorf("Resource details does not show the plain word none for a resource whose inventory gives no region; the section is:\n%s",
			details)
	}
}

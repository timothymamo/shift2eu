package pdfreport_test

// The comparison report: the ten golden files' two comparison cases, the order
// of the sections, each target's section, the shared blockers, About this report
// covering every target, and the errors of a comparison with no target or with
// targets that assess different resources.

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// TestReportComparison pins the whole comparison PDF against its golden file and
// checks the structural invariants, the page header and footer, the title block
// and the order of the sections for a comparison of two targets and of three.
func TestReportComparison(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		inventory inventory.Inventory
		keys      []string
		golden    string
	}{
		{
			name:      "three targets",
			inventory: newInventory(t, sourceName, comparisonResources()),
			keys:      threeTargetKeys(),
			golden:    "testdata/comparison-three.golden.pdf",
		},
		{
			name:      "two targets",
			inventory: newInventory(t, sourceName, twoTargetResources()),
			keys:      []string{ovhcloudKey, scalewayKey},
			golden:    "testdata/comparison-two.golden.pdf",
		},
	}

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			c := assessment.Compare(assessTargets(t, test.inventory, test.keys))

			out := renderComparison(t, c, meta)
			testutil.Golden(t, test.golden, out)

			file := checkPDFStructure(t, out)
			assertComparisonTitle(t, file, c)
			assertPageFurniture(t, file, fmt.Sprintf("comparison of %d targets", len(c.Targets)))
			assertComparisonSections(t, file, c)
		})
	}
}

// assertComparisonTitle checks the title block: it names every target's display
// name, in the comparison's order.
func assertComparisonTitle(tb testing.TB, file *testPDF, c assessment.Comparison) {
	tb.Helper()

	lines := file.lines()
	if len(lines) == 0 {
		tb.Fatalf("the PDF has no lines")
	}

	first := squash(lines[0].Text)
	if !strings.Contains(first, "Migration assessment") {
		tb.Fatalf("the PDF's first line is %q, want the title block", first)
	}

	for _, target := range c.Targets {
		shown := squash(pdfreport.EscapeValue(target.Assessment.Target))
		if !strings.Contains(first, shown) {
			tb.Errorf("the title block does not name the target %q; it is %q", shown, first)
		}
	}
}

// assertComparisonSections checks the order of a comparison's sections: one
// section per target, in the comparison's order, headed by its display name and
// holding that target's single-target sections from Summary to Resource details
// one level lower, then How this report is worked out and About this report once,
// covering every target. The comparison combines no target: it has no section of
// its own, no table with a column per target and no list of blockers on every
// target (PRD #584 milestone 1b, F1).
func assertComparisonSections(tb testing.TB, file *testPDF, c assessment.Comparison) {
	tb.Helper()

	var wants []string

	for _, target := range c.Targets {
		wants = append(wants, pdfreport.EscapeValue(target.Assessment.Target),
			"Summary", "Resources", "Required changes", "Blockers", "Resource details")
	}

	wants = append(wants, "How this report is worked out", "About this report")

	assertOrder(tb, file, wants...)

	// The title and the header facts name every target, and the facts do it
	// before the first target's section.
	lines := file.lines()
	firstTarget := assertLine(tb, lines, pdfreport.EscapeValue(c.Targets[0].Assessment.Target))

	for _, target := range c.Targets {
		name := pdfreport.EscapeValue(target.Assessment.Target)
		if !strings.Contains(squash(strings.Join(lineTexts(lines[:firstTarget]), " ")), squash("Catalog: "+name)) {
			tb.Errorf("the header facts before the first target's section do not name the target %q on its catalog line", name)
		}
	}

	// Nothing combines the targets: no section of its own, no column per
	// target and no blockers on every target.
	assertNotShown(tb, file, "Comparison", "Blockers on every target")

	// How this report is worked out and About this report stand once, covering
	// every target.
	for _, heading := range []string{"How this report is worked out", "About this report"} {
		count := 0

		for _, line := range lines {
			if squash(line.Text) == heading {
				count++
			}
		}

		if count != 1 {
			tb.Errorf("the comparison draws the %q heading %d time(s), want once at the end of every target's section",
				heading, count)
		}
	}
}

// lineTexts returns the text of the lines, one per line.
func lineTexts(lines []pdfLine) []string {
	texts := make([]string, 0, len(lines))

	for _, line := range lines {
		texts = append(texts, squash(line.Text))
	}

	return texts
}

// TestReportComparisonText checks the text extracted from the comparison: each
// resource's ID and category, each target's own sections with that target's fits,
// best offerings, candidates and blockers, and About this report naming every
// target's snapshot.
func TestReportComparisonText(t *testing.T) {
	t.Parallel()

	inv := newInventory(t, sourceName, comparisonResources())
	c := assessment.Compare(assessTargets(t, inv, threeTargetKeys()))

	file := checkPDFStructure(t, renderComparison(t, c, analysis.ReportMeta{InventoryName: inventoryFileName}))

	// One row per resource, in the inventory's order, with its ID and category.
	for _, verdict := range c.Targets[0].Assessment.Verdicts {
		assertShown(t, file, verdict.Resource.ID, string(verdict.Resource.Category))
	}

	for _, target := range c.Targets {
		for _, verdict := range target.Assessment.Verdicts {
			assertShown(t, file, fitWord(verdict.Fit))

			// Resource details lists the resources of a partial or a none fit
			// alone, so a direct resource's best offering is its table cell, in a
			// column narrow enough to wrap it (PRD #584 milestone 3, 6).
			if verdict.Fit == mapping.Direct {
				continue
			}

			if verdict.BestOffering != "" {
				assertShown(t, file, verdict.BestOffering)
			}

			for _, candidate := range verdict.Candidates {
				assertShown(t, file, candidate.Offering.Name)

				for _, capability := range candidate.Missing {
					assertShown(t, file, string(capability))
				}
			}
		}

		for _, blocker := range target.Assessment.Blockers {
			assertShown(t, file, blocker.Reason.String())
		}
	}

	// The comparison combines no target: no shared-blocker section, no table
	// with a column per target and no summary of the targets (PRD #584
	// milestone 1b, F1).
	assertNotShown(t, file, "Blockers on every target")

	// About this report once, covering every target: the version line, each
	// target's source URL and retrieval date, and the options.
	about := sectionText(t, file, "About this report", "")
	for _, want := range []string{
		versionLine,
		inventoryFileName,
		sourceName,
		"Estimates: off",
	} {
		if !strings.Contains(about, squash(want)) {
			t.Errorf("About this report does not name %q; the section is:\n%s", want, about)
		}
	}

	for _, target := range c.Targets {
		for _, want := range []string{
			target.Assessment.Target,
			target.Assessment.Snapshot.SourceURL,
			target.Assessment.Snapshot.RetrievedOn.UTC().Format("2006-01-02"),
		} {
			if !strings.Contains(about, squash(want)) {
				t.Errorf("About this report does not name %q of target %q; the section is:\n%s", want, target.Key, about)
			}
		}
	}
}

// TestReportComparisonNoEstimates checks that a comparison without estimates
// shows no plan, no amount and no Cost estimate section, as the single-target
// report does.
func TestReportComparisonNoEstimates(t *testing.T) {
	t.Parallel()

	c := assessment.Compare(assessTargets(t, newInventory(t, sourceName, comparisonResources()), threeTargetKeys()))
	file := checkPDFStructure(t, renderComparison(t, c, analysis.ReportMeta{InventoryName: inventoryFileName}))

	assertNotShown(t, file, "Cost estimate", "\u20ac", "not estimated")

	for _, target := range c.Targets {
		for _, verdict := range target.Assessment.Verdicts {
			if verdict.Estimate != nil {
				t.Fatalf("the comparison fixture holds an estimate although it was assessed without them")
			}
		}
	}
}

// TestReportComparisonErrors checks that a comparison with no target, and one
// whose targets assess different resources, is an error and writes nothing, as
// the other comparison reporters' contract says they do.
func TestReportComparisonErrors(t *testing.T) {
	t.Parallel()

	first := assessment.Assess(newInventory(t, sourceName, comparisonResources()), testutil.OVHcloudCatalog(t))
	second := assessment.Assess(newInventory(t, sourceName, twoTargetResources()), testutil.ScalewayCatalog(t))

	tests := []struct {
		name       string
		comparison assessment.Comparison
	}{
		{name: "no target", comparison: assessment.Compare(nil)},
		{
			name: "targets that assess different resources",
			comparison: assessment.Compare([]assessment.TargetAssessment{
				{Key: ovhcloudKey, Assessment: first},
				{Key: scalewayKey, Assessment: second},
			}),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer

			err := pdfreport.New(versionLine).ReportComparison(t.Context(), &out, test.comparison,
				analysis.ReportMeta{InventoryName: inventoryFileName})
			if err == nil {
				t.Fatalf("ReportComparison() returned no error for a comparison with %s", test.name)
			}

			if out.Len() != 0 {
				t.Errorf("ReportComparison() wrote %d bytes before the error %v", out.Len(), err)
			}
		})
	}
}

// TestComparisonPerTargetSummary pins each target's own Summary section in a
// comparison: the tiles between that target's Summary and Resources headings are
// the three fits' and, with estimates, the estimate's, each target's row carries
// that target's own counts, and no tile is a total. The comparison's combined
// summary table, with a column per target and a total row, is gone (PRD #584
// milestone 1b, F1 and F2).
func TestComparisonPerTargetSummary(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		inventory inventory.Inventory
		keys      []string
		estimates bool
	}{
		{
			name:      "two targets",
			inventory: newInventory(t, sourceName, twoTargetResources()),
			keys:      []string{ovhcloudKey, scalewayKey},
		},
		{
			name:      "three targets",
			inventory: newInventory(t, sourceName, comparisonResources()),
			keys:      threeTargetKeys(),
		},
		{
			name:      "three targets with estimates",
			inventory: newInventory(t, sourceName, comparisonResources()),
			keys:      threeTargetKeys(),
			estimates: true,
		},
	}

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			c := assessment.Compare(assessTargetsWith(t, test.inventory, test.keys, assessment.Options{Estimate: test.estimates}))
			file := checkPDFStructure(t, renderComparison(t, c, meta))

			lines := file.lines()
			from := 0

			for _, target := range c.Targets {
				heading := assertLineAfter(t, lines, from, pdfreport.EscapeValue(target.Assessment.Target))
				summary := assertLineAfter(t, lines, heading, "Summary")
				resources := assertLineAfter(t, lines, summary, "Resources")

				assertTargetSummary(t, runsBetween(file, lines, summary, resources), target.Assessment)
				assertTargetResourcesTable(t, file, lines, resources, test.estimates)

				from = resources
			}

			assertNotShown(t, file, "resources in total")
		})
	}
}

// assertTargetSummary checks one target's Summary tiles against that target's own
// assessment: one tile per fit with that fit's count, then, with estimates, the
// estimate's tile, and no tile of the resources in total.
func assertTargetSummary(tb testing.TB, runs []pdfTextRun, a assessment.Assessment) {
	tb.Helper()

	want := []string{"Direct", "Partial", "None"}
	if a.Total != nil {
		want = append(want, "Estimate")
	}

	if got := tileLabels(runs); !slices.Equal(got, want) {
		tb.Errorf("the target %s's Summary draws the tile labels %q, want %q: one tile per fit, the estimate's with estimates, and no total",
			a.Target, got, want)
	}

	counts := []struct{ fit, count string }{
		{fit: "Direct", count: strconv.Itoa(a.Summary.Direct)},
		{fit: "Partial", count: strconv.Itoa(a.Summary.Partial)},
		{fit: "None", count: strconv.Itoa(a.Summary.None)},
	}

	figures := tileFigures(runs)
	if len(figures) < len(counts) {
		tb.Fatalf("the target %s's Summary draws %d figure(s) %q, want one per fit: %d, %d and %d",
			a.Target, len(figures), figures, a.Summary.Direct, a.Summary.Partial, a.Summary.None)
	}

	for i, count := range counts {
		if got := figures[i]; got != count.count {
			tb.Errorf("the target %s's Summary draws the figure %q over its %s tile, want %q: each target's tiles count that target's resources",
				a.Target, got, count.fit, count.count)
		}
	}
}

// runsBetween returns the runs of the baselines the lines after the line at from
// up to the line at to draw, each baseline once and its runs in x order: a tile
// row draws one tile's label, figure and caption before the next tile's, so a
// baseline repeats among those lines and its runs are taken once.
func runsBetween(file *testPDF, lines []pdfLine, from, to int) []pdfTextRun {
	seen := make(map[[2]int]bool, to-from)
	runs := make([]pdfTextRun, 0, to-from)

	for index := from + 1; index < to; index++ {
		baseline := [2]int{lines[index].Page, lines[index].Y}
		if seen[baseline] {
			continue
		}

		seen[baseline] = true
		runs = append(runs, runsOn(file, lines[index].Page, lines[index].Y)...)
	}

	return runs
}

// assertTargetResourcesTable checks that the table under a target's Resources
// heading is a single-target report's own: its header row is the ID, the category,
// the fit and the best offering, then with estimates the plan and the monthly
// estimate, with no column per target, so the comparison draws no resources table
// of its own (PRD #584 milestone 1b, F1).
func assertTargetResourcesTable(tb testing.TB, file *testPDF, lines []pdfLine, resources int, estimates bool) {
	tb.Helper()

	if resources+1 >= len(lines) {
		tb.Fatalf("the Resources heading on line %d is the document's last line", resources)
	}

	header := lines[resources+1]

	cells := make([]string, 0, 6)
	for _, run := range runsOn(file, header.Page, header.Y) {
		cells = append(cells, squash(run.Text))
	}

	want := []string{"ID", "Category", "Fit", "Best offering"}
	if estimates {
		want = append(want, "Plan", "Monthly estimate")
	}

	if !slices.Equal(cells, want) {
		tb.Errorf("the table under the Resources heading on line %d draws the header row %q, want %q: each target's own resources table, with no column per target",
			resources, cells, want)
	}
}

// assertLineAfter returns the index among the lines of the first line holding want
// after the line at from.
func assertLineAfter(tb testing.TB, lines []pdfLine, from int, want string) int {
	tb.Helper()

	for index := from + 1; index < len(lines); index++ {
		if squash(lines[index].Text) == squash(want) {
			return index
		}
	}

	tb.Fatalf("the PDF holds no line %q after line %d; its lines are:\n%s", want, from, strings.Join(lineTexts(lines), "\n"))

	return -1
}

// runsOn returns the runs one page draws on the baseline y, in x order: one table
// row's cells, or one tile row's labels and figures.
func runsOn(file *testPDF, page, y int) []pdfTextRun {
	var runs []pdfTextRun

	for _, run := range file.pages[page].runs {
		if run.Y == y {
			runs = append(runs, run)
		}
	}

	slices.SortStableFunc(runs, func(a, b pdfTextRun) int { return a.X - b.X })

	return runs
}

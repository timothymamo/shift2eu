package pdfreport_test

// This file pins the tagged PDF of PRD #891 milestone 2: the catalog and page
// keys, the marked-content sequences and the structure tree, checked over every
// golden, the fuzz seeds and the audit's hostile corpus; the pagination
// artifacts; that the measuring passes add no structure elements; and the
// structure goldens, which dump each golden PDF's tree as text.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/adapter/source/inventoryfile"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// TestTaggedCatalogAndPages pins the catalog keys and page keys on every golden
// PDF and on a freshly rendered single-target report and comparison: /MarkInfo
// << /Marked true >>, /Lang (en-GB), a /StructTreeRoot reference,
// /ViewerPreferences << /DisplayDocTitle true >>, and, on every page,
// /StructParents distinct in page order and /Tabs /S.
func TestTaggedCatalogAndPages(t *testing.T) {
	t.Parallel()

	goldens, err := filepath.Glob(filepath.Join("testdata", "*.golden.pdf"))
	if err != nil {
		t.Fatalf("glob testdata/*.golden.pdf: %v", err)
	}

	if len(goldens) == 0 {
		t.Fatal("no golden PDF matches testdata/*.golden.pdf")
	}

	for _, name := range e2eGoldens {
		goldens = append(goldens, filepath.Join(e2eGoldenDir, name))
	}

	for _, path := range goldens {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the golden: %v", err)
			}

			file := openTestPDF(t, data)
			checkTaggedCatalog(t, file)
			checkTaggedPages(t, file)
		})
	}

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	t.Run("a single-target report", func(t *testing.T) {
		t.Parallel()

		file := openTestPDF(t, renderReport(t, estimateAssessment(t, "", true), meta))
		checkTaggedCatalog(t, file)
		checkTaggedPages(t, file)
	})

	t.Run("a comparison report", func(t *testing.T) {
		t.Parallel()

		c := assessment.Compare(assessTargets(t, newInventory(t, sourceName, comparisonResources()), threeTargetKeys()))
		file := openTestPDF(t, renderComparison(t, c, meta))
		checkTaggedCatalog(t, file)
		checkTaggedPages(t, file)
	})
}

// TestTaggedGoldenPDFs runs the tagged-PDF invariants over every committed
// golden PDF: the catalog, the page keys, the marked-content sequences and the
// structure tree.
func TestTaggedGoldenPDFs(t *testing.T) {
	t.Parallel()

	goldens, err := filepath.Glob(filepath.Join("testdata", "*.golden.pdf"))
	if err != nil {
		t.Fatalf("glob testdata/*.golden.pdf: %v", err)
	}

	if len(goldens) == 0 {
		t.Fatal("no golden PDF matches testdata/*.golden.pdf")
	}

	for _, name := range e2eGoldens {
		goldens = append(goldens, filepath.Join(e2eGoldenDir, name))
	}

	for _, path := range goldens {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the golden: %v", err)
			}

			file := checkPDFStructure(t, data)
			checkTaggedPDF(t, file)
		})
	}
}

// FuzzTaggedReport holds the tagged-PDF invariants on the fuzz inputs: the same
// fuzzed fields as FuzzReport, with the new checks.
func FuzzTaggedReport(f *testing.F) {
	for _, seed := range fuzzSeeds() {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, value string) {
		if value == "" || len(value) > textMaxLen {
			return
		}

		for _, field := range fuzzFields() {
			a, meta, ok := field.build(t, value)
			if !ok {
				continue
			}

			file := checkPDFStructure(t, renderReport(t, a, meta))
			checkTaggedPDF(t, file)
		}
	})
}

// TestTaggedHostileCorpusPDFs runs the tagged-PDF invariants over the report and
// comparison of every inventory in the audit's hostile corpus that the decoder
// accepts.
func TestTaggedHostileCorpusPDFs(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(auditHostileCorpus)
	if err != nil {
		t.Fatalf("read the audit's hostile corpus: %v", err)
	}

	accepted := 0

	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		name := entry.Name()
		data := readCorpusFile(t, name)

		if _, err := inventoryfile.FromBytes(data).Inventory(t.Context()); err != nil {
			// The decoder refuses this file: htmlreport's TestHostileCorpusDecisions
			// pins that refusal, and no report is written for it.
			continue
		}

		accepted++

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			t.Run("report", func(t *testing.T) {
				t.Parallel()

				file := checkPDFStructure(t, corpusReport(t, name, data))
				checkTaggedPDF(t, file)
			})

			t.Run("comparison", func(t *testing.T) {
				t.Parallel()

				file := checkPDFStructure(t, corpusComparison(t, name, data))
				checkTaggedPDF(t, file)
			})
		})
	}

	if accepted == 0 {
		t.Fatalf("the audit's hostile corpus holds no inventory the decoder accepts: %s", auditHostileCorpus)
	}
}

// TestPaginationArtifacts pins the pagination artifacts: the page header and
// footer, a heading drawn again on a continued page (continuedHeading) and a
// repeated table header row are /Artifact sequences, not tagged content, and
// do not appear in the structure tree; each heading and header row is in the
// tree once.
func TestPaginationArtifacts(t *testing.T) {
	t.Parallel()

	t.Run("page furniture and a repeated table header", func(t *testing.T) {
		t.Parallel()

		a := assessment.Assess(newInventory(t, sourceName, longResources()), testutil.ReportCatalog(t))
		file := openTestPDF(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))
		checkTaggedPDF(t, file)

		view := newStructView(t, file)

		for index, page := range file.pages {
			lowest, highest, ok := pageBand(page)
			if !ok {
				t.Fatalf("pdf: page %d draws no rule to measure its furniture from", index+1)
			}

			header, footer := 0, 0

			for _, run := range page.runs {
				switch {
				case run.Y >= highest:
					header++
					if !run.Artifact || !run.Pagination {
						t.Errorf("pdf: page %d draws the page header text %s as tagged content or a non-pagination artifact, want an /Artifact << /Type /Pagination >> BDC sequence",
							index+1, shortened(run.Text))
					}
				case run.Y <= lowest:
					footer++
					if !run.Artifact || !run.Pagination {
						t.Errorf("pdf: page %d draws the page footer text %s as tagged content or a non-pagination artifact, want an /Artifact << /Type /Pagination >> BDC sequence",
							index+1, shortened(run.Text))
					}
				}
			}

			if header == 0 || footer == 0 {
				t.Errorf("pdf: page %d draws %d header run(s) and %d footer run(s), want its page furniture on every page",
					index+1, header, footer)
			}

			want := fmt.Sprintf("Page %d of %d", index+1, len(file.pages))
			if strings.Contains(view.allText(), want) {
				t.Errorf("pdf: the structure tree holds the page footer %q; page furniture is an artifact, not tagged content", want)
			}
		}

		type headerRow struct {
			page int
			y    int
			runs []pdfTextRun
		}

		var rows []headerRow
		wantCells := []string{"ID", "Category", "Fit", "Best offering"}

		for index, page := range file.pages {
			for _, line := range pageRunLines(page) {
				texts := make([]string, 0, len(line.runs))
				for _, run := range line.runs {
					texts = append(texts, run.Text)
				}

				found := 0
				for _, cell := range wantCells {
					if slicesContains(texts, cell) {
						found++
					}
				}

				if found == len(wantCells) && len(texts) == len(wantCells) {
					rows = append(rows, headerRow{page: index, y: line.Y, runs: line.runs})
				}
			}
		}

		if len(rows) < 2 {
			t.Fatalf("the resources table header row %q is drawn on %d page(s), want it repeated on at least two: the fixture must break the table across pages",
				wantCells, len(rows))
		}

		if rows[0].page == rows[len(rows)-1].page {
			t.Fatalf("the repeated table header rows all lie on page %d, want them across pages", rows[0].page+1)
		}

		for index, row := range rows {
			for _, run := range row.runs {
				if index == 0 {
					if run.Artifact || !run.HasMCID {
						t.Errorf("pdf: the first resources table header row on page %d draws %s as an artifact or untagged, want tagged content with an MCID",
							row.page+1, shortened(run.Text))
					}

					continue
				}

				if !run.Artifact || !run.Pagination {
					t.Errorf("pdf: the repeated resources table header row on page %d draws %s as tagged content or a non-pagination artifact, want an /Artifact << /Type /Pagination >> BDC sequence",
						row.page+1, shortened(run.Text))
				}
			}
		}

		for _, cell := range wantCells {
			count := 0

			for _, elem := range file.structTree.elems {
				if elem.role == "TH" && strings.TrimSpace(view.elemText(elem)) == cell {
					count++
				}
			}

			if count != 1 {
				t.Errorf("pdf: the structure tree holds %d /TH cell(s) with the header %q, want exactly 1: a repeated table header row is an artifact, not a second structure element",
					count, cell)
			}
		}
	})

	t.Run("a continued heading", func(t *testing.T) {
		t.Parallel()

		a := assessment.Assess(newInventory(t, sourceName, longDetailResources()), longDetailCatalog(t))
		file := openTestPDF(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))
		checkTaggedPDF(t, file)

		view := newStructView(t, file)
		id := "vm-long"
		escaped := pdfreport.EscapeValue(id)
		size := pdfreport.HeadingSize(2)

		var headingRuns []pdfTextRun

		for _, page := range file.pages {
			for _, run := range page.runs {
				if run.Font == "F3" && run.Size == size && strings.TrimSpace(run.Text) == escaped {
					headingRuns = append(headingRuns, run)
				}
			}
		}

		if len(headingRuns) < 2 {
			t.Fatalf("the Resource details ID heading %q is drawn %d time(s), want it drawn again on a continued page: the fixture must break its block across pages",
				id, len(headingRuns))
		}

		firstPage := headingRuns[0].Page
		continuedPages := make(map[int]bool)

		for index, run := range headingRuns {
			if index == 0 {
				if run.Artifact || !run.HasMCID {
					t.Errorf("pdf: the first Resource details ID heading %q on page %d is an artifact or untagged, want tagged content with an MCID",
						id, run.Page+1)
				}

				continue
			}

			continuedPages[run.Page] = true

			if !run.Artifact || !run.Pagination {
				t.Errorf("pdf: page %d draws the Resource details ID heading %q again as tagged content or a non-pagination artifact, want an /Artifact << /Type /Pagination >> BDC sequence from continuedHeading",
					run.Page+1, id)
			}
		}

		if len(continuedPages) == 0 {
			t.Fatalf("the Resource details ID heading %q is drawn again only on page %d, want a later page",
				id, firstPage+1)
		}

		count := 0

		for _, elem := range view.headings() {
			if strings.TrimSpace(view.elemText(elem)) == escaped {
				count++
			}
		}

		if count != 1 {
			t.Errorf("pdf: the structure tree holds %d heading element(s) for the Resource details ID %q, want exactly 1: a heading drawn again on a continued page is an artifact",
				count, id)
		}
	})
}

// TestMeasuringPassesLeaveNoStructureElements pins that measure, keepWhole and
// moveTail/moveFrom never add structure elements: over fixtures that reach every
// measuring path, the structure tree holds no duplicate heading, no empty
// StructElem, no StructElem without an MCID or children, and no unreachable
// element, and its text in tree order equals the non-artifact text in content
// order.
func TestMeasuringPassesLeaveNoStructureElements(t *testing.T) {
	t.Parallel()

	tallID := strings.Repeat("\u0416", textMaxLen/2)

	fixtures := []struct {
		name    string
		render  func(tb testing.TB) []byte
		heading string
	}{
		{
			name: "a Resource details block taller than a page",
			render: func(tb testing.TB) []byte {
				tb.Helper()

				a := assessment.Assess(newInventory(tb, sourceName, longDetailResources()), longDetailCatalog(tb))

				return renderReport(tb, a, analysis.ReportMeta{InventoryName: inventoryFileName})
			},
			heading: "vm-long",
		},
		{
			name: "a resource ID heading taller than a page",
			render: func(tb testing.TB) []byte {
				tb.Helper()

				inv := newInventory(tb, sourceName, []inventory.Resource{{
					ID:           tallID,
					RawType:      "AWS::EC2::Instance",
					Category:     taxonomy.ComputeVM,
					Region:       "eu-west-1",
					Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
				}})
				a := assessment.Assess(inv, testutil.ReportCatalog(tb))

				return renderReport(tb, a, analysis.ReportMeta{InventoryName: inventoryFileName})
			},
			heading: tallID,
		},
		{
			name: "boxes that measure before drawing",
			render: func(tb testing.TB) []byte {
				tb.Helper()

				return renderReport(tb, polishAssessment(tb), analysis.ReportMeta{InventoryName: inventoryFileName})
			},
		},
		{
			name: "workload cards that move whole",
			render: func(tb testing.TB) []byte {
				tb.Helper()

				a := assessment.Assess(newInventory(tb, sourceName, workloadResources()), testutil.ReportCatalog(tb))

				return renderReport(tb, a, analysis.ReportMeta{InventoryName: inventoryFileName})
			},
		},
	}

	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			t.Parallel()

			file := openTestPDF(t, fixture.render(t))
			checkTaggedPDF(t, file)

			view := newStructView(t, file)
			assertTreeTextEqualsContentText(t, file, view)

			if got, want := len(file.structTree.elems), len(view.reachable); got != want {
				t.Errorf("pdf: the structure tree holds %d /StructElem object(s) but %d is/are reachable, want exactly what one layout produces: a measuring pass added elements",
					got, want)
			}

			for _, elem := range file.structTree.elems {
				if len(elem.kids) == 0 {
					t.Errorf("pdf: structure element %d (/%s) holds no MCID and no child elements: a measuring pass left an empty element",
						elem.num, elem.role)
				}
			}

			if fixture.heading == "" {
				return
			}

			want := pdfreport.EscapeValue(fixture.heading)
			count := 0

			for _, elem := range view.headings() {
				if strings.TrimSpace(view.elemText(elem)) == want {
					count++
				}
			}

			if count != 1 {
				t.Errorf("pdf: the structure tree draws the heading %s %d time(s), want once: measure, keepWhole and moveTail/moveFrom must not add a second heading",
					shortened(want), count)
			}
		})
	}
}

// TestStructureGolden pins each golden PDF's structure tree as a text dump in
// testdata/<name>.structure.golden (and, for the e2e goldens,
// test/e2e/testdata/<name>.structure.golden), one element per line indented by
// depth, with its type, /Scope where present and its text in reading order as a
// quoted string so no golden line ends in a space, and checks that the tree's
// text in tree order equals the report's non-artifact text in content order.
func TestStructureGolden(t *testing.T) {
	t.Parallel()

	goldens, err := filepath.Glob(filepath.Join("testdata", "*.golden.pdf"))
	if err != nil {
		t.Fatalf("glob testdata/*.golden.pdf: %v", err)
	}

	if len(goldens) == 0 {
		t.Fatal("no golden PDF matches testdata/*.golden.pdf")
	}

	type goldenPair struct {
		pdf    string
		golden string
	}

	pairs := make([]goldenPair, 0, len(goldens)+len(e2eGoldens))
	for _, path := range goldens {
		pairs = append(pairs, goldenPair{
			pdf:    path,
			golden: filepath.Join(filepath.Dir(path), strings.TrimSuffix(filepath.Base(path), ".golden.pdf")+".structure.golden"),
		})
	}

	for _, name := range e2eGoldens {
		pairs = append(pairs, goldenPair{
			pdf:    filepath.Join(e2eGoldenDir, name),
			golden: filepath.Join(e2eGoldenDir, strings.TrimSuffix(name, ".golden")+".structure.golden"),
		})
	}

	for _, pair := range pairs {
		t.Run(filepath.Base(pair.pdf), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(pair.pdf)
			if err != nil {
				t.Fatalf("read the golden: %v", err)
			}

			file := checkPDFStructure(t, data)
			checkTaggedPDF(t, file)

			view := newStructView(t, file)
			assertTreeTextEqualsContentText(t, file, view)

			testutil.Golden(t, pair.golden, []byte(view.dump()))
		})
	}
}

// structView reads a parsed PDF's structure tree together with the text each
// MCID sequence draws, so tests can dump the tree in reading order.
type structView struct {
	file      *testPDF
	tree      *pdfStructTree
	mcidTexts map[int]map[int]string
	reachable []*pdfStructElem
}

// newStructView builds the view of file's structure tree.
func newStructView(tb testing.TB, file *testPDF) *structView {
	tb.Helper()

	if file.structTree == nil {
		tb.Fatalf("pdf: the file has no structure tree to read")
	}

	texts := make(map[int]map[int]string, len(file.pages))

	for pageIndex, page := range file.pages {
		byMCID := make(map[int]string)

		for _, run := range page.runs {
			if run.Artifact || !run.HasMCID {
				continue
			}

			byMCID[run.MCID] += run.Text
		}

		texts[pageIndex] = byMCID
	}

	view := &structView{file: file, tree: file.structTree, mcidTexts: texts}

	var walk func(kid pdfStructKid)

	walk = func(kid pdfStructKid) {
		if !kid.isElem {
			return
		}

		elem := file.structTree.elems[kid.elemNum]
		if elem == nil {
			return
		}

		view.reachable = append(view.reachable, elem)

		for _, child := range elem.kids {
			walk(child)
		}
	}

	for _, kid := range file.structTree.top {
		walk(kid)
	}

	return view
}

// elemText returns the text an element holds directly through its MCID kids, in
// reading order.
func (v *structView) elemText(elem *pdfStructElem) string {
	var b strings.Builder

	for _, kid := range elem.kids {
		if kid.isElem {
			continue
		}

		pageIndex, ok := structKidPage(v.file, elem, kid)
		if !ok {
			continue
		}

		b.WriteString(v.mcidTexts[pageIndex][kid.mcid])
	}

	return b.String()
}

// headings returns the tree's heading elements in tree order.
func (v *structView) headings() []*pdfStructElem {
	var headings []*pdfStructElem

	for _, elem := range v.reachable {
		if headingLevel(elem.role) > 0 {
			headings = append(headings, elem)
		}
	}

	return headings
}

// allText returns every element's own text in tree order, the text the tree
// holds in reading order.
func (v *structView) allText() string {
	var b strings.Builder

	for _, elem := range v.reachable {
		b.WriteString(v.elemText(elem))
	}

	return b.String()
}

// dump returns the tree as text: one element per line, indented two spaces per
// depth, with its type, /Scope where present, and its text in reading order as
// a quoted string, so a text ending in a space does not make a golden line end
// in one.
func (v *structView) dump() string {
	var b strings.Builder

	var walk func(elem *pdfStructElem, depth int)

	walk = func(elem *pdfStructElem, depth int) {
		line := strings.Repeat("  ", depth) + elem.role

		if scope, ok := structElemScope(elem); ok {
			line += " /Scope /" + scope
		}

		if text := v.elemText(elem); text != "" {
			line += ": " + strconv.Quote(text)
		}

		b.WriteString(line)
		b.WriteByte('\n')

		for _, kid := range elem.kids {
			if !kid.isElem {
				continue
			}

			if child := v.tree.elems[kid.elemNum]; child != nil {
				walk(child, depth+1)
			}
		}
	}

	for _, kid := range v.tree.top {
		if elem := v.tree.elems[kid.elemNum]; elem != nil {
			walk(elem, 0)
		}
	}

	return b.String()
}

// assertTreeTextEqualsContentText checks that the structure tree's text in tree
// order is exactly the report's non-artifact text in content-stream order.
func assertTreeTextEqualsContentText(tb testing.TB, file *testPDF, view *structView) {
	tb.Helper()

	var content strings.Builder

	for _, page := range file.pages {
		for _, run := range page.runs {
			if run.Artifact {
				continue
			}

			content.WriteString(run.Text)
		}
	}

	treeText := view.allText()

	if content.String() == treeText {
		return
	}

	tb.Errorf("pdf: the structure tree's text in tree order is not the report's non-artifact text in content order\n%s",
		structureTextDifference(content.String(), treeText))
}

// structureTextDifference returns a short description of where two strings first
// differ.
func structureTextDifference(want, got string) string {
	at := 0
	for at < len(want) && at < len(got) && want[at] == got[at] {
		at++
	}

	window := func(text string) string {
		start := max(0, at-30)
		end := min(len(text), at+30)

		return fmt.Sprintf("%q", text[start:end])
	}

	return fmt.Sprintf("they first differ at byte %d: content is %s, tree is %s", at, window(want), window(got))
}

// TestSeparateVisualPiecesAreSpans pins that separately drawn visual pieces
// are separate Span elements, not runs joined into one element's text: a
// summary tile's LBody holds its figure and its caption as two child Span
// elements (figure first), and each fit badge of a workload's "Fit:" line is
// its own Span child of the P (the P may hold its own text marks before its
// Span children). The structure goldens show each Span on its own line.
func TestSeparateVisualPiecesAreSpans(t *testing.T) {
	t.Parallel()

	type tileWant struct {
		label, figure, caption string
	}

	type fitWant struct {
		workload string
		badges   []string
	}

	tests := []struct {
		name  string
		pdf   string
		tiles []tileWant
		fits  []fitWant
	}{
		{
			name: "report-estimates",
			pdf:  filepath.Join("testdata", "report-estimates.golden.pdf"),
			tiles: []tileWant{
				{label: "Direct", figure: "7", caption: "of 8 resources"},
				{label: "Partial", figure: "0", caption: "of 8 resources"},
				{label: "None", figure: "1", caption: "of 8 resources"},
				{label: "Estimate", figure: "\u20ac2,535.00", caption: "per month, 4 of 8 priced"},
			},
			fits: []fitWant{
				{workload: "orders", badges: []string{"3 Direct", "0 Partial", "1 None"}},
				{workload: "shop", badges: []string{"3 Direct", "0 Partial", "0 None"}},
				{workload: "No workload", badges: []string{"1 Direct", "0 Partial", "0 None"}},
			},
		},
		{
			name: "report-workloads",
			pdf:  filepath.Join("testdata", "report-workloads.golden.pdf"),
			tiles: []tileWant{
				{label: "Direct", figure: "2", caption: "of 4 resources"},
				{label: "Partial", figure: "0", caption: "of 4 resources"},
				{label: "None", figure: "2", caption: "of 4 resources"},
			},
			fits: []fitWant{
				{workload: "orders", badges: []string{"1 Direct", "0 Partial", "1 None"}},
				{workload: "shop", badges: []string{"1 Direct", "0 Partial", "0 None"}},
				{workload: "No workload", badges: []string{"0 Direct", "0 Partial", "1 None"}},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(test.pdf)
			if err != nil {
				t.Fatalf("read the golden: %v", err)
			}

			file := checkPDFStructure(t, data)
			checkTaggedPDF(t, file)
			view := newStructView(t, file)

			var document *pdfStructElem
			for _, elem := range view.reachable {
				if elem.role == "Document" {
					document = elem
					break
				}
			}

			if document == nil {
				t.Fatal("pdf: the structure tree holds no /Document element")
			}

			children := elemChildren(view.tree, document)
			findTop := func(role, text string, from int) int {
				for index := from; index < len(children); index++ {
					if children[index].role == role && strings.TrimSpace(view.elemText(children[index])) == text {
						return index
					}
				}

				return -1
			}

			summary := findTop("H1", "Summary", 0)
			if summary < 0 {
				t.Fatal("pdf: the structure tree holds no /H1 Summary heading")
			}

			if summary+1 >= len(children) || children[summary+1].role != "L" {
				t.Fatal("pdf: the Summary heading is not followed by the tile row /L")
			}

			tileList := children[summary+1]
			items := elemChildren(view.tree, tileList)
			if len(items) != len(test.tiles) {
				t.Errorf("pdf: the summary tile row holds %d list item(s), want %d", len(items), len(test.tiles))
			}

			for index, want := range test.tiles {
				if index >= len(items) {
					break
				}

				itemKids := elemChildren(view.tree, items[index])
				if len(itemKids) != 2 || itemKids[0].role != "Lbl" || itemKids[1].role != "LBody" {
					t.Errorf("pdf: tile %d does not hold an /Lbl and an /LBody, want the tile's label and body", index+1)

					continue
				}

				if got := strings.TrimSpace(view.elemText(itemKids[0])); got != want.label {
					t.Errorf("pdf: tile %d's /Lbl text is %q, want %q", index+1, got, want.label)
				}

				body := itemKids[1]
				if direct := view.elemText(body); direct != "" {
					t.Errorf("pdf: tile %q's /LBody holds the direct text %q, want its figure and caption as two child /Span elements", want.label, direct)
				}

				spans := elemChildren(view.tree, body)
				if len(spans) != 2 {
					t.Errorf("pdf: tile %q's /LBody holds %d child element(s), want two /Span children: its figure first, then its caption", want.label, len(spans))

					continue
				}

				for spanIndex, span := range spans {
					if span.role != "Span" {
						t.Errorf("pdf: tile %q's /LBody child %d is /%s, want /Span", want.label, spanIndex+1, span.role)
					}
				}

				if got := view.elemText(spans[0]); got != want.figure {
					t.Errorf("pdf: tile %q's first /Span holds %q, want its figure %q", want.label, got, want.figure)
				}

				if got := view.elemText(spans[1]); got != want.caption {
					t.Errorf("pdf: tile %q's second /Span holds %q, want its caption %q", want.label, got, want.caption)
				}
			}

			workloads := findTop("H1", "Workloads", 0)
			if workloads < 0 {
				t.Fatal("pdf: the structure tree holds no /H1 Workloads heading")
			}

			fitParagraphs := make(map[string]*pdfStructElem)
			workload := ""
			foundFit := false

			for _, child := range children[workloads+1:] {
				if child.role == "H1" {
					break
				}

				if child.role == "H2" {
					workload = strings.TrimSpace(view.elemText(child))
					foundFit = false

					continue
				}

				if child.role == "P" && workload != "" && !foundFit {
					fitParagraphs[workload] = child
					foundFit = true
				}
			}

			for _, want := range test.fits {
				p := fitParagraphs[want.workload]
				if p == nil {
					t.Errorf("pdf: workload %q holds no /P for its Fit: line", want.workload)

					continue
				}

				if direct := view.elemText(p); direct != "Fit: " {
					t.Errorf("pdf: workload %q's Fit: /P holds the direct text %q, want %q before its /Span children", want.workload, direct, "Fit: ")
				}

				spans := elemChildren(view.tree, p)
				if len(spans) != len(want.badges) {
					t.Errorf("pdf: workload %q's Fit: /P holds %d child element(s), want %d /Span children, one per fit badge", want.workload, len(spans), len(want.badges))

					continue
				}

				for badgeIndex, span := range spans {
					if span.role != "Span" {
						t.Errorf("pdf: workload %q's Fit: /P child %d is /%s, want /Span", want.workload, badgeIndex+1, span.role)
					}

					if got := view.elemText(span); got != want.badges[badgeIndex] {
						t.Errorf("pdf: workload %q's fit badge /Span %d holds %q, want %q", want.workload, badgeIndex+1, got, want.badges[badgeIndex])
					}
				}
			}
		})
	}
}

// elemChildren returns elem's child structure elements, in reading order.
func elemChildren(tree *pdfStructTree, elem *pdfStructElem) []*pdfStructElem {
	var children []*pdfStructElem

	for _, kid := range elem.kids {
		if !kid.isElem {
			continue
		}

		if child := tree.elems[kid.elemNum]; child != nil {
			children = append(children, child)
		}
	}

	return children
}

// slicesContains reports whether values holds want.
func slicesContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}

	return false
}

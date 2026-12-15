package pdfreport_test

// This file pins the structural invariants every PDF the writer emits has to
// hold, and the writer's fixed content-stream operator table. The golden,
// hostile, determinism and fuzz tests all check them through checkPDFStructure.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// The page size the PRD fixes: A4 portrait, 595 × 842 pt (Decided, as
// recommended, 2).
const (
	pageWidth  = 595
	pageHeight = 842
)

// pdfContentOperators is the writer's fixed content-stream operator table: each
// operator with the operands it takes, exactly ADR 0049's amended set of nineteen
// (q Q h f S BT ET w rg RG re m l Tf Tm Tj with no operands beyond the operands
// named, plus BDC taking a name and a property-list dictionary, BMC a name, and
// EMC no operand). The tests pin it so that a writer cannot slip in an operator
// of its own: no graphics state dictionary (gs), no XObject (Do), no inline image
// (BI), no clipping, curve, dash or other colour operator, and none of the other
// text operators. Milestone 1's grey G is gone: RG strokes the palette's colours.
//
// Operands are integers (re, Tf's size and Tm), decimals (w, rg, RG, m and l),
// literal strings (Tj) and font resource names (Tf), and the reader checks each
// operator's operands against its row here, that a decimal is digits, a dot and
// exactly three digits, that an integer is digits alone, and that the font
// resource a Tf selects is one of the writer's constant names /F1, /F2, /F3.
var pdfContentOperators = map[string][]pdfValueKind{
	"q":   {},
	"Q":   {},
	"h":   {},
	"f":   {},
	"S":   {},
	"BT":  {},
	"ET":  {},
	"w":   {pdfValueDecimal},
	"rg":  {pdfValueDecimal, pdfValueDecimal, pdfValueDecimal},
	"RG":  {pdfValueDecimal, pdfValueDecimal, pdfValueDecimal},
	"re":  {pdfValueInteger, pdfValueInteger, pdfValueInteger, pdfValueInteger},
	"m":   {pdfValueDecimal, pdfValueDecimal},
	"l":   {pdfValueDecimal, pdfValueDecimal},
	"Tf":  {pdfValueName, pdfValueInteger},
	"Tm":  {pdfValueInteger, pdfValueInteger, pdfValueInteger, pdfValueInteger, pdfValueInteger, pdfValueInteger},
	"Tj":  {pdfValueString},
	"BDC": {pdfValueName, pdfValueDict},
	"BMC": {pdfValueName},
	"EMC": {},
}

// pdfBannedNames are the names a file must never hold, outside a string: each
// one would make a reader act on the file, name an image, a graphic state, a
// pattern, a shading or a colour space of its own, or name metadata that varies
// between runs (URLs, actions, scripts, forms, embedded files and fonts, dates,
// the document ID and the producer). ADR 0049's amendment adds the six names of
// its own: no /Link beside the banner's address, no /XObject, /ExtGState,
// /Pattern, /Shading or /ColorSpace anywhere, since each page's /Resources holds
// only /Font. /FontFile2 is no longer banned: PRD #891 milestone 3 embeds each
// font's TrueType program there, and checkStreamFilters allows it only in a
// /FontDescriptor.
var pdfBannedNames = []string{
	"Annots",
	"URI",
	"Launch",
	"JavaScript",
	"JS",
	"OpenAction",
	"AA",
	"AcroForm",
	"EmbeddedFile",
	"RichMedia",
	"XFA",
	"FontFile",
	"FontFile3",
	"CreationDate",
	"ModDate",
	"ID",
	"Producer",
	"Link",
	"XObject",
	"ExtGState",
	"Pattern",
	"Shading",
	"ColorSpace",
}

// pdfTitle is the one constant entry of the /Info dictionary (Decided, as
// recommended, 8).
const pdfTitle = "shift2eu migration assessment"

// checkPDFStructure checks every structural invariant of the PRD for one PDF and
// returns it parsed, so a test can go on to read its text. It fails the test on
// the first invariant that does not hold.
func checkPDFStructure(tb testing.TB, data []byte) *testPDF {
	tb.Helper()

	checkPrintableASCII(tb, data)

	file := openTestPDF(tb, data)
	checkObjectTypes(tb, file)
	checkFonts(tb, file)
	checkStreamFilters(tb, file)
	checkMetadata(tb, file)
	checkInfo(tb, file)
	checkBannedNames(tb, file)
	checkColoursComeFromThePalette(tb, file)
	checkRunsStayInsideTheirBoxes(tb, file)
	checkNoHeadingEndsAPage(tb, file)
	checkNoBoxHeaderEndsAPage(tb, file)

	return file
}

// checkPrintableASCII checks that every byte of the file is a line feed or in
// 0x20 to 0x7E: the file is printable ASCII plus line feeds, so writing it to a
// terminal cannot send an escape sequence and the goldens diff as text.
func checkPrintableASCII(tb testing.TB, data []byte) {
	tb.Helper()

	for i, b := range data {
		if b == '\n' || (b >= 0x20 && b <= 0x7E) {
			continue
		}

		start := max(0, i-12)
		end := min(len(data), i+12)

		tb.Fatalf("pdf: byte %d is %#02x, outside the file's printable ASCII plus line feeds: %q",
			i, b, data[start:end])
	}
}

// checkObjectTypes checks that every object is one of the writer's types: the
// catalog, the page tree, a page, a font, its /FontDescriptor and /FontFile2
// stream, a content stream, the info dictionary, the catalog's /Metadata
// stream, or - once the file is tagged - the structure tree root, a structure
// element or the ParentTree's number tree object. The reader has already
// checked the trees and the stream framing.
func checkObjectTypes(tb testing.TB, file *testPDF) {
	tb.Helper()

	root := file.trailer.mustRef(tb, "the trailer", "Root")
	catalog := file.object(tb, root).dict
	pageTree := catalog.mustRef(tb, "the catalog", "Pages")

	info := -1
	if value, ok := file.trailer.get("Info"); ok {
		if value.kind != pdfValueRef {
			tb.Fatalf("pdf: the trailer's /Info is %s, want an indirect reference", kindName(value.kind))
		}

		info = value.ref
	}

	metadata := -1
	if value, ok := catalog.get("Metadata"); ok && value.kind == pdfValueRef {
		metadata = value.ref
	}

	structRoot := -1
	parentTree := -1
	if value, ok := catalog.get("StructTreeRoot"); ok && value.kind == pdfValueRef {
		structRoot = value.ref
	}

	if file.structTree != nil {
		structRoot = file.structTree.rootNum
		if file.structTree.parentTreeNum != 0 {
			parentTree = file.structTree.parentTreeNum
		}
	}

	pages := make(map[int]bool, len(file.pages))
	contents := make(map[int]bool, len(file.pages))

	for _, page := range file.pages {
		pages[page.num] = true
		contents[page.content] = true
	}

	descriptors := make(map[int]bool)
	fontFile2s := make(map[int]bool)

	for _, obj := range file.order {
		if name, ok := obj.typeName(); !ok || name != "Font" {
			continue
		}

		value, ok := obj.dict.get("FontDescriptor")
		if !ok || value.kind != pdfValueRef {
			continue
		}

		descriptors[value.ref] = true

		if desc, ok := file.objects[value.ref]; ok {
			if ff, ok := desc.dict.get("FontFile2"); ok && ff.kind == pdfValueRef {
				fontFile2s[ff.ref] = true
			}
		}
	}

	for _, obj := range file.order {
		switch {
		case obj.num == root:
			mustType(tb, obj, "Catalog")
		case obj.num == pageTree:
			mustType(tb, obj, "Pages")
		case pages[obj.num]:
			mustType(tb, obj, "Page")
		case contents[obj.num]:
			if name, ok := obj.typeName(); ok {
				tb.Fatalf("pdf: the content stream object %d has /Type /%s, want no type", obj.num, name)
			}

			if !obj.hasStream {
				tb.Fatalf("pdf: the content stream object %d is not a stream", obj.num)
			}
		case obj.num == info:
			if name, ok := obj.typeName(); ok {
				tb.Fatalf("pdf: the info object %d has /Type /%s, want no type", obj.num, name)
			}
		case obj.num == metadata:
			mustType(tb, obj, "Metadata")
			if !obj.hasStream {
				tb.Fatalf("pdf: the metadata object %d is not a stream", obj.num)
			}
		case obj.num == structRoot:
			mustType(tb, obj, "StructTreeRoot")
		case obj.num == parentTree:
			if name, ok := obj.typeName(); ok && name != "ParentTree" {
				tb.Fatalf("pdf: the ParentTree object %d has /Type /%s, want no type", obj.num, name)
			}
		case descriptors[obj.num]:
			mustType(tb, obj, "FontDescriptor")
			if obj.hasStream {
				tb.Fatalf("pdf: the FontDescriptor object %d is a stream", obj.num)
			}
		case fontFile2s[obj.num]:
			if !obj.hasStream {
				tb.Fatalf("pdf: the FontFile2 object %d is not a stream", obj.num)
			}

			if name, ok := obj.typeName(); ok && name != "FontFile2" {
				tb.Fatalf("pdf: the FontFile2 object %d has /Type /%s, want no type", obj.num, name)
			}
		default:
			name, ok := obj.typeName()
			if ok && name == "StructElem" {
				continue
			}

			if !ok || name != "Font" {
				tb.Fatalf("pdf: object %d has /Type /%s, outside the writer's catalog, pages, page, font, font descriptor, FontFile2 stream, content stream, info, metadata, structure root, structure element and ParentTree objects",
					obj.num, name)
			}
		}
	}

	for _, page := range file.pages {
		obj := file.object(tb, page.num)
		checkMediaBox(tb, page, obj)
		checkPageFonts(tb, file, page, obj)
	}
}

// mustType fails the test unless obj's /Type is want.
func mustType(tb invariantReporter, obj *pdfObject, want string) {
	tb.Helper()

	name, ok := obj.typeName()
	if !ok || name != want {
		tb.Fatalf("pdf: object %d has /Type /%s, want /%s", obj.num, name, want)
	}
}

// checkMediaBox checks that the page is A4 portrait: [0 0 595 842].
func checkMediaBox(tb testing.TB, page *pdfPage, obj *pdfObject) {
	tb.Helper()

	box := obj.dict.mustArray(tb, fmt.Sprintf("page %d", page.num), "MediaBox")
	want := []int{0, 0, pageWidth, pageHeight}

	if len(box) != len(want) {
		tb.Fatalf("pdf: page %d's /MediaBox holds %d numbers, want [0 0 595 842]", page.num, len(box))
	}

	for i, number := range box {
		if number.kind != pdfValueInteger || number.num != want[i] {
			tb.Fatalf("pdf: page %d's /MediaBox is not A4 portrait [0 0 595 842]", page.num)
		}
	}
}

// checkPageFonts checks that a page's /Resources holds only a /Font dictionary,
// and that the dictionary names every font its text runs use, as an indirect
// reference to a font object. ADR 0049's amendment allows no other resource:
// no /XObject, /ExtGState, /Pattern, /Shading or /ColorSpace.
func checkPageFonts(tb testing.TB, file *testPDF, page *pdfPage, obj *pdfObject) {
	tb.Helper()

	resources, ok := obj.dict.get("Resources")
	if !ok || resources.kind != pdfValueDict {
		tb.Fatalf("pdf: page %d has no /Resources dictionary", page.num)
	}

	if names := resources.dict.names(); len(names) != 1 || names[0] != "Font" {
		tb.Fatalf("pdf: page %d's /Resources holds %q, want only /Font: no XObject, ExtGState, Pattern, Shading or ColorSpace resource is in the file",
			page.num, names)
	}

	fonts, ok := resources.dict.get("Font")
	if !ok || fonts.kind != pdfValueDict {
		tb.Fatalf("pdf: page %d has no /Resources /Font dictionary", page.num)
	}

	for _, run := range page.runs {
		font, ok := fonts.dict.get(run.Font)
		if !ok || font.kind != pdfValueRef {
			tb.Fatalf("pdf: page %d draws text in the font resource /%s, which its /Resources /Font dictionary does not name",
				page.num, run.Font)
		}

		mustType(tb, file.object(tb, font.ref), "Font")
	}
}

// checkFonts checks every font object: the three embedded subset TrueType
// fonts of PRD #891 milestone 3, each with its /FontDescriptor and /FontFile2.
func checkFonts(tb invariantReporter, file *testPDF) {
	tb.Helper()

	checkEmbeddedFonts(tb, file)
}

// checkStreamFilters checks that a stream's /Filter appears on a /FontFile2
// stream only, never on a content or metadata stream, that /FontFile2 is an
// entry of a /FontDescriptor alone, and that every stream dictionary holds only
// its allowed keys: a content stream /Length, a /FontFile2 /Length, /Length1 and
// /Filter, and the metadata stream /Length, /Type and /Subtype. A /F or
// /DecodeParms key fails, as does any other extra entry.
func checkStreamFilters(tb invariantReporter, file *testPDF) {
	tb.Helper()

	fontFile2s := make(map[int]bool)

	for _, obj := range file.order {
		if _, ok := obj.dict.get("FontFile2"); ok {
			if name, _ := obj.typeName(); name != "FontDescriptor" {
				tb.Fatalf("pdf: object %d holds a /FontFile2 entry outside a /FontDescriptor", obj.num)
			}

			value, ok := obj.dict.get("FontFile2")
			if !ok || value.kind != pdfValueRef {
				tb.Fatalf("pdf: the FontDescriptor object %d's /FontFile2 is not an indirect reference", obj.num)
			}

			fontFile2s[value.ref] = true
		}
	}

	for _, obj := range file.order {
		if _, ok := obj.dict.get("Filter"); ok && !fontFile2s[obj.num] {
			tb.Fatalf("pdf: object %d holds a /Filter, but only a /FontFile2 stream may be filtered", obj.num)
		}

		if !obj.hasStream {
			continue
		}

		allowed := []string{"Length"}

		typeName, _ := obj.typeName()
		switch {
		case fontFile2s[obj.num]:
			allowed = []string{"Length", "Length1", "Filter"}
		case typeName == "Metadata":
			allowed = []string{"Length", "Type", "Subtype"}
		}

		for _, name := range obj.dict.names() {
			if !slices.Contains(allowed, name) {
				tb.Fatalf("pdf: the stream object %d holds /%s, want only the allowed keys %v", obj.num, name, allowed)
			}
		}
	}
}

// checkInfo checks the /Info dictionary: one constant /Title, and no producer,
// author, creator, date or trailer /ID (Decided, as recommended, 8, and the
// reproducibility rule of the PRD).
func checkInfo(tb testing.TB, file *testPDF) {
	tb.Helper()

	for _, name := range file.trailer.names() {
		switch name {
		case "Size", "Root", "Info":
		default:
			tb.Fatalf("pdf: the trailer holds /%s, want only /Size, /Root and /Info: the file has no /ID, /Prev, /Encrypt or /XRefStm",
				name)
		}
	}

	info := file.trailer.mustRef(tb, "the trailer", "Info")
	obj := file.object(tb, info)

	if obj.hasStream {
		tb.Fatalf("pdf: the info object %d is a stream", info)
	}

	if names := obj.dict.names(); len(names) != 1 || names[0] != "Title" {
		tb.Fatalf("pdf: the info dictionary holds %q, want the one entry /Title", names)
	}

	title, ok := obj.dict.get("Title")
	if !ok || title.kind != pdfValueString {
		tb.Fatalf("pdf: the info dictionary's /Title is %s, want a literal string", kindName(title.kind))
	}

	if title.str != pdfTitle {
		tb.Fatalf("pdf: the info dictionary's /Title is %q, want the constant %q", title.str, pdfTitle)
	}
}

// invariantReporter is the part of testing.TB the invariant checks report
// through, so a test can hand a check a recorder and require a failure without
// failing the test that runs it.
type invariantReporter interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
}

// checkBannedNames checks that no name of any dictionary, outside a string, is
// one of the names that would make a reader act on the file or name varying
// metadata. It scans the marked-content names of every content stream too: its
// BDC and BMC tags and its BDC property-list dictionaries. A value that merely
// spells one of them inside a string is no finding.
func checkBannedNames(tb invariantReporter, file *testPDF) {
	tb.Helper()

	names := make(map[string]bool)
	collectNames(file.trailer, names)

	for _, obj := range file.order {
		collectNames(obj.dict, names)
	}

	for _, page := range file.pages {
		for name := range page.markedNames {
			names[name] = true
		}
	}

	for _, banned := range pdfBannedNames {
		if names[banned] {
			tb.Fatalf("pdf: the file holds the name /%s, which would make a reader act on the file or name varying metadata", banned)
		}
	}
}

// collectNames adds every name of dict, its arrays and its nested dictionaries,
// to names.
func collectNames(dict pdfDict, names map[string]bool) {
	for _, entry := range dict.entries {
		names[entry.name] = true
		collectValueNames(entry.value, names)
	}
}

// collectValueNames adds every name of value to names, descending into arrays
// and dictionaries.
func collectValueNames(value pdfValue, names map[string]bool) {
	switch value.kind {
	case pdfValueName:
		names[value.name] = true
	case pdfValueArray:
		for _, item := range value.array {
			collectValueNames(item, names)
		}
	case pdfValueDict:
		collectNames(value.dict, names)
	case pdfValueInteger, pdfValueDecimal, pdfValueString, pdfValueRef, pdfValueBoolean:
		// A number, a string, a reference and a boolean hold no name; a value that
		// spells one inside a string is text, never a name.
	}
}

// courierAdvance is Courier's advance width of every character, in thousandths
// of the type size (ISO 32000-1, 9.6.2.2: the standard 14 fonts' metrics). Every
// value the report shows is drawn in Courier at one size, so the tests measure a
// value's drawing without the writer's own metrics table.
const courierAdvance = 600

// headerRuleGap bounds how far above its rule a table's header row may sit. The
// writer draws the rule just under the header row's baseline and the table's
// first row further below it, so a rule with no line within this gap above it is
// no table's.
const headerRuleGap = 9

// tableHeaderFont and tableHeaderSize are what a table's header cells are drawn
// in: Helvetica-Bold at the table size (PRD, Look: table header cells in
// Helvetica-Bold). A styled page draws more zero-height rules than a table has —
// the 0.5 pt rule above a section heading, the gold rules of the title block and
// the banner — so a header row is recognised by its font and size too, not by
// its rule alone.
const tableHeaderFont = "F2"

// tableHeaderSize is the type size the table's header cells are drawn in, from
// the layout's own tableSize, so a change to the table's type size cannot leave
// a header row unrecognised.
var tableHeaderSize = pdfreport.TableSize()

// checkRunsStayInsideTheirBoxes checks that no value the report draws ends past
// the right edge of its box: a value drawn in a table cell stays inside its
// column, and a value drawn anywhere else inside the content area. A value whose
// wrapping lets a line run past its column overlaps the next column's text.
func checkRunsStayInsideTheirBoxes(tb testing.TB, file *testPDF) {
	tb.Helper()

	for index, page := range file.pages {
		checkPageRunsStayInsideTheirBoxes(tb, index, page)
	}
}

// pdfRunLine is one baseline of one page: the runs drawn on it, in the order
// drawn.
type pdfRunLine struct {
	Y    int
	runs []pdfTextRun
}

// pdfPageTable is one table a page draws, recovered from the page's rules and
// lines: the hairline under its header row, the type size of its cells, the
// inner left edge of each of its columns and its header row's baseline.
type pdfPageTable struct {
	rule    pdfRule
	size    int
	columns []int
	headerY int
}

// pageRunLines returns the page's runs grouped by baseline, in drawing order. The
// writer draws one line's runs together, so its runs are consecutive in the
// content stream.
func pageRunLines(page *pdfPage) []pdfRunLine {
	var lines []pdfRunLine

	for _, run := range page.runs {
		if n := len(lines); n > 0 && lines[n-1].Y == run.Y {
			lines[n-1].runs = append(lines[n-1].runs, run)

			continue
		}

		lines = append(lines, pdfRunLine{Y: run.Y, runs: []pdfTextRun{run}})
	}

	return lines
}

// pageBand returns the baselines of the page's own two rules, the header's at the
// top and the footer's at the foot, and true: the page's furniture is above the
// first and below the second, and every table's rule lies between them. It
// reports false for a page that draws no rule, such as the tests' own hand-built
// minimal PDF, which has no box to measure text against.
func pageBand(page *pdfPage) (lowest, highest int, ok bool) {
	if len(page.rules) == 0 {
		return 0, 0, false
	}

	lowest, highest = page.rules[0].Y, page.rules[0].Y

	for _, rule := range page.rules {
		lowest, highest = min(lowest, rule.Y), max(highest, rule.Y)
	}

	return lowest, highest, true
}

// pageTables recovers the tables a page draws. Each table has a hairline rule
// under its header row; the header row is the nearest line above that rule, and
// its runs are its cells, one run each at the inner left edge of the column, so
// their x positions are the columns' inner left edges. The rule spans the whole
// table, from its left edge to its right, and the padding a cell leaves before
// its column's edge is the distance from the rule's left edge to the first
// column's inner left edge. checkHeaderSpansTheColumns fails the test when that
// recovery could have missed a column.
func pageTables(tb testing.TB, page *pdfPage) []pdfPageTable {
	tb.Helper()

	lowest, highest, ok := pageBand(page)
	if !ok {
		return nil
	}

	lines := pageRunLines(page)

	var tables []pdfPageTable

	for _, rule := range page.rules {
		if rule.Y <= lowest || rule.Y >= highest || rule.H != 0 {
			continue
		}

		header, found := headerLineAbove(lines, rule.Y)
		if !found || len(header.runs) == 0 || header.runs[0].Font != tableHeaderFont || header.runs[0].Size != tableHeaderSize {
			continue
		}

		columns := make([]int, 0, len(header.runs))
		for _, run := range header.runs {
			columns = append(columns, run.X)
		}

		slices.Sort(columns)

		tables = append(tables, pdfPageTable{
			rule:    rule,
			size:    header.runs[0].Size,
			columns: slices.Compact(columns),
			headerY: header.Y,
		})
	}

	checkHeaderSpansTheColumns(tb, lines, tables, lowest)

	return tables
}

// checkHeaderSpansTheColumns checks that no table's header cell wrapped onto a
// second line. The columns are recovered from the nearest line above the rule,
// which is a table's only header line today; a wrapped header would put its
// second line there, naming only the wrapped columns' inner left edges, and
// columnBound would silently loosen over the columns that line does not name.
// Every row of the table draws a cell at every column's inner left edge, so a
// table whose widest row names more columns than its header line does fails
// here, loudly, instead.
func checkHeaderSpansTheColumns(tb testing.TB, lines []pdfRunLine, tables []pdfPageTable, lowest int) {
	tb.Helper()

	for i, table := range tables {
		// The table's rows lie below its rule and above the next table's header
		// row, which is drawn above that table's rule, and above the page's own
		// footer below the lowest rule.
		floor := lowest
		if i+1 < len(tables) {
			floor = max(floor, tables[i+1].headerY)
		}

		widest := 0

		for _, line := range lines {
			if line.Y >= table.rule.Y || line.Y <= floor {
				continue
			}

			widest = max(widest, lineColumns(line, table.size))
		}

		if widest > len(table.columns) {
			tb.Fatalf("pdf: the table whose rule is at y %d pt draws %d columns, but its header line names %d: a header cell wrapped onto a second line, so that line alone does not name every column's inner left edge",
				table.rule.Y, widest, len(table.columns))
		}
	}
}

// cellGap is how far past the end of the run before it, in thousandths of a
// point, a run may start and still continue the same cell. A cell's pieces are
// drawn one after another, each rounded up to a whole point, so a piece of the
// same cell starts less than a point past the end of the one before it; the
// report's own words are measured in Courier's advance here, which the metrics
// of Helvetica, their font, may miss by more than that, so the gap allows for
// two points. A cell's text ends at least one cell padding before the next
// column's inner left edge, where the next column's cell begins, which is two
// paddings, six points, away.
const cellGap = 2 * milli

// lineColumns returns the number of table columns a line draws a cell in: its
// runs of the table's size, every run that does not continue the run before it
// on the line starting a cell of its own.
func lineColumns(line pdfRunLine, size int) int {
	columns := 0

	for i, run := range line.runs {
		if run.Size != size {
			continue
		}

		if i == 0 || run.X*milli-valueRight(line.runs[i-1]) >= cellGap {
			columns++
		}
	}

	return columns
}

// headerLineAbove returns the header row of the table whose rule is at ruleY: the
// nearest line above the rule, when its baseline is close enough above it.
func headerLineAbove(lines []pdfRunLine, ruleY int) (pdfRunLine, bool) {
	best, found := pdfRunLine{}, false

	for _, line := range lines {
		if line.Y <= ruleY || line.Y-ruleY > headerRuleGap {
			continue
		}

		if !found || line.Y < best.Y {
			best, found = line, true
		}
	}

	return best, found
}

// tableAt returns the table a line of the page at y belongs to: the table whose
// header row it is, or else the table whose rule sits above it, the nearest one
// when several do.
func tableAt(tables []pdfPageTable, y int) (pdfPageTable, bool) {
	for _, table := range tables {
		if table.headerY == y {
			return table, true
		}
	}

	best, found := pdfPageTable{}, false

	for _, table := range tables {
		if table.rule.Y <= y {
			continue
		}

		if !found || table.rule.Y < best.rule.Y {
			best, found = table, true
		}
	}

	return best, found
}

// columnBound returns the right edge of the table column that holds x, in points:
// the next column's inner left edge less the cell padding, which is where the
// layout stops a cell's text, or the table's right edge less the padding for the
// last column. A cell is laid out width-2*cellPad wide from its column's inner
// left edge (layoutCell), so its last point sits one padding inside the next
// column's inner left edge, which is itself one padding inside the column's
// outer edge.
func (t pdfPageTable) columnBound(x int) int {
	right := t.rule.X + t.rule.W

	if len(t.columns) == 0 {
		return right
	}

	pad := t.columns[0] - t.rule.X

	for i := len(t.columns) - 1; i >= 0; i-- {
		if x < t.columns[i] {
			continue
		}

		if i+1 < len(t.columns) {
			return t.columns[i+1] - 2*pad
		}

		return right - pad
	}

	return right - pad
}

// valueRight returns where the run's text ends, in thousandths of a point.
func valueRight(run pdfTextRun) int {
	return run.X*milli + courierAdvance*run.Size*utf8.RuneCountInString(run.Text)
}

// milli is the number of thousandths of a point in a point, the unit the widths
// are measured in (ADR 0049).
const milli = 1000

// points renders thousandths of a point for a failure message.
func points(milli int) string { return fmt.Sprintf("%d.%03d", milli/1000, milli%1000) }

// shortened quotes a run's text for a failure message, cut short when it is long.
func shortened(text string) string {
	const limit = 40

	if utf8.RuneCountInString(text) <= limit {
		return fmt.Sprintf("%q", text)
	}

	cut := 0
	for i := range text {
		if cut == limit {
			return fmt.Sprintf("%q...", text[:i])
		}

		cut++
	}

	return fmt.Sprintf("%q", text)
}

// checkPageRunsStayInsideTheirBoxes checks one page's values: every value drawn
// in a table cell ends inside its column, and every value ends inside the
// content area. Only values are measured: the report draws every value in
// Courier, whose characters all have the same advance, while the reader carries
// no metrics for the report's own words, and the wrap that can run past a column
// is the value's.
func checkPageRunsStayInsideTheirBoxes(tb testing.TB, pageIndex int, page *pdfPage) {
	tb.Helper()

	lowest, highest, ok := pageBand(page)
	if !ok {
		return
	}

	tables := pageTables(tb, page)

	contentRight := 0
	for _, rule := range page.rules {
		contentRight = max(contentRight, rule.X+rule.W)
	}

	for _, line := range pageRunLines(page) {
		if line.Y <= lowest || line.Y >= highest {
			// The page's furniture: its header above the topmost rule and its
			// footer below the bottommost one.
			continue
		}

		table, inTable := tableAt(tables, line.Y)

		for _, run := range line.runs {
			if run.Font != "F3" {
				continue
			}

			bound, box := contentRight, "the content area"
			if inTable && run.Size == table.size {
				bound, box = table.columnBound(run.X), fmt.Sprintf("the column from x %d pt of the table whose rule is at y %d pt",
					table.columns[0], table.rule.Y)
			}

			if right := valueRight(run); right > bound*milli {
				tb.Errorf("pdf: page %d draws the value %s at x %d pt in the %d pt font, which ends at %s pt, past the right edge of %s at %s pt: a wrapped value ran past its box and overlaps what is next to it",
					pageIndex+1, shortened(run.Text), run.X, run.Size, points(right), box, points(bound*milli))
			}
		}
	}
}

// headingSizes are the type sizes the writer draws a heading at, read from the
// layout through pdfreport.HeadingSizes(): a level-1 heading at layout.go's
// sectionSize, a level-2 heading at subsectionSize and a level-3 heading at
// blockSize. Every other line of a report is smaller: body text at bodySize, a
// table cell and the page furniture at tableSize and furnitureSize. The size
// alone therefore tells a heading line from a line of text, whatever font it is
// drawn in, which matters because a heading made of a value is drawn in Courier
// and a section's own title in Helvetica-Bold. A change to the layout's sizes
// changes this set too, so a heading cannot quietly stop counting as one.
var headingSizes = func() map[int]bool {
	sizes := pdfreport.HeadingSizes()
	set := make(map[int]bool, len(sizes))

	for _, size := range sizes {
		set[size] = true
	}

	return set
}()

// checkNoHeadingEndsAPage checks the PRD's rule that a heading never ends a page
// (Tables and page breaks): the last line of a page's body is text, never a
// heading. A page's furniture, its header above the top rule and its footer below
// the bottom rule, is no body, so it is left out.
//
// One case narrows the rule for a heading no page holds whole, which the
// maintainer's decision keeps at its own size and shape (PRD #584 milestone 1b,
// decision 6): such a heading is drawn over as many pages as its lines need, so a
// page it fills ends with one of its lines, and the maintainer's decision for the
// heading's last portion lets that portion's last line or lines move on to the next
// page with the block the heading is kept with, rather than the block going on
// alone and leaving the heading at the foot of the page before. That page is then
// short of its foot by the room the moved lines and the block's first kept piece
// would have taken, and no more. headingCarriesOn excuses that one geometry and
// nothing else: two headings of one kind in a row are no continuation,
// a heading that fits a page is checked as strictly as it ever was, and the
// heading's last line is still on the page its block's first line is on.
func checkNoHeadingEndsAPage(tb testing.TB, file *testPDF) {
	tb.Helper()

	for index, page := range file.pages {
		var next *pdfPage
		if index+1 < len(file.pages) {
			next = file.pages[index+1]
		}

		checkPageDoesNotEndWithAHeading(tb, index, page, next)
	}
}

// checkPageDoesNotEndWithAHeading fails the test when the lowest body line of one
// page is a heading that does not carry on at the top of the next page.
func checkPageDoesNotEndWithAHeading(tb testing.TB, pageIndex int, page, next *pdfPage) {
	tb.Helper()

	last, found := lowestBodyLine(page)
	if !found || !isHeadingLine(last) {
		return
	}

	if headingCarriesOn(page, last, next) {
		return
	}

	tb.Errorf("pdf: page %d ends its body with the heading %s at y %d pt, and the next page neither opens with lines of that heading, drawn in the same font, at the same size, in the same ink, nor holds the lines this page left under it: the heading alone sits at the foot of the page. A heading never ends a page (PRD, Tables and page breaks), except a heading whose own lines are taller than a page, which fills the page to its foot, carries on at the top of the next and whose last line(s) move on with the block it is kept with (PRD #584 milestone 1b, decision 6)",
		pageIndex+1, shortened(lineText(last)), last.Y)
}

// keepWithHeading is the room the writer keeps under a heading for the block that
// follows it, in points (layout.go's keepWithHeading, three body leadings). It is
// the layout's own value, so a change to the leadings cannot leave the excuse
// here wider than the room the writer keeps.
var keepWithHeading = pdfreport.KeepWithHeading()

// headingCarriesOn reports whether the page may end its body with the heading
// line last: the heading carries on at the top of the page next, the heading is
// one no page holds whole, and this page is filled to its foot but for the lines
// and the block's first kept piece that moved on to the next page with them.
//
// A heading no page holds whole is drawn over as many pages as its lines need, so
// every page its earlier portions fill ends with one of its lines at the foot of
// the body. Its last portion is kept with the block that follows it, as a short
// heading is. When that portion's last line does not fit over the block's first
// kept piece, the layout moves that line, and as many before it as the block
// needs, on to the next page with the block, so that they and the piece fit there
// together (PRD #584 milestone 1b, decision 6). The page before then ends with a
// heading line, short of its foot by the room those moved lines and the block's
// first kept piece would have taken under it, and no more. That is the one case
// this reports true for:
//
//   - the page next opens with one or more lines of that heading, in the same
//     font, at the same size, in the same ink, and its first body text follows
//     them on that page (headingRunOpening);
//   - the heading is one no page holds whole: its lines that end this page and
//     those that open the next, together with the room the block's first kept
//     piece takes under them, are taller than the page's body less the room it
//     keeps under itself, so two short headings of one kind in a row — two
//     Resource details ID headings, say — are no continuation (headingIsOverTall);
//   - this page is filled to its foot but for the moved lines and the block's
//     first kept piece, which headingBlockFirst measures on the page next
//     (headingSitsAtTheFoot) — and, when more than one line moved, the run is one no
//     shorter run could have served: one line fewer would have left the block over
//     the foot of the page it opens on.
//
// A heading left alone at a page's foot with blank space under it is still no
// continuation: this page must end with heading lines, the next must open with
// lines of that very heading, and the block's first kept piece must follow them
// on that page, or nothing is excused.
func headingCarriesOn(page *pdfPage, last pdfRunLine, next *pdfPage) bool {
	if next == nil {
		return false
	}

	leading, ok := headingLeadings[headingSizeOf(last)]
	if !ok {
		return false
	}

	opening, followed := headingRunOpening(next, last)
	if len(opening) == 0 {
		return false
	}

	// The next page's heading run ends there and the block follows it: these
	// lines are the ones that moved on with the block, and the room the block's
	// first kept piece took under them is the rest of what this page gave up. A
	// middle portion's next page is the heading's own lines only, and gives the
	// block nothing.
	blockFirst := 0

	if followed {
		var ok bool

		blockFirst, ok = headingBlockFirst(next, opening)
		if !ok {
			return false
		}
	}

	if !headingIsOverTall(headingRunEnding(page, last), opening, leading, blockFirst, pageBodyHeight(page)) {
		return false
	}

	if !followed {
		// The next page's heading fills it: the heading's own portion, with no
		// body text after it, moved nothing on, so this page is held to its
		// foot as strictly as before.
		return headingSitsAtTheFoot(page, last, leading, 0, 0)
	}

	return headingSitsAtTheFoot(page, last, leading, len(opening), blockFirst)
}

// headingRunOpening returns the lines of the heading line last that open the page
// next — its lines drawn alike (sameLineStyle) from the page's first body line
// down — and whether a line of another kind follows them on that page. An empty
// run means the next page does not open with that heading.
func headingRunOpening(next *pdfPage, last pdfRunLine) (opening []pdfRunLine, followed bool) {
	lines := pageBodyLines(next)

	end := 0

	for end < len(lines) && sameLineStyle(last, lines[end]) {
		end++
	}

	return lines[:end], end < len(lines)
}

// headingRunEnding returns the lines of the heading line last that end the page's
// body: its lines drawn alike without a line of another kind between them and the
// foot.
func headingRunEnding(page *pdfPage, last pdfRunLine) []pdfRunLine {
	lines := pageBodyLines(page)

	start := len(lines)

	for start > 0 && sameLineStyle(last, lines[start-1]) {
		start--
	}

	return lines[start:]
}

// headingBlockFirst returns the drawn height, in points, of the block's first
// kept piece on the page next, from the bottom of the excused heading's last
// line's slot down to the piece's bottom, and false for a page that holds no body
// text after the heading run. It is the room the page before the moved lines could
// not give the block, and so the rest of the room the excused line may stand above
// that page's foot besides the moved lines themselves.
//
// The proxy is drawn from the page's runs and shapes. A block that begins a box — a
// workload card, a notice box, the summary's tile row — starts a fill or an
// outline just under the heading run, and that shape's bottom is the kept piece's
// bottom: the whole card, the box's part on this page, the tile row. Any other
// block's first kept piece is its first line, whose baseline stands for its bottom.
// A shape only belongs to the block when it begins at or above the block's second
// line: a later block's shape begins below the block's own lines, and the
// heading's own rule, gold rule or band begins above its last line's slot, so
// neither is measured. A run's baseline stands a line's descent above the piece's
// own bottom, which headingSitsAtTheFoot's one leading covers.
func headingBlockFirst(page *pdfPage, opening []pdfRunLine) (int, bool) {
	lines := pageBodyLines(page)
	if len(opening) == 0 || len(lines) <= len(opening) {
		return 0, false
	}

	last := opening[len(opening)-1]
	slotBottom := last.Y - (headingLeadings[headingSizeOf(last)] - headingSizeOf(last))
	block := lines[len(opening):]

	bottom := block[0].Y

	if len(block) > 1 {
		for _, shape := range page.shapes {
			top := (shape.Box.Y + shape.Box.H) / milli
			low := shape.Box.Y / milli

			if top < block[1].Y || top > slotBottom {
				continue
			}

			bottom = min(bottom, low)
		}
	}

	return slotBottom - bottom, true
}

// runHeight returns how tall a run of a heading's lines is, in points: from the
// top of its first line's slot to the bottom of its last one. The lines of one
// portion are a leading apart, and a heading that follows another heading of the
// same style leaves the space its call opened with, so the run's own extent is the
// only honest measure of how much of the page it holds.
func runHeight(lines []pdfRunLine, leading int) int {
	if len(lines) == 0 {
		return 0
	}

	return lines[0].Y - lines[len(lines)-1].Y + leading
}

// headingIsOverTall reports whether the heading is one no page holds whole: its
// lines that end this page, those that open the next and the room the block's
// first kept piece takes under the heading's last line are together taller than
// the page's body less the room a heading keeps under itself. blockFirst is 0 for a
// middle portion, whose next page holds the heading's lines and no block. Two short
// headings of one kind in a row stay far short of that even with a block under the
// second: two Resource details ID headings and their block are 28 pt of lines plus
// at most some 98 pt of block, far below the 684 pt a page's own 720 pt body
// leaves above the room keepWithHeading keeps, however closed to the foot the
// first of them sits, and rule 1 still requires the second to be a continuation.
// The body is the page's own: a report whose header holds sixty lines leaves a
// body of 130 pt, and a heading of nine lines is taller than that with or
// without a block.
func headingIsOverTall(ending, opening []pdfRunLine, leading, blockFirst, bodyHeight int) bool {
	height := runHeight(ending, leading) + runHeight(opening, leading) + blockFirst

	return height > bodyHeight-keepWithHeading
}

// pageBodyHeight returns how tall the page's body is, in points, from its top edge
// below the page's header rule down to its foot above the footer rule, and 0 for a
// page that draws no rule to measure from.
func pageBodyHeight(page *pdfPage) int {
	lowest, highest, ok := pageBand(page)
	if !ok {
		return 0
	}

	return (highest - bodyTopGap) - (lowest + bodyFootGap)
}

// pageBodyLines returns the page's lines in drawing order, its highest first: the
// page's furniture, above its top rule and below its bottom rule, is left out.
func pageBodyLines(page *pdfPage) []pdfRunLine {
	lowest, highest, ok := pageBand(page)
	if !ok {
		return nil
	}

	lines := make([]pdfRunLine, 0, len(page.runs))

	for _, line := range pageRunLines(page) {
		if line.Y <= lowest || line.Y >= highest {
			// The page's furniture.
			continue
		}

		lines = append(lines, line)
	}

	return lines
}

// headingLeadings are the leadings the writer draws a heading's lines at, by type
// size: a level-1 heading each sectionLeading apart, a level-2 heading each
// subLeading and a level-3 heading each blockLeading, from the layout's own
// values, so a spacing change moves this map with them.
var headingLeadings = pdfreport.HeadingLeadings()

// The room a heading's shape adds under its lines, in points (layout.go's
// headingRuleGap and bandBelow): the gap under a section heading's rule, and the
// band's foot below a Resource details ID heading's text.
var (
	headingRuleExtra = pdfreport.HeadingRuleGap()
	headingBandExtra = pdfreport.BandBelow()
)

// headingSitsAtTheFoot reports whether the heading line last is as low on the
// page as the lines and the block's first kept piece that moved on from it leave
// it: its baseline stands at most moved leadings, the piece's drawn height, one
// more leading and the room that leading leaves under the line, plus the extra the
// heading's shape adds, above the page's body's own bottom edge.
//
// A portion of a heading no page holds whole ends its page where its next line
// would start, so it stands less than one leading above that edge (moved and
// blockFirst are 0: the next page is the heading's own, with no body text after
// it). When the last portion's last lines move on to the next page with the block,
// this page gave up exactly the room those lines and the block's first kept piece
// would have taken, so the tolerance grows by their leadings and the piece's drawn
// height and no more (moved is their count, blockFirst the piece's height): a page
// that keeps back even one line more than it moves still fails, and so does a page
// that leaves the room a heading keeps under itself (keepWithHeading).
//
// A run of more than one moved line must be one no shorter run could have served
// (document.tailLines moves the fewest that leave the block its room): every line a
// portion keeps back but the first pushes the block one leading further down the
// page it opens on, so the page next fits the block under moved lines only when the
// portion's shape's lead above its first line, every moved line and the block's
// first kept piece fill the page's body — with one line fewer they would not, and
// the block would run over the body's foot. The lines count only as moved when they
// would have fitted in this page's body below the lines that end it, as they did
// before they moved: a portion that simply filled the page leaves its remainder to
// the page next, and that page's lines are the heading's next portion, as many as
// fit there, not a run that made room for the block. A run moved for no want of room
// would still pass the tolerance above with the count it made up, so it is the page
// next that holds it to the fewest.
//
// The one leading on top covers the rounding a filled portion leaves under its
// last line and the descent a run's baseline stands above the piece's own bottom.
func headingSitsAtTheFoot(page *pdfPage, last pdfRunLine, leading, moved, blockFirst int) bool {
	lowest, _, ok := pageBand(page)
	if !ok {
		return false
	}

	foot := lowest + bodyFootGap
	lastSlotBottom := last.Y + headingSizeOf(last) - leading

	// The heading lines that open the page next moved from this one only when it
	// held them before they moved: the last of them stood on the page, its slot's
	// bottom at the foot or above it. Only then is the count of moved lines the
	// page next's to hold to the fewest, which the page before cannot see.
	if moved > 1 && lastSlotBottom-moved*leading >= foot &&
		headingLeadOn(page, last)+(moved-1)*leading+blockFirst <= pageBodyHeight(page) {
		return false
	}

	return last.Y-foot <= moved*leading+blockFirst+leading+(leading-headingSizeOf(last))+headingShapeExtra(page, last)
}

// headingLeadOn returns the room the heading's shape takes above its first line, in
// points: the gap under a section heading's --ring rule, which runs above the line.
// A per-target heading's gold rule stands at the line's left and a Resource details
// ID heading's band lies behind it, so neither takes any (layout.go's tallTail.lead).
func headingLeadOn(page *pdfPage, line pdfRunLine) int {
	for _, shape := range page.shapes {
		for _, rect := range shape.Rects {
			if shape.Op == "S" && rect.H == 0 && rect.W >= headingColumnWidth && rect.Y > line.Y {
				return headingRuleExtra
			}
		}
	}

	return 0
}

// bodyFootGap is the distance from the footer rule pageBand measures up to the
// body's own bottom edge, in points, as the layout draws both: the rule sits
// ruleGap/2 above the footer's top and the body's edge ruleGap+bodyGap above it,
// so the gap is the rest of the rule's gap and the body's gap (layout.go's
// ruleGap and bodyGap), 6 - 3 + 14 pt today. The version line's own height moves
// the rule and the body's edge together, so the gap does not depend on it.
var bodyFootGap = pdfreport.BodyFootGap()

// bodyTopGap is the distance from the header rule pageBand measures down to the
// body's own top edge, in points: the same rest of the rule's gap and body gap as
// bodyFootGap, under the rule the header's last line makes. The header's own
// height moves the rule and the body's edge together, so the gap does not depend
// on it either.
var bodyTopGap = pdfreport.BodyTopGap()

// headingSizeOf returns the largest type size of a line's runs, the size its
// leading follows from.
func headingSizeOf(line pdfRunLine) int {
	size := 0

	for _, run := range line.runs {
		size = max(size, run.Size)
	}

	return size
}

// headingColumnWidth is a quarter of the report's text column, in points, from
// the layout's own contentWidth: the width a heading's band and its rule span
// the column, where a per-target heading's --gold rule is only 4 pt wide.
var headingColumnWidth = pdfreport.ContentWidth() / 4

// headingShapeExtra returns the room the heading's shape adds under the line, in
// points: the band's foot behind a Resource details ID heading, drawn as a fill as
// wide as the text column, or the gap under a section heading's rule, drawn
// exactly as wide just above it. A per-target heading's gold rule at the line's
// left adds nothing under it.
func headingShapeExtra(page *pdfPage, line pdfRunLine) int {
	extra := 0

	for _, shape := range page.shapes {
		for _, rect := range shape.Rects {
			switch shape.Op {
			case "f":
				// A fill as wide as the column that holds the line is the
				// heading's band; the gold rule is only a few points wide.
				if rect.W >= headingColumnWidth && rect.Y <= line.Y && line.Y <= rect.Y+rect.H {
					extra = max(extra, headingBandExtra)
				}
			case "S":
				// A zero-height rule inside the band that runs above the line
				// is the heading's own rule.
				if rect.H == 0 && rect.W >= headingColumnWidth && rect.Y > line.Y {
					extra = max(extra, headingRuleExtra)
				}
			}
		}
	}

	return extra
}

// sameLineStyle reports whether two lines are drawn the same way: as many runs,
// each in the same font, at the same size, in the same ink. A heading's own
// lines all are, whatever the heading holds, and two different headings of a
// report are told apart by it too: a section heading is Helvetica-Bold in
// --accent, a value heading Courier in --ink, and a block heading is smaller
// than a section heading.
func sameLineStyle(a, b pdfRunLine) bool {
	if len(a.runs) != len(b.runs) {
		return false
	}

	for i, run := range a.runs {
		other := b.runs[i]
		if run.Font != other.Font || run.Size != other.Size || run.Colour != other.Colour {
			return false
		}
	}

	return true
}

// lowestBodyLine returns the page's lowest line inside its band, the last line of
// its body, and false for a page with no body line.
func lowestBodyLine(page *pdfPage) (pdfRunLine, bool) {
	lowest, highest, ok := pageBand(page)
	if !ok {
		return pdfRunLine{}, false
	}

	var (
		last  pdfRunLine
		found bool
	)

	for _, line := range pageRunLines(page) {
		if line.Y <= lowest || line.Y >= highest {
			// The page's furniture.
			continue
		}

		if !found || line.Y < last.Y {
			last, found = line, true
		}
	}

	return last, found
}

// boxMinHeight is how tall a filled shape must be to be a box rather than a
// badge, a table row's fill, a block's ID band or a rule, in thousandths of a
// point. A badge is one line of text tall (PRD, Look, Fit badges).
const boxMinHeight = 24 * milli

// boxSlack is how far a point may lie outside a box and still belong to it, in
// thousandths of a point: a fill's edge and a line's baseline are computed
// separately, so a line sits a point or so inside or outside an edge.
const boxSlack = milli

// boxFills returns the page's boxes: the filled shapes too tall to be a badge, a
// table row's fill, a block's ID band or a rule (PRD, Look, Boxes across pages).
func boxFills(page *pdfPage) []pdfShape {
	boxes := make([]pdfShape, 0, len(page.shapes))

	for _, shape := range page.shapes {
		if shape.Op == "f" && shape.Box.H > boxMinHeight {
			boxes = append(boxes, shape)
		}
	}

	return boxes
}

// lineStartsInside reports whether the line's leftmost run starts inside the box:
// a line of a box begins at the box's padding.
func lineStartsInside(line pdfRunLine, box pdfShape) bool {
	if len(line.runs) == 0 {
		return false
	}

	left := line.runs[0]
	for _, run := range line.runs {
		if run.X < left.X {
			left = run
		}
	}

	return box.Box.contains(pdfPoint{X: left.X * milli, Y: left.Y * milli}, boxSlack)
}

// checkNoBoxHeaderEndsAPage checks the PRD's rule that a box's header never ends
// a page (Look, Boxes across pages): a box whose heading is the last line of a
// page's body would be a heading alone at the foot, with its first row on the
// next page, and a table's header row is a box's header too.
func checkNoBoxHeaderEndsAPage(tb testing.TB, file *testPDF) {
	tb.Helper()

	for index, page := range file.pages {
		checkPageDoesNotEndWithABoxHeader(tb, index, page)
	}
}

// checkPageDoesNotEndWithABoxHeader fails the test when the lowest body line of
// one page is a box's first line or a table's header row.
func checkPageDoesNotEndWithABoxHeader(tb testing.TB, pageIndex int, page *pdfPage) {
	tb.Helper()

	last, found := lowestBodyLine(page)
	if !found {
		return
	}

	tables := pageTables(tb, page)
	if table, inTable := tableAt(tables, last.Y); inTable && table.headerY == last.Y {
		tb.Errorf("pdf: page %d ends its body with the header row %s of the table whose rule is at y %d pt, so the header row alone sits at the foot of the page: a box's header never ends a page (PRD, Look, Boxes across pages)",
			pageIndex+1, shortened(lineText(last)), table.rule.Y)

		return
	}

	for _, box := range boxFills(page) {
		first, ok := highestLineInside(page, box)
		if !ok || first.Y != last.Y {
			continue
		}

		tb.Errorf("pdf: page %d ends its body with the line %s at y %d pt, which is the first line of the %s box (x %s pt, y %s pt, %s × %s pt): the box's header alone sits at the foot of the page, and a box's header never ends a page (PRD, Look, Boxes across pages)",
			pageIndex+1, shortened(lineText(first)), first.Y, colourName(box.Fill),
			points(box.Box.X), points(box.Box.Y), points(box.Box.W), points(box.Box.H))

		return
	}
}

// highestLineInside returns the highest line of the page that starts inside the
// box: its first line.
func highestLineInside(page *pdfPage, box pdfShape) (pdfRunLine, bool) {
	var (
		first pdfRunLine
		found bool
	)

	for _, line := range pageRunLines(page) {
		if !lineStartsInside(line, box) {
			continue
		}

		if !found || line.Y > first.Y {
			first, found = line, true
		}
	}

	return first, found
}

// checkColoursComeFromThePalette checks that every colour a content stream sets
// with rg or RG is one of the palette's rows, written exactly as the palette
// writes it (PRD, Look: the colours are the site's light-theme tokens, nothing
// else).
func checkColoursComeFromThePalette(tb testing.TB, file *testPDF) {
	tb.Helper()

	for index, page := range file.pages {
		for _, colour := range page.colours {
			if _, ok := paletteName(colour); ok {
				continue
			}

			tb.Errorf("pdf: page %d sets the colour %s %s %s, which is no row of the palette: the report's colours are the site's light-theme tokens, nothing else (PRD, Look)",
				index+1, points(colour.R), points(colour.G), points(colour.B))
		}
	}
}

// isHeadingLine reports whether a line is a heading: every run of it is drawn at
// one of the heading sizes.
func isHeadingLine(line pdfRunLine) bool {
	if len(line.runs) == 0 {
		return false
	}

	for _, run := range line.runs {
		if !headingSizes[run.Size] {
			return false
		}
	}

	return true
}

// lineText returns the text of a line, its runs in x order.
func lineText(line pdfRunLine) string {
	runs := slices.Clone(line.runs)
	slices.SortStableFunc(runs, func(a, b pdfTextRun) int { return a.X - b.X })

	texts := make([]string, 0, len(runs))
	for _, run := range runs {
		texts = append(texts, run.Text)
	}

	return strings.Join(texts, "")
}

// The sweeps of the heading-near-the-page-bottom fixtures. One more padded
// resource moves the sections under the resources table down one table line (13
// pt), and one more line of the inventory file name moves the sections under the
// facts block down one body line (12 pt). A sweep of either walks a heading
// through every position in a page's last sixty points several times over.
const (
	resourceSweepCount = 60
	nameSweepCount     = 20
)

// paddedNameStart and paddedNameStep are the inventory file name lengths the table
// sweep tries: a step of 91 characters is one more line of the name in Courier's
// advance, and the sweep starts where that line count first pushes the Resources
// heading down towards the foot of the first page.
const (
	paddedNameStart = 3400
	paddedNameStep  = 91
)

// TestNoHeadingEndsAPage pins the PRD's rule that a heading never ends a page
// (Tables and page breaks) on reports built to leave one there. The writer
// reserves keepWithHeading under a heading, and what follows may need
// more:
//
//   - a level-2 heading asks for 8 pt of space and, with its own 36 pt, 50 pt of
//     the page, which is what a comparison's level-1 target heading is followed
//     by;
//   - a table asks for its header row and the lines of its first row, up to three
//     of them (43 pt), as the resources table does when the first resource's ID
//     wraps onto three lines.
//
// A heading that lands in that gap is drawn at the foot of the page and its block
// starts the next one. Each fixture sweeps a step that moves the heading down the
// page a little, so at least one step puts a heading in the gap, and the invariant
// has to catch it.
func TestNoHeadingEndsAPage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		sweep  int
		render func(tb testing.TB, step int) []byte
	}{
		{
			name:  "a Workloads heading followed by a workload heading",
			sweep: resourceSweepCount,
			render: func(tb testing.TB, step int) []byte {
				tb.Helper()

				a := assessment.Assess(newInventory(tb, sourceName, paddedResources(step)), testutil.ReportCatalog(tb))

				return renderReport(tb, a, analysis.ReportMeta{InventoryName: inventoryFileName})
			},
		},
		{
			name:  "a comparison's target heading followed by the level-2 Summary",
			sweep: resourceSweepCount,
			render: func(tb testing.TB, step int) []byte {
				tb.Helper()

				inv := newInventory(tb, sourceName, paddedResources(step))
				c := assessment.Compare(assessTargets(tb, inv, []string{ovhcloudKey, scalewayKey}))

				return renderComparison(tb, c, analysis.ReportMeta{InventoryName: inventoryFileName})
			},
		},
		{
			name:  "a Resources heading followed by a table whose first row wraps onto three lines",
			sweep: nameSweepCount,
			render: func(tb testing.TB, step int) []byte {
				tb.Helper()

				a := assessment.Assess(newInventory(tb, sourceName, deepRowResources()), testutil.ReportCatalog(tb))
				name := paddedInventoryName(paddedNameStart + paddedNameStep*step)

				return renderReport(tb, a, analysis.ReportMeta{InventoryName: name})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			atBoundary := 0

			for step := 1; step <= test.sweep; step++ {
				t.Logf("sweep step %d", step)

				atBoundary += countHeadingsAtAPageBoundary(checkPDFStructure(t, test.render(t, step)))
			}

			if atBoundary == 0 {
				t.Fatalf("no heading of the %d reports of the sweep sits within %d pt of a page's own rule, so the sweep never reached the gap the invariant is about",
					test.sweep, headingBand)
			}
		})
	}
}

// headingBand is how far from a page's own rule a heading may sit and still be
// the one the sweep is looking for. A page's body ends bodyGap + ruleGap above
// its bottom rule and starts bodyGap + ruleGap below its top rule, so a heading
// that ends a page, or that a kept heading moves to the next page's top, sits
// within fifty points of one of them.
const headingBand = 50

// countHeadingsAtAPageBoundary returns how many heading lines of the document
// sit within headingBand of one of a page's own two rules, above the bottom one
// or below the top one: the positions from which a heading can end a page before
// it is kept, and to which a kept heading is moved after.
func countHeadingsAtAPageBoundary(file *testPDF) int {
	found := 0

	for _, page := range file.pages {
		lowest, highest, ok := pageBand(page)
		if !ok {
			continue
		}

		for _, line := range pageRunLines(page) {
			if line.Y <= lowest || line.Y >= highest || !isHeadingLine(line) {
				continue
			}

			if line.Y-headingBand <= lowest || line.Y+headingBand >= highest {
				found++
			}
		}
	}

	return found
}

// TestReportValueWrapsInsideItsColumn pins a value's wrap against the narrowest
// column a report has, the resources table's ID cell with estimates on: a value
// of a short word, a space and escapes six characters wide wraps between its
// escapes, and every line still ends inside the column, so no line of it runs
// into the next column.
func TestReportValueWrapsInsideItsColumn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
	}{
		{name: "a space after a short word, then 60 escapes of six characters", value: "a " + strings.Repeat("\u0416", 60)},
		{name: "a space before a full line's worth of characters, then an escape", value: "x " + strings.Repeat("a", 14) + strings.Repeat("\u0416", 20)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			inv := newInventory(t, sourceName, []inventory.Resource{{
				ID:           test.value,
				RawType:      "AWS::EC2::Instance",
				Category:     taxonomy.ComputeVM,
				Region:       "eu-west-1",
				Capabilities: []taxonomy.Capability{taxonomy.IPv6},
			}})

			a := assessment.AssessWith(inv, testutil.ReportCatalog(t), assessment.Options{Estimate: true})
			file := openTestPDF(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

			wrapped := checkWrappedValue(t, file, test.value)
			if len(wrapped.chunks) < 2 {
				t.Fatalf("the value is drawn on %d line, so it never reached the wrap width of its column", len(wrapped.chunks))
			}

			checkValueInsideItsColumn(t, file, test.value)
		})
	}
}

// checkValueInsideItsColumn checks that every line of the drawing of value that
// the report draws in a table cell ends inside that cell's column.
func checkValueInsideItsColumn(tb testing.TB, file *testPDF, value string) {
	tb.Helper()

	escaped := pdfreport.EscapeValue(value)
	checked := 0

	for index, page := range file.pages {
		tables := pageTables(tb, page)

		for _, line := range pageRunLines(page) {
			table, inTable := tableAt(tables, line.Y)

			for _, run := range line.runs {
				if run.Font != "F3" || !inTable || run.Size != table.size {
					continue
				}

				if run.Text == "" || !strings.Contains(escaped, run.Text) {
					continue
				}

				checked++

				if right, bound := valueRight(run), table.columnBound(run.X); right > bound*milli {
					tb.Errorf("pdf: page %d draws the value's line %s at x %d pt, which ends at %s pt, past its column's right edge at %s pt",
						index+1, shortened(run.Text), run.X, points(right), points(bound*milli))
				}
			}
		}
	}

	if checked == 0 {
		tb.Fatalf("the report draws no table cell holding the value %q", value)
	}
}

// operatorWords names the operand kinds as ADR 0049's table words them.
var operatorWords = map[pdfValueKind]string{
	pdfValueInteger: "integer",
	pdfValueDecimal: "decimal",
	pdfValueName:    "name",
	pdfValueString:  "string",
	pdfValueDict:    "dictionary",
}

// TestContentStreamOperatorTableIsTheADRs pins the operator table's keys and
// operand shapes against ADR 0049's amended set, which is exactly what the writer
// may emit: nineteen operators (ADR 0049's sixteen plus BDC, BMC and EMC), no
// more and no fewer, and the two number kinds kept apart.
//
// Criterion (PRD #584 milestone 1b, Unit): the test-only reader's operator table
// is exactly ADR 0049's amended set, each with its operand shape, and nothing
// else: BT, ET, q, Q, f, S, h and EMC with no operand; Tf with a font resource
// name and an integer; Tm with six integers; Tj with a literal string; re with
// four integers; w with one decimal; rg and RG with three decimals; m and l with
// two decimals; BDC with a name and a property-list dictionary; BMC with a name.
// G, milestone 1's grey operator, is gone.
func TestContentStreamOperatorTableIsTheADRs(t *testing.T) {
	t.Parallel()

	want := map[string]string{
		"q":   "",
		"Q":   "",
		"h":   "",
		"f":   "",
		"S":   "",
		"BT":  "",
		"ET":  "",
		"w":   "decimal",
		"rg":  "decimal decimal decimal",
		"RG":  "decimal decimal decimal",
		"re":  "integer integer integer integer",
		"m":   "decimal decimal",
		"l":   "decimal decimal",
		"Tf":  "name integer",
		"Tm":  "integer integer integer integer integer integer",
		"Tj":  "string",
		"BDC": "name dictionary",
		"BMC": "name",
		"EMC": "",
	}

	if len(pdfContentOperators) != len(want) {
		keys := make([]string, 0, len(pdfContentOperators))
		for operator := range pdfContentOperators {
			keys = append(keys, operator)
		}

		slices.Sort(keys)

		t.Fatalf("the operator table holds %d operators (%s), want ADR 0049's sixteen plus BDC, BMC and EMC",
			len(pdfContentOperators), strings.Join(keys, " "))
	}

	for operator, shape := range pdfContentOperators {
		wantShape, ok := want[operator]
		if !ok {
			t.Errorf("the operator table holds %q, which ADR 0049's amended set does not", operator)

			continue
		}

		words := make([]string, 0, len(shape))
		for _, kind := range shape {
			words = append(words, operatorWords[kind])
		}

		if got := strings.Join(words, " "); got != wantShape {
			t.Errorf("the operator %s takes %q, want %q", operator, got, wantShape)
		}
	}
}

// TestReaderRejectsWhatTheOperatorTableDoesNotHold feeds hand-written content
// streams through the reader the invariants use and requires every one of them to
// fail: an operator outside the table, an operand of the wrong number or shape, a
// number without its written form, and a colour outside 0.000 to 1.000. For every
// unlisted operator it also requires the refusal to name the operator, so the
// stream cannot pass for a syntax error of the case's own making.
//
// Criterion (PRD #584 milestone 1b, Unit): a content stream built in-test with an
// operator outside the table fails the reader, for each of G, g, k, K, B, b, c, v,
// y, F, f*, W, n, J, j, d, cs, scn, sh, gs, Do, BI, TJ, ' and "; so does a listed
// operator with an operand of the wrong shape (an integer for rg, a decimal for
// re, a missing or an extra operand), a signed or exponent number, and a colour
// component above 1.000.
func TestReaderRejectsWhatTheOperatorTableDoesNotHold(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stream string
		// unlisted is the operator the stream uses outside the table, when the
		// case is one; the refusal has to name it.
		unlisted string
	}{
		// ADR 0049's amended set, one case per operator of the PRD's list that is
		// outside it, in the order the PRD gives them.
		{name: "milestone 1's grey operator G", stream: "q 0.500 G Q", unlisted: "G"},
		{name: "the grey fill operator g", stream: "q 0.500 g Q", unlisted: "g"},
		{name: "the CMYK fill operator k", stream: "q 0.043 0.165 0.400 0.000 k Q", unlisted: "k"},
		{name: "the CMYK stroke operator K", stream: "q 0.043 0.165 0.400 0.000 K Q", unlisted: "K"},
		{name: "the fill-and-stroke operator B", stream: "q 10 10 100 100 re B Q", unlisted: "B"},
		{name: "the close-fill-and-stroke operator b", stream: "q 10 10 100 100 re b Q", unlisted: "b"},
		{name: "the curve operator c", stream: "q 0.000 0.000 m 1.000 1.000 2.000 2.000 3.000 3.000 c S Q", unlisted: "c"},
		{name: "the curve operator v", stream: "q 0.000 0.000 m 1.000 1.000 2.000 2.000 v S Q", unlisted: "v"},
		{name: "the curve operator y", stream: "q 0.000 0.000 m 1.000 1.000 2.000 2.000 y S Q", unlisted: "y"},
		{name: "the obsolete fill operator F", stream: "q 10 10 100 100 re F Q", unlisted: "F"},
		{name: "the even-odd fill operator f*", stream: "q 10 10 100 100 re f* Q", unlisted: "f*"},
		{name: "the clipping operator W", stream: "q 10 10 100 100 re W n Q", unlisted: "W"},
		{name: "the no-op path operator n", stream: "q 10 10 100 100 re n Q", unlisted: "n"},
		{name: "the line cap operator J", stream: "q 1 J Q", unlisted: "J"},
		{name: "the line join operator j", stream: "q 1 j Q", unlisted: "j"},
		{name: "the dash operator d", stream: "q d Q", unlisted: "d"},
		{name: "the colour space operator cs", stream: "q /DeviceRGB cs Q", unlisted: "cs"},
		{name: "the colour operator scn", stream: "q 0.500 0.500 0.500 scn Q", unlisted: "scn"},
		{name: "the shading operator sh", stream: "q sh Q", unlisted: "sh"},
		{name: "the graphics state operator gs", stream: "q gs Q", unlisted: "gs"},
		{name: "the XObject operator Do", stream: "q Do Q", unlisted: "Do"},
		{name: "the inline image operator BI", stream: "q BI Q", unlisted: "BI"},
		{name: "the unlisted text operator TJ", stream: "BT /F1 8 Tf 1 0 0 1 50 700 Tm (a) TJ ET", unlisted: "TJ"},
		{name: "the unlisted text operator '", stream: "BT /F1 8 Tf 1 0 0 1 50 700 Tm (a) ' ET", unlisted: "'"},
		{name: "the unlisted text operator \"", stream: "BT /F1 8 Tf 1 0 0 1 50 700 Tm 1.000 1.000 (a) \" ET", unlisted: "\""},
		{name: "a missing operand of rg", stream: "q 0.500 0.500 rg Q"},
		{name: "an extra operand of rg", stream: "q 0.500 0.500 0.500 0.500 rg Q"},
		{name: "a missing operand of m", stream: "q 1.000 m 2.000 3.000 l S Q"},
		{name: "an integer for rg's decimal", stream: "q 1 1 1 rg Q"},
		{name: "a decimal for re's integer", stream: "q 10.000 20.000 30.000 40.000 re f Q"},
		{name: "a signed number", stream: "q -1.000 0.500 0.500 rg Q"},
		{name: "a number with an exponent", stream: "q 1e3 0.500 0.500 rg Q"},
		{name: "a decimal of two places", stream: "q 0.50 0.500 0.500 rg Q"},
		{name: "a colour component above 1.000", stream: "q 1.001 0.500 0.500 rg Q"},
		{name: "a stroking colour component above 1.000", stream: "q 0.500 0.500 1.001 RG Q"},
		{name: "a path coordinate beyond the page", stream: "q 596.000 20.000 m 30.000 40.000 l S Q"},
		{name: "a font outside F1 to F3", stream: "BT /F4 8 Tf ET"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			err := checkContentStream(test.stream)
			if err == nil {
				t.Errorf("the reader accepted the content stream %q, want it refused", test.stream)

				return
			}

			t.Logf("refused: %v", err)

			if test.unlisted == "" {
				return
			}

			if want := fmt.Sprintf("the operator %q", test.unlisted); !strings.Contains(err.Error(), want) {
				t.Errorf("the reader refused the stream %q without naming the unlisted operator %q, so it is refused for its syntax, not for the operator: %v",
					test.stream, test.unlisted, err)
			}
		})
	}
}

// TestReaderAcceptsEveryOperatorOfTheTable is the positive case: a content stream
// holding all nineteen operators (ADR 0049's sixteen plus BDC, BMC and EMC), each
// with the operands its row gives, passes, and the reader reads what it draws —
// the colour of a fill and of a stroke, a path's subpaths, a rectangle's box,
// the colour a run is drawn in and the marked-content sequence that tags it.
func TestReaderAcceptsEveryOperatorOfTheTable(t *testing.T) {
	t.Parallel()

	stream := strings.Join([]string{
		"q",
		"/Artifact BMC",
		"0.500 w",
		"0.078 0.129 0.239 RG",
		"0.078 0.129 0.239 rg",
		"50 100 495 0 re",
		"S",
		"50 100 495 20 re",
		"f",
		"50.000 100.000 m",
		"60.000 110.000 l",
		"70.000 100.000 l",
		"h",
		"S",
		"EMC",
		"/H1 << /MCID 0 >> BDC",
		"BT",
		"/F1 9 Tf",
		"1 0 0 1 50 700 Tm",
		"(hello) Tj",
		"ET",
		"EMC",
		"Q",
	}, "\n")

	if err := checkContentStream(stream); err != nil {
		t.Fatalf("the reader refused a content stream holding every operator of the table: %v\n%s", err, stream)
	}

	// The reader parses a stream it accepts, and fails the test on a departure, so
	// the drawing it reads is the one the checks of this package measure.
	file := openTestPDF(t, buildPagePDF(t, stream))

	if len(file.pages) != 1 {
		t.Fatalf("the file has %d pages, want the one its content stream draws", len(file.pages))
	}

	page := file.pages[0]

	if len(page.colours) != 2 {
		t.Fatalf("the page sets %d colours, want the two the stream gives", len(page.colours))
	}

	ink := pdfRGB{78, 129, 239}
	if page.colours[0] != ink || page.colours[1] != ink {
		t.Errorf("the page's colours are %v, want the ink %v twice", page.colours, ink)
	}

	if len(page.shapes) != 3 {
		t.Fatalf("the page draws %d shapes, want the rule, the fill and the closed path", len(page.shapes))
	}

	if rule := page.shapes[0]; rule.Op != "S" || rule.Width != 500 || rule.Stroke != ink || rule.Box != (pdfBox{X: 50000, Y: 100000, W: 495000, H: 0}) {
		t.Errorf("the first shape is %+v, want the 0.5 pt ink rule from (50, 100) pt, 495 pt long", rule)
	}

	if fill := page.shapes[1]; fill.Op != "f" || fill.Fill != ink || fill.Box.H != 20000 {
		t.Errorf("the second shape is %+v, want the 20 pt tall ink fill", fill)
	}

	if icon := page.shapes[2]; icon.Op != "S" || len(icon.Subpaths) != 1 || !icon.Subpaths[0].Closed || len(icon.Subpaths[0].Points) != 3 {
		t.Errorf("the third shape is %+v, want the closed three-point path", icon)
	}

	if len(page.runs) != 1 {
		t.Fatalf("the page draws %d runs, want the one Tj", len(page.runs))
	}

	if run := page.runs[0]; run.Text != "hello" || run.Colour != ink || run.Font != "F1" || run.Size != 9 ||
		run.Tag != "H1" || !run.HasMCID || run.MCID != 0 || run.Artifact {
		t.Errorf("the run is %+v, want %q in the ink colour, /F1 at 9 pt, tagged /H1 with MCID 0", run, "hello")
	}

	if len(page.mcids) != 1 || page.mcids[0] != 0 {
		t.Errorf("the page's MCIDs are %v, want [0]", page.mcids)
	}

	if got := page.mcidTags; len(got) != 1 || got[0] != "H1" {
		t.Errorf("the page's MCID tags are %v, want MCID 0 /H1", got)
	}

	if len(page.markedNames) != 3 {
		t.Errorf("the page's marked-content names are %v, want the BMC tag /Artifact, the BDC tag /H1 and the property name /MCID", page.markedNames)
	}

	for _, name := range []string{"Artifact", "H1", "MCID"} {
		if !page.markedNames[name] {
			t.Errorf("the page's marked-content names %v miss /%s", page.markedNames, name)
		}
	}
}

// invariantFailure is what a recordingTB's Fatalf panics with: a real
// testing.T's Fatalf stops the check at once, and a recorder stops it the same
// way.
type invariantFailure struct{}

// recordingTB records the failures an invariant check reports instead of
// failing the test that runs it.
type recordingTB struct{ failures []string }

func (r *recordingTB) Helper() {}

func (r *recordingTB) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func (r *recordingTB) Fatalf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
	panic(invariantFailure{})
}

// recordInvariantFailures runs a check against a recorder and returns the
// failures it reported.
func recordInvariantFailures(run func(tb invariantReporter)) []string {
	var recorder recordingTB

	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(invariantFailure); !ok {
					panic(r)
				}
			}
		}()

		run(&recorder)
	}()

	return recorder.failures
}

// TestCheckBannedNamesRejectsAMarkedContentTag pins that the banned-name scan
// covers the BDC tag itself, not only its property dictionary: a content stream
// that marks content with a banned tag name must fail checkBannedNames.
func TestCheckBannedNamesRejectsAMarkedContentTag(t *testing.T) {
	t.Parallel()

	file := openTestPDF(t, buildPagePDF(t, "/JavaScript << /MCID 0 >> BDC\nEMC"))

	failures := recordInvariantFailures(func(tb invariantReporter) { checkBannedNames(tb, file) })
	if len(failures) == 0 {
		t.Fatal("checkBannedNames accepted a content stream whose BDC tag is /JavaScript, want it refused")
	}

	if !strings.Contains(failures[0], "/JavaScript") {
		t.Errorf("checkBannedNames failed with %q, want it to name the banned name /JavaScript", failures[0])
	}
}

// TestCheckStructureTreeRejectsAMismatchedEmptySequence pins that the BDC tag
// of every MCID a structure element references equals the element's /S even
// when the sequence draws no text: an empty /Link sequence referenced by a /TD
// element must fail checkStructureTree.
func TestCheckStructureTreeRejectsAMismatchedEmptySequence(t *testing.T) {
	t.Parallel()

	file := openTestPDF(t, buildTaggedPDF(t,
		"/Link << /MCID 0 >> BDC\nEMC",
		[]string{"<< /Type /StructElem /S /TD /P 7 0 R /Pg 3 0 R /K 0 >>"},
		"8 0 R", "8 0 R"))

	if tag := file.pages[0].mcidTags[0]; tag != "Link" {
		t.Fatalf("the page's MCID 0 tag is %q, want /Link", tag)
	}

	failures := recordInvariantFailures(func(tb invariantReporter) { checkStructureTree(tb, file) })
	if len(failures) == 0 {
		t.Fatal("checkStructureTree accepted an empty /Link sequence referenced by a /TD element, want it to require the BDC tag to equal the element's /S")
	}

	if !strings.Contains(failures[0], "/Link") || !strings.Contains(failures[0], "/TD") {
		t.Errorf("checkStructureTree failed with %q, want it to name the /Link tag and the /TD element", failures[0])
	}
}

// TestCheckStructureTreeRejectsASharedMCID pins that an MCID referenced by two
// structure elements produces exactly one report naming the count, with no
// duplicate from the per-reference pass.
func TestCheckStructureTreeRejectsASharedMCID(t *testing.T) {
	t.Parallel()

	file := openTestPDF(t, buildTaggedPDF(t,
		"/P << /MCID 0 >> BDC\nEMC",
		[]string{
			"<< /Type /StructElem /S /P /P 7 0 R /Pg 3 0 R /K 0 >>",
			"<< /Type /StructElem /S /P /P 7 0 R /Pg 3 0 R /K 0 >>",
		},
		"8 0 R 9 0 R", "8 0 R"))

	failures := recordInvariantFailures(func(tb invariantReporter) { checkStructureTree(tb, file) })
	if len(failures) != 1 {
		t.Fatalf("checkStructureTree reported %d failures %q, want exactly one naming the shared MCID", len(failures), failures)
	}

	if !strings.Contains(failures[0], "referenced by 2 structure elements") {
		t.Errorf("checkStructureTree failed with %q, want it to name the count of referencing structure elements", failures[0])
	}
}

// TestCheckStreamFiltersRejectsDisallowedStreams pins the stream invariant's
// negative cases: a /Filter on a content stream, the metadata stream or any
// other stream that is no /FontFile2; a /FontFile2 entry outside a
// /FontDescriptor; and a stream dictionary key outside its allowed set (/F or
// /DecodeParms, on every kind of stream). Each row plants the departure in a
// page file and requires checkStreamFilters to name the object.
func TestCheckStreamFiltersRejectsDisallowedStreams(t *testing.T) {
	t.Parallel()

	const content = "BT /F1 10 Tf 1 0 0 1 50 700 Tm (Hello) Tj ET\n"
	programs := pdfreport.FontPrograms()

	tests := []struct {
		name  string
		build func() []string
		want  []string
	}{
		{
			name: "a content stream with a /Filter",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[4] = testStreamBody("/Filter [/ASCII85Decode]", content)
				return objects
			},
			want: []string{"object 5", "/Filter"},
		},
		{
			name: "the metadata stream with a /Filter",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[14] = testStreamBody("/Type /Metadata /Subtype /XML /Filter [/ASCII85Decode]", testMetadataStream)
				return objects
			},
			want: []string{"object 15", "/Filter"},
		},
		{
			name: "a stream that is no /FontFile2 with a /Filter",
			build: func() []string {
				objects := pagePDFObjects(content)
				return append(objects, testStreamBody("/Filter [/ASCII85Decode]", "placeholder"))
			},
			want: []string{"object 16", "/Filter"},
		},
		{
			name: "/FontFile2 on an object that is no /FontDescriptor",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[0] = strings.Replace(objects[0], "/Type /Catalog", "/Type /Catalog /FontFile2 12 0 R", 1)
				return objects
			},
			want: []string{"object 1", "/FontFile2"},
		},
		{
			name: "a content stream with /F",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[4] = testStreamBody("/F 1", content)
				return objects
			},
			want: []string{"object 5", "/F"},
		},
		{
			name: "a content stream with /DecodeParms",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[4] = testStreamBody("/DecodeParms << >>", content)
				return objects
			},
			want: []string{"object 5", "/DecodeParms"},
		},
		{
			name: "a /FontFile2 stream with /F",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[11] = testStreamBody(fmt.Sprintf("/Length1 %d /Filter [/ASCII85Decode /FlateDecode] /F 1", programs[0].Length1), programs[0].FontFile)
				return objects
			},
			want: []string{"object 12", "/F"},
		},
		{
			name: "a /FontFile2 stream with /DecodeParms",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[11] = testStreamBody(fmt.Sprintf("/Length1 %d /Filter [/ASCII85Decode /FlateDecode] /DecodeParms << >>", programs[0].Length1), programs[0].FontFile)
				return objects
			},
			want: []string{"object 12", "/DecodeParms"},
		},
		{
			name: "the metadata stream with /F",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[14] = testStreamBody("/Type /Metadata /Subtype /XML /F 1", testMetadataStream)
				return objects
			},
			want: []string{"object 15", "/F"},
		},
		{
			name: "the metadata stream with /DecodeParms",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[14] = testStreamBody("/Type /Metadata /Subtype /XML /DecodeParms << >>", testMetadataStream)
				return objects
			},
			want: []string{"object 15", "/DecodeParms"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			file := openTestPDF(t, assemblePDF(t, tc.build()))

			failures := recordInvariantFailures(func(tb invariantReporter) { checkStreamFilters(tb, file) })
			if len(failures) == 0 {
				t.Fatalf("checkStreamFilters accepted %s, want it refused", tc.name)
			}

			for _, want := range tc.want {
				if !strings.Contains(failures[0], want) {
					t.Errorf("checkStreamFilters failed with %q, want it to name %q", failures[0], want)
				}
			}
		})
	}
}

// checkTaggedPDF checks every structural invariant of the tagged PDF (PRD #891
// milestone 2): the catalog declares the document tagged, English and with a
// structure tree; every page names its structure parents and standard tab order;
// every text-showing operator is inside one marked-content sequence and every
// shape inside an /Artifact; and the structure tree holds the report's logical
// structure in reading order, with a well-formed ParentTree.
func checkTaggedPDF(tb testing.TB, file *testPDF) {
	tb.Helper()

	checkTaggedCatalog(tb, file)
	checkTaggedPages(tb, file)
	checkMarkedContent(tb, file)
	checkStructureTree(tb, file)
}

// checkTaggedCatalog checks the catalog keys a tagged PDF needs: /MarkInfo with
// /Marked true, /Lang (en-GB), /StructTreeRoot and /ViewerPreferences with
// /DisplayDocTitle true.
func checkTaggedCatalog(tb testing.TB, file *testPDF) {
	tb.Helper()

	root := file.trailer.mustRef(tb, "the trailer", "Root")
	catalog := file.object(tb, root).dict

	markInfo := catalog.mustDict(tb, "the catalog", "MarkInfo")
	if !markInfo.mustBool(tb, "the catalog's /MarkInfo", "Marked") {
		tb.Errorf("pdf: the catalog's /MarkInfo /Marked is false, want true: the file must declare itself tagged")
	}

	if lang := catalog.mustString(tb, "the catalog", "Lang"); lang != "en-GB" {
		tb.Errorf("pdf: the catalog's /Lang is %q, want (en-GB)", lang)
	}

	structRef := catalog.mustRef(tb, "the catalog", "StructTreeRoot")
	mustType(tb, file.object(tb, structRef), "StructTreeRoot")

	viewer := catalog.mustDict(tb, "the catalog", "ViewerPreferences")
	if !viewer.mustBool(tb, "the catalog's /ViewerPreferences", "DisplayDocTitle") {
		tb.Errorf("pdf: the catalog's /ViewerPreferences /DisplayDocTitle is false, want true")
	}
}

// checkTaggedPages checks every page's tagging keys: /StructParents with a
// distinct value in page order, and /Tabs /S.
func checkTaggedPages(tb testing.TB, file *testPDF) {
	tb.Helper()

	seen := make(map[int]bool, len(file.pages))
	previous := -1

	for index, page := range file.pages {
		owner := fmt.Sprintf("page %d", index+1)
		obj := file.object(tb, page.num).dict

		parents := obj.mustNumber(tb, owner, "StructParents")
		if parents < 0 {
			tb.Errorf("pdf: page %d's /StructParents is %d, want a non-negative integer", index+1, parents)
		}

		if seen[parents] {
			tb.Errorf("pdf: page %d's /StructParents %d is repeated: every page's key must be distinct", index+1, parents)
		}

		if index > 0 && parents <= previous {
			tb.Errorf("pdf: page %d's /StructParents is %d after page %d's %d, want the keys in page order",
				index+1, parents, index, previous)
		}

		seen[parents] = true
		previous = parents

		if tabs := obj.mustName(tb, owner, "Tabs"); tabs != "S" {
			tb.Errorf("pdf: page %d's /Tabs is /%s, want /S", index+1, tabs)
		}
	}
}

// checkMarkedContent checks that every text-showing operator is inside exactly
// one marked-content sequence, that every text run inside an artifact is in a
// pagination artifact (/Artifact << /Type /Pagination >> BDC), that every shape
// is inside an /Artifact sequence, and that the page's sequences are balanced
// and unnested (the reader refuses unbalanced or nested sequences).
func checkMarkedContent(tb testing.TB, file *testPDF) {
	tb.Helper()

	for index, page := range file.pages {
		for _, run := range page.runs {
			switch {
			case run.Artifact:
				if !run.Pagination {
					tb.Errorf("pdf: page %d draws the text %s inside an /Artifact sequence that is not a pagination artifact: text artifacts must be /Artifact << /Type /Pagination >> BDC, and shapes are the only /Artifact BMC",
						index+1, shortened(run.Text))
				}
			case run.HasMCID && run.Tag != "" && run.Tag != "Artifact":
				// Tagged content, inside a /<Tag> << /MCID n >> BDC sequence.
			default:
				tb.Errorf("pdf: page %d draws the text %s outside any marked-content sequence: every text-showing operator must be inside a /<Tag> << /MCID n >> BDC ... EMC sequence or a pagination artifact",
					index+1, shortened(run.Text))
			}
		}

		for _, shape := range page.shapes {
			if !shape.Artifact {
				tb.Errorf("pdf: page %d draws the %s shape at x %s pt, y %s pt outside an /Artifact sequence: every path-painting operator must be inside one",
					index+1, shape.Op, points(shape.Box.X), points(shape.Box.Y))
			}
		}
	}
}

// writerStructTypes is the fixed set of structure types the writer emits:
// Document, P, H1 to H3, L, LI, Lbl, LBody, Table, TR, TH, TD and Span. A tagged
// PDF may not use a private type without a role map, and the PRD fixes these
// standard types only, so no /RoleMap is written.
var writerStructTypes = map[string]bool{
	"Document": true, "P": true,
	"H1": true, "H2": true, "H3": true,
	"L": true, "LI": true, "Lbl": true, "LBody": true,
	"Table": true, "TR": true, "TH": true, "TD": true,
	"Span": true,
}

// checkStructureTree checks the structure tree's invariants: standard types and
// no /RoleMap; heading levels H1 to H3 without skips; tables and lists shaped as
// the PRD requires; every MCID referenced by exactly one structure element and
// listed in its page's ParentTree entry in MCID order; no empty or unreachable
// structure element; and every piece of non-artifact text in exactly one
// structure element.
func checkStructureTree(tb invariantReporter, file *testPDF) {
	tb.Helper()

	tree := file.structTree
	if tree == nil {
		tb.Fatalf("pdf: the file has no structure tree: the catalog names no /StructTreeRoot with /StructElem objects")
		return
	}

	names := make(map[string]bool)
	collectNames(file.trailer, names)
	for _, obj := range file.order {
		collectNames(obj.dict, names)
	}

	if names["RoleMap"] {
		tb.Errorf("pdf: the structure tree holds a /RoleMap, want standard structure types only with no role map")
	}

	if len(tree.elems) == 0 {
		tb.Fatalf("pdf: the structure tree holds no /StructElem objects")
	}

	if tree.parentTreeNextKey != len(file.pages) {
		tb.Errorf("pdf: the structure tree root's /ParentTreeNextKey is %d, want the page count %d",
			tree.parentTreeNextKey, len(file.pages))
	}

	pageByObj := make(map[int]int, len(file.pages))
	for index, page := range file.pages {
		pageByObj[page.num] = index
	}

	mcidRefs := make(map[int]map[int][]int)
	for _, elem := range tree.elems {
		for _, kid := range elem.kids {
			if !kid.isMCID() {
				continue
			}

			pageIndex, ok := structKidPage(file, elem, kid)
			if !ok {
				tb.Errorf("pdf: structure element %d's MCID %d has no /Pg page to resolve to", elem.num, kid.mcid)

				continue
			}

			if mcidRefs[pageIndex] == nil {
				mcidRefs[pageIndex] = make(map[int][]int)
			}

			mcidRefs[pageIndex][kid.mcid] = append(mcidRefs[pageIndex][kid.mcid], elem.num)
		}
	}

	visited := make(map[int]bool, len(tree.elems))
	headingSeen := false
	previousLevel := 0

	var walk func(kid pdfStructKid, depth, expectedParent int)

	walk = func(kid pdfStructKid, depth, expectedParent int) {
		if !kid.isElem {
			return
		}

		elem := tree.elems[kid.elemNum]
		if elem == nil {
			tb.Errorf("pdf: the structure tree names object %d, which is no /StructElem", kid.elemNum)

			return
		}

		if visited[elem.num] {
			tb.Errorf("pdf: structure element %d appears more than once in the structure tree", elem.num)

			return
		}

		visited[elem.num] = true

		if elem.parent != expectedParent {
			tb.Errorf("pdf: structure element %d (/%s) has /P %d, want its actual parent %d",
				elem.num, elem.role, elem.parent, expectedParent)
		}

		if !writerStructTypes[elem.role] {
			tb.Errorf("pdf: structure element %d has the type /%s, outside the writer's fixed set (Document, P, H1 to H3, L, LI, Lbl, LBody, Table, TR, TH, TD, Span)", elem.num, elem.role)
		}

		if elem.role == "H" {
			tb.Errorf("pdf: structure element %d uses /H; headings are numbered H1 to H3", elem.num)
		}

		if level := headingLevel(elem.role); level > 0 {
			switch {
			case level > 3:
				tb.Errorf("pdf: structure element %d is the heading /%s; headings are H1 to H3", elem.num, elem.role)
			case !headingSeen:
				if level != 1 {
					tb.Errorf("pdf: the first heading is /%s (element %d), want H1", elem.role, elem.num)
				}

				headingSeen = true
				previousLevel = level
			case level > previousLevel+1:
				tb.Errorf("pdf: heading /%s (element %d) follows /H%d, skipping a level: headings never skip a level going down",
					elem.role, elem.num, previousLevel)

				previousLevel = level
			default:
				previousLevel = level
			}
		}

		if len(elem.kids) == 0 {
			tb.Errorf("pdf: structure element %d (/%s) is empty: every structure element holds an MCID or child structure elements", elem.num, elem.role)
		}

		switch elem.role {
		case "Table":
			checkTableElem(tb, tree, elem)
		case "L":
			checkListElem(tb, tree, elem)
		}

		for _, child := range elem.kids {
			if child.isElem {
				walk(child, depth+1, elem.num)
			}
		}
	}

	for _, kid := range tree.top {
		walk(kid, 0, tree.rootNum)
	}

	if len(visited) != len(tree.elems) {
		var missing []int

		for num := range tree.elems {
			if !visited[num] {
				missing = append(missing, num)
			}
		}

		slices.Sort(missing)

		tb.Errorf("pdf: the structure tree holds %d unreachable /StructElem object(s) %v: every element must be reachable from /StructTreeRoot, and a measuring pass must never add elements",
			len(missing), missing)
	}

	usedKeys := make(map[int]bool, len(file.pages))

	for pageIndex, page := range file.pages {
		if !page.hasStructParents {
			tb.Errorf("pdf: page %d has no /StructParents key", pageIndex+1)

			continue
		}

		usedKeys[page.structParents] = true

		for mcid, value := range page.mcids {
			if value != mcid {
				tb.Errorf("pdf: page %d opens MCID %d at position %d, want MCIDs 0..n-1 in content-stream order",
					pageIndex+1, value, mcid)
			}
		}

		refs := mcidRefs[pageIndex]

		for _, mcid := range page.mcids {
			if len(refs[mcid]) != 1 {
				tb.Errorf("pdf: page %d's MCID %d is referenced by %d structure elements (%v), want exactly one",
					pageIndex+1, mcid, len(refs[mcid]), refs[mcid])
			}
		}

		mcids := make([]int, 0, len(refs))
		for mcid := range refs {
			mcids = append(mcids, mcid)
		}

		slices.Sort(mcids)

		for _, mcid := range mcids {
			elems := refs[mcid]

			if mcid < 0 || mcid >= len(page.mcids) {
				tb.Errorf("pdf: a structure element references MCID %d on page %d, whose content stream opens no such marked-content sequence",
					mcid, pageIndex+1)

				continue
			}

			if len(elems) != 1 {
				continue
			}

			elem := tree.elems[elems[0]]
			if elem == nil {
				continue
			}

			tag, ok := page.mcidTags[mcid]
			if !ok {
				tb.Errorf("pdf: page %d's MCID %d has no marked-content tag in its content stream, want its element's /S /%s",
					pageIndex+1, mcid, elem.role)

				continue
			}

			if tag != elem.role {
				tb.Errorf("pdf: page %d's MCID %d is drawn inside /%s, but belongs to structure element %d (/%s): every content-stream BDC tag must equal its element's /S, even for a sequence that draws no text",
					pageIndex+1, mcid, tag, elem.num, elem.role)
			}
		}

		entry, ok := tree.parentNums[page.structParents]
		if !ok {
			tb.Errorf("pdf: the ParentTree holds no entry for page %d's /StructParents key %d", pageIndex+1, page.structParents)

			continue
		}

		if len(entry) != len(page.mcids) {
			tb.Errorf("pdf: the ParentTree entry for page %d (key %d) holds %d structure element(s), want its %d MCIDs",
				pageIndex+1, page.structParents, len(entry), len(page.mcids))
		}

		for mcid := range min(len(entry), len(page.mcids)) {
			if len(refs[mcid]) == 1 && entry[mcid] != refs[mcid][0] {
				tb.Errorf("pdf: the ParentTree entry for page %d at index %d names structure element %d, want %d (the element referencing its MCID %d)",
					pageIndex+1, mcid, entry[mcid], refs[mcid][0], mcid)
			}

			if _, ok := tree.elems[entry[mcid]]; !ok {
				tb.Errorf("pdf: the ParentTree entry for page %d at index %d names object %d, which is no /StructElem",
					pageIndex+1, mcid, entry[mcid])
			}
		}

		for _, run := range page.runs {
			if run.Artifact {
				continue
			}

			if !run.HasMCID {
				continue
			}

			if len(refs[run.MCID]) != 1 {
				tb.Errorf("pdf: page %d draws the text %s with MCID %d, which is in %d structure elements, want exactly one",
					pageIndex+1, shortened(run.Text), run.MCID, len(refs[run.MCID]))
			}
		}
	}

	for key := range tree.parentNums {
		if !usedKeys[key] {
			tb.Errorf("pdf: the ParentTree holds key %d, which no page's /StructParents names", key)
		}
	}
}

// structKidPage returns the page index a structure element's MCID kid refers to.
func structKidPage(file *testPDF, elem *pdfStructElem, kid pdfStructKid) (int, bool) {
	pageObj := 0

	switch {
	case kid.hasPage:
		pageObj = kid.page
	case elem.hasPage:
		pageObj = elem.page
	}

	for index, page := range file.pages {
		if page.num == pageObj {
			return index, true
		}
	}

	return -1, false
}

// isMCID reports whether the structure kid is a marked-content identifier.
func (k pdfStructKid) isMCID() bool { return !k.isElem }

// headingLevel returns the level of a numbered heading H1 to H6, and 0 for any
// other structure type.
func headingLevel(role string) int {
	if len(role) == 2 && role[0] == 'H' && role[1] >= '1' && role[1] <= '6' {
		return int(role[1] - '0')
	}

	return 0
}

// structElemScope returns the scope a structure element's /A attributes give it.
func structElemScope(elem *pdfStructElem) (string, bool) {
	for _, attr := range elem.attrs {
		if value, ok := attr.get("Scope"); ok && value.kind == pdfValueName {
			return value.name, true
		}
	}

	return "", false
}

// checkTableElem checks a Table element: its rows are TR, each row's cells are
// TH or TD, every row has as many cells as the header row, the header row's
// cells are TH, and every TH has a /Scope of /Column or /Row.
func checkTableElem(tb invariantReporter, tree *pdfStructTree, elem *pdfStructElem) {
	tb.Helper()

	var rows []*pdfStructElem
	for _, kid := range elem.kids {
		if !kid.isElem {
			tb.Errorf("pdf: the /Table element %d holds MCID %d directly, want TR children", elem.num, kid.mcid)

			continue
		}

		row := tree.elems[kid.elemNum]
		if row == nil || row.role != "TR" {
			tb.Errorf("pdf: the /Table element %d holds /%s, want /TR", elem.num, structRole(tree, kid.elemNum))

			continue
		}

		rows = append(rows, row)
	}

	if len(rows) == 0 {
		tb.Errorf("pdf: the /Table element %d holds no /TR rows", elem.num)

		return
	}

	headerCells := -1

	for rowIndex, row := range rows {
		cells := 0

		for _, kid := range row.kids {
			if !kid.isElem {
				tb.Errorf("pdf: /TR element %d holds MCID %d directly, want TH or TD cells", row.num, kid.mcid)

				continue
			}

			cell := tree.elems[kid.elemNum]
			if cell == nil || (cell.role != "TH" && cell.role != "TD") {
				tb.Errorf("pdf: /TR element %d holds /%s, want /TH or /TD", row.num, structRole(tree, kid.elemNum))

				continue
			}

			cells++

			if rowIndex == 0 && cell.role != "TH" {
				tb.Errorf("pdf: the header row /TR element %d holds /%s, want /TH header cells", row.num, cell.role)
			}

			if cell.role == "TH" {
				scope, ok := structElemScope(cell)
				switch {
				case !ok:
					tb.Errorf("pdf: the /TH cell %d has no /Scope attribute", cell.num)
				case rowIndex == 0 && scope != "Column":
					tb.Errorf("pdf: the header-row /TH cell %d has /Scope /%s, want /Column", cell.num, scope)
				case scope != "Column" && scope != "Row":
					tb.Errorf("pdf: the /TH cell %d has /Scope /%s, want /Column or /Row", cell.num, scope)
				}
			}
		}

		if rowIndex == 0 {
			headerCells = cells

			if headerCells == 0 {
				tb.Errorf("pdf: the header row /TR element %d holds no cells", row.num)
			}
		} else if cells != headerCells {
			tb.Errorf("pdf: /TR element %d holds %d cell(s), but the header row holds %d: every row has as many cells as the header row",
				row.num, cells, headerCells)
		}
	}
}

// structRole returns the role of a structure element by object number, for a
// failure message.
func structRole(tree *pdfStructTree, num int) string {
	if elem := tree.elems[num]; elem != nil {
		return elem.role
	}

	return "?"
}

// checkListElem checks a list element: L > LI, and every LI holds one Lbl and
// one LBody in reading order.
func checkListElem(tb invariantReporter, tree *pdfStructTree, elem *pdfStructElem) {
	tb.Helper()

	items := 0

	for _, kid := range elem.kids {
		if !kid.isElem {
			tb.Errorf("pdf: the /L element %d holds MCID %d directly, want /LI children", elem.num, kid.mcid)

			continue
		}

		item := tree.elems[kid.elemNum]
		if item == nil || item.role != "LI" {
			tb.Errorf("pdf: the /L element %d holds /%s, want /LI", elem.num, structRole(tree, kid.elemNum))

			continue
		}

		items++
		lblIndex, bodyIndex := -1, -1

		for index, cell := range item.kids {
			if !cell.isElem {
				tb.Errorf("pdf: /LI element %d holds MCID %d directly, want /Lbl and /LBody", item.num, cell.mcid)

				continue
			}

			role := structRole(tree, cell.elemNum)

			switch role {
			case "Lbl":
				if lblIndex >= 0 {
					tb.Errorf("pdf: /LI element %d holds more than one /Lbl", item.num)
				}

				lblIndex = index
			case "LBody":
				if bodyIndex >= 0 {
					tb.Errorf("pdf: /LI element %d holds more than one /LBody", item.num)
				}

				bodyIndex = index
			default:
				tb.Errorf("pdf: /LI element %d holds /%s, want /Lbl and /LBody only", item.num, role)
			}
		}

		if lblIndex < 0 {
			tb.Errorf("pdf: /LI element %d holds no /Lbl", item.num)
		}

		if bodyIndex < 0 {
			tb.Errorf("pdf: /LI element %d holds no /LBody", item.num)
		}

		if lblIndex >= 0 && bodyIndex >= 0 && lblIndex > bodyIndex {
			tb.Errorf("pdf: /LI element %d draws its /LBody before its /Lbl, want Lbl then LBody", item.num)
		}
	}

	if items == 0 {
		tb.Errorf("pdf: the /L element %d holds no /LI items", elem.num)
	}
}

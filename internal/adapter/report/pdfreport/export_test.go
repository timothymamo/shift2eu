package pdfreport

import (
	"fmt"
	"strings"

	"github.com/timothymamo/shift2eu/internal/domain/assessment"
)

// EstimateCellWords is estimateCellSegs, for the tests: the text of a verdict's
// Monthly estimate cell, in the report's own words, so a test can pin the billed
// count and billed size wording of ADR 0055 without laying out a document.
func EstimateCellWords(size int, v assessment.Verdict) string {
	var b strings.Builder

	for _, s := range estimateCellSegs(size, v) {
		b.WriteString(s.text)
	}

	return b.String()
}

// PlanCellWords is planCellSegs, for the tests: the text of a verdict's Plan
// cell, in the report's own words, so a test can pin how a registry plan is shown
// by the GiB it includes (issue #557, ADR 0055) and how a plan from a tied
// offering names that offering, without laying out a document.
func PlanCellWords(size int, v assessment.Verdict) string {
	var b strings.Builder

	for _, s := range planCellSegs(size, v) {
		b.WriteString(s.text)
	}

	return b.String()
}

// The escaper and the literal string form are unexported: only the writer uses
// them, and no reporter port opens them. The black-box tests reach them through
// these aliases, which exist in test builds alone.

// EscapeValue is escapeValue, for the tests: the character-level escape of a
// value into the displayed ASCII/WinAnsi text, as the PRD's Characters section
// describes it.
var EscapeValue = escapeValue

// Decimal is decimal, for the tests: the writer's form of a coordinate in
// thousandths of a point, three decimal places and never a sign.
var Decimal = decimal

// PanicInLayout returns a reporter whose writer panics with value, so a
// black-box test can put a layout panic in front of a report's public render
// entry without an input that happens to reach one: the writer is the layout's
// last step (Reporter.layout calls the reporter's own write field, inside
// render's recovery), so Report and ReportComparison are entered and the whole
// report laid out before the panic is raised. The test checks that the entry
// recovers it and returns it as an error, which is what PRD #584's decision 10
// requires.
//
// The writer is a field of the returned reporter alone, so no package state is
// swapped: the tests that use such a reporter may run in parallel with every
// other test of the package.
func PanicInLayout(versionLine string, value any) *Reporter {
	r := New(versionLine)
	r.write = func([]*page) string { panic(value) }

	return r
}

// TextWidth is textWidth, for the tests: the width of text in the font resource
// fontName (F1, F2 or F3) at size points, in thousandths of a point, so a test
// can tell where a run the writer draws ends.
func TextWidth(fontName string, size int, text string) int {
	switch fontName {
	case helvetica.resourceName():
		return textWidth(helvetica, size, text)
	case helveticaBold.resourceName():
		return textWidth(helveticaBold, size, text)
	case courier.resourceName():
		return textWidth(courier, size, text)
	default:
		panic("pdfreport: TextWidth of the unknown font resource " + fontName)
	}
}

// TestFontProgram is one generated subset font program, as the writer embeds
// it: the test-only mirror of fontProgram, so a black-box test can pin the
// generated constants and read what the writer's PDF font objects must hold.
type TestFontProgram struct {
	// Resource is the font's resource name in a content stream: F1, F2 or F3.
	Resource string
	// BaseFont, Tag and FontFile are the generated fontProgram values of the
	// same names, FontFile ending in the ASCII85 ~> marker.
	BaseFont, Tag, FontFile string
	// Length1 is the raw decoded subset font length, the /FontFile2 /Length1.
	Length1 int
	// SHA256 is the raw subset font's lowercase hexadecimal SHA-256.
	SHA256 string
	// FontBBox is /FontBBox, and the rest are the /FontDescriptor values of the
	// same names; XHeight is program.xHeight.
	FontBBox                            [4]int
	Ascent, Descent, CapHeight, XHeight int
	ItalicAngle, StemV, Flags           int
	// Widths are the advance widths of bytes 0x20 to 0xFF, in thousandths of
	// the font size, 0 for a byte the writer never shows.
	Widths [224]int
}

// FontPrograms returns the three generated subset font programs in resource
// order: F1 (Arimo Regular), F2 (Arimo Bold) and F3 (Cousine Regular).
func FontPrograms() []TestFontProgram {
	program := func(resource string, p fontProgram) TestFontProgram {
		return TestFontProgram{
			Resource: resource, BaseFont: p.baseFont, Tag: p.tag, FontFile: p.fontFile,
			Length1: p.length1, SHA256: p.sha256, FontBBox: p.fontBBox,
			Ascent: p.ascent, Descent: p.descent, CapHeight: p.capHeight, XHeight: p.xHeight,
			ItalicAngle: p.italicAngle, StemV: p.stemV, Flags: p.flags, Widths: p.widths,
		}
	}

	return []TestFontProgram{
		program(helvetica.resourceName(), arimoRegularProgram),
		program(helveticaBold.resourceName(), arimoBoldProgram),
		program(courier.resourceName(), cousineRegularProgram),
	}
}

// WinAnsiCharacters returns, for every byte shownByte keeps, the byte and the
// Unicode rune a PDF reader shows for it under WinAnsiEncoding.
func WinAnsiCharacters() map[byte]rune {
	characters := make(map[byte]rune, 216)

	for c := 0x20; c <= 0x7E; c++ {
		characters[byte(c)] = rune(c)
	}

	for c := 0xA1; c <= 0xFF; c++ {
		if c != 0xAD {
			characters[byte(c)] = rune(c)
		}
	}

	for r, c := range winAnsiHigh {
		characters[c] = r
	}

	return characters
}

// PDFString is pdfString, for the tests: the value's PDF literal string form,
// including the outer parentheses.
var PDFString = pdfString

// The layout is unexported too: a black-box test reaches a document only
// through these hooks, which build one the way report.render does, draw into it
// and hand its pages back as plain values. A layout test can then put a kept
// heading chain and a block that outgrows the page together, which no report of
// today's data does, or a boxed section's header near the foot of a page.

// TestRun is one text run of a hand-built document.
type TestRun struct {
	// Font is the run's font resource name, without its slash: F1, F2 or F3.
	Font string
	// Size is the run's type size, in points.
	Size int
	// X and Y are the baseline's start, in points from the page's left and
	// bottom edges.
	X, Y int
	// Text is the text the run draws.
	Text string
	// Colour is the ink the run is drawn in, as its palette token's hex value,
	// such as "#14213d" for --ink, so a test can tell whether two heading lines
	// are drawn in the same ink.
	Colour string
}

// TestDocument is a document a layout test draws into directly.
type TestDocument struct{ doc *document }

// TestRect is one rectangle a page's path draws, in points from the page's left
// and bottom edges: a rule, a box's fill or left rule, a badge's fill.
type TestRect struct{ X, Y, W, H int }

// TestShape is one path a page fills or strokes, as a layout test sees it.
type TestShape struct {
	// Op is "f" for a fill or "S" for a stroke.
	Op string
	// Rects are the path's rectangles.
	Rects []TestRect
}

// headerBottom and footerTop are the page furniture's own edges, as
// report.render computes them: the header's last line ends at headerBottom and
// the footer's first line starts at footerTop, one line each in a report of
// today (report.go's headerBottom and footerTop, headerTop less the header's
// leadings and footerBase plus the version line's and the page number's).
const (
	headerBottom = headerTop - furnitureLeading
	footerTop    = footerBase + 2*furnitureLeading
)

// bodyTop and bodyBottom are the document's own edges, the document report.render
// builds for those furniture edges: the rule the header makes sits ruleGap/2
// below headerBottom and the rule the footer makes sits ruleGap/2 above
// footerTop, and the body keeps ruleGap/2 and bodyGap from each rule, so a page
// holds body lines only between them.
const (
	bodyTop    = headerBottom - ruleGap - bodyGap
	bodyBottom = footerTop + ruleGap + bodyGap
)

// BodyHeight is the room one page has for its body, in points: the distance from
// the document's top edge to its bottom edge, which is what a heading asks for
// room in. A heading whose own lines are taller than it, with the room kept under
// it, is a heading no page holds whole, which document.heading draws at its own
// size and shape over as many pages as its lines need (document.tallHeading).
func BodyHeight() int { return bodyTop - bodyBottom }

// BodyBottom is the document's bottom edge, in points from the page's bottom
// edge, as NewTestDocument gives it: the foot a page's body ends at.
func BodyBottom() int { return bodyBottom }

// BodyTop is the document's top edge, in points from the page's bottom edge, as
// NewTestDocument gives it: the head a page's body starts at, where the first
// line a fresh page takes stands.
func BodyTop() int { return bodyTop }

// BodyFootGap is the distance from a page's footer rule up to the document's
// bottom edge, in points, as report.render draws both: the rule sits ruleGap/2
// above footerTop and the body's edge ruleGap+bodyGap above it, so the gap is
// the rest of the rule's gap and the body's gap (layout.go's ruleGap and
// bodyGap). It is 17 pt today, and it follows the layout when either gap changes.
func BodyFootGap() int { return bodyBottom - (footerTop + ruleGap/2) }

// BodyTopGap is the distance from a page's header rule down to the document's
// top edge, in points, as report.render draws both: the rule sits ruleGap/2
// below headerBottom and the body's edge ruleGap+bodyGap below that, so the gap
// is the same rest of the rule's gap and the body's gap as BodyFootGap's.
func BodyTopGap() int { return (headerBottom - ruleGap/2) - bodyTop }

// KeepWithHeading is the room the writer keeps under a heading for the block
// that follows it, in points (layout.go's keepWithHeading, three body leadings).
func KeepWithHeading() int { return keepWithHeading }

// HeadingLeadings are the leadings the writer draws a heading's lines at, by
// type size: a level-1 heading at sectionSize each sectionLeading apart, a
// level-2 heading at subsectionSize each subLeading and a level-3 heading at
// blockSize each blockLeading (layout.go).
func HeadingLeadings() map[int]int {
	return map[int]int{
		sectionSize:    sectionLeading,
		subsectionSize: subLeading,
		blockSize:      blockLeading,
	}
}

// HeadingSizes are the type sizes the writer draws a heading's lines at: a
// level-1 heading at sectionSize, a level-2 heading at subsectionSize and a
// level-3 heading at blockSize (layout.go). Every other line of a report is
// smaller, so a test that reads a line's size this way cannot keep a heading
// size of its own: a change to the layout changes it too.
func HeadingSizes() []int { return []int{sectionSize, subsectionSize, blockSize} }

// HeadingRuleGap is the gap the writer leaves under a section heading's --ring
// rule, in points (layout.go's headingRuleGap).
func HeadingRuleGap() int { return headingRuleGap }

// BandBelow is the --surface-2 band's foot below a Resource details ID
// heading's text, in points (layout.go's bandBelow).
func BandBelow() int { return bandBelow }

// ContentWidth is the report's text column, in points, from the left margin to
// the right edge (layout.go's contentWidth).
func ContentWidth() int { return contentWidth }

// MarginLeft is the distance from a page's left edge to the text column, in
// points (layout.go's marginLeft).
func MarginLeft() int { return marginLeft }

// GoldRuleWidth is the width of the --gold rule at a per-target heading's left,
// and of the title band's and the banner's rule, in points (layout.go's
// goldRuleWidth).
func GoldRuleWidth() int { return goldRuleWidth }

// GoldRuleOffset is how far a per-target heading's text stands in from its
// --gold rule, in points (layout.go's goldRuleOffset).
func GoldRuleOffset() int { return goldRuleOffset }

// BandPad is how far a Resource details ID heading's text stands in from the
// left edge of its --surface-2 band, in points (layout.go's bandPad).
func BandPad() int { return bandPad }

// TitleSize is the type size of the report's title, in points (layout.go's
// titleSize).
func TitleSize() int { return titleSize }

// BodySize is the type size of the report's own words in the body, in points
// (layout.go's bodySize).
func BodySize() int { return bodySize }

// BodyLeading is the leading of a body line, in points (layout.go's
// bodyLeading).
func BodyLeading() int { return bodyLeading }

// FurnitureSize is the type size of the page's header and footer, of a tile's
// caption and of the banner's eyebrow, in points (layout.go's furnitureSize).
func FurnitureSize() int { return furnitureSize }

// HeadingSize is the type size of a heading of level 1, 2 or 3, in points
// (layout.go's sectionSize, subsectionSize and blockSize).
func HeadingSize(level int) int { return headingSize(level) }

// HeadingLeading is the leading a heading of level 1, 2 or 3 is drawn at, in
// points (layout.go's sectionLeading, subLeading and blockLeading), as
// draw.go's headingLeading gives it.
func HeadingLeading(level int) int { return headingLeading(level) }

// TableSize is the type size a table's cells, its header row included, are
// drawn in, in points (layout.go's tableSize).
func TableSize() int { return tableSize }

// NewTestDocument returns an empty document whose body has the report's own
// edges, as report.render gives it for a one-line header and a one-line version
// line: the page furniture is left out, so a page holds body lines only.
func NewTestDocument() *TestDocument {
	return &TestDocument{doc: newDocument(bodyTop, bodyBottom)}
}

// NewTestDocumentWithBody returns an empty document whose body is height points
// tall, from the report's own top edge down, so a layout test can draw into a
// page shorter than the report's own: the room a taller header, or a smaller
// page, leaves.
func NewTestDocumentWithBody(height int) *TestDocument {
	return &TestDocument{doc: newDocument(bodyTop, bodyTop-height)}
}

// StopAfterPages makes the document panic once it has drawn more than n pages,
// so a layout that keeps starting new pages fails the test that draws it instead
// of running until it exhausts the machine's memory. A test recovers the panic
// and reports it.
func (d *TestDocument) StopAfterPages(n int) {
	d.doc.onNewPage = func() {
		if len(d.doc.pages) > n {
			panic(fmt.Sprintf("pdfreport: the document drew more than %d pages and started one more", n))
		}
	}
}

// Body draws a paragraph of the report's own words in the body size.
func (d *TestDocument) Body(text string) {
	d.doc.body(words(helvetica, bodySize, text))
}

// ValueHeading draws a heading of level 1, 2 or 3 holding one value, so the
// number of lines it takes follows from the width of the value's escaped form
// alone, and it is kept with what follows it as a report's heading is.
func (d *TestDocument) ValueHeading(level int, raw string) {
	d.doc.section(level, value(headingSize(level), raw))
}

// TitleHeading draws a section heading of level 1, 2 or 3 the way report.title
// draws it: the report's own words in Helvetica-Bold in --accent under a --ring
// rule.
func (d *TestDocument) TitleHeading(level int, text string) {
	d.doc.title(level, text)
}

// TargetHeading draws a comparison's per-target heading the way comparison.go
// draws it: one value in --ink with a --gold rule at its left.
func (d *TestDocument) TargetHeading(raw string) {
	d.doc.styledSection(headingStyle{ink: inkColour, goldLeft: true}, 1, value(sectionSize, raw))
}

// IDHeading draws a Resource details block's heading the way details.go draws
// it: one value in --ink on a --surface-2 band, at the level writeVerdictDetails
// gives it (the report's level plus one).
func (d *TestDocument) IDHeading(level int, raw string) {
	d.doc.styledSection(headingStyle{ink: inkColour, band: true}, level, value(headingSize(level), raw))
}

// File returns the whole PDF of the pages drawn so far, so a test reads back the
// bytes the writer wrote, and can draw the same document a second time and
// compare the two files.
func (d *TestDocument) File() []byte { return []byte(writeFile(d.doc.pages)) }

// Box draws a boxed section the way report.noticeBox draws the required-changes
// box: its heading inside the box, kept on the page with its first item, then
// lines item lines of body text. A layout test can put the box's header near a
// page's end with it, and see the box continue on the next page.
func (d *TestDocument) Box(heading string, lines int) {
	items := make([]func(*document), 0, lines)

	for i := range lines {
		items = append(items, func(d *document) {
			d.item(0, words(helvetica, bodySize, fmt.Sprintf("Box line %d.", i+1)))
		})
	}

	d.doc.noticeBox(infoBox, 3, accentColour, false, heading, items)
}

// Tiles draws the summary's tile row of a report without estimates: one tile per
// fit, as the report's Summary draws it (PRD #584 milestone 1b, decision 13: no
// tile counts the resources in total). A layout test can put the row near a
// page's end.
func (d *TestDocument) Tiles() {
	d.doc.tileRow(fitTiles(1, 2, 3, 6))
}

// TilesWithEstimateAndCounts draws the summary's tile row of an assessment with
// estimates and the counts given: one tile per fit, then the estimate's tile
// holding figure under caption, as report.writeSummary draws it. A layout test
// can then give the row a caption longer than any real inventory holds, "of N
// resources" with an N of as many digits as it likes, beside an estimate whose
// caption is any of the three the report draws.
func (d *TestDocument) TilesWithEstimateAndCounts(direct, partial, none, total int, figure, caption string) {
	d.doc.tileRow(append(fitTiles(direct, partial, none, total), tile{
		label: tileLabel("Estimate"), figure: figure, ink: accentColour, caption: caption,
	}))
}

// TilesWithEstimate draws the summary's tile row of an assessment with
// estimates: one tile per fit, then the estimate's tile holding figure under the
// caption of a report that priced every resource, as report.writeSummary draws
// it. A layout test can then give the row a figure longer than any real one,
// which no other hook reaches: the report takes it from the assessment's monthly
// total.
func (d *TestDocument) TilesWithEstimate(figure string) {
	d.TilesWithEstimateAndCounts(1, 2, 3, 6, figure, "per month, estimated")
}

// BoxAfterHeading draws a section heading, a box straight after it, the box's
// own heading inside the box, and lines item lines, with no measure of the
// heading, the box and its first item first, as no report of today does:
// report.noticeBox measures its heading and the box's first item together, and
// draw.go's drawBox leaves the measuring to its caller. A layout test can then
// put a box's opening right under a heading at the foot of a page, which is
// where the layout's own page break has to keep both.
func (d *TestDocument) BoxAfterHeading(section, heading string, lines int) {
	d.doc.section(2, words(helveticaBold, headingSize(2), section))
	d.doc.openBox(infoBox)
	d.doc.section(3, words(helveticaBold, headingSize(3), heading))

	for i := range lines {
		d.doc.item(0, words(helvetica, bodySize, fmt.Sprintf("Box line %d.", i+1)))
	}

	d.doc.closeBox()
}

// Card draws one workload card the way report.writeWorkloads draws it: its
// heading inside a filled card, then lines item lines, moved whole to the next
// page when the card does not fit.
func (d *TestDocument) Card(heading string, lines int) {
	items := make([]func(*document), 0, lines)

	for i := range lines {
		items = append(items, func(d *document) {
			d.body(words(helvetica, bodySize, fmt.Sprintf("Card line %d.", i+1)))
		})
	}

	d.doc.space(8)
	d.doc.keepWhole(func(m *document) {
		m.drawBox(workloadBox, []seg{words(helveticaBold, headingSize(3), heading)}, 3, inkColour, false, items)
	})
}

// Shapes returns the shapes each page draws, in the order the writer drew them.
func (d *TestDocument) Shapes() [][]TestShape {
	shapes := make([][]TestShape, 0, len(d.doc.pages))

	for _, p := range d.doc.pages {
		page := make([]TestShape, 0, len(p.shapes))

		for _, s := range p.shapes {
			op := "f"
			if s.stroke {
				op = "S"
			}

			rects := make([]TestRect, 0, len(s.rects))
			for _, r := range s.rects {
				rects = append(rects, TestRect{X: r.x, Y: r.y, W: r.w, H: r.h})
			}

			page = append(page, TestShape{Op: op, Rects: rects})
		}

		shapes = append(shapes, page)
	}

	return shapes
}

// Pages returns the pages drawn so far, each with its text runs in the order the
// writer drew them.
func (d *TestDocument) Pages() [][]TestRun {
	pages := make([][]TestRun, 0, len(d.doc.pages))

	for _, p := range d.doc.pages {
		runs := make([]TestRun, 0, len(p.runs))

		for _, run := range p.runs {
			runs = append(runs, TestRun{
				Font: run.font.resourceName(), Size: run.size, X: run.x, Y: run.y, Text: run.text,
				Colour: fmt.Sprintf("#%06x", int(run.colour)),
			})
		}

		pages = append(pages, runs)
	}

	return pages
}

package pdfreport_test

// This file pins the maintainer's decision on a heading no page holds whole (PRD
// #584 milestone 1b): a heading keeps the type size and the shape of its kind
// whatever its length.
//
// document.heading asks for a heading's own room and keepWithHeading under it, and
// for the headings kept above it. A heading longer than that asks for more than a
// page's body, and no page holds it whole: document.tallHeading draws it at the
// size and with the shape of its kind all the same, over as many pages as its lines
// need, the --ring rule above each page's portion of a section heading, the --gold
// rule at the left of a comparison's per-target heading and the --surface-2 band
// behind a Resource details ID heading, and its last page keeps the block that
// follows it. The maintainer's decision replaced the fallback that drew it at the
// body size as a paragraph, which lost the shape of its kind.
//
// The three headings are drawn through the hooks in export_test.go, the way
// report.title, comparison.go and details.go draw them, into a document of their
// own: the heading, then the body line that follows it. A section heading holds
// the report's own words, and every report title is a constant, so no inventory or
// catalog value can make one long: the hook is the only way to give a section
// heading a length no page holds, and the value headings are drawn by the same
// hook so that the three cases read alike.
//
// Every check reads what a PDF reader reads — the text runs and the paths the
// content streams draw — never the writer's own code. The pages are read with
// openTestPDF rather than checkPDFStructure: a document a test draws holds no page
// furniture, and the structural invariants that measure a page's furniture band
// (checkNoHeadingEndsAPage, checkRunsStayInsideTheirBoxes) have no band to measure
// here; the headings' own band and rule would stand in for it.

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
)

// endOfHeadingText is the body line the test draws after a heading: it marks where
// the heading's own runs end, and it ends the chain the heading is kept with.
const endOfHeadingText = "End."

// longProseHeading returns the report's own words long enough that no page holds
// them at a section heading's size: 11000 characters, about 100 lines of a
// level-1 heading.
func longProseHeading() string {
	return strings.Repeat("A section heading longer than a page holds. ", 250)
}

// longValueHeading returns a value of several thousand characters, the length the
// maintainer's decision names: 8400 characters, about 90 lines of a level-2
// heading at its own size.
func longValueHeading() string {
	return strings.Repeat("example-cloud-", 600)
}

// hostileProseHeading returns the report's own words made of the PDF's own
// delimiters, unbroken, so the wrap has to break a run of them between characters
// rather than at a space: 9000 characters, more lines than a page holds.
//
// A section heading holds the report's own words, which the writer draws as they
// are and never escapes: a control character or a byte that is no UTF-8 reaches a
// value's escaped form alone (escapeValue spells it), so the prose corpus is the
// delimiters, the class a heading's own words can hold.
func hostileProseHeading() string {
	return strings.Repeat(`(/[<]{%}\>)`, 900)
}

// hostileValueHeading returns the hostile corpus of the PRD and the audit as one
// value, repeated so that no page holds it at a heading's size: the PDF's
// delimiters, control characters, bytes that are no UTF-8, a very long unbroken
// run, a right-to-left override, a combining accent and characters above WinAnsi.
func hostileValueHeading() string {
	corpus := strings.Join([]string{
		"( ) \\ < > [ ] { } / %",
		"a\x00b\r\nc\x7f",
		"\xff\xfe",
		strings.Repeat(")", 400),
		"\u202eevil",
		"e\u0301",
		"\u0416 \U0001f600",
	}, " ")

	return strings.Repeat(corpus, 20)
}

// headingKind is one kind of heading which a heading taller than a page keeps the
// size and the shape of: how the report draws a heading of it, a short heading of
// the kind to measure the long one against, and the shape the kind draws.
type headingKind struct {
	// name names the kind and its shape for a subtest and a failure message.
	name string
	// prose is true for a heading that holds the report's own words, which the
	// PDF shows as they are; a heading that holds a value shows its escaped form.
	prose bool
	// short is the text of a short heading of the kind: one line, whose size,
	// shape and text offset the long heading is measured against.
	short string
	// shape names the shape the kind draws, for a failure message.
	shape string
	// draw draws the kind's heading holding raw.
	draw func(d *pdfreport.TestDocument, raw string)
}

// The three headings no page holds whole, which keep their size and shape, drawn
// the way the report draws them.
var (
	// sectionHeadingKind is a report's section heading: the report's own words in
	// --accent under a --ring rule (report.title).
	sectionHeadingKind = headingKind{
		name:  "a section heading with its ring rule",
		prose: true,
		short: "Summary",
		shape: "--ring rule above it",
		draw:  func(d *pdfreport.TestDocument, raw string) { d.TitleHeading(1, raw) },
	}
	// targetHeadingKind is a comparison's per-target heading: one value in --ink
	// with a --gold rule at its left (comparison.go).
	targetHeadingKind = headingKind{
		name:  "a per-target heading with its gold rule",
		short: "example-cloud",
		shape: "--gold rule at its left",
		draw:  func(d *pdfreport.TestDocument, raw string) { d.TargetHeading(raw) },
	}
	// resourceIDHeadingKind is a Resource details block's ID heading: one value in
	// --ink on a --surface-2 band (details.go), at the level the report gives it.
	resourceIDHeadingKind = headingKind{
		name:  "a resource ID heading with its band",
		short: "instance-0001",
		shape: "--surface-2 band behind it",
		draw:  func(d *pdfreport.TestDocument, raw string) { d.IDHeading(2, raw) },
	}
)

// headingCase is one long heading that no page holds whole.
type headingCase struct {
	kind headingKind
	text string
}

// headingFallbackCases are the long headings: one per kind, each longer than a
// page at the kind's own size.
func headingFallbackCases() []headingCase {
	return []headingCase{
		{kind: sectionHeadingKind, text: longProseHeading()},
		{kind: targetHeadingKind, text: longValueHeading()},
		{kind: resourceIDHeadingKind, text: longValueHeading()},
	}
}

// hostileHeadingFallbackCases are the same three headings made of hostile text.
func hostileHeadingFallbackCases() []headingCase {
	return []headingCase{
		{kind: sectionHeadingKind, text: hostileProseHeading()},
		{kind: targetHeadingKind, text: hostileValueHeading()},
		{kind: resourceIDHeadingKind, text: hostileValueHeading()},
	}
}

// TestLongHeadingKeepsItsShapeAndSize pins the maintainer's decision for a heading
// no page holds whole: it keeps the type size of its kind and the shape of its
// kind, and no character of it is lost.
//
// Criterion (PRD #584 milestone 1b, Unit): a heading longer than a page keeps its
// own size and its shape — the --ring rule above a section heading, the --gold rule
// at a per-target heading's left and the --surface-2 band behind a Resource
// details ID heading are drawn on every page the heading's lines touch — every
// character of the heading is in the document's text in order, and the same
// document renders the same bytes.
func TestLongHeadingKeepsItsShapeAndSize(t *testing.T) {
	t.Parallel()

	for _, test := range headingFallbackCases() {
		t.Run(test.kind.name, func(t *testing.T) {
			t.Parallel()

			checkLongHeading(t, test.kind, test.text)
		})
	}
}

// TestLongHostileHeadingKeepsItsShapeAndSize pins the same four things for a long
// heading made of hostile text, and that the file still parses with the test
// reader: a heading's length is no reason for a value to become PDF syntax.
func TestLongHostileHeadingKeepsItsShapeAndSize(t *testing.T) {
	t.Parallel()

	for _, test := range hostileHeadingFallbackCases() {
		t.Run(test.kind.name, func(t *testing.T) {
			t.Parallel()

			checkLongHeading(t, test.kind, test.text)
		})
	}
}

// checkLongHeading pins the four things a heading no page holds whole must keep:
// its text, its own type size, its shape on every page its lines touch, and the
// same bytes for the same document.
func checkLongHeading(t *testing.T, kind headingKind, text string) {
	t.Helper()

	reference := shortHeadingOf(t, kind)
	out := headingDocument(t, kind, text)
	file := openTestPDF(t, out)

	runs := headingRuns(t, file)

	// 1. No text lost: every character of the heading is drawn, in order, once.
	want := text
	if !kind.prose {
		want = pdfreport.EscapeValue(text)
	}

	if got := joinedRuns(runs); got != want {
		t.Errorf("%s: the document draws %d characters for a heading of %d, and they are not the heading's text: %s",
			kind.name, len(got), len(want), textDifference(want, got))
	}

	// The fixture has to be longer than a page: the heading's own lines, at the
	// heading's size, ask for more room than a page's body holds.
	lines := headingLines(runs)

	if need := len(lines) * reference.size; need <= pdfreport.BodyHeight() {
		t.Fatalf("%s: the long heading takes %d line(s), %d pt at the %d pt size, and one page's body holds %d pt: the fixture is not longer than a page, so it never reaches the heading no page holds whole that this test is about",
			kind.name, len(lines), need, reference.size, pdfreport.BodyHeight())
	}

	// 2. The heading's own type size, not the body's: a short heading of the same
	// kind is drawn at the size every line of the long one must keep.
	for _, run := range runs {
		if run.Size == reference.size {
			continue
		}

		t.Errorf("%s: page %d draws the heading's line %s at %d pt, and a short heading of the kind is drawn at %d pt: a heading keeps its own type size however long it is",
			kind.name, run.Page+1, shortened(run.Text), run.Size, reference.size)

		break
	}

	// 3. The kind's shape on every page the heading's lines touch.
	for _, page := range headingPages(runs) {
		assertHeadingShape(t, kind, reference, file, page, runsOfPage(runs, page))
	}

	// 4. The same document, the same bytes.
	if again := headingDocument(t, kind, text); !bytes.Equal(out, again) {
		t.Errorf("%s: the same document renders two different files, %d and %d bytes long: the layout is deterministic",
			kind.name, len(out), len(again))
	}
}

// shortHeading is a short heading of a kind as the writer drew it: the type size of
// its line, the one shape the kind draws, and how far its text stands from that
// shape's left edge.
type shortHeading struct {
	size   int
	shape  pdfShape
	rect   pdfRule
	offset int
}

// shortHeadingOf renders a short heading of the kind and reads the size, the shape
// and the text offset the long heading is measured against.
func shortHeadingOf(t *testing.T, kind headingKind) shortHeading {
	t.Helper()

	file := openTestPDF(t, headingDocument(t, kind, kind.short))

	if len(file.pages) != 1 {
		t.Fatalf("%s: a short heading of the kind draws %d page(s), want one", kind.name, len(file.pages))
	}

	runs := headingRuns(t, file)
	if len(runs) != 1 {
		t.Fatalf("%s: a short heading of the kind takes %d line(s), want one: the references' size and shape come from one line",
			kind.name, len(runs))
	}

	shapes := file.pages[0].shapes
	if len(shapes) != 1 || len(shapes[0].Rects) != 1 {
		t.Fatalf("%s: a short heading of the kind draws %d shape(s), want the kind's one shape of one rectangle",
			kind.name, len(shapes))
	}

	return shortHeading{
		size:   runs[0].Size,
		shape:  shapes[0],
		rect:   shapes[0].Rects[0],
		offset: runs[0].X - shapes[0].Rects[0].X,
	}
}

// headingDocument draws a document of one heading and the body line after it, the
// way the report draws a heading and the block it is kept with, and returns its
// file.
func headingDocument(tb testing.TB, kind headingKind, text string) []byte {
	tb.Helper()

	d := pdfreport.NewTestDocument()
	kind.draw(d, text)
	d.Body(endOfHeadingText)

	return d.File()
}

// headingRuns returns the document's runs that belong to its heading: every run
// before the body line the test draws after it.
func headingRuns(tb testing.TB, file *testPDF) []pdfTextRun {
	tb.Helper()

	runs := file.allRuns()

	for i, run := range runs {
		if run.Text == endOfHeadingText {
			return runs[:i]
		}
	}

	tb.Fatalf("the document draws no body line %q after its heading; its runs are:\n%s", endOfHeadingText, renderRuns(runs))

	return nil
}

// headingLines returns one run per line of the heading, the first of each line in
// drawing order.
func headingLines(runs []pdfTextRun) []pdfTextRun {
	lines := make([]pdfTextRun, 0, len(runs))

	for i, run := range runs {
		if i > 0 && run.Page == runs[i-1].Page && run.Y == runs[i-1].Y {
			continue
		}

		lines = append(lines, run)
	}

	return lines
}

// headingPages returns the pages the heading's lines touch, in page order.
func headingPages(runs []pdfTextRun) []int {
	var pages []int

	seen := make(map[int]bool, len(runs))

	for _, run := range runs {
		if seen[run.Page] {
			continue
		}

		seen[run.Page] = true
		pages = append(pages, run.Page)
	}

	return pages
}

// runsOfPage returns the heading's runs on one page.
func runsOfPage(runs []pdfTextRun, page int) []pdfTextRun {
	var on []pdfTextRun

	for _, run := range runs {
		if run.Page == page {
			on = append(on, run)
		}
	}

	return on
}

// assertHeadingShape checks the kind's shape on one page the heading's lines
// touch: a --ring rule above the page's portion of a section heading, or the
// --gold rule at the left of each of a per-target heading's lines, or the
// --surface-2 band behind each of a resource ID heading's lines.
func assertHeadingShape(t *testing.T, kind headingKind, reference shortHeading, file *testPDF, page int, runs []pdfTextRun) {
	t.Helper()

	where := fmt.Sprintf("%s, page %d", kind.name, page+1)

	// The kind's shape as the short heading drew it: a shape completed the same
	// way and as wide as the reference's rectangle. A long heading's shape is the
	// height of its page's portion, which is why only the width is the reference's.
	rects := referenceShapesOn(file, page, reference)

	if len(rects) == 0 {
		t.Errorf("%s: the page draws %d shape(s), none of them the heading's %s: a heading keeps its shape however long it is",
			where, len(file.pages[page].shapes), kind.shape)

		return
	}

	// A rule runs above the heading's lines; a rule at the left and a band behind
	// them hold each line's baseline, the line's text offset from the shape's left
	// edge as the short heading drew it.
	if reference.shape.Op == "S" {
		highest := runs[0].Y
		for _, run := range runs {
			highest = max(highest, run.Y)
		}

		for _, rect := range rects {
			if rect.Y >= highest {
				return
			}
		}

		t.Errorf("%s: the heading's %s is drawn at y %d pt, at or under the highest line of the page's portion of the heading at y %d pt: the rule runs above the heading",
			where, kind.shape, rects[0].Y, highest)

		return
	}

	for _, run := range runs {
		if lineHasShape(rects, run, reference.offset) {
			continue
		}

		t.Errorf("%s: the page draws the heading's line %s at x %d pt, y %d pt with no %s holding it, so each page's portion of a heading keeps its shape",
			where, shortened(run.Text), run.X, run.Y, kind.shape)

		return
	}
}

// lineHasShape reports whether one of the rectangles holds the run's baseline, its
// left edge the run's offset before the run's start: the --gold rule beside the
// line, or the --surface-2 band behind it.
func lineHasShape(rects []pdfRule, run pdfTextRun, offset int) bool {
	for _, rect := range rects {
		if rect.X+offset != run.X {
			continue
		}

		if run.Y >= rect.Y && run.Y <= rect.Y+rect.H {
			return true
		}
	}

	return false
}

// referenceShapesOn returns the rectangles of the page's shapes that the kind
// draws: those filled or stroked the reference's way, in the reference's colour,
// and as wide as its rectangle. A long heading's shape is the height of its
// page's portion, which is why only the width and the colour are the reference's.
func referenceShapesOn(file *testPDF, page int, reference shortHeading) []pdfRule {
	var rects []pdfRule

	for _, shape := range file.pages[page].shapes {
		if shape.Op != reference.shape.Op || shape.Fill != reference.shape.Fill {
			continue
		}

		for _, rect := range shape.Rects {
			if rect.W == reference.rect.W {
				rects = append(rects, rect)
			}
		}
	}

	return rects
}

// joinedRuns returns the runs' text, joined in drawing order.
func joinedRuns(runs []pdfTextRun) string {
	var b strings.Builder

	for _, run := range runs {
		b.WriteString(run.Text)
	}

	return b.String()
}

// The sweep of TestTallHeadingKeepsItsBlockOnItsLastPage: a comparison's
// per-target heading longer than a page, drawn with each block a section can put
// after it.
const (
	// tallValueChunk is the word the sweep's heading repeats: fourteen
	// characters, so the heading holds 14 repeats of it.
	tallValueChunk = "example-cloud-"
	// tallHeadingRepeatsFirst and tallHeadingRepeatsLast bound the repeats of
	// the sweep: 5600 characters, 89 lines of a level-1 heading, at the first,
	// and 19600 characters, 312 lines, at the last, so the heading is drawn over
	// three to eight pages.
	tallHeadingRepeatsFirst = 400
	tallHeadingRepeatsLast  = 1400
	// tallHeadingRepeatsStep walks the value's length through the page boundary
	// it ends on: every tenth repeat adds 140 characters, two lines and more of
	// the heading's last portion past the break.
	tallHeadingRepeatsStep = 10
	// tallHeadingReported is how many pages of the sweep one block reports: a
	// sweep of the whole range would print a failure for every page between the
	// first broken one and the last.
	tallHeadingReported = 3
)

// The headings of the blocks the sweep draws after the tall heading.
const (
	tallCardHeading    = "A workload card after the tall heading"
	tallBoxHeading     = "A notice box after the tall heading"
	tallSummaryHeading = "Summary"
)

// tallHeadingBlock is one block the sweep draws after the tall heading, the way a
// report draws the block a heading is kept with.
type tallHeadingBlock struct {
	// name names the block in a failure message.
	name string
	// draw draws the block.
	draw func(d *pdfreport.TestDocument)
	// isRun reports whether a run belongs to the block.
	isRun func(run pdfreport.TestRun) bool
}

// tallHeadingBlocks are the blocks a section can put right after the tall
// heading: a workload card, drawn whole (report.writeWorkloads), a notice box
// with its heading and its first item (report.noticeBox), and the level-2
// Summary heading with the summary's tile row (report.writeSummary).
func tallHeadingBlocks() []tallHeadingBlock {
	return []tallHeadingBlock{
		{
			name: "a workload card",
			draw: func(d *pdfreport.TestDocument) { d.Card(tallCardHeading, 3) },
			isRun: func(run pdfreport.TestRun) bool {
				return run.Text == tallCardHeading || strings.HasPrefix(run.Text, "Card line ") || run.Text == "•"
			},
		},
		{
			name: "a notice box",
			draw: func(d *pdfreport.TestDocument) { d.Box(tallBoxHeading, 3) },
			isRun: func(run pdfreport.TestRun) bool {
				return run.Text == tallBoxHeading || strings.HasPrefix(run.Text, "Box line ") || run.Text == "•"
			},
		},
		{
			name: "a Summary heading and the tile row",
			draw: func(d *pdfreport.TestDocument) {
				d.TitleHeading(2, tallSummaryHeading)
				d.Tiles()
			},
			isRun: func(run pdfreport.TestRun) bool {
				return run.Text == tallSummaryHeading || tileTexts[run.Text]
			},
		},
	}
}

// TestTallHeadingKeepsItsBlockOnItsLastPage pins the maintainer's decision for a
// heading no page holds whole on the blocks that follow it: the heading's last
// page holds the block that follows it, and no page ends with a heading line that
// does not carry on at the top of the next page — the tall heading's own lines
// above all, and a short heading such as the level-2 Summary as well.
//
// The layout keeps the heading's last portion with the block after it
// (document.tallHeading marks it kept). When that portion starts at the top of a
// page and the page has room for it, document.ensure's kept.y >= d.top branch
// breaks the page without moving it, leaving the heading's last lines alone at the
// page's foot and the block on the next page.
//
// Criterion (PRD #584 milestone 1b, Unit): a heading longer than a page keeps its
// own size and its shape — and its last page is followed by the block it is kept
// with, as a short heading's page is.
func TestTallHeadingKeepsItsBlockOnItsLastPage(t *testing.T) {
	t.Parallel()

	for _, block := range tallHeadingBlocks() {
		t.Run(block.name, func(t *testing.T) {
			t.Parallel()

			abandoned, ended := 0, 0

			for n := tallHeadingRepeatsFirst; n <= tallHeadingRepeatsLast; n += tallHeadingRepeatsStep {
				pages, shapes := drawTallHeadingWith(block, n)

				if len(pages) < 2 {
					t.Fatalf("a per-target heading of %d repeats draws %d page(s), want two or more: the fixture is not longer than a page, so it never reaches the heading no page holds whole that this test is about",
						n, len(pages))
				}

				ended += checkTallHeadingPagesEndWithAContinuation(t, block, n, pages, shapes, ended)

				if !tallHeadingIsFollowedByItsBlock(t, block, n, pages, abandoned) {
					abandoned++
				}
			}

			if ended > 0 || abandoned > 0 {
				t.Errorf("the sweep of %d heading lengths (%d to %d repeats of %q) draws the tall heading with %s after it on %d page ends that no heading continuation excuses and leaves it without its block on %d of them: a page never ends with a heading line that does not carry on at the top of the next page, and the tall heading's last page is followed by its block (PRD #584 milestone 1b, decision 6)",
					(tallHeadingRepeatsLast-tallHeadingRepeatsFirst)/tallHeadingRepeatsStep+1, tallHeadingRepeatsFirst, tallHeadingRepeatsLast,
					tallValueChunk, block.name, ended, abandoned)
			}
		})
	}
}

// drawTallHeadingWith draws the sweep's document at n repeats of tallValueChunk:
// the tall per-target heading, then the block.
func drawTallHeadingWith(block tallHeadingBlock, n int) ([][]pdfreport.TestRun, [][]pdfreport.TestShape) {
	d := pdfreport.NewTestDocument()
	d.TargetHeading(strings.Repeat(tallValueChunk, n))
	block.draw(d)

	return d.Pages(), d.Shapes()
}

// isTallHeadingRun reports whether the run is one line of the sweep's tall
// heading: a per-target heading is drawn in Courier at a level-1 heading's 13 pt
// (comparison.go), and no block the sweep draws after it is.
func isTallHeadingRun(run pdfreport.TestRun) bool { return run.Font == "F3" && run.Size == 13 }

// tallHeadingLastLine returns the page and baseline of the tall heading's last
// line, and false for a document that draws none.
func tallHeadingLastLine(pages [][]pdfreport.TestRun) (page, y int, ok bool) {
	for index, runs := range pages {
		for _, run := range runs {
			if !isTallHeadingRun(run) {
				continue
			}

			page, y, ok = index, run.Y, true
		}
	}

	return page, y, ok
}

// tallHeadingIsFollowedByItsBlock reports whether the tall heading's last line is
// drawn on a page that holds the block's first line under it. reported counts the
// lengths the sweep has already reported the block abandoned at, so the sweep
// prints the first few and leaves the rest to its own summary.
func tallHeadingIsFollowedByItsBlock(t *testing.T, block tallHeadingBlock, n int, pages [][]pdfreport.TestRun, reported int) bool {
	t.Helper()

	page, y, ok := tallHeadingLastLine(pages)
	if !ok {
		t.Fatalf("a per-target heading of %d repeats draws no line of it, so the sweep's document holds no tall heading", n)
	}

	for _, run := range pages[page] {
		if run.Y < y && block.isRun(run) {
			return true
		}
	}

	if reported < tallHeadingReported {
		t.Errorf("a per-target heading of %d repeats draws its last line on page %d at y %d pt, and page %d holds no line of %s under it: %s starts page %d, so the heading's last portion is left alone at the foot of page %d (PRD #584 milestone 1b, decision 6)",
			n, page+1, y, page+1, block.name, block.name, page+2, page+1)
	}

	return false
}

// checkTallHeadingPagesEndWithAContinuation fails the test for every page of the
// sweep's document whose lowest line is a heading line that does not carry on at
// the top of the next page, and returns how many there were. A heading no page
// holds whole ends the pages its lines fill with a line of itself that the next
// page continues; a page whose heading line has no such continuation holds a
// heading alone at its foot. reported counts the pages already reported, so the
// sweep prints the first few and leaves the rest to its own summary.
func checkTallHeadingPagesEndWithAContinuation(t *testing.T, block tallHeadingBlock, n int, pages [][]pdfreport.TestRun, shapes [][]pdfreport.TestShape, reported int) int {
	t.Helper()

	ended := 0

	for index, page := range pages {
		last := lowestLine(page)
		if len(last) == 0 || !layoutHeadingRuns(last) {
			continue
		}

		if index+1 < len(pages) && layoutHeadingCarriesOn(last, highestLine(pages[index+1])) &&
			layoutHeadingFillsThePageFoot(last, shapes[index]) {
			continue
		}

		ended++

		if reported+ended <= tallHeadingReported {
			t.Errorf("a per-target heading of %d repeats draws %d page(s) with %s after it, and page %d ends its body with the heading line %s at y %d pt in the %d pt size, %d pt above the body's foot: no page of the next one continues that heading, so a heading alone sits at the foot of page %d (PRD, Tables and page breaks; PRD #584 milestone 1b, decision 6)",
				n, len(pages), block.name, index+1, shortened(last[0].Text), last[0].Y, last[0].Size,
				last[0].Y-pdfreport.BodyBottom(), index+1)
		}
	}

	return ended
}

// tallHeadingShortPage is the body height of TestTallHeadingFinishesOnAShortPage,
// in points: one short of the room a page must have for a single line of the
// sweep's per-target heading and the room kept under it, 0 for its --gold rule,
// its 17 pt leading and keepWithHeading (36 pt). On such a page a heading's one
// remaining line is always one point short of the room it asks for, so a layout
// that keeps asking for it never finishes.
const tallHeadingShortPage = 17 + 36 - 1

// tallHeadingShortPageLimit is how many pages TestTallHeadingFinishesOnAShortPage
// lets the document draw before it reports the layout stuck: the sweep's heading
// of 89 lines needs 30 pages of 3 lines at tallHeadingShortPage, so this is many
// times what it takes, and far short of the memory an unbounded loop would use.
const tallHeadingShortPageLimit = 400

// TestTallHeadingFinishesOnAShortPage pins the layout's termination for a page
// too short to hold one line of the heading plus the room kept under it: document.
// tallHeading's d.newPage() for a portion of no lines must not repeat forever,
// which would freeze the site's WebAssembly tab rather than fail a test.
//
// The heading keeps its own size and shape whatever the page's geometry, and no
// character of it is lost: the text the document draws is the heading's escaped
// form and the block after it, once each and in order.
func TestTallHeadingFinishesOnAShortPage(t *testing.T) {
	t.Parallel()

	heading := strings.Repeat(tallValueChunk, tallHeadingRepeatsFirst)

	d := pdfreport.NewTestDocumentWithBody(tallHeadingShortPage)
	d.StopAfterPages(tallHeadingShortPageLimit)

	var panicked any

	func() {
		defer func() { panicked = recover() }()

		d.TargetHeading(heading)
		d.Body(endOfHeadingText)
	}()

	if panicked != nil {
		t.Fatalf("a per-target heading of %d repeats on a page whose body is %d pt, one point short of a line of it (%d pt) and the room kept under it (%d pt), has still not finished after %d pages: the layout starts a page for each line it cannot draw and never stops, which freezes the site's tab that renders it: %v",
			tallHeadingRepeatsFirst, tallHeadingShortPage, 17, 36, tallHeadingShortPageLimit, panicked)
	}

	var drawn strings.Builder

	for _, page := range d.Pages() {
		for _, run := range page {
			drawn.WriteString(run.Text)
		}
	}

	want := pdfreport.EscapeValue(heading) + endOfHeadingText

	if got := drawn.String(); got != want {
		t.Errorf("the document on a %d pt page draws %d characters, want the heading's %d and the block after it: %s",
			tallHeadingShortPage, len(got), len(want), textDifference(want, got))
	}
}

// textDifference describes where two texts first differ, with a window of each
// around the difference: a heading's text is far too long to print whole.
func textDifference(want, got string) string {
	at := 0
	for at < len(want) && at < len(got) && want[at] == got[at] {
		at++
	}

	window := func(text string) string {
		return text[max(0, at-24):min(len(text), at+24)]
	}

	return fmt.Sprintf("they first differ at character %d, where the heading's text reads %q and the document's %q",
		at, window(want), window(got))
}

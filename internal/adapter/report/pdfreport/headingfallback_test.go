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

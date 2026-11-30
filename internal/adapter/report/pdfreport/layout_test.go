package pdfreport_test

// This file pins the layout's own rule that no page ends with a heading at the
// level of the document itself. It draws into a document through the hooks in
// export_test.go, so it can put a kept heading chain and a block that outgrows
// the page together: no report of today's data does (a pending chain stays under
// 30 pt), and only the layout can show what its page break does then.
//
// document.ensure moves the headings a body line has not followed yet to the new
// page with what follows them. When the moved chain and the block that asked for
// the page break still do not fit under it, the block's own lines are what has to
// give: they must not end a page with a heading (PRD, Tables and page breaks),
// and no text may be lost or cut at the break.

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
)

// The sweep of TestLayoutKeepsAHeadingOffTheFootOfAPage: a chain of kept
// headings, then one block heading, drawn after a number of body lines that
// walks the chain down the page.
const (
	// chainHeadings is how many headings the test draws with no body line
	// between them: four headings of two lines each, in any of the sweep's styles,
	// hold several times keepWithHeading, so the chain is what the block after it
	// has to fit under.
	chainHeadings = 4
	// chainLines is how many lines each heading of the chain holds.
	chainLines = 2
	// fillerLines is how many body lines the sweep draws before the chain: it
	// walks the chain from just under the top of the page down to its foot. The
	// sweep counts from one line, because a chain that starts at the very top of
	// a page is the other side of the page break: document.ensure moves it
	// nowhere (kept.y >= d.top), and the sweep of the test's second subtest, with
	// no filler line at all, is the one that walks it.
	fillerLines = 56
	// blockLines is how many heading lines the block after the chain holds. The
	// sweep covers a block that fits under the chain, one that does not fit on a
	// page with it, and one taller than a page, which the layout draws at the
	// block heading's size over as many pages as its lines need, its last page
	// continuing with the body line after it (PRD #584 milestone 1b, decision 6).
	blockLines = 56
)

// The body lines the sweep draws before and after the headings, so every
// heading of the document has a body line under it. Neither holds a "c", the
// chain's character, and neither is empty.
const (
	fillerText = "Filler line."
	afterText  = "After the block."
)

// chainValue returns the value every heading of the chain holds: exactly
// chainLines lines of the style's heading, so that the chain and the block after it
// are one kind of heading and the checks that measure a heading's run on a page see
// the chain's lines as the run's own (PRD #584 milestone 1b, decision 6). Every
// character of it is a "c", which no body line holds.
func chainValue(style layoutHeadingStyle) string {
	return strings.Repeat("c", style.chars*chainLines)
}

// TestLayoutKeepsAHeadingOffTheFootOfAPage pins the layout's answer to a kept
// heading chain that leaves no room for the block it is kept with: every page of
// the document must end with a body line, never with a heading, except a page a
// heading taller than a page fills, whose own lines carry on at the top of the
// next page and whose last lines are followed by the block they are kept with on
// their own page. Every character drawn must be there exactly once, and every page
// holding lines of that heading carries the one shape of its kind over exactly those
// lines — the --gold rule at a per-target heading's left, the --surface-2 band
// behind a Resource details ID heading or the --ring rule above a section heading
// (PRD #584 milestone 1b, decision 6).
//
// Two sweeps reach that break from both sides of document.ensure: a chain the
// break moves to a new page, walked down the page by the filler, and a chain
// that starts at the very top of a page already, so the break moves it nowhere.
// Both draw the heading in each of its four styles (layoutHeadingStyles).
func TestLayoutKeepsAHeadingOffTheFootOfAPage(t *testing.T) {
	t.Parallel()

	t.Run("chain walked down the page", func(t *testing.T) {
		t.Parallel()

		fillers := make([]int, 0, fillerLines)
		for filler := 1; filler <= fillerLines; filler++ {
			fillers = append(fillers, filler)
		}

		moved, _ := sweepLayout(t, fillers)

		if moved == 0 {
			t.Fatalf("no case of the sweep of %d filler line counts and %d block line counts moved a kept heading chain to a new page, so the sweep never reached the page break this test is about",
				fillerLines, (blockLines+1)/2)
		}

		t.Logf("%d cases of the sweep moved a kept heading chain to a new page", moved)
	})

	t.Run("chain at the top of a page", func(t *testing.T) {
		t.Parallel()

		// No filler line at all: the chain is the first thing drawn, so it sits
		// at the top of the first page and the block after it reaches the page
		// break with kept.y >= d.top, where document.ensure moves it nowhere.
		_, breaks := sweepLayout(t, []int{0})

		if breaks == 0 {
			t.Fatalf("no case of the sweep of a chain at the top of a page and %d block line counts drew a second page, so the sweep never reached a page break",
				(blockLines+1)/2)
		}

		t.Logf("%d cases of the sweep drew a second page under a chain at the top of a page", breaks)
	})
}

// sweepLayout runs the sweep for every filler line count in fillers, every second
// heading line of the block, which still walks a page break that spans several
// lines, and every style of the block heading. It fails the test for the layout's
// invariants of its own and returns how many cases moved a kept heading chain to a
// new page and how many drew more than one page.
func sweepLayout(t *testing.T, fillers []int) (moved, breaks int) {
	t.Helper()

	tails := 0

	for _, style := range layoutHeadingStyles() {
		for _, filler := range fillers {
			for lines := 1; lines <= blockLines; lines += 2 {
				pages, shapes := drawLayout(style, filler, lines)

				if len(pages) > 1 {
					breaks++
				}

				if len(pages) > 1 && !pageDrawsTheChain(pages[0]) && pageDrawsTheChain(pages[1]) {
					moved++
				}

				checkNoLayoutPageEndsWithAHeading(t, style, filler, lines, pages, shapes)
				checkLayoutDrawsItsTextOnce(t, style, filler, lines, pages)
				checkLayoutHeadingShape(t, style, filler, lines, pages, shapes)

				tails += layoutTailsMovedWithTheBlock(style, pages)
			}
		}
	}

	if tails == 0 {
		t.Errorf("no case of the sweep of %d filler line counts, %d block line counts and %d heading styles moved the last lines of a heading no page holds whole on to the next page with the block they are kept with, so the sweep never reached the page break the heading's shape is checked on",
			fillerLines, (blockLines+1)/2, len(layoutHeadingStyles()))
	}

	return moved, breaks
}

// drawLayout draws the test's document: filler body lines, a chain of kept
// headings in the style, with no body line after them, a block heading of lines
// lines in the same style, and the body line that follows the block.
func drawLayout(style layoutHeadingStyle, filler, lines int) ([][]pdfreport.TestRun, [][]pdfreport.TestShape) {
	d := pdfreport.NewTestDocument()

	for range filler {
		d.Body(fillerText)
	}

	for range chainHeadings {
		style.draw(d, chainValue(style))
	}

	style.draw(d, style.text(lines))
	d.Body(afterText)

	return d.Pages(), d.Shapes()
}

// pageDrawsTheChain reports whether a page draws any line of the chain's
// headings: every character of a chain heading is a "c", and no other line of
// the document holds one.
func pageDrawsTheChain(page []pdfreport.TestRun) bool {
	for _, run := range page {
		if run.Text != "" && strings.Trim(run.Text, "c") == "" {
			return true
		}
	}

	return false
}

// checkNoLayoutPageEndsWithAHeading fails the test when the lowest line of a page
// of the drawn document is a heading that does not carry on at the top of the
// next page: a heading never ends a page. A heading taller than a page is the one
// exception the maintainer's decision keeps, and the exception is narrow: the page
// is filled to its foot but for the lines the heading's last portion moved on to
// the next page with its block, so the heading's last line is still on the page
// its block follows it on.
func checkNoLayoutPageEndsWithAHeading(t *testing.T, style layoutHeadingStyle, filler, lines int, pages [][]pdfreport.TestRun, shapes [][]pdfreport.TestShape) {
	t.Helper()

	for index, page := range pages {
		last := lowestLine(page)
		if len(last) == 0 || !layoutHeadingRuns(last) {
			continue
		}

		if index+1 < len(pages) && layoutHeadingCarriesOn(index, pages, shapes) {
			continue
		}

		t.Fatalf("layout: %d filler line(s) and %s of %d line(s) draw %d page(s), and page %d ends its body with the heading %s at y %d pt in the %d pt size, %d pt above the body's foot, so the heading alone sits at the foot of the page: a heading never ends a page (PRD, Tables and page breaks), except a heading taller than a page, whose own lines carry on at the top of the next page and whose last line(s) move on with the block it is kept with (PRD #584 milestone 1b, decision 6)",
			filler, style.name, lines, len(pages), index+1, shortened(last[0].Text), last[0].Y, last[0].Size, last[0].Y-pdfreport.BodyBottom())
	}
}

// layoutHeadingCarriesOn reports whether the page at index may end its body with
// the heading line it ends with: the heading carries on at the top of the page
// after it, the heading is one no page holds whole, and this page is filled to its
// foot but for the lines and the block's first kept piece that moved on to the
// page after it with them.
//
// A heading no page holds whole is drawn over as many pages as its lines need, so
// every page its earlier portions fill ends with one of its lines at the foot of
// the body. When its last portion's last line does not fit over the block's first
// kept piece, the layout moves that line, and as many before it as the block needs,
// on to the next page with the block, so that they and the piece fit there
// together (PRD #584 milestone 1b, decision 6). The page before then ends with a
// heading line, short of its foot by the room those moved lines and the block's
// first kept piece would have taken under it, and no more. That is the one case
// this reports true for:
//
//   - the page after opens with one or more lines of that heading, in the same
//     font, at the same size, in the same ink, and its first body text follows them
//     on that page (layoutHeadingRunOpening);
//   - the heading is one no page holds whole: its lines that end this page and
//     those that open the next, together with the room the block's first kept
//     piece takes under them, are taller than a page's body less the room it keeps
//     under itself, so two short headings of one kind in a row are no continuation
//     (layoutHeadingIsOverTall);
//   - this page is filled to its foot but for the moved lines and the block's
//     first kept piece, which layoutHeadingBlockFirst measures on the page after
//     (layoutHeadingSitsAtTheFoot).
//
// A heading left alone at a page's foot with blank space under it is still no
// continuation: the page after must open with lines of that very heading and the
// block's first kept piece must follow them on that page, or nothing is excused.
func layoutHeadingCarriesOn(index int, pages [][]pdfreport.TestRun, shapes [][]pdfreport.TestShape) bool {
	last := lowestLine(pages[index])

	leading, ok := headingLeadings[last[0].Size]
	if !ok {
		return false
	}

	opening, followed := layoutHeadingRunOpening(pages[index+1], last)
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

		blockFirst, ok = layoutHeadingBlockFirst(pages[index+1], shapes[index+1], opening)
		if !ok {
			return false
		}
	}

	if !layoutHeadingIsOverTall(layoutHeadingRunEnding(pages[index], last), opening, leading, blockFirst) {
		return false
	}

	if !followed {
		// The next page's heading fills it: the heading's own portion, with no
		// body text after it, moved nothing on, so this page is held to its
		// foot as strictly as before.
		return layoutHeadingSitsAtTheFoot(last, shapes[index], 0, 0)
	}

	return layoutHeadingSitsAtTheFoot(last, shapes[index], len(opening), blockFirst)
}

// layoutHeadingBlockFirst returns the drawn height, in points, of the block's
// first kept piece on the page after the excused one, from the bottom of the
// heading run's last line's slot down to the piece's bottom, and false for a page
// that holds no body text after the heading run.
//
// The proxy is drawn from the page's runs and shapes. A block that begins a box — a
// workload card, a notice box, the summary's tile row — starts a fill or an outline
// just under the heading run, and that shape's bottom is the kept piece's bottom:
// the whole card, the box's part on this page, the tile row. Any other block's
// first kept piece is its first line, whose baseline stands for its bottom. A shape
// only belongs to the block when it begins at or above the block's second line: a
// later block's shape begins below the block's own lines, and the heading's own
// rule or gold rule begins above its last line's slot, so neither is measured. A
// run's baseline stands a line's descent above the piece's own bottom, which
// layoutHeadingSitsAtTheFoot's one leading covers.
func layoutHeadingBlockFirst(next []pdfreport.TestRun, nextShapes []pdfreport.TestShape, opening [][]pdfreport.TestRun) (int, bool) {
	lines := layoutLines(next)
	if len(opening) == 0 || len(lines) <= len(opening) {
		return 0, false
	}

	heading := opening[len(opening)-1][0]
	slotBottom := heading.Y - (headingLeadings[heading.Size] - heading.Size)
	block := lines[len(opening):]

	bottom := block[0][0].Y

	if len(block) > 1 {
		for _, shape := range nextShapes {
			if len(shape.Rects) == 0 {
				continue
			}

			top, low := shape.Rects[0].Y+shape.Rects[0].H, shape.Rects[0].Y

			for _, rect := range shape.Rects[1:] {
				top, low = max(top, rect.Y+rect.H), min(low, rect.Y)
			}

			if top < block[1][0].Y || top > slotBottom {
				continue
			}

			bottom = min(bottom, low)
		}
	}

	return slotBottom - bottom, true
}

// layoutHeadingRunOpening returns the lines of the heading line last that open the
// page next — its lines drawn alike (layoutHeadingLinesAlike) from the page's first
// body line down — and whether a line of another kind follows them on that page. An
// empty run means the next page does not open with that heading.
func layoutHeadingRunOpening(next, last []pdfreport.TestRun) (opening [][]pdfreport.TestRun, followed bool) {
	lines := layoutLines(next)

	end := 0

	for end < len(lines) && layoutHeadingLinesAlike(last, lines[end]) {
		end++
	}

	return lines[:end], end < len(lines)
}

// layoutHeadingRunEnding returns the lines of the heading line last that end a
// page's body: its lines drawn alike without a line of another kind between them
// and the foot.
func layoutHeadingRunEnding(page, last []pdfreport.TestRun) [][]pdfreport.TestRun {
	lines := layoutLines(page)

	start := len(lines)

	for start > 0 && layoutHeadingLinesAlike(last, lines[start-1]) {
		start--
	}

	return lines[start:]
}

// layoutRunHeight returns how tall a run of a heading's lines is, in points: from
// the top of its first line's slot to the bottom of its last one. A heading that
// follows another heading of the same style leaves the space its call opened with,
// so the run's own extent is the only honest measure of how much of the page it
// holds.
func layoutRunHeight(lines [][]pdfreport.TestRun, leading int) int {
	if len(lines) == 0 {
		return 0
	}

	return lines[0][0].Y - lines[len(lines)-1][0].Y + leading
}

// layoutHeadingIsOverTall reports whether the heading is one no page holds whole:
// its lines that end this page, those that open the next and the room the block's
// first kept piece takes under the heading's last line are together taller than a
// page's body less the room a heading keeps under itself. blockFirst is 0 for a
// middle portion, whose next page holds the heading's lines and no block. Two short
// headings of one kind in a row stay far short of that even with a block under the
// second: 28 pt of lines plus at most some 98 pt of block, far below the 684 pt a
// page's own 720 pt body leaves above the 36 pt it keeps, however closed to the
// foot the first of them sits.
func layoutHeadingIsOverTall(ending, opening [][]pdfreport.TestRun, leading, blockFirst int) bool {
	height := layoutRunHeight(ending, leading) + layoutRunHeight(opening, leading) + blockFirst

	return height > pdfreport.BodyHeight()-keepWithHeading
}

// layoutHeadingSitsAtTheFoot reports whether the heading line is as low on the
// page as the lines and the block's first kept piece that moved on from it leave
// it: its baseline stands at most moved leadings, the piece's drawn height, one
// more leading and the room that leading leaves under the line, plus the extra its
// shape adds, above the document's bottom edge.
//
// Only a portion of a heading no page holds whole, or the page before the lines its
// last portion moved with its block, ends a page that close to its foot; a heading
// that ends a page with room left under it sits the room it keeps (keepWithHeading,
// 36 pt) above it. The one leading on top covers the rounding a filled portion
// leaves under its last line and the descent a run's baseline stands above the
// piece's own bottom.
//
// A run of more than one moved line must be one no shorter run could have served
// (document.tailLines moves the fewest that leave the block its room): every line a
// portion keeps back but the first pushes the block one leading further down the
// page it opens on, so the page after fits the block under moved lines only when the
// portion's shape's lead above its first line, every moved line and the block's
// first kept piece fill the page's body — with one line fewer they would not, and
// the block would run over the body's foot. The lines count only as moved when they
// would have fitted in this page's body below the lines that end it, as they did
// before they moved: a portion that simply filled the page leaves its remainder to
// the page after, and that page's lines are the heading's next portion, as many as
// fit there, not a run that made room for the block. A run moved for no want of room
// would still pass the tolerance above with the count it made up.
func layoutHeadingSitsAtTheFoot(last []pdfreport.TestRun, shapes []pdfreport.TestShape, moved, blockFirst int) bool {
	leading, ok := headingLeadings[last[0].Size]
	if !ok {
		return false
	}

	foot := pdfreport.BodyBottom()
	lastSlotBottom := last[0].Y + last[0].Size - leading

	// The heading lines that open the page after moved from this one only when it
	// held them before they moved: the last of them stood on the page, its slot's
	// bottom at the foot or above it. Only then is the count of moved lines the page
	// after's to hold to the fewest.
	if moved > 1 && lastSlotBottom-moved*leading >= foot &&
		layoutHeadingLeadOn(shapes)+(moved-1)*leading+blockFirst <= pdfreport.BodyHeight() {
		return false
	}

	tolerance := moved*leading + blockFirst + leading + (leading - last[0].Size) + layoutHeadingExtra(last[0].Y, shapes)

	return last[0].Y-foot <= tolerance
}

// layoutHeadingLeadOn returns the room the heading's shape takes above its first
// line, in points: the --ring rule's gap under a section heading, the one shape the
// kinds draw above their lines. A per-target heading's --gold rule stands at the
// line's left and a Resource details ID heading's band lies behind it, so neither
// takes any (layout.go's tallTail.lead).
func layoutHeadingLeadOn(shapes []pdfreport.TestShape) int {
	for _, shape := range shapes {
		for _, rect := range shape.Rects {
			if shape.Op == "S" && rect.H == 0 && rect.W >= headingColumnWidth {
				return headingRuleExtra
			}
		}
	}

	return 0
}

// layoutHeadingExtra returns the room the heading's shape adds under its line, in
// points: the --ring rule's gap under a section heading, drawn above the line, or
// the foot of the band behind a Resource details ID heading, drawn as a fill that
// holds the line. A per-target heading's --gold rule at the line's left adds
// nothing under it. The room is taken from the shapes the page draws, as
// layout.go's headingStyle.indentOf and tallHeading add it.
func layoutHeadingExtra(y int, shapes []pdfreport.TestShape) int {
	extra := 0

	for _, shape := range shapes {
		for _, rect := range shape.Rects {
			switch shape.Op {
			case "f":
				if rect.W >= headingColumnWidth && rect.Y <= y && y <= rect.Y+rect.H {
					extra = max(extra, headingBandExtra)
				}
			case "S":
				if rect.H == 0 && rect.W >= headingColumnWidth && rect.Y > y {
					extra = max(extra, headingRuleExtra)
				}
			}
		}
	}

	return extra
}

// layoutHeadingRuns reports whether every run is drawn at one of the heading
// sizes, so the line is a heading's.
func layoutHeadingRuns(runs []pdfreport.TestRun) bool {
	for _, run := range runs {
		if !headingSizes[run.Size] {
			return false
		}
	}

	return len(runs) > 0
}

// layoutHeadingLinesAlike reports whether the two lines are drawn the same way:
// as many runs each, in the same font, at the same size and in the same ink, so
// two headings of one kind in a row are no continuation of one heading.
func layoutHeadingLinesAlike(last, first []pdfreport.TestRun) bool {
	if !layoutHeadingRuns(first) || len(first) != len(last) {
		return false
	}

	for i, run := range last {
		if run.Font != first[i].Font || run.Size != first[i].Size || run.Colour != first[i].Colour {
			return false
		}
	}

	return true
}

// layoutLines returns a page's runs grouped by baseline in drawing order, its
// highest line first: the page's furniture, under the body's foot, is left out.
func layoutLines(page []pdfreport.TestRun) [][]pdfreport.TestRun {
	lines := make([][]pdfreport.TestRun, 0, len(page))

	for _, run := range page {
		if run.Y <= pdfreport.BodyBottom() {
			// The page's furniture, or an edge no body line reaches.
			continue
		}

		if n := len(lines); n > 0 && lines[n-1][0].Y == run.Y {
			lines[n-1] = append(lines[n-1], run)

			continue
		}

		lines = append(lines, []pdfreport.TestRun{run})
	}

	return lines
}

// lowestLine returns the runs of a page's lowest line, the one drawn last.
func lowestLine(page []pdfreport.TestRun) []pdfreport.TestRun {
	if len(page) == 0 {
		return nil
	}

	lowest := page[0].Y
	for _, run := range page {
		lowest = min(lowest, run.Y)
	}

	var last []pdfreport.TestRun

	for _, run := range page {
		if run.Y == lowest {
			last = append(last, run)
		}
	}

	return last
}

// checkLayoutDrawsItsTextOnce fails the test when the document's text, joined
// page by page and run by run, is not what was drawn into it: a page break that
// moved a heading chain must neither lose a character nor draw one twice.
func checkLayoutDrawsItsTextOnce(t *testing.T, style layoutHeadingStyle, filler, lines int, pages [][]pdfreport.TestRun) {
	t.Helper()

	want := strings.Repeat(fillerText, filler) + strings.Repeat(chainValue(style), chainHeadings) +
		style.text(lines) + afterText

	var drawn strings.Builder

	for _, page := range pages {
		for _, run := range page {
			drawn.WriteString(run.Text)
		}
	}

	if got := drawn.String(); got != want {
		t.Fatalf("layout: %d filler line(s) and %s of %d line(s) draw %d characters over %d page(s), want %d: the document lost, cut or repeated text at its page breaks",
			filler, style.name, lines, len(got), len(pages), len(want))
	}
}

// layoutHeadingChars returns how many characters of letter one line of a heading
// in font at size holds over the report's content width, less indent points the
// heading's shape stands its text in from the column's left edge (layout.go's
// marginLeft, contentWidth, goldRuleOffset and bandPad). A heading's value wraps
// at the boundaries of its escaped form, one character at a time, so the count
// follows from the font's advance at that size and the column the heading draws
// in, and it changes with either: a style's text is one character repeated.
func layoutHeadingChars(font string, size, indent int, letter string) int {
	width := (pdfreport.ContentWidth() - indent) * milli

	chars := 1
	for pdfreport.TextWidth(font, size, strings.Repeat(letter, chars+1)) <= width {
		chars++
	}

	return chars
}

// layoutHeadingStyle is the style of the block heading the sweep draws after its
// chain, and of the chain itself: the heading no page holds whole whose last
// portion's last lines move on to the next page with the block they are kept with.
type layoutHeadingStyle struct {
	// name names the style for a failure message.
	name string
	// font and size are the font resource and the type size of the heading's lines.
	font string
	size int
	// leading is the distance between the heading's lines, in points.
	leading int
	// chars is how many characters of the style's text one line holds.
	chars int
	// letter is the character the block heading's text repeats, which tells its
	// lines from the chain's, whose every character is a "c".
	letter string
	// draw draws the style's heading holding text.
	draw func(d *pdfreport.TestDocument, text string)
	// shape returns the one shape the style draws on a page whose portion of the
	// heading runs from the line first down to the line last, and false for a style
	// that draws none.
	shape func(first, last pdfreport.TestRun) (pdfreport.TestShape, bool)
}

// text returns the block heading's own text for lines lines: one character of the
// style repeated, which the wrap breaks into lines of the style's width.
func (s layoutHeadingStyle) text(lines int) string {
	return strings.Repeat(s.letter, s.chars*lines)
}

// layoutHeadingStyles returns the styles the sweep draws the block heading, and the
// chain above it, in: a value heading in --accent with no shape, as the sweep drew
// it first, and the three headings whose kind the report marks with a shape — a
// comparison's per-target heading with its --gold rule, a Resource details ID
// heading on its --surface-2 band, and a section heading under its --ring rule
// (PRD #584 milestone 1b, decision 6). Every value is the layout's own: the type
// size and leading of the heading's level, the text's offset after its shape and
// how many characters of its text one line holds.
func layoutHeadingStyles() []layoutHeadingStyle {
	width := pdfreport.ContentWidth()

	valueSize, valueLeading := pdfreport.HeadingSize(3), pdfreport.HeadingLeading(3)
	goldSize, goldLeading := pdfreport.HeadingSize(1), pdfreport.HeadingLeading(1)
	bandSize, bandLeading := pdfreport.HeadingSize(2), pdfreport.HeadingLeading(2)
	sectionSize, sectionLeading := pdfreport.HeadingSize(1), pdfreport.HeadingLeading(1)

	return []layoutHeadingStyle{
		{
			name:    "a value heading without a shape",
			font:    "F3",
			size:    valueSize,
			leading: valueLeading,
			chars:   layoutHeadingChars("F3", valueSize, 0, "a"),
			letter:  "a",
			draw:    func(d *pdfreport.TestDocument, text string) { d.ValueHeading(3, text) },
		},
		{
			name:    "a per-target heading with its gold rule",
			font:    "F3",
			size:    goldSize,
			leading: goldLeading,
			chars:   layoutHeadingChars("F3", goldSize, pdfreport.GoldRuleOffset(), "g"),
			letter:  "g",
			draw:    func(d *pdfreport.TestDocument, text string) { d.TargetHeading(text) },
			shape: func(first, last pdfreport.TestRun) (pdfreport.TestShape, bool) {
				// The gold rule stands at the heading's left, from the first line's
				// slot top down to the last line's slot bottom.
				top := first.Y + goldSize
				bottom := last.Y + goldSize - goldLeading

				return pdfreport.TestShape{Op: "f", Rects: []pdfreport.TestRect{
					{X: pdfreport.MarginLeft(), Y: bottom, W: pdfreport.GoldRuleWidth(), H: top - bottom},
				}}, true
			},
		},
		{
			name:    "a resource ID heading with its band",
			font:    "F3",
			size:    bandSize,
			leading: bandLeading,
			chars:   layoutHeadingChars("F3", bandSize, pdfreport.BandPad(), "b"),
			letter:  "b",
			draw:    func(d *pdfreport.TestDocument, text string) { d.IDHeading(2, text) },
			shape: func(first, last pdfreport.TestRun) (pdfreport.TestShape, bool) {
				// The band lies behind the lines, from the first line's slot top down
				// to the last line's slot bottom, and its foot reaches bandBelow under
				// them.
				top := first.Y + bandSize
				bottom := last.Y + bandSize - bandLeading - headingBandExtra

				return pdfreport.TestShape{Op: "f", Rects: []pdfreport.TestRect{
					{X: pdfreport.MarginLeft(), Y: bottom, W: width, H: top - bottom},
				}}, true
			},
		},
		{
			name:    "a section heading with its ring rule",
			font:    "F2",
			size:    sectionSize,
			leading: sectionLeading,
			chars:   layoutHeadingChars("F2", sectionSize, 0, "x"),
			letter:  "x",
			draw:    func(d *pdfreport.TestDocument, text string) { d.TitleHeading(1, text) },
			shape: func(first, _ pdfreport.TestRun) (pdfreport.TestShape, bool) {
				// The ring rule runs above the portion's first line, headingRuleGap
				// over the line's own top.
				return pdfreport.TestShape{Op: "S", Rects: []pdfreport.TestRect{
					{X: pdfreport.MarginLeft(), Y: first.Y + sectionSize + headingRuleExtra, W: width, H: 0},
				}}, true
			},
		},
	}
}

// checkLayoutHeadingShape fails the test for every page holding lines of the
// style's heading that does not draw exactly the style's one shape, spanning exactly
// those lines: the --gold rule at a per-target heading's left or the --surface-2 band
// behind a Resource details ID heading's lines across them, and the --ring rule
// headingRuleGap above a section heading's first line.
//
// The shape is what a page's portion of the heading is drawn with, and a heading no
// page holds whole gives the last lines of its last portion to the block that
// follows it (document.moveTail): the portion left on the old page must draw its
// shape again at the height of the lines it still holds, and the lines that moved on
// must open the next page with a shape of their own. A shape left at the height of
// the longer portion runs below the lines the page holds, into its foot, and a
// portion that moved without its shape leaves its lines bare. The document draws no
// other shape, so the style's shape is the page's only one.
func checkLayoutHeadingShape(t *testing.T, style layoutHeadingStyle, filler, lines int, pages [][]pdfreport.TestRun, shapes [][]pdfreport.TestShape) {
	t.Helper()

	if style.shape == nil {
		// The value heading draws no shape: there is none of its own to hold to the
		// lines a page keeps.
		return
	}

	for index, page := range pages {
		heading := layoutStyleLines(style, page)
		if len(heading) == 0 {
			continue
		}

		first, last := heading[0][0], heading[len(heading)-1][0]
		want, _ := style.shape(first, last)

		if got := layoutStyleShapes(shapes[index], want); len(got) != 1 || got[0].Op != want.Op || !slices.Equal(got[0].Rects, want.Rects) {
			t.Errorf("layout: %d filler line(s) and %s of %d line(s) draw %d page(s), and page %d holds %d line(s) of the heading from y %d pt down to y %d pt but draws %v, want exactly one %s %v: every page holding lines of a heading no page holds whole carries the shape of its kind over exactly those lines, over the first line's slot top and down to the last line's slot bottom, or headingRuleGap above the first line (PRD #584 milestone 1b, decision 6)",
				filler, style.name, lines, len(pages), index+1, len(heading), first.Y, last.Y,
				describeShapes(got), want.Op, want.Rects)
		}
	}
}

// describeShapes spells a page's shapes out for a failure message.
func describeShapes(shapes []pdfreport.TestShape) string {
	if len(shapes) == 0 {
		return "none of the heading's"
	}

	var b strings.Builder

	for _, shape := range shapes {
		if b.Len() > 0 {
			b.WriteString(" and ")
		}

		fmt.Fprintf(&b, "%s %v", shape.Op, shape.Rects)
	}

	return b.String()
}

// layoutStyleShapes returns the page's shapes that hold the portion of the heading
// the wanted shape spans: those whose rectangle overlaps it, so the chain's own
// headings above the portion are no more taken for it than a later block's fill.
func layoutStyleShapes(shapes []pdfreport.TestShape, want pdfreport.TestShape) []pdfreport.TestShape {
	low, high := want.Rects[0].Y, want.Rects[0].Y+want.Rects[0].H

	var holding []pdfreport.TestShape

	for _, shape := range shapes {
		for _, rect := range shape.Rects {
			if rect.Y <= high && rect.Y+rect.H >= low {
				holding = append(holding, shape)

				break
			}
		}
	}

	return holding
}

// layoutStyleLines returns the page's lines of the block heading, its highest first:
// one line per baseline, in drawing order. The block heading's own text repeats the
// style's letter, which no other line of the document holds: the chain's headings
// repeat a "c", the filler line and the block's body line are the report's words,
// and no heading of the chain or of the block is drawn at the style's size in its
// font without being one of them.
func layoutStyleLines(style layoutHeadingStyle, page []pdfreport.TestRun) [][]pdfreport.TestRun {
	var lines [][]pdfreport.TestRun

	for _, run := range page {
		if run.Text == "" || run.Font != style.font || run.Size != style.size || strings.Trim(run.Text, style.letter) != "" {
			continue
		}

		if n := len(lines); n > 0 && lines[n-1][0].Y == run.Y {
			lines[n-1] = append(lines[n-1], run)

			continue
		}

		lines = append(lines, []pdfreport.TestRun{run})
	}

	return lines
}

// layoutTailsMovedWithTheBlock counts the pages of the document that end with lines
// of the style's heading that the page after continues, with the block's own body
// line under them: the page breaks document.moveTail makes, where a heading no page
// holds whole gave up the last lines of its last portion to the block it is kept
// with. A sweep that never reaches one has not drawn a portion of two shapes.
func layoutTailsMovedWithTheBlock(style layoutHeadingStyle, pages [][]pdfreport.TestRun) int {
	if style.shape == nil {
		return 0
	}

	moved := 0

	for index := 0; index+1 < len(pages); index++ {
		last := lowestLine(pages[index])
		if len(last) == 0 || last[0].Font != style.font || last[0].Size != style.size ||
			last[0].Text == "" || strings.Trim(last[0].Text, style.letter) != "" {
			continue
		}

		opening := layoutStyleLines(style, pages[index+1])
		if len(opening) == 0 {
			continue
		}

		for _, run := range pages[index+1] {
			if run.Text == afterText && run.Y < opening[0][0].Y {
				moved++

				break
			}
		}
	}

	return moved
}

// The sweep of TestLayoutKeepsABoxHeaderOffTheFootOfAPage: a box of boxLines
// item lines, drawn after a number of body lines that walks the box's header
// down the page.
const (
	// boxFillerLines is how many body lines the sweep draws before the box: one
	// more moves the box down by one body line (12 pt), from the top of the page
	// to its foot, past the point where the heading and its first item no longer
	// both fit and the box moves whole to the next page.
	boxFillerLines = 56
	// boxLines is how many item lines the box holds: more than a page's body, so
	// a box that starts high on a page continues on the next one.
	boxLines = 70
)

// boxHeadingText heads the box of the sweep.
const boxHeadingText = "A boxed section near the foot of a page"

// boxItemText returns the text of the box's item at index, counted from 0.
func boxItemText(index int) string {
	return fmt.Sprintf("Box line %d.", index+1)
}

// boxBodyStart returns the box's fill: the report's own content area, which the
// sweep's document draws the box across (layout.go's marginLeft and
// contentWidth).
func boxBodyStart() (left, width int) {
	return pdfreport.MarginLeft(), pdfreport.ContentWidth()
}

// TestLayoutKeepsABoxHeaderOffTheFootOfAPage pins the layout's box rule at the
// level that can put a box's header at the foot of a page: a box's heading is
// never the last text on a page, and a box that continues on the next page has
// its frame drawn on every page its text reaches, so no text of it stands
// outside its fill.
//
// Criterion (PRD #584 milestone 1b, Unit): boxes across pages — in a layout test
// that builds a box near a page's end, a box's heading is never the last text on
// a page, and every text run of a box that spans pages lies inside a fill of that
// box drawn on its own page.
func TestLayoutKeepsABoxHeaderOffTheFootOfAPage(t *testing.T) {
	t.Parallel()

	moved, spanning := 0, 0

	for filler := 0; filler <= boxFillerLines; filler++ {
		pages, shapes := drawBoxLayout(filler)

		checkBoxLinesAreDrawnOnce(t, filler, pages)

		headingPage := -1

		for index, page := range pages {
			if last := lowestLine(page); len(last) > 0 && last[0].Text == boxHeadingText {
				t.Errorf("layout: %d filler line(s) draw %d page(s), and page %d ends its text with the box's heading, so the heading alone sits at the foot of the page: a box's heading never ends a page (PRD, Look, Boxes across pages)",
					filler, len(pages), index+1)
			}

			for _, run := range page {
				if !isBoxRun(run) {
					continue
				}

				if run.Text == boxHeadingText {
					headingPage = index
				}

				if !insideTheBoxFrame(shapes[index], run) {
					t.Errorf("layout: %d filler line(s) draw the box's line %s on page %d outside the box's own fill, so the box is not drawn again on that page (PRD, Look, Boxes across pages)",
						filler, shortened(run.Text), index+1)
				}
			}
		}

		if headingPage < 0 {
			t.Fatalf("layout: %d filler line(s) draw no box heading", filler)
		}

		if headingPage > 0 {
			moved++
		}

		if boxLinePages(pages) > 1 {
			spanning++
		}
	}

	if moved == 0 {
		t.Fatalf("no case of the sweep of %d filler line counts moved the box to a page after its filler, so the sweep never reached the page break this test is about",
			boxFillerLines)
	}

	if spanning == 0 {
		t.Fatalf("no case of the sweep of %d filler line counts drew the box on more than one page, so no box of the sweep continued on a new page",
			boxFillerLines)
	}

	t.Logf("%d cases of the sweep moved the box to a new page; %d drew it on more than one page", moved, spanning)
}

// drawBoxLayout draws the test's document: filler body lines, then the box.
func drawBoxLayout(filler int) ([][]pdfreport.TestRun, [][]pdfreport.TestShape) {
	d := pdfreport.NewTestDocument()

	for range filler {
		d.Body(fillerText)
	}

	d.Box(boxHeadingText, boxLines)

	return d.Pages(), d.Shapes()
}

// isBoxRun reports whether the run belongs to the box of the sweep: its heading,
// one of its item lines or an item's bullet.
func isBoxRun(run pdfreport.TestRun) bool {
	return run.Text == boxHeadingText || strings.HasPrefix(run.Text, "Box line ") || run.Text == "•"
}

// insideTheBoxFrame reports whether the run starts inside a fill of the box's
// own width on the run's page.
func insideTheBoxFrame(shapes []pdfreport.TestShape, run pdfreport.TestRun) bool {
	boxBodyLeft, boxBodyWidth := boxBodyStart()

	for _, shape := range shapes {
		if shape.Op != "f" {
			continue
		}

		for _, rect := range shape.Rects {
			if rect.X != boxBodyLeft || rect.W != boxBodyWidth {
				continue
			}

			if run.X >= rect.X && run.X <= rect.X+rect.W && run.Y >= rect.Y && run.Y <= rect.Y+rect.H {
				return true
			}
		}
	}

	return false
}

// boxLinePages returns how many pages draw a line of the box.
func boxLinePages(pages [][]pdfreport.TestRun) int {
	count := 0

	for _, page := range pages {
		for _, run := range page {
			if isBoxRun(run) {
				count++

				break
			}
		}
	}

	return count
}

// checkBoxLinesAreDrawnOnce fails the test when a page break inside the box lost
// or repeated one of its lines.
func checkBoxLinesAreDrawnOnce(t *testing.T, filler int, pages [][]pdfreport.TestRun) {
	t.Helper()

	counts := make(map[string]int)

	for _, page := range pages {
		for _, run := range page {
			counts[run.Text]++
		}
	}

	if got := counts[boxHeadingText]; got != 1 {
		t.Errorf("layout: %d filler line(s) draw the box's heading %d time(s), want once", filler, got)
	}

	for index := range boxLines {
		if got := counts[boxItemText(index)]; got != 1 {
			t.Errorf("layout: %d filler line(s) draw the box's item %s %d time(s), want once: a page break inside a box must neither lose nor repeat a line",
				filler, boxItemText(index), got)

			break
		}
	}
}

// The sweep of TestLayoutKeepsATileRowAndAWorkloadCardWhole: a block that moves
// whole, drawn after a number of body lines that walks it down the page.
const (
	// blockFillerLines is how many body lines the sweep draws before the block:
	// the same sweep helps the box of TestLayoutKeepsABoxHeaderOffTheFootOfAPage,
	// one more line moving the block down by one body line (12 pt).
	blockFillerLines = 56
	// cardHeadingText heads the workload card of the sweep.
	cardHeadingText = "A workload card near the foot of a page"
	// cardLines is how many body lines the card holds: few enough that the card
	// fits a page's body, so it moves whole rather than continuing.
	cardLines = 3
)

// tileTexts are the words and figures the tile row of the sweep draws: the three
// fits' badges, the counts, the two captions.
var tileTexts = map[string]bool{
	"Direct": true, "Partial": true, "None": true,
	"1": true, "2": true, "3": true, "6": true,
	"of 6 resources": true, "resources in total": true,
}

// TestLayoutKeepsATileRowAndAWorkloadCardWhole pins the layout's rule that a tile
// row and a workload card that fits a page's body move whole to the next page:
// none of their text reaches two pages. A report's Workloads section can put a
// card at the foot of a page, but no report of today's data puts the tile row
// there, so only the layout walks it through a page break.
//
// Criterion (PRD #584 milestone 1b, Unit): boxes across pages — the banner, a tile
// row and a workload card that fits a page's body never span two pages.
func TestLayoutKeepsATileRowAndAWorkloadCardWhole(t *testing.T) {
	t.Parallel()

	t.Run("a tile row", func(t *testing.T) {
		t.Parallel()

		moved := 0

		for filler := 0; filler <= blockFillerLines; filler++ {
			pages := drawTilesLayout(filler)

			if page := blockPage(t, filler, "tile row", pages, isTileRun); page > 0 {
				moved++
			}
		}

		if moved == 0 {
			t.Fatalf("no case of the sweep of %d filler line counts moved the tile row to a page after its filler, so the sweep never reached the page break this test is about",
				blockFillerLines)
		}

		t.Logf("%d cases of the sweep moved the tile row to a new page", moved)
	})

	t.Run("a workload card", func(t *testing.T) {
		t.Parallel()

		moved := 0

		for filler := 0; filler <= blockFillerLines; filler++ {
			pages, shapes := drawCardLayout(filler)

			page := blockPage(t, filler, "workload card", pages, isCardRun)
			if page > 0 {
				moved++
			}

			for _, run := range pages[page] {
				if !isCardRun(run) {
					continue
				}

				if !insideTheBoxFrame(shapes[page], run) {
					t.Errorf("layout: %d filler line(s) draw the card's line %s on page %d outside the card's own fill",
						filler, shortened(run.Text), page+1)
				}
			}
		}

		if moved == 0 {
			t.Fatalf("no case of the sweep of %d filler line counts moved the workload card to a page after its filler, so the sweep never reached the page break this test is about",
				blockFillerLines)
		}

		t.Logf("%d cases of the sweep moved the workload card to a new page", moved)
	})
}

// drawTilesLayout draws the test's document: filler body lines, then the tile
// row.
func drawTilesLayout(filler int) [][]pdfreport.TestRun {
	d := pdfreport.NewTestDocument()

	for range filler {
		d.Body(fillerText)
	}

	d.Tiles()

	return d.Pages()
}

// drawCardLayout draws the test's document: filler body lines, then the card.
func drawCardLayout(filler int) ([][]pdfreport.TestRun, [][]pdfreport.TestShape) {
	d := pdfreport.NewTestDocument()

	for range filler {
		d.Body(fillerText)
	}

	d.Card(cardHeadingText, cardLines)

	return d.Pages(), d.Shapes()
}

// isTileRun reports whether the run belongs to the tile row of the sweep.
func isTileRun(run pdfreport.TestRun) bool {
	return tileTexts[run.Text]
}

// isCardRun reports whether the run belongs to the card of the sweep: its
// heading, one of its lines or a line's bullet.
func isCardRun(run pdfreport.TestRun) bool {
	return run.Text == cardHeadingText || strings.HasPrefix(run.Text, "Card line ") || run.Text == "•"
}

// blockPage returns the page every run of a block that moves whole is drawn on,
// and fails the test for a block whose text reaches a second page.
func blockPage(t *testing.T, filler int, name string, pages [][]pdfreport.TestRun, isBlock func(pdfreport.TestRun) bool) int {
	t.Helper()

	found := -1

	for index, page := range pages {
		for _, run := range page {
			if !isBlock(run) {
				continue
			}

			if found < 0 {
				found = index

				continue
			}

			if index != found {
				t.Fatalf("layout: %d filler line(s) draw the %s on page %d and page %d: a block that fits a page's body never spans two pages (PRD, Look, Boxes across pages)",
					filler, name, found+1, index+1)
			}
		}
	}

	if found < 0 {
		t.Fatalf("layout: %d filler line(s) draw no %s", filler, name)
	}

	return found
}

// The sweep of TestLayoutOpensABoxRightAfterAHeading: a heading, then a box
// opened straight after it with no measure of the two first, drawn after a
// number of body lines that walks the heading down the page.
const (
	// boxAfterHeadingFillerLines is how many body lines the sweep draws before
	// the heading: one more moves the heading down by one body line (12 pt),
	// from the top of the page to its foot, past the point where the box's first
	// item no longer fits under the heading.
	boxAfterHeadingFillerLines = 56
	// boxAfterHeadingLines is how many item lines the box holds: more than the
	// room a heading near the foot of a page leaves, so the box continues on the
	// next page.
	boxAfterHeadingLines = 12
)

// boxAfterHeadingSectionText heads the section of the sweep: the heading the box
// is opened under.
const boxAfterHeadingSectionText = "A section near the foot of a page"

// boxAfterHeadingText heads the box of the sweep, drawn inside it.
const boxAfterHeadingText = "A box opened right after the section heading"

// boxAfterHeadingItemText returns the text of the box's item at index, counted
// from 0.
func boxAfterHeadingItemText(index int) string {
	return fmt.Sprintf("Box line %d.", index+1)
}

// TestLayoutOpensABoxRightAfterAHeading pins the layout at the one place a box's
// opening meets a kept heading chain: a section heading, then a box opened
// straight after it, its own heading drawn inside the box and its items after
// that, with no measure of the heading, the box and its first item first. No
// report of today does (report.noticeBox measures its heading and the box's first
// item together, and draw.go's drawBox leaves the measuring to its caller), but
// the page break that the box's own heading makes then reaches document.ensure
// with a box open and a chain pending, where cutting the old page back to the
// chain's shape index leaves the box's fill placeholder behind and draw.go's
// closePart indexes a shape its page no longer holds. The section heading's own
// keepWithHeading only covers a box opening shorter than keepWithHeading points,
// which is why the sweep draws a heading inside the box: a box with no block of
// its own under the section heading keeps room for its first line and never
// reaches the cut.
//
// Criterion (PRD #584 milestone 1b, Unit): boxes across pages — a box opened
// under a heading never panics the layout, never leaves a heading alone at the
// foot of a page, and has its frame drawn on every page the box reaches; a page
// break inside it neither loses nor repeats a line.
func TestLayoutOpensABoxRightAfterAHeading(t *testing.T) {
	t.Parallel()

	breaks, spanning := 0, 0

	for filler := 0; filler <= boxAfterHeadingFillerLines; filler++ {
		pages, shapes, panicked := drawBoxAfterHeading(filler)

		if panicked != nil {
			t.Errorf("layout: %d filler line(s) draw a section heading, open a box straight after it and draw the box's own heading in it, and the layout panics: %v: a box opened under a heading must not panic the layout, whatever the page break under it does (PRD, Look, Boxes across pages)",
				filler, panicked)

			continue
		}

		if len(pages) > 1 {
			breaks++
		}

		checkBoxAfterHeadingLinesAreDrawnOnce(t, filler, pages)

		reached := 0

		for index, page := range pages {
			if last := lowestLine(page); len(last) > 0 &&
				(last[0].Text == boxAfterHeadingSectionText || last[0].Text == boxAfterHeadingText) {
				t.Errorf("layout: %d filler line(s) draw %d page(s), and page %d ends its text with the heading %s, so the heading alone sits at the foot of the page: a heading never ends a page (PRD, Tables and page breaks)",
					filler, len(pages), index+1, shortened(last[0].Text))
			}

			drawn := 0

			for _, run := range page {
				if !isBoxAfterHeadingRun(run) {
					continue
				}

				drawn++

				if !insideTheBoxFrame(shapes[index], run) {
					t.Errorf("layout: %d filler line(s) draw the box's line %s on page %d outside the box's own fill, so the box is not drawn again on that page (PRD, Look, Boxes across pages)",
						filler, shortened(run.Text), index+1)
				}
			}

			if drawn > 0 {
				reached++
			}
		}

		if reached > 1 {
			spanning++
		}
	}

	if breaks == 0 {
		t.Fatalf("no case of the sweep of %d filler line counts drew a second page, so the sweep never reached the page break this test is about",
			boxAfterHeadingFillerLines)
	}

	if spanning == 0 {
		t.Fatalf("no case of the sweep of %d filler line counts drew the box on more than one page, so no box of the sweep continued on a new page",
			boxAfterHeadingFillerLines)
	}

	t.Logf("%d cases of the sweep drew a second page; %d drew the box on more than one page", breaks, spanning)
}

// drawBoxAfterHeading draws the test's document — filler body lines, the
// heading, then the box — and recovers a panic of the layout, which it returns:
// a panic in one case of the sweep must not hide the others.
func drawBoxAfterHeading(filler int) (pages [][]pdfreport.TestRun, shapes [][]pdfreport.TestShape, panicked any) {
	d := pdfreport.NewTestDocument()

	for range filler {
		d.Body(fillerText)
	}

	defer func() { panicked = recover() }()

	d.BoxAfterHeading(boxAfterHeadingSectionText, boxAfterHeadingText, boxAfterHeadingLines)

	return d.Pages(), d.Shapes(), nil
}

// isBoxAfterHeadingRun reports whether the run belongs to the box of the sweep:
// its heading, one of its item lines or an item's bullet.
func isBoxAfterHeadingRun(run pdfreport.TestRun) bool {
	return run.Text == boxAfterHeadingText || strings.HasPrefix(run.Text, "Box line ") || run.Text == "•"
}

// checkBoxAfterHeadingLinesAreDrawnOnce fails the test when a page break under
// the heading lost or repeated one of the box's lines or the heading itself.
func checkBoxAfterHeadingLinesAreDrawnOnce(t *testing.T, filler int, pages [][]pdfreport.TestRun) {
	t.Helper()

	counts := make(map[string]int)

	for _, page := range pages {
		for _, run := range page {
			counts[run.Text]++
		}
	}

	if got := counts[boxAfterHeadingSectionText]; got != 1 {
		t.Errorf("layout: %d filler line(s) draw the heading the box is opened under %d time(s), want once", filler, got)
	}

	if got := counts[boxAfterHeadingText]; got != 1 {
		t.Errorf("layout: %d filler line(s) draw the box's own heading %d time(s), want once", filler, got)
	}

	for index := range boxAfterHeadingLines {
		if got := counts[boxAfterHeadingItemText(index)]; got != 1 {
			t.Errorf("layout: %d filler line(s) draw the box's item %s %d time(s), want once: a page break under a heading must neither lose nor repeat a line",
				filler, boxAfterHeadingItemText(index), got)

			break
		}
	}
}

// tileRects returns the outlines of the tiles of a page's tile row, in x order:
// the row's rectangles are the only stroked paths its page draws.
func tileRects(shapes []pdfreport.TestShape) []pdfreport.TestRect {
	rects := make([]pdfreport.TestRect, 0, len(shapes))

	for _, shape := range shapes {
		if shape.Op != "S" || len(shape.Rects) != 1 {
			continue
		}

		rects = append(rects, shape.Rects[0])
	}

	slices.SortFunc(rects, func(a, b pdfreport.TestRect) int { return a.X - b.X })

	return rects
}

// tileOf returns the tile whose outline holds the run's start, and whether there
// is one.
func tileOf(tiles []pdfreport.TestRect, run pdfreport.TestRun) (pdfreport.TestRect, bool) {
	for _, tile := range tiles {
		if run.X >= tile.X && run.X < tile.X+tile.W {
			return tile, true
		}
	}

	return pdfreport.TestRect{}, false
}

// isFigureRun reports whether the run's text holds only what a figure holds: the
// euro sign, digits, the thousands' commas and the decimal point. A tile's label
// and its caption hold letters.
func isFigureRun(run pdfreport.TestRun) bool {
	if run.Text == "" {
		return false
	}

	for _, r := range run.Text {
		if !strings.ContainsRune("0123456789,.\u20ac", r) {
			return false
		}
	}

	return true
}

// TestLayoutKeepsATilesFigureInsideItsTile pins the summary's tile row against
// a figure longer than the row holds: one wider than the tile's inner width at
// the smallest size draw.go's tileRow shrinks a figure to, which runs past its
// tile's outline into the tile beside it (draw.go, tileRow: the figure is one
// line, and it shrinks no further than tileFigureMin). The row a report draws
// holds one tile per fit and, with estimates, the estimate's tile (PRD #584
// milestone 1b, decision 13: no tile counts the resources in total).
//
// Criterion (PRD #584 milestone 1b, Unit): boxes across pages — the summary's
// tiles: no run of a tile reaches outside that tile's outline, and the whole
// figure is still drawn, however many lines it takes.
func TestLayoutKeepsATilesFigureInsideItsTile(t *testing.T) {
	t.Parallel()

	// figure is an amount of more digits than the domain's Money holds, written
	// the way words.euros writes an amount with cents: at the smallest size
	// tileRow shrinks a figure to, it is wider than a tile's inside at
	// tileFigureMin, so it wraps onto two lines and the sweep reaches the overflow
	// this test is about. No report draws it: every amount a report can draw fits
	// its tile on one line there, and the hook is what lets the sweep give the row
	// a longer figure.
	const figure = "\u20ac922,337,203,685,477,580,700.00"

	d := pdfreport.NewTestDocument()
	d.TilesWithEstimate(figure)

	pages, shapes := d.Pages(), d.Shapes()

	if len(pages) != 1 {
		t.Fatalf("the tile row of a summary with estimates draws %d page(s), want one: the sweep draws the row alone", len(pages))
	}

	tiles := tileRects(shapes[0])
	if len(tiles) != 4 {
		t.Fatalf("the tile row draws %d tile outlines, want the summary's four (three fits and the estimate)", len(tiles))
	}

	for _, run := range pages[0] {
		tile, ok := tileOf(tiles, run)
		if !ok {
			t.Fatalf("the tile row draws the run %s at x %d pt, outside every tile's outline", shortened(run.Text), run.X)
		}

		left := run.X * milli
		right := left + pdfreport.TextWidth(run.Font, run.Size, run.Text)

		if left < tile.X*milli || right > (tile.X+tile.W)*milli {
			t.Errorf("the tile whose outline runs from x %d pt to x %d pt draws the run %s from x %s pt to x %s pt in the %d pt size, so the run reaches past its tile (PRD, Look: a tile's figure stays inside its tile)",
				tile.X, tile.X+tile.W, shortened(run.Text), points(left), points(right), run.Size)
		}
	}

	var drawn strings.Builder

	lines := 0

	estimate := tiles[len(tiles)-1]

	for _, run := range pages[0] {
		if run.X < estimate.X || run.X >= estimate.X+estimate.W || !isFigureRun(run) {
			continue
		}

		lines++
		drawn.WriteString(run.Text)
	}

	if got := drawn.String(); got != figure {
		t.Errorf("the estimate's tile draws the figure %q over its runs, want %q: a figure too wide for its tile must be wrapped onto more lines inside it, never cut short or run past it",
			got, figure)
	}

	if lines < 2 {
		t.Fatalf("the estimate's tile draws its figure on %d line(s), want more than one: the sweep's figure must be wider than a tile's inside at the smallest size tileRow shrinks a figure to, so that it reaches the wrap this test is about",
			lines)
	}
}

// tileRunDescent is the clearance the test keeps between a tile's lowest
// baseline and the tile's bottom edge, in points: the descent of Helvetica at the
// caption's 8 pt, rounded up (the font's standard metrics give 0.212 × 8 pt =
// 1.7 pt), so a line whose baseline sits on the tile's edge is not taken for a
// line inside it.
const tileRunDescent = 2

// TestLayoutKeepsATilesCaptionInsideItsTile pins the summary's tile row for a
// caption that wraps onto more lines than a tile holds by default: a tile lays
// its label, its figure and then its caption downwards from its top edge (draw.go,
// tileRow), so a caption continues below its figure's last line, and a row grown
// for the figures alone leaves its last line on the tile's outline. The caption
// the report draws for the resources in total, "of N resources", is the one that
// grows: the row holds three fits and, with estimates, the estimate's tile
// (PRD #584 milestone 1b, decision 13).
//
// Criterion (PRD #584 milestone 1b, Unit): boxes across pages — the summary's
// tiles: every run of a tile stays inside that tile's outline in both
// directions, every tile of the row keeps one height, and the whole caption is
// drawn, however many lines it takes.
func TestLayoutKeepsATilesCaptionInsideItsTile(t *testing.T) {
	t.Parallel()

	// sixteenDigits is a resource count whose caption takes two lines: "of
	// 9999999999999999 resources" is wider than a tile's inside at
	// tileFigureMin, and its second line is the one a row grown for the figures
	// alone would leave on the tile's outline.
	const sixteenDigits = 9_999_999_999_999_999

	// longestCount is the longest count a tile's caption can carry, written the
	// way the report words it.
	longestCount := strconv.Itoa(math.MaxInt)

	tests := []struct {
		name     string
		draw     func(*pdfreport.TestDocument)
		captions []string
	}{
		{
			name: "an estimate beside the counts",
			draw: func(d *pdfreport.TestDocument) {
				d.TilesWithEstimate(euros(estimate.Ratio(math.MaxInt64, 1)))
			},
			captions: []string{
				"of 6 resources", "of 6 resources", "of 6 resources", "per month, estimated",
			},
		},
		{
			name: "counts of sixteen digits, only some priced",
			draw: func(d *pdfreport.TestDocument) {
				d.TilesWithEstimateAndCounts(1, 2, 3, sixteenDigits, "\u20ac1,234.00", "per month, 998 of 9999999999999999 priced")
			},
			captions: []string{
				"of 9999999999999999 resources",
				"of 9999999999999999 resources",
				"of 9999999999999999 resources",
				"per month, 998 of 9999999999999999 priced",
			},
		},
		{
			name: "the longest count, none priced",
			draw: func(d *pdfreport.TestDocument) {
				// The estimate's caption takes three lines here: "none of", the count
				// of nineteen digits, and "estimated" are wider together than a tile's
				// inside at tileFigureMin, so the row grows by two caption leadings
				// rather than one, and the em dash stands where the amount would be
				// (report.estimateTile).
				d.TilesWithEstimateAndCounts(1, 2, 3, math.MaxInt, "\u2014", "none of "+longestCount+" estimated")
			},
			captions: []string{
				"of " + longestCount + " resources",
				"of " + longestCount + " resources",
				"of " + longestCount + " resources",
				"none of " + longestCount + " estimated",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			d := pdfreport.NewTestDocument()
			test.draw(d)

			pages, shapes := d.Pages(), d.Shapes()

			if len(pages) != 1 {
				t.Fatalf("the tile row draws %d page(s), want one: the sweep draws the row alone", len(pages))
			}

			tiles := tileRects(shapes[0])
			if len(tiles) != len(test.captions) {
				t.Fatalf("the tile row draws %d tile outlines, want %d", len(tiles), len(test.captions))
			}

			for _, tile := range tiles[1:] {
				if tile.Y != tiles[0].Y || tile.H != tiles[0].H {
					t.Errorf("the tile at x %d pt runs from y %d pt to y %d pt, and the row's first tile runs from y %d pt to y %d pt: every tile of the row keeps one height",
						tile.X, tile.Y, tile.Y+tile.H, tiles[0].Y, tiles[0].Y+tiles[0].H)
				}
			}

			for _, run := range pages[0] {
				tile, ok := tileOf(tiles, run)
				if !ok {
					t.Fatalf("the tile row draws the run %s at x %d pt, outside every tile's outline", shortened(run.Text), run.X)
				}

				left := run.X * milli
				right := left + pdfreport.TextWidth(run.Font, run.Size, run.Text)

				if left < tile.X*milli || right > (tile.X+tile.W)*milli {
					t.Errorf("the tile whose outline runs from x %d pt to x %d pt draws the run %s from x %s pt to x %s pt in the %d pt size, so the run reaches past its tile",
						tile.X, tile.X+tile.W, shortened(run.Text), points(left), points(right), run.Size)
				}

				if run.Y <= tile.Y+tileRunDescent {
					t.Errorf("the tile whose outline runs from y %d pt to y %d pt draws the run %s on the baseline %d pt, at or under the tile's bottom edge plus the %d pt descent margin, so the caption lands on the tile's outline",
						tile.Y, tile.Y+tile.H, shortened(run.Text), run.Y, tileRunDescent)
				}

				if run.Y >= tile.Y+tile.H {
					t.Errorf("the tile whose outline runs from y %d pt to y %d pt draws the run %s on the baseline %d pt, at or above the tile's top edge",
						tile.Y, tile.Y+tile.H, shortened(run.Text), run.Y)
				}
			}

			for i, tile := range tiles {
				var drawn strings.Builder

				for _, run := range pages[0] {
					if isCaptionRun(run) && run.X >= tile.X && run.X < tile.X+tile.W {
						drawn.WriteString(run.Text)
					}
				}

				if got := strings.TrimRight(drawn.String(), " "); got != test.captions[i] {
					t.Errorf("the tile at x %d pt draws the caption %q over its runs, want %q: a caption too wide for its tile must be wrapped onto more lines inside it, never cut short",
						tile.X, got, test.captions[i])
				}
			}
		})
	}
}

// isCaptionRun reports whether the run is one line of a tile's caption: the
// report's own words in the furniture size, which a tile's label and figure, in
// Helvetica-Bold, are not.
func isCaptionRun(run pdfreport.TestRun) bool {
	return run.Font == "F1" && run.Size == pdfreport.FurnitureSize()
}

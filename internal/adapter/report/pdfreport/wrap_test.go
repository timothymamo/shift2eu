package pdfreport_test

// This file finds one value's drawing in the document and checks the two rules
// the PRD's Tables and page breaks gives for it: the text extracted for the
// value, joined across its wrapped lines (across page breaks too), is exactly
// the value's escaped form, and no wrap point falls inside one of the escaper's
// escape forms, so a reader never sees half an escape at a line's end.
//
// The writer draws each wrapped line of a value as its own Tj, at the x of the
// value's column, or at a line's start when the value starts one, so a value's
// lines are found by that x on later lines.

import (
	"fmt"
	"slices"
	"strconv"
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

// TestReportWrapsOnEscapeBoundaries checks the worst case of the PRD's Tables
// and page breaks on the narrowest column a report has, the resources table's
// ID cell with estimates on: a value of text.MaxLen bytes made only of
// characters the escaper rewrites grows to thousands of characters, wraps over
// many lines, and every line still ends on an escape boundary. Only an escape
// wider than the whole column could be split, and none of these is.
func TestReportWrapsOnEscapeBoundaries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
	}{
		{name: "2048 backslashes become 4096 characters", value: strings.Repeat(`\`, textMaxLen)},
		{name: "1024 two-byte runes become 6144 characters", value: strings.Repeat("\u0416", textMaxLen/2)},
		{name: "512 four-byte runes become 5120 characters", value: strings.Repeat("\U0001f600", textMaxLen/4)},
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
			file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

			wrapped := checkWrappedValue(t, file, test.value)
			if len(wrapped.chunks) < 2 {
				t.Errorf("the value is drawn on %d line, so it never reached the wrap width; its escaped form is %d characters",
					len(wrapped.chunks), len(pdfreport.EscapeValue(test.value)))
			}
		})
	}
}

// TestReportDrawsAnOverTallHeadingValueAtItsOwnSize pins the maintainer's
// decision on a heading no page holds whole (PRD #584 milestone 1b, decision 6)
// through the whole report: a resource's ID of text.MaxLen bytes makes a Resource
// details heading whose own lines are taller than a page, and the report draws it
// at the ID heading's size over every page its lines need, the --surface-2 band
// behind every one of them, and the heading's last page still continues with the
// block the heading is kept with. The resources table's cell shows the same value
// at the table's size, and neither drawing is cut, so each joins to the value's
// escaped form. The resource needs node-high-availability, which the fixture
// catalog lacks, so it is of a partial fit and Resource details draws its block
// (PRD #584 milestone 3, 6).
func TestReportDrawsAnOverTallHeadingValueAtItsOwnSize(t *testing.T) {
	t.Parallel()

	value := strings.Repeat("\u0416", textMaxLen/2)

	inv := newInventory(t, sourceName, []inventory.Resource{{
		ID:           value,
		RawType:      "AWS::EC2::Instance",
		Category:     taxonomy.ComputeVM,
		Region:       "eu-west-1",
		Capabilities: []taxonomy.Capability{taxonomy.NodeHighAvailability},
	}})

	a := assessment.AssessWith(inv, testutil.ReportCatalog(t), assessment.Options{Estimate: true})
	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	escaped := pdfreport.EscapeValue(value)

	// A piece of the value starts at an atom of its escaped form, so each starts
	// with its first escape, \u0416: the report's own words never do.
	const atom = `\u0416`

	// The size and the shape the report gives a Resource details ID heading: the
	// hooks draw a short one the way details.go draws it.
	reference := shortHeadingOf(t, resourceIDHeadingKind)

	var (
		heading   []string
		tableCell []string
		pages     []int
		last      pdfTextRun
	)

	for _, run := range file.allRuns() {
		if !strings.HasPrefix(run.Text, atom) || !strings.Contains(escaped, run.Text) {
			continue
		}

		if run.Font != "F3" {
			t.Errorf("page %d draws the value %s in the font resource /%s, want /F3, Courier, which every value from the inventory is drawn in",
				run.Page+1, shortened(run.Text), run.Font)
		}

		if !headingSizes[run.Size] {
			// The resource's ID is also drawn in the Required changes box, at the
			// body's size; the table's cell is the drawing at the table's size.
			if run.Size == pdfreport.TableSize() {
				tableCell = append(tableCell, run.Text)
			}

			continue
		}

		if run.Size != reference.size {
			t.Errorf("page %d draws the heading's line %s at %d pt, and a Resource details ID heading is drawn at %d pt: a heading keeps its own type size however long it is",
				run.Page+1, shortened(run.Text), run.Size, reference.size)
		}

		if !lineHasShape(referenceShapesOn(file, run.Page, reference), run, reference.offset) {
			t.Errorf("page %d draws the heading's line %s at x %d pt, y %d pt with no %s holding it: every page's portion of a heading keeps its shape, whatever the heading's length",
				run.Page+1, shortened(run.Text), run.X, run.Y, resourceIDHeadingKind.shape)
		}

		if len(pages) == 0 || pages[len(pages)-1] != run.Page {
			pages = append(pages, run.Page)
		}

		heading = append(heading, run.Text)
		last = run
	}

	if len(heading) == 0 {
		t.Fatalf("the document draws no line of the value at a heading's size, so the resource's own heading is not drawn at the %d pt of an ID heading",
			reference.size)
	}

	// The fixture has to reach the heading no page holds whole: its own lines,
	// at the heading's size, ask for more room than a page's body holds.
	if len(pages) < 2 {
		t.Fatalf("the heading's %d line(s) fill %d page(s), so the fixture fits one page and is not a heading taller than a page",
			len(heading), len(pages))
	}

	// No text lost, twice over: the resources table's cell and the resource's own
	// heading each show the value whole, in its escaped form.
	if got := strings.Join(heading, ""); got != escaped {
		t.Errorf("the heading draws %d characters of the value over %d page(s), and they are not its %d-character escaped form: %s",
			len(got), len(pages), len(escaped), textDifference(escaped, got))
	}

	if got := strings.Join(tableCell, ""); got != escaped {
		t.Errorf("the resources table's cell draws %d characters of the value, and they are not its %d-character escaped form: %s",
			len(got), len(escaped), textDifference(escaped, got))
	}

	// The heading's last page carries on with its block: the heading is kept with
	// the details that follow it, as a heading that fits a page is.
	lowest, found := lowestBodyLine(file.pages[last.Page])
	if !found || isHeadingLine(lowest) {
		t.Errorf("page %d ends its body with a line of the heading at y %d pt, and no line of the block the heading is kept with follows it: the heading's last page continues with its block (PRD #584 milestone 1b, decision 6)",
			last.Page+1, lowest.Y)
	}
}

// wrappedValue is one value as the writer drew it.
type wrappedValue struct {
	// chunks is one line of the value per Tj, in the order drawn.
	chunks []string
	// joined is the chunks joined: what a reader sees of the value, across its
	// wrapped lines.
	joined string
}

// allRuns returns every text run of the document, in the order the writer drew
// them.
func (f *testPDF) allRuns() []pdfTextRun {
	var runs []pdfTextRun

	for _, page := range f.pages {
		runs = append(runs, page.runs...)
	}

	return runs
}

// collectWrappedValue finds the drawing of escaped in the document and returns
// its lines, or fails the test when the document does not draw it.
func collectWrappedValue(tb testing.TB, file *testPDF, escaped string) wrappedValue {
	tb.Helper()

	runs := file.allRuns()
	if len(runs) == 0 {
		tb.Fatalf("the PDF draws no text, so it cannot show %q", escaped)
	}

	lineOf := make([]int, len(runs))
	firstOfLine := make([]bool, len(runs))

	line := -1
	previousPage, previousY := -1, 0

	for i, run := range runs {
		if i == 0 || run.Page != previousPage || run.Y != previousY {
			line++
			firstOfLine[i] = true
			previousPage, previousY = run.Page, run.Y
		}

		lineOf[i] = line
	}

	// A drawing of the value starts at a run whose text starts its escaped form
	// and ends where the escaped form ends. Several runs start the same way: a
	// wrapped chunk that repeats the escaped form's first atoms starts it too,
	// and a value drawn twice (in the title block and in About this report, say)
	// starts twice. Only a whole drawing follows the escaped form to its end, so
	// every such run is tried, the longest first because a value's first line is
	// usually its longest, and the first drawing that reaches the end is the
	// value.
	var starts []int

	for i, run := range runs {
		if run.Text != "" && strings.HasPrefix(escaped, run.Text) {
			starts = append(starts, i)
		}
	}

	if len(starts) == 0 {
		tb.Fatalf("the PDF draws no run that starts the escaped value %q; its runs are:\n%s",
			escaped, renderRuns(runs))
	}

	slices.SortStableFunc(starts, func(a, b int) int {
		if longer := len(runs[b].Text) - len(runs[a].Text); longer != 0 {
			return longer
		}

		return a - b
	})

	firstFailure := ""

	for _, start := range starts {
		chunks, followed, why := followValue(runs, lineOf, firstOfLine, escaped, start)
		if followed {
			return wrappedValue{chunks: chunks, joined: strings.Join(chunks, "")}
		}

		if firstFailure == "" {
			firstFailure = why
		}
	}

	tb.Fatalf("%s", firstFailure)

	return wrappedValue{}
}

// followValue follows the drawing of escaped from the run at start, and reports
// its lines and true, or false and why the drawing does not reach the value's
// end.
func followValue(runs []pdfTextRun, lineOf []int, firstOfLine []bool, escaped string, start int) ([]string, bool, string) {
	chunks := []string{runs[start].Text}
	position := len(runs[start].Text)
	lastLine := lineOf[start]
	startX := runs[start].X

	for position < len(escaped) {
		found := -1

		for j := start + 1; j < len(runs); j++ {
			if lineOf[j] <= lastLine {
				continue
			}

			run := runs[j]
			if run.Text == "" {
				continue
			}

			// A wrapped line starts at the value's column, or at the start of a
			// line when the value starts one.
			if run.X != startX && !firstOfLine[j] {
				continue
			}

			if strings.HasPrefix(escaped[position:], run.Text) {
				found = j

				break
			}
		}

		if found < 0 {
			return nil, false, fmt.Sprintf("the value %q is drawn as %q on line %d and stops there: no later line at its column or at a line's start continues it; its runs are:\n%s",
				escaped, strings.Join(chunks, ""), lastLine+1, renderRuns(runs))
		}

		chunks = append(chunks, runs[found].Text)
		position += len(runs[found].Text)
		lastLine = lineOf[found]
	}

	return chunks, true, ""
}

// renderRuns renders the text runs for a failure, one per line.
func renderRuns(runs []pdfTextRun) string {
	rendered := make([]string, 0, len(runs))

	for _, run := range runs {
		rendered = append(rendered, fmt.Sprintf("page %d x %d y %d font %s text %s",
			run.Page+1, run.X, run.Y, run.Font, strconv.Quote(run.Text)))
	}

	return strings.Join(rendered, "\n")
}

// escapeAtoms splits an escaped value into the units a wrap may not split: one
// escape form per atom, and one character otherwise. It fails the test on an
// escape form the PRD does not name or one that is not lowercase hex.
func escapeAtoms(tb testing.TB, escaped string) []string {
	tb.Helper()

	var atoms []string

	for i := 0; i < len(escaped); {
		if escaped[i] == '\\' {
			size := 0

			switch {
			case i+1 >= len(escaped):
				tb.Fatalf("the escaped value %q ends in a lone backslash", escaped)
			case escaped[i+1] == 'u':
				size = 6
			case escaped[i+1] == 'U':
				size = 10
			case escaped[i+1] == 'x':
				size = 4
			case escaped[i+1] == '\\':
				size = 2
			default:
				tb.Fatalf("the escaped value %q holds the escape %q, which is not one of \\uXXXX, \\UXXXXXXXX, \\xXX and \\\\",
					escaped, escaped[i:])
			}

			if i+size > len(escaped) {
				tb.Fatalf("the escaped value %q ends inside the escape %q", escaped, escaped[i:])
			}

			atom := escaped[i : i+size]

			if size > 2 {
				for _, c := range atom[2:] {
					if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
						tb.Fatalf("the escape %q is not written with lowercase hex digits", atom)
					}
				}
			}

			atoms = append(atoms, atom)
			i += size

			continue
		}

		_, size := utf8.DecodeRuneInString(escaped[i:])
		atoms = append(atoms, escaped[i:i+size])
		i += size
	}

	return atoms
}

// checkWrappedValue checks, for one value the document shows, that the text
// extracted for it, joined across its wrapped lines and page breaks, is exactly
// its escaped form, and that every line ends on an escape boundary. It returns
// the value's lines, so a test can go on to check the literal string form of
// each.
func checkWrappedValue(tb testing.TB, file *testPDF, value string) wrappedValue {
	tb.Helper()

	escaped := pdfreport.EscapeValue(value)

	wrapped := collectWrappedValue(tb, file, escaped)
	if wrapped.joined != escaped {
		tb.Errorf("the text extracted for the value %q is %q across its %d line(s), want its escaped form %q; the lines are:\n%s",
			value, wrapped.joined, len(wrapped.chunks), escaped, strings.Join(wrapped.chunks, "\n"))
	}

	// Where the atoms end: a wrap may end a line there and nowhere else. atomEnd
	// walks the atoms in step with the lines, so a long value stays linear.
	atoms := escapeAtoms(tb, escaped)

	atom, atomEnd := 0, 0
	offset := 0

	for _, chunk := range wrapped.chunks {
		offset += len(chunk)

		for atom < len(atoms) && atomEnd < offset {
			atomEnd += len(atoms[atom])
			atom++
		}

		if atomEnd == offset {
			continue
		}

		broken := atoms[atom-1]
		if len(broken) > 16 {
			broken = broken[:16] + "..."
		}

		tb.Errorf("a wrapped line ends inside the escape %q of the value %q: the line stops after %q (%d of %d characters); the value's lines are:\n%s",
			broken, value, chunk, offset, len(escaped), strings.Join(wrapped.chunks, "\n"))
	}

	return wrapped
}

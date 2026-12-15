package pdfreport_test

// This file is the tests' own reader for the PDF subset the reporter writes: the
// header, the cross-reference table, the trailer, the objects, the page tree and
// the content streams. It is written against ISO 32000-1 only, never against the
// writer's code, so a change in the writer's output has to be read the way a PDF
// reader reads it.
//
// It parses the writer's fixed set and fails the test on anything outside it: an
// object that is not a catalog, page tree, page, font, content stream or info
// dictionary; a name with a '#'; a keyword, boolean, null, hex string or array
// where the writer writes an integer, a literal string or a name; a content
// stream operator outside the writer's table; a literal string escape the writer
// never writes; a raw byte outside 0x20 to 0x7E in a literal string; a
// floating-point number.
//
// Text is decoded from WinAnsiEncoding (ISO 32000-1, Annex D.2) to UTF-8, so the
// tests compare what a PDF reader shows with the escaper's ASCII form.

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
)

const (
	// pdfMagic is the header every file the writer emits starts with, and the
	// version the PRD fixes (Decided, as recommended, 4).
	pdfMagic = "%PDF-1.7\n"
	// pdfEOFMarker is how every file the writer emits ends.
	pdfEOFMarker = "%%EOF\n"
)

// pdfValueKind is the kind of one PDF value of the writer's subset.
type pdfValueKind int

const (
	// pdfValueInteger and pdfValueDecimal are the two number kinds ADR 0049's
	// amended operator set writes: an integer is ASCII digits only, a decimal is
	// ASCII digits, a dot and exactly three digits, and neither has a sign or an
	// exponent. A content stream operator's operand shape tells the two apart
	// (re, Tf and Tm take integers; w, rg, RG, m and l take decimals), so the
	// reader keeps them apart too.
	pdfValueInteger pdfValueKind = iota
	pdfValueDecimal
	pdfValueName
	pdfValueString
	pdfValueRef
	pdfValueArray
	pdfValueDict
	pdfValueBoolean
)

// kindName is the kind as an error message names it.
func kindName(kind pdfValueKind) string {
	switch kind {
	case pdfValueInteger:
		return "an integer"
	case pdfValueDecimal:
		return "a decimal of three places"
	case pdfValueName:
		return "a name"
	case pdfValueString:
		return "a literal string"
	case pdfValueRef:
		return "an indirect reference"
	case pdfValueArray:
		return "an array"
	case pdfValueDict:
		return "a dictionary"
	case pdfValueBoolean:
		return "a boolean"
	default:
		return "an unknown kind"
	}
}

// pdfValue is one value: a number, a name, a literal string, an indirect
// reference, an array or a dictionary.
type pdfValue struct {
	kind    pdfValueKind
	num     int // an integer
	dec     int // a decimal, in thousandths of a point
	name    string
	str     string
	ref     int // the object number of an indirect reference
	boolean bool
	array   []pdfValue
	dict    pdfDict
}

// pdfDictEntry is one entry of a dictionary.
type pdfDictEntry struct {
	name  string
	value pdfValue
}

// pdfDict is a dictionary, in the order the writer wrote it.
type pdfDict struct {
	entries []pdfDictEntry
}

// get returns the value of the dictionary's entry name.
func (d pdfDict) get(name string) (pdfValue, bool) {
	for _, entry := range d.entries {
		if entry.name == name {
			return entry.value, true
		}
	}

	return pdfValue{}, false
}

// names returns the names of the dictionary's entries, sorted.
func (d pdfDict) names() []string {
	names := make([]string, 0, len(d.entries))
	for _, entry := range d.entries {
		names = append(names, entry.name)
	}

	slices.Sort(names)

	return names
}

// mustNumber returns the dictionary's entry name as an integer.
func (d pdfDict) mustNumber(tb invariantReporter, owner, name string) int {
	tb.Helper()

	value, ok := d.get(name)
	if !ok {
		tb.Fatalf("pdf: %s has no /%s", owner, name)
	}

	if value.kind != pdfValueInteger {
		tb.Fatalf("pdf: %s's /%s is %s, want an integer", owner, name, kindName(value.kind))
	}

	return value.num
}

// mustName returns the dictionary's entry name as a name.
func (d pdfDict) mustName(tb invariantReporter, owner, name string) string {
	tb.Helper()

	value, ok := d.get(name)
	if !ok {
		tb.Fatalf("pdf: %s has no /%s", owner, name)
	}

	if value.kind != pdfValueName {
		tb.Fatalf("pdf: %s's /%s is %s, want a name", owner, name, kindName(value.kind))
	}

	return value.name
}

// mustRef returns the dictionary's entry name as the number of an indirect
// reference.
func (d pdfDict) mustRef(tb invariantReporter, owner, name string) int {
	tb.Helper()

	value, ok := d.get(name)
	if !ok {
		tb.Fatalf("pdf: %s has no /%s", owner, name)
	}

	if value.kind != pdfValueRef {
		tb.Fatalf("pdf: %s's /%s is %s, want an indirect reference", owner, name, kindName(value.kind))
	}

	return value.ref
}

// mustBool returns the dictionary's entry name as a boolean.
func (d pdfDict) mustBool(tb invariantReporter, owner, name string) bool {
	tb.Helper()

	value, ok := d.get(name)
	if !ok {
		tb.Fatalf("pdf: %s has no /%s", owner, name)
	}

	if value.kind != pdfValueBoolean {
		tb.Fatalf("pdf: %s's /%s is %s, want a boolean", owner, name, kindName(value.kind))
	}

	return value.boolean
}

// mustDict returns the dictionary's entry name as a dictionary.
func (d pdfDict) mustDict(tb invariantReporter, owner, name string) pdfDict {
	tb.Helper()

	value, ok := d.get(name)
	if !ok {
		tb.Fatalf("pdf: %s has no /%s", owner, name)
	}

	if value.kind != pdfValueDict {
		tb.Fatalf("pdf: %s's /%s is %s, want a dictionary", owner, name, kindName(value.kind))
	}

	return value.dict
}

// mustString returns the dictionary's entry name as a literal string.
func (d pdfDict) mustString(tb invariantReporter, owner, name string) string {
	tb.Helper()

	value, ok := d.get(name)
	if !ok {
		tb.Fatalf("pdf: %s has no /%s", owner, name)
	}

	if value.kind != pdfValueString {
		tb.Fatalf("pdf: %s's /%s is %s, want a literal string", owner, name, kindName(value.kind))
	}

	return value.str
}

// mustArray returns the dictionary's entry name as an array.
func (d pdfDict) mustArray(tb invariantReporter, owner, name string) []pdfValue {
	tb.Helper()

	value, ok := d.get(name)
	if !ok {
		tb.Fatalf("pdf: %s has no /%s", owner, name)
	}

	if value.kind != pdfValueArray {
		tb.Fatalf("pdf: %s's /%s is %s, want an array", owner, name, kindName(value.kind))
	}

	return value.array
}

// pdfObject is one indirect object of the file.
type pdfObject struct {
	num       int
	dict      pdfDict
	stream    []byte
	hasStream bool
}

// typeName returns the object's /Type, if it has one.
func (o *pdfObject) typeName() (string, bool) {
	value, ok := o.dict.get("Type")
	if !ok || value.kind != pdfValueName {
		return "", false
	}

	return value.name, true
}

// pdfXrefEntry is one entry of the cross-reference table.
type pdfXrefEntry struct {
	offset int
}

// pdfTextRun is one Tj: the text it shows, at the x and y the text matrix had,
// in the colour the stream's non-stroking colour held then.
type pdfTextRun struct {
	// Page is the run's page, counted from 0 in the page tree's order.
	Page int
	// X and Y are the run's position, in points, as the writer drew it.
	X int
	Y int
	// Font is the font resource name the run was drawn in: F1, F2 or F3.
	Font string
	// Size is the type size the run was drawn at, in points.
	Size int
	// Text is the run's text, decoded from WinAnsiEncoding.
	Text string
	// Colour is the non-stroking colour the run was drawn in.
	Colour pdfRGB
	// Tag is the name of the marked-content sequence that encloses the run, or
	// the empty string when the run is drawn outside one.
	Tag string
	// Artifact is true when the run is inside an /Artifact marked-content
	// sequence.
	Artifact bool
	// Pagination is true when the artifact is a pagination artifact, opened with
	// /Artifact << /Type /Pagination >> BDC.
	Pagination bool
	// MCID is the marked-content identifier of a tagged sequence and HasMCID
	// reports whether the enclosing sequence is a tagged one.
	MCID    int
	HasMCID bool
}

// pdfRule is one rectangle the content stream paths: the writer's rules (zero
// height, stroked), its badges, boxes and table row fills. Its coordinates are
// whole points, the form re's four integers take (ADR 0049).
type pdfRule struct {
	X, Y, W, H int
}

// pdfRGB is a colour: three components in thousandths, from 0 to 1000, as rg and
// RG write them (ADR 0049).
type pdfRGB struct{ R, G, B int }

// pdfPoint is one point of a path, in thousandths of a point, as m and l write
// it.
type pdfPoint struct{ X, Y int }

// pdfSubpath is one subpath: its points and whether h closed it.
type pdfSubpath struct {
	Points []pdfPoint
	Closed bool
}

// pdfBox is a rectangle in thousandths of a point: its left x and bottom y and
// its width and height.
type pdfBox struct{ X, Y, W, H int }

// contains reports whether the point lies inside the box or on its edge, within
// a slack of tolerance thousandths.
func (b pdfBox) contains(point pdfPoint, tolerance int) bool {
	return point.X >= b.X-tolerance && point.X <= b.X+b.W+tolerance &&
		point.Y >= b.Y-tolerance && point.Y <= b.Y+b.H+tolerance
}

// containsBox reports whether every corner of inner lies inside the box or on
// its edge, within a slack of tolerance thousandths.
func (b pdfBox) containsBox(inner pdfBox, tolerance int) bool {
	return inner.X >= b.X-tolerance && inner.X+inner.W <= b.X+b.W+tolerance &&
		inner.Y >= b.Y-tolerance && inner.Y+inner.H <= b.Y+b.H+tolerance
}

// pdfShape is one path the stream completes: filled with f, or stroked with S.
// It holds the colour it was drawn in, the line width of a stroke, the
// rectangles it paths and its subpaths, and its bounding box.
type pdfShape struct {
	// Op is the operator that completed the path: "f" or "S".
	Op string
	// Artifact is true when the shape is drawn inside an /Artifact
	// marked-content sequence, and Pagination when that artifact is a pagination
	// artifact.
	Artifact   bool
	Pagination bool
	// Fill is the non-stroking colour the stream held: the fill of an f and the
	// colour of the text drawn after it.
	Fill pdfRGB
	// Stroke is the stroking colour and Width the line width, in thousandths of
	// a point, the stream held.
	Stroke pdfRGB
	Width  int
	// Rects are the rectangles re pathed, in whole points.
	Rects []pdfRule
	// Subpaths are the subpaths m, l and h built.
	Subpaths []pdfSubpath
	// Box is the path's bounding box, in thousandths of a point.
	Box pdfBox
}

// newShape returns the shape of a completed path.
func newShape(op string, fill, stroke pdfRGB, width int, rects []pdfRule, subpaths []pdfSubpath) pdfShape {
	shape := pdfShape{Op: op, Fill: fill, Stroke: stroke, Width: width, Rects: rects, Subpaths: subpaths}

	empty := true

	grow := func(x, y int) {
		if empty {
			shape.Box = pdfBox{X: x, Y: y, W: 0, H: 0}
			empty = false

			return
		}

		minX, maxX := min(shape.Box.X, x), max(shape.Box.X+shape.Box.W, x)
		minY, maxY := min(shape.Box.Y, y), max(shape.Box.Y+shape.Box.H, y)
		shape.Box = pdfBox{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
	}

	for _, rect := range rects {
		grow(rect.X*milli, rect.Y*milli)
		grow((rect.X+rect.W)*milli, (rect.Y+rect.H)*milli)
	}

	for _, subpath := range subpaths {
		for _, point := range subpath.Points {
			grow(point.X, point.Y)
		}
	}

	return shape
}

// subpathsOf returns the shape's subpaths, however many paths the writer drew
// them as: a cross of two lines may be one path of two subpaths or two paths.
func subpathsOf(shapes []pdfShape) []pdfSubpath {
	var subpaths []pdfSubpath

	for _, shape := range shapes {
		subpaths = append(subpaths, shape.Subpaths...)
	}

	return subpaths
}

// pdfContent is what one content stream draws: its text runs, the rectangles its
// paths hold, the shapes it fills and strokes, and every colour it sets.
type pdfContent struct {
	Runs    []pdfTextRun
	Rules   []pdfRule
	Shapes  []pdfShape
	Colours []pdfRGB
	// MCIDs lists the marked-content identifiers a page's tagged sequences open
	// with, in content-stream order.
	MCIDs []int
	// MCIDTags maps each MCID a tagged sequence opens to its BDC tag, so the
	// structure check compares every MCID's tag with its element's role, even
	// when the sequence draws no text.
	MCIDTags map[int]string
	// MarkedContentNames holds every marked-content name of the content stream:
	// the BDC and BMC tags and every name of a BDC property-list dictionary, so
	// the banned-name scan covers every marked-content name, not only the
	// property dictionaries.
	MarkedContentNames map[string]bool
}

// pdfPage is one page of the page tree: what its content stream draws.
type pdfPage struct {
	num              int
	content          int
	runs             []pdfTextRun
	rules            []pdfRule
	shapes           []pdfShape
	colours          []pdfRGB
	mcids            []int
	mcidTags         map[int]string
	markedNames      map[string]bool
	structParents    int
	hasStructParents bool
	tabs             string
}

// testPDF is the parsed file.
type testPDF struct {
	version    string
	xrefOffset int
	xref       []pdfXrefEntry
	trailer    pdfDict
	objects    map[int]*pdfObject
	order      []*pdfObject
	pages      []*pdfPage
	structTree *pdfStructTree
}

// pdfStructTree is the file's structure tree: its root object, every structure
// element, the ParentTree's number tree and the root's children.
type pdfStructTree struct {
	rootNum           int
	root              pdfDict
	parentTreeNum     int
	parentTreeNextKey int
	parentNums        map[int][]int
	elems             map[int]*pdfStructElem
	top               []pdfStructKid
}

// pdfStructElem is one /StructElem object: its role, parent, page, attributes
// and children.
type pdfStructElem struct {
	num     int
	role    string
	parent  int
	page    int
	hasPage bool
	attrs   []pdfDict
	kids    []pdfStructKid
}

// pdfStructKid is one child of a structure element: either a nested structure
// element or a marked-content identifier.
type pdfStructKid struct {
	isElem  bool
	elemNum int
	mcid    int
	page    int
	hasPage bool
}

// object returns the object with the number given.
func (f *testPDF) object(tb invariantReporter, num int) *pdfObject {
	tb.Helper()

	obj, ok := f.objects[num]
	if !ok {
		tb.Fatalf("pdf: the file holds no object %d", num)
	}

	return obj
}

// pdfLexer reads the writer's subset out of bytes.
type pdfLexer struct {
	data []byte
	pos  int
}

// pdfParseError is what the reader stops with when it meets a departure from the
// writer's subset. openTestPDF turns it into a test failure, and checkContentStream
// into an error, so a negative test can require one without failing the test it
// runs in: testing.TB cannot be faked, since its interface has a method of its
// own package.
type pdfParseError struct{ message string }

// fail stops the reader, naming the byte it stopped at.
func (l *pdfLexer) fail(format string, args ...any) {
	panic(pdfParseError{message: fmt.Sprintf("pdf: at byte %d: %s", l.pos, fmt.Sprintf(format, args...))})
}

// eof reports whether the lexer has read every byte.
func (l *pdfLexer) eof() bool { return l.pos >= len(l.data) }

// peek returns the next byte, or 0 at the end.
func (l *pdfLexer) peek() byte {
	if l.eof() {
		return 0
	}

	return l.data[l.pos]
}

// has reports whether the next bytes are prefix.
func (l *pdfLexer) has(prefix string) bool { return bytes.HasPrefix(l.data[l.pos:], []byte(prefix)) }

// expect consumes literal, or fails the test naming what was wanted.
func (l *pdfLexer) expect(what, literal string) {
	if !l.has(literal) {
		l.fail("want %s %q, found %q", what, literal, preview(l.data[l.pos:]))
	}

	l.pos += len(literal)
}

// skipSpace skips white space.
func (l *pdfLexer) skipSpace() {
	for !l.eof() && isPDFSpace(l.data[l.pos]) {
		l.pos++
	}
}

// isPDFSpace reports whether b is PDF white space.
func isPDFSpace(b byte) bool {
	switch b {
	case 0, '\t', '\n', '\f', '\r', ' ':
		return true
	default:
		return false
	}
}

// isPDFDelimiter reports whether b is a PDF delimiter.
func isPDFDelimiter(b byte) bool {
	switch b {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	default:
		return false
	}
}

// preview returns the start of data as a short quoted form for a failure.
func preview(data []byte) string {
	const n = 32

	if len(data) > n {
		return string(data[:n]) + "..."
	}

	return string(data)
}

// parseNumber reads the writer's next number and returns it as an integer or a
// decimal value. ADR 0049 fixes the content streams' written forms: an integer
// is ASCII digits only, a decimal is ASCII digits, a dot and exactly three
// digits, and neither has a sign or an exponent. A dictionary value may carry a
// negative integer, as a font descriptor's /FontBBox and /Descent do. A number
// that departs from its form is a failure, never a value, whichever operator
// takes it.
func (l *pdfLexer) parseNumber() pdfValue {
	start := l.pos
	negative := false

	if c := l.peek(); c == '-' || c == '+' {
		negative = c == '-'
		l.pos++
	}

	digits := l.pos
	for !l.eof() && l.data[l.pos] >= '0' && l.data[l.pos] <= '9' {
		l.pos++
	}

	if l.pos == digits {
		l.fail("want an integer or a decimal, found %q", preview(l.data[start:]))
	}

	if l.eof() || l.data[l.pos] != '.' {
		if !l.eof() && (l.data[l.pos] == 'e' || l.data[l.pos] == 'E') {
			l.fail("the number %q has an exponent, which the writer never writes", preview(l.data[start:]))
		}

		return pdfValue{kind: pdfValueInteger, num: l.parseIntegerDigits(start, l.pos)}
	}

	whole := l.parseIntegerDigits(digits, l.pos)

	l.pos++

	fraction := l.pos
	for !l.eof() && l.data[l.pos] >= '0' && l.data[l.pos] <= '9' {
		l.pos++
	}

	if places := l.pos - fraction; places != 3 {
		l.fail("the decimal %q has %d digit(s) after the dot, but a decimal of the writer is ASCII digits, a dot and exactly three digits",
			preview(l.data[start:l.pos]), places)
	}

	thousandths, err := strconv.Atoi(string(l.data[fraction:l.pos]))
	if err != nil {
		l.fail("want a decimal, found %q: %v", preview(l.data[start:l.pos]), err)
	}

	value := whole*1000 + thousandths
	if negative {
		value = -value
	}

	return pdfValue{kind: pdfValueDecimal, dec: value}
}

// parseInteger reads an integer, the form a dictionary entry, a cross-reference
// offset and an operator taking whole points (re, Tf, Tm) need.
func (l *pdfLexer) parseInteger() int {
	value := l.parseNumber()
	if value.kind != pdfValueInteger {
		l.fail("want an integer, found a decimal")
	}

	return value.num
}

// parseIntegerDigits returns the integer written in data[start:end], the digits
// of a number whose integral part the caller has read.
func (l *pdfLexer) parseIntegerDigits(start, end int) int {
	whole, err := strconv.Atoi(string(l.data[start:end]))
	if err != nil {
		l.fail("want an integer, found %q: %v", preview(l.data[start:end]), err)
	}

	return whole
}

// parseName reads a name and fails the test on a '#', which the writer never
// emits: a name with an escape could spell another name (/J#53 is /JS).
func (l *pdfLexer) parseName() string {
	l.expect("a name", "/")

	start := l.pos
	for !l.eof() && !isPDFDelimiter(l.data[l.pos]) && !isPDFSpace(l.data[l.pos]) {
		l.pos++
	}

	if l.pos == start {
		l.fail("want a name, found an empty one")
	}

	raw := string(l.data[start:l.pos])
	if strings.Contains(raw, "#") {
		l.fail("the name /%s holds a '#', but every name the writer emits is a constant of its own with no '#'", raw)
	}

	return raw
}

// parseLiteralString reads a literal string, undoing the escapes the writer
// writes: \(, \), \\ and a three-digit octal escape for every byte outside 0x20
// to 0x7E. Any other escape is a failure: it would mean the writer wrote a value
// that spells PDF syntax as syntax.
func (l *pdfLexer) parseLiteralString() string {
	l.expect("a literal string", "(")

	var text strings.Builder

	depth := 1

	for {
		if l.eof() {
			l.fail("want the end of a literal string, found the end of the file")
		}

		c := l.data[l.pos]
		l.pos++

		switch c {
		case '(':
			depth++
			text.WriteByte(c)
		case ')':
			depth--
			if depth == 0 {
				return text.String()
			}

			text.WriteByte(c)
		case '\\':
			l.parseEscape(&text)
		default:
			if c < 0x20 || c > 0x7E {
				l.fail("a literal string holds the raw byte %#02x; every byte outside 0x20 to 0x7E is written as a three-digit octal escape", c)
			}

			text.WriteByte(c)
		}
	}
}

// parseEscape reads the escape after a backslash inside a literal string.
func (l *pdfLexer) parseEscape(text *strings.Builder) {
	if l.eof() {
		l.fail("want an escape, found the end of the file after a backslash")
	}

	c := l.data[l.pos]
	l.pos++

	switch c {
	case 'n':
		text.WriteByte('\n')
	case 'r':
		text.WriteByte('\r')
	case 't':
		text.WriteByte('\t')
	case 'b':
		text.WriteByte('\b')
	case 'f':
		text.WriteByte('\f')
	case '(', ')', '\\':
		text.WriteByte(c)
	case '\n':
		// A line continuation, which the writer never needs.
	case '0', '1', '2', '3', '4', '5', '6', '7':
		value := int(c - '0')

		for range 2 {
			if l.eof() || l.data[l.pos] < '0' || l.data[l.pos] > '7' {
				break
			}

			value = value*8 + int(l.data[l.pos]-'0')
			l.pos++
		}

		if value > 0xFF {
			l.fail("a literal string holds the octal escape \\%o, which is not a byte", value)
		}

		text.WriteByte(byte(value)) //nolint:gosec // the range check above keeps value within a byte
	default:
		l.fail("a literal string holds the escape \\%c, which the writer never writes: a value's own escape such as \\u0416 is written as \\\\u0416", c)
	}
}

// parseValue reads the writer's next value.
func (l *pdfLexer) parseValue() pdfValue {
	l.skipSpace()

	if l.eof() {
		l.fail("want a value, found the end of the file")
	}

	c := l.data[l.pos]

	switch {
	case c == '/':
		return pdfValue{kind: pdfValueName, name: l.parseName()}
	case c == '(':
		return pdfValue{kind: pdfValueString, str: l.parseLiteralString()}
	case c == '[':
		return pdfValue{kind: pdfValueArray, array: l.parseArray()}
	case c == '<':
		return pdfValue{kind: pdfValueDict, dict: l.parseDict()}
	case c == '-' || c == '+' || (c >= '0' && c <= '9'):
		number := l.parseNumber()
		if number.kind != pdfValueInteger {
			return number
		}

		save := l.pos
		l.skipSpace()

		if !l.eof() && l.data[l.pos] >= '0' && l.data[l.pos] <= '9' {
			if generation := l.parseNumber(); generation.kind == pdfValueInteger {
				l.skipSpace()

				if !l.eof() && l.data[l.pos] == 'R' {
					l.pos++

					return pdfValue{kind: pdfValueRef, ref: number.num}
				}
			}
		}

		l.pos = save

		return number
	default:
		if l.has("true") || l.has("false") {
			wanted := "true"
			value := true

			if l.has("false") {
				wanted = "false"
				value = false
			}

			l.pos += len(wanted)

			if !l.eof() && !isPDFSpace(l.data[l.pos]) && !isPDFDelimiter(l.data[l.pos]) {
				l.fail("the boolean %s is followed by %q", wanted, l.data[l.pos])
			}

			return pdfValue{kind: pdfValueBoolean, boolean: value}
		}

		l.fail("want a value the writer emits, found %q; it writes no keyword, null or hex string", preview(l.data[l.pos:]))
	}

	return pdfValue{}
}

// parseArray reads an array.
func (l *pdfLexer) parseArray() []pdfValue {
	l.expect("an array", "[")

	var array []pdfValue

	for {
		l.skipSpace()

		if l.has("]") {
			l.pos++

			return array
		}

		array = append(array, l.parseValue())
	}
}

// parseDict reads a dictionary, keeping its entries in the order written.
func (l *pdfLexer) parseDict() pdfDict {
	l.expect("a dictionary", "<<")

	var dict pdfDict

	for {
		l.skipSpace()

		if l.has(">>") {
			l.pos += 2

			return dict
		}

		name := l.parseName()
		dict.entries = append(dict.entries, pdfDictEntry{name: name, value: l.parseValue()})
	}
}

// openTestPDF parses the whole file and returns it. It fails the test on any
// departure from the writer's subset or from the structural rules of the PRD.
func openTestPDF(tb testing.TB, data []byte) (file *testPDF) {
	tb.Helper()

	defer func() {
		if r := recover(); r != nil {
			parseError, ok := r.(pdfParseError)
			if !ok {
				panic(r)
			}

			tb.Fatalf("%s", parseError.message)
		}
	}()

	if !bytes.HasPrefix(data, []byte(pdfMagic)) {
		tb.Fatalf("pdf: the file starts with %q, want the header %q", preview(data), pdfMagic)
	}

	if !bytes.HasSuffix(data, []byte(pdfEOFMarker)) {
		last := data
		if len(last) > len(pdfEOFMarker)+16 {
			last = last[len(last)-(len(pdfEOFMarker)+16):]
		}

		tb.Fatalf("pdf: the file ends with %q, want %q", last, pdfEOFMarker)
	}

	file = &testPDF{version: "1.7", objects: make(map[int]*pdfObject)}

	at := bytes.LastIndex(data, []byte("startxref\n"))
	if at < 0 {
		tb.Fatalf("pdf: the file has no startxref")
	}

	lexer := &pdfLexer{data: data, pos: at + len("startxref\n")}
	file.xrefOffset = lexer.parseInteger()
	lexer.expect("the start of the end of the file", "\n%%EOF\n")

	if lexer.pos != len(data) {
		lexer.fail("the file holds %d bytes after its end-of-file marker", len(data)-lexer.pos)
	}

	parseXref(tb, file, data)
	parseObjects(tb, file, data)
	parsePageTree(tb, file)

	return file
}

// parseXref parses the cross-reference table and the trailer, and checks the
// entries' shape and the trailer's /Size and /Root.
func parseXref(tb testing.TB, file *testPDF, data []byte) {
	tb.Helper()

	if file.xrefOffset <= 0 || file.xrefOffset >= len(data) {
		tb.Fatalf("pdf: startxref names byte %d, which is outside the file", file.xrefOffset)
	}

	lexer := &pdfLexer{data: data, pos: file.xrefOffset}
	lexer.expect("the cross-reference table", "xref\n")

	if first := lexer.parseInteger(); first != 0 {
		lexer.fail("the cross-reference table starts at object %d, want 0", first)
	}

	lexer.skipSpace()

	count := lexer.parseInteger()
	lexer.expect("the cross-reference table's object count", "\n")

	for i := range count {
		if lexer.pos+20 > len(data) {
			lexer.fail("the cross-reference entry %d is cut off", i)
		}

		raw := data[lexer.pos : lexer.pos+20]
		file.xref = append(file.xref, parseXrefEntry(tb, i, raw))
		lexer.pos += 20
	}

	lexer.expect("the trailer", "trailer\n")

	trailer := lexer.parseValue()
	if trailer.kind != pdfValueDict {
		lexer.fail("the trailer is %s, want a dictionary", kindName(trailer.kind))
	}

	file.trailer = trailer.dict

	lexer.expect("the final cross-reference offset", "\nstartxref\n")

	if got := lexer.parseInteger(); got != file.xrefOffset {
		lexer.fail("startxref names byte %d, want the cross-reference table's offset %d", got, file.xrefOffset)
	}

	lexer.expect("the end of the file", "\n%%EOF\n")

	if size := file.trailer.mustNumber(tb, "the trailer", "Size"); size != len(file.xref) {
		tb.Fatalf("pdf: the trailer's /Size is %d, want the cross-reference table's count %d", size, len(file.xref))
	}
}

// parseXrefEntry parses one cross-reference entry, which the PRD pins to
// exactly 20 bytes: ten offset digits, a space, five generation digits, a space,
// 'n' or 'f', and the two-byte end of line SP LF.
func parseXrefEntry(tb testing.TB, index int, raw []byte) pdfXrefEntry {
	tb.Helper()

	digits := func(b []byte) bool {
		for _, c := range b {
			if c < '0' || c > '9' {
				return false
			}
		}

		return true
	}

	if len(raw) != 20 || !digits(raw[0:10]) || raw[10] != ' ' || !digits(raw[11:16]) || raw[16] != ' ' ||
		(raw[17] != 'n' && raw[17] != 'f') || raw[18] != ' ' || raw[19] != '\n' {
		tb.Fatalf("pdf: the cross-reference entry %d is %q, want ten offset digits, a space, five generation digits, a space, 'n' or 'f' and the bytes SP LF; every entry is exactly 20 bytes",
			index, raw)
	}

	offset, err := strconv.Atoi(string(raw[0:10]))
	if err != nil {
		tb.Fatalf("pdf: the cross-reference entry %d's offset is not a number: %v", index, err)
	}

	generation, err := strconv.Atoi(string(raw[11:16]))
	if err != nil {
		tb.Fatalf("pdf: the cross-reference entry %d's generation is not a number: %v", index, err)
	}

	switch {
	case index == 0:
		if string(raw) != "0000000000 65535 f \n" {
			tb.Fatalf("pdf: the free cross-reference entry 0 is %q, want %q", raw, "0000000000 65535 f \n")
		}
	case raw[17] != 'n':
		tb.Fatalf("pdf: the cross-reference entry %d is free, but object %d is in the file", index, index)
	case generation != 0:
		tb.Fatalf("pdf: the cross-reference entry %d's generation is %d, want the writer's constant 0", index, generation)
	}

	return pdfXrefEntry{offset: offset}
}

// parseObjects parses every object the cross-reference table lists, at the
// offset the table gives, and checks the stream framing and the /Length.
func parseObjects(tb testing.TB, file *testPDF, data []byte) {
	tb.Helper()

	for num := 1; num < len(file.xref); num++ {
		obj := parseObject(tb, data, num, file.xref[num].offset)
		file.objects[num] = obj
		file.order = append(file.order, obj)
	}

	root := file.trailer.mustRef(tb, "the trailer", "Root")

	catalog := file.object(tb, root)
	if name, ok := catalog.typeName(); !ok || name != "Catalog" {
		tb.Fatalf("pdf: the trailer's /Root names object %d, whose /Type is %q, want the catalog", root, name)
	}
}

// parseObject parses the object whose number and offset the cross-reference
// table gives.
func parseObject(tb testing.TB, data []byte, num, offset int) *pdfObject {
	tb.Helper()

	header := fmt.Sprintf("%d 0 obj\n", num)
	if offset <= 0 || offset+len(header) > len(data) || !bytes.HasPrefix(data[offset:], []byte(header)) {
		tb.Fatalf("pdf: the cross-reference entry for object %d names byte %d, which does not hold %q: %q",
			num, offset, header, previewAt(data, offset))
	}

	lexer := &pdfLexer{data: data, pos: offset + len(header)}

	value := lexer.parseValue()
	if value.kind != pdfValueDict {
		lexer.fail("object %d is %s, want a dictionary", num, kindName(value.kind))
	}

	obj := &pdfObject{num: num, dict: value.dict}

	lexer.skipSpace()
	if lexer.has("stream") {
		lexer.expect("a stream", "stream\n")

		length := value.dict.mustNumber(tb, fmt.Sprintf("object %d", num), "Length")
		end := lexer.pos + length
		if end > len(data) {
			lexer.fail("object %d's /Length %d runs past the end of the file", num, length)
		}

		obj.stream = data[lexer.pos:end]
		obj.hasStream = true
		lexer.pos = end
		lexer.expect("the end of the stream", "\nendstream\nendobj")

		return obj
	}

	lexer.expect("the end of the object", "endobj")

	return obj
}

// previewAt returns a short quoted form of the bytes at offset.
func previewAt(data []byte, offset int) string {
	if offset < 0 || offset > len(data) {
		return "outside the file"
	}

	return preview(data[offset:])
}

// parsePageTree walks the page tree's flat /Kids list and parses each page's
// content stream into text runs.
func parsePageTree(tb testing.TB, file *testPDF) {
	tb.Helper()

	root := file.trailer.mustRef(tb, "the trailer", "Root")
	catalog := file.object(tb, root)
	pagesNum := catalog.dict.mustRef(tb, "the catalog", "Pages")

	pages := file.object(tb, pagesNum)
	if name, ok := pages.typeName(); !ok || name != "Pages" {
		tb.Fatalf("pdf: the catalog's /Pages names object %d, whose /Type is %q, want /Pages", pagesNum, name)
	}

	kids := pages.dict.mustArray(tb, "the page tree", "Kids")
	if count := pages.dict.mustNumber(tb, "the page tree", "Count"); count != len(kids) {
		tb.Fatalf("pdf: the page tree's /Count is %d, want its %d kids", count, len(kids))
	}

	for index, kid := range kids {
		if kid.kind != pdfValueRef {
			tb.Fatalf("pdf: the page tree's kid %d is %s, want an indirect reference", index, kindName(kid.kind))
		}

		page := file.object(tb, kid.ref)
		if name, ok := page.typeName(); !ok || name != "Page" {
			tb.Fatalf("pdf: the page tree's kid %d (object %d) is %q, want /Page", index, kid.ref, name)
		}

		contents := page.dict.mustRef(tb, fmt.Sprintf("page %d", index+1), "Contents")
		content := file.object(tb, contents)
		if !content.hasStream {
			tb.Fatalf("pdf: page %d's /Contents (object %d) is not a stream", index+1, contents)
		}

		drawn := parseContentStream(index, content.stream)

		pageRead := &pdfPage{
			num:         kid.ref,
			content:     contents,
			runs:        drawn.Runs,
			rules:       drawn.Rules,
			shapes:      drawn.Shapes,
			colours:     drawn.Colours,
			mcids:       drawn.MCIDs,
			mcidTags:    drawn.MCIDTags,
			markedNames: drawn.MarkedContentNames,
		}

		if value, ok := page.dict.get("StructParents"); ok {
			if value.kind != pdfValueInteger {
				tb.Fatalf("pdf: page %d's /StructParents is %s, want an integer", index+1, kindName(value.kind))
			}

			pageRead.structParents = value.num
			pageRead.hasStructParents = true
		}

		if value, ok := page.dict.get("Tabs"); ok {
			if value.kind != pdfValueName {
				tb.Fatalf("pdf: page %d's /Tabs is %s, want a name", index+1, kindName(value.kind))
			}

			pageRead.tabs = value.name
		}

		file.pages = append(file.pages, pageRead)
	}

	parseStructTree(tb, file)
}

// parseStructTree parses the structure tree when the catalog has a
// /StructTreeRoot. An untagged file has none, so the reader leaves structTree
// nil for it and the tagging invariants report the missing structure.
func parseStructTree(tb testing.TB, file *testPDF) {
	tb.Helper()

	root := file.trailer.mustRef(tb, "the trailer", "Root")
	catalog := file.object(tb, root).dict

	value, ok := catalog.get("StructTreeRoot")
	if !ok {
		return
	}

	if value.kind != pdfValueRef {
		tb.Fatalf("pdf: the catalog's /StructTreeRoot is %s, want an indirect reference", kindName(value.kind))
	}

	rootObj := file.object(tb, value.ref)
	if name, ok := rootObj.typeName(); !ok || name != "StructTreeRoot" {
		tb.Fatalf("pdf: the catalog's /StructTreeRoot names object %d, whose /Type is %q, want /StructTreeRoot", value.ref, name)
	}

	tree := &pdfStructTree{
		rootNum:    value.ref,
		root:       rootObj.dict,
		parentNums: make(map[int][]int),
		elems:      make(map[int]*pdfStructElem),
	}

	// The ParentTree is either an inline dictionary or an indirect object.
	parentValue, ok := rootObj.dict.get("ParentTree")
	if !ok {
		tb.Fatalf("pdf: the structure tree root has no /ParentTree")
	}

	var parentDict pdfDict

	switch parentValue.kind {
	case pdfValueDict:
		parentDict = parentValue.dict
	case pdfValueRef:
		parentObj := file.object(tb, parentValue.ref)
		if parentObj.hasStream {
			tb.Fatalf("pdf: the /ParentTree object %d is a stream", parentValue.ref)
		}

		tree.parentTreeNum = parentValue.ref
		parentDict = parentObj.dict
	default:
		tb.Fatalf("pdf: the structure tree root's /ParentTree is %s, want a dictionary or a reference", kindName(parentValue.kind))
	}

	tree.parentTreeNextKey = rootObj.dict.mustNumber(tb, "the structure tree root", "ParentTreeNextKey")

	nums := parentDict.mustArray(tb, "the ParentTree", "Nums")
	if len(nums)%2 != 0 {
		tb.Fatalf("pdf: the ParentTree's /Nums holds %d entries, want key/value pairs", len(nums))
	}

	for i := 0; i < len(nums); i += 2 {
		key := nums[i]
		if key.kind != pdfValueInteger {
			tb.Fatalf("pdf: the ParentTree's /Nums key %d is %s, want an integer", i/2, kindName(key.kind))
		}

		if _, exists := tree.parentNums[key.num]; exists {
			tb.Fatalf("pdf: the ParentTree's /Nums lists the key %d twice", key.num)
		}

		entry := nums[i+1]
		if entry.kind != pdfValueArray {
			tb.Fatalf("pdf: the ParentTree's entry for key %d is %s, want an array of structure element references", key.num, kindName(entry.kind))
		}

		refs := make([]int, 0, len(entry.array))
		for j, item := range entry.array {
			if item.kind != pdfValueRef {
				tb.Fatalf("pdf: the ParentTree entry for key %d holds %s at index %d, want an indirect reference", key.num, kindName(item.kind), j)
			}

			refs = append(refs, item.ref)
		}

		tree.parentNums[key.num] = refs
	}

	for _, obj := range file.order {
		name, ok := obj.typeName()
		if !ok || name != "StructElem" {
			continue
		}

		elem := parseStructElem(tb, obj)
		tree.elems[obj.num] = elem
	}

	if k, ok := rootObj.dict.get("K"); ok {
		tree.top = parseStructKids(tb, "the structure tree root", k)
	}

	for _, elem := range tree.elems {
		for _, kid := range elem.kids {
			if kid.isElem {
				if _, ok := tree.elems[kid.elemNum]; !ok {
					tb.Fatalf("pdf: structure element %d names object %d in its /K, which is no /StructElem", elem.num, kid.elemNum)
				}
			}
		}
	}

	for _, kid := range tree.top {
		if !kid.isElem {
			tb.Fatalf("pdf: the structure tree root's /K holds a marked-content reference, want /StructElem references")
		}

		if _, ok := tree.elems[kid.elemNum]; !ok {
			tb.Fatalf("pdf: the structure tree root names object %d in its /K, which is no /StructElem", kid.elemNum)
		}
	}

	file.structTree = tree
}

// parseStructElem parses one /StructElem object.
func parseStructElem(tb testing.TB, obj *pdfObject) *pdfStructElem {
	tb.Helper()

	dict := obj.dict
	owner := fmt.Sprintf("structure element %d", obj.num)

	elem := &pdfStructElem{
		num:    obj.num,
		role:   dict.mustName(tb, owner, "S"),
		parent: dict.mustRef(tb, owner, "P"),
	}

	if value, ok := dict.get("Pg"); ok {
		if value.kind != pdfValueRef {
			tb.Fatalf("pdf: %s's /Pg is %s, want an indirect reference", owner, kindName(value.kind))
		}

		elem.page = value.ref
		elem.hasPage = true
	}

	if value, ok := dict.get("A"); ok {
		switch value.kind {
		case pdfValueDict:
			elem.attrs = []pdfDict{value.dict}
		case pdfValueArray:
			for _, item := range value.array {
				if item.kind != pdfValueDict {
					tb.Fatalf("pdf: %s's /A holds %s, want attribute dictionaries", owner, kindName(item.kind))
				}

				elem.attrs = append(elem.attrs, item.dict)
			}
		default:
			tb.Fatalf("pdf: %s's /A is %s, want a dictionary or an array of dictionaries", owner, kindName(value.kind))
		}
	}

	if value, ok := dict.get("K"); ok {
		elem.kids = parseStructKids(tb, owner, value)
	}

	return elem
}

// parseStructKids parses a structure element's or the root's /K value into its
// children: a nested structure element reference, an integer MCID, a marked-content
// reference dictionary, or an array of those.
func parseStructKids(tb testing.TB, owner string, value pdfValue) []pdfStructKid {
	tb.Helper()

	switch value.kind {
	case pdfValueArray:
		var kids []pdfStructKid

		for _, item := range value.array {
			kids = append(kids, parseStructKids(tb, owner, item)...)
		}

		return kids
	case pdfValueRef:
		return []pdfStructKid{{isElem: true, elemNum: value.ref}}
	case pdfValueInteger:
		if value.num < 0 {
			tb.Fatalf("pdf: %s's /K holds the negative MCID %d", owner, value.num)
		}

		return []pdfStructKid{{mcid: value.num}}
	case pdfValueDict:
		typ, ok := value.dict.get("Type")
		if !ok || typ.kind != pdfValueName || typ.name != "MCR" {
			tb.Fatalf("pdf: %s's /K holds a dictionary that is not a marked-content reference (/Type /MCR)", owner)
		}

		mcidValue, ok := value.dict.get("MCID")
		if !ok || mcidValue.kind != pdfValueInteger || mcidValue.num < 0 {
			tb.Fatalf("pdf: %s's /K marked-content reference has no non-negative integer /MCID", owner)
		}

		kid := pdfStructKid{mcid: mcidValue.num}

		if pg, ok := value.dict.get("Pg"); ok {
			if pg.kind != pdfValueRef {
				tb.Fatalf("pdf: %s's /K marked-content reference /Pg is %s, want an indirect reference", owner, kindName(pg.kind))
			}

			kid.page = pg.ref
			kid.hasPage = true
		}

		return []pdfStructKid{kid}
	default:
		tb.Fatalf("pdf: %s's /K is %s, want an indirect reference, an integer MCID, a marked-content reference or an array", owner, kindName(value.kind))
	}

	return nil
}

// markedSeq is one open marked-content sequence of a content stream.
type markedSeq struct {
	tag        string
	mcid       int
	hasMCID    bool
	artifact   bool
	pagination bool
}

// parseContentStream parses one content stream into what it draws: its text
// runs in the colour each was drawn in, the rectangles it paths, the shapes it
// fills and strokes, and every colour it sets. It checks every token against the
// writer's fixed operator table (ADR 0049's sixteen operators plus the tagged
// PDF's BDC, BMC and EMC), every number against its written form, every colour
// component against 0.000 to 1.000 and every path coordinate against the page.
// It also reads the marked-content sequences: BDC with /MCID for tagged text,
// /Artifact BMC or /Artifact << /Type /Pagination >> BDC for decoration, and EMC
// to close it. There is no graphics state dictionary, XObject, inline image,
// comment or array.
func parseContentStream(page int, stream []byte) pdfContent {
	lexer := &pdfLexer{data: stream}

	var (
		content   pdfContent
		operands  []pdfValue
		inText    bool
		x, y      int
		font      string
		size      int
		fill      pdfRGB
		stroke    pdfRGB
		lineWidth int
		rects     []pdfRule
		subpaths  []pdfSubpath
		marked    []markedSeq
	)

	for {
		lexer.skipSpace()

		if lexer.eof() {
			break
		}

		c := lexer.data[lexer.pos]

		switch {
		case c == '(':
			operands = append(operands, pdfValue{kind: pdfValueString, str: lexer.parseLiteralString()})
		case c == '/':
			operands = append(operands, pdfValue{kind: pdfValueName, name: lexer.parseName()})
		case c == '-' || c == '+':
			lexer.fail("the content stream holds the sign %q, but neither an integer nor a decimal of the writer has one", c)
		case c >= '0' && c <= '9':
			operands = append(operands, lexer.parseNumber())
		case c == '<':
			operands = append(operands, lexer.parseValue())
		case c == '[' || c == '%':
			lexer.fail("the content stream holds %q, but the writer's content streams hold only literal strings, numbers, names, property-list dictionaries and its fixed operators",
				preview(stream[lexer.pos:]))
		default:
			operator := lexer.parseOperator()

			shape, ok := pdfContentOperators[operator]
			if !ok {
				lexer.fail("the content stream uses the operator %q, which is not in the writer's fixed operator table (%s)",
					operator, operatorTableList())
			}

			checkOperands(lexer, operator, shape, operands)

			switch operator {
			case "BT":
				inText, x, y = true, 0, 0
			case "ET":
				if !inText {
					lexer.fail("the content stream has an ET with no BT")
				}

				inText = false
			case "Tf":
				if !inText {
					lexer.fail("the content stream selects a font outside BT and ET")
				}

				font, size = operands[0].name, operands[1].num
			case "Tm":
				if !inText {
					lexer.fail("the content stream sets the text matrix outside BT and ET")
				}

				x, y = operands[4].num, operands[5].num
			case "Tj":
				if !inText {
					lexer.fail("the content stream shows text outside BT and ET")
				}

				if font == "" {
					lexer.fail("the content stream shows text before it selects a font")
				}

				if len(marked) == 1 && marked[0].artifact && !marked[0].pagination {
					lexer.fail("the content stream shows text inside an /Artifact BMC sequence, but only a pagination artifact (/Artifact << /Type /Pagination >> BDC) may hold text: shapes are the only /Artifact BMC")
				}

				text, err := decodeWinAnsi(operands[0].str)
				if err != nil {
					lexer.fail("%v", err)
				}

				run := pdfTextRun{
					Page: page, X: x, Y: y, Font: font, Size: size, Text: text, Colour: fill,
				}

				if len(marked) == 1 {
					seq := marked[0]
					run.Tag = seq.tag
					run.Artifact = seq.artifact
					run.Pagination = seq.pagination
					run.MCID = seq.mcid
					run.HasMCID = seq.hasMCID
				}

				content.Runs = append(content.Runs, run)
			case "BDC":
				if len(marked) != 0 {
					lexer.fail("the content stream nests the marked-content sequence /%s inside /%s, but tagged text and artifacts are not nested",
						operands[0].name, marked[len(marked)-1].tag)
				}

				tag := operands[0].name
				props := operands[1].dict
				seq := markedSeq{tag: tag}

				if content.MarkedContentNames == nil {
					content.MarkedContentNames = make(map[string]bool)
				}

				content.MarkedContentNames[tag] = true
				collectValueNames(operands[1], content.MarkedContentNames)

				if tag == "Artifact" {
					typ, ok := props.get("Type")
					if !ok || typ.kind != pdfValueName || typ.name != "Pagination" {
						lexer.fail("the content stream opens /Artifact with BDC without << /Type /Pagination >>")
					}

					if len(props.entries) != 1 {
						lexer.fail("the content stream opens /Artifact with BDC holding %d entries, want exactly << /Type /Pagination >>", len(props.entries))
					}

					seq.artifact = true
					seq.pagination = true
				} else {
					mcid, ok := props.get("MCID")
					if !ok || mcid.kind != pdfValueInteger || mcid.num < 0 {
						lexer.fail("the content stream opens /%s with BDC without a non-negative integer /MCID", tag)
					}

					if len(props.entries) != 1 {
						lexer.fail("the content stream opens /%s with BDC holding %d entries, want exactly << /MCID n >>", tag, len(props.entries))
					}

					seq.mcid = mcid.num
					seq.hasMCID = true
					content.MCIDs = append(content.MCIDs, mcid.num)

					if content.MCIDTags == nil {
						content.MCIDTags = make(map[int]string)
					}

					content.MCIDTags[mcid.num] = tag
				}

				marked = append(marked, seq)
			case "BMC":
				if len(marked) != 0 {
					lexer.fail("the content stream nests the marked-content sequence /%s inside /%s, but tagged text and artifacts are not nested",
						operands[0].name, marked[len(marked)-1].tag)
				}

				if operands[0].name != "Artifact" {
					lexer.fail("the content stream marks /%s with BMC, but the writer marks only /Artifact with BMC", operands[0].name)
				}

				if content.MarkedContentNames == nil {
					content.MarkedContentNames = make(map[string]bool)
				}

				content.MarkedContentNames[operands[0].name] = true
				marked = append(marked, markedSeq{tag: "Artifact", artifact: true})
			case "EMC":
				if len(marked) == 0 {
					lexer.fail("the content stream has an EMC with no BDC or BMC")
				}

				marked = marked[:len(marked)-1]
			case "rg", "RG":
				colour := pdfRGB{R: operands[0].dec, G: operands[1].dec, B: operands[2].dec}
				content.Colours = append(content.Colours, colour)

				if operator == "rg" {
					fill = colour
				} else {
					stroke = colour
				}
			case "w":
				lineWidth = operands[0].dec
			case "re":
				rule := pdfRule{X: operands[0].num, Y: operands[1].num, W: operands[2].num, H: operands[3].num}
				content.Rules = append(content.Rules, rule)
				rects = append(rects, rule)
			case "m":
				subpaths = append(subpaths, pdfSubpath{Points: []pdfPoint{{X: operands[0].dec, Y: operands[1].dec}}})
			case "l":
				if len(subpaths) == 0 {
					lexer.fail("the content stream draws a line with no subpath to add it to")
				}

				last := &subpaths[len(subpaths)-1]
				last.Points = append(last.Points, pdfPoint{X: operands[0].dec, Y: operands[1].dec})
			case "h":
				if len(subpaths) == 0 {
					lexer.fail("the content stream closes a subpath that does not exist")
				}

				subpaths[len(subpaths)-1].Closed = true
			case "f", "S":
				shape := newShape(operator, fill, stroke, lineWidth, rects, subpaths)
				if len(marked) == 1 {
					shape.Artifact = marked[0].artifact
					shape.Pagination = marked[0].pagination
				}

				content.Shapes = append(content.Shapes, shape)
				rects, subpaths = nil, nil
			}

			operands = nil
		}
	}

	if len(operands) > 0 {
		lexer.fail("the content stream ends with operands and no operator")
	}

	if inText {
		lexer.fail("the content stream has a BT with no ET")
	}

	if len(rects) > 0 || len(subpaths) > 0 {
		lexer.fail("the content stream paths a shape it never fills or strokes")
	}

	if len(marked) > 0 {
		lexer.fail("the content stream has %d marked-content sequence(s) opened with BDC or BMC and no EMC", len(marked))
	}

	return content
}

// operatorTableList returns the writer's operator table's keys, sorted, for a
// failure message.
func operatorTableList() string {
	operators := make([]string, 0, len(pdfContentOperators))
	for operator := range pdfContentOperators {
		operators = append(operators, operator)
	}

	slices.Sort(operators)

	return strings.Join(operators, " ")
}

// checkContentStream parses a content stream the way the reader does and returns
// the first departure from the writer's operator table as an error, so a test can
// require one without failing the test it runs in.
func checkContentStream(stream string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			parseError, ok := r.(pdfParseError)
			if !ok {
				panic(r)
			}

			err = errors.New(parseError.message)
		}
	}()

	parseContentStream(0, []byte(stream))

	return nil
}

// parseOperator reads one content stream operator.
func (l *pdfLexer) parseOperator() string {
	start := l.pos

	for !l.eof() {
		c := l.data[l.pos]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '*' || c == '\'' || c == '"' {
			l.pos++

			continue
		}

		break
	}

	if l.pos == start {
		l.fail("the content stream holds the byte %q where an operator was expected", l.data[l.pos])
	}

	return string(l.data[start:l.pos])
}

// checkOperands checks one operator's operands against the writer's fixed table,
// the written form of its numbers, the range of its colour components and the
// page its path coordinates lie on.
func checkOperands(lexer *pdfLexer, operator string, shape []pdfValueKind, operands []pdfValue) {
	if len(operands) != len(shape) {
		lexer.fail("the operator %s takes %d operands, found %d", operator, len(shape), len(operands))
	}

	for i, kind := range shape {
		if operands[i].kind != kind {
			lexer.fail("operand %d of the operator %s is %s, want %s", i+1, operator, kindName(operands[i].kind), kindName(kind))
		}
	}

	switch operator {
	case "Tf":
		switch operands[0].name {
		case "F1", "F2", "F3":
		default:
			lexer.fail("the content stream selects the font /%s, want one of the writer's constant font resources /F1, /F2, /F3",
				operands[0].name)
		}
	case "rg", "RG":
		for i, operand := range operands {
			if operand.dec < 0 || operand.dec > milli {
				lexer.fail("component %d of the operator %s is %s, outside 0.000 to 1.000", i+1, operator, points(operand.dec))
			}
		}
	case "m", "l":
		if x := operands[0].dec; x < 0 || x > pageWidth*milli {
			lexer.fail("the operator %s draws at x %s pt, outside the page's 0 to %d pt", operator, points(x), pageWidth)
		}

		if y := operands[1].dec; y < 0 || y > pageHeight*milli {
			lexer.fail("the operator %s draws at y %s pt, outside the page's 0 to %d pt", operator, points(y), pageHeight)
		}
	}
}

// TestReaderParsesAMinimalPDF checks the tests' reader itself against a small
// file written by hand here, not by the reporter: a bug in the reader must not
// hide a bug in the writer, so the reader is pinned on its own.
func TestReaderParsesAMinimalPDF(t *testing.T) {
	t.Parallel()

	data := buildMinimalPDF(t)
	file := checkPDFStructure(t, data)

	if file.version != "1.7" {
		t.Errorf("the parsed version is %q, want 1.7", file.version)
	}

	if len(file.pages) != 1 {
		t.Fatalf("the file has %d pages, want 1", len(file.pages))
	}

	runs := file.pages[0].runs
	if len(runs) != 1 {
		t.Fatalf("page 1 draws %d text runs, want 1: %v", len(runs), runs)
	}

	run := runs[0]
	if run.X != 50 || run.Y != 700 || run.Font != "F1" || run.Page != 0 {
		t.Errorf("the run is at (%d, %d) in /%s on page %d, want (50, 700) in /F1 on page 0",
			run.X, run.Y, run.Font, run.Page)
	}

	if want := "Hello (x) \u00e9"; run.Text != want {
		t.Errorf("the run's text is %q, want %q", run.Text, want)
	}
}

// buildMinimalPDF builds a one-page file of the writer's subset, with its
// cross-reference offsets computed as it is assembled.
func buildMinimalPDF(tb testing.TB) []byte {
	tb.Helper()

	return buildPagePDF(tb, "BT /F1 10 Tf 1 0 0 1 50 700 Tm (Hello \\(x\\) \\351) Tj ET\n")
}

// testMetadataStream is the constant XMP packet the hand-built fixtures embed:
// the title and the PDF/UA identification, with no date or time.
const testMetadataStream = "<?xpacket begin=\"\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\n" +
	"<x:xmpmeta xmlns:x=\"adobe:ns:meta/\">\n" +
	" <rdf:RDF xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\">\n" +
	"  <rdf:Description rdf:about=\"\" xmlns:dc=\"http://purl.org/dc/elements/1.1/\" xmlns:pdfuaid=\"http://www.aiim.org/pdfua/ns/id/\">\n" +
	"   <dc:title>\n" +
	"    <rdf:Alt>\n" +
	"     <rdf:li xml:lang=\"x-default\">shift2eu migration assessment</rdf:li>\n" +
	"    </rdf:Alt>\n" +
	"   </dc:title>\n" +
	"   <pdfuaid:part>1</pdfuaid:part>\n" +
	"  </rdf:Description>\n" +
	" </rdf:RDF>\n" +
	"</x:xmpmeta>\n" +
	"<?xpacket end=\"w\"?>"

// testWidthsList writes a font program's 224 advance widths as a PDF array's
// contents.
func testWidthsList(widths [224]int) string {
	parts := make([]string, 0, len(widths))
	for _, width := range widths {
		parts = append(parts, strconv.Itoa(width))
	}

	return strings.Join(parts, " ")
}

// testFontObjectBody returns the TrueType font dictionary of program p,
// referring to the /FontDescriptor object descNum.
func testFontObjectBody(p pdfreport.TestFontProgram, descNum int) string {
	return testFontObjectBodyWithWidths(p, descNum, p.Widths)
}

// testFontObjectBodyWithWidths returns the TrueType font dictionary of program
// p with the /Widths entries given, referring to the /FontDescriptor object
// descNum, so a negative test can plant a width that differs from the program's.
func testFontObjectBodyWithWidths(p pdfreport.TestFontProgram, descNum int, widths [224]int) string {
	return fmt.Sprintf("<< /Type /Font /Subtype /TrueType /BaseFont /%s /Encoding /WinAnsiEncoding "+
		"/FirstChar 32 /LastChar 255 /Widths [%s] /FontDescriptor %d 0 R >>",
		p.BaseFont, testWidthsList(widths), descNum)
}

// testFontDescriptorBody returns the /FontDescriptor dictionary of program p,
// referring to the /FontFile2 stream object fileNum.
func testFontDescriptorBody(p pdfreport.TestFontProgram, fileNum int) string {
	return fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags %d /FontBBox [%d %d %d %d] "+
		"/ItalicAngle %d /Ascent %d /Descent %d /CapHeight %d /XHeight %d /StemV %d /FontFile2 %d 0 R >>",
		p.BaseFont, p.Flags, p.FontBBox[0], p.FontBBox[1], p.FontBBox[2], p.FontBBox[3],
		p.ItalicAngle, p.Ascent, p.Descent, p.CapHeight, p.XHeight, p.StemV, fileNum)
}

// testFontFileStreamBody returns the /FontFile2 stream object body of program p.
func testFontFileStreamBody(p pdfreport.TestFontProgram) string {
	return fmt.Sprintf("<< /Length %d /Length1 %d /Filter [/ASCII85Decode /FlateDecode] >>\nstream\n%s\nendstream",
		len(p.FontFile), p.Length1, p.FontFile)
}

// testStreamBody returns a stream object body with the dictionary entries given
// (each already carrying its leading slash, with no trailing space) and its
// exact /Length.
func testStreamBody(entries, data string) string {
	if entries != "" {
		entries += " "
	}

	return fmt.Sprintf("<< %s/Length %d >>\nstream\n%s\nendstream", entries, len(data), data)
}

// testMetadataStreamBody returns the catalog metadata stream object body.
func testMetadataStreamBody() string {
	return testMetadataStreamBodyFor(testMetadataStream)
}

// testMetadataStreamBodyFor returns the catalog metadata stream object body
// holding data, so a negative test can plant a date, another pdfuaid:part or a
// filter on the stream.
func testMetadataStreamBodyFor(data string) string {
	return testStreamBody("/Type /Metadata /Subtype /XML", data)
}

// pagePDFObjects returns the object bodies of a one-page file of the writer's
// subset whose content stream is the one given, in object-number order: object
// 6 is the info dictionary and the trailer names it, so the file covers every
// object type of the writer's set, the embedded TrueType fonts, their
// descriptors and font programs, and the XMP metadata stream. A negative test
// can copy the slice and change one object before assemblePDF.
func pagePDFObjects(content string) []string {
	programs := pdfreport.FontPrograms()

	return []string{
		"<< /Type /Catalog /Pages 2 0 R /Metadata 15 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] " +
			"/Resources << /Font << /F1 4 0 R /F2 7 0 R /F3 8 0 R >> >> /Contents 5 0 R >>",
		testFontObjectBody(programs[0], 9),
		testStreamBody("", content),
		"<< /Title (shift2eu migration assessment) >>",
		testFontObjectBody(programs[1], 10),
		testFontObjectBody(programs[2], 11),
		testFontDescriptorBody(programs[0], 12),
		testFontDescriptorBody(programs[1], 13),
		testFontDescriptorBody(programs[2], 14),
		testFontFileStreamBody(programs[0]),
		testFontFileStreamBody(programs[1]),
		testFontFileStreamBody(programs[2]),
		testMetadataStreamBody(),
	}
}

// assemblePDF writes a PDF from the object bodies given, in object-number
// order, with its cross-reference offsets computed as it is assembled and the
// writer's trailer naming object 1 as /Root and object 6 as /Info.
func assemblePDF(tb testing.TB, objects []string) []byte {
	tb.Helper()

	var buf bytes.Buffer

	buf.WriteString(pdfMagic)

	offsets := make([]int, len(objects)+1)
	for i, body := range objects {
		offsets[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}

	xrefOffset := buf.Len()

	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objects)+1)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}

	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R /Info 6 0 R >>\nstartxref\n%d\n",
		len(objects)+1, xrefOffset)
	buf.WriteString(pdfEOFMarker)

	return buf.Bytes()
}

// buildPagePDF builds a one-page file of the writer's subset whose content stream
// is the one given, with its cross-reference offsets computed as it is assembled.
func buildPagePDF(tb testing.TB, content string) []byte {
	tb.Helper()

	return assemblePDF(tb, pagePDFObjects(content))
}

// TestReaderParsesATaggedMinimalPDF checks the tests' reader against a small
// tagged file written by hand here, not by the reporter: the catalog keys, the
// page keys, the marked-content operators BDC, BMC and EMC, the structure tree
// with an integer MCID kid and a marked-content reference, and the ParentTree.
func TestReaderParsesATaggedMinimalPDF(t *testing.T) {
	t.Parallel()

	data := buildTaggedMinimalPDF(t)
	file := openTestPDF(t, data)
	checkTaggedPDF(t, file)

	if file.structTree == nil {
		t.Fatal("the tagged minimal PDF parsed with no structure tree")
	}

	if len(file.structTree.elems) != 2 {
		t.Fatalf("the tagged minimal PDF parsed %d structure elements, want 2", len(file.structTree.elems))
	}

	page := file.pages[0]
	if !page.hasStructParents || page.structParents != 0 || page.tabs != "S" {
		t.Errorf("the page's tagging keys are StructParents=%d (present %t), Tabs=%q; want 0, true and S",
			page.structParents, page.hasStructParents, page.tabs)
	}

	if len(page.runs) != 2 {
		t.Fatalf("the page draws %d runs, want 2", len(page.runs))
	}

	if run := page.runs[0]; run.Text != "Hello" || run.Tag != "H1" || !run.HasMCID || run.MCID != 0 || run.Artifact {
		t.Errorf("the first run is %+v, want Hello tagged /H1 with MCID 0", run)
	}

	if run := page.runs[1]; run.Text != "World" || run.Tag != "P" || !run.HasMCID || run.MCID != 1 || run.Artifact {
		t.Errorf("the second run is %+v, want World tagged /P with MCID 1", run)
	}

	if got := page.mcidTags; len(got) != 2 || got[0] != "H1" || got[1] != "P" {
		t.Errorf("the page's MCID tags are %v, want MCID 0 /H1 and MCID 1 /P", got)
	}

	if len(page.shapes) != 2 {
		t.Fatalf("the page draws %d shapes, want 2", len(page.shapes))
	}

	for i, shape := range page.shapes {
		if !shape.Artifact {
			t.Errorf("shape %d is not inside an /Artifact sequence: %+v", i, shape)
		}
	}

	if page.shapes[0].Pagination || !page.shapes[1].Pagination {
		t.Errorf("the shapes' pagination flags are %t and %t, want false and true", page.shapes[0].Pagination, page.shapes[1].Pagination)
	}
}

// buildTaggedPDF builds a tagged one-page file of the writer's subset with the
// content stream given and one structure element per entry of elements, each
// object 8+i referenced by the structure tree root's /K through kids and by the
// ParentTree's entry for key 0 through parents. Its cross-reference offsets are
// computed as it is assembled.
func buildTaggedPDF(tb testing.TB, content string, elements []string, kids, parents string) []byte {
	tb.Helper()

	programs := pdfreport.FontPrograms()
	parentTreeObject := 8 + len(elements)
	font2, font3 := parentTreeObject+1, parentTreeObject+2
	desc1, desc2, desc3 := parentTreeObject+3, parentTreeObject+4, parentTreeObject+5
	file1, file2, file3 := parentTreeObject+6, parentTreeObject+7, parentTreeObject+8
	metadata := parentTreeObject + 9

	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R /MarkInfo << /Marked true >> /Lang (en-GB) " +
			fmt.Sprintf("/Metadata %d 0 R ", metadata) +
			"/StructTreeRoot 7 0 R /ViewerPreferences << /DisplayDocTitle true >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] " +
			fmt.Sprintf("/Resources << /Font << /F1 4 0 R /F2 %d 0 R /F3 %d 0 R >> >> ", font2, font3) +
			"/Contents 5 0 R /StructParents 0 /Tabs /S >>",
		testFontObjectBody(programs[0], desc1),
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Title (shift2eu migration assessment) >>",
		fmt.Sprintf("<< /Type /StructTreeRoot /K [%s] /ParentTree %d 0 R /ParentTreeNextKey 1 >>", kids, parentTreeObject),
	}
	objects = append(objects, elements...)
	objects = append(objects,
		fmt.Sprintf("<< /Nums [0 [%s]] >>", parents),
		testFontObjectBody(programs[1], desc2),
		testFontObjectBody(programs[2], desc3),
		testFontDescriptorBody(programs[0], file1),
		testFontDescriptorBody(programs[1], file2),
		testFontDescriptorBody(programs[2], file3),
		testFontFileStreamBody(programs[0]),
		testFontFileStreamBody(programs[1]),
		testFontFileStreamBody(programs[2]),
		testMetadataStreamBody(),
	)

	var buf bytes.Buffer

	buf.WriteString(pdfMagic)

	offsets := make([]int, len(objects)+1)
	for i, body := range objects {
		offsets[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}

	xrefOffset := buf.Len()

	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objects)+1)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}

	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R /Info 6 0 R >>\nstartxref\n%d\n",
		len(objects)+1, xrefOffset)
	buf.WriteString(pdfEOFMarker)

	return buf.Bytes()
}

// buildTaggedMinimalPDF builds a two-element tagged one-page file of the
// writer's subset.
func buildTaggedMinimalPDF(tb testing.TB) []byte {
	tb.Helper()

	content := strings.Join([]string{
		"q",
		"/Artifact BMC",
		"0.078 0.129 0.239 rg",
		"50 100 495 20 re",
		"f",
		"EMC",
		"/Artifact << /Type /Pagination >> BDC",
		"50 100 495 0 re",
		"S",
		"EMC",
		"/H1 << /MCID 0 >> BDC",
		"BT",
		"/F1 9 Tf",
		"1 0 0 1 50 700 Tm",
		"(Hello) Tj",
		"ET",
		"EMC",
		"/P << /MCID 1 >> BDC",
		"BT",
		"/F1 9 Tf",
		"1 0 0 1 50 680 Tm",
		"(World) Tj",
		"ET",
		"EMC",
		"Q",
	}, "\n")

	return buildTaggedPDF(tb, content, []string{
		"<< /Type /StructElem /S /H1 /P 7 0 R /Pg 3 0 R /K 0 >>",
		"<< /Type /StructElem /S /P /P 7 0 R /K << /Type /MCR /MCID 1 /Pg 3 0 R >> >>",
	}, "8 0 R 9 0 R", "8 0 R 9 0 R")
}

// TestReaderRejectsMalformedMarkedContent pins the reader's strictness over the
// marked-content operators: an unbalanced or nested sequence, a tagged BDC
// without /MCID, an Artifact BDC without /Type /Pagination, and a non-Artifact
// BMC are refused.
func TestReaderRejectsMalformedMarkedContent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stream string
		want   string
	}{
		{name: "an EMC with no sequence", stream: "EMC", want: "EMC with no BDC or BMC"},
		{name: "an unclosed BMC", stream: "/Artifact BMC", want: "no EMC"},
		{name: "an unclosed BDC", stream: "/H1 << /MCID 0 >> BDC", want: "no EMC"},
		{name: "a tagged BDC without /MCID", stream: "/P << >> BDC EMC", want: "without a non-negative integer /MCID"},
		{name: "an Artifact BDC without /Type /Pagination", stream: "/Artifact << >> BDC EMC", want: "/Type /Pagination"},
		{name: "a tagged BDC with an extra property", stream: "/P << /MCID 0 /ActualText (x) >> BDC EMC", want: "want exactly << /MCID n >>"},
		{name: "an Artifact BDC with an extra property", stream: "/Artifact << /Type /Pagination /Alt (x) >> BDC EMC", want: "want exactly << /Type /Pagination >>"},
		{name: "a text run inside an Artifact BMC", stream: "/Artifact BMC BT /F1 9 Tf 1 0 0 1 50 700 Tm (x) Tj ET EMC", want: "only a pagination artifact"},
		{name: "a non-Artifact BMC", stream: "/P BMC EMC", want: "marks only /Artifact with BMC"},
		{name: "a nested tagged BDC", stream: "/P << /MCID 0 >> BDC /P << /MCID 1 >> BDC EMC EMC", want: "nests the marked-content sequence"},
		{name: "a tagged BDC nested in an artifact", stream: "/Artifact BMC /P << /MCID 0 >> BDC EMC EMC", want: "nests the marked-content sequence"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			err := checkContentStream(test.stream)
			if err == nil {
				t.Errorf("the reader accepted the content stream %q, want it refused", test.stream)

				return
			}

			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("the reader refused %q with %v, want a refusal naming %q", test.stream, err, test.want)
			}
		})
	}
}

// decodeWinAnsi decodes one literal string's bytes as WinAnsiEncoding (ISO
// 32000-1, Annex D.2).
func decodeWinAnsi(text string) (string, error) {
	var shown strings.Builder

	for i := 0; i < len(text); i++ {
		c := text[i]

		switch {
		case c >= 0x20 && c <= 0x7E:
			shown.WriteByte(c)
		case c >= 0x80:
			r, ok := winAnsiHigh[c]
			if !ok {
				return "", fmt.Errorf("the literal string holds byte %#02x, which WinAnsiEncoding assigns no character", c)
			}

			shown.WriteRune(r)
		default:
			return "", fmt.Errorf("the literal string holds the raw byte %#02x; every control character of a value is already a visible escape", c)
		}
	}

	return shown.String(), nil
}

// winAnsiHigh is WinAnsiEncoding's bytes 0x80 to 0xFF (ISO 32000-1, Annex D.2).
// Bytes 0x81, 0x8D, 0x8F, 0x90 and 0x9D are unassigned, so a literal string may
// not hold them.
var winAnsiHigh = map[byte]rune{
	0x80: '\u20ac',
	0x82: '\u201a',
	0x83: '\u0192',
	0x84: '\u201e',
	0x85: '\u2026',
	0x86: '\u2020',
	0x87: '\u2021',
	0x88: '\u02c6',
	0x89: '\u2030',
	0x8A: '\u0160',
	0x8B: '\u2039',
	0x8C: '\u0152',
	0x8E: '\u017d',
	0x91: '\u2018',
	0x92: '\u2019',
	0x93: '\u201c',
	0x94: '\u201d',
	0x95: '\u2022',
	0x96: '\u2013',
	0x97: '\u2014',
	0x98: '\u02dc',
	0x99: '\u2122',
	0x9A: '\u0161',
	0x9B: '\u203a',
	0x9C: '\u0153',
	0x9E: '\u017e',
	0x9F: '\u0178',
	0xA0: '\u00a0',
	0xA1: '\u00a1',
	0xA2: '\u00a2',
	0xA3: '\u00a3',
	0xA4: '\u00a4',
	0xA5: '\u00a5',
	0xA6: '\u00a6',
	0xA7: '\u00a7',
	0xA8: '\u00a8',
	0xA9: '\u00a9',
	0xAA: '\u00aa',
	0xAB: '\u00ab',
	0xAC: '\u00ac',
	0xAE: '\u00ae',
	0xAF: '\u00af',
	0xB0: '\u00b0',
	0xB1: '\u00b1',
	0xB2: '\u00b2',
	0xB3: '\u00b3',
	0xB4: '\u00b4',
	0xB5: '\u00b5',
	0xB6: '\u00b6',
	0xB7: '\u00b7',
	0xB8: '\u00b8',
	0xB9: '\u00b9',
	0xBA: '\u00ba',
	0xBB: '\u00bb',
	0xBC: '\u00bc',
	0xBD: '\u00bd',
	0xBE: '\u00be',
	0xBF: '\u00bf',
	0xC0: '\u00c0',
	0xC1: '\u00c1',
	0xC2: '\u00c2',
	0xC3: '\u00c3',
	0xC4: '\u00c4',
	0xC5: '\u00c5',
	0xC6: '\u00c6',
	0xC7: '\u00c7',
	0xC8: '\u00c8',
	0xC9: '\u00c9',
	0xCA: '\u00ca',
	0xCB: '\u00cb',
	0xCC: '\u00cc',
	0xCD: '\u00cd',
	0xCE: '\u00ce',
	0xCF: '\u00cf',
	0xD0: '\u00d0',
	0xD1: '\u00d1',
	0xD2: '\u00d2',
	0xD3: '\u00d3',
	0xD4: '\u00d4',
	0xD5: '\u00d5',
	0xD6: '\u00d6',
	0xD7: '\u00d7',
	0xD8: '\u00d8',
	0xD9: '\u00d9',
	0xDA: '\u00da',
	0xDB: '\u00db',
	0xDC: '\u00dc',
	0xDD: '\u00dd',
	0xDE: '\u00de',
	0xDF: '\u00df',
	0xE0: '\u00e0',
	0xE1: '\u00e1',
	0xE2: '\u00e2',
	0xE3: '\u00e3',
	0xE4: '\u00e4',
	0xE5: '\u00e5',
	0xE6: '\u00e6',
	0xE7: '\u00e7',
	0xE8: '\u00e8',
	0xE9: '\u00e9',
	0xEA: '\u00ea',
	0xEB: '\u00eb',
	0xEC: '\u00ec',
	0xED: '\u00ed',
	0xEE: '\u00ee',
	0xEF: '\u00ef',
	0xF0: '\u00f0',
	0xF1: '\u00f1',
	0xF2: '\u00f2',
	0xF3: '\u00f3',
	0xF4: '\u00f4',
	0xF5: '\u00f5',
	0xF6: '\u00f6',
	0xF7: '\u00f7',
	0xF8: '\u00f8',
	0xF9: '\u00f9',
	0xFA: '\u00fa',
	0xFB: '\u00fb',
	0xFC: '\u00fc',
	0xFD: '\u00fd',
	0xFE: '\u00fe',
	0xFF: '\u00ff',
}

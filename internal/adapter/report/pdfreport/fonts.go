package pdfreport

// font is one of the three fonts the PDF uses. Its value is the number of its
// font resource: /F1, /F2 or /F3.
type font int

// The three fonts, each embedded as a subset TrueType program (PRD #891
// milestone 3, fontdata_generated.go): Arimo Regular for the report's own
// words, Arimo Bold for headings and table header cells, Cousine Regular for
// every value from the inventory or a catalog. Arimo and Cousine are
// metric-compatible with Helvetica, Helvetica-Bold and Courier, whose names
// the constants keep.
const (
	helvetica     font = 1
	helveticaBold font = 2
	courier       font = 3
)

// fonts lists the fonts in resource order.
var fonts = []font{helvetica, helveticaBold, courier}

// resourceName is the font's resource name in a content stream, without its
// slash.
func (f font) resourceName() string {
	switch f {
	case helveticaBold:
		return "F2"
	case courier:
		return "F3"
	default:
		return "F1"
	}
}

// program returns the font's embedded subset program.
func (f font) program() *fontProgram {
	switch f {
	case helveticaBold:
		return &arimoBoldProgram
	case courier:
		return &cousineRegularProgram
	default:
		return &arimoRegularProgram
	}
}

// courierWidth is the advance width of every Cousine character, in thousandths
// of the font size: the font is monospaced.
const courierWidth = 600

// fallbackWidth is the width used for a byte the font does not show: wide
// enough never to let text run past its column.
const fallbackWidth = 1000

// charWidth returns the advance width of r in f, in thousandths of the font
// size. The widths are the embedded fonts' own, the same table the font's
// /Widths array holds, so the layout and every viewer measure text alike.
// Arimo's widths equal Helvetica's standard AFM metrics on every shown byte
// but six (0x83, 0xAF, 0xB1, 0xB5, 0xB7 and 0xF7), where the embedded font's
// width is taken: the provisional width decision of PRD #891 milestone 3.
func charWidth(f font, r rune) int {
	if f == courier {
		return courierWidth
	}

	c, ok := shownByte(r)
	if !ok || c < 0x20 {
		return fallbackWidth
	}

	if width := f.program().widths[c-0x20]; width > 0 {
		return width
	}

	return fallbackWidth
}

// textWidth returns the width of text in f at size points, in thousandths of a
// point.
func textWidth(f font, size int, text string) int {
	width := 0
	for _, r := range text {
		width += charWidth(f, r)
	}

	return width * size
}

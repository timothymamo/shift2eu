package pdfreport

import (
	"strconv"
	"strings"
)

// The file's fixed frame: the header, which names PDF 1.7 (ISO 32000-1), and
// the end-of-file marker.
const (
	fileHeader = "%PDF-1.7\n"
	fileEnd    = "%%EOF\n"
)

// infoTitle is the one entry of the /Info dictionary: a constant, never a value.
const infoTitle = "shift2eu migration assessment"

// The page size: A4 portrait, in points.
const (
	pageWidth  = 595
	pageHeight = 842
)

// The fixed object numbers. Each font takes three objects, its font
// dictionary, its /FontDescriptor and its /FontFile2 stream, each run in the
// order of fonts. Each page then takes two objects, the page and its content
// stream, from firstPageObject on.
const (
	catalogObject             = 1
	pagesObject               = 2
	firstFontObject           = 3
	infoObject                = 6
	firstFontDescriptorObject = 7
	firstFontFileObject       = 10
	metadataObject            = 13
	firstPageObject           = 14
)

// xmpMetadata is the catalog's /Metadata stream: one constant XMP packet, in
// printable ASCII and line feeds, holding the document's title, the same as the
// /Info /Title, and its PDF/UA-1 identification (ISO 14289-1, 5), with no date
// or time so the bytes never change.
const xmpMetadata = `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/">
   <dc:title>
    <rdf:Alt>
     <rdf:li xml:lang="x-default">` + infoTitle + `</rdf:li>
    </rdf:Alt>
   </dc:title>
  </rdf:Description>
  <rdf:Description rdf:about="" xmlns:pdfuaid="http://www.aiim.org/pdfua/ns/id/">
   <pdfuaid:part>1</pdfuaid:part>
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="r"?>`

// textRun is one Tj: text, already escaped where it is a value, drawn in font
// at size points and in colour with its baseline starting at x, y (points). It
// belongs to the structure element elem, or is a pagination artifact. An empty
// run draws nothing: it is the empty marked-content sequence of an element the
// layout drew no text into, such as an empty table cell.
type textRun struct {
	font     font
	size     int
	x, y     int
	text     string
	colour   colour
	elem     *structElem
	artifact bool
	empty    bool
}

// rect is a rectangle in whole points: its left x, bottom y, width and height.
// A rule is a rect of height 0, stroked.
type rect struct {
	x, y, w, h int
}

// point is one point of a path, in thousandths of a point.
type point struct {
	x, y int
}

// subpath is one subpath of a path: its points, joined by straight lines, and
// whether it is closed back to its first point.
type subpath struct {
	points []point
	closed bool
}

// shape is one path the page fills or strokes: its rectangles and subpaths, in
// one colour, and for a stroke its line width in thousandths of a point. A
// shape with neither rectangles nor subpaths draws nothing: a box keeps such a
// placeholder where its fill goes until it knows the fill's height.
type shape struct {
	stroke   bool
	colour   colour
	width    int
	rects    []rect
	subpaths []subpath
}

// shift moves the shape up by dy points (down for a negative dy).
func (s *shape) shift(dy int) {
	for i := range s.rects {
		s.rects[i].y += dy
	}

	for i := range s.subpaths {
		for j := range s.subpaths[i].points {
			s.subpaths[i].points[j].y += dy * milli
		}
	}
}

// fillRect returns a rectangle filled in c.
func fillRect(x, y, w, h int, c colour) shape {
	return shape{colour: c, rects: []rect{{x: x, y: y, w: w, h: h}}}
}

// ruleLine returns a horizontal 0.5 pt --ring rule from x, y, w points long.
func ruleLine(x, y, w int) shape {
	return shape{stroke: true, colour: ringColour, width: hairline, rects: []rect{{x: x, y: y, w: w}}}
}

// hairline is the width of every rule and outline: 0.5 pt, in thousandths.
const hairline = 500

// page is what one page draws: its shapes, then its text runs, each in drawing
// order. Every shape is drawn under every run.
type page struct {
	shapes []shape
	runs   []textRun
}

// pdfFile assembles the objects of the file and its cross-reference table.
type pdfFile struct {
	b       strings.Builder
	offsets []int
}

// object writes object num with the dictionary body, recording its offset.
// Objects are written in number order, so num is always the next number.
func (f *pdfFile) object(num int, body string) {
	f.offsets = append(f.offsets, f.b.Len())
	f.b.WriteString(strconv.Itoa(num) + " 0 obj\n" + body + "\nendobj\n")
}

// stream writes object num as a stream holding data, with its exact /Length.
func (f *pdfFile) stream(num int, data string) {
	f.streamWith(num, "", data)
}

// streamWith writes object num as a stream holding data, its dictionary the
// entries given, each with a leading space, then its exact /Length.
func (f *pdfFile) streamWith(num int, entries, data string) {
	f.offsets = append(f.offsets, f.b.Len())
	f.b.WriteString(strconv.Itoa(num) + " 0 obj\n<<" + entries + " /Length " + strconv.Itoa(len(data)) + " >>\nstream\n")
	f.b.WriteString(data)
	f.b.WriteString("\nendstream\nendobj\n")
}

// fontDict returns the TrueType font dictionary of p: WinAnsiEncoding, the
// widths of the bytes 0x20 to 0xFF, and its /FontDescriptor, object desc.
func fontDict(p *fontProgram, desc int) string {
	widths := make([]string, 0, len(p.widths))
	for _, width := range p.widths {
		widths = append(widths, strconv.Itoa(width))
	}

	return "<< /Type /Font /Subtype /TrueType /BaseFont /" + p.baseFont + " /Encoding /WinAnsiEncoding" +
		" /FirstChar 32 /LastChar 255 /Widths [" + strings.Join(widths, " ") + "] /FontDescriptor " + ref(desc) + " >>"
}

// fontDescriptor returns the /FontDescriptor dictionary of p, its font program
// the /FontFile2 stream, object file.
func fontDescriptor(p *fontProgram, file int) string {
	bbox := make([]string, 0, len(p.fontBBox))
	for _, n := range p.fontBBox {
		bbox = append(bbox, strconv.Itoa(n))
	}

	return "<< /Type /FontDescriptor /FontName /" + p.baseFont + " /Flags " + strconv.Itoa(p.flags) +
		" /FontBBox [" + strings.Join(bbox, " ") + "] /ItalicAngle " + strconv.Itoa(p.italicAngle) +
		" /Ascent " + strconv.Itoa(p.ascent) + " /Descent " + strconv.Itoa(p.descent) +
		" /CapHeight " + strconv.Itoa(p.capHeight) + " /XHeight " + strconv.Itoa(p.xHeight) +
		" /StemV " + strconv.Itoa(p.stemV) + " /FontFile2 " + ref(file) + " >>"
}

// The catalog's constant keys of the tagged PDF (PRD #891): the file is tagged,
// its language is British English, and a viewer shows its title rather than
// its file name.
const (
	markInfo          = "/MarkInfo << /Marked true >>"
	documentLanguage  = "/Lang (en-GB)"
	viewerPreferences = "/ViewerPreferences << /DisplayDocTitle true >>"
)

// writeFile returns the whole PDF of pages: the header, the catalog, the page
// tree, the three fonts, the info dictionary, the fonts' descriptors and
// programs, the XMP metadata, each page and its content stream,
// the structure tree root and its elements, the cross-reference table with its
// 20-byte entries, the trailer and the end-of-file marker. Every byte is a line
// feed or printable ASCII.
func writeFile(pages []*page) string {
	var f pdfFile

	streams := make([]string, len(pages))
	marked := make([][]*structElem, len(pages))

	for i, p := range pages {
		streams[i], marked[i] = contentStream(p)
	}

	tree := buildTree(marked, firstPageObject+2*len(pages))

	f.b.WriteString(fileHeader)

	f.object(catalogObject, "<< /Type /Catalog /Pages "+ref(pagesObject)+" "+markInfo+" "+documentLanguage+
		" /Metadata "+ref(metadataObject)+" /StructTreeRoot "+ref(tree.rootObject)+" "+viewerPreferences+" >>")

	kids := make([]string, 0, len(pages))
	for i := range pages {
		kids = append(kids, ref(firstPageObject+2*i))
	}

	f.object(pagesObject, "<< /Type /Pages /Kids ["+strings.Join(kids, " ")+"] /Count "+strconv.Itoa(len(pages))+" >>")

	for i, entry := range fonts {
		f.object(firstFontObject+i, fontDict(entry.program(), firstFontDescriptorObject+i))
	}

	f.object(infoObject, "<< /Title "+pdfString(infoTitle)+" >>")

	for i, entry := range fonts {
		f.object(firstFontDescriptorObject+i, fontDescriptor(entry.program(), firstFontFileObject+i))
	}

	// The font program is the generated constant, copied verbatim: the writer
	// runs no compressor (PRD #891, Fonts).
	for i, entry := range fonts {
		p := entry.program()
		f.streamWith(firstFontFileObject+i, " /Length1 "+strconv.Itoa(p.length1)+
			" /Filter [/ASCII85Decode /FlateDecode]", p.fontFile)
	}

	f.streamWith(metadataObject, " /Type /Metadata /Subtype /XML", xmpMetadata)

	fontResources := make([]string, 0, len(fonts))
	for i, entry := range fonts {
		fontResources = append(fontResources, "/"+entry.resourceName()+" "+ref(firstFontObject+i))
	}

	resources := "/Resources << /Font << " + strings.Join(fontResources, " ") + " >> >>"
	mediaBox := "/MediaBox [0 0 " + strconv.Itoa(pageWidth) + " " + strconv.Itoa(pageHeight) + "]"

	for i := range pages {
		num := firstPageObject + 2*i
		f.object(num, "<< /Type /Page /Parent "+ref(pagesObject)+" "+mediaBox+" "+resources+
			" /Contents "+ref(num+1)+" /StructParents "+strconv.Itoa(i)+" /Tabs /S >>")
		f.stream(num+1, streams[i])
	}

	tree.write(&f, marked)

	xref := f.b.Len()
	count := len(f.offsets) + 1

	f.b.WriteString("xref\n0 " + strconv.Itoa(count) + "\n")
	f.b.WriteString("0000000000 65535 f \n")

	for _, offset := range f.offsets {
		digits := strconv.Itoa(offset)
		f.b.WriteString(strings.Repeat("0", 10-len(digits)) + digits + " 00000 n \n")
	}

	f.b.WriteString("trailer\n<< /Size " + strconv.Itoa(count) + " /Root " + ref(catalogObject) +
		" /Info " + ref(infoObject) + " >>\nstartxref\n" + strconv.Itoa(xref) + "\n" + fileEnd)

	return f.b.String()
}

// ref returns an indirect reference to object num.
func ref(num int) string { return strconv.Itoa(num) + " 0 R" }

// contentStream returns the content stream of p and the structure element of
// each of its marked-content identifiers, in MCID order. The stream holds its
// shapes inside q and Q and one /Artifact BMC ... EMC sequence, each pathed
// with re, m, l and h and completed with f or S, then one text object holding
// every run, each placed by an absolute text matrix and drawn with Tj. A
// colour (rg, RG), a line width (w) and a font (Tf) are set only when they
// change. Consecutive runs of one structure element form one marked-content
// sequence, /<type> << /MCID n >> BDC ... EMC, its MCID the next of the page
// from 0; consecutive pagination artifacts form one /Artifact << /Type
// /Pagination >> BDC ... EMC sequence. Sequences never nest. These nineteen
// operators are the whole set (ADR 0049, Drawing: the operator set): every
// operand is an integer, a decimal of three places, a literal string, a name
// or a constant property list.
func contentStream(p *page) (string, []*structElem) {
	var b strings.Builder

	if len(p.shapes) > 0 {
		b.WriteString("q\n/Artifact BMC\n")
		writeShapes(&b, p.shapes)
		b.WriteString("EMC\nQ\n")
	}

	b.WriteString("BT")

	var (
		current font
		size    int
		ink     colour
		open    bool
		elem    *structElem
		mcids   []*structElem
	)

	for _, run := range p.runs {
		if run.elem == nil && !run.artifact {
			panic("pdfreport: a text run belongs to no structure element and is no artifact: the layout drew it untagged")
		}

		if !open || run.empty || run.artifact != (elem == nil) || run.elem != elem {
			if open {
				b.WriteString("\nEMC")
			}

			open, elem = true, run.elem

			if run.artifact {
				b.WriteString("\n/Artifact << /Type /Pagination >> BDC")
			} else {
				b.WriteString("\n" + elem.role.name() + " << /MCID " + strconv.Itoa(len(mcids)) + " >> BDC")
				mcids = append(mcids, elem)
			}
		}

		if run.empty {
			continue
		}

		if run.colour != ink {
			ink = run.colour
			b.WriteString("\n" + ink.operands() + " rg")
		}

		if run.font != current || run.size != size {
			current, size = run.font, run.size
			b.WriteString("\n/" + current.resourceName() + " " + strconv.Itoa(size) + " Tf")
		}

		b.WriteString("\n1 0 0 1 " + strconv.Itoa(run.x) + " " + strconv.Itoa(run.y) + " Tm\n")
		b.WriteString(pdfString(run.text) + " Tj")
	}

	if open {
		b.WriteString("\nEMC")
	}

	b.WriteString("\nET")

	return b.String(), mcids
}

// writeShapes writes the shapes in order. The colour and line width start
// unset after q, so the first shape of each kind sets its own.
func writeShapes(b *strings.Builder, shapes []shape) {
	var fill, stroke colour

	width := -1

	for _, s := range shapes {
		if len(s.rects) == 0 && len(s.subpaths) == 0 {
			continue
		}

		switch {
		case s.stroke:
			if s.colour != stroke {
				stroke = s.colour
				b.WriteString(stroke.operands() + " RG\n")
			}

			if s.width != width {
				width = s.width
				b.WriteString(decimal(width) + " w\n")
			}
		case s.colour != fill:
			fill = s.colour
			b.WriteString(fill.operands() + " rg\n")
		}

		for _, r := range s.rects {
			b.WriteString(strconv.Itoa(r.x) + " " + strconv.Itoa(r.y) + " " + strconv.Itoa(r.w) + " " +
				strconv.Itoa(r.h) + " re\n")
		}

		for _, sp := range s.subpaths {
			for i, pt := range sp.points {
				op := " l\n"
				if i == 0 {
					op = " m\n"
				}

				b.WriteString(decimal(pt.x) + " " + decimal(pt.y) + op)
			}

			if sp.closed {
				b.WriteString("h\n")
			}
		}

		if s.stroke {
			b.WriteString("S\n")
		} else {
			b.WriteString("f\n")
		}
	}
}

// decimal writes n thousandths as a decimal with exactly three places and no
// sign: 500 is "0.500", 43 is "0.043". It writes the operands of m, l, w, rg
// and RG (ADR 0049, Drawing: the operator set); re and Tm take integers and
// never pass through it. The layout never draws below zero, so n
// is never negative; a negative n is a bug of the layout, and decimal panics
// rather than write a signed or malformed number into the PDF.
func decimal(n int) string {
	if n < 0 {
		panic("pdfreport: decimal of a negative number " + strconv.Itoa(n) + ": the layout drew below zero")
	}

	fraction := strconv.Itoa(n % milli)

	return strconv.Itoa(n/milli) + "." + strings.Repeat("0", 3-len(fraction)) + fraction
}

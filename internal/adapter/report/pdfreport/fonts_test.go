package pdfreport_test

// This file pins PRD #891 milestone 3's embedded fonts and XMP metadata: the
// generated subset font constants, the writer's width tables against the fonts'
// hmtx advances, every PDF's three embedded TrueType fonts and their
// descriptors and /FontFile2 streams, the catalog's XMP packet, and that the
// content streams stay byte for byte what milestone 2 wrote.

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/ascii85"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
)

// The pinned SHA-256 of each raw subset font program, literal in the test so a
// regenerated font fails until the test is updated, and the resource it is
// embedded as.
var pinnedFontPrograms = []struct {
	resource, sha256 string
}{
	{resource: "F1", sha256: "54e4e39f263597b81cb0f9a332052ee982ef9c2b69a0287083d0588269a83210"},
	{resource: "F2", sha256: "3aa3e572a1d0c2de36563e1eadb09e9d578a4278d8c5c0857f46531c52be0c26"},
	{resource: "F3", sha256: "1171598266857603a8cedd5866bfdef85cbb45c50768d6603bd8144610f99768"},
}

// fontProgramsByResource returns the generated programs keyed by resource name.
func fontProgramsByResource(tb invariantReporter) map[string]pdfreport.TestFontProgram {
	tb.Helper()

	programs := make(map[string]pdfreport.TestFontProgram)
	for _, p := range pdfreport.FontPrograms() {
		programs[p.Resource] = p
	}

	if len(programs) != len(pinnedFontPrograms) {
		tb.Fatalf("pdfreport exposes %d font programs, want %d", len(programs), len(pinnedFontPrograms))
	}

	return programs
}

// sfntTable is one SFNT table's offset and length, in bytes.
type sfntTable struct {
	offset, length int
}

func be16(tb testing.TB, data []byte, at int) int {
	tb.Helper()

	if at < 0 || at+2 > len(data) {
		tb.Fatalf("sfnt: read a 16-bit number at offset %d of a %d-byte font", at, len(data))
	}

	return int(binary.BigEndian.Uint16(data[at : at+2]))
}

func be32(tb testing.TB, data []byte, at int) int {
	tb.Helper()

	if at < 0 || at+4 > len(data) {
		tb.Fatalf("sfnt: read a 32-bit number at offset %d of a %d-byte font", at, len(data))
	}

	return int(binary.BigEndian.Uint32(data[at : at+4]))
}

// sfntTables reads an sfnt font's table directory.
func sfntTables(tb testing.TB, raw []byte) map[string]sfntTable {
	tb.Helper()

	if len(raw) < 12 {
		tb.Fatalf("the font is %d bytes, too short for an sfnt header", len(raw))
	}

	numTables := be16(tb, raw, 4)
	if 12+16*numTables > len(raw) {
		tb.Fatalf("the font's %d table records run past its %d bytes", numTables, len(raw))
	}

	tables := make(map[string]sfntTable, numTables)

	for i := range numTables {
		at := 12 + 16*i
		tag := string(raw[at : at+4])
		offset := be32(tb, raw, at+8)
		length := be32(tb, raw, at+12)

		if offset < 0 || length < 0 || offset+length > len(raw) {
			tb.Fatalf("the font's %s table at offset %d length %d runs past its %d bytes", tag, offset, length, len(raw))
		}

		tables[tag] = sfntTable{offset: offset, length: length}
	}

	return tables
}

// sfntCmap parses every Unicode cmap subtable (formats 4 and 12) and returns
// each subtable's Unicode-to-glyph mapping, and the number of subtables read.
func sfntCmap(tb testing.TB, raw []byte, table sfntTable) []map[rune]int {
	tb.Helper()

	data := raw[table.offset : table.offset+table.length]
	if len(data) < 4 {
		tb.Fatalf("the font's cmap table is %d bytes, too short", len(data))
	}

	numSubtables := be16(tb, data, 2)
	maps := make([]map[rune]int, 0, numSubtables)

	for i := range numSubtables {
		record := 4 + 8*i
		if record+8 > len(data) {
			tb.Fatalf("the font's cmap record %d runs past its %d bytes", i, len(data))
		}

		platform := be16(tb, data, record)
		encoding := be16(tb, data, record+2)
		offset := be32(tb, data, record+4)

		unicode := platform == 0 && (encoding == 3 || encoding == 4) ||
			platform == 3 && (encoding == 1 || encoding == 10)
		if !unicode {
			continue
		}

		if offset < 0 || offset+2 > len(data) {
			tb.Fatalf("the font's cmap subtable %d starts at %d, past its %d bytes", i, offset, len(data))
		}

		sub := data[offset:]
		mapping := make(map[rune]int)

		switch format := be16(tb, sub, 0); format {
		case 4:
			parseCmap4(tb, sub, mapping)
		case 12:
			parseCmap12(tb, sub, mapping)
		default:
			tb.Fatalf("the font's Unicode cmap subtable %d has format %d, want 4 or 12", i, format)
		}

		maps = append(maps, mapping)
	}

	if len(maps) == 0 {
		tb.Fatalf("the font has no Unicode cmap subtable")
	}

	return maps
}

// parseCmap4 reads one format-4 cmap subtable into mapping.
func parseCmap4(tb testing.TB, sub []byte, mapping map[rune]int) {
	tb.Helper()

	segCount := be16(tb, sub, 6) / 2
	endCodes := 14
	startCodes := endCodes + 2*segCount + 2
	deltas := startCodes + 2*segCount
	rangeOffsets := deltas + 2*segCount

	if rangeOffsets+2*segCount > len(sub) {
		tb.Fatalf("the font's format-4 cmap (%d bytes) is too short for %d segments", len(sub), segCount)
	}

	for i := range segCount {
		end := be16(tb, sub, endCodes+2*i)
		start := be16(tb, sub, startCodes+2*i)
		if start == 0xFFFF && end == 0xFFFF {
			continue
		}

		if start > end {
			tb.Fatalf("the font's format-4 cmap segment %d starts at %#x after its end %#x", i, start, end)
		}

		delta := be16(tb, sub, deltas+2*i)
		if delta >= 0x8000 {
			delta -= 0x10000
		}

		rangeOffsetPos := rangeOffsets + 2*i
		rangeOffset := be16(tb, sub, rangeOffsetPos)

		for cp := start; cp <= end; cp++ {
			var glyph int

			if rangeOffset == 0 {
				glyph = (cp + delta) & 0xFFFF
			} else {
				at := rangeOffsetPos + rangeOffset + 2*(cp-start)
				glyph = be16(tb, sub, at)
				if glyph != 0 {
					glyph = (glyph + delta) & 0xFFFF
				}
			}

			if glyph != 0 {
				mapping[rune(cp)] = glyph //nolint:gosec // cp is a format-4 code bounded by 0xFFFF
			}
		}
	}
}

// parseCmap12 reads one format-12 cmap subtable into mapping.
func parseCmap12(tb testing.TB, sub []byte, mapping map[rune]int) {
	tb.Helper()

	groups := be32(tb, sub, 12)
	if 16+12*groups > len(sub) {
		tb.Fatalf("the font's format-12 cmap (%d bytes) is too short for %d groups", len(sub), groups)
	}

	for i := range groups {
		at := 16 + 12*i
		start := be32(tb, sub, at)
		end := be32(tb, sub, at+4)
		startGlyph := be32(tb, sub, at+8)

		if end < start || end > 0x10FFFF {
			tb.Fatalf("the font's format-12 cmap group %d spans %#x to %#x", i, start, end)
		}

		for cp := start; cp <= end; cp++ {
			glyph := startGlyph + cp - start
			if glyph != 0 {
				mapping[rune(cp)] = glyph //nolint:gosec // cp is a format-12 code bounded by 0x10FFFF
			}
		}
	}
}

// TestGeneratedFontPrograms pins the generated subset font constants: each
// decodes and decompresses to the pinned SHA-256 and length, is an sfnt with
// 217 glyphs, maps exactly the 216 shown characters and nothing else, and has
// hmtx advances that scale half-up to its width table.
func TestGeneratedFontPrograms(t *testing.T) {
	t.Parallel()

	programs := fontProgramsByResource(t)
	characters := pdfreport.WinAnsiCharacters()
	if len(characters) != 216 {
		t.Fatalf("shownByte keeps %d characters, want 216", len(characters))
	}

	shownRunes := make(map[rune]bool, len(characters))
	for _, r := range characters {
		shownRunes[r] = true
	}

	for _, tc := range pinnedFontPrograms {
		t.Run(tc.resource, func(t *testing.T) {
			t.Parallel()

			program, ok := programs[tc.resource]
			if !ok {
				t.Fatalf("no generated font program for resource %s", tc.resource)
			}

			if program.SHA256 != tc.sha256 {
				t.Errorf("%s's program sha256 is %s, want %s", tc.resource, program.SHA256, tc.sha256)
			}

			raw := decodeFontFile(t, program.FontFile)

			if len(raw) != program.Length1 {
				t.Errorf("%s decompresses to %d bytes, want length1 %d", tc.resource, len(raw), program.Length1)
			}

			sum := sha256.Sum256(raw)
			if got := hex.EncodeToString(sum[:]); got != tc.sha256 {
				t.Errorf("%s decompresses to SHA-256 %s, want the pinned %s", tc.resource, got, tc.sha256)
			}

			tables := sfntTables(t, raw)
			maxp, ok := tables["maxp"]
			if !ok {
				t.Fatalf("%s has no maxp table", tc.resource)
			}

			if glyphs := be16(t, raw, maxp.offset+4); glyphs != 217 {
				t.Errorf("%s has %d glyphs, want 217 (.notdef plus the 216 shown characters)", tc.resource, glyphs)
			}

			cmap, ok := tables["cmap"]
			if !ok {
				t.Fatalf("%s has no cmap table", tc.resource)
			}

			cmaps := sfntCmap(t, raw, cmap)

			for _, mapping := range cmaps {
				if len(mapping) != len(shownRunes) {
					t.Errorf("%s's Unicode cmap maps %d characters, want exactly the %d shown characters", tc.resource, len(mapping), len(shownRunes))
				}

				seenGlyphs := make(map[int]bool, len(shownRunes))

				for r := range mapping {
					if !shownRunes[r] {
						t.Errorf("%s's Unicode cmap maps U+%04X, which WinAnsiEncoding does not show", tc.resource, r)
					}
				}

				for r := range shownRunes {
					glyph, ok := mapping[r]
					if !ok {
						t.Errorf("%s's Unicode cmap does not map U+%04X", tc.resource, r)

						continue
					}

					if glyph <= 0 || glyph >= 217 {
						t.Errorf("%s maps U+%04X to glyph %d, want a glyph of 1 to 216", tc.resource, r, glyph)
					}

					if seenGlyphs[glyph] {
						t.Errorf("%s maps more than one character to glyph %d", tc.resource, glyph)
					}

					seenGlyphs[glyph] = true
				}

				if len(seenGlyphs) != 216 {
					t.Errorf("%s's Unicode cmap maps %d distinct glyphs, want the 216 shown characters' glyphs", tc.resource, len(seenGlyphs))
				}
			}
			head, ok := tables["head"]
			if !ok {
				t.Fatalf("%s has no head table", tc.resource)
			}

			upem := be16(t, raw, head.offset+18)
			if upem <= 0 {
				t.Fatalf("%s's unitsPerEm is %d", tc.resource, upem)
			}

			hhea, ok := tables["hhea"]
			if !ok {
				t.Fatalf("%s has no hhea table", tc.resource)
			}

			numHMetrics := be16(t, raw, hhea.offset+34)

			hmtx, ok := tables["hmtx"]
			if !ok {
				t.Fatalf("%s has no hmtx table", tc.resource)
			}

			if numHMetrics <= 0 || 4*numHMetrics > hmtx.length {
				t.Fatalf("%s's hmtx table (%d bytes) does not hold %d metrics", tc.resource, hmtx.length, numHMetrics)
			}

			mapping := cmaps[0]

			for b := 0x20; b <= 0xFF; b++ {
				idx := b - 0x20
				r, shown := characters[byte(b)]

				if !shown {
					if program.Widths[idx] != 0 {
						t.Errorf("%s's width for unshown byte %#02x is %d, want 0", tc.resource, b, program.Widths[idx])
					}

					continue
				}

				glyph := mapping[r]
				advanceAt := hmtx.offset + 4*min(glyph, numHMetrics-1)
				advance := be16(t, raw, advanceAt)
				scaled := (advance*2000 + upem) / (2 * upem)

				if program.Widths[idx] != scaled {
					t.Errorf("%s's width for byte %#02x (U+%04X) is %d, but hmtx advance %d scales to %d",
						tc.resource, b, r, program.Widths[idx], advance, scaled)
				}
			}
		})
	}
}

// decodeFontFile ASCII85-decodes a program's fontFile and decompresses it with
// zlib, returning the raw subset font program.
func decodeFontFile(tb testing.TB, fontFile string) []byte {
	tb.Helper()

	if !strings.HasSuffix(fontFile, "~>") {
		tb.Fatalf("the font file does not end in the ASCII85 end marker ~>")
	}

	src := []byte(strings.TrimSuffix(fontFile, "~>"))
	dst := make([]byte, len(src))
	ndst, nsrc, err := ascii85.Decode(dst, src, true)
	if err != nil {
		tb.Fatalf("ASCII85-decode the font file: %v", err)
	}

	if nsrc != len(src) {
		tb.Fatalf("ASCII85-decode consumed %d of the %d bytes", nsrc, len(src))
	}

	reader, err := zlib.NewReader(bytes.NewReader(dst[:ndst]))
	if err != nil {
		tb.Fatalf("open the font file's zlib stream: %v", err)
	}

	raw, err := io.ReadAll(reader)
	if err != nil {
		tb.Fatalf("decompress the font file: %v", err)
	}

	if err := reader.Close(); err != nil {
		tb.Fatalf("close the font file's zlib stream: %v", err)
	}

	return raw
}

// TestWriterWidthsMatchSubsetFonts pins that the writer's width table for every
// byte shownByte keeps equals the embedded subset's width table: Arimo Regular
// for Helvetica/F1, Arimo Bold for Helvetica-Bold/F2 and Cousine for Courier/F3.
func TestWriterWidthsMatchSubsetFonts(t *testing.T) {
	t.Parallel()

	programs := fontProgramsByResource(t)
	characters := pdfreport.WinAnsiCharacters()

	bytes := make([]byte, 0, len(characters))
	for b := range characters {
		bytes = append(bytes, b)
	}

	slices.Sort(bytes)

	for _, tc := range pinnedFontPrograms {
		t.Run(tc.resource, func(t *testing.T) {
			t.Parallel()

			program := programs[tc.resource]

			for _, b := range bytes {
				r := characters[b]
				want := program.Widths[int(b)-0x20]
				if got := pdfreport.TextWidth(tc.resource, 1, string(r)); got != want {
					t.Errorf("the writer's width of byte %#02x (U+%04X) in %s is %d, want the embedded font's %d",
						b, r, tc.resource, got, want)
				}
			}
		})
	}
}

// goldenPDFPaths returns every committed golden PDF: the package's own goldens
// and the built binary's e2e goldens.
func goldenPDFPaths(tb testing.TB) []string {
	tb.Helper()

	goldens, err := filepath.Glob(filepath.Join("testdata", "*.golden.pdf"))
	if err != nil {
		tb.Fatalf("glob testdata/*.golden.pdf: %v", err)
	}

	if len(goldens) == 0 {
		tb.Fatal("no golden PDF matches testdata/*.golden.pdf")
	}

	for _, name := range e2eGoldens {
		goldens = append(goldens, filepath.Join(e2eGoldenDir, name))
	}

	return goldens
}

// checkEmbeddedFonts checks the three embedded TrueType fonts every PDF must
// carry: one per resource F1 to F3, matching its generated subset program in
// /BaseFont, /Widths, /FontDescriptor and /FontFile2, with no other font
// object and no core-font BaseFont left.
func checkEmbeddedFonts(tb invariantReporter, file *testPDF) {
	tb.Helper()

	programs := fontProgramsByResource(tb)
	characters := pdfreport.WinAnsiCharacters()

	if len(file.pages) == 0 {
		tb.Fatalf("pdf: the file has no page to read its font resources from")
	}

	wantResources := make([]string, 0, len(programs))
	for resource := range programs {
		wantResources = append(wantResources, resource)
	}

	sort.Strings(wantResources)

	resourceFonts := make(map[string]int, len(programs))

	for pageIndex, page := range file.pages {
		owner := fmt.Sprintf("page %d", pageIndex+1)
		obj := file.object(tb, page.num)
		resources := obj.dict.mustDict(tb, owner, "Resources")
		fonts := resources.mustDict(tb, owner+"'s /Resources", "Font")

		if names := fonts.names(); !slices.Equal(names, wantResources) {
			tb.Fatalf("pdf: %s's /Resources /Font names %v, want exactly %v", owner, names, wantResources)
		}

		for _, resource := range wantResources {
			value, ok := fonts.get(resource)
			if !ok || value.kind != pdfValueRef {
				tb.Fatalf("pdf: %s's /Resources /Font has no indirect reference for /%s", owner, resource)
			}

			if previous, ok := resourceFonts[resource]; ok && previous != value.ref {
				tb.Fatalf("pdf: %s's /%s names object %d, when an earlier page names %d", owner, resource, value.ref, previous)
			}

			resourceFonts[resource] = value.ref
		}
	}

	fontObjectNums := make(map[int]bool, len(programs))
	for _, obj := range file.order {
		if name, ok := obj.typeName(); ok && name == "Font" {
			fontObjectNums[obj.num] = true
		}
	}

	if len(fontObjectNums) != len(programs) {
		tb.Fatalf("pdf: the file holds %d font object(s), want exactly %d, one per resource", len(fontObjectNums), len(programs))
	}

	seenFonts := make(map[int]bool, len(programs))

	for _, resource := range wantResources {
		program := programs[resource]
		fontNum := resourceFonts[resource]
		if seenFonts[fontNum] {
			tb.Fatalf("pdf: two font resources name the same font object %d", fontNum)
		}

		seenFonts[fontNum] = true

		if !fontObjectNums[fontNum] {
			tb.Fatalf("pdf: the /%s resource names object %d, which is no /Font object", resource, fontNum)
		}

		obj := file.object(tb, fontNum)
		owner := fmt.Sprintf("the /%s font object %d", resource, fontNum)
		dict := obj.dict

		mustType(tb, obj, "Font")

		if subtype := dict.mustName(tb, owner, "Subtype"); subtype != "TrueType" {
			tb.Fatalf("pdf: %s's /Subtype is /%s, want /TrueType", owner, subtype)
		}

		if base := dict.mustName(tb, owner, "BaseFont"); base != program.BaseFont {
			tb.Fatalf("pdf: %s's /BaseFont is /%s, want /%s", owner, base, program.BaseFont)
		}

		if encoding := dict.mustName(tb, owner, "Encoding"); encoding != "WinAnsiEncoding" {
			tb.Fatalf("pdf: %s's /Encoding is /%s, want /WinAnsiEncoding", owner, encoding)
		}

		if first := dict.mustNumber(tb, owner, "FirstChar"); first != 32 {
			tb.Fatalf("pdf: %s's /FirstChar is %d, want 32", owner, first)
		}

		if last := dict.mustNumber(tb, owner, "LastChar"); last != 255 {
			tb.Fatalf("pdf: %s's /LastChar is %d, want 255", owner, last)
		}

		widths := dict.mustArray(tb, owner, "Widths")
		if len(widths) != 224 {
			tb.Fatalf("pdf: %s's /Widths holds %d entries, want 224", owner, len(widths))
		}

		for i, width := range widths {
			if width.kind != pdfValueInteger {
				tb.Fatalf("pdf: %s's /Widths entry %d is %s, want an integer", owner, i, kindName(width.kind))
			}
		}

		for idx, want := range program.Widths {
			if got := widths[idx].num; got != want {
				tb.Fatalf("pdf: %s's /Widths entry %d (byte %#02x) is %d, want the program's %d", owner, idx, byte(0x20+idx), got, want)
			}
		}

		for b, r := range characters {
			idx := int(b) - 0x20
			want := program.Widths[idx]

			if got := pdfreport.TextWidth(resource, 1, string(r)); got != want {
				tb.Fatalf("pdf: the writer's width for byte %#02x in %s is %d, want the program's %d", b, resource, got, want)
			}
		}

		descRef := dict.mustRef(tb, owner, "FontDescriptor")
		descObj := file.object(tb, descRef)
		descOwner := fmt.Sprintf("the /%s FontDescriptor object %d", resource, descRef)

		mustType(tb, descObj, "FontDescriptor")

		if descObj.hasStream {
			tb.Fatalf("pdf: %s is a stream, want a dictionary", descOwner)
		}

		desc := descObj.dict

		if fontName := desc.mustName(tb, descOwner, "FontName"); fontName != program.BaseFont {
			tb.Fatalf("pdf: %s's /FontName is /%s, want /%s", descOwner, fontName, program.BaseFont)
		}

		if flags := desc.mustNumber(tb, descOwner, "Flags"); flags != program.Flags {
			tb.Fatalf("pdf: %s's /Flags is %d, want %d", descOwner, flags, program.Flags)
		}

		bbox := desc.mustArray(tb, descOwner, "FontBBox")
		if len(bbox) != 4 {
			tb.Fatalf("pdf: %s's /FontBBox holds %d numbers, want 4", descOwner, len(bbox))
		}

		for i, number := range bbox {
			if number.kind != pdfValueInteger || number.num != program.FontBBox[i] {
				tb.Fatalf("pdf: %s's /FontBBox[%d] is %d (kind %s), want %d", descOwner, i, number.num, kindName(number.kind), program.FontBBox[i])
			}
		}

		descriptorNumbers := []struct {
			name string
			want int
		}{
			{name: "ItalicAngle", want: program.ItalicAngle},
			{name: "Ascent", want: program.Ascent},
			{name: "Descent", want: program.Descent},
			{name: "CapHeight", want: program.CapHeight},
			{name: "StemV", want: program.StemV},
		}

		for _, field := range descriptorNumbers {
			if got := desc.mustNumber(tb, descOwner, field.name); got != field.want {
				tb.Fatalf("pdf: %s's /%s is %d, want %d", descOwner, field.name, got, field.want)
			}
		}

		if xHeight := desc.mustNumber(tb, descOwner, "XHeight"); xHeight != program.XHeight {
			tb.Fatalf("pdf: %s's /XHeight is %d, want the program's %d", descOwner, xHeight, program.XHeight)
		}

		fileRef := desc.mustRef(tb, descOwner, "FontFile2")
		fileObj := file.object(tb, fileRef)
		fileOwner := fmt.Sprintf("the /%s /FontFile2 object %d", resource, fileRef)

		if !fileObj.hasStream {
			tb.Fatalf("pdf: %s is not a stream", fileOwner)
		}

		filter := fileObj.dict.mustArray(tb, fileOwner, "Filter")
		if len(filter) != 2 || filter[0].kind != pdfValueName || filter[0].name != "ASCII85Decode" ||
			filter[1].kind != pdfValueName || filter[1].name != "FlateDecode" {
			tb.Fatalf("pdf: %s's /Filter is not [/ASCII85Decode /FlateDecode]", fileOwner)
		}

		if length1 := fileObj.dict.mustNumber(tb, fileOwner, "Length1"); length1 != program.Length1 {
			tb.Fatalf("pdf: %s's /Length1 is %d, want %d", fileOwner, length1, program.Length1)
		}

		if string(fileObj.stream) != program.FontFile {
			tb.Fatalf("pdf: %s's stream data is %d bytes, want the program's fontFile copied verbatim (%d bytes)",
				fileOwner, len(fileObj.stream), len(program.FontFile))
		}
	}

	if len(seenFonts) != len(programs) {
		tb.Fatalf("pdf: the file's fonts cover %d resource(s), want %d", len(seenFonts), len(programs))
	}
}

const (
	dcNamespace    = "http://purl.org/dc/elements/1.1/"
	rdfNamespace   = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	xmlNamespace   = "http://www.w3.org/XML/1998/namespace"
	pdfuaNamespace = "http://www.aiim.org/pdfua/ns/id/"
	xmpTitle       = "shift2eu migration assessment"
)

var xmpDateLike = regexp.MustCompile(`(?:\b(?:19|20)[0-9]{2}[-/][0-9]{1,2}[-/][0-9]{1,2}\b)|(?:\b[0-9]{1,2}:[0-9]{2}(?::[0-9]{2})?\b)`)

// xmpElement is one element of the XMP packet and its ancestors' names.
type xmpElement struct {
	name      xml.Name
	ancestors []xml.Name
	attrs     []xml.Attr
	text      strings.Builder
}

func xmpAttr(el *xmpElement, space, local string) (string, bool) {
	for _, attr := range el.attrs {
		if attr.Name.Space == space && attr.Name.Local == local {
			return attr.Value, true
		}
	}

	return "", false
}

// checkMetadata checks the catalog's XMP metadata stream: /Type /Metadata,
// /Subtype /XML, no filter, printable ASCII, an xpacket carrying dc:title
// "shift2eu migration assessment" as an rdf:Alt with x-default and
// pdfuaid:part 1, no date or time, and an /Info /Title equal to dc:title when
// present.
func checkMetadata(tb invariantReporter, file *testPDF) {
	tb.Helper()

	root := file.trailer.mustRef(tb, "the trailer", "Root")
	catalog := file.object(tb, root).dict

	ref := catalog.mustRef(tb, "the catalog", "Metadata")
	obj := file.object(tb, ref)
	owner := fmt.Sprintf("the catalog's /Metadata stream %d", ref)

	mustType(tb, obj, "Metadata")

	if !obj.hasStream {
		tb.Fatalf("pdf: %s is not a stream", owner)
	}

	if subtype := obj.dict.mustName(tb, owner, "Subtype"); subtype != "XML" {
		tb.Fatalf("pdf: %s's /Subtype is /%s, want /XML", owner, subtype)
	}

	if _, ok := obj.dict.get("Filter"); ok {
		tb.Fatalf("pdf: %s holds a /Filter, want the metadata stream uncompressed", owner)
	}

	for i, b := range obj.stream {
		if b != '\n' && (b < 0x20 || b > 0x7E) {
			tb.Fatalf("pdf: %s holds byte %#02x at offset %d, outside printable ASCII plus line feeds", owner, b, i)
		}
	}

	data := string(obj.stream)
	if !strings.Contains(data, "<?xpacket") {
		tb.Fatalf("pdf: %s holds no <?xpacket instruction", owner)
	}

	decoder := xml.NewDecoder(strings.NewReader(data))

	var (
		stack      []*xmpElement
		elements   []*xmpElement
		xpacket    bool
		titleValue string
		titleCount int
		partCount  int
	)

	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			tb.Fatalf("pdf: %s is not well-formed XML: %v", owner, err)
		}

		switch t := token.(type) {
		case xml.StartElement:
			el := &xmpElement{name: t.Name, attrs: t.Attr}
			for _, ancestor := range stack {
				el.ancestors = append(el.ancestors, ancestor.name)
			}

			stack = append(stack, el)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write([]byte(t))
			}
		case xml.EndElement:
			if len(stack) == 0 {
				tb.Fatalf("pdf: %s has an end element with no start", owner)
			}

			el := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			elements = append(elements, el)
		case xml.ProcInst:
			if t.Target == "xpacket" {
				xpacket = true
			}
		}
	}

	if !xpacket {
		tb.Fatalf("pdf: %s holds no xpacket processing instruction", owner)
	}

	for _, el := range elements {
		name := el.name.Local

		switch name {
		case "CreateDate", "ModifyDate", "MetadataDate":
			tb.Fatalf("pdf: %s holds the date property /%s, want no date or time", owner, name)
		}

		if el.name.Space == rdfNamespace && name == "li" && len(el.ancestors) >= 2 {
			alt := el.ancestors[len(el.ancestors)-1]
			title := el.ancestors[len(el.ancestors)-2]

			if alt.Space == rdfNamespace && alt.Local == "Alt" && title.Space == dcNamespace && title.Local == "title" {
				if lang, ok := xmpAttr(el, xmlNamespace, "lang"); ok && lang == "x-default" {
					titleCount++
					titleValue = strings.TrimSpace(el.text.String())
				}
			}
		}

		if el.name.Space == pdfuaNamespace && name == "part" {
			partCount++
			if got := strings.TrimSpace(el.text.String()); got != "1" {
				tb.Fatalf("pdf: %s's pdfuaid:part is %q, want 1", owner, got)
			}
		}

		for _, attr := range el.attrs {
			if attr.Name.Local == "CreateDate" || attr.Name.Local == "ModifyDate" || attr.Name.Local == "MetadataDate" {
				tb.Fatalf("pdf: %s holds the date attribute /%s, want no date or time", owner, attr.Name.Local)
			}

			if attr.Name.Local == "xmlns" || attr.Name.Space == "http://www.w3.org/2000/xmlns/" ||
				strings.HasPrefix(attr.Value, "http://") || strings.HasPrefix(attr.Value, "https://") ||
				strings.HasPrefix(attr.Value, "urn:") {
				continue
			}

			if xmpDateLike.MatchString(attr.Value) {
				tb.Fatalf("pdf: %s holds the date-like attribute value %q, want no date or time", owner, attr.Value)
			}
		}

		if xmpDateLike.MatchString(el.text.String()) {
			tb.Fatalf("pdf: %s holds the date-like text %q, want no date or time", owner, strings.TrimSpace(el.text.String()))
		}
	}

	if titleCount != 1 {
		tb.Fatalf("pdf: %s holds %d dc:title x-default rdf:li values, want exactly one", owner, titleCount)
	}

	if titleValue != xmpTitle {
		tb.Fatalf("pdf: %s's dc:title is %q, want %q", owner, titleValue, xmpTitle)
	}

	if partCount != 1 {
		tb.Fatalf("pdf: %s holds %d pdfuaid:part properties, want exactly one", owner, partCount)
	}

	if infoRef, ok := file.trailer.get("Info"); ok && infoRef.kind == pdfValueRef {
		info := file.object(tb, infoRef.ref).dict
		if title, ok := info.get("Title"); ok && title.kind == pdfValueString && title.str != titleValue {
			tb.Fatalf("pdf: the Info dictionary's /Title is %q, want dc:title %q", title.str, titleValue)
		}
	}
}

// TestEmbeddedFontsInEveryPDF checks the embedded subset fonts on every
// committed golden PDF and on freshly rendered single-target and comparison
// reports.
func TestEmbeddedFontsInEveryPDF(t *testing.T) {
	t.Parallel()

	for _, path := range goldenPDFPaths(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the golden: %v", err)
			}

			checkEmbeddedFonts(t, openTestPDF(t, data))
		})
	}

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	t.Run("a freshly written report", func(t *testing.T) {
		t.Parallel()

		checkEmbeddedFonts(t, openTestPDF(t, renderReport(t, estimateAssessment(t, "", true), meta)))
	})

	t.Run("a freshly written comparison", func(t *testing.T) {
		t.Parallel()

		c := assessment.Compare(assessTargets(t, newInventory(t, sourceName, comparisonResources()), threeTargetKeys()))
		checkEmbeddedFonts(t, openTestPDF(t, renderComparison(t, c, meta)))
	})
}

// TestXMPMetadataInEveryPDF checks the catalog's XMP metadata stream on every
// committed golden PDF and on freshly rendered single-target and comparison
// reports.
func TestXMPMetadataInEveryPDF(t *testing.T) {
	t.Parallel()

	for _, path := range goldenPDFPaths(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the golden: %v", err)
			}

			checkMetadata(t, openTestPDF(t, data))
		})
	}

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	t.Run("a freshly written report", func(t *testing.T) {
		t.Parallel()

		checkMetadata(t, openTestPDF(t, renderReport(t, estimateAssessment(t, "", true), meta)))
	})

	t.Run("a freshly written comparison", func(t *testing.T) {
		t.Parallel()

		c := assessment.Compare(assessTargets(t, newInventory(t, sourceName, comparisonResources()), threeTargetKeys()))
		checkMetadata(t, openTestPDF(t, renderComparison(t, c, meta)))
	})
}

// TestCheckEmbeddedFontsRejectsNonEmbeddedFonts pins the embedded-font
// invariant's negative cases: a core-font /Type1 /Helvetica font, a /Widths
// entry that differs from the program's (one of the 216 shown bytes and one of
// the 8 slots no shown byte uses), and a /FontDescriptor without /XHeight or
// with a wrong one. Each row plants the departure in a page file and requires
// checkEmbeddedFonts to name the object.
func TestCheckEmbeddedFontsRejectsNonEmbeddedFonts(t *testing.T) {
	t.Parallel()

	const content = "BT /F1 10 Tf 1 0 0 1 50 700 Tm (Hello) Tj ET\n"
	programs := pdfreport.FontPrograms()
	characters := pdfreport.WinAnsiCharacters()

	unshown := -1
	for idx := range 224 {
		if _, ok := characters[byte(0x20+idx)]; !ok {
			unshown = idx
			break
		}
	}
	if unshown < 0 {
		t.Fatal("every byte 0x20 to 0xFF is shown, want a slot no shown byte uses to pin the whole /Widths array")
	}

	tests := []struct {
		name  string
		build func() []string
		want  []string
	}{
		{
			name: "a core-font /Type1 /Helvetica font",
			build: func() []string {
				objects := pagePDFObjects(content)
				core := testFontObjectBody(programs[0], 9)
				core = strings.Replace(core, "/Subtype /TrueType", "/Subtype /Type1", 1)
				core = strings.Replace(core, "/BaseFont /"+programs[0].BaseFont, "/BaseFont /Helvetica", 1)
				objects[3] = core
				return objects
			},
			want: []string{"object 4", "/Type1"},
		},
		{
			name: "a /Widths entry of a shown byte",
			build: func() []string {
				objects := pagePDFObjects(content)
				widths := programs[0].Widths
				widths['A'-0x20]++
				objects[3] = testFontObjectBodyWithWidths(programs[0], 9, widths)
				return objects
			},
			want: []string{"object 4", "/Widths", "0x41"},
		},
		{
			name: "a /Widths entry of an unshown byte",
			build: func() []string {
				objects := pagePDFObjects(content)
				widths := programs[0].Widths
				widths[unshown]++
				objects[3] = testFontObjectBodyWithWidths(programs[0], 9, widths)
				return objects
			},
			want: []string{"object 4", "/Widths"},
		},
		{
			name: "a FontDescriptor without /XHeight",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[8] = strings.Replace(testFontDescriptorBody(programs[0], 12),
					fmt.Sprintf(" /XHeight %d", programs[0].XHeight), "", 1)
				return objects
			},
			want: []string{"object 9", "/XHeight"},
		},
		{
			name: "a FontDescriptor with a wrong /XHeight",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[8] = strings.Replace(testFontDescriptorBody(programs[0], 12),
					fmt.Sprintf(" /XHeight %d", programs[0].XHeight),
					fmt.Sprintf(" /XHeight %d", programs[0].XHeight+1), 1)
				return objects
			},
			want: []string{"object 9", "/XHeight"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			file := openTestPDF(t, assemblePDF(t, tc.build()))

			failures := recordInvariantFailures(func(tb invariantReporter) { checkEmbeddedFonts(tb, file) })
			if len(failures) == 0 {
				t.Fatalf("checkEmbeddedFonts accepted %s, want it refused", tc.name)
			}

			for _, want := range tc.want {
				if !strings.Contains(failures[0], want) {
					t.Errorf("checkEmbeddedFonts failed with %q, want it to name %q", failures[0], want)
				}
			}
		})
	}
}

// TestCheckMetadataRejectsBadMetadata pins the metadata invariant's negative
// cases: a date property (xmp:CreateDate), pdfuaid:part other than 1, and a
// /Filter on the metadata stream. Each row plants the departure and requires
// checkMetadata to name the metadata stream.
func TestCheckMetadataRejectsBadMetadata(t *testing.T) {
	t.Parallel()

	const content = "BT /F1 10 Tf 1 0 0 1 50 700 Tm (Hello) Tj ET\n"
	withDate := strings.Replace(testMetadataStream, "<pdfuaid:part>1</pdfuaid:part>",
		"<pdfuaid:part>1</pdfuaid:part>\n   <xmp:CreateDate xmlns:xmp=\"http://ns.adobe.com/xap/1.0/\">2026-01-01</xmp:CreateDate>", 1)
	withPartTwo := strings.Replace(testMetadataStream, "<pdfuaid:part>1</pdfuaid:part>", "<pdfuaid:part>2</pdfuaid:part>", 1)

	tests := []struct {
		name  string
		build func() []string
		want  []string
	}{
		{
			name: "a date property",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[14] = testMetadataStreamBodyFor(withDate)
				return objects
			},
			want: []string{"stream 15", "/CreateDate"},
		},
		{
			name: "pdfuaid:part 2",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[14] = testMetadataStreamBodyFor(withPartTwo)
				return objects
			},
			want: []string{"stream 15", "pdfuaid:part", "\"2\""},
		},
		{
			name: "a /Filter on the metadata stream",
			build: func() []string {
				objects := pagePDFObjects(content)
				objects[14] = testStreamBody("/Type /Metadata /Subtype /XML /Filter [/ASCII85Decode]", testMetadataStream)
				return objects
			},
			want: []string{"stream 15", "/Filter"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			file := openTestPDF(t, assemblePDF(t, tc.build()))

			failures := recordInvariantFailures(func(tb invariantReporter) { checkMetadata(tb, file) })
			if len(failures) == 0 {
				t.Fatalf("checkMetadata accepted %s, want it refused", tc.name)
			}

			for _, want := range tc.want {
				if !strings.Contains(failures[0], want) {
					t.Errorf("checkMetadata failed with %q, want it to name %q", failures[0], want)
				}
			}
		})
	}
}

// milestoneTwoContentStreams pins the SHA-256 of every page's content stream in
// every committed golden PDF as milestone 2 wrote it: milestone 3's embedded
// fonts and XMP metadata change the font and metadata objects only, never the
// content streams.
var milestoneTwoContentStreams = map[string][]string{
	"assess-all.pdf.golden": {
		"675ad6ac586d273c711a8a904692067805a02b06ebde95437c8574ec6a94a9ee",
		"1ed6d0cfbf3e9788ab4d6d5afd1b80598398649bc40cc57ffd7ee56250b8258a",
		"001f98a55a7a6191baeab09684132bd7a3a63ab3401c6305d11e56f83fd16ace",
		"4b7cd8ac3bc6d86b0688059820d7e3ee59abb70212fe059497a004824428e42b",
		"a8fb3da3f2285860e4a4ceb76fff81a49a72f81b886035f9194d0019926ef82f",
		"84c49b9a839e5f92335d60a2b01ad331a27312de2230bd273001e9185e7caf54",
		"41b370317ed18aceeee451a4bab0deaacfebd815cbdda191b058d7074ab65248",
		"1847c08e727f0afa7fc036af69a66749ebcb04712f14ba2d193a134b31745ca5",
		"7ae143f203285c18cdd03aec86a990b4b63532fd0dc3aad8f795452a5a40b7b9",
		"1990d37df0477c19fa765ad5726b8d8e1726063e89e32e9758ce4f1dc4b9ecd3",
		"5d044afa9e148a5eb0fe257062ee1237bb45a7be9b821664b8ac30baa049d34f",
		"f665fdfe3a7691c0908d4900368a8e7f6df1fdf78fb98be8227f967158dc4c6b",
		"9f70463786484eb6d4d938afcf9d95fcac3acbe9dd66096570570006f2b3916c",
	},
	"assess-ovhcloud.pdf.golden": {
		"de4a387ad381d602273a1ee8eecdb40a37b9df6689ba65536a5eaa2c74d43d41",
		"0b624d7a76f98cc2404e7b94a47633c37cf315c29197b83d84229897c0355db1",
		"b16617fe40aaf369209ce4b13e9c9ca531630d7a55cc7e9161ae028679db46ba",
		"5c8770a6050b38b7b4923f5f9f7ce49d5105c9b144b3002594cf4970e5851bf1",
		"077770082bb8473c3693b08aa3af8f828a23037d45cadb71ef6c137633000db2",
	},
	"comparison-hostile.golden.pdf": {
		"65ef66d75c94b0f89e50751f09e9c1fc3fb9e84cf278353177edba0bdfa8f0e2",
		"21fb352f85405d110e76cc6946dafa7c4140678effb0d4c4658982d822772705",
		"d619da2c9fc7d14bfdb0a084c0a4e7f1dc1b6947be7e2a0d79f90ad651a05131",
		"d92dbc79409ceb458579d997832863eec458b6aec908a96a64a345824b7e6fad",
		"5d9fbd57ca06101d99e69b20d9819ebfe6bb5eca635a7226ff93baf5fe76884a",
		"1c4569079b51a0fe633291fe0d61af867dcff595bb0919210fb2d23e587cb4a4",
		"cc7acc6379ec19449a43970e34220f379a4874f441287b734bc2511a538c24a4",
		"874a731be70410f974827a02967075680769547cd968fe22fc1254fec3397642",
		"6d079c0dcec2ef722bf42d45de3ba79b4159c4302295fbc7b54a4dc3a06e5531",
		"f7ba2c2ca2f0a05857f9498c2ca142bd579d8ec4be4916ce70fff8f65f66aafa",
		"e39327e9e7e1c8517b1d85e974cff4c56907b05d1dfe13330bf1ad01a5ed70f8",
		"42e26312cf9223eadc84e8be84b0efc9779976e1f62e32f8a0f54f6602be9171",
		"24b3018de6868efe533cc40c2ca807543b2ed31f2e875f7403c6e538c7171709",
		"fc2787f627c461366b09244d5766e9454c768fc9d0ab1ea7c05a91e2da47f3ec",
		"ffce1e9052c5308fd1fe85ee2c951a40e5f1c62c23f3979cc23174ce579161f2",
		"dd98b77988a2a2fb9302e4e6b9762746b59307c223aa8a49ca19c394fe04cb90",
		"d293ebad0ddbbd7593abb77ad9a68837d272ef2200417fe541a0c5e8e5f25cd8",
		"d4a272389f912b0ee0933d4853044cac5d49d8202ff5b1538ab6ba1c46409499",
		"8ca815956935d9f6695728c3642e0af3cf5b7ffb336a6bc745c1b829ae23665a",
		"4b7547bcc8432e1d733f905a2f58e5cda54ea09b2204d9128d8710b810007156",
		"d16dd8376ad9676399edf15ccde0426f4044db562895468333cd1b7a2d74748a",
	},
	"comparison-three.golden.pdf": {
		"21263cc495d8c41d982e3d062dac0e34e55dd679d6e75eed16a7287aa02d9a5a",
		"ee8e590d3e5dc91501226ca4e145530a59fe9c5b4571ced10d577f524835c7aa",
		"ce3c18eb3168bc88b6d53b68caf1010a5caeb88ca6778b895ee19efa5c4290bf",
		"531463aad41f32bfaf7b524e00814b0a467ad6d07ba8f81f3fcfc6a9992dc320",
		"291bc40ed795b209e24234b74114926783e555ce15366c7a5065c841940925bd",
		"259b3c6e3282d0de25db52fb3bfa07c95647e91bfed149f8e18660b9f8d7ac59",
		"61450fd43ea01b366dc2469313c6d8cfb50bfe0ad8587fd46b6a1f790b154e96",
		"9f404489ff86b1f72c5715943e98f31a238433c733c35c769ba4bc590f3b28b2",
	},
	"comparison-two.golden.pdf": {
		"e94fb137a44eeb3be3a09cceabeeaa17d08b6d03d52508e18122582a86ab5792",
		"249c7de6efb8d3051a303e58788a6956f7d93836a6a97188ff325cd875b79326",
		"bb79a2601571417d59f4abc179fce40e52a0712bdd2ae7a1a544a0bc70bca726",
		"b21153505f98922c40e3977b41d846e9742c0f6e5222eaa9841f98ae45a991c2",
		"909bd6322ac60ed21d6c6c64a917dad5e1498fc7f46f0441c870802c4dfac799",
	},
	"report-empty.golden.pdf": {
		"b4c5ebafeec80eac0db69c95a30fe1e573afcc49f841bac4281381b0b7744fdd",
		"aeebd6f4c224d5f865b6f8c8f9d4d4eaacd04a135ed6d90966bb1ef8d65a42e7",
		"fdb3af288fbcdadb01206ae1dbd8ddfb39bd8ba9caf4588ba91d20a3428f987d",
	},
	"report-estimates.golden.pdf": {
		"0ef515fba3d46343afaa556fe70c9adc6235bb530e160a78797967fc116e4ee5",
		"f9942a4f0e2c8eff18be78e5949651e488052f7846d82c8d0363817f2f33fd5a",
		"04e49e9abadc9c57060bace7ea3ba81a56d10effe3f0d6c5dc151eed84504e08",
		"5da9b84a1d248ed048c76392373ca1f195458e57d91e6fd62a5d2c6dfd84c932",
	},
	"report-hostile.golden.pdf": {
		"dc5e535635aecab2e4db8244be83e58b8df7113534ca909c18994134828fe872",
		"e252295e125e784426774f04cfea1c2479832a0d3d7e7e9d3cd05e4af80950e7",
		"f53c05706a430e8970694586224be6525d7b643fac92f15f460c51256477259e",
		"a348ba6472fdc65d7cfab518cbcfeda42d2dd2472220158e854b877aee3dd650",
		"a186eb52293aec834cb4d91bf8eee24a7ab1d4c4bf18c59ce82d2db0e8afaa43",
		"7ec43b3b501a1a0dc3a133aef29eb180f685ae9f76b273bf245250a91b7a2c91",
		"73667a744059811176a9a8bf251faa9ef585a7212d05073e5cb6ad9e6217ecb8",
		"d0b9e8a5204fb98008885e419699e9155f5e9863b014063d35627c873cfa27b2",
		"3e3a245a63c502602f93e815c728210de8d570ff7a8ed7e1e0ec222cf8a6595a",
		"d10d1dca5e45bade274c96ee303385593cfd9494d980682de9461db1a9928f7f",
		"68030e132ff7a4c7fc12ebca8641f9ec904c2be144833ac28bdafed39b7ec40d",
	},
	"report-long.golden.pdf": {
		"2c1d9a7f2adb6a07c4d93e33c1356d9bd1491f3addeaf0674005e988a269735d",
		"832b4f5984e92b1d18292bcf5d6be13d46eb9ce6d0205046d4cf5236c285b872",
		"8b77eff1120eb5eda4b54af8e98288a4f5ff9b463aa61d2e83b0671473d331be",
		"2397008480d6fd5ac320167708cbc9deeed86fae5a7cea4f26fb9d9d651536d5",
		"a0e3bd14d23d6b2ecd5e57de6cf2de69042f0e965e2cb47ce2a7a4967d4b475b",
	},
	"report-no-estimates.golden.pdf": {
		"72cc88de4823d9cd29884ad41c73bb5c5610e44d26b359ad2e38a2715603acd8",
		"29dd41432729fcd59bd78789213c249473030794f9be0d91c39cee10d0f26e67",
		"1728d27e4af62c9c6a62d11f15e352c619c2dbfd9dce1efe5c99b09702e7753d",
	},
	"report-region.golden.pdf": {
		"6bf5ccdf9c2104948c7bc6bb0a259dac7e3af9c40ac3f59d9f23e2fba315d7e7",
		"6a95d722b7f0d485b7c65b0c6857b8409c78d03cde08ef9962c2feaaf4b4e4e8",
		"04e49e9abadc9c57060bace7ea3ba81a56d10effe3f0d6c5dc151eed84504e08",
		"75d091df25ca99d3e354de00339b0c05bb72e3c656d2b46c56ff2b98a18dc295",
	},
	"report-workloads.golden.pdf": {
		"5c522b9f6a2c40808ec36a91ab470d4931f292d64a9ff7f789e0af2d3c02d0a1",
		"1e71125c2c01efdd69b9b4478da92b64d4845fd4c7b9580306d461f01efde086",
		"1728d27e4af62c9c6a62d11f15e352c619c2dbfd9dce1efe5c99b09702e7753d",
	},
}

// TestGeneratedFontFileDeclarations pins the shape of fontdata_generated.go
// (PRD #891 milestone 3): the generator writes only the fontProgram type, the
// three font program constants and the three program variables, with no
// imports and no functions, and every value is a basic literal or a composite
// literal of literals. The only identifiers in values are fontProgram and the
// three constants, so the generated data cannot name code outside itself.
func TestGeneratedFontFileDeclarations(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile("fontdata_generated.go")
	if err != nil {
		t.Fatalf("read fontdata_generated.go: %v", err)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fontdata_generated.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse fontdata_generated.go: %v", err)
	}

	if len(file.Imports) != 0 {
		t.Errorf("fontdata_generated.go imports %d packages, want none: the generated file is data only", len(file.Imports))
	}

	var types, consts, vars []string

	allowedInValues := map[string]bool{
		"fontProgram":            true,
		"arimoRegularFontFile":   true,
		"arimoBoldFontFile":      true,
		"cousineRegularFontFile": true,
	}

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			t.Errorf("%s: fontdata_generated.go declares func %s, want data declarations only", fset.Position(d.Pos()), d.Name.Name)
		case *ast.GenDecl:
			switch d.Tok {
			case token.TYPE:
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						t.Errorf("%s: unexpected type spec %T", fset.Position(spec.Pos()), spec)

						continue
					}

					types = append(types, ts.Name.Name)
				}
			case token.CONST:
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
						t.Errorf("%s: want one name and one value per generated constant", fset.Position(spec.Pos()))

						continue
					}

					consts = append(consts, vs.Names[0].Name)

					if !generatedLiteralExpr(vs.Values[0], nil) {
						t.Errorf("%s: const %s's value is not a basic literal or concatenation of literals", fset.Position(vs.Pos()), vs.Names[0].Name)
					}
				}
			case token.VAR:
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
						t.Errorf("%s: want one name and one value per generated variable", fset.Position(spec.Pos()))

						continue
					}

					vars = append(vars, vs.Names[0].Name)

					if !generatedLiteralExpr(vs.Values[0], allowedInValues) {
						t.Errorf("%s: var %s's value is not a composite literal of literals", fset.Position(vs.Pos()), vs.Names[0].Name)
					}
				}
			default:
				t.Errorf("%s: unexpected declaration kind %s", fset.Position(d.Pos()), d.Tok)
			}
		default:
			t.Errorf("%s: unexpected declaration %T", fset.Position(decl.Pos()), decl)
		}
	}

	checkNames := func(kind string, got, want []string) {
		t.Helper()

		slices.Sort(got)
		slices.Sort(want)

		if !slices.Equal(got, want) {
			t.Errorf("fontdata_generated.go declares %s %v, want exactly %v", kind, got, want)
		}
	}

	checkNames("types", types, []string{"fontProgram"})
	checkNames("consts", consts, []string{"arimoRegularFontFile", "arimoBoldFontFile", "cousineRegularFontFile"})
	checkNames("vars", vars, []string{"arimoRegularProgram", "arimoBoldProgram", "cousineRegularProgram"})
}

// generatedLiteralExpr reports whether expr is a basic literal or a composite
// literal of literals, allowing only the identifiers listed in allowed (and
// int for a fixed-size array type).
func generatedLiteralExpr(expr ast.Expr, allowed map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		return true
	case *ast.Ident:
		return allowed[e.Name]
	case *ast.ParenExpr:
		return generatedLiteralExpr(e.X, allowed)
	case *ast.UnaryExpr:
		return (e.Op == token.SUB || e.Op == token.ADD) && generatedLiteralExpr(e.X, allowed)
	case *ast.BinaryExpr:
		return e.Op == token.ADD && generatedLiteralExpr(e.X, allowed) && generatedLiteralExpr(e.Y, allowed)
	case *ast.CompositeLit:
		if !generatedLiteralType(e.Type, allowed) {
			return false
		}

		for _, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				switch kv.Key.(type) {
				case *ast.Ident, *ast.BasicLit:
				default:
					return false
				}

				if !generatedLiteralExpr(kv.Value, allowed) {
					return false
				}

				continue
			}

			if !generatedLiteralExpr(elt, allowed) {
				return false
			}
		}

		return true
	default:
		return false
	}
}

// generatedLiteralType reports whether expr is a composite literal's type: an
// allowed identifier (fontProgram) or a fixed-size array of int ([4]int).
func generatedLiteralType(expr ast.Expr, allowed map[string]bool) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return allowed[t.Name]
	case *ast.ArrayType:
		lit, ok := t.Len.(*ast.BasicLit)
		if !ok || lit.Kind != token.INT {
			return false
		}

		elt, ok := t.Elt.(*ast.Ident)

		return ok && elt.Name == "int"
	default:
		return false
	}
}

// pdfFontPin is one input of make pdf-fonts, as dev/pdf-fonts/pins.sh and the
// generated file's header record it.
type pdfFontPin struct {
	name   string
	sha256 string
}

// pdfFontPins is what dev/pdf-fonts/pins.sh pins: the fonttools version and
// wheel checksum, the source fonts, the licences and every input in header
// order.
type pdfFontPins struct {
	fonttoolsVersion string
	fonttoolsSHA256  string
	licences         []pdfFontPin
	inputs           []pdfFontPin
}

// TestGeneratedFontFileMatchesPins pins the generated header against
// dev/pdf-fonts/pins.sh (PRD #891 milestone 3): the code-generated line, the
// fonttools version, and every input's name and SHA-256 in pins.sh order (the
// three source fonts, the two licences and the wheel), followed by the blank
// line and package clause. Each committed font licence must also have the
// SHA-256 its input line names. A mismatch names make pdf-fonts, which
// regenerates the file and the licences.
func TestGeneratedFontFileMatchesPins(t *testing.T) {
	t.Parallel()

	pins := readPDFFontPins(t, filepath.Join("..", "..", "..", "..", "dev", "pdf-fonts", "pins.sh"))

	src, err := os.ReadFile("fontdata_generated.go")
	if err != nil {
		t.Fatalf("read fontdata_generated.go: %v", err)
	}

	want := []string{
		"// Code generated by dev/pdf-fonts.sh (make pdf-fonts); DO NOT EDIT.",
		"//",
		"// fonttools " + pins.fonttoolsVersion,
	}

	for _, input := range pins.inputs {
		want = append(want, "// input "+input.name+" "+input.sha256)
	}

	want = append(want, "", "package pdfreport")

	lines := strings.Split(string(src), "\n")
	if len(lines) < len(want) {
		t.Fatalf("fontdata_generated.go has %d lines, want at least %d for its header: regenerate it with make pdf-fonts", len(lines), len(want))
	}

	for i, line := range want {
		if lines[i] != line {
			t.Errorf("fontdata_generated.go line %d is %q, want %q from dev/pdf-fonts/pins.sh: regenerate it with make pdf-fonts",
				i+1, lines[i], line)
		}
	}

	commitLicencesAgainstPins(t, pins)
}

// readPDFFontPins parses dev/pdf-fonts/pins.sh: fonttools_version,
// fonttools_sha256, pin_fonts=() and pin_licences=(), failing the test when any
// of them is missing or malformed, so a pins.sh change cannot silently empty
// the comparison.
func readPDFFontPins(t *testing.T, path string) pdfFontPins {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	var pins pdfFontPins

	version := regexp.MustCompile(`(?m)^fonttools_version="([^"]+)"$`).FindStringSubmatch(string(data))
	if version == nil {
		t.Fatalf("%s holds no fonttools_version=\"...\" line", path)
	}

	pins.fonttoolsVersion = version[1]

	sum := regexp.MustCompile(`(?m)^fonttools_sha256="([0-9a-f]{64})"$`).FindStringSubmatch(string(data))
	if sum == nil {
		t.Fatalf("%s holds no fonttools_sha256=\"<64 hex>\" line", path)
	}

	pins.fonttoolsSHA256 = sum[1]

	parseArray := func(variable string) []pdfFontPin {
		t.Helper()

		var (
			entries []pdfFontPin
			inside  bool
			seen    bool
		)

		for _, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)

			if trimmed == variable+"=(" {
				inside, seen = true, true

				continue
			}

			if !inside {
				continue
			}

			if trimmed == ")" {
				inside = false

				continue
			}

			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}

			if !strings.HasPrefix(trimmed, `"`) || !strings.HasSuffix(trimmed, `"`) {
				t.Fatalf("%s: %s holds %q, want a quoted entry", path, variable, trimmed)
			}

			fields := strings.Fields(strings.Trim(trimmed, `"`))
			if len(fields) != 3 || len(fields[2]) != 64 || strings.Trim(fields[2], "0123456789abcdef") != "" {
				t.Fatalf("%s: %s holds %q, want a name, a URL and a 64-character lowercase hex SHA-256", path, variable, trimmed)
			}

			entries = append(entries, pdfFontPin{name: fields[0], sha256: fields[2]})
		}

		if !seen || inside || len(entries) == 0 {
			t.Fatalf("%s: %s=( is missing, empty or unterminated", path, variable)
		}

		return entries
	}

	pins.inputs = append(pins.inputs, parseArray("pin_fonts")...)
	pins.licences = parseArray("pin_licences")
	pins.inputs = append(pins.inputs, pins.licences...)
	pins.inputs = append(pins.inputs, pdfFontPin{
		name:   "fonttools-" + pins.fonttoolsVersion + "-py3-none-any.whl",
		sha256: pins.fonttoolsSHA256,
	})

	return pins
}

// commitLicencesAgainstPins holds each committed fonts/*-OFL.txt to its pins.sh
// input line, and each licence pin to a committed file, so a stale licence or
// a licence left behind fails and names make pdf-fonts.
func commitLicencesAgainstPins(t *testing.T, pins pdfFontPins) {
	t.Helper()

	committed, err := filepath.Glob(filepath.Join("fonts", "*-OFL.txt"))
	if err != nil || len(committed) == 0 {
		t.Fatalf("glob fonts/*-OFL.txt = %v, %v: the committed font licences are missing; run make pdf-fonts", committed, err)
	}

	byName := make(map[string]string, len(pins.licences))
	for _, pin := range pins.licences {
		byName[pin.name] = pin.sha256
	}

	seen := make(map[string]bool, len(committed))
	for _, path := range committed {
		name := filepath.Base(path)
		seen[name] = true

		want, ok := byName[name]
		if !ok {
			t.Errorf("%s is committed but dev/pdf-fonts/pins.sh pins no licence named %s: run make pdf-fonts or update pins.sh", path, name)

			continue
		}

		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}

		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s has SHA-256 %s, want %s from dev/pdf-fonts/pins.sh's input line: run make pdf-fonts", path, got, want)
		}
	}

	for _, pin := range pins.licences {
		if !seen[pin.name] {
			t.Errorf("dev/pdf-fonts/pins.sh pins %s but fonts/%s is not committed: run make pdf-fonts", pin.name, pin.name)
		}
	}
}

// TestContentStreamsMatchMilestoneTwo pins that milestone 3 changes only the
// font and metadata objects: every golden PDF's content streams keep the bytes
// milestone 2 wrote.
func TestContentStreamsMatchMilestoneTwo(t *testing.T) {
	t.Parallel()

	for _, path := range goldenPDFPaths(t) {
		name := filepath.Base(path)

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want, ok := milestoneTwoContentStreams[name]
			if !ok {
				t.Fatalf("no milestone 2 content stream hash is pinned for the golden %s", name)
			}

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the golden: %v", err)
			}

			file := openTestPDF(t, data)

			got := make([]string, 0, len(file.pages))
			for _, page := range file.pages {
				sum := sha256.Sum256(file.object(t, page.content).stream)
				got = append(got, hex.EncodeToString(sum[:]))
			}

			if !slices.Equal(got, want) {
				t.Errorf("%s's content streams changed from milestone 2:\n got  %v\n want %v", name, got, want)
			}
		})
	}
}

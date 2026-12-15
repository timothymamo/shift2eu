"""Subset the PDF report's three fonts and write them as a generated Go file.

dev/pdf-fonts.sh runs this script, and only it: inside the pinned Python image, with no network, a read-only
root file system and the pinned fonttools wheel on sys.path as a library (PRD #891 milestone 3, decision 3).
Run it through make pdf-fonts, never by hand: the script trusts that its inputs were checked by SHA-256.

Usage: python3 -I generate.py <fonttools wheel> <input dir> <fonttools version> <name>=<sha256>... > <Go file>

It writes the Go file to standard output, so the container needs no writable mount, and one summary line
per font to standard error. The fonttools wheel's code runs here, inside the isolated container only.

The fonttools version and the <name>=<sha256> pairs are the pins of dev/pdf-fonts/pins.sh, which
dev/pdf-fonts.sh passes in: every source font, every licence and the wheel, in that order. The script
checks the SHA-256 of each file it reads (the fonts and the wheel) against its pair, and writes the version
and every pair into the Go file's header comment, one line each, so a test can hold the generated file to
pins.sh and a version bump with a stale checksum or a stale file fails:

    // fonttools <version>
    // input <name> <sha256>

The input directory holds Arimo-Regular.ttf, Arimo-Bold.ttf and Cousine-Regular.ttf, the pinned upstream
files. For each font the script:

- keeps exactly the 216 characters the PDF writer shows (pdfreport's shownByte: printable ASCII, the 27
  characters WinAnsiEncoding puts at 0x80 to 0x9F, and U+00A1 to U+00FF without U+00AD) and .notdef with
  its outline, so 217 glyphs; composite glyphs are decomposed into plain outlines, so no component glyph
  outside those 217 stays in the font;
- keeps the cmap's Unicode subtables and the post table's glyph names, so WinAnsiEncoding with standard
  glyph names maps every code to Unicode;
- keeps only the tables a PDF FontFile2 uses: cmap, glyf, head, hhea, hmtx, loca, maxp, name, OS/2 and post.
  It drops the hinting (fpgm, prep, cvt and every glyph's instructions): PDF viewers rasterise at any scale
  with anti-aliasing, the hinting only tunes small sizes on screens, and it is a large part of the file.
  It drops the OpenType layout tables (GDEF, GPOS, GSUB), kern and gasp: a PDF positions every glyph
  itself, so a viewer never applies them;
- keeps the names of name IDs 0 to 6, 13 and 14 (copyright, family, style, unique ID, full name, version,
  PostScript name, licence and licence URL): the SIL OFL 1.1 asks the copyright and licence to travel
  with the font, and the fonts have no Reserved Font Name, so the subset keeps its name;
- fixes head.created and head.modified to the source's head.created, so the output never depends on
  when it was made.

The output is byte-reproducible: the inputs, fonttools and the Python image (and with it zlib) are
pinned, glyph order is the source's, and nothing reads the clock or the environment. Each font program is
deflated (zlib, level 9) and ASCII85-encoded with the "~>" end marker, so the Go file and the PDF stay
printable ASCII and no Go deflate output reaches the PDF's bytes.
"""

import base64
import hashlib
import io
import math
import os
import re
import sys
import zlib

USAGE = "usage: generate.py <fonttools wheel> <input dir> <fonttools version> <name>=<sha256>..."

if len(sys.argv) < 5:
    sys.exit(USAGE)

WHEEL, INPUT_DIR, FONTTOOLS_VERSION = sys.argv[1], sys.argv[2], sys.argv[3]

# The header lines are Go comments a test parses: each value is held to a plain form first.
if not re.fullmatch(r"[0-9]+(\.[0-9]+){1,3}", FONTTOOLS_VERSION):
    sys.exit(f"generate.py: the fonttools version {FONTTOOLS_VERSION!r} is not a plain dotted version")


def parse_pins(args):
    """The <name>=<sha256> pairs, in order; a file name and a lowercase hex SHA-256 each."""
    pins = []
    for arg in args:
        m = re.fullmatch(r"([A-Za-z0-9][A-Za-z0-9._-]{0,127})=([0-9a-f]{64})", arg)
        if m is None:
            sys.exit(f"generate.py: the pin {arg!r} is not <file name>=<lowercase hex SHA-256>")
        pins.append((m.group(1), m.group(2)))
    names = [name for name, _ in pins]
    if len(set(names)) != len(names):
        sys.exit("generate.py: a pin names one file twice")
    return pins


PINS = parse_pins(sys.argv[4:])


def check_pinned(path):
    """Exit unless the file at path has the SHA-256 its pin names."""
    want = dict(PINS).get(os.path.basename(path))
    if want is None:
        sys.exit(f"generate.py: {os.path.basename(path)} has no pin")
    with open(path, "rb") as f:
        got = hashlib.sha256(f.read()).hexdigest()
    if got != want:
        sys.exit(f"generate.py: {path}: SHA-256 {got} does not match the pinned {want}")


if os.path.basename(WHEEL) != f"fonttools-{FONTTOOLS_VERSION}-py3-none-any.whl":
    sys.exit(f"generate.py: the wheel {os.path.basename(WHEEL)} is not fonttools {FONTTOOLS_VERSION}'s")
check_pinned(WHEEL)

# The pinned wheel is pure Python (py3-none-any), so zipimport loads fontTools straight from it.
sys.path.insert(0, WHEEL)

from fontTools import subset  # noqa: E402
from fontTools.pens.recordingPen import DecomposingRecordingPen  # noqa: E402
from fontTools.pens.ttGlyphPen import TTGlyphPen  # noqa: E402
from fontTools.ttLib import TTFont  # noqa: E402

# The fonts, in pdfreport's resource order: the Go identifier prefix, the source file, and whether the
# font is fixed pitch.
FONTS = [
    ("arimoRegular", "Arimo-Regular.ttf", False),
    ("arimoBold", "Arimo-Bold.ttf", False),
    ("cousineRegular", "Cousine-Regular.ttf", True),
]

KEPT_TABLES = ["cmap", "glyf", "head", "hhea", "hmtx", "loca", "maxp", "name", "OS/2", "post"]
KEPT_NAME_IDS = [0, 1, 2, 3, 4, 5, 6, 13, 14]

# The ASCII85 text's line length in the Go file and the PDF stream.
LINE = 64


def shown_bytes():
    """The WinAnsiEncoding bytes pdfreport's shownByte keeps, with their characters, in byte order."""
    out = []
    for b in range(0x20, 0x100):
        if b == 0x7F or b == 0xA0 or b == 0xAD:
            continue
        try:
            ch = bytes([b]).decode("cp1252")
        except UnicodeDecodeError:
            continue  # 0x81, 0x8D, 0x8F, 0x90 and 0x9D: no character
        out.append((b, ch))
    if len(out) != 216:
        sys.exit(f"generate.py: {len(out)} shown characters, want 216")
    return out


SHOWN = shown_bytes()


def to_1000(v, upem):
    """v in font units as thousandths of the font size, rounded half up."""
    return math.floor(v * 1000 / upem + 0.5)


def subset_font(path):
    check_pinned(path)
    font = TTFont(path, recalcBBoxes=True, recalcTimestamp=False)
    created = font["head"].created

    options = subset.Options()
    options.hinting = False
    options.notdef_glyph = True
    options.notdef_outline = True
    options.glyph_names = True
    options.legacy_cmap = False
    options.symbol_cmap = False
    options.layout_features = []
    options.name_IDs = KEPT_NAME_IDS
    options.name_legacy = False
    options.name_languages = [0x409]
    options.drop_tables = sorted(set(options.drop_tables) | {"GDEF", "GPOS", "GSUB", "kern", "gasp", "DSIG"})
    options.recalc_timestamp = False
    options.prune_unicode_ranges = True

    sub = subset.Subsetter(options=options)
    sub.populate(unicodes=[ord(ch) for _, ch in SHOWN])
    sub.subset(font)

    decompose(font)

    # A second pass keeps exactly .notdef and the shown characters' glyphs: the decomposed composites no
    # longer reference their components.
    cmap = font.getBestCmap()
    keep = {".notdef"} | {cmap[ord(ch)] for _, ch in SHOWN}
    second = subset.Subsetter(options=options)
    second.populate(glyphs=sorted(keep))
    second.subset(font)

    for tag in list(font.keys()):
        if tag != "GlyphOrder" and tag not in KEPT_TABLES:
            del font[tag]
    missing = [t for t in KEPT_TABLES if t not in font]
    if missing:
        sys.exit(f"generate.py: {path}: the subset has no {missing}")

    font["head"].created = created
    font["head"].modified = created

    buf = io.BytesIO()
    font.save(buf, reorderTables=True)
    raw = buf.getvalue()

    # Read the saved bytes back, so every value below describes the font program the PDF embeds.
    check = TTFont(io.BytesIO(raw))
    order = check.getGlyphOrder()
    if len(order) != 217 or order[0] != ".notdef":
        sys.exit(f"generate.py: {path}: {len(order)} glyphs, want 217 with .notdef first")
    glyf = check["glyf"]
    for name in order:
        if glyf[name].isComposite():
            sys.exit(f"generate.py: {path}: glyph {name} is still composite")
    cmap = check.getBestCmap()
    for _, ch in SHOWN:
        if ord(ch) not in cmap:
            sys.exit(f"generate.py: {path}: U+{ord(ch):04X} is not in the subset's cmap")
    if check["post"].formatType != 2.0:
        sys.exit(f"generate.py: {path}: post format {check['post'].formatType}, want 2 (glyph names)")
    return raw, check


def decompose(font):
    """Replace every composite glyph of the glyf table by its outline."""
    glyf = font["glyf"]
    glyph_set = font.getGlyphSet()
    for name in font.getGlyphOrder():
        if not glyf[name].isComposite():
            continue
        rec = DecomposingRecordingPen(glyph_set)
        glyph_set[name].draw(rec)
        pen = TTGlyphPen(None)
        rec.replay(pen)
        glyf[name] = pen.glyph()
        glyf[name].recalcBounds(glyf)


def metrics(font, fixed):
    head, hhea, os2, post = font["head"], font["hhea"], font["OS/2"], font["post"]
    upem = head.unitsPerEm
    # FontBBox encloses every glyph: its minimums rounded down, its maximums up.
    bbox = [
        math.floor(head.xMin * 1000 / upem),
        math.floor(head.yMin * 1000 / upem),
        math.ceil(head.xMax * 1000 / upem),
        math.ceil(head.yMax * 1000 / upem),
    ]
    # Flags (ISO 32000-1, 9.8.2): Nonsymbolic (bit 6, 32), and FixedPitch (bit 1, 1) for Cousine.
    flags = 32 | (1 if fixed else 0)
    if bool(post.isFixedPitch) != fixed:
        sys.exit(f"generate.py: post.isFixedPitch is {post.isFixedPitch}, want {fixed}")
    # The font has no StemV; the usual estimate from the weight class (as FPDF's makefont): 50 plus the
    # square of the weight over 65.
    stem_v = 50 + int((os2.usWeightClass / 65) ** 2)
    cmap = font.getBestCmap()
    hmtx = font["hmtx"]
    widths = []
    shown = dict(SHOWN)
    for b in range(0x20, 0x100):
        ch = shown.get(b)
        widths.append(0 if ch is None else to_1000(hmtx[cmap[ord(ch)]][0], upem))
    return {
        "bbox": bbox,
        "ascent": to_1000(hhea.ascent, upem),
        "descent": to_1000(hhea.descent, upem),
        "capHeight": to_1000(os2.sCapHeight, upem),
        "xHeight": to_1000(os2.sxHeight, upem),
        "italicAngle": post.italicAngle,
        "stemV": stem_v,
        "flags": flags,
        "widths": widths,
    }


def subset_tag(raw):
    """Six upper-case letters from the raw subset's SHA-256 (ISO 32000-1, 9.6.4)."""
    digest = hashlib.sha256(raw).digest()
    return "".join(chr(ord("A") + digest[i] % 26) for i in range(6))


def postscript_name(font):
    name = font["name"].getName(6, 3, 1, 0x409)
    if name is None:
        sys.exit("generate.py: the subset has no PostScript name (name ID 6)")
    text = name.toUnicode()
    # The name goes into Go comments and string literals and into a PDF name (/BaseFont, /FontName): only
    # letters, digits and hyphens, at most 63 characters (a PostScript name's limit), are let through.
    if not re.fullmatch(r"[A-Za-z0-9-]{1,63}", text):
        sys.exit(f"generate.py: the PostScript name {text!r} is not 1 to 63 ASCII letters, digits or hyphens")
    return text


def ascii85(raw):
    text = base64.a85encode(zlib.compress(raw, 9)).decode("ascii") + "~>"
    return [text[i : i + LINE] for i in range(0, len(text), LINE)]


def go_string(s):
    """s as a Go string literal. A percent sign is written \\x25, the same byte: ASCII85 text holds runs such
    as "%g" or "%5f", and pdfreport's TestNoFloatingPoint reads any such run in a literal as a format verb."""
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"').replace("%", "\\x25") + '"'


def go_font(prefix, raw, font, fixed):
    m = metrics(font, fixed)
    lines = ascii85(raw)
    encoded = sum(len(line) for line in lines) + len(lines) - 1  # the newlines between the lines
    tag = subset_tag(raw)
    psname = postscript_name(font)
    if m["italicAngle"] != 0:
        sys.exit(f"generate.py: {psname}: italic angle {m['italicAngle']}, want 0")
    out = []
    out.append(f"// {prefix}FontFile is {psname}'s subset, deflated and ASCII85-encoded with its end marker:")
    out.append(f"// {encoded} bytes, the stream data of a /FontFile2 with /Filter [/ASCII85Decode /FlateDecode].")
    out.append(f"const {prefix}FontFile = \"\" +")
    for i, line in enumerate(lines):
        # Every line but the last ends in a newline inside the string, so the stream's lines stay short.
        if i < len(lines) - 1:
            out.append("\t" + go_string(line)[:-1] + '\\n" +')
        else:
            out.append("\t" + go_string(line))
    out.append("")
    out.append(f"// {prefix}Program is {psname}'s subset as the PDF embeds it.")
    out.append(f"var {prefix}Program = fontProgram{{")
    out.append(f"\tbaseFont:    {go_string(tag + '+' + psname)},")
    out.append(f"\ttag:         {go_string(tag)},")
    out.append(f"\tfontFile:    {prefix}FontFile,")
    out.append(f"\tlength1:     {len(raw)},")
    out.append(f"\tsha256:      {go_string(hashlib.sha256(raw).hexdigest())},")
    out.append(f"\tfontBBox:    [4]int{{{', '.join(str(v) for v in m['bbox'])}}},")
    out.append(f"\tascent:      {m['ascent']},")
    out.append(f"\tdescent:     {m['descent']},")
    out.append(f"\tcapHeight:   {m['capHeight']},")
    out.append(f"\txHeight:     {m['xHeight']},")
    out.append(f"\titalicAngle: {int(m['italicAngle'])},")
    out.append(f"\tstemV:       {m['stemV']},")
    out.append(f"\tflags:       {m['flags']},")
    out.append("\twidths: [224]int{")
    for row in range(0, 224, 16):
        out.append("\t\t" + ", ".join(str(w) for w in m["widths"][row : row + 16]) + ",")
    out.append("\t},")
    out.append("}")
    summary = f"{psname}: tag {tag}, {len(raw)} bytes raw, {encoded} bytes ASCII85, tables {' '.join(sorted(font.keys()))}"
    return "\n".join(out), summary


CODE_GENERATED = "// Code generated by dev/pdf-fonts.sh (make pdf-fonts); DO NOT EDIT."


def pins_comment():
    """The header's pin lines: the fonttools version, then every input's name and SHA-256 in pin order."""
    lines = ["//", f"// fonttools {FONTTOOLS_VERSION}"]
    lines += [f"// input {name} {sha}" for name, sha in PINS]
    return "\n".join(lines)


HEADER = """
package pdfreport

// fontProgram is one embedded subset font (PRD #891 milestone 3): the font
// program, already deflated and ASCII85-encoded, and what its /FontDescriptor
// and /Widths need, in thousandths of the font size. dev/pdf-fonts/generate.py
// writes the values from the pinned source fonts; the licences are under fonts/.
type fontProgram struct {
	// baseFont is the /BaseFont and /FontName: the subset tag, a plus sign and
	// the font's PostScript name.
	baseFont string
	// tag is the six-letter subset tag, from the raw subset's SHA-256.
	tag string
	// fontFile is the /FontFile2 stream's data, ending in the ~> marker.
	fontFile string
	// length1 is the raw (decoded) font program's length, the stream's /Length1.
	length1 int
	// sha256 is the raw font program's SHA-256, lowercase hex.
	sha256 string
	// fontBBox is the /FontBBox: llx, lly, urx, ury.
	fontBBox [4]int
	// ascent, descent, capHeight, xHeight, italicAngle and stemV are the
	// /FontDescriptor values of the same names.
	ascent, descent, capHeight, xHeight, italicAngle, stemV int
	// flags is the /FontDescriptor's /Flags: Nonsymbolic, and FixedPitch for
	// a monospaced font.
	flags int
	// widths are the advance widths of the bytes 0x20 to 0xFF from the font's
	// hmtx table, rounded half up; 0 for a byte the writer never shows.
	widths [224]int
}
"""


def main():
    parts = [CODE_GENERATED + "\n" + pins_comment() + "\n" + HEADER]
    summaries = []
    for prefix, file_name, fixed in FONTS:
        raw, font = subset_font(os.path.join(INPUT_DIR, file_name))
        text, summary = go_font(prefix, raw, font, fixed)
        parts.append(text + "\n")
        summaries.append(summary)
    go = "\n".join(parts)
    if any(not (c == "\n" or c == "\t" or 0x20 <= ord(c) <= 0x7E) for c in go):
        sys.exit("generate.py: the Go file is not printable ASCII")
    sys.stdout.write(go)
    sys.stdout.flush()
    for summary in summaries:
        print("pdf-fonts: " + summary, file=sys.stderr)


main()

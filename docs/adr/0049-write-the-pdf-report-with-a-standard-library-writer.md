# 0049. Write the PDF report with a standard-library writer, embedded subset fonts and visible escapes

- Status: Accepted. Records PRD #584 milestone 1. The answers to compression and tagged PDF (below) were
  interim, for milestones 1 and 2; *amended 2026-12-03 (PRD #584 milestone 3)*, they are final: no
  compression, and no tagged PDF, filed as issue #831 (*Final answers*, below).
  *Amended 2026-11-28 (PRD #584 milestone 1b):* the content streams gain colour and path operators for
  the PDF's styling and the contact banner (*Drawing: the operator set*, below).
  *Amended 2026-11-29 (PRD #584 milestone 1b, maintainer's review):* the comparison PDF is laid out
  section by section per target, the contact banner follows *Resource details*, and *How this report is
  worked out* starts a new page (*The file*, *Layout*, below).
  *Amended 2026-12-03 (PRD #584 milestone 3, the maintainer's polish round):* the boxes group their
  resources by issue, *Resource details* starts a new page and lists only the partial and none
  resources, each comparison target starts a new page, blocks and boxes that fit a page are not split,
  and the contact banner stands at the foot of the page after each Cost estimate, each Resource details
  and About this report, superseding the PRD's decision 17 (*Layout*, below).
  *Amended 2026-12-14 (PRD #891 milestone 2):* the PDF is tagged: a structure tree, marked content and
  artifacts, with `BDC`, `BMC` and `EMC` added to the operator set, the structure tree root and the
  structure elements to the object types, and the tagging keys to the catalog and the pages (*Drawing:
  the operator set*, *No active content*, *The tagged PDF*, *Final answers*, below). Tagged PDF, "not
  done" in milestone 3's final answers, is done.
  *Amended 2026-12-15 (PRD #891 milestone 3):* the PDF embeds three subset fonts, Arimo, Arimo Bold and
  Cousine, in place of the core fonts, and an XMP metadata stream, and conforms to PDF/UA-1: the
  prohibition of embedded fonts no longer holds, within the limits *Embedded fonts and PDF/UA-1* records
  (below). The title's "the core fonts" became "embedded subset fonts".
- Date: 2026-11-26

## Context

PRD #584 ([prds/done/584-pdf-report.md](../../prds/done/584-pdf-report.md)) gives the assessment a document people
can keep, attach to a ticket or hand to a manager or an auditor. Today there are three reporters:
Markdown, for people but shown as source text in most tools; the versioned JSON report
([ADR 0018](0018-version-the-json-report-format-for-the-cli-and-the-api.md)), for scripts; and the
site's HTML fragment ([ADR 0035](0035-run-the-assessment-in-the-browser-as-a-webassembly-driving-adapter.md)),
which lives only in the page. The browser's print dialog is no answer: its output depends on the browser,
the platform and the user's settings, carries a date and a URL in its margins, and cannot be written by
the CLI, so nobody could reproduce it.

Milestone 1 adds `internal/adapter/report/pdfreport` and `shift2eu assess --format pdf`. Milestone 2
makes the PDF the site's one download, byte-identical to the CLI's. The forces:

- **Hostile text.** Every value in a report comes from the inventory or a catalog and is untrusted. In a
  PDF, a value that ends its string could add operators or objects, actions, scripts or links.
- **Reproducibility.** Golden files pin reports byte for byte, the site's bundle is reproducible
  ([ADR 0036](0036-hold-the-site-to-three-trust-layers-and-test-them-in-a-headless-browser.md)), and the
  site's download must equal the CLI's on every release target, `js/wasm` included.
- **The size budget.** The WebAssembly module must stay within 3 MiB gzip-compressed and 11 MiB decoded
  ([ADR 0043](0043-check-the-live-site-against-the-release-and-hold-the-edge-to-a-size-budget.md)); it
  uses 2.39 MiB and 8.51 MiB today.
- **Layering.** An adapter may not import `internal/version`, yet the PDF must name the build that
  wrote it. The reporter ports and `analysis.ReportMeta` serve four reporters.
- **CLAUDE.md rule 6** prefers the standard library, and the composition roots' allow lists admit no
  third-party package.

The maintainer decided the PRD's twelve questions as recommended on 2026-11-25.

## Decision

`pdfreport` writes the assessment, or the comparison of several targets, as a PDF with a small
deterministic writer of its own, built on the standard library alone. The PDF is for people, like the
Markdown report, and is not a versioned format. It uses the three core fonts with WinAnsiEncoding,
embeds no font, writes every character those fonts cannot show as a visible escape, holds no varying
metadata and no active content, and is printable ASCII plus line feeds. *Amended 2026-12-15 (PRD #891
milestone 3):* it embeds three subset fonts metric-compatible with the core fonts, still with
WinAnsiEncoding and the same characters, in place of the core fonts (*Embedded fonts and PDF/UA-1*).

### The format: for people, not versioned

ADR 0018 versions the JSON report because scripts parse it. Nobody parses a PDF as a contract, so it
carries no `schemaVersion`: a layout change is not a breaking change, and the golden files pin the
layout byte for byte. `--schema-version` with `--format pdf` is a usage error (exit 2), as with
Markdown. What the PDF carries is the producing build's version line (below). The `%PDF-1.7` header
names the file format's version, not the report's.

The PDF holds what the Markdown report holds, in its order and words, plus three sections: *Resource
details* (every candidate offering with its fit and missing capabilities, and each resource's blockers,
required changes and estimate breakdown), *How this report is worked out*, and *About this report*. The
content is the PRD's (*The PDF*); this ADR records the format and the writer.

### The writer: standard library only

The writer emits the objects, the cross-reference table, the trailer and the content streams itself.
It is held by the existing `reporters-stay-offline` depguard rule, whose allow list grows only by the
standard packages it needs, each with a reason; no I/O package, no `math` and no third-party package.

The file it writes:

- **`%PDF-1.7`** (ISO 32000-1, the freely available ISO standard), using only features every reader has
  supported since PDF 1.3, so the header is a label, not a dependency. Not PDF 2.0, which deprecates the
  non-embedded core fonts this design relied on until PRD #891 milestone 3.
- **A4 portrait** (595 × 842 pt) only. The audience is EU-based, and the layout is tested for one size.
- **No title page.** Page 1 starts with the title block and the summary. *About this report* closes the
  document.
- **A header and a footer on every page**: "shift2eu migration assessment" and the target or "comparison
  of N targets"; "Page N of M" and the version line.
- **Layout**: the title block, the body (Summary to Cost estimate), *Resource details*, the contact
  banner, *How this report is worked out* on a new page, and *About this report*. A comparison names
  every target in its title and header facts, then holds one section per target with that target's
  single-target sections one heading level lower, as the site's comparison does, and the banner, How and
  About once after the last target; it has no combined section (no table with a column per target, no
  blockers on every target), though the Markdown and JSON comparisons keep theirs. *Amended 2026-11-29
  (PRD #584 milestone 1b, maintainer's review, decisions 12 to 17):* before, a comparison opened with a
  *Comparison* section of combined tables, the summary had a total tile, and the banner stood after Cost
  estimate (in a comparison, after the *Comparison* section). *Amended 2026-12-03 (PRD #584 milestone
  3):* the banner now follows each Cost estimate, each Resource details and About this report, at the
  foot of its page, and each comparison target starts a new page (*Layout after the polish round*).
- **Tables** that repeat their header row on a new page, keep a row on one page unless it is taller than
  a page (then split at a line), and never end a page with a section heading.
- **Cross-reference entries of exactly 20 bytes**, each ending in a space and a line feed, the one
  two-byte end of line ISO 32000-1 (7.5.4) allows within the file's byte set.
- **Uncompressed content streams** (final since milestone 3, below).

The exact operator set and the layout's margins and spacing are the writer's; its tests pin the operator
table it uses, and no graphics state dictionary, XObject or inline image is in it.

### Drawing: the operator set

*Amended 2026-11-28 (PRD #584 milestone 1b).* Milestone 1 drew black text and black hairline rules
with `q Q G w re S BT ET Tf Tm Tj`. The maintainer found the PDF very plain and asked for the site's
look (PRD #584, *Decided by the maintainer (2026-11-28)*, and *The PDF*, *Look*): its colours, fit
badges with icons, summary tiles, boxes, workload cards and the contact banner. The content streams
now use exactly these sixteen operators, and no other; the writer and the test-only reader's operator
table are this set, operand shape for operand shape:

| Operator | What it does | Operands |
|---|---|---|
| `q`, `Q` | Save and restore the graphics state, around the page's drawing | none |
| `w` | Line width | one decimal |
| `RG` | Stroking colour, RGB (DeviceRGB) | three decimals, 0 to 1 |
| `rg` | Non-stroking (fill and text) colour, RGB (DeviceRGB) | three decimals, 0 to 1 |
| `re` | Rectangle path: fills, rules (zero height, stroked), outlines | four integers (whole points) |
| `m`, `l` | Move to, line to: the icons' paths | two decimals each |
| `h` | Close the current subpath: the half-disc's polygon and the triangle | none |
| `f` | Fill the path (non-zero winding) | none |
| `S` | Stroke the path | none |
| `BT`, `ET` | Begin and end the text object | none |
| `Tf` | Select a font | a constant font resource name (`/F1` to `/F3`), an integer size |
| `Tm` | Set the text matrix (`1 0 0 1 x y`) | six integers |
| `Tj` | Show a literal string | a literal string |
| `BDC` | Begin a marked-content sequence with a property list (PRD #891 milestone 2) | a constant structure type name and `<< /MCID n >>`, or `/Artifact` and `<< /Type /Pagination >>` |
| `BMC` | Begin a marked-content sequence (PRD #891 milestone 2) | the name `/Artifact` |
| `EMC` | End the marked-content sequence (PRD #891 milestone 2) | none |

*Amended 2026-12-14 (PRD #891 milestone 2):* the set grows from sixteen to nineteen operators with the
three marked-content operators of the tagged PDF (*The tagged PDF*, below). They draw nothing and reach
no resource: each names a constant structure type or `/Artifact`, and its property list is a constant
dictionary holding at most an integer MCID. The tests' operator table is these nineteen.

`G`, milestone 1's grey stroking operator, is gone: `RG` replaces it. Not used, and not in the table:
`B` and `b` (a rectangle is filled and its rule drawn as separate paths), curves (`c`, `v`, `y`: the
half-disc is a polygon), clipping (`W`, `n`), line cap, join and dash (`J`, `j`, `d`), other colour
spaces and operators (`g`, `k`, `K`, `cs`, `CS`, `sc`, `scn`), shading (`sh`), `gs`, `Do`, inline images
(`BI`, `ID`, `EI`) and the other text operators (`TJ`, `'`, `"`, `Td`, `TL`, `T*`).

**Numbers.** An integer is ASCII digits only. A decimal is ASCII digits, a `.` and exactly three
digits, written from an integer count of thousandths (`n / 1000`, `.`, `n % 1000` with three digits).
Neither has a sign or an exponent; every coordinate lies on the page. Layout arithmetic stays integer,
in thousandths of a point, as before; `re`, `Tm` and `Tf` keep whole points, and the icons' paths and
line widths use the decimal form so that an icon a few points tall keeps its shape.

**Colours.** Every colour is one of the site's light-theme tokens in `site/style.css`, as the PRD's
palette lists them. Each component is computed at write time from the token's 0 to 255 byte by integer
division, `(byte × 1000 + 127) / 255`, the nearest thousandth, and written as a decimal (`#0b2a66` is
`0.043 0.165 0.400`). No floating-point value is computed, so the bytes stay the same on every release
target, and the no-floating-point test is unchanged.

**Icons are vector paths of these operators:** a check mark (stroked polyline) for direct, a
half-filled 16-sided disc for partial, a cross (two stroked lines) for none, as the site's `✓`, `◐` and
`✕`, and a filled warning triangle for the blockers box. The polygon's vertices are a constant integer
table. No icon is a font glyph or an image. Every fit badge keeps its word beside its colour and icon,
so colour is never the only signal and the PDF reads the same in greyscale.

**Still forbidden.** No image XObject, no `/XObject` resource, no `Do`, no shading or pattern, no
`/ExtGState`, no colour space resource: each page's `/Resources` holds only `/Font`. No font beyond the
three core fonts, and no embedded font (*amended 2026-12-15, PRD #891 milestone 3:* no font beyond the
three embedded subset fonts that replace them, *Embedded fonts and PDF/UA-1*). The banner is plain text on a filled box, with no link: none of
`/Annots`, `/Link`, `/URI`, `/Launch`, `/JavaScript`, `/JS`, `/OpenAction`, `/AA`, `/AcroForm`,
`/EmbeddedFile`, `/RichMedia` or `/XFA`, and every other name forbidden below stays forbidden; the tests'
banned names gain `/Link`, `/XObject`, `/ExtGState`, `/Pattern`, `/Shading` and `/ColorSpace`. Determinism and
integer layout arithmetic, the escaper, WinAnsiEncoding, the string escaping and the printable-ASCII
file are unchanged, and every value stays in Courier.

### Fonts and characters: core fonts, WinAnsiEncoding, visible escapes

Text uses three of the 14 standard (core) fonts, which every PDF reader has, so the file embeds none:
**Helvetica** for the report's own words, **Helvetica-Bold** for headings and table header cells, and
**Courier** for every value from the inventory or a catalog, as the Markdown report's code spans set
values apart. Each font is a standard Type 1 font with `/Encoding /WinAnsiEncoding` (ISO 32000-1,
Annex D.2). The writer carries the three fonts' character widths as integer tables to wrap text.

The fonts show exactly WinAnsiEncoding's characters: printable ASCII, the 27 characters it assigns in
0x80 to 0x9F, and the Latin-1 Supplement from U+00A1 to U+00FF except U+00AD. U+00A0 and U+00AD are left
out on purpose, since one looks blank and the other invisible. The report's own words use only this
set. Every value goes through `pdfreport`'s own escaper, which keeps every rune of the set and writes
every other rune as a visible escape in the style of Go's `strconv`, lowercase hex: `\u` and four digits
up to U+FFFF, `\U` and eight above it, `\x` and two digits per byte of invalid UTF-8, and `\\` for a
backslash, so an escape is never confused with a value that spells one. It never drops a rune, never
replaces one, adds no quotes, uses no short escape such as `\n`, and never truncates (the domain caps a
value's length, `text.Validate`). A wrap point never falls inside an escape, unless the escape is wider
than its whole column. *How this report is worked out* tells the reader what the escapes mean.

**No embedded font**, so no non-Latin glyph. A font that covers the scripts an inventory may hold would
cost far more than the module's decoded headroom of about 2.5 MiB (ADR 0043), and a subsetting font
writer is far more code than the rest of the writer. An escape keeps every character visible and
distinct, which is what a reader checking a report needs.

*Amended 2026-12-15 (PRD #891 milestone 3):* the three fonts are now Arimo, Arimo Bold and Cousine,
embedded as subsets of exactly these characters (*Embedded fonts and PDF/UA-1*). Everything else in this
section holds: WinAnsiEncoding, the character set, the escaper and its escapes, and no non-Latin glyph.

### Hostile text never becomes PDF syntax

- Every value is written only inside a PDF literal string, in a text-showing operator of a content
  stream: never as a name, a number, a dictionary key or value, a comment, a stream length or an object.
- Inside the string, `(`, `)` and `\` are escaped as `\(`, `\)` and `\\`, and every byte outside 0x20 to
  0x7E as a three-digit octal escape (`\ddd`): only the WinAnsi bytes of the characters the fonts show
  remain, since every other character is already an escape.
- Every name the writer emits is a constant of its own and holds no `#`, so no name can spell another
  with `#xx`.

**The file is printable ASCII plus line feeds:** every byte is 0x0A or in 0x20 to 0x7E. There is no
binary comment line and no compressed stream (*amended 2026-12-15:* except the three font programs,
deflated offline and ASCII85-encoded, so still printable ASCII, *Embedded fonts and PDF/UA-1*). Writing the PDF to a terminal cannot send an escape
sequence, so `--format pdf` writes to standard output or `--output` exactly as the other formats do,
with no terminal check, and the golden files diff as text.

### No active content

No link annotation, URI or launch action, JavaScript, open action, additional action, form, embedded
file, rich media or XFA: none of `/Annots`, `/URI`, `/Launch`, `/JavaScript`, `/JS`, `/OpenAction`,
`/AA`, `/AcroForm`, `/EmbeddedFile`, `/RichMedia` or `/XFA` appears, and no reference to an outside
resource. Object types are limited to catalog, pages, page, font, content stream and info, and since PRD
#891 milestone 2 the structure tree root and the structure elements (*The tagged PDF*), and since its
milestone 3 the font descriptor, the font program stream (`/FontFile2`) and the metadata stream
(*Embedded fonts and PDF/UA-1*). The catalog
snapshots' source URLs are shown as text. Some viewers make URL-shaped text clickable on their own; only
a click follows it. *Amended 2026-11-28 (PRD #584 milestone 1b):* the same holds for the contact
banner's address, `info@shift2eu.com`, which is plain text on a gold box, never a link.

### Reproducible: no timestamp, no varying metadata, integer arithmetic

The bytes depend only on the assessment, the report metadata and the version line: never the clock, the
environment or map iteration.

- **Metadata:** an `/Info` dictionary with one constant `/Title`, "shift2eu migration assessment", so
  viewers show a title and not a blob name. No `/Producer`, `/Author`, `/Creator`, `/CreationDate` or
  `/ModDate`, and no trailer `/ID`, which ISO 32000-1 requires only for encrypted files. *Amended
  2026-12-15 (PRD #891 milestone 3):* the catalog's `/Metadata` stream is one constant XMP packet with the
  same title and the PDF/UA identification, and no date.
- **Integer layout arithmetic:** positions and widths are integers in thousandths of a point. No
  floating-point result can then differ between amd64, arm64 (which may fuse a multiply and an add) and
  `js/wasm`. A test fails if a non-test file of `pdfreport` imports `math`, uses a floating-point type
  or literal, `strconv.FormatFloat` or `ParseFloat`, or a floating-point format verb.

### The version line, by the constructor

`pdfreport.New(versionLine string)` takes the line `shift2eu version` prints
(`internal/version.String()`), which the PDF shows in every page footer and in *About this report*.
The composition roots, `cmd/shift2eu` now and `cmd/shift2eu-web/internal/wire` in milestone 2, pass
`version.String()`; both already import `internal/version`. The reporter ports and
`analysis.ReportMeta` do not change.
*Amended 2026-11-28 (PRD #584 milestone 2):* `wire` does not import `internal/version`, and its strict
allow list does not name it, so it passes `web.Version()`, which `internal/web` returns as
`version.String()`: the same line, so the site's PDF names the build the CLI's does. The release stamps
the module with the release's version, commit and date (ADR 0035's amendment of 2026-11-28), so a
released module's footer equals the released CLI's.

### A layout panic is an error (milestone 2)

*Amended 2026-11-28 (PRD #584 milestone 2, decided by the maintainer 2026-11-28, 10):* the layout panics
on a state it never expects, such as `decimal` given a negative number. `pdfreport`'s public render entry
recovers such a panic and returns it as an error, before any byte is written, so the CLI's
`--format pdf` fails with that error and the site's download reports a failed run, instead of either
crashing. A unit test pins that a layout that would write a negative number returns the error.

### The contents' answers

- **No readiness score.** shift2eu has none (PRD #2 left it open; PRDs #89, #190 and #297 keep it out of
  scope). *How this report is worked out* explains fits, blockers, required changes and estimates, and
  says in one sentence that there is no readiness score. A score is a domain decision for its own PRD.
- ***About this report* at the end**, with the version line also in every page footer, so a printed page
  always names its build. It lists the version line, every catalog snapshot's source URL, retrieval
  date and default region, the options the report reflects, and the inventory file name and source.
- **The inventory's file name stays**, in the title block and *About this report*, as in the Markdown
  report: it ties the report to its input. The user chose the name, and milestone 2's privacy page says
  the PDF names it.
- **Independent validation:** the tests' own reader parses only the writer's subset, so milestone 1's PR
  records a manual check of the bundled examples' PDFs, single and comparison, in Chromium's and
  Firefox's built-in viewers, macOS Preview and Adobe Acrobat Reader. A pinned `qpdf --check` in CI is
  a follow-up, filed only if the maintainer wants it.

### Final answers (milestone 3)

*Amended 2026-12-03 (PRD #584 milestone 3):* milestones 1 and 2 held interim answers to compression and
tagged PDF; the maintainer decided both finally in milestone 3.

- **Compression: none, final (decided by the maintainer).** Measured on 2026-12-03 with the milestone-3
  layout: a 500-resource inventory (the AWS example's resources repeated) against Scaleway gives a PDF of
  1,608,785 bytes uncompressed and about 80 KB through `gzip -9` (a stand-in for FlateDecode streams,
  which would compress about as well); the largest golden, `comparison-hostile`, is 144,145 bytes,
  and the large inventory's, `report-long`, 59,566 (7,166 gzipped). `compress/zlib` would make a large report some twenty times smaller, but:
  - the file would no longer be printable ASCII, so the goldens would no longer diff as text and the
    printable-ASCII invariant would weaken to "every byte outside a compressed stream";
  - the bytes would depend on the Go release's deflate output, so a toolchain bump could churn every
    golden and the reproducibility argument would rest on the toolchain;
  - the module would link `compress/flate`, which it does not today.

  A report of several hundred resources stays a download of a megabyte or two, made and saved locally,
  which no budget limits; the costs above outweigh that.

  *Amended 2026-12-15 (PRD #891 milestone 3):* still none for the content streams and every other
  object. The three embedded font programs are the one exception, and none of the costs above applies to
  them: they are deflated and ASCII85-encoded once, offline, by `make pdf-fonts`, and committed as a
  generated constant the writer copies, so the file stays printable ASCII, no Go release's deflate output
  reaches the bytes, and the module links no compressor (*Embedded fonts and PDF/UA-1*).
- **Tagged PDF: not done; filed as issue #831.** A structure tree (PDF/UA) is substantial work for a
  standard-library writer. The page's HTML report stays the accessible view, under PRD #297's
  accessibility criteria. *Amended 2026-12-14:* **done in PRD #891 milestone 2** (*The tagged PDF*,
  below), which supersedes issue #831; PRD #891 milestone 3 makes the PDF conform to PDF/UA-1. Compression
  stays as decided above.
- **PDF/UA-1: done.** *Amended 2026-12-15 (PRD #891 milestone 3):* the PDF embeds its fonts and carries
  the PDF/UA identification, and veraPDF's PDF/UA-1 profile reports no failure on any golden PDF
  (`make test-pdfua`, an empty expected-failure list, ADR 0058). *Embedded fonts and PDF/UA-1*, below.

### Layout after the polish round (milestone 3)

*Amended 2026-12-03 (PRD #584 milestone 3, the maintainer's feedback and decisions D1 to D4):* all
PDF-only; the Markdown, JSON and HTML reports are unchanged.

- The blockers box, the required-changes box and a workload card's blockers group their resources by
  issue: a heading line per issue ("not classified:", "no offering:", "not offered:", ...) in a fixed
  order, then one bullet per resource in ID order. The PDF's words therefore differ from the Markdown
  report's here alone (D3): its boxes group by issue where Markdown lists per resource, and its
  required-changes bullet reads "<resource>: <capabilities> by <offering>" where Markdown keeps "(not
  offered by <offering>)".
- *Resource details* starts a new page and lists only the resources of a partial or a none fit, after
  the line "N direct resources are not listed: they move as they are".
- In a comparison, each target after the first starts a new page.
- The contact banner follows each Cost estimate, each Resource details (per target) and About this
  report, at the foot of the page its section ends on, never split and with no page break forced before
  it; when the rest of the page is too short, it stands at the foot of the next page, and the next
  section starts on the page after (D1). This supersedes the PRD's decision 17, which placed it once per
  PDF after Resource details.
- A Resource details block or a box that fits a whole page but not the rest of the current one starts
  on the next page; a longer one splits as before, a Resource details block with its ID band drawn again
  at the top of each page it continues on (D4).

None of this adds an operator, a font or an object type: the trust argument and the invariants are
unchanged.

### The tagged PDF (PRD #891 milestone 2)

*Amended 2026-12-14 (PRD #891 milestone 2,
[prds/done/891-tagged-pdf.md](../../prds/done/891-tagged-pdf.md)):* the PDF is a tagged PDF (ISO 32000-1, 14.8).
Its look, layout, words and sections do not change: every golden draws the same runs and shapes at the
same positions, in the same fonts and colours, as before.

- **Catalog and pages.** The catalog adds `/MarkInfo << /Marked true >>`, `/Lang (en-GB)` (the report's
  own words are British English; values get no language of their own), `/StructTreeRoot` and
  `/ViewerPreferences << /DisplayDocTitle true >>`. Every page adds `/StructParents`, its index from 0,
  and `/Tabs /S`.
- **Object types.** Two new types follow the pages: the structure tree root (`/Type /StructTreeRoot`,
  with `/K`, an inline `/ParentTree << /Nums [...] >>` and `/ParentTreeNextKey`) and one structure
  element per element (`/Type /StructElem` with `/S`, `/P`, `/Pg` where it holds content, `/K`, and for a
  header cell `/A << /O /Table /Scope /Column >>`). The ParentTree is one flat number tree keyed by page,
  each entry the elements of the page's MCIDs in order; a structure element's content on another page
  than its `/Pg` is a marked-content reference (`/Type /MCR`). The writer numbers the root after the
  last content stream and the elements after it in reading order, so the bytes stay deterministic; the
  lookups it keeps are never ranged over.
- **Structure.** Standard types only, so no role map: one `Document` holds headings `H1` to `H3` (from
  the layout's levels: `title`, `section`, a box's heading, a Resource details ID), paragraphs `P`
  (`body`, `paragraph`, the title band, and the contact banner's eyebrow, heading, text and address),
  lists `L` > `LI` > `Lbl` + `LBody` (`item` and the boxes' bullets, and the summary's tile row, one item
  per tile: its label, then its figure and caption) and tables `Table` > `TR` > `TH` / `TD` (`drawTable`;
  the header row's cells are `TH` with `/Scope /Column`), and inline `Span` for the separate pieces below.
  The types and the scope are a fixed set in the writer (`structRole`, `structScope`), never a string, so
  no text of the report can become a PDF name. No figure: every icon, badge shape, box and rule
  is decoration beside a word (*Drawing: the operator set*), so no alt text is needed.
- **Marked content.** Consecutive runs of one element are one `/<type> << /MCID n >> BDC ... EMC`
  sequence, a page's MCIDs numbered from 0 in content order. Every shape is inside the page's one
  `/Artifact BMC ... EMC` sequence. The page header and footer, a heading drawn again on a continued page
  (`continuedHeading`) and a table's header row drawn again on a continued page are pagination artifacts,
  `/Artifact << /Type /Pagination >> BDC ... EMC`: each heading and header row is in the structure once.
  An element the layout draws no text into, such as an empty table cell, gets an empty sequence, so no
  element is empty and every row has as many cells as the header row. Sequences never nest. The shapes'
  `/Artifact BMC ... EMC` lies inside the page's `q ... Q` block, before the text object; every other
  sequence lies inside the page's one text object.
- **Separate pieces.** Two pieces drawn apart inside one element are never joined in its text: each is a
  `Span` of its own under the element, so a reader does not read "7of 8 resources" or "3 Direct0
  Partial". A summary tile's `LBody` holds its figure and its caption as two `Span` children, figure
  first (the estimate's tile too); a workload's `Fit:` line is a `P` holding its own words "Fit: " and
  then one `Span` per fit badge. A `Span` comes after all of its parent's own text: the writer lists an
  element's own marked-content sequences before its child elements, so tree order is content order
  only under that rule (an ordered list of kids would lift it, and no caller needs one; the tree-text
  invariant below catches a break). Nothing drawn changes, and no `/ActualText` is added. The goldens'
  structure trees show no other such case: a badge alone in a cell or a label is the element's whole
  text, and wrapped lines keep their spaces.
- **How the layout carries it.** The layout builds the elements as it draws, and every text run points
  to its element: `moveTail` and `moveFrom` move runs to a new page with their structure, and
  `measure`'s document (behind `keepWhole` and the boxes' measuring) builds a tree of its own that
  nothing writes. A table's cells are drawn cell after cell, not line by line across the cells, so a
  cell's text is read whole and the tree's text in tree order is the content's; a row split over pages
  is one row per page. The drawn positions do not change.
- **Invariants.** The tests' reader reads the three operators, the structure objects and the tagging
  keys; the invariants hold on every golden, the fuzz inputs and the audit's hostile corpus: every text
  run in exactly one sequence, every shape in an artifact, every MCID in exactly one element and listed
  in its page's ParentTree entry, headings from `H1` with no skipped level, tables and lists shaped as
  above, and the tree's text in tree order equal to the non-artifact text in content order. A structure
  golden per golden PDF (`testdata/*.structure.golden`) pins the tree as text. The banned names, the
  printable-ASCII file, determinism across release targets and the CLI/site parity are unchanged.
- **veraPDF (ADR 0058).** The expected-failure list shrinks from seven rules to two: 7.1-8 (the catalog
  has no `/Metadata` stream, which carries the PDF/UA identification; with no stream veraPDF reports
  no clause 5 rule) and 7.21.4.1-1 (no embedded font). Milestone 3 adds both.
- **Measured on 2026-12-14** with `TestWebModuleStaysWithinTheSizeBudget`: the module grows from
  7,101,423 to 7,164,934 bytes (+63,511), its script from 9,468,596 to 9,553,280 bytes decoded (+84,684;
  82.1% to 82.8% of the 11 MiB budget) and from 2,652,637 to 2,676,668 bytes gzip-compressed (+24,031;
  84.3% to 85.1% of the 3 MiB budget). Repeated runs on one commit print the same figures. From commit
  to commit the gzip-compressed figure moves for two reasons. The build stamps the commit into the
  module, which alone moves it by a few bytes on a commit that changes no production source: built
  without the stamp, 473965bc and c003555d give byte-identical modules. Comment lines that shift
  production source lines move it more, as the module's line table records those lines: built without
  the stamp, f9d47189 is about 600 bytes more gzip-compressed than c003555d, its parent. That is
  somewhat above the PRD's estimate (+5 to 15 KB gzip, +20 to 40 KB decoded) and within both budgets.
  The goldens grow 1.6 to 2.5 times, the structure elements and their cross-reference lines most of
  it:

  | Golden | Before (bytes) | After (bytes) |
  |---|---|---|
  | `comparison-hostile` | 144,145 | 228,493 |
  | `comparison-three` | 44,410 | 98,833 |
  | `comparison-two` | 23,678 | 47,747 |
  | `report-empty` | 13,440 | 25,345 |
  | `report-estimates` | 25,803 | 53,686 |
  | `report-hostile` | 75,302 | 119,571 |
  | `report-long` | 59,566 | 147,273 |
  | `report-no-estimates` | 19,037 | 38,930 |
  | `report-region` | 25,775 | 53,658 |
  | `report-workloads` | 18,052 | 37,326 |
  | e2e `assess-all` | 93,231 | 205,219 |
  | e2e `assess-ovhcloud` | 33,911 | 71,313 |

### Embedded fonts and PDF/UA-1 (PRD #891 milestone 3)

*Amended 2026-12-15 (PRD #891 milestone 3,
[prds/done/891-tagged-pdf.md](../../prds/done/891-tagged-pdf.md)):* the PDF conforms to PDF/UA-1
(ISO 14289-1). Its content streams are byte-identical to milestone 2's for every golden: only the font
objects, the new objects below and the object numbers and offsets differ.

**Why the prohibition no longer holds.** This ADR forbade an embedded font (*Fonts and characters*,
*Still forbidden*) for three reasons: a font with wide coverage costs megabytes, a subsetting font
writer is far more code than the writer, and compression would bring a Go release's deflate output into
the bytes. PDF/UA-1 requires every font to be embedded (7.21.4.1), so a file using the core fonts cannot
conform. The fonts are embedded so that none of the three reasons applies:

- The subsets hold only WinAnsiEncoding's 216 characters plus `.notdef`, about 17 KB each, not a font
  with wide coverage.
- The writer subsets nothing. `make pdf-fonts` (`dev/pdf-fonts.sh`) makes the subsets once, offline, with
  a pinned fonttools in a pinned Python image with no network, from the source fonts, their licences and
  the fonttools wheel pinned by URL and SHA-256 (`dev/pdf-fonts/pins.sh`). It deflates and
  ASCII85-encodes each program and commits it in a generated Go constant,
  `pdfreport/fontdata_generated.go` (66,559 bytes), whose header names the fonttools version and every
  input's SHA-256, pinned by a test. The writer copies the constant into the stream.
- No compressor runs at write time, so no Go release's deflate output reaches the bytes and
  determinism holds on every release target. The file stays printable ASCII: the ASCII85 data is. The
  module links no new package, and a constant, not `//go:embed`, keeps `reporters-stay-offline`
  unchanged.

**The fonts.** Arimo Regular (`/F1`), Arimo Bold (`/F2`) and Cousine Regular (`/F3`), in the roles
Helvetica, Helvetica-Bold and Courier had, under the SIL Open Font License 1.1 with no reserved font
name, so a subset may keep the name. Each is `/Subtype /TrueType` with `/Encoding /WinAnsiEncoding`,
`/FirstChar 32`, `/LastChar 255`, `/Widths` and a `/FontDescriptor`, its `/BaseFont` the family name
behind a six-letter subset tag (`GUTDMB+Arimo-Regular`). The licences' texts are in
`internal/adapter/report/pdfreport/fonts/`, beside the generated constant, and travel with every
redistribution: the release archives at those paths, the site's bundle at its root as `Arimo-OFL.txt`
and `Cousine-OFL.txt` (the deploy program admits only fixed root names).

**The widths.** PRD #891's decision 3 asked that every WinAnsiEncoding advance width of the chosen family
equal the writer's Helvetica tables, with Liberation and TeX Gyre as fallbacks. The check failed for
every candidate, each on a few characters: Arimo on 6, Liberation Sans on 5, TeX Gyre Heros on 3 (the
monospace fonts all match Courier's 600). Arimo and Cousine were kept, pending the maintainer's
confirmation, although Heros mismatches on fewer characters: they give all three fonts one licence, the
SIL OFL 1.1 with no reserved font name, so no subset is renamed, and they are TrueType programs embedded
as `/FontFile2` with `/Length1`, as the PRD planned. TeX Gyre Heros and Cursor are CFF programs
(`/FontFile3`) under the GUST Font License, whose derived-work conditions would apply to the subsets.
Heros and Cursor are a matched pair under that one licence, so taking both would mix nothing; only
taking Heros beside Cousine would have mixed families and licences. What decides is the licence (GUST's
derived-work conditions against the OFL with no reserved font name) and the format (CFF `/FontFile3`
against TrueType `/FontFile2` with `/Length1`, as planned). Liberation Sans fails on 5 characters and
its reserved font name would force a rename. The writer's sans tables now take Arimo's widths from
the embedded programs, the same table each `/Widths` holds. They differ from Helvetica's only on `ƒ`, `¯`, `±`, `µ`, `·` and `÷` (0x83,
0xAF, 0xB1, 0xB5, 0xB7, 0xF7), none of which any golden shows, so no line break or position moved.

**What limits it.**

- WinAnsiEncoding's 216 characters only. Every other character stays a visible escape (*Fonts and
  characters*); no font with wider coverage, no `/ActualText`.
- No other embedded file: three font programs, nothing else, and every banned name stays banned.
- The fonts change only through `make pdf-fonts` from pinned inputs; a Renovate PR that bumps a
  pin regenerates the constant before it merges (its notes say so), and the header test fails until it
  does.
- **New object types:** the font descriptor (`/Type /FontDescriptor`: `/FontName`, `/Flags`,
  `/FontBBox`, `/ItalicAngle`, `/Ascent`, `/Descent`, `/CapHeight`, `/XHeight`, `/StemV` and
  `/FontFile2`), the font program stream (`/FontFile2`, with `/Length1`) and the metadata stream
  (`/Type /Metadata /Subtype /XML`), referenced by the catalog's `/Metadata`.
- **One filter:** `/Filter [/ASCII85Decode /FlateDecode]`, on the three font program streams only. Every
  other stream, the content streams and the metadata included, stays unfiltered.
- **The XMP stream** is one constant, uncompressed, printable-ASCII packet: `dc:title`, "shift2eu
  migration assessment" as in `/Info`, and `pdfuaid:part` 1, with no date, producer or ID.

**veraPDF (ADR 0058).** With the fonts and the metadata, the expected-failure list is empty: veraPDF's
PDF/UA-1 profile reports no failure on any of the twelve golden PDFs.

**The words.** The report's *How this report is worked out* still says, of values, that "the PDF's core
fonts cannot show" some characters. The PRD keeps the report's words and its content streams
byte-identical, so that wording is left as it is; it stays true of the characters, which are the same.

**Measured on 2026-12-15** with `TestWebModuleStaysWithinTheSizeBudget`, on main's 3b8747b9 (milestone 2
merged) and on this milestone's 8799fb25: the module grows from 7,164,935 to 7,227,649 bytes (+62,714),
its script from 9,553,280 to 9,636,900 bytes decoded (+83,620; 82.8% to 83.6% of the 11 MiB budget) and
from 2,675,950 to 2,729,648 bytes gzip-compressed (+53,698; 85.1% to 86.8% of the 3 MiB budget). The
baseline is milestone 2's code re-measured at its merge commit, not the 7,164,934 and 2,676,668 bytes
*The tagged PDF* recorded on milestone 2's branch: the build stamps the commit, so the same code
measures slightly differently on another commit (see that paragraph). The growth is within the PRD's
estimate (+50 to 75 KB gzip, +80 to 120 KB decoded) and both budgets. Every PDF grows by about 55.4 KB, of which the three font programs are 50,648 bytes and the
widths, descriptors and metadata the rest:

| Golden | Before (bytes) | After (bytes) |
|---|---|---|
| `comparison-hostile` | 228,493 | 283,854 |
| `comparison-three` | 98,833 | 154,234 |
| `comparison-two` | 47,747 | 103,115 |
| `report-empty` | 25,345 | 80,697 |
| `report-estimates` | 53,686 | 109,126 |
| `report-hostile` | 119,571 | 174,933 |
| `report-long` | 147,273 | 202,968 |
| `report-no-estimates` | 38,930 | 94,338 |
| `report-region` | 53,658 | 109,098 |
| `report-workloads` | 37,326 | 92,730 |
| e2e `assess-all` | 205,219 | 260,655 |
| e2e `assess-ovhcloud` | 71,313 | 126,745 |

## Alternatives considered

- **The browser's print dialog or a print stylesheet.** Output varies by browser, platform and settings,
  carries a date and a URL, and the CLI cannot write it: nobody can reproduce it, and the site would
  offer a document the "check what you run" promise does not cover.
- **A third-party PDF library** (such as a Go PDF generator). It would bring its own fonts, metadata
  defaults (producer, dates, IDs), floating-point layout and features (links, images, compression) that
  this design must keep out, and each would have to be proved absent, release after release. The
  composition roots' allow lists admit no third-party package, and rule 6 prefers the standard library.
  The subset needed here (text, rules, tables, page breaks) is small.
- **An embedded font with wide script coverage.** Shows non-Latin text as itself, but costs megabytes
  against a 2.5 MiB decoded headroom, or a font subsetter. Escapes keep every character visible.
- **Replacing unshowable characters with `?`.** Two different values would look the same; an escape
  keeps them distinct.
- **A versioned PDF (`schemaVersion`).** Nobody parses it; a version would turn every layout change into
  a breaking change with no reader to protect.
- **The version line in `analysis.ReportMeta`.** Touches every reporter and the application layer for
  one reporter's need.
- **US Letter, a title page, PDF 1.4 or 2.0, no `/Info`.** One tested size suits an EU audience; a title
  page makes a short assessment longer; 1.4 would read equally well but 1.7 has the ISO reference, and
  2.0 deprecates the core fonts; with no `/Info`, viewers show a blob name.
- **Floating-point layout.** The same expression can round differently on arm64 than on amd64 or
  `js/wasm`, which would break byte-identity across release targets.

## Consequences

- The CLI gains `--format pdf`, and milestone 2 can offer the site's one PDF download, byte-identical to
  the CLI's, without a font, a compression package or a third-party package in the module.
- The writer, its width tables, its escaper and its layout are ours to maintain. Its tests carry the
  weight: golden files (hostile ones included), a test-only reader that checks the cross-reference
  offsets, stream lengths and trailer, the structural invariants (only literal strings and the writer's
  fixed operator table in content streams, only its object types, only printable ASCII), a fuzz test
  that holds them, and the no-floating-point test.
- Non-Latin text shows as escapes such as `Ж`, which a reader must decode; *How this report is
  worked out* explains them.
- The PDF names the inventory's file name, which a user who passes the PDF on may want to rename first.
- The PDF is not accessible to screen readers: it is not tagged (issue #831, milestone 3's final
  answer); the page's HTML report is the accessible view. *Amended 2026-12-14 (PRD #891 milestone 2):*
  the PDF is tagged, so the HTML report is no longer the only accessible view: a screen reader reads the
  PDF's headings, paragraphs, lists and tables in reading order and skips its page furniture. It does not
  yet conform to PDF/UA-1, which needs the embedded fonts and the XMP identification of milestone 3. The
  writer keeps the structure model and the three marked-content operators to maintain, and the goldens
  are about twice the size. *Amended 2026-12-15 (PRD #891 milestone 3):* the PDF conforms to PDF/UA-1,
  which `make test-pdfua` checks on every pull request. The project now maintains the font generator and
  its pins, and every PDF is about 55 KB larger.
- *Amended 2026-11-28 (PRD #584 milestone 1b):* the operator table the tests pin grows from eleven
  operators to the sixteen above, each a fixed operand shape; every new one draws paths or sets a
  DeviceRGB colour, and none reaches a resource, so the trust argument is unchanged. The goldens grow by
  the drawing, and the PR states their sizes before and after. The WebAssembly module does not link
  `pdfreport` before milestone 2, so its size does not change in 1b.
- Milestone 1 updates CLAUDE.md, `docs/architecture.md`, the CLI guide, depguard and its pin, and
  `test/architecture`. Milestone 2 amends ADRs 0018, 0035, 0036, 0040 and 0043, and ADR 0015 for the
  commit stamp. Milestone 3 amends this ADR's interim answers (*Final answers*) and records its layout
  changes.

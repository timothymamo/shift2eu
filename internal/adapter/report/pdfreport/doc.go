// Package pdfreport renders an assessment, or a comparison of several targets'
// assessments, as a PDF for people to keep and pass on (PRD #584, ADR 0049). It
// implements the analysis.Reporter and analysis.ComparisonReporter ports, with
// a small deterministic PDF writer of its own built on the standard library.
//
// # The file
//
// The file is PDF 1.7 (ISO 32000-1), A4 portrait (595 × 842 points), and every
// byte of it is a line feed or printable ASCII. It holds a catalog, a flat page
// tree, three font objects, an /Info dictionary whose one entry is the constant
// /Title "shift2eu migration assessment", the fonts' three /FontDescriptor
// objects and three /FontFile2 streams, the catalog's /Metadata stream, one
// page object and one uncompressed content stream per page, the structure tree
// root and one structure element object per element of the report's structure
// (# Structure), then the cross-reference table, whose entries are exactly 20
// bytes and end in a space and a line feed, and the trailer with /Size, /Root
// and /Info only. It holds no date, no /ID, no /Producer, no link, action,
// JavaScript, form or embedded file, and every name in it is a constant of the
// writer with no '#'.
//
// Text uses three fonts with /WinAnsiEncoding, each embedded as a TrueType
// subset of exactly the 216 characters the escaper keeps (PRD #891 milestone
// 3, fontdata_generated.go, made by make pdf-fonts; their SIL OFL 1.1 licences
// are under fonts/): Arimo Regular (/F1) for the report's own words, Arimo
// Bold (/F2) for headings, table header cells, badge words, tile figures and
// the banner's eyebrow, heading and address, and Cousine Regular (/F3) for
// every value from the inventory, a catalog, the report metadata or the version
// line. Arimo and Cousine are metric-compatible with Helvetica, Helvetica-Bold
// and Courier. Each font program is the generated constant, already deflated
// and ASCII85-encoded, copied verbatim into a /FontFile2 stream with /Filter
// [/ASCII85Decode /FlateDecode]: the writer runs no compressor, and these are
// the only filtered streams. Lines are wrapped with the embedded fonts' own
// advance widths, the /Widths each font dictionary holds; all layout
// arithmetic is integer, in thousandths of a point, so the bytes are the same
// on every release target.
//
// The catalog's /Metadata stream is one constant, uncompressed XMP packet: the
// dc:title, equal to the /Info /Title, and the PDF/UA-1 identification
// pdfuaid:part 1, with no date. With the fonts embedded the PDF passes every
// PDF/UA-1 rule the pinned veraPDF checks (make test-pdfua, ADR 0058).
//
// A content stream holds its shapes inside q and Q and one /Artifact BMC ...
// EMC sequence, then one text object of runs in marked-content sequences, and
// uses exactly ADR 0049's nineteen operators: q Q h f S BT ET, w, rg RG, re, m
// l, Tf, Tm, Tj, BDC, BMC and EMC. A shape is pathed with re (four integers,
// whole points) or m and l (decimals) and closed with h, then filled with f or
// stroked with S; a run is placed with Tm (six integers) and drawn with Tj, its
// font selected with Tf (/F1, /F2 or /F3 and an integer size). A colour (rg,
// RG) or a line width (w) is written only when it changes, as a decimal: ASCII
// digits, a dot and exactly three digits, never a sign or an exponent. Every
// colour is one of the site's light-theme tokens in site/style.css (colour.go),
// each component written as (byte × 1000 + 127) / 255 thousandths. Each page's
// /Resources holds only /Font.
//
// # Structure
//
// The PDF is tagged (PRD #891 milestone 2, ISO 32000-1, 14.8). The catalog
// holds /MarkInfo << /Marked true >>, /Lang (en-GB), the /StructTreeRoot and
// /ViewerPreferences << /DisplayDocTitle true >>; every page holds
// /StructParents, its index, and /Tabs /S. The structure uses standard types
// only, so there is no role map: one Document holds, in reading order, the
// headings H1 to H3 (title, section, a box's heading and a Resource details
// ID, from the layout's levels), paragraphs P (body, paragraph, the title band
// and the contact banner), lists L of items LI, each a label Lbl and a body
// LBody (item and the boxes' bullets, and the summary's tile row, one item per
// tile, its label then its figure and caption), and tables Table of rows TR,
// the header row's cells TH with /Scope /Column and the other rows' cells TD.
// A table row split over pages is one row per page; a table's cells are drawn
// cell after cell, so each cell's text is read whole. Two pieces drawn apart
// inside one element are each a Span of their own, never joined in its text: a
// tile's LBody holds its figure and its caption as two Span children, and a
// workload's "Fit:" paragraph holds its own words, then one Span per fit
// badge. A Span comes after all of its parent's own text, since an element's
// own sequences are written before its children (elemDict): only then is the
// tree's text in tree order the content's. The types and the /Scope are a
// fixed set (structRole, structScope), never a string, so no text of the
// report becomes a PDF name.
//
// The layout builds the elements as it draws (structure.go), and every text
// run points to its element, so runs moved to a new page (moveTail, moveFrom)
// carry their structure with them, and a measuring pass (measure, keepWhole)
// builds a tree of its own that nothing writes. The writer gives consecutive
// runs of one element one /<type> << /MCID n >> BDC ... EMC sequence, the MCIDs
// of a page numbered from 0 in content order; an element the layout drew no
// text into, such as an empty table cell, gets an empty sequence, so no
// element is empty. Every shape is inside the page's one /Artifact BMC
// sequence, in the q ... Q block before the text object. The page header and
// footer, a heading drawn again on a continued page and a table's header row
// drawn again are pagination artifacts, /Artifact << /Type /Pagination >> BDC
// ... EMC, and in the structure once or not at all.
// The structure tree root's /ParentTree is one flat /Nums array keyed by page;
// the structure objects follow the pages, numbered in reading order, so the
// bytes stay deterministic. The tree's text in tree order is the report's text
// in reading order, the artifacts left out.
//
// # Values
//
// Every value is escaped twice. escapeValue first turns it into the text the
// PDF shows: every character the embedded fonts show through WinAnsiEncoding is
// kept (printable ASCII, the 27 characters of 0x80 to 0x9F and the Latin-1
// Supplement from U+00A1, except U+00AD), a backslash is doubled, every other
// rune is written as \u and four lowercase hex digits or \U and eight, and
// every byte of invalid UTF-8 as \x and two; no rune is ever dropped, replaced
// or cut off. pdfString then writes that text only inside a literal string of a
// Tj, with \( \) \\ and a three-digit octal escape for every byte outside 0x20
// to 0x7E, so a value can never end its string, start an operator or add an
// object. A value is never written as a name, a number, a dictionary entry or
// a stream length.
//
// A value wraps at the boundaries of its escaped form, never inside an escape,
// and each of its lines is a Tj of its own, at its column's left edge or at the
// start of the line. A value that does not fit in what is left of a line
// starts the next one. Only an escape wider than its whole column would be
// split.
//
// # Layout
//
// Every page has a header, "shift2eu migration assessment: " and the target's
// display name or "comparison of N targets", and a footer with the version
// line New was given and "Page N of M". A table that continues on a new page
// repeats its header row; a row stays on one page unless it is taller than a
// page, and is then split between two lines. A heading never ends a page: it
// moves to the next page with the block that follows it when that block does
// not fit under it. The one exception is a heading too tall to fit a page with
// the room kept under it and the headings kept above it, which only a very
// long value makes it: it keeps its size, ink and shape (PRD #584, decision 6)
// and is drawn over pages, each page's portion with its own --ring rule, --gold
// rule or --surface-2 band. Each portion fills its page, and a page always
// takes at least one of its lines, so it ends for any page height. Every page
// but its last ends with it and the next page starts with it. Its last portion
// is kept with the block that follows: when that block does not fit under it,
// the fewest of its last lines (at least one) that leave room for the block's
// first piece move to the next page with it, the shape drawn again for the
// lines on each page, so its last page holds its block too. One case is left:
// a chain of headings, none too tall for a page, that starts a page and nearly
// fills it leaves no room for a one-line heading after it and stays at that
// page's foot; no real report reaches it, its chains being constant titles and
// at most one value heading.
//
// # Look
//
// The report has the site's look (PRD #584 milestone 1b, The PDF, Look), drawn
// with rectangles and straight-line paths only. The title sits on a --mast band
// with a --gold rule at its left; the header facts, the page header and the
// footer are --muted, the furniture set off by --ring rules. A section heading
// is --accent under a --ring rule; a comparison's per-target heading is --ink
// with a --gold rule at its left; a Resource details block's ID lies on a
// --surface-2 band. A table's header row lies on --surface-2, every even row on
// --bg, and a --ring rule runs under every row.
//
// Every fit shown in a table cell, a summary tile or a workload card is a
// badge: a fill in the fit's -bg colour holding its
// icon and its word, "Direct", "Partial" or "None" (after a count on a
// workload card), both in the fit's -ink colour. The icons are vector paths:
// a check mark (a stroked polyline of three points), a half-filled disc (a
// stroked 16-sided polygon, its vertices a constant integer table, with its
// left half filled) and a cross (two stroked lines). The word always stands
// beside colour and icon, so a fit reads the same in greyscale.
//
// Every Summary, a single-target report's and each comparison target's alike,
// is a row of tiles: one per fit, its caption "of N resources", and, with
// estimates on, the monthly estimate; no tile counts the resources in total.
// Each tile has a 0.5 pt --ring outline, a 3 pt rule along its top and a big
// Helvetica-Bold figure in its colour. The estimate's caption is "per month,
// estimated", or "per month, M of N priced" when only some resources are
// priced; when none is, an empty inventory included, its figure is an em dash,
// never €0.00, its caption "none of N estimated", and the Summary draws no
// "Monthly estimate" words line under the tiles, while the Cost estimate's
// total reads "none of N resources could be estimated" (PRD #584 decision 15).
// A figure shrinks to fit its tile, down to 8 pt; one too wide even then wraps
// onto more lines inside the tile, never cut, and the whole row grows with it.
// Required changes stand in an --info-bg box with an --info-rule left rule;
// blockers in a --warn-bg box with a --warn-rule left rule and a filled warning
// triangle, holding a white exclamation mark, before its --warn-ink heading.
// Each workload is a --bg card with a --ring outline.
//
// The blockers box, the required-changes box and a workload card's blockers
// group their lines by issue (PRD #584 milestone 3): one heading line per
// issue, then one bullet per resource in ID order, so the same inventory in
// any order draws the same box. The blockers' issues are, in this order,
// "not classified:" (the resource alone), "no offering:" and "not offered in
// <region>:" ("<resource>: <category>"), any other reason under its own
// sentence, and in the blockers box "affected by a blocker on <resource>:"
// (the affected resources). The required changes stand under "not
// offered:", "<resource>: <capabilities> by <offering>". The Markdown, JSON and
// HTML reports keep their own lists.
//
// The contact banner, the site's "Planning a migration?" band, follows each
// Cost estimate (with estimates on), each Resource details (per target in a
// comparison) and About this report (PRD #584 milestone 3, D1, superseding
// decision 17's once per document). It stands at the foot of the page its
// section ends on, its bottom edge on the body's bottom margin, however much
// room that leaves above it, and nothing follows it on its page; no page break
// is forced before it. When the rest of the page is too short for it, it
// stands at the foot of the next page, never split. It is a
// --mast fill across the text width with a 3 pt --gold rule along its top,
// holding the eyebrow, the heading and the text in the site's words and the
// address info@shift2eu.com in a --gold box: plain text on filled boxes, with
// no link, annotation or action.
//
// A box (the required-changes and blockers boxes, a workload card) that fits
// a whole page but not the rest of the current one starts on the next page;
// one taller than a page starts where it is when its heading and first line
// fit, else on the next page (the title band likewise). A box that continues
// on a new page is drawn again there, its fill, left rule and outline covering
// its part on each page, and no part is shorter than 26 pt, so no box is ever
// as short as a badge. The tile row and a workload card move whole to the next
// page when they do not fit; a card taller than a page continues as a box
// does. A Resource details block that fits a whole page but not the rest of
// the current one starts on the next page; a longer one continues on as many
// pages as it takes, its ID drawn again on its --surface-2 band at the top of
// each. A table's header row and its first row (its first line, when the row
// is taller than a page) move to the next page together.
//
// A single-target report is: the title "Migration assessment: " and the
// target, the header facts (inventory file, left out when the metadata names
// none; source; catalog snapshot URL and UTC retrieval date; region, "chosen
// with --region" or the target's default for estimates), then Summary,
// Resources (ID, category, fit, best offering with its tie note and, with
// estimates on, plan and monthly estimate), Required changes, Blockers,
// Workloads (only when the assessment shows workloads), Cost estimate and the
// contact banner (only with estimates on), Resource details on a new page (the
// line "N direct resources are not listed: they move as they are", "1 direct
// resource is not listed: it moves as it is" for one, then per resource of a
// partial or a none fit: raw type, category, region, workload, fit, best
// offering, relations and "affected by a blocker on" notes, every candidate
// offering with its fit and missing capabilities, the reasons, the required
// changes, the blockers and, with estimates on, the estimate's breakdown), the
// contact banner, How this report is worked out on a new page, About this
// report (the version line, every catalog snapshot with its source URL,
// retrieval date and default region for estimates, the regions, "Estimates:
// on" or "Estimates: off", the inventory file and the source) and the contact
// banner. The words follow the Markdown report's, amounts included
// ("€2,500.00"), with the exceptions of PRD #584 milestone 3 (D3, PDF only):
// the blockers and required-changes boxes and a workload card's blockers group
// their resources by issue, and a required-changes bullet reads
// "<resource>: <capabilities> by <offering>" where the Markdown report keeps
// "(not offered by <offering>)".
//
// A comparison report is: the title naming every target, the header facts with
// one catalog and one region line per target, then one section per target,
// each after the first on a new page, headed by its display name and holding
// its single-target sections from Summary to Resource details one heading
// level lower, with their banners, as the site's comparison does (htmlreport),
// then How this report is worked out on a new page, About this report and its
// banner once. Nothing combines the targets: no table with a column per target
// and no list of blockers on every target (PRD #584 milestone 1b, decision 12);
// the Markdown and JSON reports keep theirs. It ranks no target. A comparison
// with no target, or whose targets assess different resources, is an error, and
// nothing is written.
//
// The bytes depend only on the assessment, the report metadata and the version
// line: never on the clock, the environment or map iteration. A report is
// built whole before it is written to the io.Writer in one call. A panic of the
// layout, which only a bug makes, is recovered by Report and ReportComparison
// and returned as an error carrying the panic's value, with nothing written, so
// it fails the CLI's run and the page's download instead of crashing either
// (PRD #584, decision 10).
package pdfreport

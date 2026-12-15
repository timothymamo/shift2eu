# PRD #891: A tagged, accessible PDF report

**Status:** Done in its PR, pending the maintainer's second screen-reader check. The maintainer took every recommendation on 2026-12-05 (see *Decisions*). Milestone 1
(the validator, `make test-pdfua`,
[ADR 0058](../../docs/adr/0058-validate-the-pdf-report-with-a-pinned-verapdf.md)) is done in its PR.
Milestone 2 (the tagged PDF, ADR 0049 amended) is done in its PR; its screen-reader check passed
(maintainer, 2026-12-15). Milestone 3 (PDF/UA-1, ADR 0049 amended again) is done in its PR, with the
maintainer's second screen-reader check still open. Decision 3's width check failed for every
candidate (Arimo on 6 characters, Liberation Sans on 5, TeX Gyre Heros on 3); Arimo and Cousine were
kept, and the writer's sans tables take Arimo's widths on the six characters `ƒ ¯ ± µ · ÷`, none of
which a golden shows (pending the maintainer's confirmation; ADR 0049, *Embedded fonts and PDF/UA-1*).
They were kept over TeX Gyre Heros, which mismatches on fewer, for one licence across all three fonts
(SIL OFL 1.1, no reserved font name, so no renaming) and TrueType with `/Length1` as planned; TeX Gyre
Heros and Cursor are CFF (`/FontFile3`) under the GUST licence's derived-work conditions (a matched
pair under one licence; only Heros beside Cousine would have mixed families and licences), and
Liberation fails on 5 and must be renamed (reserved font name).
**Issue:** #891 (supersedes issue #831, which PRD #584 milestone 3 filed; the PR that completes this PRD
closes both)

## Problem

`shift2eu assess --format pdf` and the site's one download, **Download PDF**, write the same PDF
(PRD #584, [prds/done/584-pdf-report.md](584-pdf-report.md);
[ADR 0049](../../docs/adr/0049-write-the-pdf-report-with-a-standard-library-writer.md)). That PDF is
untagged. It has no structure tree, no marked content and no reading order beyond the order the
content streams draw in. A screen reader that opens it gets an unstructured run of text. Headings are
not announced, a table's cells are read as loose words with no column header, the page header and
footer interrupt the text on every page, and the fit badges' coloured shapes give it nothing. A
reviewer who relies on assistive technology cannot use the document the site offers as its one
download. An organisation that must buy or publish accessible documents (EU public bodies under
Directive (EU) 2016/2102 and EN 301 549, and private ones under the European Accessibility Act from
2025) cannot pass the report on as it is.

PRD #584 knew this. Its decision 9 left accessibility out of milestones 1 and 2. In milestone 3 the
maintainer took it out of that PRD on 2026-12-02 and filed it as issue #831. ADR 0049's *Final answers*
record "Tagged PDF: not done; filed as issue #831", and its *Consequences* say that the page's HTML
report is the accessible view. The HTML report still meets PRD #297's accessibility criteria. But the
document people keep, attach to a ticket or hand to an auditor is the PDF, and the HTML report does not
leave the page.

The reason it was deferred still holds. ADR 0049's writer uses the standard library only, embeds no
font, uses sixteen content-stream operators and six object types, and is pinned byte for byte by golden
files. The WebAssembly module that makes the site's PDF has a size budget (ADR 0043). Adding tags
touches all of these, and PDF/UA conformance also needs embedded fonts, which ADR 0049 forbids. This
PRD weighs those costs and sets a target, a way to check it and milestones.

## Outcome

The PDF report is a **tagged PDF that conforms to PDF/UA-1 (ISO 14289-1)** (decision 1). A pinned, independent validator (veraPDF) checks it in CI. The maintainer checks it
once with a screen reader. Concretely:

- The catalog declares the file tagged (`/MarkInfo << /Marked true >>`) and names its language
  (`/Lang (en-GB)`). It asks viewers to show the title, not the file name
  (`/ViewerPreferences << /DisplayDocTitle true >>`). An XMP metadata stream gives the title and the
  PDF/UA identification.
- A structure tree holds the report's logical structure in reading order:
  - headings `H1` to `H3`, never skipping a level;
  - paragraphs;
  - lists with labels and bodies;
  - tables with header cells and their scope.

  Every piece of text is in exactly one structure element. Decoration is marked as an artifact: the
  page header and footer, the boxes, rules, badge shapes and icons, and a heading or table header row
  drawn again on a continued page.
- Every font is embedded as a subset of WinAnsiEncoding's characters. The fonts are metric-compatible
  with today's core fonts, so the layout, the line breaks and the visible escapes do not change.
- veraPDF's PDF/UA-1 profile reports no failure on any golden PDF, and CI runs it on every pull request.

Some things stay as ADR 0049 has them:

- the standard library only;
- determinism: the same bytes on every platform and release target, with no clock and no map order;
- the printable-ASCII file;
- no compression of the content streams;
- no active content;
- the visible escapes;
- parity between the CLI and the site (byte-identical);
- the module's budgets (ADR 0043).

## Scope

| | In scope | Out of scope |
|---|---|---|
| Source providers | All three (AWS, Azure, GCP): the PDF reports any inventory. No source adapter changes. | Any change to inventories or source adapters. |
| Target providers | All three (OVHcloud, Scaleway, UpCloud): the single-target report and the comparison. No catalog changes. | Any change to catalogs or snapshots. |
| Taxonomy categories | All, unchanged. | Any new category. |
| Output | The PDF report, through `--format pdf` and the site's download. Its structure tree, marked content, artifacts, catalog keys, XMP metadata and embedded subset fonts. A pinned validator in CI. The privacy page's and the guide's sentences about the PDF. | The PDF's look, layout, words and sections (unchanged). The Markdown, JSON and HTML reports. Compression (ADR 0049's final answer stands). PDF/A. Fonts beyond WinAnsiEncoding's characters: non-Latin text stays a visible escape. Links, bookmarks (outlines) and a table of contents. US Letter. |

## How PDF/UA-1 maps onto the writer

This is what each target asks of `internal/adapter/report/pdfreport`. The numbers in brackets are
ISO 14289-1 clauses, as veraPDF's PDF/UA-1 profile names them.

| Requirement | Tagged only | PDF/UA-1 | PDF/UA-2 | What it costs the writer |
|---|---|---|---|---|
| `/MarkInfo << /Marked true >>`, `/StructTreeRoot` [7.1] | yes | yes | yes | Catalog keys. |
| Every content item tagged or an artifact [7.1] | yes | yes | yes | Text runs: `BDC` with an `/MCID`, ended by `EMC`. Shapes: `/Artifact BMC` ... `EMC`. Three new operators. |
| Structure tree, standard types or a role map [7.1] | yes | yes | yes (PDF 2.0 namespace) | `StructElem` objects. Standard types only, so no role map. |
| `/ParentTree`, `/StructParents` per page | yes | yes | yes | A number tree (one flat `/Nums` array) and one key per page. |
| Headings nested without a skip [7.4] | yes | yes | yes | `H1` to `H3` from the layout's existing levels. |
| Tables: `TR`, `TH`, `TD`, `TH` with `/Scope` [7.5] | yes | yes | yes | The layout's `drawTable` and `headerRow` already know headers and cells. |
| Lists: `L`, `LI`, `Lbl`, `LBody` [7.6] | yes | yes | yes | The layout's `item` and the boxes' bullets. |
| `/Lang` [7.2] | yes | yes | yes | One constant, `(en-GB)`: the report's own words are British English. |
| Alt text for figures [7.3] | none needed | none needed | none needed | No figure. Every icon and shape is decoration beside a word (ADR 0049: "colour is never the only signal"). No image exists. |
| `/Tabs /S` on pages with annotations [7.18.3] | optional | written on every page | written on every page | One page key. The PDF has no annotation; the key costs nothing and holds if one is ever added. |
| `/ViewerPreferences /DisplayDocTitle true` [7.1] | optional | yes | yes | One catalog key. |
| XMP metadata with `dc:title` and `pdfuaid:part` [5, 7.1] | no | yes | yes (with `pdfuaid:rev`) | One constant, uncompressed, printable-ASCII metadata stream. The title is already constant. No date. |
| Fonts embedded [7.21.4.1] | no | **yes** | **yes** | The core fonts are not embedded today. See *Fonts* below. |
| Unicode mapping of every glyph [7.21.7] | via WinAnsiEncoding's standard glyph names | same | same | Nothing new: WinAnsiEncoding with standard names maps to Unicode. |
| PDF version | 1.7 | 1.7 | **2.0** | PDF/UA-2 builds on ISO 32000-2. ADR 0049 chose 1.7 because 2.0 deprecates the non-embedded core fonts. |

**Fonts.** PDF/UA-1 forbids the non-embedded core fonts that ADR 0049 relies on. A conformant file embeds
three fonts that are metric-compatible with Helvetica, Helvetica-Bold and Courier. Their advance widths
then equal the writer's width tables, so no line break, position or golden layout moves. Each font is
subset to exactly the characters the escaper keeps: WinAnsiEncoding's set, 216 characters (95 printable ASCII, the 27 of 0x80 to 0x9F, and 94 of the
Latin-1 Supplement), so 216 glyphs plus `.notdef`. The subset
is made once, offline, and stored as a generated constant: the font program, deflated, then
ASCII85-encoded, written with `/Filter [/ASCII85Decode /FlateDecode]`. The writer copies that constant
and runs no compressor. Three things follow from that:

- The file stays printable ASCII.
- No Go release's deflate output reaches the bytes, so ADR 0049's argument against compression does not
  apply.
- The module links no new package. A generated Go constant, not `//go:embed`, keeps
  `reporters-stay-offline` unchanged.

The visible escapes stay. A font with wider coverage would show non-Latin text but cost megabytes (ADR
0049, *Alternatives*). Escaped text is read aloud as its escape (`Ж`). That is honest, though not
pleasant. `/ActualText` with the original characters is not used: the escapes exist so that hostile or
invisible characters reach no reader, sighted or not. The family is Arimo and Cousine (decision 3).

**What the layout must carry.** Today a page is a flat list of shapes and text runs. Each run will carry
the structure element it belongs to. The structure is built from the layout's existing primitives:

- `title` and `section` give headings;
- `body` and `paragraph` give paragraphs;
- `item` and the boxes' bullets give lists;
- `drawTable` and `headerRow` give tables;
- `tileRow` gives a list: one item per tile, read label then figure;
- `banner` gives a paragraph.

Three parts of the layout need care:

- `measure`, `keepWhole` and the moving of tails (`moveTail`, `moveFrom`) re-lay or move runs between
  pages. The structure must follow the runs and must never gain the elements of a measuring pass.
- `continuedHeading` and the header row drawn again on a continued page are pagination artifacts, not
  second headings.
- The page header and footer are pagination artifacts.

MCIDs, object numbers and the ParentTree are assigned in page and run order. That keeps the bytes
deterministic.

## How it is checked

- **Structural unit tests in Go (`make test`, every run).** The test-only reader (`reader_test.go`)
  learns `BDC`, `BMC`, `EMC`, the structure objects, the metadata stream and the font objects. The
  invariant tests check, on every golden, fuzz input and the inventory corpus, that:
  - every text-showing operator is inside exactly one marked-content sequence, with an MCID or as an
    artifact;
  - every path is in an artifact;
  - every MCID is referenced by exactly one structure element, and every page's ParentTree entry lists
    its MCIDs in order;
  - heading levels start at `H1` and never skip;
  - every table row has as many cells as the header row, and every `TH` has a `/Scope`;
  - every `LI` holds an `Lbl` and an `LBody`.

  The operator table gains exactly `BDC`, `BMC` and `EMC`. Every banned name stays banned. A structure
  dump golden (`testdata/*.structure.golden`, text) pins the tree and its text in reading order, so a
  reviewer reads the change as a diff, not in bytes.
- **A pinned validator (CI, every pull request).** veraPDF is the reference open-source validator of
  PDF/A and PDF/UA, by the PDF Association and the Open Preservation Foundation. Its PDF/UA-1 and
  PDF/UA-2 profiles implement the machine-checkable conditions of the Matterhorn Protocol. A new target,
  `make test-pdfua`, runs it over every golden PDF: the unit goldens in
  `internal/adapter/report/pdfreport/testdata/` and the e2e goldens `test/e2e/testdata/*.pdf.golden`.
  It runs in a container (docker or nerdctl), the way `test-bash32` and `test-browser` use theirs:
  - **Network:** `--network none`.
  - **Mount:** the PDFs, read-only.
  - **Output:** a machine-readable report.
  - **Verdict:** the target fails when any rule fails that the expected-failure list
    (`test/pdfua/expected-failures.txt`) does not name. It also fails when a listed rule no longer fails,
    so the list only ever shrinks.
  - **CI:** a step in CI's required **Test** job, beside `make test-bash32`.
  - **Image facts (checked 2026-12-05):**
    - Image: `verapdf/cli`, the veraPDF project's own image on Docker Hub, pinned by tag and digest
      with a Renovate comment, as `HEADLESS_SHELL` is.
    - Pin: `v1.30.4@sha256:33c75662a7e35b4984b1debb67b6be92aaa7831137d3b78f555f67662f8e2733`,
      published 2026-12-03. It is the first release with an arm64 image beside amd64, and the VM is
      arm64; v1.30.3 and earlier are amd64 only.
    - Size: about 57 MB compressed per platform.
    - Licence: veraPDF is dual-licensed GPLv3+ and MPLv2+. It runs as a separate program in a container,
      and no part of it is linked into or shipped with shift2eu.
    - Pin record: the pin is recorded in milestone 1's ADR.

  `make check` stays container-free. The validator is a separate target, as `test-browser` is.
- **Manual checks (the maintainer, once per milestone 2 and 3, recorded in the PR).** About a third of
  the Matterhorn Protocol's failure conditions need a person. They ask whether the reading order makes
  sense, whether headings say what follows, and whether a table read cell by cell is understandable.
  The maintainer opens the bundled examples' PDFs (single and comparison) in Adobe Acrobat Reader with
  macOS VoiceOver and follows a short script: headings list, one table, one box, the footer skipped.
  The unit writes the script in `.idea/` as a runbook. PAC (the PDF/UA Foundation's checker) and NVDA
  are Windows-only. They are optional extras, not a requirement.

## Cost

These are estimates. Each milestone's PR measures the real figures and records them in its ADR,
as PRD #584 did.

- **Code.** The structure model in the layout and the writer is about 500 to 800 lines of
  production Go. The reader, the invariants and the structure goldens are about 1,500 to 2,500 lines of
  tests. Milestone 3 adds about 200 to 300 lines: the font dictionaries, `/FontDescriptor` and
  `/Widths` from the existing tables, and the XMP packet. It also adds a generated constant of about
  60 to 90 KB of ASCII85 text, and the generator's make target.
- **WebAssembly module.** Measured on 2026-12-05 with `TestWebModuleStaysWithinTheSizeBudget`:
  - **Module:** 7,097,967 bytes.
  - **Script:** 9,463,988 bytes, 82% of the 11 MiB decoded budget, about 2.07 MB of headroom.
  - **Gzip-compressed script:** 2,650,498 bytes, 84% of the 3 MiB budget, about 495 KB of headroom.

  Estimated growth by milestone:

  | Milestone | Gzip | Decoded |
  |---|---|---|
  | 2 (tagging) | +5 to 15 KB | +20 to 40 KB |
  | 3 (fonts) | +50 to 75 KB | +80 to 120 KB of script |

  Deflated font data barely compresses again. In all, about 20% of the gzip headroom. No budget
  changes (decision 4).
- **The PDFs.** Marked content adds about 25 bytes per text run, and each structure element is an
  object of about 80 to 120 bytes plus its cross-reference line. Tagged goldens are estimated at 1.5 to
  2 times today's sizes (`report-long`, 59,566 bytes, to about 100 to 120 KB). The three subset fonts
  add a constant of about 50 to 70 KB to every PDF (`report-empty`, 13,440 bytes, to about 70 KB). The
  500-resource PDF of ADR 0049's measurement, 1.6 MB, would grow to about 2.5 to 3 MB. It is made and
  saved locally, and no budget limits it (ADR 0049, *Compression*).
- **CI time.** One veraPDF container run over twelve PDFs: the ~57 MB image pull and a few seconds per
  file. GitHub-hosted runners keep no image cache, so every Test job pulls the image from Docker Hub and
  depends on its availability and pull rate limit; a failed pull fails the job (it fails closed), and the
  digest keeps the image's integrity.

**Measured.** Recorded in ADR 0049 (*The tagged PDF*, *Embedded fonts and PDF/UA-1*), with
`TestWebModuleStaysWithinTheSizeBudget`:

| | Before milestone 2 | After milestone 2 (main, 3b8747b9) | After milestone 3 (8799fb25) |
|---|---|---|---|
| Module | 7,101,423 | 7,164,935 | 7,227,649 |
| Script, decoded (of 11 MiB) | 9,468,596 (82.1%) | 9,553,280 (82.8%) | 9,636,900 (83.6%) |
| Script, gzip-compressed (of 3 MiB) | 2,652,637 (84.3%) | 2,675,950 (85.1%) | 2,729,648 (86.8%) |

The *After milestone 2* column is re-measured at main's merge commit; milestone 2's PR recorded 7,164,934
and 2,676,668 bytes on its branch, as the build stamps the commit into the module. Milestone 3 added
+62,714 bytes to the module, +83,620 decoded and +53,698 gzip-compressed, within its estimate. Every PDF grew by about 55.4 KB in milestone 3, the three font programs 50,648 bytes of it
(`report-empty` 25,345 to 80,697 bytes, `report-long` 147,273 to 202,968, `comparison-hostile` 228,493
to 283,854). The generated constant, `fontdata_generated.go`, is 66,559 bytes.

## Acceptance criteria

### Milestone 1: the validator

- [x] `make test-pdfua` runs the pinned veraPDF image's PDF/UA-1 profile with no network over every
  golden PDF of `pdfreport` and of `test/e2e`. It passes on `main`'s PDFs with an expected-failure list
  holding exactly the rules today's untagged PDF fails.
- [x] Given a golden that fails a rule outside the list, `make test-pdfua` exits non-zero and names the
  file and the rule. Given a listed rule that no golden fails any more, it exits non-zero and says to
  remove it from the list.
- [x] The image is pinned by tag and digest with a `# renovate: datasource=docker depName=verapdf/cli`
  comment, and CI's Test job runs `make test-pdfua`.
- [x] Without docker or nerdctl, the target says so and exits non-zero, as `test-bash32` does.

### Milestone 2: the tagged PDF

- [x] Every PDF the CLI writes with `--format pdf`, for a single target and for a comparison, has
  these in its catalog: `/MarkInfo << /Marked true >>`, `/Lang (en-GB)`, a `/StructTreeRoot`, and
  `/ViewerPreferences << /DisplayDocTitle true >>`. Every page has `/StructParents` and `/Tabs /S`.
- [x] Every text run is inside exactly one marked-content sequence. Every shape is inside an
  `/Artifact` sequence. The page header and footer, a heading drawn again on a continued page and a
  table's header row drawn again are pagination artifacts.
- [x] The structure tree's text in tree order is the report's text in reading order. A structure golden
  pins it per golden PDF. Headings are `H1` to `H3` with no skipped level. Tables have `TR`, `TH` with
  `/Scope` and `TD`. Lists have `L`, `LI`, `Lbl` and `LBody`.
- [x] `make test-pdfua` passes with the expected-failure list reduced to the rules a tagged PDF without
  embedded fonts or PDF/UA identification fails (font embedding 7.21.4.1, the identification of clause
  5), and no other rule. veraPDF names the identification `7.1-8`: with no `/Metadata` stream it reports
  no clause 5 rule, so the list holds `7.1-8` beside `7.21.4.1-1`.
- [x] The content streams use exactly ADR 0049's sixteen operators plus `BDC`, `BMC` and `EMC`. The
  banned names, the printable-ASCII file, determinism across release targets and the CLI/site parity
  test hold unchanged.
- [x] The module stays within both budgets, and the PR records its size before and after, and the
  goldens' sizes.
- [x] The maintainer's screen-reader check of the bundled examples' PDFs is recorded in the PR.
  Passed (maintainer, 2026-12-15).

### Milestone 3: PDF/UA-1

- [x] Every PDF embeds its three fonts as subsets. Each `/Widths` equals the writer's width table for
  every WinAnsiEncoding character it shows, and each subset holds exactly those glyphs. The content
  streams are byte-identical to milestone 2's for every golden: only font and metadata objects differ.
- [x] Every PDF has an XMP metadata stream, uncompressed and printable ASCII, with `dc:title`
  "shift2eu migration assessment" and `pdfuaid:part` 1, and no date.
- [x] `make test-pdfua` passes with an empty expected-failure list. The list and its handling may then
  go, so any failure fails the run.
- [x] The font licence's text is in the repository beside the generated constant and in every release
  archive. The privacy page's sentence "no embedded file or font" and the guide's "uses the PDF's
  standard fonts" say what is true now: three embedded subset fonts, no other embedded file. Both say
  the PDF is tagged for screen readers.
- [x] The module stays within both budgets, with sizes recorded as in milestone 2.
- [ ] The maintainer's screen-reader check is recorded again. The PR moves this PRD to `prds/done/` and
  says `Closes #891` and `Closes #831`.

## Milestones

Each milestone ships as one PR, in dependency order.

1. [x] **The validator** (size: small). `make test-pdfua`, the pinned veraPDF image, the expected-failure
   list from today's PDFs, and the CI step. A new ADR, *Validate the PDF report with a pinned veraPDF*,
   records the pin, the licence and the list's ratchet. No product change. This milestone first makes
   today's failures visible, so milestones 2 and 3 can show their progress as a shrinking list.
2. [x] **The tagged PDF** (size: large). The structure model in the layout and the writer. The three
   operators, the structure and catalog objects. The reader, the invariants, the structure goldens, and
   every PDF golden regenerated. ADR 0049 is amended (operators, object types, *Final answers*: tagged
   PDF done). The first screen-reader check.
3. [x] **PDF/UA-1** (size: medium). The subset fonts and their generator, the XMP metadata, the empty
   expected-failure list, and the font licence. ADR 0049 is amended (embedded fonts: why the
   prohibition no longer holds, and what limits it). The privacy page and the guide. The second
   screen-reader check. The PRD moves to `done/`.

## Decisions

### Decided by the maintainer

The maintainer took every recommendation (maintainer, 2026-12-05). Each decision keeps the options it
was chosen from, as a note on what was not chosen.

1. **The target: (b) PDF/UA-1 (ISO 14289-1).** Maintainer, 2026-12-05. The options were:
   - (a) **Tagged PDF only** (ISO 32000-1, 14.8). Screen readers get headings, tables, lists and
     reading order. The file embeds no font, so it is not PDF/UA, and procurement checks that ask for
     PDF/UA would still fail it. Cost: milestones 1 and 2.
   - (b) **PDF/UA-1** (ISO 14289-1:2014). Everything in (a), plus the embedded subset fonts and the
     identification. It is the version assistive technology, viewers and procurement checklists know
     best. Cost: milestones 1 to 3.
   - (c) **PDF/UA-2** (ISO 14289-2:2024). It requires PDF 2.0, so the header changes from 1.7. It also
     requires the PDF 2.0 structure namespace and `pdfuaid:rev`. Viewers and screen readers support
     PDF 2.0 tagging less widely, and PDF 2.0 deprecates the core fonts, which is why ADR 0049 chose
     1.7. veraPDF checks it (its release notes name PDF/UA-2 rules since 1.26, 2024; fixes as late as 1.30.4).

   Why (b): (a)'s structure work is most of the cost, and (b) adds a bounded, measurable step that
   makes the file pass a recognised standard. (c) can follow later: a PDF/UA-1 file with embedded
   fonts and a structure tree is most of the way there.
2. **The validator: (a) veraPDF, pinned in a container, in CI's Test job and `make test-pdfua`, plus
   the Go structural tests and the manual check.** Maintainer, 2026-12-05. The options were:
   - (a) veraPDF, pinned in a container, in CI's Test job and `make test-pdfua`, plus the Go
     structural tests and the maintainer's manual check;
   - (b) the Go structural tests and the manual check only;
   - (c) (a) as a scheduled job, not on every pull request;
   - (d) a pinned `qpdf --check` (ADR 0049's possible follow-up) instead of veraPDF.

   Why (a): the tests' own reader parses only what the writer writes, so it cannot be the
   independent check. veraPDF is the reference implementation of the PDF/UA profiles. On every pull
   request it catches a regression where it is made. (d) checks syntax, not tagging. veraPDF's parser
   also refuses a malformed file, so (a) covers most of what (d) would.
3. **The fonts: Arimo and Cousine, with a fallback.** Maintainer, 2026-12-05. The candidates were:
   - **Arimo** (regular and bold) **and Cousine**: the Chrome OS core fonts, metric-compatible with
     Arial and Courier New, and so with Helvetica's and Courier's widths.
   - **Liberation Sans and Mono**: SIL OFL 1.1 with the reserved font name "Liberation", so a
     distributed subset must be renamed.
   - **TeX Gyre Heros and Cursor**: GUST Font License.

   Milestone 3's first step confirms two things before any code:
   that the licence of the pinned source release allows shipping a subset in the binaries under its
   name, and that every WinAnsiEncoding advance width equals the writer's tables. If either check
   fails, the step falls back to the next candidate and says so in the PR. The subset is generated by
   a make target running a pinned `fonttools` in a container. The source font is downloaded by URL and
   SHA-256. The output is committed as a generated Go constant with its own checksum test.

   *Outcome (milestone 3):* the width check failed for every candidate; Arimo and Cousine were kept
   for their one licence and TrueType programs, pending the maintainer's confirmation (see *Status*
   and ADR 0049, *Embedded fonts and PDF/UA-1*).
4. **The size budget: accept the estimated growth, with no budget change and no extra ceiling.**
   Maintainer, 2026-12-05. Milestones 2 and 3 are estimated at about 60 to 90 KB gzip-compressed of
   today's about 495 KB headroom, within ADR 0043's unchanged budgets. Each PR records the measured
   size, and the budget test fails on its own if the estimate is badly wrong. Not chosen: a ceiling
   for this PRD.
5. **The milestone order: validator first.** Maintainer, 2026-12-05. It is small, changes no product
   byte, and makes the baseline visible. A shrinking expected-failure list then shows each later
   milestone's progress, and the independent check exists before the large change it checks. Not
   chosen: the tagged PDF first with the validator folded into it.
6. **The manual check: yes.** Maintainer, 2026-12-05. The maintainer checks with Adobe Acrobat Reader
   and macOS VoiceOver, once per milestone 2 and 3, following a script the unit writes in `.idea/`.
   About a third of the Matterhorn Protocol's conditions need a person, and no agent has a screen
   reader. Not chosen: no manual check.

### Decided in this PRD (the maintainer can overrule them)

- **`/Lang (en-GB)`.** The report's own words use British spelling (colour, analyse). Values from
  inventories and catalogs are identifiers, shown in Courier. They get no language of their own.
- **No figure and no alt text.** Every icon, badge shape, box and rule is an artifact beside a word that
  carries the meaning (ADR 0049: colour is never the only signal). The contact banner is a paragraph of
  real text on a decorative box.
- **No `/ActualText` for escaped values.** The escapes keep hostile and invisible characters away from
  every reader. A screen reader reads the escape as it is shown.
- **Standard structure types only, so no role map.** Headings are numbered (`H1` to `H3`), not `H`.
- **A new ADR for the validator, amendments to ADR 0049 for the writer.** ADR 0049 holds the writer's
  operator set, object types and forbidden lists. Milestones 2 and 3 amend it where they change those.
  The validator is new tooling with its own pin and licence, so it gets its own ADR in milestone 1.

### History

PRD #584's decision 9 (an interim "not in milestones 1 and 2") and its milestone-3 final answer
(issue #831, maintainer, 2026-12-02), recorded in ADR 0049's *Final answers* and *Consequences*.

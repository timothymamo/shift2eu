package pdfreport

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/estimate"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
)

// Reporter renders an assessment, or a comparison of several targets'
// assessments, as a PDF. It holds only the version line it was built with and
// its writer, neither ever changed after New, so one Reporter may render any
// number of reports, concurrently too.
type Reporter struct {
	versionLine string
	// write is the writer, the layout's last step; writeFile when nil. Only
	// export_test.go's PanicInLayout sets another.
	write func([]*page) string
}

// New returns a PDF reporter whose every page footer and About this report
// name versionLine: the line shift2eu version prints for the build, which the
// composition root passes, since an adapter may not import internal/version.
func New(versionLine string) *Reporter {
	return &Reporter{versionLine: versionLine, write: writeFile}
}

// Report writes the PDF report of a and meta to w, laid out as the package
// documentation describes. It builds the whole file before writing it in one
// call, so w never receives part of a report; a write error is returned,
// wrapped. When ctx is already done Report writes nothing and returns
// ctx.Err().
func (r *Reporter) Report(ctx context.Context, w io.Writer, a assessment.Assessment, meta analysis.ReportMeta) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	subject := []seg{value(furnitureSize, a.Target)}

	file, err := r.render(subject, func(d *document) {
		writeTitle(d, words(helveticaBold, titleSize, "Migration assessment: "), value(titleSize, a.Target))
		writeFacts(d, meta, a.Source, []assessment.Assessment{a}, false)

		noted := new(bool)
		writeBody(d, a, 1, noted)
		writeDetails(d, a, 1)
		d.banner()
		d.freshPage()
		writeHow(d, hasEstimates(a))
		writeAbout(d, r.versionLine, meta, a.Source, []assessment.Assessment{a})
		d.banner()
	})
	if err != nil {
		return fmt.Errorf("render pdf report: %w", err)
	}

	if _, err := io.WriteString(w, file); err != nil {
		return fmt.Errorf("write pdf report: %w", err)
	}

	return nil
}

// render lays the report out with draw, then adds the page header naming
// subject and the footer with the page number and the version line to every
// page, and returns the whole file. A panic of the layout (a bug, such as
// decimal's on a negative number) is recovered and returned as an error
// carrying the panic's value, so a layout bug fails the CLI's run and the
// page's download instead of crashing either (PRD #584, decision 10).
func (r *Reporter) render(subject []seg, draw func(d *document)) (file string, err error) {
	defer func() {
		if p := recover(); p != nil {
			file, err = "", fmt.Errorf("layout panic: %v", p)
		}
	}()

	return r.layout(subject, draw), nil
}

// layout is render without the recovery: it lays the report out and returns
// the whole file.
func (r *Reporter) layout(subject []seg, draw func(d *document)) string {
	header := layoutSegs(contentWidth,
		append([]seg{words(helvetica, furnitureSize, "shift2eu migration assessment: ")}, subject...)...)
	version := layoutSegs(contentWidth, value(furnitureSize, r.versionLine))

	headerBottom := headerTop - len(header)*furnitureLeading
	footerTop := footerBase + (len(version)+1)*furnitureLeading

	d := newDocument(headerBottom-ruleGap-bodyGap, footerTop+ruleGap+bodyGap)
	draw(d)

	for i, p := range d.pages {
		// The page header and footer are pagination artifacts.
		furniture := &document{
			pages: []*page{p}, y: headerTop, left: marginLeft, width: contentWidth, ink: mutedColour, artifact: true,
		}

		for _, line := range header {
			furniture.drawLine(line, marginLeft, furnitureSize, furnitureLeading)
		}

		p.shapes = append(p.shapes, ruleLine(marginLeft, headerBottom-ruleGap/2, contentWidth),
			ruleLine(marginLeft, footerTop+ruleGap/2, contentWidth))

		furniture.y = footerTop

		for _, line := range version {
			furniture.drawLine(line, marginLeft, furnitureSize, furnitureLeading)
		}

		pageLine := layoutSegs(contentWidth, words(helvetica, furnitureSize,
			"Page "+strconv.Itoa(i+1)+" of "+strconv.Itoa(len(d.pages))))
		furniture.drawLine(pageLine[0], marginLeft, furnitureSize, furnitureLeading)
	}

	write := r.write
	if write == nil {
		write = writeFile
	}

	return write(d.pages)
}

// writeTitle writes the title block's band: the title in Helvetica-Bold,
// --mast-ink on a --mast band across the text width with a --gold rule at its
// left edge.
func writeTitle(d *document, title ...seg) {
	ink := d.ink

	d.openBox(titleBox)
	d.ink = mastInkColour
	d.paragraph(0, titleSize, titleLeading, title...)
	d.ink = ink
	d.closeBox()
}

// writeFacts writes the header facts under the title, in --muted: the
// inventory file (left out when it has no name), the source, one catalog line
// per assessment and one region line per assessment that has a region. named
// says whether a region line names its target, as a comparison's does.
func writeFacts(d *document, meta analysis.ReportMeta, source string, targets []assessment.Assessment, named bool) {
	ink := d.ink
	d.ink = mutedColour

	defer func() { d.ink = ink }()

	d.space(6)

	if meta.InventoryName != "" {
		d.body(words(helvetica, bodySize, "Inventory file: "), value(bodySize, meta.InventoryName))
	}

	d.body(words(helvetica, bodySize, "Source: "), value(bodySize, source))

	for _, a := range targets {
		d.body(catalogLine(bodySize, "Catalog: ", a)...)
	}

	for _, a := range targets {
		line := regionLine(bodySize, a)
		if line == nil {
			continue
		}

		prefix := []seg{words(helvetica, bodySize, "Region: ")}
		if named {
			prefix = append(prefix, value(bodySize, a.Target), words(helvetica, bodySize, ": "))
		}

		d.body(append(prefix, line...)...)
	}
}

// catalogLine renders a target's catalog snapshot: its display name, source
// URL and retrieval date, a UTC calendar date.
func catalogLine(size int, label string, a assessment.Assessment) []seg {
	return []seg{
		words(helvetica, size, label),
		value(size, a.Target),
		words(helvetica, size, " snapshot from "),
		value(size, a.Snapshot.SourceURL),
		words(helvetica, size, ", retrieved "+a.Snapshot.RetrievedOn.UTC().Format(dateLayout)),
	}
}

// regionLine renders the region of a with how it was chosen: the region
// --region chose, else the target's default for estimates, else nothing.
func regionLine(size int, a assessment.Assessment) []seg {
	switch {
	case a.Region != "":
		return []seg{value(size, a.Region), words(helvetica, size, " (chosen with --region)")}
	case a.EstimateRegion != "":
		return []seg{value(size, a.EstimateRegion), words(helvetica, size, " (the target's default for estimates)")}
	default:
		return nil
	}
}

// writeBody writes a's sections from Summary to Cost estimate at the heading
// level given, and with estimates on the contact banner after Cost estimate
// (PRD #584 milestone 3, D1). noted says whether the report has written the
// global note yet.
func writeBody(d *document, a assessment.Assessment, level int, noted *bool) {
	writeSummary(d, a, level)
	writeResources(d, a, level, noted)
	writeRequiredChanges(d, a.Verdicts, level)
	writeBlockers(d, a.Blockers, a.Verdicts, level)

	if a.ShowWorkloads() {
		writeWorkloads(d, a, level)
	}

	if hasEstimates(a) {
		writeCostEstimate(d, a, level)
		d.banner()
	}
}

// writeSummary writes the number of resources per fit as a row of tiles, with
// estimates on a tile of the monthly total, and then the monthly total in
// words when it prices at least one resource: when it prices none, an empty
// inventory included, the tile alone says so and no words line repeats it
// (PRD #584 decision 15). No tile counts the resources in total: each fit's
// caption does.
func writeSummary(d *document, a assessment.Assessment, level int) {
	d.title(level, "Summary")

	s := a.Summary
	tiles := fitTiles(s.Direct, s.Partial, s.None, s.Total)

	if hasEstimates(a) {
		tiles = append(tiles, estimateTile(*a.Total))
	}

	d.tileRow(tiles)

	if hasEstimates(a) && a.Total.Estimated > 0 {
		d.space(4)
		d.body(append([]seg{words(helvetica, bodySize, "Monthly estimate: ")},
			totalSegs(bodySize, *a.Total, estimatesOf(a.Verdicts))...)...)
	}
}

// estimateTile returns the summary's tile of the monthly total: its amount,
// "per month, estimated" when every resource is priced and "per month, M of N
// priced" when only some are; when none is, an em dash instead of an amount
// and "none of N estimated", so the summary never shows €0.00 for resources it
// did not price, an empty inventory included (N is then 0), and draws no words
// line under it (PRD #584 decision 15).
func estimateTile(t estimate.Total) tile {
	e := tile{label: tileLabel("Estimate"), figure: euros(t.Monthly), ink: accentColour, caption: "per month, estimated"}

	switch {
	case t.Estimated == 0:
		e.figure = noAmount
		e.caption = "none of " + strconv.Itoa(t.Resources) + " estimated"
	case t.Estimated < t.Resources:
		e.caption = "per month, " + strconv.Itoa(t.Estimated) + " of " + strconv.Itoa(t.Resources) + " priced"
	}

	return e
}

// writeResources writes one table row per verdict, in the assessment's order:
// the ID, category, fit and best offering, and with estimates on the plan and
// the monthly estimate.
func writeResources(d *document, a assessment.Assessment, level int, noted *bool) {
	d.title(level, "Resources")

	if len(a.Verdicts) == 0 {
		d.body(words(helvetica, bodySize, "None."))

		return
	}

	estimates := hasEstimates(a)

	t := table{widths: []int{140, 120, 50, 185}, header: headerRow("ID", "Category", "Fit", "Best offering")}
	if estimates {
		t.widths = []int{82, 83, 40, 110, 80, 100}
		t.header = headerRow("ID", "Category", "Fit", "Best offering", "Plan", "Monthly estimate")
	}

	for _, v := range a.Verdicts {
		row := []cell{
			{{value(tableSize, v.Resource.ID)}},
			{{value(tableSize, string(v.Resource.Category))}},
			{{badge(v.Fit, "")}},
			{bestOfferingSegs(tableSize, v)},
		}

		if estimates {
			row = append(row, cell{planCellSegs(tableSize, v)}, cell{estimateCellSegs(tableSize, v)})
		}

		t.rows = append(t.rows, row)
	}

	d.drawTable(t)
	writeGlobalNote(d, a.Verdicts, noted)
}

// writeGlobalNote writes the global note under the first table that shows a
// global offering, once per report.
func writeGlobalNote(d *document, verdicts []assessment.Verdict, noted *bool) {
	if *noted || !slices.ContainsFunc(verdicts, assessment.Verdict.ShowsGlobal) {
		return
	}

	d.body(words(helvetica, bodySize, globalNoteText))

	*noted = true
}

// none writes "None." for an empty list.
func none(d *document) { d.body(words(helvetica, bodySize, "None.")) }

// writeRequiredChanges writes the required-changes box grouped by issue (PRD
// #584 milestone 3): the heading "not offered:", then one bullet per partial
// verdict with required changes, in ID order, "<resource>: <capabilities> by
// <offering>", the capabilities its best offering lacks and that offering.
func writeRequiredChanges(d *document, verdicts []assessment.Verdict, level int) {
	group := issueGroup{heading: []seg{words(helvetica, bodySize, "not offered:")}}

	for _, v := range verdicts {
		listed := v.ChangesToList()
		if len(listed) == 0 {
			continue
		}

		segs := []seg{value(bodySize, v.Resource.ID), words(helvetica, bodySize, ": ")}
		segs = append(segs, valueList(bodySize, capabilityNames(listed))...)
		segs = append(segs, words(helvetica, bodySize, " by "), value(bodySize, v.BestOffering))
		segs = append(segs, globalMark(bodySize, v.BestOfferingGlobal())...)
		group.lines = append(group.lines, issueLine{id: v.Resource.ID, segs: segs})
	}

	var items []func(*document)
	if len(group.lines) > 0 {
		items = groupItems([]issueGroup{group}, 0)
	}

	d.noticeBox(infoBox, level, accentColour, false, "Required changes", items)
}

// noticeBox draws a section as a box: the required-changes box or the blockers
// box, its heading inside it (after the warning triangle when warn is set),
// then its items, or "None." when it has none.
func (d *document) noticeBox(style boxStyle, level int, ink colour, warn bool, text string, items []func(*document)) {
	if len(items) == 0 {
		items = []func(*document){none}
	}

	d.space(10)

	heading := []seg{words(helveticaBold, headingSize(level), text)}

	// A box that fits a whole page but not the rest of this one starts the
	// next page (PRD #584 milestone 3, D4). A box taller than a page asks only
	// for its heading and first item, so the heading never ends a page, and
	// continues on as many pages as it takes.
	whole := d.measure(func(m *document) { m.drawBox(style, heading, level, ink, warn, items) })
	if whole <= d.top-d.bottom {
		d.ensure(whole)
	} else {
		d.ensure(d.measure(func(m *document) { m.drawBox(style, heading, level, ink, warn, items[:1]) }))
	}

	d.drawBox(style, heading, level, ink, warn, items)
}

// issueGroup is one issue of a grouped box (PRD #584 milestone 3): its heading
// line, such as "not classified:", and one bullet per resource it concerns.
// rank and key order the groups: by rank, then by key.
type issueGroup struct {
	rank    int
	key     string
	heading []seg
	lines   []issueLine
}

// issueLine is one bullet of an issue group: the resource's ID, which orders
// the bullets, its place among the group's bullets as they were added, which
// orders bullets of the same ID, and the bullet's text.
type issueLine struct {
	id   string
	seq  int
	segs []seg
}

// The ranks of the issues a blocker names, in the order their groups are
// drawn: not classified, no offering, not offered in a region, any other
// reason, then the notes of resources affected by a blocker on another.
const (
	rankNotClassified = iota
	rankNoOffering
	rankNotOfferedInRegion
	rankOtherReason
	rankAffected
)

// groupSet collects issue groups by rank and key.
type groupSet struct {
	groups []*issueGroup
}

// add adds a bullet to the group of rank and key, made with heading when it is
// the group's first.
func (s *groupSet) add(rank int, key string, heading []seg, line issueLine) {
	for _, g := range s.groups {
		if g.rank == rank && g.key == key {
			line.seq = len(g.lines)
			g.lines = append(g.lines, line)

			return
		}
	}

	s.groups = append(s.groups, &issueGroup{rank: rank, key: key, heading: heading, lines: []issueLine{line}})
}

// sorted returns the groups by rank and key, each one's bullets in ID order,
// bullets of the same ID in the order they were added: the same for every
// order of the same inventory.
//
// It sorts pointers with slices.SortFunc, whose instantiation for pointer
// element types the module already links, rather than structs with
// slices.SortStableFunc, which would link two more sorts into the WebAssembly
// module (measured: dropping them trimmed the module by 25,258 bytes, about
// 18 KB of it the two sorts' own code). Both orders are total, so the result is what a stable
// sort gives: no two groups share a rank and key, and bullets of the same ID
// keep the order they were added in by their seq.
func (s *groupSet) sorted() []issueGroup {
	groups := slices.Clone(s.groups)
	slices.SortFunc(groups, func(a, b *issueGroup) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}

		return strings.Compare(a.key, b.key)
	})

	out := make([]issueGroup, 0, len(groups))
	for _, g := range groups {
		ptrs := make([]*issueLine, len(g.lines))
		for i := range g.lines {
			ptrs[i] = &g.lines[i]
		}

		slices.SortFunc(ptrs, func(a, b *issueLine) int {
			if c := strings.Compare(a.id, b.id); c != 0 {
				return c
			}

			return a.seq - b.seq
		})

		lines := make([]issueLine, 0, len(ptrs))
		for _, p := range ptrs {
			lines = append(lines, *p)
		}

		out = append(out, issueGroup{rank: g.rank, key: g.key, heading: g.heading, lines: lines})
	}

	return out
}

// addBlocker adds a blocker to its issue's group: "not classified:" with the
// resource alone, "no offering:" with "<resource>: <category>", "not offered
// in <region>:" with "<resource>: <category>", and any other reason under its
// own sentence with the resource alone.
func (s *groupSet) addBlocker(b assessment.Blocker) {
	id := value(bodySize, b.ResourceID)
	withCategory := []seg{id, words(helvetica, bodySize, ": "), value(bodySize, string(b.Reason.Category))}

	switch b.Reason.Code {
	case mapping.NotClassified:
		s.add(rankNotClassified, "", []seg{words(helvetica, bodySize, "not classified:")},
			issueLine{id: b.ResourceID, segs: []seg{id}})
	case mapping.NoOffering:
		s.add(rankNoOffering, "", []seg{words(helvetica, bodySize, "no offering:")},
			issueLine{id: b.ResourceID, segs: withCategory})
	case mapping.NotOfferedInRegion:
		s.add(rankNotOfferedInRegion, b.Reason.Region, []seg{
			words(helvetica, bodySize, "not offered in "), value(bodySize, b.Reason.Region),
			words(helvetica, bodySize, ":"),
		}, issueLine{id: b.ResourceID, segs: withCategory})
	default:
		s.add(rankOtherReason, reasonKey(b.Reason),
			append(reasonSegs(bodySize, b.Reason), words(helvetica, bodySize, ":")),
			issueLine{id: b.ResourceID, segs: []seg{id}})
	}
}

// reasonKey returns the group key of a reason that keeps its own sentence: the
// sentence, then for every part a NUL, its kind, a NUL, its text's length in
// bytes, a colon and its text. The parts decide the heading reasonSegs draws, so
// two reasons share a key exactly when they draw the same heading, whatever
// order they are added in: the same sentence split into other parts (an
// offering named "a does not offer b", or an unknown code spelling a known
// reason's sentence) is a group of its own. The sentence carries no delimiter
// or length, so only the parts after it are sure to parse one way, whatever a
// part's text holds: a kind holds no NUL and the length prefix says where the
// text ends. The key as a whole relies on the sentence being the concatenation
// of the parts' texts, which hold no NUL in practice. The sentence comes first,
// so groups sort by their sentence as they read.
func reasonKey(r mapping.Reason) string {
	var b strings.Builder

	b.WriteString(r.String())

	for _, p := range r.Parts() {
		b.WriteByte(0)
		b.WriteString(string(p.Kind))
		b.WriteByte(0)
		b.WriteString(strconv.Itoa(len(p.Text)))
		b.WriteByte(':')
		b.WriteString(p.Text)
	}

	return b.String()
}

// blockerGroups returns blockers grouped by issue.
func blockerGroups(blockers []assessment.Blocker) []issueGroup {
	var s groupSet
	for _, b := range blockers {
		s.addBlocker(b)
	}

	return s.sorted()
}

// groupItems returns the items that draw groups: each group's heading line at
// indent with its first bullet, then one item per further bullet, the bullets
// indented one step more. A group's heading line and first bullet after the
// first group move to the next page together when they do not both fit; the
// first group's are kept with the box's heading by the box itself.
func groupItems(groups []issueGroup, indent int) []func(*document) {
	var items []func(*document)

	for i, g := range groups {
		first := g.lines[0]

		items = append(items, func(d *document) {
			draw := func(d *document) {
				d.paragraph(indent, bodySize, bodyLeading, g.heading...)
				d.item(indent+bulletIndent, first.segs...)
			}

			if i > 0 {
				d.ensure(d.measure(draw))
			}

			draw(d)
		})

		for _, line := range g.lines[1:] {
			items = append(items, func(d *document) { d.item(indent+bulletIndent, line.segs...) })
		}
	}

	return items
}

// capabilityNames returns capabilities as strings.
func capabilityNames[C ~string](capabilities []C) []string {
	out := make([]string, 0, len(capabilities))
	for _, c := range capabilities {
		out = append(out, string(c))
	}

	return out
}

// writeBlockers writes the blockers box grouped by issue (PRD #584 milestone
// 3): one heading line per issue, then one bullet per resource it blocks, then
// one group per resource that others are affected by a blocker on, "affected
// by a blocker on <resource>:", with a bullet per affected resource; or
// "None.".
func writeBlockers(d *document, blockers []assessment.Blocker, verdicts []assessment.Verdict, level int) {
	var items []func(*document)

	if len(blockers) > 0 {
		var s groupSet
		for _, b := range blockers {
			s.addBlocker(b)
		}

		for _, v := range verdicts {
			for _, id := range v.AffectedBy {
				s.add(rankAffected, id, []seg{
					words(helvetica, bodySize, "affected by a blocker on "), value(bodySize, id),
					words(helvetica, bodySize, ":"),
				}, issueLine{id: v.Resource.ID, segs: []seg{value(bodySize, v.Resource.ID)}})
			}
		}

		items = groupItems(s.sorted(), 0)
	}

	d.noticeBox(warnBox, level, warnInkColour, true, "Blockers", items)
}

// writeWorkloads writes one subsection per workload group, "No workload" last:
// its fit counts, with estimates its total and source cost, and its blockers.
func writeWorkloads(d *document, a assessment.Assessment, level int) {
	d.title(level, "Workloads")

	estimates := workloadEstimates(a)
	size := headingSize(level + 1)

	for i, w := range a.Workloads {
		name := []seg{words(helveticaBold, size, "No workload")}
		if !w.NoWorkload {
			name = []seg{value(size, w.Name)}
		}

		items := []func(*document){func(d *document) {
			// Each badge is a Span of its own, after the paragraph's own words.
			d.body(words(helvetica, bodySize, "Fit: "), spanned(badge(mapping.Direct, strconv.Itoa(w.Summary.Direct))),
				spanned(badge(mapping.Partial, strconv.Itoa(w.Summary.Partial))),
				spanned(badge(mapping.None, strconv.Itoa(w.Summary.None))))
		}}

		if w.Total != nil {
			items = append(items, func(d *document) {
				segs := append([]seg{words(helvetica, bodySize, "Monthly estimate: ")},
					totalSegs(bodySize, *w.Total, estimates[i])...)
				d.body(append(segs, words(helvetica, bodySize, ", "+basisNote(a)))...)

				for _, line := range sourceCostLines(bodySize, w.SourceCost) {
					d.body(line...)
				}
			})
		}

		if len(w.Blockers) == 0 {
			items = append(items, func(d *document) { d.body(words(helvetica, bodySize, "Blockers: none")) })
		} else {
			items = append(items, func(d *document) { d.body(words(helvetica, bodySize, "Blockers:")) })
			items = append(items, groupItems(blockerGroups(w.Blockers), bulletIndent)...)
		}

		// A workload card moves whole to the next page when it does not fit in
		// the space left.
		d.space(8)
		d.keepWhole(func(m *document) { m.drawBox(workloadBox, name, level+1, inkColour, false, items) })
	}
}

// writeCostEstimate writes the cost summary: the total, its basis, the region
// the prices are for, the hours basis and the source's cost per currency.
func writeCostEstimate(d *document, a assessment.Assessment, level int) {
	d.title(level, "Cost estimate")

	d.item(0, append([]seg{words(helvetica, bodySize, "Total: ")},
		totalSegs(bodySize, *a.Total, estimatesOf(a.Verdicts))...)...)
	d.item(0, words(helvetica, bodySize, "Estimate: "+basisNote(a)+"; "+fixedFeeNote))
	d.item(0, regionSegs(bodySize, "Prices in ", a.EstimateRegion)...)
	d.item(0, words(helvetica, bodySize, "Hours: "+hoursLine(a)))

	for _, line := range sourceCostLines(bodySize, a.SourceCost) {
		d.item(0, line...)
	}
}

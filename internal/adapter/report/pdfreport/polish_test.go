package pdfreport_test

// The polish round of PRD #584 milestone 3, on the maintainer's feedback of the
// bundled examples' PDFs: the blockers box, the required-changes box and the
// workload cards group their lines by issue; Resource details starts a new page
// and lists only the partial and none resources, counting the direct ones it
// leaves out; each target's Summary of a comparison starts a new page; the contact
// banner follows each Cost estimate, Resource details and About this report, at the
// bottom of the page its section ends on; and a resource's detail block or a box
// that fits a whole page starts a new page rather than splitting at the foot of
// one (PRD #584 milestone 3, D1, D2 and D4).

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/internal/adapter/report/pdfreport"
	"github.com/timothymamo/shift2eu/internal/app/analysis"
	"github.com/timothymamo/shift2eu/internal/domain/assessment"
	"github.com/timothymamo/shift2eu/internal/domain/inventory"
	"github.com/timothymamo/shift2eu/internal/domain/mapping"
	"github.com/timothymamo/shift2eu/internal/domain/taxonomy"
	"github.com/timothymamo/shift2eu/internal/testutil"
)

// issueHeadings are the headings a blockers box or a workload card groups its
// lines under: one per issue that blocks a resource (PRD #584 milestone 3, 1).
var issueHeadings = []string{"not classified:", "no offering:"}

// bodyLines returns the document's body lines in the writer's order, without the
// page furniture: a page draws its header and its footer after its body, so in the
// document's own order they stand between the body lines of the page they belong
// to.
func bodyLines(tb testing.TB, file *testPDF) []pdfLine {
	tb.Helper()

	lines := file.lines()

	body := make([]pdfLine, 0, len(lines))
	for _, line := range lines {
		if isPageFurniture(file, line) {
			continue
		}

		body = append(body, line)
	}

	return body
}

// sectionLines returns the body lines between the line whose text is from and the
// line whose text is to, neither included, or up to the document's end when to is
// empty. It fails the test when the document holds no such lines.
func sectionLines(tb testing.TB, lines []pdfLine, from, to string) []pdfLine {
	tb.Helper()

	start := -1
	for index, line := range lines {
		if squash(line.Text) == squash(from) {
			start = index

			break
		}
	}

	if start < 0 {
		tb.Fatalf("the PDF holds no line %q; its lines are:\n%s", from, strings.Join(lineTexts(lines), "\n"))
	}

	if to == "" {
		return lines[start+1:]
	}

	for index := start + 1; index < len(lines); index++ {
		if squash(lines[index].Text) == squash(to) {
			return lines[start+1 : index]
		}
	}

	tb.Fatalf("the PDF holds no line %q after the line %q; its lines are:\n%s", to, from,
		strings.Join(lineTexts(lines), "\n"))

	return nil
}

// TestBlockersBoxGroupsItsLinesByIssue pins the blockers box of a report whose
// resources are blocked by two issues: one heading line per issue, then one bullet
// per resource under it, the resource alone for an issue that names no category
// and "<resource>: <category>" for one that does. The resources are in the
// assessment's own order, so the box is the same for every order of the same
// inventory (PRD #584 milestone 3, 1).
func TestBlockersBoxGroupsItsLinesByIssue(t *testing.T) {
	t.Parallel()

	file := checkPDFStructure(t, renderReport(t, polishAssessment(t), analysis.ReportMeta{InventoryName: inventoryFileName}))

	got := lineTexts(sectionLines(t, bodyLines(t, file), "Blockers", "Workloads"))

	want := []string{
		"not classified:",
		"•spare-a",
		"•spare-b",
		"•spare-c",
		"no offering:",
		"•queue-a: messaging.queue",
		"•topic-a: messaging.topic",
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the blockers box groups its lines by issue differently (-want +got):\n%s", diff)
	}
}

// TestBlockersBoxGroupsNotOfferedInRegionByRegion pins the blockers box's
// not-offered-in-region group: a resource whose category the catalog serves in
// another region than the assessment names is none with that reason, so the box
// heads its group "not offered in <region>:", the region the assessment names,
// then one bullet per resource, "<resource>: <category>" (PRD #584 milestone 3,
// 1). The group is keyed by that region, so two resources that run in the same
// region, and a third that runs in another, share the one heading: what groups
// them is where the target does not offer their category, not where they run.
func TestBlockersBoxGroupsNotOfferedInRegionByRegion(t *testing.T) {
	t.Parallel()

	a := assessment.AssessWith(newInventory(t, sourceName, regionScopedResources()), regionScopedCatalog(t),
		assessment.Options{Region: regionScopedRegion})

	for _, verdict := range a.Verdicts {
		if verdict.Fit != mapping.None {
			t.Fatalf("the verdict for %s is %s, want none: the catalog offers its category in another region only",
				shortened(verdict.Resource.ID), verdict.Fit)
		}

		if len(verdict.Reasons) != 1 || verdict.Reasons[0].Code != mapping.NotOfferedInRegion {
			t.Fatalf("the verdict for %s holds the reasons %v, want the one not-offered-in-region reason",
				shortened(verdict.Resource.ID), verdict.Reasons)
		}
	}

	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	got := lineTexts(sectionLines(t, bodyLines(t, file), "Blockers", "Resource details"))

	want := []string{
		"not offered in " + regionScopedRegion + ":",
		"•vm-example-a: compute.vm",
		"•vm-example-b: compute.vm",
		"•vm-example-c: compute.vm",
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the blockers box groups its not-offered-in-region lines differently (-want +got):\n%s", diff)
	}
}

// TestRequiredChangesBoxGroupsItsLinesByIssue pins the required-changes box of a
// report whose resources need changes on two offerings: its issue heading, then one
// bullet per resource, "<resource>: <capabilities> by <offering>", the capabilities
// in the assessment's order, comma separated (PRD #584 milestone 3, 2).
func TestRequiredChangesBoxGroupsItsLinesByIssue(t *testing.T) {
	t.Parallel()

	file := checkPDFStructure(t, renderReport(t, polishAssessment(t), analysis.ReportMeta{InventoryName: inventoryFileName}))

	got := lineTexts(sectionLines(t, bodyLines(t, file), "Required changes", "Blockers"))

	want := []string{
		"not offered:",
		"•k8s-a: node-high-availability by Example Kubernetes",
		"•vm-a: node-high-availability by Example Virtual Machines",
		"•vm-b: dnssec, udp by Example Virtual Machines",
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the required-changes box groups its lines by issue differently (-want +got):\n%s", diff)
	}
}

// TestWorkloadCardsGroupTheirBlockersByIssue pins the workload cards of a report
// whose three workloads are each blocked by an issue: every card groups its
// blockers the way the blockers box does, one heading line per issue and one bullet
// per resource (PRD #584 milestone 3, 3).
func TestWorkloadCardsGroupTheirBlockersByIssue(t *testing.T) {
	t.Parallel()

	file := checkPDFStructure(t, renderReport(t, polishAssessment(t), analysis.ReportMeta{InventoryName: inventoryFileName}))

	// The cards' own lines are the blockers' heading and their grouped lines: a
	// card's fit counts and its estimate are no part of the grouping.
	var got []string

	for _, line := range sectionLines(t, bodyLines(t, file), "Workloads", "Resource details") {
		text := squash(line.Text)

		if text == "Blockers:" || strings.HasPrefix(text, "•") || slices.Contains(issueHeadings, text) {
			got = append(got, text)
		}
	}

	want := []string{
		"Blockers:",
		"not classified:",
		"•spare-b",
		"no offering:",
		"•queue-a: messaging.queue",
		"Blockers:",
		"not classified:",
		"•spare-c",
		"Blockers:",
		"not classified:",
		"•spare-a",
		"no offering:",
		"•topic-a: messaging.topic",
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the workload cards group their blockers by issue differently (-want +got):\n%s", diff)
	}
}

// boxesOf returns the grouped lines of a report's blockers box, required-changes
// box and workload cards: the issue headings and the bullets, in the document's
// order.
func boxesOf(tb testing.TB, file *testPDF) []string {
	tb.Helper()

	var grouped []string

	for _, line := range bodyLines(tb, file) {
		text := squash(line.Text)

		if strings.HasPrefix(text, "•") || slices.Contains(issueHeadings, text) {
			grouped = append(grouped, text)
		}
	}

	return grouped
}

// TestIssueGroupsDoNotDependOnTheInventoriesOrder pins that the issue grouping is
// deterministic: the same inventory in the opposite order draws the same grouped
// lines, in the same order, in the blockers box, the required-changes box and the
// workload cards (PRD #584 milestone 3, D3: the order of the headings and of the
// resources is fixed).
func TestIssueGroupsDoNotDependOnTheInventoriesOrder(t *testing.T) {
	t.Parallel()

	resources := polishResources()

	reversed := make([]inventory.Resource, 0, len(resources))
	for index := len(resources) - 1; index >= 0; index-- {
		reversed = append(reversed, resources[index])
	}

	meta := analysis.ReportMeta{InventoryName: inventoryFileName}

	forward := checkPDFStructure(t, renderReport(t,
		assessment.Assess(newInventory(t, sourceName, resources), testutil.ReportCatalog(t)), meta))
	backward := checkPDFStructure(t, renderReport(t,
		assessment.Assess(newInventory(t, sourceName, reversed), testutil.ReportCatalog(t)), meta))

	if diff := cmp.Diff(boxesOf(t, forward), boxesOf(t, backward)); diff != "" {
		t.Errorf("the two orders of one inventory draw the grouped box lines differently (-forward +backward):\n%s", diff)
	}
}

// TestResourceDetailsStartsANewPage pins that Resource details starts a new page,
// in every variant and for each target of a comparison: its heading is the first
// body line of its page (PRD #584 milestone 3, 4).
func TestResourceDetailsStartsANewPage(t *testing.T) {
	t.Parallel()

	for _, variant := range stylingVariants() {
		t.Run(variant.name, func(t *testing.T) {
			t.Parallel()

			file := checkPDFStructure(t, variant.render(t))
			lines := bodyLines(t, file)

			headings := 0

			for index, line := range lines {
				if squash(line.Text) != "Resource details" {
					continue
				}

				headings++

				if index > 0 && lines[index-1].Page == line.Page {
					t.Errorf("the Resource details heading on page %d follows the line %q of the same page: the section starts a new page (PRD #584 milestone 3, 4)",
						line.Page+1, squash(lines[index-1].Text))
				}
			}

			if headings != variant.targets {
				t.Fatalf("the report draws the Resource details heading %d time(s), want once per target (%d)",
					headings, variant.targets)
			}
		})
	}
}

// TestComparisonStartsEachTargetsSummaryOnANewPage pins the comparison's layout:
// the first target's Summary stays on the report's first page, and each target
// after it starts a new page with its own heading, the heading the first body
// line of that page, its Summary following it on that page (PRD #584 milestone 3,
// 5).
func TestComparisonStartsEachTargetsSummaryOnANewPage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		keys      []string
		inventory []inventory.Resource
	}{
		{name: "three targets", keys: threeTargetKeys(), inventory: comparisonResources()},
		{name: "two targets", keys: []string{ovhcloudKey, scalewayKey}, inventory: twoTargetResources()},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			c := assessment.Compare(assessTargets(t, newInventory(t, sourceName, test.inventory), test.keys))

			file := checkPDFStructure(t, renderComparison(t, c, analysis.ReportMeta{InventoryName: inventoryFileName}))
			lines := bodyLines(t, file)

			summaries := 0

			for index, line := range lines {
				if squash(line.Text) != "Summary" {
					continue
				}

				target := summaries
				summaries++

				if target == 0 {
					if line.Page != 0 {
						t.Errorf("the first target's Summary heading is on page %d, want the report's first page (PRD #584 milestone 3, 5)",
							line.Page+1)
					}

					continue
				}

				name := squash(pdfreport.EscapeValue(c.Targets[target].Assessment.Target))

				first := firstBodyLineOnPage(t, lines, line.Page)
				if got := squash(lines[first].Text); got != name {
					t.Errorf("the target %s's page %d starts with the body line %q, want the target's own heading %q: each target after the first starts a new page with its own heading (PRD #584 milestone 3, 5)",
						shortened(name), line.Page+1, shortened(got), shortened(name))
				}

				if index == 0 || first != index-1 {
					previous := "no line"
					if index > 0 {
						previous = fmt.Sprintf("the line %q of page %d", squash(lines[index-1].Text), lines[index-1].Page+1)
					}

					t.Errorf("the target %s's Summary heading on page %d follows %s, want the target's own heading %q on the same page: the target's Summary follows its heading (PRD #584 milestone 3, 5)",
						shortened(name), line.Page+1, previous, shortened(name))
				}
			}

			if summaries != len(c.Targets) {
				t.Fatalf("the comparison draws the Summary heading %d time(s), want once per target (%d)",
					summaries, len(c.Targets))
			}
		})
	}
}

// firstBodyLineOnPage returns the index in lines of the first body line drawn on
// page page: the document draws a page's body before its furniture, so after the
// furniture is filtered out a page's body lines are contiguous.
func firstBodyLineOnPage(tb testing.TB, lines []pdfLine, page int) int {
	tb.Helper()

	for index, line := range lines {
		if line.Page == page {
			return index
		}
	}

	tb.Fatalf("the document draws no body line on page %d", page+1)

	return 0
}

// directCountLine is the line Resource details holds in place of the direct
// resources it does not list, exactly as the triage words it, agreeing in number
// with N, the number of direct resources: "1 direct resource is not listed: it
// moves as it is" for one, and "N direct resources are not listed: they move as
// they are" at every other count, the empty inventory's zero included (PRD #584
// milestone 3, D2).
func directCountLine(direct int) string {
	if direct == 1 {
		return "1 direct resource is not listed: it moves as it is"
	}

	return fmt.Sprintf("%d direct resources are not listed: they move as they are", direct)
}

// TestResourceDetailsListsOnlyPartialAndNone pins that Resource details lists a
// block only for the resources of a partial or a none fit, at every inventory size,
// and that its section starts with the one line naming how many direct resources it
// leaves out, which move as they are, in the number that count agrees with: the
// empty inventory names none, a lone direct resource is a resource that is not
// listed and moves as it is, and the fixtures of two and of many direct resources
// keep the plural (PRD #584 milestone 3, D2 and 6).
func TestResourceDetailsListsOnlyPartialAndNone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		resources []inventory.Resource
	}{
		{name: "an empty inventory", resources: nil},
		{name: "one direct resource", resources: []inventory.Resource{{
			ID:           "instance-example",
			RawType:      "AWS::EC2::Instance",
			Category:     taxonomy.ComputeVM,
			Region:       "eu-west-1",
			Capabilities: []taxonomy.Capability{taxonomy.IPv6},
		}}},
		{name: "the grouping fixture", resources: polishResources()},
		{name: "a long inventory of direct resources", resources: longResources()},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			a := assessment.Assess(newInventory(t, sourceName, test.resources), testutil.ReportCatalog(t))

			file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

			// The section ends where the contact banner that follows it begins.
			details := sectionLines(t, bodyLines(t, file), "Resource details", bannerEyebrow)

			if len(details) == 0 {
				t.Fatalf("Resource details draws no line")
			}

			direct := 0

			for _, verdict := range a.Verdicts {
				if verdict.Fit == mapping.Direct {
					direct++
				}
			}

			if got := squash(details[0].Text); got != directCountLine(direct) {
				t.Errorf("Resource details starts with %q, want %q: the section names the direct resources it does not list (PRD #584 milestone 3, D2)",
					got, directCountLine(direct))
			}

			countLines := 0

			for _, line := range details {
				if strings.Contains(squash(line.Text), "not listed") {
					countLines++
				}
			}

			if countLines != 1 {
				t.Errorf("Resource details holds the line naming the direct resources it does not list %d time(s), want once", countLines)
			}

			rawTypes := 0

			for _, line := range details {
				if strings.HasPrefix(squash(line.Text), "Raw type:") {
					rawTypes++
				}
			}

			listed := 0

			for _, verdict := range a.Verdicts {
				if verdict.Fit != mapping.Direct {
					listed++
				}
			}

			if rawTypes != listed {
				t.Errorf("Resource details draws %d resource block(s), want %d, one per resource of a partial or a none fit: only those are listed (PRD #584 milestone 3, 6)",
					rawTypes, listed)
			}

			shown := make(map[string]bool, len(details))
			for _, line := range details {
				shown[squash(line.Text)] = true
			}

			var (
				wrongHeads   []string
				missingHeads []string
			)

			for _, verdict := range a.Verdicts {
				id := squash(pdfreport.EscapeValue(verdict.Resource.ID))

				switch {
				case verdict.Fit != mapping.Direct && !shown[id]:
					missingHeads = append(missingHeads, id)
				case verdict.Fit == mapping.Direct && shown[id]:
					wrongHeads = append(wrongHeads, id)
				}
			}

			if len(wrongHeads) > 0 {
				t.Errorf("Resource details heads %d block(s) with a direct resource, which moves as it is and is not listed; the first is %q (PRD #584 milestone 3, 6)",
					len(wrongHeads), shortened(wrongHeads[0]))
			}

			if len(missingHeads) > 0 {
				t.Errorf("Resource details draws no block headed %q for a resource of a partial or a none fit, which is listed (PRD #584 milestone 3, 6)",
					shortened(missingHeads[0]))
			}
		})
	}
}

// TestContactBannerSitsAtThePageFoot pins where the banner stands: its bottom edge
// at the page's bottom margin, so the section it follows ends above it and the next
// section starts on the page after, and no page break is forced before it, so a
// section with room left under it shares its page with the banner (PRD #584
// milestone 3, D1).
func TestContactBannerSitsAtThePageFoot(t *testing.T) {
	t.Parallel()

	for _, variant := range stylingVariants() {
		t.Run(variant.name, func(t *testing.T) {
			t.Parallel()

			file := checkPDFStructure(t, variant.render(t))

			found := banners(file)
			if len(found) == 0 {
				t.Fatalf("the report holds no contact banner")
			}

			lines := bodyLines(t, file)

			for _, banner := range found {
				rect := banner.Fill.Rects[0]

				if got := rect.Y; got != pdfreport.BodyBottom() {
					t.Errorf("the banner on page %d stands at y %d pt, want the page's bottom margin at %d pt: it sits at the foot of the page its section ends on (PRD #584 milestone 3, D1)",
						banner.Page+1, got, pdfreport.BodyBottom())
				}

				// Nothing follows the banner on its page: the next section starts on
				// the page after it.
				last := -1

				for index, line := range lines {
					if line.Page == banner.Page && line.Y >= rect.Y && line.Y <= rect.Y+rect.H {
						last = index
					}
				}

				if last < 0 {
					t.Fatalf("page %d draws no line inside the banner's own fill", banner.Page+1)
				}

				if last+1 < len(lines) && lines[last+1].Page == banner.Page {
					t.Errorf("page %d draws the line %q after the banner, whose foot is the page's bottom margin: the next section starts on the page after it (PRD #584 milestone 3, D1)",
						banner.Page+1, squash(lines[last+1].Text))
				}
			}
		})
	}
}

// TestContactBannerIsNotPushedOntoItsOwnPage pins that no page break is forced
// before the banner: a report with room left under each of its sections puts each
// banner on the page that section ends on, above a body line of that section (PRD
// #584 milestone 3, D1).
func TestContactBannerIsNotPushedOntoItsOwnPage(t *testing.T) {
	t.Parallel()

	file := checkPDFStructure(t, renderReport(t, estimateAssessment(t, "", true), analysis.ReportMeta{InventoryName: inventoryFileName}))

	lines := bodyLines(t, file)

	found := banners(file)
	if len(found) != 3 {
		t.Fatalf("the report with estimates on holds %d contact banner(s), want 3: after Cost estimate, after Resource details and after About this report", len(found))
	}

	for _, banner := range found {
		top := banner.Fill.Rects[0].Y + banner.Fill.Rects[0].H

		shared := false

		for _, line := range lines {
			if line.Page != banner.Page || line.Y <= top {
				continue
			}

			shared = true

			break
		}

		if !shared {
			t.Errorf("page %d draws the banner alone, with no line of its section above it: no page break is forced before it (PRD #584 milestone 3, D1)",
				banner.Page+1)
		}
	}
}

// detailBlock is one Resource details block of a report: its heading and the lines
// under it, up to the next block.
type detailBlock struct {
	id    string
	lines []pdfLine
}

// detailBlocks returns the Resource details blocks of a report in the document's
// order, one per listed resource.
func detailBlocks(tb testing.TB, details []pdfLine, a assessment.Assessment) []detailBlock {
	tb.Helper()

	var ids []string

	for _, verdict := range a.Verdicts {
		if verdict.Fit == mapping.Direct {
			continue
		}

		ids = append(ids, squash(pdfreport.EscapeValue(verdict.Resource.ID)))
	}

	starts := make([]int, len(ids))
	from := 0

	for block, id := range ids {
		at := -1

		for index := from; index < len(details); index++ {
			if squash(details[index].Text) == id {
				at = index

				break
			}
		}

		if at < 0 {
			tb.Fatalf("Resource details draws no block headed %q", shortened(id))
		}

		starts[block] = at
		from = at + 1
	}

	blocks := make([]detailBlock, len(ids))

	for block, id := range ids {
		end := len(details)
		if block+1 < len(ids) {
			end = starts[block+1]
		}

		blocks[block] = detailBlock{id: id, lines: details[starts[block]:end]}
	}

	return blocks
}

// detailBlockHeight returns the height of a block in points: its heading's leading
// and one body leading per line under it, as the writer draws them.
func detailBlockHeight(block detailBlock) int {
	heading := pdfreport.HeadingLeadings()[pdfreport.HeadingSize(2)]

	return heading + (len(block.lines)-1)*pdfreport.BodyLeading()
}

// TestResourceDetailBlockStartsANewPage pins that a resource's detail block that
// fits a whole page starts a new page rather than being split at the foot of one,
// at every position a page break can fall on: a block never spans two pages unless
// it is taller than a page's body (PRD #584 milestone 3, D4 and 8).
func TestResourceDetailBlockStartsANewPage(t *testing.T) {
	t.Parallel()

	fitting := 0

	for count := 1; count <= detailSweepCount; count++ {
		a := assessment.Assess(newInventory(t, sourceName, partialDetailResources(count)), testutil.ReportCatalog(t))

		file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

		// The section ends where the contact banner that follows it begins.
		details := sectionLines(t, bodyLines(t, file), "Resource details", bannerEyebrow)

		for _, block := range detailBlocks(t, details, a) {
			// A block comfortably inside a page's body fits a whole page: one body
			// leading is kept free, so a block the coder measures with the space
			// above it counts as fitting too.
			if detailBlockHeight(block) > pdfreport.BodyHeight()-pdfreport.BodyLeading() {
				continue
			}

			fitting++

			if first, last := block.lines[0], block.lines[len(block.lines)-1]; first.Page != last.Page {
				t.Errorf("the report of %d resource(s) draws the detail block of %s on pages %d to %d, so it is split, but it fits a whole page: it starts a new page instead (PRD #584 milestone 3, D4 and 8)",
					count, shortened(block.id), first.Page+1, last.Page+1)

				break
			}
		}
	}

	if fitting == 0 {
		t.Fatalf("no case of the sweep of %d resource counts drew a detail block that fits a page, so the sweep never reached the case this test is about",
			detailSweepCount)
	}
}

// detailSweepCount is how many partial resources the detail block's sweep draws:
// one more block of about thirteen lines moves every later block's boundary down
// the page, so the sweep walks a block through every position above the bottom
// margin.
const detailSweepCount = 12

// TestResourceDetailBlockLongerThanAPageSplits pins the other side of the rule: a
// block taller than a page's body still splits, its lines drawn once, and its
// header, the ID band, is drawn again at the head of each page it continues on
// (PRD #584 milestone 3, D4 and 8).
func TestResourceDetailBlockLongerThanAPageSplits(t *testing.T) {
	t.Parallel()

	a := assessment.Assess(newInventory(t, sourceName, longDetailResources()), longDetailCatalog(t))

	file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

	details := sectionLines(t, bodyLines(t, file), "Resource details", bannerEyebrow)
	blocks := detailBlocks(t, details, a)

	if len(blocks) != 1 {
		t.Fatalf("Resource details draws %d block(s), want the one resource of a partial fit", len(blocks))
	}

	block := blocks[0]

	if len(block.lines)-1 < pdfreport.BodyHeight()/pdfreport.BodyLeading() {
		t.Fatalf("the block holds %d line(s), fewer than the %d a page's body does: the fixture is not the block taller than a page this test is about",
			len(block.lines)-1, pdfreport.BodyHeight()/pdfreport.BodyLeading())
	}

	if first, last := block.lines[0], block.lines[len(block.lines)-1]; first.Page == last.Page {
		t.Fatalf("the block starts and ends on page %d, so it does not split: a block taller than a page continues on the next one (PRD #584 milestone 3, D4 and 8)",
			first.Page+1)
	}

	rawTypes := 0
	for _, line := range block.lines {
		if strings.HasPrefix(squash(line.Text), "Raw type:") {
			rawTypes++
		}
	}

	if rawTypes != 1 {
		t.Errorf("the block draws its raw type line %d time(s), want once: a page break inside a block neither loses nor repeats a line", rawTypes)
	}

	// Each page after the one the block starts on heads its part with the
	// resource's ID, drawn on a --surface-2 band again.
	start := block.lines[0].Page
	end := block.lines[len(block.lines)-1].Page

	for page := start + 1; page <= end; page++ {
		first := -1

		for index, line := range block.lines {
			if line.Page == page {
				first = index

				break
			}
		}

		if first < 0 {
			t.Fatalf("the block spans pages %d to %d but draws no line on page %d", start+1, end+1, page+1)
		}

		if got := squash(block.lines[first].Text); got != block.id {
			t.Errorf("page %d of the block begins with the line %q, want its header, the ID %q: a block that continues on a new page draws its header again there (PRD #584 milestone 3, D4 and 8)",
				page+1, shortened(got), shortened(block.id))
		}

		if !lineIsOnABand(file, block.lines[first]) {
			t.Errorf("page %d draws the block's header %q outside a --surface-2 band: the ID band is drawn again with it (PRD #584 milestone 3, D4 and 8)",
				page+1, shortened(block.id))
		}
	}
}

// TestResourceDetailBlockHeadingMovedToTheNextPageDrawsOneBand pins what a long
// block's heading draws when it is kept with the lines under it and no longer
// fits at the foot of a page: the heading moves to the top of the next page, and
// that page draws it once, on one --surface-2 band, rather than the moved
// heading and a continued-heading band beside it. The pages the block continues
// on after that one draw their redrawn band as before (PRD #584 milestone 3,
// D4).
//
// The sweep pads the inventory with short blocks before the long one, which walks
// its heading down the page one block at a time until a page break moves it, so
// the sweep covers a range of amounts of room left under the heading. A step
// counts as reaching the case only when the heading was pushed onto its page for
// want of room: the page before it left more room under its last line than
// nothing and less than the heading and the block's first chunk need, so the
// heading could not have been drawn there. A heading that merely starts a page
// because the page before it was full, or because Resource details draws its
// heading on a page of its own, is not such a step. The test fails when no step
// of the sweep reached the case this test is about.
//
// That bound is conservative: it is sufficient for a move but not necessary for
// one. The writer also keeps the 8 pt of space before a level-3 heading and the
// 3 pt a body line's baseline stands above the room under it, so measured from
// the page before's last baseline it moves the heading when less than about
// 63 pt is left, and the guard misses those moves. Of the sweep's 41 steps it
// counts 1 today; the 7 steps that leave 56 pt of room are moves it does not
// count. It is kept because it never counts a step the writer left in place, so
// it gives no false positive, at the price of the moves it does not see.
func TestResourceDetailBlockHeadingMovedToTheNextPageDrawsOneBand(t *testing.T) {
	t.Parallel()

	long := squash(pdfreport.EscapeValue(longDetailResources()[0].ID))

	moved := 0

	for count := 0; count <= longDetailHeadingSweepCount; count++ {
		a := assessment.Assess(newInventory(t, sourceName, longDetailAfterShortBlocks(count)), longDetailCatalog(t))

		file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

		details := sectionLines(t, bodyLines(t, file), "Resource details", bannerEyebrow)
		blocks := detailBlocks(t, details, a)

		if len(blocks) == 0 {
			t.Fatalf("Resource details draws no block for the report of %d resource(s): the long block is not listed", count+1)
		}

		block := blocks[len(blocks)-1]
		if block.id != long {
			t.Fatalf("the last block of the report of %d resource(s) is headed %q, want the long block %q",
				count+1, shortened(block.id), shortened(long))
		}

		heading := block.lines[0]
		if start, end := heading.Page, block.lines[len(block.lines)-1].Page; start == end {
			t.Fatalf("the block of the report of %d resource(s) is drawn on page %d alone, so it is not taller than a page: the fixture is not the long block this test is about",
				count+1, start+1)
		}

		// The heading heads its page when the page holds no body line above it:
		// the page break put it there from the foot of the page before.
		head := !slices.ContainsFunc(details, func(line pdfLine) bool {
			return line.Page == heading.Page && line.Y > heading.Y
		})

		if !head {
			continue
		}

		// The moved heading draws the ID alone at the top of its page, on one
		// band: no continued-heading band is drawn beside it.
		checkIDHeadsPage(t, file, block, heading.Page, count+1)

		// The pages after it still draw the block's header again.
		for page := heading.Page + 1; page <= block.lines[len(block.lines)-1].Page; page++ {
			checkIDHeadsPage(t, file, block, page, count+1)
		}

		// Heading its page is not yet the case this test is about: the heading
		// must have left the page before because its room ran out, not because
		// that page was full anyway.
		if !headingMovedForWantOfRoom(t, file, details, block) {
			continue
		}

		moved++
	}

	if moved == 0 {
		t.Fatalf("no report of the sweep of %d short-block counts moved the long block's heading to the top of a page for want of room, leaving more room than nothing under the page's last line and less than the heading and the block's first chunk need, so the sweep never reached the case this test is about",
			longDetailHeadingSweepCount)
	}
}

// headingMovedForWantOfRoom reports whether a block's heading that heads its page
// left the page before because that page's room ran out, and not because the page
// was full or because the section began there anyway: the heading follows the last
// line of the block before it on the page before, that line leaves room down to
// the body's foot, and the room it leaves is less than the heading's own band and
// the block's first chunk need, so the heading could not have been drawn under it.
// The heading's band is the one it heads its page with, measured on that page; the
// block's first chunk is the room the writer keeps under a heading for the block
// that follows it.
//
// That bound is conservative, not the room the writer needs: every move it counts
// is a real one, so it is sufficient, but a move can happen with more room than it
// allows for, so it is not necessary. The writer also keeps the 8 pt of space
// before a level-3 heading and the 3 pt a body line's baseline stands above the
// room under it, so measured from the page before's last baseline it moves the
// heading when less than about 63 pt is left. The sweep's moves that leave more
// room than the bound but less than that are therefore not counted by the guard,
// which counts 1 of its 41 steps today while others move the heading too: the 7
// steps that leave 56 pt of room.
//
// details are Resource details' lines and block is the last of its blocks, so the
// heading's index in details is what the blocks before it leave.
func headingMovedForWantOfRoom(tb testing.TB, file *testPDF, details []pdfLine, block detailBlock) bool {
	tb.Helper()

	heading := block.lines[0]
	at := len(details) - len(block.lines)

	// A heading with no line of the section before it opens the section's first
	// block: no block on the page before could have kept it.
	if at == 0 || details[at-1].Page+1 != heading.Page {
		return false
	}

	bands := bandsAtTheTopOf(file, heading.Page)
	if len(bands) != 1 {
		// checkIDHeadsPage reports the bands the heading's page draws; with no
		// one band to measure, the heading's own height is unknown here.
		return false
	}

	room := details[at-1].Y - pdfreport.BodyBottom()

	return room > 0 && room < bands[0].H+pdfreport.KeepWithHeading()
}

// idLinesOnPage returns how many of the block's lines drawn on page hold its ID:
// one for the block's heading, and one more for every time the layout draws the
// heading again on that page.
func idLinesOnPage(block detailBlock, page int) int {
	count := 0

	for _, line := range block.lines {
		if line.Page == page && squash(line.Text) == block.id {
			count++
		}
	}

	return count
}

// checkIDHeadsPage checks one page of a block headed by its ID: the page's first
// line is the ID, the page draws it once, and that line lies on one --surface-2
// band that starts at the page's top edge, where the writer draws the band of a
// heading that heads its page.
func checkIDHeadsPage(tb testing.TB, file *testPDF, block detailBlock, page, resources int) {
	tb.Helper()

	var first pdfLine

	for _, line := range block.lines {
		if line.Page == page {
			first = line

			break
		}
	}

	if got := squash(first.Text); got != block.id {
		tb.Errorf("page %d of the block of the report of %d resource(s) begins with the line %q, want its header, the ID %q: a block that continues on a new page draws its header again there (PRD #584 milestone 3, D4)",
			page+1, resources, shortened(got), shortened(block.id))
	}

	if got := idLinesOnPage(block, page); got != 1 {
		tb.Errorf("page %d of the block of the report of %d resource(s) draws the ID %d time(s), want once (PRD #584 milestone 3, D4)",
			page+1, resources, got)
	}

	if !lineIsOnABand(file, first) {
		tb.Errorf("page %d of the block of the report of %d resource(s) draws its header %q outside a --surface-2 band: the ID band is drawn again with it (PRD #584 milestone 3, D4)",
			page+1, resources, shortened(block.id))
	}

	if bands := bandsAtTheTopOf(file, page); len(bands) != 1 {
		tb.Errorf("page %d of the block of the report of %d resource(s) draws %d --surface-2 band(s) from the page's top edge, want one, the band the block's header is drawn on: a heading that heads a page draws its band once, never its own and a second one beside it (PRD #584 milestone 3, D4)",
			page+1, resources, len(bands))
	}
}

// bandsAtTheTopOf returns the --surface-2 bands that span the text width and
// start at the page's own top edge, where a Resource details heading that heads
// its page is drawn.
func bandsAtTheTopOf(file *testPDF, page int) []pdfRule {
	var bands []pdfRule

	for _, fill := range fillsAcrossTheTextWidth(file, paletteColourOf("--surface-2")) {
		if fill.Page == page && fill.Rect.Y+fill.Rect.H == pdfreport.BodyTop() {
			bands = append(bands, fill.Rect)
		}
	}

	return bands
}

// lineIsOnABand reports whether the line lies on a --surface-2 band across the
// text width, the band a Resource details block's ID is drawn on.
func lineIsOnABand(file *testPDF, line pdfLine) bool {
	band := paletteColourOf("--surface-2")

	for _, shape := range file.pages[line.Page].shapes {
		if shape.Op != "f" || shape.Fill != band || len(shape.Rects) != 1 {
			continue
		}

		rect := shape.Rects[0]
		if rect.W != pdfreport.ContentWidth() {
			continue
		}

		box := pdfBox{X: rect.X * milli, Y: rect.Y * milli, W: rect.W * milli, H: rect.H * milli}

		inside := true

		for _, run := range runsOn(file, line.Page, line.Y) {
			if !box.contains(pdfPoint{X: run.X * milli, Y: run.Y * milli}, boxSlack) {
				inside = false

				break
			}
		}

		if inside {
			return true
		}
	}

	return false
}

// boxFill is one box's fill: the page it is drawn on and its rectangle.
type boxFill struct {
	Page int
	Rect pdfRule
}

// fillsAcrossTheTextWidth returns the fills of the colour given that span the whole
// text width, in the document's order: one per page a box is drawn on.
func fillsAcrossTheTextWidth(file *testPDF, colour pdfRGB) []boxFill {
	var fills []boxFill

	for page, content := range file.pages {
		for _, shape := range content.shapes {
			if shape.Op != "f" || shape.Fill != colour || len(shape.Rects) != 1 {
				continue
			}

			rect := shape.Rects[0]
			if rect.X != pdfreport.MarginLeft() || rect.W != pdfreport.ContentWidth() {
				continue
			}

			fills = append(fills, boxFill{Page: page, Rect: rect})
		}
	}

	return fills
}

// boxSweepCount is how many resources the box page-break sweep pads its inventory
// with: one more table row moves the box down the page, so the sweep walks the box
// through every position above the bottom margin.
const boxSweepCount = 40

// TestBoxStartsANewPage pins that a box that does not fit the rest of a page but
// fits a whole page starts a new page rather than being split at the foot of one:
// the blockers box and the required-changes box are each drawn on one page, over a
// sweep that walks them past a page break (PRD #584 milestone 3, D4 and 9).
func TestBoxStartsANewPage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		colour    string
		inventory func(count int) []inventory.Resource
	}{
		{name: "the blockers box", colour: "--warn-bg", inventory: paddedBlockedResources},
		{name: "the required-changes box", colour: "--info-bg", inventory: paddedPartialResources},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			moved := 0

			for count := 0; count <= boxSweepCount; count++ {
				a := assessment.Assess(newInventory(t, sourceName, test.inventory(count)), testutil.ReportCatalog(t))

				file := checkPDFStructure(t, renderReport(t, a, analysis.ReportMeta{InventoryName: inventoryFileName}))

				fills := fillsAcrossTheTextWidth(file, paletteColourOf(test.colour))
				if len(fills) != 1 {
					t.Errorf("the report of %d resource(s) draws the box on %d page(s), want one: a box that fits a whole page starts a new page rather than splitting at the foot of one (PRD #584 milestone 3, D4 and 9)",
						count, len(fills))

					continue
				}

				// The page before the box's page, its last body line, and the room
				// that line left down to the page's foot: less than the box is tall
				// is the page break this test is about.
				fill := fills[0]
				if fill.Page == 0 {
					continue
				}

				lines := bodyLines(t, file)

				before := -1

				for index, line := range lines {
					if line.Page == fill.Page-1 {
						before = index
					}
				}

				if before < 0 {
					continue
				}

				if room := lines[before].Y - pdfreport.BodyBottom(); room > 0 && room < fill.Rect.H {
					moved++
				}
			}

			if moved == 0 {
				t.Fatalf("no case of the sweep of %d resource counts drew the box after a page the box did not fit the rest of, so the sweep never reached the page break this test is about",
					boxSweepCount)
			}
		})
	}
}

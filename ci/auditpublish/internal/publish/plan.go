package publish

import (
	"slices"
	"strconv"
	"strings"
)

// PrivateState is what the public texts say about private findings: only
// whether they exist and were handled, never how many.
type PrivateState int

// The three private states. The entry point sets the state after filing the
// draft advisories.
const (
	// PrivateNone is a run with no private finding.
	PrivateNone PrivateState = iota
	// PrivateHandled is a run whose private findings were filed as draft
	// advisories.
	PrivateHandled
	// PrivateNotFiled is a run whose private findings could not be filed.
	PrivateNotFiled
)

// line returns the state's private-findings line.
func (s PrivateState) line() (string, bool) {
	switch s {
	case PrivateNone:
		return "private findings: none", true
	case PrivateHandled:
		return "private findings: handled privately", true
	case PrivateNotFiled:
		return "private findings: not filed", true
	default:
		return "", false
	}
}

// ReportInput is what RenderReport and RenderTemplates render: the accepted
// result, the run, the private state the entry point set after filing, and
// the previous merged report, nil when this run is the first.
type ReportInput struct {
	Result   Result
	Run      Run
	Private  PrivateState
	Previous *Previous
}

// The statuses of a public finding.
const (
	statusNew   = "new"
	statusOpen  = "open"
	statusFixed = "fixed"
)

// noCell is the cell of a fixed row the run has no value for.
const noCell = "—"

// tableRow is one row of the findings or the needs-investigation table. Every
// model cell is escaped already.
type tableRow struct {
	fingerprint Fingerprint
	severity    string
	category    string
	status      string
	location    string
	scenario    string
	fix         string
}

// falsePositive is one row of the False positives table: a fingerprint and
// its reason, a table cell.
type falsePositive struct {
	fingerprint Fingerprint
	reason      string
}

// suppressedRow is one row of the Suppressed findings table: the fingerprint
// of a finding of the run a previous dismissal dropped, and its check id, one
// of the fixed vocabulary's. Nothing else of the finding reaches the report
// (issue #1071): a judged check's fingerprint leaves its rule out, so the row
// shows that a dismissal hid a finding without showing what it was.
type suppressedRow struct {
	fingerprint Fingerprint
	check       string
}

// plan is everything a run's public texts state, derived once from the input
// and rendered by RenderReport and RenderTemplates alike.
type plan struct {
	run            Run
	result         Result
	privateLine    string
	public         []tableRow
	investigation  []tableRow
	changeLines    []string
	falsePositives []falsePositive
	// suppressed lists the public findings of the run a False positives row
	// of the previous report dropped, by fingerprint then check.
	suppressed []suppressedRow
	// carried holds the fingerprints of the public rows carried open from
	// the previous report for a finding this run places private.
	carried  map[Fingerprint]bool
	coverage []string
	// total counts the kept findings placed public or needing
	// investigation; bySeverity counts them per severity.
	total      int
	bySeverity map[string]int
	previous   *Previous
	gapDays    int
}

// keptFinding is a finding that reaches the report: placed public or needing
// investigation, and not dropped as a false positive.
type keptFinding struct {
	finding     Finding
	fingerprint Fingerprint
	placement   Placement
}

// newPlan derives the plan: it validates the input, places each finding,
// drops recorded false positives, derives the statuses, the fixed rows, the
// Changes lines, the False positives rows and the coverage.
func newPlan(in ReportInput) (plan, error) {
	if err := in.Run.validate(); err != nil {
		return plan{}, err
	}

	if err := validateResult(in.Result); err != nil {
		return plan{}, err
	}

	runDate, _ := parseDate(in.Run.Date)

	p := plan{run: in.Run, result: in.Result, previous: in.Previous, bySeverity: map[string]int{}, carried: map[Fingerprint]bool{}}

	if p.previous != nil {
		if !p.previous.parsed {
			return plan{}, refusal(CheckPreviousNotRead, "previous report: not read by ParsePreviousReport")
		}

		// Unix seconds, not time.Time.Sub, which saturates at about 292
		// years: a previous report of the year 0001 gives its true gap.
		gap := runDate.Unix() - p.previous.date.Unix()

		// A previous report dated after the run is refused: NewestReport
		// would pick it on every later run and suppress the gap check.
		if gap < 0 {
			return plan{}, refusal(CheckPreviousAfterRun, "previous report: dated after the run")
		}

		// A previous report from the run's own date is refused unless its
		// run ID is below the run's own: run IDs grow with time, so an equal
		// or greater one is this run or a later one, a hand-made or a later
		// run's report merged first.
		if gap == 0 && !longerOrGreater(in.Run.ID, p.previous.runID) {
			return plan{}, refusal(CheckPreviousNotBefore, "previous report: not before the run")
		}

		p.gapDays = int(gap / secondsPerDay)
	}

	kept, found, private, err := keep(in.Result.Findings, in.Previous, &p.suppressed)
	if err != nil {
		return plan{}, err
	}

	line, ok := in.Private.line()

	switch {
	case !ok:
		return plan{}, refusal(CheckPrivateStateUnknown, "private state: not one of the three")
	case len(private) > 0 && in.Private == PrivateNone:
		return plan{}, refusal(CheckPrivateStateNone, "private state: none, but a finding is private")
	case len(private) == 0 && in.Private != PrivateNone:
		return plan{}, refusal(CheckPrivateStateSet, "private state: set, but no finding is private")
	}

	p.privateLine = line

	carriedChecks := p.rows(kept, found, private)
	p.falsePositiveRows(kept)
	p.coverageRows(kept, carriedChecks)

	return p, nil
}

// secondsPerDay turns the Unix seconds between two report dates into days.
const secondsPerDay = 24 * 60 * 60

// keep places every finding and returns the kept ones in the tables' order,
// the plain fingerprints of every finding of the run (private and dropped
// ones included: a finding the run found is no fixed one), and the check of
// each finding placed private, by its plain fingerprint. Two findings with one
// fingerprint (one check, rule, file and anchor; one check and rule for a
// global check) are refused: one fingerprint is one finding. Each public
// finding a False positives row of the previous report drops is appended to
// suppressed, which keep sorts by fingerprint then check; a private finding is
// never dropped, so never listed.
func keep(findings []Finding, previous *Previous, suppressed *[]suppressedRow) ([]keptFinding, map[Fingerprint]bool, map[Fingerprint]string, error) {
	var kept []keptFinding

	found := make(map[Fingerprint]bool, len(findings))
	first := make(map[Fingerprint]int, len(findings))
	private := map[Fingerprint]string{}

	for i, f := range findings {
		fp := PlainFingerprint(f)

		if j, seen := first[fp]; seen {
			return nil, nil, nil, invalid("findings["+strconv.Itoa(i)+"]",
				"the same fingerprint as findings["+strconv.Itoa(j)+"]"+
					" (the same check, rule, file and anchor; check, file and anchor for a judged check; check and rule alone for a global check)")
		}

		first[fp] = i
		found[fp] = true

		placement := Place(f)

		if placement.Private() {
			private[fp] = f.Check

			continue
		}

		if previous != nil && previous.isFalsePositive(fp) {
			*suppressed = append(*suppressed, suppressedRow{fingerprint: fp, check: f.Check})

			continue
		}

		kept = append(kept, keptFinding{finding: f, fingerprint: fp, placement: placement})
	}

	slices.SortFunc(*suppressed, func(a, b suppressedRow) int {
		if c := strings.Compare(string(a.fingerprint), string(b.fingerprint)); c != 0 {
			return c
		}

		return strings.Compare(a.check, b.check)
	})

	slices.SortFunc(kept, func(a, b keptFinding) int {
		return tableOrder(a.finding.Severity, a.fingerprint, b.finding.Severity, b.fingerprint)
	})

	return kept, found, private, nil
}

// rows builds both tables, the statuses and the Changes lines, and returns
// the checks of the findings it carried (ADR 0040, "The carried row"): a
// finding the previous report listed as public new or open that this run
// places private keeps its public row, open, with the previous report's
// cells byte for byte and a still-open Changes line, so the report shows
// nothing of this run's private placement. Every other previous row this run
// did not find becomes a fixed row.
func (p *plan) rows(kept []keptFinding, found map[Fingerprint]bool, private map[Fingerprint]string) map[string]bool {
	carriedChecks := map[string]bool{}
	for _, k := range kept {
		status, change := p.status(k)

		row := tableRow{
			fingerprint: k.fingerprint,
			severity:    k.finding.Severity,
			category:    k.finding.Category,
			status:      status,
			location:    TableCell(location(k.finding)),
			scenario:    TableCell(k.finding.Scenario),
			fix:         TableCell(k.finding.Fix),
		}

		p.total++
		p.bySeverity[k.finding.Severity]++

		if k.placement == PlacementInvestigation {
			p.investigation = append(p.investigation, row)

			continue
		}

		p.public = append(p.public, row)

		if change != "" {
			p.changeLines = append(p.changeLines, "- "+string(k.fingerprint)+": "+change)
		}
	}

	if p.previous == nil {
		return carriedChecks
	}

	for _, prev := range p.previous.findings {
		if check, ok := private[prev.fingerprint]; ok && prev.status != statusFixed {
			p.public = append(p.public, tableRow{
				fingerprint: prev.fingerprint,
				severity:    prev.severity,
				category:    prev.category,
				status:      statusOpen,
				location:    prev.location,
				scenario:    prev.scenario,
				fix:         prev.fix,
			})
			p.changeLines = append(p.changeLines, "- "+string(prev.fingerprint)+": still open")
			p.total++
			p.bySeverity[prev.severity]++
			p.carried[prev.fingerprint] = true
			carriedChecks[check] = true

			continue
		}

		if prev.status == statusFixed || found[prev.fingerprint] {
			continue
		}

		p.public = append(p.public, tableRow{
			fingerprint: prev.fingerprint,
			severity:    prev.severity,
			category:    prev.category,
			status:      statusFixed,
			location:    noCell,
			scenario:    noCell,
			fix:         noCell,
		})
		p.changeLines = append(p.changeLines, "- "+string(prev.fingerprint)+": fixed")
	}

	slices.SortFunc(p.public, func(a, b tableRow) int {
		return tableOrder(a.severity, a.fingerprint, b.severity, b.fingerprint)
	})
	slices.Sort(p.changeLines)

	return carriedChecks
}

// heldOpen returns the fingerprints the report holds open: every row of the
// findings or the needs-investigation table whose status is new or open and
// that no False positives row lists, and every carried row, whatever the False
// positives (ADR 0040, "The carried row": the report keeps the previous public
// row open and adds no False positives row for a finding it does not keep). A
// kept finding with a dismissal has its False positives row, so its row is not
// held open; a fixed row never is.
func (p *plan) heldOpen() map[Fingerprint]bool {
	listed := make(map[Fingerprint]bool, len(p.falsePositives))
	for _, fp := range p.falsePositives {
		listed[fp.fingerprint] = true
	}

	open := map[Fingerprint]bool{}

	for _, rows := range [][]tableRow{p.public, p.investigation} {
		for _, row := range rows {
			switch {
			case row.status == statusFixed:
			case p.carried[row.fingerprint], !listed[row.fingerprint]:
				open[row.fingerprint] = true
			}
		}
	}

	return open
}

// tableOrder is the findings tables' order: most severe first, then by
// fingerprint.
func tableOrder(severityA string, a Fingerprint, severityB string, b Fingerprint) int {
	if ra, rb := severityRank[severityA], severityRank[severityB]; ra != rb {
		return ra - rb
	}

	return strings.Compare(string(a), string(b))
}

// status derives a kept finding's status from the previous report, and the
// Changes line of a public one.
func (p *plan) status(k keptFinding) (string, string) {
	if p.previous == nil {
		return statusNew, ""
	}

	prev, inTable := p.previous.row(k.fingerprint)
	inInvestigation := p.previous.investigation[k.fingerprint]

	if k.placement == PlacementInvestigation {
		if inTable || inInvestigation {
			return statusOpen, ""
		}

		return statusNew, ""
	}

	switch {
	case inTable && prev.status == statusFixed:
		return statusOpen, "regressed"
	case inTable, inInvestigation:
		return statusOpen, "still open"
	default:
		return statusNew, ""
	}
}

// falsePositiveRows carries the previous report's rows forward unchanged, then
// adds one row for each kept finding with a dismissal whose fingerprint has no
// row yet. A private finding is never kept, so its dismissal is never written.
func (p *plan) falsePositiveRows(kept []keptFinding) {
	listed := map[Fingerprint]bool{}

	if p.previous != nil {
		for _, fp := range p.previous.falsePositives {
			p.falsePositives = append(p.falsePositives, fp)
			listed[fp.fingerprint] = true
		}
	}

	for _, k := range kept {
		if k.finding.Dismissal == "" || listed[k.fingerprint] {
			continue
		}

		p.falsePositives = append(p.falsePositives, falsePositive{
			fingerprint: k.fingerprint,
			reason:      TableCell(k.finding.Dismissal),
		})
		listed[k.fingerprint] = true
	}
}

// coverageRows derives each check's coverage, in the table's order: findings
// when it ran and a kept or a carried finding is its, run when it ran
// otherwise (its only findings private included), and not run (<why>) when it
// did not.
func (p *plan) coverageRows(kept []keptFinding, carriedChecks map[string]bool) {
	withFindings := map[string]bool{}
	for check := range carriedChecks {
		withFindings[check] = true
	}

	for _, k := range kept {
		withFindings[k.finding.Check] = true
	}

	checks := map[string]Check{}
	for _, c := range p.result.Checks {
		checks[c.ID] = c
	}

	for _, c := range checkNames {
		check := checks[c.id]

		switch {
		case !check.Ran:
			p.coverage = append(p.coverage, whyNotRun[check.NotRun])
		case withFindings[c.id]:
			p.coverage = append(p.coverage, "findings")
		default:
			p.coverage = append(p.coverage, "run")
		}
	}
}

// location is a finding's file:line, or its file when the line is 0. It is
// model text, so it reaches a table only as a table cell.
func location(f Finding) string {
	if f.Line == 0 {
		return f.File
	}

	return f.File + ":" + strconv.Itoa(f.Line)
}

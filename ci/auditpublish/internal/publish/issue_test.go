package publish_test

// The core of PR 4b's report side (PRD #175 milestone 2, "Report and triage";
// ADR 0040): the previous report's findings table as the issues' planner reads
// it, and the one issue a merged public finding is filed as. The issue holds
// the finding's location, scenario and fix and never its evidence, and every
// value the findings table's vocabulary does not name is refused.

import (
	"errors"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// issueFinding returns a previous finding of the findings table, as
// PublicFindings reads one.
func issueFinding() publish.PreviousFinding {
	return publish.PreviousFinding{
		Fingerprint: "fp-0123456789ab",
		Severity:    "low",
		Category:    "hardening",
		Status:      "new",
		Location:    "internal/cli/run.go:12",
		Scenario:    "the scenario of the finding",
		Fix:         "the fix of the finding",
		Report:      "docs/security/audits/2026-11-01-1.md",
	}
}

// issueBodyText is the body RenderIssue must write, built from the finding it
// is rendered for and the run's URL.
func issueBodyText(f publish.PreviousFinding, run publish.Run) string {
	return "Security audit finding " + string(f.Fingerprint) + ", " + f.Status + " in the scheduled security audit's report.\n" +
		"\n" +
		"Severity: " + f.Severity + "\n" +
		"Category: " + f.Category + "\n" +
		"\n" +
		"Location:\n" +
		"\n" + publish.CodeBlock(f.Location) + "\n" +
		"\n" +
		"Scenario:\n" +
		"\n" + publish.CodeBlock(f.Scenario) + "\n" +
		"\n" +
		"Recommended fix:\n" +
		"\n" + publish.CodeBlock(f.Fix) + "\n" +
		"\n" +
		"Report: " + f.Report + "\n" +
		"Run: " + run.URL() + "\n"
}

// TestRenderIssue pins one issue of a merged public finding: its title names
// the fingerprint, the category and the severity, and its body is the fixed
// text of the finding's three model cells, its report's path and the run's URL
// - never the finding's evidence.
func TestRenderIssue(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"new", "open"} {
		t.Run("a "+status+" finding", func(t *testing.T) {
			t.Parallel()

			f := issueFinding()
			f.Status = status

			run := testRun(t, testDate, testRunID)

			issue, err := publish.RenderIssue(f, run)
			if err != nil {
				t.Fatalf("RenderIssue = %v, want no error", err)
			}

			if want := "Security audit finding fp-0123456789ab: hardening (low)"; issue.Title != want {
				t.Errorf("the issue's title is %q, want %q", issue.Title, want)
			}

			if diff := cmp.Diff(issueBodyText(f, run), issue.Body); diff != "" {
				t.Errorf("the issue's body (-want +got):\n%s", diff)
			}

			wantFields := []string{
				publish.CodeBlock(f.Location),
				publish.CodeBlock(f.Scenario),
				publish.CodeBlock(f.Fix),
			}

			if diff := cmp.Diff(wantFields, issue.ModelFields); diff != "" {
				t.Errorf("the issue's model fields (-want +got):\n%s", diff)
			}

			if issue.Body != strings.TrimSuffix(issue.Body, "\n")+"\n" {
				t.Errorf("the issue's body does not end with one LF: %q", issue.Body)
			}

			for _, hidden := range []string{"the evidence", "Evidence:", "| Fingerprint |"} {
				if strings.Contains(issue.Body, hidden) || strings.Contains(issue.Title, hidden) {
					t.Errorf("the issue holds %q, want the public fields alone", hidden)
				}
			}
		})
	}
}

// TestRenderIssueRefuses pins the issue's refusals: a fingerprint, a severity,
// a category or a status outside the findings table's vocabulary is no previous
// finding, and a run NewRun refuses is no configuration.
func TestRenderIssueRefuses(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		change  func(*publish.PreviousFinding)
		run     func(t *testing.T) publish.Run
		wantErr error
	}{
		{name: "a fingerprint that is no fingerprint", change: func(f *publish.PreviousFinding) { f.Fingerprint = "fp-0123" }, wantErr: publish.ErrPreviousReport},
		{name: "a severity outside the public ones", change: func(f *publish.PreviousFinding) { f.Severity = sevMedium }, wantErr: publish.ErrPreviousReport},
		{name: "a category outside the public ones", change: func(f *publish.PreviousFinding) { f.Category = catInjection }, wantErr: publish.ErrPreviousReport},
		{name: "a status the table fixed", change: func(f *publish.PreviousFinding) { f.Status = "fixed" }, wantErr: publish.ErrPreviousReport},
		{name: "a status the table does not name", change: func(f *publish.PreviousFinding) { f.Status = "closed" }, wantErr: publish.ErrPreviousReport},
		{
			name: "a run NewRun refuses",
			run: func(*testing.T) publish.Run {
				return publish.Run{ServerURL: "http://github.com", Repository: testRepository, ID: testRunID, Date: testDate}
			},
			wantErr: publish.ErrConfig,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := issueFinding()

			if tc.change != nil {
				tc.change(&f)
			}

			run := testRun(t, testDate, testRunID)
			if tc.run != nil {
				run = tc.run(t)
			}

			issue, err := publish.RenderIssue(f, run)

			switch {
			case tc.wantErr == nil:
				if err != nil {
					t.Errorf("RenderIssue = %v, want no error", err)
				}
			case !errors.Is(err, tc.wantErr):
				t.Errorf("RenderIssue = %v, want an error wrapping %v", err, tc.wantErr)
			}

			if tc.wantErr != nil && (issue.Title != "" || issue.Body != "" || issue.ModelFields != nil) {
				t.Errorf("RenderIssue returned %+v beside its error, want nothing", issue)
			}
		})
	}
}

// TestPublicFindingsReadsTheTableBack pins the previous report's findings table
// as the planner reads it: every row in the table's order, a fixed row with no
// model text, its cells unescaped, and the report the row was read from.
func TestPublicFindingsReadsTheTableBack(t *testing.T) {
	t.Parallel()

	open := finding("G301", sevLow, true, catHardening)
	open.Scenario = "a scenario with a | pipe in it"
	open.Fix = "a fix with a `backtick` in it"

	fixed := finding("G302", sevInformational, true, catConfiguration)

	first := previousReport(t, fixtureResult(open, fixed), publish.PrivateNone, "2026-12-01", "1")

	second := renderAndParse(t, publish.ReportInput{
		Result:   fixtureResult(open),
		Run:      testRun(t, "2026-12-02", "2"),
		Private:  publish.PrivateNone,
		Previous: first,
	})

	want := []publish.PreviousFinding{
		{
			Fingerprint: publish.PlainFingerprint(open),
			Severity:    sevLow,
			Category:    catHardening,
			Status:      "open",
			Location:    open.File + ":12",
			Scenario:    open.Scenario,
			Fix:         open.Fix,
			Report:      "docs/security/audits/2026-12-02-2.md",
		},
		{
			Fingerprint: publish.PlainFingerprint(fixed),
			Severity:    sevInformational,
			Category:    catConfiguration,
			Status:      "fixed",
			Report:      "docs/security/audits/2026-12-02-2.md",
		},
	}

	if diff := cmp.Diff(want, second.PublicFindings()); diff != "" {
		t.Errorf("the public findings (-want +got):\n%s", diff)
	}
}

// TestPublicFindingsOfNoFinding pins the empty answers: no previous report and
// a previous report with no public finding.
func TestPublicFindingsOfNoFinding(t *testing.T) {
	t.Parallel()

	var noPrevious *publish.Previous
	if findings := noPrevious.PublicFindings(); findings != nil {
		t.Errorf("PublicFindings(nil) = %+v, want nothing", findings)
	}

	empty := previousReport(t, fixtureResult(), publish.PrivateNone, "2026-12-01", "1")
	if findings := empty.PublicFindings(); findings != nil {
		t.Errorf("a report with no public finding = %+v, want nothing", findings)
	}
}

// TestPublicFindingsReadsTheNoneCellAsEmpty pins the tolerated cell: a cell
// the core takes but does not write, none, is no model text.
func TestPublicFindingsReadsTheNoneCellAsEmpty(t *testing.T) {
	t.Parallel()

	open := finding("G301", sevLow, true, catHardening)

	rendered := renderReport(t, publish.ReportInput{
		Result:  fixtureResult(open),
		Run:     testRun(t, "2026-12-01", "1"),
		Private: publish.PrivateNone,
	})

	body := strings.Replace(rendered.Body, publish.CodeSpan(open.File+":12"), "none", 1)
	if body == rendered.Body {
		t.Fatalf("the report holds no location cell to replace:\n%s", rendered.Body)
	}

	previous, err := publish.ParsePreviousReport(path.Base(rendered.Path), []byte(body))
	if err != nil {
		t.Fatalf("ParsePreviousReport on the report with a none cell: %v", err)
	}

	findings := previous.PublicFindings()
	if len(findings) != 1 {
		t.Fatalf("the previous report holds %d finding(s), want 1", len(findings))
	}

	if findings[0].Location != "" {
		t.Errorf("the none cell read as %q, want the empty text", findings[0].Location)
	}
}

// TestAnchorIsNeverRendered pins behaviour 23: the anchor is model text that
// reaches no report, no template and no issue, only the digest.
func TestAnchorIsNeverRendered(t *testing.T) {
	t.Parallel()

	const marker = "jobs.zz-anchor-marker-1042"

	f := finding("g304", sevLow, true, catHardening)
	f.Anchor = marker

	in := publish.ReportInput{
		Result:  fixtureResult(f),
		Run:     testRun(t, testDate, testRunID),
		Private: publish.PrivateNone,
	}

	rendered := renderReport(t, in)
	if strings.Contains(rendered.Body, "zz-anchor-marker-1042") {
		t.Errorf("the rendered report holds the anchor marker, want it rendered nowhere")
	}

	templates, err := publish.RenderTemplates(in)
	if err != nil {
		t.Fatalf("RenderTemplates: %v", err)
	}

	for name, text := range map[string]string{
		"the branch":         templates.Branch,
		"the PR title":       templates.PRTitle,
		"the PR body":        templates.PRBody,
		"the commit message": templates.CommitMessage,
	} {
		if strings.Contains(text, "zz-anchor-marker-1042") {
			t.Errorf("%s holds the anchor marker %q, want the anchor rendered nowhere", name, text)
		}
	}

	previous, err := publish.ParsePreviousReport(path.Base(rendered.Path), []byte(rendered.Body))
	if err != nil {
		t.Fatalf("ParsePreviousReport: %v", err)
	}

	rows := previous.PublicFindings()
	if len(rows) != 1 {
		t.Fatalf("the report's public findings = %+v, want 1", rows)
	}

	issue, err := publish.RenderIssue(rows[0], in.Run)
	if err != nil {
		t.Fatalf("RenderIssue: %v", err)
	}

	if strings.Contains(issue.Title, "zz-anchor-marker-1042") || strings.Contains(issue.Body, "zz-anchor-marker-1042") {
		t.Errorf("the issue's title %q or body holds the anchor marker, want it rendered nowhere", issue.Title)
	}

	for _, field := range issue.ModelFields {
		if strings.Contains(field, "zz-anchor-marker-1042") {
			t.Errorf("the issue's model field %q holds the anchor marker, want it rendered nowhere", field)
		}
	}
}

// TestOpenFindings pins the one question the issue plan asks of the plan that
// renders this run's report: does the report still hold the previous finding
// open? A finding the result reports with no dismissal is open, one it reports
// with a dismissal (placed public, so the report writes a False positives row)
// is not, and a fingerprint the previous report itself lists under False
// positives stays closed (maintainer-merged). A finding the run places private
// is open whatever its dismissal: the report carries the previous public row
// open and adds no False positives row of its own, so a dismissal would suppress
// the issue with no trace of it in the report (ADR 0040, "The carried row";
// issue #945). A Previous that was never parsed is no previous report, so
// every one of its rows is closed: the plan refuses it, as RenderReport does
// (issue #952).
func TestOpenFindings(t *testing.T) {
	t.Parallel()

	// The finding the previous report lists, and the fingerprints the plan
	// reads on both sides.
	held := finding("G301", sevLow, true, catHardening)
	fp := publish.PlainFingerprint(held)

	// The run dismisses it, placed public: the report writes a False
	// positives row, so the dismissal is the report's own and the finding is
	// no longer open.
	dismissed := held
	dismissed.Dismissal = "the scenario reads as intended"

	// The run places it private: the report carries the previous public row
	// open, and never writes a False positives row for a finding it does not
	// keep.
	private := held
	private.Private = true

	privateDismissed := private
	privateDismissed.Dismissal = "the scenario reads as intended"

	// The run places it under needs investigation (an unconfirmed low finding
	// of a public category): the report lists it there and, without a
	// dismissal, keeps the previous row open (an issue); a dismissal adds a
	// False positives row and closes it (no issue). No fixed row is written,
	// as the run found the fingerprint.
	investigation := held
	investigation.Confirmed = false

	investigationDismissed := investigation
	investigationDismissed.Dismissal = "the scenario reads as intended"

	// The previous report whose findings table holds the finding's own new
	// row, as the run before it read: no false positive of it.
	previous := previousReport(t, fixtureResult(held), publish.PrivateNone, "2026-12-01", "1")

	if findings := previous.PublicFindings(); len(findings) != 1 || findings[0].Status != "new" {
		t.Fatalf("the previous report's public findings = %+v, want the one row new", findings)
	}

	// The previous report of a run that dismissed the finding: its findings
	// table holds the row and its False positives section lists it, as the
	// real reports do.
	listedReport := renderReport(t, publish.ReportInput{
		Result:  fixtureResult(dismissed),
		Run:     testRun(t, "2026-12-01", "1"),
		Private: publish.PrivateNone,
	})

	if text := sectionText(t, listedReport.Body, "False positives"); !strings.Contains(text, string(fp)) {
		t.Fatalf("the previous report lists no false positive %q:\n%s", fp, text)
	}

	listed, err := publish.ParsePreviousReport(path.Base(listedReport.Path), []byte(listedReport.Body))
	if err != nil {
		t.Fatalf("ParsePreviousReport(%q): %v", listedReport.Path, err)
	}

	for _, tc := range []struct {
		name     string
		previous *publish.Previous
		result   publish.Result
		want     bool
		// unparsed marks the Previous that was never parsed, which the plan
		// refuses.
		unparsed bool
	}{
		{
			name:   "no previous report",
			result: fixtureResult(held),
		},
		{
			name:     "a result without the finding",
			previous: previous,
			result:   fixtureResult(finding("G302", sevLow, true, catHardening)),
		},
		{
			name:     "held without a dismissal",
			previous: previous,
			result:   fixtureResult(held),
			want:     true,
		},
		{
			name:     "held and dismissed",
			previous: previous,
			result:   fixtureResult(dismissed),
		},
		{
			name:     "held and private",
			previous: previous,
			result:   fixtureResult(private),
			want:     true,
		},
		{
			name:     "held, private and dismissed",
			previous: previous,
			result:   fixtureResult(privateDismissed),
			want:     true,
		},
		{
			name:     "held, where the previous report lists it under false positives",
			previous: &listed,
			result:   fixtureResult(held),
		},
		{
			name:     "held privately, where the previous report lists it under false positives",
			previous: &listed,
			result:   fixtureResult(private),
			want:     true,
		},
		{
			name:     "held under needs investigation",
			previous: previous,
			result:   fixtureResult(investigation),
			want:     true,
		},
		{
			name:     "held under needs investigation and dismissed",
			previous: previous,
			result:   fixtureResult(investigationDismissed),
		},
		{
			name:     "held privately and dismissed, where the previous report lists it under false positives",
			previous: &listed,
			result:   fixtureResult(privateDismissed),
			want:     true,
		},
		{
			name:     "held under needs investigation, where the previous report lists it under false positives",
			previous: &listed,
			result:   fixtureResult(investigation),
		},
		{
			name:     "a previous report that was never parsed",
			previous: &publish.Previous{},
			result:   fixtureResult(held),
			unparsed: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// The private state the result's placements set: it changes no
			// row the plan holds open.
			state := publish.PrivateNone

			for _, f := range tc.result.Findings {
				if publish.Place(f).Private() {
					state = publish.PrivateHandled
				}
			}

			open, err := publish.OpenFindings(publish.ReportInput{
				Result:   tc.result,
				Run:      testRun(t, "2026-12-02", "2"),
				Private:  state,
				Previous: tc.previous,
			})

			// A Previous that was never parsed is refused, so the plan holds
			// none of its rows open.
			if tc.unparsed {
				if err == nil {
					t.Fatalf("OpenFindings on an unparsed previous report = %+v, want a refusal", open)
				}
			} else if err != nil {
				t.Fatalf("OpenFindings: %v", err)
			}

			got := slices.ContainsFunc(open, func(f publish.PreviousFinding) bool { return f.Fingerprint == fp })
			if got != tc.want {
				t.Errorf("OpenFindings holds %q open = %t, want %t", fp, got, tc.want)
			}
		})
	}
}

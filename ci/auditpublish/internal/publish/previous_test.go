package publish_test

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// finding builds a valid finding of the tree review, with an anchor taken
// from rule so every finding of a fixture has one: tree-review is a judged
// check, whose rule is left out of its fingerprint (issue #1067), so the
// anchor is what keeps two different rules two findings. The tree-review rule
// is a lowercase kebab slug (issue #1042), so the historical G304-style
// fixture labels are written as their lowercase slugs.
func finding(rule string, severity string, confirmed bool, category string) publish.Finding {
	slug := strings.ToLower(rule)

	return publish.Finding{
		Check:     "tree-review",
		Rule:      slug,
		File:      "internal/cli/run.go",
		Line:      12,
		Sink:      "os.Open",
		Anchor:    slug,
		Severity:  severity,
		Confirmed: confirmed,
		Category:  category,
		Scenario:  "a scenario",
		Fix:       "a fix",
	}
}

// fingerprintOf returns the plain fingerprint of f: the one every public and
// needs-investigation finding carries.
func fingerprintOf(f publish.Finding) string {
	return string(publish.PlainFingerprint(f))
}

// renderAndParse renders one run's report and reads it back as the previous
// report a later run derives from: the core's own round trip, never a report
// written by hand.
func renderAndParse(t *testing.T, in publish.ReportInput) *publish.Previous {
	t.Helper()

	rendered := renderReport(t, in)

	previous, err := publish.ParsePreviousReport(path.Base(rendered.Path), []byte(rendered.Body))
	if err != nil {
		t.Fatalf("ParsePreviousReport(%q) on the report the core rendered: %v", path.Base(rendered.Path), err)
	}

	return &previous
}

// previousReport renders result as the first report of the given run and reads
// it back.
func previousReport(t *testing.T, result publish.Result, private publish.PrivateState, date, id string) *publish.Previous {
	t.Helper()

	return renderAndParse(t, publish.ReportInput{
		Result:  result,
		Run:     testRun(t, date, id),
		Private: private,
	})
}

// TestParsePreviousReportRoundTrips pins that a report the core rendered is a
// report the core reads back: one with no finding, one with a public finding, a
// suspected one and a false positive, and one with a private finding.
func TestParsePreviousReportRoundTrips(t *testing.T) {
	t.Parallel()

	fix := finding("G304", sevLow, true, catHardening)
	fix.Dismissal = "a test fixture, not a finding"

	suspected := finding("G305", sevLow, false, catDenialOfSvc)

	secret := publish.Finding{
		Check: "history-secrets", Rule: "gitleaks:generic-api-key", File: testCommit,
		Sink: "history", Severity: sevCritical, Category: "credential exposure",
		Scenario: "a history secret", Fix: "rotate it",
	}

	tests := []struct {
		name    string
		result  publish.Result
		private publish.PrivateState
	}{
		{"the first report, with no finding", fixtureResult(), publish.PrivateNone},
		{"a public and a suspected finding, and a false positive", fixtureResult(fix, suspected), publish.PrivateNone},
		{"a private finding", fixtureResult(fix, secret), publish.PrivateHandled},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rendered := renderReport(t, publish.ReportInput{
				Result:  tc.result,
				Run:     testRun(t, testDate, testRunID),
				Private: tc.private,
			})

			name := path.Base(rendered.Path)

			previous, err := publish.ParsePreviousReport(name, []byte(rendered.Body))
			if err != nil {
				t.Errorf("ParsePreviousReport(%q) on the report the core rendered: %v", name, err)
			}

			// The name is one a later run reads as its newest report, and what
			// it reads back is a previous report that run renders from.
			if newest, ok := publish.NewestReport([]string{name, "TEMPLATE.md"}); !ok || newest != name {
				t.Errorf("NewestReport([%q, TEMPLATE.md]) = %q, %t, want %q", name, newest, ok, name)
			}

			next := renderReport(t, publish.ReportInput{
				Result:   fixtureResult(),
				Run:      testRun(t, "2026-12-03", "18422000002"),
				Private:  publish.PrivateNone,
				Previous: &previous,
			})

			if changes := sectionText(t, next.Body, "Changes since the last audit"); strings.Contains(changes, "First report.") {
				t.Errorf("a run that has a previous report reads First report. in Changes, want the previous report's lines:\n%s", changes)
			}
		})
	}
}

// TestParsePreviousReportReadsFalsePositivesBeforeSuppressed pins issue #1077
// part 6: readSuppressed checks every Suppressed findings row against the same
// report's False positives rows, so ParsePreviousReport must read False
// positives first. A report whose Suppressed findings section names the
// fingerprint of its False positives row is valid only when that order holds;
// reversing the two reads makes ParsePreviousReport refuse it.
func TestParsePreviousReportReadsFalsePositivesBeforeSuppressed(t *testing.T) {
	t.Parallel()

	public := withDismissal(vectorFinding("A"), "the fixture is not a finding")
	previous := previousReport(t, fixtureResult(public), publish.PrivateNone, "2026-10-03", "18422000001")

	inRun := public
	inRun.Dismissal = ""

	rendered := renderReport(t, publish.ReportInput{
		Result:   fixtureResult(inRun),
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateNone,
		Previous: previous,
	})

	name := path.Base(rendered.Path)
	fingerprint := fingerprintOf(public)

	suppressedRows := tableDataLines(t, rendered.Body, "Suppressed findings")
	if len(suppressedRows) != 1 || !strings.Contains(suppressedRows[0], fingerprint) {
		t.Fatalf("the rendered report holds Suppressed findings rows %q, want one holding %q:\n%s", suppressedRows, fingerprint, rendered.Body)
	}

	falsePositiveRows := tableDataLines(t, rendered.Body, "False positives")
	if len(falsePositiveRows) != 1 || !strings.Contains(falsePositiveRows[0], fingerprint) {
		t.Fatalf("the rendered report holds False positives rows %q, want one holding %q:\n%s", falsePositiveRows, fingerprint, rendered.Body)
	}

	previousOut, err := publish.ParsePreviousReport(name, []byte(rendered.Body))
	if err != nil {
		t.Fatalf("ParsePreviousReport(%q) = %v, want no error: a Suppressed findings row whose fingerprint its report's False positives row holds is valid only when ParsePreviousReport reads False positives before Suppressed findings (issue #1077 part 6)", name, err)
	}

	if _, ok := publish.NewestReport([]string{name, "TEMPLATE.md"}); !ok {
		t.Fatalf("NewestReport([%q, TEMPLATE.md]) found no report, want %q", name, name)
	}

	next, err := publish.RenderReport(publish.ReportInput{
		Result:   fixtureResult(),
		Run:      testRun(t, "2026-12-03", "18422000002"),
		Private:  publish.PrivateNone,
		Previous: &previousOut,
	})
	if err != nil {
		t.Fatalf("RenderReport on the parsed previous report: %v", err)
	}

	if changes := sectionText(t, next.Body, "Changes since the last audit"); strings.Contains(changes, "First report.") {
		t.Errorf("a run rendered from the parsed previous report reads First report. in Changes, want the previous report's lines:\n%s", changes)
	}
}

// TestParsePreviousReportRefuses pins fail-closed reading: a report the core
// cannot read exactly as it renders one, however it was tampered with, is an
// error wrapping ErrPreviousReport, and the run stops rather than forget its
// history.
func TestParsePreviousReportRefuses(t *testing.T) {
	t.Parallel()

	fix := finding("G304", sevLow, true, catHardening)
	fix.Dismissal = "a test fixture, not a finding"

	suspected := finding("G305", sevLow, false, catDenialOfSvc)

	rendered := renderReport(t, publish.ReportInput{
		Result:  fixtureResult(fix, suspected),
		Run:     testRun(t, testDate, testRunID),
		Private: publish.PrivateNone,
	})

	body := rendered.Body
	name := path.Base(rendered.Path)

	public := withDismissal(vectorFinding("A"), "the fixture is not a finding")
	publicPrevious := previousReport(t, fixtureResult(public), publish.PrivateNone, "2026-10-03", "18422000001")

	inRun := public
	inRun.Dismissal = ""

	suppressedRendered := renderReport(t, publish.ReportInput{
		Result:   fixtureResult(inRun),
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateNone,
		Previous: publicPrevious,
	})
	suppressedBody := suppressedRendered.Body
	suppressedName := path.Base(suppressedRendered.Path)
	suppressedFingerprint := fingerprintOf(public)

	suppressedRows := tableDataLines(t, suppressedBody, "Suppressed findings")
	if len(suppressedRows) != 1 {
		t.Fatalf("the rendered report holds %d Suppressed findings row(s), want 1:\n%s", len(suppressedRows), suppressedBody)
	}

	suppressedRow := suppressedRows[0]

	falsePositiveRows := tableDataLines(t, suppressedBody, "False positives")
	if len(falsePositiveRows) != 1 {
		t.Fatalf("the rendered report holds %d False positives row(s), want 1:\n%s", len(falsePositiveRows), suppressedBody)
	}

	falsePositiveRow := falsePositiveRows[0]

	tests := []struct {
		name string
		file string
		data func(*testing.T) []byte
	}{
		{
			name: "no data",
			file: name,
			data: func(*testing.T) []byte { return nil },
		},
		{
			name: "a page that is no report",
			file: name,
			data: func(*testing.T) []byte { return []byte("# Something else\n\nNo table here.\n") },
		},
		{
			name: "a name that is no report name",
			file: "TEMPLATE.md",
			data: func(*testing.T) []byte { return []byte(body) },
		},
		{
			// fp-0123456789ab is a well-formed fingerprint, so this row is
			// refused by the first report's own consistency rule: a
			// fingerprint that is none of the report's findings.
			name: "a fingerprint swapped for another",
			file: name,
			data: tampered(body, fingerprintOf(fix), "fp-0123456789ab"),
		},
		{
			// The suspected finding's cell is refused by the shape rule
			// alone: its row is in no other table of the report.
			name: "a fingerprint cell that is not a fingerprint",
			file: name,
			data: tampered(body, fingerprintOf(suspected), "fp-0123456789zz"),
		},
		{
			// The cell holds a tag character: invisible to the maintainer who
			// reviews the report, so it is no table cell the core may carry.
			name: "a model cell holding an invisible character",
			file: name,
			data: tampered(body, "` a fix `", "` a\uE0041 fix `"),
		},
		{
			// The cell holds a no-break space: it renders as the space beside
			// it, so a model can spell a token in which blank it picked.
			name: "a model cell holding a no-break space",
			file: name,
			data: tampered(body, "` a fix `", "` a\u00A0 fix `"),
		},
		{
			// The cell holds a Cyrillic a: it renders as the Latin a beside it,
			// so a model can spell a token in which alphabet it picked.
			name: "a model cell holding a lookalike letter",
			file: name,
			data: tampered(body, "` a fix `", "` a\u0430 fix `"),
		},
		{
			// The cell holds a combining acute accent: a mark with no glyph of
			// its own, so the maintainer who reviews the report reads a plain a.
			name: "a model cell holding a combining mark",
			file: name,
			data: tampered(body, "` a fix `", "` a\u0301 fix `"),
		},
		{
			// The cell holds a right single quotation mark: it renders as the
			// ASCII ' beside it, and the two are different bytes.
			name: "a model cell holding a typographic apostrophe",
			file: name,
			data: tampered(body, "` a fix `", "` a\u2019 fix `"),
		},
		{
			name: "a status cell outside the vocabulary",
			file: name,
			data: tampered(body, "| new |", "| gone |"),
		},
		{
			name: "a severity cell outside the vocabulary",
			file: name,
			data: tampered(body, "| low |", "| urgent |"),
		},
		{
			name: "a row with a cell too many",
			file: name,
			data: tampered(body, "| new |", "| new | extra |"),
		},
		{
			name: "a private-findings line outside the vocabulary",
			file: name,
			data: tampered(body, "private findings: none", "private findings: some"),
		},
		{
			name: "a heading renamed",
			file: name,
			data: tampered(body, "## Findings", "## Findings and more"),
		},
		// Issue #1071 round 2 part E: the Suppressed findings section's own
		// shape, order and consistency rules.
		{
			name: "a Suppressed findings header renamed",
			file: suppressedName,
			data: tampered(suppressedBody, "| Fingerprint | Check |", "| Fingerprint | Rule |"),
		},
		{
			name: "a Suppressed findings delimiter changed",
			file: suppressedName,
			data: tampered(suppressedBody, "| Fingerprint | Check |\n|---|---|", "| Fingerprint | Check |\n|---|"),
		},
		{
			name: "a Suppressed findings delimiter missing",
			file: suppressedName,
			data: tampered(suppressedBody, "| Fingerprint | Check |\n|---|---|", "| Fingerprint | Check |"),
		},
		{
			name: "a Suppressed findings table with no rows",
			file: suppressedName,
			data: tampered(suppressedBody, suppressedRow+"\n", ""),
		},
		{
			name: "a Suppressed findings row of one cell",
			file: suppressedName,
			data: tampered(suppressedBody, suppressedRow, "| "+suppressedFingerprint+" |"),
		},
		{
			name: "a Suppressed findings row of three cells",
			file: suppressedName,
			data: tampered(suppressedBody, suppressedRow, "| "+suppressedFingerprint+" | "+public.Check+" | extra |"),
		},
		{
			name: "a Suppressed findings fingerprint cell that is no fingerprint",
			file: suppressedName,
			data: tampered(suppressedBody, suppressedRow, "| fp-0123456789zz | "+public.Check+" |"),
		},
		{
			name: "a Suppressed findings fingerprint listed twice",
			file: suppressedName,
			data: tampered(suppressedBody, suppressedRow+"\n", suppressedRow+"\n"+suppressedRow+"\n"),
		},
		{
			name: "a Suppressed findings check cell that is no check id",
			file: suppressedName,
			data: tampered(suppressedBody, suppressedRow, "| "+suppressedFingerprint+" | no-such-check |"),
		},
		{
			name: "the Suppressed findings section before False positives",
			file: suppressedName,
			data: func(t *testing.T) []byte {
				t.Helper()

				return []byte(moveSectionBefore(t, suppressedBody, "Suppressed findings", "False positives"))
			},
		},
		{
			name: "the Suppressed findings section after Limits",
			file: suppressedName,
			data: func(t *testing.T) []byte {
				t.Helper()

				return []byte(moveSectionToEnd(t, suppressedBody, "Suppressed findings"))
			},
		},
		{
			name: "the Suppressed findings section given twice",
			file: suppressedName,
			data: func(t *testing.T) []byte {
				t.Helper()

				return []byte(duplicateSectionBefore(t, suppressedBody, "Suppressed findings", "Limits"))
			},
		},
		{
			// NEW behaviour (issue #1071 round 2 part E): a Suppressed row is
			// explained by a dismissal only when the same report's False
			// positives table holds its fingerprint; here that row names
			// another fingerprint.
			name: "a Suppressed findings fingerprint absent from False positives",
			file: suppressedName,
			data: tampered(suppressedBody, falsePositiveRow, strings.Replace(falsePositiveRow, suppressedFingerprint, flipFingerprintDigit(suppressedFingerprint), 1)),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			previous, err := publish.ParsePreviousReport(tc.file, tc.data(t))
			if err == nil {
				t.Fatalf("ParsePreviousReport(%q) returned %+v, want an error wrapping ErrPreviousReport", tc.file, previous)
			}

			if !errors.Is(err, publish.ErrPreviousReport) {
				t.Errorf("ParsePreviousReport(%q): error %v does not wrap ErrPreviousReport", tc.file, err)
			}
		})
	}
}

// TestParsePreviousReportFirstReportIsAlone pins the Changes section's
// first-report rule: First report. is the section's only line before the
// Dependencies line, so a first report carrying another line, or carrying it
// after the dependencies, is refused.
func TestParsePreviousReportFirstReportIsAlone(t *testing.T) {
	t.Parallel()

	// A first report with no dependency, so the section reads First report. and
	// then the dependencies' own line.
	first := fixtureResult()
	first.Changes.Dependencies = nil

	rendered := renderReport(t, publish.ReportInput{
		Result:  first,
		Run:     testRun(t, testDate, testRunID),
		Private: publish.PrivateNone,
	})

	body := rendered.Body
	name := path.Base(rendered.Path)

	tests := []struct {
		name string
		data func(*testing.T) []byte
	}{
		{
			name: "First report. among other lines",
			data: tampered(body, "First report.\n", "First report.\n\n- fp-0123456789ab: still open\n"),
		},
		{
			name: "First report. after the dependencies",
			data: tampered(body,
				"First report.\n\nDependencies changed since the last audit: none.",
				"Dependencies changed since the last audit: none.\n\nFirst report."),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			previous, err := publish.ParsePreviousReport(name, tc.data(t))
			if err == nil {
				t.Fatalf("ParsePreviousReport returned %+v, want an error wrapping ErrPreviousReport", previous)
			}

			if !errors.Is(err, publish.ErrPreviousReport) {
				t.Errorf("ParsePreviousReport: error %v does not wrap ErrPreviousReport", err)
			}
		})
	}
}

// sectionBlock returns body's named ## section from its heading through the
// newline that ends its last line, so a test can move or duplicate it.
func sectionBlock(t *testing.T, body, name string) string {
	t.Helper()

	head := "## " + name + "\n"
	start := strings.Index(body, head)
	if start < 0 {
		t.Fatalf("the report holds no %q section:\n%s", name, body)
	}

	rest := body[start+len(head):]
	if end := strings.Index(rest, "\n## "); end >= 0 {
		return body[start : start+len(head)+end]
	}

	return body[start:]
}

// moveSectionBefore returns body with the named section moved before
// before's heading, its content unchanged: the report's section order is what
// the parse refuses.
func moveSectionBefore(t *testing.T, body, name, before string) string {
	t.Helper()

	block := sectionBlock(t, body, name)
	moved := strings.Replace(body, block, "", 1)
	if moved == body {
		t.Fatalf("the report holds no %q section to move:\n%s", name, body)
	}

	anchor := "## " + before + "\n"
	if !strings.Contains(moved, anchor) {
		t.Fatalf("the report holds no %q section to move %q before:\n%s", before, name, moved)
	}

	return strings.Replace(moved, anchor, block+"\n"+anchor, 1)
}

// moveSectionToEnd returns body with the named section moved after the last
// section.
func moveSectionToEnd(t *testing.T, body, name string) string {
	t.Helper()

	block := sectionBlock(t, body, name)
	moved := strings.Replace(body, block, "", 1)
	if moved == body {
		t.Fatalf("the report holds no %q section to move:\n%s", name, body)
	}

	return strings.TrimRight(moved, "\n") + "\n\n" + block
}

// duplicateSectionBefore returns body with the named section given twice, its
// copy placed right before before's heading.
func duplicateSectionBefore(t *testing.T, body, name, before string) string {
	t.Helper()

	block := sectionBlock(t, body, name)
	anchor := "## " + before + "\n"
	if !strings.Contains(body, anchor) {
		t.Fatalf("the report holds no %q section to place the copy of %q before:\n%s", before, name, body)
	}

	return strings.Replace(body, anchor, block+"\n"+anchor, 1)
}

// tampered returns a reader of a rendered report with one substring replaced,
// and fails the test when the substring is not there: a row that changes
// nothing would pass whatever the core did.
func tampered(body, old, replaced string) func(*testing.T) []byte {
	return func(t *testing.T) []byte {
		t.Helper()

		if !strings.Contains(body, old) {
			t.Fatalf("the rendered report does not hold %q, so this row cannot tamper with it:\n%s", old, body)
		}

		return []byte(strings.Replace(body, old, replaced, 1))
	}
}

// TestNewestReport pins which report a run reads: the newest name in
// docs/security/audits that matches YYYY-MM-DD-<run_id>.md, ordered by its date
// and then by its run ID as a number, and no other file of the directory.
func TestNewestReport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		names []string
		want  string
		ok    bool
	}{
		{
			name:  "no name",
			names: nil,
		},
		{
			name:  "the directory holds the template and a page only",
			names: []string{"TEMPLATE.md", "README.md"},
		},
		{
			name:  "one report",
			names: []string{"2026-11-03-18422000001.md"},
			want:  "2026-11-03-18422000001.md",
			ok:    true,
		},
		{
			name:  "the newest date wins",
			names: []string{"2026-10-03-18422000009.md", "2026-11-03-18422000001.md", "2026-09-03-18422000010.md"},
			want:  "2026-11-03-18422000001.md",
			ok:    true,
		},
		{
			name:  "one date, the run ID read as a number",
			names: []string{"2026-11-03-9.md", "2026-11-03-10.md", "2026-11-03-100.md"},
			want:  "2026-11-03-100.md",
			ok:    true,
		},
		{
			name:  "a run ID of 20 digits",
			names: []string{"2026-11-03-99999999999999999999.md", "2026-11-03-18422000001.md"},
			want:  "2026-11-03-99999999999999999999.md",
			ok:    true,
		},
		{
			name:  "names the pattern does not match are ignored",
			names: []string{"2026-11-3-1.md", "2026-11-03-01.md", "2026-11-03-0.md", "2026-11-03-1.md.bak", "2026-11-03-1.MD", "audit.md"},
		},
		{
			name:  "the date is ordered as the pattern's digits",
			names: []string{"2026-13-45-1.md", "2026-01-01-2.md"},
			want:  "2026-13-45-1.md",
			ok:    true,
		},
		{
			name:  "a run ID of 21 digits does not match the pattern",
			names: []string{"2026-11-03-123456789012345678901.md", "2026-11-03-1.md"},
			want:  "2026-11-03-1.md",
			ok:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := publish.NewestReport(tc.names)
			if got != tc.want || ok != tc.ok {
				t.Errorf("NewestReport(%v) = %q, %t, want %q, %t", tc.names, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// TestReportStatus pins the status each kept finding gets from the previous
// report, and the Changes line that goes with it: new when the previous report
// did not list it, open (still open) when that report listed it as new or open,
// open (regressed) when it listed it as fixed, and a fixed row with its
// fingerprint, severity, category and status when it listed the finding and
// this run does not find it.
func TestReportStatus(t *testing.T) {
	t.Parallel()

	always := finding("G304", sevLow, true, catHardening)
	suspected := finding("G305", sevLow, false, catDenialOfSvc)

	t.Run("new when the previous report did not list it", func(t *testing.T) {
		t.Parallel()

		body := renderReport(t, publish.ReportInput{
			Result:  fixtureResult(always),
			Run:     testRun(t, testDate, testRunID),
			Private: publish.PrivateNone,
		}).Body

		if row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(always)); row[3] != "new" {
			t.Errorf("the finding's status is %q, want new", row[3])
		}
	})

	t.Run("still open when the previous report listed it as new", func(t *testing.T) {
		t.Parallel()

		previous := previousReport(t, fixtureResult(always), publish.PrivateNone, "2026-10-03", "18422000001")

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(always),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		if row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(always)); row[3] != "open" {
			t.Errorf("the finding's status is %q, want open", row[3])
		}

		if line := lineHolding(t, sectionText(t, body, "Changes since the last audit"), fingerprintOf(always)); !strings.Contains(line, "still open") {
			t.Errorf("the Changes line %q does not say still open", line)
		}
	})

	t.Run("still open when the previous report listed it as open", func(t *testing.T) {
		t.Parallel()

		first := previousReport(t, fixtureResult(always), publish.PrivateNone, "2026-09-03", "18422000001")
		second := renderAndParse(t, publish.ReportInput{
			Result:   fixtureResult(always),
			Run:      testRun(t, "2026-10-03", "18422000002"),
			Private:  publish.PrivateNone,
			Previous: first,
		})

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(always),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: second,
		}).Body

		if row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(always)); row[3] != "open" {
			t.Errorf("the finding's status is %q, want open", row[3])
		}

		if line := lineHolding(t, sectionText(t, body, "Changes since the last audit"), fingerprintOf(always)); !strings.Contains(line, "still open") {
			t.Errorf("the Changes line %q does not say still open", line)
		}
	})

	t.Run("regressed when the previous report listed it as fixed", func(t *testing.T) {
		t.Parallel()

		// The first report holds the finding, the second one does not, so the
		// second writes a fixed row, and the third finds the finding again.
		first := previousReport(t, fixtureResult(always), publish.PrivateNone, "2026-09-03", "18422000001")
		second := renderAndParse(t, publish.ReportInput{
			Result:   fixtureResult(),
			Run:      testRun(t, "2026-10-03", "18422000002"),
			Private:  publish.PrivateNone,
			Previous: first,
		})

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(always),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: second,
		}).Body

		if row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(always)); row[3] != "open" {
			t.Errorf("the finding's status is %q, want open", row[3])
		}

		if line := lineHolding(t, sectionText(t, body, "Changes since the last audit"), fingerprintOf(always)); !strings.Contains(line, "regressed") {
			t.Errorf("the Changes line %q does not say regressed", line)
		}
	})

	t.Run("a fixed row when the previous report listed it and this run does not", func(t *testing.T) {
		t.Parallel()

		previous := previousReport(t, fixtureResult(always), publish.PrivateNone, "2026-10-03", "18422000001")

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(always))

		want := []string{fingerprintOf(always), sevLow, catHardening, "fixed", "—", "—", "—"}
		if diff := diffCells(want, row); diff != "" {
			t.Errorf("the fixed row mismatch (-want +got):\n%s", diff)
		}

		if line := lineHolding(t, sectionText(t, body, "Changes since the last audit"), fingerprintOf(always)); !strings.Contains(line, "fixed") {
			t.Errorf("the Changes line %q does not say fixed", line)
		}
	})

	t.Run("a suspected finding is new, or open when either section holds it", func(t *testing.T) {
		t.Parallel()

		fresh := renderReport(t, publish.ReportInput{
			Result:  fixtureResult(suspected),
			Run:     testRun(t, testDate, testRunID),
			Private: publish.PrivateNone,
		}).Body

		if row := rowHolding(t, investigationTableOf(t, fresh), 0, fingerprintOf(suspected)); row[3] != "new" {
			t.Errorf("the suspected finding's status is %q, want new", row[3])
		}

		// The previous report listed the same finding as public: it is open,
		// and it gets no Changes line, since a suspected finding appears in its
		// status alone.
		publicPrevious := previousReport(t, fixtureResult(finding("G305", sevLow, true, catDenialOfSvc)), publish.PrivateNone, "2026-10-03", "18422000001")

		open := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(suspected),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: publicPrevious,
		}).Body

		if row := rowHolding(t, investigationTableOf(t, open), 0, fingerprintOf(suspected)); row[3] != "open" {
			t.Errorf("the suspected finding's status is %q, want open: the previous report's findings table holds it", row[3])
		}

		if changes := sectionText(t, open, "Changes since the last audit"); strings.Contains(changes, fingerprintOf(suspected)) {
			t.Errorf("the Changes section holds the suspected finding's fingerprint, want no line for it:\n%s", changes)
		}

		// The previous report listed it in its needs-investigation list: the
		// same finding is open again.
		suspectedPrevious := previousReport(t, fixtureResult(suspected), publish.PrivateNone, "2026-10-03", "18422000001")

		again := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(suspected),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: suspectedPrevious,
		}).Body

		if row := rowHolding(t, investigationTableOf(t, again), 0, fingerprintOf(suspected)); row[3] != "open" {
			t.Errorf("the suspected finding's status is %q, want open: the previous report's investigation list holds it", row[3])
		}
	})

	t.Run("a suspected finding that is gone gets no fixed row and no Changes line", func(t *testing.T) {
		t.Parallel()

		previous := previousReport(t, fixtureResult(suspected), publish.PrivateNone, "2026-10-03", "18422000001")

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		for _, row := range findingsTableOf(t, body) {
			if row[0] == fingerprintOf(suspected) {
				t.Errorf("the findings table holds the suspected finding's row %v, want none: it gets no fixed row", row)
			}
		}

		if changes := sectionText(t, body, "Changes since the last audit"); strings.Contains(changes, fingerprintOf(suspected)) {
			t.Errorf("the Changes section holds the suspected finding's fingerprint, want no line for it:\n%s", changes)
		}
	})
}

// renderAndRead renders in and reads the report back as a later run's previous
// report, returning the rendered body as well.
func renderAndRead(t *testing.T, in publish.ReportInput) (string, *publish.Previous) {
	t.Helper()

	rendered := renderReport(t, in)

	previous, err := publish.ParsePreviousReport(path.Base(rendered.Path), []byte(rendered.Body))
	if err != nil {
		t.Fatalf("ParsePreviousReport(%q) on the report the core rendered: %v", path.Base(rendered.Path), err)
	}

	return rendered.Body, &previous
}

// TestPublicFindingThatTurnsPrivate pins the one disclosure a report must not
// make: a finding the previous report listed as public new or open, which this
// run places private, keeps the previous report's public row as open, with its
// cells carried byte for byte, and gets a still-open Changes line. Nothing of
// this run's private placement reaches the report, and the Changes section never
// says no public finding changed its status.
func TestPublicFindingThatTurnsPrivate(t *testing.T) {
	t.Parallel()

	public := finding("G304", sevLow, true, catHardening)
	public.File = "internal/cli/run.go"
	public.Line = 12
	public.Scenario = "a path is read without a check"
	public.Fix = "check the path"

	// The same rule, file and sink, re-rated medium this run: a private
	// placement, and the same plain fingerprint as the public finding.
	secret := public
	secret.Severity = sevMedium
	secret.Scenario = "the private scenario marker"
	secret.Fix = "the private fix marker"

	// check asserts that body keeps the finding's row as the previous report
	// rendered it, open, and that nothing of this run's placement leaks.
	check := func(t *testing.T, body, previousBody string) {
		t.Helper()

		previousRow := rowHolding(t, findingsTableOf(t, previousBody), 0, fingerprintOf(public))

		want := []string{
			fingerprintOf(public), previousRow[1], previousRow[2], "open",
			previousRow[4], previousRow[5], previousRow[6],
		}

		if diff := diffCells(want, rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(public))); diff != "" {
			t.Errorf("the carried row mismatch (-want +got):\n%s", diff)
		}

		changes := sectionText(t, body, "Changes since the last audit")

		if !strings.Contains(changes, "- "+fingerprintOf(public)+": still open") {
			t.Errorf("the Changes section holds no still-open line for the finding:\n%s", changes)
		}

		if strings.Contains(changes, "No public finding changed its status.") {
			t.Errorf("the Changes section says no public finding changed its status, but it carried a row:\n%s", changes)
		}

		for _, private := range []string{secret.Scenario, secret.Fix, sevMedium} {
			if strings.Contains(body, private) {
				t.Errorf("the report holds %q, which is this run's private placement", private)
			}
		}
	}

	t.Run("the previous report listed it as new", func(t *testing.T) {
		t.Parallel()

		previousBody, previous := renderAndRead(t, publish.ReportInput{
			Result:  fixtureResult(public),
			Run:     testRun(t, "2026-10-03", "18422000001"),
			Private: publish.PrivateNone,
		})

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(secret),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateHandled,
			Previous: previous,
		}).Body

		check(t, body, previousBody)
	})

	t.Run("the previous report listed it as open", func(t *testing.T) {
		t.Parallel()

		firstBody, first := renderAndRead(t, publish.ReportInput{
			Result:  fixtureResult(public),
			Run:     testRun(t, "2026-09-03", "18422000001"),
			Private: publish.PrivateNone,
		})

		if row := rowHolding(t, findingsTableOf(t, firstBody), 0, fingerprintOf(public)); row[3] != "new" {
			t.Fatalf("the first report's own status is %q, want new", row[3])
		}

		previousBody, previous := renderAndRead(t, publish.ReportInput{
			Result:   fixtureResult(public),
			Run:      testRun(t, "2026-10-03", "18422000002"),
			Private:  publish.PrivateNone,
			Previous: first,
		})

		if row := rowHolding(t, findingsTableOf(t, previousBody), 0, fingerprintOf(public)); row[3] != "open" {
			t.Fatalf("the previous report's own status is %q, want open", row[3])
		}

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(secret),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateHandled,
			Previous: previous,
		}).Body

		check(t, body, previousBody)
	})
}

// TestFixedRows pins ADR 0040's fixed-row rules: a finding this run places
// private gets no fixed row, a finding this run drops as a false positive gets
// none either, and a finding the previous report listed and also dismissed,
// which this run does not find, does get one.
func TestFixedRows(t *testing.T) {
	t.Parallel()

	public := finding("G304", sevLow, true, catHardening)
	public.File = "internal/cli/run.go"
	public.Line = 12
	public.Scenario = "a path is read without a check"
	public.Fix = "check the path"

	t.Run("a finding placed private this run gets no fixed row", func(t *testing.T) {
		t.Parallel()

		_, previous := renderAndRead(t, publish.ReportInput{
			Result:  fixtureResult(public),
			Run:     testRun(t, "2026-10-03", "18422000001"),
			Private: publish.PrivateNone,
		})

		secret := public
		secret.Severity = sevMedium

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(secret),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateHandled,
			Previous: previous,
		}).Body

		if row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(public)); row[3] != "open" {
			t.Errorf("the finding's status is %q, want open: a private placement gets no fixed row", row[3])
		}

		if changes := sectionText(t, body, "Changes since the last audit"); strings.Contains(changes, "- "+fingerprintOf(public)+": fixed") {
			t.Errorf("the Changes section marks the private finding fixed:\n%s", changes)
		}
	})

	t.Run("a finding dropped as a false positive gets no fixed row", func(t *testing.T) {
		t.Parallel()

		dismissed := public
		dismissed.Dismissal = "a test fixture, not a finding"

		_, previous := renderAndRead(t, publish.ReportInput{
			Result:  fixtureResult(dismissed),
			Run:     testRun(t, "2026-10-03", "18422000001"),
			Private: publish.PrivateNone,
		})

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(dismissed),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		if holdsRow(findingsTableOf(t, body), fingerprintOf(public)) || holdsRow(investigationTableOf(t, body), fingerprintOf(public)) {
			t.Errorf("a findings table holds the dropped finding, want it dropped:\n%s", body)
		}

		if !holdsRow(tableOf(t, body, "False positives"), fingerprintOf(public)) {
			t.Errorf("the False positives table does not carry the previous report's row:\n%s", body)
		}

		if changes := sectionText(t, body, "Changes since the last audit"); strings.Contains(changes, fingerprintOf(public)) {
			t.Errorf("the Changes section holds a line for the dropped finding:\n%s", changes)
		}
	})

	t.Run("a finding listed and dismissed, not found this run, gets a fixed row", func(t *testing.T) {
		t.Parallel()

		dismissed := public
		dismissed.Dismissal = "a test fixture, not a finding"

		// The first report holds the finding in both tables: it is public, and
		// its dismissal adds a False positives row.
		previousBody, previous := renderAndRead(t, publish.ReportInput{
			Result:  fixtureResult(dismissed),
			Run:     testRun(t, "2026-10-03", "18422000001"),
			Private: publish.PrivateNone,
		})

		if !holdsRow(tableOf(t, previousBody, "False positives"), fingerprintOf(public)) {
			t.Fatalf("the previous report holds no False positives row for the finding:\n%s", previousBody)
		}

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		want := []string{fingerprintOf(public), sevLow, catHardening, "fixed", "—", "—", "—"}
		if diff := diffCells(want, rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(public))); diff != "" {
			t.Errorf("the fixed row mismatch (-want +got):\n%s", diff)
		}

		if changes := sectionText(t, body, "Changes since the last audit"); !strings.Contains(changes, "- "+fingerprintOf(public)+": fixed") {
			t.Errorf("the Changes section holds no fixed line for the finding:\n%s", changes)
		}
	})
}

// TestFalsePositives pins the drop and the section: a public or
// needs-investigation finding whose plain fingerprint is a row of the previous
// report's False positives section counts nowhere, the previous rows are
// carried forward unchanged, a kept public finding with a dismissal adds a row,
// and a private finding's dismissal is never written.
func TestFalsePositives(t *testing.T) {
	t.Parallel()

	dismissed := finding("G304", sevLow, true, catHardening)
	dismissed.Dismissal = "a test fixture, not a finding"

	secret := finding("G308", sevMedium, true, catDependency)
	secret.Dismissal = "the advisory is closed"

	t.Run("a dismissed finding is carried forward and drops the finding", func(t *testing.T) {
		t.Parallel()

		previous := previousReport(t, fixtureResult(dismissed), publish.PrivateNone, "2026-10-03", "18422000001")

		in := publish.ReportInput{
			Result:   fixtureResult(dismissed),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}

		body := renderReport(t, in).Body

		for _, row := range findingsTableOf(t, body) {
			if row[0] == fingerprintOf(dismissed) {
				t.Errorf("the findings table holds the dropped finding's row %v, want none", row)
			}
		}

		if findings := strings.Join(sectionOf(t, body, "Findings").Lines, "\n"); !strings.Contains(findings, "No public findings.") {
			t.Errorf("the Findings section does not read No public findings., want the dropped finding counted nowhere:\n%s", findings)
		}

		// Its check reports run, not findings: a dropped finding is no public
		// finding.
		coverage := rowHolding(t, tableOf(t, body, "Coverage"), 0, "The security-audit checklist on the whole tree")
		if coverage[1] != "run" {
			t.Errorf("the dropped finding's check reports %q, want run", coverage[1])
		}

		// The row the previous report holds is carried forward with its reason.
		row := rowHolding(t, tableOf(t, body, "False positives"), 0, fingerprintOf(dismissed))
		if row[1] != "` a test fixture, not a finding `" {
			t.Errorf("the carried-forward row reads %q, want the previous report's reason", row[1])
		}

		// The total counts it nowhere.
		templates, err := publish.RenderTemplates(in)
		if err != nil {
			t.Fatalf("RenderTemplates: %v", err)
		}

		if !strings.Contains(templates.PRBody, "Public findings: 0") {
			t.Errorf("the pull request body does not say Public findings: 0, want the dropped finding counted nowhere:\n%s", templates.PRBody)
		}
	})

	t.Run("a suspected finding is dropped too, and a new dismissal adds a row", func(t *testing.T) {
		t.Parallel()

		settled := finding("G306", sevLow, false, catDenialOfSvc)
		settled.Dismissal = "the input is a constant"

		fresh := finding("G307", sevLow, true, catConfiguration)
		fresh.Dismissal = "by design, the path is a test fixture"

		previous := previousReport(t, fixtureResult(settled), publish.PrivateNone, "2026-10-03", "18422000001")

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(settled, fresh),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		if rows := investigationTableOf(t, body); holdsRow(rows, fingerprintOf(settled)) {
			t.Errorf("the investigation table holds the dropped suspected finding, want none: %v", rows)
		}

		falsePositives := tableOf(t, body, "False positives")

		if carried := rowHolding(t, falsePositives, 0, fingerprintOf(settled)); carried[1] != "` the input is a constant `" {
			t.Errorf("the carried-forward row reads %q, want the previous report's reason", carried[1])
		}

		if added := rowHolding(t, falsePositives, 0, fingerprintOf(fresh)); added[1] != "` by design, the path is a test fixture `" {
			t.Errorf("the new row reads %q, want the model's dismissal", added[1])
		}

		if len(falsePositives) != 3 {
			t.Errorf("the False positives table holds %d rows besides its header, want the carried-forward row and the new one", len(falsePositives)-1)
		}
	})

	t.Run("a private finding's dismissal is never written", func(t *testing.T) {
		t.Parallel()

		fresh := finding("G307", sevLow, true, catConfiguration)
		fresh.Dismissal = "by design, the path is a test fixture"

		previous := previousReport(t, fixtureResult(dismissed), publish.PrivateNone, "2026-10-03", "18422000001")

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(fresh, secret),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateHandled,
			Previous: previous,
		}).Body

		falsePositives := tableOf(t, body, "False positives")

		for _, row := range falsePositives {
			if row[0] == fingerprintOf(secret) {
				t.Errorf("the False positives table holds the private finding's row %v, want none", row)
			}

			if strings.Contains(strings.Join(row, " "), "the advisory is closed") {
				t.Errorf("the False positives table holds the private finding's dismissal: %v", row)
			}
		}

		if !holdsRow(falsePositives, fingerprintOf(fresh)) {
			t.Errorf("the False positives table holds no row for the kept public finding: %v", falsePositives)
		}

		if !holdsRow(falsePositives, fingerprintOf(dismissed)) {
			t.Errorf("the False positives table does not carry the previous report's row forward: %v", falsePositives)
		}
	})
}

// TestSuppressedFindings pins the Suppressed findings section of the report
// (issue #1071): when a dismissal in the previous report drops a finding in
// this run, the report lists that finding, once per suppressed finding, with
// its fingerprint and its check id only, in a table after False positives and
// before Limits, sorted by fingerprint then check. A judged check leaves its
// rule out of its fingerprint (issue #1067), so a dismissal for one rule also
// drops and lists a finding of another rule at the same check, file and
// anchor, with neither rule in the section; two findings with one fingerprint
// in a single run are still refused. A private finding is never dropped and
// never listed, and no rule, file, anchor, scenario, fix or dismissal reason
// of a suppressed or private finding appears in the section. When nothing is
// suppressed, the report has no Suppressed findings section at all.
func TestSuppressedFindings(t *testing.T) {
	t.Parallel()

	public := withDismissal(vectorFinding("A"), "the fixture is not a finding")
	previousWithPublic := previousReport(t, fixtureResult(public), publish.PrivateNone, "2026-10-03", "18422000001")

	t.Run("a suppressed public finding is listed with its fingerprint and check only", func(t *testing.T) {
		t.Parallel()

		reworded := public
		reworded.Dismissal = ""
		reworded.Sink = "contains()"
		reworded.Line = 514
		reworded.Scenario = "a suppressed scenario marker"
		reworded.Fix = "a suppressed fix marker"

		if fingerprintOf(reworded) != fingerprintOf(public) {
			t.Fatalf("the reworded finding has fingerprint %q, want %q: the sink, line, scenario and fix are no fingerprint input", fingerprintOf(reworded), fingerprintOf(public))
		}

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(reworded),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previousWithPublic,
		}).Body

		wantSections := []string{
			"Summary",
			"Scope",
			"Findings",
			"Private findings",
			"Coverage",
			"Changes since the last audit",
			"False positives",
			"Suppressed findings",
			"Limits",
		}

		if diff := cmp.Diff(wantSections, reportSectionNames(t, body)); diff != "" {
			t.Errorf("the report's sections mismatch (-want +got):\n%s", diff)
		}

		rows := tableOf(t, body, "Suppressed findings")
		if diff := cmp.Diff([]string{"Fingerprint", "Check"}, rows[0]); diff != "" {
			t.Errorf("the Suppressed findings table's header mismatch (-want +got):\n%s", diff)
		}

		wantRows := [][]string{{fingerprintOf(public), "workflows"}}
		if diff := cmp.Diff(wantRows, rows[1:]); diff != "" {
			t.Errorf("the Suppressed findings table mismatch (-want +got):\n%s", diff)
		}

		section := sectionText(t, body, "Suppressed findings")
		for _, marker := range []string{
			public.Rule,
			public.File,
			public.Anchor,
			reworded.Sink,
			reworded.Scenario,
			reworded.Fix,
			public.Dismissal,
		} {
			if strings.Contains(section, marker) {
				t.Errorf("the Suppressed findings section holds %q, want only the fingerprint and the check id:\n%s", marker, section)
			}
		}

		if _, err := publish.ParsePreviousReport(path.Base(testReportPath), []byte(body)); err != nil {
			t.Errorf("ParsePreviousReport on a report with a Suppressed findings section: %v", err)
		}
	})

	t.Run("a judged dismissal suppresses a finding with another rule at the same check, file and anchor and lists it", func(t *testing.T) {
		t.Parallel()

		ruleA := finding("temporary-ruleset-bypass", sevLow, true, catSupplyChain)
		ruleA.Check = "supply-chain"
		ruleA.File = "docs/dev-environment.md"
		ruleA.Anchor = "run"

		ruleB := ruleA
		ruleB.Rule = "temporary-bypass-actor"

		if fingerprintOf(ruleA) != fingerprintOf(ruleB) {
			t.Fatalf("the supply-chain findings with different rules have fingerprints %q and %q, want one: a judged check leaves its rule out", fingerprintOf(ruleA), fingerprintOf(ruleB))
		}

		dismissed := withDismissal(ruleA, "the fixture is not a finding")
		previous := previousReport(t, fixtureResult(dismissed), publish.PrivateNone, "2026-10-03", "18422000001")

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(ruleB),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		rows := tableOf(t, body, "Suppressed findings")
		wantRows := [][]string{{fingerprintOf(ruleB), "supply-chain"}}
		if diff := cmp.Diff(wantRows, rows[1:]); diff != "" {
			t.Errorf("the Suppressed findings table mismatch (-want +got):\n%s", diff)
		}

		if holdsRow(findingsTableOf(t, body), fingerprintOf(ruleB)) {
			t.Errorf("the findings table holds the suppressed supply-chain finding %q, want none", fingerprintOf(ruleB))
		}

		section := sectionText(t, body, "Suppressed findings")
		for _, rule := range []string{ruleA.Rule, ruleB.Rule} {
			if strings.Contains(section, rule) {
				t.Errorf("the Suppressed findings section holds the rule %q, want only the fingerprint and the check id:\n%s", rule, section)
			}
		}

		if _, err := publish.ParsePreviousReport(path.Base(testReportPath), []byte(body)); err != nil {
			t.Errorf("ParsePreviousReport on a report with a Suppressed findings section: %v", err)
		}
	})

	t.Run("two same-fingerprint findings in one run are still refused", func(t *testing.T) {
		t.Parallel()

		first := finding("temporary-ruleset-bypass", sevLow, true, catSupplyChain)
		first.Check = "supply-chain"
		first.File = "docs/dev-environment.md"
		first.Anchor = "run"

		second := first
		second.Rule = "temporary-bypass-actor"

		if fingerprintOf(first) != fingerprintOf(second) {
			t.Fatalf("the two supply-chain findings have fingerprints %q and %q, want one", fingerprintOf(first), fingerprintOf(second))
		}

		rendered, err := publish.RenderReport(publish.ReportInput{
			Result:  fixtureResult(first, second),
			Run:     testRun(t, testDate, testRunID),
			Private: publish.PrivateNone,
		})
		if err == nil {
			t.Fatalf("RenderReport returned %q, want the duplicate fingerprint refused", rendered.Body)
		}

		if !errors.Is(err, publish.ErrResultInvalid) {
			t.Errorf("RenderReport: error %v does not wrap ErrResultInvalid", err)
		}

		want := "findings[1]: the same fingerprint as findings[0] (the same check, rule, file and anchor; check, file and anchor for a judged check; check and rule alone for a global check)"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("RenderReport: error %q does not state %q", err.Error(), want)
		}
	})

	t.Run("two suppressed findings are listed once each sorted by fingerprint then check", func(t *testing.T) {
		t.Parallel()

		a := withDismissal(vectorFinding("A"), "the fixture is not a finding")
		d := withDismissal(vectorFinding("D"), "the fixture is not a finding")

		previous := previousReport(t, fixtureResult(a, d), publish.PrivateNone, "2026-10-03", "18422000001")

		inRunA := a
		inRunA.Dismissal = ""
		inRunD := d
		inRunD.Dismissal = ""

		first, second := inRunA, inRunD
		if fingerprintOf(first) < fingerprintOf(second) {
			first, second = second, first
		}

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(first, second),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		rows := tableOf(t, body, "Suppressed findings")
		wantRows := [][]string{
			{fingerprintOf(second), second.Check},
			{fingerprintOf(first), first.Check},
		}
		if diff := cmp.Diff(wantRows, rows[1:]); diff != "" {
			t.Errorf("the Suppressed findings table mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("a private finding is never listed and its detail never appears", func(t *testing.T) {
		t.Parallel()

		reworded := public
		reworded.Dismissal = ""

		private := finding("private-rule-marker", sevMedium, true, catInjection)
		private.File = "internal/cli/private-file-marker.go"
		private.Sink = "private-sink-marker"
		private.Scenario = "the private scenario marker"
		private.Fix = "the private fix marker"
		private.Evidence = "the private evidence marker"
		private.Dismissal = "the private dismissal marker"
		private.Private = true

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(reworded, private),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateHandled,
			Previous: previousWithPublic,
		}).Body

		rows := tableOf(t, body, "Suppressed findings")
		wantRows := [][]string{{fingerprintOf(public), "workflows"}}
		if diff := cmp.Diff(wantRows, rows[1:]); diff != "" {
			t.Errorf("the Suppressed findings table mismatch (-want +got):\n%s", diff)
		}

		if holdsRow(rows, fingerprintOf(private)) {
			t.Errorf("the Suppressed findings table lists the private finding %q, want none", fingerprintOf(private))
		}

		for _, marker := range []string{
			private.Rule,
			private.File,
			private.Anchor,
			private.Sink,
			private.Scenario,
			private.Fix,
			private.Evidence,
			private.Dismissal,
		} {
			if strings.Contains(body, marker) {
				t.Errorf("the report holds %q, detail of the private finding, want none", marker)
			}
		}
	})

	t.Run("no suppression has no Suppressed findings section", func(t *testing.T) {
		t.Parallel()

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(vectorFinding("D")),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previousWithPublic,
		}).Body

		wantSections := []string{
			"Summary",
			"Scope",
			"Findings",
			"Private findings",
			"Coverage",
			"Changes since the last audit",
			"False positives",
			"Limits",
		}

		if diff := cmp.Diff(wantSections, reportSectionNames(t, body)); diff != "" {
			t.Errorf("the report's sections mismatch (-want +got):\n%s", diff)
		}

		if !holdsRow(tableOf(t, body, "False positives"), fingerprintOf(public)) {
			t.Errorf("the False positives table does not carry the previous dismissal forward: %v", tableOf(t, body, "False positives"))
		}

		if _, err := publish.ParsePreviousReport(path.Base(testReportPath), []byte(body)); err != nil {
			t.Errorf("ParsePreviousReport on an old report without a Suppressed findings section: %v", err)
		}
	})

	t.Run("a dismissed finding that turns private is neither dropped nor listed", func(t *testing.T) {
		t.Parallel()

		a := vectorFinding("A")
		previous, _ := previousWithFalsePositiveOnly(t, withDismissal(a, "the fixture is not a finding"))

		private := a
		private.Private = true

		rendered := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(private),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateHandled,
			Previous: previous,
		})
		body := rendered.Body

		for _, name := range reportSectionNames(t, body) {
			if name == "Suppressed findings" {
				t.Errorf("the report holds a Suppressed findings section for a private finding dismissed in the previous report, want none:\n%s", body)
			}
		}

		if holdsRow(findingsTableOf(t, body), fingerprintOf(private)) {
			t.Errorf("the findings table lists the private finding %q, want none", fingerprintOf(private))
		}

		if summary := sectionText(t, body, "Summary"); !strings.Contains(summary, "- private findings: handled privately") {
			t.Errorf("the Summary does not record the private finding as handled privately: the previous dismissal neither dropped it nor hid it:\n%s", summary)
		}

		if rendered.PublicTotal != 0 {
			t.Errorf("the report's public total is %d, want 0: the private finding is no public finding", rendered.PublicTotal)
		}
	})

	t.Run("a Suppressed row never acts as a dismissal", func(t *testing.T) {
		t.Parallel()

		a := vectorFinding("A")
		previous := previousReport(t, fixtureResult(withDismissal(a, "the fixture is not a finding")), publish.PrivateNone, "2026-10-03", "18422000001")

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(a),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		if _, err := publish.ParsePreviousReport(path.Base(testReportPath), []byte(body)); err != nil {
			t.Fatalf("ParsePreviousReport on the report with a Suppressed row also in False positives: %v", err)
		}

		falsePositives := sectionBlock(t, body, "False positives")
		without := strings.Replace(body, falsePositives, "## False positives\n\nNone.\n\n", 1)
		if without == body {
			t.Fatalf("the report's False positives section was not replaced:\n%s", body)
		}

		parsed, err := publish.ParsePreviousReport(path.Base(testReportPath), []byte(without))
		if err == nil {
			t.Fatalf("ParsePreviousReport on the report whose Suppressed row's fingerprint is not in False positives returned %+v, want an error wrapping ErrPreviousReport: a Suppressed row is no dismissal, so rule 2 refuses it", parsed)
		}

		if !errors.Is(err, publish.ErrPreviousReport) {
			t.Errorf("ParsePreviousReport: error %v does not wrap ErrPreviousReport", err)
		}
	})
}

// reportSectionNames returns the names of the report's ## sections, in order.
func reportSectionNames(t *testing.T, body string) []string {
	t.Helper()

	sections := parseSections(t, body)
	names := make([]string, 0, len(sections))

	for _, s := range sections {
		names = append(names, s.Name)
	}

	return names
}

// holdsRow reports whether a row of rows holds fingerprint in its first cell.
func holdsRow(rows [][]string, fingerprint string) bool {
	for _, row := range rows {
		if len(row) > 0 && row[0] == fingerprint {
			return true
		}
	}

	return false
}

// diffCells returns a readable difference between two table rows.
func diffCells(want, got []string) string {
	if len(want) != len(got) {
		return fmt.Sprintf("want %q, got %q", strings.Join(want, " | "), strings.Join(got, " | "))
	}

	var b strings.Builder

	for i := range want {
		if want[i] != got[i] {
			fmt.Fprintf(&b, "  cell %d: want %q, got %q\n", i, want[i], got[i])
		}
	}

	return b.String()
}

// falsePositivePreviousName is the name of the report
// previousWithFalsePositiveOnly renders: the second run's report, which carries
// the dismissed finding's False positives row and no findings row for it.
const falsePositivePreviousName = "2026-10-04-18422000002.md"

// previousWithFalsePositiveOnly renders a first report in which f is public and
// dismissed, then the next run in which the dismissal drops f, and reads that
// second report back: the False positives section holds f's fingerprint and
// reason, and the findings table does not hold f.
func previousWithFalsePositiveOnly(t *testing.T, f publish.Finding) (*publish.Previous, string) {
	t.Helper()

	first := previousReport(t, fixtureResult(f), publish.PrivateNone, "2026-10-03", "18422000001")

	body, second := renderAndRead(t, publish.ReportInput{
		Result:   fixtureResult(f),
		Run:      testRun(t, "2026-10-04", "18422000002"),
		Private:  publish.PrivateNone,
		Previous: first,
	})

	return second, body
}

// tableDataLines returns the raw data lines of named section's table, the
// header and delimiter rows left out.
func tableDataLines(t *testing.T, body, name string) []string {
	t.Helper()

	var out []string

	rows := 0
	for _, line := range sectionOf(t, body, name).Lines {
		if !strings.HasPrefix(line, "|") {
			continue
		}

		rows++
		if rows <= 2 {
			continue
		}

		out = append(out, line)
	}

	return out
}

// withDismissal returns f with a dismissal reason of its own.
func withDismissal(f publish.Finding, reason string) publish.Finding {
	f.Dismissal = reason

	return f
}

// flipFingerprintDigit returns a well-formed fingerprint differing from fp in
// its last hex digit.
func flipFingerprintDigit(fp string) string {
	repl := "0"
	if strings.HasSuffix(fp, "0") {
		repl = "1"
	}

	return fp[:len(fp)-1] + repl
}

// TestDismissedFindingStaysDroppedAcrossRewording pins behaviour 13 and security
// property 2: a merged False positives row drops the same finding after its
// sink, line, scenario and fix are reworded, and the row is carried unchanged.
func TestDismissedFindingStaysDroppedAcrossRewording(t *testing.T) {
	t.Parallel()

	a := vectorFinding("A")
	previous, previousBody := previousWithFalsePositiveOnly(t, withDismissal(a, "the fixture is not a finding"))

	reworded := a
	reworded.Sink = "contains()"
	reworded.Line = 514
	reworded.Scenario = "the reworded scenario"
	reworded.Fix = "the reworded fix"
	reworded.Severity = sevLow
	reworded.Category = catConfiguration
	reworded.Confirmed = true

	in := publish.ReportInput{
		Result:   fixtureResult(reworded),
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateNone,
		Previous: previous,
	}

	rendered := renderReport(t, in)
	body := rendered.Body

	if holdsRow(findingsTableOf(t, body), fingerprintOf(a)) {
		t.Errorf("the findings table holds the dismissed finding, want it dropped")
	}

	if holdsRow(investigationTableOf(t, body), fingerprintOf(a)) {
		t.Errorf("the needs-investigation table holds the dismissed finding, want it dropped")
	}

	if rendered.PublicTotal != 0 {
		t.Errorf("the report's public total is %d, want 0: the dismissed finding counts nowhere", rendered.PublicTotal)
	}

	if summary := sectionText(t, body, "Summary"); !strings.Contains(summary, "- Public findings: 0") || !strings.Contains(summary, "- Listed under needs investigation: 0") {
		t.Errorf("the Summary does not count the dismissed finding nowhere:\n%s", summary)
	}

	if findings := sectionText(t, body, "Findings"); !strings.Contains(findings, "No public findings.") {
		t.Errorf("the Findings section does not read No public findings.:\n%s", findings)
	}

	templates, err := publish.RenderTemplates(in)
	if err != nil {
		t.Fatalf("RenderTemplates: %v", err)
	}

	if !strings.Contains(templates.PRBody, "Public findings: 0") {
		t.Errorf("the pull request body does not count the dismissed finding nowhere:\n%s", templates.PRBody)
	}

	prevLines := tableDataLines(t, previousBody, "False positives")
	gotLines := tableDataLines(t, body, "False positives")

	if len(prevLines) != 1 {
		t.Fatalf("the previous report holds %d False positives row(s), want 1: %v", len(prevLines), prevLines)
	}

	if len(gotLines) != 1 || gotLines[0] != prevLines[0] {
		t.Errorf("the False positives table holds %v, want the previous row %q carried unchanged", gotLines, prevLines[0])
	}
}

// TestUnchangedOpenFindingStaysOpen pins behaviour 14: a previous new row and
// this run's reworded finding get the open status and the still-open Changes
// line, and no fixed row.
func TestUnchangedOpenFindingStaysOpen(t *testing.T) {
	t.Parallel()

	a := vectorFinding("A")
	previous := previousReport(t, fixtureResult(a), publish.PrivateNone, "2026-10-03", "18422000001")

	reworded := a
	reworded.Sink = "contains()"
	reworded.Line = 514
	reworded.Scenario = "a reworded scenario"

	body := renderReport(t, publish.ReportInput{
		Result:   fixtureResult(reworded),
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateNone,
		Previous: previous,
	}).Body

	rows := findingsTableOf(t, body)
	if len(rows) != 2 {
		t.Fatalf("the findings table holds %d row(s) besides its header, want the one finding: %v", len(rows)-1, rows)
	}

	row := rowHolding(t, rows, 0, fingerprintOf(a))
	if row[3] != "open" {
		t.Errorf("the finding's status is %q, want open", row[3])
	}

	changes := sectionText(t, body, "Changes since the last audit")
	if !strings.Contains(changes, "- "+fingerprintOf(a)+": still open") {
		t.Errorf("the Changes section holds no still-open line for %s:\n%s", fingerprintOf(a), changes)
	}

	for _, r := range rows[1:] {
		if r[3] == "fixed" {
			t.Errorf("the findings table holds a fixed row %v, want none", r)
		}
	}
}

// TestDismissalDropsNoOtherFinding pins behaviour 15 and property 1: a False
// positives row drops only the finding with the same check, rule, file and
// anchor.
func TestDismissalDropsNoOtherFinding(t *testing.T) {
	t.Parallel()

	a := vectorFinding("A")
	previous, _ := previousWithFalsePositiveOnly(t, withDismissal(a, "the fixture is not a finding"))

	withAnchor := a
	withAnchor.Anchor = "jobs.other"

	withRule := a
	withRule.Rule = "zizmor:template-injection"

	withFile := a
	withFile.File = ".github/workflows/release.yml"

	withCheck := a
	withCheck.Check = "supply-chain"
	withCheck.Rule = "obfuscation"

	for _, tc := range []struct {
		name    string
		finding publish.Finding
	}{
		{"another anchor", withAnchor},
		{"another rule", withRule},
		{"another file", withFile},
		{"another check", withCheck},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if fingerprintOf(tc.finding) == fingerprintOf(a) {
				t.Fatalf("%s has the same fingerprint %q as A: the fixture cannot show the dismissal keeps it", tc.name, fingerprintOf(a))
			}

			body := renderReport(t, publish.ReportInput{
				Result:   fixtureResult(tc.finding),
				Run:      testRun(t, testDate, testRunID),
				Private:  publish.PrivateNone,
				Previous: previous,
			}).Body

			row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(tc.finding))
			if row[3] != "new" {
				t.Errorf("%s is %q, want new: the dismissal drops no other finding", tc.name, row[3])
			}

			if !holdsRow(tableOf(t, body, "False positives"), fingerprintOf(a)) {
				t.Errorf("%s: the False positives table does not carry A's row", tc.name)
			}
		})
	}

	// A judged check's rule is left out of its fingerprint (issue #1067), so a
	// False positives row for one supply-chain check, file and anchor also drops
	// a later finding with another rule at that same check, file and anchor: the
	// documented trade-off of leaving a judged rule out. A finding at another
	// anchor keeps its fingerprint and stays.
	t.Run("a judged check's dismissal drops another rule at the same anchor but keeps another anchor", func(t *testing.T) {
		t.Parallel()

		supply := finding("temporary-ruleset-bypass", sevLow, true, catSupplyChain)
		supply.Check = "supply-chain"
		supply.File = "docs/dev-environment.md"
		supply.Anchor = "run"

		previous, _ := previousWithFalsePositiveOnly(t, withDismissal(supply, "the fixture is not a finding"))

		otherRule := supply
		otherRule.Rule = "temporary-bypass-actor"

		otherAnchor := supply
		otherAnchor.Anchor = "another"

		if fingerprintOf(otherRule) != fingerprintOf(supply) {
			t.Fatalf("the supply-chain finding with another rule has fingerprint %q, want %q: a judged check leaves its rule out", fingerprintOf(otherRule), fingerprintOf(supply))
		}

		if fingerprintOf(otherAnchor) == fingerprintOf(supply) {
			t.Fatalf("the supply-chain finding at another anchor has the same fingerprint %q, want another: a judged check keeps its anchor", fingerprintOf(otherAnchor))
		}

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(otherRule, otherAnchor),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		rows := findingsTableOf(t, body)
		if holdsRow(rows, fingerprintOf(supply)) {
			t.Errorf("the findings table holds the other-rule supply-chain finding %q, want it dropped by the dismissal row for the same check, file and anchor: that is the documented trade-off of leaving a judged check's rule out of its fingerprint", fingerprintOf(supply))
		}

		if len(rows) != 2 {
			t.Errorf("the findings table holds %d row(s), want the header and the finding at another anchor: %v", len(rows), rows)
		}

		row := rowHolding(t, rows, 0, fingerprintOf(otherAnchor))
		if row[3] != "new" {
			t.Errorf("the finding at another anchor is %q, want new: a judged check's dismissal drops no finding at another anchor", row[3])
		}

		if !holdsRow(tableOf(t, body, "False positives"), fingerprintOf(supply)) {
			t.Errorf("the False positives table does not carry the supply-chain row %q", fingerprintOf(supply))
		}
	})
}

// TestScorecardDismissalFollowsTheCheckName pins behaviour 16: a scorecard
// dismissal drops the check whatever file the model cites, and no other
// scorecard check.
func TestScorecardDismissalFollowsTheCheckName(t *testing.T) {
	t.Parallel()

	c := vectorFinding("C")
	previous, _ := previousWithFalsePositiveOnly(t, withDismissal(c, "the score is not a finding"))

	t.Run("the same scorecard check citing another file is dropped", func(t *testing.T) {
		t.Parallel()

		f := c
		f.Dismissal = ""
		f.File = "SECURITY.md"
		f.Anchor = "x"

		if fingerprintOf(f) != fingerprintOf(c) {
			t.Fatalf("the scorecard finding citing SECURITY.md has fingerprint %q, want %q", fingerprintOf(f), fingerprintOf(c))
		}

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(f),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		if holdsRow(findingsTableOf(t, body), fingerprintOf(c)) {
			t.Errorf("the findings table holds the dismissed scorecard finding, want it dropped")
		}

		if !holdsRow(tableOf(t, body, "False positives"), fingerprintOf(c)) {
			t.Errorf("the False positives table does not carry the scorecard row")
		}
	})

	t.Run("another scorecard check is not dropped", func(t *testing.T) {
		t.Parallel()

		f := c
		f.Dismissal = ""
		f.Rule = "scorecard:Contributors"
		f.File = "SECURITY.md"
		f.Anchor = "x"

		body := renderReport(t, publish.ReportInput{
			Result:   fixtureResult(f),
			Run:      testRun(t, testDate, testRunID),
			Private:  publish.PrivateNone,
			Previous: previous,
		}).Body

		row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(f))
		if row[3] != "new" {
			t.Errorf("the other scorecard check's status is %q, want new: the dismissal drops no other finding", row[3])
		}
	})
}

// TestDismissalFloorStillHolds pins behaviour 17 and security properties 2 and
// 3: a merged row drops only low or informational findings in a public category
// and a public placement. A medium, private-category or model-flagged private
// finding is kept private, never dropped, and no text of it reaches the report.
func TestDismissalFloorStillHolds(t *testing.T) {
	t.Parallel()

	a := vectorFinding("A")
	previous, previousBody := previousWithFalsePositiveOnly(t, withDismissal(a, "the fixture is not a finding"))

	prevLines := tableDataLines(t, previousBody, "False positives")

	for _, tc := range []struct {
		name   string
		mutate func(*publish.Finding)
	}{
		{"a medium severity", func(f *publish.Finding) { f.Severity = sevMedium; f.Category = catConfiguration }},
		{"a private category", func(f *publish.Finding) { f.Severity = sevLow; f.Category = catInjection }},
		{"the model's private flag", func(f *publish.Finding) { f.Severity = sevLow; f.Category = catConfiguration; f.Private = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := a
			tc.mutate(&f)
			f.Sink = "private-sink-marker"
			f.Scenario = "the private scenario marker 1042"
			f.Fix = "the private fix marker 1042"
			f.Dismissal = "the private dismissal marker 1042"

			if !publish.Place(f).Private() {
				t.Fatalf("the variant is not private, so it cannot pin the floor")
			}

			body := renderReport(t, publish.ReportInput{
				Result:   fixtureResult(f),
				Run:      testRun(t, testDate, testRunID),
				Private:  publish.PrivateHandled,
				Previous: previous,
			}).Body

			if holdsRow(findingsTableOf(t, body), fingerprintOf(a)) || holdsRow(investigationTableOf(t, body), fingerprintOf(a)) {
				t.Errorf("a public findings table holds the private finding, want it dropped nowhere")
			}

			if summary := sectionText(t, body, "Summary"); !strings.Contains(summary, "- Public findings: 0") {
				t.Errorf("the Summary does not count the private finding nowhere:\n%s", summary)
			}

			if privateLine := sectionText(t, body, "Private findings"); !strings.Contains(privateLine, "private findings: handled privately") {
				t.Errorf("the Private findings section reads %q, want the private state", privateLine)
			}

			gotLines := tableDataLines(t, body, "False positives")
			if len(gotLines) != 1 || gotLines[0] != prevLines[0] {
				t.Errorf("the False positives table holds %v, want only the previous row %q carried unchanged", gotLines, prevLines[0])
			}

			for _, marker := range []string{f.Sink, f.Scenario, f.Fix, f.Dismissal} {
				if strings.Contains(body, marker) {
					t.Errorf("the report holds %q, text of the private finding, want none", marker)
				}
			}
		})
	}
}

// TestDismissalMatchesExactly pins behaviour 18: a False positives row drops
// nothing when its fingerprint differs from the finding's even in one hex
// digit.
func TestDismissalMatchesExactly(t *testing.T) {
	t.Parallel()

	a := vectorFinding("A")
	fp := fingerprintOf(a)
	_, previousBody := previousWithFalsePositiveOnly(t, withDismissal(a, "the fixture is not a finding"))

	other := flipFingerprintDigit(fp)
	if other == fp {
		t.Fatalf("flipFingerprintDigit(%q) = %q, want another fingerprint", fp, other)
	}

	// Tamper both rows of the previous report alike: the False positives row
	// and the Suppressed findings row that must name a False positives row.
	data := tampered(string(tampered(previousBody, "| "+fp+" |", "| "+other+" |")(t)), "| "+fp+" |", "| "+other+" |")(t)

	tamperedPrevious, err := publish.ParsePreviousReport(falsePositivePreviousName, data)
	if err != nil {
		t.Fatalf("ParsePreviousReport of the tampered previous report: %v", err)
	}

	body := renderReport(t, publish.ReportInput{
		Result:   fixtureResult(a),
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateNone,
		Previous: &tamperedPrevious,
	}).Body

	row := rowHolding(t, findingsTableOf(t, body), 0, fp)
	if row[3] != "new" {
		t.Errorf("the finding's status is %q, want new: the row's fingerprint differs in one digit", row[3])
	}

	gotLines := tableDataLines(t, body, "False positives")
	if len(gotLines) != 1 || gotLines[0] != tableDataLines(t, string(data), "False positives")[0] {
		t.Errorf("the False positives table holds %v, want the tampered row carried unchanged", gotLines)
	}
}

// TestDuplicatePartsRefusedInOneRun pins behaviour 19 and property 1: two
// findings with the same check, rule, file and anchor (for a judged check, the
// same check, file and anchor; for the global checks, the same check and rule)
// refuse the run through RenderReport, while the same rule under two checks is
// two findings.
func TestDuplicatePartsRefusedInOneRun(t *testing.T) {
	t.Parallel()

	workflowA := vectorFinding("A")
	workflowB := workflowA
	workflowB.Sink = "contains()"
	workflowB.Line = 514

	scorecardA := vectorFinding("C")
	scorecardB := scorecardA
	scorecardB.File = "SECURITY.md"
	scorecardB.Sink = "another_score"
	scorecardB.Line = 5

	depA := vectorFinding("D")
	depB := depA
	depB.File = "vendor/modules.txt"
	depB.Sink = "other.module"
	depB.Line = 3

	dep := vectorFinding("D")
	binary := dep
	binary.Check = "binary-vulnerabilities"
	binary.Sink = "another_sink"

	supplyA := finding("temporary-ruleset-bypass-unverified", sevLow, true, catSupplyChain)
	supplyA.Check = "supply-chain"
	supplyA.File = "docs/dev-environment.md"
	supplyA.Anchor = "run"

	supplyB := supplyA
	supplyB.Rule = "temporary-bypass-actor"

	for _, tc := range []struct {
		name     string
		findings []publish.Finding
	}{
		{"two workflow findings with the same parts", []publish.Finding{workflowA, workflowB}},
		{"two scorecard findings of one check citing different files", []publish.Finding{scorecardA, scorecardB}},
		{"two dependency findings of one advisory citing different files", []publish.Finding{depA, depB}},
		{"two supply-chain findings of different rules with the same anchor", []publish.Finding{supplyA, supplyB}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rendered, err := publish.RenderReport(publish.ReportInput{
				Result:  fixtureResult(tc.findings...),
				Run:     testRun(t, testDate, testRunID),
				Private: publish.PrivateNone,
			})
			if err == nil {
				t.Fatalf("RenderReport returned %q, want the duplicate parts refused", rendered.Body)
			}

			if !errors.Is(err, publish.ErrResultInvalid) {
				t.Errorf("RenderReport: error %v does not wrap ErrResultInvalid", err)
			}

			for _, index := range []string{"findings[0]", "findings[1]"} {
				if !strings.Contains(err.Error(), index) {
					t.Errorf("RenderReport: error %q does not name %s", err.Error(), index)
				}
			}

			want := "findings[1]: the same fingerprint as findings[0] (the same check, rule, file and anchor; check, file and anchor for a judged check; check and rule alone for a global check)"
			if !strings.Contains(err.Error(), want) {
				t.Errorf("RenderReport: error %q does not state %q: the refusal names the repeated fingerprint and its parts", err.Error(), want)
			}

			if summary := publish.OutcomeOf(err).Summary(); !strings.Contains(summary, "the result does not match the schema") {
				t.Errorf("RenderReport: summary %q does not name CheckResultSchema's phrase", summary)
			}
		})
	}

	t.Run("two supply-chain findings of different rules with different anchors are two findings", func(t *testing.T) {
		t.Parallel()

		first := supplyA
		second := supplyB
		second.Anchor = "other"

		if fingerprintOf(first) == fingerprintOf(second) {
			t.Fatalf("the two supply-chain findings have the same fingerprint %q, want two", fingerprintOf(first))
		}

		body := renderReport(t, publish.ReportInput{
			Result:  fixtureResult(first, second),
			Run:     testRun(t, testDate, testRunID),
			Private: publish.PrivateNone,
		}).Body

		rows := findingsTableOf(t, body)
		if len(rows) != 3 {
			t.Errorf("the findings table holds %d row(s), want the header and the two findings", len(rows))
		}

		rowHolding(t, rows, 0, fingerprintOf(first))
		rowHolding(t, rows, 0, fingerprintOf(second))
	})

	t.Run("the same rule under two checks is two findings", func(t *testing.T) {
		t.Parallel()

		if fingerprintOf(dep) == fingerprintOf(binary) {
			t.Fatalf("the dependency and binary findings have the same fingerprint %q, want two", fingerprintOf(dep))
		}

		body := renderReport(t, publish.ReportInput{
			Result:  fixtureResult(dep, binary),
			Run:     testRun(t, testDate, testRunID),
			Private: publish.PrivateNone,
		}).Body

		rows := findingsTableOf(t, body)
		if len(rows) != 3 {
			t.Errorf("the findings table holds %d row(s), want the header and the two findings", len(rows))
		}

		rowHolding(t, rows, 0, fingerprintOf(dep))
		rowHolding(t, rows, 0, fingerprintOf(binary))
	})
}

// TestLegacyV1FalsePositiveRowIsCarriedAndDropsNothing pins behaviour 20 and
// property 5: a previous False positives row with a v1 fingerprint drops no v2
// finding and is carried forward byte for byte before any new row.
func TestLegacyV1FalsePositiveRowIsCarriedAndDropsNothing(t *testing.T) {
	t.Parallel()

	a := vectorFinding("A")
	v1 := legacyV1Fingerprint("zizmor:obfuscation", ".github/workflows/ci.yml", "contains")

	b := finding("g999", sevLow, true, catConfiguration)
	b = withDismissal(b, "the old fixture is not a finding")

	_, rawPrevious := previousWithFalsePositiveOnly(t, b)
	// Tamper both rows of the previous report alike: the False positives row
	// and the Suppressed findings row that must name a False positives row.
	tamperedPreviousBody := string(tampered(string(tampered(rawPrevious, "| "+fingerprintOf(b)+" |", "| "+string(v1)+" |")(t)), "| "+fingerprintOf(b)+" |", "| "+string(v1)+" |")(t))

	previous, err := publish.ParsePreviousReport(falsePositivePreviousName, []byte(tamperedPreviousBody))
	if err != nil {
		t.Fatalf("ParsePreviousReport of the previous report with a v1 row: %v", err)
	}

	runFinding := withDismissal(a, "by design, the fixture")

	body := renderReport(t, publish.ReportInput{
		Result:   fixtureResult(runFinding),
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateNone,
		Previous: &previous,
	}).Body

	row := rowHolding(t, findingsTableOf(t, body), 0, fingerprintOf(a))
	if row[3] != "new" {
		t.Errorf("the finding's status is %q, want new: a v1 row drops no v2 finding", row[3])
	}

	prevLines := tableDataLines(t, tamperedPreviousBody, "False positives")
	gotLines := tableDataLines(t, body, "False positives")

	if len(prevLines) != 1 {
		t.Fatalf("the previous report holds %d False positives row(s), want 1: %v", len(prevLines), prevLines)
	}

	if len(gotLines) != 2 || gotLines[0] != prevLines[0] {
		t.Errorf("the False positives table holds %v, want the v1 row %q carried first and the new row after it", gotLines, prevLines[0])
	}

	if len(gotLines) == 2 && !strings.Contains(gotLines[1], fingerprintOf(a)) {
		t.Errorf("the second False positives row %q is not the finding's new v2 row %s", gotLines[1], fingerprintOf(a))
	}
}

// TestFirstSwitchRunMarksLegacyRowsFixed pins behaviour 21: in the first v2
// run, a previous new row with a v1 fingerprint becomes a fixed row and a
// fixed Changes line, while the finding is new under its v2 fingerprint.
func TestFirstSwitchRunMarksLegacyRowsFixed(t *testing.T) {
	t.Parallel()

	a := vectorFinding("A")
	v1 := legacyV1Fingerprint("zizmor:obfuscation", ".github/workflows/ci.yml", "contains")

	first := renderReport(t, publish.ReportInput{
		Result:  fixtureResult(a),
		Run:     testRun(t, "2026-10-03", "18422000001"),
		Private: publish.PrivateNone,
	}).Body

	tamperedBody := tampered(first, "| "+fingerprintOf(a)+" |", "| "+string(v1)+" |")(t)

	previous, err := publish.ParsePreviousReport("2026-10-03-18422000001.md", tamperedBody)
	if err != nil {
		t.Fatalf("ParsePreviousReport of the previous report with a v1 row: %v", err)
	}

	body := renderReport(t, publish.ReportInput{
		Result:   fixtureResult(a),
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateNone,
		Previous: &previous,
	}).Body

	rows := findingsTableOf(t, body)

	newRow := rowHolding(t, rows, 0, fingerprintOf(a))
	if newRow[3] != "new" {
		t.Errorf("the finding's v2 row status is %q, want new", newRow[3])
	}

	fixedRow := rowHolding(t, rows, 0, string(v1))
	wantFixed := []string{string(v1), sevLow, catConfiguration, "fixed", "—", "—", "—"}
	if diff := diffCells(wantFixed, fixedRow); diff != "" {
		t.Errorf("the v1 row mismatch (-want +got):\n%s", diff)
	}

	changes := sectionText(t, body, "Changes since the last audit")
	if !strings.Contains(changes, "- "+string(v1)+": fixed") {
		t.Errorf("the Changes section holds no fixed line for the v1 row %s:\n%s", v1, changes)
	}
}

// TestCarriedRowUsesV2 pins behaviour 22 and property 3: a previous open row
// carried for a finding this run places private keeps its bytes, its still-open
// Changes line, and shows nothing of this run's sink, scenario, fix or anchor.
func TestCarriedRowUsesV2(t *testing.T) {
	t.Parallel()

	a := vectorFinding("A")
	fp := fingerprintOf(a)

	first := previousReport(t, fixtureResult(a), publish.PrivateNone, "2026-10-03", "18422000001")
	previousBody, second := renderAndRead(t, publish.ReportInput{
		Result:   fixtureResult(a),
		Run:      testRun(t, "2026-10-04", "18422000002"),
		Private:  publish.PrivateNone,
		Previous: first,
	})

	private := a
	private.Severity = sevMedium
	private.Sink = "private-sink-marker"
	private.Scenario = "the private scenario marker 1042"
	private.Fix = "the private fix marker 1042"

	body := renderReport(t, publish.ReportInput{
		Result:   fixtureResult(private),
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateHandled,
		Previous: second,
	}).Body

	wantRow := rowHolding(t, findingsTableOf(t, previousBody), 0, fp)
	gotRow := rowHolding(t, findingsTableOf(t, body), 0, fp)

	if diff := diffCells(wantRow, gotRow); diff != "" {
		t.Errorf("the carried row mismatch (-want +got):\n%s", diff)
	}

	changes := sectionText(t, body, "Changes since the last audit")
	if !strings.Contains(changes, "- "+fp+": still open") {
		t.Errorf("the Changes section holds no still-open line for %s:\n%s", fp, changes)
	}

	for _, marker := range []string{private.Sink, private.Scenario, private.Fix, a.Anchor} {
		if strings.Contains(body, marker) {
			t.Errorf("the report holds %q, text this run added for the private finding", marker)
		}
	}
}

// TestPrivateFindingIsNeverDroppedByAFalsePositive pins behaviour 26 and
// property 3: a private finding is never dropped by a False positives row,
// even one holding its plain v2 fingerprint; it stays in PrivateFindings, the
// report's private line is not none, and no False positives row is added for
// its dismissal.
func TestPrivateFindingIsNeverDroppedByAFalsePositive(t *testing.T) {
	t.Parallel()

	public := vectorFinding("E")
	public = withDismissal(public, "the public dismissal of the fixture")
	previous, previousBody := previousWithFalsePositiveOnly(t, public)

	private := vectorFinding("E")
	private.Severity = sevMedium
	private.Category = catInjection
	private.Private = true
	private.Confirmed = true
	private.Sink = "private-sink-marker"
	private.Scenario = "the private scenario marker 1042"
	private.Fix = "the private fix marker 1042"
	private.Dismissal = "the private dismissal marker 1042"

	key := testKey(t)
	result := fixtureResult(private)

	got, err := publish.PrivateFindings(result, key)
	if err != nil {
		t.Fatalf("PrivateFindings: %v, want the private finding returned", err)
	}

	if len(got) != 1 || got[0].Finding != private {
		t.Fatalf("PrivateFindings = %+v, want the one private finding", got)
	}

	if got[0].Fingerprint != keyedFingerprintOf(t, key, private) {
		t.Errorf("PrivateFindings' fingerprint is %q, want the keyed v2 fingerprint %q", got[0].Fingerprint, keyedFingerprintOf(t, key, private))
	}

	body := renderReport(t, publish.ReportInput{
		Result:   result,
		Run:      testRun(t, testDate, testRunID),
		Private:  publish.PrivateHandled,
		Previous: previous,
	}).Body

	if privateLine := sectionText(t, body, "Private findings"); !strings.Contains(privateLine, "private findings: handled privately") {
		t.Errorf("the Private findings section reads %q, want it not to be none", privateLine)
	}

	if holdsRow(findingsTableOf(t, body), fingerprintOf(private)) || holdsRow(investigationTableOf(t, body), fingerprintOf(private)) {
		t.Errorf("a public findings table holds the private finding, want none")
	}

	prevLines := tableDataLines(t, previousBody, "False positives")
	gotLines := tableDataLines(t, body, "False positives")

	if len(gotLines) != 1 || gotLines[0] != prevLines[0] {
		t.Errorf("the False positives table holds %v, want only the previous row %q carried unchanged: no row for the private dismissal", gotLines, prevLines[0])
	}

	for _, marker := range []string{private.Sink, private.Scenario, private.Fix, private.Dismissal} {
		if strings.Contains(body, marker) {
			t.Errorf("the report holds %q, text of the private finding, want none", marker)
		}
	}
}

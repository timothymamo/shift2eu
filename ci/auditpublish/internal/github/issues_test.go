package github_test

// Group G of PR 4b: the issues of the previous report's merged public findings
// (PRD #175 milestone 2, "Report and triage"; ADR 0040). One security issue per
// fingerprint the audit App did not file already: the listing is paged and read
// whole or not at all, a match is the bot's own issue by login and type - open
// or closed, and never a pull request - and an outsider's issue carrying the
// fingerprint suppresses nothing.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/github"
	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// fixtureIssueBody and fixtureIssueTitle are the texts of a filed issue: the
// title holds the finding's fingerprint, the body its report's.
const fixtureIssueBody = "Security audit finding, filed by an earlier run.\n"

// issuePageLink is the Link header a page that has a next one carries.
func issuePageLink(page int) string {
	return `<https://api.github.com/repositories/1/issues?page=` + fmt.Sprint(page) + `>; rel="next"`
}

// issueEntry returns one entry of the issues' listing: the bot's, unless
// another login or type is given.
func issueEntry(title, login, kind string) map[string]any {
	return map[string]any{"title": title, "user": map[string]any{"login": login, "type": kind}}
}

// botEntry returns the audit App's issue of title.
func botEntry(title string) map[string]any {
	return issueEntry(title, github.AuditBotLogin, github.AuditBotType)
}

// botEntryInState returns the audit App's issue of title in state, open or
// closed: the listing is read with state=all, so both are the App's own.
func botEntryInState(title, state string) map[string]any {
	entry := botEntry(title)
	entry["state"] = state

	return entry
}

// issueTitleOf returns the title a run files for a fingerprint.
func issueTitleOf(fp publish.Fingerprint) string {
	return "Security audit finding " + string(fp) + ": hardening (low)"
}

// TestListAuditIssuesReadsEveryPageOrNone pins the listing: page 1 and on while
// the answer has a next page, every entry in order, and a listing that still
// has a next page after MaxIssuePages fails closed: it is never truncated.
func TestListAuditIssuesReadsEveryPageOrNone(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		routes []Route
		want   []github.Issue
		calls  int
		err    error
	}{
		{
			name:   "one page",
			routes: []Route{{Method: "GET", Endpoint: fixtureIssuesQuery + "page=1", Status: 200, Body: []any{botEntry("one"), botEntry("two")}}},
			want: []github.Issue{
				{Title: "one", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
				{Title: "two", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
			},
			calls: 1,
		},
		{
			name: "three pages",
			routes: []Route{
				{Method: "GET", Endpoint: fixtureIssuesQuery + "page=1", Status: 200, Body: []any{botEntry("one")}, Link: issuePageLink(2)},
				{Method: "GET", Endpoint: fixtureIssuesQuery + "page=2", Status: 200, Body: []any{botEntry("two")}, Link: issuePageLink(3)},
				{Method: "GET", Endpoint: fixtureIssuesQuery + "page=3", Status: 200, Body: []any{botEntry("three")}},
			},
			want: []github.Issue{
				{Title: "one", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
				{Title: "two", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
				{Title: "three", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
			},
			calls: 3,
		},
		{
			name: "an open and a closed issue",
			routes: []Route{{Method: "GET", Endpoint: fixtureIssuesQuery + "page=1", Status: 200, Body: []any{
				botEntryInState("an open issue", "open"),
				botEntryInState("a closed issue", "closed"),
			}}},
			want: []github.Issue{
				{Title: "an open issue", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
				{Title: "a closed issue", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
			},
			calls: 1,
		},
		{
			name:   "an entry that is a pull request",
			routes: []Route{{Method: "GET", Endpoint: fixtureIssuesQuery + "page=1", Status: 200, Body: []any{map[string]any{"title": "a pull request", "user": map[string]any{"login": github.AuditBotLogin, "type": github.AuditBotType}, "pull_request": map[string]string{"url": "https://api.github.com/"}}}}},
			want:   []github.Issue{{Title: "a pull request", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType, PullRequest: true}},
			calls:  1,
		},
		{
			name:   "a failed call",
			routes: []Route{{Method: "GET", Endpoint: fixtureIssuesQuery + "page=1", Status: 500, Body: map[string]string{"message": "the listing failed"}}},
			err:    publish.ErrGitHub,
			calls:  1,
		},
		{
			name:   "an answer that is no listing",
			routes: []Route{{Method: "GET", Endpoint: fixtureIssuesQuery + "page=1", Status: 200, Body: map[string]string{"message": "the listing failed"}}},
			err:    publish.ErrGitHub,
			calls:  1,
		},
		{
			name:   "an entry without its user",
			routes: []Route{{Method: "GET", Endpoint: fixtureIssuesQuery + "page=1", Status: 200, Body: []any{map[string]string{"title": "one"}}}},
			err:    publish.ErrGitHub,
			calls:  1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := newFakeGH(t, tc.routes...)
			client := newFixtureClient(t, fake.Path)

			issues, err := github.ListAuditIssues(t.Context(), client)

			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("ListAuditIssues = %+v, %v, want an error wrapping %v", issues, err, tc.err)
				}
			} else if err != nil {
				t.Fatalf("ListAuditIssues = %v, want no error", err)
			}

			if diff := cmp.Diff(tc.want, issues); diff != "" {
				t.Errorf("the listing (-want +got):\n%s", diff)
			}

			if calls := fake.Calls(t); len(calls) != tc.calls {
				t.Errorf("the listing made %d call(s), want %d: %+v", len(calls), tc.calls, calls)
			}
		})
	}
}

// TestListAuditIssuesFailsClosedOverItsPages pins the page cap: a listing that
// still has a next page after the tenth is GitHub's failure, never a truncated
// list of the audit App's issues.
func TestListAuditIssuesFailsClosedOverItsPages(t *testing.T) {
	t.Parallel()

	if github.MaxIssuePages != 10 {
		t.Errorf("MaxIssuePages = %d, want 10", github.MaxIssuePages)
	}

	var routes []Route

	for page := 1; page <= github.MaxIssuePages; page++ {
		routes = append(routes, Route{
			Method:   "GET",
			Endpoint: fixtureIssuesQuery + "page=" + fmt.Sprint(page),
			Status:   200,
			Body:     []any{botEntry("an issue")},
			Link:     issuePageLink(page + 1),
		})
	}

	fake := newFakeGH(t, routes...)
	client := newFixtureClient(t, fake.Path)

	issues, err := github.ListAuditIssues(t.Context(), client)
	if !errors.Is(err, publish.ErrGitHub) {
		t.Fatalf("ListAuditIssues over its pages = %+v, %v, want an error wrapping publish.ErrGitHub", issues, err)
	}

	if issues != nil {
		t.Errorf("the listing is %+v, want nothing: a listing over the cap is never truncated", issues)
	}

	if calls := fake.Calls(t); len(calls) != github.MaxIssuePages {
		t.Errorf("the listing read %d page(s), want exactly %d", len(calls), github.MaxIssuePages)
	}
}

// issuePrevious returns the previous report PlanIssues reads, the run's own
// result - which still reports the two findings the plan files an issue for -
// and the fingerprints of its three findings: two the run must file an issue
// for, and one its later report fixed.
func issuePrevious(t *testing.T) (previous *publish.Previous, result publish.Result, open, fixed, informational publish.Fingerprint) {
	t.Helper()

	openFinding := fixtureFinding("G301", "low", "hardening")
	fixedFinding := fixtureFinding("G302", "low", "hardening")
	informationalFinding := fixtureFinding("G303", "informational", "configuration")
	suspected := unconfirmed(fixtureFinding("G304", "low", "hardening"))

	// The first report holds every finding the next one carries forward.
	first := fixturePrevious(t, fixtureResult(t, openFinding, fixedFinding, informationalFinding, suspected), publish.PrivateNone, nil, "2026-12-01", "1")

	// The second report carries the open and informational findings forward,
	// fixes the other, and keeps the suspected one under needs investigation.
	// Its result is the one a run's report of the same findings is rendered
	// from, so the plan reads it: a previous finding the run still reports.
	result = fixtureResult(t, openFinding, informationalFinding, suspected)
	second := fixturePrevious(t, result, publish.PrivateNone, first, "2026-12-02", "2")

	return second, result, planFingerprint(openFinding), planFingerprint(fixedFinding), planFingerprint(informationalFinding)
}

// issueInput returns the report input PlanIssues reads: the run's own result
// and the previous report, for the fixture run, under the private state the
// result's placements set (the state changes no row the plan holds open).
func issueInput(t *testing.T, previous *publish.Previous, result publish.Result) publish.ReportInput {
	t.Helper()

	state := publish.PrivateNone

	for _, f := range result.Findings {
		if publish.Place(f).Private() {
			state = publish.PrivateHandled
		}
	}

	return publish.ReportInput{Result: result, Run: fixtureRun(t), Private: state, Previous: previous}
}

// planFingerprint returns the fingerprint a result's finding has, as the plan
// computes it.
func planFingerprint(f map[string]any) publish.Fingerprint {
	return publish.PlainFingerprint(f["rule"].(string), f["file"].(string), f["sink"].(string))
}

// planFindingOf returns one finding of the model's result that the run
// dismisses: fixtureFinding with the dismissal set.
func planFindingOf(rule, severity, category, dismissal string) map[string]any {
	f := fixtureFinding(rule, severity, category)
	f["dismissal"] = dismissal

	return f
}

// planPrivate returns one finding of the model's result that the run places
// private: the model's flag set on a finding of a public severity and
// category.
func planPrivate(f map[string]any) map[string]any {
	private := make(map[string]any, len(f))

	for key, value := range f {
		private[key] = value
	}

	private["private"] = true

	return private
}

// planFingerprints returns the fingerprints of the planned issues, in the
// plan's order.
func planFingerprints(issues []publish.IssueText) []publish.Fingerprint {
	var out []publish.Fingerprint

	for _, issue := range issues {
		out = append(out, issue.Fingerprint)
	}

	return out
}

// TestPlanIssuesFilesOneIssuePerUnmatchedOpenFingerprint pins the plan: only
// the previous report's public findings that are new or open, in the table's
// order, and only those no issue of the audit App carries already.
func TestPlanIssuesFilesOneIssuePerUnmatchedOpenFingerprint(t *testing.T) {
	t.Parallel()

	previous, result, open, fixed, informational := issuePrevious(t)

	for _, tc := range []struct {
		name     string
		existing []github.Issue
		want     []publish.Fingerprint
	}{
		{name: "no issue at all", want: []publish.Fingerprint{open, informational}},
		{name: "the bot's issue of the open finding", existing: []github.Issue{
			{Title: issueTitleOf(open), UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
		}, want: []publish.Fingerprint{informational}},
		{name: "both of the bot's issues", existing: []github.Issue{
			{Title: issueTitleOf(open), UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
			{Title: issueTitleOf(informational), UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
		}, want: nil},
		{name: "the bot's issue of the fixed finding", existing: []github.Issue{
			{Title: issueTitleOf(fixed), UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
		}, want: []publish.Fingerprint{open, informational}},
		{name: "an outsider's issue of the open finding", existing: []github.Issue{
			{Title: issueTitleOf(open), UserLogin: "mallory", UserType: "User"},
		}, want: []publish.Fingerprint{open, informational}},
		{name: "another login of the Bot type", existing: []github.Issue{
			{Title: issueTitleOf(open), UserLogin: "another-app[bot]", UserType: github.AuditBotType},
		}, want: []publish.Fingerprint{open, informational}},
		{name: "the bot's login of another type", existing: []github.Issue{
			{Title: issueTitleOf(open), UserLogin: github.AuditBotLogin, UserType: "User"},
		}, want: []publish.Fingerprint{open, informational}},
		{name: "the bot's pull request", existing: []github.Issue{
			{Title: issueTitleOf(open), UserLogin: github.AuditBotLogin, UserType: github.AuditBotType, PullRequest: true},
		}, want: []publish.Fingerprint{open, informational}},
		{name: "a title with more hex after the fingerprint", existing: []github.Issue{
			{Title: string(open) + "0", UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
		}, want: []publish.Fingerprint{open, informational}},
		{name: "a title with a letter before the fingerprint", existing: []github.Issue{
			{Title: "x" + string(open), UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
		}, want: []publish.Fingerprint{open, informational}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			issues, err := github.PlanIssues(issueInput(t, previous, result), tc.existing)
			if err != nil {
				t.Fatalf("PlanIssues = %v, want no error", err)
			}

			if diff := cmp.Diff(tc.want, planFingerprints(issues)); diff != "" {
				t.Errorf("the planned issues (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPlanIssuesRendersEachIssue pins the plan's texts: one issue per
// fingerprint, its title a code-free sentence naming it, and no evidence of
// any finding in its body.
func TestPlanIssuesRendersEachIssue(t *testing.T) {
	t.Parallel()

	previous, result, open, _, informational := issuePrevious(t)

	issues, err := github.PlanIssues(issueInput(t, previous, result), nil)
	if err != nil {
		t.Fatalf("PlanIssues = %v, want no error", err)
	}

	want := []publish.Fingerprint{open, informational}

	var got []publish.Fingerprint

	for _, issue := range issues {
		got = append(got, issue.Fingerprint)

		if issue.Title == "" || issue.Body == "" {
			t.Errorf("the issue of %s is %+v, want a title and a body", issue.Fingerprint, issue)
		}

		if !strings.Contains(issue.Title, string(issue.Fingerprint)) {
			t.Errorf("the issue's title %q holds no fingerprint %q", issue.Title, issue.Fingerprint)
		}
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the planned issues (-want +got):\n%s", diff)
	}
}

// TestPlanIssuesWithoutAPreviousReportFilesNothing pins the first report: no
// previous report is no finding to file an issue for.
func TestPlanIssuesWithoutAPreviousReportFilesNothing(t *testing.T) {
	t.Parallel()

	issues, err := github.PlanIssues(issueInput(t, nil, fixtureResult(t, fixtureFinding("G301", "low", "hardening"))), nil)
	if err != nil {
		t.Fatalf("PlanIssues(nil) = %v, want no error", err)
	}

	if issues != nil {
		t.Errorf("PlanIssues(nil) = %+v, want nothing: a first report files no issue", issues)
	}
}

// pinnedFixedReport is the merged report whose thirteen public findings the
// next real run's report marks every one of fixed: a byte-for-byte copy of
// docs/security/audits/2026-11-26-45844850567.md, which is committed and
// public (issue #945). The copy is a point in time: it is not kept in step
// with that report, whose later edits this fixture does not follow.
const pinnedFixedReport = "2026-11-26-45844850567.md"

// pinnedFixedFingerprints are the report's thirteen public findings, in its
// table's order: every one of them new, and every one the report of
// 2026-12-10's Changes section marks fixed.
var pinnedFixedFingerprints = []publish.Fingerprint{
	"fp-1090e16d0cd3",
	"fp-8103428f3e4d",
	"fp-a578eaa99b94",
	"fp-b120d75f73ef",
	"fp-b9abd9a680ce",
	"fp-ced5284f5366",
	"fp-2b436020e2dd",
	"fp-55236c7140bc",
	"fp-7d9765147ce6",
	"fp-912165251ea7",
	"fp-9bc4fdf3ccc1",
	"fp-ba51e960917b",
	"fp-e80e6658735a",
}

// TestPlanIssuesFilesNothingForTheFindingsTheRunReportsFixed pins the rule of
// issue #945: the run files an issue for a previous merged report's public
// finding only while its own result still reports that finding. The report of
// 2026-12-10 marks every one of its predecessor's thirteen public findings
// fixed and holds none of them, so the run files no issue at all - and today
// it files thirteen.
func TestPlanIssuesFilesNothingForTheFindingsTheRunReportsFixed(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("testdata", pinnedFixedReport))
	if err != nil {
		t.Fatalf("read the fixture report: %v", err)
	}

	previous, err := publish.ParsePreviousReport(pinnedFixedReport, data)
	if err != nil {
		t.Fatalf("ParsePreviousReport(%q): %v", pinnedFixedReport, err)
	}

	// The fixture is the real report's: its thirteen public findings, every one
	// new or open, so every one a candidate for an issue before the rule reads
	// the run's own result.
	var held []publish.Fingerprint

	for _, f := range previous.PublicFindings() {
		if f.Status != "new" && f.Status != "open" {
			continue
		}

		held = append(held, f.Fingerprint)
	}

	if diff := cmp.Diff(pinnedFixedFingerprints, held); diff != "" {
		t.Fatalf("the previous report's new and open findings (-want +got):\n%s", diff)
	}

	// The run's own result, as the report of 2026-12-10's is: findings under
	// other rules, and none of the thirteen.
	result := fixtureResult(t, fixtureFinding("AUDIT-9451", "low", "hardening"), fixtureFinding("AUDIT-9452", "informational", "configuration"))

	pinned := make(map[publish.Fingerprint]bool, len(pinnedFixedFingerprints))
	for _, fp := range pinnedFixedFingerprints {
		pinned[fp] = true
	}

	for _, f := range result.Findings {
		if fp := publish.PlainFingerprint(f.Rule, f.File, f.Sink); pinned[fp] {
			t.Fatalf("the run's result holds %s, one of the previous report's findings: the fixture is not the next run's", fp)
		}
	}

	issues, err := github.PlanIssues(issueInput(t, &previous, result), nil)
	if err != nil {
		t.Fatalf("PlanIssues = %v, want no error", err)
	}

	if len(issues) != 0 {
		t.Errorf("PlanIssues planned %d issue(s) for findings the run reports fixed, want none: %v",
			len(issues), planFingerprints(issues))
	}
}

// TestPlanIssuesFilesTheFindingsTheRunStillReports pins the rule's other half:
// a new or open finding of the previous report that the run's own result still
// reports, and does not dismiss, keeps its issue in the table's order, unless
// one of the audit App's issues carries its fingerprint already. A finding the
// run places private is still the previous report's public row, so it keeps
// its issue too, whatever the run dismisses: the report carries that row open
// and writes no False positives row for it, so a dismissal would suppress the
// issue with no trace of it in the report (ADR 0040, "The carried row";
// issue #945).
func TestPlanIssuesFilesTheFindingsTheRunStillReports(t *testing.T) {
	t.Parallel()

	stillNew := fixtureFinding("G401", "low", "hardening")
	stillOpen := fixtureFinding("G402", "informational", "configuration")

	// The run before last found the informational one, so the previous report
	// lists it open, and the low one, new: the two statuses the rule reads.
	first := fixturePrevious(t, fixtureResult(t, stillOpen), publish.PrivateNone, nil, "2026-12-01", "1")
	previous := fixturePrevious(t, fixtureResult(t, stillOpen, stillNew), publish.PrivateNone, first, "2026-12-02", "2")

	low, informational := planFingerprint(stillNew), planFingerprint(stillOpen)

	wantStatus := map[publish.Fingerprint]string{low: "new", informational: "open"}

	held := previous.PublicFindings()
	if len(held) != len(wantStatus) {
		t.Fatalf("the previous report's public findings = %+v, want the two the run reports", held)
	}

	for _, f := range held {
		if wantStatus[f.Fingerprint] != f.Status {
			t.Fatalf("the previous report's row of %s is %q, want %q", f.Fingerprint, f.Status, wantStatus[f.Fingerprint])
		}
	}

	// The table's order: the low finding first, then the informational one.
	both := []publish.Fingerprint{low, informational}
	stillReported := fixtureResult(t, stillNew, stillOpen)

	botIssue := func(fp publish.Fingerprint, login, kind string) github.Issue {
		return github.Issue{Title: issueTitleOf(fp), UserLogin: login, UserType: kind}
	}

	for _, tc := range []struct {
		name     string
		result   publish.Result
		existing []github.Issue
		want     []publish.Fingerprint
	}{
		{
			name:   "both still reported",
			result: stillReported,
			want:   both,
		},
		{
			name:     "the bot's issue of the open finding",
			result:   stillReported,
			existing: []github.Issue{botIssue(informational, github.AuditBotLogin, github.AuditBotType)},
			want:     []publish.Fingerprint{low},
		},
		{
			name:     "the bot's issue of the new finding",
			result:   stillReported,
			existing: []github.Issue{botIssue(low, github.AuditBotLogin, github.AuditBotType)},
			want:     []publish.Fingerprint{informational},
		},
		{
			name:     "an outsider's issue of the new finding",
			result:   stillReported,
			existing: []github.Issue{botIssue(low, "mallory", "User")},
			want:     both,
		},
		{
			name:   "the run places the open finding private",
			result: fixtureResult(t, stillNew, planPrivate(stillOpen)),
			want:   both,
		},
		{
			name: "the run places the open finding private and dismisses it",
			result: fixtureResult(t, stillNew, planPrivate(planFindingOf(
				"G402", "informational", "configuration", "the scenario reads as intended"))),
			want: both,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			issues, err := github.PlanIssues(issueInput(t, previous, tc.result), tc.existing)
			if err != nil {
				t.Fatalf("PlanIssues = %v, want no error", err)
			}

			if diff := cmp.Diff(tc.want, planFingerprints(issues)); diff != "" {
				t.Errorf("the planned issues (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPlanIssuesFilesNothingForAFindingTheRunDismisses pins the rule's
// exclusions of a finding the run does not hold open: one its own result
// reports with a non-empty dismissal, and one the previous report itself
// already lists under false positives. Neither gets an issue.
func TestPlanIssuesFilesNothingForAFindingTheRunDismisses(t *testing.T) {
	t.Parallel()

	dismissed := fixtureFinding("G403", "low", "hardening")
	previousOfDismissed := fixturePrevious(t, fixtureResult(t, dismissed), publish.PrivateNone, nil, "2026-12-01", "1")

	// The previous run dismissed the finding, so its report lists it as a
	// public new row and as a false positive at once, as the real reports do.
	listed := fixtureFinding("G404", "low", "hardening")
	previousOfListed := fixturePrevious(t,
		fixtureResult(t, planFindingOf("G404", "low", "hardening", "the scenario reads as intended")),
		publish.PrivateNone, nil, "2026-12-01", "1")

	for _, tc := range []struct {
		name     string
		previous *publish.Previous
		result   publish.Result
	}{
		{
			name:     "the run dismisses the finding",
			previous: previousOfDismissed,
			result:   fixtureResult(t, planFindingOf("G403", "low", "hardening", "the scenario reads as intended")),
		},
		{
			name:     "the previous report lists the finding under false positives",
			previous: previousOfListed,
			result:   fixtureResult(t, listed),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Each fixture is a previous report whose one public finding is new, so
			// only the rule under test keeps it out of the plan.
			if held := tc.previous.PublicFindings(); len(held) != 1 || held[0].Status != "new" {
				t.Fatalf("the previous report's public findings = %+v, want one new row", held)
			}

			issues, err := github.PlanIssues(issueInput(t, tc.previous, tc.result), nil)
			if err != nil {
				t.Fatalf("PlanIssues = %v, want no error", err)
			}

			if len(issues) != 0 {
				t.Errorf("PlanIssues planned %d issue(s) for a finding the run dismisses, want none: %v",
					len(issues), planFingerprints(issues))
			}
		})
	}
}

// TestPlanIssuesFilesTheFindingTheRunPlacesPrivateWhateverTheFalsePositives
// pins the rule's one exception to the previous False positives list: a
// finding the run places private keeps its issue even though the previous
// report lists it under false positives, because the report carries that
// public row open and adds no False positives row of its own (ADR 0040, "The
// carried row"; issue #945).
func TestPlanIssuesFilesTheFindingTheRunPlacesPrivateWhateverTheFalsePositives(t *testing.T) {
	t.Parallel()

	listed := fixtureFinding("G406", "low", "hardening")

	// The previous run dismissed the finding, so its report lists it as a
	// public new row and as a false positive at once, as the real reports do:
	// the False positives row every row below must not let close the finding.
	previous, rendered := fixturePreviousReport(t,
		fixtureResult(t, planFindingOf("G406", "low", "hardening", "the scenario reads as intended")),
		publish.PrivateNone, nil, "2026-12-01", "1")

	if text := sectionText(t, rendered.Body, "False positives"); !strings.Contains(text, string(planFingerprint(listed))) {
		t.Fatalf("the previous report lists no false positive %q:\n%s", planFingerprint(listed), text)
	}

	for _, tc := range []struct {
		name   string
		result publish.Result
		want   []publish.Fingerprint
	}{
		{
			name:   "the run places the finding private",
			result: fixtureResult(t, planPrivate(listed)),
			want:   []publish.Fingerprint{planFingerprint(listed)},
		},
		{
			name: "the run places the finding private and dismisses it",
			result: fixtureResult(t, planPrivate(planFindingOf(
				"G406", "low", "hardening", "the scenario reads as intended"))),
			want: []publish.Fingerprint{planFingerprint(listed)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// The fixture is a previous report whose one public finding is new, so
			// only the rule under test keeps it in the plan.
			if held := previous.PublicFindings(); len(held) != 1 || held[0].Status != "new" {
				t.Fatalf("the previous report's public findings = %+v, want one new row", held)
			}

			issues, err := github.PlanIssues(issueInput(t, previous, tc.result), nil)
			if err != nil {
				t.Fatalf("PlanIssues = %v, want no error", err)
			}

			if diff := cmp.Diff(tc.want, planFingerprints(issues)); diff != "" {
				t.Errorf("the planned issues (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPlanIssuesLeavesTheIssueOfAFindingTheRunFixedAlone pins a fixed finding:
// the run's own report fixes it, so the run files no issue for it and leaves
// the audit App's already-open one alone, whether the listing holds that issue
// or nothing at all.
func TestPlanIssuesLeavesTheIssueOfAFindingTheRunFixedAlone(t *testing.T) {
	t.Parallel()

	finished := fixtureFinding("G405", "low", "hardening")

	first := fixturePrevious(t, fixtureResult(t, finished), publish.PrivateNone, nil, "2026-12-01", "1")

	// The run finds nothing, so its report carries the previous row as fixed.
	previous := fixturePrevious(t, fixtureResult(t), publish.PrivateNone, first, "2026-12-02", "2")

	held := previous.PublicFindings()
	if len(held) != 1 || held[0].Status != "fixed" {
		t.Fatalf("the previous report's public findings = %+v, want the one row fixed", held)
	}

	for _, tc := range []struct {
		name     string
		existing []github.Issue
	}{
		{
			name: "the audit App's open issue",
			existing: []github.Issue{
				{Title: issueTitleOf(held[0].Fingerprint), UserLogin: github.AuditBotLogin, UserType: github.AuditBotType},
			},
		},
		{name: "no issue at all"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			issues, err := github.PlanIssues(issueInput(t, previous, fixtureResult(t)), tc.existing)
			if err != nil {
				t.Fatalf("PlanIssues = %v, want no error", err)
			}

			if len(issues) != 0 {
				t.Errorf("PlanIssues planned %d issue(s) for a finding the run fixed, want none: %v",
					len(issues), planFingerprints(issues))
			}
		})
	}
}

// TestCreateIssueFilesExactlyTitleBodyAndLabel pins the one write of an issue:
// exactly {title, body, labels: ["security"]}, and a refused one is GitHub's
// failure.
func TestCreateIssueFilesExactlyTitleBodyAndLabel(t *testing.T) {
	t.Parallel()

	issue := publish.IssueText{
		Fingerprint: "fp-0123456789ab",
		Title:       "Security audit finding fp-0123456789ab: hardening (low)",
		Body:        fixtureIssueBody,
	}

	t.Run("an accepted issue", func(t *testing.T) {
		t.Parallel()

		fake := newFakeGH(t, Route{Method: "POST", Endpoint: fixtureIssuesEndpoint, Status: 201, Body: map[string]any{"number": 1}})
		client := newFixtureClient(t, fake.Path)

		if err := github.CreateIssue(t.Context(), client, issue); err != nil {
			t.Fatalf("CreateIssue = %v, want no error", err)
		}

		calls := fake.Calls(t)
		if len(calls) != 1 || calls[0].Method != "POST" || calls[0].Endpoint != fixtureIssuesEndpoint {
			t.Fatalf("CreateIssue made %+v, want one POST to %s", calls, fixtureIssuesEndpoint)
		}

		var body map[string]any
		if err := json.Unmarshal(calls[0].Body, &body); err != nil {
			t.Fatalf("the recorded body is no body: %v", err)
		}

		want := map[string]any{"title": issue.Title, "body": issue.Body, "labels": []any{"security"}}
		if diff := cmp.Diff(want, body); diff != "" {
			t.Errorf("the issue's body (-want +got):\n%s", diff)
		}
	})

	t.Run("a refused issue", func(t *testing.T) {
		t.Parallel()

		fake := newFakeGH(t, Route{Method: "POST", Endpoint: fixtureIssuesEndpoint, Status: 422, Body: map[string]string{"message": "the issue was refused"}})
		client := newFixtureClient(t, fake.Path)

		if err := github.CreateIssue(t.Context(), client, issue); !errors.Is(err, publish.ErrGitHub) {
			t.Fatalf("CreateIssue of a refused write = %v, want an error wrapping publish.ErrGitHub", err)
		}

		if calls := fake.Calls(t); len(calls) != 1 {
			t.Errorf("the refused issue made %d call(s), want exactly 1: a write is never retried", len(calls))
		}
	})

	t.Run("an issue past its deadline", func(t *testing.T) {
		t.Parallel()

		// callTimeout is generous for a race-built fake gh, which is slow to start
		// under the detector; routeDelay is well past it, so the write the call
		// gives up on is one the fake has already recorded.
		const (
			callTimeout = 2 * time.Second
			routeDelay  = 10 * time.Second
		)

		fake := newFakeGH(t, Route{
			Method:   "POST",
			Endpoint: fixtureIssuesEndpoint,
			Status:   201,
			Body:     map[string]any{"number": 1},
			Delay:    routeDelay,
		})
		client := newTimeoutClient(t, fake.Path, callTimeout)

		if err := github.CreateIssue(t.Context(), client, issue); !errors.Is(err, publish.ErrGitHub) {
			t.Fatalf("CreateIssue past its deadline = %v, want an error wrapping publish.ErrGitHub", err)
		}

		if calls := fake.Calls(t); len(calls) != 1 {
			t.Errorf("the timed-out issue made %d call(s), want exactly 1: a write is never retried", len(calls))
		}
	})
}

package github_test

// Group F of PR 4b: the report's publication (PRD #175 milestone 2, "Report
// and triage"; ADR 0040, "The publish program's GitHub side"). One commit on
// the run's own branch and one pull request, through the Git data API, in one
// order: every sha the API answers is the next call's value, the compare that
// proves the commit adds exactly the report runs before any ref points at it,
// an existing branch is a failed publish and no write follows a refused one. A
// write is never retried, a timed-out one included.

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/github"
	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// The writes of a report publication, in their order: a refused one leaves
// every later one unmade.
var reportWrites = []string{
	fixtureBlobsEndpoint,
	fixtureTreesEndpoint,
	fixtureCommitsEndpoint,
	fixtureRefsEndpoint,
	fixturePullsEndpoint,
}

// recordedBlob, recordedTree, recordedCommit, recordedRef and recordedPull are
// the bodies of the report's writes, as the fake gh recorded them.
type recordedBlob struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

type recordedTree struct {
	BaseTree string `json:"base_tree"`
	Tree     []struct {
		Path string `json:"path"`
		Mode string `json:"mode"`
		Type string `json:"type"`
		Sha  string `json:"sha"`
	} `json:"tree"`
}

type recordedCommit struct {
	Message string   `json:"message"`
	Tree    string   `json:"tree"`
	Parents []string `json:"parents"`
}

type recordedRef struct {
	Ref string `json:"ref"`
	Sha string `json:"sha"`
}

type recordedPull struct {
	Title               string `json:"title"`
	Body                string `json:"body"`
	Head                string `json:"head"`
	Base                string `json:"base"`
	MaintainerCanModify bool   `json:"maintainer_can_modify"`
	Draft               bool   `json:"draft"`
}

// fixturePlan returns the plan a report publication files: the report at the
// run's path and the run's templates.
func fixturePlan(t *testing.T) github.ReportPlan {
	t.Helper()

	return github.ReportPlan{
		Report:    publish.Rendered{Path: fixtureReportPath, Body: fixtureReportBody},
		Templates: fixtureTemplates(t, fixtureResult(t)),
	}
}

// mainHeadAnswer is main's head as the publish run reads it: the head ref,
// a commit, at sha.
func mainHeadAnswer(sha string) map[string]any {
	return map[string]any{
		"ref":    "refs/heads/main",
		"object": map[string]string{"type": "commit", "sha": sha},
	}
}

// baseCommitAnswer is main's head commit's answer: its tree is the base tree
// of the report's tree.
func baseCommitAnswer() map[string]any {
	return map[string]any{"sha": fixtureBaseCommitSHA, "tree": map[string]string{"sha": fixtureBaseTreeSHA}}
}

// auditedOnMainAnswer is the compare of the audited commit with main's head:
// the audited commit is main's head (identical) or an ancestor of it (ahead),
// none behind, the merge base the audited commit.
func auditedOnMainAnswer(status string) map[string]any {
	ahead := 1
	if status == "identical" {
		ahead = 0
	}

	return map[string]any{
		"status":            status,
		"ahead_by":          ahead,
		"behind_by":         0,
		"merge_base_commit": map[string]string{"sha": fixtureCommit},
	}
}

// auditedCompareEndpoint is step 3's compare: the audited commit against
// main's head.
func auditedCompareEndpoint() string {
	return fixtureRepoPrefix + "/compare/" + fixtureCommit + "..." + fixtureBaseCommitSHA
}

// baseCommitEndpoint is step 4's read of main's head commit.
func baseCommitEndpoint() string {
	return fixtureRepoPrefix + "/git/commits/" + fixtureBaseCommitSHA
}

// compareAnswer is the compare endpoint's answer for the given files: the
// report commit one commit ahead of main's head, on it, as a publication
// requires.
func compareAnswer(files ...map[string]string) map[string]any {
	list := make([]any, 0, len(files))
	for _, f := range files {
		list = append(list, f)
	}

	return map[string]any{
		"status":            "ahead",
		"ahead_by":          1,
		"behind_by":         0,
		"merge_base_commit": map[string]string{"sha": fixtureBaseCommitSHA},
		"files":             list,
	}
}

// reportCompareAnswer is the happy path's compare answer: exactly the run's
// report added.
func reportCompareAnswer() map[string]any {
	return compareAnswer(map[string]string{"filename": fixtureReportPath, "status": "added"})
}

// reportRoutes returns the happy path's answers: no branch yet, main's head,
// the audited commit on main, main's head commit, the blob, the tree, the
// commit, the compare, the ref and the pull request.
func reportRoutes() []Route {
	return []Route{
		{Method: "GET", Endpoint: fixtureBranchEndpoint, Status: 404, Body: map[string]string{"message": "Not Found"}},
		{Method: "GET", Endpoint: fixtureMainEndpoint, Status: 200, Body: mainHeadAnswer(fixtureBaseCommitSHA)},
		{Method: "GET", Endpoint: auditedCompareEndpoint(), Status: 200, Body: auditedOnMainAnswer("ahead")},
		{Method: "GET", Endpoint: baseCommitEndpoint(), Status: 200, Body: baseCommitAnswer()},
		{Method: "POST", Endpoint: fixtureBlobsEndpoint, Status: 201, Body: map[string]string{"sha": fixtureBlobSHA}},
		{Method: "POST", Endpoint: fixtureTreesEndpoint, Status: 201, Body: map[string]string{"sha": fixtureAnswerTreeSHA}},
		{Method: "POST", Endpoint: fixtureCommitsEndpoint, Status: 201, Body: map[string]string{"sha": fixtureReportCommitSHA}},
		{
			Method:   "GET",
			Endpoint: fixtureRepoPrefix + "/compare/" + fixtureBaseCommitSHA + "..." + fixtureReportCommitSHA,
			Status:   200,
			Body:     reportCompareAnswer(),
		},
		{
			Method:   "POST",
			Endpoint: fixtureRefsEndpoint,
			Status:   201,
			Body:     map[string]any{"ref": fixtureBranchRef, "object": map[string]string{"sha": fixtureReportCommitSHA}},
		},
		{Method: "POST", Endpoint: fixturePullsEndpoint, Status: 201, Body: map[string]any{"number": 1}},
	}
}

// newTimeoutClient returns a client for ghPath whose every call runs under
// timeout: the short deadline a route outlives.
func newTimeoutClient(t *testing.T, ghPath string, timeout time.Duration) *github.Client {
	t.Helper()

	return newTestClient(t, github.ClientConfig{
		GHPath:      ghPath,
		Token:       github.NewToken(fixtureToken(t)),
		TempDir:     t.TempDir(),
		Scope:       testScope(),
		CallTimeout: timeout,
	})
}

// endpointOf reads one recorded call as its method and endpoint, the shape the
// order comparison holds.
func endpointOf(c Call) string { return c.Method + " " + c.Endpoint }

// recordedBodies returns the bodies of every recorded call of a method and
// endpoint, decoded.
func recordedBodies[T any](t *testing.T, calls []Call, method, endpoint string) []T {
	t.Helper()

	var out []T

	for _, c := range calls {
		if c.Method != method || c.Endpoint != endpoint {
			continue
		}

		var v T
		if err := json.Unmarshal(c.Body, &v); err != nil {
			t.Fatalf("the recorded body of %s %s is no body: %v", method, endpoint, err)
		}

		out = append(out, v)
	}

	return out
}

// writesOf returns the endpoints of the recorded writes, in their order.
func writesOf(calls []Call) []string {
	var out []string

	for _, c := range calls {
		if c.Method == "POST" {
			out = append(out, c.Endpoint)
		}
	}

	return out
}

// TestPublishReportFilesTheReportAndItsPullRequest pins a whole publication:
// the calls, in one order, each next call carrying the sha the previous answer
// gave, and the compare that proves the commit adds exactly the report running
// before any ref points at it.
func TestPublishReportFilesTheReportAndItsPullRequest(t *testing.T) {
	t.Parallel()

	fake := newFakeGH(t, reportRoutes()...)
	client := newFixtureClient(t, fake.Path)
	plan := fixturePlan(t)

	if err := github.PublishReport(t.Context(), client, plan); err != nil {
		t.Fatalf("PublishReport = %v, want no error", err)
	}

	calls := fake.Calls(t)

	want := []string{
		"GET " + fixtureBranchEndpoint,
		"GET " + fixtureMainEndpoint,
		"GET " + auditedCompareEndpoint(),
		"GET " + baseCommitEndpoint(),
		"POST " + fixtureBlobsEndpoint,
		"POST " + fixtureTreesEndpoint,
		"POST " + fixtureCommitsEndpoint,
		"GET " + fixtureRepoPrefix + "/compare/" + fixtureBaseCommitSHA + "..." + fixtureReportCommitSHA,
		"POST " + fixtureRefsEndpoint,
		"POST " + fixturePullsEndpoint,
	}

	var got []string
	for _, c := range calls {
		got = append(got, endpointOf(c))
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("the publication's calls (-want +got):\n%s", diff)
	}

	// The blob is the report's body, exactly.
	blobs := recordedBodies[recordedBlob](t, calls, "POST", fixtureBlobsEndpoint)
	if len(blobs) != 1 {
		t.Fatalf("the publication made %d blob(s), want 1", len(blobs))
	}

	if blobs[0].Content != plan.Report.Body || blobs[0].Encoding != "utf-8" {
		t.Errorf("the blob is %+v, want the report's body with encoding utf-8", blobs[0])
	}

	// The tree's base is the tree of main's head commit's answer, and its one
	// entry is the report at the run's path, holding the blob's sha.
	trees := recordedBodies[recordedTree](t, calls, "POST", fixtureTreesEndpoint)
	if len(trees) != 1 {
		t.Fatalf("the publication made %d tree(s), want 1", len(trees))
	}

	if trees[0].BaseTree != fixtureBaseTreeSHA {
		t.Errorf("the tree's base is %q, want main's head commit's tree %q", trees[0].BaseTree, fixtureBaseTreeSHA)
	}

	if len(trees[0].Tree) != 1 {
		t.Fatalf("the tree holds %d entries, want 1: %+v", len(trees[0].Tree), trees[0].Tree)
	}

	entry := trees[0].Tree[0]
	if entry.Path != fixtureReportPath || entry.Mode != "100644" || entry.Type != "blob" || entry.Sha != fixtureBlobSHA {
		t.Errorf("the tree's entry is %+v, want the report at %q, mode 100644, type blob, sha %q", entry, fixtureReportPath, fixtureBlobSHA)
	}

	// The commit's tree is the tree's answer, its one parent main's head at
	// publish time, its message the run's.
	commits := recordedBodies[recordedCommit](t, calls, "POST", fixtureCommitsEndpoint)
	if len(commits) != 1 {
		t.Fatalf("the publication made %d commit(s), want 1", len(commits))
	}

	if commits[0].Tree != fixtureAnswerTreeSHA {
		t.Errorf("the commit's tree is %q, want the tree's answer %q", commits[0].Tree, fixtureAnswerTreeSHA)
	}

	if diff := cmp.Diff([]string{fixtureBaseCommitSHA}, commits[0].Parents); diff != "" {
		t.Errorf("the commit's parents (-want +got):\n%s", diff)
	}

	if commits[0].Message != plan.Templates.CommitMessage {
		t.Errorf("the commit's message is %q, want the run's %q", commits[0].Message, plan.Templates.CommitMessage)
	}

	// The compare is of main's head and the commit just made, and it runs
	// before the ref that points at that commit.
	compareIndex, refIndex := -1, -1

	for i, c := range calls {
		switch endpointOf(c) {
		case "GET " + fixtureRepoPrefix + "/compare/" + fixtureBaseCommitSHA + "..." + fixtureReportCommitSHA:
			compareIndex = i
		case "POST " + fixtureRefsEndpoint:
			refIndex = i
		}
	}

	if compareIndex < 0 || refIndex < 0 || compareIndex > refIndex {
		t.Errorf("the compare is call %d and the ref call %d, want the compare before the ref: no workflow runs an unproven commit",
			compareIndex, refIndex)
	}

	// The ref is this run's branch, at the commit's answer.
	refs := recordedBodies[recordedRef](t, calls, "POST", fixtureRefsEndpoint)
	if len(refs) != 1 {
		t.Fatalf("the publication made %d ref(s), want 1", len(refs))
	}

	if refs[0].Ref != fixtureBranchRef {
		t.Errorf("the ref is %q, want %q", refs[0].Ref, fixtureBranchRef)
	}

	if refs[0].Sha != fixtureReportCommitSHA {
		t.Errorf("the ref's sha is %q, want the commit's answer %q", refs[0].Sha, fixtureReportCommitSHA)
	}

	// The pull request is this run's, into main, no draft and no write for its
	// author.
	pulls := recordedBodies[recordedPull](t, calls, "POST", fixturePullsEndpoint)
	if len(pulls) != 1 {
		t.Fatalf("the publication made %d pull request(s), want 1", len(pulls))
	}

	pull := pulls[0]
	if pull.Title != plan.Templates.PRTitle || pull.Body != plan.Templates.PRBody {
		t.Errorf("the pull request's texts are %q, %q, want the run's", pull.Title, pull.Body)
	}

	if pull.Head != fixtureBranch || pull.Base != "main" || pull.Draft || pull.MaintainerCanModify {
		t.Errorf("the pull request is %+v, want head %q, base main, no draft and no maintainer edit", pull, fixtureBranch)
	}
}

// TestPublishReportRefusesAnExistingBranch pins the report branch of a run
// that ran already: the lookup answers 200, which is a failed publish - never
// the GitHub failure's outcome - and nothing is written.
func TestPublishReportRefusesAnExistingBranch(t *testing.T) {
	t.Parallel()

	fake := newFakeGH(t, Route{
		Method:   "GET",
		Endpoint: fixtureBranchEndpoint,
		Status:   200,
		Body:     map[string]any{"ref": fixtureBranchRef, "object": map[string]string{"sha": fixtureCommit}},
	})
	client := newFixtureClient(t, fake.Path)

	err := github.PublishReport(t.Context(), client, fixturePlan(t))
	if !errors.Is(err, github.ErrBranchExists) {
		t.Fatalf("PublishReport with an existing branch = %v, want an error wrapping ErrBranchExists", err)
	}

	outcome := publish.OutcomeOf(err)
	if outcome.Code() != 1 || outcome.Summary() != "publish failed: see runbook" {
		t.Errorf("the outcome is %q, %d, want the failed publish's line and code 1", outcome.Summary(), outcome.Code())
	}

	if writes := writesOf(fake.Calls(t)); len(writes) != 0 {
		t.Errorf("the run wrote %v, want nothing: an existing branch is no write", writes)
	}
}

// TestPublishReportRefusesABranchLookupItCannotRead pins a branch lookup that
// is neither absent nor present: any other status is GitHub's failure, and
// nothing follows.
func TestPublishReportRefusesABranchLookupItCannotRead(t *testing.T) {
	t.Parallel()

	fake := newFakeGH(t, Route{
		Method:   "GET",
		Endpoint: fixtureBranchEndpoint,
		Status:   500,
		Body:     map[string]string{"message": "the branch lookup failed"},
	})
	client := newFixtureClient(t, fake.Path)

	if err := github.PublishReport(t.Context(), client, fixturePlan(t)); !errors.Is(err, publish.ErrGitHub) {
		t.Fatalf("PublishReport with a failed branch lookup = %v, want an error wrapping publish.ErrGitHub", err)
	}

	if writes := writesOf(fake.Calls(t)); len(writes) != 0 {
		t.Errorf("the run wrote %v, want nothing: a failed lookup is no write", writes)
	}
}

// TestPublishReportRefusesACommitThatIsNotTheReport pins the compare check: the
// report commit must add exactly one file, the run's report, or no ref and no
// pull request follow.
func TestPublishReportRefusesACommitThatIsNotTheReport(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		files []map[string]string
	}{
		{
			name: "the report and another file",
			files: []map[string]string{
				{"filename": fixtureReportPath, "status": "added"},
				{"filename": "docs/security/audits/other.md", "status": "added"},
			},
		},
		{name: "the report modified", files: []map[string]string{{"filename": fixtureReportPath, "status": "modified"}}},
		{name: "another file added", files: []map[string]string{{"filename": "docs/security/audits/other.md", "status": "added"}}},
		{name: "no file at all", files: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "GET" && r.Endpoint == fixtureRepoPrefix+"/compare/"+fixtureBaseCommitSHA+"..."+fixtureReportCommitSHA {
					routes[i].Body = compareAnswer(tc.files...)
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, github.ErrReportDiff) {
				t.Fatalf("PublishReport with a compare of %+v = %v, want an error wrapping ErrReportDiff", tc.files, err)
			}

			if outcome := publish.OutcomeOf(err); outcome.Code() != 1 || outcome.Summary() != "publish failed: see runbook" {
				t.Errorf("the outcome is %q, %d, want the failed publish's line and code 1", outcome.Summary(), outcome.Code())
			}

			for _, c := range fake.Calls(t) {
				if c.Method == "POST" && (c.Endpoint == fixtureRefsEndpoint || c.Endpoint == fixturePullsEndpoint) {
					t.Errorf("the run made %s %s, want no ref and no pull request after a refused compare", c.Method, c.Endpoint)
				}
			}
		})
	}
}

// TestPublishReportRefusesAComparisonThatIsNotTheCommitOnTop pins the compare's
// other half: the report commit must be exactly one commit ahead of the audited
// commit, on it, or no ref and no pull request follow. The files alone are not
// enough: the diff is the net one from the merge base.
func TestPublishReportRefusesAComparisonThatIsNotTheCommitOnTop(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// answer changes the happy path's comparison so that it is no longer
		// one commit on the audited one.
		answer func() map[string]any
	}{
		{
			name: "a status that is not ahead",
			answer: func() map[string]any {
				a := reportCompareAnswer()
				a["status"] = "diverged"

				return a
			},
		},
		{
			name: "two commits ahead",
			answer: func() map[string]any {
				a := reportCompareAnswer()
				a["ahead_by"] = 2

				return a
			},
		},
		{
			name: "one commit behind",
			answer: func() map[string]any {
				a := reportCompareAnswer()
				a["behind_by"] = 1

				return a
			},
		},
		{
			name: "another merge base",
			answer: func() map[string]any {
				a := reportCompareAnswer()
				a["merge_base_commit"] = map[string]string{"sha": fixtureOtherCommitSHA}

				return a
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "GET" && r.Endpoint == fixtureRepoPrefix+"/compare/"+fixtureBaseCommitSHA+"..."+fixtureReportCommitSHA {
					routes[i].Body = tc.answer()
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, github.ErrReportDiff) {
				t.Fatalf("PublishReport with a comparison of %s = %v, want an error wrapping ErrReportDiff", tc.name, err)
			}

			if outcome := publish.OutcomeOf(err); outcome.Code() != 1 || outcome.Summary() != "publish failed: see runbook" {
				t.Errorf("the outcome is %q, %d, want the failed publish's line and code 1", outcome.Summary(), outcome.Code())
			}

			for _, c := range fake.Calls(t) {
				if c.Method == "POST" && (c.Endpoint == fixtureRefsEndpoint || c.Endpoint == fixturePullsEndpoint) {
					t.Errorf("the run made %s %s, want no ref and no pull request after a refused compare", c.Method, c.Endpoint)
				}
			}
		})
	}
}

// TestPublishReportRefusesAPlanThatIsNotTheRuns pins the plan's path and
// branch: the plan must be this run's, checked before gh runs. An empty branch
// is no exception, since the report's branch is the run's alone.
func TestPublishReportRefusesAPlanThatIsNotTheRuns(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// change makes the plan one PublishReport must refuse.
		change func(plan *github.ReportPlan)
	}{
		{name: "an empty branch", change: func(plan *github.ReportPlan) { plan.Templates.Branch = "" }},
		{
			name: "another branch",
			change: func(plan *github.ReportPlan) {
				plan.Templates.Branch = "security-audit/2026-12-04-" + fixtureRunID
			},
		},
		{name: "another path", change: func(plan *github.ReportPlan) { plan.Report.Path = "docs/security/audits/other.md" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := newFakeGH(t)
			client := newFixtureClient(t, fake.Path)

			plan := fixturePlan(t)
			tc.change(&plan)

			if err := github.PublishReport(t.Context(), client, plan); !errors.Is(err, github.ErrEndpointRefused) {
				t.Fatalf("PublishReport with %s = %v, want an error wrapping ErrEndpointRefused", tc.name, err)
			}

			if calls := fake.Calls(t); len(calls) != 0 {
				t.Errorf("the refused plan made %d call(s), want none: the plan is checked before gh runs", len(calls))
			}
		})
	}
}

// TestPublishReportStopsAtTheFirstRefusedWrite pins every write: a 422 through
// the write helper is GitHub's failure, and no later write is made.
func TestPublishReportStopsAtTheFirstRefusedWrite(t *testing.T) {
	t.Parallel()

	for i, endpoint := range reportWrites {
		t.Run(endpoint, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for j, r := range routes {
				if r.Method == "POST" && r.Endpoint == endpoint {
					routes[j].Status = 422
					routes[j].Body = map[string]string{"message": "the write was refused"}
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, publish.ErrGitHub) {
				t.Fatalf("PublishReport with a 422 on %s = %v, want an error wrapping publish.ErrGitHub", endpoint, err)
			}

			want := reportWrites[:i+1]
			if diff := cmp.Diff(want, writesOf(fake.Calls(t))); diff != "" {
				t.Errorf("the writes made (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPublishReportNeverRetriesAWrite pins the write that outlives its call's
// deadline: it is one refused write, not a second attempt, and nothing follows
// it (ADR 0040, "The publish program's GitHub side").
func TestPublishReportNeverRetriesAWrite(t *testing.T) {
	t.Parallel()

	// callTimeout is generous for a race-built fake gh, which is slow to start
	// under the detector; routeDelay is well past it, so the write the call gives
	// up on is one the fake has already recorded.
	const (
		callTimeout = 2 * time.Second
		routeDelay  = 10 * time.Second
	)

	for _, tc := range []struct {
		name     string
		endpoint string
		// want are the writes made up to and including the timed-out one.
		want []string
	}{
		{name: "the blob", endpoint: fixtureBlobsEndpoint, want: []string{fixtureBlobsEndpoint}},
		{name: "the ref", endpoint: fixtureRefsEndpoint, want: reportWrites[:4]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "POST" && r.Endpoint == tc.endpoint {
					routes[i].Delay = routeDelay
				}
			}

			fake := newFakeGH(t, routes...)
			client := newTimeoutClient(t, fake.Path, callTimeout)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, publish.ErrGitHub) {
				t.Fatalf("PublishReport with a write past its deadline = %v, want an error wrapping publish.ErrGitHub", err)
			}

			if diff := cmp.Diff(tc.want, writesOf(fake.Calls(t))); diff != "" {
				t.Errorf("the writes made (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPublishReportRefusesAnAnswerWithoutItsSha pins the binding's other side:
// an answer whose sha (or tree.sha) is missing, is no 40-hex value or names
// another commit than the audited one is GitHub's failure, and the next write
// is never made.
func TestPublishReportRefusesAnAnswerWithoutItsSha(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// breakIt changes the routes so that one answer holds no usable sha.
		breakIt func([]Route) []Route
	}{
		{
			name: "main's head commit answer without its tree",
			breakIt: func(routes []Route) []Route {
				for i, r := range routes {
					if r.Method == "GET" && r.Endpoint == baseCommitEndpoint() {
						routes[i].Body = map[string]any{"sha": fixtureBaseCommitSHA}
					}
				}

				return routes
			},
		},
		{
			name: "main's head commit answer naming another commit",
			breakIt: func(routes []Route) []Route {
				for i, r := range routes {
					if r.Method == "GET" && r.Endpoint == baseCommitEndpoint() {
						routes[i].Body = map[string]any{"sha": fixtureOtherCommitSHA, "tree": map[string]string{"sha": fixtureBaseTreeSHA}}
					}
				}

				return routes
			},
		},
		{
			name: "a blob answer with a sha that is no sha",
			breakIt: func(routes []Route) []Route {
				for i, r := range routes {
					if r.Method == "POST" && r.Endpoint == fixtureBlobsEndpoint {
						routes[i].Body = map[string]string{"sha": "not-a-sha"}
					}
				}

				return routes
			},
		},
		{
			name: "a tree answer without its sha",
			breakIt: func(routes []Route) []Route {
				for i, r := range routes {
					if r.Method == "POST" && r.Endpoint == fixtureTreesEndpoint {
						routes[i].Body = map[string]string{"url": "https://api.github.com/"}
					}
				}

				return routes
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := newFakeGH(t, tc.breakIt(reportRoutes())...)
			client := newFixtureClient(t, fake.Path)

			if err := github.PublishReport(t.Context(), client, fixturePlan(t)); !errors.Is(err, publish.ErrGitHub) {
				t.Fatalf("PublishReport = %v, want an error wrapping publish.ErrGitHub", err)
			}

			for _, c := range fake.Calls(t) {
				if c.Method == "POST" && c.Endpoint == fixturePullsEndpoint {
					t.Errorf("the run opened a pull request after an answer without a usable sha")
				}
			}
		})
	}
}

// TestPublishReportRefusesAMainHeadItCannotUse pins step 2: main's head must
// be refs/heads/main, a commit at a 40-hex lowercase sha, or the publish is
// GitHub's failure and nothing follows.
func TestPublishReportRefusesAMainHeadItCannotUse(t *testing.T) {
	t.Parallel()

	const wantSummary = "GitHub call failed: reading main's head: see runbook"

	for _, tc := range []struct {
		name   string
		status int
		body   any
	}{
		{name: "a non-200 answer", status: 500, body: map[string]string{"message": "the read failed"}},
		{
			name: "another ref", status: 200,
			body: map[string]any{"ref": "refs/heads/other", "object": map[string]string{"type": "commit", "sha": fixtureBaseCommitSHA}},
		},
		{
			name: "a tag object", status: 200,
			body: map[string]any{"ref": "refs/heads/main", "object": map[string]string{"type": "tag", "sha": fixtureBaseCommitSHA}},
		},
		{
			name: "a sha that is not 40 hex", status: 200,
			body: map[string]any{"ref": "refs/heads/main", "object": map[string]string{"type": "commit", "sha": "not-a-sha"}},
		},
		{
			name: "an uppercase sha", status: 200,
			body: map[string]any{"ref": "refs/heads/main", "object": map[string]string{"type": "commit", "sha": strings.ToUpper(fixtureBaseCommitSHA)}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "GET" && r.Endpoint == fixtureMainEndpoint {
					routes[i] = Route{Method: "GET", Endpoint: fixtureMainEndpoint, Status: tc.status, Body: tc.body}
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, publish.ErrGitHub) {
				t.Fatalf("PublishReport with %s = %v, want an error wrapping publish.ErrGitHub", tc.name, err)
			}

			outcome := publish.OutcomeOf(err)
			if outcome.Code() != 8 || outcome.Summary() != wantSummary {
				t.Errorf("the outcome is %q, %d, want %q and code 8", outcome.Summary(), outcome.Code(), wantSummary)
			}

			calls := fake.Calls(t)
			if len(calls) != 2 {
				t.Errorf("the publication made %d call(s), want 2 (the branch and main's head): nothing follows a refused main head", len(calls))
			}

			if writes := writesOf(calls); len(writes) != 0 {
				t.Errorf("the publication wrote %v, want nothing after a refused main head", writes)
			}
		})
	}
}

// TestPublishReportAcceptsTheAuditedCommitOnMainHead pins step 3's accepted
// answers: the audited commit is main's head or an ancestor of it, none behind,
// with the audited commit as the merge base.
func TestPublishReportAcceptsTheAuditedCommitOnMainHead(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"ahead", "identical"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "GET" && r.Endpoint == auditedCompareEndpoint() {
					routes[i].Body = auditedOnMainAnswer(status)
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			if err := github.PublishReport(t.Context(), client, fixturePlan(t)); err != nil {
				t.Fatalf("PublishReport with the audited commit %s main's head = %v, want no error", status, err)
			}

			for _, c := range fake.Calls(t) {
				if c.Endpoint == fixtureCommitEndpoint {
					t.Errorf("the publication read the audited commit (%s %s), want only main's head commit", c.Method, c.Endpoint)
				}
			}
		})
	}
}

// TestPublishReportRefusesAnAuditedCommitNotOnMainHead pins step 3's refused
// comparisons: the audited commit must be main's head or an ancestor of it,
// none behind, or no write follows.
func TestPublishReportRefusesAnAuditedCommitNotOnMainHead(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{name: "a status behind", body: auditedOnMainAnswer("behind")},
		{name: "a status diverged", body: auditedOnMainAnswer("diverged")},
		{
			name: "one or more commits behind",
			body: func() map[string]any {
				a := auditedOnMainAnswer("ahead")
				a["behind_by"] = 1

				return a
			}(),
		},
		{
			name: "another merge base",
			body: func() map[string]any {
				a := auditedOnMainAnswer("ahead")
				a["merge_base_commit"] = map[string]string{"sha": fixtureOtherCommitSHA}

				return a
			}(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "GET" && r.Endpoint == auditedCompareEndpoint() {
					routes[i].Body = tc.body
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, github.ErrReportDiff) {
				t.Fatalf("PublishReport with %s = %v, want an error wrapping ErrReportDiff", tc.name, err)
			}

			outcome := publish.OutcomeOf(err)
			if outcome.Code() != 1 || outcome.Summary() != "publish failed: see runbook" {
				t.Errorf("the outcome is %q, %d, want the failed publish's line and code 1", outcome.Summary(), outcome.Code())
			}

			calls := fake.Calls(t)
			if len(calls) != 3 {
				t.Errorf("the publication made %d call(s), want 3 (branch, main's head and the compare): nothing is written before step 3 passes", len(calls))
			}

			if writes := writesOf(calls); len(writes) != 0 {
				t.Errorf("the publication wrote %v, want nothing before step 3 passes", writes)
			}
		})
	}
}

// TestPublishReportRefusesAnAuditedCompareItCannotRead pins step 3's other
// side: another status or a body that is no comparison is GitHub's failure,
// and nothing is written.
func TestPublishReportRefusesAnAuditedCompareItCannotRead(t *testing.T) {
	t.Parallel()

	const wantSummary = "GitHub call failed: comparing the audited commit with main's head: see runbook"

	for _, tc := range []struct {
		name   string
		status int
		body   any
	}{
		{name: "a non-200 status", status: 500, body: map[string]string{"message": "the compare failed"}},
		{name: "a body that is no comparison", status: 200, body: []any{"not", "a", "comparison"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "GET" && r.Endpoint == auditedCompareEndpoint() {
					routes[i] = Route{Method: "GET", Endpoint: auditedCompareEndpoint(), Status: tc.status, Body: tc.body}
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, publish.ErrGitHub) {
				t.Fatalf("PublishReport with %s = %v, want an error wrapping publish.ErrGitHub", tc.name, err)
			}

			outcome := publish.OutcomeOf(err)
			if outcome.Code() != 8 || outcome.Summary() != wantSummary {
				t.Errorf("the outcome is %q, %d, want %q and code 8", outcome.Summary(), outcome.Code(), wantSummary)
			}

			calls := fake.Calls(t)
			if len(calls) != 3 {
				t.Errorf("the publication made %d call(s), want 3: nothing follows a refused audited compare", len(calls))
			}

			if writes := writesOf(calls); len(writes) != 0 {
				t.Errorf("the publication wrote %v, want nothing before step 3 passes", writes)
			}
		})
	}
}

// TestPublishReportRefusesAMainHeadCommitItCannotUse pins step 4: main's head
// commit's answer must carry the base sha and a 40-hex tree.sha, or the publish
// is GitHub's failure and no write follows.
func TestPublishReportRefusesAMainHeadCommitItCannotUse(t *testing.T) {
	t.Parallel()

	const wantSummary = "GitHub call failed: reading main's head commit: see runbook"

	for _, tc := range []struct {
		name   string
		status int
		body   any
	}{
		{name: "a non-200 answer", status: 500, body: map[string]string{"message": "the read failed"}},
		{name: "another commit's sha", status: 200, body: map[string]any{"sha": fixtureOtherCommitSHA, "tree": map[string]string{"sha": fixtureBaseTreeSHA}}},
		{name: "no tree", status: 200, body: map[string]any{"sha": fixtureBaseCommitSHA}},
		{name: "a tree that is no sha", status: 200, body: map[string]any{"sha": fixtureBaseCommitSHA, "tree": map[string]string{"sha": "not-a-sha"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "GET" && r.Endpoint == baseCommitEndpoint() {
					routes[i] = Route{Method: "GET", Endpoint: baseCommitEndpoint(), Status: tc.status, Body: tc.body}
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, publish.ErrGitHub) {
				t.Fatalf("PublishReport with %s = %v, want an error wrapping publish.ErrGitHub", tc.name, err)
			}

			outcome := publish.OutcomeOf(err)
			if outcome.Code() != 8 || outcome.Summary() != wantSummary {
				t.Errorf("the outcome is %q, %d, want %q and code 8", outcome.Summary(), outcome.Code(), wantSummary)
			}

			calls := fake.Calls(t)
			if len(calls) != 4 {
				t.Errorf("the publication made %d call(s), want 4: nothing follows a refused main head commit", len(calls))
			}

			if writes := writesOf(calls); len(writes) != 0 {
				t.Errorf("the publication wrote %v, want no write after a refused main head commit", writes)
			}
		})
	}
}

// TestPublishReportRefusesAReportCompareItCannotRead pins step 8's other side:
// another status or a body that is no comparison is GitHub's failure, and no
// ref and no pull request follow.
func TestPublishReportRefusesAReportCompareItCannotRead(t *testing.T) {
	t.Parallel()

	const wantSummary = "GitHub call failed: comparing main's head with the report's: see runbook"

	for _, tc := range []struct {
		name   string
		status int
		body   any
	}{
		{name: "a non-200 status", status: 500, body: map[string]string{"message": "the compare failed"}},
		{name: "a body that is no comparison", status: 200, body: []any{"not", "a", "comparison"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "GET" && r.Endpoint == fixtureRepoPrefix+"/compare/"+fixtureBaseCommitSHA+"..."+fixtureReportCommitSHA {
					routes[i] = Route{Method: "GET", Endpoint: r.Endpoint, Status: tc.status, Body: tc.body}
				}
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, publish.ErrGitHub) {
				t.Fatalf("PublishReport with %s = %v, want an error wrapping publish.ErrGitHub", tc.name, err)
			}

			outcome := publish.OutcomeOf(err)
			if outcome.Code() != 8 || outcome.Summary() != wantSummary {
				t.Errorf("the outcome is %q, %d, want %q and code 8", outcome.Summary(), outcome.Code(), wantSummary)
			}

			calls := fake.Calls(t)
			if diff := cmp.Diff(reportWrites[:3], writesOf(calls)); diff != "" {
				t.Errorf("the publication's writes (-want +got):\n%s", diff)
			}

			for _, c := range calls {
				if c.Method == "POST" && (c.Endpoint == fixtureRefsEndpoint || c.Endpoint == fixturePullsEndpoint) {
					t.Errorf("the publication made %s %s, want no ref and no pull request after a refused compare", c.Method, c.Endpoint)
				}
			}
		})
	}
}

// TestPublishReportRefusesARefAndChecksMainHeadAgain pins step 9's refusal:
// the publish reads main's head once more, and only a valid answer with another
// sha names the race; every other answer keeps the ordinary refusal. Either is
// GitHub's failure (exit 8), one extra call is made and nothing follows it.
func TestPublishReportRefusesARefAndChecksMainHeadAgain(t *testing.T) {
	t.Parallel()

	const (
		wantSame    = "GitHub call failed: writing the report's branch: see runbook"
		wantMoved   = "GitHub call failed: writing the report's branch as main moved: see runbook"
		beforeRef   = 9
		withRecheck = beforeRef + 1
	)

	for _, tc := range []struct {
		name string
		// followUp, when non-nil, answers the second read of main's head.
		followUp *Route
		want     string
	}{
		{
			name:     "main moved to another commit",
			followUp: &Route{Method: "GET", Endpoint: fixtureMainEndpoint, Status: 200, Body: mainHeadAnswer(fixtureOtherCommitSHA)},
			want:     wantMoved,
		},
		{name: "main unmoved", want: wantSame},
		{
			name:     "the recheck is not 200",
			followUp: &Route{Method: "GET", Endpoint: fixtureMainEndpoint, Status: 500, Body: map[string]string{"message": "the read failed"}},
			want:     wantSame,
		},
		{
			name:     "the recheck's body is malformed",
			followUp: &Route{Method: "GET", Endpoint: fixtureMainEndpoint, Status: 200, Body: map[string]string{"ref": "refs/heads/main"}},
			want:     wantSame,
		},
		{
			name:     "gh fails on the recheck",
			followUp: &Route{Method: "GET", Endpoint: fixtureMainEndpoint, Status: 0, Body: mainHeadAnswer(fixtureOtherCommitSHA)},
			want:     wantSame,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			for i, r := range routes {
				if r.Method == "POST" && r.Endpoint == fixtureRefsEndpoint {
					routes[i].Status = 422
					routes[i].Body = map[string]string{"message": "the ref was refused"}
				}
			}

			if tc.followUp != nil {
				routes = append(routes, *tc.followUp)
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))
			if !errors.Is(err, publish.ErrGitHub) {
				t.Fatalf("PublishReport with a refused ref and %s = %v, want an error wrapping publish.ErrGitHub", tc.name, err)
			}

			outcome := publish.OutcomeOf(err)
			if outcome.Code() != 8 || outcome.Summary() != tc.want {
				t.Errorf("the outcome is %q, %d, want %q and code 8", outcome.Summary(), outcome.Code(), tc.want)
			}

			calls := fake.Calls(t)
			if len(calls) != withRecheck {
				t.Errorf("the publication made %d call(s), want %d: a refused ref makes exactly one more call", len(calls), withRecheck)
			}

			if len(calls) == withRecheck && endpointOf(calls[withRecheck-1]) != "GET "+fixtureMainEndpoint {
				t.Errorf("the call after the refused ref is %q, want GET %s and nothing after it", endpointOf(calls[withRecheck-1]), fixtureMainEndpoint)
			}

			if diff := cmp.Diff(reportWrites[:4], writesOf(calls)); diff != "" {
				t.Errorf("the publication's writes (-want +got):\n%s", diff)
			}

			for _, c := range calls {
				if c.Method == "POST" && c.Endpoint == fixturePullsEndpoint {
					t.Errorf("the publication opened a pull request after a refused ref")
				}
			}
		})
	}
}

// TestPublishReportKeepsTheAnswersOutOfItsErrors pins what no refusal prints:
// the response's text and the run's repository are in no error.
func TestPublishReportKeepsTheAnswersOutOfItsErrors(t *testing.T) {
	t.Parallel()

	routes := reportRoutes()
	for i, r := range routes {
		if r.Method == "POST" && r.Endpoint == fixturePullsEndpoint {
			routes[i].Status = 422
			routes[i].Body = map[string]string{"message": releaseMarker}
		}
	}

	fake := newFakeGH(t, routes...)
	client := newFixtureClient(t, fake.Path)

	err := github.PublishReport(t.Context(), client, fixturePlan(t))
	if err == nil {
		t.Fatal("PublishReport with a refused pull request = nil, want an error")
	}

	for _, hidden := range []string{releaseMarker, fixtureRepository, "https://", fixtureBranch, fakeOutputMarker} {
		if strings.Contains(err.Error(), hidden) {
			t.Errorf("the error names %q: %v", hidden, err)
		}
	}
}

// TestReportWritesCoverEveryWriteOfTheOrder pins the test's own list: the
// writes the refusals walk are the writes a publication makes, so a write the
// implementation adds without the tests is a case the order test fails.
func TestReportWritesCoverEveryWriteOfTheOrder(t *testing.T) {
	t.Parallel()

	var fromRoutes []string

	for _, r := range reportRoutes() {
		if r.Method == "POST" {
			fromRoutes = append(fromRoutes, r.Endpoint)
		}
	}

	if diff := cmp.Diff(fromRoutes, reportWrites); diff != "" {
		t.Errorf("the report's writes (-want +got):\n%s", diff)
	}
}

// TestPublishReportClearsTheBaseOnEveryReturn pins the base's lifetime: main's
// head is bound only while PublishReport runs. Once it returns - on success or
// on a refusal after the read - the scope's Base is cleared, so a later call on
// the same client can neither parent a commit on it nor compare against it:
// the endpoint table refuses both before gh runs.
func TestPublishReportClearsTheBaseOnEveryReturn(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// breakRoutes turns the happy path into a refusal after main's head was read and bound.
		breakRoutes func([]Route) []Route
	}{
		{name: "after a published report"},
		{
			name: "after a refusal after the base is bound",
			breakRoutes: func(routes []Route) []Route {
				for i, r := range routes {
					if r.Method == "POST" && r.Endpoint == fixtureBlobsEndpoint {
						routes[i].Status = 500
						routes[i].Body = map[string]string{"message": "the blob was refused"}
					}
				}

				return routes
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			routes := reportRoutes()
			if tc.breakRoutes != nil {
				routes = tc.breakRoutes(routes)
			}

			fake := newFakeGH(t, routes...)
			client := newFixtureClient(t, fake.Path)

			err := github.PublishReport(t.Context(), client, fixturePlan(t))

			switch {
			case tc.breakRoutes == nil && err != nil:
				t.Fatalf("PublishReport = %v, want no error", err)
			case tc.breakRoutes != nil && !errors.Is(err, publish.ErrGitHub):
				t.Fatalf("PublishReport = %v, want an error wrapping publish.ErrGitHub", err)
			}

			before := len(fake.Calls(t))

			commitBody := map[string]any{
				"message": "a commit after the report",
				"tree":    fixtureAnswerTreeSHA,
				"parents": []string{fixtureBaseCommitSHA},
			}

			if _, err := client.Call(t.Context(), github.Request{Method: "POST", Endpoint: fixtureCommitsEndpoint, Body: commitBody}); !errors.Is(err, github.ErrEndpointRefused) {
				t.Errorf("Call(POST %s parented on the base after PublishReport returned) = %v, want an error wrapping ErrEndpointRefused: the base is bound only while PublishReport runs", fixtureCommitsEndpoint, err)
			}

			compareEndpoint := fixtureRepoPrefix + "/compare/" + fixtureBaseCommitSHA + "..." + fixtureReportCommitSHA
			if _, err := client.Call(t.Context(), github.Request{Method: "GET", Endpoint: compareEndpoint}); !errors.Is(err, github.ErrEndpointRefused) {
				t.Errorf("Call(GET %s naming the base after PublishReport returned) = %v, want an error wrapping ErrEndpointRefused: the base is bound only while PublishReport runs", compareEndpoint, err)
			}

			if after := len(fake.Calls(t)); after != before {
				t.Errorf("the refused calls ran gh %d time(s), want 0: the base must be cleared before the endpoint table allows them", after-before)
			}
		})
	}
}

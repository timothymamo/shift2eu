package ratchet_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/timothymamo/shift2eu/ci/pdfuacheck/internal/ratchet"
)

const (
	ruleMarkInfo = "ISO 14289-1:2014 6.2-1"
	ruleTagged   = "ISO 14289-1:2014 7.1-3"
	ruleMetadata = "ISO 14289-1:2014 7.1-8"
	ruleFont     = "ISO 14289-1:2014 7.21.4.1-1"
	marker       = "report-empty.golden.pdf"
	otherFile    = "assess-all.pdf.golden"
	aPageFile    = "A-page.pdf"

	iso14289 = "ISO 14289-1:2014"

	defaultListPath = "test/pdfua/expected-failures.txt"

	pdfuaProfile = "PDF/UA-1 validation profile"
	pdfaProfile  = "PDF/A-1B validation profile"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}

	return data
}

// reportJSON wraps job JSON objects in a minimal veraPDF report.
func reportJSON(jobs ...string) []byte {
	return []byte(`{"report":{"jobs":[` + strings.Join(jobs, ",") + `]}}`)
}

// reportWithSummaryJSON wraps jobs and a batch summary in a minimal veraPDF report.
func reportWithSummaryJSON(summary string, jobs ...string) []byte {
	return []byte(`{"report":{"jobs":[` + strings.Join(jobs, ",") + `],"batchSummary":` + summary + `}}`)
}

func jobJSON(name, result string) string {
	return fmt.Sprintf(`{"itemDetails":{"name":%q},"validationResult":[%s]}`, name, result)
}

func bareJobJSON(name string) string {
	return fmt.Sprintf(`{"itemDetails":{"name":%q}}`, name)
}

func emptyResultsJobJSON(name string) string {
	return fmt.Sprintf(`{"itemDetails":{"name":%q},"validationResult":[]}`, name)
}

func taskExceptionJobJSON(name, exceptionType string) string {
	return fmt.Sprintf(`{"itemDetails":{"name":%q},"taskException":{"type":%q,"exception":"Couldn't parse stream","exceptionMessage":"Exception: Couldn't parse stream"}}`,
		name, exceptionType)
}

func taskExceptionWithResultJobJSON(name, exceptionType string) string {
	return fmt.Sprintf(`{"itemDetails":{"name":%q},"taskException":{"type":%q,"exception":"Couldn't parse stream","exceptionMessage":"Exception: Couldn't parse stream"},"validationResult":[%s]}`,
		name, exceptionType, resultJSON("normal", pdfuaProfile))
}

// nameMissingJobJSON builds a job whose itemDetails has no name field.
func nameMissingJobJSON(result string) string {
	return fmt.Sprintf(`{"itemDetails":{},"validationResult":[%s]}`, result)
}

func validJobJSON(name string) string {
	return jobJSON(name, resultJSON("normal", pdfuaProfile))
}

func resultJSON(jobEndStatus, profileName string, rules ...string) string {
	return fmt.Sprintf(`{"details":{"ruleSummaries":[%s]},"jobEndStatus":%q,"profileName":%q}`,
		strings.Join(rules, ","), jobEndStatus, profileName)
}

func ruleJSON(status, specification, clause string, testNumber int) string {
	return fmt.Sprintf(`{"status":%q,"specification":%q,"clause":%q,"testNumber":%d}`,
		status, specification, clause, testNumber)
}

func batchSummaryJSON(outOfMemory, veraExceptions, failedParsingJobs, failedEncryptedJobs int) string {
	return fmt.Sprintf(`{"outOfMemory":%d,"veraExceptions":%d,"failedParsingJobs":%d,"failedEncryptedJobs":%d}`,
		outOfMemory, veraExceptions, failedParsingJobs, failedEncryptedJobs)
}

// TestCommittedExpectedFailureListIsEmpty pins PRD #891 milestone 3's empty
// expected-failure list: the committed list holds no rule, only comments and
// blank lines, so any veraPDF failure fails the run.
func TestCommittedExpectedFailureListIsEmpty(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "test", "pdfua", "expected-failures.txt"))
	if err != nil {
		t.Fatalf("read the committed expected-failure list: %v", err)
	}

	rules, err := ratchet.ParseList(data)
	if err != nil {
		t.Fatalf("ParseList(the committed list) error = %v, want nil", err)
	}

	if len(rules) != 0 {
		t.Errorf("the committed expected-failure list holds %d rule(s) %v, want none: PRD #891 milestone 3 empties the list so any failure fails the run", len(rules), rules)
	}
}

func TestListPath(t *testing.T) {
	t.Parallel()

	if ratchet.ListPath != "test/pdfua/expected-failures.txt" {
		t.Errorf("ratchet.ListPath = %q, want %q", ratchet.ListPath, "test/pdfua/expected-failures.txt")
	}
}

func TestParseReport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		data        []byte
		want        ratchet.Report
		wantErr     bool
		errContains []string
	}{
		{
			name: "reports each failed rule once per file using the base file name and rule ID in sorted order",
			data: readFixture(t, "report.json"),
			want: ratchet.Report{
				Files: []string{otherFile, marker},
				Failures: []ratchet.Failure{
					{File: otherFile, Rule: ruleTagged},
					{File: otherFile, Rule: ruleMetadata},
					{File: marker, Rule: ruleTagged},
					{File: marker, Rule: ruleFont},
				},
			},
		},
		{
			// report-passed.json is hand-made: no golden is a valid PDF/UA-1 file yet.
			name: "a report with no failed rules has no failures but still names its files",
			data: readFixture(t, "report-passed.json"),
			want: ratchet.Report{Files: []string{"compliant.pdf"}},
		},
		{
			name: "a passed rule summary is excluded from failures and its file is still listed",
			data: reportJSON(jobJSON("/data/passed.pdf",
				resultJSON("normal", pdfuaProfile, ruleJSON("passed", iso14289, "7.1", 3)))),
			want: ratchet.Report{Files: []string{"passed.pdf"}},
		},
		{
			name: "a rule repeated within one job is one failure",
			data: reportJSON(jobJSON("/data/repeated.pdf",
				resultJSON("normal", pdfuaProfile,
					ruleJSON("failed", iso14289, "7.1", 3),
					ruleJSON("failed", iso14289, "7.1", 3)))),
			want: ratchet.Report{
				Files:    []string{"repeated.pdf"},
				Failures: []ratchet.Failure{{File: "repeated.pdf", Rule: ruleTagged}},
			},
		},
		{
			name: "a batch summary with no failures is accepted",
			data: reportWithSummaryJSON(batchSummaryJSON(0, 0, 0, 0), validJobJSON("/data/ok.pdf")),
			want: ratchet.Report{Files: []string{"ok.pdf"}},
		},
		{
			name:    "malformed JSON is an error",
			data:    []byte(`{"report":{"jobs":[{"itemDetails":`),
			wantErr: true,
		},
		{
			name:    "empty input is an error",
			data:    []byte{},
			wantErr: true,
		},
		{
			name:    "nil input is an error",
			data:    nil,
			wantErr: true,
		},
		{
			name:    "an empty report with no files is an error",
			data:    []byte(`{"report":{"jobs":[]}}`),
			wantErr: true,
		},
		{
			name:    "a report with no jobs field is an error",
			data:    []byte(`{}`),
			wantErr: true,
		},
		{
			name:        "a file veraPDF could not parse is an error naming the file",
			data:        readFixture(t, "report-parse-error.json"),
			wantErr:     true,
			errContains: []string{"broken.pdf"},
		},
		{
			name: "a taskException job beside a valid job is an error naming its file",
			data: reportJSON(
				validJobJSON("/data/ok.pdf"),
				taskExceptionJobJSON("/data/broken.pdf", "PARSE"),
			),
			wantErr:     true,
			errContains: []string{"broken.pdf"},
		},
		{
			name:        "a job with neither validationResult nor taskException is an error naming the file",
			data:        reportJSON(bareJobJSON("/data/no-result.pdf")),
			wantErr:     true,
			errContains: []string{"no-result.pdf"},
		},
		{
			name:        "a job with an empty validationResult array is an error naming the file",
			data:        reportJSON(emptyResultsJobJSON("/data/empty-result.pdf")),
			wantErr:     true,
			errContains: []string{"empty-result.pdf"},
		},
		{
			name:        "a VALIDATE taskException with no validationResult is an error naming the file",
			data:        reportJSON(taskExceptionJobJSON("/data/validate-exception.pdf", "VALIDATE")),
			wantErr:     true,
			errContains: []string{"validate-exception.pdf"},
		},
		{
			name:        "a VALIDATE taskException beside a valid validationResult is an error naming the file",
			data:        reportJSON(taskExceptionWithResultJobJSON("/data/exception.pdf", "VALIDATE")),
			wantErr:     true,
			errContains: []string{"exception.pdf"},
		},
		{
			name:        "a PARSE taskException beside a valid validationResult is an error naming the file",
			data:        reportJSON(taskExceptionWithResultJobJSON("/data/parse-exception.pdf", "PARSE")),
			wantErr:     true,
			errContains: []string{"parse-exception.pdf"},
		},
		{
			name:    "a job with no itemDetails.name is an error",
			data:    reportJSON(nameMissingJobJSON(resultJSON("normal", pdfuaProfile))),
			wantErr: true,
		},
		{
			name:    "a job with an empty itemDetails.name is an error",
			data:    reportJSON(jobJSON("", resultJSON("normal", pdfuaProfile))),
			wantErr: true,
		},
		{
			name: "a validationResult whose jobEndStatus is timeout is an error naming the file",
			data: reportJSON(jobJSON("/data/timed-out.pdf",
				resultJSON("timeout", pdfuaProfile))),
			wantErr:     true,
			errContains: []string{"timed-out.pdf"},
		},
		{
			name: "a validationResult whose jobEndStatus is cancelled is an error naming the file",
			data: reportJSON(jobJSON("/data/cancelled.pdf",
				resultJSON("cancelled", pdfuaProfile))),
			wantErr:     true,
			errContains: []string{"cancelled.pdf"},
		},
		{
			name: "a validationResult with an empty jobEndStatus is an error naming the file",
			data: reportJSON(jobJSON("/data/empty-end-status.pdf",
				resultJSON("", pdfuaProfile))),
			wantErr:     true,
			errContains: []string{"empty-end-status.pdf"},
		},
		{
			name: "a validationResult with no jobEndStatus is an error naming the file",
			data: reportJSON(jobJSON("/data/no-end-status.pdf",
				`{"details":{"ruleSummaries":[]},"profileName":"PDF/UA-1 validation profile"}`)),
			wantErr:     true,
			errContains: []string{"no-end-status.pdf"},
		},
		{
			name: "a validationResult for another profile is an error naming the profile and file",
			data: reportJSON(jobJSON("/data/wrong-profile.pdf",
				resultJSON("normal", pdfaProfile))),
			wantErr:     true,
			errContains: []string{"wrong-profile.pdf", pdfaProfile},
		},
		{
			name: "a validationResult with an empty profileName is an error naming the file",
			data: reportJSON(jobJSON("/data/empty-profile.pdf",
				resultJSON("normal", ""))),
			wantErr:     true,
			errContains: []string{"empty-profile.pdf"},
		},
		{
			name: "a validationResult with no profileName is an error naming the file",
			data: reportJSON(jobJSON("/data/no-profile.pdf",
				`{"details":{"ruleSummaries":[]},"jobEndStatus":"normal"}`)),
			wantErr:     true,
			errContains: []string{"no-profile.pdf"},
		},
		{
			name: "a failed rule from another specification is an error naming the file",
			data: reportJSON(jobJSON("/data/wrong-spec.pdf",
				resultJSON("normal", pdfuaProfile,
					ruleJSON("failed", "ISO 32000-1:2008", "7.1", 3)))),
			wantErr:     true,
			errContains: []string{"wrong-spec.pdf"},
		},
		{
			name: "a failed rule summary with no clause is an error naming the file",
			data: reportJSON(jobJSON("/data/no-clause.pdf",
				resultJSON("normal", pdfuaProfile,
					`{"status":"failed","specification":"ISO 14289-1:2014","testNumber":3}`))),
			wantErr:     true,
			errContains: []string{"no-clause.pdf"},
		},
		{
			name: "a failed rule summary with an empty clause is an error naming the file",
			data: reportJSON(jobJSON("/data/empty-clause.pdf",
				resultJSON("normal", pdfuaProfile,
					ruleJSON("failed", iso14289, "", 3)))),
			wantErr:     true,
			errContains: []string{"empty-clause.pdf"},
		},
		{
			name: "a failed rule summary with no testNumber is an error naming the file",
			data: reportJSON(jobJSON("/data/no-test-number.pdf",
				resultJSON("normal", pdfuaProfile,
					`{"status":"failed","specification":"ISO 14289-1:2014","clause":"7.1"}`))),
			wantErr:     true,
			errContains: []string{"no-test-number.pdf"},
		},
		{
			name: "a failed rule summary with a zero testNumber is an error naming the file",
			data: reportJSON(jobJSON("/data/zero-test-number.pdf",
				resultJSON("normal", pdfuaProfile,
					ruleJSON("failed", iso14289, "7.1", 0)))),
			wantErr:     true,
			errContains: []string{"zero-test-number.pdf"},
		},
		{
			name: "a rule summary with an unknown status is an error naming the file",
			data: reportJSON(jobJSON("/data/unknown-status.pdf",
				resultJSON("normal", pdfuaProfile,
					ruleJSON("warning", iso14289, "7.1", 3)))),
			wantErr:     true,
			errContains: []string{"unknown-status.pdf"},
		},
		{
			name: "a rule summary with an empty status is an error naming the file",
			data: reportJSON(jobJSON("/data/empty-status.pdf",
				resultJSON("normal", pdfuaProfile,
					ruleJSON("", iso14289, "7.1", 3)))),
			wantErr:     true,
			errContains: []string{"empty-status.pdf"},
		},
		{
			name: "a rule summary with no status is an error naming the file",
			data: reportJSON(jobJSON("/data/no-status.pdf",
				resultJSON("normal", pdfuaProfile,
					`{"specification":"ISO 14289-1:2014","clause":"7.1","testNumber":3}`))),
			wantErr:     true,
			errContains: []string{"no-status.pdf"},
		},
		{
			name: "a batch summary reporting outOfMemory is an error",
			data: reportWithSummaryJSON(batchSummaryJSON(1, 0, 0, 0),
				validJobJSON("/data/ok.pdf")),
			wantErr: true,
		},
		{
			name: "a batch summary reporting veraExceptions is an error",
			data: reportWithSummaryJSON(batchSummaryJSON(0, 1, 0, 0),
				validJobJSON("/data/ok.pdf")),
			wantErr: true,
		},
		{
			name: "a batch summary reporting failedParsingJobs is an error",
			data: reportWithSummaryJSON(batchSummaryJSON(0, 0, 1, 0),
				validJobJSON("/data/ok.pdf")),
			wantErr: true,
		},
		{
			name: "a batch summary reporting failedEncryptedJobs is an error",
			data: reportWithSummaryJSON(batchSummaryJSON(0, 0, 0, 1),
				validJobJSON("/data/ok.pdf")),
			wantErr: true,
		},
		{
			name: "two jobs with the same base name are an error naming the ambiguous file",
			data: reportJSON(
				validJobJSON("/data/one/page.pdf"),
				validJobJSON("/data/two/page.pdf"),
			),
			wantErr:     true,
			errContains: []string{"page.pdf"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ratchet.ParseReport(tc.data)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseReport() error = nil, want error; report = %+v", got)
				}

				for _, want := range tc.errContains {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("ParseReport() error = %q, want it to contain %q", err, want)
					}
				}

				return
			}

			if err != nil {
				t.Fatalf("ParseReport() error = %v, want nil", err)
			}

			if diff := cmp.Diff(tc.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("ParseReport() report mismatch (-want +got):\n%s", diff)
			}

			again, err := ratchet.ParseReport(tc.data)
			if err != nil {
				t.Fatalf("ParseReport() second call error = %v, want nil", err)
			}

			if diff := cmp.Diff(got, again, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("ParseReport() is not deterministic (-first +second):\n%s", diff)
			}
		})
	}
}

func errorNamesLine(err error, line int) bool {
	pattern := fmt.Sprintf(`(^|[^0-9])%d([^0-9]|$)`, line)
	return regexp.MustCompile(pattern).MatchString(err.Error())
}

func listWithBadLine(line string) string {
	return "# generated list\n\n# keep rules\n\n" + line + "\n"
}

func TestParseList(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		data        string
		want        []string
		wantErr     bool
		errContains string
		wantLine    int
	}{
		{
			name: "ignores comments and blank lines and trims surrounding space",
			data: "# rules today's goldens fail\n\n  ISO 14289-1:2014 7.1-3  \n" +
				"ISO 14289-1:2014 7.21.4.1-1\n   # indented comment\n   \nISO 14289-1:2014 6.2-1\n",
			want: []string{ruleTagged, ruleFont, ruleMarkInfo},
		},
		{
			name: "a CRLF list parses the same as the LF list and trims tabs and spaces",
			data: "# rules today's goldens fail\r\n\r\n\t" + ruleTagged + " \t\r\n" +
				ruleFont + "\r\n",
			want: []string{ruleTagged, ruleFont},
		},
		{
			name: "an empty or comment-only list is accepted",
			data: "# nothing yet\n\n",
		},
		{
			name:        "a duplicate rule is an error naming the rule",
			data:        "ISO 14289-1:2014 7.1-3\n  ISO 14289-1:2014 7.1-3  \n",
			wantErr:     true,
			errContains: ruleTagged,
		},
		{
			name:     "a rule without its specification is an error naming its line number",
			data:     listWithBadLine("7.1-3"),
			wantErr:  true,
			wantLine: 5,
		},
		{
			name:     "a non-rule line is an error naming its line number",
			data:     listWithBadLine("foo"),
			wantErr:  true,
			wantLine: 5,
		},
		{
			name:     "a rule with a doubled inner space is an error naming its line number",
			data:     listWithBadLine("ISO 14289-1:2014  7.1-3"),
			wantErr:  true,
			wantLine: 5,
		},
		{
			name:     "a rule with a trailing inline comment is an error naming its line number",
			data:     listWithBadLine("ISO 14289-1:2014 7.1-3 # why"),
			wantErr:  true,
			wantLine: 5,
		},
		{
			name:     "a rule from another specification is an error naming its line number",
			data:     listWithBadLine("ISO 32000-1:2008 7.1-3"),
			wantErr:  true,
			wantLine: 5,
		},
		{
			name:     "a rule without a test number is an error naming its line number",
			data:     listWithBadLine("ISO 14289-1:2014 7"),
			wantErr:  true,
			wantLine: 5,
		},
		{
			name:     "a rule with a non-numeric clause and test number is an error naming its line number",
			data:     listWithBadLine("ISO 14289-1:2014 q-w"),
			wantErr:  true,
			wantLine: 5,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ratchet.ParseList([]byte(tc.data))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseList() error = nil, want error; rules = %v", got)
				}

				if tc.errContains != "" && !strings.Contains(err.Error(), tc.errContains) {
					t.Errorf("ParseList() error = %q, want it to contain %q", err, tc.errContains)
				}

				if tc.wantLine > 0 && !errorNamesLine(err, tc.wantLine) {
					t.Errorf("ParseList() error = %q, want it to name line %d", err, tc.wantLine)
				}

				return
			}

			if err != nil {
				t.Fatalf("ParseList() error = %v, want nil", err)
			}

			if diff := cmp.Diff(tc.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("ParseList() rules mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()

	unlistedIn := func(file, rule, listPath string) ratchet.Problem {
		return ratchet.Problem(file + ": " + rule + " failed but is not listed in " + listPath)
	}
	staleIn := func(rule, listPath string) ratchet.Problem {
		return ratchet.Problem(rule + ": no golden fails this rule; remove it from " + listPath)
	}
	unlisted := func(file, rule string) ratchet.Problem {
		return unlistedIn(file, rule, defaultListPath)
	}
	stale := func(rule string) ratchet.Problem {
		return staleIn(rule, defaultListPath)
	}
	missing := func(file string) ratchet.Problem {
		return ratchet.Problem(file + ": not in veraPDF's report; every golden must be validated")
	}
	notGolden := func(file string) ratchet.Problem {
		return ratchet.Problem(file + ": in veraPDF's report but not a golden")
	}

	tests := []struct {
		name      string
		report    ratchet.Report
		wantFiles []string
		expected  []string
		listPath  string
		want      []ratchet.Problem
	}{
		{
			name:     "an exact match passes",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{otherFile, marker},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleTagged},
					{File: otherFile, Rule: ruleFont},
				},
			},
			wantFiles: []string{marker, otherFile},
			expected:  []string{ruleTagged, ruleFont},
		},
		{
			name:      "a report with no failures passes with an empty expected-failure list",
			listPath:  defaultListPath,
			report:    ratchet.Report{Files: []string{marker}},
			wantFiles: []string{marker},
			expected:  nil,
		},
		{
			name:     "any failure fails with an empty expected-failure list, naming the file and the rule",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files:    []string{marker},
				Failures: []ratchet.Failure{{File: marker, Rule: ruleFont}},
			},
			wantFiles: []string{marker},
			expected:  nil,
			want:      []ratchet.Problem{unlisted(marker, ruleFont)},
		},
		{
			name:     "an unlisted failing rule names the file and the rule",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{marker},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleTagged},
					{File: marker, Rule: ruleFont},
				},
			},
			wantFiles: []string{marker},
			expected:  []string{ruleTagged},
			want:      []ratchet.Problem{unlisted(marker, ruleFont)},
		},
		{
			name:     "a listed rule no file fails says to remove it from the list",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files:    []string{marker},
				Failures: []ratchet.Failure{{File: marker, Rule: ruleTagged}},
			},
			wantFiles: []string{marker},
			expected:  []string{ruleTagged, ruleFont},
			want:      []ratchet.Problem{stale(ruleFont)},
		},
		{
			name:     "an unlisted failure and a stale listed rule are both reported in sorted order",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{marker, otherFile},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleTagged},
					{File: otherFile, Rule: ruleMetadata},
				},
			},
			wantFiles: []string{marker, otherFile},
			expected:  []string{ruleTagged, ruleFont},
			want: []ratchet.Problem{
				stale(ruleFont),
				unlisted(otherFile, ruleMetadata),
			},
		},
		{
			name:     "the same rule failing in several files is listed once",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{marker, otherFile},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleTagged},
					{File: otherFile, Rule: ruleTagged},
				},
			},
			wantFiles: []string{marker, otherFile},
			expected:  []string{ruleTagged},
		},
		{
			name:     "an unlisted rule failing in several files is one problem per file",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{otherFile, marker},
				Failures: []ratchet.Failure{
					{File: otherFile, Rule: ruleTagged},
					{File: marker, Rule: ruleTagged},
				},
			},
			wantFiles: []string{marker, otherFile},
			expected:  nil,
			want: []ratchet.Problem{
				unlisted(otherFile, ruleTagged),
				unlisted(marker, ruleTagged),
			},
		},
		{
			name:     "input order does not change the result (forward)",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{marker, otherFile},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleTagged},
					{File: otherFile, Rule: ruleFont},
					{File: marker, Rule: ruleMetadata},
				},
			},
			wantFiles: []string{marker, otherFile},
			expected:  []string{ruleTagged, ruleMarkInfo},
			want: []ratchet.Problem{
				stale(ruleMarkInfo),
				unlisted(otherFile, ruleFont),
				unlisted(marker, ruleMetadata),
			},
		},
		{
			name:     "input order does not change the result (reversed)",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{otherFile, marker},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleMetadata},
					{File: otherFile, Rule: ruleFont},
					{File: marker, Rule: ruleTagged},
				},
			},
			wantFiles: []string{otherFile, marker},
			expected:  []string{ruleMarkInfo, ruleTagged},
			want: []ratchet.Problem{
				stale(ruleMarkInfo),
				unlisted(otherFile, ruleFont),
				unlisted(marker, ruleMetadata),
			},
		},
		{
			name:      "a golden missing from the report is a problem",
			listPath:  defaultListPath,
			report:    ratchet.Report{Files: []string{marker}},
			wantFiles: []string{marker, otherFile},
			want:      []ratchet.Problem{missing(otherFile)},
		},
		{
			name:      "a reported file that is not a golden is a problem",
			listPath:  defaultListPath,
			report:    ratchet.Report{Files: []string{marker, "stray.pdf"}},
			wantFiles: []string{marker},
			want:      []ratchet.Problem{notGolden("stray.pdf")},
		},
		{
			name:      "an empty wantFiles list is a problem",
			listPath:  defaultListPath,
			report:    ratchet.Report{},
			wantFiles: nil,
			want:      []ratchet.Problem{"no golden PDF to validate"},
		},
		{
			name:     "two identical failures give one problem",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{marker},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleFont},
					{File: marker, Rule: ruleFont},
				},
			},
			wantFiles: []string{marker},
			want:      []ratchet.Problem{unlisted(marker, ruleFont)},
		},
		{
			name:     "two stale rules and two unlisted failures are sorted by rendered message (forward)",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{marker},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleMetadata},
					{File: marker, Rule: ruleFont},
				},
			},
			wantFiles: []string{marker},
			expected:  []string{ruleMarkInfo, ruleTagged},
			want: []ratchet.Problem{
				stale(ruleMarkInfo),
				stale(ruleTagged),
				unlisted(marker, ruleMetadata),
				unlisted(marker, ruleFont),
			},
		},
		{
			name:     "two stale rules and two unlisted failures are sorted by rendered message (reversed)",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{marker},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleFont},
					{File: marker, Rule: ruleMetadata},
				},
			},
			wantFiles: []string{marker},
			expected:  []string{ruleTagged, ruleMarkInfo},
			want: []ratchet.Problem{
				stale(ruleMarkInfo),
				stale(ruleTagged),
				unlisted(marker, ruleMetadata),
				unlisted(marker, ruleFont),
			},
		},
		{
			name:     "an unlisted problem whose file name sorts before a stale rule is ordered by rendered message (forward)",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{aPageFile, marker},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleTagged},
					{File: aPageFile, Rule: ruleFont},
				},
			},
			wantFiles: []string{marker, aPageFile},
			expected:  []string{ruleTagged, ruleMetadata},
			want: []ratchet.Problem{
				unlisted(aPageFile, ruleFont),
				stale(ruleMetadata),
			},
		},
		{
			name:     "an unlisted problem whose file name sorts before a stale rule is ordered by rendered message (reversed)",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{marker, aPageFile},
				Failures: []ratchet.Failure{
					{File: aPageFile, Rule: ruleFont},
					{File: marker, Rule: ruleTagged},
				},
			},
			wantFiles: []string{aPageFile, marker},
			expected:  []string{ruleMetadata, ruleTagged},
			want: []ratchet.Problem{
				unlisted(aPageFile, ruleFont),
				stale(ruleMetadata),
			},
		},
		{
			name:     "missing, unlisted, stale and not-a-golden problems are sorted by rendered message (forward)",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{"C-failing.pdf", "A-stray.pdf"},
				Failures: []ratchet.Failure{
					{File: "C-failing.pdf", Rule: ruleFont},
				},
			},
			wantFiles: []string{"Z-missing.pdf", "C-failing.pdf"},
			expected:  []string{ruleTagged, ruleMetadata},
			want: []ratchet.Problem{
				notGolden("A-stray.pdf"),
				unlisted("C-failing.pdf", ruleFont),
				stale(ruleTagged),
				stale(ruleMetadata),
				missing("Z-missing.pdf"),
			},
		},
		{
			name:     "missing, unlisted, stale and not-a-golden problems are sorted by rendered message (reversed)",
			listPath: defaultListPath,
			report: ratchet.Report{
				Files: []string{"A-stray.pdf", "C-failing.pdf"},
				Failures: []ratchet.Failure{
					{File: "C-failing.pdf", Rule: ruleFont},
				},
			},
			wantFiles: []string{"C-failing.pdf", "Z-missing.pdf"},
			expected:  []string{ruleMetadata, ruleTagged},
			want: []ratchet.Problem{
				notGolden("A-stray.pdf"),
				unlisted("C-failing.pdf", ruleFont),
				stale(ruleTagged),
				stale(ruleMetadata),
				missing("Z-missing.pdf"),
			},
		},
		{
			name: "problem messages name the list path the caller gave, not the repository default",
			report: ratchet.Report{
				Files: []string{marker},
				Failures: []ratchet.Failure{
					{File: marker, Rule: ruleFont},
				},
			},
			wantFiles: []string{marker},
			expected:  []string{ruleTagged},
			listPath:  "other/list.txt",
			want: []ratchet.Problem{
				staleIn(ruleTagged, "other/list.txt"),
				unlistedIn(marker, ruleFont, "other/list.txt"),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := ratchet.Check(tc.report, tc.wantFiles, tc.expected, tc.listPath)

			if diff := cmp.Diff(tc.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("Check() problems mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

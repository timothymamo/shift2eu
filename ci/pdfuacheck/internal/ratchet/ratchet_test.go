package ratchet_test

import (
	"os"
	"path/filepath"
	"slices"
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
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}

	return data
}

// sortedFailures returns failures sorted by file and rule, so a test does not
// depend on the order ParseReport happens to emit.
func sortedFailures(failures []ratchet.Failure) []ratchet.Failure {
	out := slices.Clone(failures)
	slices.SortFunc(out, func(a, b ratchet.Failure) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}

		return strings.Compare(a.Rule, b.Rule)
	})

	return out
}

func TestParseReport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		data        []byte
		want        []ratchet.Failure
		wantErr     bool
		errContains string
	}{
		{
			name: "reports each failed rule once per file using the base file name and rule ID",
			data: readFixture(t, "report.json"),
			want: []ratchet.Failure{
				{File: otherFile, Rule: ruleTagged},
				{File: otherFile, Rule: ruleMetadata},
				{File: marker, Rule: ruleTagged},
				{File: marker, Rule: ruleFont},
			},
		},
		{
			name: "a report with no failed rules has no failures",
			data: readFixture(t, "report-passed.json"),
		},
		{
			name:    "malformed JSON is an error",
			data:    []byte(`{"report":{"jobs":[{"itemDetails":`),
			wantErr: true,
		},
		{
			name:        "a file veraPDF could not parse is an error naming the file",
			data:        readFixture(t, "report-parse-error.json"),
			wantErr:     true,
			errContains: "broken.pdf",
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
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ratchet.ParseReport(tc.data)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseReport() error = nil, want error; failures = %v", got)
				}

				if tc.errContains != "" && !strings.Contains(err.Error(), tc.errContains) {
					t.Errorf("ParseReport() error = %q, want it to contain %q", err, tc.errContains)
				}

				return
			}

			if err != nil {
				t.Fatalf("ParseReport() error = %v, want nil", err)
			}

			if diff := cmp.Diff(sortedFailures(tc.want), sortedFailures(got), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("ParseReport() failures mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParseList(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		data        string
		want        []string
		wantErr     bool
		errContains string
	}{
		{
			name: "ignores comments and blank lines and trims surrounding space",
			data: "# rules today's goldens fail\n\n  ISO 14289-1:2014 7.1-3  \n" +
				"ISO 14289-1:2014 7.21.4.1-1\n   # indented comment\n   \nISO 14289-1:2014 6.2-1\n",
			want: []string{ruleTagged, ruleFont, ruleMarkInfo},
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

	unlisted := func(file, rule string) ratchet.Problem {
		return ratchet.Problem(file + ": " + rule + " failed but is not listed in test/pdfua/expected-failures.txt")
	}
	stale := func(rule string) ratchet.Problem {
		return ratchet.Problem(rule + ": no golden fails this rule; remove it from test/pdfua/expected-failures.txt")
	}

	tests := []struct {
		name     string
		failures []ratchet.Failure
		expected []string
		want     []ratchet.Problem
	}{
		{
			name: "an exact match passes",
			failures: []ratchet.Failure{
				{File: marker, Rule: ruleTagged},
				{File: otherFile, Rule: ruleFont},
			},
			expected: []string{ruleTagged, ruleFont},
		},
		{
			name: "an unlisted failing rule names the file and the rule",
			failures: []ratchet.Failure{
				{File: marker, Rule: ruleTagged},
				{File: marker, Rule: ruleFont},
			},
			expected: []string{ruleTagged},
			want:     []ratchet.Problem{unlisted(marker, ruleFont)},
		},
		{
			name: "a listed rule no file fails says to remove it from the list",
			failures: []ratchet.Failure{
				{File: marker, Rule: ruleTagged},
			},
			expected: []string{ruleTagged, ruleFont},
			want:     []ratchet.Problem{stale(ruleFont)},
		},
		{
			name: "an unlisted failure and a stale listed rule are both reported in sorted order",
			failures: []ratchet.Failure{
				{File: marker, Rule: ruleTagged},
				{File: otherFile, Rule: ruleMetadata},
			},
			expected: []string{ruleTagged, ruleFont},
			want: []ratchet.Problem{
				stale(ruleFont),
				unlisted(otherFile, ruleMetadata),
			},
		},
		{
			name: "the same rule failing in several files is listed once",
			failures: []ratchet.Failure{
				{File: marker, Rule: ruleTagged},
				{File: otherFile, Rule: ruleTagged},
			},
			expected: []string{ruleTagged},
		},
		{
			name: "an unlisted rule failing in several files is one problem per file",
			failures: []ratchet.Failure{
				{File: otherFile, Rule: ruleTagged},
				{File: marker, Rule: ruleTagged},
			},
			expected: nil,
			want: []ratchet.Problem{
				unlisted(otherFile, ruleTagged),
				unlisted(marker, ruleTagged),
			},
		},
		{
			name: "input order does not change the result (forward)",
			failures: []ratchet.Failure{
				{File: marker, Rule: ruleTagged},
				{File: otherFile, Rule: ruleFont},
				{File: marker, Rule: ruleMetadata},
			},
			expected: []string{ruleTagged, ruleMarkInfo},
			want: []ratchet.Problem{
				unlisted(otherFile, ruleFont),
				unlisted(marker, ruleMetadata),
			},
		},
		{
			name: "input order does not change the result (reversed)",
			failures: []ratchet.Failure{
				{File: marker, Rule: ruleMetadata},
				{File: otherFile, Rule: ruleFont},
				{File: marker, Rule: ruleTagged},
			},
			expected: []string{ruleMarkInfo, ruleTagged},
			want: []ratchet.Problem{
				unlisted(otherFile, ruleFont),
				unlisted(marker, ruleMetadata),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := ratchet.Check(tc.failures, tc.expected)

			if diff := cmp.Diff(tc.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("Check() problems mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

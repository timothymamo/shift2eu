// White-box tests of pdfuacheck's entry point: ci/pdfuacheck is a main
// package, so its tests are package main, the only way a test file reaches it
// (Go refuses an import of a main package).
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testRuleTagged   = "ISO 14289-1:2014 7.1-3"
	testRuleMetadata = "ISO 14289-1:2014 7.1-8"
	testRuleFont     = "ISO 14289-1:2014 7.21.4.1-1"

	testGolden = "empty.golden.pdf"
)

func testReportJSON(jobs ...string) string {
	return `{"report":{"jobs":[` + strings.Join(jobs, ",") + `]}}`
}

func testJobJSON(name string, rules ...string) string {
	return fmt.Sprintf(`{"itemDetails":{"name":%q},"validationResult":[{"details":{"ruleSummaries":[%s]},"jobEndStatus":"normal","profileName":"PDF/UA-1 validation profile"}]}`,
		name, strings.Join(rules, ","))
}

func testRuleJSON(clause string, testNumber int) string {
	return fmt.Sprintf(`{"status":"failed","specification":"ISO 14289-1:2014","clause":%q,"testNumber":%d}`,
		clause, testNumber)
}

// testWrite writes content to name in dir and returns its path.
func testWrite(t *testing.T, dir, name, content string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	return path
}

// TestRun pins the exit codes and streams of pdfuacheck: 0 with one summary
// line on stdout, 1 with one line per problem on stdout and a summary on
// stderr, and 2 with one line on stderr and nothing on stdout for a usage
// error, an unreadable file or malformed input. -report - reads the report from
// stdin, and the problems name the -list path the run was given.
func TestRun(t *testing.T) {
	t.Parallel()

	ruleTaggedJSON := testRuleJSON("7.1", 3)
	ruleFontJSON := testRuleJSON("7.21.4.1", 1)

	tests := []struct {
		name     string
		wantCode int
		// prepare writes the case's fixture files into dir and returns the
		// run's arguments, its stdin, the exact lines it must print on stdout
		// and substrings its stderr must hold.
		prepare func(t *testing.T, dir string) (args []string, stdin string, wantStdoutLines []string, wantStderrContains []string)
	}{
		{
			name:     "a clean run passes with one summary line on stdout",
			wantCode: 0,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(testJobJSON("/data/"+testGolden, ruleTaggedJSON)))
				list := testWrite(t, dir, "expected-failures.txt", testRuleTagged+"\n")

				return []string{"-report", report, "-list", list, testGolden}, "", []string{
					"pdfuacheck: passed: 1 golden PDFs checked, 1 expected-failure rules listed, each still failing, no other rule failing",
				}, nil
			},
		},
		{
			name:     "a clean run with an empty comment-only expected-failure list passes",
			wantCode: 0,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(testJobJSON("/data/"+testGolden)))
				list := testWrite(t, dir, "expected-failures.txt", "# no expected failures\n\n")

				return []string{"-report", report, "-list", list, testGolden}, "", []string{
					"pdfuacheck: passed: 1 golden PDFs checked, 0 expected-failure rules listed, each still failing, no other rule failing",
				}, nil
			},
		},
		{
			name:     "any failure with an empty comment-only expected-failure list fails naming the file and the rule",
			wantCode: 1,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(testJobJSON("/data/"+testGolden, ruleFontJSON)))
				list := testWrite(t, dir, "expected-failures.txt", "# no expected failures\n\n")

				return []string{"-report", report, "-list", list, testGolden}, "", []string{
					testGolden + ": " + testRuleFont + " failed but is not listed in " + list,
				}, []string{"1 problem(s)", list}
			},
		},
		{
			name:     "an unlisted failing rule and a stale listed rule are problems naming the -list path given",
			wantCode: 1,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(
					testJobJSON("/data/"+testGolden, ruleFontJSON, ruleTaggedJSON)))
				list := testWrite(t, dir, "expected-failures.txt", testRuleTagged+"\n"+testRuleMetadata+"\n")

				return []string{"-report", report, "-list", list, testGolden}, "", []string{
					testRuleMetadata + ": no golden fails this rule; remove it from " + list,
					testGolden + ": " + testRuleFont + " failed but is not listed in " + list,
				}, []string{"2 problem(s)", list}
			},
		},
		{
			name:     "a golden named on the command line but missing from the report is a problem",
			wantCode: 1,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(
					testJobJSON("/data/present.golden.pdf", ruleTaggedJSON)))
				list := testWrite(t, dir, "expected-failures.txt", testRuleTagged+"\n")

				return []string{"-report", report, "-list", list, "present.golden.pdf", "absent.golden.pdf"}, "", []string{
					"absent.golden.pdf: not in veraPDF's report; every golden must be validated",
				}, []string{"1 problem(s)", list}
			},
		},
		{
			name:     "naming no golden is a problem",
			wantCode: 1,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(
					testJobJSON("/data/"+testGolden, ruleTaggedJSON)))
				list := testWrite(t, dir, "expected-failures.txt", testRuleTagged+"\n")

				return []string{"-report", report, "-list", list}, "", []string{
					"no golden PDF to validate",
				}, []string{"1 problem(s)", list}
			},
		},
		{
			name:     "a report file that cannot be read is a usage error",
			wantCode: 2,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				list := testWrite(t, dir, "expected-failures.txt", "")
				absent := filepath.Join(dir, "absent-report.json")

				return []string{"-report", absent, "-list", list, testGolden}, "", nil, []string{"absent-report.json"}
			},
		},
		{
			name:     "a list file that cannot be read is a usage error",
			wantCode: 2,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(testJobJSON("/data/"+testGolden, ruleTaggedJSON)))
				absent := filepath.Join(dir, "absent-list.txt")

				return []string{"-report", report, "-list", absent, testGolden}, "", nil, []string{"absent-list.txt"}
			},
		},
		{
			name:     "a malformed report JSON is a usage error",
			wantCode: 2,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", `{"report":`)
				list := testWrite(t, dir, "expected-failures.txt", "")

				return []string{"-report", report, "-list", list, testGolden}, "", nil, []string{"veraPDF report"}
			},
		},
		{
			name:     "a malformed list line is a usage error",
			wantCode: 2,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(testJobJSON("/data/"+testGolden, ruleTaggedJSON)))
				list := testWrite(t, dir, "expected-failures.txt", "not a rule\n")

				return []string{"-report", report, "-list", list, testGolden}, "", nil, []string{list, "line 1"}
			},
		},
		{
			name:     "a missing -report prints the usage",
			wantCode: 2,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				list := testWrite(t, dir, "expected-failures.txt", "")

				return []string{"-list", list, testGolden}, "", nil, []string{"usage:", "-report"}
			},
		},
		{
			name:     "an unknown flag prints the usage",
			wantCode: 2,
			prepare: func(t *testing.T, _ string) ([]string, string, []string, []string) {
				t.Helper()

				return []string{"-bogus"}, "", nil, []string{"usage:", "-bogus"}
			},
		},
		{
			name:     "a run without -list reads the repository default list path",
			wantCode: 2,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				report := testWrite(t, dir, "report.json", testReportJSON(testJobJSON("/data/"+testGolden, ruleTaggedJSON)))

				return []string{"-report", report, testGolden}, "", nil, []string{"test/pdfua/expected-failures.txt"}
			},
		},
		{
			name:     "-report - reads the report from stdin",
			wantCode: 0,
			prepare: func(t *testing.T, dir string) ([]string, string, []string, []string) {
				t.Helper()

				list := testWrite(t, dir, "expected-failures.txt", testRuleTagged+"\n")
				stdin := testReportJSON(testJobJSON("/data/"+testGolden, ruleTaggedJSON))

				return []string{"-report", "-", "-list", list, testGolden}, stdin, []string{
					"pdfuacheck: passed: 1 golden PDFs checked, 1 expected-failure rules listed, each still failing, no other rule failing",
				}, nil
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			args, stdin, wantStdoutLines, wantStderrContains := tc.prepare(t, t.TempDir())

			var stdout, stderr bytes.Buffer

			code := run(args, strings.NewReader(stdin), &stdout, &stderr)

			if code != tc.wantCode {
				t.Fatalf("run() = %d, want %d; stdout %q, stderr %q", code, tc.wantCode, stdout.String(), stderr.String())
			}

			switch tc.wantCode {
			case 0:
				if stderr.Len() != 0 {
					t.Errorf("stderr = %q, want nothing for a passing run", stderr.String())
				}

				want := strings.Join(wantStdoutLines, "\n") + "\n"
				if stdout.String() != want {
					t.Errorf("stdout = %q, want %q", stdout.String(), want)
				}

			case 1:
				want := strings.Join(wantStdoutLines, "\n") + "\n"

				if stdout.String() != want {
					t.Errorf("stdout = %q, want %q", stdout.String(), want)
				}

				errOut := stderr.String()
				if !strings.HasSuffix(errOut, "\n") || strings.Count(errOut, "\n") != 1 {
					t.Errorf("stderr = %q, want one summary line ending in a line break", errOut)
				}

				for _, want := range wantStderrContains {
					if !strings.Contains(errOut, want) {
						t.Errorf("stderr = %q, want it to contain %q", errOut, want)
					}
				}

			case 2:
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want nothing for a usage error", stdout.String())
				}

				errOut := stderr.String()
				if !strings.HasSuffix(errOut, "\n") || strings.Count(errOut, "\n") != 1 {
					t.Errorf("stderr = %q, want one line ending in a line break", errOut)
				}

				for _, want := range wantStderrContains {
					if !strings.Contains(errOut, want) {
						t.Errorf("stderr = %q, want it to contain %q", errOut, want)
					}
				}
			}
		})
	}
}

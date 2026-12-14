package ratchet

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	// ListPath is the expected-failure list's path in the repository, the
	// default of pdfuacheck's -list flag.
	ListPath = "test/pdfua/expected-failures.txt"

	// Specification is the one specification a rule may come from:
	// PDF/UA-1.
	Specification = "ISO 14289-1:2014"

	// profileName is the name veraPDF gives its PDF/UA-1 profile.
	profileName = "PDF/UA-1 validation profile"

	// endNormal is the jobEndStatus of a validation that ran to its end.
	endNormal = "normal"
)

// ruleID is the grammar of a rule: the specification, one space, the clause
// (dot-separated numbers), a hyphen and the test number.
var ruleID = regexp.MustCompile(`^` + regexp.QuoteMeta(Specification) + ` [0-9]+(?:\.[0-9]+)*-[0-9]+$`)

// Failure is one rule veraPDF reports failed for one file.
type Failure struct {
	// File is the file's base name.
	File string
	// Rule is "<specification> <clause>-<testNumber>".
	Rule string
}

// Report is what ParseReport reads from veraPDF's JSON report.
type Report struct {
	// Files are the base names of the files veraPDF validated, sorted.
	Files []string
	// Failures are the failed rules, sorted by file and rule, each once.
	Failures []Failure
}

// Problem is one line of the verdict.
type Problem string

var (
	errNoFiles      = errors.New("the veraPDF report names no file")
	errUnnamedFile  = errors.New("the veraPDF report has a job with no file name")
	errNoGoldenFile = Problem("no golden PDF to validate")
)

// report is the part of veraPDF's JSON report ParseReport reads.
type report struct {
	Report *struct {
		Jobs         []job         `json:"jobs"`
		BatchSummary *batchSummary `json:"batchSummary"`
	} `json:"report"`
}

type batchSummary struct {
	OutOfMemory         int `json:"outOfMemory"`
	VeraExceptions      int `json:"veraExceptions"`
	FailedParsingJobs   int `json:"failedParsingJobs"`
	FailedEncryptedJobs int `json:"failedEncryptedJobs"`
}

type job struct {
	ItemDetails struct {
		Name string `json:"name"`
	} `json:"itemDetails"`
	TaskException *struct {
		Type             string `json:"type"`
		ExceptionMessage string `json:"exceptionMessage"`
	} `json:"taskException"`
	ValidationResult []validationResult `json:"validationResult"`
}

type validationResult struct {
	Details struct {
		RuleSummaries []ruleSummary `json:"ruleSummaries"`
	} `json:"details"`
	JobEndStatus string `json:"jobEndStatus"`
	ProfileName  string `json:"profileName"`
}

type ruleSummary struct {
	Status        string `json:"status"`
	Specification string `json:"specification"`
	Clause        string `json:"clause"`
	TestNumber    int    `json:"testNumber"`
}

// ParseReport reads veraPDF's JSON report of a PDF/UA-1 run. Anything that
// means a file was not fully validated against PDF/UA-1 is an error: malformed
// JSON, no file, a job with no file name, two files with one base name, a
// task exception, no validation result, a validation that did not end
// normally or ran another profile, a rule summary with an unknown status or
// from another specification or with no clause or test number, and a batch
// summary that counts an out-of-memory, an exception, a parsing or an
// encryption failure.
func ParseReport(data []byte) (Report, error) {
	var r report
	if err := json.Unmarshal(data, &r); err != nil {
		return Report{}, fmt.Errorf("parse the veraPDF report: %w", err)
	}

	if r.Report == nil || len(r.Report.Jobs) == 0 {
		return Report{}, errNoFiles
	}

	var out Report

	for _, j := range r.Report.Jobs {
		file, failures, err := parseJob(j)
		if err != nil {
			return Report{}, err
		}

		if slices.Contains(out.Files, file) {
			return Report{}, fmt.Errorf("the veraPDF report names two files %s: base names must be unique", file)
		}

		out.Files = append(out.Files, file)
		out.Failures = append(out.Failures, failures...)
	}

	// After the jobs, so a job's own error names its file.
	if err := checkBatch(r.Report.BatchSummary); err != nil {
		return Report{}, err
	}

	slices.Sort(out.Files)
	slices.SortFunc(out.Failures, compareFailures)
	out.Failures = slices.Compact(out.Failures)

	return out, nil
}

func checkBatch(b *batchSummary) error {
	if b == nil {
		return nil
	}

	if b.OutOfMemory != 0 || b.VeraExceptions != 0 || b.FailedParsingJobs != 0 || b.FailedEncryptedJobs != 0 {
		return fmt.Errorf("veraPDF's batch summary reports %d out of memory, %d exceptions, %d parsing and %d encryption failures",
			b.OutOfMemory, b.VeraExceptions, b.FailedParsingJobs, b.FailedEncryptedJobs)
	}

	return nil
}

// parseJob returns one job's file base name and its failures.
func parseJob(j job) (string, []Failure, error) {
	if j.ItemDetails.Name == "" {
		return "", nil, errUnnamedFile
	}

	file := path.Base(j.ItemDetails.Name)

	if j.TaskException != nil {
		return "", nil, fmt.Errorf("veraPDF could not process %s (%s): %s", file, j.TaskException.Type, j.TaskException.ExceptionMessage)
	}

	if len(j.ValidationResult) == 0 {
		return "", nil, fmt.Errorf("veraPDF reports no validation result for %s", file)
	}

	var failures []Failure

	for _, result := range j.ValidationResult {
		if result.JobEndStatus != endNormal {
			return "", nil, fmt.Errorf("veraPDF's validation of %s ended %q, not %q", file, result.JobEndStatus, endNormal)
		}

		if result.ProfileName != profileName {
			return "", nil, fmt.Errorf("veraPDF validated %s with the profile %q, not %q", file, result.ProfileName, profileName)
		}

		for _, rule := range result.Details.RuleSummaries {
			id, failed, err := parseRule(rule)
			if err != nil {
				return "", nil, fmt.Errorf("veraPDF's report for %s: %w", file, err)
			}

			if failed {
				failures = append(failures, Failure{File: file, Rule: id})
			}
		}
	}

	return file, failures, nil
}

// parseRule returns a rule summary's ID and whether it failed.
func parseRule(rule ruleSummary) (string, bool, error) {
	var failed bool

	switch rule.Status {
	case "failed":
		failed = true
	case "passed":
	default:
		return "", false, fmt.Errorf("a rule summary has the status %q, neither passed nor failed", rule.Status)
	}

	if rule.Specification != Specification {
		return "", false, fmt.Errorf("a rule summary is from %q, not %s", rule.Specification, Specification)
	}

	if rule.Clause == "" || rule.TestNumber <= 0 {
		return "", false, fmt.Errorf("a rule summary has the clause %q and test number %d", rule.Clause, rule.TestNumber)
	}

	id := fmt.Sprintf("%s %s-%d", rule.Specification, rule.Clause, rule.TestNumber)
	if !ruleID.MatchString(id) {
		return "", false, fmt.Errorf("a rule summary names the rule %q", id)
	}

	return id, failed, nil
}

func compareFailures(a, b Failure) int {
	if c := strings.Compare(a.File, b.File); c != 0 {
		return c
	}

	return strings.Compare(a.Rule, b.Rule)
}

// ParseList returns the rules of the expected-failure list in file order:
// one per line, surrounding space trimmed, "#" comments and blank lines
// ignored. A line that is not exactly one PDF/UA-1 rule
// ("ISO 14289-1:2014 <clause>-<testNumber>") is an error naming its line
// number, and a rule listed twice is an error naming the rule. The errors
// name no path: ParseList is given bytes, so the caller names the file it
// read.
func ParseList(data []byte) ([]string, error) {
	var rules []string

	number := 0

	for line := range strings.Lines(string(data)) {
		number++

		rule := strings.TrimSpace(line)
		if rule == "" || strings.HasPrefix(rule, "#") {
			continue
		}

		if !ruleID.MatchString(rule) {
			return nil, fmt.Errorf("line %d: %q is not a rule %q", number, rule, Specification+" <clause>-<testNumber>")
		}

		if slices.Contains(rules, rule) {
			return nil, fmt.Errorf("line %d: %s is listed twice", number, rule)
		}

		rules = append(rules, rule)
	}

	return rules, nil
}

// Check returns the problems of a run, sorted by their text, each once:
//
//   - no golden at all;
//   - a golden the report does not name, and a file it names that is no golden;
//   - a file failing a rule the expected list does not name, once per file;
//   - a listed rule no file fails, which must leave the list.
//
// The last two name the list by listPath, the path the list was read from.
// None means the run passes.
func Check(r Report, goldens, expected []string, listPath string) []Problem {
	if len(goldens) == 0 {
		return []Problem{errNoGoldenFile}
	}

	var problems []Problem

	for _, g := range goldens {
		if !slices.Contains(r.Files, g) {
			problems = append(problems, Problem(g+": not in veraPDF's report; every golden must be validated"))
		}
	}

	for _, f := range r.Files {
		if !slices.Contains(goldens, f) {
			problems = append(problems, Problem(f+": in veraPDF's report but not a golden"))
		}
	}

	failed := make(map[string]bool, len(r.Failures))

	for _, f := range r.Failures {
		failed[f.Rule] = true

		if !slices.Contains(expected, f.Rule) {
			problems = append(problems, Problem(fmt.Sprintf("%s: %s failed but is not listed in %s", f.File, f.Rule, listPath)))
		}
	}

	for _, rule := range expected {
		if !failed[rule] {
			problems = append(problems, Problem(fmt.Sprintf("%s: no golden fails this rule; remove it from %s", rule, listPath)))
		}
	}

	slices.Sort(problems)

	return slices.Compact(problems)
}

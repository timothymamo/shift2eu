package check

import (
	"regexp"
	"slices"
)

// AuditWhyIDs returns the why ids a not-run.txt line of the checks job may end
// in, for the test that holds the list to ci/auditpublish/internal/publish/
// vocabulary.go's whyNotRun in both directions (review round L of PR 5c, K7):
// the list is unexported because the check alone reads it, and a test that is no
// part of the module's build is the only caller it has. It returns a copy, so a
// caller that sorts it (review round M of PR 5c) moves no slice the check reads.
func AuditWhyIDs() []string {
	return slices.Clone(auditWhyIDs)
}

// RequiredLiteral is requiredLiteral, for the test that holds the literal it
// reads from a pattern to text every match holds (issue #799).
func RequiredLiteral(pattern string) string {
	return requiredLiteral(pattern)
}

// stringMatcher is the methods guardedRegexp guards, which regexp.Regexp has
// too.
type stringMatcher interface {
	MatchString(s string) bool
	FindString(s string) string
	FindStringIndex(s string) []int
	FindStringSubmatch(s string) []string
	FindStringSubmatchIndex(s string) []int
	FindAllString(s string, n int) []string
	FindAllStringIndex(s string, n int) [][]int
	FindAllStringSubmatch(s string, n int) [][]string
	FindAllStringSubmatchIndex(s string, n int) [][]int
}

// GuardedAndPlain returns what every guarded method returns for s, once from
// pattern compiled by mustCompile and once by regexp.MustCompile, for the test
// that holds the guard to the regexp's own answers (issue #799).
func GuardedAndPlain(pattern, s string) (guarded, plain []any) {
	return matcherResults(mustCompile(pattern), s), matcherResults(regexp.MustCompile(pattern), s)
}

func matcherResults(m stringMatcher, s string) []any {
	return []any{
		m.MatchString(s),
		m.FindString(s),
		m.FindStringIndex(s),
		m.FindStringSubmatch(s),
		m.FindStringSubmatchIndex(s),
		m.FindAllString(s, -1),
		m.FindAllStringIndex(s, -1),
		m.FindAllStringSubmatch(s, -1),
		m.FindAllStringSubmatchIndex(s, -1),
		m.FindAllStringSubmatch(s, 1),
	}
}

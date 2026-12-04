package check

import (
	"fmt"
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

// NotPrefix is notPrefix, for the test that holds the pattern it builds to the
// runes of its text rather than to its bytes: a text with a non-ASCII rune must
// compile, and the pattern after an anchor must match exactly the strings that
// do not start with the text (issue #847, item 1).
func NotPrefix(text string) string {
	return notPrefix(text)
}

// ShellOptionOff reports whether the record and verify steps' refusal of a
// turned-off shell option, shellOptionOff, matches line, for the test that
// holds it to the commands it names and not to the words of a message a step
// echoes (issue #847, item 5).
func ShellOptionOff(line string) bool {
	return shellOptionOff.re.MatchString(line)
}

// LineAt is lineAt, for the test that holds a refusal's quote to the line the
// match is about rather than to the newline before it (issue #847's review
// findings).
func LineAt(text string, at int) string {
	return lineAt(text, at)
}

// RecordAndVerifyStepWants returns the want texts of the record and verify
// steps' rules, by the name the test knows each by, for the cases that must be
// refused by the rule itself and not by the pin's quote of the step's line
// (issue #847's review findings, N3): the quote holds the line's words, which a
// fragment of a rule's wording can pass for, where the whole want text names
// the command and what it is for.
func RecordAndVerifyStepWants() map[string]string {
	return map[string]string{
		"exec 3>&1":                  recordFd3.want,
		"unreadable":                 recordUnreadable.want,
		"digests trapped":            recordDigestsTrapped.want,
		"node global folder refused": recordLibNode.want,
		"node_modules refused":       recordNoModules.want,
		"tree compared":              verifyTreeCompared.want,
		"no temp file":               verifyTempFile.want,
		// The runner root and node checks both steps run (issue #847).
		"record root":           recordRoot.want,
		"node24 required":       node24Required.want,
		"node link refused":     nodeLinkRefused.want,
		"node regular":          nodeRegular.want,
		"node real path":        nodeRealPath.want,
		"node lib link refused": nodeLibLink.want,
		"node paths":            recordNodePaths.want,
		"node digests covered":  recordNodeCovered.want,
		"root recorded":         verifyRootRecorded.want,
		"node set":              verifyNodeSet.want,
		// The runner's own externals link, the one link both steps allow (issue #867).
		"externals resolved": externalsResolved.want,
		"externals rule":     externalsRule.want,
		"externals recorded": externalsRecorded.want,
		// The verify step's own refusal, naming the recorded root alone
		// (issue #847's audit finding M1, issue #867's review).
		"verify externals resolved": verifyExternalsResolved.want,
		"verify externals rule":     verifyExternalsRule.want,
		// The verify step's root and digest checks and the record step's tree check, by the sentence the rule
		// states (issue #847, round 4): a case that rewrites or removes one of their lines wants the rule's
		// whole want text, never a token the pin's quote of the step's line already holds (review finding S2).
		// One key holds the tree rule, since it refuses both a link in the action's tree and a list no digest
		// can tell apart (issue #853's item 7).
		"verify root": verifyRoot.want,
		"digests":     verifyDigests.want,
		"record tree": recordTree.want,
	}
}

// TimeoutMinutesWant is the sentence the step's timeout-minutes refusal states
// for a minute count m against the want w, for the cases whose timeout the pin's
// quote of the changed line would otherwise settle (issue #847's review
// findings, N3): the check states it inline, so the test builds it from the same
// three parts.
func TimeoutMinutesWant(m, w int) string {
	return fmt.Sprintf("timeout-minutes is %d, want exactly %d", m, w)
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
	g, p := mustCompile(pattern), regexp.MustCompile(pattern)

	return matcherResults(g, g.ReplaceAllString, s), matcherResults(p, p.ReplaceAllString, s)
}

// matcherResults takes ReplaceAllString as a function, not as a method of
// stringMatcher: test/lint refuses an interface method named for a write.
func matcherResults(m stringMatcher, replaceAll func(src, repl string) string, s string) []any {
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
		replaceAll(s, ""),
		replaceAll(s, "[$0|${1}]"),
	}
}

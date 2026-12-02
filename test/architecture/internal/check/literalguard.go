package check

import (
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode/utf8"
)

// guardedRegexp is a compiled regexp that first looks for the literal text
// every one of its matches holds, and runs the regexp only on a string that
// holds it (issue #799). The audit workflow's check runs its patterns over
// every line and every script of the document, for every row of its tests,
// and most of them match nowhere: a substring search tells that far sooner
// than the regexp's backtracker, which the race detector makes slower still.
// The answer is the regexp's own in every case: a string without the literal
// holds no match, so each guarded method returns what the regexp returns
// for it. The regexp is a named, unexported field, not an embedded one, so
// outside this package's own files only the guarded methods below can be
// called on a guardedRegexp: an unguarded method of regexp.Regexp (Match,
// FindIndex, ReplaceAllString, Split, ...) does not compile there, rather
// than run without the guard. A file of this package can still reach g.re
// and call one, which review, not the compiler, keeps out (issue #814).
type guardedRegexp struct {
	// re is the compiled pattern.
	re *regexp.Regexp

	// literal is text every match of the regexp holds, or "" when the pattern
	// names none, and the regexp then always runs.
	literal string
}

// mustCompile compiles pattern as regexp.MustCompile does, guarded by the
// longest literal every match of it holds.
func mustCompile(pattern string) *guardedRegexp {
	return &guardedRegexp{re: regexp.MustCompile(pattern), literal: requiredLiteral(pattern)}
}

// absent reports whether s cannot hold a match because it lacks the literal.
func (g *guardedRegexp) absent(s string) bool {
	return g.literal != "" && !strings.Contains(s, g.literal)
}

// MatchString is regexp.Regexp's MatchString.
func (g *guardedRegexp) MatchString(s string) bool {
	return !g.absent(s) && g.re.MatchString(s)
}

// FindString is regexp.Regexp's FindString.
func (g *guardedRegexp) FindString(s string) string {
	if g.absent(s) {
		return ""
	}

	return g.re.FindString(s)
}

// FindStringIndex is regexp.Regexp's FindStringIndex.
func (g *guardedRegexp) FindStringIndex(s string) []int {
	if g.absent(s) {
		return nil
	}

	return g.re.FindStringIndex(s)
}

// FindStringSubmatch is regexp.Regexp's FindStringSubmatch.
func (g *guardedRegexp) FindStringSubmatch(s string) []string {
	if g.absent(s) {
		return nil
	}

	return g.re.FindStringSubmatch(s)
}

// FindStringSubmatchIndex is regexp.Regexp's FindStringSubmatchIndex.
func (g *guardedRegexp) FindStringSubmatchIndex(s string) []int {
	if g.absent(s) {
		return nil
	}

	return g.re.FindStringSubmatchIndex(s)
}

// FindAllString is regexp.Regexp's FindAllString.
func (g *guardedRegexp) FindAllString(s string, n int) []string {
	if g.absent(s) {
		return nil
	}

	return g.re.FindAllString(s, n)
}

// FindAllStringIndex is regexp.Regexp's FindAllStringIndex.
func (g *guardedRegexp) FindAllStringIndex(s string, n int) [][]int {
	if g.absent(s) {
		return nil
	}

	return g.re.FindAllStringIndex(s, n)
}

// FindAllStringSubmatch is regexp.Regexp's FindAllStringSubmatch.
func (g *guardedRegexp) FindAllStringSubmatch(s string, n int) [][]string {
	if g.absent(s) {
		return nil
	}

	return g.re.FindAllStringSubmatch(s, n)
}

// FindAllStringSubmatchIndex is regexp.Regexp's FindAllStringSubmatchIndex.
func (g *guardedRegexp) FindAllStringSubmatchIndex(s string, n int) [][]int {
	if g.absent(s) {
		return nil
	}

	return g.re.FindAllStringSubmatchIndex(s, n)
}

// ReplaceAllString is regexp.Regexp's ReplaceAllString: a string without the
// literal holds no match, so it comes back unchanged.
func (g *guardedRegexp) ReplaceAllString(src, repl string) string {
	if g.absent(src) {
		return src
	}

	return g.re.ReplaceAllString(src, repl)
}

// requiredLiteral returns the longest literal text that every match of
// pattern holds, read from its parsed syntax tree, or "" when it finds none.
// It errs towards "": only a literal that every path through the pattern must
// match counts, so a case-insensitive literal, an alternation, an optional or
// starred part, and a literal holding the replacement character (which the
// regexp also matches on an invalid byte) give none.
func requiredLiteral(pattern string) string {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return ""
	}

	return literalIn(re.Simplify())
}

// literalIn returns the longest literal every match of re holds, or "".
func literalIn(re *syntax.Regexp) string {
	switch re.Op {
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 {
			return ""
		}

		lit := string(re.Rune)
		if strings.ContainsRune(lit, utf8.RuneError) {
			return ""
		}

		return lit
	case syntax.OpCapture, syntax.OpPlus:
		return literalIn(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min < 1 {
			return ""
		}

		return literalIn(re.Sub[0])
	case syntax.OpConcat:
		best := ""

		for _, sub := range re.Sub {
			if lit := literalIn(sub); len(lit) > len(best) {
				best = lit
			}
		}

		return best
	default:
		return ""
	}
}

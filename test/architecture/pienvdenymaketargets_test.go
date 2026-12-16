// Pins the condition the reviewer's make rule's `\b` exception rests on (issues #916, #1032, #1035, ADR 0044).
//
// reviewerPatterns[14] of .pi/deny-env-printing.json refuses a backslash in a make word unless a `b` follows it
// (`\\([^b]|$)`), since wherever bash or a re-parse removes the backslash, `\b` only inserts a `b` into the word,
// and where printf or echo -e turns it into a backspace byte that byte stays in the word too. No make target the
// reviewer's make target rule guards - reviewerPatterns[4], whose alternatives are `vm-`, `deck`, `worktree` and
// `agents-token` - holds a `b` or a backspace, so inserting either never builds a guarded target. A guarded target
// holding a `b` reopens that exception: whoever adds one drops the `\b` exception in the same change. This test
// fails first, naming the target, the file it is declared in and the rule.
//
// The guard covers what the repository's Makefile and mk/*.mk define. The `vm-*`, `deck*` and `agents-token*`
// targets moved to agents-host (issue #916), so on today's tree the real-tree test sees only `worktree`; the
// other alternatives stay in the rule and in piMakeGuardedTargetPrefixes, whose set the real-tree test derives
// from the rule itself.
package architecture_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// piMakeGuardPatternIndex is the index of the reviewer's make splice rule in reviewerPatterns (issue #1032, ADR
// 0044): the pattern that refuses a quote, a brace or a `$` in a make word but allows a single backslash before a
// `b` (`\([^b]|$)`). This test pins the condition that exception rests on.
const piMakeGuardPatternIndex = 14

// piMakeGuardedTargetsPatternIndex is the index of the reviewer's make target rule in reviewerPatterns (issue #784,
// ADR 0044): the pattern whose alternation (`vm-`, `deck`, `worktree`, `agents-token`) decides which targets the
// `\b` exception of reviewerPatterns[14] rests on.
const piMakeGuardedTargetsPatternIndex = 4

// piMakeGuardedTargetPrefixes are the alternatives reviewerPatterns[4] anchors at the start of a make word:
// `(vm-|deck|worktree|agents-token)`. A target that rule guards as `vm-*`, `deck*`, `worktree*` or
// `agents-token*` must not hold a `b`. The real-tree test derives the same set from the raw rule and fails when
// the two differ in either direction.
var piMakeGuardedTargetPrefixes = []string{"vm-", "deck", "worktree", "agents-token"}

// piMakeAssignment matches a make variable assignment: a variable name, optional blanks, and one of the
// assignment operators (`=`, `:=`, `::=`, `+=`, `?=`, `!=`), with an optional `override` or `export` prefix. It is
// checked before the rule-line pattern, because an assignment's value can hold a colon inside a `$(shell ...)` (a
// URL or a time) that is no rule colon.
var piMakeAssignment = regexp.MustCompile(`^(?:override[ \t]+|export[ \t]+)?[A-Za-z_][A-Za-z0-9_.-]*[ \t]*(?:::|:|\+|\?|!)?=`)

// piMakeTargetDeclaration matches a target rule line in a make source: at least one target word at the start of
// the line (after leading blanks, which make allows), up to a single or double colon. A recipe line starts with a
// tab and is skipped before this pattern runs. The target words are read before the check for a variable
// reference, so a target written as `$(VAR)` fails closed below rather than being missed. A URL's `https://`
// matches and is rejected by the `//` after the colon.
var piMakeTargetDeclaration = regexp.MustCompile(`^([^:=][^:=]*?)[ \t]*::?(.*)$`)

// piMakePhonyDeclaration matches a `.PHONY` declaration, whose words are target names too even when no separate
// rule line declares them.
var piMakePhonyDeclaration = regexp.MustCompile(`^\.PHONY[ \t]*:[ \t]*(.*)$`)

// piMakeTarget names one make target and the slash-separated path of the source file that declares it.
type piMakeTarget struct {
	name string
	file string
}

// piMakeLogicalLines returns a make source's logical lines: CRLF normalized, and every backslash-newline
// continuation joined onto the line it continues with one space, as make reads it (the continuation's leading
// blanks collapse to that one space). A line continues only when an odd number of trailing backslashes ends it.
func piMakeLogicalLines(source string) []string {
	raw := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")

	var lines []string

	pending := ""
	continuing := false

	for _, line := range raw {
		line = strings.TrimSuffix(line, "\r")

		if continuing {
			line = strings.TrimLeft(line, " \t")
			pending += " " + line
		} else {
			pending = line
		}

		trailing := 0
		for i := len(pending) - 1; i >= 0 && pending[i] == '\\'; i-- {
			trailing++
		}

		if trailing%2 == 1 {
			pending = pending[:len(pending)-1]
			continuing = true

			continue
		}

		lines = append(lines, pending)
		pending = ""
		continuing = false
	}

	if continuing {
		lines = append(lines, pending)
	}

	return lines
}

// piMakeDeclaredTargets returns the target names one make source declares, sorted and without duplicates:
// the target words of every `name:` or `a b:` rule line (one or two colons), the words of every `.PHONY` list,
// and none of a variable assignment or a tab-indented recipe line. It joins backslash-continued lines first and
// accepts a target declaration indented with spaces, which make allows. It fails closed for the guard by
// returning an error when a target is a variable reference, which the guard cannot read: the target must be
// named literally.
func piMakeDeclaredTargets(source string) ([]string, error) {
	seen := map[string]struct{}{}

	add := func(name string) {
		seen[name] = struct{}{}
	}

	for i, raw := range piMakeLogicalLines(source) {
		if strings.HasPrefix(raw, "\t") {
			continue
		}

		line := strings.TrimLeft(raw, " ")
		trimmed := strings.TrimSpace(line)

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// An assignment is checked first: its value can hold a colon (a URL or a time in a $(shell ...)) that is
		// no rule colon.
		if piMakeAssignment.MatchString(trimmed) {
			continue
		}

		if match := piMakePhonyDeclaration.FindStringSubmatch(line); match != nil {
			rest := match[1]
			if hash := strings.Index(rest, "#"); hash >= 0 {
				rest = rest[:hash]
			}

			for _, word := range strings.Fields(rest) {
				if strings.Contains(word, "$") {
					return nil, fmt.Errorf("line %d: .PHONY target %q is a variable reference: name the target literally so the guard can read it (issue #1035)", i+1, word)
				}

				add(word)
			}

			continue
		}

		match := piMakeTargetDeclaration.FindStringSubmatch(line)
		if match == nil {
			continue
		}

		rest := strings.TrimLeft(match[2], " \t")

		// The `=` after the colon is an assignment's colon, so the name before it is a variable's, not a target's.
		if strings.HasPrefix(rest, "=") {
			continue
		}

		// A rest starting with `//` is the scheme of a URL at the start of a line, not a prerequisite of target `https`.
		if strings.HasPrefix(rest, "//") {
			continue
		}

		targetPart := match[1]
		if strings.Contains(targetPart, "$") {
			return nil, fmt.Errorf("line %d: make target %q is a variable reference: name the target literally so the guard can read it (issue #1035)", i+1, strings.TrimSpace(targetPart))
		}

		for _, word := range strings.Fields(targetPart) {
			add(word)
		}
	}

	names := make([]string, 0, len(seen))

	for name := range seen {
		names = append(names, name)
	}

	slices.Sort(names)

	return names, nil
}

// piMakeGuardedTargets returns every target the reviewer's make target rule (reviewerPatterns[4]) guards, from
// all the make sources, sorted by file and then target so a failure's output does not depend on map order.
func piMakeGuardedTargets(sources map[string]string) ([]piMakeTarget, error) {
	files := make([]string, 0, len(sources))

	for file := range sources {
		files = append(files, file)
	}

	slices.Sort(files)

	var guarded []piMakeTarget

	for _, file := range files {
		names, err := piMakeDeclaredTargets(sources[file])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}

		for _, name := range names {
			if piMakeTargetIsGuarded(name) {
				guarded = append(guarded, piMakeTarget{name: name, file: file})
			}
		}
	}

	return guarded, nil
}

// piMakeGuardedTargetRulePattern returns reviewerPatterns[piMakeGuardedTargetsPatternIndex] raw from
// .pi/deny-env-printing.json, so the real-tree test can read the guarded prefixes out of the rule itself rather
// than trusting piMakeGuardedTargetPrefixes.
func piMakeGuardedTargetRulePattern(t *testing.T) string {
	t.Helper()

	data := readRepositoryFile(t, piEnvDenyListPath)

	var list piEnvDenyList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("%s: %v", piEnvDenyListPath, err)
	}

	if len(list.ReviewerPatterns) <= piMakeGuardedTargetsPatternIndex {
		t.Fatalf("%s: reviewerPatterns holds %d entries, too few for the make target rule at index %d (issue #784, issue #1035)",
			piEnvDenyListPath, len(list.ReviewerPatterns), piMakeGuardedTargetsPatternIndex)
	}

	return list.ReviewerPatterns[piMakeGuardedTargetsPatternIndex]
}

// piMakeRulePrefixes extracts the literal prefix alternation from the raw make target rule: its final group
// `(vm-|deck|worktree|agents-token)`. It fails the test when the rule no longer ends with a literal alternation, so
// the derived prefix set cannot silently become empty or unreadable.
func piMakeRulePrefixes(t *testing.T, pattern string) []string {
	t.Helper()

	group := regexp.MustCompile(`\(([^()]+)\)$`).FindStringSubmatch(pattern)
	if group == nil {
		t.Fatalf("%s: reviewerPatterns[%d] = %q does not end with a parenthesised target alternation, so the guarded target prefixes cannot be read from it (issue #1035)",
			piEnvDenyListPath, piMakeGuardedTargetsPatternIndex, pattern)
	}

	parts := strings.Split(group[1], "|")
	if len(parts) < 2 {
		t.Fatalf("%s: reviewerPatterns[%d] = %q ends with %q, not an alternation of target prefixes (issue #1035)",
			piEnvDenyListPath, piMakeGuardedTargetsPatternIndex, pattern, group[1])
	}

	prefixOK := regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

	for _, part := range parts {
		if !prefixOK.MatchString(part) {
			t.Fatalf("%s: reviewerPatterns[%d] = %q holds %q in its target alternation, which is no literal target prefix, so the guarded target prefixes cannot be read from it (issue #1035)",
				piEnvDenyListPath, piMakeGuardedTargetsPatternIndex, pattern, part)
		}
	}

	slices.Sort(parts)

	return slices.Compact(parts)
}

// piMakeTargetIsGuarded reports whether reviewerPatterns[4] guards the target: its alternation is anchored at
// the start of the make word (`(vm-|deck|worktree|agents-token)`), so a prefix match is what the rule reads.
func piMakeTargetIsGuarded(target string) bool {
	for _, prefix := range piMakeGuardedTargetPrefixes {
		if strings.HasPrefix(target, prefix) {
			return true
		}
	}

	return false
}

// piMakeBearingTargets returns the guarded targets holding the letter `b`, in the order they were given.
func piMakeBearingTargets(targets []piMakeTarget) []piMakeTarget {
	var bearing []piMakeTarget

	for _, target := range targets {
		if strings.ContainsRune(target.name, 'b') {
			bearing = append(bearing, target)
		}
	}

	return bearing
}

// piMakeGuardFinding returns the failure message for one guarded target holding a `b`: it names the target, the
// file that declares it, reviewerPatterns[14] of the denial document and why a `b` breaks the `\b` exception.
func piMakeGuardFinding(target piMakeTarget) string {
	return fmt.Sprintf("%s: make target %q, guarded by reviewerPatterns[%d] of %s, contains the letter b: a \\b escape in a make word would splice into it, so a guarded target holding a b reopens the exception (issue #1035)",
		target.file, target.name, piMakeGuardPatternIndex, piEnvDenyListPath)
}

// piMakeTargetKeys returns each target as `file:name`, sorted, for table comparisons.
func piMakeTargetKeys(targets []piMakeTarget) []string {
	var keys []string

	for _, target := range targets {
		keys = append(keys, target.file+":"+target.name)
	}

	slices.Sort(keys)

	return keys
}

// readPiMakeGuardSources reads the Makefile and every mk/*.mk file from the repository root, keyed by their
// slash-separated paths from the root. It reads every mk/*.mk rather than only the included ones, so a file in mk/
// cannot hide a guarded target from the guard.
func readPiMakeGuardSources(t *testing.T, root string) map[string]string {
	t.Helper()

	read := func(rel string) string {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		return string(body)
	}

	sources := map[string]string{"Makefile": read("Makefile")}

	entries, err := os.ReadDir(filepath.Join(root, "mk"))
	if err != nil {
		t.Fatalf("read mk/: %v", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".mk") {
			continue
		}

		rel := "mk/" + entry.Name()
		sources[rel] = read(rel)
	}

	if len(sources) == 1 {
		t.Fatalf("the repository has no mk/*.mk file, so the guard would check only the Makefile and could pass without reading the make files the Makefile includes")
	}

	return sources
}

// TestPiMakeGuardedTargetsHoldNoB pins the guard itself on synthetic make sources and the parser's two boundaries:
// a guarded target holding a `b` - declared as a rule, in a `.PHONY` list or as one of several targets on a line -
// is found and reported with its file, while an assignment, a recipe line and an unguarded target are not, and a
// guarded target without a `b` passes. The real tree's sources are checked by the test below, whose finding is
// GREEN today; this table is the RED the guard shows when it is fed a guarded target with a `b` (`deckb:`).
func TestPiMakeGuardedTargetsHoldNoB(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// sources are make source bodies keyed by their slash-separated paths.
		sources map[string]string
		// wantTargets are the guarded targets the parser finds, as `file:target`.
		wantTargets []string
		// wantBearing are the guarded targets holding a `b`, as `file:target`.
		wantBearing []string
		// wantErr, when not empty, is text the parser's error must name instead of returning targets.
		wantErr string
	}{
		{
			name:        "a guarded target holding a b in a rule line",
			sources:     map[string]string{"Makefile": "deckb: build\n"},
			wantTargets: []string{"Makefile:deckb"},
			wantBearing: []string{"Makefile:deckb"},
		},
		{
			name:        "a guarded target holding a b in a .PHONY list",
			sources:     map[string]string{"Makefile": ".PHONY: decka deckb\n"},
			wantTargets: []string{"Makefile:decka", "Makefile:deckb"},
			wantBearing: []string{"Makefile:deckb"},
		},
		{
			name:        "a guarded target after a backslash continuation in a .PHONY list",
			sources:     map[string]string{"Makefile": ".PHONY: deck \\\n  deckb\n"},
			wantTargets: []string{"Makefile:deck", "Makefile:deckb"},
			wantBearing: []string{"Makefile:deckb"},
		},
		{
			name:        "a guarded target after a backslash continuation in a rule line",
			sources:     map[string]string{"Makefile": "worktree \\\n  deckb: build\n"},
			wantTargets: []string{"Makefile:deckb", "Makefile:worktree"},
			wantBearing: []string{"Makefile:deckb"},
		},
		{
			name:        "a guarded target declared with leading spaces",
			sources:     map[string]string{"Makefile": "  deckb: build\n"},
			wantTargets: []string{"Makefile:deckb"},
			wantBearing: []string{"Makefile:deckb"},
		},
		{
			name:    "a rule whose target is a variable reference fails closed",
			sources: map[string]string{"Makefile": "$(TARGET): build\n"},
			wantErr: "$(TARGET)",
		},
		{
			name:    ".PHONY list holding a variable reference fails closed",
			sources: map[string]string{"Makefile": ".PHONY: $(TARGET)\n"},
			wantErr: "$(TARGET)",
		},
		{
			name:        "several targets on one line",
			sources:     map[string]string{"mk/deck.mk": "vm-pi-tester deckb: dep\n"},
			wantTargets: []string{"mk/deck.mk:deckb", "mk/deck.mk:vm-pi-tester"},
			wantBearing: []string{"mk/deck.mk:deckb"},
		},
		{
			name:    "variable assignments and recipe lines name no guarded target",
			sources: map[string]string{"Makefile": "deckb := x\ndeckc ::= y\ndeckd ?= z\noverride decke := w\n\tdeckb: x\n"},
		},
		{
			name:        "guarded targets without a b",
			sources:     map[string]string{"Makefile": "worktree:\nvm-pi-tester:\ndeck-restart:\nagents-token:\n"},
			wantTargets: []string{"Makefile:agents-token", "Makefile:deck-restart", "Makefile:vm-pi-tester", "Makefile:worktree"},
		},
		{
			name:    "unguarded targets holding a b",
			sources: map[string]string{"Makefile": "build:\ntest-bash32:\nhelp: ## Show this help\n"},
		},
		{
			name:        "a guarded target split across Makefile and mk/",
			sources:     map[string]string{"Makefile": "worktree:\n", "mk/shift2eu.mk": "deckb: ## x\n"},
			wantTargets: []string{"Makefile:worktree", "mk/shift2eu.mk:deckb"},
			wantBearing: []string{"mk/shift2eu.mk:deckb"},
		},
		{
			name:    "no guarded target at all",
			sources: map[string]string{"Makefile": "build:\n"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			guarded, err := piMakeGuardedTargets(tc.sources)

			if tc.wantErr != "" {
				if err == nil {
					t.Errorf("piMakeGuardedTargets = %+v, nil, want an error naming %q: a target the guard cannot read must fail closed", piMakeTargetKeys(guarded), tc.wantErr)
				} else if !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), "name the target literally") {
					t.Errorf("piMakeGuardedTargets error = %v, want it to name %q and ask to name the target literally", err, tc.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatalf("piMakeGuardedTargets: %v", err)
			}

			if diff := cmp.Diff(tc.wantTargets, piMakeTargetKeys(guarded)); diff != "" {
				t.Errorf("piMakeGuardedTargets reports the guarded targets (-want +got): a parser that missed a target declaration would pass the guard without checking it:\n%s", diff)
			}

			bearing := piMakeBearingTargets(guarded)

			// got stays nil when no guarded target holds a b, so a passing row compares equal to the table's nil want.
			var got []string
			if len(bearing) > 0 {
				got = piMakeTargetKeys(bearing)
			}

			if diff := cmp.Diff(tc.wantBearing, got); diff != "" {
				t.Errorf("the guarded targets holding a b (-want +got): a guarded target holding a b reopens the \\b exception of reviewerPatterns[14]:\n%s", diff)
			}

			for _, target := range bearing {
				finding := piMakeGuardFinding(target)

				for _, part := range []string{target.name, target.file, fmt.Sprintf("reviewerPatterns[%d]", piMakeGuardPatternIndex), piEnvDenyListPath, `\b`} {
					if !strings.Contains(finding, part) {
						t.Errorf("piMakeGuardFinding(%+v) = %q, which does not name %q: a finding must name the target, the file it is declared in, reviewerPatterns[%d] of %s and why a b matters",
							target, finding, part, piMakeGuardPatternIndex, piEnvDenyListPath)
					}
				}
			}
		})
	}
}

// TestPiEnvDenyReviewerGuardedMakeTargetsHoldNoB pins the condition reviewerPatterns[14]'s `\b` exception rests on
// (issue #1032, issue #1035, ADR 0044): no make target the rule guards in the real Makefile and mk/*.mk holds a
// `b`. The rule allows a backslash in a make word only before a `b`, because wherever bash or a re-parse removes
// the backslash it only inserts a `b` and no guarded target holds one; a guarded target with a `b` must drop that
// exception in the same change, and this test fails first. It also fails when it finds no guarded target at all,
// so a parser change cannot make it pass vacuously.
func TestPiEnvDenyReviewerGuardedMakeTargetsHoldNoB(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	sources := readPiMakeGuardSources(t, root)

	// The guarded prefixes come from reviewerPatterns[4]'s own alternation: derive them from the raw pattern and
	// fail when piMakeGuardedTargetPrefixes differs in either direction, so a new or removed alternative cannot
	// leave the guard silently stale.
	rulePrefixes := piMakeRulePrefixes(t, piMakeGuardedTargetRulePattern(t))
	guardPrefixes := slices.Clone(piMakeGuardedTargetPrefixes)
	slices.Sort(guardPrefixes)
	guardPrefixes = slices.Compact(guardPrefixes)

	if diff := cmp.Diff(rulePrefixes, guardPrefixes); diff != "" {
		t.Errorf("%s: reviewerPatterns[%d]'s guarded target prefixes differ from piMakeGuardedTargetPrefixes (-rule +guard): a prefix added to or removed from the rule must change piMakeGuardedTargetPrefixes in the same change, so the guard checks every target the rule guards (issue #784, issue #1035):\n%s",
			piEnvDenyListPath, piMakeGuardedTargetsPatternIndex, diff)
	}

	guarded, err := piMakeGuardedTargets(sources)
	if err != nil {
		t.Fatalf("piMakeGuardedTargets on the repository's make sources: %v", err)
	}

	if len(guarded) == 0 {
		t.Fatalf("no make target guarded by reviewerPatterns[%d] of %s (the rule that guards vm-*, deck*, worktree and agents-token, and whose `\\b` exception reviewerPatterns[%d] holds) was found in the Makefile or mk/*.mk, so this guard would pass without checking anything: a parser that stopped reading target declarations or the guarded prefixes must fail here",
			piMakeGuardedTargetsPatternIndex, piEnvDenyListPath, piMakeGuardPatternIndex)
	}

	// The guarded targets come from reviewerPatterns[4]'s alternation and the `\b` exception is
	// reviewerPatterns[14]'s: pin both indexes to the rules this guard reads, so a re-ordered list fails here rather
	// than letting the guard read the wrong rule.
	patterns := reviewerPatterns(t)
	if len(patterns) <= max(piMakeGuardPatternIndex, piMakeGuardedTargetsPatternIndex) {
		t.Fatalf("%s: reviewerPatterns holds %d entries, too few for the make rules at indexes %d and %d (issue #784, issue #1032)",
			piEnvDenyListPath, len(patterns), piMakeGuardedTargetsPatternIndex, piMakeGuardPatternIndex)
	}

	for _, sample := range []string{"vm-x", "deck-x", "worktree", "agents-token"} {
		if !patterns[piMakeGuardedTargetsPatternIndex].MatchString("make " + sample) {
			t.Errorf("%s: reviewerPatterns[%d] does not refuse %q, so the guarded prefixes this test reads from that rule no longer match it (issue #784, issue #1035)",
				piEnvDenyListPath, piMakeGuardedTargetsPatternIndex, "make "+sample)
		}
	}

	// The `\b` exception of reviewerPatterns[14]: a backslash no `b` follows refuses, while a single backslash
	// before a `b` is allowed by this rule (the rows in pienvdenyreviewer_test.go pin the whole list around it).
	if !patterns[piMakeGuardPatternIndex].MatchString(`make dec\k`) {
		t.Errorf("%s: reviewerPatterns[%d] allows %q, so it is no longer the make splice rule whose `\\b` exception this guard protects (issue #1032, issue #1035)",
			piEnvDenyListPath, piMakeGuardPatternIndex, `make dec\k`)
	}

	if patterns[piMakeGuardPatternIndex].MatchString(`make dec\bk`) {
		t.Errorf("%s: reviewerPatterns[%d] refuses %q, so its `\\b` exception this guard rests on is gone (issue #1032, issue #1035)",
			piEnvDenyListPath, piMakeGuardPatternIndex, `make dec\bk`)
	}

	for _, target := range piMakeBearingTargets(guarded) {
		t.Errorf("%s", piMakeGuardFinding(target))
	}
}

// Pins the condition the reviewer's make rule's `\b` exception rests on (issue #1032, issue #1035, ADR 0044).
//
// reviewerPatterns[14] of .pi/deny-env-printing.json refuses a backslash in a make word unless a `b` follows it
// (`\\([^b]|$)`), since wherever bash or a re-parse removes the backslash, `\b` only inserts a `b` into the word,
// and where printf or echo -e turns it into a backspace byte that byte stays in the word too. No make target the
// reviewer's make rule guards - the targets starting with the alternatives of reviewerPatterns[14]:
// `vm-`, `deck`, `worktree` or `agents-token` - holds a `b` or a backspace, so inserting either never builds a
// guarded target. A guarded target holding a `b` reopens that exception: whoever adds one drops the `\b` exception
// in the same change. This test fails first, naming the target, the file it is declared in and the rule.
package architecture_test

import (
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
// `agents-token*` must not hold a `b`.
var piMakeGuardedTargetPrefixes = []string{"vm-", "deck", "worktree", "agents-token"}

// piMakeTargetDeclaration matches a target rule line in a make source: at least one target word at the start of
// the line, written in the first column, up to a single or double colon. A recipe line starts with a tab and is
// skipped before this pattern runs; an assignment (`X := y`, `X ::= y`, `override X := y`, `export X:=1`) also
// matches here (`X` then the colon) and is rejected below by the `=` after the colon. `X ?= y` holds no colon and
// matches nothing. A URL's `https://` matches and is rejected by the `//` after the colon.
var piMakeTargetDeclaration = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_. \t-]*?)[ \t]*::?(.*)$`)

// piMakePhonyDeclaration matches a `.PHONY` declaration, whose words are target names too even when no separate
// rule line declares them.
var piMakePhonyDeclaration = regexp.MustCompile(`^\.PHONY[ \t]*:[ \t]*(.*)$`)

// piMakeTarget names one make target and the slash-separated path of the source file that declares it.
type piMakeTarget struct {
	name string
	file string
}

// piMakeDeclaredTargets returns the target names one make source declares, sorted and without duplicates:
// the target words of every `name:` or `a b:` rule line (one or two colons), the words of every `.PHONY` list,
// and none of a variable assignment or a tab-indented recipe line. It reads declarations line by line, which is
// enough for the Makefile and the mk/ files this repository keeps, and fails closed for the guard by returning
// every declared target name it can see.
func piMakeDeclaredTargets(source string) []string {
	seen := map[string]struct{}{}

	add := func(name string) {
		seen[name] = struct{}{}
	}

	for _, raw := range strings.Split(source, "\n") {
		line := strings.TrimSuffix(raw, "\r")

		if strings.HasPrefix(line, "\t") {
			continue
		}

		if match := piMakePhonyDeclaration.FindStringSubmatch(line); match != nil {
			rest := match[1]
			if hash := strings.Index(rest, "#"); hash >= 0 {
				rest = rest[:hash]
			}

			for _, word := range strings.Fields(rest) {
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

		for _, word := range strings.Fields(match[1]) {
			add(word)
		}
	}

	names := make([]string, 0, len(seen))

	for name := range seen {
		names = append(names, name)
	}

	slices.Sort(names)

	return names
}

// piMakeGuardedTargets returns every target the reviewed make rule (reviewerPatterns[14]) guards, from all the
// make sources, sorted by file and then target so a failure's output does not depend on map order.
func piMakeGuardedTargets(sources map[string]string) []piMakeTarget {
	files := make([]string, 0, len(sources))

	for file := range sources {
		files = append(files, file)
	}

	slices.Sort(files)

	var guarded []piMakeTarget

	for _, file := range files {
		for _, name := range piMakeDeclaredTargets(sources[file]) {
			if piMakeTargetIsGuarded(name) {
				guarded = append(guarded, piMakeTarget{name: name, file: file})
			}
		}
	}

	return guarded
}

// piMakeTargetIsGuarded reports whether reviewerPatterns[14] guards the target: its alternation is anchored at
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

			guarded := piMakeGuardedTargets(tc.sources)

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

	guarded := piMakeGuardedTargets(sources)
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

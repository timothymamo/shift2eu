package lint_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// renovateConfigPath is the repository's Renovate configuration (CLAUDE.md rule
// 7): JSON5, whose customManagers decide which pinned version Renovate finds and
// bumps.
const renovateConfigPath = ".github/renovate.json5"

// renovateComment starts an annotation: the comment a customManager's matchString
// begins at to read the pin below it.
const renovateComment = "# renovate:"

// aiReviewGenericManager is the text of the description of the customManager that
// reads an annotated version pin: the `# renovate: datasource=... depName=...`
// comment and the `KEY: value` line directly below it. It is the manager that must
// find the Claude Code CLI's pin in .github/claude-code.yaml, the pin the AI
// reviewer's workflow first held (ADR 0033) and the scheduled audit alone reads
// since the AI review moved to agent-ci (issue #949).
const aiReviewGenericManager = "Versions annotated with"

// aiReviewCLIPackage is the npm package the audit's workflow installs the Claude
// Code CLI from: the linux-x64 platform package, whose one binary
// .github/scripts/install-claude-code.sh extracts (ADR 0040).
const aiReviewCLIPackage = "@anthropic-ai/claude-code-linux-x64"

// claudeCodePinVersion captures the version the pin file blocks, as the version
// literal its version: line holds.
var claudeCodePinVersion = regexp.MustCompile(`(?m)^version:\s*(\d+\.\d+\.\d+)\s*$`)

// TestClaudeCodePinIsFoundOnce pins how Renovate finds the Claude Code CLI's pin
// (CLAUDE.md rule 7), read from .github/renovate.json5 as Renovate reads it: the
// pin is one committed file, .github/claude-code.yaml, and the generic manager
// that reads a `# renovate:` comment and the `KEY: value` line below it matches
// that file exactly once, naming the CLI's npm package and the version the file
// pins. No other customManager reads the pin file, and no custom manager reads
// the AI review's workflow: the version and the integrity moved out of it (ADR
// 0040's model-job amendment, issue #277), and since issue #949 it only calls
// agent-ci, whose commit the github-actions manager bumps. A bump moves one file,
// which the audit's install step reads.
func TestClaudeCodePinIsFoundOnce(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)

	src, err := os.ReadFile(filepath.Join(root, claudeCodePinFile))
	if err != nil {
		t.Fatalf("read %s: %v; ADR 0040 moves the Claude Code pin into that one file, which Renovate bumps and the audit's workflow reads", claudeCodePinFile, err)
	}

	version := claudeCodePinnedVersion(t, src)

	managers := renovateCustomManagers(t, root)

	generic, others := aiReviewGenericManagerIndex(t, managers)

	// The manager only finds the pin in a file its managerFilePatterns select.
	if !renovateManagerScans(t, managers[generic], claudeCodePinFile) {
		t.Fatalf("%s: the manager described %q scans %v, not %s, so it never reads the CLI's pin (CLAUDE.md rule 7)",
			renovateConfigPath, managers[generic].description, managers[generic].filePatterns, claudeCodePinFile)
	}

	type pin struct {
		manager, depName, currentValue string
	}

	var pins []pin

	for _, expr := range managers[generic].matchStrings {
		re := compileRenovateRegexp(t, managers[generic], expr)

		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			pins = append(pins, pin{
				manager:      managers[generic].description,
				depName:      subexp(t, re, m, "depName", managers[generic], expr),
				currentValue: subexp(t, re, m, "currentValue", managers[generic], expr),
			})
		}
	}

	if len(pins) != 1 {
		t.Fatalf("%s: the manager described %q matches %s %d times (%v), want exactly the one pin of the Claude Code CLI: a second match moves a version nothing pins (CLAUDE.md rule 7)",
			renovateConfigPath, managers[generic].description, claudeCodePinFile, len(pins), pins)
	}

	if pins[0].depName != aiReviewCLIPackage {
		t.Errorf("%s: the manager described %q reads the pin file as depName %q, want %q: the package the install step extracts (CLAUDE.md rule 7)",
			renovateConfigPath, pins[0].manager, pins[0].depName, aiReviewCLIPackage)
	}

	if pins[0].currentValue != version {
		t.Errorf("%s: the manager described %q reads the pin file as currentValue %q, want the version literal its version: line holds, %q: anything else is a version Renovate bumps in the wrong place (CLAUDE.md rule 7)",
			renovateConfigPath, pins[0].manager, pins[0].currentValue, version)
	}

	for _, other := range others {
		if renovateManagerScans(t, managers[other], claudeCodePinFile) {
			t.Errorf("%s: the customManager described %q also reads %s; the generic manager reads its one annotated pin, and no second manager bumps the same version (CLAUDE.md rule 7)",
				renovateConfigPath, managers[other].description, claudeCodePinFile)
		}

		for _, expr := range managers[other].matchStrings {
			re := compileRenovateRegexp(t, managers[other], expr)

			if m := re.FindStringSubmatch(string(src)); m != nil {
				t.Errorf("%s: the customManager described %q also matches %s (%q), which the generic manager reads; one pin is read by one manager, or a bump moves two texts (CLAUDE.md rule 7)",
					renovateConfigPath, managers[other].description, claudeCodePinFile, m[0])
			}
		}
	}

	// The pin lives in the one file: a workflow that still carried the
	// annotated version and the integrity would be a second pin, which Renovate
	// and the pin check do not read (ADR 0040, issue #277).
	for _, manager := range managers {
		if renovateManagerScans(t, manager, aiReviewWorkflowPath) {
			t.Errorf("%s: the customManager described %q reads %s; the version and the integrity moved to %s, so no manager reads a pin out of the workflow (CLAUDE.md rule 7, issue #277)",
				renovateConfigPath, manager.description, aiReviewWorkflowPath, claudeCodePinFile)
		}
	}
}

// claudeCodePinnedVersion returns the version literal the pin file's version:
// line holds, and fails when the file holds none or more than one.
func claudeCodePinnedVersion(t *testing.T, pinFile []byte) string {
	t.Helper()

	matches := claudeCodePinVersion.FindAllStringSubmatch(string(pinFile), -1)
	if len(matches) != 1 {
		t.Fatalf("%s: version: is an exact version X.Y.Z on %d lines, want one: the one pin file pins the Claude Code CLI once (CLAUDE.md rule 7)", claudeCodePinFile, len(matches))
	}

	return matches[0][1]
}

// aiReviewGenericManagerIndex returns the index of the customManager that reads an
// annotated version pin, and the indices of the others.
func aiReviewGenericManagerIndex(t *testing.T, managers []renovateManager) (int, []int) {
	t.Helper()

	found, others := -1, []int{}

	for i, m := range managers {
		if !strings.Contains(m.description, aiReviewGenericManager) {
			others = append(others, i)

			continue
		}

		if found >= 0 {
			t.Fatalf("%s: two customManagers are described %q; one manager reads an annotated pin", renovateConfigPath, aiReviewGenericManager)
		}

		found = i
	}

	if found < 0 {
		t.Fatalf("%s: no customManager is described %q, so nothing finds an annotated version pin (CLAUDE.md rule 7)", renovateConfigPath, aiReviewGenericManager)
	}

	return found, others
}

// compileRenovateRegexp compiles one of a manager's matchStrings, which Renovate
// reads as a regular expression with named groups ((?<name>...), which Go's
// regexp reads too).
func compileRenovateRegexp(t *testing.T, m renovateManager, expr string) *regexp.Regexp {
	t.Helper()

	re, err := regexp.Compile(expr)
	if err != nil {
		t.Fatalf("%s: the matchStrings of the manager described %q hold %q, which Go's regexp does not compile: %v", renovateConfigPath, m.description, expr, err)
	}

	return re
}

// subexp returns the named group name of match m of expr, and fails when the
// expression has no such group.
func subexp(t *testing.T, re *regexp.Regexp, m []string, name string, manager renovateManager, expr string) string {
	t.Helper()

	index := re.SubexpIndex(name)
	if index < 0 {
		t.Fatalf("%s: the matchStrings of the manager described %q hold %q, which names no group %q", renovateConfigPath, manager.description, expr, name)
	}

	if index >= len(m) {
		t.Fatalf("%s: the matchStrings of the manager described %q hold %q, whose group %q a match does not fill", renovateConfigPath, manager.description, expr, name)
	}

	return m[index]
}

// renovateManager scans reports whether a manager reads the file at rel, a
// slash-separated path from the repository root: Renovate reads a
// managerFilePatterns entry that is wrapped in slashes as a regular expression
// against the path, and any other as a glob.
func renovateManagerScans(t *testing.T, m renovateManager, rel string) bool {
	t.Helper()

	for _, pattern := range m.filePatterns {
		if inner, ok := strings.CutPrefix(pattern, "/"); ok {
			inner, ok = strings.CutSuffix(inner, "/")
			if !ok {
				t.Fatalf("%s: the manager described %q has the file pattern %q, which starts with a slash but does not end with one", renovateConfigPath, m.description, pattern)
			}

			re, err := regexp.Compile(inner)
			if err != nil {
				t.Fatalf("%s: the manager described %q has the file pattern %q, whose regular expression does not compile: %v", renovateConfigPath, m.description, pattern, err)
			}

			if re.MatchString(rel) {
				return true
			}

			continue
		}

		matches, err := path.Match(pattern, rel)
		if err != nil {
			t.Fatalf("%s: the manager described %q has the file pattern %q, which is no glob: %v", renovateConfigPath, m.description, pattern, err)
		}

		if matches {
			return true
		}
	}

	return false
}

// renovateManager is one entry of customManagers: what it is for, the files it
// reads, the regular expressions it reads them with and the strategy that decides
// how those expressions combine.
type renovateManager struct {
	description  string
	filePatterns []string
	matchStrings []string
	// strategy is the entry's matchStringsStrategy, empty when it sets none:
	// Renovate's default, "any", reads every matchString on its own.
	strategy string
	// templates are the dependency-naming templates the entry sets, in the order of
	// renovateDependencyTemplates: Renovate's createDependency fills those fields in
	// after the match, in place of the group the matchString captures, so a manager
	// that sets one names a dependency the templates alone decide (issue #981). It
	// is empty when the entry sets none, and a template that names no part of the
	// dependency, versioningTemplate among them, is no part of it either.
	templates []string
}

// renovateDependencyTemplates are the customManagers keys whose template fills in a
// field the pin's dependency is read from: Renovate's createDependency applies them
// after the match, so a set template wins over the group of the same name (issue
// #981). A template of another field, versioningTemplate or extractVersionTemplate
// among them, names no part of the dependency.
var renovateDependencyTemplates = []string{"depNameTemplate", "packageNameTemplate", "datasourceTemplate"}

// renovateStrategies are the matchStringsStrategy values Renovate reads: every
// matchString on its own ("any", the default), their matches combined per line
// ("combination"), and the later expressions over the earlier one's matches
// ("recursive").
var renovateStrategies = []string{"any", "combination", "recursive"}

// renovateFiles lists the files of the repository at root that match the
// slash-separated globs, as paths from the root, in the order filepath.Glob
// reads them.
func renovateFiles(t *testing.T, root string, globs []string) []string {
	t.Helper()

	var files []string

	for _, pattern := range globs {
		matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if err != nil {
			t.Fatalf("list %s: %v", pattern, err)
		}

		for _, match := range matches {
			rel, err := filepath.Rel(root, match)
			if err != nil {
				t.Fatalf("relative path of %s: %v", match, err)
			}

			files = append(files, filepath.ToSlash(rel))
		}
	}

	return files
}

// renovateRepositoryFiles lists every file of the repository tree at root, as
// slash-separated paths from it, in fs.WalkDir's lexical order: a
// customManager's managerFilePatterns may be a regular expression, which no glob
// lists the files for, so the files a manager reads are found by walking the tree
// and asking it (renovateManagerScans). The walk leaves out no part of the
// repository, and no other tree's: .git, a worktree's gitlink file as well as its
// directory, the other units' worktrees, the caches, the build output and the
// scratch directories a manager reads nothing from.
func renovateRepositoryFiles(t *testing.T, root string) []string {
	t.Helper()

	var files []string

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			if renovatePrunedDir(d.Name()) {
				return fs.SkipDir
			}

			return nil
		}

		// A worktree carries .git as a file naming the shared directory (a gitlink), which is no part of the
		// repository's text either.
		if d.Name() == ".git" {
			return nil
		}

		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}

		files = append(files, filepath.ToSlash(rel))

		return nil
	})
	if err != nil {
		t.Fatalf("list the files of %s: %v", root, err)
	}

	return files
}

// renovatePrunedDirs are the directories the tree walk leaves out by name: the
// repository's git directory, the worktrees the deck's other units work in, the
// caches the tool scripts keep under .cache/ (docs/adr/0057), the build output,
// the scratch directories and the vendored dependencies. A manager reads no file
// of them, and another unit's worktree holds that unit's copy of the repository,
// not this one's.
var renovatePrunedDirs = map[string]bool{
	".git":            true,
	".worktrees":      true,
	".cache":          true,
	"bin":             true,
	".scratch":        true,
	".dot-agent-deck": true,
	"node_modules":    true,
}

// renovatePrunedDir reports whether the tree walk leaves out a directory by that name.
func renovatePrunedDir(name string) bool {
	return renovatePrunedDirs[name]
}

// TestTheRepositoryWalkListsOnlyTheRepositorysOwnFiles pins which directories the tree walk leaves out by name: .git,
// the worktrees and caches other units of the workspace write, and the build output and scratch directories, so the
// walk reads this repository's own files and no other tree's. A .git file, which a worktree carries as a gitlink
// instead of a directory, is no part of it either; a directory is left out by name wherever it sits, a fixture's
// build output as well as the root's.
func TestTheRepositoryWalkListsOnlyTheRepositorysOwnFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	files := map[string]string{
		"README.md":                     "# fixture\n",
		"mk/shift2eu.mk":                "IMAGE := example.com/tool:v1.0.0\n",
		".git":                          "gitdir: /elsewhere/.git/worktrees/fixture\n",
		".github/workflows/ci.yml":      "name: fixture\n",
		".worktrees/other/README.md":    "# another unit\n",
		".cache/tool/README.md":         "# cached\n",
		".scratch/notes.md":             "# scratch\n",
		".dot-agent-deck/state.json":    "{}\n",
		"bin/shift2eu":                  "binary\n",
		"node_modules/tool/README.md":   "# a dependency\n",
		"testdata/.cache/README.md":     "# a fixture's cache\n",
		"testdata/bin/golden.txt":       "golden\n",
		"testdata/node_modules/fixture": "fixture\n",
	}

	for rel, body := range files {
		file := filepath.Join(root, filepath.FromSlash(rel))

		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatalf("create the directory of %s: %v", rel, err)
		}

		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	want := []string{".github/workflows/ci.yml", "README.md", "mk/shift2eu.mk"}

	if got := renovateRepositoryFiles(t, root); !slices.Equal(got, want) {
		t.Errorf("renovateRepositoryFiles listed %v, want %v: the walk reads the repository's own files, and a .git file, as a worktree carries one, is no part of them", got, want)
	}
}

// renovateAnnotationColumn returns the column of the "#" that starts a
// `# renovate:` line: the offset a customManager's match starts at to read the
// pin below it. It returns -1 when the line is no annotation.
func renovateAnnotationColumn(line string) int {
	trimmed := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(trimmed, renovateComment) {
		return -1
	}

	return len(line) - len(trimmed)
}

// renovateCustomManagers returns the entries of customManagers in the repository's
// Renovate configuration, and fails when the document does not read.
func renovateCustomManagers(t *testing.T, root string) []renovateManager {
	t.Helper()

	doc, err := os.ReadFile(filepath.Join(root, renovateConfigPath))
	if err != nil {
		t.Fatalf("read %s: %v; the file's customManagers decide which pinned versions Renovate bumps (CLAUDE.md rule 7)", renovateConfigPath, err)
	}

	managers, err := parseCustomManagers(string(doc))
	if err != nil {
		t.Fatalf("%s: %v", renovateConfigPath, err)
	}

	if len(managers) == 0 {
		t.Fatalf("%s: customManagers holds no manager", renovateConfigPath)
	}

	return managers
}

// parseCustomManagers reads the customManagers array of a Renovate JSON5 document:
// each entry's description, its managerFilePatterns, its matchStrings, its
// matchStringsStrategy, which stays empty when the entry sets none, and the
// dependency-naming templates it sets, renovateDependencyTemplates. It refuses a
// shape it does not follow rather than guess at it: a document that is no object,
// a customManagers that is no array of objects, and an entry whose description,
// managerFilePatterns or matchStrings is missing or of another type, or whose
// matchStringsStrategy is no string or names no strategy Renovate reads.
func parseCustomManagers(doc string) ([]renovateManager, error) {
	tokens, err := json5Tokens(doc)
	if err != nil {
		return nil, err
	}

	value, next, err := json5Value(tokens, 0)
	if err != nil {
		return nil, err
	}

	if next != len(tokens) {
		return nil, fmt.Errorf("the document holds %d tokens after its one value", len(tokens)-next)
	}

	config, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("the document is no object")
	}

	entries, ok := config["customManagers"].([]any)
	if !ok {
		return nil, errors.New("customManagers is no array")
	}

	managers := make([]renovateManager, 0, len(entries))

	for i, entry := range entries {
		fields, ok := entry.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("customManagers entry %d is no object", i+1)
		}

		manager := renovateManager{}

		if manager.description, ok = fields["description"].(string); !ok {
			return nil, fmt.Errorf("customManagers entry %d holds no description", i+1)
		}

		if manager.filePatterns, err = json5Strings(fields["managerFilePatterns"]); err != nil {
			return nil, fmt.Errorf("customManagers entry %d: managerFilePatterns: %w", i+1, err)
		}

		if manager.matchStrings, err = json5Strings(fields["matchStrings"]); err != nil {
			return nil, fmt.Errorf("customManagers entry %d: matchStrings: %w", i+1, err)
		}

		for _, key := range renovateDependencyTemplates {
			if _, ok := fields[key]; ok {
				manager.templates = append(manager.templates, key)
			}
		}

		if raw, ok := fields["matchStringsStrategy"]; ok {
			if manager.strategy, ok = raw.(string); !ok {
				return nil, fmt.Errorf("customManagers entry %d: matchStringsStrategy is no string", i+1)
			}

			// JSON5 writes a number as a bare token, which the tokenizer hands over as its text, so the reader
			// refuses a strategy it does not know by name rather than counting matches under a rule it does not
			// follow.
			if !slices.Contains(renovateStrategies, manager.strategy) {
				return nil, fmt.Errorf("customManagers entry %d: matchStringsStrategy %q is no strategy Renovate reads (%s)",
					i+1, manager.strategy, strings.Join(renovateStrategies, ", "))
			}
		}

		managers = append(managers, manager)
	}

	return managers, nil
}

// TestParseCustomManagersReadsMatchStringsStrategy pins how the reader reads an entry's matchStringsStrategy: the
// strategy Renovate combines the matchStrings with, empty when the entry sets none (Renovate's default, "any"),
// and an error for a strategy Renovate does not read, which the audit refuses rather than counting matches under a
// rule it does not follow. JSON5 writes a number as a bare token, which the tokenizer hands over as the string
// "1", so the reader refuses a strategy it does not know by name rather than trusting any string.
func TestParseCustomManagersReadsMatchStringsStrategy(t *testing.T) {
	t.Parallel()

	// document wraps one customManagers entry, the shape the configuration holds, around the fields a case sets.
	document := func(strategy string) string {
		return `{
	customManagers: [
		{
			description: 'fixture: one entry',
			managerFilePatterns: ['/^dev/fixture\\.sh$/'],
			matchStrings: ['(?<currentValue>\\S+)'],` + strategy + `
		},
	],
}`
	}

	cases := []struct {
		name     string
		strategy string
		want     string
		wantErr  string
	}{
		{
			name: "no strategy set",
		},
		{
			name:     "any",
			strategy: "\nmatchStringsStrategy: 'any',",
			want:     "any",
		},
		{
			name:     "recursive",
			strategy: "\nmatchStringsStrategy: 'recursive',",
			want:     "recursive",
		},
		{
			name:     "combination",
			strategy: "\nmatchStringsStrategy: 'combination',",
			want:     "combination",
		},
		{
			name:     "a number, which JSON5 writes as a bare token",
			strategy: "\nmatchStringsStrategy: 1,",
			wantErr:  "matchStringsStrategy",
		},
		{
			name:     "a strategy Renovate does not read",
			strategy: "\nmatchStringsStrategy: 'every',",
			wantErr:  "matchStringsStrategy",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			managers, err := parseCustomManagers(document(tc.strategy))

			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("parseCustomManagers read the entry's matchStringsStrategy %q with no error, want an error naming it: the audit counts matches under a strategy it has read, and a strategy no reader knows is refused rather than counted", strings.TrimSpace(tc.strategy))
				}

				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("parseCustomManagers failed with %v, want an error naming %q", err, tc.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatalf("parseCustomManagers: %v", err)
			}

			if len(managers) != 1 {
				t.Fatalf("parseCustomManagers read %d managers, want one", len(managers))
			}

			if managers[0].strategy != tc.want {
				t.Errorf("parseCustomManagers read the entry's matchStringsStrategy as %q, want %q", managers[0].strategy, tc.want)
			}
		})
	}
}

// TestParseCustomManagersReadsDependencyTemplates pins which of a customManagers entry's
// templates the reader keeps: the keys that name a field the pin's dependency is read
// from, renovateDependencyTemplates, in that list's own order whatever order the entry
// writes them in, and no other key — versioningTemplate and extractVersionTemplate among
// them, which name no part of the dependency. Renovate's createDependency fills those
// three fields in after the match, in place of the groups the matchString captures, so an
// entry that sets one names a dependency the audit cannot read (issue #981).
func TestParseCustomManagersReadsDependencyTemplates(t *testing.T) {
	t.Parallel()

	// document wraps one customManagers entry, the shape the configuration holds,
	// around the templates a case sets.
	document := func(templates string) string {
		return `{
	customManagers: [
		{
			description: 'fixture: one entry',
			managerFilePatterns: ['/^dev/fixture\\.sh$/'],
			matchStrings: ['(?<currentValue>\\S+)'],` + templates + `
		},
	],
}`
	}

	cases := []struct {
		name      string
		templates string
		want      []string
	}{
		{
			name: "no template set",
		},
		{
			name:      "the three templates that name a field the dependency is read from",
			templates: "\ndepNameTemplate: 'bubblewrap',\npackageNameTemplate: 'example.com/bubblewrap',\ndatasourceTemplate: 'deb',",
			want:      renovateDependencyTemplates,
		},
		{
			name:      "the same three written in another order, which the reader reads in its own",
			templates: "\ndatasourceTemplate: 'deb',\npackageNameTemplate: 'example.com/bubblewrap',\ndepNameTemplate: 'bubblewrap',",
			want:      renovateDependencyTemplates,
		},
		{
			name:      "one of the three beside a template that names no part of the dependency",
			templates: "\nversioningTemplate: 'semver',\ndepNameTemplate: 'bubblewrap',",
			want:      []string{"depNameTemplate"},
		},
		{
			name:      "only templates of fields that name no part of the dependency",
			templates: "\nversioningTemplate: 'semver',\nextractVersionTemplate: '^v?(?<version>.*)$',",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			managers, err := parseCustomManagers(document(tc.templates))
			if err != nil {
				t.Fatalf("parseCustomManagers: %v", err)
			}

			if len(managers) != 1 {
				t.Fatalf("parseCustomManagers read %d managers, want one", len(managers))
			}

			if got := managers[0].templates; !slices.Equal(got, tc.want) {
				t.Errorf("parseCustomManagers read the entry's dependency-naming templates as %v, want %v: the audit refuses a dependency a template names, so the reader has to report every template that fills one of the three fields (CLAUDE.md rule 7, issue #981)", got, tc.want)
			}
		})
	}
}

// json5Strings reads a JSON5 value as the strings an array holds, and refuses
// anything else.
func json5Strings(value any) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, errors.New("no array")
	}

	out := make([]string, 0, len(items))

	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, errors.New("an element is no string")
		}

		out = append(out, s)
	}

	return out, nil
}

// json5Tokens splits a JSON5 document into its tokens: a quoted string, decoded,
// a bare word, and one of the punctuation characters { } [ ] : ,. Line comments,
// block comments and white space are skipped.
//
// A string's backslash escapes the character after it, so '\\s' is the two
// characters \s and '\"' one quote: that is how Renovate's regular expressions are
// written. An escape of any other character is kept as written, so a regular
// expression written with a single backslash reaches regexp unchanged rather than
// losing the backslash.
func json5Tokens(doc string) ([]string, error) {
	tokens := []string{}

	for i := 0; i < len(doc); {
		switch {
		case strings.ContainsRune(" \t\r\n", rune(doc[i])):
			i++
		case strings.HasPrefix(doc[i:], "//"):
			for i < len(doc) && doc[i] != '\n' {
				i++
			}
		case strings.HasPrefix(doc[i:], "/*"):
			end := strings.Index(doc[i+2:], "*/")
			if end < 0 {
				return nil, errors.New("a block comment is not closed")
			}

			i += 2 + end + 2
		case doc[i] == '\'' || doc[i] == '"':
			text, next, err := json5String(doc, i)
			if err != nil {
				return nil, err
			}

			tokens = append(tokens, text)

			i = next
		case strings.ContainsRune("{}[]:,", rune(doc[i])):
			tokens = append(tokens, doc[i:i+1])

			i++
		default:
			start := i

			for i < len(doc) && !strings.ContainsRune(" \t\r\n{}[]:,'\"", rune(doc[i])) &&
				!strings.HasPrefix(doc[i:], "//") && !strings.HasPrefix(doc[i:], "/*") {
				i++
			}

			if start == i {
				return nil, fmt.Errorf("the character %q is no part of a JSON5 document this reader follows", doc[i])
			}

			tokens = append(tokens, doc[start:i])
		}
	}

	return tokens, nil
}

// json5String reads the quoted string that starts at doc[start], the quote
// included, and returns it decoded with the index of the character after its
// closing quote.
func json5String(doc string, start int) (string, int, error) {
	quote := doc[start]

	var text strings.Builder

	for i := start + 1; i < len(doc); i++ {
		switch doc[i] {
		case quote:
			return text.String(), i + 1, nil
		case '\\':
			if i+1 >= len(doc) {
				return "", 0, errors.New("a string ends in a backslash")
			}

			switch next := doc[i+1]; next {
			case '\\', '\'', '"':
				text.WriteByte(next)
			default:
				text.WriteByte('\\')
				text.WriteByte(next)
			}

			i++
		default:
			text.WriteByte(doc[i])
		}
	}

	return "", 0, fmt.Errorf("the string that starts at byte %d is not closed", start)
}

// json5Value parses the JSON5 value the tokens from i describe and returns it with
// the index of the first token after it: an object as map[string]any, an array as
// []any, and a string, quoted or bare, as string.
func json5Value(tokens []string, i int) (any, int, error) {
	if i >= len(tokens) {
		return nil, i, errors.New("the document ends before a value")
	}

	switch tokens[i] {
	case "{":
		object := map[string]any{}

		i++

		for {
			if i >= len(tokens) {
				return nil, i, errors.New("an object is not closed")
			}

			if tokens[i] == "}" {
				return object, i + 1, nil
			}

			key := tokens[i]

			i++
			if i >= len(tokens) || tokens[i] != ":" {
				return nil, i, fmt.Errorf("the key %q is followed by no colon", key)
			}

			value, next, err := json5Value(tokens, i+1)
			if err != nil {
				return nil, next, err
			}

			object[key] = value

			i = next
			if i < len(tokens) && tokens[i] == "," {
				i++
			}
		}
	case "[":
		var array []any

		i++

		for {
			if i >= len(tokens) {
				return nil, i, errors.New("an array is not closed")
			}

			if tokens[i] == "]" {
				return array, i + 1, nil
			}

			value, next, err := json5Value(tokens, i)
			if err != nil {
				return nil, next, err
			}

			array = append(array, value)

			i = next
			if i < len(tokens) && tokens[i] == "," {
				i++
			}
		}
	default:
		return tokens[i], i + 1, nil
	}
}

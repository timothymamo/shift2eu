package lint_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// renovateAnnotationLine matches one annotated pin's comment, at the start of
// a line: what a customManager's match must start at to read the pin below it.
var renovateAnnotationLine = regexp.MustCompile(`(?m)^[ \t]*# renovate: datasource=\S+ depName=\S+.*$`)

// TestEveryAnnotatedMakeAndDevPinIsRead pins that Renovate reads every
// annotated pin of the make files and of the scripts under dev/: the
// Makefile, the mk/ files it includes (docs/adr/0057), and dev/*.sh, where
// make lint-core's pinned actionlint and gitleaks releases live. Each
// `# renovate: datasource=... depName=...` comment there must be where a match
// of a customManager that scans the file starts, so the pin below it is one
// Renovate bumps: a pin moved to a file no manager scans, as the Makefile's
// container image pins moved to mk/shift2eu.mk, would otherwise go stale
// without a sound (CLAUDE.md rule 7). The workflows have their own test
// (TestEveryAnnotatedWorkflowPinIsScanned).
func TestEveryAnnotatedMakeAndDevPinIsRead(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)
	managers := renovateCustomManagers(t, root)

	var files []string

	for _, pattern := range []string{"Makefile", "mk/*.mk", "dev/*.sh"} {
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

	annotated := 0

	for _, rel := range files {
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		comments := renovateAnnotationLine.FindAllStringIndex(string(src), -1)
		if len(comments) == 0 {
			continue
		}

		// starts holds the offsets at which a match of a manager scanning
		// the file starts, with the comment's own indentation skipped.
		starts := map[int]bool{}

		for _, manager := range managers {
			if !renovateManagerScans(t, manager, rel) {
				continue
			}

			for _, expr := range manager.matchStrings {
				re := compileRenovateRegexp(t, manager, expr)

				for _, match := range re.FindAllStringIndex(string(src), -1) {
					starts[match[0]] = true
				}
			}
		}

		for _, comment := range comments {
			annotated++

			line := string(src[comment[0]:comment[1]])
			at := comment[0] + len(line) - len(strings.TrimLeft(line, " \t"))

			if !starts[at] {
				t.Errorf("%s: %s holds the pin %q, which no customManager that scans the file reads: Renovate would never bump it, and nothing says so (CLAUDE.md rule 7, docs/adr/0057)",
					renovateConfigPath, rel, strings.TrimSpace(line))
			}
		}
	}

	if annotated == 0 {
		t.Fatalf("no file of Makefile, mk/*.mk or dev/*.sh holds an annotated pin, so this test proves nothing: mk/shift2eu.mk's images and dev/actionlint.sh's and dev/gitleaks.sh's releases are pinned there")
	}
}

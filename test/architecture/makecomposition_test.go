package architecture_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// makeSourcesGlob lists the mk/ files make reads beside the template core's
// Makefile (docs/adr/0057).
const makeSourcesGlob = "mk/*.mk"

// checkStepsAssignment matches the assignment of CHECK_STEPS in the template
// core's Makefile.
var checkStepsAssignment = regexp.MustCompile(`(?m)^CHECK_STEPS\s*:=\s*(.*)$`)

// checkExtraPrerequisite matches a `check-extra: <prerequisites>` line: a target
// declaration with prerequisites after the colon, in any mk/ file. The empty
// declaration the Makefile writes (check-extra with no prerequisite, just a
// recipe that does nothing) matches nothing, which is its point.
var checkExtraPrerequisite = regexp.MustCompile(`(?m)^check-extra:[ \t]+(\S.*)$`)

// commitAssignment matches the assignment of the go pack's COMMIT stamp.
var commitAssignment = regexp.MustCompile(`(?m)^COMMIT\s*\?=.*$`)

// readMakeSources returns the Makefile and every mk/ file it includes, keyed by
// their slash-separated paths from the repository root.
func readMakeSources(t *testing.T, root string) map[string]string {
	t.Helper()

	paths := []string{"Makefile"}

	matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(makeSourcesGlob)))
	if err != nil {
		t.Fatalf("list %s: %v", makeSourcesGlob, err)
	}

	for _, match := range matches {
		rel, err := filepath.Rel(root, match)
		if err != nil {
			t.Fatalf("relative path of %s: %v", match, err)
		}

		paths = append(paths, filepath.ToSlash(rel))
	}

	if len(paths) < 2 {
		t.Fatalf("%s holds no mk/ file, so this test would pin nothing: the template core's Makefile and its included files are what make reads", makeSourcesGlob)
	}

	sources := make(map[string]string, len(paths))

	for _, rel := range paths {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		sources[rel] = string(body)
	}

	return sources
}

// TestMakeCheckRunsTheTemplateSteps pins make check's composition after the
// split into the template core and mk/ (docs/adr/0057): the Makefile's
// CHECK_STEPS is exactly lint-core, lint, test, vuln and check-extra, in that
// order, and check-extra's prerequisites, spread over the mk/ files that add
// them, are exactly tidy-check (the go pack's) and infra-check (shift2eu's).
// Every step runs whatever an earlier one did, so a split that drops a step, or
// a product check that stops being part of make check, would otherwise pass in
// silence.
func TestMakeCheckRunsTheTemplateSteps(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	sources := readMakeSources(t, root)

	assignments := checkStepsAssignment.FindAllStringSubmatch(sources["Makefile"], -1)
	if len(assignments) != 1 {
		t.Fatalf("the Makefile holds %d `CHECK_STEPS :=` lines, want exactly one: the template core owns make check's list", len(assignments))
	}

	wantSteps := []string{"lint-core", "lint", "test", "vuln", "check-extra"}
	if diff := cmp.Diff(wantSteps, strings.Fields(assignments[0][1])); diff != "" {
		t.Errorf("the Makefile's CHECK_STEPS (-want +got): every step runs as its own make and a failure is repeated at the end, so a step missing here is one make check never runs:\n%s", diff)
	}

	var prerequisites []string

	for _, rel := range slices.Sorted(maps.Keys(sources)) {
		for _, m := range checkExtraPrerequisite.FindAllStringSubmatch(sources[rel], -1) {
			prerequisites = append(prerequisites, strings.Fields(m[1])...)
		}
	}

	slices.Sort(prerequisites)

	wantPrerequisites := []string{"infra-check", "tidy-check"}
	if diff := cmp.Diff(wantPrerequisites, prerequisites); diff != "" {
		t.Errorf("check-extra's prerequisites across the Makefile and mk/*.mk (-want +got): make check runs every one of them, so the go pack's tidy-check and shift2eu's offline infra-check must both be there:\n%s", diff)
	}
}

// TestLangPackCommitStampIsGitsShortHead pins mk/lang.mk's COMMIT to git's own
// short hash, `git rev-parse --short HEAD` (docs/adr/0015:118): neither the
// template's `--short=12` nor a fixed cut, which its own amendment replaced for
// the release binaries only. The Makefile's stamp is the one a development
// build reports, and git lengthens the abbreviation as a clone holds more
// objects, so a fixed length here would disagree with git and with the value
// ci.yml's dry run stamps its binary.
func TestLangPackCommitStampIsGitsShortHead(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	sources := readMakeSources(t, root)

	body, ok := sources["mk/lang.mk"]
	if !ok {
		t.Fatalf("the Makefile includes no mk/lang.mk, so this test cannot read the go pack's COMMIT stamp")
	}

	assignments := commitAssignment.FindAllString(body, -1)
	if len(assignments) != 1 {
		t.Fatalf("mk/lang.mk holds %d `COMMIT ?=` lines, want exactly one: the go pack owns the stamp make build writes into the binary", len(assignments))
	}

	if !strings.Contains(assignments[0], "git rev-parse --short HEAD") {
		t.Errorf("mk/lang.mk's COMMIT is %q, want it to run `git rev-parse --short HEAD`: git picks the short length from the clone's object count, as every other place stamping this commit does (docs/adr/0015:118)", strings.TrimSpace(assignments[0]))
	}

	if strings.Contains(assignments[0], "--short=") {
		t.Errorf("mk/lang.mk's COMMIT is %q, want `git rev-parse --short HEAD` and no fixed length: the template's `--short=12` was taken by mistake, and a fixed cut is what the release binaries use instead of git's abbreviation (docs/adr/0015:118)", strings.TrimSpace(assignments[0]))
	}
}

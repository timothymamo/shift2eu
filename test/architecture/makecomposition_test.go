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

// makefileInclude matches one of the template core's includes: a whole line
// naming an mk/ file by the Makefile's own directory, MAKEFILE_DIR, which is how
// it includes them however make found it (issue #918).
var makefileInclude = regexp.MustCompile(`(?m)^include \$\(MAKEFILE_DIR\)(mk/\S+)$`)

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
// their slash-separated paths from the repository root. It reads the Makefile's
// own include lines, so a file in mk/ that the Makefile does not include is not
// read: make reads nothing of it, and a step in it would never run. An include
// that names a file which is not there fails the test, as make would.
func readMakeSources(t *testing.T, root string) map[string]string {
	t.Helper()

	readFile := func(rel string) string {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		return string(body)
	}

	makefile := readFile("Makefile")

	includes := makefileInclude.FindAllStringSubmatch(makefile, -1)
	if len(includes) == 0 {
		t.Fatalf("the Makefile holds no `include $(MAKEFILE_DIR)mk/...` line, so this test would pin nothing: the template core's Makefile and the mk/ files it includes are what make reads")
	}

	sources := map[string]string{"Makefile": makefile}

	for _, include := range includes {
		rel := include[1]
		if _, ok := sources[rel]; ok {
			t.Fatalf("the Makefile includes %s twice, so one of the two includes overrides the other's targets", rel)
		}

		sources[rel] = readFile(rel)
	}

	return sources
}

// TestMakeCheckRunsTheTemplateSteps pins make check's composition after the
// split into the template core and mk/ (docs/adr/0057): the Makefile's
// CHECK_STEPS is exactly lint-core, lint, test-arch, test, vuln and check-extra,
// in that order, and check-extra's prerequisites, spread over the mk/ files that
// add them, are exactly tidy-check (the go pack's) and infra-check (shift2eu's).
// Every step runs whatever an earlier one did, so a split that drops a step, or
// a product check that stops being part of make check, would otherwise pass in
// silence. test-arch is the step issue #1010 adds: make test excludes the two
// architecture packages from its race run, and test-arch runs them without the
// race detector, so make check still runs every package.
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

	wantSteps := []string{"lint-core", "lint", "test-arch", "test", "vuln", "check-extra"}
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
		t.Errorf("check-extra's prerequisites across the Makefile and the mk/ files it includes (-want +got): make check runs every one of them, so the go pack's tidy-check and shift2eu's offline infra-check must both be there:\n%s", diff)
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

// TestMakefileGitHooksTargetSetsOnlyTheRepositoryHooksPath pins issue #999's optional check: the Makefile's git-hooks
// target sets core.hooksPath to the repository's own .githooks directory and nothing else, so the one git config write
// the roles still run through make keeps the repository's hooks rather than a directory of anyone's choosing.
func TestMakefileGitHooksTargetSetsOnlyTheRepositoryHooksPath(t *testing.T) {
	t.Parallel()

	sources := readMakeSources(t, repositoryRoot(t))

	var recipe []string

	inTarget := false

	for _, line := range strings.Split(sources["Makefile"], "\n") {
		if strings.HasPrefix(line, "git-hooks:") {
			inTarget = true

			continue
		}

		if !inTarget {
			continue
		}

		if strings.HasPrefix(line, "\t") {
			recipe = append(recipe, strings.TrimSpace(strings.TrimPrefix(line, "\t")))

			continue
		}

		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}

		break
	}

	want := []string{"git config core.hooksPath .githooks"}
	if diff := cmp.Diff(want, recipe); diff != "" {
		t.Errorf("the Makefile's git-hooks target must set core.hooksPath to the repository's own .githooks and nothing else (issue #999) (-want +got):\n%s", diff)
	}
}

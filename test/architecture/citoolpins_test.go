// Pins that CI's tooling holds its own pins (issue #913).
//
// The VM is built from agents-host's Lima documents, not from this repository's
// own template, so no part of CI reads that template any more: each pin a
// workflow uses - Node, shellcheck, golangci-lint, govulncheck, cosign, Go -
// lives in the workflow that uses it, with the Renovate rule that moves it
// there, and the tests that used to hold CI's pins equal to the template's now
// hold the workflows that share a pin equal to each other.
//
// The template itself stays (its removal is a later issue), as do the tests of
// the host tooling that builds the VM from it, test/devenv, and the workflow
// that checks the VM's own pins, vm-tools.yml. Nothing else may name the
// template: a comment that points a maintainer or an agent at it is how a pin
// creeps back into it.
package architecture_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// ciToolingRoots are the trees that hold CI's own tooling: the workflows CI
// runs, the programs under ci/, and the tests under test/, whose own tree holds
// the pins of every workflow.
var ciToolingRoots = []string{".github/workflows", "ci", "test"}

// releaseWorkflow and securityWorkflow are the other workflows that pin a tool
// the scheduled audit pins too: release.yml signs with cosign, and security.yml
// runs govulncheck (issue #913).
const (
	releaseWorkflow  = ".github/workflows/release.yml"
	securityWorkflow = ".github/workflows/security.yml"
)

// TestNoCIToolingNamesTheVMTemplate fails, naming each file, when a workflow
// CI runs, a file under ci/ or a file under test/ names the VM's template
// (issue #913). The check of the VM's own pins, vm-tools.yml, and the tests of
// the host tooling that builds the VM, test/devenv, are left out: they are the
// host's, not CI's, and stay for now (maintainer, 2026-12-10).
func TestNoCIToolingNamesTheVMTemplate(t *testing.T) {
	t.Parallel()

	// forbidden is the VM's template, built here rather than written, so this
	// file holds no match of its own and needs no exemption from the walk.
	forbidden := "lima" + ".yaml"

	var named []string

	for _, dir := range ciToolingRoots {
		walk, err := toolingFilesNaming(repoRoot, dir, forbidden)
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}

		if walk.scanned == 0 {
			t.Errorf("%s: the walk read no file, so it holds nothing about whether CI's tooling names %s (issue #913)", dir, forbidden)
		}

		named = append(named, walk.named...)
	}

	slices.Sort(named)

	for _, rel := range named {
		t.Errorf("%s names %s: no pin CI uses is read from the VM's template any more, each lives in the workflow that uses it, so nothing under .github/workflows (vm-tools.yml aside), ci/ or test/ (test/devenv aside) may name it (issue #913)", rel, forbidden)
	}

	// The positive control (issue #913's review): the walk must find the name
	// where a workflow - .yml or .yaml, GitHub runs both - or a test would hold
	// it, and skip exactly the two places that are the host's - test/devenv and
	// .github/workflows/vm-tools.yml - and the files that are no workflow. A
	// walk that reads nothing, or one that reads the wrong files, fails here
	// instead of passing the check above by finding nothing.
	t.Run("a temporary tree", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()

		for _, rel := range []string{
			"test/notes.md",
			"test/devenv/notes.md",
			".github/workflows/notes.md",
			".github/workflows/notes.yml",
			".github/workflows/notes.yaml",
			".github/workflows/vm-tools.yml",
		} {
			path := filepath.Join(base, filepath.FromSlash(rel))

			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatalf("make %s's directory: %v", rel, err)
			}

			if err := os.WriteFile(path, []byte("this file names the "+forbidden+" template\n"), 0o600); err != nil {
				t.Fatalf("write %s: %v", rel, err)
			}
		}

		for _, tc := range []struct {
			dir     string
			named   []string
			scanned int
		}{
			{dir: "test", named: []string{"test/notes.md"}, scanned: 1},
			{dir: ".github/workflows", named: []string{".github/workflows/notes.yaml", ".github/workflows/notes.yml"}, scanned: 2},
		} {
			t.Run(tc.dir, func(t *testing.T) {
				t.Parallel()

				walk, err := toolingFilesNaming(base, tc.dir, forbidden)
				if err != nil {
					t.Fatalf("walk %s: %v", tc.dir, err)
				}

				slices.Sort(walk.named)

				if !slices.Equal(tc.named, walk.named) {
					t.Errorf("the walk of %s named %q, want %q: the name in a file the walk must read, and neither the host's own test/devenv nor a file that is no workflow, is what the check above rests on (issue #913)", tc.dir, walk.named, tc.named)
				}

				if walk.scanned != tc.scanned {
					t.Errorf("the walk of %s read %d files, want %d: a walk that reads nothing finds nothing, and would pass the check above whatever the workflows and the tests hold (issue #913)", tc.dir, walk.scanned, tc.scanned)
				}
			})
		}
	})
}

// toolingWalk is one root's walk: the files that name the template, and how
// many files the walk read, so a walk that read nothing cannot pass for one
// that found nothing (issue #913).
type toolingWalk struct {
	named   []string
	scanned int
}

// toolingFilesNaming returns what walking dir, a tree under base, found: the
// files that hold name, and how many files the walk read. It reads every
// regular file, except the host tooling's own (test/devenv) and, in
// .github/workflows, every file but the workflows themselves - .yml and .yaml,
// the two extensions GitHub runs - and vm-tools.yml. It walks through an
// os.Root, so no path it reads can reach outside dir.
func toolingFilesNaming(base, dir, name string) (toolingWalk, error) {
	root, err := os.OpenRoot(filepath.Join(base, filepath.FromSlash(dir)))
	if err != nil {
		return toolingWalk{}, err
	}

	var walk toolingWalk

	walkErr := fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		switch {
		case d.IsDir():
			if dir == "test" && rel == "devenv" {
				return fs.SkipDir
			}

			return nil
		case !d.Type().IsRegular():
			return nil
		case dir == ".github/workflows":
			// GitHub runs a workflow whatever extension it has, .yml or .yaml,
			// so a pin a maintainer moved into a .yaml file is read too
			// (issue #913's review).
			if ext := filepath.Ext(rel); (ext != ".yml" && ext != ".yaml") || rel == "vm-tools.yml" {
				return nil
			}
		}

		walk.scanned++

		data, err := root.ReadFile(rel)
		if err != nil {
			return err
		}

		if strings.Contains(string(data), name) {
			walk.named = append(walk.named, filepath.ToSlash(filepath.Join(dir, rel)))
		}

		return nil
	})

	closeErr := root.Close()

	if walkErr != nil {
		return toolingWalk{}, walkErr
	}

	return walk, closeErr
}

// cosignReleasePin matches the cosign releases release.yml pins: the with:
// cosign-release: of its cosign-installer steps, in the sign job and in the
// verify job.
var cosignReleasePin = regexp.MustCompile(`(?m)^[ \t]*cosign-release:[ \t]*(\S+)[ \t]*$`)

// cosignVersionPin and govulncheckVersionPin match the two tools' env: pins:
// the scheduled audit's own cosign download, and both workflows' govulncheck
// install.
var (
	cosignVersionPin      = regexp.MustCompile(`(?m)^[ \t]*COSIGN_VERSION:[ \t]*(\S+)[ \t]*$`)
	govulncheckVersionPin = regexp.MustCompile(`(?m)^[ \t]*GOVULNCHECK_VERSION:[ \t]*(\S+)[ \t]*$`)
)

// ciToolPin is one workflow's pin of a tool: the workflow, the line form that
// holds the pin there, and the document, so a failure can name where to look.
type ciToolPin struct {
	rel  string
	how  string
	doc  string
	form *regexp.Regexp
}

// cosignPins are the two workflows that pin cosign, side by side: release.yml's
// cosign-installer steps, whose cosign-release is the release they install, and
// the scheduled audit's COSIGN_VERSION, the release it downloads and checks
// against its own SHA-256 (issue #913).
func cosignPins(release, audit string) []ciToolPin {
	return []ciToolPin{
		{rel: releaseWorkflow, how: "a cosign-installer step's cosign-release", doc: release, form: cosignReleasePin},
		{rel: auditWorkflow, how: "COSIGN_VERSION", doc: audit, form: cosignVersionPin},
	}
}

// govulncheckPins are the two workflows that pin govulncheck: security.yml and
// the scheduled audit, each installing the same module at the same release
// (issue #913).
func govulncheckPins(security, audit string) []ciToolPin {
	return []ciToolPin{
		{rel: securityWorkflow, how: "GOVULNCHECK_VERSION", doc: security, form: govulncheckVersionPin},
		{rel: auditWorkflow, how: "GOVULNCHECK_VERSION", doc: audit, form: govulncheckVersionPin},
	}
}

// ciToolPinDrift returns a line for every way pins disagree: a pin form the
// workflow's document no longer holds, and every value that names another
// release than the first one does. A leading v is no difference: a
// `cosign-release: v3.1.6` and a COSIGN_VERSION: 3.1.6 name one release. An
// empty result means every workflow names one release (issue #913).
func ciToolPinDrift(pins []ciToolPin) []string {
	var want string

	var drift []string

	for _, pin := range pins {
		values := pin.form.FindAllStringSubmatch(pin.doc, -1)
		if len(values) == 0 {
			drift = append(drift, fmt.Sprintf("%s names no %s: the pin this check compares is gone", pin.rel, pin.how))

			continue
		}

		for _, m := range values {
			got := strings.TrimPrefix(m[1], "v")

			if want == "" {
				want = got

				continue
			}

			if got != want {
				drift = append(drift, fmt.Sprintf("%s's %s is %s, want v%s, the release the workflows before it name", pin.rel, pin.how, m[1], want))
			}
		}
	}

	return drift
}

// ciToolPinRewritten returns doc with every value form matches rewritten by f,
// standing in for the documents a Renovate bump that skipped its group would
// leave behind, or for the two spellings of one release: the check is run over
// these too, so it cannot pass by reading nothing (issue #913).
func ciToolPinRewritten(doc string, form *regexp.Regexp, f func(value string) string) string {
	return form.ReplaceAllStringFunc(doc, func(line string) string {
		m := form.FindStringSubmatch(line)
		if m == nil {
			return line
		}

		return strings.Replace(line, m[1], f(m[1]), 1)
	})
}

// TestWorkflowsSharingAToolPinAgree holds each set of workflows that share a
// tool pin to one release (issue #913). The VM is built from agents-host now,
// so nothing compares these pins with a template any more: what is left is the
// workflows that must agree with each other, whose Renovate group moves them in
// one PR, and a drift between two of them is one tool CI runs at two releases.
//
// The cases after the first three run the check over documents a bump that
// skipped its group would leave - the workflows as they are, with one value
// moved or left behind - so the check cannot pass by reading nothing or by
// comparing nothing (issue #913).
func TestWorkflowsSharingAToolPinAgree(t *testing.T) {
	t.Parallel()

	release := string(readRepositoryFile(t, releaseWorkflow))
	audit := string(readRepositoryFile(t, auditWorkflow))
	security := string(readRepositoryFile(t, securityWorkflow))

	// moved is the value a bump that skipped its Renovate group leaves in one
	// workflow alone: a release no workflow of the group names.
	moved := func(string) string { return "v0.0.0" }

	// movedButFirst leaves the first value alone and moves every later one, the
	// shape a bump that reached only one of release.yml's two cosign-installer
	// steps leaves: the check must read both, or a step drifts unseen.
	movedButFirst := func() func(string) string {
		seen := false

		return func(value string) string {
			if !seen {
				seen = true

				return value
			}

			return "v0.0.0"
		}
	}

	// unprefixed is the same release written without its leading v.
	unprefixed := func(value string) string { return strings.TrimPrefix(value, "v") }

	// auditWithoutV is the scheduled audit's document with its COSIGN_VERSION
	// written as the other spelling of the release release.yml's
	// cosign-release names. It is a case only while the rewrite changes the
	// document: once the audit's pin lost its leading v the rewrite would be a
	// no-op, and the case would quietly repeat the first one instead of pinning
	// the two spellings (issue #913's review).
	auditWithoutV := ciToolPinRewritten(audit, cosignVersionPin, unprefixed)

	if auditWithoutV == audit {
		t.Fatalf("removing a leading v from %s's COSIGN_VERSION changed nothing, so the case that pins the two spellings of one release would repeat the first one: that case rests on %s naming its release with a leading v, as v<release>, and it no longer does (issue #913)", auditWorkflow, auditWorkflow)
	}

	for _, tc := range []struct {
		name string
		pins []ciToolPin
		// agree is false for a case whose documents hold the drift the check
		// must report.
		agree bool
	}{
		{name: "the scheduled audit's cosign is the release's", pins: cosignPins(release, audit), agree: true},
		{name: "the scheduled audit's govulncheck is security.yml's", pins: govulncheckPins(security, audit), agree: true},
		{name: "a v on one side alone names the same release", pins: cosignPins(release, auditWithoutV), agree: true},
		{name: "release.yml's cosign bumped alone is refused", pins: cosignPins(ciToolPinRewritten(release, cosignReleasePin, moved), audit)},
		{name: "release.yml's second cosign-installer step bumped alone is refused", pins: cosignPins(ciToolPinRewritten(release, cosignReleasePin, movedButFirst()), audit)},
		{name: "the scheduled audit's cosign bumped alone is refused", pins: cosignPins(release, ciToolPinRewritten(audit, cosignVersionPin, moved))},
		{name: "security.yml's govulncheck bumped alone is refused", pins: govulncheckPins(ciToolPinRewritten(security, govulncheckVersionPin, moved), audit)},
		{name: "the scheduled audit's govulncheck bumped alone is refused", pins: govulncheckPins(security, ciToolPinRewritten(audit, govulncheckVersionPin, moved))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			drift := ciToolPinDrift(tc.pins)

			if tc.agree && len(drift) != 0 {
				t.Errorf("the workflows that share this pin name more than one tool release: Renovate holds each tool's group to one PR, so the pins are one release between PRs too (issue #913):\n%s", strings.Join(drift, "\n"))
			}

			if !tc.agree && len(drift) == 0 {
				t.Errorf("the documents of this case hold a drift the check did not report: a bump that moved one workflow of the group alone would pass this test, so the comparison reads nothing (issue #913)")
			}
		})
	}
}

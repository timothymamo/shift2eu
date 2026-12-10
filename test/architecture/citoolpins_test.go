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
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ciToolingRoots are the trees that hold CI's own tooling: the workflows CI
// runs, the programs under ci/, and the tests under test/, whose own tree holds
// the pins of every workflow.
var ciToolingRoots = []string{".github/workflows", "ci", "test"}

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
		names, err := toolingFilesNaming(dir, forbidden)
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}

		named = append(named, names...)
	}

	slices.Sort(named)

	for _, rel := range named {
		t.Errorf("%s names %s: no pin CI uses is read from the VM's template any more, each lives in the workflow that uses it, so nothing under .github/workflows (vm-tools.yml aside), ci/ or test/ (test/devenv aside) may name it (issue #913)", rel, forbidden)
	}
}

// toolingFilesNaming returns the files under dir, a tree of the repository, that
// hold name: every regular file, except the host tooling's own (test/devenv)
// and, in .github/workflows, every file but the workflows themselves and
// vm-tools.yml. It walks through an os.Root, so no path it reads can reach
// outside dir.
func toolingFilesNaming(dir, name string) ([]string, error) {
	root, err := os.OpenRoot(filepath.Join(repoRoot, filepath.FromSlash(dir)))
	if err != nil {
		return nil, err
	}

	var named []string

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
			if filepath.Ext(rel) != ".yml" || rel == "vm-tools.yml" {
				return nil
			}
		}

		data, err := root.ReadFile(rel)
		if err != nil {
			return err
		}

		if strings.Contains(string(data), name) {
			named = append(named, filepath.ToSlash(filepath.Join(dir, rel)))
		}

		return nil
	})

	closeErr := root.Close()

	if walkErr != nil {
		return nil, walkErr
	}

	return named, closeErr
}

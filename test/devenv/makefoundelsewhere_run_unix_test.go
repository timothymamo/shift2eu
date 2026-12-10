//go:build unix

// Pins that the Makefile works however make finds it, not only from the repository root: make -C <another
// directory> -f <the clone's>/Makefile reads the clone's mk/ files too (issue #918). A template core that a
// product includes is run this way, from a checkout that is not the working directory.

package devenv_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// helpTargetsEverySourceFileDocuments are one documented target of each file make reads for the clone's
// Makefile: lint-core (the Makefile itself), test (the go pack, mk/lang.mk), site (shift2eu's product targets,
// mk/shift2eu.mk) and gate-check (the repository's visibility variant, mk/gate-check.mk). help lists a target
// with a `##` comment whatever file it lives in, so a file make could not read shows as its target's absence.
var helpTargetsEverySourceFileDocuments = []string{"lint-core", "test", "site", "gate-check"}

// TestMakefileWorksHoweverMakeFindsIt runs `make -C <another directory> -f <the clone's>/Makefile help`: make
// reads the Makefile from one checkout while its working directory is another, which is what an include of a
// relative mk/ path cannot survive. The run must succeed, and help must list a documented target of every file
// the Makefile reads, so no included file drops out of the run in silence.
func TestMakefileWorksHoweverMakeFindsIt(t *testing.T) {
	t.Parallel()

	clone := writeClone(t, filepath.Join(t.TempDir(), "clone"))
	elsewhere := t.TempDir()

	cmd := exec.CommandContext(t.Context(), makeProgram(t), "-C", elsewhere, "-f", filepath.Join(clone, "Makefile"), "help")
	cmd.Env = envList(map[string]string{
		// The machine's own tools, as a target's shell needs awk, sed and the like; nothing of the test's
		// environment reaches make, so no GOTOOLCHAIN, MAKEFLAGS or BRANCH of the run changes what it reads.
		"PATH":   "/usr/local/bin:/usr/bin:/bin",
		"HOME":   t.TempDir(),
		"TMPDIR": t.TempDir(),
	})

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make -C %s -f %s/Makefile help: %v\n%s\nwant it to succeed: make must read the mk/ files beside the Makefile it was given, not beside the directory it runs in (issue #918)",
			elsewhere, clone, err, out)
	}

	for _, target := range helpTargetsEverySourceFileDocuments {
		if !strings.Contains(string(out), target) {
			t.Errorf("help run from another directory lists no %s target, want one target from each file the Makefile reads:\n%s", target, out)
		}
	}
}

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

// checkStepsToDryRun are the steps make check runs, as the loop of its recipe names them.
var checkStepsToDryRun = []string{"lint-core", "lint", "test", "vuln", "check-extra"}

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

// TestMakeCheckSendsEveryStepToTheMakefileItWasGiven dry-runs make check the same way: `make -C <another
// directory> -f <the clone's>/Makefile -n check`. make check runs each of its steps as a sub-make of its own, and
// a sub-make started with no -f looks for a Makefile in its working directory, which here is the other directory
// and not the clone the parent read, so the whole of make check would find no step to run. Every line the dry run
// prints that starts a make must therefore carry -f with the clone's Makefile, and the run must print every step
// it composes. Under -n make prints each recipe instead of running it; a recipe line holding $(MAKE) is run
// anyway, but with -n in MAKEFLAGS the sub-make prints its own recipes in turn, so no step's recipe runs and the
// run needs no tool of a step.
func TestMakeCheckSendsEveryStepToTheMakefileItWasGiven(t *testing.T) {
	t.Parallel()

	program := makeProgram(t)
	clone := writeClone(t, filepath.Join(t.TempDir(), "clone"))
	makefile := filepath.Join(clone, "Makefile")
	elsewhere := t.TempDir()

	cmd := exec.CommandContext(t.Context(), program, "-C", elsewhere, "-f", makefile, "-n", "check")
	cmd.Env = envList(map[string]string{
		// As TestMakefileWorksHoweverMakeFindsIt: the machine's own tools and nothing of the test's environment,
		// so no GOTOOLCHAIN, MAKEFLAGS or BRANCH of the run changes what make reads.
		"PATH":   "/usr/local/bin:/usr/bin:/bin",
		"HOME":   t.TempDir(),
		"TMPDIR": t.TempDir(),
	})

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make -C %s -f %s -n check: %v\n%s\nwant it to succeed: every step's sub-make must read the Makefile the parent make was given, not look for one in the directory make runs in (issue #918)",
			elsewhere, makefile, err, out)
	}

	for _, step := range checkStepsToDryRun {
		if !strings.Contains(string(out), "check: make "+step+"\n") {
			t.Errorf("make check's dry run printed no `check: make %s` line, want it to run each of %s: a step missing here is one make check never runs:\n%s",
				step, checkStepsToDryRun, out)
		}
	}

	// Every printed line that starts a make: make check's recipe runs its steps that way, and $(MAKE) prints under
	// the name this test started make with.
	var subMakes []string

	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); startsAMake(line, filepath.Base(program)) {
			subMakes = append(subMakes, line)
		}
	}

	if len(subMakes) == 0 {
		t.Fatalf("make check's dry run printed no line starting a make, so this test would pin no sub-make:\n%s", out)
	}

	want := "-f " + shQuote(makefile)

	for _, line := range subMakes {
		if !strings.Contains(line, want) {
			t.Errorf("make check's dry run printed the sub-make line %q, want it to carry %s: a sub-make given no -f looks for a Makefile in its working directory, which is %s here, not the clone the parent make read (issue #918)",
				line, want, elsewhere)
		}
	}
}

// startsAMake reports whether line starts a make under the name program: the last path element of its first word
// is program. A recipe line that merely names a make in the middle counts not.
func startsAMake(line, program string) bool {
	first, _, _ := strings.Cut(line, " ")

	return filepath.Base(first) == program
}

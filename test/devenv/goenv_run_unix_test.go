//go:build unix

// Pins that every go command make runs reads no go env file of its own (issue #977): GOENV names the file the go
// command reads its configuration from at every start, so a role that writes a file holding `GOFLAGS=-toolexec=...`
// and points GOENV at it would hand that hook to every go command of every other role - and every role runs go as
// the same user. mk/lang.mk therefore exports GOENV=off as an override, beside the GOTOOLCHAIN it pins: whatever the
// caller's environment or the command line says, every recipe, every sub-make and the go commands ci/sitebuild runs
// see a go command that reads no env file at all.
//
// The run uses a makefile of its own that includes the go pack, so it pins the export and nothing else of the pack: a
// recipe prints what its shell was given, a stand-in go prints what it was started with, and a sub-make prints the
// same again: the pack's export reaches the sub-make through the environment, and the command-line value of the third
// case through MAKEFLAGS. The clone has no go.mod, so the pack pins no toolchain and nothing is fetched.

package devenv_test

import (
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// goEnvProbeMakefile is the test's own makefile: the go pack's export rules alone, and three recipes that print what
// the shell they run in was given for GOENV. The first is an ordinary recipe, the second the go command's own view
// (the stand-in go on PATH prints what this test hands it), and the third a sub-make's, which make starts with the
// variables it exported passed on.
const goEnvProbeMakefile = `include mk/lang.mk

.PHONY: print-goenv print-goenv-sub

print-goenv:
	@printf 'recipe=%s\n' "$$GOENV"
	@go env GOENV
	@$(MAKE) --no-print-directory -f goenv-probe.mk print-goenv-sub

print-goenv-sub:
	@printf 'submake=%s\n' "$$GOENV"
`

// goEnvProbeFile is the name of goEnvProbeMakefile in the clone the run reads.
const goEnvProbeFile = "goenv-probe.mk"

// goEnvProbeGoEnvOff is what the three recipes print when the go command reads no env file: the go pack's off value.
const goEnvProbeGoEnvOff = "recipe=off\ngo=off\nsubmake=off\n"

// TestMakeRecipesAndSubMakesSeeGoEnvOff runs the probe makefile with the caller's environment alone, with a GOENV
// naming a file of the caller's, and with that GOENV on the command line. Every one of them must leave the go
// command reading no env file: the pack's export is the override that keeps a role's own GOENV from reaching the go
// commands another role runs, and a command-line value would otherwise be handed to every sub-make through
// MAKEFLAGS.
func TestMakeRecipesAndSubMakesSeeGoEnvOff(t *testing.T) {
	t.Parallel()

	// The file a caller points GOENV at: a role's own go env file, holding no line this test cares about. It is in a
	// temporary directory of the test's, so a run that did read it would change nothing of the machine's.
	goEnvFile := filepath.Join(t.TempDir(), "go.env")
	writeFileMode(t, goEnvFile, []byte("# a go env file a role wrote, which a role's go command must not read\n"), 0o600)

	clone := writeClone(t, filepath.Join(t.TempDir(), "clone"))
	writeFileMode(t, filepath.Join(clone, goEnvProbeFile), []byte(goEnvProbeMakefile), 0o600)

	// The stand-in go the probe recipe runs: it prints the GOENV it was started with, so the test reads what a go
	// command a recipe runs sees, and never the output of a real go command.
	binDir := filepath.Join(t.TempDir(), "bin")
	writeFileMode(t, filepath.Join(binDir, "go"), []byte("#!/bin/sh\nprintf 'go=%s\\n' \"$GOENV\"\n"), 0o700)

	goEnvProbeArgs := []string{"-f", goEnvProbeFile, "print-goenv"}

	cases := []struct {
		name string
		// env is the caller's environment beside the pack's, nil for none.
		env map[string]string
		// args are the command line's own words after the makefile, which carry a GOENV on the command line in the
		// last case.
		args []string
	}{
		{
			name: "the caller's environment names no GOENV",
			args: goEnvProbeArgs,
		},
		{
			name: "the caller's environment points GOENV at a file",
			env:  map[string]string{"GOENV": goEnvFile},
			args: goEnvProbeArgs,
		},
		{
			name: "the command line points GOENV at a file",
			args: append(append([]string{}, goEnvProbeArgs...), "GOENV="+goEnvFile),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			env := makeEnv(t, tc.env)
			// The stand-in go first on PATH: no case runs a real go command, so nothing is built and nothing is
			// fetched, and the machine's own tools stay behind it for the pack's awk and the recipe's printf.
			env["PATH"] = binDir + ":" + env["PATH"]

			stdout, stderr, err := runMakeIn(t, clone, tc.args, env)
			if err != nil {
				t.Fatalf("make -f %s print-goenv in %s: %v\nstdout:\n%s\nstderr:\n%s", goEnvProbeFile, clone, err, stdout, stderr)
			}

			if diff := cmp.Diff(goEnvProbeGoEnvOff, stdout); diff != "" {
				t.Errorf("the recipe, the go command it runs and its sub-make print what they were given for GOENV (-want +got):\n%s\nwant every one of them to see off: mk/lang.mk must export GOENV=off as an override, so that a GOENV naming a file of the caller's - in the environment or on the command line - reaches no go command make runs, since every role runs go as the same user and that file can hold a -toolexec or an -exec hook (issue #977)\nstderr:\n%s",
					diff, stderr)
			}
		})
	}
}

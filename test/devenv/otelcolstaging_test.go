// Pins the staged write both writers make and its cleanup (PR #768, PRD #646 M3, fix round F3): the live
// configuration and the setting are installed into a file of a unique name beside them (`mktemp <path>.XXXXXX`), moved
// into place only once the Collector's own binary accepted it, and that staged file is removed on every failure path
// - an install that fails, a move that fails, a configuration the Collector refuses - and when the run is interrupted
// between the install and the move. A staged file left behind is a root-owned file nobody moves, and the next run's
// mktemp fills the folder with one more.
package devenv_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestOtelcolWritersLeaveNoStagedFileOnAFailurePath pins the cleanup of both writers' failure paths (PR #768, PRD
// #646 M3, fix round F3): whatever step fails, the run exits 1 and the folder the live configuration and the setting
// live in holds exactly the files it held before - the setting, the configuration, the key file, and another writer's
// planted `<path>.new` files byte for byte - and no `<path>.XXXXXX` the run staged.
func TestOtelcolWritersLeaveNoStagedFileOnAFailurePath(t *testing.T) {
	t.Parallel()

	failures := []struct {
		name string
		// env is what the case sets, given the run's setting file and live configuration.
		env func(setting, config string) map[string]string
		why string
	}{
		{
			name: "the install into the staged file fails",
			env: func(_, config string) map[string]string {
				return map[string]string{telemetrySudoInstallFailEnv: config}
			},
			why: "mktemp creates the staged file before the install writes into it, so an install that fails leaves an empty file of a unique name beside the live configuration that only this run knows",
		},
		{
			name: "the move into place fails",
			env: func(_, config string) map[string]string {
				return map[string]string{telemetrySudoWriteFailEnv: config}
			},
			why: "a validated file the move cannot put in place is nobody's configuration, and the next run's mktemp may pick the same folder for one more",
		},
		{
			name: "the Collector refuses the configuration",
			env: func(_, _ string) map[string]string {
				return map[string]string{telemetryValidateFailEnv: "1"}
			},
			why: "a refused configuration leaves the previous live one running, and the staged file that was refused is a root-owned file beside it",
		},
	}

	for _, w := range otelcolWriterCases() {
		for _, failure := range failures {
			t.Run(w.where+"/"+failure.name, func(t *testing.T) {
				t.Parallel()

				h := w.build(t)
				setting, config, _ := h.paths()

				for name, value := range failure.env(setting, config) {
					h.setEnv(name, value)
				}

				planted := plantStagedSiblings(t, setting, config)

				stdout, stderr, err := runOtelcolWriter(t, h, w.args...)

				if got := exitStatus(t, err); got != 1 {
					t.Errorf("%s exited %d on a failure path, want 1: %s (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
						w.where, got, failure.why, stdout, stderr)
				}

				for _, file := range planted {
					if got := fileContent(t, file.path); got != file.content {
						t.Errorf("%s left %q at %s, want another writer's planted content byte for byte: %s (PR #768, PRD #646 M3, fix round F3)\nwas:\n%s\nis now:\n%s",
							w.where, got, file.path, failure.why, file.content, got)
					}
				}

				if left := otelcolStagedSiblings(t, setting, config); len(left) > 0 {
					t.Errorf("%s left the staged file(s) %s beside the live configuration and the setting: %s. The run's own staged file has to be removed on every failure path, or the folder fills with root-owned files no run moves (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
						w.where, left, failure.why, stdout, stderr)
				}
			})
		}
	}
}

// TestOtelcolWritersRemoveTheStagedFileWhenTheyAreInterrupted pins the trap (PR #768, PRD #646 M3, fix round F3): a run
// interrupted between the install into its staged file and the move into place - the maintainer's Ctrl-C, a closed
// terminal, a systemd stop of the unit that runs it - leaves no file beside the live configuration. The scripts keep
// the staged path in a variable and their EXIT/INT/TERM trap removes it through sudo, as they remove the temporary
// directory they render into.
//
// The fake sudo holds the install into the staged file until the test writes the marker file it named (and the run's
// own environment names in telemetrySudoInstallHoldEnv): the test signals the run once it has seen the install in the
// fakes' log, then writes the marker, so the shell finishes the held child, runs its trap, and the test reads what is
// left. The window the signal lands in is therefore the test's own and never a sleep long enough for a slow machine
// to miss; the held child's upper bound only keeps a test that never writes the marker from hanging the package. The
// test signals the one process it started, never a group and never a process it found by name (CLAUDE.md rule 10), so
// no other run on the machine is touched.
func TestOtelcolWritersRemoveTheStagedFileWhenTheyAreInterrupted(t *testing.T) {
	t.Parallel()

	for _, w := range otelcolWriterCases() {
		t.Run(w.where, func(t *testing.T) {
			t.Parallel()

			h := w.build(t)
			setting, config, _ := h.paths()

			planted := plantStagedSiblings(t, setting, config)

			hold := filepath.Join(h.fakeBin(), "install-held")

			h.setEnv(telemetrySudoInstallBlockEnv, config)
			h.setEnv(telemetrySudoInstallHoldEnv, hold)

			// The held install waits for the marker, and the test may end before it writes one: this releases it, so a
			// failing case leaves no run behind for the package to wait on.
			t.Cleanup(func() { _ = os.WriteFile(hold, nil, 0o600) })

			cmd := h.command(t, w.args...)

			var stdout, stderr bytes.Buffer

			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			if err := cmd.Start(); err != nil {
				t.Fatalf("start %s: %v (PR #768, PRD #646 M3, fix round F3)", w.where, err)
			}

			waitForOtelcolWriterInstall(t, h, config)

			if err := cmd.Process.Signal(os.Interrupt); err != nil {
				t.Fatalf("interrupt the run of %s this test started (pid %d): %v (PR #768, PRD #646 M3, fix round F3)",
					w.where, cmd.Process.Pid, err)
			}

			// The signal is pending in the shell: it runs the trap once the install it waits for finishes, and the install
			// waits for this marker. So the trap runs with the staged file in place and the move not done, whatever the
			// machine's speed.
			writeFileMode(t, hold, nil, 0o600)

			// The shell finishes the install the fake sudo held before it runs its trap; the run's exit status is not what
			// this test pins.
			_ = cmd.Wait()

			if !otelcolWriterRemovedStaged(h.calls(t), config) {
				t.Errorf("%s left no `sudo rm -f <staged>` call in the fakes' log when it was interrupted: the staged file has to be removed by the run's own trap, not by whichever run comes next (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s\nrecorded calls: %v",
					w.where, stdout.String(), stderr.String(), h.calls(t))
			}

			for _, file := range planted {
				if got := fileContent(t, file.path); got != file.content {
					t.Errorf("%s left %q at %s, want another writer's planted content byte for byte: an interrupted run removes its own staged file and nobody else's (PR #768, PRD #646 M3, fix round F3)\nwas:\n%s\nis now:\n%s",
						w.where, got, file.path, file.content, got)
				}
			}

			if left := otelcolStagedSiblings(t, setting, config); len(left) > 0 {
				t.Errorf("%s left the staged file(s) %s beside the live configuration and the setting when it was interrupted: the path it staged is a variable, and its EXIT/INT/TERM trap removes that file through sudo (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
					w.where, left, stdout.String(), stderr.String())
			}
		})
	}
}

// plantedFile is one of another writer's staged files: its path and the content it has to keep.
type plantedFile struct {
	path    string
	content string
}

// plantStagedSiblings writes another writer's files at the fixed `<path>.new` names beside the setting and the live
// configuration, which no run may install, move or remove, and returns them with their content.
func plantStagedSiblings(t *testing.T, setting, config string) []plantedFile {
	t.Helper()

	planted := []plantedFile{
		{path: config + ".new", content: otelcolStagedPlant + "config\n"},
		{path: setting + ".new", content: otelcolStagedPlant + "setting\n"},
	}

	for _, file := range planted {
		writeFileMode(t, file.path, []byte(file.content), 0o644)
	}

	return planted
}

// otelcolStagedSiblings returns the files a staged write leaves beside the live configuration and the setting when it
// does not remove them: every entry whose name starts with `<file>.` that is neither the file itself nor another
// writer's planted `<file>.new`.
func otelcolStagedSiblings(t *testing.T, setting, config string) []string {
	t.Helper()

	var left []string

	for _, path := range []string{config, setting} {
		dir, base := filepath.Dir(path), filepath.Base(path)

		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v (PR #768, PRD #646 M3, fix round F3)", dir, err)
		}

		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, base+".") || name == base+".new" {
				continue
			}

			left = append(left, filepath.Join(dir, name))
		}
	}

	slices.Sort(left)

	return left
}

// waitForOtelcolWriterInstall waits until the run under test has asked its fake sudo to install into a file beside
// config - the staged write the case holds - and fails the test when the run gets no further than that install in
// fifteen seconds. It reads the fakes' log, which the fake writes before it sleeps, so the signal the caller sends
// next lands while the staged file exists and the move has not happened.
func waitForOtelcolWriterInstall(t *testing.T, w otelcolWriter, config string) {
	t.Helper()

	deadline := time.Now().Add(15 * time.Second)

	for {
		if slices.ContainsFunc(w.calls(t), func(call telemetryRecordedCall) bool {
			return call.tool == "sudo" && slices.Contains(call.args, "install") &&
				slices.ContainsFunc(call.args, func(arg string) bool { return strings.HasPrefix(arg, config+".") })
		}) {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("no `sudo install ... <staged>` call naming a file beside %s reached the fakes in fifteen seconds, so the run never staged its write and this test cannot interrupt it where it means to (PR #768, PRD #646 M3, fix round F3)\nrecorded calls: %v",
				config, w.calls(t))
		}

		time.Sleep(20 * time.Millisecond)
	}
}

// otelcolWriterRemovedStaged reports whether a recorded call removes a file beside config: `rm -f <path>.XXXXXX`
// through sudo, which is the trap's cleanup of the staged file.
func otelcolWriterRemovedStaged(calls []telemetryRecordedCall, config string) bool {
	return slices.ContainsFunc(calls, func(call telemetryRecordedCall) bool {
		if call.tool != "sudo" || !slices.Contains(call.args, "rm") {
			return false
		}

		return slices.ContainsFunc(call.args, func(arg string) bool { return strings.HasPrefix(arg, config+".") })
	})
}

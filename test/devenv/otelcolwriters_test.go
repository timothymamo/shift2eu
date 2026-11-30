// Pins the file discipline the two writers of the Collector's live configuration and the machine-metrics setting
// share (PR #768, PRD #646 M3, fix round F3): dev/machine-metrics.sh and dev/telemetry-switch.sh take one advisory
// lock around read-setting -> render -> validate -> install -> restart, and each root-owned write is staged under a
// unique name beside its destination, which the run removes on every failure path and when it is interrupted.
//
// The two scripts keep their own sandboxes (test/devenv/machinemetrics_test.go and
// test/devenv/telemetryswitch_test.go); the tests in this file and in otelcollock_test.go and
// otelcolstaging_test.go read both through otelcolWriter, so one table covers the pair. An overlapping run is what
// the tests make it: the lock held with syscall.Flock, or a process the test starts and then interrupts itself.
package devenv_test

import (
	"os/exec"
	"strings"
	"testing"
)

// The lock of the Collector's live configuration and the machine-metrics setting (PR #768, PRD #646 M3, fix round
// F3): util-linux's flock(1) on one root-owned file, whose path and wait the tests move with these two variables.
const (
	otelcolLockEnv     = "SHIFT2EU_OTELCOL_LOCK"
	otelcolLockWaitEnv = "SHIFT2EU_OTELCOL_LOCK_WAIT"

	// otelcolLockBusy is what a run that cannot take the lock says about it, beside the lock's path: another run
	// holds the file, so this one changes nothing.
	otelcolLockBusy = "another run holds"

	// otelcolLockUnchanged is the promise the refusal makes: the setting, the live configuration and the services
	// are what they were, so the maintainer can run the command again once the other run is done.
	otelcolLockUnchanged = "nothing was changed"

	// otelcolLockWaitRefusal is the part of the line a SHIFT2EU_OTELCOL_LOCK_WAIT that is no whole number of seconds
	// is refused with: the value cannot make any run wait, and refusing it is exit 2, as the wait for the
	// Collector's restart is.
	otelcolLockWaitRefusal = "whole number"

	// otelcolStagedPlant is what the tests plant at `<live config>.new` and `<setting>.new`: files of the fixed name
	// two overlapping runs would share if the staging used it.
	otelcolStagedPlant = "# another writer's staged file\n"
)

// otelcolWriter is one of the two scripts that write the Collector's live configuration and the machine-metrics
// setting, as the tests run it in its sandbox: where its three files are, how to build the run, what its fakes
// recorded, and how to add one variable to its environment.
type otelcolWriter interface {
	// paths are the setting file, the live configuration and the lock the run finds, all under its sandbox.
	paths() (setting, config, lock string)
	// command builds the run with args, not started.
	command(t *testing.T, args ...string) *exec.Cmd
	// fakeBin is the sandbox's fake bin directory, first on the run's PATH: where its sudo, systemctl and (on a host
	// without one) flock stand, and where a test plants a fake of its own.
	fakeBin() string
	// calls is what the sandbox's fakes recorded, in the order they ran.
	calls(t *testing.T) []telemetryRecordedCall
	// setEnv adds a variable to the run's environment.
	setEnv(name, value string)
}

// otelcolWriterCase is one writer as a table row: the script it is, the argument its run takes, the configuration
// its run installs (off removes the hostmetrics receiver from the metrics pipeline, on keeps the template), the phrase
// its success line starts with, and a fresh sandbox with the key file there and the machine metrics on - the state a
// maintainer's run finds in the VM.
type otelcolWriterCase struct {
	where string
	args  []string
	// hostmetrics says whether the run's configuration keeps the machine metrics.
	hostmetrics bool
	// success is what the run's one success line starts with, so a failed run is told from an applied one.
	success string
	build   func(t *testing.T) otelcolWriter
}

// otelcolWriterCases returns the two writers, each with its own sandbox.
func otelcolWriterCases() []otelcolWriterCase {
	return []otelcolWriterCase{
		{
			where:   machineMetricsScriptPath,
			args:    []string{"off"},
			success: machineMetricsStatusOff + " - ",
			build: func(t *testing.T) otelcolWriter {
				t.Helper()

				h := newMachineMetricsHarness(t)
				h.writeSetting(t, "on\n")
				h.writeKeyFile(t)

				return h
			},
		},
		{
			where:       otelcolSwitchRepoPath,
			hostmetrics: true,
			success:     "telemetry-switch: on - ",
			build: func(t *testing.T) otelcolWriter {
				t.Helper()

				h := newTelemetrySwitchHarness(t)
				writeFileMode(t, h.machineMetricsSetting, []byte("on\n"), 0o644)
				writeFileMode(t, h.keyFile, []byte(telemetryKeyFileMarker+"\n"), 0o640)

				return h
			},
		},
	}
}

// runOtelcolWriter runs one writer and returns what it printed, as the sandboxes' own run does.
func runOtelcolWriter(t *testing.T, w otelcolWriter, args ...string) (string, string, error) {
	t.Helper()

	cmd := w.command(t, args...)

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	return stdout.String(), stderr.String(), err
}

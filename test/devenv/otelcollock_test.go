// Pins the advisory lock the writers of the Collector's live configuration share (PR #768, PRD #646 M3, fix round
// F3): an overlapping `make deck-restart` (dev/telemetry-switch.sh), `make vm-machine-metrics`
// (dev/machine-metrics.sh) and the provisioning's live-config block must not interleave, or the last writer wins and
// a setting of `off` meets a live configuration that still sends the machine metrics. One root-owned lock file, which
// the VM user opens read-only for util-linux's flock(1), serialises them: a run that cannot take it within
// SHIFT2EU_OTELCOL_LOCK_WAIT seconds (default 30, a whole number, else exit 2) exits 1 with one line naming the lock
// and saying that nothing was changed - no setting, no configuration, no systemctl call. A flock(1) that fails itself
// (any status but the wait running out) gets its own line saying so, since no other run is what kept the run from
// writing (fix round F4). A machine provisioned before the lock file existed still works: the run warns that the file
// is not there and goes on without the lock.
package devenv_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestOtelcolWritersRefuseWhileAnotherRunHoldsTheLock pins the lock from the outside (PR #768, PRD #646 M3, fix round
// F3): the test holds the lock, as an overlapping run does, and each writer has to refuse. The run exits 1, prints
// exactly one line naming the lock, saying that another run holds it and that nothing was changed, leaves the setting
// and the live configuration byte for byte as they were, and asks systemd for nothing - not even the stop a failed
// telemetry switch runs on its other failure paths, which would take the telemetry of the run that does hold the lock
// with it. The same writer with the lock free runs as it always did.
func TestOtelcolWritersRefuseWhileAnotherRunHoldsTheLock(t *testing.T) {
	t.Parallel()

	for _, w := range otelcolWriterCases() {
		t.Run(w.where, func(t *testing.T) {
			t.Parallel()

			t.Run("another run holds the lock", func(t *testing.T) {
				t.Parallel()

				// The lock has to be a real one between this process and the run: the test holds it with flock(2) and the
				// run has to meet it with flock(1), which only a host that has the program can do (PR #768, PRD #646 M3,
				// fix round F4). The free-lock case below runs everywhere.
				requireFlock(t)

				h := w.build(t)
				setting, config, lock := h.paths()

				if !holdOtelcolLock(t, lock) {
					t.Skipf("this platform has no flock(2): the test cannot hold the lock %s as an overlapping run of a writer does (PR #768, PRD #646 M3, fix round F3)", lock)
				}

				h.setEnv(otelcolLockWaitEnv, "1")

				beforeSetting, beforeConfig := fileContent(t, setting), fileContent(t, config)

				stdout, stderr, err := runOtelcolWriter(t, h, w.args...)

				if got := exitStatus(t, err); got != 1 {
					t.Errorf("%s exited %d with another run holding %s, want 1: a run that cannot take the lock changes nothing and says so, instead of writing over the run that holds it (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
						w.where, got, lock, stdout, stderr)
				}

				for _, want := range []struct{ fragment, why string }{
					{fragment: lock, why: "the lock another run holds, so the maintainer knows which file to wait for"},
					{fragment: otelcolLockBusy, why: "that another run holds it, which is why this one did nothing"},
					{fragment: otelcolLockUnchanged, why: "that the refusal changed nothing, so the setting, the configuration and the services are what they were"},
				} {
					if !strings.Contains(stderr, want.fragment) {
						t.Errorf("%s's stderr does not say %q (%s): the refusal is one line, and the maintainer reads there which lock kept the run from writing (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
							w.where, want.fragment, want.why, stdout, stderr)
					}
				}

				if lines := nonEmptyLines(stderr); lines != 1 {
					t.Errorf("%s printed %d non-empty line(s) on stderr with another run holding %s, want exactly one: the refusal is one line, and further lines bury what the maintainer has to read (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
						w.where, lines, lock, stdout, stderr)
				}

				if got := fileContent(t, setting); got != beforeSetting {
					t.Errorf("%s changed the setting file to %q although another run holds %s: the run that holds the lock is the one whose setting has to reach the file, and a second writer moving its own in interleaves with it (PR #768, PRD #646 M3, fix round F3)",
						w.where, got, lock)
				}

				if got := fileContent(t, config); got != beforeConfig {
					t.Errorf("%s rewrote the live configuration although another run holds %s: the lock is what keeps a run's render, validate and install one step, and a run that writes beside it is the last-writer-wins the lock exists to stop (PR #768, PRD #646 M3, fix round F3)\nwas:\n%s\nis now:\n%s",
						w.where, lock, beforeConfig, got)
				}

				for _, call := range otelcolSystemctlCalls(h.calls(t)) {
					t.Errorf("%s ran `systemctl %v` although another run holds %s: even the stop a failed telemetry switch runs belongs to the run that holds the lock, which may be restarting the Collector this run would stop (PR #768, PRD #646 M3, fix round F3)\nrecorded calls: %v",
						w.where, call.args, lock, h.calls(t))
				}

				if strings.Contains(stdout+stderr, w.success) {
					t.Errorf("%s printed the line %q although it applied nothing: that line reports the setting as applied (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
						w.where, w.success, stdout, stderr)
				}
			})

			t.Run("the lock is free", func(t *testing.T) {
				t.Parallel()

				h := w.build(t)
				_, config, _ := h.paths()

				stdout, stderr, err := runOtelcolWriter(t, h, w.args...)
				if err != nil {
					t.Fatalf("%s exited non-zero with the lock file in place and nobody holding it: %v. A run that finds the lock free takes it and does what it always did (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
						w.where, err, stdout, stderr)
				}

				live := machineMetricsLiveConfig(t, config, "the lock was free, so the run installed its render")

				if diff := cmp.Diff(machineMetricsRenderedConfig(t, readRepoFile(t, otelcolConfigPath), w.hostmetrics), live); diff != "" {
					t.Errorf("%s's live configuration with the lock free (-want +got):\n%s\nThe lock adds a wait and a refusal, not a different configuration (PR #768, PRD #646 M3, fix round F3)",
						w.where, diff)
				}
			})
		})
	}
}

// TestOtelcolWritersNameFlocksOwnFailure pins the other way a run cannot take the lock (PR #768, PRD #646 M3, fix
// round F4): flock(1) exits 1 when its wait ran out, which is another run's lock and today's refusal; any other status
// is the program failing itself - not installed at all (the shell reports 127), a bad argument, no lock on the
// descriptor - and no overlapping run. A run that reads that as "another run holds" sends the maintainer to wait for
// a run that is not there, so those statuses get their own line: one line naming the lock and flock's own failure with
// the status it exited, and the promise that nothing was changed. Either way the run writes nothing and asks systemd
// for nothing.
//
// The sandbox's fake flock(1) stands in for the program with the status each case pins, so the cases run the same on
// every host: on the VM's Linux, where the real program is there, the fake is what the sandbox's PATH chooses.
func TestOtelcolWritersNameFlocksOwnFailure(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status int
		// busy is the case of the wait running out, whose line stays the refusal it always was.
		busy bool
		why  string
	}{
		{
			status: 1,
			busy:   true,
			why:    "flock(1) exits 1 when its wait ran out: another run holds the lock, and the refusal says so",
		},
		{
			status: 2,
			why:    "flock(1) exits 2 when it fails itself - an argument it cannot use, a descriptor it holds no lock on - and no other run is what kept this one from writing",
		},
		{
			status: 127,
			why:    "a shell reports a flock that is not there as 127, which is no overlapping run either, and a run that says one is sends the maintainer to wait for nothing",
		},
	}

	for _, w := range otelcolWriterCases() {
		for _, tc := range cases {
			t.Run(w.where+"/flock exits "+strconv.Itoa(tc.status), func(t *testing.T) {
				t.Parallel()

				h := w.build(t)
				setting, config, lock := h.paths()

				// The fake the harness installs on a host without flock(1) exits 0; this one exits what the case pins.
				writeOtelcolFakeFlock(t, h.fakeBin(), tc.status)

				beforeSetting, beforeConfig := fileContent(t, setting), fileContent(t, config)

				stdout, stderr, err := runOtelcolWriter(t, h, w.args...)

				if got := exitStatus(t, err); got != 1 {
					t.Errorf("%s exited %d although flock(1) failed with exit %d, want 1: %s, so the run has to refuse and change nothing (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
						w.where, got, tc.status, tc.why, stdout, stderr)
				}

				if lines := nonEmptyLines(stderr); lines != 1 {
					t.Errorf("%s printed %d non-empty line(s) on stderr although flock(1) failed with exit %d, want exactly one: the refusal is one line naming the lock, and further lines bury what the maintainer has to read (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
						w.where, lines, tc.status, stdout, stderr)
				}

				wants := []struct{ fragment, why string }{
					{fragment: lock, why: "the lock the run could not take, so the maintainer knows which file the lock is on"},
					{fragment: otelcolLockUnchanged, why: "that the refusal changed nothing, so the setting, the configuration and the services are what they were"},
				}

				if tc.busy {
					wants = append(wants, struct{ fragment, why string }{fragment: otelcolLockBusy, why: "that the wait ran out on another run's lock, which is the one case flock's exit 1 means"})
				} else {
					wants = append(wants, struct{ fragment, why string }{fragment: otelcolLockFlockFailure + strconv.Itoa(tc.status) + ")", why: "flock's own failure and the status it exited, which is what the maintainer has to read to fix the run instead of waiting for another one"})
				}

				for _, want := range wants {
					if !strings.Contains(stderr, want.fragment) {
						t.Errorf("%s's stderr does not say %q with flock(1) failing with exit %d (%s): the refusal is one line, and it has to say what kept the run from writing (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
							w.where, want.fragment, tc.status, want.why, stdout, stderr)
					}
				}

				if tc.busy {
					if strings.Contains(stderr, otelcolLockFlockFailure) {
						t.Errorf("%s's stderr names flock's own failure although it exited 1, which is the wait running out: %q is the line another run's lock gets, and the two must not be told apart by guesswork (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
							w.where, otelcolLockFlockFailure, stdout, stderr)
					}
				} else if strings.Contains(stderr, otelcolLockBusy) {
					t.Errorf("%s's stderr says %q although flock(1) failed with exit %d and no other run is involved: %s (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
						w.where, otelcolLockBusy, tc.status, tc.why, stdout, stderr)
				}

				if got := fileContent(t, setting); got != beforeSetting {
					t.Errorf("%s changed the setting file to %q although flock(1) failed with exit %d: the lock is taken before anything is read, rendered or written (PR #768, PRD #646 M3, fix round F4)",
						w.where, got, tc.status)
				}

				if got := fileContent(t, config); got != beforeConfig {
					t.Errorf("%s rewrote the live configuration although flock(1) failed with exit %d (PR #768, PRD #646 M3, fix round F4)\nwas:\n%s\nis now:\n%s",
						w.where, tc.status, beforeConfig, got)
				}

				for _, call := range otelcolSystemctlCalls(h.calls(t)) {
					t.Errorf("%s ran `systemctl %v` although flock(1) failed with exit %d: the run stops at the lock, before it reads, writes or asks systemd for anything (PR #768, PRD #646 M3, fix round F4)\nrecorded calls: %v",
						w.where, call.args, tc.status, h.calls(t))
				}

				if strings.Contains(stdout+stderr, w.success) {
					t.Errorf("%s printed the line %q although it applied nothing: that line reports the setting as applied (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
						w.where, w.success, stdout, stderr)
				}
			})
		}
	}
}

// TestOtelcolWritersRefuseANonNumericLockWait pins the lock wait's check (PR #768, PRD #646 M3, fix round F3): like
// the wait for the Collector's restart, SHIFT2EU_OTELCOL_LOCK_WAIT is a whole number of seconds, and any other value -
// a unit, a fraction, a word, a negative number - is refused before anything is read, rendered, installed or asked of
// systemd: exit 2, and one line naming the variable and the value that is no whole number.
func TestOtelcolWritersRefuseANonNumericLockWait(t *testing.T) {
	t.Parallel()

	for _, w := range otelcolWriterCases() {
		t.Run(w.where, func(t *testing.T) {
			t.Parallel()

			for _, value := range []string{"3s", "two", "2.5", "-1", "1 2"} {
				t.Run(value, func(t *testing.T) {
					t.Parallel()

					h := w.build(t)
					setting, config, _ := h.paths()

					h.setEnv(otelcolLockWaitEnv, value)

					beforeSetting, beforeConfig := fileContent(t, setting), fileContent(t, config)

					stdout, stderr, err := runOtelcolWriter(t, h, w.args...)

					if got := exitStatus(t, err); got != 2 {
						t.Errorf("%s with %s=%q exited %d, want 2: the wait is a whole number of seconds, and a value that is none cannot make any run wait (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
							w.where, otelcolLockWaitEnv, value, got, stdout, stderr)
					}

					for _, want := range []string{otelcolLockWaitEnv, value, otelcolLockWaitRefusal} {
						if !strings.Contains(stdout+stderr, want) {
							t.Errorf("%s with %s=%q does not say %q: the maintainer has to read which variable holds what value that is no whole number of seconds (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
								w.where, otelcolLockWaitEnv, value, want, stdout, stderr)
						}
					}

					if got := fileContent(t, setting); got != beforeSetting {
						t.Errorf("%s with %s=%q changed the setting file to %q although it refused the lock wait: the refusal comes before anything is written (PR #768, PRD #646 M3, fix round F3)",
							w.where, otelcolLockWaitEnv, value, got)
					}

					if got := fileContent(t, config); got != beforeConfig {
						t.Errorf("%s with %s=%q rewrote the live configuration although it refused the lock wait: the refusal comes before anything is rendered or installed (PR #768, PRD #646 M3, fix round F3)\nwas:\n%s\nis now:\n%s",
							w.where, otelcolLockWaitEnv, value, beforeConfig, got)
					}

					for _, call := range otelcolSystemctlCalls(h.calls(t)) {
						t.Errorf("%s with %s=%q ran `systemctl %v` although it refused the lock wait: a wait the script cannot read changes nothing (PR #768, PRD #646 M3, fix round F3)\nrecorded calls: %v",
							w.where, otelcolLockWaitEnv, value, call.args, h.calls(t))
					}
				})
			}
		})
	}
}

// TestOtelcolWritersWarnButGoOnWhenTheLockFileIsMissing pins the way an old VM keeps working (PR #768, PRD #646 M3,
// fix round F3): the lock file is created by provisioning, so a VM provisioned before it has none. The writers then
// warn in one line naming the file, and go on without the lock - the setting applies and the live configuration is
// installed as it always was - instead of refusing every run until the maintainer re-provisions.
func TestOtelcolWritersWarnButGoOnWhenTheLockFileIsMissing(t *testing.T) {
	t.Parallel()

	for _, w := range otelcolWriterCases() {
		t.Run(w.where, func(t *testing.T) {
			t.Parallel()

			h := w.build(t)
			_, config, lock := h.paths()

			if err := os.Remove(lock); err != nil {
				t.Fatalf("remove the lock file %s: %v: the case pins a VM provisioned before the lock file existed (PR #768, PRD #646 M3, fix round F3)", lock, err)
			}

			stdout, stderr, err := runOtelcolWriter(t, h, w.args...)
			if err != nil {
				t.Fatalf("%s exited non-zero with no lock file at %s: %v. A VM provisioned before the lock file existed still works: the run warns and applies the setting without the lock (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
					w.where, lock, err, stdout, stderr)
			}

			if !strings.Contains(stderr, lock) {
				t.Errorf("%s's stderr holds no warning naming %s: the maintainer has to read that the run took no lock, and which file the next re-provision has to create (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
					w.where, lock, stdout, stderr)
			}

			if lines := nonEmptyLines(stderr); lines != 1 {
				t.Errorf("%s printed %d non-empty line(s) on stderr with no lock file, want exactly one warning: %s. Further lines are the failure of a run that did change something (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
					w.where, lines, "the warning names the missing lock and the run goes on", stdout, stderr)
			}

			live := machineMetricsLiveConfig(t, config, "the run warned about the missing lock and applied the setting anyway")

			if diff := cmp.Diff(machineMetricsRenderedConfig(t, readRepoFile(t, otelcolConfigPath), w.hostmetrics), live); diff != "" {
				t.Errorf("%s's live configuration with no lock file (-want +got):\n%s\nA missing lock file is a warning, not a refusal: the setting applies as it did before the lock existed (PR #768, PRD #646 M3, fix round F3)",
					w.where, diff)
			}
		})
	}
}

// TestMachineMetricsProvisioningCreatesAndTakesTheLock pins the provisioning's half of the lock (PR #768, PRD #646
// M3, fix round F3): a VM provisioned from dev/lima.yaml has the lock file root-owned and mode 0644 - root's, so no
// agent or VM user replaces what the lock is taken on, and readable, which is all flock(1) needs on a read-only
// descriptor - and the block that renders, installs and validates the live configuration takes it before it reads
// the setting, renders or writes anything. Both scripts have to name the same default, or a VM whose
// SHIFT2EU_OTELCOL_LOCK is unset - every VM's - would lock a file the other writer never touches, and the boot would
// write the live configuration while a make deck-restart does.
func TestMachineMetricsProvisioningCreatesAndTakesTheLock(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)

	lock := otelcolLockDefault(t, machineMetricsScriptPath)

	if other := otelcolLockDefault(t, otelcolSwitchRepoPath); other != lock {
		t.Fatalf("%s's default lock is %q and %s's is %q: the two writers, the provisioning and the switch of a boot all have to take the same lock, or two of them run at once on different files (PR #768, PRD #646 M3, fix round F3)",
			machineMetricsScriptPath, lock, otelcolSwitchRepoPath, other)
	}

	assertLimaInstalls(t, template, lock, "0644")

	lines := limaProvisionShellLines(t, template, provisionScript{})
	lockVariables := machineMetricsLockVariables(lines, lock)

	flockAt := slices.IndexFunc(lines, func(line string) bool {
		return machineMetricsTakesTheLock(line, lock, lockVariables)
	})
	if flockAt < 0 {
		t.Fatalf("%s's provisioning never takes the lock %s with flock: a boot and re-provision write the live configuration while a make vm-machine-metrics or a make deck-restart may be writing their own, and the slower one wins (PR #768, PRD #646 M3, fix round F3)\nprovisioning lines:\n%s",
			limaTemplateRepoPath, lock, strings.Join(lines, "\n"))
	}

	settingAt := slices.IndexFunc(lines, func(line string) bool {
		return strings.Contains(line, machineMetricsSettingPath) || strings.Contains(line, machineMetricsSettingEnv)
	})
	if settingAt < 0 {
		t.Fatalf("%s's provisioning never reads the machine-metrics setting (%s): a boot cannot honour the setting, so the lock it would take around the read pins nothing (PR #768, PRD #646 M3)",
			limaTemplateRepoPath, machineMetricsSettingPath)
	}

	renderAt := slices.IndexFunc(lines, func(line string) bool {
		return strings.Contains(line, "sed '") && strings.Contains(line, otelcolHostmetricsReceiver)
	})
	if renderAt < 0 {
		t.Fatalf("%s's provisioning renders no live configuration with sed and %s: the lock exists to keep that render, its install and the setting it is rendered for one step (PR #768, PRD #646 M3)",
			limaTemplateRepoPath, otelcolHostmetricsReceiver)
	}

	if flockAt > settingAt {
		t.Errorf("%s's provisioning takes the lock at line %d of its code, after it reads the setting at line %d: the setting, the render, the install and the move into place have to be one step under the lock, or an overlapping make vm-machine-metrics records a setting this boot never sees (PR #768, PRD #646 M3, fix round F3)\nline %d: %s\nline %d: %s",
			limaTemplateRepoPath, flockAt, settingAt, flockAt+1, lines[flockAt], settingAt+1, lines[settingAt])
	}

	if flockAt > renderAt {
		t.Errorf("%s's provisioning takes the lock at line %d of its code, after the render at line %d: a render the boot starts before it holds the lock is the render an overlapping run's setting has already changed, and the install that follows can undo it (PR #768, PRD #646 M3, fix round F3)\nline %d: %s\nline %d: %s",
			limaTemplateRepoPath, flockAt, renderAt, flockAt+1, lines[flockAt], renderAt+1, lines[renderAt])
	}
}

// otelcolLockDefault returns the default lock file one of the writers names, and fails the test when the script names
// none. A writer without a default takes no lock on the VM the environment leaves unset - every VM's - and the
// provisioning has to create the file it locks.
func otelcolLockDefault(t *testing.T, script string) string {
	t.Helper()

	marker := "${" + otelcolLockEnv + ":-"

	path, ok, err := otelcolLockDefaultIn(script)
	if err != nil {
		t.Fatalf("%s could not be read, so this test cannot tell which default lock it names: %v (PR #768, PRD #646 M3, fix round F3)",
			script, err)
	}

	if !ok {
		t.Fatalf("%s reads no %s (the lock the writers of the live configuration and the setting share): without one, an overlapping make deck-restart and make vm-machine-metrics end with the setting off and a live configuration that still sends the machine metrics, last writer wins (PR #768, PRD #646 M3, fix round F3)",
			script, marker+"...}")
	}

	if !strings.HasPrefix(path, "/") {
		t.Fatalf("%s's default lock %q is no absolute path: every run of the script has to lock the file the provisioning created, whatever directory it runs in (PR #768, PRD #646 M3, fix round F3)",
			script, path)
	}

	return path
}

// otelcolLockDefaultIn returns the default lock file a writer names - the path after `${SHIFT2EU_OTELCOL_LOCK:-` up to
// the closing brace - and whether the script names one at all, the case a test that only moves the path into its own
// sandbox leaves open. A script it cannot read is the error it returns, so a caller reports the file it could not read
// rather than a default the script never had (issue #771).
func otelcolLockDefaultIn(script string) (string, bool, error) {
	marker := "${" + otelcolLockEnv + ":-"

	body, err := os.ReadFile(filepath.Join(moduleRoot, script))
	if err != nil {
		return "", false, err
	}

	at := strings.Index(string(body), marker)
	if at < 0 {
		return "", false, nil
	}

	rest := string(body)[at+len(marker):]

	end := strings.Index(rest, "}")
	if end < 0 {
		return "", false, nil
	}

	return strings.TrimSpace(rest[:end]), true, nil
}

// otelcolSystemctlCalls returns the recorded calls of the system and user managers: what a writer asked systemd for.
func otelcolSystemctlCalls(calls []telemetryRecordedCall) []telemetryRecordedCall {
	return slices.DeleteFunc(slices.Clone(calls), func(call telemetryRecordedCall) bool { return call.tool != "systemctl" })
}

// machineMetricsLockVariables returns the variables of the provisioning lines that hold the lock file's path, so a
// flock line that names one of them is read as taking the lock.
func machineMetricsLockVariables(lines []string, lock string) map[string]struct{} {
	names := map[string]struct{}{}

	for _, line := range lines {
		match := machineMetricsAssignment.FindStringSubmatch(line)
		if match == nil || !strings.Contains(line, lock) {
			continue
		}

		names[match[2]] = struct{}{}
	}

	return names
}

// machineMetricsTakesTheLock reports whether one provisioning line takes the lock: a line running flock that names the
// lock file, directly or through the variable that holds its path.
func machineMetricsTakesTheLock(line, lock string, names map[string]struct{}) bool {
	if !strings.Contains(line, "flock") {
		return false
	}

	if strings.Contains(line, lock) {
		return true
	}

	for name := range names {
		for _, form := range []string{"$" + name, "${" + name} {
			at := strings.Index(line, form)
			if at < 0 {
				continue
			}

			// The name ends where a shell name cannot go on: `$lock` is no match for `$lock_wait`, and `${lock}` ends at
			// its own brace (PR #768, PRD #646 M3, issue #771).
			if rest := line[at+len(form):]; rest == "" || !machineMetricsShellNameChar(rest[0]) {
				return true
			}
		}
	}

	return false
}

// machineMetricsShellNameChar reports whether b goes on a shell variable's name, as `_` and a letter or a digit do.
func machineMetricsShellNameChar(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

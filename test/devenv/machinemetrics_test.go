// Pins the machine-metrics switch of PRD #646 milestone 3 (PR #768): the VM's machine metrics - the Collector's
// hostmetrics receiver and the VM user's go-build-cache-size.timer - can be turned off on their own, from the
// host clone, with `make vm-machine-metrics MACHINE_METRICS=off` (and on again with `on`), and the setting
// survives a reboot and a re-provision.
//
// The switch is one root-owned file in the VM, /usr/local/lib/shift2eu/telemetry/machine-metrics.sh, a copy of
// dev/machine-metrics.sh; the setting is /etc/shift2eu/machine-metrics (root:root, 0644, exactly `on` or `off`
// plus a newline; missing means on, the default); the Collector's configuration is rendered from the root-owned
// copy of dev/otelcol.yaml, which stays the one source of the file with hostmetrics in it. Off removes the
// hostmetrics receiver from the metrics pipeline and stops and disables the timer; on brings both back and the
// rest of the telemetry - the deck's spans, Claude Code's and pi's events and metrics, the per-run resource
// collector - is untouched. A configuration the Collector's own binary refuses leaves the previous state
// running and says so.
//
// The runs are sandboxed as the telemetry switch's are (test/devenv/telemetryswitch_test.go): a fake sudo, a
// fake systemctl and a fake Collector binary record what the script asks for and run no service of this machine,
// the setting file, the template and the live configuration live under a temporary tree, and no key is real
// (CLAUDE.md rule 3). The make target runs in the sandbox's clone with the sandbox's fake limactl, which records
// its argv and runs nothing in a VM.
package devenv_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// The machine-metrics switch's paths (PR #768, PRD #646 M3), in the repository, in the VM, and the two variables
// the script reads for the tests so that no run reaches /etc/shift2eu on the machine the tests run on.
const (
	machineMetricsScriptPath = "dev/machine-metrics.sh"

	// machineMetricsInstalled is where dev/lima.yaml installs a root-owned copy of dev/machine-metrics.sh, beside
	// the telemetry switch, and machineMetricsInstalledTemplate where it installs the second, root-owned copy of
	// dev/otelcol.yaml the script renders the live configuration from: the live configuration itself is rewritten
	// by the switch, so the template it is rendered from is a file of its own.
	machineMetricsInstalled         = "/usr/local/lib/shift2eu/telemetry/machine-metrics.sh"
	machineMetricsInstalledTemplate = "/usr/local/lib/shift2eu/telemetry/otelcol.yaml"

	// machineMetricsSettingPath is the setting file: root-owned, 0644, exactly `on` or `off` plus a newline.
	machineMetricsSettingPath = "/etc/shift2eu/machine-metrics"

	// machineMetricsSettingEnv and machineMetricsTemplateEnv are the variables the script reads for the setting
	// file and the template (as the telemetry switch reads its own paths), so a run reaches no file of this
	// machine's.
	machineMetricsSettingEnv  = "SHIFT2EU_MACHINE_METRICS_SETTING"
	machineMetricsTemplateEnv = "SHIFT2EU_OTELCOL_TEMPLATE"

	// machineMetricsTarget and machineMetricsMakeVar are the make target and the variable that carries its value.
	machineMetricsTarget  = "vm-machine-metrics"
	machineMetricsMakeVar = "MACHINE_METRICS"

	// The lines the tests read: what a bad value is refused with, what the script says when it does not know the
	// argument or the setting, the line a failed validation of the configuration carries, and the two status lines.
	machineMetricsRefusal = "vm-machine-metrics: MACHINE_METRICS must be on or off (or empty to show the setting); nothing was changed"
	machineMetricsUsage   = "machine-metrics: usage: machine-metrics.sh on|off|status"

	machineMetricsUnknownSetting = "machine-metrics: unknown setting in "
	machineMetricsUnknownHint    = "run make vm-machine-metrics MACHINE_METRICS=on or off"
	machineMetricsPreviousState  = "previous state"

	// machineMetricsTimerNotApplied is what the line of a run that stopped before the timer's step has to say about
	// go-build-cache-size.timer: the phrase the timer's own failure uses, so both failures read the same way
	// (PR #768, PRD #646 M3, fix round F3).
	machineMetricsTimerNotApplied = "not applied: the timer"

	// machineMetricsNotValidated is what the provisioning's own validate of the live configuration prints when the
	// Collector refuses it: the line a boot reports, and the one a VM without a live configuration may not read
	// about a file the boot never installed (PR #768, PRD #646 M3, fix round F3).
	machineMetricsNotValidated = "did not validate"

	machineMetricsStatusOn  = "machine-metrics: on"
	machineMetricsStatusOff = "machine-metrics: off"

	// machineMetricsNoReceiversLine is the phrase the render writes when `off` finds no metrics pipeline line to
	// rewrite: the template changed shape, so the run has to fail instead of installing the template as if it were
	// the configuration without the machine metrics.
	machineMetricsNoReceiversLine = "holds no metrics pipeline line"

	// machineMetricsReceiversLine is the one line of dev/otelcol.yaml that `off` rewrites - the metrics pipeline's
	// receivers, with hostmetrics last - and machineMetricsReceiversLineWithoutHostmetrics is what the render leaves
	// in its place. A template in which the first is replaced by the second holds no line to rewrite, which is the
	// failure the tests below pin.
	machineMetricsReceiversLine                   = `"receivers": ["otlp", "hostmetrics"],`
	machineMetricsReceiversLineWithoutHostmetrics = `"receivers": ["otlp"],`

	// machineMetricsStagedPlant is what the tests plant at `<live config>.new` and `<setting>.new` as another
	// writer's staged file: a fixed staging name is one two overlapping runs share, and the planted file has to stay
	// where it is, byte for byte (PR #768, PRD #646 M3, fix round F2).
	machineMetricsStagedPlant = "# another writer's staged file: a fixed `.new` name is one two runs share\n"
)

// machineMetricsPreviousConfig is the live configuration a run finds: the template without the machine metrics, so
// a run that writes nothing leaves something the tests can tell from any render (the validate-failure case reads it
// byte for byte) and a run that writes the template's render is distinguishable from it.
const machineMetricsPreviousConfig = `{"receivers": {"otlp": {"protocols": {}}}}
`

// machineMetricsHarness is one throwaway tree for a run of the machine-metrics switch: the fakes and their log, a
// HOME, the setting file and the key file at paths only the run reaches, the template (the repository's
// dev/otelcol.yaml) and the live configuration the script rewrites.
type machineMetricsHarness struct {
	root string
	bin  string
	home string
	log  string

	// setting is the setting file, keyFile the Collector's key file the script only tests for and restarts
	// otelcol on, template the full configuration with hostmetrics, and config the live configuration. lock is the
	// advisory lock the script takes around its read, render, validate and install, and work the setting's and the
	// live configuration's (PR #768, PRD #646 M3, fix round F3).
	setting  string
	keyFile  string
	template string
	config   string
	lock     string

	// otelcolBin is the fake Collector's binary, which records its argv and runs the same way the real one's
	// validate does for the tests.
	otelcolBin string

	// extraEnv is what one case adds to the run's environment.
	extraEnv map[string]string
}

// newMachineMetricsHarness builds the tree, the three fakes, the template and the live configuration.
func newMachineMetricsHarness(t *testing.T) *machineMetricsHarness {
	t.Helper()

	root := t.TempDir()

	h := &machineMetricsHarness{
		root:     root,
		bin:      filepath.Join(root, "bin"),
		home:     filepath.Join(root, "home"),
		log:      filepath.Join(root, "calls.log"),
		setting:  filepath.Join(root, "etc", "shift2eu", "machine-metrics"),
		keyFile:  filepath.Join(root, "etc", "shift2eu", "otelcol.env"),
		template: filepath.Join(root, "usr", "local", "lib", "shift2eu", "telemetry", "otelcol.yaml"),
		config:   filepath.Join(root, "etc", "shift2eu", "otelcol.yaml"),
		lock:     filepath.Join(root, "etc", "shift2eu", "otelcol.lock"),

		otelcolBin: filepath.Join(root, "bin", telemetryCollectorBinName),
	}

	for _, dir := range []string{
		h.bin, h.home, filepath.Join(root, "tmp"),
		filepath.Dir(h.setting), filepath.Dir(h.template),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}

	writeFileMode(t, filepath.Join(h.bin, "sudo"), []byte(telemetryFakeSudo), 0o700)
	writeFileMode(t, filepath.Join(h.bin, "systemctl"), []byte(telemetryFakeSystemctl), 0o700)
	writeFileMode(t, h.otelcolBin, []byte(telemetryFakeOtelcol), 0o700)
	// util-linux's flock(1), which the script takes its lock with: the host's own where it has one (the VM's Linux), and
	// this sandbox's fake - a lock nobody holds - on a host without it (macOS), so the rest of the tests still run there
	// (PR #768, PRD #646 M3, fix round F4).
	installOtelcolFlock(t, h.bin)

	// The template is the repository's own configuration, with hostmetrics in the metrics pipeline: the script
	// renders from the file the VM installs, and every other pipeline, receiver, processor and exporter has to
	// survive the render untouched.
	writeFileMode(t, h.template, []byte(readRepoFile(t, otelcolConfigPath)), 0o644)
	writeFileMode(t, h.config, []byte(machineMetricsPreviousConfig), 0o644)
	// The lock the script takes: root-owned and world-readable in the VM, so the VM user opens it read-only for
	// util-linux's flock(1) (PR #768, PRD #646 M3, fix round F3).
	writeFileMode(t, h.lock, []byte(""), 0o644)

	return h
}

// env is the environment one run gets: the fakes first on PATH, the harness's HOME and temporary directory, the
// two paths the script documents for its tests, the key file, the fake Collector, and the fakes' switches. The
// wait for the Collector is 0, so a run whose Collector never comes up fails at the check once instead of
// waiting the switch's default (PR #768, PRD #646 M3).
func (h *machineMetricsHarness) env() map[string]string {
	env := map[string]string{
		"PATH":                      h.bin + ":/usr/local/bin:/usr/bin:/bin",
		"HOME":                      h.home,
		"TMPDIR":                    filepath.Join(h.root, "tmp"),
		telemetryKeyFileEnv:         h.keyFile,
		telemetryCollectorWaitEnv:   "0",
		telemetryCollectorBinEnv:    h.otelcolBin,
		telemetryCollectorConfigEnv: h.config,
		machineMetricsSettingEnv:    h.setting,
		machineMetricsTemplateEnv:   h.template,
		otelcolLockEnv:              h.lock,
		otelcolLockWaitEnv:          "1",
		"SHIFT2EU_TEST_SWITCH_LOG":  h.log,
	}

	for name, value := range h.extraEnv {
		env[name] = value
	}

	return env
}

// fakeBin is the sandbox's fake bin directory, first on the run's PATH (otelcolWriter, PR #768, PRD #646 M3).
func (h *machineMetricsHarness) fakeBin() string {
	return h.bin
}

// command builds one run of the switch with sh and args, not started: a test that watches what a run asks the fakes
// for, or interrupts it, starts the process itself.
func (h *machineMetricsHarness) command(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()

	cmd := exec.Command("sh", append([]string{scriptPath(t, machineMetricsScriptPath)}, args...)...)
	cmd.Env = envList(h.env())
	cmd.Dir = h.home

	return cmd
}

// run runs the switch with sh and args.
func (h *machineMetricsHarness) run(t *testing.T, args ...string) (string, string, error) {
	t.Helper()

	return runOtelcolWriter(t, h, args...)
}

// paths are the setting, the live configuration and the lock one run finds (otelcolWriter, PR #768, PRD #646 M3,
// fix round F3).
func (h *machineMetricsHarness) paths() (setting, config, lock string) {
	return h.setting, h.config, h.lock
}

// setEnv adds one variable to the run's environment (otelcolWriter).
func (h *machineMetricsHarness) setEnv(name, value string) {
	if h.extraEnv == nil {
		h.extraEnv = map[string]string{}
	}

	h.extraEnv[name] = value
}

// calls is what the three fakes recorded so far, in the order they ran.
func (h *machineMetricsHarness) calls(t *testing.T) []telemetryRecordedCall {
	t.Helper()

	return telemetryRecordedCalls(t, h.readCallLog(t))
}

// readCallLog returns the log of the fakes, and the empty string when nothing ran.
func (h *machineMetricsHarness) readCallLog(t *testing.T) string {
	t.Helper()

	body, err := os.ReadFile(h.log)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ""
		}

		t.Fatalf("read %s: %v", h.log, err)
	}

	return string(body)
}

// writeSetting writes the setting file with content, as an earlier run or the maintainer left it: a case passes
// nothing to have no setting file at all, which is the default (on).
func (h *machineMetricsHarness) writeSetting(t *testing.T, content string) {
	t.Helper()

	writeFileMode(t, h.setting, []byte(content), 0o644)
}

// writeKeyFile puts the key file where the script only tests that it exists: the marker's content must never reach
// the script's output or a call it makes, as no run may read the key (CLAUDE.md rule 3).
func (h *machineMetricsHarness) writeKeyFile(t *testing.T) {
	t.Helper()

	writeFileMode(t, h.keyFile, []byte(telemetryKeyFileMarker+"\n"), 0o640)
}

// fileContent returns a file's content, and the empty string when it is not there.
func fileContent(t *testing.T, path string) string {
	t.Helper()

	body, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ""
		}

		t.Fatalf("read %s: %v", path, err)
	}

	return string(body)
}

// TestMachineMetricsScriptReportsTheSetting pins the status of the machine-metrics setting (PR #768, PRD #646 M3):
// one line on stdout, `machine-metrics: on` or `machine-metrics: off`, whether the file is missing (the default),
// `on` or `off`, and a refusal that names the file and the command for any other content - which only a hand edit
// can leave there - with exit 1. A status run changes nothing: not the setting, not the live configuration, and it
// starts no service.
func TestMachineMetricsScriptReportsTheSetting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// setting is the file's content; a case that writes none leaves the file missing, which means on.
		setting string
		// wantLine is the one line a known setting prints, and wantRefusal says the case is the unknown content:
		// exit 1, the refusal on stderr, and nothing on stdout that reads as a setting.
		wantLine    string
		wantRefusal bool
		why         string
	}{
		{
			name:     "no setting file: the machine metrics are on",
			wantLine: machineMetricsStatusOn,
			why:      "the default is on: a VM that never recorded a setting scrapes the machine's metrics, and a missing file is no reason to change that",
		},
		{
			name:     "the setting is on",
			setting:  "on\n",
			wantLine: machineMetricsStatusOn,
			why:      "the recorded `on` is what `make vm-machine-metrics MACHINE_METRICS=on` wrote",
		},
		{
			name:     "the setting is off",
			setting:  "off\n",
			wantLine: machineMetricsStatusOff,
			why:      "the recorded `off` is what `make vm-machine-metrics MACHINE_METRICS=off` wrote, and it survives a reboot",
		},
		{
			name:        "an unknown setting",
			setting:     "maybe\n",
			wantRefusal: true,
			why:         "only a hand edit can leave another word there, and a status that guessed would say nothing about what a boot will do",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)

			if tc.setting != "" {
				h.writeSetting(t, tc.setting)
			}

			before := fileContent(t, h.config)

			stdout, stderr, err := h.run(t, "status")

			if tc.wantRefusal {
				if got := exitStatus(t, err); got != 1 {
					t.Errorf("dev/machine-metrics.sh status with the setting %q exited %d, want 1: %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
						tc.setting, got, tc.why, stdout, stderr)
				}

				for _, want := range []string{machineMetricsUnknownSetting, h.setting, machineMetricsUnknownHint} {
					if !strings.Contains(stderr, want) {
						t.Errorf("dev/machine-metrics.sh status with the setting %q does not say %q on stderr, so the maintainer cannot tell which file holds the setting that is not `on` or `off`, nor which command writes a good one: %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
							tc.setting, want, tc.why, stdout, stderr)
					}
				}

				if strings.Contains(stdout, machineMetricsStatusOn) || strings.Contains(stdout, machineMetricsStatusOff) {
					t.Errorf("dev/machine-metrics.sh status with the setting %q prints a setting on stdout although it does not know which one holds: %s\nstdout: %s",
						tc.setting, tc.why, stdout)
				}
			} else {
				if err != nil {
					t.Fatalf("dev/machine-metrics.sh status with the setting %q exited non-zero: %v. %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
						tc.setting, err, tc.why, stdout, stderr)
				}

				if stdout != tc.wantLine+"\n" {
					t.Errorf("dev/machine-metrics.sh status with the setting %q printed %q on stdout, want exactly %q: %s (PR #768, PRD #646 M3)",
						tc.setting, stdout, tc.wantLine+"\n", tc.why)
				}
			}

			if got := fileContent(t, h.setting); got != tc.setting {
				t.Errorf("dev/machine-metrics.sh status changed the setting file from %q to %q although a status run shows the setting and changes nothing: %s (PR #768, PRD #646 M3)",
					tc.setting, got, tc.why)
			}

			if got := fileContent(t, h.config); got != before {
				t.Errorf("dev/machine-metrics.sh status rewrote the live configuration %s although a status run changes nothing: %s (PR #768, PRD #646 M3)\nwas:\n%s\nis now:\n%s",
					h.config, tc.why, before, got)
			}

			if recorded := h.readCallLog(t); recorded != "" {
				t.Errorf("dev/machine-metrics.sh status ran a program although it changes nothing: %s (PR #768, PRD #646 M3)\nrecorded calls:\n%s",
					tc.why, recorded)
			}
		})
	}
}

// TestMachineMetricsScriptRendersTheCollectorConfig pins what `on` and `off` do (PR #768, PRD #646 M3): `off`
// removes the hostmetrics receiver from the metrics pipeline and leaves every other pipeline, receiver, processor
// and exporter of the template as it is, records `off` in the setting, stops and disables
// go-build-cache-size.timer, and restarts otelcol only while the key file is there (with no key file telemetry is
// off, and the setting applies when it is turned on). `on` installs the template as it is, records `on` and
// enables the timer. Both validate the configuration with the Collector's own binary, as the VM user, before
// anything is installed or restarted.
func TestMachineMetricsScriptRendersTheCollectorConfig(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// arg is the subcommand and the setting the run has to record.
		arg string
		// setting is the setting file before the run; a case that writes none leaves it missing.
		setting string
		// keyFile says whether the run sees the Collector's key file.
		keyFile bool
		// hostmetrics says whether the installed configuration keeps the machine metrics.
		hostmetrics bool
		// timerVerb is what the run has to ask the user manager about go-build-cache-size.timer; empty means the run
		// asks it nothing at all.
		timerVerb string
		why       string
	}{
		{
			name:        "off removes the machine metrics",
			arg:         "off",
			setting:     "on\n",
			keyFile:     true,
			hostmetrics: false,
			timerVerb:   "disable",
			why:         "off is what the maintainer asks for: the hostmetrics receiver leaves the metrics pipeline and the timer stops, while the deck's spans, the agents' events and metrics and the per-run collector keep flowing",
		},
		{
			name:        "off with no setting file",
			arg:         "off",
			keyFile:     true,
			hostmetrics: false,
			timerVerb:   "disable",
			why:         "the missing file means on, so off is a change from the default and has to be recorded and applied",
		},
		{
			name:        "on brings the machine metrics back",
			arg:         "on",
			setting:     "off\n",
			keyFile:     true,
			hostmetrics: true,
			timerVerb:   "enable",
			why:         "on installs the template as it is: the hostmetrics receiver is back in the metrics pipeline and the timer is enabled again",
		},
		{
			name:        "off without the key file",
			arg:         "off",
			setting:     "on\n",
			hostmetrics: false,
			timerVerb:   "disable",
			why:         "telemetry is off without a key file, so nothing may start otelcol: the setting and the timer's state apply when the key is written and the switch runs",
		},
		{
			name:        "on without the key file",
			arg:         "on",
			setting:     "off\n",
			hostmetrics: true,
			why:         "on without a key file still records the setting and the pipeline, but enables no timer: telemetry is off, so the timer would post to a Collector that is not running until the next switch run (issue #777)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)

			if tc.setting != "" {
				h.writeSetting(t, tc.setting)
			}

			if tc.keyFile {
				h.writeKeyFile(t)
			}

			template := readRepoFile(t, otelcolConfigPath)

			stdout, stderr, err := h.run(t, tc.arg)
			if err != nil {
				t.Fatalf("dev/machine-metrics.sh %s exited non-zero: %v. %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					tc.arg, err, tc.why, stdout, stderr)
			}

			// The setting file is what the next boot, the next provisioning and the telemetry switch read.
			if got := strings.TrimSpace(fileContent(t, h.setting)); got != tc.arg {
				t.Errorf("dev/machine-metrics.sh %s left the setting file holding %q, want %q: the setting is what a reboot, a re-provision and the telemetry switch honour, and a run that does not record it is undone by the next boot (PR #768, PRD #646 M3)",
					tc.arg, got, tc.arg)
			}

			// The live configuration: the template with or without the machine metrics, and nothing else changed.
			live, err := otelcolDecode(fileContent(t, h.config))
			if err != nil {
				t.Fatalf("dev/machine-metrics.sh %s installed no configuration the tests can read at %s: %v. %s (PR #768, PRD #646 M3)\n%s",
					tc.arg, h.config, err, tc.why, fileContent(t, h.config))
			}

			want := machineMetricsRenderedConfig(t, template, tc.hostmetrics)

			if diff := cmp.Diff(want, live); diff != "" {
				t.Errorf("dev/machine-metrics.sh %s installed the configuration (-want +got):\n%s\n%s\n`off` removes hostmetrics from service.pipelines.metrics.receivers alone, and `on` installs the template as it is, so no other pipeline, receiver, processor or exporter may change (PR #768, PRD #646 M3)",
					tc.arg, diff, tc.why)
			}

			// The timer, in the VM user's own manager: `disable --now` stops the running timer and keeps it
			// stopped at the next login, `enable --now` is what makes it fire again. Without the key file telemetry
			// is off and the Collector is not running, so `on` enables no timer: the point the timer posts would
			// reach a stopped Collector until the telemetry switch runs again (issue #777). `off` still stops and
			// disables it, which the setting asks for whatever the Collector is doing.
			timerCalls := machineMetricsTimerCalls(h.calls(t))

			if tc.timerVerb == "" {
				for _, verb := range []string{"enable", "disable"} {
					if machineMetricsTimerCalled(timerCalls, verb) {
						t.Errorf("dev/machine-metrics.sh %s ran `systemctl --user %s --now %s` although there is no key file, so telemetry is off and the Collector stays stopped: the timer would keep posting the cache's size point to a Collector that is not running until the telemetry switch runs again (issue #777); %s (PR #768, PRD #646 M3)\nrecorded calls:\n%s",
							tc.arg, verb, otelcolGoBuildCacheTimerUnit, tc.why, h.readCallLog(t))
					}
				}
			} else {
				if !machineMetricsTimerCalled(timerCalls, tc.timerVerb) {
					t.Errorf("dev/machine-metrics.sh %s ran no `systemctl --user %s ... %s`, so the timer keeps its former state and the cache's size point keeps (or stops) going out whatever the setting says: %s (PR #768, PRD #646 M3)\nrecorded calls:\n%s",
						tc.arg, tc.timerVerb, otelcolGoBuildCacheTimerUnit, tc.why, h.readCallLog(t))
				}

				other := "enable"
				if tc.timerVerb == "enable" {
					other = "disable"
				}

				if machineMetricsTimerCalled(timerCalls, other) {
					t.Errorf("dev/machine-metrics.sh %s also asked the user manager to %s %s: %s, and a run that does both leaves the timer where the second call puts it (PR #768, PRD #646 M3)\nrecorded calls:\n%s",
						tc.arg, other, otelcolGoBuildCacheTimerUnit, tc.why, h.readCallLog(t))
				}
			}

			// The Collector: the configuration is validated by its own binary, as the VM user, before the unit is
			// asked for anything, and the unit is restarted only while the key file is there.
			calls := h.calls(t)
			validateAt := machineMetricsValidatedAt(calls)

			restartAt := telemetryCollectorRestartedAt(calls)

			switch {
			case tc.keyFile && validateAt < 0:
				t.Errorf("dev/machine-metrics.sh %s ran no `%s validate --config ...` although the key file is there, so the unit is restarted on a configuration the Collector may refuse: %s (PR #768, PRD #646 M3)\nrecorded calls: %v",
					tc.arg, h.otelcolBin, tc.why, calls)
			case tc.keyFile && restartAt < 0:
				t.Errorf("dev/machine-metrics.sh %s ran no `sudo systemctl restart %s` although the key file is there, so a running Collector keeps the configuration the run replaced and the setting does not take effect until something else restarts it: %s (PR #768, PRD #646 M3)\nrecorded calls: %v",
					tc.arg, telemetryCollectorUnit, tc.why, calls)
			case tc.keyFile && validateAt > restartAt:
				t.Errorf("dev/machine-metrics.sh %s validates the configuration at call %d, after it restarted the unit at call %d: a configuration the Collector refuses is then found only after systemd started it on that configuration (PR #768, PRD #646 M3)\nrecorded calls: %v",
					tc.arg, validateAt, restartAt, calls)
			case !tc.keyFile && restartAt >= 0:
				t.Errorf("dev/machine-metrics.sh %s restarted %s although there is no key file, so telemetry is off and the Collector must stay stopped: %s (PR #768, PRD #646 M3)\nrecorded calls: %v",
					tc.arg, telemetryCollectorUnit, tc.why, calls)
			}

			if telemetryCollectorValidatedThroughSudo(calls, h.otelcolBin) {
				t.Errorf("dev/machine-metrics.sh %s runs the Collector's own validate through sudo: the script runs as the VM user and validates the configuration it rendered as that user, while sudo is what asks for the unit and the root-owned writes (PR #768, PRD #646 M3)\nrecorded calls: %v",
					tc.arg, calls)
			}

			// The one line a run prints: what the setting now is, and enough to read what changed.
			if lines := nonEmptyLines(stdout + stderr); lines != 1 {
				t.Errorf("dev/machine-metrics.sh %s printed %d non-empty line(s), want one line saying what the machine metrics are now: %s (PR #768, PRD #646 M3)\nstdout:\n%s\nstderr:\n%s",
					tc.arg, lines, tc.why, stdout, stderr)
			}

			if !strings.Contains(stdout+stderr, "machine-metrics: "+tc.arg+" - ") {
				t.Errorf("dev/machine-metrics.sh %s printed no line `machine-metrics: %s - ...`: a run has to say what the setting now is, so the maintainer reads the outcome without a second command (PR #768, PRD #646 M3)\nstdout:\n%s\nstderr:\n%s",
					tc.arg, tc.arg, stdout, stderr)
			}

			if strings.Contains(stdout+stderr, telemetryKeyFileMarker) {
				t.Errorf("dev/machine-metrics.sh %s's output holds the key file's content: the script tests that the file exists and never reads it (CLAUDE.md rule 3, PRD #646 decision 5)",
					tc.arg)
			}
		})
	}
}

// TestMachineMetricsScriptLeavesThePreviousStateWhenValidateFails pins the ordering the switch's safety rests on
// (PR #768, PRD #646 M3): a configuration the Collector's own binary refuses changes nothing. The run exits 1,
// says that the previous state stays, and leaves the setting file and the live configuration byte for byte as they
// were - no systemctl call and no restart, so the timer and otelcol keep running the way they did.
func TestMachineMetricsScriptLeavesThePreviousStateWhenValidateFails(t *testing.T) {
	t.Parallel()

	for _, arg := range []string{"on", "off"} {
		t.Run(arg, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)
			h.writeSetting(t, "on\n")
			h.writeKeyFile(t)
			h.extraEnv = map[string]string{telemetryValidateFailEnv: "1"}

			before := fileContent(t, h.config)

			stdout, stderr, err := h.run(t, arg)

			if got := exitStatus(t, err); got != 1 {
				t.Errorf("dev/machine-metrics.sh %s exited %d although the Collector's own validate refused the rendered configuration, want 1: %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					arg, got, telemetryValidateFailure, stdout, stderr)
			}

			if !strings.Contains(stdout+stderr, machineMetricsPreviousState) {
				t.Errorf("dev/machine-metrics.sh %s failed on the Collector's own validate without saying that the previous state stays: the maintainer has to read that the setting, the configuration and the timer were left alone (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					arg, stdout, stderr)
			}

			if got := fileContent(t, h.setting); got != "on\n" {
				t.Errorf("dev/machine-metrics.sh %s changed the setting file to %q although the rendered configuration did not validate, so the setting and the configuration now disagree: (PR #768, PRD #646 M3)",
					arg, got)
			}

			if got := fileContent(t, h.config); got != before {
				t.Errorf("dev/machine-metrics.sh %s rewrote the live configuration although the rendered one did not validate: the previous state has to keep running byte for byte (PR #768, PRD #646 M3)\nwas:\n%s\nis now:\n%s",
					arg, before, got)
			}

			for _, call := range h.calls(t) {
				if call.tool != telemetryCollectorBinName {
					t.Errorf("dev/machine-metrics.sh %s ran %s %v although the rendered configuration did not validate: a failed validation changes nothing, so neither the timer nor otelcol is asked for anything (PR #768, PRD #646 M3)\nrecorded calls:\n%s",
						arg, call.tool, call.args, h.readCallLog(t))
				}
			}
		})
	}
}

// TestMachineMetricsScriptRefusesATemplateWithoutTheMachineMetricsLine pins that the render is no copy it would
// install anyway (PR #768, PRD #646 M3): `off` rewrites one line of the template, the metrics pipeline's
// `"receivers": ["otlp", "hostmetrics"],`, and a template shaped without it makes the render fail - so a template
// that changed shape is never installed as the configuration without the machine metrics, whose receiver the
// Collector would then keep scraping. The run exits 1, names the template and the line it looked for, and installs
// nothing: the setting and the live configuration stay byte for byte, and neither the Collector's binary nor
// systemctl runs, although the key file is there.
func TestMachineMetricsScriptRefusesATemplateWithoutTheMachineMetricsLine(t *testing.T) {
	t.Parallel()

	h := newMachineMetricsHarness(t)
	h.writeSetting(t, "on\n")
	h.writeKeyFile(t)
	writeFileMode(t, h.template, []byte(machineMetricsTemplateWithoutTheReceiversLine(t, readRepoFile(t, otelcolConfigPath))), 0o644)

	before := fileContent(t, h.config)

	stdout, stderr, err := h.run(t, "off")

	if got := exitStatus(t, err); got != 1 {
		t.Errorf("dev/machine-metrics.sh off exited %d on a template without the line `off` rewrites, want 1: a render that finds no line to change cannot apply the setting, and a run that succeeded would record `off` while the live configuration keeps the hostmetrics receiver (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
			got, stdout, stderr)
	}

	for _, want := range []struct{ fragment, why string }{
		{fragment: h.template, why: "the template the render found nothing to change in, so the maintainer fixes the file the VM actually reads"},
		{fragment: machineMetricsNoReceiversLine, why: "the line the render looked for, so the maintainer reads what the template has to hold"},
	} {
		if !strings.Contains(stderr, want.fragment) {
			t.Errorf("dev/machine-metrics.sh off's stderr does not name %q (%s): the run has to say which template could not be rendered and why (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
				want.fragment, want.why, stdout, stderr)
		}
	}

	// The render's failure line carries the name of the script that called it: the two scripts share the function, so a
	// line that says `telemetry-switch:` sends a maintainer reading `machine-metrics:` to the other one - or the other
	// way round, which is what this run's line said before it took the caller's name (issue #771).
	if line, ok := machineMetricsLineHolding(stderr, machineMetricsNoReceiversLine); ok && !strings.HasPrefix(line, "machine-metrics: ") {
		t.Errorf("dev/machine-metrics.sh off's render line reads %q, want it prefixed with `machine-metrics: `: the render is both scripts' function, and the line that fails belongs to the one the maintainer ran (PR #768, PRD #646 M3, issue #771)\nstderr:\n%s",
			line, stderr)
	}

	if strings.Contains(stdout, machineMetricsStatusOff+" - ") {
		t.Errorf("dev/machine-metrics.sh off printed the line `machine-metrics: off - ...` on stdout although it rendered no configuration: the run's one line would say the machine metrics are off while the hostmetrics receiver is still in the live configuration (PR #768, PRD #646 M3)\nstdout: %s",
			stdout)
	}

	if got := fileContent(t, h.setting); got != "on\n" {
		t.Errorf("dev/machine-metrics.sh off changed the setting file to %q although it rendered no configuration: the setting would then say `off` for a live configuration that still holds the machine metrics, and the next switch run would keep the receiver (PR #768, PRD #646 M3)",
			got)
	}

	if got := fileContent(t, h.config); got != before {
		t.Errorf("dev/machine-metrics.sh off rewrote the live configuration although it rendered none: the previous state has to keep running byte for byte (PR #768, PRD #646 M3)\nwas:\n%s\nis now:\n%s",
			before, got)
	}

	if recorded := h.readCallLog(t); recorded != "" {
		t.Errorf("dev/machine-metrics.sh off ran a program although it rendered no configuration: there is nothing to validate, so neither the Collector's binary nor systemctl may run - not even a restart of the unit, which would leave a Collector the run did not ask for on the configuration it finds (PR #768, PRD #646 M3)\nrecorded calls:\n%s",
			recorded)
	}
}

// TestMachineMetricsScriptRefusesABadArgument pins the third way in (PR #768, PRD #646 M3): the script's only
// arguments are `on`, `off` and `status`, and anything else - a typo, or nothing at all - exits 2 with the usage
// line and changes nothing.
func TestMachineMetricsScriptRefusesABadArgument(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		why  string
	}{
		{name: "a word that is no setting", args: []string{"maybe"}, why: "a typo in MACHINE_METRICS is the likely way here, and a script that guessed would change a setting the maintainer did not ask for"},
		{name: "no argument", why: "the script takes one argument, and a run with none is no request to change anything"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)
			h.writeSetting(t, "on\n")

			before := fileContent(t, h.config)

			stdout, stderr, err := h.run(t, tc.args...)

			if got := exitStatus(t, err); got != 2 {
				t.Errorf("dev/machine-metrics.sh %s exited %d, want 2: %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					strings.Join(tc.args, " "), got, tc.why, stdout, stderr)
			}

			if !strings.Contains(stdout+stderr, machineMetricsUsage) {
				t.Errorf("dev/machine-metrics.sh %s does not print %q, so the maintainer reads no list of the arguments the script takes (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					strings.Join(tc.args, " "), machineMetricsUsage, stdout, stderr)
			}

			if got := fileContent(t, h.setting); got != "on\n" {
				t.Errorf("dev/machine-metrics.sh %s changed the setting file to %q: %s (PR #768, PRD #646 M3)",
					strings.Join(tc.args, " "), got, tc.why)
			}

			if got := fileContent(t, h.config); got != before {
				t.Errorf("dev/machine-metrics.sh %s rewrote the live configuration: %s (PR #768, PRD #646 M3)\nwas:\n%s\nis now:\n%s",
					strings.Join(tc.args, " "), tc.why, before, got)
			}

			if recorded := h.readCallLog(t); recorded != "" {
				t.Errorf("dev/machine-metrics.sh %s ran a program although it refused the argument: %s (PR #768, PRD #646 M3)\nrecorded calls:\n%s",
					strings.Join(tc.args, " "), tc.why, recorded)
			}
		})
	}
}

// TestMachineMetricsScriptChecksTheCollectorIsStillRunning pins the check that follows the restart (PR #768, PRD
// #646 M3, fix round F1): like the telemetry switch, `on` and `off` wait SHIFT2EU_OTELCOL_WAIT seconds (the tests
// set 0) and then ask systemd whether otelcol is still active, because a Collector that refuses its configuration
// starts and exits while systemd still reports the restart as done. A unit that is not active fails the run - exit
// 1, one line naming `sudo journalctl -u otelcol -n 50`, and no success line - and what the run installed before the
// restart, the setting and the live configuration, stays: the maintainer fixes the Collector and runs the command
// again, and a rollback would leave the setting and the configuration disagreeing.
func TestMachineMetricsScriptChecksTheCollectorIsStillRunning(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// down says the fake systemctl answers systemd's "not running" (3) to is-active.
		down bool
		why  string
	}{
		{
			name: "the Collector stayed up",
			why:  "a Collector that runs is what the switch waits for: the run prints its one success line, as it did before the check",
		},
		{
			name: "the Collector did not stay up",
			down: true,
			why:  "a unit that is not active is the failure the wait exists for: the run reports it and names the journal, instead of printing a success for a Collector that started and exited",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)
			h.writeSetting(t, "on\n")
			h.writeKeyFile(t)

			if tc.down {
				h.extraEnv = map[string]string{telemetryCollectorDownEnv: "1"}
			}

			stdout, stderr, err := h.run(t, "off")

			calls := h.calls(t)

			restartAt := telemetryCollectorRestartedAt(calls)
			if restartAt < 0 {
				t.Fatalf("dev/machine-metrics.sh off ran no `sudo systemctl restart %s` although the key file is there: %s (PR #768, PRD #646 M3)\nrecorded calls: %v",
					telemetryCollectorUnit, tc.why, calls)
			}

			statusAt := machineMetricsCollectorStatusCheckedAt(calls)

			switch {
			case statusAt < 0:
				t.Errorf("dev/machine-metrics.sh off never asked systemd whether %s is still active after the restart, so a Collector that started and exited is reported as a success: %s (PR #768, PRD #646 M3, fix round F1)\nrecorded calls: %v",
					telemetryCollectorUnit, tc.why, calls)
			case statusAt < restartAt:
				t.Errorf("dev/machine-metrics.sh off asked `is-active` at call %d, before it restarted the unit at call %d: that answer is the state of the Collector the run replaced (PR #768, PRD #646 M3, fix round F1)\nrecorded calls: %v",
					statusAt, restartAt, calls)
			}

			if tc.down {
				if got := exitStatus(t, err); got != 1 {
					t.Errorf("dev/machine-metrics.sh off exited %d although the Collector is not active after the restart, want 1: %s (PR #768, PRD #646 M3, fix round F1)\nstdout: %s\nstderr: %s",
						got, tc.why, stdout, stderr)
				}

				if !strings.Contains(stdout+stderr, telemetryJournalHint) {
					t.Errorf("dev/machine-metrics.sh off's output does not name %q, so the maintainer reads no reason and no place to look for a Collector that did not stay up: %s (PR #768, PRD #646 M3, fix round F1)\nstdout: %s\nstderr: %s",
						telemetryJournalHint, tc.why, stdout, stderr)
				}

				if strings.Contains(stdout+stderr, machineMetricsStatusOff+" - ") {
					t.Errorf("dev/machine-metrics.sh off printed the line %q although the Collector is not running: that line reports a success the run did not have (PR #768, PRD #646 M3, fix round F1)\nstdout: %s\nstderr: %s",
						machineMetricsStatusOff+" - ", stdout, stderr)
				}
			} else {
				if err != nil {
					t.Fatalf("dev/machine-metrics.sh off exited non-zero although the fake systemctl reports the unit active: %v. %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
						err, tc.why, stdout, stderr)
				}

				if !strings.Contains(stdout+stderr, machineMetricsStatusOff+" - ") {
					t.Errorf("dev/machine-metrics.sh off printed no line %q although it applied the setting and the Collector is active: a run has to say what the setting now is (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
						machineMetricsStatusOff+" - ", stdout, stderr)
				}
			}

			// What the run installed before the check stays: the setting says what the maintainer asked for, and the
			// live configuration is the render for it, so the next run or the telemetry switch picks up from there.
			if got := strings.TrimSpace(fileContent(t, h.setting)); got != "off" {
				t.Errorf("dev/machine-metrics.sh off left the setting file holding %q, want off: the setting was recorded before the restart, and a run that failed the check leaves it for the maintainer's next run and for the telemetry switch (PR #768, PRD #646 M3, fix round F1)",
					got)
			}

			live := machineMetricsLiveConfig(t, h.config, tc.why)

			if diff := cmp.Diff(machineMetricsRenderedConfig(t, readRepoFile(t, otelcolConfigPath), false), live); diff != "" {
				t.Errorf("dev/machine-metrics.sh off's live configuration after the check (-want +got):\n%s\nThe run installed its render before it restarted the unit, and a failed check leaves that configuration in place (PR #768, PRD #646 M3, fix round F1)",
					diff)
			}
		})
	}
}

// TestMachineMetricsScriptRefusesANonNumericWait pins the wait's check (PR #768, PRD #646 M3, fix round F1): like
// the telemetry switch, the machine-metrics script reads SHIFT2EU_OTELCOL_WAIT as a whole number of seconds, and any
// other value - a unit, a fraction, a word - is refused before anything is rendered, installed or restarted.
func TestMachineMetricsScriptRefusesANonNumericWait(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"3s", "two", "2.5", "-1", "1 2"} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)
			h.writeSetting(t, "on\n")
			h.writeKeyFile(t)
			h.extraEnv = map[string]string{telemetryCollectorWaitEnv: value}

			before := fileContent(t, h.config)

			stdout, stderr, err := h.run(t, "off")

			if got := exitStatus(t, err); got != 2 {
				t.Errorf("dev/machine-metrics.sh off with %s=%q exited %d, want 2: the wait is a whole number of seconds, and a value that is none cannot make the run wait (PR #768, PRD #646 M3, fix round F1)\nstdout: %s\nstderr: %s",
					telemetryCollectorWaitEnv, value, got, stdout, stderr)
			}

			for _, want := range []string{telemetryCollectorWaitEnv, value, "whole number"} {
				if !strings.Contains(stdout+stderr, want) {
					t.Errorf("dev/machine-metrics.sh off with %s=%q does not say %q: the maintainer has to read which variable holds what value that is no whole number of seconds (PR #768, PRD #646 M3, fix round F1)\nstdout: %s\nstderr: %s",
						telemetryCollectorWaitEnv, value, want, stdout, stderr)
				}
			}

			if got := fileContent(t, h.setting); got != "on\n" {
				t.Errorf("dev/machine-metrics.sh off with %s=%q changed the setting file to %q although it refused the wait: the refusal comes before anything is written (PR #768, PRD #646 M3, fix round F1)",
					telemetryCollectorWaitEnv, value, got)
			}

			if got := fileContent(t, h.config); got != before {
				t.Errorf("dev/machine-metrics.sh off with %s=%q rewrote the live configuration although it refused the wait: the refusal comes before anything is rendered or installed (PR #768, PRD #646 M3, fix round F1)\nwas:\n%s\nis now:\n%s",
					telemetryCollectorWaitEnv, value, before, got)
			}

			if recorded := h.readCallLog(t); recorded != "" {
				t.Errorf("dev/machine-metrics.sh off with %s=%q ran a program although it refused the wait: neither systemctl, sudo nor the Collector may run for a wait the script cannot read (PR #768, PRD #646 M3, fix round F1)\nrecorded calls:\n%s",
					telemetryCollectorWaitEnv, value, recorded)
			}
		})
	}
}

// TestMachineMetricsScriptLeavesAnotherWritersStagedFiles pins the staging the two scripts share (PR #768, PRD #646
// M3, fix round F2): the live configuration and the setting are written under a unique name in their own folder and
// moved into place, so a file another writer staged at the fixed `<path>.new` name - a make vm-machine-metrics that
// overlaps a make deck-restart or a re-provision - is never installed as anybody's configuration. The run succeeds
// with its own render, and the planted file stays where it is, byte for byte: a fixed name is one two runs share,
// and moving it into place would install what nobody validated.
func TestMachineMetricsScriptLeavesAnotherWritersStagedFiles(t *testing.T) {
	t.Parallel()

	for _, arg := range []string{"on", "off"} {
		t.Run(arg, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)
			h.writeSetting(t, "on\n")
			h.writeKeyFile(t)

			plantedConfig := machineMetricsStagedPlant + "config=" + arg + "\n"
			plantedSetting := machineMetricsStagedPlant + "setting=" + arg + "\n"
			writeFileMode(t, h.config+".new", []byte(plantedConfig), 0o644)
			writeFileMode(t, h.setting+".new", []byte(plantedSetting), 0o644)

			stdout, stderr, err := h.run(t, arg)
			if err != nil {
				t.Fatalf("dev/machine-metrics.sh %s exited non-zero with another writer's %s.new and %s.new in place: %v (PR #768, PRD #646 M3, fix round F2)\nstdout: %s\nstderr: %s",
					arg, h.config, h.setting, err, stdout, stderr)
			}

			if got := fileContent(t, h.config+".new"); got != plantedConfig {
				t.Errorf("dev/machine-metrics.sh %s left %q at %s.new, want the planted content byte for byte: that file is another writer's, staged under the fixed name two overlapping runs share, and a run that installs at that name overwrites it or moves it into place unvalidated (PR #768, PRD #646 M3, fix round F2)\nwas:\n%s\nis now:\n%s",
					arg, got, h.config, plantedConfig, got)
			}

			if got := fileContent(t, h.setting+".new"); got != plantedSetting {
				t.Errorf("dev/machine-metrics.sh %s left %q at %s.new, want the planted content byte for byte: the setting is staged the same way, and a fixed name is what lets a run move another writer's unvalidated setting into place (PR #768, PRD #646 M3, fix round F2)\nwas:\n%s\nis now:\n%s",
					arg, got, h.setting, plantedSetting, got)
			}

			// The run's own state: its render in the live configuration, its setting in the setting file, and
			// nothing of the planted files.
			if got := strings.TrimSpace(fileContent(t, h.setting)); got != arg {
				t.Errorf("dev/machine-metrics.sh %s left the setting file holding %q, want %q: the run records its own setting, not another writer's staged one (PR #768, PRD #646 M3, fix round F2)",
					arg, got, arg)
			}

			live := machineMetricsLiveConfig(t, h.config, "the run installs the render for "+arg)

			if diff := cmp.Diff(machineMetricsRenderedConfig(t, readRepoFile(t, otelcolConfigPath), arg == "on"), live); diff != "" {
				t.Errorf("dev/machine-metrics.sh %s's live configuration (-want +got):\n%s\nThe run installs the render it validated, never another writer's staged file (PR #768, PRD #646 M3, fix round F2)",
					arg, diff)
			}
		})
	}
}

// TestMachineMetricsStagingUsesNoFixedName pins the other half of the staging (PR #768, PRD #646 M3, fix round F2):
// no code line of dev/machine-metrics.sh, dev/telemetry-switch.sh or dev/lima.yaml's provisioning stages the live
// configuration or the setting at a fixed `<path>.new` name. A unique name in the same folder - `mktemp
// <dir>/.otelcol.yaml.XXXXXX`, installed into and moved into place - is what keeps two overlapping runs - a make
// vm-machine-metrics during a make deck-restart or a re-provision - from moving each other's file into place. The
// provisioning's `.new` names for the scripts, the units and the other root-owned files it installs are its own and
// are left alone.
func TestMachineMetricsStagingUsesNoFixedName(t *testing.T) {
	t.Parallel()

	sources := []struct {
		where string
		lines []string
	}{
		{where: machineMetricsScriptPath, lines: shellCodeLines(readRepoFile(t, machineMetricsScriptPath))},
		{where: otelcolSwitchRepoPath, lines: shellCodeLines(readRepoFile(t, otelcolSwitchRepoPath))},
		{where: limaTemplateRepoPath, lines: limaProvisionShellLines(t, readRepoFile(t, limaTemplateRepoPath), provisionScript{})},
	}

	for _, source := range sources {
		for _, line := range source.lines {
			if !strings.Contains(line, ".new") {
				continue
			}

			if !machineMetricsNamesLiveConfig(line) && !machineMetricsNamesSetting(line, nil) {
				continue
			}

			t.Errorf("%s holds %q, which stages the live configuration or the setting at a fixed `.new` name: two overlapping runs share that file, and the slower one moves the other's unvalidated file into place (PR #768, PRD #646 M3, fix round F2)\nStage it under a unique name in the same folder (`mktemp <dir>/.otelcol.yaml.XXXXXX`), install into it, validate it, move it, and remove it on every failure path",
				source.where, line)
		}
	}
}

// TestMachineMetricsScriptRecordsTheSettingBeforeTheLiveConfig pins the order of the two root-owned writes (PR #768,
// PRD #646 M3, fix round F3): the setting is recorded first and the live configuration second, so a run that fails
// between them leaves the setting saying what the maintainer asked for and the next telemetry switch, provisioning
// run or machine-metrics run converges on it. The second case fails the write of the live configuration itself: the
// run exits 1, the setting already holds the new value, the live configuration is byte for byte what it was, and
// one line says the setting is recorded, the configuration is unchanged, and to run the command again.
func TestMachineMetricsScriptRecordsTheSettingBeforeTheLiveConfig(t *testing.T) {
	t.Parallel()

	t.Run("the setting is installed before the live configuration", func(t *testing.T) {
		t.Parallel()

		h := newMachineMetricsHarness(t)
		h.writeSetting(t, "on\n")
		h.writeKeyFile(t)

		stdout, stderr, err := h.run(t, "off")
		if err != nil {
			t.Fatalf("dev/machine-metrics.sh off exited non-zero: %v (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		calls := h.calls(t)
		settingAt := machineMetricsNamingAt(calls, h.setting)
		configAt := machineMetricsNamingAt(calls, h.config)

		if settingAt < 0 || configAt < 0 {
			t.Fatalf("dev/machine-metrics.sh off wrote neither %s nor %s through sudo: the setting is recorded and the live configuration installed, both root-owned (PR #768, PRD #646 M3)\nrecorded calls: %v",
				h.setting, h.config, calls)
		}

		if settingAt > configAt {
			t.Errorf("dev/machine-metrics.sh off records the setting at call %d, after it installs the live configuration at call %d: a failure between the two then leaves the setting saying the old value while the configuration holds the new one, and the next telemetry switch or re-provision turns the machine metrics back to what the maintainer did not ask for. Record the setting first, so every later run converges on it (PR #768, PRD #646 M3, fix round F3)\nrecorded calls: %v",
				settingAt, configAt, calls)
		}
	})

	t.Run("a failed write of the live configuration keeps the recorded setting", func(t *testing.T) {
		t.Parallel()

		h := newMachineMetricsHarness(t)
		h.writeSetting(t, "on\n")
		h.writeKeyFile(t)
		// The live configuration cannot be replaced, as a root-owned file the run cannot write fails: by then
		// the setting is already recorded.
		h.extraEnv = map[string]string{telemetrySudoWriteFailEnv: h.config}

		before := fileContent(t, h.config)

		stdout, stderr, err := h.run(t, "off")

		if got := exitStatus(t, err); got != 1 {
			t.Errorf("dev/machine-metrics.sh off exited %d although the live configuration could not be written, want 1 (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
				got, stdout, stderr)
		}

		if got := strings.TrimSpace(fileContent(t, h.setting)); got != "off" {
			t.Errorf("dev/machine-metrics.sh off left the setting file holding %q although the setting is recorded before the live configuration: a failure between the two writes has to leave the setting saying what the maintainer asked for, so the next run or the telemetry switch converges on it (PR #768, PRD #646 M3, fix round F3)",
				got)
		}

		if got := fileContent(t, h.config); got != before {
			t.Errorf("dev/machine-metrics.sh off rewrote the live configuration although the fake sudo refused the write: the previous state has to keep running byte for byte (PR #768, PRD #646 M3, fix round F3)\nwas:\n%s\nis now:\n%s",
				before, got)
		}

		if strings.Contains(stdout+stderr, machineMetricsStatusOff+" - ") {
			t.Errorf("dev/machine-metrics.sh off printed the line %q although the live configuration was not installed: that line reports a success the run did not have (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
				machineMetricsStatusOff+" - ", stdout, stderr)
		}

		if _, ok := machineMetricsSaysRunAgain(stdout + stderr); !ok {
			t.Errorf("dev/machine-metrics.sh off's output holds no line telling the maintainer that the setting is recorded, the live configuration is unchanged and to run the command again: the setting and the configuration disagree until the next run, and the maintainer reads nowhere what to do about it (PR #768, PRD #646 M3, fix round F3). The line has to name the setting and the configuration (their paths or their words) and say to run again:\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}
	})
}

// TestMachineMetricsScriptSaysWhatAppliedWhenTheTimerStepFails pins the timer's failure (PR #768, PRD #646 M3, fix
// round F4): the timer is the last step a run takes, and by the time its `systemctl --user` call fails the setting
// and the live configuration are installed and otelcol is restarted (or not, without a key file). The run exits 1,
// prints no success line, and says in one line what did apply - the setting, the configuration and what became of
// otelcol - so the maintainer knows what state the VM is in without asking for it a second time.
func TestMachineMetricsScriptSaysWhatAppliedWhenTheTimerStepFails(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// keyFile says whether the run restarts otelcol before the timer's check.
		keyFile bool
		why     string
	}{
		{
			name:    "the Collector's key file is there",
			keyFile: true,
			why:     "the setting and the configuration are installed and otelcol restarted, and only the timer is left where it was",
		},
		{
			name: "the key file is gone",
			why:  "the setting and the configuration are installed and otelcol stayed stopped, which the line has to say just as clearly",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)
			h.writeSetting(t, "on\n")

			if tc.keyFile {
				h.writeKeyFile(t)
			}

			h.extraEnv = map[string]string{telemetryTimerFailEnv: "1"}

			stdout, stderr, err := h.run(t, "off")

			if got := exitStatus(t, err); got != 1 {
				t.Errorf("dev/machine-metrics.sh off exited %d although the timer step failed, want 1: %s (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
					got, tc.why, stdout, stderr)
			}

			if strings.Contains(stdout+stderr, machineMetricsStatusOff+" - ") {
				t.Errorf("dev/machine-metrics.sh off printed the line %q although go-build-cache-size.timer was not disabled: that line reports the whole run as applied (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
					machineMetricsStatusOff+" - ", stdout, stderr)
			}

			if line, ok := machineMetricsSaysWhatApplied(stdout + stderr); !ok {
				t.Errorf("dev/machine-metrics.sh off's output holds no line saying what did apply after the timer step failed: %s, and the maintainer has to read that the setting and the configuration are installed and what became of otelcol, before reading what to fix (PR #768, PRD #646 M3, fix round F4)\nstdout: %s\nstderr: %s",
					tc.why, stdout, stderr)
			} else if strings.Contains(line, telemetryKeyFileMarker) {
				t.Errorf("dev/machine-metrics.sh off's line %q holds the key file's content: the script only tests that the file exists (CLAUDE.md rule 3)", line)
			}

			if got := strings.TrimSpace(fileContent(t, h.setting)); got != "off" {
				t.Errorf("dev/machine-metrics.sh off left the setting file holding %q although it applied the setting before the timer step: %s (PR #768, PRD #646 M3, fix round F4)",
					got, tc.why)
			}

			live := machineMetricsLiveConfig(t, h.config, tc.why)

			if diff := cmp.Diff(machineMetricsRenderedConfig(t, readRepoFile(t, otelcolConfigPath), false), live); diff != "" {
				t.Errorf("dev/machine-metrics.sh off's live configuration after the timer step failed (-want +got):\n%s\nThe configuration is installed before the timer is touched, and a failed timer step leaves it in place (PR #768, PRD #646 M3, fix round F4)",
					diff)
			}
		})
	}
}

// TestMachineMetricsScriptSaysTheTimerWasNotAppliedWhenTheCollectorFails pins the line the two Collector failures
// print (PR #768, PRD #646 M3, fix round F3, reviewer N2): when the restart fails, or the Collector starts and exits
// within the wait, the run stops before the timer's step, so `go-build-cache-size.timer` is still where the run found
// it. The failure line says so with the same `not applied: the timer` the timer's own failure uses, so a maintainer
// who reads a failed run knows which parts of the machine metrics did and did not change without asking for the
// state a second time.
func TestMachineMetricsScriptSaysTheTimerWasNotAppliedWhenTheCollectorFails(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// env is the fake's switch that makes the Collector step fail.
		env map[string]string
		why string
	}{
		{
			name: "the restart fails",
			env:  map[string]string{telemetryRestartFailEnv: "1"},
			why:  "systemd could not start the unit at all, so the run stops right there and never reaches the timer",
		},
		{
			name: "the Collector did not stay up",
			env:  map[string]string{telemetryCollectorDownEnv: "1"},
			why:  "the unit started and exited within the wait, which the run reports after the restart and before the timer",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)
			h.writeSetting(t, "on\n")
			h.writeKeyFile(t)
			h.extraEnv = tc.env

			stdout, stderr, err := h.run(t, "off")

			if got := exitStatus(t, err); got != 1 {
				t.Errorf("dev/machine-metrics.sh off exited %d although the Collector step failed, want 1: %s (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
					got, tc.why, stdout, stderr)
			}

			if !strings.Contains(stdout+stderr, machineMetricsTimerNotApplied) {
				t.Errorf("dev/machine-metrics.sh off's output does not say %q: %s, so the maintainer reads a failure of the Collector without reading that go-build-cache-size.timer still has its former state - the line the timer's own failure carries (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
					machineMetricsTimerNotApplied, tc.why, stdout, stderr)
			}

			if !strings.Contains(stdout+stderr, telemetryJournalHint) {
				t.Errorf("dev/machine-metrics.sh off's output does not name %q, so the maintainer reads no place to look for what the Collector said: %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					telemetryJournalHint, tc.why, stdout, stderr)
			}

			if strings.Contains(stdout+stderr, machineMetricsStatusOff+" - ") {
				t.Errorf("dev/machine-metrics.sh off printed the line %q although the Collector step failed: that line reports the whole run as applied (PR #768, PRD #646 M3, fix round F3)\nstdout: %s\nstderr: %s",
					machineMetricsStatusOff+" - ", stdout, stderr)
			}
		})
	}
}

// TestMachineMetricsProvisioningNamesFlocksOwnFailure pins the boot's own refusal when flock(1) fails itself (issue
// #771, PR #768, PRD #646 M3, fix round F4): the provisioning takes the writers' lock around the live configuration,
// and a flock(1) that exits anything but 1 - not installed at all, a descriptor it holds no lock on - is no
// overlapping run. The boot names the lock and flock's own failure with the status it exited, promises that the live
// configuration is not installed, and exits 1, so nothing after the lock runs. The block runs as a boot runs it, with
// only the lock's path moved into a sandbox and a fake flock(1) that exits 2.
func TestMachineMetricsProvisioningNamesFlocksOwnFailure(t *testing.T) {
	t.Parallel()

	block := machineMetricsProvisioningLockBlock(t, readRepoFile(t, limaTemplateRepoPath))
	h := newMachineMetricsHarness(t)
	writeOtelcolFakeFlock(t, h.bin, 2)

	// chown and chmod are the boot's, which runs as root on the VM's lock file: an unprivileged run cannot change
	// the ownership of the harness's own file, so the sandbox's two are fakes that succeed and change nothing.
	for _, tool := range []string{"chown", "chmod"} {
		writeFileMode(t, filepath.Join(h.bin, tool), []byte("#!/bin/sh\nexit 0\n"), 0o700)
	}

	// The boot locks the VM's own file: the run is given the harness's copy, which exists here as it does in the VM,
	// so the block creates nothing and opens it as the boot does.
	const bootLock = "/etc/shift2eu/otelcol.lock"

	substituted := make([]string, 0, len(block))

	for _, line := range block {
		substituted = append(substituted, strings.ReplaceAll(line, bootLock, h.lock))
	}

	if left := machineMetricsUnsubstitutedPaths(substituted); len(left) > 0 {
		t.Fatalf("the provisioning's lock block still names the VM's own %v after the sandbox substituted it, so this case would take a lock on this machine instead of the harness's: substitute it in the case (issue #771)\n%s",
			left, strings.Join(substituted, "\n"))
	}

	before := fileContent(t, h.config)

	cmd := exec.Command("sh", "-eu", "-c", strings.Join(substituted, "\n")+"\n")
	cmd.Dir = h.home
	cmd.Env = envList(h.env())

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	if got := exitStatus(t, err); got != 1 {
		t.Errorf("the provisioning's lock block exited %d although flock(1) failed with exit 2, want 1: a boot that took no lock installs no live configuration and says so, instead of writing into a run that may be rendering one (PR #768, PRD #646 M3, fix round F4, issue #771)\nstdout:\n%s\nstderr:\n%s",
			got, stdout.String(), stderr.String())
	}

	if lines := nonEmptyLines(stderr.String()); lines != 1 {
		t.Errorf("the provisioning printed %d non-empty line(s) on stderr although flock(1) failed with exit 2, want exactly one: the refusal is one line naming the lock and flock's own failure, and further lines bury what a re-provision has to report (PR #768, PRD #646 M3, fix round F4, issue #771)\nstdout:\n%s\nstderr:\n%s",
			lines, stdout.String(), stderr.String())
	}

	for _, want := range []struct{ fragment, why string }{
		{fragment: h.lock, why: "the lock the boot could not take, so the maintainer knows which file is locked"},
		{fragment: otelcolLockFlockFailure + "2)", why: "flock's own failure and the status it exited, which is what the maintainer has to read to fix the boot instead of waiting for another run"},
		{fragment: "the live configuration is not installed", why: "what the refusal left undone, so the warning is no half-applied boot"},
	} {
		if !strings.Contains(stderr.String(), want.fragment) {
			t.Errorf("the provisioning's stderr does not say %q although flock(1) failed with exit 2 (%s) (PR #768, PRD #646 M3, fix round F4, issue #771)\nstdout:\n%s\nstderr:\n%s",
				want.fragment, want.why, stdout.String(), stderr.String())
		}
	}

	if strings.Contains(stderr.String(), otelcolLockBusy) {
		t.Errorf("the provisioning's stderr says %q although flock(1) failed with exit 2: %q is the line another run's lock gets, and no other run is what kept this boot from writing (PR #768, PRD #646 M3, fix round F4, issue #771)\nstderr:\n%s",
			otelcolLockBusy, otelcolLockBusy, stderr.String())
	}

	if got := fileContent(t, h.config); got != before {
		t.Errorf("the provisioning's lock block rewrote the live configuration although flock(1) failed with exit 2 (PR #768, PRD #646 M3, fix round F4, issue #771)\nwas:\n%s\nis now:\n%s",
			before, got)
	}

	for _, call := range otelcolSystemctlCalls(h.calls(t)) {
		t.Errorf("the provisioning ran `systemctl %v` although flock(1) failed with exit 2: the boot stops at the lock, before it reads the setting, renders a configuration or asks systemd for anything (PR #768, PRD #646 M3, fix round F4, issue #771)\nrecorded calls: %v",
			call.args, h.calls(t))
	}
}

// TestMachineMetricsProvisioningInstallsNoConfigWithHostmetricsWhenTheRenderFails pins the provisioning's half of
// the agreement with the telemetry switch (PR #768, PRD #646 M3, fix round F5): with the setting `off` and a template
// whose metrics pipeline line changed shape, a boot must install no configuration that still sends the machine
// metrics. The provisioning renders the live configuration through the same sed as the two scripts; when it changes
// nothing, the boot leaves the previous live configuration as it is and warns that the telemetry switch refuses
// until dev/otelcol.yaml has the line again, which is what the switch's own refusal test pins. Before the fix it
// installed the template with hostmetrics and warned that the machine metrics stay on, while the switch then refused
// that template and took all telemetry off.
//
// This test runs the block that chooses the configuration, as a boot runs it, rather than checking that its install
// is guarded: the render, the warning and the install are one decision, and a static check of the guard would pin
// the shape of the code instead of what a re-provision leaves in /etc/shift2eu. It runs the block's own lines with
// only its fixed paths moved into a sandbox, and with a fake install that drops the ownership an unprivileged run may
// not set.
func TestMachineMetricsProvisioningInstallsNoConfigWithHostmetricsWhenTheRenderFails(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, otelcolConfigPath)

	cases := []struct {
		name string
		// template is what the provisioning's heredoc writes into the VM, which its live configuration is rendered
		// from.
		template string
		// hostmetrics says whether the live configuration a boot installs keeps the machine metrics, and unchanged
		// that the previous live configuration has to stay byte for byte.
		hostmetrics bool
		unchanged   bool
		why         string
	}{
		{
			name:     "the template holds the machine metrics' line",
			template: template,
			why:      "off renders the template without the hostmetrics receiver, and that is what a boot installs",
		},
		{
			name:      "the template's receivers line changed shape",
			template:  machineMetricsTemplateWithHostmetricsFirst(t, template),
			unchanged: true,
			why:       "a template whose metrics pipeline line the render cannot rewrite is no configuration for off: installing it as it is sends the machine metrics the setting turns off, and the telemetry switch refuses that template, so a boot installs nothing and says why",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newMachineMetricsHarness(t)
			h.writeSetting(t, "off\n")
			writeFileMode(t, h.template, []byte(tc.template), 0o644)

			before := fileContent(t, h.config)

			block := machineMetricsProvisioningLiveConfigBlock(t, readRepoFile(t, limaTemplateRepoPath))

			stdout, stderr, err := machineMetricsProvisioningLiveConfig(t, h, block)
			if err != nil {
				t.Fatalf("the provisioning block that chooses the live configuration exited non-zero: %v. A boot's provisioning runs under `set -eu`, so the block may not fail whatever the template holds: %s (PR #768, PRD #646 M3, fix round F5)\nblock:\n%s\nstdout:\n%s\nstderr:\n%s",
					err, tc.why, strings.Join(block, "\n"), stdout, stderr)
			}

			if tc.unchanged {
				if got := fileContent(t, h.config); got != before {
					t.Errorf("the provisioning rewrote the live configuration (%d bytes before, %d after) although the setting is off and the template cannot be rendered without the machine metrics: it has to leave the previous configuration, or none, in place: %s (PR #768, PRD #646 M3, fix round F5)\nfirst line now: %q",
						len(before), len(got), tc.why, firstLineOf(got))
				}

				receivers := machineMetricsMetricsReceivers(t, h.config)
				if slices.Contains(receivers, otelcolHostmetricsReceiver) {
					t.Errorf("the live configuration's metrics pipeline holds the receivers %v after the boot, which still scrape the machine's metrics although the setting is off and the render could not remove them: an unrenderable template is no configuration for off, so a boot installs none (PR #768, PRD #646 M3, fix round F5)",
						receivers)
				}

				line, ok := machineMetricsProvisioningRefusalWarning(stderr)
				if !ok {
					t.Errorf("the provisioning says nothing about %s and the telemetry switch when the setting is off and the template cannot be rendered: %s. The boot has to warn that the switch refuses until dev/otelcol.yaml has the machine metrics' line again, which is what its own refusal test pins (PR #768, PRD #646 M3, fix round F5)\nstdout:\n%s\nstderr:\n%s",
						otelcolConfigPath, tc.why, stdout, stderr)
				} else if strings.Contains(line, telemetryKeyFileMarker) {
					t.Errorf("the provisioning's warning %q holds the key file's content: provisioning never reads the key (CLAUDE.md rule 3)", line)
				}

				return
			}

			live := machineMetricsLiveConfig(t, h.config, tc.why)

			if diff := cmp.Diff(machineMetricsRenderedConfig(t, template, tc.hostmetrics), live); diff != "" {
				t.Errorf("the provisioning installed the live configuration (-want +got):\n%s\nThe boot renders it from the template per the setting, as the two scripts do (PR #768, PRD #646 M3, fix round F5)",
					diff)
			}

			if line, ok := machineMetricsProvisioningRefusalWarning(stderr); ok {
				t.Errorf("the provisioning warns %q although the template holds the machine metrics' line and rendered: a warning nobody has to act on hides the one that matters (PR #768, PRD #646 M3, fix round F5)",
					line)
			}
		})
	}
}

// TestMachineMetricsProvisioningSaysThereIsNoLiveConfigAndValidatesNothing pins the other half of a boot with a
// template the render cannot rewrite (PR #768, PRD #646 M3, fix round F3, reviewer N3): a VM that has no live
// configuration yet - a fresh one, or one whose boot after the template changed shape installed none - has nothing for
// the setting to keep and nothing to validate. The boot says there is no live configuration, leaves the VM without
// one (the Collector stays off until dev/otelcol.yaml has the machine metrics' line again), and runs no `validate` on
// a file that is not there: the refusal a missing file causes reads like a broken configuration, and the maintainer
// is sent to fix a file the boot deliberately did not write.
//
// The first case runs the block that chooses the configuration, as TestMachineMetricsProvisioningInstallsNoConfigWith
// HostmetricsWhenTheRenderFails does, and then the provisioning's own validate of the live configuration together with
// the condition that guards it: the whole provisioning step cannot run here (it installs units and asks systemd), so
// the two parts are the one run a boot makes of them.
func TestMachineMetricsProvisioningSaysThereIsNoLiveConfigAndValidatesNothing(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)

	// The template whose metrics pipeline line the render cannot rewrite: the setting off is then no configuration to
	// install, and no live configuration is there to keep.
	unrenderable := machineMetricsTemplateWithHostmetricsFirst(t, readRepoFile(t, otelcolConfigPath))

	t.Run("no live configuration yet", func(t *testing.T) {
		t.Parallel()

		h := newMachineMetricsHarness(t)
		h.writeSetting(t, "off\n")
		writeFileMode(t, h.template, []byte(unrenderable), 0o644)

		if err := os.Remove(h.config); err != nil {
			t.Fatalf("remove the live configuration %s: %v: the case pins a VM that has no live configuration yet (PR #768, PRD #646 M3, fix round F3)", h.config, err)
		}

		block := machineMetricsProvisioningLiveConfigBlock(t, template)

		stdout, stderr, err := machineMetricsProvisioningLiveConfig(t, h, block)
		if err != nil {
			t.Fatalf("the provisioning block that chooses the live configuration exited non-zero on a VM with no live configuration and an unrenderable template: %v. A boot's provisioning runs under `set -eu`, so the block may not fail (PR #768, PRD #646 M3, fix round F3)\nblock:\n%s\nstdout:\n%s\nstderr:\n%s",
				err, strings.Join(block, "\n"), stdout, stderr)
		}

		if got := fileContent(t, h.config); got != "" {
			t.Errorf("the provisioning installed %q at the live configuration's path although the setting is off and the template cannot be rendered without the machine metrics: it installs none, and a boot leaves the VM without a live configuration until dev/otelcol.yaml has the line again (PR #768, PRD #646 M3, fix round F3)\nfirst line: %q",
				got, firstLineOf(got))
		}

		line, ok := machineMetricsNoLiveConfigLine(stdout+stderr, h.config)
		if !ok {
			t.Errorf("the provisioning says nothing about there being no live configuration when the setting is off and the template cannot be rendered: a VM without %s is told the previous one stays, which there is none of, and the Collector's later failure to start reads as a broken configuration rather than a missing one (PR #768, PRD #646 M3, fix round F3)\nstdout:\n%s\nstderr:\n%s",
				h.config, stdout, stderr)
		} else if strings.Contains(line, telemetryKeyFileMarker) {
			t.Errorf("the provisioning's line %q holds the key file's content: provisioning never reads the key (CLAUDE.md rule 3)", line)
		}

		// The provisioning's own validate of the live configuration: it has nothing to validate here, and a
		// missing file it validates reads as a configuration the Collector refuses.
		region, guarded := machineMetricsProvisioningValidateRegion(t, template)

		if !guarded {
			t.Errorf("%s's provisioning runs `runuser ... validate --config %s` with no condition on the live configuration's existence around it: on a VM that has none, the boot validates a file that is not there and reports the Collector refusing a configuration nobody wrote, while the setting keeps it off until dev/otelcol.yaml has the line again (PR #768, PRD #646 M3, fix round F3)\nprovisioning lines:\n%s",
				limaTemplateRepoPath, otelcolInstalledConfig, strings.Join(region, "\n"))
		}

		calls, output, runErr := machineMetricsProvisioningValidate(t, h, region, nil)
		if runErr != nil {
			t.Fatalf("the provisioning's validate of the live configuration, and what guards it, exited non-zero with no live configuration at %s: %v. The boot runs under `set -eu`, so a VM without a live configuration may not fail its provisioning (PR #768, PRD #646 M3, fix round F3)\nregion:\n%s\noutput:\n%s",
				h.config, runErr, strings.Join(region, "\n"), output)
		}

		for _, call := range calls {
			if slices.Contains(call.args, "validate") {
				t.Errorf("the provisioning ran `%s %v` with no live configuration at %s: it has nothing to validate, and a missing file's refusal is the line a broken configuration leaves (PR #768, PRD #646 M3, fix round F3)\nrecorded calls: %v",
					call.tool, call.args, h.config, calls)
			}
		}

		if strings.Contains(output, machineMetricsNotValidated) {
			t.Errorf("the provisioning says %q with no live configuration at %s: the boot installed none on purpose, so it warns about what to fix in dev/otelcol.yaml rather than about a configuration the Collector refused (PR #768, PRD #646 M3, fix round F3)\noutput:\n%s",
				machineMetricsNotValidated, h.config, output)
		}
	})

	t.Run("a live configuration is there", func(t *testing.T) {
		t.Parallel()

		// The same region with the live configuration in place: the validate still runs, and the Collector's refusal
		// of it is still what a boot reports - the condition added for a missing file is no removing of the check.
		h := newMachineMetricsHarness(t)

		region, _ := machineMetricsProvisioningValidateRegion(t, template)

		calls, output, err := machineMetricsProvisioningValidate(t, h, region, map[string]string{telemetryValidateFailEnv: "1"})
		if err != nil {
			t.Fatalf("the provisioning's validate of the live configuration exited non-zero although the Collector's fake only refuses the configuration: %v (PR #768, PRD #646 M3, fix round F3)\nregion:\n%s\noutput:\n%s",
				err, strings.Join(region, "\n"), output)
		}

		if !slices.ContainsFunc(calls, func(call telemetryRecordedCall) bool { return slices.Contains(call.args, "validate") }) {
			t.Errorf("the provisioning ran no `validate --config %s` although the live configuration is there: %s, so a boot no longer checks the Collector's configuration before the switch starts it (PR #768, PRD #646 M3, fix round F3)\nregion:\n%s\noutput:\n%s",
				h.config, "the check has to stay for a VM that has a live configuration", strings.Join(region, "\n"), output)
		}

		if !strings.Contains(output, machineMetricsNotValidated) {
			t.Errorf("the provisioning's output holds no %q although the Collector's fake refused the live configuration: the refusal is what a boot reports, and the condition that skips a missing file may not swallow it (PR #768, PRD #646 M3, fix round F3)\noutput:\n%s",
				machineMetricsNotValidated, output)
		}
	})
}

// TestMakeVMMachineMetrics pins the host side (PR #768, PRD #646 M3, decision: one command from the host clone):
// make vm-machine-metrics with no value runs the installed script's `status` in the VM, and `on` or `off` runs the
// same script with that argument - through limactl, as the other vm- targets reach the VM, so the tests' fake
// limactl records what the target sends and runs nothing.
func TestMakeVMMachineMetrics(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// values are make's arguments before the goal: the command-line variable, as the maintainer types it.
		values []string
		// wantArg is the argument the installed script has to be run with.
		wantArg string
	}{
		{name: "no value shows the setting", wantArg: "status"},
		{name: "on", values: []string{machineMetricsMakeVar + "=on"}, wantArg: "on"},
		{name: "off", values: []string{machineMetricsMakeVar + "=off"}, wantArg: "off"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)

			env := sb.baseEnv()
			env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"
			// Capture mode: the fake limactl records what the recipe sends and runs nothing, so no VM script of
			// this machine runs (the installed copy needs a VM and root).
			env["SHIFT2EU_TEST_LIMA_CAPTURE"] = filepath.Join(sb.root, "lima-capture")

			stdout, stderr, err := runMake(t, append(slices.Clone(tc.values), machineMetricsTarget), env)
			if err != nil {
				t.Fatalf("make %s %s: %v\nstdout: %s\nstderr: %s",
					strings.Join(tc.values, " "), machineMetricsTarget, err, stdout, stderr)
			}

			// The calls that run the installed script: one at least, whichever way the recipe checks that the installed
			// copy is there before it runs it.
			var sent []string

			for _, call := range invocations(sb.argvLogText(t), "limactl") {
				if joined := strings.Join(call, " "); strings.Contains(joined, machineMetricsInstalled) {
					sent = append(sent, joined)
				}
			}

			if len(sent) == 0 {
				t.Fatalf("make %s %s ran no limactl call naming %s: the target acts in the VM through limactl, as the other vm- targets do, and the VM runs the installed, root-owned copy of dev/machine-metrics.sh, never a file of the workspace an agent writes (PR #768, PRD #646 M3)\nrecorded calls: %v\nstdout: %s\nstderr: %s",
					strings.Join(tc.values, " "), machineMetricsTarget, machineMetricsInstalled, invocations(sb.argvLogText(t), "limactl"), stdout, stderr)
			}

			if !slices.ContainsFunc(sent, func(call string) bool { return wordIn(call, tc.wantArg) }) {
				t.Errorf("make %s %s ran the installed script as %q, which does not carry %q as an argument: the target runs it with `status` when no value is given, and with the value itself for on and off (PR #768, PRD #646 M3)\nrecorded calls: %v",
					strings.Join(tc.values, " "), machineMetricsTarget, sent, tc.wantArg, sent)
			}
		})
	}
}

// TestMakeVMMachineMetricsRefusesAnUnknownValue pins the refusal (PR #768, PRD #646 M3): a value that is neither
// `on` nor `off` - and no value at all is the status - stops the target before any limactl call, with one line
// saying what the variable may hold and that nothing was changed. The value reaches the VM's shell, so the check
// is what keeps a maintainer's typo from becoming a command or a setting the script does not know.
func TestMakeVMMachineMetricsRefusesAnUnknownValue(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"maybe", "ON", "off;id", "on off", "1", "On"} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)

			env := sb.baseEnv()
			env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"

			stdout, stderr, err := runMake(t, []string{machineMetricsMakeVar + "=" + value, machineMetricsTarget}, env)
			if err == nil {
				t.Errorf("make %s %s=%s exited 0: the value is neither on nor off and no empty value is the status, so the target has to refuse it before limactl runs (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					machineMetricsTarget, machineMetricsMakeVar, value, stdout, stderr)
			}

			if !strings.Contains(stderr, machineMetricsRefusal) {
				t.Errorf("make %s %s=%s does not say %q on stderr, so the maintainer cannot tell what the variable may hold nor that nothing was changed (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					machineMetricsTarget, machineMetricsMakeVar, value, machineMetricsRefusal, stdout, stderr)
			}

			if recorded := sb.argvLogText(t); strings.Contains(recorded, "tool=") {
				t.Errorf("make %s %s=%s ran a command although the value is refused first: a refused run reaches no limactl, so the value never becomes anything in the VM (PR #768, PRD #646 M3)\nrecorded commands:\n%s",
					machineMetricsTarget, machineMetricsMakeVar, value, recorded)
			}
		})
	}
}

// TestMakefileDocumentsAndGatesTheMachineMetricsTarget pins the Makefile's half of the interface (PR #768, PRD
// #646 M3): the target is declared with a help line, it is .PHONY, it is one of the host targets the Makefile
// refuses anywhere in the workspace (its recipe runs limactl on the Mac, issue #227), and its recipe names the
// installed script and the refusal rather than a path of the workspace.
func TestMakefileDocumentsAndGatesTheMachineMetricsTarget(t *testing.T) {
	t.Parallel()

	body := readRepoFile(t, makefilePath)

	declaration, found := "", false

	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, machineMetricsTarget+":") {
			declaration, found = line, true

			break
		}
	}

	if !found {
		t.Fatalf("%s declares no %s target, so the maintainer has no command that switches the VM's machine metrics (PR #768, PRD #646 M3)", makefilePath, machineMetricsTarget)
	}

	help, hasHelp := strings.CutPrefix(declaration, machineMetricsTarget+": ## ")
	if !hasHelp || strings.TrimSpace(help) == "" {
		t.Errorf("%s declares %s as %q, which carries no `## ` help paragraph: the target has to show up in make's help beside the other vm- targets, or the maintainer has to know it exists (PR #768, PRD #646 M3)",
			makefilePath, machineMetricsTarget, declaration)
	}

	if !slices.Contains(makefilePhonyTargets(body), machineMetricsTarget) {
		t.Errorf("%s: no .PHONY declaration names %s, so a file or directory of that name would hide the target and the switch would silently not run (PR #768, PRD #646 M3)",
			makefilePath, machineMetricsTarget)
	}

	if !slices.Contains(makefileAssignmentWords(t, body, "HOST_TARGETS"), machineMetricsTarget) {
		t.Errorf("%s: HOST_TARGETS does not name %s, so make does not refuse it from anywhere in the workspace although its recipe runs limactl on the Mac: it must run from the host clone, as every vm- target does (issue #227, PR #768)",
			makefilePath, machineMetricsTarget)
	}

	recipe, ok := makeRecipes(t, body)[machineMetricsTarget]
	if !ok || strings.TrimSpace(recipe) == "" {
		t.Fatalf("%s's %s holds no recipe, so the target runs nothing (PR #768, PRD #646 M3)", makefilePath, machineMetricsTarget)
	}

	for _, want := range []struct{ fragment, why string }{
		{fragment: machineMetricsInstalled, why: "the installed, root-owned copy of dev/machine-metrics.sh the VM runs"},
		{fragment: machineMetricsMakeVar, why: "the variable the maintainer sets"},
		{fragment: "must be on or off", why: "the refusal that stops every other value before limactl runs"},
	} {
		if !strings.Contains(recipe, want.fragment) {
			t.Errorf("%s's %s recipe does not name %q (%s): %s (PR #768, PRD #646 M3)\n%s",
				makefilePath, machineMetricsTarget, want.fragment, want.why, "the target runs the installed script with the value the maintainer gave, and refuses the rest", recipe)
		}
	}
}

// TestMachineMetricsScriptsShareTheRenderingFunctions pins the one implementation of the setting's reading and the
// configuration's render (PR #768, PRD #646 M3): dev/machine-metrics.sh and dev/telemetry-switch.sh each carry
// machine_metrics_setting and render_otelcol_config, and the two copies have to be identical, as the comment above
// each one asks. The telemetry switch is the other reader of the setting a make vm-machine-metrics run recorded and
// renders the live configuration from the same template, so a copy that read the file another way or rendered
// another configuration would have one path install what the other would not - and provisioning, which carries the
// same sed, a third.
func TestMachineMetricsScriptsShareTheRenderingFunctions(t *testing.T) {
	t.Parallel()

	for _, function := range []string{"machine_metrics_setting", "render_otelcol_config"} {
		t.Run(function, func(t *testing.T) {
			t.Parallel()

			want := shellFunction(t, readRepoFile(t, otelcolSwitchRepoPath), otelcolSwitchRepoPath, function)

			got := shellFunction(t, readRepoFile(t, machineMetricsScriptPath), machineMetricsScriptPath, function)

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("%s's %s() and %s's are not the same function (-want +got):\n%s\nThe two scripts share the setting's reading and the rendering, and the telemetry switch applies the setting make vm-machine-metrics recorded: a copy that drifts makes one path read or render what the other would not, so the machine metrics can come back at the next deck-restart or re-provision the maintainer did not ask for (PR #768, PRD #646 M3)",
					otelcolSwitchRepoPath, function, machineMetricsScriptPath, diff)
			}
		})
	}
}

// TestMachineMetricsRenderIsTheSameInTheScriptsAndTheProvisioning pins the one source of the Collector's
// configuration at its third copy (PR #768, PRD #646 M3): the render is one `sed` - in render_otelcol_config in
// dev/machine-metrics.sh and dev/telemetry-switch.sh, whose bodies another test holds identical, and in
// dev/lima.yaml's provisioning, which writes the live configuration of every boot and every re-provision. The
// three have to be the same expression, and running it on dev/otelcol.yaml has to give the `off` configuration:
// the metrics pipeline's receivers without hostmetrics and every other pipeline, receiver, processor and exporter
// as the template has it.
func TestMachineMetricsRenderIsTheSameInTheScriptsAndTheProvisioning(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, otelcolConfigPath)

	provisioning, found := machineMetricsProvisioningRender(t, readRepoFile(t, limaTemplateRepoPath))
	if !found {
		t.Fatalf("%s's provisioning renders no Collector configuration with sed, so a boot or a re-provision installs the template itself and a VM whose machine metrics are off gets the hostmetrics receiver back (PR #768, PRD #646 M3)",
			limaTemplateRepoPath)
	}

	renderers := []struct{ name, where, expression string }{
		{
			name:       otelcolSwitchRepoPath,
			where:      otelcolSwitchRepoPath,
			expression: shellSedExpression(t, shellFunction(t, readRepoFile(t, otelcolSwitchRepoPath), otelcolSwitchRepoPath, "render_otelcol_config"), otelcolSwitchRepoPath),
		},
		{
			name:       machineMetricsScriptPath,
			where:      machineMetricsScriptPath,
			expression: shellSedExpression(t, shellFunction(t, readRepoFile(t, machineMetricsScriptPath), machineMetricsScriptPath, "render_otelcol_config"), machineMetricsScriptPath),
		},
		{name: "dev/lima.yaml's provisioning", where: limaTemplateRepoPath, expression: shellSedExpression(t, provisioning, limaTemplateRepoPath)},
	}

	t.Run("the same expression", func(t *testing.T) {
		t.Parallel()

		want := renderers[0].expression

		for _, renderer := range renderers[1:] {
			if diff := cmp.Diff(want, renderer.expression); diff != "" {
				t.Errorf("%s's render and %s's hold different sed expressions (-want +got):\n%s\nThe switch, the make target and a boot all write the live configuration from dev/otelcol.yaml, so one expression is what keeps a re-provision from undoing the setting a make vm-machine-metrics run applied (PR #768, PRD #646 M3)",
					renderers[0].where, renderer.where, diff)
			}
		}
	})

	t.Run("the same configuration", func(t *testing.T) {
		t.Parallel()

		// The configuration `off` has to leave: dev/otelcol.yaml's own document with hostmetrics taken out of the
		// metrics pipeline's receivers, which is what the scripts' runs are held to as well.
		want := machineMetricsRenderedConfig(t, template, false)

		for _, renderer := range renderers {
			cmd := exec.Command("sed", renderer.expression, filepath.Join(moduleRoot, otelcolConfigPath))

			out, err := cmd.Output()
			if err != nil {
				t.Errorf("%s's expression %q did not run on %s: %v\nA render the Collector's configuration is written by cannot fail on the template the VM installs (PR #768, PRD #646 M3)",
					renderer.where, renderer.expression, otelcolConfigPath, err)

				continue
			}

			got, decodeErr := otelcolDecode(string(out))
			if decodeErr != nil {
				t.Errorf("%s's expression %q renders no configuration the tests can read from %s: %v\n%s (PR #768, PRD #646 M3)",
					renderer.where, renderer.expression, otelcolConfigPath, decodeErr, string(out))

				continue
			}

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("%s's render of %s is not the configuration `off` installs (-want +got):\n%s\n`off` removes hostmetrics from service.pipelines.metrics.receivers alone: every other pipeline, receiver, processor and exporter has to stay as the template has it, or a re-provision changes the Collector's configuration in ways the switch's own tests never see (PR #768, PRD #646 M3)",
					renderer.where, otelcolConfigPath, diff)
			}
		}
	})
}

// machineMetricsProvisioningRender returns the one line of dev/lima.yaml's provisioning that renders the live
// Collector configuration with sed - the line holding both `sed '` and the hostmetrics receiver's name - and
// whether the provisioning holds it. The heredocs' bodies are left out: the two scripts the template installs carry
// their own copies, which the other tests hold.
func machineMetricsProvisioningRender(t *testing.T, template string) (string, bool) {
	t.Helper()

	var found []string

	for _, line := range limaProvisionShellLines(t, template, provisionScript{}) {
		if strings.Contains(line, "sed '") && strings.Contains(line, otelcolHostmetricsReceiver) {
			found = append(found, line)
		}
	}

	switch len(found) {
	case 0:
		return "", false
	case 1:
		return found[0], true
	default:
		t.Fatalf("%s's provisioning holds %d lines that render the Collector's configuration with sed and name %s, want exactly one: this test can no longer tell which render a boot installs (PR #768, PRD #646 M3)\n%s",
			limaTemplateRepoPath, len(found), otelcolHostmetricsReceiver, strings.Join(found, "\n"))

		return "", false
	}
}

// shellFunction returns the text of one top-level shell function of a script, as where names it for the test's
// messages: its `name() {` line and every line down to the closing brace in the first column. The two scripts carry
// the setting's reading and the render as one function each, and the bodies are what has to stay identical.
func shellFunction(t *testing.T, script, where, name string) string {
	t.Helper()

	lines := strings.Split(script, "\n")

	start := slices.Index(lines, name+"() {")
	if start < 0 {
		t.Fatalf("%s declares no top-level %s() { function: the two scripts share the setting's reading and the render, so a script without that function cannot be held to the other (PR #768, PRD #646 M3)",
			where, name)
	}

	for i := start + 1; i < len(lines); i++ {
		if lines[i] == "}" {
			return strings.Join(lines[start:i+1], "\n")
		}
	}

	t.Fatalf("%s's %s() at line %d has no closing brace in the first column, so this test cannot read its body (PR #768, PRD #646 M3)",
		where, name, start+1)

	return ""
}

// shellSedExpression returns the expression of the first `sed '<expression>'` of text, which is how the two scripts'
// render_otelcol_config and the provisioning pass it: single-quoted, so it holds no expansion and no quoting of the
// template it reads.
func shellSedExpression(t *testing.T, text, where string) string {
	t.Helper()

	const opener = "sed '"

	anchor := strings.Index(text, opener)
	if anchor < 0 {
		t.Fatalf("%s holds no `sed '<expression>'` where the render is expected, so this test reads no expression and pins nothing: %s (PR #768, PRD #646 M3)",
			where, text)
	}

	rest := text[anchor+len(opener):]

	end := strings.Index(rest, "'")
	if end < 0 {
		t.Fatalf("%s's `sed '` is not closed by a `'`, so a shell reads the rest of the line as the expression: %s (PR #768, PRD #646 M3)",
			where, text)
	}

	expression := rest[:end]
	if strings.TrimSpace(expression) == "" {
		t.Fatalf("%s's sed expression is empty, so the render writes the template unchanged (PR #768, PRD #646 M3)", where)
	}

	return expression
}

// machineMetricsTemplateWithHostmetricsFirst returns a template whose metrics pipeline names the same receivers in
// another order: the render, which rewrites the one line with hostmetrics last, changes nothing in it, so a boot faces
// a template it cannot render for `off` while the receiver the setting turns off is still in the pipeline - the case
// in which installing the template as it is sends what the maintainer turned off.
func machineMetricsTemplateWithHostmetricsFirst(t *testing.T, template string) string {
	t.Helper()

	reordered := `"receivers": ["hostmetrics", "otlp"],`

	changed := strings.Replace(template, machineMetricsReceiversLine, reordered, 1)
	if changed == template {
		t.Fatalf("%s holds no %q line, the one line the render rewrites: a template without it cannot pin what a boot does when the render changes nothing (PR #768, PRD #646 M3)",
			otelcolConfigPath, machineMetricsReceiversLine)
	}

	return changed
}

// machineMetricsTemplateWithoutTheReceiversLine returns a template shaped like dev/otelcol.yaml but without the one
// line `off` rewrites - the metrics pipeline's `"receivers": ["otlp", "hostmetrics"],` - so a render that finds no
// line to change has to fail instead of installing the template as the configuration without the machine metrics.
func machineMetricsTemplateWithoutTheReceiversLine(t *testing.T, template string) string {
	t.Helper()

	without := strings.Replace(template, machineMetricsReceiversLine, machineMetricsReceiversLineWithoutHostmetrics, 1)
	if without == template {
		t.Fatalf("%s holds no %q line, the one line `off` rewrites: a template without it cannot pin what the render does when it is missing (PR #768, PRD #646 M3)",
			otelcolConfigPath, machineMetricsReceiversLine)
	}

	return without
}

// machineMetricsRenderedConfig returns the configuration the switch has to install: the template with the machine
// metrics kept or removed from the metrics pipeline, and every other pipeline, receiver, processor and exporter as
// the template has it. It fails the test when the template holds no hostmetrics receiver to remove, or no metrics
// pipeline to remove it from, as those are what the checks of dev/otelcol.yaml pin elsewhere.
func machineMetricsRenderedConfig(t *testing.T, template string, hostmetrics bool) map[string]any {
	t.Helper()

	cfg, err := otelcolDecode(template)
	if err != nil {
		t.Fatalf("the template is no JSON document, which is the shape the tests read it in and valid YAML the Collector loads: %v", err)
	}

	pipeline := otelcolObject(otelcolObject(otelcolObject(cfg["service"])["pipelines"])["metrics"])
	receivers := otelcolStrings(pipeline["receivers"])

	if !slices.Contains(receivers, otelcolHostmetricsReceiver) {
		t.Fatalf("the template's metrics pipeline holds the receivers %v, of which %s is none: the machine metrics are what the switch removes, so a template without them pins nothing",
			receivers, otelcolHostmetricsReceiver)
	}

	if hostmetrics {
		return cfg
	}

	kept := make([]any, 0, len(receivers))

	for _, receiver := range receivers {
		if receiver == otelcolHostmetricsReceiver {
			continue
		}

		kept = append(kept, receiver)
	}

	pipeline["receivers"] = kept

	return cfg
}

// machineMetricsFakeInstall stands in for install when the provisioning block runs as the tests' unprivileged user:
// it drops the -o and -g ownership, which only root may set, and runs the real install with the -d and -m the line
// asked for, so the file the block installs is the one the tests read. The absolute path keeps it from reaching
// itself, and the fake sudo's own `exec install` (which resolves through PATH) never meets it: the block runs with a
// PATH of its own.
const machineMetricsFakeInstall = `#!/bin/sh
mode= src= dst= directory=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o | -g | --owner | --group) shift 2 ;;
    -o* | -g* | --owner=* | --group=*) shift ;;
    -m) mode=$2; shift 2 ;;
    -m*) mode=${1#-m}; shift ;;
    -d) directory=1; shift ;;
    --) shift ;;
    *) if [ -z "${src}" ]; then src=$1; else dst=$1; fi; shift ;;
  esac
done
if [ "${directory}" = 1 ]; then exec /usr/bin/install -d "${src}"; fi
if [ -n "${mode}" ]; then exec /usr/bin/install -m "${mode}" "${src}" "${dst}"; fi
exec /usr/bin/install "${src}" "${dst}"
`

// firstLineOf returns the first line of text, for a failure message about a file the test never wants to print
// whole.
func firstLineOf(text string) string {
	line, _, _ := strings.Cut(text, "\n")

	return line
}

// machineMetricsMetricsReceivers returns the receivers of a configuration's metrics pipeline, and fails the test
// when the file is no document the tests can read.
func machineMetricsMetricsReceivers(t *testing.T, path string) []string {
	t.Helper()

	cfg := machineMetricsLiveConfig(t, path, "the live configuration's metrics pipeline")

	return otelcolStrings(otelcolObject(otelcolObject(otelcolObject(cfg["service"])["pipelines"])["metrics"])["receivers"])
}

// shellCodeLines returns the code lines of a shell script: neither blank nor a comment. A comment that describes an
// install site is text about the code and not the staging the tests hold.
func shellCodeLines(script string) []string {
	var lines []string

	for _, line := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		lines = append(lines, trimmed)
	}

	return lines
}

// machineMetricsLiveConfig returns the configuration at path as the tests compare it, and fails the test when the
// file is not there or is no document they can read.
func machineMetricsLiveConfig(t *testing.T, path, why string) map[string]any {
	t.Helper()

	body := fileContent(t, path)

	cfg, err := otelcolDecode(body)
	if err != nil {
		t.Fatalf("there is no configuration the tests can read at %s: %v. %s (PR #768, PRD #646 M3)\n%s",
			path, err, why, body)
	}

	return cfg
}

// machineMetricsCollectorStatusCheckedAt returns where in the run the script asked the system manager whether the
// Collector is still active - `is-active` on otelcol.service, through sudo - and -1 when it never did.
func machineMetricsCollectorStatusCheckedAt(calls []telemetryRecordedCall) int {
	for i, call := range calls {
		if !slices.Contains(call.args, "is-active") {
			continue
		}

		if slices.Contains(call.args, telemetryCollectorUnit) || slices.Contains(call.args, telemetryCollectorUnit+".service") {
			return i
		}
	}

	return -1
}

// machineMetricsNamingAt returns where in the run the first recorded call names path in its argv - the write that
// installs it or the move that puts it in place - and -1 when no call names it.
func machineMetricsNamingAt(calls []telemetryRecordedCall, path string) int {
	for i, call := range calls {
		if slices.ContainsFunc(call.args, func(arg string) bool { return strings.Contains(arg, path) }) {
			return i
		}
	}

	return -1
}

// machineMetricsSaysRunAgain returns the line that tells the maintainer the setting is recorded, the live
// configuration is unchanged, and to run the command again: the line names the setting and the configuration - by
// their paths or their words - and says to run again. It fails the test's expectation when there is no such line,
// so a run that leaves the two files disagreeing says what to do about it.
func machineMetricsSaysRunAgain(output string) (string, bool) {
	return machineMetricsAppliedLine(output, func(lower, _ string) bool {
		return strings.Contains(lower, "again") &&
			(strings.Contains(lower, "setting") || strings.Contains(lower, machineMetricsSettingPath)) &&
			(strings.Contains(lower, "config") || strings.Contains(lower, otelcolInstalledConfig))
	})
}

// machineMetricsSaysWhatApplied returns the line that says what a failed timer step left: the setting, the live
// configuration and what became of otelcol - restarted or not - so the maintainer reads the VM's state without a
// second command.
func machineMetricsSaysWhatApplied(output string) (string, bool) {
	return machineMetricsAppliedLine(output, func(lower, _ string) bool {
		return strings.Contains(lower, "setting") && strings.Contains(lower, "config") && strings.Contains(lower, telemetryCollectorUnit)
	})
}

// machineMetricsAppliedLine returns the first line of output that matches, with the line and the line lower-cased,
// and whether there is one.
func machineMetricsAppliedLine(output string, matches func(lower, line string) bool) (string, bool) {
	for _, line := range strings.Split(output, "\n") {
		if line == "" {
			continue
		}

		if matches(strings.ToLower(line), line) {
			return line, true
		}
	}

	return "", false
}

// machineMetricsNamesLiveConfig reports whether the line names the live configuration, through one of the script's
// own spellings or the path the VM installs it at.
func machineMetricsNamesLiveConfig(line string) bool {
	return strings.Contains(line, "${otelcol_config}") ||
		strings.Contains(line, "${"+telemetryCollectorConfigEnv) ||
		strings.Contains(line, otelcolInstalledConfig)
}

// provisionCodeLines returns the code lines of one provisioning script, without the comments and without the
// heredocs' bodies: what the provisioning runs, as opposed to the files it installs, whose own text other tests
// read and run.
func provisionCodeLines(script provisionScript) []string {
	var lines []string

	marker := ""

	for _, line := range script.script {
		trimmed := strings.TrimSpace(line)

		if marker != "" {
			if trimmed == marker {
				marker = ""
			}

			continue
		}

		if at := strings.Index(trimmed, "<<'"); at >= 0 {
			if end := strings.Index(trimmed[at+3:], "'"); end >= 0 {
				marker = trimmed[at+3 : at+3+end]
			}
		}

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		lines = append(lines, trimmed)
	}

	return lines
}

// provisionBlockDepthDelta returns how much one provisioning line changes the `if`/`case`/`while`/`for` nesting a
// block reader tracks: +1 for the line that opens one, -1 for the line that closes it, 0 for every other line. The
// block a call reads has to end with every one of them closed, or the shell reads an unfinished block.
func provisionBlockDepthDelta(line string) int {
	first := line

	if at := strings.IndexAny(line, " \t;"); at >= 0 {
		first = line[:at]
	}

	switch first {
	case "if", "case", "while", "for":
		return 1
	case "fi", "done", "esac":
		return -1
	}

	return 0
}

// machineMetricsProvisioningLiveConfigBlock returns the provisioning lines that read the machine-metrics setting and
// choose the Collector configuration a boot installs: from the assignment that starts the setting at its default down
// to the move that puts the live configuration in place, with every `if`/`case` those lines open closed. The heredocs'
// bodies are left out: the two scripts the template installs carry their own copies, which other tests hold.
func machineMetricsProvisioningLiveConfigBlock(t *testing.T, template string) []string {
	t.Helper()

	for _, script := range provisionScripts(t, template) {
		lines := provisionCodeLines(script)

		renderAt := slices.IndexFunc(lines, func(line string) bool {
			return strings.Contains(line, "sed '") && strings.Contains(line, otelcolHostmetricsReceiver)
		})
		if renderAt < 0 {
			continue
		}

		start := -1

		for i := renderAt; i >= 0; i-- {
			if strings.HasPrefix(lines[i], "machine_metrics=") {
				start = i

				break
			}
		}

		if start < 0 {
			t.Fatalf("%s's provisioning renders the live configuration with sed at %q but sets no `machine_metrics=` before it, so this test cannot read the block that chooses the configuration a boot installs (PR #768, PRD #646 M3)\n%s",
				limaTemplateRepoPath, lines[renderAt], strings.Join(lines, "\n"))
		}

		var block []string

		depth, moved := 0, false

		for i := start; i < len(lines); i++ {
			block = append(block, lines[i])

			depth += provisionBlockDepthDelta(lines[i])

			if strings.HasPrefix(lines[i], "mv ") && strings.Contains(lines[i], otelcolInstalledConfig) {
				moved = true
			}

			if moved && depth == 0 {
				return block
			}
		}

		t.Fatalf("%s's provisioning never moves a rendered configuration to %s inside the block that reads the machine-metrics setting, so this test reads no block a boot runs (PR #768, PRD #646 M3)\n%s",
			limaTemplateRepoPath, otelcolInstalledConfig, strings.Join(block, "\n"))
	}

	t.Fatalf("%s's provisioning holds no line that renders the Collector's configuration with sed and names %s, so a boot installs the template itself whatever the setting says (PR #768, PRD #646 M3)",
		limaTemplateRepoPath, otelcolHostmetricsReceiver)

	return nil
}

// machineMetricsProvisioningLockBlock returns the provisioning lines that take the writers' lock around the live
// configuration: the block that creates the lock file once, opens it for flock(1) and refuses the boot when another
// run holds it or flock itself fails (PR #768, PRD #646 M3, issue #771). The heredocs' bodies and the comments are
// left out, as the block's text is what a boot runs.
func machineMetricsProvisioningLockBlock(t *testing.T, template string) []string {
	t.Helper()

	const take = "flock -w 120 9"

	for _, script := range provisionScripts(t, template) {
		lines := provisionCodeLines(script)

		flockAt := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, take) })
		if flockAt < 0 {
			continue
		}

		start := -1

		for i := flockAt; i >= 0; i-- {
			if strings.HasPrefix(lines[i], "if [ ! -e ") {
				start = i

				break
			}
		}

		// The block's last if is the refusal, whose elif names flock's own status: the block ends at the fi that
		// closes it.
		end := -1

		refusal := slices.IndexFunc(lines[flockAt:], func(line string) bool {
			return strings.HasPrefix(line, "elif") && strings.Contains(line, "otelcol_flock_status")
		})
		if refusal >= 0 {
			for i := flockAt + refusal; i < len(lines); i++ {
				if lines[i] == "fi" {
					end = i

					break
				}
			}
		}

		if start < 0 || end < 0 {
			t.Fatalf("%s's provisioning takes the writers' lock with `%s` but this test cannot read the block it is in: want an `if [ ! -e <lock> ]` before it and the `fi` that closes the refusal after it (PR #768, PRD #646 M3, issue #771)\n%s",
				limaTemplateRepoPath, take, strings.Join(lines, "\n"))
		}

		return lines[start : end+1]
	}

	t.Fatalf("%s's provisioning holds no `%s`, so a boot takes no lock around the live configuration while make deck-restart and make vm-machine-metrics do (PR #768, PRD #646 M3, issue #771)",
		limaTemplateRepoPath, take)

	return nil
}

// machineMetricsProvisioningLiveConfig runs the block that chooses the live configuration as a boot runs it, in the
// sandbox: the block's fixed paths - the setting, the template the boot installed, the live configuration and the
// writers' lock - are the harness's, ${tmp} holds the template the provisioning's heredoc wrote, a fake install drops
// the ownership an unprivileged run may not set, and the block runs under `set -eu` as the provisioning script does.
// The block's text is otherwise as the template holds it.
func machineMetricsProvisioningLiveConfig(t *testing.T, h *machineMetricsHarness, block []string) (string, string, error) {
	t.Helper()

	provTmp := filepath.Join(h.root, "provisioning")
	provBin := filepath.Join(h.root, "provisioning-bin")

	for _, dir := range []string{provTmp, provBin} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}

	writeFileMode(t, filepath.Join(provBin, "install"), []byte(machineMetricsFakeInstall), 0o700)
	// The boot takes the writers' lock with util-linux's flock(1): the host's own where it has one, and the sandbox's fake
	// on a host without it (PR #768, PRD #646 M3, fix round F4).
	installOtelcolFlock(t, provBin)
	// The provisioning's own heredoc writes the template it installs to ${tmp}/otelcol.yaml before the block runs.
	writeFileMode(t, filepath.Join(provTmp, "otelcol.yaml"), []byte(fileContent(t, h.template)), 0o644)

	substituted := make([]string, 0, len(block))

	// The lock the boot takes (PR #768, PRD #646 M3, fix round F3): the block locks the harness's file, never
	// /etc/shift2eu's. Its default is the machine-metrics script's, which the boot installs and the switch reads too, so
	// it is looked up once for the whole block instead of once per line.
	lock, hasLock, err := otelcolLockDefaultIn(machineMetricsScriptPath)
	if err != nil {
		t.Fatalf("%s could not be read, so this sandbox cannot tell which lock the provisioning block takes: %v (PR #768, PRD #646 M3, fix round F3)",
			machineMetricsScriptPath, err)
	}

	for _, line := range block {
		line = strings.ReplaceAll(line, machineMetricsSettingPath, h.setting)
		line = strings.ReplaceAll(line, machineMetricsInstalledTemplate, h.template)
		line = strings.ReplaceAll(line, otelcolInstalledConfig, h.config)

		if hasLock {
			line = strings.ReplaceAll(line, lock, h.lock)
		}

		substituted = append(substituted, line)
	}

	// The block writes the live configuration and the template the boot installed, so every VM path in it has to be
	// the harness's: one left over runs the case against this machine's own files, or - unprivileged - fails for a
	// reason the case does not test (issue #771).
	if left := machineMetricsUnsubstitutedPaths(substituted); len(left) > 0 {
		t.Fatalf("the provisioning block %s runs still names the VM's own %v after the sandbox substituted its paths, so this case would touch files of this machine instead of the harness's: substitute them in machineMetricsProvisioningLiveConfig (PR #768, PRD #646 M3, issue #771)\n%s",
			limaTemplateRepoPath, left, strings.Join(substituted, "\n"))
	}

	script := "tmp=" + shQuote(provTmp) + "\n" + strings.Join(substituted, "\n") + "\n"

	cmd := exec.Command("sh", "-eu", "-c", script)
	cmd.Dir = provTmp
	cmd.Env = envList(map[string]string{
		"PATH":   provBin + ":/usr/local/bin:/usr/bin:/bin",
		"HOME":   h.home,
		"TMPDIR": filepath.Join(h.root, "tmp"),
	})

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()

	return stdout.String(), stderr.String(), err
}

// machineMetricsUnsubstitutedPaths returns the VM paths a substituted provisioning block still names on their own: a
// run of /etc/ or of /usr/local/lib/shift2eu that does not sit inside the sandbox's own path, in the order the block
// names them and once each. The block writes the live configuration and the template the boot installed, so a path
// left over is a run against the machine's own files (issue #771). A path the sandbox substituted carries the
// harness's path before it and is no finding, which is what keeps the harness's own <root>/etc/shift2eu/... from
// reading as the VM's.
func machineMetricsUnsubstitutedPaths(block []string) []string {
	pathChar := func(b byte) bool {
		return b == '/' || b == '.' || b == '-' || b == '_' ||
			b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
	}

	var paths []string

	for _, line := range block {
		for _, prefix := range []string{"/etc/", "/usr/local/lib/shift2eu"} {
			for at := 0; at < len(line); {
				found := strings.Index(line[at:], prefix)
				if found < 0 {
					break
				}

				at += found

				if at > 0 && pathChar(line[at-1]) {
					at += len(prefix)

					continue
				}

				end := at + len(prefix)
				for end < len(line) && pathChar(line[end]) {
					end++
				}

				if path := line[at:end]; path != prefix && !slices.Contains(paths, path) {
					paths = append(paths, path)
				}

				at = end
			}
		}
	}

	return paths
}

// TestMachineMetricsUnsubstitutedPathsBites pins the guard that keeps a provisioning case off the machine's own files
// (issue #771): a line that still names a path under /etc or /usr/local/lib/shift2eu is reported, one that names none
// is not, so a block whose substitution a later edit drops fails the case that runs it instead of touching the VM.
func TestMachineMetricsUnsubstitutedPathsBites(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		line string
		want []string
	}{
		{
			name: "the live configuration moved into place",
			line: `mv -f "${staged}" /etc/shift2eu/otelcol.yaml`,
			want: []string{"/etc/shift2eu/otelcol.yaml"},
		},
		{
			name: "the template the boot installed",
			line: `install -o root -g root -m 0644 "${tmp}/otelcol.yaml" /usr/local/lib/shift2eu/telemetry/otelcol.yaml.new`,
			want: []string{"/usr/local/lib/shift2eu/telemetry/otelcol.yaml.new"},
		},
		{
			name: "the file the render is staged in",
			line: `staged="$(mktemp /etc/shift2eu/otelcol.yaml.XXXXXX)"`,
			want: []string{"/etc/shift2eu/otelcol.yaml.XXXXXX"},
		},
		{
			name: "the setting and the live configuration on one line",
			line: `cat /etc/shift2eu/machine-metrics >/dev/null || test -e /etc/shift2eu/otelcol.yaml`,
			want: []string{"/etc/shift2eu/machine-metrics", "/etc/shift2eu/otelcol.yaml"},
		},
		{
			// What the sandbox's own substitution writes: the harness's path carries the VM's spelling, and a guard
			// that reported it would fail every provisioning case.
			name: "a path the sandbox substituted",
			line: `install -o root -g root -m 0644 "${tmp}/otelcol.yaml" /tmp/TestMachineMetrics/001/usr/local/lib/shift2eu/telemetry/otelcol.yaml.new`,
		},
		{
			name: "no VM path at all",
			line: `live_config=install`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := machineMetricsUnsubstitutedPaths([]string{tc.line}); !slices.Equal(got, tc.want) {
				t.Errorf("machineMetricsUnsubstitutedPaths reports %v for %q, want %v: the guard exists to stop a case that would run against this machine's own files (PR #768, PRD #646 M3, issue #771)",
					got, tc.line, tc.want)
			}
		})
	}
}

// machineMetricsProvisioningRefusalWarning returns the line that warns what an unrenderable template leaves: that the
// telemetry switch refuses until dev/otelcol.yaml has the machine metrics' line again.
func machineMetricsProvisioningRefusalWarning(output string) (string, bool) {
	return machineMetricsAppliedLine(output, func(lower, line string) bool {
		return strings.Contains(line, otelcolConfigPath) &&
			strings.Contains(lower, "refus") &&
			strings.Contains(lower, "switch")
	})
}

// machineMetricsNoLiveConfigLine returns the line that says the boot found no live configuration - one naming the
// live configuration's path and saying there is none - and whether the run printed such a line. liveConfig is the path
// after the test's substitution, which is what a printed line holds.
func machineMetricsNoLiveConfigLine(output, liveConfig string) (string, bool) {
	return machineMetricsAppliedLine(output, func(lower, line string) bool {
		return strings.Contains(line, liveConfig) && strings.Contains(lower, "no live configuration")
	})
}

// machineMetricsLiveConfigValidateLine reports whether a provisioning line is the boot's own validate of the live
// configuration: the one running `runuser ... validate` on that path, which is the check a boot makes of the file it
// installed.
func machineMetricsLiveConfigValidateLine(line string) bool {
	return strings.Contains(line, "runuser") &&
		strings.Contains(line, "validate") &&
		strings.Contains(line, otelcolInstalledConfig)
}

// machineMetricsLiveConfigCondition reports whether a provisioning line tests whether the live configuration is there:
// a `-e` or `-f` test on its path, with a space or a quote before the path (`-e <path>`, `-e"<path>"`, `-e'<path>'` as
// the shell allows). Those are the guards a boot skips the validate of a missing file with.
func machineMetricsLiveConfigCondition(line string) bool {
	if !strings.Contains(line, otelcolInstalledConfig) {
		return false
	}

	for _, test := range []string{"-e ", "-f ", "-e\"", "-f\"", "-e'", "-f'"} {
		if strings.Contains(line, test) {
			return true
		}
	}

	return false
}

// machineMetricsProvisioningValidateRegion returns the provisioning lines a boot runs its own validate of the live
// configuration with - the smallest block around that line whose guard tests whether the live configuration is there,
// including its `if` and its closing `fi` - and whether such a guarded block exists. Without one it returns the block
// of the validate line itself, or the innermost block it sits in, and reports that nothing guards it: the caller
// then pins both that the guard is missing and what the unguarded run does.
func machineMetricsProvisioningValidateRegion(t *testing.T, template string) ([]string, bool) {
	t.Helper()

	for _, script := range provisionScripts(t, template) {
		lines := provisionCodeLines(script)

		at := slices.IndexFunc(lines, machineMetricsLiveConfigValidateLine)
		if at < 0 {
			continue
		}

		// depthBefore[i] is the if/case/while/for nesting before line i, so the block that opens at j closes at the
		// first later line that has the same nesting before it and closes one.
		depthBefore := make([]int, len(lines)+1)

		for i, line := range lines {
			depthBefore[i+1] = depthBefore[i] + provisionBlockDepthDelta(line)
		}

		var enclosing []int

		for j := at - 1; j >= 0; j-- {
			if depthBefore[j] == depthBefore[at]-1 && provisionBlockDepthDelta(lines[j]) == 1 {
				enclosing = append(enclosing, j)
			}
		}

		for _, j := range enclosing {
			if !machineMetricsLiveConfigCondition(lines[j]) {
				continue
			}

			if end := machineMetricsBlockEnd(lines, depthBefore, j); end >= at {
				return lines[j : end+1], true
			}
		}

		if provisionBlockDepthDelta(lines[at]) == 1 {
			if end := machineMetricsBlockEnd(lines, depthBefore, at); end >= at {
				return lines[at : end+1], false
			}
		}

		if len(enclosing) > 0 {
			if end := machineMetricsBlockEnd(lines, depthBefore, enclosing[0]); end >= at {
				return lines[enclosing[0] : end+1], false
			}
		}

		t.Fatalf("%s's validate of %s at %q is no line of a block this test can read, so it cannot pin what a boot does without a live configuration (PR #768, PRD #646 M3, fix round F3)\n%s",
			limaTemplateRepoPath, otelcolInstalledConfig, lines[at], strings.Join(lines, "\n"))
	}

	t.Fatalf("%s's provisioning holds no `runuser ... validate` of the live configuration (%s): a boot installs a configuration nothing checked, and the switch's own validate runs only when the key file is there (PR #768, PRD #646 M3)",
		limaTemplateRepoPath, otelcolInstalledConfig)

	return nil, false
}

// machineMetricsBlockEnd returns the line that closes the if/case/while/for block opened at start, and -1 when the
// block is never closed. The closing line has the opener's nesting plus the block's own before it, and takes that
// one away.
func machineMetricsBlockEnd(lines []string, depthBefore []int, start int) int {
	for k := start + 1; k < len(lines); k++ {
		if depthBefore[k] == depthBefore[start]+1 && provisionBlockDepthDelta(lines[k]) == -1 {
			return k
		}
	}

	return -1
}

// machineMetricsProvisioningValidate runs the provisioning's own validate of the live configuration, and the block
// that guards it, as a boot runs it: under `set -eu`, with the live configuration's path and the Collector's binary
// moved into the sandbox, a fake runuser that drops the user an unprivileged run may not switch to, and the fake
// Collector, which records the validate and refuses the configuration when extraEnv says so. It returns what the
// fakes recorded and what the run printed.
func machineMetricsProvisioningValidate(t *testing.T, h *machineMetricsHarness, region []string, extraEnv map[string]string) ([]telemetryRecordedCall, string, error) {
	t.Helper()

	provBin := filepath.Join(h.root, "validate-bin")
	if err := os.MkdirAll(provBin, 0o700); err != nil {
		t.Fatalf("create %s: %v", provBin, err)
	}

	writeFileMode(t, filepath.Join(provBin, "runuser"), []byte(machineMetricsFakeRunuser), 0o700)

	substituted := make([]string, 0, len(region))

	for _, line := range region {
		line = strings.ReplaceAll(line, otelcolInstalledConfig, h.config)
		line = strings.ReplaceAll(line, otelcolInstalledBin, h.otelcolBin)

		substituted = append(substituted, line)
	}

	env := map[string]string{
		"PATH":                     provBin + ":/usr/local/bin:/usr/bin:/bin",
		"HOME":                     h.home,
		"TMPDIR":                   filepath.Join(h.root, "tmp"),
		"SHIFT2EU_TEST_SWITCH_LOG": h.log,
	}

	for name, value := range extraEnv {
		env[name] = value
	}

	cmd := exec.Command("sh", "-eu", "-c", strings.Join(substituted, "\n")+"\n")
	cmd.Dir = h.root
	cmd.Env = envList(env)

	var stdout, stderr strings.Builder

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	return h.calls(t), stdout.String() + stderr.String(), err
}

// machineMetricsFakeRunuser stands in for the boot's runuser when the provisioning's validate of the live
// configuration runs as the tests' own user: it records its argv in the fakes' log and runs the command after
// `-u <user> --`, so the fake Collector's binary is what validates.
const machineMetricsFakeRunuser = `#!/bin/sh
{
  printf 'tool=runuser\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_SWITCH_LOG:?set SHIFT2EU_TEST_SWITCH_LOG}"
while [ "$#" -gt 0 ]; do
  case "$1" in
    -u) shift 2 ;;
    --) shift; break ;;
    -*) shift ;;
    *) break ;;
  esac
done
exec "$@"
`

// machineMetricsValidatedAt returns where in the run the machine-metrics switch asked the Collector's own binary
// whether it accepts the configuration it rendered - `<binary> validate --config <path>`, or --config=<path> - and
// -1 when it never did. The path is the script's to choose: it renders the configuration from the template and
// validates the file it is about to install.
func machineMetricsValidatedAt(calls []telemetryRecordedCall) int {
	for i, call := range calls {
		if call.tool != telemetryCollectorBinName || !slices.Contains(call.args, "validate") {
			continue
		}

		if slices.ContainsFunc(call.args, func(arg string) bool {
			return arg == "--config" || strings.HasPrefix(arg, "--config=")
		}) {
			return i
		}
	}

	return -1
}

// machineMetricsLineHolding returns the first line of output that holds fragment, trimmed, and false when no line does.
// A script's own line is found by the phrase it writes, so a test can pin the name the line carries (issue #771).
func machineMetricsLineHolding(output, fragment string) (string, bool) {
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, fragment) {
			return strings.TrimSpace(line), true
		}
	}

	return "", false
}

// machineMetricsTimerCalls returns the argv of every recorded call of the VM user's manager (`--user`) that names
// go-build-cache-size.timer, in the order they ran.
func machineMetricsTimerCalls(calls []telemetryRecordedCall) [][]string {
	var found [][]string

	for _, call := range calls {
		if call.tool != "systemctl" || !slices.Contains(call.args, "--user") {
			continue
		}

		if slices.Contains(call.args, otelcolGoBuildCacheTimerUnit) {
			found = append(found, call.args)
		}
	}

	return found
}

// machineMetricsTimerCalled reports whether one of the user manager's calls of the timer names verb (and `--now`,
// which is what stops a running timer as well as keeping it from starting at the next login).
func machineMetricsTimerCalled(calls [][]string, verb string) bool {
	return slices.ContainsFunc(calls, func(args []string) bool {
		return slices.Contains(args, verb) && slices.Contains(args, "--now")
	})
}

// wordIn reports whether text holds word as a word of its own, in any of the shapes a recipe hands it to the VM's
// shell: bare, quoted, after `sh -c '...'`, or at the end of a script the recipe sends.
func wordIn(text, word string) bool {
	return regexp.MustCompile(`(^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(word) + `([^A-Za-z0-9_.-]|$)`).MatchString(text)
}

// machineMetricsAssignment matches a shell assignment in a provisioning line, and captures the variable's name.
var machineMetricsAssignment = regexp.MustCompile(`(^|[;&|][ \t]*)([A-Za-z_][A-Za-z0-9_]*)=`)

// machineMetricsProvisioningProblems returns what dev/lima.yaml's provisioning gets wrong about the machine-metrics
// switch (PR #768, PRD #646 M3): it must never write the setting file - a re-provision that did would turn the
// machine metrics back on behind the setting - and it must not enable go-build-cache-size.timer unconditionally:
// the timer is enabled only when the setting is not `off`, or left to the installed telemetry switch, which
// honours the setting. The heredocs' bodies are left out, as the scripts the template installs read and write the
// setting themselves.
func machineMetricsProvisioningProblems(t *testing.T, template string) []string {
	t.Helper()

	var findings []string

	findings = append(findings, machineMetricsSettingWriteProblems(t, template)...)

	for _, script := range provisionScripts(t, template) {
		if script.mode != "user" {
			continue
		}

		lines := limaProvisionShellLines(t, template, script)
		enables := machineMetricsTimerEnableLines(lines)

		if len(enables) == 0 {
			// The other shape the spec allows: the user step leaves the timer to the installed telemetry switch,
			// whose own handling of the setting the switch tests pin.
			if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, otelcolInstalledSwitch) }) {
				findings = append(findings, fmt.Sprintf("the user step neither enables %s under the setting nor runs %s, which would enable it per the setting: a VM provisioned from this template gets neither, and the timer's state is whatever the last run left",
					otelcolGoBuildCacheTimerUnit, otelcolInstalledSwitch))
			}

			continue
		}

		for _, at := range enables {
			if machineMetricsSettingNamed(lines[:at+1]) {
				continue
			}

			findings = append(findings, fmt.Sprintf("the user step runs %q before it reads the machine-metrics setting (%s or $%s) anywhere: provisioning would enable the timer even for a VM whose setting is off, so the machine metrics come back at the next boot or re-provision",
				lines[at], machineMetricsSettingPath, machineMetricsSettingEnv))
		}
	}

	return findings
}

// machineMetricsSettingWriteProblems returns one message per provisioning line that writes the machine-metrics
// setting file: a line naming it, or a variable that was assigned it, that also redirects into it or runs a
// command that writes a file there. Provisioning that wrote the setting would undo the maintainer's choice on
// every boot and re-provision (PR #768, PRD #646 M3).
func machineMetricsSettingWriteProblems(t *testing.T, template string) []string {
	t.Helper()

	lines := limaProvisionShellLines(t, template, provisionScript{})

	names := machineMetricsSettingVariables(lines)

	var findings []string

	for _, line := range lines {
		if !machineMetricsNamesSetting(line, names) {
			continue
		}

		if !machineMetricsWritesFile(line, names) {
			continue
		}

		findings = append(findings, fmt.Sprintf("the provisioning line %q writes %s: the setting is the maintainer's alone, and a provisioning or re-provision that wrote it would turn the machine metrics back on behind their back (PR #768, PRD #646 M3)",
			line, machineMetricsSettingPath))
	}

	return findings
}

// machineMetricsSettingVariables returns the variables of the provisioning lines that hold the machine-metrics
// setting file's path, a few rounds deep: `d=/etc/shift2eu` and `f="$d/machine-metrics"` are the spellings a
// script builds it in, and the grep for a write has to read them as the path itself.
func machineMetricsSettingVariables(lines []string) map[string]struct{} {
	names := map[string]struct{}{}

	for grown := true; grown; {
		grown = false

		for _, line := range lines {
			match := machineMetricsAssignment.FindStringSubmatch(line)
			if match == nil {
				continue
			}

			if _, known := names[match[2]]; known {
				continue
			}

			if !machineMetricsNamesSetting(line, names) {
				continue
			}

			names[match[2]] = struct{}{}

			grown = true
		}
	}

	return names
}

// machineMetricsNamesSetting reports whether the line names the setting file's path itself, the variable that
// carries it, or the variable the script reads it from.
func machineMetricsNamesSetting(line string, names map[string]struct{}) bool {
	if strings.Contains(line, machineMetricsSettingPath) || strings.Contains(line, machineMetricsSettingEnv) {
		return true
	}

	for name := range names {
		if strings.Contains(line, "$"+name) || strings.Contains(line, "${"+name) {
			return true
		}
	}

	return false
}

// machineMetricsWritesFile reports whether the line writes a file: a redirect into the setting's path or variable,
// or one of the commands that writes one.
func machineMetricsWritesFile(line string, names map[string]struct{}) bool {
	for _, command := range []string{"tee ", "install ", "mv ", "cp ", "touch ", "chmod ", "chown ", "truncate ", "sed -i", "rm "} {
		if strings.Contains(line, command) {
			return true
		}
	}

	forms := []string{regexp.QuoteMeta(machineMetricsSettingPath), regexp.QuoteMeta("$" + machineMetricsSettingEnv), regexp.QuoteMeta("${" + machineMetricsSettingEnv + "}")}

	for name := range names {
		forms = append(forms, regexp.QuoteMeta("$"+name), regexp.QuoteMeta("${"+name+"}"))
	}

	return regexp.MustCompile(`>>?\s*"?(` + strings.Join(forms, "|") + `)`).MatchString(line)
}

// machineMetricsTimerEnableLines returns where in the lines the user step enables go-build-cache-size.timer - the
// `systemctl --user enable --now ...` that starts it and keeps it starting - as opposed to asking whether it is
// enabled or disabling it.
func machineMetricsTimerEnableLines(lines []string) []int {
	var found []int

	for i, line := range lines {
		if !strings.Contains(line, otelcolGoBuildCacheTimerUnit) {
			continue
		}

		if !strings.Contains(line, "enable") || strings.Contains(line, "is-enabled") || strings.Contains(line, "disable") {
			continue
		}

		found = append(found, i)
	}

	return found
}

// machineMetricsSettingNamed reports whether one of the lines names the machine-metrics setting file, through its
// path or through the variable the script reads it from: what a guarded enable has to do before it runs.
func machineMetricsSettingNamed(lines []string) bool {
	return slices.ContainsFunc(lines, func(line string) bool {
		return strings.Contains(line, machineMetricsSettingPath) || strings.Contains(line, machineMetricsSettingEnv)
	})
}

// limaProvisionShellLines returns the code lines of dev/lima.yaml's provisioning for one script, without the
// comments and without the heredocs' bodies: what the provisioning runs, as opposed to the scripts and units it
// installs, whose own text other tests pin. The zero provisionScript{} has the empty mode, so a call with it reads
// every script.
func limaProvisionShellLines(t *testing.T, template string, only provisionScript) []string {
	t.Helper()

	var lines []string

	for _, script := range provisionScripts(t, template) {
		if only.mode != "" && script.mode != only.mode {
			continue
		}

		lines = append(lines, provisionCodeLines(script)...)
	}

	return lines
}

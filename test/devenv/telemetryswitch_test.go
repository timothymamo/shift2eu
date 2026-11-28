// Pins the on/off switch of PRD #646 milestone 1, dev/telemetry-switch.sh (issue #646, decision 4): the key
// file alone decides whether the deck and the agents export, so the switch starts or stops the Collector, writes
// or removes the daemon's telemetry.conf drop-in, and asks the user manager to reload. One switch, re-read by
// provisioning and by make deck-restart, is what keeps a drop-in from switching Claude Code's telemetry on with
// nowhere to send it.
//
// The runs are sandboxed: a fake sudo and a fake systemctl first on PATH record what the script asks for, HOME is
// a temporary tree, the key file and the drop-in directory are the script's own variables for the tests, and no
// key is real and no service is touched (CLAUDE.md rule 3).
package devenv_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The switch's paths (PRD #646 decision 4) and the two variables it reads for the tests, so a run reaches no
// file of this machine's.
const (
	telemetrySwitchScriptPath = "dev/telemetry-switch.sh"
	telemetryKeyFileEnv       = "SHIFT2EU_OTELCOL_ENV"
	telemetryDropinDirEnv     = "SHIFT2EU_TELEMETRY_DROPIN_DIR"
	telemetryDropinName       = "telemetry.conf"
	telemetryCollectorUnit    = "otelcol"
	telemetryEndpoint         = "http://127.0.0.1:4318"
	telemetryDropinService    = "[Service]"
)

// telemetryKeyFileMarker is the content of the key file a run sees: the switch tests that the file exists and
// nothing more, so the marker must never reach its output or a call it makes.
const telemetryKeyFileMarker = "the-key-files-content-must-never-be-read"

// telemetryDropinForbidden is what the drop-in may never carry: the key, its header, and every content switch,
// which would put prompts, responses, tool details or raw API bodies in the data Honeycomb receives.
var telemetryDropinForbidden = []string{
	"HONEYCOMB",
	"x-honeycomb-team",
	"OTEL_EXPORTER_OTLP_HEADERS",
	"OTEL_LOG_USER_PROMPTS",
	"OTEL_LOG_ASSISTANT_RESPONSES",
	"OTEL_LOG_TOOL_DETAILS",
	"OTEL_LOG_TOOL_CONTENT",
	"OTEL_LOG_MANAGED_SETTINGS",
	"OTEL_LOG_RAW_API_BODIES",
}

// telemetryFakeSudo stands in for the VM user's sudo: it records its argv and runs what it was given, so the
// systemctl the script reaches through it is the fake below.
const telemetryFakeSudo = `#!/bin/sh
{
  printf 'tool=sudo\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_SWITCH_LOG:?set SHIFT2EU_TEST_SWITCH_LOG}"
exec "$@"
`

// telemetryFakeSystemctl stands in for systemctl of both managers: it records its argv and succeeds.
const telemetryFakeSystemctl = `#!/bin/sh
{
  printf 'tool=systemctl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_SWITCH_LOG:?set SHIFT2EU_TEST_SWITCH_LOG}"
exit 0
`

// telemetrySwitchHarness is one throwaway tree for a run of the switch: the fakes and their log, a HOME, the
// drop-in directory under it, and the key file at a path only the run reaches.
type telemetrySwitchHarness struct {
	root      string
	bin       string
	home      string
	log       string
	keyFile   string
	dropinDir string
	dropin    string
}

// newTelemetrySwitchHarness builds the tree and the two fakes.
func newTelemetrySwitchHarness(t *testing.T) *telemetrySwitchHarness {
	t.Helper()

	root := t.TempDir()

	h := &telemetrySwitchHarness{
		root:      root,
		bin:       filepath.Join(root, "bin"),
		home:      filepath.Join(root, "home"),
		log:       filepath.Join(root, "calls.log"),
		keyFile:   filepath.Join(root, "etc", "shift2eu", "otelcol.env"),
		dropinDir: filepath.Join(root, "home", ".config", "systemd", "user", "dot-agent-deck.service.d"),
	}

	h.dropin = filepath.Join(h.dropinDir, telemetryDropinName)

	for _, dir := range []string{h.bin, h.home, h.dropinDir, filepath.Join(root, "tmp"), filepath.Dir(h.keyFile)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}

	writeFileMode(t, filepath.Join(h.bin, "sudo"), []byte(telemetryFakeSudo), 0o700)
	writeFileMode(t, filepath.Join(h.bin, "systemctl"), []byte(telemetryFakeSystemctl), 0o700)

	return h
}

// env is the environment one run gets: the fakes first on PATH, the harness's HOME and temporary directory, and
// the two paths the script documents for its tests.
func (h *telemetrySwitchHarness) env() map[string]string {
	return map[string]string{
		"PATH":                     h.bin + ":/usr/local/bin:/usr/bin:/bin",
		"HOME":                     h.home,
		"TMPDIR":                   filepath.Join(h.root, "tmp"),
		telemetryKeyFileEnv:        h.keyFile,
		telemetryDropinDirEnv:      h.dropinDir,
		"SHIFT2EU_TEST_SWITCH_LOG": h.log,
	}
}

// run runs the switch with sh and no arguments.
func (h *telemetrySwitchHarness) run(t *testing.T) (string, string, error) {
	t.Helper()

	cmd := exec.Command("sh", scriptPath(t, telemetrySwitchScriptPath))
	cmd.Env = envList(h.env())
	cmd.Dir = h.root

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	return stdout.String(), stderr.String(), err
}

// callLog is what the two fakes recorded so far.
func (h *telemetrySwitchHarness) callLog(t *testing.T) string {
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

// sudoCalls and systemctlCalls are the recorded invocations of the two fakes.
func (h *telemetrySwitchHarness) sudoCalls(t *testing.T) [][]string {
	t.Helper()

	return invocations(h.callLog(t), "sudo")
}

func (h *telemetrySwitchHarness) systemctlCalls(t *testing.T) [][]string {
	t.Helper()

	return invocations(h.callLog(t), "systemctl")
}

// telemetryCollectorCalled reports whether one recorded call runs `systemctl <verb>` on the Collector, through
// sudo (the system unit) or directly (the user manager). The unit may be spelled with or without .service.
func telemetryCollectorCalled(calls [][]string, verb string) bool {
	for _, args := range calls {
		if !slices.Contains(args, "systemctl") || !slices.Contains(args, verb) {
			continue
		}

		if slices.Contains(args, telemetryCollectorUnit) || slices.Contains(args, telemetryCollectorUnit+".service") {
			return true
		}
	}

	return false
}

// telemetryUserManagerReloaded reports whether one recorded call asks the user manager to reload its units.
func telemetryUserManagerReloaded(calls [][]string) bool {
	for _, args := range calls {
		if slices.Contains(args, "--user") && slices.Contains(args, "daemon-reload") {
			return true
		}
	}

	return false
}

// telemetryDropinEnvironment returns the NAME=value assignments of a drop-in's Environment= lines.
func telemetryDropinEnvironment(t *testing.T, body string) map[string]string {
	t.Helper()

	values := map[string]string{}

	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)

		rest, ok := strings.CutPrefix(line, "Environment=")
		if !ok {
			continue
		}

		for _, assignment := range strings.Fields(strings.Trim(rest, `"'`)) {
			name, value, ok := strings.Cut(assignment, "=")
			if !ok || name == "" {
				continue
			}

			values[name] = strings.Trim(value, `"'`)
		}
	}

	return values
}

// TestTelemetrySwitchTurnsTheCollectorOnAndOff pins decision 4's one switch (PRD #646 M1.1): the key file's
// presence starts or stops the Collector, writes or removes the daemon's drop-in, and reloads the user manager;
// its absence does all of the opposite, so the deck and the agents start with no OTEL_* variable at all.
func TestTelemetrySwitchTurnsTheCollectorOnAndOff(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// keyFile says whether the run sees the key file.
		keyFile bool
		// startCalled and stopCalled are what the run asks the system manager for.
		startCalled bool
		stopCalled  bool
		// wantDropin says whether the drop-in is there afterwards.
		wantDropin bool
		why        string
	}{
		{
			name:        "the key file is there",
			keyFile:     true,
			startCalled: true,
			wantDropin:  true,
			why:         "the key file is the switch: with it the Collector must run and the deck and the agents must export",
		},
		{
			name:       "the key file is gone",
			stopCalled: true,
			wantDropin: false,
			why:        "without the key file nothing may leave the VM, and a drop-in left behind would switch the agents' telemetry on with nowhere to send it (M1.1)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newTelemetrySwitchHarness(t)

			if tc.keyFile {
				writeFileMode(t, h.keyFile, []byte(telemetryKeyFileMarker+"\n"), 0o640)
			}

			// An earlier run's drop-in: the switch either rewrites it or removes it, and a removal that left it
			// alone would keep the agents exporting.
			writeFileMode(t, h.dropin, []byte("[Service]\nEnvironment=OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:9\n"), 0o644)

			stdout, stderr, err := h.run(t)
			if err != nil {
				t.Fatalf("dev/telemetry-switch.sh exited non-zero with %s: %v\n%s\n%s\n%s",
					tc.name, err, tc.why, stdout, stderr)
			}

			sudo := h.sudoCalls(t)
			systemctl := h.systemctlCalls(t)

			switch {
			case tc.startCalled && !telemetryCollectorCalled(sudo, "restart") && !telemetryCollectorCalled(sudo, "start"):
				t.Errorf("dev/telemetry-switch.sh ran no `sudo systemctl restart %s` (or start) although the key file is there, so the system Collector stays stopped and the deck exports to nothing (PRD #646 decision 4, M1.1)\nsudo calls: %v\nsystemctl calls: %v",
					telemetryCollectorUnit, sudo, systemctl)
			case tc.stopCalled && !telemetryCollectorCalled(sudo, "stop"):
				t.Errorf("dev/telemetry-switch.sh ran no `sudo systemctl stop %s` although the key file is gone, so a running Collector keeps exporting with a key that was removed (PRD #646 decision 4, M1.1; ConditionPathExists keeps a stopped Collector from starting, it does not stop a running one)\nsudo calls: %v\nsystemctl calls: %v",
					telemetryCollectorUnit, sudo, systemctl)
			}

			if !tc.startCalled && telemetryCollectorCalled(sudo, "restart") {
				t.Errorf("dev/telemetry-switch.sh restarted %s although the key file is gone: it must run no restart of the Collector, which would also start it again\nsudo calls: %v",
					telemetryCollectorUnit, sudo)
			}

			if !telemetryUserManagerReloaded(systemctl) {
				t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user daemon-reload`: the daemon's drop-in it just wrote or removed is read at the user manager's next reload, and without one the running deck keeps its old environment (PRD #646 decision 4)\nsystemctl calls: %v",
					systemctl)
			}

			body, readErr := os.ReadFile(h.dropin)

			if !tc.wantDropin {
				if readErr == nil {
					t.Errorf("dev/telemetry-switch.sh left %s in place although the key file is gone: %q. A drop-in without a key keeps switching Claude Code's and pi's telemetry on with nowhere to send it (PRD #646 decision 4, M1.1)",
						h.dropin, string(body))
				}
			} else {
				if readErr != nil {
					t.Fatalf("dev/telemetry-switch.sh wrote no %s although the key file is there: the daemon, its agents and dot-agent-deck-collector need OTEL_EXPORTER_OTLP_ENDPOINT to send to the local Collector (PRD #646 decision 4): %v",
						h.dropin, readErr)
				}

				if !strings.Contains(string(body), telemetryDropinService) {
					t.Errorf("the drop-in the switch wrote holds no %q line, so systemd reads none of its Environment= lines (PRD #646 decision 4):\n%s",
						telemetryDropinService, string(body))
				}

				values := telemetryDropinEnvironment(t, string(body))

				for _, want := range []struct{ name, value, why string }{
					{name: "OTEL_EXPORTER_OTLP_ENDPOINT", value: telemetryEndpoint, why: "the local Collector's OTLP/HTTP address, and the only OTEL_* endpoint the agents are given"},
					{name: "OTEL_METRICS_INCLUDE_ACCOUNT_UUID", value: "false", why: "Claude Code's account id, which the Collector drops as well (PRD #646's Privacy table)"},
				} {
					if got, ok := values[want.name]; !ok || got != want.value {
						t.Errorf("the drop-in the switch wrote sets %s=%q, want %s: %s (PRD #646 decision 4)\n%s",
							want.name, got, want.value, want.why, string(body))
					}
				}
			}

			text := stdout + stderr + h.callLog(t)

			for _, forbidden := range telemetryDropinForbidden {
				if strings.Contains(string(body), forbidden) {
					t.Errorf("the drop-in the switch wrote names %q: the drop-in is not secret - every agent reads it - and it may carry neither the key nor its header nor a content switch, which would send prompts, responses or tool details (PRD #646's Privacy section and decisions 4 and 5):\n%s",
						forbidden, string(body))
				}
			}

			if strings.Contains(text, telemetryKeyFileMarker) {
				t.Errorf("the switch's output or the calls it made hold the key file's content: the switch tests that the file exists and never reads it, so the key cannot reach a log (CLAUDE.md rule 3, PRD #646 decision 5)")
			}
		})
	}
}

// TestTelemetrySwitchNeverReadsTheKeyFile pins the narrowing that keeps the key in one process (PRD #646
// decisions 2 and 5): the switch asks whether the file is there, so no line that names it runs a program that
// prints or sources it.
func TestTelemetrySwitchNeverReadsTheKeyFile(t *testing.T) {
	t.Parallel()

	text := readRepoFile(t, telemetrySwitchScriptPath)

	for i, line := range strings.Split(text, "\n") {
		code := line

		if hash := strings.Index(code, "#"); hash >= 0 {
			code = code[:hash]
		}

		if !strings.Contains(code, "otelcol.env") && !strings.Contains(code, telemetryKeyFileEnv) {
			continue
		}

		for _, verb := range []string{"cat ", "head ", "tail ", "grep ", "sed ", "awk ", "source ", "read ", ". ", "<", ">"} {
			if strings.Contains(code, verb) {
				t.Errorf("%s line %d runs %q on a line that names the key file or its variable: %q. The switch may only test that the file exists; anything that prints, sources or redirects it puts the Honeycomb ingest key in a log, a pane or a process's arguments (CLAUDE.md rule 3, PRD #646 decisions 2 and 5)",
					telemetrySwitchScriptPath, i+1, strings.TrimSpace(verb), strings.TrimSpace(line))
			}
		}
	}
}

// TestTelemetryContentSwitchesStayUnset scans the provisioning, the switch and the Collector's configuration for
// the content switches Claude Code offers (PRD #646's Privacy section): all of them are off by default and
// nothing here may set one, or prompts, responses, tool arguments and raw API bodies would reach Honeycomb. The
// header may only appear with the ${env:HONEYCOMB_API_KEY} reference, which is a variable, never a value.
func TestTelemetryContentSwitchesStayUnset(t *testing.T) {
	t.Parallel()

	for _, file := range []string{limaTemplateRepoPath, telemetrySwitchScriptPath, otelcolConfigRepoPath} {
		text := readRepoFile(t, file)

		for _, name := range telemetryDropinForbidden[3:] {
			if strings.Contains(text, name) {
				t.Errorf("%s names %q: the content switches stay unset, so no prompt, response, tool argument or raw API body leaves the VM; the Collector's trim is the second fence, not a substitute (PRD #646's Privacy section)",
					file, name)
			}
		}

		if got, references := strings.Count(text, "x-honeycomb-team"), strings.Count(text, otelcolKeyReference); got > references {
			t.Errorf("%s names x-honeycomb-team %d time(s) but %q %d time(s): the header may only carry the reference %q the Collector resolves from its own environment file, never a value (CLAUDE.md rule 3, PRD #646 decisions 4 and 5)",
				file, got, otelcolKeyReference, references, otelcolKeyReference)
		}
	}
}

// TestMakeDeckRestartSwitchesTelemetryBeforeTheRestart pins the other half of decision 4: make deck-restart is
// what applies a new key file or its removal, so its recipe runs the installed switch in the VM before it
// restarts the daemon (and so every agent, which must not keep an old OTEL_* environment).
func TestMakeDeckRestartSwitchesTelemetryBeforeTheRestart(t *testing.T) {
	t.Parallel()

	recipes := makeRecipes(t, readRepoFile(t, makefilePath))

	recipe, ok := recipes["deck-restart"]
	if !ok {
		t.Fatalf("%s declares no deck-restart target, which PRD #646 decision 4 names as the step that applies the key file: %v", makefilePath, ok)
	}

	switchAt := strings.Index(recipe, otelcolInstalledSwitch)
	if switchAt < 0 {
		t.Fatalf("%s's deck-restart recipe runs no %s: the switch it runs is the installed, root-owned copy, which no agent can edit, never the workspace's dev/telemetry-switch.sh (PRD #646 decision 4):\n%s",
			makefilePath, otelcolInstalledSwitch, recipe)
	}

	restartAt := strings.Index(recipe, "restart dot-agent-deck.service")
	if restartAt < 0 {
		t.Fatalf("%s's deck-restart recipe no longer restarts dot-agent-deck.service, so it applies nothing to a running deck (issue #234):\n%s",
			makefilePath, recipe)
	}

	if switchAt > restartAt {
		t.Errorf("%s's deck-restart recipe runs the telemetry switch after it restarts dot-agent-deck.service: the daemon that comes back then keeps the old environment, and the agents it starts the same (PRD #646 decision 4):\n%s",
			makefilePath, recipe)
	}
}

// TestLimaProvisioningSwitchesTelemetryWithTheInstalledSwitch pins the provisioning half of decision 4: the
// user-mode step that writes the daemon's drop-ins runs the installed switch, so a VM created or re-provisioned
// with a key file in place exports without a further step, and one without it writes no drop-in.
func TestLimaProvisioningSwitchesTelemetryWithTheInstalledSwitch(t *testing.T) {
	t.Parallel()

	template := readRepoFile(t, limaTemplateRepoPath)

	for _, script := range provisionScripts(t, template) {
		if script.mode != "user" {
			continue
		}

		if strings.Contains(script.text(), otelcolInstalledSwitch) {
			return
		}
	}

	t.Errorf("%s has no user-mode provisioning step that runs %s: provisioning writes the daemon's drop-ins, so it is the other writer of decision 4, and it runs the installed copy, never the workspace's dev/telemetry-switch.sh",
		limaTemplateRepoPath, otelcolInstalledSwitch)
}

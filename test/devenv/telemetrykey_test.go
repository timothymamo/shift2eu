// Pins make vm-telemetry-key, the one writer of the Honeycomb ingest key on the VM (PRD #646 decision 5,
// issue #646): it reads HONEYCOMB_API_KEY from the maintainer's shell alone, refuses a value that is unset,
// empty or not of the shape of an ingest key before it calls limactl and without printing the value, and hands
// a good one to the VM over standard input only, with the VM side's script installing it as root:otelcol, mode
// 0640, at /etc/shift2eu/otelcol.env - never into daemon.env, which every agent in the VM reads.
//
// Every run is sandboxed: the fake limactl of the devenv tests records the argv and (in capture mode) the
// standard input, and runs nothing on this machine, so no key reaches a VM and no VM is needed (CLAUDE.md
// rule 3).
package devenv_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// telemetryKeyTarget is the host target that delivers the key (PRD #646 decision 5).
const telemetryKeyTarget = "vm-telemetry-key"

// telemetryFakeKey is a value of the shape a Honeycomb ingest key has (hcaik_ and letters and digits), invented
// for these tests: it is built from parts so that no literal here pairs the variable's name with a value (gosec
// G101), and it is no real key (CLAUDE.md rule 3).
var telemetryFakeKey = "hcaik_" + strings.Repeat("0", 53)

// telemetryKeysOfTheShape are values of every shape a Honeycomb ingest key has (issue #764): Honeycomb spells an
// ingest key's prefix hc[x]ik_, where the character shown as [x] varies and is assigned at key creation, and then
// letters and digits (https://docs.honeycomb.io/api/authentication). Each is invented for these tests, built from
// parts so that no literal here pairs the variable's name with a value (gosec G101), and none is a real key
// (CLAUDE.md rule 3).
var telemetryKeysOfTheShape = []string{
	telemetryFakeKey,                   // the prefix these tests were first written with, hcaik_
	"hcbik_" + strings.Repeat("0", 53), // the prefix an EU environment's Ingest tab assigned (issue #764)
	"hczik_" + strings.Repeat("0", 53), // another middle character
	"hc7ik_" + strings.Repeat("0", 53), // a digit as the middle character
}

// telemetryKeyMarker is the substring each refused test value carries, so that the check that a refusal never prints
// the value has something to look for. It is letters alone, so that a value can carry it after its prefix and still
// be letters and digits there.
const telemetryKeyMarker = "mistypedkeymarker"

// telemetryKeyNotOfTheShape are values that name the variable but are no ingest key: each value but a bare prefix
// carries the marker a maintainer's mistyped value could carry, and none of them may be printed.
var telemetryKeyNotOfTheShape = []string{
	"the-marker-of-a-mistyped-key",
	"hcaik_" + "the-marker-of-a-mistyped-key",
	"hcaik_abc-def-marker",
	"hcaik_ab_c-marker",
	"hcaik_",
	"hcaik_ab c-marker",
	// Issue #764: a configuration key (hc[x]lk_) and a management key (hc[x]mk_) are no ingest key, a prefix with no
	// middle character (hcik_) and one with two (hcabik_) are none either, and an ingest key's prefix alone is
	// nothing to send.
	"hcbik_",
	"hcblk_" + telemetryKeyMarker,
	"hcbmk_" + telemetryKeyMarker,
	"hcik_" + telemetryKeyMarker,
	"hcabik_" + telemetryKeyMarker,
	// Issue #764: the middle character is one of the letters and digits the shape names, so a middle character
	// outside them - here a non-ASCII letter, which no character class a shell writes as a range may match by
	// accident - is no ingest key.
	"hc\u00e9ik_" + telemetryKeyMarker,
	// Issue #764: a shell-special character in the middle position is no ingest key either, whether a shell would
	// expand or glob it there ($, ?) or split on it (a space), or read it as part of an assignment (=, _): the shape
	// names letters and digits alone, and a newline in the middle would even add a second variable to the
	// EnvironmentFile the Collector reads.
	"hc$ik_" + telemetryKeyMarker,
	"hc=ik_" + telemetryKeyMarker,
	"hc ik_" + telemetryKeyMarker,
	"hc\"ik_" + telemetryKeyMarker,
	"hc\nik_" + telemetryKeyMarker,
	"hc_ik_" + telemetryKeyMarker,
	"hc?ik_" + telemetryKeyMarker,
	// Issue #764: a whole prefix is not enough: the tail after it is letters and digits alone, so a tail a shell
	// would take as more than the value - a newline and a second variable, an assignment, an expansion, a quote -
	// is no ingest key, and a newline would add a second variable to the EnvironmentFile.
	"hcbik_" + telemetryKeyMarker + "\nOTHER=1",
	"hcbik_" + telemetryKeyMarker + "=x",
	"hcbik_" + telemetryKeyMarker + "$x",
	"hcbik_" + telemetryKeyMarker + "\"",
}

// TestMakeVMTelemetryKeyRefusesWhatTheCollectorCouldNotUse pins the check before the write (PRD #646 decision 5):
// a value that is missing, empty or not of an ingest key's shape stops the target before any limactl call, the
// message says that nothing was written, and neither the output nor limactl's argv holds the value - a mistyped
// value may be a real credential of something else.
func TestMakeVMTelemetryKeyRefusesWhatTheCollectorCouldNotUse(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		unset []string          // names left out of make's environment entirely
		set   map[string]string // names make sees with another value
	}{
		{name: "no key at all", unset: []string{"HONEYCOMB_API_KEY"}},
		{name: "an empty key", set: map[string]string{"HONEYCOMB_API_KEY": ""}},
	}

	for _, value := range telemetryKeyNotOfTheShape {
		cases = append(cases, struct {
			name  string
			unset []string
			set   map[string]string
		}{
			name: "a value that is no ingest key: " + value,
			set:  map[string]string{"HONEYCOMB_API_KEY": value},
		})
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)

			env := sb.baseEnv()
			env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"
			env["HONEYCOMB_API_KEY"] = telemetryFakeKey

			for _, name := range tc.unset {
				delete(env, name)
			}

			for name, value := range tc.set {
				env[name] = value
			}

			stdout, stderr, err := runMake(t, []string{telemetryKeyTarget}, env)
			if err == nil {
				t.Fatalf("make %s exited 0 with %s: it must refuse before anything reaches the VM, so the VM keeps the key file it has instead of one the Collector cannot use (PRD #646 decision 5)\nstdout: %s\nstderr: %s",
					telemetryKeyTarget, tc.name, stdout, stderr)
			}

			text := stdout + stderr

			if !strings.Contains(text, "Nothing was written") {
				t.Errorf("make %s's refusal does not say that nothing was written: a maintainer whose key never reached the VM must not believe it did (PRD #646 decision 5)\nstdout: %s\nstderr: %s",
					telemetryKeyTarget, stdout, stderr)
			}

			if calls := invocations(sb.argvLogText(t), "limactl"); len(calls) != 0 {
				t.Errorf("make %s ran limactl %v although %s: the check comes before the first limactl call, so a refused run writes nothing in the VM (PRD #646 decision 5)",
					telemetryKeyTarget, calls[0], tc.name)
			}

			for _, value := range tc.set {
				if value != "" && strings.Contains(text, value) {
					t.Errorf("make %s's refusal prints the value it refused: a mistyped value may be a real credential of something else (CLAUDE.md rule 3, PRD #646 decision 5)\nstdout: %s\nstderr: %s",
						telemetryKeyTarget, stdout, stderr)
				}
			}
		})
	}
}

// TestMakeVMTelemetryKeyWritesTheKeyOnStandardInput pins the delivery (PRD #646 decision 5): a good key travels
// as the one HONEYCOMB_API_KEY= line on standard input, never on limactl's command line, the VM side installs it
// as root:otelcol, mode 0640, at /etc/shift2eu/otelcol.env through a temporary file beside it, and the output
// names the file, says the value is not shown and sends the maintainer to make deck-restart.
func TestMakeVMTelemetryKeyWritesTheKeyOnStandardInput(t *testing.T) {
	t.Parallel()

	for _, key := range telemetryKeysOfTheShape {
		t.Run("an ingest key "+telemetryKeyPrefix(key), func(t *testing.T) {
			t.Parallel()

			telemetryKeyOnStandardInput(t, newSandbox(t), key)
		})
	}
}

// telemetryKeyPrefix returns key's prefix alone, the hc[x]ik_ part: a subtest's name and a failure's message name
// the prefix, never the value, whose tail is the part a real key keeps secret (CLAUDE.md rule 3).
func telemetryKeyPrefix(key string) string { return key[:len("hcaik_")] }

// telemetryKeyOnStandardInput drives make vm-telemetry-key with key in sb's sandbox, whose fake limactl records the
// standard input and runs nothing on this machine, and pins where the key goes and what the run says about it.
func telemetryKeyOnStandardInput(t *testing.T, sb *sandbox, key string) {
	t.Helper()

	capture := filepath.Join(sb.root, "lima-capture")

	env := sb.baseEnv()
	env["PATH"] = sb.binDir + ":/usr/local/bin:/usr/bin:/bin"
	env["HONEYCOMB_API_KEY"] = key
	// The fake limactl records the standard input this recipe sends and runs nothing: the VM's install needs
	// root, and what it would do is pinned as the script's text below.
	env["SHIFT2EU_TEST_LIMA_CAPTURE"] = capture

	stdout, stderr, err := runMake(t, []string{telemetryKeyTarget}, env)
	if err != nil {
		t.Fatalf("make %s exited non-zero for an ingest key with the prefix %s, a value of the shape a Honeycomb ingest key has (hc[x]ik_ and letters and digits, issue #764): %v\nstdout: %s\nstderr: %s",
			telemetryKeyTarget, telemetryKeyPrefix(key), err, stdout, stderr)
	}

	text := stdout + stderr

	// The standard input is exactly the one line the Collector's EnvironmentFile reads.
	recorded, readErr := os.ReadFile(capture)
	if readErr != nil {
		t.Fatalf("make %s sent limactl nothing: the key travels on standard input, and nothing was recorded (PRD #646 decision 5): %v\nstdout: %s\nstderr: %s",
			telemetryKeyTarget, readErr, stdout, stderr)
	}

	const endOfCall = "\n--- end of call ---\n"

	sent, ok := strings.CutSuffix(string(recorded), endOfCall)
	if !ok {
		t.Fatalf("the fake limactl recorded %q, which does not end the way it records a call: this test cannot tell what make %s sent", string(recorded), telemetryKeyTarget)
	}

	want := "HONEYCOMB_API_KEY=" + key + "\n"
	if diff := cmp.Diff(want, sent); diff != "" {
		t.Errorf("make %s sent the wrong standard input to the VM (-want +got):\n%s\nThe key file holds one HONEYCOMB_API_KEY=<key> line, which the Collector's EnvironmentFile= reads (PRD #646 decision 5)",
			telemetryKeyTarget, diff)
	}

	// The key never reaches a command line, which make prints on a failing line and a log keeps.
	log := sb.argvLogText(t)

	if strings.Contains(log, key) {
		t.Errorf("the key reached a command line: make %s handed limactl (or another tool) an argument holding the value. It travels on standard input alone (CLAUDE.md rule 3, PRD #646 decision 5)\n%s",
			telemetryKeyTarget, log)
	}

	if strings.Contains(text, key) {
		t.Errorf("make %s's output holds the key: a value that reaches a pane, a terminal's scrollback or a log has to be rotated (CLAUDE.md rule 3)\nstdout: %s\nstderr: %s",
			telemetryKeyTarget, stdout, stderr)
	}

	// The success line: the file, that the value is not shown, and the step that applies it.
	for _, want := range []struct{ fragment, why string }{
		{fragment: otelcolKeyFilePath, why: "the file the key was written to"},
		{fragment: "not shown", why: "that the output never shows the value"},
		{fragment: "make deck-restart", why: "the step that starts the Collector and writes the daemon's drop-in (PRD #646 decision 4)"},
	} {
		if !strings.Contains(text, want.fragment) {
			t.Errorf("make %s's output does not say %q (%s), so a maintainer cannot tell where the key went, that it was not printed, or what to run next (PRD #646 decisions 4 and 5)\nstdout: %s\nstderr: %s",
				telemetryKeyTarget, want.fragment, want.why, stdout, stderr)
		}
	}

	// The VM side, which needs root and so is pinned as text: where it installs, with which owner, group and
	// mode, and that it writes a temporary file beside the target and moves it into place.
	script := telemetryKeyVMScript(t, sb)

	for _, want := range []struct {
		fragments []string
		why       string
	}{
		{fragments: []string{otelcolKeyFilePath}, why: "the target the Collector's EnvironmentFile reads"},
		{
			fragments: []string{"chown root:" + otelcolSystemUser, "install -o root -g " + otelcolSystemUser},
			why:       "the owner and the group: root's, and the Collector's, which is what keeps the key out of the VM user's files and readable to the unit",
		},
		{
			fragments: []string{"chmod 0640", "-m 0640"},
			why:       "the mode: the owner reads and writes, the group reads, no one else does",
		},
		{fragments: []string{"mktemp"}, why: "the temporary file, so a half-written key file never sits where the Collector reads"},
	} {
		if !slices.ContainsFunc(want.fragments, func(fragment string) bool { return strings.Contains(script, fragment) }) {
			t.Errorf("the script make %s sends the VM holds none of %q (%s), so the key would land with the wrong owner, group or mode, or a failed write would leave a broken file where the Collector reads it (PRD #646 decision 5)\n%s",
				telemetryKeyTarget, want.fragments, want.why, script)
		}
	}

	// The move has to put the temporary file where the Collector reads: its target is the key file's path itself, or
	// the variable the script assigns that path to. A move whose target is the folder, or another variable, leaves
	// the key beside the file the unit's EnvironmentFile reads, and the Collector starts without one.
	if !telemetryKeyMovedIntoPlace(script) {
		t.Errorf("the script make %s sends the VM runs no `mv` whose target is the key file %s (the path itself, or a variable the script assigns it to), so the temporary file never lands where the Collector reads the key (PRD #646 decision 5)\n%s",
			telemetryKeyTarget, otelcolKeyFilePath, script)
	}

	// The symlink refusal has to be a real test of the path, not the two letters in a message: `[ -L `, `[ ! -L `,
	// `test -L` or `test ! -L` is what refuses a link, and a search for `-L` alone is satisfied by any word holding
	// them, so the check would pass on a script that refuses nothing.
	if !telemetrySymlinkTest.MatchString(script) {
		t.Errorf("the script make %s sends the VM holds no symlink test of the target or its folder (want `[ -L `, `[ ! -L `, `test -L` or `test ! -L`), so a link at %s or a folder that is one can carry the write elsewhere, outside the one file the key belongs in (PRD #646 decision 5)\n%s",
			telemetryKeyTarget, otelcolKeyFilePath, script)
	}

	for _, forbidden := range []string{"daemon.env", ".config/dot-agent-deck"} {
		if strings.Contains(script, forbidden) {
			t.Errorf("the script make %s sends the VM names %q: the key goes to %s alone, never to daemon.env or the deck's key directory, which every login shell and every agent in the VM reads (PRD #646 decisions 4 and 5)\n%s",
				telemetryKeyTarget, forbidden, otelcolKeyFilePath, script)
		}
	}
}

// telemetrySymlinkTest matches a real symlink test of a path in the VM-side script: `[ -L <path>`, `[ ! -L <path>`,
// `test -L <path>` or `test ! -L <path>`. The two letters alone are no such test: a message that names a symlink,
// or an `ls -L`, would satisfy a search for them and the refusal would go untested.
var telemetrySymlinkTest = regexp.MustCompile(`(\[[ \t]+!?[ \t]*-L[ \t]|test[ \t]+(![ \t]+)?-L[ \t])`)

// telemetryKeyMove matches a shell `mv` call in the VM-side script, capturing the file it moves onto: the call's last
// argument, with whatever quotes the script puts around it.
var telemetryKeyMove = regexp.MustCompile(`(?:^|[\s;&|(])mv[ \t]+(?:-[A-Za-z]+[ \t]+)*\S+[ \t]+("[^"]+"|'[^']+'|[^ \t;&|)]+)`)

// telemetryKeyAssignment matches a shell assignment in the VM-side script: the variable's name and its value, quoted or
// bare. The script's own variables are how it spells the key file's path.
var telemetryKeyAssignment = regexp.MustCompile(`(?:^|[\s;&|(])([A-Za-z_][A-Za-z0-9_]*)=("[^"]*"|'[^']*'|[^ \t;&|)]*)`)

// telemetryKeyMovedIntoPlace reports whether the VM-side script moves its temporary file onto the key file: an `mv`
// whose target is the key file's path itself, or a variable the script assigns that path to - `d=/etc/shift2eu` and
// `f="$d/otelcol.env"` are the spelling the script uses. A target that resolves to anything else is no move into
// place.
func telemetryKeyMovedIntoPlace(script string) bool {
	values := map[string]string{}

	for _, match := range telemetryKeyAssignment.FindAllStringSubmatch(script, -1) {
		values[match[1]] = match[2]
	}

	for _, match := range telemetryKeyMove.FindAllStringSubmatch(script, -1) {
		if telemetryKeyExpanded(match[1], values) == otelcolKeyFilePath {
			return true
		}
	}

	return false
}

// telemetryKeyExpanded returns value without its quotes and with the variables the script assigns expanded, a few
// rounds deep: the script spells the key file's path through its folder's variable, as a shell reads it.
func telemetryKeyExpanded(value string, values map[string]string) string {
	names := slices.Sorted(maps.Keys(values))

	for range 8 {
		grown := false

		for _, name := range names {
			for _, form := range []string{"${" + name + "}", "$" + name} {
				if !strings.Contains(value, form) {
					continue
				}

				value = strings.ReplaceAll(value, form, strings.Trim(values[name], `"'`))
				grown = true
			}
		}

		if !grown {
			break
		}
	}

	return strings.Trim(value, `"'`)
}

// telemetryKeyVMScript returns the text of the script make vm-telemetry-key hands the VM, from the argv the fake
// limactl recorded.
func telemetryKeyVMScript(t *testing.T, sb *sandbox) string {
	t.Helper()

	calls := invocations(sb.argvLogText(t), "limactl")
	if len(calls) == 0 {
		t.Fatalf("make %s ran no limactl call, so this test cannot read the script that installs the key (PRD #646 decision 5)", telemetryKeyTarget)
	}

	return strings.Join(calls[0], " ")
}

// TestMakefileGatesTheTelemetryKey pins the two lists a target that carries a credential belongs to (issue #227,
// issue #402, PRD #646 decision 5): HOST_TARGETS, so make refuses it anywhere in the workspace, and
// ENVRC_GUARD_TARGETS, so it refuses a host-clone .envrc that reads the key from somewhere else.
func TestMakefileGatesTheTelemetryKey(t *testing.T) {
	t.Parallel()

	text := readRepoFile(t, makefilePath)

	for _, list := range []struct{ name, why string }{
		{name: "HOST_TARGETS", why: "a target whose recipe runs limactl on the Mac must refuse a run from the workspace, whose files the agents can edit (issue #227)"},
		{name: "ENVRC_GUARD_TARGETS", why: "a target that carries a credential must refuse a host-clone .envrc that reads it from a file outside the clone or through a symlink (issue #402)"},
	} {
		if !slices.Contains(makefileAssignmentWords(t, text, list.name), telemetryKeyTarget) {
			t.Errorf("%s: %s does not name %s, so %s (PRD #646 decision 5)",
				makefilePath, list.name, telemetryKeyTarget, list.why)
		}
	}

	if !slices.Contains(makefilePhonyTargets(text), telemetryKeyTarget) {
		t.Errorf("%s: no .PHONY declaration names %s, so a file or directory with that name would hide the target and the key would silently not be delivered (PRD #646 decision 5)", makefilePath, telemetryKeyTarget)
	}

	lines := strings.Split(text, "\n")

	declared := false

	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), telemetryKeyTarget+":") {
			continue
		}

		declared = true

		if !strings.Contains(line, "## ") {
			t.Errorf("%s: %s has no ## help line, so it does not appear in make help with the other host targets (PRD #646 decision 5): %s",
				makefilePath, telemetryKeyTarget, strings.TrimSpace(line))
		}
	}

	if !declared {
		t.Errorf("%s declares no %s target, so the maintainer has no way to put the ingest key on the VM overnight, and PRD #646 decision 5's make target does not exist (the one-by-hand route needs a read -rs prompt and sudo install)",
			makefilePath, telemetryKeyTarget)
	}
}

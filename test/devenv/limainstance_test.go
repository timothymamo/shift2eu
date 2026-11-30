// The LIMA_INSTANCE check of every Makefile target that reads it (issue #252).
//
// make vm-up must refuse a LIMA_INSTANCE that is not letters, digits, '.', '_' and '-', starting with a
// letter or digit, before it calls limactl at all: an empty name matches the empty line an empty listing
// prints, a leading dash reads as an option, a slash as a path. Every other target that reads LIMA_INSTANCE
// (vm-shell, vm-env, vm-claude-settings, vm-init, vm-gh-wrapper, deck, deck-restart, vm-stop, vm-delete and
// the agents-token* targets) must refuse it the same way, each in its own first recipe line and through the
// shared check: some of them read the value in make-level $(...) expansions as well, so a value that is not
// refused first is a value that runs its command or reaches limactl as an option. Issue #252 found the
// targets that interpolated it unchecked; these tests keep every one of them refusing.
//
// These tests run make against the repository's own Makefile, in a clone inside a sandbox, with fakes that
// record every command they are asked to run and run nothing: an invalid value must stop the target before
// any of those is reached. The refusal is pinned on two substrings only - "invalid LIMA_INSTANCE" and the
// rule itself - so one shared check may serve every target and the target's own prefix stays free. A value
// reaches make on its command line, the way a maintainer types it, or in make's environment alone, the way
// direnv exports it on the host: both must be refused, and both are pinned.
//
// make vm-up has refused the plain invalid names since issue #237, and make vm-create does too, in its own
// first recipe line and so before the vm-env-check sub-make (issues #252, #258). Neither may pass the values
// that carry a command: make expands them in its own $(...) expansions before any recipe sees them, so the
// raw value has to be what is checked. Nor may any target pass a name holding a control character, whatever
// the host's make does with whitespace: a space, a tab, a newline, a carriage return, a vertical tab and a
// form feed are all refused (issue #252 review). vm-env-check is not in the list: it reads no LIMA_INSTANCE
// and calls no limactl.
package devenv_test

import (
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// limaInstanceRule is the sentence every refusal has to carry, whichever target it comes from: the wording
// make vm-up has used since issue #237. The check may name the target in front of "invalid LIMA_INSTANCE",
// but the rule it states is the same one everywhere.
const limaInstanceRule = "a Lima instance name is letters, digits, '.', '_' and '-', starting with a letter or digit"

// limaInstanceMarker is the file a value that reaches a shell, or that make expands itself, creates: the
// recipes that interpolate LIMA_INSTANCE in double quotes make $(touch ...) a command substitution, and a
// value make expands runs it while the expansion stands.
const limaInstanceMarker = "PWNED"

// invalidLimaInstances are the values no target may accept, each named for what it is. Three of them carry
// a command on purpose: LIMA_INSTANCE is spliced into shell text and some recipes read it in make's own
// $(...) expansions, so a value that is not validated before either is a value that runs its command. The
// control characters are there for the same reason: whitespace decides whether make counts a value as one
// word, and $(if) strips more of it than $(words) splits on in some makes, so a name holding one must be
// refused by the rule itself, never by what the host's make happens to do with it.
var invalidLimaInstances = []struct {
	name  string
	value string
}{
	{name: "an empty name", value: ""},
	{name: "a name that reads as an option", value: "-rf"},
	{name: "a name that asks for help", value: "--help"},
	{name: "a name with a space", value: "a b"},
	{name: "a name with a tab", value: "a\tb"},
	{name: "a name with a newline", value: "a\nb"},
	{name: "a name with a carriage return", value: "a\rb"},
	{name: "a name with a vertical tab", value: "a\vb"},
	{name: "a name with a form feed", value: "a\fb"},
	{name: "a name with a single quote", value: "x'y"},
	{name: "a name with a slash", value: "a/b"},
	{name: "a name with a leading dot", value: ".hidden"},
	{name: "a name make expands to the empty string", value: "x$(touch " + limaInstanceMarker + ")"},
	{name: "a name the shell would run", value: "x$$(touch " + limaInstanceMarker + ")"},
	{name: "a name make would run", value: "x$(shell touch " + limaInstanceMarker + ")"},
}

// TestMakeRefusesAnInvalidLimaInstanceOnEveryTarget pins issue #252: every target that reads LIMA_INSTANCE
// refuses a value that is not an instance name before it runs anything. The run exits non-zero, says
// "invalid LIMA_INSTANCE" and the rule on stderr, records no command in the sandbox's argv log (limactl, and
// the launchctl, sudo and scripts of the token targets too) and creates no marker file, so the value never
// reached a shell and no limactl read it as an option, a path or nothing at all. The value reaches make on
// its command line, which is how a maintainer types it; vm-stop and agents-token-refresh-install are run a
// second time with it in make's environment alone, which is how direnv exports it on the host, because the
// host path must not be the one that skips the check (issue #252 review).
//
// The targets come from the Makefile itself (limaInstanceTargets, issue #313): a target added there that reads
// the name is run here without anyone remembering to add it, and the fixture below says how to run it.
func TestMakeRefusesAnInvalidLimaInstanceOnEveryTarget(t *testing.T) {
	t.Parallel()

	body := readRepoFile(t, makefilePath)

	derived := limaInstanceTargets(makeRules(body), makeDefinitions(body))
	if len(derived) == 0 {
		t.Fatal("no target of the Makefile reads LIMA_INSTANCE, so this test pins nothing: either the parser stopped finding recipes or the targets went away (issue #313)")
	}

	for _, target := range derived {
		tc, ok := limaInstanceFixtures[target]
		if !ok {
			t.Errorf("make %s reads LIMA_INSTANCE but this test has no fixture for it, so nothing pins that it refuses an invalid name: add one to limaInstanceFixtures (issue #313)", target)

			continue
		}

		t.Run(target, func(t *testing.T) {
			t.Parallel()

			f := tc.fixture(t)

			deliveries := []limaInstanceDelivery{onTheCommandLine}
			if tc.fromEnv {
				deliveries = append(deliveries, inTheEnvironment)
			}

			for _, delivery := range deliveries {
				// The values share the fixture and run one after the other: each of them has to stop before
				// anything runs, so none of them leaves state that another could trip over.
				for _, bad := range invalidLimaInstances {
					assertLimaInstanceRefused(t, f, target, delivery, bad.name, bad.value)
				}
			}
		})
	}

	// And the other way, so the two cannot drift apart: a fixture for a target the Makefile no longer holds is
	// a test of nothing.
	for _, target := range slices.Sorted(maps.Keys(limaInstanceFixtures)) {
		if !slices.Contains(derived, target) {
			t.Errorf("limaInstanceFixtures holds a fixture for make %s, which no longer reads LIMA_INSTANCE: the target was renamed or its recipe changed, and this test would run nothing for it (issue #313)", target)
		}
	}
}

// limaInstanceFixtures says how this package runs each target that reads LIMA_INSTANCE: the fixture whose sandbox
// records every command the recipe runs, and whether the target is run a second time with the instance in make's
// environment alone. The target list itself is the Makefile's (limaInstanceTargets): this map only says where.
var limaInstanceFixtures = map[string]struct {
	fixture func(t *testing.T) *limaTargetFixture
	fromEnv bool // also run every invalid value with LIMA_INSTANCE in make's environment alone
}{
	"vm-up": {fixture: newLimaVMFixture},
	// vm-create refuses an invalid name in its own first recipe line, before the vm-env-check sub-make
	// and so before any limactl call (issues #252, #258).
	"vm-create":          {fixture: newLimaVMFixture},
	"vm-env":             {fixture: newLimaVMFixture},
	"vm-shell":           {fixture: newLimaMakeFixture},
	"vm-claude-settings": {fixture: newLimaMakeFixture},
	"vm-init":            {fixture: newLimaMakeFixture},
	"vm-gh-wrapper":      {fixture: newLimaMakeFixture},
	// The notifier's two targets (issue #644) read the instance as every host target does: make
	// vm-notify-key hands the Telegram pair to the VM, and make vm-notify reinstalls the root-owned copy
	// and the units, so both must refuse a name limactl could read as an option or a path.
	"vm-notify":     {fixture: newLimaMakeFixture},
	"vm-notify-key": {fixture: newLimaMakeFixture},
	// The Collector's ingest key (PRD #646 decision 5): like vm-notify-key, the target reads the instance
	// for the limactl call that carries the key, so it has to refuse a name limactl could read as an option
	// or a path before it reads anything.
	"vm-telemetry-key": {fixture: newLimaMakeFixture},
	// The machine metrics' switch (PR #768, PRD #646 M3): one limactl call that runs the installed script, so an
	// instance name limactl could read as an option or a path has to be refused before it.
	"vm-machine-metrics":            {fixture: newLimaMakeFixture},
	"vm-pi-tester":                  {fixture: newLimaMakeFixture},
	"deck":                          {fixture: newLimaMakeFixture},
	"deck-restart":                  {fixture: newLimaMakeFixture},
	"vm-stop":                       {fixture: newLimaMakeFixture, fromEnv: true},
	"vm-delete":                     {fixture: newLimaMakeFixture},
	"vm-boot-install":               {fixture: newLimaHostLayoutFixture},
	"vm-boot-uninstall":             {fixture: newLimaHostLayoutFixture},
	"vm-agents-token-ssh":           {fixture: newLimaHostLayoutFixture},
	"vm-agents-token-ssh-uninstall": {fixture: newLimaHostLayoutFixture},
	"agents-token":                  {fixture: newLimaMintingTokenFixture},
	// The refresh runs in the foreground, so the fixture's fake GitHub refuses the mint: a run that is
	// not refused first stops on that refusal instead of minting until the test ends.
	"agents-token-refresh":       {fixture: newLimaRefusedMintTokenFixture},
	"agents-token-refresh-start": {fixture: newLimaMintingTokenFixture},
	// The install is the second target run from make's environment too: it is the one that runs sudo and
	// launchctl, so the host path has to reach the same refusal as the command-line one.
	"agents-token-refresh-install":   {fixture: newLimaLaunchdFixture, fromEnv: true},
	"agents-token-refresh-uninstall": {fixture: newLimaLaunchdFixture},
}

// TestMakeRunsLimactlForAValidLimaInstance pins the other half of issue #252: a name of the rule's own shape
// still reaches limactl, unchanged, on a cheap target that runs nothing else. The check must refuse the
// values no instance can carry, not the ones it can: '.' and '_' are part of a name.
func TestMakeRunsLimactlForAValidLimaInstance(t *testing.T) {
	t.Parallel()

	const instance = "shift2eu-test_1.2"

	cases := []struct {
		name     string
		target   string
		delivery limaInstanceDelivery
		want     []string
	}{
		{name: "vm-stop on the command line", target: "vm-stop", delivery: onTheCommandLine, want: []string{"stop", instance}},
		{name: "vm-stop from the environment", target: "vm-stop", delivery: inTheEnvironment, want: []string{"stop", instance}},
		{name: "vm-delete on the command line", target: "vm-delete", delivery: onTheCommandLine, want: []string{"delete", "--force", instance}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newLimaMakeFixture(t)

			stdout, stderr, err := tc.delivery.run(t, f, tc.target, instance)
			if err != nil {
				t.Fatalf("make %s with LIMA_INSTANCE %s set to %q: %v\nstdout: %s\nstderr: %s", tc.target, tc.delivery.how, instance, err, stdout, stderr)
			}

			if diff := cmp.Diff([][]string{tc.want}, invocations(f.sb.argvLogText(t), "limactl")); diff != "" {
				t.Errorf("make %s with LIMA_INSTANCE %s set to %q ran the wrong limactl calls (-want +got):\n%s\nan instance name the rule allows must still reach limactl, unchanged (issue #252)", tc.target, tc.delivery.how, instance, diff)
			}
		})
	}
}

// TestAgentsAppTokenScriptRefusesAnInvalidLimaInstance pins issue #396's third follow-up: dev/agents-app-token.sh
// is run directly too - the LaunchDaemon's plist runs it, and docs/dev-environment.md shows it - and LIMA_INSTANCE
// becomes part of the state directory's lock, pid and log names and of every message. The Makefile's targets refuse
// a name the LIMA_INSTANCE_RULE does not allow before they run anything; the script the targets exec must refuse
// the same values, with the same wording and naming the variable, before it mints, writes the VM or touches the
// state directory, or a maintainer who runs the script itself gets a lock and a token file named after a value no
// target would have accepted. A name of the rule's own shape still runs as it does today.
func TestAgentsAppTokenScriptRefusesAnInvalidLimaInstance(t *testing.T) {
	t.Parallel()

	for _, bad := range invalidLimaInstances {
		t.Run(bad.name, func(t *testing.T) {
			t.Parallel()

			f := newMintFixture(t)
			f.env["LIMA_INSTANCE"] = bad.value

			stdout, stderr, err := f.sb.run(t, scriptPath(t, agentsMintScript), []string{"mint"}, f.env, "")
			if err == nil {
				t.Fatalf("dev/agents-app-token.sh mint exited 0 with LIMA_INSTANCE set to %s (%q): the value names the lock, pid and log files of the refresh and reaches every message, and make refuses it before the script runs, so the script itself must refuse it too, before it mints anything (issue #396)\nstdout: %s\nstderr: %s",
					bad.name, bad.value, stdout, stderr)
			}

			for _, want := range []string{"invalid LIMA_INSTANCE", limaInstanceRule} {
				if !strings.Contains(stderr, want) {
					t.Errorf("dev/agents-app-token.sh mint with LIMA_INSTANCE set to %s (%q) does not say %q on stderr, so a maintainer who runs the script itself cannot tell which variable to fix nor what a Lima instance name may hold: the refusal must carry the wording make's LIMA_INSTANCE_CHECK uses (issue #396)\nstdout: %s\nstderr: %s",
						bad.name, bad.value, want, stdout, stderr)
				}
			}

			if minted := f.api.minted(); len(minted) != 0 {
				t.Errorf("dev/agents-app-token.sh mint with LIMA_INSTANCE set to %s (%q) minted %d token(s): the refusal must come before the script does anything (issue #396)", bad.name, bad.value, len(minted))
			}

			if calls := invocations(f.sb.argvLogText(t), "limactl"); len(calls) != 0 {
				t.Errorf("dev/agents-app-token.sh mint with LIMA_INSTANCE set to %s (%q) ran limactl, so the value reached the VM: %v (issue #396)", bad.name, bad.value, calls)
			}

			if _, statErr := os.Stat(f.sb.vmPath(agentsTokenFile)); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("dev/agents-app-token.sh mint with LIMA_INSTANCE set to %s (%q) wrote %s into the VM: a refused run writes nothing anywhere (issue #396) (stat: %v)",
					bad.name, bad.value, agentsTokenFile, statErr)
			}

			if _, statErr := os.Stat(filepath.Join(f.sb.hostHome, limaInstanceMarker)); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("dev/agents-app-token.sh mint with LIMA_INSTANCE set to %s (%q) created %s in its working directory: the value reached a shell, so a name that carries a command runs it (issue #396) (stat: %v)",
					bad.name, bad.value, limaInstanceMarker, statErr)
			}
		})
	}
}

// TestAgentsAppTokenScriptRefusesAnInvalidLimaInstanceForTheRefresh pins the same refusal for the command the
// LaunchDaemon and make agents-token-refresh run, dev/agents-app-token.sh refresh: the refresh holds the lock and
// writes the pid and log files the instance names, so a name the rule does not allow must stop it before it takes
// any of them. The fixture's fake GitHub refuses every mint, so a run that is not refused first stops by itself
// instead of refreshing until the test ends.
func TestAgentsAppTokenScriptRefusesAnInvalidLimaInstanceForTheRefresh(t *testing.T) {
	t.Parallel()

	f := newMintFixture(t)
	f.api.refuseMintsWith(http.StatusUnauthorized)
	f.env["LIMA_INSTANCE"] = "a b"
	f.env["SHIFT2EU_AGENTS_TOKEN_CHECK_SECONDS"] = "1"

	stdout, stderr, err := f.sb.run(t, scriptPath(t, agentsMintScript), []string{"refresh"}, f.env, "")
	if err == nil {
		t.Fatalf("dev/agents-app-token.sh refresh exited 0 with LIMA_INSTANCE set to %q: the refresh names its lock, pid and log files after the instance, so it must refuse a name the rule does not allow before it takes any of them (issue #396)\nstdout: %s\nstderr: %s",
			f.env["LIMA_INSTANCE"], stdout, stderr)
	}

	for _, want := range []string{"invalid LIMA_INSTANCE", limaInstanceRule} {
		if !strings.Contains(stderr, want) {
			t.Errorf("dev/agents-app-token.sh refresh with LIMA_INSTANCE set to %q does not say %q on stderr, so a maintainer whose LaunchDaemon stopped on it cannot tell which variable to fix (issue #396)\nstdout: %s\nstderr: %s",
				f.env["LIMA_INSTANCE"], want, stdout, stderr)
		}
	}

	if minted := f.api.minted(); len(minted) != 0 {
		t.Errorf("dev/agents-app-token.sh refresh with LIMA_INSTANCE set to %q minted %d token(s) before it refused the name: the check must come before the refresh takes the lock or mints (issue #396)", f.env["LIMA_INSTANCE"], len(minted))
	}
}

// TestAgentsAppTokenScriptRunsAValidLimaInstance pins the other half: a name of the rule's own shape, which the
// Makefile's check accepts, must still mint. '.' and '_' are part of a name, and the check must refuse the values
// no instance can carry, not the ones it can (issue #396).
func TestAgentsAppTokenScriptRunsAValidLimaInstance(t *testing.T) {
	t.Parallel()

	for _, instance := range []string{"shift2eu", "shift2eu-test_1.2", "9"} {
		t.Run(instance, func(t *testing.T) {
			t.Parallel()

			f := newMintFixture(t)
			f.env["LIMA_INSTANCE"] = instance

			stdout, stderr, err := f.sb.run(t, scriptPath(t, agentsMintScript), []string{"mint"}, f.env, "")
			if err != nil {
				t.Fatalf("dev/agents-app-token.sh mint with LIMA_INSTANCE=%q: %v\nstdout: %s\nstderr: %s", instance, err, stdout, stderr)
			}

			if minted := f.api.minted(); len(minted) != 1 {
				t.Errorf("dev/agents-app-token.sh mint with LIMA_INSTANCE=%q minted %d token(s), want one: a name the rule allows must run as before (issue #396)", instance, len(minted))
			}

			line, ok := tokenLine(f.sb.vmPath(agentsTokenFile))
			if !ok || line == "" {
				t.Errorf("dev/agents-app-token.sh mint with LIMA_INSTANCE=%q wrote no token into the VM: a name the rule allows must run as before (issue #396)\nstderr: %s", instance, stderr)
			}
		})
	}
}

// limaInstanceDelivery is how a test hands an instance to make: as a command-line assignment, which is how a
// maintainer types it, or in make's environment alone, which is how direnv exports it on the host. Both paths
// must reach the same check, so both are pinned.
type limaInstanceDelivery struct {
	// how names the delivery in a failure message, after "LIMA_INSTANCE set".
	how string
	run func(t *testing.T, f *limaTargetFixture, target, instance string) (string, string, error)
}

var (
	onTheCommandLine = limaInstanceDelivery{
		how: "on make's command line",
		run: func(t *testing.T, f *limaTargetFixture, target, instance string) (string, string, error) {
			t.Helper()

			return f.run(t, target, instance)
		},
	}
	inTheEnvironment = limaInstanceDelivery{
		how: "in make's environment",
		run: func(t *testing.T, f *limaTargetFixture, target, instance string) (string, string, error) {
			t.Helper()

			return f.runFromEnv(t, target, instance)
		},
	}
)

// assertLimaInstanceRefused fails unless make refused instance for target, naming the run by value, what the
// value stands for and how it reached make: a non-zero exit, "invalid LIMA_INSTANCE" and the rule on stderr,
// no command in the sandbox's argv log, and no marker file in the directory the recipe ran in.
func assertLimaInstanceRefused(t *testing.T, f *limaTargetFixture, target string, delivery limaInstanceDelivery, name, instance string) {
	t.Helper()

	f.clearMarker(t)

	// The values of one target share its fixture, so only what this run appended to the argv log is
	// this run's: the values before it may have recorded the commands they let through.
	before := f.sb.argvLogText(t)

	stdout, stderr, err := delivery.run(t, f, target, instance)
	if err == nil {
		t.Errorf("make %s with LIMA_INSTANCE set %s to %s (%q) exited 0: an invalid instance name must stop the target before it runs anything, or limactl reads it as an option, a path or nothing at all, and the name that is used is not the one LIMA_INSTANCE asks for (issue #252)\nstdout: %s\nstderr: %s",
			target, delivery.how, name, instance, stdout, stderr)
	}

	for _, want := range []string{"invalid LIMA_INSTANCE", limaInstanceRule} {
		if !strings.Contains(stderr, want) {
			t.Errorf("make %s with LIMA_INSTANCE set %s to %s (%q) does not say %q on stderr, so a maintainer cannot tell which variable to fix nor what a Lima instance name may hold (issue #252)\nstdout: %s\nstderr: %s",
				target, delivery.how, name, instance, want, stdout, stderr)
		}
	}

	if after := f.sb.argvLogText(t); after != before {
		t.Errorf("make %s with LIMA_INSTANCE set %s to %s (%q) ran a command although it must refuse the name first: every command the recipe runs goes through a fake that records it, and this run recorded these (issue #252)\n%s",
			target, delivery.how, name, instance, strings.TrimPrefix(after, before))
	}

	if _, statErr := os.Stat(f.marker()); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("make %s with LIMA_INSTANCE set %s to %s (%q) created %s: the value reached a shell or a make expansion before it was checked, so a name that carries a command runs it (issue #252) (stat: %v)",
			target, delivery.how, name, instance, f.marker(), statErr)
	}
}

// limaTargetFixture is one environment for a run of one target that reads LIMA_INSTANCE: where make runs, the
// environment it runs with, the arguments the target needs besides the instance, and the sandbox whose argv
// log records every command the recipe ran.
type limaTargetFixture struct {
	sb   *sandbox
	env  map[string]string
	dir  string   // where make runs: a clone of the Makefile inside the sandbox
	args []string // make arguments besides the target, such as a fixture's AGENTS_TOKEN_LAUNCHD_DIR
}

// run runs target with instance on make's command line, the way a maintainer passes it, under the fixture's
// environment alone.
func (f *limaTargetFixture) run(t *testing.T, target, instance string) (string, string, error) {
	t.Helper()

	args := append(slices.Clone(f.args), "LIMA_INSTANCE="+instance, target)

	return runMakeIn(t, f.dir, args, f.env)
}

// runFromEnv runs target with instance in make's environment alone, the way direnv exports it on the host,
// and no command-line assignment, so make reads the value it inherits. make runs with the fixture's
// environment and never the test process's own (runMakeIn, envList), so the value set here is the only
// LIMA_INSTANCE it sees: nothing of this machine's can stand in for it.
func (f *limaTargetFixture) runFromEnv(t *testing.T, target, instance string) (string, string, error) {
	t.Helper()

	env := make(map[string]string, len(f.env)+1)
	for name, value := range f.env {
		env[name] = value
	}

	env["LIMA_INSTANCE"] = instance

	args := append(slices.Clone(f.args), target)

	return runMakeIn(t, f.dir, args, env)
}

// marker is the file a value that reached a shell, or that make expanded, would create: the recipe runs in
// dir, so a substitution it makes lands here.
func (f *limaTargetFixture) marker() string {
	return filepath.Join(f.dir, limaInstanceMarker)
}

// clearMarker removes the marker an earlier value of the same target left behind, so the next one is charged
// only with what its own run created.
func (f *limaTargetFixture) clearMarker(t *testing.T) {
	t.Helper()

	if err := os.Remove(f.marker()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("remove %s left by an earlier value: %v", f.marker(), err)
	}
}

// recordingLimactl stands in for limactl in these tests: it records its argv, and which of the credentials
// these tests work with are set in its own environment (limactlEnvProbe: names only, never a value), and exits
// 0 without running anything, so a test pins which command lines and which environment a recipe gives it,
// never what a VM on this machine would do.
const recordingLimactl = `#!/bin/sh
{
  printf 'tool=limactl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
` + limactlEnvProbe + `exit 0
`

// newLimaHostLayoutFixture builds the host's own layout for a target that runs on the Mac with the maintainer's
// credentials in reach: newHostLayout's two clones, its recording limactl and its fakes of launchctl, sudo,
// plutil, sleep and systemctl. An invalid LIMA_INSTANCE must refuse the target here as it does anywhere else, in
// its first recipe line and before any of those fakes records a call (issues #252, #313). The layout's recording
// git goes: make reads git itself while it parses the file, and that is no command the recipe ran.
func newLimaHostLayoutFixture(t *testing.T) *limaTargetFixture {
	t.Helper()

	l := newHostLayout(t)

	if err := os.Remove(filepath.Join(l.sb.binDir, "git")); err != nil {
		t.Fatalf("remove the recording git from %s: %v", l.sb.binDir, err)
	}

	return &limaTargetFixture{sb: l.sb, env: l.env, dir: l.root}
}

// newLimaMakeFixture builds one environment for a target that reads LIMA_INSTANCE and needs nothing but
// limactl to run: a clone of the Makefile and the two scripts make vm-gh-wrapper generates its work from
// inside the sandbox, the recording limactl first on PATH, and no credential of this machine in the
// environment. The clone is the host clone the target must run from (issue #227): it lies outside the sandbox's
// workspace, whose checkout WORKSPACE_REPO names.
func newLimaMakeFixture(t *testing.T) *limaTargetFixture {
	t.Helper()

	sb := newSandbox(t)
	writeFileMode(t, filepath.Join(sb.binDir, "limactl"), []byte(recordingLimactl), 0o700)

	dir := filepath.Join(sb.root, "clone")
	writeFileMode(t, filepath.Join(dir, makefilePath), []byte(readRepoFile(t, makefilePath)), 0o600)
	writeFileMode(t, filepath.Join(dir, vmGHWrapperScript), []byte(readRepoFile(t, vmGHWrapperScript)), 0o755)
	writeFileMode(t, filepath.Join(dir, ghWrapperScript), []byte(readRepoFile(t, ghWrapperScript)), 0o755)

	return &limaTargetFixture{sb: sb, env: sb.baseEnv(), dir: dir}
}

// newLimaVMFixture builds the fixture the vm-up tests use: the throwaway clone in its own git repository,
// the fake limactl that answers a listing and a status, and the fake VM_ENV credentials the prerequisite
// vm-env-check of vm-env and vm-create needs to pass.
func newLimaVMFixture(t *testing.T) *limaTargetFixture {
	t.Helper()

	f := newVMUpFixture(t, "", "Stopped")

	return &limaTargetFixture{sb: f.sb, env: f.env, dir: f.root}
}

// newLimaMintingTokenFixture builds the token fixture with a fake GitHub that mints.
func newLimaMintingTokenFixture(t *testing.T) *limaTargetFixture {
	t.Helper()

	return newLimaTokenFixture(t, 0)
}

// newLimaRefusedMintTokenFixture builds the token fixture with a fake GitHub that refuses every mint as a
// permanent failure (401): a refresh that is not refused first stops on it instead of minting in a loop
// until the test ends.
func newLimaRefusedMintTokenFixture(t *testing.T) *limaTargetFixture {
	t.Helper()

	return newLimaTokenFixture(t, http.StatusUnauthorized)
}

// newLimaTokenFixture builds one environment for the agents-token targets: the sandbox's token fixture with
// the invented App key, the fake GitHub API and its state directory, run in a clone of the Makefile beside
// the scripts those targets run, so a value that reached a shell creates its marker inside the sandbox and
// nothing of the repository is touched.
func newLimaTokenFixture(t *testing.T, mintStatus int) *limaTargetFixture {
	t.Helper()

	f := newTokenFixture(t, "shift2eu")
	f.api.refuseMintsWith(mintStatus)

	dir := filepath.Join(f.sb.root, "clone")
	launchdClone(t, dir)

	return &limaTargetFixture{sb: f.sb, env: f.env, dir: dir}
}

// newLimaLaunchdFixture builds one environment for agents-token-refresh-install and -uninstall: the launchd
// fixture with the fake launchctl, plutil, log-only sudo and limactl, the invented App key and the LaunchDaemons
// directory inside the sandbox, run in a clone inside that sandbox.
func newLimaLaunchdFixture(t *testing.T) *limaTargetFixture {
	t.Helper()

	f := newLaunchdInstallFixture(t, "shift2eu", inAClone(func(fixture *launchdInstallFixture) string {
		return filepath.Join(fixture.sb.root, "clone")
	}))

	return &limaTargetFixture{
		sb:   f.sb,
		env:  f.env,
		dir:  f.dir,
		args: []string{"AGENTS_TOKEN_LAUNCHD_DIR=" + f.launchdDir},
	}
}

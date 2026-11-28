// Pins PRD #730 milestone 1: the 1Password service account's token never reaches the VM, Lima or the token
// refresher, and no host target of the Makefile prints it, copies it into the VM or writes it into a plist.
//
// The token is what a run of `op run` hands to make (Design, The token stays out of what the command starts): it
// reads every item of its vault, from any machine, until it is rotated, so it is worth more than the two
// credentials the VM needs. The targets therefore refuse an OP_ name in VM_ENV before any limactl call (AC1),
// refuse a value that is still an unresolved `op://` reference in any letter case and after leading spaces
// (AC1b), drop every OP_ line a merge finds in the VM's daemon.env with a warning that names it (AC2), run every
// limactl of every host target without any variable whose name starts with OP_ - by prefix, not by a list a
// later CLI release would outgrow (AC3) - keep the default VM_ENV credentials out of `limactl start` and
// `limactl shell --start` while vm-env's write still delivers them (AC4), start the background refresh and
// render the LaunchDaemon's plist without an OP_ variable (AC5), and name the 1Password causes in the refusal
// hint a missing credential gets (AC6).
//
// The tests hold the last rule of the PRD as well (AC8, Design, No secret printed, logged or written): every
// secret variable gets an obviously invented sentinel, and no sentinel may appear in a target's output, in the
// environment the fake limactl records, in a written daemon.env (the token's) or in a rendered plist.
//
// No test reaches a real Lima, launchd, Keychain or 1Password, and none runs `op`: the fakes of this package
// stand in for limactl, launchctl and the refresher's VM, the values are invented (gosec G101, CLAUDE.md rule 3)
// and the fake limactl records the names it sees, never a value.
package devenv_test

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// opVariables are the 1Password variables a host shell holds once the switch script ran `op run` (Design, How a
// secret reaches a command): the service account's token, and two names no list in the Makefile could hold in
// advance - the CLI may add one, so only a prefix filter keeps them out (AC3). None is a credential of the
// agents, and none may enter the VM, Lima or the refresher.
var opVariables = []string{
	"OP_SERVICE_ACCOUNT_TOKEN",
	"OP_TEST_UNLISTED_1",
	"OP_X",
}

// opControls are the two names a prefix filter must leave alone: each begins with OP and continues with a letter
// that is no underscore, so it is no OP_ variable, and a filter that dropped it would be no prefix filter (AC3).
var opControls = []string{"OPX_KEEP", "MY_OP_KEEP"}

// sentinelValue is the obviously invented value this file gives one variable: a label with an unmistakable
// marker, so a test can look for its exact text and no literal here is a credential (gosec G101, CLAUDE.md
// rule 3). Only the label is passed to it, never the value itself, and a failure message names the variable, not
// what it held.
func sentinelValue(label string) string {
	return "SENTINEL-" + label + "-7f3a"
}

// withOPVariables gives env the three OP_ variables and the two controls, each with an invented value, and
// returns env: the environment one runs of a target into which `op run` handed the token, as it hands make every
// variable of its own environment (Design, The token stays out of what the command starts).
func withOPVariables(env map[string]string) map[string]string {
	for _, name := range opVariables {
		env[name] = sentinelValue(name)
	}

	for _, name := range opControls {
		env[name] = "keep"
	}

	return env
}

// opSecrets returns one secret per OP_ variable, for a check that a target never printed one of them.
func opSecrets() []secret {
	secrets := make([]secret, 0, len(opVariables))

	for _, name := range opVariables {
		secrets = append(secrets, secret{kind: "value of " + name, value: sentinelValue(name)})
	}

	return secrets
}

// assertNoOPVariable fails when any name the fakes recorded starts with OP_: names only, so a failure says
// which variable reached the process and never what it held.
func assertNoOPVariable(t *testing.T, where string, names []string, why string) {
	t.Helper()

	for _, name := range names {
		if strings.HasPrefix(name, "OP_") {
			t.Errorf("%s holds %s: %s (PRD #730 M1, AC3)", where, name, why)
		}
	}
}

// assertBothControlsReached fails unless the fakes recorded both names beside the OP_ ones: a run that reached no
// limactl at all records nothing, and a test that asserts only the absence of OP_ names would pass on it (AC3).
func assertBothControlsReached(t *testing.T, where string, names []string, why string) {
	t.Helper()

	for _, control := range opControls {
		if !slices.Contains(names, control) {
			t.Errorf("%s records no %s, so no OP_ variable was there to be filtered either: the run must reach limactl with the controls beside the token, or this test pins nothing (%s) (PRD #730 M1, AC3)",
				where, control, why)
		}
	}
}

// TestMakeVMEnvRefusesAnOPVariableInVMEnv pins AC1: a VM_ENV that names an OP_ variable is refused by
// vm-env-check, and so by vm-env and vm-create, before any limactl call - non-zero, the variable named and its
// value never shown, and the VM's daemon.env byte for byte as it was. The names are refused alone and beside the
// credentials vm-env copies, and an OP_ name no list holds in advance is refused as the token itself is: only
// the prefix is looked at.
func TestMakeVMEnvRefusesAnOPVariableInVMEnv(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		vmEnv string   // the VM_ENV handed to make on its command line
		named []string // the variables the refusal must name
	}{
		{
			name:  "the service account's token alone",
			vmEnv: "OP_SERVICE_ACCOUNT_TOKEN",
			named: []string{"OP_SERVICE_ACCOUNT_TOKEN"},
		},
		{
			name:  "an OP_ name no list holds",
			vmEnv: "OP_TEST_UNLISTED_1",
			named: []string{"OP_TEST_UNLISTED_1"},
		},
		{
			name:  "an OP_ name beside one default credential",
			vmEnv: "CLAUDE_CODE_OAUTH_TOKEN OP_X",
			named: []string{"OP_X"},
		},
		{
			name:  "an OP_ name beside every default credential",
			vmEnv: "CLAUDE_CODE_OAUTH_TOKEN,DEEPSEEK_API_KEY,OP_SERVICE_ACCOUNT_TOKEN",
			named: []string{"OP_SERVICE_ACCOUNT_TOKEN"},
		},
	}

	for _, target := range []string{"vm-env-check", "vm-env"} {
		for _, tc := range cases {
			t.Run(target+" refuses "+tc.name, func(t *testing.T) {
				t.Parallel()

				sb := newSandbox(t)
				env := withOPVariables(sb.vmEnvEnv())

				seeded := sb.seedDaemonEnv(t)

				stdout, stderr, err := runMake(t, []string{target, "VM_ENV=" + tc.vmEnv}, env)
				if err == nil {
					t.Fatalf("make %s VM_ENV=%s exited 0 with the 1Password variables set: the token reads every item of its vault until it is rotated, so it never enters the VM (PRD #730 M1, AC1)\nstdout: %s\nstderr: %s",
						target, tc.vmEnv, stdout, stderr)
				}

				sb.assertNoLimaCalls(t, "VM_ENV names an OP_ variable")

				text := stdout + stderr

				for _, name := range tc.named {
					if !strings.Contains(text, name) {
						t.Errorf("make %s VM_ENV=%s' refusal does not name %s, so a maintainer cannot tell which variable stopped it (PRD #730 M1, AC1)\nstdout: %s\nstderr: %s",
							target, tc.vmEnv, name, stdout, stderr)
					}
				}

				assertNoSecrets(t, "make "+target+"'s refusal", text, opSecrets())

				got, readErr := os.ReadFile(sb.daemonEnvPath())
				if readErr != nil {
					t.Fatalf("read the VM's daemon.env after a refused make %s: %v", target, readErr)
				}

				if diff := cmp.Diff(string(seeded), string(got)); diff != "" {
					t.Errorf("make %s VM_ENV=%s rewrote the VM's daemon.env although it refused the token: the file must be byte for byte what it was (PRD #730 M1, AC1) (-want +got):\n%s",
						target, tc.vmEnv, diff)
				}
			})
		}
	}
}

// TestMakeVMEnvRefusesAnUnresolvedOnePasswordReference pins AC1b: when `op run` leaves the reference itself in the
// variable instead of its value (what 1Password's documentation does not say, the PRD's "Not documented"), make
// vm-env-check, and so vm-env and vm-create, refuses it before any limactl call: non-zero, the variable named and
// the reference never shown, the words "unresolved" and "1Password", and the VM's daemon.env byte for byte as it
// was. A reference is refused in any letter case and after leading spaces, and a value that only holds `op://`
// later on is no reference and passes.
func TestMakeVMEnvRefusesAnUnresolvedOnePasswordReference(t *testing.T) {
	t.Parallel()

	// The variable whose value holds the reference: named for what it is, so a replacement here never reads as a
	// credential of its own (gosec G101).
	const oauthVariable = "CLAUDE_CODE_OAUTH_TOKEN"

	cases := []struct {
		name  string
		value string
	}{
		{name: "a reference", value: "op://agent-host-shift2eu/claude/credential"},
		{name: "a reference in upper case", value: "OP://agent-host-shift2eu/claude/credential"},
		{name: "a reference with its scheme in title case", value: "Op://agent-host-shift2eu/claude/credential"},
		{name: "a reference after leading spaces", value: "  op://agent-host-shift2eu/claude/credential"},
	}

	for _, target := range []string{"vm-env-check", "vm-env"} {
		for _, tc := range cases {
			t.Run(target+" refuses "+tc.name, func(t *testing.T) {
				t.Parallel()

				sb := newSandbox(t)
				env := sb.vmEnvEnv()
				env[oauthVariable] = tc.value

				seeded := sb.seedDaemonEnv(t)

				stdout, stderr, err := runMake(t, []string{target, "VM_ENV=" + oauthVariable}, env)
				if err == nil {
					t.Fatalf("make %s VM_ENV=%s exited 0 with %s holding an unresolved 1Password reference: a value that is still a reference is no credential, so the VM would get the reference and the agents nothing (PRD #730 M1, AC1b)\nstdout: %s\nstderr: %s",
						target, oauthVariable, oauthVariable, stdout, stderr)
				}

				sb.assertNoLimaCalls(t, oauthVariable+" holds an unresolved reference")

				text := stdout + stderr

				if !strings.Contains(text, oauthVariable) {
					t.Errorf("make %s' refusal does not name %s, so a maintainer cannot tell which variable holds the unresolved reference (PRD #730 M1, AC1b)\nstdout: %s\nstderr: %s",
						target, oauthVariable, stdout, stderr)
				}

				lower := strings.ToLower(text)

				for _, want := range []string{"unresolved", "1password"} {
					if !strings.Contains(lower, want) {
						t.Errorf("make %s' refusal does not say %q, so a maintainer sent to a locked Keychain never learns that the empty value is 1Password's reference (PRD #730 M1, AC1b)\nstdout: %s\nstderr: %s",
							target, want, stdout, stderr)
					}
				}

				assertNoSecrets(t, "make "+target+"'s refusal", text, []secret{
					{kind: "the reference " + oauthVariable + " held", value: tc.value},
				})

				got, readErr := os.ReadFile(sb.daemonEnvPath())
				if readErr != nil {
					t.Fatalf("read the VM's daemon.env after a refused make %s: %v", target, readErr)
				}

				if diff := cmp.Diff(string(seeded), string(got)); diff != "" {
					t.Errorf("make %s rewrote the VM's daemon.env although %s held an unresolved reference: the file must be byte for byte what it was (PRD #730 M1, AC1b) (-want +got):\n%s",
						target, oauthVariable, diff)
				}
			})
		}
	}

	// A value that only holds `op://` later on is no reference: the refusal is about a value that starts with one,
	// so a credential that happens to spell the scheme inside is copied as any other value is (AC1b). vm-env-check
	// is the level here, as vm-env refuses a value with a character outside its own set (a colon among them).
	t.Run("a value holding op:// later on is accepted", func(t *testing.T) {
		t.Parallel()

		sb := newSandbox(t)
		env := sb.vmEnvEnv()
		env[oauthVariable] = "abcop://x"

		stdout, stderr, err := runMake(t, []string{"vm-env-check", "VM_ENV=" + oauthVariable}, env)
		if err != nil {
			t.Fatalf("make vm-env-check VM_ENV=%s exited non-zero although its value only holds op:// later on: only a value that starts with a reference is one, and a credential that spells the scheme inside is no unresolved reference (PRD #730 M1, AC1b)\nstdout: %s\nstderr: %s",
				oauthVariable, stdout, stderr)
		}

		sb.assertNoLimaCalls(t, "vm-env-check only checks the host's environment")
	})
}

// TestMakeVMEnvMergeDropsEveryOPVariable pins AC2: a merge of a daemon.env a previous maintainer or an older
// Makefile left with OP_ lines drops every one of them, whatever its name, keeps the plain lines that are no OP_
// variable - the two controls among them - and warns on stderr, naming each dropped variable and never its value.
// Dropping only OP_SERVICE_ACCOUNT_TOKEN is not enough: any OP_ name is one of the CLI's credentials (AC3's
// reason), and the unlisted name here proves the drop reads the prefix.
func TestMakeVMEnvMergeDropsEveryOPVariable(t *testing.T) {
	t.Parallel()

	// One of the names VM_ENV still lists, so the merge has a line to replace and the lines it keeps are pinned
	// beside the ones it drops.
	const narrowed = "DEEPSEEK_API_KEY"

	sb := newSandbox(t)
	env := withOPVariables(sb.vmEnvEnv())

	seeded := []string{
		"OP_SERVICE_ACCOUNT_TOKEN=" + sentinelValue("OP_SERVICE_ACCOUNT_TOKEN"),
		"OP_TEST_UNLISTED_1=" + sentinelValue("OP_TEST_UNLISTED_1"),
		"OPX_KEEP=keep",
		"MY_OP_KEEP=keep",
	}
	sb.seedDaemonEnvWith(t, seeded...)

	stdout, stderr, err := runMake(t, []string{"vm-env", "VM_ENV=" + narrowed}, env)
	if err != nil {
		t.Fatalf("make vm-env VM_ENV=%s with a daemon.env that holds OP_ lines: %v\nstdout: %s\nstderr: %s",
			narrowed, err, stdout, stderr)
	}

	body, readErr := os.ReadFile(sb.daemonEnvPath())
	if readErr != nil {
		t.Fatalf("read the VM's daemon.env after make vm-env VM_ENV=%s: %v", narrowed, readErr)
	}

	lines := sortedEnvLines(string(body))

	want := []string{
		"CLAUDE_CODE_OAUTH_TOKEN=old-oauth",
		narrowed + "=" + fakeEnvValue(narrowed),
		"MY_OP_KEEP=keep",
		"OPX_KEEP=keep",
	}

	if diff := cmp.Diff(want, lines); diff != "" {
		t.Errorf("make vm-env VM_ENV=%s wrote the wrong lines to the VM's daemon.env: a merge drops every OP_ line - the service account's token beside a name no list holds - and keeps every other plain line, the two controls that only start with OP among them (PRD #730 M1, AC2) (-want +got):\n%s",
			narrowed, diff)
	}

	text := stdout + stderr

	for _, dropped := range []string{"OP_SERVICE_ACCOUNT_TOKEN", "OP_TEST_UNLISTED_1"} {
		if !strings.Contains(stderr, dropped) {
			t.Errorf("make vm-env VM_ENV=%s dropped the stale %s line from the VM's daemon.env without a warning on stderr that names it: the line sat where the login shell of every agent the VM starts read it, so the maintainer must learn that the token left the file (PRD #730 M1, AC2)\nstdout: %s\nstderr: %s",
				narrowed, dropped, stdout, stderr)
		}
	}

	assertNoSecrets(t, "make vm-env VM_ENV="+narrowed+"'s output", text, opSecrets())
}

// TestMakeRunsLimactlWithoutAnyOPVariable pins AC3: with the 1Password variables in make's environment, as the
// switch script hands them to it, every limactl call of every host target that calls limactl sees none of them,
// and the two controls beside them reach the fake limactl - so the filter reads the prefix, and a list of fixed
// names (env -u OP_SERVICE_ACCOUNT_TOKEN) would fail on OP_TEST_UNLISTED_1 and OP_X.
func TestMakeRunsLimactlWithoutAnyOPVariable(t *testing.T) {
	t.Parallel()

	// The targets whose fixture records the calls of a limactl that answers nothing: what the run pinned is which
	// environment the recipe gave it, never what a VM on this machine would do.
	limaCases := []struct {
		target  string
		fixture func(t *testing.T) *limaTargetFixture
	}{
		{target: "vm-env", fixture: newLimaVMFixture},
		{target: "vm-up", fixture: newLimaVMFixture},
		{target: "vm-gh-wrapper", fixture: newLimaMakeFixture},
		{target: "vm-stop", fixture: newLimaMakeFixture},
		{target: "vm-delete", fixture: newLimaMakeFixture},
	}

	for _, tc := range limaCases {
		t.Run("make "+tc.target, func(t *testing.T) {
			t.Parallel()

			f := tc.fixture(t)
			withOPVariables(f.env)

			stdout, stderr, _ := f.runFromEnv(t, tc.target, f.env["LIMA_INSTANCE"])
			log := f.sb.argvLogText(t)

			if len(invocations(log, "limactl")) == 0 {
				t.Fatalf("make %s with the 1Password variables in its environment ran no limactl at all, so this test pins nothing about what limactl sees\nstdout: %s\nstderr: %s",
					tc.target, stdout, stderr)
			}

			names := envNamesSet(t, log)

			assertNoOPVariable(t, "the limactl of make "+tc.target, names,
				"the token reads every item of its vault, and Lima's long-running host agent inherits what limactl start is given")
			assertBothControlsReached(t, "the limactl of make "+tc.target, names, "make "+tc.target)
		})
	}

	// The targets that run in the host clone, whose limactl is the recording one: make deck, deck-restart,
	// vm-claude-settings, vm-init and vm-shell all have a limactl call of their own.
	for _, target := range []string{"deck", "deck-restart", "vm-claude-settings", "vm-init", "vm-shell"} {
		t.Run("make "+target, func(t *testing.T) {
			t.Parallel()

			l := newHostLayout(t)
			withOPVariables(l.env)

			stdout, stderr, err := runMakeIn(t, l.root, []string{target}, l.env)
			if err != nil {
				t.Fatalf("make %s from the host clone with the 1Password variables in its environment: %v\nstdout: %s\nstderr: %s",
					target, err, stdout, stderr)
			}

			log := l.sb.argvLogText(t)

			if len(invocations(log, "limactl")) == 0 {
				t.Fatalf("make %s with the 1Password variables in its environment ran no limactl at all, so this test pins nothing about what limactl sees\nstdout: %s\nstderr: %s",
					target, stdout, stderr)
			}

			names := envNamesSet(t, log)

			assertNoOPVariable(t, "the limactl of make "+target, names,
				"the token reads every item of its vault, and a process started in the VM does not need it")
			assertBothControlsReached(t, "the limactl of make "+target, names, "make "+target)
		})
	}

	// The path of an instance that exists: vm-up starts it with limactl shell --start (issue #254), and that call
	// is one of the recipe's own, so it is covered too.
	t.Run("make vm-up starting a stopped instance", func(t *testing.T) {
		t.Parallel()

		f := newVMUpFixture(t, vmUpInstance, "Stopped")
		f.writeInstanceLimaYaml(t)
		withOPVariables(f.env)

		stdout, stderr, err := f.run(t, "vm-up")
		if err != nil {
			t.Fatalf("make vm-up with the 1Password variables in its environment and the instance Stopped: %v\nstdout: %s\nstderr: %s",
				err, stdout, stderr)
		}

		if starts := f.starting(t); len(starts) == 0 {
			t.Fatalf("make vm-up started the Stopped instance with no limactl call at all, so this test pins nothing about what that call sees:\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}

		names := envNamesSet(t, f.sb.argvLogText(t))

		assertNoOPVariable(t, "the limactl of make vm-up", names,
			"the token reads every item of its vault, and Lima's long-running host agent inherits what limactl start is given")
		assertBothControlsReached(t, "the limactl of make vm-up", names, "make vm-up")
	})
}

// limactlCall is one recorded limactl call of a fake limactl: its argv, and the environment names the fake
// recorded for that call alone (limactlEnvProbe writes them right after the call's argv, before the next call's
// tool= line).
type limactlCall struct {
	args  []string
	names []string
}

// limactlCalls returns every limactl call of a log, in call order, each with the names the fake recorded while it
// ran: a test that asks about one call (limactl start, limactl shell --start) needs them apart, and envNamesSet,
// which pools every call of a run, could not tell one call's environment from another's.
func limactlCalls(log string) []limactlCall {
	var (
		calls     []limactlCall
		cur       limactlCall
		ofLimactl bool
	)

	for _, line := range strings.Split(log, "\n") {
		switch {
		case strings.HasPrefix(line, "tool="):
			if ofLimactl {
				calls = append(calls, cur)
			}

			cur, ofLimactl = limactlCall{}, line == "tool=limactl"
		case ofLimactl && strings.HasPrefix(line, "arg="):
			cur.args = append(cur.args, strings.TrimPrefix(line, "arg="))
		case ofLimactl && strings.HasPrefix(line, "envset="):
			cur.names = append(cur.names, strings.TrimPrefix(line, "envset="))
		}
	}

	if ofLimactl {
		calls = append(calls, cur)
	}

	return calls
}

// isStart reports whether the call starts a VM: limactl start creates one from the template, and limactl shell
// --start starts a stopped instance without ever creating one (issue #254).
func (c limactlCall) isStart() bool {
	if len(c.args) == 0 {
		return false
	}

	return c.args[0] == "start" || (c.args[0] == "shell" && slices.Contains(c.args, "--start"))
}

// TestMakeUpAndEnvKeepTheCredentialsOutOfLima pins AC4: the two credentials vm-env copies into the VM are only
// needed by the write that copies them, so `limactl start` and `limactl shell --start` - the two calls that leave
// a process behind on the Mac, Lima's long-running host agent - run without them, while make vm-env's write still
// delivers both into the VM's daemon.env, as it does today: the values travel on its standard input.
func TestMakeUpAndEnvKeepTheCredentialsOutOfLima(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		instance string
		status   string
	}{
		{name: "make vm-up creating the VM", instance: "", status: "Stopped"},
		{name: "make vm-up starting a stopped instance", instance: vmUpInstance, status: "Stopped"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newVMUpFixture(t, tc.instance, tc.status)
			if tc.instance != "" {
				// A listed instance has a lima.yaml of its own, as one that was started once has (issue #254).
				f.writeInstanceLimaYaml(t)
			}

			stdout, stderr, err := f.run(t, "vm-up")
			if err != nil {
				t.Fatalf("make vm-up with the default VM_ENV credentials set: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
			}

			var starts int

			for _, call := range limactlCalls(f.sb.argvLogText(t)) {
				if !call.isStart() {
					continue
				}

				starts++

				for _, name := range call.names {
					if slices.Contains(vmEnvCredentials, name) {
						t.Errorf("limactl %v, one of the calls that start the VM, ran with %s set: the host agent it leaves behind on the Mac needs neither credential - only make vm-env's write does, and its values travel on that write's standard input (PRD #730 M1, AC4)\nstdout: %s\nstderr: %s",
							call.args, name, stdout, stderr)
					}
				}
			}

			if starts == 0 {
				t.Fatalf("make vm-up made no limactl start or limactl shell --start call at all, so this test pins nothing about what they see:\nstdout: %s\nstderr: %s",
					stdout, stderr)
			}
		})
	}

	// The write vm-env makes still needs both values: it hands them to the VM on limactl's standard input, so
	// dropping them from the process's environment changes nothing about what the VM's daemon.env holds.
	t.Run("make vm-env's write still delivers both credentials", func(t *testing.T) {
		t.Parallel()

		sb := newSandbox(t)
		env := sb.vmEnvEnv()

		stdout, stderr, err := runMake(t, []string{"vm-env"}, env)
		if err != nil {
			t.Fatalf("make vm-env with the default VM_ENV credentials set: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		body, readErr := os.ReadFile(sb.daemonEnvPath())
		if readErr != nil {
			t.Fatalf("read the VM's daemon.env after make vm-env: %v", readErr)
		}

		want := make([]struct{ name, value string }, 0, len(vmEnvCredentials))

		for _, name := range vmEnvCredentials {
			want = append(want, struct{ name, value string }{name, fakeEnvValue(name)})
		}

		lines := sortedEnvLines(string(body))

		for _, credential := range want {
			if !slices.Contains(lines, credential.name+"="+credential.value) {
				t.Errorf("the VM's daemon.env holds no %s line after make vm-env: the two credentials are what the write is for, and it must deliver both whatever its limactl is not given (PRD #730 M1, AC4). The lines it wrote: %v",
					credential.name, lines)
			}
		}
	})
}

// TestMakeAgentsTokenRefreshInstallWritesNoOPVariable pins the second half of AC5: with the 1Password variables in
// make's environment, `make agents-token-refresh-install` writes none of them into the plist it renders - a
// launchd job reads its own plist at boot, and the token would then sit in a world-readable file for good.
func TestMakeAgentsTokenRefreshInstallWritesNoOPVariable(t *testing.T) {
	t.Parallel()

	f := newLaunchdInstallFixture(t, hostTargetInstance)
	withOPVariables(f.env)

	stdout, stderr, err := f.run(t, "agents-token-refresh-install")
	if err != nil {
		t.Fatalf("make agents-token-refresh-install with the 1Password variables in its environment: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}

	body, readErr := os.ReadFile(f.dest())
	if readErr != nil {
		t.Fatalf("read the plist the install wrote, %s: %v", f.dest(), readErr)
	}

	plist := string(body)

	for _, name := range opVariables {
		if strings.Contains(plist, name) {
			t.Errorf("the plist make agents-token-refresh-install wrote names %s: launchd reads the plist at boot with nobody logged in, so a token written there outlives every command that handed it to make (PRD #730 M1, AC5)", name)
		}
	}

	assertNoSecrets(t, "the plist make agents-token-refresh-install wrote", plist, opSecrets())
	assertNoSecrets(t, "make agents-token-refresh-install's output", stdout+stderr, opSecrets())
}

// TestLimaTemplateInstallsNoOnePasswordCLI pins the last part of AC7: the VM never gets `op`. The agents are
// refused it in the VM as they are refused `env` (the deny entries .claude/settings.json and
// .pi/deny-env-printing.json hold), and a package the template installed would put the CLI in reach of a command
// that got past those refusals: so dev/lima.yaml names no 1Password package and installs no `op` binary.
func TestLimaTemplateInstallsNoOnePasswordCLI(t *testing.T) {
	t.Parallel()

	const template = "dev/lima.yaml"

	// The names a 1Password CLI install or package goes by: Homebrew's cask, the shell installer's site and the
	// binary itself, lower-cased so a line's own spelling does not matter.
	forbidden := []string{"1password", "op-cli", "op.sh", "op_linux", "op_darwin"}

	for i, line := range strings.Split(readRepoFile(t, template), "\n") {
		lower := strings.ToLower(line)

		for _, name := range forbidden {
			if !strings.Contains(lower, name) {
				continue
			}

			t.Errorf("%s:%d names %q: the VM installs no 1Password CLI, so a command that got past the agents' `op` refusal finds no binary to read a value with (PRD #730 M1, AC7): %s",
				template, i+1, name, strings.TrimSpace(line))
		}

		if installedAsOP(lower) {
			t.Errorf("%s:%d installs the `op` binary into the VM: the agents are refused `op` like `env`, and a binary here would be in reach of a command that got past that refusal (PRD #730 M1, AC7): %s",
				template, i+1, strings.TrimSpace(line))
		}
	}
}

// installedAsOP reports whether a template line installs a binary called `op`: an `install`, a `cp`, a `mv` or a
// `ln` whose last word is a path to `op`, or a package list that names `op` alone. The line is lower-cased, so the
// check reads the command words whatever case a template wrote them in.
func installedAsOP(lower string) bool {
	fields := strings.FieldsFunc(lower, func(r rune) bool {
		return r == ' ' || r == '\t' || r == ';' || r == '&' || r == '|'
	})
	if len(fields) == 0 {
		return false
	}

	for _, field := range fields {
		if field != "install" && field != "cp" && field != "mv" && field != "ln" {
			continue
		}

		if last := fields[len(fields)-1]; last == "op" || strings.HasSuffix(last, "/op") {
			return true
		}
	}

	// A package list is a quoted variable's value, not a word of the line: it is read on its own words.
	return strings.Contains(lower, "pkgs=") && slices.Contains(strings.Fields(strings.ReplaceAll(lower, `"`, " ")), "op")
}

// refreshKeySecrets returns the secrets of the App key a refresher fixture's environment names: the key's
// content, never its path, which a job's plist may hold (ADR 0031, Secrets).
func refreshKeySecrets(t *testing.T, env map[string]string) []secret {
	t.Helper()

	path := env["SHIFT2EU_AGENTS_APP_KEY_FILE"]
	if path == "" {
		t.Fatalf("the fixture's environment names no SHIFT2EU_AGENTS_APP_KEY_FILE, so this test pins nothing about the key's content")
	}

	pem, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the invented App key %s: %v", path, err)
	}

	return keySecrets(pem)
}

// TestNoHostTargetPrintsOrCopiesTheOPToken pins AC8, the PRD's last rule: with an invented sentinel in every secret
// variable and in the 1Password ones, no host target's output, no fake limactl's recorded environment (the vm-env
// write's standard input excepted, which is how the two credentials reach the VM), no refresh log, a rendered
// plist, and - for the token's sentinel - no daemon.env written by a replacing or a merging make vm-env holds a
// sentinel.
func TestNoHostTargetPrintsOrCopiesTheOPToken(t *testing.T) {
	t.Parallel()

	// The default VM_ENV credentials get sentinels of their own, so a check about them never reads the fixture's
	// own fake values.
	sentinelEnv := func(t *testing.T) map[string]string {
		t.Helper()

		env := withOPVariables(make(map[string]string))

		for _, name := range vmEnvCredentials {
			env[name] = sentinelValue(name)
		}

		return env
	}

	// credentialSecrets are the sentinels of the two credentials, which the vm-env write may put in daemon.env and
	// no output may hold.
	credentialSecrets := func() []secret {
		secrets := make([]secret, 0, len(vmEnvCredentials))

		for _, name := range vmEnvCredentials {
			secrets = append(secrets, secret{kind: "value of " + name, value: sentinelValue(name)})
		}

		return secrets
	}

	// opLinesDropped fails when a daemon.env holds a line of an OP_ variable, and names the variable, never its
	// value.
	opLinesDropped := func(t *testing.T, what string, lines []string) {
		t.Helper()

		for _, name := range opVariables {
			if slices.ContainsFunc(lines, func(line string) bool {
				return strings.HasPrefix(line, name+"=")
			}) {
				t.Errorf("%s holds a %s line: the VM's login shell sources the file, so every agent in the VM would read the token the next command of the switch hands make (PRD #730 M1, AC2 and AC8). The lines it wrote: %v",
					what, name, lines)
			}
		}
	}

	t.Run("a replacing make vm-env", func(t *testing.T) {
		t.Parallel()

		sb := newSandbox(t)
		env := sb.vmEnvEnv()
		for name, value := range sentinelEnv(t) {
			env[name] = value
		}

		stdout, stderr, err := runMake(t, []string{"vm-env"}, env)
		if err != nil {
			t.Fatalf("make vm-env with a sentinel in every variable: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		body, readErr := os.ReadFile(sb.daemonEnvPath())
		if readErr != nil {
			t.Fatalf("read the VM's daemon.env after make vm-env: %v", readErr)
		}

		opLinesDropped(t, "the VM's daemon.env a replacing make vm-env wrote", sortedEnvLines(string(body)))
		assertNoSecrets(t, "the VM's daemon.env a replacing make vm-env wrote", string(body), opSecrets())
		assertNoSecrets(t, "make vm-env's output", stdout+stderr, credentialSecrets())
		assertNoSecrets(t, "make vm-env's output", stdout+stderr, opSecrets())
		assertNoSecrets(t, "the argv of the commands make vm-env ran", sb.argvLogText(t), opSecrets())
	})

	t.Run("a merging make vm-env", func(t *testing.T) {
		t.Parallel()

		sb := newSandbox(t)
		env := sb.vmEnvEnv()
		for name, value := range sentinelEnv(t) {
			env[name] = value
		}

		// The token's sentinel sits in the file a previous run left, so the merge has to drop it rather than
		// report it.
		sb.seedDaemonEnvWith(t,
			"OP_SERVICE_ACCOUNT_TOKEN="+sentinelValue("OP_SERVICE_ACCOUNT_TOKEN"),
			"OP_TEST_UNLISTED_1="+sentinelValue("OP_TEST_UNLISTED_1"))

		stdout, stderr, err := runMake(t, []string{"vm-env", "VM_ENV=DEEPSEEK_API_KEY"}, env)
		if err != nil {
			t.Fatalf("make vm-env VM_ENV=DEEPSEEK_API_KEY with a sentinel in every variable: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		body, readErr := os.ReadFile(sb.daemonEnvPath())
		if readErr != nil {
			t.Fatalf("read the VM's daemon.env after the merging make vm-env: %v", readErr)
		}

		opLinesDropped(t, "the VM's daemon.env a merging make vm-env wrote", sortedEnvLines(string(body)))
		assertNoSecrets(t, "the VM's daemon.env a merging make vm-env wrote", string(body), opSecrets())
		assertNoSecrets(t, "make vm-env's output", stdout+stderr, opSecrets())
		assertNoSecrets(t, "make vm-env's output", stdout+stderr, credentialSecrets())
	})

	t.Run("make vm-up", func(t *testing.T) {
		t.Parallel()

		f := newVMUpFixture(t, "", "Stopped")
		for name, value := range sentinelEnv(t) {
			f.env[name] = value
		}

		stdout, stderr, err := f.run(t, "vm-up")
		if err != nil {
			t.Fatalf("make vm-up with a sentinel in every secret variable: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		assertNoSecrets(t, "make vm-up's output", stdout+stderr, opSecrets())
		assertNoSecrets(t, "make vm-up's output", stdout+stderr, credentialSecrets())
		assertNoSecrets(t, "the argv of the commands make vm-up ran", f.sb.argvLogText(t), opSecrets())
	})

	t.Run("make agents-token-refresh-install", func(t *testing.T) {
		t.Parallel()

		f := newLaunchdInstallFixture(t, hostTargetInstance)
		for name, value := range sentinelEnv(t) {
			f.env[name] = value
		}

		stdout, stderr, err := f.run(t, "agents-token-refresh-install")
		if err != nil {
			t.Fatalf("make agents-token-refresh-install with a sentinel in every secret variable: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		secrets := append(opSecrets(), keySecrets(f.key.pem)...)
		secrets = append(secrets, credentialSecrets()...)

		assertNoSecrets(t, "make agents-token-refresh-install's output", stdout+stderr, secrets)

		body, readErr := os.ReadFile(f.dest())
		if readErr != nil {
			t.Fatalf("read the plist the install wrote, %s: %v", f.dest(), readErr)
		}

		assertNoSecrets(t, "the plist make agents-token-refresh-install wrote", string(body), secrets)
	})

	t.Run("make agents-token-refresh-start", func(t *testing.T) {
		t.Parallel()

		f := newTokenFixture(t, hostTargetInstance)
		for name, value := range sentinelEnv(t) {
			f.env[name] = value
		}

		stdout, stderr, err := runMake(t, []string{"agents-token-refresh-start"}, f.env)
		if err != nil {
			t.Fatalf("make agents-token-refresh-start with a sentinel in every secret variable: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		waitFor(t, 60*time.Second, "the refresher make agents-token-refresh-start started to reach the VM", func() bool {
			return len(invocations(f.sb.argvLogText(t), "limactl")) > 0
		})

		secrets := append(opSecrets(), refreshKeySecrets(t, f.env)...)
		secrets = append(secrets, credentialSecrets()...)

		log := f.sb.argvLogText(t)

		assertNoOPVariable(t, "the limactl of the refresh make agents-token-refresh-start started",
			envNamesSet(t, log), "the refresher mints a token and writes it into the VM, and needs no 1Password variable")
		assertNoSecrets(t, "make agents-token-refresh-start's output", stdout+stderr, secrets)
		assertNoSecrets(t, "the argv of the commands the refresh ran", log, secrets)

		if body, readErr := os.ReadFile(f.statePath("agents-token-refresh-" + hostTargetInstance + ".log")); readErr == nil {
			assertNoSecrets(t, "the refresh's log", string(body), secrets)
		}
	})
}

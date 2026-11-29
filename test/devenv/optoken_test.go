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
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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

// appVariables are the agents App's three variables, which the token script mints with (ADR 0031): the filter that
// keeps the OP_ variables out of limactl must leave them alone, or make agents-token hands the script no key and
// the VM gets no token (PRD #730 M1, AC3).
var appVariables = []string{
	"SHIFT2EU_AGENTS_APP_ID",
	"SHIFT2EU_AGENTS_APP_INSTALLATION_ID",
	"SHIFT2EU_AGENTS_APP_KEY_FILE",
}

// refusingLimactl stands in for limactl where a script of dev/ must stop: it records its argv and the environment
// names the fakes of this package probe (limactlEnvProbe: names only, never a value) and exits 3, the status
// dev/agents-app-token.sh takes for a VM that refused the write - one of the two failures its refresh calls
// permanent, so a foreground make agents-token-refresh stops instead of minting until the test ends.
const refusingLimactl = `#!/bin/sh
{
  printf 'tool=limactl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
` + limactlEnvProbe + `exit 3
`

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

// TestMakeVMEnvMergeNamesAnOPLineThatIsNoPlainAssignment pins the other half of AC2's warning: an OP_ line that is
// no plain NAME=value assignment holds the token as surely as a plain one does, so the merge drops it (it is no
// safe line, and the drop covers the whole of it) and the warning must still name the variable it assigns and say
// to rotate the service account's token. A shell writes these lines itself - `export`, an indented line, `declare
// -x`, `readonly` - so a merge that drops them silently loses the one advice that tells a maintainer the token
// left the VM (PRD #730 M1, AC2), while the plain lines beside them are kept as before.
func TestMakeVMEnvMergeNamesAnOPLineThatIsNoPlainAssignment(t *testing.T) {
	t.Parallel()

	// One of the names VM_ENV still lists, so the merge has a line to replace and the run is a merge.
	const narrowed = "DEEPSEEK_API_KEY"

	cases := []struct {
		name     string
		prefix   string // what a shell wrote before the assignment, so the line is no safe line
		variable string // the OP_ variable the stale line assigns, which the warning must name
	}{
		{name: "an export a login shell wrote", prefix: "export ", variable: "OP_SERVICE_ACCOUNT_TOKEN"},
		{name: "a line indented by spaces", prefix: "  ", variable: "OP_X"},
		{name: "a declare -x", prefix: "declare -x ", variable: "OP_Y"},
		// The two shapes the name read still missed after issue #746's first round: the read anchors on one
		// optional prefix, so `declare -rx` and `typeset -x` - each a variable a shell exports with its own
		// options - left the VM with no warning, though the merge dropped the line (issue #746, review round 1).
		{name: "a declare -rx", prefix: "declare -rx ", variable: "OP_SERVICE_ACCOUNT_TOKEN"},
		{name: "a typeset -x", prefix: "typeset -x ", variable: "OP_W"},
		{name: "a readonly", prefix: "readonly ", variable: "OP_Z"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// The stale line, spelled as the shell wrote it, with the obviously invented sentinel of its
			// variable: no literal here is a credential (gosec G101, CLAUDE.md rule 3).
			line := tc.prefix + tc.variable + "=" + sentinelValue(tc.variable)

			sb := newSandbox(t)
			env := withOPVariables(sb.vmEnvEnv())

			sb.seedDaemonEnvWith(t, line, "OPX_KEEP=keep", "MY_OP_KEEP=keep")

			stdout, stderr, err := runMake(t, []string{"vm-env", "VM_ENV=" + narrowed}, env)
			if err != nil {
				t.Fatalf("make vm-env VM_ENV=%s with the stale line %q in the VM's daemon.env: %v\nstdout: %s\nstderr: %s",
					narrowed, line, err, stdout, stderr)
			}

			body, readErr := os.ReadFile(sb.daemonEnvPath())
			if readErr != nil {
				t.Fatalf("read the VM's daemon.env after make vm-env VM_ENV=%s: %v", narrowed, readErr)
			}

			lines := sortedEnvLines(string(body))

			for _, kept := range lines {
				if strings.HasPrefix(kept, tc.variable+"=") || kept == line {
					t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s still holds %q (the lines it holds: %v): an OP_ line is dropped whatever a shell wrote before it, as a plain one is (PRD #730 M1, AC2)",
						narrowed, kept, lines)
				}
			}

			// The plain lines beside it stay, so naming the dropped variable must not come at the cost of the
			// lines the merge keeps: a control that only starts with OP among them.
			for _, control := range opControls {
				if !slices.Contains(lines, control+"=keep") {
					t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s no longer holds %s=keep: the merge keeps every plain line that is no OP_ variable, and %q is no safe line of its own (PRD #730 M1, AC2). The lines it wrote: %v",
						narrowed, control, line, lines)
				}
			}

			// The advice: the warning names the variable and says what to do about it. Without the name the
			// maintainer does not know which variable left the file, and without the advice does not rotate
			// the token that sat in it.
			if !strings.Contains(stderr, tc.variable) {
				t.Errorf("make vm-env VM_ENV=%s dropped the stale line %q from the VM's daemon.env without a warning on stderr that names %s: the line held the token in a form a shell writes, and a maintainer told nothing of it never rotates it (PRD #730 M1, AC2)\nstdout: %s\nstderr: %s",
					narrowed, line, tc.variable, stdout, stderr)
			}

			if !strings.Contains(stderr, "rotate the service account's token") {
				t.Errorf("make vm-env VM_ENV=%s dropped the stale line %q without the advice to rotate the service account's token: a 1Password variable in daemon.env is a token every agent in the VM could read, so the warning that names it must say what to do with it (PRD #730 M1, AC2)\nstdout: %s\nstderr: %s",
					narrowed, line, stdout, stderr)
			}

			secrets := append(opSecrets(), secret{kind: "value of " + tc.variable, value: sentinelValue(tc.variable)})

			assertNoSecrets(t, "make vm-env VM_ENV="+narrowed+"'s output", stdout+stderr, secrets)
			assertNoSecrets(t, "the VM's daemon.env after make vm-env VM_ENV="+narrowed, string(body), secrets)
		})
	}
}

// TestMakeVMEnvMergeCountsAnOPLineItCannotName pins the cost of the OP_ read's own boundary: the name is read only
// behind a declaration prefix, so a line that assigns the OP_ variable after another assignment (`export A=1 OP_X=y`),
// as an append (`OP_X+=y`) or to an array subscript (`OP_X[0]=y`) is dropped like every other line the merge does not
// keep, and it is never named - naming it needs a read anywhere in the line, where a fragment of a value that sat in
// daemon.env must never reach the output (issue #746, review round 1, ADR 0052). What the merge must not lose with the
// name is the advice: a dropped line that spells an OP_ assignment anywhere holds a 1Password variable, so the run
// must still say to rotate the service account's token, without a name, or a maintainer learns nothing of the token
// every agent of the VM could read (issue #746, audit round 2, PRD #730 M1, AC2 and AC8). The drop itself is what
// matters: the token leaves the VM's daemon.env whether or not the warning can name it.
func TestMakeVMEnvMergeCountsAnOPLineItCannotName(t *testing.T) {
	t.Parallel()

	// One of the names VM_ENV still lists, so the merge has a line to replace and the run is a merge.
	const narrowed = "DEEPSEEK_API_KEY"

	// The stale lines, each spelled as a shell writes it and each holding the obviously invented sentinel of the
	// OP_ variable it assigns: no literal here is a credential (gosec G101, CLAUDE.md rule 3). Every one spells the
	// OP_ assignment where no declaration prefix stands directly before the variable's name, so the name read never
	// reaches it, and none is a plain NAME=value assignment of vm-env's safe-line rule, so the merge drops it.
	cases := []struct {
		name string // the line's shape, for the subtest's name
		line string // the line itself, with its sentinel value where its value goes
	}{
		{name: "an export that also assigns another variable", line: "export A=1 OP_X=" + sentinelValue("OP_X")},
		// The shapes the merge met with no word at all after issue #746's first round: the service account's token
		// itself behind another assignment, a plain assignment before an OP_ one, and an append, whose `+` sits
		// between the name and the `=` the read needs (issue #746, audit round 2).
		{
			name: "another assignment before the service account's token",
			line: "export A=1 OP_SERVICE_ACCOUNT_TOKEN=" + sentinelValue("OP_SERVICE_ACCOUNT_TOKEN"),
		},
		{name: "a plain assignment before an OP_ assignment", line: "A=1 OP_X=" + sentinelValue("OP_X")},
		{name: "an append", line: "OP_X+=" + sentinelValue("OP_X")},
		// The shape an array subscript gives the assignment (issue #746, audit round 3): the `[` stands between the
		// name and the `=`, as the `+` of an append does, so the name read never names the variable - and the advice
		// must not be lost with the name.
		{name: "an array subscript assignment", line: "OP_X[0]=" + sentinelValue("OP_X")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)
			env := withOPVariables(sb.vmEnvEnv())

			sb.seedDaemonEnvWith(t, tc.line, "OPX_KEEP=keep", "MY_OP_KEEP=keep")

			stdout, stderr, err := runMake(t, []string{"vm-env", "VM_ENV=" + narrowed}, env)
			if err != nil {
				t.Fatalf("make vm-env VM_ENV=%s with the stale line %q in the VM's daemon.env: %v\nstdout: %s\nstderr: %s",
					narrowed, tc.line, err, stdout, stderr)
			}

			body, readErr := os.ReadFile(sb.daemonEnvPath())
			if readErr != nil {
				t.Fatalf("read the VM's daemon.env after make vm-env VM_ENV=%s: %v", narrowed, readErr)
			}

			lines := sortedEnvLines(string(body))

			// Dropped: the line is no plain NAME=value assignment, so a merge keeps neither the whole line nor
			// the value it assigns, as it keeps no other line it cannot read as one plain assignment.
			for _, kept := range lines {
				if kept == tc.line {
					t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s still holds %q (the lines it holds: %v): a line that assigns an OP_ variable after another assignment is dropped like any other line that is no plain NAME=value assignment (PRD #730 M1, AC2)",
						narrowed, tc.line, lines)
				}
			}

			for _, s := range opSecrets() {
				if slices.ContainsFunc(lines, func(kept string) bool { return strings.Contains(kept, s.value) }) {
					t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s holds the %s, which the dropped line held: the merge writes no line but the plain ones it keeps, so no part of a dropped value may reach the file (PRD #730 M1, AC2, CLAUDE.md rule 3)",
						narrowed, s.kind)
				}
			}

			// The plain lines beside it stay, so dropping the line costs nothing the merge keeps: a control that
			// only starts with OP among them.
			for _, control := range opControls {
				if !slices.Contains(lines, control+"=keep") {
					t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s no longer holds %s=keep: the merge keeps every plain line that is no OP_ variable, and %q is no safe line of its own (PRD #730 M1, AC2). The lines it wrote: %v",
						narrowed, control, tc.line, lines)
				}
			}

			// The count: the maintainer learns that a line of daemon.env left, without a name that would have to
			// be read anywhere in the line. One line is what this earlier file holds besides its plain ones.
			droppedWarning := regexp.MustCompile(`(?i)dropped\s+(\d+)\s+line`)

			match := droppedWarning.FindStringSubmatch(stdout + stderr)

			switch {
			case match == nil:
				t.Errorf("make vm-env VM_ENV=%s dropped the stale line %q without saying how many lines of the earlier daemon.env it dropped: a merge that discards a line silently leaves a maintainer with no way to learn that daemon.env lost it (PRD #730 M1, AC2)\nstdout: %s\nstderr: %s",
					narrowed, tc.line, stdout, stderr)
			case match[1] != "1":
				t.Errorf("make vm-env VM_ENV=%s warns that it dropped %s line(s), want 1: the dropped-lines count is every line of the earlier daemon.env that held something and is no plain NAME=value assignment, the stale line among them even though no warning can name it (PRD #730 M1, AC2)\nstdout: %s\nstderr: %s",
					narrowed, match[1], stdout, stderr)
			}

			// The advice, without the name: the line spells an OP_ assignment, so a 1Password variable sat in the
			// VM's daemon.env where every agent the VM starts could read it, and a maintainer told only how many
			// lines left never learns that there is a token to rotate (issue #746, audit round 2).
			if !strings.Contains(stderr, "rotate the service account's token") {
				t.Errorf("make vm-env VM_ENV=%s dropped the stale line %q without the advice to rotate the service account's token: the line spells an OP_ assignment, so a 1Password variable sat where every agent in the VM could read it, and the warning cannot name it, because the OP_ name is read only behind a declaration prefix - but it must still say what to do with the token the line held (PRD #730 M1, AC2, issue #746)\nstdout: %s\nstderr: %s",
					narrowed, tc.line, stdout, stderr)
			}

			secrets := opSecrets()

			assertNoSecrets(t, "make vm-env VM_ENV="+narrowed+"'s output", stdout+stderr, secrets)
			assertNoSecrets(t, "the VM's daemon.env after make vm-env VM_ENV="+narrowed, string(body), secrets)
		})
	}
}

// TestMakeVMEnvReplaceWarnsNamelessOfAnOPLineItCannotName pins the same advice in the mode the default VM_ENV runs: a
// replace drops the VM's whole daemon.env, and the OP_ read cannot name a line that assigns the OP_ variable after
// another assignment (`export A=1 OP_X=y`). The line leaves the VM either way, so the run must still say to rotate the
// service account's token - without a name, and without printing any part of the line, which may hold a credential
// (issue #746, ADR 0052, PRD #730 M1, AC2 and AC8). No VM_ENV is given on the command line, so this is the default
// replace a maintainer runs.
func TestMakeVMEnvReplaceWarnsNamelessOfAnOPLineItCannotName(t *testing.T) {
	t.Parallel()

	// The stale line, spelled as a shell writes an export that also assigns another variable, with the obviously
	// invented sentinel of the OP_ variable it assigns: no literal here is a credential (gosec G101, CLAUDE.md
	// rule 3).
	line := "export A=1 OP_X=" + sentinelValue("OP_X")

	sb := newSandbox(t)
	sb.seedDaemonEnvWith(t, line, "OPX_KEEP=keep", "MY_OP_KEEP=keep")

	stdout, stderr, err := runMake(t, []string{"vm-env"}, sb.vmEnvEnv())
	if err != nil {
		t.Fatalf("make vm-env with the stale line %q in the VM's daemon.env: %v\nstdout: %s\nstderr: %s",
			line, err, stdout, stderr)
	}

	body, readErr := os.ReadFile(sb.daemonEnvPath())
	if readErr != nil {
		t.Fatalf("read the VM's daemon.env after make vm-env: %v", readErr)
	}

	lines := sortedEnvLines(string(body))

	// The replace wrote the credentials it names and none of the earlier file's lines, the stale one among them:
	// the 1Password variable left the VM, which is what the advice is about.
	for _, stale := range []string{line, "OPX_KEEP=keep", "MY_OP_KEEP=keep"} {
		if slices.Contains(lines, stale) {
			t.Errorf("the VM's daemon.env after make vm-env still holds %q (the lines it holds: %v): a replace writes the whole file from the credentials VM_ENV names, so no line of the earlier one survives (PRD #730 M1, AC2)",
				stale, lines)
		}
	}

	for _, name := range vmEnvDefaultNames(t) {
		if want := name + "=" + fakeEnvValue(name); !slices.Contains(lines, want) {
			t.Errorf("the VM's daemon.env after make vm-env holds no %s: a replace writes exactly the credentials the default VM_ENV names (PRD #730 M1, AC4). The lines it wrote: %v",
				name, lines)
		}
	}

	text := stdout + stderr

	// The advice: a dropped line that spells an OP_ assignment may hold the service account's token, and a
	// maintainer told nothing never rotates it (issue #746, ADR 0052).
	if !strings.Contains(stderr, "rotate the service account's token") {
		t.Errorf("make vm-env dropped the line %q, which spells an OP_ assignment, without the advice to rotate the service account's token: a 1Password variable sat where every agent in the VM could read it, and the warning must say what to do with it even when it cannot name it (PRD #730 M1, AC2, issue #746)\nstdout: %s\nstderr: %s",
			line, stdout, stderr)
	}

	// No name, no fragment: the OP_ name is read only behind a declaration prefix, and this line has none directly
	// before the variable's name, while a read anywhere in the line could print a fragment of a value that may hold a
	// credential - so the run prints neither the name nor the value (ADR 0052, AC8).
	if strings.Contains(text, "OP_X") {
		t.Errorf("make vm-env's output prints OP_X, the name of the variable the dropped line assigns: the OP_ read names only a line with a declaration prefix, so a line of this shape is never named - and the name is a literal that mode could only reach inside a value (PRD #730 M1, AC8, issue #746)\nstdout: %s\nstderr: %s",
			stdout, stderr)
	}

	assertNoSecrets(t, "make vm-env's output", text, opSecrets())
}

// TestMakeVMEnvWarnsOnceOfANamedAndASuspectOPLine pins that the two OP_ warnings do not come twice for one file: a
// daemon.env that holds both a line the OP_ read can name (`export OP_A=y`, behind a declaration prefix) and one it
// cannot (`A=1 OP_B=y`, which spells an OP_ assignment anywhere) holds 1Password variables that left the VM, and a
// maintainer gets the advice to rotate the service account's token once, in the warning that names the variable the
// read found - never a second, nameless warning for the same drop, which would send a maintainer looking for a token
// that never sat there (issue #746, review round 3, PRD #730 M1, AC2 and AC8). Both modes are pinned: a replace drops
// the whole file, a merge its unread lines, and the advice must come once in either. No value of either line may
// reach the output or the file the run wrote.
func TestMakeVMEnvWarnsOnceOfANamedAndASuspectOPLine(t *testing.T) {
	t.Parallel()

	// One of the names VM_ENV still lists, so a VM_ENV on the command line makes the run a merge; no VM_ENV on the
	// command line is the default replace.
	const narrowed = "DEEPSEEK_API_KEY"

	// The two lines, each with the obviously invented sentinel of the variable it assigns: no literal here is a
	// credential (gosec G101, CLAUDE.md rule 3). The first stands behind a declaration prefix of its own, so the OP_
	// read names it; the second spells its assignment after another one, where no declaration prefix stands before
	// the name, so the read cannot (PRD #730 M1, AC2, ADR 0052).
	named := "export OP_A=" + sentinelValue("OP_A")
	suspect := "A=1 OP_B=" + sentinelValue("OP_B")

	cases := []struct {
		name string   // the mode's shape, for the subtest's name
		args []string // the make arguments, which decide the mode
	}{
		{name: "a merge", args: []string{"vm-env", "VM_ENV=" + narrowed}},
		{name: "the default replace", args: []string{"vm-env"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sb := newSandbox(t)

			sb.seedDaemonEnvWith(t, named, suspect, "OPX_KEEP=keep")

			stdout, stderr, err := runMake(t, tc.args, sb.vmEnvEnv())
			if err != nil {
				t.Fatalf("make %s with a daemon.env that holds both %q and %q: %v\nstdout: %s\nstderr: %s",
					strings.Join(tc.args, " "), named, suspect, err, stdout, stderr)
			}

			text := stdout + stderr

			// One file, one advice: the nameless warning is what a run that can name nothing prints, so it must not
			// follow the named one when the read found a variable to name (issue #746, review round 3).
			if got := strings.Count(text, "rotate the service account's token"); got != 1 {
				t.Errorf("make %s printed the advice to rotate the service account's token %d times for one daemon.env that holds one OP_ line the read can name and one it cannot, want 1: the named warning already carries the advice, so the nameless one names no second token to rotate, and a maintainer told of two looks for a token that never sat there (issue #746, review round 3, PRD #730 M1, AC2)\nstdout: %s\nstderr: %s",
					strings.Join(tc.args, " "), got, stdout, stderr)
			}

			// The one warning names the variable the read found ...
			if !strings.Contains(stderr, "OP_A") {
				t.Errorf("make %s dropped the %q line without a warning that names OP_A: the line stands behind a declaration prefix, so the OP_ read can name the variable, and a maintainer told only that a line left does not know which token to rotate (PRD #730 M1, AC2)\nstdout: %s\nstderr: %s",
					strings.Join(tc.args, " "), named, stdout, stderr)
			}

			// ... and never the one it could not, whose name only a read inside another line's text could produce.
			if strings.Contains(text, "OP_B") {
				t.Errorf("make %s printed OP_B, the variable of the dropped line %q that the OP_ read cannot name: the name is read only behind a declaration prefix, so that line is never named, and a fragment of the line's text must never reach the output (PRD #730 M1, AC8, ADR 0052, issue #746)\nstdout: %s\nstderr: %s",
					strings.Join(tc.args, " "), suspect, stdout, stderr)
			}

			secrets := []secret{
				{kind: "value of the named OP_A line", value: sentinelValue("OP_A")},
				{kind: "value of the OP_B line the read cannot name", value: sentinelValue("OP_B")},
			}

			assertNoSecrets(t, "make "+strings.Join(tc.args, " ")+"'s output", text, secrets)

			body, readErr := os.ReadFile(sb.daemonEnvPath())
			if readErr != nil {
				t.Fatalf("read the VM's daemon.env after make %s: %v", strings.Join(tc.args, " "), readErr)
			}

			assertNoSecrets(t, "the VM's daemon.env after make "+strings.Join(tc.args, " "), string(body), secrets)
		})
	}
}

// TestMakeVMEnvMergeNeverNamesAFragmentOfADroppedValue pins the OP_ read's other boundary: a line a shell wrote as
// the continuation of a multi-line quoted value can read as an assignment of an OP_ variable although it is a piece of
// the value the line above it opened. The merge drops it - it is no plain NAME=value assignment - and its warning
// must say to rotate the service account's token without printing a name read out of the fragment, which is a piece
// of a value that sat in the VM's daemon.env and must never reach the output (issue #746, audit round 2, ADR 0052,
// PRD #730 M1, AC2 and AC8).
func TestMakeVMEnvMergeNeverNamesAFragmentOfADroppedValue(t *testing.T) {
	t.Parallel()

	// One of the names VM_ENV still lists, so the merge has a line to replace and the run is a merge.
	const narrowed = "DEEPSEEK_API_KEY"

	// A value a shell's quoting split over two lines: the first opens the quote and the second, holding the rest
	// of the value, begins in the shape of an OP_ assignment. Neither line is a plain NAME=value assignment of
	// vm-env's safe-line rule, so the merge drops both (issue #746, audit round 2).
	continuation := []string{`X="first`, `-OP_abcSECRET="`}

	// The shapes the warning must not print: the fragment the second line spells, and its tail, which is all a read
	// that dropped the prefix would print. Kept apart so a failure message names what must never be printed without
	// writing it as part of the value.
	fragments := []string{"OP_abcSECRET", "abcSECRET"}

	sb := newSandbox(t)
	env := withOPVariables(sb.vmEnvEnv())

	sb.seedDaemonEnvWith(t, append(slices.Clone(continuation), "OPX_KEEP=keep", "MY_OP_KEEP=keep")...)

	stdout, stderr, err := runMake(t, []string{"vm-env", "VM_ENV=" + narrowed}, env)
	if err != nil {
		t.Fatalf("make vm-env VM_ENV=%s with a daemon.env that holds the two lines %q: %v\nstdout: %s\nstderr: %s",
			narrowed, continuation, err, stdout, stderr)
	}

	body, readErr := os.ReadFile(sb.daemonEnvPath())
	if readErr != nil {
		t.Fatalf("read the VM's daemon.env after make vm-env VM_ENV=%s: %v", narrowed, readErr)
	}

	lines := sortedEnvLines(string(body))

	// Dropped: neither line is a plain NAME=value assignment, so the merge keeps no part of the value.
	for _, dropped := range continuation {
		if slices.Contains(lines, dropped) {
			t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s still holds %q (the lines it holds: %v): neither line of a value split over two lines is a plain NAME=value assignment, so a merge drops both (PRD #730 M1, AC2)",
				narrowed, dropped, lines)
		}
	}

	// The plain lines beside them stay, so dropping the two costs nothing the merge keeps.
	for _, control := range opControls {
		if !slices.Contains(lines, control+"=keep") {
			t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s no longer holds %s=keep: the merge keeps every plain line that is no OP_ variable, and neither line of the split value is one (PRD #730 M1, AC2). The lines it wrote: %v",
				narrowed, control, lines)
		}
	}

	text := stdout + stderr

	for _, fragment := range fragments {
		if strings.Contains(text, fragment) {
			t.Errorf("make vm-env VM_ENV=%s prints %s, a fragment of the value of the dropped line %q: the warning that names the dropped OP_ variables reads a name out of the middle of a value, and a value that sat in daemon.env may hold a credential (PRD #730 M1, AC2 and AC8, issue #746)\nstdout: %s\nstderr: %s",
				narrowed, fragment, continuation[1], stdout, stderr)
		}
	}

	// The advice the name read cannot give: the merge dropped a line that spells an OP_ assignment, so the token
	// may have sat there, and a maintainer told nothing never rotates it (issue #746, audit round 2).
	if !strings.Contains(stderr, "rotate the service account's token") {
		t.Errorf("make vm-env VM_ENV=%s dropped the line %q, which spells an OP_ assignment, without the advice to rotate the service account's token: a 1Password variable may sit where every agent in the VM could read it, and the warning must say what to do with it even when it cannot name it (PRD #730 M1, AC2, issue #746)\nstdout: %s\nstderr: %s",
			narrowed, continuation[1], stdout, stderr)
	}

	assertNoSecrets(t, "make vm-env VM_ENV="+narrowed+"'s output", text, opSecrets())
}

// TestMakeVMEnvMergeNeverNamesAFragmentOfAKeptValue pins AC2's other half: the warning that names the OP_ lines a
// merge dropped must read the variable a line assigns, never a fragment of a value. A kept line such as
// SOME_KEY=abc/OP_frag9=x passes vm-env's safe-line rule (letters, digits, / + . - =) and is kept byte for byte,
// and a name read anywhere in it would make the warning print OP_frag9 - a piece of another variable's value - and
// claim a removal that never happened (AC2 and AC8).
func TestMakeVMEnvMergeNeverNamesAFragmentOfAKeptValue(t *testing.T) {
	t.Parallel()

	// The kept line's value spells a fragment that reads as an OP_ name: no variable of that name exists, and the
	// line assigns SOME_KEY.
	const keptLine = "SOME_KEY=abc/OP_frag9=x"

	// The fragment's spelling, kept apart so a failure message can name what must never be printed without
	// writing it as the value itself.
	const fragment = "OP_frag9"

	// One of the names VM_ENV still lists, so the merge has a line to replace beside the ones it keeps.
	const narrowed = "DEEPSEEK_API_KEY"

	sb := newSandbox(t)
	env := withOPVariables(sb.vmEnvEnv())

	sb.seedDaemonEnvWith(t,
		"OP_SERVICE_ACCOUNT_TOKEN="+sentinelValue("OP_SERVICE_ACCOUNT_TOKEN"),
		"OP_TEST_UNLISTED_1="+sentinelValue("OP_TEST_UNLISTED_1"),
		"OPX_KEEP=keep",
		"MY_OP_KEEP=keep",
		keptLine)

	stdout, stderr, err := runMake(t, []string{"vm-env", "VM_ENV=" + narrowed}, env)
	if err != nil {
		t.Fatalf("make vm-env VM_ENV=%s with a daemon.env that holds %q: %v\nstdout: %s\nstderr: %s",
			narrowed, keptLine, err, stdout, stderr)
	}

	body, readErr := os.ReadFile(sb.daemonEnvPath())
	if readErr != nil {
		t.Fatalf("read the VM's daemon.env after make vm-env VM_ENV=%s: %v", narrowed, readErr)
	}

	lines := sortedEnvLines(string(body))

	if !slices.Contains(lines, keptLine) {
		t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s no longer holds %q byte for byte: the line is a plain NAME=value assignment of vm-env's safe-line rule, so a merge keeps it as it keeps the two controls (PRD #730 M1, AC2). The lines it wrote: %v",
			narrowed, keptLine, lines)
	}

	text := stdout + stderr

	if strings.Contains(text, fragment) {
		t.Errorf("make vm-env VM_ENV=%s prints %s, a fragment of the value of the kept line %q: the warning that names the dropped OP_ variables reads a name out of the middle of a value, prints a piece of a value that was never a variable, and claims the line was removed although it is kept, so a maintainer rotates a service account unless they read the file (PRD #730 M1, AC2 and AC8)\nstdout: %s\nstderr: %s",
			narrowed, fragment, keptLine, stdout, stderr)
	}

	// The real OP_ lines are still dropped, named on stderr and gone from the file: the fragment must not have
	// cost the warning the names it exists for.
	for _, dropped := range []string{"OP_SERVICE_ACCOUNT_TOKEN", "OP_TEST_UNLISTED_1"} {
		if !strings.Contains(stderr, dropped) {
			t.Errorf("make vm-env VM_ENV=%s dropped the stale %s line from the VM's daemon.env without a warning on stderr that names it (PRD #730 M1, AC2)\nstdout: %s\nstderr: %s",
				narrowed, dropped, stdout, stderr)
		}

		if slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, dropped+"=") }) {
			t.Errorf("the VM's daemon.env after make vm-env VM_ENV=%s still holds a %s line, so a fragment in another value kept a real OP_ line alive (PRD #730 M1, AC2). The lines it wrote: %v",
				narrowed, dropped, lines)
		}
	}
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

	// The two targets that run dev/agents-app-token.sh with make's whole environment (PRD #730 M1, AC3): the script
	// calls limactl itself in limactl mode (its vm_send), so the OP_ variables make holds reach that limactl unless
	// the target hands the script an environment without them - a script cannot filter names it was never told
	// about. The App's own three variables must still reach it: the mint is what writes the token into the VM.
	t.Run("make agents-token", func(t *testing.T) {
		t.Parallel()

		f := newLimaMintingTokenFixture(t)
		withOPVariables(f.env)

		// The fake limactl runs the VM's write on this machine instead of only capturing the stream, so a mint
		// whose App variables a target stripped fails here rather than passing on a capture that runs nothing.
		delete(f.env, "SHIFT2EU_TEST_LIMA_CAPTURE")

		stdout, stderr, err := f.runFromEnv(t, "agents-token", f.env["LIMA_INSTANCE"])
		if err != nil {
			t.Fatalf("make agents-token with the 1Password variables in its environment: %v\nstdout: %s\nstderr: %s",
				err, stdout, stderr)
		}

		// The mint still works: the App's variables reached the script, which minted with them and wrote the token
		// into the VM. A target that dropped them with the OP_ ones leaves the VM without a token.
		readTwoLines(t, f.sb.vmPath(agentsTokenFile), 0o600)

		log := f.sb.argvLogText(t)

		if len(invocations(log, "limactl")) == 0 {
			t.Fatalf("make agents-token with the 1Password variables in its environment ran no limactl at all, so this test pins nothing about what limactl sees\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}

		names := envNamesSet(t, log)

		for _, name := range appVariables {
			if !slices.Contains(names, name) {
				t.Errorf("the limactl of make agents-token records no %s: the script mints with the App's variables, so a target that stripped them beside the OP_ ones hands it no key and writes no token into the VM (PRD #730 M1, AC3)",
					name)
			}
		}

		assertNoOPVariable(t, "the limactl of make agents-token", names,
			"the script calls limactl itself with the environment make gave it, and the token reads every item of its vault")
		assertBothControlsReached(t, "the limactl of make agents-token", names, "make agents-token")
	})

	// The refresh mints in the foreground and runs until it is stopped, so its VM write is made to fail with status 3
	// - the VM refused the write, one of the two failures the script stops on - and the run ends after the limactl
	// call whose environment this test pins.
	t.Run("make agents-token-refresh", func(t *testing.T) {
		t.Parallel()

		f := newLimaMintingTokenFixture(t)
		withOPVariables(f.env)

		refusing := filepath.Join(f.sb.root, "refusing")
		writeFileMode(t, filepath.Join(refusing, "limactl"), []byte(refusingLimactl), 0o700)
		f.env["LIMACTL"] = filepath.Join(refusing, "limactl")

		stdout, stderr, err := f.runFromEnv(t, "agents-token-refresh", f.env["LIMA_INSTANCE"])
		if err == nil {
			t.Fatalf("make agents-token-refresh exited 0 although the VM refused the write: the refresh stops on that permanent failure, so this test would otherwise wait on a loop (PRD #730 M1, AC3)\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}

		log := f.sb.argvLogText(t)

		if len(invocations(log, "limactl")) == 0 {
			t.Fatalf("make agents-token-refresh with the 1Password variables in its environment ran no limactl at all, so this test pins nothing about what limactl sees\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}

		names := envNamesSet(t, log)

		for _, name := range appVariables {
			if !slices.Contains(names, name) {
				t.Errorf("the limactl of make agents-token-refresh records no %s: the refresh mints with the App's variables, so a target that stripped them beside the OP_ ones stops with no key (PRD #730 M1, AC3)",
					name)
			}
		}

		assertNoOPVariable(t, "the limactl of make agents-token-refresh", names,
			"the refresh calls limactl itself with the environment make gave it, and the token reads every item of its vault")
		assertBothControlsReached(t, "the limactl of make agents-token-refresh", names, "make agents-token-refresh")
	})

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

// failingAwk is the awk these runs plant first on PATH: it cannot run, so OP_UNSET_ARGS expands to the fail-closed
// `-u =` and every target that hands that expansion to a command must refuse rather than run the command unfiltered.
const failingAwk = "#!/bin/sh\nexit 1\n"

// plantFailingAwk writes the awk that cannot run into the sandbox's directory of fakes, which every fixture here
// puts first on PATH, and gives env the OP_ variables a shell that ran `op run` holds.
func plantFailingAwk(t *testing.T, sb *sandbox, env map[string]string) {
	t.Helper()

	writeFileMode(t, filepath.Join(sb.binDir, "awk"), []byte(failingAwk), 0o700)
	withOPVariables(env)
}

// failsClosedRun is one run of a target that needs the OP_ filter: the sandbox whose argv log records every command
// the recipe ran, the run's output and status, and what the target writes only once the command the filter guards
// runs - so a RED that made the command start is seen rather than waited on.
type failsClosedRun struct {
	sb     *sandbox
	stdout string
	stderr string
	err    error
	// mustNotExist are the files the target writes only if its command starts: the sandbox is fresh, so a file
	// there proves the command ran.
	mustNotExist []string
}

// TestMakeLimactlFailsClosedWithoutTheFilter pins the filter's fail-closed rule (PRD #730 M1, AC3) on every target
// that hands it to a command: OP_UNSET_ARGS is a shell expansion of awk over make's own environment, so an awk that
// cannot run leaves it empty, and every OP_ variable would then reach limactl exactly as it does today - the one
// failure that must not pass silently. When the filter cannot run, the command must not run either: make exits
// non-zero, no fake limactl records an environment at all, and dev/agents-app-token.sh never starts - it is the
// script that calls limactl with the environment the target gave it, so a target that let it run with no filter
// would hand the token to a limactl of its own.
func TestMakeLimactlFailsClosedWithoutTheFilter(t *testing.T) {
	t.Parallel()

	// The refresh's pid file and log, named the way agents-token-refresh-start names them.
	refreshState := func(name string) string { return "agents-token-refresh-" + hostTargetInstance + name }

	cases := []struct {
		name string
		// run plants the failing awk first on PATH, runs the target, and returns what the run recorded.
		run func(t *testing.T) failsClosedRun
	}{
		{
			name: "make vm-shell",
			run: func(t *testing.T) failsClosedRun {
				t.Helper()

				f := newLimaMakeFixture(t)
				plantFailingAwk(t, f.sb, f.env)

				stdout, stderr, err := f.runFromEnv(t, "vm-shell", f.env["LIMA_INSTANCE"])

				return failsClosedRun{sb: f.sb, stdout: stdout, stderr: stderr, err: err}
			},
		},
		{
			// The target hands the expansion to env, which refuses an `-u =` rather than run the script
			// unfiltered: the mint's token file is what a started script writes into the VM.
			name: "make agents-token",
			run: func(t *testing.T) failsClosedRun {
				t.Helper()

				f := newLimaMintingTokenFixture(t)
				plantFailingAwk(t, f.sb, f.env)

				// The fake limactl runs the VM's write on this machine, so a script that started would really
				// write the token where the check looks for it.
				delete(f.env, "SHIFT2EU_TEST_LIMA_CAPTURE")

				stdout, stderr, err := f.runFromEnv(t, "agents-token", f.env["LIMA_INSTANCE"])

				return failsClosedRun{
					sb:           f.sb,
					stdout:       stdout,
					stderr:       stderr,
					err:          err,
					mustNotExist: []string{f.sb.vmPath(agentsTokenFile)},
				}
			},
		},
		{
			// The refresh mints until it is stopped, so its VM write is made to fail with status 3 - the
			// failure the script stops on - and a RED sees the limactl call instead of waiting on a loop.
			name: "make agents-token-refresh",
			run: func(t *testing.T) failsClosedRun {
				t.Helper()

				f := newLimaMintingTokenFixture(t)
				plantFailingAwk(t, f.sb, f.env)

				refusing := filepath.Join(f.sb.root, "refusing")
				writeFileMode(t, filepath.Join(refusing, "limactl"), []byte(refusingLimactl), 0o700)
				f.env["LIMACTL"] = filepath.Join(refusing, "limactl")

				stdout, stderr, err := f.runFromEnv(t, "agents-token-refresh", f.env["LIMA_INSTANCE"])

				return failsClosedRun{
					sb:           f.sb,
					stdout:       stdout,
					stderr:       stderr,
					err:          err,
					mustNotExist: []string{f.sb.vmPath(agentsTokenFile)},
				}
			},
		},
		{
			// The target reads the expansion itself and refuses an `-u =` before it starts anything: the check
			// follows the SHIFT2EU_AGENTS_APP_* one and comes before the foreign-jobs check, the state
			// directory, the log and the pid file, so the refresh leaves none of them behind.
			name: "make agents-token-refresh-start",
			run: func(t *testing.T) failsClosedRun {
				t.Helper()

				f := newTokenFixture(t, hostTargetInstance)
				plantFailingAwk(t, f.sb, f.env)

				stdout, stderr, err := runMake(t, []string{"agents-token-refresh-start"}, f.env)

				return failsClosedRun{
					sb:           f.sb,
					stdout:       stdout,
					stderr:       stderr,
					err:          err,
					mustNotExist: []string{f.statePath(refreshState(".pid")), f.statePath(refreshState(".lock")), f.statePath(refreshState(".log"))},
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			run := tc.run(t)

			if run.err == nil {
				t.Fatalf("%s exited 0 although the awk that fills OP_UNSET_ARGS could not run: the expansion is then the fail-closed `-u =`, so the command must refuse instead of running with every OP_ variable in its environment (PRD #730 M1, AC3)\nstdout: %s\nstderr: %s",
					tc.name, run.stdout, run.stderr)
			}

			// The refusal is the filter's own, and names it: a target that stopped for another reason would leave
			// this table pinning nothing about the fail-closed rule.
			if !strings.Contains(run.stderr, "awk could not list the OP_ variables") {
				t.Errorf("%s exited non-zero without the filter's own refusal on stderr, so the run stopped for a reason other than the awk that could not list the OP_ variables and this table pins nothing (PRD #730 M1, AC3)\nstdout: %s\nstderr: %s",
					tc.name, run.stdout, run.stderr)
			}

			if calls := invocations(run.sb.argvLogText(t), "limactl"); len(calls) != 0 {
				t.Errorf("%s ran limactl although the filter that drops the OP_ variables could not run: %v. The filter fails closed: with no list of names, the call keeps the token on the Mac by not happening (PRD #730 M1, AC3)",
					tc.name, calls)
			}

			for _, path := range run.mustNotExist {
				if _, statErr := os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
					t.Errorf("%s left %s behind although the filter could not run: the command ran with no list of the OP_ variables to drop, which is the failure the filter exists to refuse (PRD #730 M1, AC3) (stat: %v)",
						tc.name, path, statErr)
				}
			}
		})
	}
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

// vmEnvDefaultNames returns the credential names the Makefile's default VM_ENV lists, in its order: the ones
// make vm-env copies from the shell into the VM when nothing overrides them, read from the Makefile's own text
// rather than from a list kept here, so a default the Makefile gains reaches the tests that read it without a
// second place to keep in step (PRD #730 M1, AC4).
func vmEnvDefaultNames(t *testing.T) []string {
	t.Helper()

	value, ok := makeVariable(readRepoFile(t, makefilePath), "VM_ENV")
	if !ok {
		t.Fatalf("%s has no 'VM_ENV ?=' assignment, so the tests that read its default credentials cannot tell which names make vm-env copies into the VM (PRD #730 M1, AC4)", makefilePath)
	}

	names := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
	if len(names) == 0 {
		t.Fatalf("%s's default VM_ENV, %q, lists no credential name: a test that reads it would check nothing (PRD #730 M1, AC4)", makefilePath, value)
	}

	return names
}

// TestMakeUpAndEnvKeepTheCredentialsOutOfLima pins AC4: the credentials vm-env copies into the VM are only
// needed by the write that copies them, so `limactl start` and `limactl shell --start` - the two calls that leave
// a process behind on the Mac, Lima's long-running host agent - run without them, while make vm-env's write still
// delivers both into the VM's daemon.env, as it does today: the values travel on its standard input. The names
// the start calls may not see come from the Makefile's default VM_ENV, so a default credential added there and
// left out of VM_START_ENV fails this test.
func TestMakeUpAndEnvKeepTheCredentialsOutOfLima(t *testing.T) {
	t.Parallel()

	startCredentials := vmEnvDefaultNames(t)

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

			// A shell of the maintainer's holds every credential the default VM_ENV names, so the fixture's
			// environment holds one apiece: a start call may only keep one out by unsaying it, not by the
			// fixture never setting it (PRD #730 M1, AC4).
			for _, name := range startCredentials {
				f.env[name] = fakeEnvValue(name)
			}

			// The fake limactl's probe records the names this list holds, so the credential names the Makefile's
			// default VM_ENV holds reach the log although the probe's own list cannot name them in advance: a name
			// the probe never recorded is one this test could not see a start call keep out (PRD #730 M1, AC4).
			f.env[probeNamesVar] = strings.Join(startCredentials, " ")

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
					if slices.Contains(startCredentials, name) {
						t.Errorf("limactl %v, one of the calls that start the VM, ran with %s set: the host agent it leaves behind on the Mac needs no default VM_ENV credential - only make vm-env's write does, and its values travel on that write's standard input, so VM_START_ENV must unset every name VM_ENV's default lists (PRD #730 M1, AC4)\nstdout: %s\nstderr: %s",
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

		// A credential name the probe's fixed list does not hold: the write's limactl call sees it, and only
		// probeNamesVar can make the probe record it. That is the control the check above needs: a name VM_ENV's
		// default gained is one no fixed list of the probe holds in advance (PRD #730 M1, AC4).
		const probedCredential = "FOO_KEY"

		watched := append(slices.Clone(startCredentials), probedCredential)

		env[probedCredential] = fakeEnvValue(probedCredential)
		env[probeNamesVar] = strings.Join(watched, " ")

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

		// The probe recorded each name on the write's own limactl call, which runs with them set: that is what
		// makes the start calls' record of a name meaningful, as a probe that saw none of them would pass the check
		// above however many credentials VM_ENV's default gained. FOO_KEY is the one the probe's fixed list cannot
		// hold, so only probeNamesVar can make its record appear (PRD #730 M1, AC4).
		names := envNamesSet(t, sb.argvLogText(t))

		for _, name := range watched {
			if !slices.Contains(names, name) {
				t.Errorf("the limactl call make vm-env's write made recorded no %s, although the write runs with it set and %s lists it: the probe reads the names that list holds, and a name it records nowhere is one the start calls' check would pass unseen, so a credential added to VM_ENV's default and left out of VM_START_ENV would pass this test (PRD #730 M1, AC4). It recorded: %v",
					name, probeNamesVar, names)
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
// that got past those refusals: so dev/lima.yaml names no 1Password package and installs no `op` binary. The
// sample lines beside the template pin what a line is read as, so a name that only ends in one of the needles
// (stop.sh, desktop.sh, loop) is allowed by the same rule the template is read with.
func TestLimaTemplateInstallsNoOnePasswordCLI(t *testing.T) {
	t.Parallel()

	const template = "dev/lima.yaml"

	t.Run("the template", func(t *testing.T) {
		t.Parallel()

		for i, line := range strings.Split(readRepoFile(t, template), "\n") {
			if named := onePasswordIn(strings.ToLower(line)); named != "" {
				t.Errorf("%s:%d names %q: the VM installs no 1Password CLI, so a command that got past the agents' `op` refusal finds no binary to read a value with (PRD #730 M1, AC7): %s",
					template, i+1, named, strings.TrimSpace(line))
			}
		}
	})

	// A 1Password install is refused in each form a template installs a tool in, and a line that only spells a name
	// inside a longer one is allowed: the boundary decides, not the substring.
	cases := []struct {
		name string
		line string
		want string // the name onePasswordIn must report, and "" for a line that names no 1Password CLI
	}{
		{name: "the CLI's Ubuntu package", line: "apt-get install -y 1password-cli", want: "1password"},
		{name: "the CLI's installer downloaded beside another tool", line: "curl -fsSL -o /tmp/op.sh https://example.com/install.sh", want: "op.sh"},
		{name: "the CLI from its release archive", line: "curl -fsSL -o /tmp/op.zip https://example.com/op_linux_amd64.zip", want: "op_linux"},
		{name: "the binary downloaded into a directory of the PATH", line: "curl -fsSL -o /usr/local/bin/op https://example.com/download", want: "op"},
		{name: "a package list that names the binary", line: `pkgs="curl op jq"`, want: "op"},
		{name: "a script a later template line adds", line: "bash dev/stop.sh", want: ""},
		{name: "another script a later template line adds", line: "bash dev/desktop.sh", want: ""},
		{name: "a loop", line: "for i in 1 2 3; do echo loop; done", want: ""},
		{name: "the refusal text that names the CLI", line: "never run op, the CLI of the store the host's secrets live in", want: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := onePasswordIn(tc.line); got != tc.want {
				t.Errorf("onePasswordIn(%q) = %q, want %q: the template is read for a 1Password package or the `op` binary at a word or path boundary, so a line that merely spells one inside a longer name (stop.sh for op.sh, desktop.sh, loop) is no install, and every form an install takes is one (PRD #730 M1, AC7)",
					tc.line, got, tc.want)
			}
		})
	}
}

// onePasswordNames are the package and file names a 1Password CLI install goes by: Homebrew's cask, the shell
// installer's site and the binary of each release archive, lower-cased so a line's own spelling does not matter.
// Each is matched where a word or a path component starts, because a name a later template line adds may end in
// one (stop.sh and desktop.sh end in op.sh) and is no 1Password install.
var onePasswordNames = []string{"1password", "op-cli", "op.sh", "op_linux", "op_darwin"}

// opAsPathComponent matches the `op` binary where a line puts it as a path component of its own, as `curl -o
// /usr/local/bin/op` does: the path ends at the binary. Prose or a pattern that only spells the word (the
// template's own refusal text, the deny pattern beside it) is no install.
var opAsPathComponent = regexp.MustCompile(`(^|/)op([^A-Za-z0-9_-]|$)`)

// onePasswordIn returns what a lower-cased template line names or installs of the 1Password CLI - the package or
// file name it names, or "op" for the binary itself - and "" for a line that does neither. It is the one rule
// TestLimaTemplateInstallsNoOnePasswordCLI runs over dev/lima.yaml and over its sample lines, so a line the table
// allows is allowed in the template and every install form the table refuses is refused there.
func onePasswordIn(lower string) string {
	for _, name := range onePasswordNames {
		if atWordOrPathStart(lower, name) {
			return name
		}
	}

	if opAsPathComponent.MatchString(lower) || installedAsOP(lower) {
		return "op"
	}

	return ""
}

// atWordOrPathStart reports whether lower names needle where no letter, digit, underscore or hyphen precedes it -
// the boundary a word and a path component share, so `1password-cli`, `/tmp/op.sh` and `install op` match and
// `stop.sh`, `desktop.sh` and `loop` do not.
func atWordOrPathStart(lower, needle string) bool {
	for at := strings.Index(lower, needle); at >= 0; {
		if at == 0 || !nameByte(lower[at-1]) {
			return true
		}

		at += len(needle)

		next := strings.Index(lower[at:], needle)
		if next < 0 {
			return false
		}

		at += next
	}

	return false
}

// nameByte reports whether c may continue a file or variable name: a needle just after one is part of a longer
// name, not a word or path component of its own.
func nameByte(c byte) bool {
	return c == '_' || c == '-' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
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

	// The mint and the foreground refresh run the token script with make's whole environment, and the script prints
	// what it mints and where it writes it: a sentinel of an OP_ variable in its output or in the argv of what it ran
	// would be the token on its way into the VM or into a log (AC8). The refresh's VM write is refused with status 3,
	// so it stops instead of minting until the test ends.
	t.Run("make agents-token", func(t *testing.T) {
		t.Parallel()

		f := newLimaMintingTokenFixture(t)
		for name, value := range sentinelEnv(t) {
			f.env[name] = value
		}

		// The fake limactl runs the VM's write rather than only capturing the stream, so the run is a real mint.
		delete(f.env, "SHIFT2EU_TEST_LIMA_CAPTURE")

		stdout, stderr, err := f.runFromEnv(t, "agents-token", f.env["LIMA_INSTANCE"])
		if err != nil {
			t.Fatalf("make agents-token with a sentinel in every secret variable: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
		}

		assertNoSecrets(t, "make agents-token's output", stdout+stderr, opSecrets())
		assertNoSecrets(t, "make agents-token's output", stdout+stderr, credentialSecrets())
		assertNoSecrets(t, "the argv of the commands make agents-token ran", f.sb.argvLogText(t), opSecrets())
	})

	t.Run("make agents-token-refresh", func(t *testing.T) {
		t.Parallel()

		f := newLimaMintingTokenFixture(t)
		for name, value := range sentinelEnv(t) {
			f.env[name] = value
		}

		refusing := filepath.Join(f.sb.root, "refusing")
		writeFileMode(t, filepath.Join(refusing, "limactl"), []byte(refusingLimactl), 0o700)
		f.env["LIMACTL"] = filepath.Join(refusing, "limactl")

		stdout, stderr, err := f.runFromEnv(t, "agents-token-refresh", f.env["LIMA_INSTANCE"])
		if err == nil {
			t.Fatalf("make agents-token-refresh exited 0 although the VM refused the write, so the refresh did not stop: this subtest would wait on a loop (PRD #730 M1, AC5 and AC8)\nstdout: %s\nstderr: %s",
				stdout, stderr)
		}

		assertNoSecrets(t, "make agents-token-refresh's output", stdout+stderr, opSecrets())
		assertNoSecrets(t, "make agents-token-refresh's output", stdout+stderr, credentialSecrets())
		assertNoSecrets(t, "the argv of the commands make agents-token-refresh ran", f.sb.argvLogText(t), opSecrets())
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

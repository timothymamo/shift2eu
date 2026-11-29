// Helpers shared by the devenv tests that pin the agents App's token plumbing
// (PRD #161 milestone 1, design: .dot-agent-deck/prd161m1-design.md).
//
// Every script test runs in a sandbox: a fake HOME for the process that runs the host script, a fake HOME
// for the VM user a fake limactl stands in for, and a bin directory first on PATH that holds the fake
// limactl and a recording curl and openssl. The shims log their argv and then run the real tool, so a test
// can prove that the token, the JWT and no line of the App's key ever reach a command line. The GitHub API
// is an httptest server on 127.0.0.1 that verifies the RS256 JWT against the public half of a key the test
// invented in t.TempDir(): no test reaches the real API and no test holds a real credential (CLAUDE.md
// rule 3).
package devenv_test

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// moduleRoot is the repository root, from the package directory the tests run in.
const moduleRoot = "../.."

// The files of the development environment these tests pin, relative to the repository root.
const (
	vmInitScript = "dev/vm-init.sh"
	makefilePath = "Makefile"
)

// The two files the tokens script writes into the VM, relative to the VM user's home (design: PRD #161
// milestone 1, VM side). They are vars, not consts: a const whose name says what it is and whose value is a
// string literal trips gosec's hardcoded-credential rule, and these are paths, not credentials.
var (
	agentsMintScript       = filepath.Join("dev", "agents-app-token.sh")
	ghWrapperScript        = filepath.Join("dev", "gh-app-token.sh")
	vmGHWrapperScript      = filepath.Join("dev", "vm-gh-wrapper.sh")
	vmAgentsTokenSSHScript = filepath.Join("dev", "vm-agents-token-ssh.sh")
	agentsTokenFile        = filepath.Join(".config", "shift2eu", "agents-app-token")
	agentsIdentityFile     = filepath.Join(".config", "shift2eu", "agents-app-identity")
)

// readRepoFile reads a file of the repository, failing when it is not there.
func readRepoFile(t *testing.T, rel string) string {
	t.Helper()

	body, err := os.ReadFile(filepath.Join(moduleRoot, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}

	return string(body)
}

// scriptPath returns the absolute path of a script of dev/, failing the test when the script does not exist
// yet: the PRD milestone or issue that adds it is the one whose tests fail here, and a missing script is the RED
// such a test exists for, never a reason to skip.
func scriptPath(t *testing.T, rel string) string {
	t.Helper()

	path, err := filepath.Abs(filepath.Join(moduleRoot, rel))
	if err != nil {
		t.Fatalf("resolve %s: %v", rel, err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("%s does not exist yet: the PRD milestone or issue that adds it has not landed: %v", rel, err)
	}

	if !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file", rel)
	}

	return path
}

// realTool returns the absolute path of a tool the sandbox does not replace, and skips the test when the
// machine has none: a stock Mac and the Linux CI both have curl and openssl.
func realTool(t *testing.T, name string) string {
	t.Helper()

	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not installed: the script under test needs it", name)
	}

	return path
}

// writeClone writes a clone of the repository at dir - the Makefile and dev/lima.yaml, the files these tests
// run - and makes it a git repository of its own, so the Makefile resolves REPO_ROOT from the clone it runs in,
// and returns dir. The maintainer's host clone and the repository's checkout inside the workspace are both such
// clones (ADR 0031, docs/dev-environment.md, The host clone, issue #227): a fixture that puts make in one of
// them stands in for the real layout, without touching the worktree the tests run from.
func writeClone(t *testing.T, dir string) string {
	t.Helper()

	writeFileMode(t, filepath.Join(dir, makefilePath), []byte(readRepoFile(t, makefilePath)), 0o600)
	writeFileMode(t, filepath.Join(dir, "dev", "lima.yaml"), []byte(readRepoFile(t, "dev/lima.yaml")), 0o600)

	init := exec.Command("git", "init", "--quiet", dir)
	init.Env = envList(map[string]string{
		"PATH": "/usr/local/bin:/usr/bin:/bin",
		"HOME": t.TempDir(),
	})

	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v\n%s", dir, err, out)
	}

	return dir
}

// sandboxRootPattern names the directory one sandbox lives in: a fixed pattern of characters WORKSPACE_REPO
// allows. t.TempDir is not the root itself, because it names its directory after the test, and testing keeps
// every character of a test's name but a handful - a comma, a space, a tilde and a percent all stay in it. The
// whole path of WORKSPACE_REPO is checked against the Makefile's allow list, so a test name would otherwise put
// a refused character in the path of the value it pins, and a refusal could fire because of the directory the
// test runs in rather than the value under test (issue #227).
const sandboxRootPattern = "shift2eu-devenv-sandbox-"

// newSandboxRoot creates the directory one sandbox lives in and removes it with the test, as t.TempDir does.
// Whatever the test is called, its path holds only the characters a WORKSPACE_REPO may: letters, digits and
// . _ - / + @ # = (the Makefile's WORKSPACE_REPO_CHARS). A path holding any other character fails the test here,
// where the reason is plain, instead of letting a sandbox test pass for the wrong reason (issue #227).
func newSandboxRoot(t *testing.T) string {
	t.Helper()

	// Not t.TempDir: it would name the directory after the test. The machine's temporary directory, with a
	// pattern of this helper's own, and the cleanup t.TempDir would register.
	root, err := os.MkdirTemp("", sandboxRootPattern) //nolint:usetesting // t.TempDir names its directory after the test, which puts a character WORKSPACE_REPO refuses in the sandbox's path (issue #227)
	if err != nil {
		t.Fatalf("create the sandbox root: %v", err)
	}

	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove the sandbox root %s: %v", root, err)
		}
	})

	if refused := workspaceRepoRefusedChar(root); refused != "" {
		t.Fatalf("the sandbox root %q holds %q, which a WORKSPACE_REPO may not: every path of the sandbox, WORKSPACE_REPO and the workspace included, must hold only letters, digits and . _ - / + @ # =, or a refusal a test pins can fire because of the directory the test runs in rather than the value under test (issue #227)",
			root, refused)
	}

	return root
}

// workspaceRepoRefusedChar returns a character of path that the Makefile's WORKSPACE_REPO_CHARS does not allow,
// as a one-character string, or "" when path holds only allowed characters.
func workspaceRepoRefusedChar(path string) string {
	for _, r := range path {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("._-/+@#=", r):
			continue
		default:
			return string(r)
		}
	}

	return ""
}

// TestNewSandboxRootHoldsOnlyAllowedCharacters pins that the directory a sandbox lives in holds nothing a
// WORKSPACE_REPO may not, whatever the test is called. testing names a test's t.TempDir after the test, and it
// keeps a comma, a tilde and a percent of the name, so a sandbox rooted there would put a refused character in
// the path of WORKSPACE_REPO - the whole of which the Makefile checks against its allow list - and a refusal a
// test pins could fire because of the directory the test runs in rather than the value under test (issue #227).
func TestNewSandboxRootHoldsOnlyAllowedCharacters(t *testing.T) {
	t.Parallel()

	names := []string{
		"a comma, a tilde ~ and a percent %",
		"only allowed characters",
	}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := newSandboxRoot(t)

			if refused := workspaceRepoRefusedChar(root); refused != "" {
				t.Errorf("the sandbox root %q holds %q: the path of WORKSPACE_REPO, which lies inside it, must hold only letters, digits and . _ - / + @ # =, or a refusal a test pins can fire because of the directory the test runs in rather than the value under test (issue #227)",
					root, refused)
			}
		})
	}
}

// sandbox is one throwaway environment for a run of a host script.
type sandbox struct {
	root     string // the directory holding everything, from newSandboxRoot()
	hostHome string // HOME of the process that runs the host script
	vmHome   string // HOME of the fake VM user; the token and identity files must land here
	binDir   string // first on PATH: the fake limactl and the recording curl and openssl
	argvLog  string // one tool=<name> line and one arg=<arg> line per shimmed call
	// sshRecord is the directory the fake ssh records its standard input in, and empty when no fake ssh is in
	// use. Like vmHome it stands for the VM, so a leak scan skips it: the token has to reach the VM's standard
	// input (issue #227 part 2).
	sshRecord string
}

// newSandbox builds a sandbox with the fake limactl and the recording curl and openssl, and removes it with
// the test.
func newSandbox(t *testing.T) *sandbox {
	t.Helper()

	root := newSandboxRoot(t)
	sb := &sandbox{
		root:     root,
		hostHome: filepath.Join(root, "host-home"),
		vmHome:   filepath.Join(root, "vm-home"),
		binDir:   filepath.Join(root, "bin"),
		argvLog:  filepath.Join(root, "argv.log"),
	}

	// The workspace the VM mounts, and the repository checkout inside it that WORKSPACE_REPO names: the
	// maintainer's host clone is a clone outside it (ADR 0031, docs/dev-environment.md, The host clone), and a
	// host target refuses a run from anywhere in it (issue #227).
	for _, dir := range []string{sb.hostHome, sb.vmHome, sb.binDir, filepath.Join(root, "tmp"), sb.workspaceRepo()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}

	sb.writeFakeLimactl(t)
	sb.writeVMTools(t)
	sb.writeTripwireGH(t)
	sb.writeFakeDirectoryTools(t)
	for _, tool := range []string{"curl", "openssl"} {
		sb.writeRecordingShim(t, tool)
	}

	return sb
}

// workspaceRoot is the directory the VM mounts, the parent of the repository checkout inside it.
func (sb *sandbox) workspaceRoot() string {
	return filepath.Join(sb.root, "ws")
}

// workspaceRepo is the repository checkout inside the sandbox's workspace: what WORKSPACE_REPO names on the
// maintainer's host, set by the host clone's direnv .envrc (ADR 0031, issue #227).
func (sb *sandbox) workspaceRepo() string {
	return filepath.Join(sb.workspaceRoot(), "shift2eu")
}

// baseEnv is the environment one run of a script gets: only the variables the scripts may read, never the
// test process's own, so no real credential of the machine can reach the script (CLAUDE.md rule 3).
func (sb *sandbox) baseEnv() map[string]string {
	return map[string]string{
		"PATH":                   sb.binDir + ":/usr/local/bin:/usr/bin:/bin",
		"HOME":                   sb.hostHome,
		"WORKSPACE_REPO":         sb.workspaceRepo(),
		"TMPDIR":                 filepath.Join(sb.root, "tmp"),
		"SHIFT2EU_TEST_ARGV_LOG": sb.argvLog,
		"SHIFT2EU_TEST_VM_HOME":  sb.vmHome,
		// The fake VM's own tools, which the fake limactl puts first on the VM's PATH: named here, not derived
		// from the VM home in the fake, so the two cannot drift apart.
		"SHIFT2EU_TEST_VM_BIN": sb.vmToolsPath(),
		// The only tree a host-side install or uninstall recipe's root commands may touch: the log-only sudo
		// copies, removes and loads files inside it and refuses every path outside it (issue #229).
		"SHIFT2EU_TEST_SUDO_ROOT": sb.root,
		// The state dir of the refresh's pid, log and lock files, outside the workspace and never the
		// test machine's own (PRD #161 milestone 1 review, item 7).
		"XDG_STATE_HOME": filepath.Join(sb.root, "state"),
		"LIMA_INSTANCE":  "shift2eu",
		"LIMACTL":        filepath.Join(sb.binDir, "limactl"),
		// The telemetry switch make deck-restart runs, named through the Makefile's variable: a path inside the
		// sandbox, and a file no test writes unless it means to, so no deck-restart test runs the switch the
		// machine the tests run on has installed (issue #766).
		telemetrySwitchMakeVar: sb.telemetrySwitchPath(),
	}
}

// telemetrySwitchMakeVar is the Makefile variable that names the telemetry switch make deck-restart runs: the
// installed, root-owned copy of dev/telemetry-switch.sh in the VM by default, and a path inside the sandbox in
// these tests (PRD #646 decision 4, issue #766). It carries the deck's prefix because make reads a variable of that
// name from the environment too, and a bare TELEMETRY_SWITCH would be a name any other tool on the machine may set
// for itself: the prefix is what keeps a deck-restart run from executing another program's switch (issue #766's
// review).
const telemetrySwitchMakeVar = "DECK_TELEMETRY_SWITCH"

// telemetrySwitchSandboxPath is the telemetry switch a sandbox hands make, under the sandbox's root: one layout for
// every sandbox of this package, the tests' own environment (baseEnv) and makeEnv's, so the two cannot drift apart
// (issue #766's review). It is never the installed copy, /usr/local/lib/shift2eu/telemetry/telemetry-switch.sh, which
// the machine the tests run on may hold. The recipe runs the switch only while that path is executable, so this
// path alone already keeps a deck-restart test from running the installed copy, whose systemctl calls a test that
// pins the reload and the restart alone used to record (issue #766); writeFakeTelemetrySwitch puts a switch there for
// a test that pins the switch branch itself.
func telemetrySwitchSandboxPath(root string) string {
	return filepath.Join(root, "telemetry-switch.sh")
}

// telemetrySwitchPath is the path baseEnv hands make as the telemetry switch (telemetrySwitchSandboxPath).
func (sb *sandbox) telemetrySwitchPath() string {
	return telemetrySwitchSandboxPath(sb.root)
}

// writeFakeTelemetrySwitch writes an executable switch at telemetrySwitchPath, the path baseEnv names in
// telemetrySwitchMakeVar, and returns it: it records that it ran and with which arguments, and changes nothing else,
// so a test pins that make deck-restart ran the switch its variable names without running a telemetry switch at all.
func (sb *sandbox) writeFakeTelemetrySwitch(t *testing.T) string {
	t.Helper()

	path := sb.telemetrySwitchPath()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}

	writeFileMode(t, path, []byte(fakeTelemetrySwitch), 0o700)

	return path
}

// vmPath is a path inside the fake VM user's home, such as agentsTokenFile.
func (sb *sandbox) vmPath(rel string) string {
	return filepath.Join(sb.vmHome, filepath.FromSlash(rel))
}

// stateDir is where the refresh keeps its pid, log and lock files: ${XDG_STATE_HOME}/shift2eu.
func (sb *sandbox) stateDir() string {
	return filepath.Join(sb.root, "state", "shift2eu")
}

// argvLogText is what the recording shims and the fake limactl have logged so far.
func (sb *sandbox) argvLogText(t *testing.T) string {
	t.Helper()

	body, err := os.ReadFile(sb.argvLog)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ""
		}

		t.Fatalf("read %s: %v", sb.argvLog, err)
	}

	return string(body)
}

// runStream runs `sh -s` with stream on its standard input, under env alone and from the sandbox's host home:
// the way limactl runs the script make vm-gh-wrapper pipes into it.
func (sb *sandbox) runStream(t *testing.T, env map[string]string, stream string) (string, string, error) {
	t.Helper()

	cmd := exec.Command("sh", "-s")
	cmd.Env = envList(env)
	cmd.Dir = sb.hostHome
	cmd.Stdin = strings.NewReader(stream)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	return stdout.String(), stderr.String(), err
}

// run runs a script of dev/ through sh with args and stdin, under env alone, from the sandbox's host home
// (so a script that writes to its working directory writes inside the sandbox, never in the repository).
func (sb *sandbox) run(t *testing.T, script string, args []string, env map[string]string, stdin string) (string, string, error) {
	t.Helper()

	cmd := exec.Command("sh", append([]string{script}, args...)...)
	cmd.Env = envList(env)
	cmd.Dir = sb.hostHome
	cmd.Stdin = strings.NewReader(stdin)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	return stdout.String(), stderr.String(), err
}

// envList renders an environment for os/exec, sorted so two runs see the same order.
func envList(env map[string]string) []string {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}

	slices.Sort(names)

	list := make([]string, 0, len(names))
	for _, name := range names {
		list = append(list, name+"="+env[name])
	}

	return list
}

// probeNamesVar names the extra variables the fake limactl's probe records (limactlEnvProbe): a space-separated
// list of variable names, whose values the fake never reads. A name the Makefile only knows at run time - the
// credentials VM_ENV's default lists, which a test derives from the Makefile's own text - is one the probe's fixed
// list cannot hold, and a test that watched such a name without the probe recording it would check nothing
// (PRD #730 M1, AC4).
const probeNamesVar = "SHIFT2EU_TEST_PROBE_NAMES"

// limactlEnvProbe is the part of a fake limactl that records which of the credentials these tests work with
// are set in its own environment, for a test that pins what a process on the Mac does not need: the App's key,
// its path and its IDs, and the two credentials vm-env copies into the VM. It records the Names only, never a
// value: ${NAME+NAME} expands to the name when NAME is set and to nothing when it is not, so no value of the
// environment ever reaches the log (CLAUDE.md rule 3). envNamesSet reads what it records.
//
// A variable whose name starts with OP_ is recorded too (PRD #730 M1, AC3): the 1Password CLI's credentials are
// OP_-prefixed, and a test needs names no list can hold in advance (OP_TEST_UNLISTED_1, OP_X), so this probe
// reads the names out of its own environment at run time, as the Makefile's filter does: awk's ENVIRON holds the
// names, and each is written alone, so no value reaches a file (CLAUDE.md rule 3). Reading the names from ENVIRON
// rather than from the `/usr/bin/env` command's output is what keeps a value that spans lines from printing as a
// second name. The two controls OPX_KEEP and MY_OP_KEEP are read the same way beside them: a name that begins with
// OP and a letter that is no underscore is no OP_ variable, so a filter that dropped it would be no prefix filter
// at all (AC3).
//
// Every name probeNamesVar lists is recorded the same way, and only a listed name that is set: a test that derives
// a name at run time, such as a credential the Makefile's default VM_ENV lists, can make the probe record it
// without a fixed list here to keep in step, and the list variable itself names no credential, so it is no name to
// record.
const limactlEnvProbe = `for name in \
  "${SHIFT2EU_AGENTS_APP_ID+SHIFT2EU_AGENTS_APP_ID}" \
  "${SHIFT2EU_AGENTS_APP_INSTALLATION_ID+SHIFT2EU_AGENTS_APP_INSTALLATION_ID}" \
  "${SHIFT2EU_AGENTS_APP_KEY_FILE+SHIFT2EU_AGENTS_APP_KEY_FILE}" \
  "${CLAUDE_CODE_OAUTH_TOKEN+CLAUDE_CODE_OAUTH_TOKEN}" \
  "${DEEPSEEK_API_KEY+DEEPSEEK_API_KEY}"; do
  if [ -n "${name}" ]; then printf 'envset=%s\n' "${name}"; fi
done >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
awk -v listed="${SHIFT2EU_TEST_PROBE_NAMES:-}" 'BEGIN {
  for (name in ENVIRON) {
    if (name ~ /^OP_/ || name == "OPX_KEEP" || name == "MY_OP_KEEP") { printf "envset=%s\n", name }
  }
  # Every name a test lists in probeNamesVar, and only one that is set: the list holds a name of a variable, never
  # a value, and the list variable itself names no credential, so it is no name to record.
  n = split(listed, names, " ")
  for (i = 1; i <= n; i++) {
    if (names[i] != "" && names[i] != "SHIFT2EU_TEST_PROBE_NAMES" && (names[i] in ENVIRON)) { printf "envset=%s\n", names[i] }
  }
}' >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
`

// envNamesSet returns the names the fake limactl recorded as set in its own environment, sorted and without
// duplicates: the fakes of this package record a credential's name, never its value (limactlEnvProbe).
func envNamesSet(t *testing.T, log string) []string {
	t.Helper()

	seen := map[string]bool{}

	var names []string

	for _, line := range strings.Split(log, "\n") {
		if !strings.HasPrefix(line, "envset=") {
			continue
		}

		name := strings.TrimPrefix(line, "envset=")
		if seen[name] {
			continue
		}

		seen[name] = true

		names = append(names, name)
	}

	slices.Sort(names)

	return names
}

// TestLimactlEnvProbeRecordsTheNamesItIsGiven pins the probe's side of what TestMakeUpAndEnvKeepTheCredentialsOutOfLima
// relies on: a test lists the names it watches in probeNamesVar, and the probe records each listed name that is set
// in its own environment - here FOO_KEY, a name no fixed list of the probe holds - and only those: never a name no
// test listed, never the list variable itself, and no value of any of them (PRD #730 M1, AC4).
func TestLimactlEnvProbeRecordsTheNamesItIsGiven(t *testing.T) {
	t.Parallel()

	// A made-up name the probe's fixed list does not hold, and one it must not record because no test lists it.
	const listed, unlisted = "FOO_KEY", "FOO_UNLISTED_KEY"

	sb := newSandbox(t)

	env := sb.baseEnv()
	env[probeNamesVar] = listed + " " + probeNamesVar
	env[listed] = fakeEnvValue(listed)
	env[unlisted] = fakeEnvValue(unlisted)
	// Capture mode: the fake records its argv and its probe, and runs nothing on this machine.
	env["SHIFT2EU_TEST_LIMA_CAPTURE"] = "1"

	cmd := exec.Command(filepath.Join(sb.binDir, "limactl"), "shell", "--workdir", "/", "shift2eu", "true")
	cmd.Env = envList(env)
	cmd.Dir = sb.hostHome

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("run the fake limactl with %s set to %q and %s set: %v\nstdout: %s\nstderr: %s",
			probeNamesVar, env[probeNamesVar], listed, err, stdout.String(), stderr.String())
	}

	names := envNamesSet(t, sb.argvLogText(t))

	if !slices.Contains(names, listed) {
		t.Errorf("the fake limactl recorded no %s although %s lists it and its own environment sets it: a test that watches a name the Makefile only knows at run time would then check nothing about it, so a credential added to VM_ENV's default and left out of VM_START_ENV would pass silently (PRD #730 M1, AC4). It recorded: %v",
			listed, probeNamesVar, names)
	}

	for _, name := range []string{unlisted, probeNamesVar} {
		if slices.Contains(names, name) {
			t.Errorf("the fake limactl recorded %s, which it must not: it records only a name %s lists, and the list variable itself names no credential (PRD #730 M1, AC4). It recorded: %v",
				name, probeNamesVar, names)
		}
	}

	assertNoSecrets(t, "the fake limactl's argv log", sb.argvLogText(t), []secret{
		{kind: "value of " + listed, value: env[listed]},
		{kind: "value of " + unlisted, value: env[unlisted]},
	})
}

// fakeLimactl is dev/limactl for the tests: it records its argv and then runs the sh -c command the host
// script asks the VM to run, on this machine, with HOME set to the fake VM user's home. Its stdin is passed
// through, so a host script that hands the token over standard input works unchanged, and one that puts it
// on the limactl command line is caught by the argv log. It also records which credentials are set in its own
// environment (limactlEnvProbe), so a test can pin what a process on the Mac is not given.
const fakeLimactl = `#!/bin/sh
# Stands in for limactl in the devenv tests: records its argv and runs the command after the instance name.
{
  printf 'tool=limactl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
` + limactlEnvProbe + `if [ -n "${SHIFT2EU_TEST_LIMA_CAPTURE:-}" ]; then
  # Capture mode: a test that only wants what a recipe sends over standard input (make deck, make
  # vm-gh-wrapper) records it and runs nothing on this machine. What it answers is what the VM would
  # answer: the vm-gh-wrapper stream ends with the call to the function that prints the done line, so a
  # whole stream gets that line back. SHIFT2EU_TEST_LIMA_SILENT stands for a connection that dropped after
  # the stream arrived: sh -s exits 0 and says nothing. SHIFT2EU_TEST_LIMA_ESCAPE_STREAM (stdout or stderr) makes
  # the VM print a terminal escape sequence there, as code in the VM can (issue #227 part 2, the security audit's
  # second pass): stdout reaches make's output through the recipe, stderr reaches it beside the recipe.
  # SHIFT2EU_TEST_LIMA_CONTROL_STREAM (stdout or stderr) makes it print a C1 control there instead, as the raw
  # byte 0x9B and as its UTF-8 form C2 9B, with a tab beside it (issue #227 part 2, the security audit's third
  # pass): a terminal reads the byte as the start of a control sequence.
  # SHIFT2EU_TEST_LIMA_FAIL makes the VM print that line on stderr and exit with SHIFT2EU_TEST_LIMA_STATUS (1 when
  # unset) instead of answering, the way a script in the VM reports a step it could not do (issue #227 part 2, the
  # closing review): the recipe captures the VM's two streams together, and what it echoes must not read as a
  # success.
  stdin_copy="$(mktemp "${TMPDIR:-/tmp}/lima-stdin.XXXXXX")" || exit 1
  cat > "${stdin_copy}" || exit 1
  cat "${stdin_copy}" >> "${SHIFT2EU_TEST_LIMA_CAPTURE}" || exit 1
  printf '\n--- end of call ---\n' >> "${SHIFT2EU_TEST_LIMA_CAPTURE}"
  case "${SHIFT2EU_TEST_LIMA_ESCAPE_STREAM:-}" in
  stdout) printf '\033[2J\n' ;;
  stderr) printf '\033[2J\n' >&2 ;;
  '') ;;
  *)
    echo "fake limactl: unknown SHIFT2EU_TEST_LIMA_ESCAPE_STREAM: ${SHIFT2EU_TEST_LIMA_ESCAPE_STREAM}" >&2
    exit 64
    ;;
  esac
  case "${SHIFT2EU_TEST_LIMA_CONTROL_STREAM:-}" in
  stdout) printf 'vm: before\tafter\233mid\302\233end\n' ;;
  stderr) printf 'vm: before\tafter\233mid\302\233end\n' >&2 ;;
  '') ;;
  *)
    echo "fake limactl: unknown SHIFT2EU_TEST_LIMA_CONTROL_STREAM: ${SHIFT2EU_TEST_LIMA_CONTROL_STREAM}" >&2
    exit 64
    ;;
  esac
  if [ -n "${SHIFT2EU_TEST_LIMA_FAIL:-}" ]; then
    printf '%s\n' "${SHIFT2EU_TEST_LIMA_FAIL}" >&2
    rm -f "${stdin_copy}"
    exit "${SHIFT2EU_TEST_LIMA_STATUS:-1}"
  fi
  if [ -z "${SHIFT2EU_TEST_LIMA_SILENT:-}" ] && [ "$(tail -n 1 "${stdin_copy}")" = vm_gh_wrapper ]; then
    printf 'vm-gh-wrapper: done\n'
  fi
  rm -f "${stdin_copy}"
  exit 0
fi
HOME="${SHIFT2EU_TEST_VM_HOME:?set SHIFT2EU_TEST_VM_HOME}"
export HOME
at=0
found=0
for a in "$@"; do
  at=$((at + 1))
  case "$a" in
  # systemctl, because make deck-restart hands the VM the command itself, not a sh -c around it.
  sh | bash | dash | systemctl) found=1; break ;;
  esac
done
if [ "${found}" -ne 1 ]; then
  echo 'fake limactl: the argv holds no sh, bash, dash or systemctl to run' >&2
  exit 64
fi
shift $((at - 1))
# The VM's own tools, ahead of the machine's: the sandbox's vm-bin, which baseEnv names (vmToolsPath).
PATH="${SHIFT2EU_TEST_VM_BIN:?set SHIFT2EU_TEST_VM_BIN}:${PATH}"
export PATH
exec "$@"
`

// recordingShim is the recording stand-in for one tool: it logs its argv and then runs the real tool from
// the same stdin and environment.
const recordingShim = `#!/bin/sh
# Records the argv of the real %[1]s it runs, so a test can prove no secret reaches a command line.
{
  printf 'tool=%[1]s\n'
  for a in "$@"; do printf 'arg=%%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
exec %[2]s "$@"
`

func (sb *sandbox) writeFakeLimactl(t *testing.T) {
	t.Helper()

	path := filepath.Join(sb.binDir, "limactl")

	writeFileMode(t, path, []byte(fakeLimactl), 0o700)
}

// gnuLnT stands in for GNU ln's -T in the fake VM on a machine without GNU coreutils (macOS's BSD ln has no -T):
// the VM is Linux, and the mint's VM step hard-links its git config lock with `ln -T <tmp> <lock>`, which fails
// on any entry already at <lock> and never links into a directory there. The shim refuses any entry there and
// links otherwise, so the step behaves as in the VM; it is no atomic link(2) on an existing entry, which only
// the plant test pins, and that test runs on Linux only (agentsapptokenlock_test.go). Every other ln call goes
// to the machine's ln unchanged (issue #314).
const gnuLnT = `#!/bin/sh
if [ "$#" -eq 3 ] && [ "$1" = -T ]; then
  if [ -e "$3" ] || [ -L "$3" ]; then
    echo "ln: failed to create hard link '$3': File exists" >&2
    exit 1
  fi
  exec /bin/ln -- "$2" "$3"
fi
exec /bin/ln "$@"
`

// vmToolsPath is the directory of the fake VM's own tools, first on the PATH the fake limactl and vmWriteInVM
// run the VM's steps with: the sandbox's vm-bin, beside the VM home. It holds gnuLnT as ln where the machine's
// ln is not GNU's (runtime.GOOS other than linux), and nothing on Linux, where the machine's ln is the VM's.
func (sb *sandbox) vmToolsPath() string {
	return filepath.Join(sb.root, "vm-bin")
}

// writeVMTools fills vmToolsPath.
func (sb *sandbox) writeVMTools(t *testing.T) {
	t.Helper()

	if err := os.MkdirAll(sb.vmToolsPath(), 0o700); err != nil {
		t.Fatalf("create %s: %v", sb.vmToolsPath(), err)
	}

	if runtime.GOOS != "linux" {
		writeFileMode(t, filepath.Join(sb.vmToolsPath(), "ln"), []byte(gnuLnT), 0o700)
	}
}

// ghTrapScript is what the gh on PATH is in a sandbox: a wrapper that runs gh from PATH instead of the
// one SHIFT2EU_REAL_GH names fails the test, and never runs whatever gh the machine has installed.
const ghTrapScript = `#!/bin/sh
echo 'the wrapper ran the gh on PATH, not the one SHIFT2EU_REAL_GH names' >&2
exit 97
`

func (sb *sandbox) writeTripwireGH(t *testing.T) {
	t.Helper()

	path := filepath.Join(sb.binDir, "gh")

	writeFileMode(t, path, []byte(ghTrapScript), 0o700)
}

// blockedCurlShim logs its argv and then fails the way curl reports a connection it never made, so a test
// can prove a URL was accepted while it proves nothing reached that URL: no test calls the real GitHub API
// (PRD #161 milestone 1's security rules).
const blockedCurlShim = `#!/bin/sh
{
  printf 'tool=curl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
echo 'curl: (7) Failed to connect: blocked by the devenv tests' >&2
exit 7
`

// blockCurl makes curl unable to reach anything, so a test can pin that a URL was accepted without ever
// sending a request to it.
func (sb *sandbox) blockCurl(t *testing.T) {
	t.Helper()

	path := filepath.Join(sb.binDir, "curl")

	writeFileMode(t, path, []byte(blockedCurlShim), 0o700)
}

// fakeSSH stands in for the account's ssh in the tests of SSH mode (issue #227 part 2): it records its argv in
// the sandbox log, records its standard input in a numbered file of SHIFT2EU_TEST_SSH_RECORD, writes
// SHIFT2EU_TEST_SSH_STDERR to stderr when it is set, and exits with the status its status file holds (0 when the
// file is missing, so a test can let the VM "come back" in the middle of a run). No test needs a key, a VM or the
// network.
const fakeSSH = `#!/bin/sh
{
  printf 'tool=ssh\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
record="${SHIFT2EU_TEST_SSH_RECORD:?set SHIFT2EU_TEST_SSH_RECORD}"
mkdir -p "${record}" || exit 1
n=0
while [ -e "${record}/stdin-${n}" ]; do n=$((n + 1)); done
cat > "${record}/stdin-${n}" || exit 1
[ -z "${SHIFT2EU_TEST_SSH_STDERR:-}" ] || printf '%s\n' "${SHIFT2EU_TEST_SSH_STDERR}" >&2
status="$(cat "${SHIFT2EU_TEST_SSH_STATUS_FILE:?set SHIFT2EU_TEST_SSH_STATUS_FILE}" 2>/dev/null || printf '0')"
case "${status}" in
'' | *[!0-9]*) status=0 ;;
esac
exit "${status}"
`

// sshOnPathTrap is the ssh a test leaves first on PATH while SHIFT2EU_AGENTS_SSH names the recording fake: a run
// that calls it is recorded as the wrong binary's call and fails, so a test proves the script runs the binary the
// hook names, never the one PATH offers (issue #227 part 2).
const sshOnPathTrap = `#!/bin/sh
{
  printf 'tool=ssh\n'
  printf 'arg=the-ssh-on-PATH\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
echo 'the script ran the ssh on PATH, not the one SHIFT2EU_AGENTS_SSH names' >&2
exit 97
`

// useFakeSSH puts the recording ssh where SHIFT2EU_AGENTS_SSH points, a tripwire first on PATH where a plain ssh
// would be found, and a status file that starts at 0. It returns the recorder, so a test can read the argv of
// every write and its standard input, and let the VM come back by setting the status (issue #227 part 2).
func (sb *sandbox) useFakeSSH(t *testing.T, env map[string]string) *sshRecorder {
	t.Helper()

	path := filepath.Join(sb.root, "account", "bin", "ssh")

	writeFileMode(t, path, []byte(fakeSSH), 0o700)
	writeFileMode(t, filepath.Join(sb.binDir, "ssh"), []byte(sshOnPathTrap), 0o700)

	recorder := &sshRecorder{
		sb:         sb,
		dir:        filepath.Join(sb.root, "ssh-calls"),
		statusFile: filepath.Join(sb.root, "ssh-status"),
	}
	sb.sshRecord = recorder.dir

	writeFileMode(t, recorder.statusFile, []byte("0\n"), 0o600)

	env["SHIFT2EU_AGENTS_SSH"] = path
	env["SHIFT2EU_TEST_SSH_RECORD"] = recorder.dir
	env["SHIFT2EU_TEST_SSH_STATUS_FILE"] = recorder.statusFile

	return recorder
}

// fakeSudo stands in for sudo in the devenv tests: it records its argv and then runs the command as the user
// who runs the tests, which is all the paths the tests point the VM's script at (SHIFT2EU_VM_BIN_GH and
// SHIFT2EU_VM_LIBEXEC_GH) need. It applies install the way root would - ownership options only root can use are
// dropped, the rest reach a copy and a chmod - and chown is a no-op, as ownership is not what a test pins.
const fakeSudo = `#!/bin/sh
{
  printf 'tool=sudo\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
while [ "$#" -gt 0 ]; do
  case "$1" in
  -n | -E | -H | -S | -k | --) shift ;;
  -u | -g | -p | -C | -T) shift 2 ;;
  *) break ;;
  esac
done
command="${1:-}"
[ -n "${command}" ] || {
  echo 'fake sudo: nothing to run' >&2
  exit 64
}
shift
case "${command}" in
chown)
  # Only root changes ownership; a test pins the paths and the content.
  exit 0
  ;;
mv | cp | rm | mkdir | ln | chmod | touch | tee)
  exec "${command}" "$@"
  ;;
install) ;;
*)
  echo "fake sudo: the tests stand in for install, mv, cp, rm, mkdir, ln, chmod, touch, tee and chown, not ${command}" >&2
  exit 64
  ;;
esac
directories=0
mode=0755
one=""
two=""
three=""
while [ "$#" -gt 0 ]; do
  case "$1" in
  -o | -g | -u) shift 2 ;;
  -m) mode="$2"; shift 2 ;;
  -d) directories=1; shift ;;
  -D | -b | -B | -p | -S | -Z | -v) shift ;;
  --) shift ;;
  -*) shift ;;
  *)
    if [ -z "${one}" ]; then one="$1"
    elif [ -z "${two}" ]; then two="$1"
    else three="$1"; fi
    shift ;;
  esac
done
if [ "${directories}" -eq 1 ]; then
  for dir in "${one}" "${two}" "${three}"; do
    [ -z "${dir}" ] || mkdir -p "${dir}" || exit 1
  done
  exit 0
fi
[ -n "${one}" ] && [ -n "${two}" ] || {
  echo 'fake sudo: install needs a source and a destination' >&2
  exit 64
}
mkdir -p "$(dirname "${two}")" || exit 1
if [ "${one}" = /dev/stdin ]; then
  cat >"${two}" || exit 1
else
  cp "${one}" "${two}" || exit 1
fi
chmod "${mode}" "${two}"
`

// useFakeSudo puts the fake sudo first on PATH, so a VM-side script that installs root-owned files installs
// them in the test's temporary root instead of on the machine the tests run on.
func (sb *sandbox) useFakeSudo(t *testing.T) {
	t.Helper()

	path := filepath.Join(sb.binDir, "sudo")

	writeFileMode(t, path, []byte(fakeSudo), 0o700)
}

// fakeDSCl stands in for dscl, which the Makefile reads the agents account's kind with before any sudo call
// (issue #227 part 2, the security audit's second pass): it records its argv and answers a `-read` with the
// account's UniqueID. SHIFT2EU_TEST_DS_UNIQUEID is what it prints (401, the hidden role account of
// docs/dev-environment.md, when the variable is unset; an empty value prints an empty UniqueID), and
// SHIFT2EU_TEST_DS_STATUS exits non-zero instead, the way dscl answers an account that is not there. No test may
// reach the machine's own directory services or create a real account.
const fakeDSCl = `#!/bin/sh
{
  printf 'tool=dscl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
if [ "${SHIFT2EU_TEST_DS_STATUS:-0}" -ne 0 ]; then
  echo 'DS Error: -14136 (eDSRecordNotFound)' >&2
  exit "${SHIFT2EU_TEST_DS_STATUS}"
fi
case "${2:-}" in
-read) ;;
*)
  echo "fake dscl: the tests answer a -read only, not $*" >&2
  exit 64
  ;;
esac
printf 'UniqueID: %s\n' "${SHIFT2EU_TEST_DS_UNIQUEID-401}"
`

// fakeDSEditGroup stands in for dseditgroup, which the Makefile reads whether the agents account is an admin
// with (issue #227 part 2, the security audit's second pass): it records its argv and answers -m <account> the
// way dseditgroup answers checkmember - yes, exit 0, when SHIFT2EU_TEST_DS_ADMIN is 1, and dseditgroup's no,
// exit 67, for the role account that is no admin. SHIFT2EU_TEST_DS_ADMIN=error exits 64 and answers nothing, and
// SHIFT2EU_TEST_DS_ADMIN=missing exits 127 and answers nothing the way a shell reports a tool that is not there
// (issue #227 part 2, the review and the audit of the account check): an admin check that cannot answer must not
// read as "not an admin". SHIFT2EU_TEST_DS_ADMIN_ANSWER says exactly what it answers instead, with
// SHIFT2EU_TEST_DS_ADMIN_STATUS as its exit status (67 when unset), so a test can pin that only an answer that
// begins "no " passes (issue #227 part 2, the closing review).
const fakeDSEditGroup = `#!/bin/sh
{
  printf 'tool=dseditgroup\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
account=""
group=""
while [ "$#" -gt 0 ]; do
  case "$1" in
  -m)
    account="${2:-}"
    shift
    [ "$#" -gt 0 ] && shift
    ;;
  -o)
    shift
    [ "$#" -gt 0 ] && shift
    ;;
  *)
    group="$1"
    shift
    ;;
  esac
done
[ -n "${account}" ] || {
  echo 'fake dseditgroup: the tests answer -m <account> only' >&2
  exit 64
}
[ -n "${group}" ] || group=admin
if [ "${SHIFT2EU_TEST_DS_ADMIN:-0}" = 1 ]; then
  printf 'yes %s is a member of %s\n' "${account}" "${group}"
  exit 0
fi
case "${SHIFT2EU_TEST_DS_ADMIN:-0}" in
error) exit 64 ;;
missing) exit 127 ;;
esac
if [ -n "${SHIFT2EU_TEST_DS_ADMIN_ANSWER+set}" ]; then
  printf '%s\n' "${SHIFT2EU_TEST_DS_ADMIN_ANSWER}"
  exit "${SHIFT2EU_TEST_DS_ADMIN_STATUS:-67}"
fi
printf 'no %s is NOT a member of %s\n' "${account}" "${group}"
# dseditgroup exits 67 for a user that is not a member of the group.
exit 67
`

// writeFakeDirectoryTools puts the stand-ins for dscl and dseditgroup first on PATH, so a test of the account
// check reads an invented account's kind and never the directory services of the machine the tests run on. The
// defaults are the hidden role account of docs/dev-environment.md: UniqueID 401, and no admin membership.
func (sb *sandbox) writeFakeDirectoryTools(t *testing.T) {
	t.Helper()

	writeFileMode(t, filepath.Join(sb.binDir, "dscl"), []byte(fakeDSCl), 0o700)
	writeFileMode(t, filepath.Join(sb.binDir, "dseditgroup"), []byte(fakeDSEditGroup), 0o700)
}

// assertNoEscape fails unless what make printed holds no terminal escape byte: the scripts that run in the VM
// are code the agents can write, so a line they print may carry an escape sequence that drives the maintainer's
// terminal, and make must strip it before it echoes the VM's output (issue #227 part 2, the security audit's
// second pass). What is left of the VM's line may be printed: only the ESC byte is pinned.
func assertNoEscape(t *testing.T, run, stdout, stderr string) {
	t.Helper()

	for _, stream := range []struct{ name, text string }{{"stdout", stdout}, {"stderr", stderr}} {
		if strings.ContainsRune(stream.text, '\x1b') {
			t.Errorf("%s echoed a terminal escape byte that came from the VM, so code in the VM can drive the maintainer's terminal: strip the ESC before printing the VM's output (issue #227 part 2, the security audit's second pass)\n%s:\n%q",
				run, stream.name, stream.text)
		}
	}
}

// vmControlLine is the line the fake VM prints when a test asks for a C1 control: a tab, the C1 control U+009B as
// the raw byte 0x9B and again as its UTF-8 form C2 9B, and printable text around them, which must survive. A
// terminal reads 0x9B as CSI, the start of a control sequence, so only printable ASCII may reach make's output
// (issue #227 part 2, the security audit's third pass). The fakes of the VM print the same line.
const vmControlLine = "vm: before\tafter\233mid\302\233end"

// assertNoC1Control fails unless neither stream holds a C1 control byte: the scripts that run in the VM are code
// the agents can write, so a line they print may carry 0x9B - CSI, which a terminal takes as the start of a control
// sequence - and a control byte is no printable ASCII. Both forms are pinned, the raw byte and its UTF-8 encoding
// C2 9B, since deleting one leaves the other (issue #227 part 2, the security audit's third pass).
func assertNoC1Control(t *testing.T, run, stdout, stderr string) {
	t.Helper()

	for _, stream := range []struct{ name, text string }{{"stdout", stdout}, {"stderr", stderr}} {
		for _, form := range []struct{ name, bytes string }{
			{"the raw C1 byte 0x9B", "\x9b"},
			{"the UTF-8 form C2 9B", "\xc2\x9b"},
		} {
			if strings.Contains(stream.text, form.bytes) {
				t.Errorf("%s let %s from the VM reach %s, so code in the VM can drive the maintainer's terminal: only printable ASCII may be printed of what the VM wrote, so strip every control character, the C1 controls among them, before echoing it (issue #227 part 2, the security audit's third pass)\n%s:\n%q",
					run, form.name, stream.name, stream.name, stream.text)
			}
		}
	}
}

// assertTabAndNewlineSurvive fails unless the run's output still holds a tab and a line break of the VM's line: only
// control characters are stripped, so the line the VM wrote stays readable (issue #227 part 2, the security audit's
// third pass). It reads both streams together, since a recipe may print the VM's standard error beside its output.
func assertTabAndNewlineSurvive(t *testing.T, run, stdout, stderr string) {
	t.Helper()

	combined := stdout + stderr

	if !strings.Contains(combined, "\t") {
		t.Errorf("%s dropped the tab of the VM's line together with the control bytes: a tab and a line break are the only control characters that may stay (issue #227 part 2, the security audit's third pass)\nstdout: %q\nstderr: %q", run, stdout, stderr)
	}

	if !strings.Contains(combined, "\n") {
		t.Errorf("%s dropped the line breaks of the VM's output together with the control bytes: a tab and a line break are the only control characters that may stay (issue #227 part 2, the security audit's third pass)\nstdout: %q\nstderr: %q", run, stdout, stderr)
	}

	printable, _, _ := strings.Cut(vmControlLine, "\t")

	if !strings.Contains(combined, printable) {
		t.Errorf("%s dropped the printable text %q of the VM's line together with its control bytes: strip only the control characters, so nothing the maintainer needs is lost (issue #227 part 2, the security audit's third pass)\nstdout: %q\nstderr: %q", run, printable, stdout, stderr)
	}
}

// fakeSystemctl stands in for systemctl in the devenv tests: it records its argv and exits 0. A test that pins
// what make deck-restart asks the VM's user manager for must never reach the machine the tests run on, where
// `systemctl --user restart dot-agent-deck.service` would really restart something.
const fakeSystemctl = `#!/bin/sh
{
  printf 'tool=systemctl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
exit 0
`

// useFakeSystemctl puts the recording systemctl first on PATH, so the calls the VM side of make deck-restart
// makes are pinned by their argv and their order in the argv log instead of reaching this machine.
func (sb *sandbox) useFakeSystemctl(t *testing.T) {
	t.Helper()

	path := filepath.Join(sb.binDir, "systemctl")

	writeFileMode(t, path, []byte(fakeSystemctl), 0o700)
}

// fakeTelemetrySwitch is the switch a test puts at telemetrySwitchPath: it records that it ran and its argv and
// exits 0, so a test proves that make deck-restart ran the switch its variable names without a Collector, a unit
// or a key file of the machine the tests run on.
const fakeTelemetrySwitch = `#!/bin/sh
{
  printf 'tool=telemetry-switch\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
exit 0
`

// fakeLaunchctl stands in for launchctl in the devenv tests: it records its argv, answers `print` with
// SHIFT2EU_TEST_LAUNCHCTL_STATUS (0 stands for a loaded job) and every other verb with status 113, which is
// what launchctl returns for a job it does not know, so no test needs a launchd of the machine (issue #229).
// A test that pins what the start target reads of a loaded job's arguments makes `print` also print the block
// in SHIFT2EU_TEST_LAUNCHCTL_PRINT_FILE, the way the real launchctl prints a job.
//
// A test that needs launchd's state to change between two calls names a state file in
// SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE instead: the job is loaded while that file exists, and `bootout` unloads
// it by removing the file, so a `print` after a `bootout` fails, as it does for a job that was just unloaded.
// SHIFT2EU_TEST_LAUNCHCTL_STUCK=1 makes that `bootout` leave the file: the job never unloads.
// `bootstrap` answers SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_STATUS (0 when unset), so a test can make loading the
// new plist fail, and `bootout` answers SHIFT2EU_TEST_LAUNCHCTL_BOOTOUT_STATUS. SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOADS=1
// makes `bootstrap` create the loaded state file before it answers, so a bootstrap can load the job and still exit
// non-zero, as launchd does when it loads a job it then cannot confirm (issue #229, fourth review).
// SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_FILE, with the pid in SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_PID, makes
// `bootstrap` write that file with that pid: a job whose refresh takes the instance's lock as launchd starts it,
// which is what the install finds in the lock right after the bootstrap (issue #229, fifth review).
//
// SHIFT2EU_TEST_LAUNCHCTL_JOBS_DIR names a directory whose jobs launchd has loaded, for the tests that pin what a
// target does about a job other than its own (issue #396): <dir>/system/<label> is a job of the system domain and
// <dir>/gui/<uid>/<label> one of the user's, and each file holds the job's pid on its first line (`-` when launchd
// runs no process for it), the path of the plist it was loaded from on its second, then one program argument per
// line, and optionally one `env KEY=VALUE` line per variable of the job's environment, which `print_job` prints
// as launchd's `environment = { ... }` block, as `launchctl print` does. `launchctl print <domain>` prints the
// services of the domain named, and `launchctl print <domain>/<label>` the job with its `arguments = { ... }`
// block; a label the directory does not hold answers 113. `bootout` also removes the job's file, as the real
// command unloads the job.
//
// A domain whose `launchctl print <domain>` fails without listing anything names itself in
// SHIFT2EU_TEST_LAUNCHCTL_UNLISTABLE_DOMAIN (an exact `system` or `gui/<uid>`), which answers 113 as a domain
// launchd cannot print does, and one whose print succeeds without a `services = { ... }` block names itself in
// SHIFT2EU_TEST_LAUNCHCTL_NO_SERVICES_DOMAIN, so a test can pin what a check says when it cannot list a domain.
const fakeLaunchctl = `#!/bin/sh
{
  printf 'tool=launchctl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
status=113
verb="${1:-}"
jobs="${SHIFT2EU_TEST_LAUNCHCTL_JOBS_DIR:-}"
unlistable="${SHIFT2EU_TEST_LAUNCHCTL_UNLISTABLE_DOMAIN:-}"
no_services="${SHIFT2EU_TEST_LAUNCHCTL_NO_SERVICES_DOMAIN:-}"
# job_dir <domain> prints the fixture's directory of one domain's jobs.
job_dir() {
  [ -n "${jobs}" ] || return 1
  case "$1" in
  system) printf '%s/system' "${jobs}" ;;
  gui/* | user/*) printf '%s/gui/%s' "${jobs}" "${1#*/}" ;;
  *) return 1 ;;
  esac
}
# print_job <file> <domain> <label> prints a loaded job the way launchctl print does: the plist path on the file's
# second line, its program arguments on the lines after it (a line beginning 'env ' is no argument: it names one
# environment variable, KEY=VALUE), and its environment block.
print_job() {
  printf '%s/%s = {\n' "$2" "$3"
  printf '\tactive count = 1\n'
  printf '\tpath = %s\n' "$(sed -n 2p "$1")"
  case "$2" in
  system) printf '\ttype = LaunchDaemon\n' ;;
  *) printf '\ttype = LaunchAgent\n' ;;
  esac
  printf '\tstate = running\n'
  printf '\tprogram = %s\n' "$(sed -n 3p "$1")"
  printf '\targuments = {\n'
  sed -n '3,$p' "$1" | while IFS= read -r argument; do
    case "${argument}" in 'env '*) continue ;; esac
    printf '\t\t%s\n' "${argument}"
  done
  printf '\t}\n'
  # The pattern opens with its own ( so bash 3.2, macOS's /bin/sh, does not end the $( at its ) (issue #314).
  environment="$(sed -n '3,$p' "$1" | while IFS= read -r entry; do
    case "${entry}" in ('env '*) printf '%s\n' "${entry#env }" ;; esac
  done)"
  if [ -n "${environment}" ]; then
    printf '\tenvironment = {\n'
    printf '%s\n' "${environment}" | while IFS= read -r entry; do
      printf '\t\t%s => %s\n' "${entry%%=*}" "${entry#*=}"
    done
    printf '\t}\n'
  fi
  case "$(sed -n 1p "$1")" in
  '' | -) ;;
  *) printf '\tpid = %s\n' "$(sed -n 1p "$1")" ;;
  esac
  printf '}\n'
}
# print_domain <domain> prints a domain's services the way launchctl print prints them.
print_domain() {
  printf '%s = {\n' "$1"
  printf '\ttype = %s\n' "$1"
  printf '\tservices = {\n'
  if dir="$(job_dir "$1")" && [ -d "${dir}" ]; then
    for file in "${dir}"/*; do
      [ -f "${file}" ] || continue
      printf '\t\t%s\t0\t%s\n' "$(sed -n 1p "${file}")" "${file##*/}"
    done
  fi
  printf '\t}\n'
  printf '}\n'
}
case "${verb}" in
print)
  target="${2:-}"
  domain=''
  label=''
  case "${target}" in
  system) domain=system ;;
  system/?*) domain=system label="${target#system/}" ;;
  gui/* | user/*)
    rest="${target#*/}"
    domain="${target%%/*}/${rest%%/*}"
    case "${rest}" in
    */*) label="${rest#*/}" ;;
    esac
    ;;
  esac
  if [ -n "${domain}" ] && [ -z "${label}" ]; then
    if [ -n "${unlistable}" ] && [ "${domain}" = "${unlistable}" ]; then
      exit 113
    fi
    if [ -n "${no_services}" ] && [ "${domain}" = "${no_services}" ]; then
      printf '%s = {\n' "${domain}"
      printf '\ttype = %s\n' "${domain}"
      exit 0
    fi
    print_domain "${domain}"
    exit 0
  fi
  if [ -n "${label}" ] && [ -n "${jobs}" ]; then
    if dir="$(job_dir "${domain}")" && [ -f "${dir}/${label}" ]; then
      print_job "${dir}/${label}" "${domain}" "${label}"
      exit 0
    fi
    exit 113
  fi
  status="${SHIFT2EU_TEST_LAUNCHCTL_STATUS:-0}"
  if [ -n "${SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE:-}" ]; then
    if [ -e "${SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE}" ]; then status=0; else status=113; fi
  fi
  if [ -n "${SHIFT2EU_TEST_LAUNCHCTL_PRINT_FILE:-}" ] && [ "${status}" -eq 0 ]; then
    cat "${SHIFT2EU_TEST_LAUNCHCTL_PRINT_FILE}"
  fi
  ;;
bootout)
  if [ -n "${SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE:-}" ] && [ "${SHIFT2EU_TEST_LAUNCHCTL_STUCK:-0}" != 1 ]; then
    rm -f "${SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE}"
  fi
  target="${2:-}"
  domain=''
  label=''
  case "${target}" in
  system/?*) domain=system label="${target#system/}" ;;
  gui/* | user/*)
    rest="${target#*/}"
    domain="${target%%/*}/${rest%%/*}"
    case "${rest}" in
    */*) label="${rest#*/}" ;;
    esac
    ;;
  esac
  if [ -n "${label}" ] && [ -n "${jobs}" ] && dir="$(job_dir "${domain}")"; then
    rm -f "${dir}/${label}"
  fi
  status="${SHIFT2EU_TEST_LAUNCHCTL_BOOTOUT_STATUS:-0}"
  ;;

bootstrap)
  if [ "${SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOADS:-0}" = 1 ] && [ -n "${SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE:-}" ]; then
    : > "${SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE}"
  fi
  if [ -n "${SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_FILE:-}" ]; then
    mkdir -p "${SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_FILE%/*}" || exit 1
    printf '%s\n' "${SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_PID:?set SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_PID}" > "${SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_FILE}" || exit 1
  fi
  status="${SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_STATUS:-0}"
  ;;
esac
exit "${status}"
`

// useFakeLaunchctl puts the recording launchctl first on PATH and makes `launchctl print` answer status, so a
// test can pretend the instance's LaunchDaemon is loaded without a real launchd and on any machine.
func (sb *sandbox) useFakeLaunchctl(t *testing.T, env map[string]string, status string) {
	t.Helper()

	sb.writeFakeLaunchctl(t)

	env["SHIFT2EU_TEST_LAUNCHCTL_STATUS"] = status
}

// useFakeLaunchctlPrint is useFakeLaunchctl with a job behind the loaded label: `launchctl print` answers
// status and then prints output, which a test builds with launchctlPrintBlock so it has the shape the real
// command prints.
func (sb *sandbox) useFakeLaunchctlPrint(t *testing.T, env map[string]string, status, output string) {
	t.Helper()

	sb.useFakeLaunchctl(t, env, status)

	path := filepath.Join(sb.root, "launchctl-print.txt")
	writeFileMode(t, path, []byte(output), 0o600)

	env["SHIFT2EU_TEST_LAUNCHCTL_PRINT_FILE"] = path
}

// useFakeLaunchctlLoaded makes launchd's state a file instead of a fixed status, so a test can pin what the
// install does when the old job is loaded now and unloads (or never unloads) during the install: `launchctl
// print` answers 0 while the file exists, and `launchctl bootout` removes it through sudo, as the real one
// unloads the job. stuck asks for a bootout that leaves the job loaded (issue #229).
func (sb *sandbox) useFakeLaunchctlLoaded(t *testing.T, env map[string]string, stuck bool) {
	t.Helper()

	sb.writeFakeLaunchctl(t)

	state := filepath.Join(sb.root, "launchctl-loaded")
	writeFileMode(t, state, nil, 0o600)

	env["SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE"] = state

	if stuck {
		env["SHIFT2EU_TEST_LAUNCHCTL_STUCK"] = "1"
	}
}

// useFakeLaunchctlTakingTheLockAtLoad makes `launchctl bootstrap` write lockPidFile with pid, as a job does that
// takes the instance's lock as launchd starts its refresh: the install reads that lock after the bootstrap, so a
// test can pin what it says about a lock the job's own refresh holds (issue #229, fifth review).
func (sb *sandbox) useFakeLaunchctlTakingTheLockAtLoad(t *testing.T, env map[string]string, lockPidFile string, pid int) {
	t.Helper()

	sb.writeFakeLaunchctl(t)

	env["SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_FILE"] = lockPidFile
	env["SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOCK_PID"] = strconv.Itoa(pid)
}

// useFakeLaunchctlJobPrintingPid makes the job not loaded until `launchctl bootstrap` loads it, and makes
// `launchctl print` afterwards report pid as the job's own: the job launchd started is running that process, as
// it is when the refresh it runs took the instance's lock. A test can then pin what the install says about a
// lock that holds the very pid launchctl names for the job (issue #229, sixth review).
func (sb *sandbox) useFakeLaunchctlJobPrintingPid(t *testing.T, env map[string]string, label string, pid int) {
	t.Helper()

	sb.writeFakeLaunchctl(t)

	// Nothing is loaded until the bootstrap runs, so the install's first `launchctl print` fails as it does for
	// a label launchd does not know, and the bootstrap loads the job it then reads the pid of.
	env["SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE"] = filepath.Join(sb.root, "launchctl-loaded")
	env["SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOADS"] = "1"

	path := filepath.Join(sb.root, "launchctl-print.txt")
	// The print output of a job launchd is running: the header every pinned block starts with, naming the
	// job's own process.
	printed := launchctlPrintHeader(label, pid) + "}\n"

	writeFileMode(t, path, []byte(printed), 0o600)

	env["SHIFT2EU_TEST_LAUNCHCTL_PRINT_FILE"] = path
}

// useFakeLaunchctlBootstrapThatLoadsAndFails makes the job not loaded now and `launchctl bootstrap` load it -
// it creates the loaded state file, so a `launchctl print` afterwards succeeds - while bootstrap still exits
// non-zero, as launchd does when it loaded a job and could not answer with success. A test can then pin what the
// install says when the load it was told failed did happen (issue #229, fourth review).
func (sb *sandbox) useFakeLaunchctlBootstrapThatLoadsAndFails(t *testing.T, env map[string]string) {
	t.Helper()

	sb.writeFakeLaunchctl(t)

	// The file is not created here: the job is not loaded until bootstrap runs, and every `print` before it
	// must fail as launchd's does for a label it does not know.
	env["SHIFT2EU_TEST_LAUNCHCTL_LOADED_FILE"] = filepath.Join(sb.root, "launchctl-loaded")
	env["SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_LOADS"] = "1"
	env["SHIFT2EU_TEST_LAUNCHCTL_BOOTSTRAP_STATUS"] = "1"
}

func (sb *sandbox) writeFakeLaunchctl(t *testing.T) {
	t.Helper()

	path := filepath.Join(sb.binDir, "launchctl")

	writeFileMode(t, path, []byte(fakeLaunchctl), 0o700)
}

// logOnlySudo stands in for sudo when a host-side recipe that needs root is under test: it records its argv
// and runs nothing of the machine's own, so no test reaches /Library, the machine's launchd or its plist. What
// it does run stays inside the sandbox:
//
//   - `install ... <src> <dest>` copies src to dest, so the recipe reads back the file it installed, and
//     SHIFT2EU_TEST_SUDO_INSTALL changes what lands there: `different` writes other bytes (a file that changed
//     between the hash check and the install), `nothing` writes no file at all, `unreadable` copies the plist and
//     then takes every permission away, so the file is there and the maintainer's own read-back cannot open it.
//     A destination outside SHIFT2EU_TEST_SUDO_ROOT is refused. SHIFT2EU_TEST_SUDO_INSTALL_REWRITE_PID_FILE, with
//     the pid in SHIFT2EU_TEST_SUDO_INSTALL_REWRITE_PID, makes it write that file with that pid: state that
//     changes inside the sudo window, between the install's pre-sudo check and its TERM (auditor L4).
//     SHIFT2EU_TEST_SUDO_INSTALL_EXIT_REFRESH_PID makes it stop that process and wait for it, and then remove
//     SHIFT2EU_TEST_SUDO_INSTALL_REMOVE_PID_FILE and SHIFT2EU_TEST_SUDO_INSTALL_REMOVE_LOCK_PID_FILE: the
//     hand-started refresher exiting inside the sudo window, whose trap removes both files (reviewer nit, issue
//     #396).
//   - `rm -f <path>` really removes a sandbox path, and refuses any path outside it.
//   - `sudo -k` alone forgets the timestamp and runs nothing, so a recipe that ends with it records one
//     argv and no command; it is not the empty command the fake reports as a bug.
//   - `sudo -u <account> -H /bin/cat .../agents-vm-ssh-key.pub` prints the line
//     SHIFT2EU_TEST_ACCOUNT_PUBKEY_FILE holds, standing in for the account's key file under a
//     SHIFT2EU_TEST_ACCOUNT_HOME no test can create. The command may also arrive through
//     `/usr/bin/env -i PATH=...`, which the fake resolves first (security audit 1).
//   - `sudo -u <account> -H /bin/sh -c ... pin <path>` records its standard input in
//     SHIFT2EU_TEST_ACCOUNT_PIN_CAPTURE instead of writing the account's known-hosts file.
//   - `sudo -u <account> -H /usr/bin/env -i ... /bin/sh <script> plist` prints what
//     SHIFT2EU_TEST_ACCOUNT_PLIST_FILE holds, standing in for the plist the account's own generator would render
//     from a clone under a /Users/<account> no test machine has (issue #227 part 2, review 2).
//   - `launchctl` runs the fake launchctl first on PATH, so a test can pin the load and unload commands and
//     see launchd's state change between them.
//   - every other command runs with the fake tools first on PATH, as it would under the real sudo.
const logOnlySudo = `#!/bin/sh
{
  printf 'tool=sudo\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
# sudo -k forgets the timestamp and runs nothing: a recipe that ends with it runs no command at all.
case "$*" in
'-k') exit 0 ;;
esac
while [ "$#" -gt 0 ]; do
  case "$1" in
  -n | -E | -H | -S | -k | --) shift ;;
  -u | -g | -p | -C | -T) shift 2 ;;
  *) break ;;
  esac
done
# A sudo that must not pass the caller's PATH on hands its command over through /usr/bin/env -i PATH=... <command>
# (issue #227 part 2, security audit 1): the fake resolves env first, so it answers for the command the way it
# would without it, and a test can pin the env form as the argv it records.
while [ "${1:-}" = /usr/bin/env ] || [ "${1:-}" = /bin/env ]; do
  shift
  while [ "$#" -gt 0 ]; do
    case "$1" in
    -i | -0 | -v) shift ;;
    -u | -C | -S) shift 2 ;;
    *=*) shift ;;
    *) break ;;
    esac
  done
done
command="${1:-}"
[ -n "${command}" ] || {
  echo 'fake sudo: nothing to run' >&2
  exit 64
}
shift
root="${SHIFT2EU_TEST_SUDO_ROOT:-}"
inside() {
  [ -n "${root}" ] || return 1
  case "$1" in "${root}"/*) return 0 ;; esac
  return 1
}
case "${command}" in
install)
  # The last two arguments are the file to copy and where it goes; root writes only inside the sandbox.
  src=''
  dest=''
  for a in "$@"; do
    src="${dest}"
    dest="$a"
  done
  inside "${dest}" || {
    echo "fake sudo: refusing to install outside the sandbox: ${dest}" >&2
    exit 1
  }
  case "${SHIFT2EU_TEST_SUDO_INSTALL:-copy}" in
  copy) cp "${src}" "${dest}" || exit 1 ;;
  unreadable) cp "${src}" "${dest}" || exit 1; chmod 000 "${dest}" || exit 1 ;;
  different) printf 'fake sudo: other bytes than the plist it was handed\n' >"${dest}" || exit 1 ;;
  nothing) ;;
  *)
    echo "fake sudo: unknown SHIFT2EU_TEST_SUDO_INSTALL: ${SHIFT2EU_TEST_SUDO_INSTALL}" >&2
    exit 64
    ;;
  esac
  if [ -n "${SHIFT2EU_TEST_SUDO_INSTALL_REWRITE_PID_FILE:-}" ]; then
    printf '%s\n' "${SHIFT2EU_TEST_SUDO_INSTALL_REWRITE_PID:?set SHIFT2EU_TEST_SUDO_INSTALL_REWRITE_PID}" > "${SHIFT2EU_TEST_SUDO_INSTALL_REWRITE_PID_FILE}" || exit 1
  fi
  if [ -n "${SHIFT2EU_TEST_SUDO_INSTALL_EXIT_REFRESH_PID:-}" ]; then
    # The hand-started refresher exits inside the sudo window and its trap removes the files it wrote. The
    # fake waits for the exit, so the case pins the install's next read and no race with the trap.
    kill -TERM "${SHIFT2EU_TEST_SUDO_INSTALL_EXIT_REFRESH_PID}" 2>/dev/null || true
    tries=0
    while [ "${tries}" -lt 100 ] && kill -0 "${SHIFT2EU_TEST_SUDO_INSTALL_EXIT_REFRESH_PID}" 2>/dev/null; do
      sleep 0.1
      tries=$((tries + 1))
    done
    for gone in "${SHIFT2EU_TEST_SUDO_INSTALL_REMOVE_PID_FILE:-}" "${SHIFT2EU_TEST_SUDO_INSTALL_REMOVE_LOCK_PID_FILE:-}"; do
      [ -n "${gone}" ] || continue
      inside "${gone}" || {
        echo "fake sudo: refusing to remove a path outside the sandbox: ${gone}" >&2
        exit 1
      }
      rm -f "${gone}" || exit 1
    done
  fi
  exit 0
  ;;
rm)
  for a in "$@"; do
    case "$a" in -*) continue ;; esac
    inside "$a" || {
      echo "fake sudo: refusing to remove a path outside the sandbox: ${a}" >&2
      exit 1
    }
    rm -f "$a" || exit 1
  done
  exit 0
  ;;
/bin/cat)
  # The account's public key, read as the account: the sandbox answers with the line the test wrote, since no
  # /Users/<account> exists here (issue #227 part 2).
  if [ -n "${SHIFT2EU_TEST_ACCOUNT_PUBKEY_FILE:-}" ] &&
    [ "${1:-}" = "${SHIFT2EU_TEST_ACCOUNT_HOME:-}/.config/shift2eu/agents-vm-ssh-key.pub" ]; then
    cat "${SHIFT2EU_TEST_ACCOUNT_PUBKEY_FILE}" || exit 1
    exit 0
  fi
  exec "${command}" "$@"
  ;;
/bin/sh)
  # The known-hosts pin: the recipe writes the line on standard input, so the fake records it instead of
  # writing into an account home the sandbox does not have (issue #227 part 2).
  if [ -n "${SHIFT2EU_TEST_ACCOUNT_PIN_CAPTURE:-}" ] && [ "${3:-}" = pin ]; then
    cat > "${SHIFT2EU_TEST_ACCOUNT_PIN_CAPTURE}" || exit 1
    exit 0
  fi
  # The render as the account: the plist the account's generator prints, which no test can run, since
  # /Users/<account>/shift2eu-host is on no test machine (issue #227 part 2, review 2).
  if [ -n "${SHIFT2EU_TEST_ACCOUNT_PLIST_FILE:-}" ] && [ "${2:-}" = plist ]; then
    /bin/cat "${SHIFT2EU_TEST_ACCOUNT_PLIST_FILE}" || exit 1
    exit 0
  fi
  exec "${command}" "$@"
  ;;
*)
  exec "${command}" "$@"
  ;;
esac
`

// useLogOnlySudo puts the log-only sudo first on PATH, so a host-side install or uninstall recipe records every
// command it would run as root and changes nothing on the machine the tests run on (issue #229).
func (sb *sandbox) useLogOnlySudo(t *testing.T) {
	t.Helper()

	path := filepath.Join(sb.binDir, "sudo")

	writeFileMode(t, path, []byte(logOnlySudo), 0o700)
}

// recordingCat is the machine's own cat behind a recorder: a recipe reads files a test wants to know about, the
// refresh's lock among them, with cat, and the argv log keeps which paths it read (issue #227 part 2, review 2).
const recordingCat = `#!/bin/sh
{
  printf 'tool=cat\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
exec /bin/cat "$@"
`

// useRecordingCat puts a cat that records its arguments first on PATH, so a test can pin which files a recipe read
// through cat - or that it read none of them (issue #227 part 2, review 2).
func (sb *sandbox) useRecordingCat(t *testing.T) {
	t.Helper()

	writeFileMode(t, filepath.Join(sb.binDir, "cat"), []byte(recordingCat), 0o700)
}

// fakeVMSudo stands in for the VM user's sudo when the script `make vm-agents-token-ssh` sends is run as that
// user in the sandbox (issue #227 part 2, review 2): it records its argv, runs its command as the user who runs
// the tests, and redirects the root paths the script hard-codes (/etc/..., /usr/local/...) into
// SHIFT2EU_TEST_SUDO_ROOT, so nothing of the machine's own /etc or /usr/local is touched. `install` loses the
// -o and -g options only root can use and reaches the machine's own install, as fakeSudo does; mv, rm and
// rmdir see the redirected paths; every other command, sshd and systemctl included, runs as it is, with the
// fakes first on PATH.
const fakeVMSudo = `#!/bin/sh
{
  printf 'tool=sudo\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
case "$*" in
'-k') exit 0 ;;
esac
while [ "$#" -gt 0 ]; do
  case "$1" in
  -n | -E | -H | -S | -k | --) shift ;;
  -u | -g | -p | -C | -T) shift 2 ;;
  *) break ;;
  esac
done
command="${1:-}"
[ -n "${command}" ] || {
  echo 'fake sudo: nothing to run' >&2
  exit 64
}
shift
root="${SHIFT2EU_TEST_SUDO_ROOT:?set SHIFT2EU_TEST_SUDO_ROOT}"
map() {
  case "$1" in
  /etc/* | /usr/local/*) printf '%s%s' "${root}" "$1" ;;
  *) printf '%s' "$1" ;;
  esac
}
case "${command}" in
install)
  kept="$#"
  while [ "${kept}" -gt 0 ]; do
    case "$1" in
    -o | -g) shift 2; kept="$((kept - 2))" ;;
    *)
      a="$1"
      shift
      kept="$((kept - 1))"
      set -- "$@" "$(map "${a}")"
      ;;
    esac
  done
  exec install "$@"
  ;;
mv | rm | rmdir)
  kept="$#"
  while [ "${kept}" -gt 0 ]; do
    a="$1"
    shift
    kept="$((kept - 1))"
    set -- "$@" "$(map "${a}")"
  done
  exec "${command}" "$@"
  ;;
*)
  exec "${command}" "$@"
  ;;
esac
`

// useFakeVMSudo puts the redirecting fake sudo first on PATH, for a test that runs the VM's script as the VM user
// in the sandbox.
func (sb *sandbox) useFakeVMSudo(t *testing.T) {
	t.Helper()

	writeFileMode(t, filepath.Join(sb.binDir, "sudo"), []byte(fakeVMSudo), 0o700)
}

// fakeSSHD stands in for the VM's sshd in a test that runs the script `make vm-agents-token-ssh` sends (issue
// #227 part 2, review 2): it records its argv, answers `-t` with SHIFT2EU_TEST_SSHD_CONFIG_STATUS (0 when
// unset), and answers `-T` with the effective configuration the test wrote, as sshd -T prints it.
const fakeSSHD = `#!/bin/sh
{
  printf 'tool=sshd\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
case "${1:-}" in
-t) exit "${SHIFT2EU_TEST_SSHD_CONFIG_STATUS:-0}" ;;
-T) cat "${SHIFT2EU_TEST_SSHD_EFFECTIVE_FILE:?set SHIFT2EU_TEST_SSHD_EFFECTIVE_FILE}" ;;
*)
  echo "fake sshd: the tests answer -t and -T only, not $*" >&2
  exit 64
  ;;
esac
`

// useFakeSSHD puts the recording sshd first on PATH and makes it answer `-T` with an effective configuration, so
// a test can pin what the VM's script does with what sshd reads of the drop-in, without a real sshd.
func (sb *sandbox) useFakeSSHD(t *testing.T, env map[string]string, effective string) {
	t.Helper()

	path := filepath.Join(sb.root, "sshd-T.txt")
	writeFileMode(t, path, []byte(effective), 0o600)
	writeFileMode(t, filepath.Join(sb.binDir, "sshd"), []byte(fakeSSHD), 0o700)

	env["SHIFT2EU_TEST_SSHD_EFFECTIVE_FILE"] = path
}

// fakeLSWithACL answers `ls -ldn <one path>` and `ls -lde <it>` from two files, the way a Mac's ls reports a mode
// with an ACL: a trailing + on the mode, and the entries a line each; every other call reaches the machine's own
// ls (issue #227 part 2, audit 3, review 11). It stands in for ACLs, which Linux has none of.
const fakeLSWithACL = `#!/bin/sh
if [ "${2:-}" = "${SHIFT2EU_TEST_ACL_PATH:?set SHIFT2EU_TEST_ACL_PATH}" ]; then
  case "${1:-}" in
  -ldn | -dln) cat "${SHIFT2EU_TEST_ACL_LDN:?set SHIFT2EU_TEST_ACL_LDN}"; exit $? ;;
  -lde | -led) cat "${SHIFT2EU_TEST_ACL_LDE:?set SHIFT2EU_TEST_ACL_LDE}"; exit $? ;;
  esac
fi
exec %s "$@"
`

// useFakeLSWithACL puts an ls first on PATH that reports path as long and, with the -e that asks for the ACL
// entries, as long plus acl, and hands every other call to the machine's own ls.
func (sb *sandbox) useFakeLSWithACL(t *testing.T, env map[string]string, path, long, acl string) {
	t.Helper()

	longFile := filepath.Join(sb.root, "ls-ldn.txt")
	aclFile := filepath.Join(sb.root, "ls-lde.txt")

	writeFileMode(t, longFile, []byte(long), 0o600)
	writeFileMode(t, aclFile, []byte(acl), 0o600)
	writeFileMode(t, filepath.Join(sb.binDir, "ls"), []byte(fmt.Sprintf(fakeLSWithACL, strconv.Quote(realTool(t, "ls")))), 0o700)

	env["SHIFT2EU_TEST_ACL_PATH"] = path
	env["SHIFT2EU_TEST_ACL_LDN"] = longFile
	env["SHIFT2EU_TEST_ACL_LDE"] = aclFile
}

// aclProbe makes the sandbox's ls report path the way a Mac reports an entry that carries an ACL: the mode with
// the trailer a Mac prints for it, then the entries of entries, which are either one that allows an account (an
// allow entry) or the deny-only ACL macOS gives a home (group:everyone deny delete). The trailer is + when the
// entry carries an ACL and nothing else, and @ when it carries extended attributes too: a Mac's ls prints @
// then, so a rule that reads the ACL only after a + misses the entry's allow entries (issue #227 part 2, audit
// 3, review 11, and the audit's second pass).
func aclProbe(t *testing.T, sb *sandbox, env map[string]string, path, mode, entries string) {
	t.Helper()

	uid := strconv.Itoa(os.Getuid())
	long := fmt.Sprintf("-rw-------%s 1 %s %s 1874 Nov 19 10:00 %s\n", mode, uid, uid, path)

	sb.useFakeLSWithACL(t, env, path, long, long+entries)
}

// fakeSleep stands in for sleep in a test that reaches a wait loop or a retry: it records its argv and returns
// at once, so a bounded wait adds no seconds to the suite and the test can still count how often it waited
// (issue #229).
const fakeSleep = `#!/bin/sh
{
  printf 'tool=sleep\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
exit 0
`

// useFakeSleep puts the recording sleep first on PATH, so a test that reaches the install's wait loop or its
// bootstrap retry runs no real sleep and can count the waits from the argv log.
func (sb *sandbox) useFakeSleep(t *testing.T) {
	t.Helper()

	path := filepath.Join(sb.binDir, "sleep")

	writeFileMode(t, path, []byte(fakeSleep), 0o700)
}

// fakeID stands in for id in a test that pins what a recipe does when it runs as root: it records its argv and
// answers uid 0 and the account name root for the options the Makefile and the plist generator read (`id -u`,
// `id -un`, and the short forms `id -ur` and `id -nur`), and hands every other call to the real id, so a test
// fails on the refusal it pins and not on an id its stand-in could not answer (issue #229, sixth review).
const fakeID = `#!/bin/sh
{
  printf 'tool=id\n'
  for a in "$@"; do printf 'arg=%%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
case "$*" in
'-u' | '-ur') printf '0\n'; exit 0 ;;
'-un' | '-nu' | '-urn' | '-nur') printf 'root\n'; exit 0 ;;
esac
exec %s "$@"
`

// useFakeIDAsRoot puts an id first on PATH that answers uid 0 and the account name root, as id does in a shell
// that runs under sudo, and hands every other call to the machine's own id.
func (sb *sandbox) useFakeIDAsRoot(t *testing.T) {
	t.Helper()

	shim := fmt.Sprintf(fakeID, strconv.Quote(realTool(t, "id")))
	path := filepath.Join(sb.binDir, "id")

	writeFileMode(t, path, []byte(shim), 0o700)
}

// fakeIDName stands in for id in a test that pins what a generator renders for the account a job runs as
// (issue #227 part 2): it answers SHIFT2EU_TEST_ID_NAME for `id -un`, and hands every other call, `id -u`
// included, to the machine's own id, so the uid the trusted path rule checks is the one the test's own files
// have, and the generator does not refuse a run that is not root.
const fakeIDName = `#!/bin/sh
{
  printf 'tool=id\n'
  for a in "$@"; do printf 'arg=%%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
case "$*" in
'-un' | '-nu' | '-urn' | '-nur') printf '%%s\n' "${SHIFT2EU_TEST_ID_NAME:?set SHIFT2EU_TEST_ID_NAME}"; exit 0 ;;
esac
exec %s "$@"
`

// useFakeIDName makes id answer name for `id -un`, the account the job runs as, and everything else as the
// machine's own id does: a test can render the plist as an account of its own without creating one.
func (sb *sandbox) useFakeIDName(t *testing.T, env map[string]string, name string) {
	t.Helper()

	writeFileMode(t, filepath.Join(sb.binDir, "id"), []byte(fmt.Sprintf(fakeIDName, strconv.Quote(realTool(t, "id")))), 0o700)

	env["SHIFT2EU_TEST_ID_NAME"] = name
}

// fakeIDFailing stands in for id in a test that makes a script's own account lookup fail: it records its argv and
// exits non-zero, as id does when it cannot look up the account it runs as.
const fakeIDFailing = `#!/bin/sh
{
  printf 'tool=id\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
echo 'id: cannot look up the running account' >&2
exit 1
`

// useFakeIDThatFails puts an id first on PATH that fails every call, so a test can pin what a target does when a
// script it runs cannot tell which account it runs as: a failure of the check, not a verdict about launchd.
func (sb *sandbox) useFakeIDThatFails(t *testing.T) {
	t.Helper()

	writeFileMode(t, filepath.Join(sb.binDir, "id"), []byte(fakeIDFailing), 0o700)
}

// fakePlutil stands in for plutil: it records its argv and answers SHIFT2EU_TEST_PLUTIL_STATUS, so a test can
// pin that a plist was linted before root ever saw it, and what the install does when the plist is refused.
const fakePlutil = `#!/bin/sh
{
  printf 'tool=plutil\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
status="${SHIFT2EU_TEST_PLUTIL_STATUS:-0}"
if [ "${status}" -ne 0 ]; then
  echo "${SHIFT2EU_TEST_PLUTIL_MESSAGE:-plutil: the plist is malformed}" >&2
fi
exit "${status}"
`

// useFakePlutil puts the recording plutil first on PATH and makes it answer status, so no test runs the
// machine's plutil and a test can pin a plist plutil refuses.
func (sb *sandbox) useFakePlutil(t *testing.T, env map[string]string, status string) {
	t.Helper()

	path := filepath.Join(sb.binDir, "plutil")

	writeFileMode(t, path, []byte(fakePlutil), 0o700)

	env["SHIFT2EU_TEST_PLUTIL_STATUS"] = status
}

// fakeMountLimactl stands in for limactl when a test pins the instance's name and mount locations: it records
// its argv and answers `list` the way `limactl list --format '{{.Name}}{{"\n"}}{{range .Config.Mounts}}{{.Location}}{{"\n"}}{{end}}' <instance>`
// does, with the instance's name on the first line and one mount location per line after it (issue #229).
//
// SHIFT2EU_TEST_LIMA_LIST_NAME names the instance the list is about (default: the instance the recipe asked
// about, the last argument), SHIFT2EU_TEST_LIMA_LIST_EMPTY=1 answers nothing at all (an instance limactl does
// not know: exit 0, no output) and SHIFT2EU_TEST_LIMA_LIST_STATUS exits with that status instead (an instance
// that is not running, or a limactl that cannot read it).
const fakeMountLimactl = `#!/bin/sh
{
  printf 'tool=limactl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
if [ "${1:-}" = list ]; then
  if [ "${SHIFT2EU_TEST_LIMA_LIST_STATUS:-0}" -ne 0 ]; then
    echo "fake limactl: the instance ${SHIFT2EU_TEST_LIMA_LIST_NAME:-} is not readable" >&2
    exit "${SHIFT2EU_TEST_LIMA_LIST_STATUS}"
  fi
  if [ "${SHIFT2EU_TEST_LIMA_LIST_EMPTY:-0}" != 1 ]; then
    name="${SHIFT2EU_TEST_LIMA_LIST_NAME:-}"
    if [ -z "${name}" ]; then
      for a in "$@"; do name="$a"; done
    fi
    printf '%s\n' "${name}"
    cat "${SHIFT2EU_TEST_LIMA_MOUNTS:?set SHIFT2EU_TEST_LIMA_MOUNTS}"
  fi
  exit 0
fi
echo "fake limactl: the tests answer limactl list only, not $*" >&2
exit 64
`

// useFakeLimactlMounts makes the sandbox's limactl answer `list` with the instance's name and then mounts, one
// location per line, the way
// `limactl list --format '{{.Name}}{{"\n"}}{{range .Config.Mounts}}{{.Location}}{{"\n"}}{{end}}'` does
// (issue #229).
func (sb *sandbox) useFakeLimactlMounts(t *testing.T, env map[string]string, mounts []string) {
	t.Helper()

	path := filepath.Join(sb.binDir, "limactl")

	writeFileMode(t, path, []byte(fakeMountLimactl), 0o700)

	list := filepath.Join(sb.root, "lima-mounts.txt")

	body := ""

	for _, mount := range mounts {
		body += mount + "\n"
	}

	writeFileMode(t, list, []byte(body), 0o600)

	env["SHIFT2EU_TEST_LIMA_MOUNTS"] = list
}

// useFakeLimactlListNamed names the instance the fake limactl's list is about, so a test can pin what the
// install does with a list that names another instance than the one it asked about (issue #229).
func (sb *sandbox) useFakeLimactlListNamed(env map[string]string, name string) {
	env["SHIFT2EU_TEST_LIMA_LIST_NAME"] = name
}

// useFakeLimactlListEmpty makes the fake limactl's list answer nothing at all, as it does for an instance it
// does not know: exit 0 and no output, not even a name line (issue #229).
func (sb *sandbox) useFakeLimactlListEmpty(env map[string]string) {
	env["SHIFT2EU_TEST_LIMA_LIST_EMPTY"] = "1"
}

// useFakeLimactlListFailing makes the fake limactl's list exit 1, as it does when the instance is not running
// or its configuration cannot be read (issue #229).
func (sb *sandbox) useFakeLimactlListFailing(env map[string]string) {
	env["SHIFT2EU_TEST_LIMA_LIST_STATUS"] = "1"
}

// vmClockShim answers the fake VM's clock with SHIFT2EU_TEST_VM_CLOCK for `date +%s` and hands every other
// call to the real date, so the host script's own clock stays the machine's (PRD #161 milestone 1 second
// review, item 6).
const vmClockShim = `#!/bin/sh
{
  printf 'tool=date\n'
  for a in "$@"; do printf 'arg=%%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
if [ "$#" -eq 1 ] && [ "$1" = '+%%s' ] && [ "${HOME:-}" = "${SHIFT2EU_TEST_VM_HOME:-/nonexistent}" ]; then
  printf '%%s\n' "${SHIFT2EU_TEST_VM_CLOCK:?set SHIFT2EU_TEST_VM_CLOCK}"
  exit 0
fi
exec %s "$@"
`

// useFakeVMClock makes the fake VM's `date +%s` answer clock, so a test can pin what the host script does
// with a VM clock reading it must not trust. The host script's own clock stays the machine's.
func (sb *sandbox) useFakeVMClock(t *testing.T, env map[string]string, clock string) {
	t.Helper()

	shim := fmt.Sprintf(vmClockShim, strconv.Quote(realTool(t, "date")))
	path := filepath.Join(sb.binDir, "date")

	writeFileMode(t, path, []byte(shim), 0o700)

	env["SHIFT2EU_TEST_VM_CLOCK"] = clock
}

// failingLimactl stands in for a VM that is not running: it fails while the file SHIFT2EU_TEST_LIMA_FAIL_WHILE
// names exists, and runs the command otherwise, so a test can let a loop hit the failure and then recover.
const failingLimactl = `#!/bin/sh
{
  printf 'tool=limactl\n'
  for a in "$@"; do printf 'arg=%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
if [ -e "${SHIFT2EU_TEST_LIMA_FAIL_WHILE:?set SHIFT2EU_TEST_LIMA_FAIL_WHILE}" ]; then
  echo 'limactl: the instance is not running' >&2
  exit 1
fi
exec "${SHIFT2EU_TEST_REAL_LIMACTL:?set SHIFT2EU_TEST_REAL_LIMACTL}" "$@"
`

// useFailingLimactl makes the sandbox's limactl fail while the file at marker exists, and returns the fake
// limactl it delegates to once the marker is gone.
func (sb *sandbox) useFailingLimactl(t *testing.T, marker string) {
	t.Helper()

	real := filepath.Join(sb.binDir, "limactl-real")

	writeFileMode(t, real, []byte(fakeLimactl), 0o700)

	path := filepath.Join(sb.binDir, "limactl")

	writeFileMode(t, path, []byte(failingLimactl), 0o700)

	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatalf("create %s: %v", marker, err)
	}
}

// takeoverMVShim stands in for mv in the test that forces the interleaving of issue #240, the way the second
// contender of the race acts on the lock: once, when the refresh renames the temporary directory holding its own
// pid into a lock that is not there (the move that wins a takeover), the shim does first what that contender does
// to the winner - it moves the lock the refresh has just won aside - and returns success, so the refresh's own
// read of the lock's pid finds no lock. Every other call is the machine's own mv.
const takeoverMVShim = `#!/bin/sh
race="${SHIFT2EU_TEST_LOCK_RACE:?set SHIFT2EU_TEST_LOCK_RACE}"
lock="${SHIFT2EU_TEST_LOCK:?set SHIFT2EU_TEST_LOCK}"
if [ "${SHIFT2EU_TEST_LOCK_TAKEOVER:-0}" = 1 ] && [ "$#" -eq 2 ] && [ "$2" = "${lock}" ] &&
  [ -d "$1" ] && [ ! -e "${lock}" ] && [ ! -e "${race}/parked" ]; then
  %s "$@" || exit $?
  %s "${lock}" "${race}/aside" || exit $?
  echo moved-aside >> "${race}/log"
  : > "${race}/parked"
  exit 0
fi
exec %s "$@"
`

// takeoverRMShim is the other half of the same interleaving: the contender, finding a pid in the lock it moved
// aside that is not the owner it read while the lock was missing, puts that lock back. The first rm after the lock
// was moved aside is the refresh's own cleanup of the takeover it has just lost, and this shim restores the lock
// before it hands on to the machine's own rm, so the refresh reads its own pid back from the lock (issue #240).
const takeoverRMShim = `#!/bin/sh
race="${SHIFT2EU_TEST_LOCK_RACE:?set SHIFT2EU_TEST_LOCK_RACE}"
if [ "${SHIFT2EU_TEST_LOCK_TAKEOVER:-0}" = 1 ] && [ -e "${race}/parked" ]; then
  %s "${race}/aside" "${SHIFT2EU_TEST_LOCK:?set SHIFT2EU_TEST_LOCK}" || exit $?
  echo put-back >> "${race}/log"
  %s -f "${race}/parked"
fi
exec %s "$@"
`

// useLockRacedByAContender puts the mv and rm shims of issue #240 first on PATH, armed for the lock at lock, and
// returns the directory they record the interleaving in: its log holds moved-aside once the lock the refresh had
// won was moved aside and put-back once it was restored, so a test can prove it forced the race rather than a
// plain takeover. Neither shim waits on anything, so the order inside the refresh's own take_lock is the whole
// interleaving and the test needs no sleep and no second process.
func (sb *sandbox) useLockRacedByAContender(t *testing.T, env map[string]string, lock string) string {
	t.Helper()

	mvTool, rmTool := realTool(t, "mv"), realTool(t, "rm")

	trace := filepath.Join(sb.root, "lock-race")

	if err := os.MkdirAll(filepath.Join(trace, "bin"), 0o700); err != nil {
		t.Fatalf("create %s: %v", filepath.Join(trace, "bin"), err)
	}

	writeFileMode(t, filepath.Join(trace, "bin", "mv"),
		[]byte(fmt.Sprintf(takeoverMVShim, strconv.Quote(mvTool), strconv.Quote(mvTool), strconv.Quote(mvTool))), 0o700)
	writeFileMode(t, filepath.Join(trace, "bin", "rm"),
		[]byte(fmt.Sprintf(takeoverRMShim, strconv.Quote(mvTool), strconv.Quote(rmTool), strconv.Quote(rmTool))), 0o700)

	env["PATH"] = filepath.Join(trace, "bin") + ":" + env["PATH"]
	env["SHIFT2EU_TEST_LOCK_TAKEOVER"] = "1"
	env["SHIFT2EU_TEST_LOCK"] = lock
	env["SHIFT2EU_TEST_LOCK_RACE"] = trace

	return trace
}

// The steps of the three-contender interleaving of issue #288 a test waits for, each a file the shim of that
// step touches just before it holds its contender there.
const (
	contenderReadTheClock      = "a-clock-read"  // the winner read the loop's clock, before it mints
	contenderAskedOwnership    = "b-asked"       // the mover asked whether the lock's owner is a refresh
	contenderReachedItsTake    = "c-at-its-lock" // the taker reached take_lock, before it touches the lock
	contenderMovedTheLockAside = "b-moved-aside" // the mover moved the winner's fresh lock aside
)

// The holds of the same interleaving, each a fifo the held contender reads: the line release writes lets it go.
const (
	holdTheWinner  = "await-a-clock"
	holdTheMover   = "await-b-takeover"
	holdThePutBack = "await-b-put-back"
	holdTheTaker   = "await-c"
)

// contenderClockShim holds the first contender, the one that wins the stale lock, in its refresh loop: on the
// first clock read, which is the loop's `current="$(now)"` and so comes after take_lock and before any mint,
// it touches its marker and reads a fifo, so the refresher stays there until the test lets it go.
const contenderClockShim = `#!/bin/sh
race="${SHIFT2EU_TEST_LOCK_RACE:?set SHIFT2EU_TEST_LOCK_RACE}"
if [ ! -e "${race}/` + contenderReadTheClock + `" ]; then
  : > "${race}/` + contenderReadTheClock + `"
  read -r go < "${race}/` + holdTheWinner + `" || exit 1
fi
exec %s "$@"
`

// contenderPSShim holds the second contender, the one that read the stale lock's owner and then asked whether
// that owner runs a refresh: take_lock asks ps only for a pid kill -0 found alive, so the hold lands after the
// owner read and before the takeover, where the interleaving needs that contender.
const contenderPSShim = `#!/bin/sh
race="${SHIFT2EU_TEST_LOCK_RACE:?set SHIFT2EU_TEST_LOCK_RACE}"
if [ ! -e "${race}/` + contenderAskedOwnership + `" ]; then
  : > "${race}/` + contenderAskedOwnership + `"
  read -r go < "${race}/` + holdTheMover + `" || exit 1
fi
exec %s "$@"
`

// contenderMVShim holds the same contender once it has moved the winner's fresh lock aside, before it puts that
// lock back: take_lock's own mv calls it with the lock as its first argument only for the takeover, so every
// other move, the nested one of its own temporary directory included, is the machine's own.
const contenderMVShim = `#!/bin/sh
race="${SHIFT2EU_TEST_LOCK_RACE:?set SHIFT2EU_TEST_LOCK_RACE}"
lock="${SHIFT2EU_TEST_LOCK:?set SHIFT2EU_TEST_LOCK}"
if [ "$#" -eq 2 ] && [ "$1" = "${lock}" ]; then
  %s "$@" || exit $?
  : > "${race}/` + contenderMovedTheLockAside + `"
  read -r go < "${race}/` + holdThePutBack + `" || exit 1
  exit 0
fi
exec %s "$@"
`

// contenderRMShim holds the third contender at the top of its take_lock, before it touches the lock at all: the
// loop's first rm, the cleanup of its own temporary directory, is the first tool it runs there.
const contenderRMShim = `#!/bin/sh
race="${SHIFT2EU_TEST_LOCK_RACE:?set SHIFT2EU_TEST_LOCK_RACE}"
if [ ! -e "${race}/` + contenderReachedItsTake + `" ]; then
  : > "${race}/` + contenderReachedItsTake + `"
  read -r go < "${race}/` + holdTheTaker + `" || exit 1
fi
exec %s "$@"
`

// contendersOnAStaleLock stages issue #288's three-contender interleaving: three refreshers against one stale
// lock, each held at the step that interleaving needs, so which of them wins the lock and which loses it is the
// test's doing and never the runner's speed.
//
//   - the winner takes the stale lock over and is held in its loop, after the clock read and before its mint;
//   - the mover, which read the stale lock's owner while the lock was still there, is held before it asks ps
//     whether that owner runs a refresh, then moves the winner's fresh lock aside and is held again before it
//     puts that lock back;
//   - the taker is held at the top of its take_lock, so it starts after the mover has freed the lock.
//
// Every hold is a fifo the contender blocks reading, so no shim waits on a clock: the test alone decides the
// order. A shim's marker is touched before the read, so a test knows the contender has reached its hold.
type contendersOnAStaleLock struct {
	dir                           string
	envWinner, envMover, envTaker map[string]string
}

// held reports whether the contender of step has reached its hold.
func (c *contendersOnAStaleLock) held(step string) bool {
	_, err := os.Stat(filepath.Join(c.dir, step))

	return err == nil
}

// reached lists the steps of the interleaving and whether a contender touched the marker of each, in the order
// the interleaving needs them: a failure message's view of how far the three contenders came, which names the
// one that never reached its hold instead of only saying that the wait timed out.
func (c *contendersOnAStaleLock) reached() string {
	steps := make([]string, 0, 4)

	for _, step := range []string{contenderReadTheClock, contenderAskedOwnership, contenderReachedItsTake, contenderMovedTheLockAside} {
		state := "not-reached"
		if c.held(step) {
			state = "reached"
		}

		steps = append(steps, step+"="+state)
	}

	return strings.Join(steps, " ")
}

// release lets the contender held of hold go. It fails the test instead of hanging it when no contender ever
// came to read that fifo: the open of its write end waits for the reader the hold names.
func (c *contendersOnAStaleLock) release(t *testing.T, hold string) {
	t.Helper()

	letGoOf(t, filepath.Join(c.dir, hold), "no contender came to read it, so this run forced no interleaving of issue #288")
}

// letGoOf lets the process held at the fifo path go: the line written into it ends that process's read. It fails
// the test instead of hanging it when no process ever came to read that fifo, which why says in the test's terms.
func letGoOf(t *testing.T, path, why string) {
	t.Helper()

	done := make(chan error, 1)

	go func() {
		file, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			done <- err

			return
		}

		_, err = file.WriteString("go\n")
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}

		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("let the process held at %s go: %v", path, err)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out after 30s letting the process held at %s go: %s", path, why)
	}
}

// useThreeContendersOnAStaleLock puts the shims of issue #288's three-contender interleaving first on each
// contender's own PATH and returns the holds they read, the steps they reach, and the three environments: each
// contender needs a PATH of its own, since each is held at a different step.
func (sb *sandbox) useThreeContendersOnAStaleLock(t *testing.T, base map[string]string, lock string) *contendersOnAStaleLock {
	t.Helper()

	dir := filepath.Join(sb.root, "three-contenders")

	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("create %s: %v", dir, err)
	}

	for _, hold := range []string{holdTheWinner, holdTheMover, holdThePutBack, holdTheTaker} {
		makeFifo(t, filepath.Join(dir, hold))
	}

	shims := func(contender string, tools map[string]string) map[string]string {
		binDir := filepath.Join(dir, contender)

		for tool, body := range tools {
			writeFileMode(t, filepath.Join(binDir, tool), []byte(body), 0o700)
		}

		env := maps.Clone(base)
		env["PATH"] = binDir + ":" + env["PATH"]
		env["SHIFT2EU_TEST_LOCK"] = lock
		env["SHIFT2EU_TEST_LOCK_RACE"] = dir

		return env
	}

	mvTool := strconv.Quote(realTool(t, "mv"))

	return &contendersOnAStaleLock{
		dir: dir,
		envWinner: shims("winner", map[string]string{
			"date": fmt.Sprintf(contenderClockShim, strconv.Quote(realTool(t, "date"))),
		}),
		envMover: shims("mover", map[string]string{
			"ps": fmt.Sprintf(contenderPSShim, strconv.Quote(realTool(t, "ps"))),
			"mv": fmt.Sprintf(contenderMVShim, mvTool, mvTool),
		}),
		envTaker: shims("taker", map[string]string{
			"rm": fmt.Sprintf(contenderRMShim, strconv.Quote(realTool(t, "rm"))),
		}),
	}
}

// goneLockClockShim stands in for date in the tests of issue #288's missing-lock path. A clock read is
// `date +%s` (the script's now), and the shim holds one while the file hold-clock is there, so the test can take
// the lock a refresher holds away at the last point before still_locked reads it. It also answers the clock with
// the offset the test writes into clock-offset, the way a Mac that woke from a long sleep finds it moved on.
// Every other call is the machine's own date, which reads the times the script shows.
const goneLockClockShim = `#!/bin/sh
dir="${SHIFT2EU_TEST_GONE_LOCK:?set SHIFT2EU_TEST_GONE_LOCK}"
if [ "$1" = '+%%s' ]; then
  if [ -e "${dir}/hold-clock" ]; then
    %s -f "${dir}/hold-clock"
    : > "${dir}/at-clock"
    read -r go < "${dir}/await-clock" || exit 1
  fi
  offset=0
  if [ -e "${dir}/clock-offset" ]; then
    offset="$(cat "${dir}/clock-offset")"
  fi
  printf '%%s\n' "$(( $(%s +%%s) + offset ))"
  exit 0
fi
exec %s "$@"
`

// goneLockSleepShim stands in for sleep in the same tests: it holds a wait while the file hold-wait is there, so
// the test can put the lock back while still_locked is retrying it, and returns at once otherwise, so no retry
// costs the suite a second.
const goneLockSleepShim = `#!/bin/sh
dir="${SHIFT2EU_TEST_GONE_LOCK:?set SHIFT2EU_TEST_GONE_LOCK}"
if [ -e "${dir}/hold-wait" ]; then
  %s -f "${dir}/hold-wait"
  : > "${dir}/at-wait"
  read -r go < "${dir}/await-wait" || exit 1
fi
exit 0
`

// The markers goneLock's shims touch when they hold the refresher, and the fifos they read until the test lets
// them go.
const (
	heldAtTheClock = "at-clock"    // the refresher read the loop's clock, before still_locked
	heldAtTheWait  = "at-wait"     // the refresher waited in still_locked for the lock it holds
	theClockHold   = "await-clock" // the fifo the refresher held at its clock read reads
	theWaitHold    = "await-wait"  // the fifo the refresher held at a wait reads
)

// goneLock is the staging of issue #288's missing-lock path: the lock a refresher holds, the shims that hold it at
// its clock read and at a wait, and the holds the test arms and lets go. Every hold is a fifo, so no test waits on
// a clock and the test alone decides when the lock goes missing and when it comes back.
type goneLock struct {
	dir   string
	lock  string
	aside string // where the test puts the lock while it is missing
}

// useGoneLockShims puts the date and the sleep shim of issue #288's missing-lock path first on PATH, for the lock
// at lock, and returns the staging whose holds the test arms and lets go.
func (sb *sandbox) useGoneLockShims(t *testing.T, env map[string]string, lock string) *goneLock {
	t.Helper()

	dir := filepath.Join(sb.root, "gone-lock")
	binDir := filepath.Join(dir, "bin")

	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatalf("create %s: %v", dir, err)
	}

	for _, hold := range []string{theClockHold, theWaitHold} {
		makeFifo(t, filepath.Join(dir, hold))
	}

	dateTool := strconv.Quote(realTool(t, "date"))

	writeFileMode(t, filepath.Join(binDir, "date"),
		[]byte(fmt.Sprintf(goneLockClockShim, strconv.Quote(realTool(t, "rm")), dateTool, dateTool)), 0o700)
	writeFileMode(t, filepath.Join(binDir, "sleep"),
		[]byte(fmt.Sprintf(goneLockSleepShim, strconv.Quote(realTool(t, "rm")))), 0o700)

	env["PATH"] = binDir + ":" + env["PATH"]
	env["SHIFT2EU_TEST_GONE_LOCK"] = dir

	return &goneLock{dir: dir, lock: lock, aside: filepath.Join(sb.root, "lock-in-transit")}
}

// holdTheNextClock arms the date shim to hold the refresher at its next clock read. The marker of an earlier
// hold goes first, so the test waits for this hold and not for the one before it.
func (g *goneLock) holdTheNextClock(t *testing.T) {
	t.Helper()

	clearMarker(t, filepath.Join(g.dir, heldAtTheClock))
	writeFileMode(t, filepath.Join(g.dir, "hold-clock"), nil, 0o600)
}

// holdTheNextWait arms the sleep shim to hold the refresher at its next wait, with the marker of an earlier hold
// gone for the same reason.
func (g *goneLock) holdTheNextWait(t *testing.T) {
	t.Helper()

	clearMarker(t, filepath.Join(g.dir, heldAtTheWait))
	writeFileMode(t, filepath.Join(g.dir, "hold-wait"), nil, 0o600)
}

// clearMarker removes a marker of an earlier hold, which need not be there.
func clearMarker(t *testing.T, path string) {
	t.Helper()

	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("clear %s: %v", path, err)
	}
}

// letTheClockGo lets the refresher held at its clock read go.
func (g *goneLock) letTheClockGo(t *testing.T) {
	t.Helper()

	letGoOf(t, filepath.Join(g.dir, theClockHold), "no refresher came to read it, so this run forced no missing-lock retry of issue #288")
}

// letTheWaitGo lets the refresher held at a wait go.
func (g *goneLock) letTheWaitGo(t *testing.T) {
	t.Helper()

	letGoOf(t, filepath.Join(g.dir, theWaitHold), "no refresher came to read it, so this run forced no missing-lock retry of issue #288")
}

// reached reports whether the refresher has come to the hold that touches marker.
func (g *goneLock) reached(marker string) bool {
	_, err := os.Stat(filepath.Join(g.dir, marker))

	return err == nil
}

// moveTheLockAside moves the lock the refresher holds out of its place, the way a contender that read a stale
// owner moves it aside (issues #240 and #288); the test puts it back with putTheLockBack.
func (g *goneLock) moveTheLockAside(t *testing.T) {
	t.Helper()

	if err := os.Rename(g.lock, g.aside); err != nil {
		t.Fatalf("move the lock %s aside: %v\n%s", g.lock, err, g.describe())
	}
}

// putTheLockBack puts the lock the test moved aside back in its place, as that contender does for the lock it
// finds no owner for.
func (g *goneLock) putTheLockBack(t *testing.T) {
	t.Helper()

	if err := os.Rename(g.aside, g.lock); err != nil {
		t.Fatalf("put the lock %s back: %v\n%s", g.lock, err, g.describe())
	}
}

// describe is a failure message's view of the staging: the steps the refresher reached and what its state
// directory, with whatever lock or half-taken lock it holds, holds.
func (g *goneLock) describe() string {
	state := filepath.Dir(g.lock)

	return fmt.Sprintf("the refresher's steps: %s=%t %s=%t; the lock is %s and the lock in transit is %s; the state directory:\n%s",
		heldAtTheClock, g.reached(heldAtTheClock), heldAtTheWait, g.reached(heldAtTheWait),
		entriesOf(g.lock), entriesOf(g.aside), describeTree(state))
}

// entriesOf names the entries of dir, or says the directory is not there.
func entriesOf(dir string) string {
	names := dirNames(dir)
	if names == nil {
		return "not there"
	}

	return strings.Join(names, ",")
}

// makeFifo creates the fifo at path: the hold a shim blocks on, which a test lets go by opening it for writing.
func makeFifo(t *testing.T, path string) {
	t.Helper()

	cmd := exec.Command(realTool(t, "mkfifo"), path)

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create the fifo %s a held process waits on: %v: %s", path, err, out)
	}
}

// liveNonRefreshPid starts a process that is alive and is no refresh, and returns its pid: the owner a stale
// lock names once the system reused the pid of a refresher that was killed without its trap. take_lock asks ps
// whether the owner runs a refresh only for a pid kill -0 finds alive, and that question is where the mover of
// the interleaving above is held, so a pid that is gone would never take that interleaving past the read.
func liveNonRefreshPid(t *testing.T) int {
	t.Helper()

	stdin, release, err := os.Pipe()
	if err != nil {
		t.Fatalf("create the stdin of a process that is no refresher: %v", err)
	}

	cmd := exec.Command("cat")
	cmd.Stdin = stdin

	err = cmd.Start()

	if closeErr := stdin.Close(); closeErr != nil {
		t.Errorf("close the stdin of a process that is no refresher: %v", closeErr)
	}

	if err != nil {
		_ = release.Close()

		t.Fatalf("start a process that is no refresher: %v", err)
	}

	t.Cleanup(func() {
		_ = release.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	return cmd.Process.Pid
}

// lockHoldsPid reports whether the refresh's lock at lock holds pid.
func lockHoldsPid(lock string, pid int) bool {
	body, err := os.ReadFile(filepath.Join(lock, "pid"))
	if err != nil {
		return false
	}

	owner, err := strconv.Atoi(strings.TrimSpace(string(body)))

	return err == nil && owner == pid
}

// dirNames lists the names in dir, sorted, and nothing when dir is not there: a failure message's and an
// assertion's view of what a lock directory or the state directory holds.
func dirNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	slices.Sort(names)

	return names
}

func (sb *sandbox) writeRecordingShim(t *testing.T, name string) {
	t.Helper()

	real := realTool(t, name)
	path := filepath.Join(sb.binDir, name)

	shim := fmt.Sprintf(recordingShim, name, strconv.Quote(real))
	if name == "curl" {
		shim = fmt.Sprintf(recordingCurlShim, strconv.Quote(real))
	}

	writeFileMode(t, path, []byte(shim), 0o700)
}

// recordingCurlShim is the recording stand-in for curl. It logs its argv, and it refuses any URL that is not
// the fake API on this machine: no devenv test may reach the real GitHub API, not even when the script under
// test reads an API URL hook of another name and so falls back to https://api.github.com (PRD #161 milestone
// 1's security rules). The URL reaches curl on its standard input, so the shim reads it there and hands it on
// from a shell variable: no copy of it, and so of the JWT it carries, is ever written to a file. It logs
// curl-stdin-url=yes when that input carried a url line, so a test can pin both halves: the URL travels on
// standard input, and never on curl's argv (PRD #161 milestone 1 second review, item 10).
const recordingCurlShim = `#!/bin/sh
{
  printf 'tool=curl\n'
  for a in "$@"; do printf 'arg=%%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
cfg="$(cat)"
case "${cfg}" in
*'url = '*) printf 'curl-stdin-url=yes\n' >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}" ;;
esac
if printf '%%s\n' "${cfg}" | grep -E '^[[:space:]]*url[[:space:]]*=' | grep -vE '^[[:space:]]*url[[:space:]]*=[[:space:]]*"https?://(127\.0\.0\.1|localhost)([:/"]|$)' >/dev/null; then
  echo 'the devenv tests refuse to reach any URL but the fake API on this machine' >&2
  exit 7
fi
printf '%%s\n' "${cfg}" | %s "$@"
`

// invocations returns the argv of every call of one tool the recording shims logged, in call order.
func invocations(log, tool string) [][]string {
	var (
		calls  [][]string
		cur    []string
		ofTool bool
	)

	for _, line := range strings.Split(log, "\n") {
		switch {
		case strings.HasPrefix(line, "tool="):
			if ofTool {
				calls = append(calls, cur)
			}

			cur, ofTool = nil, line == "tool="+tool
		case ofTool && strings.HasPrefix(line, "arg="):
			cur = append(cur, strings.TrimPrefix(line, "arg="))
		}
	}

	if ofTool {
		calls = append(calls, cur)
	}

	return calls
}

// lastLine returns the last line of text that holds anything, without its line break: the line a whole-script
// check reads.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")

	return lines[len(lines)-1]
}

// nonEmptyLines counts the lines of text that hold anything.
func nonEmptyLines(text string) int {
	count := 0

	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}

	return count
}

// zeroPadWithAnEightOrNine formats a Unix time near n as a zero-padded decimal: n itself when its digits
// already hold an 8 or a 9, the next such value otherwise. The leading 0 makes a shell read the number as
// octal, and a digit 8 or 9 then an illegal octal digit that ends the shell doing arithmetic on it (reviewer
// N-a, auditor L-A). Stripping the padding gives back a value within a few seconds of n, so a test that waits
// it out waits seconds, not hours.
func zeroPadWithAnEightOrNine(n int64) string {
	for {
		digits := strconv.FormatInt(n, 10)
		if strings.ContainsAny(digits, "89") {
			return "0" + digits
		}

		n++
	}
}

// pathWithout returns a directory that holds a link to every tool the machine keeps in /bin and /usr/bin
// except name, for a PATH on which name is not found: a test can then pin what a recipe does on a host that
// has no such tool, such as Linux CI, which has no launchctl (issue #229).
func pathWithout(t *testing.T, name string) string {
	t.Helper()

	dir := t.TempDir()

	for _, system := range []string{"/bin", "/usr/bin"} {
		entries, err := os.ReadDir(system)
		if err != nil {
			t.Fatalf("list %s: %v", system, err)
		}

		for _, entry := range entries {
			if entry.Name() == name {
				continue
			}

			link := filepath.Join(dir, entry.Name())
			if _, err := os.Lstat(link); err == nil {
				continue
			}

			if err := os.Symlink(filepath.Join(system, entry.Name()), link); err != nil {
				t.Fatalf("link %s: %v", link, err)
			}
		}
	}

	return dir
}

// toolDir returns the directory of a tool the machine has, for a PATH a script needs it on.
func toolDir(t *testing.T, name string) string {
	t.Helper()

	path, err := exec.LookPath(name)
	if err != nil {
		t.Fatalf("%s is not installed: the test needs it", name)
	}

	return filepath.Dir(path)
}

// runningScript is a script a test started and keeps watching: a refresh loop is meant to keep running, so a
// test reads its output while it runs and can see it survive a failure instead of returning.
//
// Its stdout and stderr are files, not pipes (issue #267). With a pipe, Wait returns only once every process
// holding the pipe's write end has closed it, so a child the script leaves behind - a `sleep 3600 &` that a
// SIGTERM caught before the script stored its pid - keeps Wait, and so waitExit, blocked for as long as that
// child runs, although the script itself stopped at once. With a file Wait returns when the script exits, and
// running and waitExit tell what the test asks: whether the script runs. The script runs in a process group of
// its own, led by a holder the test reaps only after the cleanup has killed the group, so no child the script
// leaves behind outlives the test and the kill reaches no process outside the group (processGroup).
type runningScript struct {
	cmd    *exec.Cmd
	group  *processGroup // the process group the script runs in
	stdout string        // the file the script's stdout goes to
	stderr string        // the file the script's stderr goes to
	exited chan struct{} // closed once Wait has returned
	status error         // what Wait returned; read it only after exited is closed
}

// start runs a script of dev/ in the background, under env alone, from the sandbox's host home, and removes
// it, and every process it started, with the test.
func (sb *sandbox) start(t *testing.T, script string, args []string, env map[string]string) *runningScript {
	t.Helper()

	return sb.startWith(t, append([]string{"sh", script}, args...), env)
}

// startWith runs a script of dev/ in the background under the interpreter of argv - sh, as start does, or bash
// --posix, one more shell the scripts of dev/ run under - with the same process group, output files and cleanup
// start gives.
func (sb *sandbox) startWith(t *testing.T, argv []string, env map[string]string) *runningScript {
	t.Helper()

	output := t.TempDir()
	r := &runningScript{
		cmd:    exec.Command(argv[0], argv[1:]...),
		stdout: filepath.Join(output, "stdout"),
		stderr: filepath.Join(output, "stderr"),
		exited: make(chan struct{}),
	}
	r.cmd.Env = envList(env)
	r.cmd.Dir = sb.hostHome
	r.group = newProcessGroup(t)
	t.Cleanup(func() { r.kill(t) })
	r.group.join(r.cmd)
	stdout, stderr := createOutput(t, r.stdout), createOutput(t, r.stderr)
	r.cmd.Stdout, r.cmd.Stderr = stdout, stderr

	err := r.cmd.Start()

	// The script holds its own descriptors now; the test reads the files by name.
	for _, file := range []*os.File{stdout, stderr} {
		if closeErr := file.Close(); closeErr != nil {
			t.Errorf("close %s: %v", file.Name(), closeErr)
		}
	}

	if err != nil {
		t.Fatalf("start %s: %v", strings.Join(argv, " "), err)
	}

	go func() {
		r.status = r.cmd.Wait()
		close(r.exited)
	}()

	return r
}

// createOutput creates the file a running script's stdout or stderr goes to.
func createOutput(t *testing.T, path string) *os.File {
	t.Helper()

	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}

	return file
}

// out and errOut are the script's stdout and stderr so far.
func (r *runningScript) out() string    { return readOutput(r.stdout) }
func (r *runningScript) errOut() string { return readOutput(r.stderr) }

// readOutput is what a running script has written to path so far. It never fails a test: the output is read
// for a failure message too, which a read error must not replace.
func readOutput(path string) string {
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("<cannot read %s: %v>", path, err)
	}

	return string(body)
}

// running reports whether the script is still running.
func (r *runningScript) running() bool {
	select {
	case <-r.exited:
		return false
	default:
		return true
	}
}

// waitExit waits up to timeout for the script to exit and reports whether it did.
func (r *runningScript) waitExit(timeout time.Duration) bool {
	select {
	case <-r.exited:
		return true
	case <-time.After(timeout):
		return false
	}
}

// signal sends sig to the script.
func (r *runningScript) signal(t *testing.T, sig syscall.Signal) {
	t.Helper()

	if !r.running() {
		return
	}

	if err := r.cmd.Process.Signal(sig); err != nil && r.running() {
		t.Fatalf("send %v to the script: %v", sig, err)
	}
}

// exitCode is the script's exit status: 0, the status it exited with, or -1 when a signal ended it. It waits
// for the exit, so call it after waitExit or signal.
func (r *runningScript) exitCode(t *testing.T) int {
	t.Helper()

	<-r.exited

	var exitErr *exec.ExitError

	switch {
	case r.status == nil:
		return 0
	case errors.As(r.status, &exitErr):
		return exitErr.ExitCode()
	default:
		t.Fatalf("wait for the script: %v", r.status)

		return 0
	}
}

// pid is the process id of the script the test started.
func (r *runningScript) pid() int { return r.cmd.Process.Pid }

// kill ends every process left in the script's group, the script included if it is still running: the cleanup
// of every started script. It also runs when the script never started, and then ends the group alone.
func (r *runningScript) kill(t *testing.T) {
	t.Helper()

	r.group.end()

	if r.cmd.Process == nil || !r.running() {
		return
	}

	// Where there are no process groups, the group's end killed nothing.
	_ = r.cmd.Process.Kill()

	if !r.waitExit(30 * time.Second) {
		t.Errorf("a script the test started did not exit even after a kill")
	}
}

// secret is a value that must never reach a command line, a log line or an output. kind names it for the
// failure message; the value itself is never printed, so a failing test leaks nothing.
type secret struct {
	kind  string
	value string
}

// assertNoSecrets fails when text holds any secret, naming the secret's kind and never its value.
func assertNoSecrets(t *testing.T, where string, text string, secrets []secret) {
	t.Helper()

	for _, s := range secrets {
		if s.value == "" {
			continue
		}

		if strings.Contains(text, s.value) {
			t.Errorf("%s holds the %s; it must never appear there (CLAUDE.md rule 3, PRD #161 milestone 1)", where, s.kind)
		}
	}
}

// assertNoSecretsInTree fails when a regular file under dir holds a secret, skipping the paths in skip.
func assertNoSecretsInTree(t *testing.T, dir string, skip []string, secrets []secret) {
	t.Helper()

	var files []string

	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.Type().IsRegular() && !isSkipped(path, skip) {
			files = append(files, path)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}

	for _, path := range files {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}

		assertNoSecrets(t, path, string(body), secrets)
	}
}

// isSkipped reports whether path is one of skip, or sits under one of the directories skip names.
func isSkipped(path string, skip []string) bool {
	return slices.ContainsFunc(skip, func(s string) bool {
		return path == s || strings.HasPrefix(path, s+string(filepath.Separator))
	})
}

// keySecrets returns one secret per non-empty line of a PEM private key, and the whole PEM, so a test can
// check that no line of the key reaches a command line, a log or an output.
func keySecrets(pemBytes []byte) []secret {
	secrets := []secret{{kind: "App private key", value: string(pemBytes)}}

	for _, line := range strings.Split(string(pemBytes), "\n") {
		if line == "" {
			continue
		}

		secrets = append(secrets, secret{kind: "line of the App private key", value: line})
	}

	return secrets
}

// inventedKey is a private key a test generated: never a real App key (PRD #161 milestone 1's security
// rules).
type inventedKey struct {
	path   string
	pem    []byte
	public *rsa.PublicKey
}

// writeInventedKey generates an RSA key and writes its PEM to path with mode, creating the directory above
// it. mode 0600 is the only one the script accepts; the tests use a wider one to pin that it refuses it.
func writeInventedKey(t *testing.T, path string, mode os.FileMode) inventedKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate an RSA key for the test: %v", err)
	}

	encoded := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	writeFileMode(t, path, encoded, mode)

	return inventedKey{path: path, pem: encoded, public: &key.PublicKey}
}

// writeFileMode writes content to path with mode, creating the directory above it. The file is created
// 0600 and then chmodded, because a plain write loses the group and world bits to the umask.
//
// Every executable a test runs is written here (issue #267), holding syscall.ForkLock for reading while the
// file is open for writing. Go opens the file O_CLOEXEC, but a parallel test that forks in that window
// gives its child a copy of the write descriptor, which the child holds until its own exec. Linux refuses
// to exec a file any process holds open for writing, so this test's exec of path then fails with
// ETXTBSY ("text file busy"), or sh reports it and exits 126. Every fork in the process takes ForkLock for
// writing, so no fork happens while the descriptor is open. Writing to a temporary name and renaming it
// into place would not help: the child's descriptor is on the same inode.
func writeFileMode(t *testing.T, path string, content []byte, mode os.FileMode) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}

	syscall.ForkLock.RLock()
	err := os.WriteFile(path, content, 0o600)
	syscall.ForkLock.RUnlock()

	if err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
}

// fakeGitHub is a stand-in for the GitHub REST API: it verifies the JWT of an App's requests, mints a new token
// per access_tokens request so a test can tell a mint from a refresh, and answers GET /users/<slug>[bot] for an
// installation token it minted - or for the App's JWT, while a test leaves it lenient, which refuseJWTOnUsers
// stops, as GitHub does. It answers on 127.0.0.1 only and never reaches the real API.
type fakeGitHub struct {
	url            string
	appID          string
	installationID string
	slug           string
	botUserID      int64
	public         *rsa.PublicKey
	// status, when non-zero, is the status every access_tokens request gets instead of a token, so a test
	// can pin what the script does when GitHub refuses to mint.
	status int
	// lifetime is how long the tokens the fake API hands out last; the zero value is GitHub's hour.
	lifetime time.Duration
	// jwtRefusedOnUsers makes GET /users/<slug>[bot] refuse the App's JWT, as GitHub does: the bot user is
	// read with an installation token, and only after the mint (second review, item 4).
	jwtRefusedOnUsers bool
	// format is the shape of the tokens the fake API mints: the new one GitHub answers with today by default,
	// and the old one where a test pins that it still works (issue #232).
	format appTokenFormat

	mu             sync.Mutex
	requests       []string         // "<method> <path>" of every request, in request order
	posts          []string         // the path of every POST
	postsAt        []time.Time      // when each POST arrived, in request order
	accepts        []string         // the Accept header of every request, in request order
	jwts           []string         // the Bearer value of every request the JWT check accepted
	complaints     []string         // what was wrong with a request, for the test to report without the secret
	tokens         []string         // the tokens handed out, in order
	expiresAt      []int64          // the expires_at of each token, Unix seconds
	failures       []requestFailure // the failures still to answer a mint with, one per mint
	lookupFailures []requestFailure // the failures still to answer the bot user's lookup with
	// lookupStatus, when non-zero, is the status every bot user lookup gets instead of the bot user, so a
	// test can pin a refusal no retry fixes (third review, item 3).
	lookupStatus int
	lookups      int // the bot user lookups the fake API answered with the bot user
	// answerTokens are the tokens the next mints answer with, in order, instead of one of the fake API's own
	// shapes: a value GitHub must never hand out, which the scripts still refuse (issue #232).
	answerTokens []string
}

// requestFailure is one request the fake API answers with a failure instead of its own answer: a status with
// an optional body and headers (a rate limit's, say), or a dropped connection, which curl reports as status
// 000.
type requestFailure struct {
	status  int               // the status to answer with; ignored when drop is set
	body    string            // the answer's body; empty means the fake API's own complaint
	headers map[string]string // headers to answer with, such as X-RateLimit-Remaining
	drop    bool              // close the connection without a reply instead of answering
}

// fakeAppID is the App ID the fake API answers for, and the one the installation tokens it mints carry.
const fakeAppID = "424242"

// appTokenFormat is the shape of a GitHub App installation token. GitHub minted ghs_ plus 36 alphanumerics, 40
// characters, until 2026, and mints ghs_<App ID>_<base64url JWT> since: about 520 characters, variable length,
// with . and - in it (issue #232). Both shapes stay pinned here: the old one because a VM may still hold one,
// and the new one because it is what the API answers now, which is the zero value.
type appTokenFormat int

const (
	newFormatTokens appTokenFormat = iota
	oldFormatTokens
)

// oldFormatAppToken returns a made-up installation token in the format GitHub minted before 2026: ghs_ and 36
// hexadecimal digits, 40 characters, the shape the scripts accepted until GitHub changed it (issue #232). It is
// invented, never a real credential, and n tells one token from another.
func oldFormatAppToken(n int) string {
	return fmt.Sprintf("ghs_%036x", n)
}

// newFormatAppToken returns a made-up installation token in the format GitHub mints since 2026:
// ghs_<App ID>_<base64url header>.<base64url claims>.<base64url signature>, about 520 characters whose
// characters are A-Za-z0-9_- and the two dots. It is invented and deterministic, never a real credential, and n
// tells one token from another (issue #232).
func newFormatAppToken(n int) string {
	return newFormatAppTokenWithClaims(n, 0)
}

// newFormatAppTokenWithClaims is newFormatAppToken whose claims part is extra base64url characters longer, so a
// test can pin that a token longer than the 520 characters GitHub sends today is not refused by a length cap
// either (issue #232). For extra 0 the token is 521 characters long, as the ones GitHub answers with are about
// 520.
func newFormatAppTokenWithClaims(n, extra int) string {
	digits := strconv.Itoa(n)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	// A jti of 38 characters makes the token about 520 characters long; extra lengthens the claims further.
	jti := digits + strings.Repeat("a", 38-len(digits)+extra*3/4)
	claims := base64.RawURLEncoding.EncodeToString([]byte(
		`{"iat":1700000000,"exp":1700000600,"iss":"` + fakeAppID + `","jti":"` + jti + `"}`))

	return "ghs_" + fakeAppID + "_" + header + "." + claims + "." + appTokenSignature(n)
}

// appTokenSignature returns the tail of every made-up new-format token: as many base64url characters as the
// 256-byte RSA signature a real token's JWT ends with, spread over the whole base64url alphabet, so the token
// carries the - and the _ a check that only knows alphanumerics refuses (issue #232). The characters are
// invented, not a signature of anything.
func appTokenSignature(n int) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

	var signature strings.Builder
	signature.Grow(342)

	// 7 is coprime with 64, so the whole alphabet, - and _ included, appears in the 342 characters.
	for i := range 342 {
		signature.WriteByte(alphabet[(i*7+n*13)%len(alphabet)])
	}

	return signature.String()
}

// assertNewFormatAppToken fails unless token has the shape of the installation tokens GitHub mints since 2026:
// ghs_<App ID>_ then three dot-separated, non-empty base64url parts, with the - and _ the format brings, and
// about 520 characters long (issue #232).
func assertNewFormatAppToken(t *testing.T, where, token string) {
	t.Helper()

	if len(token) < 500 || len(token) > 1700 {
		t.Fatalf("%s is %d characters long, want 500 to 1700: GitHub's installation tokens are about 520 characters since 2026 (issue #232)", where, len(token))
	}

	body, ok := strings.CutPrefix(token, "ghs_"+fakeAppID+"_")
	if !ok {
		t.Fatalf("%s does not start with ghs_%s_: the new format names the App ID between the prefix and the JWT (issue #232)", where, fakeAppID)
	}

	parts := strings.Split(body, ".")
	if len(parts) != 3 {
		t.Fatalf("%s does not hold a header, claims and signature separated by two dots (issue #232)", where)
	}

	for _, part := range parts {
		if part == "" {
			t.Fatalf("%s holds an empty JWT part (issue #232)", where)
		}

		for _, r := range part {
			if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", r) {
				t.Fatalf("%s holds %q, which base64url does not (issue #232)", where, r)
			}
		}
	}

	if !strings.Contains(body, "-") || !strings.Contains(body, "_") {
		t.Fatalf("%s holds neither a - nor a _ in its JWT: this must be a token a check that only knows alphanumerics refuses (issue #232)", where)
	}
}

// assertOldFormatAppToken fails unless token has the shape GitHub minted before 2026: ghs_ and 36 hexadecimal
// digits, 40 characters (issue #232).
func assertOldFormatAppToken(t *testing.T, where, token string) {
	t.Helper()

	hex, ok := strings.CutPrefix(token, "ghs_")
	if !ok || len(token) != 40 {
		t.Fatalf("%s is %q, want ghs_ and 36 hexadecimal digits, 40 characters: the old format a VM may still hold (issue #232)", where, token)
	}

	for _, r := range hex {
		if !strings.ContainsRune("0123456789abcdef", r) {
			t.Fatalf("%s holds %q, which is not the hexadecimal digit the old format had (issue #232)", where, r)
		}
	}
}

// assertAppTokenFormat fails unless token has the shape of the format the test says it is pinning.
func assertAppTokenFormat(t *testing.T, where, token string, format appTokenFormat) {
	t.Helper()

	if format == oldFormatTokens {
		assertOldFormatAppToken(t, where, token)

		return
	}

	assertNewFormatAppToken(t, where, token)
}

// newFakeGitHub starts the fake API for one test and stops it with the test.
func newFakeGitHub(t *testing.T, public *rsa.PublicKey) *fakeGitHub {
	t.Helper()

	f := &fakeGitHub{
		appID:          fakeAppID,
		installationID: "77889900",
		slug:           "shift2eu-agents",
		botUserID:      987654321,
		public:         public,
	}

	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)

	f.url = server.URL

	return f
}

func (f *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	f.record(r)

	// GitHub answers GET /users/<slug>[bot] only for an installation token: an App's JWT is refused there,
	// and a call without any authorization is refused too (PRD #161 milestone 1 second review, item 4).
	// Every other call is the App's, with its JWT.
	f.mu.Lock()
	slug := f.slug
	f.mu.Unlock()

	if r.Method == http.MethodGet && r.URL.Path == "/users/"+slug+"[bot]" {
		f.serveBotUser(w, r)

		return
	}

	jwt, err := f.checkJWT(r)
	if err != nil {
		f.complain(err.Error())
		writeUnauthorized(w, "Bad credentials")

		return
	}

	f.mu.Lock()
	refuse := f.status
	f.jwts = append(f.jwts, jwt)
	f.mu.Unlock()

	if refuse != 0 && r.Method == http.MethodPost {
		http.Error(w, `{"message":"Bad credentials"}`, refuse)

		return
	}

	if failure, failed := f.takeFailure(&f.failures, r.Method == http.MethodPost); failed {
		f.answerFailure(w, failure)

		return
	}

	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/app/installations/"+f.installationID+"/access_tokens":
		f.mint(w)
	case r.Method == http.MethodGet && r.URL.Path == "/app":
		writeJSON(w, map[string]string{"slug": f.slug, "id": f.appID})
	default:
		http.NotFound(w, r)
	}
}

// record notes one request: its method and path, the Accept header and, for a POST, its path in the posts.
func (f *fakeGitHub) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	f.accepts = append(f.accepts, r.Header.Get("Accept"))

	if r.Method == http.MethodPost {
		f.posts = append(f.posts, r.URL.Path)
		f.postsAt = append(f.postsAt, time.Now())
	}
}

// serveBotUser answers GET /users/<slug>[bot]: it accepts an installation token the fake API minted, and the
// App's JWT only when a test left the fake API lenient, which GitHub does not. A request without any
// authorization is refused either way.
func (f *fakeGitHub) serveBotUser(w http.ResponseWriter, r *http.Request) {
	bearer, ok := bearerOf(r)
	if !ok {
		f.complain("a request to /users carries no Bearer authorization: the bot user is looked up with the installation token, never without one")
		writeUnauthorized(w, "Bad credentials")

		return
	}

	f.mu.Lock()
	minted := slices.Contains(f.tokens, bearer)
	strict := f.jwtRefusedOnUsers
	f.mu.Unlock()

	if !minted {
		if _, err := verifyJWT(bearer, f.public); err == nil && !strict {
			// Lenient, for the tests whose subject is another behaviour of the mint: GitHub refuses the App's
			// JWT here, and refuseJWTOnUsers makes the fake API do the same (second review, item 4).
			f.mu.Lock()
			f.jwts = append(f.jwts, bearer)
			f.mu.Unlock()
		} else if err == nil {
			f.complain("a request to /users carries the App's JWT, which GitHub does not accept there: mint the installation token first, then look the bot user up with it")
			writeUnauthorized(w, "Bad credentials")

			return
		} else {
			f.complain("a request to /users carries neither the App's JWT nor an installation token this fake API minted")
			writeUnauthorized(w, "Bad credentials")

			return
		}
	}

	if failure, failed := f.takeFailure(&f.lookupFailures, true); failed {
		f.answerFailure(w, failure)

		return
	}

	f.mu.Lock()
	refuse := f.lookupStatus
	f.mu.Unlock()

	if refuse != 0 {
		http.Error(w, `{"message":"Not Found"}`, refuse)

		return
	}

	f.mu.Lock()
	f.lookups++
	login := f.slug + "[bot]"
	f.mu.Unlock()

	writeJSON(w, map[string]any{"id": f.botUserID, "login": login})
}

// setSlug makes the fake API answer GET /app and GET /users/<slug>[bot] with slug, so a test can pin what the
// scripts make of a slug that is not the App's ordinary one (issue #241). It is called before the first request,
// and the server reads the slug under the same mutex.
func (f *fakeGitHub) setSlug(slug string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.slug = slug
}

// bearerOf returns the Bearer value of a request's Authorization header.
func bearerOf(r *http.Request) (string, bool) {
	const prefix = "Bearer "

	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, prefix) {
		return "", false
	}

	return strings.TrimPrefix(header, prefix), true
}

// checkJWT returns the Bearer value of r after verifying it is the App's JWT. Its errors never hold the JWT.
func (f *fakeGitHub) checkJWT(r *http.Request) (string, error) {
	raw, ok := bearerOf(r)
	if !ok {
		return "", errors.New("a request of the App carries no Bearer authorization")
	}

	claims, err := verifyJWT(raw, f.public)
	if err != nil {
		return "", err
	}

	if claims.iss != f.appID {
		return "", errors.New("the JWT's iss is not the App ID")
	}

	return raw, nil
}

// complain notes what was wrong with a request, so a test can report it without the request's secret.
func (f *fakeGitHub) complain(complaint string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.complaints = append(f.complaints, complaint)
}

// takeFailure returns the failure the next eligible request must get, consuming it.
func (f *fakeGitHub) takeFailure(failures *[]requestFailure, eligible bool) (requestFailure, bool) {
	if !eligible {
		return requestFailure{}, false
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if len(*failures) == 0 {
		return requestFailure{}, false
	}

	failure := (*failures)[0]
	*failures = (*failures)[1:]

	return failure, true
}

// answerFailure answers one request with a failure instead of the fake API's own answer.
func (f *fakeGitHub) answerFailure(w http.ResponseWriter, failure requestFailure) {
	if failure.drop {
		dropConnection(w)

		return
	}

	for name, value := range failure.headers {
		w.Header().Set(name, value)
	}

	body := failure.body
	if body == "" {
		body = `{"message":"GitHub is having trouble"}`
	}

	http.Error(w, body, failure.status)
}

// writeUnauthorized answers one request with a 401 and a message, the way GitHub refuses bad credentials.
func writeUnauthorized(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)

	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}

// refuseJWTOnUsers makes GET /users/<slug>[bot] refuse the App's JWT, as GitHub does, so only the installation
// token the mint just got can read the bot user (second review, item 4).
func (f *fakeGitHub) refuseJWTOnUsers() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.jwtRefusedOnUsers = true
}

// failNextMints makes the next count access_tokens requests answer status instead of minting: the transient
// failure a long-lived refresh must survive (PRD #161 milestone 1 review, item 1).
func (f *fakeGitHub) failNextMints(status, count int) {
	f.failNextMintsWith(status, "", nil, count)
}

// failNextMintsWith makes the next count access_tokens requests answer status, with body and headers, instead
// of minting: a rate limit is a 403 whose body or headers say so (PRD #161 milestone 1 second review, item 4).
func (f *fakeGitHub) failNextMintsWith(status int, body string, headers map[string]string, count int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for range count {
		f.failures = append(f.failures, requestFailure{status: status, body: body, headers: headers})
	}
}

// failNextMintsWithRateLimit makes the next count access_tokens requests answer a 403 that is GitHub's rate
// limit: no request left (X-RateLimit-Remaining: 0) until reset as Unix seconds when that is not 0, and try
// again after retryAfter seconds when that is not 0 - the two waits a refresh must honour (third review,
// item 2).
func (f *fakeGitHub) failNextMintsWithRateLimit(retryAfter, reset int64, count int) {
	headers := map[string]string{}

	if retryAfter > 0 {
		headers["Retry-After"] = strconv.FormatInt(retryAfter, 10)
	}

	if reset > 0 {
		headers["X-RateLimit-Remaining"] = "0"
		headers["X-RateLimit-Reset"] = strconv.FormatInt(reset, 10)
	}

	f.failNextMintsWith(http.StatusForbidden,
		`{"message":"API rate limit exceeded for this installation token"}`, headers, count)
}

// failNextUserLookups makes the next count bot user lookups answer status instead of the bot user: the lookup
// that follows a mint whose token was already written into the VM (third review, item 3).
func (f *fakeGitHub) failNextUserLookups(status, count int) {
	f.failNextUserLookupsWith(status, "", nil, count)
}

// refuseUserLookupsWith makes every bot user lookup answer status instead of the bot user, so a test can pin
// what the refresh does when no retry can fix the lookup (third review, item 3).
func (f *fakeGitHub) refuseUserLookupsWith(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.lookupStatus = status
}

// failNextUserLookupsWith makes the next count bot user lookups answer status, with body and headers, instead
// of the bot user: a rate limit at the lookup must not stop the refresh either (item 4).
func (f *fakeGitHub) failNextUserLookupsWith(status int, body string, headers map[string]string, count int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for range count {
		f.lookupFailures = append(f.lookupFailures, requestFailure{status: status, body: body, headers: headers})
	}
}

// dropNextMints makes the next count access_tokens requests answer by closing the connection, which curl sees
// as status 000, the way a Mac that went to sleep or a network that went away shows up.
func (f *fakeGitHub) dropNextMints(count int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for range count {
		f.failures = append(f.failures, requestFailure{drop: true})
	}
}

// setTokenLifetime makes the tokens the fake API mints last d, so a test can pin that the expiry written into
// the VM follows GitHub's own expires_at as well as the local hour.
func (f *fakeGitHub) setTokenLifetime(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.lifetime = d
}

// dropConnection answers a request by closing the connection with no reply at all.
func dropConnection(w http.ResponseWriter) {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, `{"message":"cannot drop the connection"}`, http.StatusInternalServerError)

		return
	}

	conn, _, err := hijacker.Hijack()
	if err != nil {
		http.Error(w, `{"message":"cannot drop the connection"}`, http.StatusInternalServerError)

		return
	}

	_ = conn.Close()
}

// mint answers one access_tokens request with a new token, valid for the fake API's lifetime (an hour by
// default, as GitHub mints them), in the format GitHub answers with now unless a test pins the old one (issue
// #232).
func (f *fakeGitHub) mint(w http.ResponseWriter) {
	f.mu.Lock()

	lifetime := f.lifetime
	if lifetime == 0 {
		lifetime = time.Hour
	}

	expiresAt := time.Now().Add(lifetime).Unix()
	token := f.nextTokenLocked()
	f.tokens = append(f.tokens, token)
	f.expiresAt = append(f.expiresAt, expiresAt)
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)

	_ = json.NewEncoder(w).Encode(map[string]string{
		"token":      token,
		"expires_at": time.Unix(expiresAt, 0).UTC().Format(time.RFC3339),
	})
}

// nextTokenLocked is the token the next access_tokens answer carries: the one a test forced, or one of the
// fake API's own shapes in f.format. It is called with the fake API's mutex held.
func (f *fakeGitHub) nextTokenLocked() string {
	if len(f.answerTokens) > 0 {
		token := f.answerTokens[0]
		f.answerTokens = f.answerTokens[1:]

		return token
	}

	if f.format == oldFormatTokens {
		return oldFormatAppToken(len(f.tokens) + 1)
	}

	return newFormatAppToken(len(f.tokens) + 1)
}

// mintNewFormatTokens makes the fake API mint tokens in the format GitHub answers with now: ghs_<App ID>_<JWT>,
// about 520 characters. It is the default, and a test that pins the format says so (issue #232).
func (f *fakeGitHub) mintNewFormatTokens() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.format = newFormatTokens
}

// mintOldFormatTokens makes the fake API mint tokens in the format GitHub used before 2026: ghs_ plus 36
// hexadecimal digits, 40 characters, which the scripts must keep accepting in a VM that holds one (issue #232).
func (f *fakeGitHub) mintOldFormatTokens() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.format = oldFormatTokens
}

// answerMintsWith makes the next mints answer with tokens, in order, instead of one of the fake API's own
// shapes: a value GitHub must never hand out, which the scripts refuse (issue #232).
func (f *fakeGitHub) answerMintsWith(tokens ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.answerTokens = append(f.answerTokens, tokens...)
}

// writeJSON answers one request with body. The fake API's own answers are small and fixed, so a write
// error has no one to tell: the request's test sees a missing field instead.
func writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(body)
}

// refuseMintsWith makes every access_tokens request answer status instead of minting, so a test can pin what
// the script does when GitHub refuses a token.
func (f *fakeGitHub) refuseMintsWith(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.status = status
}

// minted returns the tokens the fake API handed out, in order.
func (f *fakeGitHub) minted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.tokens)
}

// expiryOf returns the expires_at of the n-th token, in Unix seconds.
func (f *fakeGitHub) expiryOf(n int) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.expiresAt[n]
}

// posted returns the path of every POST the fake API saw.
func (f *fakeGitHub) posted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.posts)
}

// postTimes returns when each POST the fake API saw arrived, in request order, so a test can pin how long the
// refresh waited before it tried again (third review, item 2).
func (f *fakeGitHub) postTimes() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.postsAt)
}

// accepted returns the Accept header of every request, in request order.
func (f *fakeGitHub) accepted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.accepts)
}

// bearerTokens returns the JWT of every request the fake API accepted, for the leak assertions.
func (f *fakeGitHub) bearerTokens() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.jwts)
}

// recordedComplaints returns why the fake API refused a request, without the request's secret.
func (f *fakeGitHub) recordedComplaints() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.complaints)
}

// botUserLookups returns how many bot user lookups the fake API answered with the bot user: the ones that
// carried an installation token it minted (PRD #161 milestone 1 second review, item 4).
func (f *fakeGitHub) botUserLookups() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.lookups
}

// requestOrder returns "<method> <path>" of every request the fake API saw, in request order.
func (f *fakeGitHub) requestOrder() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.requests)
}

// jwtClaims are the claims dev/agents-app-token.sh must set (design: iat = now-60, exp = now+540, iss = the
// App ID).
type jwtClaims struct {
	iss string
	iat int64
	exp int64
}

// verifyJWT checks a compact JWS of the shape GitHub requires of an App: three dot-separated base64url
// parts, an RS256 header, and a signature over the first two parts made with the App's private key. Its
// errors never hold the JWT.
func verifyJWT(raw string, public *rsa.PublicKey) (jwtClaims, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return jwtClaims{}, errors.New("the JWT does not consist of three dot-separated parts")
	}

	header, err := jwtPart(parts[0])
	if err != nil {
		return jwtClaims{}, fmt.Errorf("the JWT's header is not base64url: %w", err)
	}

	var head struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(header, &head); err != nil {
		return jwtClaims{}, fmt.Errorf("the JWT's header is not JSON: %w", err)
	}

	if head.Alg != "RS256" {
		return jwtClaims{}, errors.New("the JWT's alg is not RS256")
	}

	claimsPart, err := jwtPart(parts[1])
	if err != nil {
		return jwtClaims{}, fmt.Errorf("the JWT's claims are not base64url: %w", err)
	}

	var claims struct {
		Iss string `json:"iss"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(claimsPart, &claims); err != nil {
		return jwtClaims{}, fmt.Errorf("the JWT's claims are not JSON: %w", err)
	}

	if claims.Exp <= claims.Iat || claims.Exp-claims.Iat > 600 {
		return jwtClaims{}, fmt.Errorf("the JWT's exp - iat is %d seconds, which is neither positive nor at most 600", claims.Exp-claims.Iat)
	}

	signature, err := jwtPart(parts[2])
	if err != nil {
		return jwtClaims{}, fmt.Errorf("the JWT's signature is not base64url: %w", err)
	}

	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(public, crypto.SHA256, digest[:], signature); err != nil {
		return jwtClaims{}, errors.New("the JWT's signature does not verify with the public half of the invented key")
	}

	return jwtClaims{iss: claims.Iss, iat: claims.Iat, exp: claims.Exp}, nil
}

// jwtPart decodes one part of a JWT, padded or not.
func jwtPart(raw string) ([]byte, error) {
	if decoded, err := base64.RawURLEncoding.DecodeString(raw); err == nil {
		return decoded, nil
	}

	return base64.URLEncoding.DecodeString(raw)
}

// waitFor polls cond until it holds or timeout passes.
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()

	if !poll(timeout, cond) {
		t.Fatalf("timed out after %s waiting for %s", timeout, what)
	}
}

// poll polls cond until it holds or timeout passes, and reports whether it held: waitFor for a test that
// says more than waitFor's message when it times out.
func poll(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}

		time.Sleep(25 * time.Millisecond)
	}

	return false
}

// describeTree lists every entry under root, one per line with its type, and the content of each regular
// file up to a line: a failure message's view of a small directory such as the refresh's lock.
func describeTree(root string) string {
	var lines []string

	tree := os.DirFS(root)

	err := fs.WalkDir(tree, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			lines = append(lines, fmt.Sprintf("%s: %v", path, err))

			return nil
		}

		line := fmt.Sprintf("%s %s", entry.Type(), path)

		if entry.Type().IsRegular() {
			body, readErr := fs.ReadFile(tree, path)
			if readErr != nil {
				line += fmt.Sprintf(" (cannot read: %v)", readErr)
			} else {
				line += fmt.Sprintf(" = %q", strings.SplitN(string(body), "\n", 2)[0])
			}
		}

		lines = append(lines, line)

		return nil
	})
	if err != nil {
		lines = append(lines, fmt.Sprintf("walk %s: %v", root, err))
	}

	return strings.Join(lines, "\n")
}

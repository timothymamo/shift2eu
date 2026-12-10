// Helpers shared by the devenv tests: reading the repository's files, running a script of dev/ or make in a
// sandbox of its own, and the recording shims that let a test prove what a script ran. Every run gets an
// environment of the test's own, never the test process's, so no real credential of the machine can reach a
// script (CLAUDE.md rule 3), and no test reaches a real API.
//
// The VM and host tooling these helpers once also served (the agents App's token plumbing, the Lima template, the
// host targets) moved to agents-host, the repository the VM is built from (issue #916).
package devenv_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// moduleRoot is the repository root, from the package directory the tests run in.
const moduleRoot = "../.."

// makefilePath is the Makefile, relative to the repository root.
const makefilePath = "Makefile"

// makeSourcePaths are the files make reads for the Makefile, relative to the repository root: the Makefile and
// the mk/ files it includes (docs/adr/0057), in the order it includes them. A test that pins a target reads all of
// them, since a target may live in any.
var makeSourcePaths = []string{makefilePath, "mk/shift2eu.mk", "mk/lang.mk", "mk/gate-check.mk"}

// readMakeSources returns the Makefile and the mk/ files it includes, joined in include order, so a test scans
// every target and recipe make reads. It fails when one of them is missing, and when the Makefile no longer
// includes one of the mk/ files, so the list cannot drift from what make reads. The Makefile includes them by its
// own directory, $(MAKEFILE_DIR)mk/..., so make finds them however it found the Makefile (issue #918).
func readMakeSources(t *testing.T) string {
	t.Helper()

	makefile := readRepoFile(t, makefilePath)

	var joined strings.Builder

	for _, rel := range makeSourcePaths {
		if rel != makefilePath && !regexp.MustCompile(`(?m)^include \$\(MAKEFILE_DIR\)`+regexp.QuoteMeta(rel)+`$`).MatchString(makefile) {
			t.Fatalf("the Makefile does not include %s: update makeSourcePaths with what the Makefile includes", rel)
		}

		joined.WriteString(readRepoFile(t, rel))
		joined.WriteString("\n")
	}

	return joined.String()
}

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
// machine has none.
func realTool(t *testing.T, name string) string {
	t.Helper()

	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not installed: the script under test needs it", name)
	}

	return path
}

// sandboxRootPattern names the directory one sandbox lives in.
const sandboxRootPattern = "shift2eu-devenv-sandbox-"

// newSandboxRoot creates the directory one sandbox lives in and removes it with the test, as t.TempDir does. It is
// not t.TempDir, which names the directory after the test and so keeps whatever a test name holds (a space, a
// comma, a tilde, a percent) in every path the sandbox hands a script or make.
func newSandboxRoot(t *testing.T) string {
	t.Helper()

	root, err := os.MkdirTemp("", sandboxRootPattern) //nolint:usetesting // t.TempDir names its directory after the test, which puts the test name's characters in every path of the sandbox
	if err != nil {
		t.Fatalf("create the sandbox root: %v", err)
	}

	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove the sandbox root %s: %v", root, err)
		}
	})

	return root
}

// sandbox is one throwaway environment for a run of a script of dev/.
type sandbox struct {
	root     string // the directory holding everything, from newSandboxRoot()
	hostHome string // HOME of the process that runs the script, and its working directory
	binDir   string // first on PATH: the recording curl and openssl, and a test's own stand-ins
	argvLog  string // one tool=<name> line and one arg=<arg> line per shimmed call
}

// newSandbox builds a sandbox with the recording curl and openssl, and removes it with the test.
func newSandbox(t *testing.T) *sandbox {
	t.Helper()

	root := newSandboxRoot(t)
	sb := &sandbox{
		root:     root,
		hostHome: filepath.Join(root, "host-home"),
		binDir:   filepath.Join(root, "bin"),
		argvLog:  filepath.Join(root, "argv.log"),
	}

	for _, dir := range []string{sb.hostHome, sb.binDir, filepath.Join(root, "tmp")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}

	for _, tool := range []string{"curl", "openssl"} {
		sb.writeRecordingShim(t, tool)
	}

	return sb
}

// baseEnv is the environment one run of a script gets: only the variables the scripts may read, never the
// test process's own, so no real credential of the machine can reach the script (CLAUDE.md rule 3).
func (sb *sandbox) baseEnv() map[string]string {
	return map[string]string{
		"PATH":                   sb.binDir + ":/usr/local/bin:/usr/bin:/bin",
		"HOME":                   sb.hostHome,
		"TMPDIR":                 filepath.Join(sb.root, "tmp"),
		"SHIFT2EU_TEST_ARGV_LOG": sb.argvLog,
	}
}

// argvLogText is what the recording shims have logged so far.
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

// recordingShim records the argv of the real tool it runs, so a test can prove no secret reaches a command line.
const recordingShim = `#!/bin/sh
# Records the argv of the real %[1]s it runs, so a test can prove no secret reaches a command line.
{
  printf 'tool=%[1]s\n'
  for a in "$@"; do printf 'arg=%%s\n' "$a"; done
} >> "${SHIFT2EU_TEST_ARGV_LOG:?set SHIFT2EU_TEST_ARGV_LOG}"
exec %[2]s "$@"
`

// recordingCurlShim is the recording stand-in for curl. It logs its argv, and it refuses any URL that is not on
// this machine: no devenv test may reach a real API. The URL reaches curl on its standard input, so the shim reads
// it there and hands it on from a shell variable.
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
  echo 'the devenv tests refuse to reach any URL but a fake API on this machine' >&2
  exit 7
fi
printf '%%s\n' "${cfg}" | %s "$@"
`

// writeRecordingShim puts a recording stand-in for the real tool name first on the sandbox's PATH.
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
			t.Errorf("%s holds the %s; it must never appear there (CLAUDE.md rule 3)", where, s.kind)
		}
	}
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

// makeRecipes returns the recipe of every target body declares, keyed by the target's name: the tab-indented
// lines after its declaration, up to the next declaration, without the commented ones.
func makeRecipes(t *testing.T, body string) map[string]string {
	t.Helper()

	declaration := regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*)\s*:(.*)$`)

	recipes := map[string]string{}
	current := ""

	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)

		switch {
		case strings.HasPrefix(line, "\t"):
			if current != "" && !strings.HasPrefix(trimmed, "#") {
				recipes[current] += line + "\n"
			}
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			// A blank line or a comment between a target's lines leaves it the target it belongs to.
		default:
			match := declaration.FindStringSubmatch(line)
			current = ""

			// A ':=' or '::=' assignment is a variable, not a target.
			if match != nil && !strings.HasPrefix(match[2], "=") {
				current = match[1]
			}
		}
	}

	return recipes
}

// runMake runs make in the repository root with args and env alone, never the test process's own
// environment.
func runMake(t *testing.T, args []string, env map[string]string) (string, string, error) {
	t.Helper()

	root, err := filepath.Abs(moduleRoot)
	if err != nil {
		t.Fatalf("resolve the repository root: %v", err)
	}

	return runMakeIn(t, root, args, env)
}

// runMakeIn runs make in dir with args and env alone, never the test process's own environment. It runs make
// through runBounded with makeRunBound, and fails the test on every error makeRunFailure counts as a failure of
// the run: a test that expects a refusal, a non-zero exit, only checks err != nil, and would otherwise pass on a
// make that was killed, that exited 0 but left a grandchild holding its pipes past the wait delay, or that never
// started (issue #512). It returns err unchanged otherwise: nil, or make's own *exec.ExitError, which the tests
// assert on.
func runMakeIn(t *testing.T, dir string, args []string, env map[string]string) (string, string, error) {
	t.Helper()

	cmd := exec.Command(makeProgram(t), append([]string{"-C", dir, "--no-print-directory"}, args...)...)
	cmd.Env = envList(env)
	cmd.Dir = dir

	stdout, stderr, err := runBounded(cmd, makeRunBound)
	if failure := makeRunFailure(err); failure != nil {
		t.Fatalf("make %v in %s: %v\nstdout:\n%s\nstderr:\n%s", args, dir, failure, stdout, stderr)
	}

	return stdout, stderr, err
}

// makeRunFailure is nil when err is make's own result, nil or an error errors.As-matching *exec.ExitError (make
// exited non-zero), and otherwise an error wrapping err that says the run itself failed: the bound's timeout
// (errCommandTimedOut), the wait delay's exec.ErrWaitDelay, a make that never started. None of those is a
// verdict on the recipe (issue #512).
func makeRunFailure(err error) error {
	if err == nil {
		return nil
	}

	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil
	}

	return fmt.Errorf("the make run failed, so its result is no verdict of make's on the recipe: %w", err)
}

// makeRunBound is how long runMakeIn lets one make run before it kills it and fails the test. One run takes
// about 14 ms on Linux and about 0.5 s on the 3-vCPU macOS runner of CI's make-381 job; the bound leaves room for
// a runner that hundreds of parallel subtests keep busy, and still names the blocked make long before go test's
// package timeout would, which names nothing (issue #512).
const makeRunBound = 2 * time.Minute

// makeEnv is the environment make runs with in a test: a PATH of the machine's own and a temporary HOME, so
// the Makefile's $(shell git ...) reads nothing of the maintainer's, and extra on top.
func makeEnv(t *testing.T, extra map[string]string) map[string]string {
	t.Helper()

	env := map[string]string{
		"PATH": "/usr/local/bin:/usr/bin:/bin",
		"HOME": t.TempDir(),
	}

	for name, value := range extra {
		env[name] = value
	}

	return env
}

// makeVariable returns the value a substitution assignment in the Makefile gives name.
func makeVariable(body, name string) (string, bool) {
	match := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `\s*[?:]?=\s*(.*)$`).FindStringSubmatch(body)
	if match == nil {
		return "", false
	}

	return strings.TrimSpace(match[1]), true
}

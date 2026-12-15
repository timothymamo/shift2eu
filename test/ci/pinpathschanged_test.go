// Pins .github/scripts/pin-paths-changed.sh, the shared decision step of the
// cosign pin check and the OpenTofu pin checks (issue #1011).
//
// The script's contract, run with path patterns as its arguments and
// GITHUB_EVENT_NAME, GITHUB_EVENT_PATH and GITHUB_OUTPUT in the environment, the
// current directory inside a git checkout:
//
//   - It takes one or more path patterns. A * in a pattern matches across /, as
//     bash's [[ $path == $pattern ]] and case patterns do, so dir/* covers
//     nested files too. No argument fails non-zero.
//   - It writes exactly one line, pin=true or pin=false, to the file
//     GITHUB_OUTPUT names, and exits 0; on a failure it exits non-zero.
//   - It writes pin=false only when GITHUB_EVENT_NAME is exactly pull_request,
//     HEAD is a merge commit with exactly two parents whose second parent is the
//     event file's .pull_request.head.sha, and the diff HEAD^1..HEAD with
//     renames not detected succeeded and lists no path matching a pattern.
//   - It writes pin=true for every other event (push, schedule,
//     workflow_dispatch, pull_request_target, unset or empty
//     GITHUB_EVENT_NAME), for a HEAD that is no merge commit with one parent,
//     for parents in the wrong order, and for any changed path that matches a
//     pattern - a renamed-away pinned path (the old path counts), a deleted
//     pinned path, a nested path under a dir/* pattern, and a name holding a
//     space or a newline included.
//   - It fails non-zero, writing no pin=false, on a pull_request whose event
//     file is missing, is not JSON or names no head sha (an empty string
//     included), on a git diff that fails, and when GITHUB_OUTPUT is unset or
//     empty.
//   - No line of its stdout or stderr starts with ::, a workflow command,
//     whatever a changed path holds.
//
// Each case builds its own repository below its t.TempDir(): a base commit, a
// head commit on a branch and a git merge --no-ff merge commit whose second
// parent is the head, or a head commit alone or a merge whose parents are
// reversed. git and the script run in an environment the harness builds for the
// case alone - HOME and TMPDIR in the temporary directory, the system and
// global git configuration off, LANG and LC_ALL as C - so no setting or
// credential of the developing machine's reaches a commit or a run.
//
// The script is executable and starts with a #! line, because the workflows run
// it directly. The test needs bash, git and jq, and no network.
package ci_test

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	// pinPathsScript is the decision script under test, run through bash.
	pinPathsScript = ".github/scripts/pin-paths-changed.sh"

	// The variables the workflow hands the script; it reads no other.
	pinPathsEventNameEnv = "GITHUB_EVENT_NAME"
	pinPathsEventPathEnv = "GITHUB_EVENT_PATH"
	pinPathsOutputEnv    = "GITHUB_OUTPUT"

	// pinPathsMainBranch is the fixture's base branch, and pinPathsHeadBranch the
	// branch holding the head commit the merge commit's second parent names.
	pinPathsMainBranch = "main"
	pinPathsHeadBranch = "pr"
)

// pinPathsPatterns are the path patterns most cases pass to the script: an exact
// file, a directory wildcard that must cross /, and a file that only exists once
// a case adds it.
var pinPathsPatterns = []string{"pinned/one.txt", "dir/*", "dev/tool.sh"}

// pinPathsBaseFiles are the files the base commit holds at slash-separated paths.
var pinPathsBaseFiles = map[string]string{
	"README.md":        "# A repository fixture for the pin-paths check.\n",
	"pinned/one.txt":   "a pinned file\n",
	"dir/existing.txt": "a file under the wildcard directory\n",
	"other/x.txt":      "an unrelated file\n",
}

// pinPathsGitEnv is what a case's git commands and the script run with besides
// the harness's PATH, HOME, LANG, LC_ALL and TMPDIR: no system configuration
// and an empty global one, so no setting or hook of the developer's can change
// a commit, and an identity that names no developer.
var pinPathsGitEnv = map[string]string{
	"GIT_CONFIG_NOSYSTEM": "1",
	"GIT_CONFIG_GLOBAL":   os.DevNull,
	"GIT_AUTHOR_NAME":     "shift2eu pin-paths test",
	"GIT_AUTHOR_EMAIL":    "pin-paths@example.com",
	"GIT_COMMITTER_NAME":  "shift2eu pin-paths test",
	"GIT_COMMITTER_EMAIL": "pin-paths@example.com",
	"GIT_TERMINAL_PROMPT": "0",
}

// pinPathsChange is the change a case's head commit makes in repo, whose git
// commands run with env.
type pinPathsChange func(t *testing.T, repo string, env []string)

// pinPathsCase is one run of the script: the head commit's change, the
// repository shape, the environment and what the run must do.
type pinPathsCase struct {
	name string
	// change makes the head commit's change; nil commits no change at all.
	change pinPathsChange
	// patterns are the script's arguments; nil means pinPathsPatterns.
	patterns []string
	// noArgs runs the script with no path pattern at all.
	noArgs bool
	// headNotMerge leaves HEAD at the head commit, a commit with one parent.
	headNotMerge bool
	// reverseParents gives the merge commit the head first and the base second.
	reverseParents bool
	// octopusParents gives the merge commit a third parent, after the base and
	// the head, as an octopus merge does.
	octopusParents bool
	// divergedMain advances main after the pull request forks, on a pinned path,
	// before main merges the pull request. The diff HEAD^1..HEAD then holds only
	// the pull request's own change, while HEAD^1..HEAD^2 would hold main's.
	divergedMain bool
	// gitDiffFails puts a git wrapper first on PATH that exits 1 with no output
	// on diff and runs the real git for every other subcommand.
	gitDiffFails bool
	// eventName is GITHUB_EVENT_NAME; empty means pull_request unless eventUnset
	// or eventEmpty says otherwise.
	eventName  string
	eventUnset bool
	eventEmpty bool
	// eventFileMissing leaves no file at GITHUB_EVENT_PATH.
	eventFileMissing bool
	// eventFileNoHead writes an event file with no .pull_request.head.sha.
	eventFileNoHead bool
	// eventFileEmptyHeadSha writes an event file whose .pull_request.head.sha is
	// the empty string, and eventFileNotJSON one that holds no JSON at all.
	eventFileEmptyHeadSha bool
	eventFileNotJSON      bool
	// outputUnset leaves GITHUB_OUTPUT out of the environment and outputEmpty
	// sets it to the empty string: both must fail.
	outputUnset bool
	outputEmpty bool
	// wantExitZero says the run must exit 0; wantPin is then the one line it
	// writes to GITHUB_OUTPUT, either "true" or "false".
	wantExitZero bool
	wantPin      string
}

// TestPinPathsChangedScriptDecidesWhetherThePinsChanged runs the script's cases
// against repositories the test builds.
func TestPinPathsChangedScriptDecidesWhetherThePinsChanged(t *testing.T) {
	t.Parallel()

	for _, tool := range []string{"bash", "git", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH: %s needs it", tool, pinPathsScript)
		}
	}

	for _, tc := range pinPathsCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			runPinPathsCase(t, tc)
		})
	}
}

// pinPathsCases returns the cases, in the order the contract above lists them.
func pinPathsCases() []pinPathsCase {
	change := func(path, content string) pinPathsChange {
		return func(t *testing.T, repo string, _ []string) {
			t.Helper()

			pinPathsWrite(t, repo, path, content)
		}
	}

	// changeFiles writes each path, content pair in order in one head commit.
	changeFiles := func(pairs ...string) pinPathsChange {
		return func(t *testing.T, repo string, _ []string) {
			t.Helper()

			for i := 0; i+1 < len(pairs); i += 2 {
				pinPathsWrite(t, repo, pairs[i], pairs[i+1])
			}
		}
	}

	return []pinPathsCase{
		{
			name:         "a pull request changing nothing",
			wantExitZero: true,
			wantPin:      "false",
		},
		{
			name:         "a pull request changing an unrelated path",
			change:       change("README.md", "# A changed README.\n"),
			wantExitZero: true,
			wantPin:      "false",
		},
		{
			name:         "a pull request changing a pinned file",
			change:       change("pinned/one.txt", "changed\n"),
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a pull request changing a file matching the wildcard directory",
			change:       change("dir/existing.txt", "changed\n"),
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a pull request adding a nested file under the wildcard directory",
			change:       change("dir/a/b/c.txt", "nested\n"),
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a pull request adding a file whose name holds a space under the wildcard directory",
			change:       change("dir/with space.txt", "space\n"),
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name: "a pull request adding a file whose name holds a newline and a workflow command",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()

				pinPathsWrite(t, repo, "dir/evil\n::error::injected", "newline\n")
			},
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:   "a pull request adding a path with a newline whose lines would match as patterns",
			change: change("evil\ndir/nested.txt", "newline\n"),
			// The whole path matches no pattern; splitting it at the newline would
			// make dir/nested.txt match dir/*.
			wantExitZero: true,
			wantPin:      "false",
		},
		{
			name: "a pull request changing unrelated paths before and after a pinned file",
			change: changeFiles(
				"a.txt", "before\n",
				"pinned/one.txt", "changed\n",
				"zzz.txt", "after\n",
			),
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name: "a pull request changing a pinned file first among several paths",
			change: changeFiles(
				"pinned/one.txt", "changed\n",
				"zzz.txt", "after\n",
			),
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name: "a pull request changing a pinned file last among several paths",
			change: changeFiles(
				"a.txt", "before\n",
				"pinned/one.txt", "changed\n",
			),
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name: "a pull request renaming a pinned file away",
			change: func(t *testing.T, repo string, env []string) {
				t.Helper()

				pinPathsGit(t, env, repo, "mv", "pinned/one.txt", "moved.txt")
			},
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name: "a pull request deleting a pinned file",
			change: func(t *testing.T, repo string, _ []string) {
				t.Helper()

				if err := os.Remove(filepath.Join(repo, "pinned/one.txt")); err != nil {
					t.Fatalf("remove pinned/one.txt: %v", err)
				}
			},
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a pull request adding a file matching an exact pattern",
			change:       change("dev/tool.sh", "#!/bin/sh\n"),
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a push event changing nothing",
			eventName:    "push",
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a schedule event changing nothing",
			eventName:    "schedule",
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a workflow_dispatch event changing nothing",
			eventName:    "workflow_dispatch",
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a pull_request_target event changing nothing",
			eventName:    "pull_request_target",
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "an unset event changing nothing",
			eventUnset:   true,
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "an empty event changing nothing",
			eventEmpty:   true,
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:         "a pull request whose HEAD is not a merge commit",
			headNotMerge: true,
			wantExitZero: true,
			wantPin:      "true",
		},
		{
			name:           "a pull request whose merge commit has its parents in the wrong order",
			reverseParents: true,
			wantExitZero:   true,
			wantPin:        "true",
		},
		{
			name:           "a pull request whose HEAD is an octopus merge with three parents",
			octopusParents: true,
			change:         change("pinned/one.txt", "changed\n"),
			wantExitZero:   true,
			wantPin:        "true",
		},
		{
			name:         "a pull request whose main changed a pinned path after the fork",
			divergedMain: true,
			change:       change("README.md", "# An unrelated change.\n"),
			wantExitZero: true,
			wantPin:      "false",
		},
		{
			name:         "a pull request whose git diff fails",
			change:       change("pinned/one.txt", "changed\n"),
			gitDiffFails: true,
		},
		{
			name:   "no path pattern at all",
			noArgs: true,
		},
		{
			name:             "a pull request whose event file is missing",
			eventFileMissing: true,
		},
		{
			name:            "a pull request whose event file names no head sha",
			eventFileNoHead: true,
		},
		{
			name:                  "a pull request whose event file names an empty head sha",
			eventFileEmptyHeadSha: true,
		},
		{
			name:             "a pull request whose event file is not JSON",
			eventFileNotJSON: true,
		},
		{
			name:        "no GITHUB_OUTPUT in the environment",
			outputUnset: true,
		},
		{
			name:        "an empty GITHUB_OUTPUT",
			outputEmpty: true,
		},
	}
}

// runPinPathsCase stages one case in a temporary repository, runs the script
// and checks what it did.
func runPinPathsCase(t *testing.T, tc pinPathsCase) {
	t.Helper()

	base := t.TempDir()
	repo := filepath.Join(base, "repo")

	dirs := childDirs{
		bin:  filepath.Join(base, "bin"),
		home: filepath.Join(base, "home"),
		tmp:  filepath.Join(base, "tmp"),
	}

	for _, dir := range []string{dirs.bin, dirs.home, dirs.tmp, repo} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}

	env := pinPathsEnv(t, dirs, nil)

	pinPathsGit(t, env, repo, "init", "--quiet", "--initial-branch="+pinPathsMainBranch)

	for path, content := range pinPathsBaseFiles {
		pinPathsWrite(t, repo, path, content)
	}

	pinPathsGit(t, env, repo, "add", "--all")
	pinPathsGit(t, env, repo, "commit", "--quiet", "--message", "the base commit")

	baseSHA := pinPathsGit(t, env, repo, "rev-parse", "HEAD")

	pinPathsGit(t, env, repo, "checkout", "--quiet", "-b", pinPathsHeadBranch)

	if tc.change != nil {
		tc.change(t, repo, env)
	}

	pinPathsGit(t, env, repo, "add", "--all")
	pinPathsGit(t, env, repo, "commit", "--quiet", "--allow-empty", "--message", "the head commit")

	headSHA := pinPathsGit(t, env, repo, "rev-parse", "HEAD")

	if !tc.headNotMerge {
		pinPathsGit(t, env, repo, "checkout", "--quiet", pinPathsMainBranch)

		if tc.divergedMain {
			pinPathsWrite(t, repo, "pinned/one.txt", "main advances a pinned path after the fork\n")
			pinPathsGit(t, env, repo, "add", "--all")
			pinPathsGit(t, env, repo, "commit", "--quiet", "--message", "main advances a pinned path after the fork")
		}

		pinPathsGit(t, env, repo, "merge", "--quiet", "--no-ff", "--message", "the merge commit", pinPathsHeadBranch)

		if tc.reverseParents {
			tree := pinPathsGit(t, env, repo, "rev-parse", "HEAD^{tree}")
			merge := pinPathsGit(t, env, repo, "commit-tree", tree, "-p", headSHA, "-p", baseSHA, "-m", "the merge commit with parents reversed")
			pinPathsGit(t, env, repo, "reset", "--quiet", "--hard", merge)
		}

		if tc.octopusParents {
			tree := pinPathsGit(t, env, repo, "rev-parse", "HEAD^{tree}")
			extra := pinPathsGit(t, env, repo, "commit-tree", tree, "-p", baseSHA, "-m", "a third parent commit")
			merge := pinPathsGit(t, env, repo, "commit-tree", tree, "-p", baseSHA, "-p", headSHA, "-p", extra, "-m", "the octopus merge commit")
			pinPathsGit(t, env, repo, "reset", "--quiet", "--hard", merge)
		}
	}

	eventPath := filepath.Join(base, "event.json")

	if !tc.eventFileMissing {
		body := fmt.Sprintf("{\"pull_request\":{\"head\":{\"sha\":\"%s\"}}}\n", headSHA)

		switch {
		case tc.eventFileNoHead:
			body = "{\"pull_request\":{\"head\":{}}}\n"
		case tc.eventFileEmptyHeadSha:
			body = "{\"pull_request\":{\"head\":{\"sha\":\"\"}}}\n"
		case tc.eventFileNotJSON:
			body = "not json\n"
		}

		writeFile(t, eventPath, []byte(body), 0o600)
	}

	outputPath := filepath.Join(base, "github-output")

	variables := map[string]string{
		pinPathsEventPathEnv: eventPath,
		pinPathsOutputEnv:    outputPath,
	}

	switch {
	case tc.eventUnset:
	case tc.eventEmpty:
		variables[pinPathsEventNameEnv] = ""
	case tc.eventName != "":
		variables[pinPathsEventNameEnv] = tc.eventName
	default:
		variables[pinPathsEventNameEnv] = "pull_request"
	}

	if tc.outputUnset {
		delete(variables, pinPathsOutputEnv)
	}

	if tc.outputEmpty {
		variables[pinPathsOutputEnv] = ""
	}

	args := tc.patterns
	if tc.noArgs {
		args = nil
	} else if args == nil {
		args = pinPathsPatterns
	}

	if tc.gitDiffFails {
		pinPathsWriteGitWrapper(t, dirs.bin)
	}

	stdout, stderr, exit := pinPathsRun(t, pinPathsEnv(t, dirs, variables), repo, args...)

	// No line of the script's stdout or stderr may start with ::, a workflow
	// command, whatever a changed path holds.
	for _, stream := range []struct {
		name string
		text string
	}{
		{name: "stdout", text: stdout},
		{name: "stderr", text: stderr},
	} {
		for i, line := range strings.Split(stream.text, "\n") {
			if strings.HasPrefix(line, "::") {
				t.Errorf("%s line %d is %q, which starts with ::, a workflow command: every line the script prints must not let a path start one", stream.name, i+1, line)
			}
		}
	}

	if tc.wantExitZero {
		if exit != 0 {
			t.Errorf("exit status = %d, want 0: the script decides whether the pin paths changed\nstdout:\n%s\nstderr:\n%s", exit, stdout, stderr)

			return
		}

		if want := "pin=" + tc.wantPin + "\n"; tc.wantPin != "" {
			got, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatalf("read GITHUB_OUTPUT %s: %v", outputPath, err)
			}

			if string(got) != want {
				t.Errorf("GITHUB_OUTPUT = %q, want exactly %q: the script writes one pin=true or pin=false line", got, want)
			}
		}

		return
	}

	if exit == 0 {
		t.Errorf("exit status = 0, want non-zero: the run must fail, and fail closed when it cannot decide\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}

	if tc.outputUnset || tc.outputEmpty {
		return
	}

	got, err := os.ReadFile(outputPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read GITHUB_OUTPUT %s: %v", outputPath, err)
	}

	if strings.Contains(string(got), "pin=false") {
		t.Errorf("GITHUB_OUTPUT = %q on a failing run, want no pin=false line: a run that could not decide must never report the pin unchanged", got)
	}
}

// pinPathsWrite writes content to path under repo, creating the directories it
// needs.
func pinPathsWrite(t *testing.T, repo, path, content string) {
	t.Helper()

	writeFile(t, filepath.Join(repo, filepath.FromSlash(path)), []byte(content), 0o644)
}

// pinPathsEnv returns the environment a case's git commands and the script run
// in: the harness's childEnv over pinPathsGitEnv, plus the case's variables,
// which win on a repeated name.
func pinPathsEnv(t *testing.T, dirs childDirs, variables map[string]string) []string {
	t.Helper()

	extra := maps.Clone(pinPathsGitEnv)
	for name, value := range variables {
		extra[name] = value
	}

	return childEnv(t, os.Environ(), dirs, extra)
}

// pinPathsGit runs git -C repo with args in env and returns its standard output
// without the line end, failing the case when git exits non-zero.
func pinPathsGit(t *testing.T, env []string, repo string, args ...string) string {
	t.Helper()

	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	cmd.Env = env

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s in %s: %v\n%s", strings.Join(args, " "), repo, err, out)
	}

	return strings.TrimSpace(string(out))
}

// pinPathsRun runs the script in repo with env and args, and returns its
// standard output, its standard error and its exit status.
func pinPathsRun(t *testing.T, env []string, repo string, args ...string) (string, string, int) {
	t.Helper()

	cmd := exec.Command("bash", append([]string{pinPathsScriptPath(t)}, args...)...)
	cmd.Dir = repo
	cmd.Env = env

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}

	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("run %s: %v", pinPathsScript, err)
	}

	return stdout.String(), stderr.String(), exit.ExitCode()
}

// pinPathsWriteGitWrapper writes a git wrapper into dir that exits 1 with no
// output on diff and runs the real git for every other subcommand, so a case
// can make the script's git diff fail without touching the fixture's commits.
func pinPathsWriteGitWrapper(t *testing.T, dir string) {
	t.Helper()

	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("look up git: %v", err)
	}

	realGit, err = filepath.Abs(realGit)
	if err != nil {
		t.Fatalf("resolve git %s: %v", realGit, err)
	}

	body := "#!/bin/sh\n" +
		"if [ \"$1\" = diff ]; then\n" +
		"  exit 1\n" +
		"fi\n" +
		"exec " + pinPathsShellQuote(realGit) + " \"$@\"\n"

	writeFile(t, filepath.Join(dir, "git"), []byte(body), 0o700)
}

// pinPathsShellQuote quotes s as one sh word: single quotes, with every ' in s
// closed, backslash-escaped and reopened, and the whole wrapped in them.
func pinPathsShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// TestPinPathsChangedScriptIsExecutable pins that the script the workflows run
// directly is executable and carries a shebang line, so a run that names it as
// a command runs it rather than failing or prepending a shell of its own.
func TestPinPathsChangedScriptIsExecutable(t *testing.T) {
	t.Parallel()

	path := pinPathsScriptPath(t)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", pinPathsScript, err)
	}

	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("%s has mode %v, want an executable mode (mode & 0111 != 0): the workflows run it directly", pinPathsScript, info.Mode())
	}

	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", pinPathsScript, err)
	}

	first, _, _ := strings.Cut(string(body), "\n")
	if !strings.HasPrefix(first, "#!") {
		t.Errorf("%s starts with %q, want a #! line: the workflows run it directly, so the kernel reads its interpreter from the shebang", pinPathsScript, first)
	}
}

// pinPathsScriptPath returns the script's absolute path, and fails the case
// when it does not exist.
func pinPathsScriptPath(t *testing.T) string {
	t.Helper()

	path, err := filepath.Abs(filepath.Join(moduleRoot, pinPathsScript))
	if err != nil {
		t.Fatalf("resolve %s: %v", pinPathsScript, err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("%s does not exist: %v; issue #1011 adds it as the shared pin-path decision script", pinPathsScript, err)
	}

	if !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file", pinPathsScript)
	}

	return path
}

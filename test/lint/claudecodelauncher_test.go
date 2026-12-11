package lint_test

import (
	"slices"
	"strings"
	"testing"
)

// The forbidigo groups of the Claude Code launcher, ci/internal/claudecode (issue
// #277, ADR 0040's model-job amendment), which the scheduled audit's library runs
// the Claude Code CLI through. They held the AI reviewer's program and library as
// well, as ai-reviewer-env and ai-reviewer-one-process, until the AI reviewer
// moved to timothymamo/agent-ci (issue #949, ADR 0033's amendment); the launcher
// stayed, and so do the two groups, under its own name. depguard's
// claude-code-launcher allows os and os/exec there for its one CLI run; os also
// reads and hands over the environment, where credentials live (CLAUDE.md rule 3),
// reads any file of the checkout, and starts a process.

// claudeCodeLauncherEnvRefused lists every name claude-code-launcher-env must
// refuse, as forbidigo's analyze-types matching renders it: every way to read a
// variable or the whole environment, os.Expand (a mapping of os.Getenv makes it
// os.ExpandEnv, issue #516), a process start through os, and the four lookups of a
// home, config, cache or temp directory. The group has no exception.
var claudeCodeLauncherEnvRefused = []forbidGroupRefusal{
	{rootName{"os", "os.Getenv"}, forbidGroupAnyEntry},
	{rootName{"os", "os.LookupEnv"}, forbidGroupAnyEntry},
	{rootName{"os", "os.ExpandEnv"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Expand"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Environ"}, forbidGroupAnyEntry},
	{rootName{"os", "os.StartProcess"}, forbidGroupAnyEntry},
	{rootName{"os", "os.UserHomeDir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.UserConfigDir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.UserCacheDir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.TempDir"}, forbidGroupAnyEntry},
}

// claudeCodeLauncherEnvAllowed are names no entry of claude-code-launcher-env may
// refuse: the os calls the launcher and its tests write, check and run their
// files with (os.Chmod, os.Lstat, os.OpenFile and os.O_RDWR among them), the
// names that only extend a refused one, so an entry left unanchored fails here,
// and a package named os elsewhere. os.Args, os.Getwd, os.Interrupt, os.Pipe and
// the file flags os.O_APPEND, os.O_CREATE and os.O_WRONLY are kept deliberately,
// not because the launcher uses them: they were the removed reviewer's, and they
// stay here as the names a widened pattern must not refuse. This group refuses
// none of them: the ones it shares with claude-code-launcher-one-process
// (os.Open, os.OpenFile, os.ReadFile, os.ReadDir) read files, which only that
// group's scope, the launcher's non-test files, must be without.
var claudeCodeLauncherEnvAllowed = []rootName{
	{"os", "os.Args"},
	{"os", "os.Chmod"},
	{"os", "os.Exit"},
	{"os", "os.File"},
	{"os", "os.FileMode"},
	{"os", "os.Getwd"},
	{"os", "os.Interrupt"},
	{"os", "os.IsNotExist"},
	{"os", "os.Lstat"},
	{"os", "os.MkdirTemp"},
	{"os", "os.O_APPEND"},
	{"os", "os.O_CREATE"},
	{"os", "os.O_RDWR"},
	{"os", "os.O_WRONLY"},
	{"os", "os.Open"},
	{"os", "os.OpenFile"},
	{"os", "os.Pipe"},
	{"os", "os.ReadDir"},
	{"os", "os.ReadFile"},
	{"os", "os.RemoveAll"},
	{"os", "os.Stat"},
	{"os", "os.Stderr"},
	{"os", "os.Stdout"},
	{"os", "os.WriteFile"},
	{"os", "os.Getenvs"},
	{"os", "os.LookupEnvs"},
	{"os", "os.ExpandEnvs"},
	{"os", "os.Environments"},
	{"os", "os.StartProcesses"},
	{"os", "os.UserHomeDirs"},
	{"os", "os.UserConfigDirs"},
	{"os", "os.UserCacheDirs"},
	{"os", "os.TempDirs"},
	{"example.com/otheros", "os.Getenv"},
	{"example.com/otheros", "os.LookupEnv"},
	{"example.com/otheros", "os.Environ"},
}

// TestClaudeCodeLauncherEnvForbidigoPatterns checks the entries of the
// claude-code-launcher-env group, read from .golangci.yml, offline: every name the
// launcher may not use is refused by an entry of the group, no name it may use is
// refused by one, and every entry refuses a listed name.
func TestClaudeCodeLauncherEnvForbidigoPatterns(t *testing.T) {
	t.Parallel()

	checkForbidigoGroupPatterns(t, claudeCodeLauncherEnvTag, claudeCodeLauncherEnvRefused, nil, claudeCodeLauncherEnvAllowed)
}

// claudeCodeLauncherOneProcessTag is the tag of forbidigo's
// claude-code-launcher-one-process group: the launcher starts its one process, the
// Claude Code CLI, with exec.CommandContext, so nothing runs it without a context
// that can time it out or cancel it, and it reads no file, since its caller hands
// it the prompt as a string. It keeps os.WriteFile, os.MkdirTemp, os.CreateTemp
// and os.RemoveAll, which write the prompt file and make and remove its temporary
// directories. Scope: the launcher's non-test files, as the group's two
// linters.exclusions.rules rules say and TestForbidigoExclusionsDropOneGroup checks.
const claudeCodeLauncherOneProcessTag = "claude-code-launcher-one-process"

// claudeCodeLauncherOneProcessRefused lists every name the group must refuse.
var claudeCodeLauncherOneProcessRefused = []rootName{
	{"os/exec", "exec.Command"},
	{"os", "os.ReadFile"},
	{"os", "os.Open"},
	{"os", "os.OpenFile"},
	{"os", "os.ReadDir"},
}

// claudeCodeLauncherOneProcessAllowed are names no entry of the group may refuse:
// the one process run with a context, what the launcher writes its prompt file
// with and removes its directories with, the names that only extend a refused one
// (a pattern that lost its $), and a package named os or os/exec elsewhere.
var claudeCodeLauncherOneProcessAllowed = []rootName{
	{"os/exec", "exec.CommandContext"},
	{"os/exec", "exec.Commands"},
	{"os/exec", "exec.ExitError"},
	{"os", "os.WriteFile"},
	{"os", "os.MkdirTemp"},
	{"os", "os.CreateTemp"},
	{"os", "os.RemoveAll"},
	{"os", "os.Remove"},
	{"os", "os.Stat"},
	{"os", "os.Exit"},
	{"os", "os.ReadFiles"},
	{"os", "os.Opens"},
	{"os", "os.OpenFiles"},
	{"os", "os.ReadDirs"},
	{"example.com/otheros", "os.ReadFile"},
	{"example.com/otheros/exec", "exec.Command"},
}

// TestClaudeCodeLauncherOneProcessProbe runs forbidigo with the repository's
// .golangci.yml on a probe module laid out like the repository
// (testdata/claudecodelauncher/mod): its ci/internal/claudecode holds the calls the
// group must refuse and the ones it must keep allowing, its _test.go file there
// the calls the group's scope leaves to a test, and one package outside the
// launcher a file read the group must not reach. Every refused line ends in a want
// comment naming the group, so a group that stops firing, or whose scope widens,
// fails here.
//
// make lint runs this probe with SHIFT2EU_LINT_PROBES=require on the host, and
// every entry of CI's lint-target matrix runs the step that sets it.
func TestClaudeCodeLauncherOneProcessProbe(t *testing.T) {
	t.Parallel()

	runForbidigoProbe(t, forbidigoProbe{
		dir:  "claudecodelauncher",
		tags: []string{claudeCodeLauncherOneProcessTag},
	})
}

// TestClaudeCodeLauncherOneProcessForbidigoPatterns checks the entries of the
// claude-code-launcher-one-process group, read from .golangci.yml, offline: every
// name the launcher may not use is refused by an entry of the group, no name it
// may use is refused by one, and every entry refuses a listed name.
func TestClaudeCodeLauncherOneProcessForbidigoPatterns(t *testing.T) {
	t.Parallel()

	entries := groupEntries(t, moduleRoot(t), claudeCodeLauncherOneProcessTag)
	refuses := func(e forbidEntry, n rootName) bool {
		return e.pkg.MatchString(n.pkg) && e.pattern.MatchString(n.name)
	}

	for _, r := range claudeCodeLauncherOneProcessRefused {
		var msgs []string

		for _, e := range entries {
			if refuses(e, r) {
				msgs = append(msgs, e.msg)
			}
		}

		if !slices.ContainsFunc(msgs, func(m string) bool { return strings.HasPrefix(m, claudeCodeLauncherOneProcessTag+": ") }) {
			t.Errorf("%s (pkg %q) must be refused by an entry of group %s; refused by %q", r.name, r.pkg, claudeCodeLauncherOneProcessTag, msgs)
		}
	}

	for _, n := range claudeCodeLauncherOneProcessAllowed {
		for _, e := range entries {
			if refuses(e, n) {
				t.Errorf("%s (pkg %q) must pass the Claude Code launcher, but the entry with msg %q refuses it", n.name, n.pkg, e.msg)
			}
		}
	}

	for _, e := range entries {
		if !slices.ContainsFunc(claudeCodeLauncherOneProcessRefused, func(r rootName) bool { return refuses(e, r) }) {
			t.Errorf("the entry with msg %q refuses no name of the group's list; add the names it refuses", e.msg)
		}
	}
}

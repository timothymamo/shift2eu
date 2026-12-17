package lint_test

import "testing"

// The group audit-gate-env (auditGateEnvTag in exclusions_test.go), pinned by
// TestForbidigoExclusionsDropOneGroup with the rule that scopes it, is
// forbidigo's group for the calls the audit's shell gate, ci/auditgate, may not
// make (issue #1047, ADR 0040's shell-gate amendment). depguard's audit-gate
// allows os there, for stdin, stderr and the exit; os also reads the
// environment, which the gate shares with Claude Code because the hook runs
// outside the sandbox (CLAUDE.md rule 3), locates a home, config, cache or temp
// directory from it, starts a process, and creates, opens, reads, writes,
// lists, stats, links, changes (the mode, owner, times or size of), copies or
// removes a file or directory. depguard keeps syscall out of the gate whole, so
// the group names no syscall call.
//
// Scope: every file under ci/auditgate/, _test.go files included, as the
// group's linters.exclusions.rules rule says and
// TestForbidigoExclusionsDropOneGroup checks.

// auditGateEnvRefused lists every name the group must refuse, as forbidigo's
// analyze-types matching renders it.
var auditGateEnvRefused = []forbidGroupRefusal{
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
	{rootName{"os", "os.Open"}, forbidGroupAnyEntry},
	{rootName{"os", "os.OpenFile"}, forbidGroupAnyEntry},
	{rootName{"os", "os.OpenRoot"}, forbidGroupAnyEntry},
	{rootName{"os", "os.OpenInRoot"}, forbidGroupAnyEntry},
	{rootName{"os", "os.ReadFile"}, forbidGroupAnyEntry},
	{rootName{"os", "os.WriteFile"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Create"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Remove"}, forbidGroupAnyEntry},
	{rootName{"os", "os.RemoveAll"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Mkdir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.MkdirAll"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Rename"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Chdir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Stat"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Lstat"}, forbidGroupAnyEntry},
	{rootName{"os", "os.ReadDir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.CreateTemp"}, forbidGroupAnyEntry},
	{rootName{"os", "os.MkdirTemp"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Readlink"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Symlink"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Link"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Chmod"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Chown"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Lchown"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Chtimes"}, forbidGroupAnyEntry},
	{rootName{"os", "os.Truncate"}, forbidGroupAnyEntry},
	{rootName{"os", "os.CopyFS"}, forbidGroupAnyEntry},
	{rootName{"os", "os.DirFS"}, forbidGroupAnyEntry},
	{rootName{"os", "os.NewFile"}, forbidGroupAnyEntry},
}

// auditGateEnvAllowed are names no entry of the group may refuse: the os names
// the gate reads, writes and exits with, the names that only extend a refused
// one, and a package named os elsewhere.
var auditGateEnvAllowed = []rootName{
	{"os", "os.Exit"},
	{"os", "os.Stdin"},
	{"os", "os.Stderr"},
	{"os", "os.Getenvs"},
	{"os", "os.LookupEnvs"},
	{"os", "os.ExpandEnvs"},
	{"os", "os.Expanded"},
	{"os", "os.Environments"},
	{"os", "os.StartProcesses"},
	{"os", "os.UserHomeDirs"},
	{"os", "os.TempDirs"},
	{"example.com/otheros", "os.Getenv"},
	{"example.com/otheros", "os.LookupEnv"},
}

// TestAuditGateEnvForbidigoPatterns checks the entries of the audit-gate-env
// group: every name the shell gate may not use is refused, no name it may use
// is refused, and every entry refuses a listed name. The group has no
// exception entry.
func TestAuditGateEnvForbidigoPatterns(t *testing.T) {
	t.Parallel()

	checkForbidigoGroupPatterns(t, auditGateEnvTag, auditGateEnvRefused, nil, auditGateEnvAllowed)
}

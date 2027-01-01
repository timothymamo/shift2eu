package lint_test

import "testing"

// The group audit-gate-os-file (auditGateOSFileTag in exclusions_test.go) is
// forbidigo's group for the calls of *os.File methods neither the audit shell
// gate, ci/auditgate, nor its decision leaf, ci/internal/shellgate, may make
// (issue #1063, ADR 0040's shell-gate amendment). depguard's audit-gate allows
// os, which the gate reads stdin and writes stderr with, and the AST check in
// auditgateos_test.go refuses os.File methods by name in the gate's non-test
// files, but this group is the type-aware second layer: it refuses a method
// selected (called, taken as a value or as a method expression) on an
// expression of static type *os.File (os.Stdin, os.Stderr, or a file a value's
// own method or a future accessor returns). It does not refuse a method
// promoted through an embedded field or reached through an interface, which
// the probe records as unrefused lines.
//
// Scope: every file under ci/auditgate/ and ci/internal/shellgate/, _test.go
// files included, as the group's linters.exclusions.rules rule says and
// TestForbidigoExclusionsDropOneGroup checks.

// auditGateOSFileRefused lists every name the group must refuse, as forbidigo's
// analyze-types matching renders it: every exported method of *os.File, with
// the pointer receiver dropped (docs/architecture-rules.md, How forbidigo
// renders a name).
var auditGateOSFileRefused = []forbidGroupRefusal{
	{rootName{"os", "os.File.Chdir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Chmod"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Chown"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Close"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Fd"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Name"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Read"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.ReadAt"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.ReadDir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.ReadFrom"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Readdir"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Readdirnames"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Seek"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.SetDeadline"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.SetReadDeadline"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.SetWriteDeadline"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Stat"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Sync"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.SyscallConn"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Truncate"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.Write"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.WriteAt"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.WriteString"}, forbidGroupAnyEntry},
	{rootName{"os", "os.File.WriteTo"}, forbidGroupAnyEntry},
}

// auditGateOSFileAllowed are names no entry of the group may refuse: os.Exit,
// os.Stdin and os.Stderr, which the gate uses, the type os.File itself and
// other os names, and a package named os elsewhere.
var auditGateOSFileAllowed = []rootName{
	{"os", "os.Exit"},
	{"os", "os.Stdin"},
	{"os", "os.Stderr"},
	{"os", "os.File"},
	{"os", "os.FileInfo"},
	{"os", "os.ReadFile"},
	{"os", "os.WriteFile"},
	{"example.com/otheros", "os.File.Close"},
	{"example.com/otheros", "os.File.Chmod"},
}

// TestAuditGateOSFileForbidigoPatterns checks the entries of the
// audit-gate-os-file group: every os.File method the gate and its leaf may not
// call is refused, no name they may use is refused, and every entry refuses a
// listed name.
func TestAuditGateOSFileForbidigoPatterns(t *testing.T) {
	t.Parallel()

	checkForbidigoGroupPatterns(t, auditGateOSFileTag, auditGateOSFileRefused, nil, auditGateOSFileAllowed)
}

// TestAuditGateOSFileForbidigoProbe runs forbidigo, with the repository's
// .golangci.yml, on a module laid out like the repository (testdata/
// auditgateosfile): files under ci/auditgate/ and ci/internal/shellgate/ call
// the *os.File methods the group refuses, each line ending in a want comment
// naming the group, beside the allowed uses os.Exit, io.ReadAll(os.Stdin) and
// fmt.Fprintln(os.Stderr, ...), which carry no want comment; a package outside
// both scopes calls the same methods with no want comment, so a group whose
// scope widens fails here.
func TestAuditGateOSFileForbidigoProbe(t *testing.T) {
	t.Parallel()

	runForbidigoProbe(t, forbidigoProbe{
		dir:  "auditgateosfile",
		tags: []string{auditGateOSFileTag},
	})
}

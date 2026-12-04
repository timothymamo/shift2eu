//go:build unix

// Holds the Unix half of the owner and mode checks the record step's output is read with: the owner uid and
// the mode of a path the steps resolved, read through syscall.Stat_t, which windows holds no type of and
// make lint type-checks the package for all the same. The other half is in auditlinkednode_other_test.go
// (issue #869, its review round 3).
package check_test

import (
	"fmt"
	"os"
	"syscall"
	"testing"
)

// auditStepRequireOwnerUID requires nothing of a Unix host: its stat holds the owner uid the record step
// prints for every resolved node path (issue #869).
func auditStepRequireOwnerUID(*testing.T) {}

// auditStepOwnerUID returns the uid of the file at node, the owner the record step prints for it: a
// platform whose stat holds no uid fails the case rather than reporting an owner the step never printed
// (issue #869).
func auditStepOwnerUID(t *testing.T, node string, info os.FileInfo) uint32 {
	t.Helper()

	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("os.Stat(%q).Sys() = %T, want the stat a Unix reports, whose owner uid the record step prints (issue #869)", node, info.Sys())
	}

	return stat.Uid
}

// auditStepModeText returns the mode of the file at node as the steps' stat prints it with %a: the nine
// permission bits and the setuid, setgid and sticky bits above them, which os.FileMode.Perm alone drops, so
// a directory that inherits the setgid bit of its parent is read as stat -c '%a' renders it, 2770 and all
// (issue #869's review round 3). A platform whose stat holds no mode fails the case rather than reporting a
// mode the step never printed.
func auditStepModeText(t *testing.T, node string, info os.FileInfo) string {
	t.Helper()

	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("os.Stat(%q).Sys() = %T, want the stat a Unix reports, whose mode the record step prints as stat -c '%%a' renders it (issue #869's review round 3)", node, info.Sys())
	}

	// The mode's own type is the platform's: uint32 on linux and uint16 on the others, which %o renders
	// alike, so no conversion names a width the one platform's stat does not have.
	return fmt.Sprintf("%o", stat.Mode&0o7777)
}

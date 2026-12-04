//go:build unix

// Holds the Unix half of the owner check the record step's output is read with: the owner uid of a path the
// steps resolved, read through syscall.Stat_t, which windows holds no type of and make lint type-checks the
// package for all the same. The other half is in auditlinkednode_other_test.go (issue #869).
package check_test

import (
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

//go:build !unix

package check_test

import (
	"os"
	"testing"
)

// auditStepRequireOwnerUID skips: the record step prints every resolved node path's owner uid, which a stat
// reports on a Unix host only, so the cases that read its output run on the Unix release targets only.
// make lint still type-checks this package for the others, which is why the Unix half, syscall.Stat_t and
// all, sits behind a build constraint in auditlinkednode_unix_test.go (issue #869).
func auditStepRequireOwnerUID(t *testing.T) {
	t.Helper()

	t.Skip("the record step's owner is the uid a Unix stat reports: this test runs on Unix only")
}

// auditStepOwnerUID skips too: it is not reached here, auditStepRequireOwnerUID having ended the case, and it
// keeps the one signature the two bodies share (issue #869). node and info are unused: no non-Unix stat
// holds a uid.
func auditStepOwnerUID(t *testing.T, _ string, _ os.FileInfo) uint32 {
	t.Helper()

	t.Skip("the record step's owner is the uid a Unix stat reports: this test runs on Unix only")

	return 0
}

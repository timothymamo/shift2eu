//go:build !unix

// The lock the writers of the Collector's live configuration share is the kernel's flock(2), which this platform has
// no test-process side of: a test of it skips here instead of running a writer against a lock nobody holds.
package devenv_test

import "testing"

// holdOtelcolLock reports false on a platform without flock(2): the test cannot hold the lock the run under test
// would meet, so it pins nothing there and skips.
func holdOtelcolLock(t *testing.T, _ string) bool {
	t.Helper()

	return false
}

// requireFlock skips the test everywhere the writers' flock(1) is not an option: a run without the program is a
// different failure from the one these tests pin.
func requireFlock(t *testing.T) {
	t.Helper()

	t.Skip("flock(1) is a util-linux program: the writers of the Collector's live configuration take their lock with it, and no run here can (PR #768, PRD #646 M3, fix round F3)")
}

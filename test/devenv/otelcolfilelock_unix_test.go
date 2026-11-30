//go:build unix

// Holds the advisory lock the writers of the Collector's live configuration share, from the test process, so the run
// under test meets a lock another run holds (PR #768, PRD #646 M3, fix round F3). The lock is the kernel's flock(2),
// which util-linux's flock(1) takes in the VM: the file descriptor here and the command there are the same lock.
package devenv_test

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
)

// holdOtelcolLock takes the exclusive advisory lock on path and keeps it until the test ends, as another run of a
// writer of the live configuration or the setting does while it renders, validates and installs. It opens the file
// read-only, which flock(2) is the same lock on as a writer's: the VM's file is root-owned and world-readable for
// exactly that (PR #768, PRD #646 M3, fix round F3). It reports true, and fails the test when the lock is already
// held, because then no run under test meets an overlapping run, but this test does.
func holdOtelcolLock(t *testing.T, path string) bool {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open the lock file %s: %v: the test holds it as an overlapping run of a writer does (PR #768, PRD #646 M3, fix round F3)", path, err)
	}

	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()

		t.Fatalf("take the advisory lock on %s: %v: another process of this machine holds it, so the run under test would meet no overlapping run (PR #768, PRD #646 M3, fix round F3)", path, err)
	}

	t.Cleanup(func() {
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_UN); err != nil {
			t.Errorf("release the advisory lock on %s: %v", path, err)
		}

		if err := file.Close(); err != nil {
			t.Errorf("close the lock file %s: %v", path, err)
		}
	})

	return true
}

// requireFlock skips the test when this machine has no util-linux flock(1): the writers take the lock with it, and a
// run without the program is a different failure from the one these tests pin. It says so instead of quietly
// passing, so a machine that lacks the program is visible in the test's output.
func requireFlock(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath("flock"); err != nil {
		t.Skipf("flock(1) is not on this machine's PATH: the writers of the Collector's live configuration take their lock with util-linux's flock, so a run here would fail for a reason these tests do not pin (PR #768, PRD #646 M3, fix round F3)")
	}
}

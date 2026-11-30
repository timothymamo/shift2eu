//go:build unix

// Holds the advisory lock the writers of the Collector's live configuration share, from the test process, so the run
// under test meets a lock another run holds (PR #768, PRD #646 M3, fix round F3). The lock is the kernel's flock(2),
// which util-linux's flock(1) takes in the VM: the file descriptor here and the command there are the same lock.
package devenv_test

import (
	"os"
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

// requireFlock skips the test when the run under test cannot take a real lock: a host without util-linux's flock(1)
// (macOS), or a run made to act as one (SHIFT2EU_TEST_NO_FLOCK). Then the writers take their lock with the sandbox's
// fake, which no flock(2) of this process is the same lock as, and a run without the program is a different failure
// from the one these tests pin. It says so instead of quietly passing, so a machine that lacks the program is visible
// in the test's output.
func requireFlock(t *testing.T) {
	t.Helper()

	if hostFlockPath() == "" {
		t.Skipf("this run has no flock(1) - the host has none, or %s makes it act as one - so the writers take their lock with the sandbox's fake: a lock this process holds with flock(2) is no lock the run would meet, and these tests pin the refusal of a real one (PR #768, PRD #646 M3, fix round F4)",
			otelcolNoFlockEnv)
	}
}

// The host's flock(1) and the sandbox's stand-in for it (PR #768, PRD #646 M3, fix round F4): the writers of the
// Collector's live configuration and the machine-metrics setting take their lock with util-linux's flock(1). Every VM
// has it; macOS, where `make check`'s tests also run in CI, does not. The sandboxes run the writers on the test host,
// so a host without the program would fail every run at the lock - with `flock: command not found` and the scripts'
// "another run holds" line - and pin nothing. The harnesses therefore put a fake flock(1) first on PATH when the host
// has none: it exits 0, as a lock nobody holds does, so the run goes on. A test that needs a real lock held skips
// there with a named reason (requireFlock), and a host that has the program keeps using it: the fake is installed
// only where the real one is not, which TestOtelcolWritersFindTheHostsOwnFlockWhereItExists pins.
//
// SHIFT2EU_TEST_NO_FLOCK, set to any non-empty value, makes the harnesses run as on such a host whatever the test
// host has, so the macOS run can be reproduced on Linux:
//
//	SHIFT2EU_TEST_NO_FLOCK=1 go test -count=1 ./test/devenv/
package devenv_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

const (
	// otelcolNoFlockEnv forces the sandbox to run its writers as on a host without util-linux's flock(1): the harness
	// installs its fake first on PATH, and the tests that need a real lock held skip. It exists so the macOS run -
	// where the tests meet no flock(1) - can be reproduced on a machine that has the program.
	otelcolNoFlockEnv = "SHIFT2EU_TEST_NO_FLOCK"

	// otelcolFlockTool is util-linux's flock(1) as the sandbox names it: the program the writers take their lock with.
	otelcolFlockTool = "flock"

	// otelcolLockFlockFailure is the part of the line that names flock(1)'s own failure, before the exit status it
	// failed with: flock(1) exits 1 when the wait ran out - another run holds the lock - and anything else is the
	// program failing itself (not installed, no such file descriptor, ...), which is no overlapping run
	// (PR #768, PRD #646 M3, fix round F4).
	otelcolLockFlockFailure = "flock failed (exit "
)

// otelcolHostBinDirs are the host directories every sandbox's PATH holds after its own fake bin directory, in order:
// where a real flock(1) is found, and what the writers' PATH therefore resolves `flock` to when the sandbox installs
// none.
var otelcolHostBinDirs = []string{"/usr/local/bin", "/usr/bin", "/bin"}

// hostFlockPath returns the path of the flock(1) a run would find on the host after its sandbox's fake bin directory,
// and the empty string when the host has none (macOS, a Linux without util-linux) or the run is made to act as if it
// had none. It reads no environment but otelcolNoFlockEnv, and never prints one.
func hostFlockPath() string {
	if os.Getenv(otelcolNoFlockEnv) != "" {
		return ""
	}

	for _, dir := range otelcolHostBinDirs {
		path := filepath.Join(dir, otelcolFlockTool)

		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}

		return path
	}

	return ""
}

// otelcolFakeFlock is the flock(1) a sandbox puts first on PATH when the host has none, with the status the caller
// appends. Zero is a lock nobody holds, which is what every test but the ones about the lock's refusals needs; 1 is the
// wait running out; anything else is the program failing itself (PR #768, PRD #646 M3, fix round F4). It keeps no log of
// its own: the fakes' shared log is read as "what the run asked a program for", and a lock taken or a wait that ran out
// is no change of the setting, the configuration or a service that a test counts there.
const otelcolFakeFlock = `#!/bin/sh
exit `

// installOtelcolFlock installs the sandbox's fake flock(1) in bin when the host has none, and leaves bin alone when it
// has one: on Linux the writers meet the real program, which is the lock these tests mean to exercise, and a fake
// would hide it.
func installOtelcolFlock(t *testing.T, bin string) {
	t.Helper()

	if hostFlockPath() != "" {
		return
	}

	writeOtelcolFakeFlock(t, bin, 0)
}

// writeOtelcolFakeFlock writes the sandbox's fake flock(1) into bin, exiting status: one test that pins what a run
// makes of flock(1)'s own failure needs a status a free lock does not have, and replaces the free fake the harness
// installed.
func writeOtelcolFakeFlock(t *testing.T, bin string, status int) {
	t.Helper()

	writeFileMode(t, filepath.Join(bin, otelcolFlockTool), []byte(otelcolFakeFlock+strconv.Itoa(status)+"\n"), 0o700)
}

// TestOtelcolWritersFindTheHostsOwnFlockWhereItExists pins the harnesses' choice (PR #768, PRD #646 M3, fix round F4):
// a host that has util-linux's flock(1) - the VM's Linux, where `make check` runs the real lock - gets no fake on PATH,
// so the writers take their lock with the real program and the tests that hold it from the test process still mean
// something. It skips on a host without the program, and when the run is made to act as such a host, since then the
// sandbox installs the fake on purpose.
func TestOtelcolWritersFindTheHostsOwnFlockWhereItExists(t *testing.T) {
	t.Parallel()

	if os.Getenv(otelcolNoFlockEnv) != "" {
		t.Skipf("%s is set: this run acts as a host without flock(1), where the sandbox installs its fake on purpose (PR #768, PRD #646 M3, fix round F4)",
			otelcolNoFlockEnv)
	}

	host := hostFlockPath()
	if host == "" {
		t.Skip("this host has no flock(1) (macOS, or a Linux without util-linux): the sandbox installs its fake, and there is no real program for it to stay out of the way of (PR #768, PRD #646 M3, fix round F4)")
	}

	for _, w := range otelcolWriterCases() {
		t.Run(w.where, func(t *testing.T) {
			t.Parallel()

			h := w.build(t)

			fake := filepath.Join(h.fakeBin(), otelcolFlockTool)
			if _, err := os.Stat(fake); err == nil {
				t.Errorf("%s's sandbox holds a fake %s although this host has %s: the run under test then never takes a real lock, and the tests that hold one from this process pin nothing (PR #768, PRD #646 M3, fix round F4)",
					w.where, fake, host)
			} else if !os.IsNotExist(err) {
				t.Fatalf("stat %s: %v", fake, err)
			}
		})
	}
}

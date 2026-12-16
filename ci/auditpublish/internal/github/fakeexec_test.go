//go:build !js

package github_test

// Holds the half of skipRaceExitSleep (fake_test.go) that starts the fake again
// in place, through syscall.Exec, which js/wasm holds no function of and make
// lint type-checks the package for all the same. The other half is in
// fakeexec_js_test.go.

import "syscall"

// execSelf starts exe in place of this process, with args and env: the same
// process, so the library's deadline and its pipes reach the second start. It
// returns only when the start failed (on windows, always).
func execSelf(exe string, args, env []string) error {
	return syscall.Exec(exe, args, env) //nolint:gosec // G702: this test binary, by os.Executable, started again with its own arguments
}

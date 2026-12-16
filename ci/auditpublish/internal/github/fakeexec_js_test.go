package github_test

// Holds the js/wasm half of execSelf: js/wasm starts no process, so the fake
// keeps the race detector's exit sleep there. The other half is in
// fakeexec_test.go.

import "errors"

// execSelf cannot start exe again on js/wasm.
func execSelf(string, []string, []string) error {
	return errors.New("js/wasm starts no process")
}

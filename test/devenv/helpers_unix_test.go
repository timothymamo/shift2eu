//go:build unix

// Helpers only the unix-tagged tests (the make test-browser runs) use: kept here so a build for another platform
// declares nothing it never calls.

package devenv_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeClone writes a clone of the repository's Makefile and the mk/ files it includes at dir and makes it a git
// repository of its own, so a recipe that asks git runs against the clone, never the worktree the tests run from,
// and returns dir.
func writeClone(t *testing.T, dir string) string {
	t.Helper()

	readMakeSources(t) // fails when the Makefile includes another set of mk/ files than makeSourcePaths names

	if err := os.MkdirAll(filepath.Join(dir, "mk"), 0o700); err != nil {
		t.Fatalf("create %s: %v", filepath.Join(dir, "mk"), err)
	}

	for _, rel := range makeSourcePaths {
		writeFileMode(t, filepath.Join(dir, rel), []byte(readRepoFile(t, rel)), 0o600)
	}

	init := exec.Command("git", "init", "--quiet", dir)
	init.Env = envList(map[string]string{
		"PATH": "/usr/local/bin:/usr/bin:/bin",
		"HOME": t.TempDir(),
	})

	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v\n%s", dir, err, out)
	}

	return dir
}

// resolvedPath returns path with its symlinks resolved, the way a recipe's pwd -P resolves it, so a test can
// compare what a recipe was handed with the path it named.
func resolvedPath(t *testing.T, path string) string {
	t.Helper()

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve the symlinks of %s: %v", path, err)
	}

	return resolved
}

// shQuote quotes s as one sh word: single quotes, with every ' inside s closed, backslash-escaped and reopened,
// and the whole wrapped in them. sh expands nothing inside it, so a path that carries a $, a backtick or a
// backslash reaches the command as it is.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

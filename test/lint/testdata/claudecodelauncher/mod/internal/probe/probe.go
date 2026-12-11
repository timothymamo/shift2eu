// A package outside ci/internal/claudecode, for
// TestClaudeCodeLauncherOneProcessProbe (issue #277): the group
// claude-code-launcher-one-process holds for the launcher's non-test files and
// nowhere else, so a file read here is refused by no entry of it and carries no
// want comment. The probe fails if the group widens to this package.
package probe

import "os"

// read is the file read the group must not reach outside the launcher.
func read(path string) ([]byte, error) {
	return os.ReadFile(path)
}

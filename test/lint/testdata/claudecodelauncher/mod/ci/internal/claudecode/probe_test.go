// The launcher's own tests for TestClaudeCodeLauncherOneProcessProbe (issue
// #277): the group claude-code-launcher-one-process holds for the launcher's
// non-test files only, so a test there reads its fixtures and runs the go command
// the way a test does. Neither call carries a want comment, so the probe fails if
// the group reaches this file. Nothing here runs: the probe lints the file.
package claudecode

import (
	"os"
	"os/exec"
	"testing"
)

func TestProbe(t *testing.T) {
	if _, err := os.ReadFile("probe.go"); err != nil {
		t.Fatal(err)
	}

	_ = exec.Command("go", "version")
}

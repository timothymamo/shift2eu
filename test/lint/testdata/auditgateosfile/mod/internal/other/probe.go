// A package outside the audit shell gate and its decision leaf, for
// TestAuditGateOSFileForbidigoProbe (issue #1063): the group
// audit-gate-os-file holds under ci/auditgate/ and ci/internal/shellgate/
// alone, so a method call of *os.File here is refused by no entry of it and
// carries no want comment. The probe fails if the group widens to this package.
package other

import "os"

// methods calls *os.File methods the group refuses in the gate's scopes.
func methods() {
	_ = os.Stdin.Close()
	_ = os.Stderr.Chmod(0)
	_ = os.Stdin.Fd()

	f := os.Stdin
	_, _ = f.Write(nil)
}

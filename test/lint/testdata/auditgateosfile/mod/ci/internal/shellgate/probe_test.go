// A probe file for TestAuditGateOSFileForbidigoProbe (issue #1063) in the
// audit shell gate's decision leaf: the group audit-gate-os-file holds for
// _test.go files too, so this line is refused like one in probe.go.
//
// Nothing here runs: the probe lints the file.
package shellgate

import "os"

func refusedInTest() {
	_ = os.Stdin.Close() // want "audit-gate-os-file: "
}

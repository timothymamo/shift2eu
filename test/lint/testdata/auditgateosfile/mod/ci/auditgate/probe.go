// A probe file for TestAuditGateOSFileForbidigoProbe (issue #1063) in the
// audit shell gate's tree: every line below that ends in a want comment is a
// method call of *os.File the group audit-gate-os-file must refuse, and the
// gate's allowed uses of os carry no want comment.
//
// Nothing here runs: the probe lints the file.
package main

import (
	"fmt"
	"io"
	"os"
)

func main() {}

// refused calls *os.File methods directly on the gate's streams and on a local
// variable holding one.
func refused() {
	_ = os.Stdin.Close()   // want "audit-gate-os-file: "
	_ = os.Stderr.Chmod(0) // want "audit-gate-os-file: "
	_ = os.Stdin.Fd()      // want "audit-gate-os-file: "

	f := os.Stdin
	_, _ = f.Write(nil) // want "audit-gate-os-file: "
}

// allowed uses only the os names the gate may use, none of them an *os.File
// method.
func allowed() {
	os.Exit(2)

	_, _ = io.ReadAll(os.Stdin)
	_, _ = fmt.Fprintln(os.Stderr, "audit-gate")
}

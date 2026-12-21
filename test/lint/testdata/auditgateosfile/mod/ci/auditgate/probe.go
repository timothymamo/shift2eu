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

	mv := os.Stdin.Close // want "audit-gate-os-file: "
	_ = mv
	_ = (*os.File).Close // want "audit-gate-os-file: "
}

// knownGaps documents two spellings the group audit-gate-os-file does not
// refuse: a promoted method through an embedded *os.File, and an interface
// call through io.Closer. The syntactic check (test/lint/auditgateos_test.go),
// and not this forbidigo group, is what covers them (issue #1063).
func knownGaps() {
	type wrapper struct{ *os.File }
	_ = wrapper{os.Stdin}.Close()

	var c io.Closer = os.Stdin
	_ = c.Close()
}

// allowed uses only the os names the gate may use, none of them an *os.File
// method.
func allowed() {
	os.Exit(2)

	_, _ = io.ReadAll(os.Stdin)
	_, _ = fmt.Fprintln(os.Stderr, "audit-gate")
}

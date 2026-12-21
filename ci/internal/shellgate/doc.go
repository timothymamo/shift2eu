// Package shellgate is the scheduled security audit's shell gate decision
// (issue #1047, ADR 0040's shell-gate amendment): Allows reads one PreToolUse
// hook input, the JSON Claude Code writes to the hook's stdin before a Bash
// call, and says whether the call may go on to the CLI's own deny and allow
// rules. It also holds what the gate and the audit's library must agree on
// byte for byte: the wrapper's path, probe 5's token-absence command, the one
// command besides the wrapper's own the gate accepts, and the JSON object
// reader that refuses a key named twice or in another case, which the
// library's judgement reads the transcript with.
//
// It is a leaf: it imports bytes, encoding/json and strings and nothing else,
// no package of the module, no os, no process starter and no network package,
// so ci/auditgate, which Claude Code runs outside the sandbox with the CLI's
// environment, links no code beside it but the standard library's (auditor
// L1). It does no I/O and reads no environment. The strict depguard rule
// audit-shellgate holds its imports, and test/architecture's
// TestAuditGateLinksNoProcessNetworkOrAuditLibrary holds the gate's whole
// build. Its non-test files hold no type switch and no type assertion but one
// to a predeclared concrete type (json.go's tok.(string)), no generic function
// or type, no type declaration (package-level or local, alias or not) named
// after a predeclared type (the basic types, any, comparable, error), so
// string in that assertion is the predeclared type, and no body-less
// function; every file under it is a .go file. So no function of it taking
// any can turn the gate's os.Stdin or os.Stderr back into an *os.File:
// test/lint/auditgateos_test.go refuses the rest, syntactically, and Go's
// typing does the remainder (issue #1049); the forbidigo group
// audit-gate-os-file also refuses here, type-aware, every selector whose
// method resolves to *os.File itself: a call, a method value or a method
// expression on any expression of static type *os.File (issue #1063). A
// method promoted through an embedded field or reached through an interface
// (io.Closer, io.Reader) is matched against that type instead, not refused;
// in ci/auditgate's non-test files the syntactic check of
// test/lint/auditgateos_test.go covers those. It is no part of the product: Go's
// internal rule keeps it under ci/.
package shellgate

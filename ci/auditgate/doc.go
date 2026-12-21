// Command auditgate is the shell gate of the scheduled security audit,
// installed in the model job as /srv/audit/bin/audit-gate, root-owned with
// mode 0555 (issue #1047, ADR 0040's shell-gate amendment). The audit's
// settings file runs it as Claude Code's one PreToolUse hook, matcher Bash,
// in exec form with onFailure "block", before every Bash call the model
// makes.
//
// It reads the hook's input from stdin, at most shellgate.InputCap bytes and
// one more, and hands it to shellgate.Allows, the decision's pure leaf
// package ci/internal/shellgate: the gate imports neither the audit's library
// nor the Claude Code launcher, so its build links no process starter and no
// network package (auditor L1). A command the gate accepts - the
// wrapper /srv/audit/bin/audit-exec with plain words and <, > or >>
// redirections, or probe 5's token-absence literal - exits 0 with nothing on
// stdout or stderr, so the call goes on to the CLI's own deny and allow
// rules: the gate never allows anything by itself. Every other input exits 2
// with one fixed line on stderr, which never echoes the command, and Claude
// Code refuses the call before its permission rules or its read-only command
// class are reached.
//
// The hook runs outside the sandbox, as the CLI's own child with its uid and
// network, so its no-I/O rule is what holds it: it reads stdin, writes one
// fixed line and exits, reads no environment variable and opens no file or
// connection, and the forbidigo group refuses the os calls that would create,
// open, read, write, list, link, change (mode, owner, times, size) or remove
// a file or directory. Of os it may use os.Exit, only as the function of a
// call, and os.Stdin and os.Stderr, only as an argument of a call to a
// non-generic package function of this package, named bare, at a parameter
// declared io.Reader or io.Writer.
//
// test/lint/auditgateos_test.go holds that allow list. In ci/auditgate it
// fails on:
//
//   - any other os selector or use in its non-test files, an aliased import
//     included;
//   - any type assertion or type switch;
//   - any function literal;
//   - any generic function or type;
//   - any declaration that reuses the name of a package-level function (a
//     local :=, var, const or type, a receiver, parameter or result, a range
//     variable; not a label, which is never a callee);
//   - any package-level function name declared twice;
//   - any import but io, os and shellgate;
//   - a dot or blank import of os, and a body-less function;
//   - every file that is not a .go file, so no assembly or linked object
//     reaches a system call past the list, or that sits in a subdirectory;
//   - every non-test file that is not package main, has a build constraint
//     (//go:build, // +build) or a GOOS or GOARCH suffix in its name
//     (main_linux.go, sys_amd64.go), so the go command excludes none of the
//     files checked.
//
// In ci/internal/shellgate it fails on:
//
//   - every type switch, and every type assertion but one to a predeclared
//     concrete type, in its non-test files;
//   - every generic function or type in its non-test files;
//   - every type declaration in its non-test files (package-level or local,
//     alias or not) named after a predeclared type (the basic types, any,
//     comparable, error), so that name in an assertion can only be the
//     predeclared type;
//   - every body-less function in its non-test files;
//   - every file that is not a .go file.
//
// So a shellgate function taking any cannot turn the streams back into an
// *os.File (issue #1049). The check is syntactic: it matches a callee by
// name, without scopes or types, and holds because the files are one package
// the go command builds whole, declaring each function name once; Go's typing
// keeps an io.Reader or io.Writer from *os.File methods without an assertion,
// and io's own assertions (io.ReaderFrom, io.WriterTo, io.StringWriter) only
// call methods of the same two streams. The forbidigo group
// audit-gate-os-file is the type-aware second layer (issue #1063): in
// ci/auditgate and ci/internal/shellgate, test files included, it refuses
// every selector whose method resolves to *os.File itself: a call, a method
// value or a method expression on any expression of static type *os.File.
// A method promoted through an embedded field, or reached through an
// interface (io.Closer, io.Reader: matched against the interface, which is
// how io.ReadAll(os.Stdin) stays allowed), is not matched; in this
// package's non-test files the syntactic check above covers those.
//
// The model job builds it with CGO_ENABLED=0 (issue #1063), so the
// root-owned hook is a static binary that links no C, whatever the runner
// image provides; test/architecture checks that build line.
//
// It is no part of the product: a main package, which Go refuses to import,
// held by that allow list, the strict depguard rule audit-gate and the
// forbidigo groups audit-gate-env and audit-gate-os-file.
package main

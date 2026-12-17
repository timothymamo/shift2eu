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
// call, and os.Stdin and os.Stderr, only as a direct argument of a call (no
// method on them, no alias, no store): test/lint/auditgateos_test.go fails on
// any other os selector in its non-test files, an aliased import included,
// refuses a dot or blank import of os and a body-less function, and refuses
// every file under ci/auditgate that is not a .go file, so no assembly or
// linked object reaches a system call past the list (issue #1049). It is no
// part of the product: a main package,
// which Go refuses to import, held by that allow list, the strict depguard
// rule audit-gate and the forbidigo group audit-gate-env.
package main

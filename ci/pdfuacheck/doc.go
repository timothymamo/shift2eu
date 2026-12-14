// Command pdfuacheck gives the verdict of make test-pdfua (PRD #891
// milestone 1, ADR 0058). make test-pdfua runs the pinned veraPDF image's
// PDF/UA-1 profile over every golden PDF and hands its JSON report to
//
//	go run ./ci/pdfuacheck -report <report.json or -> -list test/pdfua/expected-failures.txt
//
// It reads exactly those two files (the report from stdin for "-"), and
// ci/pdfuacheck/internal/ratchet compares them. Every problem goes to stdout,
// one per line, naming the file and the rule, or the listed rule no golden
// fails any more; the run then exits 1. A report or list that cannot be read or
// parsed, a file veraPDF could not process, and a usage error print one line
// on stderr and exit 2. With no problem it prints one summary line (files
// checked, rules listed) and exits 0.
//
// It reads no environment variable, opens no connection and starts no
// process. It is CI tooling, no part of the product: a main package, which
// nothing can import, built by no release, held by the depguard rule
// pdfua-check-main.
package main

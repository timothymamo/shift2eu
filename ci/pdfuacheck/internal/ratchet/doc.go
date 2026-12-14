// Package ratchet holds the verdict of make test-pdfua (PRD #891 milestone 1,
// ADR 0058): it reads veraPDF's JSON report and the expected-failure list
// test/pdfua/expected-failures.txt, and names every problem between them and
// the goldens the run was meant to validate.
//
// ParseReport turns the report into a Report: the base names of the files
// veraPDF validated and one Failure per file and failed rule, the rule named
// "<specification> <clause>-<testNumber>" (such as "ISO 14289-1:2014 7.1-3").
// Anything that means a file was not fully validated against PDF/UA-1 is an
// error: a task exception, no validation result, a validation that did not
// end normally or ran another profile, a rule from another specification, a
// batch summary counting failures, two files with one base name. ParseList
// reads the list: one rule per line, "#" comments and blank lines ignored, a
// malformed line an error naming its number, a duplicate an error; its errors
// name no path, the caller prefixes the one it read. Check
// compares them: a golden missing from the report, a reported file that is no
// golden, a failed rule the list does not name (once per file), and a listed
// rule no file fails, which says to remove it, so the list only ever shrinks.
// Those last two name the list by the path Check is given, the one the run
// read; ListPath is only the default.
//
// The package is pure: no I/O, no clock, the standard library's pure packages
// only (depguard rule pdfua-check-library). It is CI tooling, no part of the
// product, imported only by ci/pdfuacheck.
package ratchet

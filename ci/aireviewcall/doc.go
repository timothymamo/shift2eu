// Command aireviewcall is the called AI review workflow check (issue #1000,
// ADR 0033's amendment): it holds agent-ci's called workflow, at the commit
// the project's caller pins, to the properties the AI review's safety rests
// on.
//
//	go run ./ci/aireviewcall pin   -caller .github/workflows/ai-review.yml
//	go run ./ci/aireviewcall check -called <file>
//
// pin prints the agent-ci commit the caller pins (calledcheck.Pin), one line,
// and exits 0. check holds the called workflow to calledcheck.Check's rules
// (action, checkout-ref, guard, environment, secret-before-build, and unreadable for a
// file it cannot follow) and, when it holds all of them, prints one line and
// exits 0. The workflow .github/workflows/ai-review-called.yml runs pin,
// fetches agent-ci's file at that commit read-only with the job's token, and
// runs check on it.
//
// It reads the one file its flag names, at most 1 MiB, starts no process,
// opens no connection, reads no environment variable and writes nothing but
// its output. Every failure, a file it cannot read or one over the cap
// included, exits 1 with one ::error workflow command per violation on
// standard error, whose message is escaped (%, CR and LF), so no text of
// either file can end it and start another command. A usage error exits 2.
package main

// Package devenv holds the checks of the development environment's files under
// dev/ and of the Makefile that need no tool beyond Go and the shell. The VM
// and its host tooling (the Lima template, the host targets and their guards,
// the agents App's token plumbing, the notifier and the telemetry) moved to
// agents-host, the repository the VM is built from, with their tests (issue
// #916); TestMakefileHasNoHostTargets (makefile_test.go) pins that none of
// them comes back into this Makefile. The package pins that the shell blocks
// of docs/dev-environment.md hold no `!` interactive zsh would expand as a
// history event (zshhistory_test.go, issue #335), the Makefile's dev-script
// and recipe-comment conventions (makefile_test.go, issues #242, #337 and
// #437), the targets make test, make test-browser, make site-programs and make
// worktree run, that `mk/lang.mk` exports `GOENV=off`, so every go command
// make runs reads no go env file (`goenv_run_unix_test.go`, issue #977), the
// files the Protect main gate rests on (gatefiles_test.go;
// the gate check itself, make gate-check, runs agents-host's script since
// issue #918), the deck's role commands in .dot-agent-deck.toml: every
// role's model and the pi roles' commands word for word with their agent line
// (deckmodels_test.go), and that
// dev/infra-rules.sh holds the static rules of infra/'s OpenTofu
// configuration (infrarules_test.go, issue #422).
//
// TestInfraRules runs the script on the real infra/, which must hold every
// rule, and on copies of infra/ in t.TempDir() with exactly one breakage each,
// for which the script must report that rule's [<tag>] and no other. It reads
// files only: no tofu, no network, no credentials. TestInfraTracksNoLocalFiles
// pins that git tracks no file under infra/ that the maintainer's machine keeps
// (a tfvars file, backend.hcl, a state file, anything under .terraform), only
// the .example copies; it reads the repository's index and writes nothing.
//
// TestInfraLockCompare and TestInfraLockCompareUsage (infralockcompare_test.go,
// issue #434) pin dev/infra-lock-compare.sh, which the "Infra tools" workflow
// runs after regenerating infra/site's lock file: pairs of lock files derived
// from the committed one, each differing in one way (a missing or extra hash,
// another version or constraint, a missing provider block), must be refused
// with [lock-hashes], equal and reordered ones pass, and a missing argument or
// file is a usage error. TestTofuDownloadHasTimeouts (tofudownload_test.go,
// issue #434) runs dev/tofu.sh in a temporary tree with a fake curl first on
// PATH and requires --connect-timeout and --max-time on every download; it
// writes temporary files only: no tofu, no network.
// TestInfraWorkflowCurlsHaveTimeouts (workflowcurl_test.go, issue #795) globs
// every workflow under .github/workflows and requires --proto '=https',
// --tlsv1.2, a positive --connect-timeout and --max-time on each curl, no flag
// given twice, and --retry-max-time exactly when the curl retries (--retry):
// without --retry the budget is inert and would only mislead.
// TestInfraWorkflowCurlBudgetsFitTheirTimeouts adds up each curl's worst case,
// --max-time alone, plus --retry-max-time when it retries, times the passes of
// each shell loop it runs in (declared in the test per loop line, nested
// loops multiplied, an undeclared loop reported); in a step that runs a curl,
// the step's GNU timeout commands count too. Each step's and each job's sum
// must stay strictly below its timeout-minutes (GitHub's 360 for a job that
// names none). The workflow tests read the workflows' text and write nothing:
// no network.
//
// A curl that waits for a stalled connection, or for a server that stops
// sending, has no deadline of its own, and --retry repeats a whole attempt: a
// call's worst case is --max-time alone while it does not retry, and
// --max-time plus --retry-max-time while it does, because the last attempt
// may start just before the retry budget runs out and then take a full
// --max-time, as the budget comments of the workflows state theirs. curl's own
// backoff sleeps between attempts sit outside that sum, so
// the margin each workflow's timeout leaves absorbs them. A run whose
// downloads stall past its step's or its job's timeout-minutes is killed
// there, and what it did is lost. A step's GNU timeout commands wrap a tool
// the way --max-time wraps a download, so their durations are part of its
// budget too: a step that downloads for 1020 seconds and then lets trivy fetch
// its vulnerability database for 10 minutes needs 1620 seconds of its
// timeout-minutes, not 1020.
//
// These checks read the workflows as text, through the small part of YAML
// they need - a job under jobs: at two spaces, its keys at four, its step
// items at six, a step's keys at eight, the lines of a step's run:, env: or
// with: block deeper still - because the module holds no YAML reader, its
// tests included. Only a run: block's lines are a script: the scan tells it
// from an env: or a with: block beside it by the key that opened the block,
// walks each script line's loop opens and closes in the order it writes them,
// and reports a loop it cannot pair - a do: on a line of its own or with a
// command or a comment after it, an opener continued on a backslash, a
// C-style for - rather than count one pass of it (issue #814). A run: key,
// quoted or not, opens the script whatever follows it on its line (a block
// indicator, an anchor, a tag, a comment or a command). Wherever the scan is
// unsure it counts more passes or reports, never fewer (issue #814):
//
//   - A loop's for, while or until and its do are read off the raw line, so
//     one inside a string (bash -c "for ...") or after a $'..\'..' or a
//     string the previous line opened is still seen. They are read at a
//     command start: the line's first word, or a word after a ;, &, |, (, ),
//     backtick or quote, after a { written as a word of its own, or after a
//     then, else, do, time or ! that itself starts a command.
//   - A done closes a loop only when read outside strings and comments, at a
//     stricter command start: first on its line, or after a ;, &, |, ( or
//     backtick, a { word, or a then, else, do, time or ! (no ")" or quote).
//     "echo done" closes nothing, and inside case ... esac neither does a
//     "done)" pattern. A string or a substitution a line leaves open carries
//     into the next line, which starts inside it, so a done in a string that
//     spans lines closes nothing either; a comment ends the line with them as
//     they stand. A # after a { starts no comment, so a ${#arr[@]} length
//     hides nothing of its line.
//   - No loop word (for, while, until, do, done, case, esac) written inside
//     arithmetic, outside a $( ... ) written in it, is read: in
//     (( done = n << 1 )) done names a variable (issue #835).
//   - No loop word of a heredoc's body (<<WORD, <<-WORD, <<'WORD', <<"WORD")
//     is read, up to its terminator line: the word alone, past the literal
//     block's own indentation and, for <<-, the line's leading tabs, so an
//     indented "  EOF" ends no <<EOF. A << inside arithmetic, $(( ... )) or
//     (( ... )), is a shift and opens none. Whether a (( is arithmetic the
//     first ) on its line that closes no bracket opened inside it decides, as
//     bash reads it: followed by a second ) it is the arithmetic's )); alone,
//     the (( is nested subshells, whose << opens a heredoc. A line that ends
//     before that ) carries the arithmetic open into the next lines, where a
//     << is still a shift (issue #835). Bash starts no comment inside
//     arithmetic, so a line whose # the scan reads as a comment while the
//     innermost region open there is an arithmetic, with no $( ... ) inside
//     it, is reported, not carried. A $( ... ) inside arithmetic is read as
//     one unit, whose case and esac count only at a command start, as a done
//     does, and a case also after a !, a time, a time -p, a time -- or
//     a time -p --, after an if, elif, while or until, and right after the
//     close of a case pattern, whether written "a)" or "(a)", never after
//     a substitution's ")", where it is an argument (issue #846), so its case
//     patterns' ")" close nothing of it and "grep -c case" opens no case; a
//     << in it opens a heredoc. Each (( is decided once per line, so deep
//     nesting reads in time. A heredoc a script never ends is reported, and so
//     are an arithmetic it never closes and one a later line ends with a ) and
//     no )), which bash would have read as subshells.
//   - Only a literal block (run: |, |-, |+, or nothing but a comment on its
//     key's line) is read line by line. A curl or
//     a timeout command in a run: value YAML folds into one line - a command
//     on the key's line with deeper lines under it, a folded >, a quoted value
//     spanning lines - is counted and reported as one the scan cannot place; a
//     one-line run: in YAML quotes is read without them, a " #" comment after
//     its closing quote included.
//   - A curl or a timeout command on any other line of a job that is no
//     script line - a key's line, a step written as a flow mapping, a block
//     under another key - is reported as one the scan cannot place, except
//     under an env: (a value no shell runs) and a timeout under a with:.
//   - A timeout-minutes key is read quoted or not.
//
// What it still reads more than a shell does: a loop's opener word in a string
// at a command start ("echo 'a; for b'") is reported as a loop, and
// "for f in $(a; b); do" as one with no "; do" to pair, a curl or a timeout
// command written inside a heredoc's body is still found and counted. Accepted
// limits (issue #835): a string still open when its script ends is not
// reported, which hides no loop while loop openers are read off the raw line;
// and a script with CRLF line endings never ends its heredocs (their
// terminator line reads "EOF\r"), which is reported, not passed over, and the
// workflows are LF. What it does not read at all, out of scope: an eval of a
// variable, a repeat that xargs or another program makes, and a loop hidden in
// a variable or a function defined elsewhere. It counts only loops written
// "for ...; do" on one line.
// Nothing here runs a shell or a curl, and nothing of it reaches the network.
//
// Every test that runs the Makefile runs the make SHIFT2EU_TEST_MAKE names
// (make_test.go, issue #314), make when it is unset, so the suite can run under
// the Mac's /usr/bin/make, GNU Make 3.81, which reads some recipes differently
// from the make 4.x of the VM and CI (issue #437). The make-381 job of
// .github/workflows/make381.yml runs the package on macOS with it set to
// /usr/bin/make and SHIFT2EU_TEST_MAKE_VERSION=3.81 when a change touches a
// make path, and on a weekly schedule whatever changed (issue #1009). The make
// paths: a file named makefile or GNUmakefile in any case, or ending in .mk,
// anywhere in the tree; anything under mk/, test/devenv/ or dev/;
// infra/tofu.yaml, anything under infra/site/, go.mod and make381.yml itself.
// The workflow's Make 3.81 job gathers the outcome into one check: it fails
// unless the decide job succeeded and the macOS job succeeded or was skipped
// because the decision was make=false. With SHIFT2EU_TEST_MAKE_VERSION set,
// TestTestMakeIsTheVersionNamed checks that make --version reports that release
// and, for 3.81, that a # line inside a continued recipe ends the recipe there,
// as on the Mac. Without it the test skips. Every make run of runMakeIn goes
// through runBounded (boundedrun_test.go, issue #512): after makeRunBound it
// kills make's whole process group and fails the test naming the command, its
// directory and what it wrote, so a blocked make cannot run into go test's
// package timeout, which names nothing; a make that exited on its own before
// the bound is never reported as a timeout. runMakeIn fails the test on every
// error but nil and make's own *exec.ExitError (makeRunFailure): a timeout, a
// grandchild holding the pipes past the wait delay or a make that never
// started cannot pass a test that expects a refusal. TestRunBounded pins that
// runner, TestMakeRunFailure that classification. TestTestsRunMakeThroughMakeProgram
// (makeprogramscan_test.go) refuses a literal make handed to exec.Command or
// exec.CommandContext in the package's test files, a guard against a test
// that runs make by accident: it catches the literal "make" or "gmake", not a
// program name built any other way.
//
// The package has no production code. The test runs in make test, make check
// and CI's make test (test-race, with the race detector) and make cover
// (test-cover), without the network or credentials.
package devenv

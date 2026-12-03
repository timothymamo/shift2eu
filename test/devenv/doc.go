// Package devenv holds the checks of the development environment's files under
// dev/ and of the Makefile's VM targets that need no tool beyond Go and the
// shell: among them the broken Lima templates the validate-template job of
// .github/workflows/vm-tools.yml must see Lima refuse (issue #137), and the
// swap file dev/lima.yaml provisions (issue #294). It also pins that the shell
// blocks of docs/dev-environment.md hold no `!` interactive zsh would expand
// as a history event (zshhistory_test.go, issue #335), that the host targets
// that load the VM's credentials refuse a host clone .envrc that reads a
// parent, and a .envrc or .env in or above the workspace, before they run
// anything and without printing a value (envrcguard_test.go, issue #402), and
// that dev/infra-rules.sh holds the static rules of infra/'s OpenTofu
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
// --max-time, as the budget comments of .github/workflows/vm-tools.yml state
// theirs. curl's own backoff sleeps between attempts sit outside that sum, so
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
//     does, and a case also after a !, a time, a time -p, a time -- or a
//     time -p --, after an if, elif, while or until, and right after the
//     close of a case pattern, whether written "a)" or "(a)", never after a
//     substitution's ")", where it is an argument (issue #846), so its case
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
// TestVMToolsWorkflowChecksTheOtelcolPins and
// TestVMToolsPinCheckCatchesTheRegressions (vmtoolspins_test.go, issue #791)
// read the "VM tools" workflow's verify-pins job and pin that it downloads each
// otelcol-contrib archive of the pinned release (never its .sha256 file),
// verifies its keyless signature, checks its pin for both architectures and
// exits what it recorded, against the job and mutated copies of it.
//
// The swap tests (limaswap_test.go) pin the template's swapSize param and run
// its one system provision step that names PARAM_swapSize under bash, against
// a fake guest root (SHIFT2EU_SWAP_ROOT) with fakes of fallocate, chmod,
// mkswap, swapon, swapoff, sysctl and df first on PATH, unprivileged.
//
// The apt tests (limaapt_test.go, issue #498) read the template's provisioning
// and pin that one system step writes the apt drop-in of timeouts and retries
// before every apt-get call, and that the ubuntuMirror param is read by one
// step that rewrites the archive URIs of ubuntu.sources before the first
// apt-get update, and the opt-in ubuntuSecurityMirror param (issue #790) by
// that same step, for the security URIs; with the vm-up tests, that make vm-up
// and make vm-create pass UBUNTU_MIRROR and UBUNTU_SECURITY_MIRROR to limactl
// as those params, read raw and validated before limactl runs.
// TestAPTSourcesStep (limaaptstep_test.go) runs that same step under bash
// against a fake guest root (SHIFT2EU_APT_ROOT) with no root and nothing
// faked, and pins the drop-in it writes and every rewrite of ubuntu.sources:
// one URI or several on a URIs line, the security stanzas it leaves alone
// unless the security mirror is set, the country mirrors it leaves alone, each
// set mirror that finds no URI of its own as a failure, the default mirrors as
// no change, and a second run. For issue #794 they also pin the drop-in's
// budget - its timeout and retries keep a stalled or dead mirror's index fetch
// inside Lima's boot limit, as measured against apt 3.2 - and that the
// provisioning's apt-get update carries --error-on=any.
//
// The fd tests (limafd_test.go, issue #800) pin that the system step's apt
// package list installs fd-find and that a system step links /usr/local/bin/fd
// to /usr/bin/fdfind after that install, and that a user step force-removes
// pi's own ~/.pi/agent/bin/fd and rg at every boot, so pi finds apt's binaries
// on the PATH and never downloads or keeps its own.
//
// TestLimaProbeNeverRunsTheGHWrapper (limaprobe_test.go, issue #479) reads the
// template's readiness probe and pins that no command of it runs the gh
// wrapper, which refuses without the agents App's token that exists only after
// the VM does; that it checks the real gh's attestation subcommand; and that
// it checks the wrapper with test -x and sh -n instead of running it.
//
// Each template in dev/testdata/lima-invalid is dev/lima.yaml with one known
// breakage, and beside it a .expect holds the text Lima's refusal of it must
// contain. TestInvalidLimaTemplatesDifferOnlyByTheirBreakage pins that each
// template is exactly dev/lima.yaml with its one-line edit applied, and that
// its .expect holds its case's refusal text and one newline.
// TestInvalidLimaTemplatesHaveACase pins that the directory holds one template
// and one .expect for every case and nothing else. A template that differed in
// more than its breakage could be refused for another reason, and one left
// behind when dev/lima.yaml changes would no longer test the real template.
// Since dev/lima.yaml itself must pass the same job, a refusal of a template
// can then only come from its breakage, and the job checks it is the one its
// .expect names. With -update the first test writes the templates and the
// .expect files from dev/lima.yaml and the cases instead of comparing.
//
// The package also pins the Makefile's VM targets as rules rather than through a run of one of them
// (makerules_test.go): every recipe that reads LIMA_INSTANCE runs $(LIMA_INSTANCE_CHECK) first and nothing but
// the check expands the name at make level (issue #313), and every recipe line that calls limactl puts
// $(VM_SHELL_ENV) before it (issue #326, item 2). The parser is pinned with synthetic Makefile texts, and the
// LIMA_INSTANCE targets of the behavioural tests come from it, so a target added to the Makefile is tested
// without anyone adding it to a list. TestVMUpSetsTheGitHooksInTheVM pins that vm-up re-sets the main checkout's
// core.hooksPath inside the VM on every start (issue #326, item 1), and
// TestMakeRunsLimactlWithoutTheAgentsAppVariables that the App's variables stay out of the environment of every
// limactl those targets run (item 2). TestProtectMainCheckSaysWhenJqCannotRun (gatecheck_test.go) pins that the
// gate check says when jq itself cannot run, with the jq's path and its error, instead of blaming GitHub's
// answer (issue #321).
//
// The 1Password tests (optoken_test.go, PRD #730 milestone 1, ADR 0052) pin that the service account's token, which
// `op run` hands make, never reaches the VM, Lima or the token refresher: vm-env-check and vm-env refuse an OP_ name
// in VM_ENV and a value that is still an unresolved op:// reference before any limactl call, a merge drops every
// OP_ line of the VM's daemon.env with a warning that names it and never a fragment of a kept line's value, every
// limactl of every host target runs without any OP_ variable (by prefix: the fake limactl records the OP_ names of
// its own environment and two controls, OPX_KEEP and MY_OP_KEEP, sandbox_test.go), the limactl that
// dev/agents-app-token.sh calls for make agents-token and make agents-token-refresh among them, which still gets
// the agents App's three variables, no limactl runs when the filter's awk cannot run (fail closed), limactl start
// and limactl shell --start run without the default VM_ENV credentials, the refresh agents-token-refresh-start
// starts and the plist agents-token-refresh-install renders hold no OP_ variable, no sentinel value reaches any
// output, recorded environment, daemon.env or plist, and dev/lima.yaml installs no `op`. The refusal hint's 1Password
// causes are pinned beside the Keychain's (decksetup_test.go, vmcreate_credentials_test.go).
//
// Every test that runs the Makefile runs the make SHIFT2EU_TEST_MAKE names
// (make_test.go, issue #314), make when it is unset, so the suite can run under
// the Mac's /usr/bin/make, GNU Make 3.81, which reads some recipes differently
// from the make 4.x of the VM and CI (issue #437). The make-381 job of
// .github/workflows/ci.yml runs the package on macOS with it set to
// /usr/bin/make and SHIFT2EU_TEST_MAKE_VERSION=3.81; with that variable set,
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
// program name built any other way. On
// macOS the fake VM's PATH starts with a GNU-style ln -T shim (sandbox_test.go,
// gnuLnT), as the VM is Linux and BSD ln has no -T.
//
// The package has no production code. The test runs in make test, make check
// and CI's make cover, without the network or credentials; whether Lima
// refuses each template is checked by the job, with the pinned Lima.
package devenv

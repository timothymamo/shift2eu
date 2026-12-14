// Package calledcheck holds the called AI review workflow check (issue #1000,
// ADR 0033's amendment): it reads the agent-ci commit the project's caller
// .github/workflows/ai-review.yml pins, and holds agent-ci's called workflow
// at that commit to the properties the AI review's safety rests on.
//
// Pin reads the caller: exactly one line
// `uses: timothymamo/agent-ci/.github/workflows/ai-review.yml@<40 hex> # vX.Y.Z`,
// the shape test/lint's aireviewworkflow_test.go pins, and returns the commit.
// A branch, a tag, a short commit, no version comment, no pin or two pins is an
// error.
//
// Check reads the called workflow and returns one Violation per broken rule,
// sorted by line and then rule:
//
//   - checkout-ref: no step checks out the pull request's code. A checkout with
//     ref: or repository: holds both, exactly agent-ci at the called commit
//     (${{ job.workflow_repository }} and ${{ job.workflow_sha }}); no step line
//     names github.event.pull_request.head., github.head_ref, refs/pull/ or
//     pull/${{.
//   - guard: every job's if: is a chain of && alone, with no || and no
//     parenthesis, holding the event (pull_request_target), the draft and the
//     fork conjuncts; other conjuncts can only narrow it.
//   - environment: every job names the environment ai-review, as a plain
//     scalar.
//   - secret-before-build: in every job, the reviewer's build (go build of
//     ./ci/aireview) and the Claude Code CLI's install
//     (install-claude-code.sh) run before any step whose lines name a secret or
//     a step's token output in an expression or mint an App token, and no
//     expression outside the steps names either: nothing that holds a secret
//     runs before the code that will hold it is built and installed.
//   - unreadable: the document is outside the subset this reader follows: a
//     tab, a second document, a directive, an anchor, an alias, a merge key, a
//     tag, a flow collection (but permissions: {}), a duplicate key, a key it
//     cannot read, a step key a workflow step does not have, no jobs, or a job
//     with no steps. Only the first such line is reported, and no other rule is
//     run: a document the reader cannot follow tells it nothing, so it fails
//     closed.
//
// The reader is a line reader for the subset of YAML a workflow uses (block
// mappings, block sequences, plain and quoted scalars, literal and folded
// block scalars); it cannot use test/internal/yamlread, which Go's internal
// rule keeps out of reach.
//
// The package does no I/O of its own: it reads the bytes it is given.
// ci/aireviewcall reads the files. A message may quote a line of the file as
// it is; the caller escapes it before it prints it.
package calledcheck

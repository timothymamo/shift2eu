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
// sorted by line and then rule. Every value a rule compares (uses:, ref:,
// repository:, environment:, if:) is read unquoted, and an expression's
// bracket dereference by a quoted name (['name']) is read as .name. The rules
// are allow-lists where they can be: agent-ci's file is pinned by commit, so a
// pin bump that changes what they hold fails the check until it is reviewed.
//
//   - action: every step's action (in any case) is one of actions/checkout,
//     actions/setup-go and actions/create-github-app-token, each at a 40-hex
//     commit: the actions agent-ci's file at c247fc5f runs.
//   - checkout-ref: no step checks out the pull request's code. An
//     actions/checkout with ref: or repository: holds both, exactly agent-ci
//     at the called commit (${{ job.workflow_repository }} and
//     ${{ job.workflow_sha }}); any other action named checkout is a
//     checkout-ref violation, not an action one. Outside the job's if:, a
//     step names the event's payload or the head branch
//     (github.event, github.event.*, github.head_ref) only as
//     github.event.pull_request.number, and only as the value of an env:
//     variable that no script line of the job names (the review step's
//     AI_REVIEW_PR_NUMBER, which the reviewer reads). No step line names
//     refs/pull/, pull/<x>/head, pull/<x>/merge or pull/${{, the runner's
//     GITHUB_HEAD_REF, GITHUB_BASE_REF or GITHUB_EVENT_PATH (any case), the
//     event file's path (_github_workflow, event.json), or runs gh pr
//     checkout, gh pr diff, gh pr view or git apply; no script line names git
//     as a word (agent-ci's file runs none). In a step's expressions (a bare
//     if: and env: included), github appears only as
//     github.<member>, the member one of event_name, repository, run_id,
//     run_attempt, server_url and token (event and head_ref held as above):
//     never bare (toJSON(github)), never github[...] by anything but a quoted
//     literal, never github.event_path. An actions/checkout's with: keys are
//     read in any case (Ref: is ref:), and two that differ only in case are a
//     violation.
//   - guard: every job's if: is a chain of && alone, with no || and no
//     parenthesis, holding the event (pull_request_target), the draft and the
//     fork conjuncts; other conjuncts can only narrow it.
//   - environment: every job names the environment ai-review, as a plain or
//     quoted scalar.
//   - secret-before-build: in every job, the reviewer's build (the step whose
//     whole script is agent-ci's build line, go build -trimpath -o
//     "${RUNNER_TEMP}/aireview" ./ci/aireview) and then the Claude Code CLI's
//     install (the step whose whole script is agent-ci's install line) run
//     before any step whose lines, in an expression, name a secret,
//     github.token or any steps reference but
//     steps.claude-code-pin.outputs.version and .integrity (toJSON(steps)
//     included), or mint an App token, and no expression outside the steps
//     names either: nothing that holds a secret runs before the code that
//     will hold it is built and installed. A comment, an echo or an if false
//     block naming the build or the install counts as neither. Both steps are
//     held to their whole shape at c247fc5f (stepSpec): besides name:, the
//     build holds exactly working-directory: agent-ci, env: (GOFLAGS
//     -mod=readonly, GOPROXY off, GOTOOLCHAIN local) and run:, the install
//     exactly env: (the pin step's two outputs) and run:; a step with either
//     script and any other key (if:, shell:, ...), directory or env value is
//     a violation at that line, and counts only when no step of the right
//     shape has the script. Expressions are scanned with their single-quoted
//     string literals skipped, over as many lines as they run, so a '}}'
//     inside one closes none; an if: without ${{ }} is an expression whole.
//   - unreadable: the document is outside the subset this reader follows: a
//     tab, a second document, a directive, an anchor, an alias, a merge key, a
//     tag, a flow collection (but permissions: {}), a duplicate key, a key it
//     cannot read, a top-level key other than name, on, permissions and jobs,
//     a job key other than name, if, runs-on, timeout-minutes, environment,
//     concurrency, permissions and steps (exactly the keys agent-ci's file at
//     c247fc5f holds: a workflow or job env:, defaults:, container:,
//     services:, strategy:, ... would reach every step past the step-level
//     rules), a step key a workflow step does not have, a step's uses: that
//     is a block scalar or a double-quoted scalar with an escape, a with: or
//     a step's env: that is no block mapping, a step env: value that is a
//     block scalar (>, |, with any chomping indicator) or a collection, whose
//     lines the rules would not scan, an expression opener (${{) on any line
//     under the top-level on: (comments included: a workflow_call input's
//     default or description would reach a step as inputs.<name> past the
//     rules, which scan the jobs alone; agent-ci's file at c247fc5f holds
//     none there), any backslash on those lines (a double-quoted escape,
//     \x24, \u0024, \U00000024 or the brace as \x7b, spells the opener
//     without its bytes; the real on: holds no backslash), no jobs, or a job
//     with no steps. Only the
//     first such line is reported, and no other rule is run: a document the
//     reader cannot follow tells it nothing, so it fails closed.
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

package check_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// This file runs the two model-free steps of .github/workflows/scheduled-security-audit.yml - the record
// step, "Record the upload action's digests", and the verify step, "Verify the upload action's digests" -
// as the workflow ships them, over a fixture tree that stands in for the hosted runner's /home/runner and
// for /srv/audit (issue #847). The steps' text is no copy of a pin: it is read from the workflow at test
// time, so the test holds what the workflow does and not what a pin says about it.
//
// The tree is the layout the hosted runner installs, actions-runner/cached/2.338.2/: the runner root R is
// three directories below /home/runner, its bin/Runner.Worker at depth 5 and a node,
// R/externals/node*/bin/node, at depth 7, so R is four directories above a node; its nodes are four -
// node20 and node24 with the release's six npm, npx and corepack links and the nested lib/node_modules
// directories those point into, and node20_alpine and node24_alpine with no lib/ at all. A -maxdepth 6
// search of /home/runner never reaches them, so the record step found no node, its digest guard refused
// every scheduled run on the hosted image, and the lib/node and link searches were vacuous for the same
// reason (issue #847's audit finding H1).
//
// Since issue #853 the two steps bind R to the Runner.Worker that executes them, through the step shell's
// process ancestry: /proc/$PPID/exe, or the exe of the first ancestor named Runner.Worker, bounded, and the
// worker must sit at /home/runner/actions-runner/cached/<version>/bin/Runner.Worker. The tree therefore runs
// each step under a copy of the shell at R/bin/Runner.Worker, whose child the step's shell is; a case that
// moves the copy runs the step under it where it stands, and a case about a step no Runner.Worker runs puts
// it below more shell frames than the walk climbs (tree.ancestryFrames), so the walk cannot climb into
// the process that runs the test - in CI the job's own Runner.Worker - and the refusal is the none branch.
// The other cached runner versions the image keeps are no root the steps read: the one that executes it.
//
// The steps read /home/runner and /srv/audit by their literal paths, which a test cannot write: the one
// rewrite this file makes puts the tree's temporary root in their place, and it drops the root ownership
// sudo gives the manifests, which a test that runs as the runner's user cannot set. Every other word of
// the script runs as it ships. A step that still runs sudo fails the test rather than waiting on a
// password prompt.

const (
	// auditStepWorkflow is the workflow whose two model-free steps this file runs.
	auditStepWorkflow = "../../../../.github/workflows/scheduled-security-audit.yml" //nolint:gosec // G101: the workflow's path, no credential

	// auditStepUploadAction is the commit the model job pins actions/upload-artifact to: the directory the
	// runner unpacks the action into under work/_actions, as the tree puts it in place.
	auditStepUploadAction = "cf430e030ddbb5b0abf93d22962f4752f3646cd9"

	// auditStepLimit bounds one step's run: a step that reads a FIFO it mistook for a node ends on this
	// limit with a failure the case reports, rather than hanging the package's test binary.
	auditStepLimit = 2 * time.Minute

	// auditStepPrompt bounds a step a case requires to end promptly: the step's own timeout-minutes is
	// minutes away, so a step that ends on this limit is one that would not have ended at all (issue #847's
	// audit finding L1).
	auditStepPrompt = 20 * time.Second
)

// The canaries are the fixture's file contents and one environment variable's value: no step's output may
// print a file's bytes or an environment's value, only paths (the design's S4, issue #847).
const (
	auditStepNodeCanary     = "runner-node-bytes-canary"
	auditStepActionCanary   = "upload-action-bytes-canary"
	auditStepEnvCanaryName  = "SHIFT2EU_ARCH_TEST_STEP_CANARY"
	auditStepEnvCanaryValue = "environment-value-canary"
)

// auditRunnerTree is the fixture tree: the temporary directories that stand in for /home/runner and
// /srv/audit, the runner root R the record and verify steps must find, and the unpacked upload action.
type auditRunnerTree struct {
	// root stands in for /home/runner.
	root string
	// runner is R, root/actions-runner/cached/2.338.2, the directory whose bin/Runner.Worker names it.
	runner string
	// worker is R/bin/Runner.Worker, the copy of the shell that runs each step's shell as its child, so
	// that /proc/$PPID/exe of that shell is a Runner.Worker at the path the steps require (issue #853).
	worker string
	// audit stands in for /srv/audit, where the steps install their manifests.
	audit string
	// cache stands in for the runner image's own /opt/runner-cache, the directory the hosted runner links
	// R/externals into (issue #869). The rewrite puts it in place of that literal in the two steps.
	cache string
	// owner is the uid the two steps' owner check expects of the externals target, which the rewrite puts in
	// place of the uid 0 the shipped steps hard-code: the tree is the test's own uid's, never root's, since a
	// test that runs as the runner's user cannot own a file as root (issue #869).
	owner string
	// cacheOwner is the uid the two steps' ancestor check expects of the image's cache directory and of every
	// directory between it and the target, which the rewrite puts in place of the uid 0 the shipped steps
	// hard-code: a case about a cache directory another user owns expects the next uid, as the target's owner
	// row does (issue #869's review finding 3).
	cacheOwner string
	// targetStat is the command the two steps read the externals target's owner and its mode with, in the
	// test's copy of the step: the read the shipped step runs, unless a case substitutes one that fails, which
	// leaves both empty and which the rule refuses at the empty owner, or one that prints the owner alone,
	// which leaves the mode empty and which the rule refuses at the mode: the layout is refused rather than
	// passed for values no read gave (issue #869's audit finding S1, review finding 2).
	targetStat string
	// ancestorStat is the command the two steps read an ancestor cache directory's owner and its mode with, in
	// the test's copy of the step: the read the shipped step runs, unless a case substitutes one that fails, so
	// an ancestor whose owner and mode cannot be read refuses rather than passing for an untrusted directory,
	// and the verify step's own read shows that its stderr, which names the path the session chose, is dropped
	// (issue #869's review round 2, review round 3).
	ancestorStat string
	// temp stands in for $RUNNER_TEMP, root/work/_temp.
	temp string
	// action is the upload action's unpacked directory, root/work/_actions/actions/upload-artifact/<commit>.
	action string
	// scripts is where each step's rewritten script is written, outside the two rewritten roots.
	scripts string
	// away is the directory a link drift moved a component of the runner root's path to, which is where the
	// worker the step runs under resolves to: the drifts that write a link record it, so a case names the
	// path the binding really found, and the path the refusal names is the worker's, never the /home/runner
	// prefix the refusal wants (issue #853's review round 2).
	away string
	// frames is the script a chain of nested live frames of the shell runs, each frame with one argument fewer
	// than the frame above it: the case about a step no Runner.Worker runs under puts its shell below them
	// (issue #853's review finding A).
	frames string
	// workerFrame is the script the innermost frame of the chain above a Runner.Worker runs to spawn that
	// Runner.Worker, which then runs the step's shell as its child: every step runAs starts is below the
	// frames, so a walk that climbs past a worker whose path it does not match ends inside them and never
	// reaches the process that runs the test, which in CI holds the job's own Runner.Worker (issue #1097).
	workerFrame string
}

// TestAuditRecordAndVerifyStepsHoldTheRunnerRelease pins the record and then the verify step over the tree
// the hosted runner installs (issue #847, issue #853): the record step binds R to the Runner.Worker that
// executes it, digests every node under R/externals with the upload action's files into
// /srv/audit/actions.sha256, and writes R and the nodes' paths into /srv/audit/node.paths; the verify step
// binds the same root, compares the node set and passes. Every path of the manifest is the file's readlink -f
// path, so a linked ancestor cannot move a digest off the path the steps read.
func TestAuditRecordAndVerifyStepsHoldTheRunnerRelease(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)
	record := tree.stepCode(t, auditModelRecordStep)
	verify := tree.stepCode(t, auditModelVerifyStep)

	out, err := tree.run(t, record)
	if err != nil {
		t.Fatalf("the record step over the tree the hosted runner installs - actions-runner/cached/2.338.2/externals/node*/bin/node, the release's six npm, npx and corepack links and the upload action under work/_actions - failed: %v, output %q: the step binds the runner root to the Runner.Worker that executes it, at actions-runner/cached/2.338.2/bin/Runner.Worker, and digests every node under R/externals, where a -maxdepth 6 search of /home/runner reaches none of them (issue #847, issue #853)", err, out)
	}

	nodes := tree.nodes()
	digests := tree.digests(t)

	var digested []string

	for path := range digests {
		if strings.Contains(path, "/externals/") {
			digested = append(digested, path)
		}
	}

	slices.Sort(digested)
	slices.Sort(nodes)

	if diff := cmp.Diff(nodes, digested); diff != "" {
		t.Errorf("the manifest's node digest lines differ from the nodes the runner installs (-want +got):\n%s\nthe record step digests every R/externals/node[!/]*/bin/node, each by its readlink -f path, and nothing else under externals (issue #847)", diff)
	}

	for _, node := range nodes {
		if got, want := digests[node], auditFileDigest(t, node); got != want {
			t.Errorf("the manifest's digest of %q is %q, want %q: each node's line is its file's sha256, by the path node runs from (issue #847)", node, got, want)
		}
	}

	for _, name := range []string{"action.yml", filepath.Join("dist", "upload", "index.js")} {
		path := filepath.Join(tree.action, name)

		if got, want := digests[path], auditFileDigest(t, path); got != want {
			t.Errorf("the manifest's digest of the upload action's %q is %q, want %q: the record step digests every file of the action's tree, so a replaced file's bytes are a change the verify step sees (issue #813, item 10)", path, got, want)
		}
	}

	tree.requireNodePaths(t, nodes)

	out, err = tree.run(t, verify)
	if err != nil {
		t.Fatalf("the verify step over the tree the record step just accepted failed: %v, output %q: it binds the same Runner.Worker's root, requires it to equal node.paths' root, recomputes the node set and requires it to equal node.paths' list, and only then reads the digests (issue #847, issue #853)", err, out)
	}
}

// auditTreeDriftKind is one way a case moves the tree out of the shape the record step recorded.
type auditTreeDriftKind int

const (
	// auditDriftLink turns a path into a symlink to what it was.
	auditDriftLink auditTreeDriftKind = iota
	// auditDriftDanglingLink puts a symlink to nothing in a path's place.
	auditDriftDanglingLink
	// auditDriftDirectory puts a directory in a path's place.
	auditDriftDirectory
	// auditDriftCreateDirectory makes a directory at a path that holds none, as node's third global folder
	// appears when a session plants it.
	auditDriftCreateDirectory
	// auditDriftFIFO puts a FIFO in a path's place.
	auditDriftFIFO
	// auditDriftRemove removes a path.
	auditDriftRemove
	// auditDriftNode writes a regular node binary at a path, as a session that added a node would.
	auditDriftNode
	// auditDriftEmptyDirectory replaces a directory's contents with nothing.
	auditDriftEmptyDirectory
	// auditDriftMovedRoot renames the runner root R, so the root the steps bind is no root the record step
	// recorded.
	auditDriftMovedRoot
	// auditDriftSymlinkAt puts a symlink to target at a path that holds nothing, as a session that plants
	// node's third global folder as a link, a node's path as one, or a link of its own in the upload
	// action's tree, would.
	auditDriftSymlinkAt
	// auditDriftWorkerMoved moves the Runner.Worker the steps run under, so the step's ancestry binds a
	// Runner.Worker the image keeps elsewhere than /home/runner/actions-runner/cached/<version>/bin
	// (issue #853).
	auditDriftWorkerMoved
	// auditDriftWorkerElsewhere moves the Runner.Worker the steps run under to another place the image may
	// keep it at - a path holding a control character, or a cached version directory whose own name holds one
	// - with the node the upload action runs on under the root that path names, so nothing but the binding's
	// version check can refuse the step. The worker is moved, never written afresh: exec refuses a file
	// another process may still hold open for writing ("text file busy"), so no case writes the shell it
	// then runs (issue #853's review findings B and C).
	auditDriftWorkerElsewhere
	// auditDriftRename renames a path, as a runner image whose externals layout changed would (issue #853's
	// item 9).
	auditDriftRename
)

// auditTreeDrift is one case of TestAuditRecordAndVerifyStepsRefuseTheRunnerTreeTheyCannotTrust: the
// mutation, the step or steps that must refuse it, and the parts of that refusal the case is about.
type auditTreeDrift struct {
	name string
	kind auditTreeDriftKind
	// at is the path the mutation changes, with the tree's paths as {root}, {actions-runner}, {cached},
	// {R}, {externals}, {node24}, {node20alpine}, {action}, {movedR} and {node22}: apply expands at before it
	// moves a link drift's path aside, so {away}, the directory the path moves to, cannot appear in at
	// (issue #853's final review).
	at string
	// target is the path the drifts that write a link or rename a path give it, with the tree's placeholders.
	target string
	// worker is the Runner.Worker the case runs the step under, with the tree's placeholders: the drifts that
	// move the worker run the step under it where it stands, and the empty value is the tree's own worker,
	// R/bin/Runner.Worker (issue #853).
	worker string
	// record is whether the record step must refuse the drift it meets before it runs.
	record bool
	// verify is whether the verify step must refuse the drift the session left after the record step
	// passed.
	verify bool
	// checks are the check phrases one of which the record step's refusal must name, as the steps print
	// them: "the runner root check", "the runner node check", "the link check", "the node global folder
	// check", "the manifest check", "the node set check", the record step's tree check and the tree
	// compare's sentence, never a bare word a step's prose happens to hold.
	checks []string
	// verifyChecks replaces checks for the verify step, whose refusals word the binding's branches of their
	// own: a nil slice keeps checks (issue #853's review round 2).
	verifyChecks []string
	// paths are the paths one of which must appear in the step's output, and in the refusal's own
	// ::error line where refusalLine is set; none is expected when it is empty. They hold the tree's
	// placeholders and, for the four root-path link drifts whose refusal is the binding's place branch - the
	// link at {actions-runner}, at {cached}, at {R} and at {root} - the {away} directory apply moved the path
	// to, which the refusal then names (issue #853's final review). A path the step prints with a control
	// character replaced by ? - the record step renders every name it refuses that way, so a name holding a
	// newline starts no second workflow command - is written with the ? in place of the character (issue
	// #853's review finding B).
	paths []string
	// verifyPaths replaces paths for the verify step where the step must name no session-controlled path
	// but the one the root-owned node.paths records (issue #847's audit finding M1): a nil slice keeps
	// paths, an empty one expects no path at all. Those same four root-path link drifts hold the recorded root
	// {R} here, where paths holds the {away} directory their refusal names (issue #853's final review).
	verifyPaths []string
	// refusalLine is whether the ::error line itself must name one of paths: it is unset for the drifts
	// whose first refusal is /usr/bin/sha256sum's own line, which names the path it cannot read.
	refusalLine bool
	// oneLine is whether the step's output must hold exactly one line that starts with ::: the step renders a
	// control character of a name it refuses as ?, so a name holding a newline starts no second workflow
	// command (issue #853's review findings B and C).
	oneLine bool
}

// TestAuditRecordAndVerifyStepsRefuseTheRunnerTreeTheyCannotTrust pins every way the tree the hosted runner
// installs departs from the one the steps can trust, one case at a time (issues #847 and #853): the record
// step refuses a link at any component from /home/runner down to a node, a node that is no regular file,
// node's third global folder, a Runner.Worker the image keeps out of
// /home/runner/actions-runner/cached/<version>/bin, a missing node24, an externals layout the node glob no
// longer matches, and a manifest that misses the action's code; and the verify step refuses the same drifts
// when the session leaves them between the two steps, a node added or removed, a root that moved, and a link
// added to the upload action's tree. Every refusal is an ::error title=Audit model:: line that names the check
// and the path, never a file's bytes and never an environment's value (the design's S4).
func TestAuditRecordAndVerifyStepsRefuseTheRunnerTreeTheyCannotTrust(t *testing.T) {
	t.Parallel()

	for _, drift := range auditRunnerTreeDrifts {
		if drift.record {
			t.Run("the record step refuses "+drift.name, func(t *testing.T) {
				t.Parallel()

				tree := newAuditRunnerTree(t)
				record := tree.stepCode(t, auditModelRecordStep)

				drift.apply(t, tree)

				out, err := tree.runAs(t, tree.workerOf(drift), record, auditStepLimit)
				tree.requireRefusal(t, "the record step", out, err, drift, false)
			})
		}

		if drift.verify {
			t.Run("the verify step refuses "+drift.name, func(t *testing.T) {
				t.Parallel()

				tree := newAuditRunnerTree(t)
				record := tree.stepCode(t, auditModelRecordStep)
				verify := tree.stepCode(t, auditModelVerifyStep)

				if out, err := tree.run(t, record); err != nil {
					t.Fatalf("the record step over the tree before the session failed: %v, output %q: the case changes the tree after the record step passed, so the tree it records is the one the runner installs (issue #847)", err, out)
				}

				drift.apply(t, tree)

				out, err := tree.runAs(t, tree.workerOf(drift), verify, auditStepLimit)
				tree.requireRefusal(t, "the verify step", out, err, drift, true)
			})
		}
	}
}

// workerOf is the Runner.Worker the drift's step runs under: the one the drift moved, where it says so, and
// the tree's own R/bin/Runner.Worker otherwise (issue #853).
func (tree *auditRunnerTree) workerOf(drift auditTreeDrift) string {
	if drift.worker != "" {
		return tree.expand(drift.worker)
	}

	return tree.worker
}

// auditRunnerTreeDrifts are the trees the steps cannot trust, one per case (issue #847's design, items 2 to
// 6, and issue #853's items 9 and 10): a link at any component of the path from /home/runner down to a node,
// a node that is no regular file, node's third global folder, a node set that misses node24, a manifest that
// misses the upload action's code, a node added or removed between the two steps, a root that moved, a link
// the session added to the upload action's tree, the executing Runner.Worker moved out of
// /home/runner/actions-runner/cached/<version>/bin, and an externals layout the node glob no longer matches.
// The other cached runner versions the hosted image keeps are no drift: they are the shape the steps read,
// which TestAuditRecordAndVerifyStepsBindTheExecutingCachedRunner pins.
var auditRunnerTreeDrifts = []auditTreeDrift{
	// A link on the way from /home/runner down to the worker shows as a worker elsewhere: /proc/<pid>/exe is
	// already the worker's real path, so the binding's ancestry finds it at the directory the link points at,
	// out of cached/, and refuses it in the place branch that names the worker it found. The path the case
	// asserts is that directory's, never the /home/runner prefix the refusal's "want" half spells, which
	// every such refusal holds whatever worker it found (issue #853's review round 2).
	{
		name:         "a link at /home/runner's actions-runner directory",
		kind:         auditDriftLink,
		at:           "{actions-runner}",
		record:       true,
		verify:       true,
		checks:       auditRefusalRootPlace,
		verifyChecks: auditRefusalVerifyRootPlace,
		paths:        []string{"{away}/cached/2.338.2/bin/Runner.Worker"},
		// The verify step names the root node.paths records instead, since the root the session left is the
		// session's (issue #847's audit finding M1).
		verifyPaths: []string{"{R}"},
		refusalLine: true,
	},
	{
		name:         "a link at the runner image's cached directory",
		kind:         auditDriftLink,
		at:           "{cached}",
		record:       true,
		verify:       true,
		checks:       auditRefusalRootPlace,
		verifyChecks: auditRefusalVerifyRootPlace,
		paths:        []string{"{away}/2.338.2/bin/Runner.Worker"},
		verifyPaths:  []string{"{R}"},
		refusalLine:  true,
	},
	{
		name:         "a link at the runner root, 2.338.2",
		kind:         auditDriftLink,
		at:           "{R}",
		record:       true,
		verify:       true,
		checks:       auditRefusalRootPlace,
		verifyChecks: auditRefusalVerifyRootPlace,
		paths:        []string{"{away}/bin/Runner.Worker"},
		verifyPaths:  []string{"{R}"},
		refusalLine:  true,
	},
	{
		// The runner's own externals link is the one link both steps allow, when it resolves to
		// R/externals.<version> (issue #867); this drift moves the directory out of the runner root, so the
		// link resolves elsewhere and is refused. The dedicated cases of
		// TestAuditRecordAndVerifyStepsRefuseTheRunnerExternalsLink pin the text the refusal prints.
		name:        "a link at the runner root's externals directory",
		kind:        auditDriftLink,
		at:          "{externals}",
		record:      true,
		verify:      true,
		checks:      auditRefusalExternalsLink,
		paths:       []string{"{externals}"},
		refusalLine: true,
	},
	{
		name:        "a link at node24",
		kind:        auditDriftLink,
		at:          "{node24}",
		record:      true,
		verify:      true,
		checks:      auditRefusalLink,
		paths:       []string{"{node24}"},
		refusalLine: true,
	},
	{
		name:        "a link at node24's bin directory",
		kind:        auditDriftLink,
		at:          "{node24}/bin",
		record:      true,
		verify:      true,
		checks:      auditRefusalLink,
		paths:       []string{"{node24}/bin"},
		refusalLine: true,
	},
	{
		name:        "a link at node24's bin/node",
		kind:        auditDriftLink,
		at:          "{node24}/bin/node",
		record:      true,
		verify:      true,
		checks:      auditRefusalLink,
		paths:       []string{"{node24}/bin/node"},
		refusalLine: true,
	},
	{
		name:        "a link at node24's lib directory",
		kind:        auditDriftLink,
		at:          "{node24}/lib",
		record:      true,
		verify:      true,
		checks:      auditRefusalLink,
		paths:       []string{"{node24}/lib"},
		refusalLine: true,
	},
	{
		name:   "a dangling bin/node in node24",
		kind:   auditDriftDanglingLink,
		at:     "{node24}/bin/node",
		record: true,
		verify: true,
		checks: []string{"the runner node check", "the link check", "the manifest check"},
		paths:  []string{"{node24}/bin/node"},
	},
	{
		name:   "a directory in node24's bin/node place",
		kind:   auditDriftDirectory,
		at:     "{node24}/bin/node",
		record: true,
		verify: true,
		checks: []string{"the runner node check", "the link check", "the manifest check"},
		paths:  []string{"{node24}/bin/node"},
	},
	{
		// The verify step reads no FIFO: a digest of one never returns, so the case runs the record step,
		// which must refuse the node before it digests anything.
		name:   "a FIFO in node24's bin/node place",
		kind:   auditDriftFIFO,
		at:     "{node24}/bin/node",
		record: true,
		verify: false,
		checks: []string{"the runner node check", "the link check", "the manifest check"},
		paths:  []string{"{node24}/bin/node"},
	},
	{
		name:        "node's third global folder, lib/node, in node24",
		kind:        auditDriftCreateDirectory,
		at:          "{node24}/lib/node",
		record:      true,
		verify:      true,
		checks:      auditRefusalGlobalFolder,
		paths:       []string{"{node24}/lib/node"},
		refusalLine: true,
	},
	{
		name:        "no node24",
		kind:        auditDriftRemove,
		at:          "{node24}",
		record:      true,
		verify:      true,
		checks:      auditRefusalNode,
		paths:       []string{"{node24}/bin/node"},
		refusalLine: true,
	},
	{
		// Issue #853's item 9: a runner image whose externals layout changed, so that
		// R/externals/node24/bin/node is no regular file, still fails closed. The node glob of both steps then
		// matches no node at all, and its literal, unmatched pattern is no regular file either: node24's own
		// requirement is what refuses the step, in the runner node check, before any node is digested or
		// compared.
		name:        "an externals layout with node24's bin renamed",
		kind:        auditDriftRename,
		at:          "{node24}/bin",
		target:      "{node24}/bin.renamed",
		record:      true,
		verify:      true,
		checks:      auditRefusalNode,
		paths:       []string{"{node24}/bin/node"},
		refusalLine: true,
	},
	{
		name:        "no upload-action files",
		kind:        auditDriftEmptyDirectory,
		at:          "{action}",
		record:      true,
		verify:      true,
		checks:      slices.Concat(auditRefusalTree, auditRefusalDigests, auditRefusalManifest),
		paths:       []string{"{action}"},
		verifyPaths: []string{},
	},
	{
		name:   "a node added between the record and the verify step",
		kind:   auditDriftNode,
		at:     "{node22}/bin/node",
		record: false,
		verify: true,
		checks: auditRefusalNodeSet,
	},
	{
		name:   "a node removed between the record and the verify step",
		kind:   auditDriftRemove,
		at:     "{node20alpine}",
		record: false,
		verify: true,
		checks: auditRefusalNodeSet,
	},
	{
		name: "the runner root moved between the record and the verify step",
		kind: auditDriftMovedRoot,
		at:   "{movedR}",
		// The step runs under the moved root's Runner.Worker, so the ancestry binds the root the session left
		// and the refusal is the one that compares it with node.paths (issue #853).
		worker: "{movedR}/bin/Runner.Worker",
		record: false,
		verify: true,
		checks: auditRefusalRoot,
		paths:  []string{"{R}"},
		// The moved root is a path the session left, so the verify step names the root node.paths records
		// instead (issue #847's audit finding M1).
		refusalLine: true,
	},
	{
		// Issue #853's item 10: the runner root is the Runner.Worker that executes the step, and the steps
		// require it at /home/runner/actions-runner/cached/<version>/bin/Runner.Worker, one directory below
		// cached. A worker the image keeps anywhere else - at /home/runner/decoy/bin/Runner.Worker, as a copy
		// of the hosted image's own would leave one, or one directory deeper than the version directory -
		// binds no root: both shapes fail closed rather than picking a root out of whatever the tree holds.
		name:        "the executing Runner.Worker under /home/runner's decoy directory",
		kind:        auditDriftWorkerMoved,
		at:          "{root}/decoy/bin/Runner.Worker",
		worker:      "{root}/decoy/bin/Runner.Worker",
		record:      true,
		checks:      auditRefusalRoot,
		paths:       []string{"{root}/decoy/bin/Runner.Worker"},
		refusalLine: true,
	},
	{
		name:        "the executing Runner.Worker one directory below the version",
		kind:        auditDriftWorkerMoved,
		at:          "{R}/x/bin/Runner.Worker",
		worker:      "{R}/x/bin/Runner.Worker",
		record:      true,
		checks:      auditRefusalRoot,
		paths:       []string{"{R}/x/bin/Runner.Worker"},
		refusalLine: true,
	},
	{
		// Issue #853's review finding B: a worker whose path holds a newline binds no root, and the refusal
		// renders the name's control character as ?, so the whole refusal stays one :: line that starts no
		// second workflow command. The row pins that rendering and the one-line property; it is no pin of the
		// version check's control character clause, since a worker at /home/runner/decoy is outside cached/ and
		// the check refuses it for the version it takes from no such path: the "a cached version directory
		// holding a newline" row below is the one that pins that clause (issue #853's review findings B and C).
		name:        "the executing Runner.Worker at a path holding a newline",
		kind:        auditDriftWorkerElsewhere,
		at:          "{root}/decoy\nx/bin/Runner.Worker",
		worker:      "{root}/decoy\nx/bin/Runner.Worker",
		record:      true,
		checks:      auditRefusalRootPlace,
		paths:       []string{"{root}/decoy?x/bin/Runner.Worker"},
		refusalLine: true,
		oneLine:     true,
	},
	{
		// Issue #853's review findings B and C: a cached version directory whose own name holds a newline is
		// no version one directory below cached, though the case pattern's * matches the newline as readily as
		// any other character, and neither is a version of "/proc"'s own dot entries. R/externals/node24 is
		// there, so nothing but the version check refuses the step.
		name:        "a cached version directory holding a newline",
		kind:        auditDriftWorkerElsewhere,
		at:          "{root}/actions-runner/cached/2.338\n2/bin/Runner.Worker",
		worker:      "{root}/actions-runner/cached/2.338\n2/bin/Runner.Worker",
		record:      true,
		checks:      auditRefusalRootPlace,
		paths:       []string{"{root}/actions-runner/cached/2.338?2/bin/Runner.Worker"},
		refusalLine: true,
		oneLine:     true,
	},
	{
		name:        "a link at node24's third global folder, lib/node",
		kind:        auditDriftSymlinkAt,
		at:          "{node24}/lib/node",
		target:      "{node24}/lib",
		record:      true,
		verify:      true,
		checks:      auditRefusalLink,
		paths:       []string{"{node24}/lib/node"},
		refusalLine: true,
	},
	{
		name:        "a link on the path of a node that is no node24",
		kind:        auditDriftLink,
		at:          "{node20alpine}/bin",
		record:      true,
		verify:      true,
		checks:      auditRefusalLink,
		paths:       []string{"{node20alpine}/bin"},
		refusalLine: true,
	},
	{
		// /home/runner itself a link: the worker the step runs under resolves out of it, so the binding finds a
		// worker outside cached/ and the record step's place branch names it.
		name:         "/home/runner itself a link",
		kind:         auditDriftLink,
		at:           "{root}",
		record:       true,
		verify:       true,
		checks:       auditRefusalRootPlace,
		verifyChecks: auditRefusalVerifyRootPlace,
		paths:        []string{"{away}/actions-runner/cached/2.338.2/bin/Runner.Worker"},
		verifyPaths:  []string{"{R}"},
		refusalLine:  true,
	},
	// The record step refuses a link anywhere in the upload action's tree, so the tree it installed holds
	// none; the verify step's compare refuses a link the session adds after it, whatever its name or target
	// holds - a space, which no field-separated entry list keeps apart from the entry around it, or a
	// newline, which only NUL-terminated entries keep in one entry (issue #847, round 4).
	{
		name:   "a link the session added to the upload action's tree",
		kind:   auditDriftSymlinkAt,
		at:     "{action}/dist/upload/link.js",
		target: "helper.js",
		record: false,
		verify: true,
		checks: auditRefusalTree,
	},
	{
		name:   "a link the session added whose name holds a space",
		kind:   auditDriftSymlinkAt,
		at:     "{action}/dist/upload/a b.js",
		target: "helper.js",
		record: false,
		verify: true,
		checks: auditRefusalTree,
	},
	{
		name:   "a link the session added whose target holds a newline",
		kind:   auditDriftSymlinkAt,
		at:     "{action}/dist/upload/link.js",
		target: "helper.js\nl {action}/dist/upload/second.js other.js",
		record: false,
		verify: true,
		checks: auditRefusalTree,
	},
}

// TestAuditRecordAndVerifyStepsPrintOnlyTrustedPaths pins issue #847's audit finding M1: after the model
// session, every path under /home/runner may be the session's, so the verify step's ::error lines name the
// fixed check, the counts the step found and the ones the root-owned node.paths records, and the recorded
// paths themselves - never a path the session left. The record step, before the session, may name the
// paths it finds, but with their control characters neutralised: a node name holding a newline and
// ::add-mask:: is one line of text, not two workflow commands.
func TestAuditRecordAndVerifyStepsPrintOnlyTrustedPaths(t *testing.T) {
	t.Parallel()

	// canary is the text a session-controlled name holds that no verify step's output may print.
	const canary = "canaryZZ"

	for _, tc := range []struct {
		name string
		// apply leaves the session's path in the tree after the record step passed.
		apply func(t *testing.T, tree *auditRunnerTree)
		// checks are the check phrases the refusal must name.
		checks []string
		// counts are the numbers the refusal's :: lines must hold: the ones the step found and the ones
		// node.paths records.
		counts []int
		// recorded is whether the refusal must name the root node.paths records.
		recorded bool
		// refuse is the text no output may hold.
		refuse string
	}{
		{
			name: "a node whose name holds a newline and an ::add-mask:: command",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepAddNode(t, tree, "node9\n::add-mask::x")
			},
			checks: auditRefusalNodeSet,
			counts: []int{5, 4},
			refuse: "add-mask",
		},
		{
			name: "a node the session added",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepAddNode(t, tree, "node"+canary)
			},
			checks: auditRefusalNodeSet,
			counts: []int{5, 4},
			refuse: canary,
		},
		{
			name: "a node the session added as a link",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepSymlink(t, filepath.Join(tree.runner, "externals", "node"+canary, "bin", "node"),
					filepath.Join(tree.runner, "externals", "node24", "bin", "node"))
			},
			checks: auditRefusalNodeSet,
			counts: []int{5, 4},
			refuse: canary,
		},
		{
			name: "a directory the session left unreadable in the upload action's tree",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepUnreadableDir(t, filepath.Join(tree.action, "dist", "xZZ"+canary))
			},
			checks: auditRefusalTree,
			refuse: canary,
		},
	} {
		t.Run("the verify step keeps "+tc.name+" out of its refusal", func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)
			record := tree.stepCode(t, auditModelRecordStep)
			verify := tree.stepCode(t, auditModelVerifyStep)

			if out, err := tree.run(t, record); err != nil {
				t.Fatalf("the record step over the tree before the session failed: %v, output %q: the case changes the tree after the record step passed, so the tree it recorded is the one the runner installs (issue #847)", err, out)
			}

			tc.apply(t, tree)

			out, err := tree.run(t, verify)
			if err == nil {
				t.Fatalf("the verify step passed over the tree with %s, want it to refuse: the path the session left is no path the root-owned node.paths records, so the root or the node set the step re-derives differs (issue #847)", tc.name)
			}

			if !strings.Contains(out, "::error title=Audit model::") {
				t.Fatalf("the verify step failed with %v, output %q, which holds no ::error title=Audit model:: line: every refusal of either step is that line (issue #847)", err, out)
			}

			lines := strings.Join(auditStepCommandLines(out), "\n")

			if !auditHoldsOneOf(out, tc.checks) {
				t.Errorf("the verify step's output %q names none of %v: the refusal names the check it is about (issue #847)", out, tc.checks)
			}

			for _, n := range tc.counts {
				if !auditHoldsNumber(lines, n) {
					t.Errorf("the verify step's refusal lines %q hold no %d: the refusal names the counts it found and the ones node.paths records, since the paths themselves are the session's (issue #847's audit finding M1)", lines, n)
				}
			}

			if tc.recorded && !strings.Contains(lines, tree.runner) {
				t.Errorf("the verify step's refusal lines %q name no %q: the root the refusal names is the one the root-owned node.paths records (issue #847's audit finding M1)", lines, tree.runner)
			}

			if strings.Contains(out, tc.refuse) {
				t.Errorf("the verify step's output %q holds %q, a name the model session left: after the session every path under /home/runner may be the session's, so the refusal prints only the check, the counts and the paths node.paths records, or prefixes of them (issue #847's audit finding M1)", out, tc.refuse)
			}
		})
	}

	// The record step runs before the session, so it may name the paths it finds; a name with a newline in
	// it must still be one line of text, so a session's name cannot complete a workflow command of its own.
	t.Run("the record step neutralises a node's name that holds a newline and an ::add-mask:: command", func(t *testing.T) {
		t.Parallel()

		tree := newAuditRunnerTree(t)
		auditStepAddNode(t, tree, "node9\n::add-mask::x")

		record := tree.stepCode(t, auditModelRecordStep)

		out, err := tree.run(t, record)
		if err == nil {
			t.Fatalf("the record step passed over a node whose name holds a newline and an ::add-mask:: command, want it to refuse: sha256sum escapes a name with a newline in it, so the manifest's coverage check reads no digest of the node and the step is one that digests a node its manifest does not cover (issue #847)")
		}

		lines := auditStepCommandLines(out)

		if len(lines) != 1 {
			t.Errorf("the record step's output holds %d lines that start with %q (%q), want exactly one: the paths it names carry their control characters neutralised, so a name holding a newline and ::add-mask:: is one line of text and no second workflow command (issue #847's audit finding M1)", len(lines), "::", lines)
		}

		if !strings.Contains(out, "::error title=Audit model::") {
			t.Errorf("the record step's output %q holds no ::error title=Audit model:: line: every refusal of either step is that line (issue #847)", out)
		}
	})
}

// TestAuditVerifyStepComparesTheTreeBeforeTheDigests pins issue #847's audit finding L1: the tree's entry
// list is read with no file's bytes, so the verify step compares it before /usr/bin/sha256sum --check
// reads the manifest. A FIFO in the upload action's tree, in place of a file the record step digested,
// makes sha256sum wait on its open; the tree compare refuses the entry's type first, so the step ends with
// its own refusal line rather than on its timeout-minutes, with the digest still waiting.
func TestAuditVerifyStepComparesTheTreeBeforeTheDigests(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)
	record := tree.stepCode(t, auditModelRecordStep)
	verify := tree.stepCode(t, auditModelVerifyStep)

	if out, err := tree.run(t, record); err != nil {
		t.Fatalf("the record step over the tree before the session failed: %v, output %q (issue #847)", err, out)
	}

	action := filepath.Join(tree.action, "action.yml")
	auditStepRemove(t, action)
	auditStepFIFO(t, action)

	out, err := tree.runWithin(t, verify, auditStepPrompt)

	if !strings.Contains(out, auditRefusalTree[0]) {
		t.Errorf("the verify step over the tree with a FIFO in the upload action's action.yml failed with %v, output %q, which names no %q: the tree compare reads no file's bytes, so it runs before /usr/bin/sha256sum --check reads the manifest, and a FIFO's open stops a digest from ending the step on its timeout-minutes (issue #847's audit finding L1)", err, out, auditRefusalTree[0])

		// Before the compare runs first the digest waits on the FIFO's open and the step's own limit ends
		// it with that child still waiting: a writer's open lets the child read EOF and exit.
		auditStepReleaseFIFO(t, action)
	}
}

// TestAuditRecordStepRefusesALinkInTheUploadActionsTree pins issue #847's round-4 decision: a digest covers a
// file's bytes alone, and a tree's entry list writes an entry's type, its path and a link's target as blank-
// separated fields, so a recorded link `/A/a b -> c` and a replacement `/A/a -> b c` print the same entry and no
// list of the tree can tell a link from another link with the spaces moved along it. Splitting the fields into
// records of their own does not work either, since sort -z would sort them apart. The pinned
// actions/upload-artifact ships no symlink at all, so the record step, before the model session, refuses any
// link in the action's tree with its own ::error line, one line of text whichever name the link holds, and the
// verify step's %y refuses a link the session adds afterwards (issue #847, round 4).
func TestAuditRecordStepRefusesALinkInTheUploadActionsTree(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// links are the paths the case makes links to, relative to the action's directory: "." is the
		// action's own directory, and a link deeper in the tree is one the action's files sit around.
		links []string
		// want are the paths the refusal line must name, relative to the action's directory, each with its
		// control characters rendered as ?; "." is the action's directory itself.
		want []string
	}{
		{
			name:  "a link beside the action's files",
			links: []string{"dist/upload/link.js"},
			want:  []string{"dist/upload/link.js"},
		},
		{
			// The name's space is what a field-separated entry list cannot keep apart from the entry
			// around it, so a link whose name holds one is the case the round's decision covers.
			name:  "a link whose name holds a space",
			links: []string{"dist/upload/a b.js"},
			want:  []string{"dist/upload/a b.js"},
		},
		{
			name:  "a link whose name holds a newline",
			links: []string{"dist/upload/a\nb.js"},
			want:  []string{"dist/upload/a?b.js"},
		},
		{
			// Issue #853's item 5: the search names every link it finds on one line, whichever names they
			// hold, so two links at once - one of them with a newline in its name - are still one ::error line.
			name:  "two links at once, one whose name holds a newline",
			links: []string{"dist/upload/one.js", "dist/upload/a\nb.js"},
			want:  []string{"dist/upload/one.js", "dist/upload/a?b.js"},
		},
		{
			// A link the search reaches deeper in the action's tree is found as the one beside its files is:
			// the search walks the whole tree, and the refusal names the link by its own path.
			name:  "a link deeper in the action's tree",
			links: []string{"dist/upload/nested/deep.js"},
			want:  []string{"dist/upload/nested/deep.js"},
		},
		{
			// The action's own directory as a link: find reads the starting point itself, so the tree check
			// names it and no file of the tree is read through it.
			name:  "the action's own directory a link",
			links: []string{"."},
			want:  []string{"."},
		},
	} {
		t.Run("the record step refuses "+tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)

			for _, name := range tc.links {
				if name == "." {
					away := tree.action + ".real"

					if err := os.Rename(tree.action, away); err != nil {
						t.Fatalf("os.Rename(%q, %q) = %v, want the action's directory moved aside where its link points (issue #853's item 5)", tree.action, away, err)
					}

					auditStepSymlink(t, tree.action, away)

					continue
				}

				auditStepSymlink(t, filepath.Join(tree.action, name), "helper.js")
			}

			out, err := tree.run(t, tree.stepCode(t, auditModelRecordStep))
			if err == nil {
				t.Fatalf("the record step passed over the upload action's tree with links at %q, want it to refuse: a link's target is the session's to choose, and an entry list of blank-separated fields prints two links whose names and targets hold blanks as the same entry, so the record step's tree check refuses every link before the session runs (issue #847, round 4)", tc.links)
			}

			lines := auditStepCommandLines(out)

			if len(lines) != 1 {
				t.Fatalf("the record step's output holds %d lines that start with %q (%q), want exactly one: the tree check's refusal is one ::error line that names every link by its path, its control characters rendered as ?, so no name of a link can start a second workflow command (issue #847, round 4, issue #853's item 5)", len(lines), "::", lines)
			}

			if !strings.Contains(lines[0], "::error title=Audit model::") {
				t.Fatalf("the record step failed with %v, output %q, whose one :: line is no ::error title=Audit model:: line: every refusal of either step is that line (issue #847)", err, out)
			}

			if !strings.Contains(lines[0], "the upload action's tree check") {
				t.Errorf("the record step's refusal line %q names no %q: the refusal names the tree check it is about, not the manifest or the runner checks the step ran before it (issue #847, round 4)", lines[0], "the upload action's tree check")
			}

			for _, want := range tc.want {
				path := filepath.Join(tree.action, want)

				if !strings.Contains(lines[0], path) {
					t.Errorf("the record step's refusal line %q names no %q: the tree check names every link's path, with each control character of it as ?, so the maintainer reads which links the action's tree holds (issue #847, round 4, issue #853's item 5)", lines[0], path)
				}
			}
		})
	}
}

// TestAuditRecordStepRefusesATreeItCannotRead pins issue #847's round-4 review finding S3: the record step runs
// before the model session and sets no PATH of its own, so it keeps find's own stderr - find's "Permission
// denied" line names a path the step's searches could not read, which is the maintainer's to repair - and its
// ERR trap's ::error line is what ends the step, never set -e's bare exit. The directory's mode is restored
// when the case ends, so no mode 000 entry outlives the test (issue #847).
//
// The ERR trap this case reaches is the one around the digests' group: its find walks the action's tree before
// the tree's link search and listing run, so a directory the step cannot read ends the step there. The trap
// around the link search and the listing is therefore unreachable through this step's own walks, and only the
// static recordTreeTrapped pin holds it (issue #853's item 6).
func TestAuditRecordStepRefusesATreeItCannotRead(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)

	locked := filepath.Join(tree.action, "dist", "locked")
	auditStepUnreadableDir(t, locked)

	out, err := tree.run(t, tree.stepCode(t, auditModelRecordStep))
	if err == nil {
		t.Fatalf("the record step passed over the upload action's tree with the unreadable directory %q in it, want it to fail: find's own status, under pipefail, reaches the step's ERR trap, which ends the step with its own ::error line (issue #847)", locked)
	}

	if !strings.Contains(out, "::error title=Audit model::") {
		t.Fatalf("the record step failed with %v, output %q, which holds no ::error title=Audit model:: line: every refusal of either step is that line, so a failed run is read as a refused check rather than set -e's bare exit (issue #847)", err, out)
	}

	if !strings.Contains(out, "the upload action's tree could not be read") {
		t.Errorf("the record step's output %q names no %q: the ERR trap around the step's searches ends it with the runbook line the maintainer recovers from (issue #847's round-4 review finding S3)", out, "the upload action's tree could not be read")
	}

	// The record step runs before the model session, so it keeps find's own stderr: the line names the
	// directory the step could not read, and it is find's line, never one of the step's own ::error lines.
	var named []string

	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, locked) {
			named = append(named, line)
		}
	}

	if len(named) == 0 {
		t.Fatalf("the record step's output %q names no %q: the step keeps find's own stderr, whose line names the directory the read failed on, for the maintainer to repair (issue #847's round-4 review finding S3)", out, locked)
	}

	if strings.HasPrefix(named[0], "::") {
		t.Errorf("the line naming %q is the workflow command %q, want find's own stderr: a path under /home/runner the model session left may not reach a :: line after the session, but the record step runs before it and keeps find's line as it is (issue #847's round-4 review finding S3)", locked, named[0])
	}
}

// TestAuditRecordAndVerifyStepsBindTheExecutingCachedRunner pins issue #853's item 10 over the shape the
// hosted runner has: the image keeps several cached runner versions, and the version that executes the job
// is the one both steps bind the runner root to. A second version with its own bin/Runner.Worker and its own
// nodes, the decoy under work/, a linked worker and a worker deep in the tree are no root either step reads:
// the record step passes and records the executing version's root alone, R and its four nodes, and the
// verify step, run under the same worker, passes over the tree the record step recorded.
func TestAuditRecordAndVerifyStepsBindTheExecutingCachedRunner(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		apply func(t *testing.T, tree *auditRunnerTree)
	}{
		{
			name: "a second cached runner version, 2.338.0, with its own nodes",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepCachedRunner(t, tree, "2.338.0")
			},
		},
		{
			name: "two more cached runner versions beside the executing one",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepCachedRunner(t, tree, "2.338.0")
				auditStepCachedRunner(t, tree, "2.338.1")
			},
		},
		{
			name: "a linked bin/Runner.Worker beside the runner root",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepSymlink(t, filepath.Join(tree.root, "decoy", "bin", "Runner.Worker"), tree.worker)
			},
		},
		{
			name: "a real bin/Runner.Worker deeper in the tree",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepFile(t, filepath.Join(tree.root, "a", "b", "c", "d", "bin", "Runner.Worker"), "deep runner worker\n")
			},
		},
	} {
		t.Run("both steps pass over "+tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)
			tc.apply(t, tree)

			record := tree.stepCode(t, auditModelRecordStep)
			verify := tree.stepCode(t, auditModelVerifyStep)

			if out, err := tree.run(t, record); err != nil {
				t.Fatalf("the record step over the tree with %s failed: %v, output %q: the runner root is the version directory of the Runner.Worker the step runs under, so every other Runner.Worker the tree holds is no root and no refusal (issue #853)", tc.name, err, out)
			}

			nodes := tree.nodes()
			digests := tree.digests(t)

			var digested []string

			for path := range digests {
				if strings.Contains(path, "/externals/") {
					digested = append(digested, path)
				}
			}

			slices.Sort(digested)
			slices.Sort(nodes)

			if diff := cmp.Diff(nodes, digested); diff != "" {
				t.Errorf("the manifest's node digest lines differ from the executing runner's nodes (-want +got):\n%s\nthe record step digests every R/externals/node[!/]*/bin/node of the version directory its own Runner.Worker names, and no node another cached version holds (issue #853)", diff)
			}

			tree.requireNodePaths(t, nodes)

			if out, err := tree.run(t, verify); err != nil {
				t.Fatalf("the verify step under the same Runner.Worker failed over the tree with %s: %v, output %q: it binds the same root and requires it to be node.paths' first line (issue #853)", tc.name, err, out)
			}
		})
	}
}

// TestAuditRecordAndVerifyStepsRefuseAStepNoRunnerWorkerRuns pins issue #853's item 10: the runner root is
// the version directory of the Runner.Worker that executes the step, so a step whose ancestors hold none
// refuses with its one runner root check line and exits non-zero, rather than picking a root out of whatever
// the tree holds. The step's shell runs below tree.ancestryFrames live frames of the shell, so the walk - the
// bound the steps' own line gives, ten ancestors at present - never climbs out of them into the process that
// runs the test, which in CI is the job's own Runner.Worker within ten ancestors: the refusal is the binding's
// none branch, never the place branch a real worker found elsewhere would draw (issue #853's review
// finding A).
func TestAuditRecordAndVerifyStepsRefuseAStepNoRunnerWorkerRuns(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)
	record := tree.stepCode(t, auditModelRecordStep)
	verify := tree.stepCode(t, auditModelVerifyStep)

	tree.requireFramedAncestry(t)

	out, err := tree.runFramed(t, record)
	requireOneRefusalLine(t, "the record step", out, err, auditRefusalNoWorker)

	if out, err := tree.run(t, record); err != nil {
		t.Fatalf("the record step under the runner's own Runner.Worker failed: %v, output %q (issue #853)", err, out)
	}

	out, err = tree.runFramed(t, verify)
	requireOneRefusalLine(t, "the verify step", out, err, auditRefusalNoWorker)
}

// TestAuditVerifyStepRefusesARunnerWorkerOtherThanTheRecordedOne pins issue #853's item 10 for the verify
// step: it binds the root to the Runner.Worker that executes it, as the record step did, and requires that
// root to be node.paths' first line. A step a cached version other than the recorded one runs therefore
// refuses before any digest is read, and its refusal names the root node.paths records, never the root it
// found, since after the model session every path under /home/runner may be the session's (issue #847's
// audit finding M1).
func TestAuditVerifyStepRefusesARunnerWorkerOtherThanTheRecordedOne(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)
	auditStepCachedRunner(t, tree, "2.338.0")

	record := tree.stepCode(t, auditModelRecordStep)
	verify := tree.stepCode(t, auditModelVerifyStep)

	if out, err := tree.run(t, record); err != nil {
		t.Fatalf("the record step over the tree the runner installs failed: %v, output %q (issue #853)", err, out)
	}

	out, err := tree.runAs(t, filepath.Join(tree.root, "actions-runner", "cached", "2.338.0", "bin", "Runner.Worker"), verify, auditStepLimit)
	requireOneRefusalLine(t, "the verify step", out, err, auditRefusalRoot)

	lines := auditStepCommandLines(out)

	if !strings.Contains(lines[0], tree.runner) {
		t.Errorf("the verify step's refusal line %q names no %q: the root it names is the one the root-owned node.paths records, the root the record step bound, never the root the step found after the session (issue #847's audit finding M1)", lines[0], tree.runner)
	}
}

// TestAuditRecordStepRefusesALinkedRunnerAncestor pins issue #853's item 12 end to end: a link on the way
// from /home/runner down to the Runner.Worker the step executes - /home/runner's actions-runner directory,
// the image's cached directory, R itself, or R/externals above the nodes - is refused by the record step
// with one ::error line, so the run stops before any digest is recorded of a path a link moved.
func TestAuditRecordStepRefusesALinkedRunnerAncestor(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		at     string
		checks []string
	}{
		{name: "a link at /home/runner's actions-runner directory", at: "{actions-runner}", checks: auditRefusalRoot},
		{name: "a link at the runner image's cached directory", at: "{cached}", checks: auditRefusalRoot},
		{name: "a link at the runner root itself", at: "{R}", checks: auditRefusalRoot},
		{name: "a link at the runner root's externals directory, above the nodes", at: "{externals}", checks: auditRefusalExternalsLink},
	} {
		t.Run("the record step refuses "+tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)
			record := tree.stepCode(t, auditModelRecordStep)

			drift := auditTreeDrift{kind: auditDriftLink, at: tc.at}
			drift.apply(t, tree)

			out, err := tree.run(t, record)
			requireOneRefusalLine(t, "the record step", out, err, tc.checks)
		})
	}
}

// auditStepExternalsVersion is the runner version the hosted image keeps in its cached directory: the
// runner's self-update script leaves R/externals a link to R/externals.<version>, the directory it
// unpacked that version's node binaries into (actions/runner src/Misc/layoutbin/update.sh.template, at
// 59540b3e), which is the layout the hosted image's run 47290371264 refused (issue #867).
const auditStepExternalsVersion = "2.338.2"

// TestAuditRecordAndVerifyStepsAcceptTheRunnerExternalsLink pins issue #867's positive half: exactly one
// link is allowed, R/externals to R/externals.<version>, whichever text the link holds (the self-update
// script writes the target's absolute path, a relative text names the same target), and every later check
// works on the resolved real paths: the node glob, each node's readlink -f check and its lib checks, the
// digests in /srv/audit/actions.sha256 and the paths /srv/audit/node.paths records. The runner root
// node.paths records stays R, the directory the two steps bound to the executing Runner.Worker.
func TestAuditRecordAndVerifyStepsAcceptTheRunnerExternalsLink(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// text is the link's own text: the self-update script writes the target's absolute path, as
		// `ln -s "$rootfolder/externals.$downloadrunnerversion" "$rootfolder/externals"` does, and a
		// relative text is the same link to the same target (issue #867). One trailing / names the same
		// directory and readlink -f strips it, so the rule strips one before the comparison rather than
		// refusing a spelling the hosted image may write (issue #867's review round 2).
		text func(tree *auditRunnerTree) string
	}{
		{
			name: "the self-update script's absolute link",
			text: func(tree *auditRunnerTree) string {
				return filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)
			},
		},
		{
			name: "a relative link",
			text: func(*auditRunnerTree) string {
				return "externals." + auditStepExternalsVersion
			},
		},
		{
			name: "the self-update script's absolute link text with a trailing slash",
			text: func(tree *auditRunnerTree) string {
				return filepath.Join(tree.runner, "externals."+auditStepExternalsVersion) + "/"
			},
		},
		{
			name: "a relative link text with a trailing slash",
			text: func(*auditRunnerTree) string {
				return "externals." + auditStepExternalsVersion + "/"
			},
		},
	} {
		t.Run("both steps read the real paths behind "+tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)

			real := auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals."+auditStepExternalsVersion), tc.text(tree))
			nodes := tree.nodesUnder(real)

			record := tree.stepCode(t, auditModelRecordStep)
			verify := tree.stepCode(t, auditModelVerifyStep)

			out, err := tree.run(t, record)
			if err != nil {
				t.Fatalf("the record step over the hosted runner's own externals link, R/externals -> %q, failed: %v, output %q: the runner's self-update script leaves that link on the image, so the step allows exactly it and reads the real paths behind it (issue #867)", tc.text(tree), err, out)
			}

			digests := tree.digests(t)

			var digested []string

			for path := range digests {
				if strings.Contains(path, "/externals") {
					digested = append(digested, path)
				}
			}

			slices.Sort(digested)
			slices.Sort(nodes)

			if diff := cmp.Diff(nodes, digested); diff != "" {
				t.Errorf("the manifest's node digest lines differ from the nodes behind the externals link (-want +got):\n%s\nthe record step digests each node by its readlink -f path, R/externals.<version>/node*/bin/node, never by the link's own path, and nothing else under the version's externals directory (issue #867)", diff)
			}

			tree.requireNodePaths(t, nodes)

			if out, err := tree.run(t, verify); err != nil {
				t.Fatalf("the verify step over the tree the record step accepted failed: %v, output %q: it applies the same externals rule, accepts the same link and compares the same real paths, so the files it digests are the ones the record step digested (issue #867)", err, out)
			}
		})
	}
}

// TestAuditRecordAndVerifyStepsRefuseTheRunnerExternalsLink pins issue #867's other half: every externals
// layout that is neither R/externals a real directory nor R/externals a link to R/externals.<version> is
// refused before any node's path is read, in one ::error title=Audit model:: line that ends with the
// runbook step the maintainer recovers from. The record step, which runs before any session, prints the
// link's own text (readlink) and the target it resolves to (readlink -f), each with its control characters
// and its % rendered as ?, so the maintainer reads the layout the image laid down and no name completes a
// workflow command of its own. The verify step, which runs after a session that may own every path under
// /home/runner, names only its check and the root /srv/audit/node.paths records, never the link's text or
// the target it resolves to, since GitHub un-escapes a %0A in either into a line of its own (issue #847's
// finding M1). Refused are a target elsewhere under /home/runner or outside it, a sibling directory whose
// name is no version, a version directory nested below the runner root, a dangling link, a link whose text
// names a directory that is not there, a link to a regular file, a target reached through a second link, a
// target that is itself a link, a version name holding no version, a double dot, a space, a control
// character or a %, a real directory in the link's place and a link to a directory the record step never
// recorded, since the files the verify step digests must be the ones the record step digested (rule 5 and
// rule 6). Of the spellings of the version directory's own path only one trailing / is stripped, so a ./
// prefix and a second trailing / stay refused (issue #867's review round 2).
func TestAuditRecordAndVerifyStepsRefuseTheRunnerExternalsLink(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// verify is whether the verify step is the step that must refuse: it runs over the layout the
		// record step accepts, which the case changes afterwards; otherwise the case builds the refused
		// layout before the record step (issue #867).
		verify bool
		// unlinked is whether the verify step's record step runs over the tree's own R/externals, a real
		// directory, as an image the self-update script never linked has it, rather than over the hosted
		// image's link R/externals -> R/externals.<version>: a session that moves that directory and links
		// it into place passes the link rule and is refused by the recorded directory alone (issue #867's
		// review).
		unlinked bool
		// apply leaves the externals layout the case is about in the tree.
		apply func(t *testing.T, tree *auditRunnerTree)
		// want are the texts the one ::error line must print, with the tree's placeholders. A record row,
		// which runs before any session, prints the link's own text as readlink prints it and the target it
		// resolves to, each with its control characters and its % rendered as ?. A verify row, which runs
		// after a session that may own every path under /home/runner, names its check and the root
		// /srv/audit/node.paths records, and no path the session chose (issue #847's finding M1, issue #867).
		want []string
		// absent are the texts the step's output must print none of: the paths a verify row's session chose,
		// the link's own text or the target it resolves to, since either becomes a line of its own once GitHub
		// un-escapes the %0A in it (issue #847's finding M1, issue #867's review). A verify row's whole output
		// is read, not its refusal line alone: the step prints nothing beside the refusal
		// (issue #869's review round 3).
		absent []string
	}{
		{
			name: "the record step refuses a link to another directory under /home/runner",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.root, "other-externals"), filepath.Join(tree.root, "other-externals"))
			},
			want: []string{"{root}/other-externals"},
		},
		{
			// The rule allows one directory inside the runner root, so a target outside it is refused
			// whatever its name holds, even a name of the version directory's own shape.
			name: "the record step refuses a link to a directory outside /home/runner",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				outside := tree.expand("{outside}")
				auditStepDir(t, outside)

				target := filepath.Join(outside, "externals."+auditStepExternalsVersion)
				auditStepExternalsLink(t, tree, target, target)
			},
			want: []string{"{outside}/externals." + auditStepExternalsVersion},
		},
		{
			name: "the record step refuses a sibling directory whose name is no version",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "other"), filepath.Join(tree.runner, "other"))
			},
			want: []string{"{R}/other"},
		},
		{
			// <version> is one path component: a directory nested below the version directory is no target
			// the rule allows, though the link resolves to a directory that holds the nodes.
			name: "the record step refuses a version directory nested below the runner root",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				nested := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion, "sub")
				auditStepDir(t, filepath.Dir(nested))
				auditStepExternalsLink(t, tree, nested, nested)
			},
			want: []string{"{R}/externals." + auditStepExternalsVersion + "/sub"},
		},
		{
			name: "the record step refuses a dangling link",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRemove(t, filepath.Join(tree.runner, "externals"))
				auditStepSymlink(t, filepath.Join(tree.runner, "externals"), "externals.9.9.9")
			},
			// readlink prints the relative text the link holds and readlink -f resolves it below the runner
			// root: the name the case writes appears in either, and no directory answers to it.
			want: []string{"externals.9.9.9"},
		},
		{
			// GNU readlink -f stops at the first component of the path that is not there, so a text naming a
			// directory the tree does not hold leaves the step no target at all: it refuses all the same, in
			// one :: line that prints the text, instead of ending on its own unset variable (issue #867's
			// review).
			name: "the record step refuses a link whose text names a directory that is not there",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals.away"), "missing/externals.9.9.9")
			},
			want:   []string{"missing/externals.9.9.9"},
			absent: []string{"{R}/missing/externals.9.9.9"},
		},
		{
			name: "the record step refuses a link to a regular file",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals.away"), "externals."+auditStepExternalsVersion)
				auditStepFile(t, filepath.Join(tree.runner, "externals."+auditStepExternalsVersion), auditStepNodeCanary+" in the version directory's place\n")
			},
			want: []string{"externals." + auditStepExternalsVersion, "{R}/externals." + auditStepExternalsVersion},
		},
		{
			// readlink -f follows both links and names the version directory the second one points at, which
			// is where a chain of two links would hide a target the rule never checked: the link's own target
			// must be the directory itself, not another link (issue #867).
			name: "the record step refuses a target reached through a second link",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				real := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)
				auditStepExternalsLink(t, tree, real, "externals.link")
				auditStepSymlink(t, filepath.Join(tree.runner, "externals.link"), real)
			},
			want: []string{"externals.link", "{R}/externals." + auditStepExternalsVersion},
		},
		{
			// readlink -f follows both links and names R/externals.real, a real directory whose own name is
			// one the rule would allow: the -L clause does not refuse it, since the target readlink -f gives
			// is no link, and the refusal comes from the clause that the link's text, made absolute, must
			// name that target directly, R/externals.<version> being a link itself (issue #867).
			name: "the record step refuses a version directory that is itself a link",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals.real"), "externals."+auditStepExternalsVersion)
				auditStepSymlink(t, filepath.Join(tree.runner, "externals."+auditStepExternalsVersion), filepath.Join(tree.runner, "externals.real"))
			},
			want: []string{"externals." + auditStepExternalsVersion, "{R}/externals.real"},
		},
		{
			// A version whose name holds a newline is no version the rule allows, and the refusal renders the
			// character as ?, so the whole refusal stays one :: line that starts no second workflow command.
			name: "the record step refuses a version directory whose name holds a newline",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				name := "externals.2.338\n2"
				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, name), name)
			},
			want: []string{"externals.2.338?2", "{R}/externals.2.338?2"},
		},
		{
			// A version whose name holds % is no version the rule allows either, and the record step renders %
			// as ? with the control characters: GitHub's runner un-escapes %0A into a line of its own, so a
			// name the step printed as it stands could carry text of the session's onto a second line of the
			// annotation's text (issue #847's finding M1, issue #867's review).
			name: "the record step refuses a version directory whose name holds %0A",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				name := "externals.2.338%0A2"
				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, name), name)
			},
			want:   []string{"externals.2.338?0A2", "{R}/externals.2.338?0A2"},
			absent: []string{"%"},
		},
		{
			name: "the record step refuses a version directory whose name holds a space",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals.2.338 2"), "externals.2.338 2")
			},
			want: []string{"externals.2.338 2", "{R}/externals.2.338 2"},
		},
		{
			name: "the record step refuses a version directory with no version after the dot",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals."), "externals.")
			},
			want: []string{"externals.", "{R}/externals."},
		},
		{
			name: "the record step refuses a version directory whose name is the double dot",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals..."), "externals...")
			},
			want: []string{"externals...", "{R}/externals..."},
		},
		{
			// Rule 6: the verify step compares the externals link's resolved target with what the record step
			// recorded, before the node set or any digest, so a link the session retargeted at another version
			// directory refuses rather than digesting another directory's files. The refusal names the root
			// node.paths records and never the directory the session linked: after the session every path
			// under /home/runner may be its own (issue #847's finding M1).
			name:   "the verify step refuses a link retargeted to another version directory",
			verify: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				from := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)
				to := filepath.Join(tree.runner, "externals.2.338.3")

				if err := os.Rename(from, to); err != nil {
					t.Fatalf("os.Rename(%q, %q) = %v, want the version's externals directory where the session retargeted the link (issue #867)", from, to, err)
				}

				auditStepRemove(t, filepath.Join(tree.runner, "externals"))
				auditStepSymlink(t, filepath.Join(tree.runner, "externals"), to)
			},
			want:   []string{"the link check", "{R}"},
			absent: []string{"{R}/externals.2.338.3"},
		},
		{
			name:   "the verify step refuses a link retargeted outside the runner root",
			verify: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				from := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)
				to := filepath.Join(tree.root, "other-externals")

				if err := os.Rename(from, to); err != nil {
					t.Fatalf("os.Rename(%q, %q) = %v, want the version's externals directory where the session retargeted the link (issue #867)", from, to, err)
				}

				auditStepRemove(t, filepath.Join(tree.runner, "externals"))
				auditStepSymlink(t, filepath.Join(tree.runner, "externals"), to)
			},
			want:   []string{"the link check", "{R}"},
			absent: []string{"{root}/other-externals"},
		},
		{
			name:   "the verify step refuses a link whose target the session turned into a link",
			verify: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				real := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)
				moved := filepath.Join(tree.runner, "externals.real")

				if err := os.Rename(real, moved); err != nil {
					t.Fatalf("os.Rename(%q, %q) = %v, want the version's externals directory moved where the session pointed a second link (issue #867)", real, moved, err)
				}

				auditStepSymlink(t, real, moved)
			},
			want:   []string{"the link check", "{R}"},
			absent: []string{"externals." + auditStepExternalsVersion, "externals.real"},
		},
		{
			// The session leaves a real directory where the record step accepted the image's link, a copy of
			// the version's externals directory: the link rule finds no link and lets the layout pass, and
			// only the comparison with /srv/audit/node.paths refuses the directory the recorded nodes are not
			// under (issue #867's review, rule 6).
			name:   "the verify step refuses a real directory in the place of the link the record step accepted",
			verify: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				externals := filepath.Join(tree.runner, "externals")

				auditStepRemove(t, externals)

				if err := os.CopyFS(externals, os.DirFS(filepath.Join(tree.runner, "externals."+auditStepExternalsVersion))); err != nil {
					t.Fatalf("os.CopyFS(%q, ...) = %v, want the session's copy of the version's externals directory in the link's place (issue #867)", externals, err)
				}
			},
			want:   []string{"the link check", "externals directory", "{R}"},
			absent: []string{"{R}/externals"},
		},
		{
			// The session moves the directory the record step recorded into a version's name and links
			// R/externals to it: the rule allows that link, its text and its target both
			// R/externals.<version>, and only the comparison with node.paths refuses it, since no recorded
			// node lies under the directory the link names (issue #867's review, rule 6).
			name:     "the verify step refuses a link to a directory the record step never recorded",
			verify:   true,
			unlinked: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				externals := filepath.Join(tree.runner, "externals")
				versioned := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)

				if err := os.Rename(externals, versioned); err != nil {
					t.Fatalf("os.Rename(%q, %q) = %v, want the version's name on the directory the session moved (issue #867)", externals, versioned, err)
				}

				auditStepSymlink(t, externals, versioned)
			},
			want:   []string{"the link check", "externals directory", "{R}"},
			absent: []string{"{R}/externals." + auditStepExternalsVersion},
		},
		{
			// A recorded decision of issue #867's review round 2: the rule strips one trailing slash and
			// nothing else, so a text with a ./ prefix stays refused, though readlink -f names the same
			// directory behind it.
			name: "the record step refuses a link text with a ./ prefix",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals."+auditStepExternalsVersion), "./externals."+auditStepExternalsVersion)
			},
			want: []string{"./externals." + auditStepExternalsVersion, "{R}/externals." + auditStepExternalsVersion},
		},
		{
			// One trailing / is stripped and a second one is not: the text made absolute keeps the doubling,
			// so the rule refuses it rather than taking every spelling readlink -f accepts.
			name: "the record step refuses a link text with two trailing slashes",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepExternalsLink(t, tree, filepath.Join(tree.runner, "externals."+auditStepExternalsVersion), "externals."+auditStepExternalsVersion+"//")
			},
			want: []string{"externals." + auditStepExternalsVersion + "//", "{R}/externals." + auditStepExternalsVersion},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)

			step, name := "the record step", auditModelRecordStep

			if tc.verify {
				step, name = "the verify step", auditModelVerifyStep

				if !tc.unlinked {
					auditStepExternalsHostedLayout(t, tree)
				}

				if out, err := tree.run(t, tree.stepCode(t, auditModelRecordStep)); err != nil {
					t.Fatalf("the record step over the layout the case starts from failed: %v, output %q: the case changes the tree after the record step accepted it, so the tree it recorded is the one the job held before the session (issue #867)", err, out)
				}
			}

			tc.apply(t, tree)

			want := tree.expandAll(tc.want)
			absent := tree.expandAll(tc.absent)

			out, err := tree.run(t, tree.stepCode(t, name))
			auditRequireExternalsRefusal(t, step, out, err, want, absent, tc.verify)
		})
	}
}

// TestAuditRecordAndVerifyStepsResolveTheRunnerExternalsLink pins the rule's static half, which no run over
// the tree shows: both steps resolve the runner's externals component with readlink before they read a
// node, so the node glob, the readlink -f check, the lib checks, the digests and node.paths all name the
// real paths behind the hosted image's link, and the verify step applies the rule the record step did
// (issue #867). A step that resolved it after the node24 requirement or the node glob would check and
// digest the link's own path instead of the directory behind it (issue #867's review).
func TestAuditRecordAndVerifyStepsResolveTheRunnerExternalsLink(t *testing.T) {
	t.Parallel()

	src, err := os.ReadFile(filepath.FromSlash(auditStepWorkflow))
	if err != nil {
		t.Fatalf("read %s: %v; the workflow is the steps' text this test holds (issue #867)", auditStepWorkflow, err)
	}

	for _, name := range []string{auditModelRecordStep, auditModelVerifyStep} {
		code := auditWorkflowStepCode(t, string(src), name)

		if !slices.ContainsFunc(code, func(line string) bool {
			return strings.Contains(line, "externals") && strings.Contains(line, "readlink")
		}) {
			t.Errorf("%s's script holds no line that resolves externals with readlink (%q): the hosted image leaves R/externals a link to R/externals.<version>, so the step resolves it before the node glob and names the real paths behind it (issue #867, actions/runner src/Misc/layoutbin/update.sh.template at 59540b3e)", name, code)
		}

		// The directory the readlink -f line resolves is the one every later check reads by ${externals}:
		// the node24 requirement and the node glob both name it, so a step that resolved the link after
		// either would require, glob and digest the link's own path rather than the real directory
		// (issue #867's review).
		resolve := auditStepIndexOf(code, "readlink -f", "externals")

		for _, later := range []struct {
			what string
			line string
		}{
			{what: "the node24 requirement", line: "/node24/bin/node"},
			{what: "the node glob", line: "node*/bin/node"},
		} {
			at := auditStepIndexOf(code, later.line)
			if at < 0 {
				t.Errorf("%s's script holds no line for %s (%q): the step requires node24 under the externals directory it resolved and globs the nodes below it (issue #867)", name, later.what, later.line)

				continue
			}

			if resolve < 0 || at < resolve {
				t.Errorf("%s's %s is line %d of its script, the line that resolves the externals directory line %d (%q): the step resolves ${runner}/externals with readlink -f before it reads a node, so the node24 requirement and the node glob name the real directory behind the image's link (issue #867's review)", name, later.what, at, resolve, code)
			}
		}
	}
}

// auditStepIndexOf returns the index of the first line of code that holds every one of fragments, and -1
// where code holds none: a step's prose names the path a later line reads, so only its code is searched
// (issue #867's review).
func auditStepIndexOf(code []string, fragments ...string) int {
	for i, line := range code {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}

		holds := true

		for _, fragment := range fragments {
			if !strings.Contains(line, fragment) {
				holds = false

				break
			}
		}

		if holds {
			return i
		}
	}

	return -1
}

// auditStepExternalsHostedLayout lays the tree out as actions/runner's self-update script leaves it:
// R/externals a link to R/externals.<version>, the directory the version's node binaries were unpacked
// into (issue #867). It returns the real directory the link resolves to.
func auditStepExternalsHostedLayout(t *testing.T, tree *auditRunnerTree) string {
	t.Helper()

	real := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)

	return auditStepExternalsLink(t, tree, real, real)
}

// auditStepExternalsLink renames R/externals to dir and puts a link to text in its place, as the layout a
// case is about has it, and returns dir, the real directory the link resolves to when text names it
// (issue #867).
func auditStepExternalsLink(t *testing.T, tree *auditRunnerTree, dir, text string) string {
	t.Helper()

	externals := filepath.Join(tree.runner, "externals")

	if err := os.Rename(externals, dir); err != nil {
		t.Fatalf("os.Rename(%q, %q) = %v, want the version's externals directory where the runner's self-update script unpacks it (issue #867)", externals, dir, err)
	}

	auditStepSymlink(t, externals, text)

	return dir
}

// auditRequireExternalsRefusal fails unless step refused with exactly one ::error title=Audit model:: line
// that prints each of want, none of absent, and ends with the runbook line the maintainer recovers from.
// The record step runs before any session and prints the layout it reads, the link's own text and the
// target it resolves to, each control character and each % rendered as ?, so a future run shows what the
// image laid down; the verify step runs after a session that may own every path under /home/runner and
// names its check and the root /srv/audit/node.paths records alone, since GitHub un-escapes the %0A in a
// session's name into a line of its own (issue #847's finding M1, issue #867). Exactly two externals layouts
// are allowed, R/externals a real directory or a link to R/externals.<version> (issue #867) and a link to a
// root-owned directory below /opt/runner-cache/ (issue #869), and every other is refused.
//
// verify is whether step is the verify step, which runs after the session: its whole output must hold its
// one refusal and no other line, since no check of it prints a path the session chose or an error of a tool
// it ran beside the refusal, and absent is then read over the whole output rather than over the refusal line
// alone (issue #847's finding M1, issue #869's review round 3).
func auditRequireExternalsRefusal(t *testing.T, step, out string, err error, want, absent []string, verify bool) {
	t.Helper()

	if err == nil {
		t.Fatalf("%s passed over the tree, want it to refuse: exactly two externals layouts are allowed, R/externals a real directory or a link to R/externals.<version> (issue #867) and a link to a root-owned directory below %s/ that neither group nor world can write (issue #869), and every other is refused before any node's path is read", step, auditStepCacheDir)
	}

	lines := auditStepCommandLines(out)

	if len(lines) != 1 {
		t.Fatalf("%s failed with %v, output %q, which holds %d :: lines (%q), want exactly one: a refusal is one ::error title=Audit model:: line, a version name holding a control character starts no second workflow command, and a %% breaks no annotation text over lines (issue #867)", step, err, out, len(lines), lines)
	}

	if !strings.HasPrefix(lines[0], "::error title=Audit model::") {
		t.Errorf("%s's one :: line is %q, want a ::error title=Audit model:: line: every refusal of either step is that line (issue #847, issue #867)", step, lines[0])
	}

	for _, text := range want {
		if !strings.Contains(lines[0], text) {
			t.Errorf("%s's refusal line %q prints no %q: the refusal prints the layout the case built, its check's phrase and the root node.paths records, each with its control characters rendered as ? (issue #867)", step, lines[0], text)
		}
	}

	if verify {
		auditRequireNoOtherOutput(t, step, out, lines[0])
	}

	// The record step's refusal prints the layout the case built, so absent is read over its refusal line;
	// the verify step's whole output is its refusal, so absent is read over all of it (issue #847's finding
	// M1, issue #869's review round 3).
	named := lines[0]
	if verify {
		named = out
	}

	for _, text := range absent {
		if strings.Contains(named, text) {
			t.Errorf("%s's output %q holds %q, which it must print nowhere: after the session every path under /home/runner may be its own, and GitHub un-escapes the %%0A in it into a line of its own, so the verify step names its check and the root /srv/audit/node.paths records, never the link's text or the target it resolves to, and no check of it prints a tool's error beside its one refusal (issue #847's finding M1, issue #867's review, issue #869's review round 3)", step, named, text)
		}
	}

	if !strings.HasSuffix(strings.TrimSpace(lines[0]), "see runbook step 10") {
		t.Errorf("%s's refusal line %q does not end with %q: every refusal of either step names the runbook step the maintainer recovers from (issue #867)", step, lines[0], "see runbook step 10")
	}
}

// auditRequireNoOtherOutput fails unless out holds the refusal and no other non-blank line: the verify step
// runs after a session that may own every path under /home/runner, so its output is the one refusal line the
// job fails on, and a tool it ran prints no error of its own beside it (a stat whose stderr is not dropped
// names the directory the session removed) (issue #847's finding M1, issue #869's review round 3).
func auditRequireNoOtherOutput(t *testing.T, step, out, refusal string) {
	t.Helper()

	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" || strings.TrimSpace(line) == strings.TrimSpace(refusal) {
			continue
		}

		t.Errorf("%s's output holds the line %q beside its one refusal %q, want the refusal alone: after the session every path under /home/runner may be the session's own, so no check of the verify step prints a path or a tool's error of its own beside the one ::error line the job fails on (issue #847's finding M1, issue #869's review round 3)", step, line, refusal)
	}
}

// auditStepCacheDir is the runner image's own cache directory, the one below whose slash the hosted runner
// keeps the externals directory it links R/externals to (issue #869, run 47330181727):
// /home/runner/actions-runner/cached/2.338.2/externals -> /opt/runner-cache/externals. Both steps hard-code
// the prefix with its slash, so /opt/runner-cache itself and a lookalike such as /opt/runner-cache-evil are
// no target either accepts; the tree's rewrite puts its own directory here, which a test can write.
const auditStepCacheDir = "/opt/runner-cache"

// auditStepOwnerSeam is the comparison of the externals target's owner with the uid 0 the shipped steps
// hard-code, exactly as the scripts write it: the read of auditStepTargetStatSeam, split into
// auditStepTargetOwnerSeam and auditStepTargetModeSeam above, and this comparison in the rule. The tree's
// rewrite puts its own uid in place of the 0, since no file of the tree is root's (issue #869).
const auditStepOwnerSeam = `"${owner}" != 0`

// auditStepOwnerComparison is the owner comparison the rewrite puts in place of auditStepOwnerSeam for uid.
func auditStepOwnerComparison(uid string) string {
	return `"${owner}" != ` + uid
}

// The two steps read the externals target's owner and its mode with one stat, as issue #869's audit finding
// S1 requires: a stat that fails leaves both empty, and the rule refuses them, the empty owner first, as an
// empty owner is no uid 0, so a target whose owner and mode could not be read is refused rather than
// compared as if it had been read. The seams below are the literals the tree's rewrite and the cases read
// the steps' own text by; the production text keeps them as they are written here (issue #869's audit
// finding S1, review finding 2).
const (
	// auditStepTargetStatSeam is the one command the two steps read the target's owner and its mode with,
	// exactly as the scripts write it. The rewrite puts a case's own command in its place: one that fails, or
	// one that prints the owner alone, so the mode is empty (issue #869's audit finding S1, review finding 2).
	auditStepTargetStatSeam = `/usr/bin/gnustat -c '%u %a' -- "${target}"`

	// auditStepTargetOwnerSeam and auditStepTargetModeSeam split the read's one line into the owner and the
	// mode, exactly as the scripts write them: the owner is what precedes the single space and the mode what
	// follows it, and both are empty when the read printed nothing. The owner comparison
	// auditStepOwnerSeam and the mode refusal auditStepTargetModeRefusal then read those two variables
	// (issue #869's audit finding S1).
	auditStepTargetOwnerSeam = `owner="${info% *}"`
	auditStepTargetModeSeam  = `mode="${info#* }"`

	// auditStepTargetModeRefusal is the rule's refusal of an empty mode, in both steps, which catches the read
	// that printed the owner alone: a mode no read gave is one the group and world write check below it cannot
	// be trusted with, so the layout is refused in the rule's one line rather than passed; a read that fails
	// leaves the owner empty too, and the owner clause before it refuses that first (issue #869's audit
	// finding S1, review finding 2).
	auditStepTargetModeRefusal = `[ -z "${mode}" ]`

	// auditStepTargetLineSeam begins the record step's plain line for the externals target, which prints its
	// path with its real owner and its real mode before either the ancestor check or the rule refuses it, so
	// one run shows the values a refusal of a cache target for its owner or its mode is about; the verify
	// step prints no such line, since after the session it names no path the session chose (issue #847's
	// finding M1, issue #869's review finding 1). The cases read the line by auditStepTargetLinePrefix alone,
	// its control characters rendered as ? and its values from the tree.
	auditStepTargetLinePrefix = "the externals target"
	auditStepTargetLineSeam   = auditStepTargetLinePrefix + " ${target"

	// auditStepAncestorStatSeam is the one command both steps read an ancestor's owner and its mode with,
	// exactly as the scripts write it above auditStepCacheOwnerSeam: one stat per directory on the walk, whose
	// failure leaves both empty (issue #869's review round 2).
	auditStepAncestorStatSeam = `/usr/bin/gnustat -c '%u %a' -- "${ancestor}"`

	// auditStepAncestorLoopSeam starts the walk both steps take from the target's parent up to the image's
	// cache directory itself, and auditStepAncestorLinkSeam is the walk's no-link check of each directory on
	// it: the cache directory and every directory between it and the target are no link, root's and writable
	// by neither group nor world, since a group or another user that may write one may swap the nodes the
	// action runs on (issue #869's review finding 3).
	auditStepAncestorLoopSeam = `ancestor="${target%/*}"`
	auditStepAncestorLinkSeam = `[ -L "${ancestor}" ]`
)

// auditStepCacheOwnerSeam is the comparison of an ancestor cache directory's owner with the uid 0 the
// shipped steps hard-code, exactly as the scripts write it: the one read of the ancestor's owner and its mode
// in auditStepAncestorStatSeam, split into aowner and amode, and this comparison of aowner with the 0. The
// tree's rewrite puts its own uid in place of the 0, and a case about a cache directory another user owns
// puts the next uid there, since no directory of the tree is root's (issue #869's review finding 3, review
// round 2).
const auditStepCacheOwnerSeam = `"${aowner}" != 0`

// auditStepCacheOwnerComparison is the ancestor comparison the rewrite puts in place of
// auditStepCacheOwnerSeam for uid.
func auditStepCacheOwnerComparison(uid string) string {
	return `"${aowner}" != ` + uid
}

// auditStepRequireRunnerCacheSeams fails unless the step's script holds the literals the tree's rewrite
// puts its own cache directory, its own uids and a case's own target read in place of, and the literals the
// rule refuses an unreadable owner or mode and an untrusted ancestor directory by: a step that words any of
// them differently would run its owner check against a uid no file of the tree has, its cache rule against
// a prefix no directory of the tree is below, or its ancestor check past a directory the case loosened, so
// the cases would fail on a seam rather than on the behaviour they pin. The record step holds the plain
// line for the target as well, and the verify step holds none of it: after the session it names no path the
// session chose (issue #847's finding M1, issue #869, its review findings 1 to 3).
func auditStepRequireRunnerCacheSeams(t *testing.T, step string, code []string) {
	t.Helper()

	text := strings.Join(code, "\n")

	for _, seam := range []struct{ literal, what string }{
		{
			literal: auditStepCacheDir + "/",
			what:    "the prefix " + auditStepCacheDir + "/ of the runner image's own cache directory, the directory the hosted runner links R/externals into",
		},
		{
			literal: auditStepTargetStatSeam,
			what:    "the one read of the externals target's owner and its mode, " + auditStepTargetStatSeam + ", above " + auditStepTargetOwnerSeam + " and " + auditStepTargetModeSeam,
		},
		{
			literal: auditStepOwnerSeam,
			what:    "the owner comparison " + auditStepOwnerSeam + ", the uid 0 a root-owned cache directory has",
		},
		{
			literal: auditStepTargetModeRefusal,
			what:    "the refusal " + auditStepTargetModeRefusal + " of a mode no stat could read, which fails closed",
		},
		{
			literal: auditStepAncestorLoopSeam,
			what:    "the start " + auditStepAncestorLoopSeam + " of the walk from the target's parent up to " + auditStepCacheDir,
		},
		{
			literal: auditStepAncestorLinkSeam,
			what:    "the walk's no-link check " + auditStepAncestorLinkSeam + " of each directory between the target and " + auditStepCacheDir,
		},
		{
			literal: auditStepCacheOwnerSeam,
			what:    "the ancestor comparison " + auditStepCacheOwnerSeam + ", the uid 0 the image's cache directory has",
		},
		{
			literal: auditStepAncestorStatSeam,
			what:    "the one read " + auditStepAncestorStatSeam + " of each ancestor's owner and its mode, above the walk's comparison with the uid 0 the image's cache directory has",
		},
	} {
		if !strings.Contains(text, seam.literal) {
			t.Fatalf("%s's script holds no line with %s, so the tree's rewrite cannot put its own in its place: the hosted runner links R/externals into "+auditStepCacheDir+"/, and the steps accept that layout under the clauses of issue #869 (run 47330181727, its review findings 1 to 3)", step, seam.what)
		}
	}

	if step == auditModelRecordStep {
		if !strings.Contains(text, auditStepTargetLineSeam) {
			t.Fatalf("%s's script holds no line beginning %q, the plain line that prints the externals target's path with its owner and its mode: the record step prints it before the ancestor check and the rule, so a refusal of a cache target for its owner or its mode shows both in the same run (issue #869's review finding 1)", step, auditStepTargetLineSeam)
		}

		return
	}

	if strings.Contains(text, auditStepTargetLineSeam) {
		t.Fatalf("%s's script holds %q, the record step's plain line for the externals target: the verify step runs after a session that may own every path under /home/runner, so it names no path the session chose, and the target's own line is the record step's alone (issue #847's finding M1, issue #869's review finding 1)", step, auditStepTargetLineSeam)
	}
}

// TestAuditRecordAndVerifyStepsAcceptTheRunnerCacheExternalsLink pins issue #869's positive half: R/externals
// may be a link into the runner image's own cache directory, /opt/runner-cache, the layout the hosted
// runner leaves (run 47330181727), and every later check works on the resolved real paths - the node glob,
// each node's readlink -f check and its lib checks, the digests in /srv/audit/actions.sha256 and the paths
// /srv/audit/node.paths records. The record step prints each resolved node's path with its owner and its
// mode, and the externals target's path with its own, so the next layout change is read from one run, and
// the verify step accepts the layout the record step recorded and prints no such line, naming no path the
// session chose. The runner root node.paths records stays R, the directory both steps bind to the executing
// Runner.Worker.
func TestAuditRecordAndVerifyStepsAcceptTheRunnerCacheExternalsLink(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// target is the directory below the image's cache directory that holds the nodes, as the hosted
		// image keeps its externals directory there (issue #869).
		target func(tree *auditRunnerTree) string
	}{
		{
			name: "the image's externals directory below /opt/runner-cache",
			target: func(tree *auditRunnerTree) string {
				return filepath.Join(tree.cache, "externals")
			},
		},
		{
			// The prefix allows any directory below it, the image's own layout being one of them: a version
			// directory's externals directory is one the rule accepts as readily (issue #869).
			name: "a version directory's externals directory below /opt/runner-cache",
			target: func(tree *auditRunnerTree) string {
				return filepath.Join(tree.cache, auditStepExternalsVersion, "externals")
			},
		},
	} {
		t.Run("both steps read the node set behind "+tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)

			record := tree.stepCode(t, auditModelRecordStep)
			verify := tree.stepCode(t, auditModelVerifyStep)

			auditStepRequireRunnerCacheSeams(t, auditModelRecordStep, record)
			auditStepRequireRunnerCacheSeams(t, auditModelVerifyStep, verify)

			real := auditStepRunnerCacheLink(t, tree, tc.target(tree))
			nodes := tree.nodesUnder(real)

			out, err := tree.run(t, record)
			if err != nil {
				t.Fatalf("the record step over the hosted runner's own cache layout, R/externals -> %q, failed: %v, output %q: the image links its externals directory into "+auditStepCacheDir+"/, so the step accepts a directory below that prefix and reads the real paths behind the link (issue #869)", real, err, out)
			}

			digests := tree.digests(t)

			var digested []string

			for path := range digests {
				if strings.Contains(path, "/externals") {
					digested = append(digested, path)
				}
			}

			slices.Sort(digested)

			want := slices.Clone(nodes)
			slices.Sort(want)

			if diff := cmp.Diff(want, digested); diff != "" {
				t.Errorf("the manifest's node digest lines differ from the nodes behind the image's cache link (-want +got):\n%s\nthe record step digests each node by its readlink -f path, %s, never by the link's own path (issue #869)", diff, real)
			}

			tree.requireNodePaths(t, nodes)
			auditRequireOwnerModeLines(t, out, nodes)
			auditRequireExternalsTargetLine(t, out, real)

			verifyOut, err := tree.run(t, verify)
			if err != nil {
				t.Fatalf("the verify step over the tree the record step accepted failed: %v, output %q: it applies the same rule to the image's cache layout and compares the same real paths, so the files it digests are the ones the record step digested (issue #869)", err, verifyOut)
			}

			if strings.Contains(verifyOut, auditStepTargetLinePrefix) {
				t.Errorf("the verify step's output %q holds %q, the record step's plain line for the externals target: the verify step runs after a session that may own every path under /home/runner, so it names its check and the root /srv/audit/node.paths records alone, never the link's text or the target it resolves to (issue #847's finding M1, issue #869's review finding 1)", verifyOut, auditStepTargetLinePrefix)
			}
		})
	}
}

// auditStepRunnerCacheLink puts the nodes the release ships into dir, below the runner image's cache
// directory, and makes R/externals a link to dir, as the hosted runner leaves it: the link's own text is the
// directory's absolute path (issue #869, run 47330181727). It returns dir. The directory is the test's own
// uid's, which the tree's rewrite puts in place of root's, with the mode a directory the image keeps has:
// writable by neither group nor world.
func auditStepRunnerCacheLink(t *testing.T, tree *auditRunnerTree, dir string) string {
	t.Helper()

	for _, node := range []string{"node20", "node24"} {
		auditStepFile(t, filepath.Join(dir, node, "bin", "node"), auditStepNodeCanary+" "+node+"\n")
		auditStepFile(t, filepath.Join(dir, node, "lib", "node_modules", "npm", "bin", "npm-cli.js"), "npm\n")
	}

	for _, node := range []string{"node20_alpine", "node24_alpine"} {
		auditStepFile(t, filepath.Join(dir, node, "bin", "node"), auditStepNodeCanary+" "+node+"\n")
	}

	externals := filepath.Join(tree.runner, "externals")

	auditStepRemove(t, externals)
	auditStepSymlink(t, externals, dir)

	return dir
}

// auditRequireOwnerModeLines fails unless out holds, for each node, one line that names the node's path with
// its owner and its mode: the record step prints them for every resolved node path, so the next layout
// change is diagnosed from one run's log (issue #869). The mode is read as stat prints it, in octal (%a) or
// in its symbolic form (%A), whichever the step chose.
func auditRequireOwnerModeLines(t *testing.T, out string, nodes []string) {
	t.Helper()

	auditStepRequireOwnerUID(t)

	lines := strings.Split(out, "\n")

	for _, node := range nodes {
		info, err := os.Stat(node)
		if err != nil {
			t.Fatalf("os.Stat(%q) = %v, want the node the record step prints (issue #869)", node, err)
		}

		owner := strconv.Itoa(int(auditStepOwnerUID(t, node, info)))
		modes := []string{auditStepModeText(t, node, info), info.Mode().String()}

		found := false

		for _, line := range lines {
			if strings.HasPrefix(line, "::") || !strings.Contains(line, node) || !strings.Contains(line, owner) {
				continue
			}

			if slices.ContainsFunc(modes, func(mode string) bool { return strings.Contains(line, mode) }) {
				found = true

				break
			}
		}

		if !found {
			t.Errorf("the record step's output %q holds no line naming %q with its owner %s and its mode %q or %q: the step prints one line per resolved node path with the path, its owner and its mode, so the next change of the image's layout is read from one run (issue #869)", out, node, owner, modes[0], modes[1])
		}
	}
}

// auditRequireExternalsTargetLine fails unless out holds the record step's plain line for the externals
// target: its path with its real owner and its real mode, as a Unix stat reports them for the directory the
// case built. The step prints it before its ancestor check and its rule, so a refusal of a cache target for
// its owner or its mode shows both in the same run, never only the rule that refused it (issue #869's review
// finding 1). The line is no workflow command: a name it holds is rendered with its control characters as ?,
// so it starts no second :: line. The uid is the target's own, which no seam of the tree stands in for: a
// case that expects another uid of the rule still reads the owner the file has.
func auditRequireExternalsTargetLine(t *testing.T, out, target string) {
	t.Helper()

	auditStepRequireOwnerUID(t)

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("os.Stat(%q) = %v, want the externals target the record step prints (issue #869's review finding 1)", target, err)
	}

	owner := strconv.Itoa(int(auditStepOwnerUID(t, target, info)))
	modes := []string{auditStepModeText(t, target, info), info.Mode().String()}

	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "::") || !strings.Contains(line, auditStepTargetLinePrefix) || !strings.Contains(line, target) || !strings.Contains(line, owner) {
			continue
		}

		if slices.ContainsFunc(modes, func(mode string) bool { return strings.Contains(line, mode) }) {
			return
		}
	}

	t.Errorf("the record step's output %q holds no plain line naming the externals target %q with its owner %s and its mode %q or %q: the record step prints the target's path, its owner and its mode before its rule refuses the layout, so a refusal for the owner or the mode shows both in one run (issue #869's review finding 1)", out, target, owner, modes[0], modes[1])
}

// auditStepMode sets path's mode, as an image or a session that loosened a directory would have it
// (issue #869).
func auditStepMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()

	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("os.Chmod(%q, %04o) = %v, want the mode the case is about (issue #869)", path, mode, err)
	}
}

// auditOwnerAndModeText returns the cache directory check's record refusal for path, as the record step
// prints it: the directory's path with its owner uid and its mode as stat -c '%a' writes it, setuid, setgid
// and sticky bits included, all read from the tree the case built, so neither the test's uid, its umask nor a
// directory that inherited a setgid bit is assumed (issue #869's review rounds 2 and 3).
func auditOwnerAndModeText(t *testing.T, path string) string {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("os.Stat(%q) = %v, want the cache directory the case loosened, whose owner and mode the refusal prints (issue #869's review round 2)", path, err)
	}

	return path + " with owner " + strconv.FormatUint(uint64(auditStepOwnerUID(t, path, info)), 10) +
		" and mode " + auditStepModeText(t, path, info)
}

// TestAuditRecordAndVerifyStepsRefuseTheRunnerCacheExternalsLink pins issue #869's other half: a link into
// the image's cache directory is accepted only when its target is a directory below /opt/runner-cache/,
// named directly by the link's text, itself no link, root-owned, writable by neither group nor world, with
// the image's cache directory and every directory between it and the target no link, root-owned and writable
// by neither group nor world, and no link on any component below the target down to a node. Both steps read
// the target's owner and its mode with one stat that fails closed: a stat that fails leaves both empty, and
// the rule refuses the empty owner first, as no uid 0, so the layout is refused rather than compared as if
// it had been read. Every other layout is refused before any node's path is read, in one
// ::error title=Audit model:: line that prints the layout the record step read and ends with the runbook
// step the maintainer recovers from; the verify step, which runs after a session that may own every path
// under /home/runner, names only its check, the root /srv/audit/node.paths records and the literal cache
// prefix, and refuses a link retargeted to another cache directory after the record step (issues #847, #867
// and #869, its audit finding S1 and review findings 1 to 3, 6).
func TestAuditRecordAndVerifyStepsRefuseTheRunnerCacheExternalsLink(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// verify is whether the verify step is the step that must refuse: it runs over the cache layout the
		// record step accepts, which the case changes afterwards; otherwise the case builds the refused
		// layout before the record step (issue #869).
		verify bool
		// cacheTarget is the directory below the image's cache directory a verify row records the nodes in,
		// {cache}/externals unless the case needs a directory between the cache directory and it
		// (issue #869's review finding 3).
		cacheTarget func(tree *auditRunnerTree) string
		// line is whether the record step must print its plain line for the externals target the row built,
		// {cache}/externals, in the same run as its refusal: the line shows the owner and the mode the rule
		// refused (issue #869's review finding 1).
		line bool
		// ownerMode is the path the cache directory check's record refusal must name with its owner and its
		// mode, as the tree has them: the directory the walk refused, so a refusal for either shows the
		// ancestor the run read, not the target alone (issue #869's review round 2).
		ownerMode string
		// apply leaves the layout the case is about in the tree.
		apply func(t *testing.T, tree *auditRunnerTree)
		// want are the texts the one ::error line must print, with the tree's placeholders: a record row,
		// which runs before any session, prints the link's own text and the target it resolves to, and a
		// verify row names its check and the root /srv/audit/node.paths records alone (issue #847's finding
		// M1, issue #867).
		want []string
		// absent are the texts the one ::error line must print none of, the paths a verify row's session
		// chose: a verify row's whole output is read, since the step prints nothing beside the refusal
		// (issue #847's finding M1, issue #867, issue #869's review round 3).
		absent []string
	}{
		{
			// The prefix is compared with its slash: a directory whose name merely starts with the same
			// characters, /opt/runner-cache-evil, is no directory below /opt/runner-cache/ (issue #869).
			name: "the record step refuses a target under a cache-prefix lookalike",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.expand("{lookalike}"), "externals"))
			},
			want: []string{"{lookalike}/externals"},
		},
		{
			// /opt/runner-cache itself is no directory below /opt/runner-cache/, so a link to it is refused
			// however like the image's layout its text reads (issue #869).
			name: "the record step refuses a link to the image's cache directory itself",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepFile(t, filepath.Join(tree.cache, "externals", "node24", "bin", "node"), auditStepNodeCanary+" node24\n")

				auditStepRemove(t, filepath.Join(tree.runner, "externals"))
				auditStepSymlink(t, filepath.Join(tree.runner, "externals"), tree.cache)
			},
			want: []string{"{cache}"},
		},
		{
			name: "the record step refuses a target outside /home/runner and the image's cache",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.expand("{outside}"), "runner-cache", "externals"))
			},
			want: []string{"{outside}/runner-cache/externals"},
		},
		{
			name: "the record step refuses a group-writable target",
			line: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepMode(t, auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals")), 0o770)
			},
			want: []string{"{cache}/externals"},
		},
		{
			name: "the record step refuses a world-writable target",
			line: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepMode(t, auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals")), 0o707)
			},
			want: []string{"{cache}/externals"},
		},
		{
			// The image's cache directory is root's: a directory another user owns is one no step of the job
			// can trust, since that user may swap the nodes the action runs on (issue #869). The case expects
			// the next uid in place of the tree's own, which is what the shipped steps' 0 is rewritten to. The
			// target's own line prints the uid the case's target really has, so the run shows the owner the
			// rule refused beside the uid it wants (issue #869's review finding 1).
			name: "the record step refuses a target another user owns",
			line: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))

				tree.owner = strconv.Itoa(os.Getuid() + 1)
			},
			want: []string{"{cache}/externals"},
		},
		{
			name: "the record step refuses a target that is itself a link",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				real := auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals.real"))

				auditStepSymlink(t, filepath.Join(tree.cache, "externals"), real)

				auditStepRemove(t, filepath.Join(tree.runner, "externals"))
				auditStepSymlink(t, filepath.Join(tree.runner, "externals"), filepath.Join(tree.cache, "externals"))
			},
			want: []string{"{cache}/externals"},
		},
		{
			name: "the record step refuses a target reached through a second link",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				real := auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))

				auditStepSymlink(t, filepath.Join(tree.cache, "link"), real)

				auditStepRemove(t, filepath.Join(tree.runner, "externals"))
				auditStepSymlink(t, filepath.Join(tree.runner, "externals"), filepath.Join(tree.cache, "link"))
			},
			want: []string{"{cache}/link"},
		},
		{
			// The node link walk climbs below the resolved externals directory to the node, so a link at
			// node24 is the walk's own refusal, naming the exact path it found and the node it is on the way
			// to: without the walk's "${externals}"/* arm the node's own real-path check would refuse the
			// tree, and the case is about the link the walk climbs to (issue #869's audit finding S2, review
			// finding 6).
			name: "the record step refuses a link at node24 below the target",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheNodeLink(t, tree, "node24", "node24.real")
			},
			want: []string{"the link check found a link at {cache}/externals/node24,", "on the path of the runner node {cache}/externals/node24/bin/node"},
		},
		{
			name: "the record step refuses a link at node24's bin below the target",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheNodeLink(t, tree, filepath.Join("node24", "bin"), filepath.Join("node24", "bin.real"))
			},
			want: []string{"the link check found a link at {cache}/externals/node24/bin,", "on the path of the runner node {cache}/externals/node24/bin/node"},
		},
		{
			// The image's cache directory is one of the directories the rule trusts, so it is checked as the
			// target is: a cache directory its group can write lets that group swap the nodes the action runs
			// on as readily as a writable target would, and the refusal names the directory it refused with
			// the owner and the mode the run read (issue #869's review finding 3, review round 2).
			name:      "the record step refuses a group-writable cache directory",
			ownerMode: "{cache}",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
				auditStepMode(t, tree.cache, 0o770)
			},
			want: []string{"the cache directory check", "{cache}/externals"},
		},
		{
			name:      "the record step refuses a world-writable cache directory",
			ownerMode: "{cache}",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
				auditStepMode(t, tree.cache, 0o707)
			},
			want: []string{"the cache directory check", "{cache}/externals"},
		},
		{
			// The mode the record step prints is stat -c '%a' as it renders it, the setuid, setgid and sticky
			// bits above the nine permission bits included: a cache directory that inherited its parent's
			// setgid bit is refused for its group write, and the refusal prints 2770, not the 770
			// os.FileMode.Perm keeps, so the expected refusal is read as the step printed the mode
			// (issue #869's review round 3).
			name:      "the record step refuses a setgid cache directory its group can write",
			ownerMode: "{cache}",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
				auditStepMode(t, tree.cache, 0o770|os.ModeSetgid)
			},
			want: []string{"the cache directory check", "{cache}/externals"},
		},
		{
			// The cache directory's own owner is read with the literal of its own seam, so a case that
			// expects another uid there refuses the cache directory alone: the target keeps the tree's uid,
			// and only the ancestor check can refuse this layout (issue #869's review finding 3).
			name:      "the record step refuses a cache directory another user owns",
			ownerMode: "{cache}",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))

				tree.cacheOwner = strconv.Itoa(os.Getuid() + 1)
			},
			want: []string{"the cache directory check", "{cache}/externals"},
		},
		{
			// Every directory between the cache directory and the target is checked, not the cache directory
			// alone: the image's own cache may nest the externals directory one level down, and a directory
			// between them that its group can write is as good as a writable cache directory
			// (issue #869's review finding 3).
			name:      "the record step refuses a group-writable directory between the cache directory and the target",
			ownerMode: "{cache}/a",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "a", "externals"))
				auditStepMode(t, filepath.Join(tree.cache, "a"), 0o770)
			},
			want: []string{"the cache directory check", "{cache}/a/externals"},
		},
		{
			// The walk runs to the image's cache directory itself, not to the directory below it: a target
			// one directory down, whose own directory is as the image keeps it, is refused when only the
			// cache directory is one its group can write. A case that anchors the walk's climb on two
			// components below the prefix stops before it reads the cache directory at all
			// (issue #869's review round 2, the audit's L1). The row wants the directory the refusal found and
			// the owner and the mode it read, so a refusal of the directory below it is another row's.
			name:      "the record step refuses a group-writable cache directory above a directory between it and the target",
			ownerMode: "{cache}",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "a", "externals"))
				auditStepMode(t, tree.cache, 0o770)
			},
			want: []string{"the cache directory check found {cache} with owner", "{cache}/a/externals"},
		},
		{
			// The auditor's S1: the target's owner and its mode come from one stat, so a stat that fails
			// leaves both empty, and the step refuses the layout in its one rule line instead of comparing
			// values it never read. The case substitutes a read that fails for the step's own, which is the
			// seam the tree's rewrite puts a case's command in place of (issue #869's audit finding S1,
			// review finding 2).
			name: "the record step refuses a target whose owner and mode cannot be read",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))

				tree.targetStat = "/bin/false"
			},
			want: []string{"the link check", "{cache}/externals"},
		},
		{
			// An empty mode refuses on its own: the case's read prints the owner and the separator alone, so
			// the owner parses as the tree's own uid and the owner clause passes; only the refusal of an
			// empty mode can refuse this layout (issue #869's audit finding S1, review finding 2).
			name: "the record step refuses a target whose mode reads empty",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))

				tree.targetStat = `/usr/bin/gnustat -c '%u ' -- "${target}"`
			},
			want: []string{"the link check", "{cache}/externals"},
		},
		{
			// The target's mode is refused when it is no octal number, before its 022 bits are tested in
			// shell arithmetic: the case's read prints an owner the tree's uid matches and the mode 9x, so
			// only the refusal of a mode that is no octal number can refuse this layout, where arithmetic on
			// it either errors or passes (issue #869's review round 2, finding 2).
			name: "the record step refuses a target whose mode is no octal number",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))

				tree.targetStat = `printf '%d 9x\n' ` + strconv.Itoa(os.Getuid())
			},
			want: []string{"the link check", "{cache}/externals"},
		},
		{
			// Rule 6 of issue #867, over the image's cache layout: the verify step requires the resolved
			// externals directory to be the one node.paths records, so a link the session retargeted at
			// another cache directory is refused before any node is read, and the refusal names the recorded
			// root, never the directory the session chose (issue #869).
			name:   "the verify step refuses a link retargeted to another cache directory",
			verify: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, auditStepExternalsVersion, "externals"))
			},
			want:   []string{"an externals directory other than the one", "{R}"},
			absent: []string{"{cache}/" + auditStepExternalsVersion},
		},
		{
			// The verify step checks the cache directory and every directory between it and the target as
			// the record step does, since the session may have loosened one after the record step ran
			// (issue #869's review finding 3).
			name:   "the verify step refuses a group-writable cache directory",
			verify: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepMode(t, tree.cache, 0o770)
			},
			want: []string{"the cache directory check", "{cache}/", "{R}"},
		},
		{
			name:   "the verify step refuses a cache directory another user owns",
			verify: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				tree.cacheOwner = strconv.Itoa(os.Getuid() + 1)
			},
			want: []string{"the cache directory check", "{cache}/", "{R}"},
		},
		{
			// The verify step reads each ancestor's owner and its mode with one stat of its own, and that read's
			// stderr is dropped: a session that took the directory away leaves a read whose error names the
			// directory's path, a path the session chose, beside the step's one refusal. The case's read fails
			// as such a stat does, printing stat's own error, so the row fails unless the step prints the one
			// pathless refusal and no line of the read beside it (issue #869's review round 3).
			name:   "the verify step refuses a cache directory whose owner and mode cannot be read",
			verify: true,
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				tree.ancestorStat = `/usr/bin/gnustat -c '%u %a' -- "${ancestor}/missing"`
			},
			want:   []string{"the cache directory check", "{cache}/", "{R}"},
			absent: []string{"{cache}/missing", "stat:"},
		},
		{
			// The verify step names the recorded root and the literal prefix alone, never the directory
			// between the cache directory and the target the session could have loosened (issue #847's
			// finding M1, issue #869's review findings 2 and 3).
			name:   "the verify step refuses a group-writable directory between the cache directory and the target",
			verify: true,
			cacheTarget: func(tree *auditRunnerTree) string {
				return filepath.Join(tree.cache, "a", "externals")
			},
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepMode(t, filepath.Join(tree.cache, "a"), 0o770)
			},
			want:   []string{"the cache directory check", "{cache}/", "{R}"},
			absent: []string{"{cache}/a"},
		},
		{
			// The verify step's walk runs to the image's cache directory itself too: a target one directory
			// down, whose own directory is as the image keeps it, is refused when the session loosened only
			// the cache directory, and the refusal names the recorded root and the literal prefix alone
			// (issue #869's review round 2, the audit's L1).
			name:   "the verify step refuses a group-writable cache directory above a directory between it and the target",
			verify: true,
			cacheTarget: func(tree *auditRunnerTree) string {
				return filepath.Join(tree.cache, "a", "externals")
			},
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepMode(t, tree.cache, 0o770)
			},
			want:   []string{"the cache directory check", "{cache}/", "{R}"},
			absent: []string{"{cache}/a"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)

			step, name := "the record step", auditModelRecordStep

			if tc.verify {
				step, name = "the verify step", auditModelVerifyStep

				target := filepath.Join(tree.cache, "externals")
				if tc.cacheTarget != nil {
					target = tc.cacheTarget(tree)
				}

				auditStepRunnerCacheLink(t, tree, target)

				if out, err := tree.run(t, tree.stepCode(t, auditModelRecordStep)); err != nil {
					t.Fatalf("the record step over the image's cache layout failed: %v, output %q: the case changes the tree after the record step accepted it, so the tree it recorded is the one the image laid out (issue #869)", err, out)
				}
			}

			tc.apply(t, tree)

			want := tree.expandAll(tc.want)
			if tc.ownerMode != "" {
				want = append(want, auditOwnerAndModeText(t, tree.expand(tc.ownerMode)))
			}

			out, err := tree.run(t, tree.stepCode(t, name))
			auditRequireExternalsRefusal(t, step, out, err, want, tree.expandAll(tc.absent), tc.verify)

			if tc.line {
				auditRequireExternalsTargetLine(t, out, filepath.Join(tree.cache, "externals"))
			}
		})
	}
}

// TestAuditRecordAndVerifyStepsAcceptTheExtractedRunner pins issue #1097's second accepted worker layout: the
// runner root R is /home/runner/actions-runner/extracted, so R/bin/Runner.Worker is the literal
// /home/runner/actions-runner/extracted/bin/Runner.Worker, whichever externals layout the image leaves: R/externals
// a real directory, a link to R/externals.<version>, or a link into the image's cache below /opt/runner-cache.
// Both steps bind R to that worker, record it as node.paths' first line, digest each node by its real path and pass.
func TestAuditRecordAndVerifyStepsAcceptTheExtractedRunner(t *testing.T) {
	t.Parallel()

	realExternals := func(t *testing.T, tree *auditRunnerTree) string {
		t.Helper()

		auditStepExtractedRunner(t, tree)

		return filepath.Join(tree.runner, "externals")
	}
	runnerLink := func(t *testing.T, tree *auditRunnerTree) string {
		t.Helper()

		auditStepExtractedRunner(t, tree)

		target := filepath.Join(tree.runner, "externals."+auditStepExternalsVersion)

		return auditStepExternalsLink(t, tree, target, target)
	}
	cacheLink := func(t *testing.T, tree *auditRunnerTree) string {
		t.Helper()

		auditStepExtractedRunner(t, tree)

		return auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
	}

	for _, tc := range []struct {
		name   string
		layout func(t *testing.T, tree *auditRunnerTree) string
	}{
		{name: "R/externals a real directory", layout: realExternals},
		{name: "R/externals a link to R/externals.<version>", layout: runnerLink},
		{name: "R/externals a link below /opt/runner-cache", layout: cacheLink},
	} {
		t.Run("both steps read the node set behind "+tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)
			real := tc.layout(t, tree)
			nodes := tree.nodesUnder(real)
			record := tree.stepCode(t, auditModelRecordStep)
			verify := tree.stepCode(t, auditModelVerifyStep)

			out, err := tree.run(t, record)
			if err != nil {
				t.Fatalf("the record step over the extracted runner layout, R = %q, %s, failed: %v, output %q: the runner root is /home/runner/actions-runner/extracted, whose bin/Runner.Worker is the literal worker path the step accepts (issue #1097)", tree.runner, tc.name, err, out)
			}

			digests := tree.digests(t)

			var digested []string

			for path := range digests {
				if strings.Contains(path, "/externals") {
					digested = append(digested, path)
				}
			}

			slices.Sort(digested)
			slices.Sort(nodes)

			if diff := cmp.Diff(nodes, digested); diff != "" {
				t.Errorf("the manifest's node digest lines differ from the nodes under the extracted runner (-want +got):\n%s\nthe record step digests each node by its readlink -f path under R/externals from the extracted root %s (issue #1097)", diff, real)
			}

			tree.requireNodePaths(t, nodes)

			if out, err := tree.run(t, verify); err != nil {
				t.Fatalf("the verify step over the extracted runner layout %s failed: %v, output %q: it binds the same extracted root and compares the same real paths (issue #1097)", tc.name, err, out)
			}
		})
	}
}

// TestAuditRecordAndVerifyStepsRefuseWorkerPathsOutsideTheTwoLayouts pins issue #1097's refused worker paths in
// both layouts: only /home/runner/actions-runner/cached/<version>/bin/Runner.Worker and the literal
// /home/runner/actions-runner/extracted/bin/Runner.Worker bind a root. The refusal names both accepted places.
func TestAuditRecordAndVerifyStepsRefuseWorkerPathsOutsideTheTwoLayouts(t *testing.T) {
	t.Parallel()

	for _, layout := range []struct {
		name  string
		setup func(t *testing.T, tree *auditRunnerTree)
	}{
		{name: "cached", setup: func(*testing.T, *auditRunnerTree) {}},
		{name: "extracted", setup: auditStepExtractedRunner},
	} {
		for _, path := range auditRefusedWorkerPaths {
			t.Run(layout.name+" record step refuses "+path, func(t *testing.T) {
				t.Parallel()

				tree := newAuditRunnerTree(t)
				layout.setup(t, tree)

				at := tree.expand(path)
				drift := auditTreeDrift{kind: auditDriftWorkerMoved, at: path, worker: path}
				drift.apply(t, tree)

				out, err := tree.runAs(t, at, tree.stepCode(t, auditModelRecordStep), auditStepLimit)
				if strings.HasSuffix(path, "/bin/Runner.Worker") {
					requireOneRefusalLineHoldingEvery(t, "the record step", out, err, []string{
						"the runner root check found the step's Runner.Worker at",
						auditTwoWorkerPlaces(tree),
					})
				} else {
					requireOneRefusalLineHoldingEvery(t, "the record step", out, err, []string{
						"the runner root check found no Runner.Worker among the step's ancestor processes",
					})
				}
			})

			t.Run(layout.name+" verify step refuses "+path, func(t *testing.T) {
				t.Parallel()

				tree := newAuditRunnerTree(t)
				layout.setup(t, tree)

				if out, err := tree.run(t, tree.stepCode(t, auditModelRecordStep)); err != nil {
					t.Fatalf("the record step over the %s layout failed before the case moved the worker to %q: %v, output %q (issue #1097)", layout.name, path, err, out)
				}

				at := tree.expand(path)
				drift := auditTreeDrift{kind: auditDriftWorkerMoved, at: path, worker: path}
				drift.apply(t, tree)

				out, err := tree.runAs(t, at, tree.stepCode(t, auditModelVerifyStep), auditStepLimit)
				if strings.HasSuffix(path, "/bin/Runner.Worker") {
					requireOneRefusalLineHoldingEvery(t, "the verify step", out, err, []string{
						"the runner root check found no executing Runner.Worker at",
						auditTwoWorkerPlaces(tree),
					})
				} else {
					requireOneRefusalLineHoldingEvery(t, "the verify step", out, err, []string{
						"the runner root check found no Runner.Worker among the step's ancestor processes",
					})
				}
			})
		}
	}
}

// TestAuditRecordAndVerifyStepsRefuseLinksOnTheExtractedPath pins issue #1097's link rule for the extracted
// layout: a link at the extracted root or at /home/runner's actions-runner directory moves the worker off the
// accepted path, so both steps refuse it and name both accepted places.
func TestAuditRecordAndVerifyStepsRefuseLinksOnTheExtractedPath(t *testing.T) {
	t.Parallel()

	for _, at := range []string{"{R}", "{actions-runner}"} {
		t.Run("the record step refuses a link at "+at, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)
			auditStepExtractedRunner(t, tree)

			drift := auditTreeDrift{kind: auditDriftLink, at: at}
			drift.apply(t, tree)

			out, err := tree.run(t, tree.stepCode(t, auditModelRecordStep))
			requireOneRefusalLineHoldingEvery(t, "the record step", out, err, []string{
				"the runner root check found the step's Runner.Worker at",
				auditTwoWorkerPlaces(tree),
			})
		})

		t.Run("the verify step refuses a link at "+at, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)
			auditStepExtractedRunner(t, tree)

			if out, err := tree.run(t, tree.stepCode(t, auditModelRecordStep)); err != nil {
				t.Fatalf("the record step over the extracted layout failed before the case linked %s: %v, output %q (issue #1097)", at, err, out)
			}

			drift := auditTreeDrift{kind: auditDriftLink, at: at}
			drift.apply(t, tree)

			out, err := tree.run(t, tree.stepCode(t, auditModelVerifyStep))
			requireOneRefusalLineHoldingEvery(t, "the verify step", out, err, []string{
				"the runner root check found no executing Runner.Worker at",
				auditTwoWorkerPlaces(tree),
			})
		})
	}
}

// auditStepRunnerCacheNodeLink lays the image's cache layout out and makes path, a component below the target
// down to a node, a link to the directory it was, as an image that keeps a node's directory behind a link
// would: away is where the component moves to, relative to the target directory (issue #869).
func auditStepRunnerCacheNodeLink(t *testing.T, tree *auditRunnerTree, path, away string) {
	t.Helper()

	dir := auditStepRunnerCacheLink(t, tree, filepath.Join(tree.cache, "externals"))
	at, moved := filepath.Join(dir, path), filepath.Join(dir, away)

	if err := os.Rename(at, moved); err != nil {
		t.Fatalf("os.Rename(%q, %q) = %v, want the component where the image's layout linked it (issue #869)", at, moved, err)
	}

	auditStepSymlink(t, at, moved)
}

// requireOneRefusalLine fails unless step failed with exactly one ::error title=Audit model:: line, that
// names one of checks and ends with the runbook line the maintainer recovers from (issue #853): a refusal is
// one line, whichever paths it names, so no name of a tree can start a second workflow command.
func requireOneRefusalLine(t *testing.T, step, out string, err error, checks []string) {
	t.Helper()

	line := auditRequireOneRefusalLine(t, step, out, err)

	if !auditHoldsOneOf(line, checks) {
		t.Errorf("%s's refusal line %q names none of %v: the refusal names the check it is about (issue #853)", step, line, checks)
	}
}

// requireOneRefusalLineHoldingEvery fails unless step failed with exactly one ::error title=Audit model::
// line that holds every string of wants, each one required rather than offered as an alternative to the
// others (issue #901's review): the case's check and the path or pinned line it says the refusal names, so a
// case cannot pass on a check whose own words already hold the other wants while the path or line is wrong.
func requireOneRefusalLineHoldingEvery(t *testing.T, step, out string, err error, wants []string) {
	t.Helper()

	// A case with no want at all leaves only the shape checks, so nothing in it fails on the text the refusal
	// states: the case cannot fail, which is no case (issue #901's review).
	if len(wants) == 0 {
		t.Fatalf("%s: wants holds no string, so the case cannot fail: name the text the refusal line states (issue #901's review)", step)
	}

	// Every line holds the empty string, so a want text that is empty passes for any refusal at all: the case
	// cannot fail, which is no case (issue #847's review finding S3).
	for _, want := range wants {
		if want == "" {
			t.Fatalf("%s: wants holds an empty string, so the case cannot fail: name the text the refusal line states (issue #847's review finding S3)", step)
		}
	}

	line := auditRequireOneRefusalLine(t, step, out, err)

	for _, want := range wants {
		if !strings.Contains(line, want) {
			t.Errorf("%s's refusal line %q does not hold %q: the case requires every one of %v in that one line (issue #901's review)", step, line, want, wants)
		}
	}
}

// auditRequireOneRefusalLine returns the one ::error title=Audit model:: line step failed with, once it holds
// the shape every refusal of either step takes, and fails when the step passed, when it drew no line or more
// than one, or when that line is no refusal or does not end with the runbook line the maintainer recovers
// from (issue #853): the check the line names is each caller's to require.
func auditRequireOneRefusalLine(t *testing.T, step, out string, err error) string {
	t.Helper()

	if err == nil {
		t.Fatalf("%s passed, want it to refuse: the step's run stops with its own ::error line before anything it guards runs (issue #853)", step)
	}

	lines := auditStepCommandLines(out)

	if len(lines) != 1 {
		t.Fatalf("%s failed with %v, output %q, which holds %d :: lines (%q), want exactly one: a refusal is one ::error title=Audit model:: line that names its check (issue #853)", step, err, out, len(lines), lines)
	}

	if !strings.HasPrefix(lines[0], "::error title=Audit model::") {
		t.Errorf("%s's one :: line is %q, want a ::error title=Audit model:: line: every refusal of either step is that line (issue #847)", step, lines[0])
	}

	if !strings.HasSuffix(strings.TrimSpace(lines[0]), "see runbook step 10") {
		t.Errorf("%s's refusal line %q does not end with %q: every refusal of either step names the runbook step the maintainer recovers from (issue #853)", step, lines[0], "see runbook step 10")
	}

	return lines[0]
}

// auditStepExtractedRunner moves the tree's runner root R from actions-runner/cached/2.338.2 to
// actions-runner/extracted, the layout GitHub's hosted provisioning may leave instead (issue #1097), and
// points the tree's worker at it.
func auditStepExtractedRunner(t *testing.T, tree *auditRunnerTree) {
	t.Helper()

	extracted := filepath.Join(tree.root, "actions-runner", "extracted")

	if err := os.Rename(tree.runner, extracted); err != nil {
		t.Fatalf("os.Rename(%q, %q) = %v, want the runner root at actions-runner/extracted, the layout GitHub's hosted provisioning may leave (issue #1097)", tree.runner, extracted, err)
	}

	tree.runner = extracted
	tree.worker = filepath.Join(extracted, "bin", "Runner.Worker")
}

// auditTwoWorkerPlaces is the refusal text naming both accepted worker places, with the tree's root rewritten
// as the behavioral tests rewrite it (issue #1097).
func auditTwoWorkerPlaces(tree *auditRunnerTree) string {
	return tree.expand("{root}/actions-runner/cached/<version>/bin/Runner.Worker, one directory below cached, or {root}/actions-runner/extracted/bin/Runner.Worker")
}

// auditRefusedWorkerPaths are the worker paths neither accepted layout matches, with the tree's placeholders:
// the record, verify and immutable steps refuse every one of them and name both accepted places (issue #1097).
var auditRefusedWorkerPaths = []string{
	"{root}/actions-runner/bin/Runner.Worker",
	"{root}/actions-runner/2.338.2/bin/Runner.Worker",
	"{root}/actions-runner/extracted/x/bin/Runner.Worker",
	"{root}/actions-runner/cached/bin/Runner.Worker",
	"{root}/extracted/bin/Runner.Worker",
	"{R}/bin.2.338.2/Runner.Worker",
}

// auditStepCachedRunner puts another cached runner version under the runner image's cached directory, the
// layout the hosted image keeps: its own bin/Runner.Worker, its own nodes and node24, so a step that picked
// a root out of whatever the tree holds would find a second, complete one (issue #853).
func auditStepCachedRunner(t *testing.T, tree *auditRunnerTree, version string) {
	t.Helper()

	dir := filepath.Join(tree.root, "actions-runner", "cached", version)

	auditStepShellCopy(t, filepath.Join(dir, "bin", "Runner.Worker"))

	for _, node := range []string{"node20", "node24"} {
		auditStepFile(t, filepath.Join(dir, "externals", node, "bin", "node"), auditStepNodeCanary+" "+version+" "+node+"\n")
	}
}

// auditStepShellCopy writes a copy of the shell at path, mode 0755: a Runner.Worker the steps must run
// under, since a step's shell runs only under an executable (issue #853). The copy is the one file of the
// tree the cases exec by its own path, so it is written holding syscall.ForkLock for reading, as test/devenv's
// writeFileMode does (issues #286 and #267) and the parent package's writeExecutable does (issue #267): Go
// opens the file O_CLOEXEC, but a parallel case that forks in that window gives its child a
// copy of the write descriptor, and the fork itself takes ForkLock for writing. Linux refuses to exec a file
// any process holds open for writing, so this case's exec of a Runner.Worker would otherwise fail at random
// with ETXTBSY ("text file busy"); writing it under a temporary name and renaming it into place would not
// help, since the child's descriptor is on the same inode.
func auditStepShellCopy(t *testing.T, path string) {
	t.Helper()

	shell, err := os.ReadFile("/usr/bin/bash")
	if err != nil {
		t.Fatalf("read /usr/bin/bash: %v, want the shell the runner's Runner.Worker is a copy of (issue #853)", err)
	}

	auditStepDir(t, filepath.Dir(path))

	syscall.ForkLock.RLock()
	err = os.WriteFile(path, shell, 0o600) //nolint:gosec // G306: path is under the test's own temporary directory
	syscall.ForkLock.RUnlock()

	if err != nil {
		t.Fatalf("os.WriteFile(%q) = %v, want the runner's own Runner.Worker, the copy of the shell the steps run under (issue #853)", path, err)
	}

	//nolint:gosec // G302: the file is the runner's own Runner.Worker, which the job's steps exec
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatalf("os.Chmod(%q, 0755) = %v, want the runner's own Runner.Worker, the copy of the shell the steps run under (issue #853)", path, err)
	}
}

// The check phrases a refusal names the check it is about by, as the steps print them (the design's S4):
// one of each list must appear in the step's output. A bare word such as "root", "node" or "link" is
// no phrase of its own: the steps' prose holds it for other reasons too, so a refusal the case is not
// about could pass for it. auditRefusalNoWorker is the binding's none branch, whole, so a case about a step
// no Runner.Worker runs cannot pass for the place branch a real worker found elsewhere draws (issue #853's
// review finding A), and auditRefusalRootPlace is that place branch as the record step words it, so a case
// about a worker at a path the binding refuses cannot pass for the none branch or for the /home/runner prefix
// the refusal's want half spells whatever worker it found (issue #853's review findings B and C, and its
// review round 2).
var (
	auditRefusalNoWorker        = []string{"the runner root check found no Runner.Worker among the step's ancestor processes"}
	auditRefusalRoot            = []string{"the runner root check"}
	auditRefusalRootPlace       = []string{"the runner root check found the step's Runner.Worker at"}
	auditRefusalVerifyRootPlace = []string{"the runner root check found no executing Runner.Worker at"}
	auditRefusalLink            = []string{"the link check"}
	auditRefusalExternalsLink   = []string{"the link check", "the externals link"}
	auditRefusalNode            = []string{"the runner node check"}
	auditRefusalGlobalFolder    = []string{"the node global folder check"}
	auditRefusalNodeSet         = []string{"the node set check"}
	auditRefusalManifest        = []string{"the manifest check"}
	auditRefusalTree            = []string{"the upload action's tree is not the tree the job recorded before the model session"}
	auditRefusalDigests         = []string{"the upload action's code is not the code the job recorded before the model session"}
)

// apply moves the tree out of the shape the record step recorded, as the case's kind and path say.
func (d auditTreeDrift) apply(t *testing.T, tree *auditRunnerTree) {
	t.Helper()

	at := tree.expand(d.at)

	switch d.kind {
	case auditDriftLink:
		away := filepath.Join(t.TempDir(), filepath.Base(at))

		if err := os.Rename(at, away); err != nil {
			t.Fatalf("os.Rename(%q, %q) = %v, want the tree's own directory moved aside where its link points (issue #847)", at, away, err)
		}

		// The worker the step runs under resolves through the link, so the case asserts the path the binding
		// really found (issue #853's review round 2).
		tree.away = away

		auditStepSymlink(t, at, away)
	case auditDriftDanglingLink:
		auditStepRemove(t, at)
		auditStepSymlink(t, at, filepath.Join(filepath.Dir(at), "removed"))
	case auditDriftDirectory:
		auditStepRemove(t, at)
		auditStepDir(t, at)
	case auditDriftCreateDirectory:
		auditStepDir(t, at)
	case auditDriftFIFO:
		auditStepRemove(t, at)
		auditStepFIFO(t, at)
	case auditDriftRemove:
		auditStepRemove(t, at)
	case auditDriftNode:
		auditStepFile(t, at, auditStepNodeCanary+" added\n")
	case auditDriftEmptyDirectory:
		auditStepRemove(t, at)
		auditStepDir(t, at)
	case auditDriftMovedRoot:
		if err := os.Rename(tree.runner, at); err != nil {
			t.Fatalf("os.Rename(%q, %q) = %v, want the runner root moved, as a session that reshaped the image would leave it (issue #847)", tree.runner, at, err)
		}
	case auditDriftSymlinkAt:
		auditStepSymlink(t, at, tree.expand(d.target))
	case auditDriftWorkerMoved:
		auditStepDir(t, filepath.Dir(at))

		if err := os.Rename(tree.worker, at); err != nil {
			t.Fatalf("os.Rename(%q, %q) = %v, want the Runner.Worker the step runs under moved where the case runs it (issue #853)", tree.worker, at, err)
		}
	case auditDriftWorkerElsewhere:
		auditStepDir(t, filepath.Dir(at))

		if err := os.Rename(tree.worker, at); err != nil {
			t.Fatalf("os.Rename(%q, %q) = %v, want the Runner.Worker the step runs under moved where the image keeps it (issue #853's review findings B and C)", tree.worker, at, err)
		}

		auditStepFile(t, filepath.Join(filepath.Dir(filepath.Dir(at)), "externals", "node24", "bin", "node"), auditStepNodeCanary+" moved\n")
	case auditDriftRename:
		if err := os.Rename(at, tree.expand(d.target)); err != nil {
			t.Fatalf("os.Rename(%q, %q) = %v, want the path renamed, as an image whose layout changed leaves it (issue #853)", at, tree.expand(d.target), err)
		}
	}
}

// requireRefusal fails unless step failed, with an ::error title=Audit model:: line that names one of the
// drift's checks for the step, and the drift's path: the verify step's case names the recorded path where
// verifyPaths says so, since a path the model session left is one the step must not print, and words the
// binding's branches of its own (issue #847's audit finding M1, issue #853's review round 2).
func (tree *auditRunnerTree) requireRefusal(t *testing.T, step, out string, err error, drift auditTreeDrift, verify bool) {
	t.Helper()

	if err == nil {
		t.Fatalf("%s succeeded over the tree with %s, want it to fail: the step refuses it and names the check and the path, so the run stops before the action's code runs (issue #847)", step, drift.name)
	}

	refusal := "::error title=Audit model::"
	if !strings.Contains(out, refusal) {
		t.Fatalf("%s failed with %v, output %q, which holds no %q line: every refusal of either step is that line, so a failed run is read as a refused check rather than set -e's bare exit (issue #847)", step, err, out, refusal)
	}

	checks := drift.checks
	if verify && drift.verifyChecks != nil {
		checks = drift.verifyChecks
	}

	if !auditHoldsOneOf(out, checks) {
		t.Errorf("%s failed with %v, output %q, which names none of %v: the refusal names the check it is about (issue #847)", step, err, out, checks)
	}

	wanted := drift.paths
	if verify && drift.verifyPaths != nil {
		wanted = drift.verifyPaths
	}

	paths := make([]string, 0, len(wanted))
	for _, path := range wanted {
		paths = append(paths, tree.expand(path))
	}

	if len(paths) > 0 && !auditHoldsOneOf(out, paths) {
		t.Errorf("%s failed with %v, output %q, which names none of %v: the refusal names the path it found or missed (issue #847)", step, err, out, paths)
	}

	if drift.oneLine {
		if lines := auditStepCommandLines(out); len(lines) != 1 {
			t.Errorf("%s failed with %v, output %q, which holds %d :: lines (%q), want exactly one: the step renders a control character of a name it refuses as ?, so a name holding a newline starts no second workflow command (issue #853's review findings B and C)", step, err, out, len(lines), lines)
		}
	}

	if !drift.refusalLine || len(paths) == 0 {
		return
	}

	var refusalLines []string

	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, refusal) {
			refusalLines = append(refusalLines, line)
		}
	}

	if !auditHoldsOneOf(strings.Join(refusalLines, "\n"), paths) {
		t.Errorf("%s failed with the ::error lines %q, which name none of %v: the refusal line itself names the path, not a line of a command above it (issue #847)", step, refusalLines, paths)
	}
}

// auditHoldsOneOf reports whether text holds one of wants.
func auditHoldsOneOf(text string, wants []string) bool {
	for _, want := range wants {
		if strings.Contains(text, want) {
			return true
		}
	}

	return false
}

// auditHoldsNumber reports whether text holds n as a number of its own, with no digit on either side, so
// the digits a node's own name holds (node24) are no count.
func auditHoldsNumber(text string, n int) bool {
	want := strconv.Itoa(n)

	for i := 0; ; {
		j := strings.Index(text[i:], want)
		if j < 0 {
			return false
		}

		j += i
		before := j == 0 || text[j-1] < '0' || text[j-1] > '9'
		after := j+len(want) == len(text) || text[j+len(want)] < '0' || text[j+len(want)] > '9'

		if before && after {
			return true
		}

		i = j + 1
	}
}

// auditStepCommandLines returns the output's lines that start with "::", the lines GitHub's runner reads as
// workflow commands (issue #847's audit finding M1).
func auditStepCommandLines(out string) []string {
	var lines []string

	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "::") {
			lines = append(lines, line)
		}
	}

	return lines
}

// newAuditRunnerTree builds the tree the hosted runner installs, under directories of the test's own.
func newAuditRunnerTree(t *testing.T) *auditRunnerTree {
	t.Helper()

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("filepath.EvalSymlinks(%q) = %v, want the test's own directory, so every manifest path is a readlink -f path of the tree (issue #847)", base, err)
	}

	tree := &auditRunnerTree{
		root:    filepath.Join(base, "home", "runner"),
		audit:   filepath.Join(base, "srv", "audit"),
		cache:   filepath.Join(base, "opt", "runner-cache"),
		scripts: filepath.Join(base, "scripts"),
	}
	tree.runner = filepath.Join(tree.root, "actions-runner", "cached", "2.338.2")
	tree.temp = filepath.Join(tree.root, "work", "_temp")
	tree.action = filepath.Join(tree.root, "work", "_actions", "actions", "upload-artifact", auditStepUploadAction)
	tree.owner = strconv.Itoa(os.Getuid())
	tree.cacheOwner = strconv.Itoa(os.Getuid())
	tree.targetStat = auditStepTargetStatSeam
	tree.ancestorStat = auditStepAncestorStatSeam

	for _, dir := range []string{tree.audit, tree.cache, tree.scripts, tree.temp} {
		auditStepDir(t, dir)
	}

	// One frame of the shell, run with the frames below it as its arguments: it runs the next frame, or the
	// step's shell, and then exits with its status, so bash neither execs it in its own place nor ends on the
	// last command's status (issue #853's review finding A).
	tree.frames = filepath.Join(tree.scripts, "frame.sh")
	auditStepFile(t, tree.frames, "/usr/bin/bash \"$@\"; s=$?; exit \"$s\"\n")

	// The innermost frame runs the worker as its child, which runs the step's shell as its child, so the
	// step shell's parent is the worker and the worker's ancestors are the frames (issue #1097).
	tree.workerFrame = filepath.Join(tree.scripts, "worker-frame.sh")
	auditStepFile(t, tree.workerFrame, `"$1" -c '/usr/bin/bash "$1"; s=$?; exit "$s"' step "$2"; s=$?; exit "$s"`+"\n")

	auditStepFile(t, filepath.Join(tree.runner, "bin", "Runner.Listener"), "runner listener\n")

	// The tools the two steps run: the shell the tree's Runner.Worker is a copy of, the process ancestry the
	// steps bind the runner root through, and find's -printf and -print0, which the tree's listings need. A
	// machine without them skips the case outside CI and fails it in CI, so no skip hides a step that never
	// ran there (issue #853's item 8).
	auditStepRequireTool(t, "/usr/bin/bash")
	auditStepRequireTool(t, "/proc/self/exe")
	auditStepRequireGNUFind(t)

	tree.worker = filepath.Join(tree.runner, "bin", "Runner.Worker")

	auditStepShellCopy(t, tree.worker)

	// The decoy the old root search pruned: a bin/Runner.Worker under work, one level shallower than the
	// real one, which a search of /home/runner with no -path /home/runner/work -prune found as a second root.
	// Since issue #853 the steps bind the root to the Runner.Worker that executes them, so the decoy is no
	// root either way and the tree keeps it as one of the Runner.Workers the steps must ignore.
	auditStepFile(t, filepath.Join(tree.root, "work", "x", "bin", "Runner.Worker"), "decoy runner worker\n")

	// The nodes the release ships: bin/{npm,npx,corepack} are symlinks into lib/node_modules, the nested
	// bin and lib directories there are real, and neither node has a lib/node.
	for _, node := range []string{"node20", "node24"} {
		dir := filepath.Join(tree.runner, "externals", node)

		auditStepFile(t, filepath.Join(dir, "bin", "node"), auditStepNodeCanary+" "+node+"\n")
		auditStepFile(t, filepath.Join(dir, "lib", "node_modules", "npm", "bin", "npm-cli.js"), "npm\n")
		auditStepFile(t, filepath.Join(dir, "lib", "node_modules", "npm", "bin", "npx-cli.js"), "npx\n")
		auditStepFile(t, filepath.Join(dir, "lib", "node_modules", "corepack", "dist", "corepack.js"), "corepack\n")

		for link, target := range map[string]string{
			"npm":      filepath.Join("..", "lib", "node_modules", "npm", "bin", "npm-cli.js"),
			"npx":      filepath.Join("..", "lib", "node_modules", "npm", "bin", "npx-cli.js"),
			"corepack": filepath.Join("..", "lib", "node_modules", "corepack", "dist", "corepack.js"),
		} {
			auditStepSymlink(t, filepath.Join(dir, "bin", link), target)
		}
	}

	// The two alpine nodes ship a bin/node alone, with no lib/ at all.
	for _, node := range []string{"node20_alpine", "node24_alpine"} {
		auditStepFile(t, filepath.Join(tree.runner, "externals", node, "bin", "node"), auditStepNodeCanary+" "+node+"\n")
	}

	auditStepFile(t, filepath.Join(tree.action, "action.yml"), auditStepActionCanary+"\n")
	auditStepFile(t, filepath.Join(tree.action, "dist", "upload", "index.js"), auditStepActionCanary+"\n")
	// No link in the action's tree: the record step refuses one wherever it sits, by its own path, before the
	// session runs, so the tree it records holds none and every link a case reads is one the session added
	// (issue #847, round 4). The file the cases' links point at is a regular file of the tree.
	auditStepFile(t, filepath.Join(tree.action, "dist", "upload", "helper.js"), "helper\n")

	return tree
}

// nodes are the node binaries the record step must digest, in the order the runner's externals directory
// holds them, by the readlink -f path the tree's own directories make them.
func (tree *auditRunnerTree) nodes() []string {
	return tree.nodesUnder(filepath.Join(tree.runner, "externals"))
}

// nodesUnder are the node binaries under the externals directory dir, in the order the runner's externals
// directory holds them: behind the runner's own externals link the real paths are the ones the record and
// verify steps digest and record (issue #867).
func (tree *auditRunnerTree) nodesUnder(dir string) []string {
	var nodes []string

	for _, node := range []string{"node20", "node20_alpine", "node24", "node24_alpine"} {
		nodes = append(nodes, filepath.Join(dir, node, "bin", "node"))
	}

	return nodes
}

// expand puts the tree's paths in place of the placeholders a drift's paths are written with.
func (tree *auditRunnerTree) expand(path string) string {
	paths := map[string]string{
		"{root}":           tree.root,
		"{R}":              tree.runner,
		"{actions-runner}": filepath.Join(tree.root, "actions-runner"),
		"{cached}":         filepath.Join(tree.root, "actions-runner", "cached"),
		"{externals}":      filepath.Join(tree.runner, "externals"),
		"{node24}":         filepath.Join(tree.runner, "externals", "node24"),
		"{node20alpine}":   filepath.Join(tree.runner, "externals", "node20_alpine"),
		"{node22}":         filepath.Join(tree.runner, "externals", "node22"),
		"{action}":         tree.action,
		"{movedR}":         filepath.Join(tree.root, "actions-runner", "cached", "2.338.3"),
		"{away}":           tree.away,
		// {cache} is the runner image's own cache directory and {lookalike} the directory beside it whose
		// name starts with the same characters without the prefix's slash (issue #869).
		"{cache}":     tree.cache,
		"{lookalike}": filepath.Join(filepath.Dir(tree.cache), "runner-cache-evil"),
		// {outside} is a directory outside /home/runner, where a link target the rule refuses points
		// (issue #867).
		"{outside}": filepath.Join(filepath.Dir(tree.root), "outside"),
	}

	out := path

	for placeholder, replacement := range paths {
		out = strings.ReplaceAll(out, placeholder, replacement)
	}

	return out
}

// expandAll puts the tree's paths in place of the placeholders of each text.
func (tree *auditRunnerTree) expandAll(texts []string) []string {
	if texts == nil {
		return nil
	}

	out := make([]string, 0, len(texts))

	for _, text := range texts {
		out = append(out, tree.expand(text))
	}

	return out
}

// stepCode returns the shell the step name runs, read from the workflow the test ships against.
func (tree *auditRunnerTree) stepCode(t *testing.T, name string) []string {
	t.Helper()

	src, err := os.ReadFile(filepath.FromSlash(auditStepWorkflow))
	if err != nil {
		t.Fatalf("read %s: %v; the workflow is the steps' text this test runs (issue #847)", auditStepWorkflow, err)
	}

	return auditWorkflowStepCode(t, string(src), name)
}

// digests returns the manifest the record step installed, as the path each line names and its digest.
func (tree *auditRunnerTree) digests(t *testing.T) map[string]string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(tree.audit, "actions.sha256"))
	if err != nil {
		t.Fatalf("read the record step's manifest: %v, want /srv/audit/actions.sha256, which the step installs root-owned with mode 0444 (issue #847)", err)
	}

	digests := make(map[string]string)

	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}

		digest, path, ok := strings.Cut(line, "  ")
		if !ok || len(digest) != sha256.Size*2 {
			t.Fatalf("the manifest holds the line %q, want sha256sum's <64 hex>  <path>", line)
		}

		digests[path] = digest
	}

	return digests
}

// requireNodePaths fails unless /srv/audit/node.paths holds the runner root R on its first line and every
// node's path after it, root-owned with mode 0444: the file the verify step re-locates and compares the
// root and the node set with (issue #847).
func (tree *auditRunnerTree) requireNodePaths(t *testing.T, nodes []string) {
	t.Helper()

	path := filepath.Join(tree.audit, "node.paths")

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the record step's node.paths: %v, want /srv/audit/node.paths, the root and the node set the verify step re-locates and compares (issue #847)", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat the record step's node.paths: %v", err)
	}

	if got, want := info.Mode().Perm(), os.FileMode(0o444); got != want {
		t.Errorf("node.paths has the mode %04o, want %04o: the record step installs it root-owned with mode 0444 in /srv/audit, where the session cannot rewrite it (issue #847)", got, want)
	}

	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) == 0 || lines[0] != tree.runner {
		t.Fatalf("node.paths' first line is %q, want the runner root %q: the verify step re-locates the root and requires it to equal this line (issue #847)", lines, tree.runner)
	}

	got := slices.Clone(lines[1:])
	slices.Sort(got)

	want := slices.Clone(nodes)
	slices.Sort(want)

	if diff := cmp.Diff(want, got, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("node.paths' node lines differ from the nodes the runner installs (-want +got):\n%s\nthe file holds R on its first line, then each node's readlink -f path, so the verify step compares the node set exactly (issue #847)", diff)
	}
}

// run writes the step's script and runs it under the Runner.Worker that executes it, the two roots rewritten
// to the tree's directories, and returns its output: the test fails when the output holds a fixture file's
// bytes or the step's canary environment value, which no step's output may print (issue #847).
func (tree *auditRunnerTree) run(t *testing.T, code []string) (string, error) {
	t.Helper()

	return tree.runWithin(t, code, auditStepLimit)
}

// runWithin is run with the case's own limit.
func (tree *auditRunnerTree) runWithin(t *testing.T, code []string, limit time.Duration) (string, error) {
	t.Helper()

	return tree.runAs(t, tree.worker, code, limit)
}

// runAs runs the step under the Runner.Worker at worker, which a case that moves the worker runs the step
// under where it stands (issue #853). The worker itself runs below ancestryFrames nested live frames of the
// shell, so a walk that climbs past a worker path it does not match ends inside the frames and never reaches
// the process that runs the test, which in CI holds the job's own Runner.Worker (issue #1097).
func (tree *auditRunnerTree) runAs(t *testing.T, worker string, code []string, limit time.Duration) (string, error) {
	t.Helper()

	tree.requireWorkerAncestry(t, worker)

	frames := tree.ancestryFrames(t)

	return tree.runShell(t, func(script string) []string {
		return tree.framedWorkerArgv(worker, script, frames)
	}, code, limit)
}

// walkBound returns the number of ancestors both steps' walk climbs for the Runner.Worker that executes them,
// from the step shell's parent up (issue #853): the count the shipped steps' own `for _ in 1 2 ... N; do`
// line climbs, so the cases' ancestry always exceeds the bound the steps really carry instead of restating
// it here (issue #853's final review). A case's ancestry must be deeper than the bound, or the walk leaves
// it into the processes above the test itself.
func (tree *auditRunnerTree) walkBound(t *testing.T) int {
	t.Helper()

	bound := 0

	for _, name := range []string{auditModelRecordStep, auditModelVerifyStep, auditModelImmutableStep} {
		bound = max(bound, tree.stepWalkBound(t, name))
	}

	return bound
}

// stepWalkBound returns the number of ancestors the step's own walk climbs, and fails the case where the
// step holds no walk to read that bound from: the bound is read from the step the cases run, never written
// out a second time (issue #853's final review).
func (tree *auditRunnerTree) stepWalkBound(t *testing.T, name string) int {
	t.Helper()

	bound, why := auditStepWalkParse(tree.stepCode(t, name))
	if why != "" {
		t.Fatalf("the step %q holds no walk the case can read the bound of: %s: the case puts its shell below more live frames than the bound the step's walk climbs, or the walk leaves an ancestry that ends inside them (issue #853's final review)", name, why)
	}

	return bound
}

// auditStepWalkParse returns the number of ancestors the walk in code climbs, and "" where code holds no
// walk the case can read that bound from, with a sentence saying what it misses instead. The walk is
// anchored where the step starts it, at its own pid="${PPID}": code holds that line exactly once, the line
// right after it is the walk's `for _ in 1 2 ... N; do` line, and the walk's body - the lines up to the
// `done` that closes it - holds exactly one `read -r _ pid _`, the line that climbs one ancestor. Reading
// the step's first `for _ in 1 2 ... N; do` instead took any other loop of the step for the walk, and took
// the line's count for a count of ancestors the walk climbs (issue #853's final review).
func auditStepWalkParse(code []string) (int, string) {
	start := -1

	for i, line := range code {
		if strings.TrimSpace(line) != `pid="${PPID}"` {
			continue
		}

		if start >= 0 {
			return 0, "the step holds pid=\"${PPID}\" more than once, so which of the two walks it climbs its ancestors with is not the one the bound is read from"
		}

		start = i
	}

	if start < 0 {
		return 0, "the step holds no pid=\"${PPID}\", the line the walk starts at, so it holds no walk of its ancestors"
	}

	if start+1 == len(code) {
		return 0, "the step ends at its pid=\"${PPID}\", want the walk's `for _ in 1 2 ... N; do` line right after it"
	}

	bound, ok := auditStepWalkCount(code[start+1])
	if !ok {
		return 0, "the line after the step's pid=\"${PPID}\" is " + strconv.Quote(code[start+1]) + ", want the walk's `for _ in 1 2 ... N; do` line"
	}

	climbs, closed := 0, false

	for _, line := range code[start+2:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "done" {
			closed = true

			break
		}

		if strings.HasPrefix(trimmed, "read -r _ pid _") {
			climbs++
		}
	}

	if !closed {
		return 0, "the walk the step's pid=\"${PPID}\" starts is closed by no `done`, so its body is not readable"
	}

	if climbs != 1 {
		return 0, "the walk's body holds " + strconv.Itoa(climbs) + " `read -r _ pid _` lines, want exactly one: one iteration climbs one ancestor, so the for line's count is the number of ancestors the walk climbs"
	}

	return bound, ""
}

// TestAuditStepWalkParse pins the derivation of the bound from the step's own code (issue #853's final
// review): the parse starts at the step's pid="${PPID}" rather than at its first `for _ in 1 2 ... N; do`,
// reads the walk's count from the one line right after it, holds that body to one `read -r _ pid _` per
// iteration, and fails with a sentence naming what the code misses rather than with a bound of its own.
func TestAuditStepWalkParse(t *testing.T) {
	t.Parallel()

	walk := []string{
		`worker=""`,
		`pid="${PPID}"`,
		"for _ in 1 2 3; do",
		`  exe="$(readlink "/proc/${pid}/exe" 2>/dev/null)" || exe=""`,
		`  stat="$(cat "/proc/${pid}/stat" 2>/dev/null)" || break`,
		`  read -r _ pid _ <<< "${stat##*) }" || break`,
		"done",
	}

	tests := []struct {
		name    string
		code    []string
		want    int
		wantWhy string
	}{
		{
			name: "the walk the step binds the runner root with",
			code: walk,
			want: 3,
		},
		{
			name: "a for loop of the step's own above the walk",
			code: slices.Concat([]string{"for _ in 1 2 3 4 5 6 7; do", "  echo probe", "done"}, walk),
			want: 3,
		},
		{
			name:    "no pid=\"${PPID}\"",
			code:    slices.Concat(walk[:1], walk[2:]),
			wantWhy: "no pid=\"${PPID}\"",
		},
		{
			name:    "pid=\"${PPID}\" twice",
			code:    slices.Concat(walk, []string{`pid="${PPID}"`, "for _ in 1 2 3 4 5 6 7 8 9 10; do", "done"}),
			wantWhy: "more than once",
		},
		{
			name:    "the line after pid=\"${PPID}\" is no walk",
			code:    []string{`pid="${PPID}"`, "n=3"},
			wantWhy: `"n=3"`,
		},
		{
			name:    "pid=\"${PPID}\" ends the step",
			code:    []string{`pid="${PPID}"`},
			wantWhy: "ends at its pid=\"${PPID}\"",
		},
		{
			name:    "a body that climbs two ancestors per iteration",
			code:    slices.Concat(walk[:5], []string{`  read -r _ pid _ <<< "${stat##*) }" || break`, walk[5], walk[6]}),
			wantWhy: "2 `read -r _ pid _` lines",
		},
		{
			name:    "a body that climbs no ancestor",
			code:    slices.Concat(walk[:5], walk[6:]),
			wantWhy: "0 `read -r _ pid _` lines",
		},
		{
			name:    "a walk the step never closes",
			code:    walk[:6],
			wantWhy: "closed by no `done`",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			bound, why := auditStepWalkParse(tc.code)

			if tc.wantWhy != "" {
				if why == "" {
					t.Fatalf("auditStepWalkParse(%q) = %d, no sentence, want no bound and a sentence saying what the code misses: a case that reads its ancestry from a walk the step does not climb puts too few frames above its shell, so the walk reaches the process that runs the test (issue #853's final review)", tc.code, bound)
				}

				if !strings.Contains(why, tc.wantWhy) {
					t.Errorf("auditStepWalkParse(%q) misses the walk with %q, want a sentence holding %q (issue #853's final review)", tc.code, why, tc.wantWhy)
				}

				if bound != 0 {
					t.Errorf("auditStepWalkParse(%q) = %d, want 0 where it reads no walk: a bound the code does not hold would size the case's ancestry from a walk that is not there (issue #853's final review)", tc.code, bound)
				}

				return
			}

			if why != "" {
				t.Fatalf("auditStepWalkParse(%q) = %q, want the walk's bound and no sentence: the step's own walk is what the case sizes its ancestry from (issue #853's final review)", tc.code, why)
			}

			if bound != tc.want {
				t.Errorf("auditStepWalkParse(%q) = %d, want %d, the count the walk's own for line holds (issue #853's final review)", tc.code, bound, tc.want)
			}
		})
	}
}

// auditStepWalkCount returns the count the line "for _ in 1 2 ... N; do" climbs and true, and 0 and false
// for any other line: the words after in are 1 to N in order, their number is the bound, and one iteration
// climbs one ancestor, so that count is the number of ancestors the walk climbs (issue #853's final
// review).
func auditStepWalkCount(line string) (int, bool) {
	words := strings.Fields(line)
	if len(words) < 5 || words[0] != "for" || words[1] != "_" || words[2] != "in" || words[len(words)-1] != "do" {
		return 0, false
	}

	counted := words[3 : len(words)-1]

	last := counted[len(counted)-1]
	if !strings.HasSuffix(last, ";") {
		return 0, false
	}

	counted[len(counted)-1] = strings.TrimSuffix(last, ";")

	for i, word := range counted {
		n, err := strconv.Atoi(word)
		if err != nil || n != i+1 {
			return 0, false
		}
	}

	return len(counted), true
}

// ancestryFrames returns the number of nested live frames of the shell a case puts between the step's shell
// and the process that runs the test: more than the bound the steps' own walk climbs, so the walk ends inside
// the frames and a case about a step no Runner.Worker runs cannot reach the real one. In CI the job's own
// Runner.Worker is within ten ancestors of the test binary, and a shallower ancestry would make the step
// refuse the place of a worker it found rather than the none the case is about (issue #853's review
// finding A).
func (tree *auditRunnerTree) ancestryFrames(t *testing.T) int {
	t.Helper()

	return tree.walkBound(t) + 2
}

// runFramed runs the step below ancestryFrames nested live frames of the shell, as a step no Runner.Worker
// runs under and no walk of the steps' own bound can climb out of to one: since issue #853 either step
// refuses a step whose ancestry holds no Runner.Worker.
func (tree *auditRunnerTree) runFramed(t *testing.T, code []string) (string, error) {
	t.Helper()

	frames := tree.ancestryFrames(t)

	return tree.runShell(t, func(script string) []string {
		return auditStepFramedArgv(tree.frames, script, frames)
	}, code, auditStepLimit)
}

// auditStepCountWords returns the words "1 2 ... n" a step's `for _ in 1 2 ... N; do` loop counts N
// ancestors with.
func auditStepCountWords(n int) string {
	words := make([]string, 0, n)

	for i := 1; i <= n; i++ {
		words = append(words, strconv.Itoa(i))
	}

	return strings.Join(words, " ")
}

// auditStepFramedArgv returns the command line that runs the shell on the step's script below depth live
// frames of the shell: each frame runs the frame below it - the innermost the step's shell - and then exits
// with its status, so every frame is a process of its own whose exe is the shell. A frame takes the frames
// below it as its arguments, so no frame's command line quotes another's, which a chain of nested -c strings
// would grow past the kernel's argument limit (issue #853's review finding A).
func auditStepFramedArgv(frames, script string, depth int) []string {
	argv := make([]string, 0, depth+2)
	argv = append(argv, "/usr/bin/bash")

	for range depth {
		argv = append(argv, frames)
	}

	return append(argv, script)
}

// framedWorkerArgv returns the command line that runs the step's script below depth live frames of the shell
// and below the Runner.Worker at worker: the innermost frame spawns the worker, which spawns the step's shell,
// so the step shell's parent is the worker and the walk up its ancestors climbs the worker, the worker's
// frame, and the frames above it, ending inside them (issue #1097).
func (tree *auditRunnerTree) framedWorkerArgv(worker, script string, depth int) []string {
	argv := make([]string, 0, depth+4)
	argv = append(argv, "/usr/bin/bash")

	for range depth {
		argv = append(argv, tree.frames)
	}

	return append(argv, tree.workerFrame, worker, script)
}

// requireFramedAncestry fails unless the step's shell really runs below more live frames of the shell than
// the walk climbs: the case pins the walk's own bound, so a frame bash exec-optimised away, or a shell that
// runs a -c string in its own process, fails here rather than letting the walk climb out of the frames into
// the process that runs the test - in CI the job's own Runner.Worker (issue #853's review finding A).
func (tree *auditRunnerTree) requireFramedAncestry(t *testing.T) {
	t.Helper()

	auditStepRequireTool(t, "/usr/bin/bash")

	frames := tree.ancestryFrames(t)
	bound := frames - 2

	out, err := tree.runShell(t, func(script string) []string {
		return auditStepFramedArgv(tree.frames, script, frames)
	}, []string{
		`pid="${PPID}"`,
		"for _ in " + auditStepCountWords(frames+1) + "; do",
		`  exe="$(readlink "/proc/${pid}/exe" 2>/dev/null)" || exe=""`,
		`  printf '%s\n' "${exe}"`,
		`  stat="$(cat "/proc/${pid}/stat" 2>/dev/null)" || break`,
		`  read -r _ pid _ <<< "${stat##*) }" || break`,
		"done",
	}, auditStepPrompt)
	if err != nil {
		t.Fatalf("the ancestry probe below %d frames of the shell failed: %v, output %q: the case reads the step's own ancestry through the frames it puts above it (issue #853's review finding A)", frames, err, out)
	}

	shell, err := filepath.EvalSymlinks("/usr/bin/bash")
	if err != nil {
		t.Fatalf("filepath.EvalSymlinks(%q) = %v, want the shell the frames and the step's shell run (issue #853)", "/usr/bin/bash", err)
	}

	// One more ancestor than the walk climbs: the walk's own bound is the count the case reads of it.
	want := bound + 1

	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) < want {
		t.Fatalf("the step's shell reported %d ancestors (%q), want at least the %d the walk's bound and one need: a step whose ancestry ends inside fewer of them lets the walk reach the process that runs the test, which in CI holds the job's own Runner.Worker (issue #853's review finding A)", len(lines), lines, want)
	}

	for i, exe := range lines[:want] {
		if exe != shell {
			t.Fatalf("the step's ancestor %d is %q, want the shell %q: bash exec-optimised a frame away or ran a -c string in its own process, so the ancestry holds fewer live frames than the walk climbs and the walk can reach the job's real Runner.Worker in CI (issue #853's review finding A)", i+1, exe, shell)
		}
	}
}

// runShell writes the step's script, runs it as argv returns the command line for it, and returns its
// output: the case's own limit, and output going to a file rather than a pipe, so a step the limit ends
// while one of its own children still waits on a path's open holds no pipe open and the case ends on its
// limit with the step's output so far instead of blocking the test binary (issue #847's audit finding L1).
func (tree *auditRunnerTree) runShell(t *testing.T, argv func(script string) []string, code []string, limit time.Duration) (string, error) {
	t.Helper()

	script := tree.rewrite(t, strings.Join(code, "\n")+"\n")

	file, err := os.CreateTemp(tree.scripts, "step-*.sh")
	if err != nil {
		t.Fatalf("os.CreateTemp(%q) = %v, want a file the step's script is written to", tree.scripts, err)
	}

	if _, err := file.WriteString(script); err != nil {
		t.Fatalf("write the step's script: %v", err)
	}

	if err := file.Close(); err != nil {
		t.Fatalf("close the step's script: %v", err)
	}

	log, err := os.CreateTemp(tree.scripts, "step-*.log")
	if err != nil {
		t.Fatalf("os.CreateTemp(%q) = %v, want a file the step's output is written to", tree.scripts, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()

	command := argv(file.Name())
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Env = []string{
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
		"HOME=" + tree.root,
		"RUNNER_TEMP=" + tree.temp,
		"LC_ALL=C",
		auditStepEnvCanaryName + "=" + auditStepEnvCanaryValue,
	}
	cmd.Stdout = log
	cmd.Stderr = log

	runErr := cmd.Run()

	if err := log.Close(); err != nil {
		t.Fatalf("close the step's output file: %v", err)
	}

	out, err := os.ReadFile(log.Name())
	if err != nil {
		t.Fatalf("read the step's output: %v", err)
	}

	text := string(out)

	if strings.Contains(text, auditStepNodeCanary) || strings.Contains(text, auditStepActionCanary) {
		t.Errorf("the step's output %q holds a fixture file's bytes: a refusal names paths alone, never a file's content (issue #847)", text)
	}

	if strings.Contains(text, auditStepEnvCanaryValue) {
		t.Errorf("the step's output %q holds the value of %s: a refusal names no environment value (issue #847)", text, auditStepEnvCanaryName)
	}

	return text, runErr
}

// requireWorkerAncestry fails unless the step's shell really runs under worker and below more live frames
// of the shell than the steps' walk climbs: the case holds the mechanism the two steps bind the runner root
// through, so a test whose worker is no ancestor, or whose ancestry ends inside fewer frames than the walk
// climbs and so can reach the process that runs the test - in CI the job's own Runner.Worker - fails here
// rather than passing or refusing the step for another reason (issue #853, issue #1097). readlink of
// /proc/<pid>/exe gives the real path, so the worker and the frames are compared by their own real paths,
// which the tree's directories make their own.
func (tree *auditRunnerTree) requireWorkerAncestry(t *testing.T, worker string) {
	t.Helper()

	auditStepRequireTool(t, worker)
	auditStepRequireTool(t, "/usr/bin/bash")

	frames := tree.ancestryFrames(t)
	wantAncestors := frames - 1

	probe, err := os.CreateTemp(tree.scripts, "ancestry-*.sh")
	if err != nil {
		t.Fatalf("os.CreateTemp(%q) = %v, want a file the ancestry probe is written to (issue #853)", tree.scripts, err)
	}

	if _, err := probe.WriteString(
		`pid="${PPID}"` + "\n" +
			"for _ in " + auditStepCountWords(wantAncestors) + "; do\n" +
			`  exe="$(readlink "/proc/${pid}/exe" 2>/dev/null)" || exe=""` + "\n" +
			`  printf '%s\0' "${exe}"` + "\n" +
			`  stat="$(cat "/proc/${pid}/stat" 2>/dev/null)" || break` + "\n" +
			`  read -r _ pid _ <<< "${stat##*) }" || break` + "\n" +
			"done\n"); err != nil {
		t.Fatalf("write the ancestry probe: %v (issue #853)", err)
	}

	if err := probe.Close(); err != nil {
		t.Fatalf("close the ancestry probe: %v (issue #853)", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), auditStepPrompt)
	defer cancel()

	argv := tree.framedWorkerArgv(worker, probe.Name(), frames)

	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("run the step's shell under %q = %v, %q, want the Runner.Worker the step's shell runs under: the tree copies the shell to that path, so the ancestry the steps read is the test's own mechanism (issue #853)", worker, err, out)
	}

	want, err := filepath.EvalSymlinks(worker)
	if err != nil {
		t.Fatalf("filepath.EvalSymlinks(%q) = %v, want the worker's real path (issue #853)", worker, err)
	}

	// The probe separates the exes with NUL bytes, which no path holds: a worker path may hold a newline,
	// and splitting its exe on newlines would read its two halves as two ancestors (issue #1097).
	lines := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(lines) < wantAncestors {
		t.Fatalf("the step's shell reported %d ancestors (%q), want at least the %d the walk climbs: a step whose ancestry ends inside fewer of them lets the walk reach the process that runs the test, which in CI holds the job's own Runner.Worker (issue #1097)", len(lines), lines, wantAncestors)
	}

	if got := lines[0]; got != want {
		t.Fatalf("the step's shell runs under %q, want the Runner.Worker %q: the case's worker must be the parent of the step's shell, or the step refuses a tree the test did not build (issue #853)", got, want)
	}

	shell, err := filepath.EvalSymlinks("/usr/bin/bash")
	if err != nil {
		t.Fatalf("filepath.EvalSymlinks(%q) = %v, want the shell the frames and the step's shell run (issue #1097)", "/usr/bin/bash", err)
	}

	for i, exe := range lines[1:wantAncestors] {
		if exe != shell {
			t.Fatalf("the step's ancestor %d above its Runner.Worker is %q, want the shell frame %q: bash exec-optimised a frame away or ran a -c string in its own process, so the walk can reach the process that runs the test, which in CI holds the job's own Runner.Worker (issue #1097)", i+2, exe, shell)
		}
	}
}

// rewrite puts the tree's directories in place of /home/runner, /srv/audit, the /opt the runner image's own
// cache directory hangs from (and so /opt/runner-cache with it), puts the tree's own uid in place of the uid 0
// the steps' owner checks expect, for the externals target and for the image's cache directory and the
// directories between it and the target, puts the shipped read of the target's owner and mode (or a case's own) in the steps' own words,
// puts the shipped read of an ancestor's owner and mode (or a case's own) in their place too, and drops the
// root ownership the steps install their manifests with, which a test that runs as the runner's user cannot
// set, and the verify step's immutability checks, which need root and a filesystem that carries the
// immutable flag (issue #863). A step that runs sudo for anything else fails the test: it would wait on a
// prompt no one answers. The steps hard-code all of those literals (issue #869): auditStepCacheDir,
// auditStepOwnerSeam, auditStepTargetStatSeam, auditStepAncestorStatSeam, auditStepCacheOwnerSeam and the
// sudo install pair are the only spellings this rewrite reads.
func (tree *auditRunnerTree) rewrite(t *testing.T, script string) string {
	t.Helper()

	// The verify step's immutability checks go first, while the block still reads as the pinned one: the
	// replacements below turn its first line's /home/runner into the tree's root, so the helper could no
	// longer find the block and the step would run the checks over a tree it can never pass (issue #863).
	script = auditStepWithoutTheImmutabilityChecks(t, script)

	for _, replacement := range []struct{ old, val string }{
		{old: "/home/runner", val: tree.root},
		{old: "/srv/audit", val: tree.audit},
		// The directory the runner image's cache hangs from, /opt, and with it the image's own cache directory
		// auditStepCacheDir below it, which the hosted runner links R/externals into: the tree's own stand-in
		// for /opt, its cache directory's parent, takes its place with everything the steps name below it, so
		// /opt/runner-cache becomes the tree's own cache directory and a case that loosens /opt itself (its
		// group and the world may write it, another user owns it) is read by the step's own stat (issue #869,
		// issue #863's review round 3, audit finding A2).
		{old: "/opt", val: filepath.Dir(tree.cache)},
		{old: auditStepOwnerSeam, val: auditStepOwnerComparison(tree.owner)},
		// The one read of the externals target's owner and its mode, which a case may replace with a read
		// that fails or prints no mode, and the uid 0 the ancestor check expects of the image's cache
		// directory and the directories between it and the target (issue #869's audit finding S1, review
		// findings 2 and 3).
		{old: auditStepTargetStatSeam, val: tree.targetStat},
		{old: auditStepAncestorStatSeam, val: tree.ancestorStat},
		{old: auditStepCacheOwnerSeam, val: auditStepCacheOwnerComparison(tree.cacheOwner)},
		// The steps call sudo and install by their absolute paths (issue #1071).
		{old: "/usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 0444 ", val: "/usr/bin/gnuinstall -m 0444 "},
		{old: "/usr/bin/sudo /usr/bin/gnuinstall -o root -g root -m 444 ", val: "/usr/bin/gnuinstall -m 444 "},
	} {
		script = strings.ReplaceAll(script, replacement.old, replacement.val)
	}

	if strings.Contains(script, "sudo") {
		t.Fatalf("the step's script %q runs sudo, which this test cannot: the record and verify steps install their manifests with sudo install and nothing else, so the rewrite above covers every sudo of the two steps; a new sudo command is one this test has to read (issue #847)", script)
	}

	return script
}

// auditStepVerifyImmutabilityDrift is a line the verify step's script holds and no other step of the model
// job does: its comparison of the upload action's tree with the list the record step installed. It tells the
// verify step's script from the record step's and from the immutable step's, which open their own listings
// with the same first line the immutability checks' block opens with (issue #863's review round 2, finding
// C).
const auditStepVerifyImmutabilityDrift = "the upload action's tree is not the tree the job recorded before the model session"

// auditLineSequence returns the index of the first line of the first occurrence of want in lines, or -1 when
// lines holds no such run (issue #863's review round 2, finding C).
func auditLineSequence(lines, want []string) int {
	for i := 0; i+len(want) <= len(lines); i++ {
		if slices.Equal(lines[i:i+len(want)], want) {
			return i
		}
	}

	return -1
}

// auditStepWithoutTheImmutabilityChecks returns the script without the immutability checks issue #863 adds to
// the verify step: the owner they check is root's and the tree's is the test's own uid's, chattr needs root to
// set the immutable flag, the flag needs a filesystem that carries it, and a tree the test may write is
// writable by nobody but root, so no default test can satisfy the checks or tell a refusal of them from a
// refusal of the tree. The block is pinned line by line by check.AuditWorkflow, in the step that sets it and in
// the verify step (issue #863), and this file runs everything else the verify step does over a real tree. A
// script that holds part of the block alone fails the case: the block is dropped whole or not at all. Every
// other step this file runs, the record step's and the immutable step's, holds no block, so a script without it
// comes back unchanged: the checks are the verify step's, and the static check refuses their absence from the
// workflow. A verify step's script without them is the drift this helper must name, never a script it runs with
// its checks on (issue #863's review round 2, finding C).
func auditStepWithoutTheImmutabilityChecks(t *testing.T, script string) string {
	t.Helper()

	lines := strings.Split(script, "\n")

	block := strings.Split(strings.TrimSuffix(auditModelVerifyImmutableChecks, "\n"), "\n")
	for i, line := range block {
		block[i] = strings.TrimPrefix(line, "          ")
	}

	// The block is found by its first two lines, never by its first alone: the immutable step's script opens
	// its trees array with the same first line and reads the nodes below the externals directory it resolved
	// next, so a block found by that line would be dropped from a step that never held it (issue #863's review
	// round 2, finding C, and its follow-up, amendment of 2026-12-05).
	start := auditLineSequence(lines, block[:2])
	if start < 0 {
		if strings.Contains(script, auditStepVerifyImmutabilityDrift) {
			t.Fatalf("the verify step's script holds no immutability checks: it holds %q and its checks' block not at all, want the block the pin gives it (issue #863): this test drops the block it cannot satisfy, so a verify step that ships no checks, or a block the pin no longer writes as this file holds it, is named here rather than run over a tree no default test can make root's, read-only and immutable (issue #863's review round 2, finding C)", auditStepVerifyImmutabilityDrift)
		}

		// Another step's script, which runs as it ships, or a workflow that does not hold the checks yet: the
		// static check is where their absence is refused (issue #863).
		return script
	}

	if start+len(block) > len(lines) {
		t.Fatalf("the verify step's script holds its immutability checks from the line %q only, want the block's %d lines whole: this test drops the block it cannot satisfy, and a block half there is one it cannot read (issue #863)", block[0], len(block))
	}

	for i, line := range block {
		if lines[start+i] != line {
			t.Fatalf("the verify step's immutability checks differ from the pinned block at line %d: the step has %q, the block %q (issue #863)", i+1, lines[start+i], line)
		}
	}

	return strings.Join(slices.Concat(lines[:start], lines[start+len(block):]), "\n")
}

// auditWorkflowStepCode returns the shell lines of the step name in document, the YAML's indentation
// aside: the step's run: | block, which is what the record and verify steps run (issue #847).
func auditWorkflowStepCode(t *testing.T, document, name string) []string {
	t.Helper()

	lines := strings.Split(document, "\n")

	head := "      - name: " + name

	start := slices.Index(lines, head)
	if start < 0 {
		t.Fatalf("%s holds no step whose line is %q, want the step this test runs (issue #847)", auditStepWorkflow, head)
	}

	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "      - ") {
			end = i

			break
		}
	}

	runAt := -1

	for i := start + 1; i < end; i++ {
		if strings.TrimSpace(lines[i]) == "run: |" {
			runAt = i

			break
		}
	}

	if runAt < 0 {
		t.Fatalf("%s's step %q runs no run: | block, want the shell the step runs (issue #847)", auditStepWorkflow, name)
	}

	keyIndent := len(lines[runAt]) - len(strings.TrimLeft(lines[runAt], " "))

	var (
		code []string
		base = -1
	)

	for _, line := range lines[runAt+1 : end] {
		if strings.TrimSpace(line) == "" {
			code = append(code, "")

			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent <= keyIndent {
			break
		}

		if base < 0 {
			base = indent
		}

		if indent < base {
			break
		}

		code = append(code, line[base:])
	}

	for len(code) > 0 && strings.TrimSpace(code[len(code)-1]) == "" {
		code = code[:len(code)-1]
	}

	if !slices.Contains(code, "set -euo pipefail") {
		t.Fatalf("%s's step %q reads as the lines %q, want a shell script that turns the shell's options on: the reader of the YAML's run: | block has to follow the step's indentation (issue #847)", auditStepWorkflow, name, code)
	}

	return code
}

// auditFileDigest returns the sha256 of path's bytes, the digest sha256sum prints.
func auditFileDigest(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v, want the file the manifest digests", path, err)
	}

	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// auditStepFile writes a regular file at path, with the directories above it.
func auditStepFile(t *testing.T, path, content string) {
	t.Helper()

	auditStepDir(t, filepath.Dir(path))

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) = %v, want a regular file the tree holds", path, err)
	}
}

// auditStepDir makes path a directory, with the directories above it.
func auditStepDir(t *testing.T, path string) {
	t.Helper()

	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatalf("os.MkdirAll(%q) = %v, want a directory the tree holds", path, err)
	}
}

// auditStepSymlink makes path a symbolic link to target, with the directories above it.
func auditStepSymlink(t *testing.T, path, target string) {
	t.Helper()

	auditStepDir(t, filepath.Dir(path))

	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("os.Symlink(%q, %q) = %v, want a link the tree holds", target, path, err)
	}
}

// auditStepRemove removes path and everything below it, failing when it is not there.
func auditStepRemove(t *testing.T, path string) {
	t.Helper()

	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("os.Lstat(%q) = %v, want the path the case removes", path, err)
	}

	if err := os.RemoveAll(path); err != nil {
		t.Fatalf("os.RemoveAll(%q) = %v, want the path removed", path, err)
	}
}

// auditStepUnreadableDir makes path a directory the step cannot read, as a model session that left one in
// place would, and restores its mode when the test ends: a mode 000 directory the test left behind is a
// directory no later run of the suite can clean up (issue #847).
func auditStepUnreadableDir(t *testing.T, path string) {
	t.Helper()

	auditStepDir(t, path)

	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("os.Chmod(%q, 0) = %v, want a directory the step cannot read (issue #847)", path, err)
	}

	t.Cleanup(func() {
		//nolint:gosec // G302: the mode is the one auditStepDir makes, restored on a directory of the test's own tree
		if err := os.Chmod(path, 0o750); err != nil {
			t.Errorf("os.Chmod(%q, 0o750) = %v, want the directory readable again, so no mode 000 entry outlives the case (issue #847)", path, err)
		}
	})

	auditStepRequireUnreadable(t, path)
}

// auditStepRequireUnreadable skips the case unless a read of path fails: a test run as root opens a mode 000
// directory like any other, so the case would hold a tree the step reads and fail on a refusal no step owes
// it, rather than on the one it is about (issue #847's round-4 audit nit).
func auditStepRequireUnreadable(t *testing.T, path string) {
	t.Helper()

	dir, err := os.Open(path)
	if err != nil {
		return
	}

	defer func() { _ = dir.Close() }()

	if _, err := dir.ReadDir(1); err == nil || errors.Is(err, io.EOF) {
		t.Skipf("%q is readable with mode 000, as it is for root, so the case holds no directory the step cannot read (issue #847's round-4 audit nit)", path)
	}
}

// auditStepRequireTool fails the case when a tool or path the two steps cannot run without is missing and
// the test runs in CI, and skips the case outside CI (issue #853's item 8): CI is set to true by the runs
// that gate a merge, so a skip there is a test that passed while the behaviour it pins went unrun, where a
// developer's machine without the tool can still say so.
func auditStepRequireTool(t *testing.T, path string) {
	t.Helper()

	if _, err := os.Lstat(path); err == nil {
		return
	}

	if os.Getenv("CI") != "" {
		t.Fatalf("%q is missing, and CI is set: the steps cannot run without it, so its absence fails the case rather than skipping the behaviour it pins (issue #853's item 8)", path)
	}

	t.Skipf("%q is missing, and CI is not set, so this machine cannot run the steps (issue #853's item 8)", path)
}

// auditStepRequireGNUFind fails the case when find is missing or cannot list an entry's type, path and link
// target as the two steps' -printf do, and skips it outside CI (issue #853's item 8): GNU find's -print0 and
// -printf are what the tree's listings and the node glob's digests need, and a BSD find runs the step into
// failures about its own flags rather than about the tree the case built.
func auditStepRequireGNUFind(t *testing.T) {
	t.Helper()

	auditStepRequireTool(t, "/usr/bin/find")

	out, err := exec.CommandContext(t.Context(), "/usr/bin/find", "--version").CombinedOutput()
	if err == nil && strings.Contains(string(out), "GNU findutils") {
		return
	}

	if os.Getenv("CI") != "" {
		t.Fatalf("/usr/bin/find is no GNU find (%v, %q), and CI is set: the two steps' -printf and -print0 listings need it, so its absence fails the case rather than skipping the behaviour it pins (issue #853's item 8)", err, out)
	}

	t.Skipf("/usr/bin/find is no GNU find (%v, %q), and CI is not set, so this machine cannot run the steps (issue #853's item 8)", err, out)
}

// auditStepFIFO makes path a FIFO, skipping the case on a machine that makes none.
func auditStepFIFO(t *testing.T, path string) {
	t.Helper()

	auditStepDir(t, filepath.Dir(path))

	mkfifo, err := exec.LookPath("mkfifo")
	if err != nil {
		t.Skipf("no mkfifo on this machine, so the tree holds no FIFO (issue #847): %v", err)
	}

	if out, err := exec.CommandContext(t.Context(), mkfifo, path).CombinedOutput(); err != nil {
		t.Fatalf("%s %q = %v, %q, want a FIFO the tree holds (issue #847)", mkfifo, path, err, out)
	}
}

// auditStepReleaseFIFO lets a reader a case's own limit left waiting on fifo finish: a writer's open ends
// its wait and the close gives it EOF, so the digest exits instead of outliving the test. Where no reader
// waits, the writer's open waits for one and its own short limit ends the shell (issue #847's audit
// finding L1).
func auditStepReleaseFIFO(t *testing.T, fifo string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	if out, err := exec.CommandContext(ctx, "/usr/bin/bash", "-c", `exec 3>"$1"`, "bash", fifo).CombinedOutput(); err != nil && ctx.Err() == nil {
		t.Errorf("opening %q for writing = %v, %q, want the writer that releases a digest left waiting on it (issue #847)", fifo, err, out)
	}
}

// auditStepAddNode puts a node binary under the runner root, at externals/<name>/bin/node, as a session
// that added a node to the image would (issue #847).
func auditStepAddNode(t *testing.T, tree *auditRunnerTree, name string) {
	t.Helper()

	auditStepFile(t, filepath.Join(tree.runner, "externals", name, "bin", "node"), auditStepNodeCanary+" added node\n")
}

// TestRunbookDropsTheRunnerOfTheSameImageSentence pins the docs half of issue #847's fix: the runbook's
// step 10 told the maintainer to run the linked-node search on a runner of the same image to find the path,
// which is what a search that finds nothing on the hosted image invited; the search is anchored on the
// runner root now, so the sentence goes with the old search.
func TestRunbookDropsTheRunnerOfTheSameImageSentence(t *testing.T) {
	t.Parallel()

	// Step 10's error lines moved to the reference page (PRD #1106 milestone 4); the how-to keeps the step.
	for _, runbook := range []string{
		"../../../../docs/dev-environment.md",
		"../../../../docs/dev-environment-reference.md",
	} {
		doc, err := os.ReadFile(filepath.FromSlash(runbook))
		if err != nil {
			t.Fatalf("read %s: %v, want the runbook step 10 the refusal names (issue #847)", runbook, err)
		}

		if strings.Contains(string(doc), "on a runner of the same image to find the path") {
			t.Errorf("%s still holds \"search below on a runner of the same image to find the path\": the search is anchored on the runner root the tree names, so the runbook sends the maintainer to no runner of the same image any more (issue #847)", runbook)
		}
	}
}

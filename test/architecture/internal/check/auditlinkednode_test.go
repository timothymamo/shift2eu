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
	// audit stands in for /srv/audit, where the steps install their manifests.
	audit string
	// temp stands in for $RUNNER_TEMP, root/work/_temp.
	temp string
	// action is the upload action's unpacked directory, root/work/_actions/actions/upload-artifact/<commit>.
	action string
	// scripts is where each step's rewritten script is written, outside the two rewritten roots.
	scripts string
}

// TestAuditRecordAndVerifyStepsHoldTheRunnerRelease pins the record and then the verify step over the tree
// the hosted runner installs (issue #847): the record step finds R by its bin/Runner.Worker, digests every
// node under R/externals with the upload action's files into /srv/audit/actions.sha256, and writes R and
// the nodes' paths into /srv/audit/node.paths; the verify step re-locates R, compares the node set and
// passes. Every path of the manifest is the file's readlink -f path, so a linked ancestor cannot move a
// digest off the path the steps read.
func TestAuditRecordAndVerifyStepsHoldTheRunnerRelease(t *testing.T) {
	t.Parallel()

	tree := newAuditRunnerTree(t)
	record := tree.stepCode(t, auditModelRecordStep)
	verify := tree.stepCode(t, auditModelVerifyStep)

	out, err := tree.run(t, record)
	if err != nil {
		t.Fatalf("the record step over the tree the hosted runner installs - actions-runner/cached/2.338.2/externals/node*/bin/node, the release's six npm, npx and corepack links and the upload action under work/_actions - failed: %v, output %q: the step finds the runner root by bin/Runner.Worker at depth 5 or less, prunes work, and digests every node under R/externals, where a -maxdepth 6 search of /home/runner reaches none of them (issue #847)", err, out)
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
		t.Fatalf("the verify step over the tree the record step just accepted failed: %v, output %q: it re-locates R by bin/Runner.Worker, requires it to equal node.paths' root, recomputes the node set and requires it to equal node.paths' list, and only then reads the digests (issue #847)", err, out)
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
	// auditDriftSecondRoot adds a second bin/Runner.Worker at a depth the root search reads.
	auditDriftSecondRoot
	// auditDriftMovedRoot renames the runner root R, so the root the steps find is no root the record step
	// recorded.
	auditDriftMovedRoot
	// auditDriftSymlinkAt puts a symlink to target at a path that holds nothing, as a session that plants
	// node's third global folder as a link, a node's path as one, or a link of its own in the upload
	// action's tree, would.
	auditDriftSymlinkAt
)

// auditTreeDrift is one case of TestAuditRecordAndVerifyStepsRefuseTheRunnerTreeTheyCannotTrust: the
// mutation, the step or steps that must refuse it, and the parts of that refusal the case is about.
type auditTreeDrift struct {
	name string
	kind auditTreeDriftKind
	// at is the path the mutation changes, with the tree's paths as {root}, {R}, {externals}, {node24},
	// {node20alpine}, {action}, {second}, {movedR} and {node22}.
	at string
	// target is the symlink's target, with the tree's placeholders, for the drifts that write a link.
	target string
	// record is whether the record step must refuse the drift it meets before it runs.
	record bool
	// verify is whether the verify step must refuse the drift the session left after the record step
	// passed.
	verify bool
	// checks are the check phrases one of which the refusal must name, as the steps print them: "the runner
	// root check", "the runner node check", "the link check", "the node global folder check", "the
	// manifest check", "the node set check", the record step's tree check and the tree compare's sentence,
	// never a bare word a step's prose happens to hold.
	checks []string
	// paths are the paths one of which must appear in the step's output, and in the refusal's own
	// ::error line where refusalLine is set; none is expected when it is empty.
	paths []string
	// verifyPaths replaces paths for the verify step where the step must name no session-controlled path
	// but the one the root-owned node.paths records (issue #847's audit finding M1): a nil slice keeps
	// paths, an empty one expects no path at all.
	verifyPaths []string
	// refusalLine is whether the ::error line itself must name one of paths: it is unset for the drifts
	// whose first refusal is /usr/bin/sha256sum's own line, which names the path it cannot read.
	refusalLine bool
}

// TestAuditRecordAndVerifyStepsRefuseTheRunnerTreeTheyCannotTrust pins every way the tree the hosted runner
// installs departs from the one the steps can trust, one case at a time (issue #847): the record step
// refuses a link at any component from /home/runner down to a node, a node that is no regular file, node's
// third global folder, a second runner root, a missing node24 and a manifest that misses the action's code;
// and the verify step refuses the same drifts when the session leaves them between the two steps, a node
// added or removed, a root that moved, and a link added to the upload action's tree. Every refusal is an
// ::error title=Audit model:: line that names the check and the path, never a file's bytes and never an
// environment's value (the design's S4).
func TestAuditRecordAndVerifyStepsRefuseTheRunnerTreeTheyCannotTrust(t *testing.T) {
	t.Parallel()

	for _, drift := range auditRunnerTreeDrifts {
		if drift.record {
			t.Run("the record step refuses "+drift.name, func(t *testing.T) {
				t.Parallel()

				tree := newAuditRunnerTree(t)
				record := tree.stepCode(t, auditModelRecordStep)

				drift.apply(t, tree)

				out, err := tree.run(t, record)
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

				out, err := tree.run(t, verify)
				tree.requireRefusal(t, "the verify step", out, err, drift, true)
			})
		}
	}
}

// auditRunnerTreeDrifts are the trees the steps cannot trust, one per case (issue #847's design, items 2 to
// 6): a link at any component of the path from /home/runner down to a node, a node that is no regular file,
// node's third global folder, two runner roots, a node set that misses node24, a manifest that misses the
// upload action's code, a node added or removed between the two steps, a root that moved, and a link the
// session added to the upload action's tree.
var auditRunnerTreeDrifts = []auditTreeDrift{
	{
		name:   "a link at /home/runner's actions-runner directory",
		kind:   auditDriftLink,
		at:     "{actions-runner}",
		record: true,
		verify: true,
		checks: auditRefusalRootOrLink,
		paths:  []string{"{root}"},
	},
	{
		name:   "a link at the runner image's cached directory",
		kind:   auditDriftLink,
		at:     "{cached}",
		record: true,
		verify: true,
		checks: auditRefusalRootOrLink,
		paths:  []string{"{root}"},
	},
	{
		name:   "a link at the runner root, 2.338.2",
		kind:   auditDriftLink,
		at:     "{R}",
		record: true,
		verify: true,
		checks: auditRefusalRootOrLink,
		paths:  []string{"{root}"},
	},
	{
		name:        "a link at the runner root's externals directory",
		kind:        auditDriftLink,
		at:          "{externals}",
		record:      true,
		verify:      true,
		checks:      auditRefusalLink,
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
		name:        "a second runner root",
		kind:        auditDriftSecondRoot,
		at:          "{second}",
		record:      true,
		verify:      true,
		checks:      auditRefusalRoot,
		paths:       []string{"{second}"},
		verifyPaths: []string{"{R}"},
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
		name:   "the runner root moved between the record and the verify step",
		kind:   auditDriftMovedRoot,
		at:     "{movedR}",
		record: false,
		verify: true,
		checks: auditRefusalRoot,
		paths:  []string{"{R}"},
		// The moved root is a path the session left, so the verify step names the root node.paths records
		// instead (issue #847's audit finding M1).
		refusalLine: true,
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
		name:        "/home/runner itself a link",
		kind:        auditDriftLink,
		at:          "{root}",
		record:      true,
		verify:      true,
		checks:      auditRefusalRoot,
		paths:       []string{"{root}"},
		refusalLine: true,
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
			name: "a second runner root the session planted",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				second := filepath.Join(tree.root, "decoy"+canary)

				auditStepFile(t, filepath.Join(second, "bin", "Runner.Worker"), "second runner worker\n")
				auditStepFile(t, filepath.Join(second, "externals", "node24", "bin", "node"), auditStepNodeCanary+" second root\n")
			},
			checks:   auditRefusalRoot,
			counts:   []int{2},
			recorded: true,
			refuse:   canary,
		},
		{
			name: "a directory the session left unreadable under /home/runner",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepUnreadableDir(t, filepath.Join(tree.root, "xZZ"+canary))
			},
			checks: auditRefusalRoot,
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

	// A second root whose directory name holds a newline is what the record step's own refusal of more than one
	// root must render as one line of text: it names the paths it found, and no name's control character may
	// stand in the log as itself, where it would start a second workflow command. The rendering is the one every
	// other refusal of the two steps uses, ? (issue #847's review finding 6).
	t.Run("the record step renders a second root's name that holds a newline as ?", func(t *testing.T) {
		t.Parallel()

		tree := newAuditRunnerTree(t)

		second := filepath.Join(tree.root, "decoy"+canary+"\nname")
		auditStepFile(t, filepath.Join(second, "bin", "Runner.Worker"), "second runner worker\n")

		record := tree.stepCode(t, auditModelRecordStep)

		out, err := tree.run(t, record)
		if err == nil {
			t.Fatalf("the record step passed over two bin/Runner.Worker files, one under a directory whose name holds a newline, want it to refuse: its root check wants one root at depth 5 or less, work pruned (issue #847)")
		}

		lines := auditStepCommandLines(out)

		if len(lines) != 1 {
			t.Errorf("the record step's output holds %d lines that start with %q (%q), want exactly one: the paths its refusal names carry their control characters neutralised, so a name holding a newline is one line of text and no second workflow command (issue #847's review finding 6)", len(lines), "::", lines)
		}

		if len(lines) == 0 {
			t.Fatalf("the record step failed with %v, output %q, which holds no :: line: every refusal of either step is an ::error title=Audit model:: line (issue #847)", err, out)
		}

		// Every control character the root check names is a ?, so the refusal holds the second root's path with
		// its own newline replaced, one line of text.
		if want := strings.ReplaceAll(second, "\n", "?"); !strings.Contains(lines[0], want) {
			t.Errorf("the record step's refusal line %q names no %q: the root check's refusal renders every control character of the paths it found as ?, as every other refusal of the two steps does, where a blank leaves the name reading as two (issue #847's review finding 6)", lines[0], want)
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
		// file is the link's name in the action's dist/upload directory, and want is how the refusal
		// line renders the link's path: every control character of it as ?.
		file string
		want string
	}{
		{
			name: "a link beside the action's files",
			file: "link.js",
			want: "link.js",
		},
		{
			// The name's space is what a field-separated entry list cannot keep apart from the entry
			// around it, so a link whose name holds one is the case the round's decision covers.
			name: "a link whose name holds a space",
			file: "a b.js",
			want: "a b.js",
		},
		{
			name: "a link whose name holds a newline",
			file: "a\nb.js",
			want: "a?b.js",
		},
	} {
		t.Run("the record step refuses "+tc.name, func(t *testing.T) {
			t.Parallel()

			tree := newAuditRunnerTree(t)

			link := filepath.Join(tree.action, "dist", "upload", tc.file)
			auditStepSymlink(t, link, "helper.js")

			out, err := tree.run(t, tree.stepCode(t, auditModelRecordStep))
			if err == nil {
				t.Fatalf("the record step passed over the upload action's tree with a link at %q, want it to refuse: a link's target is the session's to choose, and an entry list of blank-separated fields prints two links whose names and targets hold blanks as the same entry, so the record step's tree check refuses every link before the session runs (issue #847, round 4)", link)
			}

			lines := auditStepCommandLines(out)

			if len(lines) != 1 {
				t.Fatalf("the record step's output holds %d lines that start with %q (%q), want exactly one: the tree check's refusal is one ::error line that names the link by its path, its control characters rendered as ?, so a link's name cannot start a second workflow command (issue #847, round 4)", len(lines), "::", lines)
			}

			if !strings.Contains(lines[0], "::error title=Audit model::") {
				t.Fatalf("the record step failed with %v, output %q, whose one :: line is no ::error title=Audit model:: line: every refusal of either step is that line (issue #847)", err, out)
			}

			if !strings.Contains(lines[0], "the upload action's tree check") {
				t.Errorf("the record step's refusal line %q names no %q: the refusal names the tree check it is about, not the manifest or the runner checks the step ran before it (issue #847, round 4)", lines[0], "the upload action's tree check")
			}

			want := filepath.Join(tree.action, "dist", "upload", tc.want)

			if !strings.Contains(lines[0], want) {
				t.Errorf("the record step's refusal line %q names no %q: the tree check names the link's path, with each control character of it as ?, so the maintainer reads which link the action's tree holds (issue #847, round 4)", lines[0], want)
			}
		})
	}
}

// TestAuditRecordStepRefusesATreeItCannotRead pins issue #847's round-4 review finding S3: the record step runs
// before the model session and sets no PATH of its own, so it keeps find's own stderr - find's "Permission
// denied" line names a path the step's searches could not read, which is the maintainer's to repair - and its
// ERR trap's ::error line is what ends the step, never set -e's bare exit. The directory's mode is restored
// when the case ends, so no mode 000 entry outlives the test (issue #847).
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

// TestAuditRecordAndVerifyStepsHoldTheRootSearchAndLinkEdges pins the edges of the root search that both
// steps share (issue #847's audit finding L3): the runner root is the one bin/Runner.Worker that is a
// regular file at depth 5 or less under /home/runner, work pruned, so a link in that file's place is no
// second root and a real one below the depth is out of the search; both steps pass over the tree such a
// decoy leaves. The links the two steps must refuse are the drifts table's cases.
func TestAuditRecordAndVerifyStepsHoldTheRootSearchAndLinkEdges(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		apply func(t *testing.T, tree *auditRunnerTree)
	}{
		{
			name: "a linked bin/Runner.Worker at depth 2 is no runner root",
			apply: func(t *testing.T, tree *auditRunnerTree) {
				t.Helper()

				auditStepSymlink(t, filepath.Join(tree.root, "decoy", "bin", "Runner.Worker"),
					filepath.Join(tree.runner, "bin", "Runner.Worker"))
			},
		},
		{
			name: "a real bin/Runner.Worker at depth 6 is out of the search",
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

			out, err := tree.run(t, record)
			if err != nil {
				t.Fatalf("the record step over the tree with %s failed: %v, output %q: the root search reads bin/Runner.Worker regular files at depth 5 or less only, work pruned, so the decoy is no root and the step records the one root and its four nodes (issue #847's audit finding L3)", tc.name, err, out)
			}

			out, err = tree.run(t, verify)
			if err != nil {
				t.Fatalf("the verify step over the tree with %s failed: %v, output %q: it re-locates the same one root and node set the record step recorded, so the decoy changes nothing (issue #847's audit finding L3)", tc.name, err, out)
			}
		})
	}
}

// The check phrases a refusal names the check it is about by, as the steps print them (the design's S4):
// one of each list must appear in the step's output. A bare word such as "root", "node" or "link" is
// no phrase of its own: the steps' prose holds it for other reasons too, so a refusal the case is not
// about could pass for it.
var (
	auditRefusalRoot         = []string{"the runner root check"}
	auditRefusalRootOrLink   = []string{"the runner root check", "the link check"}
	auditRefusalLink         = []string{"the link check"}
	auditRefusalNode         = []string{"the runner node check"}
	auditRefusalGlobalFolder = []string{"the node global folder check"}
	auditRefusalNodeSet      = []string{"the node set check"}
	auditRefusalManifest     = []string{"the manifest check"}
	auditRefusalTree         = []string{"the upload action's tree is not the tree the job recorded before the model session"}
	auditRefusalDigests      = []string{"the upload action's code is not the code the job recorded before the model session"}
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
	case auditDriftSecondRoot:
		auditStepFile(t, filepath.Join(at, "bin", "Runner.Worker"), "second runner worker\n")
		auditStepFile(t, filepath.Join(at, "externals", "node24", "bin", "node"), auditStepNodeCanary+" second root\n")
	case auditDriftMovedRoot:
		if err := os.Rename(tree.runner, at); err != nil {
			t.Fatalf("os.Rename(%q, %q) = %v, want the runner root moved, as a session that reshaped the image would leave it (issue #847)", tree.runner, at, err)
		}
	case auditDriftSymlinkAt:
		auditStepSymlink(t, at, tree.expand(d.target))
	}
}

// requireRefusal fails unless step failed, with an ::error title=Audit model:: line that names one of the
// drift's checks, and the drift's path: the verify step's case names the recorded path where verifyPaths
// says so, since a path the model session left is one the step must not print (issue #847's audit finding
// M1).
func (tree *auditRunnerTree) requireRefusal(t *testing.T, step, out string, err error, drift auditTreeDrift, verify bool) {
	t.Helper()

	if err == nil {
		t.Fatalf("%s succeeded over the tree with %s, want it to fail: the step refuses it and names the check and the path, so the run stops before the action's code runs (issue #847)", step, drift.name)
	}

	refusal := "::error title=Audit model::"
	if !strings.Contains(out, refusal) {
		t.Fatalf("%s failed with %v, output %q, which holds no %q line: every refusal of either step is that line, so a failed run is read as a refused check rather than set -e's bare exit (issue #847)", step, err, out, refusal)
	}

	if !auditHoldsOneOf(out, drift.checks) {
		t.Errorf("%s failed with %v, output %q, which names none of %v: the refusal names the check it is about (issue #847)", step, err, out, drift.checks)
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
		scripts: filepath.Join(base, "scripts"),
	}
	tree.runner = filepath.Join(tree.root, "actions-runner", "cached", "2.338.2")
	tree.temp = filepath.Join(tree.root, "work", "_temp")
	tree.action = filepath.Join(tree.root, "work", "_actions", "actions", "upload-artifact", auditStepUploadAction)

	for _, dir := range []string{tree.audit, tree.scripts, tree.temp} {
		auditStepDir(t, dir)
	}

	auditStepFile(t, filepath.Join(tree.runner, "bin", "Runner.Worker"), "runner worker\n")
	auditStepFile(t, filepath.Join(tree.runner, "bin", "Runner.Listener"), "runner listener\n")

	// The decoy the root search prunes: a bin/Runner.Worker under work, one level shallower than the real
	// one, which a search of /home/runner with no -path /home/runner/work -prune would find as a second root.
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
	var nodes []string

	for _, node := range []string{"node20", "node20_alpine", "node24", "node24_alpine"} {
		nodes = append(nodes, filepath.Join(tree.runner, "externals", node, "bin", "node"))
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
		"{second}":         filepath.Join(tree.root, "actions-runner", "second", "2.338.2"),
		"{movedR}":         filepath.Join(tree.root, "actions-runner", "cached", "2.338.3"),
	}

	out := path

	for placeholder, replacement := range paths {
		out = strings.ReplaceAll(out, placeholder, replacement)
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

// run writes the step's script and runs it with bash, the two roots rewritten to the tree's directories,
// and returns its output: the test fails when the output holds a fixture file's bytes or the step's canary
// environment value, which no step's output may print (issue #847).
func (tree *auditRunnerTree) run(t *testing.T, code []string) (string, error) {
	t.Helper()

	return tree.runWithin(t, code, auditStepLimit)
}

// runWithin is run with the case's own limit, and its output goes to a file rather than a pipe: a step the
// limit ends while one of its own children still waits on a path's open holds no pipe open, so the case
// ends on its limit with the step's output so far instead of blocking the test binary (issue #847's audit
// finding L1).
func (tree *auditRunnerTree) runWithin(t *testing.T, code []string, limit time.Duration) (string, error) {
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

	cmd := exec.CommandContext(ctx, "/usr/bin/bash", file.Name())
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

// rewrite puts the tree's directories in place of /home/runner and /srv/audit, and drops the root
// ownership the steps install their manifests with, which a test that runs as the runner's user cannot
// set. A step that runs sudo for anything else fails the test: it would wait on a prompt no one answers.
func (tree *auditRunnerTree) rewrite(t *testing.T, script string) string {
	t.Helper()

	for _, replacement := range []struct{ old, val string }{
		{old: "/home/runner", val: tree.root},
		{old: "/srv/audit", val: tree.audit},
		{old: "sudo install -o root -g root -m 0444 ", val: "install -m 0444 "},
		{old: "sudo install -o root -g root -m 444 ", val: "install -m 444 "},
	} {
		script = strings.ReplaceAll(script, replacement.old, replacement.val)
	}

	if strings.Contains(script, "sudo") {
		t.Fatalf("the step's script %q runs sudo, which this test cannot: the record and verify steps install their manifests with sudo install and nothing else, so the rewrite above covers every sudo of the two steps; a new sudo command is one this test has to read (issue #847)", script)
	}

	return script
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

	const runbook = "../../../../docs/dev-environment.md"

	doc, err := os.ReadFile(filepath.FromSlash(runbook))
	if err != nil {
		t.Fatalf("read %s: %v, want the runbook step 10 the refusal names (issue #847)", runbook, err)
	}

	if strings.Contains(string(doc), "on a runner of the same image to find the path") {
		t.Errorf("%s still holds \"search below on a runner of the same image to find the path\": the search is anchored on the runner root the tree names, so the runbook sends the maintainer to no runner of the same image any more (issue #847)", runbook)
	}
}

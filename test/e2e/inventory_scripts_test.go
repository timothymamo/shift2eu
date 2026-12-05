//go:build e2e

package e2e_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/timothymamo/shift2eu/internal/testutil"
)

// This file runs the AWS inventory script, docs/guide/inventory/shift2eu-inventory-aws.sh,
// against a fake aws CLI (PRD #828 decision 8, milestone 1): the fakes answer
// from per-call fixtures, log every call, and fail a call the table does not
// hold, so no real cloud CLI ever runs and no credential is needed or printed.
//
// The fake is a small bash script the test writes into a temporary PATH
// directory. It logs each call's AWS_REGION and its argv, keys the call by its
// command path and the arguments that pick a fixture (a bucket, a zone, an
// instance type, a queue), answers from testdata/inventory-scripts/aws/responses.tsv,
// and exits non-zero on a call the table holds no response for. The test also
// holds every call to test/internal/cloudreadonly, the one allow list the
// guide's read-only scan shares: a fake that answered a write would not make it
// a read. Real bash and real jq run the script and build the inventory.
//
// A response line is `<key>\t<fixture>`, the fixture a path under test/e2e/testdata:
//
//   - <key> is the command path, then `|` and one group per selecting flag, each
//     group the flag's values joined with `,`, in the order the script passes
//     them. A value is its last `/`-separated segment, so a queue URL keys by
//     the name it ends in; an ARN carries no `/` in its resource part for some
//     services and a generated ID for others, so a load balancer ARN keys by its
//     name and any other ARN by its last `:`-separated segment. A call with no
//     selecting flag keys by its path alone, e.g. `ec2 describe-volumes`; a
//     per-bucket call keys `s3api get-bucket-versioning|shop-assets-example`.
//   - <fixture> is one call's answer, the JSON the CLI prints after its
//     `--query` and `--output`: a recorded file of the guide's fixtures when the
//     file is exactly one call's answer, a fixture under
//     inventory-scripts/aws/fixtures/ otherwise (a page of a hand-paged call, a
//     per-zone answer, a per-bucket answer).
//
// The fake fails a call whose key it cannot answer (exit 252), a call the
// test's environment tells it to fail (SHIFT2EU_FAKE_AWS_FAIL), answering with
// the exact bytes of the file SHIFT2EU_FAKE_AWS_FAIL_STDERR_FILE names when the
// row needs a message of its own (the one that pins issue #884), a call it must
// hold (SHIFT2EU_FAKE_AWS_HOLD_KEY until SHIFT2EU_FAKE_AWS_HOLD_RELEASE
// exists), a call whose answer the test overrides (SHIFT2EU_FAKE_AWS_OVERRIDE_*)
// and a call before which it plants a symlink (SHIFT2EU_FAKE_AWS_SYMLINK_*). No
// run may print the canary credential the test puts in the fakes' environment,
// need a real credential, open a connection or depend on the clock beyond the
// bounded waits below.
//
// The harness this file defines is source-neutral where it can be, and the GCP
// and Azure rows of PRD #828 milestone 2 use it too (inventory_scripts_gcp_test.go,
// inventory_scripts_azure_test.go): the run options and outcome, the checked
// exit statuses, the planted files and links, the modes, the clean-up, the
// canary scan and the call checks in inventory_scripts_calls_test.go. A new
// source's test adds its fake, its table and its rows, not a second harness.

const (
	// awsInventoryScriptPath is the script under test, relative to this package.
	awsInventoryScriptPath = "../../docs/guide/inventory/shift2eu-inventory-aws.sh"
	// inventoryScriptsAWSDir holds the AWS script's response table and fixtures.
	inventoryScriptsAWSDir = "testdata/inventory-scripts/aws"
	// inventoryScriptsGoldenDir holds the inventories the script writes.
	inventoryScriptsGoldenDir = "testdata/inventory-scripts/golden"
	// inventoryScriptsFixturesDir is the fake's fixture root: the response
	// table's paths are read from it, so a line may name a recorded guide
	// fixture or a fixture of the script's own.
	inventoryScriptsFixturesDir = "testdata"
	// scriptCanarySecret is the fake credential every run's environment holds and
	// no run may print (CLAUDE.md rule 3).
	scriptCanarySecret = "CANARY-inventory-script-do-not-print"
	// scriptRunTimeout bounds one script run, so a script that hangs fails its
	// row instead of the package.
	scriptRunTimeout = 3 * time.Minute
	// scriptWaitTimeout bounds a wait for the fake's marker or for a signalled
	// script to exit.
	scriptWaitTimeout = 30 * time.Second
	// awsPrintedStepNote is the line the row's step prints to its own stdout:
	// run_step must leave a step's stdout alone, since it captures the step's
	// stderr only (issue #845 item 1).
	awsPrintedStepNote = "a note the step prints to its own stdout"
	// renameArgsFile and renameReleaseFile name the files the fake mv of a run
	// that holds the rename writes, relative to the run's working directory: the
	// arguments of the rename the script is about to make, staged file and
	// inventory path, and the release the test writes once it has signalled the
	// script (issue #845 item 7).
	renameArgsFile    = "fake-mv-args"
	renameReleaseFile = "fake-mv-release"
)

// awsScriptTools are the programs the script and the fake run: the script's own
// utilities, jq, and the fake's cat, awk, ln and sleep. Each run gets a PATH
// directory of symlinks to exactly these, minus the ones its row leaves out, so
// a row that takes a tool away is not at the mercy of where the machine keeps
// it. mv is a local rename, not a network or privilege tool: the run writes the
// inventory through a temporary file beside it and renames it into place, which
// replaces a symlink planted at the inventory path instead of following it
// (auditor 1). ls is the script's own too: it reads the mode of a pre-existing
// <out>/<source> with ls -ldn, and the ACL behind macOS's @ with ls -lde
// (auditor 1, ADR 0056).
var awsScriptTools = []string{
	"bash", "cat", "awk", "jq", "ln", "ls", "mkdir", "mktemp", "mv", "rm", "sleep", "xargs",
	// A few POSIX utilities a script may use for its own messages and paths;
	// offering them changes no row, since a row that takes a tool away is the
	// row that leaves it out of this list.
	"basename", "dirname", "env", "grep", "head", "sed", "sort", "tr",
}

// awsRegion is the region the default rows collect, the recorded fixtures'
// region.
const awsRegion = "eu-central-1"

// awsRawFiles are the files the guide's AWS collect commands write in one
// region, sorted: what a run that keeps its raw output has to hold.
var awsRawFiles = []string{
	"autoscaling-groups.json",
	"ec2-instance-types.json",
	"ec2-instances.json",
	"ec2-snapshots.json",
	"ec2-volumes.json",
	"efs-file-systems.json",
	"eks.json",
	"elasticache-cache-clusters.json",
	"elasticache-replication-groups.json",
	"elasticache-serverless-caches.json",
	"elb-load-balancers.json",
	"elbv2-listeners.json",
	"elbv2-load-balancers.json",
	"elbv2-tags.json",
	"elbv2-target-groups.json",
	"kafka-clusters-v2.json",
	"lambda-functions.json",
	"opensearch-domain-names.json",
	"opensearch-domains.json",
	"opensearchserverless-batch-collections.json",
	"opensearchserverless-collections.json",
	"rds-instances.json",
	"route53-dnssec.json",
	"route53-hosted-zones.json",
	"s3-buckets.json",
	"s3-versioning.json",
	"sns-topics.json",
	"sqs-queues.json",
}

// awsOptionalRawFiles are the files the optional collect commands add.
var awsOptionalRawFiles = []string{"config.json", "route53-routed-record-sets.json"}

// fakeAWSScript is the fake `aws` the test writes into a run's PATH directory.
// It logs each call, keys it, and answers from the response table; the
// environment's hooks let a row fail, hold, override or plant a symlink at one
// call without a second fake.
const fakeAWSScript = `#!/usr/bin/env bash
set -u

log="${SHIFT2EU_FAKE_AWS_LOG:?}"
table="${SHIFT2EU_FAKE_AWS_TABLE:?}"
fixtures="${SHIFT2EU_FAKE_AWS_FIXTURES:?}"

{
  printf 'call\t%s\n' "${AWS_REGION-}"
  for arg in "$@"; do
    printf 'arg\t%s\n' "$arg"
  done
} >> "$log"

key="$1 $2"
if [ "${1-}" = "configure" ]; then
  key="$1 $2 $3"
fi

# key_value prints the part of a selecting flag's value the table keys by: a
# load balancer's name out of its ARN (arn:...:loadbalancer/app/shop-alb/0123
# is shop-alb), any other ARN's last colon-separated segment (an SNS topic ARN
# ends in its name), and any other value's last /-separated segment (so a
# queue URL keys by the queue's name).
key_value() {
  case $2 in
    arn:*)
      case $1 in
        --load-balancer-arn|--resource-arns)
          name=${2#*:loadbalancer/}
          name=${name%/*}
          printf '%s' "${name##*/}"
          ;;
        *) printf '%s' "${2##*:}" ;;
      esac
      ;;
    *) printf '%s' "${2##*/}" ;;
  esac
}

group=
prev=
flag=
for arg in "$@"; do
  if [ "$prev" = 1 ]; then
    if [ "${arg#--}" != "$arg" ]; then
      prev=0
    else
      value=$(key_value "$flag" "$arg")
      group="${group:+$group,}$value"
      continue
    fi
  fi

  case "$arg" in
    --bucket|--hosted-zone-id|--instance-types|--domain-names|--ids|--resource-arns|--queue-url|--topic-arn|--load-balancer-arn|--cluster-name|--nodegroup-name|--name|--next-token)
      if [ -n "$group" ]; then
        key="$key|$group"
      fi
      group=
      flag=$arg
      prev=1
      ;;
  esac
done
if [ -n "$group" ]; then
  key="$key|$group"
fi

if [ -n "${SHIFT2EU_FAKE_AWS_FAIL-}" ] && [ "${key#"$SHIFT2EU_FAKE_AWS_FAIL"}" != "$key" ]; then
  if [ -n "${SHIFT2EU_FAKE_AWS_FAIL_STDERR_FILE-}" ]; then
    cat "$SHIFT2EU_FAKE_AWS_FAIL_STDERR_FILE" >&2
    exit 254
  fi
  printf 'An error occurred (AccessDenied) when calling the fake operation %s\n' "$key" >&2
  exit 254
fi

if [ -n "${SHIFT2EU_FAKE_AWS_SYMLINK_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_AWS_SYMLINK_KEY"}" != "$key" ]; then
  ln -s "$SHIFT2EU_FAKE_AWS_SYMLINK_TARGET" "$SHIFT2EU_FAKE_AWS_SYMLINK_PATH"
fi

if [ -n "${SHIFT2EU_FAKE_AWS_HOLD_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_AWS_HOLD_KEY"}" != "$key" ]; then
  : > "$SHIFT2EU_FAKE_AWS_HOLD_STARTED"
  waited=0
  while [ ! -e "$SHIFT2EU_FAKE_AWS_HOLD_RELEASE" ]; do
    sleep 0.1
    waited=$((waited + 1))
    if [ "$waited" -ge 300 ]; then
      printf 'fake aws: gave up waiting for %s\n' "$SHIFT2EU_FAKE_AWS_HOLD_RELEASE" >&2
      exit 253
    fi
  done
fi

if [ -n "${SHIFT2EU_FAKE_AWS_OVERRIDE_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_AWS_OVERRIDE_KEY"}" != "$key" ]; then
  printf '%s\n' "$SHIFT2EU_FAKE_AWS_OVERRIDE_STDOUT"
  exit 0
fi

fixture=
while IFS=$'\t' read -r recorded response; do
  if [ "$recorded" = "$key" ]; then
    fixture="$response"
    break
  fi
done < "$table"

if [ -z "$fixture" ]; then
  printf 'fake aws: no recorded response for %s (argv: %s)\n' "$key" "$*" >&2
  exit 252
fi

cat "$fixtures/$fixture"
`

// awsCall is one call the fake answered: the AWS_REGION it ran with and its
// arguments, the CLI's own name left out.
type awsCall struct {
	region string
	args   []string
}

// String returns the call as a reader names it.
func (c awsCall) String() string {
	return strings.Join(c.args, " ")
}

// cli is the CLI the fake stands in for.
func (c awsCall) cli() string { return "aws" }

// arguments are the call's arguments, the CLI's own name left out.
func (c awsCall) arguments() []string { return c.args }

// logLine names the call as the fake's log holds it: the region the run's
// environment named, then the call.
func (c awsCall) logLine() string {
	return fmt.Sprintf("AWS_REGION=%s aws %s", c.region, c.String())
}

// scriptRunOptions is what one run of the script gets beyond the fakes: its
// arguments, the environment entries its row adds, the tools its row leaves off
// PATH, the call its fake fails, overrides, holds or plants a symlink before,
// and the directory it runs in.
type scriptRunOptions struct {
	args []string
	env  map[string]string
	// omitTools leaves these programs off the run's PATH.
	omitTools []string
	// noAWS leaves the fake aws off the run's PATH.
	noAWS bool
	// noGCloud leaves the fake gcloud off the run's PATH.
	noGCloud bool
	// noAZ leaves the fake az off the run's PATH.
	noAZ bool
	// overrideStdout, with overrideKey, is the call whose answer the fake prints
	// instead of its fixture; overrideFile, with overrideKey, is a file whose
	// bytes it prints instead, so a row can answer with no bytes at all.
	overrideKey    string
	overrideStdout string
	overrideFile   string
	// overrideKey2, with override2Stdout, is a second call the fake answers with
	// one line of its own: the GCP fake's second slot, so one row can override
	// both the asset listing and the sign-in's answer (issue #871).
	overrideKey2    string
	override2Stdout string
	// symlinkKey, with symlinkTarget, is the call before which the fake plants a
	// symlink inside this run's raw directory to a file outside --out.
	symlinkKey    string
	symlinkTarget string
	// script, when set, is the script the row runs instead of the committed one:
	// the committed script with one line added, for the row whose step prints to
	// its stdout, which no guide command does (awsScriptWithPrintingStep).
	script string
	// toolWrappers replaces a tool on the run's PATH with a script of the row's
	// own, keyed by the tool's name: @REAL@ in the script is the machine's own
	// tool, which the run's PATH holds only through this file. The rows that
	// need a tool to act as the script runs it use it: the fake mv that plants a
	// directory or a link at the inventory's path before the rename, the one that
	// holds the run at the rename, and the fake jq that fails one read inside a
	// loop (issues #845 and #848).
	toolWrappers map[string]string
	// holdAtRename makes the run's PATH hold a fake mv that waits at the
	// inventory's rename, so a row signals the script with the staged file in
	// --out: the script's trap then has that file to remove, which the row would
	// not see with a signal during a collect call (issue #845 item 7).
	holdAtRename bool
	// dir is the run's working directory; "" gives it a fresh one.
	dir string
	// plant prepares the working directory before the run, for the rows that
	// plant a file, a directory or a symlink.
	plant func(t *testing.T, dir string)
}

// scriptRunOutcome is what a run of an inventory script did, whichever source
// it collects: its streams, its exit status and the directory it ran in. The
// run records of every source embed it, so the checks that read nothing but
// those serve each source's rows alike (PRD #828 milestone 2 adds the GCP rows
// in inventory_scripts_gcp_test.go and the Azure rows in
// inventory_scripts_azure_test.go).
type scriptRunOutcome struct {
	stdout, stderr string
	exit           int
	dir            string
}

// base returns the run's outcome, for the checks that read only it.
func (r scriptRunOutcome) base() scriptRunOutcome { return r }

// scriptRunBase is a source's run record, read through its outcome alone.
type scriptRunBase interface{ base() scriptRunOutcome }

// scriptRun is what one AWS run did: its outcome and the calls the fake
// answered.
type scriptRun struct {
	scriptRunOutcome

	calls []awsCall
}

// requireAWSInventoryScript fails the test when the committed script is
// missing, naming the target that writes it.
func requireAWSInventoryScript(t *testing.T) {
	t.Helper()

	if _, err := os.Stat(awsInventoryScriptPath); err != nil {
		t.Fatalf("read the AWS inventory script %s: %v: `make inventory-scripts` generates it from docs/guide/inventory.md and docs/guide/inventory/aws.jq",
			awsInventoryScriptPath, err)
	}
}

// awsInventoryScriptAbs returns the script's absolute path: a run's working
// directory is a temporary one of its own, so the package-relative constant
// would not resolve there.
func awsInventoryScriptAbs(t *testing.T) string {
	t.Helper()

	path, err := filepath.Abs(awsInventoryScriptPath)
	if err != nil {
		t.Fatalf("resolve the AWS inventory script %s: %v", awsInventoryScriptPath, err)
	}

	return path
}

// TestInventoryScriptAWS runs the AWS script against fake aws CLIs: the PRD
// #828 milestone 1 acceptance criteria, each a row.
func TestInventoryScriptAWS(t *testing.T) {
	requireAWSInventoryScript(t)

	jq := jqPath(t)

	t.Run("a default run builds the golden inventory and removes its raw output", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.calls)

		// The rows below read the calls the fake logged, and the allow list above
		// passes over an empty list: the default run makes the guide's every collect
		// call, so a log the parser reads as nothing fails here rather than letting
		// those checks pass vacantly (N-d).
		wantCallsRecorded(t, run.calls, 30)

		inventory := readInventory(t, run)

		testutil.Golden(t, filepath.Join(inventoryScriptsGoldenDir, "aws.inventory.golden"), inventory)

		raw := filepath.Join(run.outDir(), "aws")
		if _, err := os.Stat(raw); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists after a run without --keep-raw, want the raw output removed: the jq program read it, and the guide deletes it", raw)
		}
	})

	t.Run("--keep-raw keeps the files the guide's commands write", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{args: []string{"--keep-raw"}, env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.calls)

		raw := filepath.Join(run.outDir(), "aws", awsRegion)

		wantFileNames(t, raw, awsRawFiles)

		// The script's inventory is what the guide's Build command writes from the
		// raw output the same run kept with the committed aws.jq: the script embeds
		// the program, so the two must agree byte for byte.
		built := buildGuideInventory(t, jq, filepath.Join(run.outDir(), "aws"))

		if got := readInventory(t, run); !bytes.Equal(got, built) {
			t.Errorf("the script's inventory is not what `jq -n -f %s %s/*/*.json` writes from the raw output it kept, want the same bytes\n%s",
				filepath.Join("../../docs/guide/inventory", "aws.jq"), filepath.Join(run.outDir(), "aws"), firstBytesDifference(got, built))
		}
	})

	t.Run("--with-optional runs the optional commands and adds their golden", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{args: []string{"--with-optional", "--keep-raw"}, env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.calls)

		for _, call := range []string{"configservice select-resource-config", "route53 list-resource-record-sets"} {
			if !hasCall(run.calls, call) {
				t.Errorf("--with-optional ran no `aws %s`, want the optional commands run: the fakes record their calls", call)
			}
		}

		raw := filepath.Join(run.outDir(), "aws", awsRegion)

		wantFileNames(t, raw, append(slices.Clone(awsRawFiles), awsOptionalRawFiles...))

		inventory := readInventory(t, run)

		testutil.Golden(t, filepath.Join(inventoryScriptsGoldenDir, "aws-optional.inventory.golden"), inventory)

		if built := buildGuideInventory(t, jq, filepath.Join(run.outDir(), "aws")); !bytes.Equal(inventory, built) {
			t.Errorf("the optional run's inventory is not what the guide's Build command writes from its kept raw output, want the same bytes\n%s", firstBytesDifference(inventory, built))
		}
	})

	t.Run("without --with-optional the optional commands do not run and stderr names each skipped", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 0)

		for _, call := range []string{"configservice select-resource-config", "route53 list-resource-record-sets"} {
			if hasCall(run.calls, call) {
				t.Errorf("a run without --with-optional ran `aws %s`, want it skipped", call)
			}
		}

		for _, word := range []string{"route53", "config"} {
			if !strings.Contains(strings.ToLower(run.stderr), word) {
				t.Errorf("stderr does not name the skipped optional step that mentions %q, want each skipped step and what it loses named (PRD #828, --with-optional)\nstderr = %q",
					word, run.stderr)
			}
		}
	})

	t.Run("--region collects once per region with AWS_REGION set", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			args: []string{"--keep-raw", "--region", "eu-central-1", "--region", "eu-west-1"},
		})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.calls)

		for _, region := range []string{"eu-central-1", "eu-west-1"} {
			raw := filepath.Join(run.outDir(), "aws", region)

			wantFileNames(t, raw, awsRawFiles)

			if !hasCallInRegion(run.calls, "ec2 describe-volumes", region) {
				t.Errorf("no `aws ec2 describe-volumes` ran with AWS_REGION=%s, want every collect command once per region", region)
			}
		}
	})

	t.Run("--region all describes the regions first and collects each", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{args: []string{"--keep-raw", "--region", "all"}})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.calls)

		if len(run.calls) == 0 || !hasCall(run.calls, "ec2 describe-regions") {
			t.Errorf("the run made no `aws ec2 describe-regions`, want the enabled regions read for --region all (PRD #828 decision 4)\ncalls = %v", callStrings(run.calls))
		}

		if at, collect := callIndex(run.calls, "ec2 describe-regions"), firstCollectIndex(run.calls); at < 0 || collect < 0 || at > collect {
			t.Errorf("`aws ec2 describe-regions` did not run before the first collect call, want the regions read first\ncalls = %v", callStrings(run.calls))
		}

		for _, region := range []string{"eu-central-1", "eu-west-1"} {
			raw := filepath.Join(run.outDir(), "aws", region)

			wantFileNames(t, raw, awsRawFiles)

			if !hasCallInRegion(run.calls, "ec2 describe-volumes", region) {
				t.Errorf("no `aws ec2 describe-volumes` ran with AWS_REGION=%s, want every region describe-regions returned collected", region)
			}
		}
	})

	t.Run("no region anywhere exits 2 with no region: pass --region", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_AWS_FAIL": "configure get region"}})

		wantExit(t, run, 2)

		if !strings.Contains(run.stderr, "no region: pass --region") {
			t.Errorf("stderr = %q, want `no region: pass --region`: with AWS_REGION, AWS_DEFAULT_REGION and the CLI's configured region empty the script stops (PRD #828 decision 11)", run.stderr)
		}

		if hasCall(run.calls, "ec2 describe-instances") {
			t.Errorf("a run with no region collected, want it stopped before any collect call\ncalls = %v", callStrings(run.calls))
		}
	})

	t.Run("a failed collect step is named, the run goes on, builds and exits 1", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "ec2 describe-volumes")})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "ec2-volumes.json") {
			t.Errorf("stderr does not name the failed step ec2-volumes.json, want it named (PRD #828 decision 9)\nstderr = %q", run.stderr)
		}

		if !hasCall(run.calls, "autoscaling describe-auto-scaling-groups") {
			t.Errorf("a later collect step did not run after the failed one, want the run to go on\ncalls = %v", callStrings(run.calls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
			t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
		}
	})

	t.Run("a failing CLI call's stderr is echoed with its control characters stripped", func(t *testing.T) {
		// The fake answers the failed call with a message that carries a terminal
		// escape, an OSC title sequence, a carriage return, a lone C1 byte and a
		// second line: an error text the cloud returns can hold any of them, and the
		// script echoes it to the terminal (issue #884). The run's outcome is the
		// failed step's, as the row above pins it; what this row adds is what reaches
		// stderr.
		run := runAWSScript(t, scriptRunOptions{env: withEnv(
			awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "ec2 describe-volumes"),
			"SHIFT2EU_FAKE_AWS_FAIL_STDERR_FILE", controlCharacterStderrFile(t))})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "ec2-volumes.json") {
			t.Errorf("stderr does not name the failed step ec2-volumes.json, want it named as the row above names it (PRD #828 decision 9)\nstderr = %q", run.stderr)
		}

		if !hasCall(run.calls, "autoscaling describe-auto-scaling-groups") {
			t.Errorf("a later collect step did not run after the failed one, want the run to go on\ncalls = %v", callStrings(run.calls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
			t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
		}

		wantControlCharactersStripped(t, run)
	})

	t.Run("a jq that cannot filter a failing call's stderr shows a fixed line instead", func(t *testing.T) {
		// show_err hands the captured stderr to jq and prints what jq returns, and
		// an error text is never shown unfiltered: when the filter fails, a fixed
		// line stands in for the whole text, so the run loses the text and not the
		// guard (issue #884). The fake jq fails only the call show_err makes (-Rr
		// with a filter that explodes the text into its code points) and is the
		// machine's jq for every other call, so the run reaches the step and its
		// outcome is the failed step's, as the row above pins it.
		run := runAWSScript(t, scriptRunOptions{
			env: withEnv(
				awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "ec2 describe-volumes"),
				"SHIFT2EU_FAKE_AWS_FAIL_STDERR_FILE", controlCharacterStderrFile(t)),
			toolWrappers: map[string]string{
				"jq": fakeJQFailingTheFilter("fake jq: the filter of the echoed stderr failed"),
			},
		})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, controlCharacterStderrFallback) {
			t.Errorf("stderr = %q, want the fixed line %q in place of the CLI's text: a text jq could not filter is never shown unfiltered (issue #884)",
				run.stderr, controlCharacterStderrFallback)
		}

		for _, text := range controlCharacterStderrText {
			if strings.Contains(run.stderr, text) {
				t.Errorf("stderr = %q, want no %q: a text jq could not filter is not shown at all, so not even a visible word of it reaches the terminal (issue #884)",
					run.stderr, text)
			}
		}

		wantNoControlRunes(t, run.stderr)
	})

	t.Run("the first command of a multi-command step failing skips the step's later commands", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "s3api list-buckets")})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "s3-buckets.json") {
			t.Errorf("stderr does not name the failed step s3-buckets.json, want it named\nstderr = %q", run.stderr)
		}

		if hasCall(run.calls, "s3api get-bucket-versioning") {
			t.Errorf("the step's later command ran after its first command failed, want the step's later commands skipped: run_step's ERR trap ends the step at its first failed statement\ncalls = %v", callStrings(run.calls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
			t.Errorf("the run built no inventory (%v), want it built and the exit status to say a step failed", err)
		}
	})

	t.Run("no jq on PATH exits 3 before any CLI call", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{omitTools: []string{"jq"}, env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 3)

		if !strings.Contains(run.stderr, "jq") {
			t.Errorf("stderr = %q, want it naming the missing jq and where the guide says to get it", run.stderr)
		}

		wantNoCalls(t, run)
	})

	t.Run("no aws on PATH exits 3 before any CLI call", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{noAWS: true, env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 3)

		if !strings.Contains(run.stderr, "aws") {
			t.Errorf("stderr = %q, want it naming the missing aws CLI and where the guide says to get it", run.stderr)
		}

		wantNoCalls(t, run)
	})

	t.Run("a failed sign-in exits 4 before any collect call", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "sts get-caller-identity")})

		wantExit(t, run, 4)

		if !strings.Contains(run.stderr, "get-caller-identity") {
			t.Errorf("stderr = %q, want the sign-in check's own failure named (PRD #828, Sign-in)", run.stderr)
		}

		if hasCall(run.calls, "ec2 describe-instances") {
			t.Errorf("a run whose sign-in failed collected, want it stopped before any collect call\ncalls = %v", callStrings(run.calls))
		}
	})

	t.Run("a failed sign-in's stderr is shown with its control characters stripped", func(t *testing.T) {
		// aws sts get-caller-identity runs outside a step, so its stderr reaches the
		// terminal as the CLI wrote it: an error text can carry a terminal escape, an
		// OSC title sequence, a carriage return or a C1 byte, and the run shows it
		// through show_err instead (issue #887). The outcome is the failed sign-in's,
		// as the row above pins it; what this row adds is what reaches stderr.
		run := runAWSScript(t, scriptRunOptions{env: withEnv(
			awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "sts get-caller-identity"),
			"SHIFT2EU_FAKE_AWS_FAIL_STDERR_FILE", controlCharacterStderrFile(t))})

		wantExit(t, run, 4)

		if !strings.Contains(run.stderr, "get-caller-identity") {
			t.Errorf("stderr = %q, want the sign-in check's own failure still named (PRD #828, Sign-in)", run.stderr)
		}

		wantControlCharactersStripped(t, run)
	})

	t.Run("a failed --region all describe-regions' stderr is shown with its control characters stripped", func(t *testing.T) {
		// aws ec2 describe-regions runs outside a step in the --region all branch,
		// so its stderr reaches the terminal as the CLI wrote it: it is shown through
		// show_err instead (issue #887). The outcome is the failed read's, as the
		// sign-in row above pins it; what this row adds is what reaches stderr.
		run := runAWSScript(t, scriptRunOptions{
			args: []string{"--region", "all"},
			env: withEnv(
				awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "ec2 describe-regions"),
				"SHIFT2EU_FAKE_AWS_FAIL_STDERR_FILE", controlCharacterStderrFile(t)),
		})

		wantExit(t, run, 4)

		if !strings.Contains(run.stderr, "describe-regions") {
			t.Errorf("stderr = %q, want the failed regions read still named: the guide's policy grants ec2:DescribeRegions", run.stderr)
		}

		wantControlCharactersStripped(t, run)
	})

	t.Run("a failed jq read of the describe-regions answer is shown with its control characters stripped", func(t *testing.T) {
		// The two jq reads of the --region all describe-regions answer run outside
		// a step too, and a type error of theirs quotes the answer: an answer whose
		// Regions is a string where the program iterates over an array makes the
		// first read fail, and jq prints the U+009B, the C1 CSI, that string holds
		// raw (a C0 one it escapes), so the read wrote the byte to the terminal
		// unfiltered (issue #887). The run keeps the failed read's outcome, as the
		// describe-regions row above pins it; what this row adds is what reaches
		// stderr: the read's own error text, its control characters filtered out
		// rather than the text dropped.
		run := runAWSScript(t, scriptRunOptions{
			args:           []string{"--region", "all"},
			env:            awsRegionEnv(awsRegion),
			overrideKey:    "ec2 describe-regions",
			overrideStdout: awsRegionsControlCharacterAnswer,
		})

		wantExit(t, run, 4)

		if !hasCall(run.calls, "ec2 describe-regions") {
			t.Errorf("the run made no `aws ec2 describe-regions`, the call whose answer the failing jq read reads, want it made and its answer refused\ncalls = %v", callStrings(run.calls))
		}

		if !strings.Contains(run.stderr, "its answer is no list of regions") {
			t.Errorf("stderr = %q, want the failed read's own message still shown: the guide's policy grants ec2:DescribeRegions, and an answer that is no list of regions is refused (PRD #828, --region all)", run.stderr)
		}

		if !strings.Contains(run.stderr, awsRegionsErrorText) {
			t.Errorf("stderr = %q, want the jq type error %q: a read that fails is still shown, and its text filtered rather than dropped (issue #887)",
				run.stderr, awsRegionsErrorText)
		}

		wantNoControlRunes(t, run.stderr)
	})

	t.Run("usage errors exit 2 before any CLI call", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{name: "an unknown option", args: []string{"--bogus"}},
			{name: "a missing value", args: []string{"--out"}},
			{name: "a region beside --region all", args: []string{"--region", "eu-central-1", "--region", "all"}},
			{name: "--region --all", args: []string{"--region", "--all"}},
			{name: "--region -", args: []string{"--region", "-"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAWSScript(t, scriptRunOptions{args: tc.args, env: awsRegionEnv(awsRegion)})

				wantExit(t, run, 2)
				wantNoCalls(t, run)
			})
		}
	})

	t.Run("a non-empty <out>/aws is refused before any CLI call", func(t *testing.T) {
		planted := filepath.Join("inventories", "aws")

		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, planted, "planted.json"), "{}\n")
			},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, planted, "planted.json")); err != nil {
			t.Errorf("the refusal removed the planted file under <out>/aws (%v), want nothing on disk changed: two runs never merge their output", err)
		}
	})

	t.Run("--out '', / and -x, and a --out that resolves to the root, are refused before any CLI call and change nothing", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
			// wantRootMessage marks the --out values that resolve to the root
			// directory without being spelled `/`: the refusal names the root, so
			// the row says why the run stops and holds on a runner that may write
			// /, where the mkdir under it would succeed (issue #845 item 2).
			wantRootMessage bool
		}{
			{name: "an empty --out", args: []string{"--out", ""}},
			{name: "/ as --out", args: []string{"--out", "/"}},
			{name: "a --out that starts with -", args: []string{"--out", "-x"}},
			{name: "/./ as --out", args: []string{"--out", "/./"}, wantRootMessage: true},
			{name: "/x/../.. as --out", args: []string{"--out", "/x/../.."}, wantRootMessage: true},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAWSScript(t, scriptRunOptions{args: tc.args, env: awsRegionEnv(awsRegion)})

				wantExit(t, run, 2)
				wantNoCalls(t, run)

				wantDirectoryEmpty(t, run.dir)

				if tc.wantRootMessage {
					wantRootRefusal(t, run, tc.args[1])
				}

				if tc.args[1] == "/" {
					if _, err := os.Stat("/aws"); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("/aws exists after a run refused `--out /`, want nothing on disk changed")
					}
				}
			})
		}
	})

	t.Run("a --out that is a symlink is refused and its target unchanged", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			args: []string{"--out", "link"},
			env:  awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "target", "planted.json"), "{}\n")
				plantSymlink(t, filepath.Join(dir, "link"), filepath.Join(dir, "target"))
			},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, "target", "planted.json")); err != nil {
			t.Errorf("the planted target lost its file (%v), want the target unchanged: rm -r never follows a symbolic link", err)
		}
	})

	t.Run("a <out>/aws that is a symlink is refused and its target unchanged", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "planted-aws", "planted.json"), "{}\n")

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o750); err != nil {
					t.Fatalf("create the planted --out: %v", err)
				}

				plantSymlink(t, filepath.Join(dir, "inventories", "aws"), filepath.Join(dir, "planted-aws"))
			},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		if _, err := os.Lstat(filepath.Join(run.dir, "inventories", "aws")); err != nil {
			t.Errorf("the refusal removed the planted <out>/aws symlink (%v), want the link and its target unchanged", err)
		}

		if _, err := os.Stat(filepath.Join(run.dir, "planted-aws", "planted.json")); err != nil {
			t.Errorf("the planted target lost its file (%v), want it unchanged", err)
		}
	})

	t.Run("a --out whose mkdir fails is refused and removes nothing", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			args: []string{"--out", filepath.Join("not-a-directory", "inventories")},
			env:  awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "not-a-directory"), "a regular file\n")
			},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, "not-a-directory")); err != nil {
			t.Errorf("the refusal removed the regular file in --out's place (%v), want nothing removed", err)
		}
	})

	t.Run("a --out under a parent that is a symlink to a directory is accepted", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			args: []string{"--out", filepath.Join("link", "inventories")},
			env:  awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "real"), 0o750); err != nil {
					t.Fatalf("create the planted parent: %v", err)
				}

				plantSymlink(t, filepath.Join(dir, "link"), filepath.Join(dir, "real"))
			},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.dir, "real", "inventories", "aws.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory under the symlinked parent (%v), want it accepted: only `--out` itself and <out>/aws may not be symlinks", err)
		}
	})

	t.Run("a pre-existing --out that another local user could write to is refused before any CLI call", func(t *testing.T) {
		// --out itself is checked too, not only <out>/aws: whoever can write to
		// --out can rename the visitor's <out>/aws away mid-run and put a directory
		// of their own there, so the run would write through a link to a FIFO they
		// own or read forged files back from the build. A --out another local user
		// can write to is refused before any CLI call, 0777 for group and other and
		// 0770 for the group alone (M1, round 2). A directory the test's own user
		// owns is the only shape a row can plant, so the not-owned half of the
		// refusal cannot be reached without root.
		for _, tc := range []struct {
			name string
			mode fs.FileMode
		}{
			{name: "group and other", mode: 0o777},
			{name: "the group alone", mode: 0o770},
		} {
			t.Run(tc.name, func(t *testing.T) {
				run := runAWSScript(t, scriptRunOptions{
					env: awsRegionEnv(awsRegion),
					plant: func(t *testing.T, dir string) {
						t.Helper()

						openToOtherUsers(t, filepath.Join(dir, "inventories"), tc.mode)
					},
				})

				wantExit(t, run, 2)
				wantNoCalls(t, run)

				wantWritableRefusal(t, run, "inventories")
			})
		}
	})

	t.Run("a pre-existing --out whose mode string shows an ACL is refused before any CLI call", func(t *testing.T) {
		// The ACL half of the --out check: an ACL out of the mode bits lets another
		// local user write to a directory whose mode lets the owner alone do so, and
		// the refusal of the marker comes before any CLI call (L1, round 2).
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingACL("inventories")},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantACLRefusal(t, run, "inventories")
	})

	t.Run("a pre-existing --out whose mode string shows @ and an ACL entry under ls -lde is refused before any CLI call", func(t *testing.T) {
		// macOS prints @ after the mode bits for a directory with extended
		// attributes or an ACL, and keeps an ACL's entries out of ls -ld: only
		// ls -lde prints them, after the mode line. A directory whose -lde output
		// holds more than that line has an ACL, so it is refused like the + marker
		// (L1, round 3).
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingMacACL("inventories", true)},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantACLRefusal(t, run, "inventories")
	})

	t.Run("a pre-existing --out whose mode string shows @ but whose ls -lde output is one line is accepted", func(t *testing.T) {
		// On macOS @ marks an extended attribute as well as an ACL, so @ alone is no
		// refusal: a directory whose ls -lde output is the mode line alone has an
		// attribute and no ACL, and the run goes on (L1, round 3).
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingMacACL("inventories", false)},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory into an --out whose @ marks an attribute alone (%v), want it accepted: only an ACL after the mode line is refused (L1, round 3)", err)
		}
	})

	t.Run("a pre-existing --out that is sticky is accepted", func(t *testing.T) {
		// A sticky world-writable --out such as /tmp itself is safe: inside it only
		// a directory's own owner can rename it, so the visitor's <out>/aws stays
		// theirs and the run goes on (M1, round 2).
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				openToOtherUsers(t, filepath.Join(dir, "inventories"), 0o777|fs.ModeSticky)
			},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory into the sticky --out (%v), want it accepted: only a directory's own owner can rename <out>/aws inside a sticky directory, so a world-writable --out there is no hole (M1)", err)
		}
	})

	t.Run("a sticky --out owned by another user is refused before any CLI call", func(t *testing.T) {
		// A sticky directory only lets an entry's owner, the directory's owner or
		// root rename that entry, so a sticky --out another local user owns is not
		// safe: as its owner they can rename the visitor's <out>/aws away mid-run and
		// put a directory of their own there. The real directory here is the
		// visitor's, so the refusal can only come from the owner ls -ldn reports: the
		// fake ls answers a numeric owner of 1234 for it (M1, round 3).
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				openToOtherUsers(t, filepath.Join(dir, "inventories"), 0o777|fs.ModeSticky)
			},
			toolWrappers: map[string]string{"ls": fakeLSStickyOwnedBy("inventories", "1234")},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantNotYoursRefusal(t, run, "inventories")
	})

	t.Run("a sticky --out owned by root is accepted", func(t *testing.T) {
		// /tmp itself is root's and sticky, and the owner's being root is what makes
		// it safe, so ls -ldn's numeric owner 0 is accepted and the run goes on
		// (M1, round 3).
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				openToOtherUsers(t, filepath.Join(dir, "inventories"), 0o777|fs.ModeSticky)
			},
			toolWrappers: map[string]string{"ls": fakeLSStickyOwnedBy("inventories", "0")},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory into a sticky --out owned by root (%v), want it accepted: root is trusted as /tmp's owner is (M1, round 3)", err)
		}
	})

	t.Run("a --out another local user makes between the check and mkdir is refused before any CLI call", func(t *testing.T) {
		// A --out that does not exist yet was never checked, so another local user
		// could make it, world-writable, between the script's `[ -d ]` and its
		// mkdir -p. The fake mkdir makes it 0777 first, the race's result, and the
		// check after mkdir -p refuses it before any CLI call (L1, round 3).
		run := runAWSScript(t, scriptRunOptions{
			env:          awsRegionEnv(awsRegion),
			toolWrappers: map[string]string{"mkdir": fakeMkdirMakingTheOutFirst("inventories")},
		})

		t.Cleanup(func() {
			if err := os.Chmod(filepath.Join(run.dir, "inventories"), 0o700); err != nil && !errors.Is(err, os.ErrNotExist) { //nolint:gosec // restoring the user's own bits, so the run's temporary directory is removable
				t.Errorf("restore the user's own bits on the --out the fake mkdir made: %v", err)
			}
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantWritableRefusal(t, run, "inventories")
	})

	t.Run("a --out swapped for a symlink between the check and mkdir is refused before any CLI call", func(t *testing.T) {
		// A --out that does not exist yet was never checked, so another local
		// user could make it a symbolic link, to a directory the visitor owns,
		// between the script's `[ -L ]` and its mkdir -p: mkdir -p follows the
		// link and succeeds, and ls -ldn lists a link's own mode string, which
		// begins with l, not the directory's. `[ -O ]` follows the link too, so
		// the re-check after mkdir -p has to refuse the link itself, before any
		// CLI call (S1).
		run := runAWSScript(t, scriptRunOptions{
			env:          awsRegionEnv(awsRegion),
			toolWrappers: map[string]string{"mkdir": fakeMkdirPlantingALinkAt("inventories", "inventories-target")},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantLinkRefusal(t, run, "inventories")
	})

	t.Run("a pre-existing --out whose mode ls -ldn cannot read is refused before any CLI call", func(t *testing.T) {
		// ls -ldn is how the script reads a path's mode, so a call that fails
		// leaves it no way to tell whether another local user could write
		// there: it refuses the --out rather than going on (S5).
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSFailingMode("inventories")},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantUnreadableRefusal(t, run, "mode", "ls -ldn", "inventories")
	})

	t.Run("a pre-existing --out whose ACL ls -lde cannot read is refused before any CLI call", func(t *testing.T) {
		// macOS marks an ACL with @ after the mode bits and keeps its entries out
		// of the mode line, so only ls -lde tells an attribute from an ACL: an
		// -lde that fails leaves the script unable to tell, and it refuses the
		// --out rather than going on (S5).
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingMacACLFailingExtended("inventories")},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantUnreadableRefusal(t, run, "ACL", "ls -lde", "inventories")
	})

	t.Run("clean-up removes a symlink inside the raw output and leaves its target", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			env:           awsRegionEnv(awsRegion),
			symlinkKey:    "ec2 describe-snapshots",
			symlinkTarget: "outside.json",
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "outside.json"), "{}\n")
			},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.dir, "outside.json")); err != nil {
			t.Errorf("the clean-up removed the planted link's target (%v), want the target unchanged: rm -r removes a link inside the directory as a link", err)
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists after clean-up, want it removed with the link inside it", filepath.Join(run.outDir(), "aws"))
		}
	})

	t.Run("a failed build exits 5, leaves no inventory and keeps the raw output", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{name: "without --keep-raw", args: nil},
			{name: "with --keep-raw", args: []string{"--keep-raw"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAWSScript(t, scriptRunOptions{
					args:           tc.args,
					env:            awsRegionEnv(awsRegion),
					overrideKey:    "ec2 describe-volumes",
					overrideStdout: "this is not JSON",
				})

				wantExit(t, run, 5)

				if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("a failed build left %s behind, want no half-written inventory", filepath.Join(run.outDir(), "aws.inventory.json"))
				}

				raw := filepath.Join(run.outDir(), "aws", awsRegion)

				wantFileNames(t, raw, awsRawFiles)

				if !strings.Contains(run.stderr, filepath.Join("inventories", "aws")) {
					t.Errorf("stderr = %q, want it saying where the raw output is kept after a failed build (PRD #828, exit 5)", run.stderr)
				}

				wantNoStagedInventory(t, run.outDir(), "aws")
			})
		}
	})

	t.Run("a failed build's jq error text is shown with its control characters stripped", func(t *testing.T) {
		// The fake answers the volumes call with a value that is no array and holds
		// U+009B, the C1 CSI: the build's program quotes the value in the type error
		// it writes to stderr, and jq prints a C1 byte raw (a C0 one it escapes), so
		// a build that fails on it writes the byte to the terminal unfiltered (issue
		// #887). The run keeps the failed build's outcome, as the row above pins it;
		// what this row adds is what reaches stderr: the build's own text, its
		// control characters filtered out rather than the text dropped.
		run := runAWSScript(t, scriptRunOptions{
			env:            awsRegionEnv(awsRegion),
			overrideKey:    "ec2 describe-volumes",
			overrideStdout: awsBuildControlCharacterAnswer,
		})

		wantExit(t, run, 5)

		if !strings.Contains(run.stderr, "the build failed") {
			t.Errorf("stderr = %q, want it naming the failed build (PRD #828, exit 5)", run.stderr)
		}

		if !strings.Contains(run.stderr, awsBuildErrorText) {
			t.Errorf("stderr = %q, want the build's own jq error text %q: a build that fails is still shown, and its text filtered rather than dropped (issue #887)",
				run.stderr, awsBuildErrorText)
		}

		wantNoControlRunes(t, run.stderr)
	})

	t.Run("a failing pipeline head is reported and the step fails", func(t *testing.T) {
		tests := []struct {
			name   string
			fail   string
			step   string
			args   []string
			notRun [][]string
			// ran is the call the row's failing pipeline head names, which the run
			// has to have made: an empty call log would leave every notRun check
			// above passing vacuously, so each row holds the log it reads first
			// (issue #845 item 7).
			ran string
		}{
			{
				name:   "sns list-topics",
				fail:   "sns list-topics",
				step:   "sns-topics.json",
				notRun: [][]string{{"sns get-topic-attributes"}},
				ran:    "sns list-topics",
			},
			{
				name:   "sqs list-queues",
				fail:   "sqs list-queues",
				step:   "sqs-queues.json",
				notRun: [][]string{{"sqs get-queue-attributes"}},
				ran:    "sqs list-queues",
			},
			{
				name:   "eks list-clusters",
				fail:   "eks list-clusters",
				step:   "eks.json",
				notRun: [][]string{{"eks describe-cluster"}, {"eks list-nodegroups"}},
				ran:    "eks list-clusters",
			},
			{
				name:   "the first batched ec2 describe-instance-types call",
				fail:   "ec2 describe-instance-types|c7i.metal-24xl,m5.large,m5.metal",
				step:   "instance types",
				notRun: [][]string{{"ec2 describe-instance-types", "r6g.large"}},
				ran:    "ec2 describe-instance-types",
			},
			{
				name: "s3api get-bucket-versioning on a bucket that is not the last",
				fail: "s3api get-bucket-versioning|shop-assets-example",
				step: "s3-buckets.json",
			},
			{
				name: "elbv2 describe-listeners on a load balancer that is not the last",
				fail: "elbv2 describe-listeners|shop-alb",
				step: "elbv2-load-balancers.json",
			},
			{
				name: "route53 get-dnssec on a zone that is not the last",
				fail: "route53 get-dnssec|Z0123456789ABCDEFGHIK",
				step: "signed with DNSSEC",
			},
			{
				name: "route53 list-resource-record-sets on a zone that is not the last",
				fail: "route53 list-resource-record-sets|Z0123456789ABCDEFGHIK",
				step: "dns-routing",
				args: []string{"--with-optional"},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAWSScript(t, scriptRunOptions{
					args: slices.Clone(tc.args),
					env:  awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", tc.fail),
				})

				wantExit(t, run, 1)

				if tc.ran != "" && !hasCall(run.calls, tc.ran) {
					t.Errorf("the run made no `aws %s`, the call the row's pipeline head names, want it made and logged: the row reads the fake's call log, and a log it read as nothing would leave its notRun checks passing vacuously (issue #845 item 7)\ncalls = %v", tc.ran, callStrings(run.calls))
				}

				if !strings.Contains(run.stderr, tc.step) {
					t.Errorf("stderr does not name the failed step %q, want a failing call at the head of a pipeline reported like any other failed step (PRD #828 decision 9)\nstderr = %q", tc.step, run.stderr)
				}

				for _, call := range tc.notRun {
					if hasCallArgs(run.calls, call[0], call[1:]...) {
						t.Errorf("the step ran `aws %s` after its earlier command failed, want the step's later commands skipped\ncalls = %v", strings.Join(call, " "), callStrings(run.calls))
					}
				}

				if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
					t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
				}
			})
		}
	})

	t.Run("the sign-in answer is discarded and never printed", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			env:            awsRegionEnv(awsRegion),
			overrideKey:    "sts get-caller-identity",
			overrideStdout: scriptCanarySecret,
		})

		wantExit(t, run, 0)

		if strings.Contains(run.stdout, scriptCanarySecret) || strings.Contains(run.stderr, scriptCanarySecret) {
			t.Errorf("the run printed the sign-in answer, want it discarded: the answer names the caller's account and ARN (PRD #828, Sign-in; CLAUDE.md rule 3)\nstdout = %q\nstderr = %q", run.stdout, run.stderr)
		}
	})

	t.Run("the default region comes from the CLI when AWS_REGION and AWS_DEFAULT_REGION are empty", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{})

		wantExit(t, run, 0)

		if !hasCallInRegion(run.calls, "ec2 describe-volumes", "eu-central-1") {
			t.Errorf("no `aws ec2 describe-volumes` ran with AWS_REGION=eu-central-1, want the region `aws configure get region` answers used (PRD #828 decision 11)\ncalls = %v", callStrings(run.calls))
		}
	})

	t.Run("AWS_DEFAULT_REGION is used when AWS_REGION is empty", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: map[string]string{
			"AWS_DEFAULT_REGION":     "eu-west-1",
			"SHIFT2EU_FAKE_AWS_FAIL": "configure get region",
		}})

		wantExit(t, run, 0)

		if !hasCallInRegion(run.calls, "ec2 describe-volumes", "eu-west-1") {
			t.Errorf("no `aws ec2 describe-volumes` ran with AWS_REGION=eu-west-1, want AWS_DEFAULT_REGION used when AWS_REGION and the CLI's region are empty (PRD #828 decision 11)\ncalls = %v", callStrings(run.calls))
		}

		if hasCallInRegion(run.calls, "ec2 describe-volumes", "eu-central-1") {
			t.Errorf("the run collected in eu-central-1, want AWS_DEFAULT_REGION's eu-west-1 only\ncalls = %v", callStrings(run.calls))
		}
	})

	t.Run("a --out, a TMPDIR or an unknown option that holds a control character is refused and the value is never printed", func(t *testing.T) {
		// say prints the value it was given on stderr, so a line break in one of
		// these values forges a line of the script's own output: --out, the TMPDIR
		// the temporary directory is made under, and an option the script does not
		// know are refused before any CLI call, the refusal names where the value
		// came from and never the value (reviewer 3).
		const forged = "forged line"

		tests := []struct {
			name string
			args []string
			env  map[string]string
			// what names where the value came from, as the refusal does.
			what string
		}{
			{
				name: "the --out option",
				args: []string{"--out", "inv\n" + forged},
				env:  awsRegionEnv(awsRegion),
				what: "--out",
			},
			{
				name: "TMPDIR",
				env:  withEnv(awsRegionEnv(awsRegion), "TMPDIR", "/tmp\n"+forged),
				what: "TMPDIR",
			},
			{
				name: "an unknown option",
				args: []string{"--bogus\n" + forged},
				env:  awsRegionEnv(awsRegion),
				what: "an unknown option",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAWSScript(t, scriptRunOptions{args: tc.args, env: tc.env})

				wantExit(t, run, 2)
				wantNoCalls(t, run)
				wantControlCharacter(t, run, tc.what, forged)
			})
		}
	})

	t.Run("a region value that holds a control character is refused and the value is never printed", func(t *testing.T) {
		// The script prints the region it was given, so a line break or a terminal
		// escape in one of the values it reads forges a line of its own output. A
		// value holding a control character is refused instead, its message names
		// where the value came from and never the value, and the exit status the
		// check already had stays (A4b, round 2; reviewer 3). A C1 control character
		// (U+0080-U+009F) is bytes no character class of the C locale marks, and the
		// harness runs the scripts under that locale (LC_ALL=C, LANG=C): glibc's
		// UTF-8 locales do match those code points with [[:cntrl:]], so the
		// byte-level branch is what refuses them here, and no C1 escape reaches the
		// terminal through a message (reviewer 5, auditor nit).
		const (
			forgedLine = "say: the region is fine"
			// c1Forged is what a value holding U+009B, the C1 CSI, carries after it: a
			// terminal reads that byte as the start of a control sequence, so neither
			// the byte nor the text after it is plain text of the script's own.
			c1Forged = "forged line"
			// c1ForgedName is c1Forged for an answer's region name, with no space in
			// it: the script splits the names it reads on spaces, so a space would cut
			// the text into two words, and the row would pass over an echo of it
			// without noticing.
			c1ForgedName = "forged-name"
		)

		tests := []struct {
			name           string
			args           []string
			env            map[string]string
			overrideKey    string
			overrideStdout string
			wantExit       int
			// ran is the call whose answer holds the control character, which the row
			// holds the run to making: a row that reads no calls would pass the
			// checks above without the value ever reaching the message. An empty ran
			// is a refusal before any CLI call.
			ran  string
			what string
			// forged is the text the value would add to stderr, which the refusal may
			// never hold; empty is forgedLine.
			forged string
		}{
			{
				name:     "the --region option",
				args:     []string{"--region", awsRegion + "\n" + forgedLine},
				env:      awsRegionEnv(awsRegion),
				wantExit: 2,
				what:     "--region",
			},
			{
				name:     "the --region option holding U+009B, the C1 CSI",
				args:     []string{"--region", "\u009b" + c1Forged},
				env:      awsRegionEnv(awsRegion),
				wantExit: 2,
				what:     "--region",
				forged:   c1Forged,
			},
			{
				name:     "AWS_REGION",
				env:      awsRegionEnv(awsRegion + "\n" + forgedLine),
				wantExit: 2,
				what:     "AWS_REGION",
			},
			{
				name:           "the region aws configure get region answers",
				env:            awsRegionEnv(""),
				overrideKey:    "configure get region",
				overrideStdout: awsRegion + "\n" + forgedLine,
				wantExit:       2,
				ran:            "configure get region",
				what:           "aws configure get region",
			},
			{
				name:           "a region aws ec2 describe-regions names",
				args:           []string{"--region", "all"},
				env:            awsRegionEnv(awsRegion),
				overrideKey:    "ec2 describe-regions",
				overrideStdout: `{"Regions":[{"RegionName":"` + awsRegion + `\n` + forgedLine + `"}]}`,
				wantExit:       4,
				ran:            "ec2 describe-regions",
				what:           "aws ec2 describe-regions",
			},
			{
				name:           "a region aws ec2 describe-regions names holding U+009B, the C1 CSI",
				args:           []string{"--region", "all"},
				env:            awsRegionEnv(awsRegion),
				overrideKey:    "ec2 describe-regions",
				overrideStdout: `{"Regions":[{"RegionName":"` + awsRegion + `\u009b` + c1ForgedName + `"}]}`,
				wantExit:       4,
				ran:            "ec2 describe-regions",
				what:           "aws ec2 describe-regions",
				forged:         c1ForgedName,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAWSScript(t, scriptRunOptions{
					args:           tc.args,
					env:            tc.env,
					overrideKey:    tc.overrideKey,
					overrideStdout: tc.overrideStdout,
				})

				wantExit(t, run, tc.wantExit)

				forged := tc.forged
				if forged == "" {
					forged = forgedLine
				}

				wantControlCharacter(t, run, tc.what, forged)

				if tc.ran != "" {
					if !hasCall(run.calls, tc.ran) {
						t.Errorf("the run made no `aws %s`, the call whose answer holds the forged line, want it made and its answer refused\ncalls = %v",
							tc.ran, callStrings(run.calls))
					}

					return
				}

				wantNoCalls(t, run)
			})
		}
	})

	t.Run("a describe-regions name that is no region name is refused and the name is never printed", func(t *testing.T) {
		// The name is the CLI's own answer, so a value that is no region name must
		// not reach a message: the run would print whatever the answer holds, a C1
		// escape or any other text, as a line of the script's own output (reviewer
		// 5). The run stops with the exit status the check already had.
		const name = "EU_WEST"

		run := runAWSScript(t, scriptRunOptions{
			args:           []string{"--region", "all"},
			env:            awsRegionEnv(awsRegion),
			overrideKey:    "ec2 describe-regions",
			overrideStdout: `{"Regions":[{"RegionName":"` + name + `"}]}`,
		})

		wantExit(t, run, 4)

		if !hasCall(run.calls, "ec2 describe-regions") {
			t.Errorf("the run made no `aws ec2 describe-regions`, the call whose answer names %s, want it made and its answer refused\ncalls = %v", name, callStrings(run.calls))
		}

		if !strings.Contains(run.stderr, "no region name") {
			t.Errorf("stderr = %q, want it saying the name aws ec2 describe-regions answered is no region name, so the run says why it stopped (reviewer 5)", run.stderr)
		}

		if strings.Contains(run.stderr, name) {
			t.Errorf("stderr = %q, want no %q, want it saying that a name is no region name and never printing the name: the refusal names where the value came from and never the value (reviewer 5)", run.stderr, name)
		}
	})

	t.Run("a symlinked inventory is refused and its target unchanged", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "target", "inventory.json"), "keep me\n")

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o750); err != nil {
					t.Fatalf("create the planted --out: %v", err)
				}

				plantSymlink(t, filepath.Join(dir, "inventories", "aws.inventory.json"), filepath.Join(dir, "target", "inventory.json"))
			},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		got, err := os.ReadFile(filepath.Join(run.dir, "target", "inventory.json"))
		if err != nil {
			t.Fatalf("read the planted link's target: %v", err)
		}

		if string(got) != "keep me\n" {
			t.Errorf("the planted link's target = %q, want it unchanged: a symlinked inventory is refused before any write (auditor 3a)", got)
		}
	})

	t.Run("a successful run leaves no temporary inventory in --out", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 0)

		entries, err := os.ReadDir(run.outDir())
		if err != nil {
			t.Fatalf("read the run's --out: %v", err)
		}

		var names []string

		for _, entry := range entries {
			names = append(names, entry.Name())
		}

		slices.Sort(names)

		if want := []string{"aws.inventory.json"}; !slices.Equal(names, want) {
			t.Errorf("%s holds %v, want only %v: the inventory is written through a temporary file in --out and renamed into place, so no `.aws.inventory.json.*` or `*.part` file is left behind (auditor 1)", run.outDir(), names, want)
		}

		wantNoStagedInventory(t, run.outDir(), "aws")
	})

	t.Run("an inventory path that is a directory fails the build with exit 5 and keeps the raw output", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories", "aws.inventory.json"), 0o750); err != nil {
					t.Fatalf("plant the inventory path as a directory: %v", err)
				}
			},
		})

		wantExit(t, run, 5)

		if !strings.Contains(strings.ToLower(run.stderr), "inventory") {
			t.Errorf("stderr = %q, want a message about the inventory that could not be written (auditor 7)", run.stderr)
		}

		wantFileNames(t, filepath.Join(run.outDir(), "aws", awsRegion), awsRawFiles)

		wantNoStagedInventory(t, run.outDir(), "aws")
	})

	t.Run("a --keep-raw run keeps its output private to the user", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{args: []string{"--keep-raw"}, env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 0)

		raw := filepath.Join(run.outDir(), "aws")

		err := filepath.WalkDir(raw, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			switch {
			case entry.IsDir():
				wantMode(t, path, 0o700)
			case entry.Type().IsRegular():
				wantMode(t, path, 0o600)
			}

			return nil
		})
		if err != nil {
			t.Fatalf("walk the raw output: %v", err)
		}

		wantMode(t, filepath.Join(run.outDir(), "aws.inventory.json"), 0o600)
	})

	t.Run("ec2 describe-regions naming a path is refused before any collect call", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			args:           []string{"--region", "all"},
			env:            awsRegionEnv(awsRegion),
			overrideKey:    "ec2 describe-regions",
			overrideStdout: `{"Regions":[{"RegionName":"../evil"}]}`,
		})

		wantExit(t, run, 4)
		assertNoCollect(t, run)
	})

	t.Run("a failed ec2 describe-regions exits 4", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			args: []string{"--region", "all"},
			env:  awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "ec2 describe-regions"),
		})

		wantExit(t, run, 4)
		assertNoCollect(t, run)
	})

	t.Run("a pre-existing empty <out>/aws is kept and the message names the region directories removed", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories", "aws"), 0o750); err != nil {
					t.Fatalf("plant the empty <out>/aws: %v", err)
				}
			},
		})

		wantExit(t, run, 0)

		if strings.Contains(run.stderr, "deleted the raw output in inventories/aws") {
			t.Errorf("stderr = %q, want no `deleted the raw output in inventories/aws`: the run did not create that directory and keeps it (N3)", run.stderr)
		}

		if !mentionsDeletionOf(run.stderr, awsRegion) {
			t.Errorf("stderr = %q, want the message to name the region directories the run removed, %s (N3)", run.stderr, awsRegion)
		}

		entries, err := os.ReadDir(filepath.Join(run.outDir(), "aws"))
		if err != nil {
			t.Fatalf("read the kept <out>/aws: %v", err)
		}

		if len(entries) != 0 {
			t.Errorf("<out>/aws holds %d entries after the run, want the directory kept empty: the run removed only the region directories it created", len(entries))
		}
	})

	t.Run("a mktemp that fails exits 5, says where the raw output is and keeps it", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{
			env: withEnv(awsRegionEnv(awsRegion), "TMPDIR", "not-a-directory"),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "not-a-directory"), "a regular file\n")
			},
		})

		wantExit(t, run, 5)

		if !strings.Contains(run.stderr, filepath.Join("inventories", "aws")) {
			t.Errorf("stderr = %q, want it saying where the raw output is kept, %s (N6)", run.stderr, filepath.Join("inventories", "aws"))
		}

		wantFileNames(t, filepath.Join(run.outDir(), "aws", awsRegion), awsRawFiles)
	})

	t.Run("a step that prints to its stdout is not warned and prints nothing to stderr", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{script: awsScriptWithPrintingStep(t), env: awsRegionEnv(awsRegion)})

		wantExit(t, run, 0)

		if !hasCall(run.calls, "ec2 describe-instances") {
			t.Errorf("the printing step made no `aws ec2 describe-instances`, want the step run and its own output collected\ncalls = %v", callStrings(run.calls))
		}

		if strings.Contains(run.stderr, "warned") {
			t.Errorf("stderr names a step as warned, want no warning: a step that succeeds and prints to its stdout has warned of nothing, and run_step captures a step's stderr only (issue #845 item 1)\nstderr = %q", run.stderr)
		}

		if strings.Contains(run.stderr, awsPrintedStepNote) {
			t.Errorf("stderr = %q, want no %q: a step's stdout is not a warning and never the run's stderr (issue #845 item 1)", run.stderr, awsPrintedStepNote)
		}
	})

	t.Run("a step whose guide line warns is named in the end-of-run summary", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "opensearchserverless list-collections")})

		wantExit(t, run, 0)

		const building = "building "

		at := strings.LastIndex(run.stderr, building)
		if at < 0 {
			t.Fatalf("stderr holds no %q line, want the end-of-run summary after it\nstderr = %q", building, run.stderr)
		}

		summary := run.stderr[at:]

		if !strings.Contains(summary, "opensearchserverless-collections.json") {
			t.Errorf("the end-of-run summary does not name the step whose guide line warns, want opensearchserverless-collections.json named (N14)\nsummary = %q", summary)
		}

		if !strings.Contains(strings.ToLower(summary), "warn") {
			t.Errorf("the end-of-run summary names the step but as no warning, want the warning word (N14)\nsummary = %q", summary)
		}
	})

	t.Run("an unhandled failure inside a loop of a step fails the step", func(t *testing.T) {
		// The OpenSearch Serverless pagination loop stands as a statement of its
		// own, so the generator runs it in a subshell of its own, and run_step's
		// ERR trap marks the step there while the loop goes on (ADR 0056). The
		// loop's own unguarded read of the token it collected fails in its first
		// iteration, and the loop ends with the pages it has: the step has to
		// report that failure (issue #848). So that the failure is the only thing
		// it reports, the row overrides the answer of the batch call those pages
		// name alone, which the table records for both pages' five collections in
		// one batch.
		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			toolWrappers: map[string]string{
				"jq": fakeJQFailingOneRead("fake jq: the read of the page next token failed", "-r", ".nextToken // empty"),
			},
			overrideKey:    "opensearchserverless batch-get-collection",
			overrideStdout: "{}",
		})

		wantExit(t, run, 1)

		// The control: the run reached the loop's read, so the failure the row
		// marks is the one it made, not a call the fake never answered.
		if !hasCall(run.calls, "opensearchserverless list-collections") {
			t.Errorf("the run made no `aws opensearchserverless list-collections`, want the pagination loop's own call made before its read failed (issue #848)\ncalls = %v", callStrings(run.calls))
		}

		// The control for the subshell's status: the loop leaves through `break`,
		// which is status 0, so this statement runs whether or not the wrapped loop's
		// own status is ignored — and the row pins what a mark inside a loop does
		// not do, end the step (issue #848). The `:` line before the subshell's ) is
		// what keeps a wrapped loop that ends by its own condition from failing the
		// step under bash 5, and TestWriteStepFunctions' rows pin it byte for byte:
		// no loop of the guide ends that way with a failing last call, so no fake-CLI
		// row can reach it (reviewer 1, round 2).
		if !hasCall(run.calls, "opensearchserverless batch-get-collection") {
			t.Errorf("the step made no `aws opensearchserverless batch-get-collection` after its loop failed, want the mark the loop's failed read made to end no step: the statement after the wrapped loop runs on both bashes (issue #848)\ncalls = %v", callStrings(run.calls))
		}

		summary := summaryAfterBuilding(t, run.stderr)

		if !strings.Contains(summary, "opensearchserverless-collections.json") {
			t.Errorf("the end-of-run summary does not name the step whose loop failed, want opensearchserverless-collections.json listed: an unguarded failure inside a loop that runs in a subshell of its own still fails the step (issue #848)\nsummary = %q", summary)
		}

		if !strings.Contains(strings.ToLower(summary), "failed") {
			t.Errorf("the end-of-run summary names the step but as no failure, want the failure list: an unguarded failure inside the loop marks the step failed (issue #848)\nsummary = %q", summary)
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
			t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
		}
	})

	t.Run("a pre-existing empty <out>/aws that another user could write to is refused before any CLI call", func(t *testing.T) {
		// A directory the test's own user owns is the only shape a row can plant,
		// so the not-owned half of the refusal cannot be reached without root (A1).
		// Each mode is one more way in for another local user: group and other
		// (0777), the group alone (0770) and other alone (0707), and each is
		// refused (A1, round 2).
		planted := filepath.Join("inventories", "aws")

		for _, tc := range []struct {
			name string
			mode fs.FileMode
		}{
			{name: "group and other", mode: 0o777},
			{name: "the group alone", mode: 0o770},
			{name: "other alone", mode: 0o707},
		} {
			t.Run(tc.name, func(t *testing.T) {
				run := runAWSScript(t, scriptRunOptions{
					env: awsRegionEnv(awsRegion),
					plant: func(t *testing.T, dir string) {
						t.Helper()

						openToOtherUsers(t, filepath.Join(dir, planted), tc.mode)
					},
				})

				wantExit(t, run, 2)
				wantNoCalls(t, run)

				wantWritableRefusal(t, run, planted)
			})
		}
	})

	t.Run("a pre-existing empty <out>/aws whose mode string shows an ACL is refused before any CLI call", func(t *testing.T) {
		// macOS keeps an ACL out of the mode bits: the mode of drwx------+ lets the
		// owner alone write by its permission bits, and an entry the ACL adds lets
		// another local user write there all the same, so the marker is refused
		// (L1, round 2).
		planted := filepath.Join("inventories", "aws")

		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, planted), 0o700); err != nil {
					t.Fatalf("plant the pre-existing <out>/aws: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingACL(planted)},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantACLRefusal(t, run, planted)
	})

	t.Run("a pre-existing empty <out>/aws whose mode string shows @ and an ACL entry under ls -lde is refused before any CLI call", func(t *testing.T) {
		// The macOS @ half of the <out>/aws check: @ can mark an ACL, which only
		// ls -lde prints, and a directory whose -lde output holds more than the mode
		// line has one, so it is refused (L1, round 3).
		planted := filepath.Join("inventories", "aws")

		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, planted), 0o700); err != nil {
					t.Fatalf("plant the pre-existing <out>/aws: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingMacACL(planted, true)},
		})

		wantExit(t, run, 2)
		wantNoCalls(t, run)

		wantACLRefusal(t, run, planted)
	})

	t.Run("a pre-existing empty <out>/aws whose mode string shows @ but whose ls -lde output is one line is accepted", func(t *testing.T) {
		// @ alone is an extended attribute on macOS, not an ACL: a <out>/aws whose
		// ls -lde output is the mode line alone is the visitor's alone, so the run
		// writes into it (L1, round 3).
		planted := filepath.Join("inventories", "aws")

		run := runAWSScript(t, scriptRunOptions{
			env: awsRegionEnv(awsRegion),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, planted), 0o700); err != nil {
					t.Fatalf("plant the pre-existing <out>/aws: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingMacACL(planted, false)},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory with a pre-existing <out>/aws whose @ marks an attribute alone (%v), want it accepted: only an ACL after the mode line is refused (L1, round 3)", err)
		}
	})

	t.Run("a link planted at a raw file's path fails that step and leaves its target unchanged", func(t *testing.T) {
		// The steps run with noclobber, so no `>` opens a file that already exists:
		// a link planted at the path of a file a step writes with `>` fails that step
		// instead of writing through the link and over the file it names (A1).
		//
		// AWS collects into a directory per region that the run creates immediately
		// before the region's first step, so no CLI call runs between that directory
		// and the step's own redirect. The row plants the link at the file of the
		// first later step whose own first write is a redirect of its own, step_3's
		// `: > "$f"`, during step_2's call. The canary holds `[]`, a value the
		// program reads as nothing, so the build still succeeds and the run reports
		// the failed step (exit 1).
		const canary = "canary.json"

		run := runAWSScript(t, scriptRunOptions{
			env: withEnv(awsRegionEnv(awsRegion),
				"SHIFT2EU_FAKE_AWS_SYMLINK_KEY", "opensearch list-domain-names",
				"SHIFT2EU_FAKE_AWS_SYMLINK_PATH", filepath.Join("inventories", "aws", awsRegion, "opensearchserverless-collections.json"),
				// Relative to the link's own directory, --out/aws/<region>.
				"SHIFT2EU_FAKE_AWS_SYMLINK_TARGET", "../../../"+canary),
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, canary), "[]\n")
			},
		})

		wantExit(t, run, 1)

		summary := summaryAfterBuilding(t, run.stderr)

		if !strings.Contains(summary, "opensearchserverless-collections.json") {
			t.Errorf("the end-of-run summary does not name opensearchserverless-collections.json as a failed step, want it listed: the link planted at its path made its `>` fail, and a step never writes through a link (A1)\nsummary = %q", summary)
		}

		got, err := os.ReadFile(filepath.Join(run.dir, canary))
		if err != nil {
			t.Fatalf("read the planted canary: %v", err)
		}

		if string(got) != "[]\n" {
			t.Errorf("the planted canary = %q, want it unchanged: a step's `>` follows a link planted at the file it writes, so with noclobber it fails instead of writing through it (A1)", got)
		}
	})

	t.Run("a directory planted at the inventory's path before the rename fails the write and keeps no staged file in it", func(t *testing.T) {
		inventory := filepath.Join("inventories", "aws.inventory.json")

		run := runAWSScript(t, scriptRunOptions{
			env:          awsRegionEnv(awsRegion),
			toolWrappers: map[string]string{"mv": fakeMvPlantingADirectory(inventory)},
		})

		wantFailedInventoryWrite(t, run, "aws", inventory, filepath.Join(run.dir, inventory))
		wantMvRaceProven(t, run)

		// A failed write keeps the raw output, so the visitor can collect again
		// (ADR 0056).
		wantFileNames(t, filepath.Join(run.outDir(), "aws", awsRegion), awsRawFiles)
	})

	t.Run("a link to a directory planted at the inventory's path before the rename fails the write and keeps no staged file in it", func(t *testing.T) {
		inventory := filepath.Join("inventories", "aws.inventory.json")
		planted := filepath.Join("inventories", "planted-directory")

		run := runAWSScript(t, scriptRunOptions{
			env:          awsRegionEnv(awsRegion),
			toolWrappers: map[string]string{"mv": fakeMvPlantingALink(inventory, planted)},
		})

		wantFailedInventoryWrite(t, run, "aws", inventory, filepath.Join(run.dir, planted))
		wantMvRaceProven(t, run)

		wantFileNames(t, filepath.Join(run.outDir(), "aws", awsRegion), awsRawFiles)
	})

	t.Run("mv removed from PATH fails the write, removes the staged file and writes no inventory", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnv(awsRegion), omitTools: []string{"mv"}})

		wantExit(t, run, 5)

		if _, err := os.Stat(filepath.Join(run.outDir(), "aws.inventory.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after a rename that could not run, want no inventory written", filepath.Join(run.outDir(), "aws.inventory.json"))
		}

		if !strings.Contains(run.stderr, filepath.Join("inventories", "aws.inventory.json")) {
			t.Errorf("stderr = %q, want it naming %s, the inventory the rename did not write (issue #845 item 4)", run.stderr, filepath.Join("inventories", "aws.inventory.json"))
		}

		wantNoStagedInventory(t, run.outDir(), "aws")

		wantFileNames(t, filepath.Join(run.outDir(), "aws", awsRegion), awsRawFiles)
	})

	t.Run("SIGINT at the rename removes the staged inventory and the directory the run created, and leaves its sibling", func(t *testing.T) {
		run := startAWSScript(t, scriptRunOptions{env: awsRegionEnv(awsRegion), holdAtRename: true})

		signalAWSScript(t, run)
	})

	t.Run("SIGINT during a collect call removes the directory the run created and leaves its sibling", func(t *testing.T) {
		// The trap reaches the signal with no staged inventory at all, the path the
		// row above never takes: this run holds at its first collect call, with the
		// raw directory made and nothing staged (N-b).
		run := startAWSScript(t, scriptRunOptions{env: awsRegionEnv(awsRegion)})

		signalAWSScript(t, run)
	})
}

// startAWSScript starts a run that holds, so the test can signal the script's
// own pid: at one collect call while the fake blocks, or, with holdAtRename, at
// the moment the inventory is renamed, with the staged file in --out.
func startAWSScript(t *testing.T, options scriptRunOptions) *signalledRun {
	t.Helper()

	dir := t.TempDir()

	options.dir = dir

	if options.holdAtRename {
		options.toolWrappers = withToolWrapper(options.toolWrappers, "mv",
			fakeMvHoldingTheRename(filepath.Join(dir, renameArgsFile), filepath.Join(dir, renameReleaseFile)))
	}

	bin := writeFakeAWS(t, options)

	started := filepath.Join(dir, "fake-started")
	release := filepath.Join(dir, "fake-release")
	hold := []string{
		"SHIFT2EU_FAKE_AWS_HOLD_KEY=ec2 describe-volumes",
		"SHIFT2EU_FAKE_AWS_HOLD_STARTED=" + started,
		"SHIFT2EU_FAKE_AWS_HOLD_RELEASE=" + release,
	}

	if options.holdAtRename {
		started = filepath.Join(dir, renameArgsFile)
		release = filepath.Join(dir, renameReleaseFile)
		hold = nil
	}

	writePlantedFile(t, filepath.Join(dir, "inventories", "keep.txt"), "keep me\n")

	ctx, cancel := context.WithTimeout(t.Context(), scriptRunTimeout)

	cmd := exec.CommandContext(ctx, "bash", awsInventoryScriptAbs(t))
	cmd.Dir = dir
	cmd.Env = append(awsScriptEnv(t, bin, dir, options.env), hold...)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start the AWS inventory script: %v", err)
	}

	run := &signalledRun{
		cmd:      cmd,
		cancel:   cancel,
		dir:      dir,
		raw:      filepath.Join(dir, "inventories", "aws"),
		callsLog: filepath.Join(dir, "aws-calls.log"),
		started:  started,
		release:  release,
		stdout:   &stdout,
		stderr:   &stderr,
	}

	waitForPath(t, started, "the fake's hold marker")

	if options.holdAtRename {
		run.staged = stagedAtTheRename(t, dir, started)
	}

	return run
}

// signalledRun is a run the test interrupted: its process, the markers the fake
// waits on, the raw directory the script creates and the log its fake answers
// into — the two things the clean-up check reads, whichever source's script ran
// — and its streams. staged is the staged inventory the run reached the rename
// with, for a run started at the rename (issue #845 item 7).
type signalledRun struct {
	cmd      *exec.Cmd
	cancel   context.CancelFunc
	dir      string
	raw      string
	callsLog string
	started  string
	release  string
	staged   string
	stdout   *bytes.Buffer
	stderr   *bytes.Buffer
	waitErr  error
	finished bool
}

// signalAWSScript sends SIGINT to the AWS script's own pid and holds its
// clean-up to the PRD, with the AWS fake's calls on the read-only allow list.
func signalAWSScript(t *testing.T, run *signalledRun) {
	t.Helper()

	stopScriptAndHoldCleanUp(t, run, "aws", func(t *testing.T) {
		t.Helper()

		assertCallsAllowed(t, readFakeCalls(t, run.callsLog))
	})
}

// stopScriptAndHoldCleanUp sends SIGINT to the script's own pid, releases the
// fake, waits for the script to exit and holds the clean-up to the PRD: the
// directory the run created is removed and every other file under --out is left
// as it was. verifyCalls holds the calls the fake answered, in the source's own
// terms.
func stopScriptAndHoldCleanUp(t *testing.T, run *signalledRun, source string, verifyCalls func(t *testing.T)) {
	t.Helper()

	defer run.cancel()

	if err := run.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("send SIGINT to the script's pid %d: %v", run.cmd.Process.Pid, err)
	}

	writePlantedFile(t, run.release, "released\n")

	done := make(chan error, 1)

	go func() {
		done <- run.cmd.Wait()
	}()

	select {
	case err := <-done:
		run.waitErr = err
		run.finished = true
	case <-time.After(scriptWaitTimeout):
		t.Fatalf("the script did not exit within %s after SIGINT, want its trap to clean up and stop", scriptWaitTimeout)
	}

	raw := run.raw
	if _, err := os.Stat(raw); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s still exists after SIGINT, want the directory the run created removed by its trap", raw)
	}

	if got := exitStatus(t, run.waitErr); got != 130 {
		t.Errorf("the interrupted script exited %d, want 130: its INT trap turns SIGINT into exit 130 (N13)", got)
	}

	if _, err := os.Stat(filepath.Join(run.dir, "inventories")); err != nil {
		t.Errorf("--out itself is gone after SIGINT (%v), want it to survive: the trap removes only the directory the run created (N13)", err)
	}

	if _, err := os.Stat(filepath.Join(run.dir, "inventories", "keep.txt")); err != nil {
		t.Errorf("the planted sibling under --out is gone (%v), want every other file under --out left as it was", err)
	}

	wantNoStagedInventory(t, filepath.Join(run.dir, "inventories"), source)

	// A run started at the rename has the staged inventory in --out when the signal
	// arrives: the trap removes it on its way out. A run signalled during a collect
	// call has none, and its trap meets an empty $staged (issue #845 item 7).
	if run.staged != "" {
		if _, err := os.Stat(run.staged); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the staged inventory %s the run reached the rename with still exists after SIGINT, want the trap to remove it (issue #845 item 7)", run.staged)
		}
	}

	verifyCalls(t)
	assertNoCanaryInRun(t, run.dir)

	if strings.Contains(run.stdout.String(), scriptCanarySecret) || strings.Contains(run.stderr.String(), scriptCanarySecret) {
		t.Errorf("the interrupted run printed the fake credential, want no run's output to hold it (CLAUDE.md rule 3)")
	}
}

// runAWSScript runs the AWS script with fake CLIs and returns what it did.
func runAWSScript(t *testing.T, options scriptRunOptions) scriptRun {
	t.Helper()

	dir := options.dir
	if dir == "" {
		dir = t.TempDir()
	}

	if options.plant != nil {
		options.plant(t, dir)
	}

	bin := writeFakeAWS(t, options)

	// A symlink planted inside the raw directory of the run, for the clean-up
	// row: the run creates the directory before the call, so the path is known
	// now and the fake plants the link when it answers.
	if options.symlinkKey != "" {
		options.env = withEnv(options.env,
			"SHIFT2EU_FAKE_AWS_SYMLINK_KEY", options.symlinkKey,
			"SHIFT2EU_FAKE_AWS_SYMLINK_PATH", filepath.Join(dir, "inventories", "aws", awsRegion, "planted-link.json"),
			"SHIFT2EU_FAKE_AWS_SYMLINK_TARGET", filepath.Join(dir, options.symlinkTarget))
	}

	// A call whose answer the fake prints instead of its fixture, for the build
	// that cannot run the program: the row that overrides one answer with
	// something that is not JSON.
	if options.overrideKey != "" {
		options.env = withEnv(options.env,
			"SHIFT2EU_FAKE_AWS_OVERRIDE_KEY", options.overrideKey,
			"SHIFT2EU_FAKE_AWS_OVERRIDE_STDOUT", options.overrideStdout)
	}

	ctx, cancel := context.WithTimeout(t.Context(), scriptRunTimeout)
	defer cancel()

	script := awsInventoryScriptAbs(t)
	if options.script != "" {
		script = filepath.Join(dir, "row-script.sh")

		if err := os.WriteFile(script, []byte(options.script), 0o600); err != nil {
			t.Fatalf("write the row's script: %v", err)
		}
	}

	args := append([]string{script}, options.args...)

	cmd := exec.CommandContext(ctx, "bash", args...)
	cmd.Dir = dir
	cmd.Env = awsScriptEnv(t, bin, dir, options.env)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	run := scriptRun{
		scriptRunOutcome: scriptRunOutcome{
			stdout: stdout.String(),
			stderr: stderr.String(),
			exit:   exitStatus(t, err),
			dir:    dir,
		},
		calls: readFakeCalls(t, filepath.Join(dir, "aws-calls.log")),
	}

	assertCallsAllowed(t, run.calls)
	assertNoCanaryInRun(t, run.dir)

	if strings.Contains(run.stdout, scriptCanarySecret) || strings.Contains(run.stderr, scriptCanarySecret) {
		t.Errorf("the run printed the fake credential the fakes' environment holds, want no output to hold it (CLAUDE.md rule 3): the script never prints a credential, a token or the environment")
	}

	return run
}

// writeFakeAWS writes the fake aws into a bin directory of its own and returns
// that directory. The fake's log, response table and fixtures are absolute.
func writeFakeAWS(t *testing.T, options scriptRunOptions) string {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatalf("create the fake's PATH directory: %v", err)
	}

	omitted := map[string]bool{}

	for _, tool := range options.omitTools {
		omitted[tool] = true
	}

	for _, tool := range awsScriptTools {
		if omitted[tool] || (options.noAWS && tool == "aws") {
			continue
		}

		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("%s is not on PATH; the AWS inventory script and its fake need it: %v", tool, err)
		}

		if body, ok := options.toolWrappers[tool]; ok {
			writeToolWrapper(t, filepath.Join(bin, tool), path, body)

			continue
		}

		plantSymlink(t, filepath.Join(bin, tool), path)
	}

	if options.noAWS {
		return bin
	}

	fake := filepath.Join(bin, "aws")
	if err := os.WriteFile(fake, []byte(fakeAWSScript), 0o755); err != nil { //nolint:gosec // a test fake run by the test, not user input
		t.Fatalf("write the fake aws: %v", err)
	}

	return bin
}

// awsScriptEnv returns a run's environment: a PATH of the fake's bin directory,
// a temporary HOME, the fakes' log, table and fixtures, the canary credentials
// and the row's own entries. It inherits nothing, so no real AWS setting of the
// machine reaches a run.
func awsScriptEnv(t *testing.T, bin, dir string, extra map[string]string) []string {
	t.Helper()

	table, err := filepath.Abs(filepath.Join(inventoryScriptsAWSDir, "responses.tsv"))
	if err != nil {
		t.Fatalf("resolve the response table: %v", err)
	}

	fixtures, err := filepath.Abs(inventoryScriptsFixturesDir)
	if err != nil {
		t.Fatalf("resolve the fixtures directory: %v", err)
	}

	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o750); err != nil {
		t.Fatalf("create the run's HOME: %v", err)
	}

	extras := make([]string, 0, len(extra))

	for name, value := range extra {
		extras = append(extras, name+"="+value)
	}

	// A map's order is random; sorting the row's own entries keeps a run's
	// environment the same from one run to the next.
	sort.Strings(extras)

	// The literal comes first, not a variable holding it: the lint rule that
	// every e2e command sets a proven non-nil Env (test/lint,
	// TestE2ETestsSetExecEnv) follows a composite literal into append, not an
	// identifier.
	return append([]string{
		"PATH=" + bin,
		"HOME=" + home,
		"LC_ALL=C",
		"LANG=C",
		"SHIFT2EU_FAKE_AWS_LOG=" + filepath.Join(dir, "aws-calls.log"),
		"SHIFT2EU_FAKE_AWS_TABLE=" + table,
		"SHIFT2EU_FAKE_AWS_FIXTURES=" + fixtures,
		// The fake credentials the fakes' environment holds: no run may print
		// them (CLAUDE.md rule 3). They are the canary the test looks for.
		"AWS_ACCESS_KEY_ID=" + scriptCanarySecret,
		"AWS_SECRET_ACCESS_KEY=" + scriptCanarySecret,
		"AWS_SESSION_TOKEN=" + scriptCanarySecret,
	}, extras...)
}

// withEnv returns env with the entries added, a nil env read as none.
func withEnv(env map[string]string, entries ...string) map[string]string {
	out := make(map[string]string, len(env)+len(entries)/2)
	for name, value := range env {
		out[name] = value
	}

	for i := 0; i+1 < len(entries); i += 2 {
		out[entries[i]] = entries[i+1]
	}

	return out
}

// awsRegionEnv returns the environment the default rows run with: AWS_REGION set
// to region and nothing else.
func awsRegionEnv(region string) map[string]string {
	return map[string]string{"AWS_REGION": region}
}

// awsRegionEnvWith returns awsRegionEnv plus one entry, for the rows that fail,
// hold, override or plant one call.
func awsRegionEnvWith(region, name, value string) map[string]string {
	env := awsRegionEnv(region)
	env[name] = value

	return env
}

// outDir returns the run's default --out directory, ./inventories.
func (r scriptRun) outDir() string {
	return filepath.Join(r.dir, "inventories")
}

// exitStatus returns the exit status a script finished with.
func exitStatus(t *testing.T, err error) int {
	t.Helper()

	if err == nil {
		return 0
	}

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("run the inventory script: %v", err)
	}

	return exitErr.ExitCode()
}

// wantExit holds a run's exit status to want.
func wantExit(t *testing.T, run scriptRunBase, want int) {
	t.Helper()

	out := run.base()

	if out.exit != want {
		t.Errorf("the script exited %d, want %d\nstdout = %q\nstderr = %q", out.exit, want, out.stdout, out.stderr)
	}
}

// wantNoCalls holds a run to making no CLI call: the fake's log does not exist
// or holds none.
func wantNoCalls(t *testing.T, run scriptRun) {
	t.Helper()

	if len(run.calls) > 0 {
		t.Errorf("the run made CLI calls before it stopped, want none\ncalls = %v", callStrings(run.calls))
	}
}

// firstCollectIndex returns the position of the run's first command that names
// neither the sign-in check nor the script's own local reads: the first collect
// call of the guide's block.
func firstCollectIndex(calls []awsCall) int {
	own := []string{"sts get-caller-identity", "configure get region", "ec2 describe-regions"}

	for i, call := range calls {
		first := true

		for _, path := range own {
			if strings.HasPrefix(call.String(), path) {
				first = false
			}
		}

		if first {
			return i
		}
	}

	return -1
}

// hasCallInRegion reports whether the run made a call whose command path is
// path with AWS_REGION set to region.
func hasCallInRegion(calls []awsCall, path, region string) bool {
	for _, call := range calls {
		if call.region == region && strings.HasPrefix(call.String(), path+" ") {
			return true
		}
	}

	return false
}

// readFakeCalls reads the fake's log: one `call` line with AWS_REGION, then one
// `arg` line per argument. A missing log is a run that made no call.
func readFakeCalls(t *testing.T, path string) []awsCall {
	t.Helper()

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		t.Fatalf("read the fakes' call log: %v", err)
	}

	var (
		calls   []awsCall
		current *awsCall
	)

	for _, line := range strings.Split(string(data), "\n") {
		kind, value, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}

		switch kind {
		case "call":
			calls = append(calls, awsCall{region: value})
			current = &calls[len(calls)-1]
		case "arg":
			if current != nil {
				current.args = append(current.args, value)
			}
		}
	}

	return calls
}

// readInventory reads the inventory a run wrote and fails when it wrote none.
func readInventory(t *testing.T, run scriptRun) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(run.outDir(), "aws.inventory.json"))
	if err != nil {
		t.Fatalf("read the run's inventory: %v\nstdout = %q\nstderr = %q", err, run.stdout, run.stderr)
	}

	return data
}

// buildGuideInventory builds the inventory as the guide's Build command does:
// `jq -n -f docs/guide/inventory/aws.jq <out>/aws/*/*.json`, sorted as the
// shell's glob sorts it.
func buildGuideInventory(t *testing.T, jq, outDir string) []byte {
	t.Helper()

	inputs, err := filepath.Glob(filepath.Join(outDir, "*", "*.json"))
	if err != nil {
		t.Fatalf("glob the run's raw output: %v", err)
	}

	if len(inputs) == 0 {
		t.Fatalf("the run kept no raw output under %s, want the guide's Build command to read it", outDir)
	}

	slices.Sort(inputs)

	return runJQ(t, jq, "aws", inputs)
}

// wantNoStagedInventory holds a directory under --out, --out itself included,
// to holding no file a run stages the inventory in: the temporary file mktemp
// makes beside the inventory (`.aws.inventory.json.XXXXXX` for the AWS script,
// `.gcp.inventory.json.XXXXXX` for the GCP one, `.azure.inventory.json.XXXXXX`
// for the Azure one) and any `*.part` name, anywhere
// below it, since a rename onto a path that is a directory moves the staged
// file inside that directory. The run renames the staged file into place, or
// removes it when the write fails, so a staged file is left only by a run that
// does neither (auditor 1).
func wantNoStagedInventory(t *testing.T, dir, source string) {
	t.Helper()

	staged := "." + source + ".inventory.json."

	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			return nil
		}

		name := entry.Name()
		if strings.HasPrefix(name, staged) || strings.HasSuffix(name, ".part") {
			t.Errorf("%s holds the staged inventory %q, want no `%s*` or `*.part` file: the run writes the inventory through a temporary file beside it and renames it into place, and removes the staged file when the write fails (auditor 1)",
				filepath.Dir(path), name, staged)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("walk %s for a staged inventory: %v", dir, err)
	}
}

// wantFileNames holds a directory's regular files to want, sorted: the files
// the guide's commands write, no more and no fewer.
func wantFileNames(t *testing.T, dir string, want []string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}

	var got []string

	for _, entry := range entries {
		got = append(got, entry.Name())
	}

	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("%s holds %v, want the files the guide's commands write, %v", dir, got, want)
	}
}

// awsScriptWithPrintingStep returns the committed script with one line added to
// its first collect step's body: the step prints a note to its own stdout, so the
// row can watch what run_step does with a step that prints. No guide command
// prints to stdout — each writes its output to a raw file — so a line of the
// row's own is the only way the fake-CLI test reaches that branch. Every other
// byte is the committed script's.
func awsScriptWithPrintingStep(t *testing.T) string {
	t.Helper()

	data, err := os.ReadFile(awsInventoryScriptPath)
	if err != nil {
		t.Fatalf("read the AWS inventory script %s: %v: `make inventory-scripts` generates it from docs/guide/inventory.md and docs/guide/inventory/aws.jq",
			awsInventoryScriptPath, err)
	}

	lines := strings.Split(string(data), "\n")

	// The first collect step's function, `step_<n>() {`: not `step_skipped`,
	// the prelude's own function, which runs outside run_step.
	at := slices.IndexFunc(lines, func(line string) bool {
		number, ok := strings.CutSuffix(line, "() {")
		if !ok {
			return false
		}

		digits, ok := strings.CutPrefix(number, "step_")

		return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
	})
	if at < 0 {
		t.Fatalf("%s holds no `step_<n>() {` line, want its first collect step's function: the row adds a step that prints to its stdout", awsInventoryScriptPath)
	}

	return strings.Join(slices.Insert(lines, at+1, `printf '%s\n' "`+awsPrintedStepNote+`"`), "\n")
}

// wantRootRefusal holds a refused run's stderr to the refusal's own message
// saying the root is refused, so the row does not pass only because a mkdir
// under / failed: no --out that resolves to the root directory creates anything
// there (issue #845 item 2).
func wantRootRefusal(t *testing.T, run scriptRunBase, out string) {
	t.Helper()

	said := run.base()
	stderr := strings.ToLower(said.stderr)
	missing := make([]string, 0, 2)

	for _, word := range []string{"root", "refus"} {
		if !strings.Contains(stderr, word) {
			missing = append(missing, word)
		}
	}

	if len(missing) > 0 {
		t.Errorf("stderr = %q, want it saying `--out %s` is refused because it resolves to the root directory: the message names the root and the refusal (it lacks %v), so the row holds even where the runner may write / (issue #845 item 2)",
			said.stderr, out, missing)
	}
}

// wantDirectoryEmpty holds a directory to holding nothing, for "nothing on disk
// changed".
func wantDirectoryEmpty(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}

	var names []string

	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	if len(names) == 0 {
		return
	}

	slices.Sort(names)

	t.Errorf("%s holds %v after a refused run, want nothing on disk changed", dir, names)
}

// plantSymlink makes link a symbolic link to target, failing the test when it
// cannot.
func plantSymlink(t *testing.T, link, target string) {
	t.Helper()

	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("plant the symlink %s -> %s: %v", link, target, err)
	}
}

// withToolWrapper returns wrappers with the tool's script added, a nil map read
// as none.
func withToolWrapper(wrappers map[string]string, tool, body string) map[string]string {
	out := make(map[string]string, len(wrappers)+1)
	for name, script := range wrappers {
		out[name] = script
	}

	out[tool] = body

	return out
}

// writeToolWrapper writes a script in a tool's place on the run's PATH, for the
// rows that need a tool to act as the script runs it: @REAL@ in body is the
// machine's own tool, which the run's PATH holds only through this file.
func writeToolWrapper(t *testing.T, path, real, body string) {
	t.Helper()

	script := "#!/usr/bin/env bash\n" + strings.ReplaceAll(body, "@REAL@", real)

	if err := os.WriteFile(path, []byte(script), 0o755); err != nil { //nolint:gosec // a test fake run by the test, not user input
		t.Fatalf("write the fake %s: %v", filepath.Base(path), err)
	}
}

// fakeLSClaimingACL is the fake ls of the rows where a path's mode string
// carries an ACL: for path it prints the mode a macOS ACL leaves after the
// permission bits, and every other call is the machine's ls (L1, round 2).
func fakeLSClaimingACL(path string) string {
	return `mode='drwx------+ 2 user group 64 Jan  1 00:00 '
for arg in "$@"; do
  if [ "$arg" = '` + path + `' ]; then
    printf '%s%s\n' "$mode" "$arg"
    exit 0
  fi
done
exec @REAL@ "$@"
`
}

// fakeLSStickyOwnedBy is the fake ls of the sticky --out rows: for path it
// prints a sticky 1777 mode string, with owner owner in the third field when
// ls -ldn asks for the numeric owner and a name when plain ls -ld asks; a call
// for any other path is the machine's ls (M1, round 3).
func fakeLSStickyOwnedBy(path, owner string) string {
	return fmt.Sprintf(`path=
numeric=0
for arg in "$@"; do
  case $arg in
    --) ;;
    -*)
      case $arg in *n*) numeric=1 ;; esac
      ;;
    *) path=$arg ;;
  esac
done
if [ "$path" = '%s' ]; then
  if [ "$numeric" = 1 ]; then
    printf 'drwxrwxrwt 2 %s %s 64 Jan  1 00:00 %%s\n' "$path"
  else
    printf 'drwxrwxrwt 2 user group 64 Jan  1 00:00 %%s\n' "$path"
  fi
  exit 0
fi
exec @REAL@ "$@"
`, path, owner, owner)
}

// fakeLSClaimingMacACL is the fake ls of the macOS @ rows: macOS prints @ after
// the mode bits for a directory with extended attributes or an ACL, and prints
// an ACL's entries only with ls -lde, after the mode line. For path it prints
// drwx------@ for ls -ld and ls -ldn and, for ls -lde, that line followed by one
// ACL entry when acl is set; a call for any other path is the machine's ls
// (L1, round 3).
func fakeLSClaimingMacACL(path string, acl bool) string {
	entries := "0"
	if acl {
		entries = "1"
	}

	return fmt.Sprintf(`path=
numeric=0
extended=0
for arg in "$@"; do
  case $arg in
    --) ;;
    -*)
      case $arg in *e*) extended=1 ;; esac
      case $arg in *n*) numeric=1 ;; esac
      ;;
    *) path=$arg ;;
  esac
done
if [ "$path" = '%s' ]; then
  if [ "$numeric" = 1 ]; then
    printf 'drwx------@ 2 %d %d 64 Jan  1 00:00 %%s\n' "$path"
  else
    printf 'drwx------@ 2 user group 64 Jan  1 00:00 %%s\n' "$path"
  fi
  if [ "$extended" = 1 ] && [ '%s' = 1 ]; then
    printf ' 0: group:everyone allow add_file,delete_child\n'
  fi
  exit 0
fi
exec @REAL@ "$@"
`, path, os.Getuid(), os.Getgid(), entries)
}

// fakeLSFailingMode is the fake ls of the row where ls -ldn fails on path: for
// the numeric call on path it exits 1, and every other call is the machine's ls
// (S5).
func fakeLSFailingMode(path string) string {
	return fmt.Sprintf(`path=
numeric=0
for arg in "$@"; do
  case $arg in
    --) ;;
    -*)
      case $arg in *n*) numeric=1 ;; esac
      ;;
    *) path=$arg ;;
  esac
done
if [ "$path" = '%s' ] && [ "$numeric" = 1 ]; then
  exit 1
fi
exec @REAL@ "$@"
`, path)
}

// fakeLSClaimingMacACLFailingExtended is the fake ls of the row where an @ in
// the mode string sends the script to ls -lde and that call fails: for path it
// prints drwx------@ for ls -ldn and exits 1 for ls -lde, and every other call
// is the machine's ls (S5).
func fakeLSClaimingMacACLFailingExtended(path string) string {
	return fmt.Sprintf(`path=
numeric=0
extended=0
for arg in "$@"; do
  case $arg in
    --) ;;
    -*)
      case $arg in *e*) extended=1 ;; esac
      case $arg in *n*) numeric=1 ;; esac
      ;;
    *) path=$arg ;;
  esac
done
if [ "$path" = '%s' ]; then
  if [ "$extended" = 1 ]; then
    exit 1
  fi
  if [ "$numeric" = 1 ]; then
    printf 'drwx------@ 2 %d %d 64 Jan  1 00:00 %%s\n' "$path"
  else
    printf 'drwx------@ 2 user group 64 Jan  1 00:00 %%s\n' "$path"
  fi
  exit 0
fi
exec @REAL@ "$@"
`, path, os.Getuid(), os.Getgid())
}

// fakeMkdirMakingTheOutFirst is the fake mkdir of the row where another local
// user makes --out between the script's check and its mkdir -p: for
// `mkdir -p -- path` it makes path mode 0777 first, the race's result, then runs
// the machine's mkdir, and every other call is the machine's mkdir (L1, round 3).
func fakeMkdirMakingTheOutFirst(path string) string {
	return fmt.Sprintf(`if [ "$*" = '-p -- %s' ]; then
  @REAL@ -m 0777 -- '%s'
fi
exec @REAL@ "$@"
`, path, path)
}

// fakeMkdirPlantingALinkAt is the fake mkdir of the row where another local
// user makes --out a symbolic link between the script's check and its mkdir
// -p: for `mkdir -p -- path` it makes target mode 0700 first, links path to it,
// then runs the machine's mkdir, which follows the link and succeeds, and every
// other call is the machine's mkdir (S1). Both paths are relative to the run's
// working directory.
func fakeMkdirPlantingALinkAt(path, target string) string {
	return fmt.Sprintf(`if [ "$*" = '-p -- %s' ]; then
  @REAL@ -m 0700 -- '%s'
  ln -s -- '%s' '%s'
fi
exec @REAL@ "$@"
`, path, target, target, path)
}

// fakeMvPlantingADirectory is the fake mv of the row where a directory stands at
// the inventory's path in the instant between the script's last check and its
// rename: the machine's mv moves the staged file into it, so the row sees what
// the script makes of an inventory that is no regular file after the rename
// (issue #845 item 3). The path is relative to the run's working directory.
func fakeMvPlantingADirectory(inventory string) string {
	return fakeMvPlanting(fmt.Sprintf("mkdir -p -- '%s'", inventory))
}

// fakeMvPlantingALink is the same with a symbolic link to a directory, which the
// machine's mv follows the same way: the link names its target from the run's
// working directory, so it resolves wherever the run's own --out is (issue #845
// item 3).
func fakeMvPlantingALink(inventory, target string) string {
	return fakeMvPlanting(fmt.Sprintf("mkdir -p -- '%s'\nln -s \"$(pwd)/%s\" '%s'", target, target, inventory))
}

// mvRaceRecordFile names the file the fake mv of a rename-race row writes,
// relative to the run's working directory, as `status<TAB><the real mv's exit
// status>` and `moved<TAB>1|0` (A2).
const mvRaceRecordFile = "fake-mv-record"

// fakeMvPlanting is the fake mv around the plant: it runs the machine's mv and
// writes the two things the row reads back — the status the real mv returned and
// whether the file it moved away sits inside the directory at the inventory's
// path straight after it. Only a rename that succeeded and followed the plant
// leaves it there, so the row proves the race the script's check after the
// rename catches instead of passing on a rename that failed (A2).
func fakeMvPlanting(plant string) string {
	return fmt.Sprintf(`%s
staged=
dest=
for arg in "$@"; do
  staged=$dest
  dest=$arg
done
@REAL@ "$@"
status=$?
moved=0
if [ -e "$dest/${staged##*/}" ]; then
  moved=1
fi
printf 'status\t%%s\nmoved\t%%s\n' "$status" "$moved" > '%s'
exit "$status"
`, plant, mvRaceRecordFile)
}

// wantMvRaceProven holds a rename-race row to the race it plants: the machine's
// mv returned 0, and the file it moved away was inside the directory standing at
// the inventory's path straight after it. A row that skipped this passes just as
// well when the rename itself failed, which is no race at all (A2).
func wantMvRaceProven(t *testing.T, run scriptRunBase) {
	t.Helper()

	out := run.base()

	data, err := os.ReadFile(filepath.Join(out.dir, mvRaceRecordFile))
	if err != nil {
		t.Fatalf("read the fake mv's record (%v), want the machine's mv status and where the staged file landed: the row proves the race the script's check sees (A2)", err)
	}

	fields := map[string]string{}

	for _, line := range strings.Split(string(data), "\n") {
		if kind, value, ok := strings.Cut(line, "\t"); ok {
			fields[kind] = value
		}
	}

	if got := fields["status"]; got != "0" {
		t.Errorf("the machine's mv returned %q, want 0: the row's failed write has to come from the script's own check after a rename that succeeded, not from a mv that failed (A2)", got)
	}

	if got := fields["moved"]; got != "1" {
		t.Errorf("the staged file is not inside the directory planted at the inventory's path after the mv (moved = %q), want it there: the race the script's check after the rename catches never happened (A2)", got)
	}
}

// fakeMvHoldingTheRename is the fake mv of the SIGINT rows: it writes its own
// arguments, so the test learns which staged file the script is about to rename,
// and waits for the test's release without renaming, so the script's EXIT trap
// is the only thing that removes that file (issue #845 item 7).
func fakeMvHoldingTheRename(argsPath, releasePath string) string {
	return fmt.Sprintf(`{
  for arg in "$@"; do
    printf 'arg\t%%s\n' "$arg"
  done
} > '%s'
waited=0
while [ ! -e '%s' ]; do
  sleep 0.05
  waited=$((waited + 1))
  if [ "$waited" -ge 600 ]; then
    exit 1
  fi
done
exit 0
`, argsPath, releasePath)
}

// fakeJQFailingOneRead is the fake jq of the row where one read inside a loop
// fails unguarded: the read whose arguments are exactly wanted fails with note on
// stderr, and every other call is the machine's jq (issue #848). Neither the
// arguments nor the note may hold a single quote, which a script written this
// way cannot carry.
func fakeJQFailingOneRead(note string, wanted ...string) string {
	checks := make([]string, 0, len(wanted))

	for i, arg := range wanted {
		checks = append(checks, fmt.Sprintf("  [ \"$%d\" = '%s' ] || other=1", i+1, arg))
	}

	return fmt.Sprintf(`other=0
[ "$#" = %d ] || other=1
%s
if [ "$other" = 0 ]; then
  printf '%%s\n' '%s' >&2
  exit 2
fi
exec @REAL@ "$@"
`, len(wanted), strings.Join(checks, "\n"), note)
}

// fakeJQFailingTheFilter is the fake jq of the fallback row: the one call
// show_err makes, jq -Rr with a filter that explodes the text into its code
// points, fails, and every other call is the machine's jq. The filter is matched
// by the word explode beside -Rr rather than by its whole text, so a filter that
// grows another code point class still fails here (issue #884).
func fakeJQFailingTheFilter(note string) string {
	return fmt.Sprintf(`raw=0
explode=0
for arg in "$@"; do
  case $arg in
    -Rr) raw=1 ;;
    *explode*) explode=1 ;;
  esac
done
if [ "$raw" = 1 ] && [ "$explode" = 1 ]; then
  printf '%%s\n' '%s' >&2
  exit 2
fi
exec @REAL@ "$@"
`, note)
}

// stagedAtTheRename waits for the fake mv's arguments and holds the staged file
// to being there, so a row's clean-up check has a file it would see if the
// script left it behind: the run rewrites --out/<source>.inventory.json from it
// (issue #845 item 7). The fake records the paths the script gave it, which are
// relative to the run's own working directory, dir.
func stagedAtTheRename(t *testing.T, dir, argsPath string) string {
	t.Helper()

	staged, inventory := waitForFakeMvArgs(t, argsPath)

	if !filepath.IsAbs(staged) {
		staged = filepath.Join(dir, staged)
	}

	info, err := os.Stat(staged)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("the run reached the rename with no staged inventory at %s (%v), want the file it is about to rename into %s there: the row holds the trap's clean-up of that file (issue #845 item 7)", staged, err, inventory)
	}

	return staged
}

// waitForFakeMvArgs waits, bounded, for the fake mv to write its arguments and
// returns the staged file and the inventory path of the rename.
func waitForFakeMvArgs(t *testing.T, path string) (string, string) {
	t.Helper()

	deadline := time.Now().Add(scriptWaitTimeout)

	for {
		if data, err := os.ReadFile(path); err == nil {
			if staged, inventory, ok := mvArgs(string(data)); ok {
				return staged, inventory
			}
		}

		if time.Now().After(deadline) {
			t.Fatalf("waited %s for the fake mv's arguments at %s, want the staged file and the inventory path the run renames: the run never reached the rename", scriptWaitTimeout, path)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

// mvArgs returns the staged file and the inventory path from the fake mv's
// arguments, the last two: the script renames with `mv -f -- <staged>
// <inventory>`. ok is false while the file holds no such pair.
func mvArgs(data string) (staged, inventory string, ok bool) {
	var args []string

	for _, line := range strings.Split(data, "\n") {
		kind, value, found := strings.Cut(line, "\t")
		if found && kind == "arg" {
			args = append(args, value)
		}
	}

	if len(args) < 2 {
		return "", "", false
	}

	return args[len(args)-2], args[len(args)-1], true
}

// wantFailedInventoryWrite holds a run whose inventory could not be written at
// its path to ADR 0056's exit 5: the path named on stderr, the script's own
// message for the after-rename check, nothing staged left anywhere under the
// run's directory, and the planted directory empty, since the run removes the
// staged file the rename moved inside it (issue #845 item 3). The message is
// what tells the race apart from a rename that failed: only a rename that
// succeeded reaches the check after it (A2).
func wantFailedInventoryWrite(t *testing.T, run scriptRunBase, source, inventory, planted string) {
	t.Helper()

	wantExit(t, run, 5)

	out := run.base()

	if !strings.Contains(out.stderr, inventory) {
		t.Errorf("stderr = %q, want it naming %s, the inventory path that holds no regular file after the rename: a failed write says which inventory it did not write (issue #845 item 3)", out.stderr, inventory)
	}

	if !strings.Contains(out.stderr, "no regular file after the rename") {
		t.Errorf("stderr = %q, want the script's own message for the check it makes after the rename, %q: the row holds the race, so a run that failed the rename itself or skipped the check would pass it otherwise (A2)",
			out.stderr, "no regular file after the rename")
	}

	wantNoStagedInventory(t, out.dir, source)

	entries, err := os.ReadDir(planted)
	if err != nil {
		t.Fatalf("read the planted directory %s: %v", planted, err)
	}

	if len(entries) > 0 {
		var names []string

		for _, entry := range entries {
			names = append(names, entry.Name())
		}

		slices.Sort(names)

		t.Errorf("%s holds %v after the run, want it empty: the run removes the staged inventory the rename moved into it (issue #845 item 3)", planted, names)
	}
}

// wantNothingRemovedSaid holds a run that removed no file to saying so: its
// deletion message names nothing rather than an empty list, ends no sentence on a
// dangling ':' or ',', and names the raw directory the run kept (issue #845 item
// 7).
func wantNothingRemovedSaid(t *testing.T, run scriptRunBase, raw string) {
	t.Helper()

	for _, line := range strings.Split(run.base().stderr, "\n") {
		_, said, ok := strings.Cut(line, "deleted ")
		if !ok {
			continue
		}

		text := strings.TrimSpace(said)

		if !strings.HasPrefix(strings.ToLower(text), "nothing") {
			t.Errorf("the run's deletion message says `deleted %s`, want `deleted nothing` and why: the run removed no file, so the message lists none and names nothing it did not remove (issue #845 item 7)", text)
		}

		if strings.HasSuffix(text, ":") || strings.HasSuffix(text, ",") {
			t.Errorf("the run's deletion message ends %q, want the sentence whole: an empty list leaves no dangling ':' or ',' (issue #845 item 7)", text)
		}

		if !strings.Contains(text, raw) {
			t.Errorf("the run's deletion message %q does not name %s, the raw directory it kept (issue #845 item 7)", text, raw)
		}

		return
	}

	t.Errorf("stderr holds no `deleted ` line after a run that removed no file, want it saying so (issue #845 item 7)\nstderr = %q", run.base().stderr)
}

// summaryAfterBuilding returns the part of stderr from the end-of-run summary:
// the lines after the run's last `building <inventory>` line, where a step's own
// lines above cannot satisfy a row that reads the summary.
func summaryAfterBuilding(t *testing.T, stderr string) string {
	t.Helper()

	const building = "building "

	at := strings.LastIndex(stderr, building)
	if at < 0 {
		t.Fatalf("stderr holds no %q line, want the end-of-run summary after it\nstderr = %q", building, stderr)
	}

	return stderr[at:]
}

// writePlantedFile writes a file the row plants, creating its directories.
func writePlantedFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("create the directory of the planted %s: %v", path, err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write the planted %s: %v", path, err)
	}
}

// waitForPath waits, bounded, for a path the fake writes.
func waitForPath(t *testing.T, path, what string) {
	t.Helper()

	deadline := time.Now().Add(scriptWaitTimeout)

	for {
		if _, err := os.Stat(path); err == nil {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("waited %s for %s at %s, want it written: the run never reached the call it holds", scriptWaitTimeout, what, path)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

// firstBytesDifference reports the first line where want and got differ, with
// both quoted.
func firstBytesDifference(want, got []byte) string {
	wantLines := strings.Split(string(want), "\n")
	gotLines := strings.Split(string(got), "\n")

	for i := range max(len(wantLines), len(gotLines)) {
		var wantLine, gotLine string

		if i < len(wantLines) {
			wantLine = wantLines[i]
		}

		if i < len(gotLines) {
			gotLine = gotLines[i]
		}

		if wantLine != gotLine {
			return fmt.Sprintf("first difference at line %d:\n  want: %q\n  got:  %q", i+1, wantLine, gotLine)
		}
	}

	return "the two are equal"
}

// assertNoCollect holds a run to reaching no collect call and to leaving --out
// empty: a region an account answers with is a path component, so a bad one
// must stop the run before anything is collected.
func assertNoCollect(t *testing.T, run scriptRun) {
	t.Helper()

	if hasCall(run.calls, "ec2 describe-instances") {
		t.Errorf("the run collected, want it stopped before any collect call\ncalls = %v", callStrings(run.calls))
	}

	if _, err := os.Stat(filepath.Join(run.outDir(), "aws")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s still exists after the run, want the raw directory the run created removed", filepath.Join(run.outDir(), "aws"))
	}

	entries, err := os.ReadDir(run.outDir())
	if errors.Is(err, os.ErrNotExist) {
		return
	}

	if err != nil {
		t.Fatalf("read the run's --out: %v", err)
	}

	if len(entries) != 0 {
		var names []string

		for _, entry := range entries {
			names = append(names, entry.Name())
		}

		t.Errorf("%s holds %v, want nothing: a refused region creates nothing outside --out", run.outDir(), names)
	}
}

// openToOtherUsers creates dir, empty, with a mode another local user can write
// through, as a directory they pre-created in a shared --out would be left, and
// restores the user's own bits on clean-up so the run's temporary directory can
// be removed (A1). 0o777 is write for group and other, 0o770 for the group alone
// and 0o707 for other alone; 0o777|fs.ModeSticky is a sticky world-writable
// directory such as /tmp, where only a directory's own owner can rename it (A1,
// round 2).
func openToOtherUsers(t *testing.T, dir string, mode fs.FileMode) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("create the planted %s: %v", dir, err)
	}

	if err := os.Chmod(dir, mode); err != nil {
		t.Fatalf("make the planted %s mode %v: %v", dir, mode, err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // restoring the user's own bits, so the run's temporary directory is removable
			t.Errorf("restore the user's own bits on %s: %v", dir, err)
		}
	})
}

// wantWritableRefusal holds a refused run's stderr to the refusal of a
// pre-existing <out>/<source> another local user could write into: it names the
// path and says the directory is group- or other-writable, which is why the run
// will not write there (A1).
func wantWritableRefusal(t *testing.T, run scriptRunBase, path string) {
	t.Helper()

	out := run.base()
	lower := strings.ToLower(out.stderr)

	if !strings.Contains(out.stderr, path) {
		t.Errorf("stderr = %q, want it naming %s, the directory the run refuses to write into (A1)", out.stderr, path)
	}

	for _, word := range []string{"group", "writ"} {
		if !strings.Contains(lower, word) {
			t.Errorf("stderr = %q, want it saying the directory is group- or other-writable, because another local user could plant a file the run writes into (it lacks %q; A1)", out.stderr, word)
		}
	}
}

// wantLinkRefusal holds a refused run's stderr to the refusal of a path that is
// a symbolic link: it names the path and calls it a link, because ls -ldn's
// mode string leads with l and `[ -O ]` follows the link, so a check that read
// only those two would take a link for the directory it points at (S1).
func wantLinkRefusal(t *testing.T, run scriptRunBase, path string) {
	t.Helper()

	out := run.base()

	if !strings.Contains(out.stderr, path) {
		t.Errorf("stderr = %q, want it naming %s, the path the run refuses because it is a symbolic link (S1)", out.stderr, path)
	}

	if !strings.Contains(strings.ToLower(out.stderr), "link") {
		t.Errorf("stderr = %q, want it saying %s is a symbolic link: another local user could swap it in after the check and mkdir -p would follow it, so the mode the re-check reads is the link's own (S1)", out.stderr, path)
	}
}

// wantUnreadableRefusal holds a refused run's stderr to the refusal of a path
// whose listing the script could not read: it names the path, what it could not
// read and the ls call that failed, because without that listing it cannot tell
// whether another local user could write there (S5).
func wantUnreadableRefusal(t *testing.T, run scriptRunBase, what, tool, path string) {
	t.Helper()

	out := run.base()

	for _, want := range []string{"cannot read the " + what + " of", path, "with " + tool} {
		if !strings.Contains(out.stderr, want) {
			t.Errorf("stderr = %q, want it holding %q: a listing that failed leaves the %s of %s unread, so the run refuses the path instead of going on (S5)", out.stderr, want, what, path)
		}
	}
}

// controlCharacterStderrMessage is the stderr a row's cloud CLI answers a
// failing call with (issue #884): a CSI colour sequence, an OSC title sequence,
// a carriage return, a lone C1 byte (0x9b, the 8-bit CSI) and a second line
// after a line feed. A cloud's error text — a resource's name, an API's answer —
// can carry every one of those bytes, and the scripts echo it to the terminal.
//
// Its second line holds, beside them, what has to survive the filter — a tab and
// text whose UTF-8 has a continuation byte in 0x80-0x9F ("ā" is c4 81, the em
// dash of "—" e2 80 94) — and what must not: DEL, the two-byte C1 CSI c2 9b, and
// the bidi characters a terminal reads as a display reordering rather than as
// text, one code point of each range the filter covers so a filter narrowed to
// fewer of them fails a row: the marks U+200E and U+061C (the ARABIC LETTER
// MARK), the line separator U+2028, the override U+202E and the embedding
// U+202A, and the isolates U+2067 and U+2069 (issue #884, rounds 2 and 3).
const controlCharacterStderrMessage = "denied: \x1b[31mred\x1b[0m \x1b]0;pwned\x07\r\x9bcode\n" +
	"non-ASCII: ā café —\tafter the tab\x7fDEL \xc2\x9bC1 \xe2\x80\xae\xe2\x81\xa7bidi" +
	"\xe2\x80\x8e\xe2\x80\xa8\xe2\x80\xaa\xe2\x81\xa9\xd8\x9c\n" +
	"second line: still its own\n"

// controlCharacterStderrSecondLine is that message's second line: the line feed
// before it is kept, so it stays a line of its own.
const controlCharacterStderrSecondLine = "second line: still its own"

// controlCharacterStderrVisible are the words of that message that still have to
// reach stderr once its control characters are gone: filtering them leaves the
// CLI's visible text, which the reader still needs. The words inside an escape
// sequence ("pwned" between the ESC that opens the OSC title and its BEL) are
// not named: a script that strips a whole escape sequence rather than its bytes
// loses them too, and losing them leaks no control character. The non-ASCII
// ones are named byte for byte: a filter that works on bytes rather than on
// code points cuts the continuation byte of "ā" and of the em dash and garbles
// them, which is exactly what a message's own words must not suffer (issue
// #884, round 2). The tab between them is named too, with the word after it: a
// filter keeps a tab, the message's own column separator, so no word straddles a
// gap the filter made (issue #884, round 3).
var controlCharacterStderrVisible = []string{"denied:", "red", "non-ASCII: ā café —", "—\tafter the tab", "bidi"}

// controlCharacterStderrText are the message's own phrases that no stderr may
// hold when the run replaces the whole text with a fixed line: distinctive
// enough that no line of the scripts' own output holds one of them (issue #884).
var controlCharacterStderrText = []string{"denied:", "pwned", "non-ASCII", "café —", controlCharacterStderrSecondLine}

// controlCharacterStderrFallback is the line show_err shows in place of a text
// jq could not filter (ci/inventoryscripts/template.go): an error text is never
// shown unfiltered, so a filter that fails loses the text and not the guard.
const controlCharacterStderrFallback = "shift2eu-inventory: a command wrote to stderr, but its text could not be filtered for control characters, so it is not shown"

// controlCharacterStderrFile writes controlCharacterStderrMessage to a file of
// its own and returns its absolute path: each fake prints a call's stderr from a
// file when its row names one, so the row's message holds the bytes themselves
// rather than an escape the fake would have to undo (issue #884).
func controlCharacterStderrFile(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "control-character-stderr")
	if err := os.WriteFile(path, []byte(controlCharacterStderrMessage), 0o600); err != nil {
		t.Fatalf("write the failing call's stderr: %v", err)
	}

	return path
}

// awsBuildControlCharacterAnswer is the answer the fake gives `ec2 describe-volumes`
// in the row whose build fails (issue #887): Volumes is a string where aws.jq
// iterates over an array, and the string holds U+009B, the C1 CSI, which jq
// prints raw in the type error that quotes it. The JSON escape is the answer's
// own, the way a CLI writes it, and the value is short on purpose: jq shortens a
// value an error text quotes, and the byte has to survive that.
const awsBuildControlCharacterAnswer = `{"Volumes":"a\u009bb"}`

// awsBuildErrorText is the part of that type error that survives the filter: a
// build's text is filtered, never dropped (issue #887).
const awsBuildErrorText = "Cannot iterate over string"

// awsRegionsControlCharacterAnswer is the answer the fake gives `ec2
// describe-regions` in the row whose jq read of it fails (issue #887): Regions is
// a string where the program iterates over an array, and the string holds
// U+009B, the C1 CSI, which jq prints raw in the type error that quotes it. The
// JSON escape is the answer's own, the way a CLI writes it, and the value is
// short on purpose: jq shortens a value an error text quotes, and the byte has
// to survive that.
const awsRegionsControlCharacterAnswer = `{"Regions":"a\u009bb"}`

// awsRegionsErrorText is the part of that read's type error that survives the
// filter: its text is filtered, never dropped (issue #887).
const awsRegionsErrorText = "Cannot iterate over string"

// controlFormatRunes are the code points a message may not leave beside the C0,
// DEL and C1 controls: the bidi and line-formatting characters that reorder what
// a terminal shows without showing themselves, so a value can place text of its
// own over the script's line (a Trojan-Source style display reordering): the
// marks U+200E and U+200F, U+2028 and U+2029, the embeddings and overrides U+202A
// to U+202E, the isolates U+2066 to U+2069, and U+061C, the ARABIC LETTER MARK, a
// Bidi_Control of the same kind (issue #884, rounds 2 and 3).
var controlFormatRunes = map[rune]bool{
	'\u061c': true,
	'\u200e': true, '\u200f': true,
	'\u2028': true, '\u2029': true,
	'\u202a': true, '\u202b': true, '\u202c': true, '\u202d': true, '\u202e': true,
	'\u2066': true, '\u2067': true, '\u2068': true, '\u2069': true,
}

// controlRuneAllowed reports whether r may stand in a run's stderr once the
// CLI's echoed message is filtered: a tab and a line feed are the message's own
// column separator and line breaks, and every other C0 control, DEL, a C1
// control (U+0080 to U+009F, of which U+009B is the 8-bit CSI a terminal reads
// as a terminal escape) and a bidi or line-formatting character is not.
//
// The rule is per code point, never per byte: a UTF-8 character whose
// continuation byte lies in 0x80-0x9F ("ā" is c4 81, the em dash of "—" e2 80
// 94) is ordinary text and has to stay, which a byte filter such as
// LC_ALL=C tr -d '\000-\010\013-\037\177-\237' would cut, garbling every such
// word of a message (issue #884, round 2).
func controlRuneAllowed(r rune) bool {
	if r == '\t' || r == '\n' {
		return true
	}

	if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
		return false
	}

	return !controlFormatRunes[r]
}

// controlCharacterOccurrences lists the code points of stderr that no message
// may leave there, each named once with the offset it first stands at: an
// invalid byte (utf8.RuneError of size 1, such as a lone 0x9b no filter
// replaced) is named as the byte it is, any other offender as its code point.
// It is empty for stderr a filter left clean.
func controlCharacterOccurrences(stderr string) []string {
	var found []string

	reported := map[string]bool{}

	for offset := 0; offset < len(stderr); {
		r, size := utf8.DecodeRuneInString(stderr[offset:])

		key := fmt.Sprintf("%U", r)
		name := fmt.Sprintf("%U at offset %d", r, offset)
		allowed := controlRuneAllowed(r)

		if r == utf8.RuneError && size == 1 {
			key = fmt.Sprintf("%#02x", stderr[offset])
			name = fmt.Sprintf("the invalid byte %#02x at offset %d", stderr[offset], offset)
			allowed = false
		}

		offset += size

		if allowed || reported[key] {
			continue
		}

		reported[key] = true
		found = append(found, name)
	}

	return found
}

// wantNoControlRunes holds stderr to no code point a message may leave there:
// an ESC, a BEL, a carriage return, a C1 control, a bidi or line-formatting
// character or a byte that is no part of a UTF-8 sequence moves the reader's
// cursor over the script's own line, forges another or reorders what they read,
// so none may reach stderr (issue #884).
func wantNoControlRunes(t *testing.T, stderr string) {
	t.Helper()

	if found := controlCharacterOccurrences(stderr); len(found) > 0 {
		t.Errorf("stderr holds %s, want every C0 control but a tab or a line feed, DEL, a C1 control (U+0080 to U+009F), a bidi or line-formatting character and an invalid byte filtered or replaced: a CLI's echoed error text can carry a terminal escape, a carriage return or a display reordering that moves the reader's cursor over the script's own line or forges another (issue #884)\nstderr = %q",
			strings.Join(found, ", "), stderr)
	}
}

// wantControlCharactersStripped holds a run's stderr to the message its cloud
// CLI answered a call with, its control characters gone (issue #884): an ESC, a
// BEL, a carriage return, a C1 control or a bidi character moves the reader's
// cursor over the script's own line or forges another, so none may reach
// stderr, while the message's visible text, its non-ASCII words byte for byte
// and its line breaks still do.
func wantControlCharactersStripped(t *testing.T, run scriptRunBase) {
	t.Helper()

	out := run.base()

	wantNoControlRunes(t, out.stderr)

	for _, want := range controlCharacterStderrVisible {
		if !strings.Contains(out.stderr, want) {
			t.Errorf("stderr = %q, want it holding %q: stripping the control characters leaves the CLI's visible message, which still has to reach the reader (issue #884)", out.stderr, want)
		}
	}

	if !strings.Contains(out.stderr, "\n"+controlCharacterStderrSecondLine) {
		t.Errorf("stderr = %q, want %q on a line of its own: the message's second line stays a line of its own, so the line feed before it is kept (issue #884)",
			out.stderr, controlCharacterStderrSecondLine)
	}
}

// wantACLRefusal holds a refused run's stderr to the refusal of a path whose mode
// string carries an ACL: macOS keeps an ACL's entries out of the mode bits, so
// drwx------+ is a directory whose mode lets the owner alone write and whose ACL
// lets another local user add a file there, and the marker is refused instead
// (L1, round 2).
func wantACLRefusal(t *testing.T, run scriptRunBase, path string) {
	t.Helper()

	out := run.base()

	if !strings.Contains(out.stderr, path) {
		t.Errorf("stderr = %q, want it naming %s, the directory whose mode string carries an ACL (L1)", out.stderr, path)
	}

	if !strings.Contains(out.stderr, "ACL") {
		t.Errorf("stderr = %q, want it saying %s has an ACL: a mode of drwx------+ hides an entry that lets another local user write there, so the marker is refused (L1)", out.stderr, path)
	}
}

// wantNotYoursRefusal holds a refused run's stderr to the refusal of a path the
// visitor does not own: it names the path and says it is not theirs, because the
// directory's owner could rename what this run writes in it (M1, round 3).
func wantNotYoursRefusal(t *testing.T, run scriptRunBase, path string) {
	t.Helper()

	out := run.base()

	if !strings.Contains(out.stderr, path) {
		t.Errorf("stderr = %q, want it naming %s, the path the run refuses because it is not the visitor's (M1, round 3)", out.stderr, path)
	}

	if !strings.Contains(out.stderr, "not yours") {
		t.Errorf("stderr = %q, want it saying %s is not yours: a sticky directory its owner can rename the visitor's entries in, and any other directory its owner can write to, so the run refuses it (M1, round 3)", out.stderr, path)
	}
}

// wantControlCharacter holds a refused run's stderr to the refusal of a value
// that holds a control character: say prints the value it was given on stderr, so
// a newline or a terminal escape in it forges a line of the script's own output,
// and the run refuses the value instead of printing it (A4b). what names where
// the value came from and forged is the line the value would add to stderr, which
// the message may never hold.
func wantControlCharacter(t *testing.T, run scriptRunBase, what, forged string) {
	t.Helper()

	out := run.base()

	if !strings.Contains(strings.ToLower(out.stderr), "control character") {
		t.Errorf("stderr = %q, want it saying the value from %s holds a control character: the script prints that value on stderr, so a newline or a terminal escape in it forges a line of the script's own output (A4b)",
			out.stderr, what)
	}

	if strings.Contains(out.stderr, forged) {
		t.Errorf("stderr = %q, want no %q: the refusal names where the value came from and never the value itself, so a line break in it forges no line of the script's own output (A4b)",
			out.stderr, forged)
	}
}

// wantMode holds a path's permission bits to want.
func wantMode(t *testing.T, path string, want fs.FileMode) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}

	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s has mode %04o, want %04o: the script sets umask 077, so the raw output and the inventory are readable by the user alone (auditor 2)", path, got, want)
	}
}

// mentionsDeletionOf reports whether a line of stderr names word and says that
// something was deleted or removed.
func mentionsDeletionOf(stderr, word string) bool {
	for _, line := range strings.Split(stderr, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, strings.ToLower(word)) && (strings.Contains(lower, "delet") || strings.Contains(lower, "remov")) {
			return true
		}
	}

	return false
}

// assertNoCanaryInRun fails the test when any regular file under dir holds the
// fake credential: not only stdout and stderr, but the inventory, any kept raw
// output and the fakes' call log too (auditor 3d, CLAUDE.md rule 3).
func assertNoCanaryInRun(t *testing.T, dir string) {
	t.Helper()

	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !entry.Type().IsRegular() {
			return nil
		}

		data, err := os.ReadFile(path) //nolint:gosec // a test reading back the files its own run wrote under its temporary directory, so no symlink is planted there
		if err != nil {
			return err
		}

		if strings.Contains(string(data), scriptCanarySecret) {
			t.Errorf("%s holds the fake credential, want no file of the run to hold it: the script never writes a credential (CLAUDE.md rule 3)", path)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("scan the run's files for the canary: %v", err)
	}
}

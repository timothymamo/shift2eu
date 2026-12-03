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
// test's environment tells it to fail (SHIFT2EU_FAKE_AWS_FAIL), a call it must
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
)

// awsScriptTools are the programs the script and the fake run: the script's own
// utilities, jq, and the fake's cat, awk, ln and sleep. Each run gets a PATH
// directory of symlinks to exactly these, minus the ones its row leaves out, so
// a row that takes a tool away is not at the mercy of where the machine keeps
// it. mv is a local rename, not a network or privilege tool: the run writes the
// inventory through a temporary file beside it and renames it into place, which
// replaces a symlink planted at the inventory path instead of following it
// (auditor 1).
var awsScriptTools = []string{
	"bash", "cat", "awk", "jq", "ln", "mkdir", "mktemp", "mv", "rm", "sleep", "xargs",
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
	// instead of its fixture.
	overrideKey    string
	overrideStdout string
	// symlinkKey, with symlinkTarget, is the call before which the fake plants a
	// symlink inside this run's raw directory to a file outside --out.
	symlinkKey    string
	symlinkTarget string
	// script, when set, is the script the row runs instead of the committed one:
	// the committed script with one line added, for the row whose step prints to
	// its stdout, which no guide command does (awsScriptWithPrintingStep).
	script string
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

	t.Run("the first command of a multi-command step failing skips the step's later commands", func(t *testing.T) {
		run := runAWSScript(t, scriptRunOptions{env: awsRegionEnvWith(awsRegion, "SHIFT2EU_FAKE_AWS_FAIL", "s3api list-buckets")})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "s3-buckets.json") {
			t.Errorf("stderr does not name the failed step s3-buckets.json, want it named\nstderr = %q", run.stderr)
		}

		if hasCall(run.calls, "s3api get-bucket-versioning") {
			t.Errorf("the step's later command ran after its first command failed, want the step's commands chained with && and skipped after the first failure\ncalls = %v", callStrings(run.calls))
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

	t.Run("a failing pipeline head is reported and the step fails", func(t *testing.T) {
		tests := []struct {
			name   string
			fail   string
			step   string
			args   []string
			notRun [][]string
		}{
			{
				name:   "sns list-topics",
				fail:   "sns list-topics",
				step:   "sns-topics.json",
				notRun: [][]string{{"sns get-topic-attributes"}},
			},
			{
				name:   "sqs list-queues",
				fail:   "sqs list-queues",
				step:   "sqs-queues.json",
				notRun: [][]string{{"sqs get-queue-attributes"}},
			},
			{
				name:   "eks list-clusters",
				fail:   "eks list-clusters",
				step:   "eks.json",
				notRun: [][]string{{"eks describe-cluster"}, {"eks list-nodegroups"}},
			},
			{
				name:   "the first batched ec2 describe-instance-types call",
				fail:   "ec2 describe-instance-types|c7i.metal-24xl,m5.large,m5.metal",
				step:   "instance types",
				notRun: [][]string{{"ec2 describe-instance-types", "r6g.large"}},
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

	t.Run("SIGINT removes the directory the run created and leaves its sibling", func(t *testing.T) {
		run := startAWSScript(t, scriptRunOptions{env: awsRegionEnv(awsRegion)})

		signalAWSScript(t, run)
	})
}

// startAWSScript starts a run that waits at one collect call, so the test can
// signal the script's own pid while the fake blocks.
func startAWSScript(t *testing.T, options scriptRunOptions) *signalledRun {
	t.Helper()

	dir := t.TempDir()
	bin := writeFakeAWS(t, options)

	started := filepath.Join(dir, "fake-started")
	release := filepath.Join(dir, "fake-release")

	writePlantedFile(t, filepath.Join(dir, "inventories", "keep.txt"), "keep me\n")

	ctx, cancel := context.WithTimeout(t.Context(), scriptRunTimeout)

	cmd := exec.CommandContext(ctx, "bash", awsInventoryScriptAbs(t))
	cmd.Dir = dir
	cmd.Env = append(awsScriptEnv(t, bin, dir, options.env),
		"SHIFT2EU_FAKE_AWS_HOLD_KEY=ec2 describe-volumes",
		"SHIFT2EU_FAKE_AWS_HOLD_STARTED="+started,
		"SHIFT2EU_FAKE_AWS_HOLD_RELEASE="+release,
	)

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

	return run
}

// signalledRun is a run the test interrupted: its process, the markers the fake
// waits on, the raw directory the script creates and the log its fake answers
// into — the two things the clean-up check reads, whichever source's script ran
// — and its streams.
type signalledRun struct {
	cmd      *exec.Cmd
	cancel   context.CancelFunc
	dir      string
	raw      string
	callsLog string
	started  string
	release  string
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

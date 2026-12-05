//go:build e2e

package e2e_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/internal/testutil"
)

// This file runs the Azure inventory script, docs/guide/inventory/shift2eu-inventory-azure.sh,
// against a fake az CLI, as inventory_scripts_test.go runs the AWS script and
// inventory_scripts_gcp_test.go the GCP one (PRD #828 decision 8, milestone 2).
// The harness the three share — the run options and outcome, the checked exit
// statuses, the planted files and links, the modes, the clean-up and the canary
// scan — lives in inventory_scripts_test.go; what is Azure's own is here: the
// fake, the response table under testdata/inventory-scripts/azure/, and the
// rows.
//
// The fake keys a call by its command path and the values that pick an answer:
// the Service Bus namespace and topic, the storage account, the region, the DNS
// zone, the Azure Resource Graph page and — where one endpoint answers two
// shapes — the --query, exactly as decision 8 says ("the answer the CLI gives
// after its --query"). az rest names its resource in the URL, so there the last
// two segments of the URL's path pick the fixture. Real bash and real jq run
// the script and build the inventory, and every call is held to
// test/internal/cloudreadonly, the allow list the guide's read-only scan shares.
//
// No run may print the canary credential the test puts in the fake's
// environment, need a real credential, open a connection or depend on the clock
// beyond the bounded waits the shared harness uses.

const (
	// azureInventoryScriptPath is the script under test, relative to this package.
	azureInventoryScriptPath = "../../docs/guide/inventory/shift2eu-inventory-azure.sh"
	// inventoryScriptsAzureDir holds the Azure script's response table and
	// fixtures.
	inventoryScriptsAzureDir = "testdata/inventory-scripts/azure"
	// azureSubscription is the subscription the fixtures belong to: the one the
	// fake's `az account show --query id --output tsv` answers, so a run that
	// reads the CLI's current subscription collects the recorded data. It is the
	// all-zero GUID the guide's own fixtures name (rule 2: an obviously fake
	// subscription).
	azureSubscription = "00000000-0000-0000-0000-000000000000"
	// azureOtherSubscription is the subscription the --subscription rows pass,
	// distinct from the CLI's current one, so a call that named the CLI's
	// subscription instead of the option's stands out.
	azureOtherSubscription = "11111111-1111-1111-1111-111111111111"
	// azureUnsignedZone is the public DNS zone the recorded data gives no DNSSEC
	// configuration: the fake answers it with the CLI's NotFound, which the
	// guide's `|| :` lets pass (PRD #828 decision 9).
	azureUnsignedZone = "blog.example.com"
	// azureForgedSubscriptionLine is the line a control character in the
	// subscription would add to the script's stderr: say prints the subscription,
	// so a line break in it forges a line of the script's own output, and the rows
	// hold the messages to never printing it (A4b).
	azureForgedSubscriptionLine = "say: the subscription is fine"
)

// azureBuildControlCharacterAnswer is the answer the fake gives `az graph query`
// in the row whose build fails (issue #887): an AKS cluster whose pool counts are
// a number and a string holding U+009B, the C1 CSI. azure.jq adds the counts and
// quotes the value in the type error it writes to stderr. The JSON escape is the
// answer's own, the way the CLI writes it, and the value is short on purpose: jq
// shortens a value an error text quotes, and the byte has to survive that.
const azureBuildControlCharacterAnswer = `{"data":[{"id":"/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-shop/providers/Microsoft.ContainerService/managedClusters/aks-example","name":"aks-example","type":"Microsoft.ContainerService/managedClusters","location":"westeurope","properties":{"agentPoolProfiles":[{"count":"a\u009bb","enableAutoScaling":false},{"count":2,"enableAutoScaling":false}]}}]}`

// azureBuildErrorText is the part of that type error that survives the filter: a
// build's text is filtered, never dropped (issue #887).
const azureBuildErrorText = "cannot be added"

// azureScriptTools are the programs the script and the fake run: the script's
// own utilities, jq, and the fake's cat, ln and sleep. Each run gets a PATH
// directory of symlinks to exactly these, minus the ones its row leaves out, so
// a row that takes a tool away is not at the mercy of where the machine keeps
// it. ls is the script's own: it reads the mode of a pre-existing <out>/<source>
// with ls -ldn, and the ACL behind macOS's @ with ls -lde (auditor 1, ADR 0056).
var azureScriptTools = []string{
	"bash", "cat", "awk", "jq", "ln", "ls", "mkdir", "mktemp", "mv", "rm", "sleep", "xargs",
	"basename", "dirname", "env", "grep", "head", "sed", "sort", "tr",
}

// azureRawFiles are the files the guide's Azure collect commands write, sorted:
// what a run that keeps its raw output has to hold.
var azureRawFiles = []string{
	"blob-services.json",
	"dns-dnssec.json",
	"file-shares.json",
	"graph-1.json",
	"graph-2.json",
	"redis-databases.json",
	"servicebus.json",
	"storage-queues.json",
	"vm-sizes.json",
}

// azureFirstCollectCalls are the guide's first collect calls: a run that stops
// on a usage error, a missing tool or a failed sign-in reaches none of them.
var azureFirstCollectCalls = []string{"graph query", "servicebus namespace list", "storage account list"}

// fakeAZScript is the fake `az` the test writes into a run's PATH directory. It
// logs each call's argv, keys it, answers from the response table, and exits
// non-zero on a call the table holds no response for; the environment's hooks
// let a row fail, hold, warn, override or plant a symlink at one call, or take
// the resource-graph extension away, without a second fake, and a failing call
// answers with the exact bytes of the file SHIFT2EU_FAKE_AZ_FAIL_STDERR_FILE
// names when the row needs a message of its own (the one that pins issue #884).
// A response that
// starts with `!` is the CLI's own failure: the fake prints that fixture on
// stderr and exits 1, which is how the table answers a zone Azure has no DNSSEC
// configuration for.
const fakeAZScript = `#!/usr/bin/env bash
set -u

log="${SHIFT2EU_FAKE_AZ_LOG:?}"
table="${SHIFT2EU_FAKE_AZ_TABLE:?}"
fixtures="${SHIFT2EU_FAKE_AZ_FIXTURES:?}"

# log_arg writes one argument as one arg line: a backslash is written twice and
# a newline as \n, so an argument the guide passes over several lines (a
# Resource Graph --query) is one line of the log too, and every line of the log
# is one kind and one value separated by a tab.
log_arg() {
  value=${1//\\/\\\\}
  printf 'arg\t%s\n' "${value//$'\n'/\\n}"
}

{
  printf 'call\t%s\n' ''
  for arg in "$@"; do
    log_arg "$arg"
  done
} >> "$log"

# flag_value prints the value of the flag that is the first argument, in either
# form the CLI takes it: --flag value or --flag=value. It exits 1 when the call
# passes no such flag.
flag_value() {
  wanted=$1
  shift
  previous=
  for word in "$@"; do
    if [ "$previous" = "$wanted" ]; then
      printf '%s' "$word"
      return 0
    fi
    case $word in
      "$wanted"=*)
        printf '%s' "${word#"$wanted"=}"
        return 0
        ;;
    esac
    previous=$word
  done
  return 1
}

# The command path: the words before the first flag, which is how az reads its
# own command.
key=
for arg in "$@"; do
  case $arg in
    -*) break ;;
  esac
  key="${key:+$key }$arg"
done

case $key in
  "graph query")
    # The guide's loop asks for one Resource Graph page after another: the first
    # call carries no skip token and every later one does, so the token picks the
    # page's answer.
    if flag_value --skip-token "$@" > /dev/null; then
      key="$key|page-2"
    else
      key="$key|page-1"
    fi
    ;;
  "rest")
    # az rest names its resource in the URL: the last two segments of the URL's
    # path pick the fixture (amr-shop-session/databases, default/queues).
    url=$(flag_value --url "$@" || :)
    path=${url%%\?*}
    parent=${path%/*}
    key="$key|${parent##*/}/${path##*/}"
    ;;
  *)
    # The selecting flags whose value picks the answer, in the order the guide
    # passes them. --query is one only for the two commands that ask one endpoint
    # for two shapes of answer: the storage account list and the topic list, whose
    # second call asks for the topics' names alone.
    selecting="--namespace-name --topic-name --account-name --location --zone-name"
    case $key in
      "storage account list" | "servicebus topic list")
        selecting="$selecting --query"
        ;;
    esac
    for flag in $selecting; do
      value=$(flag_value "$flag" "$@" || :)
      if [ -n "$value" ]; then
        key="$key|$value"
      fi
    done
    ;;
esac

if [ "${SHIFT2EU_FAKE_AZ_NO_EXTENSION-}" = 1 ] && [ "$key" = "extension show" ]; then
  printf 'ERROR: The extension resource-graph is not installed. Please run the command az extension add --name resource-graph.\n' >&2
  exit 1
fi

if [ -n "${SHIFT2EU_FAKE_AZ_FAIL-}" ] && [ "${key#"$SHIFT2EU_FAKE_AZ_FAIL"}" != "$key" ]; then
  if [ -n "${SHIFT2EU_FAKE_AZ_FAIL_STDERR_FILE-}" ]; then
    cat "$SHIFT2EU_FAKE_AZ_FAIL_STDERR_FILE" >&2
    exit 254
  fi
  printf 'ERROR: (az) the fake call %s failed\n' "$key" >&2
  exit 254
fi

if [ -n "${SHIFT2EU_FAKE_AZ_SYMLINK_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_AZ_SYMLINK_KEY"}" != "$key" ]; then
  ln -s "$SHIFT2EU_FAKE_AZ_SYMLINK_TARGET" "$SHIFT2EU_FAKE_AZ_SYMLINK_PATH"
fi

if [ -n "${SHIFT2EU_FAKE_AZ_HOLD_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_AZ_HOLD_KEY"}" != "$key" ]; then
  : > "$SHIFT2EU_FAKE_AZ_HOLD_STARTED"
  waited=0
  while [ ! -e "$SHIFT2EU_FAKE_AZ_HOLD_RELEASE" ]; do
    sleep 0.1
    waited=$((waited + 1))
    if [ "$waited" -ge 300 ]; then
      printf 'fake az: gave up waiting for %s\n' "$SHIFT2EU_FAKE_AZ_HOLD_RELEASE" >&2
      exit 253
    fi
  done
fi

if [ -n "${SHIFT2EU_FAKE_AZ_WARN_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_AZ_WARN_KEY"}" != "$key" ]; then
  printf 'fake az: the answer for %s comes with a note\n' "$key" >&2
fi

if [ -n "${SHIFT2EU_FAKE_AZ_OVERRIDE_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_AZ_OVERRIDE_KEY"}" != "$key" ]; then
  printf '%s\n' "$SHIFT2EU_FAKE_AZ_OVERRIDE_STDOUT"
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
  printf 'fake az: no recorded response for %s (argv: %s)\n' "$key" "$*" >&2
  exit 252
fi

case $fixture in
  !*)
    cat "${fixtures}/${fixture#!}" >&2
    exit 1
    ;;
esac

cat "$fixtures/$fixture"
`

// azCall is one call the fake az answered: its arguments, the CLI's own name
// left out.
type azCall struct {
	args []string
}

// String returns the call as a reader names it.
func (c azCall) String() string { return strings.Join(c.args, " ") }

// cli is the CLI the fake stands in for.
func (c azCall) cli() string { return "az" }

// arguments are the call's arguments, the CLI's own name left out.
func (c azCall) arguments() []string { return c.args }

// logLine names the call as the fake's log holds it: az reads nothing from the
// environment per call, so the call alone names it.
func (c azCall) logLine() string { return "az " + c.String() }

// azRun is what one Azure run did: its outcome and the calls the fake answered.
type azRun struct {
	scriptRunOutcome

	azCalls []azCall
}

// outDir returns the run's default --out directory, ./inventories.
func (r azRun) outDir() string { return filepath.Join(r.dir, "inventories") }

// requireAzureInventoryScript fails the test when the committed script is
// missing, naming the target that writes it.
func requireAzureInventoryScript(t *testing.T) {
	t.Helper()

	if _, err := os.Stat(azureInventoryScriptPath); err != nil {
		t.Fatalf("read the Azure inventory script %s: %v: `make inventory-scripts` generates it from docs/guide/inventory.md and docs/guide/inventory/azure.jq",
			azureInventoryScriptPath, err)
	}
}

// azureInventoryScriptAbs returns the script's absolute path: a run's working
// directory is a temporary one of its own, so the package-relative constant
// would not resolve there.
func azureInventoryScriptAbs(t *testing.T) string {
	t.Helper()

	path, err := filepath.Abs(azureInventoryScriptPath)
	if err != nil {
		t.Fatalf("resolve the Azure inventory script %s: %v", azureInventoryScriptPath, err)
	}

	return path
}

// TestInventoryScriptAzure runs the Azure script against fake az CLIs: the PRD
// #828 milestone 2 acceptance criteria for Azure, each a row. The rows GCP's
// test has that Azure has no shape for are named where they are left out: Azure
// has no optional command (--with-optional changes nothing, pinned here), no
// multi-command collect step (each of the guide's commands is one pipeline), and
// no empty-default rule for the subscription (the PRD gives one for GCP's
// project only, decision 12).
func TestInventoryScriptAzure(t *testing.T) {
	requireAzureInventoryScript(t)

	jq := jqPath(t)

	t.Run("a default run builds the golden inventory from the CLI's current subscription and removes its raw output", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.azCalls)

		// The rows below read the calls the fake logged, and the allow list above
		// passes over an empty list: the default run makes the guide's every
		// collect call, so a log the parser reads as nothing fails here rather than
		// letting those checks pass vacantly.
		wantCallsRecorded(t, run.azCalls, 15)

		// The CLI's current subscription is read once, as the guide reads it, and
		// printed, and every collect call names it (PRD #828, The scripts).
		wantDefaultSubscriptionIsRead(t, run.azCalls)

		if !strings.Contains(run.stderr, azureSubscription) {
			t.Errorf("stderr = %q, want the subscription the run chose printed, %s", run.stderr, azureSubscription)
		}

		wantEveryCallNamesSubscription(t, run.azCalls, azureSubscription)

		inventory := readAZInventory(t, run)

		testutil.Golden(t, filepath.Join(inventoryScriptsGoldenDir, "azure.inventory.golden"), inventory)

		raw := filepath.Join(run.outDir(), "azure")
		if _, err := os.Stat(raw); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists after a run without --keep-raw, want the raw output removed: the jq program read it, and the guide deletes it", raw)
		}
	})

	t.Run("--keep-raw keeps the files the guide's commands write", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{args: []string{"--keep-raw"}})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.azCalls)

		raw := filepath.Join(run.outDir(), "azure")

		wantFileNames(t, raw, slices.Clone(azureRawFiles))

		// The script's inventory is what the guide's Build command writes from the
		// raw output the same run kept with the committed azure.jq: the script
		// embeds the program, so the two must agree byte for byte.
		built := buildAZGuideInventory(t, jq, raw)

		if got := readAZInventory(t, run); !bytes.Equal(got, built) {
			t.Errorf("the script's inventory is not what `jq -n -f %s %s/*.json` writes from the raw output it kept, want the same bytes\n%s",
				filepath.Join("../../docs/guide/inventory", "azure.jq"), raw, firstBytesDifference(built, got))
		}
	})

	t.Run("--with-optional is accepted and changes nothing: Azure has no optional command", func(t *testing.T) {
		def := runAzureScript(t, scriptRunOptions{})
		optional := runAzureScript(t, scriptRunOptions{args: []string{"--with-optional"}})

		wantExit(t, def, 0)
		wantExit(t, optional, 0)

		// The guide marks no Azure command optional today, so the flag runs no
		// extra call and skips none: both runs answer the same calls, in the same
		// order, and build the same inventory.
		if want, got := callStrings(def.azCalls), callStrings(optional.azCalls); !slices.Equal(want, got) {
			t.Errorf("--with-optional made a different set of calls than a default run, want the same: the guide marks no Azure command optional, so the flag runs and skips nothing\nwant = %v\ngot  = %v", want, got)
		}

		if got := readAZInventory(t, optional); !bytes.Equal(got, readAZInventory(t, def)) {
			t.Errorf("--with-optional built a different inventory than a default run, want the same: Azure has no optional command\n%s", firstBytesDifference(readAZInventory(t, def), got))
		}
	})

	t.Run("--subscription names that subscription on every call and never reads the CLI's current one", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{args: []string{"--subscription", azureOtherSubscription}})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.azCalls)

		wantNoDefaultSubscriptionRead(t, run.azCalls)

		// The sign-in check is still one read, its output discarded (PRD #828,
		// Behaviour 2): with --subscription the account read is that check alone,
		// and it asks for no subscription id.
		if !hasCall(run.azCalls, "account show") {
			t.Errorf("a run with --subscription made no `az account show`, want the sign-in check to run: it is the one read that fails when the CLI is not signed in (PRD #828, Behaviour 2)\ncalls = %v", callStrings(run.azCalls))
		}

		wantEveryCallNamesSubscription(t, run.azCalls, azureOtherSubscription)

		if !strings.Contains(run.stderr, azureOtherSubscription) {
			t.Errorf("stderr = %q, want the subscription the run chose printed, %s", run.stderr, azureOtherSubscription)
		}

		testutil.Golden(t, filepath.Join(inventoryScriptsGoldenDir, "azure.inventory.golden"), readAZInventory(t, run))
	})

	t.Run("the sign-in answer is discarded and never printed", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			args:           []string{"--subscription", azureOtherSubscription},
			overrideKey:    "account show",
			overrideStdout: scriptCanarySecret,
		})

		wantExit(t, run, 0)

		if strings.Contains(run.stdout, scriptCanarySecret) || strings.Contains(run.stderr, scriptCanarySecret) {
			t.Errorf("the run printed the sign-in answer, want it discarded: the account read names the tenant and the user (PRD #828, Sign-in; CLAUDE.md rule 3)\nstdout = %q\nstderr = %q", run.stdout, run.stderr)
		}
	})

	t.Run("a --subscription whose value starts with - is a usage error", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{name: "--subscription --all", args: []string{"--subscription", "--all"}},
			{name: "--subscription -", args: []string{"--subscription", "-"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAzureScript(t, scriptRunOptions{args: tc.args})

				wantExit(t, run, 2)
				wantNoAZCalls(t, run)
			})
		}
	})

	t.Run("a failed collect step is named, the run goes on, builds and exits 1", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_AZ_FAIL": "servicebus namespace list"}})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "servicebus.json") {
			t.Errorf("stderr does not name the failed step servicebus.json, want it named (PRD #828 decision 9)\nstderr = %q", run.stderr)
		}

		if !hasCall(run.azCalls, "vm list-sizes") {
			t.Errorf("a later collect step did not run after the failed one, want the run to go on\ncalls = %v", callStrings(run.azCalls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); err != nil {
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
		run := runAzureScript(t, scriptRunOptions{env: withEnv(
			map[string]string{"SHIFT2EU_FAKE_AZ_FAIL": "servicebus namespace list"},
			"SHIFT2EU_FAKE_AZ_FAIL_STDERR_FILE", controlCharacterStderrFile(t))})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "servicebus.json") {
			t.Errorf("stderr does not name the failed step servicebus.json, want it named as the row above names it (PRD #828 decision 9)\nstderr = %q", run.stderr)
		}

		if !hasCall(run.azCalls, "vm list-sizes") {
			t.Errorf("a later collect step did not run after the failed one, want the run to go on\ncalls = %v", callStrings(run.azCalls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); err != nil {
			t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
		}

		wantControlCharactersStripped(t, run)
	})

	t.Run("a failing call at the head of a pipeline is reported and the step fails", func(t *testing.T) {
		tests := []struct {
			name string
			fail string
			step string
		}{
			{name: "the Service Bus namespace list", fail: "servicebus namespace list", step: "servicebus.json"},
			{name: "the Resource Graph paging loop", fail: "graph query", step: "azure.jq"},
			{name: "the storage account list of the queues", fail: "storage account list", step: "storage-queues.json"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAzureScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_AZ_FAIL": tc.fail}})

				wantExit(t, run, 1)

				if !strings.Contains(run.stderr, tc.step) {
					t.Errorf("stderr does not name the failed step %q, want a failing call at the head of a pipeline reported like any other failed step (PRD #828 decision 9, ADR 0056)\nstderr = %q", tc.step, run.stderr)
				}

				if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); err != nil {
					t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
				}
			})
		}
	})

	t.Run("a failure inside a loop's iteration fails the step and the loop goes on", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_AZ_FAIL": "rest|redis-shop-enterprise/databases"}})

		wantExit(t, run, 1)

		// The guide's databases loop asks for each Azure Managed Redis cluster's
		// databases in turn; the step is named by its comment.
		if !strings.Contains(run.stderr, "Redis Enterprise") {
			t.Errorf("stderr does not name the failed step (the databases of every Redis Enterprise cluster), want a failing call inside a loop's iteration reported like any other failed step (ADR 0056)\nstderr = %q", run.stderr)
		}

		if !hasRestURL(run.azCalls, "/amr-shop-session/databases") {
			t.Errorf("the run made no `az rest` for amr-shop-session's databases after the failed cluster, want the guide's loop to go on to its next iteration\ncalls = %v", callStrings(run.azCalls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); err != nil {
			t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
		}
	})

	t.Run("a DNSSEC NotFound is no failed step: the guide's || : keeps the loop going", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{})

		wantExit(t, run, 0)

		if !hasCallArgs(run.azCalls, "network dns dnssec-config show", "--zone-name="+azureUnsignedZone) {
			t.Errorf("the run made no `az network dns dnssec-config show --zone-name=%s`, want the loop to ask every public zone, the unsigned one included\ncalls = %v", azureUnsignedZone, callStrings(run.azCalls))
		}

		// The unsigned zone's answer is the CLI's NotFound, and `|| :` makes it no
		// failure: the run ends 0 and the inventory is the golden, which carries
		// the signed zone's dnssec capability.
		if got := readAZInventory(t, run); !strings.Contains(string(got), `"dnssec"`) {
			t.Errorf("the inventory holds no dnssec capability, want the signed zone's DNSSEC state read after the unsigned zone's expected NotFound (PRD #828 decision 9)\ninventory = %s", got)
		}
	})

	t.Run("any other DNSSEC failure is hidden by || : too, and the run still ends 0", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_AZ_FAIL": "network dns dnssec-config show|shop.example.com"}})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); err != nil {
			t.Errorf("the run built no inventory (%v), want it built and the exit status to say nothing failed: the guide's `|| :` hides every failure of a DNSSEC call (PRD #828 decision 9)\nstderr = %q", err, run.stderr)
		}
	})

	t.Run("a step whose call warns is named in the end-of-run summary and the run exits 0", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_AZ_WARN_KEY": "storage account blob-service-properties show"}})

		wantExit(t, run, 0)

		// A step that succeeds but writes to stderr is a warning (PRD #828,
		// Behaviour 3): the step is named after the warning, either where the step
		// ended or in the end-of-run summary.
		at := strings.LastIndex(strings.ToLower(run.stderr), "warn")

		if at < 0 || !strings.Contains(run.stderr[at:], "blob-services.json") {
			t.Errorf("stderr names no warned step blob-services.json after a warning, want the step reported as warned with exit 0 (PRD #828, Behaviour 3)\nstderr = %q", run.stderr)
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); err != nil {
			t.Errorf("the run built no inventory (%v), want it built and the exit status to say nothing failed", err)
		}
	})

	t.Run("no jq on PATH exits 3 naming jq and collects nothing", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{omitTools: []string{"jq"}})

		wantExit(t, run, 3)

		if !strings.Contains(run.stderr, "jq") {
			t.Errorf("stderr = %q, want it naming the missing jq and where the guide says to get it", run.stderr)
		}

		// The resource-graph extension check is itself an az call, so a tool check
		// may have run: no collect call may have.
		wantNoAzureCollectCall(t, run)
	})

	t.Run("no az on PATH exits 3 before any CLI call", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{noAZ: true})

		wantExit(t, run, 3)

		if !strings.Contains(run.stderr, "az") {
			t.Errorf("stderr = %q, want it naming the missing az CLI and where the guide says to get it", run.stderr)
		}

		wantNoAZCalls(t, run)
	})

	t.Run("a missing resource-graph extension exits 3 before any collect call", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_AZ_NO_EXTENSION": "1"}})

		wantExit(t, run, 3)

		if !strings.Contains(run.stderr, "resource-graph") {
			t.Errorf("stderr = %q, want it naming the missing resource-graph extension and where the guide says to get it (PRD #828, Behaviour 1)", run.stderr)
		}

		wantNoAzureCollectCall(t, run)
	})

	t.Run("a failed sign-in exits 4 before any collect call", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_AZ_FAIL": "account show"}})

		wantExit(t, run, 4)

		if !strings.Contains(run.stderr, "account show") {
			t.Errorf("stderr = %q, want the sign-in check's own failure named (PRD #828, Sign-in)", run.stderr)
		}

		wantNoAzureCollectCall(t, run)
	})

	t.Run("a failed sign-in without --subscription shows its stderr with the control characters stripped", func(t *testing.T) {
		// Without --subscription the sign-in check runs az account show for the
		// subscription your CLI is set to, outside a step, so its stderr reaches the
		// terminal as the CLI wrote it: an error text can carry a terminal escape, an
		// OSC title sequence, a carriage return or a C1 byte, and the run shows it
		// through show_err instead (issue #887). The outcome is the failed sign-in's,
		// as the row above pins it; what this row adds is what reaches stderr.
		run := runAzureScript(t, scriptRunOptions{env: withEnv(
			map[string]string{"SHIFT2EU_FAKE_AZ_FAIL": "account show"},
			"SHIFT2EU_FAKE_AZ_FAIL_STDERR_FILE", controlCharacterStderrFile(t))})

		wantExit(t, run, 4)

		if !strings.Contains(run.stderr, "account show") {
			t.Errorf("stderr = %q, want the sign-in check's own failure still named (PRD #828, Sign-in)", run.stderr)
		}

		wantControlCharactersStripped(t, run)

		wantNoAzureCollectCall(t, run)
	})

	t.Run("a failed sign-in with --subscription shows its stderr with the control characters stripped", func(t *testing.T) {
		// With --subscription the sign-in check runs az account show with its answer
		// discarded, the other branch of the same call: it runs outside a step too,
		// so its stderr is shown through show_err (issue #887).
		run := runAzureScript(t, scriptRunOptions{
			args: []string{"--subscription", azureOtherSubscription},
			env: withEnv(
				map[string]string{"SHIFT2EU_FAKE_AZ_FAIL": "account show"},
				"SHIFT2EU_FAKE_AZ_FAIL_STDERR_FILE", controlCharacterStderrFile(t)),
		})

		wantExit(t, run, 4)

		if !strings.Contains(run.stderr, "account show") {
			t.Errorf("stderr = %q, want the sign-in check's own failure still named (PRD #828, Sign-in)", run.stderr)
		}

		wantControlCharactersStripped(t, run)

		wantNoAzureCollectCall(t, run)
	})

	t.Run("usage errors exit 2 before any CLI call", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{name: "an unknown option", args: []string{"--bogus"}},
			{name: "a missing --subscription value", args: []string{"--subscription"}},
			{name: "a missing --out value", args: []string{"--out"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAzureScript(t, scriptRunOptions{args: tc.args})

				wantExit(t, run, 2)
				wantNoAZCalls(t, run)
			})
		}
	})

	t.Run("a non-empty <out>/azure is refused before any CLI call", func(t *testing.T) {
		planted := filepath.Join("inventories", "azure")

		run := runAzureScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, planted, "planted.json"), "{}\n")
			},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, planted, "planted.json")); err != nil {
			t.Errorf("the refusal removed the planted file under <out>/azure (%v), want nothing on disk changed: two runs never merge their output", err)
		}
	})

	t.Run("--out '', / and -x, and a --out that resolves to the root, are refused before any CLI call and change nothing", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
			// wantRootMessage marks the --out values that resolve to the root
			// directory without being spelled `/`: the refusal names the root, so the
			// row says why the run stops and holds on a runner that may write /, where
			// the mkdir under it would succeed (issue #845 item 2).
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
				run := runAzureScript(t, scriptRunOptions{args: tc.args})

				wantExit(t, run, 2)
				wantNoAZCalls(t, run)

				wantDirectoryEmpty(t, run.dir)

				if tc.wantRootMessage {
					wantRootRefusal(t, run, tc.args[1])
				}

				if tc.args[1] == "/" {
					if _, err := os.Stat("/azure"); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("/azure exists after a run refused `--out /`, want nothing on disk changed")
					}
				}
			})
		}
	})

	t.Run("a --out that is a symlink is refused and its target unchanged", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			args: []string{"--out", "link"},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "target", "planted.json"), "{}\n")
				plantSymlink(t, filepath.Join(dir, "link"), filepath.Join(dir, "target"))
			},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, "target", "planted.json")); err != nil {
			t.Errorf("the planted target lost its file (%v), want the target unchanged: rm -r never follows a symbolic link", err)
		}
	})

	t.Run("a <out>/azure that is a symlink is refused and its target unchanged", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "planted-azure", "planted.json"), "{}\n")

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o750); err != nil {
					t.Fatalf("create the planted --out: %v", err)
				}

				plantSymlink(t, filepath.Join(dir, "inventories", "azure"), filepath.Join(dir, "planted-azure"))
			},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		if _, err := os.Lstat(filepath.Join(run.dir, "inventories", "azure")); err != nil {
			t.Errorf("the refusal removed the planted <out>/azure symlink (%v), want the link and its target unchanged", err)
		}

		if _, err := os.Stat(filepath.Join(run.dir, "planted-azure", "planted.json")); err != nil {
			t.Errorf("the planted target lost its file (%v), want it unchanged", err)
		}
	})

	t.Run("a --out whose mkdir fails is refused and removes nothing", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			args: []string{"--out", filepath.Join("not-a-directory", "inventories")},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "not-a-directory"), "a regular file\n")
			},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, "not-a-directory")); err != nil {
			t.Errorf("the refusal removed the regular file in --out's place (%v), want nothing removed", err)
		}
	})

	t.Run("a --out under a parent that is a symlink to a directory is accepted", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			args: []string{"--out", filepath.Join("link", "inventories")},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "real"), 0o750); err != nil {
					t.Fatalf("create the planted parent: %v", err)
				}

				plantSymlink(t, filepath.Join(dir, "link"), filepath.Join(dir, "real"))
			},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.dir, "real", "inventories", "azure.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory under the symlinked parent (%v), want it accepted: only `--out` itself and <out>/azure may not be symlinks", err)
		}
	})

	t.Run("clean-up removes a symlink inside the raw output and leaves its target", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			symlinkKey:    "servicebus namespace list",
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

		if _, err := os.Stat(filepath.Join(run.outDir(), "azure")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists after clean-up, want it removed with the link inside it", filepath.Join(run.outDir(), "azure"))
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
				// az writes vm list-sizes' answer into vm-sizes.json as it is, and
				// azure.jq reads that file: an answer that is not JSON fails the build
				// itself (exit 5). An answer the guide's own pipeline filters and loops
				// over first (a namespace list feeding `while read`) never reaches a
				// file the program reads, so it fails the step instead.
				run := runAzureScript(t, scriptRunOptions{
					args:           tc.args,
					overrideKey:    "vm list-sizes",
					overrideStdout: "this is not JSON",
				})

				wantExit(t, run, 5)

				if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("a failed build left %s behind, want no half-written inventory", filepath.Join(run.outDir(), "azure.inventory.json"))
				}

				wantFileNames(t, filepath.Join(run.outDir(), "azure"), slices.Clone(azureRawFiles))

				if !strings.Contains(run.stderr, filepath.Join("inventories", "azure")) {
					t.Errorf("stderr = %q, want it saying where the raw output is kept after a failed build (PRD #828, exit 5)", run.stderr)
				}

				wantNoStagedInventory(t, run.outDir(), "azure")
			})
		}
	})

	t.Run("a failed build's jq error text is shown with its control characters stripped", func(t *testing.T) {
		// The Resource Graph page names an AKS cluster whose pool counts are a number
		// and a string holding U+009B, the C1 CSI: azure.jq adds the two and quotes
		// the value in the type error the build writes to stderr, and jq prints a C1
		// byte raw (a C0 one it escapes), so a build that fails on it writes the byte
		// to the terminal unfiltered (issue #887). The run keeps the failed build's
		// outcome, as the row above pins it; what this row adds is what reaches
		// stderr: the build's own text, its control characters filtered out rather
		// than the text dropped.
		run := runAzureScript(t, scriptRunOptions{
			overrideKey:    "graph query",
			overrideStdout: azureBuildControlCharacterAnswer,
		})

		wantExit(t, run, 5)

		if !strings.Contains(run.stderr, "the build failed") {
			t.Errorf("stderr = %q, want it naming the failed build (PRD #828, exit 5)", run.stderr)
		}

		if !strings.Contains(run.stderr, azureBuildErrorText) {
			t.Errorf("stderr = %q, want the build's own jq error text %q: a build that fails is still shown, and its text filtered rather than dropped (issue #887)",
				run.stderr, azureBuildErrorText)
		}

		wantNoControlRunes(t, run.stderr)
	})

	t.Run("a mktemp that fails exits 5, says where the raw output is and keeps it", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			env: map[string]string{"TMPDIR": "not-a-directory"},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "not-a-directory"), "a regular file\n")
			},
		})

		wantExit(t, run, 5)

		if !strings.Contains(run.stderr, filepath.Join("inventories", "azure")) {
			t.Errorf("stderr = %q, want it saying where the raw output is kept, %s (N6)", run.stderr, filepath.Join("inventories", "azure"))
		}

		wantFileNames(t, filepath.Join(run.outDir(), "azure"), slices.Clone(azureRawFiles))
	})

	t.Run("an inventory path that is a directory fails the build with exit 5 and keeps the raw output", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories", "azure.inventory.json"), 0o750); err != nil {
					t.Fatalf("plant the inventory path as a directory: %v", err)
				}
			},
		})

		wantExit(t, run, 5)

		if !strings.Contains(strings.ToLower(run.stderr), "inventory") {
			t.Errorf("stderr = %q, want a message about the inventory that could not be written (auditor 7)", run.stderr)
		}

		wantFileNames(t, filepath.Join(run.outDir(), "azure"), slices.Clone(azureRawFiles))

		wantNoStagedInventory(t, run.outDir(), "azure")
	})

	t.Run("a directory planted at the inventory's path before the rename fails the write and keeps no staged file in it", func(t *testing.T) {
		inventory := filepath.Join("inventories", "azure.inventory.json")

		run := runAzureScript(t, scriptRunOptions{
			toolWrappers: map[string]string{"mv": fakeMvPlantingADirectory(inventory)},
		})

		wantFailedInventoryWrite(t, run, "azure", inventory, filepath.Join(run.dir, inventory))
		wantMvRaceProven(t, run)

		// A failed write keeps the raw output, so the visitor can collect again
		// (ADR 0056).
		wantFileNames(t, filepath.Join(run.outDir(), "azure"), slices.Clone(azureRawFiles))
	})

	t.Run("a link to a directory planted at the inventory's path before the rename fails the write and keeps no staged file in it", func(t *testing.T) {
		inventory := filepath.Join("inventories", "azure.inventory.json")
		planted := filepath.Join("inventories", "planted-directory")

		run := runAzureScript(t, scriptRunOptions{
			toolWrappers: map[string]string{"mv": fakeMvPlantingALink(inventory, planted)},
		})

		wantFailedInventoryWrite(t, run, "azure", inventory, filepath.Join(run.dir, planted))
		wantMvRaceProven(t, run)

		wantFileNames(t, filepath.Join(run.outDir(), "azure"), slices.Clone(azureRawFiles))
	})

	t.Run("mv removed from PATH fails the write, removes the staged file and writes no inventory", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{omitTools: []string{"mv"}})

		wantExit(t, run, 5)

		if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after a rename that could not run, want no inventory written", filepath.Join(run.outDir(), "azure.inventory.json"))
		}

		if !strings.Contains(run.stderr, filepath.Join("inventories", "azure.inventory.json")) {
			t.Errorf("stderr = %q, want it naming %s, the inventory the rename did not write (issue #845 item 4)", run.stderr, filepath.Join("inventories", "azure.inventory.json"))
		}

		wantNoStagedInventory(t, run.outDir(), "azure")

		wantFileNames(t, filepath.Join(run.outDir(), "azure"), slices.Clone(azureRawFiles))
	})

	t.Run("a symlinked inventory is refused and its target unchanged", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "target", "inventory.json"), "keep me\n")

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o750); err != nil {
					t.Fatalf("create the planted --out: %v", err)
				}

				plantSymlink(t, filepath.Join(dir, "inventories", "azure.inventory.json"), filepath.Join(dir, "target", "inventory.json"))
			},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		got, err := os.ReadFile(filepath.Join(run.dir, "target", "inventory.json"))
		if err != nil {
			t.Fatalf("read the planted link's target: %v", err)
		}

		if string(got) != "keep me\n" {
			t.Errorf("the planted link's target = %q, want it unchanged: a symlinked inventory is refused before any write (auditor 3a)", got)
		}
	})

	t.Run("a successful run leaves no temporary inventory in --out", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{})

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

		if want := []string{"azure.inventory.json"}; !slices.Equal(names, want) {
			t.Errorf("%s holds %v, want only %v: the inventory is written through a temporary file in --out and renamed into place, so no `.azure.inventory.json.*` or `*.part` file is left behind (auditor 1)", run.outDir(), names, want)
		}

		wantNoStagedInventory(t, run.outDir(), "azure")
	})

	t.Run("a --keep-raw run keeps its output private to the user", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{args: []string{"--keep-raw"}})

		wantExit(t, run, 0)

		raw := filepath.Join(run.outDir(), "azure")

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

		wantMode(t, filepath.Join(run.outDir(), "azure.inventory.json"), 0o600)
	})

	t.Run("storage accounts whose id is no resource id are skipped, the step warns and the other accounts are still asked", func(t *testing.T) {
		// The account list's ids go into the resource URL of an az rest call, and some
		// of them are no /subscriptions/... id: the loop skips each with a line on
		// stderr, so the step warns, and it asks for the other accounts all the same
		// (A3). The bad ids are the shapes a cloud value takes that the resource path
		// cannot hold: another service's id, a query or a fragment, a percent-encoded
		// slash (which decoding would turn back into a path separator), a backslash
		// and a terminal escape, which printed raw would forge a line of the script's
		// own output — so the skip line names no value at all, and no control byte
		// reaches stderr (L2, L3 and reviewer 9, round 2).
		const good = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-shop/providers/Microsoft.Storage/storageAccounts/exampleassets"

		tests := []struct {
			name string
			bad  string
		}{
			{name: "another service's id", bad: "@example.com/x"},
			{name: "a query in the id", bad: "/subscriptions/x?y"},
			{name: "a fragment in the id", bad: "/subscriptions/x#y"},
			{name: "a percent-encoded slash in the id", bad: "/subscriptions/x%2Fy"},
			{name: "a backslash in the id", bad: `/subscriptions/x\y`},
			{name: "a terminal escape in the id", bad: "/subscriptions/x\x1by"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runAzureScript(t, scriptRunOptions{
					// The prefix selects the queues step's own account list, not the
					// shares' or the blob services'. The bad id comes first, so the good
					// account's queues are only asked for if the loop goes on after the
					// skip.
					overrideKey:    "storage account list|[?kind=='StorageV2'",
					overrideStdout: tc.bad + "\n" + good,
				})

				wantExit(t, run, 0)

				if !hasRestURL(run.azCalls, "/exampleassets/queueServices/default/queues") {
					t.Errorf("the run made no `az rest` for exampleassets' queues, want the account after the skipped one still asked for (A3)\ncalls = %v", callStrings(run.azCalls))
				}

				for _, call := range run.azCalls {
					if !strings.HasPrefix(call.String(), "rest") {
						continue
					}

					if url, ok := flagValue(call.args, "--url"); ok && strings.Contains(url, tc.bad) {
						t.Errorf("the run made `az rest --url %q`: the id is a cloud value the guide put unchecked into a URL, so the loop skips it instead (A3)", url)
					}
				}

				// The skip line is there and names no value: the value is the cloud's own
				// text, and a line break or an escape in it would forge a line of the
				// script's output (L2).
				if !strings.Contains(run.stderr, "no resource ID") {
					t.Errorf("stderr = %q, want the skip line saying the id is no resource ID (A3)", run.stderr)
				}

				if strings.Contains(run.stderr, tc.bad) {
					t.Errorf("stderr = %q, want no %q: the skip line names no value, so a control character or a query in it forges no line and changes no reader's view of it (L2)", run.stderr, tc.bad)
				}

				wantNoControlRunes(t, run.stderr)

				summary := summaryAfterBuilding(t, run.stderr)

				if !strings.Contains(summary, "storage-queues.json") || !strings.Contains(strings.ToLower(summary), "warn") {
					t.Errorf("the end-of-run summary does not name storage-queues.json as a warned step, want the step that skipped an id listed: the line it wrote on stderr is a warning, not a failure (A3)\nsummary = %q", summary)
				}

				if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); err != nil {
					t.Errorf("the run built no inventory (%v), want it built and the exit status to say the other steps succeeded", err)
				}
			})
		}
	})

	t.Run("a --subscription that holds a control character is a usage error before any CLI call", func(t *testing.T) {
		// say prints the subscription on stderr, so a newline in it forges a line of
		// the script's own output: a value holding a control character is refused
		// (A4b).
		run := runAzureScript(t, scriptRunOptions{args: []string{"--subscription", azureSubscription + "\n" + azureForgedSubscriptionLine}})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		wantControlCharacter(t, run, "--subscription", azureForgedSubscriptionLine)
	})

	t.Run("an az account show answer that holds a control character exits 4 before any collect call", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			overrideKey:    "account show",
			overrideStdout: azureSubscription + "\n" + azureForgedSubscriptionLine,
		})

		wantExit(t, run, 4)
		wantNoAzureCollectCall(t, run)

		wantControlCharacter(t, run, "az account show", azureForgedSubscriptionLine)
	})

	t.Run("a pre-existing empty <out>/azure that another user could write to is refused before any CLI call", func(t *testing.T) {
		// A directory the test's own user owns is the only shape a row can plant,
		// so the not-owned half of the refusal cannot be reached without root (A1).
		// Each mode is one more way in for another local user: group and other
		// (0777), the group alone (0770) and other alone (0707), and each is
		// refused (A1, round 2).
		planted := filepath.Join("inventories", "azure")

		for _, tc := range []struct {
			name string
			mode fs.FileMode
		}{
			{name: "group and other", mode: 0o777},
			{name: "the group alone", mode: 0o770},
			{name: "other alone", mode: 0o707},
		} {
			t.Run(tc.name, func(t *testing.T) {
				run := runAzureScript(t, scriptRunOptions{
					plant: func(t *testing.T, dir string) {
						t.Helper()

						openToOtherUsers(t, filepath.Join(dir, planted), tc.mode)
					},
				})

				wantExit(t, run, 2)
				wantNoAZCalls(t, run)

				wantWritableRefusal(t, run, planted)
			})
		}
	})

	t.Run("a sticky --out owned by another user is refused before any CLI call", func(t *testing.T) {
		// The shared --out check reads the owner ls -ldn reports for a sticky
		// directory, and Azure's script runs it too: another local user who owns the
		// sticky --out could rename the visitor's <out>/azure away mid-run (M1,
		// round 3).
		run := runAzureScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				openToOtherUsers(t, filepath.Join(dir, "inventories"), 0o777|fs.ModeSticky)
			},
			toolWrappers: map[string]string{"ls": fakeLSStickyOwnedBy("inventories", "1234")},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		wantNotYoursRefusal(t, run, "inventories")
	})

	t.Run("a --out swapped for a symlink between the check and mkdir is refused before any CLI call", func(t *testing.T) {
		// The shared --out check re-reads the path after mkdir -p, and Azure's
		// script runs it too: a --out that does not exist yet was never checked,
		// so another local user could make it a symbolic link, to a directory the
		// visitor owns, between the script's `[ -L ]` and its mkdir -p. mkdir -p
		// follows the link and succeeds, and ls -ldn lists a link's own mode
		// string, which begins with l, not the directory's, while `[ -O ]`
		// follows the link too, so the re-check has to refuse the link itself,
		// before any CLI call (S1).
		run := runAzureScript(t, scriptRunOptions{
			toolWrappers: map[string]string{"mkdir": fakeMkdirPlantingALinkAt("inventories", "inventories-target")},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		wantLinkRefusal(t, run, "inventories")
	})

	t.Run("a pre-existing --out whose mode ls -ldn cannot read is refused before any CLI call", func(t *testing.T) {
		// ls -ldn is how the shared --out check reads a path's mode, so a call that
		// fails leaves it no way to tell whether another local user could write
		// there: Azure's script refuses the --out rather than going on (S5).
		run := runAzureScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSFailingMode("inventories")},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		wantUnreadableRefusal(t, run, "mode", "ls -ldn", "inventories")
	})

	t.Run("a pre-existing --out whose ACL ls -lde cannot read is refused before any CLI call", func(t *testing.T) {
		// macOS marks an ACL with @ after the mode bits and keeps its entries out
		// of the mode line, so only ls -lde tells an attribute from an ACL: an
		// -lde that fails leaves Azure's script unable to tell, and it refuses the
		// --out rather than going on (S5).
		run := runAzureScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingMacACLFailingExtended("inventories")},
		})

		wantExit(t, run, 2)
		wantNoAZCalls(t, run)

		wantUnreadableRefusal(t, run, "ACL", "ls -lde", "inventories")
	})

	t.Run("a link planted at a raw file's path fails that step and leaves its target unchanged", func(t *testing.T) {
		// The steps run with noclobber, so no `>` opens a file that already exists:
		// a link planted at the path of a file a step writes with `>` fails that step
		// instead of writing through the link and over the file it names (A1).
		//
		// The resource-graph extension check is an az call before the first step, with
		// <out>/azure already made, so the fake plants the link there, at step_1's
		// first page. The canary holds `{"data": []}`, an empty page the program
		// reads as nothing, so the build still succeeds and the run reports the
		// failed step (exit 1).
		const canary = "canary.json"

		run := runAzureScript(t, scriptRunOptions{
			env: map[string]string{
				"SHIFT2EU_FAKE_AZ_SYMLINK_KEY":  "extension show",
				"SHIFT2EU_FAKE_AZ_SYMLINK_PATH": filepath.Join("inventories", "azure", "graph-1.json"),
				// Relative to the link's own directory, --out/azure.
				"SHIFT2EU_FAKE_AZ_SYMLINK_TARGET": "../../" + canary,
			},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, canary), "{\"data\": []}\n")
			},
		})

		wantExit(t, run, 1)

		summary := summaryAfterBuilding(t, run.stderr)

		if !strings.Contains(summary, "Keep only the properties azure.jq reads") {
			t.Errorf("the end-of-run summary does not name the step that writes the Resource Graph pages as failed, want it listed: the link planted at graph-1.json made the loop's `>` fail, and a step never writes through a link (A1)\nsummary = %q", summary)
		}

		got, err := os.ReadFile(filepath.Join(run.dir, canary))
		if err != nil {
			t.Fatalf("read the planted canary: %v", err)
		}

		if string(got) != "{\"data\": []}\n" {
			t.Errorf("the planted canary = %q, want it unchanged: a step's `>` follows a link planted at the file it writes, so with noclobber it fails instead of writing through it (A1)", got)
		}
	})

	t.Run("a pre-existing empty <out>/azure is accepted", func(t *testing.T) {
		run := runAzureScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories", "azure"), 0o750); err != nil {
					t.Fatalf("plant the empty <out>/azure: %v", err)
				}
			},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.outDir(), "azure.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory into an existing empty <out>/azure (%v), want the refusal to hold only a directory that is not empty", err)
		}

		if info, err := os.Stat(filepath.Join(run.outDir(), "azure")); err != nil || !info.IsDir() {
			t.Errorf("<out>/azure is gone after the run (%v), want the directory the run did not create kept (PRD #828, --out and the clean-up)", err)
		}

		// The run removed no file, so its message says so whole: the earlier
		// directory is kept with what the run wrote into it, and the message names
		// it rather than leaving an empty list or a dangling ':' (issue #845 item 7).
		wantNothingRemovedSaid(t, run, filepath.Join("inventories", "azure"))
	})

	t.Run("SIGINT at the rename removes the staged inventory and the directory the run created, and leaves its sibling", func(t *testing.T) {
		run := startAzureScript(t, scriptRunOptions{holdAtRename: true})

		stopScriptAndHoldCleanUp(t, run, "azure", func(t *testing.T) {
			t.Helper()

			assertCallsAllowed(t, readFakeAZCalls(t, run.callsLog))
		})
	})

	t.Run("SIGINT during a collect call removes the directory the run created and leaves its sibling", func(t *testing.T) {
		// The trap reaches the signal with no staged inventory at all, which the row
		// above never does: this run holds at its first collect call, with the raw
		// directory made and nothing staged (N-b).
		run := startAzureScript(t, scriptRunOptions{})

		stopScriptAndHoldCleanUp(t, run, "azure", func(t *testing.T) {
			t.Helper()

			assertCallsAllowed(t, readFakeAZCalls(t, run.callsLog))
		})
	})
}

// startAzureScript starts a run that holds, so the test can signal the script's
// own pid: at one collect call while the fake blocks, or, with holdAtRename, at
// the moment the inventory is renamed, with the staged file in --out.
func startAzureScript(t *testing.T, options scriptRunOptions) *signalledRun {
	t.Helper()

	dir := t.TempDir()

	options.dir = dir

	if options.holdAtRename {
		options.toolWrappers = withToolWrapper(options.toolWrappers, "mv",
			fakeMvHoldingTheRename(filepath.Join(dir, renameArgsFile), filepath.Join(dir, renameReleaseFile)))
	}

	bin := writeFakeAZ(t, options)

	started := filepath.Join(dir, "fake-started")
	release := filepath.Join(dir, "fake-release")
	hold := []string{
		"SHIFT2EU_FAKE_AZ_HOLD_KEY=graph query|page-1",
		"SHIFT2EU_FAKE_AZ_HOLD_STARTED=" + started,
		"SHIFT2EU_FAKE_AZ_HOLD_RELEASE=" + release,
	}

	if options.holdAtRename {
		started = filepath.Join(dir, renameArgsFile)
		release = filepath.Join(dir, renameReleaseFile)
		hold = nil
	}

	writePlantedFile(t, filepath.Join(dir, "inventories", "keep.txt"), "keep me\n")

	ctx, cancel := context.WithTimeout(t.Context(), scriptRunTimeout)

	cmd := exec.CommandContext(ctx, "bash", azureInventoryScriptAbs(t))
	cmd.Dir = dir
	cmd.Env = append(azureScriptEnv(t, bin, dir, options.env), hold...)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start the Azure inventory script: %v", err)
	}

	run := &signalledRun{
		cmd:      cmd,
		cancel:   cancel,
		dir:      dir,
		raw:      filepath.Join(dir, "inventories", "azure"),
		callsLog: filepath.Join(dir, "az-calls.log"),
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

// runAzureScript runs the Azure script with the fake az and returns what it did.
func runAzureScript(t *testing.T, options scriptRunOptions) azRun {
	t.Helper()

	dir := options.dir
	if dir == "" {
		dir = t.TempDir()
	}

	if options.plant != nil {
		options.plant(t, dir)
	}

	bin := writeFakeAZ(t, options)

	// A symlink planted inside the raw directory of the run, for the clean-up
	// row: the run creates the directory before the call, so the path is known
	// now and the fake plants the link when it answers.
	if options.symlinkKey != "" {
		options.env = withEnv(options.env,
			"SHIFT2EU_FAKE_AZ_SYMLINK_KEY", options.symlinkKey,
			"SHIFT2EU_FAKE_AZ_SYMLINK_PATH", filepath.Join(dir, "inventories", "azure", "planted-link.json"),
			"SHIFT2EU_FAKE_AZ_SYMLINK_TARGET", filepath.Join(dir, options.symlinkTarget))
	}

	// A call whose answer the fake prints instead of its fixture, for the build
	// that cannot run the program: the row that overrides one answer with
	// something that is not JSON, and the row that watches a sign-in answer.
	if options.overrideKey != "" {
		options.env = withEnv(options.env,
			"SHIFT2EU_FAKE_AZ_OVERRIDE_KEY", options.overrideKey,
			"SHIFT2EU_FAKE_AZ_OVERRIDE_STDOUT", options.overrideStdout)
	}

	ctx, cancel := context.WithTimeout(t.Context(), scriptRunTimeout)
	defer cancel()

	args := append([]string{azureInventoryScriptAbs(t)}, options.args...)

	cmd := exec.CommandContext(ctx, "bash", args...)
	cmd.Dir = dir
	cmd.Env = azureScriptEnv(t, bin, dir, options.env)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	run := azRun{
		scriptRunOutcome: scriptRunOutcome{
			stdout: stdout.String(),
			stderr: stderr.String(),
			exit:   exitStatus(t, err),
			dir:    dir,
		},
		azCalls: readFakeAZCalls(t, filepath.Join(dir, "az-calls.log")),
	}

	assertCallsAllowed(t, run.azCalls)
	assertNoCanaryInRun(t, run.dir)

	if strings.Contains(run.stdout, scriptCanarySecret) || strings.Contains(run.stderr, scriptCanarySecret) {
		t.Errorf("the run printed the fake credential the fake's environment holds, want no output to hold it (CLAUDE.md rule 3): the script never prints a credential, a token or the environment")
	}

	return run
}

// writeFakeAZ writes the fake az into a bin directory of its own and returns
// that directory. The fake's log, response table and fixtures are absolute.
func writeFakeAZ(t *testing.T, options scriptRunOptions) string {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatalf("create the fake's PATH directory: %v", err)
	}

	omitted := map[string]bool{}

	for _, tool := range options.omitTools {
		omitted[tool] = true
	}

	for _, tool := range azureScriptTools {
		if omitted[tool] || (options.noAZ && tool == "az") {
			continue
		}

		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("%s is not on PATH; the Azure inventory script and its fake need it: %v", tool, err)
		}

		if body, ok := options.toolWrappers[tool]; ok {
			writeToolWrapper(t, filepath.Join(bin, tool), path, body)

			continue
		}

		plantSymlink(t, filepath.Join(bin, tool), path)
	}

	if options.noAZ {
		return bin
	}

	fake := filepath.Join(bin, "az")
	if err := os.WriteFile(fake, []byte(fakeAZScript), 0o755); err != nil { //nolint:gosec // a test fake run by the test, not user input
		t.Fatalf("write the fake az: %v", err)
	}

	return bin
}

// azureScriptEnv returns a run's environment: a PATH of the fake's bin
// directory, a temporary HOME, the fake's log, table and fixtures, the canary
// credential and the row's own entries. It inherits nothing, so no real Azure
// setting of the machine reaches a run.
func azureScriptEnv(t *testing.T, bin, dir string, extra map[string]string) []string {
	t.Helper()

	table, err := filepath.Abs(filepath.Join(inventoryScriptsAzureDir, "responses.tsv"))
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
		"SHIFT2EU_FAKE_AZ_LOG=" + filepath.Join(dir, "az-calls.log"),
		"SHIFT2EU_FAKE_AZ_TABLE=" + table,
		"SHIFT2EU_FAKE_AZ_FIXTURES=" + fixtures,
		// The fake credential the fake's environment holds: no run may print it
		// (CLAUDE.md rule 3). It is the canary the test looks for.
		"AZURE_CLIENT_SECRET=" + scriptCanarySecret,
	}, extras...)
}

// readFakeAZCalls reads the fake's log: one `call` line, then one `arg` line per
// argument. A missing log is a run that made no call. Every line has to be one of
// those two, tab-separated (parseFakeCallLog), so a call the fake logged another
// way fails here rather than leaving a row to pass over an empty list.
func readFakeAZCalls(t *testing.T, path string) []azCall {
	t.Helper()

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		t.Fatalf("read the fake's call log: %v", err)
	}

	return parseFakeCallLog(t, "az", string(data), func(call *azCall, arg string) {
		call.args = append(call.args, arg)
	})
}

// readAZInventory reads the inventory a run wrote and fails when it wrote none.
func readAZInventory(t *testing.T, run azRun) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(run.outDir(), "azure.inventory.json"))
	if err != nil {
		t.Fatalf("read the run's inventory: %v\nstdout = %q\nstderr = %q", err, run.stdout, run.stderr)
	}

	return data
}

// buildAZGuideInventory builds the inventory as the guide's Build command does:
// `jq -n -f docs/guide/inventory/azure.jq <out>/azure/*.json`, sorted as the
// shell's glob sorts it.
func buildAZGuideInventory(t *testing.T, jq, rawDir string) []byte {
	t.Helper()

	inputs, err := filepath.Glob(filepath.Join(rawDir, "*.json"))
	if err != nil {
		t.Fatalf("glob the run's raw output: %v", err)
	}

	if len(inputs) == 0 {
		t.Fatalf("the run kept no raw output under %s, want the guide's Build command to read it", rawDir)
	}

	slices.Sort(inputs)

	return runJQ(t, jq, "azure", inputs)
}

// wantNoAZCalls holds a run to making no az call at all: the fake's log does not
// exist or holds none.
func wantNoAZCalls(t *testing.T, run azRun) {
	t.Helper()

	if len(run.azCalls) > 0 {
		t.Errorf("the run made CLI calls before it stopped, want none\ncalls = %v", callStrings(run.azCalls))
	}
}

// wantNoAzureCollectCall holds a run to reaching none of the guide's first
// collect calls: a run that stops on a missing tool, a missing extension or a
// failed sign-in collects nothing.
func wantNoAzureCollectCall(t *testing.T, run azRun) {
	t.Helper()

	for _, path := range azureFirstCollectCalls {
		if hasCall(run.azCalls, path) {
			t.Errorf("the run made `az %s`, want it stopped before any collect call\ncalls = %v", path, callStrings(run.azCalls))
		}
	}
}

// flagValue returns the value a call passes to flag, in either form the CLI
// takes it (`--flag value` or `--flag=value`), and whether it passes it at all.
func flagValue(args []string, flag string) (string, bool) {
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1], true
		}

		if value, ok := strings.CutPrefix(arg, flag+"="); ok {
			return value, true
		}
	}

	return "", false
}

// wantDefaultSubscriptionIsRead holds a run to reading the CLI's current
// subscription as the guide reads it today: `az account show --query id`.
func wantDefaultSubscriptionIsRead(t *testing.T, calls []azCall) {
	t.Helper()

	for _, call := range calls {
		if !strings.HasPrefix(call.String(), "account show") {
			continue
		}

		if query, ok := flagValue(call.args, "--query"); ok && query == "id" {
			return
		}
	}

	t.Errorf("the run made no `az account show --query id`, want the CLI's current subscription read for the default, as the guide reads it today (PRD #828, The scripts)\ncalls = %v", callStrings(calls))
}

// wantNoDefaultSubscriptionRead holds a run with --subscription to reading the
// CLI's current subscription nowhere: the account read that signs in must not
// ask for its id (PRD #828 decision 10, the acceptance criterion that none reads
// the CLI's current one).
func wantNoDefaultSubscriptionRead(t *testing.T, calls []azCall) {
	t.Helper()

	for _, call := range calls {
		if !strings.HasPrefix(call.String(), "account show") {
			continue
		}

		if query, ok := flagValue(call.args, "--query"); ok && query == "id" {
			t.Errorf("a run with --subscription made `az account show --query %s`, want none reading the CLI's current subscription: the option is the subscription, and the sign-in check discards its answer (PRD #828 decision 10)\ncalls = %v",
				query, callStrings(calls))

			return
		}
	}
}

// wantEveryCallNamesSubscription holds every call of a run that takes a
// subscription to the one the run chose (PRD #828 decision 10): the flag calls
// pass it as --subscription, the Resource Graph query as --subscriptions, and
// `az rest` names it in the resource ID of its URL. The sign-in check
// (`az account show`), the tool check (`az extension show`) and the local reads
// take no subscription flag and are skipped.
func wantEveryCallNamesSubscription(t *testing.T, calls []azCall, subscription string) {
	t.Helper()

	for _, call := range calls {
		name := call.String()

		switch {
		case strings.HasPrefix(name, "account show"), strings.HasPrefix(name, "extension show"):
			continue
		case strings.HasPrefix(name, "rest"):
			url, ok := flagValue(call.args, "--url")
			if !ok || !strings.Contains(url, "/subscriptions/") {
				t.Errorf("`az %s` names no subscription in its URL, want the resource ID's /subscriptions/<id>/ there: the guide's az rest calls carry the subscription in the URL, and decision 10 keeps it so", name)
			}

			continue
		case strings.HasPrefix(name, "graph query"):
			if got, ok := flagValue(call.args, "--subscriptions"); !ok || got != subscription {
				t.Errorf("`az graph query` passes --subscriptions %q, want %q: the Resource Graph query scopes every page to the subscription the run chose (PRD #828 decision 10)",
					got, subscription)
			}

			continue
		}

		if got, ok := flagValue(call.args, "--subscription"); !ok || got != subscription {
			t.Errorf("`az %s` passes --subscription %q, want %q: every az call that takes a subscription names the one the run chose, so a run never mixes two subscriptions (PRD #828 decision 10)",
				name, got, subscription)
		}
	}
}

// hasRestURL reports whether the run made an `az rest` whose URL holds fragment:
// how a row names one of the guide's az rest calls.
func hasRestURL(calls []azCall, fragment string) bool {
	for _, call := range calls {
		if !strings.HasPrefix(call.String(), "rest") {
			continue
		}

		if url, ok := flagValue(call.args, "--url"); ok && strings.Contains(url, fragment) {
			return true
		}
	}

	return false
}

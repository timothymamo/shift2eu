//go:build e2e

package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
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

	"github.com/timothymamo/shift2eu/internal/testutil"
)

// This file runs the GCP inventory script, docs/guide/inventory/shift2eu-inventory-gcp.sh,
// against a fake gcloud CLI, as inventory_scripts_test.go runs the AWS script
// against a fake aws (PRD #828 decision 8, milestone 2). The harness those two
// share — the run options and outcome, the checked exit statuses, the planted
// files and links, the modes, the clean-up and the canary scan — lives in that
// file; what is GCP's own is here: the fake, the response table under
// testdata/inventory-scripts/gcp/, and the rows.
//
// The fake keys a call by its command path and the selecting flags the guide
// passes (the region, the location, the zone), so one table serves the project's
// every value; the rows read the project from the calls the fake logged, since
// the sign-in check names it as an argument. Real bash and real jq run the
// script and build the inventory, and every call is held to
// test/internal/cloudreadonly, the allow list the guide's read-only scan shares.
//
// No run may print the canary credential the test puts in the fake's
// environment, need a real credential, open a connection or depend on the clock
// beyond the bounded waits the shared harness uses.

const (
	// gcpInventoryScriptPath is the script under test, relative to this package.
	gcpInventoryScriptPath = "../../docs/guide/inventory/shift2eu-inventory-gcp.sh"
	// inventoryScriptsGCPDir holds the GCP script's response table and fixtures.
	inventoryScriptsGCPDir = "testdata/inventory-scripts/gcp"
	// gcpProject is the project the fixtures belong to: the one the fake's
	// `gcloud config get-value project` answers, so a run that reads the CLI's
	// current project collects the recorded data.
	gcpProject = "example-project"
	// gcpOtherProject is the project the --project rows pass, distinct from the
	// CLI's current one, so a call that named the CLI's project instead of the
	// option's stands out.
	gcpOtherProject = "shop-project"
	// gcpSharedAssetListing is the Cloud Asset listing the response table answers
	// the run with, under the fixtures directory: the rows' variants are read from
	// it rather than copied, so a variant differs from it in the dropped assets
	// alone.
	gcpSharedAssetListing = inventoryScriptsFixturesDir + "/inventory-guide/gcp/assets.json"
	// gcpProjectNumber is the number the shared sign-in answer gives for
	// gcpProject: the run reads it to prove a not enabled answer is this
	// project's, and prints it never (issue #871). It is the documented dummy
	// account ID, so no run's output may be read as a real project's.
	gcpProjectNumber = "123456789012"
)

// gcpBuildControlCharacterAnswer is the answer the fake gives `gcloud redis
// clusters list` in the row whose build fails (issue #887): the replica count of
// the cluster the shared asset listing holds is a string holding U+009B, the C1
// CSI, where gcp.jq adds the count to a number, which quotes the value in the
// type error the build writes to stderr. The JSON escape is the answer's own, the
// way the CLI writes it, and the value is short on purpose: jq shortens a value
// an error text quotes, and the byte has to survive that.
const gcpBuildControlCharacterAnswer = `[{"name":"projects/example-project/locations/europe-west1/clusters/sessions","shardCount":3,"replicaCount":"a\u009bb","nodeType":"REDIS_HIGHMEM_MEDIUM"}]`

// gcpBuildErrorText is the part of that type error that survives the filter: a
// build's text is filtered, never dropped (issue #887).
const gcpBuildErrorText = "cannot be added"

// gcpScriptTools are the programs the script and the fake run: the script's own
// utilities, jq, and the fake's cat, ln and sleep. Each run gets a PATH
// directory of symlinks to exactly these, minus the ones its row leaves out, so
// a row that takes a tool away is not at the mercy of where the machine keeps
// it. ls is the script's own: it reads the mode of a pre-existing <out>/<source>
// with ls -ldn, and the ACL behind macOS's @ with ls -lde (auditor 1, ADR 0056).
var gcpScriptTools = []string{
	"bash", "cat", "awk", "jq", "ln", "ls", "mkdir", "mktemp", "mv", "rm", "sleep", "xargs",
	"basename", "dirname", "env", "grep", "head", "sed", "sort", "tr",
}

// gcpRawFiles are the files the guide's GCP collect commands write, sorted: what
// a run that keeps its raw output has to hold.
var gcpRawFiles = []string{
	"artifacts-repositories.json",
	"assets.json",
	"compute-backend-services.json",
	"compute-disks.json",
	"compute-forwarding-rules.json",
	"compute-instance-groups.json",
	"compute-instances.json",
	"compute-machine-types.json",
	"compute-snapshots.json",
	"compute-target-http-proxies.json",
	"compute-target-https-proxies.json",
	"compute-target-pools.json",
	"compute-url-maps.json",
	"container-clusters.json",
	"dns-managed-zones.json",
	"filestore-instances.json",
	"functions.json",
	"managed-kafka-clusters.json",
	"memorystore.json",
	"pubsub-subscriptions.json",
	"sql-instances.json",
	"storage-buckets.json",
}

// gcpOptionalRawFiles are the files the optional collect command adds.
var gcpOptionalRawFiles = []string{"dns-routed-record-sets.json"}

// gcpAssetListingStep is the first collect step's name as run_step prints it.
// The Cloud Asset listing is the script's one bare call, so the rows name it as
// the guide's command comment does.
const gcpAssetListingStep = "Keep only the one label gcp.jq reads, not the values of any other label."

// gcpManagedZonesStep is the Cloud DNS managed-zones step's name as run_step
// prints it: the guide's first comment line for the step, which is self-contained
// so the step's name reads whole, and the rest of the description on the lines
// below it.
const gcpManagedZonesStep = "Cloud DNS managed zones."

// gcpFirstCollectCalls are the guide's first collect calls: a run that stops on
// a usage error, a missing tool or an empty project reaches none of them.
var gcpFirstCollectCalls = []string{"asset search-all-resources", "compute instances list", "compute disks list"}

// fakeGCloudScript is the fake `gcloud` the test writes into a run's PATH
// directory. It logs each call's argv, keys it by its command path and the
// selecting flags, answers from the response table, and exits non-zero on a call
// the table holds no response for; the environment's hooks let a row fail, hold,
// warn, override or plant a symlink at one call without a second fake, and two
// override slots let one row answer two calls itself. A failing
// call answers with the generic line above, or, with
// SHIFT2EU_FAKE_GCLOUD_FAIL_STDERR_FILE, with the exact bytes of that file on
// stderr and the status SHIFT2EU_FAKE_GCLOUD_FAIL_STATUS names (1 by default,
// gcloud's own on these errors): the rows that pin how the script reads gcloud's
// answer need the whole error block gcloud prints, not a line the fake invented
// (issue #871). A call that succeeds with a note (SHIFT2EU_FAKE_GCLOUD_WARN_KEY)
// writes the bytes of SHIFT2EU_FAKE_GCLOUD_WARN_STDERR_FILE instead of the
// fake's own line when the row names one, which is how the row that pins issue
// #884 gives a call a stderr of its own under the API-call wrapper.
const fakeGCloudScript = `#!/usr/bin/env bash
set -u

log="${SHIFT2EU_FAKE_GCLOUD_LOG:?}"
table="${SHIFT2EU_FAKE_GCLOUD_TABLE:?}"
fixtures="${SHIFT2EU_FAKE_GCLOUD_FIXTURES:?}"

# log_arg writes one argument as one arg line: a backslash is written twice and
# a newline as \n, so an argument the guide passes over several lines is one
# line of the log too, and every line of the log is one kind and one value
# separated by a tab.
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

# The command path: the words before the first flag, which is how gcloud reads
# its own command. The sign-in check names the project as an argument, so the
# table keys it by the command alone; the rows read the project from the logged
# argv instead.
key=
for arg in "$@"; do
  case $arg in
    -*) break ;;
  esac
  key="${key:+$key }$arg"
done
case $key in
  "projects describe "*) key="projects describe" ;;
esac

# The selecting flags, in the order the script passes them: each value picks the
# region's, the location's or the zone's own answer.
group=
for arg in "$@"; do
  case $arg in
    --location=* | --region=* | --regions=* | --zone=*)
      group="${group:+$group,}${arg#*=}"
      ;;
  esac
done
if [ -n "$group" ]; then
  key="$key|$group"
fi

if [ -n "${SHIFT2EU_FAKE_GCLOUD_FAIL-}" ] && [ "${key#"$SHIFT2EU_FAKE_GCLOUD_FAIL"}" != "$key" ]; then
  if [ -n "${SHIFT2EU_FAKE_GCLOUD_FAIL_STDERR_FILE-}" ]; then
    cat "$SHIFT2EU_FAKE_GCLOUD_FAIL_STDERR_FILE" >&2
    exit "${SHIFT2EU_FAKE_GCLOUD_FAIL_STATUS:-1}"
  fi
  printf 'ERROR: (gcloud) the fake call %s failed\n' "$key" >&2
  exit 254
fi

if [ -n "${SHIFT2EU_FAKE_GCLOUD_SYMLINK_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_GCLOUD_SYMLINK_KEY"}" != "$key" ]; then
  ln -s "$SHIFT2EU_FAKE_GCLOUD_SYMLINK_TARGET" "$SHIFT2EU_FAKE_GCLOUD_SYMLINK_PATH"
fi

if [ -n "${SHIFT2EU_FAKE_GCLOUD_HOLD_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_GCLOUD_HOLD_KEY"}" != "$key" ]; then
  : > "$SHIFT2EU_FAKE_GCLOUD_HOLD_STARTED"
  waited=0
  while [ ! -e "$SHIFT2EU_FAKE_GCLOUD_HOLD_RELEASE" ]; do
    sleep 0.1
    waited=$((waited + 1))
    if [ "$waited" -ge 300 ]; then
      printf 'fake gcloud: gave up waiting for %s\n' "$SHIFT2EU_FAKE_GCLOUD_HOLD_RELEASE" >&2
      exit 253
    fi
  done
fi

if [ -n "${SHIFT2EU_FAKE_GCLOUD_WARN_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_GCLOUD_WARN_KEY"}" != "$key" ]; then
  if [ -n "${SHIFT2EU_FAKE_GCLOUD_WARN_STDERR_FILE-}" ]; then
    cat "$SHIFT2EU_FAKE_GCLOUD_WARN_STDERR_FILE" >&2
  else
    printf 'fake gcloud: the answer for %s comes with a note\n' "$key" >&2
  fi
fi

# The answer a row gives one call itself: the bytes of
# SHIFT2EU_FAKE_GCLOUD_OVERRIDE_FILE when the row names one, so a row can answer
# with a file of its own, an empty one included, and the value of
# SHIFT2EU_FAKE_GCLOUD_OVERRIDE_STDOUT as one line otherwise. A second slot,
# SHIFT2EU_FAKE_GCLOUD_OVERRIDE_KEY_2 with _STDOUT_2, answers one more call, so
# one row can override both the asset listing and a call whose answer the run
# reads against it (issue #871).
if [ -n "${SHIFT2EU_FAKE_GCLOUD_OVERRIDE_KEY-}" ] && [ "${key#"$SHIFT2EU_FAKE_GCLOUD_OVERRIDE_KEY"}" != "$key" ]; then
  if [ -n "${SHIFT2EU_FAKE_GCLOUD_OVERRIDE_FILE-}" ]; then
    cat "$SHIFT2EU_FAKE_GCLOUD_OVERRIDE_FILE"
  else
    printf '%s\n' "$SHIFT2EU_FAKE_GCLOUD_OVERRIDE_STDOUT"
  fi
  exit 0
fi

if [ -n "${SHIFT2EU_FAKE_GCLOUD_OVERRIDE_KEY_2-}" ] && [ "${key#"$SHIFT2EU_FAKE_GCLOUD_OVERRIDE_KEY_2"}" != "$key" ]; then
  printf '%s\n' "$SHIFT2EU_FAKE_GCLOUD_OVERRIDE_STDOUT_2"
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
  printf 'fake gcloud: no recorded response for %s (argv: %s)\n' "$key" "$*" >&2
  exit 252
fi

cat "$fixtures/$fixture"
`

// gcpCall is one call the fake gcloud answered: its arguments, the CLI's own
// name left out.
type gcpCall struct {
	args []string
}

// String returns the call as a reader names it.
func (c gcpCall) String() string { return strings.Join(c.args, " ") }

// cli is the CLI the fake stands in for.
func (c gcpCall) cli() string { return "gcloud" }

// arguments are the call's arguments, the CLI's own name left out.
func (c gcpCall) arguments() []string { return c.args }

// logLine names the call as the fake's log holds it: gcloud reads nothing from
// the environment per call, so the call alone names it.
func (c gcpCall) logLine() string { return "gcloud " + c.String() }

// gcpRun is what one GCP run did: its outcome and the calls the fake answered.
type gcpRun struct {
	scriptRunOutcome

	gcloudCalls []gcpCall
}

// outDir returns the run's default --out directory, ./inventories.
func (r gcpRun) outDir() string { return filepath.Join(r.dir, "inventories") }

// requireGCPInventoryScript fails the test when the committed script is missing,
// naming the target that writes it.
func requireGCPInventoryScript(t *testing.T) {
	t.Helper()

	if _, err := os.Stat(gcpInventoryScriptPath); err != nil {
		t.Fatalf("read the GCP inventory script %s: %v: `make inventory-scripts` generates it from docs/guide/inventory.md and docs/guide/inventory/gcp.jq",
			gcpInventoryScriptPath, err)
	}
}

// gcpInventoryScriptAbs returns the script's absolute path: a run's working
// directory is a temporary one of its own, so the package-relative constant
// would not resolve there.
func gcpInventoryScriptAbs(t *testing.T) string {
	t.Helper()

	path, err := filepath.Abs(gcpInventoryScriptPath)
	if err != nil {
		t.Fatalf("resolve the GCP inventory script %s: %v", gcpInventoryScriptPath, err)
	}

	return path
}

// TestInventoryScriptGCP runs the GCP script against fake gcloud CLIs: the PRD
// #828 milestone 2 acceptance criteria, each a row.
func TestInventoryScriptGCP(t *testing.T) {
	requireGCPInventoryScript(t)

	jq := jqPath(t)

	t.Run("a default run builds the golden inventory from the CLI's current project and removes its raw output", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.gcloudCalls)

		// The rows below read the calls the fake logged, and the allow list above
		// passes over an empty list: the default run makes the guide's every
		// collect call, so a log the parser reads as nothing fails here rather than
		// letting those checks pass vacantly.
		wantCallsRecorded(t, run.gcloudCalls, 20)

		// The CLI's current project is read once and printed, as decision 12
		// says, and every collect call names it.
		if !hasCall(run.gcloudCalls, "config get-value project") {
			t.Errorf("the run made no `gcloud config get-value project`, want the CLI's current project read for the default (PRD #828 decision 12)\ncalls = %v", callStrings(run.gcloudCalls))
		}

		if !strings.Contains(run.stderr, gcpProject) {
			t.Errorf("stderr = %q, want the project the run chose printed, %s (PRD #828 decision 12)", run.stderr, gcpProject)
		}

		wantEveryCallNamesProject(t, run.gcloudCalls, gcpProject)

		inventory := readGCPInventory(t, run)

		testutil.Golden(t, filepath.Join(inventoryScriptsGoldenDir, "gcp.inventory.golden"), inventory)

		raw := filepath.Join(run.outDir(), "gcp")
		if _, err := os.Stat(raw); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists after a run without --keep-raw, want the raw output removed: the jq program read it, and the guide deletes it", raw)
		}
	})

	t.Run("--keep-raw keeps the files the guide's commands write", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{args: []string{"--keep-raw"}})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.gcloudCalls)

		raw := filepath.Join(run.outDir(), "gcp")

		wantFileNames(t, raw, slices.Clone(gcpRawFiles))

		// The script's inventory is what the guide's Build command writes from the
		// raw output the same run kept with the committed gcp.jq: the script embeds
		// the program, so the two must agree byte for byte.
		built := buildGCPGuideInventory(t, jq, raw)

		if got := readGCPInventory(t, run); !bytes.Equal(got, built) {
			t.Errorf("the script's inventory is not what `jq -n -f %s %s/*.json` writes from the raw output it kept, want the same bytes\n%s",
				filepath.Join("../../docs/guide/inventory", "gcp.jq"), raw, firstBytesDifference(built, got))
		}
	})

	t.Run("--with-optional runs the record-set count and its inventory is the guide's own golden", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{args: []string{"--with-optional", "--keep-raw"}})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.gcloudCalls)

		for _, zone := range []string{"shop-zone", "blog-zone"} {
			if !hasCallArgs(run.gcloudCalls, "dns record-sets list", "--zone="+zone) {
				t.Errorf("--with-optional ran no `gcloud dns record-sets list --zone=%s`, want the optional count run once per public zone: the fakes record their calls\ncalls = %v", zone, callStrings(run.gcloudCalls))
			}
		}

		raw := filepath.Join(run.outDir(), "gcp")

		wantFileNames(t, raw, append(slices.Clone(gcpRawFiles), gcpOptionalRawFiles...))

		inventory := readGCPInventory(t, run)

		if built := buildGCPGuideInventory(t, jq, raw); !bytes.Equal(inventory, built) {
			t.Errorf("the optional run's inventory is not what the guide's Build command writes from its kept raw output, want the same bytes\n%s", firstBytesDifference(built, inventory))
		}

		// The record-set count is what gives a public zone its dns-routing: with it,
		// the inventory is the one the recorded guide output builds, byte for byte.
		if !strings.Contains(string(inventory), `"dns-routing"`) {
			t.Errorf("the optional run's inventory holds no dns-routing, want the count turned into the capability (the guide's dns-routing section)\ninventory = %s", inventory)
		}

		want, err := os.ReadFile(filepath.Join("testdata", inventoryGuideGoldenDir, "gcp.inventory.golden"))
		if err != nil {
			t.Fatalf("read the golden the recorded guide output builds: %v", err)
		}

		if !bytes.Equal(inventory, want) {
			t.Errorf("the optional run's inventory is not the golden the recorded guide output builds, want the same bytes\n%s", firstBytesDifference(want, inventory))
		}
	})

	t.Run("without --with-optional the record-set count does not run and stderr names what it loses", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{})

		wantExit(t, run, 0)

		if hasCall(run.gcloudCalls, "dns record-sets list") {
			t.Errorf("a run without --with-optional ran `gcloud dns record-sets list`, want it skipped\ncalls = %v", callStrings(run.gcloudCalls))
		}

		lower := strings.ToLower(run.stderr)

		if !strings.Contains(lower, "dns-routing") {
			t.Errorf("stderr does not name dns-routing, the capability the skipped step counts\nstderr = %q", run.stderr)
		}

		if !strings.Contains(lower, "skip") {
			t.Errorf("stderr does not say the step was skipped, want each skipped step named (PRD #828, --with-optional)\nstderr = %q", run.stderr)
		}
	})

	t.Run("--project names that project on every call and never reads the CLI's current one", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{args: []string{"--project", gcpOtherProject}})

		wantExit(t, run, 0)

		assertCallsAllowed(t, run.gcloudCalls)

		if hasCall(run.gcloudCalls, "config get-value project") {
			t.Errorf("a run with --project read the CLI's current project, want none: the option is the project (PRD #828 decision 12)\ncalls = %v", callStrings(run.gcloudCalls))
		}

		wantEveryCallNamesProject(t, run.gcloudCalls, gcpOtherProject)

		if !strings.Contains(run.stderr, gcpOtherProject) {
			t.Errorf("stderr = %q, want the project the run chose printed, %s", run.stderr, gcpOtherProject)
		}
	})

	t.Run("an empty current project exits 2 with no collect call", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			overrideKey:    "config get-value project",
			overrideStdout: "",
		})

		wantExit(t, run, 2)

		if hasCall(run.gcloudCalls, "projects describe") {
			t.Errorf("a run with no project checked the sign-in, want it stopped before any other call\ncalls = %v", callStrings(run.gcloudCalls))
		}

		wantNoCollectCall(t, run)
	})

	t.Run("a --project whose value starts with - is a usage error", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{name: "--project --all", args: []string{"--project", "--all"}},
			{name: "--project -", args: []string{"--project", "-"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runGCPScript(t, scriptRunOptions{args: tc.args})

				wantExit(t, run, 2)
				wantNoGCloudCalls(t, run)
			})
		}
	})

	t.Run("a project value that holds a control character is refused and the value is never printed", func(t *testing.T) {
		// The script prints the project it was given, so a line break or a terminal
		// escape in one of the values it reads forges a line of its own output. A
		// value holding a control character is refused instead, its message names
		// where the value came from and never the value, and the usage error the
		// check already was stays exit 2 (A4b, round 2; reviewer 3).
		const forged = "say: the project is fine"

		tests := []struct {
			name           string
			args           []string
			overrideKey    string
			overrideStdout string
			// ran is the call whose answer holds the control character, which the row
			// holds the run to making. An empty ran is a refusal before any CLI call.
			ran  string
			what string
		}{
			{
				name: "the --project option",
				args: []string{"--project", gcpProject + "\n" + forged},
				what: "--project",
			},
			{
				name:           "the project gcloud config get-value project answers",
				overrideKey:    "config get-value project",
				overrideStdout: gcpProject + "\n" + forged,
				ran:            "config get-value project",
				what:           "gcloud config get-value project",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runGCPScript(t, scriptRunOptions{
					args:           tc.args,
					overrideKey:    tc.overrideKey,
					overrideStdout: tc.overrideStdout,
				})

				wantExit(t, run, 2)
				wantControlCharacter(t, run, tc.what, forged)

				if tc.ran != "" {
					if !hasCall(run.gcloudCalls, tc.ran) {
						t.Errorf("the run made no `gcloud %s`, the call whose answer holds the forged line, want it made and its answer refused\ncalls = %v",
							tc.ran, callStrings(run.gcloudCalls))
					}

					// The refusal comes before the sign-in, so no collect call ran.
					wantNoCollectCall(t, run)

					return
				}

				wantNoGCloudCalls(t, run)
			})
		}
	})

	t.Run("a failed collect step is named, the run goes on, builds and exits 1", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_GCLOUD_FAIL": "compute disks list"}})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "compute-disks.json") {
			t.Errorf("stderr does not name the failed step compute-disks.json, want it named (PRD #828 decision 9)\nstderr = %q", run.stderr)
		}

		if !hasCall(run.gcloudCalls, "sql instances list") {
			t.Errorf("a later collect step did not run after the failed one, want the run to go on\ncalls = %v", callStrings(run.gcloudCalls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
			t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
		}
	})

	t.Run("a failed API call's stderr is echoed with its control characters stripped", func(t *testing.T) {
		// The gcloud call runs behind the script's api_read wrapper (issue #871),
		// whose failure branch shows the call's stderr before it returns the call's
		// status. The fake answers it with a message that carries a terminal escape,
		// an OSC title sequence, a carriage return, a lone C1 byte and a second line:
		// an error text the API returns can hold any of them (issue #884). The run's
		// outcome is the failed step's, as the row above pins it; what this row adds
		// is what reaches stderr.
		run := runGCPScript(t, scriptRunOptions{env: withEnv(
			map[string]string{
				"SHIFT2EU_FAKE_GCLOUD_FAIL":        "compute disks list",
				"SHIFT2EU_FAKE_GCLOUD_FAIL_STATUS": "1",
			},
			"SHIFT2EU_FAKE_GCLOUD_FAIL_STDERR_FILE", controlCharacterStderrFile(t))})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "compute-disks.json") {
			t.Errorf("stderr does not name the failed step compute-disks.json, want it named as the row above names it (PRD #828 decision 9)\nstderr = %q", run.stderr)
		}

		if !hasCall(run.gcloudCalls, "sql instances list") {
			t.Errorf("a later collect step did not run after the failed one, want the run to go on\ncalls = %v", callStrings(run.gcloudCalls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
			t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
		}

		wantControlCharactersStripped(t, run)
	})

	t.Run("a wrapped API call that warns writes its stderr with the control characters stripped", func(t *testing.T) {
		// A wrapped call that succeeds but writes to stderr has that stderr shown as
		// a warning, the other branch of api_read's own echo: the step succeeds, the
		// run exits 0 and the step is named as warned. What this row adds is what
		// reaches stderr: the message's control characters gone, its visible text and
		// its second line kept (issue #884).
		run := runGCPScript(t, scriptRunOptions{env: withEnv(
			map[string]string{"SHIFT2EU_FAKE_GCLOUD_WARN_KEY": "compute disks list"},
			"SHIFT2EU_FAKE_GCLOUD_WARN_STDERR_FILE", controlCharacterStderrFile(t))})

		wantExit(t, run, 0)

		at := strings.LastIndex(strings.ToLower(run.stderr), "warn")

		if at < 0 || !strings.Contains(run.stderr[at:], "compute-disks.json") {
			t.Errorf("stderr names no warned step compute-disks.json after a warning, want the step reported as warned with exit 0 (PRD #828, Behaviour 3)\nstderr = %q", run.stderr)
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
			t.Errorf("the run built no inventory after a call that warned (%v), want it built and the exit status to say nothing failed", err)
		}

		wantControlCharactersStripped(t, run)
	})

	t.Run("the first command of a multi-command step failing skips the step's later commands", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_GCLOUD_FAIL": "compute instances list"}})

		wantExit(t, run, 1)

		if !strings.Contains(run.stderr, "compute-instances.json") {
			t.Errorf("stderr does not name the failed step compute-instances.json, want it named\nstderr = %q", run.stderr)
		}

		if hasCall(run.gcloudCalls, "compute machine-types list") {
			t.Errorf("the step's later command ran after its first command failed, want the step's later commands skipped: run_step's ERR trap ends the step at its first failed statement\ncalls = %v", callStrings(run.gcloudCalls))
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
			t.Errorf("the run built no inventory (%v), want it built and the exit status to say a step failed", err)
		}
	})

	t.Run("a failing pipeline head is reported and the step fails", func(t *testing.T) {
		tests := []struct {
			name string
			fail string
			step string
		}{
			{name: "the asset listing", fail: "asset search-all-resources", step: "Keep only the one label"},
			{name: "the Cloud DNS managed zones", fail: "dns managed-zones list", step: "Cloud DNS managed zones"},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runGCPScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_GCLOUD_FAIL": tc.fail}})

				wantExit(t, run, 1)

				if !strings.Contains(run.stderr, tc.step) {
					t.Errorf("stderr does not name the failed step %q, want a failing call at the head of a pipeline reported like any other failed step (PRD #828 decision 9, ADR 0056)\nstderr = %q", tc.step, run.stderr)
				}

				if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
					t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
				}
			})
		}
	})

	t.Run("a failure inside a loop's iteration fails the step", func(t *testing.T) {
		tests := []struct {
			name string
			fail string
			step string
			// ran, when set, is a call of a later iteration the run still made, as
			// its command path and one of its arguments: the guide's pipeline loops
			// go on after one call fails.
			ran    string
			ranArg string
		}{
			{
				// The asset listing holds a second region with a Memorystore instance,
				// europe-west4: the control below is that region's call, which only a
				// loop that went on to its next iteration makes.
				name:   "the Memorystore lists of a region",
				fail:   "redis instances list|europe-west1",
				step:   "Memorystore",
				ran:    "redis instances list",
				ranArg: "--region=europe-west4",
			},
			{
				name:   "the Managed Kafka list of one region",
				fail:   "managed-kafka clusters list|europe-west1",
				step:   "Managed Service for Apache Kafka",
				ran:    "managed-kafka clusters list",
				ranArg: "--location=europe-west4",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runGCPScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_GCLOUD_FAIL": tc.fail}})

				wantExit(t, run, 1)

				if !strings.Contains(run.stderr, tc.step) {
					t.Errorf("stderr does not name the failed step %q, want a failing call inside a loop's iteration reported like any other failed step (ADR 0056)\nstderr = %q", tc.step, run.stderr)
				}

				if tc.ran != "" && !hasCallArgs(run.gcloudCalls, tc.ran, tc.ranArg) {
					t.Errorf("the run made no `gcloud %s %s` after the failed call, want the guide's pipeline loop to go on to its next iteration\ncalls = %v", tc.ran, tc.ranArg, callStrings(run.gcloudCalls))
				}

				if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
					t.Errorf("the run built no inventory after a failed collect step (%v), want it built and the exit status to say a step failed", err)
				}
			})
		}
	})

	t.Run("a step whose API is not enabled is reported as none collected, not failed", func(t *testing.T) {
		// A project where an API was never enabled cannot hold that API's
		// resources, so the step that lists them collected none: the run reports it
		// in one line, keeps it out of the failed list, builds the inventory without
		// that type and exits 0 (issue #871). gcloud answers this in two shapes and
		// both are rows here, sanitised from the maintainer's own run (project
		// 123456789012): the structured ErrorInfo with reason SERVICE_DISABLED, and
		// the unstructured ResponseError, which carries no reason at all. A
		// permission denied answer, in either shape, still fails the step as every
		// other failure does, and so does an answer whose `service:` metadata and
		// activation URL name different APIs, or whose service is no service name at
		// all.
		//
		// The note is one line, `<step>: the <service> API is not enabled in
		// <project>: none collected`, on stderr, where say writes the run's progress,
		// and a run makes one per step that asked the API: a fresh project with no
		// Compute Engine API enabled reports every compute step that way, in the
		// step's own order.
		//
		// Never enabled is what the answer must prove, and a disabled answer alone
		// proves nothing (issue #871, review round): an API disabled after use, or
		// one a quota project's call reaches, answers the same way about resources
		// the project holds. So the step is reported as none collected only when the
		// run's own Cloud Asset listing holds none of that service's assets, and only
		// when the answer's consumer is the project the run collects, in exactly one
		// ERROR: line whose service name every place of the answer agrees on. The
		// rows hold each of those apart: a listing that still holds the service's
		// resources, a consumer that names another project, a second error line, a
		// service: line at the very start of the answer that names another service,
		// and a call that asks for a value rather than JSON, which the wrapper cannot
		// answer as an empty list at all. A project that never enabled the API holds
		// none of its assets, so the rows that expect the report answer the listing
		// with the shared one, that service's assets left out.
		//
		// The API the answer names must be the one the call itself needs, which the
		// wrapper names from the call's command group: an answer about a dependency
		// API (Service Usage's, say) says nothing of the call's own API, whose
		// resources the listing may still hold, so the step fails and the listing's
		// resources stay in the inventory. A row pins that with a listing that holds
		// no asset of the answer's service either way, so the answer's own listing
		// check would pass it: what stops the note is the service alone (issue #871,
		// reviewer and auditor).
		//
		// A step's line may pipe its call's answer through jq, as the managed-zones
		// list does: the note stands through the pipeline and the step writes what
		// the program makes of the empty list, so a step that transforms its answer
		// loses neither the note nor the raw file the program reads (issue #871,
		// reviewer).
		//
		// The Cloud Asset listing is the one call no wrapper covers: a project that
		// never enabled that API cannot be inventoried at all, so its step fails as
		// every other failed call does.
		//
		// The project the answer must be about is the number the sign-in's answer
		// gave, `gcloud projects describe`'s projectNumber: an answer that names no
		// project, or another project's number, says nothing about this one, and an
		// answer without a place the run can read is no proof either. The rows hold
		// the sign-in's answers apart as well: one without a number, one whose number
		// is no number, one whose number is empty, and one whose number is the JSON
		// number gcloud prints rather than a string, each a step that fails though the
		// listing holds none of the API's assets, the last one alone reported. The
		// number is read and never printed, the note naming the service and the
		// project's ID alone.
		//
		// A listing is a file the run reads, so the rows answer it with what a file
		// may hold: the shared listing without a service's assets or without one of
		// its types', an empty array for a project that holds nothing, a line that is
		// no JSON, and no bytes at all. Only the empty array proves an absence: the
		// other three prove nothing, so the step fails, and a listing of no JSON fails
		// its own step as well.
		//
		// gcpRawAPIErrorFragments are what must never reach the run's output: the
		// note names the service, and nothing else of what gcloud printed. The
		// fixtures' activation URL carries a documentation host (console.example.com,
		// CLAUDE.md rule 2), and the wrapper reads the service from its path alone, so
		// the path is what the fragments check as well.
		gcpRawAPIErrorFragments := []string{
			"has not been used in project",
			"activationUrl",
			"SERVICE_DISABLED",
			"HTTPError 403",
			"console.example.com",
			"/apis/api/",
		}

		tests := []struct {
			name string
			// step is the step's name as run_step prints it: the file the guide's
			// command writes, or the comment a step carries for its heading.
			step string
			// fail is the fake's key for the call whose API is not enabled, or whose
			// permission is missing: a prefix of a key selects every call it starts.
			fail string
			// answer is the fixture under testdata/inventory-scripts/gcp/failures the
			// fake prints on stderr: the error block gcloud prints, whole.
			answer string
			// wantExit are the statuses the run may end with.
			wantExit []int
			// wantNote is the service the notes name. "" holds the run to printing
			// no note at all, unless wantNoteSteps names the steps it reports.
			wantNote string
			// wantNoteSteps, with wantNote, are the steps the run reports, in the order
			// they run: one note line each, and no other. Empty reports the row's step
			// alone, as one line.
			wantNoteSteps []string
			// noCategory are the categories only the steps' own answers produce: the
			// inventory the run writes holds none of them.
			noCategory []string
			// withoutCapabilities are the resources the asset listing still names,
			// each keeping none of the capabilities only the steps give it.
			withoutCapabilities []capabilityGap
			// withoutSize are the resources the run keeps without a size: only the
			// steps whose API is not enabled give them one.
			withoutSize []string
			// haveCategory are the categories the inventory must still hold: what the
			// run collected before and after the steps.
			haveCategory []string
			// noFile is a file name the run must create nowhere in its working
			// directory: an answer's text is data, never a command.
			noFile string
			// assetsWithout are the services whose assets the run's Cloud Asset
			// listing holds none of: the row answers that listing with a variant of
			// the shared one, that service's assets left out, so the listing and the
			// disabled answer agree that the project never held those resources
			// (issue #871, review round).
			assetsWithout []string
			// assetsWithoutTypes are the asset types the run's Cloud Asset listing
			// holds none of: a variant that keeps the service's other assets, so the
			// row pins that the wrapper asks about the whole service, never about the
			// one type the answer's step lists (issue #871).
			assetsWithoutTypes []string
			// assetsAnswer, when set, is the line the run's Cloud Asset listing answers
			// with instead of the shared fixture: [] for a truly empty project, and
			// something that is no JSON at all for a listing the run cannot read.
			assetsAnswer string
			// assetsFile, when set, is the file the run's Cloud Asset listing answers
			// with instead of a line of the row's own: a listing of no bytes at all,
			// which no JSON line can be.
			assetsFile string
			// describeAnswer, when set, is the answer the sign-in's `gcloud projects
			// describe` gives instead of the shared fixture: a row whose answer holds
			// no project number the run could prove a not enabled answer with
			// (issue #871). It is the fake's second override slot, the first being
			// the asset listing.
			describeAnswer string
			// wantFailedSteps are the steps the end-of-run failed list must name, each
			// of them: a row that expects no note at all holds every step that ran to
			// be named, the ones the answer's own call failed and the ones a listing
			// or an unprovable answer left unreadable. Empty holds the row's own step.
			wantFailedSteps []string
			// noAssetsAnywhere are the services the run's Cloud Asset listing holds none
			// of whatever the row drops from it: a row whose answer names another API
			// than its call's wants that other API's assets absent from the shared
			// listing as well, so what its step fails on is the answer's service alone
			// and never a second check (issue #871).
			noAssetsAnywhere []string
			// withOptional runs the row with --with-optional, so the optional
			// record-set count runs after the row's step: a row that pins what a
			// step's own pipeline and the steps after it make of the wrapper's empty
			// answer runs it (issue #871).
			withOptional bool
			// keepRaw runs the row with --keep-raw, so it keeps the raw files the
			// guide's commands wrote.
			keepRaw bool
			// wantRawFile, with wantRaw, is a raw file the run keeps and its whole
			// content: the answer the wrapper wrote for a call whose API is not
			// enabled, its trailing newline trimmed.
			wantRawFile string
			wantRaw     string
		}{
			{
				name:     "Cloud SQL's API never enabled in the project",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled.txt",
				wantExit: []int{0},
				wantNote: "sqladmin.googleapis.com",
				// A project that never enabled the API holds none of its instances, so
				// the run's own asset listing holds none of its assets either: the row
				// answers it with the shared listing without them, and what it still
				// names is kept, without a Cloud SQL category, which only the instances
				// list names.
				assetsWithout: []string{"sqladmin.googleapis.com"},
				noCategory:    []string{"database.postgresql", "database.mysql"},
				haveCategory:  []string{"kubernetes.managed", "storage.object", "compute.vm"},
			},
			{
				name:     "Kubernetes Engine's API never enabled in the project",
				step:     "container-clusters.json",
				fail:     "container clusters list",
				answer:   "container-api-disabled.txt",
				wantExit: []int{0},
				wantNote: "container.googleapis.com",
				// The clusters come from the asset listing as much as from the list, so
				// the never-enabled project's listing holds none of them: no resource
				// is left to carry kubernetes.managed, and what the listing still names
				// is kept.
				assetsWithout: []string{"container.googleapis.com"},
				noCategory:    []string{"kubernetes.managed"},
				haveCategory:  []string{"compute.vm", "database.postgresql", "storage.object"},
			},
			{
				// A project that holds nothing at all answers the listing with an empty
				// array, which proves as much as a listing that names no asset of the
				// service: the step is reported as none collected. The listing is the
				// inventory's base, so an empty one leaves what the lists describe alone,
				// the load balancers among them, and the service's category that only the
				// asset row gives it, a Bare Metal Solution server's included, is gone
				// (issue #871).
				name:         "a project whose asset listing is an empty array",
				step:         "sql-instances.json",
				fail:         "sql instances list",
				answer:       "sql-api-disabled.txt",
				wantExit:     []int{0},
				wantNote:     "sqladmin.googleapis.com",
				assetsAnswer: "[]",
				noCategory:   []string{"compute.baremetal", "compute.vm", "database.postgresql"},
				haveCategory: []string{"network.loadbalancer"},
			},
			{
				name:     "Cloud SQL's API answering a permission denied",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-permission-denied.txt",
				wantExit: []int{1},
			},
			{
				name:     "Kubernetes Engine's API answering a missing permission",
				step:     "container-clusters.json",
				fail:     "container clusters list",
				answer:   "container-permission-denied.txt",
				wantExit: []int{1},
			},
			{
				// The answer's service value is text from the network, so the note may
				// never echo it: a run that cannot tell it from a plain service name
				// fails the step, as any other failure does, and the value is text the run
				// prints and never runs (issue #871).
				name:     "a not enabled answer whose service is no service name",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled-hostile-service.txt",
				wantExit: []int{1},
				noFile:   "x",
			},
			{
				// The Cloud Asset listing is the run's one unwrapped call, and the
				// inventory it builds is the run's base: a project that never enabled
				// that API cannot be inventoried at all, so its step fails as every other
				// failed call does and no step is reported as one that collected none.
				name:     "the Cloud Asset API never enabled in the project",
				step:     gcpAssetListingStep,
				fail:     "asset search-all-resources",
				answer:   "asset-api-disabled.txt",
				wantExit: []int{1},
			},
			{
				// The answer names one service in its metadata and another in the URL it
				// tells the visitor to enable: the run cannot say which API is off, so it
				// fails the step as any other failure does.
				name:     "a not enabled answer whose service and activation URL disagree",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled-service-mismatch.txt",
				wantExit: []int{1},
			},
			{
				// The answer names an API that is not the call's: the project's Service
				// Usage API being off says nothing of the Cloud SQL Admin API the
				// instances list reads, so no step is reported as one that collected
				// none, the step fails as every other failure does, and the inventory
				// keeps what the listing still names. The listing the row answers holds
				// no Service Usage asset either way, so the answer's own listing check
				// would pass it: what stops the note is the service the call names
				// (issue #871, reviewer and auditor).
				name:             "a not enabled answer naming an API the call does not use",
				step:             "sql-instances.json",
				fail:             "sql instances list",
				answer:           "sql-api-disabled-dependency-api.txt",
				wantExit:         []int{1},
				assetsWithout:    []string{"sqladmin.googleapis.com"},
				noAssetsAnywhere: []string{"serviceusage.googleapis.com"},
			},
			{
				// A fresh project whose Compute Engine API was never enabled: every
				// compute step reports that it collected none, in the guide's order, and
				// the run ends 0. The project holds none of that API's assets either, so
				// the listing names none of them: no compute resource is left, and what
				// the listing still names is kept, the Bare Metal Solution server among
				// them, which is another API's asset.
				name:     "a fresh project whose Compute Engine API was never enabled",
				step:     "compute-instances.json",
				fail:     "compute ",
				answer:   "compute-api-disabled.txt",
				wantExit: []int{0},
				wantNote: "compute.googleapis.com",
				// Every step that asks the Compute Engine API, in the order it runs:
				// the machine-types list is not among them, as the empty instance list
				// leaves no type to ask for.
				wantNoteSteps: []string{
					"compute-instances.json",
					"compute-disks.json",
					"compute-instance-groups.json",
					"compute-snapshots.json",
					"Load balancers: global and every region's, each list by default.",
					"compute-backend-services.json",
					"compute-forwarding-rules.json",
					"compute-target-pools.json",
					"compute-target-https-proxies.json",
					"compute-target-http-proxies.json",
				},
				assetsWithout: []string{"compute.googleapis.com"},
				noCategory:    []string{"compute.vm", "storage.block", "network.loadbalancer"},
				haveCategory:  []string{"compute.baremetal", "kubernetes.managed", "database.postgresql", "storage.object"},
			},
			{
				// The same fresh project, before its listing is taken into account: the
				// shared listing holds Compute Engine's resources, so the API has been in
				// use and its absence now hides resources the project still holds. No step
				// is reported as one that collected none, and every compute step that ran
				// fails, in the guide's order (issue #871).
				name:     "Compute Engine's API not enabled while the asset listing holds its resources",
				step:     "compute-instances.json",
				fail:     "compute ",
				answer:   "compute-api-disabled.txt",
				wantExit: []int{1},
				// Every compute step that runs, the machine-types list left out as its
				// instances list answered an empty one.
				wantFailedSteps: []string{
					"compute-instances.json",
					"compute-disks.json",
					"compute-instance-groups.json",
					"compute-snapshots.json",
					"Load balancers: global and every region's, each list by default.",
					"compute-backend-services.json",
					"compute-forwarding-rules.json",
					"compute-target-pools.json",
					"compute-target-https-proxies.json",
					"compute-target-http-proxies.json",
				},
			},
			{
				// The listing holds the service's other assets, a disk among them: the
				// project has held that API's resources, so the step collected none of
				// them only in the answer's own words. The wrapper asks about the whole
				// service, never about the one type the step lists (issue #871).
				name:               "the asset listing holding the API's other assets",
				step:               "compute-instances.json",
				fail:               "compute instances list",
				answer:             "compute-api-disabled.txt",
				wantExit:           []int{1},
				assetsWithoutTypes: []string{"compute.googleapis.com/Instance"},
			},
			{
				// An API that is disabled now is not one the project never enabled: the
				// run's own asset listing holds Cloud SQL's instances, so the project has
				// held them (an API disabled after use, or a quota project's), and the
				// step collected none of them. It fails as every other failure does, so
				// the inventory never loses resources the listing still names (issue
				// #871, review round).
				name:     "Cloud SQL's API not enabled while the asset listing still holds its instances",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled.txt",
				wantExit: []int{1},
			},
			{
				// The listing answers nothing at all, no bytes, which is no empty array:
				// it proves nothing, so the step whose API is not enabled fails. The
				// listing's own step succeeds, as its program reads no JSON from an answer
				// of no bytes and writes no asset either (issue #871).
				name:       "an asset listing of no bytes",
				step:       "sql-instances.json",
				fail:       "sql instances list",
				answer:     "sql-api-disabled.txt",
				wantExit:   []int{1},
				assetsFile: "asset-listing-empty.txt",
			},
			{
				// A listing that is no JSON at all: the run can read no asset from it, so
				// it proves nothing, and both the listing's own step and the step whose
				// API is not enabled fail (issue #871).
				name:            "an asset listing that is no JSON",
				step:            "sql-instances.json",
				fail:            "sql instances list",
				answer:          "sql-api-disabled.txt",
				wantExit:        []int{1},
				assetsAnswer:    "not json",
				wantFailedSteps: []string{gcpAssetListingStep, "sql-instances.json"},
			},
			{
				// The same rule inside a loop step: the asset listing holds the Redis
				// instances (it must, or the region's list never runs), so the disabled
				// answer may not be reported as none collected (reviewer 6).
				name:     "the Memorystore list of a region whose API is not enabled while the asset listing holds its instances",
				step:     "Memorystore",
				fail:     "redis instances list|europe-west1",
				answer:   "redis-api-disabled.txt",
				wantExit: []int{1},
			},
			{
				// The answer's consumer is the project whose API is off: an answer that
				// names another project says nothing about this one, so the step fails
				// (review round). The other project's number is the placeholder
				// 21098765432, no 12-digit account ID, so CLAUDE.md rule 2's sanitiser
				// accepts it as no real project's.
				name:     "a not enabled answer whose consumer is another project",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled-other-project.txt",
				wantExit: []int{1},
			},
			{
				// The same answer in its other shape: the one-line ResponseError names no
				// consumer and carries the other project, the placeholder 21098765432,
				// in its message and in the URL alone, so the run cannot prove the answer
				// is this project's (issue #871).
				name:     "a not enabled answer naming another project in its message and URL",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled-other-project-response-error.txt",
				wantExit: []int{1},
			},
			{
				// The structured answer's consumer is this project's number while its
				// message and the URL name another project's, the placeholder 21098765432:
				// every place of the answer must agree, so the run cannot prove it is about
				// this project (issue #871).
				name:     "a not enabled answer whose message and consumer name different projects",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled-other-project-consumer.txt",
				wantExit: []int{1},
			},
			{
				// An answer that names no project by any place the run reads: the number
				// the sign-in read is what proves an answer is this project's, and an
				// answer without one of them proves nothing (issue #871).
				name:     "a not enabled answer that names no project",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled-no-project.txt",
				wantExit: []int{1},
			},
			{
				// The sign-in's answer holds no project number at all, as an answer for a
				// caller who may not read it does: nothing proves a not enabled answer is
				// this project's, so the step fails although the listing holds none of
				// the API's assets (issue #871).
				name:           "a sign-in answer without the project's number",
				step:           "sql-instances.json",
				fail:           "sql instances list",
				answer:         "sql-api-disabled.txt",
				wantExit:       []int{1},
				assetsWithout:  []string{"sqladmin.googleapis.com"},
				describeAnswer: `{"lifecycleState": "ACTIVE", "name": "Storefront", "projectId": "example-project"}`,
			},
			{
				// The answer's number is no number: the run reads the digits alone and
				// keeps none of these, so no not enabled answer is proven this
				// project's either (issue #871).
				name:           "a sign-in answer whose project number is no number",
				step:           "sql-instances.json",
				fail:           "sql instances list",
				answer:         "sql-api-disabled.txt",
				wantExit:       []int{1},
				assetsWithout:  []string{"sqladmin.googleapis.com"},
				describeAnswer: `{"lifecycleState": "ACTIVE", "projectId": "example-project", "projectNumber": "*"}`,
			},
			{
				// An empty number is no number either: every not enabled answer then
				// fails its step, as an answer naming another project does (issue #871).
				name:           "a sign-in answer whose project number is empty",
				step:           "sql-instances.json",
				fail:           "sql instances list",
				answer:         "sql-api-disabled.txt",
				wantExit:       []int{1},
				assetsWithout:  []string{"sqladmin.googleapis.com"},
				describeAnswer: `{"lifecycleState": "ACTIVE", "projectId": "example-project", "projectNumber": ""}`,
			},
			{
				// gcloud prints the project's number as a JSON number, not a string: the
				// run reads the number it is, so the not enabled answer is proven this
				// project's and the step is reported as none collected (issue #871,
				// reviewer). A run that read strings alone would drop the number and fail
				// the step although the listing holds none of the API's assets.
				name:           "a sign-in answer whose project number is a JSON number",
				step:           "sql-instances.json",
				fail:           "sql instances list",
				answer:         "sql-api-disabled.txt",
				wantExit:       []int{0},
				wantNote:       "sqladmin.googleapis.com",
				assetsWithout:  []string{"sqladmin.googleapis.com"},
				describeAnswer: `{"lifecycleState": "ACTIVE", "projectId": "example-project", "projectNumber": 123456789012}`,
			},
			{
				// One failed call prints one ERROR: line: a second one after the disabled
				// block is another failure the run cannot read, so the step fails
				// (review round).
				name:     "a not enabled answer followed by a second error line",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled-two-errors.txt",
				wantExit: []int{1},
			},
			{
				// A service: line at the very start of the answer is read too, and it
				// names a service the activation URL does not: the run cannot say which
				// API is off, so it fails the step (reviewer 3).
				name:     "a not enabled answer whose first line names another service",
				step:     "sql-instances.json",
				fail:     "sql instances list",
				answer:   "sql-api-disabled-leading-service.txt",
				wantExit: []int{1},
			},
			{
				// The instances list asks for JSON, so a call whose API is not enabled
				// answers an empty list, and the raw output a --keep-raw run keeps holds
				// exactly that: the program reads it as none (reviewer 5).
				name:          "a not enabled answer leaves an empty list in the raw output",
				step:          "sql-instances.json",
				fail:          "sql instances list",
				answer:        "sql-api-disabled.txt",
				wantExit:      []int{0},
				wantNote:      "sqladmin.googleapis.com",
				assetsWithout: []string{"sqladmin.googleapis.com"},
				keepRaw:       true,
				wantRawFile:   "sql-instances.json",
				wantRaw:       "[]",
			},
			{
				// The managed-zones list pipes its answer through the guide's own jq line,
				// which adds the project to each zone: the wrapper's note stands through
				// the pipeline, and the raw file the step writes holds the empty list the
				// program reads as no zone, so no note is lost to a step that transforms
				// its call's answer. The optional count reads that file after it, so the
				// run pins that the steps after a reported one go on (issue #871,
				// reviewer).
				name:          "a not enabled answer through the step's own pipeline",
				step:          gcpManagedZonesStep,
				fail:          "dns managed-zones list",
				answer:        "dns-api-disabled.txt",
				wantExit:      []int{0},
				wantNote:      "dns.googleapis.com",
				assetsWithout: []string{"dns.googleapis.com"},
				withOptional:  true,
				keepRaw:       true,
				wantRawFile:   "dns-managed-zones.json",
				wantRaw:       "[]",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				options := scriptRunOptions{env: gcpFailureEnv(t, tc.fail, tc.answer)}

				// The asset listing is one answer a row may write itself, so the row's own
				// step can be read against it: the shared listing without a service's
				// assets, without one of its types' assets, an empty array, a line that is
				// no JSON, or a file of no bytes at all (issue #871).
				switch {
				case tc.assetsFile != "":
					options.overrideKey = "asset search-all-resources"
					options.overrideFile = gcpFixture(t, tc.assetsFile)
				case tc.assetsAnswer != "":
					options.overrideKey = "asset search-all-resources"
					options.overrideStdout = tc.assetsAnswer
				case len(tc.assetsWithout) > 0:
					options.overrideKey = "asset search-all-resources"
					options.overrideStdout = gcpAssetListingWithout(t, tc.assetsWithout...)
				case len(tc.assetsWithoutTypes) > 0:
					options.overrideKey = "asset search-all-resources"
					options.overrideStdout = gcpAssetListingWithoutTypes(t, tc.assetsWithoutTypes...)
				}

				// The sign-in's answer is the other call a row may write itself: the
				// second override slot, as the listing holds the first.
				if tc.describeAnswer != "" {
					options.overrideKey2 = "projects describe"
					options.override2Stdout = tc.describeAnswer
				}

				// The shared listing holds none of an answer's own service either way,
				// so the row's step fails on the service the call names alone.
				if len(tc.noAssetsAnywhere) > 0 {
					gcpWantNoAssetsOf(t, tc.noAssetsAnywhere...)
				}

				if tc.keepRaw {
					options.args = append(options.args, "--keep-raw")
				}

				if tc.withOptional {
					options.args = append(options.args, "--with-optional")
				}

				run := runGCPScript(t, options)

				if !slices.Contains(tc.wantExit, run.exit) {
					t.Errorf("the script exited %d, want %v\nstdout = %q\nstderr = %q", run.exit, tc.wantExit, run.stdout, run.stderr)
				}

				assertCallsAllowed(t, run.gcloudCalls)

				// A row whose API never enabled reports the steps it reports, one note
				// each; the rows with wantNote alone report the row's own step.
				steps := tc.wantNoteSteps
				if len(steps) == 0 && tc.wantNote != "" {
					steps = []string{tc.step}
				}

				if len(steps) > 0 {
					wantNoteLines(t, run.stderr, steps, tc.wantNote)

					for _, fragment := range gcpRawAPIErrorFragments {
						if strings.Contains(run.stdout+run.stderr, fragment) {
							t.Errorf("the run's output holds %q, a piece of the gcloud error text, want the note and nothing else of gcloud's answer\nstdout = %q\nstderr = %q",
								fragment, run.stdout, run.stderr)
						}
					}

					// The sign-in's answer is the project's number, which proves a not
					// enabled answer is this project's: the note names the service, and a
					// run whose steps all collected none never prints the number (issue
					// #871).
					if strings.Contains(run.stdout+run.stderr, gcpProjectNumber) {
						t.Errorf("the run's output holds %s, the number the sign-in's answer gave, want it read and never printed\nstdout = %q\nstderr = %q",
							gcpProjectNumber, run.stdout, run.stderr)
					}

					for _, step := range steps {
						wantStepNotInSummary(t, run.stderr, step)
					}
				} else {
					if notes := gcpNoteLines(run.stderr); len(notes) != 0 {
						t.Errorf("stderr holds %q, want no note: an answer that is no API the project never enabled fails the step, as every other failure does\nstderr = %q",
							notes, run.stderr)
					}

					failedSteps := tc.wantFailedSteps
					if len(failedSteps) == 0 {
						failedSteps = []string{tc.step}
					}

					for _, step := range failedSteps {
						wantStepInFailedSummary(t, run.stderr, step)
					}
				}

				if tc.noFile != "" {
					wantNoFileInRunDir(t, run.dir, tc.noFile)
				}

				if len(tc.noCategory) > 0 || len(tc.withoutCapabilities) > 0 || len(tc.withoutSize) > 0 {
					doc := decodeInventory(t, readGCPInventory(t, run))

					wantNoCategory(t, doc, tc.step, tc.noCategory)
					wantResourcesWithoutCapabilities(t, doc, tc.withoutCapabilities)
					wantResourcesWithoutSize(t, doc, tc.withoutSize)
					wantCategoryPresent(t, doc, tc.haveCategory)
				}

				if tc.wantRawFile != "" {
					path := filepath.Join(run.outDir(), "gcp", tc.wantRawFile)

					raw, err := os.ReadFile(path)
					if err != nil {
						t.Fatalf("read the raw output the run kept at %s: %v\nstdout = %q\nstderr = %q", path, err, run.stdout, run.stderr)
					}

					// The trailing newline is the line the answer was written with: what
					// the program reads is the JSON before it.
					if got := strings.TrimSuffix(string(raw), "\n"); got != tc.wantRaw {
						t.Errorf("the raw output %s = %q, want %q: a call whose API is not enabled collected none of its resources, and a call that asks for JSON answers an empty list, which the program reads as none (issue #871, reviewer 5)\nstderr = %q",
							tc.wantRawFile, got, tc.wantRaw, run.stderr)
					}
				}
			})
		}
	})

	t.Run("a failure the guide handles in a command substitution warns the step and does not fail it", func(t *testing.T) {
		// The record-set count's line is `if routed_types=$(gcloud dns record-sets
		// list ...)`: the guide handles the failure itself, so the step warns and the
		// run ends 0 under every bash, bash 3.2's inherited ERR trap inside the
		// substitution included (issue #848). A call whose API is not enabled is one
		// such failure: the count asks for a value, not JSON, so the wrapper cannot
		// answer it as an empty list, and the note a JSON call gets would turn a
		// failed count into none, which hides a zone that routes (issue #871, review
		// round).
		tests := []struct {
			name string
			env  map[string]string
		}{
			{
				name: "a call that fails",
				env:  map[string]string{"SHIFT2EU_FAKE_GCLOUD_FAIL": "dns record-sets list|shop-zone"},
			},
			{
				name: "a call whose API is not enabled",
				env:  gcpFailureEnv(t, "dns record-sets list|shop-zone", "dns-api-disabled.txt"),
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runGCPScript(t, scriptRunOptions{args: []string{"--with-optional"}, env: tc.env})

				wantExit(t, run, 0)

				// The control: the loop asked the other public zone after the handled
				// failure, so the guard let the step go on instead of leaving it unrun.
				if !hasCallArgs(run.gcloudCalls, "dns record-sets list", "--zone=blog-zone") {
					t.Errorf("the run made no `gcloud dns record-sets list --zone=blog-zone` after the handled failure, want the loop to go on to its next zone\ncalls = %v", callStrings(run.gcloudCalls))
				}

				if notes := gcpNoteLines(run.stderr); len(notes) != 0 {
					t.Errorf("stderr holds %q, want no note: the count asks for a value, not JSON, so an answer that its API is not enabled is a handled failure of the step and never an empty answer (issue #871, review round)\nstderr = %q",
						notes, run.stderr)
				}

				summary := summaryAfterBuilding(t, run.stderr)

				if !strings.Contains(summary, "dns-routing") {
					t.Errorf("the end-of-run summary does not name the step whose guide line handles the failure, want it listed (its name names dns-routing)\nsummary = %q", summary)
				}

				if !strings.Contains(strings.ToLower(summary), "warn") {
					t.Errorf("the end-of-run summary names the step but as no warning, want the warning list: the guide's own line handles the failure, so the step warns and the run ends 0 (issue #848)\nsummary = %q", summary)
				}

				if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
					t.Errorf("the run built no inventory after a handled failure (%v), want it built and the exit status to say nothing failed", err)
				}
			})
		}
	})

	t.Run("a step whose call warns is named in the end-of-run summary and the run exits 0", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_GCLOUD_WARN_KEY": "compute snapshots list"}})

		wantExit(t, run, 0)

		// A step that succeeds but writes to stderr is a warning: the guide's own
		// commands do that when what they collected may be incomplete, and gcloud
		// warns on stderr too. The step is named after the warning, either where the
		// step ended or in the end-of-run summary.
		at := strings.LastIndex(strings.ToLower(run.stderr), "warn")

		if at < 0 || !strings.Contains(run.stderr[at:], "compute-snapshots.json") {
			t.Errorf("stderr names no warned step compute-snapshots.json after a warning, want the step reported as warned with exit 0 (PRD #828, Behaviour 3)\nstderr = %q", run.stderr)
		}

		if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
			t.Errorf("the run built no inventory (%v), want it built and the exit status to say nothing failed", err)
		}
	})

	t.Run("no jq on PATH exits 3 before any CLI call", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{omitTools: []string{"jq"}})

		wantExit(t, run, 3)

		if !strings.Contains(run.stderr, "jq") {
			t.Errorf("stderr = %q, want it naming the missing jq and where the guide says to get it", run.stderr)
		}

		wantNoGCloudCalls(t, run)
	})

	t.Run("no gcloud on PATH exits 3 before any CLI call", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{noGCloud: true})

		wantExit(t, run, 3)

		if !strings.Contains(run.stderr, "gcloud") {
			t.Errorf("stderr = %q, want it naming the missing gcloud CLI and where the guide says to get it", run.stderr)
		}

		wantNoGCloudCalls(t, run)
	})

	t.Run("a failed sign-in exits 4 before any collect call", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{env: map[string]string{"SHIFT2EU_FAKE_GCLOUD_FAIL": "projects describe"}})

		wantExit(t, run, 4)

		if !strings.Contains(run.stderr, "projects describe") {
			t.Errorf("stderr = %q, want the sign-in check's own failure named (PRD #828, Sign-in)", run.stderr)
		}

		wantNoCollectCall(t, run)
	})

	t.Run("a failed sign-in shows its stderr with the control characters stripped", func(t *testing.T) {
		// gcloud projects describe runs outside a step, so its stderr reaches the
		// terminal as the CLI wrote it: an error text can carry a terminal escape, an
		// OSC title sequence, a carriage return or a C1 byte, and the run shows it
		// through show_err instead (issue #887). The outcome is the failed sign-in's,
		// as the row above pins it; what this row adds is what reaches stderr.
		run := runGCPScript(t, scriptRunOptions{env: withEnv(
			map[string]string{"SHIFT2EU_FAKE_GCLOUD_FAIL": "projects describe"},
			"SHIFT2EU_FAKE_GCLOUD_FAIL_STDERR_FILE", controlCharacterStderrFile(t))})

		wantExit(t, run, 4)

		if !strings.Contains(run.stderr, "projects describe") {
			t.Errorf("stderr = %q, want the sign-in check's own failure still named (PRD #828, Sign-in)", run.stderr)
		}

		wantControlCharactersStripped(t, run)

		wantNoCollectCall(t, run)
	})

	t.Run("the sign-in answer is discarded and never printed", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			overrideKey:    "projects describe",
			overrideStdout: scriptCanarySecret,
		})

		wantExit(t, run, 0)

		if strings.Contains(run.stdout, scriptCanarySecret) || strings.Contains(run.stderr, scriptCanarySecret) {
			t.Errorf("the run printed the sign-in answer, want it discarded: the answer names the project and its number (PRD #828, Sign-in; CLAUDE.md rule 3)\nstdout = %q\nstderr = %q", run.stdout, run.stderr)
		}
	})

	t.Run("usage errors exit 2 before any CLI call", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{name: "an unknown option", args: []string{"--bogus"}},
			{name: "a missing --project value", args: []string{"--project"}},
			{name: "a missing --out value", args: []string{"--out"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				run := runGCPScript(t, scriptRunOptions{args: tc.args})

				wantExit(t, run, 2)
				wantNoGCloudCalls(t, run)
			})
		}
	})

	t.Run("a non-empty <out>/gcp is refused before any CLI call", func(t *testing.T) {
		planted := filepath.Join("inventories", "gcp")

		run := runGCPScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, planted, "planted.json"), "{}\n")
			},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, planted, "planted.json")); err != nil {
			t.Errorf("the refusal removed the planted file under <out>/gcp (%v), want nothing on disk changed: two runs never merge their output", err)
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
				run := runGCPScript(t, scriptRunOptions{args: tc.args})

				wantExit(t, run, 2)
				wantNoGCloudCalls(t, run)

				wantDirectoryEmpty(t, run.dir)

				if tc.wantRootMessage {
					wantRootRefusal(t, run, tc.args[1])
				}

				if tc.args[1] == "/" {
					if _, err := os.Stat("/gcp"); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("/gcp exists after a run refused `--out /`, want nothing on disk changed")
					}
				}
			})
		}
	})

	t.Run("a --out that is a symlink is refused and its target unchanged", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			args: []string{"--out", "link"},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "target", "planted.json"), "{}\n")
				plantSymlink(t, filepath.Join(dir, "link"), filepath.Join(dir, "target"))
			},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, "target", "planted.json")); err != nil {
			t.Errorf("the planted target lost its file (%v), want the target unchanged: rm -r never follows a symbolic link", err)
		}
	})

	t.Run("a <out>/gcp that is a symlink is refused and its target unchanged", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "planted-gcp", "planted.json"), "{}\n")

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o750); err != nil {
					t.Fatalf("create the planted --out: %v", err)
				}

				plantSymlink(t, filepath.Join(dir, "inventories", "gcp"), filepath.Join(dir, "planted-gcp"))
			},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		if _, err := os.Lstat(filepath.Join(run.dir, "inventories", "gcp")); err != nil {
			t.Errorf("the refusal removed the planted <out>/gcp symlink (%v), want the link and its target unchanged", err)
		}

		if _, err := os.Stat(filepath.Join(run.dir, "planted-gcp", "planted.json")); err != nil {
			t.Errorf("the planted target lost its file (%v), want it unchanged", err)
		}
	})

	t.Run("a --out whose mkdir fails is refused and removes nothing", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			args: []string{"--out", filepath.Join("not-a-directory", "inventories")},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "not-a-directory"), "a regular file\n")
			},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		if _, err := os.Stat(filepath.Join(run.dir, "not-a-directory")); err != nil {
			t.Errorf("the refusal removed the regular file in --out's place (%v), want nothing removed", err)
		}
	})

	t.Run("a --out under a parent that is a symlink to a directory is accepted", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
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

		if _, err := os.Stat(filepath.Join(run.dir, "real", "inventories", "gcp.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory under the symlinked parent (%v), want it accepted: only `--out` itself and <out>/gcp may not be symlinks", err)
		}
	})

	t.Run("clean-up removes a symlink inside the raw output and leaves its target", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			symlinkKey:    "compute snapshots list",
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

		if _, err := os.Stat(filepath.Join(run.outDir(), "gcp")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still exists after clean-up, want it removed with the link inside it", filepath.Join(run.outDir(), "gcp"))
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
				run := runGCPScript(t, scriptRunOptions{
					args:           tc.args,
					overrideKey:    "compute disks list",
					overrideStdout: "this is not JSON",
				})

				wantExit(t, run, 5)

				if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("a failed build left %s behind, want no half-written inventory", filepath.Join(run.outDir(), "gcp.inventory.json"))
				}

				wantFileNames(t, filepath.Join(run.outDir(), "gcp"), slices.Clone(gcpRawFiles))

				if !strings.Contains(run.stderr, filepath.Join("inventories", "gcp")) {
					t.Errorf("stderr = %q, want it saying where the raw output is kept after a failed build (PRD #828, exit 5)", run.stderr)
				}

				wantNoStagedInventory(t, run.outDir(), "gcp")
			})
		}
	})

	t.Run("a failed build's jq error text is shown with its control characters stripped", func(t *testing.T) {
		// The redis cluster the shared asset listing holds answers a replica count
		// that is a string holding U+009B, the C1 CSI: gcp.jq adds the count to a
		// number and quotes the value in the type error the build writes to stderr,
		// and jq prints a C1 byte raw (a C0 one it escapes), so a build that fails on
		// it writes the byte to the terminal unfiltered (issue #887). The run keeps
		// the failed build's outcome, as the row above pins it; what this row adds is
		// what reaches stderr: the build's own text, its control characters filtered
		// out rather than the text dropped.
		run := runGCPScript(t, scriptRunOptions{
			overrideKey:    "redis clusters list",
			overrideStdout: gcpBuildControlCharacterAnswer,
		})

		wantExit(t, run, 5)

		if !strings.Contains(run.stderr, "the build failed") {
			t.Errorf("stderr = %q, want it naming the failed build (PRD #828, exit 5)", run.stderr)
		}

		if !strings.Contains(run.stderr, gcpBuildErrorText) {
			t.Errorf("stderr = %q, want the build's own jq error text %q: a build that fails is still shown, and its text filtered rather than dropped (issue #887)",
				run.stderr, gcpBuildErrorText)
		}

		wantNoControlRunes(t, run.stderr)
	})

	t.Run("a mktemp that fails exits 5, says where the raw output is and keeps it", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			env: map[string]string{"TMPDIR": "not-a-directory"},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "not-a-directory"), "a regular file\n")
			},
		})

		wantExit(t, run, 5)

		if !strings.Contains(run.stderr, filepath.Join("inventories", "gcp")) {
			t.Errorf("stderr = %q, want it saying where the raw output is kept, %s (N6)", run.stderr, filepath.Join("inventories", "gcp"))
		}

		wantFileNames(t, filepath.Join(run.outDir(), "gcp"), slices.Clone(gcpRawFiles))
	})

	t.Run("an inventory path that is a directory fails the build with exit 5 and keeps the raw output", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories", "gcp.inventory.json"), 0o750); err != nil {
					t.Fatalf("plant the inventory path as a directory: %v", err)
				}
			},
		})

		wantExit(t, run, 5)

		if !strings.Contains(strings.ToLower(run.stderr), "inventory") {
			t.Errorf("stderr = %q, want a message about the inventory that could not be written (auditor 7)", run.stderr)
		}

		wantFileNames(t, filepath.Join(run.outDir(), "gcp"), slices.Clone(gcpRawFiles))

		wantNoStagedInventory(t, run.outDir(), "gcp")
	})

	t.Run("a directory planted at the inventory's path before the rename fails the write and keeps no staged file in it", func(t *testing.T) {
		inventory := filepath.Join("inventories", "gcp.inventory.json")

		run := runGCPScript(t, scriptRunOptions{
			toolWrappers: map[string]string{"mv": fakeMvPlantingADirectory(inventory)},
		})

		wantFailedInventoryWrite(t, run, "gcp", inventory, filepath.Join(run.dir, inventory))
		wantMvRaceProven(t, run)

		// A failed write keeps the raw output, so the visitor can collect again
		// (ADR 0056).
		wantFileNames(t, filepath.Join(run.outDir(), "gcp"), slices.Clone(gcpRawFiles))
	})

	t.Run("a link to a directory planted at the inventory's path before the rename fails the write and keeps no staged file in it", func(t *testing.T) {
		inventory := filepath.Join("inventories", "gcp.inventory.json")
		planted := filepath.Join("inventories", "planted-directory")

		run := runGCPScript(t, scriptRunOptions{
			toolWrappers: map[string]string{"mv": fakeMvPlantingALink(inventory, planted)},
		})

		wantFailedInventoryWrite(t, run, "gcp", inventory, filepath.Join(run.dir, planted))
		wantMvRaceProven(t, run)

		wantFileNames(t, filepath.Join(run.outDir(), "gcp"), slices.Clone(gcpRawFiles))
	})

	t.Run("mv removed from PATH fails the write, removes the staged file and writes no inventory", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{omitTools: []string{"mv"}})

		wantExit(t, run, 5)

		if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after a rename that could not run, want no inventory written", filepath.Join(run.outDir(), "gcp.inventory.json"))
		}

		if !strings.Contains(run.stderr, filepath.Join("inventories", "gcp.inventory.json")) {
			t.Errorf("stderr = %q, want it naming %s, the inventory the rename did not write (issue #845 item 4)", run.stderr, filepath.Join("inventories", "gcp.inventory.json"))
		}

		wantNoStagedInventory(t, run.outDir(), "gcp")

		wantFileNames(t, filepath.Join(run.outDir(), "gcp"), slices.Clone(gcpRawFiles))
	})

	t.Run("a symlinked inventory is refused and its target unchanged", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, "target", "inventory.json"), "keep me\n")

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o750); err != nil {
					t.Fatalf("create the planted --out: %v", err)
				}

				plantSymlink(t, filepath.Join(dir, "inventories", "gcp.inventory.json"), filepath.Join(dir, "target", "inventory.json"))
			},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		got, err := os.ReadFile(filepath.Join(run.dir, "target", "inventory.json"))
		if err != nil {
			t.Fatalf("read the planted link's target: %v", err)
		}

		if string(got) != "keep me\n" {
			t.Errorf("the planted link's target = %q, want it unchanged: a symlinked inventory is refused before any write (auditor 3a)", got)
		}
	})

	t.Run("a successful run leaves no temporary inventory in --out", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{})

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

		if want := []string{"gcp.inventory.json"}; !slices.Equal(names, want) {
			t.Errorf("%s holds %v, want only %v: the inventory is written through a temporary file in --out and renamed into place, so no `.gcp.inventory.json.*` or `*.part` file is left behind (auditor 1)", run.outDir(), names, want)
		}

		wantNoStagedInventory(t, run.outDir(), "gcp")
	})

	t.Run("a --keep-raw run keeps its output private to the user", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{args: []string{"--keep-raw"}})

		wantExit(t, run, 0)

		raw := filepath.Join(run.outDir(), "gcp")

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

		wantMode(t, filepath.Join(run.outDir(), "gcp.inventory.json"), 0o600)
	})

	t.Run("a pre-existing empty <out>/gcp that another user could write to is refused before any CLI call", func(t *testing.T) {
		// A directory the test's own user owns is the only shape a row can plant,
		// so the not-owned half of the refusal cannot be reached without root (A1).
		// Each mode is one more way in for another local user: group and other
		// (0777), the group alone (0770) and other alone (0707), and each is
		// refused (A1, round 2).
		planted := filepath.Join("inventories", "gcp")

		for _, tc := range []struct {
			name string
			mode fs.FileMode
		}{
			{name: "group and other", mode: 0o777},
			{name: "the group alone", mode: 0o770},
			{name: "other alone", mode: 0o707},
		} {
			t.Run(tc.name, func(t *testing.T) {
				run := runGCPScript(t, scriptRunOptions{
					plant: func(t *testing.T, dir string) {
						t.Helper()

						openToOtherUsers(t, filepath.Join(dir, planted), tc.mode)
					},
				})

				wantExit(t, run, 2)
				wantNoGCloudCalls(t, run)

				wantWritableRefusal(t, run, planted)
			})
		}
	})

	t.Run("a sticky --out owned by another user is refused before any CLI call", func(t *testing.T) {
		// The shared --out check reads the owner ls -ldn reports for a sticky
		// directory, and GCP's script runs it too: another local user who owns the
		// sticky --out could rename the visitor's <out>/gcp away mid-run (M1, round 3).
		run := runGCPScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				openToOtherUsers(t, filepath.Join(dir, "inventories"), 0o777|fs.ModeSticky)
			},
			toolWrappers: map[string]string{"ls": fakeLSStickyOwnedBy("inventories", "1234")},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		wantNotYoursRefusal(t, run, "inventories")
	})

	t.Run("a --out swapped for a symlink between the check and mkdir is refused before any CLI call", func(t *testing.T) {
		// The shared --out check re-reads the path after mkdir -p, and GCP's
		// script runs it too: a --out that does not exist yet was never checked,
		// so another local user could make it a symbolic link, to a directory the
		// visitor owns, between the script's `[ -L ]` and its mkdir -p. mkdir -p
		// follows the link and succeeds, and ls -ldn lists a link's own mode
		// string, which begins with l, not the directory's, while `[ -O ]`
		// follows the link too, so the re-check has to refuse the link itself,
		// before any CLI call (S1).
		run := runGCPScript(t, scriptRunOptions{
			toolWrappers: map[string]string{"mkdir": fakeMkdirPlantingALinkAt("inventories", "inventories-target")},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		wantLinkRefusal(t, run, "inventories")
	})

	t.Run("a pre-existing --out whose mode ls -ldn cannot read is refused before any CLI call", func(t *testing.T) {
		// ls -ldn is how the shared --out check reads a path's mode, so a call that
		// fails leaves it no way to tell whether another local user could write
		// there: GCP's script refuses the --out rather than going on (S5).
		run := runGCPScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSFailingMode("inventories")},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		wantUnreadableRefusal(t, run, "mode", "ls -ldn", "inventories")
	})

	t.Run("a pre-existing --out whose ACL ls -lde cannot read is refused before any CLI call", func(t *testing.T) {
		// macOS marks an ACL with @ after the mode bits and keeps its entries out
		// of the mode line, so only ls -lde tells an attribute from an ACL: an
		// -lde that fails leaves GCP's script unable to tell, and it refuses the
		// --out rather than going on (S5).
		run := runGCPScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories"), 0o700); err != nil {
					t.Fatalf("plant the pre-existing --out: %v", err)
				}
			},
			toolWrappers: map[string]string{"ls": fakeLSClaimingMacACLFailingExtended("inventories")},
		})

		wantExit(t, run, 2)
		wantNoGCloudCalls(t, run)

		wantUnreadableRefusal(t, run, "ACL", "ls -lde", "inventories")
	})

	t.Run("a link planted at a raw file's path fails that step and leaves its target unchanged", func(t *testing.T) {
		// The steps run with noclobber, so no `>` opens a file that already exists:
		// a link planted at the path of a file a step writes with `>` fails that step
		// instead of writing through the link and over the file it names (A1).
		//
		// The sign-in reads the project before the first step, with <out>/gcp already
		// made, so the fake plants the link there, at step_1's own file. The canary
		// holds `[]`, a value the program reads as nothing, so the build still
		// succeeds and the run reports the failed step (exit 1).
		const canary = "canary.json"

		run := runGCPScript(t, scriptRunOptions{
			env: map[string]string{
				"SHIFT2EU_FAKE_GCLOUD_SYMLINK_KEY":  "projects describe",
				"SHIFT2EU_FAKE_GCLOUD_SYMLINK_PATH": filepath.Join("inventories", "gcp", "assets.json"),
				// Relative to the link's own directory, --out/gcp.
				"SHIFT2EU_FAKE_GCLOUD_SYMLINK_TARGET": "../../" + canary,
			},
			plant: func(t *testing.T, dir string) {
				t.Helper()

				writePlantedFile(t, filepath.Join(dir, canary), "[]\n")
			},
		})

		wantExit(t, run, 1)

		summary := summaryAfterBuilding(t, run.stderr)

		if !strings.Contains(summary, "Keep only the one label") {
			t.Errorf("the end-of-run summary does not name the step that writes assets.json as a failed step, want it listed: the link planted at its path made step_1's `>` fail, and a step never writes through a link (A1)\nsummary = %q", summary)
		}

		got, err := os.ReadFile(filepath.Join(run.dir, canary))
		if err != nil {
			t.Fatalf("read the planted canary: %v", err)
		}

		if string(got) != "[]\n" {
			t.Errorf("the planted canary = %q, want it unchanged: a step's `>` follows a link planted at the file it writes, so with noclobber it fails instead of writing through it (A1)", got)
		}
	})

	t.Run("a pre-existing empty <out>/gcp is accepted", func(t *testing.T) {
		run := runGCPScript(t, scriptRunOptions{
			plant: func(t *testing.T, dir string) {
				t.Helper()

				if err := os.MkdirAll(filepath.Join(dir, "inventories", "gcp"), 0o750); err != nil {
					t.Fatalf("plant the empty <out>/gcp: %v", err)
				}
			},
		})

		wantExit(t, run, 0)

		if _, err := os.Stat(filepath.Join(run.outDir(), "gcp.inventory.json")); err != nil {
			t.Errorf("the run wrote no inventory into an existing empty <out>/gcp (%v), want the refusal to hold only a directory that is not empty", err)
		}

		if info, err := os.Stat(filepath.Join(run.outDir(), "gcp")); err != nil || !info.IsDir() {
			t.Errorf("<out>/gcp is gone after the run (%v), want the directory the run did not create kept (PRD #828, --out and the clean-up)", err)
		}

		// The run removed no file, so its message says so whole: the earlier
		// directory is kept with what the run wrote into it, and the message names
		// it rather than leaving an empty list or a dangling ':' (issue #845 item 7).
		wantNothingRemovedSaid(t, run, filepath.Join("inventories", "gcp"))
	})

	t.Run("SIGINT at the rename removes the staged inventory and the directory the run created, and leaves its sibling", func(t *testing.T) {
		run := startGCPScript(t, scriptRunOptions{holdAtRename: true})

		stopScriptAndHoldCleanUp(t, run, "gcp", func(t *testing.T) {
			t.Helper()

			assertCallsAllowed(t, readFakeGCloudCalls(t, run.callsLog))
		})
	})

	t.Run("SIGINT during a collect call removes the directory the run created and leaves its sibling", func(t *testing.T) {
		// The trap reaches the signal with no staged inventory at all, which the row
		// above never does: this run holds at its first collect call, with the raw
		// directory made and nothing staged (N-b).
		run := startGCPScript(t, scriptRunOptions{})

		stopScriptAndHoldCleanUp(t, run, "gcp", func(t *testing.T) {
			t.Helper()

			assertCallsAllowed(t, readFakeGCloudCalls(t, run.callsLog))
		})
	})
}

// startGCPScript starts a run that holds, so the test can signal the script's
// own pid: at one collect call while the fake blocks, or, with holdAtRename, at
// the moment the inventory is renamed, with the staged file in --out.
func startGCPScript(t *testing.T, options scriptRunOptions) *signalledRun {
	t.Helper()

	dir := t.TempDir()

	options.dir = dir

	if options.holdAtRename {
		options.toolWrappers = withToolWrapper(options.toolWrappers, "mv",
			fakeMvHoldingTheRename(filepath.Join(dir, renameArgsFile), filepath.Join(dir, renameReleaseFile)))
	}

	bin := writeFakeGCloud(t, options)

	started := filepath.Join(dir, "fake-started")
	release := filepath.Join(dir, "fake-release")
	hold := []string{
		"SHIFT2EU_FAKE_GCLOUD_HOLD_KEY=compute disks list",
		"SHIFT2EU_FAKE_GCLOUD_HOLD_STARTED=" + started,
		"SHIFT2EU_FAKE_GCLOUD_HOLD_RELEASE=" + release,
	}

	if options.holdAtRename {
		started = filepath.Join(dir, renameArgsFile)
		release = filepath.Join(dir, renameReleaseFile)
		hold = nil
	}

	writePlantedFile(t, filepath.Join(dir, "inventories", "keep.txt"), "keep me\n")

	ctx, cancel := context.WithTimeout(t.Context(), scriptRunTimeout)

	cmd := exec.CommandContext(ctx, "bash", gcpInventoryScriptAbs(t))
	cmd.Dir = dir
	cmd.Env = append(gcpScriptEnv(t, bin, dir, options.env), hold...)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start the GCP inventory script: %v", err)
	}

	run := &signalledRun{
		cmd:      cmd,
		cancel:   cancel,
		dir:      dir,
		raw:      filepath.Join(dir, "inventories", "gcp"),
		callsLog: filepath.Join(dir, "gcloud-calls.log"),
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

// runGCPScript runs the GCP script with the fake gcloud and returns what it did.
func runGCPScript(t *testing.T, options scriptRunOptions) gcpRun {
	t.Helper()

	dir := options.dir
	if dir == "" {
		dir = t.TempDir()
	}

	if options.plant != nil {
		options.plant(t, dir)
	}

	bin := writeFakeGCloud(t, options)

	// A symlink planted inside the raw directory of the run, for the clean-up
	// row: the run creates the directory before the call, so the path is known
	// now and the fake plants the link when it answers.
	if options.symlinkKey != "" {
		options.env = withEnv(options.env,
			"SHIFT2EU_FAKE_GCLOUD_SYMLINK_KEY", options.symlinkKey,
			"SHIFT2EU_FAKE_GCLOUD_SYMLINK_PATH", filepath.Join(dir, "inventories", "gcp", "planted-link.json"),
			"SHIFT2EU_FAKE_GCLOUD_SYMLINK_TARGET", filepath.Join(dir, options.symlinkTarget))
	}

	// A call whose answer the fake prints instead of its fixture, for the build
	// that cannot run the program: the row that overrides one answer with
	// something that is not JSON, and the rows that answer the listing with none
	// of a service's assets or with no bytes at all.
	if options.overrideKey != "" {
		options.env = withEnv(options.env,
			"SHIFT2EU_FAKE_GCLOUD_OVERRIDE_KEY", options.overrideKey,
			"SHIFT2EU_FAKE_GCLOUD_OVERRIDE_STDOUT", options.overrideStdout)

		if options.overrideFile != "" {
			options.env = withEnv(options.env,
				"SHIFT2EU_FAKE_GCLOUD_OVERRIDE_FILE", options.overrideFile)
		}
	}

	// A second call the fake answers itself, so one row can override both the
	// asset listing and a call whose answer the run reads against it (issue #871).
	if options.overrideKey2 != "" {
		options.env = withEnv(options.env,
			"SHIFT2EU_FAKE_GCLOUD_OVERRIDE_KEY_2", options.overrideKey2,
			"SHIFT2EU_FAKE_GCLOUD_OVERRIDE_STDOUT_2", options.override2Stdout)
	}

	ctx, cancel := context.WithTimeout(t.Context(), scriptRunTimeout)
	defer cancel()

	args := append([]string{gcpInventoryScriptAbs(t)}, options.args...)

	cmd := exec.CommandContext(ctx, "bash", args...)
	cmd.Dir = dir
	cmd.Env = gcpScriptEnv(t, bin, dir, options.env)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	run := gcpRun{
		scriptRunOutcome: scriptRunOutcome{
			stdout: stdout.String(),
			stderr: stderr.String(),
			exit:   exitStatus(t, err),
			dir:    dir,
		},
		gcloudCalls: readFakeGCloudCalls(t, filepath.Join(dir, "gcloud-calls.log")),
	}

	assertCallsAllowed(t, run.gcloudCalls)
	assertNoCanaryInRun(t, run.dir)

	if strings.Contains(run.stdout, scriptCanarySecret) || strings.Contains(run.stderr, scriptCanarySecret) {
		t.Errorf("the run printed the fake credential the fake's environment holds, want no output to hold it (CLAUDE.md rule 3): the script never prints a credential, a token or the environment")
	}

	return run
}

// writeFakeGCloud writes the fake gcloud into a bin directory of its own and
// returns that directory. The fake's log, response table and fixtures are
// absolute.
func writeFakeGCloud(t *testing.T, options scriptRunOptions) string {
	t.Helper()

	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatalf("create the fake's PATH directory: %v", err)
	}

	omitted := map[string]bool{}

	for _, tool := range options.omitTools {
		omitted[tool] = true
	}

	for _, tool := range gcpScriptTools {
		if omitted[tool] || (options.noGCloud && tool == "gcloud") {
			continue
		}

		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("%s is not on PATH; the GCP inventory script and its fake need it: %v", tool, err)
		}

		if body, ok := options.toolWrappers[tool]; ok {
			writeToolWrapper(t, filepath.Join(bin, tool), path, body)

			continue
		}

		plantSymlink(t, filepath.Join(bin, tool), path)
	}

	if options.noGCloud {
		return bin
	}

	fake := filepath.Join(bin, "gcloud")
	if err := os.WriteFile(fake, []byte(fakeGCloudScript), 0o755); err != nil { //nolint:gosec // a test fake run by the test, not user input
		t.Fatalf("write the fake gcloud: %v", err)
	}

	return bin
}

// gcpScriptEnv returns a run's environment: a PATH of the fake's bin directory,
// a temporary HOME, the fake's log, table and fixtures, the canary credential
// and the row's own entries. It inherits nothing, so no real GCP setting of the
// machine reaches a run.
func gcpScriptEnv(t *testing.T, bin, dir string, extra map[string]string) []string {
	t.Helper()

	table, err := filepath.Abs(filepath.Join(inventoryScriptsGCPDir, "responses.tsv"))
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
		"SHIFT2EU_FAKE_GCLOUD_LOG=" + filepath.Join(dir, "gcloud-calls.log"),
		"SHIFT2EU_FAKE_GCLOUD_TABLE=" + table,
		"SHIFT2EU_FAKE_GCLOUD_FIXTURES=" + fixtures,
		// The fake credential the fake's environment holds: no run may print it
		// (CLAUDE.md rule 3). It is the canary the test looks for.
		"CLOUDSDK_AUTH_ACCESS_TOKEN=" + scriptCanarySecret,
	}, extras...)
}

// readFakeGCloudCalls reads the fake's log: one `call` line, then one `arg` line
// per argument. A missing log is a run that made no call. Every line has to be
// one of those two, tab-separated, and an `arg` line has to follow a `call`
// line: a line the fake writes any other way is a call the rows would not see,
// so it fails here rather than leaving a row to pass over an empty list.
func readFakeGCloudCalls(t *testing.T, path string) []gcpCall {
	t.Helper()

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		t.Fatalf("read the fake's call log: %v", err)
	}

	return parseFakeCallLog(t, "gcloud", string(data), func(call *gcpCall, arg string) {
		call.args = append(call.args, arg)
	})
}

// TestFakeCallLogKeepsTheArgumentsTheFakeWasGiven pins the log format the fakes
// write and the parser reads: an argument the guide passes over several lines is
// one `arg` line, its newline written as \n and its backslash twice, and the
// parser puts back the argument the fake was given. A row that compares an
// argument (the read-only allow list does) would read a value cut short at the
// first line otherwise, and no row would see it.
func TestFakeCallLogKeepsTheArgumentsTheFakeWasGiven(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		line string
		want string
	}{
		{name: "an argument of one line", line: "arg\t--query", want: "--query"},
		{
			name: "a newline written as \\n",
			line: "arg\tresources\\n| where type =~ 'x'",
			want: "resources\n| where type =~ 'x'",
		},
		{name: "a backslash written twice", line: "arg\tC:\\\\dir", want: "C:\\dir"},
		{name: "a backslash before an n, written twice", line: "arg\tback\\\\nslash", want: "back\\nslash"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			calls := parseFakeCallLog(t, "gcloud", "call\t\n"+tc.line+"\n", func(call *gcpCall, arg string) {
				call.args = append(call.args, arg)
			})

			if len(calls) != 1 || len(calls[0].args) != 1 {
				t.Fatalf("the log %q reads as %d calls with %v arguments, want one call with one argument",
					tc.line, len(calls), calls)
			}

			if got := calls[0].args[0]; got != tc.want {
				t.Errorf("the logged argument %q reads as %q, want %q: the argument the fake was given, whole",
					tc.line, got, tc.want)
			}
		})
	}
}

// readGCPInventory reads the inventory a run wrote and fails when it wrote none.
func readGCPInventory(t *testing.T, run gcpRun) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(run.outDir(), "gcp.inventory.json"))
	if err != nil {
		t.Fatalf("read the run's inventory: %v\nstdout = %q\nstderr = %q", err, run.stdout, run.stderr)
	}

	return data
}

// buildGCPGuideInventory builds the inventory as the guide's Build command does:
// `jq -n -f docs/guide/inventory/gcp.jq <out>/gcp/*.json`, sorted as the shell's
// glob sorts it.
func buildGCPGuideInventory(t *testing.T, jq, rawDir string) []byte {
	t.Helper()

	inputs, err := filepath.Glob(filepath.Join(rawDir, "*.json"))
	if err != nil {
		t.Fatalf("glob the run's raw output: %v", err)
	}

	if len(inputs) == 0 {
		t.Fatalf("the run kept no raw output under %s, want the guide's Build command to read it", rawDir)
	}

	slices.Sort(inputs)

	return runJQ(t, jq, "gcp", inputs)
}

// wantNoGCloudCalls holds a run to making no gcloud call at all: the fake's log
// does not exist or holds none.
func wantNoGCloudCalls(t *testing.T, run gcpRun) {
	t.Helper()

	if len(run.gcloudCalls) > 0 {
		t.Errorf("the run made CLI calls before it stopped, want none\ncalls = %v", callStrings(run.gcloudCalls))
	}
}

// wantNoCollectCall holds a run to reaching none of the guide's first collect
// calls: a run that stops on an empty project or a failed sign-in collects
// nothing.
func wantNoCollectCall(t *testing.T, run gcpRun) {
	t.Helper()

	for _, path := range gcpFirstCollectCalls {
		if hasCall(run.gcloudCalls, path) {
			t.Errorf("the run made `gcloud %s`, want it stopped before any collect call\ncalls = %v", path, callStrings(run.gcloudCalls))
		}
	}
}

// gcpFailureEnv returns the environment of a row that fails one call, key fail,
// with the answer gcloud prints for it: the fixture under
// testdata/inventory-scripts/gcp/failures holds that answer whole, so the script
// reads the error block gcloud prints and not a line the fake invented, and the
// fake exits with gcloud's own status on these errors, 1 (issue #871).
func gcpFailureEnv(t *testing.T, fail, answer string) map[string]string {
	t.Helper()

	path, err := filepath.Abs(filepath.Join(inventoryScriptsGCPDir, "failures", answer))
	if err != nil {
		t.Fatalf("resolve the answer fixture %s: %v", answer, err)
	}

	return map[string]string{
		"SHIFT2EU_FAKE_GCLOUD_FAIL":             fail,
		"SHIFT2EU_FAKE_GCLOUD_FAIL_STDERR_FILE": path,
		"SHIFT2EU_FAKE_GCLOUD_FAIL_STATUS":      "1",
	}
}

// gcpAssetListingWithout returns the shared Cloud Asset listing, the assets of
// these services left out, as the one line of JSON the fake's override hook
// prints for a call: a project where an API was never enabled holds none of that
// API's assets, so the run's asset listing answers none of them and the step
// whose API is off collected nothing (issue #871, review round). The shared
// listing is the one the response table answers with, read here rather than
// copied, so a row's variant differs from it in the dropped assets alone.
func gcpAssetListingWithout(t *testing.T, services ...string) string {
	t.Helper()

	return gcpAssetListingFiltered(t,
		"the assets of the services "+strings.Join(services, ", "),
		func(assetType string) bool {
			service := assetType

			if at := strings.Index(service, "/"); at >= 0 {
				service = service[:at]
			}

			return slices.Contains(services, service)
		})
}

// gcpAssetListingWithoutTypes returns the shared listing without the assets of
// these types, the service's other assets kept: the row that pins the check's
// level, the whole service's assets and never the one type the answer's step
// lists (issue #871).
func gcpAssetListingWithoutTypes(t *testing.T, types ...string) string {
	t.Helper()

	return gcpAssetListingFiltered(t,
		"the assets of the types "+strings.Join(types, ", "),
		func(assetType string) bool { return slices.Contains(types, assetType) })
}

// gcpAssetListingFiltered returns the shared Cloud Asset listing, the assets
// drop selects left out, as the one line of JSON the fake's override hook prints
// for a call, what names the dropped assets in a failure: the listing is the one
// the response table answers with, read here rather than copied, so a row's
// variant differs from it in the dropped assets alone.
func gcpAssetListingFiltered(t *testing.T, dropped string, drop func(assetType string) bool) string {
	t.Helper()

	assets := gcpSharedAssets(t)

	kept := make([]map[string]any, 0, len(assets))
	count := 0

	for _, asset := range assets {
		assetType, _ := asset["assetType"].(string)

		if drop(assetType) {
			count++

			continue
		}

		kept = append(kept, asset)
	}

	// A variant that dropped nothing would leave its row passing over a listing
	// that still holds the service, so the check the row pins would never run.
	if count == 0 {
		t.Fatalf("the shared asset listing %s holds no asset of %s, want at least one: the row's answer holds none of them", gcpSharedAssetListing, dropped)
	}

	listing, err := json.Marshal(kept)
	if err != nil {
		t.Fatalf("encode the asset listing without %s: %v", dropped, err)
	}

	return string(listing)
}

// gcpWantNoAssetsOf holds the shared Cloud Asset listing to naming no asset of
// these services: a row that answers the listing without one service's assets
// anyway wants the service its answer names absent from it too, so the step it
// fails can fail on the answer's service alone (issue #871).
func gcpWantNoAssetsOf(t *testing.T, services ...string) {
	t.Helper()

	for _, asset := range gcpSharedAssets(t) {
		assetType, _ := asset["assetType"].(string)

		service := assetType
		if at := strings.Index(service, "/"); at >= 0 {
			service = service[:at]
		}

		if slices.Contains(services, service) {
			t.Fatalf("the shared asset listing holds the asset %s, want no asset of %s: the row's step must fail on the answer's service alone (issue #871)",
				assetType, strings.Join(services, ", "))
		}
	}
}

// gcpSharedAssets returns the shared Cloud Asset listing, the one the response
// table answers the run with, decoded: the rows' variants are read from it so a
// variant differs from it in the dropped assets alone.
func gcpSharedAssets(t *testing.T) []map[string]any {
	t.Helper()

	data, err := os.ReadFile(gcpSharedAssetListing)
	if err != nil {
		t.Fatalf("read the shared asset listing %s: %v", gcpSharedAssetListing, err)
	}

	var assets []map[string]any
	if err := json.Unmarshal(data, &assets); err != nil {
		t.Fatalf("decode the shared asset listing %s: %v", gcpSharedAssetListing, err)
	}

	return assets
}

// gcpFixture returns the absolute path of a file in the GCP fake's fixtures
// directory: the answer the fake prints for a row that names a file instead of a
// line, such as one of no bytes at all.
func gcpFixture(t *testing.T, name string) string {
	t.Helper()

	path, err := filepath.Abs(filepath.Join(inventoryScriptsGCPDir, "fixtures", name))
	if err != nil {
		t.Fatalf("resolve the fixture %s: %v", name, err)
	}

	return path
}

// gcpNoteLines returns the lines of a run's stderr that say a step collected
// nothing: the one line a step whose API is not enabled is reported with.
func gcpNoteLines(stderr string) []string {
	var lines []string

	for _, line := range strings.Split(stderr, "\n") {
		if strings.Contains(line, "none collected") {
			lines = append(lines, line)
		}
	}

	return lines
}

// wantNoteLines holds a run to reporting these steps, and no other, one line
// each in this order: `<step>: the <service> API is not enabled in <project>:
// none collected`. A step whose API is not enabled is reported that way, never
// failed or warned (issue #871).
func wantNoteLines(t *testing.T, stderr string, steps []string, service string) {
	t.Helper()

	want := make([]string, 0, len(steps))
	for _, step := range steps {
		want = append(want, fmt.Sprintf("%s: the %s API is not enabled in %s: none collected", step, service, gcpProject))
	}

	got := gcpNoteLines(stderr)
	if len(got) != len(want) {
		t.Errorf("stderr holds %d lines saying a step collected nothing (%q), want exactly one per step whose API is not enabled, %d (%q): such a step is reported as none collected, not failed (issue #871)\nstderr = %q",
			len(got), got, len(want), want, stderr)

		return
	}

	for i := range want {
		if !strings.HasSuffix(got[i], want[i]) {
			t.Errorf("the note line %d is %q, want it to end %q: one line per step, in the order the steps run, naming the service the answer's metadata names (issue #871)\nstderr = %q",
				i+1, got[i], want[i], stderr)
		}
	}
}

// capabilityGap is a resource the run must keep, with the capabilities only the
// steps whose API is not enabled give it.
type capabilityGap struct {
	// id is the resource the inventory must hold.
	id string
	// capabilities are the capabilities it must not hold.
	capabilities []string
}

// wantResourcesWithoutCapabilities holds each of these resources to holding
// none of its capabilities: only the steps whose API is not enabled give them.
func wantResourcesWithoutCapabilities(t *testing.T, doc inventoryDoc, gaps []capabilityGap) {
	t.Helper()

	for _, gap := range gaps {
		wantResourceWithoutCapabilities(t, doc, gap.id, gap.capabilities)
	}
}

// wantResourcesWithoutSize holds each of these resources to holding no size:
// only the steps whose API is not enabled give them one.
func wantResourcesWithoutSize(t *testing.T, doc inventoryDoc, ids []string) {
	t.Helper()

	for _, id := range ids {
		resource, ok := findResource(doc, id)
		if !ok {
			t.Errorf("the inventory holds no resource %q, want it kept: the asset listing names it, and that listing is another API's answer\nresources = %v",
				id, inventoryCategories(doc))

			continue
		}

		if resource.Size != nil {
			t.Errorf("the resource %q holds the size %+v, want none: only the steps whose API is not enabled give it one\nresource = %+v",
				id, *resource.Size, resource)
		}
	}
}

// wantNoFileInRunDir holds a run to creating no file of this name anywhere in
// its working directory: an answer's service value is text from the network, and
// a run that treated it as a command would run the substitution it holds (issue
// #871).
func wantNoFileInRunDir(t *testing.T, dir, name string) {
	t.Helper()

	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.Name() == name {
			t.Errorf("the run created %s, want no file of that name anywhere in %s: the answer's service value is text from the network, never a command (issue #871)",
				path, dir)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("walk the run's working directory %s: %v", dir, err)
	}
}

// wantNoCategory holds an inventory to holding no resource of these categories:
// they are what the step whose API is not enabled would have collected.
func wantNoCategory(t *testing.T, doc inventoryDoc, step string, categories []string) {
	t.Helper()

	for _, resource := range doc.Resources {
		if slices.Contains(categories, resource.Category) {
			t.Errorf("the inventory holds the resource %q with the category %q, want none of %v: %s collected nothing, so the inventory holds no resource of that type\nresource = %+v",
				resource.ID, resource.Category, categories, step, resource)
		}
	}
}

// wantResourceWithoutCapabilities holds the resource id to holding none of these
// capabilities: only the step whose API is not enabled gives it those.
func wantResourceWithoutCapabilities(t *testing.T, doc inventoryDoc, id string, capabilities []string) {
	t.Helper()

	if id == "" {
		return
	}

	for _, resource := range doc.Resources {
		if resource.ID != id {
			continue
		}

		for _, capability := range capabilities {
			if slices.Contains(resource.Capabilities, capability) {
				t.Errorf("the resource %q holds the capability %q, want none of %v: only the step that collected nothing gives it those\nresource = %+v",
					id, capability, capabilities, resource)
			}
		}

		return
	}

	t.Errorf("the inventory holds no resource %q, want it kept: the asset listing names it, and that listing is another API's answer\nresources = %v",
		id, inventoryCategories(doc))
}

// wantCategoryPresent holds an inventory to holding these categories: what the
// run collected outside the step that collected nothing is still there.
func wantCategoryPresent(t *testing.T, doc inventoryDoc, categories []string) {
	t.Helper()

	categories = slices.Clone(categories)
	sort.Strings(categories)

	got := make(map[string]bool, len(doc.Resources))
	for _, resource := range doc.Resources {
		got[resource.Category] = true
	}

	for _, category := range categories {
		if !got[category] {
			t.Errorf("the inventory holds no resource of the category %q, want one: only the step that collected nothing is missing from it\ncategories = %v",
				category, inventoryCategories(doc))
		}
	}
}

// inventoryCategories returns the inventory's categories, once each and sorted,
// for the messages that show what the run wrote instead.
func inventoryCategories(doc inventoryDoc) []string {
	var categories []string

	for _, resource := range doc.Resources {
		if !slices.Contains(categories, resource.Category) {
			categories = append(categories, resource.Category)
		}
	}

	sort.Strings(categories)

	return categories
}

// wantStepNotInSummary holds the end-of-run summary to naming no step: one that
// collected nothing is neither failed nor warned.
func wantStepNotInSummary(t *testing.T, stderr, step string) {
	t.Helper()

	summary := summaryAfterBuilding(t, stderr)

	if strings.Contains(summary, step) {
		t.Errorf("the end-of-run summary names %s, want it in neither the failed nor the warned list: the step is reported, not failed (issue #871)\nsummary = %q",
			step, summary)
	}
}

// wantStepInFailedSummary holds the end-of-run failed list to naming step: every
// other failure still fails the step.
func wantStepInFailedSummary(t *testing.T, stderr, step string) {
	t.Helper()

	summary := summaryAfterBuilding(t, stderr)

	const failed = "these steps failed"

	at := strings.Index(summary, failed)
	if at < 0 {
		t.Errorf("the end-of-run summary holds no %q line, want the step %s named in its failed list\nsummary = %q", failed, step, summary)

		return
	}

	if !strings.Contains(summary[at:], step) {
		t.Errorf("the end-of-run failed list does not name %s, want an answer that is no disabled API to fail the step as every other failure does\nsummary = %q",
			step, summary)
	}
}

// wantEveryCallNamesProject holds every call of a run to the project the run
// chose: each call that takes one passes it as --project, and the sign-in check
// names it as its argument, so no call falls back to the CLI's current project
// (PRD #828 decision 12). The current-project read itself names none.
func wantEveryCallNamesProject(t *testing.T, calls []gcpCall, project string) {
	t.Helper()

	for _, call := range calls {
		if strings.HasPrefix(call.String(), "config get-value project") {
			continue
		}

		// --project=<p> is how the guide passes it to most calls; the asset listing
		// names it inside --scope, and the sign-in check names it as its argument,
		// so an argument that holds the project's name counts too.
		named := slices.Contains(call.args, "--project="+project)

		for _, arg := range call.args {
			if strings.Contains(arg, project) {
				named = true
			}
		}

		if named {
			continue
		}

		t.Errorf("`gcloud %s` does not name the project %q the run chose, want every call that takes one to pass it, so no call falls back to the CLI's current project (PRD #828 decision 12)",
			call.String(), project)
	}
}

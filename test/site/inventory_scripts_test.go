package site_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// This file holds the checks of the inventory scripts' generation (PRD #828,
// milestone 1 for AWS and milestone 2 for GCP): each committed script is what
// ci/inventoryscripts writes from the guide and the source's jq program today,
// the generator refuses a guide or a program whose shape it no longer holds, and
// every committed script keeps to the bash 3.2 the guide supports (decision 14).
// The scripts run in test/e2e's fake-CLI tests; here they are read.

const (
	// inventoryScriptGenerator is the program that writes the scripts, run as
	// `go run ./ci/inventoryscripts` from the module root.
	inventoryScriptGenerator = "./ci/inventoryscripts"

	// awsInventoryScript is the AWS script, relative to the module root: the one
	// milestone 1 commits.
	awsInventoryScript = guideProgramsDirectory + "shift2eu-inventory-aws.sh"

	// gcpInventoryScript is the GCP script, relative to the module root: the one
	// milestone 2 commits.
	gcpInventoryScript = guideProgramsDirectory + "shift2eu-inventory-gcp.sh"

	// azureInventoryScript is the Azure script, relative to the module root: the
	// one milestone 2 commits.
	azureInventoryScript = guideProgramsDirectory + "shift2eu-inventory-azure.sh"

	// jqProgramDelimiter is the quoted heredoc's delimiter, decision 2's
	// embedding: the generator refuses a program that holds its line.
	jqProgramDelimiter = "SHIFT2EU_JQ_PROGRAM"

	// generatorTimeout bounds one generator run, so a generator that hangs fails
	// the check instead of the package.
	generatorTimeout = 2 * time.Minute
)

// TestInventoryScriptsAreCurrent runs the generator on a copy of the guide and
// the programs, so a script the repository has not committed yet is written
// nowhere near it, and holds the committed script to the bytes the generator
// writes now. A guide or a program that changed the script without the script
// changing fails here, naming `make inventory-scripts`.
// inventoryScript is one committed script and the source it is generated from:
// the guide's two sections and the source's jq program, both keyed by the
// source's name (PRD #828, The scripts).
type inventoryScript struct {
	// path is the script, relative to the module root.
	path string
	// source is the guide's key for the source: its two headings and its jq
	// program are named by it.
	source string
}

// program returns the source's jq program, relative to the module root.
func (s inventoryScript) program() string {
	return guideProgramsDirectory + s.source + ".jq"
}

// inventoryScripts are the scripts the generator writes, one per source.
var inventoryScripts = []inventoryScript{
	{path: awsInventoryScript, source: "aws"},
	{path: gcpInventoryScript, source: "gcp"},
	{path: azureInventoryScript, source: "azure"},
}

// TestInventoryScriptsAreCurrent runs the generator on a copy of the guide and
// the programs, so a script the repository has not committed yet is written
// nowhere near it, and holds each committed script to the bytes the generator
// writes now. A guide or a program that changed a script without the script
// changing fails here, naming `make inventory-scripts`.
func TestInventoryScriptsAreCurrent(t *testing.T) {
	t.Parallel()

	root := copyGuideAndPrograms(t)
	generateInventoryScripts(t, root)

	for _, script := range inventoryScripts {
		t.Run(script.source, func(t *testing.T) {
			t.Parallel()

			generated := filepath.Join(root, filepath.FromSlash(script.path))

			info, err := os.Stat(generated)
			if err != nil {
				t.Fatalf("the generator wrote no %s (%v): `make inventory-scripts` writes the script from %s and %s",
					script.path, err, inventoryGuidePath, script.program())
			}

			if mode := info.Mode().Perm(); mode != 0o755 {
				t.Errorf("the generator writes %s with mode %04o, want 0755: a visitor downloads and runs it, so it has to be executable",
					script.path, mode)
			}

			got, err := os.ReadFile(generated)
			if err != nil {
				t.Fatalf("read the generated %s: %v", script.path, err)
			}

			committed, err := os.ReadFile(filepath.Join(theRepositoryRoot(t), filepath.FromSlash(script.path)))
			if err != nil {
				t.Fatalf("read the committed %s: %v: `make inventory-scripts` generates it from %s and %s",
					script.path, err, inventoryGuidePath, script.program())
			}

			if !bytes.Equal(committed, got) {
				t.Errorf("%s is not what the generator writes from %s and %s now: run `make inventory-scripts` and commit the result\n%s",
					script.path, inventoryGuidePath, script.program(), firstLineDifference(committed, got))
			}
		})
	}
}

// TestInventoryGuideAzureCallsNameTheSubscription pins PRD #828 decision 10 for
// the guide's *Collect from Azure* section: every az call there that takes a
// subscription passes --subscription "$subscription", so the script's run and a
// reader's run both read one subscription, never the CLI's current one mixed
// with the option's. Before milestone 2 the guide passed the flag to the
// Resource Graph query alone. The calls that take no subscription are exempt,
// each listed with its reason, and an exemption that names the subscription
// another way has to keep doing so, so the list is no hole. The section is read
// as a reader copies it: a command wrapped over several lines with a trailing \
// or a pipe is one call.
func TestInventoryGuideAzureCallsNameTheSubscription(t *testing.T) {
	t.Parallel()

	// exempt are the az command paths of the section that take no --subscription
	// flag, each with its reason and, where the call names the subscription
	// another way, the text it has to keep carrying.
	exempt := []azExemption{
		{path: "account show", reason: "the sign-in read of the CLI's account, which takes no subscription flag"},
		{path: "extension show", reason: "the script's own local check that the resource-graph extension is installed, which takes no subscription flag and which the guide's section does not run", scriptOnly: true},
		{path: "graph query", reason: "the Resource Graph query scopes itself with --subscriptions", carries: `--subscriptions "$subscription"`},
		{path: "rest", reason: "az rest names the subscription in the resource ID of its URL, and takes no --subscription", carries: "https://management.azure.com${id}"},
	}

	const (
		separate = `--subscription "$subscription"`
		attached = `--subscription="$subscription"`
	)

	var (
		need  int
		seen  = make(map[string]bool, len(exempt))
		lines = azureCollectCalls(t)
	)

	for _, line := range lines {
		for _, call := range azInvocations(line) {
			seen[call.path] = true

			if rule, ok := exemptAzCall(exempt, call.path); ok {
				if rule.carries != "" && !strings.Contains(line, rule.carries) {
					t.Errorf("the guide's `az %s` no longer holds %q, want it: %s (PRD #828 decision 10)", call.path, rule.carries, rule.reason)
				}

				continue
			}

			need++

			if !strings.Contains(line, separate) && !strings.Contains(line, attached) {
				t.Errorf("%s's `az %s` does not pass --subscription \"$subscription\", want every call of the section that takes one to, so a reader and the script read the subscription they chose, never the CLI's current one (PRD #828 decision 10)\ncommand = %q",
					inventoryGuidePath, call.path, strings.Join(strings.Fields(line), " "))
			}
		}
	}

	// The floors keep the check from passing over a scan that read nothing: the
	// section holds 11 calls that need the flag today, and every exempt path is in
	// it, so an exemption that outlived its call fails too.
	if need < 10 {
		t.Errorf("%s's *Collect from Azure* section holds %d az calls that take a subscription, want at least 10: the field scan reads every command of the section's bash block, and a splitter that finds nothing would pass every check over an empty list",
			inventoryGuidePath, need)
	}

	for _, rule := range exempt {
		if !seen[rule.path] && !rule.scriptOnly {
			t.Errorf("%s's *Collect from Azure* section holds no `az %s`, want the exempt call there: the exemption (%s) has no call it exempts (PRD #828 decision 10)",
				inventoryGuidePath, rule.path, rule.reason)
		}
	}
}

// azureCollectCalls returns the logical lines of the bash blocks under the
// guide's *Collect from Azure* heading, each command's wrapped lines joined: a
// line that ends with \, a pipe, && or || goes on with the next one.
func azureCollectCalls(t *testing.T) []string {
	t.Helper()

	heading := "### Collect from Azure"

	guide := strings.Split(string(readRepositoryFile(t, inventoryGuidePath)), "\n")

	start := slices.IndexFunc(guide, func(line string) bool { return strings.TrimSpace(line) == heading })
	if start < 0 {
		t.Fatalf("%s holds no line %q, want the section the Azure script is generated from (PRD #828 decision 10)", inventoryGuidePath, heading)
	}

	var block []string

	fenced := false

	for _, line := range guide[start+1:] {
		trimmed := strings.TrimSpace(line)

		switch {
		case !fenced && strings.HasPrefix(trimmed, "#"):
			// The next heading ends the section.
			if len(block) == 0 {
				t.Fatalf("%s holds no bash block under %q, want the commands the Azure script runs", inventoryGuidePath, heading)
			}

			return joinWrapped(block)
		case strings.HasPrefix(trimmed, "```"):
			fenced = !fenced
		case fenced:
			block = append(block, line)
		}
	}

	if len(block) == 0 {
		t.Fatalf("%s holds no bash block under %q, want the commands the Azure script runs", inventoryGuidePath, heading)
	}

	return joinWrapped(block)
}

// joinWrapped joins the lines of a block into logical lines: a line that ends
// with \, a pipe, && or || goes on with the next one.
func joinWrapped(lines []string) []string {
	var (
		joined  []string
		current []string
	)

	for _, line := range lines {
		current = append(current, line)

		trimmed := strings.TrimRight(line, " \t")

		if strings.HasSuffix(trimmed, "\\") || strings.HasSuffix(trimmed, "|") ||
			strings.HasSuffix(trimmed, "&&") || strings.HasSuffix(trimmed, "||") {
			continue
		}

		joined = append(joined, strings.Join(current, "\n"))
		current = nil
	}

	if len(current) > 0 {
		joined = append(joined, strings.Join(current, "\n"))
	}

	return joined
}

// azInvocation is one az command of the guide, named by its command path: the
// words before its first flag.
type azInvocation struct {
	path string
}

// azInvocationPattern finds an az command where a shell starts one: at the
// start of a line, after white space, or inside a substitution, a pipe, a group
// or a separator.
var azInvocationPattern = regexp.MustCompile(`(?:^|[\s$(|;&])az[ \t]+`)

// azInvocations returns the az commands of one logical line.
func azInvocations(line string) []azInvocation {
	var calls []azInvocation

	for _, at := range azInvocationPattern.FindAllStringIndex(line, -1) {
		var path []string

		for _, word := range strings.Fields(line[at[1]:]) {
			if strings.HasPrefix(word, "-") {
				break
			}

			// The command may sit inside a substitution or a quote, whose closing
			// punctuation a path never holds.
			path = append(path, strings.TrimRight(word, `")}'`))
		}

		if len(path) == 0 {
			continue
		}

		calls = append(calls, azInvocation{path: strings.Join(path, " ")})
	}

	return calls
}

// azExemption is one az command path the guide's Azure subscription rule does
// not hold, with the reason and, when the call names the subscription another
// way, the text its line has to keep carrying.
type azExemption struct {
	path   string
	reason string
	// carries, when set, is a substring the exempt call's line has to hold, so
	// the exemption cannot hide a call that stopped naming a subscription at all.
	carries string
	// scriptOnly marks a call the guide's section does not run: the script adds it
	// as one of its own reads, and the exemption is listed here so the rule reads
	// whole.
	scriptOnly bool
}

// exemptAzCall returns the exemption that holds for an az command path, and
// whether one does.
func exemptAzCall(exempt []azExemption, path string) (azExemption, bool) {
	for _, rule := range exempt {
		if rule.path == path {
			return rule, true
		}
	}

	return azExemption{}, false
}

// TestInventoryScriptGeneratorRefusesGuideChanges pins the generator's refusals
// (PRD #828 decision 3): it holds the guide's setup command and Build command
// shape, so a new variable cannot slip through unset and a Build command that
// writes elsewhere cannot ship, it refuses a jq program that holds the delimiter
// its heredoc needs, and it refuses a GCP step's gcloud call that stands outside
// command position, which the api_read wrapper could not cover, and a GCP step's
// call whose command group the wrapper's table names no API for, which would leave
// the wrapper unable to say which API a not enabled answer is about (issue #871).
// Each
// case changes one thing in a copy, and the generator has to fail, name the
// heading or the program on stderr, and write no script.
func TestInventoryScriptGeneratorRefusesGuideChanges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// change edits the guide or the program under root, failing the case when
		// the text it pins is not there to edit.
		change func(t *testing.T, root string)
		// names are the substrings the generator's stderr must hold: the heading
		// or the program the refusal names.
		names []string
	}{{
		name: "the Collect from AWS setup command gained a variable",
		change: func(t *testing.T, root string) {
			t.Helper()

			replaceInGuide(t, root,
				"export AWS_REGION=eu-central-1\nout=\"inventories/aws/$AWS_REGION\"",
				"export AWS_REGION=eu-central-1\nexport AWS_PROFILE=shop\nout=\"inventories/aws/$AWS_REGION\"")
		},
		names: []string{"Collect from AWS"},
	}, {
		name: "the Build the AWS inventory command changed its output",
		change: func(t *testing.T, root string) {
			t.Helper()

			replaceInGuide(t, root,
				"jq -n -f docs/guide/inventory/aws.jq inventories/aws/*/*.json > inventories/aws.inventory.json",
				"jq -n -f docs/guide/inventory/aws.jq inventories/aws/*/*.json > inventories/inventory.json")
		},
		names: []string{"Build the AWS inventory"},
	}, {
		name: "aws.jq holds the heredoc's delimiter",
		change: func(t *testing.T, root string) {
			t.Helper()

			program := filepath.Join(root, filepath.FromSlash(guideProgramsDirectory), "aws.jq")
			data, err := os.ReadFile(program)
			if err != nil {
				t.Fatalf("read the copied aws.jq: %v", err)
			}

			if err := os.WriteFile(program, append(data, []byte("\n"+jqProgramDelimiter+"\n")...), 0o600); err != nil { //nolint:gosec // a copy under the test's own temporary root, not user input
				t.Fatalf("write the copied aws.jq: %v", err)
			}
		},
		names: []string{"aws.jq"},
	}, {
		name: "the Collect from GCP setup command gained a variable",
		change: func(t *testing.T, root string) {
			t.Helper()

			replaceInGuide(t, root,
				"project=example-project   # your project ID\nout=inventories/gcp",
				"project=example-project   # your project ID\nout=inventories/gcp\nexport CLOUDSDK_CORE_PROJECT=example-project")
		},
		names: []string{"Collect from GCP"},
	}, {
		name: "the Build the GCP inventory command changed its output",
		change: func(t *testing.T, root string) {
			t.Helper()

			replaceInGuide(t, root,
				"jq -n -f docs/guide/inventory/gcp.jq inventories/gcp/*.json > inventories/gcp.inventory.json",
				"jq -n -f docs/guide/inventory/gcp.jq inventories/gcp/*.json > inventories/inventory.json")
		},
		names: []string{"Build the GCP inventory"},
	}, {
		name: "gcp.jq holds the heredoc's delimiter",
		change: func(t *testing.T, root string) {
			t.Helper()

			program := filepath.Join(root, filepath.FromSlash(guideProgramsDirectory), "gcp.jq")
			data, err := os.ReadFile(program)
			if err != nil {
				t.Fatalf("read the copied gcp.jq: %v", err)
			}

			if err := os.WriteFile(program, append(data, []byte("\n"+jqProgramDelimiter+"\n")...), 0o600); err != nil { //nolint:gosec // a copy under the test's own temporary root, not user input
				t.Fatalf("write the copied gcp.jq: %v", err)
			}
		},
		names: []string{"gcp.jq"},
	}, {
		// A call a wrapper could not cover: the generator routes a GCP step's every
		// gcloud call through api_read (issue #871), and a word that is no command
		// position — here the program xargs runs — is no call it can wrap, so the
		// generator refuses it rather than ship a script whose failures stay
		// failures.
		name: "a Collect from GCP step pipes a command into gcloud",
		change: func(t *testing.T, root string) {
			t.Helper()

			replaceInGuide(t, root,
				"# Load balancers: global and every region's, each list by default.\ngcloud compute url-maps list ",
				"# Load balancers: global and every region's, each list by default.\nprintf '%s\\n' url-maps | xargs gcloud compute url-maps list ")
		},
		names: []string{"Load balancers: global and every region's, each list by default."},
	}, {
		// A group the wrapper's table names no API for: api_read names the API a
		// call needs before the CLI, so a step that calls a group the table does not
		// know would leave the wrapper unable to say which API a not enabled answer
		// is about. The generator refuses it rather than ship a call it cannot wrap
		// (issue #871).
		name: "a Collect from GCP step calls a group the wrapper names no API for",
		change: func(t *testing.T, root string) {
			t.Helper()

			replaceInGuide(t, root,
				"# Load balancers: global and every region's, each list by default.\ngcloud compute url-maps list ",
				"# Load balancers: global and every region's, each list by default.\ngcloud spanner instances list ")
		},
		names: []string{"Load balancers: global and every region's, each list by default."},
	}, {
		name: "the Collect from Azure setup command gained a variable",
		change: func(t *testing.T, root string) {
			t.Helper()

			replaceInGuide(t, root,
				"subscription=\"$(az account show --query id --output tsv)\"\nout=inventories/azure",
				"subscription=\"$(az account show --query id --output tsv)\"\nout=inventories/azure\nexport AZURE_CONFIG_DIR=/tmp/shop")
		},
		names: []string{"Collect from Azure"},
	}, {
		name: "the Build the Azure inventory command changed its output",
		change: func(t *testing.T, root string) {
			t.Helper()

			replaceInGuide(t, root,
				"jq -n -f docs/guide/inventory/azure.jq inventories/azure/*.json > inventories/azure.inventory.json",
				"jq -n -f docs/guide/inventory/azure.jq inventories/azure/*.json > inventories/inventory.json")
		},
		names: []string{"Build the Azure inventory"},
	}, {
		name: "azure.jq holds the heredoc's delimiter",
		change: func(t *testing.T, root string) {
			t.Helper()

			program := filepath.Join(root, filepath.FromSlash(guideProgramsDirectory), "azure.jq")
			data, err := os.ReadFile(program)
			if err != nil {
				t.Fatalf("read the copied azure.jq: %v", err)
			}

			if err := os.WriteFile(program, append(data, []byte("\n"+jqProgramDelimiter+"\n")...), 0o600); err != nil { //nolint:gosec // a copy under the test's own temporary root, not user input
				t.Fatalf("write the copied azure.jq: %v", err)
			}
		},
		names: []string{"azure.jq"},
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root := copyGuideAndPrograms(t)
			tc.change(t, root)

			stdout, stderr, err := runInventoryScriptGenerator(t, root)
			if err == nil {
				t.Fatalf("the generator exited 0, want a refusal: it must name the heading or the program its shape no longer holds\nstdout = %q", stdout)
			}

			for _, want := range tc.names {
				if !strings.Contains(stderr, want) {
					t.Errorf("the generator's stderr does not name %q, want the refusal to name the heading or the program it refused (PRD #828 decision 3)\nstderr = %q", want, stderr)
				}
			}

			for _, script := range inventoryScripts {
				written := filepath.Join(root, filepath.FromSlash(script.path))
				if _, err := os.Stat(written); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the generator left %s behind after refusing, want no script written: a refused generation writes nothing", written)
				}
			}
		})
	}
}

// TestInventoryScriptsAreBashThreeCompatible pins the shell rules every script
// follows (PRD #828 decision 14): the shebang, `set -eu`, none of the bash 4
// constructs macOS's `/bin/bash` 3.2 lacks, and none of the programs the
// scripts promise never to run. The embedded jq program is data inside a quoted
// heredoc, not shell code, so the rules are held to the script outside it.
func TestInventoryScriptsAreBashThreeCompatible(t *testing.T) {
	t.Parallel()

	for _, file := range inventoryScripts {
		t.Run(file.source, func(t *testing.T) {
			t.Parallel()

			shell := shellOfScript(t, file.path, string(readScriptFile(t, file.path)))

			if !strings.HasPrefix(shell, "#!/usr/bin/env bash\n") {
				t.Errorf("%s does not start with #!/usr/bin/env bash, want the bash 3.2 shebang every script runs with", file.path)
			}

			if !regexp.MustCompile(`(?m)^set -eu$`).MatchString(shell) {
				t.Errorf("%s holds no line `set -eu`, want its one spelling (PRD #828, Rules every script follows)", file.path)
			}

			for _, tc := range bashThreeRules {
				if at := regexp.MustCompile(tc.pattern).FindStringIndex(shell); at != nil {
					line := 1 + strings.Count(shell[:at[0]], "\n")

					t.Errorf("%s:%d names %s (%q): %s (PRD #828, Rules every script follows)",
						file.path, line, tc.name, strings.TrimSpace(shell[at[0]:at[1]]), tc.reason)
				}
			}
		})
	}
}

// bashThreeRules are the constructs and programs every script is held off: the
// bash 4 features macOS's /bin/bash 3.2 lacks, and the programs the scripts
// promise never to run.
var bashThreeRules = []struct {
	name   string
	reason string
	// pattern finds a construct the script may not hold.
	pattern string
}{
	{name: "an associative array", reason: "bash 4 has associative arrays, macOS's /bin/bash 3.2 does not", pattern: `declare -A`},
	{name: "mapfile", reason: "mapfile is bash 4", pattern: `(^|[^[:alnum:]_])mapfile([^[:alnum:]_]|$)`},
	{name: "readarray", reason: "readarray is bash 4", pattern: `(^|[^[:alnum:]_])readarray([^[:alnum:]_]|$)`},
	{name: "a lower-cased expansion", reason: "${var,,} is bash 4", pattern: `\$\{[A-Za-z_][A-Za-z0-9_]*,,`},
	{name: "an upper-cased expansion", reason: "${var^^} is bash 4", pattern: `\$\{[A-Za-z_][A-Za-z0-9_]*\^\^`},
	{name: "a pipe to a background job", reason: "|& is bash 4", pattern: `\|&`},
	{name: "a combined append", reason: "&>> is bash 4", pattern: `&>>`},
	{name: "a coprocess", reason: "coproc is bash 4", pattern: `(^|[^[:alnum:]_])coproc([^[:alnum:]_]|$)`},
	{name: "a negative array subscript", reason: "bash 4 reads a negative subscript from the end, bash 3.2 does not", pattern: `\[-[0-9]+\]`},
	{name: "eval", reason: "no script evaluates text as shell", pattern: commandPosition("eval")},
	{name: "source", reason: "no script sources anything", pattern: commandPosition("source")},
	{name: "dot-sourcing", reason: "no script sources anything", pattern: `(?m)^[[:space:]]*\.[[:space:]]`},
	{name: "curl", reason: "a script opens no connection but its CLI's", pattern: commandPosition("curl")},
	{name: "wget", reason: "a script opens no connection but its CLI's", pattern: commandPosition("wget")},
	{name: "nc", reason: "a script opens no connection but its CLI's", pattern: commandPosition("nc")},
	{name: "sudo", reason: "a script never asks for another privilege", pattern: commandPosition("sudo")},
}

// commandPosition returns a pattern that finds a program run where a shell
// command starts: at the start of a line or after |, &&, || or ;, either
// followed by the words that open one, so
// the name in prose or a message is no command. The script's own comments and
// help text are read too, as the rule is held to the text a visitor reads.
func commandPosition(program string) string {
	return `(?m)(^|\||&&|;)[[:space:]]*(if[[:space:]]+!?[[:space:]]*|then[[:space:]]+|else[[:space:]]+|while[[:space:]]+|until[[:space:]]+|do[[:space:]]+|!)?` + program + `([[:space:]]|$)`
}

// TestCommandPositionSeesAProgramAfterASeparator holds the banned-program scan
// to every place a shell starts a command: not only the start of a line and the
// words that open one, but after a pipe, &&, || and ;, so a
// `... | sudo tee x` is flagged (N12). A program named in an argument or in
// prose stays no command.
func TestCommandPositionSeesAProgramAfterASeparator(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		line string
		want bool
	}{
		{name: "at the start of a line", line: "sudo tee x", want: true},
		{name: "after if !", line: "if ! sudo tee x; then", want: true},
		{name: "after a pipe", line: "printf '%s' x | sudo tee x", want: true},
		{name: "after &&", line: "test -f x && sudo tee x", want: true},
		{name: "after ||", line: "test -f x || sudo tee x", want: true},
		{name: "after ;", line: "echo x; sudo tee x", want: true},
		{name: "as an argument", line: "echo sudo", want: false},
		{name: "in prose", line: "# never run sudo here", want: false},
	}

	pattern := regexp.MustCompile(commandPosition("sudo"))

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := pattern.MatchString(tc.line); got != tc.want {
				t.Errorf("commandPosition(sudo) matches %q = %t, want %t: the banned-program scan sees every place a shell starts a command, a pipe, &&, || and ; included (N12)", tc.line, got, tc.want)
			}
		})
	}
}

// TestInventoryScriptGCPWrapsEveryStepCall pins that the generator routes every
// gcloud call of a GCP collect step through the script's own api_read (issue
// #871): a call whose API the project never enabled is then reported as none
// collected instead of failing the step. The wrapper names the API its call
// needs, `api_read <service> gcloud <group> ...`, the service derived from the
// call's command group, so a not enabled answer is the step's own API's answer
// and never a dependency API's, which says nothing of the call's resources. The
// wrapper covers no other call: the sign-in check and the Cloud Asset listing,
// the run's base and no step's read to skip, stay as they are, and no script of
// another source holds the wrapper.
func TestInventoryScriptGCPWrapsEveryStepCall(t *testing.T) {
	t.Parallel()

	script := string(readScriptFile(t, gcpInventoryScript))

	// gcpStepAPIService is the API each gcloud command group a step calls needs:
	// the generator derives the service from the group alone, so the table pins
	// the script's every group and its service together (issue #871).
	gcpStepAPIService := map[string]string{
		"artifacts":     "artifactregistry.googleapis.com",
		"compute":       "compute.googleapis.com",
		"container":     "container.googleapis.com",
		"dns":           "dns.googleapis.com",
		"filestore":     "file.googleapis.com",
		"functions":     "cloudfunctions.googleapis.com",
		"managed-kafka": "managedkafka.googleapis.com",
		"memorystore":   "memorystore.googleapis.com",
		"pubsub":        "pubsub.googleapis.com",
		"redis":         "redis.googleapis.com",
		"sql":           "sqladmin.googleapis.com",
		"storage":       "storage.googleapis.com",
	}

	wrapped := regexp.MustCompile(commandPosition(`api_read[[:space:]]+([^[:space:]]+)[[:space:]]+gcloud[[:space:]]+([^[:space:]]+)`))
	declared := regexp.MustCompile(commandPosition("api_read"))
	bare := regexp.MustCompile(commandPosition("gcloud"))

	var wrappedCalls, bareCalls int

	called := make(map[string]bool)

	for _, step := range gcpStepBodies(t, gcpInventoryScript, script) {
		calls := wrapped.FindAllStringSubmatch(step.body, -1)
		wrappedCalls += len(calls)

		for _, call := range calls {
			// commandPosition's groups come first: the separator and the word that
			// opens a command, then the wrapper's service and the call's group.
			service, group := call[3], call[4]

			want, known := gcpStepAPIService[group]
			if !known {
				t.Errorf("the step %s wraps a call of the gcloud group %q, want the group in this test's mapping of group to API: a call of a group the generator has no service for names no API its not enabled answer could match (issue #871)",
					step.name, group)

				continue
			}

			called[group] = true

			if service != want {
				t.Errorf("the step %s wraps its gcloud %s call as `api_read %s gcloud`, want `api_read %s gcloud`: the wrapper names the API the call itself needs, so a not enabled answer for another API is never taken for this call's (issue #871)",
					step.name, group, service, want)
			}
		}

		// Every api_read of the step names a service before the CLI: the wrapped
		// pattern above reads none of a call that names the CLI alone.
		if got := len(declared.FindAllString(step.body, -1)); got != len(calls) {
			t.Errorf("the step %s holds %d api_read calls, want %d of them shaped `api_read <service> gcloud <group> ...`: each names the API its call needs (issue #871)",
				step.name, got, len(calls))
		}

		for _, at := range bare.FindAllStringIndex(step.body, -1) {
			// The asset listing is the run's base, not a step's read: a project
			// without that API cannot be inventoried at all, so its step fails.
			if strings.HasPrefix(step.body[at[1]:], "asset search-all-resources") {
				bareCalls++

				continue
			}

			t.Errorf("the step %s runs the gcloud call %q outside api_read, want every gcloud call of a step behind the wrapper: a call whose API the project never enabled must be reported as none collected, not fail the step (issue #871)",
				step.name, strings.TrimSpace(step.body[at[0]:at[1]]))
		}
	}

	// Exactly the asset listing stays bare. A scan that read no step at all passes
	// the checks above over an empty list, so the floor keeps it honest, and a run
	// whose asset listing got wrapped would report a project it cannot inventory as
	// one that collected nothing.
	if wrappedCalls < 20 {
		t.Errorf("%s holds %d gcloud calls behind api_read, want at least 20: a step's every call goes through the wrapper, and a scan that found none would pass every check over it (issue #871)",
			gcpInventoryScript, wrappedCalls)
	}

	// The table is exactly the groups the script's steps call: a group the
	// generator wraps needs its API named here before a script that calls it
	// passes, and an entry no step calls pins nothing.
	for group := range gcpStepAPIService {
		if !called[group] {
			t.Errorf("the group-to-API mapping in this test names %q, which no step of %s calls, want exactly the groups the script wraps: a stale entry holds the API of a group nothing reads to (issue #871)",
				group, gcpInventoryScript)
		}
	}

	if bareCalls != 1 {
		t.Errorf("%s holds %d gcloud calls outside api_read in its steps, want exactly one, the Cloud Asset listing: it is the run's base, and a project that never enabled that API cannot be inventoried at all (issue #871)",
			gcpInventoryScript, bareCalls)
	}

	// The sign-in check comes before the steps and names no step's API: the run needs
	// it whatever the project enabled, and its failure still stops the run.
	for _, call := range []string{"gcloud config get-value project", "gcloud projects describe"} {
		if !strings.Contains(script, call) {
			t.Errorf("%s holds no `%s`, want the sign-in check the script runs before its steps", gcpInventoryScript, call)
		}

		if wrappedSignIn := regexp.MustCompile(commandPosition(`api_read[[:space:]]+([^[:space:]]+[[:space:]]+)?` + regexp.QuoteMeta(call))); wrappedSignIn.MatchString(script) {
			t.Errorf("%s wraps `%s` in api_read, want the sign-in check outside the steps and unwrapped: it names no step and reads no API the project chose (issue #871)",
				gcpInventoryScript, call)
		}
	}

	for _, path := range []string{awsInventoryScript, azureInventoryScript} {
		if strings.Contains(string(readScriptFile(t, path)), "api_read") {
			t.Errorf("%s holds api_read, want the wrapper only in the GCP script: no other source's call has a step to be reported that way (issue #871)", path)
		}
	}
}

// gcpStep is one collect step of the GCP script: the name of its function and the
// shell it runs.
type gcpStep struct {
	name string
	body string
}

// gcpStepBodies returns every collect step the GCP script defines: each
// `step_N() {` function, up to the `}` that closes it at column 0. It fails when
// the script defines none, so a check over the steps cannot pass over an empty
// list.
func gcpStepBodies(t *testing.T, path, script string) []gcpStep {
	t.Helper()

	definition := regexp.MustCompile(`^(step_[0-9]+)\(\) \{$`)

	lines := strings.Split(script, "\n")

	var steps []gcpStep

	for at := 0; at < len(lines); at++ {
		match := definition.FindStringSubmatch(lines[at])
		if match == nil {
			continue
		}

		var body []string

		for at++; at < len(lines) && lines[at] != "}"; at++ {
			body = append(body, lines[at])
		}

		if at == len(lines) {
			t.Fatalf("%s's %s() opens and no line `}` at column 0 closes it", path, match[1])
		}

		steps = append(steps, gcpStep{name: match[1], body: strings.Join(body, "\n")})
	}

	if len(steps) == 0 {
		t.Fatalf("%s holds no `step_N() {` function, want the collect steps this check reads (PRD #828)", path)
	}

	return steps
}

// shellOfScript returns the shell code of a script: everything outside the
// quoted heredoc that embeds the source's jq program, which is data, not shell.
// It fails when the script holds no such heredoc, since decision 2's embedding
// is what the rules are held outside of.
func shellOfScript(t *testing.T, path, script string) string {
	t.Helper()

	lines := strings.Split(script, "\n")
	embedded := slices.IndexFunc(lines, func(line string) bool {
		return strings.Contains(line, "<<'"+jqProgramDelimiter+"'")
	})

	if embedded < 0 {
		t.Fatalf("%s holds no <<'%s' heredoc, want the jq program embedded as decision 2 says", path, jqProgramDelimiter)
	}

	end := slices.Index(lines[embedded+1:], jqProgramDelimiter)
	if end < 0 {
		t.Fatalf("%s opens <<'%s' and never closes it with a line %s", path, jqProgramDelimiter, jqProgramDelimiter)
	}

	return strings.Join(slices.Concat(lines[:embedded+1], lines[embedded+1+end+1:]), "\n")
}

// readScriptFile reads a file of the repository, failing with the regeneration
// command when it is missing.
func readScriptFile(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(theRepositoryRoot(t), filepath.FromSlash(path)))
	if err != nil {
		t.Fatalf("read %s: %v: `make inventory-scripts` generates it from %s and the source's jq program",
			path, err, inventoryGuidePath)
	}

	return data
}

// copyGuideAndPrograms writes the guide and every jq program beside it into a
// root of their own, the shape the generator reads, and returns that root. The
// committed script is not copied: the generator writes it.
func copyGuideAndPrograms(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	guideDir := filepath.Join(root, filepath.FromSlash(guideProgramsDirectory))

	if err := os.MkdirAll(guideDir, 0o750); err != nil {
		t.Fatalf("create the copied guide directory %s: %v", guideDir, err)
	}

	guide := readRepositoryFile(t, inventoryGuidePath)
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(inventoryGuidePath)), guide, 0o600); err != nil {
		t.Fatalf("write the copied %s: %v", inventoryGuidePath, err)
	}

	programs, err := filepath.Glob(filepath.Join(theRepositoryRoot(t), filepath.FromSlash(guideProgramsDirectory), "*.jq"))
	if err != nil {
		t.Fatalf("glob %s: %v", guideProgramsDirectory, err)
	}

	if len(programs) == 0 {
		t.Fatalf("%s holds no jq program to copy", guideProgramsDirectory)
	}

	for _, program := range programs {
		data, err := os.ReadFile(program)
		if err != nil {
			t.Fatalf("read %s: %v", program, err)
		}

		if err := os.WriteFile(filepath.Join(guideDir, filepath.Base(program)), data, 0o600); err != nil { //nolint:gosec // a copy under the test's own temporary root, not user input
			t.Fatalf("write the copied %s: %v", filepath.Base(program), err)
		}
	}

	return root
}

// replaceInGuide replaces old with new in the copied guide, failing when the
// text is not there to replace: a case that silently changed nothing would pass
// the refusal it does not provoke.
func replaceInGuide(t *testing.T, root, old, new string) {
	t.Helper()

	path := filepath.Join(root, filepath.FromSlash(inventoryGuidePath))

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the copied guide: %v", err)
	}

	if !bytes.Contains(data, []byte(old)) {
		t.Fatalf("the copied guide holds no %q to change; the case pins a line the guide no longer writes", old)
	}

	if err := os.WriteFile(path, bytes.Replace(data, []byte(old), []byte(new), 1), 0o600); err != nil { //nolint:gosec // a copy under the test's own temporary root, not user input
		t.Fatalf("write the copied guide: %v", err)
	}
}

// generateInventoryScripts runs the generator over root and fails when it does
// not succeed.
func generateInventoryScripts(t *testing.T, root string) {
	t.Helper()

	stdout, stderr, err := runInventoryScriptGenerator(t, root)
	if err != nil {
		t.Fatalf("go run %s -root %s failed: %v\nstdout = %q\nstderr = %q",
			inventoryScriptGenerator, root, err, stdout, stderr)
	}
}

// runInventoryScriptGenerator runs the generator over root from the module
// root, with -root, and returns what it wrote to each stream.
func runInventoryScriptGenerator(t *testing.T, root string) (stdout, stderr string, err error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), generatorTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", "run", inventoryScriptGenerator, "-root", root)
	cmd.Dir = theRepositoryRoot(t)
	cmd.Env = buildEnv()

	var out, errOut bytes.Buffer

	cmd.Stdout = &out
	cmd.Stderr = &errOut

	err = cmd.Run()

	return out.String(), errOut.String(), err
}

// firstLineDifference reports the first line where want and got differ, with
// both lines quoted, so a failure names the one change a reader has to review.
func firstLineDifference(want, got []byte) string {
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
			return fmt.Sprintf("first difference at line %d:\n  committed: %q\n  generated: %q", i+1, wantLine, gotLine)
		}
	}

	return "the two are equal"
}

// The inventory scripts' one list (issue #864, item 1): the three names are declared in five places today, because
// Go's internal rule and the CI tooling's import allow lists keep the packages that need them from importing a
// shared list -- this file's inventoryScripts table, the scripts a live site must serve, the names a bundle may hold,
// the names ci/sitebuild derives, and the files every release archive must ship. Each copy is read from its own
// source -- the four Go and shell declarations from their text, the site test's table from the variable in this file
// -- so the check needs no import of an internal package. Adding a source still means editing four copies by hand,
// which no check here ties to the list, because each pins other behaviour of the page or the browser test it lives in:
// test/site/inventory_test.go's guideSources (~line 47), test/browser/inventory_test.go's download table (~lines
// 220-228), the privacy page's prose (site/privacy.html) and the verification page's prose (site/verify.html).
const (
	// livecheckScriptList declares the scripts a live site must serve.
	livecheckScriptList = "ci/sitecheck/internal/livecheck/round.go"
	// deployScriptList declares the names a bundle may hold.
	deployScriptList = "ci/sitedeploy/internal/deploy/manifest.go"
	// inventoryGuideSources names the sources ci/sitebuild derives a script's name from.
	inventoryGuideSources = "ci/internal/inventoryguide/guide.go"
	// sitebuildScriptName is where ci/sitebuild derives a script's name from a source's key.
	sitebuildScriptName = "ci/sitebuild/build.go"
	// releaseScriptList declares the scripts every release archive must ship.
	releaseScriptList = ".github/scripts/verify-archives.sh"
	// thisFile is this check's own file, which holds the inventoryScripts table the other checks of the package
	// iterate: the table is the fifth copy of the list, and a source added to it alone would drift silently.
	thisFile = "test/site/inventory_scripts_test.go"
)

// shellGuideScripts matches the line of the release's archive check that appends an inventory script to guide_scripts.
var shellGuideScripts = regexp.MustCompile(`guide_scripts\+=\("([^"]*)"\)`)

// shellForLoop matches the for loop that fills guide_scripts, one word per source.
var shellForLoop = regexp.MustCompile(`^for\s+([A-Za-z_][A-Za-z0-9_]*)\s+in\s+([^;]*);\s*do$`)

// shellLoopReach is how many lines above the guide_scripts appending line the check looks for the loop that fills
// it: the loop and the lines of its body, no further, so another loop can never answer for it.
const shellLoopReach = 3

// TestEveryInventoryScriptListHoldsTheSameScripts holds the five copies of the inventory scripts' list together (issue
// #864, item 1): a fourth script is added to all five, or the check fails naming the copy that was forgotten. It reads
// each copy from its own source, so a list this check cannot find fails rather than passing with nothing compared.
func TestEveryInventoryScriptListHoldsTheSameScripts(t *testing.T) {
	t.Parallel()

	root := theRepositoryRoot(t)
	at := func(relative string) string { return filepath.Join(root, filepath.FromSlash(relative)) }

	lists := []struct {
		// name is the copy of the list, as a failure names it.
		name string
		// files are the files the copy is declared in, relative to the module root.
		files []string
		// scripts is the copy's scripts.
		scripts []string
	}{
		{
			name:    "live check",
			files:   []string{livecheckScriptList},
			scripts: goStringList(t, at(livecheckScriptList), "inventoryScripts"),
		},
		{
			name:    "deploy",
			files:   []string{deployScriptList},
			scripts: goStringList(t, at(deployScriptList), "inventoryScripts"),
		},
		{
			name:    "bundle builder",
			files:   []string{inventoryGuideSources, sitebuildScriptName},
			scripts: guideScriptNames(t, at(inventoryGuideSources), at(sitebuildScriptName)),
		},
		{
			name:    "release archives",
			files:   []string{releaseScriptList},
			scripts: shellScriptList(t, at(releaseScriptList)),
		},
		{
			name:    "site test table",
			files:   []string{thisFile},
			scripts: scriptFileNames(inventoryScripts),
		},
	}

	for _, list := range lists {
		if len(list.scripts) == 0 {
			t.Fatalf("the %s's list of inventory scripts reads no script from %v, so the check compares nothing: the list is the scripts a release ships (issue #864)",
				list.name, list.files)
		}
	}

	want := slices.Sorted(slices.Values(lists[0].scripts))

	for _, list := range lists[1:] {
		if diff := cmp.Diff(want, slices.Sorted(slices.Values(list.scripts))); diff != "" {
			t.Errorf("the %s's list of inventory scripts differs from the %s's (%v), which the check holds every copy to (-want +got):\n%s\nThe three names are declared in five places, four of them in packages or scripts that cannot import another's list, so every copy is changed with the others, and a new source's script is added to all of them, the site test's own table (test/site/inventory_scripts_test.go) included (issue #864)",
				list.name, lists[0].name, lists[0].files, diff)
		}
	}
}

// scriptFileNames returns the file name of each script the package's own inventoryScripts table names, so the table is
// held to the other copies of the list rather than drifting from them: the table is what every other check in this
// package iterates, so it decides which scripts a bundle must hold and the inventory page must offer.
func scriptFileNames(scripts []inventoryScript) []string {
	names := make([]string, 0, len(scripts))

	for _, script := range scripts {
		names = append(names, path.Base(script.path))
	}

	return names
}

// goStringList returns the strings of the composite literal a Go source file assigns to name, such as
// inventoryScripts = []string{"a", "b"}, failing the test when the file declares no such list.
func goStringList(t *testing.T, path, name string) []string {
	t.Helper()

	file := parseGoFile(t, path)

	var (
		scripts []string
		found   bool
	)

	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}

		for i, ident := range spec.Names {
			if ident.Name != name || i >= len(spec.Values) {
				continue
			}

			literal, ok := spec.Values[i].(*ast.CompositeLit)
			if !ok {
				continue
			}

			found = true

			for _, element := range literal.Elts {
				basic, ok := element.(*ast.BasicLit)
				if !ok || basic.Kind != token.STRING {
					t.Fatalf("%s's %s holds an element that is no string literal, so the check cannot read the script's name (issue #864)", path, name)
				}

				scripts = append(scripts, unquote(t, path, basic))
			}
		}

		return true
	})

	if !found {
		t.Fatalf("%s declares no %s = []string{...}, so the check read no list: it names the scripts by that variable (issue #864)", path, name)
	}

	return scripts
}

// guideScriptNames returns the inventory scripts ci/sitebuild derives: scriptName puts its prefix and suffix around
// each key ci/internal/inventoryguide's Sources names, so a fourth source there adds a fourth script to the bundle and
// the page without a second list to change.
func guideScriptNames(t *testing.T, sourcesPath, derivationPath string) []string {
	t.Helper()

	prefix, suffix := scriptNameFormat(t, derivationPath)
	keys := guideSourceKeys(t, sourcesPath)

	names := make([]string, 0, len(keys))
	for _, key := range keys {
		names = append(names, prefix+key+suffix)
	}

	return names
}

// guideSourceKeys returns the keys of the sources ci/internal/inventoryguide's Sources names, in the guide's order.
func guideSourceKeys(t *testing.T, path string) []string {
	t.Helper()

	file := parseGoFile(t, path)

	var keys []string

	for _, decl := range file.Decls {
		function, ok := decl.(*ast.FuncDecl)
		if !ok || function.Name.Name != "Sources" || function.Body == nil {
			continue
		}

		ast.Inspect(function.Body, func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok {
				return true
			}

			for _, element := range literal.Elts {
				entry, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}

				field, ok := entry.Key.(*ast.Ident)
				if !ok || field.Name != "Key" {
					continue
				}

				value, ok := entry.Value.(*ast.BasicLit)
				if !ok || value.Kind != token.STRING {
					t.Fatalf("%s's Sources names a source's Key with no string literal, so the check cannot derive its script's name (issue #864)", path)
				}

				keys = append(keys, unquote(t, path, value))
			}

			return true
		})
	}

	if len(keys) == 0 {
		t.Fatalf("%s's Sources names no source, so the check derives no script: the three sources are what the scripts are generated for (issue #864)", path)
	}

	return keys
}

// scriptNameFormat returns the prefix and the suffix ci/sitebuild's scriptName puts around a source's key, so the check
// derives a script's name from the builder's own format rather than a copy of it. The check holds scriptName to exactly
// two string literals, one either side of the key, and that shape is the check's to keep: a refactor of scriptName that
// no longer reads that way is a reason to teach this check the new shape, never to bend scriptName back into two
// literals for it, since the builder's code answers to the site's bundle, not to this test.
func scriptNameFormat(t *testing.T, path string) (prefix, suffix string) {
	t.Helper()

	file := parseGoFile(t, path)

	for _, decl := range file.Decls {
		function, ok := decl.(*ast.FuncDecl)
		if !ok || function.Name.Name != "scriptName" || function.Body == nil {
			continue
		}

		var literals []string

		ast.Inspect(function.Body, func(node ast.Node) bool {
			if basic, ok := node.(*ast.BasicLit); ok && basic.Kind == token.STRING {
				literals = append(literals, unquote(t, path, basic))
			}

			return true
		})

		if len(literals) != 2 {
			t.Fatalf("%s's scriptName holds %d string literals (%v), want the two a script's name is built from around the source's key: the check derives every script's name from them (issue #864). If scriptName was refactored to build the name another way, teach this check the new way instead of changing scriptName back: the builder's code serves the bundle, this check reads it",
				path, len(literals), literals)
		}

		return literals[0], literals[1]
	}

	t.Fatalf("%s holds no scriptName function, so the check cannot derive the bundle's scripts from the guide's sources (issue #864)", path)

	return "", ""
}

// shellScriptList returns the inventory scripts .github/scripts/verify-archives.sh lists as guide_scripts: the check
// reads the line that appends to the array and the for loop that fills it, one word per source. That loop is the one
// within shellLoopReach lines above the appending line, and its variable has to be the one the appended template
// substitutes: an appending line that lost its own loop fails here rather than being answered for by a loop above it,
// such as the guide_programs loop, whose variable and words would derive the same three names and pass.
func shellScriptList(t *testing.T, file string) []string {
	t.Helper()

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v: the check reads the scripts every release archive must ship (issue #864)", file, err)
	}

	lines := strings.Split(string(data), "\n")

	for i, line := range lines {
		template := shellGuideScripts.FindStringSubmatch(line)
		if template == nil {
			continue
		}

		// The loop fills the array on the lines just below its for: the scan stops a few lines up, so it cannot
		// bind to another loop that happens to sit higher in the file.
		near := lines[max(0, i-shellLoopReach):i]

		for above := len(near) - 1; above >= 0; above-- {
			loopLine := max(0, i-shellLoopReach) + above

			loop := shellForLoop.FindStringSubmatch(strings.TrimSpace(lines[loopLine]))
			if loop == nil {
				continue
			}

			variable, words := loop[1], strings.Fields(loop[2])

			if !strings.Contains(template[1], "${"+variable+"}") {
				t.Fatalf("%s's guide_scripts+= line on line %d appends %q, which holds no ${%s}: the for loop %d lines above it (line %d) fills another array, so the check cannot read the scripts every archive must ship from it (issue #864)",
					file, i+1, template[1], variable, i-loopLine, loopLine+1)
			}

			scripts := make([]string, 0, len(words))
			for _, word := range words {
				scripts = append(scripts, path.Base(strings.ReplaceAll(template[1], "${"+variable+"}", word)))
			}

			return scripts
		}

		t.Fatalf("%s appends to guide_scripts on line %d with no for loop within the %d lines above it, so the check cannot read the scripts every archive must ship: the loop that fills guide_scripts is what the check reads, and it will not take a loop further up the file for it (issue #864)",
			file, i+1, shellLoopReach)
	}

	t.Fatalf("%s holds no guide_scripts+=(...) line, so the check read no list of the scripts every release archive must ship (issue #864)", file)

	return nil
}

// parseGoFile parses the Go source at path, failing the test when it cannot: the check reads the declarations that hold
// the inventory scripts' names rather than importing the packages that declare them, since Go's internal rule keeps
// them out of this package's reach.
func parseGoFile(t *testing.T, path string) *ast.File {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}

	return file
}

// unquote returns the value of a Go string literal, failing the test when it does not read as one.
func unquote(t *testing.T, path string, literal *ast.BasicLit) string {
	t.Helper()

	value, err := strconv.Unquote(literal.Value)
	if err != nil {
		t.Fatalf("read %s's string literal %s: %v", path, literal.Value, err)
	}

	return value
}

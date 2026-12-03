package site_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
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

// TestInventoryScriptGeneratorRefusesGuideChanges pins the generator's refusals
// (PRD #828 decision 3): it holds the guide's setup command and Build command
// shape, so a new variable cannot slip through unset and a Build command that
// writes elsewhere cannot ship, and it refuses a jq program that holds the
// delimiter its heredoc needs. Each case changes one thing in a copy, and the
// generator has to fail, name the heading or the program on stderr, and write
// no script.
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

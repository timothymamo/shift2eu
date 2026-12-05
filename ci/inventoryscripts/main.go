package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/timothymamo/shift2eu/ci/internal/inventoryguide"
)

// programsDir holds the jq programs and the scripts, relative to the module
// root, slash-separated.
const programsDir = "docs/guide/inventory"

// scriptMode is the generated scripts' mode: a visitor downloads one and runs
// it.
const scriptMode = 0o755

// generator is what one source's script is generated from beyond the guide: its
// setup command, held by its exact text, the input its Build command reads under
// inventories/<key>/, and the script around the guide's commands.
type generator struct {
	key, cli   string
	setup      string
	buildInput string
	template   string
	// wrapper, when set, goes in front of each CLI call of a collect step
	// (GCP's api_read, issue #871).
	wrapper *callWrapper
}

// generators are the sources the generator writes a script for: AWS (PRD #828
// milestone 1), GCP and Azure (milestone 2).
func generators() []generator {
	return []generator{
		{key: "aws", cli: "aws", setup: awsSetup, buildInput: awsBuildInput, template: awsTemplate()},
		{key: "gcp", cli: "gcloud", setup: gcpSetup, buildInput: gcpBuildInput, template: gcpTemplate(), wrapper: gcpWrapper()},
		{key: "azure", cli: "az", setup: azureSetup, buildInput: azureBuildInput, template: azureTemplate()},
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

// run generates every script under -root and returns the exit status: 0
// written, 1 refused (nothing written), 2 a usage error.
func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("inventoryscripts", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "the module root, holding docs/guide/inventory.md and docs/guide/inventory/<source>.jq")

	if err := flags.Parse(args); err != nil {
		// -h and --help ask what the program does: no usage error.
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}

		return 2
	}

	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "inventoryscripts: unexpected argument %q\n", flags.Arg(0))

		return 2
	}

	if err := generateAll(*root); err != nil {
		fmt.Fprintf(stderr, "inventoryscripts: %v\n", err)

		return 1
	}

	return 0
}

// generateAll generates every source's script in memory, then writes them all:
// a refusal writes none. It reads and writes only inside the root, through an
// os.Root, so no path it builds reaches outside it.
func generateAll(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open the module root %s: %w", dir, err)
	}
	defer root.Close()

	data, err := root.ReadFile(filepath.FromSlash(inventoryguide.File))
	if err != nil {
		return fmt.Errorf("read the inventory guide: %w", err)
	}

	guide := inventoryguide.Lines(data)
	sources := inventoryguide.Sources()

	type output struct {
		path   string
		script []byte
	}

	var outputs []output

	for _, g := range generators() {
		source, err := sourceByKey(sources, g.key)
		if err != nil {
			return err
		}

		programPath := programsDir + "/" + g.key + ".jq"

		program, err := root.ReadFile(filepath.FromSlash(programPath))
		if err != nil {
			return fmt.Errorf("read the jq program: %w", err)
		}

		script, err := generate(g, source, guide, programPath, program)
		if err != nil {
			return err
		}

		outputs = append(outputs, output{
			path:   filepath.Join(filepath.FromSlash(programsDir), "shift2eu-inventory-"+g.key+".sh"),
			script: script,
		})
	}

	for _, o := range outputs {
		if err := writeScript(root, o.path, o.script); err != nil {
			return err
		}
	}

	return nil
}

// sourceByKey returns the guide's source with the key.
func sourceByKey(sources []inventoryguide.Source, key string) (inventoryguide.Source, error) {
	for _, s := range sources {
		if s.Key == key {
			return s, nil
		}
	}

	return inventoryguide.Source{}, fmt.Errorf("the inventory guide's library names no source %q", key)
}

// writeScript writes a script under the root with the scripts' mode, whatever
// the umask.
func writeScript(root *os.Root, path string, script []byte) error {
	if err := root.WriteFile(path, script, scriptMode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	if err := root.Chmod(path, scriptMode); err != nil {
		return fmt.Errorf("make %s executable: %w", path, err)
	}

	return nil
}

// generate returns one source's script: the guide's collect commands after the
// setup command as steps, its Build command with the embedded program and the
// script's own output, and the program embedded byte for byte.
func generate(g generator, source inventoryguide.Source, guide []string, programPath string, program []byte) ([]byte, error) {
	collect, err := inventoryguide.SectionCommands(guide, source.Collect)
	if err != nil {
		return nil, err
	}

	if collect[0] != g.setup {
		return nil, fmt.Errorf("the inventory guide %s's first command under %q is not the setup command the generator replaces with the script's options, want exactly\n%s\ngot\n%s\nA new variable there would reach the script unset: teach the script's options it, then the generator its text (PRD #828 decision 3)",
			inventoryguide.File, source.Collect, g.setup, collect[0])
	}

	steps, definitions, err := collectCommands(source.Collect, g.cli, collect[1:])
	if err != nil {
		return nil, err
	}

	if len(steps) == 0 {
		return nil, fmt.Errorf("the inventory guide %s holds no collect command under %q after its setup command", inventoryguide.File, source.Collect)
	}

	if g.wrapper != nil {
		if err := wrapCalls(source.Collect, g.wrapper, steps, definitions); err != nil {
			return nil, err
		}
	}

	build, err := buildCommand(g, source, guide)
	if err != nil {
		return nil, err
	}

	embedded, err := embedProgram(programPath, program)
	if err != nil {
		return nil, err
	}

	var stepFunctions, helpers, skipped, calls bytes.Buffer

	writeStepFunctions(&stepFunctions, steps)
	writeDefinitions(&helpers, definitions)
	writeSkippedOptional(&skipped, steps)
	writeStepCalls(&calls, steps)

	if skipped.Len() == 0 {
		skipped.WriteString("  :\n")
	}

	script := strings.NewReplacer(
		"{{STEPS}}", stepFunctions.String(),
		"{{DEFINITIONS}}", helpers.String(),
		"{{SKIPPED}}", skipped.String(),
		"{{CALLS}}", calls.String(),
		"{{BUILD}}", build,
		"{{PROGRAM}}", embedded,
	).Replace(g.template)

	return []byte(script), nil
}

// errBuildShape marks a Build command whose shape the generator does not hold.
var errBuildShape = errors.New("the Build command's shape changed")

// buildCommand returns the guide's Build command as the script runs it: its -f
// program replaced by the embedded one and its output by the script's
// temporary file, which the script moves into place only when the build
// succeeds. The guide's command must be exactly
// `jq -n -f docs/guide/inventory/<key>.jq inventories/<key>/<input> > inventories/<key>.inventory.json`.
func buildCommand(g generator, source inventoryguide.Source, guide []string) (string, error) {
	commands, err := inventoryguide.SectionCommands(guide, source.Build)
	if err != nil {
		return "", err
	}

	want := fmt.Sprintf("jq -n -f %s/%s.jq inventories/%s/%s > inventories/%s.inventory.json",
		programsDir, g.key, g.key, g.buildInput, g.key)

	if len(commands) != 1 || commands[0] != want {
		return "", fmt.Errorf("%w: the inventory guide %s's command under %q is not the one the generator runs with the embedded program, want exactly\n%s\ngot\n%s\n(PRD #828 decision 3)",
			errBuildShape, inventoryguide.File, source.Build, want, strings.Join(commands, "\n\n"))
	}

	return fmt.Sprintf(`jq -n -f "$program" "$raw"/%s > "$built"`, g.buildInput), nil
}

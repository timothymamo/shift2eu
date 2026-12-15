package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/timothymamo/shift2eu/ci/aireviewcall/internal/calledcheck"
)

// maxFile is the most bytes either file may hold: a workflow is a few KiB.
const maxFile = 1 << 20

// annotationTitle starts every failure line.
const annotationTitle = "::error title=AI review called workflow::"

// holdsLine is check's one line on a pass.
const holdsLine = "agent-ci's ai-review.yml holds the caller's four properties"

const usage = "usage: aireviewcall pin -caller <ai-review.yml> | aireviewcall check -called <agent-ci's ai-review.yml>"

// errUsage is a command line the program does not take.
var errUsage = errors.New(usage)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run runs one subcommand and returns the exit code: 0 on a pass, 1 on a
// failure, 2 on a usage error.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)

		return 2
	}

	var (
		name, path string
		err        error
	)

	switch args[0] {
	case "pin":
		name = "caller"
	case "check":
		name = "called"
	default:
		fmt.Fprintln(stderr, usage)

		return 2
	}

	path, err = parse(args[0], name, args[1:], stderr)
	if err != nil {
		fmt.Fprintln(stderr, usage)

		return 2
	}

	src, err := readCapped(path)
	if err != nil {
		annotate(stderr, err.Error())

		return 1
	}

	if args[0] == "pin" {
		sha, err := calledcheck.Pin(src)
		if err != nil {
			annotate(stderr, err.Error())

			return 1
		}

		fmt.Fprintln(stdout, sha)

		return 0
	}

	violations := calledcheck.Check(src)
	if len(violations) == 0 {
		fmt.Fprintln(stdout, holdsLine)

		return 0
	}

	for _, v := range violations {
		annotate(stderr, fmt.Sprintf("line %d: %s: %s", v.Line, v.Rule, v.Message))
	}

	return 1
}

// parse reads a subcommand's one flag, which is required, and refuses any
// other flag or argument.
func parse(cmd, name string, args []string, stderr io.Writer) (string, error) {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)

	path := fs.String(name, "", "the file to read")
	if err := fs.Parse(args); err != nil {
		return "", err
	}

	if fs.NArg() != 0 || *path == "" {
		return "", errUsage
	}

	return *path, nil
}

// readCapped reads path, refusing a file over maxFile.
func readCapped(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the path is the workflow's own flag, a file of the run
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, io.LimitReader(f, maxFile+1)); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	if buf.Len() > maxFile {
		return nil, fmt.Errorf("%s is over %d bytes", path, maxFile)
	}

	return buf.Bytes(), nil
}

// annotationEscaper escapes a workflow command's message, so no text can end
// the line and start another command.
var annotationEscaper = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")

// annotate prints one ::error line.
func annotate(w io.Writer, msg string) {
	fmt.Fprintln(w, annotationTitle+annotationEscaper.Replace(msg))
}

package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/timothymamo/shift2eu/ci/pdfuacheck/internal/ratchet"
)

// The exit codes of run.
const (
	exitPassed  = 0
	exitProblem = 1
	exitError   = 2
)

const usage = "usage: pdfuacheck -report <report.json or -> [-list <file>] <golden base name>..."

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is the program without os.Exit, its arguments and standard streams
// passed in. The
// positional arguments are the base names of the goldens the report must
// cover, no more and no fewer.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("pdfuacheck", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	reportPath := flags.String("report", "", "veraPDF's JSON report, - for stdin (required)")
	listPath := flags.String("list", ratchet.ListPath, "the expected-failure list")

	if err := flags.Parse(args); err != nil {
		return fail(stderr, fmt.Errorf("%w; %s", err, usage))
	}

	if *reportPath == "" {
		return fail(stderr, fmt.Errorf("%s", usage))
	}

	reportData, err := readReport(*reportPath, stdin)
	if err != nil {
		return fail(stderr, err)
	}

	listData, err := os.ReadFile(*listPath)
	if err != nil {
		return fail(stderr, fmt.Errorf("read the expected-failure list: %w", err))
	}

	report, err := ratchet.ParseReport(reportData)
	if err != nil {
		return fail(stderr, err)
	}

	expected, err := ratchet.ParseList(listData)
	if err != nil {
		return fail(stderr, fmt.Errorf("%s %w", *listPath, err))
	}

	problems := ratchet.Check(report, flags.Args(), expected, *listPath)
	for _, p := range problems {
		fmt.Fprintln(stdout, p)
	}

	if len(problems) > 0 {
		fmt.Fprintf(stderr, "pdfuacheck: %d problem(s); the expected-failure list is %s\n", len(problems), *listPath)

		return exitProblem
	}

	fmt.Fprintf(stdout, "pdfuacheck: passed: %d golden PDFs checked, %d expected-failure rules listed, each still failing, no other rule failing\n",
		len(report.Files), len(expected))

	return exitPassed
}

func readReport(path string, stdin io.Reader) ([]byte, error) {
	if path == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read the veraPDF report from stdin: %w", err)
		}

		return data, nil
	}

	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is the one the -report flag of make test-pdfua names
	if err != nil {
		return nil, fmt.Errorf("read the veraPDF report: %w", err)
	}

	return data, nil
}

func fail(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "pdfuacheck: %v\n", err)

	return exitError
}

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "sitebuild: %v\n", err)
		os.Exit(1)
	}
}

// run parses the flags and builds the bundle.
func run(ctx context.Context, args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("sitebuild", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var opts options

	flags.StringVar(&opts.out, "out", "", "the directory to write the bundle into; missing or empty")
	flags.StringVar(&opts.archive, "archive", "", "the .tar.gz archive of the bundle to write")
	flags.StringVar(&opts.version, "version", "", "the release tag the pages show (vX.Y.Z); empty for internal/version's development value")
	flags.StringVar(&opts.commit, "commit", "", "the first 12 lowercase hexadecimal digits of the release's commit hash; given with -version and -date")
	flags.StringVar(&opts.date, "date", "", "the release commit's date, RFC 3339 in UTC (2006-01-02T15:04:05Z); given with -version and -commit")
	flags.StringVar(&opts.site, "site", "", "the directory of the site's sources; empty for site/ of the module")

	if err := flags.Parse(args); err != nil {
		return err
	}

	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments %q", flags.Args())
	}

	if opts.out == "" || opts.archive == "" {
		return fmt.Errorf("both -out and -archive are required")
	}

	// The stamp is checked before any go command runs, so a release step
	// that hands over only part of it fails at once.
	ldflags, err := moduleLDFlags(opts.version, opts.commit, opts.date)
	if err != nil {
		return err
	}

	opts.ldflags = ldflags

	return build(ctx, opts)
}

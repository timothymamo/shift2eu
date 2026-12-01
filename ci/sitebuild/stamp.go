package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// versionPackagePath is the package whose build metadata the module is stamped
// with: the one .goreleaser.yaml and the Makefile pass to -X.
const versionPackagePath = "github.com/timothymamo/shift2eu/internal/version"

// commitPattern is the commit a release stamps: the first 12 lowercase
// hexadecimal digits of the full hash, goreleaser's {{ slice .FullCommit 0 12 }},
// never git's abbreviation, whose length is only a minimum.
var commitPattern = regexp.MustCompile(`^[0-9a-f]{12}$`)

// datePattern is the date a release stamps: the commit's date in UTC, RFC 3339,
// to the second.
var datePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`)

// moduleLDFlags returns the -X flags the module's go build is given (PRD #584
// milestone 2, ADR 0035): the release's version (the tag without its v), commit
// and date, the three variables .goreleaser.yaml sets, so the module and the
// release's binaries print one version line. It returns nil for an untagged
// build, which keeps internal/version's development values, and refuses a stamp
// that is not whole or not one the release makes. It never reads the clock.
func moduleLDFlags(tag, commit, date string) ([]string, error) {
	if tag == "" && commit == "" && date == "" {
		return nil, nil
	}

	if tag == "" || commit == "" || date == "" {
		return nil, fmt.Errorf("-version, -commit and -date are given together or not at all (got -version %q, -commit %q, -date %q)", tag, commit, date)
	}

	if !tagPattern.MatchString(tag) {
		return nil, fmt.Errorf("-version %q is no release tag of the form vX.Y.Z", tag)
	}

	if !commitPattern.MatchString(commit) {
		return nil, fmt.Errorf("-commit %q is not the first 12 lowercase hexadecimal digits of a commit hash", commit)
	}

	if _, err := time.Parse(time.RFC3339, date); err != nil || !datePattern.MatchString(date) {
		return nil, fmt.Errorf("-date %q is no RFC 3339 date in UTC of the form 2006-01-02T15:04:05Z", date)
	}

	return []string{
		"-X", versionPackagePath + ".version=" + strings.TrimPrefix(tag, "v"),
		"-X", versionPackagePath + ".commit=" + commit,
		"-X", versionPackagePath + ".date=" + date,
	}, nil
}

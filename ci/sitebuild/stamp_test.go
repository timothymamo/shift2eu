package main

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

// This file pins the stamp ci/sitebuild gives the module (PRD #584 milestone 2,
// ADR 0035): the release's version, commit and date, exactly the three variables
// .goreleaser.yaml's ldflags set, so that the PDF's version line and the
// released CLI's are the same string, and an untagged build keeps
// internal/version's development values. It is an internal test because the
// stamp, the flags that carry it and the -X words the builder makes are
// unexported, and because a black-box test would have to run the built
// WebAssembly to read its version, which no default test may do.
//
// The released values are the tag without its leading v (0.15.0 for v0.15.0),
// the first 12 lowercase hexadecimal digits of the full commit hash (goreleaser's
// {{ slice .FullCommit 0 12 }}, never git's abbreviation) and the commit's
// committer date in UTC, RFC 3339. Both come from the tag and its commit, never
// from the clock, so the bundle stays reproducible (ADR 0036).

// versionPackage is the package whose build metadata the module is stamped
// with: the same one .goreleaser.yaml and the Makefile pass to -X, and the one
// internal/version declares.
const versionPackage = "github.com/timothymamo/shift2eu/internal/version"

// TestModuleLDFlags pins the -X flags the module's go build is given: exactly
// the three variables .goreleaser.yaml sets, and none at all for an untagged
// build. A stamp that is not one the release can make is refused rather than
// passed on, so a workflow that hands over a git abbreviation, a local-time
// date or only part of the stamp fails the build instead of shipping a module
// whose version line differs from the released CLI's.
func TestModuleLDFlags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// tag is the release tag the pages show, the form -version takes.
		tag string
		// commit and date are the stamp's other two values.
		commit, date string
		want         []string
		// wantErr is a fragment the refusal must hold, "" for none.
		wantErr string
	}{
		{
			name: "a release's tag, commit and date",
			tag:  "v0.15.0", commit: "0123456789ab", date: "2026-11-19T10:20:30Z",
			want: []string{
				"-X", versionPackage + ".version=0.15.0",
				"-X", versionPackage + ".commit=0123456789ab",
				"-X", versionPackage + ".date=2026-11-19T10:20:30Z",
			},
		},
		{
			name: "a pre-release",
			tag:  "v0.15.0-rc.1", commit: "9abcdef01234", date: "2026-11-19T00:00:00Z",
			want: []string{
				"-X", versionPackage + ".version=0.15.0-rc.1",
				"-X", versionPackage + ".commit=9abcdef01234",
				"-X", versionPackage + ".date=2026-11-19T00:00:00Z",
			},
		},
		{
			name: "an untagged build keeps the development values",
		},
		{
			name: "git's abbreviation is no fixed cut of the hash",
			tag:  "v0.15.0", commit: "0123456789a", date: "2026-11-19T10:20:30Z",
			wantErr: "12 lowercase hexadecimal digits",
		},
		{
			name: "a commit cut longer than 12 digits",
			tag:  "v0.15.0", commit: "0123456789abcdef", date: "2026-11-19T10:20:30Z",
			wantErr: "12 lowercase hexadecimal digits",
		},
		{
			name: "upper-case hex digits",
			tag:  "v0.15.0", commit: "0123456789AB", date: "2026-11-19T10:20:30Z",
			wantErr: "12 lowercase hexadecimal digits",
		},
		{
			name: "a date in another zone",
			tag:  "v0.15.0", commit: "0123456789ab", date: "2026-11-19T10:20:30+01:00",
			wantErr: "RFC 3339",
		},
		{
			name: "a date without its seconds",
			tag:  "v0.15.0", commit: "0123456789ab", date: "2026-11-19T10:20Z",
			wantErr: "RFC 3339",
		},
		{
			name: "a tag with no commit",
			tag:  "v0.15.0", date: "2026-11-19T10:20:30Z",
			wantErr: "are given together",
		},
		{
			name: "a tag with no date",
			tag:  "v0.15.0", commit: "0123456789ab",
			wantErr: "are given together",
		},
		{
			name:   "a commit and a date with no tag",
			commit: "0123456789ab", date: "2026-11-19T10:20:30Z",
			wantErr: "are given together",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := moduleLDFlags(tc.tag, tc.commit, tc.date)

			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("moduleLDFlags(%q, %q, %q) = %q, want a refusal holding %q: the module is stamped with a release's three values, and a stamp the release cannot make must fail the build",
						tc.tag, tc.commit, tc.date, got, tc.wantErr)
				}

				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("moduleLDFlags(%q, %q, %q) = %v, want a refusal holding %q", tc.tag, tc.commit, tc.date, err, tc.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatalf("moduleLDFlags(%q, %q, %q): %v, want no error", tc.tag, tc.commit, tc.date, err)
			}

			if len(got) != len(tc.want) {
				t.Fatalf("moduleLDFlags(%q, %q, %q) = %q, want %q: the module's -X flags are exactly the three variables .goreleaser.yaml's ldflags set, and none for an untagged build",
					tc.tag, tc.commit, tc.date, got, tc.want)
			}

			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("moduleLDFlags(%q, %q, %q) = %q, want %q (-want +got at %d: %q, want %q)",
						tc.tag, tc.commit, tc.date, got, tc.want, i, got[i], tc.want[i])
				}
			}
		})
	}
}

// TestStampFlagsAreRefused pins the builder's two new inputs, -commit and
// -date, next to the -version flag it already takes, and that a stamp which is
// not whole or not well formed is refused before any go command runs: the
// release's step feeds all three through env: (SITE_VERSION, SITE_COMMIT and
// SITE_DATE), so a workflow that forgets one fails here, at once, rather than
// after a ten-second WebAssembly build with a module that prints another
// version line.
func TestStampFlagsAreRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// flags are the stamp's flags, without -out and -archive, which every
		// run is given.
		flags   []string
		wantErr string
	}{
		{
			name:    "a commit and a date with no version",
			flags:   []string{"-commit", "0123456789ab", "-date", "2026-11-19T10:20:30Z"},
			wantErr: "are given together",
		},
		{
			name:    "a version and a date with no commit",
			flags:   []string{"-version", "v0.15.0", "-date", "2026-11-19T10:20:30Z"},
			wantErr: "are given together",
		},
		{
			name:    "a version and a commit with no date",
			flags:   []string{"-version", "v0.15.0", "-commit", "0123456789ab"},
			wantErr: "are given together",
		},
		{
			name:    "a commit that is no fixed cut",
			flags:   []string{"-version", "v0.15.0", "-commit", "0123456789a", "-date", "2026-11-19T10:20:30Z"},
			wantErr: "12 lowercase hexadecimal digits",
		},
		{
			name:    "a date that is no RFC 3339 UTC date",
			flags:   []string{"-version", "v0.15.0", "-commit", "0123456789ab", "-date", "2026-11-19 10:20:30"},
			wantErr: "RFC 3339",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			args := append([]string{
				"-out", filepath.Join(dir, "site"),
				"-archive", filepath.Join(dir, "shift2eu-site.tar.gz"),
			}, tc.flags...)

			err := run(t.Context(), args, io.Discard)
			if err == nil {
				t.Fatalf("run(%q) = nil, want a refusal holding %q: a stamp that is not whole stops the build before any go command runs", args, tc.wantErr)
			}

			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("run(%q) = %v, want a refusal holding %q", args, err, tc.wantErr)
			}
		})
	}
}

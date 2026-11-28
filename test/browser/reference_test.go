//go:build browser && !js

package browser_test

import (
	"errors"
	"strings"
	"testing"
)

// This file pins which CLI the smoke test compares the page against (PRD #584
// milestone 2, the *Browser* and *Release* criteria): the CLI built from this
// checkout for a bundle the recipe built, and the released linux/amd64 CLI for a
// bundle a release built, whose module ci/sitebuild stamped. The release's
// `site-browser` job passes that binary in referenceEnv, so a release's run
// compares a stamped module with a stamped CLI and the same version line, and no
// run compares a stamped module with an unstamped build of the checkout.

// TestATaggedBundleNeedsTheReleasedCLI pins the harness's refusal: a bundle whose
// manifest.json names a release tag is a release's bundle, its module is stamped,
// and the unstamped CLI `buildCLI` makes would print `shift2eu dev (commit none,
// built unknown)` where the module prints the release's version, commit and date.
// Such a run must fail with a message naming the variable that carries the
// released CLI, never compare two different version lines. An untagged bundle
// needs nothing: both sides print the development values.
func TestATaggedBundleNeedsTheReleasedCLI(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// version is the version manifest.json names.
		version string
		// reference is the CLI path the harness was given, "" for none.
		reference string
		// wantProblem is a fragment of the refusal the harness must give, and
		// "" when the harness may run.
		wantProblem string
	}{
		{name: "an untagged bundle needs no released CLI", version: "dev"},
		{name: "a tagged bundle with no released CLI", version: "v0.15.0", wantProblem: referenceEnv},
		{name: "a pre-release's bundle with no released CLI", version: "v0.15.0-rc.1", wantProblem: referenceEnv},
		{name: "a tagged bundle with the released CLI", version: "v0.15.0", reference: "bin/release-cli/shift2eu"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problem, ok := referenceProblem(tc.version, tc.reference)

			if want := tc.wantProblem == ""; ok != want {
				t.Fatalf("referenceProblem(%q, %q) = %q, %v, want the run refused: %v: a bundle whose manifest.json names a tag is a release's, with a stamped module, so the unstamped CLI of this checkout is no reference and the run must name %s instead",
					tc.version, tc.reference, problem, ok, !want, referenceEnv)
			}

			if tc.wantProblem != "" && !strings.Contains(problem, tc.wantProblem) {
				t.Errorf("referenceProblem(%q, %q) = %q, want a refusal naming %q", tc.version, tc.reference, problem, tc.wantProblem)
			}
		})
	}
}

// TestTheReleasedCLIIsTheReference pins that a run given the released CLI compares
// against that binary and builds nothing, and that a run given none builds the
// checkout's CLI as it always has: the release's bundle must be compared with the
// binary the release published, never with a fresh build of another commit.
func TestTheReleasedCLIIsTheReference(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// reference is the CLI path the harness was given, "" for none.
		reference string
		// built is the path buildCLI returns, and buildErr its failure.
		built    string
		buildErr error
		want     string
		wantErr  bool
	}{
		{
			name:      "a release's bundle runs the released CLI",
			reference: "/releases/v0.15.0/shift2eu", built: "/checkout/shift2eu",
			want: "/releases/v0.15.0/shift2eu",
		},
		{
			name:  "an untagged bundle builds the checkout's CLI",
			built: "/checkout/shift2eu", want: "/checkout/shift2eu",
		},
		{
			name:     "a failed build is reported",
			buildErr: errors.New("go build ./cmd/shift2eu: exit status 1"), wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			built := false

			got, err := referenceOrBuilt(tc.reference, func() (string, error) {
				built = true

				return tc.built, tc.buildErr
			})

			if tc.wantErr {
				if err == nil {
					t.Fatalf("referenceOrBuilt(%q, ...) = %q, want the build's failure: the parity test cannot run without a CLI", tc.reference, got)
				}

				return
			}

			if err != nil {
				t.Fatalf("referenceOrBuilt(%q, ...): %v, want no error", tc.reference, err)
			}

			if got != tc.want {
				t.Errorf("referenceOrBuilt(%q, ...) = %q, want %q", tc.reference, got, tc.want)
			}

			if wantBuilt := tc.reference == ""; built != wantBuilt {
				t.Errorf("referenceOrBuilt(%q, ...) built the CLI: %v, want %v: a run given the released CLI compares against it and builds nothing", tc.reference, built, wantBuilt)
			}
		})
	}
}

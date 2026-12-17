package github_test

// Group: the checks job's tool outputs (issue #1044, design Question B,
// decision B7). LoadToolOutputs reads only the fixed relative names under the
// decrypted checks' results directory, with any regular *.json under
// binary-vulnerabilities; an absent file contributes no key, a stray file is
// never loaded, and a symlink, a directory or a file over the 16 MiB cap is
// refused whole with publish.CheckToolOutput.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/github"
	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// toolOutputCap is the 16 MiB cap of one tool output file.
const toolOutputCap = 16 << 20

// writeToolOutput writes data at the relative path under dir, making its
// parent directories.
func writeToolOutput(t *testing.T, dir, rel string, data []byte) {
	t.Helper()

	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("make the directory of %s: %v", rel, err)
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// TestLoadToolOutputsReadsOnlyTheFixedFiles pins what LoadToolOutputs loads:
// every fixed name, any regular *.json under binary-vulnerabilities (not a
// non-json file or a directory named .json), no key for an absent file, and
// no stray file in a fixed folder.
func TestLoadToolOutputsReadsOnlyTheFixedFiles(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// files are the relative paths and their contents under the directory.
		files map[string]string
		// want is the map LoadToolOutputs must return.
		want map[string]string
	}{
		{
			name: "every fixed name and every archive under binary-vulnerabilities",
			files: map[string]string{
				"workflows/zizmor.json":                   `[{"ident":"template-injection"}]`,
				"workflows/actionlint.json":               `[]`,
				"scorecard/scorecard.json":                `{"checks":[]}`,
				"govulncheck/module.json":                 `{"config":{}}`,
				"osv-scanner/scan.json":                   `{"results":[]}`,
				"binary-vulnerabilities/linux-amd64.json": `{"config":{}}`,
				"binary-vulnerabilities/linux-arm64.json": `{"config":{}}`,
				"image-scan/image.json":                   `{"SchemaVersion":2}`,
				"image-scan/sbom.json":                    `{"SchemaVersion":2}`,
				"gitleaks/history.json":                   `[]`,
			},
			want: map[string]string{
				"workflows/zizmor.json":                   `[{"ident":"template-injection"}]`,
				"workflows/actionlint.json":               `[]`,
				"scorecard/scorecard.json":                `{"checks":[]}`,
				"govulncheck/module.json":                 `{"config":{}}`,
				"osv-scanner/scan.json":                   `{"results":[]}`,
				"binary-vulnerabilities/linux-amd64.json": `{"config":{}}`,
				"binary-vulnerabilities/linux-arm64.json": `{"config":{}}`,
				"image-scan/image.json":                   `{"SchemaVersion":2}`,
				"image-scan/sbom.json":                    `{"SchemaVersion":2}`,
				"gitleaks/history.json":                   `[]`,
			},
		},
		{
			name: "an absent fixed file leaves no key",
			files: map[string]string{
				"workflows/zizmor.json": `[]`,
			},
			want: map[string]string{
				"workflows/zizmor.json": `[]`,
			},
		},
		{
			name:  "an empty directory reads no key",
			files: map[string]string{},
			want:  map[string]string{},
		},
		{
			name: "a stray file in a fixed folder is not loaded",
			files: map[string]string{
				"workflows/stray.json":   `[]`,
				"scorecard/other.json":   `{}`,
				"govulncheck/extra.json": `{}`,
				"osv-scanner/extra.json": `{}`,
				"image-scan/extra.json":  `{}`,
				"gitleaks/extra.json":    `[]`,
			},
			want: map[string]string{},
		},
		{
			name: "binary-vulnerabilities lists only regular json files",
			files: map[string]string{
				"binary-vulnerabilities/linux-amd64.json":        `{"config":{}}`,
				"binary-vulnerabilities/notes.txt":               `not json`,
				"binary-vulnerabilities/nested.json/inside.json": `{"nested":true}`,
			},
			want: map[string]string{
				"binary-vulnerabilities/linux-amd64.json": `{"config":{}}`,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			for rel, content := range tc.files {
				writeToolOutput(t, dir, rel, []byte(content))
			}

			got, err := github.LoadToolOutputs(dir)
			if err != nil {
				t.Fatalf("LoadToolOutputs(%s) = %v, want no error", dir, err)
			}

			want := make(publish.ToolOutputs, len(tc.want))
			for rel, content := range tc.want {
				want[rel] = []byte(content)
			}

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("LoadToolOutputs(%s) mismatch (-want +got):\n%s", dir, diff)
			}
		})
	}
}

// TestLoadToolOutputsRefusesAFileOutsideTheRules pins fail-closed reading: a
// fixed file that is a symbolic link, a directory or over the 16 MiB cap
// refuses the whole load with publish.CheckToolOutput (ErrResultInvalid,
// exit 3).
func TestLoadToolOutputsRefusesAFileOutsideTheRules(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		// breakIt builds the directory and the offending tool output.
		breakIt func(t *testing.T) string
	}{
		{
			name: "a symbolic link",
			breakIt: func(t *testing.T) string {
				t.Helper()

				dir := t.TempDir()
				target := filepath.Join(dir, "target.json")
				if err := os.WriteFile(target, []byte(`[]`), 0o600); err != nil {
					t.Fatalf("write %s: %v", target, err)
				}

				path := filepath.Join(dir, "workflows", "zizmor.json")
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatalf("make %s: %v", filepath.Dir(path), err)
				}

				if err := os.Symlink(target, path); err != nil {
					t.Fatalf("link %s: %v", path, err)
				}

				return dir
			},
		},
		{
			name: "a directory named like a tool output",
			breakIt: func(t *testing.T) string {
				t.Helper()

				dir := t.TempDir()
				path := filepath.Join(dir, "workflows", "zizmor.json")
				if err := os.MkdirAll(path, 0o700); err != nil {
					t.Fatalf("make %s: %v", path, err)
				}

				return dir
			},
		},
		{
			name: "a file over the 16 MiB cap",
			breakIt: func(t *testing.T) string {
				t.Helper()

				dir := t.TempDir()
				path := filepath.Join(dir, "workflows", "zizmor.json")
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatalf("make %s: %v", filepath.Dir(path), err)
				}

				f, err := os.Create(path)
				if err != nil {
					t.Fatalf("create %s: %v", path, err)
				}

				if err := f.Truncate(toolOutputCap + 1); err != nil {
					t.Fatalf("truncate %s: %v", path, err)
				}

				if err := f.Close(); err != nil {
					t.Fatalf("close %s: %v", path, err)
				}

				return dir
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := tc.breakIt(t)

			outputs, err := github.LoadToolOutputs(dir)
			if !errors.Is(err, publish.ErrResultInvalid) {
				t.Fatalf("LoadToolOutputs(%s) = %v, %v, want an error wrapping ErrResultInvalid", dir, outputs, err)
			}

			summary := publish.OutcomeOf(err).Summary()
			if !strings.Contains(summary, "a tool output not one regular file under the cap") {
				t.Errorf("LoadToolOutputs(%s): summary %q does not hold the fixed phrase", dir, summary)
			}

			if code := publish.OutcomeOf(err).Code(); code != 3 {
				t.Errorf("LoadToolOutputs(%s): the error's outcome is %d, want 3", dir, code)
			}
		})
	}
}

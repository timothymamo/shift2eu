// Pins check.PinnedNodeVersion, the reader through which pienvdenyload_test.go
// names the Node ci.yml's test-arch job pins and the pin tests hold ci.yml's
// test-arch job and release.yml's Test job to one release (issues #554, #913):
// the line it reads, the Renovate rule it requires above that line, and every
// document it refuses.
//
// No workflow pins a Node by reading another document any more (issue #913):
// each workflow that installs one holds its own NODE_VERSION, with the rule
// that moves it on the line above, and the pin tests hold the two workflows to
// one release. The cases below hold the reader to that shape, so a looser
// pattern - one that reads a value the step would have to unquote, a document
// with two pins, a pin with no rule above it - fails here rather than letting a
// Renovate update move one workflow's Node and leave the other's.
package check_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/architecture/internal/check"
)

// The workflows whose Node pins this file reads, by path from this package.
const (
	ciWorkflowPath      = "../../../../.github/workflows/ci.yml"
	releaseWorkflowPath = "../../../../.github/workflows/release.yml"
)

// nodeRelease is the form the pin step requires of the release it installs: one
// X.Y.Z release and nothing else.
var nodeRelease = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// nodePinDoc is the fixture the cases that change one part of the pin start
// from: the pin step as ci.yml's test-arch job and release.yml's Test job write
// it, the release in the step's env: with the Renovate rule above it, and the
// step after it, whose NODE_VERSION is the expression and not a second pin.
const nodePinDoc = `jobs:
  test:
    name: Test
    steps:
      - name: The Node release the tests run on
        id: node
        env:
          # renovate: datasource=node-version depName=node
          NODE_VERSION: "24.11.1"
        run: |
          set -euo pipefail
          echo "version=${NODE_VERSION}" >> "${GITHUB_OUTPUT}"
      - name: The node on the PATH is the pinned one
        env:
          NODE_VERSION: ${{ steps.node.outputs.version }}
        run: |
          set -euo pipefail
          node --version
`

// TestPinnedNodeVersion pins what check.PinnedNodeVersion reads out of a
// workflow document, and every document it refuses: one whose pin line is
// missing, whose value is empty, which holds the line but no Renovate rule
// directly above it, which holds two pins, and which writes the value in a
// shape YAML would read as something else than the release it names (issues
// #554, #913). A document with two pins must error as a document naming two
// releases does: a rule moves one of them and leaves the other where it was,
// so a reader that returned the first silently would check one Node while the
// workflow installs another.
func TestPinnedNodeVersion(t *testing.T) {
	t.Parallel()

	ci, err := os.ReadFile(filepath.FromSlash(ciWorkflowPath))
	if err != nil {
		t.Fatalf("read %s: %v", ciWorkflowPath, err)
	}

	const (
		pinLine    = "          NODE_VERSION: \"24.11.1\"\n"
		pinComment = "          # renovate: datasource=node-version depName=node\n"
	)

	cases := []struct {
		name string
		// doc is the document to read; nil for ci.yml as it is.
		doc []byte
		// want is the release the document pins; "" when it pins none.
		want string
		// wantRelease says the returned value has to be one non-empty X.Y.Z
		// release: the case of ci.yml itself, whose Node a Renovate update
		// moves, so its version cannot be written here.
		wantRelease bool
		// wantErr is a part of the message of the error the document has to
		// produce; "" when it pins a release.
		wantErr string
	}{
		{name: "ci.yml as it is", wantRelease: true},
		{name: "the pin among the job's steps", doc: []byte(nodePinDoc), want: "24.11.1"},

		// CRLF line ends: the workflow is read line by line, and a checkout
		// that writes CRLF pins the same release.
		{name: "CRLF line ends", doc: []byte(withCRLF(nodePinDoc)), want: "24.11.1"},

		{name: "no pin line", doc: []byte(without(t, without(t, nodePinDoc, pinComment, ""), pinLine, "")), wantErr: "holds no line NODE_VERSION"},
		{name: "no lines at all", doc: []byte(""), wantErr: "holds no line NODE_VERSION"},
		{
			// The step after the pin writes NODE_VERSION as an expression
			// alone, and so does a pin written the same way: neither names a
			// release to move.
			name:    "an expression and no pin",
			doc:     []byte(without(t, nodePinDoc, pinLine, "          NODE_VERSION: ${{ steps.pin.outputs.version }}\n")),
			wantErr: "holds no line NODE_VERSION",
		},
		{
			// A value YAML reads as nothing: the step installs no release.
			name:    "an empty pin",
			doc:     []byte(without(t, nodePinDoc, pinLine, "          NODE_VERSION: \"\"\n")),
			wantErr: "NODE_VERSION is empty",
		},
		{
			// An unquoted 24.10 is the number 24.1 to a YAML reader, and the
			// reader takes the quoted form alone.
			name:    "an unquoted pin",
			doc:     []byte(without(t, nodePinDoc, pinLine, "          NODE_VERSION: 24.11.1\n")),
			wantErr: "holds no line NODE_VERSION",
		},
		{
			name:    "a pin without the Renovate rule above it",
			doc:     []byte(without(t, nodePinDoc, pinComment, "")),
			wantErr: "the line above NODE_VERSION is",
		},
		{
			name:    "a blank line between the rule and the pin",
			doc:     []byte(without(t, nodePinDoc, pinLine, "\n"+pinLine)),
			wantErr: "the line above NODE_VERSION is",
		},
		{
			name:    "the rule with another datasource",
			doc:     []byte(without(t, nodePinDoc, pinComment, "          # renovate: datasource=github-releases depName=node\n")),
			wantErr: "the line above NODE_VERSION is",
		},
		{
			name:    "two pins",
			doc:     []byte(without(t, nodePinDoc, pinLine, pinLine+pinComment+"          NODE_VERSION: \"26.13.1\"\n")),
			wantErr: "2 NODE_VERSION pins, want one",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := tc.doc
			if doc == nil {
				doc = ci
			}

			got, err := check.PinnedNodeVersion(tc.name, doc)

			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("PinnedNodeVersion(the %s document) = %q, want an error holding %q: the pin step refuses that document too (issue #913)", tc.name, got, tc.wantErr)
				}

				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("PinnedNodeVersion(the %s document) error = %q, want a message holding %q: the message names what the document lacks (issue #913)", tc.name, err, tc.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatalf("PinnedNodeVersion(the %s document) error = %v, want the release the document pins (issue #913)", tc.name, err)
			}

			if tc.wantRelease && !nodeRelease.MatchString(got) {
				t.Errorf("PinnedNodeVersion(%s) = %q, want one non-empty X.Y.Z release: the pin step installs it and its check compares node against v%s (issue #548)", ciWorkflowPath, got, got)
			}

			if tc.want != "" && got != tc.want {
				t.Errorf("PinnedNodeVersion(the %s document) = %q, want %q (issue #913)", tc.name, got, tc.want)
			}
		})
	}
}

// TestWorkflowsPinOneNodeRelease holds ci.yml's and release.yml's Node pins to
// one release (issue #913): each workflow holds its own pin, and the same
// TestPiEnvDenyExtensionLoads runs in ci.yml's test-arch job and release.yml's
// Test job, so a release one job installs and the other does not would run the
// same load check on two Nodes - and a skip in either names the release it
// needs as the one loaded.
func TestWorkflowsPinOneNodeRelease(t *testing.T) {
	t.Parallel()

	pins := make(map[string]string, 2)

	for _, workflow := range []struct {
		name, path string
	}{
		{"ci.yml", ciWorkflowPath},
		{"release.yml", releaseWorkflowPath},
	} {
		data, err := os.ReadFile(filepath.FromSlash(workflow.path))
		if err != nil {
			t.Fatalf("read %s: %v", workflow.path, err)
		}

		version, err := check.PinnedNodeVersion(workflow.name, data)
		if err != nil {
			t.Fatalf("%v: each workflow that installs a Node for TestPiEnvDenyExtensionLoads pins it itself, in the NODE_VERSION of the pin step ci.yml's test-arch job and release.yml's Test job write, with the Renovate rule above it (issue #913)", err)
		}

		if !nodeRelease.MatchString(version) {
			t.Errorf("%s pins Node %q, want one X.Y.Z release: the pin step installs it and the check after it compares node against v%s (issue #548)", workflow.path, version, version)
		}

		pins[workflow.path] = version
	}

	if pins[ciWorkflowPath] != pins[releaseWorkflowPath] {
		t.Errorf("ci.yml pins Node %q and release.yml %q, want one release: the same TestPiEnvDenyExtensionLoads runs in ci.yml's test-arch job and release.yml's Test job, and a skip in either names the release it needs as the one it runs on (issue #913)", pins[ciWorkflowPath], pins[releaseWorkflowPath])
	}
}

// without returns doc with old replaced by new, once; it fails the test when
// doc holds no old, so a case that mistypes the fixture cannot pass for the
// wrong reason.
func without(t *testing.T, doc, old, new string) string {
	t.Helper()

	if !strings.Contains(doc, old) {
		t.Fatalf("the fixture holds no %q, so the case that changes it would pin nothing (issue #913)", old)
	}

	return strings.Replace(doc, old, new, 1)
}

// withCRLF returns doc with CRLF line ends.
func withCRLF(doc string) string {
	return strings.ReplaceAll(doc, "\n", "\r\n")
}

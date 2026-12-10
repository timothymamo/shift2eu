package architecture_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// shellcheckPin matches one line of a shellcheck pin, `<key>: "<value>"` whose
// key starts with shellcheck in any case, at any indent: ci.yml's lint-shell
// job's env:.
var shellcheckPin = regexp.MustCompile(`(?m)^\s*((?i:shellcheck)[A-Za-z0-9_]*):\s*"([^"]*)"\s*$`)

// shellcheckDigestVersion matches the digestVersion of a shellcheck digest's
// renovate comment.
var shellcheckDigestVersion = regexp.MustCompile(`(?m)^\s*# renovate: datasource=github-release-attachments depName=koalaman/shellcheck digestVersion=(\S+)\s*$`)

// shellcheckRelease is the form of the release ci.yml pins: one v-prefixed
// X.Y.Z release and nothing else, which is the tag the asset it downloads is
// named after.
var shellcheckRelease = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// shellcheckDigest is the form of the SHA-256 of the asset ci.yml downloads: 64
// hexadecimal digits.
var shellcheckDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// TestShellcheckPinsAgree holds ci.yml's own shellcheck pins to one release
// (issue #164, ADR 0022, issue #913): SHELLCHECK_VERSION is one v-prefixed
// release, SHELLCHECK_SHA256 is the 64-digit SHA-256 of the asset that release
// names for the runner's architecture, and every digest's renovate digestVersion
// is the version itself, the one comment Renovate moves the digest with. CI
// installs that release and refuses the runner's own, so the lint-shell job's
// findings are the ones make lint finds, at one shellcheck and one digest.
func TestShellcheckPinsAgree(t *testing.T) {
	t.Parallel()

	read := func(rel string) string {
		t.Helper()

		data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		return string(data)
	}

	pins := func(rel, doc string) map[string]string {
		t.Helper()

		found := map[string]string{}

		for _, m := range shellcheckPin.FindAllStringSubmatch(doc, -1) {
			if _, ok := found[m[1]]; ok {
				t.Errorf("%s pins %s twice", rel, m[1])
			}

			found[m[1]] = m[2]
		}

		return found
	}

	ci := read(".github/workflows/ci.yml")
	ciPins := pins(".github/workflows/ci.yml", ci)

	want := func(rel string, found map[string]string, key string) string {
		t.Helper()

		value, ok := found[key]
		if !ok || value == "" {
			t.Fatalf("%s pins no %s", rel, key)
		}

		return value
	}

	version := want(".github/workflows/ci.yml", ciPins, "SHELLCHECK_VERSION")
	if !shellcheckRelease.MatchString(version) {
		t.Errorf("ci.yml's SHELLCHECK_VERSION is %q, want one v-prefixed release like v1.2.3: the asset CI downloads is named after it, and the job's own check refuses anything else (issue #913)", version)
	}

	if digest := want(".github/workflows/ci.yml", ciPins, "SHELLCHECK_SHA256"); !shellcheckDigest.MatchString(digest) {
		t.Errorf("ci.yml's SHELLCHECK_SHA256 is %q, want 64 hexadecimal digits, the SHA-256 of shellcheck-%s.linux.x86_64.tar.gz, the architecture CI runs on (issue #913)", digest, version)
	}

	digests := shellcheckDigestVersion.FindAllStringSubmatch(ci, -1)
	if len(digests) != 1 {
		t.Errorf("ci.yml holds %d shellcheck digest renovate comments, want 1, one above each digest: the job downloads one asset, the runner's architecture's (issue #913)", len(digests))
	}

	for _, m := range digests {
		if m[1] != version {
			t.Errorf("ci.yml: a shellcheck digest's renovate comment has digestVersion=%s, want the pinned version %s, the release the job installs: a digest comment naming another version refuses the asset it verified (issue #913)", m[1], version)
		}
	}
}

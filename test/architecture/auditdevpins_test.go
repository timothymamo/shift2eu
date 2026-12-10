package architecture_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// scheduledAuditWorkflow is the scheduled security audit's workflow (PRD #175,
// ADR 0040), which downloads actionlint and gitleaks of its own.
const scheduledAuditWorkflow = ".github/workflows/scheduled-security-audit.yml"

// auditToolPin matches one env: pin of a tool of that workflow, as it writes
// it: a name and a quoted or bare value.
var auditToolPin = regexp.MustCompile(`(?m)^\s*(ACTIONLINT_VERSION|ACTIONLINT_SHA256|GITLEAKS_VERSION|GITLEAKS_SHA256):\s*"?([^"\s]+)"?\s*$`)

// auditToolDigest matches one SHA-256 line of a pinned-tool script.
var auditToolDigest = regexp.MustCompile(`(?m)^sha256_linux_amd64="([0-9a-f]{64})"$`)

// TestScheduledAuditToolPinsMatchTheDevScripts holds the scheduled audit's
// actionlint and gitleaks pins to make lint-core's (docs/adr/0057, CLAUDE.md
// rule 7): every ACTIONLINT_VERSION the workflow pins is the release
// dev/actionlint.sh caches and every ACTIONLINT_SHA256 the linux_amd64 archive's
// digest there, and the same for GITLEAKS_VERSION and GITLEAKS_SHA256 with
// dev/gitleaks.sh. Both copies of each pin are an annotation, and Renovate's
// rules move them in one PR (.github/renovate.json5), so a version or digest
// that drifts here means one of the two runs checks a release the other does
// not, and neither test would say which.
func TestScheduledAuditToolPinsMatchTheDevScripts(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatalf("resolve %q: %v", repoRoot, err)
	}

	read := func(t *testing.T, rel string) string {
		t.Helper()

		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}

		return string(body)
	}

	pins := map[string][]string{}

	for _, m := range auditToolPin.FindAllStringSubmatch(read(t, scheduledAuditWorkflow), -1) {
		pins[m[1]] = append(pins[m[1]], m[2])
	}

	for _, tool := range []struct {
		script  string
		version string
		digest  string
	}{
		{script: "dev/actionlint.sh", version: "ACTIONLINT_VERSION", digest: "ACTIONLINT_SHA256"},
		{script: "dev/gitleaks.sh", version: "GITLEAKS_VERSION", digest: "GITLEAKS_SHA256"},
	} {
		t.Run(tool.script, func(t *testing.T) {
			t.Parallel()

			body := read(t, tool.script)

			version := pinnedVersion.FindStringSubmatch(body)
			if version == nil {
				t.Fatalf("%s holds no version=\"...\" line, so this test cannot say which release the audit must pin", tool.script)
			}

			digest := auditToolDigest.FindStringSubmatch(body)
			if digest == nil {
				t.Fatalf("%s holds no sha256_linux_amd64=\"...\" line, so this test cannot say which digest of the linux_amd64 archive the audit must pin", tool.script)
			}

			want := map[string]string{tool.version: version[1], tool.digest: digest[1]}

			for _, key := range []string{tool.version, tool.digest} {
				got := pins[key]
				if len(got) == 0 {
					t.Errorf("%s pins no %s, want the %s %s caches: the audit installs the same tool make lint-core runs", scheduledAuditWorkflow, key, tool.script, want[key])

					continue
				}

				for _, value := range got {
					if value != want[key] {
						t.Errorf("%s pins %s=%s, but %s caches %s: Renovate's group moves both copies in one PR, so a difference means one run checks a release the other does not", scheduledAuditWorkflow, key, value, tool.script, want[key])
					}
				}
			}
		})
	}
}

// TestScheduledAuditPinRegexpMatchesTheWorkflow guards the scan above against
// passing because it reads nothing: the workflow pins each of the four names,
// quoted and bare alike, and the expressions pick each value out whole.
func TestScheduledAuditPinRegexpMatchesTheWorkflow(t *testing.T) {
	t.Parallel()

	const doc = `    env:
      # renovate: datasource=github-releases depName=gitleaks/gitleaks
      GITLEAKS_VERSION: v9.9.9
      GITLEAKS_SHA256: "1111111111111111111111111111111111111111111111111111111111111111"
      ACTIONLINT_VERSION: v1.2.3
      ACTIONLINT_SHA256: "2222222222222222222222222222222222222222222222222222222222222222"
`

	want := map[string][]string{
		"GITLEAKS_VERSION":   {"v9.9.9"},
		"GITLEAKS_SHA256":    {"1111111111111111111111111111111111111111111111111111111111111111"},
		"ACTIONLINT_VERSION": {"v1.2.3"},
		"ACTIONLINT_SHA256":  {"2222222222222222222222222222222222222222222222222222222222222222"},
	}

	got := map[string][]string{}

	for _, m := range auditToolPin.FindAllStringSubmatch(doc, -1) {
		got[m[1]] = append(got[m[1]], m[2])
	}

	for key, values := range want {
		if !slices.Equal(got[key], values) {
			t.Errorf("auditToolPin reads %s as %q, want %q", key, got[key], values)
		}
	}
}

// Pins issue #791's guard in the "VM tools" workflow: dev/lima.yaml pins otelcol-contrib's archive by a
// per-architecture SHA-256, and until the verify-pins job compared those pins with the archives the release
// publishes, a bump that pinned the digest of the release's `.sha256` file instead of the archive's passed every
// check and failed every VM's provisioning. The job must therefore read the version from dev/lima.yaml, download
// the archive from the release at that tag (never its `.sha256` file), verify it against the release workflow's
// keyless signature, and check the pin against the verified archive - failing the job, and the pull request
// waiting on it, when the signature or the pin does not match.
//
// The workflow is YAML, and the module's dependencies hold no YAML reader, so the test reads it as the job writes
// it, through the job and run-script readers of infraproviderlockworkflow_test.go. It reads files only: it runs
// no cosign, no curl and nothing of the network.
package devenv_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const (
	// vmToolsWorkflow is the workflow whose verify-pins job downloads each asset dev/lima.yaml pins and checks
	// it against its publisher's signature and its pin (ADR 0017).
	vmToolsWorkflow = ".github/workflows/vm-tools.yml"
	// vmToolsPinsJob is that job.
	vmToolsPinsJob = "verify-pins"
	// vmToolsOtelcolArchive is the asset whose name the release publishes per architecture: the one the pin is
	// the digest of, and the one the job must hash rather than the `.sha256` file beside it (issue #791).
	vmToolsOtelcolArchive = `name="otelcol-contrib_${otelcol_version#v}_linux_${arch}.tar.gz"`
	// vmToolsOtelcolRelease is where that name is downloaded from: the release assets of the pinned tag.
	vmToolsOtelcolRelease = "https://github.com/open-telemetry/opentelemetry-collector-releases/releases/download/${otelcol_version}"
	// vmToolsOtelcolDownload is the curl that fetches the archive the release publishes under that name.
	vmToolsOtelcolDownload = `curl -fsSL --retry 3 -o "${dir}/${name}" "${base}/${name}"`
	// vmToolsOtelcolIssuer is the OIDC issuer of the release workflow's keyless signature: the archives are
	// signed by a GitHub Actions workflow, not by a long-lived key.
	vmToolsOtelcolIssuer = "https://token.actions.githubusercontent.com"
	// vmToolsOtelcolIdentity is the workflow that publishes otelcol-contrib's archives, at the tag the pin
	// names: the same identity dev/lima.yaml's own install step verifies in the guest.
	vmToolsOtelcolIdentity = "https://github.com/open-telemetry/opentelemetry-collector-releases/.github/workflows/base-release.yaml@refs/tags/${otelcol_version}"
	// vmToolsOtelcolCheck is the pin check of the verified archive: the pin file's parameter for the
	// architecture the loop is on, compared with that archive's digest.
	vmToolsOtelcolCheck = `check_pin "${dir}/${name}" "otelcolContribSha256${Arch}"`
	// vmToolsOtelcolLoop is the loop that covers both architectures of the pins, so one check cannot leave the
	// other architecture's digest unchecked.
	vmToolsOtelcolLoop = "for arch in amd64 arm64; do"
)

// TestVMToolsWorkflowChecksTheOtelcolPins pins what makes the job's otelcol-contrib check mean something: a
// version read from the pin file, the archive downloaded from that release and not its `.sha256`, the keyless
// signature verified on that archive, the pin checked against it, and a failure of either that fails the job.
func TestVMToolsWorkflowChecksTheOtelcolPins(t *testing.T) {
	t.Parallel()

	job := workflowJobLines(readRepoFile(t, vmToolsWorkflow), vmToolsPinsJob)
	if job == nil {
		t.Fatalf("%s holds no %s job, so nothing checks the otelcol-contrib pins of %s against the archives their release publishes: the wrong pin of issue #791 reaches every VM again",
			vmToolsWorkflow, vmToolsPinsJob, limaTemplateRepoPath)
	}

	script, ok := workflowStepScript(job)
	if !ok {
		t.Fatalf("%s's %s job runs no script, so it checks no pin of %s", vmToolsWorkflow, vmToolsPinsJob, limaTemplateRepoPath)
	}

	for _, problem := range otelcolPinCheckProblems(shellStatements(script)) {
		t.Error(problem)
	}
}

// otelcolPinCheckProblems returns one line per fact the job's otelcol-contrib check breaks, and nothing when
// every fact holds. It reads the statements it is given and nothing else, so a mutated copy of the job can be
// checked the same way the real one is.
func otelcolPinCheckProblems(statements []string) []string {
	var problems []string

	if !slices.ContainsFunc(statements, func(s string) bool {
		return strings.HasPrefix(s, "param otelcolContribVersion ")
	}) {
		problems = append(problems, fmt.Sprintf("%s's %s job never reads dev/lima.yaml's otelcolContribVersion through param, so its check names a version of its own and a bumped pin goes unchecked (issue #791)",
			vmToolsWorkflow, vmToolsPinsJob))
	}

	// The archive comes from the release the pin names, under the name the release gives it: a URL of another
	// tag, or a name of the `.sha256` file, hashes something the pin is not about.
	for _, want := range []struct{ fact, why string }{
		{vmToolsOtelcolArchive, "the archive's own name, as the release publishes it for each architecture"},
		{"base=\"" + vmToolsOtelcolRelease + "\"", "the release assets of the pinned tag as the download's base"},
		{vmToolsOtelcolDownload, "the curl that fetches that archive by that name"},
	} {
		if !slices.Contains(statements, want.fact) {
			problems = append(problems, fmt.Sprintf("%s's %s job holds no `%s`, %s: the file its pin check hashes is then not the archive of the pinned release (issue #791)",
				vmToolsWorkflow, vmToolsPinsJob, want.fact, want.why))
		}
	}

	// A `.sha256` file is the release's digest of the archive, not the archive: its own digest is what the wrong
	// pin of issue #791 was, and checking it would pass whatever the archives hold.
	for _, s := range statements {
		if strings.Contains(s, "otelcol-contrib") && strings.Contains(s, ".sha256") {
			problems = append(problems, fmt.Sprintf("%s's %s job names an otelcol-contrib `.sha256` file (%.90s...): the pin is the archive's digest, never that of the release's `.sha256` file (issue #791)",
				vmToolsWorkflow, vmToolsPinsJob, s))

			break
		}
	}

	verify := slices.IndexFunc(statements, func(s string) bool {
		return strings.HasPrefix(s, "if cosign verify-blob ") && strings.Contains(s, "base-release.yaml")
	})
	if verify < 0 {
		problems = append(problems, fmt.Sprintf("%s's %s job never runs cosign verify-blob against otelcol-contrib's release workflow, so it hashes an archive whose signer it never checked, and a replaced asset under a tag already pinned passes (issue #791, ADR 0017)",
			vmToolsWorkflow, vmToolsPinsJob))

		return problems
	}

	// The signature is the release workflow's keyless one, over the archive itself, from the bundle the release
	// publishes beside it: this is what makes the downloaded file the release's asset.
	for _, want := range []struct{ fact, why string }{
		{`--bundle "${dir}/${name}.sigstore.json"`, "the release's `<asset>.sigstore.json` bundle, the certificate and Rekor inclusion proof the release publishes"},
		{"--certificate-oidc-issuer " + vmToolsOtelcolIssuer, "the keyless OIDC issuer of a GitHub Actions workflow"},
		{"--certificate-identity \"" + vmToolsOtelcolIdentity + "\"", "the workflow that publishes otelcol-contrib's archives, at the tag the pin names"},
		{`"${dir}/${name}"`, "the downloaded archive itself, not a file beside it"},
	} {
		if !strings.Contains(statements[verify], want.fact) {
			problems = append(problems, fmt.Sprintf("%s's %s job's cosign verify-blob of otelcol-contrib names no %s: %s (issue #791)",
				vmToolsWorkflow, vmToolsPinsJob, want.why, want.fact))
		}
	}

	if !slices.ContainsFunc(statements[:verify], func(s string) bool { return s == vmToolsOtelcolLoop }) {
		problems = append(problems, fmt.Sprintf("%s's %s job's otelcol-contrib check runs outside `%s`, so only one architecture's digest is checked and the other's is unchecked for a release whose archives differ per architecture (issue #791)",
			vmToolsWorkflow, vmToolsPinsJob, vmToolsOtelcolLoop))
	}

	// Both arms of the check count: the verified archive is what the pin is compared with, and a signature that
	// does not verify must fail the job, whose last statement exits its `failed`.
	body := ifBody(statements, verify)
	if body == nil {
		problems = append(problems, fmt.Sprintf("%s's %s job's cosign verify-blob of otelcol-contrib is not an `if` statement closed by a `fi`, so whether a failed signature check fails the job cannot be read (issue #791)",
			vmToolsWorkflow, vmToolsPinsJob))

		return problems
	}

	if !slices.Contains(body, vmToolsOtelcolCheck) {
		problems = append(problems, fmt.Sprintf("%s's %s job's otelcol-contrib check never runs `%s` on the archive it verified, so a pin that does not match the archive passes (issue #791)",
			vmToolsWorkflow, vmToolsPinsJob, vmToolsOtelcolCheck))
	}

	if !slices.Contains(body, "failed=1") {
		problems = append(problems, fmt.Sprintf("%s's %s job's otelcol-contrib check sets no failed=1 on a signature that does not verify, so the job exits 0 with the archive unchecked (issue #791)",
			vmToolsWorkflow, vmToolsPinsJob))
	}

	return problems
}

// ifBody returns the statements between the `if` statement at index and the `fi` that closes it, exclusive, and
// nil when no `fi` closes it in the statements it is given.
func ifBody(statements []string, index int) []string {
	for i := index + 1; i < len(statements); i++ {
		if statements[i] == "fi" {
			return statements[index+1 : i]
		}
	}

	return nil
}

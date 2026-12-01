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
	// vmToolsOtelcolDownload is the download itself: it writes the archive, `${dir}/${name}`, from the release's
	// `${base}/${name}`. Only those two arguments are pinned - what is fetched, and from where - because the
	// curl's other flags (https only, its deadlines) belong to TestInfraWorkflowCurlsHaveTimeouts, which pins
	// them on every curl of every downloading workflow, ci.yml's and the scheduled audit's included (issues
	// #434 and #795).
	vmToolsOtelcolDownload = `-o "${dir}/${name}" "${base}/${name}"`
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
	// vmToolsExitFailed is the job's last statement: what it recorded of a failed check is what the job exits, so
	// a failure anywhere in it fails the pull request waiting on it.
	vmToolsExitFailed = `exit "${failed}"`
)

// TestVMToolsWorkflowChecksTheOtelcolPins pins what makes the job's otelcol-contrib check mean something: a
// version read from the pin file, the archive downloaded from that release and not its `.sha256`, the keyless
// signature verified on that archive, the pin checked against it, and a failure of either that fails the job.
func TestVMToolsWorkflowChecksTheOtelcolPins(t *testing.T) {
	t.Parallel()

	for _, problem := range otelcolPinCheckProblems(vmToolsPinCheckStatements(t)) {
		t.Error(problem)
	}
}

// vmToolsPinCheckStatements returns the statements the verify-pins job's run script holds, as the shell reads
// them: the input of the checker, both of the job that is in the tree and of a mutated copy of it.
func vmToolsPinCheckStatements(t *testing.T) []string {
	t.Helper()

	job := workflowJobLines(readRepoFile(t, vmToolsWorkflow), vmToolsPinsJob)
	if job == nil {
		t.Fatalf("%s holds no %s job, so nothing checks the pins of %s against the assets their releases publish: the wrong pin of issue #791 reaches every VM again",
			vmToolsWorkflow, vmToolsPinsJob, limaTemplateRepoPath)
	}

	script, ok := workflowStepScript(job)
	if !ok {
		t.Fatalf("%s's %s job runs no script, so it checks no pin of %s", vmToolsWorkflow, vmToolsPinsJob, limaTemplateRepoPath)
	}

	return shellStatements(script)
}

// otelcolPinCheckProblems returns one line per fact the job's otelcol-contrib check breaks, and nothing when
// every fact holds. It reads the statements it is given and nothing else, so a mutated copy of the job can be
// checked the same way the real one is.
func otelcolPinCheckProblems(statements []string) []string {
	var problems []string

	// The job's last statement exits what it recorded. A check that sets failed=1 and then ends anywhere else -
	// on the loop's `done`, on a last command of its own - exits 0, and the pull request waiting on it passes with
	// an asset it never checked.
	last := ""
	if len(statements) > 0 {
		last = statements[len(statements)-1]
	}

	if last != vmToolsExitFailed {
		problems = append(problems, fmt.Sprintf("%s's %s job's last statement is `%s`, want `%s`, so a failure the job recorded never reaches its exit status and the pull request passes with an unchecked or replaced asset (issue #791)",
			vmToolsWorkflow, vmToolsPinsJob, last, vmToolsExitFailed))
	}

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
	} {
		if !slices.Contains(statements, want.fact) {
			problems = append(problems, fmt.Sprintf("%s's %s job holds no `%s`, %s: the file its pin check hashes is then not the archive of the pinned release (issue #791)",
				vmToolsWorkflow, vmToolsPinsJob, want.fact, want.why))
		}
	}

	// What that download writes is the archive itself, from that base. Its curl flags are not pinned here: they
	// change for reasons of their own (issue #434's deadlines), and the file and its source do not.
	if !slices.ContainsFunc(statements, func(s string) bool { return strings.Contains(s, vmToolsOtelcolDownload) }) {
		problems = append(problems, fmt.Sprintf("%s's %s job holds no download `%s`, the file and the base that fetch the archive of the pinned release: the file its pin check hashes is then not the archive (issue #791)",
			vmToolsWorkflow, vmToolsPinsJob, vmToolsOtelcolDownload))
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

// TestVMToolsPinCheckCatchesTheRegressions feeds otelcolPinCheckProblems mutated copies of the verify-pins job's
// script: each mutation is a way the job stopped catching issue #791's wrong pin, and the checker must report
// every one of them. Without this table the checker's own tests are green on a job they were written beside -
// the mutation that removes the whole block is the regression the job was added for.
func TestVMToolsPinCheckCatchesTheRegressions(t *testing.T) {
	t.Parallel()

	statements := vmToolsPinCheckStatements(t)

	if problems := otelcolPinCheckProblems(statements); len(problems) > 0 {
		t.Fatalf("%s's %s job does not pass the checker these mutations start from, so they pin nothing:\n%s",
			vmToolsWorkflow, vmToolsPinsJob, strings.Join(problems, "\n"))
	}

	cases := []struct {
		name string
		// mutate returns the job's statements with one fact broken.
		mutate func(t *testing.T, statements []string) []string
		// want is the text of the problem the mutation must be reported as: the fact it broke.
		want string
	}{
		{
			name:   "the-otelcol-block-removed",
			mutate: statementsWithoutOtelcolBlock,
			want:   "never runs cosign verify-blob",
		},
		{
			name:   "the-release-s-sha256-file-downloaded-instead-of-the-archive",
			mutate: statementsDownloadingTheSha256File,
			want:   "`.sha256`",
		},
		{
			name:   "a-download-that-writes-another-file-than-the-archive",
			mutate: statementsWritingAnotherFile,
			want:   "the file and the base that fetch the archive",
		},
		{
			name:   "a-check-that-records-no-failed",
			mutate: statementsWithoutTheFailedFlag,
			want:   "sets no failed=1",
		},
		{
			name:   "the-check-outside-the-architecture-loop",
			mutate: statementsOutsideTheArchitectureLoop,
			want:   "runs outside",
		},
		{
			name:   "a-script-that-does-not-exit-its-failed",
			mutate: statementsWithoutTheExit,
			want:   "`exit \"${failed}\"`",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			problems := otelcolPinCheckProblems(tc.mutate(t, slices.Clone(statements)))
			if len(problems) == 0 {
				t.Fatalf("%s's %s job with %s reported no problem, want at least one: the checker passes a job that no longer catches issue #791's wrong pin",
					vmToolsWorkflow, vmToolsPinsJob, tc.name)
			}

			if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, tc.want) }) {
				t.Errorf("%s's %s job with %s is reported, but no problem holds %q, so it is reported for another reason than the broken fact:\n%s",
					vmToolsWorkflow, vmToolsPinsJob, tc.name, tc.want, strings.Join(problems, "\n"))
			}
		})
	}
}

// statementsWithoutOtelcolBlock drops the job's otelcol-contrib block, from the archive's name to the `fi` that
// closes its check: the job as it was before issue #791, which checked cosign and gh and nothing else.
func statementsWithoutOtelcolBlock(t *testing.T, statements []string) []string {
	t.Helper()

	start := slices.Index(statements, vmToolsOtelcolArchive)
	if start < 0 {
		t.Fatalf("the %s job holds no `%s`, so there is no otelcol-contrib block to remove: %v",
			vmToolsPinsJob, vmToolsOtelcolArchive, statements)
	}

	for i := start; i < len(statements); i++ {
		if statements[i] == "fi" {
			return slices.Concat(statements[:start], statements[i+1:])
		}
	}

	t.Fatalf("the %s job's otelcol-contrib block at %d is closed by no `fi`, so the script is not the job this table was written for: %v",
		vmToolsPinsJob, start, statements)

	return nil
}

// statementsDownloadingTheSha256File renames the asset the job downloads to the release's `<archive>.sha256`
// file: the digest of that file is what issue #791's wrong pin was, and checking it passes whatever the archive
// holds.
func statementsDownloadingTheSha256File(t *testing.T, statements []string) []string {
	t.Helper()

	name := slices.Index(statements, vmToolsOtelcolArchive)
	if name < 0 {
		t.Fatalf("the %s job holds no `%s`, so there is no archive name to point at the `.sha256` file: %v",
			vmToolsPinsJob, vmToolsOtelcolArchive, statements)
	}

	mutated := slices.Clone(statements)
	mutated[name] = `name="otelcol-contrib_${otelcol_version#v}_linux_${arch}.tar.gz.sha256"`

	return mutated
}

// statementsWritingAnotherFile makes the archive's download write `${dir}/asset` instead of the archive named by
// `${dir}/${name}`: the file the job then verifies and hashes is not the one it fetched under that name, so the
// download the pin check relies on is broken without any `.sha256` file being named.
func statementsWritingAnotherFile(t *testing.T, statements []string) []string {
	t.Helper()

	download := slices.IndexFunc(statements, func(s string) bool {
		return strings.Contains(s, vmToolsOtelcolDownload)
	})
	if download < 0 {
		t.Fatalf("the %s job holds no download `%s`, so there is none to write another file: %v",
			vmToolsPinsJob, vmToolsOtelcolDownload, statements)
	}

	mutated := slices.Clone(statements)
	mutated[download] = strings.Replace(mutated[download], `-o "${dir}/${name}"`, `-o "${dir}/asset"`, 1)

	return mutated
}

// statementsWithoutTheFailedFlag drops the `failed=1` the otelcol-contrib check's own `if` sets: the job then
// records the failure of a signature that does not verify nowhere, and exits 0 with the archive unchecked.
func statementsWithoutTheFailedFlag(t *testing.T, statements []string) []string {
	t.Helper()

	verify := otelcolVerifyIndex(t, statements)

	body := ifBody(statements, verify)
	if body == nil {
		t.Fatalf("the %s job's otelcol-contrib verify-blob at %d is closed by no `fi`, so its arms cannot be mutated: %v",
			vmToolsPinsJob, verify, statements)
	}

	dropped := slices.Index(body, "failed=1")
	if dropped < 0 {
		t.Fatalf("the %s job's otelcol-contrib check sets no failed=1, so there is none to drop: %v",
			vmToolsPinsJob, body)
	}

	return slices.Delete(slices.Clone(statements), verify+1+dropped, verify+2+dropped)
}

// statementsOutsideTheArchitectureLoop drops the `for arch in amd64 arm64; do` that puts the check inside the loop
// over the pins' architectures: one architecture's digest is then checked and the other's never is.
func statementsOutsideTheArchitectureLoop(t *testing.T, statements []string) []string {
	t.Helper()

	loop := slices.Index(statements, vmToolsOtelcolLoop)
	if loop < 0 {
		t.Fatalf("the %s job holds no `%s`, so the check is outside the loop already: %v",
			vmToolsPinsJob, vmToolsOtelcolLoop, statements)
	}

	return slices.Delete(slices.Clone(statements), loop, loop+1)
}

// statementsWithoutTheExit drops the job's last statement, `exit "${failed}"`: the job records a failed check
// and then ends on the loop's `done`, which is 0.
func statementsWithoutTheExit(t *testing.T, statements []string) []string {
	t.Helper()

	if len(statements) == 0 {
		t.Fatalf("the %s job's script runs no statement, so there is no exit to drop", vmToolsPinsJob)
	}

	if last := statements[len(statements)-1]; last != vmToolsExitFailed {
		t.Fatalf("the %s job's last statement is `%s`, want `%s` for this mutation to mean what it says: %v",
			vmToolsPinsJob, last, vmToolsExitFailed, statements)
	}

	return slices.Delete(slices.Clone(statements), len(statements)-1, len(statements))
}

// otelcolVerifyIndex returns the index of the job's `if cosign verify-blob` of otelcol-contrib's release
// workflow: the statement the check's arms hang on.
func otelcolVerifyIndex(t *testing.T, statements []string) int {
	t.Helper()

	index := slices.IndexFunc(statements, func(s string) bool {
		return strings.HasPrefix(s, "if cosign verify-blob ") && strings.Contains(s, "base-release.yaml")
	})
	if index < 0 {
		t.Fatalf("the %s job runs no `if cosign verify-blob` against otelcol-contrib's release workflow, so there is no check to mutate: %v",
			vmToolsPinsJob, statements)
	}

	return index
}

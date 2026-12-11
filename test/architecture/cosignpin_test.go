package architecture_test

import (
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/test/internal/yamlread"
)

// cosignPinWorkflow is the workflow that checks the audit's cosign pin against
// cosign's own signed release (issue #943, ADR 0040's #943 amendment).
const cosignPinWorkflow = ".github/workflows/cosign-pin.yml"

// cosignPinReads is the workflow cosign-pin.yml reads COSIGN_VERSION and
// COSIGN_SHA256 from: the scheduled security audit's, so the pin the audit
// downloads cosign by exists once (issue #943).
const cosignPinReads = ".github/workflows/scheduled-security-audit.yml"

// cosignPinJob is cosign-pin.yml's one job.
const cosignPinJob = "verify-cosign-pin"

// cosignPinInstallerPin is the sigstore/cosign-installer commit the workflow
// installs cosign with: the action verifies the cosign it installs, so it must be
// pinned by digest like every other action (issue #943).
const cosignPinInstallerPin = "sigstore/cosign-installer@881c63bd87e38389154debd8331404ce7ca8a3ab"

// TestCosignPinWorkflow holds cosign-pin.yml's invariants (issue #943): the
// audit's cosign is authentic because its SHA-256 is COSIGN_SHA256, so that pin
// is checked against what cosign signed, with the identity cosign's releases are
// signed by, before the asset is trusted. The workflow runs on every pull
// request, and a pull request runs its own copy of it, so an edit that weakens
// the check would pass its own run unseen: this test is what fails instead, in
// make check, unless the edit changes it too, which shows in the PR's diff
// (ADR 0040's #943 amendment; the same limit as ADR 0033's Claude Code pin).
func TestCosignPinWorkflow(t *testing.T) {
	t.Parallel()

	raw := readRepositoryFile(t, cosignPinWorkflow)
	lines, err := yamlread.SplitLines(raw)
	if err != nil {
		t.Fatalf("read %s: %v: the workflow is a YAML document this test reads (issue #943)", cosignPinWorkflow, err)
	}

	// on: names pull_request with no filter below or beside it: a path-filtered
	// workflow reports nothing on the pull requests outside its paths, so the
	// maintainer could never make its job a required check (ADR 0040).
	on, err := yamlread.Walk(lines, "on")
	if err != nil {
		t.Fatalf("%s has no on: trigger block: %v (issue #943)", cosignPinWorkflow, err)
	}

	triggers, err := yamlread.Mapping(on)
	if err != nil {
		t.Fatalf("%s: on: %v (issue #943)", cosignPinWorkflow, err)
	}

	pullRequest := -1

	for i, trigger := range triggers {
		if trigger.Key == "pull_request" {
			pullRequest = i
		}
	}

	switch {
	case pullRequest < 0:
		t.Errorf("%s does not run on pull_request: the check must report on every pull request, so that it can be a required check (ADR 0040, issue #943)", cosignPinWorkflow)
	case triggers[pullRequest].Value != "" || len(triggers[pullRequest].Block) != 0:
		t.Errorf("%s runs on pull_request with a filter (%q, %d lines below it): a paths filter reports nothing on the pull requests outside its paths, so the check could not be required (ADR 0040, issue #943)",
			cosignPinWorkflow, triggers[pullRequest].Value, len(triggers[pullRequest].Block))
	}

	// permissions: {} at the top level, so no scope reaches a job that does not
	// ask for it. The reader refuses {} as a scalar, so the line's own value is
	// what this reads.
	if got := cosignPinTopLevelPermission(t, lines); got != "{}" {
		t.Errorf("%s's top-level permissions: is %q, want {}: every scope the job needs is in the job's own permissions: (ADR 0040, issue #943)", cosignPinWorkflow, got)
	}

	// The job reads the checksums file and the release's attestation with
	// contents: read, and nothing else.
	got, err := cosignPinJobPermissions(lines)
	if err != nil {
		t.Fatalf("%s: %v (issue #943)", cosignPinWorkflow, err)
	}

	if want := map[string]string{"contents": "read"}; !equalStringMap(got, want) {
		t.Errorf("%s's %s job holds permissions: %q, want exactly %q: the check reads the release and its attestation and writes nothing (ADR 0040, issue #943)",
			cosignPinWorkflow, cosignPinJob, got, want)
	}

	// The checkout keeps no credentials: the step's own token is not needed by
	// the check, and nothing later in the job may reuse it (ADR 0040).
	steps := cosignPinSteps(t, lines)
	if !cosignPinCheckoutKeepsNoCredentials(t, steps) {
		t.Errorf("%s's checkout step has no with: persist-credentials: false: the job needs the repository's files and no push credential (ADR 0040, issue #943)", cosignPinWorkflow)
	}

	if !cosignPinStepUses(t, steps, cosignPinInstallerPin) {
		t.Errorf("%s runs no %s: cosign verifies the checksums file with the release's signing identity, and the cosign that does it is the action's own, pinned by digest, never the binary the pin is about (ADR 0040, issue #943)",
			cosignPinWorkflow, cosignPinInstallerPin)
	}

	scripts := cosignPinRunScripts(t, raw, steps)
	script := strings.Join(scripts, "\n")

	for _, want := range []struct {
		name string
		text string
	}{
		{
			name: "both values come from the audit's workflow",
			text: "wf=" + cosignPinReads,
		},
		{
			name: "COSIGN_VERSION is read from the audit's workflow as a release tag",
			text: "pin COSIGN_VERSION '^v[0-9]+\\.[0-9]+\\.[0-9]+$'",
		},
		{
			name: "COSIGN_SHA256 is read from the audit's workflow as a lowercase hex SHA-256",
			text: "pin COSIGN_SHA256 '^[0-9a-f]{64}$'",
		},
		{
			name: "the checksums file is verified with its Sigstore bundle",
			text: "if ! cosign verify-blob --bundle \"${dir}/${sums}.sigstore.json\"",
		},
		{
			name: "the verified identity is cosign's keyless signing account",
			text: "--certificate-identity keyless@projectsigstore.iam.gserviceaccount.com",
		},
		{
			name: "the verified issuer is the one cosign's releases are signed with",
			text: "--certificate-oidc-issuer https://accounts.google.com",
		},
		{
			name: "the signed file must hold this version's sbom line",
			text: "sbom=\"${asset}_${version#v}_linux_amd64.sbom.json\"",
		},
		{
			name: "the sbom line is counted in the signed file",
			text: "awk -v f=\"${sbom}\" '$2 == f' \"${dir}/${sums}\"",
		},
		{
			name: "the signed file's one line for the asset is read",
			text: "want=\"$(awk -v f=\"${asset}\" '$2 == f { print $1 }' \"${dir}/${sums}\")\"",
		},
		{
			name: "that line is compared with the pin",
			text: "if [ \"${digest}\" != \"${want}\" ]; then",
		},
		{
			name: "the asset itself is checked against the pin",
			text: "if ! echo \"${digest}  ${dir}/${asset}\" | sha256sum --check --strict -; then",
		},
		{
			name: "GitHub's release attestation is checked for the asset",
			text: "if ! gh release verify-asset \"${version}\" \"${dir}/${asset}\" -R sigstore/cosign; then",
		},
	} {
		if !strings.Contains(script, want.text) {
			t.Errorf("%s's run: script holds no %q: %s (ADR 0040's #943 amendment)", cosignPinWorkflow, want.text, want.name)
		}
	}

	// No ${{ }} expression reaches a run: body: the values the script reads come
	// from the files and the environment it names, as in the audit's workflow.
	for _, body := range scripts {
		for _, line := range strings.Split(body, "\n") {
			if strings.Contains(line, "${{") {
				t.Errorf("%s's run: script holds %q: a ${{ }} expression is expanded before the shell runs, so what it names is no value the script reads, and a pull request could edit it beside the check it hides (ADR 0040, issue #943)",
					cosignPinWorkflow, strings.TrimSpace(line))
			}
		}
	}
}

// cosignPinTopLevelPermission returns the document's top-level permissions:
// value as it is written, the empty string when it has none.
func cosignPinTopLevelPermission(t *testing.T, lines []yamlread.Line) string {
	t.Helper()

	entries, err := yamlread.Mapping(lines)
	if err != nil {
		t.Fatalf("%s's top level: %v (issue #943)", cosignPinWorkflow, err)
	}

	for _, entry := range entries {
		if entry.Key == "permissions" {
			return strings.TrimSpace(entry.Value)
		}
	}

	return ""
}

// cosignPinJobPermissions returns the job's permissions: scopes and their values,
// one entry each.
func cosignPinJobPermissions(lines []yamlread.Line) (map[string]string, error) {
	block, err := yamlread.Walk(lines, "jobs", cosignPinJob, "permissions")
	if err != nil {
		return nil, err
	}

	entries, err := yamlread.Mapping(block)
	if err != nil {
		return nil, err
	}

	got := make(map[string]string, len(entries))

	for _, entry := range entries {
		value, err := yamlread.Single(entry)
		if err != nil {
			return nil, err
		}

		got[entry.Key] = value
	}

	return got, nil
}

// cosignPinSteps returns the job's steps, each step's keys in a map: the step's
// keys are what the checks on the workflow's actions read.
func cosignPinSteps(t *testing.T, lines []yamlread.Line) []map[string]yamlread.Entry {
	t.Helper()

	block, err := yamlread.Walk(lines, "jobs", cosignPinJob, "steps")
	if err != nil {
		t.Fatalf("%s has no jobs.%s.steps: %v: the job's steps are what this test holds (issue #943)", cosignPinWorkflow, cosignPinJob, err)
	}

	items, err := yamlread.Sequence(block)
	if err != nil {
		t.Fatalf("%s: jobs.%s.steps: %v (issue #943)", cosignPinWorkflow, cosignPinJob, err)
	}

	steps := make([]map[string]yamlread.Entry, 0, len(items))

	for _, item := range items {
		entries, err := yamlread.Mapping(item.Lines)
		if err != nil {
			t.Fatalf("%s: jobs.%s.steps: %v (issue #943)", cosignPinWorkflow, cosignPinJob, err)
		}

		keys := make(map[string]yamlread.Entry, len(entries))
		for _, entry := range entries {
			keys[entry.Key] = entry
		}

		steps = append(steps, keys)
	}

	return steps
}

// cosignPinCheckoutKeepsNoCredentials reports whether the workflow's checkout of
// the repository carries persist-credentials: false.
func cosignPinCheckoutKeepsNoCredentials(t *testing.T, steps []map[string]yamlread.Entry) bool {
	t.Helper()

	for _, step := range steps {
		uses, ok := step["uses"]
		if !ok || !strings.HasPrefix(uses.Value, "actions/checkout@") {
			continue
		}

		with, ok := step["with"]
		if !ok {
			return false
		}

		entries, err := yamlread.Mapping(with.Block)
		if err != nil {
			return false
		}

		for _, entry := range entries {
			if entry.Key != "persist-credentials" {
				continue
			}

			value, err := yamlread.Single(entry)
			if err != nil {
				return false
			}

			return value == "false"
		}

		return false
	}

	return false
}

// cosignPinStepUses reports whether one step uses the action, by its exact
// uses: value, which may carry the version comment the pin's line ends with.
func cosignPinStepUses(t *testing.T, steps []map[string]yamlread.Entry, uses string) bool {
	t.Helper()

	for _, step := range steps {
		if entry, ok := step["uses"]; ok && strings.HasPrefix(entry.Value, uses) {
			return true
		}
	}

	return false
}

// cosignPinRunScripts returns the job's run: scripts, as the steps write them.
func cosignPinRunScripts(t *testing.T, raw []byte, steps []map[string]yamlread.Entry) []string {
	t.Helper()

	rawLines := strings.Split(string(raw), "\n")

	var scripts []string

	for _, step := range steps {
		run, ok := step["run"]
		if !ok {
			continue
		}

		script, err := yamlread.LiteralBlock(rawLines, run)
		if err != nil {
			t.Fatalf("%s: run: %v: the step's run: | block is the shell this test reads (issue #943)", cosignPinWorkflow, err)
		}

		scripts = append(scripts, script)
	}

	return scripts
}

// equalStringMap reports whether want and got hold the same keys and values.
func equalStringMap(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}

	for key, value := range want {
		if got[key] != value {
			return false
		}
	}

	return true
}

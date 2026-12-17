package publish_test

// Tool rule ids are bound to the tools' own output (issue #1044, ADR 0040's
// amendment, design Question B, decisions B1-B8). CheckToolRules reads the
// tool JSON files the checks job produced and refuses any finding whose rule
// the tool did not report for that finding's file, commit or check. Private
// findings are bound too, and no refusal echoes the rule, file, anchor or
// commit.
//
// The fixture JSON below is the shape from the tools' docs (Question B's
// per-tool table), to confirm against a run's decrypted results: zizmor's
// json-v1 array (accepting both verbatim_path and given_path), actionlint's
// {{json .}} array, scorecard's checks array, govulncheck's stream of JSON
// objects, osv-scanner's scan JSON, trivy's schema-2 JSON and gitleaks'
// report array.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/timothymamo/shift2eu/ci/auditpublish/internal/publish"
)

// The fixed tool output paths under the checks' results directory.
const (
	toolZizmor      = "workflows/zizmor.json"
	toolActionlint  = "workflows/actionlint.json"
	toolScorecard   = "scorecard/scorecard.json"
	toolGovulncheck = "govulncheck/module.json"
	toolOSVScanner  = "osv-scanner/scan.json"
	toolBinary      = "binary-vulnerabilities/linux-amd64.json"
	toolImage       = "image-scan/image.json"
	toolSBOM        = "image-scan/sbom.json"
	toolGitleaks    = "gitleaks/history.json"

	// The workflows and commits the rows use.
	ciWorkflow      = ".github/workflows/ci.yml"
	releaseWorkflow = ".github/workflows/release.yml"
	neverWorkflow   = ".github/workflows/never.yml"
	otherCommit     = "fedcba9876543210fedcba9876543210fedcba98"
)

// The smallest real-shaped JSON per tool, shape from the tools' docs.
const (
	zizmorFixture = `[
 {"ident":"template-injection","ignored":false,"locations":[{"symbolic":{"key":{"Local":{"verbatim_path":"./.github/workflows/ci.yml"}}}}]},
 {"ident":"dangerous-triggers","ignored":false,"locations":[{"symbolic":{"key":{"Local":{"given_path":"./.github/workflows/release.yml"}}}}]},
 {"ident":"obfuscation","ignored":true,"locations":[{"symbolic":{"key":{"Local":{"verbatim_path":"./.github/workflows/ci.yml"}}}}]}
]`

	actionlintFixture = `[{"message":"m","filepath":".github/workflows/ci.yml","line":3,"column":1,"kind":"expression"}]`

	scorecardFixture = `{"checks":[{"name":"Token-Permissions","score":0},{"name":"License","score":10},{"name":"Fuzzing","score":-1},{"name":"Branch-Protection","score":0}]}`

	govulncheckModuleFixture = `{"config":{}}
{"osv":{"id":"GO-2025-0001","aliases":["CVE-2025-0001"]}}
{"osv":{"id":"GO-2025-0002"}}
{"finding":{"osv":"GO-2025-0001","trace":[{"module":"example.com/m"}]}}`

	osvScannerFixture = `{"results":[{"source":{"path":"go.mod","type":"lockfile"},"packages":[{"package":{"name":"example.com/m","version":"v1.0.0"},"vulnerabilities":[{"id":"GHSA-2222-3333-4444","aliases":["CVE-2025-0003"]}],"groups":[{"ids":["GHSA-2222-3333-4444"],"aliases":["CVE-2025-0003"]}]}]}]}`

	govulncheckBinaryFixture = `{"config":{}}
{"osv":{"id":"GO-2025-0005","aliases":["CVE-2025-0005"]}}
{"finding":{"osv":"GO-2025-0005","trace":[{"module":"example.com/m"}]}}`

	trivyImageFixture = `{"SchemaVersion":2,"Results":[{"Target":"t","Vulnerabilities":[{"VulnerabilityID":"CVE-2025-0004"}]}]}`

	trivySBOMFixture = `{"SchemaVersion":2,"Results":[{"Target":"t","Vulnerabilities":[{"VulnerabilityID":"CVE-2025-0006"}]}]}`
)

// gitleaksOutput builds the gitleaks report for one finding: shape from the
// tool's docs, to confirm against a run's decrypted results.
func gitleaksOutput(t *testing.T, ruleID, commit, file string) []byte {
	t.Helper()

	type leak struct {
		RuleID string `json:"RuleID"`
		Commit string `json:"Commit"`
		File   string `json:"File"`
		Secret string `json:"Secret"`
	}

	data, err := json.Marshal([]leak{{
		RuleID: ruleID,
		Commit: commit,
		File:   file,
		Secret: "REDACTED",
	}})
	if err != nil {
		t.Fatalf("marshalling the gitleaks fixture: %v", err)
	}

	return data
}

// allToolOutputs returns every tool output fixture, each under its fixed path.
func allToolOutputs(t *testing.T) publish.ToolOutputs {
	t.Helper()

	return publish.ToolOutputs{
		toolZizmor:      []byte(zizmorFixture),
		toolActionlint:  []byte(actionlintFixture),
		toolScorecard:   []byte(scorecardFixture),
		toolGovulncheck: []byte(govulncheckModuleFixture),
		toolOSVScanner:  []byte(osvScannerFixture),
		toolBinary:      []byte(govulncheckBinaryFixture),
		toolImage:       []byte(trivyImageFixture),
		toolSBOM:        []byte(trivySBOMFixture),
		toolGitleaks:    gitleaksOutput(t, "Generic_API_Key", testCommit, "cmd/x.go"),
	}
}

// foldToolID applies SKILL.md's rule for a tool id outside its check's shape
// ("A tool id outside its check's shape"): lowercase, every character other
// than an ASCII letter or digit as a hyphen, runs of hyphens folded and the
// ends trimmed, and an id over 64 bytes keeping its first 55 bytes (trailing
// hyphens trimmed), a hyphen and the first 8 hex digits of the SHA-256 of the
// original id. It is computed independently of the production fold.
func foldToolID(id string) string {
	lower := []byte(strings.ToLower(id))

	var folded []byte

	for _, b := range lower {
		if (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') {
			folded = append(folded, b)

			continue
		}

		if len(folded) == 0 || folded[len(folded)-1] == '-' {
			continue
		}

		folded = append(folded, '-')
	}

	folded = bytes.TrimRight(folded, "-")
	if len(folded) <= 64 {
		return string(folded)
	}

	head := strings.TrimRight(string(folded[:55]), "-")
	sum := sha256.Sum256([]byte(id))

	return head + "-" + hex.EncodeToString(sum[:4])
}

// toolFinding returns a schema-valid finding of check, rule, file and anchor.
func toolFinding(check, rule, file, anchor string) docFinding {
	f := oneFinding()
	f.Check = check
	f.Rule = rule
	f.File = file
	f.Anchor = anchor

	return f
}

// highPrivateFinding returns the finding marked private by a high severity
// and the private flag.
func highPrivateFinding(check, rule, file, anchor string) docFinding {
	f := toolFinding(check, rule, file, anchor)
	f.Severity = sevHigh
	f.Category = catInjection
	f.Private = true

	return f
}

// TestCheckToolRulesBindsRulesToToolOutputs pins decision B1-B8: every tool
// check's finding binds to its tool's own output (rule, file, commit and
// anchor as the per-tool table says), aliases of one advisory bind, a
// scorecard rule needs a check present with a score from 0 to 9, a
// scorecard-admin rule is always refused, placeholders need a tool hit for
// the file or commit, absent or malformed files contribute no pairs, and slug
// checks stay shape-only. Every refusal wraps ErrResultInvalid, names the
// fixed phrase in its summary line and echoes none of the finding's rule,
// file, anchor or commit.
func TestCheckToolRulesBindsRulesToToolOutputs(t *testing.T) {
	t.Parallel()

	// A 70-byte gitleaks RuleID whose fold takes the hash branch.
	longRuleID := strings.Repeat("Ab_", 23) + "x"
	if len(longRuleID) != 70 {
		t.Fatalf("the long gitleaks id is %d bytes, want 70", len(longRuleID))
	}

	longRule := "gitleaks:" + foldToolID(longRuleID)
	longSum := sha256.Sum256([]byte(longRuleID))
	if !strings.HasSuffix(longRule, "-"+hex.EncodeToString(longSum[:4])) {
		t.Fatalf("the 70-byte id's fold %q does not end with its SHA-256 prefix: the hash branch is not exercised", longRule)
	}

	withOutput := func(key string, data []byte) func(*testing.T) publish.ToolOutputs {
		return func(t *testing.T) publish.ToolOutputs {
			t.Helper()
			out := allToolOutputs(t)
			out[key] = data

			return out
		}
	}

	withoutOutput := func(key string) func(*testing.T) publish.ToolOutputs {
		return func(t *testing.T) publish.ToolOutputs {
			t.Helper()
			out := allToolOutputs(t)
			delete(out, key)

			return out
		}
	}

	withGitleaks := func(ruleID, commit, file string) func(*testing.T) publish.ToolOutputs {
		return func(t *testing.T) publish.ToolOutputs {
			t.Helper()
			out := allToolOutputs(t)
			out[toolGitleaks] = gitleaksOutput(t, ruleID, commit, file)

			return out
		}
	}

	emptyOutputs := func(*testing.T) publish.ToolOutputs { return publish.ToolOutputs{} }
	nilOutputs := func(*testing.T) publish.ToolOutputs { return nil }

	for _, tc := range []struct {
		name string
		// findings are the result's findings; nil is a result with none.
		findings []docFinding
		// outputs builds the tool outputs; nil means every fixture.
		outputs     func(*testing.T) publish.ToolOutputs
		wantRefused bool
	}{
		// Accepted: each tool's own rule on its own file, commit or check.
		{
			name:     "zizmor's rule on the verbatim_path it reported",
			findings: []docFinding{toolFinding("workflows", "zizmor:template-injection", ciWorkflow, "jobs.build")},
		},
		{
			name:     "zizmor's rule on the given_path it reported",
			findings: []docFinding{toolFinding("workflows", "zizmor:dangerous-triggers", releaseWorkflow, "")},
		},
		{
			name:     "actionlint's rule on the file it reported",
			findings: []docFinding{toolFinding("workflows", "actionlint:expression", ciWorkflow, "jobs.build")},
		},
		{
			name:     "scorecard's check with a score from 0 to 9",
			findings: []docFinding{toolFinding("scorecard", "scorecard:Token-Permissions", "README.md", "")},
		},
		{
			name:     "govulncheck's reported advisory",
			findings: []docFinding{toolFinding("dependencies", "GO-2025-0001", "go.mod", "")},
		},
		{
			name:     "govulncheck's reported advisory alias",
			findings: []docFinding{toolFinding("dependencies", "CVE-2025-0001", "go.mod", "")},
		},
		{
			name:     "osv-scanner's reported advisory",
			findings: []docFinding{toolFinding("dependencies", "GHSA-2222-3333-4444", "go.mod", "")},
		},
		{
			name:     "osv-scanner's reported advisory alias",
			findings: []docFinding{toolFinding("dependencies", "CVE-2025-0003", "go.mod", "")},
		},
		{
			name:     "a binary govulncheck advisory",
			findings: []docFinding{toolFinding("binary-vulnerabilities", "GO-2025-0005", "shift2eu-linux-amd64", "")},
		},
		{
			name:     "trivy's image advisory",
			findings: []docFinding{toolFinding("image-scan", "CVE-2025-0004", "image", "")},
		},
		{
			name:     "trivy's SBOM advisory",
			findings: []docFinding{toolFinding("image-scan", "CVE-2025-0006", "image", "")},
		},
		{
			name:     "gitleaks' rule on its commit with its file as anchor",
			findings: []docFinding{toolFinding("history-secrets", "gitleaks:generic-api-key", testCommit, "cmd/x.go")},
		},
		{
			name:     "gitleaks' rule on its commit with an empty anchor",
			findings: []docFinding{toolFinding("history-secrets", "gitleaks:generic-api-key", testCommit, "")},
		},
		{
			name:     "a 70-byte gitleaks rule id with its hashed fold",
			findings: []docFinding{toolFinding("history-secrets", longRule, testCommit, "cmd/x.go")},
			outputs:  withGitleaks(longRuleID, testCommit, "cmd/x.go"),
		},

		// Accepted: placeholders with a hit, and slug checks with no binding.
		{
			name:     "zizmor placeholder on a file zizmor reported",
			findings: []docFinding{highPrivateFinding("workflows", "zizmor:off-shape-id", ciWorkflow, "jobs.build")},
		},
		{
			name:     "actionlint placeholder on a file actionlint reported",
			findings: []docFinding{highPrivateFinding("workflows", "actionlint:off-shape-id", ciWorkflow, "jobs.build")},
		},
		{
			name:     "gitleaks placeholder on a commit gitleaks reported",
			findings: []docFinding{highPrivateFinding("history-secrets", "gitleaks:off-shape-id", testCommit, "")},
		},
		{
			name:     "a tree-review slug finding with no tool outputs at all",
			findings: []docFinding{toolFinding("tree-review", "unbounded-read", "internal/cli/run.go", "run")},
			outputs:  nilOutputs,
		},
		{
			name:     "a bare off-shape-id slug finding with no tool outputs",
			findings: []docFinding{toolFinding("supply-chain", "off-shape-id", "internal/cli/run.go", "run")},
			outputs:  emptyOutputs,
		},
		{
			name:    "a result with no tool findings and empty ToolOutputs",
			outputs: emptyOutputs,
		},
		{
			name:     "a malformed tool file with no tool finding is not needed",
			findings: []docFinding{toolFinding("tree-review", "unbounded-read", "internal/cli/run.go", "run")},
			outputs:  withOutput(toolZizmor, []byte("{not json")),
		},

		// Refused: a rule its tool did not report for that file, check or
		// commit. Some are private high findings, and every one must not echo
		// the rule, file, anchor or commit.
		{
			name:        "zizmor's rule reported for another file",
			findings:    []docFinding{highPrivateFinding("workflows", "zizmor:dangerous-triggers", ciWorkflow, "jobs.build")},
			wantRefused: true,
		},
		{
			name:        "an actionlint kind claimed as a zizmor rule",
			findings:    []docFinding{toolFinding("workflows", "zizmor:expression", ciWorkflow, "jobs.build")},
			wantRefused: true,
		},
		{
			name:        "an advisory present only as a bare govulncheck osv entry",
			findings:    []docFinding{highPrivateFinding("dependencies", "GO-2025-0002", "go.mod", "")},
			wantRefused: true,
		},
		{
			name:        "a govulncheck advisory claimed on image-scan",
			findings:    []docFinding{highPrivateFinding("image-scan", "GO-2025-0001", "image", "")},
			wantRefused: true,
		},
		{
			name:        "a scorecard check with a score of 10",
			findings:    []docFinding{toolFinding("scorecard", "scorecard:License", "README.md", "")},
			wantRefused: true,
		},
		{
			name:        "a scorecard check with a score of -1",
			findings:    []docFinding{toolFinding("scorecard", "scorecard:Fuzzing", "README.md", "")},
			wantRefused: true,
		},
		{
			name:        "a scorecard-admin rule, even with a score in the tool output",
			findings:    []docFinding{highPrivateFinding("scorecard-admin", "scorecard:Branch-Protection", ciWorkflow, "")},
			wantRefused: true,
		},
		{
			name:        "gitleaks' rule on the wrong commit",
			findings:    []docFinding{highPrivateFinding("history-secrets", "gitleaks:generic-api-key", otherCommit, "cmd/x.go")},
			wantRefused: true,
		},
		{
			name:        "gitleaks' rule on the right commit with the wrong anchor",
			findings:    []docFinding{toolFinding("history-secrets", "gitleaks:generic-api-key", testCommit, "cmd/y.go")},
			wantRefused: true,
		},
		{
			name:        "an ignored zizmor hit",
			findings:    []docFinding{toolFinding("workflows", "zizmor:obfuscation", ciWorkflow, "jobs.build")},
			wantRefused: true,
		},
		{
			name:        "a missing zizmor file",
			findings:    []docFinding{toolFinding("workflows", "zizmor:template-injection", ciWorkflow, "jobs.build")},
			outputs:     withoutOutput(toolZizmor),
			wantRefused: true,
		},
		{
			name:        "a missing scorecard file",
			findings:    []docFinding{toolFinding("scorecard", "scorecard:Token-Permissions", "README.md", "")},
			outputs:     withoutOutput(toolScorecard),
			wantRefused: true,
		},
		{
			name:        "a missing govulncheck file",
			findings:    []docFinding{toolFinding("dependencies", "GO-2025-0001", "go.mod", "")},
			outputs:     withoutOutput(toolGovulncheck),
			wantRefused: true,
		},
		{
			name:        "a missing gitleaks file",
			findings:    []docFinding{toolFinding("history-secrets", "gitleaks:generic-api-key", testCommit, "cmd/x.go")},
			outputs:     withoutOutput(toolGitleaks),
			wantRefused: true,
		},
		{
			name:        "a malformed actionlint file",
			findings:    []docFinding{toolFinding("workflows", "actionlint:expression", ciWorkflow, "jobs.build")},
			outputs:     withOutput(toolActionlint, []byte("{not json")),
			wantRefused: true,
		},
		{
			name:        "a malformed govulncheck stream",
			findings:    []docFinding{toolFinding("dependencies", "GO-2025-0001", "go.mod", "")},
			outputs:     withOutput(toolGovulncheck, []byte("{\"config\":{}}\n{not json\n")),
			wantRefused: true,
		},
		{
			name:        "a malformed gitleaks file",
			findings:    []docFinding{toolFinding("history-secrets", "gitleaks:generic-api-key", testCommit, "cmd/x.go")},
			outputs:     withOutput(toolGitleaks, []byte("not json")),
			wantRefused: true,
		},
		{
			name:        "a zizmor placeholder on a file zizmor never reported",
			findings:    []docFinding{highPrivateFinding("workflows", "zizmor:off-shape-id", neverWorkflow, "")},
			wantRefused: true,
		},
		{
			name:        "an actionlint placeholder on a file actionlint never reported",
			findings:    []docFinding{highPrivateFinding("workflows", "actionlint:off-shape-id", releaseWorkflow, "")},
			wantRefused: true,
		},
		{
			name:        "a gitleaks placeholder on a commit gitleaks never reported",
			findings:    []docFinding{highPrivateFinding("history-secrets", "gitleaks:off-shape-id", otherCommit, "")},
			wantRefused: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			result, err := publish.ParseResult(minimalSpec().withFinding(tc.findings...).json(t), testCommit)
			if err != nil {
				t.Fatalf("ParseResult on the row's result: %v", err)
			}

			var outputs publish.ToolOutputs
			if tc.outputs == nil {
				outputs = allToolOutputs(t)
			} else {
				outputs = tc.outputs(t)
			}

			err = publish.CheckToolRules(result, outputs)

			if !tc.wantRefused {
				if err != nil {
					t.Fatalf("CheckToolRules refused the finding: %v, want it accepted", err)
				}

				return
			}

			if err == nil {
				t.Fatalf("CheckToolRules accepted the finding, want an error wrapping ErrResultInvalid")
			}

			if !errors.Is(err, publish.ErrResultInvalid) {
				t.Errorf("CheckToolRules: error %v does not wrap ErrResultInvalid", err)
			}

			summary := publish.OutcomeOf(err).Summary()
			if !strings.Contains(summary, "a tool rule its tool did not report for its file") {
				t.Errorf("CheckToolRules: summary %q does not hold the fixed phrase", summary)
			}

			for _, f := range tc.findings {
				for _, secret := range []string{f.Rule, f.File, f.Anchor, result.Commit} {
					if secret != "" && strings.Contains(err.Error(), secret) {
						t.Errorf("CheckToolRules: error %q echoes %q, want only the field path and the rule's fixed words",
							err.Error(), secret)
					}
				}
			}
		})
	}
}

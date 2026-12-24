package lint_test

import (
	"testing"
)

// renovateAuditWorkflow is the scheduled security audit's workflow (PRD #175,
// ADR 0040). It pins actionlint and gitleaks of its own, the two releases
// dev/actionlint.sh and dev/gitleaks.sh cache for make lint-core
// (docs/adr/0057).
const renovateAuditWorkflow = ".github/workflows/scheduled-security-audit.yml"

// renovateDevToolPins are those two releases, as Renovate's dep names.
var renovateDevToolPins = []string{"kjanat/actionlint", "gitleaks/gitleaks"}

// renovatePackageRules returns the packageRules of the repository's Renovate
// configuration, and fails when the document does not read.
func renovatePackageRules(t *testing.T) []map[string]any {
	t.Helper()

	entries, ok := renovateDocument(t, moduleRoot(t))["packageRules"].([]any)
	if !ok {
		t.Fatalf("%s: packageRules is no array, so this test cannot read the rules that decide which pins move together (CLAUDE.md rule 7)", renovateConfigPath)
	}

	rules := make([]map[string]any, 0, len(entries))

	for i, entry := range entries {
		rule, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("%s: packageRules entry %d is no object", renovateConfigPath, i+1)
		}

		rules = append(rules, rule)
	}

	return rules
}

// TestRenovateBumpsTheAuditAndDevToolPinsTogether pins the Renovate rules that
// keep the scheduled audit's actionlint and gitleaks pins with the dev/ scripts'
// (CLAUDE.md rule 7, docs/adr/0057): the version rule that groups a tool's pins
// also matches the scheduled audit's workflow, so one PR bumps both copies, and
// a rule that treats a release asset replaced under an existing tag as a
// security review covers the audit workflow for both dep names, so such a
// change there reaches the maintainer labelled and never automerged.
func TestRenovateBumpsTheAuditAndDevToolPinsTogether(t *testing.T) {
	t.Parallel()

	rules := renovatePackageRules(t)

	for _, dep := range renovateDevToolPins {
		t.Run(dep, func(t *testing.T) {
			t.Parallel()

			grouped := 0

			for i, rule := range rules {
				if !renovateRuleSelects(rule, "matchDepNames", dep) {
					continue
				}

				// The version rule groups a tool's pins and does not filter by
				// update type; the digest rule that follows filters for
				// "digest", and is checked below.
				if renovateRuleSelects(rule, "matchUpdateTypes", "digest") {
					continue
				}

				if _, ok := rule["groupName"].(string); !ok {
					continue
				}

				grouped++

				if !renovateRuleSelects(rule, "matchFileNames", renovateAuditWorkflow) {
					t.Errorf("%s: packageRules entry %d (%q) groups %s's pins but does not name %s among its matchFileNames, so a bump of the dev/ script's version and of the audit's stay two PRs and can land apart (CLAUDE.md rule 7)",
						renovateConfigPath, i+1, rule["groupName"], dep, renovateAuditWorkflow)
				}
			}

			if grouped == 0 {
				t.Errorf("%s: no packageRule groups %s's pins, so a version bump reaches the dev/ script or the audit alone (CLAUDE.md rule 7)", renovateConfigPath, dep)
			}

			reviewed := 0

			for _, rule := range rules {
				if !renovateRuleSelects(rule, "matchDepNames", dep) {
					continue
				}

				if !renovateRuleSelects(rule, "matchUpdateTypes", "digest") ||
					!renovateRuleSelects(rule, "addLabels", "security-review") ||
					!renovateRuleSelects(rule, "matchFileNames", renovateAuditWorkflow) {
					continue
				}

				reviewed++
			}

			if reviewed == 0 {
				t.Errorf("%s: no rule that labels a release asset replaced under an existing tag for security review and matches %s names %s among its matchDepNames, so such a change to the audit's copy would arrive unlabelled and could be automerged (CLAUDE.md rule 7)",
					renovateConfigPath, renovateAuditWorkflow, dep)
			}
		})
	}
}

// TestRenovateBumpsTheAuditAndDevToolPinsTogetherReadsTheRules guards the test
// above against passing because it selects nothing: each rule shape it looks for
// is found in a probe configuration, and a rule that lists a dep name somewhere
// else is not taken for one that selects it.
func TestRenovateBumpsTheAuditAndDevToolPinsTogetherReadsTheRules(t *testing.T) {
	t.Parallel()

	grouped := map[string]any{
		"matchFileNames": []any{renovateAuditWorkflow, "dev/actionlint.sh"},
		"matchDepNames":  []any{"kjanat/actionlint"},
		"groupName":      "{{depName}} in dev/",
	}
	reviewed := map[string]any{
		"matchFileNames":   []any{renovateAuditWorkflow},
		"matchDepNames":    []any{"gitleaks/gitleaks"},
		"matchUpdateTypes": []any{"digest"},
		"addLabels":        []any{"security-review"},
	}
	elsewhere := map[string]any{
		"description":   "a rule that names a dep in its prose only",
		"matchDepNames": []any{"koalaman/shellcheck"},
	}

	if !renovateRuleSelects(grouped, "matchFileNames", renovateAuditWorkflow) ||
		!renovateRuleSelects(grouped, "matchDepNames", "kjanat/actionlint") {
		t.Errorf("renovateRuleSelects does not read the probe's selectors")
	}

	if _, ok := grouped["groupName"].(string); !ok {
		t.Errorf("the probe rule's groupName is not a string, so the test above would skip it")
	}

	if !renovateRuleSelects(reviewed, "addLabels", "security-review") ||
		!renovateRuleSelects(reviewed, "matchUpdateTypes", "digest") {
		t.Errorf("renovateRuleSelects does not read the probe's labels or update types")
	}

	if renovateRuleSelects(elsewhere, "matchDepNames", "kjanat/actionlint") {
		t.Errorf("renovateRuleSelects reads a dep name the rule does not select")
	}
}

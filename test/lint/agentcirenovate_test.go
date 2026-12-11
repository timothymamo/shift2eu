// Pins the Renovate rule for agent-ci's pin (issue #949, CLAUDE.md rule 7). The AI review's caller,
// .github/workflows/ai-review.yml, runs timothymamo/agent-ci's reusable workflow at a commit with the
// release beside it; Renovate bumps both with the github-actions manager and its digest pinning, and the
// rule that matches that pin keeps it out of the batch that groups other GitHub Actions updates: a new
// agent-ci release is reviewed in a pull request of its own, where moving the commit and the comment
// beside it together is the whole change.
package lint_test

import (
	"path"
	"regexp"
	"strings"
	"testing"
)

// agentCIManager is the Renovate manager that reads the pin of a reusable workflow in a workflow file:
// the same one that reads an action's.
const agentCIManager = "github-actions"

// agentCIPackage is the package a reusable workflow's pin is a version of, as Renovate names it: the
// repository the called workflow belongs to.
const agentCIPackage = "timothymamo/agent-ci"

// TestRenovateKeepsTheAgentCIPinInItsOwnPullRequest pins the packageRule that matches agent-ci's pin in
// the AI review's caller (issue #949, CLAUDE.md rule 7): a rule names the package under the
// github-actions manager, and no rule that both matches that pin and sets a groupName exists, so
// Renovate proposes the new commit and the release comment beside it in a pull request of its own.
func TestRenovateKeepsTheAgentCIPinInItsOwnPullRequest(t *testing.T) {
	t.Parallel()

	rules := renovatePackageRules(t)

	named := false

	for i, rule := range rules {
		if !renovateRuleSelectsManager(rule, agentCIManager) ||
			!renovateRuleNamesPackage(rule, agentCIPackage) ||
			!renovateRuleSelectsFile(t, rule, aiReviewWorkflowPath) {
			continue
		}

		named = true

		if group, ok := rule["groupName"].(string); ok {
			t.Errorf("%s: packageRules entry %d (%s) matches %s's pin in %s and sets groupName %q; the pin moves in a pull request of its own, so the rule that names the package sets no groupName (issue #949)",
				renovateConfigPath, i+1, renovateRuleDescription(rule), agentCIPackage, aiReviewWorkflowPath, group)
		}
	}

	if !named {
		t.Fatalf("%s: no packageRule names %s under the %s manager, so nothing bumps agent-ci's commit and the release comment beside it together (CLAUDE.md rule 7, issue #949): the rule needs matchManagers: ['%s'] and the package %q among its matchPackageNames or matchDepNames",
			renovateConfigPath, agentCIPackage, agentCIManager, agentCIManager, agentCIPackage)
	}

	// A rule that groups GitHub Actions updates matches every one of them unless it excludes this package,
	// and Renovate applies a later rule's groupName over an earlier one's: the grouping is what the rule
	// above cannot see, so it is checked here for every rule that could cover the pin.
	for i, rule := range rules {
		if !renovateRuleSelectsManager(rule, agentCIManager) ||
			!renovateRuleSelectsPackage(rule, agentCIPackage) ||
			!renovateRuleSelectsFile(t, rule, aiReviewWorkflowPath) {
			continue
		}

		if group, ok := rule["groupName"].(string); ok {
			t.Errorf("%s: packageRules entry %d (%s) groups every %s update it matches, %s's pin in %s among them (%q); the pin moves in a pull request of its own, so no rule that sets a groupName matches it, which takes excluding it from the group or narrowing the group to the packages it is for (issue #949)",
				renovateConfigPath, i+1, renovateRuleDescription(rule), agentCIManager, agentCIPackage, aiReviewWorkflowPath, group)
		}
	}
}

// TestRenovateKeepsTheAgentCIPinInItsOwnPullRequestReadsTheRules guards the test above against passing
// because its selectors match nothing: each shape it follows is read from a probe, and a rule that only
// names something else, or that negates the package, is no rule that covers it.
func TestRenovateKeepsTheAgentCIPinInItsOwnPullRequestReadsTheRules(t *testing.T) {
	t.Parallel()

	pin := map[string]any{
		"description":       "agent-ci: the AI review's reusable workflow",
		"matchManagers":     []any{agentCIManager},
		"matchPackageNames": []any{agentCIPackage},
	}
	unnamed := map[string]any{
		"description":   "Batch GitHub Actions updates into one PR",
		"matchManagers": []any{agentCIManager},
		"groupName":     "GitHub Actions",
	}
	excluded := map[string]any{
		"matchManagers":     []any{agentCIManager},
		"matchPackageNames": []any{"!" + agentCIPackage},
		"groupName":         "GitHub Actions",
	}
	elsewhere := map[string]any{
		"description":   "a rule that names another package",
		"matchManagers": []any{agentCIManager},
		"matchDepNames": []any{"golangci/golangci-lint"},
	}
	otherFile := map[string]any{
		"matchManagers": []any{agentCIManager},
		"matchFileNames": []any{
			".github/workflows/ci.yml",
		},
	}

	if !renovateRuleNamesPackage(pin, agentCIPackage) || !renovateRuleSelectsManager(pin, agentCIManager) {
		t.Errorf("the probe's rule names %s under the %s manager, and the reader does not see it", agentCIPackage, agentCIManager)
	}

	if renovateRuleNamesPackage(unnamed, agentCIPackage) {
		t.Errorf("renovateRuleNamesPackage reads a rule that names no package as one that names %s", agentCIPackage)
	}

	if renovateRuleSelectsPackage(excluded, agentCIPackage) {
		t.Errorf("renovateRuleSelectsPackage reads the sequence %q as selecting %s", excluded["matchPackageNames"], agentCIPackage)
	}

	if renovateRuleSelectsPackage(elsewhere, agentCIPackage) {
		t.Errorf("renovateRuleSelectsPackage reads a rule that names another package as selecting %s", agentCIPackage)
	}

	if !renovateRuleSelectsFile(t, pin, aiReviewWorkflowPath) {
		t.Errorf("the probe's rule names no files, so it selects every file, %s among them", aiReviewWorkflowPath)
	}

	if renovateRuleSelectsFile(t, otherFile, aiReviewWorkflowPath) {
		t.Errorf("renovateRuleSelectsFile reads a rule that names .github/workflows/ci.yml as selecting %s", aiReviewWorkflowPath)
	}
}

// renovateRuleDescription returns the description of a packageRule, or a note that it holds none, so a
// finding names the rule a reader finds in .github/renovate.json5.
func renovateRuleDescription(rule map[string]any) string {
	if description, ok := rule["description"].(string); ok {
		return description
	}

	return "no description"
}

// renovateRuleSelectsManager reports whether a packageRule covers the updates of manager: a rule with no
// matchManagers covers every manager, and one that lists managers covers the managers it names.
func renovateRuleSelectsManager(rule map[string]any, manager string) bool {
	if _, ok := rule["matchManagers"]; !ok {
		return true
	}

	return renovateRuleSelects(rule, "matchManagers", manager)
}

// renovateRuleNamesPackage reports whether a packageRule names pkg among its matchPackageNames or
// matchDepNames, the two keys a rule limits itself to a package with.
func renovateRuleNamesPackage(rule map[string]any, pkg string) bool {
	for _, key := range []string{"matchPackageNames", "matchDepNames"} {
		for _, name := range renovateRuleStrings(rule, key) {
			if name == pkg {
				return true
			}
		}
	}

	return false
}

// renovateRuleSelectsPackage reports whether a packageRule applies to pkg: a rule with no matchPackageNames
// and no matchDepNames applies to every package of its managers, one that lists packages applies to the
// ones it names, and one that negates a package ("!name", or a regular expression as "!/.../") does not
// apply to it.
func renovateRuleSelectsPackage(rule map[string]any, pkg string) bool {
	keys := []string{"matchPackageNames", "matchDepNames"}

	_, namesPackages := rule[keys[0]]
	_, namesDeps := rule[keys[1]]

	if !namesPackages && !namesDeps {
		return true
	}

	selects := false

	for _, key := range keys {
		for _, name := range renovateRuleStrings(rule, key) {
			switch {
			case name == pkg:
				selects = true
			case strings.HasPrefix(name, "!"):
				if renovateRuleNegatesPackage(name, pkg) {
					return false
				}
			}
		}
	}

	return selects
}

// renovateRuleNegatesPackage reports whether the negated name "!..." refuses pkg: Renovate writes an
// exact name as !name and a pattern as !/regex/, and a name that is neither matches nothing.
func renovateRuleNegatesPackage(name, pkg string) bool {
	trimmed := strings.TrimPrefix(name, "!")

	inner, isRegex := strings.CutPrefix(trimmed, "/")
	if !isRegex {
		return trimmed == pkg
	}

	inner, ok := strings.CutSuffix(inner, "/")
	if !ok {
		return false
	}

	re, err := regexp.Compile(inner)
	if err != nil {
		return false
	}

	return re.MatchString(pkg)
}

// renovateRuleSelectsFile reports whether a packageRule covers the file at rel, a slash-separated path
// from the repository root: a rule with no matchFileNames covers every file, and one that names files
// covers the ones its patterns match, a pattern between slashes being a regular expression and any other
// a glob, as Renovate reads them.
func renovateRuleSelectsFile(t *testing.T, rule map[string]any, rel string) bool {
	t.Helper()

	if _, ok := rule["matchFileNames"]; !ok {
		return true
	}

	for _, pattern := range renovateRuleStrings(rule, "matchFileNames") {
		if inner, ok := strings.CutPrefix(pattern, "/"); ok {
			inner, ok = strings.CutSuffix(inner, "/")
			if !ok {
				t.Fatalf("%s: a matchFileNames pattern of the rule %q starts with a slash but does not end with one", renovateConfigPath, renovateRuleDescription(rule))
			}

			re, err := regexp.Compile(inner)
			if err != nil {
				t.Fatalf("%s: the rule %q names the matchFileNames pattern %q, whose regular expression does not compile: %v", renovateConfigPath, renovateRuleDescription(rule), pattern, err)
			}

			if re.MatchString(rel) {
				return true
			}

			continue
		}

		matches, err := path.Match(globStar(pattern), rel)
		if err != nil {
			t.Fatalf("%s: the rule %q names the matchFileNames pattern %q, which is no glob: %v", renovateConfigPath, renovateRuleDescription(rule), pattern, err)
		}

		if matches {
			return true
		}
	}

	return false
}

// globStar rewrites a glob's ** to *, whose matching of a path without a slash is the same: Go's path.Match
// reads no ** of its own, and Renovate's ** covers every path a * does when both sit in one path segment.
func globStar(pattern string) string {
	return strings.ReplaceAll(pattern, "**", "*")
}

// renovateRuleStrings returns the strings a packageRule holds under key as an array, and none when it
// holds no array there.
func renovateRuleStrings(rule map[string]any, key string) []string {
	items, ok := rule[key].([]any)
	if !ok {
		return nil
	}

	values := make([]string, 0, len(items))

	for _, item := range items {
		if value, ok := item.(string); ok {
			values = append(values, value)
		}
	}

	return values
}

// The reading behind renovatedisabled_test.go (issue #981): which dependency each pin the digest audit finds
// belongs to, and whether .github/renovate.json5 disables it.
package lint_test

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

// renovateCustomRegexManager is the manager name Renovate runs a `customType: 'regex'` customManagers entry
// as, which is what a packageRule's matchManagers names to select the pins those entries read.
const renovateCustomRegexManager = "custom.regex"

// renovateDisablingMatchers are the matcher keys of a packageRule this audit reads; a disabling rule that
// sets any other key whose name starts with "match" is a finding, because its disabling cannot be read.
var renovateDisablingMatchers = []string{
	"matchDepNames",
	"matchPackageNames",
	"matchDatasources",
	"matchFileNames",
	"matchManagers",
}

// digestDependency is the dependency one pin belongs to, as the customManager match that reads it names it:
// the depName and datasource its groups capture, and the file and line of the pin.
type digestDependency struct {
	file       string
	line       int
	kind       digestPinKind
	digest     string
	depName    string
	datasource string
}

// digestDisabledFindings returns one finding per pin whose dependency the Renovate configuration disables,
// and one per exception that holds no reason or names no disabled dependency.
func digestDisabledFindings(t *testing.T, doc map[string]any, exceptions map[string]string, managers []renovateManager, files map[string]string) []string {
	t.Helper()

	rules, findings := renovateDisablingRules(doc)
	ignored := renovateIgnoredDeps(doc)

	disabled := map[string]bool{}

	for _, dep := range digestDependencies(t, managers, files) {
		var by []string

		for _, rule := range rules {
			if renovateRuleDisables(t, rule, dep) {
				by = append(by, fmt.Sprintf("is disabled by the packageRule %q", renovateRuleDescription(rule)))
			}
		}

		if slices.Contains(ignored, dep.depName) {
			by = append(by, "is disabled by ignoreDeps")
		}

		if len(by) == 0 {
			continue
		}

		disabled[dep.depName] = true

		if exceptions[dep.depName] != "" {
			continue
		}

		for _, reason := range by {
			findings = append(findings, fmt.Sprintf("%s:%d: the dependency %s (datasource %s) of the %s %s %s in %s, so Renovate never bumps the pin and it goes stale: enable the dependency again, or name it in renovateDisabledDigestExceptions with the reason it stays pinned (CLAUDE.md rule 7, issue #981)",
				dep.file, dep.line, dep.depName, dep.datasource, dep.kind, dep.digest, reason, renovateConfigPath))
		}
	}

	names := make([]string, 0, len(exceptions))
	for name := range exceptions {
		names = append(names, name)
	}

	sort.Strings(names)

	for _, name := range names {
		if strings.TrimSpace(exceptions[name]) == "" {
			findings = append(findings, fmt.Sprintf("renovateDisabledDigestExceptions: the exception for %s holds no reason: an exception says why its pin may stay stale, or it is no exception (CLAUDE.md rule 7, issue #981)", name))
		}

		if !disabled[name] {
			findings = append(findings, fmt.Sprintf("renovateDisabledDigestExceptions: the exception for %s names no dependency the configuration disables among the pins the digest audit finds, so it outlives what it was written for: remove it (CLAUDE.md rule 7, issue #981)", name))
		}
	}

	return findings
}

// renovateDisablingRules returns the packageRules that set enabled to false, leaving out each that sets a
// matcher key this audit does not read, with one finding per such key: a rule whose disabling cannot be read
// is reported rather than silently taken for one that disables more or less than it does.
func renovateDisablingRules(doc map[string]any) ([]map[string]any, []string) {
	entries, _ := doc["packageRules"].([]any)

	var rules []map[string]any

	var findings []string

	for _, entry := range entries {
		rule, ok := entry.(map[string]any)
		if !ok || !renovateRuleDisabling(rule) {
			continue
		}

		var unread []string

		for key := range rule {
			if strings.HasPrefix(key, "match") && !slices.Contains(renovateDisablingMatchers, key) {
				unread = append(unread, key)
			}
		}

		if len(unread) == 0 {
			rules = append(rules, rule)

			continue
		}

		sort.Strings(unread)

		for _, key := range unread {
			findings = append(findings, fmt.Sprintf("%s: the packageRule %q sets enabled: false and matches with %s, no matcher this test reads (%s), so which pins it disables cannot be checked: read the matcher here, or disable the dependency with the matchers this test reads (CLAUDE.md rule 7, issue #981)",
				renovateConfigPath, renovateRuleDescription(rule), key, strings.Join(renovateDisablingMatchers, ", ")))
		}
	}

	return rules, findings
}

// renovateRuleDisabling reports whether a packageRule sets enabled to false. JSON5's false reaches the reader
// as the bare token's text, so the string "false" is read as the boolean.
func renovateRuleDisabling(rule map[string]any) bool {
	switch enabled := rule["enabled"].(type) {
	case bool:
		return !enabled
	case string:
		return enabled == "false"
	default:
		return false
	}
}

// renovateIgnoredDeps returns the depNames the configuration's top-level ignoreDeps names.
func renovateIgnoredDeps(doc map[string]any) []string {
	entries, _ := doc["ignoreDeps"].([]any)

	names := make([]string, 0, len(entries))

	for _, entry := range entries {
		if name, ok := entry.(string); ok {
			names = append(names, name)
		}
	}

	return names
}

// renovateRuleDisables reports whether a disabling packageRule selects the dependency: every matcher it sets
// matches it, a matcher it does not set matches everything, and an array matches any of its entries.
func renovateRuleDisables(t *testing.T, rule map[string]any, dep digestDependency) bool {
	t.Helper()

	if _, ok := rule["matchDatasources"]; ok && !renovateRuleSelects(rule, "matchDatasources", dep.datasource) {
		return false
	}

	return renovateRuleSelectsPackage(rule, dep.depName) &&
		renovateRuleSelectsManager(rule, renovateCustomRegexManager) &&
		renovateRuleSelectsFile(t, rule, dep.file)
}

// digestDependencies returns the dependency of every pin the digest audit finds, in file order: the depName
// and datasource of each customManager match that reads it — a release asset's or a container image's digest,
// or a .deb's version beside its digest. A pin no match reads, or whose match captures no depName, names no
// dependency here: the audit's own findings already cover it.
func digestDependencies(t *testing.T, managers []renovateManager, files map[string]string) []digestDependency {
	t.Helper()

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}

	sort.Strings(names)

	var deps []digestDependency

	for _, name := range names {
		file := newDigestFile(name, files[name])

		pins, _ := file.digestPins()
		captures := file.digestCaptures(t, managers)

		for _, pin := range pins {
			for _, reader := range pin.dependencyReaders(captures) {
				if reader.depName == "" {
					continue
				}

				deps = append(deps, digestDependency{
					file:       pin.file,
					line:       pin.line,
					kind:       pin.kind,
					digest:     pin.digest,
					depName:    reader.depName,
					datasource: reader.datasource,
				})
			}
		}
	}

	return deps
}

// dependencyReaders returns the matches that name the pin's dependency: for a .deb pin the ones that read
// the version beside it, which is what the deb datasource bumps, and for the other classes the ones that read
// its digest.
func (p digestPin) dependencyReaders(captures []digestCapture) []digestCapture {
	if p.kind != digestPinDeb {
		return p.digestReaders(captures)
	}

	var readers []digestCapture

	for _, capture := range captures {
		if p.captureReadsVersion(capture) {
			readers = append(readers, capture)
		}
	}

	return readers
}

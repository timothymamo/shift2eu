// The reading behind renovatedisabled_test.go (issue #981): which dependency each pin the digest audit finds
// belongs to, and whether .github/renovate.json5 switches that dependency off.
//
// What the check reads, and nothing more:
//
//   - packageRules that set enabled, folded in document order into the dependency's final state, the last
//     matching rule that sets enabled deciding it, as Renovate applies them. A rule's matchers are
//     matchDepNames and matchPackageNames (both read against the pin's depName, which is a regex
//     customManager's packageName too), matchDatasources, matchManagers (against custom.regex, an entry
//     "regex" being its legacy name) and matchFileNames (against the pin's file). The keys are ANDed and a key
//     the rule does not set matches everything.
//   - every top-level way to switch a pin off: enabled: false; enabledManagers that names neither custom.regex
//     nor regex; a manager-level 'custom.regex' or regex object with enabled: false; a customManagers entry
//     with enabled: false, which disables the pins its matches read (entries are told apart by description,
//     the key the audit's captures carry); ignorePaths; ignoreDeps; and the ignorePaths of the
//     :ignoreModulesAndTests preset when extends names it or a preset that includes it.
//
// What it does not read: any other packageRule key (matchUpdateTypes, matchDepTypes, matchCurrentVersion,
// ...), which on a disabling rule is a finding rather than a guess; presets other than the ones named above,
// whose settings are not expanded; glob character classes and braces, which are findings; and the hosted
// app's own repository settings, which live outside the file.
package lint_test

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// renovateCustomRegexManager is the manager name Renovate runs a `customType: 'regex'` customManagers entry
// as, which is what a packageRule's matchManagers names to select the pins those entries read.
const renovateCustomRegexManager = "custom.regex"

// renovateLegacyRegexManager is custom.regex's name before Renovate renamed it, which Renovate still migrates
// in matchManagers, enabledManagers and the manager-level object, so this check reads it as the same manager.
const renovateLegacyRegexManager = "regex"

// renovateDisablingMatchers are the matcher keys of a packageRule this audit reads; a disabling rule that
// sets any other key whose name starts with "match" is a finding, because its disabling cannot be read.
var renovateDisablingMatchers = []string{
	"matchDepNames",
	"matchPackageNames",
	"matchDatasources",
	"matchFileNames",
	"matchManagers",
}

// renovateIgnoreModulesAndTestsPaths are the ignorePaths of Renovate's :ignoreModulesAndTests preset, which
// config:recommended (and config:best-practices and the older config:base, which include it) extends: a pin
// in a file under one of them is never extracted, so its dependency is switched off. They count beside any
// ignorePaths the configuration sets itself, which is conservative: a configuration that overrides them
// rather than adding to them is still read as ignoring these paths.
var renovateIgnoreModulesAndTestsPaths = []string{
	"**/node_modules/**",
	"**/bower_components/**",
	"**/vendor/**",
	"**/examples/**",
	"**/__tests__/**",
	"**/test/**",
	"**/tests/**",
	"**/__fixtures__/**",
}

// renovateIgnoreModulesAndTestsPresets are the extends entries that bring in the :ignoreModulesAndTests
// preset's ignorePaths.
var renovateIgnoreModulesAndTestsPresets = []string{
	"config:recommended",
	"config:best-practices",
	"config:base",
	":ignoreModulesAndTests",
}

// digestDependency is the dependency one pin belongs to, as the customManager match that reads it names it:
// the depName and datasource its groups capture, the description of the customManager that captured them,
// and the file and line of the pin.
type digestDependency struct {
	file       string
	line       int
	kind       digestPinKind
	digest     string
	depName    string
	datasource string
	manager    string
}

// renovateEntry is one entry of a matcher list, ignoreDeps or ignorePaths, compiled: whether it is negated
// ("!..."), and the expression it matches a value with.
type renovateEntry struct {
	text    string
	negated bool
	re      *regexp.Regexp
}

// errGlobUnread is the reason an entry this check cannot read is refused rather than guessed at.
var errGlobUnread = errors.New("a glob character class or brace, which this test does not read")

// parseRenovateEntry reads one entry as Renovate does: a leading ! negates it; /re/ and /re/i are regular
// expressions, the second case-insensitive; anything else is a glob in which ** crosses path segments,
// * and ? stay inside one, and a leading dot is matched like any other character (minimatch's dot: true).
// fold makes the glob case-insensitive, as Renovate reads the name matchers (nocase: true) and not the file
// ones.
func parseRenovateEntry(text string, fold bool) (renovateEntry, error) {
	body, negated := strings.CutPrefix(text, "!")
	entry := renovateEntry{text: text, negated: negated}

	if expr, ok := renovateEntryRegexp(body); ok {
		re, err := regexp.Compile(expr)
		if err != nil {
			return entry, fmt.Errorf("the regular expression %q does not compile: %w", body, err)
		}

		entry.re = re

		return entry, nil
	}

	if strings.ContainsAny(body, "[]{}") {
		return entry, fmt.Errorf("%q holds %w", body, errGlobUnread)
	}

	var expr strings.Builder

	if fold {
		expr.WriteString("(?i)")
	}

	expr.WriteString("^")

	for i := 0; i < len(body); i++ {
		switch {
		case strings.HasPrefix(body[i:], "**/"):
			expr.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(body[i:], "**"):
			expr.WriteString(".*")
			i++
		case body[i] == '*':
			expr.WriteString("[^/]*")
		case body[i] == '?':
			expr.WriteString("[^/]")
		default:
			expr.WriteString(regexp.QuoteMeta(body[i : i+1]))
		}
	}

	expr.WriteString("$")

	entry.re = regexp.MustCompile(expr.String())

	return entry, nil
}

// renovateEntryRegexp returns the regular expression an entry written as /re/ or /re/i holds, and false for
// an entry that is no regular expression.
func renovateEntryRegexp(body string) (string, bool) {
	if len(body) < 2 || body[0] != '/' {
		return "", false
	}

	if len(body) >= 3 && strings.HasSuffix(body, "/i") {
		return "(?i)" + body[1:len(body)-2], true
	}

	if strings.HasSuffix(body, "/") {
		return body[1 : len(body)-1], true
	}

	return "", false
}

// parseRenovateEntries reads a list of entries: the value must be an array of strings, and each string must
// read; anything else cannot be read, which the caller reports.
func parseRenovateEntries(value any, fold bool, rewrite func(string) string) ([]renovateEntry, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("it holds %T, no array of strings", value)
	}

	entries := make([]renovateEntry, 0, len(items))

	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("an entry holds %T, no string", item)
		}

		if rewrite != nil {
			text = rewrite(text)
		}

		entry, err := parseRenovateEntry(text, fold)
		if err != nil {
			return nil, err
		}

		entries = append(entries, entry)
	}

	return entries, nil
}

// renovateEntriesSelect reads a list the way Renovate's matchRegexOrGlobList does: a negated entry that
// matches the value excludes it whatever else the list holds; a list of negated entries alone selects every
// value none of them excludes; otherwise one positive entry must match. An empty list selects nothing.
func renovateEntriesSelect(entries []renovateEntry, value string) bool {
	positives, matched := 0, false

	for _, entry := range entries {
		if entry.negated {
			if entry.re.MatchString(value) {
				return false
			}

			continue
		}

		positives++

		if entry.re.MatchString(value) {
			matched = true
		}
	}

	if positives == 0 {
		return len(entries) > 0
	}

	return matched
}

// renovateMatcher is one matcher key of a packageRule, read: its entries and the dependency's value it
// matches them against.
type renovateMatcher struct {
	key     string
	entries []renovateEntry
}

// renovateMatcherValue returns the value of a dependency a matcher key is read against.
func renovateMatcherValue(key string, dep digestDependency) string {
	switch key {
	case "matchDatasources":
		return dep.datasource
	case "matchManagers":
		return renovateCustomRegexManager
	case "matchFileNames":
		return dep.file
	default:
		return dep.depName
	}
}

// renovateSettingRule is a packageRule that sets enabled, read: its description, the value it sets and its
// matchers.
type renovateSettingRule struct {
	description string
	enabled     bool
	matchers    []renovateMatcher
}

// selects reports whether every matcher of the rule selects the dependency; the keys are ANDed, so
// matchDepNames and matchPackageNames must each select it when both are set.
func (r renovateSettingRule) selects(dep digestDependency) bool {
	for _, matcher := range r.matchers {
		if !renovateEntriesSelect(matcher.entries, renovateMatcherValue(matcher.key, dep)) {
			return false
		}
	}

	return true
}

// renovateEnabled reads an enabled value: whether it is set, and to what. JSON5's true and false reach the
// reader as the bare tokens' text, so the strings "true" and "false" are read as the booleans; any other
// value cannot be read.
func renovateEnabled(object map[string]any) (enabled, set bool, err error) {
	value, ok := object["enabled"]
	if !ok {
		return true, false, nil
	}

	switch v := value.(type) {
	case bool:
		return v, true, nil
	case string:
		switch v {
		case "true":
			return true, true, nil
		case "false":
			return false, true, nil
		}
	}

	return true, false, fmt.Errorf("enabled holds %v, neither true nor false", value)
}

// renovateLegacyManagerName rewrites a matchManagers entry that names custom.regex by its legacy name, as
// Renovate's migration does.
func renovateLegacyManagerName(text string) string {
	body, negated := strings.CutPrefix(text, "!")
	if body != renovateLegacyRegexManager {
		return text
	}

	if negated {
		return "!" + renovateCustomRegexManager
	}

	return renovateCustomRegexManager
}

// renovateSettingRules returns the packageRules that set enabled, in document order, with one finding per
// disabling rule whose matchers this check cannot read: a matcher key it does not read, a matcher value that
// is no array of strings, or an entry that does not read. An enabling rule it cannot read is left out, which
// can only keep a dependency disabled that the rule would have enabled, so the check reports more, never
// less.
func renovateSettingRules(doc map[string]any) ([]renovateSettingRule, []string) {
	entries, _ := doc["packageRules"].([]any)

	var rules []renovateSettingRule

	var findings []string

	for _, entry := range entries {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}

		description := renovateRuleDescription(object)

		enabled, set, err := renovateEnabled(object)
		if err != nil {
			findings = append(findings, fmt.Sprintf("%s: the packageRule %q %v, so whether it disables the pins it selects cannot be read (CLAUDE.md rule 7, issue #981)",
				renovateConfigPath, description, err))

			continue
		}

		if !set {
			continue
		}

		rule, unread := renovateReadRule(object, description, enabled)
		if len(unread) == 0 {
			rules = append(rules, rule)

			continue
		}

		if !enabled {
			findings = append(findings, unread...)
		}
	}

	return rules, findings
}

// renovateReadRule reads the matchers of a packageRule that sets enabled, and returns a finding for each it
// cannot read.
func renovateReadRule(object map[string]any, description string, enabled bool) (renovateSettingRule, []string) {
	rule := renovateSettingRule{description: description, enabled: enabled}

	var unread []string

	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	for _, key := range keys {
		if !strings.HasPrefix(key, "match") {
			continue
		}

		if !slices.Contains(renovateDisablingMatchers, key) {
			unread = append(unread, fmt.Sprintf("%s: the packageRule %q sets enabled: false and matches with %s, no matcher this test reads (%s), so which pins it disables cannot be checked: read the matcher here, or disable the dependency with the matchers this test reads (CLAUDE.md rule 7, issue #981)",
				renovateConfigPath, description, key, strings.Join(renovateDisablingMatchers, ", ")))

			continue
		}

		var rewrite func(string) string
		if key == "matchManagers" {
			rewrite = renovateLegacyManagerName
		}

		entries, err := parseRenovateEntries(object[key], key != "matchFileNames", rewrite)
		if err != nil {
			unread = append(unread, fmt.Sprintf("%s: the packageRule %q sets enabled: false, and this test cannot read its %s: %v, so which pins it disables cannot be checked: write the matcher as an array of exact names, globs or /regular expressions/ (CLAUDE.md rule 7, issue #981)",
				renovateConfigPath, description, key, err))

			continue
		}

		rule.matchers = append(rule.matchers, renovateMatcher{key: key, entries: entries})
	}

	return rule, unread
}

// renovateSwitches are the configuration's top-level ways to switch a pin off, read once: each is empty when
// the configuration does not set it.
type renovateSwitches struct {
	topLevel       bool
	managers       string
	managerObject  string
	customManagers map[string]bool
	ignorePaths    []renovateEntry
	presetPaths    []renovateEntry
	ignoreDeps     []renovateEntry
}

// readRenovateSwitches reads the top-level switches, with one finding per value this check cannot read.
func readRenovateSwitches(doc map[string]any) (renovateSwitches, []string) {
	var (
		switches renovateSwitches
		findings []string
	)

	unread := func(key string, err error) {
		findings = append(findings, fmt.Sprintf("%s: this test cannot read the top-level %s: %v, so whether it switches a pinned dependency off cannot be checked (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, key, err))
	}

	if enabled, _, err := renovateEnabled(doc); err != nil {
		unread("enabled", err)
	} else {
		switches.topLevel = !enabled
	}

	if value, ok := doc["enabledManagers"]; ok {
		if names, err := parseRenovateStrings(value); err != nil {
			unread("enabledManagers", err)
		} else if !slices.Contains(names, renovateCustomRegexManager) && !slices.Contains(names, renovateLegacyRegexManager) {
			switches.managers = fmt.Sprintf("is disabled by enabledManagers, which names neither %s nor %s", renovateCustomRegexManager, renovateLegacyRegexManager)
		}
	}

	for _, name := range []string{renovateCustomRegexManager, renovateLegacyRegexManager} {
		object, ok := doc[name].(map[string]any)
		if !ok {
			continue
		}

		if enabled, _, err := renovateEnabled(object); err != nil {
			unread(name, err)
		} else if !enabled {
			switches.managerObject = fmt.Sprintf("is disabled by the manager-level %q object, which sets enabled: false", name)
		}
	}

	customManagers, cmFindings := readDisabledCustomManagers(doc)
	switches.customManagers = customManagers
	findings = append(findings, cmFindings...)

	if value, ok := doc["ignorePaths"]; ok {
		entries, err := parseRenovateEntries(value, false, nil)
		if err != nil {
			unread("ignorePaths", err)
		}

		switches.ignorePaths = entries
	}

	if value, ok := doc["extends"]; ok {
		presets, err := parseRenovateStrings(value)
		if err != nil {
			unread("extends", err)
		}

		if slices.ContainsFunc(presets, func(preset string) bool { return slices.Contains(renovateIgnoreModulesAndTestsPresets, preset) }) {
			for _, path := range renovateIgnoreModulesAndTestsPaths {
				entry, _ := parseRenovateEntry(path, false)
				switches.presetPaths = append(switches.presetPaths, entry)
			}
		}
	}

	if value, ok := doc["ignoreDeps"]; ok {
		entries, err := parseRenovateEntries(value, true, nil)
		if err != nil {
			unread("ignoreDeps", err)
		}

		switches.ignoreDeps = entries
	}

	return switches, findings
}

// readDisabledCustomManagers returns the descriptions of the customManagers entries that set enabled: false,
// with a finding per entry whose enabled cannot be read.
func readDisabledCustomManagers(doc map[string]any) (map[string]bool, []string) {
	entries, _ := doc["customManagers"].([]any)

	disabled := map[string]bool{}

	var findings []string

	for _, entry := range entries {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}

		description, _ := object["description"].(string)

		enabled, _, err := renovateEnabled(object)
		if err != nil {
			findings = append(findings, fmt.Sprintf("%s: the customManagers entry %q %v, so whether it reads its pins cannot be checked (CLAUDE.md rule 7, issue #981)",
				renovateConfigPath, description, err))

			continue
		}

		if !enabled {
			disabled[description] = true
		}
	}

	return disabled, findings
}

// parseRenovateStrings reads an array of strings.
func parseRenovateStrings(value any) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("it holds %T, no array of strings", value)
	}

	texts := make([]string, 0, len(items))

	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("an entry holds %T, no string", item)
		}

		texts = append(texts, text)
	}

	return texts, nil
}

// reasons returns why the switches turn the dependency off, one text per switch that does.
func (s renovateSwitches) reasons(dep digestDependency) []string {
	var by []string

	if s.topLevel {
		by = append(by, "is disabled by the configuration's top-level enabled: false")
	}

	if s.managers != "" {
		by = append(by, s.managers)
	}

	if s.managerObject != "" {
		by = append(by, s.managerObject)
	}

	if s.customManagers[dep.manager] {
		by = append(by, fmt.Sprintf("is disabled by the customManagers entry %q, which reads the pin and sets enabled: false", dep.manager))
	}

	if entry, ok := renovateIgnoredPath(s.ignorePaths, dep.file, true); ok {
		by = append(by, fmt.Sprintf("is disabled by the ignorePaths entry %q, which matches %s", entry, dep.file))
	}

	if entry, ok := renovateIgnoredPath(s.presetPaths, dep.file, false); ok {
		by = append(by, fmt.Sprintf("is disabled by the ignorePaths entry %q of the :ignoreModulesAndTests preset, which config:recommended brings in through extends and which matches %s", entry, dep.file))
	}

	if s.ignoreDeps != nil && renovateEntriesSelect(s.ignoreDeps, dep.depName) {
		by = append(by, "is disabled by ignoreDeps")
	}

	return by
}

// renovateIgnoredPath returns the first ignorePaths entry that matches the file: Renovate leaves a file out
// when an entry is a substring of its path or a minimatch glob that matches it, a negated glob matching every
// file it does not. substring is false for the preset's entries, which hold no plain path.
func renovateIgnoredPath(entries []renovateEntry, file string, substring bool) (string, bool) {
	for _, entry := range entries {
		if substring && !entry.negated && strings.Contains(file, entry.text) {
			return entry.text, true
		}

		if entry.re.MatchString(file) != entry.negated {
			return entry.text, true
		}
	}

	return "", false
}

// digestDisabledFindings returns one finding per way the Renovate configuration switches off the dependency
// of a pin the audit finds, one per setting it cannot read, and one per exception that holds no reason (or
// only whitespace) or names no pin the configuration switches off. An exception is keyed by the pin's file
// and depName (disabledExceptionKey), so it covers only the pin it was written for.
func digestDisabledFindings(t *testing.T, doc map[string]any, exceptions map[string]string, managers []renovateManager, files map[string]string) []string {
	t.Helper()

	rules, findings := renovateSettingRules(doc)

	switches, switchFindings := readRenovateSwitches(doc)
	findings = append(findings, switchFindings...)

	disabled := map[string]bool{}

	for _, dep := range digestDependencies(t, managers, files) {
		by := switches.reasons(dep)

		// The last matching rule that sets enabled decides, as Renovate merges packageRules in order.
		var last *renovateSettingRule

		for i := range rules {
			if rules[i].selects(dep) {
				last = &rules[i]
			}
		}

		if last != nil && !last.enabled {
			by = append(by, fmt.Sprintf("is disabled by the packageRule %q", last.description))
		}

		if len(by) == 0 {
			continue
		}

		key := disabledExceptionKey(dep.file, dep.depName)
		disabled[key] = true

		if strings.TrimSpace(exceptions[key]) != "" {
			continue
		}

		for _, reason := range by {
			findings = append(findings, fmt.Sprintf("%s:%d: the dependency %s (datasource %s) of the %s %s %s in %s, so Renovate never bumps the pin and it goes stale: enable the dependency again, or name it in renovateDisabledDigestExceptions with the reason it stays pinned (CLAUDE.md rule 7, issue #981)",
				dep.file, dep.line, dep.depName, dep.datasource, dep.kind, dep.digest, reason, renovateConfigPath))
		}
	}

	keys := make([]string, 0, len(exceptions))
	for key := range exceptions {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	for _, key := range keys {
		if strings.TrimSpace(exceptions[key]) == "" {
			findings = append(findings, fmt.Sprintf("renovateDisabledDigestExceptions: the exception for %s holds no reason: an exception says why its pin may stay stale, or it is no exception (CLAUDE.md rule 7, issue #981)", key))
		}

		if !disabled[key] {
			findings = append(findings, fmt.Sprintf("renovateDisabledDigestExceptions: the exception for %s names no dependency the configuration disables among the pins the digest audit finds, so it outlives what it was written for: remove it (CLAUDE.md rule 7, issue #981)", key))
		}
	}

	return findings
}

// digestDependencies returns the dependency of every pin the digest audit finds, in file order: the depName
// and datasource of each customManager match that reads it — a release asset's or a container image's digest,
// or a .deb's version beside its digest — and the manager whose match it is. A pin no match reads, or whose
// match captures no depName, names no dependency here: the audit's own findings already cover it.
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
					manager:    reader.manager,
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

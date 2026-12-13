// The reading behind renovatedisabled_test.go (issue #981): which dependency each pin the digest audit finds
// belongs to, and whether .github/renovate.json5 switches that dependency off. The reading follows Renovate's
// own sources (lib/util/string-match.ts, lib/util/package-rules, lib/workers/repository/extract/file-match.ts,
// lib/config/presets/internal/default.preset.ts).
//
// What the check reads, and nothing more:
//
//   - packageRules that set enabled, folded in document order into the dependency's final state, the last
//     matching rule that sets enabled deciding it, as Renovate merges them; an update-type object's enabled
//     folds the same way, name by name, onto the baseline the top level's and then the manager-level regex
//     object's update-type objects set, so a matching digest: { enabled: true } lifts a top-level, a
//     manager-level or an earlier rule's digest: { enabled: false } for the dependency it selects alone, and
//     only the names still false are reported. A rule's matchers are
//     matchDepNames (read against the pin's depName), matchPackageNames (read against the packageName the
//     pin's manager captures as a named group, and the depName when it captures none), matchDatasources,
//     matchManagers (against custom.regex, the exact entry "regex" being its legacy name, which Renovate
//     migrates; a negated !regex is not migrated and excludes nothing)
//     and matchFileNames (against the pin's file). The keys are ANDed and a key the rule does not set matches
//     everything. Every other key whose name starts with match or exclude (Renovate migrates the exclude* keys
//     to negations) is a matcher this check does not read: on a disabling rule it is a finding, and an
//     enabling rule holding one is left out of the fold, which can only keep a dependency disabled that the
//     rule would have enabled.
//   - a packageRule's other ways to switch the pins it selects off, whatever enabled it sets: a digest, pin,
//     pinDigest, major, minor or patch object with enabled: false, which switches that update type off (a
//     digest pin's update is a digest's or a version's, so any of them counts), and an ignoreDeps that names
//     the depName exactly, which Renovate applies before it looks the dependency up. A packageRule that sets
//     force, extends or a nested packageRules is a finding whether or not it selects a pin: this check cannot
//     read what it forces, expand the preset or fold the nested rules. A packageRules entry that is no object
//     is a finding naming its index.
//   - a packageRule that sets overrideDatasource, overrideDepName or overridePackageName, whose matchers this
//     check all reads and which selects a pin: the pin is then looked up as a dependency this check does not
//     read, so it is a finding naming the key and the pin. A rule that also holds a matcher key this check
//     does not read is judged by the matchers it does read: an unread key can only narrow what the rule
//     selects, since Renovate requires every matcher to match, so each pin the read matchers select is a
//     finding naming the pin and the key (the rule may rename it), and the rule takes no part in the fold;
//     the real configuration's OpenTofu rule (matchDepTypes) passes because its matchManagers names terraform,
//     which selects none of the custom-manager pins. A rule holding a matcher this check reads by key but
//     whose value or an entry of which it cannot read (matchDepNames: ['/i']) is one finding naming the
//     rule, since which pins it selects cannot be read. An override* set at the top level or in the
//     manager-level regex object renames the dependency of every pin the configuration reads, so each pin
//     is a finding naming the key.
//   - a matcher entry as Renovate's matchRegexOrGlob reads it: the un-negated * alone is everything, and no
//     other entry is short-circuited, so !* is a negated minimatch glob, whose * crosses no /, selecting
//     every value that holds a /; /re/ and /re/i are regular expressions, the second case-insensitive;
//     anything else is a minimatch glob (dot: true, nocase: true), an exact name included, whose ** is a
//     globstar only as a whole path segment and a * anywhere else; a leading ! negates the entry. A negated
//     entry that matches wins over the positives, and a list of negations alone selects every value none of
//     them excludes. Every matcher folds case, matchFileNames included. These are findings rather than
//     guesses: a body that still starts with ! after the first (!!x), in a matcher or a path entry, which
//     minimatch reads as x since it toggles every leading !, a shape this check refuses and so only
//     over-reports; an un-negated entry that starts with #, which minimatch reads as a comment matching
//     nothing (in an enabling rule it leaves the rule out of the fold, so it selects nothing), while !#x,
//     minimatch testing for a comment before it cuts the !, is the negated literal glob #x, read as such and
//     selecting every other value; and an entry
//     Renovate's isRegexMatch takes for a regular expression this check does not read: a bare /, // or //i,
//     whose expression is empty and matches every value, and /i, which Renovate reads as the expression i.
//   - the dependency of each pin from the named groups of the match that reads it. A match that captures a
//     packageName and a datasource and no depName names the dependency by the packageName, as Renovate's
//     normalizeDepNames makes the depName; a match that captures neither name, or no datasource, is a
//     finding naming the pin. So is every match of a manager that sets depNameTemplate, packageNameTemplate
//     or datasourceTemplate, whether or not it captures the group: Renovate's createDependency applies the
//     template after the match, in place of the group, and this check does not expand templates. A
//     versioningTemplate or extractVersionTemplate names no part of the dependency and is not read.
//   - the ways this check reads outside packageRules: enabled: false; a non-empty enabledManagers that names
//     neither custom.regex nor regex; the manager-level regex object (config[managerName], and a regex
//     customManagers entry runs as the manager regex) with enabled: false, and its own ignorePaths,
//     includePaths, ignoreDeps and update-type objects, read as at the top level; a customManagers entry of
//     customType regex with enabled: false, which disables the pins its matches read (entries are told apart
//     by description, the key the audit's captures carry); ignorePaths, an entry ignoring a file it is a
//     substring of (a negated entry's text too, its ! included, as Renovate tests every entry) or a
//     minimatch glob (dot: true, case-sensitive) that matches it; a non-empty includePaths,
//     which keeps only the files an entry equals or matches by the same glob; ignoreDeps, an exact list of
//     names; a top-level digest, pin, pinDigest, major, minor or patch object, the baseline of the update-type
//     fold above; Renovate's
//     default ignorePaths (**/node_modules/** and **/bower_components/**), which always apply; and the
//     further ignorePaths of the :ignoreModulesAndTests preset when extends, a list or a bare string, names
//     config:recommended, config:best-practices or :ignoreModulesAndTests. An extends at the top level,
//     in the manager-level regex object or in a regex customManagers entry that names :disableRenovate,
//     :disableDigestUpdates, :disableDomain or :disableHost is a finding, the preset not being expanded; so
//     is a customManagers entry that is no object, named by its index.
//
// What it does not read: the 'custom.regex' object, which Renovate reads as no manager's configuration;
// allowedVersions and ignoreVersions, which hold a dependency to a range this check does not evaluate; the
// dependency an override* names, in a packageRule, at the top level or in the manager-level regex object,
// and the value a customManager's template expands to, all findings as above;
// the ignorePaths, includePaths, ignoreDeps and packageRules set on a customManagers entry, and any setting on
// one but enabled; a preset that brings config:recommended in under another name (config:js-app and
// config:js-lib among them) and every preset not named above, whose settings are not expanded; glob
// character classes, braces, extglobs ((, ) and |) and escapes (\), which are findings; a value of the wrong
// shape (an enabled neither true nor false, a list that is no array of strings, an extends neither a string
// nor such an array, a packageRules or customManagers that is no array or holds an entry that is no object, a
// packageRules key inside the manager-level regex object or inside a packageRule), which is a finding rather
// than a guess; and the hosted app's own repository
// settings, which live outside the file.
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
// in matchManagers and enabledManagers, and the key it reads the manager's own configuration under.
const renovateLegacyRegexManager = "regex"

// renovateDisablingMatchers are the matcher keys of a packageRule this audit reads; a disabling rule that
// sets any other key whose name starts with "match" or "exclude" is a finding, because its disabling cannot
// be read.
var renovateDisablingMatchers = []string{
	"matchDepNames",
	"matchPackageNames",
	"matchDatasources",
	"matchFileNames",
	"matchManagers",
}

// renovateDefaultIgnorePaths are Renovate's default ignorePaths, which apply whatever extends names. They
// count beside any ignorePaths the configuration sets itself, which is conservative: a configuration that
// replaces them is still read as ignoring these paths.
var renovateDefaultIgnorePaths = []string{
	"**/node_modules/**",
	"**/bower_components/**",
}

// renovateIgnoreModulesAndTestsPaths are the ignorePaths the :ignoreModulesAndTests preset adds to Renovate's
// defaults: a pin in a file under one of them is never extracted, so its dependency is switched off.
var renovateIgnoreModulesAndTestsPaths = []string{
	"**/vendor/**",
	"**/examples/**",
	"**/__tests__/**",
	"**/test/**",
	"**/tests/**",
	"**/__fixtures__/**",
	"**/.mise/locks/**",
	"**/.config/mise/locks/**",
}

// renovateIgnoreModulesAndTestsPresets are the extends entries that bring in the :ignoreModulesAndTests
// preset's ignorePaths.
var renovateIgnoreModulesAndTestsPresets = []string{
	"config:recommended",
	"config:best-practices",
	":ignoreModulesAndTests",
}

// renovateUpdateTypeSettings are the update-type objects whose enabled: false switches that update type off;
// a digest pin's update is a digest's or a version's, so each of them counts as switching the pin off.
var renovateUpdateTypeSettings = []string{
	"digest",
	"pin",
	"pinDigest",
	"major",
	"minor",
	"patch",
}

// digestDependency is the dependency one pin belongs to, as the customManager match that reads it names it:
// the depName, packageName and datasource its groups capture, the description of the customManager that
// captured them, and the file and line of the pin.
type digestDependency struct {
	file        string
	line        int
	kind        digestPinKind
	digest      string
	depName     string
	packageName string
	datasource  string
	manager     string
}

// renovateEntry is one entry of a matcher list, ignorePaths or includePaths, compiled: whether it is negated
// ("!..."), and the expression it matches a value with.
type renovateEntry struct {
	text    string
	negated bool
	re      *regexp.Regexp
}

// errGlobUnread is the reason an entry this check cannot read is refused rather than guessed at.
var errGlobUnread = errors.New("a glob character class, brace, extglob or escape, which this test does not read")

// renovateMatchAll is the expression of the un-negated entry * alone, which Renovate's matchRegexOrGlob takes
// for every value before it reads the entry as a glob.
var renovateMatchAll = regexp.MustCompile(`(?s)^.*$`)

// parseRenovateMatcherEntry reads one matcher entry as Renovate's matchRegexOrGlob does: a leading ! negates
// it; the un-negated * alone is everything, while !* reaches minimatch as a negated *, like any other glob;
// /re/ and /re/i are regular expressions, the second case-insensitive; anything else is a minimatch glob with
// nocase: true.
func parseRenovateMatcherEntry(text string) (renovateEntry, error) {
	body, negated := strings.CutPrefix(text, "!")
	entry := renovateEntry{text: text, negated: negated}

	if text == "*" {
		entry.re = renovateMatchAll

		return entry, nil
	}

	if err := renovateUnreadEntryPrefix(text, body, negated); err != nil {
		return entry, err
	}

	if expr, ok, err := renovateEntryRegexp(body); err != nil {
		return entry, err
	} else if ok {
		re, err := regexp.Compile(expr)
		if err != nil {
			return entry, fmt.Errorf("the regular expression %q does not compile: %w", body, err)
		}

		entry.re = re

		return entry, nil
	}

	re, err := renovateGlob(body, true)
	if err != nil {
		return entry, err
	}

	entry.re = re

	return entry, nil
}

// parseRenovatePathEntry reads one ignorePaths or includePaths entry as Renovate's file matching does: a
// minimatch glob with dot: true that is case-sensitive, a leading ! negating it as minimatch does. Renovate
// reads no regular expression and no wildcard shortcut here.
func parseRenovatePathEntry(text string) (renovateEntry, error) {
	body, negated := strings.CutPrefix(text, "!")
	entry := renovateEntry{text: text, negated: negated}

	if err := renovateUnreadEntryPrefix(text, body, negated); err != nil {
		return entry, err
	}

	re, err := renovateGlob(body, false)
	if err != nil {
		return entry, err
	}

	entry.re = re

	return entry, nil
}

// renovateGlob compiles a minimatch glob with dot: true: ** crosses path segments when it is a whole segment
// and is a * anywhere else, * and ? stay inside one segment, and a leading dot is matched like any other
// character. fold makes it case-insensitive (nocase: true). A character class, a brace, an extglob's ( ) |
// and the escape \ are refused: reading them as literals would be a guess.
func renovateGlob(body string, fold bool) (*regexp.Regexp, error) {
	if strings.ContainsAny(body, `[]{}()|\`) {
		return nil, fmt.Errorf("%q holds %w", body, errGlobUnread)
	}

	var expr strings.Builder

	if fold {
		expr.WriteString("(?i)")
	}

	expr.WriteString("^")

	for i := 0; i < len(body); i++ {
		segmentStart := i == 0 || body[i-1] == '/'

		switch {
		case segmentStart && strings.HasPrefix(body[i:], "**/"):
			expr.WriteString("(?:.*/)?")
			i += 2
		case segmentStart && body[i:] == "**":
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

	return regexp.MustCompile(expr.String()), nil
}

// renovateUnreadEntryPrefix refuses an entry whose body still starts with ! after the first one is cut (!!x), and
// an un-negated entry that starts with #. Minimatch toggles every leading !, so it reads !!x as x, a shape
// this check does not follow: refusing it only over-reports. Minimatch reads a raw pattern that starts with #
// as a comment, which matches nothing, so reading #x as the glob it looks like would be a guess; it tests that
// before it cuts a leading !, so !#x is no comment but the negated literal glob #x, read as such.
func renovateUnreadEntryPrefix(text, body string, negated bool) error {
	if negated && strings.HasPrefix(body, "!") {
		return fmt.Errorf("the entry %q is negated twice, which this test does not read", text)
	}

	if !negated && strings.HasPrefix(body, "#") {
		return fmt.Errorf("the entry %q is a minimatch comment, which matches nothing and which this test does not read", text)
	}

	return nil
}

// renovateEntryRegexp returns the regular expression an entry written as /re/ or /re/i holds, and false for
// an entry that is no regular expression. Renovate's isRegexMatch takes every body that starts with / and
// ends with / or /i for a regular expression, whatever its length: a bare /, // or //i holds the empty
// expression, which matches every value, and /i the expression i. This check refuses all four rather than
// guess at them.
func renovateEntryRegexp(body string) (string, bool, error) {
	if !strings.HasPrefix(body, "/") || (!strings.HasSuffix(body, "/") && !strings.HasSuffix(body, "/i")) {
		return "", false, nil
	}

	var expr string

	switch {
	case len(body) >= 3 && strings.HasSuffix(body, "/i"):
		expr = body[1 : len(body)-2]
		if expr != "" {
			return "(?i)" + expr, true, nil
		}
	case len(body) >= 2 && strings.HasSuffix(body, "/"):
		expr = body[1 : len(body)-1]
		if expr != "" {
			return expr, true, nil
		}
	}

	if body == "/i" {
		return "", false, fmt.Errorf("the entry %q is a regular expression Renovate reads as the expression i, which this test does not read", body)
	}

	return "", false, fmt.Errorf("the entry %q is a regular expression with an empty expression, which matches every value and which this test does not read", body)
}

// parseRenovateEntries reads a list of entries with parse: the value must be an array of strings, and each
// string must read; anything else cannot be read, which the caller reports. rewrite, when set, rewrites each
// string before it is read.
func parseRenovateEntries(value any, parse func(string) (renovateEntry, error), rewrite func(string) string) ([]renovateEntry, error) {
	texts, err := parseRenovateStrings(value)
	if err != nil {
		return nil, err
	}

	entries := make([]renovateEntry, 0, len(texts))

	for _, text := range texts {
		if rewrite != nil {
			text = rewrite(text)
		}

		entry, err := parse(text)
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
	case "matchPackageNames":
		if dep.packageName != "" {
			return dep.packageName
		}

		return dep.depName
	default:
		return dep.depName
	}
}

// renovateUpdateType is one update-type object that sets enabled, read: its name (digest, pin, ...) and the
// value it sets.
type renovateUpdateType struct {
	name    string
	enabled bool
}

// String names the setting as a finding does, "digest.enabled: false".
func (u renovateUpdateType) String() string {
	return fmt.Sprintf("%s.enabled: %t", u.name, u.enabled)
}

// renovateSettingRule is a packageRule that sets enabled or an update type's enabled, or switches the pins
// it selects off another way, read: its description, whether it sets enabled and to what, the update-type
// settings it sets enabled on, the names its ignoreDeps holds, the override* keys it sets, its matchers and
// the matcher keys it sets that this check does not read. A rule with unread keys is an overriding rule judged
// by its read matchers alone, an upper bound of what it selects: it takes no part in the fold.
type renovateSettingRule struct {
	description string
	setsEnabled bool
	enabled     bool
	updateTypes []renovateUpdateType
	ignoreDeps  []string
	overrides   []string
	matchers    []renovateMatcher
	unreadKeys  []string
}

// renovateOverrideSettings are the packageRule keys that rename the dependency a rule selects: Renovate then
// looks the pin up as a dependency this check does not read.
var renovateOverrideSettings = []string{"overrideDatasource", "overrideDepName", "overridePackageName"}

// disables reports whether the rule switches the pins it selects off in any way.
func (r renovateSettingRule) disables() bool {
	return (r.setsEnabled && !r.enabled) || len(r.disabledUpdateTypes()) > 0 || len(r.ignoreDeps) > 0
}

// disabledUpdateTypes returns the update-type settings of the rule that set enabled: false.
func (r renovateSettingRule) disabledUpdateTypes() []string {
	var names []string

	for _, updateType := range r.updateTypes {
		if !updateType.enabled {
			names = append(names, updateType.String())
		}
	}

	return names
}

// disabling names the ways the rule switches the pins it selects off, for a finding about a matcher this
// check cannot read.
func (r renovateSettingRule) disabling() string {
	var ways []string

	if r.setsEnabled && !r.enabled {
		ways = append(ways, "enabled: false")
	}

	ways = append(ways, r.disabledUpdateTypes()...)

	if len(r.ignoreDeps) > 0 {
		ways = append(ways, "ignoreDeps")
	}

	return strings.Join(ways, ", ")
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
// Renovate's MatchManagersMigration does: it renames the exact entry regex alone, so a negated !regex stays
// !regex and excludes nothing.
func renovateLegacyManagerName(text string) string {
	if text == renovateLegacyRegexManager {
		return renovateCustomRegexManager
	}

	return text
}

// renovateIsMatcherKey reports whether a packageRule key selects something in Renovate: every match* key, and
// every exclude* key, which Renovate migrates to a negation.
func renovateIsMatcherKey(key string) bool {
	return strings.HasPrefix(key, "match") || strings.HasPrefix(key, "exclude")
}

// renovateUnreadMatcherKeys returns the matcher keys of a packageRule this check does not read, sorted.
func renovateUnreadMatcherKeys(object map[string]any) []string {
	var keys []string

	for key := range object {
		if renovateIsMatcherKey(key) && !slices.Contains(renovateDisablingMatchers, key) {
			keys = append(keys, key)
		}
	}

	sort.Strings(keys)

	return keys
}

// renovateUnreadRuleSettings are the packageRule keys this check cannot read, which it reports whether or not
// the rule selects a pin: force, whose forced settings it does not evaluate; extends, a preset expansion it
// does not do; and a nested packageRules, whose rules it does not fold.
var renovateUnreadRuleSettings = []string{"force", "extends", "packageRules"}

// renovateUnreadRuleKeys returns the keys of renovateUnreadRuleSettings a packageRule sets, in that order.
func renovateUnreadRuleKeys(object map[string]any) []string {
	var keys []string

	for _, key := range renovateUnreadRuleSettings {
		if _, ok := object[key]; ok {
			keys = append(keys, key)
		}
	}

	return keys
}

// renovateDisablingPresets are the presets that switch updating off for a reason of their own, which this
// check reports rather than expands wherever an extends names one.
var renovateDisablingPresets = []string{
	":disableRenovate",
	":disableDigestUpdates",
	":disableDomain",
	":disableHost",
}

// renovateDisablingPreset returns the first extends entry that names one of renovateDisablingPresets, by its
// short name or its default: name, with or without arguments.
func renovateDisablingPreset(presets []string) (string, bool) {
	for _, preset := range presets {
		name, _, _ := strings.Cut(preset, "(")
		if rest, ok := strings.CutPrefix(name, "default:"); ok {
			name = ":" + rest
		}

		if slices.Contains(renovateDisablingPresets, name) {
			return preset, true
		}
	}

	return "", false
}

// renovateExtendsFinding reads the extends of one object (the top level, the manager-level regex object or a
// regex customManagers entry) and returns a finding when its value cannot be read or names a preset of
// renovateDisablingPresets, with the presets it names.
func renovateExtendsFinding(object map[string]any, label string) ([]string, string) {
	value, ok := object["extends"]
	if !ok {
		return nil, ""
	}

	presets, err := parseRenovateExtends(value)
	if err != nil {
		return nil, fmt.Sprintf("%s: this test cannot read %sextends: %v, so whether it switches a pinned dependency off cannot be checked (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, label, err)
	}

	if preset, ok := renovateDisablingPreset(presets); ok {
		return presets, fmt.Sprintf("%s: this test cannot read %sextends: it names the preset %s, which switches updating off and which this test does not expand, so which pins it switches off cannot be checked (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, label, preset)
	}

	return presets, ""
}

// renovateBaseUpdateType is an update-type setting of the top level or of the manager-level regex object:
// the baseline the packageRules fold onto, name by name, and the words a finding adds after it.
type renovateBaseUpdateType struct {
	setting renovateUpdateType
	of      string
}

// renovateUpdateTypeState is where an update type's enabled stands for one dependency once the baseline and
// the matching packageRules are folded: its value and the words naming the setting that decided it.
type renovateUpdateTypeState struct {
	enabled bool
	by      string
}

// renovateUpdateTypes returns the update-type objects of one object that set enabled, true or false, in the
// order of renovateUpdateTypeSettings, and an error for the first one this check cannot read. A packageRule's
// settings fold in document order by name, as enabled does.
func renovateUpdateTypes(object map[string]any) ([]renovateUpdateType, error) {
	var settings []renovateUpdateType

	for _, name := range renovateUpdateTypeSettings {
		value, ok := object[name]
		if !ok {
			continue
		}

		setting, isObject := value.(map[string]any)
		if !isObject {
			return nil, fmt.Errorf("%s holds %T, no object", name, value)
		}

		enabled, set, err := renovateEnabled(setting)
		if err != nil {
			return nil, fmt.Errorf("%s's %w", name, err)
		}

		if set {
			settings = append(settings, renovateUpdateType{name: name, enabled: enabled})
		}
	}

	return settings, nil
}

// renovateSettingRules returns, in document order, the packageRules that set enabled or an update type's
// enabled, switch the pins they select off another way (an ignoreDeps), or set an override*, with findings
// for what it cannot read: one per unread matcher of a disabling rule (a matcher key it does not read, a
// matcher value that is no array of strings, or an entry that does not read), and one naming a rule that sets
// an override* and holds a matcher entry it cannot read. An overriding rule beside a matcher key it does not
// read is returned with that key noted and its read matchers, which bound what it selects, since an unread
// key can only narrow it; it takes no part in the fold. An enabling rule it cannot read is left out, which
// can only keep a dependency disabled that the rule would have enabled, so the check reports more, never
// less. A packageRules that is no array, an entry that is no object, a rule that sets force, extends or a
// nested packageRules, and a rule whose settings do not read are findings too.
func renovateSettingRules(doc map[string]any) ([]renovateSettingRule, []string) {
	value, present := doc["packageRules"]

	entries, isArray := value.([]any)
	if present && !isArray {
		return nil, []string{fmt.Sprintf("%s: this test cannot read the top-level packageRules: it holds %T, no array, so whether it switches a pinned dependency off cannot be checked (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, value)}
	}

	var rules []renovateSettingRule

	var findings []string

	unread := func(description string, err error) {
		findings = append(findings, fmt.Sprintf("%s: the packageRule %q %v, so whether it disables the pins it selects cannot be read (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, description, err))
	}

	for i, entry := range entries {
		object, ok := entry.(map[string]any)
		if !ok {
			findings = append(findings, fmt.Sprintf("%s: this test cannot read the packageRules entry %d: it holds %T, no object, so whether it switches a pinned dependency off cannot be checked (CLAUDE.md rule 7, issue #981)",
				renovateConfigPath, i, entry))

			continue
		}

		description := renovateRuleDescription(object)

		if unreadKeys := renovateUnreadRuleKeys(object); len(unreadKeys) > 0 {
			for _, key := range unreadKeys {
				findings = append(findings, fmt.Sprintf("%s: the packageRule %q sets %s, which this test cannot read, so which pins it switches off cannot be checked: write the rule without %s (CLAUDE.md rule 7, issue #981)",
					renovateConfigPath, description, key, key))
			}

			continue
		}

		enabled, set, err := renovateEnabled(object)
		if err != nil {
			unread(description, err)

			continue
		}

		updateTypes, err := renovateUpdateTypes(object)
		if err != nil {
			unread(description, err)

			continue
		}

		var ignoreDeps []string

		if value, ok := object["ignoreDeps"]; ok {
			if ignoreDeps, err = parseRenovateStrings(value); err != nil {
				unread(description, fmt.Errorf("sets an ignoreDeps that %w", err))

				continue
			}
		}

		rule := renovateSettingRule{
			description: description,
			setsEnabled: set,
			enabled:     enabled,
			updateTypes: updateTypes,
			ignoreDeps:  ignoreDeps,
		}

		rule.overrides = renovateOverrideKeys(object)

		// A rule whose matchers do not all read is left out of the fold: it is a finding when it disables the
		// pins it selects, and an overriding rule is one, naming the rule, when a matcher entry it holds cannot
		// be read. An overriding rule beside a matcher key this check does not read is judged by the matchers
		// it does read: an unread key can only narrow what the rule selects, since Renovate requires every
		// matcher to match, so the read matchers bound the pins it may rename.
		if !set && len(updateTypes) == 0 && !rule.disables() && len(rule.overrides) == 0 {
			continue
		}

		matchers, unreadKeys, unreadEntries := renovateReadRule(object, rule)
		if len(unreadKeys) == 0 && len(unreadEntries) == 0 {
			rule.matchers = matchers
			rules = append(rules, rule)

			continue
		}

		switch {
		case rule.disables():
			findings = append(findings, unreadKeys...)
			findings = append(findings, renovateUnreadEntryFindings(rule, unreadEntries)...)
		case len(rule.overrides) > 0 && len(unreadEntries) > 0:
			findings = append(findings, renovateUnreadOverrideFinding(rule, unreadEntries))
		case len(rule.overrides) > 0:
			rule.matchers = matchers
			rule.unreadKeys = renovateUnreadMatcherKeys(object)
			rules = append(rules, rule)
		}
	}

	return rules, findings
}

// renovateUnreadEntry is a matcher this check reads by its key whose value or one of whose entries it cannot
// read.
type renovateUnreadEntry struct {
	key string
	err error
}

// renovateUnreadEntryFindings returns a finding for each matcher of a disabling rule whose entries this check
// cannot read.
func renovateUnreadEntryFindings(rule renovateSettingRule, entries []renovateUnreadEntry) []string {
	findings := make([]string, 0, len(entries))

	for _, entry := range entries {
		findings = append(findings, fmt.Sprintf("%s: the packageRule %q sets %s, and this test cannot read its %s: %v, so which pins it disables cannot be checked: write the matcher as an array of exact names, globs or /regular expressions/ (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, rule.description, rule.disabling(), entry.key, entry.err))
	}

	return findings
}

// renovateUnreadOverrideFinding returns the one finding of a rule that sets an override* and holds matcher
// entries this check cannot read: which pins it selects, and so renames, cannot be read, so the rule is the
// finding rather than each pin.
func renovateUnreadOverrideFinding(rule renovateSettingRule, entries []renovateUnreadEntry) string {
	reasons := make([]string, 0, len(entries))
	for _, entry := range entries {
		reasons = append(reasons, fmt.Sprintf("its %s: %v", entry.key, entry.err))
	}

	return fmt.Sprintf("%s: the packageRule %q sets %s, and this test cannot read %s, so which pins it renames, and so whether a rule disables the dependency Renovate looks them up as, cannot be checked: write the matcher as an array of exact names, globs or /regular expressions/ (CLAUDE.md rule 7, issue #981)",
		renovateConfigPath, rule.description, strings.Join(rule.overrides, ", "), strings.Join(reasons, "; "))
}

// renovateReadRule reads the matchers of a packageRule that sets enabled, switches pins off or overrides the
// dependency, and returns a finding for each matcher key it does not read and, apart, each matcher it reads
// by key whose value it cannot read.
func renovateReadRule(object map[string]any, rule renovateSettingRule) ([]renovateMatcher, []string, []renovateUnreadEntry) {
	var (
		matchers      []renovateMatcher
		unread        []string
		unreadEntries []renovateUnreadEntry
	)

	description, disabling := rule.description, rule.disabling()

	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	for _, key := range keys {
		if !renovateIsMatcherKey(key) {
			continue
		}

		if !slices.Contains(renovateDisablingMatchers, key) {
			unread = append(unread, fmt.Sprintf("%s: the packageRule %q sets %s and matches with %s, no matcher this test reads (%s), so which pins it disables cannot be checked: read the matcher here, or disable the dependency with the matchers this test reads (CLAUDE.md rule 7, issue #981)",
				renovateConfigPath, description, disabling, key, strings.Join(renovateDisablingMatchers, ", ")))

			continue
		}

		var rewrite func(string) string
		if key == "matchManagers" {
			rewrite = renovateLegacyManagerName
		}

		entries, err := parseRenovateEntries(object[key], parseRenovateMatcherEntry, rewrite)
		if err != nil {
			unreadEntries = append(unreadEntries, renovateUnreadEntry{key: key, err: err})

			continue
		}

		matchers = append(matchers, renovateMatcher{key: key, entries: entries})
	}

	return matchers, unread, unreadEntries
}

// renovatePaths is one ignorePaths or includePaths list, read: where it comes from, as the words a finding
// adds after the setting's name (empty for the top level), and its entries.
type renovatePaths struct {
	of      string
	entries []renovateEntry
}

// ignores returns the first entry that leaves the file out: Renovate ignores a file when an entry is a
// substring of its path or a glob that matches it, a negated glob matching every file it does not. Renovate
// runs the substring test on every entry, a negated one's text, its ! included, too.
func (p renovatePaths) ignores(file string) (string, bool) {
	for _, entry := range p.entries {
		if strings.Contains(file, entry.text) {
			return entry.text, true
		}

		if entry.re.MatchString(file) != entry.negated {
			return entry.text, true
		}
	}

	return "", false
}

// keeps reports whether an includePaths entry keeps the file: Renovate keeps a file an entry equals or
// matches as a glob, a negated glob matching every file it does not.
func (p renovatePaths) keeps(file string) bool {
	for _, entry := range p.entries {
		if entry.text == file || entry.re.MatchString(file) != entry.negated {
			return true
		}
	}

	return false
}

// renovateIgnoreDeps is one ignoreDeps list, read: where it comes from and the names it holds, which Renovate
// compares exactly.
type renovateIgnoreDeps struct {
	of    string
	names []string
}

// renovateSwitches are the configuration's ways to switch a pin off outside packageRules, read once: each is
// empty when the configuration does not set it.
type renovateSwitches struct {
	topLevel       bool
	managers       string
	managerObject  string
	customManagers map[string]bool
	updateTypes    []renovateBaseUpdateType
	ignorePaths    []renovatePaths
	includePaths   []renovatePaths
	ignoreDeps     []renovateIgnoreDeps
	overrides      []renovateObjectOverrides
}

// renovateObjectOverrides are the override* keys the top level or the manager-level regex object sets, which
// rename the dependency of every pin the configuration reads: where they are set, as the words naming the
// object in a finding, and the keys.
type renovateObjectOverrides struct {
	label string
	keys  []string
}

// renovateOverrideKeys returns the override* keys an object sets, in renovateOverrideSettings' order.
func renovateOverrideKeys(object map[string]any) []string {
	var keys []string

	for _, key := range renovateOverrideSettings {
		if _, ok := object[key]; ok {
			keys = append(keys, key)
		}
	}

	return keys
}

// readRenovateSwitches reads the switches outside packageRules, with one finding per value this check cannot
// read; an override* set at the top level or in the manager-level regex object is kept, so that each pin it
// renames is a finding of its own.
func readRenovateSwitches(doc map[string]any) (renovateSwitches, []string) {
	var (
		switches renovateSwitches
		findings []string
		// The manager-level regex object's update-type settings are merged over the top level's, so they are
		// added to the baseline after them.
		managerUpdateTypes []renovateBaseUpdateType
	)

	unread := func(setting string, err error) {
		findings = append(findings, fmt.Sprintf("%s: this test cannot read %s: %v, so whether it switches a pinned dependency off cannot be checked (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, setting, err))
	}

	if keys := renovateOverrideKeys(doc); len(keys) > 0 {
		switches.overrides = append(switches.overrides, renovateObjectOverrides{label: "the top level", keys: keys})
	}

	if enabled, _, err := renovateEnabled(doc); err != nil {
		unread("the top-level enabled", err)
	} else {
		switches.topLevel = !enabled
	}

	if value, ok := doc["enabledManagers"]; ok {
		if names, err := parseRenovateStrings(value); err != nil {
			unread("the top-level enabledManagers", err)
		} else if len(names) > 0 && !slices.Contains(names, renovateCustomRegexManager) && !slices.Contains(names, renovateLegacyRegexManager) {
			switches.managers = fmt.Sprintf("is disabled by enabledManagers, which names neither %s nor %s", renovateCustomRegexManager, renovateLegacyRegexManager)
		}
	}

	if value, ok := doc[renovateLegacyRegexManager]; ok {
		object, isObject := value.(map[string]any)
		if !isObject {
			unread("the manager-level regex object", fmt.Errorf("it holds %T, no object", value))
		} else {
			if enabled, _, err := renovateEnabled(object); err != nil {
				unread("the manager-level regex object's enabled", err)
			} else if !enabled {
				switches.managerObject = "is disabled by the manager-level \"regex\" object, which sets enabled: false"
			}

			if settings, err := renovateUpdateTypes(object); err != nil {
				unread("the manager-level regex object's update-type settings", err)
			} else {
				for _, setting := range settings {
					managerUpdateTypes = append(managerUpdateTypes, renovateBaseUpdateType{setting: setting, of: " of the manager-level regex object"})
				}
			}

			if keys := renovateOverrideKeys(object); len(keys) > 0 {
				switches.overrides = append(switches.overrides, renovateObjectOverrides{label: "the manager-level regex object", keys: keys})
			}

			if _, ok := object["packageRules"]; ok {
				unread("the manager-level regex object's packageRules", errors.New("Renovate reads no packageRules there"))
			}

			if _, finding := renovateExtendsFinding(object, "the manager-level regex object's "); finding != "" {
				findings = append(findings, finding)
			}

			findings = append(findings, switches.readPathSettings(object, " of the manager-level regex object", "the manager-level regex object's ")...)
		}
	}

	if settings, err := renovateUpdateTypes(doc); err != nil {
		unread("the top-level update-type settings", err)
	} else {
		for _, setting := range settings {
			switches.updateTypes = append(switches.updateTypes, renovateBaseUpdateType{setting: setting, of: " at the top level"})
		}
	}

	switches.updateTypes = append(switches.updateTypes, managerUpdateTypes...)

	customManagers, cmFindings := readDisabledCustomManagers(doc)
	switches.customManagers = customManagers
	findings = append(findings, cmFindings...)

	findings = append(findings, switches.readPathSettings(doc, "", "the top-level ")...)

	switches.ignorePaths = append(switches.ignorePaths, renovatePaths{of: " of Renovate's default ignorePaths", entries: mustRenovatePaths(renovateDefaultIgnorePaths)})

	presets, extendsFinding := renovateExtendsFinding(doc, "the top-level ")
	if extendsFinding != "" {
		findings = append(findings, extendsFinding)
	}

	if i := slices.IndexFunc(presets, func(preset string) bool { return slices.Contains(renovateIgnoreModulesAndTestsPresets, preset) }); i >= 0 {
		switches.ignorePaths = append(switches.ignorePaths, renovatePaths{
			of:      fmt.Sprintf(" of the :ignoreModulesAndTests preset, which extends brings in by naming %s", presets[i]),
			entries: mustRenovatePaths(renovateIgnoreModulesAndTestsPaths),
		})
	}

	return switches, findings
}

// readPathSettings reads the ignorePaths, includePaths and ignoreDeps of one object, the top level or the
// manager-level regex object, into the switches; of is the words a finding adds after the setting's name and
// label the words naming the object in a finding about a value this check cannot read. An empty includePaths
// keeps every file, as Renovate filters only on a non-empty one.
func (s *renovateSwitches) readPathSettings(object map[string]any, of, label string) []string {
	var findings []string

	unread := func(key string, err error) {
		findings = append(findings, fmt.Sprintf("%s: this test cannot read %s%s: %v, so whether it switches a pinned dependency off cannot be checked (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, label, key, err))
	}

	if value, ok := object["ignorePaths"]; ok {
		if entries, err := parseRenovateEntries(value, parseRenovatePathEntry, nil); err != nil {
			unread("ignorePaths", err)
		} else {
			s.ignorePaths = append(s.ignorePaths, renovatePaths{of: of, entries: entries})
		}
	}

	if value, ok := object["includePaths"]; ok {
		if entries, err := parseRenovateEntries(value, parseRenovatePathEntry, nil); err != nil {
			unread("includePaths", err)
		} else if len(entries) > 0 {
			s.includePaths = append(s.includePaths, renovatePaths{of: of, entries: entries})
		}
	}

	if value, ok := object["ignoreDeps"]; ok {
		if names, err := parseRenovateStrings(value); err != nil {
			unread("ignoreDeps", err)
		} else {
			s.ignoreDeps = append(s.ignoreDeps, renovateIgnoreDeps{of: of, names: names})
		}
	}

	return findings
}

// mustRenovatePaths reads this file's own lists of path globs, which all read.
func mustRenovatePaths(texts []string) []renovateEntry {
	entries := make([]renovateEntry, 0, len(texts))

	for _, text := range texts {
		entry, err := parseRenovatePathEntry(text)
		if err != nil {
			panic(err)
		}

		entries = append(entries, entry)
	}

	return entries
}

// readDisabledCustomManagers returns the descriptions of the customManagers entries of customType regex that
// set enabled: false, with a finding per such entry whose enabled cannot be read and one for a customManagers
// that is no array. An entry of another customType reads no pin the audit finds, so it disables none, even
// when it shares a regex entry's description.
func readDisabledCustomManagers(doc map[string]any) (map[string]bool, []string) {
	disabled := map[string]bool{}

	value, present := doc["customManagers"]

	entries, isArray := value.([]any)
	if present && !isArray {
		return disabled, []string{fmt.Sprintf("%s: this test cannot read the top-level customManagers: it holds %T, no array, so whether it switches a pinned dependency off cannot be checked (CLAUDE.md rule 7, issue #981)",
			renovateConfigPath, value)}
	}

	var findings []string

	for i, entry := range entries {
		object, ok := entry.(map[string]any)
		if !ok {
			findings = append(findings, fmt.Sprintf("%s: this test cannot read the customManagers entry %d: it holds %T, no object, so whether it switches a pinned dependency off cannot be checked (CLAUDE.md rule 7, issue #981)",
				renovateConfigPath, i, entry))

			continue
		}

		if customType, _ := object["customType"].(string); customType != renovateLegacyRegexManager {
			continue
		}

		description, _ := object["description"].(string)

		if _, finding := renovateExtendsFinding(object, fmt.Sprintf("the customManagers entry %q's ", description)); finding != "" {
			findings = append(findings, finding)
		}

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

// parseRenovateExtends reads extends: an array of strings, or a bare string, which Renovate coerces to a list
// of one.
func parseRenovateExtends(value any) ([]string, error) {
	if text, ok := value.(string); ok {
		return []string{text}, nil
	}

	return parseRenovateStrings(value)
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

	for _, paths := range s.ignorePaths {
		if entry, ok := paths.ignores(dep.file); ok {
			by = append(by, fmt.Sprintf("is disabled by the ignorePaths entry %q%s, which matches %s", entry, paths.of, dep.file))
		}
	}

	for _, paths := range s.includePaths {
		if !paths.keeps(dep.file) {
			by = append(by, fmt.Sprintf("is left out by includePaths%s, no entry of which keeps %s", paths.of, dep.file))
		}
	}

	for _, deps := range s.ignoreDeps {
		if slices.Contains(deps.names, dep.depName) {
			by = append(by, fmt.Sprintf("is disabled by ignoreDeps%s, which names it", deps.of))
		}
	}

	return by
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

	deps, depFindings := digestDependencies(t, managers, files)
	findings = append(findings, depFindings...)

	for _, dep := range deps {
		// An override* at the top level or in the manager-level regex object renames the dependency of every pin
		// the configuration reads, so Renovate looks the pin up as a dependency this check does not read: the
		// pin is a finding, and no fold.
		if len(switches.overrides) > 0 {
			for _, overrides := range switches.overrides {
				findings = append(findings, fmt.Sprintf("%s:%d: this test cannot read the dependency of the %s %s (%s, datasource %s): %s of %s sets %s, so Renovate looks the pin up as a dependency this test does not read, and whether the configuration disables it cannot be checked: set the override in a packageRule that selects no pin (CLAUDE.md rule 7, issue #981)",
					dep.file, dep.line, dep.kind, dep.digest, dep.depName, dep.datasource, overrides.label, renovateConfigPath, strings.Join(overrides.keys, ", ")))
			}

			continue
		}

		// A rule that overrides the dependency's name or datasource and selects the pin, so Renovate looks the
		// pin up as a dependency this check does not read: the pin is a finding, and no fold. A rule beside a
		// matcher key this check does not read is judged by its read matchers, which bound what it selects, so
		// the pin may be renamed.
		if i := slices.IndexFunc(rules, func(rule renovateSettingRule) bool { return len(rule.overrides) > 0 && rule.selects(dep) }); i >= 0 {
			rule := rules[i]

			if len(rule.unreadKeys) > 0 {
				findings = append(findings, fmt.Sprintf("%s:%d: this test cannot read the dependency of the %s %s (%s, datasource %s): the packageRule %q sets %s and matches with %s, no matcher this test reads, and the matchers it does read select the pin, so the rule may rename it to a dependency this test does not read, and whether the configuration disables it cannot be checked: narrow the rule's read matchers so they select no pin, or name the pin in no override (CLAUDE.md rule 7, issue #981)",
					dep.file, dep.line, dep.kind, dep.digest, dep.depName, dep.datasource, rule.description, strings.Join(rule.overrides, ", "), strings.Join(rule.unreadKeys, ", ")))

				continue
			}

			findings = append(findings, fmt.Sprintf("%s:%d: this test cannot read the dependency of the %s %s (%s, datasource %s): the packageRule %q selects it and sets %s, so Renovate looks the pin up as a dependency this test does not read, and whether the configuration disables it cannot be checked: narrow the rule so it selects no pin, or name the pin in no override (CLAUDE.md rule 7, issue #981)",
				dep.file, dep.line, dep.kind, dep.digest, dep.depName, dep.datasource, rule.description, strings.Join(rule.overrides, ", ")))

			continue
		}

		by := switches.reasons(dep)

		// The last matching rule that sets enabled decides, as Renovate merges packageRules in order, and so
		// does the last setting of an update type's enabled, name by name, the top level's and the
		// manager-level regex object's settings being the baseline the matching rules fold onto. An ignoreDeps
		// that names the dependency switches it off in every rule that selects it.
		var last *renovateSettingRule

		updateTypeStates := map[string]renovateUpdateTypeState{}

		for _, base := range switches.updateTypes {
			updateTypeStates[base.setting.name] = renovateUpdateTypeState{enabled: base.setting.enabled, by: base.setting.String() + base.of}
		}

		for i := range rules {
			// A rule read by its read matchers alone, an upper bound, takes no part in the fold.
			if len(rules[i].unreadKeys) > 0 || !rules[i].selects(dep) {
				continue
			}

			if rules[i].setsEnabled {
				last = &rules[i]
			}

			for _, updateType := range rules[i].updateTypes {
				updateTypeStates[updateType.name] = renovateUpdateTypeState{
					enabled: updateType.enabled,
					by:      fmt.Sprintf("%s of the packageRule %q", updateType, rules[i].description),
				}
			}

			if slices.Contains(rules[i].ignoreDeps, dep.depName) {
				by = append(by, fmt.Sprintf("is disabled by the ignoreDeps of the packageRule %q, which names it", rules[i].description))
			}
		}

		for _, name := range renovateUpdateTypeSettings {
			if state, ok := updateTypeStates[name]; ok && !state.enabled {
				by = append(by, "is disabled by "+state.by)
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
// or a .deb's version beside its digest — and the manager whose match it is. A pin no match reads names no
// dependency here: the audit's own findings already cover it. A match that captures a packageName and no
// depName is named by the packageName, as Renovate's normalizeDepNames names it. A match whose manager sets a
// dependency-naming template (renovateDependencyTemplates), which Renovate applies after the match in place of
// the captured group, and a match that captures neither name or no datasource, are findings naming the pin:
// this check does not expand templates, so it cannot read which dependency that is.
func digestDependencies(t *testing.T, managers []renovateManager, files map[string]string) ([]digestDependency, []string) {
	t.Helper()

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}

	sort.Strings(names)

	var (
		deps     []digestDependency
		findings []string
	)

	// A manager's dependency-naming templates, by the description its captures carry: two entries that share
	// a description share their templates, which can only report more.
	templates := map[string][]string{}

	for _, manager := range managers {
		for _, template := range manager.templates {
			if !slices.Contains(templates[manager.description], template) {
				templates[manager.description] = append(templates[manager.description], template)
			}
		}
	}

	for _, name := range names {
		file := newDigestFile(name, files[name])

		pins, _ := file.digestPins()
		captures := file.digestCaptures(t, managers)

		for _, pin := range pins {
			for _, reader := range pin.dependencyReaders(captures) {
				if set := templates[reader.manager]; len(set) > 0 {
					findings = append(findings, fmt.Sprintf("%s:%d: this test cannot read the dependency of the %s %s: the customManager %q's match reads it and sets %s, which Renovate applies after the match in place of the captured group and which this test does not expand, so whether the configuration disables it cannot be checked: remove the template, or read the dependency from the captured groups alone (CLAUDE.md rule 7, issue #981)",
						pin.file, pin.line, pin.kind, pin.digest, reader.manager, strings.Join(set, ", ")))

					continue
				}

				// Renovate's normalizeDepNames makes the depName the packageName when a match captures only the
				// latter.
				depName := reader.depName
				if depName == "" {
					depName = reader.packageName
				}

				if depName == "" || reader.datasource == "" {
					findings = append(findings, fmt.Sprintf("%s:%d: this test cannot read the dependency of the %s %s: the customManager %q's match reads it but captures neither a depName nor a packageName, or no datasource, so whether the configuration disables it cannot be checked: capture the depName and the datasource as named groups (CLAUDE.md rule 7, issue #981)",
						pin.file, pin.line, pin.kind, pin.digest, reader.manager))

					continue
				}

				deps = append(deps, digestDependency{
					file:        pin.file,
					line:        pin.line,
					kind:        pin.kind,
					digest:      pin.digest,
					depName:     depName,
					packageName: reader.packageName,
					datasource:  reader.datasource,
					manager:     reader.manager,
				})
			}
		}
	}

	return deps, findings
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

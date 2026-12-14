// Pins issue #981: a pin the digest audit reads is still never updated when .github/renovate.json5 switches
// its dependency off — a packageRules entry with enabled: false whose matchers all match it, an ignoreDeps
// entry equal to its name, an ignorePaths or includePaths that leaves its file out, a manager or a
// customManagers entry that is off, and the rest below — so the audit also asks, for every pin it finds,
// whether the configuration disables that pin's dependency, and fails on one it does unless an explicit
// exception names the dependency with a reason. The exception list is checked as the pins are: an entry that
// holds no reason, and an entry naming no dependency the configuration disables, is a finding of its own, so
// the list cannot outlive what it was written for.
//
// The dependency is the pin's as the matching customManager match yields it: the depName and datasource its
// groups capture, and the file the pin sits in, which is what the configuration's matchers are read against.
// A capture that names a packageName and no depName names its dependency by that packageName, which Renovate's
// normalizeDepNames makes the depName; only a capture that names neither, or names no datasource, leaves the
// dependency unreadable. A .deb pin's dependency is the one its version's annotation names, which is the value
// the deb datasource bumps.
//
// A packageRule is read the way Renovate reads one. Its matchers are ANDed, and a key the rule does not set
// matches everything. The matcher keys it reads are matchDepNames, read against the pin's depName;
// matchPackageNames, read against the packageName the pin's manager captures as a named group when it captures
// one and its depName otherwise; matchDatasources; matchFileNames; and matchManagers. Every key whose name
// starts with match or exclude selects something in Renovate, which
// migrates the exclude* keys to negations, so a key this test does not read — matchUpdateTypes or
// matchDepTypes, say — is never silently ignored: on a disabling rule it is a finding, because a rule whose
// disabling this check cannot read is one whose disabling it cannot see, and an enabling rule that holds one
// is left out of the fold, which can only keep a dependency disabled that the rule would have enabled. A key
// that is no matcher, description and groupName among them, selects nothing and so changes no verdict. A
// customManagers entry is `customType: 'regex'`, which Renovate runs as the manager regex — the key the entry's
// own configuration sits under — and a matcher sees that manager as custom.regex, so a disabling rule that
// names matchManagers matches a pin exactly when it names custom.regex, whose legacy name regex Renovate still
// migrates and this check reads as the same manager. The migration renames the exact entry alone, so a negated
// !regex stays !regex and excludes nothing.
//
// An entry of a matcher list is an exact name, a glob, or a /regular expression/, the case-insensitive form
// /re/i included, and a leading ! negates it. This check cuts one ! and refuses an entry that still starts
// with one after it (!!x): Renovate's minimatch toggles every leading ! and so reads !!x as x, a shape this
// check does not follow and refuses, which only over-reports. A path entry negated twice is refused for the
// same reason, although Renovate reads it as the path it is — again an over-report, never a passed pin. So is
// a bare /, // or /i, which Renovate's isRegexMatch takes for a regular expression whatever its length — / and
// // its empty expression, which matches every value, and /i the expression i — and this check refuses rather
// than guess at one. An entry whose raw pattern starts with # is a minimatch comment, which matches nothing,
// so a shape this check cannot read exactly is refused rather than read as the glob it looks like — minimatch
// tests the comment before it cuts a leading !, so !#x is no comment but the negated literal glob #x, which
// leaves the name #x out and selects every other one. A glob's ** crosses path segments only as a whole
// segment, and is a * anywhere else. A negated entry that
// matches wins over the positives, and a list of negations alone selects every value none of them excludes.
// Renovate short-circuits the un-negated * alone, which is everything, and no other entry: !* is a negated
// minimatch glob, whose * crosses no /, so it matches — and then excludes — every value without a / and
// selects every value that holds one. A glob this check cannot read exactly is a finding rather than a guess:
// a character class, a brace, an extglob (the characters (, ) and |), the escape \ and a body negated twice.
// The name matchers fold case, and so does matchFileNames, as Renovate's minimatch does; only ignorePaths and
// includePaths are case-sensitive.
//
// The packageRules are folded in document order, the last one that sets enabled and selects the dependency
// deciding its state, as Renovate merges them. An update-type setting folds in that order too, by name: the
// top level's and the manager-level regex object's settings are the baseline the rules are folded onto, so a
// matching rule's digest: { enabled: true } lifts the top-level digest: { enabled: false } and an earlier
// matching rule's alike.
//
// The ways this check reads a pin switched off, and nothing else, are: enabled: false; an enabledManagers list
// that names neither custom.regex nor regex, an empty list filtering nothing; a manager-level regex object
// with enabled: false, and the ignorePaths, ignoreDeps and includePaths inside that object, read as at the
// top level; a customManagers entry with enabled: false, which switches off the pins its matches read; an
// ignorePaths entry that is a substring of the pin's file or a glob that matches it, a negated entry's
// substring counting as it does in Renovate, which tests every entry; an includePaths list, when
// non-empty, that names no file of the pin; an ignoreDeps entry equal to the dependency's name, which Renovate
// compares exactly, at the top level or inside a packageRule that selects the dependency, where it reads the
// list before it looks the dependency up; a digest, pin, pinDigest, major, minor or patch object with
// enabled: false, at the top level, inside the manager-level regex object or inside a packageRule that selects
// the pin, which switches off that update type, a digest pin's update being a digest's or a version's; a
// packageRule that sets force, a nested packageRules or an extends, which this check cannot read and so reports
// whether or not it selects a pin; Renovate's default ignorePaths, **/node_modules/** and **/bower_components/**,
// which apply with no extends at all; and
// the further ignorePaths of the :ignoreModulesAndTests preset, **/vendor/**, **/examples/**,
// **/__tests__/**, **/test/**, **/tests/**, **/__fixtures__/**, **/.mise/locks/** and
// **/.config/mise/locks/**, when extends names that preset or the config:recommended or config:best-practices
// preset that includes it, as a list or as a bare string, which Renovate coerces. The custom.regex object
// disables nothing, since Renovate reads the manager under its regex name.
//
// What it does not read: any other preset's settings, which are not expanded — the presets not in the list
// above, and one that brings config:recommended in under another name, config:js-app and config:js-lib among
// them — and an extends naming one of the presets that switch updating off for a reason of their own,
// :disableRenovate, :disableDigestUpdates, :disableDomain and :disableHost, which this check reports rather
// than expands, wherever the extends sits; allowedVersions and ignoreVersions, which pin a dependency to a
// version range this check does not evaluate; overrideDatasource, overrideDepName and overridePackageName,
// which rename the dependency Renovate looks the pin up as, a name this check does not read, so a rule that
// sets one, whose matchers this check all reads and which selects a pin, is a finding, a rule that sets one
// and holds a matcher list entry it cannot read is a finding naming the rule, whether or not it disables
// anything, and a rule that sets one beside a matcher key it does not read is judged by the matchers it does
// read: an unread key can only narrow what the rule selects, since Renovate requires every matcher to match,
// so those read matchers bound the pins at risk and each pin they select is a finding, which is why the real
// configuration's OpenTofu rule passes, its matchManagers naming terraform and so selecting none of the
// custom-manager pins, while an override* set at the top level or in the manager-level regex object renames
// the dependency of every pin the configuration reads and is a finding for each of them; and the
// depNameTemplate, packageNameTemplate and datasourceTemplate of a customManager, which fill that field in
// after the match and so win over the group the matchString captures, so a capture that reads a pin and names
// neither a depName nor a packageName, or names no datasource, is a finding, and so is a manager that sets any
// of the three on a match that reads a pin, whether or not the group is captured; the ignorePaths,
// includePaths, ignoreDeps and packageRules set on a customManagers entry, which Renovate reads as that entry's
// own configuration rather than the manager's, and any other switch on one — a setting that could turn a pin
// off — but the entry's enabled and extends, the only switches this check reads there; Renovate's override*
// keys are packageRules options, so an entry that sets one is a setting this check does not read; glob
// character classes, braces, extglobs and escapes, which are findings; and the hosted app's own repository
// settings, which live outside the file. A setting whose value it cannot read — an enabled that is neither
// true nor false, a matcher held as a bare string, an ignoreDeps or includePaths that is no array of strings,
// an extends that is neither, a packageRules or customManagers that is no array, an entry of either that is
// no object, which the finding names by its index, a force, a packageRules key inside the manager-level
// regex object, and one inside a packageRule — is a finding rather than a guess.
//
// An exception is only an exception when it holds a reason. A dependency the configuration disables whose
// exception holds an empty reason keeps its finding for the disabling and gets the one for the empty reason,
// so a list written once cannot go on letting a pin go stale with nothing saying why.
//
// The findings a case expects, by the words they carry:
//
//   - a dependency a packageRule disables: "the dependency <depName>", "is disabled by the packageRule" and
//     the rule's description.
//   - a dependency another switch disables: "the dependency <depName>" and "is disabled by ignoreDeps", "is
//     disabled by the ignorePaths entry" and the entry, "is disabled by the customManagers entry", "is
//     disabled by the manager-level" object, "is disabled by enabledManagers" or "is disabled by the
//     configuration's top-level enabled: false"; the entry of a preset's ignorePaths with the words of the
//     preset the configuration's extends names.
//   - a dependency the configuration leaves out by a top-level includePaths: "is left out by includePaths" and
//     the pin's file.
//   - a dependency the pin's matches do not name, a capture that captures no depName and no packageName or no
//     datasource, and a manager whose dependency-naming template decides it: "cannot read" and the pin.
//   - a disabling rule holding a matcher key this test does not read: the key's name and "no matcher this
//     test reads".
//   - a rule setting an override and holding a matcher entry this test cannot read: the rule's description
//     and "cannot read".
//   - a setting whose value this test cannot read: the setting's name, the value it holds and why that cannot
//     be read.
//   - an exception with no reason: "holds no reason" and the dependency's name.
//   - an exception naming no disabled dependency: "names no dependency the configuration disables" and the
//     name.
package lint_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// renovateDisabledDigestExceptions are the pins .github/renovate.json5 may disable while the digest audit
// still finds them, each keyed by the pin's file and dependency with the reason it stays pinned and stale. It
// is empty: the configuration disables no dependency a pin belongs to, and an entry added here without a
// reason, or for a pin the configuration no longer disables, is a finding of the test below (issue #981).
var renovateDisabledDigestExceptions = map[string]string{}

// disabledExceptionKey keys one entry of renovateDisabledDigestExceptions: the file the pin sits in, one
// space, then the dependency it belongs to. An exception keyed by the dependency alone would excuse every
// file's pin of that dependency, so a rule that disables one workflow's dependency would let another
// workflow's pin go stale (issue #981).
func disabledExceptionKey(file, depName string) string {
	return file + " " + depName
}

// renovatePresetFixtureFile is the pin file of the cases a recommended preset's ignorePaths decides: the path
// sits under examples/, one of the directories the config:recommended preset leaves out of every update.
const renovatePresetFixtureFile = "examples/pinned/ci.yml"

// TestNoPinnedDigestIsDisabledByTheRenovateConfiguration pins that every dependency the digest audit finds a
// pin of is one Renovate still updates: none of the ways this file's header lists switches a pin's dependency
// off in .github/renovate.json5, and every exception the test holds names a dependency the configuration
// disables and says why it may stay stale (CLAUDE.md rule 7, issue #981). The second half proves the check
// reads the tree's dependencies rather than none: a rule that sets no matcher at all disables every one of
// them, so it must find every pin.
func TestNoPinnedDigestIsDisabledByTheRenovateConfiguration(t *testing.T) {
	t.Parallel()

	root := moduleRoot(t)

	managers := renovateCustomManagers(t, root)
	files := digestPinnedFiles(t, root, managers)

	for _, finding := range digestDisabledFindings(t, renovateDocument(t, root), renovateDisabledDigestExceptions, managers, files) {
		t.Error(finding)
	}

	// A rule with no matcher at all matches every dependency, so one disabling everything finds each pin the
	// audit reads: a check that derived no depName would report nothing here and pass the loop above for the
	// wrong reason.
	everything := disabledFixtureDocument(t, `{
	packageRules: [
		{
			description: 'fixture: every dependency is disabled',
			enabled: false,
		},
	],
}`)

	// The probe's verdict is one finding per pin the audit classifies: a dependency derived from no pin would
	// report fewer, and a pin read twice by two managers more.
	pins, _ := digestPinAudit(t, managers, files)

	if len(pins) == 0 {
		t.Fatal("digestPinAudit classified none of the tree's pins, so the probe below would compare against nothing (issue #981)")
	}

	if findings := digestDisabledFindings(t, everything, nil, managers, files); len(findings) != len(pins) {
		t.Errorf("digestDisabledFindings reported %d findings for a packageRule that disables every dependency, want %d, one per pin digestPinAudit classifies: the audit's pins are the dependencies this check is about, so a check that derived none of them reports nothing and one that derived a dependency twice reports it twice (CLAUDE.md rule 7, issue #981)", len(findings), len(pins))
	}
}

// disabledFixtureDocument reads a fixture's Renovate configuration as Renovate reads it: it writes the JSON5
// document at .github/renovate.json5 of a tree of its own, which is the path the repository's configuration
// sits at, and reads it back through renovateDocument, the package's one JSON5 reader.
func disabledFixtureDocument(t *testing.T, config string) map[string]any {
	t.Helper()

	root := t.TempDir()
	file := filepath.Join(root, filepath.FromSlash(renovateConfigPath))

	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatalf("create the directory of %s: %v", renovateConfigPath, err)
	}

	if err := os.WriteFile(file, []byte(config), 0o600); err != nil {
		t.Fatalf("write %s: %v", renovateConfigPath, err)
	}

	return renovateDocument(t, root)
}

// TestDigestDisabledFindings pins the audit's verdict on the ways .github/renovate.json5 can disable a
// dependency whose pin it finds, and on the ways it does not: a packageRule with enabled: false whose matchers
// all match it, ignoreDeps naming it exactly, an ignorePaths entry that matches its file or an includePaths
// that leaves that file out, a top-level enabled: false, enabledManagers that names no regex manager, the
// manager-level regex object (and the ignorePaths inside it), a customManagers entry that is off, a path
// Renovate's default ignorePaths or an extends preset's leave out, and the shapes that must not be taken for
// one — a rule for another dependency, another datasource, another file or another manager, a rule that
// matches with enabled: true or no enabled at all, a rule a later one enables, an ignoreDeps or includePaths
// entry that is a regular expression or a glob where Renovate reads a name or a path exactly, and a negation
// that leaves the dependency out. It pins the entry and shape forms too: the wildcard, a case-insensitive
// regular expression, a glob, a substring path, and the case folding of the name and file matchers against the
// case-sensitivity of ignorePaths and includePaths; a bare /, // or /i and a body negated twice, which it
// reports rather than reads; an extends naming a preset that disables, and an extends inside a packageRule; a
// nested packageRules and an entry of packageRules or customManagers that is no object; and a capture that names
// no depName, which leaves a pin with no dependency this check can read. It pins the exception list as well: an
// entry with a reason clears the finding, an entry with no reason leaves it and adds one of its own, and an
// entry naming no disabled dependency is a finding, so a stale exception fails rather than sitting in the file.
// The fixture file's pins are the audit's own, all read by the fixture managers, so each verdict is about the
// disabling and nothing else.
func TestDigestDisabledFindings(t *testing.T) {
	t.Parallel()

	// The fixture pins are no real digests: these checks read a pin's form, not its value.
	document := digestFixtureDocument(strings.Repeat("a", 64), dockerDigestPrefix+strings.Repeat("b", 64), strings.Repeat("c", 64))
	managers := digestFixtureManagers()
	files := map[string]string{digestFixtureFile: document}

	// disabledRule disables one dependency only: the datasource, the dep name and the file all have to match,
	// which pins that the matchers are ANDed.
	disabledRule := `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			matchFileNames: ['.github/workflows/*.yml'],
			enabled: false,
		},
	],
}`

	// nestedManagers returns the fixture's managers as reading rel instead of the fixture's file: the cases an
	// ignorePaths entry decides — a default one of Renovate's, or one the extends preset adds — need a pin under
	// one of the directories it names, and a manager that scans no file derives no dependency of it.
	nestedManagers := func(rel string) []renovateManager {
		nested := digestFixtureManagers()

		for i := range nested {
			nested[i].filePatterns = []string{"/^" + regexp.QuoteMeta(rel) + "$/"}
		}

		return nested
	}

	// A top-level includePaths keeps a list of files, so its cases need a second pin file beside the fixture's
	// own: secondFixtureFile holds the same three pins, read by managers that scan both files.
	const secondFixtureFile = "dev/pins.yml"

	bothManagers := digestFixtureManagers()

	for i := range bothManagers {
		bothManagers[i].filePatterns = []string{"/^(" + regexp.QuoteMeta(digestFixtureFile) + "|" + regexp.QuoteMeta(secondFixtureFile) + ")$/"}
	}

	bothFiles := map[string]string{digestFixtureFile: document, secondFixtureFile: document}

	// The container image's annotation is read a second time by a manager that captures a packageName beside the
	// depName, the two differing: Renovate hands a packageName group to matchPackageNames in place of the
	// depName, so a rule that names the one and one that names the other select the dependency differently
	// (issue #981).
	packageNameManagers := append(digestFixtureManagers(), renovateManager{
		description:  "fixture: the container image's package name beside its depName",
		filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
		matchStrings: []string{
			`# renovate: datasource=(?<datasource>docker) depName=(?<packageName>\S+)/(?<depName>\S+)\s+\S+:\s*"?(?<currentValue>[^"\s@]+)@(?<currentDigest>sha256:[a-f0-9]{64})"?`,
		},
	})

	// A customManager that fills its depName in from a depNameTemplate captures no depName group, and one that
	// fills its datasource in from a datasourceTemplate captures no datasource: the audit cannot read which
	// dependency the pin it reads belongs to, so the capture is a finding rather than a silent skip (issue #981).
	templateManagers := append(digestFixtureManagers(), renovateManager{
		description:  "fixture: a release asset's digest, its depName from a template",
		filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
		matchStrings: []string{
			`# renovate: datasource=(?<datasource>github-release-attachments)\s+depName=\S+ digestVersion=(?<currentValue>\S+)\s+\S+:\s*"(?<currentDigest>[a-f0-9]{64})"`,
		},
	})

	// A manager that sets a dependency-naming template names its dependency by that template, not by the group
	// its matchString captures: Renovate's createDependency applies the template after the match, so the name
	// the annotation spells is no longer the dependency the later rules see, and this check does not expand
	// templates. It reads the container image's pin beside the fixture's own managers, and the case's one
	// cannot-read finding is its (issue #981).
	templatedManagers := func(templates ...string) []renovateManager {
		return append(digestFixtureManagers(), renovateManager{
			description:  "fixture: the container image's digest, its dependency named by a template",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=(?<datasource>docker) depName=(?<depName>\S+)\s+\S+:\s*(?<currentValue>[^\s@]+)@(?<currentDigest>sha256:[a-f0-9]{64})`,
			},
			templates: templates,
		})
	}

	// A manager that captures a packageName and a datasource and no depName names its dependency as Renovate's
	// normalizeDepNames does, which makes the depName the packageName. It is the case's only manager, so each
	// pin it reads has one reader and each finding is about one dependency (issue #981).
	packageNameOnlyManagers := []renovateManager{
		{
			description:  "fixture: the container image's package name, no depName group",
			filePatterns: []string{`/^\.github/workflows/ci\.yml$/`},
			matchStrings: []string{
				`# renovate: datasource=(?<datasource>docker) depName=(?<packageName>\S+)\s+\S+:\s*(?<currentValue>[^\s@]+)@(?<currentDigest>sha256:[a-f0-9]{64})`,
			},
		},
	}

	cases := []struct {
		name       string
		config     string
		exceptions map[string]string
		// managers and files are the fixture's own, unless the case reads another file.
		managers []renovateManager
		files    map[string]string
		findings int
		want     []string
	}{
		{
			name:     "a dependency a packageRule disables",
			config:   disabledRule,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule", "fixture: the container image is disabled"},
		},
		{
			name:     "a dependency ignoreDeps disables",
			config:   "{ ignoreDeps: ['koalaman/shellcheck'] }",
			findings: 1,
			want:     []string{"the dependency koalaman/shellcheck", "is disabled by ignoreDeps"},
		},
		{
			name: "a disabling rule for another dependency",
			config: `{
	packageRules: [
		{
			description: 'fixture: another dependency is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['example.com/other'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule for another datasource",
			config: `{
	packageRules: [
		{
			description: 'fixture: the .deb datasource is disabled',
			matchDatasources: ['deb'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule for another file",
			config: `{
	packageRules: [
		{
			description: 'fixture: a pin of another file is disabled',
			matchDepNames: ['moby/buildkit'],
			matchFileNames: ['dev/actionlint.sh'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule for another manager",
			config: `{
	packageRules: [
		{
			description: 'fixture: the gomod manager is disabled',
			matchDepNames: ['moby/buildkit'],
			matchManagers: ['gomod'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a rule that matches with enabled true",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is grouped, not disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: true,
		},
	],
}`,
		},
		{
			name: "a rule that matches with no enabled",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is grouped',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			groupName: 'fixture',
		},
	],
}`,
		},
		{
			name:     "a dependency a packageRule disables by its package name",
			config:   strings.Replace(disabledRule, "matchDepNames", "matchPackageNames", 1),
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a dependency a packageRule disables through its manager",
			config: `{
	packageRules: [
		{
			description: 'fixture: every custom regex manager pin is disabled',
			matchDepNames: ['moby/buildkit'],
			matchManagers: ['custom.regex'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "the .deb dependency its datasource disables",
			config: `{
	packageRules: [
		{
			description: 'fixture: the .deb datasource is disabled',
			matchDatasources: ['deb'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency bubblewrap", "is disabled by the packageRule"},
		},
		{
			name:       "a disabled dependency the exception names with a reason",
			config:     disabledRule,
			exceptions: map[string]string{disabledExceptionKey(digestFixtureFile, "moby/buildkit"): "fixture: the image stays on v0.35.1 until the site's builder catches up"},
		},
		{
			name:       "a disabled dependency whose exception holds no reason",
			config:     disabledRule,
			exceptions: map[string]string{disabledExceptionKey(digestFixtureFile, "moby/buildkit"): ""},
			findings:   2,
			want: []string{
				"the dependency moby/buildkit", "is disabled by the packageRule",
				disabledExceptionKey(digestFixtureFile, "moby/buildkit"), "holds no reason",
			},
		},
		{
			name:       "an exception naming no disabled dependency",
			config:     "{ packageRules: [] }",
			exceptions: map[string]string{disabledExceptionKey(digestFixtureFile, "koalaman/shellcheck"): "fixture: no longer disabled"},
			findings:   1,
			want:       []string{disabledExceptionKey(digestFixtureFile, "koalaman/shellcheck"), "names no dependency the configuration disables"},
		},
		{
			name: "a disabling rule holding a matcher key this test does not read",
			config: `{
	packageRules: [
		{
			description: 'fixture: only digest updates of the container image are disabled',
			matchDepNames: ['moby/buildkit'],
			matchUpdateTypes: ['digest'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchUpdateTypes", "no matcher this test reads"},
		},
		// A matcher's entries are read as Renovate reads them: an exact name, a negated one, a regular expression
		// (/re/ or /re/i), a glob in which ** crosses the path's segments, and each of those negated, with a
		// negation that matches winning over the positives and a list of only negations selecting what they leave.
		{
			name: "a disabling rule whose dep list only negates another dependency",
			config: `{
	packageRules: [
		{
			description: 'fixture: another dependency is not disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['!example.com/other'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule that names the dependency by regular expression",
			config: `{
	packageRules: [
		{
			description: 'fixture: every moby image is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['/^moby\\//'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule that names the package by glob",
			config: `{
	packageRules: [
		{
			description: 'fixture: every moby image is disabled',
			matchDatasources: ['docker'],
			matchPackageNames: ['moby/*'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule whose datasource list only negates another datasource",
			config: `{
	packageRules: [
		{
			description: 'fixture: every datasource but deb is disabled',
			matchDatasources: ['!deb'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule whose manager list only negates another manager",
			config: `{
	packageRules: [
		{
			description: 'fixture: every manager but the GitHub Actions one is disabled',
			matchManagers: ['!github-actions'],
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule that names the manager by regular expression",
			config: `{
	packageRules: [
		{
			description: 'fixture: every custom manager is disabled',
			matchManagers: ['/^custom\\./'],
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule that names the pin's file by a glob through its directories",
			config: `{
	packageRules: [
		{
			description: 'fixture: every pin of .github is disabled',
			matchFileNames: ['.github/**'],
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule that names the pin's file by a glob that starts with a directory wildcard",
			config: `{
	packageRules: [
		{
			description: 'fixture: every workflow is disabled',
			matchFileNames: ['**/*.yml'],
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule that lists the pin's file and then negates that exact file",
			config: `{
	packageRules: [
		{
			description: 'fixture: every workflow but this one is disabled',
			matchFileNames: ['.github/workflows/ci.yml', '!.github/workflows/ci.yml'],
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule that names another depName beside the pin's package name",
			config: `{
	packageRules: [
		{
			description: 'fixture: another dependency of the docker datasource is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['example.com/other'],
			matchPackageNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule that holds its matcher as a bare string",
			config: `{
	packageRules: [
		{
			description: 'fixture: the docker datasource is disabled',
			matchDatasources: 'docker',
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchDatasources", "cannot read"},
		},
		// Renovate applies the packageRules in document order and the last one that sets enabled decides the
		// dependency's final state, so a rule that enables a dependency after one that disables it leaves it on.
		{
			name: "a disabled dependency a later matching rule enables",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
		{
			description: 'fixture: the container image is enabled again',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: true,
		},
	],
}`,
		},
		{
			name: "a dependency a later matching rule disables",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is enabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: true,
		},
		{
			description: 'fixture: the container image is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule", "fixture: the container image is disabled"},
		},
		// The other ways the configuration switches a pin off, each of which leaves it stale.
		{
			name:     "a configuration that disables every dependency at the top level",
			config:   "{ enabled: false }",
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "the dependency bubblewrap"},
		},
		{
			name:     "enabledManagers names no custom manager",
			config:   "{ enabledManagers: ['gomod', 'github-actions'] }",
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "the dependency bubblewrap"},
		},
		{
			name:   "enabledManagers names the custom regex manager",
			config: "{ enabledManagers: ['custom.regex'] }",
		},
		{
			name:   "enabledManagers names the custom regex manager by its legacy name",
			config: "{ enabledManagers: ['regex'] }",
		},
		// Renovate reads a manager's own configuration as config[managerName], and this manager's name is regex,
		// so the object that switches it off is the regex one: a custom.regex object is a key Renovate reads as
		// nothing at all.
		{
			name:   "the custom.regex object disables nothing, since Renovate reads the manager as regex",
			config: "{ 'custom.regex': { enabled: false } }",
		},
		{
			name:     "the regex manager object disables the pins it reads",
			config:   "{ regex: { enabled: false } }",
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "the dependency bubblewrap"},
		},
		{
			name:     "the regex manager object's ignorePaths names the pin's file",
			config:   "{ regex: { ignorePaths: ['**/*.yml'] } }",
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the ignorePaths entry"},
		},
		{
			name: "a customManagers entry that reads one of the pins is disabled",
			config: `{
	customManagers: [
		{
			description: 'fixture: SHA-256 of a GitHub release asset',
			customType: 'regex',
			managerFilePatterns: ['/^\\.github/workflows/ci\\.yml$/'],
			matchStrings: ['# renovate: datasource=(?<datasource>github-release-attachments) depName=(?<depName>\\S+) digestVersion=(?<currentValue>\\S+)\\s+\\S+:\\s*"(?<currentDigest>[a-f0-9]{64})"'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency koalaman/shellcheck"},
		},
		// Renovate runs a customManagers entry as the custom manager its customType names, and only a regex
		// entry's matches are the pins this audit reads: a jsonata entry that shares a regex entry's description
		// and sets enabled: false is a manager of its own, so it switches none of these pins off.
		{
			name: "a disabled customManagers entry of another customType sharing a regex entry's description",
			config: `{
	customManagers: [
		{
			description: 'fixture: SHA-256 of a GitHub release asset',
			customType: 'jsonata',
			matchStrings: ['# renovate: datasource=(?<datasource>github-release-attachments) depName=(?<depName>\\S+) digestVersion=(?<currentValue>\\S+)\\s+\\S+:\\s*"(?<currentDigest>[a-f0-9]{64})"'],
			enabled: false,
		},
	],
}`,
		},
		{
			name:     "ignorePaths names the pin's file",
			config:   "{ ignorePaths: ['**/*.yml'] }",
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "the dependency bubblewrap"},
		},
		// ignoreDeps is an exact list membership in Renovate (ignoreDeps.includes(depName)), so an entry that is
		// a regular expression or a glob names no dependency, however much it looks like the pin's.
		{
			name:   "ignoreDeps naming the dependency by regular expression disables nothing",
			config: "{ ignoreDeps: ['/^moby\\\\//'] }",
		},
		{
			name:   "ignoreDeps naming the dependency by glob disables nothing",
			config: "{ ignoreDeps: ['moby/*'] }",
		},
		{
			name:     "a pin under a path the recommended preset's ignorePaths names",
			config:   "{ extends: ['config:recommended'] }",
			managers: nestedManagers(renovatePresetFixtureFile),
			files:    map[string]string{renovatePresetFixtureFile: document},
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "the dependency bubblewrap"},
		},
		// An exception covers the pin it was written for, keyed by the pin's file and dependency, and only a
		// reason that holds something makes it one.
		{
			name:       "an exception for the dependency in another file",
			config:     disabledRule,
			exceptions: map[string]string{disabledExceptionKey("dev/actionlint.sh", "moby/buildkit"): "fixture: written for another file's pin"},
			findings:   2,
			want: []string{
				"the dependency moby/buildkit", "is disabled by the packageRule",
				disabledExceptionKey("dev/actionlint.sh", "moby/buildkit"), "names no dependency the configuration disables",
			},
		},
		{
			name:       "a disabled dependency whose exception holds only whitespace",
			config:     disabledRule,
			exceptions: map[string]string{disabledExceptionKey(digestFixtureFile, "moby/buildkit"): " "},
			findings:   2,
			want: []string{
				"the dependency moby/buildkit", "is disabled by the packageRule",
				disabledExceptionKey(digestFixtureFile, "moby/buildkit"), "holds no reason",
			},
		},
		// The entry forms Renovate reads beyond an exact name and a plain /regular expression/: the wildcard,
		// which is everything alone and nothing negated, and the case-insensitive forms of a name and of a file.
		{
			name: "a disabling rule whose matchPackageNames holds the wildcard alone",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled by every package name',
			matchDepNames: ['moby/buildkit'],
			matchPackageNames: ['*'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule", "fixture: the container image is disabled by every package name"},
		},
		{
			name: "a disabling rule whose matchFileNames holds the wildcard alone",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled in every file',
			matchDepNames: ['moby/buildkit'],
			matchFileNames: ['*'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule", "fixture: the container image is disabled in every file"},
		},
		{
			name: "a disabling rule whose dep list is the negated wildcard",
			config: `{
	packageRules: [
		{
			description: 'fixture: every dependency whose name holds a path is disabled',
			matchDepNames: ['!*'],
			enabled: false,
		},
	],
}`,
			// Renovate short-circuits only the un-negated *, so !* is a negated minimatch glob: it excludes a
			// name without a / and so selects the two that hold one.
			findings: 2,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "fixture: every dependency whose name holds a path is disabled"},
		},
		{
			name: "a disabling rule that names the pin's file in another case",
			config: `{
	packageRules: [
		{
			description: 'fixture: the workflows are disabled whatever the case of their path',
			matchDepNames: ['moby/buildkit'],
			matchFileNames: ['.GitHub/Workflows/**'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		// A top-level includePaths is a keep list read against the pin's file, case-sensitively, as Renovate's
		// minimatch does.
		{
			name:     "an includePaths that names one pin file only",
			config:   "{ includePaths: ['.github/workflows/ci.yml'] }",
			managers: bothManagers,
			files:    bothFiles,
			findings: 3,
			want:     []string{"dev/pins.yml", "is left out by includePaths"},
		},
		{
			name:     "an includePaths that names every pin file",
			config:   "{ includePaths: ['.github/workflows/ci.yml', 'dev/pins.yml'] }",
			managers: bothManagers,
			files:    bothFiles,
		},
		{
			name:     "an includePaths that names the pin's file in another case",
			config:   "{ includePaths: ['.GitHub/workflows/ci.yml'] }",
			findings: 3,
			want:     []string{"is left out by includePaths"},
		},
		{
			name:     "an includePaths this test cannot read",
			config:   "{ includePaths: 'dev/pins.yml' }",
			findings: 1,
			want:     []string{"includePaths", "cannot read"},
		},
		// Renovate's default ignorePaths, **/node_modules/** and **/bower_components/**, apply with no extends at
		// all; the :ignoreModulesAndTests preset adds the two mise lock paths, which config:recommended brings in,
		// whether extends names it as a list or as a bare string, which Renovate coerces.
		{
			name:     "a pin under a path Renovate's default ignorePaths names",
			config:   "{ packageRules: [] }",
			managers: nestedManagers("node_modules/pinned/ci.yml"),
			files:    map[string]string{"node_modules/pinned/ci.yml": document},
			findings: 3,
			want:     []string{"the dependency moby/buildkit", "the ignorePaths entry", "**/node_modules/**"},
		},
		{
			name:     "a pin under a mise lock path the recommended preset's ignorePaths names",
			config:   "{ extends: ['config:recommended'] }",
			managers: nestedManagers(".mise/locks/ci.yml"),
			files:    map[string]string{".mise/locks/ci.yml": document},
			findings: 3,
			want:     []string{"the dependency moby/buildkit", "the ignorePaths entry", "**/.mise/locks/**"},
		},
		{
			name:     "a pin under a path the extends names as a bare string",
			config:   "{ extends: 'config:recommended' }",
			managers: nestedManagers(".mise/locks/ci.yml"),
			files:    map[string]string{".mise/locks/ci.yml": document},
			findings: 3,
			want:     []string{"the dependency moby/buildkit", "the ignorePaths entry"},
		},
		{
			name:   "enabledManagers naming no manager at all",
			config: "{ enabledManagers: [] }",
		},
		// A disabling rule an enabling rule beside it does not lift, however that enabling rule is read: a
		// packageRule that sets a matcher key this test does not read is no license for an earlier rule's
		// disabling to be forgotten.
		{
			name: "a disabling rule an enabling rule beside it does not lift",
			config: `{
	packageRules: [
		{
			description: 'fixture: the docker datasource is disabled',
			matchDatasources: ['docker'],
			enabled: false,
		},
		{
			description: 'fixture: every docker image but the container image is enabled again',
			matchDatasources: ['docker'],
			excludeDepNames: ['moby/buildkit'],
			enabled: true,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule", "fixture: the docker datasource is disabled"},
		},
		// The remaining entry forms and settings the earlier cases did not pin.
		{
			name: "a disabling rule that names the dependency by a case-insensitive regular expression",
			config: `{
	packageRules: [
		{
			description: 'fixture: every moby image is disabled whatever the case of its name',
			matchDepNames: ['/^MOBY\\//i'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule whose positive entry a negation beside it wins over",
			config: `{
	packageRules: [
		{
			description: 'fixture: every moby image but this one is disabled',
			matchDepNames: ['moby/buildkit', '!/^moby\\//'],
			enabled: false,
		},
	],
}`,
		},
		{
			name: "a disabling rule whose negated glob leaves the dependency out",
			config: `{
	packageRules: [
		{
			description: 'fixture: every docker image but the moby one is disabled',
			matchDepNames: ['!moby/*'],
			matchDatasources: ['docker'],
			enabled: false,
		},
	],
}`,
		},
		{
			name:     "an ignorePaths entry that is a substring of the pin's file",
			config:   "{ ignorePaths: ['.github/workflows'] }",
			findings: 3,
			want:     []string{"the dependency moby/buildkit", "the ignorePaths entry", ".github/workflows"},
		},
		{
			name:   "an ignorePaths entry that names the pin's file in another case",
			config: "{ ignorePaths: ['.GitHub/workflows/**'] }",
		},
		{
			name: "a disabling rule whose enabled this test cannot read",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled sometimes',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: 'sometimes',
		},
	],
}`,
			findings: 1,
			want:     []string{"fixture: the container image is disabled sometimes", "enabled holds sometimes"},
		},
		// A glob this check does not read exactly is a finding rather than a guess: an extglob's characters are
		// no part of the minimatch syntax it reads, and a guess would match them as literals.
		{
			name:     "an ignorePaths entry holding an extglob this test cannot read",
			config:   "{ ignorePaths: ['.github/workflows/+(ci|release).yml'] }",
			findings: 1,
			want:     []string{"ignorePaths", "cannot read"},
		},
		// A path entry whose raw pattern starts with # is a minimatch comment, which names no file, so this
		// check refuses it rather than read it as the glob it looks like (issue #981).
		{
			name:     "an ignorePaths entry holding a minimatch comment",
			config:   "{ ignorePaths: ['#x'] }",
			findings: 1,
			want:     []string{"ignorePaths", "cannot read"},
		},
		{
			name: "a disabling rule whose dep list holds an extglob this test cannot read",
			config: `{
	packageRules: [
		{
			description: 'fixture: the moby images are disabled',
			matchDepNames: ['moby/@(buildkit|buildx)'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchDepNames", "cannot read"},
		},
		// ** is a globstar only as a whole path segment; beside another character it is a *, which crosses no /.
		{
			name: "a globstar that is no whole path segment names no dependency",
			config: `{
	packageRules: [
		{
			description: 'fixture: the docker datasource is disabled',
			matchDatasources: ['docker'],
			enabled: false,
		},
		{
			description: 'fixture: every moby image is enabled again',
			matchDepNames: ['moby**'],
			enabled: true,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "fixture: the docker datasource is disabled"},
		},
		// A ** beside another character is a * inside one path segment: moby/**kit selects the fixture's
		// image, since its stars stay within buildkit, while **kit alone selects nothing, since reaching that
		// name would need a globstar crossing the / and this one is no whole segment. minimatch with dot: true
		// and nocase: true reads both the same way (issue #981).
		{
			name: "a disabling rule whose dep glob holds a globstar inside a path segment",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/**kit'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule", "fixture: the container image is disabled"},
		},
		{
			name: "a disabling rule whose dep glob would need a globstar to cross a path segment",
			config: `{
	packageRules: [
		{
			description: 'fixture: every image whose name ends in kit is disabled',
			matchDepNames: ['**kit'],
			enabled: false,
		},
	],
}`,
		},
		// An update-type object with enabled: false switches that update off, so the pin it would bump stays:
		// at the top level, in the manager-level regex object, and in a packageRule that selects the pin.
		{
			name:     "a top-level digest object that sets enabled: false",
			config:   "{ digest: { enabled: false } }",
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "the dependency bubblewrap", "digest.enabled: false"},
		},
		{
			name: "a packageRule that switches one update type off",
			config: `{
	packageRules: [
		{
			description: 'fixture: major updates of the container image are disabled',
			matchDepNames: ['moby/buildkit'],
			major: { enabled: false },
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "major.enabled: false"},
		},
		{
			name:     "an update-type setting inside the manager-level regex object",
			config:   "{ regex: { pinDigest: { enabled: false } } }",
			findings: 3,
			want:     []string{"the dependency moby/buildkit", "pinDigest.enabled: false"},
		},
		// The manager-level regex object's update-type settings merge over the top level's, so the object's
		// digest setting lifts a top-level digest: { enabled: false }, and its own disabled one wins over a
		// top-level enabled: true (issue #981).
		{
			name:   "a manager-level regex object's update-type setting that lifts the top-level one",
			config: "{ digest: { enabled: false }, regex: { digest: { enabled: true } } }",
		},
		{
			name:     "a manager-level regex object's update-type setting that disables what the top level enables",
			config:   "{ digest: { enabled: true }, regex: { digest: { enabled: false } } }",
			findings: 3,
			want:     []string{"the dependency moby/buildkit", "digest.enabled: false", "manager-level regex object"},
		},
		// Renovate applies a packageRule's ignoreDeps before it looks the dependency up, so a rule that selects
		// the pin and holds its depName switches it off with no enabled set at all.
		{
			name: "a packageRule whose ignoreDeps names the dependency",
			config: `{
	packageRules: [
		{
			description: 'fixture: the .deb dependency is ignored',
			matchDatasources: ['deb'],
			ignoreDeps: ['bubblewrap'],
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency bubblewrap", "ignoreDeps"},
		},
		// force is no setting this check reads: a rule that sets it selects pins it cannot account for.
		{
			name: "a packageRule that sets force",
			config: `{
	packageRules: [
		{
			description: 'fixture: digest updates are switched off',
			matchUpdateTypes: ['digest'],
			force: { enabled: false },
		},
	],
}`,
			findings: 1,
			want:     []string{"force", "cannot read"},
		},
		// A rule that sets no enabled may still select a pin and hold a matcher entry this check cannot read:
		// whether it selects the pin, and so renames the dependency Renovate looks it up as, cannot be read
		// either, so the rule is a finding naming it — one per rule, since the rule is what cannot be read, not
		// one per pin (issue #981). An unread matcher key is no finding when the matchers this check does read
		// select no pin, as the OpenTofu case below pins.
		{
			name: "a rule that overrides the dependency beside a matcher entry this test cannot read",
			config: `{
	packageRules: [
		{
			description: 'fixture: r',
			matchDepNames: ['/i'],
			overrideDepName: 'example.com/other',
		},
		{
			description: 'fixture: d',
			matchDepNames: ['example.com/other'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"cannot read", "fixture: r"},
		},
		// Renovate's overrideDatasource, overrideDepName and overridePackageName rename the dependency it looks
		// the pin up as, a name this check does not read: a rule that sets one, whose matchers this check all
		// reads and which selects a pin, leaves the pin behind a dependency a rule may disable and this check
		// cannot follow, so it is a finding rather than a silent pass (issue #981).
		{
			name: "a rule that overrides the dependency a later rule disables",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is read as another dependency',
			matchDatasources: ['docker'],
			overrideDepName: 'example.com/other',
		},
		{
			description: 'fixture: the overridden dependency is disabled',
			matchDepNames: ['example.com/other'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"cannot read", "moby/buildkit", "overrideDepName"},
		},
		// The real configuration's OpenTofu rule sets its overrides beside matchDepTypes, a matcher key this
		// check does not read. An unread key can only narrow what a rule selects, so the matchers it does read
		// bound the pins at risk: this one's matchManagers names terraform, which selects none of the
		// custom-manager pins, so the rule is no finding and the tree keeps passing (issue #981).
		{
			name: "a rule that overrides the dependency beside a matcher this test cannot read",
			config: `{
	packageRules: [
		{
			description: 'fixture: the OpenTofu rule, its required_version update type beside its overrides',
			matchManagers: ['terraform'],
			matchDepTypes: ['required_version'],
			overrideDatasource: 'github-releases',
			overrideDepName: 'example.com/other',
		},
	],
}`,
		},
		// A rule that sets an override beside a matcher key this check does not read is judged by the matchers it
		// does read, which can only narrow what it selects and so bound the pins it renames: a fixture pin one of
		// them selects is a finding naming that pin, even though the rule sets no enabled at all (issue #981).
		{
			name: "a rule that overrides the dependency beside a matcher key this test cannot read",
			config: `{
	packageRules: [
		{
			description: 'fixture: r',
			matchDepNames: ['moby/buildkit'],
			matchCurrentVersion: '/.*/',
			overrideDepName: 'example.com/other',
		},
		{
			description: 'fixture: d',
			matchDepNames: ['example.com/other'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"cannot read", "moby/buildkit", "overrideDepName", "matchCurrentVersion"},
		},
		// An override* set at the top level renames the dependency of every pin the configuration reads, so
		// each of them is behind a name this check cannot follow: one finding per pin, naming the setting
		// (issue #981).
		{
			name: "a top-level override the configuration sets beside a packageRule",
			config: `{
	overrideDepName: 'example.com/other',
	packageRules: [
		{
			description: 'fixture: d',
			matchDepNames: ['example.com/other'],
			enabled: false,
		},
	],
}`,
			findings: 3,
			want:     []string{"cannot read", "overrideDepName", "the top level of .github/renovate.json5", "moby/buildkit", "koalaman/shellcheck", "bubblewrap"},
		},
		// The manager-level regex object is read as Renovate reads it, the top level's settings again, so an
		// override* inside it renames every pin the object's manager reads: one finding per pin, naming the
		// setting (issue #981).
		{
			name: "an override the manager-level regex object sets",
			config: `{
	regex: { overrideDepName: 'example.com/other' },
	packageRules: [
		{
			description: 'fixture: d',
			matchDepNames: ['example.com/other'],
			enabled: false,
		},
	],
}`,
			findings: 3,
			want:     []string{"cannot read", "overrideDepName", "the manager-level regex object of .github/renovate.json5", "moby/buildkit", "koalaman/shellcheck", "bubblewrap"},
		},
		// A setting of the wrong shape is a finding rather than a guess, a list that is no array and a setting
		// set where Renovate reads no such thing among them.
		{
			name:     "a packageRules that is no array",
			config:   "{ packageRules: { enabled: false } }",
			findings: 1,
			want:     []string{"packageRules", "cannot read"},
		},
		{
			name:     "a customManagers that is no array",
			config:   "{ customManagers: { customType: 'regex' } }",
			findings: 1,
			want:     []string{"customManagers", "cannot read"},
		},
		{
			name:     "a packageRules key inside the manager-level regex object",
			config:   "{ regex: { packageRules: [] } }",
			findings: 1,
			want:     []string{"packageRules", "cannot read"},
		},
		// A manager's packageName group is what matchPackageNames reads, in place of the depName it sits
		// beside: a rule that names the package name selects the dependency and one that names the depName does
		// not.
		{
			name: "a disabling rule that names the dependency's package name",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image package is disabled',
			matchDatasources: ['docker'],
			matchPackageNames: ['moby'],
			enabled: false,
		},
	],
}`,
			managers: packageNameManagers,
			findings: 1,
			want:     []string{"the dependency buildkit", "is disabled by the packageRule"},
		},
		{
			name: "a disabling rule that names the depName where the manager captures a package name",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled by its depName',
			matchDatasources: ['docker'],
			matchPackageNames: ['buildkit'],
			enabled: false,
		},
	],
}`,
			managers: packageNameManagers,
		},
		// Renovate's normalizeDepNames makes the depName the packageName a capture names with no depName of its
		// own, so such a capture does name the dependency: only a capture that names neither, or names no
		// datasource, is one this check cannot read (issue #981).
		{
			name:     "a capture that names a package name and a datasource and no depName",
			config:   "{ packageRules: [] }",
			managers: packageNameOnlyManagers,
		},
		{
			name: "a disabling rule that names the depName a capture reads from its package name",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			enabled: false,
		},
	],
}`,
			managers: packageNameOnlyManagers,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule"},
		},
		// Renovate's matchRegexOrGlob toggles a leading ! once, so a body that still starts with one (!!x) is no
		// entry this test reads: a matcher entry and a path entry alike, which Renovate's string-match files as a
		// negative pattern all the same (issue #981).
		{
			name:     "an includePaths entry negated twice",
			config:   "{ includePaths: ['!!mk/shift2eu.mk'] }",
			findings: 1,
			want:     []string{"includePaths", "cannot read"},
		},
		{
			name: "a disabling rule whose dep list holds an entry negated twice",
			config: `{
	packageRules: [
		{
			description: 'fixture: the .deb dependency is disabled',
			matchDepNames: ['!!bubblewrap'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchDepNames", "cannot read"},
		},
		// Renovate's isRegexMatch takes every entry that starts with / and ends with / or /i for a regular
		// expression whatever its length: / and // hold its empty expression, which matches every value, and /i
		// the expression i. This check reads none of the three and reports an entry it cannot read rather than
		// guess at one.
		{
			name: "a disabling rule whose dep list holds a bare regular expression",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDepNames: ['/'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchDepNames", "cannot read"},
		},
		{
			name: "a disabling rule whose dep list holds an empty regular expression",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDepNames: ['//'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchDepNames", "cannot read"},
		},
		{
			name: "a disabling rule whose dep list holds /i, which this test does not read",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDepNames: ['/i'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchDepNames", "cannot read", "the expression i"},
		},
		// minimatch reads an entry whose un-negated body starts with # as a comment, which matches nothing, so
		// #x selects no pin whatever a glob reading of it would suggest. This check refuses the entry rather
		// than read it as the glob it looks like (issue #981).
		{
			name: "a disabling rule whose dep list holds a minimatch comment",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled',
			matchDepNames: ['#x'],
			enabled: false,
		},
	],
}`,
			findings: 1,
			want:     []string{"matchDepNames", "cannot read"},
		},
		// minimatch tests the comment before it cuts a leading !, so !#x is no comment: it is the negated
		// literal glob of the name #x, which leaves that name out and selects every other one, so the rule
		// disables all three fixture pins and no finding says the entry cannot be read (issue #981).
		{
			name: "a disabling rule whose dep list holds a negated minimatch comment",
			config: `{
	packageRules: [
		{
			description: 'fixture: every dependency but the comment is disabled',
			matchDepNames: ['!#x'],
			enabled: false,
		},
	],
}`,
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "the dependency bubblewrap", "is disabled by the packageRule"},
		},
		// This case documents behaviour rather than a fix: it passed before the comment test ran on the raw
		// pattern, and it pins that an un-negated # body stays a comment, selecting nothing.
		{
			name: "a comment entry in an enabling rule does not lift the disabling rule above it",
			config: `{
	packageRules: [
		{
			description: 'fixture: every docker image is disabled',
			matchDatasources: ['docker'],
			enabled: false,
		},
		{
			description: 'fixture: a comment entry selects nothing',
			matchDepNames: ['#x'],
			enabled: true,
		},
	],
}`,
			findings: 1,
			want:     []string{"the dependency moby/buildkit", "is disabled by the packageRule", "fixture: every docker image is disabled"},
		},
		// A customManager that sets depNameTemplate captures no depName group: Renovate fills the name in after
		// the match, so this check cannot read which dependency the pin belongs to, and a skip would hide the pin
		// behind a template this test does not expand (issue #981).
		{
			name: "a manager whose capture names no depName, the depName coming from a template",
			config: `{
	customManagers: [
		{
			description: "fixture: a release asset's digest, its depName from a template",
			customType: 'regex',
			depNameTemplate: 'bubblewrap',
			managerFilePatterns: ['/^\\.github/workflows/ci\\.yml$/'],
			matchStrings: ['# renovate: datasource=(?<datasource>github-release-attachments)\\s+depName=\\S+ digestVersion=(?<currentValue>\\S+)\\s+\\S+:\\s*"(?<currentDigest>[a-f0-9]{64})"'],
		},
	],
}`,
			managers: templateManagers,
			findings: 1,
			want:     []string{"cannot read"},
		},
		// A manager whose match captures the depName and the datasource and sets a dependency-naming template
		// as well names its dependency by the template: Renovate's createDependency applies the template after
		// the match and in place of the group, so a rule that disables the templated name leaves the pin stale
		// while one that names the captured group is no rule for it at all. This check does not expand templates,
		// so the pin's dependency is one it cannot read (issue #981).
		{
			name: "a manager whose depNameTemplate wins over the depName its capture reads",
			config: `{
	packageRules: [
		{
			description: 'fixture: the templated dependency is disabled',
			matchDepNames: ['example.com/owner/tool'],
			enabled: false,
		},
	],
}`,
			managers: templatedManagers("depNameTemplate"),
			findings: 1,
			want:     []string{"cannot read", dockerDigestPrefix + strings.Repeat("b", 64)},
		},
		{
			name:     "a manager whose packageNameTemplate wins over the package name its capture reads",
			config:   "{ packageRules: [] }",
			managers: templatedManagers("packageNameTemplate"),
			findings: 1,
			want:     []string{"cannot read", dockerDigestPrefix + strings.Repeat("b", 64)},
		},
		{
			name:     "a manager whose datasourceTemplate wins over the datasource its capture reads",
			config:   "{ packageRules: [] }",
			managers: templatedManagers("datasourceTemplate"),
			findings: 1,
			want:     []string{"cannot read", dockerDigestPrefix + strings.Repeat("b", 64)},
		},
		// Renovate runs its substring test on every ignorePaths entry, a negated one included, so a pin in a file
		// that holds the entry's own text, its ! and all, is ignored whatever the negation says.
		{
			name:     "an ignorePaths entry negated whose text is a substring of the pin's file",
			config:   "{ ignorePaths: ['!*.yml'] }",
			managers: nestedManagers("ci!*.yml"),
			files:    map[string]string{"ci!*.yml": document},
			findings: 3,
			want:     []string{"the dependency moby/buildkit", "the ignorePaths entry"},
		},
		// The presets that switch a dependency off are known by name, and expanding one is no part of this check:
		// an extends naming one is a setting it cannot read, wherever the configuration sets it.
		{
			name:     "a top-level extends naming the :disableDigestUpdates preset",
			config:   "{ extends: [':disableDigestUpdates'] }",
			findings: 1,
			want:     []string{"extends", "cannot read"},
		},
		{
			name:     "an extends inside the manager-level regex object naming the :disableRenovate preset",
			config:   "{ regex: { extends: [':disableRenovate'] } }",
			findings: 1,
			want:     []string{"extends", "cannot read"},
		},
		{
			name: "a packageRule that sets extends",
			config: `{
	packageRules: [
		{
			description: 'fixture: the preset is extended for the container image',
			matchDepNames: ['moby/buildkit'],
			extends: [':disableDigestUpdates'],
		},
	],
}`,
			findings: 1,
			want:     []string{"extends", "cannot read"},
		},
		// Renovate's MatchManagersMigration renames the exact entry regex alone, so !regex stays !regex and
		// excludes nothing: the rule selects every pin, and its enabled: false disables them all.
		{
			name: "a disabling rule whose manager list negates the legacy name",
			config: `{
	packageRules: [
		{
			description: 'fixture: every pin is disabled',
			matchManagers: ['!regex'],
			enabled: false,
		},
	],
}`,
			findings: 3,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency moby/buildkit", "the dependency bubblewrap", "fixture: every pin is disabled"},
		},
		// An update-type setting folds in document order by name, as enabled does: a later matching rule's
		// digest: { enabled: true } lifts an earlier rule's digest: { enabled: false }.
		{
			name: "an update-type setting a later matching rule enables again",
			config: `{
	packageRules: [
		{
			description: 'fixture: docker digest updates are disabled',
			matchDatasources: ['docker'],
			digest: { enabled: false },
		},
		{
			description: 'fixture: the container image digest updates are enabled again',
			matchDepNames: ['moby/buildkit'],
			digest: { enabled: true },
		},
	],
}`,
		},
		// The top level's and the manager-level regex object's update-type settings are the baseline the
		// packageRules fold onto, so a matching rule's digest: { enabled: true } lifts them for the dependency it
		// selects and for that one alone: the other two pins stay disabled (issue #981).
		{
			name: "a top-level update-type setting a matching rule lifts",
			config: `{
	digest: { enabled: false },
	packageRules: [
		{
			description: 'fixture: the container image digest updates are enabled again',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			digest: { enabled: true },
		},
	],
}`,
			findings: 2,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency bubblewrap"},
		},
		{
			name: "a manager-level regex object's update-type setting a matching rule lifts",
			config: `{
	regex: { digest: { enabled: false } },
	packageRules: [
		{
			description: 'fixture: the container image digest updates are enabled again',
			matchDatasources: ['docker'],
			matchDepNames: ['moby/buildkit'],
			digest: { enabled: true },
		},
	],
}`,
			findings: 2,
			want:     []string{"the dependency koalaman/shellcheck", "the dependency bubblewrap"},
		},
		// A packageRule holding packageRules of its own asks for an expansion this check does not do, so which
		// pins it switches off cannot be read; and an entry of packageRules or customManagers that is no object is
		// a shape it cannot read either, the finding naming the entry's index.
		{
			name: "a packageRule holding a nested packageRules",
			config: `{
	packageRules: [
		{
			description: 'fixture: the container image is disabled by a nested rule',
			matchDepNames: ['moby/buildkit'],
			packageRules: [{ enabled: false }],
		},
	],
}`,
			findings: 1,
			want:     []string{"packageRules", "cannot read"},
		},
		{
			name:     "a packageRules entry that is no object",
			config:   "{ packageRules: ['fixture: no rule'] }",
			findings: 1,
			want:     []string{"packageRules", "cannot read"},
		},
		{
			name:     "a customManagers entry that is no object",
			config:   "{ customManagers: ['fixture: no manager'] }",
			findings: 1,
			want:     []string{"customManagers", "cannot read"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			caseManagers, caseFiles := managers, files
			if tc.managers != nil {
				caseManagers = tc.managers
			}

			if tc.files != nil {
				caseFiles = tc.files
			}

			findings := digestDisabledFindings(t, disabledFixtureDocument(t, tc.config), tc.exceptions, caseManagers, caseFiles)

			if len(findings) != tc.findings {
				t.Errorf("digestDisabledFindings reported %d findings, want %d: %v", len(findings), tc.findings, findings)
			}

			for _, want := range tc.want {
				if !slices.ContainsFunc(findings, func(finding string) bool { return strings.Contains(finding, want) }) {
					t.Errorf("no finding mentions %q: %v", want, findings)
				}
			}
		})
	}
}
